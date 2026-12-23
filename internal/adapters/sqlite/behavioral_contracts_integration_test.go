package sqlite

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite behavioral SQL contracts on real SQLite", Label("integration"), func() {
	It("persists scan stop intent, clears it, and reports active/unresolved scan provider work", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		intent := domain.ScanStopIntent{
			Reason: "authority_revoked", TriggeredAt: "2026-12-08T00:00:00Z", ConfigRevision: 3,
		}
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.(*writeTx).PutScanStopIntentDirect("scan-1", intent)
		})).To(Succeed())
		var persisted int
		Expect(f.db.QueryRowContext(ctx, "SELECT count(*) FROM resource_revisions WHERE resource_kind=? AND resource_id='scan-1'", app.ScanStopIntentResourceKind).Scan(&persisted)).To(Succeed())
		Expect(persisted).To(Equal(1))

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			wt := tx.(*writeTx)
			hasWork, err := wt.HasActiveOrUnresolvedScanProviderWork("scan-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(hasWork).To(BeFalse())
			return wt.ClearScanStopIntentDirect("scan-1")
		})).To(Succeed())

		var count int
		Expect(f.db.QueryRowContext(ctx, "SELECT count(*) FROM resource_revisions WHERE resource_kind=? AND resource_id='scan-1'", app.ScanStopIntentResourceKind).Scan(&count)).To(Succeed())
		Expect(count).To(Equal(0))

		// Active child provider attempt is detected.
		f.seedJob("scan-1", "scan", "paused")
		f.seedJob("gen-child", "maintenance", "running")
		f.exec("INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES('gen-child','scan-1','item-1',?)", []byte("{}"))
		f.exec("INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,restart_generation,may_have_dispatched,request_sha256,target_set_id,provider_request_id,provider_session_id,result_hash,reason) VALUES('att-1','gen-child',1,1,'outcome_unknown','rt-1',0,1,?,NULL,'','','','')", testSHA("r1"))
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			hasWork, err := tx.(*writeTx).HasActiveOrUnresolvedScanProviderWork("scan-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(hasWork).To(BeTrue())
			return nil
		})).To(Succeed())
	})

	It("FinalizeExhaustedScanAfterReconcile guards non-scan and stale-generation jobs", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		f.seedJob("job-import", "import", "paused")
		f.seedJob("scan-2", "scan", "paused")
		f.exec("UPDATE jobs SET attempt_generation=4 WHERE job_id='scan-2'")

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.FinalizeExhaustedScanAfterReconcile("job-import", 1)).To(Succeed())
			Expect(tx.FinalizeExhaustedScanAfterReconcile("scan-2", 3)).To(Succeed())
			return nil
		})).To(Succeed())

		var state string
		Expect(f.db.QueryRowContext(ctx, "SELECT state FROM jobs WHERE job_id='scan-2'").Scan(&state)).To(Succeed())
		Expect(state).To(Equal("paused"))
	})

	It("SaveFindingDecision enforces CAS preconditions, writes history, and SaveFindingDecisionBasis upserts basis rows", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		f.seedObject(testSHA("fd2-obj"), 1)
		f.seedContentSet("cs-fd2", testSHA("fd2-cs"), 1)
		f.seedDocument("doc-fd2", f.lib.UnfiledProjectID, "Doc")
		f.seedVersion("v-fd2", "doc-fd2", "cs-fd2", 1)
		f.seedJob("job-fd2", "scan", "completed")
		f.seedFinding("f-1", "job-fd2", f.lib.UnfiledProjectID, "doc-fd2", "v-fd2")

		dec := domain.FindingDecision{Key: "k-2", Action: "accept", Revision: 1}
		basis := domain.FindingDecisionBasis{FindingID: "f-1", Key: "k-2", Material: "m-1", OwnerRevision: 1}
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.SaveFindingDecision(dec, 0)).To(Succeed())
			Expect(tx.SaveFindingDecisionBasis(basis)).To(Succeed())
			basis.Material = "m-2"
			return tx.SaveFindingDecisionBasis(basis)
		})).To(Succeed())

		// Mismatched expected revision fails without mutating.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SaveFindingDecision(domain.FindingDecision{Key: "k-2", Action: "reject", Revision: 2}, 99)
		})).To(MatchError(domain.ErrPrecondition))

		// SaveFindingDecisionBasis preserves first basis row (ON CONFLICT DO NOTHING).
		var raw []byte
		Expect(f.db.QueryRowContext(ctx, "SELECT value FROM finding_decision_bases WHERE finding_id='f-1'").Scan(&raw)).To(Succeed())
		Expect(string(raw)).To(ContainSubstring(`"m-1"`))
	})

	It("UpsertMaintenanceSchedule, DeleteStaleMaintenanceSchedules, and RecordScheduleOccurrence persist and prune real rows", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.UpsertMaintenanceSchedule(domain.MaintenanceScheduleState{
				ScheduleKey: "global", ScopeKind: "library", Mode: "interval", IntervalSeconds: 3600,
				Timezone: "UTC", CoalescePolicy: "coalesce_one", SpecHash: "spec-1", ConfigRevision: 1,
				BasisAt: "2026-12-08T12:00:00Z", UpdatedAt: "2026-12-08T12:00:00Z",
			})).To(Succeed())
			Expect(tx.UpsertMaintenanceSchedule(domain.MaintenanceScheduleState{
				ScheduleKey: "proj:p1", ScopeKind: "project", ProjectID: "p1", Mode: "interval", IntervalSeconds: 3600,
				Timezone: "UTC", CoalescePolicy: "coalesce_one", SpecHash: "spec-2", ConfigRevision: 1,
				BasisAt: "2026-12-08T12:00:00Z", UpdatedAt: "2026-12-08T12:00:00Z",
			})).To(Succeed())
			Expect(tx.DeleteStaleMaintenanceSchedules([]string{"global"})).To(Succeed())
			return tx.RecordScheduleOccurrence(domain.ScheduleOccurrence{
				OccurrenceID: "occ-1", ScheduleKey: "global", ConfigRevision: 1,
				ScheduledDueAt: "2026-12-08T12:00:00Z", TriggeredAt: "2026-12-08T12:00:01Z",
				Outcome: "triggered", JobID: "job-1", OperationID: "op-1",
			})
		})).To(Succeed())

		var count int
		var mode, specHash, occOutcome, occJobID string
		var intervalSec int64
		Expect(f.db.QueryRowContext(ctx, "SELECT count(*) FROM maintenance_schedules").Scan(&count)).To(Succeed())
		Expect(count).To(Equal(1))
		Expect(f.db.QueryRowContext(ctx, "SELECT mode,interval_seconds,spec_hash FROM maintenance_schedules WHERE schedule_key='global'").Scan(&mode, &intervalSec, &specHash)).To(Succeed())
		Expect(mode).To(Equal("interval"))
		Expect(intervalSec).To(Equal(int64(3600)))
		Expect(specHash).To(Equal("spec-1"))
		Expect(f.db.QueryRowContext(ctx, "SELECT outcome,job_id FROM schedule_occurrences WHERE occurrence_id='occ-1'").Scan(&occOutcome, &occJobID)).To(Succeed())
		Expect(occOutcome).To(Equal("triggered"))
		Expect(occJobID).To(Equal("job-1"))

		// Empty keep list removes non-library schedules only.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.DeleteStaleMaintenanceSchedules(nil)
		})).To(Succeed())
		Expect(f.db.QueryRowContext(ctx, "SELECT count(*) FROM maintenance_schedules WHERE schedule_key='global'").Scan(&count)).To(Succeed())
		Expect(count).To(Equal(1))
	})

	It("ProbeRetentionDueWork skips disabled categories and detects due trashed documents without active purge_intents", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

		// Disabled policy returns HasDue=false.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			res, err := tx.ProbeRetentionDueWork(now, domain.RetentionPolicy{}, domain.RetentionDueProbeCursor{}, 10)
			Expect(err).NotTo(HaveOccurred())
			Expect(res.HasDue).To(BeFalse())
			return nil
		})).To(Succeed())

		// Trashed doc older than 7d without purge_intent is due.
		f.exec("INSERT INTO documents(document_id,project_id,title,lifecycle,latest_version_id,revision,previous_lifecycle,trashed_at,trash_generation) VALUES('doc-old',?,'Old','trash',NULL,1,'active','2026-11-28T12:00:00Z',1)", f.lib.UnfiledProjectID)
		var hit domain.RetentionDueProbeResult
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			var err error
			hit, err = tx.ProbeRetentionDueWork(now, domain.RetentionPolicy{Trash: "7d"}, domain.RetentionDueProbeCursor{}, 10)
			return err
		})).To(Succeed())
		Expect(hit.HasDue).To(BeTrue())
		Expect(hit.DueCategory).To(Equal("trash"))
		Expect(hit.DueKey).To(Equal("trash:doc-old"))
		Expect(hit.NextCursor.TrashAfterID).To(Equal("doc-old"))
	})

	It("Freshness queries: LatestAssessmentUnit, ClearAssessmentTriggers, and BindFreshnessCoverage operate on real rows", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		f.seedObject(testSHA("fr-obj"), 1)
		f.seedContentSet("cs-fr", testSHA("fr-cs"), 1)
		f.seedDocument("doc-fr", f.lib.UnfiledProjectID, "Doc")
		f.seedVersion("ver-1", "doc-fr", "cs-fr", 1)
		f.exec("INSERT INTO captured_target_sets(target_set_id,project_id,requested_selection,targets_json,captured_at) VALUES('ts-1',?,'\"all\"','[]','2026-12-08T10:00:00Z')", f.lib.UnfiledProjectID)
		f.exec("INSERT INTO captured_target_sets(target_set_id,project_id,requested_selection,targets_json,captured_at) VALUES('ts-new',?,'\"all\"','[]','2026-12-08T12:30:00Z')", f.lib.UnfiledProjectID)
		f.exec("INSERT INTO coverage_sets(coverage_set_id,version_id,target_set_id,run_id,scope_json,unit_kind,captured_at,origin) VALUES('cs-full','ver-1','ts-1',NULL,?,'page','2026-12-08T11:00:00Z','freshness:scan')", `{"kind":"version"}`)
		f.exec("INSERT INTO required_units(coverage_set_id,kind,page_path,region_id,reason,target_set_id) VALUES('cs-full','page','index.html','','','ts-1')")
		f.exec("INSERT INTO assessments(assessment_id,version_id,page_path,region_id,target_set_id,coverage_set_id,state,scope_json,evidence_json,config_revision,permissions_revision,origin,created_at) VALUES('as-2','ver-1','index.html','','ts-1','cs-full','assessed','{}',NULL,1,1,'freshness:scan','2026-12-08T12:00:00.005Z')")
		f.exec("INSERT INTO assessment_units(coverage_set_id,assessment_id,target_set_id,kind,page_path,region_id,outcome,discrepancy,reason) VALUES('cs-full','as-2','ts-1','page','index.html','','assessed','','')")
		f.exec("INSERT INTO observation_runs(run_id,version_id,principal_id,operation_id,requested_selection,scope_json,target_set_id,created_at) VALUES('run-1','ver-1',?,'op-1','{}','{}','ts-1','2026-12-08T11:00:00Z')", f.ownerID)
		// Seed BOTH pre-cutoff (<= 12:00:00.005Z) and post-cutoff (> 12:00:00.005Z) triggers.
		f.exec("INSERT INTO reassessment_triggers(trigger_id,run_id,version_id,target_set_id,source_id,anchor_kind,page_path,region_id,reason,changed_paths_json,observation_id,observed_at,created_at) VALUES('trg-ver','run-1','ver-1','ts-1','src-1','version','','','changed',NULL,'obs-1','2026-12-08T11:00:00Z','2026-12-08T11:00:00Z')")
		f.exec("INSERT INTO reassessment_triggers(trigger_id,run_id,version_id,target_set_id,source_id,anchor_kind,page_path,region_id,reason,changed_paths_json,observation_id,observed_at,created_at) VALUES('trg-page-pre','run-1','ver-1','ts-1','src-1','page','index.html','','changed',NULL,'obs-1','2026-12-08T11:30:00Z','2026-12-08T12:00:00.005Z')")
		f.exec("INSERT INTO reassessment_triggers(trigger_id,run_id,version_id,target_set_id,source_id,anchor_kind,page_path,region_id,reason,changed_paths_json,observation_id,observed_at,created_at) VALUES('trg-page-post','run-1','ver-1','ts-1','src-1','page','index.html','','newer',NULL,'obs-2','2026-12-08T12:00:00.006Z','2026-12-08T12:00:00.006Z')")

		// Malformed timestamp rejected.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.ClearAssessmentTriggers(domain.Assessment{ID: "as-bad", AssessedAt: "not-a-timestamp"})
		})).To(MatchError(domain.ErrContentIntegrity))

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			u, found, err := tx.LatestAssessmentUnit("ver-1", "ts-1", domain.RequiredUnit{Kind: "page", PagePath: "index.html"})
			Expect(err).NotTo(HaveOccurred())
			Expect(found).To(BeTrue())
			Expect(u.AssessmentID).To(Equal("as-2"))

			_, found, err = tx.LatestAssessmentUnit("ver-1", "ts-1", domain.RequiredUnit{Kind: "region", PagePath: "index.html", RegionID: "missing"})
			Expect(err).NotTo(HaveOccurred())
			Expect(found).To(BeFalse())

			return tx.ClearAssessmentTriggers(domain.Assessment{
				ID: "as-2", VersionID: "ver-1", TargetSetID: "ts-1", AssessedAt: "2026-12-08T12:00:00.005Z",
			})
		})).To(Succeed())

		var resolved int
		Expect(f.db.QueryRowContext(ctx, "SELECT count(*) FROM assessment_trigger_resolutions WHERE trigger_id='trg-ver' AND assessment_id='as-2'").Scan(&resolved)).To(Succeed())
		Expect(resolved).To(Equal(1))
		Expect(f.db.QueryRowContext(ctx, "SELECT count(*) FROM assessment_trigger_resolutions WHERE trigger_id='trg-page-pre' AND assessment_id='as-2'").Scan(&resolved)).To(Succeed())
		Expect(resolved).To(Equal(1))
		Expect(f.db.QueryRowContext(ctx, "SELECT count(*) FROM assessment_trigger_resolutions WHERE trigger_id='trg-page-post'").Scan(&resolved)).To(Succeed())
		Expect(resolved).To(Equal(0))

		// BindFreshnessCoverage creates a new coverage set bound to ts-new and copies required_units.
		intent := domain.MaintenanceIntent{CoverageSetID: "cs-full"}
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.(*writeTx).BindFreshnessCoverage(&intent, "ts-new")
		})).To(Succeed())
		Expect(intent.CoverageSetID).NotTo(Equal("cs-full"))
		var newTarget, copiedPath, copiedTarget string
		Expect(f.db.QueryRowContext(ctx, "SELECT target_set_id FROM coverage_sets WHERE coverage_set_id=?", intent.CoverageSetID).Scan(&newTarget)).To(Succeed())
		Expect(newTarget).To(Equal("ts-new"))
		Expect(f.db.QueryRowContext(ctx, "SELECT page_path,target_set_id FROM required_units WHERE coverage_set_id=?", intent.CoverageSetID).Scan(&copiedPath, &copiedTarget)).To(Succeed())
		Expect(copiedPath).To(Equal("index.html"))
		Expect(copiedTarget).To(Equal("ts-new"))
	})
})
