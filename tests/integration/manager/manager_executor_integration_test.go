package manager_integration_test

import (
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/adapters/foundation"
	appmanager "haeryong.local/haeryong/internal/application/manager"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

type fakeManagerDriver struct {
	exec func(context.Context, domain.ProviderAttempt, []domain.ProviderInput, func() error, func(work.ProviderProgress) error) (work.ProviderOutcome, error)
}

func (f fakeManagerDriver) Execute(ctx context.Context, att domain.ProviderAttempt, inputs []domain.ProviderInput, markDispatched func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	return f.exec(ctx, att, inputs, markDispatched, ack)
}

func (fakeManagerDriver) Cancel(context.Context, domain.ProviderAttempt) error { return nil }

func (fakeManagerDriver) Reconcile(context.Context, domain.ProviderAttempt, bool) (work.ProviderOutcome, error) {
	return work.ProviderOutcome{}, nil
}

type managerExecFixture struct {
	ctx    context.Context
	store  *foundation.Store
	closer func() error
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

	f := &managerExecFixture{ctx: ctx, store: store, closer: closer}
	DeferCleanup(func() { Expect(f.closer()).To(Succeed()) })
	return f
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
})
