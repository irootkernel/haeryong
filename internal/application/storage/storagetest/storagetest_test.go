package storagetest_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

var _ = It("panics loudly on unimplemented BaseStore and BaseWriteTx methods", Label("unit"), func() {
	base := &storagetest.BaseStore{}
	Expect(func() { _, _ = base.Health(context.Background()) }).To(PanicWith("storagetest: unimplemented Store.Health"))
	Expect(func() { _ = base.Write(context.Background(), func(storage.WriteTx) error { return nil }) }).To(PanicWith("storagetest: unimplemented Store.Write (NewTx is nil)"))

	tx := &storagetest.BaseWriteTx{}
	Expect(func() { _, _ = tx.Library() }).To(PanicWith("storagetest: unimplemented WriteTx.Library"))
	Expect(func() { _, _ = tx.ScanRun("j1") }).To(PanicWith("storagetest: unimplemented WriteTx.ScanRun"))
})

var _ = It("serializes MemoryStore writes with atomic rollback on error and race safety", Label("unit"), func() {
	store := storagetest.New()
	ctx := context.Background()

	// Failed transaction rolls back every mutation.
	sentinel := errors.New("abort tx")
	err := store.Write(ctx, func(tx storage.WriteTx) error {
		Expect(tx.CreateProject(domain.Project{ID: "p-rollback", Name: "Temp"})).To(Succeed())
		return sentinel
	})
	Expect(err).To(MatchError(sentinel))
	_, err = store.Project(ctx, "p-rollback")
	Expect(err).To(MatchError(domain.ErrNotFound))

	// Panic inside Write also rolls back every mutation before re-panicking.
	Expect(func() {
		_ = store.Write(ctx, func(tx storage.WriteTx) error {
			Expect(tx.CreateProject(domain.Project{ID: "p-panic", Name: "TempPanic"})).To(Succeed())
			panic("boom tx")
		})
	}).To(PanicWith("boom tx"))
	_, err = store.Project(ctx, "p-panic")
	Expect(err).To(MatchError(domain.ErrNotFound))

	// Concurrent writes remain race-free under -race.
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_ = store.Write(ctx, func(tx storage.WriteTx) error {
				_, e := tx.MutateResource(domain.Resource{Kind: "counter", ID: storagetest.NewUUID(), Value: []byte(`{}`)}, 0, "resource.invalidated")
				return e
			})
		}(i)
	}
	wg.Wait()
	health, err := store.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	events, err := store.Events(ctx, health.Library.StreamEpoch, 0, 256)
	Expect(err).NotTo(HaveOccurred())
	Expect(events).To(HaveLen(16))
})

var _ = It("verifies SHA-256, releases read pins on corruption, and enforces write faults in MemoryBytes", Label("unit"), func() {
	store := storagetest.New()
	ctx := context.Background()

	// Write fault prevents object creation.
	store.SetWriteFault(func() error { return syscall.ENOSPC })
	_, err := store.Put(ctx, bytes.NewReader([]byte("blocked")), nil)
	Expect(errors.Is(err, syscall.ENOSPC)).To(BeTrue())
	store.SetWriteFault(nil)

	// Successful Put + Read verifies exact bytes and leaves zero lingering read pins.
	payload := []byte("immutable verified bytes")
	obj, err := store.Put(ctx, bytes.NewReader(payload), nil)
	Expect(err).NotTo(HaveOccurred())
	Expect(obj.Size).To(Equal(int64(len(payload))))

	var got []byte
	Expect(store.Read(ctx, obj, domain.Pin{Kind: "read", OwnerID: "reader-1"}, func(r io.ReadSeeker) error {
		var e error
		got, e = io.ReadAll(r)
		return e
	})).To(Succeed())
	Expect(got).To(Equal(payload))
	Expect(store.PinCount()).To(BeZero())

	// Corruption fails with ErrContentIntegrity and still releases the read pin.
	store.CorruptObject(obj.Hash, bytes.Repeat([]byte("!"), len(payload)))
	err = store.Read(ctx, obj, domain.Pin{Kind: "read", OwnerID: "reader-2"}, func(io.ReadSeeker) error {
		Fail("consume must not run on corrupted bytes")
		return nil
	})
	Expect(errors.Is(err, domain.ErrContentIntegrity)).To(BeTrue())
	Expect(store.PinCount()).To(BeZero())

	// Owner session helper issues valid token.
	tok, sess := store.AddOwnerSession("unit", time.Now())
	Expect(tok).NotTo(BeEmpty())
	Expect(sess.ID).NotTo(BeEmpty())
})

