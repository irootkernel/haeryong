package sqlite

import (
	"errors"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"os"
	"path/filepath"
)

var _ = It("T011M01 schema25 upgrade and interrupted migration retain historical unclassified versions and exact manifest bytes", Label("persistence"), func() {
	_, writer := profile(GinkgoT())
	manifest, hash := referenceSchema8(writer)
	db := readDB(GinkgoT(), writer.Profile)
	for n := 8; n < 25; n++ {
		_, err := db.Exec(migrations[n])
		Expect(err).NotTo(HaveOccurred())
		_, err = db.Exec(`INSERT INTO schema_migrations VALUES(?,?,?)`, n+1, digest([]byte(migrations[n])), nowStamp())
		Expect(err).NotTo(HaveOccurred())
	}
	_, err := db.Exec(`UPDATE libraries SET schema_revision=25;PRAGMA user_version=25`)
	Expect(err).NotTo(HaveOccurred())
	Expect(db.Close()).To(Succeed())
	injected := errors.New("purpose migration interruption")
	broken := New(func(b Boundary) error {
		if b == BeforeMigrationCommit {
			return injected
		}
		return nil
	})
	_, _, err = broken.Prepare(ctx, writer.Profile)
	Expect(err).To(MatchError(injected))
	db = readDB(GinkgoT(), writer.Profile)
	var revision, columns int
	Expect(db.QueryRow(`PRAGMA user_version`).Scan(&revision)).To(Succeed())
	Expect(revision).To(Equal(25))
	Expect(db.QueryRow(`SELECT count(*) FROM pragma_table_info('document_versions') WHERE name='document_purpose'`).Scan(&columns)).To(Succeed())
	Expect(columns).To(BeZero())
	Expect(db.Close()).To(Succeed())
	store := openStore(GinkgoT(), writer, nil)
	v, err := store.Version(ctx, refSource)
	Expect(err).NotTo(HaveOccurred())
	Expect(v.DocumentPurpose).To(BeEmpty())
	Expect(v.ProjectNameSnapshot).To(BeEmpty())
	Expect(v.ManifestSHA).To(Equal(hash))
	Expect(v.Metadata).To(Equal(manifest))
	var nulls int
	Expect(store.db.QueryRow(`SELECT count(*) FROM document_versions WHERE document_purpose IS NULL AND project_name_snapshot IS NULL`).Scan(&nulls)).To(Succeed())
	Expect(nulls).To(Equal(1))
	snapshots, err := filepath.Glob(filepath.Join(writer.Profile.DataDir, "storage", "pre-migration-*.sqlite"))
	Expect(err).NotTo(HaveOccurred())
	retained := false
	for _, snapshot := range snapshots {
		raw, err := os.ReadFile(filepath.Join(snapshot+".objects", hash))
		if err == nil {
			Expect(raw).To(Equal(manifest))
			retained = true
		}
	}
	Expect(retained).To(BeTrue())
	Expect(store.Close()).To(Succeed())
	store = openStore(GinkgoT(), writer, nil)
	after, err := store.Version(ctx, refSource)
	Expect(err).NotTo(HaveOccurred())
	Expect(after).To(Equal(v))
})

var _ = It("T011M02 startup refuses a missing project-name snapshot column and SQL rejects a malformed persisted classification", Label("persistence"), func() {
	_, writer := profile(GinkgoT())
	store := openStore(GinkgoT(), writer, nil)
	_, err := store.db.Exec(`INSERT INTO document_versions(version_id,document_id,content_set_id,title_snapshot,viewer_profile,source_basis,document_purpose) VALUES('bad','missing','missing','','html_js_v1','unverified','made_up')`)
	Expect(err).To(MatchError(ContainSubstring("CHECK constraint failed")))
	Expect(store.validateDocumentPurposeDeclarations(ctx)).To(Succeed())
	_, err = store.db.Exec(`ALTER TABLE document_versions DROP COLUMN project_name_snapshot`)
	Expect(err).NotTo(HaveOccurred())
	Expect(store.validateTables(ctx, SchemaRevision)).To(MatchError("missing document purpose schema declaration"))
	Expect(store.Close()).To(Succeed())
	_, _, err = New(nil).Prepare(ctx, writer.Profile)
	Expect(err).To(HaveOccurred())
})
