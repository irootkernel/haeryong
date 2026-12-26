package renderer_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"golang.org/x/net/html"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	httprenderer "haeryong.local/haeryong/internal/adapters/http/renderer"
	httpv1 "haeryong.local/haeryong/internal/adapters/http/v1"
	"haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/auth/authtest"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/render"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

var ctx = context.Background()

func key() string {
	id, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	return id
}

type delivery struct {
	VersionID      string `json:"version_id"`
	ID             string `json:"session_id"`
	Delivery       string `json:"delivery"`
	State          string `json:"state"`
	ContentBaseURL string `json:"content_base_url"`
	EntryURL       string `json:"entry_url"`
	ExpiresAt      string `json:"expires_at"`
	RenewURL       string `json:"renew_url"`
	CloseURL       string `json:"close_url"`
	RenderOrigin   string `json:"render_origin"`
}

// Fault injection wraps only the real store's transaction entrance.
type faultStore struct {
	app.Store
	fail atomic.Bool
	gate atomic.Pointer[writeGate]
}

type writeGate struct {
	entered, resume chan struct{}
	once, released  sync.Once
}

func (g *writeGate) release() { g.released.Do(func() { close(g.resume) }) }

func (s *faultStore) Write(c context.Context, f func(app.WriteTx) error) error {
	if s.fail.Load() {
		return errors.New("temporary fixture store outage")
	}
	if gate := s.gate.Load(); gate != nil {
		gate.once.Do(func() { close(gate.entered) })
		select {
		case <-gate.resume:
		case <-c.Done():
			return c.Err()
		}
	}
	return s.Store.Write(c, f)
}

type fixture struct {
	store                    *storagetest.MemoryStore
	control                  *faultStore
	auth                     *auth.Service
	coreAuth                 *auth.Service
	core                     *render.Service
	handler                  *httprenderer.Handler
	server                   *http.Server
	listener                 *memnet.PipeListener
	token, version, document string
	now                      atomic.Int64
	client                   *http.Client
	bytes                    query.Bytes
	redirectBase             string
	allowedHosts             []string
}

func newFixture() *fixture {
	GinkgoHelper()
	f := &fixture{
		store:        storagetest.New(),
		redirectBase: "http://127.0.0.1:9270",
		allowedHosts: []string{"127.0.0.1:9270"},
	}
	f.auth = auth.New(f.store)
	poll, err := authtest.IssueOwner(ctx, f.auth, "http://127.0.0.1:9270", "renderer fixture")
	Expect(err).NotTo(HaveOccurred())
	f.token = poll.Token
	health, err := f.store.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	imports := importer.New(f.store, f.auth, f.store, staging.New())
	target, err := json.Marshal(map[string]any{"project_id": health.Library.UnfiledProjectID, "document_id": nil})
	Expect(err).NotTo(HaveOccurred())
	r, err := imports.Create(ctx, f.token, key(), importer.CreateRequest{Purpose: "result", InputMode: "directory", Target: target})
	Expect(err).NotTo(HaveOccurred())
	var upload struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &upload)).To(Succeed())
	var ack importer.ChunkResult
	for name, body := range map[string]string{
		"hello.html":           "<!doctype html><html><head id='authored'><title>Reader</title></head><body>한글<script>window.useful = true</script></body></html>",
		"pages/café.html":      "<!doctype html><head></head><body>nested</body>",
		"diagram.svg":          `<svg xmlns="http://www.w3.org/2000/svg"><script>window.svgRan=true</script></svg>`,
		"doc.xhtml":            `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head></head><body>xhtml</body></html>`,
		"data.xml":             `<?xml version="1.0"?><root><item>xml</item></root>`,
		"api/sample.json":      `{"authored":true}`,
		"__haeryong/loader.js": "/* authored loader filename */",
		"legacy.css":           "@charset \"windows-1252\"; body::after { content: 'caf\xe9'; }",
		"legacy.js":            "window.legacy='caf\xe9';",
		"empty.bin":            "",
		"large.bin":            strings.Repeat("0123456789abcdef", 16384),
		"tricky/dir/pa\tge\rge\nna\u00efme \"q\"<&>.html": "<!doctype html><head></head><body>tricky html</body>",
		"adjacent/crlf\r\npage.html":                      "<!doctype html><head></head><body>adjacent crlf identity</body>",
		"tricky/data/pa+th%20name&q=1;z=?.json":           `{"path":"header identity"}`,
		"tricky/spa ce/uni \u2603 and \ud55c\uae00.bin":   "plain-bytes",
	} {
		sum := sha256.Sum256([]byte(body))
		size := int64(len(body))
		ack, err = imports.Put(ctx, f.token, upload.ID, importer.Chunk{Path: name, Kind: "file", Hash: hex.EncodeToString(sum[:]), Length: &size, Final: true}, strings.NewReader(body))
		Expect(err).NotTo(HaveOccurred())
	}
	ack, err = imports.Put(ctx, f.token, upload.ID, importer.Chunk{Path: "alias.html", Kind: "symlink", LinkTarget: "hello.html"}, strings.NewReader(`{"link_target":"hello.html"}`))
	Expect(err).NotTo(HaveOccurred())
	ack, err = imports.Put(ctx, f.token, upload.ID, importer.Chunk{Path: "alias", Kind: "symlink", LinkTarget: "hello.html"}, strings.NewReader(`{"link_target":"hello.html"}`))
	Expect(err).NotTo(HaveOccurred())
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, err = imports.Complete(ctx, f.token, upload.ID, key(), cp)
	Expect(err).NotTo(HaveOccurred())
	var job struct {
		ID string `json:"job_id"`
	}
	Expect(json.Unmarshal(r.Body, &job)).To(Succeed())
	Expect(imports.Process(ctx, job.ID)).To(Succeed())
	r, err = imports.Import(ctx, f.token, key(), importer.ImportRequest{UploadID: upload.ID, DocumentPresent: true, VersionID: key()})
	Expect(err).NotTo(HaveOccurred())
	Expect(json.Unmarshal(r.Body, &job)).To(Succeed())
	Expect(imports.Process(ctx, job.ID)).To(Succeed())
	finished, err := f.store.Job(ctx, job.ID)
	Expect(err).NotTo(HaveOccurred())
	var published struct {
		Document string `json:"document_id"`
		Version  string `json:"version_id"`
	}
	Expect(json.Unmarshal(finished.Result, &published)).To(Succeed())
	f.document, f.version = published.Document, published.Version
	f.control = &faultStore{Store: f.store}
	f.bytes = f.store
	f.now.Store(time.Now().UnixNano())
	f.start()
	return f
}

