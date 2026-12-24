package scan

import (
	"context"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type asyncManagerTestStore struct {
	mu   sync.Mutex
	jobs map[string]domain.Job
	runs map[string]domain.ScanRun
	app.Store
}

func (s *asyncManagerTestStore) Write(_ context.Context, fn func(app.WriteTx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn(&asyncManagerTestTx{s: s})
}

type asyncManagerTestTx struct {
	s *asyncManagerTestStore
	app.WriteTx
}

func (t *asyncManagerTestTx) JobRow(id string) (domain.Job, error) {
	j, ok := t.s.jobs[id]
	if !ok {
		return domain.Job{}, domain.ErrNotFound
	}
	return j, nil
}

func (t *asyncManagerTestTx) ScanRun(id string) (domain.ScanRun, error) {
	r, ok := t.s.runs[id]
	if !ok {
		return domain.ScanRun{}, domain.ErrNotFound
	}
	return r, nil
}

var _ = Describe("Worker async manager execution (N2)", Label("unit"), func() {
	It("returns from Process without blocking and forwards cancellation to ManagerRunner", func() {
		store := &asyncManagerTestStore{
			jobs: map[string]domain.Job{
				"mgr-1": {ID: "mgr-1", Kind: "scan", State: "queued"},
			},
			runs: map[string]domain.ScanRun{
				"mgr-1": {JobID: "mgr-1", RequestedScope: domain.ScanRequestedScope{RunKind: "manager"}},
			},
		}
		started := make(chan struct{})
		canceled := make(chan struct{})
		w := &Worker{
			Store: store,
			ManagerRunner: func(ctx context.Context, jobID string) error {
				Expect(jobID).To(Equal("mgr-1"))
				close(started)
				<-ctx.Done()
				close(canceled)
				return ctx.Err()
			},
		}

		// Process must return promptly without waiting for the blocking executor.
		Expect(w.Process(context.Background(), "mgr-1")).To(Succeed())
		Eventually(started).Should(BeClosed())

		// CancelRequested on the manager job must forward cancellation to jobCtx.
		store.mu.Lock()
		j := store.jobs["mgr-1"]
		j.State = "running"
		j.CancelRequested = true
		store.jobs["mgr-1"] = j
		store.mu.Unlock()

		Expect(w.Process(context.Background(), "mgr-1")).To(Succeed())
		Eventually(canceled).Should(BeClosed())
		w.WaitManagerJobs()
	})
})
