package source_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	appauth "haeryong.local/haeryong/internal/application/auth"
	generation "haeryong.local/haeryong/internal/application/generation"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
	"haeryong.local/haeryong/skills"
)

func vsha(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }

func sid() string {
	GinkgoHelper()
	id, e := service.NewID()
	Expect(e).NotTo(HaveOccurred())
	return id
}

func opKey(t GinkgoTInterface) string {
	t.Helper()
	return sid()
}

func int64Ptr(v int64) *int64 { return &v }

var gitRevision = strings.Repeat("a1b2c3d4", 5)

// fakeReader stands in for the git adapter with in-memory blobs.
type fakeReader struct {
	blobs       map[string]string
	missing     map[string]bool
	rootMissing bool
	hook        func()
}

func (f *fakeReader) ResolveRevision(_ context.Context, _, revision string) error {
	if f.rootMissing {
		return source.ErrInvalidRoot
	}
	if f.missing[revision] {
		return source.ErrObjectMissing
	}
	return nil
}

func (f *fakeReader) ResolveHead(_ context.Context, _ string) (string, error) {
	return "", source.ErrObjectMissing
}

func (f *fakeReader) ChangedPaths(_ context.Context, _, _, _ string, _ []string) ([]string, error) {
	return nil, nil
}

func (f *fakeReader) ReadBlob(_ context.Context, _, revision, p string) (io.ReadCloser, error) {
	if f.hook != nil {
		f.hook()
	}
	content, ok := f.blobs[revision+"\x00"+p]
	if !ok {
		return nil, source.ErrObjectMissing
	}
	return io.NopCloser(strings.NewReader(content)), nil
}

type memCaptureFiles struct {
	mu      sync.RWMutex
	files   map[string]map[string][]byte
	removed map[string]bool
}

func newMemCaptureFiles() *memCaptureFiles {
	return &memCaptureFiles{
		files:   map[string]map[string][]byte{},
		removed: map[string]bool{},
	}
}

func (m *memCaptureFiles) set(root, rel string, body []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.removed, root)
	if m.files[root] == nil {
		m.files[root] = map[string][]byte{}
	}
	m.files[root][rel] = append([]byte(nil), body...)
}

func (m *memCaptureFiles) Open(_ context.Context, root, rel string) (io.ReadCloser, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.removed[root] {
		return nil, os.ErrNotExist
	}
	body, ok := m.files[root][rel]
	if !ok {
		return nil, os.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(append([]byte(nil), body...))), nil
}

type crashableStore struct {
	*storagetest.MemoryStore
	closed atomic.Bool
}

var errSimulatedClosed = errors.New("simulated store closed")

func (s *crashableStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	if s.closed.Load() {
		return errSimulatedClosed
	}
	return s.MemoryStore.Write(ctx, fn)
}

type vFixture struct {
	store    *storagetest.MemoryStore
	auth     *appauth.Service
	core     *source.Service
	reader   *fakeReader
	files    *memCaptureFiles
	token    string
	project  string
	document string
	version  string
}

func newVerificationFixture(t GinkgoTInterface) *vFixture {
	GinkgoHelper()
	store := storagetest.New()
	store.SetProviderRegistry(domain.NewProviderRegistry(codex.Declaration()))
	auth := appauth.New(store)
	clock := &atomic.Int64{}
	clock.Store(time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC).UnixMilli())
	auth.Now = func() time.Time { return time.UnixMilli(clock.Load()) }
	pairing, e := auth.CreatePairing(context.Background(), "http://127.0.0.1:9270", "owner", "client")
	Expect(e).NotTo(HaveOccurred())
	_, e = auth.BootstrapDecide(context.Background(), domain.PairingDecision{ID: pairing.ID, Action: "approve", Code: pairing.Code, Origin: pairing.Origin, ETag: pairing.ETag, OperationID: sid()})
	Expect(e).NotTo(HaveOccurred())
	redeemed, e := auth.Poll(context.Background(), pairing.ID, pairing.PollingSecret, pairing.Origin)
	Expect(e).NotTo(HaveOccurred())
	Expect(redeemed.Token).NotTo(BeEmpty())
	reader := &fakeReader{blobs: map[string]string{}, missing: map[string]bool{}}
	files := newMemCaptureFiles()
	core := source.New(store, auth, store, reader)
	core.Files = files
	return &vFixture{store: store, auth: auth, core: core, reader: reader, files: files, token: redeemed.Token}
}

