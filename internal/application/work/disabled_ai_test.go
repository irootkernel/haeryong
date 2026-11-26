package work_test

import (
	"context"
	"encoding/json"
	"io"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

type disabledAIFakeTx struct {
	app.WriteTx
	job                domain.Job
	attempts           []domain.ProviderAttempt
	claimed            bool
	pausedReason       string
	confirmedStop      bool
	cancelled          bool
	cancelJobCalled    bool
	confirmStopLeavesC bool
	applied            bool
}

func (f *disabledAIFakeTx) Job(id string) (domain.Job, error) {
	if f.job.ID != id {
		return domain.Job{}, domain.ErrNotFound
	}
	return f.job, nil
}

func (f *disabledAIFakeTx) JobRow(id string) (domain.Job, error) {
	return f.Job(id)
}

func (f *disabledAIFakeTx) ProviderAttempts(id string) ([]domain.ProviderAttempt, error) {
	return f.attempts, nil
}

func (f *disabledAIFakeTx) NextProviderReconciliation(id string) (string, error) {
	return "", domain.ErrNotFound
}

func (f *disabledAIFakeTx) Library() (domain.Library, error) {
	return domain.Library{RuntimeGeneration: "rt-1", UnfiledProjectID: "proj-1"}, nil
}

func (f *disabledAIFakeTx) AuthState() (domain.AuthState, error) {
	return domain.AuthState{OwnerID: "owner-1", AuthEpoch: "epoch-1"}, nil
}

func (f *disabledAIFakeTx) RecoveryHold() (*domain.RecoveryHold, error) {
	return nil, nil
}

func (f *disabledAIFakeTx) CheckProviderPolicy(domain.ProviderAttempt) error {
	return nil
}

func (f *disabledAIFakeTx) GenerationLink(string) (domain.GenerationLink, error) {
	return domain.GenerationLink{}, domain.ErrNotFound
}

func (f *disabledAIFakeTx) Scope(projectID string) (domain.ScopeState, error) {
	return domain.ScopeState{
		ConfigRevision: 1,
		Project:        domain.Project{ID: projectID, PermissionsRevision: 1},
	}, nil
}

func (f *disabledAIFakeTx) Object(hash string) (domain.Object, error) {
	return domain.Object{Hash: hash, Size: 12, State: "ready"}, nil
}

func (f *disabledAIFakeTx) ProviderInputs(attemptID string) ([]domain.ProviderInput, error) {
	return nil, nil
}

func (f *disabledAIFakeTx) ClaimJob(id string) (domain.Job, error) {
	f.claimed = true
	f.job.State = "running"
	f.job.AttemptGeneration++
	return f.job, nil
}

func (f *disabledAIFakeTx) PauseProviderJob(id, reason string) error {
	f.pausedReason = reason
	f.job.State = "paused"
	f.job.Error = reason
	return nil
}

func (f *disabledAIFakeTx) CancelJob(id string) (domain.Job, error) {
	f.cancelJobCalled = true
	f.job.CancelRequested = true
	f.job.State = "cancelling"
	return f.job, nil
}

func (f *disabledAIFakeTx) ConfirmStop(id string, generation int64) error {
	f.confirmedStop = true
	if f.confirmStopLeavesC {
		f.job.State = "cancelling"
		return nil
	}
	f.cancelled = true
	f.job.State = "cancelled"
	return nil
}

func (f *disabledAIFakeTx) ApplyProviderResult(attemptID string, fn func(app.WriteTx) error) error {
	f.applied = true
	if fn != nil {
		return fn(f)
	}
	return nil
}

type disabledAIFakeStore struct {
	app.Store
	tx *disabledAIFakeTx
}

func (s *disabledAIFakeStore) Job(_ context.Context, id string) (domain.Job, error) {
	return s.tx.Job(id)
}

func (s *disabledAIFakeStore) Write(_ context.Context, fn func(app.WriteTx) error) error {
	return fn(s.tx)
}

type spyProviderBytes struct {
	readCalled bool
}

func (b *spyProviderBytes) Put(context.Context, io.Reader, func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	return domain.Object{}, nil
}

func (b *spyProviderBytes) Read(context.Context, domain.Object, domain.Pin, func(io.ReadSeeker) error) error {
	b.readCalled = true
	return nil
}

type spyProviderDriver struct {
	executed   bool
	reconciled bool
}

func (d *spyProviderDriver) Execute(context.Context, domain.ProviderAttempt, []domain.ProviderInput, func() error, func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	d.executed = true
	return work.ProviderOutcome{}, nil
}

func (d *spyProviderDriver) Cancel(context.Context, domain.ProviderAttempt) error { return nil }

func (d *spyProviderDriver) Reconcile(context.Context, domain.ProviderAttempt, bool) (work.ProviderOutcome, error) {
	d.reconciled = true
	return work.ProviderOutcome{}, nil
}

var _ = It("Disabled ProviderCoordinator pauses queued and running saved continuations without claiming, reading bytes, or applying", Label("unit"), func() {
	ctx := context.Background()
	target, _ := json.Marshal(map[string]string{"project_id": "proj-1"})
	scope, _ := json.Marshal(domain.ProviderScope{
		ProviderID:  "codex",
		PrincipalID: "owner-1",
		AuthEpoch:   "epoch-1",
		Target:      target,
		RequestSHA:  "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	})

	// 1. Queued saved continuation with non-nil Bytes and nil Apply must pause BEFORE Read or ClaimJob.
	txQueued := &disabledAIFakeTx{
		job: domain.Job{
			ID:                "job-cont",
			Kind:              "question",
			State:             "queued",
			AttemptGeneration: 2,
			Scope:             scope,
			ConfigRevision:    1,
			Permissions:       map[string]int64{"proj-1": 1},
		},
		attempts: []domain.ProviderAttempt{{
			ID:              "att-1",
			JobID:           "job-cont",
			Generation:      2,
			ApplyGeneration: 3,
			Runtime:         "rt-1",
			State:           "result_saved",
			RequestSHA:      "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			ResultHash:      "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		}},
	}
	bytesSpy := &spyProviderBytes{}
	driverSpy := &spyProviderDriver{}
	coord := &work.ProviderCoordinator{
		Store:    &disabledAIFakeStore{tx: txQueued},
		Bytes:    bytesSpy,
		Driver:   driverSpy,
		Disabled: true,
	}
	Expect(coord.Process(ctx, "job-cont")).To(MatchError(domain.ErrReconciliation))
	Expect(txQueued.claimed).To(BeFalse(), "disabled coordinator must never call ClaimJob on saved continuation")
	Expect(txQueued.applied).To(BeFalse(), "disabled coordinator must never apply saved continuation")
	Expect(bytesSpy.readCalled).To(BeFalse(), "disabled coordinator must pause before reading saved object bytes")
	Expect(driverSpy.executed).To(BeFalse())
	Expect(txQueued.job.State).To(Equal("paused"))
	Expect(txQueued.pausedReason).To(Equal("saved_result_unavailable"))

	// 2. Running saved result under Disabled must pause without applying.
	txRunning := &disabledAIFakeTx{
		job: domain.Job{
			ID:                "job-run-saved",
			Kind:              "generation",
			State:             "running",
			AttemptGeneration: 2,
			Scope:             scope,
		},
		attempts: []domain.ProviderAttempt{{
			ID:              "att-2",
			JobID:           "job-run-saved",
			Generation:      2,
			ApplyGeneration: 2,
			Runtime:         "rt-1",
			State:           "result_saved",
			ResultHash:      "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
		}},
	}
	coordRun := &work.ProviderCoordinator{
		Store:    &disabledAIFakeStore{tx: txRunning},
		Bytes:    bytesSpy,
		Driver:   driverSpy,
		Disabled: true,
	}
	Expect(coordRun.Process(ctx, "job-run-saved")).To(Succeed())
	Expect(txRunning.applied).To(BeFalse())
	Expect(txRunning.job.State).To(Equal("paused"))
	Expect(txRunning.pausedReason).To(Equal("saved_result_unavailable"))

	// 3. Queued job without saved result pauses with provider_unavailable even if Driver is non-nil.
	txPlain := &disabledAIFakeTx{
		job: domain.Job{
			ID:                "job-queued",
			Kind:              "generation",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             scope,
		},
	}
	coordPlain := &work.ProviderCoordinator{
		Store:    &disabledAIFakeStore{tx: txPlain},
		Driver:   driverSpy,
		Disabled: true,
	}
	Expect(coordPlain.Process(ctx, "job-queued")).To(Succeed())
	Expect(driverSpy.executed).To(BeFalse())
	Expect(txPlain.claimed).To(BeFalse())
	Expect(txPlain.job.State).To(Equal("paused"))
	Expect(txPlain.pausedReason).To(Equal("provider_unavailable"))
})

var _ = It("DisabledScans settles cancelling scans to cancelled, pauses queued/interrupted scans, and exposes no scheduler interfaces", Label("unit"), func() {
	ctx := context.Background()

	// Verify DisabledScans intentionally does NOT implement schedule/deadline polling interfaces.
	var proc work.Processor = work.DisabledScans{}
	_, hasSchedules := proc.(interface {
		PollSchedules(context.Context) error
		StopSchedules() error
	})
	_, hasDeadlines := proc.(interface {
		PollScanDeadlines(context.Context) error
	})
	Expect(hasSchedules).To(BeFalse())
	Expect(hasDeadlines).To(BeFalse())

	// 1. Interrupted scan without CancelRequested -> paused with ai_disabled.
	txInt := &disabledAIFakeTx{job: domain.Job{ID: "scan-int", Kind: "scan", State: "interrupted", AttemptGeneration: 2}}
	Expect(work.DisabledScans{Store: &disabledAIFakeStore{tx: txInt}}.Process(ctx, "scan-int")).To(Succeed())
	Expect(txInt.job.State).To(Equal("paused"))
	Expect(txInt.pausedReason).To(Equal("ai_disabled"))

	// 2. Queued scan -> paused with ai_disabled.
	txQueued := &disabledAIFakeTx{job: domain.Job{ID: "scan-q", Kind: "scan", State: "queued", AttemptGeneration: 1}}
	Expect(work.DisabledScans{Store: &disabledAIFakeStore{tx: txQueued}}.Process(ctx, "scan-q")).To(Succeed())
	Expect(txQueued.job.State).To(Equal("paused"))
	Expect(txQueued.pausedReason).To(Equal("ai_disabled"))

	// 3. Cancelling scan -> ConfirmStop finalizes to cancelled.
	txCancel := &disabledAIFakeTx{job: domain.Job{ID: "scan-c", Kind: "scan", State: "cancelling", CancelRequested: true, AttemptGeneration: 2}}
	Expect(work.DisabledScans{Store: &disabledAIFakeStore{tx: txCancel}}.Process(ctx, "scan-c")).To(Succeed())
	Expect(txCancel.confirmedStop).To(BeTrue())
	Expect(txCancel.job.State).To(Equal("cancelled"))

	// 4. Mid-stage fenced scan where ConfirmStop leaves state='cancelling' -> paused with ai_disabled so WorkJobs does not spin.
	txFenced := &disabledAIFakeTx{
		job:                domain.Job{ID: "scan-fenced", Kind: "scan", State: "cancelling", CancelRequested: true, AttemptGeneration: 2},
		confirmStopLeavesC: true,
	}
	Expect(work.DisabledScans{Store: &disabledAIFakeStore{tx: txFenced}}.Process(ctx, "scan-fenced")).To(Succeed())
	Expect(txFenced.confirmedStop).To(BeTrue())
	Expect(txFenced.job.State).To(Equal("paused"))
	Expect(txFenced.pausedReason).To(Equal("ai_disabled"))
})
