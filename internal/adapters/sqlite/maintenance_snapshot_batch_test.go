package sqlite

import (
	"context"
	"database/sql"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = It("T06REPORT SQL batches only the captured scan contributions without duplicating members or collapsing target page region provenance", Label("persistence"), func() {
	db, err := sql.Open("sqlite", ":memory:")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(db.Close)
	for _, query := range []string{
		`CREATE TABLE scan_captured_versions(job_id TEXT,version_id TEXT)`,
		`CREATE TABLE coverage_sets(coverage_set_id TEXT PRIMARY KEY,origin TEXT)`,
		`CREATE TABLE assessments(assessment_id TEXT PRIMARY KEY,coverage_set_id TEXT,version_id TEXT,created_at TEXT)`,
		`CREATE TABLE assessment_units(coverage_set_id TEXT,assessment_id TEXT,target_set_id TEXT,kind TEXT,page_path TEXT,region_id TEXT,outcome TEXT,discrepancy TEXT,reason TEXT)`,
		`INSERT INTO scan_captured_versions VALUES('scan','v'),('scan','v'),('other','foreign')`,
		`INSERT INTO coverage_sets VALUES('c1','freshness:scan'),('c2','freshness:another'),('c3','freshness:scan'),('c4','freshness:scan')`,
		`INSERT INTO assessments VALUES('a1','c1','v','2026-11-11T00:00:00Z'),('a2','c2','v','2026-11-11T01:00:00Z'),('a3','c3','foreign','2026-11-11T01:00:00Z'),('a4','c4','v','2026-11-11T02:00:00Z')`,
		`INSERT INTO assessment_units VALUES('c1','a1','target','region','a.html','same','assessed','changed',''),('c1','a1','target','region','b.html','same','partial','','unexamined'),('c2','a2','target','region','a.html','same','assessed','other run',''),('c3','a3','target','region','a.html','same','assessed','not captured',''),('c4','a4','other-target','region','a.html','same','assessed','other target','')`,
	} {
		_, err = db.Exec(query)
		Expect(err).NotTo(HaveOccurred())
	}
	tx, err := db.BeginTx(context.Background(), nil)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(tx.Rollback)
	t := &writeTx{ctx: context.Background(), tx: tx}
	batch, err := t.MaintenanceAssessmentUnitsByVersion("scan")
	Expect(err).NotTo(HaveOccurred())
	Expect(batch).To(HaveLen(1))
	Expect(batch["v"]).To(HaveLen(3))
	exact, err := t.MaintenanceAssessmentUnits("scan", "v")
	Expect(err).NotTo(HaveOccurred())
	Expect(batch["v"]).To(Equal(exact))
	Expect(batch["v"][0].PagePath).To(Equal("a.html"))
	Expect(batch["v"][1].PagePath).To(Equal("b.html"))
	Expect(batch["v"][2].TargetSetID).To(Equal("other-target"))
	empty, err := t.MaintenanceAssessmentUnitsByVersion("unrelated")
	Expect(err).NotTo(HaveOccurred())
	Expect(empty).To(BeEmpty())
})
