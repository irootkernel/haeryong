package sqlite

import (
	"context"
	"database/sql"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

var _ = Describe("sqlite scan and maintenance report adapter contracts", Label("unit"), func() {
	It("rejects mismatched JobID in SaveScanReportSnapshot and writes report to scan_runs and jobs", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		// Mismatched report.JobID fails before SQL
		mock.ExpectBegin()
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SaveScanReportSnapshot("scan-1", domain.ScanReport{JobID: "scan-other"})
		})).To(MatchError(domain.ErrInvalidTarget))

		// Valid SaveScanReportSnapshot preserves triggers if absent (queries ScanRun, falls back gracefully if ErrNoRows) and updates scan_runs + jobs
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT job_id,principal_id,auth_kind,scope_hash,target_set_id`).
			WithArgs("scan-1").WillReturnError(sql.ErrNoRows)
		mock.ExpectExec(`UPDATE scan_runs SET report=\? WHERE job_id=\?`).
			WithArgs(sqlmock.AnyArg(), "scan-1").WillReturnResult(0, 1)
		mock.ExpectExec(`UPDATE jobs SET result=\? WHERE job_id=\?`).
			WithArgs(sqlmock.AnyArg(), "scan-1").WillReturnResult(0, 1)
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SaveScanReportSnapshot("scan-1", domain.ScanReport{JobID: "scan-1", Stage: "inspect"})
		})).To(Succeed())

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("scans MaintenanceAttempts and MaintenanceAssessmentUnits / ByVersion tuples accurately", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT a\.attempt_id,coalesce\(g\.admission_kind,'scan_policy'\) FROM provider_attempts`).
			WithArgs("scan-1", "scan-1", "scan-1", "scan-1").
			WillReturnRows(sqlmock.NewRows("id", "kind").AddRow("att-1", "scan_policy").AddRow("att-2", "owner_retry"))
		mock.ExpectQuery(`SELECT u\.coverage_set_id,u\.assessment_id,u\.target_set_id,u\.kind,u\.page_path,u\.region_id,u\.outcome`).
			WithArgs("v1", "freshness:scan-1").
			WillReturnRows(sqlmock.NewRows("cs", "a", "ts", "k", "pp", "rid", "out", "disc", "rsn", "at").
				AddRow("cs-1", "a-1", "ts-1", "page", "index.html", "", "fresh", "", "", "2026-12-08T00:00:00Z"))
		mock.ExpectQuery(`SELECT a\.version_id,u\.coverage_set_id,u\.assessment_id,u\.target_set_id,u\.kind,u\.page_path,u\.region_id,u\.outcome`).
			WithArgs("scan-1", "freshness:scan-1").
			WillReturnRows(sqlmock.NewRows("vid", "cs", "a", "ts", "k", "pp", "rid", "out", "disc", "rsn", "at").
				AddRow("v1", "cs-1", "a-1", "ts-1", "page", "index.html", "", "fresh", "", "", "2026-12-08T00:00:00Z").
				AddRow("v2", "cs-2", "a-2", "ts-1", "version", "", "", "stale", "changed", "", "2026-12-08T00:00:01Z"))
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			attempts, err := tx.MaintenanceAttempts("scan-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(attempts).To(Equal(map[string]string{"att-1": "scan_policy", "att-2": "owner_retry"}))

			units, err := tx.MaintenanceAssessmentUnits("scan-1", "v1")
			Expect(err).NotTo(HaveOccurred())
			Expect(units).To(HaveLen(1))
			Expect(units[0].Outcome).To(Equal("fresh"))

			byVer, err := tx.MaintenanceAssessmentUnitsByVersion("scan-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(byVer).To(HaveLen(2))
			Expect(byVer["v2"][0].Outcome).To(Equal("stale"))
			return nil
		})).To(Succeed())

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})
})
