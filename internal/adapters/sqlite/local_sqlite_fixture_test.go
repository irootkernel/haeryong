package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	driverSQLite "modernc.org/sqlite"
)

type realSQLiteFixture struct {
	store   *Store
	db      *sql.DB
	profile service.Profile
	lib     domain.Library
	ownerID string
	dataDir string
}

func testSHA(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:])
}

func newTestUUID() string {
	GinkgoHelper()
	id, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	return id
}

func newRealSQLiteProfile() (service.Profile, string) {
	GinkgoHelper()
	dataDir := filepath.Join(GinkgoT().TempDir(), "library")
	Expect(os.MkdirAll(filepath.Join(dataDir, "storage"), 0o700)).To(Succeed())
	libID := newTestUUID()
	profID := newTestUUID()
	return service.Profile{
		Format:       2,
		ProfileID:    profID,
		LibraryID:    libID,
		DataDir:      dataDir,
		StorageState: "pending",
	}, dataDir
}

func openConnectorDB(dsn string, gens *searchGenerations) *sql.DB {
	GinkgoHelper()
	connector, err := driverSQLite.NewConnector(dsn)
	Expect(err).NotTo(HaveOccurred())
	db := sql.OpenDB(&searchConnector{Connector: connector, generations: gens})
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	return db
}

func newRealSQLiteStore(opts ...StoreOption) *realSQLiteFixture {
	GinkgoHelper()
	ctx := context.Background()
	prof, dataDir := newRealSQLiteProfile()
	store := NewFromDB(nil, prof, opts...)
	// Use a private isolated file inside TempDir when callers inspect raw SQLite files or snapshots;
	// for fast unit-style repository specs, :memory: with single connection gives full SQLite semantics.
	dsn := "file::memory:?_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=synchronous(OFF)"
	db := openConnectorDB(dsn, &store.searchGeneration)
	store.db = db
	store.profile = prof
	DeferCleanup(func() { _ = store.Close() })

	Expect(store.migrate(ctx, prof)).To(Succeed())
	Expect(store.configureSearchMerges(ctx)).To(Succeed())
	Expect(store.searchGeneration.load(ctx, db)).To(Succeed())

	var lib domain.Library
	var ownerID string
	Expect(store.Write(ctx, func(tx app.WriteTx) error {
		var err error
		lib, err = tx.Library()
		return err
	})).To(Succeed())
	Expect(store.db.QueryRowContext(ctx, "SELECT principal_id FROM auth_owner WHERE singleton=1").Scan(&ownerID)).To(Succeed())
	prof.StorageState = "ready"
	store.profile = prof
	return &realSQLiteFixture{
		store:   store,
		db:      db,
		profile: prof,
		lib:     lib,
		ownerID: ownerID,
		dataDir: dataDir,
	}
}

func newRealSQLiteFileStore(opts ...StoreOption) *realSQLiteFixture {
	GinkgoHelper()
	ctx := context.Background()
	prof, dataDir := newRealSQLiteProfile()
	store := &Store{}
	for _, opt := range opts {
		if opt != nil {
			opt(store)
		}
	}
	state, closer, err := store.Prepare(ctx, prof)
	Expect(err).NotTo(HaveOccurred())
	Expect(state.Ready).To(BeTrue())
	DeferCleanup(func() { _ = closer() })

	prof.StorageState = "ready"
	store.profile = prof
	var lib domain.Library
	var ownerID string
	Expect(store.Write(ctx, func(tx app.WriteTx) error {
		var err error
		lib, err = tx.Library()
		return err
	})).To(Succeed())
	Expect(store.db.QueryRowContext(ctx, "SELECT principal_id FROM auth_owner WHERE singleton=1").Scan(&ownerID)).To(Succeed())
	return &realSQLiteFixture{
		store:   store,
		db:      store.db,
		profile: prof,
		lib:     lib,
		ownerID: ownerID,
		dataDir: dataDir,
	}
}

func (f *realSQLiteFixture) exec(query string, args ...any) {
	GinkgoHelper()
	_, err := f.db.ExecContext(context.Background(), query, args...)
	Expect(err).NotTo(HaveOccurred(), "SQL failed: %s", query)
}

func (f *realSQLiteFixture) seedProject(id, name string) {
	GinkgoHelper()
	f.exec("INSERT INTO projects(project_id,name,lifecycle,revision,permissions_revision) VALUES(?,?,'active',1,1)", id, name)
}

func (f *realSQLiteFixture) seedObject(hash string, size int64) {
	GinkgoHelper()
	f.exec("INSERT OR IGNORE INTO content_objects(content_hash,byte_size,state,gc_token) VALUES(?,?,'ready',NULL)", hash, size)
}

func (f *realSQLiteFixture) seedContentSet(id, payloadSHA string, sealed int) {
	GinkgoHelper()
	f.exec("INSERT INTO content_sets(content_set_id,payload_sha256,sealed) VALUES(?,?,?)", id, payloadSHA, sealed)
}

func (f *realSQLiteFixture) seedDocument(docID, projectID, title string) {
	GinkgoHelper()
	f.exec("INSERT INTO documents(document_id,project_id,title,lifecycle,latest_version_id,revision) VALUES(?,?,?,'active',NULL,1)", docID, projectID, title)
}

