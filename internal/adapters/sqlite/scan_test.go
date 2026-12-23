package sqlite

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite scan and maintenance report behavior", Label("integration"), func() {
	It("rejects mismatched JobID in SaveScanReportSnapshot and persists report to scan_runs and jobs", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		f.seedJob("scan-1", "scan", "running")
		f.exec("INSERT INTO scan_runs(job_id,principal_id,auth_kind,scope_hash,target_set_id,requested_scope,effective_policy,config_revision,permissions_revisions,stage,denominator,report,captured_at,updated_at) VALUES('scan-1',?,'owner','sh',NULL,'{}','{}',1,'{}','inventory','{}','{}','2026-12-08T00:00:00Z','2026-12-08T00:00:00Z')", f.ownerID)

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SaveScanReportSnapshot("scan-1", domain.ScanReport{JobID: "scan-other"})
		})).To(MatchError(domain.ErrInvalidTarget))

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SaveScanReportSnapshot("scan-1", domain.ScanReport{JobID: "scan-1", Stage: "inspect"})
		})).To(Succeed())

		var result, report []byte
		Expect(f.db.QueryRowContext(ctx, "SELECT result FROM jobs WHERE job_id='scan-1'").Scan(&result)).To(Succeed())
		Expect(string(result)).To(ContainSubstring(`"inspect"`))
		Expect(f.db.QueryRowContext(ctx, "SELECT report FROM scan_runs WHERE job_id='scan-1'").Scan(&report)).To(Succeed())
		Expect(string(report)).To(ContainSubstring(`"inspect"`))
		Expect(report).To(Equal(result))
	})

	It("queries MaintenanceAttempts and MaintenanceAssessmentUnits / ByVersion tuples accurately", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		f.seedObject(testSHA("sc-obj"), 1)
		f.seedContentSet("cs-sc", testSHA("sc-cs"), 1)
		f.seedDocument("doc-sc", f.lib.UnfiledProjectID, "Doc")
		f.seedVersion("v1", "doc-sc", "cs-sc", 1)
		f.seedVersion("v2", "doc-sc", "cs-sc", 2)
		f.seedJob("scan-1", "scan", "running")
		f.exec("INSERT INTO scan_runs(job_id,principal_id,auth_kind,scope_hash,target_set_id,requested_scope,effective_policy,config_revision,permissions_revisions,stage,denominator,report,captured_at,updated_at) VALUES('scan-1',?,'owner','sh',NULL,'{}','{}',1,'{}','inventory','{}','{}','2026-12-08T00:00:00Z','2026-12-08T00:00:00Z')", f.ownerID)
		f.seedJob("gen-1", "generation", "completed")
		f.seedFinding("f-sc", "scan-1", f.lib.UnfiledProjectID, "doc-sc", "v1")
		f.exec("INSERT INTO drafts(draft_id,project_id,document_id,job_id,state,revision,content_set_id,value) VALUES('dr-1',?,'doc-sc','gen-1','ready',1,NULL,'{}')", f.lib.UnfiledProjectID)
		f.exec("INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,restart_generation,may_have_dispatched,request_sha256,target_set_id,provider_request_id,provider_session_id,result_hash,reason) VALUES('att-1','gen-1',1,1,'result_saved','rt-1',0,1,?,NULL,'req-1','sess-1',NULL,'')", testSHA("req-1"))
		f.exec("INSERT INTO generation_intents(job_id,value) VALUES('gen-1',?)", []byte(`{"scan_job_id":"scan-1","admission_kind":"owner_retry"}`))
		f.exec("INSERT INTO finding_generations(job_id,draft_id,finding_id,scan_job_id,admission_kind,predecessor_draft_id,value) VALUES('gen-1','dr-1','f-sc','scan-1','owner_retry',NULL,?)", []byte("{}"))
		f.exec("INSERT INTO scan_captured_versions(job_id,version_ordinal,project_id,document_id,version_id,captured_at) VALUES('scan-1',1,?,'doc-sc','v1','2026-12-08T00:00:00Z')", f.lib.UnfiledProjectID)
		f.exec("INSERT INTO scan_captured_versions(job_id,version_ordinal,project_id,document_id,version_id,captured_at) VALUES('scan-1',2,?,'doc-sc','v2','2026-12-08T00:00:00Z')", f.lib.UnfiledProjectID)
		f.exec("INSERT INTO captured_target_sets(target_set_id,project_id,requested_selection,targets_json,captured_at) VALUES('ts-1',?,?,'[]','2026-12-08T00:00:00Z')", f.lib.UnfiledProjectID, []byte("{}"))
		f.exec("INSERT INTO coverage_sets(coverage_set_id,version_id,target_set_id,run_id,scope_json,unit_kind,captured_at,origin) VALUES('cs-1','v1','ts-1',NULL,?,'page','2026-12-08T00:00:00Z','freshness:scan-1')", []byte("{}"))
		f.exec("INSERT INTO coverage_sets(coverage_set_id,version_id,target_set_id,run_id,scope_json,unit_kind,captured_at,origin) VALUES('cs-2','v2','ts-1',NULL,?,'version','2026-12-08T00:00:01Z','freshness:scan-1')", []byte("{}"))
		f.exec("INSERT INTO assessments(assessment_id,version_id,page_path,region_id,target_set_id,coverage_set_id,state,scope_json,evidence_json,config_revision,permissions_revision,origin,created_at) VALUES('a-1','v1','index.html','','ts-1','cs-1','assessed','{}',NULL,1,1,'freshness:scan-1','2026-12-08T00:00:00Z')")
		f.exec("INSERT INTO assessments(assessment_id,version_id,page_path,region_id,target_set_id,coverage_set_id,state,scope_json,evidence_json,config_revision,permissions_revision,origin,created_at) VALUES('a-2','v2','','','ts-1','cs-2','partial','{}',NULL,1,1,'freshness:scan-1','2026-12-08T00:00:01Z')")
		f.exec("INSERT INTO assessment_units(coverage_set_id,assessment_id,target_set_id,kind,page_path,region_id,outcome,discrepancy,reason) VALUES('cs-1','a-1','ts-1','page','index.html','','assessed','','')")
		f.exec("INSERT INTO assessment_units(coverage_set_id,assessment_id,target_set_id,kind,page_path,region_id,outcome,discrepancy,reason) VALUES('cs-2','a-2','ts-1','version','','','partial','changed','')")

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			attempts, err := tx.MaintenanceAttempts("scan-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(attempts).To(Equal(map[string]string{"att-1": "owner_retry"}))

			units, err := tx.MaintenanceAssessmentUnits("scan-1", "v1")
			Expect(err).NotTo(HaveOccurred())
			Expect(units).To(HaveLen(1))
			Expect(units[0].Outcome).To(Equal("assessed"))

			byVer, err := tx.MaintenanceAssessmentUnitsByVersion("scan-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(byVer).To(HaveLen(2))
			Expect(byVer["v2"][0].Outcome).To(Equal("partial"))
			return nil
		})).To(Succeed())
	})
})
