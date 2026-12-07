package source_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	"haeryong.local/haeryong/internal/adapters/foundation"
	"haeryong.local/haeryong/internal/adapters/gitreader"
	appauth "haeryong.local/haeryong/internal/application/auth"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	generation "haeryong.local/haeryong/internal/application/generation"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
	"haeryong.local/haeryong/skills"
)

func vsha(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }

// fakeReader stands in for the git adapter with in-memory blobs.
type fakeReader struct {
	blobs       map[string]string
	missing     map[string]bool
	rootMissing bool
	hook        func()
}

func (f *fakeReader) ResolveRevision(ctx context.Context, root, revision string) error {
	if f.rootMissing {
		return source.ErrInvalidRoot
	}
	if f.missing[revision] {
		return source.ErrObjectMissing
	}
	return nil
}

func (f *fakeReader) ResolveHead(ctx context.Context, root string) (string, error) {
	return "", source.ErrObjectMissing
}

func (f *fakeReader) ChangedPaths(ctx context.Context, root, base, tip string, cited []string) ([]string, error) {
	return nil, nil
}

func (f *fakeReader) ReadBlob(ctx context.Context, root, revision, path string) (io.ReadCloser, error) {
	if f.hook != nil {
		f.hook()
	}
	content, ok := f.blobs[revision+"\x00"+path]
	if !ok {
		return nil, source.ErrObjectMissing
	}
	return io.NopCloser(strings.NewReader(content)), nil
}

type vFixture struct {
	store    *foundation.Store
	auth     *appauth.Service
	core     *source.Service
	reader   *fakeReader
	token    string
	project  string
	document string
	version  string
	dataDir  string
}