var _ = It("enforces fail-loud CompleteProviderReconciliation and runtime, generation, and reason bounds in AbandonProviderReconciliation", Label("unit"), func() {
	store := storagetest.New()
	ctx := context.Background()
	runtime := store.Auth.Library.RuntimeGeneration
	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		if err := tx.CreateJob(domain.Job{ID: "job-abandon-1", Kind: "maintenance", ConfigRevision: 1}); err != nil {
			return err
		}
		j := store.Ops.Jobs["job-abandon-1"]
		j.State = "reconciling"
		store.Ops.Jobs["job-abandon-1"] = j
		store.Provider.Attempts["att-1"] = domain.ProviderAttempt{ID: "att-1", JobID: "job-abandon-1", State: "running", Generation: 1}
		store.Provider.ByJob["job-abandon-1"] = []string{"att-1"}
		store.Provider.ReconcileIntents["job-abandon-1\x00att-1"] = storagetest.ReconcileIntent{JobID: "job-abandon-1", AttemptID: "att-1", State: "executing", Runtime: runtime}
		store.Ops.Resources["provider_reconciliation_authority\x00job-abandon-1"] = domain.Resource{Kind: "provider_reconciliation_authority", ID: "job-abandon-1", Value: []byte("{}")}
		return nil
	})).To(Succeed())

	// CompleteProviderReconciliation is unimplemented on memoryTx and panics loudly via BaseWriteTx while rolling back writes.
	Expect(func() {
		_ = store.Write(ctx, func(tx storage.WriteTx) error {
			Expect(tx.CreateProject(domain.Project{ID: "p-complete-panic", Name: "Temp"})).To(Succeed())
			return tx.CompleteProviderReconciliation("job-abandon-1", "att-1")
		})
	}).To(PanicWith("storagetest: unimplemented WriteTx.CompleteProviderReconciliation"))
	_, err := store.Project(ctx, "p-complete-panic")
	Expect(err).To(MatchError(domain.ErrNotFound))

	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		return tx.AbandonProviderReconciliation("job-abandon-1", "missing-att", runtime, 1, "provider_accounting_unavailable")
	})).To(MatchError(domain.ErrNotFound))
	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		return tx.AbandonProviderReconciliation("job-abandon-1", "att-1", "", 1, "provider_accounting_unavailable")
	})).To(MatchError(domain.ErrStaleWorker))
	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		return tx.AbandonProviderReconciliation("job-abandon-1", "att-1", "wrong-runtime", 1, "provider_accounting_unavailable")
	})).To(MatchError(domain.ErrStaleWorker))

	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		store.Auth.Library.RuntimeGeneration = "other-runtime"
		err := tx.AbandonProviderReconciliation("job-abandon-1", "att-1", runtime, 1, "provider_accounting_unavailable")
		store.Auth.Library.RuntimeGeneration = runtime
		return err
	})).To(MatchError(domain.ErrStaleWorker))
	Expect(store.Auth.Library.RuntimeGeneration).To(Equal(runtime))

	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		return tx.AbandonProviderReconciliation("job-abandon-1", "att-1", runtime, 99, "provider_accounting_unavailable")
	})).To(MatchError(domain.ErrStaleWorker))
	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		return tx.AbandonProviderReconciliation("job-abandon-1", "att-1", runtime, 1, "unexpected_reason")
	})).To(MatchError(domain.ErrInvalidTarget))
	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		return tx.AbandonProviderReconciliation("job-abandon-1", "att-1", runtime, 1, "provider_accounting_unavailable")
	})).To(Succeed())

	j, err := store.Job(ctx, "job-abandon-1")
	Expect(err).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("paused"))
	Expect(j.Error).To(Equal("provider_accounting_unavailable"))
	Expect(store.Provider.Attempts["att-1"].State).To(Equal("outcome_unknown"))
	Expect(store.Provider.ReconcileIntents).To(BeEmpty())
	_, hasAuthority := store.Ops.Resources["provider_reconciliation_authority\x00job-abandon-1"]
	Expect(hasAuthority).To(BeFalse())
})

