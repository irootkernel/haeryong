package sqlite

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite metadata, query, configuration, and authoring behavior", Label("integration"), func() {
	It("reads projects, documents, configuration, and enforces mutableVersion on LinkRegionEvidence", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()

		_, err := f.store.Project(ctx, "missing-p")
		Expect(err).To(MatchError(domain.ErrNotFound))

		f.seedObject(testSHA("mq-obj"), 1)
		f.seedContentSet("cs-mq", testSHA("mq-cs"), 1)
		f.seedDocument("d1", f.lib.UnfiledProjectID, "Doc")
		f.seedVersion("v1", "d1", "cs-mq", 1)
		f.seedVersion("v2", "d1", "cs-mq", nil)
		f.exec("UPDATE documents SET latest_version_id='v1',revision=2 WHERE document_id='d1'")
		f.exec("INSERT INTO version_pages(version_id,page_path,metadata) VALUES('v2','index.html','{}')")
		f.exec("INSERT INTO regions(version_id,page_path,region_id,metadata) VALUES('v2','index.html','r1','{}')")
		f.exec("INSERT INTO version_sources(version_id,source_id,metadata) VALUES('v2','s1','{}')")
		f.exec("INSERT INTO evidence(version_id,evidence_id,source_id,metadata) VALUES('v2','e1','s1','{}')")

		doc, err := f.store.Document(ctx, "d1")
		Expect(err).NotTo(HaveOccurred())
		Expect(doc).To(Equal(domain.Document{ID: "d1", ProjectID: f.lib.UnfiledProjectID, Title: "Doc", Lifecycle: "active", LatestVersionID: "v1", Revision: 2}))

		cfg, err := f.store.Configuration(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg.Revision).To(Equal(int64(1)))

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.LinkRegionEvidence("v1", "index.html", "r1", "e1")
		})).To(MatchError(domain.ErrTransition))

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.LinkRegionEvidence("v2", "index.html", "r1", "e1")
		})).To(Succeed())
	})

	It("applies project configuration with preconditions, no-op handling, and permission events", func() {
		fixed := time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC)
		f := newRealSQLiteStore(WithClock(seamFakeClock{t: fixed}))
		ctx := context.Background()
		p1 := f.lib.UnfiledProjectID

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.ApplyProjectConfiguration(p1, "New", "active", false, 99)
		})).To(MatchError(domain.ErrPrecondition))

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.ApplyProjectConfiguration(p1, "", "", false, 1)
		})).To(Succeed())

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.ApplyProjectConfiguration(p1, "Renamed", "", true, 1)
		})).To(Succeed())

		proj, err := f.store.Project(ctx, p1)
		Expect(err).NotTo(HaveOccurred())
		Expect(proj.Name).To(Equal("Renamed"))
		Expect(proj.PermissionsRevision).To(Equal(int64(2)))

		var evCount int
		Expect(f.db.QueryRowContext(ctx, "SELECT count(*) FROM events WHERE resource_id=? AND kind IN ('source.scope_changed','project.updated')", p1).Scan(&evCount)).To(Succeed())
		Expect(evCount).To(Equal(2))
	})

	It("enforces AuthoringWork column-vs-JSON integrity and PutAuthoringWork preconditions", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		p1 := f.lib.UnfiledProjectID

		// Insert drifted column vs JSON project_id.
		f.seedProject("p-col", "Column Project")
		f.exec("INSERT INTO authoring_works(work_id,project_id,document_id,revision,value) VALUES('w-drift','p-col',NULL,1,?)", jsonBytes(domain.AuthoringWork{ID: "w-drift", ProjectID: "p-json", PrincipalID: f.ownerID, Revision: 1}))
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.AuthoringWork("w-drift")
			return err
		})).To(MatchError(domain.ErrContentIntegrity))

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutAuthoringWork(domain.AuthoringWork{ID: "", ProjectID: p1, PrincipalID: f.ownerID}, 0)
		})).To(MatchError(domain.ErrInvalidTarget))

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutAuthoringWork(domain.AuthoringWork{ID: "w1", ProjectID: p1, PrincipalID: f.ownerID, OperationID: "op-1"}, 0)
		})).To(Succeed())

		var linked string
		Expect(f.db.QueryRowContext(ctx, "SELECT work_id FROM authoring_operations WHERE principal_id=? AND operation_id='op-1'", f.ownerID).Scan(&linked)).To(Succeed())
		Expect(linked).To(Equal("w1"))
	})
})