func newVerificationFixture(t GinkgoTInterface) *vFixture {
	GinkgoHelper()
	selection := service.Selection{Profile: "test", DataDir: filepath.Join(t.TempDir(), "library")}
	_, e := service.Initialize(selection)
	Expect(e != nil).To(BeFalse())
	w, e := service.OpenWriter(selection)
	Expect(e != nil).To(BeFalse())
	DeferCleanup(func() { w.Close() })
	store := foundation.New(nil)
	state, closeStore, e := store.Prepare(context.Background(), w.Profile)
	Expect(e != nil && !state.Ready).To(BeFalse(), func() string { return fmt.Sprint(e) })
	DeferCleanup(func() { _ = closeStore() })
	Expect(w.MarkStorageReady(nil)).NotTo(HaveOccurred())
	auth := appauth.New(store)
	clock := &atomic.Int64{}
	clock.Store(time.Now().UnixMilli())
	auth.Now = func() time.Time { return time.UnixMilli(clock.Load()) }
	pairing, e := auth.CreatePairing(context.Background(), "http://127.0.0.1:9270", "owner", "client")
	Expect(e != nil).To(BeFalse())
	op, _ := service.NewID()
	_, e = auth.BootstrapDecide(context.Background(), domain.PairingDecision{ID: pairing.ID, Action: "approve", Code: pairing.Code, Origin: pairing.Origin, ETag: pairing.ETag, OperationID: op})
	Expect(e != nil).To(BeFalse())
	redeemed, e := auth.Poll(context.Background(), pairing.ID, pairing.PollingSecret, pairing.Origin)
	Expect(e != nil || redeemed.Token == "").To(BeFalse(), func() string { return fmt.Sprint(e) })
	reader := &fakeReader{blobs: map[string]string{}, missing: map[string]bool{}}
	core := source.New(store, auth, store, reader)
	return &vFixture{store: store, auth: auth, core: core, reader: reader, token: redeemed.Token, dataDir: selection.DataDir}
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

// buildVersion creates a published version with supplied source/evidence
// metadata rows and a retained snapshot asset when assetPath is set.
func (f *vFixture) buildVersion(sourceMeta, evidenceMeta string, assetPath string, asset []byte) {
	ctx := context.Background()
	// The retained asset object is staged before the ledger transaction:
	// the store writer is not reentrant.
	var assetHash string
	var assetSize int64
	if assetPath != "" {
		object, e := f.store.Put(ctx, strings.NewReader(string(asset)), func(tx app.WriteTx, object domain.Object) error { return nil })
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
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

var gitRevision = strings.Repeat("a1b2c3d4", 5)

func ownerPrincipal(f *vFixture) string {
	record, e := f.auth.Authenticate(context.Background(), f.token)
	ExpectWithOffset(1, e).NotTo(HaveOccurred())
	return record.PrincipalID
}

// stageBodyExpectation runs the real purpose=body upload and seal flow bound
// to one verification operation key.
func stageBodyExpectation(t GinkgoTInterface, f *vFixture, core *importer.Service, key, content string) string {
	t.Helper()
	return stageBodyExpectationAs(t, f, core, f.token, key, []byte(content))
}

// stageBodyExpectationAs stages and seals a body expectation upload under
// token, bound to this fixture's evidence and the consumer key; the bytes may
// be any content, including invalid UTF-8.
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

func int64Ptr(v int64) *int64 { return &v }

func opKey(t GinkgoTInterface) string {
	t.Helper()
	id, e := service.NewID()
	ExpectWithOffset(1, e).NotTo(HaveOccurred())
	return id
}

func generationService(f *vFixture) *generation.Service {
	root, e := filepath.EvalSymlinks(GinkgoT().TempDir())
	Expect(e).NotTo(HaveOccurred())
	path, owned, e := skills.Materialize(root)
	Expect(e).NotTo(HaveOccurred())
	return generation.New(f.store, f.auth, f.core, domain.GenerationInvocation{SkillPath: path, SkillSHA: owned.SHA256, SkillVersion: owned.Version}, codex.SemanticRequestSHA)
}
func generatedIDs(r domain.Response) (string, string) {
	var value struct {
		Job   string `json:"job_id"`
		Draft string `json:"draft_id"`
	}
	Expect(json.Unmarshal(r.Body, &value)).To(Succeed())
	Expect(value.Job).NotTo(BeEmpty())
	Expect(value.Draft).NotTo(BeEmpty())
	return value.Job, value.Draft
}
func generationInput(f *vFixture, id string) generation.Request {
	return generation.Request{ProjectID: f.project, DocumentPresent: true, Intent: "draft", Prompt: "Explain the supplied source with useful linked pages and distinguish unknowns", ProviderID: "codex", Sources: managedRequest(id, "readme.txt")}
}

type admittedDirectoryDriver struct {
	f     *vFixture
	calls int
}

func (d *admittedDirectoryDriver) Execute(ctx context.Context, a domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	d.calls++
	if e := send(); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	observed := []domain.ProviderInput{}
	for _, input := range inputs {
		var object domain.Object
		if e := d.f.store.Write(ctx, func(tx app.WriteTx) error { var e error; object, e = tx.Object(input.Hash); return e }); e != nil {
			return work.ProviderOutcome{LocalClosed: true}, e
		}
		if e := d.f.store.Read(ctx, object, domain.Pin{Kind: "test_read", OwnerID: a.ID}, func(r io.ReadSeeker) error { _, e := io.Copy(io.Discard, r); return e }); e != nil {
			return work.ProviderOutcome{LocalClosed: true}, e
		}
		input.ObservedOrigin = "daemon_supplied"
		observed = append(observed, input)
	}
	if e := ack(work.ProviderProgress{RequestID: "offline-generation-turn", SessionID: "offline-generation-thread", Observed: observed}); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	var tree bytes.Buffer
	z := zip.NewWriter(&tree)
	w, e := z.Create("explanation.html")
	if e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	if _, e = w.Write([]byte("<html>source-grounded offline fixture</html>")); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	if e = z.Close(); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	return work.ProviderOutcome{State: "result_saved", CompletionObserved: true, LocalClosed: true, RequestID: "offline-generation-turn", SessionID: "offline-generation-thread", Body: io.NopCloser(bytes.NewReader(tree.Bytes()))}, nil
}
func (d *admittedDirectoryDriver) Cancel(context.Context, domain.ProviderAttempt) error {
	return domain.ErrReconciliation
}
func (d *admittedDirectoryDriver) Reconcile(context.Context, domain.ProviderAttempt, bool) (work.ProviderOutcome, error) {
	Fail("new generation admission must not query a different attempt")
	return work.ProviderOutcome{}, domain.ErrReconciliation
}

type generationCaptureFiles struct {
	inner  source.FileReader
	before func()
}

func (f *generationCaptureFiles) Open(ctx context.Context, root, path string) (io.ReadCloser, error) {
	if f.before != nil {
		before := f.before
		f.before = nil
		before()
	}
	return f.inner.Open(ctx, root, path)
}
func generationWorkflow(f *vFixture, versions ...string) (string, domain.WorkflowPrincipal, time.Time) {
	token, e := sec.Secret()
	Expect(e).NotTo(HaveOccurred())
	now := time.Now().UTC().Truncate(time.Millisecond)
	expiry := now.Add(time.Second)
	scope := domain.CredentialScope{Kind: "workflow", VersionIDs: versions, ProjectIDs: []string{f.project}, Actions: []string{"generation.request", "source.read", "project.read", "version.read"}}
	p := domain.WorkflowPrincipal{ID: sid(), BindingID: sid(), Active: true, Scope: scope, Revision: 1}
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
		if e := tx.PutWorkflowPrincipal(p); e != nil {
			return e
		}
		if e := tx.PutWorkflowSelection(domain.WorkflowSelection{BindingID: p.BindingID, PrincipalID: p.ID, ProjectID: f.project, ProviderID: "codex", SourceSelection: []byte(`{}`)}, 0); e != nil {
			return e
		}
		state, e := tx.AuthState()
		if e != nil {
			return e
		}
		project, e := tx.Scope(f.project)
		if e != nil {
			return e
		}
		return tx.PutScopedCredential(domain.ScopedCredential{ID: sid(), PrincipalID: p.ID, TokenHash: sec.Verifier("workflow", token), AuthEpoch: state.AuthEpoch, Scope: scope, MutationProjectID: f.project, Permissions: map[string]int64{f.project: project.Project.PermissionsRevision}, ConfigRevision: project.ConfigRevision, CreatedAt: now, ExpiresAt: &expiry, Revision: 1})
	})).To(Succeed())
	f.auth.Now = func() time.Time { return now }
	return token, p, expiry
}

