package sqlmock_test

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

type ptrValuer struct {
	s string
}

func (p *ptrValuer) Value() (driver.Value, error) {
	return p.s, nil
}

var _ = Describe("sqlmock", Label("unit"), func() {
	It("handles ordered BeginTx, ExecContext, QueryContext, and Commit with argument matching", func() {
		db, mock, err := sqlmock.New()
		Expect(err).NotTo(HaveOccurred())
		defer db.Close()

		now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
		mock.ExpectBegin()
		mock.ExpectExec(`INSERT INTO items`).
			WithArgs("doc-1", 42, []byte("abc"), now, sqlmock.AnyArg()).
			WillReturnResult(7, 1)
		mock.ExpectQuery(`SELECT id, count FROM items WHERE id = \?`).
			WithArgs("doc-1").
			WillReturnRows(sqlmock.NewRows("id", "count").AddRow("doc-1", 42))
		mock.ExpectCommit()

		ctx := context.Background()
		tx, err := db.BeginTx(ctx, nil)
		Expect(err).NotTo(HaveOccurred())

		res, err := tx.ExecContext(ctx, "INSERT INTO items(id, count, payload, ts, note) VALUES(?,?,?,?,?)", "doc-1", 42, []byte("abc"), now, "ignored")
		Expect(err).NotTo(HaveOccurred())
		lastID, err := res.LastInsertId()
		Expect(err).NotTo(HaveOccurred())
		Expect(lastID).To(Equal(int64(7)))
		affected, err := res.RowsAffected()
		Expect(err).NotTo(HaveOccurred())
		Expect(affected).To(Equal(int64(1)))

		var id string
		var count int
		Expect(tx.QueryRowContext(ctx, "SELECT id, count FROM items WHERE id = ?", "doc-1").Scan(&id, &count)).To(Succeed())
		Expect(id).To(Equal("doc-1"))
		Expect(count).To(Equal(42))

		Expect(tx.Commit()).To(Succeed())
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("supports Rollback, PrepareContext with child expectations, and error injection", func() {
		db, mock, err := sqlmock.New()
		Expect(err).NotTo(HaveOccurred())
		defer db.Close()

		boom := errors.New("injected failure")
		mock.ExpectBegin()
		prep := mock.ExpectPrepare(`UPDATE docs SET title = \? WHERE id = \?`).WillBeClosed()
		prep.ExpectExec().WithArgs("new-title", "d1").WillReturnError(boom)
		mock.ExpectRollback()

		ctx := context.Background()
		tx, err := db.BeginTx(ctx, nil)
		Expect(err).NotTo(HaveOccurred())

		stmt, err := tx.PrepareContext(ctx, "UPDATE docs SET title = ? WHERE id = ?")
		Expect(err).NotTo(HaveOccurred())
		_, err = stmt.ExecContext(ctx, "new-title", "d1")
		Expect(err).To(MatchError(boom))
		Expect(stmt.Close()).To(Succeed())
		Expect(tx.Rollback()).To(Succeed())
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("supports row errors, close errors, and unmet expectation reporting", func() {
		db, mock, err := sqlmock.New()
		Expect(err).NotTo(HaveOccurred())
		defer db.Close()

		rowErr := errors.New("corrupt row")
		closeErr := errors.New("close failed")
		mock.ExpectQuery("SELECT v FROM t").
			WillReturnRows(sqlmock.NewRows("v").AddRow("ok").AddRow("bad").RowError(1, rowErr))
		mock.ExpectQuery("SELECT v FROM t2").
			WillReturnRows(sqlmock.NewRows("v").AddRow("early").CloseError(closeErr))
		mock.ExpectExec("DELETE FROM t").WillReturnResult(0, 0)

		rows, err := db.QueryContext(context.Background(), "SELECT v FROM t")
		Expect(err).NotTo(HaveOccurred())
		Expect(rows.Next()).To(BeTrue())
		var v string
		Expect(rows.Scan(&v)).To(Succeed())
		Expect(v).To(Equal("ok"))
		Expect(rows.Next()).To(BeFalse())
		Expect(rows.Err()).To(MatchError(rowErr))
		Expect(rows.Close()).To(Succeed())

		rows2, err := db.QueryContext(context.Background(), "SELECT v FROM t2")
		Expect(err).NotTo(HaveOccurred())
		Expect(rows2.Next()).To(BeTrue())
		Expect(rows2.Close()).To(MatchError(closeErr))

		Expect(mock.ExpectationsWereMet()).To(MatchError(ContainSubstring("DELETE FROM t")))
	})

	It("supports unordered matching and concurrent access under -race", func() {
		db, mock, err := sqlmock.New()
		Expect(err).NotTo(HaveOccurred())
		defer db.Close()

		mock.MatchExpectationsInOrder(false)
		for i := 0; i < 8; i++ {
			mock.ExpectQuery(`SELECT \?`).WithArgs(i).WillReturnRows(sqlmock.NewRows("n").AddRow(i))
		}

		var wg sync.WaitGroup
		for i := 7; i >= 0; i-- {
			wg.Add(1)
			go func(val int) {
				defer GinkgoRecover()
				defer wg.Done()
				var got int
				Expect(db.QueryRowContext(context.Background(), "SELECT ?", val).Scan(&got)).To(Succeed())
				Expect(got).To(Equal(val))
			}(i)
		}
		wg.Wait()
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("handles nil and non-nil *int64/*string pointers, json.RawMessage, and typed-nil driver.Valuer via DefaultParameterConverter", func() {
		db, mock, err := sqlmock.New()
		Expect(err).NotTo(HaveOccurred())
		defer db.Close()

		num := int64(99)
		str := "pinned"
		var nilNum *int64
		var nilStr *string
		var nilValuer *ptrValuer
		nonNilValuer := &ptrValuer{s: "valued"}

		mock.ExpectExec(`INSERT INTO ptrs`).
			WithArgs(&num, nilNum, &str, nilStr, nonNilValuer, nilValuer, json.RawMessage(`{"k":1}`)).
			WillReturnResult(1, 1)

		_, err = db.ExecContext(context.Background(),
			"INSERT INTO ptrs VALUES(?,?,?,?,?,?,?)",
			&num, nilNum, &str, nilStr, nonNilValuer, nilValuer, json.RawMessage(`{"k":1}`),
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})
})
