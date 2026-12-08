package v1

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fmt"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httpconfiguration "haeryong.local/haeryong/internal/adapters/http/configuration"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	appauth "haeryong.local/haeryong/internal/application/auth"
	appconfiguration "haeryong.local/haeryong/internal/application/configuration"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/render"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

type v1MemOriginsFS struct {
	fs    *memfs.MemFS
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func newV1MemOriginsFS() *v1MemOriginsFS {
	return &v1MemOriginsFS{fs: memfs.New(), locks: map[string]*sync.Mutex{}}
}

func (m *v1MemOriginsFS) Lstat(name string) (fs.FileInfo, error)     { return m.fs.Lstat(name) }
func (m *v1MemOriginsFS) ReadFile(name string) ([]byte, error)       { return m.fs.ReadFile(name) }
func (m *v1MemOriginsFS) ReadDir(name string) ([]fs.DirEntry, error) { return m.fs.ReadDir(name) }
func (m *v1MemOriginsFS) Remove(name string) error                   { return m.fs.Remove(name) }
func (m *v1MemOriginsFS) Rename(oldpath, newpath string) error       { return m.fs.Rename(oldpath, newpath) }
func (m *v1MemOriginsFS) Mkdir(name string, perm fs.FileMode) error  { return m.fs.Mkdir(name, perm) }
func (m *v1MemOriginsFS) OpenFile(name string, flag int, perm fs.FileMode) (origins.File, error) {
	return m.fs.OpenFile(name, flag, perm)
}
func (m *v1MemOriginsFS) SyncDir(dir string) error {
	f, err := m.fs.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
func (m *v1MemOriginsFS) Lock(file origins.File) (func(), error) {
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

type memPipeServer struct {
	URL    string
	mu     sync.RWMutex
	h      http.Handler
	ln     *memnet.PipeListener
	srv    *http.Server
	client *http.Client
	done   chan struct{}
}

func startMemPipeServer(host string, h http.Handler) *memPipeServer {
	ln := memnet.NewPipeListenerWithAddr("tcp", host)
	ms := &memPipeServer{
		URL:  "http://" + host,
		h:    h,
		ln:   ln,
		done: make(chan struct{}),
	}
	ms.srv = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ms.mu.RLock()
		cur := ms.h
		ms.mu.RUnlock()
		cur.ServeHTTP(w, r)
	})}
	ms.client = ln.HTTPClient()
	ms.client.Timeout = 30 * time.Second
	go func() {
		defer close(ms.done)
		_ = ms.srv.Serve(ln)
	}()
	return ms
}

func (s *memPipeServer) SetHandler(h http.Handler) {
	s.mu.Lock()
	s.h = h
	s.mu.Unlock()
}

func (s *memPipeServer) Client() *http.Client { return s.client }

func (s *memPipeServer) Close() {
	s.client.CloseIdleConnections()
	_ = s.srv.Close()
	_ = s.ln.Close()
	<-s.done
}

func memImportsHandler(core *importer.Service) http.Handler {
	fsys := memfs.New()
	_ = fsys.MkdirAll("/tmp", 0o700)
	return httpimports.WithMetadataSpool(
		httpimports.New(core),
		func(pattern string) (httpimports.MetadataSpoolFile, error) {
			return fsys.CreateTemp("/tmp", pattern)
		},
		fsys.Remove,
	)
}

type routes struct {
	queries *Handler
	imports http.Handler
}

func (m routes) Handles(r *http.Request) bool {
	return m.queries.Handles(r) || m.imports.(interface{ Handles(*http.Request) bool }).Handles(r)
}
func (m routes) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if m.queries.Handles(r) {
		m.queries.ServeHTTP(w, r)
	} else {
		m.imports.ServeHTTP(w, r)
	}
}

type fixture struct {
	t              GinkgoTInterface
	dir            string
	originsFS      *v1MemOriginsFS
	store          *storagetest.MemoryStore
	auth           *appauth.Service
	imports        *importer.Service
	query          *query.Service
	server         *memPipeServer
	token, project string
}