func sealedGenerationBody(f *vFixture, operation string, data []byte) *generation.BodyRef {
	imports := importer.New(f.store, f.auth, f.store, staging.New())
	target, _ := json.Marshal(map[string]any{"action": "generation", "operation_id": operation, "project_id": f.project, "document_id": nil})
	r, e := imports.Create(context.Background(), f.token, sid(), importer.CreateRequest{Purpose: "body", InputMode: "object", Target: target})
	Expect(e).NotTo(HaveOccurred())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	size := int64(len(data))
	hash := vsha(data)
	ack, e := imports.Put(context.Background(), f.token, created.ID, importer.Chunk{Path: "_input", Kind: "file", Hash: hash, Length: &size, Final: true}, bytes.NewReader(data))
	Expect(e).NotTo(HaveOccurred())
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, e = imports.Complete(context.Background(), f.token, created.ID, sid(), cp)
	Expect(e).NotTo(HaveOccurred())
	var response struct {
		Job string `json:"job_id"`
	}
	Expect(json.Unmarshal(r.Body, &response)).To(Succeed())
	Expect(imports.Process(context.Background(), response.Job)).To(Succeed())
	return &generation.BodyRef{ID: created.ID, Hash: hash, Size: strconv.FormatInt(size, 10), MediaType: "text/plain"}
}

// bumpConfig commits a new configuration revision with the same value.
func bumpConfig(t GinkgoTInterface, f *vFixture) {
	t.Helper()
	ExpectWithOffset(1, f.store.Write(context.Background(), func(tx app.WriteTx) error {
		current, e := tx.Configuration()
		if e != nil {
			return e
		}
		return tx.SetConfiguration(domain.Configuration{Revision: current.Revision, Value: current.Value, Actor: "fixture"}, current.Revision)
	})).To(Succeed())
}

// observationClock steps every read so run stamps order deterministically.
type observationClock struct {
	now  time.Time
	step time.Duration
}

func (c *observationClock) Now() time.Time {
	stamp := c.now
	c.now = c.now.Add(c.step)
	return stamp
}

// obsRepo is one disposable synthetic Git repository under TMPDIR with real
// hashes (fixtures.md rule).
type obsRepo struct {
	root string
}

func (r *obsRepo) git(t GinkgoTInterface, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.root
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=fixture", "GIT_AUTHOR_EMAIL=fixture@example.invalid", "GIT_COMMITTER_NAME=fixture", "GIT_COMMITTER_EMAIL=fixture@example.invalid")
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &out
	ExpectWithOffset(1, cmd.Run()).To(Succeed(), "git %v: %s", args, out.String())
	return strings.TrimSpace(out.String())
}

func newObsRepo(t GinkgoTInterface, files map[string]string) *obsRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		Skip("git binary unavailable")
	}
	repo := &obsRepo{root: t.TempDir()}
	repo.git(t, "init", "--initial-branch=main")
	repo.write(t, files)
	repo.git(t, "add", "-A")
	repo.git(t, "commit", "-m", "base")
	return repo
}

func (r *obsRepo) write(t GinkgoTInterface, files map[string]string) {
	t.Helper()
	for path, content := range files {
		ExpectWithOffset(1, os.MkdirAll(filepath.Dir(filepath.Join(r.root, path)), 0o755)).To(Succeed())
		ExpectWithOffset(1, os.WriteFile(filepath.Join(r.root, path), []byte(content), 0o644)).To(Succeed())
	}
}

func (r *obsRepo) commit(t GinkgoTInterface, files map[string]string) string {
	t.Helper()
	r.write(t, files)
	r.git(t, "add", "-A")
	r.git(t, "commit", "-m", "advance")
	return r.head(t)
}

func (r *obsRepo) head(t GinkgoTInterface) string {
	t.Helper()
	return r.git(t, "rev-parse", "HEAD")
}

