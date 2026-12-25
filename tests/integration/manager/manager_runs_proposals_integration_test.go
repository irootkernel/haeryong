package manager_integration_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	httpmanager "haeryong.local/haeryong/internal/adapters/http/manager"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	importer "haeryong.local/haeryong/internal/application/import"
	appmanager "haeryong.local/haeryong/internal/application/manager"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/retention"
	"haeryong.local/haeryong/internal/application/scan"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type testClock struct{ t time.Time }

func (c *testClock) WallNow() time.Time     { return c.t.UTC().Round(0) }
func (c *testClock) MonoNow() time.Duration { return 0 }

func (f *fixture) docLifecycle(docID string) domain.LifecycleDocument {
	GinkgoHelper()
	var out domain.LifecycleDocument
	Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
		d, err := tx.LifecycleDocument(docID)
		out = d
		return err
	})).To(Succeed())
	return out
}

func (f *fixture) commitConfigChanges(changes map[string]any) int64 {
	GinkgoHelper()
	cfgSvc := appconfig.New(f.store, f.auth, nil)
	cfgSvc.Now = func() time.Time { return f.now }
	cur, err := f.store.Configuration(f.ctx)
	Expect(err).NotTo(HaveOccurred())
	planResp, err := cfgSvc.Plan(f.ctx, f.ownerTok, "", appconfig.PlanRequest{
		Scope:            appconfig.Scope{Kind: "library"},
		ExpectedRevision: cur.Revision,
		Changes:          changes,
	})
	Expect(err).NotTo(HaveOccurred())
	var plan domain.ConfigurationPlan
	Expect(json.Unmarshal(planResp.Body, &plan)).To(Succeed())
	_, err = cfgSvc.Commit(f.ctx, f.ownerTok, plan.ID, "", appconfig.CommitRequest{ExpectedRevision: cur.Revision, Confirmed: true})
	Expect(err).NotTo(HaveOccurred())
	return cur.Revision + 1
}

