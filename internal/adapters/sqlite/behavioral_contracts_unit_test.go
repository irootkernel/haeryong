package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

var _ = Describe("SQLite adapter behavioral SQL contracts (scan stop, budget exhaustion, decisions, schedules, retention, freshness, restore)", Label("unit"), func() {
	It("PutScanStopIntentDirect, ClearScanStopIntentDirect, and HasActiveOrUnresolvedScanProviderWork bind exact SQL parameters", func() {
		store, mock := newMockStore()
		ctx := context.Background()
		intent := domain.ScanStopIntent{
			Reason: "authority_revoked", TriggeredAt: "2026-12-08T00:00:00Z", ConfigRevision: 3,
		}

		mock.ExpectBegin()
		mock.ExpectExec(`INSERT INTO resource_revisions\(resource_kind,resource_id,revision,value\)`).
			WithArgs(app.ScanStopIntentResourceKind, "scan-1", jsonBytes(intent)).
			WillReturnResult(1, 1)
		mock.ExpectExec(`DELETE FROM resource_revisions WHERE resource_kind=\? AND resource_id=\?`).
			WithArgs(app.ScanStopIntentResourceKind, "scan-1").
			WillReturnResult(0, 1)
		mock.ExpectQuery(`WITH child_jobs AS`).
			WithArgs("scan-1", "scan-1", "scan-1", "scan-1", "scan-1").
			WillReturnRows(sqlmock.NewRows("has_work").AddRow(1))
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			wt := tx.(*writeTx)
			Expect(wt.PutScanStopIntentDirect("scan-1", intent)).To(Succeed())
			Expect(wt.ClearScanStopIntentDirect("scan-1")).To(Succeed())
			hasWork, err := wt.HasActiveOrUnresolvedScanProviderWork("scan-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(hasWork).To(BeTrue())
			return nil
		})).To(Succeed())
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("FinalizeExhaustedScanAfterReconcile guards non-scan and stale-generation jobs before touching children", func() {
		store, mock := newMockStore()
		ctx := context.Background()
		jobCols := []string{"kind", "state", "attempt_generation", "cancel_requested", "parent_id", "upload_id", "error", "scope", "config_revision", "permissions_revisions", "deadline", "revision", "result", "context_refs"}

		// 1. Non-scan job returns nil immediately without querying scan_runs.
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT kind,state,attempt_generation,cancel_requested`).
			WithArgs("job-1").
			WillReturnRows(
				sqlmock.NewRows(jobCols...).AddRow("import", "paused", int64(2), 0, "", "", "", []byte("{}"), int64(1), []byte("{}"), "", int64(1), []byte(nil), []byte("[]")),
			)
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.FinalizeExhaustedScanAfterReconcile("job-1", 2)
		})).To(Succeed())

		// 2. Stale expectedGeneration on a paused scan also returns nil without mutating.
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT kind,state,attempt_generation,cancel_requested`).
			WithArgs("scan-2").
			WillReturnRows(
				sqlmock.NewRows(jobCols...).AddRow("scan", "paused", int64(4), 0, "", "", "", []byte("{}"), int64(1), []byte("{}"), "", int64(1), []byte(nil), []byte("[]")),
			)
		mock.ExpectQuery(`WITH child_jobs AS`).
			WithArgs("scan-2", "scan-2", "scan-2", "scan-2").
			WillReturnRows(
				sqlmock.NewRows("total", "unknown", "latest", "pending").AddRow(int64(0), int64(0), "", int64(0)),
			)
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.FinalizeExhaustedScanAfterReconcile("scan-2", 3)
		})).To(Succeed())
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("SaveFindingDecision enforces CAS preconditions, writes history with exact args, and SaveFindingDecisionBasis upserts basis rows", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		// 1. Existing revision 2 vs expected 1 maps to domain.ErrPrecondition without mutating.
		existingJSON := jsonBytes(domain.FindingDecision{Key: "k-1", Action: "accept", Revision: 2})
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT value FROM management_decisions WHERE decision_key=\?`).
			WithArgs("k-1").
			WillReturnRows(sqlmock.NewRows("value").AddRow(existingJSON))
		mock.ExpectRollback()

		err := store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SaveFindingDecision(domain.FindingDecision{Key: "k-1", Action: "reject", Revision: 2}, 1)
		})
		Expect(err).To(MatchError(domain.ErrPrecondition))

		// 2. Valid CAS inserts into management_decisions + management_decision_history, and SaveFindingDecisionBasis upserts finding_decision_bases.
		dec := domain.FindingDecision{Key: "k-2", Action: "accept", Revision: 1}
		basis := domain.FindingDecisionBasis{FindingID: "f-1", Key: "k-2", Material: "m-1", OwnerRevision: 1}
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT value FROM management_decisions WHERE decision_key=\?`).
			WithArgs("k-2").
			WillReturnError(sql.ErrNoRows)
		mock.ExpectExec(`INSERT INTO management_decisions`).
			WithArgs("k-2", int64(1), jsonBytes(dec)).
			WillReturnResult(1, 1)
		mock.ExpectExec(`INSERT INTO management_decision_history`).
			WithArgs("k-2", int64(1), jsonBytes(dec)).
			WillReturnResult(1, 1)
		mock.ExpectExec(`INSERT INTO finding_decision_bases`).
			WithArgs("f-1", jsonBytes(basis)).
			WillReturnResult(1, 1)
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.SaveFindingDecision(dec, 0)).To(Succeed())
			return tx.SaveFindingDecisionBasis(basis)
		})).To(Succeed())
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("UpsertMaintenanceSchedule, DeleteStaleMaintenanceSchedules, and RecordScheduleOccurrence bind exact SQL arguments", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		mock.ExpectBegin()
		mock.ExpectExec(`INSERT INTO maintenance_schedules`).
			WithArgs(
				"global", "library", "", "interval", int64(3600),
				"", "UTC", "coalesce_one", "spec-1", int64(2),
				[]byte("{}"), "2026-12-08T12:00:00Z", "", "", "",
				"", "", "", int64(0),
				"", "", "", int64(0), "", "2026-12-08T12:00:00Z",
			).
			WillReturnResult(1, 1)
		mock.ExpectExec(`DELETE FROM maintenance_schedules WHERE schedule_key NOT IN`).
			WithArgs(`["global"]`).
			WillReturnResult(0, 1)
		mock.ExpectExec(`DELETE FROM maintenance_schedules WHERE scope_kind != 'library'`).
			WillReturnResult(0, 1)
		mock.ExpectExec(`INSERT INTO schedule_occurrences`).
			WithArgs(
				"occ-1", "global", int64(2), "2026-12-08T12:00:00Z",
				"2026-12-08T12:00:01Z", "admitted", "", "job-1", "op-1",
				int64(0), int64(1), "", "", "", "", sqlmock.AnyArg(),
			).
			WillReturnResult(1, 1)
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.UpsertMaintenanceSchedule(domain.MaintenanceScheduleState{
				ScheduleKey:     "global",
				ScopeKind:       "library",
				Mode:            "interval",
				IntervalSeconds: 3600,
				SpecHash:        "spec-1",
				ConfigRevision:  2,
				BasisAt:         "2026-12-08T12:00:00Z",
				UpdatedAt:       "2026-12-08T12:00:00Z",
			})).To(Succeed())
			Expect(tx.DeleteStaleMaintenanceSchedules([]string{"global"})).To(Succeed())
			Expect(tx.DeleteStaleMaintenanceSchedules(nil)).To(Succeed())
			Expect(tx.RecordScheduleOccurrence(domain.ScheduleOccurrence{
				OccurrenceID:   "occ-1",
				ScheduleKey:    "global",
				ConfigRevision: 2,
				ScheduledDueAt: "2026-12-08T12:00:00Z",
				TriggeredAt:    "2026-12-08T12:00:01Z",
				Outcome:        "admitted",
				JobID:          "job-1",
				OperationID:    "op-1",
			})).To(Succeed())
			return nil
		})).To(Succeed())
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("ProbeRetentionDueWork skips disabled categories, returns due trash work with exact keyset args, and propagates SQL errors", func() {
		ctx := context.Background()
		now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

		// 1. Disabled retention policy completes without querying and advances category cursor.
		s1, m1 := newMockStore()
		m1.ExpectBegin()
		m1.ExpectCommit()
		var res domain.RetentionDueProbeResult
		Expect(s1.Write(ctx, func(tx app.WriteTx) error {
			var e error
			res, e = tx.ProbeRetentionDueWork(now, domain.RetentionPolicy{}, domain.RetentionDueProbeCursor{}, 10)
			return e
		})).To(Succeed())
		Expect(res.HasDue).To(BeFalse())
		Expect(m1.ExpectationsWereMet()).To(Succeed())

		// 2. Active Trash retention policy finds a due trashed document past retention duration without an active purge_intent.
		s2, m2 := newMockStore()
		m2.ExpectBegin()
		m2.ExpectQuery(`SELECT document_id,trashed_at FROM documents WHERE lifecycle='trash' ORDER BY document_id ASC LIMIT \?`).
			WithArgs(8).
			WillReturnRows(sqlmock.NewRows("document_id", "trashed_at").AddRow("doc-old", "2026-11-28T12:00:00Z"))
		m2.ExpectQuery(`SELECT 1 FROM purge_intents WHERE document_id=\? LIMIT 1`).
			WithArgs("doc-old").
			WillReturnError(sql.ErrNoRows)
		m2.ExpectCommit()
		var hit domain.RetentionDueProbeResult
		Expect(s2.Write(ctx, func(tx app.WriteTx) error {
			var e error
			hit, e = tx.ProbeRetentionDueWork(now, domain.RetentionPolicy{Trash: "7d"}, domain.RetentionDueProbeCursor{}, 10)
			return e
		})).To(Succeed())
		Expect(hit.HasDue).To(BeTrue())
		Expect(hit.DueCategory).To(Equal("trash"))
		Expect(hit.DueKey).To(Equal("trash:doc-old"))
		Expect(hit.ScannedRows).To(Equal(1))
		Expect(hit.NextCursor.TrashAfterID).To(Equal("doc-old"))
		Expect(hit.NextCursor.CategoryIndex).To(Equal(1))
		Expect(m2.ExpectationsWereMet()).To(Succeed())

		// 3. Probe SQL errors roll back cleanly.
		s3, m3 := newMockStore()
		sentinel := errors.New("probe query failed")
		m3.ExpectBegin()
		m3.ExpectQuery(`SELECT document_id,trashed_at FROM documents WHERE lifecycle='trash'`).
			WithArgs(8).
			WillReturnError(sentinel)
		m3.ExpectRollback()
		err := s3.Write(ctx, func(tx app.WriteTx) error {
			_, e := tx.ProbeRetentionDueWork(now, domain.RetentionPolicy{Trash: "7d"}, domain.RetentionDueProbeCursor{}, 10)
			return e
		})
		Expect(err).To(MatchError(sentinel))
		Expect(m3.ExpectationsWereMet()).To(Succeed())
	})

	It("Freshness SQL contracts: assessmentInstantSQL, LatestAssessmentUnit, ClearAssessmentTriggers, and BindFreshnessCoverage bind exact parameters", func() {
		Expect(assessmentInstantSQL("a.created_at")).To(Equal("(substr(a.created_at,1,19)||'.'||substr(rtrim(substr(a.created_at,21),'Z')||'000000000',1,9))"))

		ctx := context.Background()
		store, mock := newMockStore()

		// 1. LatestAssessmentUnit hit and sql.ErrNoRows miss.
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT u\.coverage_set_id,u\.assessment_id,u\.target_set_id,u\.kind,u\.page_path,u\.region_id`).
			WithArgs("ver-1", "ts-1", "ts-1", "region", "index.html", "r-1").
			WillReturnRows(
				sqlmock.NewRows("coverage_set_id", "assessment_id", "target_set_id", "kind", "page_path", "region_id", "outcome", "discrepancy", "reason", "created_at").
					AddRow("cs-1", "as-1", "ts-1", "region", "index.html", "r-1", "assessed", "", "", "2026-12-08T12:00:00.005Z"),
			)
		mock.ExpectQuery(`SELECT u\.coverage_set_id,u\.assessment_id,u\.target_set_id,u\.kind,u\.page_path,u\.region_id`).
			WithArgs("ver-1", "ts-1", "ts-1", "region", "index.html", "r-missing").
			WillReturnError(sql.ErrNoRows)
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			u, found, err := tx.LatestAssessmentUnit("ver-1", "ts-1", domain.RequiredUnit{Kind: "region", PagePath: "index.html", RegionID: "r-1"})
			Expect(err).NotTo(HaveOccurred())
			Expect(found).To(BeTrue())
			Expect(u.AssessmentID).To(Equal("as-1"))
			Expect(u.Outcome).To(Equal("assessed"))

			_, found, err = tx.LatestAssessmentUnit("ver-1", "ts-1", domain.RequiredUnit{Kind: "region", PagePath: "index.html", RegionID: "r-missing"})
			Expect(err).NotTo(HaveOccurred())
			Expect(found).To(BeFalse())
			return nil
		})).To(Succeed())

		// 2. ClearAssessmentTriggers rejects malformed timestamp with ErrContentIntegrity, and for valid RFC3339Nano
		// clears matching triggers with padded UTC cutoff plus full-version trigger rollup when all required units are assessed.
		mock.ExpectBegin()
		mock.ExpectRollback()
		err := store.Write(ctx, func(tx app.WriteTx) error {
			return tx.ClearAssessmentTriggers(domain.Assessment{ID: "as-bad", AssessedAt: "not-a-timestamp"})
		})
		Expect(err).To(MatchError(domain.ErrContentIntegrity))

		cutoff := "2026-12-08T12:00:00.005000000"
		mock.ExpectBegin()
		mock.ExpectExec(`INSERT OR IGNORE INTO assessment_trigger_resolutions SELECT g\.trigger_id,\? FROM reassessment_triggers g`).
			WithArgs("as-2", "ver-1", "ts-1", cutoff, "as-2").
			WillReturnResult(1, 1)
		mock.ExpectQuery(`SELECT coverage_set_id,version_id,coalesce\(target_set_id,''\)`).
			WithArgs("ver-1", "ts-1", "ts-1").
			WillReturnRows(
				sqlmock.NewRows("coverage_set_id", "version_id", "target_set_id", "run_id", "scope_json", "unit_kind", "captured_at", "origin").
					AddRow("cs-full", "ver-1", "ts-1", "", []byte(`{"kind":"version"}`), "page", "2026-12-08T11:00:00Z", "freshness:scan"),
			)
		mock.ExpectQuery(`SELECT coverage_set_id,kind,page_path,region_id,reason,target_set_id FROM required_units WHERE coverage_set_id=\?`).
			WithArgs("cs-full", "", "", "", 256).
			WillReturnRows(
				sqlmock.NewRows("coverage_set_id", "kind", "page_path", "region_id", "reason", "target_set_id").
					AddRow("cs-full", "page", "index.html", "", "", "ts-1"),
			)
		mock.ExpectQuery(`SELECT coverage_set_id,kind,page_path,region_id,reason,target_set_id FROM required_units WHERE coverage_set_id=\?`).
			WithArgs("cs-full", "page", "index.html", "", 256).
			WillReturnRows(
				sqlmock.NewRows("coverage_set_id", "kind", "page_path", "region_id", "reason", "target_set_id"),
			)
		mock.ExpectQuery(`SELECT u\.coverage_set_id,u\.assessment_id,u\.target_set_id,u\.kind,u\.page_path,u\.region_id`).
			WithArgs("ver-1", "ts-1", "ts-1", "page", "index.html", "").
			WillReturnRows(
				sqlmock.NewRows("coverage_set_id", "assessment_id", "target_set_id", "kind", "page_path", "region_id", "outcome", "discrepancy", "reason", "created_at").
					AddRow("cs-full", "as-2", "ts-1", "page", "index.html", "", "assessed", "", "", "2026-12-08T12:00:00.005Z"),
			)
		mock.ExpectExec(`INSERT OR IGNORE INTO assessment_trigger_resolutions SELECT trigger_id,\? FROM reassessment_triggers WHERE version_id=\? AND target_set_id=\? AND anchor_kind='version'`).
			WithArgs("as-2", "ver-1", "ts-1", cutoff).
			WillReturnResult(1, 1)
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.ClearAssessmentTriggers(domain.Assessment{
				ID:          "as-2",
				VersionID:   "ver-1",
				TargetSetID: "ts-1",
				AssessedAt:  "2026-12-08T12:00:00.005Z",
			})
		})).To(Succeed())

		// 3. BindFreshnessCoverage rebinds coverage set + required units onto a new target set ID and updates the intent.
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT coverage_set_id,version_id,target_set_id,run_id,scope_json,unit_kind,captured_at,origin FROM coverage_sets WHERE coverage_set_id=\?`).
			WithArgs("cs-old").
			WillReturnRows(
				sqlmock.NewRows("coverage_set_id", "version_id", "target_set_id", "run_id", "scope_json", "unit_kind", "captured_at", "origin").
					AddRow("cs-old", "ver-1", "ts-old", "", []byte(`{"kind":"page"}`), "page", "2026-12-08T10:00:00Z", "freshness:scan"),
			)
		mock.ExpectQuery(`SELECT target_set_id,project_id,requested_selection,targets_json,captured_at FROM captured_target_sets WHERE target_set_id=\?`).
			WithArgs("ts-new").
			WillReturnRows(
				sqlmock.NewRows("target_set_id", "project_id", "requested_selection", "targets_json", "captured_at").
					AddRow("ts-new", "proj-1", "all", []byte(`[]`), "2026-12-08T12:30:00Z"),
			)
		mock.ExpectQuery(`SELECT coverage_set_id,kind,page_path,region_id,reason,target_set_id FROM required_units WHERE coverage_set_id=\?`).
			WithArgs("cs-old", "", "", "", 256).
			WillReturnRows(
				sqlmock.NewRows("coverage_set_id", "kind", "page_path", "region_id", "reason", "target_set_id").
					AddRow("cs-old", "page", "index.html", "", "", "ts-old"),
			)
		mock.ExpectQuery(`SELECT coverage_set_id,kind,page_path,region_id,reason,target_set_id FROM required_units WHERE coverage_set_id=\?`).
			WithArgs("cs-old", "page", "index.html", "", 256).
			WillReturnRows(
				sqlmock.NewRows("coverage_set_id", "kind", "page_path", "region_id", "reason", "target_set_id"),
			)
		mock.ExpectExec(`INSERT INTO coverage_sets`).
			WithArgs(sqlmock.AnyArg(), "ver-1", "ts-new", nil, []byte(`{"kind":"page"}`), "page", "2026-12-08T12:30:00Z", "freshness:scan").
			WillReturnResult(1, 1)
		mock.ExpectExec(`INSERT INTO required_units`).
			WithArgs(sqlmock.AnyArg(), "page", "index.html", "", "", "ts-new").
			WillReturnResult(1, 1)
		mock.ExpectCommit()

		intent := domain.MaintenanceIntent{CoverageSetID: "cs-old"}
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.(*writeTx).BindFreshnessCoverage(&intent, "ts-new")
		})).To(Succeed())
		Expect(intent.CoverageSetID).NotTo(Equal("cs-old"))
		Expect(intent.CoverageSetID).NotTo(BeEmpty())
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("protectRestoredDatabaseDB rejects PRAGMA table_list failures cleanly before mutating schema or epochs", func() {
		db, mock, err := sqlmock.New()
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { _ = db.Close() })

		boom := errors.New("schema table missing")
		mock.ExpectQuery(`PRAGMA table_list`).WillReturnError(boom)

		_, err = protectRestoredDatabaseDB(
			context.Background(),
			db,
			service.Profile{ProfileID: "prof-1"},
			"restore-1",
			json.RawMessage(`{}`),
			func(map[string]any) error { return nil },
		)
		Expect(err).To(MatchError(boom))
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})
})
