package manager_integration_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/adapters/ai/dolgorae"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

var i5RefPattern = regexp.MustCompile(`^aq:[a-z][a-z0-9]{0,31}:[a-z][a-z0-9-]{0,31}:[A-Za-z0-9][A-Za-z0-9._-]{0,186}$`)

type strictRT struct{ handler http.Handler }

func (rt strictRT) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	rt.handler.ServeHTTP(rec, req)
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

type strictDolgoraeFake struct {
	mu             sync.Mutex
	loseSubmit     bool
	denialFollowUp bool
	sessions       map[string]*dolgorae.SessionSnapshot
	turns          map[string][]*dolgorae.TurnRecord
	closeCalls     int
	purgeCalls     int
	listTurnHits   int
	resultHits     int
	lastErr        string
	seq            int
}

func newStrictFake() *strictDolgoraeFake {
	return &strictDolgoraeFake{
		sessions: map[string]*dolgorae.SessionSnapshot{},
		turns:    map[string][]*dolgorae.TurnRecord{},
	}
}

func sPtr[T any](v T) *T { return &v }

func (f *strictDolgoraeFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")

	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v2/sessions":
		var raw map[string]any
		Expect(json.NewDecoder(r.Body).Decode(&raw)).To(Succeed())
		// Reject JSON null arrays strictly like Rust Vec<T>.
		if c, ok := raw["constraints"].(map[string]any); ok {
			if ts, ok := c["tool_surface"].(map[string]any); ok {
				if v, ok := ts["value"].(map[string]any); ok {
					if v["allowed_mcp_servers"] == nil {
						f.lastErr = "allowed_mcp_servers was null"
						w.WriteHeader(400)
						_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "BAD_REQUEST", "message": f.lastErr}})
						return
					}
				}
			}
		}
		if raw["mcp_servers"] == nil {
			f.lastErr = "mcp_servers was null"
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "BAD_REQUEST", "message": f.lastErr}})
			return
		}
		ws, _ := raw["workspace"].(string)
		if info, err := os.Stat(ws); err != nil || !info.IsDir() {
			f.lastErr = "workspace does not exist: " + ws
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "BAD_REQUEST", "message": f.lastErr}})
			return
		}
		refs, _ := raw["context_refs"].([]any)
		var refStrs []string
		for _, rr := range refs {
			s, _ := rr.(string)
			if !i5RefPattern.MatchString(s) {
				f.lastErr = "invalid context_ref: " + s
				w.WriteHeader(400)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "BAD_REQUEST", "message": f.lastErr}})
				return
			}
			refStrs = append(refStrs, s)
		}
		f.seq++
		sid := "sess-int-" + string(rune('0'+f.seq))
		code0 := 0
		_ = code0
		snap := &dolgorae.SessionSnapshot{
			SessionID:   sid,
			Driver:      domain.DolgoraeDriverClaude,
			Workspace:   ws,
			Status:      "active",
			ContextRefs: refStrs,
			EffectiveSettings: dolgorae.SessionEffectiveSettings{
				WorkingDirectory:     dolgorae.EffectiveSetting[string]{Value: sPtr(ws), Evidence: domain.EvidenceDolgoraeEnforced},
				WriteScope:           dolgorae.EffectiveSetting[string]{Value: sPtr("none"), Evidence: domain.EvidenceDolgoraeEnforced},
				ReadScope:            dolgorae.EffectiveSetting[string]{Value: sPtr("workspace_only"), Evidence: domain.EvidenceDolgoraeEnforced},
				NetworkAccess:        dolgorae.EffectiveSetting[bool]{Value: sPtr(false), Evidence: domain.EvidenceDolgoraeEnforced},
				WebSearch:            dolgorae.EffectiveSetting[bool]{Value: sPtr(false), Evidence: domain.EvidenceProviderReported},
				NonPersistentHistory: dolgorae.EffectiveSetting[bool]{Value: sPtr(true), Evidence: domain.EvidenceDolgoraeEnforced},
				AuthMode:             dolgorae.EffectiveAuthMode{Value: "subscription", Evidence: domain.EvidenceProviderReported},
				ToolSurface: dolgorae.EffectiveSetting[dolgorae.ToolSurfaceReport]{
					Value:    &dolgorae.ToolSurfaceReport{NativeTools: sPtr("none"), Form: "removed", Enforcer: "provider"},
					Evidence: domain.EvidenceProviderReported,
				},
				ConfigIsolation: dolgorae.ConfigIsolationReport{
					Group1: dolgorae.EffectiveSetting[dolgorae.ConfigIsolationGroup1]{
						Value:    &dolgorae.ConfigIsolationGroup1{Isolated: true, HooksRemoved: true, PluginsRemoved: true, UserMCPServersRemoved: true},
						Evidence: domain.EvidenceDolgoraeEnforced,
					},
				},
				DriverBinary: dolgorae.EffectiveSetting[dolgorae.DriverBinaryIdentity]{
					Value:    &dolgorae.DriverBinaryIdentity{Path: sPtr("/bin/claude"), SHA256: sPtr(strings.Repeat("a", 64)), Version: sPtr("2.1.356"), Qualified: true},
					Evidence: domain.EvidenceDolgoraeEnforced,
				},
			},
		}
		f.sessions[sid] = snap
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(snap)
	case r.Method == http.MethodGet && r.URL.Path == "/v2/sessions":
		ref := r.URL.Query().Get("context_ref")
		out := []dolgorae.SessionSnapshot{}
		for _, s := range f.sessions {
			for _, cr := range s.ContextRefs {
				if ref == "" || cr == ref {
					out = append(out, *s)
					break
				}
			}
		}
		_ = json.NewEncoder(w).Encode(dolgorae.ListSessionsResponse{Sessions: out})
	case strings.HasPrefix(r.URL.Path, "/v2/sessions/"):
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v2/sessions/"), "/")
		sid := parts[0]
		switch {
		case len(parts) == 1 && r.Method == http.MethodDelete:
			f.closeCalls++
			code0 := 0
			snap := f.sessions[sid]
			snap.Status = "closed"
			snap.ExitProof = &dolgorae.ExitProof{LeaderExit: dolgorae.LeaderExitStatus{Kind: "code", Code: &code0}, PGIDEmpty: "empty"}
			_ = json.NewEncoder(w).Encode(snap)
		case len(parts) == 2 && parts[1] == "purge" && r.Method == http.MethodPost:
			f.purgeCalls++
			_ = json.NewEncoder(w).Encode(dolgorae.PurgeSessionResponse{SessionID: sid, Purged: true, PurgedAt: "2026-12-24T00:00:00Z"})
		case len(parts) == 2 && parts[1] == "turns" && r.Method == http.MethodPost:
			list := f.turns[sid]
			idx := len(list) + 1
			tid := "turn-" + sid + "-" + string(rune('0'+idx))
			status := "completed"
			if f.denialFollowUp && idx == 1 {
				status = "completed_after_denial"
			}
			f.turns[sid] = append(list, &dolgorae.TurnRecord{TurnID: tid, SessionID: sid, Status: status})
			if f.loseSubmit {
				w.WriteHeader(500)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "INTERNAL_ERROR", "message": "connection reset"}})
				return
			}
			w.WriteHeader(202)
			_ = json.NewEncoder(w).Encode(dolgorae.TurnAccepted{SessionID: sid, TurnID: tid, Revision: 1, HeadCursor: "1"})
		case len(parts) == 2 && parts[1] == "turns" && r.Method == http.MethodGet:
			f.listTurnHits++
			list := []dolgorae.TurnRecord{}
			for _, t := range f.turns[sid] {
				list = append(list, *t)
			}
			_ = json.NewEncoder(w).Encode(dolgorae.TurnListResponse{SessionID: sid, Revision: 1, HeadCursor: "1", Turns: list})
		case len(parts) == 3 && parts[1] == "turns" && r.Method == http.MethodGet:
			tid := parts[2]
			for _, t := range f.turns[sid] {
				if t.TurnID == tid {
					_ = json.NewEncoder(w).Encode(t)
					return
				}
			}
			w.WriteHeader(404)
		case len(parts) == 4 && parts[1] == "turns" && parts[3] == "result" && r.Method == http.MethodGet:
			f.resultHits++
			tid := parts[2]
			var target *dolgorae.TurnRecord
			for _, t := range f.turns[sid] {
				if t.TurnID == tid {
					target = t
					break
				}
			}
			if target == nil {
				w.WriteHeader(404)
				return
			}
			_ = json.NewEncoder(w).Encode(dolgorae.TurnResult{
				SessionID:        sid,
				Revision:         1,
				HeadCursor:       "1",
				Turn:             *target,
				AssistantMessage: &dolgorae.TurnAssistantOutput{Cursor: "1", CreatedAt: "2026-12-24T00:00:00Z", InlineText: sPtr("ok from dolgorae")},
			})
		}
	}
}

