package imports

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httprenderer "haeryong.local/haeryong/internal/adapters/http/renderer"
	httpv1 "haeryong.local/haeryong/internal/adapters/http/v1"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/render"
	appstorage "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/testutil/memfs"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

type apiErrorEnvelope struct {
	Error struct {
		Code      string         `json:"code"`
		Retryable bool           `json:"retryable"`
		Details   map[string]any `json:"details"`
	} `json:"error"`
}

type importsMemOriginsFS struct {
	fs    *memfs.MemFS
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func newImportsMemOriginsFS() *importsMemOriginsFS {
	return &importsMemOriginsFS{fs: memfs.New(), locks: map[string]*sync.Mutex{}}
}

func (m *importsMemOriginsFS) Lstat(name string) (fs.FileInfo, error)     { return m.fs.Lstat(name) }
func (m *importsMemOriginsFS) ReadFile(name string) ([]byte, error)       { return m.fs.ReadFile(name) }
func (m *importsMemOriginsFS) ReadDir(name string) ([]fs.DirEntry, error) { return m.fs.ReadDir(name) }
func (m *importsMemOriginsFS) Remove(name string) error                   { return m.fs.Remove(name) }
func (m *importsMemOriginsFS) Rename(oldpath, newpath string) error {
	return m.fs.Rename(oldpath, newpath)
}
func (m *importsMemOriginsFS) Mkdir(name string, perm fs.FileMode) error {
	return m.fs.Mkdir(name, perm)
}
func (m *importsMemOriginsFS) OpenFile(name string, flag int, perm fs.FileMode) (origins.File, error) {
	return m.fs.OpenFile(name, flag, perm)
}
func (m *importsMemOriginsFS) SyncDir(dir string) error {
	f, err := m.fs.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
func (m *importsMemOriginsFS) Lock(file origins.File) (func(), error) {
	named, ok := file.(interface{ Name() string })
	if !ok {
		return nil, &origins.Error{Reason: origins.ReasonPrivatePath}
	}
	key := named.Name()
	m.mu.Lock()
	l, exists := m.locks[key]
	if !exists {
		l = &sync.Mutex{}
		m.locks[key] = l
	}
	m.mu.Unlock()
	l.Lock()
	return l.Unlock, nil
}

type importsMemAuthoringFS struct{ *memfs.MemFS }

func (m *importsMemAuthoringFS) EvalSymlinks(raw string) (string, error) {
	cleaned := path.Clean(filepath.ToSlash(raw))
	if cleaned == "" || !strings.HasPrefix(cleaned, "/") {
		return "", os.ErrNotExist
	}
	if _, err := m.Stat(cleaned); err != nil {
		return "", err
	}
	return cleaned, nil
}

func (m *importsMemAuthoringFS) OpenRoot(name string) (importer.AuthoringRoot, error) {
	resolved, err := m.EvalSymlinks(name)
	if err != nil {
		return nil, err
	}
	info, err := m.Stat(resolved)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("not a directory")
	}
	return &importsMemAuthoringRoot{fs: m.MemFS, dir: resolved}, nil
}

func (m *importsMemAuthoringFS) SyncDir(p string) error {
	_, err := m.Stat(p)
	return err
}

type importsMemAuthoringRoot struct {
	fs  *memfs.MemFS
	dir string
}

func (r *importsMemAuthoringRoot) confine(name string) (string, error) {
	slash := filepath.ToSlash(name)
	if slash == "" || slash == "." {
		return r.dir, nil
	}
	if strings.HasPrefix(slash, "/") {
		return "", os.ErrPermission
	}
	cleaned := path.Clean(slash)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", os.ErrPermission
	}
	return path.Join(r.dir, cleaned), nil
}

