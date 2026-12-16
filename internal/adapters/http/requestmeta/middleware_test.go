package requestmeta_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/http/requestmeta"
	appstorage "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("Outermost request_id and scrubbed HTTP rejection logs", Label("unit"), func() {
	It("correlates outermost request_id 1:1 across earliest 4xx/5xx rejections and redacts all secrets", func() {
		var buf bytes.Buffer

		inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id, ok := requestmeta.ExistingID(r)
			Expect(ok).To(BeTrue())
			Expect(id).NotTo(BeEmpty())

			switch {
			case r.URL.Path == "/api/v1/ok":
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"data":{"ok":true}}`))
			case r.URL.Path == "/api/v1/sessions/11111111-1111-4111-8111-111111111111":
				requestmeta.SetIngress(r, "remote")
				requestmeta.SetReason(r, "origin_rejected")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":{"code":"ORIGIN_REJECTED","message":"bearer-secret-leak-guard forbidden","retryable":false,"details":{}},"request_id":"` + id + `"}`))
			case strings.HasPrefix(r.URL.Path, "/r/"):
				requestmeta.SetIngress(r, "local")
				requestmeta.SetReason(r, "capability_expired")
				w.WriteHeader(http.StatusGone)
			case strings.HasPrefix(r.URL.Path, "/rd/"):
				requestmeta.SetIngress(r, "remote")
				requestmeta.SetReason(r, "delivery_denied")
				w.WriteHeader(http.StatusForbidden)
			case r.URL.Path == "/api/v1/status":
				requestmeta.SetIngress(r, "cockpit")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":{"code":"SERVICE_RECOVERING","message":"starting up","retryable":true,"details":{}},"request_id":"` + id + `"}`))
			default:
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"code":"AUTH_REQUIRED","message":"auth required","retryable":false,"details":{}},"request_id":"` + id + `"}`))
			}
		})

		mw := requestmeta.Middleware(requestmeta.MiddlewareOptions{Log: &buf}, inner)

		// 1. 200 OK emits no rejection log and still sets Haeryong-Request-Id.
		reqOK := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9270/api/v1/ok", nil)
		recOK := httptest.NewRecorder()
		mw.ServeHTTP(recOK, reqOK)
		Expect(recOK.Code).To(Equal(http.StatusOK))
		Expect(recOK.Header().Get("Haeryong-Request-Id")).NotTo(BeEmpty())
		Expect(buf.Len()).To(BeZero())

		// 2. 403 remote origin rejection with sensitive headers/query/cookies.
		secretBearer := "topsecret-bearer-token-99999"
		secretCookie := "haeryong_session=super-secret-cookie-88888"
		secretHost := "evil.tailnet.example.internal:9270"
		req403 := httptest.NewRequest(http.MethodDelete, "http://"+secretHost+"/api/v1/sessions/11111111-1111-4111-8111-111111111111?pairing_code=PAIR-77777&token=rawquerysecret", nil)
		req403.Host = secretHost
		req403.Header.Set("Authorization", "Bearer "+secretBearer)
		req403.Header.Set("Cookie", secretCookie)
		rec403 := httptest.NewRecorder()
		mw.ServeHTTP(rec403, req403)
		Expect(rec403.Code).To(Equal(http.StatusForbidden))
		headerID := rec403.Header().Get("Haeryong-Request-Id")
		Expect(headerID).NotTo(BeEmpty())
		var body403 struct {
			RequestID string `json:"request_id"`
		}
		Expect(json.Unmarshal(rec403.Body.Bytes(), &body403)).To(Succeed())
		Expect(body403.RequestID).To(Equal(headerID))

		// 3. /r/<capability-secret>/... 410 Gone
		capSecret := "capsecret-version-token-1234567890"
		reqR := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9270/r/"+capSecret+"/private/page.html?q=secretquery", nil)
		recR := httptest.NewRecorder()
		mw.ServeHTTP(recR, reqR)
		Expect(recR.Code).To(Equal(http.StatusGone))

		// 4. /rd/<draft-capability-secret>/... 403 Forbidden
		draftSecret := "capsecret-draft-token-0987654321"
		reqRD := httptest.NewRequest(http.MethodGet, "http://node.private.ts.net:9270/rd/"+draftSecret+"/draft.html", nil)
		recRD := httptest.NewRecorder()
		mw.ServeHTTP(recRD, reqRD)
		Expect(recRD.Code).To(Equal(http.StatusForbidden))

		// 5. Cockpit 503
		reqCockpit := httptest.NewRequest(http.MethodGet, "http://cockpit/api/v1/status", nil)
		recCockpit := httptest.NewRecorder()
		mw.ServeHTTP(recCockpit, reqCockpit)
		Expect(recCockpit.Code).To(Equal(http.StatusServiceUnavailable))

		rawLogs := buf.String()
		for _, forbidden := range []string{
			secretBearer,
			secretCookie,
			"PAIR-77777",
			"rawquerysecret",
			secretHost,
			"11111111-1111-4111-8111-111111111111",
			"bearer-secret-leak-guard",
			capSecret,
			"private/page.html",
			"secretquery",
			draftSecret,
			"draft.html",
		} {
			Expect(rawLogs).NotTo(ContainSubstring(forbidden), "sensitive value leaked to rejection log: "+forbidden)
		}

		lines := strings.Split(strings.TrimSpace(rawLogs), "\n")
		Expect(lines).To(HaveLen(4))

		var entries []requestmeta.RejectionLog
		for _, line := range lines {
			var entry requestmeta.RejectionLog
			Expect(json.Unmarshal([]byte(line), &entry)).To(Succeed())
			Expect(entry.Timestamp).NotTo(BeEmpty())
			Expect(entry.RequestID).NotTo(BeEmpty())
			entries = append(entries, entry)
		}

		Expect(entries[0].Status).To(Equal(403))
		Expect(entries[0].ErrorCode).To(Equal("ORIGIN_REJECTED"))
		Expect(entries[0].ReasonCode).To(Equal("origin_rejected"))
		Expect(entries[0].RequestID).To(Equal(headerID))
		Expect(entries[0].Method).To(Equal("DELETE"))
		Expect(entries[0].RoutePattern).To(Equal("/api/v1/sessions/{id}"))
		Expect(entries[0].Ingress).To(Equal("remote"))

		Expect(entries[1].Status).To(Equal(410))
		Expect(entries[1].RoutePattern).To(Equal("/r/{session_token}/{path}"))
		Expect(entries[1].ReasonCode).To(Equal("capability_expired"))
		Expect(entries[1].Ingress).To(Equal("local"))
		Expect(entries[1].RequestID).To(Equal(recR.Header().Get("Haeryong-Request-Id")))

		Expect(entries[2].Status).To(Equal(403))
		Expect(entries[2].RoutePattern).To(Equal("/rd/{session_token}/{path}"))
		Expect(entries[2].ReasonCode).To(Equal("delivery_denied"))
		Expect(entries[2].Ingress).To(Equal("remote"))

		Expect(entries[3].Status).To(Equal(503))
		Expect(entries[3].ErrorCode).To(Equal("SERVICE_RECOVERING"))
		Expect(entries[3].RoutePattern).To(Equal("/api/v1/status"))
		Expect(entries[3].Ingress).To(Equal("cockpit"))
		Expect(entries[3].RequestID).To(Equal(recCockpit.Header().Get("Haeryong-Request-Id")))
	})

	It("F5 emits exactly ONE RejectionLog when middlewares are nested (cockpit -> product)", func() {
		var buf bytes.Buffer
		shared := requestmeta.NewSyncLogWriter(&buf)

		leaf := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id, _ := requestmeta.ExistingID(r)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"NOT_FOUND","message":"missing","retryable":false,"details":{}},"request_id":"` + id + `"}`))
		})
		innerProduct := requestmeta.Middleware(requestmeta.MiddlewareOptions{Log: shared}, leaf)
		outerCockpit := requestmeta.Middleware(requestmeta.MiddlewareOptions{
			Log:     shared,
			Ingress: func(*http.Request) string { return "cockpit" },
		}, innerProduct)

		req := httptest.NewRequest(http.MethodGet, "http://cockpit/api/v1/documents/11111111-1111-4111-8111-111111111111", nil)
		rec := httptest.NewRecorder()
		outerCockpit.ServeHTTP(rec, req)

		Expect(rec.Code).To(Equal(http.StatusNotFound))
		lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
		Expect(lines).To(HaveLen(1), "nested middleware must emit exactly ONE RejectionLog line")
		var entry requestmeta.RejectionLog
		Expect(json.Unmarshal([]byte(lines[0]), &entry)).To(Succeed())
		Expect(entry.Ingress).To(Equal("cockpit"))
		Expect(entry.RequestID).To(Equal(rec.Header().Get("Haeryong-Request-Id")))
		Expect(entry.RoutePattern).To(Equal("/api/v1/documents/{id}"))
	})

	It("F6 records replayed_request_id ONLY on explicit F8 stored-error replay, never on mismatched fresh errors", func() {
		var captured []requestmeta.RejectionLog
		storedReqID := "00000000-0000-4000-8000-00000000f8f8"
		storedBody := `{"error":{"code":"CONFLICT","message":"stored replay conflict","retryable":false,"details":{}},"request_id":"` + storedReqID + `"}`

		// 1. Explicit F8 replay via MarkReplayed -> logs both live request_id and replayed_request_id.
		replayedHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestmeta.MarkReplayed(r, storedReqID)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(storedBody))
		})
		mw1 := requestmeta.Middleware(requestmeta.MiddlewareOptions{
			OnLog: func(entry requestmeta.RejectionLog) { captured = append(captured, entry) },
		}, replayedHandler)
		rec1 := httptest.NewRecorder()
		mw1.ServeHTTP(rec1, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9270/api/v1/configuration/plans", nil))
		Expect(rec1.Code).To(Equal(http.StatusConflict))
		liveID1 := rec1.Header().Get("Haeryong-Request-Id")
		Expect(liveID1).NotTo(BeEmpty())
		Expect(liveID1).NotTo(Equal(storedReqID))
		Expect(rec1.Body.String()).To(Equal(storedBody))
		Expect(captured).To(HaveLen(1))
		Expect(captured[0].RequestID).To(Equal(liveID1))
		Expect(captured[0].ReplayedRequestID).To(Equal(storedReqID))

		// 2. Real recovery UUID[:16] prefix (e.g. 12345678-9abc-4d) replayed via storage.NotifyReplayed MUST be preserved.
		captured = nil
		recoveryStamp := "12345678-9abc-4d"
		recoveryBody := []byte(`{"error":{"code":"SERVICE_RECOVERING","message":"source check failed: interrupted_before_commit","retryable":false,"details":{"reason":"interrupted_before_commit"}},"request_id":"` + recoveryStamp + `"}`)
		recoveryReplay := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			resp := domain.Response{Status: http.StatusServiceUnavailable, Body: recoveryBody}
			appstorage.NotifyReplayed(r.Context(), resp)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(resp.Status)
			_, _ = w.Write(resp.Body)
		})
		mwRec := requestmeta.Middleware(requestmeta.MiddlewareOptions{
			OnLog: func(entry requestmeta.RejectionLog) { captured = append(captured, entry) },
		}, recoveryReplay)
		recRec := httptest.NewRecorder()
		mwRec.ServeHTTP(recRec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9270/api/v1/versions/11111111-1111-4111-8111-111111111111/source-observations", nil))
		Expect(recRec.Code).To(Equal(http.StatusServiceUnavailable))
		Expect(recRec.Body.Bytes()).To(Equal(recoveryBody))
		Expect(captured).To(HaveLen(1))
		Expect(captured[0].RequestID).To(Equal(recRec.Header().Get("Haeryong-Request-Id")))
		Expect(captured[0].ReplayedRequestID).To(Equal(recoveryStamp))

		// 3. Non-replayed handler writing an unexpected body request_id MUST NOT set replayed_request_id.
		captured = nil
		freshMismatch := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":"INVALID_REQUEST","message":"bad","retryable":false,"details":{}},"request_id":"00000000-0000-4000-8000-000000009999"}`))
		})
		mw2 := requestmeta.Middleware(requestmeta.MiddlewareOptions{
			OnLog: func(entry requestmeta.RejectionLog) { captured = append(captured, entry) },
		}, freshMismatch)
		rec2 := httptest.NewRecorder()
		mw2.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9270/api/v1/configuration/plans", nil))
		Expect(captured).To(HaveLen(1))
		Expect(captured[0].ReplayedRequestID).To(BeEmpty())
	})

	It("F8 enforces closed allowlists for error_code, reason_code, and canonical server replayed_request_id", func() {
		var buf bytes.Buffer
		adversarial := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestmeta.SetReason(r, "secret_pairing_847291")
			requestmeta.MarkReplayed(r, "847291")
			requestmeta.MarkReplayed(r, "req---------")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":"SECRET_CODE_847291","message":"sensitive","retryable":false,"details":{"reason":"token_leak_999"}},"request_id":"req---------"}`))
		})
		mw := requestmeta.Middleware(requestmeta.MiddlewareOptions{Log: &buf}, adversarial)
		rec := httptest.NewRecorder()
		mw.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9270/api/v1/configuration/plans", nil))
		Expect(rec.Code).To(Equal(http.StatusBadRequest))

		raw := buf.String()
		for _, forbidden := range []string{"847291", "SECRET_CODE", "token_leak_999", "req---------"} {
			Expect(raw).NotTo(ContainSubstring(forbidden))
		}
		var entry requestmeta.RejectionLog
		Expect(json.Unmarshal([]byte(strings.TrimSpace(raw)), &entry)).To(Succeed())
		Expect(entry.ErrorCode).To(Equal("UNCLASSIFIED_ERROR"))
		Expect(entry.ReasonCode).To(Equal("unspecified"))
		Expect(entry.ReplayedRequestID).To(BeEmpty())
	})

	It("preserves canonical renderer reason codes (render_session_not_found, render_session_closed, owner_check_retryable) in RejectionLog", func() {
		cases := []struct {
			status int
			code   string
			reason string
		}{
			{http.StatusNotFound, "NOT_FOUND", "render_session_not_found"},
			{http.StatusConflict, "INVALID_TRANSITION", "render_session_closed"},
			{http.StatusServiceUnavailable, "SERVICE_RECOVERING", "owner_check_retryable"},
			{http.StatusForbidden, "FORBIDDEN", "shell_origin_unregistered"},
			{http.StatusForbidden, "FORBIDDEN", "shell_origin_scope_mismatch"},
			{http.StatusForbidden, "FORBIDDEN", "render_principal_ended"},
			{http.StatusForbidden, "FORBIDDEN", "handoff_origin_denied"},
			{http.StatusConflict, "CONFLICT", "external_cookie_slot_occupied"},
		}
		for _, tc := range cases {
			var captured []requestmeta.RejectionLog
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				reqID, _ := requestmeta.ExistingID(r)
				_, _ = w.Write([]byte(`{"error":{"code":"` + tc.code + `","message":"renderer","retryable":false,"details":{"reason":"` + tc.reason + `"}},"request_id":"` + reqID + `"}`))
			})
			mw := requestmeta.Middleware(requestmeta.MiddlewareOptions{
				OnLog: func(entry requestmeta.RejectionLog) { captured = append(captured, entry) },
			}, h)
			rec := httptest.NewRecorder()
			mw.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9270/api/v1/versions/11111111-1111-4111-8111-111111111111/render-sessions/22222222-2222-4222-8222-222222222222/renew", nil))
			Expect(rec.Code).To(Equal(tc.status))
			Expect(captured).To(HaveLen(1))
			Expect(captured[0].ReasonCode).To(Equal(tc.reason))
		}
	})
})
