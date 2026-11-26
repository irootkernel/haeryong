package imports

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httprenderer "haeryong.local/haeryong/internal/adapters/http/renderer"
	httpv1 "haeryong.local/haeryong/internal/adapters/http/v1"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/render"
	appstorage "haeryong.local/haeryong/internal/application/storage"
)

type apiErrorEnvelope struct {
	Error struct {
		Code      string         `json:"code"`
		Retryable bool           `json:"retryable"`
		Details   map[string]any `json:"details"`
	} `json:"error"`
}

func startCustomImportsServer(t GinkgoTInterface, f *httpFixture, h http.Handler) *httptest.Server {
	GinkgoHelper()
	server := httptest.NewUnstartedServer(nil)
	origin := "http://" + server.Listener.Addr().String()
	wrapped, err := httpauth.New(f.auth, httpauth.Policy{Hosts: []string{server.Listener.Addr().String()}, Origins: []string{origin}}, h)
	Expect(err).NotTo(HaveOccurred())
	server.Config.Handler = wrapped
	server.Start()
	DeferCleanup(server.Close)
	return server
}

func doImportsRequest(t GinkgoTInterface, server *httptest.Server, token, method, path string, body io.Reader, headers map[string]string) (int, http.Header, []byte) {
	GinkgoHelper()
	req, err := http.NewRequest(method, server.URL+path, body)
	Expect(err).NotTo(HaveOccurred())
	req.Header.Set("Origin", server.URL)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	Expect(err).NotTo(HaveOccurred())
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	Expect(err).NotTo(HaveOccurred())
	return resp.StatusCode, resp.Header, data
}

func expectFeatureNotReady(status int, headers http.Header, body []byte, head bool, label string) {
	GinkgoHelper()
	Expect(status).To(Equal(503), "%s: body=%s", label, string(body))
	Expect(headers.Get("Retry-After")).To(BeEmpty(), "%s must not emit Retry-After", label)
	if head {
		Expect(body).To(BeEmpty(), "%s HEAD must be bodyless", label)
		return
	}
	var env apiErrorEnvelope
	Expect(json.Unmarshal(body, &env)).To(Succeed(), "%s: %s", label, string(body))
	Expect(env.Error.Code).To(Equal("FEATURE_NOT_READY"), label)
	Expect(env.Error.Retryable).To(BeFalse(), label)
}

func seedNonAIDraft(t GinkgoTInterface, f *httpFixture, pageName, htmlBody string) string {
	GinkgoHelper()
	ctx := context.Background()
	checkout, err := filepath.EvalSymlinks(t.TempDir())
	Expect(err).NotTo(HaveOccurred())
	authoring := &importer.Authoring{Core: f.core, Profile: f.writer.Profile, Instance: operation(t)}
	openResp, err := authoring.Request(ctx, f.token, operation(t), checkout, importer.AuthoringRequest{
		Action:    "open",
		ProjectID: f.project,
	})
	Expect(err).NotTo(HaveOccurred())
	var opened importer.AuthoringView
	Expect(json.Unmarshal(openResp.Body, &opened)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(opened.AbsolutePath, pageName), []byte(htmlBody), 0600)).To(Succeed())
	digest, err := importer.AuthoringDigest(ctx, opened.AbsolutePath)
	Expect(err).NotTo(HaveOccurred())
	submitResp, err := authoring.Request(ctx, f.token, operation(t), checkout, importer.AuthoringRequest{
		Action:          "submit",
		WorkID:          opened.WorkID,
		Precondition:    &opened.Precondition,
		SubmittedDigest: digest,
		Title:           "Non-AI Draft",
	})
	Expect(err).NotTo(HaveOccurred())
	var submitted struct {
		Work  importer.AuthoringView `json:"work"`
		Draft importer.DraftView     `json:"draft"`
	}
	Expect(json.Unmarshal(submitResp.Body, &submitted)).To(Succeed())
	Expect(submitted.Draft.ID).NotTo(BeEmpty())
	_, err = authoring.Request(ctx, f.token, operation(t), checkout, importer.AuthoringRequest{
		Action:       "release",
		WorkID:       submitted.Work.WorkID,
		Precondition: &submitted.Work.Precondition,
	})
	Expect(err).NotTo(HaveOccurred())
	return submitted.Draft.ID
}

