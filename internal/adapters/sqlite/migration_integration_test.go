package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
)

func populateEra1Rows(db *sql.DB) {
	GinkgoHelper()
	ctx := context.Background()
	_, err := db.ExecContext(ctx, "INSERT INTO projects(project_id,name,lifecycle,revision,permissions_revision) VALUES('proj-era1','Era1 Project','active',2,3)")
	Expect(err).NotTo(HaveOccurred())
	_, err = db.ExecContext(ctx, "INSERT INTO config_revisions(config_revision,validated_json,actor,created_at) VALUES(2,'{\"era\":1}','seed','2026-01-01T00:00:00Z')")
	Expect(err).NotTo(HaveOccurred())
	_, err = db.ExecContext(ctx, "INSERT INTO events(stream_epoch,resource_kind,resource_id,kind,revision,body) VALUES('se-seed','project','proj-era1','project.created',1,'{}')")
	Expect(err).NotTo(HaveOccurred())
}

func populateEra2Rows(db *sql.DB, dataDir string) string {
	GinkgoHelper()
	ctx := context.Background()
	objBytes := []byte("era2-object-payload-for-recovery-snapshot")
	objHash := testSHA(string(objBytes))
	objDir := filepath.Join(dataDir, "storage", "objects")
	Expect(os.MkdirAll(objDir, 0o700)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(objDir, objHash), objBytes, 0o600)).To(Succeed())
	_, err := db.ExecContext(ctx, "INSERT INTO content_objects(content_hash,byte_size,state,gc_token) VALUES(?,?,'ready',NULL)", objHash, int64(len(objBytes)))
	Expect(err).NotTo(HaveOccurred())
	_, err = db.ExecContext(ctx, "INSERT INTO object_references(owner_kind,owner_id,content_hash) VALUES('version','ver-era2',?)", objHash)
	Expect(err).NotTo(HaveOccurred())
	_, err = db.ExecContext(ctx, "INSERT INTO content_sets(content_set_id,payload_sha256,sealed) VALUES('cs-era2',?,1)", testSHA("era2-payload"))
	Expect(err).NotTo(HaveOccurred())
	_, err = db.ExecContext(ctx, "INSERT INTO documents(document_id,project_id,title,lifecycle,latest_version_id,revision) VALUES('doc-era2','proj-era1','Era2 Doc','active',NULL,1)")
	Expect(err).NotTo(HaveOccurred())
	_, err = db.ExecContext(ctx, "INSERT INTO document_versions(version_id,document_id,sequence,base_version_id,content_set_id,title_snapshot,default_page,viewer_profile,source_basis,metadata) VALUES('ver-era2','doc-era2',1,NULL,'cs-era2','Era2 Doc','index.html','default','imported','{\"origin\":\"era2\"}')")
	Expect(err).NotTo(HaveOccurred())
	_, err = db.ExecContext(ctx, "UPDATE documents SET latest_version_id='ver-era2' WHERE document_id='doc-era2'")
	Expect(err).NotTo(HaveOccurred())
	_, err = db.ExecContext(ctx, "INSERT INTO jobs(job_id,kind,state,attempt_generation,cancel_requested,parent_id,upload_id,error,scope,config_revision,permissions_revisions,deadline) VALUES('job-era2','import','completed',1,0,NULL,NULL,'',?,1,?,NULL)", []byte("{}"), []byte("{}"))
	Expect(err).NotTo(HaveOccurred())
	return objHash
}