func (f *fixture) start() {
	if f.server != nil {
		_ = f.server.Close()
		f.server = nil
	}
	if f.listener != nil {
		_ = f.listener.Close()
		f.listener = nil
	}
	f.coreAuth = auth.New(f.control)
	core, err := render.New(f.control, f.coreAuth, f.bytes, render.Options{
		Lease:            time.Minute,
		Now:              func() time.Time { return time.Unix(0, f.now.Load()) },
		ManagementOrigin: func() string { return f.redirectBase },
	})
	Expect(err).NotTo(HaveOccurred())
	f.core = core
	f.handler = &httprenderer.Handler{
		Core:         core,
		AllowedHosts: func() []string { return f.allowedHosts },
	}
	ln := memnet.NewPipeListenerWithAddr("tcp", "127.0.0.1:9270")
	srv := &http.Server{Handler: f.handler}
	f.listener = ln
	f.server = srv
	go func(s *http.Server, l *memnet.PipeListener) { _ = s.Serve(l) }(srv, ln)
	client := &http.Client{
		Transport: &http.Transport{DialContext: ln.DialContext},
		Timeout:   5 * time.Second,
	}
	f.client = client
	DeferCleanup(func() {
		client.CloseIdleConnections()
		_ = srv.Close()
		_ = ln.Close()
		Expect(core.Shutdown()).To(Succeed())
	})
}

func (f *fixture) open() delivery {
	GinkgoHelper()
	operation := key()
	r, err := f.core.Open(ctx, f.token, operation, f.version)
	Expect(err).NotTo(HaveOccurred())
	Expect(r.Status).To(Equal(http.StatusCreated))
	var d delivery
	Expect(json.Unmarshal(r.Body, &d)).To(Succeed())
	Expect(d.Delivery).To(Equal(render.DeliverySinglePortOpaqueSandbox))
	Expect(d.ContentBaseURL).To(HavePrefix("/r/"))
	Expect(d.EntryURL).To(Equal(d.ContentBaseURL))

	// F1: same-key replay returns non-secret metadata only and omits raw capability token.
	replay, err := f.core.Open(ctx, f.token, operation, f.version)
	Expect(err).NotTo(HaveOccurred())
	var replayed delivery
	Expect(json.Unmarshal(replay.Body, &replayed)).To(Succeed())
	Expect(replayed.ID).To(Equal(d.ID))
	Expect(replayed.Delivery).To(Equal(render.DeliverySinglePortOpaqueSandbox))
	Expect(replayed.ContentBaseURL).To(BeEmpty())
	Expect(replayed.EntryURL).To(BeEmpty())
	Expect(string(replay.Body)).NotTo(ContainSubstring(d.ContentBaseURL))
	return d
}

func (f *fixture) getPath(fullPath string, headers map[string]string) (*http.Response, []byte) {
	GinkgoHelper()
	r, err := http.NewRequest(http.MethodGet, f.redirectBase+fullPath, nil)
	Expect(err).NotTo(HaveOccurred())
	for name, value := range headers {
		r.Header.Set(name, value)
	}
	response, err := f.client.Do(r)
	Expect(err).NotTo(HaveOccurred())
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	Expect(err).NotTo(HaveOccurred())
	return response, body
}

func (f *fixture) get(d delivery, rel string, headers map[string]string) (*http.Response, []byte) {
	GinkgoHelper()
	rel = strings.TrimPrefix(rel, "/")
	hdrs := map[string]string{"Sec-Fetch-Dest": "iframe", "Sec-Fetch-Mode": "navigate"}
	for k, v := range headers {
		hdrs[k] = v
	}
	return f.getPath(d.ContentBaseURL+rel, hdrs)
}

func (f *fixture) lifecycle(value string) {
	Expect(f.store.SetDocumentLifecycle(f.document, value)).To(BeTrue())
}

