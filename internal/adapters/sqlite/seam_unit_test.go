package sqlite

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

type seamFakeClock struct{ t time.Time }

func (c seamFakeClock) WallNow() time.Time     { return c.t }
func (c seamFakeClock) MonoNow() time.Duration { return 0 }

var _ = Describe("sqlite NewFromDB DI seam", Label("unit"), func() {
	It("runs Health and Write against sqlmock without opening modernc.org/sqlite or disk files", func() {
		db, mock, err := sqlmock.New()
		Expect(err).NotTo(HaveOccurred())
		defer db.Close()

		profile := service.Profile{LibraryID: "lib-1", ProfileID: "prof-1"}
		fixedClock := seamFakeClock{t: time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)}
		store := NewFromDB(db, profile, WithClock(fixedClock))
		Expect(store.WallNow()).To(Equal(time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)))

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

		mock.ExpectBegin()
		mock.ExpectCommit()
		Expect(store.Write(context.Background(), func(app.WriteTx) error { return nil })).To(Succeed())
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})
})
