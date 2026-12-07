package importer_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	"haeryong.local/haeryong/internal/adapters/contentstore"
	"haeryong.local/haeryong/internal/adapters/foundation"
	"haeryong.local/haeryong/internal/adapters/gitreader"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	httprenderer "haeryong.local/haeryong/internal/adapters/http/renderer"
	httpv1 "haeryong.local/haeryong/internal/adapters/http/v1"
	sourcefiles "haeryong.local/haeryong/internal/adapters/source"
	"haeryong.local/haeryong/internal/adapters/sqlite"
	auth "haeryong.local/haeryong/internal/application/auth"
	generation "haeryong.local/haeryong/internal/application/generation"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/questions"
	"haeryong.local/haeryong/internal/application/render"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
	"haeryong.local/haeryong/internal/testutil/portband"
	"haeryong.local/haeryong/skills"
)

var ctx = context.Background()

type fixture struct {
	store                  *foundation.Store
	core                   *importer.Service
	auth                   *auth.Service
	token, project, dbPath string
	dbFault                func(sqlite.Boundary) error
	profile                service.Profile
	closeStore             func() error
}

func newFixture(t GinkgoTInterface) *fixture {
	GinkgoHelper()
	selection := service.Selection{Profile: "test", DataDir: filepath.Join(t.TempDir(), "library")}
	{
		_, e := service.Initialize(selection)
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

	w, e := service.OpenWriter(selection)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	DeferCleanup(func() { w.Close() })
	{
		e := w.PrepareStorageBootstrap(nil)
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

	f := &fixture{dbPath: filepath.Join(selection.DataDir, "storage", "library.sqlite")}
	f.store = foundation.New(func(b sqlite.Boundary) error {
		if f.dbFault != nil {
			return f.dbFault(b)
		}
		return nil
	})
	_, closeStore, e := f.store.Prepare(ctx, w.Profile)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	f.closeStore = closeStore
	DeferCleanup(func() { f.closeStore() })
	{
		e := w.MarkStorageReady(nil)
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

	f.profile = w.Profile
	f.auth = auth.New(f.store)
	f.core = importer.New(f.store, f.auth, f.store, staging.New())
	h, e := f.store.Health(ctx)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	f.project = h.Library.UnfiledProjectID
	p, e := f.auth.CreatePairing(ctx, "http://127.0.0.1:9270", "labelled importer fixture", "test")
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	{

		_, e := f.auth.BootstrapDecide(ctx, domain.PairingDecision{ID: p.ID, Code: p.Code, Origin: p.Origin, ETag: p.ETag, OperationID: key(t), Action: "approve"})
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

	poll, e := f.auth.Poll(ctx, p.ID, p.PollingSecret, p.Origin)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	f.token = poll.Token
	return f
}
func key(t GinkgoTInterface) string {
	GinkgoHelper()
	id, e := service.NewID()
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	return id
}
func decoded(t GinkgoTInterface, r domain.Response) map[string]string {
	GinkgoHelper()
	var values map[string]json.RawMessage
	Expect(json.Unmarshal(r.Body, &values)).To(Succeed())
	delete(values, "context_refs")
	out := make(map[string]string, len(values))
	for name, raw := range values {
		var value string
		Expect(json.Unmarshal(raw, &value)).To(Succeed())
		out[name] = value
	}
	return out
}
func (f *fixture) pendingSeal(t GinkgoTInterface, doc *string, content string) (string, string, domain.Checkpoint) {
	GinkgoHelper()
	target, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": doc})
	r, e := f.core.Create(ctx, f.token, key(t), importer.CreateRequest{Purpose: "result", InputMode: "directory", SelectionName: "ordinary result", Target: target})
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	var created struct {
		ID string `json:"upload_id"`
	}
	_ = json.Unmarshal(r.Body, &created)
	hash := sha256.Sum256([]byte(content))
	length := int64(len(content))
	ack, e := f.core.Put(ctx, f.token, created.ID, importer.Chunk{Path: "hello.html", Kind: "file", Hash: hex.EncodeToString(hash[:]), Length: &length, Final: true}, bytes.NewBufferString(content))
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, e = f.core.Complete(ctx, f.token, created.ID, key(t), cp)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	job := decoded(t, r)["job_id"]
	return created.ID, job, cp
}
func (f *fixture) sealed(t GinkgoTInterface, doc *string, content string) string {
	u, j, _ := f.pendingSeal(t, doc, content)
	{
		e := f.core.Process(ctx, j)
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

	return u
}

func (f *fixture) imported(t GinkgoTInterface, upload, version string) (string, string) {
	GinkgoHelper()
	r, e := f.core.Import(ctx, f.token, key(t), importer.ImportRequest{UploadID: upload, DocumentPresent: true, VersionID: version})
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	job := decoded(t, r)["job_id"]
	{
		e := f.core.Process(ctx, job)
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

	j, e := f.store.Job(ctx, job)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	var result map[string]any
	Expect(json.Unmarshal(j.Result, &result) != nil).To(BeFalse(), func() string { return fmt.Sprint("missing actual job result") })

	return result["document_id"].(string), result["version_id"].(string)
}

type barrierStore struct {
	app.Store
	calls        int
	beforeSecond func()
}

func (s *barrierStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	s.calls++
	if s.calls == 2 {
		s.beforeSecond()
	}
	return s.Store.Write(ctx, fn)
}

func (f *fixture) filesFault(t GinkgoTInterface, hook func(contentstore.Boundary) error) {
	GinkgoHelper()
	objects, e := contentstore.New(filepath.Dir(f.dbPath), contentstore.WithFault(hook))
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	DeferCleanup(func() { objects.Close() })
	f.store.Objects = objects
}

func encodedTest(value any) []byte { b, _ := json.Marshal(value); return b }

type repeatBytes struct{ remaining int64 }

func (r *repeatBytes) Read(p []byte) (int, error) {
	if r.remaining == 0 {
		return 0, io.EOF
	}
	n := len(p)
	if int64(n) > r.remaining {
		n = int(r.remaining)
	}
	for i := 0; i < n; i++ {
		p[i] = 'q'
	}
	r.remaining -= int64(n)
	return n, nil
}

func objectSize(t GinkgoTInterface, store *foundation.Store, hash string) int64 {
	GinkgoHelper()
	var object domain.Object
	{
		e := store.Write(ctx, func(tx app.WriteTx) error { var e error; object, e = tx.Object(hash); return e })
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

	return object.Size
}

type postPutBytes struct {
	importer.Bytes
	after func()
}

func (b *postPutBytes) Put(ctx context.Context, r io.Reader, commit func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	o, err := b.Bytes.Put(ctx, r, commit)
	if err == nil && b.after != nil {
		fn := b.after
		b.after = nil
		fn()
	}
	return o, err
}
func pinCount(t GinkgoTInterface, f *fixture, kind, owner string) int {
	GinkgoHelper()
	u := url.URL{Scheme: "file", Path: f.dbPath}
	q := u.Query()
	q.Set("mode", "ro")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

	defer db.Close()
	var n int
	{
		err = db.QueryRow("SELECT count(*) FROM object_pins WHERE owner_kind=? AND owner_id=?", kind, owner).Scan(&n)
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	}

	return n
}

func (f *fixture) reopen(t GinkgoTInterface) {
	GinkgoHelper()
	{
		err := f.closeStore()
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	}

	_, closeStore, err := f.store.Prepare(ctx, f.profile)
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

	f.closeStore = closeStore
}

type interruptAfterEntryCodec struct {
	importer.Codec
	stop context.CancelFunc
}

func (c interruptAfterEntryCodec) Expand(ctx context.Context, r io.ReaderAt, size int64, emit func(importer.EntryInput, io.Reader) error) error {
	return c.Codec.Expand(ctx, r, size, func(entry importer.EntryInput, input io.Reader) error {
		if e := emit(entry, input); e != nil {
			return e
		}
		c.stop()
		return nil
	})
}

type authoringFixture struct {
	*fixture
	a        *importer.Authoring
	checkout string
	view     importer.AuthoringView
}

func newAuthoringFixture() *authoringFixture {
	f := newFixture(GinkgoT())
	a := &importer.Authoring{Core: f.core, Profile: f.profile, Instance: key(GinkgoT())}
	out := &authoringFixture{fixture: f, a: a, checkout: GinkgoT().TempDir()}
	r, e := a.Request(ctx, f.token, key(GinkgoT()), out.checkout, importer.AuthoringRequest{Action: "open", ProjectID: f.project})
	Expect(e).To(Succeed())
	Expect(json.Unmarshal(r.Body, &out.view)).To(Succeed())
	return out
}
func (f *authoringFixture) write(path, body string) {
	dest := filepath.Join(f.view.AbsolutePath, path)
	Expect(os.MkdirAll(filepath.Dir(dest), 0700)).To(Succeed())
	Expect(os.WriteFile(dest, []byte(body), 0600)).To(Succeed())
}
func (f *authoringFixture) submit(operation string) (domain.Response, error) {
	digest, e := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
	Expect(e).To(Succeed())
	return f.a.Request(ctx, f.token, operation, f.checkout, importer.AuthoringRequest{Action: "submit", Precondition: &f.view.Precondition, SubmittedDigest: digest, Title: "local plan"})
}
func (f *authoringFixture) saved(r domain.Response) domain.DraftView {
	var out struct {
		Work  importer.AuthoringView `json:"work"`
		Draft domain.DraftView       `json:"draft"`
	}
	Expect(json.Unmarshal(r.Body, &out)).To(Succeed())
	path := f.view.AbsolutePath
	f.view = out.Work
	f.view.AbsolutePath = path
	return out.Draft
}

func authoringFileBytes(f *fixture, set string) map[string]string {
	GinkgoHelper()
	files := map[string]string{}
	after := ""
	for {
		entries, e := f.store.Entries(ctx, set, after, 64)
		Expect(e).To(Succeed())
		for _, entry := range entries {
			after = entry.Path
			if entry.Kind != "file" {
				continue
			}
			var object domain.Object
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; object, e = tx.Object(entry.Hash); return e })).To(Succeed())
			Expect(f.store.Read(ctx, object, domain.Pin{Kind: "authoring_test", OwnerID: set}, func(reader io.ReadSeeker) error {
				bytes, e := io.ReadAll(reader)
				files[entry.Path] = string(bytes)
				return e
			})).To(Succeed())
		}
		if len(entries) < 64 {
			return files
		}
	}
}

type authoringManagedDriver struct {
	generationDriver
	f   *fixture
	cwd string
}

func (d *authoringManagedDriver) Execute(ctx context.Context, a domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	// Deliberately separate native scaffolding and an abandoned output sentinel
	// from the controlled complete ZIP consumed by the production pipeline.
	for _, name := range []string{".agents/skills/use-haeryong/SKILL.md", "abandoned-attempt/old.html"} {
		path := filepath.Join(d.cwd, filepath.FromSlash(name))
		if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			return work.ProviderOutcome{}, e
		}
		if e := os.WriteFile(path, []byte("private excluded sentinel"), 0600); e != nil {
			return work.ProviderOutcome{}, e
		}
	}
	out, e := d.generationDriver.Execute(ctx, a, inputs, send, ack)
	if e != nil {
		return out, e
	}
	j, e := d.f.store.Job(ctx, a.JobID)
	if e != nil {
		return out, e
	}
	var s domain.ProviderScope
	_ = json.Unmarshal(j.Scope, &s)
	g := s.Invocation.Generation
	out.Transport = &domain.ProviderTransport{Provider: "codex", Version: "0.164.0", BinarySHA: strings.Repeat("a", 64), PreparedAt: "2026-11-14T00:00:00Z", AcceptedAt: "2026-11-14T00:00:01Z", AuthMode: "chatgpt", Approval: "never", Sandbox: "workspace-write", CWD: d.cwd, LocalClosed: true, CleanupState: "drained", CleanupReason: "natural_exit", Generation: &domain.GenerationTransport{Format: "directory_zip", SkillSHA: g.SkillSHA, SkillVersion: g.SkillVersion, AdmittedSkillPath: g.SkillPath, NativeSkillPath: filepath.Join(d.cwd, ".agents", "skills", "use-haeryong", "SKILL.md"), OutputDirectory: filepath.Join(d.cwd, "result"), SkillDiscovered: true, SkillInputAcknowledged: true, Prompt: s.Invocation.PromptRef, PromptInputAcknowledged: true, References: g.References, PublicFinalSHA: strings.Repeat("b", 64), PublicFinalSize: 12, CapturedAt: "2026-11-14T00:00:02Z"}}
	return out, nil
}

type authoringReadBytes struct {
	importer.Bytes
	once   sync.Once
	change func()
}

func (b *authoringReadBytes) Read(ctx context.Context, o domain.Object, p domain.Pin, fn func(io.ReadSeeker) error) error {
	b.once.Do(b.change)
	return b.Bytes.Read(ctx, o, p, fn)
}

type generationDriver struct {
	data         []byte
	calls        atomic.Int32
	faultJob     string
	unknownDrain bool
	cleanup      error
	late         error
}

func (d *generationDriver) Execute(_ context.Context, a domain.ProviderAttempt, _ []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	d.calls.Add(1)
	if e := send(); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	if e := ack(work.ProviderProgress{RequestID: "controlled-turn", SessionID: "controlled-thread"}); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	closed, cleanup, late := true, error(nil), error(nil)
	if a.JobID == d.faultJob {
		closed, cleanup, late = !d.unknownDrain, d.cleanup, d.late
	}
	return work.ProviderOutcome{State: "result_saved", CompletionObserved: true, LocalClosed: closed, CleanupError: cleanup, RequestID: "controlled-turn", SessionID: "controlled-thread", Body: io.NopCloser(bytes.NewReader(d.data))}, late
}
func (d *generationDriver) Cancel(context.Context, domain.ProviderAttempt) error {
	return domain.ErrReconciliation
}
func (d *generationDriver) Reconcile(context.Context, domain.ProviderAttempt, bool) (work.ProviderOutcome, error) {
	Fail("saved continuation must not query provider")
	return work.ProviderOutcome{}, domain.ErrReconciliation
}
func generationArchive() []byte {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, p := range []string{"read.html", "nested/next.html", "assets/app.js", "empty/"} {
		w, e := z.Create(p)
		Expect(e).NotTo(HaveOccurred())
		if !strings.HasSuffix(p, "/") {
			_, e = w.Write([]byte("<html>" + p + "</html>"))
			Expect(e).NotTo(HaveOccurred())
		}
	}
	Expect(z.Close()).To(Succeed())
	return out.Bytes()
}
func generationJob(f *fixture, intent string, doc, base *string) domain.GenerationIntent {
	t := GinkgoT()
	request := sha256.Sum256([]byte("independent requested explanation " + key(t)))
	g := domain.GenerationIntent{JobID: key(t), ProjectID: f.project, AllocatedDocumentID: key(t), VersionID: key(t), DraftID: key(t), Intent: intent, RequestHash: hex.EncodeToString(request[:]), Title: "complete generated explanation", CreatedAt: "2026-10-30T12:00:00Z", DocumentID: doc, BaseVersionID: base}
	actor, e := f.auth.Authenticate(ctx, f.token)
	Expect(e).NotTo(HaveOccurred())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		p, e := tx.Scope(f.project)
		if e != nil {
			return e
		}
		if doc != nil {
			d, e := tx.Document(*doc)
			if e != nil {
				return e
			}
			g.AllocatedDocumentID = d.ID
			g.DocumentRevision = d.Revision
		}
		target, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": doc})
		scope, _ := json.Marshal(domain.ProviderScope{PrincipalID: actor.PrincipalID, AuthEpoch: actor.AuthEpoch, CredentialScope: actor.Scope, Target: target, RequestSHA: g.RequestHash})
		if e = tx.CreateJob(domain.Job{ID: g.JobID, Kind: "generation", Scope: scope, ConfigRevision: cfg.Revision, Permissions: map[string]int64{f.project: p.Project.PermissionsRevision}}); e != nil {
			return e
		}
		if e = tx.CreateDraft(domain.Draft{ID: g.DraftID, ProjectID: g.ProjectID, DocumentID: doc, BaseVersionID: base, AllocatedDocumentID: g.AllocatedDocumentID, ProposedVersionID: g.VersionID, JobID: g.JobID, State: "preparing", Intent: intent, CreatedAt: g.CreatedAt}); e != nil {
			return e
		}
		return tx.CreateGenerationIntent(g)
	})).To(Succeed())
	return g
}

