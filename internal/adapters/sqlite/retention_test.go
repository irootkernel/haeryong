package sqlite

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/retention"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func bootstrapOwnerToken(s *Store) (string, string) {
	GinkgoHelper()
	a := auth.New(s)
	pair, err := a.CreatePairing(ctx, "http://127.0.0.1:9270", "retention owner", "sqlite-test")
	Expect(err).NotTo(HaveOccurred())
	opID, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	_, err = a.BootstrapDecide(ctx, domain.PairingDecision{ID: pair.ID, Code: pair.Code, Origin: pair.Origin, ETag: pair.ETag, OperationID: opID, Action: "approve"})
	Expect(err).NotTo(HaveOccurred())
	polled, err := a.Poll(ctx, pair.ID, pair.PollingSecret, pair.Origin)
	Expect(err).NotTo(HaveOccurred())
	return polled.Token, polled.Session.PrincipalID
}

func commitRetentionConfig(s *Store, cfgSvc *configuration.Service, token string, changes map[string]any) int64 {
	GinkgoHelper()
	cur, err := s.Configuration(ctx)
	Expect(err).NotTo(HaveOccurred())
	planOp, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	planResp, err := cfgSvc.Plan(ctx, token, planOp, configuration.PlanRequest{
		Scope:            configuration.Scope{Kind: "library"},
		ExpectedRevision: cur.Revision,
		Changes:          changes,
	})
	Expect(err).NotTo(HaveOccurred())
	var plan struct {
		PlanID string `json:"plan_id"`
	}
	Expect(json.Unmarshal(planResp.Body, &plan)).To(Succeed())
	commitResp, err := cfgSvc.Commit(ctx, token, plan.PlanID, plan.PlanID, configuration.CommitRequest{
		ExpectedRevision: cur.Revision,
		Confirmed:        true,
	})
	Expect(err).NotTo(HaveOccurred())
	var committed struct {
		ConfigRevision int64 `json:"config_revision"`
	}
	Expect(json.Unmarshal(commitResp.Body, &committed)).To(Succeed())
	return committed.ConfigRevision
}

func seedTrashedDoc(s *Store, docID, versionID string, trashedAt time.Time) int64 {
	GinkgoHelper()
	h, err := s.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	var rev int64
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.CreateDocument(domain.Document{ID: docID, ProjectID: h.Library.UnfiledProjectID, Title: docID}); err != nil {
			return err
		}
		setID := "set-" + docID
		if err := tx.CreateContentSet(setID, digest([]byte(docID))); err != nil {
			return err
		}
		if err := tx.SealContentSet(setID); err != nil {
			return err
		}
		if err := tx.PutVersion(domain.Version{ID: versionID, DocumentID: docID, ContentSetID: setID, Title: docID, ViewerProfile: "html_js_v1", SourceBasis: "unverified"}); err != nil {
			return err
		}
		if err := tx.PublishVersion(versionID, 1); err != nil {
			return err
		}
		wt := tx.(*writeTx)
		stamp := trashedAt.UTC().Round(0).Format(time.RFC3339Nano)
		if err := wt.exec(`UPDATE jobs SET state='completed',finished_at=?,revision=revision+1 WHERE job_id IN (SELECT job_id FROM derived_work WHERE version_id=?)`, stamp, versionID); err != nil {
			return err
		}
		if err := wt.exec(`UPDATE documents SET lifecycle='trash',previous_lifecycle='active',trashed_at=?,revision=revision+1,trash_generation=trash_generation+1 WHERE document_id=?`, stamp, docID); err != nil {
			return err
		}
		doc, err := tx.Document(docID)
		if err != nil {
			return err
		}
		rev = doc.Revision
		return nil
	})).To(Succeed())
	return rev
}