func id(t GinkgoTInterface) string {
	GinkgoHelper()
	v, err := service.NewID()
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

	return v
}
func newFixture(t GinkgoTInterface) *fixture {
	GinkgoHelper()
	originsFS := newV1MemOriginsFS()
	Expect(originsFS.fs.MkdirAll("/mem/v1", 0o700)).To(Succeed())
	f := &fixture{t: t, dir: "/mem/v1", originsFS: originsFS, store: storagetest.New()}

	f.open()
	DeferCleanup(f.close)
	p, err := f.auth.CreatePairing(context.Background(), f.server.URL, "synthetic query owner", "query-fixture")
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	{

		_, err := f.auth.BootstrapDecide(context.Background(), domain.PairingDecision{ID: p.ID, Code: p.Code, Origin: p.Origin, ETag: p.ETag, OperationID: id(t), Action: "approve"})
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	}

	poll, err := f.auth.Poll(context.Background(), p.ID, p.PollingSecret, p.Origin)
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

	f.token = poll.Token
	return f
}
func (f *fixture) open() {
	health, err := f.store.Health(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	f.project = health.Library.UnfiledProjectID
	if _, err := f.store.Project(context.Background(), f.project); err != nil {
		if err := f.store.Write(context.Background(), func(tx app.WriteTx) error {
			return tx.CreateProject(domain.Project{ID: f.project, Name: "Unfiled", Lifecycle: "active", Revision: 1, PermissionsRevision: 1})
		}); err != nil {
			f.t.Fatal(err)
		}
	}
	f.auth = appauth.New(f.store)
	f.imports = importer.New(f.store, f.auth, f.store, staging.New())
	f.query = query.New(f.store, f.auth, f.store)
	const host = "127.0.0.1:9270"
	origin := "http://" + host
	handler, err := httpauth.New(f.auth, httpauth.Policy{Hosts: []string{host}, Origins: []string{origin}}, routes{New(f.query, nil, nil), memImportsHandler(f.imports)})
	if err != nil {
		f.t.Fatal(err)
	}
	f.server = startMemPipeServer(host, handler)
}
func (f *fixture) close() {
	if f.server != nil {
		f.server.Close()
		f.server = nil
	}
}
func (f *fixture) restart() { f.close(); f.open() }
func (f *fixture) request(method, path string, body io.Reader, headers map[string]string) (int, http.Header, []byte) {
	f.t.Helper()
	request, err := http.NewRequest(method, f.server.URL+path, body)
	if err != nil {
		f.t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+f.token)
	request.Header.Set("Origin", f.server.URL)
	for k, v := range headers {
		request.Header.Set(k, v)
	}
	response, err := f.server.Client().Do(request)
	if err != nil {
		f.t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	return response.StatusCode, response.Header, data
}
func (f *fixture) json(method, path string, body any) (int, []byte) {
	f.t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		f.t.Fatal(err)
	}
	status, _, data := f.request(method, path, bytes.NewReader(data), map[string]string{"Content-Type": "application/json", "Idempotency-Key": id(f.t)})
	return status, data
}
func decoded[T any](t GinkgoTInterface, data []byte) T {
	GinkgoHelper()
	var result struct {
		Data T `json:"data"`
	}
	{
		err := json.Unmarshal(data, &result)
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	}

	return result.Data
}
func want(t GinkgoTInterface, got, expected int, data []byte) {
	GinkgoHelper()
	if got != expected {
		var failure struct {
			Error struct {
				Code    string         `json:"code"`
				Details map[string]any `json:"details"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &failure)
		Fail(fmt.Sprintf("HTTP%d want%d code=%s details=%v", got, expected, failure.Error.Code, failure.Error.Details))
	}
}
func (f *fixture) create() string {
	status, data := f.json("POST", "/api/v1/uploads", map[string]any{"purpose": "result", "input_mode": "directory", "selection_name": "query fixture", "target": map[string]any{"project_id": f.project, "document_id": nil}})
	want(f.t, status, 201, data)
	return decoded[struct {
		ID string `json:"upload_id"`
	}](f.t, data).ID
}
func (f *fixture) put(upload, path, kind string, data []byte) {
	f.t.Helper()
	headers := map[string]string{"Content-Type": "application/json"}
	if kind == "file" {
		h := sha256.Sum256(data)
		headers = map[string]string{"Content-Type": "application/octet-stream", "Haeryong-Upload-Offset": "0", "Haeryong-Upload-Chunk-SHA256": hex.EncodeToString(h[:]), "Haeryong-Upload-Final": "true"}
	}
	status, _, body := f.request("PUT", "/api/v1/uploads/"+upload+"/entries?path="+url.QueryEscape(path)+"&kind="+kind, bytes.NewReader(data), headers)
	want(f.t, status, 200, body)
}
func (f *fixture) publish(upload string, metadata any) domain.Version {
	status, _, data := f.request("GET", "/api/v1/uploads/"+upload, nil, nil)
	want(f.t, status, 200, data)
	detail := decoded[importer.UploadDetail](f.t, data)
	if detail.State != "sealed" {
		cp := detail.Checkpoint
		cp.Generation++
		cp.Complete = true
		status, data = f.json("POST", "/api/v1/uploads/"+upload+"/complete", map[string]any{"checkpoint": cp})
		want(f.t, status, 202, data)
		seal := decoded[struct {
			ID string `json:"job_id"`
		}](f.t, data)
		f.wait(seal.ID)
	}
	body := map[string]any{"upload_id": upload, "document_id": nil}
	if metadata != nil {
		body["metadata"] = metadata
	}
	status, data = f.json("POST", "/api/v1/imports", body)
	want(f.t, status, 202, data)
	job := decoded[struct {
		ID string `json:"job_id"`
	}](f.t, data)
	done := f.wait(job.ID)
	var result struct {
		ID string `json:"version_id"`
	}
	if err := json.Unmarshal(done.Result, &result); err != nil || result.ID == "" {
		f.t.Fatal("publication result missing", err)
	}
	v, err := f.store.Version(context.Background(), result.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}
func (f *fixture) wait(job string) domain.Job {
	f.t.Helper()
	row, err := f.store.Job(context.Background(), job)
	if err != nil {
		f.t.Fatal(err)
	}
	if row.State == "queued" || row.State == "interrupted" {
		_ = f.imports.Process(context.Background(), job)
		row, err = f.store.Job(context.Background(), job)
		if err != nil {
			f.t.Fatal(err)
		}
	}
	if row.State != "completed" {
		f.t.Fatalf("job state=%s error=%s", row.State, row.Error)
	}
	return row
}

var _ = It("TestActualExistingDirectoryQueryCursorRangeAndRestart", Label("integration"), func() {
	t := GinkgoT()

	f := newFixture(t)
	upload := f.create()
	expected := map[string][]byte{
		"index.html":        []byte("<!doctype html><html><body><h1>Overview</h1><p>Alpha content</p></body></html>"),
		"pages/detail.html": []byte("<!doctype html><html><body><h2>Detail</h2><p>Beta content</p></body></html>"),
		"assets/style.css":  []byte("body { color: #111; background: #fff; }"),
		"assets/script.js":  []byte("window.__fixtureLoaded = true;"),
		"manifest.json":     []byte(`{"title":"Synthetic Result","pages":2}`),
	}
	kinds := map[string]string{
		"assets":            "directory",
		"pages":             "directory",
		"index.html":        "file",
		"pages/detail.html": "file",
		"assets/style.css":  "file",
		"assets/script.js":  "file",
		"manifest.json":     "file",
	}
	for _, dir := range []string{"assets", "pages"} {
		f.put(upload, dir, "directory", []byte(`{}`))
	}
	for relative, data := range expected {
		f.put(upload, relative, "file", data)
	}

	v := f.publish(upload, nil)
	base := "/api/v1/versions/" + v.ID
	status, headers, data := f.request("GET", base, nil, nil)
	want(t, status, 200, data)
	summary := decoded[query.Version](t, data)
	Expect(summary.ManifestSHA != v.ManifestSHA || summary.FilesURL != base+"/files" || summary.SuppliedMetadataURL != nil || summary.ETag != headers.Get("ETag")).To(BeFalse(), func() string { return fmt.Sprint("compact version/validator mismatch") })

	status, _, data = f.request("GET", base, nil, map[string]string{"If-None-Match": summary.ETag})
	want(t, status, 304, data)
	seen := map[string]bool{}
	cursor := ""
	firstCursor := ""
	for {
		request := base + "/files?limit=2"
		if cursor != "" {
			request += "&cursor=" + url.QueryEscape(cursor)
		}
		status, _, data = f.request("GET", request, nil, nil)
		want(t, status, 200, data)
		list := decoded[query.List[query.File]](t, data)
		for _, entry := range list.Items {
			Expect(seen[entry.Path] || kinds[entry.Path] != entry.Kind).To(BeFalse(), func() string { return fmt.Sprint("file cursor lost exact inventory identity", entry.Path) })

			seen[entry.Path] = true
		}
		if list.NextCursor == nil {
			break
		}
		cursor = *list.NextCursor
		if firstCursor == "" {
			firstCursor = cursor
		}
	}
	Expect(len(seen) != len(kinds)).To(BeFalse(), func() string { return fmt.Sprintf("cursor omitted entries %d/%d", len(seen), len(kinds)) })

	for name, content := range expected {
		status, headers, data = f.request("GET", base+"/file?path="+url.QueryEscape(name), nil, nil)
		want(t, status, 200, data)
		Expect(!bytes.Equal(content, data)).To(BeFalse(), func() string { return fmt.Sprint("exact source bytes changed", name) })
		Expect(headers.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(headers.Get("Content-Disposition"), "attachment;") || headers.Get("Cache-Control") != "no-store" || headers.Get("X-Content-Type-Options") != "nosniff" || headers.Get("Content-Digest") == "").To(BeFalse(), func() string { return fmt.Sprint("authored bytes lack safe attachment/integrity headers") })

		if len(content) > 4 {
			status, _, part := f.request("GET", base+"/file?path="+url.QueryEscape(name), nil, map[string]string{"Range": "bytes=1-3", "If-Range": headers.Get("ETag")})
			want(t, status, 206, part)
			Expect(!bytes.Equal(part, content[1:4])).To(BeFalse(), func() string { return fmt.Sprint("range changed immutable bytes") })

		}
	}
	status, _, data = f.request("GET", base+"/metadata?kind=normalized", nil, nil)
	want(t, status, 200, data)
	var full map[string]any
	manifestHash := sha256.Sum256(data)
	Expect(json.Unmarshal(data, &full) != nil || full["content"] == nil || hex.EncodeToString(manifestHash[:]) != v.ManifestSHA).To(BeFalse(), func() string {
		return fmt.Sprint("normalized endpoint served compact summary instead of full manifest")
	})

	status, _, data = f.request("GET", base+"/metadata?kind=supplied", nil, nil)
	want(t, status, 404, data)
	status, _, data = f.request("GET", base+"/render-bootstrap", nil, nil)
	want(t, status, 200, data)
	bootstrap := decoded[query.Bootstrap](t, data)
	Expect(bootstrap.RendererAvailable || bootstrap.Delivery != "authenticated_attachment" || len(data) > 4096).To(BeFalse(), func() string { return fmt.Sprint("bootstrap pretends renderer or envelopes payload") })

	f.restart()
	status, _, data = f.request("GET", base+"/files?limit=2&cursor="+url.QueryEscape(firstCursor), nil, nil)
	want(t, status, 200, data)
	status, _, data = f.request("GET", base+"/files?limit=2&kind=file&cursor="+url.QueryEscape(firstCursor), nil, nil)
	want(t, status, 400, data)
	for name, content := range expected {
		status, _, data = f.request("GET", base+"/file?path="+url.QueryEscape(name), nil, nil)
		want(t, status, 200, data)
		Expect(!bytes.Equal(content, data)).To(BeFalse(), func() string { return fmt.Sprint("restart changed source bytes", name) })

	}
})

// C2: the three absent personal-resource responses expose the registry's
// default visible value with EXPLICIT null revision/etag JSON keys (not
// omitted) and the create precondition; a stored pointer carries the
// once-encoded selected page-position link or an explicit null link.
var _ = It("TestPersonalAbsentHTTPWireDefaultsAndPointerLink", Label("integration"), func() {
	t := GinkgoT()
	f := newFixture(t)
	upload := f.create()
	f.put(upload, "hello.html", "file", []byte("<html>hi</html>"))
	v := f.publish(upload, nil)
	// The closed machine shapes own the exact response key set; every actual
	// Go HTTP payload must align with its family's shape, including the
	// mandatory nullable page_position_url on non-pointer families.
	exactKeys := func(data []byte, keys ...string) {
		var envelope struct {
			Data map[string]json.RawMessage `json:"data"`
		}
		Expect(json.Unmarshal(data, &envelope) != nil).To(BeFalse(), func() string { return string(data) })
		Expect(len(envelope.Data)).To(Equal(len(keys)), func() string { return string(data) })
		for _, key := range keys {
			_, ok := envelope.Data[key]
			Expect(ok).To(BeTrue(), func() string { return "missing key " + key + ": " + string(data) })
		}
	}
	status, _, data := f.request("GET", "/api/v1/versions/"+v.ID+"/reader-preference", nil, nil)
	want(t, status, 200, data)
	exactKeys(data, "exists", "value", "revision", "etag", "required_precondition", "page_position_url")
	Expect(string(data)).To(ContainSubstring(`"exists":false`), func() string { return string(data) })
	Expect(string(data)).To(ContainSubstring(`"default_page":null`), func() string { return string(data) })
	Expect(string(data)).To(ContainSubstring(`"revision":null`), func() string { return string(data) })
	Expect(string(data)).To(ContainSubstring(`"etag":null`), func() string { return string(data) })
	Expect(string(data)).To(ContainSubstring(`"required_precondition":"if_none_match_star"`), func() string { return string(data) })
	Expect(string(data)).To(ContainSubstring(`"page_position_url":null`), func() string { return string(data) })
	status, _, data = f.request("GET", "/api/v1/versions/"+v.ID+"/reading-position", nil, nil)
	want(t, status, 200, data)
	exactKeys(data, "exists", "value", "revision", "etag", "required_precondition", "page_position_url")
	Expect(string(data)).To(ContainSubstring(`"page_path":null,"page_query":"","page_fragment":"","opened":false,"first_opened_at":null,"last_opened_at":null`), func() string { return string(data) })
	Expect(string(data)).To(ContainSubstring(`"page_position_url":null`), func() string { return string(data) })
	status, _, data = f.request("GET", "/api/v1/versions/"+v.ID+"/page-position?page=hello.html", nil, nil)
	want(t, status, 200, data)
	exactKeys(data, "exists", "value", "revision", "etag", "required_precondition", "page_position_url")
	Expect(string(data)).To(ContainSubstring(`"page_query":"","page_fragment":"","position":{}`), func() string { return string(data) })
	Expect(string(data)).To(ContainSubstring(`"page_position_url":null`), func() string { return string(data) })
	// Store a page-bound pointer and observe the canonical encoded link;
	// a stored response replaces the precondition with the real validator
	// while keeping the exact pointer key set.
	pointerBody := `{"page_path":"hello.html","page_query":"s=1","page_fragment":"f","opened":true}`
	status, _, data = f.request("PUT", "/api/v1/versions/"+v.ID+"/reading-position", bytes.NewReader([]byte(pointerBody)), map[string]string{"Content-Type": "application/json", "Idempotency-Key": id(t), "If-None-Match": "*"})
	want(t, status, 200, data)
	exactKeys(data, "exists", "value", "revision", "etag", "page_position_url")
	Expect(string(data)).To(ContainSubstring(`"page_position_url":"/api/v1/versions/`+v.ID+`/page-position?page=hello.html"`), func() string { return string(data) })
	var stored struct {
		Data struct {
			ETag string `json:"etag"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(data, &stored) != nil).To(BeFalse())
	status, _, data = f.request("PUT", "/api/v1/versions/"+v.ID+"/reading-position", bytes.NewReader([]byte(`{"page_path":null,"page_query":"","page_fragment":"","opened":true}`)), map[string]string{"Content-Type": "application/json", "Idempotency-Key": id(t), "If-Match": stored.Data.ETag})
	want(t, status, 200, data)
	Expect(string(data)).To(ContainSubstring(`"page_position_url":null`), func() string { return string(data) })
})

var _ = It("TestSourceEvidenceVerificationHistoryServesPathFormAlias", Label("integration"), func() {
	t := GinkgoT()
	f := newFixture(t)
	u := f.create()
	f.put(u, "page.html", "file", []byte("<html>history alias</html>"))
	version := f.publish(u, nil)
	handler := New(f.query, nil, nil)
	request := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer "+f.token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	// The catalogued path form serves the same history read for simple ids
	// (S27): the unknown version is a nondisclosing 404, never 503.
	recorder := request("/api/v1/versions/00000000-0000-4000-8000-000000000001/source-evidence/simple/verifications")
	Expect(recorder.Code).To(Equal(404))
	Expect(recorder.Body.String()).NotTo(ContainSubstring("FEATURE_NOT_READY"))
	// A visible version answers the same alias for an unknown evidence id
	// with the item view's nondisclosing 404 (S29), never 503.
	recorder = request("/api/v1/versions/" + version.ID + "/source-evidence/simple/verifications")
	Expect(recorder.Code).To(Equal(404))
	Expect(recorder.Body.String()).NotTo(ContainSubstring("FEATURE_NOT_READY"))
})

var _ = It("TestAssessmentsRoutesServeCompositionAndCoverageValidation", Label("integration"), func() {
	t := GinkgoT()
	f := newFixture(t)
	u := f.create()
	f.put(u, "page.html", "file", []byte("<html>assessments</html>"))
	version := f.publish(u, nil)
	handler := New(f.query, nil, nil)
	request := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer "+f.token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	// A version without source-evidence rows and without observations or
	// captures yields the definite null applicable (§7.1 step 6c), never a
	// 503 feature gate.
	recorder := request("/api/v1/versions/" + version.ID + "/assessments")
	Expect(recorder.Code).To(Equal(200), recorder.Body.String())
	Expect(recorder.Body.String()).NotTo(ContainSubstring("FEATURE_NOT_READY"))
	Expect(recorder.Body.String()).To(ContainSubstring(`"applicable":null`), recorder.Body.String())
	Expect(recorder.Body.String()).To(ContainSubstring(`"items":[]`))
	Expect(recorder.Body.String()).To(ContainSubstring(`"next_cursor":null`), "the page always carries next_cursor (W3b L11)")
	// Scope and query validation stay typed.
	recorder = request("/api/v1/versions/" + version.ID + "/assessments?unexpected=1")
	Expect(recorder.Code).To(Equal(400))
	recorder = request("/api/v1/versions/" + version.ID + "/assessments?scope_kind=page")
	Expect(recorder.Code).To(Equal(400), "a page scope requires page_path")
	// The coverage endpoint requires and validates its set id.
	recorder = request("/api/v1/versions/" + version.ID + "/assessments/coverage")
	Expect(recorder.Code).To(Equal(400))
	recorder = request("/api/v1/versions/" + version.ID + "/assessments/coverage?coverage_set_id=00000000-0000-4000-8000-0000000000ff")
	Expect(recorder.Code).To(Equal(404))
	Expect(recorder.Body.String()).NotTo(ContainSubstring("FEATURE_NOT_READY"))
	details := func(recorder *httptest.ResponseRecorder) map[string]any {
		var body struct {
			Error struct {
				Details map[string]any `json:"details"`
			} `json:"error"`
		}
		Expect(json.Unmarshal(recorder.Body.Bytes(), &body)).To(Succeed(), recorder.Body.String())
		return body.Error.Details
	}
	// W3b L21: the 404 merges the named detail beside its reason.
	Expect(details(recorder)).To(Equal(map[string]any{"reason": "coverage_set_id", "coverage_set_id": "00000000-0000-4000-8000-0000000000ff"}))
	// W3b L19: attempt_run_id passes through the route to the attempt check.
	run, set := "00000000-0000-4000-8000-0000000000a1", "00000000-0000-4000-8000-0000000000a2"
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
		if e := tx.PutObservationRun(domain.ObservationRun{ID: run, VersionID: version.ID, PrincipalID: "owner", OperationID: "00000000-0000-4000-8000-0000000000a3", RequestedSelection: []byte(`{"project_id":"p","mode":"current","source_ids":["git-1"]}`), ScopeJSON: []byte(`{"kind":"version","declared":true}`), CreatedAt: "2026-10-01T09:00:00.000Z"}); e != nil {
			return e
		}
		if e := tx.PutSourceObservation(domain.SourceObservation{ID: "00000000-0000-4000-8000-0000000000a4", RunID: run, VersionID: version.ID, SourceID: "git-1", Availability: "unavailable", Classification: "unavailable", Reason: "missing_source", ConfigRevision: 1, PermissionsRevision: 1, ObservedAt: "2026-10-01T09:00:00.000Z", OperationID: "00000000-0000-4000-8000-0000000000a3"}); e != nil {
			return e
		}
		return tx.PutCoverageSet(domain.CoverageSet{ID: set, VersionID: version.ID, RunID: run, ScopeJSON: []byte(`{"kind":"version","declared":true}`), UnitKind: "page", CapturedAt: "2026-10-01T09:00:00.000Z", Origin: "source_observation"})
	})).To(Succeed())
	recorder = request("/api/v1/versions/" + version.ID + "/assessments/coverage?coverage_set_id=" + set)
	Expect(recorder.Code).To(Equal(200), recorder.Body.String())
	recorder = request("/api/v1/versions/" + version.ID + "/assessments/coverage?coverage_set_id=" + set + "&attempt_run_id=00000000-0000-4000-8000-0000000000ff")
	Expect(recorder.Code).To(Equal(404), recorder.Body.String())
	Expect(details(recorder)).To(Equal(map[string]any{"reason": "attempt_run_id", "attempt_run_id": "00000000-0000-4000-8000-0000000000ff"}))
	// An unknown version is a nondisclosing 404 on both reads.
	recorder = request("/api/v1/versions/00000000-0000-4000-8000-000000000002/assessments")
	Expect(recorder.Code).To(Equal(404))
	recorder = request("/api/v1/versions/00000000-0000-4000-8000-000000000002/assessments/coverage?coverage_set_id=00000000-0000-4000-8000-0000000000ff")
	Expect(recorder.Code).To(Equal(404))
})