var _ = Describe("manager runs, lifecycle proposals, policy categories, and hard guards (TASK-012-04)", Label("integration"), func() {
	It("T-012-04-01: admits manual and scheduled manager runs atomically, spans library job across all active projects, queues excess under max_concurrent_ai_jobs=1, coalesces, and stops on cancel", func() {
		f := newFixture()
		projA := f.createProject("ProjA")
		projB := f.createProject("ProjB")
		projC := f.createProject("ProjC")
		f.seedDoc(projA, "DocA", "active", map[string]string{"index.html": "<p>alpha</p>"})
		f.seedDoc(projB, "DocB", "active", map[string]string{"index.html": "<p>beta</p>"})
		f.seedDoc(projC, "DocC", "active", map[string]string{"index.html": "<p>gamma</p>"})

		// Keep default max_concurrent_ai_jobs=1 and configure a library default persona (M4).
		f.commitConfigChanges(map[string]any{
			"personas": map[string]any{
				"default_persona_id": "lib_default",
				"items": map[string]any{
					"lib_default": map[string]any{"name": "Library Default", "instructions": "Be concise."},
				},
			},
			"maintenance": map[string]any{
				"scope":                  "selected_projects",
				"project_ids":            []any{projA, projB},
				"max_concurrent_ai_jobs": json.Number("1"),
				"schedule": map[string]any{
					"mode":             "interval",
					"interval_seconds": json.Number("3600"),
					"cron":             nil,
					"timezone":         "UTC",
					"run_kind":         "manager",
				},
			},
		})

		// Atomic failure: mixing a valid project and an unknown project creates zero jobs (H2).
		_, err := f.mgr.AdmitManagerRun(f.ctx, "", domain.ManagerRunRequest{ProjectIDs: []string{projA, "nonexistent-project"}})
		Expect(err).To(HaveOccurred())
		var countAfterFail int
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			var e error
			countAfterFail, e = tx.CountActiveManagerJobs()
			return e
		})).To(Succeed())
		Expect(countAfterFail).To(Equal(0))

		// Manual manager run with default max_concurrent_ai_jobs=1 queues 2 project jobs + 1 library-wide job (H2).
		res1, err := f.mgr.AdmitManagerRun(f.ctx, "", domain.ManagerRunRequest{
			ProjectIDs:     []string{projA, projB},
			IncludeLibrary: true,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(res1.Jobs).To(HaveLen(3))
		for _, j := range res1.Jobs {
			Expect(j.Coalesced).To(BeFalse())
			Expect(j.State).To(Equal("queued"))
			Expect(j.PersonaID).To(Equal("lib_default")) // M4: library default persona resolved via domain.ResolvePersona
		}
		// H3: Library-wide job includes ALL active projects (including projC not listed in ProjectIDs).
		Expect(res1.Jobs[2].ScopeKind).To(Equal("library"))
		Expect(res1.Jobs[2].ProjectIDs).To(ContainElements(projA, projB, projC))

		// Equivalent active run coalesces cleanly instead of creating duplicate jobs.
		res2, err := f.mgr.AdmitManagerRun(f.ctx, "", domain.ManagerRunRequest{
			ProjectIDs:     []string{projA, projB},
			IncludeLibrary: true,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(res2.Jobs).To(HaveLen(3))
		for i, j := range res2.Jobs {
			Expect(j.Coalesced).To(BeTrue())
			Expect(j.JobID).To(Equal(res1.Jobs[i].JobID))
		}

		// Cancelling one job marks it cancelled via stop fence.
		cancelled, err := f.mgr.CancelManagerJob(f.ctx, res1.Jobs[0].JobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(cancelled.CancelRequested).To(BeTrue())
		Expect(cancelled.State).To(Equal("cancelled"))

		// Bind a manager credential to the cancelled job and verify proposals fail the stop fence even with stale cred struct.
		cred, err := f.mgr.IssueCredential(f.ctx, "att-cancelled-1", "codex", time.Hour, f.tmpDir+"/cred-cancel.json")
		Expect(err).NotTo(HaveOccurred())
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			return tx.BindManagerCredentialScanJob(cred.ID, cancelled.ID)
		})).To(Succeed())
		docA, verA := f.seedDoc(projA, "DocA2", "active", map[string]string{"index.html": "<p>alpha2</p>"})
		_, err = f.mgr.ProposeLifecycle(f.ctx, cred, ProposeLifecycleArgsSample(docA, verA, "archive", "historical", nil))
		Expect(err).To(MatchError(domain.ErrManagerCancelled))

		// Scheduled manager run with max_concurrent_ai_jobs=1 and 2 projects queues cleanly (H2).
		for _, j := range res1.Jobs[1:] {
			_, err := f.mgr.CancelManagerJob(f.ctx, j.JobID)
			Expect(err).NotTo(HaveOccurred())
		}
		scanSvc := scan.New(f.store, f.auth, f.store, nil)
		scanSvc.Now = func() time.Time { return f.now }
		scanSvc.OnManagerScheduleDue = f.mgr.AdmitScheduledManagerRun
		Expect(scanSvc.SyncSchedules(f.ctx)).To(Succeed())
		f.now = f.now.Add(3601 * time.Second)
		Expect(scanSvc.EvaluateSchedules(f.ctx)).To(Succeed())

		var scheduledJobs int
		var scheduledProjectSet []string
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			n, e := tx.CountActiveManagerJobs()
			scheduledJobs = n
			if e != nil {
				return e
			}
			for _, pid := range []string{projA, projB, projC} {
				sc, err := tx.Scope(pid)
				if err != nil {
					return err
				}
				pol, err := scan.ResolveEffectivePolicy(domain.Configuration{Revision: 1, Value: func() json.RawMessage {
					c, _ := tx.Configuration()
					return c.Value
				}()}, []string{pid}, "")
				if err != nil {
					return err
				}
				hash := domain.ManagementDigest([]any{
					"manager_run", "project", []string{pid}, "lib_default", false,
					map[string]int64{pid: sc.Project.PermissionsRevision},
					func() domain.ScanPolicySnapshot {
						pol.Schedule = nil
						pol.ScheduleOverridden = false
						return pol
					}(),
				})
				if j, ok, err := tx.ActiveCoalescedScan(hash); err == nil && ok && j.ID != "" {
					scheduledProjectSet = append(scheduledProjectSet, pid)
				}
			}
			return nil
		})).To(Succeed())
		// N1: selected_projects [projA, projB] schedule admits EXACTLY 2 project jobs (NO library job, NO projC).
		Expect(scheduledJobs).To(Equal(2))
		Expect(scheduledProjectSet).To(ConsistOf(projA, projB))

		// H3: Empty selected_projects scheduled target records skipped_empty_scope instead of widening to all projects.
		f.commitConfigChanges(map[string]any{
			"maintenance": map[string]any{
				"scope":       "selected_projects",
				"project_ids": []any{},
			},
		})
		Expect(scanSvc.SyncSchedules(f.ctx)).To(Succeed())
		f.now = f.now.Add(3601 * time.Second)
		Expect(scanSvc.EvaluateSchedules(f.ctx)).To(Succeed())
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			sch, found, e := tx.MaintenanceSchedule("library")
			Expect(e).NotTo(HaveOccurred())
			Expect(found).To(BeTrue())
			Expect(sch.LastOutcome).To(Equal("skipped_empty_scope"))
			return nil
		})).To(Succeed())
	})

	It("T-012-04-02 & T-012-04-03: handles lifecycle proposals with deferred settlement, revision/impact binding, exact restore, and Trash-only retention", func() {
		f := newFixture()
		proj := f.createProject("OutdatedProj")
		oldDoc, oldVer := f.seedDoc(proj, "Old Guidance", "active", map[string]string{"index.html": "<p>old</p>"})
		newDoc, _ := f.seedDoc(proj, "Current Guidance", "active", map[string]string{"index.html": "<p>new</p>"})
		cred, err := f.mgr.IssueCredential(f.ctx, "att-lc-1", "codex", time.Hour, f.tmpDir+"/cred-lc.json")
		Expect(err).NotTo(HaveOccurred())

		// Default propose: lifecycle proposal changes nothing.
		fArchive, err := f.mgr.ProposeLifecycle(f.ctx, cred, ProposeLifecycleArgsSample(oldDoc, oldVer, "archive", "historical", &newDoc))
		Expect(err).NotTo(HaveOccurred())
		Expect(fArchive.Kind).To(Equal("lifecycle_proposal"))
		Expect(fArchive.Status).To(Equal("proposed"))
		Expect(f.docLifecycle(oldDoc).Lifecycle).To(Equal("active"))

		// HTTP GET /api/v1/manager/proposals/{id} exposes reason_class, replacing_document_id, impact, and impact_digest (M1).
		mgrHTTP := httpmanager.NewWithRuns(f.mgr, f.auth, false)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/manager/proposals/"+fArchive.ID, nil)
		req.Header.Set("Authorization", "Bearer "+f.ownerTok)
		mgrHTTP.ServeHTTP(rec, req)
		Expect(rec.Code).To(Equal(http.StatusOK))
		var showEnv struct {
			Data domain.ManagerProposalView `json:"data"`
		}
		Expect(json.Unmarshal(rec.Body.Bytes(), &showEnv)).To(Succeed())
		Expect(showEnv.Data.Lifecycle).NotTo(BeNil())
		Expect(showEnv.Data.Lifecycle.Operation).To(Equal("archive"))
		Expect(showEnv.Data.Lifecycle.ReasonClass).To(Equal("historical"))
		Expect(*showEnv.Data.Lifecycle.ReplacingDocumentID).To(Equal(newDoc))
		Expect(showEnv.Data.Lifecycle.Impact["version"]).To(Equal(1))
		Expect(showEnv.Data.Lifecycle.ImpactDigest).NotTo(BeEmpty())

		// M1: Stale expected_revision or mismatched impact_digest is refused!
		wrongRev := showEnv.Data.Lifecycle.ExpectedRevision + 99
		_, err = f.mgr.ApproveLifecycleProposal(f.ctx, "", fArchive.ID, fArchive.ETag, domain.ManagerApproveRequest{ExpectedRevision: &wrongRev})
		Expect(err).To(MatchError(domain.ErrManagerStaleBase))
		_, err = f.mgr.ApproveLifecycleProposal(f.ctx, "", fArchive.ID, fArchive.ETag, domain.ManagerApproveRequest{ImpactDigest: "deadbeef"})
		Expect(err).To(MatchError(domain.ErrPrecondition))

		// Owner approves Archive proposal through HTTP /approve with exact revision + impact_digest -> archived via lifecycle plan.
		bodyJSON, _ := json.Marshal(domain.ManagerApproveRequest{
			ExpectedRevision: &showEnv.Data.Lifecycle.ExpectedRevision,
			ImpactDigest:     showEnv.Data.Lifecycle.ImpactDigest,
		})
		appRec := httptest.NewRecorder()
		appReq := httptest.NewRequest(http.MethodPost, "/api/v1/manager/proposals/"+fArchive.ID+"/approve", strings.NewReader(string(bodyJSON)))
		appReq.Header.Set("Authorization", "Bearer "+f.ownerTok)
		appReq.Header.Set("Idempotency-Key", mustID())
		appReq.Header.Set("If-Match", fArchive.ETag)
		mgrHTTP.ServeHTTP(appRec, appReq)
		Expect(appRec.Code).To(Equal(http.StatusOK))
		Expect(f.docLifecycle(oldDoc).Lifecycle).To(Equal("archived"))

		// Owner restores archived doc back to active.
		qSvc := query.New(f.store, f.auth, f.store)
		qSvc.LifecycleNow = func() time.Time { return f.now }
		archRev := f.docLifecycle(oldDoc).Revision
		planResp, err := qSvc.LifecyclePlanCreate(f.ctx, f.ownerTok, mustID(), oldDoc, []byte(`{"operation":"restore","expected_revision":`+jsonNumber(archRev)+`}`))
		Expect(err).NotTo(HaveOccurred())
		var lp domain.LifecyclePage
		Expect(json.Unmarshal(planResp.Body, &lp)).To(Succeed())
		_, err = qSvc.LifecycleCommit(f.ctx, f.ownerTok, lp.ID, "", []byte(`{"confirmed":true,"plan_id":"`+lp.ID+`","expected_revision":`+jsonNumber(archRev)+`}`))
		Expect(err).NotTo(HaveOccurred())
		Expect(f.docLifecycle(oldDoc).Lifecycle).To(Equal("active"))

		// H1: archive_proposal: auto stays proposed at intake and applies only on SettleAttemptFindings with HasFinalOutput=true.
		f.commitConfigChanges(map[string]any{
			"maintenance": map[string]any{"auto_apply": map[string]any{"archive_proposal": "auto"}},
		})
		autoDoc, autoVer := f.seedDoc(proj, "Auto Archive Doc", "active", map[string]string{"index.html": "<p>old auto</p>"})
		credAuto, err := f.mgr.IssueCredential(f.ctx, "att-lc-auto", "codex", time.Hour, f.tmpDir+"/cred-lc-auto.json")
		Expect(err).NotTo(HaveOccurred())
		fAuto, err := f.mgr.ProposeLifecycle(f.ctx, credAuto, ProposeLifecycleArgsSample(autoDoc, autoVer, "archive", "replaced", &newDoc))
		Expect(err).NotTo(HaveOccurred())
		Expect(fAuto.Status).To(Equal("proposed"))
		Expect(f.docLifecycle(autoDoc).Lifecycle).To(Equal("active"))

		// Unsettled attempt does NOT auto-apply.
		resUnsettled, err := f.mgr.SettleAttemptFindings(f.ctx, credAuto.AttemptID)
		Expect(err).NotTo(HaveOccurred())
		Expect(resUnsettled.Applied).To(Equal(0))
		Expect(f.docLifecycle(autoDoc).Lifecycle).To(Equal("active"))

		// Clean settled attempt applies Archive automatically.
		Expect(f.mgr.RecordAttemptFacts(f.ctx, credAuto.AttemptID, domain.ManagerAttemptFacts{HasFinalOutput: true})).To(Succeed())
		resSettled, err := f.mgr.SettleAttemptFindings(f.ctx, credAuto.AttemptID)
		Expect(err).NotTo(HaveOccurred())
		Expect(resSettled.Applied).To(Equal(1))
		Expect(f.docLifecycle(autoDoc).Lifecycle).To(Equal("archived"))

		// Trash proposal never auto-applies even after clean settlement.
		trashDoc, trashVer := f.seedDoc(proj, "Trash Candidate", "active", map[string]string{"index.html": "<p>wrong</p>"})
		credTrash, err := f.mgr.IssueCredential(f.ctx, "att-lc-trash", "codex", time.Hour, f.tmpDir+"/cred-lc-trash.json")
		Expect(err).NotTo(HaveOccurred())
		fTrash, err := f.mgr.ProposeLifecycle(f.ctx, credTrash, ProposeLifecycleArgsSample(trashDoc, trashVer, "trash", "wrong", nil))
		Expect(err).NotTo(HaveOccurred())
		Expect(f.mgr.RecordAttemptFacts(f.ctx, credTrash.AttemptID, domain.ManagerAttemptFacts{HasFinalOutput: true})).To(Succeed())
		_, err = f.mgr.SettleAttemptFindings(f.ctx, credTrash.AttemptID)
		Expect(err).NotTo(HaveOccurred())
		Expect(f.docLifecycle(trashDoc).Lifecycle).To(Equal("active"))

		// Active doc with outdated Trash finding is NEVER eligible for retention purge!
		f.commitConfigChanges(map[string]any{
			"retention": map[string]any{"trash": "1d", "auto_purge_enabled": true},
		})
		clk := &testClock{t: f.now.Add(10 * 24 * time.Hour)}
		retCoord := retention.New(f.store, f.auth, nil, nil, clk)
		eligBefore, err := retCoord.Eligibility(f.ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(eligBefore.Categories[0].EligibleCount).To(Equal(0))

		// Owner approves Trash proposal -> moved to trash.
		approvedTrash, err := f.mgr.ApproveLifecycleProposal(f.ctx, "", fTrash.ID, fTrash.ETag)
		Expect(err).NotTo(HaveOccurred())
		Expect(approvedTrash.Result.Lifecycle).To(Equal("trash"))

		// Before retention period elapses: NOT purge-eligible.
		clk.t = f.now.Add(12 * time.Hour)
		eligEarly, err := retCoord.Eligibility(f.ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(eligEarly.Categories[0].EligibleCount).To(Equal(0))

		// After retention period elapses with confirmed retention + auto_purge_enabled: eligible!
		clk.t = f.now.Add(48 * time.Hour)
		eligLate, err := retCoord.Eligibility(f.ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(eligLate.Categories[0].EligibleCount).To(Equal(1))

		// Restore returns exact prior state (active).
		trashRev := f.docLifecycle(trashDoc).Revision
		rpResp, err := qSvc.LifecyclePlanCreate(f.ctx, f.ownerTok, mustID(), trashDoc, []byte(`{"operation":"restore","expected_revision":`+jsonNumber(trashRev)+`}`))
		Expect(err).NotTo(HaveOccurred())
		var rp domain.LifecyclePage
		Expect(json.Unmarshal(rpResp.Body, &rp)).To(Succeed())
		_, err = qSvc.LifecycleCommit(f.ctx, f.ownerTok, rp.ID, "", []byte(`{"confirmed":true,"plan_id":"`+rp.ID+`","expected_revision":`+jsonNumber(trashRev)+`}`))
		Expect(err).NotTo(HaveOccurred())
		Expect(f.docLifecycle(trashDoc).Lifecycle).To(Equal("active"))
	})

	It("T-012-04-04 & T-012-04-05: enforces proposal-before-facts settlement for web-search and no-output, honors owner rejections (H4), allows owner override of blocked (M2), and applies stricter policy mid-run", func() {
		f := newFixture()
		proj := f.createProject("GuardProj")
		doc1, ver1 := f.seedDoc(proj, "Doc1", "active", map[string]string{"index.html": "<p>before one</p>"})
		doc2, ver2 := f.seedDoc(proj, "Doc2", "active", map[string]string{"index.html": "<p>before two</p>"})
		doc3, ver3 := f.seedDoc(proj, "Doc3", "active", map[string]string{"index.html": "<p>before three</p>"})

		// Aggressive policy: related_explanation=auto, archive_proposal=auto, text_correction=draft.
		f.commitConfigChanges(map[string]any{
			"maintenance": map[string]any{
				"text_correction": "draft",
				"auto_apply": map[string]any{
					"related_explanation": "auto",
					"archive_proposal":    "auto",
				},
			},
		})

		// 1. H1 proposal-before-facts ordering: propose FIRST, THEN record web search -> NOTHING auto-applies!
		credWS, err := f.mgr.IssueCredential(f.ctx, "att-ws-1", "codex", time.Hour, f.tmpDir+"/cred-ws.json")
		Expect(err).NotTo(HaveOccurred())
		fRelWS, err := f.mgr.ProposeRelation(f.ctx, credWS, ProposeRelationArgsSample(doc1, ver1, doc2, ver2))
		Expect(err).NotTo(HaveOccurred())
		Expect(fRelWS.Status).To(Equal("proposed"))
		fArchWS, err := f.mgr.ProposeLifecycle(f.ctx, credWS, ProposeLifecycleArgsSample(doc1, ver1, "archive", "historical", &doc2))
		Expect(err).NotTo(HaveOccurred())
		Expect(fArchWS.Status).To(Equal("proposed"))
		fCorrWS, err := f.mgr.ProposeTextCorrection(f.ctx, credWS, ProposeTextCorrectionArgsSample(doc1, ver1, "index.html", "before one", "after one"))
		Expect(err).NotTo(HaveOccurred())
		Expect(fCorrWS.Status).To(Equal("proposed"))

		Expect(f.mgr.RecordAttemptFacts(f.ctx, credWS.AttemptID, domain.ManagerAttemptFacts{WebSearchRecorded: true, HasFinalOutput: true})).To(Succeed())
		settleWS, err := f.mgr.SettleAttemptFindings(f.ctx, credWS.AttemptID)
		Expect(err).NotTo(HaveOccurred())
		Expect(settleWS.Applied).To(Equal(0))
		Expect(settleWS.Drafted).To(Equal(0))
		Expect(settleWS.Held).To(Equal(3))
		Expect(f.docLifecycle(doc1).Lifecycle).To(Equal("active"))

		// H4: Owner rejects fArchWS (using refreshed ETag after settlement updated reason) -> identical proposal from a clean settled attempt is suppressed (never auto-Archives!).
		vArchWS, err := f.mgr.GetProposal(f.ctx, fArchWS.ID)
		Expect(err).NotTo(HaveOccurred())
		scanSvc := scan.New(f.store, f.auth, f.store, nil)
		scanSvc.Now = func() time.Time { return f.now }
		rejResp, err := scanSvc.FindingAction(f.ctx, f.ownerTok, mustID(), vArchWS.FindingID, vArchWS.ETag, "reject", []byte(`{"decision":"reject"}`))
		Expect(err).NotTo(HaveOccurred())
		Expect(rejResp.Status).To(Equal(200))

		credCleanDup, err := f.mgr.IssueCredential(f.ctx, "att-clean-dup", "codex", time.Hour, f.tmpDir+"/cred-clean-dup.json")
		Expect(err).NotTo(HaveOccurred())
		_, err = f.mgr.ProposeLifecycle(f.ctx, credCleanDup, ProposeLifecycleArgsSample(doc1, ver1, "archive", "historical", &doc2))
		Expect(err).NotTo(HaveOccurred())
		Expect(f.mgr.RecordAttemptFacts(f.ctx, credCleanDup.AttemptID, domain.ManagerAttemptFacts{HasFinalOutput: true})).To(Succeed())
		settleDup, err := f.mgr.SettleAttemptFindings(f.ctx, credCleanDup.AttemptID)
		Expect(err).NotTo(HaveOccurred())
		Expect(settleDup.Applied).To(Equal(0))
		Expect(f.docLifecycle(doc1).Lifecycle).To(Equal("active"))

		// 2. H1 proposal-before-facts ordering: propose FIRST, THEN record ended_without_output -> held blocked!
		credNO, err := f.mgr.IssueCredential(f.ctx, "att-no-1", "codex", time.Hour, f.tmpDir+"/cred-no.json")
		Expect(err).NotTo(HaveOccurred())
		fArchNO, err := f.mgr.ProposeLifecycle(f.ctx, credNO, ProposeLifecycleArgsSample(doc2, ver2, "archive", "historical", &doc3))
		Expect(err).NotTo(HaveOccurred())
		Expect(fArchNO.Status).To(Equal("proposed"))
		fCorrNO, err := f.mgr.ProposeTextCorrection(f.ctx, credNO, ProposeTextCorrectionArgsSample(doc2, ver2, "index.html", "before two", "after two"))
		Expect(err).NotTo(HaveOccurred())

		Expect(f.mgr.RecordAttemptFacts(f.ctx, credNO.AttemptID, domain.ManagerAttemptFacts{EndedWithoutOutput: true})).To(Succeed())
		settleNO, err := f.mgr.SettleAttemptFindings(f.ctx, credNO.AttemptID)
		Expect(err).NotTo(HaveOccurred())
		Expect(settleNO.Applied).To(Equal(0))
		Expect(settleNO.Drafted).To(Equal(0))
		Expect(settleNO.Held).To(Equal(2))
		Expect(f.docLifecycle(doc2).Lifecycle).To(Equal("active"))

		// M2: Explicit owner approval of a blocked (attempt_no_final_output) text correction succeeds!
		vCorrNO, err := f.mgr.GetProposal(f.ctx, fCorrNO.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(vCorrNO.Status).To(Equal("blocked"))
		Expect(vCorrNO.Reason).To(Equal("attempt_no_final_output"))
		_, err = f.mgr.AcceptTextCorrection(f.ctx, "", vCorrNO.FindingID, vCorrNO.ETag)
		Expect(err).NotTo(HaveOccurred())

		// M2: Explicit owner rejection of a blocked (attempt_no_final_output) lifecycle proposal succeeds!
		vArchNO, err := f.mgr.GetProposal(f.ctx, fArchNO.ID)
		Expect(err).NotTo(HaveOccurred())
		rejBlocked, err := scanSvc.FindingAction(f.ctx, f.ownerTok, mustID(), vArchNO.FindingID, vArchNO.ETag, "reject", []byte(`{"decision":"reject"}`))
		Expect(err).NotTo(HaveOccurred())
		Expect(rejBlocked.Status).To(Equal(200))

		// 3. T-012-04-05: Stricter policy committed before settlement takes effect for remaining findings!
		credMid, err := f.mgr.IssueCredential(f.ctx, "att-mid-1", "codex", time.Hour, f.tmpDir+"/cred-mid.json")
		Expect(err).NotTo(HaveOccurred())
		fFirst, err := f.mgr.ProposeLifecycle(f.ctx, credMid, ProposeLifecycleArgsSample(doc3, ver3, "archive", "historical", &doc1))
		Expect(err).NotTo(HaveOccurred())
		Expect(fFirst.Status).To(Equal("proposed"))

		// Narrow policy before settlement: archive_proposal=propose, text_correction=propose.
		f.commitConfigChanges(map[string]any{
			"maintenance": map[string]any{
				"text_correction": "propose",
				"auto_apply":      map[string]any{"archive_proposal": "propose"},
			},
		})
		Expect(f.mgr.RecordAttemptFacts(f.ctx, credMid.AttemptID, domain.ManagerAttemptFacts{HasFinalOutput: true})).To(Succeed())
		resMid, err := f.mgr.SettleAttemptFindings(f.ctx, credMid.AttemptID)
		Expect(err).NotTo(HaveOccurred())
		Expect(resMid.Applied).To(Equal(0))
		Expect(f.docLifecycle(doc3).Lifecycle).To(Equal("active"))
	})

	It("T-012-04-06 & T-012-04-07: exposes before/after/target_version, refuses stale base approval, builds unpublished draft under draft, and advances LatestVersionID only on explicit owner publish", func() {
		f := newFixture()
		proj := f.createProject("CorrProj")
		docID, ver1 := f.seedDoc(proj, "DraftTarget", "active", map[string]string{"index.html": "<p>old text</p>"})

		f.commitConfigChanges(map[string]any{
			"maintenance": map[string]any{"text_correction": "draft"},
		})
		cred, err := f.mgr.IssueCredential(f.ctx, "att-tc-1", "codex", time.Hour, f.tmpDir+"/cred-tc.json")
		Expect(err).NotTo(HaveOccurred())
		finding, err := f.mgr.ProposeTextCorrection(f.ctx, cred, ProposeTextCorrectionArgsSample(docID, ver1, "index.html", "old text", "new text"))
		Expect(err).NotTo(HaveOccurred())
		Expect(finding.Status).To(Equal("proposed"))

		// Settle clean attempt -> builds unpublished draft candidate only!
		Expect(f.mgr.RecordAttemptFacts(f.ctx, cred.AttemptID, domain.ManagerAttemptFacts{HasFinalOutput: true})).To(Succeed())
		res, err := f.mgr.SettleAttemptFindings(f.ctx, cred.AttemptID)
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Drafted).To(Equal(1))

		// Current published version MUST remain ver1 (unpublished candidate only!).
		Expect(f.docLifecycle(docID).LatestVersionID).To(Equal(ver1))

		// Proposal view exposes before_text, after_text, target_version_id, base_is_current.
		view, err := f.mgr.GetProposal(f.ctx, finding.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(view.Correction).NotTo(BeNil())
		Expect(view.Correction.BeforeText).To(Equal("old text"))
		Expect(view.Correction.AfterText).To(Equal("new text"))
		Expect(view.Correction.TargetVersionID).To(Equal(ver1))
		Expect(view.Correction.BaseIsCurrent).To(BeTrue())

		// TE L6: Explicit owner publication of the draft advances LatestVersionID!
		var ref struct {
			DraftID           string `json:"draft_id"`
			ProposedVersionID string `json:"proposed_version_id"`
		}
		Expect(json.Unmarshal(view.AppliedRef, &ref)).To(Succeed())
		Expect(ref.DraftID).NotTo(BeEmpty())
		var draftETag string
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			d, e := tx.Draft(ref.DraftID)
			if e != nil {
				return e
			}
			draftETag = domain.ViewDraft(d).ETag
			return nil
		})).To(Succeed())
		pubResp, err := f.imports.PublishDraft(f.ctx, f.ownerTok, mustID(), ref.DraftID, draftETag)
		Expect(err).NotTo(HaveOccurred())
		Expect(pubResp.Status).To(Equal(200))
		Expect(f.docLifecycle(docID).LatestVersionID).To(Equal(ref.ProposedVersionID))

		// Under propose, approving a stale-base correction proposal is refused with ErrManagerStaleBase.
		f.commitConfigChanges(map[string]any{
			"maintenance": map[string]any{"text_correction": "propose"},
		})
		staleDoc, staleVer1 := f.seedDoc(proj, "StaleTarget", "active", map[string]string{"index.html": "<p>v1 text</p>"})
		fStale, err := f.mgr.ProposeTextCorrection(f.ctx, cred, ProposeTextCorrectionArgsSample(staleDoc, staleVer1, "index.html", "v1 text", "corrected text"))
		Expect(err).NotTo(HaveOccurred())

		// Advance document's latest version using a real v2 entry created & finalized via FinalizeImport.
		staleDoc2Ver := mustID()
		var v2Obj domain.Object
		_, err = f.store.Put(f.ctx, strings.NewReader("<p>v2 text</p>"), func(tx app.WriteTx, o domain.Object) error {
			v2Obj = o
			return tx.AcquirePin(domain.Pin{ID: "seed-v2:" + staleDoc2Ver, Kind: "import", OwnerID: staleDoc2Ver, Hash: o.Hash})
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			csID := "cs-v2-" + mustID()
			if err := tx.CreateContentSet(csID, app.EmptyInventorySHA256); err != nil {
				return err
			}
			entry := domain.Entry{ContentSetID: csID, Path: "index.html", Kind: "file", Hash: v2Obj.Hash, Size: v2Obj.Size}
			if err := tx.StageEntry(entry); err != nil {
				return err
			}
			line, err := importer.InventoryLine(entry)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(line)
			payloadSHA := hex.EncodeToString(sum[:])
			if err := tx.SealContentSetDigest(csID, payloadSHA); err != nil {
				return err
			}
			d, err := tx.Document(staleDoc)
			if err != nil {
				return err
			}
			nowStr := f.now.Format(time.RFC3339Nano)
			defaultPage := "index.html"
			meta, _ := json.Marshal(map[string]any{
				"schema_version": "1.0",
				"viewer_profile": "html_js_v1",
				"source_basis":   "unverified",
				"document":       map[string]any{"id": staleDoc, "project_id": proj, "title": "StaleTarget", "purpose": "explanation"},
				"version":        map[string]any{"id": staleDoc2Ver, "base_version_id": staleVer1, "source_intent": nil, "created_at": nowStr},
				"content":        map[string]any{"default_page": defaultPage, "inventory": "/api/v1/versions/" + staleDoc2Ver + "/files", "payload_sha256": payloadSHA},
			})
			return tx.FinalizeImport(
				domain.ImportIntent{
					JobID: mustID(), ProjectID: proj, DocumentID: staleDoc, VersionID: staleDoc2Ver, BaseVersionID: staleVer1,
					NewDocument: false, DocumentRevision: d.Revision, ContentSetID: csID, PayloadSHA: payloadSHA,
					Title: "StaleTarget", DocumentPurpose: "explanation", CreatedAt: nowStr,
				},
				domain.Version{
					ID: staleDoc2Ver, DocumentID: staleDoc, BaseVersionID: staleVer1,
					ContentSetID: csID, Title: "StaleTarget", DefaultPage: &defaultPage, ViewerProfile: "default",
					SourceBasis: "unverified", Metadata: meta, PayloadSHA: payloadSHA, ManifestSHA: v2Obj.Hash, DocumentPurpose: "explanation",
				},
			)
		})).To(Succeed())

		_, err = f.mgr.AcceptTextCorrection(f.ctx, "", fStale.ID, fStale.ETag)
		Expect(err).To(MatchError(domain.ErrManagerStaleBase))

		// N2: Propose archive on v1 -> publish v2 -> settle under archive_proposal=auto -> v2 stays active (blocked/document_updated).
		f.commitConfigChanges(map[string]any{
			"maintenance": map[string]any{"auto_apply": map[string]any{"archive_proposal": "auto"}},
		})
		archStaleDoc, archStaleV1 := f.seedDoc(proj, "ArchiveStaleDoc", "active", map[string]string{"index.html": "<p>v1</p>"})
		credN2, err := f.mgr.IssueCredential(f.ctx, "att-n2-stale", "codex", time.Hour, f.tmpDir+"/cred-n2.json")
		Expect(err).NotTo(HaveOccurred())
		fArchStale, err := f.mgr.ProposeLifecycle(f.ctx, credN2, ProposeLifecycleArgsSample(archStaleDoc, archStaleV1, "archive", "historical", nil))
		Expect(err).NotTo(HaveOccurred())

		// Publish v2 onto archStaleDoc before settling att-n2-stale.
		archStaleV2 := mustID()
		var n2Obj domain.Object
		_, err = f.store.Put(f.ctx, strings.NewReader("<p>v2 updated</p>"), func(tx app.WriteTx, o domain.Object) error {
			n2Obj = o
			return tx.AcquirePin(domain.Pin{ID: "seed-n2:" + archStaleV2, Kind: "import", OwnerID: archStaleV2, Hash: o.Hash})
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			csID := "cs-n2-" + mustID()
			if err := tx.CreateContentSet(csID, app.EmptyInventorySHA256); err != nil {
				return err
			}
			entry := domain.Entry{ContentSetID: csID, Path: "index.html", Kind: "file", Hash: n2Obj.Hash, Size: n2Obj.Size}
			if err := tx.StageEntry(entry); err != nil {
				return err
			}
			line, err := importer.InventoryLine(entry)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(line)
			payloadSHA := hex.EncodeToString(sum[:])
			if err := tx.SealContentSetDigest(csID, payloadSHA); err != nil {
				return err
			}
			d, err := tx.Document(archStaleDoc)
			if err != nil {
				return err
			}
			nowStr := f.now.Format(time.RFC3339Nano)
			defaultPage := "index.html"
			meta, _ := json.Marshal(map[string]any{
				"schema_version": "1.0",
				"viewer_profile": "html_js_v1",
				"source_basis":   "unverified",
				"document":       map[string]any{"id": archStaleDoc, "project_id": proj, "title": "ArchiveStaleDoc", "purpose": "explanation"},
				"version":        map[string]any{"id": archStaleV2, "base_version_id": archStaleV1, "source_intent": nil, "created_at": nowStr},
				"content":        map[string]any{"default_page": defaultPage, "inventory": "/api/v1/versions/" + archStaleV2 + "/files", "payload_sha256": payloadSHA},
			})
			return tx.FinalizeImport(
				domain.ImportIntent{
					JobID: mustID(), ProjectID: proj, DocumentID: archStaleDoc, VersionID: archStaleV2, BaseVersionID: archStaleV1,
					NewDocument: false, DocumentRevision: d.Revision, ContentSetID: csID, PayloadSHA: payloadSHA,
					Title: "ArchiveStaleDoc", DocumentPurpose: "explanation", CreatedAt: nowStr,
				},
				domain.Version{
					ID: archStaleV2, DocumentID: archStaleDoc, BaseVersionID: archStaleV1,
					ContentSetID: csID, Title: "ArchiveStaleDoc", DefaultPage: &defaultPage, ViewerProfile: "default",
					SourceBasis: "unverified", Metadata: meta, PayloadSHA: payloadSHA, ManifestSHA: n2Obj.Hash, DocumentPurpose: "explanation",
				},
			)
		})).To(Succeed())

		Expect(f.mgr.RecordAttemptFacts(f.ctx, credN2.AttemptID, domain.ManagerAttemptFacts{HasFinalOutput: true})).To(Succeed())
		resN2, err := f.mgr.SettleAttemptFindings(f.ctx, credN2.AttemptID)
		Expect(err).NotTo(HaveOccurred())
		Expect(resN2.Applied).To(Equal(0))
		Expect(resN2.Held).To(Equal(1))
		Expect(f.docLifecycle(archStaleDoc).Lifecycle).To(Equal("active"))
		vArchStale, err := f.mgr.GetProposal(f.ctx, fArchStale.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(vArchStale.Status).To(Equal("blocked"))
		Expect(vArchStale.Reason).To(Equal("document_updated"))
	})

	It("persists insert-only missing cross-project permissions_revisions via UpdateScanRun so owner approves A->B relation from a project-A manager run (R6 N1)", func() {
		f := newFixture()
		projA := f.createProject("ProjA-Cross")
		projB := f.createProject("ProjB-Cross")
		docA, verA := f.seedDoc(projA, "DocA", "active", map[string]string{"index.html": "<html><body><p>Doc A body.</p></body></html>"})
		docB, verB := f.seedDoc(projB, "DocB", "active", map[string]string{"index.html": "<html><body><p>Doc B body.</p></body></html>"})

		jobID := mustID()
		attID := mustID()
		nowStr := f.now.Format(time.RFC3339Nano)
		var origRevA int64
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			scA, err := tx.Scope(projA)
			if err != nil {
				return err
			}
			origRevA = scA.Project.PermissionsRevision
			lib, err := tx.Library()
			if err != nil {
				return err
			}
			authSt, err := tx.AuthState()
			if err != nil {
				return err
			}
			scopeRaw, _ := json.Marshal(map[string]any{
				"scope_kind": "project", "project_ids": []string{projA},
				"provider_id": "codex", "principal_id": authSt.OwnerID,
				"auth_epoch":       authSt.AuthEpoch,
				"credential_scope": domain.CredentialScope{Kind: "owner"},
				"purpose":          "body",
				"target":           json.RawMessage(`{}`),
				"request_sha256":   strings.Repeat("9", 64),
				"invocation":       domain.ProviderInvocation{Prompt: "inspect"},
			})
			if err := tx.CreateJob(domain.Job{ID: jobID, Kind: "scan", ConfigRevision: 1, Scope: scopeRaw, Permissions: map[string]int64{projA: origRevA}}); err != nil {
				return err
			}
			reqScope := domain.ScanRequestedScope{RunKind: "manager", Scope: "project", ProjectIDs: []string{projA}}
			reqScopeRaw, _ := json.Marshal(reqScope)
			if err := tx.CreateScanRun(domain.ScanRun{
				JobID: jobID, PrincipalID: f.ownerID, AuthKind: "owner",
				ScopeHash:          domain.ManagementDigest([]string{jobID}),
				RequestedScopeJSON: reqScopeRaw, RequestedScope: reqScope,
				ConfigRevision: 1, PermissionsRevisions: map[string]int64{projA: origRevA},
				CapturedAt: nowStr, UpdatedAt: nowStr,
			}, nil); err != nil {
				return err
			}
			claimed, err := tx.ClaimJob(jobID)
			if err != nil {
				return err
			}
			if err := tx.PrepareProviderAttempt(domain.ProviderAttempt{
				ID: attID, JobID: claimed.ID, Provider: "codex", Generation: claimed.AttemptGeneration,
				State: "prepared", Runtime: lib.RuntimeGeneration, RequestSHA: strings.Repeat("9", 64),
			}, nil); err != nil {
				return err
			}
			return tx.DispatchProviderAttempt(attID)
		})).To(Succeed())

		cred, err := f.mgr.IssueCredential(f.ctx, attID, "codex", time.Hour, f.tmpDir+"/cred-r6-n1.json")
		Expect(err).NotTo(HaveOccurred())
		fRel, err := f.mgr.ProposeRelation(f.ctx, cred, ProposeRelationArgsSample(docA, verA, docB, verB))
		Expect(err).NotTo(HaveOccurred())
		Expect(fRel.JobID).To(Equal(jobID))

		// Verify both projA and projB persisted and UpdateScanRun never overwrites origRevA.
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			sr, err := tx.ScanRun(jobID)
			Expect(err).NotTo(HaveOccurred())
			Expect(sr.PermissionsRevisions).To(HaveKeyWithValue(projA, origRevA))
			Expect(sr.PermissionsRevisions).To(HaveKey(projB))
			sr.PermissionsRevisions[projA] = origRevA + 99
			sr.Stage = "complete"
			sr.UpdatedAt = nowStr
			Expect(tx.UpdateScanRun(sr)).To(Succeed())
			reloaded, err := tx.ScanRun(jobID)
			Expect(err).NotTo(HaveOccurred())
			Expect(reloaded.PermissionsRevisions[projA]).To(Equal(origRevA))
			Expect(reloaded.PermissionsRevisions).To(HaveKey(projB))
			j, err := tx.JobRow(jobID)
			Expect(err).NotTo(HaveOccurred())
			return tx.FinishJob(jobID, j.AttemptGeneration, "", nil)
		})).To(Succeed())

		// Owner approves cross-project relation A -> B without 409 owner_basis_unverified.
		scanSvc := scan.New(f.store, f.auth, f.store, nil)
		scanSvc.Now = func() time.Time { return f.now }
		view, err := f.mgr.GetProposal(f.ctx, fRel.ID)
		Expect(err).NotTo(HaveOccurred())
		approveResp, err := scanSvc.FindingAction(f.ctx, f.ownerTok, mustID(), view.FindingID, view.ETag, "approve", []byte(`{"decision":"approve"}`))
		Expect(err).NotTo(HaveOccurred())
		Expect(approveResp.Status).To(Equal(200))
		after, err := f.mgr.GetProposal(f.ctx, fRel.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(after.Status).To(Equal("applied"))
	})

	It("persists cited cross-project evidence permissions_revisions on project-scoped manager runs so owner approval succeeds (R7 F1)", func() {
		f := newFixture()
		projA := f.createProject("ProjA-Ev")
		projB := f.createProject("ProjB-Ev")
		docA, verA := f.seedDoc(projA, "DocA-Ev", "active", map[string]string{"index.html": "<html><body><p>Doc A body.</p></body></html>"})
		_, verB := f.seedDoc(projB, "DocB-Ev", "active", map[string]string{"index.html": "<html><body><p>Doc B body.</p></body></html>"})

		jobID := mustID()
		attID := mustID()
		nowStr := f.now.Format(time.RFC3339Nano)
		var origRevA int64
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			scA, err := tx.Scope(projA)
			if err != nil {
				return err
			}
			origRevA = scA.Project.PermissionsRevision
			lib, err := tx.Library()
			if err != nil {
				return err
			}
			authSt, err := tx.AuthState()
			if err != nil {
				return err
			}
			scopeRaw, _ := json.Marshal(map[string]any{
				"scope_kind": "project", "project_ids": []string{projA},
				"provider_id": "codex", "principal_id": authSt.OwnerID,
				"auth_epoch":       authSt.AuthEpoch,
				"credential_scope": domain.CredentialScope{Kind: "owner"},
				"purpose":          "body",
				"target":           json.RawMessage(`{}`),
				"request_sha256":   strings.Repeat("8", 64),
				"invocation":       domain.ProviderInvocation{Prompt: "inspect"},
			})
			if err := tx.CreateJob(domain.Job{ID: jobID, Kind: "scan", ConfigRevision: 1, Scope: scopeRaw, Permissions: map[string]int64{projA: origRevA}}); err != nil {
				return err
			}
			reqScope := domain.ScanRequestedScope{RunKind: "manager", Scope: "project", ProjectIDs: []string{projA}}
			reqScopeRaw, _ := json.Marshal(reqScope)
			if err := tx.CreateScanRun(domain.ScanRun{
				JobID: jobID, PrincipalID: f.ownerID, AuthKind: "owner",
				ScopeHash:          domain.ManagementDigest([]string{jobID}),
				RequestedScopeJSON: reqScopeRaw, RequestedScope: reqScope,
				ConfigRevision: 1, PermissionsRevisions: map[string]int64{projA: origRevA},
				CapturedAt: nowStr, UpdatedAt: nowStr,
			}, nil); err != nil {
				return err
			}
			claimed, err := tx.ClaimJob(jobID)
			if err != nil {
				return err
			}
			if err := tx.PrepareProviderAttempt(domain.ProviderAttempt{
				ID: attID, JobID: claimed.ID, Provider: "codex", Generation: claimed.AttemptGeneration,
				State: "prepared", Runtime: lib.RuntimeGeneration, RequestSHA: strings.Repeat("8", 64),
			}, nil); err != nil {
				return err
			}
			return tx.DispatchProviderAttempt(attID)
		})).To(Succeed())

		cred, err := f.mgr.IssueCredential(f.ctx, attID, "codex", time.Hour, f.tmpDir+"/cred-r7-f1.json")
		Expect(err).NotTo(HaveOccurred())
		fTopic, err := f.mgr.ProposeTopic(f.ctx, cred, appmanager.ProposeTopicArgs{
			DocumentID: docA,
			VersionID:  verA,
			Topic:      "cross-project-evidence-topic",
			Rationale:  "cites project B evidence version",
			Evidence:   []domain.FindingEvidence{{Kind: "explanation", VersionID: verB}},
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(fTopic.JobID).To(Equal(jobID))

		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			sr, err := tx.ScanRun(jobID)
			Expect(err).NotTo(HaveOccurred())
			Expect(sr.PermissionsRevisions).To(HaveKeyWithValue(projA, origRevA))
			Expect(sr.PermissionsRevisions).To(HaveKey(projB))
			j, err := tx.JobRow(jobID)
			Expect(err).NotTo(HaveOccurred())
			return tx.FinishJob(jobID, j.AttemptGeneration, "", nil)
		})).To(Succeed())

		scanSvc := scan.New(f.store, f.auth, f.store, nil)
		scanSvc.Now = func() time.Time { return f.now }
		view, err := f.mgr.GetProposal(f.ctx, fTopic.ID)
		Expect(err).NotTo(HaveOccurred())
		approveResp, err := scanSvc.FindingAction(f.ctx, f.ownerTok, mustID(), view.FindingID, view.ETag, "approve", []byte(`{"decision":"approve"}`))
		Expect(err).NotTo(HaveOccurred())
		Expect(approveResp.Status).To(Equal(200))
		after, err := f.mgr.GetProposal(f.ctx, fTopic.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(after.Status).To(Equal("applied"))
	})
})