func populateEra9References(db *sql.DB) {
	GinkgoHelper()
	ctx := context.Background()
	_, err := db.ExecContext(ctx, "INSERT INTO reference_materializations(from_version_id,manifest_sha256,reference_revision,state,job_id,revision) VALUES('ver-era2',?,1,'ready','job-era2',1)", testSHA("era9-man"))
	Expect(err).NotTo(HaveOccurred())
	_, err = db.ExecContext(ctx, "INSERT INTO authored_references(from_version_id,metadata_reference_id,from_page_path,from_region_id,target_document_id,target_version_id,target_page_path,target_region_id,page_query,page_fragment,relation,label,authored_json) VALUES('ver-era2','ref-era9',NULL,NULL,'doc-era2','ver-era2',NULL,NULL,'q=1','sec',NULL,'Era9 Label','{\"pinned\":true}')")
	Expect(err).NotTo(HaveOccurred())
	_, err = db.ExecContext(ctx, "INSERT INTO authored_edges(edge_id,from_version_id,metadata_reference_id,from_page_path,from_region_id,target_project_id,target_document_id,target_version_id,target_page_path,target_region_id,from_page_sha256,from_anchor_sha256,target_page_sha256,target_anchor_sha256,anchor_revision) VALUES('edge-era9','ver-era2','ref-era9',NULL,NULL,'proj-era1','doc-era2','ver-era2',NULL,NULL,NULL,NULL,NULL,NULL,1)")
	Expect(err).NotTo(HaveOccurred())
}

func populateEra11OwnerRecords(db *sql.DB) {
	GinkgoHelper()
	ctx := context.Background()
	_, err := db.ExecContext(ctx, "INSERT INTO review_events(event_id,owner_id,version_id,action,old_state,new_state,actor_session,operation_id,created_at) VALUES('rev-ev-1','owner-seed','ver-era2','complete','unreviewed','reviewed','sess-seed','op-rev-seed','2026-06-01T00:00:00Z')")
	Expect(err).NotTo(HaveOccurred())
	var seq int64
	Expect(db.QueryRowContext(ctx, "SELECT sequence FROM review_events WHERE event_id='rev-ev-1'").Scan(&seq)).To(Succeed())
	_, err = db.ExecContext(ctx, "INSERT INTO review_states(owner_id,version_id,state,reviewed_at,revision,event_sequence) VALUES('owner-seed','ver-era2','reviewed','2026-06-01T00:00:00Z',1,?)", seq)
	Expect(err).NotTo(HaveOccurred())
	_, err = db.ExecContext(ctx, "INSERT INTO annotations(annotation_id,owner_id,document_id,original_version_id,version_id,page_path,region_id,revision,deleted_at,value) VALUES('note-era11','owner-seed','doc-era2','ver-era2','ver-era2','index.html','r1',1,NULL,'{\"body\":\"keep me\"}')")
	Expect(err).NotTo(HaveOccurred())
	_, err = db.ExecContext(ctx, "INSERT INTO annotation_history(annotation_id,revision,value) VALUES('note-era11',1,'{\"body\":\"keep me\"}')")
	Expect(err).NotTo(HaveOccurred())
}

func populateEra12Lifecycle(db *sql.DB) {
	GinkgoHelper()
	ctx := context.Background()
	_, err := db.ExecContext(ctx, "INSERT INTO lifecycle_plans(plan_id,owner_id,document_id,operation,state,expected_revision,config_revision,permissions_revision,expires_at,digest,value) VALUES('lc-plan-12','owner-seed','doc-era2','archive','open',1,1,1,'2026-12-31T00:00:00Z','dig-12','{\"op\":\"archive\"}')")
	Expect(err).NotTo(HaveOccurred())
	_, err = db.ExecContext(ctx, "INSERT INTO lifecycle_plan_items(plan_id,sequence,value) VALUES('lc-plan-12',1,'{\"item\":\"era12\"}')")
	Expect(err).NotTo(HaveOccurred())
}

func populateEra15Provider(db *sql.DB) {
	GinkgoHelper()
	ctx := context.Background()
	_, err := db.ExecContext(ctx, "INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,restart_generation,may_have_dispatched,request_sha256,target_set_id,provider_request_id,provider_session_id,result_hash,reason) VALUES('att-era15','job-era2',1,1,'result_saved','rt-seed',0,1,?,NULL,'req-15','sess-15',NULL,'')", testSHA("era15-req"))
	Expect(err).NotTo(HaveOccurred())
}

