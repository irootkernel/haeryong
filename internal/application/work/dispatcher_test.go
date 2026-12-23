package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

type store struct {
	app.Store
	tx app.WriteTx
}

func (s store) Write(_ context.Context, f func(app.WriteTx) error) error { return f(s.tx) }

type tx struct{ app.WriteTx }

func (tx) WorkJobs(int) ([]domain.Job, error) {
	return []domain.Job{{ID: "seal", Kind: "upload_seal"}, {ID: "derived", Kind: "derived_index"}, {ID: "import", Kind: "import"}}, nil
}

type processor struct {
	calls  *[]string
	cancel context.CancelFunc
}

func (p processor) Process(_ context.Context, id string) error {
	*p.calls = append(*p.calls, id)
	if id == "import" {
		p.cancel()
	}
	return nil
}
func (p processor) Sweep(context.Context) (bool, error) {
	*p.calls = append(*p.calls, "sweep")
	return true, nil
}

var _ = It("routes all three work kinds serially through the existing ledger and awaits cancellation", Label("unit"), func() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := []string{}
	p := processor{&calls, cancel}
	d := work.Dispatcher{Store: store{tx: tx{}}, Imports: p, Derived: p}
	Expect(d.Run(ctx)).To(Succeed())
	Expect(calls).To(Equal([]string{"sweep", "seal", "derived", "import"}))
})

type routerTx struct {
	app.WriteTx
	calls *[]string
}

func (t routerTx) DerivedWork(id string) (domain.DerivedWork, error) {
	return domain.DerivedWork{JobID: id, VersionID: "v", WorkKind: id}, nil
}
func (t routerTx) Job(id string) (domain.Job, error) {
	return domain.Job{ID: id, Kind: "derived_index", State: "completed"}, nil
}
func (t routerTx) ReferenceSearchTerminal(string) (bool, error) {
	*t.calls = append(*t.calls, "gate")
	return false, nil
}
func (t routerTx) SearchVersions(after string, _ int) ([]string, error) {
	if after == "" {
		return []string{"old", "new"}, nil
	}
	return nil, nil
}
func (t routerTx) EnqueueSearch(v string, _ int64) (string, error) {
	*t.calls = append(*t.calls, "search:"+v)
	return "", nil
}
func (t routerTx) EnqueueReferences(v string, _ int64) (string, error) {
	*t.calls = append(*t.calls, "references:"+v)
	return "", nil
}

var _ = It("RF07 router selects each maintenance kind and sweeps all versions search-first", Label("unit"), func() {
	calls := []string{}
	r := work.NewMaintenance(store{tx: routerTx{calls: &calls}}, nil)
	Expect(r.Process(context.Background(), "search")).To(Succeed())
	Expect(calls).To(BeEmpty())
	Expect(r.Process(context.Background(), "references")).To(Succeed())
	Expect(calls).To(Equal([]string{"gate"}))
	calls = nil
	done, err := r.Sweep(context.Background())
	Expect(err).NotTo(HaveOccurred())
	Expect(done).To(BeFalse())
	Expect(calls).To(Equal([]string{"search:old", "references:old", "search:new", "references:new"}))
	done, err = r.Sweep(context.Background())
	Expect(err).NotTo(HaveOccurred())
	Expect(done).To(BeTrue())
})

var _ = It("T00903 EP04 evaluates overflow-safe scan run-seconds boundaries and saturating elapsed folding", Label("unit"), func() {
	Expect(app.IsScanRunSecondsExhausted(1999, 2)).To(BeFalse())
	Expect(app.IsScanRunSecondsExhausted(2000, 2)).To(BeTrue())
	// Both 9223372036854775 and 9223372036854776 overflow signed int64 when multiplied by 1000.
	const hugeMaxRunSeconds = 9223372036854776
	Expect(app.IsScanRunSecondsExhausted(5000, hugeMaxRunSeconds)).To(BeFalse())
	Expect(app.IsScanRunSecondsExhausted(math.MaxInt64, hugeMaxRunSeconds)).To(BeFalse())
	Expect(app.IsScanRunSecondsExhausted(5000, 9223372036854775)).To(BeFalse())
	Expect(app.IsScanRunSecondsExhausted(math.MaxInt64, 9223372036854775)).To(BeTrue())

	t0 := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	s0 := t0.Format(time.RFC3339Nano)
	Expect(app.FoldScanElapsedMs(math.MaxInt64-10, &s0, t0.Add(50*time.Millisecond))).To(Equal(int64(math.MaxInt64)))
	Expect(app.FoldScanElapsedMs(500, &s0, t0.Add(-10*time.Second))).To(Equal(int64(500)))
})

type barrierStore struct {
	app.Store
	mu          sync.Mutex
	cfg         domain.Configuration
	run         domain.ScanRun
	jobs        map[string]domain.Job
	attempts    map[string][]domain.ProviderAttempt
	reconciles  map[string]string
	resources   map[string]domain.Resource
	resourceErr error
	permRev     int64
	commitFault error
}