func readyGeneration(f *fixture, doc, base *string) (domain.GenerationIntent, *generationDriver) {
	g := generationJob(f, "draft", doc, base)
	driver := &generationDriver{data: generationArchive()}
	p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(p.Process(ctx, g.JobID)).To(Succeed())
	return g, driver
}

func draftUpload(f *fixture, draft string, doc *string, text string) string {
	target := encodedTest(map[string]any{"project_id": f.project, "document_id": doc, "draft_id": draft})
	r, e := f.core.Create(ctx, f.token, key(GinkgoT()), importer.CreateRequest{Purpose: "result", InputMode: "directory", Target: target})
	Expect(e).NotTo(HaveOccurred())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	id := created.ID
	data := []byte(text)
	h := sha256.Sum256(data)
	size := int64(len(data))
	ack, e := f.core.Put(ctx, f.token, id, importer.Chunk{Path: "new/only.html", Kind: "file", Hash: hex.EncodeToString(h[:]), Length: &size, Final: true}, bytes.NewReader(data))
	Expect(e).NotTo(HaveOccurred())
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, e = f.core.Complete(ctx, f.token, id, key(GinkgoT()), cp)
	Expect(e).NotTo(HaveOccurred())
	Expect(f.core.Process(ctx, decoded(GinkgoT(), r)["job_id"])).To(Succeed())
	return id
}

