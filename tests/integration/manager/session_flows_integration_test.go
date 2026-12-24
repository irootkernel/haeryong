package manager_integration_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/adapters/ai/dolgorae"
	httpmanager "haeryong.local/haeryong/internal/adapters/http/manager"
	appauth "haeryong.local/haeryong/internal/application/auth"
	appmanager "haeryong.local/haeryong/internal/application/manager"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

type sessionFake struct {
	mu                      sync.Mutex
	seq                     int
	sessions                map[string]*dolgorae.SessionSnapshot
	createReqs              map[string]dolgorae.CreateSessionRequest
	turnTexts               map[string][]string
	mailbox                 map[string][]dolgorae.MailboxMessage
	timeline                map[string][]dolgorae.TimelineItem
	turns                   map[string][]*dolgorae.TurnRecord
	outputs                 map[string]*dolgorae.TurnAssistantOutput
	exitProofBySess         map[string]*dolgorae.ExitProof
	webSearchUsed           bool
	webSearchQueries        []string
	webSearchURLs           []string
	webSearchNoInfo         bool
	denialAlways            bool
	selfNoteBody            string
	writeFiles              func(ws string)
	structuredOut           json.RawMessage
	structuredOutputOmitted bool
	inlineOut               string
	webToolName             string
	purgeCount              int
	closeCount              map[string]int
	executeTurns            int
	onFirstTurn             func(sid, ws string)
}

func newSessionFake() *sessionFake {
	return &sessionFake{
		sessions:        map[string]*dolgorae.SessionSnapshot{},
		createReqs:      map[string]dolgorae.CreateSessionRequest{},
		turnTexts:       map[string][]string{},
		mailbox:         map[string][]dolgorae.MailboxMessage{},
		timeline:        map[string][]dolgorae.TimelineItem{},
		turns:           map[string][]*dolgorae.TurnRecord{},
		outputs:         map[string]*dolgorae.TurnAssistantOutput{},
		exitProofBySess: map[string]*dolgorae.ExitProof{},
		closeCount:      map[string]int{},
		inlineOut:       `{"summary":"ok"}`,
	}
}

func (f *sessionFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")

	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v2/capabilities":
		_ = json.NewEncoder(w).Encode(dolgorae.CapabilitiesSnapshot{
			APIVersion: "v2",
			Drivers: []dolgorae.DriverCapabilities{
				{DriverID: domain.DolgoraeDriverCodex, CLIVersion: sPtr(domain.DolgoraeMinVersionCodex), MinimumVersion: sPtr(domain.DolgoraeMinVersionCodex), Available: true, Features: dolgorae.DriverFeatures{WorkspaceFileDeletion: sPtr(true), WebToolMode: "search_and_fetch"}},
				{DriverID: domain.DolgoraeDriverClaude, CLIVersion: sPtr(domain.DolgoraeMinVersionClaude), MinimumVersion: sPtr(domain.DolgoraeMinVersionClaude), Available: true, Features: dolgorae.DriverFeatures{WorkspaceFileDeletion: sPtr(false), WebToolMode: "search_only"}},
				{DriverID: domain.DolgoraeDriverAgy, CLIVersion: sPtr(domain.DolgoraeMinVersionAgy), MinimumVersion: sPtr(domain.DolgoraeMinVersionAgy), Available: true, Features: dolgorae.DriverFeatures{WorkspaceFileDeletion: sPtr(false), WebToolMode: "search_only"}},
			},
		})
	case r.Method == http.MethodPost && r.URL.Path == "/v2/sessions":
		var req dolgorae.CreateSessionRequest
		Expect(json.NewDecoder(r.Body).Decode(&req)).To(Succeed())
		Expect(req.MCPServers).NotTo(BeNil())
		if req.Constraints.ToolSurface != nil {
			Expect(req.Constraints.ToolSurface.Value.AllowedMCPServers).NotTo(BeNil())
		}
		f.seq++
		sid := fmt.Sprintf("sf-%d", f.seq)
		driver := domain.DolgoraeDriverCodex
		if req.Driver != nil {
			driver = *req.Driver
		}
		ver := domain.DolgoraeMinVersionCodex
		switch driver {
		case domain.DolgoraeDriverClaude:
			ver = domain.DolgoraeMinVersionClaude
		case domain.DolgoraeDriverAgy:
			ver = domain.DolgoraeMinVersionAgy
		}
		wsVal := "none"
		nativeVal := "none"
		if req.Constraints.WriteScope != nil {
			wsVal = req.Constraints.WriteScope.Value
		}
		if req.Constraints.ToolSurface != nil {
			nativeVal = req.Constraints.ToolSurface.Value.NativeTools
		}
		var allowedMCP []string
		var attached []dolgorae.AttachedMcpServer
		if req.Constraints.ToolSurface != nil {
			allowedMCP = req.Constraints.ToolSurface.Value.AllowedMCPServers
		}
		for _, srv := range req.MCPServers {
			attached = append(attached, dolgorae.AttachedMcpServer{
				Name:                       srv.Name,
				Attached:                   true,
				ToolCount:                  14,
				RunsOutsideProviderSandbox: true,
			})
		}

		// Mirror real provider differences: Agy reports 5 unverified ACP gates + unremovable web_search=true.
		ev := domain.EvidenceDolgoraeEnforced
		wsEv := domain.EvidenceProviderReported
		wsPresent := req.Constraints.WebSearch != nil && req.Constraints.WebSearch.Value
		readScope := "workspace_only"
		if driver == domain.DolgoraeDriverAgy {
			ev = domain.EvidenceUnverified
			wsPresent = true
			readScope = "unrestricted"
		}
		ciEv := ev
		mcpEv := domain.EvidenceProviderReported
		if driver == domain.DolgoraeDriverAgy {
			mcpEv = domain.EvidenceUnverified
		}
		var instrName, instrSHA *string
		if req.InlineInstructions != nil {
			n := req.InlineInstructions.Name
			sum := sha256.Sum256([]byte(req.InlineInstructions.Text))
			h := hex.EncodeToString(sum[:])
			instrName = &n
			instrSHA = &h
		}
		snap := &dolgorae.SessionSnapshot{
			SessionID:         sid,
			Driver:            driver,
			Workspace:         req.Workspace,
			Status:            "active",
			InstructionName:   instrName,
			InstructionSHA256: instrSHA,
			ContextRefs:       req.ContextRefs,
			EffectiveSettings: dolgorae.SessionEffectiveSettings{
				WorkingDirectory:     dolgorae.EffectiveSetting[string]{Value: sPtr(req.Workspace), Evidence: domain.EvidenceDolgoraeEnforced},
				WriteScope:           dolgorae.EffectiveSetting[string]{Value: sPtr(wsVal), Evidence: ev},
				ReadScope:            dolgorae.EffectiveSetting[string]{Value: sPtr(readScope), Evidence: ev},
				NetworkAccess:        dolgorae.EffectiveSetting[bool]{Value: sPtr(false), Evidence: ev},
				WebSearch:            dolgorae.EffectiveSetting[bool]{Value: sPtr(wsPresent), Evidence: wsEv},
				NonPersistentHistory: dolgorae.EffectiveSetting[bool]{Value: sPtr(true), Evidence: domain.EvidenceDolgoraeEnforced},
				AuthMode:             dolgorae.EffectiveAuthMode{Value: "subscription", Evidence: domain.EvidenceProviderReported},
				ToolSurface: dolgorae.EffectiveSetting[dolgorae.ToolSurfaceReport]{
					Value:    &dolgorae.ToolSurfaceReport{NativeTools: sPtr(nativeVal), AllowedMCPServers: allowedMCP, Form: "removed", Enforcer: "provider"},
					Evidence: ev,
				},
				MCPServers: dolgorae.EffectiveSetting[[]dolgorae.AttachedMcpServer]{
					Value:    &attached,
					Evidence: mcpEv,
				},
				ConfigIsolation: dolgorae.ConfigIsolationReport{
					Group1: dolgorae.EffectiveSetting[dolgorae.ConfigIsolationGroup1]{
						Value:    &dolgorae.ConfigIsolationGroup1{Isolated: true, HooksRemoved: true, PluginsRemoved: true, UserMCPServersRemoved: true},
						Evidence: ciEv,
					},
				},
				DriverBinary: dolgorae.EffectiveSetting[dolgorae.DriverBinaryIdentity]{
					Value:    &dolgorae.DriverBinaryIdentity{Path: sPtr("/bin/" + driver), SHA256: sPtr(strings.Repeat("b", 64)), Version: sPtr(ver), Qualified: true},
					Evidence: domain.EvidenceDolgoraeEnforced,
				},
			},
		}
		f.sessions[sid] = snap
		f.createReqs[sid] = req
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(snap)

	case strings.HasPrefix(r.URL.Path, "/v2/sessions/"):
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v2/sessions/"), "/")
		sid := parts[0]
		switch {
		case len(parts) == 2 && parts[1] == "mailbox" && r.Method == http.MethodPost:
			var req dolgorae.PostMailboxRequest
			Expect(json.NewDecoder(r.Body).Decode(&req)).To(Succeed())
			Expect(req.ArtifactIDs).NotTo(BeNil())
			mid := fmt.Sprintf("msg-%s-%d", sid, len(f.mailbox[sid])+1)
			msg := dolgorae.MailboxMessage{
				MessageID:  mid,
				Cursor:     fmt.Sprintf("%d", len(f.mailbox[sid])+1),
				SessionID:  sid,
				Kind:       req.Kind,
				SenderKind: "host",
				Subject:    req.Subject,
				InlineBody: sPtr(req.Body),
				CreatedAt:  "2026-12-24T00:00:00Z",
			}
			f.mailbox[sid] = append(f.mailbox[sid], msg)
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(msg)
		case len(parts) == 2 && parts[1] == "mailbox" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(dolgorae.MailboxPage{
				HighestCursor: fmt.Sprintf("%d", len(f.mailbox[sid])),
				Messages:      f.mailbox[sid],
			})
		case len(parts) == 2 && parts[1] == "timeline" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(dolgorae.TimelinePage{
				SessionID:     sid,
				Revision:      1,
				HeadCursor:    "1",
				HighestCursor: "1",
				Items:         f.timeline[sid],
			})
		case len(parts) == 2 && parts[1] == "turns" && r.Method == http.MethodPost:
			var req dolgorae.SubmitTurnRequest
			Expect(json.NewDecoder(r.Body).Decode(&req)).To(Succeed())
			f.turnTexts[sid] = append(f.turnTexts[sid], req.Text)
			f.executeTurns++
			idx := len(f.turns[sid]) + 1
			tid := fmt.Sprintf("t-%s-%d", sid, idx)
			var delivered []string
			if idx == 1 {
				if f.onFirstTurn != nil {
					f.onFirstTurn(sid, f.sessions[sid].Workspace)
				}
				for i := range f.mailbox[sid] {
					if f.mailbox[sid][i].SenderKind == "host" && f.mailbox[sid][i].DeliveredInTurnID == nil {
						f.mailbox[sid][i].DeliveredInTurnID = &tid
						delivered = append(delivered, f.mailbox[sid][i].MessageID)
					}
				}
				if f.selfNoteBody != "" {
					f.mailbox[sid] = append(f.mailbox[sid], dolgorae.MailboxMessage{
						MessageID:  "self-note-" + sid,
						Cursor:     "99",
						SessionID:  sid,
						Kind:       "note",
						SenderKind: "self",
						Subject:    sPtr("handoff"),
						InlineBody: sPtr(f.selfNoteBody),
						CreatedAt:  "2026-12-24T00:00:01Z",
					})
				}
				if f.webSearchUsed || f.webToolName != "" {
					tn := f.webToolName
					if tn == "" {
						tn = "web_search"
					}
					payload := map[string]any{"tool_name": tn}
					if !f.webSearchNoInfo {
						if len(f.webSearchQueries) > 0 {
							payload["query"] = f.webSearchQueries[0]
						}
						if len(f.webSearchURLs) > 0 {
							payload["urls"] = f.webSearchURLs
						}
					}
					raw, _ := json.Marshal(payload)
					f.timeline[sid] = append(f.timeline[sid], dolgorae.TimelineItem{
						Cursor:  "1",
						TurnID:  &tid,
						Kind:    "tool_activity",
						Payload: raw,
					})
				}
				if f.writeFiles != nil {
					f.writeFiles(f.sessions[sid].Workspace)
				}
			}
			status := "completed"
			if f.denialAlways {
				status = "completed_after_denial"
			}
			f.turns[sid] = append(f.turns[sid], &dolgorae.TurnRecord{
				TurnID:                     tid,
				SessionID:                  sid,
				Status:                     status,
				DeliveredMailboxMessageIDs: delivered,
			})
			inline := f.inlineOut
			if inline == "" {
				inline = `{"summary":"ok"}`
			}
			f.outputs[tid] = &dolgorae.TurnAssistantOutput{
				Cursor:                  "1",
				CreatedAt:               "2026-12-24T00:00:02Z",
				InlineText:              sPtr(inline),
				StructuredOutput:        f.structuredOut,
				StructuredOutputOmitted: f.structuredOutputOmitted,
			}
			w.WriteHeader(202)
			_ = json.NewEncoder(w).Encode(dolgorae.TurnAccepted{SessionID: sid, TurnID: tid, Revision: 1, HeadCursor: "1"})
		case len(parts) == 2 && parts[1] == "turns" && r.Method == http.MethodGet:
			list := make([]dolgorae.TurnRecord, 0, len(f.turns[sid]))
			for _, t := range f.turns[sid] {
				list = append(list, *t)
			}
			_ = json.NewEncoder(w).Encode(dolgorae.TurnListResponse{Turns: list})
		case len(parts) == 3 && parts[1] == "turns" && r.Method == http.MethodGet:
			for _, t := range f.turns[sid] {
				if t.TurnID == parts[2] {
					_ = json.NewEncoder(w).Encode(t)
					return
				}
			}
			w.WriteHeader(404)
		case len(parts) == 4 && parts[1] == "turns" && parts[3] == "result" && r.Method == http.MethodGet:
			tid := parts[2]
			var target *dolgorae.TurnRecord
			for _, t := range f.turns[sid] {
				if t.TurnID == tid {
					target = t
					break
				}
			}
			_ = json.NewEncoder(w).Encode(dolgorae.TurnResult{
				SessionID:        sid,
				Revision:         1,
				HeadCursor:       "1",
				Turn:             *target,
				AssistantMessage: f.outputs[tid],
			})
		case len(parts) == 1 && r.Method == http.MethodDelete:
			f.closeCount[sid]++
			snap := f.sessions[sid]
			snap.Status = "closed"
			if ep, ok := f.exitProofBySess[sid]; ok {
				snap.ExitProof = ep
			} else if ep, ok := f.exitProofBySess["*"]; ok {
				snap.ExitProof = ep
			} else if f.closeCount[sid] > 1 {
				// Mirror real Dolgorae: second CloseSession returns unknown exit proof (N7).
				snap.ExitProof = &dolgorae.ExitProof{LeaderExit: dolgorae.LeaderExitStatus{Kind: "unknown"}, PGIDEmpty: "unknown"}
			} else {
				code0 := 0
				snap.ExitProof = &dolgorae.ExitProof{LeaderExit: dolgorae.LeaderExitStatus{Kind: "code", Code: &code0}, PGIDEmpty: "empty"}
			}
			_ = json.NewEncoder(w).Encode(snap)
		case len(parts) == 2 && parts[1] == "purge" && r.Method == http.MethodPost:
			f.purgeCount++
			_ = json.NewEncoder(w).Encode(dolgorae.PurgeSessionResponse{SessionID: sid, Purged: true, PurgedAt: "2026-12-24T00:00:05Z"})
		default:
			w.WriteHeader(404)
		}
	default:
		w.WriteHeader(404)
	}
}

