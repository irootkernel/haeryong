package transfer_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/transfer"
	"haeryong.local/haeryong/internal/domain"
)

type pendingOpAPI struct {
	calls atomic.Int32
	done  int32
}

func (a *pendingOpAPI) Operation(context.Context, string) (domain.Response, error) {
	if a.calls.Add(1) >= a.done {
		return domain.Response{Status: 200, Body: []byte(`{"ok":true}`)}, nil
	}
	return domain.Response{}, transfer.ErrPending
}

var _ = Describe("transfer AwaitOperationWithClock seam", Label("unit"), func() {
	It("retries on ErrPending with injected poll interval and timer channel", func() {
		api := &pendingOpAPI{done: 3}
		var intervals []time.Duration
		after := func(d time.Duration) <-chan time.Time {
			intervals = append(intervals, d)
			ch := make(chan time.Time, 1)
			ch <- time.Time{}
			return ch
		}

		resp, err := transfer.AwaitOperationWithClock(context.Background(), api, "op-1", 0, after)
		Expect(err).NotTo(HaveOccurred())
		Expect(resp.Status).To(Equal(200))
		Expect(api.calls.Load()).To(Equal(int32(3)))
		Expect(intervals).To(Equal([]time.Duration{100 * time.Millisecond, 100 * time.Millisecond}))
	})

	It("returns ErrReconcile immediately when context cancels while pending", func() {
		api := &pendingOpAPI{done: 99}
		ctx, cancel := context.WithCancel(context.Background())
		after := func(time.Duration) <-chan time.Time {
			cancel()
			return make(chan time.Time)
		}
		_, err := transfer.AwaitOperationWithClock(ctx, api, "op-2", 12*time.Millisecond, after)
		Expect(errors.Is(err, transfer.ErrReconcile)).To(BeTrue())
	})
})

type sealingPollAPI struct {
	mu          sync.Mutex
	identity    transfer.Identity
	state       string
	uploadPolls int
	sealAt      int
}

func (a *sealingPollAPI) Identity(context.Context) (transfer.Identity, error) { return a.identity, nil }
func (a *sealingPollAPI) Document(context.Context, string) (transfer.Document, error) {
	return transfer.Document{}, domain.ErrNotFound
}
func (a *sealingPollAPI) Operation(context.Context, string) (domain.Response, error) {
	return domain.Response{}, domain.ErrNotFound
}
func (a *sealingPollAPI) Create(context.Context, string, importer.CreateRequest) (transfer.Created, error) {
	a.mu.Lock()
	a.state = "open"
	a.mu.Unlock()
	return transfer.Created{ID: "up-seal", Checkpoint: domain.Checkpoint{Generation: 1}}, nil
}
func (a *sealingPollAPI) Put(_ context.Context, _ string, chunk importer.Chunk, r io.Reader) (importer.ChunkResult, error) {
	_, _ = io.Copy(io.Discard, r)
	return importer.ChunkResult{
		Offset:     strconv.FormatInt(chunk.Offset+*chunk.Length, 10),
		Checkpoint: domain.Checkpoint{Generation: 2},
	}, nil
}
func (a *sealingPollAPI) Upload(context.Context, string) (importer.UploadDetail, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state == "sealing" {
		a.uploadPolls++
		if a.uploadPolls >= a.sealAt {
			a.state = "sealed"
		}
	}
	return importer.UploadDetail{ID: "up-seal", State: a.state}, nil
}
func (a *sealingPollAPI) ConfirmedRanges(context.Context, string, string, string) (transfer.RangePage, error) {
	return transfer.RangePage{}, nil
}
func (a *sealingPollAPI) Complete(context.Context, string, string, domain.Checkpoint) (domain.Response, error) {
	a.mu.Lock()
	a.state = "sealing"
	a.mu.Unlock()
	return domain.Response{Status: 202, Body: []byte(`{"job_id":"job-seal"}`)}, nil
}
func (a *sealingPollAPI) Import(context.Context, string, json.RawMessage) (domain.Response, error) {
	return domain.Response{Status: 202, Body: []byte(`{"job_id":"job-imp"}`)}, nil
}
func (a *sealingPollAPI) Validate(context.Context, string, json.RawMessage) (domain.Response, error) {
	return domain.Response{Status: 202, Body: []byte(`{"job_id":"job-val"}`)}, nil
}
func (a *sealingPollAPI) Job(context.Context, string) (domain.Job, error) {
	return domain.Job{ID: "job-seal", State: "completed"}, nil
}

var _ = Describe("transfer Service seal-polling seam", Label("unit"), func() {
	It("uses Service.PollInterval and Service.NewTicker during sealing and stops the ticker", func() {
		id := transfer.Identity{LibraryID: "lib", PrincipalID: "owner", RuntimeGeneration: "rt"}
		api := &sealingPollAPI{identity: id, sealAt: 3}
		state := newMemoryTransferState()
		tickCh := make(chan time.Time, 4)
		var gotInterval time.Duration
		stopped := false

		svc := transfer.New(api, state)
		svc.PollInterval = 23 * time.Millisecond
		svc.NewTicker = func(d time.Duration) (<-chan time.Time, func()) {
			gotInterval = d
			return tickCh, func() { stopped = true }
		}
		tickCh <- time.Time{}
		tickCh <- time.Time{}

		j, err := svc.Run(context.Background(), transfer.Input{
			OperationID: "11111111-1111-4111-8111-111111111111",
			Path:        "fixture.html",
			ProjectID:   "proj-1",
			NewDocument: true,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(j.Result.Phase).To(Equal("sealed"))
		Expect(gotInterval).To(Equal(23 * time.Millisecond))
		Expect(stopped).To(BeTrue())
		Expect(api.uploadPolls).To(Equal(3))
	})
})