var _ = Describe("T00905 SQLite Retention Persistence, Migration, Trimming & Clock Safeguards", Label("persistence"), func() {
	It("T00905-P1 revision 28->29 upgrade backfills legacy confirmed receipt and blocks unconfirmed out-of-band edits", func() {
		_, writer := profile(GinkgoT())
		dbPath := filepath.Join(writer.Profile.DataDir, "storage", "library.sqlite")
		f, err := os.OpenFile(dbPath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		Expect(err).NotTo(HaveOccurred())
		Expect(f.Close()).To(Succeed())

		uri := url.URL{Scheme: "file", Path: dbPath}
		db, err := sql.Open("sqlite", uri.String())
		Expect(err).NotTo(HaveOccurred())
		db.SetMaxOpenConns(1)
		_, err = db.Exec(`PRAGMA foreign_keys=ON;PRAGMA journal_mode=WAL;PRAGMA synchronous=FULL;`)
		Expect(err).NotTo(HaveOccurred())

		tx, err := db.Begin()
		Expect(err).NotTo(HaveOccurred())
		for i, m := range migrations[:28] {
			_, err = tx.Exec(m)
			Expect(err).NotTo(HaveOccurred())
			_, err = tx.Exec(`INSERT INTO schema_migrations VALUES(?,?,?)`, i+1, digest([]byte(m)), nowStamp())
			Expect(err).NotTo(HaveOccurred())
		}
		ownerID, _ := service.NewID()
		unfiledID, _ := service.NewID()
		rtGen, _ := service.NewID()
		streamEpoch, _ := service.NewID()
		_, err = tx.Exec(`INSERT INTO libraries VALUES(1,?,?,28,?,?,?,?)`, writer.Profile.LibraryID, writer.Profile.ProfileID, rtGen, streamEpoch, "00000000-0000-4000-8000-000000000000", unfiledID)
		Expect(err).NotTo(HaveOccurred())
		_, err = tx.Exec(`INSERT INTO projects(project_id,name,lifecycle,revision,permissions_revision) VALUES(?,'Unfiled','active',1,1)`, unfiledID)
		Expect(err).NotTo(HaveOccurred())
		_, err = tx.Exec(`INSERT INTO auth_owner VALUES(1,?)`, ownerID)
		Expect(err).NotTo(HaveOccurred())

		cfgRev1 := app.DefaultConfiguration()
		_, err = tx.Exec(`INSERT INTO config_revisions VALUES(1,?,'bootstrap',?)`, cfgRev1, "2026-11-01T00:00:00Z")
		Expect(err).NotTo(HaveOccurred())

		var cfgMap map[string]any
		Expect(json.Unmarshal(cfgRev1, &cfgMap)).To(Succeed())
		cfgMap["retention"].(map[string]any)["auto_purge_enabled"] = true
		cfgMap["retention"].(map[string]any)["trash"] = "7d"
		cfgRev2, _ := json.Marshal(cfgMap)
		_, err = tx.Exec(`INSERT INTO config_revisions VALUES(2,?,?,?)`, cfgRev2, ownerID, "2026-11-10T00:00:00Z")
		Expect(err).NotTo(HaveOccurred())

		planID, _ := service.NewID()
		opID, _ := service.NewID()
		_, err = tx.Exec(`INSERT INTO configuration_plans(plan_id,principal_id,base_revision,expires_at,value) VALUES(?,?,?,?,?)`,
			planID, ownerID, 1, "2026-11-11T00:00:00Z", []byte(`{}`))
		Expect(err).NotTo(HaveOccurred())
		origReq, _ := json.Marshal(domain.Request{
			Method: "POST",
			Target: "/api/v1/configuration/plans/" + planID + "/commit",
			Body:   []byte(`{"expected_config_revision":1,"confirmed":true}`),
		})
		resBody, _ := json.Marshal(domain.Response{
			Status: 200,
			Body:   jsonBytes(map[string]any{"plan_id": planID, "config_revision": 2}),
		})
		_, err = tx.Exec(`INSERT INTO operation_receipts(principal_id,operation_id,request_fingerprint,original_request,normalization_context,state,original_status,result) VALUES(?,?,?,?,?,?,?,?)`,
			ownerID, opID, digest(origReq), origReq, []byte(`{}`), "completed", 200, resBody)
		Expect(err).NotTo(HaveOccurred())

		// Legacy pre-29 completed job and event (both will have NULL finished_at/created_at after upgrade)
		legacyJobID, _ := service.NewID()
		_, err = tx.Exec(`INSERT INTO jobs(job_id,kind,state,attempt_generation,cancel_requested,scope,config_revision,permissions_revisions,revision) VALUES(?,'lifecycle','completed',1,0,'{}',1,'{}',1)`, legacyJobID)
		Expect(err).NotTo(HaveOccurred())
		_, err = tx.Exec(`INSERT INTO events(stream_epoch,resource_kind,resource_id,kind,revision,body) VALUES(?,'document','legacy-doc','document.updated',1,'{}')`, streamEpoch)
		Expect(err).NotTo(HaveOccurred())

		_, err = tx.Exec(`PRAGMA user_version=28`)
		Expect(err).NotTo(HaveOccurred())
		Expect(tx.Commit()).To(Succeed())
		Expect(db.Close()).To(Succeed())

		// Open the current store, applying revision 29 and its legacy confirmation backfill.
		s := openStore(GinkgoT(), writer, nil)
		h, err := s.Health(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(h.Library.SchemaRevision).To(Equal(SchemaRevision))

		var eval domain.ConfirmedRetentionEvaluation
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var err error
			eval, err = tx.ConfirmedRetentionPolicy()
			return err
		})).To(Succeed())
		Expect(eval.ConfigRevision).To(Equal(int64(2)))
		Expect(eval.OwnerConfirmed).To(BeTrue())
		Expect(eval.Authorized).To(BeTrue())
		Expect(eval.Policy.AutoPurgeEnabled).To(BeTrue())

		// Out-of-band unconfirmed config revision 3 must be refused!
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			return tx.SetConfiguration(domain.Configuration{Value: cfgRev2, Actor: ownerID}, 2)
		})).To(Succeed())
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var err error
			eval, err = tx.ConfirmedRetentionPolicy()
			return err
		})).To(Succeed())
		Expect(eval.ConfigRevision).To(Equal(int64(3)))
		Expect(eval.OwnerConfirmed).To(BeFalse())
		Expect(eval.Authorized).To(BeFalse())
		Expect(eval.Reason).To(Equal("owner_confirmation_required"))

		// Verify legacy NULL timestamps are conserved (never aged by diagnostic trim)
		var evDeleted int64
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var err error
			evDeleted, _, err = tx.TrimDiagnosticEventsPrefix(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC), 64)
			return err
		})).To(Succeed())
		Expect(evDeleted).To(Equal(int64(0)))
	})

	It("T00905-P2 timed Trash purge honors blockers, CAS, live duration lengthening, detail trim preserving unknown keys, and zero-gap event prefix trim", func() {
		_, writer := profile(GinkgoT())
		s := openStore(GinkgoT(), writer, nil)
		baseTime := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		clk := retention.NewFakeClock(baseTime)
		s.SetClock(clk)

		token, _ := bootstrapOwnerToken(s)
		cfgSvc := configuration.New(s, auth.New(s), nil)
		rev := commitRetentionConfig(s, cfgSvc, token, map[string]any{
			"retention": map[string]any{
				"auto_purge_enabled":   true,
				"trash":                "7d",
				"backups":              "indefinite",
				"completed_job_detail": "1d",
				"diagnostic_data":      "1d",
			},
		})

		// 1. Seed expired trashed doc, recent trashed doc, future-timestamp trashed doc, and blocked trashed doc (active draft)
		expiredRev := seedTrashedDoc(s, "doc-expired", "ver-expired", baseTime.Add(-10*24*time.Hour))
		recentRev := seedTrashedDoc(s, "doc-recent", "ver-recent", baseTime.Add(-2*24*time.Hour))
		futureRev := seedTrashedDoc(s, "doc-future", "ver-future", baseTime.Add(2*time.Hour))
		blockedRev := seedTrashedDoc(s, "doc-blocked", "ver-blocked", baseTime.Add(-10*24*time.Hour))

		// Attach active draft to doc-blocked
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			h, _ := tx.Library()
			draftJobID, _ := service.NewID()
			if err := tx.CreateJob(domain.Job{ID: draftJobID, Kind: "generation", Scope: jsonBytes(map[string]any{"kind": "draft"}), ConfigRevision: rev}); err != nil {
				return err
			}
			wt := tx.(*writeTx)
			Expect(wt.exec(`UPDATE jobs SET state='completed',finished_at=?,revision=revision+1 WHERE job_id=?`, baseTime.Format(time.RFC3339Nano), draftJobID)).To(Succeed())
			draftVal, _ := json.Marshal(map[string]any{"document_id": "doc-blocked", "base_version_id": "ver-blocked"})
			return wt.exec(`INSERT INTO drafts(draft_id,project_id,document_id,job_id,state,revision,value) VALUES('draft-block',?,?,?,'ready',1,?)`, h.UnfiledProjectID, "doc-blocked", draftJobID, draftVal)
		})).To(Succeed())

		cutoff := baseTime.Add(-7 * 24 * time.Hour)

		// Recent doc under unchanged 7d policy returns within_retention_window (NOT duration_lengthened_ineligible!)
		_, started, reason, err := func() (domain.PurgeIntent, bool, string, error) {
			var intent domain.PurgeIntent
			var ok bool
			var r string
			e := s.Write(ctx, func(tx app.WriteTx) error {
				var err error
				intent, ok, r, err = tx.StartTimedTrashPurge("doc-recent", recentRev, "", 0, rev, cutoff, baseTime)
				return err
			})
			return intent, ok, r, e
		}()
		Expect(err).NotTo(HaveOccurred())
		Expect(started).To(BeFalse())
		Expect(reason).To(Equal("within_retention_window"))

		// Duration lengthened mid-sweep (was eligible under initial 1d cutoff, ineligible under live 7d) -> duration_lengthened_ineligible!
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			_, ok, r, err := tx.StartTimedTrashPurge("doc-recent", recentRev, "", 0, rev, baseTime.Add(-24*time.Hour), baseTime)
			Expect(err).NotTo(HaveOccurred())
			Expect(ok).To(BeFalse())
			Expect(r).To(Equal("duration_lengthened_ineligible"))
			return nil
		})).To(Succeed())

		// Future timestamp rejected
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			_, ok, r, err := tx.StartTimedTrashPurge("doc-future", futureRev, "", 0, rev, cutoff, baseTime)
			Expect(err).NotTo(HaveOccurred())
			Expect(ok).To(BeFalse())
			Expect(r).To(Equal("future_timestamp"))
			return nil
		})).To(Succeed())

		// Active draft blocker rejected
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			_, ok, r, err := tx.StartTimedTrashPurge("doc-blocked", blockedRev, "", 0, rev, cutoff, baseTime)
			Expect(err).NotTo(HaveOccurred())
			Expect(ok).To(BeFalse())
			Expect(r).To(Equal("active_draft_or_authoring_work"))
			return nil
		})).To(Succeed())

		// TE-T05-C1-E3: Provider outcome_unknown attempt, unresolved orphan, pending reconcile, and open check blockers preserve docs & receipts!
		seedProviderBlocked := func(docID, verID string) int64 {
			return seedTrashedDoc(s, docID, verID, baseTime.Add(-10*24*time.Hour))
		}
		unknownRev := seedProviderBlocked("doc-unknown-attempt", "ver-unknown-attempt")
		orphanRev := seedProviderBlocked("doc-orphan", "ver-orphan")
		reconcileRev := seedProviderBlocked("doc-reconcile", "ver-reconcile")
		checkRev := seedProviderBlocked("doc-check", "ver-check")
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			wt := tx.(*writeTx)
			stamp := baseTime.Format(time.RFC3339Nano)
			// 1) outcome_unknown provider attempt
			attJobID, _ := service.NewID()
			if err := tx.CreateJob(domain.Job{ID: attJobID, Kind: "generation", Scope: jsonBytes(map[string]any{"target": map[string]any{"document_id": "doc-unknown-attempt", "version_id": "ver-unknown-attempt"}}), ConfigRevision: rev}); err != nil {
				return err
			}
			if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,may_have_dispatched,request_sha256) VALUES('att-unk',?,1,1,'outcome_unknown','rt-test',1,'sha-unk')`, attJobID); err != nil {
				return err
			}
			// 2) unresolved provider orphan
			orphanVal := jsonBytes(map[string]any{"attempt_id": "orp-1", "state": "outcome_unknown", "target": map[string]any{"document_id": "doc-orphan", "version_id": "ver-orphan"}})
			if err := wt.exec(`INSERT INTO provider_orphans(attempt_id,request_sha256,state,value) VALUES('orp-1','sha-orp-1','outcome_unknown',?)`, orphanVal); err != nil {
				return err
			}
			// 3) pending provider reconcile intent
			recJobID, _ := service.NewID()
			if err := tx.CreateJob(domain.Job{ID: recJobID, Kind: "generation", Scope: jsonBytes(map[string]any{"target": map[string]any{"document_id": "doc-reconcile", "version_id": "ver-reconcile"}}), ConfigRevision: rev}); err != nil {
				return err
			}
			if err := wt.exec(`UPDATE jobs SET state='completed',finished_at=? WHERE job_id=?`, stamp, recJobID); err != nil {
				return err
			}
			if err := wt.exec(`INSERT INTO provider_orphans(attempt_id,request_sha256,state,value) VALUES('att-r','sha-rec','outcome_unknown','{"state":"outcome_unknown"}')`); err != nil {
				return err
			}
			if err := wt.exec(`INSERT INTO provider_reconcile_intents(job_id,attempt_id,ledger_attempt_id,orphan_attempt_id,state,runtime_generation) VALUES(?,'att-r',NULL,'att-r','pending','')`, recJobID); err != nil {
				return err
			}
			// 4) active source_capture
			hLib, _ := tx.Library()
			authSt, _ := tx.AuthState()
			return wt.exec(`INSERT INTO source_captures(capture_id,principal_id,project_id,target_set_id,state,requested_selection,config_revision,permissions_revision,captured_at,operation_id) VALUES('cap-1',?,?,'ts-1','capturing',?,1,1,?,'op-cap-1')`, authSt.OwnerID, hLib.UnfiledProjectID, jsonBytes(map[string]any{"document_id": "doc-check", "version_id": "ver-check"}), stamp)
		})).To(Succeed())

		for _, tc := range []struct {
			docID, expected string
			docRev          int64
		}{
			{"doc-unknown-attempt", "active_or_unknown_provider_attempt", unknownRev},
			{"doc-orphan", "unresolved_provider_orphan", orphanRev},
			{"doc-reconcile", "pending_provider_reconcile", reconcileRev},
			{"doc-check", "active_check_or_source_capture", checkRev},
		} {
			Expect(s.Write(ctx, func(tx app.WriteTx) error {
				_, ok, r, err := tx.StartTimedTrashPurge(tc.docID, tc.docRev, "", 0, rev, cutoff, baseTime)
				Expect(err).NotTo(HaveOccurred())
				Expect(ok).To(BeFalse())
				Expect(r).To(Equal(tc.expected))
				return nil
			})).To(Succeed())
		}

		// Wrong revision CAS mismatch rejected
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			_, ok, r, err := tx.StartTimedTrashPurge("doc-expired", expiredRev+99, "", 0, rev, cutoff, baseTime)
			Expect(err).NotTo(HaveOccurred())
			Expect(ok).To(BeFalse())
			Expect(r).To(Equal("document_revision_changed"))
			return nil
		})).To(Succeed())

		// Valid expired doc succeeds via CAS and reserves purged_versions + creates child lifecycle job
		var admitted domain.PurgeIntent
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var ok bool
			var r string
			var err error
			admitted, ok, r, err = tx.StartTimedTrashPurge("doc-expired", expiredRev, "", 0, rev, cutoff, baseTime)
			Expect(err).NotTo(HaveOccurred())
			Expect(ok).To(BeTrue(), "unexpected reject reason: %s", r)
			return nil
		})).To(Succeed())
		Expect(admitted.Origin).To(Equal("timed_retention"))
		Expect(admitted.JobID).NotTo(BeEmpty())

		// Second admission on same doc sees not_in_trash
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			_, ok, r, err := tx.StartTimedTrashPurge("doc-expired", expiredRev+1, "", 0, rev, cutoff, baseTime)
			Expect(err).NotTo(HaveOccurred())
			Expect(ok).To(BeFalse())
			Expect(r).To(Equal("not_in_trash"))
			tomb, err := tx.TombstonedVersion("ver-expired")
			Expect(err).NotTo(HaveOccurred())
			Expect(tomb).To(BeTrue())
			return nil
		})).To(Succeed())

		// 2. Completed sweep detail trim removes ONLY stage_cursor & batch_trace and preserves unknown keys!
		oldRunID, _ := service.NewID()
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			h, _ := tx.Library()
			if err := tx.CreateJob(domain.Job{ID: oldRunID, Kind: "lifecycle", Scope: jsonBytes(map[string]any{"kind": "retention_sweep"}), ConfigRevision: rev}); err != nil {
				return err
			}
			wt := tx.(*writeTx)
			oldStamp := baseTime.Add(-3 * 24 * time.Hour).Format(time.RFC3339Nano)
			if err := wt.exec(`UPDATE jobs SET state='completed',finished_at=?,revision=revision+1 WHERE job_id=?`, oldStamp, oldRunID); err != nil {
				return err
			}
			cursor := jsonBytes(map[string]any{
				"stage":           "complete",
				"stage_cursor":    "doc-123",
				"batch_trace":     []string{"b1", "b2"},
				"custom_preserve": "must-survive",
			})
			return wt.exec(`INSERT INTO retention_runs(job_id,runtime_generation,config_revision,owner_id,trigger_kind,stage,active_slot,pause_reason,cursor_json,summary_json,started_at,updated_at,finished_at) VALUES(?,?,?,?,?,'complete',NULL,'',?,'{}',?,?,?)`,
				oldRunID, h.RuntimeGeneration, rev, "owner", "scheduled", cursor, oldStamp, oldStamp, oldStamp)
		})).To(Succeed())

		var trimmed []string
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var err error
			trimmed, err = tx.TrimCompletedRetentionRunDetail(baseTime.Add(-24*time.Hour), baseTime, 64)
			return err
		})).To(Succeed())
		Expect(trimmed).To(ConsistOf(oldRunID))

		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var raw []byte
			Expect(tx.(*writeTx).tx.QueryRowContext(ctx, `SELECT cursor_json FROM retention_runs WHERE job_id=?`, oldRunID).Scan(&raw)).To(Succeed())
			var obj map[string]any
			Expect(json.Unmarshal(raw, &obj)).To(Succeed())
			Expect(obj).NotTo(HaveKey("stage_cursor"))
			Expect(obj).NotTo(HaveKey("batch_trace"))
			Expect(obj["custom_preserve"]).To(Equal("must-survive"))
			Expect(obj["stage"]).To(Equal("complete"))
			return nil
		})).To(Succeed())

		// 3. Diagnostic event prefix trim stops at first ineligible row (zero sequence gaps!)
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			wt := tx.(*writeTx)
			// Mark first two existing events old, leave newer events at baseTime
			oldStamp := baseTime.Add(-3 * 24 * time.Hour).Format(time.RFC3339Nano)
			Expect(wt.exec(`UPDATE events SET created_at=? WHERE sequence IN (1, 2)`, oldStamp)).To(Succeed())
			Expect(wt.exec(`UPDATE events SET created_at=? WHERE sequence > 2`, baseTime.Format(time.RFC3339Nano))).To(Succeed())
			return nil
		})).To(Succeed())

		var evDeleted, lastSeq int64
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var err error
			evDeleted, lastSeq, err = tx.TrimDiagnosticEventsPrefix(baseTime.Add(-24*time.Hour), baseTime, 64)
			return err
		})).To(Succeed())
		Expect(evDeleted).To(Equal(int64(2)))
		Expect(lastSeq).To(Equal(int64(2)))

		// Verify remaining event sequences are strictly contiguous (no holes)
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			rows, err := tx.(*writeTx).tx.QueryContext(ctx, `SELECT sequence FROM events ORDER BY sequence ASC`)
			Expect(err).NotTo(HaveOccurred())
			defer rows.Close()
			var seqs []int64
			for rows.Next() {
				var sq int64
				Expect(rows.Scan(&sq)).To(Succeed())
				seqs = append(seqs, sq)
			}
			Expect(seqs).NotTo(BeEmpty())
			Expect(seqs[0]).To(Equal(int64(3)))
			for i := 1; i < len(seqs); i++ {
				Expect(seqs[i]).To(Equal(seqs[i-1] + 1))
			}
			return nil
		})).To(Succeed())
	})

	It("T00905-P3 clock anomaly pauses active sweep, requires explicit owner reconciliation with Idempotency-Key, and restored sweeps cannot be revived", func() {
		_, writer := profile(GinkgoT())
		s := openStore(GinkgoT(), writer, nil)
		t0 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		clk := retention.NewFakeClock(t0)
		s.SetClock(clk)

		authSvc := auth.New(s)
		token, _ := bootstrapOwnerToken(s)
		cfgSvc := configuration.New(s, authSvc, nil)
		rev := commitRetentionConfig(s, cfgSvc, token, map[string]any{
			"retention": map[string]any{
				"auto_purge_enabled":   true,
				"trash":                "7d",
				"backups":              "indefinite",
				"completed_job_detail": "30d",
				"diagnostic_data":      "30d",
			},
		})

		coord := retention.New(s, authSvc, nil, nil, clk)
		coord.PollInterval = 0

		// Seed an aged trashed doc so scheduled AdmitSweep admits a real sweep
		seedTrashedDoc(s, "doc-clock-sweep", "ver-clock-sweep", t0.Add(-10*24*time.Hour))

		// Initial healthy clock observation
		paused, _, err := coord.EvaluateClock(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(paused).To(BeFalse())

		// Admit a running sweep, then trigger a backward wall-clock jump!
		jobID, err := coord.AdmitSweep(ctx, "scheduled")
		Expect(err).NotTo(HaveOccurred())
		Expect(jobID).NotTo(BeEmpty())

		// Backward wall jump never moves last_observed_wall_at backward and never accelerates expiry
		clk.JumpWall(-2 * time.Hour)
		paused, _, err = coord.EvaluateClock(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(paused).To(BeFalse())
		stBack, err := coord.Status(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(stBack.Clock.LastObservedWallAt).To(Equal(t0.Format(time.RFC3339Nano)))

		// Forward wall jump exceeding 15m tolerance pauses active sweep with suspected_forward_clock_jump!
		clk.JumpWall(4 * time.Hour)
		paused, reason, err := coord.EvaluateClock(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(paused).To(BeTrue())
		Expect(reason).To(Equal("suspected_forward_clock_jump"))

		// Status exposes clock anomaly + paused active slot even if owner disables auto_purge_enabled
		revDisabled := commitRetentionConfig(s, cfgSvc, token, map[string]any{
			"retention": map[string]any{"auto_purge_enabled": false},
		})
		status, err := coord.Status(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(status.Clock.Paused).To(BeTrue())
		Expect(status.ActiveJobID).NotTo(BeNil())
		Expect(*status.ActiveJobID).To(Equal(jobID))
		Expect(status.ActiveJobState).NotTo(BeNil())
		Expect(*status.ActiveJobState).To(Equal("paused"))

		// Missing Idempotency-Key -> ErrIdempotencyRequired (HTTP 428)
		_, err = coord.ReconcileClock(ctx, token, "", retention.ReconcileClockRequest{ExpectedConfigRevision: revDisabled, Confirmed: true})
		Expect(err).To(MatchError(retention.ErrIdempotencyRequired))

		// Wrong config revision -> ErrPrecondition
		_, err = coord.ReconcileClock(ctx, token, "11111111-1111-4111-8111-111111111111", retention.ReconcileClockRequest{ExpectedConfigRevision: rev, Confirmed: true})
		Expect(err).To(MatchError(domain.ErrPrecondition))

		// Valid owner reconciliation clears pause, disposes paused run to cancelled, returns real disposed_runs=1,
		// and replays cleanly on same key WITHOUT resetting the process clock baseline!
		opKey := "11111111-1111-4111-8111-111111111112"
		r1, err := coord.ReconcileClock(ctx, token, opKey, retention.ReconcileClockRequest{ExpectedConfigRevision: revDisabled, Confirmed: true})
		Expect(err).NotTo(HaveOccurred())
		Expect(r1.Status).To(Equal(200))
		var recResp struct {
			Reconciled     bool   `json:"reconciled"`
			WasPaused      bool   `json:"was_paused"`
			ConfigRevision int64  `json:"config_revision"`
			ReconciledAt   string `json:"reconciled_at"`
			ReconciledBy   string `json:"reconciled_by"`
			ClockPaused    bool   `json:"clock_paused"`
			DisposedRuns   int    `json:"disposed_runs"`
			OperationID    string `json:"operation_id"`
		}
		Expect(json.Unmarshal(r1.Body, &recResp)).To(Succeed())
		Expect(recResp.Reconciled).To(BeTrue())
		Expect(recResp.WasPaused).To(BeTrue())
		Expect(recResp.ClockPaused).To(BeFalse())
		Expect(recResp.DisposedRuns).To(Equal(1))
		Expect(recResp.OperationID).To(Equal(opKey))

		// Re-enable auto_purge_enabled, jump clock +2h, then replay opKey -> replay must NOT reset clock baseline!
		commitRetentionConfig(s, cfgSvc, token, map[string]any{"retention": map[string]any{"auto_purge_enabled": true}})
		clk.JumpWall(2 * time.Hour)
		r2, err := coord.ReconcileClock(ctx, token, opKey, retention.ReconcileClockRequest{ExpectedConfigRevision: revDisabled, Confirmed: true})
		Expect(err).NotTo(HaveOccurred())
		Expect(r2.Body).To(Equal(r1.Body))
		// Because replay did NOT reset baseline, EvaluateClock still catches the +2h jump!
		pausedAfterReplay, reasonAfterReplay, err := coord.EvaluateClock(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(pausedAfterReplay).To(BeTrue())
		Expect(reasonAfterReplay).To(Equal("suspected_forward_clock_jump"))

		// Verify job is cancelled
		j, err := s.Job(ctx, jobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(j.State).To(Equal("cancelled"))

		// TE-T05-C1-E4: Real ProtectRestoredDatabase pauses active sweep & expiring copy_sets, clears clock baseline,
		// rejects reviving sweep in ReviewRecovery, and disposes it to cancelled with restored_non_revival audit!
		restoredJobID, _ := service.NewID()
		expiringSetID, _ := service.NewID()
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			h, _ := tx.Library()
			owner, _ := tx.AuthState()
			if err := tx.CreateJob(domain.Job{ID: restoredJobID, Kind: "lifecycle", Scope: jsonBytes(map[string]any{"lifecycle_kind": "retention_sweep"}), ConfigRevision: revDisabled}); err != nil {
				return err
			}
			slot := 1
			stamp := clk.WallNow().Format(time.RFC3339Nano)
			if err := tx.UpdateRetentionRun(domain.RetentionRun{}); err == nil {
				// no-op
			}
			wt := tx.(*writeTx)
			if err := wt.exec(`INSERT INTO retention_runs(job_id,runtime_generation,config_revision,owner_id,trigger_kind,stage,active_slot,pause_reason,cursor_json,summary_json,started_at,updated_at) VALUES(?,?,?,?,?,'trash',?, '', '{}','{}',?,?)`,
				restoredJobID, h.RuntimeGeneration, revDisabled, owner.OwnerID, "scheduled", slot, stamp, stamp); err != nil {
				return err
			}
			return tx.PutCopySet(domain.CopySet{
				ID:        expiringSetID,
				Kind:      "backup",
				Stage:     "expiring",
				LibraryID: h.ID,
				OwnerID:   owner.OwnerID,
				Runtime:   h.RuntimeGeneration,
			})
		})).To(Succeed())

		// Run real ProtectRestoredDatabase against library.sqlite
		curCfg, err := s.Configuration(ctx)
		Expect(err).NotTo(HaveOccurred())
		dbPath := filepath.Join(writer.Profile.DataDir, "storage", "library.sqlite")
		Expect(s.Close()).To(Succeed())
		_, err = ProtectRestoredDatabase(ctx, dbPath, writer.Profile, "plan-real-restore", curCfg.Value, func(map[string]any) error { return nil })
		Expect(err).NotTo(HaveOccurred())
		s = openStore(GinkgoT(), writer, nil)
		s.SetClock(clk)

		// Verify ProtectRestoredDatabase paused the active sweep with restored_paused, cleared clock baseline, and paused expiring copy_set!
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			rr, err := tx.RetentionRun(restoredJobID)
			Expect(err).NotTo(HaveOccurred())
			Expect(rr.PauseReason).To(Equal("restored_paused"))
			rj, err := tx.JobRow(restoredJobID)
			Expect(err).NotTo(HaveOccurred())
			Expect(rj.State).To(Equal("paused"))
			st, err := tx.RetentionState()
			Expect(err).NotTo(HaveOccurred())
			Expect(st.ClockAnomalyPaused).To(BeFalse())
			Expect(st.LastObservedWallAt).To(BeEmpty())
			cs, err := tx.CopySet(expiringSetID)
			Expect(err).NotTo(HaveOccurred())
			Expect(cs.Stage).To(Equal("restored_paused"))
			return nil
		})).To(Succeed())

		// Attempting to pass a retention_runs job in resume_cleanup_job_ids is rejected!
		err = s.Write(ctx, func(tx app.WriteTx) error {
			return tx.ReviewRecovery("plan-real-restore", []string{restoredJobID})
		})
		Expect(err).To(MatchError(domain.ErrTransition))

		// Valid ReviewRecovery with empty resume list disposes restored retention sweep to cancelled + audits restored_non_revival!
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			return tx.ReviewRecovery("plan-real-restore", nil)
		})).To(Succeed())

		var holdAfter *domain.RecoveryHold
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var e error
			holdAfter, e = tx.RecoveryHold()
			return e
		})).To(Succeed())
		Expect(holdAfter).NotTo(BeNil())
		Expect(holdAfter.State).To(Equal("reviewed"))

		rjAfter, err := s.Job(ctx, restoredJobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(rjAfter.State).To(Equal("cancelled"))

		var audits []domain.RetentionAuditEntry
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var err error
			audits, err = tx.RetentionAudit("clock", restoredJobID, "", "", 10)
			return err
		})).To(Succeed())
		Expect(audits).NotTo(BeEmpty())
		Expect(audits[0].Outcome).To(Equal("skipped"))
		Expect(audits[0].Reason).To(Equal("restored_non_revival"))
	})

	It("T00905-P4 enforces idle boundedness, BeforeCommit clock rollback, cross-restart >24h jump, action-time cancel/clock/policy cutpoints, outer pagination break, and complete-stage settlement", func() {
		_, writer := profile(GinkgoT())
		var failNextBeforeCommit bool
		s := openStore(GinkgoT(), writer, func(b Boundary) error {
			if b == BeforeCommit && failNextBeforeCommit {
				failNextBeforeCommit = false
				return errors.New("injected one-shot BeforeCommit clock failure")
			}
			return nil
		})
		t0 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		clk := retention.NewFakeClock(t0)
		s.SetClock(clk)

		authSvc := auth.New(s)
		token, _ := bootstrapOwnerToken(s)
		cfgSvc := configuration.New(s, authSvc, nil)

		// 1. TE-T05-C1-E1: Finite durations with auto_purge_enabled=false + elapsed time -> 0 sweeps, 0 purges!
		commitRetentionConfig(s, cfgSvc, token, map[string]any{
			"retention": map[string]any{
				"auto_purge_enabled":   false,
				"trash":                "1d",
				"backups":              "1d",
				"completed_job_detail": "1d",
				"diagnostic_data":      "1d",
			},
		})
		seedTrashedDoc(s, "doc-disabled-aged", "ver-disabled-aged", t0.Add(-10*24*time.Hour))
		coord := retention.New(s, authSvc, nil, nil, clk)
		coord.PollInterval = 0
		for i := 0; i < 5; i++ {
			clk.Advance(24 * time.Hour)
			Expect(coord.PollRetention(ctx)).To(Succeed())
		}
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			jobs, err := tx.Jobs()
			Expect(err).NotTo(HaveOccurred())
			for _, j := range jobs {
				Expect(j.Kind).NotTo(Equal("lifecycle"), "disabled policy must never admit a lifecycle sweep")
			}
			doc, err := tx.LifecycleDocument("doc-disabled-aged")
			Expect(err).NotTo(HaveOccurred())
			Expect(doc.Lifecycle).To(Equal("trash"))
			return nil
		})).To(Succeed())

		// 2. TE-T05-C1-H1 & CO-T05-S2: Idle finite enabled library -> 10 polls create ZERO sweeps and ZERO skip audits!
		// First remove aged doc from trash (move to active) so library has 0 eligible items.
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			return tx.(*writeTx).exec(`UPDATE documents SET lifecycle='active',trashed_at=NULL WHERE document_id='doc-disabled-aged'`)
		})).To(Succeed())
		commitRetentionConfig(s, cfgSvc, token, map[string]any{
			"retention": map[string]any{
				"auto_purge_enabled":   true,
				"trash":                "7d",
				"backups":              "indefinite",
				"completed_job_detail": "indefinite",
				"diagnostic_data":      "indefinite",
			},
		})
		for i := 0; i < 10; i++ {
			clk.Advance(time.Second)
			Expect(coord.PollRetention(ctx)).To(Succeed())
		}
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var runCount, auditCount int
			Expect(tx.(*writeTx).tx.QueryRowContext(ctx, `SELECT count(*) FROM retention_runs`).Scan(&runCount)).To(Succeed())
			Expect(tx.(*writeTx).tx.QueryRowContext(ctx, `SELECT count(*) FROM retention_audit`).Scan(&auditCount)).To(Succeed())
			Expect(runCount).To(Equal(0), "idle enabled policy must admit zero sweeps")
			Expect(auditCount).To(Equal(0), "idle enabled policy must emit zero duplicate skip audits")
			return nil
		})).To(Succeed())

		// 3. R1 BeforeCommit clock rollback: one-shot BeforeCommit failure on forward jump MUST NOT advance in-memory baseline;
		//    the next retry MUST detect the exact same jump and pause without admitting any sweep!
		seedTrashedDoc(s, "doc-jump-victim", "ver-jump-victim", clk.WallNow().Add(-10*24*time.Hour))
		clk.JumpWall(2 * time.Hour)
		failNextBeforeCommit = true
		_, _, err := coord.EvaluateClock(ctx)
		Expect(err).To(HaveOccurred())
		// DB rolled back: not paused yet
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			st, err := tx.RetentionState()
			Expect(err).NotTo(HaveOccurred())
			Expect(st.ClockAnomalyPaused).To(BeFalse())
			return nil
		})).To(Succeed())
		// Retry PollRetention: MUST still detect the same +2h jump and pause with zero sweep admission!
		Expect(coord.PollRetention(ctx)).To(Succeed())
		stAfterRetry, err := coord.Status(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(stAfterRetry.Clock.Paused).To(BeTrue())
		Expect(stAfterRetry.Clock.Reason).To(Equal("suspected_forward_clock_jump"))
		Expect(stAfterRetry.ActiveJobID).To(BeNil())

		// Reconcile clock cleanly
		reconcileOp, _ := service.NewID()
		_, err = coord.ReconcileClock(ctx, token, reconcileOp, retention.ReconcileClockRequest{
			ExpectedConfigRevision: stAfterRetry.ConfigRevision,
			Confirmed:              true,
		})
		Expect(err).NotTo(HaveOccurred())

		// 4. Cross-restart >24h forward jump across Store close/reopen
		Expect(s.Close()).To(Succeed())
		s = openStore(GinkgoT(), writer, nil)
		s.SetClock(clk)
		authSvc = auth.New(s)
		cfgSvc = configuration.New(s, authSvc, nil)
		clk.JumpWall(26 * time.Hour)
		coordRestart := retention.New(s, authSvc, nil, nil, clk)
		coordRestart.PollInterval = 0
		pausedRestart, reasonRestart, err := coordRestart.EvaluateClock(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(pausedRestart).To(BeTrue())
		Expect(reasonRestart).To(Equal("suspected_forward_clock_jump_across_restart"))
		stRestart, err := coordRestart.Status(ctx)
		Expect(err).NotTo(HaveOccurred())
		reconcileOp2, _ := service.NewID()
		_, err = coordRestart.ReconcileClock(ctx, token, reconcileOp2, retention.ReconcileClockRequest{
			ExpectedConfigRevision: stRestart.ConfigRevision,
			Confirmed:              true,
		})
		Expect(err).NotTo(HaveOccurred())

		// 5. EE-T05-C1-R01 Action-time cancellation & clock-jump cutpoints before detail/diagnostic trim!
		commitRetentionConfig(s, cfgSvc, token, map[string]any{
			"retention": map[string]any{
				"auto_purge_enabled":   true,
				"trash":                "indefinite",
				"backups":              "indefinite",
				"completed_job_detail": "1d",
				"diagnostic_data":      "1d",
			},
		})
		// Seed an aged completed retention run with cursor_json to be trimmed
		agedRunID, _ := service.NewID()
		agedStamp := clk.WallNow().Add(-5 * 24 * time.Hour).Format(time.RFC3339Nano)
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			h, _ := tx.Library()
			if err := tx.CreateJob(domain.Job{ID: agedRunID, Kind: "lifecycle", Scope: jsonBytes(map[string]any{"lifecycle_kind": "retention_sweep"}), ConfigRevision: 1}); err != nil {
				return err
			}
			wt := tx.(*writeTx)
			Expect(wt.exec(`UPDATE jobs SET state='completed',finished_at=?,revision=revision+1 WHERE job_id=?`, agedStamp, agedRunID)).To(Succeed())
			return wt.exec(`INSERT INTO retention_runs(job_id,runtime_generation,config_revision,owner_id,trigger_kind,stage,active_slot,pause_reason,cursor_json,summary_json,started_at,updated_at,finished_at) VALUES(?,?,?,?,?,'complete',NULL,'',?,'{}',?,?,?)`,
				agedRunID, h.RuntimeGeneration, 1, "owner", "scheduled", jsonBytes(map[string]any{"stage_cursor": map[string]any{"stage": "complete"}, "batch_trace": []any{"t1"}}), agedStamp, agedStamp, agedStamp)
		})).To(Succeed())

		// (5a) Owner CancelJob right at detail_before_trim -> ZERO trim, job cancelled, stage NOT advanced!
		cancelSweepID, err := coordRestart.AdmitSweep(ctx, "scheduled")
		Expect(err).NotTo(HaveOccurred())
		Expect(cancelSweepID).NotTo(BeEmpty())
		coordRestart.Fault = func(stage string) error {
			if stage == "detail_before_trim" {
				return s.Write(ctx, func(tx app.WriteTx) error {
					_, err := tx.CancelJob(cancelSweepID)
					return err
				})
			}
			return nil
		}
		Expect(coordRestart.Process(ctx, cancelSweepID)).To(Succeed())
		coordRestart.Fault = nil
		cj, err := s.Job(ctx, cancelSweepID)
		Expect(err).NotTo(HaveOccurred())
		Expect(cj.State).To(Equal("cancelled"))
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			r, err := tx.RetentionRun(agedRunID)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(r.CursorJSON)).To(ContainSubstring("batch_trace"), "cancelled sweep must NOT trim completed detail")
			cr, err := tx.RetentionRun(cancelSweepID)
			Expect(err).NotTo(HaveOccurred())
			Expect(cr.Stage).NotTo(Equal("diagnostic_data"))
			return nil
		})).To(Succeed())

		// (5b) Forward clock jump >15m right at diagnostic_before_trim -> ZERO diagnostic trim, clock paused, stage NOT advanced!
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			return tx.(*writeTx).exec(`UPDATE events SET created_at=? WHERE sequence=1`, agedStamp)
		})).To(Succeed())
		clkSweepID, err := coordRestart.AdmitSweep(ctx, "scheduled")
		Expect(err).NotTo(HaveOccurred())
		Expect(clkSweepID).NotTo(BeEmpty())
		coordRestart.Fault = func(stage string) error {
			if stage == "diagnostic_before_trim" {
				clk.JumpWall(3 * time.Hour)
			}
			return nil
		}
		Expect(coordRestart.Process(ctx, clkSweepID)).To(Succeed())
		coordRestart.Fault = nil
		stDiagPaused, err := coordRestart.Status(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(stDiagPaused.Clock.Paused).To(BeTrue())
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var seq1Count int
			Expect(tx.(*writeTx).tx.QueryRowContext(ctx, `SELECT count(*) FROM events WHERE sequence=1`).Scan(&seq1Count)).To(Succeed())
			Expect(seq1Count).To(Equal(1), "clock jump before diagnostic_before_trim must prevent event deletion")
			return nil
		})).To(Succeed())
		reconcileOp3, _ := service.NewID()
		_, err = coordRestart.ReconcileClock(ctx, token, reconcileOp3, retention.ReconcileClockRequest{
			ExpectedConfigRevision: stDiagPaused.ConfigRevision,
			Confirmed:              true,
		})
		Expect(err).NotTo(HaveOccurred())

		// 6. TO1 F-03 / TO2 F3: Mid-sweep trash=indefinite breaks OUTER pagination loop across >64 trashed docs!
		for i := 0; i < 70; i++ {
			seedTrashedDoc(s, fmt.Sprintf("doc-many-%03d", i), fmt.Sprintf("ver-many-%03d", i), clk.WallNow().Add(-10*24*time.Hour))
		}
		commitRetentionConfig(s, cfgSvc, token, map[string]any{
			"retention": map[string]any{
				"auto_purge_enabled":   true,
				"trash":                "1d",
				"completed_job_detail": "indefinite",
				"diagnostic_data":      "indefinite",
			},
		})
		outerSweepID, err := coordRestart.AdmitSweep(ctx, "scheduled")
		Expect(err).NotTo(HaveOccurred())
		Expect(outerSweepID).NotTo(BeEmpty())
		flipped := false
		coordRestart.Fault = func(stage string) error {
			if stage == "trash_before_item" && !flipped {
				flipped = true
				commitRetentionConfig(s, cfgSvc, token, map[string]any{
					"retention": map[string]any{"trash": "indefinite"},
				})
			}
			return nil
		}
		Expect(coordRestart.Process(ctx, outerSweepID)).To(Succeed())
		coordRestart.Fault = nil
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			auds, err := tx.RetentionAudit("trash", outerSweepID, "", "", 100)
			Expect(err).NotTo(HaveOccurred())
			Expect(auds).To(HaveLen(1), "mid-sweep trash=indefinite must break outer loop after 1 skip audit, not loop over 70 docs")
			Expect(auds[0].Reason).To(Equal("category_indefinite"))
			return nil
		})).To(Succeed())

		// 7. R1 complete-stage resume settles directly without re-running earlier stages!
		completeSweepID, _ := service.NewID()
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			h, _ := tx.Library()
			owner, _ := tx.AuthState()
			slot := 1
			stamp := clk.WallNow().Format(time.RFC3339Nano)
			return tx.CreateRetentionRun(
				domain.Job{ID: completeSweepID, Kind: "lifecycle", Scope: jsonBytes(map[string]any{"lifecycle_kind": "retention_sweep"}), ConfigRevision: 1},
				domain.RetentionRun{
					JobID:             completeSweepID,
					RuntimeGeneration: h.RuntimeGeneration,
					ConfigRevision:    1,
					OwnerID:           owner.OwnerID,
					TriggerKind:       "scheduled",
					Stage:             "complete",
					ActiveSlot:        &slot,
					CursorJSON:        jsonBytes(map[string]any{"stage_cursor": map[string]any{"stage": "complete", "after_id": ""}}),
					SummaryJSON:       []byte(`{"config_revision":1}`),
					StartedAt:         stamp,
					UpdatedAt:         stamp,
				},
			)
		})).To(Succeed())
		Expect(coordRestart.Process(ctx, completeSweepID)).To(Succeed())
		cjComplete, err := s.Job(ctx, completeSweepID)
		Expect(err).NotTo(HaveOccurred())
		Expect(cjComplete.State).To(Equal("completed"))
	})

	It("T00905-P5 verifies real-producer detail/diagnostic eligibility & trimming with provenance survival, protected-row non-starvation, concurrent Trash-vs-restore CAS, and active object_pins survival", func() {
		_, writer := profile(GinkgoT())
		s := openStore(GinkgoT(), writer, nil)
		t0 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		clk := retention.NewFakeClock(t0)
		s.SetClock(clk)

		authSvc := auth.New(s)
		token, ownerID := bootstrapOwnerToken(s)
		cfgSvc := configuration.New(s, authSvc, nil)
		coord := retention.New(s, authSvc, nil, nil, clk)
		coord.PollInterval = 0

		// 1. TE-T05-C1-E2: Barriered concurrent StartTimedTrashPurge vs CommitLifecycle restore CAS -> exactly ONE wins!
		rev := commitRetentionConfig(s, cfgSvc, token, map[string]any{
			"retention": map[string]any{
				"auto_purge_enabled":   true,
				"trash":                "1d",
				"backups":              "indefinite",
				"completed_job_detail": "1d",
				"diagnostic_data":      "1d",
			},
		})
		raceRev := seedTrashedDoc(s, "doc-race", "ver-race", t0.Add(-5*24*time.Hour))
		var restorePlan domain.LifecyclePlan
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			h, _ := tx.Library()
			restorePlan = domain.LifecyclePlan{
				ID:                  "plan-race-restore",
				OwnerID:             ownerID,
				DocumentID:          "doc-race",
				Operation:           "restore",
				State:               "open",
				From:                "trash",
				To:                  "active",
				ExpectedRevision:    raceRev,
				ConfigRevision:      rev,
				PermissionsRevision: 1,
				ExpiresAt:           t0.Add(time.Hour).Format(time.RFC3339Nano),
				Impact:              map[string]int{},
				Digest:              "race-restore-digest",
			}
			_ = h
			return tx.PutLifecyclePlan(restorePlan, nil)
		})).To(Succeed())

		startGate := make(chan struct{})
		var purgeWon, restoreWon bool
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-startGate
			_ = s.Write(ctx, func(tx app.WriteTx) error {
				_, ok, _, err := tx.StartTimedTrashPurge("doc-race", raceRev, "", 0, rev, t0.Add(-24*time.Hour), t0)
				if err == nil && ok {
					purgeWon = true
				}
				return err
			})
		}()
		go func() {
			defer wg.Done()
			<-startGate
			_ = s.Write(ctx, func(tx app.WriteTx) error {
				err := tx.CommitLifecycle(restorePlan, domain.LifecycleResult{
					Changed:     true,
					Lifecycle:   "active",
					Revision:    raceRev + 1,
					OperationID: "op-race-restore",
				}, "owner-session-race")
				if err == nil {
					restoreWon = true
				}
				return nil
			})
		}()
		close(startGate)
		wg.Wait()
		Expect(purgeWon != restoreWon).To(BeTrue(), "exactly one of timed Trash purge or concurrent restore must win CAS (purgeWon=%v restoreWon=%v)", purgeWon, restoreWon)

		// 2. TE-T05-C1-E2: Active backup/read/draft object_pins prevent GC deletion of shared object!
		sharedHash := digest([]byte("shared-pinned-payload"))
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			if err := tx.PutDurableObject(domain.Object{Hash: sharedHash, Size: 21, State: "ready"}); err != nil {
				return err
			}
			for _, pin := range []domain.Pin{
				{ID: "pin-backup-1", Kind: "backup", OwnerID: "b-1", Hash: sharedHash},
				{ID: "pin-read-1", Kind: "read", OwnerID: "r-1", Hash: sharedHash},
				{ID: "pin-draft-1", Kind: "draft", OwnerID: "d-1", Hash: sharedHash},
			} {
				if err := tx.AcquirePin(pin); err != nil {
					return err
				}
			}
			_, gcErr := tx.ReserveGC(sharedHash, "gc-tok-1")
			Expect(gcErr).To(MatchError(domain.ErrPinned))
			return nil
		})).To(Succeed())

		// 3. R3 / TO2-C1-F4 / CO-T05-S1: Real-producer sweep -> age -> verify eligibility counts aged non-latest audit > 0,
		//    verify protected-row non-starvation (>128 protected rows ahead), trim via real Coordinator sweep, and verify
		//    producer cursor_json shrinks while real maintenance_intents, receipts, answers, assessments, decisions,
		//    and restore_job_hold-protected runs survive completely intact!
		seedTrashedDoc(s, "doc-producer-trigger", "ver-producer-trigger", t0.Add(-5*24*time.Hour))
		producerRunID, err := coord.AdmitSweep(ctx, "scheduled")
		Expect(err).NotTo(HaveOccurred())
		Expect(producerRunID).NotTo(BeEmpty())
		Expect(coord.Process(ctx, producerRunID)).To(Succeed())

		var origCursorLen int
		var heldRunID string
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			pr, err := tx.RetentionRun(producerRunID)
			Expect(err).NotTo(HaveOccurred())
			origCursorLen = len(pr.CursorJSON)
			Expect(string(pr.CursorJSON)).To(ContainSubstring("stage_cursor"))
			Expect(string(pr.CursorJSON)).To(ContainSubstring("batch_trace"))

			// Preserve an unknown/preexisting key in producerRunID's cursor_json alongside real producer keys
			var obj map[string]any
			Expect(json.Unmarshal(pr.CursorJSON, &obj)).To(Succeed())
			obj["preserve_marker"] = "keep-me"
			Expect(tx.UpdateRetentionRunCursor(producerRunID, jsonBytes(obj))).To(Succeed())

			// Also create a restore_job_hold-protected aged retention_run that MUST NOT be trimmed
			h, _ := tx.Library()
			heldRunID, _ = service.NewID()
			if err := tx.CreateJob(domain.Job{ID: heldRunID, Kind: "lifecycle", Scope: jsonBytes(map[string]any{"lifecycle_kind": "retention_sweep"}), ConfigRevision: rev}); err != nil {
				return err
			}
			wt := tx.(*writeTx)
			oldStamp := t0.Add(-5 * 24 * time.Hour).Format(time.RFC3339Nano)
			Expect(wt.exec(`UPDATE jobs SET state='completed',finished_at=?,revision=revision+1 WHERE job_id=?`, oldStamp, heldRunID)).To(Succeed())
			Expect(wt.exec(`INSERT INTO retention_runs(job_id,runtime_generation,config_revision,owner_id,trigger_kind,stage,active_slot,pause_reason,cursor_json,summary_json,started_at,updated_at,finished_at) VALUES(?,?,?,?,?,'complete',NULL,'',?,'{}',?,?,?)`,
				heldRunID, h.RuntimeGeneration, rev, ownerID, "scheduled", jsonBytes(map[string]any{"stage_cursor": "keep", "batch_trace": []any{"keep"}}), oldStamp, oldStamp, oldStamp)).To(Succeed())
			Expect(wt.exec(`INSERT INTO resource_revisions VALUES('restore_job_hold',?,1,'{}')`, heldRunID)).To(Succeed())

			// Seed real durable records that MUST survive completed_job_detail & diagnostic_data trimming:
			// - operation_receipts, maintenance_intents (with CardPayloadDigest preimage), provider_attempts (outcome_unknown)
			Expect(wt.exec(`INSERT INTO operation_receipts VALUES(?,'op-keep-1','fp-1','{}','{}','completed',200,'{}')`, ownerID)).To(Succeed())
			scanJobID, _ := service.NewID()
			Expect(tx.CreateJob(domain.Job{ID: scanJobID, Kind: "scan", Scope: jsonBytes(map[string]any{"kind": "scan"}), ConfigRevision: rev})).To(Succeed())
			maintJobID, _ := service.NewID()
			Expect(tx.CreateJob(domain.Job{ID: maintJobID, Kind: "maintenance", Scope: jsonBytes(map[string]any{"kind": "maint"}), ConfigRevision: rev})).To(Succeed())
			Expect(wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,'item-1',?)`, maintJobID, scanJobID, jsonBytes(map[string]any{"body_excerpt": "CardPayloadDigest-preimage-bytes", "document_id": "doc-keep"}))).To(Succeed())

			// Seed 130 protected last_run_job_id audit rows (older timestamp) PLUS 2 aged non-latest trimmable audit rows
			// to prove TrimRetentionAudit does NOT starve past >128 protected rows AND CountRetentionEligibility counts them!
			for i := 0; i < 130; i++ {
				jid := producerRunID
				Expect(tx.AppendRetentionAudit(domain.RetentionAuditEntry{
					JobID:             &jid,
					RunConfigRevision: rev,
					Category:          "trash",
					TargetKind:        "document",
					TargetID:          fmt.Sprintf("protected-last-run-%03d", i),
					Outcome:           "skipped",
					Reason:            "protected_filler",
					CreatedAt:         t0.Add(-10*24*time.Hour + time.Duration(i)*time.Second).Format(time.RFC3339Nano),
				})).To(Succeed())
			}
			otherJobID := heldRunID
			for i := 0; i < 2; i++ {
				Expect(tx.AppendRetentionAudit(domain.RetentionAuditEntry{
					JobID:             &otherJobID,
					RunConfigRevision: rev,
					Category:          "trash",
					TargetKind:        "document",
					TargetID:          fmt.Sprintf("aged-trimmable-audit-%d", i),
					Outcome:           "skipped",
					Reason:            "aged_nonlatest",
					CreatedAt:         t0.Add(-4*24*time.Hour + time.Duration(i)*time.Second).Format(time.RFC3339Nano),
				})).To(Succeed())
			}
			// Ensure a newest trash audit row exists at t0 so the 2 aged ones are non-latest
			Expect(tx.AppendRetentionAudit(domain.RetentionAuditEntry{
				JobID:             &otherJobID,
				RunConfigRevision: rev,
				Category:          "trash",
				TargetKind:        "document",
				TargetID:          "newest-trash-audit",
				Outcome:           "skipped",
				Reason:            "newest_preserved",
				CreatedAt:         t0.Format(time.RFC3339Nano),
			})).To(Succeed())

			// Age producerRunID's finished_at past 1d window
			Expect(wt.exec(`UPDATE jobs SET finished_at=? WHERE job_id=?`, oldStamp, producerRunID)).To(Succeed())
			// Mark all events at t0 so ONLY aged retention_audit rows (not events) are diagnostic-eligible!
			Expect(wt.exec(`UPDATE events SET created_at=?`, t0.Format(time.RFC3339Nano))).To(Succeed())
			return nil
		})).To(Succeed())

		// Verify CountRetentionEligibility reports DiagnosticEligible == 2 (from aged non-latest retention_audit!) and DetailProtected >= 1!
		elig, err := coord.Eligibility(ctx)
		Expect(err).NotTo(HaveOccurred())
		var diagCat, detCat domain.RetentionCategoryEligibility
		for _, c := range elig.Categories {
			if c.Category == "diagnostic_data" {
				diagCat = c
			}
			if c.Category == "completed_job_detail" {
				detCat = c
			}
		}
		Expect(diagCat.EligibleCount).To(Equal(2), "CO-T05-S1: aged non-latest retention_audit rows must be counted in diagnostic_data eligibility")
		Expect(diagCat.ProtectedCount).To(BeNumerically(">=", 131))
		Expect(detCat.EligibleCount).To(Equal(1))
		Expect(detCat.ProtectedCount).To(Equal(1))

		// Run real second Coordinator sweep -> shrinks producerRunID cursor_json and trims the 2 aged audits past 130 protected rows!
		trimSweepID, err := coord.AdmitSweep(ctx, "scheduled")
		Expect(err).NotTo(HaveOccurred())
		Expect(trimSweepID).NotTo(BeEmpty())
		Expect(coord.Process(ctx, trimSweepID)).To(Succeed())

		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			prAfter, err := tx.RetentionRun(producerRunID)
			Expect(err).NotTo(HaveOccurred())
			Expect(len(prAfter.CursorJSON)).To(BeNumerically("<", origCursorLen))
			Expect(string(prAfter.CursorJSON)).NotTo(ContainSubstring("stage_cursor"))
			Expect(string(prAfter.CursorJSON)).NotTo(ContainSubstring("batch_trace"))
			Expect(string(prAfter.CursorJSON)).To(ContainSubstring("preserve_marker"))

			// Held run survived untouched!
			hrAfter, err := tx.RetentionRun(heldRunID)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(hrAfter.CursorJSON)).To(ContainSubstring("batch_trace"))

			// Aged trimmable audit rows were deleted past 130 protected rows, while newest & protected rows survived!
			wt := tx.(*writeTx)
			var remTrimmable, remNewest, remReceipt, remMaint int
			Expect(wt.tx.QueryRowContext(ctx, `SELECT count(*) FROM retention_audit WHERE reason='aged_nonlatest'`).Scan(&remTrimmable)).To(Succeed())
			Expect(remTrimmable).To(Equal(0), "aged non-latest audit rows must not be starved by 130 protected rows")
			Expect(wt.tx.QueryRowContext(ctx, `SELECT count(*) FROM retention_audit WHERE target_id='newest-trash-audit'`).Scan(&remNewest)).To(Succeed())
			Expect(remNewest).To(Equal(1))
			Expect(wt.tx.QueryRowContext(ctx, `SELECT count(*) FROM operation_receipts WHERE operation_id='op-keep-1'`).Scan(&remReceipt)).To(Succeed())
			Expect(remReceipt).To(Equal(1))
			Expect(wt.tx.QueryRowContext(ctx, `SELECT count(*) FROM maintenance_intents WHERE json_extract(value,'$.body_excerpt')='CardPayloadDigest-preimage-bytes'`).Scan(&remMaint)).To(Succeed())
			Expect(remMaint).To(Equal(1))
			return nil
		})).To(Succeed())
	})
})