func makeTestMaintJob(f *fixture, jobID, scanID, itemID, projID, docID, verID, title, pid, personaID string, cfgRev int64, webSearch bool) (int64, string) {
	return makeTestMaintJobKind(f, jobID, scanID, itemID, projID, docID, verID, title, pid, personaID, domain.SessionKindManager, cfgRev, webSearch)
}

func makeTestMaintJobKind(f *fixture, jobID, scanID, itemID, projID, docID, verID, title, pid, personaID, sessionKind string, cfgRev int64, webSearch bool) (int64, string) {
	Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
		cur, err := tx.Configuration()
		if err != nil {
			return err
		}
		var doc map[string]any
		if err := json.Unmarshal(cur.Value, &doc); err != nil {
			return err
		}
		projs, _ := doc["projects"].(map[string]any)
		if projs == nil {
			projs = map[string]any{}
			doc["projects"] = projs
		}
		p, _ := projs[projID].(map[string]any)
		if p == nil {
			p = map[string]any{}
			projs[projID] = p
		}
		p["provider_id"] = pid
		raw, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		cfgRev = cur.Revision + 1
		return tx.SetConfiguration(domain.Configuration{Revision: cfgRev, Value: raw, Actor: "test"}, cur.Revision)
	})).To(Succeed())
	var docHash string
	var docSize int64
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
		v, err := tx.PublishedVersion(verID)
		if err != nil {
			return err
		}
		en, err := tx.QueryEntry(v.ContentSetID, "index.html")
		if err != nil {
			return err
		}
		docHash = en.Hash
		docSize = en.Size
		return nil
	})).To(Succeed())

	nomCard := domain.MaintenanceNominationCard{
		UnitID:          "u01",
		ItemID:          "it-" + itemID,
		UnitKind:        "version",
		ProjectID:       projID,
		DocumentID:      docID,
		VersionID:       verID,
		ObjectHash:      docHash,
		ByteSize:        docSize,
		Title:           title,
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
		Session: &domain.ManagerSessionBinding{
			SessionKind:       sessionKind,
			ProjectID:         projID,
			PersonaID:         personaID,
			InstructionDigest: strings.Repeat("c", 64),
			WebSearch:         webSearch,
		},
	}
	target := json.RawMessage(`{"action":"maintenance","project_id":"` + projID + `","document_id":"` + docID + `","version_id":"` + verID + `","scan_job_id":"` + scanID + `","item_id":"` + itemID + `"}`)
	reqSHA, err := domain.ProviderSemanticRequestSHA(pid, f.ownerID, target, inv, nil)
	Expect(err).NotTo(HaveOccurred())
	scopeBytes, err := json.Marshal(domain.ProviderScope{
		Purpose:         "body",
		ProviderID:      pid,
		PrincipalID:     f.ownerID,
		AuthEpoch:       authEpoch,
		CredentialScope: domain.CredentialScope{Kind: "owner"},
		Target:          target,
		RequestSHA:      reqSHA,
		Invocation:      &inv,
	})
	Expect(err).NotTo(HaveOccurred())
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
	var attGen int64
	Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
		if err := tx.CreateJob(domain.Job{ID: scanID, Kind: "scan", ConfigRevision: cfgRev, Permissions: map[string]int64{projID: permRev}}); err != nil {
			return fmt.Errorf("CreateJob scan: %w", err)
		}
		if err := tx.CreateScanRun(domain.ScanRun{
			JobID:                scanID,
			PrincipalID:          f.ownerID,
			AuthKind:             "owner",
			ScopeHash:            strings.Repeat("d", 64),
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}},
			EffectivePolicy:      domain.ScanPolicySnapshot{AutoApply: domain.ScanAutoApplyPolicy{RelatedExplanation: "propose", TopicAssignment: "propose"}},
			ConfigRevision:       cfgRev,
			PermissionsRevisions: map[string]int64{projID: permRev},
			Stage:                "inspect",
			CapturedAt:           nowStr,
			UpdatedAt:            nowStr,
		}, nil); err != nil {
			return fmt.Errorf("CreateScanRun: %w", err)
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
			return fmt.Errorf("PutJobItem: %w", err)
		}
		if err := tx.CreateMaintenanceJob(domain.Job{
			ID:             jobID,
			Kind:           "maintenance",
			ParentID:       scanID,
			State:          "queued",
			Scope:          scopeBytes,
			ConfigRevision: cfgRev,
			Permissions:    map[string]int64{projID: permRev},
		}, intent); err != nil {
			return fmt.Errorf("CreateMaintenanceJob: %w", err)
		}
		claimed, err := tx.ClaimJob(jobID)
		if err != nil {
			return fmt.Errorf("ClaimJob: %w", err)
		}
		attGen = claimed.AttemptGeneration
		return nil
	})).To(Succeed())
	return attGen, reqSHA
}

