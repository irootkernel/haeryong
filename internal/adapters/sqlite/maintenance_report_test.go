package sqlite

import (
	"context"
	"database/sql"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// Synthetic relational query checks, not a schema migration or semantic proof.
// Only the columns used by these read queries are needed for this fixture.
var _ = It("T06REPORT SQL attributes distinct actual attempts through lineage and excludes proven no-dispatch cancellation", Label("persistence"), func() {
	db, e := sql.Open("sqlite", ":memory:")
	Expect(e).NotTo(HaveOccurred())
	DeferCleanup(db.Close)
	for _, q := range []string{
		`CREATE TABLE jobs(job_id TEXT PRIMARY KEY,parent_id TEXT,kind TEXT)`,
		`CREATE TABLE provider_attempts(attempt_id TEXT PRIMARY KEY,job_id TEXT,state TEXT,reason TEXT,may_have_dispatched INTEGER)`,
		`CREATE TABLE provider_orphans(attempt_id TEXT PRIMARY KEY,state TEXT,value TEXT)`,
		`CREATE TABLE provider_linked_retry_authorizations(job_id TEXT,prior_attempt_id TEXT,decision TEXT)`,
		`CREATE TABLE finding_generations(job_id TEXT PRIMARY KEY,scan_job_id TEXT,admission_kind TEXT)`,
		`INSERT INTO jobs VALUES('m','scan','maintenance'),('g','scan','generation'),('e','','generation'),('r','','generation'),('other','scan','question')`,
		`INSERT INTO finding_generations VALUES('g','scan','scan_policy'),('e','scan','owner_selected'),('r','scan','owner_retry')`,
		`INSERT INTO provider_orphans VALUES('g_orphan','outcome_unknown','{"job_id":"g","may_have_dispatched":1}'),('g_unsent','cancelled','{"job_id":"g","may_have_dispatched":0}')`,
		`INSERT INTO provider_attempts VALUES('m1','m','result_saved','',1),('m2','m','outcome_unknown','',1),('g1','g','failed','',1),('e1','e','result_saved','',1),('r1','r','running','',1),('none','r','cancelled','cancel_before_dispatch',0),('unknown','r','cancelled','cancel_before_dispatch',1),('unrelated','other','result_saved','',1)`,
	} {
		_, e = db.Exec(q)
		Expect(e).NotTo(HaveOccurred())
	}
	tx, e := db.BeginTx(context.Background(), nil)
	Expect(e).NotTo(HaveOccurred())
	DeferCleanup(tx.Rollback)
	t := &writeTx{ctx: context.Background(), tx: tx}
	rows, e := t.MaintenanceAttempts("scan")
	Expect(e).NotTo(HaveOccurred())
	Expect(rows).To(HaveLen(7))
	Expect(rows["m1"]).To(Equal("scan_policy"))
	Expect(rows["g1"]).To(Equal("scan_policy"))
	Expect(rows["g_orphan"]).To(Equal("scan_policy"))
	Expect(rows).NotTo(HaveKey("g_unsent"))
	Expect(rows["e1"]).To(Equal("owner_selected"))
	Expect(rows["r1"]).To(Equal("owner_retry"))
	Expect(rows).NotTo(HaveKey("none"))
	Expect(rows).NotTo(HaveKey("unrelated"))
	Expect(rows).To(HaveKey("unknown"))
	empty, e := t.MaintenanceAttempts("other-scan")
	Expect(e).NotTo(HaveOccurred())
	Expect(empty).To(BeEmpty())
})

var _ = It("T06REPORT SQL reads only the exact scan published tuples across same-named regions and targets", Label("persistence"), func() {
	db, e := sql.Open("sqlite", ":memory:")
	Expect(e).NotTo(HaveOccurred())
	DeferCleanup(db.Close)
	for _, q := range []string{
		`CREATE TABLE coverage_sets(coverage_set_id TEXT PRIMARY KEY,origin TEXT)`,
		`CREATE TABLE assessments(assessment_id TEXT PRIMARY KEY,coverage_set_id TEXT,version_id TEXT,created_at TEXT)`,
		`CREATE TABLE assessment_units(coverage_set_id TEXT,assessment_id TEXT,target_set_id TEXT,kind TEXT,page_path TEXT,region_id TEXT,outcome TEXT,discrepancy TEXT,reason TEXT)`,
		`INSERT INTO coverage_sets VALUES('c1','freshness:scan'),('c2','freshness:another')`,
		`INSERT INTO assessments VALUES('a1','c1','v','2026-11-11T00:00:00Z'),('a2','c2','v','2026-11-11T01:00:00Z')`,
		`INSERT INTO assessment_units VALUES('c1','a1','target','region','a.html','same','assessed','changed claim',''),('c1','a1','target','region','b.html','same','partial','','unexamined caller'),('c2','a2','target','region','b.html','same','assessed','','')`,
	} {
		_, e = db.Exec(q)
		Expect(e).NotTo(HaveOccurred())
	}
	tx, e := db.BeginTx(context.Background(), nil)
	Expect(e).NotTo(HaveOccurred())
	DeferCleanup(tx.Rollback)
	t := &writeTx{ctx: context.Background(), tx: tx}
	rows, e := t.MaintenanceAssessmentUnits("scan", "v")
	Expect(e).NotTo(HaveOccurred())
	Expect(rows).To(HaveLen(2))
	Expect(rows[0].PagePath).To(Equal("a.html"))
	Expect(rows[0].Discrepancy).To(Equal("changed claim"))
	Expect(rows[1].PagePath).To(Equal("b.html"))
	Expect(rows[1].Outcome).To(Equal("partial"))
	for _, u := range rows {
		Expect(u.AssessmentID).To(Equal("a1"))
		Expect(u.TargetSetID).To(Equal("target"))
	}
})
