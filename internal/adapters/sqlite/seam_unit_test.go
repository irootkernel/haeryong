package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

type seamFakeClock struct{ t time.Time }

func (c seamFakeClock) WallNow() time.Time     { return c.t }
func (c seamFakeClock) MonoNow() time.Duration { return 0 }

func newMockStore(opts ...StoreOption) (*Store, *sqlmock.Mock) {
	GinkgoHelper()
	db, mock, err := sqlmock.New()
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = db.Close() })
	profile := service.Profile{LibraryID: "lib-1", ProfileID: "prof-1"}
	return NewFromDB(db, profile, opts...), mock
}

var _ = Describe("sqlite NewFromDB DI seam and driver-fault stubs", Label("unit"), func() {
	It("wires deterministic clock options and fails Health on driver-level quick_check faults", func() {
		fixedClock := seamFakeClock{t: time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)}
		store, mock := newMockStore(WithClock(fixedClock))
		Expect(store.WallNow()).To(Equal(time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)))
		Expect(store.Clock()).To(Equal(fixedClock))

		mock.ExpectQuery("PRAGMA quick_check").WillReturnRows(sqlmock.NewRows("quick_check").AddRow("corrupt"))
		_, err := store.Health(context.Background())
		Expect(err).To(HaveOccurred())
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("propagates BeginTx and Commit driver errors cleanly through Store.Write", func() {
		beginErr := errors.New("driver begin fault")
		commitErr := errors.New("driver commit fault")
		store, mock := newMockStore()

		mock.ExpectBegin().WillReturnError(beginErr)
		Expect(store.Write(context.Background(), func(app.WriteTx) error { return nil })).To(MatchError(beginErr))

		mock.ExpectBegin()
		mock.ExpectCommit().WillReturnError(commitErr)
		Expect(store.Write(context.Background(), func(app.WriteTx) error { return nil })).To(MatchError(commitErr))
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("cancels contextMutex LockContext while gate is held and rejects Job on nil DB", func() {
		var m contextMutex
		Expect(m.LockContext(context.Background())).To(Succeed())
		defer m.Unlock()

		canceled, cancel := context.WithCancel(context.Background())
		cancel()
		Expect(m.LockContext(canceled)).To(MatchError(context.Canceled))

		closed := NewFromDB(nil, service.Profile{})
		_, err := closed.Job(context.Background(), "job-1")
		Expect(err).To(MatchError("store closed"))

		Expect(notFound(sql.ErrNoRows)).To(MatchError(domain.ErrNotFound))
		Expect(notFound(errors.New("other"))).To(MatchError("other"))
	})
})