func (r *obsRepo) reset(t GinkgoTInterface, revision string) {
	t.Helper()
	r.git(t, "reset", "--hard", revision)
}

func (r *obsRepo) breakRoot(t GinkgoTInterface) {
	t.Helper()
	ExpectWithOffset(1, os.RemoveAll(r.root)).To(Succeed())
}

const (
	repoAID = "77777777-7777-4777-8777-777777777777"
	repoBID = "88888888-8888-4888-8888-888888888888"
)

// observationFixture reuses the verification fixture's store/auth/token with
// the real git reader, a stepping clock and the query/configuration composers.
type observationFixture struct {
	vFixture
	clock    *observationClock
	repoA    *obsRepo
	repoB    *obsRepo
	baseA    string
	baseB    string
	queries  *query.Service
	statuses *appconfig.Service
}

// observationOptions varies the observed version's layout.
type observationOptions struct {
	noPages  bool
	manifest string
	layouts  []observationLayout
}

// observationLayout adds authored rows before publication; prepare runs
// first, outside the ledger transaction (repository commits).
type observationLayout struct {
	prepare func(f *observationFixture)
	rows    func(f *observationFixture, tx app.WriteTx) error
}

// withLayout adds a layout variant to the observed version.
func withLayout(prepare func(f *observationFixture), rows func(f *observationFixture, tx app.WriteTx) error) observationOption {
	return func(o *observationOptions) {
		o.layouts = append(o.layouts, observationLayout{prepare: prepare, rows: rows})
	}
}

type observationOption func(*observationOptions)

// withoutPages publishes the version without HTML pages (one whole-version
// unit, plan §7.6).
func withoutPages() observationOption {
	return func(o *observationOptions) { o.noPages = true }
}

// withManifest stores the given normalized manifest for the version.
func withManifest(raw string) observationOption {
	return func(o *observationOptions) { o.manifest = raw }
}

func newObservationFixture(t GinkgoTInterface, mode string, options ...observationOption) *observationFixture {
	GinkgoHelper()
	return newObservationBase(t, mode, *newVerificationFixture(t), options...)
}

func newObservationBase(t GinkgoTInterface, mode string, base vFixture, options ...observationOption) *observationFixture {
	GinkgoHelper()
	opts := observationOptions{manifest: `{"schema_version":"1.0","version":{"source_intent":null}}`}
	for _, option := range options {
		option(&opts)
	}
	f := &observationFixture{}
	f.vFixture = base
	if mode == "" {
		mode = "pinned"
	}
	f.repoA = newObsRepo(t, map[string]string{"a.txt": "alpha\n"})
	f.repoB = newObsRepo(t, map[string]string{"b.txt": "beta\n"})
	f.baseA, f.baseB = f.repoA.head(t), f.repoB.head(t)
	f.clock = &observationClock{now: time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC), step: 10 * time.Millisecond}
	f.core = source.New(f.store, f.auth, f.store, gitreader.New())
	f.core.Now = f.clock.Now
	f.queries = query.New(f.store, f.auth, f.store)
	f.statuses = appconfig.New(f.store, f.auth, nil)
	f.buildObservedVersion(t, mode, opts)
	return f
}

