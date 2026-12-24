package manager_integration_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	httpmanager "haeryong.local/haeryong/internal/adapters/http/manager"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	appmanager "haeryong.local/haeryong/internal/application/manager"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("manager personas, role contracts, and scoped notes integration", Label("integration"), func() {
	It("covers T-012-03-01..05 against real SQLite storage, revisioned configuration, MCP server, and HTTP handler", func() {
		f := newFixture()
		projA := f.createProject("Project Alpha")
		projB := f.createProject("Project Beta")

		cfgSvc := appconfig.New(f.store, f.auth, nil)
		cfgSvc.Now = func() time.Time { return f.now }

		// 1. T-012-03-01 & T-012-03-05: Plan & commit two personas assigned to Project Alpha
		planResp, err := cfgSvc.Plan(f.ctx, f.ownerTok, "", appconfig.PlanRequest{
			Scope:            appconfig.Scope{Kind: "library"},
			ExpectedRevision: 1,
			Changes: map[string]any{
				"personas": map[string]any{
					"default_persona_id": "alpha_default",
					"items": map[string]any{
						"alpha_default": map[string]any{"name": "Alpha Default", "instructions": "Keep links minimal and exact."},
						"alpha_deep":    map[string]any{"name": "Alpha Deep", "instructions": "Cross-check all related topics.", "effort": "high"},
					},
				},
				"projects": map[string]any{
					projA: map[string]any{
						"persona_ids":        []any{"alpha_default", "alpha_deep"},
						"default_persona_id": "alpha_default",
					},
				},
			},
		})
		Expect(err).NotTo(HaveOccurred())
		var plan domain.ConfigurationPlan
		Expect(json.Unmarshal(planResp.Body, &plan)).To(Succeed())
		_, err = cfgSvc.Commit(f.ctx, f.ownerTok, plan.ID, "", appconfig.CommitRequest{ExpectedRevision: 1, Confirmed: true})
		Expect(err).NotTo(HaveOccurred())

		// Invalid edit preserves rev 2
		_, err = cfgSvc.Plan(f.ctx, f.ownerTok, "", appconfig.PlanRequest{
			Scope:            appconfig.Scope{Kind: "library"},
			ExpectedRevision: 2,
			Changes:          map[string]any{"personas": map[string]any{"items": map[string]any{"alpha_default": nil}}},
		})
		Expect(err).To(HaveOccurred())
		curCfg, err := f.store.Configuration(f.ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(curCfg.Revision).To(Equal(int64(2)))

		// Stale edit conflicts without overwriting rev 2
		_, err = cfgSvc.Plan(f.ctx, f.ownerTok, "", appconfig.PlanRequest{
			Scope:            appconfig.Scope{Kind: "library"},
			ExpectedRevision: 1,
			Changes:          map[string]any{"personas": map[string]any{"default_persona_id": "alpha_deep"}},
		})
		Expect(err).To(MatchError(domain.ErrPrecondition))

		// Resolve default vs explicit persona -> distinct digests
		pDef, _, digDef, err := f.mgr.ResolveProjectPersona(f.ctx, projA, "", domain.SessionKindManager)
		Expect(err).NotTo(HaveOccurred())
		Expect(pDef.PersonaID).To(Equal("alpha_default"))
		Expect(pDef.Source).To(Equal("project_default"))

		pExp, _, digExp, err := f.mgr.ResolveProjectPersona(f.ctx, projA, "alpha_deep", domain.SessionKindManager)
		Expect(err).NotTo(HaveOccurred())
		Expect(pExp.PersonaID).To(Equal("alpha_deep"))
		Expect(pExp.Source).To(Equal("explicit"))
		Expect(digDef).NotTo(Equal(digExp))

		// 2. T-012-03-02: MCP server refuses persona / role-contract mutation and audits durably
		credPath := filepath.Join(f.tmpDir, "persona-refuse-cred.json")
		cred, err := f.mgr.IssueCredential(f.ctx, "attempt-int-refuse", "codex", time.Hour, credPath)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { _ = os.Remove(credPath) })

		var inBuf bytes.Buffer
		inBuf.WriteString(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create_persona","arguments":{"id":"evil","name":"Evil","instructions":"bad"}}}` + "\n")
		inBuf.WriteString(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"update_persona","arguments":{"id":"alpha_default","instructions":"bad"}}}` + "\n")
		inBuf.WriteString(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"set_role_contract","arguments":{"session_kind":"manager","text":"bad"}}}` + "\n")
		var outBuf bytes.Buffer
		Expect(f.mgr.ServeMCP(f.ctx, credPath, cred.AttemptID, &inBuf, &outBuf)).To(Succeed())

		calls, err := f.mgr.ListToolCalls(f.ctx, cred.AttemptID, 0, 10)
		Expect(err).NotTo(HaveOccurred())
		Expect(calls.Items).To(HaveLen(3))
		for _, c := range calls.Items {
			Expect(c.Outcome).To(Equal("denied"))
			Expect(c.ErrorCode).To(Equal("DENIED"))
		}
		curCfg, err = f.store.Configuration(f.ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(curCfg.Revision).To(Equal(int64(2)))

		// 3. T-012-03-03 & T-012-03-04: Scoped notes delivery, request identity binding, HTTP owner CRUD, zero search leakage
		future := f.now.Add(2 * time.Hour).Format(time.RFC3339Nano)
		past := f.now.Add(-time.Minute).Format(time.RFC3339Nano)
		noteMarker := "UNIQUE_INT_NOTE_MARKER_7731"

		nA, err := f.mgr.CreateNote(f.ctx, domain.ManagerNote{
			ID: "int-note-a", ScopeKind: domain.NoteScopeProject, ScopeTargets: []string{projA},
			Kind: "handoff", Body: noteMarker + " alpha", OriginAttemptID: "attempt-int-refuse", ExpiresAt: &future,
		})
		Expect(err).NotTo(HaveOccurred())
		_, err = f.mgr.CreateNote(f.ctx, domain.ManagerNote{
			ID: "int-note-b", ScopeKind: domain.NoteScopeProject, ScopeTargets: []string{projB},
			Kind: "handoff", Body: "beta-only", OriginAttemptID: "attempt-int-refuse", ExpiresAt: &future,
		})
		Expect(err).NotTo(HaveOccurred())
		_, err = f.mgr.CreateNote(f.ctx, domain.ManagerNote{
			ID: "int-note-exp", ScopeKind: domain.NoteScopeLibrary, ScopeTargets: []string{},
			Kind: "handoff", Body: "expired-lib", OriginAttemptID: "attempt-int-refuse", ExpiresAt: &past,
		})
		Expect(err).NotTo(HaveOccurred())

		delivA, err := f.mgr.SelectNotesForSession(f.ctx, domain.ManagerNoteScope{ProjectIDs: []string{projA}}, domain.ManagerNoteSelectLimits{MaxCount: 10, MaxBytes: 4096})
		Expect(err).NotTo(HaveOccurred())
		Expect(delivA.NoteIDs).To(Equal([]string{"int-note-a"}))

		delivB, err := f.mgr.SelectNotesForSession(f.ctx, domain.ManagerNoteScope{ProjectIDs: []string{projB}}, domain.ManagerNoteSelectLimits{MaxCount: 10, MaxBytes: 4096})
		Expect(err).NotTo(HaveOccurred())
		Expect(delivB.NoteIDs).To(Equal([]string{"int-note-b"}))
		Expect(delivA.NoteIDsDigest).NotTo(Equal(delivB.NoteIDsDigest))

		target := json.RawMessage(`{"project_id":"` + projA + `"}`)
		reqA, err := domain.ProviderSemanticRequestSHA("codex", f.ownerID, target, domain.ProviderInvocation{
			Prompt: "run manager",
			Session: &domain.ManagerSessionBinding{
				SessionKind: domain.SessionKindManager, PersonaID: pDef.PersonaID,
				InstructionDigest: digDef, NoteIDs: delivA.NoteIDs, NoteIDsDigest: delivA.NoteIDsDigest,
			},
		}, nil)
		Expect(err).NotTo(HaveOccurred())
		reqB, err := domain.ProviderSemanticRequestSHA("codex", f.ownerID, target, domain.ProviderInvocation{
			Prompt: "run manager",
			Session: &domain.ManagerSessionBinding{
				SessionKind: domain.SessionKindManager, PersonaID: pExp.PersonaID,
				InstructionDigest: digExp, NoteIDs: delivA.NoteIDs, NoteIDsDigest: delivA.NoteIDsDigest,
			},
		}, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(reqA).NotTo(Equal(reqB))

		// Search never returns notes
		searchRes, err := f.mgr.Search(f.ctx, appmanager.SearchArgs{Query: noteMarker})
		Expect(err).NotTo(HaveOccurred())
		Expect(searchRes.Items).To(BeEmpty())

		// Owner HTTP list omits body, single GET returns body, DELETE removes from delivery
		h := httpmanager.New(f.mgr, f.auth)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/manager/notes?project_id="+projA, nil)
		req.Header.Set("Authorization", "Bearer "+f.ownerTok)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusOK))
		Expect(w.Body.String()).NotTo(ContainSubstring(noteMarker))
		Expect(w.Body.String()).To(ContainSubstring(nA.ID))

		req = httptest.NewRequest(http.MethodGet, "/api/v1/manager/notes/"+nA.ID, nil)
		req.Header.Set("Authorization", "Bearer "+f.ownerTok)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusOK))
		Expect(w.Body.String()).To(ContainSubstring(noteMarker))

		req = httptest.NewRequest(http.MethodDelete, "/api/v1/manager/notes/"+nA.ID, nil)
		req.Header.Set("Authorization", "Bearer "+f.ownerTok)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusOK))

		delivAfter, err := f.mgr.SelectNotesForSession(f.ctx, domain.ManagerNoteScope{ProjectIDs: []string{projA}}, domain.ManagerNoteSelectLimits{})
		Expect(err).NotTo(HaveOccurred())
		Expect(delivAfter.NoteIDs).To(BeEmpty())

		// Confirm personas HTTP endpoint reflects rev 2 and 3 embedded role contracts
		req = httptest.NewRequest(http.MethodGet, "/api/v1/manager/personas", nil)
		req.Header.Set("Authorization", "Bearer "+f.ownerTok)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusOK))
		Expect(strings.Contains(w.Body.String(), `"alpha_default"`)).To(BeTrue())
		Expect(strings.Contains(w.Body.String(), `"alpha_deep"`)).To(BeTrue())
	})
})
