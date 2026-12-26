package sqlite

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite owner records, copy sets, and retention confirmation behavior", Label("integration"), func() {
	It("persists annotations, reviews, and computes ReviewSummary updated_since_review", func() {
		fixed := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		f := newRealSQLiteStore(WithClock(seamFakeClock{t: fixed}))
		ctx := context.Background()
		f.seedObject(testSHA("ow-obj"), 1)
		f.seedContentSet("cs-ow", testSHA("ow-cs"), 1)
		f.seedDocument("doc-1", f.lib.UnfiledProjectID, "Doc")
		f.seedVersion("v1", "doc-1", "cs-ow", 1)
		f.seedVersion("v2", "doc-1", "cs-ow", 2)
		f.exec("UPDATE documents SET latest_version_id='v2',revision=2 WHERE document_id='doc-1'")

		note := domain.Annotation{
			ID: "note-1", OwnerID: f.ownerID, DocumentID: "doc-1",
			OriginalAnchor: domain.AnnotationAnchor{VersionID: "v1"},
			Anchor:         domain.AnnotationAnchor{VersionID: "v1"},
			Revision:       1, Action: "create",
		}
		reviewedAt := "2026-12-08T12:00:00Z"
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.SaveAnnotation(note)).To(Succeed())
			got, err := tx.Annotation("note-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(got.OwnerID).To(Equal(f.ownerID))
			Expect(got.ID).To(Equal("note-1"))

			return tx.SaveReview(
				domain.Review{OwnerID: f.ownerID, VersionID: "v1", State: "reviewed", ReviewedAt: &reviewedAt, Revision: 1},
				domain.ReviewEvent{ID: "ev-1", Action: "complete", OldState: "unreviewed", NewState: "reviewed", ActorSession: "sess-1", OperationID: "op-rev-1", CreatedAt: reviewedAt},
			)
		})).To(Succeed())

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			sum, err := tx.ReviewSummary(f.ownerID, "doc-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(sum.State).To(HaveValue(Equal("unreviewed")))
			Expect(sum.LastReviewedVersionID).To(HaveValue(Equal("v1")))
			Expect(sum.UpdatedSinceReview).To(HaveValue(BeTrue()))
			Expect(sum.ContinueVersionID).To(BeNil())
			return nil
		})).To(Succeed())
	})

	It("enforces copy retirement CAS and recovery-hold gating on DueCommittedBackupRetirements", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SetCopySetRetirement(domain.CopySet{ID: "cs-missing", Stage: "retiring_custody"}, "expiring")
		})).To(MatchError(domain.ErrConflict))

		f.exec("INSERT INTO copy_sets(set_id,kind,stage,job_id,value) VALUES('cs-1','backup','expiring',NULL,'{}')")
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SetCopySetRetirement(domain.CopySet{ID: "cs-1", Stage: "retiring_custody"}, "expiring")
		})).To(Succeed())
		var stage string
		Expect(f.db.QueryRowContext(ctx, "SELECT stage FROM copy_sets WHERE set_id='cs-1'").Scan(&stage)).To(Succeed())
		Expect(stage).To(Equal("retiring_custody"))

		// Active recovery hold blocks due backup retirements.
		f.exec("INSERT INTO recovery_holds(singleton,value) VALUES(1,?)", jsonBytes(domain.RecoveryHold{State: "pending_review"}))
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			rows, err := tx.DueCommittedBackupRetirements("2026-12-08T00:00:00Z", 10)
			Expect(err).NotTo(HaveOccurred())
			Expect(rows).To(BeNil())
			return nil
		})).To(Succeed())
	})

	It("persists RecordRetentionConfirmation and evaluates ConfirmedRetentionPolicy", func() {
		fixed := time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC)
		f := newRealSQLiteStore(WithClock(seamFakeClock{t: fixed}))
		ctx := context.Background()

		f.exec("INSERT INTO config_revisions(config_revision,validated_json,actor,created_at) VALUES(2,?,?,'2026-12-08T14:00:00Z')",
			`{"security":{"session_idle_seconds":null,"session_absolute_seconds":null},"retention":{"auto_purge_enabled":true}}`, f.ownerID)
		f.exec("INSERT INTO configuration_plans(plan_id,principal_id,base_revision,expires_at,value) VALUES('plan-1',?,1,'2026-12-09T00:00:00Z',?)", f.ownerID, []byte("{}"))
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.RecordRetentionConfirmation(domain.RetentionConfirmation{
				ConfigRevision: 2, PlanID: "plan-1", OwnerPrincipalID: f.ownerID,
			})
		})).To(Succeed())

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			eval, err := tx.ConfirmedRetentionPolicy()
			Expect(err).NotTo(HaveOccurred())
			Expect(eval.OwnerConfirmed).To(BeTrue())
			Expect(eval.RecoveryHoldActive).To(BeFalse())
			Expect(eval.Policy.AutoPurgeEnabled).To(BeTrue())
			return nil
		})).To(Succeed())
	})
})
