package v1

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/render"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

func cockpitHandlers(t GinkgoTInterface, f *fixture, lazy *render.Lazy) (http.Handler, http.Handler) {
	GinkgoHelper()
	origin := f.server.URL
	host := strings.TrimPrefix(origin, "http://")
	product, err := httpauth.New(f.auth, httpauth.Policy{
		Hosts:   []string{host},
		Origins: []string{origin},
	}, routes{New(f.query, lazy, nil), memImportsHandler(f.imports)})
	Expect(err).NotTo(HaveOccurred())
	cockpit, err := httpauth.NewCockpit(f.auth, product, "inst-v1-cockpit-gaps", "0.1.0", nil)
	Expect(err).NotTo(HaveOccurred())
	return product, cockpit
}

func doCockpit(h http.Handler, method, path string, body io.Reader, headers http.Header) (int, []byte) {
	req := httptest.NewRequest(method, "http://localhost"+path, body)
	req.Host = "localhost"
	for k, vals := range headers {
		for _, v := range vals {
			req.Header.Add(k, v)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func doTCP(h http.Handler, f *fixture, method, path string, body io.Reader, headers http.Header) (int, []byte) {
	req := httptest.NewRequest(method, f.server.URL+path, body)
	req.Host = strings.TrimPrefix(f.server.URL, "http://")
	req.Header.Set("Origin", f.server.URL)
	req.Header.Set("Authorization", "Bearer "+f.token)
	for k, vals := range headers {
		for _, v := range vals {
			req.Header.Add(k, v)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func decodeError(body []byte) (string, string) {
	var env struct {
		Error struct {
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	Expect(json.Unmarshal(body, &env)).To(Succeed(), string(body))
	reason, _ := env.Error.Details["reason"].(string)
	return env.Error.Code, reason
}

func configureShellLazy(t GinkgoTInterface, f *fixture, subDir string) (string, string, *render.Lazy) {
	GinkgoHelper()
	const poolPort = 39311
	const shellPort = 39312
	shellOrigin := fmt.Sprintf("http://127.0.0.1:%d", shellPort)

	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var value map[string]any
		if err = json.Unmarshal(cfg.Value, &value); err != nil {
			return err
		}
		value["network"].(map[string]any)["renderer_pool"] = map[string]any{"base_port": poolPort, "count": 1}
		value["shell_origins"] = []any{
			map[string]any{"origin": shellOrigin, "scope": "local", "reader_route_template": "/documents/{document_id}/versions/{version_id}"},
		}
		cfg.Value, err = json.Marshal(value)
		if err != nil {
			return err
		}
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	appState := filepath.Join(f.dir, subDir)
	Expect(f.originsFS.fs.MkdirAll(appState, 0700)).To(Succeed())
	ledger := filepath.Join(appState, "origin-state", "ledger.json")
	lazy := render.NewLazy(func() (*render.Service, error) {
		return render.New(f.store, f.auth, f.store, render.Options{
			Ledger: origins.NewManagerWithFS(appState, origins.Faults{}, f.originsFS),
			Listen: func(network, address string) (net.Listener, error) {
				return memnet.NewPipeListenerWithAddr(network, address), nil
			},
			ManagementOrigin: func() string { return f.server.URL },
			NewServer:        func(origin string, binding render.Binding) render.Server { return noopRenderServer{} },
		})
	})
	DeferCleanup(func() { _ = lazy.Shutdown() })
	return shellOrigin, ledger, lazy
}

var _ = It("T-016-03 POST /api/v1/render-delivery/principal-end rejects TCP bearer with 403 and invalid or duplicate Aquarium-Principal-Ref with 400", Label("integration"), func() {
	t := GinkgoT()
	f := newFixture(t)
	u := f.create()
	f.put(u, "first.html", "file", []byte("<h1>principal end</h1>"))
	v := f.publish(u, nil)

	shellOrigin, _, lazy := configureShellLazy(t, f, "app-state-principal-end")
	tcpH, cockpitH := cockpitHandlers(t, f, lazy)

	const route = "/api/v1/render-delivery/principal-end"
	const validRef = "gul:fixturePrincipal0001"
	openHeaders := func(opKey string) http.Header {
		return http.Header{
			"Idempotency-Key":        {opKey},
			"Aquarium-Origin":        {"local"},
			"Aquarium-Principal-Ref": {validRef},
			"Aquarium-Shell-Origin":  {shellOrigin},
		}
	}

	// Open a live render session for validRef so h.Render becomes active before EndPrincipal.
	openStatus, openBody := doCockpit(cockpitH, http.MethodPost, "/api/v1/versions/"+v.ID+"/render-sessions", strings.NewReader("{}"), openHeaders(id(t)))
	Expect(openStatus).To(Equal(http.StatusCreated), string(openBody))

	// Loopback TCP bearer is refused with 403 FORBIDDEN even with a valid principal ref header.
	status, body := doTCP(tcpH, f, http.MethodPost, route, nil, http.Header{"Aquarium-Principal-Ref": {validRef}})
	Expect(status).To(Equal(http.StatusForbidden))
	code, _ := decodeError(body)
	Expect(code).To(Equal("FORBIDDEN"))

	// Missing, invalid, and duplicate Aquarium-Principal-Ref headers over Cockpit return 400 INVALID_REQUEST.
	for _, hdrs := range []http.Header{
		{},
		{"Aquarium-Principal-Ref": {"invalid"}},
		{"Aquarium-Principal-Ref": {validRef, validRef}},
	} {
		status, body = doCockpit(cockpitH, http.MethodPost, route, nil, hdrs)
		Expect(status).To(Equal(http.StatusBadRequest))
		code, _ = decodeError(body)
		Expect(code).To(Equal("INVALID_REQUEST"))
	}

	// Valid Cockpit calls execute h.Render.EndPrincipal, return idempotent 204, and fence subsequent session opens.
	for range 2 {
		status, body = doCockpit(cockpitH, http.MethodPost, route, nil, http.Header{"Aquarium-Principal-Ref": {validRef}})
		Expect(status).To(Equal(http.StatusNoContent))
		Expect(body).To(BeEmpty())
	}
	fencedStatus, fencedBody := doCockpit(cockpitH, http.MethodPost, "/api/v1/versions/"+v.ID+"/render-sessions", strings.NewReader("{}"), openHeaders(id(t)))
	Expect(fencedStatus).To(Equal(http.StatusForbidden), string(fencedBody))
	fencedCode, fencedReason := decodeError(fencedBody)
	Expect(fencedCode).To(Equal("FORBIDDEN"))
	Expect(fencedReason).To(Equal(render.ReasonPrincipalEnded))
})

var _ = It("T-016-03 cross-transport bidirectional socket-first and TCP-first same-key context writes replay 201 and reject mutation with 409 OPERATION_CONFLICT", Label("integration"), func() {
	t := GinkgoT()
	f := newFixture(t)
	u := f.create()
	f.put(u, "first.html", "file", []byte("<h1>first</h1>"))
	f.put(u, "second.html", "file", []byte("<h1>second</h1>"))
	v := f.publish(u, nil)
	tcpH, cockpitH := cockpitHandlers(t, f, nil)

	contextRoute := "/api/v1/contexts?" + url.Values{
		"version_id": {v.ID},
		"page_path":  {"first.html"},
		"input":      {"direct"},
	}.Encode()
	changedRoute := strings.Replace(contextRoute, "first.html", "second.html", 1)
	content := []byte("exact same context bytes")

	for _, firstSocket := range []bool{true, false} {
		key := id(t)
		hdrs := http.Header{
			"Idempotency-Key": {key},
			"Content-Type":    {"text/plain"},
		}
		callSocket := func(route string) (int, map[string]any) {
			st, raw := doCockpit(cockpitH, http.MethodPost, route, bytes.NewReader(content), hdrs)
			var env map[string]any
			Expect(json.Unmarshal(raw, &env)).To(Succeed(), string(raw))
			return st, env
		}
		callTCP := func(route string) (int, map[string]any) {
			st, raw := doTCP(tcpH, f, http.MethodPost, route, bytes.NewReader(content), hdrs)
			var env map[string]any
			Expect(json.Unmarshal(raw, &env)).To(Succeed(), string(raw))
			return st, env
		}

		var leftStatus, rightStatus int
		var leftEnv, rightEnv map[string]any
		if firstSocket {
			leftStatus, leftEnv = callSocket(contextRoute)
			rightStatus, rightEnv = callTCP(contextRoute)
		} else {
			rightStatus, rightEnv = callTCP(contextRoute)
			leftStatus, leftEnv = callSocket(contextRoute)
		}
		Expect(leftStatus).To(Equal(http.StatusCreated))
		Expect(rightStatus).To(Equal(http.StatusCreated))
		Expect(leftEnv["data"]).To(Equal(rightEnv["data"]))

		opStatus, opBody := doCockpit(cockpitH, http.MethodGet, "/api/v1/operations/"+key, nil, nil)
		Expect(opStatus).To(Equal(http.StatusOK))
		var opEnv struct {
			Data struct {
				OriginalStatus int `json:"original_status"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(opBody, &opEnv)).To(Succeed())
		Expect(opEnv.Data.OriginalStatus).To(Equal(http.StatusCreated))

		conflictStatus, conflictEnv := callSocket(changedRoute)
		Expect(conflictStatus).To(Equal(http.StatusConflict))
		Expect(conflictEnv["error"].(map[string]any)["code"]).To(Equal("OPERATION_CONFLICT"))
	}
})

var _ = It("T-016-03 rejects raw Aquarium-Shell-Origin /evil suffix, comma-joined, duplicate header, and scope or registry mismatches without ledger or receipt side effects", Label("integration"), func() {
	t := GinkgoT()
	f := newFixture(t)
	u := f.create()
	f.put(u, "first.html", "file", []byte("<h1>shell origin</h1>"))
	v := f.publish(u, nil)

	shellOrigin, ledger, lazy := configureShellLazy(t, f, "app-state-shell-origin")
	_, cockpitH := cockpitHandlers(t, f, lazy)

	route := "/api/v1/versions/" + v.ID + "/render-sessions"
	key := id(t)
	baseHeaders := func() http.Header {
		return http.Header{
			"Idempotency-Key":        {key},
			"Aquarium-Origin":        {"local"},
			"Aquarium-Principal-Ref": {"gul:fixtureShellOrigin01"},
			"Aquarium-Shell-Origin":  {shellOrigin},
		}
	}

	type testCase struct {
		name   string
		hdrs   http.Header
		status int
		code   string
		reason string
	}
	cases := []testCase{
		{
			name:   "missing_headers",
			hdrs:   http.Header{"Idempotency-Key": {key}},
			status: http.StatusBadRequest,
			code:   "INVALID_REQUEST",
		},
		{
			name: "evil_path_suffix",
			hdrs: func() http.Header {
				h := baseHeaders()
				h.Set("Aquarium-Shell-Origin", shellOrigin+"/evil")
				return h
			}(),
			status: http.StatusBadRequest,
			code:   "INVALID_REQUEST",
		},
		{
			name: "comma_joined_origin",
			hdrs: func() http.Header {
				h := baseHeaders()
				h.Set("Aquarium-Shell-Origin", shellOrigin+", "+shellOrigin)
				return h
			}(),
			status: http.StatusBadRequest,
			code:   "INVALID_REQUEST",
		},
		{
			name: "duplicate_header_values",
			hdrs: func() http.Header {
				h := baseHeaders()
				h.Add("Aquarium-Shell-Origin", shellOrigin)
				return h
			}(),
			status: http.StatusBadRequest,
			code:   "INVALID_REQUEST",
		},
		{
			name: "unregistered_origin",
			hdrs: func() http.Header {
				h := baseHeaders()
				h.Set("Aquarium-Shell-Origin", "http://127.0.0.1:17300")
				return h
			}(),
			status: http.StatusForbidden,
			code:   "FORBIDDEN",
			reason: "shell_origin_unregistered",
		},
		{
			name: "scope_mismatch",
			hdrs: func() http.Header {
				h := baseHeaders()
				h.Set("Aquarium-Origin", "remote")
				return h
			}(),
			status: http.StatusForbidden,
			code:   "FORBIDDEN",
			reason: "shell_origin_scope_mismatch",
		},
		{
			name: "mixed_cockpit_companion_origin",
			hdrs: func() http.Header {
				h := baseHeaders()
				h.Set("Haeryong-Companion-Origin", "http://127.0.0.1:9271")
				return h
			}(),
			status: http.StatusForbidden,
			code:   "FORBIDDEN",
		},
	}

	for _, tc := range cases {
		By(tc.name)
		status, body := doCockpit(cockpitH, http.MethodPost, route, strings.NewReader("{}"), tc.hdrs)
		Expect(status).To(Equal(tc.status), "%s: %s", tc.name, string(body))
		code, reason := decodeError(body)
		Expect(code).To(Equal(tc.code), tc.name)
		if tc.reason != "" {
			Expect(reason).To(Equal(tc.reason), tc.name)
		}
		_, statErr := f.originsFS.fs.Stat(ledger)
		Expect(errors.Is(statErr, fs.ErrNotExist)).To(BeTrue(), "%s must not create origin ledger", tc.name)
		opStatus, _ := doCockpit(cockpitH, http.MethodGet, "/api/v1/operations/"+key, nil, nil)
		Expect(opStatus).To(Equal(http.StatusNotFound), "%s must not record an operation receipt", tc.name)
	}
})

var _ = It("T-016-07 GuardReceipt isolates external render session receipts by principal and returns 409 render_session_closed after EndPrincipal", Label("integration"), func() {
	t := GinkgoT()
	f := newFixture(t)
	u := f.create()
	f.put(u, "first.html", "file", []byte("<h1>guard receipt</h1>"))
	v := f.publish(u, nil)

	shellOrigin, _, lazy := configureShellLazy(t, f, "app-state-guard-receipt")
	f.auth.GuardRenderReceipt = lazy.GuardReceipt
	_, cockpitH := cockpitHandlers(t, f, lazy)

	const principalA = "gul:fixturePrincipalA001"
	const principalB = "gul:fixturePrincipalB002"
	route := "/api/v1/versions/" + v.ID + "/render-sessions"
	key := id(t)
	headersFor := func(ref string) http.Header {
		return http.Header{
			"Idempotency-Key":        {key},
			"Aquarium-Origin":        {"local"},
			"Aquarium-Principal-Ref": {ref},
			"Aquarium-Shell-Origin":  {shellOrigin},
		}
	}

	// Open external render session as principal A.
	openStatus, openBody := doCockpit(cockpitH, http.MethodPost, route, strings.NewReader("{}"), headersFor(principalA))
	Expect(openStatus).To(Equal(http.StatusCreated), string(openBody))
	opened := decoded[map[string]any](t, openBody)
	sessionID := opened["session_id"].(string)
	Expect(sessionID).NotTo(BeEmpty())
	Expect(opened["delivery"]).To(Equal(render.DeliverySinglePortOpaqueSandbox))
	Expect(opened["content_base_url"]).To(HavePrefix("/r/"))

	// F1: durable operation receipt and same-key replay contain non-secret metadata only (no raw capability token).
	expectedNonSecret := map[string]any{}
	for k, val := range opened {
		if k == "content_base_url" || k == "entry_url" {
			continue
		}
		expectedNonSecret[k] = val
	}
	opStatus, opBody := doCockpit(cockpitH, http.MethodGet, "/api/v1/operations/"+key, nil, headersFor(principalA))
	Expect(opStatus).To(Equal(http.StatusOK), string(opBody))
	opData := decoded[map[string]any](t, opBody)
	Expect(opData["result_metadata"]).To(Equal(expectedNonSecret))
	Expect(string(opBody)).NotTo(ContainSubstring(opened["content_base_url"].(string)))

	replayStatus, replayBody := doCockpit(cockpitH, http.MethodPost, route, strings.NewReader("{}"), headersFor(principalA))
	Expect(replayStatus).To(Equal(http.StatusCreated), string(replayBody))
	Expect(decoded[map[string]any](t, replayBody)).To(Equal(expectedNonSecret))

	// M1: Different principal B cannot renew principal A's live render session (404).
	renewRoute := route + "/" + sessionID + "/renew"
	bRenewStatus, bRenewBody := doCockpit(cockpitH, http.MethodPost, renewRoute, strings.NewReader("{}"), headersFor(principalB))
	Expect(bRenewStatus).To(Equal(http.StatusNotFound), string(bRenewBody))

	// T-015-03: Mixed Cockpit renew carrying Haeryong-Companion-Origin is unconditionally refused with 403.
	mixedRenewHdrs := headersFor(principalA)
	mixedRenewHdrs.Set("Haeryong-Companion-Origin", "http://127.0.0.1:9271")
	mixedRenewStatus, mixedRenewBody := doCockpit(cockpitH, http.MethodPost, renewRoute, strings.NewReader("{}"), mixedRenewHdrs)
	Expect(mixedRenewStatus).To(Equal(http.StatusForbidden), string(mixedRenewBody))
	mixedCode, _ := decodeError(mixedRenewBody)
	Expect(mixedCode).To(Equal("FORBIDDEN"))

	// Different principal B reading receipt is refused with 403 FORBIDDEN, and
	// replaying the same key with principal B's fingerprint returns 409 OPERATION_CONFLICT.
	bOpStatus, bOpBody := doCockpit(cockpitH, http.MethodGet, "/api/v1/operations/"+key, nil, headersFor(principalB))
	Expect(bOpStatus).To(Equal(http.StatusForbidden), string(bOpBody))
	bCode, _ := decodeError(bOpBody)
	Expect(bCode).To(Equal("FORBIDDEN"))

	bReplayStatus, bReplayBody := doCockpit(cockpitH, http.MethodPost, route, strings.NewReader("{}"), headersFor(principalB))
	Expect(bReplayStatus).To(Equal(http.StatusConflict), string(bReplayBody))
	bReplayCode, _ := decodeError(bReplayBody)
	Expect(bReplayCode).To(Equal("OPERATION_CONFLICT"))

	// After EndPrincipal(principalA), reading receipt returns 409 render_session_closed,
	// renewing returns 409 render_session_closed (M1), and replaying Open returns 403 render_principal_ended (L5).
	endStatus, _ := doCockpit(cockpitH, http.MethodPost, "/api/v1/render-delivery/principal-end", nil, http.Header{"Aquarium-Principal-Ref": {principalA}})
	Expect(endStatus).To(Equal(http.StatusNoContent))

	closedStatus, closedBody := doCockpit(cockpitH, http.MethodGet, "/api/v1/operations/"+key, nil, headersFor(principalA))
	Expect(closedStatus).To(Equal(http.StatusConflict), string(closedBody))
	closedCode, closedReason := decodeError(closedBody)
	Expect(closedCode).To(Equal("INVALID_TRANSITION"))
	Expect(closedReason).To(Equal("render_session_closed"))

	aRenewStatus, aRenewBody := doCockpit(cockpitH, http.MethodPost, renewRoute, strings.NewReader("{}"), headersFor(principalA))
	Expect(aRenewStatus).To(Equal(http.StatusConflict), string(aRenewBody))
	aRenewCode, aRenewReason := decodeError(aRenewBody)
	Expect(aRenewCode).To(Equal("INVALID_TRANSITION"))
	Expect(aRenewReason).To(Equal("render_session_closed"))

	postEndReplayStatus, postEndReplayBody := doCockpit(cockpitH, http.MethodPost, route, strings.NewReader("{}"), headersFor(principalA))
	Expect(postEndReplayStatus).To(Equal(http.StatusForbidden), string(postEndReplayBody))
	postEndCode, postEndReason := decodeError(postEndReplayBody)
	Expect(postEndCode).To(Equal("FORBIDDEN"))
	Expect(postEndReason).To(Equal("render_principal_ended"))
})
