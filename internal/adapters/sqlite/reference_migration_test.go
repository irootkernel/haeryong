package sqlite

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/contentstore"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Construct revision 8 from its original migration bytes, never by downgrading
// the live revision-9 schema. This test-only fixture owns its database/profile.
func referenceSchema8(w *service.LockedProfile) ([]byte, string) {
	GinkgoHelper()
	path := filepath.Join(w.Profile.DataDir, "storage", "library.sqlite")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	Expect(err).NotTo(HaveOccurred())
	Expect(f.Close()).To(Succeed())
	uri := url.URL{Scheme: "file", Path: path}
	db, err := sql.Open("sqlite", uri.String())
	Expect(err).NotTo(HaveOccurred())
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA foreign_keys=ON;PRAGMA journal_mode=WAL;PRAGMA synchronous=FULL;`)
	Expect(err).NotTo(HaveOccurred())
	tx, err := db.Begin()
	Expect(err).NotTo(HaveOccurred())
	for i, migration := range migrations[:8] {
		_, err = tx.Exec(migration)
		Expect(err).NotTo(HaveOccurred())
		_, err = tx.Exec(`INSERT INTO schema_migrations VALUES(?,?,?)`, i+1, digest([]byte(migration)), nowStamp())
		Expect(err).NotTo(HaveOccurred())
	}
	_, err = tx.Exec(`INSERT INTO libraries VALUES(1,?,?,8,?,?,?,?)`, w.Profile.LibraryID, w.Profile.ProfileID, refSource, refTarget, refJob, refUnknown)
	Expect(err).NotTo(HaveOccurred())
	_, err = tx.Exec(`INSERT INTO projects(project_id,name,lifecycle,revision,permissions_revision) VALUES(?,'Unfiled','active',1,1)`, refUnknown)
	Expect(err).NotTo(HaveOccurred())
	_, err = tx.Exec(`INSERT INTO config_revisions VALUES(1,?,'bootstrap',?)`, app.DefaultConfiguration(), nowStamp())
	Expect(err).NotTo(HaveOccurred())
	_, err = tx.Exec(`INSERT INTO auth_owner VALUES(1,?)`, refDocument)
	Expect(err).NotTo(HaveOccurred())
	_, err = tx.Exec(`PRAGMA user_version=8`)
	Expect(err).NotTo(HaveOccurred())
	Expect(tx.Commit()).To(Succeed())
	s := &Store{db: db, profile: w.Profile}
	manifest, _ := json.Marshal(map[string]any{"schema_version": "1.0", "viewer_profile": "html_js_v1", "source_basis": "unverified", "document": map[string]any{"id": refDocument, "project_id": refUnknown, "title": "Pinned schema8"}, "version": map[string]any{"id": refSource, "base_version_id": nil, "source_intent": nil, "created_at": nowStamp()}, "content": map[string]any{"default_page": nil, "payload_sha256": app.EmptyInventorySHA256, "inventory": "/api/v1/versions/" + refSource + "/files"}, "references": []any{map[string]any{"id": "legacy ref", "document_id": refTargetDocument, "version_id": refTarget, "page_path": nil, "region_id": nil, "resolution": "unresolved"}}})
	objects, err := contentstore.New(filepath.Join(w.Profile.DataDir, "storage"))
	Expect(err).NotTo(HaveOccurred())
	staged, err := objects.Stage(ctx, bytes.NewReader(manifest))
	Expect(err).NotTo(HaveOccurred())
	_, err = objects.Finalize(ctx, staged, func(o contentstore.Object, publish func() error) error {
		return s.Write(ctx, func(tx app.WriteTx) error {
			if err := publish(); err != nil {
				return err
			}
			if err := tx.PutDurableObject(domain.Object{Hash: o.Hash, Size: o.Size, State: "ready"}); err != nil {
				return err
			}
			return tx.Adopt(domain.Reference{Kind: "version_manifest", ID: refSource, Hash: o.Hash}, "")
		})
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(objects.Close()).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.CreateDocument(domain.Document{ID: refDocument, ProjectID: refUnknown, Title: "Pinned schema8"}); err != nil {
			return err
		}
		if err := tx.CreateContentSet("legacy-set", app.EmptyInventorySHA256); err != nil {
			return err
		}
		if err := tx.SealContentSet("legacy-set"); err != nil {
			return err
		}
		// Construct the original schema8 row without invoking the current schema26 writer.
		if err := tx.(*writeTx).exec(`INSERT INTO document_versions(version_id,document_id,content_set_id,title_snapshot,viewer_profile,source_basis,metadata,payload_sha256,manifest_sha256) VALUES(?,?,?,?,?,?,?,?,?)`, refSource, refDocument, "legacy-set", "", "html_js_v1", "unverified", manifest, app.EmptyInventorySHA256, staged.Object.Hash); err != nil {
			return err
		}
		// Publish the original schema8 fixture without calling the newer Version reader.
		t := tx.(*writeTx)
		if err := t.exec(`UPDATE document_versions SET sequence=1 WHERE version_id=?`, refSource); err != nil {
			return err
		}
		if err := t.exec(`UPDATE documents SET latest_version_id=?,title='',revision=2 WHERE document_id=?`, refSource, refDocument); err != nil {
			return err
		}
		appendEvent8 := func(resourceKind, resourceID, kind string, revision int64, body []byte) error {
			return t.exec(`INSERT INTO events(stream_epoch,resource_kind,resource_id,kind,revision,body) SELECT stream_epoch,?,?,?,?,? FROM libraries WHERE singleton=1`, resourceKind, resourceID, kind, revision, body)
		}
		if err := appendEvent8("document", refDocument, "version.published", 2, []byte(refSource)); err != nil {
			return err
		}
		id, err := service.NewID()
		if err != nil {
			return err
		}
		captured := domain.SearchMaintenanceScope{Actor: "system", LibraryID: w.Profile.LibraryID, ProjectID: refUnknown, DocumentID: refDocument, VersionID: refSource, ContentSetID: "legacy-set", PayloadSHA: app.EmptyInventorySHA256, ManifestSHA: staged.Object.Hash, ExtractorRevision: domain.SearchExtractorRevision}
		raw, err := json.Marshal(captured)
		if err != nil {
			return err
		}
		if err := t.exec(`INSERT INTO jobs(job_id,kind,state,attempt_generation,cancel_requested,parent_id,upload_id,error,scope,config_revision,permissions_revisions,deadline) VALUES(?,?,'queued',1,0,NULL,NULL,'',?,1,?,NULL)`, id, "derived_index", raw, jsonBytes(map[string]int64{refUnknown: 1})); err != nil {
			return err
		}
		if err := appendEvent8("job", id, "job.updated", 1, nil); err != nil {
			return err
		}
		if err := t.PutDerivedWork(domain.DerivedWork{JobID: id, VersionID: refSource, WorkKind: "search", ExtractorRevision: domain.SearchExtractorRevision}); err != nil {
			return err
		}
		if err := t.PutSearchIndex(domain.SearchIndex{VersionID: refSource, JobID: id, ExtractorRevision: domain.SearchExtractorRevision, Revision: 1, State: "pending"}); err != nil {
			return err
		}
		zero := "0"
		progress, err := json.Marshal(domain.SearchProgress{VersionID: refSource, WorkKind: "search", Stage: "inventory", FilesDone: "0", FilesTotal: &zero, BytesDone: "0", BytesTotal: &zero, PagesDone: "0", PagesTotal: &zero, Failed: "0", Checkpoint: digest([]byte(id + "::1:0"))})
		if err != nil {
			return err
		}
		if err := t.exec(`UPDATE jobs SET result=?,revision=revision+1 WHERE job_id=?`, progress, id); err != nil {
			return err
		}
		if err := appendEvent8("job", id, "job.updated", 2, nil); err != nil {
			return err
		}
		return appendEvent8("version", refSource, "search.index_updated", 1, nil)
	})).To(Succeed())
	Expect(s.validateTables(ctx, 8)).To(Succeed())
	Expect(s.Close()).To(Succeed())
	Expect(w.MarkStorageReady(nil)).To(Succeed())
	return manifest, staged.Object.Hash
}

// FTS shadow bytes include startup merge cookies. Preserve authoritative rows
// and virtual query results, rather than treating engine cookies as author data.
func referencePriorRows(db *sql.DB) map[string]string {
	assertEmptyProviderMigrationTables(db)
	GinkgoHelper()
	names, err := db.Query(`SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name NOT GLOB 'search_words_*' AND name NOT GLOB 'search_grams_*' AND name NOT IN ('reference_materializations','authored_references','authored_edges','review_states','review_events','annotations','annotation_history','revisit_flags','lifecycle_plans','lifecycle_plan_items','purge_intents','purged_versions','purge_candidates','copy_sets','copy_versions','recovery_holds','provider_transport','provider_attempts','provider_inputs','provider_retry_authorizations','provider_linked_retry_authorizations','provider_orphans','provider_reconcile_intents','source_captures','source_capture_reads','job_inputs','generation_intents','drafts','draft_history','workflow_selections','questions','answers','scan_runs','scan_captured_versions','job_items','findings','maintenance_intents','assessment_trigger_resolutions','overlay_relations','topics','topic_assignments','management_effect_history','finding_effects','management_decisions','management_decision_history','finding_decision_bases','management_link_states','finding_generations','authoring_works','authoring_operations','authoring_staging','local_draft_intents','maintenance_schedules','schedule_occurrences','retention_policy_confirmations','retention_state','retention_runs','retention_audit','cockpit_request_audit') ORDER BY name`)
	Expect(err).NotTo(HaveOccurred())
	var tables []string
	for names.Next() {
		var name string
		Expect(names.Scan(&name)).To(Succeed())
		tables = append(tables, name)
	}
	Expect(names.Err()).NotTo(HaveOccurred())
	names.Close()
	out := map[string]string{}
	for _, name := range tables {
		where := ""
		if name == "schema_migrations" {
			where = " WHERE revision<=8"
		}
		columns := "*"
		if name == "documents" {
			// Compare every original schema7/8 column; revision 12 defaults are checked separately.
			columns = "document_id,project_id,title,lifecycle,latest_version_id,revision,updated_at"
		}
		if name == "import_intents" {
			columns = "job_id,value"
		}
		if name == "jobs" {
			columns = "job_id,kind,state,attempt_generation,cancel_requested,parent_id,upload_id,error,scope,config_revision,permissions_revisions,deadline,revision,result"
		}
		if name == "document_versions" {
			columns = "version_id,document_id,sequence,base_version_id,content_set_id,title_snapshot,default_page,viewer_profile,source_basis,metadata,payload_sha256,manifest_sha256,supplied_metadata_hash"
		}
		if name == "jobs" {
			columns = "job_id,kind,state,attempt_generation,cancel_requested,parent_id,upload_id,error,scope,config_revision,permissions_revisions,deadline,revision,result"
		}
		if name == "events" {
			columns = "sequence,stream_epoch,resource_kind,resource_id,kind,revision,body"
		}
		rows, err := db.Query(`SELECT ` + columns + ` FROM "` + name + `"` + where)
		Expect(err).NotTo(HaveOccurred())
		cols, err := rows.Columns()
		Expect(err).NotTo(HaveOccurred())
		values := []string{}
		for rows.Next() {
			row := make([]any, len(cols))
			ptr := make([]any, len(cols))
			for i := range row {
				ptr[i] = &row[i]
			}
			Expect(rows.Scan(ptr...)).To(Succeed())
			for i, v := range row {
				if b, ok := v.([]byte); ok {
					row[i] = string(b)
				}
				if name == "libraries" && cols[i] == "schema_revision" {
					row[i] = int64(8)
				}
			}
			raw, err := json.Marshal(row)
			Expect(err).NotTo(HaveOccurred())
			values = append(values, string(raw))
		}
		Expect(rows.Err()).NotTo(HaveOccurred())
		rows.Close()
		sort.Strings(values)
		out[name] = strings.Join(values, "\n")
	}
	return out
}

var _ = Describe("RF06 authentic schema8 upgrade", Label("persistence"), func() {
	It("preserves all prior rows and reference-bearing manifest recovery bytes through rollback, upgrade and restart (RV-RECOVERY)", func() {
		_, w := profile(GinkgoT())
		manifest, hash := referenceSchema8(w)
		old := readDB(GinkgoT(), w.Profile)
		prior := referencePriorRows(old)
		Expect(prior["document_versions"]).To(ContainSubstring(hash))
		old.Close()
		injected := errors.New("reference migration fault")
		for _, boundary := range []Boundary{BeforeSnapshotObjectSync, BeforeMigrationCommit} {
			up := New(func(b Boundary) error {
				if b == boundary {
					return injected
				}
				return nil
			})
			_, _, err := up.Prepare(ctx, w.Profile)
			Expect(errors.Is(err, injected)).To(BeTrue())
			Expect(up.db).To(BeNil())
			old = readDB(GinkgoT(), w.Profile)
			Expect(referencePriorRows(old)).To(Equal(prior))
			var rev, count int
			Expect(old.QueryRow(`PRAGMA user_version`).Scan(&rev)).To(Succeed())
			Expect(rev).To(Equal(8))
			Expect(old.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name='authored_references'`).Scan(&count)).To(Succeed())
			Expect(count).To(BeZero())
			old.Close()
		}
		ready := openStore(GinkgoT(), w, nil)
		Expect(referencePriorRows(ready.db)).To(Equal(prior))
		Expect(ready.validateTables(ctx, SchemaRevision)).To(Succeed())
		var nonDefaultLifecycle int
		Expect(ready.db.QueryRow(`SELECT count(*) FROM documents WHERE previous_lifecycle IS NOT NULL OR trashed_at IS NOT NULL OR trash_generation<>0`).Scan(&nonDefaultLifecycle)).To(Succeed())
		Expect(nonDefaultLifecycle).To(BeZero(), "revision 12 adds only the declared empty/default lifecycle state")
		var nonNullRetentionTimestamps int
		Expect(ready.db.QueryRow(`SELECT (SELECT count(*) FROM jobs WHERE finished_at IS NOT NULL)+(SELECT count(*) FROM events WHERE created_at IS NOT NULL)`).Scan(&nonNullRetentionTimestamps)).To(Succeed())
		Expect(nonNullRetentionTimestamps).To(BeZero(), "revision 29 adds only NULL timestamps to historical jobs and events")
		for _, table := range []string{"reference_materializations", "authored_references", "authored_edges", "lifecycle_plans", "lifecycle_plan_items", "purge_candidates", "purge_intents", "purged_versions", "provider_transport", "provider_attempts", "provider_inputs", "provider_retry_authorizations", "provider_linked_retry_authorizations", "provider_orphans", "provider_reconcile_intents", "source_captures", "source_capture_reads", "job_inputs", "authoring_works", "authoring_operations", "authoring_staging", "local_draft_intents", "retention_policy_confirmations", "retention_state", "retention_runs", "retention_audit", "cockpit_request_audit"} {
			var n int
			Expect(ready.db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n)).To(Succeed())
			Expect(n).To(BeZero(), "DDL never backfills manifests")
		}
		snapshots, err := filepath.Glob(filepath.Join(w.Profile.DataDir, "storage", "pre-migration-*.sqlite"))
		Expect(err).NotTo(HaveOccurred())
		Expect(snapshots).To(HaveLen(3))
		complete := 0
		for _, path := range snapshots {
			marker, err := os.ReadFile(path + ".json")
			if os.IsNotExist(err) {
				continue
			}
			Expect(err).NotTo(HaveOccurred())
			complete++
			var record map[string]any
			Expect(json.Unmarshal(marker, &record)).To(Succeed())
			Expect(record["complete"]).To(Equal(true))
			Expect(record["schema_revision"]).To(Equal(float64(8)))
			raw, err := os.ReadFile(path)
			Expect(err).NotTo(HaveOccurred())
			Expect(record["sha256"]).To(Equal(digest(raw)))
			inventory, err := os.ReadFile(path + ".objects.jsonl")
			Expect(err).NotTo(HaveOccurred())
			Expect(record["objects_manifest_sha256"]).To(Equal(digest(inventory)))
			Expect(record["object_count"]).To(Equal(float64(1)))
			recovered, err := os.ReadFile(filepath.Join(path+".objects", hash))
			Expect(err).NotTo(HaveOccurred())
			Expect(recovered).To(Equal(manifest))
			Expect(digest(recovered)).To(Equal(hash))
			uri := url.URL{Scheme: "file", Path: path}
			q := uri.Query()
			q.Set("mode", "ro")
			uri.RawQuery = q.Encode()
			snapshot, err := sql.Open("sqlite", uri.String())
			Expect(err).NotTo(HaveOccurred())
			Expect(referencePriorRows(snapshot)).To(Equal(prior))
			Expect(snapshot.Close()).To(Succeed())
		}
		Expect(complete).To(Equal(2), "failed object sync has no complete marker")
		Expect(ready.Close()).To(Succeed())
		ready = openStore(GinkgoT(), w, nil)
		Expect(referencePriorRows(ready.db)).To(Equal(prior))
		for _, table := range []string{"authoring_works", "authoring_operations", "authoring_staging", "local_draft_intents"} {
			var count int
			Expect(ready.db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&count)).To(Succeed())
			Expect(count).To(BeZero(), "restart does not create authoring work or candidate intent")
		}
		after, err := filepath.Glob(filepath.Join(w.Profile.DataDir, "storage", "pre-migration-*.sqlite"))
		Expect(err).NotTo(HaveOccurred())
		Expect(after).To(HaveLen(3), "restart does not remigrate")
	})
})