func jsonNumber(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func ProposeLifecycleArgsSample(docID, verID, op, reason string, replacing *string) appmanager.ProposeLifecycleArgs {
	return appmanager.ProposeLifecycleArgs{
		DocumentID:          docID,
		VersionID:           verID,
		Operation:           op,
		ReasonClass:         reason,
		ReplacingDocumentID: replacing,
		Rationale:           "test lifecycle proposal rationale",
		Evidence:            []domain.FindingEvidence{{Kind: "explanation", VersionID: verID}},
	}
}

func ProposeRelationArgsSample(fromDoc, fromVer, toDoc, toVer string) appmanager.ProposeRelationArgs {
	return appmanager.ProposeRelationArgs{
		DocumentID:       fromDoc,
		VersionID:        fromVer,
		TargetDocumentID: toDoc,
		TargetVersionID:  toVer,
		RelationType:     "related",
		MechanismKey:     "mech-" + fromVer + "-" + toVer,
		Rationale:        "test relation rationale",
		Evidence:         []domain.FindingEvidence{{Kind: "explanation", VersionID: fromVer}},
	}
}

func ProposeTextCorrectionArgsSample(docID, verID, pagePath, oldText, newText string) appmanager.ProposeTextCorrectionArgs {
	return appmanager.ProposeTextCorrectionArgs{
		DocumentID:    docID,
		BaseVersionID: verID,
		PagePath:      pagePath,
		OldText:       oldText,
		NewText:       newText,
		Rationale:     "test text correction rationale",
		Evidence:      []domain.FindingEvidence{{Kind: "explanation", VersionID: verID, PagePath: pagePath}},
	}
}