// buildObservedVersion publishes a version citing two git sources with two
// pages, one anchored region per page, and configures both mappings plus the
// project's source_mode_default.
func (f *observationFixture) buildObservedVersion(t GinkgoTInterface, mode string, opts observationOptions) {
	t.Helper()
	ctx := context.Background()
	f.project, f.document, f.version = "21111111-1111-4111-8111-111111111121", "22121212-1212-4121-8121-121212121222", "23131313-1313-4131-8131-131313131333"
	// Stage the normalized manifest object before the ledger transaction
	// (the store writer is not reentrant).
	manifest, e := f.store.Put(ctx, strings.NewReader(opts.manifest), func(tx app.WriteTx, object domain.Object) error { return nil })
	Expect(e).NotTo(HaveOccurred())
	for _, layout := range opts.layouts {
		if layout.prepare != nil {
			layout.prepare(f)
		}
	}
	sourceA := `{"id":"srcA","kind":"git","retention_mode":"reference_only","repo_id":"` + repoAID + `","object_format":"sha1","exact_revision":"` + f.baseA + `"}`
	sourceB := `{"id":"srcB","kind":"git","retention_mode":"reference_only","repo_id":"` + repoBID + `","object_format":"sha1","exact_revision":"` + f.baseB + `"}`
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		if e := tx.CreateProject(domain.Project{ID: f.project, Name: "Observed"}); e != nil {
			return e
		}
		if e := tx.CreateDocument(domain.Document{ID: f.document, ProjectID: f.project, Title: "Observed"}); e != nil {
			return e
		}
		if e := tx.CreateContentSet("24141414-1414-4141-8141-141414141444", vsha(nil)); e != nil {
			return e
		}
		if e := tx.SealContentSet("24141414-1414-4141-8141-141414141444"); e != nil {
			return e
		}
		if e := tx.PutVersion(domain.Version{ID: f.version, DocumentID: f.document, ContentSetID: "24141414-1414-4141-8141-141414141444", Title: "Observed", ViewerProfile: "html_js_v1", SourceBasis: "evidence_recorded", PayloadSHA: vsha(nil), ManifestSHA: manifest.Hash}); e != nil {
			return e
		}
		for id, meta := range map[string]string{"srcA": sourceA, "srcB": sourceB} {
			if e := tx.PutSource(domain.Source{VersionID: f.version, ID: id, Metadata: json.RawMessage(meta)}); e != nil {
				return e
			}
		}
		if e := tx.PutEvidence(domain.Evidence{VersionID: f.version, ID: "evA", SourceID: "srcA", Metadata: json.RawMessage(`{"id":"evA","source_id":"srcA","capture_status":"reference_only","path":"a.txt"}`)}); e != nil {
			return e
		}
		if e := tx.PutEvidence(domain.Evidence{VersionID: f.version, ID: "evB", SourceID: "srcB", Metadata: json.RawMessage(`{"id":"evB","source_id":"srcB","capture_status":"reference_only","path":"b.txt"}`)}); e != nil {
			return e
		}
		if opts.noPages {
			return f.publishWithLayouts(tx, opts)
		}
		for _, page := range []string{"pages/first.html", "pages/second.html"} {
			if e := tx.PutPage(domain.Page{VersionID: f.version, Path: page}); e != nil {
				return e
			}
		}
		if e := tx.PutRegion(domain.Region{VersionID: f.version, PagePath: "pages/first.html", ID: "R1"}); e != nil {
			return e
		}
		if e := tx.PutRegion(domain.Region{VersionID: f.version, PagePath: "pages/second.html", ID: "R2"}); e != nil {
			return e
		}
		if e := tx.LinkRegionEvidence(f.version, "pages/first.html", "R1", "evA"); e != nil {
			return e
		}
		if e := tx.LinkRegionEvidence(f.version, "pages/second.html", "R2", "evB"); e != nil {
			return e
		}
		return f.publishWithLayouts(tx, opts)
	})).To(Succeed())
	f.configureObservation(t, mode, true)
}

// publishWithLayouts adds the layout rows, then publishes the version.
func (f *observationFixture) publishWithLayouts(tx app.WriteTx, opts observationOptions) error {
	for _, layout := range opts.layouts {
		if layout.rows != nil {
			if e := layout.rows(f, tx); e != nil {
				return e
			}
		}
	}
	return tx.PublishVersion(f.version, 1)
}

// configureObservation installs both mappings and the mode default; gitB
// controls whether the second mapping exists.
func (f *observationFixture) configureObservation(t GinkgoTInterface, mode string, gitB bool) {
	t.Helper()
	mappings := []map[string]any{obsMapping("git-1", f.repoA.root, repoAID)}
	if gitB {
		mappings = append(mappings, obsMapping("git-2", f.repoB.root, repoBID))
	}
	f.configureMappings(t, mode, mappings...)
}

// obsMapping is one configured git source mapping.
func obsMapping(id, root, repo string) map[string]any {
	return map[string]any{"source_id": id, "kind": "git", "root_path": root, "repo_id": repo, "retention_mode": "reference_only", "provider_ids": []string{}}
}

// configureMappings installs exactly the given mappings and the mode default.
func (f *observationFixture) configureMappings(t GinkgoTInterface, mode string, mappings ...map[string]any) {
	t.Helper()
	sources := []any{}
	for _, mapping := range mappings {
		sources = append(sources, mapping)
	}
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
		current, e := tx.Configuration()
		if e != nil {
			return e
		}
		var config map[string]any
		Expect(json.Unmarshal(current.Value, &config)).NotTo(HaveOccurred())
		config["projects"] = map[string]any{f.project: map[string]any{"source_mode_default": mode, "sources": sources}}
		raw, e := json.Marshal(config)
		if e != nil {
			return e
		}
		return tx.SetConfiguration(domain.Configuration{Revision: current.Revision, Value: raw, Actor: "fixture"}, current.Revision)
	})).To(Succeed())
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
	out, e := f.queries.Assessments(context.Background(), f.token, f.version, q)
	ExpectWithOffset(1, e).NotTo(HaveOccurred(), fmt.Sprint(e))
	raw, _ := json.Marshal(out)
	var view struct {
		Items      []map[string]any `json:"items"`
		Applicable map[string]any   `json:"applicable"`
	}
	ExpectWithOffset(1, json.Unmarshal(raw, &view)).NotTo(HaveOccurred())
	ExpectWithOffset(1, view.Items).To(BeEmpty(), "EPIC-004 writes no assessment rows")
	return view.Applicable
}

