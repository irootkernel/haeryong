package auth_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httpconfig "haeryong.local/haeryong/internal/adapters/http/configuration"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	httpmanager "haeryong.local/haeryong/internal/adapters/http/manager"
	httpscans "haeryong.local/haeryong/internal/adapters/http/scans"
	httpsource "haeryong.local/haeryong/internal/adapters/http/source"
	httpv1 "haeryong.local/haeryong/internal/adapters/http/v1"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/auth/authtest"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/generation"
	importer "haeryong.local/haeryong/internal/application/import"
	appmanager "haeryong.local/haeryong/internal/application/manager"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/questions"
	"haeryong.local/haeryong/internal/application/scan"
	"haeryong.local/haeryong/internal/application/source"
	appstorage "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/tests/contracts"
)

const (
	parityID        = "11111111-1111-4111-8111-111111111111"
	parityOpID      = "22222222-2222-4222-8222-222222222222"
	paritySessionID = "33333333-3333-4333-8333-333333333333"
	parityHost      = "127.0.0.1:9270"
	parityOrigin    = "http://" + parityHost
)

type routeSpy struct {
	importsHandler http.Handler
	other          []http.Handler
}

func (rs routeSpy) Handles(r *http.Request) bool {
	if scoped, ok := rs.importsHandler.(interface{ Handles(*http.Request) bool }); ok && scoped.Handles(r) {
		return true
	}
	for _, h := range rs.other {
		if h == nil {
			continue
		}
		if scoped, ok := h.(interface{ Handles(*http.Request) bool }); ok && scoped.Handles(r) {
			return true
		}
	}
	return false
}

func (rs routeSpy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Exercise real httpimports.ServeHTTP so method-blind Handles() cannot hide invalid methods.
	if scoped, ok := rs.importsHandler.(interface{ Handles(*http.Request) bool }); ok && scoped.Handles(r) {
		w.Header().Set("X-Parity-Dispatched", "imports")
		rs.importsHandler.ServeHTTP(w, r)
		return
	}
	for _, h := range rs.other {
		if h == nil {
			continue
		}
		if scoped, ok := h.(interface{ Handles(*http.Request) bool }); ok && scoped.Handles(r) {
			w.Header().Set("X-Parity-Dispatched", "product")
			w.WriteHeader(http.StatusTeapot)
			return
		}
	}
	http.NotFound(w, r)
}

func materializePath(template string) string {
	replacer := strings.NewReplacer(
		"{id}", parityID,
		"{operation_id}", parityOpID,
		"{session_id}", paritySessionID,
		"{evidence_id}", "ev-sample",
		"{index}", "0",
	)
	return replacer.Replace(template)
}