func (f *realSQLiteFixture) seedVersion(verID, docID, contentSetID string, seq any) {
	GinkgoHelper()
	f.exec(
		"INSERT INTO document_versions(version_id,document_id,sequence,base_version_id,content_set_id,title_snapshot,default_page,viewer_profile,source_basis,metadata) VALUES(?,?,?,NULL,?,'Title','index.html','default','imported','{}')",
		verID, docID, seq, contentSetID,
	)
}

func (f *realSQLiteFixture) seedJob(jobID, kind, state string) {
	GinkgoHelper()
	f.exec(
		"INSERT INTO jobs(job_id,kind,state,attempt_generation,cancel_requested,parent_id,upload_id,error,scope,config_revision,permissions_revisions,deadline,revision,context_refs) VALUES(?,?,?,1,0,NULL,NULL,'',?,1,?,NULL,1,?)",
		jobID, kind, state, []byte("{}"), []byte("{}"), []byte("[]"),
	)
}

func (f *realSQLiteFixture) seedFinding(findingID, jobID, projectID, docID, verID string) {
	GinkgoHelper()
	f.exec(
		"INSERT INTO findings(finding_id,job_id,project_id,document_id,version_id,kind,origin,evidence_json,evidence_fingerprint,proposal_json,status,approval_required,config_revision,permissions_revision,created_at,updated_at) VALUES(?,?,?,?,?,'topic_assignment','deterministic',?,'fp',?,'proposed',1,1,1,'2026-12-08T00:00:00Z','2026-12-08T00:00:00Z')",
		findingID, jobID, projectID, docID, verID, []byte("[]"), []byte("{}"),
	)
}

// buildDatabaseAtRevision creates a file-backed SQLite database in an isolated TempDir
// migrated strictly through targetRev (1 <= targetRev <= SchemaRevision).
func buildDatabaseAtRevision(targetRev int) (service.Profile, string) {
	GinkgoHelper()
	Expect(targetRev).To(BeNumerically(">=", 1))
	Expect(targetRev).To(BeNumerically("<=", SchemaRevision))
	prof, dataDir := newRealSQLiteProfile()
	dbPath := filepath.Join(dataDir, "storage", "library.sqlite")
	f, err := os.OpenFile(dbPath, os.O_CREATE|os.O_RDWR|os.O_EXCL, 0o600)
	Expect(err).NotTo(HaveOccurred())
	Expect(f.Close()).To(Succeed())

	uri := url.URL{Scheme: "file", Path: dbPath}
	q := uri.Query()
	q.Set("mode", "rw")
	for _, pragma := range []string{"busy_timeout(5000)", "foreign_keys(ON)", "journal_mode(WAL)", "synchronous(FULL)"} {
		q.Add("_pragma", pragma)
	}
	uri.RawQuery = q.Encode()

	db, err := sql.Open("sqlite", uri.String())
	Expect(err).NotTo(HaveOccurred())
	db.SetMaxOpenConns(1)
	defer func() { _ = db.Close() }()

	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	Expect(err).NotTo(HaveOccurred())
	defer tx.Rollback()

	for i := 0; i < targetRev; i++ {
		_, err = tx.ExecContext(ctx, migrations[i])
		Expect(err).NotTo(HaveOccurred(), "migration %d failed", i+1)
		if i == 0 {
			_, err = tx.ExecContext(
				ctx,
				"INSERT INTO libraries VALUES(1,?,?,?,?,?,?,?)",
				prof.LibraryID, prof.ProfileID, 1, "rt-seed", "se-seed", "ae-seed", "unfiled-seed",
			)
			Expect(err).NotTo(HaveOccurred())
			_, err = tx.ExecContext(ctx, "INSERT INTO projects VALUES('unfiled-seed','Unfiled','active',1,1)")
			Expect(err).NotTo(HaveOccurred())
			_, err = tx.ExecContext(
				ctx,
				"INSERT INTO config_revisions VALUES(1,?,'bootstrap',?)",
				app.DefaultConfiguration(), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339Nano),
			)
			Expect(err).NotTo(HaveOccurred())
		}
		if i == 2 {
			_, err = tx.ExecContext(ctx, "INSERT INTO auth_owner VALUES(1,'owner-seed')")
			Expect(err).NotTo(HaveOccurred())
		}
		if i == 28 {
			Expect(backfillLegacyRetentionConfirmations(ctx, tx)).To(Succeed())
		}
		_, err = tx.ExecContext(
			ctx,
			"INSERT INTO schema_migrations VALUES(?,?,?)",
			i+1, digest([]byte(migrations[i])), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339Nano),
		)
		Expect(err).NotTo(HaveOccurred())
		_, err = tx.ExecContext(ctx, "UPDATE libraries SET schema_revision=?", i+1)
		Expect(err).NotTo(HaveOccurred())
		_, err = tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version=%d", i+1))
		Expect(err).NotTo(HaveOccurred())
	}
	Expect(tx.Commit()).To(Succeed())
	prof.StorageState = "ready"
	return prof, dbPath
}

func openRawDB(dbPath string) *sql.DB {
	GinkgoHelper()
	uri := url.URL{Scheme: "file", Path: dbPath}
	q := uri.Query()
	q.Set("mode", "rw")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(ON)")
	uri.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", uri.String())
	Expect(err).NotTo(HaveOccurred())
	db.SetMaxOpenConns(1)
	return db
}
