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

var _ = Describe("sqlite finding decision and overlay link guard contracts", Label("unit"), func() {
	It("maps ManagementEffectByKey not-found and enforces SaveFindingDecision CAS preconditions", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		// ManagementEffectByKey returns (zero, false, nil) on sql.ErrNoRows
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT value FROM \(SELECT value,revision,decision,pinned FROM overlay_relations`).
			WithArgs("sem-1", "sem-1").WillReturnError(sql.ErrNoRows)
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			_, found, err := tx.ManagementEffectByKey("sem-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(found).To(BeFalse())
			return nil
		})).To(Succeed())

		// SaveFindingDecision rejects non-zero expected when absent
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT value FROM management_decisions WHERE decision_key=\?`).
			WithArgs("dec-1").WillReturnError(sql.ErrNoRows)
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SaveFindingDecision(domain.FindingDecision{Key: "dec-1", Revision: 2}, 1)
		})).To(MatchError(domain.ErrPrecondition))

		// SaveFindingDecision rejects mismatched Revision != expected+1
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT value FROM management_decisions WHERE decision_key=\?`).
			WithArgs("dec-1").WillReturnRows(sqlmock.NewRows("v").AddRow(jsonBytes(domain.FindingDecision{Key: "dec-1", Revision: 1})))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SaveFindingDecision(domain.FindingDecision{Key: "dec-1", Revision: 5}, 1)
		})).To(MatchError(domain.ErrPrecondition))

		// SaveFindingDecision succeeds on exact expected revision and writes both current and history tables
		next := domain.FindingDecision{Key: "dec-1", Revision: 2, Action: "reject"}
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT value FROM management_decisions WHERE decision_key=\?`).
			WithArgs("dec-1").WillReturnRows(sqlmock.NewRows("v").AddRow(jsonBytes(domain.FindingDecision{Key: "dec-1", Revision: 1})))
		mock.ExpectExec(`INSERT INTO management_decisions VALUES`).WithArgs("dec-1", int64(2), jsonBytes(next)).WillReturnResult(1, 1)
		mock.ExpectExec(`INSERT INTO management_decision_history VALUES`).WithArgs("dec-1", int64(2), jsonBytes(next)).WillReturnResult(1, 1)
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SaveFindingDecision(next, 1)
		})).To(Succeed())

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("executes SaveManagementLink, FindingOwnerRevisions, TargetOwnerRevision, and purgeFindingDecisions", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		link := domain.FindingEffectLink{FindingID: "f1", EffectID: "e1", EffectRevision: 3, FindingRevision: 2, Active: true}
		mock.ExpectBegin()
		mock.ExpectExec(`UPDATE finding_effects SET effect_revision=\? WHERE finding_id=\? AND effect_id=\?`).
			WithArgs(int64(3), "f1", "e1").WillReturnResult(0, 1)
		mock.ExpectExec(`INSERT INTO management_link_states VALUES`).
			WithArgs("f1", "e1", int64(2), 1).WillReturnResult(1, 1)
		mock.ExpectQuery(`SELECT decision_key,revision FROM management_decisions`).
			WithArgs("v1").WillReturnRows(sqlmock.NewRows("k", "r").AddRow("dec-1", int64(2)).AddRow("dec-2", int64(4)))
		mock.ExpectQuery(`SELECT COALESCE\(sum\(revision\),0\) FROM management_decisions`).
			WithArgs("v1").WillReturnRows(sqlmock.NewRows("s").AddRow(int64(6)))
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.SaveManagementLink(link)).To(Succeed())
			revs, err := tx.FindingOwnerRevisions("v1")
			Expect(err).NotTo(HaveOccurred())
			Expect(revs).To(Equal(map[string]int64{"dec-1": 2, "dec-2": 4}))
			sum, err := tx.TargetOwnerRevision("v1")
			Expect(err).NotTo(HaveOccurred())
			Expect(sum).To(Equal(int64(6)))
			return nil
		})).To(Succeed())

		// purgeFindingDecisions clears bases, decision history, decisions, and link states in order
		mock.ExpectBegin()
		mock.ExpectExec(`DELETE FROM finding_decision_bases`).WithArgs("doc-1", "doc-1").WillReturnResult(0, 1)
		mock.ExpectExec(`DELETE FROM management_decision_history`).WithArgs("doc-1").WillReturnResult(0, 2)
		mock.ExpectExec(`DELETE FROM management_decisions`).WithArgs("doc-1").WillReturnResult(0, 1)
		mock.ExpectExec(`DELETE FROM management_link_states`).WithArgs("doc-1", "doc-1", "doc-1").WillReturnResult(0, 1)
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.(*writeTx).purgeFindingDecisions("doc-1")
		})).To(Succeed())

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})
})
