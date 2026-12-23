package sqlite

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite finding decision and overlay link guard behavior", Label("integration"), func() {
	It("maps ManagementEffectByKey not-found and enforces SaveFindingDecision CAS preconditions with history", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			_, found, err := tx.ManagementEffectByKey("sem-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(found).To(BeFalse())
			return nil
		})).To(Succeed())

		// Non-zero expected when absent fails with ErrPrecondition.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SaveFindingDecision(domain.FindingDecision{Key: "dec-1", VersionIDs: []string{"v1"}, Revision: 2}, 1)
		})).To(MatchError(domain.ErrPrecondition))

		// Initial insert succeeds and writes both management_decisions and management_decision_history.
		first := domain.FindingDecision{Key: "dec-1", VersionIDs: []string{"v1"}, Revision: 1, Action: "accept"}
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SaveFindingDecision(first, 0)
		})).To(Succeed())

		// Mismatched revision != expected+1 fails.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SaveFindingDecision(domain.FindingDecision{Key: "dec-1", VersionIDs: []string{"v1"}, Revision: 5}, 1)
		})).To(MatchError(domain.ErrPrecondition))

		// Exact expected revision advances cleanly and retains both history rows.
		next := domain.FindingDecision{Key: "dec-1", VersionIDs: []string{"v1"}, Revision: 2, Action: "reject"}
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SaveFindingDecision(next, 1)
		})).To(Succeed())

		var histCount int
		Expect(f.db.QueryRowContext(ctx, "SELECT count(*) FROM management_decision_history WHERE decision_key='dec-1'").Scan(&histCount)).To(Succeed())
		Expect(histCount).To(Equal(2))
	})

	It("executes SaveManagementLink, FindingOwnerRevisions, TargetOwnerRevision, and purgeFindingDecisions against real tables", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		f.seedObject(testSHA("fd-obj"), 1)
		f.seedContentSet("cs-fd", testSHA("fd-cs"), 1)
		f.seedDocument("doc-1", f.lib.UnfiledProjectID, "Doc 1")
		f.seedVersion("v1", "doc-1", "cs-fd", 1)
		f.exec("INSERT INTO purged_versions(version_id,document_id,deleted_at) VALUES('v1','doc-1','2026-12-08T00:00:00Z')")

		d1 := domain.FindingDecision{Key: "dec-1", VersionIDs: []string{"v1"}, Revision: 1, Action: "accept"}
		d2 := domain.FindingDecision{Key: "dec-2", VersionIDs: []string{"v1"}, Revision: 1, Action: "reject"}
		d1v2 := domain.FindingDecision{Key: "dec-1", VersionIDs: []string{"v1"}, Revision: 2, Action: "reject"}
		f.seedJob("job-fd", "scan", "completed")
		f.seedFinding("f1", "job-fd", f.lib.UnfiledProjectID, "doc-1", "v1")
		f.exec("INSERT INTO finding_effects(finding_id,effect_id,kind,effect_revision) VALUES('f1','e1','topic',1)")
		f.exec("INSERT INTO finding_decision_bases(finding_id,value) VALUES('f1',?)", jsonBytes(domain.FindingDecisionBasis{FindingID: "f1", Key: "dec-1", Material: "m1"}))

		link := domain.FindingEffectLink{FindingID: "f1", EffectID: "e1", EffectRevision: 3, FindingRevision: 2, Active: true}
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.SaveFindingDecision(d1, 0)).To(Succeed())
			Expect(tx.SaveFindingDecision(d2, 0)).To(Succeed())
			Expect(tx.SaveFindingDecision(d1v2, 1)).To(Succeed())
			Expect(tx.SaveManagementLink(link)).To(Succeed())

			revs, err := tx.FindingOwnerRevisions("v1")
			Expect(err).NotTo(HaveOccurred())
			Expect(revs).To(Equal(map[string]int64{"dec-1": 2, "dec-2": 1}))

			sum, err := tx.TargetOwnerRevision("v1")
			Expect(err).NotTo(HaveOccurred())
			Expect(sum).To(Equal(int64(3)))
			return nil
		})).To(Succeed())

		// Verify real row mutations in finding_effects and management_link_states.
		var effectRev, linkFindingRev int64
		var linkActive int
		Expect(f.db.QueryRowContext(ctx, "SELECT effect_revision FROM finding_effects WHERE finding_id='f1' AND effect_id='e1'").Scan(&effectRev)).To(Succeed())
		Expect(effectRev).To(Equal(int64(3)))
		Expect(f.db.QueryRowContext(ctx, "SELECT finding_revision,active FROM management_link_states WHERE finding_id='f1' AND effect_id='e1'").Scan(&linkFindingRev, &linkActive)).To(Succeed())
		Expect(linkFindingRev).To(Equal(int64(2)))
		Expect(linkActive).To(Equal(1))

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.(*writeTx).purgeFindingDecisions("doc-1")
		})).To(Succeed())

		var remaining int
		Expect(f.db.QueryRowContext(ctx, "SELECT count(*) FROM management_decisions WHERE decision_key IN ('dec-1','dec-2')").Scan(&remaining)).To(Succeed())
		Expect(remaining).To(Equal(0))
		Expect(f.db.QueryRowContext(ctx, "SELECT count(*) FROM management_decision_history WHERE decision_key IN ('dec-1','dec-2')").Scan(&remaining)).To(Succeed())
		Expect(remaining).To(Equal(0))
		Expect(f.db.QueryRowContext(ctx, "SELECT count(*) FROM finding_decision_bases WHERE finding_id='f1'").Scan(&remaining)).To(Succeed())
		Expect(remaining).To(Equal(0))
		Expect(f.db.QueryRowContext(ctx, "SELECT count(*) FROM management_link_states WHERE finding_id='f1'").Scan(&remaining)).To(Succeed())
		Expect(remaining).To(Equal(0))
	})
})