func (f *observationFixture) coverage(t GinkgoTInterface, setID, attempt string) []map[string]any {
	t.Helper()
	list, e := f.queries.AssessmentCoverage(context.Background(), f.token, f.version, setID, attempt, query.Options{})
	ExpectWithOffset(1, e).NotTo(HaveOccurred(), fmt.Sprint(e))
	return list.Items
}

func (f *observationFixture) triggers(t GinkgoTInterface, target string) []domain.ReassessmentTrigger {
	t.Helper()
	var rows []domain.ReassessmentTrigger
	ExpectWithOffset(1, f.store.Write(context.Background(), func(tx app.WriteTx) error {
		var e error
		rows, e = tx.TriggersByTargetSet(f.version, target)
		return e
	})).To(Succeed())
	return rows
}

func mapString(value any) string {
	text, _ := value.(string)
	return text
}

// parkingReader parks one stage of the reader port so a crash underneath the
// observation protocol is reproducible.
type parkingReader struct {
	inner source.Reader
	at    string
	park  func()
}

func (p *parkingReader) ResolveRevision(ctx context.Context, root, revision string) error {
	return p.inner.ResolveRevision(ctx, root, revision)
}

func (p *parkingReader) ResolveHead(ctx context.Context, root string) (string, error) {
	if p.at == "resolve" {
		park := p.park
		p.park = nil
		if park != nil {
			park()
		}
	}
	return p.inner.ResolveHead(ctx, root)
}

func (p *parkingReader) ChangedPaths(ctx context.Context, root, base, tip string, cited []string) ([]string, error) {
	if p.at == "diff" {
		park := p.park
		p.park = nil
		if park != nil {
			park()
		}
	}
	return p.inner.ChangedPaths(ctx, root, base, tip, cited)
}

func (p *parkingReader) ReadBlob(ctx context.Context, root, revision, path string) (io.ReadCloser, error) {
	return p.inner.ReadBlob(ctx, root, revision, path)
}

// crashObservationDuring runs one observation until its reader parks, closes
// the store underneath it like a process crash and joins the crashed run.
func crashObservationDuring(f *observationReopenFixture, key string, parked <-chan struct{}, release chan<- struct{}) {
	GinkgoHelper()
	done := make(chan struct{})
	go func() {
		defer GinkgoRecover()
		defer close(done)
		_, _ = f.core.Observe(context.Background(), f.token, f.version, key, []byte(`{}`))
	}()
	<-parked
	Expect(f.closeStore()).To(Succeed())
	close(release)
	<-done
}

// observationReopenFixture rebuilds the observation fixture over one profile
// so the store can be closed and reopened (real restart sweeps, S11).
type observationReopenFixture struct {
	observationFixture
	selection  service.Selection
	closeStore func() error
}

func newObservationReopenFixture(t GinkgoTInterface, mode string) *observationReopenFixture {
	GinkgoHelper()
	rf := newReopenFixture(t)
	f := newObservationBase(t, mode, rf.vFixture)
	return &observationReopenFixture{observationFixture: *f, selection: rf.selection, closeStore: rf.closeStore}
}

// restartObservation closes and reopens the profile and runs the startup
// sweep like the daemon wiring (S11 pattern).
func (f *observationReopenFixture) restartObservation(t GinkgoTInterface) {
	t.Helper()
	Expect(f.closeStore()).To(Succeed())
	profile, e := service.Load(f.selection)
	Expect(e).NotTo(HaveOccurred())
	store := foundation.New(nil)
	state, closeStore, e := store.Prepare(context.Background(), profile)
	Expect(e).NotTo(HaveOccurred())
	Expect(state.Ready).To(BeTrue())
	f.closeStore = closeStore
	DeferCleanup(func() { _ = closeStore() })
	f.store = store
	f.auth = appauth.New(store)
	f.core = source.New(store, f.auth, store, gitreader.New())
	f.core.Now = f.clock.Now
	f.queries = query.New(store, f.auth, store)
	f.statuses = appconfig.New(store, f.auth, nil)
	Expect(f.core.Recover(context.Background())).To(Succeed())
}

// reopenFixture rebuilds a source fixture over one profile so the store can
// be closed and reopened (S11: real restart sweeps).
type reopenFixture struct {
	vFixture
	selection  service.Selection
	closeStore func() error
}

