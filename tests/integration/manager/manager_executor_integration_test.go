package manager_integration_test

import (
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/adapters/foundation"
	"haeryong.local/haeryong/internal/adapters/gitreader"
	sourcefiles "haeryong.local/haeryong/internal/adapters/source"
	appmanager "haeryong.local/haeryong/internal/application/manager"
	"haeryong.local/haeryong/internal/application/scan"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

type fakeManagerDriver struct {
	exec   func(context.Context, domain.ProviderAttempt, []domain.ProviderInput, func() error, func(work.ProviderProgress) error) (work.ProviderOutcome, error)
	cancel func(context.Context, domain.ProviderAttempt) error
}

func (f fakeManagerDriver) Execute(ctx context.Context, att domain.ProviderAttempt, inputs []domain.ProviderInput, markDispatched func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	return f.exec(ctx, att, inputs, markDispatched, ack)
}

func (f fakeManagerDriver) Cancel(ctx context.Context, att domain.ProviderAttempt) error {
	if f.cancel != nil {
		return f.cancel(ctx, att)
	}
	return nil
}

func (fakeManagerDriver) Reconcile(context.Context, domain.ProviderAttempt, bool) (work.ProviderOutcome, error) {
	return work.ProviderOutcome{}, nil
}

type managerExecFixture struct {
	ctx     context.Context
	profile service.Profile
	store   *foundation.Store
	closer  func() error
}

func newManagerExecFixture() *managerExecFixture {
	ctx := context.Background()
	tmpDir := GinkgoT().TempDir()
	profile, err := service.Initialize(service.Selection{
		Profile: "mgr-exec-test",
		DataDir: filepath.Join(tmpDir, "data"),
	})
	Expect(err).NotTo(HaveOccurred())

	store := foundation.New(nil)
	state, closer, err := store.Prepare(ctx, profile)
	Expect(err).NotTo(HaveOccurred())
	Expect(state.Ready).To(BeTrue())

	reg := domain.NewProviderRegistry(domain.ProviderDeclaration{
		ID:               "claude",
		TransportID:      "dolgorae",
		Version:          "2.1.356",
		AuthModes:        []string{"subscription"},
		ApprovalPolicies: []string{"never"},
	})
	store.SetProviderRegistry(reg)

	f := &managerExecFixture{ctx: ctx, profile: profile, store: store, closer: closer}
	DeferCleanup(func() { Expect(f.closer()).To(Succeed()) })
	return f
}

func (f *managerExecFixture) restart() {
	Expect(f.closer()).To(Succeed())
	store := foundation.New(nil)
	state, closer, err := store.Prepare(f.ctx, f.profile)
	Expect(err).NotTo(HaveOccurred())
	Expect(state.Ready).To(BeTrue())
	reg := domain.NewProviderRegistry(domain.ProviderDeclaration{
		ID:               "claude",
		TransportID:      "dolgorae",
		Version:          "2.1.356",
		AuthModes:        []string{"subscription"},
		ApprovalPolicies: []string{"never"},
	})
	store.SetProviderRegistry(reg)
	f.store = store
	f.closer = closer
}

func (f *managerExecFixture) newManagerService() *appmanager.Service {
	reg := domain.NewProviderRegistry(domain.ProviderDeclaration{
		ID:               "claude",
		TransportID:      "dolgorae",
		Version:          "2.1.356",
		AuthModes:        []string{"subscription"},
		ApprovalPolicies: []string{"never"},
	})
	files := sourcefiles.ManagedFilesWithProviders(GinkgoT().TempDir(), reg, nil, nil, nil)
	mgr := appmanager.New(f.store, f.store, gitreader.New(), files, reg)
	mgr.Now = func() time.Time { return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC) }
	return mgr
}