func (r *importsMemAuthoringRoot) FS() fs.FS { return importsMemRootFS{r: r} }
func (r *importsMemAuthoringRoot) Lstat(name string) (fs.FileInfo, error) {
	p, err := r.confine(name)
	if err != nil {
		return nil, err
	}
	return r.fs.Lstat(p)
}
func (r *importsMemAuthoringRoot) Readlink(name string) (string, error) {
	p, err := r.confine(name)
	if err != nil {
		return "", err
	}
	return r.fs.Readlink(p)
}
func (r *importsMemAuthoringRoot) Open(name string) (importer.AuthoringFile, error) {
	p, err := r.confine(name)
	if err != nil {
		return nil, err
	}
	return r.fs.Open(p)
}
func (r *importsMemAuthoringRoot) OpenFile(name string, flag int, perm fs.FileMode) (importer.AuthoringFile, error) {
	p, err := r.confine(name)
	if err != nil {
		return nil, err
	}
	return r.fs.OpenFile(p, flag, perm)
}
func (r *importsMemAuthoringRoot) MkdirAll(p string, perm fs.FileMode) error {
	full, err := r.confine(p)
	if err != nil {
		return err
	}
	return r.fs.MkdirAll(full, perm)
}
func (r *importsMemAuthoringRoot) Symlink(oldname, newname string) error {
	full, err := r.confine(newname)
	if err != nil {
		return err
	}
	return r.fs.Symlink(oldname, full)
}
func (r *importsMemAuthoringRoot) Close() error { return nil }

type importsMemRootFS struct{ r *importsMemAuthoringRoot }

func (m importsMemRootFS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	p, err := m.r.confine(name)
	if err != nil {
		return nil, err
	}
	return m.r.fs.Open(p)
}
func (m importsMemRootFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrInvalid}
	}
	p, err := m.r.confine(name)
	if err != nil {
		return nil, err
	}
	return m.r.fs.ReadDir(p)
}
func (m importsMemRootFS) Stat(name string) (fs.FileInfo, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrInvalid}
	}
	p, err := m.r.confine(name)
	if err != nil {
		return nil, err
	}
	return m.r.fs.Lstat(p)
}

func startCustomImportsServer(t GinkgoTInterface, f *httpFixture, h http.Handler) *memHTTPServer {
	GinkgoHelper()
	const host = "127.0.0.1:9270"
	origin := "http://" + host
	wrapped, err := httpauth.New(f.auth, httpauth.Policy{Hosts: []string{host}, Origins: []string{origin}}, h)
	Expect(err).NotTo(HaveOccurred())
	s := &memHTTPServer{
		URL:    origin,
		client: &http.Client{Transport: memnet.HandlerRoundTripper(wrapped), Timeout: 15 * time.Second},
	}
	s.Config.Handler = wrapped
	return s
}

func doImportsRequest(t GinkgoTInterface, server *memHTTPServer, token, method, path string, body io.Reader, headers map[string]string) (int, http.Header, []byte) {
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
	resp, err := server.Client().Do(req)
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
	fsys := &importsMemAuthoringFS{MemFS: memfs.New()}
	Expect(fsys.MkdirAll(filepath.Join(f.profile.DataDir, "storage"), 0o700)).To(Succeed())
	checkout := "/mem/imports/checkout-" + operation(t)
	Expect(fsys.MkdirAll(checkout, 0o700)).To(Succeed())
	authoring := &importer.Authoring{Core: f.core, Profile: f.profile, Instance: operation(t), FS: fsys}
	openResp, err := authoring.Request(ctx, f.token, operation(t), checkout, importer.AuthoringRequest{
		Action:    "open",
		ProjectID: f.project,
	})
	Expect(err).NotTo(HaveOccurred())
	var opened importer.AuthoringView
	Expect(json.Unmarshal(openResp.Body, &opened)).To(Succeed())
	Expect(fsys.WriteFile(filepath.Join(opened.AbsolutePath, pageName), []byte(htmlBody), 0600)).To(Succeed())
	digest, err := importer.AuthoringDigestFS(ctx, fsys, opened.AbsolutePath)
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

var _ = It("TestImportsDraftsDecouplingAndFailClosedAIGuards", Label("integration"), func() {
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
	const renderPort = 39121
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
	var err error
	originsFS := newImportsMemOriginsFS()
	Expect(originsFS.fs.MkdirAll("/mem/drafts-appstate", 0o700)).To(Succeed())
	renderCore, err = render.New(f.store, f.auth, f.store, render.Options{
		Ledger: origins.NewManagerWithFS("/mem/drafts-appstate", origins.Faults{}, originsFS),
		Listen: func(network, address string) (net.Listener, error) {
			return memnet.NewPipeListenerWithAddr(network, address), nil
		},
		Lease: time.Minute,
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
