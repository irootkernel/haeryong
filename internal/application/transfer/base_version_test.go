package transfer_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/transfer"
	"haeryong.local/haeryong/internal/domain"
)

type memoryTransferState struct {
	mu          sync.Mutex
	journals    map[string]transfer.Journal
	pending     map[string]string
	association *transfer.Selection
	snapshots   map[string][]byte
}

func newMemoryTransferState() *memoryTransferState {
	return &memoryTransferState{
		journals:  map[string]transfer.Journal{},
		pending:   map[string]string{},
		snapshots: map[string][]byte{},
	}
}

func (s *memoryTransferState) UsePending(_ context.Context, _ transfer.Identity, input transfer.Input, candidate string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.pending[input.Path]; ok {
		return cur, nil
	}
	s.pending[input.Path] = candidate
	return candidate, nil
}

func (s *memoryTransferState) FinishPending(_ context.Context, _ transfer.Identity, input transfer.Input, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.pending, input.Path)
	return nil
}

func (s *memoryTransferState) Lock(_ context.Context, _ string) (func() error, error) {
	return func() error { return nil }, nil
}

func (s *memoryTransferState) Load(id string) (transfer.Journal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.journals[id]
	if !ok {
		return transfer.Journal{}, domain.ErrNotFound
	}
	raw, err := json.Marshal(j)
	if err != nil {
		return transfer.Journal{}, err
	}
	var copyJ transfer.Journal
	if err := json.Unmarshal(raw, &copyJ); err != nil {
		return transfer.Journal{}, err
	}
	return copyJ, nil
}

func (s *memoryTransferState) Save(j transfer.Journal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(j)
	if err != nil {
		return err
	}
	var copyJ transfer.Journal
	if err := json.Unmarshal(raw, &copyJ); err != nil {
		return err
	}
	s.journals[j.OperationID] = copyJ
	return nil
}

func (s *memoryTransferState) Association() (transfer.Selection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.association == nil {
		return transfer.Selection{}, domain.ErrNotFound
	}
	return *s.association, nil
}

func (s *memoryTransferState) Remember(sel transfer.Selection) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	copySel := sel
	s.association = &copySel
	return nil
}

func (s *memoryTransferState) Capture(_ context.Context, path string) (transfer.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	body := []byte("<p>captured A</p>")
	sum := sha256.Sum256(body)
	id := "snap-a"
	s.snapshots[id] = body
	return transfer.Snapshot{
		ID:            id,
		Mode:          "file",
		SelectionName: path,
		Identity:      hex.EncodeToString(sum[:]),
	}, nil
}

func (s *memoryTransferState) Entries(snap transfer.Snapshot, fn func(transfer.Entry) error) error {
	s.mu.Lock()
	body := append([]byte(nil), s.snapshots[snap.ID]...)
	s.mu.Unlock()
	sum := sha256.Sum256(body)
	return fn(transfer.Entry{
		Path: "_input",
		Kind: "file",
		Hash: hex.EncodeToString(sum[:]),
		Size: int64(len(body)),
	})
}

type readSeekCloser struct{ *bytes.Reader }

func (readSeekCloser) Close() error { return nil }

func (s *memoryTransferState) Open(snap transfer.Snapshot, _ transfer.Entry) (io.ReadSeekCloser, error) {
	s.mu.Lock()
	body := append([]byte(nil), s.snapshots[snap.ID]...)
	s.mu.Unlock()
	return readSeekCloser{bytes.NewReader(body)}, nil
}

type competingPublishAPI struct {
	mu              sync.Mutex
	identity        transfer.Identity
	doc             transfer.Document
	uploadState     string
	competingTarget string
	onPut           func()
	operations      map[string]domain.Response
	importCalls     int
	seenBaseIDs     []string
}

func (a *competingPublishAPI) Identity(context.Context) (transfer.Identity, error) {
	return a.identity, nil
}

func (a *competingPublishAPI) Document(_ context.Context, id string) (transfer.Document, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if id != a.doc.ID {
		return transfer.Document{}, domain.ErrNotFound
	}
	latest := *a.doc.LatestVersionID
	return transfer.Document{ID: a.doc.ID, ProjectID: a.doc.ProjectID, LatestVersionID: &latest}, nil
}

func (a *competingPublishAPI) Operation(_ context.Context, id string) (domain.Response, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	resp, ok := a.operations[id]
	if !ok {
		return domain.Response{}, domain.ErrNotFound
	}
	if resp.Status >= 400 {
		return resp, importer.ErrVersionConflict
	}
	return resp, nil
}

func (a *competingPublishAPI) Create(_ context.Context, _ string, _ importer.CreateRequest) (transfer.Created, error) {
	a.mu.Lock()
	a.uploadState = "open"
	a.mu.Unlock()
	return transfer.Created{ID: "upload-a", Checkpoint: domain.Checkpoint{Generation: 1}}, nil
}

func (a *competingPublishAPI) Put(_ context.Context, _ string, chunk importer.Chunk, r io.Reader) (importer.ChunkResult, error) {
	_, _ = io.Copy(io.Discard, r)
	a.mu.Lock()
	cb := a.onPut
	a.onPut = nil
	a.mu.Unlock()
	if cb != nil {
		cb()
	}
	return importer.ChunkResult{
		Offset:     strconv.FormatInt(chunk.Offset+*chunk.Length, 10),
		Checkpoint: domain.Checkpoint{Generation: 2},
	}, nil
}

func (a *competingPublishAPI) Upload(_ context.Context, id string) (importer.UploadDetail, error) {
	a.mu.Lock()
	state := a.uploadState
	a.mu.Unlock()
	if state == "" {
		state = "open"
	}
	var detail importer.UploadDetail
	detail.ID = id
	detail.State = state
	return detail, nil
}