func populateEra28SchedulesAndLegacyReceipts(db *sql.DB) {
	GinkgoHelper()
	ctx := context.Background()
	_, err := db.ExecContext(ctx, "INSERT INTO maintenance_schedules(schedule_key,scope_kind,project_id,mode,interval_seconds,cron_expr,timezone,coalesce_policy,spec_hash,config_revision,effective_policy_json,basis_at,updated_at) VALUES('global','library','','interval',3600,'','UTC','coalesce_one','spec-era28',2,'{}','2026-09-01T00:00:00Z','2026-09-01T00:00:00Z')")
	Expect(err).NotTo(HaveOccurred())

	// Seed valid and invalid legacy confirmation receipts for rev 28 -> 29 backfill verification.
	_, err = db.ExecContext(ctx, "INSERT INTO config_revisions(config_revision,validated_json,actor,created_at) VALUES(3,'{\"era\":28}','owner-seed','2026-09-02T00:00:00Z')")
	Expect(err).NotTo(HaveOccurred())
	_, err = db.ExecContext(ctx, "INSERT INTO config_revisions(config_revision,validated_json,actor,created_at) VALUES(4,'{\"era\":28}','owner-seed','2026-09-03T00:00:00Z')")
	Expect(err).NotTo(HaveOccurred())
	_, err = db.ExecContext(ctx, "INSERT INTO config_revisions(config_revision,validated_json,actor,created_at) VALUES(5,'{\"era\":28}','non-owner','2026-09-04T00:00:00Z')")
	Expect(err).NotTo(HaveOccurred())

	for _, pid := range []string{"plan-valid", "plan-unconfirmed", "plan-nonowner"} {
		_, err = db.ExecContext(ctx, "INSERT INTO configuration_plans(plan_id,principal_id,base_revision,expires_at,value) VALUES(?,'owner-seed',2,'2026-12-31T00:00:00Z','{}')", pid)
		Expect(err).NotTo(HaveOccurred())
	}

	insertReceipt := func(opID, planID string, expectedRev, resultRev int64, confirmed bool, status int) {
		req := domain.Request{
			Key:    domain.OperationKey{PrincipalID: "owner-seed", OperationID: opID},
			Method: "POST",
			Target: "/api/v1/configuration/plans/" + planID + "/commit",
			Body:   jsonBytes(map[string]any{"expected_config_revision": expectedRev, "confirmed": confirmed}),
		}
		res := domain.Response{
			Status: status,
			Body:   jsonBytes(map[string]any{"plan_id": planID, "config_revision": resultRev}),
		}
		rawReq, _ := json.Marshal(req)
		rawRes, _ := json.Marshal(res)
		_, execErr := db.ExecContext(ctx,
			"INSERT INTO operation_receipts(principal_id,operation_id,request_fingerprint,original_request,normalization_context,state,original_status,result) VALUES('owner-seed',?,'fp',?,'{}','completed',?,?)",
			opID, rawReq, status, rawRes,
		)
		Expect(execErr).NotTo(HaveOccurred())
	}
	// Valid: owner-seed, confirmed=true, plan exists, status=200, config_revisions.actor==owner-seed
	insertReceipt("op-ret-valid", "plan-valid", 2, 3, true, 200)
	// Invalid: confirmed=false
	insertReceipt("op-ret-unconf", "plan-unconfirmed", 3, 4, false, 200)
	// Invalid: config_revisions.actor != owner-seed
	insertReceipt("op-ret-nonowner", "plan-nonowner", 4, 5, true, 200)
}

func populateEra29Retention(db *sql.DB) {
	GinkgoHelper()
	ctx := context.Background()
	_, err := db.ExecContext(ctx, "INSERT INTO retention_state(singleton,last_observed_wall_at,clock_anomaly_paused,last_config_revision,updated_at) VALUES(1,'2026-10-01T00:00:00Z',0,3,'2026-10-01T00:00:00Z')")
	Expect(err).NotTo(HaveOccurred())
	_, err = db.ExecContext(ctx, "INSERT INTO retention_policy_confirmations(config_revision,plan_id,owner_principal_id,confirmed_at) VALUES(3,'plan-valid','owner-seed','2026-09-02T00:00:00Z')")
	Expect(err).NotTo(HaveOccurred())
	_, err = db.ExecContext(ctx, "INSERT INTO retention_audit(audit_id,job_id,run_config_revision,category,target_kind,target_id,outcome,reason,detail_json,created_at) VALUES('aud-era29','job-era2',3,'trash','document','doc-era2','protected','active_pin','{\"k\":\"v\"}','2026-10-01T00:00:00Z')")
	Expect(err).NotTo(HaveOccurred())
}

