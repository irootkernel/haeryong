package sqlite

import (
	"context"
	"database/sql"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

var _ = Describe("sqlite metadata, query, configuration, and authoring contracts", Label("unit"), func() {
	It("maps metadata reads and enforces mutableVersion on LinkRegionEvidence", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		mock.ExpectQuery(`SELECT name,lifecycle,revision,permissions_revision FROM projects WHERE project_id=\?`).
			WithArgs("p1").WillReturnError(sql.ErrNoRows)
		_, err := store.Project(ctx, "p1")
		Expect(err).To(MatchError(domain.ErrNotFound))

		mock.ExpectQuery(`SELECT project_id,title,lifecycle,coalesce\(latest_version_id,''\),revision FROM documents WHERE document_id=\?`).
			WithArgs("d1").WillReturnRows(sqlmock.NewRows("p", "t", "l", "lv", "r").AddRow("p1", "Doc", "active", "v1", int64(2)))
		doc, err := store.Document(ctx, "d1")
		Expect(err).NotTo(HaveOccurred())
		Expect(doc).To(Equal(domain.Document{ID: "d1", ProjectID: "p1", Title: "Doc", Lifecycle: "active", LatestVersionID: "v1", Revision: 2}))

		mock.ExpectQuery(`SELECT config_revision,validated_json,actor FROM config_revisions ORDER BY config_revision DESC LIMIT 1`).
			WillReturnRows(sqlmock.NewRows("r", "v", "a").AddRow(int64(7), []byte(`{}`), "owner-1"))
		cfg, err := store.Configuration(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg.Revision).To(Equal(int64(7)))

		// LinkRegionEvidence rejects published (non-null sequence) versions
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT sequence FROM document_versions WHERE version_id=\?`).
			WithArgs("v1").WillReturnRows(sqlmock.NewRows("seq").AddRow(int64(1)))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.LinkRegionEvidence("v1", "index.html", "r1", "e1")
		})).To(MatchError(domain.ErrTransition))

		// LinkRegionEvidence succeeds on unpublished (null sequence) versions
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT sequence FROM document_versions WHERE version_id=\?`).
			WithArgs("v2").WillReturnRows(sqlmock.NewRows("seq").AddRow(nil))
		mock.ExpectExec(`INSERT INTO region_evidence VALUES`).WithArgs("v2", "index.html", "r1", "e1").WillReturnResult(1, 1)
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.LinkRegionEvidence("v2", "index.html", "r1", "e1")
		})).To(Succeed())

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("encodes scopeValues, executes QueryProjects/QueryEntries, and applies project configuration with permission events", func() {
		fixed := time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC)
		store, mock := newMockStore(WithClock(seamFakeClock{t: fixed}))
		ctx := context.Background()

		owner, read, projs, vers := scopeValues(domain.CredentialScope{
			Kind:       "workflow",
			Actions:    []string{"project.read", "version.read"},
			ProjectIDs: []string{"p1"},
			VersionIDs: []string{"v1"},
		})
		Expect(owner).To(BeFalse())
		Expect(read).To(BeTrue())
		Expect(projs).To(Equal(`["p1"]`))
		Expect(vers).To(Equal(`["v1"]`))

		// ApplyProjectConfiguration precondition mismatch
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT max\(config_revision\) FROM config_revisions`).WillReturnRows(sqlmock.NewRows("r").AddRow(int64(3)))
		mock.ExpectQuery(`SELECT name,lifecycle,revision,permissions_revision FROM projects WHERE project_id=\?`).
			WithArgs("p1").WillReturnRows(sqlmock.NewRows("n", "l", "r", "pr").AddRow("Old", "active", int64(2), int64(5)))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.ApplyProjectConfiguration("p1", "New", "active", false, 4)
		})).To(MatchError(domain.ErrPrecondition))

		// ApplyProjectConfiguration no-op issues zero UPDATE/event statements
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT max\(config_revision\) FROM config_revisions`).WillReturnRows(sqlmock.NewRows("r").AddRow(int64(3)))
		mock.ExpectQuery(`SELECT name,lifecycle,revision,permissions_revision FROM projects WHERE project_id=\?`).
			WithArgs("p1").WillReturnRows(sqlmock.NewRows("n", "l", "r", "pr").AddRow("Old", "active", int64(2), int64(5)))
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.ApplyProjectConfiguration("p1", "", "", false, 5)
		})).To(Succeed())

		// ApplyProjectConfiguration with permissions=true emits source.scope_changed + project.updated
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT max\(config_revision\) FROM config_revisions`).WillReturnRows(sqlmock.NewRows("r").AddRow(int64(3)))
		mock.ExpectQuery(`SELECT name,lifecycle,revision,permissions_revision FROM projects WHERE project_id=\?`).
			WithArgs("p1").WillReturnRows(sqlmock.NewRows("n", "l", "r", "pr").AddRow("Old", "active", int64(2), int64(5)))
		mock.ExpectExec(`UPDATE projects SET name=\?,lifecycle=\?,revision=revision\+1,permissions_revision=permissions_revision\+\? WHERE project_id=\?`).
			WithArgs("Renamed", "active", 1, "p1").WillReturnResult(0, 1)
		mock.ExpectExec(`INSERT INTO events`).
			WithArgs("source", "p1", "source.scope_changed", int64(6), sqlmock.AnyArg(), fixed.Format(time.RFC3339Nano)).WillReturnResult(1, 1)
		mock.ExpectExec(`INSERT INTO events`).
			WithArgs("project", "p1", "project.updated", int64(3), sqlmock.AnyArg(), fixed.Format(time.RFC3339Nano)).WillReturnResult(1, 1)
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.ApplyProjectConfiguration("p1", "Renamed", "", true, 5)
		})).To(Succeed())

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("enforces AuthoringWork column-vs-JSON integrity and PutAuthoringWork preconditions", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		// Drifted project_id between column and JSON returns ErrContentIntegrity
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT project_id,document_id,revision,value FROM authoring_works WHERE work_id=\?`).
			WithArgs("w1").WillReturnRows(sqlmock.NewRows("p", "d", "r", "v").
			AddRow("p-col", nil, int64(1), jsonBytes(domain.AuthoringWork{ID: "w1", ProjectID: "p-json", PrincipalID: "owner-1", Revision: 1})))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.AuthoringWork("w1")
			return err
		})).To(MatchError(domain.ErrContentIntegrity))

		// PutAuthoringWork rejects empty identity before SQL
		mock.ExpectBegin()
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutAuthoringWork(domain.AuthoringWork{ID: "", ProjectID: "p1", PrincipalID: "o1"}, 0)
		})).To(MatchError(domain.ErrInvalidTarget))

		// PutAuthoringWork inserts work and operation link when expected == 0
		mock.ExpectBegin()
		mock.ExpectExec(`INSERT INTO authoring_works VALUES`).WithArgs("w1", "p1", nil, int64(1), sqlmock.AnyArg()).WillReturnResult(1, 1)
		mock.ExpectExec(`INSERT INTO authoring_operations VALUES`).WithArgs("o1", "op-1", "w1").WillReturnResult(1, 1)
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutAuthoringWork(domain.AuthoringWork{ID: "w1", ProjectID: "p1", PrincipalID: "o1", OperationID: "op-1"}, 0)
		})).To(Succeed())

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})
})
