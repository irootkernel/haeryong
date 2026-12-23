package sqlite

import (
	"context"
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = It("Store.Write commits durable objects, rolls back callback errors, and enforces fault-hook boundaries on real SQLite", Label("integration"), func() {
	ctx := context.Background()
	hash := testSHA("tx-object-1")
	f := newRealSQLiteStore()

	// 1. Committed write persists into content_objects.
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		return tx.PutDurableObject(domain.Object{Hash: hash, Size: 12, State: "ready"})
	})).To(Succeed())
	var size int64
	Expect(f.db.QueryRowContext(ctx, "SELECT byte_size FROM content_objects WHERE content_hash=?", hash).Scan(&size)).To(Succeed())
	Expect(size).To(Equal(int64(12)))

	// 2. Callback error rolls back all writes inside the transaction.
	rollbackHash := testSHA("tx-rollback-obj")
	sentinel := errors.New("tx callback abort")
	err := f.store.Write(ctx, func(tx app.WriteTx) error {
		Expect(tx.PutDurableObject(domain.Object{Hash: rollbackHash, Size: 7, State: "ready"})).To(Succeed())
		return sentinel
	})
	Expect(err).To(MatchError(sentinel))
	var count int
	Expect(f.db.QueryRowContext(ctx, "SELECT count(*) FROM content_objects WHERE content_hash=?", rollbackHash).Scan(&count)).To(Succeed())
	Expect(count).To(Equal(0))

	// 3. BeforeCommit fault hook aborts commit and leaves database unchanged.
	faultErr := errors.New("injected before commit")
	f.store.fault = func(b Boundary) error {
		if b == BeforeCommit {
			return faultErr
		}
		return nil
	}
	err = f.store.Write(ctx, func(tx app.WriteTx) error {
		return tx.PutDurableObject(domain.Object{Hash: rollbackHash, Size: 9, State: "ready"})
	})
	Expect(err).To(MatchError(faultErr))
	Expect(f.db.QueryRowContext(ctx, "SELECT count(*) FROM content_objects WHERE content_hash=?", rollbackHash).Scan(&count)).To(Succeed())
	Expect(count).To(Equal(0))
})