func populateEra30CockpitAudit(db *sql.DB) {
	GinkgoHelper()
	ctx := context.Background()
	_, err := db.ExecContext(ctx, "INSERT INTO cockpit_request_audit(request_id,recorded_at_ms,principal_id,method,operation_name,context_source) VALUES('req-era30',1700000000000,'owner-seed','GET','health','local_host')")
	Expect(err).NotTo(HaveOccurred())
}

func assertRev31Invariants(dbPath, expectedLibID, expectedProfID string) {
	GinkgoHelper()
	ctx := context.Background()
	db := openRawDB(dbPath)
	defer func() { _ = db.Close() }()

	var rev, userVer int
	var libID, profID string
	Expect(db.QueryRowContext(ctx, "SELECT library_id,profile_id,schema_revision FROM libraries WHERE singleton=1").Scan(&libID, &profID, &rev)).To(Succeed())
	Expect(libID).To(Equal(expectedLibID))
	Expect(profID).To(Equal(expectedProfID))
	Expect(rev).To(Equal(SchemaRevision))
	Expect(db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&userVer)).To(Succeed())
	Expect(userVer).To(Equal(SchemaRevision))

	var check string
	Expect(db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&check)).To(Succeed())
	Expect(check).To(Equal("ok"))

	fkRows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	Expect(err).NotTo(HaveOccurred())
	hasFKViolation := fkRows.Next()
	Expect(fkRows.Close()).To(Succeed())
	Expect(hasFKViolation).To(BeFalse())

	var count int
	Expect(db.QueryRowContext(ctx, "SELECT count(*) FROM schema_migrations").Scan(&count)).To(Succeed())
	Expect(count).To(Equal(SchemaRevision))

	for _, tbl := range []string{"import_intents", "document_versions", "jobs"} {
		var cols int
		Expect(db.QueryRowContext(ctx, "SELECT count(*) FROM pragma_table_info('"+tbl+"') WHERE name='context_refs'").Scan(&cols)).To(Succeed())
		Expect(cols).To(Equal(1), "missing context_refs on %s", tbl)
	}
}

