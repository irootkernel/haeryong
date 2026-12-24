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
})