func strTest(v string) *string { return &v }

func draftMetadata(f *fixture, draft, operation, raw string) *importer.ObjectRef {
	r, e := f.core.Create(ctx, f.token, key(GinkgoT()), importer.CreateRequest{Purpose: "metadata", InputMode: "object", Target: encodedTest(map[string]any{"action": "draft_replace", "operation_id": operation, "draft_id": draft})})
	Expect(e).NotTo(HaveOccurred())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	b := []byte(raw)
	h := sha256.Sum256(b)
	size := int64(len(b))
	ack, e := f.core.Put(ctx, f.token, created.ID, importer.Chunk{Path: "_input", Kind: "file", Hash: hex.EncodeToString(h[:]), Length: &size, Final: true}, bytes.NewReader(b))
	Expect(e).NotTo(HaveOccurred())
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, e = f.core.Complete(ctx, f.token, created.ID, key(GinkgoT()), cp)
	Expect(e).NotTo(HaveOccurred())
	Expect(f.core.Process(ctx, decoded(GinkgoT(), r)["job_id"])).To(Succeed())
	return &importer.ObjectRef{ID: created.ID, Hash: hex.EncodeToString(h[:]), Size: strconv.FormatInt(size, 10), MediaType: "application/json"}
}

func askFixture(f *fixture) (*questions.Service, string, questions.Request) {
	_, version := f.imported(GinkgoT(), f.sealed(GinkgoT(), nil, "<html><body>exact explanation</body></html>"), key(GinkgoT()))
	sources := source.New(f.store, f.auth, f.store, gitreader.New())
	s := questions.New(f.store, f.auth, sources, codex.SemanticRequestSHA)
	page := "hello.html"
	return s, version, questions.Request{Question: "Explain this captured page without inventing source verification.", PagePath: &page, ProviderID: "codex", SourcesPresent: true, Sources: source.CaptureRequest{Selections: []source.CaptureSelection{}}}
}
func askStart(s *questions.Service, f *fixture, version string, input questions.Request) (string, string) {
	r, e := s.Start(ctx, f.token, key(GinkgoT()), version, input)
	Expect(e).NotTo(HaveOccurred())
	Expect(r.Status).To(Equal(202))
	var accepted map[string]string
	Expect(json.Unmarshal(r.Body, &accepted)).To(Succeed())
	return accepted["question_id"], accepted["job_id"]
}
func answerBytes(state, body string) []byte {
	b, e := json.Marshal(domain.AnswerEnvelope{State: state, Body: body, Citations: []domain.QuestionCitation{}, ExplanationReferences: []domain.ExplanationReference{}, Limitations: []domain.QuestionLimitation{}})
	Expect(e).NotTo(HaveOccurred())
	return b
}

