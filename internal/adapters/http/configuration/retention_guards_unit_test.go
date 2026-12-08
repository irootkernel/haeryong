package configuration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	httpconfig "haeryong.local/haeryong/internal/adapters/http/configuration"
	appauth "haeryong.local/haeryong/internal/application/auth"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/retention"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

var _ = Describe("retention HTTP authentication, authorization, and validation guards", Label("unit"), func() {
	It("enforces 401 unauthenticated, 403 workflow grant, 400 query params, and 428/400/412 reconcile-clock preconditions", func() {
		ctx := context.Background()
		store, auth, ownerToken := ownerProfile(GinkgoT())
		clock := retention.NewFakeClock(time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC))
		coord := retention.New(store, auth, nil, nil, clock)
		core := appconfig.New(store, auth, nil)
		core.RetentionEligibility = coord.Eligibility
		core.RetentionAudit = coord.Audit
		core.RetentionReconcileClock = func(ctx context.Context, token, key string, expectedRev int64, confirmed bool) (domain.Response, error) {
			return coord.ReconcileClock(ctx, token, key, retention.ReconcileClockRequest{
				ExpectedConfigRevision: expectedRev,
				Confirmed:              confirmed,
			})
		}
		handler := httpconfig.New(core)

		// Issue a non-owner workflow grant token.
		health, err := store.Health(ctx)
		Expect(err).NotTo(HaveOccurred())
		grantKey, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		bindingID, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		credID, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		grantToken, err := sec.Secret()
		Expect(err).NotTo(HaveOccurred())
		_, err = auth.IssueWorkflowGrant(ctx, ownerToken, grantKey, appauth.WorkflowGrantRequest{
			BindingID:       bindingID,
			CredentialID:    credID,
			TokenVerifier:   sec.Verifier("workflow", grantToken),
			Workflow:        "generation",
			ProjectID:       health.Library.UnfiledProjectID,
			ProviderID:      "codex",
			SourceSelection: json.RawMessage(`{}`),
		})
		Expect(err).NotTo(HaveOccurred())

		do := func(method, path, token string, body any, idempotencyKey string) *httptest.ResponseRecorder {
			var reader *bytes.Reader
			if body != nil {
				raw, err := json.Marshal(body)
				Expect(err).NotTo(HaveOccurred())
				reader = bytes.NewReader(raw)
			} else {
				reader = bytes.NewReader(nil)
			}
			req := httptest.NewRequest(method, path, reader)
			if token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			if idempotencyKey != "" {
				req.Header.Set("Idempotency-Key", idempotencyKey)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			return rec
		}

		// 401 unauthenticated.
		Expect(do(http.MethodGet, "/api/v1/retention/eligibility", "", nil, "").Code).To(Equal(http.StatusUnauthorized))
		Expect(do(http.MethodGet, "/api/v1/retention/audit", "", nil, "").Code).To(Equal(http.StatusUnauthorized))
		Expect(do(http.MethodPost, "/api/v1/retention/reconcile-clock", "", map[string]any{"expected_config_revision": 1, "confirmed": true}, grantKey).Code).To(Equal(http.StatusUnauthorized))

		// 403 workflow grant (owner-only routes).
		opKey, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		Expect(do(http.MethodGet, "/api/v1/retention/eligibility", grantToken, nil, "").Code).To(Equal(http.StatusForbidden))
		Expect(do(http.MethodGet, "/api/v1/retention/audit", grantToken, nil, "").Code).To(Equal(http.StatusForbidden))
		Expect(do(http.MethodPost, "/api/v1/retention/reconcile-clock", grantToken, map[string]any{"expected_config_revision": 1, "confirmed": true}, opKey).Code).To(Equal(http.StatusForbidden))

		// 400 closed query parameter guards.
		Expect(do(http.MethodGet, "/api/v1/retention/eligibility?extra=1", ownerToken, nil, "").Code).To(Equal(http.StatusBadRequest))
		Expect(do(http.MethodGet, "/api/v1/retention/audit?limit=0", ownerToken, nil, "").Code).To(Equal(http.StatusBadRequest))

		// 428 / 400 / 412 reconcile-clock preconditions.
		cfg, err := core.Read(ctx, ownerToken)
		Expect(err).NotTo(HaveOccurred())
		Expect(do(http.MethodPost, "/api/v1/retention/reconcile-clock", ownerToken, map[string]any{
			"expected_config_revision": cfg.ConfigRevision, "confirmed": true,
		}, "").Code).To(Equal(http.StatusPreconditionRequired))

		key2, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		Expect(do(http.MethodPost, "/api/v1/retention/reconcile-clock", ownerToken, map[string]any{
			"expected_config_revision": cfg.ConfigRevision, "confirmed": false,
		}, key2).Code).To(Equal(http.StatusBadRequest))

		key3, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		Expect(do(http.MethodPost, "/api/v1/retention/reconcile-clock", ownerToken, map[string]any{
			"expected_config_revision": cfg.ConfigRevision + 99, "confirmed": true,
		}, key3).Code).To(Equal(http.StatusPreconditionFailed))
	})
})