func assertEraPreservation(db *sql.DB, startRev int, objHash string, migratedToRev31 bool) {
	GinkgoHelper()
	ctx := context.Background()

	var projName, evtKind string
	var projRev, projPermRev int64
	Expect(db.QueryRowContext(ctx, "SELECT name,revision,permissions_revision FROM projects WHERE project_id='proj-era1'").Scan(&projName, &projRev, &projPermRev)).To(Succeed())
	Expect(projName).To(Equal("Era1 Project"))
	Expect(projRev).To(Equal(int64(2)))
	Expect(projPermRev).To(Equal(int64(3)))
	Expect(db.QueryRowContext(ctx, "SELECT kind FROM events WHERE resource_id='proj-era1'").Scan(&evtKind)).To(Succeed())
	Expect(evtKind).To(Equal("project.created"))

	if startRev >= 2 {
		var title, latestVer, refsJSON, refHash, jobState string
		Expect(db.QueryRowContext(ctx, "SELECT title,latest_version_id FROM documents WHERE document_id='doc-era2'").Scan(&title, &latestVer)).To(Succeed())
		Expect(title).To(Equal("Era2 Doc"))
		Expect(latestVer).To(Equal("ver-era2"))
		if migratedToRev31 {
			Expect(db.QueryRowContext(ctx, "SELECT context_refs FROM document_versions WHERE version_id='ver-era2'").Scan(&refsJSON)).To(Succeed())
			Expect(refsJSON).To(Equal("[]"))
		}
		Expect(db.QueryRowContext(ctx, "SELECT content_hash FROM object_references WHERE owner_kind='version' AND owner_id='ver-era2'").Scan(&refHash)).To(Succeed())
		Expect(refHash).To(Equal(objHash))
		Expect(db.QueryRowContext(ctx, "SELECT state FROM jobs WHERE job_id='job-era2'").Scan(&jobState)).To(Succeed())
		Expect(jobState).To(Equal("completed"))
	}
	if startRev >= 9 {
		var label, query, targetVer string
		Expect(db.QueryRowContext(ctx, "SELECT label,page_query,target_version_id FROM authored_references WHERE from_version_id='ver-era2' AND metadata_reference_id='ref-era9'").Scan(&label, &query, &targetVer)).To(Succeed())
		Expect(label).To(Equal("Era9 Label"))
		Expect(query).To(Equal("q=1"))
		Expect(targetVer).To(Equal("ver-era2"))
		var edgeTarget string
		Expect(db.QueryRowContext(ctx, "SELECT target_version_id FROM authored_edges WHERE edge_id='edge-era9'").Scan(&edgeTarget)).To(Succeed())
		Expect(edgeTarget).To(Equal("ver-era2"))
	}
	if startRev >= 11 {
		var revState, pagePath, regionID, noteVal, histVal string
		Expect(db.QueryRowContext(ctx, "SELECT state FROM review_states WHERE owner_id='owner-seed' AND version_id='ver-era2'").Scan(&revState)).To(Succeed())
		Expect(revState).To(Equal("reviewed"))
		Expect(db.QueryRowContext(ctx, "SELECT page_path,region_id,value FROM annotations WHERE annotation_id='note-era11'").Scan(&pagePath, &regionID, &noteVal)).To(Succeed())
		Expect(pagePath).To(Equal("index.html"))
		Expect(regionID).To(Equal("r1"))
		Expect(noteVal).To(Equal(`{"body":"keep me"}`))
		Expect(db.QueryRowContext(ctx, "SELECT value FROM annotation_history WHERE annotation_id='note-era11' AND revision=1").Scan(&histVal)).To(Succeed())
		Expect(histVal).To(Equal(`{"body":"keep me"}`))
	}
	if startRev >= 12 {
		var op, state, digest, itemVal string
		Expect(db.QueryRowContext(ctx, "SELECT operation,state,digest FROM lifecycle_plans WHERE plan_id='lc-plan-12'").Scan(&op, &state, &digest)).To(Succeed())
		Expect(op).To(Equal("archive"))
		Expect(state).To(Equal("open"))
		Expect(digest).To(Equal("dig-12"))
		Expect(db.QueryRowContext(ctx, "SELECT value FROM lifecycle_plan_items WHERE plan_id='lc-plan-12' AND sequence=1").Scan(&itemVal)).To(Succeed())
		Expect(itemVal).To(Equal(`{"item":"era12"}`))
	}
	if startRev >= 15 {
		var attState, reqID, sessID string
		Expect(db.QueryRowContext(ctx, "SELECT state,provider_request_id,provider_session_id FROM provider_attempts WHERE attempt_id='att-era15'").Scan(&attState, &reqID, &sessID)).To(Succeed())
		Expect(attState).To(Equal("result_saved"))
		Expect(reqID).To(Equal("req-15"))
		Expect(sessID).To(Equal("sess-15"))
	}
	if startRev >= 28 {
		var schedMode, specHash string
		var interval int64
		Expect(db.QueryRowContext(ctx, "SELECT mode,interval_seconds,spec_hash FROM maintenance_schedules WHERE schedule_key='global'").Scan(&schedMode, &interval, &specHash)).To(Succeed())
		Expect(schedMode).To(Equal("interval"))
		Expect(interval).To(Equal(int64(3600)))
		Expect(specHash).To(Equal("spec-era28"))

		// Verify legacy confirmation backfill promoted ONLY the valid owner-confirmed receipt (rev 3 / plan-valid).
		var promoted []string
		rows, err := db.QueryContext(ctx, "SELECT plan_id FROM retention_policy_confirmations ORDER BY config_revision")
		Expect(err).NotTo(HaveOccurred())
		for rows.Next() {
			var pid string
			Expect(rows.Scan(&pid)).To(Succeed())
			promoted = append(promoted, pid)
		}
		Expect(rows.Close()).To(Succeed())
		Expect(promoted).To(Equal([]string{"plan-valid"}))
	}
	if startRev >= 29 {
		var wallAt, outcome, reason string
		Expect(db.QueryRowContext(ctx, "SELECT last_observed_wall_at FROM retention_state WHERE singleton=1").Scan(&wallAt)).To(Succeed())
		Expect(wallAt).To(Equal("2026-10-01T00:00:00Z"))
		Expect(db.QueryRowContext(ctx, "SELECT outcome,reason FROM retention_audit WHERE audit_id='aud-era29'").Scan(&outcome, &reason)).To(Succeed())
		Expect(outcome).To(Equal("protected"))
		Expect(reason).To(Equal("active_pin"))
	}
	if startRev >= 30 {
		var method, opName, src string
		Expect(db.QueryRowContext(ctx, "SELECT method,operation_name,context_source FROM cockpit_request_audit WHERE request_id='req-era30'").Scan(&method, &opName, &src)).To(Succeed())
		Expect(method).To(Equal("GET"))
		Expect(opName).To(Equal("health"))
		Expect(src).To(Equal("local_host"))
	}
}

