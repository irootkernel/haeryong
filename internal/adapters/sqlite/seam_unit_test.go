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

var _ = Describe("sqlite NewFromDB DI seam and Store boundaries", Label("unit"), func() {
	It("runs Health and Write against sqlmock without opening a real database or disk files", func() {
		fixedClock := seamFakeClock{t: time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)}
		store, mock := newMockStore(WithClock(fixedClock))
		Expect(store.WallNow()).To(Equal(time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)))
		Expect(store.Clock()).To(Equal(fixedClock))

		mock.ExpectQuery("PRAGMA quick_check").WillReturnRows(sqlmock.NewRows("quick_check").AddRow("ok"))
		mock.ExpectQuery("SELECT library_id,profile_id,schema_revision").WillReturnRows(
			sqlmock.NewRows("library_id", "profile_id", "schema_revision", "runtime_generation", "stream_epoch", "auth_epoch", "unfiled_project_id").
				AddRow("lib-1", "prof-1", SchemaRevision, "rt-1", "se-1", "ae-1", "unfiled-1"),
		)
		mock.ExpectQuery(`SELECT sqlite_version\(\)`).WillReturnRows(sqlmock.NewRows("v").AddRow("mock-3"))
		mock.ExpectQuery("PRAGMA journal_mode").WillReturnRows(sqlmock.NewRows("m").AddRow("wal"))
		mock.ExpectQuery("PRAGMA synchronous").WillReturnRows(sqlmock.NewRows("s").AddRow("2"))
		mock.ExpectQuery("PRAGMA foreign_keys").WillReturnRows(sqlmock.NewRows("fk").AddRow(1))
		mock.ExpectQuery("PRAGMA busy_timeout").WillReturnRows(sqlmock.NewRows("bt").AddRow(5000))
		mock.ExpectQuery("PRAGMA foreign_key_check").WillReturnRows(sqlmock.NewRows("table", "rowid", "parent", "fkid"))

		health, err := store.Health(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(health.Library.ID).To(Equal("lib-1"))
		Expect(health.Engine).To(Equal("mock-3"))
		Expect(health.Journal).To(Equal("wal"))
		Expect(health.Synchronous).To(Equal(2))
		Expect(health.ForeignKeys).To(Equal(1))
		Expect(health.BusyTimeout).To(Equal(5000))

		mock.ExpectBegin()
		mock.ExpectCommit()
		Expect(store.Write(context.Background(), func(app.WriteTx) error { return nil })).To(Succeed())
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("rejects Health when quick_check fails or foreign_key_check reports violations", func() {
		store, mock := newMockStore()
		mock.ExpectQuery("PRAGMA quick_check").WillReturnRows(sqlmock.NewRows("quick_check").AddRow("corrupt"))
		_, err := store.Health(context.Background())
		Expect(err).To(HaveOccurred())
		Expect(mock.ExpectationsWereMet()).To(Succeed())

		mock.ExpectQuery("PRAGMA quick_check").WillReturnRows(sqlmock.NewRows("quick_check").AddRow("ok"))
		mock.ExpectQuery("SELECT library_id,profile_id,schema_revision").WillReturnRows(
			sqlmock.NewRows("library_id", "profile_id", "schema_revision", "runtime_generation", "stream_epoch", "auth_epoch", "unfiled_project_id").
				AddRow("lib-1", "prof-1", SchemaRevision, "rt-1", "se-1", "ae-1", "unfiled-1"),
		)
		mock.ExpectQuery(`SELECT sqlite_version\(\)`).WillReturnRows(sqlmock.NewRows("v").AddRow("mock-3"))
		mock.ExpectQuery("PRAGMA journal_mode").WillReturnRows(sqlmock.NewRows("m").AddRow("wal"))
		mock.ExpectQuery("PRAGMA synchronous").WillReturnRows(sqlmock.NewRows("s").AddRow("2"))
		mock.ExpectQuery("PRAGMA foreign_keys").WillReturnRows(sqlmock.NewRows("fk").AddRow(1))
		mock.ExpectQuery("PRAGMA busy_timeout").WillReturnRows(sqlmock.NewRows("bt").AddRow(5000))
		mock.ExpectQuery("PRAGMA foreign_key_check").WillReturnRows(
			sqlmock.NewRows("table", "rowid", "parent", "fkid").AddRow("documents", 1, "projects", 0),
		)
		_, err = store.Health(context.Background())
		Expect(err).To(HaveOccurred())
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("rolls back transactions on callback errors and BeforeCommit faults", func() {
		injected := errors.New("injected commit fault")
		store, mock := newMockStore(WithFault(func(b Boundary) error {
			if b == BeforeCommit {
				return injected
			}
			return nil
		}))

		cbErr := errors.New("callback failed")
		mock.ExpectBegin()
		mock.ExpectRollback()
		Expect(store.Write(context.Background(), func(app.WriteTx) error { return cbErr })).To(MatchError(cbErr))

		mock.ExpectBegin()
		mock.ExpectRollback()
		Expect(store.Write(context.Background(), func(app.WriteTx) error { return nil })).To(MatchError(injected))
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