var _ = It("deduplicates orphan/attempt counts and matches sqlite recoverLocalJobs in SimulateRestart", Label("unit"), func() {
	store := storagetest.New()
	ctx := context.Background()
	initialRuntime := store.Auth.Library.RuntimeGeneration
	initialEpoch := store.Auth.Library.StreamEpoch

	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		for _, spec := range []struct {
			id, kind, state string
			cancel          bool
		}{
			{"job-run", "question", "running", false},
			{"job-cancel", "generation", "cancelling", true},
			{"job-reconcile", "question", "reconciling", false},
			{"job-paused-cancel", "question", "paused", true},
			{"job-paused-plain", "question", "paused", false},
		} {
			if err := tx.CreateJob(domain.Job{ID: spec.id, Kind: spec.kind, ConfigRevision: 1}); err != nil {
				return err
			}
			j := store.Ops.Jobs[spec.id]
			j.State = spec.state
			j.AttemptGeneration = 2
			j.CancelRequested = spec.cancel
			store.Ops.Jobs[spec.id] = j
		}
		store.Provider.Attempts["att-run"] = domain.ProviderAttempt{ID: "att-run", JobID: "job-run", State: "running", Generation: 2, ApplyGeneration: 2}
		store.Provider.ByJob["job-run"] = []string{"att-run"}
		// Rebound saved attempt where Generation (1) != ApplyGeneration (2): must match ApplyGeneration.
		store.Provider.Attempts["att-rebound"] = domain.ProviderAttempt{ID: "att-rebound", JobID: "job-cancel", State: "result_saved", Generation: 1, ApplyGeneration: 2}
		store.Provider.ByJob["job-cancel"] = []string{"att-rebound"}
		// Stale ApplyGeneration (1) despite Generation (2): must NOT bump RestartGen.
		store.Provider.Attempts["att-stale-apply"] = domain.ProviderAttempt{ID: "att-stale-apply", JobID: "job-reconcile", State: "result_saved", Generation: 2, ApplyGeneration: 1}
		store.Provider.ByJob["job-reconcile"] = []string{"att-stale-apply"}
		store.Provider.ReconcileIntents["job-reconcile\x00att-rec"] = storagetest.ReconcileIntent{JobID: "job-reconcile", AttemptID: "att-rec", State: "executing", Runtime: initialRuntime}
		return nil
	})).To(Succeed())

	// Orphan-only and duplicate attempt/orphan counts never produce Count < Unknown.
	store.RetainProviderOrphan(storagetest.ProviderRestoreFact{ID: "att-run", JobID: "job-run", Generation: 2, JobState: "outcome_unknown"})
	store.RetainProviderOrphan(storagetest.ProviderRestoreFact{ID: "orphan-only", JobID: "job-paused-plain", Generation: 1, JobState: "outcome_unknown", RequestID: "priv-req", SessionID: "priv-sess"})

	jRun, err := store.Job(ctx, "job-run")
	Expect(err).NotTo(HaveOccurred())
	Expect(jRun.ProviderAttempts.Count).To(Equal(1))
	Expect(jRun.ProviderAttempts.Unknown).To(Equal(1))

	jPlain, err := store.Job(ctx, "job-paused-plain")
	Expect(err).NotTo(HaveOccurred())
	Expect(jPlain.ProviderAttempts.Count).To(Equal(1))
	Expect(jPlain.ProviderAttempts.Unknown).To(Equal(1))
	Expect(jPlain.ProviderAttempts.UnknownReason).To(Equal("outcome_unknown"))
	Expect(jPlain.ProviderAttempts.LatestState).To(Equal("outcome_unknown"))

	beforeEvents, err := store.Events(ctx, initialEpoch, 0, 64)
	Expect(err).NotTo(HaveOccurred())
	beforeSeq := int64(0)
	if len(beforeEvents) > 0 {
		beforeSeq = beforeEvents[len(beforeEvents)-1].Sequence
	}

	store.SimulateRestart()

	// Normal SQLite reopen preserves RuntimeGeneration and StreamEpoch (sqlite/generation_test.go:87).
	Expect(store.Auth.Library.RuntimeGeneration).To(Equal(initialRuntime))
	Expect(store.Auth.Library.StreamEpoch).To(Equal(initialEpoch))
	for _, id := range []string{"job-run", "job-cancel", "job-reconcile", "job-paused-cancel"} {
		j, e := store.Job(ctx, id)
		Expect(e).NotTo(HaveOccurred())
		Expect(j.State).To(Equal("interrupted"), "job=%s", id)
		Expect(j.AttemptGeneration).To(Equal(int64(3)), "job=%s", id)
	}
	jPlainAfter, err := store.Job(ctx, "job-paused-plain")
	Expect(err).NotTo(HaveOccurred())
	Expect(jPlainAfter.State).To(Equal("paused"))
	Expect(jPlainAfter.AttemptGeneration).To(Equal(int64(2)))

	attAfter := store.Provider.Attempts["att-run"]
	Expect(attAfter.State).To(Equal("outcome_unknown"))
	Expect(attAfter.Reason).To(Equal("transport_unknown"))
	Expect(store.Provider.RestartGen["att-run"]).To(Equal(int64(3)))
	Expect(store.Provider.RestartGen["att-rebound"]).To(Equal(int64(3)))
	Expect(store.Provider.RestartGen["att-stale-apply"]).To(Equal(int64(0)))
	Expect(store.Provider.ReconcileIntents["job-reconcile\x00att-rec"].State).To(Equal("pending"))
	Expect(store.Provider.ReconcileIntents["job-reconcile\x00att-rec"].Runtime).To(BeEmpty())

	events, err := store.Events(ctx, initialEpoch, beforeSeq, 64)
	Expect(err).NotTo(HaveOccurred())
	updated := 0
	for _, ev := range events {
		if ev.Kind == "job.updated" {
			updated++
		}
	}
	Expect(updated).To(Equal(4))

	// Recovered pending reconcile intents remain claimable via Next/ClaimProviderReconciliation.
	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		nextID, e := tx.NextProviderReconciliation("job-reconcile")
		Expect(e).NotTo(HaveOccurred())
		Expect(nextID).To(Equal("att-rec"))
		return tx.ClaimProviderReconciliation("job-reconcile", nextID)
	})).To(Succeed())
	Expect(store.Provider.ReconcileIntents["job-reconcile\x00att-rec"].State).To(Equal("executing"))
	Expect(store.Provider.ReconcileIntents["job-reconcile\x00att-rec"].Runtime).To(Equal(initialRuntime))

	// ResumeProviderJob("reconcile_only") creates pending reconcile intents that populate
	// ReconciliationPending == 1 and can be returned and claimed by Next/ClaimProviderReconciliation.
	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		if e := tx.CreateJob(domain.Job{ID: "job-resume-rec", Kind: "question", ConfigRevision: 1}); e != nil {
			return e
		}
		j := store.Ops.Jobs["job-resume-rec"]
		j.State = "paused"
		j.AttemptGeneration = 1
		store.Ops.Jobs["job-resume-rec"] = j
		store.Provider.Attempts["att-resume-unk"] = domain.ProviderAttempt{
			ID:              "att-resume-unk",
			JobID:           "job-resume-rec",
			State:           "outcome_unknown",
			Generation:      1,
			ApplyGeneration: 1,
		}
		store.Provider.ByJob["job-resume-rec"] = []string{"att-resume-unk"}
		resumed, e := tx.ResumeProviderJob("job-resume-rec", 1, "reconcile_only")
		Expect(e).NotTo(HaveOccurred())
		Expect(resumed.State).To(Equal("reconciling"))
		Expect(resumed.ProviderAttempts).NotTo(BeNil())
		Expect(resumed.ProviderAttempts.ReconciliationPending).To(Equal(1))
		nextID, e := tx.NextProviderReconciliation("job-resume-rec")
		Expect(e).NotTo(HaveOccurred())
		Expect(nextID).To(Equal("att-resume-unk"))
		return tx.ClaimProviderReconciliation("job-resume-rec", nextID)
	})).To(Succeed())
	Expect(store.Provider.ReconcileIntents["job-resume-rec\x00att-resume-unk"].State).To(Equal("executing"))
})