var _ = Describe("sqlite populated rev 1 -> rev 31 forward migration and rollback", Label("integration"), func() {
	It("migrates a populated rev 1 database forward to rev 31 preserving projects, config, events, and owner invariants", func() {
		ctx := context.Background()
		prof, dbPath := buildDatabaseAtRevision(1)

		raw := openRawDB(dbPath)
		populateEra1Rows(raw)
		Expect(raw.Close()).To(Succeed())

		store := New(nil)
		state, closer, err := store.Prepare(ctx, prof)
		Expect(err).NotTo(HaveOccurred())
		Expect(state.Ready).To(BeTrue())
		Expect(closer()).To(Succeed())

		assertRev31Invariants(dbPath, prof.LibraryID, prof.ProfileID)

		after := openRawDB(dbPath)
		defer func() { _ = after.Close() }()
		assertEraPreservation(after, 1, "", true)
		var owner string
		Expect(after.QueryRowContext(ctx, "SELECT principal_id FROM auth_owner WHERE singleton=1").Scan(&owner)).To(Succeed())
		Expect(owner).NotTo(BeEmpty())
	})

	It("rolls back a mid-migration fault cleanly leaving rev 15 data intact and succeeds on retry", func() {
		ctx := context.Background()
		prof, dbPath := buildDatabaseAtRevision(15)

		raw := openRawDB(dbPath)
		populateEra1Rows(raw)
		objHash := populateEra2Rows(raw, prof.DataDir)
		populateEra9References(raw)
		populateEra11OwnerRecords(raw)
		populateEra12Lifecycle(raw)
		populateEra15Provider(raw)
		Expect(raw.Close()).To(Succeed())

		injected := errors.New("injected migration commit failure")
		store := New(func(b Boundary) error {
			if b == BeforeMigrationCommit {
				return injected
			}
			return nil
		})
		_, _, err := store.Prepare(ctx, prof)
		Expect(err).To(MatchError(injected))

		// Verify DB remained cleanly at rev 15 with all populated records untouched.
		checkDB := openRawDB(dbPath)
		var rev, userVer int
		Expect(checkDB.QueryRowContext(ctx, "SELECT schema_revision FROM libraries WHERE singleton=1").Scan(&rev)).To(Succeed())
		Expect(rev).To(Equal(15))
		Expect(checkDB.QueryRowContext(ctx, "PRAGMA user_version").Scan(&userVer)).To(Succeed())
		Expect(userVer).To(Equal(15))
		assertEraPreservation(checkDB, 15, objHash, false)
		Expect(checkDB.Close()).To(Succeed())

		// Retry after clearing fault migrates cleanly to rev 31 preserving all rows.
		retryStore := New(nil)
		state, closer, err := retryStore.Prepare(ctx, prof)
		Expect(err).NotTo(HaveOccurred())
		Expect(state.Ready).To(BeTrue())
		Expect(closer()).To(Succeed())

		assertRev31Invariants(dbPath, prof.LibraryID, prof.ProfileID)
		after := openRawDB(dbPath)
		defer func() { _ = after.Close() }()
		assertEraPreservation(after, 15, objHash, true)
	})

	It("preserves full populated domain state across rev 12 -> rev 31 including lifecycle_plans reconstruction", func() {
		ctx := context.Background()
		prof, dbPath := buildDatabaseAtRevision(12)

		raw := openRawDB(dbPath)
		populateEra1Rows(raw)
		objHash := populateEra2Rows(raw, prof.DataDir)
		populateEra9References(raw)
		populateEra11OwnerRecords(raw)
		populateEra12Lifecycle(raw)
		Expect(raw.Close()).To(Succeed())

		store := New(nil)
		state, closer, err := store.Prepare(ctx, prof)
		Expect(err).NotTo(HaveOccurred())
		Expect(state.Ready).To(BeTrue())
		Expect(closer()).To(Succeed())

		assertRev31Invariants(dbPath, prof.LibraryID, prof.ProfileID)

		after := openRawDB(dbPath)
		defer func() { _ = after.Close() }()
		assertEraPreservation(after, 12, objHash, true)
	})
})