func questionMapping(f *fixture, id, root string, allowed bool) {
	questionRetentionMapping(f, id, root, allowed, "selected_snapshot")
}
func questionRetentionMapping(f *fixture, id, root string, allowed bool, retention string) {
	providers := []string{}
	if allowed {
		providers = append(providers, "codex")
	}
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var value map[string]any
		if e = json.Unmarshal(cfg.Value, &value); e != nil {
			return e
		}
		value["projects"] = map[string]any{f.project: map[string]any{"sources": []any{map[string]any{"source_id": id, "kind": "files", "root_path": root, "repo_id": nil, "retention_mode": retention, "provider_ids": providers}}}}
		raw, e := json.Marshal(value)
		if e != nil {
			return e
		}
		return tx.SetConfiguration(domain.Configuration{Revision: cfg.Revision, Value: raw, Actor: "controlled owner configuration"}, cfg.Revision)
	})).To(Succeed())
}
func questionSource(f *fixture, s *questions.Service, input *questions.Request) (string, string) {
	root := GinkgoT().TempDir()
	id := key(GinkgoT())
	Expect(os.WriteFile(filepath.Join(root, "selected.txt"), []byte("exact selected project source\nsecond line\n"), 0600)).To(Succeed())
	questionMapping(f, id, root, true)
	s.Sources.Files = sourcefiles.Files{ExcludedPaths: []string{f.profile.DataDir}}
	input.Sources = source.CaptureRequest{SourceMode: "current", Selections: []source.CaptureSelection{{SourceID: id, Paths: []source.CapturePath{{Path: "selected.txt"}}}}}
	input.SourcesPresent = true
	return id, root
}