type staticClock struct{ t time.Time }

func (c staticClock) Now() time.Time { return c.t }
func (c staticClock) After(time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	ch <- c.t
	return ch
}

var _ = Describe("Dolgorae adapter + ProviderCoordinator + real SQLite (TASK-012-05 R1)", Label("integration"), func() {
	It("persists pre-turn audit, settles result_saved, updates exit_proof/purge, and leaves lost-response sessions open", func() {
		f := newFixture()
		projID := f.createProject("Dolgorae Test")
		cfgRev := f.commitConfigChanges(map[string]any{
			"ai": map[string]any{
				"enabled":  true,
				"defaults": map[string]any{"manager": "claude"},
			},
			"projects": map[string]any{
				projID: map[string]any{
					"provider_id": "claude",
				},
			},
		})
		f.setAutoApplyPolicy(projID, "propose", "propose")
		cfgRev++
		docID, verID := f.seedDoc(projID, "Dolgorae Sample", "active", map[string]string{"index.html": "<html><body><p>Sample</p></body></html>"})
		fake := newStrictFake()
		cli := dolgorae.NewClient(strictRT{handler: fake})
		reg := dolgorae.NewRegistry(dolgorae.RegistryOptions{
			Client:        cli,
			Store:         f.store,
			WorkspaceRoot: f.tmpDir + "/dolgorae-ws",
			Clock:         staticClock{t: f.now},
		})
		f.store.SetProviderRegistry(reg.Declarations())

		htmlBytes := []byte("<html><body><p>Sample</p></body></html>")
		hSum := sha256.Sum256(htmlBytes)
		docHash := hex.EncodeToString(hSum[:])
		docSize := int64(len(htmlBytes))
		var authEpoch string
		var permRev int64
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			st, err := tx.AuthState()
			if err != nil {
				return err
			}
			authEpoch = st.AuthEpoch
			sc, err := tx.Scope(projID)
			if err != nil {
				return err
			}
			permRev = sc.Project.PermissionsRevision
			return nil
		})).To(Succeed())

		makeMaintJob := func(jobID, scanID, itemID string) {
			nomCard := domain.MaintenanceNominationCard{
				UnitID:          "u01",
				ItemID:          "it-" + itemID,
				UnitKind:        "version",
				ProjectID:       projID,
				DocumentID:      docID,
				VersionID:       verID,
				ObjectHash:      docHash,
				ByteSize:        docSize,
				Title:           "Dolgorae Sample",
				BodyExcerpt:     "Sample",
				ExcerptCoverage: "complete",
				TotalBodyBytes:  int(docSize),
			}
			projCard := domain.MaintenanceProjectedCard{
				UnitID:          nomCard.UnitID,
				UnitKind:        nomCard.UnitKind,
				ProjectID:       nomCard.ProjectID,
				VersionID:       nomCard.VersionID,
				Title:           nomCard.Title,
				BodyExcerpt:     nomCard.BodyExcerpt,
				ExcerptCoverage: nomCard.ExcerptCoverage,
				TotalBodyBytes:  nomCard.TotalBodyBytes,
			}
			cards := []domain.MaintenanceProjectedCard{projCard}
			cardsJSON, _ := json.Marshal(cards)
			cSum := sha256.Sum256(cardsJSON)
			cardDigest := "sha256:" + hex.EncodeToString(cSum[:])
			promptObj := struct {
				Consumer string                            `json:"consumer"`
				Cards    []domain.MaintenanceProjectedCard `json:"cards"`
			}{Consumer: "managed-maintenance-nomination", Cards: cards}
			promptJSON, _ := json.Marshal(promptObj)
			exp := domain.MaintenanceExplanation{
				Role:       "card",
				UnitID:     nomCard.UnitID,
				UnitKind:   nomCard.UnitKind,
				ItemID:     nomCard.ItemID,
				ProjectID:  projID,
				DocumentID: docID,
				VersionID:  verID,
				Title:      nomCard.Title,
				ObjectHash: docHash,
				Size:       docSize,
			}
			inv := domain.ProviderInvocation{
				Prompt: string(promptJSON),
				Maintenance: &domain.MaintenanceInvocation{
					Mode:              domain.MaintenanceModeSemanticNomination,
					ScanJobID:         scanID,
					ItemID:            itemID,
					BatchID:           itemID,
					BatchItemIDs:      []string{nomCard.ItemID},
					CardPayloadDigest: cardDigest,
					UnitKind:          "version",
					ProjectID:         projID,
					DocumentID:        docID,
					VersionID:         verID,
					SourceMode:        "explanation_only",
					Explanations:      []domain.MaintenanceExplanation{exp},
				},
			}
			target := json.RawMessage(`{"action":"maintenance","project_id":"` + projID + `","document_id":"` + docID + `","version_id":"` + verID + `","scan_job_id":"` + scanID + `","item_id":"` + itemID + `"}`)
			reqSHA, sErr := domain.ProviderSemanticRequestSHA(domain.ProviderClaude, f.ownerID, target, inv, nil)
			Expect(sErr).NotTo(HaveOccurred())
			scopeBytes, sErr := json.Marshal(domain.ProviderScope{
				Purpose:         "body",
				ProviderID:      domain.ProviderClaude,
				PrincipalID:     f.ownerID,
				AuthEpoch:       authEpoch,
				CredentialScope: domain.CredentialScope{Kind: "owner"},
				Target:          target,
				RequestSHA:      reqSHA,
				Invocation:      &inv,
			})
			Expect(sErr).NotTo(HaveOccurred())
			intent := domain.MaintenanceIntent{
				JobID:             jobID,
				ScanJobID:         scanID,
				ItemID:            itemID,
				Mode:              domain.MaintenanceModeSemanticNomination,
				BatchID:           itemID,
				BatchItemIDs:      []string{nomCard.ItemID},
				CardPayloadDigest: cardDigest,
				Cards:             []domain.MaintenanceNominationCard{nomCard},
				UnitKind:          "version",
				ProjectID:         projID,
				DocumentID:        docID,
				VersionID:         verID,
				SourceMode:        "explanation_only",
				AdmissionReady:    true,
			}
			nowStr := f.now.UTC().Format(time.RFC3339Nano)
			Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
				if err := tx.CreateJob(domain.Job{ID: scanID, Kind: "scan", ConfigRevision: cfgRev, Permissions: map[string]int64{projID: permRev}}); err != nil {
					return err
				}
				if err := tx.CreateScanRun(domain.ScanRun{
					JobID:          scanID,
					PrincipalID:    f.ownerID,
					AuthKind:       "owner",
					ScopeHash:      strings.Repeat("d", 64),
					RequestedScope: domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}},
					EffectivePolicy: domain.ScanPolicySnapshot{
						AutoApply: domain.ScanAutoApplyPolicy{
							RelatedExplanation: "propose",
							TopicAssignment:    "propose",
						},
					},
					ConfigRevision:       cfgRev,
					PermissionsRevisions: map[string]int64{projID: permRev},
					Stage:                "inspect",
					CapturedAt:           nowStr,
					UpdatedAt:            nowStr,
				}, nil); err != nil {
					return err
				}
				if err := tx.PutJobItem(domain.JobItem{
					JobID:      scanID,
					ItemID:     nomCard.ItemID,
					Ordinal:    1,
					ProjectID:  projID,
					DocumentID: docID,
					VersionID:  verID,
					UnitKind:   "version",
					Stage:      "inspect",
					State:      "pending",
				}); err != nil {
					return err
				}
				return tx.CreateMaintenanceJob(domain.Job{
					ID:             jobID,
					Kind:           "maintenance",
					ParentID:       scanID,
					State:          "queued",
					Scope:          scopeBytes,
					ConfigRevision: cfgRev,
					Permissions:    map[string]int64{projID: permRev},
				}, intent)
			})).To(Succeed())
		}

		// 1. Happy path through real ProviderCoordinator -> SQLite persistence.
		makeMaintJob("job-dolg-ok", "scan-dolg-ok", "batch-ok")

		coord := &work.ProviderCoordinator{
			Store:    f.store,
			Bytes:    f.store,
			Registry: reg,
		}
		Expect(coord.Process(f.ctx, "job-dolg-ok")).To(Succeed())
		Expect(fake.lastErr).To(BeEmpty())
		Expect(fake.closeCalls).To(Equal(1))
		Expect(fake.purgeCalls).To(Equal(1))

		var savedAttempt domain.ProviderAttempt
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			atts, err := tx.ProviderAttempts("job-dolg-ok")
			if err != nil {
				return err
			}
			Expect(atts).To(HaveLen(1))
			savedAttempt = atts[0]
			return nil
		})).To(Succeed())
		Expect(savedAttempt.State).To(Equal("result_saved"))
		Expect(savedAttempt.ResultHash).To(HaveLen(64))
		Expect(savedAttempt.Transport).NotTo(BeNil())
		Expect(savedAttempt.Transport.Sandbox).To(Equal("read-only"))
		Expect(savedAttempt.Transport.Dolgorae).NotTo(BeNil())
		Expect(savedAttempt.Transport.Dolgorae.GatesPassed).To(BeTrue())
		Expect(savedAttempt.Transport.Dolgorae.ExitProof.WorkspaceCaptureAllowed).To(BeTrue())
		Expect(savedAttempt.Transport.Dolgorae.Purge.Confirmed).To(BeTrue())

		// 2. N1: completed_after_denial follow-up + Execute/Reconcile keeps turn 1 as RequestID.
		fake.denialFollowUp = true
		makeMaintJob("job-dolg-denial", "scan-dolg-denial", "batch-denial")
		Expect(coord.Process(f.ctx, "job-dolg-denial")).To(Succeed())
		var denialAttempt domain.ProviderAttempt
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			atts, err := tx.ProviderAttempts("job-dolg-denial")
			if err != nil {
				return err
			}
			Expect(atts).To(HaveLen(1))
			denialAttempt = atts[0]
			return nil
		})).To(Succeed())
		Expect(denialAttempt.State).To(Equal("result_saved"))
		Expect(denialAttempt.RequestID).To(Equal("turn-sess-int-2-1"))
		Expect(denialAttempt.Transport.Dolgorae.DenialFollowUp).To(BeTrue())
		Expect(denialAttempt.Transport.Dolgorae.FollowUpTurnID).To(Equal("turn-sess-int-2-2"))
		Expect(denialAttempt.Transport.Dolgorae.Purge.Confirmed).To(BeTrue())

		// Reconcile on completed_after_denial keeps turn 1 RequestID and follows turn 2 without conflict.
		drv, _ := reg.Driver(domain.ProviderClaude)
		denialRec, denialRecErr := drv.Reconcile(f.ctx, denialAttempt, true)
		Expect(denialRecErr).NotTo(HaveOccurred())
		Expect(denialRec.State).To(Equal("result_saved"))
		Expect(denialRec.RequestID).To(Equal("turn-sess-int-2-1"))
		_ = denialRec.Body.Close()

		// 3. Lost SubmitTurn response -> outcome_unknown, session is NOT closed or purged.
		fake.denialFollowUp = false
		fake.loseSubmit = true
		prevClose := fake.closeCalls
		prevPurge := fake.purgeCalls
		makeMaintJob("job-dolg-lost", "scan-dolg-lost", "batch-lost")
		Expect(coord.Process(f.ctx, "job-dolg-lost")).To(Succeed())
		Expect(fake.closeCalls).To(Equal(prevClose)) // unchanged!
		Expect(fake.purgeCalls).To(Equal(prevPurge)) // unchanged!

		var lostAttempt domain.ProviderAttempt
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			atts, err := tx.ProviderAttempts("job-dolg-lost")
			if err != nil {
				return err
			}
			Expect(atts).To(HaveLen(1))
			lostAttempt = atts[0]
			return nil
		})).To(Succeed())
		Expect(lostAttempt.State).To(Equal("outcome_unknown"))
		Expect(lostAttempt.Transport.Dolgorae.CallerRef).To(Equal("aq:haeryong:attempt:" + lostAttempt.ID))

		// Status-only reconciliation finds orphan via aq:haeryong:attempt:<id> without reading /result.
		prevResultHits := fake.resultHits
		recOut, recErr := drv.Reconcile(f.ctx, lostAttempt, false)
		Expect(recErr).NotTo(HaveOccurred())
		Expect(recOut.SessionID).To(Equal("sess-int-3"))
		Expect(fake.resultHits).To(Equal(prevResultHits))
	})
})