func managedFixture(retention string) (*vFixture, string, string) {
	f := newVerificationFixture(GinkgoT())
	h, e := f.store.Health(context.Background())
	Expect(e).NotTo(HaveOccurred())
	f.project = h.Library.UnfiledProjectID
	root := "/mem/managed/" + sid()
	id := "managed-source"
	mapping, _ := json.Marshal(domain.ManagedSourceMapping{SourceID: id, Kind: "files", RootPath: root, RetentionMode: retention, ProviderIDs: []string{"codex"}})
	f.configure(string(mapping))
	return f, root, id
}

func managedRequest(id string, paths ...string) source.CaptureRequest {
	selected := []source.CapturePath{}
	for _, p := range paths {
		selected = append(selected, source.CapturePath{Path: p})
	}
	return source.CaptureRequest{SourceMode: "current", Selections: []source.CaptureSelection{{SourceID: id, Paths: selected}}}
}

func captureID(r domain.Response) string {
	var v map[string]any
	Expect(json.Unmarshal(r.Body, &v)).To(Succeed())
	return v["capture_id"].(string)
}

func (f *vFixture) configure(mappings string) {
	var value map[string]any
	Expect(json.Unmarshal(defaultConfiguration(), &value)).NotTo(HaveOccurred())
	value["projects"] = map[string]any{f.project: map[string]any{"sources": []any{json.RawMessage(mappings)}}}
	raw, _ := json.Marshal(value)
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
		current, e := tx.Configuration()
		if e != nil {
			return e
		}
		return tx.SetConfiguration(domain.Configuration{Revision: current.Revision, Value: raw, Actor: "fixture"}, current.Revision)
	})).To(Succeed())
}

func defaultConfiguration() []byte {
	return []byte(`{"schema_version":"1.0","network":{"listener":{"bind":"127.0.0.1","port":9270},"remote_enabled":false,"external_base_url":null,"allowed_origins":["http://127.0.0.1:9270"]},"security":{"remember_device_default":true,"session_idle_seconds":null,"session_absolute_seconds":null,"pairing_expiry_seconds":300},"maintenance":{"schedule":{"mode":"manual","interval_seconds":null,"cron":null,"timezone":"Asia/Seoul"},"scope":"selected_projects","project_ids":[],"depth":"change_focused","missed_runs":"coalesce_one","max_concurrent_ai_jobs":1,"max_provider_attempts_per_run":20,"max_run_seconds":1800,"auto_apply":{"backlink_index_repair":"auto","related_explanation":"propose","topic_assignment":"propose","freshness_assessment":"propose"},"content_generation":"propose"},"retention":{"trash":"indefinite","backups":"indefinite","completed_job_detail":"indefinite","diagnostic_data":"indefinite","auto_purge_enabled":false},"source":{"default_retention":"reference_only"},"projects":{}}`)
}