type questionCitationDriver struct {
	f       *fixture
	observe bool
	body    string
	calls   atomic.Int32
	alter   func([]byte) []byte
}

func (d *questionCitationDriver) Execute(ctx context.Context, a domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	d.calls.Add(1)
	if e := send(); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	citations := []domain.QuestionCitation{}
	observed := []domain.ProviderInput{}
	for _, input := range inputs {
		var read domain.CapturedRead
		var object domain.Object
		e := d.f.store.Write(ctx, func(tx app.WriteTx) error {
			var e error
			read, e = tx.CapturedRead(input.ReadID)
			if e != nil {
				return e
			}
			object, e = tx.Object(input.Hash)
			return e
		})
		if e != nil {
			return work.ProviderOutcome{LocalClosed: true}, e
		}
		if e = d.f.store.Read(ctx, object, domain.Pin{Kind: "controlled_question_delivery", OwnerID: a.ID}, func(r io.ReadSeeker) error { _, e := io.Copy(io.Discard, r); return e }); e != nil {
			return work.ProviderOutcome{LocalClosed: true}, e
		}
		origin := "daemon_supplied"
		id := input.ReadID
		citations = append(citations, domain.QuestionCitation{Basis: "observed_input", ReadID: &id, InputOrigin: &origin, TargetSetID: a.TargetSetID, Source: read.SourceJSON, Location: read.LocationJSON, Hash: input.Hash})
		if d.observe {
			observed = append(observed, domain.ProviderInput{AttemptID: a.ID, ReadID: id, ObservedOrigin: origin})
		}
	}
	if e := ack(work.ProviderProgress{RequestID: a.ID, SessionID: a.JobID, Observed: observed}); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	answerBody := d.body
	if answerBody == "" {
		answerBody = "This controlled answer cites the exact supplied project file."
	}
	body, e := json.Marshal(domain.AnswerEnvelope{State: "final", Body: answerBody, Citations: citations, ExplanationReferences: []domain.ExplanationReference{}, Limitations: []domain.QuestionLimitation{}})
	if e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	if d.alter != nil {
		body = d.alter(body)
	}
	return work.ProviderOutcome{State: "result_saved", CompletionObserved: true, LocalClosed: true, RequestID: a.ID, SessionID: a.JobID, Body: io.NopCloser(bytes.NewReader(body))}, nil
}
func (d *questionCitationDriver) Cancel(context.Context, domain.ProviderAttempt) error {
	return domain.ErrReconciliation
}
func (d *questionCitationDriver) Reconcile(context.Context, domain.ProviderAttempt, bool) (work.ProviderOutcome, error) {
	Fail("saved question must not execute a provider lookup")
	return work.ProviderOutcome{}, domain.ErrReconciliation
}