var _ = It("round-trips an adjacent-CRLF page identity through the real socket and parser", Label("integration"), func() {
	f := newFixture()
	d := f.open()
	page := "adjacent/crlf\r\npage.html"
	target := (&url.URL{Path: page}).EscapedPath()
	response, body := f.get(d, target, nil)
	Expect(response.StatusCode).To(Equal(200))
	parsed, err := html.Parse(bytes.NewReader(body))
	Expect(err).NotTo(HaveOccurred())
	var found string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "script" {
			for _, attr := range n.Attr {
				if attr.Key == "data-haeryong-page" {
					found = attr.Val
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(parsed)
	decoded, err := url.PathUnescape(found)
	Expect(err).NotTo(HaveOccurred())
	Expect(decoded).To(Equal(page), "real socket/parser normalized the adjacent CRLF page identity")
})

var _ = It("delivers verified pages, executable formats with response CSP, ranges, loader, and authored filenames", Label("integration"), func() {
	f := newFixture()
	d := f.open()
	response, whole := f.get(d, "hello.html", nil)
	Expect(response.StatusCode).To(Equal(200))
	Expect(string(whole)).To(ContainSubstring("<head id='authored'><script "))
	Expect(string(whole)).To(ContainSubstring(`data-haeryong-session="` + d.ID + `"`))
	Expect(string(whole)).To(ContainSubstring("window.useful = true"))
	csp := response.Header.Get("Content-Security-Policy")
	Expect(csp).To(ContainSubstring("sandbox allow-scripts allow-forms allow-popups"))
	Expect(csp).To(ContainSubstring("frame-ancestors 'self'"))
	Expect(csp).NotTo(ContainSubstring("allow-same-origin"))
	Expect(csp).NotTo(ContainSubstring("allow-popups-to-escape-sandbox"))
	Expect(csp).NotTo(ContainSubstring(render.CompanionUIOrigin))
	Expect(response.Header.Get("Cache-Control")).To(Equal("no-store"))
	Expect(response.Header.Get("X-Content-Type-Options")).To(Equal("nosniff"))
	Expect(response.Header.Get("Referrer-Policy")).To(Equal("no-referrer"))
	Expect(response.Header.Get("Access-Control-Allow-Origin")).To(Equal("*"))
	Expect(response.Header.Get("Access-Control-Allow-Credentials")).To(BeEmpty())

	// Executable non-HTML formats (SVG, XHTML, XML) also receive response-level opaque-sandbox CSP.
	for _, execFile := range []string{"diagram.svg", "doc.xhtml", "data.xml"} {
		r, _ := f.get(d, execFile, map[string]string{"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "cors"})
		Expect(r.StatusCode).To(Equal(200), execFile)
		execCSP := r.Header.Get("Content-Security-Policy")
		Expect(execCSP).To(ContainSubstring("sandbox allow-scripts allow-forms allow-popups"), execFile)
		Expect(execCSP).NotTo(ContainSubstring("allow-same-origin"), execFile)
	}

	etag := response.Header.Get("ETag")
	Expect(etag).To(HavePrefix(`"hyr-`))
	Expect(response.Header.Get("Haeryong-Content-Digest")).NotTo(BeEmpty())
	response, part := f.get(d, "hello.html", map[string]string{"Range": "bytes=12-45", "If-Range": etag})
	Expect(response.StatusCode).To(Equal(206))
	Expect(part).To(Equal(whole[12:46]))
	response, part = f.get(d, "hello.html", map[string]string{"If-None-Match": etag})
	Expect(response.StatusCode).To(Equal(304))
	Expect(part).To(BeEmpty())
	response, part = f.get(d, "api/sample.json", nil)
	Expect(response.StatusCode).To(Equal(200))
	Expect(string(part)).To(Equal(`{"authored":true}`))

	// Authored __haeryong/loader.js inside /r/{token}/ serves authored bytes, while root /__haeryong/loader.js serves daemon loader.
	response, part = f.get(d, "__haeryong/loader.js", nil)
	Expect(response.StatusCode).To(Equal(200))
	Expect(string(part)).To(Equal("/* authored loader filename */"))
	response, part = f.getPath("/__haeryong/loader.js?"+render.LoaderQuery, nil)
	Expect(response.StatusCode).To(Equal(200))
	Expect(string(part)).To(ContainSubstring("context.transfer.begin"))
	Expect(response.Header.Get("Access-Control-Allow-Origin")).To(Equal("*"))
	Expect(response.Header.Get("Access-Control-Allow-Credentials")).To(BeEmpty())

	response, _ = f.get(d, "empty.bin", map[string]string{"Range": "bytes=0-0"})
	Expect(response.StatusCode).To(Equal(416))
	Expect(response.Header.Get("Content-Range")).To(Equal("bytes */0"))
	response, part = f.get(d, "alias.html", nil)
	Expect(response.StatusCode).To(Equal(200))
	Expect(string(part)).To(ContainSubstring(`data-haeryong-page="hello.html"`))
	response, part = f.get(d, "alias", nil)
	Expect(response.StatusCode).To(Equal(200))
	Expect(part).To(Equal(whole), "suffix-less navigation keeps the canonical HTML derivative byte-identical")
})

var _ = It("T-015-03-01 refuses former Companion origins on renderer handoff and never emits 9271 in frame-ancestors", Label("integration"), func() {
	f := newFixture()
	// Retired Companion origins are refused directly at render.Service open/renew.
	for _, retired := range []string{
		render.CompanionUIOrigin,
		"http://localhost:9271",
		"wails://wails.localhost",
		"http://wails.localhost",
	} {
		_, err := f.core.OpenWithIngress(ctx, f.token, key(), f.version, render.Ingress{ParentOrigin: retired})
		Expect(err).To(MatchError(&render.Error{Reason: render.ReasonHandoffOrigin}), retired)
	}

	// Ordinary local session omits 9271 in CSP.
	ordinary := f.open()
	resp, _ := f.get(ordinary, "hello.html", nil)
	Expect(resp.StatusCode).To(Equal(200))
	Expect(resp.Header.Get("Content-Security-Policy")).NotTo(ContainSubstring(render.CompanionUIOrigin))

	// Installed old Companion presenting Haeryong-Companion-Origin (both headerless local and browser-origin spoof) is rejected 403.
	lazy := render.NewLazy(func() (*render.Service, error) { return f.core, nil })
	v1 := httpv1.New(query.New(f.store, f.auth, f.store), lazy, func() (string, string) { return f.redirectBase, "" })
	for _, originHeader := range []string{"", f.redirectBase, render.CompanionUIOrigin, "wails://wails.localhost"} {
		req := httptest.NewRequest(http.MethodPost, f.redirectBase+"/api/v1/versions/"+f.version+"/render-sessions", strings.NewReader("{}"))
		req.Host = "127.0.0.1:9270"
		req.Header.Set("Authorization", "Bearer "+f.token)
		req.Header.Set("Idempotency-Key", key())
		if originHeader != "" {
			req.Header.Set("Origin", originHeader)
		}
		req.Header.Set("Haeryong-Companion-Origin", render.CompanionUIOrigin)
		w := httptest.NewRecorder()
		v1.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusForbidden), "origin="+originHeader)
	}
})

var _ = It("preserves active progress across transient store errors and permanently retires expired tokens", Label("integration"), func() {
	f := newFixture()
	d := f.open()
	for range 3 {
		f.now.Add(int64(45 * time.Second))
		response, _ := f.get(d, "hello.html", nil)
		Expect(response.StatusCode).To(Equal(200))
	}
	f.control.fail.Store(true)
	response, _ := f.get(d, "hello.html", nil)
	Expect(response.StatusCode).To(Equal(503))
	f.control.fail.Store(false)
	f.now.Add(int64(61 * time.Second))
	response, _ = f.get(d, "hello.html", nil)
	Expect(response.StatusCode).To(Equal(403))
	// Case 5: expired token cannot be reactivated by Renew.
	_, err := f.core.Renew(ctx, f.token, f.version, d.ID)
	Expect(err).To(HaveOccurred())
	// Fresh Open creates a new working capability token.
	d2 := f.open()
	response, _ = f.get(d2, "hello.html", nil)
	Expect(response.StatusCode).To(Equal(200))
})

var _ = It("allows terminal close after trash and invalidates prior capability tokens across restart", Label("integration"), func() {
	f := newFixture()
	d := f.open()
	response, _ := f.get(d, "hello.html", nil)
	Expect(response.StatusCode).To(Equal(200))
	f.lifecycle("trash")
	_, err := f.core.Close(ctx, f.token, f.version, d.ID)
	Expect(err).NotTo(HaveOccurred())
	f.lifecycle("active")
	response, _ = f.get(d, "hello.html", nil)
	Expect(response.StatusCode).To(Equal(403))
	Expect(f.core.Shutdown()).To(Succeed())
	f.start()
	next := f.open()
	Expect(next.ID).NotTo(Equal(d.ID))
	Expect(next.ContentBaseURL).NotTo(Equal(d.ContentBaseURL))
	// Prior token stays dead after restart.
	response, _ = f.get(d, "hello.html", nil)
	Expect(response.StatusCode).To(Equal(403))
	response, _ = f.get(next, "hello.html", nil)
	Expect(response.StatusCode).To(Equal(200))
})

type observedBytes struct {
	query.Bytes
	wrap func(context.Context, io.ReadSeeker) io.ReadSeeker
}

func (b observedBytes) Read(ctx context.Context, object domain.Object, pin domain.Pin, consume func(io.ReadSeeker) error) error {
	return b.Bytes.Read(ctx, object, pin, func(reader io.ReadSeeker) error { return consume(b.wrap(ctx, reader)) })
}

type timedRead struct {
	io.ReadSeeker
	now *atomic.Int64
}

func (r timedRead) Read(out []byte) (int, error) {
	r.now.Add(int64(45 * time.Second))
	return r.ReadSeeker.Read(out)
}

var _ = It("keeps one progressing HTTP response alive beyond its initial lease", Label("integration"), func() {
	f := newFixture()
	Expect(f.core.Shutdown()).To(Succeed())
	f.bytes = observedBytes{Bytes: f.store, wrap: func(_ context.Context, r io.ReadSeeker) io.ReadSeeker { return timedRead{ReadSeeker: r, now: &f.now} }}
	f.start()
	d := f.open()
	started := f.now.Load()
	response, body := f.get(d, "large.bin", nil)
	Expect(response.StatusCode).To(Equal(200))
	Expect(string(body)).To(Equal(strings.Repeat("0123456789abcdef", 16384)))
	Expect(time.Duration(f.now.Load() - started)).To(BeNumerically(">", time.Minute))
})

type blockedRead struct {
	io.ReadSeeker
	ctx      context.Context
	entered  chan struct{}
	once     *sync.Once
	canceled chan struct{}
	release  <-chan struct{}
}

func (r blockedRead) Read(out []byte) (int, error) {
	r.once.Do(func() { close(r.entered) })
	<-r.ctx.Done()
	if r.canceled != nil {
		close(r.canceled)
	}
	if r.release != nil {
		<-r.release
	}
	return 0, r.ctx.Err()
}

var _ = It("rejects corrupted HTML before delivering authored bytes or a success validator", Label("integration"), func() {
	f := newFixture()
	d := f.open()
	content, err := f.core.ResolveVersionContent(ctx, f.version, "hello.html")
	Expect(err).NotTo(HaveOccurred())
	f.store.CorruptObject(content.Hash, []byte(strings.Repeat("x", int(content.Size))))
	response, body := f.get(d, "hello.html", nil)
	Expect(response.StatusCode).To(Equal(503))
	Expect(string(body)).To(ContainSubstring("content integrity"))
	Expect(string(body)).NotTo(ContainSubstring("window.useful"))
	Expect(response.Header.Get("ETag")).To(BeEmpty())
	Expect(response.Header.Get("Haeryong-Content-Digest")).To(BeEmpty())
})

var _ = It("rejects hidden delivery renewal without logging out its valid owner and keeps closed sessions terminal", Label("integration"), func() {
	f := newFixture()
	d := f.open()
	lazy := render.NewLazy(func() (*render.Service, error) { return f.core, nil })
	handler := httpv1.New(query.New(f.store, f.auth, f.store), lazy, nil)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+f.token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	base := "/api/v1/versions/" + f.version + "/render-sessions/" + d.ID
	f.lifecycle("trash")
	denied := request("POST", base+"/renew", "{}")
	Expect(denied.Code).To(Equal(409))
	var response struct {
		Error struct {
			Code      string         `json:"code"`
			Retryable bool           `json:"retryable"`
			Details   map[string]any `json:"details"`
		} `json:"error"`
	}
	Expect(json.Unmarshal(denied.Body.Bytes(), &response)).To(Succeed())
	Expect(response.Error.Code).To(Equal("INVALID_TRANSITION"))
	Expect(response.Error.Retryable).To(BeFalse())
	Expect(response.Error.Details["reason"]).To(Equal(render.ReasonDeniedDelivery))
	Expect(request("GET", "/api/v1/capabilities", "").Code).To(Equal(200))
	f.lifecycle("active")
	closed := request("POST", base+"/renew", "")
	Expect(closed.Code).To(Equal(409))
	Expect(json.Unmarshal(closed.Body.Bytes(), &response)).To(Succeed())
	Expect(response.Error.Details["reason"]).To(Equal(render.ReasonClosedSession))
	Expect(request("POST", base+"/close", "{}").Code).To(Equal(204))
	Expect(request("POST", base+"/close", "").Code).To(Equal(204))
})

var _ = It("validates empty render control and operation key before constructing a renderer or creating state", Label("integration"), func() {
	f := newFixture()
	calls := 0
	lazy := render.NewLazy(func() (*render.Service, error) { calls++; return f.core, nil })
	handler := httpv1.New(query.New(f.store, f.auth, f.store), lazy, nil)
	for _, body := range []string{`null`, `[]`, `{"unknown":true}`, `{} {}`, `{"secret":"ignored"}`} {
		r := httptest.NewRequest("POST", "/api/v1/versions/"+f.version+"/render-sessions", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+f.token)
		r.Header.Set("Idempotency-Key", key())
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		Expect(w.Code).To(Equal(400), body)
	}
	r := httptest.NewRequest("POST", "/api/v1/versions/"+f.version+"/render-sessions", strings.NewReader("{}"))
	r.Header.Set("Authorization", "Bearer "+f.token)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	Expect(w.Code).To(Equal(428))
	Expect(calls).To(BeZero())
})

var _ = It("joins concurrent shutdown callers until the active handler and its pin have actually drained", Label("integration"), func() {
	f := newFixture()
	Expect(f.core.Shutdown()).To(Succeed())
	entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once, releaseOnce sync.Once
	f.bytes = observedBytes{Bytes: f.store, wrap: func(c context.Context, r io.ReadSeeker) io.ReadSeeker {
		return blockedRead{ReadSeeker: r, ctx: c, entered: entered, once: &once, canceled: canceled, release: release}
	}}
	f.start()
	DeferCleanup(func() { releaseOnce.Do(func() { close(release) }) })
	d := f.open()
	requestDone := make(chan struct{})
	go func() {
		defer close(requestDone)
		r, _ := http.NewRequest("GET", f.redirectBase+d.ContentBaseURL+"large.bin", nil)
		r.Header.Set("Sec-Fetch-Dest", "empty")
		response, _ := f.client.Do(r)
		if response != nil {
			io.Copy(io.Discard, response.Body)
			response.Body.Close()
		}
	}()
	Eventually(entered, "2s").Should(BeClosed())
	first, second := make(chan error, 1), make(chan error, 1)
	go func() { first <- f.core.Shutdown() }()
	Eventually(canceled, "2s").Should(BeClosed())
	go func() { second <- f.core.Shutdown() }()
	Consistently(second, "50ms").ShouldNot(Receive())
	releaseOnce.Do(func() { close(release) })
	var err error
	Eventually(first, "2s").Should(Receive(&err))
	Expect(err).NotTo(HaveOccurred())
	Eventually(second, "2s").Should(Receive(&err))
	Expect(err).NotTo(HaveOccurred())
	Eventually(requestDone, "2s").Should(BeClosed())
})

var _ = It("round-trips exact page identity headers over a real socket for CR/LF/Unicode/reserved filenames", Label("integration"), func() {
	f := newFixture()
	d := f.open()
	cases := []struct {
		name string
		html bool
		body string
	}{
		{"tricky/dir/pa\tge\rge\nnaïme \"q\"<&>.html", true, "<!doctype html><head></head><body>tricky html</body>"},
		{"tricky/data/pa+th%20name&q=1;z=?.json", false, `{"path":"header identity"}`},
		{"tricky/spa ce/uni ☃ and 한글.bin", false, "plain-bytes"},
	}
	getRaw := func(name string) (*http.Response, []byte) {
		GinkgoHelper()
		target, err := url.Parse(f.redirectBase)
		Expect(err).NotTo(HaveOccurred())
		target.Path = d.ContentBaseURL + name
		request, err := http.NewRequest(http.MethodGet, target.String(), nil)
		Expect(err).NotTo(HaveOccurred())
		request.Header.Set("Sec-Fetch-Dest", "iframe")
		response, err := f.client.Do(request)
		Expect(err).NotTo(HaveOccurred())
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		Expect(err).NotTo(HaveOccurred())
		return response, body
	}
	for _, item := range cases {
		response, body := getRaw(item.name)
		Expect(response.StatusCode).To(Equal(200), func() string { return fmt.Sprintf("%s: HTTP %d", item.name, response.StatusCode) })
		escaped := response.Header.Get("Haeryong-Resolved-Path")
		Expect(escaped).NotTo(Equal(item.name), func() string { return item.name + ": raw path reached the wire unencoded" })
		decoded, err := url.QueryUnescape(escaped)
		Expect(err).NotTo(HaveOccurred())
		Expect(decoded).To(Equal(item.name))
		if item.html {
			pageEscaped := response.Header.Get("Haeryong-Page-Path")
			pageDecoded, err := url.QueryUnescape(pageEscaped)
			Expect(err).NotTo(HaveOccurred())
			Expect(pageDecoded).To(Equal(item.name))
			Expect(string(body)).To(ContainSubstring("tricky html"))
		} else {
			Expect(string(body)).To(Equal(item.body))
		}
	}
})

var _ = It("keeps authored CSS/classic script encoding rules and original bytes over real HTTP", Label("integration"), func() {
	f := newFixture()
	d := f.open()
	originals := map[string]string{"legacy.css": "@charset \"windows-1252\"; body::after { content: 'caf\xe9'; }", "legacy.js": "window.legacy='caf\xe9';"}
	const apiURL = "http://127.0.0.1:9270"
	apiClient := &http.Client{Transport: memnet.HandlerRoundTripper(httpv1.New(query.New(f.store, f.auth, f.store), nil, nil))}
	for name, want := range originals {
		response, body := f.get(d, name, nil)
		Expect(response.StatusCode).To(Equal(200))
		Expect(body).To(Equal([]byte(want)))
		Expect(response.Header.Get("Content-Type")).NotTo(ContainSubstring("charset"))
		response, body = f.get(d, name, map[string]string{"Range": "bytes=2-5", "If-Range": response.Header.Get("ETag")})
		Expect(response.StatusCode).To(Equal(206))
		Expect(body).To(Equal([]byte(want)[2:6]))
		request, err := http.NewRequest("GET", apiURL+"/api/v1/versions/"+f.version+"/file?path="+url.QueryEscape(name), nil)
		Expect(err).NotTo(HaveOccurred())
		request.Header.Set("Authorization", "Bearer "+f.token)
		original, err := apiClient.Do(request)
		Expect(err).NotTo(HaveOccurred())
		data, err := io.ReadAll(original.Body)
		original.Body.Close()
		Expect(err).NotTo(HaveOccurred())
		Expect(original.StatusCode).To(Equal(200))
		Expect(data).To(Equal([]byte(want)))
	}
})

var _ = It("deflects top-level navigations for registered shell sessions and returns inert 403 without a shell, non-HTML, or invalid tokens", Label("integration"), func() {
	f := newFixture()
	d := f.open()
	top := func(fullPath string, headers map[string]string) (*http.Response, []byte) {
		request, err := http.NewRequest(http.MethodGet, f.redirectBase+fullPath, nil)
		Expect(err).NotTo(HaveOccurred())
		for key, value := range headers {
			request.Header.Set(key, value)
		}
		response, err := f.client.Do(request)
		Expect(err).NotTo(HaveOccurred())
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		Expect(err).NotTo(HaveOccurred())
		return response, body
	}
	// Without a registered shell origin, direct top-level navigation to /r/{token}/ returns inert 403 (never redirecting to deleted /documents/... shell routes).
	response, body := top(d.ContentBaseURL+"hello.html?q=authored", map[string]string{"Sec-Fetch-Dest": "document", "Sec-Fetch-Mode": "navigate"})
	Expect(response.StatusCode).To(Equal(http.StatusForbidden))
	Expect(response.Header.Get("Content-Type")).To(ContainSubstring("text/plain"))
	Expect(response.Header.Get("Haeryong-Derivative")).To(BeEmpty())
	Expect(response.Header.Get("Content-Security-Policy")).To(Equal("sandbox; default-src 'none'; frame-ancestors 'none'"))
	Expect(string(body)).NotTo(ContainSubstring("/documents/"))
	Expect(string(body)).NotTo(ContainSubstring("window.useful"))

	// Headerless Accept: text/html top-level navigation without a registered shell also returns inert 403.
	response, _ = top(d.ContentBaseURL+"hello.html", map[string]string{"Accept": "text/html,application/xhtml+xml"})
	Expect(response.StatusCode).To(Equal(http.StatusForbidden))
	Expect(response.Header.Get("Haeryong-Derivative")).To(BeEmpty())

	// With a registered Gul shell origin, top-level navigation deflects via opaque-sandboxed redirect to the shell's Reader route and scrubs tokens.
	const shellOrigin = "http://127.0.0.1:17425"
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var value map[string]any
		if err = json.Unmarshal(cfg.Value, &value); err != nil {
			return err
		}
		value["shell_origins"] = []any{
			map[string]any{
				"origin":                shellOrigin,
				"scope":                 "local",
				"reader_route_template": "/cockpit/library/route/{document_id}/{version_id}",
			},
		}
		cfg.Value, err = json.Marshal(value)
		if err != nil {
			return err
		}
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())
	f.coreAuth.CockpitInstance = "fixture"
	f.coreAuth.CockpitAllows = func(string, string) bool { return true }
	ref := "gul:topLevelDeflectRef01"
	shellCtx, err := f.coreAuth.AdmitCockpit(ctx, domain.CockpitRequestAudit{PrincipalRef: &ref})
	Expect(err).NotTo(HaveOccurred())
	shellResp, err := f.core.OpenWithIngress(shellCtx, "", key(), f.version, render.Ingress{ParentOrigin: shellOrigin, ShellScope: "local"})
	Expect(err).NotTo(HaveOccurred())
	var sd delivery
	Expect(json.Unmarshal(shellResp.Body, &sd)).To(Succeed())

	response, body = top(sd.ContentBaseURL+"hello.html?q=authored", map[string]string{"Sec-Fetch-Dest": "document", "Sec-Fetch-Mode": "navigate"})
	Expect(response.StatusCode).To(Equal(200))
	Expect(response.Header.Get("Content-Type")).To(ContainSubstring("text/html"))
	Expect(response.Header.Get("Haeryong-Derivative")).To(BeEmpty())
	Expect(response.Header.Get("Content-Security-Policy")).To(ContainSubstring("sandbox allow-scripts allow-top-navigation"))
	Expect(string(body)).To(ContainSubstring(shellOrigin + "/cockpit/library/route/" + f.document + "/" + f.version))
	Expect(string(body)).To(ContainSubstring(`"q=authored"`))
	Expect(string(body)).NotTo(ContainSubstring(sd.ContentBaseURL))

	// F-03: Top-level deflection scrubs raw, /r/<token>, genuine 8x nested percent-encoded, and 70x non-convergent queries without echoing tokens.
	activeToken := strings.TrimSuffix(strings.TrimPrefix(sd.ContentBaseURL, "/r/"), "/")
	percentEncodeAll := func(s string) string {
		var b strings.Builder
		for i := 0; i < len(s); i++ {
			fmt.Fprintf(&b, "%%%02X", s[i])
		}
		return b.String()
	}
	multiEncoded := percentEncodeAll(activeToken)
	for range 7 {
		multiEncoded = url.QueryEscape(multiEncoded)
	}
	Expect(multiEncoded).NotTo(ContainSubstring(activeToken))
	Expect(multiEncoded).To(ContainSubstring("%2525"))
	nonConvergent := percentEncodeAll("clean")
	for range 69 {
		nonConvergent = url.QueryEscape(nonConvergent)
	}
	Expect(nonConvergent).To(ContainSubstring("%2525"))
	for _, taintedQuery := range []string{
		"ret=" + activeToken,
		"ret=" + url.QueryEscape("/r/"+activeToken+"/hello.html"),
		"ret=" + multiEncoded,
		"ret=" + nonConvergent,
	} {
		taintedResp, taintedBody := top(sd.ContentBaseURL+"hello.html?"+taintedQuery, map[string]string{"Sec-Fetch-Dest": "document", "Sec-Fetch-Mode": "navigate"})
		Expect(taintedResp.StatusCode).To(Equal(200))
		Expect(string(taintedBody)).NotTo(ContainSubstring(activeToken))
		Expect(string(taintedBody)).NotTo(ContainSubstring("ret="))
		Expect(string(taintedBody)).To(ContainSubstring(`,"")` + `</script>`))
	}

	// Headerless Accept: text/html top-level navigation with a registered shell also deflects.
	response, _ = top(sd.ContentBaseURL+"hello.html", map[string]string{"Accept": "text/html,application/xhtml+xml"})
	Expect(response.StatusCode).To(Equal(200))
	Expect(response.Header.Get("Haeryong-Derivative")).To(BeEmpty())

	// Iframe navigation and fetch subresource serve normally.
	sub, body := f.get(d, "hello.html", map[string]string{"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "cors"})
	Expect(sub.StatusCode).To(Equal(200))
	Expect(sub.Header.Get("Haeryong-Derivative")).NotTo(BeEmpty())
	Expect(string(body)).To(ContainSubstring("Reader"))

	// Non-HTML top-level navigation (e.g. SVG/JSON) returns inert 403 refusal without executing content.
	svgTop, svgBody := top(d.ContentBaseURL+"diagram.svg", map[string]string{"Sec-Fetch-Dest": "document", "Sec-Fetch-Mode": "navigate"})
	Expect(svgTop.StatusCode).To(Equal(http.StatusForbidden))
	Expect(svgTop.Header.Get("Content-Security-Policy")).To(ContainSubstring("sandbox; default-src 'none'"))
	Expect(string(svgBody)).NotTo(ContainSubstring("<svg"))

	// Invalid token top-level navigation returns inert 403 refusal.
	badTop, _ := top("/r/"+strings.Repeat("f", 64)+"/hello.html", map[string]string{"Sec-Fetch-Dest": "document", "Sec-Fetch-Mode": "navigate"})
	Expect(badTop.StatusCode).To(Equal(http.StatusForbidden))
})

var _ = It("supports single-port remote HTTPS renderer lifecycle without renderer_mappings, with F1 replay and revocation", Label("integration"), func() {
	f := newFixture()
	remoteParent := "https://Node.Tailnet.ts.net:443"
	f.allowedHosts = []string{"127.0.0.1:9270", "Node.Tailnet.ts.net:443", "node.tailnet.ts.net"}

	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		config, err := tx.Configuration()
		if err != nil {
			return err
		}
		var value map[string]any
		if err = json.Unmarshal(config.Value, &value); err != nil {
			return err
		}
		network := value["network"].(map[string]any)
		network["remote_enabled"] = true
		network["external_base_url"] = remoteParent
		network["allowed_origins"] = []any{"http://127.0.0.1:9270", remoteParent}
		network["renderer_mappings"] = []any{}
		config.Value, err = json.Marshal(value)
		if err != nil {
			return err
		}
		return tx.SetConfiguration(config, config.Revision)
	})).To(Succeed())

	q := query.New(f.store, f.auth, f.store)
	lazy := render.NewLazy(func() (*render.Service, error) { return f.core, nil })
	v1Handler := httpv1.New(q, lazy, func() (string, string) {
		return "http://127.0.0.1:9270", remoteParent
	})
	v1Req := func(method, path, host, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://"+host+path, strings.NewReader("{}"))
		r.Host = host
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		r.Header.Set("Authorization", "Bearer "+f.token)
		w := httptest.NewRecorder()
		v1Handler.ServeHTTP(w, r)
		return w
	}

	// Capabilities and render-bootstrap advertise single_port_opaque_sandbox on remote ingress with zero renderer_mappings.
	capRec := v1Req(http.MethodGet, "/api/v1/capabilities", "node.tailnet.ts.net", "https://node.tailnet.ts.net")
	Expect(capRec.Code).To(Equal(http.StatusOK))
	var capEnv struct {
		Data struct {
			Features                  map[string]bool `json:"features"`
			RendererUnavailableReason any             `json:"renderer_unavailable_reason"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(capRec.Body.Bytes(), &capEnv)).To(Succeed())
	Expect(capEnv.Data.Features["renderer"]).To(BeTrue())
	Expect(capEnv.Data.RendererUnavailableReason).To(BeNil())

	bootRec := v1Req(http.MethodGet, "/api/v1/versions/"+f.version+"/render-bootstrap", "node.tailnet.ts.net", "https://node.tailnet.ts.net")
	Expect(bootRec.Code).To(Equal(http.StatusOK))
	var bootEnv struct {
		Data struct {
			Delivery                  string `json:"delivery"`
			RendererAvailable         bool   `json:"renderer_available"`
			RenderSessionsURL         string `json:"render_sessions_url"`
			RendererConstruction      string `json:"renderer_construction"`
			RendererUnavailableReason any    `json:"renderer_unavailable_reason"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(bootRec.Body.Bytes(), &bootEnv)).To(Succeed())
	Expect(bootEnv.Data.Delivery).To(Equal(render.DeliverySinglePortOpaqueSandbox))
	Expect(bootEnv.Data.RendererAvailable).To(BeTrue())
	Expect(bootEnv.Data.RendererConstruction).To(Equal(render.DeliverySinglePortOpaqueSandbox))
	Expect(bootEnv.Data.RendererUnavailableReason).To(BeNil())

	localKey := key()
	_, err := f.core.Open(ctx, f.token, localKey, f.version)
	Expect(err).NotTo(HaveOccurred())
	_, err = f.core.OpenWithIngress(ctx, f.token, localKey, f.version, render.Ingress{Remote: true, ParentOrigin: remoteParent})
	Expect(errors.Is(err, domain.ErrConflict)).To(BeTrue())

	opKey := key()
	remoteIngress := render.Ingress{Remote: true, ParentOrigin: remoteParent}
	openResp, err := f.core.OpenWithIngress(ctx, f.token, opKey, f.version, remoteIngress)
	Expect(err).NotTo(HaveOccurred())
	Expect(openResp.Status).To(Equal(http.StatusCreated))
	var dRemote delivery
	Expect(json.Unmarshal(openResp.Body, &dRemote)).To(Succeed())
	Expect(dRemote.Delivery).To(Equal(render.DeliverySinglePortOpaqueSandbox))
	Expect(dRemote.ContentBaseURL).To(HavePrefix("/r/"))

	// F1: same-key replay omits raw capability token.
	replayResp, err := f.core.OpenWithIngress(ctx, f.token, opKey, f.version, remoteIngress)
	Expect(err).NotTo(HaveOccurred())
	var replayRemote delivery
	Expect(json.Unmarshal(replayResp.Body, &replayRemote)).To(Succeed())
	Expect(replayRemote.ID).To(Equal(dRemote.ID))
	Expect(replayRemote.ContentBaseURL).To(BeEmpty())

	// Cross-ingress replay conflicts.
	_, err = f.core.Open(ctx, f.token, opKey, f.version)
	Expect(errors.Is(err, domain.ErrConflict)).To(BeTrue())

	// Deliver HTML and loader over normalized remote Host without any cookies or handoff.
	getRemote := func(fullPath string, headers map[string]string) (*http.Response, []byte) {
		r, err := http.NewRequest(http.MethodGet, f.redirectBase+fullPath, nil)
		Expect(err).NotTo(HaveOccurred())
		r.Host = "node.tailnet.ts.net"
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		res, err := f.client.Do(r)
		Expect(err).NotTo(HaveOccurred())
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		Expect(err).NotTo(HaveOccurred())
		return res, b
	}
	pageResp, pageBody := getRemote(dRemote.ContentBaseURL+"hello.html", map[string]string{"Sec-Fetch-Dest": "iframe"})
	Expect(pageResp.StatusCode).To(Equal(http.StatusOK))
	Expect(string(pageBody)).To(ContainSubstring("window.useful = true"))
	Expect(pageResp.Header.Get("Content-Security-Policy")).NotTo(ContainSubstring(render.CompanionUIOrigin))

	loaderResp, loaderBody := getRemote("/__haeryong/loader.js?"+render.LoaderQuery, nil)
	Expect(loaderResp.StatusCode).To(Equal(http.StatusOK))
	Expect(string(loaderBody)).To(ContainSubstring("context.transfer.begin"))

	// Top-level navigation without a registered shell returns inert 403 instead of redirecting to retired /documents/... routes.
	navResp, navBody := getRemote(dRemote.ContentBaseURL+"hello.html", map[string]string{"Sec-Fetch-Dest": "document", "Sec-Fetch-Mode": "navigate"})
	Expect(navResp.StatusCode).To(Equal(http.StatusForbidden))
	Expect(navResp.Header.Get("Haeryong-Derivative")).To(BeEmpty())
	Expect(navResp.Header.Get("Content-Security-Policy")).To(Equal("sandbox; default-src 'none'; frame-ancestors 'none'"))
	Expect(string(navBody)).NotTo(ContainSubstring("/documents/"))

	// Cross-endpoint renewal is denied; RenewWithIngress succeeds and extends expires_at.
	_, err = f.core.Renew(ctx, f.token, f.version, dRemote.ID)
	Expect(err).To(HaveOccurred())
	_, err = f.core.RenewWithIngress(ctx, f.token, f.version, dRemote.ID, remoteIngress)
	Expect(err).NotTo(HaveOccurred())

	// Revoking owner bearer token terminates active delivery and rejects replay.
	sess, err := f.auth.Authenticate(ctx, f.token)
	Expect(err).NotTo(HaveOccurred())
	_, err = f.auth.Revoke(ctx, f.token, sess.ID)
	Expect(err).NotTo(HaveOccurred())
	revokedResp, _ := getRemote(dRemote.ContentBaseURL+"hello.html", map[string]string{"Sec-Fetch-Dest": "iframe"})
	Expect(revokedResp.StatusCode).To(Equal(http.StatusForbidden))
	_, err = f.core.OpenWithIngress(ctx, f.token, opKey, f.version, remoteIngress)
	Expect(err).To(HaveOccurred())
})
