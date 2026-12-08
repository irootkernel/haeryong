package imports

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"fmt"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	appauth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	appstorage "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

type memHTTPServer struct {
	URL    string
	Config struct{ Handler http.Handler }
	client *http.Client
}

func (s *memHTTPServer) Client() *http.Client { return s.client }

type dropRoundTripper struct {
	handler http.Handler
	drop    *atomic.Pointer[string]
	base    http.RoundTripper
}

func (d *dropRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	key := d.drop.Load()
	if key != nil && req.Header.Get("Idempotency-Key") == *key && d.drop.CompareAndSwap(key, nil) {
		rec := httptest.NewRecorder()
		d.handler.ServeHTTP(rec, req)
		return nil, io.ErrUnexpectedEOF
	}
	return d.base.RoundTrip(req)
}

type httpFixture struct {
	t              GinkgoTInterface
	profile        service.Profile
	store          *storagetest.MemoryStore
	core           *importer.Service
	auth           *appauth.Service
	server         *memHTTPServer
	token, project string
	dropOperation  atomic.Pointer[string]
}

func newHTTPFixture(t GinkgoTInterface) *httpFixture {
	GinkgoHelper()
	f := &httpFixture{
		t:       t,
		profile: service.Profile{Name: "imports", DataDir: "/mem/imports/profile"},
		store:   storagetest.New(),
	}

	f.open()
	DeferCleanup(f.close)
	p, err := f.auth.CreatePairing(context.Background(), f.server.URL, "synthetic HTTP owner", "fixture")
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	{

		_, err := f.auth.BootstrapDecide(context.Background(), domain.PairingDecision{ID: p.ID, Code: p.Code, Origin: p.Origin, ETag: p.ETag, OperationID: operation(t), Action: "approve"})
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	}

	poll, err := f.auth.Poll(context.Background(), p.ID, p.PollingSecret, p.Origin)
	Expect(err != nil || poll.Token == "").To(BeFalse(), func() string { return fmt.Sprint("owner fixture not authenticated") })

	f.token = poll.Token
	return f
}
func operation(t GinkgoTInterface) string {
	GinkgoHelper()
	id, err := service.NewID()
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

	return id
}
func (f *httpFixture) open() {
	f.t.Helper()
	health, err := f.store.Health(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	f.profile.ProfileID = health.Library.ProfileID
	f.profile.LibraryID = health.Library.ID
	f.profile.StorageState = "ready"
	f.project = health.Library.UnfiledProjectID
	if _, err := f.store.Project(context.Background(), f.project); err != nil {
		if err := f.store.Write(context.Background(), func(tx appstorage.WriteTx) error {
			return tx.CreateProject(domain.Project{ID: f.project, Name: "Unfiled", Lifecycle: "active", Revision: 1, PermissionsRevision: 1})
		}); err != nil {
			f.t.Fatal(err)
		}
	}
	f.auth = appauth.New(f.store)
	f.core = importer.New(f.store, f.auth, f.store, staging.New())
	spool := memMetadataSpool(memfs.New())
	impHandler := &handler{core: f.core, spool: &spool}
	const host = "127.0.0.1:9270"
	origin := "http://" + host
	h, err := httpauth.New(f.auth, httpauth.Policy{Hosts: []string{host}, Origins: []string{origin}}, impHandler)
	if err != nil {
		f.t.Fatal(err)
	}
	f.server = &memHTTPServer{
		URL: origin,
		client: &http.Client{
			Transport: &dropRoundTripper{
				handler: h,
				drop:    &f.dropOperation,
				base:    memnet.HandlerRoundTripper(h),
			},
			Timeout: 30 * time.Second,
		},
	}
	f.server.Config.Handler = h
}
func (f *httpFixture) close() {
	f.server = nil
}
func (f *httpFixture) restart() { f.close(); f.open() }
func (f *httpFixture) request(method, path string, body io.Reader, headers map[string]string) (int, http.Header, []byte) {
	f.t.Helper()
	r, err := http.NewRequest(method, f.server.URL+path, body)
	if err != nil {
		f.t.Fatal(err)
	}
	r.Header.Set("Origin", f.server.URL)
	if f.token != "" {
		r.Header.Set("Authorization", "Bearer "+f.token)
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	response, err := f.server.Client().Do(r)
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
func (f *httpFixture) json(method, path, key string, value any) (int, []byte) {
	f.t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		f.t.Fatal(err)
	}
	headers := map[string]string{"Content-Type": "application/json"}
	if key != "" {
		headers["Idempotency-Key"] = key
	}
	status, _, data := f.request(method, path, bytes.NewReader(b), headers)
	return status, data
}
func valueAs[T any](t GinkgoTInterface, data []byte) T {
	GinkgoHelper()
	var envelope struct {
		Data T `json:"data"`
	}
	{
		err := json.Unmarshal(data, &envelope)
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	}

	return envelope.Data
}
func requireStatus(t GinkgoTInterface, got, want int, data []byte) {
	GinkgoHelper()
	if got != want {
		var value struct {
			Error struct {
				Code    string `json:"code"`
				Details struct {
					Field string `json:"field"`
				} `json:"details"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &value)
		Fail(fmt.Sprintf("HTTP status=%d want=%d error=%s field=%s", got, want, value.Error.Code, value.Error.Details.Field))
	}
}
func (f *httpFixture) upload(mode, name string) string {
	f.t.Helper()
	status, data := f.json("POST", "/api/v1/uploads", operation(f.t), map[string]any{"purpose": "result", "target": map[string]any{"project_id": f.project, "document_id": nil}, "input_mode": mode, "selection_name": name})
	requireStatus(f.t, status, 201, data)
	value := valueAs[struct {
		ID string `json:"upload_id"`
	}](f.t, data)
	return value.ID
}
func (f *httpFixture) put(id, path, kind string, b []byte, offset int64, final bool) (int, importer.ChunkResult, []byte) {
	f.t.Helper()
	headers := map[string]string{"Content-Type": "application/octet-stream"}
	if kind == "file" {
		digest := sha256.Sum256(b)
		headers["Haeryong-Upload-Offset"] = strconv.FormatInt(offset, 10)
		headers["Haeryong-Upload-Chunk-SHA256"] = hex.EncodeToString(digest[:])
		if final {
			headers["Haeryong-Upload-Final"] = "true"
		}
	} else {
		headers["Content-Type"] = "application/json"
	}
	status, _, data := f.request("PUT", "/api/v1/uploads/"+id+"/entries?path="+url.QueryEscape(path)+"&kind="+kind, bytes.NewReader(b), headers)
	return status, valueAs[importer.ChunkResult](f.t, data), data
}
func (f *httpFixture) detail(id string) importer.UploadDetail {
	f.t.Helper()
	status, _, data := f.request("GET", "/api/v1/uploads/"+id, nil, nil)
	requireStatus(f.t, status, 200, data)
	return valueAs[importer.UploadDetail](f.t, data)
}
func (f *httpFixture) seal(id string, timeout ...time.Duration) importer.UploadDetail {
	f.t.Helper()
	d := f.detail(id)
	cp := d.Checkpoint
	cp.Generation++
	cp.Complete = true
	started := time.Now()
	key := operation(f.t)
	status, data := f.json("POST", "/api/v1/uploads/"+id+"/complete", key, map[string]any{"checkpoint": cp})
	if status != 202 {
		_, cause := f.core.Complete(context.Background(), f.token, id, key, cp)
		f.t.Fatalf("complete HTTP%d; actual core cause: %v", status, cause)
	}
	requireStatus(f.t, status, 202, data)
	job := valueAs[struct {
		ID string `json:"job_id"`
	}](f.t, data)
	_ = f.core.Process(context.Background(), job.ID)
	d = f.detail(id)
	if d.State == "sealed" {
		return d
	}
	f.t.Fatalf("seal did not succeed: %s", f.sealDiagnostics(d, time.Since(started)))
	return d
}

// Collect progress only on failure, keeping the observer out of the worker's
// ordinary write path. These are live typed snapshots, not a publication claim.
func (f *httpFixture) sealDiagnostics(detail importer.UploadDetail, elapsed time.Duration) string {
	status := map[string]any{"phase": "seal", "elapsed_ms": elapsed.Milliseconds(), "upload_state": detail.State, "upload_error": detail.Error, "checkpoint": detail.Checkpoint}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if detail.SealJobID != nil {
		job, err := f.store.Job(ctx, *detail.SealJobID)
		if err != nil {
			status["job_read_error"] = err.Error()
		} else {
			status["job_id"], status["job_state"], status["job_error"] = job.ID, job.State, job.Error
			status["attempt_generation"], status["cancel_requested"] = job.AttemptGeneration, job.CancelRequested
			counts := map[string]int{}
			var stagedBytes int64
			after := ""
			for {
				rows, err := f.store.Entries(ctx, job.ID, after, 64)
				if err != nil {
					status["staged_progress_error"] = err.Error()
					break
				}
				if len(rows) == 0 {
					break
				}
				for _, entry := range rows {
					counts[entry.Kind]++
					if entry.Kind == "file" {
						stagedBytes += entry.Size
					}
					after = entry.Path
				}
			}
			status["staged_entries_by_kind"], status["staged_file_bytes"], status["last_staged_path"] = counts, stagedBytes, after
		}
	}
	data, _ := json.Marshal(status)
	return string(data)
}
func (f *httpFixture) publish(id, key string) domain.Version {
	f.t.Helper()
	status, data := f.json("POST", "/api/v1/imports", key, map[string]any{"upload_id": id, "document_id": nil})
	if status != 201 && status != 202 {
		requireStatus(f.t, status, 202, data)
	}
	var result struct {
		VersionID string `json:"version_id"`
	}
	if status == 202 {
		job := valueAs[struct {
			ID string `json:"job_id"`
		}](f.t, data)
		state, err := f.store.Job(context.Background(), job.ID)
		if err != nil {
			f.t.Fatal(err)
		}
		if state.State == "queued" || state.State == "interrupted" {
			_ = f.core.Process(context.Background(), job.ID)
			state, err = f.store.Job(context.Background(), job.ID)
			if err != nil {
				f.t.Fatal(err)
			}
		}
		if state.State == "failed" {
			f.t.Fatalf("import failed: %s", state.Error)
		}
		if state.State != "completed" {
			f.t.Fatalf("import did not finish: state=%s", state.State)
		}
		if err := json.Unmarshal(state.Result, &result); err != nil {
			f.t.Fatal(err)
		}
	}
	record, err := f.auth.Operation(context.Background(), f.token, key)
	if err != nil {
		f.t.Fatal(err)
	}
	if status != 202 && record.Response != nil {
		_ = json.Unmarshal(record.Response.Body, &result)
	}
	if result.VersionID == "" {
		f.t.Fatal("completed import receipt has no version identity")
	}
	version, err := f.store.Version(context.Background(), result.VersionID)
	if err != nil {
		f.t.Fatal(err)
	}
	return version
}
func (f *httpFixture) verify(version domain.Version, expected map[string]string, kinds map[string]string) {
	f.t.Helper()
	seen := map[string]bool{}
	after := ""
	for {
		rows, err := f.store.Entries(context.Background(), version.ContentSetID, after, 64)
		if err != nil {
			f.t.Fatal(err)
		}
		if len(rows) == 0 {
			break
		}
		for _, entry := range rows {
			seen[entry.Path] = true
			if kind, ok := kinds[entry.Path]; ok && kind != entry.Kind {
				f.t.Fatalf("entry kind changed: %q", entry.Path)
			}
			if want, ok := expected[entry.Path]; ok {
				var got strings.Builder
				err := f.store.Read(context.Background(), domain.Object{Hash: entry.Hash, Size: entry.Size, State: "ready"}, domain.Pin{Kind: "active_read", OwnerID: "http-proof"}, func(r io.ReadSeeker) error { _, err := io.Copy(&got, r); return err })
				if err != nil || got.String() != want {
					f.t.Fatalf("stored bytes changed: %q %v", entry.Path, err)
				}
			}
			after = entry.Path
		}
	}
	for path := range expected {
		if !seen[path] {
			f.t.Fatalf("file omitted: %q", path)
		}
	}
	for path := range kinds {
		if !seen[path] {
			f.t.Fatalf("typed entry omitted: %q", path)
		}
	}
}

var _ = It("TestActualAuthorizedResultDirectoryHTTPPublicationAndRestart", Label("integration"), func() {
	t := GinkgoT()

	f := newHTTPFixture(t)
	id := f.upload("directory", "synthetic multi-page result")
	dirs := []string{"assets", "pages"}
	for _, dir := range dirs {
		status, _, data := f.put(id, dir, "directory", []byte("{}"), 0, true)
		requireStatus(t, status, 200, data)
	}
	expected := map[string]string{
		"index.html":        "<!doctype html><html><head><link rel=\"stylesheet\" href=\"assets/style.css\"></head><body><main>Overview</main><script src=\"assets/app.js\"></script></body></html>",
		"pages/detail.html": "<!doctype html><html><body><h1>Detail Page</h1><p>Grounded explanation</p></body></html>",
		"assets/style.css":  "body { font-family: sans-serif; }",
		"assets/app.js":     "window.__haeryongFixture = true;",
		"manifest.json":     `{"pages":["index.html","pages/detail.html"]}`,
	}
	for relative, content := range expected {
		status, _, data := f.put(id, relative, "file", []byte(content), 0, true)
		requireStatus(t, status, 200, data)
	}

	f.seal(id)
	version := f.publish(id, operation(t))
	f.verify(version, expected, map[string]string{"assets": "directory", "pages": "directory"})
	f.restart()
	f.verify(version, expected, map[string]string{"assets": "directory", "pages": "directory"})
})
var _ = It("TestActualUploadChunkIdentityResumeAndPolicy", Label("integration"), func() {
	t := GinkgoT()

	f := newHTTPFixture(t)
	id := f.upload("directory", "resume")
	status, first, data := f.put(id, "nested/page.html", "file", []byte("first"), 0, false)
	requireStatus(t, status, 200, data)
	Expect(first.Checkpoint.Complete).To(BeFalse(), func() string { return fmt.Sprint("file chunk declared whole input complete") })

	status, replay, data := f.put(id, "nested/page.html", "file", []byte("first"), 0, false)
	requireStatus(t, status, 200, data)
	Expect(first.Checkpoint != replay.Checkpoint).To(BeFalse(), func() string { return fmt.Sprint("natural replay mutated checkpoint") })

	status, _, data = f.put(id, "nested/page.html", "file", []byte("other"), 0, false)
	requireStatus(t, status, 409, data)
	f.restart()
	Expect(f.detail(id).Checkpoint != first.Checkpoint).To(BeFalse(), func() string { return fmt.Sprint("durable ACK lost after restart") })

	status, _, data = f.put(id, "nested/page.html", "file", []byte("last"), 5, true)
	requireStatus(t, status, 200, data)
	status, _, data = f.put(id, "empty.bin", "file", nil, 0, true)
	requireStatus(t, status, 200, data)
	status, _, data = f.put(id, "../outside", "file", []byte("x"), 0, true)
	requireStatus(t, status, 422, data)
	for _, resource := range []string{"", "/entries", "/ranges", "/pins"} {
		status, _, data = f.request("GET", "/api/v1/uploads/"+id+resource, nil, nil)
		requireStatus(t, status, 200, data)
	}
	status, _, data = f.request("OPTIONS", "/api/v1/uploads/"+id+"/entries", nil, map[string]string{"Access-Control-Request-Method": "PUT", "Access-Control-Request-Headers": "authorization,content-type,haeryong-upload-offset,haeryong-upload-chunk-sha256,haeryong-upload-length,haeryong-upload-final"})
	requireStatus(t, status, 204, data)
	f.seal(id)
	version := f.publish(id, operation(t))
	f.verify(version, map[string]string{"nested/page.html": "firstlast", "empty.bin": ""}, map[string]string{"nested": "directory"})
})
var _ = It("TestActualZIPAndSingleFileTypedEntries", Label("integration"), func() {
	t := GinkgoT()

	for _, mode := range []string{"archive", "file"} {
		func() {
			By(mode)
			f := newHTTPFixture(t)
			id := f.upload(mode, "selected.html")
			expected := map[string]string{"selected.html": "<html>single</html>"}
			kinds := map[string]string{}
			var payload []byte
			if mode == "file" {
				payload = []byte(expected["selected.html"])
			} else {
				expected = map[string]string{"guide.htm": "<script>normal()</script>", "nested/é.html": "unicode", "manifest.json": "ordinary", ".hidden": "hidden", "unknown.data": "bytes", `literal\name`: "backslash"}
				var b bytes.Buffer
				w := zip.NewWriter(&b)
				for path, value := range expected {
					entry, err := w.Create(path)
					Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

					_, _ = io.WriteString(entry, value)
				}
				_, _ = w.Create("empty/")
				linkHeader := &zip.FileHeader{Name: "outside-link", Method: zip.Store}
				linkHeader.SetMode(os.ModeSymlink | 0777)
				link, err := w.CreateHeader(linkHeader)
				Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

				_, _ = io.WriteString(link, "../outside")
				{
					err := w.Close()
					Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
				}

				payload = b.Bytes()
				kinds["empty"] = "directory"
				kinds["nested"] = "directory"
				kinds["outside-link"] = "symlink"
			}
			status, _, data := f.put(id, "_input", "file", payload, 0, true)
			requireStatus(t, status, 200, data)
			f.seal(id)
			version := f.publish(id, operation(t))
			f.restart()
			f.verify(version, expected, kinds)
			if mode == "archive" {
				rows, err := f.store.Entries(context.Background(), version.ContentSetID, "", 64)
				Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

				for _, entry := range rows {
					Expect(entry.Path == "outside-link" && entry.LinkText != "../outside").To(BeFalse(), func() string { return fmt.Sprint("ZIP link text changed") })

				}
			}
		}()
	}
})

var _ = It("TestImportsPassiveReadHeaderPreservesIdleAndRejectsInvalidUsage", Label("integration"), func() {
	t := GinkgoT()
	f := newHTTPFixture(t)
	uploadID := f.upload("file", "selected.html")
	now := time.Now().UTC().Truncate(time.Second)
	f.auth.Now = func() time.Time { return now }

	initialSess, err := f.auth.Authenticate(context.Background(), f.token)
	Expect(err).NotTo(HaveOccurred())

	now = now.Add(45 * time.Second)
	status, _, data := f.request("GET", "/api/v1/uploads/"+uploadID, nil, map[string]string{"Haeryong-Passive-Read": "1"})
	requireStatus(t, status, 200, data)

	status, _, badVal := f.request("GET", "/api/v1/uploads/"+uploadID, nil, map[string]string{"Haeryong-Passive-Read": "0"})
	requireStatus(t, status, 400, badVal)
	Expect(string(badVal)).To(ContainSubstring(`"INVALID_REQUEST"`))

	status, _, badPost := f.request("POST", "/api/v1/uploads", strings.NewReader(`{"project_id":"`+f.project+`","mode":"directory"}`), map[string]string{
		"Content-Type":          "application/json",
		"Idempotency-Key":       operation(t),
		"Haeryong-Passive-Read": "1",
	})
	requireStatus(t, status, 400, badPost)
	Expect(string(badPost)).To(ContainSubstring(`"INVALID_REQUEST"`))

	afterPassive, err := f.auth.AuthenticatePassive(context.Background(), f.token)
	Expect(err).NotTo(HaveOccurred())
	Expect(afterPassive.LastSeenAt).To(Equal(initialSess.LastSeenAt))
})