func newReopenFixture(t GinkgoTInterface) *reopenFixture {
	GinkgoHelper()
	selection := service.Selection{Profile: "test", DataDir: t.TempDir() + "/library"}
	_, e := service.Initialize(selection)
	Expect(e).NotTo(HaveOccurred())
	w, e := service.OpenWriter(selection)
	Expect(e).NotTo(HaveOccurred())
	DeferCleanup(func() { w.Close() })
	f := &reopenFixture{selection: selection}
	f.open(t, w)
	return f
}

func (f *reopenFixture) openProfile(t GinkgoTInterface, profile service.Profile) {
	GinkgoHelper()
	f.openProfileInner(t, profile)
}

func (f *reopenFixture) open(t GinkgoTInterface, w *service.LockedProfile) {
	GinkgoHelper()
	f.openProfileInner(t, w.Profile)
}

func (f *reopenFixture) openProfileInner(t GinkgoTInterface, profile service.Profile) {
	GinkgoHelper()
	store := foundation.New(nil)
	state, closeStore, e := store.Prepare(context.Background(), profile)
	Expect(e).NotTo(HaveOccurred())
	Expect(state.Ready).To(BeTrue())
	f.closeStore = closeStore
	DeferCleanup(func() { _ = closeStore() })
	Expect(profile == service.Profile{}).To(BeFalse())
	f.store = store
	f.auth = appauth.New(store)
	f.auth.Now = time.Now
	f.reader = &fakeReader{blobs: map[string]string{}, missing: map[string]bool{}}
	f.core = source.New(store, f.auth, store, f.reader)
	f.dataDir = f.selection.DataDir
	if f.token == "" {
		pairing, e := f.auth.CreatePairing(context.Background(), "http://127.0.0.1:9270", "owner", "client")
		Expect(e).NotTo(HaveOccurred())
		op, _ := service.NewID()
		_, e = f.auth.BootstrapDecide(context.Background(), domain.PairingDecision{ID: pairing.ID, Action: "approve", Code: pairing.Code, Origin: pairing.Origin, ETag: pairing.ETag, OperationID: op})
		Expect(e).NotTo(HaveOccurred())
		redeemed, e := f.auth.Poll(context.Background(), pairing.ID, pairing.PollingSecret, pairing.Origin)
		Expect(e).NotTo(HaveOccurred())
		f.token = redeemed.Token
	}
}

// restart closes the store and reopens it over the same profile, running the
// startup sweep like the daemon wiring does.
func (f *reopenFixture) restart(t GinkgoTInterface) {
	GinkgoHelper()
	Expect(f.closeStore()).To(Succeed())
	profile, e := service.Load(f.selection)
	Expect(e).NotTo(HaveOccurred())
	f.openProfile(t, profile)
	Expect(f.core.Recover(context.Background())).To(Succeed())
}

// seedScopedSourceReader issues a scoped credential with version.read and
// source.read for this fixture's version/project.
func seedScopedSourceReader(t GinkgoTInterface, f *vFixture) string {
	t.Helper()
	secret, e := sec.Secret()
	ExpectWithOffset(1, e).NotTo(HaveOccurred())
	principal := "a1400000-0000-4000-8000-0000000000ff"
	scope := domain.CredentialScope{Kind: "workflow", Actions: []string{"version.read", "source.read"}, ProjectIDs: []string{f.project}, VersionIDs: []string{f.version}}
	ExpectWithOffset(1, f.store.Write(context.Background(), func(tx app.WriteTx) error {
		state, e := tx.AuthState()
		if e != nil {
			return e
		}
		if e := tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{ID: principal, BindingID: principal, Active: true, Scope: scope, Revision: 1}); e != nil {
			return e
		}
		// This fixture performs fresh capture, so retain both issuer-selected
		// output authority and its current remembered project restriction.
		if e := tx.PutWorkflowSelection(domain.WorkflowSelection{BindingID: principal, PrincipalID: principal, ProjectID: f.project, ProviderID: "codex", SourceSelection: []byte(`{}`)}, 0); e != nil {
			return e
		}
		p, e := tx.Scope(f.project)
		if e != nil {
			return e
		}
		return tx.PutScopedCredential(domain.ScopedCredential{ID: principal, PrincipalID: principal, TokenHash: sec.Verifier("workflow", secret), AuthEpoch: state.AuthEpoch, Scope: scope, MutationProjectID: f.project, Permissions: map[string]int64{f.project: p.Project.PermissionsRevision}, ConfigRevision: p.ConfigRevision, CreatedAt: time.Now().UTC().Truncate(time.Millisecond), Revision: 1})
	})).To(Succeed())
	return secret
}

// blockingBytes parks inside the first read's consumer — after the inner
// read acquired its intent-owned pin — so a crash with that pin in flight is
// reproducible (S11).
type blockingBytes struct {
	inner source.Bytes
	park  func()
}