type barrierTx struct {
	app.WriteTx
	s *barrierStore
}

func (s *barrierStore) Write(_ context.Context, fn func(app.WriteTx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fn(&barrierTx{s: s}); err != nil {
		return err
	}
	if s.commitFault != nil {
		err := s.commitFault
		s.commitFault = nil
		return err
	}
	return nil
}

func (s *barrierStore) Job(_ context.Context, id string) (domain.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[id]
	if !ok {
		return domain.Job{}, domain.ErrNotFound
	}
	return j, nil
}

func (t *barrierTx) Library() (domain.Library, error) {
	return domain.Library{ID: "lib", RuntimeGeneration: "rt-1"}, nil
}
func (t *barrierTx) Configuration() (domain.Configuration, error) {
	return t.s.cfg, nil
}
func (t *barrierTx) ScanRun(id string) (domain.ScanRun, error) {
	if id != t.s.run.JobID {
		return domain.ScanRun{}, domain.ErrNotFound
	}
	return t.s.run, nil
}
func (t *barrierTx) ScanCapturedVersions(_ string, after, _ int) ([]domain.ScanCapturedVersion, error) {
	if after > 0 {
		return nil, nil
	}
	return []domain.ScanCapturedVersion{{VersionOrdinal: 1, ProjectID: "p1", DocumentID: "d1", VersionID: "v1"}}, nil
}
func (t *barrierTx) Job(id string) (domain.Job, error) {
	j, ok := t.s.jobs[id]
	if !ok {
		return domain.Job{}, domain.ErrNotFound
	}
	return j, nil
}
func (t *barrierTx) NextProviderReconciliation(jobID string) (string, error) {
	if aid := t.s.reconciles[jobID]; aid != "" {
		return aid, nil
	}
	return "", domain.ErrNotFound
}
func (t *barrierTx) ClaimProviderReconciliation(jobID, _ string) error {
	delete(t.s.reconciles, jobID)
	return nil
}
func (t *barrierTx) CompleteProviderReconciliation(string, string) error { return nil }
func (t *barrierTx) GuardProviderLookup(string, string) error            { return nil }
func (t *barrierTx) RecordProviderLookup(string, string, domain.ProviderLookup) error {
	return nil
}
func (t *barrierTx) AuthState() (domain.AuthState, error) {
	return domain.AuthState{OwnerID: "owner", LibraryID: "lib", AuthEpoch: "ep-1"}, nil
}
func (t *barrierTx) RecoveryHold() (*domain.RecoveryHold, error) { return nil, nil }
func (t *barrierTx) ResourceRow(kind, id string) (domain.Resource, error) {
	if t.s.resourceErr != nil {
		return domain.Resource{}, t.s.resourceErr
	}
	if t.s.resources != nil {
		if r, ok := t.s.resources[kind+":"+id]; ok {
			return r, nil
		}
	}
	return domain.Resource{}, domain.ErrNotFound
}
func (t *barrierTx) CheckProviderPolicy(domain.ProviderAttempt) error { return nil }
func (t *barrierTx) MaintenanceIntent(jobID string) (domain.MaintenanceIntent, error) {
	return domain.MaintenanceIntent{
		JobID:          jobID,
		ScanJobID:      t.s.run.JobID,
		ItemID:         "item-" + jobID,
		ProjectID:      "p1",
		DocumentID:     "d1",
		VersionID:      "v1",
		AdmissionReady: true,
	}, nil
}
func (t *barrierTx) Object(hash string) (domain.Object, error) {
	return domain.Object{Hash: hash, Size: 4, State: "ready"}, nil
}
func (t *barrierTx) Scope(id string) (domain.ScopeState, error) {
	rev := t.s.permRev
	if rev == 0 {
		rev = 1
	}
	return domain.ScopeState{Project: domain.Project{ID: id, Lifecycle: "active", PermissionsRevision: rev}}, nil
}
func (t *barrierTx) Document(id string) (domain.Document, error) {
	return domain.Document{ID: id, ProjectID: "p1", Lifecycle: "active", LatestVersionID: "v1"}, nil
}
func (t *barrierTx) PublishedVersion(id string) (domain.Version, error) {
	return domain.Version{ID: id, DocumentID: "d1", Sequence: 1}, nil
}
func (t *barrierTx) ProviderAttempts(jobID string) ([]domain.ProviderAttempt, error) {
	return append([]domain.ProviderAttempt(nil), t.s.attempts[jobID]...), nil
}
func (t *barrierTx) Providers() *domain.ProviderRegistry { return nil }
func (t *barrierTx) ProviderAttempt(id string) (domain.ProviderAttempt, error) {
	for _, list := range t.s.attempts {
		for _, a := range list {
			if a.ID == id {
				return a, nil
			}
		}
	}
	return domain.ProviderAttempt{}, domain.ErrNotFound
}
func (t *barrierTx) ClaimJob(id string) (domain.Job, error) {
	j := t.s.jobs[id]
	if j.State != "queued" {
		return j, domain.ErrTransition
	}
	j.State = "running"
	j.AttemptGeneration++
	t.s.jobs[id] = j
	return j, nil
}
func (t *barrierTx) PrepareProviderAttempt(a domain.ProviderAttempt, _ []domain.ProviderInput) error {
	a.ApplyGeneration = a.Generation
	t.s.attempts[a.JobID] = append(t.s.attempts[a.JobID], a)
	return nil
}
func (t *barrierTx) DispatchProviderAttempt(id string) error {
	for jid, list := range t.s.attempts {
		for i, a := range list {
			if a.ID == id {
				a.State = "dispatching"
				a.MayHaveDispatched = true
				t.s.attempts[jid][i] = a
				return nil
			}
		}
	}
	return domain.ErrNotFound
}
func (t *barrierTx) ObserveProviderAttempt(id, state, reqID, sessID, reason string) error {
	for jid, list := range t.s.attempts {
		for i, a := range list {
			if a.ID == id {
				if a.State != "prepared" {
					a.MayHaveDispatched = true
				}
				a.State = state
				a.RequestID = reqID
				a.SessionID = sessID
				a.Reason = reason
				t.s.attempts[jid][i] = a
				return nil
			}
		}
	}
	return domain.ErrNotFound
}
func (t *barrierTx) SaveProviderResult(id string, o domain.Object) error {
	for jid, list := range t.s.attempts {
		for i, a := range list {
			if a.ID == id {
				a.State = "result_saved"
				a.ResultHash = o.Hash
				t.s.attempts[jid][i] = a
				return nil
			}
		}
	}
	return domain.ErrNotFound
}
func (t *barrierTx) ApplyProviderResult(id string, apply func(app.WriteTx) error) error {
	a, err := t.ProviderAttempt(id)
	if err != nil {
		return err
	}
	if apply != nil {
		if err := apply(t); err != nil {
			return err
		}
	}
	j := t.s.jobs[a.JobID]
	j.State = "completed"
	t.s.jobs[a.JobID] = j
	return nil
}
func (t *barrierTx) RequeueProviderJob(id string, expected int64) error {
	j := t.s.jobs[id]
	if j.State != "running" || j.AttemptGeneration != expected {
		return domain.ErrStaleWorker
	}
	j.State = "queued"
	j.Error = ""
	t.s.jobs[id] = j
	return nil
}
func (t *barrierTx) PauseProviderJob(id, reason string) error {
	j := t.s.jobs[id]
	j.State = "paused"
	j.Error = reason
	t.s.jobs[id] = j
	return nil
}
func (t *barrierTx) ConfirmStop(id string, expected int64) error {
	j := t.s.jobs[id]
	if j.AttemptGeneration != expected {
		return domain.ErrStaleWorker
	}
	j.State = "cancelled"
	t.s.jobs[id] = j
	return nil
}

type barrierBytes struct{}

func (barrierBytes) Put(ctx context.Context, r io.Reader, save func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	_, _ = io.ReadAll(r)
	o := domain.Object{Hash: strings.Repeat("b", 64), Size: 2, State: "ready"}
	return o, nil
}

type barrierDriver struct {
	atSend          chan string
	releaseSend     chan struct{}
	holdM1          chan struct{}
	ownerRan        chan string
	reconcileOutput sync.Map
	undrainedJobs   map[string]bool
}

func (d *barrierDriver) Execute(ctx context.Context, a domain.ProviderAttempt, _ []domain.ProviderInput, beforeSend func() error, _ func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	if a.JobID == "m1" || a.JobID == "m2" {
		select {
		case d.atSend <- a.JobID:
		default:
		}
		<-d.releaseSend
	}
	if err := beforeSend(); err != nil {
		return work.ProviderOutcome{LocalClosed: true, Reason: "dispatch_not_authorized"}, nil
	}
	if d.undrainedJobs != nil && d.undrainedJobs[a.JobID] {
		return work.ProviderOutcome{
			LocalClosed: false,
			State:       "outcome_unknown",
			Reason:      "transport_unknown",
			RequestID:   "req-" + a.ID,
			SessionID:   "sess-" + a.ID,
		}, nil
	}
	if a.JobID == "q1" {
		select {
		case d.ownerRan <- a.JobID:
		default:
		}
	}
	if a.JobID == "m1" {
		<-d.holdM1
	}
	return work.ProviderOutcome{
		LocalClosed:        true,
		State:              "result_saved",
		RequestID:          "req-" + a.ID,
		SessionID:          "sess-" + a.ID,
		CompletionObserved: true,
		Body:               io.NopCloser(bytes.NewReader([]byte("{}"))),
	}, nil
}

func (d *barrierDriver) Cancel(context.Context, domain.ProviderAttempt) error { return nil }
func (d *barrierDriver) Reconcile(_ context.Context, a domain.ProviderAttempt, outputAllowed bool) (work.ProviderOutcome, error) {
	d.reconcileOutput.Store(a.JobID, outputAllowed)
	return work.ProviderOutcome{
		LocalClosed: true,
		State:       "cancelled",
		Reason:      "cancel_confirmed",
		RequestID:   a.RequestID,
		SessionID:   a.SessionID,
	}, nil
}

var _ = It("T00903 EP01 C5 enforces Store.mu -> p.mu lock order, defers lowered cap-2-to-1 beforeSend to queued, and keeps owner/reconcile lanes independent", Label("unit"), func() {
	makeMaintScope := func(itemID string) json.RawMessage {
		raw, _ := json.Marshal(domain.ProviderScope{
			Purpose:     "body",
			PrincipalID: "owner",
			AuthEpoch:   "ep-1",
			ProviderID:  "codex",
			RequestSHA:  strings.Repeat("a", 64),
			Target:      json.RawMessage(`{"action":"maintenance","project_id":"p1","document_id":"d1","version_id":"v1"}`),
			Invocation: &domain.ProviderInvocation{
				Prompt: "{}",
				Maintenance: &domain.MaintenanceInvocation{
					ScanJobID: "scan-1",
					ItemID:    itemID,
					ProjectID: "p1",
					Explanations: []domain.MaintenanceExplanation{
						{ProjectID: "p1", DocumentID: "d1", VersionID: "v1", ObjectHash: strings.Repeat("c", 64), Size: 4},
					},
				},
			},
		})
		return raw
	}
	qScope, _ := json.Marshal(domain.ProviderScope{
		Purpose:     "body",
		PrincipalID: "owner",
		AuthEpoch:   "ep-1",
		ProviderID:  "codex",
		RequestSHA:  strings.Repeat("d", 64),
		Target:      json.RawMessage(`{"action":"question","project_id":"p1","document_id":"d1","version_id":"v1"}`),
		Invocation:  &domain.ProviderInvocation{Prompt: "owner question"},
	})
	st := &barrierStore{
		cfg: domain.Configuration{
			Revision: 1,
			Value:    json.RawMessage(`{"maintenance":{"max_concurrent_ai_jobs":2,"max_provider_attempts_per_run":5,"max_run_seconds":1800},"projects":{"p1":{"provider_id":"codex","maintenance":{"max_concurrent_ai_jobs":2}}}}`),
		},
		run: domain.ScanRun{
			JobID:          "scan-1",
			PrincipalID:    "owner",
			AuthKind:       "owner",
			Stage:          "inspect",
			RequestedScope: domain.ScanRequestedScope{ProjectIDs: []string{"p1"}},
			EffectivePolicy: domain.ScanPolicySnapshot{
				MaxConcurrentAIJobs:       2,
				MaxProviderAttemptsPerRun: 5,
				MaxRunSeconds:             1800,
			},
			PermissionsRevisions: map[string]int64{"p1": 1},
		},
		jobs: map[string]domain.Job{
			"scan-1": {ID: "scan-1", Kind: "scan", State: "running", AttemptGeneration: 2},
			"m1":     {ID: "m1", Kind: "maintenance", ParentID: "scan-1", State: "queued", AttemptGeneration: 1, Scope: makeMaintScope("item-1"), Permissions: map[string]int64{"p1": 1}},
			"m2":     {ID: "m2", Kind: "maintenance", ParentID: "scan-1", State: "queued", AttemptGeneration: 1, Scope: makeMaintScope("item-2"), Permissions: map[string]int64{"p1": 1}},
			"q1":     {ID: "q1", Kind: "question", State: "queued", AttemptGeneration: 1, Scope: qScope, Permissions: map[string]int64{"p1": 1}},
			"r1":     {ID: "r1", Kind: "maintenance", ParentID: "scan-1", State: "reconciling", AttemptGeneration: 2, Scope: makeMaintScope("item-r"), Permissions: map[string]int64{"p1": 1}},
		},
		attempts: map[string][]domain.ProviderAttempt{
			"r1": {{ID: "att-r1", JobID: "r1", Generation: 2, ApplyGeneration: 2, State: "outcome_unknown", Runtime: "rt-1", RequestSHA: strings.Repeat("a", 64), RequestID: "req-r1", SessionID: "sess-r1", MayHaveDispatched: true}},
		},
		reconciles: map[string]string{"r1": "att-r1"},
	}
	drv := &barrierDriver{
		atSend:      make(chan string, 4),
		releaseSend: make(chan struct{}),
		holdM1:      make(chan struct{}),
		ownerRan:    make(chan string, 2),
	}
	coord := &work.ProviderCoordinator{
		Store:  st,
		Driver: drv,
		Bytes:  barrierBytes{},
		Apply: func(tx app.WriteTx, a domain.ProviderAttempt) error {
			return tx.SaveProviderResult(a.ID, domain.Object{Hash: strings.Repeat("b", 64), Size: 2, State: "ready"})
		},
	}

	ctx := context.Background()
	Expect(coord.ScheduleProvider(ctx, "m1")).To(Succeed())
	Expect(coord.ScheduleProvider(ctx, "m2")).To(Succeed())

	Eventually(drv.atSend, 2*time.Second).Should(Receive())
	Eventually(drv.atSend, 2*time.Second).Should(Receive())

	// Lower max_concurrent_ai_jobs from 2 to 1 under Store.Write while m1 and m2
	// are both poised at beforeSend, and run concurrent ScheduleProvider/PollProvider
	// calls to exercise Store.mu -> p.mu lock ordering under -race.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = st.Write(ctx, func(tx app.WriteTx) error {
			st.cfg.Revision = 2
			st.cfg.Value = json.RawMessage(`{"maintenance":{"max_concurrent_ai_jobs":1,"max_provider_attempts_per_run":5,"max_run_seconds":1800},"projects":{"p1":{"provider_id":"codex","maintenance":{"max_concurrent_ai_jobs":1}}}}`)
			return nil
		})
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			_ = coord.PollProvider(ctx)
			_ = coord.ScheduleProvider(ctx, "m1")
		}
	}()
	wg.Wait()

	close(drv.releaseSend)

	// m2 must be deferred before send, its prepared attempt marked cancel_before_dispatch
	// with MayHaveDispatched=false, and m2 returned to queued while m1 stays running.
	Eventually(func() string {
		j, _ := st.Job(ctx, "m2")
		return j.State
	}, 2*time.Second).Should(Equal("queued"))
	Expect(coord.PollProvider(ctx)).To(Succeed())

	st.mu.Lock()
	m2Attempts := append([]domain.ProviderAttempt(nil), st.attempts["m2"]...)
	st.mu.Unlock()
	Expect(m2Attempts).To(HaveLen(1))
	Expect(m2Attempts[0].State).To(Equal("cancelled"))
	Expect(m2Attempts[0].Reason).To(Equal("cancel_before_dispatch"))
	Expect(m2Attempts[0].MayHaveDispatched).To(BeFalse())

	// While m1 holds the single automatic slot, re-scheduling m2 is a no-op (stays queued),
	// whereas explicit owner q1 and reconcile_only r1 proceed in their independent lanes (X12).
	Expect(coord.ScheduleProvider(ctx, "m2")).To(Succeed())
	jM2, _ := st.Job(ctx, "m2")
	Expect(jM2.State).To(Equal("queued"))

	Expect(coord.ScheduleProvider(ctx, "q1")).To(Succeed())
	Expect(coord.ScheduleProvider(ctx, "r1")).To(Succeed())
	Eventually(drv.ownerRan, 2*time.Second).Should(Receive(Equal("q1")))
	Eventually(func() string {
		_ = coord.PollProvider(ctx)
		j, _ := st.Job(ctx, "q1")
		return j.State
	}, 2*time.Second).Should(Equal("completed"))
	Eventually(func() string {
		_ = coord.PollProvider(ctx)
		j, _ := st.Job(ctx, "r1")
		return j.State
	}, 2*time.Second).Should(Equal("paused"))

	// Release m1, collect it, and verify m2 can now be scheduled and completed.
	close(drv.holdM1)
	Eventually(func() string {
		_ = coord.PollProvider(ctx)
		j, _ := st.Job(ctx, "m1")
		return j.State
	}, 2*time.Second).Should(Equal("completed"))
	Expect(coord.StopProviders()).To(Succeed())

	Expect(coord.ScheduleProvider(ctx, "m2")).To(Succeed())
	Eventually(func() string {
		_ = coord.PollProvider(ctx)
		j, _ := st.Job(ctx, "m2")
		return j.State
	}, 2*time.Second).Should(Equal("completed"))
	Expect(coord.StopProviders()).To(Succeed())

	// Verify r1 (non-exhausted, non-cancelled) passed outputAllowed == true to Reconcile.
	r1OutAllowed, ok := drv.reconcileOutput.Load("r1")
	Expect(ok).To(BeTrue())
	Expect(r1OutAllowed).To(Equal(true))

	// Verify C5 §2.2.1 synchronous running-job filter: an unattributed stale running job
	// without result_saved/lookup/cancel is ignored by ScheduleProvider (stays running, never paused),
	// whereas a running job with a matching result_saved attempt (ApplyGeneration == AttemptGeneration)
	// is scheduled and applied to completed.
	st.mu.Lock()
	st.jobs["m_stale"] = domain.Job{ID: "m_stale", Kind: "maintenance", ParentID: "scan-1", State: "running", AttemptGeneration: 2, Scope: makeMaintScope("item-stale"), Permissions: map[string]int64{"p1": 1}}
	st.jobs["m_saved"] = domain.Job{ID: "m_saved", Kind: "maintenance", ParentID: "scan-1", State: "running", AttemptGeneration: 2, Scope: makeMaintScope("item-saved"), Permissions: map[string]int64{"p1": 1}}
	st.attempts["m_saved"] = []domain.ProviderAttempt{{ID: "att-saved", JobID: "m_saved", Generation: 2, ApplyGeneration: 2, State: "result_saved", ResultHash: strings.Repeat("b", 64), Runtime: "rt-1", RequestSHA: strings.Repeat("a", 64), MayHaveDispatched: true}}
	st.run.Report.BudgetExhausted = true
	st.jobs["r_exh"] = domain.Job{ID: "r_exh", Kind: "maintenance", ParentID: "scan-1", State: "reconciling", AttemptGeneration: 2, Scope: makeMaintScope("item-rexh"), Permissions: map[string]int64{"p1": 1}}
	st.attempts["r_exh"] = []domain.ProviderAttempt{{ID: "att-rexh", JobID: "r_exh", Generation: 2, ApplyGeneration: 2, State: "outcome_unknown", Runtime: "rt-1", RequestSHA: strings.Repeat("a", 64), RequestID: "req-rexh", SessionID: "sess-rexh", MayHaveDispatched: true}}
	st.reconciles["r_exh"] = "att-rexh"
	st.mu.Unlock()

	Expect(coord.ScheduleProvider(ctx, "m_stale")).To(Succeed())
	jStale, _ := st.Job(ctx, "m_stale")
	Expect(jStale.State).To(Equal("running"))

	Expect(coord.ScheduleProvider(ctx, "m_saved")).To(Succeed())
	Eventually(func() string {
		_ = coord.PollProvider(ctx)
		j, _ := st.Job(ctx, "m_saved")
		return j.State
	}, 2*time.Second).Should(Equal("completed"))

	// Verify C5 §4.3.2: reconciling a child of an exhausted scan passes outputAllowed == false (includeTurns == false).
	Expect(coord.ScheduleProvider(ctx, "r_exh")).To(Succeed())
	Eventually(func() string {
		_ = coord.PollProvider(ctx)
		j, _ := st.Job(ctx, "r_exh")
		return j.State
	}, 2*time.Second).Should(Equal("paused"))
	Expect(coord.StopProviders()).To(Succeed())
	rExhOutAllowed, ok := drv.reconcileOutput.Load("r_exh")
	Expect(ok).To(BeTrue())
	Expect(rExhOutAllowed).To(Equal(false))

	// (1) Verify post-callback Commit failure in ScheduleProvider rolls back only the allocated phase
	// and closes its done channel so overlapping PollProvider and StopProviders never hang.
	commitErr := errors.New("simulated post-callback commit failure")
	st.mu.Lock()
	st.run.Report.BudgetExhausted = false
	st.jobs["m_commit_fault"] = domain.Job{ID: "m_commit_fault", Kind: "maintenance", ParentID: "scan-1", State: "queued", AttemptGeneration: 1, Scope: makeMaintScope("item-cf"), Permissions: map[string]int64{"p1": 1}}
	st.commitFault = commitErr
	st.mu.Unlock()

	Expect(coord.ScheduleProvider(ctx, "m_commit_fault")).To(MatchError(commitErr))
	Expect(coord.PollProvider(ctx)).To(Succeed())
	Expect(coord.StopProviders()).To(Succeed())

	// Once commitFault is cleared, m_commit_fault can be scheduled and completed normally.
	Expect(coord.ScheduleProvider(ctx, "m_commit_fault")).To(Succeed())
	Eventually(func() string {
		_ = coord.PollProvider(ctx)
		j, _ := st.Job(ctx, "m_commit_fault")
		return j.State
	}, 2*time.Second).Should(Equal("completed"))
	Expect(coord.StopProviders()).To(Succeed())

	// (2) Verify an owned driver invocation with LocalClosed=false records unsafe drain evidence,
	// keeps PollProvider usable, and holds the automatic slot unavailable until Reconcile settles it.
	drv.undrainedJobs = map[string]bool{"m_undrained": true}
	st.mu.Lock()
	st.jobs["m_undrained"] = domain.Job{ID: "m_undrained", Kind: "maintenance", ParentID: "scan-1", State: "queued", AttemptGeneration: 1, Scope: makeMaintScope("item-undr"), Permissions: map[string]int64{"p1": 1}}
	st.jobs["m_blocked"] = domain.Job{ID: "m_blocked", Kind: "maintenance", ParentID: "scan-1", State: "queued", AttemptGeneration: 1, Scope: makeMaintScope("item-blk"), Permissions: map[string]int64{"p1": 1}}
	st.mu.Unlock()

	Expect(coord.ScheduleProvider(ctx, "m_undrained")).To(Succeed())
	Eventually(func() string {
		Expect(coord.PollProvider(ctx)).To(Succeed())
		j, _ := st.Job(ctx, "m_undrained")
		return j.State
	}, 2*time.Second).Should(Equal("paused"))

	// Because m_undrained returned LocalClosed=false, its automatic slot remains unavailable
	// (m_blocked stays queued), and StopProviders reports unsafe drain diagnostics.
	Expect(coord.ScheduleProvider(ctx, "m_blocked")).To(Succeed())
	jBlocked, _ := st.Job(ctx, "m_blocked")
	Expect(jBlocked.State).To(Equal("queued"))

	stopDiag := coord.StopProviders()
	Expect(stopDiag).To(HaveOccurred())
	Expect(work.ProviderRestartDiagnostics(stopDiag)).To(BeFalse())

	// Even after status-only Reconcile (LocalClosed=true on the new lookup process)
	// and synthetic cancel normalization (without a driver), the independent reconcile
	// lane settles SQLite state while preserving earlier automatic slot uncertainty
	// (fail-closed until restart).
	st.mu.Lock()
	undrAtt := st.attempts["m_undrained"][0].ID
	st.jobs["m_undrained"] = domain.Job{ID: "m_undrained", Kind: "maintenance", ParentID: "scan-1", State: "reconciling", AttemptGeneration: 2, Scope: makeMaintScope("item-undr"), Permissions: map[string]int64{"p1": 1}}
	st.reconciles["m_undrained"] = undrAtt
	st.mu.Unlock()

	Expect(coord.ScheduleProvider(ctx, "m_undrained")).To(Succeed())
	Eventually(func() string {
		_ = coord.PollProvider(ctx)
		j, _ := st.Job(ctx, "m_undrained")
		return j.State
	}, 2*time.Second).Should(Equal("paused"))
	Expect(coord.StopProviders()).To(HaveOccurred())

	// Status-only Reconcile must NOT release the earlier undrained automatic reservation.
	Expect(coord.ScheduleProvider(ctx, "m_blocked")).To(Succeed())
	jBlocked, _ = st.Job(ctx, "m_blocked")
	Expect(jBlocked.State).To(Equal("queued"))

	// Synthetic cancel normalization (CancelRequested=true, no driver call) also settles
	// m_undrained in laneReconcile without releasing the earlier undrained automatic slot.
	st.mu.Lock()
	jUndr := st.jobs["m_undrained"]
	jUndr.CancelRequested = true
	st.jobs["m_undrained"] = jUndr
	st.mu.Unlock()

	Expect(coord.ScheduleProvider(ctx, "m_undrained")).To(Succeed())
	Eventually(func() string {
		_ = coord.PollProvider(ctx)
		j, _ := st.Job(ctx, "m_undrained")
		return j.State
	}, 2*time.Second).Should(Equal("cancelled"))

	Expect(coord.ScheduleProvider(ctx, "m_blocked")).To(Succeed())
	jBlocked, _ = st.Job(ctx, "m_blocked")
	Expect(jBlocked.State).To(Equal("queued"))

	stopDiagAfter := coord.StopProviders()
	Expect(stopDiagAfter).To(HaveOccurred())
	Expect(work.ProviderRestartDiagnostics(stopDiagAfter)).To(BeFalse())
})