var _ = It("T-016-07 follows HTTP units_url coverage pagination and preserves post-scan file readability for regionless HTML+binary and plain-text-only packages", Label("integration"), func() {
	t := GinkgoT()
	f := newFixture(t)
	ctx := context.Background()

	assertUnknownUnitsHTTP := func(freshness map[string]any, expected [][3]any) {
		GinkgoHelper()
		Expect(freshness["status"]).To(Equal("not_assessed"))
		Expect(freshness["target_set_id"]).To(BeNil())
		Expect(freshness["captured_at"]).To(BeNil())
		Expect(freshness["assessed_at"]).To(BeNil())
		Expect(freshness["reassessment_required"]).To(BeFalse())
		Expect(freshness["scope"]).To(Equal(map[string]any{"kind": "version", "page_path": nil, "region_id": nil}))

		coverage, ok := freshness["coverage"].(map[string]any)
		Expect(ok).To(BeTrue())
		Expect(coverage["coverage_set_id"]).NotTo(BeEmpty())
		Expect(coverage["unit_kind"]).To(Equal(expected[0][0]))
		Expect(coverage["eligible"]).To(BeNumerically("==", len(expected)))
		Expect(coverage["assessed"]).To(BeNumerically("==", 0))
		Expect(coverage["complete"]).To(BeFalse())
		unitsURL, ok := coverage["units_url"].(string)
		Expect(ok).To(BeTrue())
		Expect(unitsURL).NotTo(BeEmpty())

		var units []map[string]any
		cursor := ""
		seen := map[string]bool{}
		for {
			sep := "?"
			if strings.Contains(unitsURL, "?") {
				sep = "&"
			}
			q := url.Values{"limit": {"1"}}
			if cursor != "" {
				Expect(seen[cursor]).To(BeFalse(), "repeating coverage cursor")
				seen[cursor] = true
				q.Set("cursor", cursor)
			}
			status, _, body := f.request("GET", unitsURL+sep+q.Encode(), nil, nil)
			want(t, status, 200, body)
			page := decoded[struct {
				Items      []map[string]any `json:"items"`
				NextCursor *string          `json:"next_cursor"`
			}](t, body)
			units = append(units, page.Items...)
			if page.NextCursor == nil {
				break
			}
			cursor = *page.NextCursor
		}
		Expect(units).To(HaveLen(len(expected)))
		got := make([][3]any, 0, len(units))
		for _, u := range units {
			Expect(u["outcome"]).To(Equal("not_checked"))
			Expect(u["reason"]).To(Equal("provider_unavailable"))
			Expect(u["assessment_id"]).To(BeNil())
			Expect(u["target_set_id"]).To(BeNil())
			Expect(u["discrepancy"]).To(BeNil())
			got = append(got, [3]any{u["kind"], u["page_path"], u["region_id"]})
		}
		Expect(got).To(ConsistOf(expected))
	}

	// 1. Regionless HTML + binary package.
	htmlA := []byte("<h1>Ordinary page A</h1><p>No author metadata.</p>")
	htmlB := []byte("<h1>Ordinary page B</h1>")
	binBytes := []byte("\x00ordinary attachment\xff")
	u1 := f.create()
	f.put(u1, "a.html", "file", htmlA)
	f.put(u1, "nested", "directory", []byte(`{}`))
	f.put(u1, "nested/b.html", "file", htmlB)
	f.put(u1, "attachment.bin", "file", binBytes)
	v1 := f.publish(u1, nil)

	scanJob1, set1 := id(t), id(t)
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.CreateJob(domain.Job{ID: scanJob1, Kind: "scan", State: "queued", Scope: json.RawMessage(`{}`)}); err != nil {
			return err
		}
		claimed1, err := tx.ClaimJob(scanJob1)
		if err != nil {
			return err
		}
		if err := tx.FinishJob(scanJob1, claimed1.AttemptGeneration, "", nil); err != nil {
			return err
		}
		if err := tx.CreateScanRun(domain.ScanRun{JobID: scanJob1, Stage: "complete"}, []domain.ScanCapturedVersion{{
			JobID: scanJob1, VersionOrdinal: 1, ProjectID: f.project, DocumentID: v1.DocumentID, VersionID: v1.ID,
			SelectedMode: "pinned", SelectionSource: "default_pinned",
		}}); err != nil {
			return err
		}
		if err := tx.PutCoverageSet(domain.CoverageSet{
			ID: set1, VersionID: v1.ID, ScopeJSON: []byte(`{"kind":"version","declared":true}`),
			UnitKind: "page", CapturedAt: "2026-10-01T09:00:00.000Z", Origin: "freshness:" + scanJob1,
		}); err != nil {
			return err
		}
		if err := tx.PutRequiredUnit(domain.RequiredUnit{CoverageSetID: set1, Kind: "page", PagePath: "a.html", Reason: "provider_unavailable"}); err != nil {
			return err
		}
		return tx.PutRequiredUnit(domain.RequiredUnit{CoverageSetID: set1, Kind: "page", PagePath: "nested/b.html", Reason: "provider_unavailable"})
	})).To(Succeed())

	status, _, docBody := f.request("GET", "/api/v1/documents/"+v1.DocumentID, nil, nil)
	want(t, status, 200, docBody)
	beforeDoc := decoded[map[string]any](t, docBody)
	beforeFreshness, ok := beforeDoc["freshness"].(map[string]any)
	Expect(ok).To(BeTrue())
	assertUnknownUnitsHTTP(beforeFreshness, [][3]any{{"page", "a.html", nil}, {"page", "nested/b.html", nil}})

	status, _, histBody := f.request("GET", "/api/v1/versions/"+v1.ID+"/assessments", nil, nil)
	want(t, status, 200, histBody)
	hist := decoded[map[string]any](t, histBody)
	Expect(hist["items"]).To(BeEmpty())
	Expect(hist["next_cursor"]).To(BeNil())
	Expect(hist["applicable"]).To(Equal(beforeFreshness))

	// Post-scan file listing and byte readability parity on /api/v1/versions/{id}/files/*.
	status, _, filesBody := f.request("GET", "/api/v1/versions/"+v1.ID+"/files", nil, nil)
	want(t, status, 200, filesBody)
	filesList := decoded[struct {
		Items []struct {
			Path string `json:"path"`
		} `json:"items"`
	}](t, filesBody)
	paths := make([]string, 0, len(filesList.Items))
	for _, item := range filesList.Items {
		paths = append(paths, item.Path)
	}
	Expect(paths).To(ConsistOf("a.html", "nested", "nested/b.html", "attachment.bin"))
	for rel, wantBytes := range map[string][]byte{"a.html": htmlA, "nested/b.html": htmlB, "attachment.bin": binBytes} {
		st, _, raw := f.request("GET", "/api/v1/versions/"+v1.ID+"/file?path="+url.QueryEscape(rel), nil, nil)
		want(t, st, 200, raw)
		Expect(raw).To(Equal(wantBytes))
	}

	// Personal Review changes document etag without altering unknown freshness or assessments.
	reviewPayload, err := json.Marshal(map[string]any{"action": "complete", "state": "reviewed"})
	Expect(err).NotTo(HaveOccurred())
	status, _, revBody := f.request("PUT", "/api/v1/versions/"+v1.ID+"/review", bytes.NewReader(reviewPayload), map[string]string{
		"Content-Type":    "application/json",
		"Idempotency-Key": id(t),
		"If-None-Match":   "*",
	})
	want(t, status, 200, revBody)
	status, _, afterDocBody := f.request("GET", "/api/v1/documents/"+v1.DocumentID, nil, nil)
	want(t, status, 200, afterDocBody)
	afterDoc := decoded[map[string]any](t, afterDocBody)
	Expect(afterDoc["freshness"]).To(Equal(beforeFreshness))
	Expect(afterDoc["etag"]).NotTo(Equal(beforeDoc["etag"]))
	status, _, afterHistBody := f.request("GET", "/api/v1/versions/"+v1.ID+"/assessments", nil, nil)
	want(t, status, 200, afterHistBody)
	Expect(decoded[map[string]any](t, afterHistBody)["items"]).To(BeEmpty())

	// 2. Plain-text-only package (0 HTML pages -> single whole-version required unit).
	plainBytes := []byte("A complete ordinary result without HTML.")
	u2 := f.create()
	f.put(u2, "notes.txt", "file", plainBytes)
	v2 := f.publish(u2, nil)

	scanJob2, set2 := id(t), id(t)
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.CreateJob(domain.Job{ID: scanJob2, Kind: "scan", State: "queued", Scope: json.RawMessage(`{}`)}); err != nil {
			return err
		}
		claimed2, err := tx.ClaimJob(scanJob2)
		if err != nil {
			return err
		}
		if err := tx.FinishJob(scanJob2, claimed2.AttemptGeneration, "", nil); err != nil {
			return err
		}
		if err := tx.CreateScanRun(domain.ScanRun{JobID: scanJob2, Stage: "complete"}, []domain.ScanCapturedVersion{{
			JobID: scanJob2, VersionOrdinal: 1, ProjectID: f.project, DocumentID: v2.DocumentID, VersionID: v2.ID,
			SelectedMode: "pinned", SelectionSource: "default_pinned",
		}}); err != nil {
			return err
		}
		if err := tx.PutCoverageSet(domain.CoverageSet{
			ID: set2, VersionID: v2.ID, ScopeJSON: []byte(`{"kind":"version","declared":true}`),
			UnitKind: "version", CapturedAt: "2026-10-01T09:05:00.000Z", Origin: "freshness:" + scanJob2,
		}); err != nil {
			return err
		}
		return tx.PutRequiredUnit(domain.RequiredUnit{CoverageSetID: set2, Kind: "version", Reason: "provider_unavailable"})
	})).To(Succeed())

	status, _, plainHistBody := f.request("GET", "/api/v1/versions/"+v2.ID+"/assessments", nil, nil)
	want(t, status, 200, plainHistBody)
	plainHist := decoded[map[string]any](t, plainHistBody)
	Expect(plainHist["items"]).To(BeEmpty())
	Expect(plainHist["next_cursor"]).To(BeNil())
	plainApplicable, ok := plainHist["applicable"].(map[string]any)
	Expect(ok).To(BeTrue())
	assertUnknownUnitsHTTP(plainApplicable, [][3]any{{"version", nil, nil}})

	status, _, plainFilesBody := f.request("GET", "/api/v1/versions/"+v2.ID+"/files", nil, nil)
	want(t, status, 200, plainFilesBody)
	plainFiles := decoded[struct {
		Items []struct {
			Path string `json:"path"`
		} `json:"items"`
	}](t, plainFilesBody)
	Expect(plainFiles.Items).To(HaveLen(1))
	Expect(plainFiles.Items[0].Path).To(Equal("notes.txt"))
	status, _, plainRaw := f.request("GET", "/api/v1/versions/"+v2.ID+"/file?path="+url.QueryEscape("notes.txt"), nil, nil)
	want(t, status, 200, plainRaw)
	Expect(plainRaw).To(Equal(plainBytes))
})

