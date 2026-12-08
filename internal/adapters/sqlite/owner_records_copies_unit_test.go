package sqlite

import (
	"context"
	"database/sql"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

var _ = Describe("sqlite owner records, copy sets, and retention parser contracts", Label("unit"), func() {
	It("persists annotations, reviews, and computes ReviewSummary updated_since_review", func() {
		fixed := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		store, mock := newMockStore(WithClock(seamFakeClock{t: fixed}))
		ctx := context.Background()

		note := domain.Annotation{
			ID:             "note-1",
			OwnerID:        "owner-1",
			DocumentID:     "doc-1",
			OriginalAnchor: domain.AnnotationAnchor{VersionID: "v1"},
			Anchor:         domain.AnnotationAnchor{VersionID: "v1"},
			Revision:       1,
			Action:         "create",
		}
		mock.ExpectBegin()
		mock.ExpectExec(`INSERT INTO annotations VALUES`).WillReturnResult(1, 1)
		mock.ExpectExec(`INSERT INTO annotation_history VALUES`).WithArgs("note-1", int64(1), sqlmock.AnyArg()).WillReturnResult(1, 1)
		mock.ExpectExec(`INSERT INTO events`).WithArgs("annotation", "note-1", "resource.invalidated", int64(1), sqlmock.AnyArg(), fixed.Format(time.RFC3339Nano)).WillReturnResult(1, 1)
		mock.ExpectQuery(`SELECT owner_id,value FROM annotations WHERE annotation_id=\?`).
			WithArgs("note-1").WillReturnRows(sqlmock.NewRows("o", "v").AddRow("owner-1", jsonBytes(note)))
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.SaveAnnotation(note)).To(Succeed())
			got, err := tx.Annotation("note-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(got.OwnerID).To(Equal("owner-1"))
			Expect(got.ID).To(Equal("note-1"))
			return nil
		})).To(Succeed())

		// SaveReview propagates LastInsertId() sequence into review_states and ReviewSummary flags updated_since_review
		reviewedAt := "2026-12-08T12:00:00Z"
		mock.ExpectBegin()
		mock.ExpectExec(`INSERT INTO review_events`).WillReturnResult(17, 1)
		mock.ExpectExec(`INSERT INTO review_states`).
			WithArgs("owner-1", "v1", "reviewed", &reviewedAt, int64(1), int64(17)).WillReturnResult(1, 1)
		mock.ExpectExec(`INSERT INTO events`).
			WithArgs("review", "v1", "resource.invalidated", int64(1), sqlmock.AnyArg(), fixed.Format(time.RFC3339Nano)).WillReturnResult(1, 1)
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SaveReview(
				domain.Review{OwnerID: "owner-1", VersionID: "v1", State: "reviewed", ReviewedAt: &reviewedAt, Revision: 1},
				domain.ReviewEvent{ID: "ev-1", Action: "mark_reviewed", OldState: "unreviewed", NewState: "reviewed", CreatedAt: reviewedAt},
			)
		})).To(Succeed())

		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT project_id,title,lifecycle,coalesce\(latest_version_id,''\),revision,updated_at FROM documents WHERE document_id=\?`).
			WithArgs("doc-1").WillReturnRows(sqlmock.NewRows("p", "t", "l", "lv", "r", "u").AddRow("p1", "Doc", "active", "v2", int64(2), reviewedAt))
		mock.ExpectQuery(`SELECT state,reviewed_at,revision,event_sequence FROM review_states WHERE owner_id=\? AND version_id=\?`).
			WithArgs("owner-1", "v2").WillReturnError(sql.ErrNoRows)
		mock.ExpectQuery(`SELECT r\.version_id,v\.sequence FROM review_states r JOIN document_versions v`).
			WithArgs("owner-1", "doc-1").WillReturnRows(sqlmock.NewRows("vid", "seq").AddRow("v1", int64(1)))
		mock.ExpectQuery(`SELECT sequence FROM document_versions WHERE version_id=\?`).
			WithArgs("v2").WillReturnRows(sqlmock.NewRows("seq").AddRow(int64(2)))
		mock.ExpectQuery(`SELECT r\.version_id FROM review_states r JOIN document_versions v`).
			WithArgs("owner-1", "doc-1").WillReturnError(sql.ErrNoRows)
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			sum, err := tx.ReviewSummary("owner-1", "doc-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(sum.State).To(HaveValue(Equal("unreviewed")))
			Expect(sum.LastReviewedVersionID).To(HaveValue(Equal("v1")))
			Expect(sum.UpdatedSinceReview).To(HaveValue(BeTrue()))
			Expect(sum.ContinueVersionID).To(BeNil())
			return nil
		})).To(Succeed())

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("validates canonical UTC retry timestamps, copy retirement CAS, and recovery-hold gating", func() {
		ts, ok := parseCanonicalUTCRetryAt("2026-12-08T01:02:03Z")
		Expect(ok).To(BeTrue())
		Expect(ts.Format(time.RFC3339)).To(Equal("2026-12-08T01:02:03Z"))

		_, ok = parseCanonicalUTCRetryAt("2026-12-08T01:02:03.123456789Z")
		Expect(ok).To(BeTrue())

		for _, bad := range []string{
			"",
			"2026-12-08T01:02:03+09:00",
			"2026-12-08 01:02:03Z",
			"2026-12-08T01:02:03.Z",
			"2026-12-08T01:02:03.1234567890Z",
			"2026-02-30T01:02:03Z",
		} {
			_, ok = parseCanonicalUTCRetryAt(bad)
			Expect(ok).To(BeFalse(), "expected invalid timestamp: %q", bad)
		}

		store, mock := newMockStore()
		ctx := context.Background()

		// SetCopySetRetirement returns ErrConflict when CAS affects 0 rows
		mock.ExpectBegin()
		mock.ExpectExec(`UPDATE copy_sets SET stage=\?,value=\? WHERE set_id=\? AND stage=\?`).
			WithArgs("retiring_custody", sqlmock.AnyArg(), "cs-1", "expiring").WillReturnResult(0, 0)
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SetCopySetRetirement(domain.CopySet{ID: "cs-1", Stage: "retiring_custody"}, "expiring")
		})).To(MatchError(domain.ErrConflict))

		// DueCommittedBackupRetirements returns nil immediately when unreviewed recovery hold is active
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT value FROM recovery_holds WHERE singleton=1`).
			WillReturnRows(sqlmock.NewRows("v").AddRow(jsonBytes(domain.RecoveryHold{State: "pending_review"})))
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			rows, err := tx.DueCommittedBackupRetirements("2026-12-08T00:00:00Z", 10)
			Expect(err).NotTo(HaveOccurred())
			Expect(rows).To(BeNil())
			return nil
		})).To(Succeed())

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("parses retention durations strictly and evaluates ConfirmedRetentionPolicy", func() {
		d, ok := parseRetentionDuration("30d")
		Expect(ok).To(BeTrue())
		Expect(d).To(Equal(30 * 24 * time.Hour))

		d, ok = parseRetentionDuration("2w")
		Expect(ok).To(BeTrue())
		Expect(d).To(Equal(14 * 24 * time.Hour))

		for _, bad := range []string{"", "indefinite", "0d", "-5h", "10y", "999999999999999d", "abc"} {
			_, ok := parseRetentionDuration(bad)
			Expect(ok).To(BeFalse(), "expected rejected duration: %q", bad)
		}

		fixed := time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC)
		store, mock := newMockStore(WithClock(seamFakeClock{t: fixed}))
		ctx := context.Background()

		// RecordRetentionConfirmation fills empty ConfirmedAt from deterministic clock
		mock.ExpectBegin()
		mock.ExpectExec(`INSERT INTO retention_policy_confirmations`).
			WithArgs(int64(4), "plan-1", "owner-1", fixed.Format(time.RFC3339Nano)).WillReturnResult(1, 1)
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.RecordRetentionConfirmation(domain.RetentionConfirmation{
				ConfigRevision: 4, PlanID: "plan-1", OwnerPrincipalID: "owner-1",
			})
		})).To(Succeed())

		// ConfirmedRetentionPolicy joins config, auth, hold, and owner confirmation
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT config_revision,validated_json,actor FROM config_revisions ORDER BY config_revision DESC LIMIT 1`).
			WillReturnRows(sqlmock.NewRows("r", "v", "a").AddRow(int64(4), []byte(`{"security":{"pairing_expiry_seconds":300},"retention":{"auto_purge_enabled":true}}`), "owner-1"))
		mock.ExpectQuery(`SELECT library_id,auth_epoch,principal_id FROM libraries,auth_owner`).
			WillReturnRows(sqlmock.NewRows("l", "ae", "o").AddRow("lib-1", "ae-1", "owner-1"))
		mock.ExpectQuery(`SELECT validated_json FROM config_revisions ORDER BY config_revision DESC LIMIT 1`).
			WillReturnRows(sqlmock.NewRows("v").AddRow([]byte(`{"security":{"pairing_expiry_seconds":300}}`)))
		mock.ExpectQuery(`SELECT value FROM recovery_holds WHERE singleton=1`).
			WillReturnError(sql.ErrNoRows)
		mock.ExpectQuery(`SELECT config_revision,plan_id,owner_principal_id,confirmed_at FROM retention_policy_confirmations`).
			WithArgs(int64(4), "owner-1").WillReturnRows(sqlmock.NewRows("r", "p", "o", "c").AddRow(int64(4), "plan-1", "owner-1", fixed.Format(time.RFC3339Nano)))
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			eval, err := tx.ConfirmedRetentionPolicy()
			Expect(err).NotTo(HaveOccurred())
			Expect(eval.OwnerConfirmed).To(BeTrue())
			Expect(eval.RecoveryHoldActive).To(BeFalse())
			Expect(eval.Policy.AutoPurgeEnabled).To(BeTrue())
			return nil
		})).To(Succeed())

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})
})