var _ = It("implements Verification, GenerationLinks, scans, assessments, and trigger clearing with SQLite parity", Label("unit"), func() {
	store := storagetest.New()
	ctx := context.Background()

	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		// Verification lookup by ID.
		Expect(tx.PutVerification(domain.CitationVerification{
			ID:          "ver-1",
			VersionID:   "v-1",
			PrincipalID: "owner-1",
			OperationID: "op-1",
		})).To(Succeed())
		v, err := tx.Verification("ver-1")
		Expect(err).NotTo(HaveOccurred())
		Expect(v.ID).To(Equal("ver-1"))
		_, err = tx.Verification("missing-ver")
		Expect(err).To(MatchError(domain.ErrNotFound))

		// GenerationLinks cursor pagination and limit bounds.
		store.Imports.GenerationLinks["gjob-1"] = domain.GenerationLink{JobID: "gjob-1", ScanJobID: "scan-1", DraftID: "draft-a"}
		store.Imports.GenerationLinks["gjob-2"] = domain.GenerationLink{JobID: "gjob-2", ScanJobID: "scan-1", DraftID: "draft-b"}
		store.Imports.GenerationLinks["gjob-3"] = domain.GenerationLink{JobID: "gjob-3", ScanJobID: "scan-2", DraftID: "draft-c"}
		_, err = tx.GenerationLinks("scan-1", "", 0)
		Expect(err).To(MatchError(domain.ErrInvalidTarget))
		links, err := tx.GenerationLinks("scan-1", "", 1)
		Expect(err).NotTo(HaveOccurred())
		Expect(links).To(HaveLen(1))
		Expect(links[0].DraftID).To(Equal("draft-a"))
		links, err = tx.GenerationLinks("scan-1", "draft-a", 10)
		Expect(err).NotTo(HaveOccurred())
		Expect(links).To(HaveLen(1))
		Expect(links[0].DraftID).To(Equal("draft-b"))

		// ScanRun, ScanCapturedVersionByID, and MaintenanceIntentsByScan.
		Expect(tx.CreateJob(domain.Job{ID: "scan-1", Kind: "scan", ConfigRevision: 1})).To(Succeed())
		Expect(tx.CreateScanRun(domain.ScanRun{
			JobID:       "scan-1",
			PrincipalID: "owner-1",
			AuthKind:    "owner",
			ScopeHash:   "scope-1",
			CapturedAt:  "2026-12-06T00:00:00Z",
			UpdatedAt:   "2026-12-06T00:00:00Z",
		}, []domain.ScanCapturedVersion{
			{VersionOrdinal: 1, VersionID: "v-1", ProjectID: "p-1", DocumentID: "d-1", ContentSetID: "cs-1", CapturedAt: "2026-12-06T00:00:00Z"},
		})).To(Succeed())
		run, err := tx.ScanRun("scan-1")
		Expect(err).NotTo(HaveOccurred())
		Expect(run.Stage).To(Equal("inventory"))
		Expect(run.NextItemOrdinal).To(Equal(1))
		cv, err := tx.ScanCapturedVersionByID("scan-1", "v-1")
		Expect(err).NotTo(HaveOccurred())
		Expect(cv.VersionOrdinal).To(Equal(1))
		_, err = tx.ScanCapturedVersionByID("scan-1", "v-missing")
		Expect(err).To(MatchError(domain.ErrNotFound))

		store.Scans.MaintenanceIntents["mjob-2"] = domain.MaintenanceIntent{JobID: "mjob-2", ScanJobID: "scan-1", ItemID: "item-2"}
		store.Scans.MaintenanceIntents["mjob-1"] = domain.MaintenanceIntent{JobID: "mjob-1", ScanJobID: "scan-1", ItemID: "item-1"}
		intents, err := tx.MaintenanceIntentsByScan("scan-1")
		Expect(err).NotTo(HaveOccurred())
		Expect(intents).To(HaveLen(2))
		Expect(intents[0].JobID).To(Equal("mjob-1"))
		Expect(intents[1].JobID).To(Equal("mjob-2"))

		// PutAssessment, LatestAssessmentUnit, AssessmentsByVersion, MaintenanceAssessmentUnits, and ClearAssessmentTriggers.
		scopeJSON := []byte(`{"kind":"version"}`)
		Expect(tx.PutCoverageSet(domain.CoverageSet{
			ID:          "cset-1",
			VersionID:   "v-1",
			TargetSetID: "ts-1",
			ScopeJSON:   scopeJSON,
			UnitKind:    "page",
			CapturedAt:  "2026-12-06T00:00:01Z",
			Origin:      "freshness:scan-1",
		})).To(Succeed())
		Expect(tx.PutRequiredUnit(domain.RequiredUnit{CoverageSetID: "cset-1", Kind: "page", PagePath: "a.html"})).To(Succeed())
		Expect(tx.PutRequiredUnit(domain.RequiredUnit{CoverageSetID: "cset-1", Kind: "page", PagePath: "b.html"})).To(Succeed())
		Expect(tx.PutReassessmentTrigger(domain.ReassessmentTrigger{
			ID: "trig-page", VersionID: "v-1", TargetSetID: "ts-1", AnchorKind: "page", PagePath: "a.html", CreatedAt: "2026-12-06T00:00:02Z",
		})).To(Succeed())
		Expect(tx.PutReassessmentTrigger(domain.ReassessmentTrigger{
			ID: "trig-ver", VersionID: "v-1", TargetSetID: "ts-1", AnchorKind: "version", CreatedAt: "2026-12-06T00:00:02Z",
		})).To(Succeed())

		// Partial assessment clears page trigger for a.html, NOT version trigger.
		a1 := domain.Assessment{
			ID: "asm-1", VersionID: "v-1", TargetSetID: "ts-1", CoverageSetID: "cset-1",
			State: "partial", ScopeJSON: scopeJSON, EvidenceJSON: []byte(`{}`),
			AssessedAt: "2026-12-06T00:00:03Z",
		}
		Expect(tx.PutAssessment(a1, []domain.AssessmentUnit{
			{CoverageSetID: "cset-1", AssessmentID: "asm-1", TargetSetID: "ts-1", Kind: "page", PagePath: "a.html", Outcome: "assessed"},
			{CoverageSetID: "cset-1", AssessmentID: "asm-1", TargetSetID: "ts-1", Kind: "page", PagePath: "b.html", Outcome: "not_checked", Reason: "budget_exceeded"},
		})).To(Succeed())
		Expect(tx.ClearAssessmentTriggers(a1)).To(Succeed())
		rem, err := tx.TriggersByTargetSet("v-1", "ts-1")
		Expect(err).NotTo(HaveOccurred())
		Expect(rem).To(HaveLen(1))
		Expect(rem[0].ID).To(Equal("trig-ver"))

		// Second assessment completes b.html -> clears version trigger too.
		a2 := domain.Assessment{
			ID: "asm-2", VersionID: "v-1", TargetSetID: "ts-1", CoverageSetID: "cset-1",
			State: "aligned", ScopeJSON: scopeJSON, EvidenceJSON: []byte(`{}`),
			AssessedAt: "2026-12-06T00:00:04Z",
		}
		Expect(tx.PutAssessment(a2, []domain.AssessmentUnit{
			{CoverageSetID: "cset-1", AssessmentID: "asm-2", TargetSetID: "ts-1", Kind: "page", PagePath: "a.html", Outcome: "assessed"},
			{CoverageSetID: "cset-1", AssessmentID: "asm-2", TargetSetID: "ts-1", Kind: "page", PagePath: "b.html", Outcome: "assessed"},
		})).To(Succeed())
		Expect(tx.ClearAssessmentTriggers(a2)).To(Succeed())
		rem, err = tx.TriggersByTargetSet("v-1", "ts-1")
		Expect(err).NotTo(HaveOccurred())
		Expect(rem).To(BeEmpty())

		// AssessmentsByVersion cursor pagination by (AssessedAt, ID).
		page1, err := tx.AssessmentsByVersion("v-1", "", "", 1)
		Expect(err).NotTo(HaveOccurred())
		Expect(page1).To(HaveLen(1))
		Expect(page1[0].ID).To(Equal("asm-1"))
		page2, err := tx.AssessmentsByVersion("v-1", page1[0].AssessedAt, page1[0].ID, 10)
		Expect(err).NotTo(HaveOccurred())
		Expect(page2).To(HaveLen(1))
		Expect(page2[0].ID).To(Equal("asm-2"))

		// LatestAssessmentUnit picks newer asm-2 unit.
		latest, ok, err := tx.LatestAssessmentUnit("v-1", "ts-1", domain.RequiredUnit{Kind: "page", PagePath: "b.html"})
		Expect(err).NotTo(HaveOccurred())
		Expect(ok).To(BeTrue())
		Expect(latest.AssessmentID).To(Equal("asm-2"))
		Expect(latest.Outcome).To(Equal("assessed"))

		// MaintenanceAssessmentUnits filters by origin freshness:<scan>.
		mUnits, err := tx.MaintenanceAssessmentUnits("scan-1", "v-1")
		Expect(err).NotTo(HaveOccurred())
		Expect(mUnits).To(HaveLen(4))
		return nil
	})).To(Succeed())
})