func (f *vFixture) buildVersion(sourceMeta, evidenceMeta string, assetPath string, asset []byte) {
	ctx := context.Background()
	var assetHash string
	var assetSize int64
	if assetPath != "" {
		object, e := f.store.Put(ctx, strings.NewReader(string(asset)), func(tx app.WriteTx, object domain.Object) error { return nil })
		Expect(e).NotTo(HaveOccurred())
		assetHash, assetSize = object.Hash, object.Size
	}
	f.project, f.document, f.version = "11111111-1111-4111-8111-111111111112", "12121212-1212-4121-8121-121212121212", "13131313-1313-4131-8131-131313131313"
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		if e := tx.CreateProject(domain.Project{ID: f.project, Name: "P"}); e != nil {
			return e
		}
		if e := tx.CreateDocument(domain.Document{ID: f.document, ProjectID: f.project, Title: "Doc"}); e != nil {
			return e
		}
		if e := tx.CreateContentSet("14141414-1414-4141-8141-141414141414", vsha(nil)); e != nil {
			return e
		}
		if assetPath != "" {
			if e := tx.PutEntry(domain.Entry{ContentSetID: "14141414-1414-4141-8141-141414141414", Path: assetPath, Kind: "file", Hash: assetHash, Size: assetSize}); e != nil {
				return e
			}
		}
		if e := tx.SealContentSet("14141414-1414-4141-8141-141414141414"); e != nil {
			return e
		}
		if e := tx.PutVersion(domain.Version{ID: f.version, DocumentID: f.document, ContentSetID: "14141414-1414-4141-8141-141414141414", Title: "Doc", ViewerProfile: "html_js_v1", SourceBasis: "evidence_recorded", PayloadSHA: vsha(nil), ManifestSHA: vsha(nil)}); e != nil {
			return e
		}
		if e := tx.PutSource(domain.Source{VersionID: f.version, ID: "src", Metadata: json.RawMessage(sourceMeta)}); e != nil {
			return e
		}
		if e := tx.PutEvidence(domain.Evidence{VersionID: f.version, ID: "ev", SourceID: "src", Metadata: json.RawMessage(evidenceMeta)}); e != nil {
			return e
		}
		return tx.PublishVersion(f.version, 1)
	})).To(Succeed())
}

func (f *vFixture) verify(key string, body string) (domain.Response, error) {
	raw := []byte(body)
	if body == "" {
		raw = []byte(`{}`)
	}
	return f.core.Verify(context.Background(), f.token, f.version, "ev", key, raw)
}

func gitMeta(revision string) string {
	return `{"id":"src","kind":"git","retention_mode":"reference_only","repo_id":"77777777-7777-4777-8777-777777777777","object_format":"sha1","exact_revision":"` + revision + `"}`
}

func gitMapping(root string) string {
	return `{"source_id":"git-1","kind":"git","root_path":` + jsonEscape(root) + `,"repo_id":"77777777-7777-4777-8777-777777777777","retention_mode":"reference_only","provider_ids":[]}`
}

func jsonEscape(v string) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func outcome(t GinkgoTInterface, response domain.Response) map[string]any {
	t.Helper()
	var data map[string]any
	ExpectWithOffset(1, json.Unmarshal(response.Body, &data)).NotTo(HaveOccurred())
	return data
}

func errorCode(t GinkgoTInterface, response domain.Response) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	ExpectWithOffset(1, json.Unmarshal(response.Body, &body)).To(Succeed())
	return body.Error.Code
}