var _ = Describe("T-019-03-02 operation-manifest.json router dispatch parity", Label("unit"), func() {
	var (
		manifest struct {
			Operations []struct {
				ID     string `json:"id"`
				Method string `json:"method"`
				Path   string `json:"path"`
				Class  string `json:"class"`
				Remote bool   `json:"remote"`
			} `json:"operations"`
		}
		store   *storagetest.MemoryStore
		core    *appauth.Service
		token   string
		product http.Handler
		cockpit http.Handler
	)

	BeforeEach(func() {
		Expect(json.Unmarshal([]byte(contracts.OperationManifest), &manifest)).To(Succeed())
		Expect(manifest.Operations).To(HaveLen(223))

		ctx := context.Background()
		store = storagetest.New()
		core = appauth.New(store)
		core.Now = func() time.Time { return time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC) }

		// Create a real owner session inside the in-memory store via local-control issuance.
		issued, err := authtest.IssueOwner(ctx, core, parityOrigin, "parity-owner")
		Expect(err).NotTo(HaveOccurred())
		token = issued.Token

		// Seed minimal records so valid /api/v1/{jobs,operations,uploads} dispatch returns non-404.
		Expect(store.Write(ctx, func(tx appstorage.WriteTx) error {
			authState, err := tx.AuthState()
			if err != nil {
				return err
			}
			now := core.Now()
			stamp := now.Format(time.RFC3339Nano)
			if _, _, err := tx.ReserveOperation(domain.Request{
				Key:    domain.OperationKey{PrincipalID: authState.OwnerID, OperationID: parityOpID},
				Method: http.MethodPost,
				Target: "/api/v1/imports",
			}, func() ([]byte, error) { return []byte(`{}`), nil }); err != nil {
				return err
			}
			if err := tx.CreateJob(domain.Job{
				ID:    parityID,
				Kind:  "upload_seal",
				State: "queued",
			}); err != nil {
				return err
			}
			if err := tx.RegisterProject(domain.Project{
				ID:   parityID,
				Name: "Parity Project",
			}); err != nil {
				return err
			}
			return tx.CreateUpload(domain.Upload{
				ID:          parityID,
				PrincipalID: authState.OwnerID,
				Purpose:     "result",
				InputMode:   "directory",
				Target:      json.RawMessage(`{"project_id":"` + parityID + `","document_id":null}`),
				State:       "open",
				CreatedAt:   stamp,
				UpdatedAt:   stamp,
				Revision:    1,
			})
		})).To(Succeed())

		importsCore := &importer.Service{Store: store, Auth: core}
		draftPreview := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Parity-Dispatched", "draft-preview")
			w.WriteHeader(http.StatusTeapot)
		})
		spy := routeSpy{
			importsHandler: httpimports.NewQuestions(
				importsCore,
				&generation.Service{Store: store, Auth: core},
				&questions.Service{Store: store, Auth: core},
				draftPreview,
			),
			other: []http.Handler{
				httpsource.New(&source.Service{}),
				httpscans.New(&scan.Service{}),
				httpmanager.New(appmanager.New(store, store, nil, nil, nil), core),
				httpv1.New(&query.Service{AIEnabled: true, ManagementOverlaysAvailable: true}, nil, nil),
				httpconfig.New(&appconfig.Service{}),
			},
		}
		product, err = httpauth.New(core, httpauth.Policy{
			Hosts:   []string{parityHost},
			Origins: []string{parityOrigin},
		}, spy)
		Expect(err).NotTo(HaveOccurred())
		cockpit, err = httpauth.NewCockpit(core, product, "parity-instance", "test", nil)
		Expect(err).NotTo(HaveOccurred())
	})

	It("dispatches all 212 /api/v1 operations through the real authenticated httpauth handler and enforces CockpitAllows parity", func() {
		seen := make(map[string]struct{}, len(manifest.Operations))
		apiCount := 0
		localCount := 0
		for _, op := range manifest.Operations {
			key := op.Method + " " + op.Path
			Expect(seen).NotTo(HaveKey(key), "duplicate route in operation-manifest.json: %s", key)
			seen[key] = struct{}{}

			if strings.HasPrefix(op.Path, "/local/v1/") {
				localCount++
				continue
			}
			Expect(op.Path).To(HavePrefix("/api/v1/"))
			apiCount++

			concrete := materializePath(op.Path)
			target := parityOrigin + concrete
			if op.Path == "/api/v1/events" && op.Method == http.MethodGet {
				target += "?transport=poll"
			}
			var body []byte
			if op.Method == http.MethodPost || op.Method == http.MethodPut || op.Method == http.MethodPatch {
				body = []byte(`{}`)
			}
			req := httptest.NewRequest(op.Method, target, bytes.NewReader(body))
			req.Host = parityHost
			req.Header.Set("Origin", parityOrigin)
			if body != nil {
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Idempotency-Key", parityOpID)
			}
			// Keep session alive for DELETE /api/v1/session and DELETE /api/v1/sessions/{id} by running them against a fresh check last.
			if op.Method == http.MethodDelete && (op.Path == "/api/v1/session" || op.Path == "/api/v1/sessions/{id}") {
				continue
			}
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			product.ServeHTTP(rec, req)

			Expect(rec.Body.String()).NotTo(ContainSubstring("FEATURE_NOT_READY"),
				"manifest operation %s (%s %s) hit FEATURE_NOT_READY fallback", op.ID, op.Method, concrete)
			if strings.HasPrefix(op.Path, "/api/v1/auth/pairings") {
				// Option A (EPIC-015): the 5 browser-pairing entries stay in frozen
				// operation-manifest.json until Gul E33-T1, while runtime explicitly
				// returns typed JSON 404 NOT_FOUND (browser_pairing_retired).
				Expect(rec.Code).To(Equal(http.StatusNotFound), "retired pairing %s (%s %s)", op.ID, op.Method, concrete)
				Expect(rec.Body.String()).To(ContainSubstring("browser_pairing_retired"))
				Expect(core.CockpitAllows(op.Method, concrete)).To(BeFalse())
				Expect(core.CockpitAllowsRemote(op.Method, concrete)).To(BeFalse())
				continue
			}
			if rec.Header().Get("X-Parity-Dispatched") == "" {
				// Handled directly by httpauth.serveAPI: must not fall through as 404/405
				// or empty-body 503 FEATURE_NOT_READY (HEAD suppresses response body).
				Expect(rec.Code).NotTo(Equal(http.StatusNotFound),
					"httpauth operation %s (%s %s) returned 404: %s", op.ID, op.Method, concrete, rec.Body.String())
				Expect(rec.Code).NotTo(Equal(http.StatusMethodNotAllowed),
					"httpauth operation %s (%s %s) returned 405", op.ID, op.Method, concrete)
				Expect(rec.Code).NotTo(Equal(http.StatusServiceUnavailable),
					"httpauth operation %s (%s %s) returned 503 (FEATURE_NOT_READY fallback): %s", op.ID, op.Method, concrete, rec.Body.String())
			} else if rec.Header().Get("X-Parity-Dispatched") == "imports" {
				// Verify real httpimports handler did not reject an allowed operation as route-not-found.
				// Only unseeded entity-lookup routes may legitimately return 404 NOT_FOUND.
				if rec.Code == http.StatusNotFound {
					if op.Method != http.MethodHead {
						Expect(rec.Body.String()).To(ContainSubstring(`"code":"NOT_FOUND"`),
							"imports operation %s (%s %s) unexpected 404 body: %s", op.ID, op.Method, concrete, rec.Body.String())
					}
					Expect(op.Path).To(BeElementOf(
						"/api/v1/answers/{id}",
						"/api/v1/answers/{id}/body",
						"/api/v1/answers/{id}/citations/{index}/source",
						"/api/v1/contexts/{id}",
						"/api/v1/drafts/{id}",
						"/api/v1/drafts/{id}/file",
						"/api/v1/drafts/{id}/files",
						"/api/v1/drafts/{id}/history",
						"/api/v1/drafts/{id}/publish",
						"/api/v1/drafts/{id}/reject",
						"/api/v1/drafts/{id}/render-sessions",
						"/api/v1/drafts/{id}/render-sessions/{session_id}",
						"/api/v1/drafts/{id}/render-sessions/{session_id}/renew",
						"/api/v1/drafts/{id}/retry",
						"/api/v1/questions/{id}",
						"/api/v1/questions/{id}/answers",
						"/api/v1/questions/{id}/context",
						"/api/v1/questions/{id}/text",
						"/api/v1/versions/{id}/questions",
					), "unexpected 404 on imports operation %s (%s %s): %s", op.ID, op.Method, concrete, rec.Body.String())
				}
			}

			cockpitEligible := op.Class != "local_only" && op.Path != "/api/v1/session"
			Expect(core.CockpitAllows(op.Method, concrete)).To(Equal(cockpitEligible),
				"CockpitAllows mismatch for %s (%s %s)", op.ID, op.Method, concrete)
			Expect(core.CockpitAllowsRemote(op.Method, concrete)).To(Equal(cockpitEligible && op.Remote),
				"CockpitAllowsRemote mismatch for %s (%s %s)", op.ID, op.Method, concrete)
		}

		// Now dispatch the two DELETE session routes last (revoking another ID first, then current session).
		for _, delTarget := range []string{"/api/v1/sessions/" + paritySessionID, "/api/v1/session"} {
			req := httptest.NewRequest(http.MethodDelete, parityOrigin+delTarget, nil)
			req.Host = parityHost
			req.Header.Set("Origin", parityOrigin)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			product.ServeHTTP(rec, req)
			Expect(rec.Body.String()).NotTo(ContainSubstring("FEATURE_NOT_READY"), delTarget)
			if delTarget == "/api/v1/session" {
				Expect(rec.Code).To(Equal(http.StatusNoContent))
				Expect(core.CockpitAllows(http.MethodDelete, delTarget)).To(BeFalse())
			} else {
				Expect(rec.Code).To(Equal(http.StatusNotFound))
				Expect(rec.Body.String()).To(ContainSubstring(`"code":"NOT_FOUND"`))
				Expect(core.CockpitAllows(http.MethodDelete, delTarget)).To(BeTrue())
				Expect(core.CockpitAllowsRemote(http.MethodDelete, delTarget)).To(BeFalse())
			}
		}

		Expect(apiCount).To(Equal(212))
		Expect(localCount).To(Equal(11))
		Expect(apiCount + localCount).To(Equal(223))
	})

	It("rejects representative unregistered paths and disallowed HTTP methods on both cockpit and authenticated product handler", func() {
		invalid := []struct {
			method string
			path   string
		}{
			{http.MethodGet, "/api/v1/unregistered"},
			{http.MethodGet, "/api/v1/health/live"},
			{http.MethodPost, "/api/v1/nonexistent"},
			{http.MethodPost, "/api/v1/capabilities"},
			{http.MethodHead, "/api/v1/auth/pairings"},
			{http.MethodHead, "/api/v1/session"},
			{http.MethodHead, "/api/v1/sessions"},
			{http.MethodHead, "/api/v1/events"},
			{http.MethodHead, "/api/v1/uploads/" + parityID + "/entries"},
			{http.MethodHead, "/api/v1/versions/" + parityID + "/source-evidence-verifications"},
			{http.MethodHead, "/api/v1/versions/" + parityID + "/source-evidence/ev-sample/verifications"},
			{http.MethodDelete, "/api/v1/configuration"},
			{http.MethodPatch, "/api/v1/projects"},
		}
		for _, tc := range invalid {
			// 1. Cockpit socket ceiling rejects with 403 FORBIDDEN.
			cReq := httptest.NewRequest(tc.method, "http://localhost"+tc.path, nil)
			cRec := httptest.NewRecorder()
			cockpit.ServeHTTP(cRec, cReq)
			Expect(cRec.Code).To(Equal(http.StatusForbidden), "cockpit must refuse %s %s", tc.method, tc.path)
			if tc.method != http.MethodHead {
				Expect(cRec.Body.String()).To(ContainSubstring(`"code":"FORBIDDEN"`), "cockpit error code for %s %s", tc.method, tc.path)
			}
			Expect(core.CockpitAllows(tc.method, tc.path)).To(BeFalse(), "CockpitAllows must reject %s %s", tc.method, tc.path)

			// 2. Authenticated product handler itself rejects with 404/405 (never FEATURE_NOT_READY or 2xx).
			pReq := httptest.NewRequest(tc.method, parityOrigin+tc.path, nil)
			pReq.Host = parityHost
			pReq.Header.Set("Origin", parityOrigin)
			pReq.Header.Set("Authorization", "Bearer "+token)
			pRec := httptest.NewRecorder()
			product.ServeHTTP(pRec, pReq)
			Expect(pRec.Code).To(SatisfyAny(Equal(http.StatusNotFound), Equal(http.StatusMethodNotAllowed)),
				"product handler must reject %s %s (got %d body=%s)", tc.method, tc.path, pRec.Code, pRec.Body.String())
			Expect(pRec.Body.String()).NotTo(ContainSubstring("FEATURE_NOT_READY"), "%s %s", tc.method, tc.path)
		}
	})
})
