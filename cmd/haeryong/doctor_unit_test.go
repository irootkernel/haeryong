package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	httpv1 "haeryong.local/haeryong/internal/adapters/http/v1"
	appauth "haeryong.local/haeryong/internal/application/auth"
	config "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/render"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
)

var _ = It("TestProductHandlerLoopbackSeparationAndLocalDoctorGuidance", Label("unit"), func() {
	base, err := config.Decode(bytes.NewReader(app.DefaultConfiguration()), "json")
	Expect(err).NotTo(HaveOccurred())

	// Valid loopback management handler with non-colliding renderer_mappings succeeds.
	candidate, err := config.Decode(bytes.NewReader(config.Canonical(base)), "json")
	Expect(err).NotTo(HaveOccurred())
	candidate["network"].(map[string]any)["renderer_mappings"] = []any{
		map[string]any{"version_id": "00000000-0000-0000-0000-000000000001", "origin": "https://node.tailnet.ts.net:9291", "upstream": "http://127.0.0.1:9291", "reassignable": false},
	}
	_, err = productHandler(appauth.New(nil), "http://127.0.0.1:9270", config.Canonical(candidate))
	Expect(err).NotTo(HaveOccurred())

	// Collision between local listener and renderer mapping upstream fails construction.
	colliding, err := config.Decode(bytes.NewReader(config.Canonical(base)), "json")
	Expect(err).NotTo(HaveOccurred())
	colliding["network"].(map[string]any)["renderer_mappings"] = []any{
		map[string]any{"version_id": "00000000-0000-0000-0000-000000000001", "origin": "https://node.tailnet.ts.net:9291", "upstream": "http://127.0.0.1:9270", "reassignable": false},
	}
	_, err = productHandler(appauth.New(nil), "http://127.0.0.1:9270", config.Canonical(colliding))
	Expect(err).To(HaveOccurred())

	// Local no-credential doctor failure returns exit code 3; endpointChecks includes local recovery instruction.
	w := newMemWorld()
	root := w.MemDir()
	opt, err := parse([]string{"doctor", "--profile", "missing-cred", "--client-dir", root, "--json"})
	Expect(err).NotTo(HaveOccurred())
	_, _, err = selectedClient(w.Context(), opt)
	Expect(err).To(HaveOccurred())
	code, _, formatted := classifyCommandFailure(opt, err)
	Expect(code).To(Equal(3))
	Expect(formatted.Error()).To(ContainSubstring("credential.json"))
	checks, err := endpointChecks(
		"http://127.0.0.1:9490",
		map[string]json.RawMessage{
			"config_revision": json.RawMessage(`1`),
			"listener":        json.RawMessage(`{"endpoint":"http://127.0.0.1:9490","ephemeral_override":true}`),
		},
		config.View{ConfigRevision: 1, Value: config.Canonical(base)},
	)
	Expect(err).NotTo(HaveOccurred())
	Expect(checks.LocalRecovery["instruction"]).To(ContainSubstring("haeryong daemon run"))
})

var _ = It("TestProductHandlerLoopbackOnlyAcceptsLocalEndpoint", Label("unit"), func() {
	auth := appauth.New(storagetest.New())
	_, e := productHandler(auth, "http://127.0.0.1:9443", app.DefaultConfiguration())
	Expect(e).NotTo(HaveOccurred())
})

var _ = It("HR-01 productHandler rejects Haeryong-Companion-Origin on renderer paths with 403 FORBIDDEN", Label("unit"), func() {
	var logBuf bytes.Buffer
	auth := appauth.New(storagetest.New())
	h, err := productHandlerWithLog(auth, "http://127.0.0.1:9270", app.DefaultConfiguration(), &logBuf, &httpv1.Handler{
		Render: render.NewLazy(nil),
	})
	Expect(err).NotTo(HaveOccurred())

	// Control: without Haeryong-Companion-Origin, /__haeryong/loader.js is served by the renderer handler (200).
	ctrlReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9270/__haeryong/loader.js", nil)
	ctrlRec := httptest.NewRecorder()
	h.ServeHTTP(ctrlRec, ctrlReq)
	Expect(ctrlRec.Code).To(Equal(http.StatusOK))

	rendererPaths := []string{
		"/r/0123456789abcdef0123456789abcdef/index.html",
		"/rd/0123456789abcdef0123456789abcdef/index.html",
		"/__haeryong/loader.js",
	}
	for _, p := range rendererPaths {
		for _, val := range []string{"http://127.0.0.1:9271", "1", ""} {
			logBuf.Reset()
			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9270"+p, nil)
			req.Header["Haeryong-Companion-Origin"] = []string{val}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			Expect(rec.Code).To(Equal(http.StatusForbidden), "path=%s val=%q", p, val)
			Expect(rec.Body.String()).To(ContainSubstring(`"code":"FORBIDDEN"`), "path=%s val=%q", p, val)
			Expect(rec.Header().Get("Cache-Control")).To(Equal("no-store"))
			Expect(rec.Header().Get("X-Content-Type-Options")).To(Equal("nosniff"))
			Expect(rec.Header().Get("Referrer-Policy")).To(Equal("no-referrer"))
			Expect(rec.Header().Get("Content-Security-Policy")).To(Equal("default-src 'none'; frame-ancestors 'none'"))
			Expect(logBuf.String()).To(ContainSubstring(`"reason_code":"companion_origin_rejected"`), "path=%s val=%q", p, val)
		}
	}
})