type noopRenderServer struct{}

func (noopRenderServer) Serve(l net.Listener) error {
	_ = l.Close()
	return nil
}

var _ = It("TestPassiveCapabilitiesAndRenderSessionRenewHonorIdleExpiryWhileOwnerReadsTouch", Label("integration"), func() {
	t := GinkgoT()
	f := newFixture(t)
	var now atomic.Int64
	now.Store(time.Now().UnixNano())
	f.auth.Now = func() time.Time { return time.Unix(0, now.Load()) }

	appState := filepath.Join(f.dir, "appstate")
	Expect(f.originsFS.fs.MkdirAll(appState, 0700)).To(Succeed())
	lazy := render.NewLazy(func() (*render.Service, error) {
		return render.New(f.store, f.auth, f.store, render.Options{
			Ledger: origins.NewManagerWithFS(appState, origins.Faults{}, f.originsFS),
			Listen: func(network, address string) (net.Listener, error) {
				return memnet.NewPipeListenerWithAddr(network, address), nil
			},
			Now:              f.auth.Now,
			ManagementOrigin: func() string { return f.server.URL },
			NewServer: func(origin string, binding render.Binding) render.Server {
				return noopRenderServer{}
			},
		})
	})
	DeferCleanup(func() { _ = lazy.Shutdown() })
	origin := f.server.URL
	host := strings.TrimPrefix(origin, "http://")
	handler, err := httpauth.New(f.auth, httpauth.Policy{Hosts: []string{host}, Origins: []string{origin}}, routes{New(f.query, lazy, nil), memImportsHandler(f.imports)})
	Expect(err).NotTo(HaveOccurred())
	f.server.SetHandler(handler)

	u := f.create()
	f.put(u, "hello.html", "file", []byte("<html>passive-renew</html>"))
	version := f.publish(u, nil)

	configuration, err := f.store.Configuration(context.Background())
	Expect(err).NotTo(HaveOccurred())
	var config map[string]any
	Expect(json.Unmarshal(configuration.Value, &config)).To(Succeed())
	config["security"].(map[string]any)["session_idle_seconds"] = int64(3)
	config["network"].(map[string]any)["renderer_pool"] = map[string]any{"base_port": 39301, "count": 1}
	configuration.Value, err = json.Marshal(config)
	Expect(err).NotTo(HaveOccurred())
	configuration.Actor = "fixture"
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
		return tx.SetConfiguration(configuration, configuration.Revision)
	})).To(Succeed())

	// Opening a render session is a genuine owner action that touches LastSeenAt.
	status, openData := f.json("POST", "/api/v1/versions/"+version.ID+"/render-sessions", map[string]any{})
	want(t, status, 201, openData)
	opened := decoded[struct {
		SessionID string `json:"session_id"`
	}](t, openData)
	Expect(opened.SessionID).NotTo(BeEmpty())

	status, _, sessBody := f.request("GET", "/api/v1/session", nil, nil)
	want(t, status, 200, sessBody)
	before := decoded[map[string]any](t, sessBody)
	beforeLastSeen := before["last_seen_at"]
	beforeRevision := before["revision"]

	// Advance 1s: passive capabilities (GET/HEAD) and render-session renew must not touch LastSeenAt or revision.
	now.Add(int64(time.Second))
	status, _, capBody := f.request("GET", "/api/v1/capabilities", nil, nil)
	want(t, status, 200, capBody)
	status, _, headBody := f.request("HEAD", "/api/v1/capabilities", nil, nil)
	want(t, status, 200, headBody)
	status, _, renewBody := f.request("POST", "/api/v1/versions/"+version.ID+"/render-sessions/"+opened.SessionID+"/renew", bytes.NewReader([]byte(`{}`)), map[string]string{"Content-Type": "application/json"})
	want(t, status, 200, renewBody)

	status, _, sessBody = f.request("GET", "/api/v1/session", nil, nil)
	want(t, status, 200, sessBody)
	afterPassive := decoded[map[string]any](t, sessBody)
	Expect(afterPassive["last_seen_at"]).To(Equal(beforeLastSeen))
	Expect(afterPassive["revision"]).To(Equal(beforeRevision))

	// Advance another 1s and execute active owner reads (documents + attachment download): LastSeenAt and revision advance.
	now.Add(int64(time.Second))
	status, _, docBody := f.request("GET", "/api/v1/documents", nil, nil)
	want(t, status, 200, docBody)
	status, _, sessBody = f.request("GET", "/api/v1/session", nil, nil)
	want(t, status, 200, sessBody)
	afterDoc := decoded[map[string]any](t, sessBody)
	Expect(afterDoc["last_seen_at"]).NotTo(Equal(beforeLastSeen))
	Expect(afterDoc["revision"].(float64)).To(BeNumerically(">", beforeRevision.(float64)))

	now.Add(int64(time.Second))
	status, _, fileBody := f.request("GET", "/api/v1/versions/"+version.ID+"/file?path=hello.html", nil, nil)
	want(t, status, 200, fileBody)
	status, _, sessBody = f.request("GET", "/api/v1/session", nil, nil)
	want(t, status, 200, sessBody)
	afterFile := decoded[map[string]any](t, sessBody)
	Expect(afterFile["last_seen_at"]).NotTo(Equal(afterDoc["last_seen_at"]))
	Expect(afterFile["revision"].(float64)).To(BeNumerically(">", afterDoc["revision"].(float64)))

	// Passive capabilities and render-session renew at +2s keep the session alive only within the 3s idle window, without resetting LastSeenAt.
	now.Add(int64(2 * time.Second))
	status, _, capBody = f.request("GET", "/api/v1/capabilities", nil, nil)
	want(t, status, 200, capBody)
	status, _, renewBody = f.request("POST", "/api/v1/versions/"+version.ID+"/render-sessions/"+opened.SessionID+"/renew", bytes.NewReader([]byte(`{}`)), map[string]string{"Content-Type": "application/json"})
	want(t, status, 200, renewBody)

	// Advance +2s more (total 4s > 3s idle limit since last active touch): passive and active routes fail with 401 SESSION_EXPIRED and cannot revive the credential.
	now.Add(int64(2 * time.Second))
	status, _, expCap := f.request("GET", "/api/v1/capabilities", nil, nil)
	Expect(status).To(Equal(401))
	Expect(string(expCap)).To(ContainSubstring(`"SESSION_EXPIRED"`))
	status, _, expRenew := f.request("POST", "/api/v1/versions/"+version.ID+"/render-sessions/"+opened.SessionID+"/renew", bytes.NewReader([]byte(`{}`)), map[string]string{"Content-Type": "application/json"})
	Expect(status).To(Equal(401))
	Expect(string(expRenew)).To(ContainSubstring(`"SESSION_EXPIRED"`))
	status, _, expDoc := f.request("GET", "/api/v1/documents", nil, nil)
	Expect(status).To(Equal(401))
	Expect(string(expDoc)).To(ContainSubstring(`"SESSION_EXPIRED"`))
})