func errorReason(t GinkgoTInterface, response domain.Response) string {
	t.Helper()
	var body struct {
		Error struct {
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	ExpectWithOffset(1, json.Unmarshal(response.Body, &body)).To(Succeed())
	reason, _ := body.Error.Details["reason"].(string)
	return reason
}

func ownerPrincipal(f *vFixture) string {
	record, e := f.auth.Authenticate(context.Background(), f.token)
	ExpectWithOffset(1, e).NotTo(HaveOccurred())
	return record.PrincipalID
}

func mapString(v any) string {
	s, _ := v.(string)
	return s
}

func stageBodyExpectation(t GinkgoTInterface, f *vFixture, core *importer.Service, key, content string) string {
	t.Helper()
	return stageBodyExpectationAs(t, f, core, f.token, key, []byte(content))
}

func stageBodyExpectationAs(t GinkgoTInterface, f *vFixture, core *importer.Service, token, key string, raw []byte) string {
	t.Helper()
	target, _ := json.Marshal(map[string]string{"operation_id": key, "action": "evidence_verification", "version_id": f.version, "evidence_id": "ev"})
	created, e := core.Create(context.Background(), token, opKey(t), importer.CreateRequest{Purpose: "body", InputMode: "object", SelectionName: "expectation", Target: target})
	ExpectWithOffset(1, e).NotTo(HaveOccurred(), func() string { return fmt.Sprint(e) })
	var row struct {
		ID string `json:"upload_id"`
	}
	_ = json.Unmarshal(created.Body, &row)
	ExpectWithOffset(1, row.ID).NotTo(BeEmpty())
	ack, e := core.Put(context.Background(), token, row.ID, importer.Chunk{Path: "_input", Kind: "file", Hash: vsha(raw), Length: int64Ptr(int64(len(raw))), Final: true}, strings.NewReader(string(raw)))
	ExpectWithOffset(1, e).NotTo(HaveOccurred(), func() string { return fmt.Sprint(e) })
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	completed, e := core.Complete(context.Background(), token, row.ID, opKey(t), cp)
	ExpectWithOffset(1, e).NotTo(HaveOccurred(), func() string { return fmt.Sprint(e) })
	var creation struct {
		JobID string `json:"job_id"`
	}
	_ = json.Unmarshal(completed.Body, &creation)
	ExpectWithOffset(1, creation.JobID).NotTo(BeEmpty())
	ExpectWithOffset(1, core.Process(context.Background(), creation.JobID)).To(Succeed())
	return row.ID
}

// In-memory observation fixture.
type observationClock struct {
	now  time.Time
	step time.Duration
}

func (c *observationClock) Now() time.Time {
	stamp := c.now
	c.now = c.now.Add(c.step)
	return stamp
}

type fakeObsRepo struct {
	mu      sync.RWMutex
	root    string
	seq     int
	cur     string
	commits map[string]map[string]string
}

func newFakeObsRepo(root string, files map[string]string) *fakeObsRepo {
	r := &fakeObsRepo{root: root, commits: map[string]map[string]string{}}
	r.commit(files)
	return r
}

func (r *fakeObsRepo) commit(files map[string]string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	snap := make(map[string]string, len(files))
	if prev, ok := r.commits[r.cur]; ok {
		for k, v := range prev {
			snap[k] = v
		}
	}
	for k, v := range files {
		snap[k] = v
	}
	keys := make([]string, 0, len(snap))
	for k := range snap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s:%d:%s\x00", r.root, r.seq, r.cur)
	for _, k := range keys {
		_, _ = fmt.Fprintf(h, "%s=%s\x00", k, snap[k])
	}
	sha := hex.EncodeToString(h.Sum(nil))[:40]
	r.commits[sha] = snap
	r.cur = sha
	return sha
}

func (r *fakeObsRepo) head() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.cur
}

func (r *fakeObsRepo) reset(rev string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cur = rev
}

type fakeObsReader struct {
	mu    sync.RWMutex
	repos map[string]*fakeObsRepo
}

func newFakeObsReader(repos ...*fakeObsRepo) *fakeObsReader {
	m := make(map[string]*fakeObsRepo, len(repos))
	for _, r := range repos {
		m[r.root] = r
	}
	return &fakeObsReader{repos: m}
}

func (rd *fakeObsReader) ResolveRevision(_ context.Context, root, rev string) error {
	rd.mu.RLock()
	repo := rd.repos[root]
	rd.mu.RUnlock()
	if repo == nil {
		return source.ErrInvalidRoot
	}
	repo.mu.RLock()
	_, ok := repo.commits[rev]
	repo.mu.RUnlock()
	if !ok {
		return source.ErrObjectMissing
	}
	return nil
}

func (rd *fakeObsReader) ResolveHead(_ context.Context, root string) (string, error) {
	rd.mu.RLock()
	repo := rd.repos[root]
	rd.mu.RUnlock()
	if repo == nil {
		return "", source.ErrInvalidRoot
	}
	repo.mu.RLock()
	cur := repo.cur
	_, ok := repo.commits[cur]
	repo.mu.RUnlock()
	if cur == "" || !ok {
		return "", source.ErrObjectMissing
	}
	return cur, nil
}

func (rd *fakeObsReader) ChangedPaths(_ context.Context, root, base, tip string, cited []string) ([]string, error) {
	rd.mu.RLock()
	repo := rd.repos[root]
	rd.mu.RUnlock()
	if repo == nil {
		return nil, source.ErrInvalidRoot
	}
	repo.mu.RLock()
	bSnap, bOK := repo.commits[base]
	tSnap, tOK := repo.commits[tip]
	repo.mu.RUnlock()
	if !bOK || !tOK {
		return nil, source.ErrObjectMissing
	}
	var filter map[string]bool
	if len(cited) > 0 {
		filter = make(map[string]bool, len(cited))
		for _, p := range cited {
			filter[path.Clean(p)] = true
		}
	}
	seen := map[string]struct{}{}
	for p := range bSnap {
		seen[p] = struct{}{}
	}
	for p := range tSnap {
		seen[p] = struct{}{}
	}
	var out []string
	for p := range seen {
		if filter != nil && !filter[p] {
			continue
		}
		if bSnap[p] != tSnap[p] {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (rd *fakeObsReader) ReadBlob(_ context.Context, root, rev, p string) (io.ReadCloser, error) {
	rd.mu.RLock()
	repo := rd.repos[root]
	rd.mu.RUnlock()
	if repo == nil {
		return nil, source.ErrInvalidRoot
	}
	repo.mu.RLock()
	snap, ok := repo.commits[rev]
	body, fok := snap[path.Clean(p)]
	repo.mu.RUnlock()
	if !ok || !fok {
		return nil, source.ErrObjectMissing
	}
	return io.NopCloser(strings.NewReader(body)), nil
}

type parkingReader struct {
	inner source.Reader
	at    string
	park  func()
}

func (p *parkingReader) ResolveRevision(ctx context.Context, root, rev string) error {
	return p.inner.ResolveRevision(ctx, root, rev)
}
func (p *parkingReader) ResolveHead(ctx context.Context, root string) (string, error) {
	if p.at == "resolve" && p.park != nil {
		fn := p.park
		p.park = nil
		fn()
	}
	return p.inner.ResolveHead(ctx, root)
}
func (p *parkingReader) ChangedPaths(ctx context.Context, root, base, tip string, cited []string) ([]string, error) {
	if p.at == "diff" && p.park != nil {
		fn := p.park
		p.park = nil
		fn()
	}
	return p.inner.ChangedPaths(ctx, root, base, tip, cited)
}
func (p *parkingReader) ReadBlob(ctx context.Context, root, rev, rel string) (io.ReadCloser, error) {
	return p.inner.ReadBlob(ctx, root, rev, rel)
}

type observationFixture struct {
	vFixture
	queries *query.Service
	repoA   *fakeObsRepo
	repoB   *fakeObsRepo
	baseA   string
	baseB   string
	clock   *observationClock
}

func newObservationFixture(t GinkgoTInterface, intent string) *observationFixture {
	GinkgoHelper()
	base := newVerificationFixture(t)
	repoA := newFakeObsRepo("/mem/obs-repo-a/"+sid(), map[string]string{"a.txt": "alpha\n"})
	repoB := newFakeObsRepo("/mem/obs-repo-b/"+sid(), map[string]string{"b.txt": "beta\n"})
	baseA, baseB := repoA.head(), repoB.head()
	base.core.Reader = newFakeObsReader(repoA, repoB)
	clock := &observationClock{now: time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC), step: time.Second}
	base.core.Now = clock.Now
	base.project = "21111111-1111-4111-8111-111111111112"
	base.document = "22121212-1212-4121-8121-121212121212"
	base.version = "23131313-1313-4131-8131-131313131313"
	setID := "24141414-1414-4141-8141-141414141414"
	repoIDA := "71111111-1111-4111-8111-111111111111"
	repoIDB := "72222222-2222-4222-8222-222222222222"
	manifest, e := base.store.Put(context.Background(), strings.NewReader(`{"schema_version":"1.0","version":{"source_intent":null}}`), func(tx app.WriteTx, object domain.Object) error { return nil })
	Expect(e).NotTo(HaveOccurred())
	Expect(base.store.Write(context.Background(), func(tx app.WriteTx) error {
		if e := tx.CreateProject(domain.Project{ID: base.project, Name: "Obs"}); e != nil {
			return e
		}
		if e := tx.CreateDocument(domain.Document{ID: base.document, ProjectID: base.project, Title: "Doc"}); e != nil {
			return e
		}
		if e := tx.CreateContentSet(setID, vsha(nil)); e != nil {
			return e
		}
		if e := tx.SealContentSet(setID); e != nil {
			return e
		}
		if e := tx.PutVersion(domain.Version{ID: base.version, DocumentID: base.document, ContentSetID: setID, Title: "Doc", ViewerProfile: "html_js_v1", SourceBasis: "evidence_recorded", PayloadSHA: vsha(nil), ManifestSHA: manifest.Hash}); e != nil {
			return e
		}
		if e := tx.PutPage(domain.Page{VersionID: base.version, Path: "pages/first.html"}); e != nil {
			return e
		}
		if e := tx.PutPage(domain.Page{VersionID: base.version, Path: "pages/second.html"}); e != nil {
			return e
		}
		if e := tx.PutRegion(domain.Region{VersionID: base.version, PagePath: "pages/first.html", ID: "R1"}); e != nil {
			return e
		}
		if e := tx.PutRegion(domain.Region{VersionID: base.version, PagePath: "pages/second.html", ID: "R2"}); e != nil {
			return e
		}
		srcA := fmt.Sprintf(`{"id":"srcA","kind":"git","retention_mode":"reference_only","repo_id":%q,"object_format":"sha1","exact_revision":%q}`, repoIDA, baseA)
		srcB := fmt.Sprintf(`{"id":"srcB","kind":"git","retention_mode":"reference_only","repo_id":%q,"object_format":"sha1","exact_revision":%q}`, repoIDB, baseB)
		if e := tx.PutSource(domain.Source{VersionID: base.version, ID: "srcA", Metadata: json.RawMessage(srcA)}); e != nil {
			return e
		}
		if e := tx.PutSource(domain.Source{VersionID: base.version, ID: "srcB", Metadata: json.RawMessage(srcB)}); e != nil {
			return e
		}
		if e := tx.PutEvidence(domain.Evidence{VersionID: base.version, ID: "evA", SourceID: "srcA", Metadata: json.RawMessage(`{"id":"evA","source_id":"srcA","capture_status":"reference_only","path":"a.txt"}`)}); e != nil {
			return e
		}
		if e := tx.PutEvidence(domain.Evidence{VersionID: base.version, ID: "evB", SourceID: "srcB", Metadata: json.RawMessage(`{"id":"evB","source_id":"srcB","capture_status":"reference_only","path":"b.txt"}`)}); e != nil {
			return e
		}
		if e := tx.LinkRegionEvidence(base.version, "pages/first.html", "R1", "evA"); e != nil {
			return e
		}
		if e := tx.LinkRegionEvidence(base.version, "pages/second.html", "R2", "evB"); e != nil {
			return e
		}
		return tx.PublishVersion(base.version, 1)
	})).To(Succeed())
	mappings := fmt.Sprintf(
		`{"source_id":"git-1","kind":"git","root_path":%q,"repo_id":%q,"retention_mode":"reference_only","provider_ids":[]},{"source_id":"git-2","kind":"git","root_path":%q,"repo_id":%q,"retention_mode":"reference_only","provider_ids":[]}`,
		repoA.root, repoIDA, repoB.root, repoIDB,
	)
	var cfg map[string]any
	Expect(json.Unmarshal(defaultConfiguration(), &cfg)).To(Succeed())
	projCfg := map[string]any{"sources": json.RawMessage("[" + mappings + "]")}
	if intent != "" {
		projCfg["source_mode_default"] = intent
	}
	cfg["projects"] = map[string]any{base.project: projCfg}
	rawCfg, _ := json.Marshal(cfg)
	Expect(base.store.Write(context.Background(), func(tx app.WriteTx) error {
		cur, e := tx.Configuration()
		if e != nil {
			return e
		}
		return tx.SetConfiguration(domain.Configuration{Revision: cur.Revision, Value: rawCfg, Actor: "fixture"}, cur.Revision)
	})).To(Succeed())
	q := query.New(base.store, base.auth, base.store)
	return &observationFixture{vFixture: *base, queries: q, repoA: repoA, repoB: repoB, baseA: baseA, baseB: baseB, clock: clock}
}

func (f *observationFixture) observe(key, body string) (domain.Response, error) {
	raw := []byte(body)
	if body == "" {
		raw = []byte(`{}`)
	}
	return f.core.Observe(context.Background(), f.token, f.version, key, raw)
}

func (f *observationFixture) applicable(t GinkgoTInterface, q query.AssessmentQuery) map[string]any {
	t.Helper()
	got, e := f.queries.Assessments(context.Background(), f.token, f.version, q)
	ExpectWithOffset(1, e).NotTo(HaveOccurred())
	return got["applicable"].(map[string]any)
}

func (f *observationFixture) coverage(t GinkgoTInterface, setID, attempt string) []map[string]any {
	t.Helper()
	page, e := f.queries.AssessmentCoverage(context.Background(), f.token, f.version, setID, attempt, query.Options{})
	ExpectWithOffset(1, e).NotTo(HaveOccurred())
	return page.Items
}

func (f *observationFixture) triggers(t GinkgoTInterface, targetSetID string) []domain.ReassessmentTrigger {
	t.Helper()
	var out []domain.ReassessmentTrigger
	ExpectWithOffset(1, f.store.Write(context.Background(), func(tx app.WriteTx) error {
		var e error
		out, e = tx.TriggersByTargetSet(f.version, targetSetID)
		return e
	})).To(Succeed())
	return out
}

func (f *observationFixture) sourcesByID(t GinkgoTInterface) map[string]map[string]any {
	t.Helper()
	list, e := f.queries.ProjectSources(context.Background(), f.token, f.project, query.Options{})
	ExpectWithOffset(1, e).NotTo(HaveOccurred())
	out := map[string]map[string]any{}
	for _, item := range list.Items {
		out[item["source_id"].(string)] = item
	}
	return out
}

// Generation helpers (zero disk I/O via skills.Owned()).
func generationService(f *vFixture) *generation.Service {
	owned, e := skills.Owned()
	Expect(e).NotTo(HaveOccurred())
	return generation.New(f.store, f.auth, f.core, domain.GenerationInvocation{
		SkillPath:    "/mem/skills/use-haeryong/SKILL.md",
		SkillSHA:     owned.SHA256,
		SkillVersion: owned.Version,
	}, codex.SemanticRequestSHA)
}

func generationInput(f *vFixture, id string) generation.Request {
	return generation.Request{
		ProjectID:       f.project,
		DocumentPresent: true,
		ProviderID:      "codex",
		Intent:          "draft",
		Prompt:          "Produce a complete source-grounded offline explanation.",
		Sources:         managedRequest(id, "readme.txt"),
	}
}

func generatedIDs(r domain.Response) (string, string) {
	var body struct {
		JobID   string `json:"job_id"`
		DraftID string `json:"draft_id"`
	}
	Expect(json.Unmarshal(r.Body, &body)).To(Succeed())
	return body.JobID, body.DraftID
}

func generationWorkflow(f *vFixture, versions ...string) (string, domain.WorkflowPrincipal, time.Time) {
	GinkgoHelper()
	secret, e := sec.Secret()
	Expect(e).NotTo(HaveOccurred())
	principalID := sid()
	expiry := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	scope := domain.CredentialScope{
		Kind:       "workflow",
		Actions:    []string{"generation.request", "project.read", "version.read", "source.read"},
		ProjectIDs: []string{f.project},
		VersionIDs: versions,
	}
	principal := domain.WorkflowPrincipal{ID: principalID, BindingID: principalID, Active: true, Scope: scope, Revision: 1}
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
		authState, e := tx.AuthState()
		if e != nil {
			return e
		}
		if e := tx.PutWorkflowPrincipal(principal); e != nil {
			return e
		}
		if e := tx.PutWorkflowSelection(domain.WorkflowSelection{BindingID: principalID, PrincipalID: principalID, ProjectID: f.project, ProviderID: "codex", SourceSelection: []byte(`{}`)}, 0); e != nil {
			return e
		}
		p, e := tx.Scope(f.project)
		if e != nil {
			return e
		}
		return tx.PutScopedCredential(domain.ScopedCredential{
			ID:                principalID,
			PrincipalID:       principalID,
			TokenHash:         sec.Verifier("workflow", secret),
			AuthEpoch:         authState.AuthEpoch,
			Scope:             scope,
			MutationProjectID: f.project,
			Permissions:       map[string]int64{f.project: p.Project.PermissionsRevision},
			ConfigRevision:    p.ConfigRevision,
			CreatedAt:         expiry.Add(-time.Hour),
			ExpiresAt:         &expiry,
			Revision:          1,
		})
	})).To(Succeed())
	return secret, principal, expiry
}