func (a *competingPublishAPI) ConfirmedRanges(context.Context, string, string, string) (transfer.RangePage, error) {
	return transfer.RangePage{}, nil
}

func (a *competingPublishAPI) Complete(_ context.Context, _, _ string, _ domain.Checkpoint) (domain.Response, error) {
	a.mu.Lock()
	a.uploadState = "sealed"
	a.mu.Unlock()
	return domain.Response{Status: 202, Body: []byte(`{"job_id":"seal-job-a"}`)}, nil
}

func (a *competingPublishAPI) Import(_ context.Context, opID string, body json.RawMessage) (domain.Response, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.importCalls++
	var req struct {
		BaseVersionID *string `json:"base_version_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return domain.Response{}, err
	}
	if req.BaseVersionID != nil {
		a.seenBaseIDs = append(a.seenBaseIDs, *req.BaseVersionID)
	}
	if req.BaseVersionID == nil || *req.BaseVersionID != *a.doc.LatestVersionID {
		resp := domain.Response{
			Status: 409,
			Body:   []byte(`{"error":{"code":"VERSION_CONFLICT","message":"stale base version"}}`),
		}
		a.operations[opID] = resp
		return resp, importer.ErrVersionConflict
	}
	resp := domain.Response{Status: 202, Body: []byte(`{"job_id":"import-job-a"}`)}
	a.operations[opID] = resp
	return resp, nil
}

func (a *competingPublishAPI) Validate(context.Context, string, json.RawMessage) (domain.Response, error) {
	return domain.Response{Status: 200, Body: []byte(`{"valid":true}`)}, nil
}

func (a *competingPublishAPI) Job(_ context.Context, id string) (domain.Job, error) {
	return domain.Job{ID: id, State: "completed"}, nil
}

var _ = It("T-016-04 pretransfer base_version_id captured in client journal survives competing publication and retry without recapturing competing version", Label("unit"), func() {
	ctx := context.Background()
	const (
		projectID  = "10000000-0000-4000-8000-000000000001"
		docID      = "20000000-0000-4000-8000-000000000002"
		baseVer    = "30000000-0000-4000-8000-000000000003"
		competeVer = "40000000-0000-4000-8000-000000000004"
		opID       = "50000000-0000-4000-8000-000000000005"
	)
	initialBase := baseVer
	api := &competingPublishAPI{
		identity: transfer.Identity{
			LibraryID:         "lib-1",
			RuntimeGeneration: "gen-1",
			PrincipalID:       "owner-1",
			UnfiledProjectID:  projectID,
		},
		doc: transfer.Document{
			ID:              docID,
			ProjectID:       projectID,
			LatestVersionID: &initialBase,
		},
		operations: map[string]domain.Response{},
	}
	// Simulate competing publication advancing the document while A's transfer is in flight (during PUT).
	api.onPut = func() {
		api.mu.Lock()
		next := competeVer
		api.doc.LatestVersionID = &next
		api.mu.Unlock()
	}

	state := newMemoryTransferState()
	seq := 0
	ids := []string{
		"60000000-0000-4000-8000-000000000001",
		"60000000-0000-4000-8000-000000000002",
	}
	svc := transfer.New(api, state)
	svc.NewID = func() (string, error) {
		id := ids[seq]
		seq++
		return id, nil
	}

	input := transfer.Input{
		OperationID: opID,
		Path:        "a.html",
		DocumentID:  docID,
	}

	// First run captures baseVer before PUT, then fails with VERSION_CONFLICT because competingVer published during transfer.
	j, err := svc.Run(ctx, input)
	Expect(errors.Is(err, importer.ErrVersionConflict)).To(BeTrue(), "expected ErrVersionConflict, got %v", err)
	Expect(j.BaseVersionID).To(HaveValue(Equal(baseVer)))
	Expect(j.Phase).To(Equal("failed"))
	Expect(j.Response).NotTo(BeNil())
	Expect(j.Response.Status).To(Equal(409))

	saved, err := state.Load(opID)
	Expect(err).NotTo(HaveOccurred())
	Expect(saved.BaseVersionID).To(HaveValue(Equal(baseVer)))
	var finalReq struct {
		BaseVersionID *string `json:"base_version_id"`
	}
	Expect(json.Unmarshal(saved.FinalBody, &finalReq)).To(Succeed())
	Expect(finalReq.BaseVersionID).To(HaveValue(Equal(baseVer)))

	// Retry with the same operation ID must NEVER recapture competingVer and must preserve baseVer and 409 conflict.
	retryJournal, retryErr := svc.Run(ctx, input)
	Expect(errors.Is(retryErr, importer.ErrVersionConflict)).To(BeTrue())
	Expect(retryJournal.BaseVersionID).To(HaveValue(Equal(baseVer)))
	Expect(retryJournal.Response).NotTo(BeNil())
	Expect(retryJournal.Response.Status).To(Equal(409))

	savedAfter, err := state.Load(opID)
	Expect(err).NotTo(HaveOccurred())
	Expect(savedAfter.BaseVersionID).To(HaveValue(Equal(baseVer)))
	Expect(savedAfter.FinalBody).To(Equal(saved.FinalBody))

	// Confirm the API only ever saw baseVer on Import, never competeVer, and document latest stays competeVer.
	api.mu.Lock()
	Expect(api.importCalls).To(Equal(1))
	Expect(api.seenBaseIDs).To(Equal([]string{baseVer}))
	Expect(*api.doc.LatestVersionID).To(Equal(competeVer))
	api.mu.Unlock()
})