type postCommitGuardStore struct {
	app.Store
	armPostCommitGuardFailure atomic.Bool
	failNextAuthWrite         atomic.Bool
}

type authGuardInterceptStore struct {
	*postCommitGuardStore
}

func (s *postCommitGuardStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	err := s.Store.Write(ctx, fn)
	if err == nil && s.armPostCommitGuardFailure.CompareAndSwap(true, false) {
		s.failNextAuthWrite.Store(true)
	}
	return err
}

func (s *authGuardInterceptStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	if s.failNextAuthWrite.CompareAndSwap(true, false) {
		return errors.New("simulated post-commit Auth.Guard store failure")
	}
	return s.Store.Write(ctx, fn)
}

type configAndQueryRoutes struct {
	config  *httpconfiguration.Handler
	queries *Handler
	imports http.Handler
}

func (m configAndQueryRoutes) Handles(r *http.Request) bool {
	return m.config.Handles(r) || m.queries.Handles(r) || m.imports.(interface{ Handles(*http.Request) bool }).Handles(r)
}

func (m configAndQueryRoutes) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case m.config.Handles(r):
		m.config.ServeHTTP(w, r)
	case m.queries.Handles(r):
		m.queries.ServeHTTP(w, r)
	default:
		m.imports.ServeHTTP(w, r)
	}
}