var _ = Describe("sqlite multi-era populated rev 1 -> rev 31 migration soak", Label("integration", "deploy"), func() {
	DescribeTable("migrates populated database from every historical checkpoint revision cleanly to rev 31",
		func(startRev int) {
			ctx := context.Background()
			prof, dbPath := buildDatabaseAtRevision(startRev)

			raw := openRawDB(dbPath)
			populateEra1Rows(raw)
			var objHash string
			if startRev >= 2 {
				objHash = populateEra2Rows(raw, prof.DataDir)
			}
			if startRev >= 9 {
				populateEra9References(raw)
			}
			if startRev >= 11 {
				populateEra11OwnerRecords(raw)
			}
			if startRev >= 12 {
				populateEra12Lifecycle(raw)
			}
			if startRev >= 15 {
				populateEra15Provider(raw)
			}
			if startRev >= 28 {
				populateEra28SchedulesAndLegacyReceipts(raw)
			}
			if startRev >= 29 {
				populateEra29Retention(raw)
			}
			if startRev >= 30 {
				populateEra30CockpitAudit(raw)
			}
			Expect(raw.Close()).To(Succeed())

			store := New(nil)
			state, closer, err := store.Prepare(ctx, prof)
			Expect(err).NotTo(HaveOccurred(), "Prepare failed from rev %d", startRev)
			Expect(state.Ready).To(BeTrue())
			Expect(closer()).To(Succeed())

			assertRev31Invariants(dbPath, prof.LibraryID, prof.ProfileID)

			after := openRawDB(dbPath)
			defer func() { _ = after.Close() }()
			assertEraPreservation(after, startRev, objHash, true)
		},
		Entry("rev 1 -> 31", 1),
		Entry("rev 2 -> 31", 2),
		Entry("rev 3 -> 31", 3),
		Entry("rev 4 -> 31", 4),
		Entry("rev 5 -> 31", 5),
		Entry("rev 8 -> 31", 8),
		Entry("rev 9 -> 31", 9),
		Entry("rev 10 -> 31", 10),
		Entry("rev 11 -> 31", 11),
		Entry("rev 12 -> 31", 12),
		Entry("rev 13 -> 31", 13),
		Entry("rev 14 -> 31", 14),
		Entry("rev 15 -> 31", 15),
		Entry("rev 18 -> 31", 18),
		Entry("rev 20 -> 31", 20),
		Entry("rev 25 -> 31", 25),
		Entry("rev 28 -> 31", 28),
		Entry("rev 29 -> 31", 29),
		Entry("rev 30 -> 31", 30),
	)
})