func buildZipBytes(files map[string]string, dirs ...string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, d := range dirs {
		if !strings.HasSuffix(d, "/") {
			d += "/"
		}
		_, e := zw.Create(d)
		Expect(e).NotTo(HaveOccurred())
	}
	names := make([]string, 0, len(files))
	for k := range files {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		w, e := zw.Create(k)
		Expect(e).NotTo(HaveOccurred())
		_, e = w.Write([]byte(files[k]))
		Expect(e).NotTo(HaveOccurred())
	}
	Expect(zw.Close()).To(Succeed())
	return buf.Bytes()
}

type admittedDirectoryDriver struct {
	f     *vFixture
	calls int
	files map[string]string
}

func (d *admittedDirectoryDriver) Execute(ctx context.Context, a domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	if e := send(); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	d.calls++
	observed := make([]domain.ProviderInput, 0, len(inputs))
	for _, in := range inputs {
		in.ObservedOrigin = "daemon_supplied"
		observed = append(observed, in)
	}
	if e := ack(work.ProviderProgress{RequestID: fmt.Sprintf("turn-%d", d.calls), SessionID: "thread-1", Observed: observed}); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	files := d.files
	if len(files) == 0 {
		files = map[string]string{"explanation.html": "<html>source-grounded offline fixture</html>"}
	}
	archive := buildZipBytes(files)
	return work.ProviderOutcome{
		State:              "result_saved",
		CompletionObserved: true,
		LocalClosed:        true,
		RequestID:          fmt.Sprintf("turn-%d", d.calls),
		SessionID:          "thread-1",
		Body:               io.NopCloser(bytes.NewReader(archive)),
	}, nil
}
func (*admittedDirectoryDriver) Cancel(context.Context, domain.ProviderAttempt) error { return nil }
func (*admittedDirectoryDriver) Reconcile(context.Context, domain.ProviderAttempt, bool) (work.ProviderOutcome, error) {
	return work.ProviderOutcome{State: "outcome_unknown", LocalClosed: true}, nil
}

func publishedGenerationContext(f *vFixture) domain.ExplanationReference {
	core := generationService(f)
	r, e := core.Start(context.Background(), f.token, sid(), generation.Request{ProjectID: f.project, DocumentPresent: true, ProviderID: "codex", Intent: "publish", Prompt: "Initial useful explanation"})
	Expect(e).NotTo(HaveOccurred())
	job, _ := generatedIDs(r)
	imports := importer.New(f.store, f.auth, f.store, staging.New())
	driver := &admittedDirectoryDriver{f: f}
	p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: imports.PrepareGeneration, Apply: imports.ApplyGeneration}
	Expect(p.Process(context.Background(), job)).To(Succeed())
	page := "explanation.html"
	var ref domain.ExplanationReference
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
		g, e := tx.GenerationIntent(job)
		if e != nil {
			return e
		}
		v, e := tx.PublishedVersion(g.VersionID)
		if e != nil {
			return e
		}
		entry, e := tx.QueryEntry(v.ContentSetID, page)
		if e != nil {
			return e
		}
		ref = domain.ExplanationReference{VersionID: v.ID, PagePath: &page, Hash: entry.Hash}
		return nil
	})).To(Succeed())
	return ref
}