func (f *managerExecFixture) seedQueuedManagerJob(reqSHA string) string {
	jobID, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
		cur, err := tx.Configuration()
		if err != nil {
			return err
		}
		var cfg map[string]any
		Expect(json.Unmarshal(cur.Value, &cfg)).To(Succeed())
		ai, _ := cfg["ai"].(map[string]any)
		if ai == nil {
			ai = map[string]any{}
			cfg["ai"] = ai
		}
		ai["enabled"] = true
		ai["providers"] = map[string]any{"claude": true}
		ai["defaults"] = map[string]any{"manager": "claude"}
		rawCfg, err := json.Marshal(cfg)
		if err != nil {
			return err
		}
		if err := tx.SetConfiguration(domain.Configuration{Revision: cur.Revision + 1, Value: rawCfg, Actor: "test"}, cur.Revision); err != nil {
			return err
		}
		owner, err := tx.AuthState()
		if err != nil {
			return err
		}
		scopeRaw, err := json.Marshal(map[string]any{
			"scope_kind":   "library",
			"provider_id":  "claude",
			"principal_id": owner.OwnerID,
			"auth_epoch":   owner.AuthEpoch,
		})
		if err != nil {
			return err
		}
		if err := tx.CreateJob(domain.Job{ID: jobID, Kind: "scan", ConfigRevision: cur.Revision + 1, Scope: scopeRaw}); err != nil {
			return err
		}
		reqScope := domain.ScanRequestedScope{RunKind: "manager"}
		reqScopeRaw, err := json.Marshal(reqScope)
		if err != nil {
			return err
		}
		nowStamp := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
		return tx.CreateScanRun(domain.ScanRun{
			JobID:              jobID,
			PrincipalID:        owner.OwnerID,
			AuthKind:           "owner",
			RequestedScopeJSON: reqScopeRaw,
			RequestedScope:     reqScope,
			ConfigRevision:     cur.Revision + 1,
			ScopeHash:          reqSHA,
			CapturedAt:         nowStamp,
			UpdatedAt:          nowStamp,
		}, nil)
	})).To(Succeed())
	return jobID
}

func (f *managerExecFixture) prepareJobAndAttempt(reqSHA string) (domain.Job, domain.ProviderAttempt) {
	jobID, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	attID, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())

	var job domain.Job
	var att domain.ProviderAttempt
	Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
		owner, err := tx.AuthState()
		if err != nil {
			return err
		}
		lib, err := tx.Library()
		if err != nil {
			return err
		}
		scopeRaw, err := json.Marshal(domain.ProviderScope{
			Purpose:         "body",
			ProviderID:      "claude",
			PrincipalID:     owner.OwnerID,
			AuthEpoch:       owner.AuthEpoch,
			CredentialScope: domain.CredentialScope{Kind: "owner"},
			Target:          json.RawMessage(`{}`),
			RequestSHA:      reqSHA,
			Invocation:      &domain.ProviderInvocation{Prompt: "inspect"},
		})
		if err != nil {
			return err
		}
		if err := tx.CreateJob(domain.Job{ID: jobID, Kind: "scan", ConfigRevision: 1, Scope: scopeRaw}); err != nil {
			return err
		}
		reqScope := domain.ScanRequestedScope{RunKind: "manager"}
		reqScopeRaw, err := json.Marshal(reqScope)
		if err != nil {
			return err
		}
		nowStamp := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
		if err := tx.CreateScanRun(domain.ScanRun{
			JobID:              jobID,
			PrincipalID:        owner.OwnerID,
			AuthKind:           "owner",
			RequestedScopeJSON: reqScopeRaw,
			RequestedScope:     reqScope,
			ConfigRevision:     1,
			ScopeHash:          reqSHA,
			CapturedAt:         nowStamp,
			UpdatedAt:          nowStamp,
		}, nil); err != nil {
			return err
		}
		claimed, err := tx.ClaimJob(jobID)
		if err != nil {
			return err
		}
		prepared := domain.ProviderAttempt{
			ID:         attID,
			JobID:      claimed.ID,
			Provider:   "claude",
			Generation: claimed.AttemptGeneration,
			State:      "prepared",
			Runtime:    lib.RuntimeGeneration,
			RequestSHA: reqSHA,
		}
		if err := tx.PrepareProviderAttempt(prepared, nil); err != nil {
			return err
		}
		job = claimed
		att = prepared
		return nil
	})).To(Succeed())
	return job, att
}

func (f *managerExecFixture) readAttempt(attID string) domain.ProviderAttempt {
	var got domain.ProviderAttempt
	Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
		a, err := tx.ProviderAttempt(attID)
		if err != nil {
			return err
		}
		got = a
		return nil
	})).To(Succeed())
	return got
}