func encodeBindingHeader(value string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(value))
}

func nonCanonicalVariant(encoded string) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	if len(encoded)%4 == 0 || encoded == "" {
		return ""
	}
	last := encoded[len(encoded)-1]
	idx := strings.IndexByte(alphabet, last)
	if idx < 0 || idx^1 >= len(alphabet) {
		return ""
	}
	sibling := alphabet[idx^1]
	if byte(sibling) == last {
		return ""
	}
	return encoded[:len(encoded)-1] + string(sibling)
}

func keyUUID() string { return key(GinkgoT()) }

func generationHTTP(f *fixture) http.Handler {
	root, e := filepath.EvalSymlinks(GinkgoT().TempDir())
	Expect(e).NotTo(HaveOccurred())
	path, owned, e := skills.Materialize(root)
	Expect(e).NotTo(HaveOccurred())
	gen := generation.New(f.store, f.auth, nil, domain.GenerationInvocation{SkillPath: path, SkillSHA: owned.SHA256, SkillVersion: owned.Version}, codex.SemanticRequestSHA)
	handler, e := httpauth.New(f.auth, httpauth.Policy{Hosts: []string{"127.0.0.1:9270"}, Origins: []string{"http://127.0.0.1:9270"}}, httpimports.NewGeneration(f.core, gen))
	Expect(e).NotTo(HaveOccurred())
	return handler
}

