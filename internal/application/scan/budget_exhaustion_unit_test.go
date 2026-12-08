package scan

import (
	"context"
	"encoding/json"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("Worker stepExhaustRunBudgetSlice guard, fence, and completion contracts", Label("unit"), func() {
	seedScan := func(store *storagetest.MemoryStore, jobID string, state string, cancelRequested bool) domain.Job {
		var created domain.Job
		Expect(store.Write(context.Background(), func(tx app.WriteTx) error {
			authState, err := tx.AuthState()
			if err != nil {
				return err
			}
			scope, _ := json.Marshal(map[string]any{
				"principal_id": authState.OwnerID,
				"auth_epoch":   authState.AuthEpoch,
			})
			j := domain.Job{
				ID:             jobID,
				Kind:           "scan",
				State:          state,
				Scope:          scope,
				ConfigRevision: 1,
				Permissions:    map[string]int64{},
			}
			if err := tx.CreateJob(j); err != nil {
				return err
			}
			claimed, err := tx.ClaimJob(jobID)
			if err != nil {
				return err
			}
			if cancelRequested {
				claimed, err = tx.CancelJob(jobID)
				if err != nil {
					return err
				}
			}
			created = claimed
			return tx.CreateScanRun(domain.ScanRun{
				JobID:          jobID,
				PrincipalID:    authState.OwnerID,
				AuthKind:       "owner",
				ConfigRevision: 1,
				Stage:          "enrichment",
			}, nil)
		})).To(Succeed())
		return created
	}

	It("stops early on unreviewed recovery hold, restore_job_hold, stale generation, and cancelled scan", func() {
		ctx := context.Background()
		fixedNow := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

		// 1. Unreviewed RecoveryHold -> done=true, nil error.
		s1 := storagetest.New()
		j1 := seedScan(s1, "scan-hold", "queued", false)
		s1.Config.RecoveryHold = &domain.RecoveryHold{ID: "hold-1", State: "pending_review"}
		w1 := &Worker{Store: s1, Now: func() time.Time { return fixedNow }}
		done, err := w1.stepExhaustRunBudgetSlice(ctx, j1.ID, j1.AttemptGeneration)
		Expect(err).NotTo(HaveOccurred())
		Expect(done).To(BeTrue())

		// 2. Per-job restore_job_hold -> done=true, nil error.
		s2 := storagetest.New()
		j2 := seedScan(s2, "scan-job-hold", "queued", false)
		Expect(s2.Write(ctx, func(tx app.WriteTx) error {
			_, e := tx.MutateResource(domain.Resource{Kind: "restore_job_hold", ID: j2.ID, Value: json.RawMessage(`{}`)}, 0, "resource.updated")
			return e
		})).To(Succeed())
		w2 := &Worker{Store: s2, Now: func() time.Time { return fixedNow }}
		done, err = w2.stepExhaustRunBudgetSlice(ctx, j2.ID, j2.AttemptGeneration)
		Expect(err).NotTo(HaveOccurred())
		Expect(done).To(BeTrue())

		// 3. Stale worker generation -> domain.ErrStaleWorker.
		s3 := storagetest.New()
		j3 := seedScan(s3, "scan-stale", "queued", false)
		w3 := &Worker{Store: s3, Now: func() time.Time { return fixedNow }}
		_, err = w3.stepExhaustRunBudgetSlice(ctx, j3.ID, j3.AttemptGeneration+99)
		Expect(err).To(MatchError(domain.ErrStaleWorker))

		// 4. CancelRequested -> ConfirmStop transitions job cleanly and returns done=true.
		s4 := storagetest.New()
		j4 := seedScan(s4, "scan-cancel", "queued", true)
		w4 := &Worker{Store: s4, Now: func() time.Time { return fixedNow }}
		done, err = w4.stepExhaustRunBudgetSlice(ctx, j4.ID, j4.AttemptGeneration)
		Expect(err).NotTo(HaveOccurred())
		Expect(done).To(BeTrue())
		after, err := s4.Job(ctx, j4.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(after.State).To(Equal("cancelled"))
	})

	It("executes bounded budget exhaustion on an active owner scan and settles stage=complete with BudgetExhausted=true", func() {
		ctx := context.Background()
		fixedNow := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

		s := &budgetExhaustStore{
			MemoryStore:   storagetest.New(),
			revokeReasons: map[string]string{},
			runs:          map[string]domain.ScanRun{},
		}
		j := seedScan(s.MemoryStore, "scan-exhaust-ok", "queued", false)
		w := &Worker{Store: s, Now: func() time.Time { return fixedNow }}

		done, err := w.stepExhaustRunBudgetSlice(ctx, j.ID, j.AttemptGeneration)
		Expect(err).NotTo(HaveOccurred())
		Expect(done).To(BeTrue())

		gotRun, ok := s.runs[j.ID]
		Expect(ok).To(BeTrue())
		Expect(gotRun.Stage).To(Equal("complete"))
		Expect(gotRun.Report.BudgetExhausted).To(BeTrue())
		Expect(gotRun.Report.Semantic.Reason).To(Equal("run_budget_exhausted"))

		afterJob, err := s.Job(ctx, j.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(afterJob.State).To(Equal("completed"))
	})
})

type budgetExhaustStore struct {
	*storagetest.MemoryStore
	revokeReasons map[string]string
	runs          map[string]domain.ScanRun
}

func (b *budgetExhaustStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return b.MemoryStore.Write(ctx, func(tx app.WriteTx) error {
		return fn(&budgetExhaustTx{WriteTx: tx, revokeReasons: b.revokeReasons, runs: b.runs})
	})
}

type budgetExhaustTx struct {
	app.WriteTx
	revokeReasons map[string]string
	runs          map[string]domain.ScanRun
}

func (t *budgetExhaustTx) ScanDeadlineRevokeReason(scanJobID string) (string, error) {
	return t.revokeReasons[scanJobID], nil
}

func (t *budgetExhaustTx) SetScanDeadlineRevokeReason(scanJobID, reason string) error {
	t.revokeReasons[scanJobID] = reason
	return nil
}

func (t *budgetExhaustTx) ClearScanDeadlineRevokeReason(scanJobID string) error {
	delete(t.revokeReasons, scanJobID)
	return nil
}

func (t *budgetExhaustTx) ScanCapturedVersions(string, int, int) ([]domain.ScanCapturedVersion, error) {
	return nil, nil
}

func (t *budgetExhaustTx) MaintenanceIntentsByScan(string) ([]domain.MaintenanceIntent, error) {
	return nil, nil
}

func (t *budgetExhaustTx) UpdateScanRun(r domain.ScanRun) error {
	t.runs[r.JobID] = r
	return nil
}
