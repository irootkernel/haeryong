package scan

import (
	"encoding/json"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = It("T06REPORT batches measured progress without reopening an empty 321-member roster and preserves exact Reviewed terminal/current provenance", Label("unit"), func() {
	_, tx, _ := newReportTest()
	tx.job.State = "running"
	for i := 1; i <= 321; i++ {
		v := fmt.Sprintf("v%03d", i)
		if i == 321 {
			v = "v"
		}
		tx.cvs = append(tx.cvs, domain.ScanCapturedVersion{VersionOrdinal: i, ProjectID: "p", DocumentID: "d-" + v, VersionID: v})
	}
	run := tx.run
	at := "2026-11-11T01:00:00Z"
	Expect(app.CaptureMaintenanceSnapshot(tx, &run, 1, at, false)).To(Succeed())
	Expect(run.Report.SnapshotBasis.Kind).To(Equal("progress"))
	Expect(run.Report.SnapshotBasis.RunRevision).To(Equal(int64(1)))
	Expect(run.Report.Captured.Versions).To(Equal(321))
	Expect(tx.batchReads).To(Equal(1))
	Expect(tx.memberReads).To(BeZero())
	Expect(tx.unitReads).To(BeZero())
	tx.contributions = []domain.AssessmentUnit{
		{AssessmentID: "exact-assessment", TargetSetID: "target", Kind: "region", PagePath: "a.html", RegionID: "same", Discrepancy: "changed"},
		{AssessmentID: "exact-assessment", TargetSetID: "target", Kind: "region", PagePath: "b.html", RegionID: "same", Discrepancy: "also changed"},
	}
	tx.reviews["v"] = domain.Review{State: "reviewed", Revision: 7, ReviewedAt: &at}
	tx.attempts["actual"] = "scan_policy"
	nextAt := "2026-11-11T01:01:00Z"
	Expect(app.CaptureMaintenanceSnapshot(tx, &run, 2, nextAt, false)).To(Succeed())
	Expect(run.Report.SnapshotBasis.Kind).To(Equal("progress"))
	Expect(run.Report.SnapshotBasis.AsOf).To(Equal(&nextAt))
	Expect(run.Report.SnapshotBasis.RunRevision).To(Equal(int64(2)))
	Expect(run.Report.AffectedReviewedVersions).To(Equal(1))
	Expect(run.Report.ProviderAttempts).To(Equal(1))
	Expect(run.Report.SnapshotBasis.MetricKnown["usage"]).To(BeFalse())
	Expect(tx.memberReads).To(Equal(3)) // all 321 members, including the final ordinal
	Expect(tx.unitReads).To(BeZero())
	actor := domain.Session{PrincipalID: "owner", Scope: domain.CredentialScope{Kind: "owner"}}
	counts, impacts, err := app.MaintenanceCurrent(tx, actor, run, nextAt)
	Expect(err).NotTo(HaveOccurred())
	Expect(counts.AffectedReviewedVersions).To(Equal(1))
	Expect(counts.Usage).To(MatchJSON("null"))
	Expect(impacts["v"]).To(HaveLen(1)) // exact assessment provenance deduplicates
	Expect(*impacts["v"][0].AssessmentID).To(Equal("exact-assessment"))
	Expect(impacts["v"][0].ReviewRevision).To(Equal(int64(7)))
	tx.hidden["v"] = true
	counts, impacts, err = app.MaintenanceCurrent(tx, actor, run, nextAt)
	Expect(err).NotTo(HaveOccurred())
	Expect(counts.AffectedReviewedVersions).To(BeZero())
	Expect(impacts).To(BeEmpty())
	tx.hidden["v"] = false
	Expect(app.CaptureMaintenanceSnapshot(tx, &run, 3, nextAt, true)).To(Succeed())
	Expect(run.Report.SnapshotBasis.Kind).To(Equal("terminal"))
	frozen := append([]byte(nil), tx.job.Result...)
	tx.reviews["v"] = domain.Review{State: "unreviewed", Revision: 8}
	tx.attempts["later"] = "owner_retry"
	counts, impacts, err = app.MaintenanceCurrent(tx, actor, run, nextAt)
	Expect(err).NotTo(HaveOccurred())
	Expect(counts.AffectedReviewedVersions).To(BeZero())
	Expect(counts.ProviderAttempts).To(Equal(2))
	Expect(impacts).To(BeEmpty())
	Expect(app.CaptureMaintenanceSnapshot(tx, &run, 4, "not-an-observation", true)).To(Succeed())
	Expect(tx.job.Result).To(Equal(json.RawMessage(frozen)))
	Expect(run.Report.ProviderAttempts).To(Equal(1))
	Expect(run.Report.AffectedReviewedVersions).To(Equal(1))
	Expect(tx.reviews).To(HaveLen(1)) // no Review transfer or rewrite
})