var _ = It("T00904 R01 scheduled reconcile recovers settled output when new-send attempt budget is exhausted, switches to status-only on current revocation, and rolls back claim on retryable authoritative read failure", Label("unit"), func() {
	makeScheduledMaintScope := func(jobID string) json.RawMessage {
		raw, _ := json.Marshal(domain.ProviderScope{
			Purpose:     "body",
			PrincipalID: "owner",
			AuthEpoch:   "ep-1",
			ProviderID:  "codex",
			RequestSHA:  strings.Repeat("a", 64),
			Target:      json.RawMessage(`{"action":"maintenance","project_id":"p1","document_id":"d1","version_id":"v1"}`),
			Invocation: &domain.ProviderInvocation{
				Prompt: "{}",
				Maintenance: &domain.MaintenanceInvocation{
					ScanJobID: "scan-sched",
					ItemID:    "item-" + jobID,
					ProjectID: "p1",
					Explanations: []domain.MaintenanceExplanation{
						{ProjectID: "p1", DocumentID: "d1", VersionID: "v1", ObjectHash: strings.Repeat("c", 64), Size: 4},
					},
				},
			},
		})
		return raw
	}
	st := &barrierStore{
		cfg: domain.Configuration{
			Revision: 1,
			Value:    json.RawMessage(`{"maintenance":{"max_concurrent_ai_jobs":1,"max_provider_attempts_per_run":1,"max_run_seconds":1800,"auto_apply":{"related_explanation":"propose","topic_assignment":"propose","freshness_assessment":"propose"},"content_generation":"propose"},"projects":{"p1":{"provider_id":"codex"}}}`),
		},
		run: domain.ScanRun{
			JobID:          "scan-sched",
			PrincipalID:    "owner",
			AuthKind:       "owner",
			Stage:          "inspect",
			RequestedScope: domain.ScanRequestedScope{ProjectIDs: []string{"p1"}},
			ScheduleTrigger: &domain.ScheduleTriggerReport{
				OccurrenceID: "occ-1",
				ScheduleKey:  "library",
				Outcome:      "triggered",
				JobID:        "scan-sched",
			},
			EffectivePolicy: domain.ScanPolicySnapshot{
				MaxConcurrentAIJobs:       1,
				MaxProviderAttemptsPerRun: 1,
				MaxRunSeconds:             1800,
				AutoApply: domain.ScanAutoApplyPolicy{
					RelatedExplanation:  "propose",
					TopicAssignment:     "propose",
					FreshnessAssessment: "propose",
				},
				ContentGeneration: "propose",
			},
			PermissionsRevisions: map[string]int64{"p1": 1},
		},
		jobs: map[string]domain.Job{
			"scan-sched": {ID: "scan-sched", Kind: "scan", State: "paused", AttemptGeneration: 2},
			"r_budget":   {ID: "r_budget", Kind: "maintenance", ParentID: "scan-sched", State: "reconciling", AttemptGeneration: 2, Scope: makeScheduledMaintScope("r_budget"), Permissions: map[string]int64{"p1": 1}},
			"r_revoked":  {ID: "r_revoked", Kind: "maintenance", ParentID: "scan-sched", State: "reconciling", AttemptGeneration: 2, Scope: makeScheduledMaintScope("r_revoked"), Permissions: map[string]int64{"p1": 1}},
			"r_readerr":  {ID: "r_readerr", Kind: "maintenance", ParentID: "scan-sched", State: "reconciling", AttemptGeneration: 2, Scope: makeScheduledMaintScope("r_readerr"), Permissions: map[string]int64{"p1": 1}},
		},
		attempts: map[string][]domain.ProviderAttempt{
			"r_budget":  {{ID: "att-rb", JobID: "r_budget", Generation: 2, ApplyGeneration: 2, State: "outcome_unknown", Runtime: "rt-1", RequestSHA: strings.Repeat("a", 64), RequestID: "req-rb", SessionID: "sess-rb", MayHaveDispatched: true}},
			"r_revoked": {{ID: "att-rr", JobID: "r_revoked", Generation: 2, ApplyGeneration: 2, State: "outcome_unknown", Runtime: "rt-1", RequestSHA: strings.Repeat("a", 64), RequestID: "req-rr", SessionID: "sess-rr", MayHaveDispatched: true}},
			"r_readerr": {{ID: "att-re", JobID: "r_readerr", Generation: 2, ApplyGeneration: 2, State: "outcome_unknown", Runtime: "rt-1", RequestSHA: strings.Repeat("a", 64), RequestID: "req-re", SessionID: "sess-re", MayHaveDispatched: true}},
		},
		reconciles: map[string]string{
			"r_budget":  "att-rb",
			"r_revoked": "att-rr",
			"r_readerr": "att-re",
		},
	}
	drv := &barrierDriver{}
	coord := &work.ProviderCoordinator{
		Store:  st,
		Driver: drv,
		Bytes:  barrierBytes{},
	}
	ctx := context.Background()

	// 1. Even with max_provider_attempts_per_run=1 already spent by the dispatched attempt,
	// scheduled reconciliation passes outputAllowed == true (never blocked by new-send budget).
	Expect(coord.Process(ctx, "r_budget")).To(Succeed())
	outBudget, ok := drv.reconcileOutput.Load("r_budget")
	Expect(ok).To(BeTrue())
	Expect(outBudget).To(Equal(true))

	// 2. When project permissions_revision advances (revoking current authority),
	// scheduled reconciliation switches to status-only (outputAllowed == false).
	st.mu.Lock()
	st.permRev = 2
	st.mu.Unlock()
	Expect(coord.Process(ctx, "r_revoked")).To(Succeed())
	outRevoked, ok := drv.reconcileOutput.Load("r_revoked")
	Expect(ok).To(BeTrue())
	Expect(outRevoked).To(Equal(false))

	// 3. When an authoritative read fails transiently (resourceErr), Process returns the error
	// without invoking Reconcile and without consuming the reconciliation intent, so a retry succeeds.
	readBoom := errors.New("transient authoritative resource read failure")
	st.mu.Lock()
	st.permRev = 1
	st.resourceErr = readBoom
	st.mu.Unlock()
	Expect(coord.Process(ctx, "r_readerr")).To(MatchError(readBoom))
	_, calledOnErr := drv.reconcileOutput.Load("r_readerr")
	Expect(calledOnErr).To(BeFalse())

	st.mu.Lock()
	st.resourceErr = nil
	st.reconciles["r_readerr"] = "att-re"
	st.mu.Unlock()
	Expect(coord.Process(ctx, "r_readerr")).To(Succeed())
	outRetry, ok := drv.reconcileOutput.Load("r_readerr")
	Expect(ok).To(BeTrue())
	Expect(outRetry).To(Equal(true))
})