func sampleManagerTransport(sessionID string) domain.ProviderTransport {
	allowed := true
	return domain.ProviderTransport{
		Provider:             "claude",
		Version:              "2.1.356",
		PreparedAt:           time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC).Format(time.RFC3339Nano),
		SetupThread:          sessionID,
		AuthMode:             "subscription",
		CWD:                  "/tmp/mgr-exec",
		Approval:             "never",
		Sandbox:              "read-only",
		Disclosure:           []domain.ProviderDisclosure{},
		OrdinaryUsageAllowed: &allowed,
		Dolgorae: &domain.DolgoraeSessionAudit{
			TransportID: domain.TransportDolgorae,
			DriverID:    "claude-wire",
			SessionKind: domain.SessionKindManager,
			GatesPassed: true,
		},
	}
}

var _ = Describe("ExecuteManagerAttempt real-SQLite state transitions", Label("integration"), func() {
	It("commits SaveProviderResult before AfterSave, saves transport, and unblocks identical retry after FinishJob", func() {
		f := newManagerExecFixture()
		reqSHA := strings.Repeat("a", 64)
		job, att := f.prepareJobAndAttempt(reqSHA)
		afterSawSaved := false

		drv := fakeManagerDriver{exec: func(_ context.Context, _ domain.ProviderAttempt, _ []domain.ProviderInput, markDispatched func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
			Expect(markDispatched()).To(Succeed())
			Expect(ack(work.ProviderProgress{RequestID: "req-1", SessionID: "ses-1"})).To(Succeed())
			tr := sampleManagerTransport("ses-1")
			return work.ProviderOutcome{
				State:              "result_saved",
				RequestID:          "req-1",
				SessionID:          "ses-1",
				CompletionObserved: true,
				Body:               io.NopCloser(strings.NewReader(`{"summary":"ok"}`)),
				Transport:          &tr,
				AfterSave: func(ctx context.Context) (*domain.ProviderTransport, error) {
					cur := f.readAttempt(att.ID)
					Expect(cur.State).To(Equal("result_saved"))
					Expect(cur.ResultHash).NotTo(BeEmpty())
					afterSawSaved = true
					return &tr, nil
				},
			}, nil
		}}

		outcome, err := appmanager.ExecuteManagerAttempt(f.ctx, f.store, f.store, drv, att, domain.ProviderInvocation{Prompt: "inspect"})
		Expect(err).NotTo(HaveOccurred())
		Expect(outcome.State).To(Equal("result_saved"))
		Expect(outcome.HasFinalOutput).To(BeTrue())
		Expect(afterSawSaved).To(BeTrue())

		got := f.readAttempt(att.ID)
		Expect(got.State).To(Equal("result_saved"))
		Expect(got.ResultHash).NotTo(BeEmpty())
		Expect(got.Transport).NotTo(BeNil())
		Expect(got.Transport.Dolgorae).NotTo(BeNil())

		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			return tx.FinishJob(job.ID, job.AttemptGeneration, "", nil)
		})).To(Succeed())

		// Confirm guardProviderDuplicate allows a fresh identical run.
		_, att2 := f.prepareJobAndAttempt(reqSHA)
		Expect(att2.ID).NotTo(Equal(att.ID))
	})

	It("settles pre-turn-1 refusal with SessionID out of prepared and unblocks identical retry", func() {
		f := newManagerExecFixture()
		reqSHA := strings.Repeat("b", 64)
		job, att := f.prepareJobAndAttempt(reqSHA)

		drv := fakeManagerDriver{exec: func(_ context.Context, _ domain.ProviderAttempt, _ []domain.ProviderInput, _ func() error, _ func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
			tr := sampleManagerTransport("ses-refused")
			tr.Dolgorae.GatesPassed = false
			tr.Dolgorae.RefusalReason = "provider_unavailable"
			return work.ProviderOutcome{
				State:     "failed",
				Reason:    "provider_unavailable",
				SessionID: "ses-refused",
				Transport: &tr,
			}, nil
		}}

		outcome, err := appmanager.ExecuteManagerAttempt(f.ctx, f.store, f.store, drv, att, domain.ProviderInvocation{Prompt: "inspect"})
		Expect(err).NotTo(HaveOccurred())
		Expect(outcome.State).To(Equal("failed"))
		Expect(outcome.HasFinalOutput).To(BeFalse())

		got := f.readAttempt(att.ID)
		Expect(got.State).To(Equal("failed"))
		Expect(got.Reason).To(Equal("provider_unavailable"))
		Expect(got.SessionID).To(BeEmpty())
		Expect(got.Transport).NotTo(BeNil())
		Expect(got.Transport.SetupThread).To(Equal("ses-refused"))

		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			return tx.FinishJob(job.ID, job.AttemptGeneration, "provider_unavailable", nil)
		})).To(Succeed())

		_, att2 := f.prepareJobAndAttempt(reqSHA)
		Expect(att2.ID).NotTo(Equal(att.ID))
	})

	It("persists outcome_unknown even when execution context is cancelled", func() {
		f := newManagerExecFixture()
		reqSHA := strings.Repeat("c", 64)
		_, att := f.prepareJobAndAttempt(reqSHA)

		execCtx, cancel := context.WithCancel(f.ctx)
		drv := fakeManagerDriver{exec: func(_ context.Context, _ domain.ProviderAttempt, _ []domain.ProviderInput, markDispatched func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
			Expect(markDispatched()).To(Succeed())
			Expect(ack(work.ProviderProgress{RequestID: "req-cancel", SessionID: "ses-cancel"})).To(Succeed())
			cancel()
			return work.ProviderOutcome{
				State:     "outcome_unknown",
				Reason:    "transport_unknown",
				RequestID: "req-cancel",
				SessionID: "ses-cancel",
			}, context.Canceled
		}}

		outcome, err := appmanager.ExecuteManagerAttempt(execCtx, f.store, f.store, drv, att, domain.ProviderInvocation{Prompt: "inspect"})
		Expect(err).To(MatchError(context.Canceled))
		Expect(outcome.State).To(Equal("outcome_unknown"))
		Expect(outcome.HasFinalOutput).To(BeFalse())

		got := f.readAttempt(att.ID)
		Expect(got.State).To(Equal("outcome_unknown"))
		Expect(got.Reason).To(Equal("transport_unknown"))
	})

	It("skips AfterSave and records outcome_unknown when result_saved has nil Body", func() {
		f := newManagerExecFixture()
		reqSHA := strings.Repeat("d", 64)
		_, att := f.prepareJobAndAttempt(reqSHA)
		afterCalled := false

		drv := fakeManagerDriver{exec: func(_ context.Context, _ domain.ProviderAttempt, _ []domain.ProviderInput, markDispatched func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
			Expect(markDispatched()).To(Succeed())
			Expect(ack(work.ProviderProgress{RequestID: "req-nobody", SessionID: "ses-nobody"})).To(Succeed())
			return work.ProviderOutcome{
				State:              "result_saved",
				RequestID:          "req-nobody",
				SessionID:          "ses-nobody",
				CompletionObserved: true,
				Body:               nil,
				AfterSave: func(context.Context) (*domain.ProviderTransport, error) {
					afterCalled = true
					return nil, nil
				},
			}, nil
		}}

		outcome, err := appmanager.ExecuteManagerAttempt(f.ctx, f.store, f.store, drv, att, domain.ProviderInvocation{Prompt: "inspect"})
		Expect(err).NotTo(HaveOccurred())
		Expect(afterCalled).To(BeFalse())
		Expect(outcome.State).To(Equal("outcome_unknown"))
		Expect(outcome.HasFinalOutput).To(BeFalse())

		got := f.readAttempt(att.ID)
		Expect(got.State).To(Equal("outcome_unknown"))
		Expect(got.Reason).To(Equal("transport_unknown"))
	})

	It("B1: forwards mid-turn cancel to drv.Cancel and pauses manager job with outcome_unknown when provider outcome is uncertain", func() {
		f := newManagerExecFixture()
		mgr := f.newManagerService()
		jobID := f.seedQueuedManagerJob(strings.Repeat("e", 64))

		started := make(chan struct{})
		cancelCh := make(chan struct{}, 1)
		var cancelCalls atomic.Int32

		drv := fakeManagerDriver{
			exec: func(_ context.Context, _ domain.ProviderAttempt, _ []domain.ProviderInput, markDispatched func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
				Expect(markDispatched()).To(Succeed())
				Expect(ack(work.ProviderProgress{RequestID: "req-b1u", SessionID: "ses-b1u"})).To(Succeed())
				close(started)
				<-cancelCh
				return work.ProviderOutcome{
					State:     "outcome_unknown",
					Reason:    "transport_unknown",
					RequestID: "req-b1u",
					SessionID: "ses-b1u",
				}, nil
			},
			cancel: func(cCtx context.Context, _ domain.ProviderAttempt) error {
				_, hasDeadline := cCtx.Deadline()
				Expect(hasDeadline).To(BeTrue())
				cancelCalls.Add(1)
				select {
				case cancelCh <- struct{}{}:
				default:
				}
				return nil
			},
		}

		runner := &appmanager.ManagerRunner{
			Service: mgr,
			Executor: func(eCtx context.Context, att domain.ProviderAttempt, inv domain.ProviderInvocation, _ []domain.ManagerNote) (appmanager.SessionRunOutcome, error) {
				return appmanager.ExecuteManagerAttempt(eCtx, f.store, f.store, drv, att, inv)
			},
		}
		worker := scan.NewWorker(f.store, f.store)
		worker.ManagerRunner = runner.Run

		Expect(worker.Process(f.ctx, jobID)).To(Succeed())
		Eventually(started, 5*time.Second).Should(BeClosed())

		var cancelledJob domain.Job
		var selectedIDs []string
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			var err error
			cancelledJob, err = tx.CancelJob(jobID)
			if err != nil {
				return err
			}
			workJobs, err := tx.WorkJobs(16)
			if err != nil {
				return err
			}
			for _, wj := range workJobs {
				selectedIDs = append(selectedIDs, wj.ID)
			}
			return nil
		})).To(Succeed())
		Expect(cancelledJob.State).To(Equal("cancelling"))
		Expect(selectedIDs).To(ContainElement(jobID))
		Expect(worker.Process(f.ctx, jobID)).To(Succeed())
		worker.WaitManagerJobs()

		Expect(cancelCalls.Load()).To(Equal(int32(1)))

		var j domain.Job
		var atts []domain.ProviderAttempt
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			var err error
			j, err = tx.Job(jobID)
			if err != nil {
				return err
			}
			atts, err = tx.ProviderAttempts(jobID)
			return err
		})).To(Succeed())
		Expect(atts).To(HaveLen(1))
		Expect(atts[0].State).To(Equal("outcome_unknown"))
		Expect(j.ProviderAttempts).NotTo(BeNil())
		Expect(j.ProviderAttempts.Unknown).To(Equal(1))
		Expect(j.State).To(Equal("paused"))
		Expect(j.Error).To(Equal("outcome_unknown"))

		// Subsequent worker tick on paused outcome_unknown job must remain a no-op.
		Expect(worker.Process(f.ctx, jobID)).To(Succeed())
		j2, err := f.store.Job(f.ctx, jobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(j2.State).To(Equal("paused"))
		Expect(j2.Error).To(Equal("outcome_unknown"))
	})

	It("B1: forwards mid-turn cancel to drv.Cancel and marks manager job cancelled when provider confirms cancellation", func() {
		f := newManagerExecFixture()
		mgr := f.newManagerService()
		jobID := f.seedQueuedManagerJob(strings.Repeat("f", 64))

		started := make(chan struct{})
		cancelCh := make(chan struct{}, 1)
		var cancelCalls atomic.Int32

		drv := fakeManagerDriver{
			exec: func(_ context.Context, _ domain.ProviderAttempt, _ []domain.ProviderInput, markDispatched func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
				Expect(markDispatched()).To(Succeed())
				Expect(ack(work.ProviderProgress{RequestID: "req-b1c", SessionID: "ses-b1c"})).To(Succeed())
				close(started)
				<-cancelCh
				return work.ProviderOutcome{
					State:     "cancelled",
					Reason:    "cancel_confirmed",
					RequestID: "req-b1c",
					SessionID: "ses-b1c",
				}, nil
			},
			cancel: func(cCtx context.Context, _ domain.ProviderAttempt) error {
				_, hasDeadline := cCtx.Deadline()
				Expect(hasDeadline).To(BeTrue())
				cancelCalls.Add(1)
				select {
				case cancelCh <- struct{}{}:
				default:
				}
				return nil
			},
		}

		runner := &appmanager.ManagerRunner{
			Service: mgr,
			Executor: func(eCtx context.Context, att domain.ProviderAttempt, inv domain.ProviderInvocation, _ []domain.ManagerNote) (appmanager.SessionRunOutcome, error) {
				return appmanager.ExecuteManagerAttempt(eCtx, f.store, f.store, drv, att, inv)
			},
		}
		worker := scan.NewWorker(f.store, f.store)
		worker.ManagerRunner = runner.Run

		Expect(worker.Process(f.ctx, jobID)).To(Succeed())
		Eventually(started, 5*time.Second).Should(BeClosed())

		var cancelledJob domain.Job
		var selectedIDs []string
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			var err error
			cancelledJob, err = tx.CancelJob(jobID)
			if err != nil {
				return err
			}
			workJobs, err := tx.WorkJobs(16)
			if err != nil {
				return err
			}
			for _, wj := range workJobs {
				selectedIDs = append(selectedIDs, wj.ID)
			}
			return nil
		})).To(Succeed())
		Expect(cancelledJob.State).To(Equal("cancelling"))
		Expect(selectedIDs).To(ContainElement(jobID))
		Expect(worker.Process(f.ctx, jobID)).To(Succeed())
		worker.WaitManagerJobs()

		Expect(cancelCalls.Load()).To(Equal(int32(1)))

		var j domain.Job
		var atts []domain.ProviderAttempt
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			var err error
			j, err = tx.Job(jobID)
			if err != nil {
				return err
			}
			atts, err = tx.ProviderAttempts(jobID)
			return err
		})).To(Succeed())
		Expect(atts).To(HaveLen(1))
		Expect(atts[0].State).To(Equal("cancelled"))
		Expect(j.ProviderAttempts).NotTo(BeNil())
		Expect(j.ProviderAttempts.Unknown).To(Equal(0))
		Expect(j.State).To(Equal("cancelled"))
	})

	It("B2: recovers interrupted manager jobs after restart (pauses outcome_unknown; settles prepared and relaunches)", func() {
		f := newManagerExecFixture()
		mgr := f.newManagerService()

		// Subcase A: mid-turn crash -> outcome_unknown -> paused.
		jobA := f.seedQueuedManagerJob(strings.Repeat("1", 64))
		attA, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			cur, err := tx.JobRow(jobA)
			if err != nil {
				return err
			}
			lib, err := tx.Library()
			if err != nil {
				return err
			}
			owner, err := tx.AuthState()
			if err != nil {
				return err
			}
			scopeRaw, _ := json.Marshal(domain.ProviderScope{
				Purpose: "body", ProviderID: "claude", PrincipalID: owner.OwnerID,
				AuthEpoch: owner.AuthEpoch, CredentialScope: domain.CredentialScope{Kind: "owner"},
				Target: json.RawMessage(`{}`), RequestSHA: strings.Repeat("1", 64),
				Invocation: &domain.ProviderInvocation{Prompt: "inspect"},
			})
			cur.Scope = scopeRaw
			if err := tx.ConfigureJobScope(cur); err != nil {
				return err
			}
			claimed, err := tx.ClaimJob(jobA)
			if err != nil {
				return err
			}
			if err := tx.PrepareProviderAttempt(domain.ProviderAttempt{
				ID: attA, JobID: claimed.ID, Provider: "claude", Generation: claimed.AttemptGeneration,
				State: "prepared", Runtime: lib.RuntimeGeneration, RequestSHA: strings.Repeat("1", 64),
			}, nil); err != nil {
				return err
			}
			if err := tx.DispatchProviderAttempt(attA); err != nil {
				return err
			}
			if err := tx.ObserveProviderAttempt(attA, "outcome_unknown", "req-a", "ses-a", "transport_unknown"); err != nil {
				return err
			}
			return nil
		})).To(Succeed())
		f.restart()

		worker := scan.NewWorker(f.store, f.store)
		launched := make(chan string, 2)
		worker.ManagerRunner = func(_ context.Context, id string) error {
			launched <- id
			return nil
		}
		Expect(worker.Process(f.ctx, jobA)).To(Succeed())
		jA, err := f.store.Job(f.ctx, jobA)
		Expect(err).NotTo(HaveOccurred())
		Expect(jA.State).To(Equal("paused"))
		Expect(jA.Error).To(Equal("outcome_unknown"))
		Expect(launched).NotTo(Receive())

		// Subcase B: pre-dispatch crash -> prepared -> failed/provider_unavailable -> queued -> relaunch.
		jobB := f.seedQueuedManagerJob(strings.Repeat("2", 64))
		attB, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			cur, err := tx.JobRow(jobB)
			if err != nil {
				return err
			}
			lib, err := tx.Library()
			if err != nil {
				return err
			}
			owner, err := tx.AuthState()
			if err != nil {
				return err
			}
			scopeRaw, _ := json.Marshal(domain.ProviderScope{
				Purpose: "body", ProviderID: "claude", PrincipalID: owner.OwnerID,
				AuthEpoch: owner.AuthEpoch, CredentialScope: domain.CredentialScope{Kind: "owner"},
				Target: json.RawMessage(`{}`), RequestSHA: strings.Repeat("2", 64),
				Invocation: &domain.ProviderInvocation{Prompt: "inspect"},
			})
			cur.Scope = scopeRaw
			if err := tx.ConfigureJobScope(cur); err != nil {
				return err
			}
			claimed, err := tx.ClaimJob(jobB)
			if err != nil {
				return err
			}
			if err := tx.PrepareProviderAttempt(domain.ProviderAttempt{
				ID: attB, JobID: claimed.ID, Provider: "claude", Generation: claimed.AttemptGeneration,
				State: "prepared", Runtime: lib.RuntimeGeneration, RequestSHA: strings.Repeat("2", 64),
			}, nil); err != nil {
				return err
			}
			return nil
		})).To(Succeed())
		f.restart()
		worker = scan.NewWorker(f.store, f.store)
		worker.ManagerRunner = func(_ context.Context, id string) error {
			launched <- id
			return nil
		}

		_ = mgr
		Expect(worker.Process(f.ctx, jobB)).To(Succeed())
		worker.WaitManagerJobs()
		Expect(f.readAttempt(attB).State).To(Equal("failed"))
		Expect(f.readAttempt(attB).Reason).To(Equal("provider_unavailable"))
		Eventually(launched, 5*time.Second).Should(Receive(Equal(jobB)))

		// Subcase C: crash after SaveProviderResult (Unknown=0) -> paused/outcome_unknown, no requeue.
		jobC := f.seedQueuedManagerJob(strings.Repeat("3", 64))
		attC, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			cur, err := tx.JobRow(jobC)
			if err != nil {
				return err
			}
			lib, err := tx.Library()
			if err != nil {
				return err
			}
			owner, err := tx.AuthState()
			if err != nil {
				return err
			}
			scopeRaw, _ := json.Marshal(domain.ProviderScope{
				Purpose: "body", ProviderID: "claude", PrincipalID: owner.OwnerID,
				AuthEpoch: owner.AuthEpoch, CredentialScope: domain.CredentialScope{Kind: "owner"},
				Target: json.RawMessage(`{}`), RequestSHA: strings.Repeat("3", 64),
				Invocation: &domain.ProviderInvocation{Prompt: "inspect"},
			})
			cur.Scope = scopeRaw
			if err := tx.ConfigureJobScope(cur); err != nil {
				return err
			}
			claimed, err := tx.ClaimJob(jobC)
			if err != nil {
				return err
			}
			if err := tx.PrepareProviderAttempt(domain.ProviderAttempt{
				ID: attC, JobID: claimed.ID, Provider: "claude", Generation: claimed.AttemptGeneration,
				State: "prepared", Runtime: lib.RuntimeGeneration, RequestSHA: strings.Repeat("3", 64),
			}, nil); err != nil {
				return err
			}
			return tx.DispatchProviderAttempt(attC)
		})).To(Succeed())
		_, putErr := f.store.Put(f.ctx, strings.NewReader(`{"summary":"saved"}`), func(tx app.WriteTx, o domain.Object) error {
			return tx.SaveProviderResult(attC, o)
		})
		Expect(putErr).NotTo(HaveOccurred())
		f.restart()
		worker = scan.NewWorker(f.store, f.store)
		launchedC := make(chan string, 2)
		worker.ManagerRunner = func(_ context.Context, id string) error {
			launchedC <- id
			return nil
		}
		Expect(worker.Process(f.ctx, jobC)).To(Succeed())
		jC, err := f.store.Job(f.ctx, jobC)
		Expect(err).NotTo(HaveOccurred())
		Expect(jC.State).To(Equal("paused"))
		Expect(jC.Error).To(Equal("outcome_unknown"))
		Expect(launchedC).NotTo(Receive())
	})
})
