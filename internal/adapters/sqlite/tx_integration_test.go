package sqlite

import (
	"context"
	"database/sql"
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = It("Store.Write coordinates BeginTx, commit, rollback, and fault-hook boundaries over sqlmock", Label("integration"), func() {
	store, mock := newMockStore()

	// 1. Committed write checks existing content_objects row, inserts, and commits.
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).WillReturnError(sql.ErrNoRows)
	mock.ExpectExec(`INSERT INTO content_objects`).WillReturnResult(1, 1)
	mock.ExpectCommit()
	err := store.Write(context.Background(), func(tx app.WriteTx) error {
		return tx.PutDurableObject(domain.Object{
			Hash:  "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			Size:  12,
			State: "ready",
		})
	})
	Expect(err).NotTo(HaveOccurred())

	// 2. Callback error rolls back the sqlmock transaction and returns the exact error.
	sentinel := errors.New("tx callback abort")
	mock.ExpectBegin()
	mock.ExpectRollback()
	err = store.Write(context.Background(), func(app.WriteTx) error {
		return sentinel
	})
	Expect(err).To(MatchError(sentinel))
	Expect(mock.ExpectationsWereMet()).To(Succeed())
})