var _ = It("TestPolicyCommitDurableBeforePostCommitGuard503And401ReconcileViaOperationReceipt", Label("integration"), func() {
	t := GinkgoT()
	f := newFixture(t)
	var now atomic.Int64
	now.Store(time.Now().UnixNano())
	f.auth.Now = func() time.Time { return time.Unix(0, now.Load()) }

	intercept := &postCommitGuardStore{Store: f.store}
	f.auth.Store = &authGuardInterceptStore{postCommitGuardStore: intercept}
	cfgService := appconfiguration.New(intercept, f.auth, nil)
	cfgService.Now = f.auth.Now

	origin := f.server.URL
	host := strings.TrimPrefix(origin, "http://")
	handler, err := httpauth.New(
		f.auth,
		httpauth.Policy{Hosts: []string{host}, Origins: []string{origin}},
		configAndQueryRoutes{
			config:  httpconfiguration.New(cfgService),
			queries: New(f.query, nil, nil),
			imports: memImportsHandler(f.imports),
		},
	)
	Expect(err).NotTo(HaveOccurred())
	f.server.SetHandler(handler)

	// 1. Create a security policy plan (revision 1 -> session_idle_seconds: 300).
	plan1Body := map[string]any{
		"scope":                    map[string]any{"kind": "library"},
		"expected_config_revision": 1,
		"changes": map[string]any{
			"security": map[string]any{
				"remember_device_default":  false,
				"session_idle_seconds":     300,
				"session_absolute_seconds": nil,
			},
		},
	}
	plan1Raw, err := json.Marshal(plan1Body)
	Expect(err).NotTo(HaveOccurred())
	status, _, plan1Resp := f.request("POST", "/api/v1/configuration/plans", bytes.NewReader(plan1Raw), map[string]string{
		"Content-Type":    "application/json",
		"Idempotency-Key": id(t),
	})
	want(t, status, 200, plan1Resp)
	plan1 := decoded[struct {
		PlanID             string `json:"plan_id"`
		BaseConfigRevision int64  `json:"base_config_revision"`
	}](t, plan1Resp)
	Expect(plan1.PlanID).NotTo(BeEmpty())
	Expect(plan1.BaseConfigRevision).To(Equal(int64(1)))

	// Arm a single store failure on the post-commit Auth.Guard right after
	// Commit's durable SetConfiguration + CompleteOperation transaction commits.
	intercept.armPostCommitGuardFailure.Store(true)
	commit1Raw, err := json.Marshal(map[string]any{
		"expected_config_revision": 1,
		"confirmed":                true,
	})
	Expect(err).NotTo(HaveOccurred())
	status, _, commit1Resp := f.request("POST", "/api/v1/configuration/plans/"+plan1.PlanID+"/commit", bytes.NewReader(commit1Raw), map[string]string{
		"Content-Type":    "application/json",
		"Idempotency-Key": plan1.PlanID,
	})
	Expect(status).To(Equal(503), string(commit1Resp))
	Expect(string(commit1Resp)).To(ContainSubstring(`"code":"SERVICE_RECOVERING"`))
	Expect(string(commit1Resp)).To(ContainSubstring(`"retryable":true`))

	// The session remains valid (503 is not auth loss), the policy is durably
	// committed at revision 2 in SQLite, and GET /api/v1/operations/{plan_id}
	// returns the completed 200 receipt with the same token and no duplicate POST.
	status, _, sessCheck := f.request("GET", "/api/v1/session", nil, nil)
	want(t, status, 200, sessCheck)

	status, _, op1Resp := f.request("GET", "/api/v1/operations/"+plan1.PlanID, nil, nil)
	want(t, status, 200, op1Resp)
	op1 := decoded[struct {
		OperationID    string `json:"operation_id"`
		State          string `json:"state"`
		OriginalStatus int    `json:"original_status"`
		ResultMetadata struct {
			PlanID         string `json:"plan_id"`
			ConfigRevision int64  `json:"config_revision"`
		} `json:"result_metadata"`
	}](t, op1Resp)
	Expect(op1.OperationID).To(Equal(plan1.PlanID))
	Expect(op1.State).To(Equal("completed"))
	Expect(op1.OriginalStatus).To(Equal(200))
	Expect(op1.ResultMetadata.PlanID).To(Equal(plan1.PlanID))
	Expect(op1.ResultMetadata.ConfigRevision).To(Equal(int64(2)))

	status, _, cfgAfter1 := f.request("GET", "/api/v1/configuration", nil, nil)
	want(t, status, 200, cfgAfter1)
	Expect(string(cfgAfter1)).To(ContainSubstring(`"config_revision":2`))
	Expect(string(cfgAfter1)).To(ContainSubstring(`"session_idle_seconds":300`))

	// 2. Advance clock by 2s so the current session is 2s old, then commit a plan
	// setting session_absolute_seconds: 1. Commit durably writes revision 3 and
	// completes the operation receipt under the pre-commit policy, and the final
	// Auth.Guard immediately expires the committing session with 401 SESSION_EXPIRED.
	now.Add(int64(2 * time.Second))
	plan2Body := map[string]any{
		"scope":                    map[string]any{"kind": "library"},
		"expected_config_revision": 2,
		"changes": map[string]any{
			"security": map[string]any{
				"remember_device_default":  false,
				"session_idle_seconds":     300,
				"session_absolute_seconds": 1,
			},
		},
	}
	plan2Raw, err := json.Marshal(plan2Body)
	Expect(err).NotTo(HaveOccurred())
	status, _, plan2Resp := f.request("POST", "/api/v1/configuration/plans", bytes.NewReader(plan2Raw), map[string]string{
		"Content-Type":    "application/json",
		"Idempotency-Key": id(t),
	})
	want(t, status, 200, plan2Resp)
	plan2 := decoded[struct {
		PlanID             string `json:"plan_id"`
		BaseConfigRevision int64  `json:"base_config_revision"`
	}](t, plan2Resp)
	Expect(plan2.PlanID).NotTo(BeEmpty())
	Expect(plan2.BaseConfigRevision).To(Equal(int64(2)))

	commit2Raw, err := json.Marshal(map[string]any{
		"expected_config_revision": 2,
		"confirmed":                true,
	})
	Expect(err).NotTo(HaveOccurred())
	status, _, commit2Resp := f.request("POST", "/api/v1/configuration/plans/"+plan2.PlanID+"/commit", bytes.NewReader(commit2Raw), map[string]string{
		"Content-Type":    "application/json",
		"Idempotency-Key": plan2.PlanID,
	})
	Expect(status).To(Equal(401), string(commit2Resp))
	Expect(string(commit2Resp)).To(ContainSubstring(`"code":"SESSION_EXPIRED"`))

	// The old session token is now expired.
	status, _, oldSessResp := f.request("GET", "/api/v1/session", nil, nil)
	Expect(status).To(Equal(401))
	Expect(string(oldSessResp)).To(ContainSubstring(`"SESSION_EXPIRED"`))

	// Issue a replacement same-owner session at current clock (age 0s < 1s) and
	// reconcile the original operation receipt via GET /api/v1/operations/{plan_id}.
	replacementPair, err := f.auth.CreatePairing(context.Background(), f.server.URL, "replacement owner", "query-fixture")
	Expect(err).NotTo(HaveOccurred())
	_, err = f.auth.BootstrapDecide(context.Background(), domain.PairingDecision{
		ID:          replacementPair.ID,
		Code:        replacementPair.Code,
		Origin:      replacementPair.Origin,
		ETag:        replacementPair.ETag,
		OperationID: id(t),
		Action:      "approve",
	})
	Expect(err).NotTo(HaveOccurred())
	replacementPoll, err := f.auth.Poll(context.Background(), replacementPair.ID, replacementPair.PollingSecret, replacementPair.Origin)
	Expect(err).NotTo(HaveOccurred())
	f.token = replacementPoll.Token

	status, _, op2Resp := f.request("GET", "/api/v1/operations/"+plan2.PlanID, nil, nil)
	want(t, status, 200, op2Resp)
	op2 := decoded[struct {
		OperationID    string `json:"operation_id"`
		State          string `json:"state"`
		OriginalStatus int    `json:"original_status"`
		ResultMetadata struct {
			PlanID         string `json:"plan_id"`
			ConfigRevision int64  `json:"config_revision"`
		} `json:"result_metadata"`
	}](t, op2Resp)
	Expect(op2.OperationID).To(Equal(plan2.PlanID))
	Expect(op2.State).To(Equal("completed"))
	Expect(op2.OriginalStatus).To(Equal(200))
	Expect(op2.ResultMetadata.PlanID).To(Equal(plan2.PlanID))
	Expect(op2.ResultMetadata.ConfigRevision).To(Equal(int64(3)))

	status, _, cfgAfter2 := f.request("GET", "/api/v1/configuration", nil, nil)
	want(t, status, 200, cfgAfter2)
	Expect(string(cfgAfter2)).To(ContainSubstring(`"config_revision":3`))
	Expect(string(cfgAfter2)).To(ContainSubstring(`"session_absolute_seconds":1`))
})