func generationHTTPRequest(handler http.Handler, f *fixture, method, path, key, etag string, body []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:9270"+path, bytes.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+f.token)
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	if etag != "" {
		r.Header.Set("If-Match", etag)
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

type draftReadGrant struct{ token, binding, principal string }

func draftReadCredential(f *fixture, kind, draft string, expires *time.Time) draftReadGrant {
	GinkgoHelper()
	token, err := sec.Secret()
	Expect(err).NotTo(HaveOccurred())
	g := draftReadGrant{token: token, binding: keyUUID()}
	r, err := f.auth.IssueWorkflowGrant(ctx, f.token, keyUUID(), auth.WorkflowGrantRequest{
		BindingID: g.binding, CredentialID: keyUUID(), TokenVerifier: sec.Verifier("workflow", token),
		Workflow: kind, ProjectID: f.project, DraftIDs: []string{draft}, ExpiresAt: expires,
	})
	Expect(err).NotTo(HaveOccurred())
	var view auth.WorkflowGrant
	Expect(json.Unmarshal(r.Body, &view)).To(Succeed())
	g.principal = view.PrincipalID
	return g
}

func draftReadHTTP(f *fixture) (*render.Service, http.Handler) {
	GinkgoHelper()
	port := portband.MustPort(GinkgoT())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var value map[string]any
		if err := json.Unmarshal(cfg.Value, &value); err != nil {
			return err
		}
		value["network"].(map[string]any)["renderer_pool"] = map[string]any{"base_port": port, "count": 1}
		cfg.Value, err = json.Marshal(value)
		if err != nil {
			return err
		}
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())
	renderer, err := render.New(f.store, f.auth, f.store, render.Options{AppStateDir: filepath.Join(GinkgoT().TempDir(), "origins")})
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { Expect(renderer.Shutdown()).To(Succeed()) })
	lazy := render.NewLazy(func() (*render.Service, error) { return renderer, nil })
	h := (&httpv1.Handler{Render: lazy}).DraftPreviewHandler(f.core)
	guarded, err := httpauth.New(f.auth, httpauth.Policy{Hosts: []string{"127.0.0.1:9270"}, Origins: []string{"http://127.0.0.1:9270"}}, h)
	Expect(err).NotTo(HaveOccurred())
	return renderer, guarded
}

