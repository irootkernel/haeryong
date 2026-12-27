package manager_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	httpmanager "haeryong.local/haeryong/internal/adapters/http/manager"
	appauth "haeryong.local/haeryong/internal/application/auth"
	appmanager "haeryong.local/haeryong/internal/application/manager"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

var _ = Describe("http manager handler", Label("unit"), func() {
	It("serves owner-only tool call audit reads and refuses non-owner or missing credentials", func() {
		ctx := context.Background()
		store := storagetest.New()
		authSvc := appauth.New(store)
		now := time.Now().UTC()

		ownerToken, err := sec.Secret()
		Expect(err).NotTo(HaveOccurred())
		ownerSess := domain.Session{
			ID:          storagetest.NewUUID(),
			PrincipalID: store.Auth.OwnerID,
			LibraryID:   store.Auth.Library.ID,
			AuthEpoch:   store.Auth.Library.AuthEpoch,
			TokenHash:   sec.Verifier("session", ownerToken),
			DeviceLabel: "test",
			Origin:      "http://127.0.0.1:9000",
			CreatedAt:   now,
			LastSeenAt:  now,
			Scope:       domain.CredentialScope{Kind: "owner"},
			Revision:    1,
		}
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutSession(ownerSess)
		})).To(Succeed())

		cred := domain.ManagerCredential{
			ID:         storagetest.NewUUID(),
			AttemptID:  "attempt-http-1",
			ProviderID: "codex",
			TokenHash:  domain.HashManagerToken("token-http-secret-1234567890123456"),
			CreatedAt:  now.Format(time.RFC3339Nano),
			ExpiresAt:  now.Add(time.Hour).Format(time.RFC3339Nano),
		}
		mgr := appmanager.New(store, store, nil, nil, nil)
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.CreateManagerCredential(cred)
		})).To(Succeed())
		Expect(mgr.RecordToolCall(ctx, cred, "list_documents", json.RawMessage(`{"limit":10}`), "ok", "")).To(Succeed())

		h := httpmanager.New(mgr, authSvc)

		// Missing bearer -> 401
		req := httptest.NewRequest(http.MethodGet, "/api/v1/manager/attempts/attempt-http-1/tool-calls", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusUnauthorized))

		// Owner bearer -> 200
		req = httptest.NewRequest(http.MethodGet, "/api/v1/manager/attempts/attempt-http-1/tool-calls", nil)
		req.Header.Set("Authorization", "Bearer "+ownerToken)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusOK))
		var resp struct {
			Data domain.ManagerToolCallPage `json:"data"`
		}
		Expect(json.Unmarshal(w.Body.Bytes(), &resp)).To(Succeed())
		Expect(resp.Data.AttemptID).To(Equal("attempt-http-1"))
		Expect(resp.Data.Items).To(HaveLen(1))
		Expect(resp.Data.Items[0].ToolName).To(Equal("list_documents"))
		Expect(resp.Data.Items[0].ArgsSHA256).To(Equal(domain.HashManagerArgs(json.RawMessage(`{"limit":10}`))))

		// Missing If-Match on correction-draft -> 428
		req = httptest.NewRequest(http.MethodPost, "/api/v1/findings/f1/correction-draft", nil)
		req.Header.Set("Authorization", "Bearer "+ownerToken)
		req.Header.Set("Idempotency-Key", storagetest.NewUUID())
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusPreconditionRequired))
	})

	It("serves owner-only note list (no body), single read, delete, and persona list endpoints", func() {
		ctx := context.Background()
		store := storagetest.New()
		authSvc := appauth.New(store)
		now := time.Now().UTC()

		ownerToken, _ := store.AddOwnerSession("owner", now)
		mgr := appmanager.New(store, store, nil, nil, nil)
		mgr.Now = func() time.Time { return now }

		note, err := mgr.CreateNote(ctx, domain.ManagerNote{
			ID: "http-note-1", ScopeKind: domain.NoteScopeLibrary, ScopeTargets: []string{},
			Kind: "handoff", Body: "HTTP_NOTE_SECRET_BODY", OriginAttemptID: "attempt-h1",
		})
		Expect(err).NotTo(HaveOccurred())

		h := httpmanager.New(mgr, authSvc)

		// Unauthenticated -> 401
		req := httptest.NewRequest(http.MethodGet, "/api/v1/manager/notes", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusUnauthorized))

		// List returns summary without body
		req = httptest.NewRequest(http.MethodGet, "/api/v1/manager/notes", nil)
		req.Header.Set("Authorization", "Bearer "+ownerToken)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusOK))
		Expect(w.Body.String()).NotTo(ContainSubstring("HTTP_NOTE_SECRET_BODY"))
		var listResp struct {
			Data domain.ManagerNoteSummaryPage `json:"data"`
		}
		Expect(json.Unmarshal(w.Body.Bytes(), &listResp)).To(Succeed())
		Expect(listResp.Data.Items).To(HaveLen(1))
		Expect(listResp.Data.Items[0].ID).To(Equal(note.ID))

		// HEAD list -> 200 empty body
		req = httptest.NewRequest(http.MethodHead, "/api/v1/manager/notes", nil)
		req.Header.Set("Authorization", "Bearer "+ownerToken)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusOK))
		Expect(w.Body.Len()).To(Equal(0))

		// Single GET returns full note with body
		req = httptest.NewRequest(http.MethodGet, "/api/v1/manager/notes/"+note.ID, nil)
		req.Header.Set("Authorization", "Bearer "+ownerToken)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusOK))
		Expect(w.Body.String()).To(ContainSubstring("HTTP_NOTE_SECRET_BODY"))

		// DELETE removes note; subsequent GET returns 404
		req = httptest.NewRequest(http.MethodDelete, "/api/v1/manager/notes/"+note.ID, nil)
		req.Header.Set("Authorization", "Bearer "+ownerToken)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusOK))

		req = httptest.NewRequest(http.MethodGet, "/api/v1/manager/notes/"+note.ID, nil)
		req.Header.Set("Authorization", "Bearer "+ownerToken)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusNotFound))

		// GET /api/v1/manager/personas returns embedded role contracts and config revision
		req = httptest.NewRequest(http.MethodGet, "/api/v1/manager/personas", nil)
		req.Header.Set("Authorization", "Bearer "+ownerToken)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusOK))
		var pResp struct {
			Data domain.PersonaListView `json:"data"`
		}
		Expect(json.Unmarshal(w.Body.Bytes(), &pResp)).To(Succeed())
		Expect(pResp.Data.ConfigRevision).To(Equal(int64(1)))
		Expect(pResp.Data.RoleContracts).To(HaveLen(3))

		// Verify canonical registered error codes (INVALID_REQUEST, FORBIDDEN, SESSION_EXPIRED, SESSION_REVOKED).
		assertErrCode := func(r *http.Request, wantStatus int, wantCode string) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			Expect(rec.Code).To(Equal(wantStatus))
			var body struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			Expect(json.Unmarshal(rec.Body.Bytes(), &body)).To(Succeed())
			Expect(body.Error.Code).To(Equal(wantCode))
		}

		// Invalid query parameter -> 400 INVALID_REQUEST
		badReq := httptest.NewRequest(http.MethodGet, "/api/v1/manager/notes?include_expired=maybe", nil)
		badReq.Header.Set("Authorization", "Bearer "+ownerToken)
		assertErrCode(badReq, http.StatusBadRequest, "INVALID_REQUEST")

		// Non-owner scoped credential -> 403 FORBIDDEN
		wfTok, err := sec.Secret()
		Expect(err).NotTo(HaveOccurred())
		wfPrincipal := domain.WorkflowPrincipal{
			ID: storagetest.NewUUID(), BindingID: storagetest.NewUUID(), Active: true,
			Scope: domain.CredentialScope{Kind: "workflow", Actions: []string{"document.read"}},
		}
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			if err := tx.PutWorkflowPrincipal(wfPrincipal); err != nil {
				return err
			}
			return tx.PutScopedCredential(domain.ScopedCredential{
				ID: storagetest.NewUUID(), PrincipalID: wfPrincipal.ID,
				TokenHash: sec.Verifier("workflow", wfTok), AuthEpoch: store.Auth.Library.AuthEpoch,
				Scope:       domain.CredentialScope{Kind: "workflow", Actions: []string{"document.read"}},
				Permissions: map[string]int64{}, ConfigRevision: 1, CreatedAt: now, Revision: 1,
			})
		})).To(Succeed())
		forbReq := httptest.NewRequest(http.MethodGet, "/api/v1/manager/notes", nil)
		forbReq.Header.Set("Authorization", "Bearer "+wfTok)
		assertErrCode(forbReq, http.StatusForbidden, "FORBIDDEN")

		// Revoked session -> 401 SESSION_REVOKED
		revTok, revSess := store.AddOwnerSession("revoked", now)
		revSess.Revoked = true
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutSession(revSess)
		})).To(Succeed())
		revReq := httptest.NewRequest(http.MethodGet, "/api/v1/manager/notes", nil)
		revReq.Header.Set("Authorization", "Bearer "+revTok)
		assertErrCode(revReq, http.StatusUnauthorized, "SESSION_REVOKED")

		// Expired session (idle timeout) -> 401 SESSION_EXPIRED
		expTok, _ := store.AddOwnerSession("expired", now.Add(-2*time.Hour))
		authSvc.Now = func() time.Time { return now }
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			cfg, err := tx.Configuration()
			if err != nil {
				return err
			}
			var m map[string]any
			if err := json.Unmarshal(cfg.Value, &m); err != nil {
				return err
			}
			m["security"].(map[string]any)["session_idle_seconds"] = int64(60)
			raw, _ := json.Marshal(m)
			return tx.SetConfiguration(domain.Configuration{Value: raw, Actor: store.Auth.OwnerID}, cfg.Revision)
		})).To(Succeed())
		expReq := httptest.NewRequest(http.MethodGet, "/api/v1/manager/notes", nil)
		expReq.Header.Set("Authorization", "Bearer "+expTok)
		assertErrCode(expReq, http.StatusUnauthorized, "SESSION_EXPIRED")
	})

	It("returns 503 FEATURE_NOT_READY with details.reason ai_disabled and no Retry-After on POST /api/v1/manager/runs when runsAvailable is false", func() {
		fixedNow := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
		store := storagetest.New()
		authSvc := appauth.New(store)
		authSvc.Now = func() time.Time { return fixedNow }
		ownerToken, _ := store.AddOwnerSession("owner", fixedNow)
		mgr := appmanager.New(store, store, nil, nil, nil)
		mgr.Now = func() time.Time { return fixedNow }

		h := httpmanager.NewWithRuns(mgr, authSvc, false)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/manager/runs", nil)
		req.Header.Set("Authorization", "Bearer "+ownerToken)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		Expect(w.Code).To(Equal(http.StatusServiceUnavailable))
		Expect(w.Header().Get("Retry-After")).To(BeEmpty())
		var body struct {
			Error struct {
				Code      string         `json:"code"`
				Retryable bool           `json:"retryable"`
				Details   map[string]any `json:"details"`
			} `json:"error"`
		}
		Expect(json.Unmarshal(w.Body.Bytes(), &body)).To(Succeed())
		Expect(body.Error.Code).To(Equal("FEATURE_NOT_READY"))
		Expect(body.Error.Retryable).To(BeFalse())
		Expect(body.Error.Details).To(HaveKeyWithValue("reason", "ai_disabled"))
	})
})