var _ = It("TestImportsDraftsDecouplingAndFailClosedAIGuards", Label("persistence"), func() {
	t := GinkgoT()
	f := newHTTPFixture(t)

	// 1. Plain New(core) keeps drafts disabled (503 FEATURE_NOT_READY) for boundary_test compatibility.
	status, headers, body := f.request("GET", "/api/v1/drafts", nil, nil)
	expectFeatureNotReady(status, headers, body, false, "New(core) GET /drafts")

	draft1 := seedNonAIDraft(t, f, "index.html", "<html><body>non-ai draft v1</body></html>")
	draft2 := seedNonAIDraft(t, f, "alt.html", "<html><body>reject me</body></html>")

	// 2. NewDrafts(core) with nil preview returns 503 FEATURE_NOT_READY with retryable: false and no Retry-After.
	noPreviewHandler := NewDrafts(f.core)
	noPreviewServer := startCustomImportsServer(t, f, noPreviewHandler)
	status, headers, body = doImportsRequest(t, noPreviewServer, f.token, "GET", "/api/v1/drafts/"+draft1+"/files?revision=1", nil, nil)
	expectFeatureNotReady(status, headers, body, false, "NewDrafts(nil preview) GET /drafts/{id}/files")
	status, headers, body = doImportsRequest(t, noPreviewServer, f.token, "HEAD", "/api/v1/drafts/"+draft1+"/files?revision=1", nil, nil)
	expectFeatureNotReady(status, headers, body, true, "NewDrafts(nil preview) HEAD /drafts/{id}/files")

	// Direct ResponseRecorder HEAD check ensures imports fail() suppresses error body on HEAD and emits Content-Length.
	directReq := httptest.NewRequest(http.MethodHead, "/api/v1/drafts/"+draft1+"/files?revision=1", nil)
	directReq.Header.Set("Authorization", "Bearer "+f.token)
	directRec := httptest.NewRecorder()
	noPreviewHandler.ServeHTTP(directRec, directReq)
	Expect(directRec.Code).To(Equal(http.StatusServiceUnavailable))
	Expect(directRec.Header().Get("Retry-After")).To(BeEmpty())
	Expect(directRec.Header().Get("Content-Length")).NotTo(BeEmpty())
	Expect(directRec.Body.Len()).To(BeZero())

	// 3. NewDrafts(core, preview) serves the complete non-AI draft lifecycle (including isolated render-sessions) while failing AI routes closed.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	Expect(err).NotTo(HaveOccurred())
	renderPort := ln.Addr().(*net.TCPAddr).Port
	Expect(ln.Close()).To(Succeed())
	Expect(f.store.Write(context.Background(), func(tx appstorage.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var doc map[string]any
		if err = json.Unmarshal(cfg.Value, &doc); err != nil {
			return err
		}
		doc["network"].(map[string]any)["renderer_pool"] = map[string]any{"base_port": renderPort, "count": 1}
		cfg.Value, err = json.Marshal(doc)
		if err != nil {
			return err
		}
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	var renderCore *render.Service
	renderCore, err = render.New(f.store, f.auth, f.store, render.Options{
		AppStateDir: t.TempDir(),
		Lease:       time.Minute,
		NewServer: func(origin string, binding render.Binding) render.Server {
			return httprenderer.New(renderCore, origin, binding)
		},
	})
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { Expect(renderCore.Shutdown()).To(Succeed()) })
	renderLazy := render.NewLazy(func() (*render.Service, error) { return renderCore, nil })

	queries := query.New(f.store, f.auth, f.store)
	queries.DraftsAvailable = true
	preview := httpv1.New(queries, renderLazy, nil).DraftPreviewHandler(f.core)
	draftsServer := startCustomImportsServer(t, f, NewDrafts(f.core, preview))

	// List & detail & history reads (GET + HEAD).
	status, _, body = doImportsRequest(t, draftsServer, f.token, "GET", "/api/v1/drafts", nil, nil)
	requireStatus(t, status, 200, body)
	Expect(string(body)).To(ContainSubstring(draft1))
	Expect(string(body)).To(ContainSubstring(draft2))

	status, _, body = doImportsRequest(t, draftsServer, f.token, "HEAD", "/api/v1/drafts", nil, nil)
	requireStatus(t, status, 200, body)
	Expect(body).To(BeEmpty())

	status, detailHeaders, body := doImportsRequest(t, draftsServer, f.token, "GET", "/api/v1/drafts/"+draft1, nil, nil)
	requireStatus(t, status, 200, body)
	draft1View := valueAs[importer.DraftView](t, body)
	Expect(draft1View.ID).To(Equal(draft1))
	Expect(draft1View.ETag).To(Equal(detailHeaders.Get("ETag")))

	status, _, body = doImportsRequest(t, draftsServer, f.token, "HEAD", "/api/v1/drafts/"+draft1, nil, nil)
	requireStatus(t, status, 200, body)
	Expect(body).To(BeEmpty())

	status, _, body = doImportsRequest(t, draftsServer, f.token, "GET", "/api/v1/drafts/"+draft1+"/history", nil, nil)
	requireStatus(t, status, 200, body)
	status, _, body = doImportsRequest(t, draftsServer, f.token, "HEAD", "/api/v1/drafts/"+draft1+"/history", nil, nil)
	requireStatus(t, status, 200, body)
	Expect(body).To(BeEmpty())

	// Draft preview files + exact file read.
	rev := strconv.FormatInt(draft1View.Revision, 10)
	status, _, body = doImportsRequest(t, draftsServer, f.token, "GET", "/api/v1/drafts/"+draft1+"/files?revision="+rev, nil, nil)
	requireStatus(t, status, 200, body)
	Expect(string(body)).To(ContainSubstring("index.html"))

	status, _, body = doImportsRequest(t, draftsServer, f.token, "GET", "/api/v1/drafts/"+draft1+"/file?revision="+rev+"&path=index.html", nil, nil)
	requireStatus(t, status, 200, body)
	Expect(string(body)).To(Equal("<html><body>non-ai draft v1</body></html>"))

	// Draft preview render-sessions (POST create + DELETE close) succeed under AI OFF (MOD-07).
	status, _, body = doImportsRequest(t, draftsServer, f.token, "POST", "/api/v1/drafts/"+draft1+"/render-sessions", bytes.NewReader([]byte(`{"page_path":"index.html"}`)), map[string]string{
		"Content-Type":    "application/json",
		"Idempotency-Key": operation(t),
		"If-Match":        draft1View.ETag,
	})
	Expect(status == 200 || status == 201).To(BeTrue(), "render-session POST status=%d body=%s", status, string(body))
	var renderSession struct {
		RenderSessionID string `json:"render_session_id"`
		SessionID       string `json:"session_id"`
	}
	renderSession = valueAs[struct {
		RenderSessionID string `json:"render_session_id"`
		SessionID       string `json:"session_id"`
	}](t, body)
	sessionID := renderSession.RenderSessionID
	if sessionID == "" {
		sessionID = renderSession.SessionID
	}
	Expect(sessionID).NotTo(BeEmpty(), string(body))

	status, _, body = doImportsRequest(t, draftsServer, f.token, "DELETE", "/api/v1/drafts/"+draft1+"/render-sessions/"+sessionID, nil, nil)
	Expect(status == 204 || status == 200).To(BeTrue(), "render-session DELETE status=%d body=%s", status, string(body))

	// Replace draft1 via sealed upload targeted to draft1, then publish draft1.
	uploadStatus, uploadData := f.json("POST", "/api/v1/uploads", operation(t), map[string]any{
		"purpose":        "result",
		"target":         map[string]any{"project_id": f.project, "document_id": nil, "draft_id": draft1},
		"input_mode":     "directory",
		"selection_name": "replacement",
	})
	requireStatus(t, uploadStatus, 201, uploadData)
	uploadID := valueAs[struct {
		ID string `json:"upload_id"`
	}](t, uploadData).ID
	status, _, body = f.put(uploadID, "index.html", "file", []byte("<html><body>non-ai draft v2</body></html>"), 0, true)
	requireStatus(t, status, 200, body)
	f.seal(uploadID)

	replacePayload, err := json.Marshal(map[string]any{"action": "replace", "upload_id": uploadID})
	Expect(err).NotTo(HaveOccurred())
	status, _, body = doImportsRequest(t, draftsServer, f.token, "PATCH", "/api/v1/drafts/"+draft1, bytes.NewReader(replacePayload), map[string]string{
		"Content-Type":    "application/json",
		"Idempotency-Key": operation(t),
		"If-Match":        draft1View.ETag,
	})
	requireStatus(t, status, 200, body)
	replaced := valueAs[importer.DraftView](t, body)
	Expect(replaced.Revision).To(Equal(draft1View.Revision + 1))
	Expect(replaced.ETag).NotTo(Equal(draft1View.ETag))

	status, _, body = doImportsRequest(t, draftsServer, f.token, "POST", "/api/v1/drafts/"+draft1+"/publish", bytes.NewReader([]byte(`{}`)), map[string]string{
		"Content-Type":    "application/json",
		"Idempotency-Key": operation(t),
		"If-Match":        replaced.ETag,
	})
	Expect(status == 200 || status == 201).To(BeTrue(), "publish status=%d body=%s", status, string(body))
	published := valueAs[importer.DraftView](t, body)
	Expect(published.State).To(Equal("published"))
	Expect(published.PublishedVersionID).NotTo(BeNil())

	// Reject draft2.
	status, _, body = doImportsRequest(t, draftsServer, f.token, "GET", "/api/v1/drafts/"+draft2, nil, nil)
	requireStatus(t, status, 200, body)
	draft2View := valueAs[importer.DraftView](t, body)
	status, _, body = doImportsRequest(t, draftsServer, f.token, "PATCH", "/api/v1/drafts/"+draft2, bytes.NewReader([]byte(`{"action":"reject"}`)), map[string]string{
		"Content-Type":    "application/json",
		"Idempotency-Key": operation(t),
		"If-Match":        draft2View.ETag,
	})
	requireStatus(t, status, 200, body)
	Expect(valueAs[importer.DraftView](t, body).State).To(Equal("rejected"))

	// AI generation, draft retry, and all Q&A routes must return 503 FEATURE_NOT_READY.
	mutationHeaders := map[string]string{
		"Content-Type":    "application/json",
		"Idempotency-Key": operation(t),
	}
	for _, tc := range []struct {
		method, path string
		body         string
		headers      map[string]string
	}{
		{"POST", "/api/v1/generations", `{}`, mutationHeaders},
		{"POST", "/api/v1/drafts/" + draft1 + "/retry", `{}`, mutationHeaders},
		{"POST", "/api/v1/versions/" + *published.PublishedVersionID + "/questions", `{}`, mutationHeaders},
	} {
		status, headers, body = doImportsRequest(t, draftsServer, f.token, tc.method, tc.path, bytes.NewReader([]byte(tc.body)), tc.headers)
		expectFeatureNotReady(status, headers, body, false, tc.method+" "+tc.path)
	}

	qid := operation(t)
	aid := operation(t)
	for _, path := range []string{
		"/api/v1/versions/" + *published.PublishedVersionID + "/questions",
		"/api/v1/questions/" + qid,
		"/api/v1/questions/" + qid + "/answers",
		"/api/v1/questions/" + qid + "/text",
		"/api/v1/questions/" + qid + "/context",
		"/api/v1/answers/" + aid,
		"/api/v1/answers/" + aid + "/body",
		"/api/v1/answers/" + aid + "/citations/0/source",
	} {
		status, headers, body = doImportsRequest(t, draftsServer, f.token, "GET", path, nil, nil)
		expectFeatureNotReady(status, headers, body, false, "GET "+path)
		status, headers, body = doImportsRequest(t, draftsServer, f.token, "HEAD", path, nil, nil)
		expectFeatureNotReady(status, headers, body, true, "HEAD "+path)
	}

	// Malformed empty segment POST /api/v1/drafts//retry must return 404 NOT_FOUND without panicking on nil generation.
	status, _, body = doImportsRequest(t, draftsServer, f.token, "POST", "/api/v1/drafts//retry", bytes.NewReader([]byte(`{}`)), mutationHeaders)
	requireStatus(t, status, 404, body)
})