func draftReadRequest(h http.Handler, token, method, path, key, etag string, body []byte) *httptest.ResponseRecorder {
	GinkgoHelper()
	r := httptest.NewRequest(method, "http://127.0.0.1:9270"+path, bytes.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	if etag != "" {
		r.Header.Set("If-Match", etag)
	}
	if len(body) > 0 {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

type draftReadDelivery struct {
	Channel string                       `json:"version_id"`
	Session string                       `json:"session_id"`
	Origin  string                       `json:"render_origin"`
	Handoff struct{ URL, Secret string } `json:"handoff"`
}

func draftReadOpen(h http.Handler, token string, draft importer.DraftView, key string) draftReadDelivery {
	GinkgoHelper()
	w := draftReadRequest(h, token, "POST", "/api/v1/drafts/"+draft.ID+"/render-sessions", key, draft.ETag, []byte(`{"page_path":"read.html"}`))
	Expect(w.Code).To(Equal(201), w.Body.String())
	var response struct {
		Data draftReadDelivery `json:"data"`
	}
	Expect(json.Unmarshal(w.Body.Bytes(), &response)).To(Succeed())
	Expect(response.Data.Session).NotTo(BeEmpty())
	return response.Data
}

func draftReadFrame(renderer *render.Service, d draftReadDelivery) (*httprenderer.Handler, *http.Cookie) {
	GinkgoHelper()
	binding, found := renderer.BindingFor(d.Channel)
	Expect(found).To(BeTrue())
	h := &httprenderer.Handler{Core: renderer, Origin: d.Origin, Binding: binding}
	r := httptest.NewRequest("POST", d.Handoff.URL+"?page="+url.QueryEscape("/read.html"), strings.NewReader(url.Values{"secret": {d.Handoff.Secret}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	Expect(w.Code).To(Equal(200))
	Expect(w.Result().Cookies()).To(HaveLen(1))
	return h, w.Result().Cookies()[0]
}

func draftReadAsset(h http.Handler, d draftReadDelivery, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", d.Origin+"/assets/app.js", nil)
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

type countingQuestionFiles struct {
	source.FileReader
	opens int
}

func (f *countingQuestionFiles) Open(ctx context.Context, root, path string) (io.ReadCloser, error) {
	f.opens++
	return f.FileReader.Open(ctx, root, path)
}