var _ = Describe("TASK-012-06 session flows on all three providers", Label("integration"), func() {
	It("T-012-06-01: runs manager sessions across codex, claude, and agy with mailbox notes, MCP attach, delivered IDs, and purge", func() {
		f := newFixture()
		projID := f.createProject("Manager Three Providers")
		docID, verID := f.seedDoc(projID, "Manager Sample", "active", map[string]string{"index.html": "<html><body><p>Sample</p></body></html>"})
		cfgRev := f.commitConfigChanges(map[string]any{
			"ai": map[string]any{
				"enabled": true,
			},
			"personas": map[string]any{
				"items": map[string]any{
					"analyst": map[string]any{
						"name":         "Analyst",
						"instructions": "Be rigorous and cite exact versions.",
					},
				},
			},
		})
		f.setAutoApplyPolicy(projID, "propose", "propose")
		cfgRev++

		fake := newSessionFake()
		fake.selfNoteBody = "Remember cross-project link for next run"
		cli := dolgorae.NewClient(strictRT{handler: fake})
		mgr := appmanager.New(f.store, f.store, nil, nil, nil)
		mgr.Now = func() time.Time { return f.now }

		var collected []dolgorae.CollectedNote
		var settledFacts []domain.ManagerAttemptFacts
		reg := dolgorae.NewRegistry(dolgorae.RegistryOptions{
			Client:             cli,
			Store:              f.store,
			Bytes:              f.store,
			WorkspaceRoot:      filepath.Join(f.tmpDir, "mgr-ws"),
			Clock:              staticClock{t: f.now},
			EnableMailboxTools: true,
			CallerMCPFor: func(ctx context.Context, att domain.ProviderAttempt, kind string) (*dolgorae.McpServerInjection, func(), error) {
				return &dolgorae.McpServerInjection{
					Name:    dolgorae.CallerMCPServerName,
					Command: "/fake/haeryong",
					Args:    []string{"manager-mcp", "--attempt-id", att.ID},
					Env:     map[string]string{"SECRET_TOKEN": "SUPER_SECRET_MCP_VAL"},
				}, func() {}, nil
			},
			NotesFor: func(ctx context.Context, a domain.ProviderAttempt, inv domain.ProviderInvocation) ([]dolgorae.NoteMessage, error) {
				return []dolgorae.NoteMessage{
					{Subject: "handoff", Body: "MAILBOX_ONLY_NOTE_CONTENT"},
				}, nil
			},
			OnMailboxNotes: func(ctx context.Context, att domain.ProviderAttempt, notes []dolgorae.CollectedNote) error {
				collected = append(collected, notes...)
				for _, cn := range notes {
					_, err := mgr.CreateNote(ctx, domain.ManagerNote{
						ScopeKind:       domain.NoteScopeProject,
						ScopeTargets:    []string{projID},
						Kind:            cn.Subject,
						Body:            cn.Body,
						OriginAttemptID: att.ID,
					})
					Expect(err).NotTo(HaveOccurred())
				}
				return nil
			},
			OnAttemptFacts: func(ctx context.Context, att domain.ProviderAttempt, facts domain.ManagerAttemptFacts) error {
				settledFacts = append(settledFacts, facts)
				return mgr.RecordAttemptFacts(ctx, att.ID, facts)
			},
		})
		f.store.SetProviderRegistry(reg.Declarations())

		for _, pid := range domain.DolgoraeProviders() {
			collected = nil
			settledFacts = nil
			jobID := "mgr-job-" + pid
			attID := "mgr-att-" + pid
			attGen, reqSHA := makeTestMaintJob(f, jobID, "scan-mgr-"+pid, "batch-mgr-"+pid, projID, docID, verID, "Manager Sample", pid, "analyst", cfgRev, false)
			Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
				lib, err := tx.Library()
				if err != nil {
					return err
				}
				return tx.PrepareProviderAttempt(domain.ProviderAttempt{
					ID:         attID,
					JobID:      jobID,
					Provider:   pid,
					Generation: attGen,
					State:      "prepared",
					Runtime:    lib.RuntimeGeneration,
					RequestSHA: reqSHA,
				}, nil)
			})).To(Succeed())

			drv, ok := reg.Driver(pid)
			Expect(ok).To(BeTrue())
			out, err := drv.Execute(f.ctx, domain.ProviderAttempt{ID: attID, JobID: jobID, Provider: pid, Generation: attGen}, nil, nil, nil)
			Expect(err).NotTo(HaveOccurred())
			Expect(out.State).To(Equal("result_saved"), pid)
			Expect(out.AfterSave).NotTo(BeNil())
			tr, err := out.AfterSave(f.ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(out.Body.Close()).To(Succeed())

			sid := out.SessionID
			req := fake.createReqs[sid]
			Expect(req.InlineInstructions).NotTo(BeNil())
			Expect(req.InlineInstructions.Text).To(ContainSubstring("Be rigorous and cite exact versions."))
			Expect(req.MailboxTools).To(Equal("self_only"))
			Expect(req.Constraints.ToolSurface.Value.NativeTools).To(Equal("none"))
			Expect(req.Constraints.ToolSurface.Value.AllowedMCPServers).To(Equal([]string{dolgorae.CallerMCPServerName}))
			if pid == domain.ProviderAgy {
				Expect(*req.RequireMCPAttachVerification).To(BeFalse())
				Expect(tr.Dolgorae.WebSearchPresent).To(BeTrue())
			} else {
				Expect(*req.RequireMCPAttachVerification).To(BeTrue())
				Expect(tr.Dolgorae.WebSearchPresent).To(BeFalse())
			}

			// Note delivered via mailbox and NOT in turn text.
			Expect(fake.turnTexts[sid]).To(HaveLen(1))
			Expect(fake.turnTexts[sid][0]).NotTo(ContainSubstring("MAILBOX_ONLY_NOTE_CONTENT"))
			Expect(tr.Dolgorae.DeliveredMailboxMessageIDs).To(ContainElement("msg-" + sid + "-1"))
			Expect(tr.Dolgorae.CollectedNoteIDs).To(ContainElement("self-note-" + sid))
			Expect(tr.Dolgorae.Purge.Confirmed).To(BeTrue())
			Expect(collected).To(HaveLen(1))
			Expect(settledFacts).To(HaveLen(1))
			Expect(settledFacts[0].HasFinalOutput).To(BeTrue())

			// Verify audit endpoint exposes everything without secret env values.
			audit, err := mgr.GetAttemptAudit(f.ctx, attID)
			Expect(err).NotTo(HaveOccurred())
			rawAudit, _ := json.Marshal(audit)
			Expect(string(rawAudit)).NotTo(ContainSubstring("SUPER_SECRET_MCP_VAL"))
			Expect(audit.Dolgorae.InstructionSHA256).To(HaveLen(64))
		}

		// Also exercise ManagerRunner end-to-end against REAL SQLite (N1):
		// ConfigureJobScope(invocation) -> ClaimJob -> PrepareProviderAttempt ->
		// drv.Execute -> RecordProviderTransport -> RecordAttemptFacts ->
		// SettleAttemptFindings -> job completion.
		_, err := mgr.CreateNote(f.ctx, domain.ManagerNote{
			ScopeKind:       domain.NoteScopeProject,
			ScopeTargets:    []string{projID},
			Kind:            "handoff",
			Body:            "RUNNER_SCOPED_NOTE",
			OriginAttemptID: "mgr-att-codex",
		})
		Expect(err).NotTo(HaveOccurred())
		runRes, err := mgr.AdmitManagerRun(f.ctx, f.ownerID, domain.ManagerRunRequest{
			ProjectIDs: []string{projID},
			PersonaID:  "analyst",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(runRes.Jobs).To(HaveLen(1))
		var runnerSawNote bool
		var runnerSawDigest string
		var runnerAttID string
		runner := &appmanager.ManagerRunner{
			Service: mgr,
			Executor: func(ctx context.Context, att domain.ProviderAttempt, inv domain.ProviderInvocation, notes []domain.ManagerNote) (appmanager.SessionRunOutcome, error) {
				runnerAttID = att.ID
				for _, n := range notes {
					if n.Body == "RUNNER_SCOPED_NOTE" {
						runnerSawNote = true
					}
				}
				if inv.Session != nil {
					runnerSawDigest = inv.Session.InstructionDigest
				}
				drv, ok := reg.Driver(att.Provider)
				Expect(ok).To(BeTrue())
				out, execErr := drv.Execute(ctx, att, nil, nil, nil)
				Expect(execErr).NotTo(HaveOccurred())
				Expect(out.State).To(Equal("result_saved"))
				tr, afterErr := out.AfterSave(ctx)
				Expect(afterErr).NotTo(HaveOccurred())
				_ = out.Body.Close()
				Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
					return tx.RecordProviderTransport(att.ID, *tr)
				})).To(Succeed())
				return appmanager.SessionRunOutcome{
					State:          out.State,
					RequestID:      out.RequestID,
					SessionID:      out.SessionID,
					HasFinalOutput: true,
				}, nil
			},
		}
		Expect(runner.Run(f.ctx, runRes.Jobs[0].JobID)).To(Succeed())
		Expect(runnerSawNote).To(BeTrue())
		Expect(runnerSawDigest).To(HaveLen(64))
		var runnerState string
		var storedAtt domain.ProviderAttempt
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			j, jErr := tx.JobRow(runRes.Jobs[0].JobID)
			if jErr != nil {
				return jErr
			}
			runnerState = j.State
			var aErr error
			storedAtt, aErr = tx.ProviderAttempt(runnerAttID)
			return aErr
		})).To(Succeed())
		Expect(runnerState).To(Equal("completed"))
		Expect(storedAtt.ID).To(Equal(runnerAttID))
		Expect(storedAtt.Transport).NotTo(BeNil())
		Expect(storedAtt.Transport.Dolgorae).NotTo(BeNil())
		Expect(storedAtt.Transport.Dolgorae.InstructionSHA256).To(Equal(runnerSawDigest))
	})

	It("T-012-06-02 & T-012-06-03: handles reorganization (removed paths, unchanged bytes, stale base, exit proof) and new-document (no escape)", func() {
		f := newFixture()
		projID := f.createProject("Workspace Writing")
		docID, v1ID := f.seedDoc(projID, "Reorg Doc", "active", map[string]string{
			"index.html":     "<h1>Old</h1>",
			"keep.html":      "<p>Byte identical</p>",
			"remove-me.html": "<p>Delete via structured output</p>",
		})
		resDir := filepath.Join(f.tmpDir, "reorg-result")
		_, err := dolgorae.PopulateBaseVersion(f.ctx, f.store, f.store, docID, v1ID, resDir)
		Expect(err).NotTo(HaveOccurred())

		// Simulate provider modifying index.html and NOT deleting remove-me.html on disk.
		Expect(os.WriteFile(filepath.Join(resDir, "index.html"), []byte("<h1>New</h1>"), 0o600)).To(Succeed())

		// Refuse capture without confirmed exit proof.
		_, _, err = dolgorae.BuildWorkspaceDraft(f.ctx, f.store, f.store, f.ownerID, projID, docID, v1ID, "Reorg Doc", resDir, []string{"remove-me.html"}, &domain.DolgoraeExitProof{
			LeaderExit:              true,
			PGIDEmpty:               "unknown",
			WorkspaceCaptureAllowed: false,
		}, f.now)
		Expect(err).To(HaveOccurred())

		// Confirmed exit proof builds unpublished ready draft omitting remove-me.html.
		draft, captured, err := dolgorae.BuildWorkspaceDraft(f.ctx, f.store, f.store, f.ownerID, projID, docID, v1ID, "Reorg Doc", resDir, []string{"remove-me.html"}, &domain.DolgoraeExitProof{
			LeaderExit:              true,
			PGIDEmpty:               "empty",
			WorkspaceCaptureAllowed: true,
		}, f.now)
		Expect(err).NotTo(HaveOccurred())
		Expect(draft.State).To(Equal("ready"))
		Expect(*draft.BaseVersionID).To(Equal(v1ID))
		Expect(captured).To(ConsistOf("index.html", "keep.html"))

		// Verify document LatestVersionID is still v1 (never auto-published).
		var latest string
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			d, err := tx.Document(docID)
			if err != nil {
				return err
			}
			latest = d.LatestVersionID
			return nil
		})).To(Succeed())
		Expect(latest).To(Equal(v1ID))

		// Reject symlink escaping workspace directory.
		outsideFile := filepath.Join(f.tmpDir, "outside-secret.txt")
		Expect(os.WriteFile(outsideFile, []byte("SECRET"), 0o600)).To(Succeed())
		Expect(os.Symlink(outsideFile, filepath.Join(resDir, "escape.txt"))).To(Succeed())
		_, err = dolgorae.CaptureWorkspaceFiles(resDir, nil)
		Expect(err).To(HaveOccurred())

		// Reject invalid removed_path with traversal.
		_, err = dolgorae.ParseWorkspaceOutput(&dolgorae.TurnAssistantOutput{
			StructuredOutput: json.RawMessage(`{"removed_paths":["../escape.txt"]}`),
		})
		Expect(err).To(HaveOccurred())

		// Stale base refused with ErrManagerStaleBase after real v1 -> v2 publish.
		_ = os.Remove(filepath.Join(resDir, "escape.txt"))
		pubResp, err := f.imports.PublishDraft(f.ctx, f.ownerTok, mustID(), draft.ID, draft.ETag)
		Expect(err).NotTo(HaveOccurred())
		Expect(pubResp.Status).To(Equal(200))
		_, err = dolgorae.PopulateBaseVersion(f.ctx, f.store, f.store, docID, v1ID, filepath.Join(f.tmpDir, "stale"))
		Expect(errors.Is(err, domain.ErrManagerStaleBase)).To(BeTrue())

		// Exercise drv.Execute for workspace-writing: output_schema sent,
		// structured_output_omitted refused, and missing exit_proof refused.
		fakeWS := newSessionFake()
		fakeWS.structuredOutputOmitted = true
		fakeWS.writeFiles = func(ws string) {
			_ = os.MkdirAll(filepath.Join(ws, "result"), 0o700)
			_ = os.WriteFile(filepath.Join(ws, "result", "index.html"), []byte("<h1>WS</h1>"), 0o600)
		}
		wsCfgRev := f.commitConfigChanges(map[string]any{"ai": map[string]any{"enabled": true}})
		wsDoc1, wsVer1 := f.seedDoc(projID, "WS Omit Doc", "active", map[string]string{"index.html": "<h1>WS</h1>"})
		wsDoc2, wsVer2 := f.seedDoc(projID, "WS EP Doc", "active", map[string]string{"index.html": "<h1>WS</h1>"})
		wsCli := dolgorae.NewClient(strictRT{handler: fakeWS})
		wsReg := dolgorae.NewRegistry(dolgorae.RegistryOptions{
			Client:        wsCli,
			Store:         f.store,
			Bytes:         f.store,
			WorkspaceRoot: filepath.Join(f.tmpDir, "ws-drv"),
			Clock:         staticClock{t: f.now},
			CallerMCPFor: func(ctx context.Context, att domain.ProviderAttempt, kind string) (*dolgorae.McpServerInjection, func(), error) {
				return &dolgorae.McpServerInjection{Name: dolgorae.CallerMCPServerName, Command: "/fake/haeryong", Args: []string{"manager-mcp"}}, func() {}, nil
			},
		})
		f.store.SetProviderRegistry(wsReg.Declarations())
		runWSAttempt := func(jobID, attID, dID, vID, title string) work.ProviderOutcome {
			attGen, reqSHA := makeTestMaintJobKind(f, jobID, "scan-"+jobID, "batch-"+jobID, projID, dID, vID, title, domain.ProviderCodex, "", domain.SessionKindWorkspaceWriting, wsCfgRev, false)
			Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
				lib, err := tx.Library()
				if err != nil {
					return err
				}
				return tx.PrepareProviderAttempt(domain.ProviderAttempt{
					ID: attID, JobID: jobID, Provider: domain.ProviderCodex, Generation: attGen, State: "prepared", Runtime: lib.RuntimeGeneration, RequestSHA: reqSHA,
				}, nil)
			})).To(Succeed())
			drv, _ := wsReg.Driver(domain.ProviderCodex)
			out, eErr := drv.Execute(f.ctx, domain.ProviderAttempt{ID: attID, JobID: jobID, Provider: domain.ProviderCodex, Generation: attGen}, nil, nil, nil)
			Expect(eErr).NotTo(HaveOccurred())
			return out
		}
		omitOut := runWSAttempt("ws-omit-job", "ws-omit-att", wsDoc1, wsVer1, "WS Omit Doc")
		Expect(omitOut.State).To(Equal("failed"))
		Expect(omitOut.Reason).To(Equal("result_unavailable"))
		Expect(fakeWS.createReqs[omitOut.SessionID].OutputSchema).NotTo(BeEmpty())
		Expect(omitOut.Transport.Dolgorae.WorkspaceCaptureError).To(ContainSubstring("structured output omitted"))

		fakeWS.structuredOutputOmitted = false
		fakeWS.structuredOut = json.RawMessage(`{"changed_paths":["index.html"],"removed_paths":[]}`)
		fakeWS.exitProofBySess["*"] = &dolgorae.ExitProof{LeaderExit: dolgorae.LeaderExitStatus{Kind: "running"}, PGIDEmpty: "unknown"}
		epOut := runWSAttempt("ws-ep-job", "ws-ep-att", wsDoc2, wsVer2, "WS EP Doc")
		Expect(epOut.State).To(Equal("failed"))
		Expect(epOut.Reason).To(Equal("result_unavailable"))
		Expect(epOut.Transport.Dolgorae.ExitProof.WorkspaceCaptureAllowed).To(BeFalse())

		// New-document workspace-writing yields complete ready draft with nil base.
		newDir := filepath.Join(f.tmpDir, "new-doc-result")
		Expect(os.MkdirAll(newDir, 0o700)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(newDir, "index.html"), []byte("<h1>Brand new</h1>"), 0o600)).To(Succeed())
		newDraft, newCaptured, err := dolgorae.BuildWorkspaceDraft(f.ctx, f.store, f.store, f.ownerID, projID, "", "", "Brand New", newDir, nil, &domain.DolgoraeExitProof{
			LeaderExit:              true,
			PGIDEmpty:               "empty",
			WorkspaceCaptureAllowed: true,
		}, f.now)
		Expect(err).NotTo(HaveOccurred())
		Expect(newDraft.State).To(Equal("ready"))
		Expect(newDraft.DocumentID).To(BeNil())
		Expect(newDraft.BaseVersionID).To(BeNil())
		Expect(newCaptured).To(Equal([]string{"index.html"}))

		// Verify ArchiveWorkspaceResult produces valid zip excluding removed paths.
		var zipBuf bytes.Buffer
		_, _, zPaths, err := dolgorae.ArchiveWorkspaceResult(resDir, []string{"remove-me.html"}, &zipBuf, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(zPaths).To(ConsistOf("index.html", "keep.html"))
		zr, err := zip.NewReader(bytes.NewReader(zipBuf.Bytes()), int64(zipBuf.Len()))
		Expect(err).NotTo(HaveOccurred())
		Expect(zr.File).To(HaveLen(2))
	})

	It("T-012-06-04: records web search queries/URLs or 'none reported' and keeps findings as proposals", func() {
		f := newFixture()
		projID := f.createProject("Web Search Audit")
		docID, verID := f.seedDoc(projID, "Web Search Sample", "active", map[string]string{"index.html": "<html><body><p>Sample</p></body></html>"})
		doc2ID, ver2ID := f.seedDoc(projID, "Web Search Sample 2", "active", map[string]string{"index.html": "<html><body><p>Sample</p></body></html>"})
		cfgRev := f.commitConfigChanges(map[string]any{
			"ai": map[string]any{"enabled": true},
			"personas": map[string]any{
				"items": map[string]any{
					"researcher": map[string]any{
						"name":         "Researcher",
						"instructions": "Use web search only when requested.",
						"web_search":   true,
					},
				},
			},
		})
		f.setAutoApplyPolicy(projID, "auto", "auto")
		cfgRev++

		fake := newSessionFake()
		fake.webSearchUsed = true
		fake.webSearchQueries = []string{"haeryong wiki architecture"}
		fake.webSearchURLs = []string{"https://example.org/spec"}
		cli := dolgorae.NewClient(strictRT{handler: fake})
		mgr := appmanager.New(f.store, f.store, nil, nil, nil)
		mgr.Now = func() time.Time { return f.now }

		reg := dolgorae.NewRegistry(dolgorae.RegistryOptions{
			Client:        cli,
			Store:         f.store,
			Bytes:         f.store,
			WorkspaceRoot: filepath.Join(f.tmpDir, "ws-ws"),
			Clock:         staticClock{t: f.now},
			CallerMCPFor: func(ctx context.Context, att domain.ProviderAttempt, kind string) (*dolgorae.McpServerInjection, func(), error) {
				return &dolgorae.McpServerInjection{
					Name:    dolgorae.CallerMCPServerName,
					Command: "/fake/haeryong",
					Args:    []string{"manager-mcp", "--attempt-id", att.ID},
				}, func() {}, nil
			},
			OnAttemptFacts: func(ctx context.Context, att domain.ProviderAttempt, facts domain.ManagerAttemptFacts) error {
				return mgr.RecordAttemptFacts(ctx, att.ID, facts)
			},
		})
		f.store.SetProviderRegistry(reg.Declarations())

		runAttempt := func(jobID, attID, dID, vID, title, personaID string) *domain.ProviderTransport {
			attGen, reqSHA := makeTestMaintJob(f, jobID, "scan-"+jobID, "batch-"+jobID, projID, dID, vID, title, domain.ProviderClaude, personaID, cfgRev, false)
			Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
				lib, err := tx.Library()
				if err != nil {
					return err
				}
				return tx.PrepareProviderAttempt(domain.ProviderAttempt{
					ID: attID, JobID: jobID, Provider: domain.ProviderClaude, Generation: attGen, State: "prepared", Runtime: lib.RuntimeGeneration, RequestSHA: reqSHA,
				}, nil)
			})).To(Succeed())
			drv, _ := reg.Driver(domain.ProviderClaude)
			out, err := drv.Execute(f.ctx, domain.ProviderAttempt{ID: attID, JobID: jobID, Provider: domain.ProviderClaude, Generation: attGen}, nil, nil, nil)
			Expect(err).NotTo(HaveOccurred())
			Expect(out.State).To(Equal("result_saved"), out.Reason)
			Expect(out.AfterSave).NotTo(BeNil())
			tr, err := out.AfterSave(f.ctx)
			Expect(err).NotTo(HaveOccurred())
			_ = out.Body.Close()
			return tr
		}

		// Case 1: Queries and URLs reported.
		tr1 := runAttempt("ws-job-1", "ws-att-1", docID, verID, "Web Search Sample", "researcher")
		Expect(tr1.Dolgorae.WebSearchActivity).NotTo(BeNil())
		Expect(tr1.Dolgorae.WebSearchActivity.Queries).To(Equal([]string{"haeryong wiki architecture"}))
		Expect(tr1.Dolgorae.WebSearchActivity.URLs).To(Equal([]string{"https://example.org/spec"}))
		Expect(tr1.Dolgorae.WebSearchActivity.Note).To(BeEmpty())
		audit1, err := mgr.GetAttemptAudit(f.ctx, "ws-att-1")
		Expect(err).NotTo(HaveOccurred())
		Expect(audit1.AttemptFacts.WebSearchRecorded).To(BeTrue())

		// Case 2: Used with no query/URL details -> "none reported".
		fake.webSearchNoInfo = true
		fake.webSearchQueries = nil
		fake.webSearchURLs = nil
		tr2 := runAttempt("ws-job-2", "ws-att-2", doc2ID, ver2ID, "Web Search Sample 2", "researcher")
		Expect(tr2.Dolgorae.WebSearchActivity).NotTo(BeNil())
		Expect(tr2.Dolgorae.WebSearchActivity.Note).To(Equal("none reported"))

		// Case 3: Real tool-name detection (M3) — Claude Grep with query is NOT web search;
		// WebSearch and Agy title-as-tool-name ARE; incomplete timeline fails closed.
		grepRaw, _ := json.Marshal(map[string]any{"tool_name": "Grep", "query": "local_symbol"})
		Expect(dolgorae.ExtractWebSearchActivity([]dolgorae.TimelineItem{{Kind: "tool_activity", Payload: grepRaw}}, true)).To(BeNil())
		agyRaw, _ := json.Marshal(map[string]any{"tool_name": "Searching the web", "query": "golang spec"})
		agyAct := dolgorae.ExtractWebSearchActivity([]dolgorae.TimelineItem{{Kind: "tool_activity", Payload: agyRaw}}, true)
		Expect(agyAct).NotTo(BeNil())
		Expect(agyAct.Used).To(BeTrue())
		Expect(agyAct.Queries).To(Equal([]string{"golang spec"}))
		incAct := dolgorae.ExtractWebSearchActivity(nil, false)
		Expect(incAct).NotTo(BeNil())
		Expect(incAct.Used).To(BeTrue())
		Expect(incAct.Note).To(Equal("none reported"))

		// Case 4: Proposal recorded under web-search attempt stays proposed even with auto policy.
		credWS, err := mgr.IssueCredential(f.ctx, "ws-att-hold", domain.ProviderClaude, time.Hour, filepath.Join(f.tmpDir, "ws-hold.cred.json"))
		Expect(err).NotTo(HaveOccurred())
		fRel, err := mgr.ProposeRelation(f.ctx, credWS, ProposeRelationArgsSample(docID, verID, doc2ID, ver2ID))
		Expect(err).NotTo(HaveOccurred())
		Expect(mgr.RecordAttemptFacts(f.ctx, "ws-att-hold", domain.ManagerAttemptFacts{
			AttemptID:         "ws-att-hold",
			WebSearchRecorded: true,
			HasFinalOutput:    true,
		})).To(Succeed())
		settled, err := mgr.SettleAttemptFindings(f.ctx, "ws-att-hold")
		Expect(err).NotTo(HaveOccurred())
		Expect(settled.Applied).To(Equal(0))
		Expect(settled.Held).To(Equal(1))
		prop, err := mgr.GetProposal(f.ctx, fRel.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(prop.Status).To(Equal("proposed"))
	})

	It("T-012-06-05: routes Question judgment calls with no tools and daemon_supplied observation, and holds denied no-output attempts", func() {
		f := newFixture()
		projID := f.createProject("Judgment Flow")
		docID, verID := f.seedDoc(projID, "Q Target", "active", map[string]string{"index.html": "<h1>Answer target</h1>"})
		qText := []byte("What does the target say?")
		qObj, err := f.store.Put(f.ctx, bytes.NewReader(qText), func(tx app.WriteTx, o domain.Object) error { return nil })
		Expect(err).NotTo(HaveOccurred())
		expText := []byte("<h1>Answer target</h1>")
		expObj, err := f.store.Put(f.ctx, bytes.NewReader(expText), func(tx app.WriteTx, o domain.Object) error { return nil })
		Expect(err).NotTo(HaveOccurred())
		page := "index.html"
		var expHash string
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			v, vErr := tx.PublishedVersion(verID)
			if vErr != nil {
				return vErr
			}
			en, eErr := tx.QueryEntry(v.ContentSetID, page)
			if eErr != nil {
				return eErr
			}
			expHash = en.Hash
			expObj.Hash = en.Hash
			expObj.Size = en.Size
			return nil
		})).To(Succeed())

		fake := newSessionFake()
		fake.inlineOut = `{"state":"final","body":"It says Answer target.","citations":[],"explanation_references":[],"limitations":[]}`
		cli := dolgorae.NewClient(strictRT{handler: fake})
		mgr := appmanager.New(f.store, f.store, nil, nil, nil)

		reg := dolgorae.NewRegistry(dolgorae.RegistryOptions{
			Client:        cli,
			Store:         f.store,
			Bytes:         f.store,
			WorkspaceRoot: filepath.Join(f.tmpDir, "q-ws"),
			Clock:         staticClock{t: f.now},
			OnAttemptFacts: func(ctx context.Context, att domain.ProviderAttempt, facts domain.ManagerAttemptFacts) error {
				return mgr.RecordAttemptFacts(ctx, att.ID, facts)
			},
		})
		f.store.SetProviderRegistry(reg.Declarations())

		var authEpoch string
		var permRev int64
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			st, _ := tx.AuthState()
			authEpoch = st.AuthEpoch
			sc, _ := tx.Scope(projID)
			permRev = sc.Project.PermissionsRevision
			return nil
		})).To(Succeed())

		qRef := domain.GenerationReference{
			ExplanationReference: domain.ExplanationReference{
				VersionID: verID,
				PagePath:  &page,
				Hash:      expHash,
			},
			ProjectID:  projID,
			DocumentID: docID,
			ObjectHash: expObj.Hash,
			Size:       expObj.Size,
		}
		qOpID := mustID()
		qCapOpID := mustID()
		qID := mustID()
		qJobID := mustID()
		qTarget := json.RawMessage(`{"operation_id":"` + qOpID + `","action":"question","version_id":"` + verID + `","page_path":"index.html"}`)
		qInv := domain.ProviderInvocation{
			PromptRef: &domain.ProviderText{Hash: qObj.Hash, Size: qObj.Size},
			Question: &domain.QuestionInvocation{
				QuestionID:  qID,
				VersionID:   verID,
				PagePath:    &page,
				SourceMode:  "pinned",
				Explanation: qRef,
			},
		}
		qScope, _ := json.Marshal(domain.ProviderScope{
			Purpose:         "body",
			ProviderID:      domain.ProviderClaude,
			PrincipalID:     f.ownerID,
			AuthEpoch:       authEpoch,
			CredentialScope: domain.CredentialScope{Kind: "owner"},
			Target:          qTarget,
			RequestSHA:      strings.Repeat("1", 64),
			Invocation:      &qInv,
		})
		var qGen int64
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			cfg, _ := tx.Configuration()
			if err := tx.CreateJob(domain.Job{ID: qJobID, Kind: "question", State: "queued", Scope: qScope, ConfigRevision: cfg.Revision, Permissions: map[string]int64{projID: permRev}}); err != nil {
				return err
			}
			if err := tx.CreateQuestion(domain.Question{
				ID:                 qID,
				OwnerID:            f.ownerID,
				ProjectID:          projID,
				DocumentID:         docID,
				VersionID:          verID,
				JobID:              qJobID,
				OperationID:        qOpID,
				CaptureOperationID: qCapOpID,
				RequestHash:        strings.Repeat("1", 64),
				CreatedAt:          f.now.UTC().Format(time.RFC3339Nano),
				PagePath:           &page,
				Text:               domain.ProviderText{Hash: qObj.Hash, Size: qObj.Size},
				Explanation:        qRef,
				SourceMode:         "pinned",
				SourceSelection:    json.RawMessage(`{"selections":[]}`),
				AdmissionReady:     true,
				Limitations:        []domain.QuestionLimitation{},
			}); err != nil {
				return err
			}
			claimed, err := tx.ClaimJob(qJobID)
			if err != nil {
				return err
			}
			qGen = claimed.AttemptGeneration
			lib, err := tx.Library()
			if err != nil {
				return err
			}
			return tx.PrepareProviderAttempt(domain.ProviderAttempt{
				ID: "att-q-1", JobID: qJobID, Provider: domain.ProviderClaude, Generation: qGen, State: "prepared", Runtime: lib.RuntimeGeneration, RequestSHA: strings.Repeat("1", 64),
			}, nil)
		})).To(Succeed())

		drv, _ := reg.Driver(domain.ProviderClaude)
		out, err := drv.Execute(f.ctx, domain.ProviderAttempt{ID: "att-q-1", JobID: qJobID, Provider: domain.ProviderClaude, Generation: qGen}, nil, nil, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(out.State).To(Equal("result_saved"))
		tr, err := out.AfterSave(f.ctx)
		Expect(err).NotTo(HaveOccurred())
		bodyBytes, _ := io.ReadAll(out.Body)
		_ = out.Body.Close()
		Expect(string(bodyBytes)).To(ContainSubstring("Answer target"))
		Expect(tr.Sandbox).To(Equal("read-only"))
		Expect(tr.FrameSHA).To(HaveLen(64))
		Expect(tr.Question.PromptInputAcknowledged).To(BeTrue())
		Expect(tr.Question.ExplanationInputAcknowledged).To(BeTrue())
		Expect(tr.LocalClosed).To(BeTrue())
		Expect(tr.CleanupState).To(Equal("drained"))

		// Completed Maintenance judgment call with full frame + citation_candidate +
		// zero tools + slot released after AfterSave purge (H3, H6).
		// Update project provider_id BEFORE CreateMaintenanceJob so AuthorizeMaintenance accepts ProviderClaude.
		var mCfgRev int64
		var mAuthEpoch string
		var mPermRev int64
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			cur, _ := tx.Configuration()
			var doc map[string]any
			_ = json.Unmarshal(cur.Value, &doc)
			projs, _ := doc["projects"].(map[string]any)
			if projs == nil {
				projs = map[string]any{}
				doc["projects"] = projs
			}
			p, _ := projs[projID].(map[string]any)
			if p == nil {
				p = map[string]any{}
				projs[projID] = p
			}
			p["provider_id"] = domain.ProviderClaude
			raw, _ := json.Marshal(doc)
			mCfgRev = cur.Revision + 1
			if err := tx.SetConfiguration(domain.Configuration{Revision: mCfgRev, Value: raw, Actor: "test"}, cur.Revision); err != nil {
				return err
			}
			st, _ := tx.AuthState()
			mAuthEpoch = st.AuthEpoch
			sc, _ := tx.Scope(projID)
			mPermRev = sc.Project.PermissionsRevision
			return nil
		})).To(Succeed())
		var mDocHash string
		var mDocSize int64
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			v, _ := tx.PublishedVersion(verID)
			en, _ := tx.QueryEntry(v.ContentSetID, "index.html")
			mDocHash = en.Hash
			mDocSize = en.Size
			return nil
		})).To(Succeed())
		mCard := domain.MaintenanceNominationCard{
			UnitID: "u01", ItemID: "it-batch-m-1", UnitKind: "version",
			ProjectID: projID, DocumentID: docID, VersionID: verID,
			ObjectHash: mDocHash, ByteSize: mDocSize, Title: "Q Target",
			BodyExcerpt: "Sample", ExcerptCoverage: "complete", TotalBodyBytes: int(mDocSize),
		}
		mProjCard := domain.MaintenanceProjectedCard{
			UnitID: mCard.UnitID, UnitKind: mCard.UnitKind, ProjectID: mCard.ProjectID,
			VersionID: mCard.VersionID, Title: mCard.Title, BodyExcerpt: mCard.BodyExcerpt,
			ExcerptCoverage: mCard.ExcerptCoverage, TotalBodyBytes: mCard.TotalBodyBytes,
		}
		mCardsJSON, _ := json.Marshal([]domain.MaintenanceProjectedCard{mProjCard})
		mCSum := sha256.Sum256(mCardsJSON)
		mCardDigest := "sha256:" + hex.EncodeToString(mCSum[:])
		mPromptJSON, _ := json.Marshal(struct {
			Consumer string                            `json:"consumer"`
			Cards    []domain.MaintenanceProjectedCard `json:"cards"`
		}{Consumer: "managed-maintenance-nomination", Cards: []domain.MaintenanceProjectedCard{mProjCard}})
		mInv := domain.ProviderInvocation{
			Prompt: string(mPromptJSON),
			Maintenance: &domain.MaintenanceInvocation{
				Mode: domain.MaintenanceModeSemanticNomination, ScanJobID: "scan-m-1", ItemID: "batch-m-1",
				BatchID: "batch-m-1", BatchItemIDs: []string{mCard.ItemID}, CardPayloadDigest: mCardDigest,
				UnitKind: "version", ProjectID: projID, DocumentID: docID, VersionID: verID, SourceMode: "explanation_only",
				Explanations: []domain.MaintenanceExplanation{{
					Role: "card", UnitID: mCard.UnitID, UnitKind: mCard.UnitKind, ItemID: mCard.ItemID,
					ProjectID: projID, DocumentID: docID, VersionID: verID, Title: mCard.Title,
					ObjectHash: mDocHash, Size: mDocSize,
				}},
			},
		}
		mTarget := json.RawMessage(`{"action":"maintenance","project_id":"` + projID + `","document_id":"` + docID + `","version_id":"` + verID + `","scan_job_id":"scan-m-1","item_id":"batch-m-1"}`)
		mReqSHA, err := domain.ProviderSemanticRequestSHA(domain.ProviderClaude, f.ownerID, mTarget, mInv, nil)
		Expect(err).NotTo(HaveOccurred())
		mScope, _ := json.Marshal(domain.ProviderScope{
			Purpose: "body", ProviderID: domain.ProviderClaude, PrincipalID: f.ownerID, AuthEpoch: mAuthEpoch,
			CredentialScope: domain.CredentialScope{Kind: "owner"}, Target: mTarget, RequestSHA: mReqSHA, Invocation: &mInv,
		})
		mIntent := domain.MaintenanceIntent{
			JobID: "job-m-1", ScanJobID: "scan-m-1", ItemID: "batch-m-1", Mode: domain.MaintenanceModeSemanticNomination,
			BatchID: "batch-m-1", BatchItemIDs: []string{mCard.ItemID}, CardPayloadDigest: mCardDigest,
			Cards: []domain.MaintenanceNominationCard{mCard}, UnitKind: "version", ProjectID: projID,
			DocumentID: docID, VersionID: verID, SourceMode: "explanation_only", AdmissionReady: true,
		}
		mNowStr := f.now.UTC().Format(time.RFC3339Nano)
		var mGen int64
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			if err := tx.CreateJob(domain.Job{ID: "scan-m-1", Kind: "scan", ConfigRevision: mCfgRev, Permissions: map[string]int64{projID: mPermRev}}); err != nil {
				return err
			}
			if err := tx.CreateScanRun(domain.ScanRun{
				JobID: "scan-m-1", PrincipalID: f.ownerID, AuthKind: "owner", ScopeHash: strings.Repeat("e", 64),
				RequestedScope:  domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}},
				EffectivePolicy: domain.ScanPolicySnapshot{AutoApply: domain.ScanAutoApplyPolicy{RelatedExplanation: "propose", TopicAssignment: "propose"}},
				ConfigRevision:  mCfgRev, PermissionsRevisions: map[string]int64{projID: mPermRev}, Stage: "inspect", CapturedAt: mNowStr, UpdatedAt: mNowStr,
			}, nil); err != nil {
				return err
			}
			if err := tx.PutJobItem(domain.JobItem{
				JobID: "scan-m-1", ItemID: mCard.ItemID, Ordinal: 1, ProjectID: projID, DocumentID: docID, VersionID: verID, UnitKind: "version", Stage: "inspect", State: "pending",
			}); err != nil {
				return err
			}
			if err := tx.CreateMaintenanceJob(domain.Job{
				ID: "job-m-1", Kind: "maintenance", ParentID: "scan-m-1", State: "queued", Scope: mScope, ConfigRevision: mCfgRev, Permissions: map[string]int64{projID: mPermRev},
			}, mIntent); err != nil {
				return err
			}
			cl, err := tx.ClaimJob("job-m-1")
			if err != nil {
				return err
			}
			mGen = cl.AttemptGeneration
			lib, err := tx.Library()
			if err != nil {
				return err
			}
			return tx.PrepareProviderAttempt(domain.ProviderAttempt{
				ID: "att-m-1", JobID: "job-m-1", Provider: domain.ProviderClaude, Generation: mGen, State: "prepared", Runtime: lib.RuntimeGeneration, RequestSHA: mReqSHA,
			}, nil)
		})).To(Succeed())
		mOut, err := drv.Execute(f.ctx, domain.ProviderAttempt{ID: "att-m-1", JobID: "job-m-1", Provider: domain.ProviderClaude, Generation: mGen}, nil, nil, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(mOut.State).To(Equal("result_saved"))
		mTR, err := mOut.AfterSave(f.ctx)
		Expect(err).NotTo(HaveOccurred())
		_ = mOut.Body.Close()
		Expect(mTR.LocalClosed).To(BeTrue())
		Expect(mTR.CleanupState).To(Equal("drained"))
		Expect(fake.turnTexts[mOut.SessionID]).To(HaveLen(1))
		Expect(fake.turnTexts[mOut.SessionID][0]).To(ContainSubstring("managed-maintenance-nomination"))
		Expect(fake.createReqs[mOut.SessionID].Constraints.ToolSurface.Value.AllowedMCPServers).To(BeEmpty())

		// Denied turn ending without output triggers exactly 1 follow-up then DenialNoOutput=true.
		fake.denialAlways = true
		var curCfgRev int64
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			c, _ := tx.Configuration()
			curCfgRev = c.Revision
			return nil
		})).To(Succeed())
		dGen, dReqSHA := makeTestMaintJob(f, "job-d-1", "scan-d-1", "batch-d-1", projID, docID, verID, "Q Target", domain.ProviderAgy, "", curCfgRev, false)
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			lib, err := tx.Library()
			if err != nil {
				return err
			}
			return tx.PrepareProviderAttempt(domain.ProviderAttempt{
				ID: "att-d-1", JobID: "job-d-1", Provider: domain.ProviderAgy, Generation: dGen, State: "prepared", Runtime: lib.RuntimeGeneration, RequestSHA: dReqSHA,
			}, nil)
		})).To(Succeed())
		agyDrv, _ := reg.Driver(domain.ProviderAgy)
		dOut, err := agyDrv.Execute(f.ctx, domain.ProviderAttempt{ID: "att-d-1", JobID: "job-d-1", Provider: domain.ProviderAgy, Generation: dGen}, nil, nil, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(dOut.State).To(Equal("failed"))
		Expect(dOut.Reason).To(Equal("result_unavailable"))
		Expect(dOut.Transport.Dolgorae.DenialFollowUp).To(BeTrue())
		Expect(dOut.Transport.Dolgorae.DenialNoOutput).To(BeTrue())
		Expect(fake.turnTexts[dOut.SessionID]).To(HaveLen(2))
		audit, err := mgr.GetAttemptAudit(f.ctx, "att-d-1")
		Expect(err).NotTo(HaveOccurred())
		Expect(audit.AttemptFacts.EndedWithoutOutput).To(BeTrue())
	})

	It("T-012-06-06: exposes /api/v1/manager/{providers,runs,attempts/{id}/audit} under ai.enabled: false and true", func() {
		f := newFixture()
		projID := f.createProject("Status Surface")
		authSvc := appauth.New(f.store)
		ownerToken := f.ownerTok
		mgr := appmanager.New(f.store, f.store, nil, nil, nil)
		mgr.Now = func() time.Time { return f.now }

		// ai.enabled: false baseline.
		hOff := httpmanager.NewWithRuns(mgr, authSvc, false)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/manager/providers", nil)
		req.Header.Set("Authorization", "Bearer "+ownerToken)
		rec := httptest.NewRecorder()
		hOff.ServeHTTP(rec, req)
		Expect(rec.Code).To(Equal(http.StatusOK))
		var pResp struct {
			Data domain.ManagerProvidersView `json:"data"`
		}
		Expect(json.Unmarshal(rec.Body.Bytes(), &pResp)).To(Succeed())
		Expect(pResp.Data.AIEnabled).To(BeFalse())
		Expect(pResp.Data.Items).To(HaveLen(3))
		codex := pResp.Data.Items[0]
		Expect(codex.ProviderID).To(Equal(domain.ProviderCodex))
		Expect(codex.Approvals).To(ConsistOf(domain.StandingCodexGateApprovals()))
		agy := pResp.Data.Items[2]
		Expect(agy.ProviderID).To(Equal(domain.ProviderAgy))
		Expect(agy.StandingAgyApplied).To(BeTrue())
		Expect(agy.Approvals).To(ConsistOf(domain.StandingAgyGateApprovals()))
		Expect(*agy.WebSearchPresent).To(BeTrue())

		// Admit two distinct manager runs -> verify next_cursor pagination on limit=1 (L1).
		proj2 := f.createProject("Status Surface 2")
		runRes, err := mgr.AdmitManagerRun(f.ctx, f.ownerID, domain.ManagerRunRequest{ProjectIDs: []string{projID}})
		Expect(err).NotTo(HaveOccurred())
		Expect(runRes.Jobs).To(HaveLen(1))
		Expect(runRes.Jobs[0].ProviderID).To(Equal(domain.ProviderCodex))
		_, err = mgr.AdmitManagerRun(f.ctx, f.ownerID, domain.ManagerRunRequest{ProjectIDs: []string{proj2}})
		Expect(err).NotTo(HaveOccurred())

		req = httptest.NewRequest(http.MethodGet, "/api/v1/manager/runs?limit=1", nil)
		req.Header.Set("Authorization", "Bearer "+ownerToken)
		rec = httptest.NewRecorder()
		hOff.ServeHTTP(rec, req)
		Expect(rec.Code).To(Equal(http.StatusOK))
		var rResp struct {
			Data domain.ManagerRunListPage `json:"data"`
		}
		Expect(json.Unmarshal(rec.Body.Bytes(), &rResp)).To(Succeed())
		Expect(rResp.Data.Items).To(HaveLen(1))
		Expect(rResp.Data.Items[0].ProviderID).To(Equal(domain.ProviderCodex))
		Expect(rResp.Data.NextCursor).NotTo(BeNil())
		Expect(*rResp.Data.NextCursor).NotTo(BeEmpty())

		// Unauthenticated -> 401.
		req = httptest.NewRequest(http.MethodGet, "/api/v1/manager/runs", nil)
		rec = httptest.NewRecorder()
		hOff.ServeHTTP(rec, req)
		Expect(rec.Code).To(Equal(http.StatusUnauthorized))

		// N6: Reconcile leaves manager session OPEN (no purge) when OnMailboxNotes fails.
		failFake := newSessionFake()
		failFake.selfNoteBody = "must-not-be-lost"
		sid := "sess-rec-fail"
		tid := "t-rec-1"
		failFake.sessions[sid] = &dolgorae.SessionSnapshot{SessionID: sid, Driver: domain.DolgoraeDriverCodex, Status: "active"}
		failFake.turns[sid] = []*dolgorae.TurnRecord{{TurnID: tid, SessionID: sid, Status: "completed"}}
		failFake.outputs[tid] = &dolgorae.TurnAssistantOutput{InlineText: sPtr(`{"summary":"done"}`)}
		failFake.mailbox[sid] = []dolgorae.MailboxMessage{{
			MessageID: "self-rec-1", Cursor: "1", SessionID: sid, Kind: "note",
			SenderKind: "self", Subject: sPtr("handoff"), InlineBody: sPtr("must-not-be-lost"), CreatedAt: "2026-12-24T00:00:00Z",
		}}
		failReg := dolgorae.NewRegistry(dolgorae.RegistryOptions{
			Client: dolgorae.NewClient(strictRT{handler: failFake}),
			Store:  f.store,
			Bytes:  f.store,
			Clock:  staticClock{t: f.now},
			OnMailboxNotes: func(context.Context, domain.ProviderAttempt, []dolgorae.CollectedNote) error {
				return errors.New("simulated note persistence error")
			},
		})
		recDrv, _ := failReg.Driver(domain.ProviderCodex)
		recOut, recErr := recDrv.Reconcile(f.ctx, domain.ProviderAttempt{
			ID: "att-rec-fail", Provider: domain.ProviderCodex, SessionID: sid, RequestID: tid,
			Transport: &domain.ProviderTransport{
				Provider: domain.ProviderCodex,
				Dolgorae: &domain.DolgoraeSessionAudit{SessionKind: domain.SessionKindManager},
			},
		}, true)
		Expect(recErr).To(HaveOccurred())
		Expect(recOut.State).To(Equal("outcome_unknown"))
		Expect(recOut.LocalClosed).To(BeFalse())
		Expect(recOut.AfterSave).To(BeNil())
		Expect(failFake.purgeCount).To(Equal(0))

		// N4 & N7: Reconciling a pre-ack generation attempt populates AcceptedAt +
		// ack flags alongside PublicFinalSHA and calls CloseSession ONCE.
		genFake := newSessionFake()
		gSID := "sess-rec-gen"
		gTID := "t-gen-1"
		gCWD := filepath.Join(f.tmpDir, "rec-gen-cwd")
		Expect(os.MkdirAll(filepath.Join(gCWD, "result"), 0o700)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(gCWD, "result", "index.html"), []byte("<h1>Recovered</h1>"), 0o600)).To(Succeed())
		genFake.sessions[gSID] = &dolgorae.SessionSnapshot{SessionID: gSID, Driver: domain.DolgoraeDriverCodex, Workspace: gCWD, Status: "active"}
		genFake.turns[gSID] = []*dolgorae.TurnRecord{{TurnID: gTID, SessionID: gSID, Status: "completed"}}
		genFake.outputs[gTID] = &dolgorae.TurnAssistantOutput{
			StructuredOutput: json.RawMessage(`{"changed_paths":["index.html"],"removed_paths":[],"summary":"recovered"}`),
		}
		genReg := dolgorae.NewRegistry(dolgorae.RegistryOptions{
			Client: dolgorae.NewClient(strictRT{handler: genFake}),
			Store:  f.store,
			Bytes:  f.store,
			Clock:  staticClock{t: f.now},
		})
		genRec, _ := genReg.Driver(domain.ProviderCodex)
		genOut, gErr := genRec.Reconcile(f.ctx, domain.ProviderAttempt{
			ID: "att-rec-gen", Provider: domain.ProviderCodex, SessionID: gSID, RequestID: gTID,
			Transport: &domain.ProviderTransport{
				Provider: domain.ProviderCodex,
				CWD:      gCWD,
				Sandbox:  "workspace-write",
				Generation: &domain.GenerationTransport{
					Format:          "directory_zip",
					Prompt:          &domain.ProviderText{Hash: strings.Repeat("a", 64), Size: 10},
					SkillDiscovered: true,
				},
				Dolgorae: &domain.DolgoraeSessionAudit{SessionKind: domain.SessionKindWorkspaceWriting},
			},
		}, true)
		Expect(gErr).NotTo(HaveOccurred())
		Expect(genOut.State).To(Equal("result_saved"))
		Expect(genOut.AfterSave).NotTo(BeNil())
		gTR, gAfterErr := genOut.AfterSave(f.ctx)
		Expect(gAfterErr).NotTo(HaveOccurred())
		_ = genOut.Body.Close()
		Expect(gTR.AcceptedAt).NotTo(BeEmpty())
		Expect(gTR.Generation.SkillInputAcknowledged).To(BeTrue())
		Expect(gTR.Generation.PromptInputAcknowledged).To(BeTrue())
		Expect(gTR.Generation.PublicFinalSHA).To(HaveLen(64))
		Expect(gTR.Dolgorae.ExitProof).NotTo(BeNil())
		Expect(gTR.Dolgorae.ExitProof.WorkspaceCaptureAllowed).To(BeTrue())
		Expect(genFake.closeCount[gSID]).To(Equal(1))

		_ = work.ProviderCoordinator{}
		_ = storagetest.NewUUID
	})
})