func (b *blockingBytes) Read(ctx context.Context, object domain.Object, pin domain.Pin, consume func(io.ReadSeeker) error) error {
	park := b.park
	b.park = nil
	if park == nil {
		return b.inner.Read(ctx, object, pin, consume)
	}
	return b.inner.Read(ctx, object, pin, func(reader io.ReadSeeker) error {
		park()
		return consume(reader)
	})
}

// crashDuring runs one check until it parks, closes the store underneath it
// like a process crash, lets the check finish against the closed store and
// joins it, so the crashed execution never overlaps the recovery (S11).
func (f *reopenFixture) crashDuring(key string, body []byte, parked <-chan struct{}, release chan<- struct{}) {
	GinkgoHelper()
	done := make(chan struct{})
	go func() {
		defer GinkgoRecover()
		defer close(done)
		_, _ = f.core.Verify(context.Background(), f.token, f.version, "ev", key, body)
	}()
	<-parked
	Expect(f.closeStore()).To(Succeed())
	close(release)
	<-done
}

// expectCrashState observes the crash before any sweep: the intent is open
// and still owns at least one pin.
func (f *reopenFixture) expectCrashState(t GinkgoTInterface, key string) {
	GinkgoHelper()
	probe, closeProbe := f.reopenStore(t)
	Expect(f.intentOpen(probe, key)).To(BeTrue(), "the crashed check left an open intent")
	pins, _, e := probe.SourceCheckObservations(context.Background())
	Expect(e).NotTo(HaveOccurred())
	Expect(pins).To(BeNumerically(">=", 1), "the crash left an intent-owned pin")
	Expect(closeProbe()).To(Succeed())
}

// expectSwept runs the startup sweep like the daemon wiring and asserts the
// settled state: failed intent and receipt with the recorded reason, no pin,
// no read and no verification row.
func (f *reopenFixture) expectSwept(t GinkgoTInterface, key string) {
	GinkgoHelper()
	store, _ := f.reopenStore(t)
	auth := appauth.New(store)
	core := source.New(store, auth, store, &fakeReader{})
	Expect(core.Recover(context.Background())).To(Succeed())
	receipt, e := auth.Operation(context.Background(), f.token, key)
	Expect(e).NotTo(HaveOccurred())
	Expect(receipt.State).To(Equal("failed"))
	Expect(receipt.Response.Status).To(Equal(503))
	Expect(string(receipt.Response.Body)).To(ContainSubstring("interrupted_before_commit"))
	Expect(f.intentOpen(store, key)).To(BeFalse())
	owner, e := auth.Authenticate(context.Background(), f.token)
	Expect(e).NotTo(HaveOccurred())
	var intent domain.CheckIntent
	Expect(store.Write(context.Background(), func(tx app.WriteTx) error {
		var e error
		intent, e = tx.CheckIntentByOperation(owner.PrincipalID, key)
		return e
	})).To(Succeed())
	Expect(intent.State).To(Equal("failed"))
	Expect(intent.FailureReason).To(Equal("interrupted_before_commit"))
	pins, refs, e := store.SourceCheckObservations(context.Background())
	Expect(e).NotTo(HaveOccurred())
	Expect(pins).To(Equal(0), "no intent-owned pin survives the sweep")
	Expect(refs).To(Equal(0))
	reads, e := store.SourceCheckReads(context.Background())
	Expect(e).NotTo(HaveOccurred())
	Expect(reads).To(Equal(0), "no read row for the crashed check")
	var rows int
	Expect(store.Write(context.Background(), func(tx app.WriteTx) error {
		history, e := tx.Verifications(f.version, "ev", "", "", 10)
		rows = len(history)
		return e
	})).To(Succeed())
	Expect(rows).To(Equal(0), "no verification row for the crashed check")
}

// reopenStore opens the profile's store again without running the sweep.
func (f *reopenFixture) reopenStore(t GinkgoTInterface) (*foundation.Store, func() error) {
	GinkgoHelper()
	store := foundation.New(nil)
	state, closeStore, e := store.Prepare(context.Background(), mustProfile(t, f))
	Expect(e).NotTo(HaveOccurred())
	Expect(state.Ready).To(BeTrue())
	DeferCleanup(func() { _ = closeStore() })
	return store, closeStore
}

func (f *reopenFixture) intentOpen(store *foundation.Store, operationID string) bool {
	open := false
	Expect(store.Write(context.Background(), func(tx app.WriteTx) error {
		intents, e := tx.OpenCheckIntents()
		if e != nil {
			return e
		}
		for _, intent := range intents {
			if intent.OperationID == operationID {
				open = true
			}
		}
		return nil
	})).To(Succeed())
	return open
}

func mustProfile(t GinkgoTInterface, f *reopenFixture) service.Profile {
	t.Helper()
	profile, e := service.Load(f.selection)
	Expect(e).NotTo(HaveOccurred())
	return profile
}