var _ = It("TestV1PassiveReadHeaderPreservesIdleAndRejectsInvalidUsage", Label("integration"), func() {
	t := GinkgoT()
	f := newFixture(t)
	now := time.Now().UTC().Truncate(time.Second)
	f.auth.Now = func() time.Time { return now }

	status, _, sessBeforeRaw := f.request("GET", "/api/v1/session", nil, nil)
	want(t, status, 200, sessBeforeRaw)
	sessBefore := decoded[domain.Session](t, sessBeforeRaw)

	now = now.Add(45 * time.Second)
	status, _, projRaw := f.request("GET", "/api/v1/projects", nil, map[string]string{"Haeryong-Passive-Read": "1"})
	want(t, status, 200, projRaw)
	status, _, _ = f.request("HEAD", "/api/v1/projects", nil, map[string]string{"Haeryong-Passive-Read": "1"})
	Expect(status).To(Equal(200))

	status, _, badValRaw := f.request("GET", "/api/v1/projects", nil, map[string]string{"Haeryong-Passive-Read": "0"})
	Expect(status).To(Equal(400), string(badValRaw))
	Expect(string(badValRaw)).To(ContainSubstring(`"INVALID_REQUEST"`))

	status, _, badMethodRaw := f.request("POST", "/api/v1/projects", strings.NewReader(`{"name":"x"}`), map[string]string{
		"Content-Type":          "application/json",
		"Idempotency-Key":       id(t),
		"Haeryong-Passive-Read": "1",
	})
	Expect(status).To(Equal(400), string(badMethodRaw))
	Expect(string(badMethodRaw)).To(ContainSubstring(`"INVALID_REQUEST"`))

	status, _, sessAfterRaw := f.request("GET", "/api/v1/session", nil, map[string]string{"Haeryong-Passive-Read": "1"})
	want(t, status, 200, sessAfterRaw)
	sessAfter := decoded[domain.Session](t, sessAfterRaw)
	Expect(sessAfter.LastSeenAt).To(Equal(sessBefore.LastSeenAt))
})
