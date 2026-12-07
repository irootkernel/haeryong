package importer_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	auth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

var ctx = context.Background()

type fixture struct {
	store   *storagetest.MemoryStore
	core    *importer.Service
	auth    *auth.Service
	token   string
	project string
	profile service.Profile
}

func newFixture(t GinkgoTInterface) *fixture {
	GinkgoHelper()
	root, e := filepath.EvalSymlinks(t.TempDir())
	Expect(e).NotTo(HaveOccurred())
	dataDir := filepath.Join(root, "library")
	Expect(os.MkdirAll(filepath.Join(dataDir, "storage"), 0700)).To(Succeed())
	f := &fixture{
		store:   storagetest.New(),
		profile: service.Profile{Name: "test", DataDir: dataDir, StorageState: "ready"},
	}
	f.auth = auth.New(f.store)
	f.core = importer.New(f.store, f.auth, f.store, staging.New())
	h, e := f.store.Health(ctx)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	f.profile.ProfileID = h.Library.ProfileID
	f.profile.LibraryID = h.Library.ID
	f.project = h.Library.UnfiledProjectID
	p, e := f.auth.CreatePairing(ctx, "http://127.0.0.1:9270", "labelled importer fixture", "test")
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	_, e = f.auth.BootstrapDecide(ctx, domain.PairingDecision{ID: p.ID, Code: p.Code, Origin: p.Origin, ETag: p.ETag, OperationID: key(t), Action: "approve"})
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	poll, e := f.auth.Poll(ctx, p.ID, p.PollingSecret, p.Origin)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	f.token = poll.Token
	return f
}

func (f *fixture) reopen(t GinkgoTInterface) {
	GinkgoHelper()
	f.store.SimulateRestart()
}

func (f *fixture) seedScoped(t GinkgoTInterface, scope domain.CredentialScope) string {
	GinkgoHelper()
	token, e := sec.Secret()
	Expect(e != nil).To(BeFalse())
	principal, binding, credential := key(t), key(t), key(t)
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		if e := tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{ID: principal, BindingID: binding, Active: true, Scope: scope}); e != nil {
			return e
		}
		l, e := tx.Library()
		if e != nil {
			return e
		}
		p, e := tx.Scope(f.project)
		if e != nil {
			return e
		}
		return tx.PutScopedCredential(domain.ScopedCredential{ID: credential, PrincipalID: principal, TokenHash: sec.Verifier("workflow", token), AuthEpoch: l.AuthEpoch, Scope: scope, Permissions: map[string]int64{f.project: p.Project.PermissionsRevision}, ConfigRevision: p.ConfigRevision, CreatedAt: time.Now().UTC().Truncate(time.Millisecond)})
	}) != nil).To(BeFalse())
	return token
}

func lifecycleRaceChange(f *fixture, document, operation string) {
	GinkgoHelper()
	d, err := f.store.Document(ctx, document)
	Expect(err).NotTo(HaveOccurred())
	q := query.New(f.store, f.auth, nil)
	r, err := q.LifecyclePlanCreate(ctx, f.token, "", document, []byte(fmt.Sprintf(`{"operation":%q,"expected_revision":%d}`, operation, d.Revision)))
	Expect(err).NotTo(HaveOccurred())
	var plan domain.LifecyclePage
	Expect(json.Unmarshal(r.Body, &plan)).To(Succeed())
	_, err = q.LifecycleCommit(ctx, f.token, plan.ID, "", []byte(fmt.Sprintf(`{"plan_id":%q,"expected_revision":%d,"confirmed":true}`, plan.ID, plan.ExpectedRevision)))
	Expect(err).NotTo(HaveOccurred())
}

func objectSize(t GinkgoTInterface, store *storagetest.MemoryStore, hash string) int64 {
	GinkgoHelper()
	var object domain.Object
	e := store.Write(ctx, func(tx app.WriteTx) error { var e error; object, e = tx.Object(hash); return e })
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	return object.Size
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

var _ = It("TestImportAdmissionAbandonAndCompletedReplayOrdering", Label("unit"), func() {
	t := GinkgoT()

	f := newFixture(t)
	u := f.sealed(t, nil, "<html>admission</html>")
	wrapped := &barrierStore{Store: f.store}
	f.core.Store = wrapped
	wrapped.beforeSecond = func() {
		{
			e := f.store.Write(ctx, func(tx app.WriteTx) error { return tx.AbandonUpload(u) })
			Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
		}

	}
	op := key(t)
	_, e := f.core.Import(ctx, f.token, op, importer.ImportRequest{UploadID: u, DocumentPresent: true})
	Expect(!errors.Is(e, domain.ErrTransition)).To(BeFalse(), func() string { return fmt.Sprintf("abandon before acceptance must reject, got %v", e) })

	f.core.Store = f.store
	record, e := f.auth.Authenticate(ctx, f.token)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	{

		_, e := f.store.Receipt(ctx, domain.OperationKey{PrincipalID: record.PrincipalID, OperationID: op})
		Expect(!errors.Is(e, domain.ErrNotFound)).To(BeFalse(), func() string { return fmt.Sprint("rejected admission retained receipt", e) })
	}

	u = f.sealed(t, nil, "<html>accepted</html>")
	op = key(t)
	request := importer.ImportRequest{UploadID: u, DocumentPresent: true}
	accepted, e := f.core.Import(ctx, f.token, op, request)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	{

		_, e := f.core.Abandon(ctx, f.token, u, key(t))
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

	replayed, e := f.core.Import(ctx, f.token, op, request)
	Expect(e != nil || replayed.Status != 202 || !bytes.Equal(replayed.Body, accepted.Body)).To(BeFalse(), func() string { return fmt.Sprint("completed matching receipt lost after abandon", e) })
	{

		_, e := f.auth.Revoke(ctx, f.token, "")
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

	job := decoded(t, accepted)["job_id"]
	{
		e := f.core.Process(ctx, job)
		Expect(e != nil).To(BeFalse(), func() string {
			return fmt.Sprint("accepted work depended on creator logout or later upload abandon", e)
		})
	}

	result, e := f.store.Job(ctx, job)
	Expect(e != nil || result.State != "completed").To(BeFalse(), func() string { return fmt.Sprint("accepted import did not publish", e) })

})
var _ = It("TestExplicitImmutableVersionEqualityKeepsNewBaseSeparate", Label("unit"), func() {
	t := GinkgoT()

	f := newFixture(t)
	v := key(t)
	u := f.sealed(t, nil, "<html>exact</html>")
	doc, published := f.imported(t, u, v)
	Expect(published != v).To(BeFalse(), func() string { return fmt.Sprint("version changed") })

	u = f.sealed(t, &doc, "<html>exact</html>")
	request := importer.ImportRequest{UploadID: u, DocumentPresent: true, DocumentID: &doc, VersionID: v, BasePresent: true, BaseVersionID: &v}
	response, e := f.core.Import(ctx, f.token, key(t), request)
	Expect(e != nil || response.Status != 200).To(BeFalse(), func() string {
		return fmt.Sprint("existing identical explicit version rejected by fresh base/generated defaults", e)
	})

	d, e := f.store.Document(ctx, doc)
	Expect(e != nil || d.Revision != 1+1 || d.LatestVersionID != v).To(BeFalse(), func() string { return fmt.Sprint("identical version mutated document", d, e) })

	changed := f.sealed(t, &doc, "<html>changed bytes</html>")
	request.UploadID = changed
	{
		_, e := f.core.Import(ctx, f.token, key(t), request)
		Expect(!errors.Is(e, importer.ErrImmutableConflict)).To(BeFalse(), func() string { return fmt.Sprint("changed immutable bytes not distinct conflict", e) })
	}

	request.VersionID = key(t)
	wrong := key(t)
	request.BaseVersionID = &wrong
	{
		_, e := f.core.Import(ctx, f.token, key(t), request)
		Expect(!errors.Is(e, importer.ErrVersionConflict)).To(BeFalse(), func() string { return fmt.Sprint("stale base not distinct", e) })
	}

})

var _ = It("TestUploadReceiptAndOperationRecheckCurrentSavedTarget", Label("unit"), func() {
	t := GinkgoT()

	f := newFixture(t)
	u := f.sealed(t, nil, "<html>visible</html>")
	doc, _ := f.imported(t, u, "")
	target, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": doc})
	op := key(t)
	input := importer.CreateRequest{Purpose: "result", InputMode: "directory", Target: target}
	original, e := f.core.Create(ctx, f.token, op, input)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	Expect(f.store.SetDocumentLifecycle(doc, "trash")).To(BeTrue())
	{

		_, e := f.core.Create(ctx, f.token, op, input)
		Expect(!errors.Is(e, domain.ErrNotFound)).To(BeFalse(), func() string { return fmt.Sprint("replay disclosed hidden original upload target", original, e) })
	}
	{

		_, e := f.auth.Operation(ctx, f.token, op)
		Expect(!errors.Is(e, domain.ErrNotFound)).To(BeFalse(), func() string { return fmt.Sprint("GEToperations disclosed hidden saved target", e) })
	}

})

var _ = It("TestTypedDraftAndAnnotationCurrentTargetScope", Label("unit"), func() {
	t := GinkgoT()

	f := newFixture(t)
	doc, version := f.imported(t, f.sealed(t, nil, "<html>anchor</html>"), "")
	generation, _ := readyGeneration(f, &doc, &version)
	draft, annotation := generation.DraftID, key(t)
	seedAnnotation := func(id string, value map[string]any, revision int64) {
		GinkgoHelper()
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			state, e := tx.AuthState()
			if e != nil {
				return e
			}
			page := value["page_path"].(string)
			anchor := domain.AnnotationAnchor{VersionID: value["version_id"].(string), PagePath: &page}
			n := domain.Annotation{ID: id, OwnerID: state.OwnerID, DocumentID: doc, Anchor: anchor, OriginalAnchor: anchor, Revision: revision + 1, Action: "create", ActorSession: "fixture", OperationID: key(t), CreatedAt: "2026-10-24T00:00:00Z", UpdatedAt: "2026-10-24T00:00:00Z"}
			if value["deleted"] == true {
				n.DeletedAt = &n.UpdatedAt
				n.Action = "delete"
			}
			return tx.SaveAnnotation(n)
		})).To(Succeed())
	}
	seedAnnotation(annotation, map[string]any{"version_id": version, "page_path": "hello.html", "deleted": false}, 0)
	create := func(purpose string, target any, keyID string) (domain.Response, error) {
		return f.core.Create(ctx, f.token, keyID, importer.CreateRequest{Purpose: purpose, InputMode: map[bool]string{true: "directory", false: "object"}[purpose == "result"], Target: encodedTest(target)})
	}
	op := key(t)
	r, e := create("result", map[string]any{"project_id": f.project, "document_id": doc, "draft_id": draft}, op)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint("valid seeded draft scope denied", e) })

	var created struct {
		ID string `json:"upload_id"`
	}
	_ = json.Unmarshal(r.Body, &created)
	{
		_, e := create("result", map[string]any{"project_id": f.project, "document_id": nil, "draft_id": draft}, key(t))
		Expect(!errors.Is(e, domain.ErrInvalidTarget)).To(BeFalse(), func() string { return fmt.Sprint("draft document binding changed", e) })
	}
	{

		_, e := create("result", map[string]any{"project_id": f.project, "document_id": doc, "draft_id": key(t)}, key(t))
		Expect(!errors.Is(e, domain.ErrNotFound)).To(BeFalse(), func() string { return fmt.Sprint("unknown draft accepted", e) })
	}
	{

		_, e := create("body", map[string]any{"operation_id": key(t), "action": "annotation_edit", "annotation_id": annotation}, key(t))
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint("seeded annotation scope denied", e) })
	}
	{

		_, e := create("body", map[string]any{"operation_id": key(t), "action": "annotation_edit", "annotation_id": key(t)}, key(t))
		Expect(!errors.Is(e, domain.ErrNotFound)).To(BeFalse(), func() string { return fmt.Sprint("unknown annotation accepted", e) })
	}

	secondProject := key(t)
	{
		e := f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.CreateProject(domain.Project{ID: secondProject, Name: "other explicit fixture"})
		})
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

	// Typed storage rejects the inconsistent project/document state that the
	// former generic-resource fixture could manufacture. Keep that invariant
	// and independently reject a caller's mismatching upload target.
	invalid := generationJob(f, "draft", &doc, &version)
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		d, e := tx.Draft(invalid.DraftID)
		if e != nil {
			return e
		}
		d.ID = key(t)
		d.ProjectID = secondProject
		return tx.CreateDraft(d)
	})).To(MatchError(domain.ErrInvalidTarget))
	_, e = create("result", map[string]any{"project_id": secondProject, "document_id": doc, "draft_id": draft}, key(t))
	Expect(errors.Is(e, domain.ErrInvalidTarget)).To(BeTrue(), "draft upload target cannot change the current project")

	content := "<html>draft only</html>"
	sum := sha256.Sum256([]byte(content))
	length := int64(len(content))
	ack, e := f.core.Put(ctx, f.token, created.ID, importer.Chunk{Path: "draft.html", Kind: "file", Hash: hex.EncodeToString(sum[:]), Length: &length, Final: true}, bytes.NewBufferString(content))
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	sealed, e := f.core.Complete(ctx, f.token, created.ID, key(t), cp)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	{

		e := f.core.Process(ctx, decoded(t, sealed)["job_id"])
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}
	{

		_, e := f.core.Import(ctx, f.token, key(t), importer.ImportRequest{UploadID: created.ID, DocumentPresent: true, DocumentID: &doc, BasePresent: true, BaseVersionID: &version})
		Expect(!errors.Is(e, sec.ErrInvalid)).To(BeFalse(), func() string { return fmt.Sprint("draft-only staging was consumed as direct import", e) })
	}

	annotationOp := key(t)
	annotationInput := map[string]any{"operation_id": key(t), "action": "annotation_edit", "annotation_id": annotation}
	{
		_, e := create("body", annotationInput, annotationOp)
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

	seedAnnotation(annotation, map[string]any{"version_id": version, "page_path": "hello.html", "deleted": true}, 1)
	{
		_, e := create("body", annotationInput, annotationOp)
		Expect(!errors.Is(e, domain.ErrNotFound)).To(BeFalse(), func() string { return fmt.Sprint("annotation replay bypassed current hidden/deleted anchor", e) })
	}

	currentDraft, e := f.core.Draft(ctx, f.token, draft)
	Expect(e).NotTo(HaveOccurred())
	Expect(currentDraft.State).To(Equal("ready"))
	_, e = f.core.RejectDraft(ctx, f.token, key(t), draft, currentDraft.ETag)
	Expect(e).NotTo(HaveOccurred())
	{
		_, e := create("result", map[string]any{"project_id": f.project, "document_id": doc, "draft_id": draft}, op)
		Expect(!errors.Is(e, domain.ErrNotFound)).To(BeFalse(), func() string { return fmt.Sprint("saved draft receipt bypassed current lifecycle", e) })
	}
	{

		_, e := f.auth.Operation(ctx, f.token, op)
		Expect(!errors.Is(e, domain.ErrNotFound)).To(BeFalse(), func() string { return fmt.Sprint("saved target operations lookup bypassed lifecycle", e) })
	}

	_ = created
})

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

var _ = It("TestLargeOptionalMetadataStreamsAndRemainsImmutable", Label("unit"), func() {
	t := GinkgoT()

	f := newFixture(t)
	u := f.sealed(t, nil, "<html>optional metadata</html>")
	version := key(t)
	questionBytes := int64(20 << 20)
	sourceHash := sha256.Sum256([]byte("labelled exact optional source"))
	source := hex.EncodeToString(sourceHash[:])
	metadata := io.MultiReader(bytes.NewBufferString(`{"document":{"title":"Exact Unicode 日本語","question":"`), &repeatBytes{remaining: questionBytes}, bytes.NewBufferString(`"},"version":{"source_intent":"historical"},"content":{"default_page":"hello.html"},"pages":[{"page_path":"hello.html","label":"A page"}],"sources":[{"id":"source-一","kind":"snapshot","retention_mode":"reference_only","snapshot_sha256":"`+source+`"}],"evidence":[{"id":"evidence-一","source_id":"source-一","capture_status":"reference_only","path":"hello.html"}],"regions":[{"id":"overview","page_path":"hello.html","evidence_ids":["evidence-一"]}],"references":[{"id":"unresolved-一","document_id":"`+key(t)+`","version_id":"`+key(t)+`","page_path":null,"region_id":null}],"generation":{"tool":"explicit fixture","provider":null}}`))
	r, e := f.core.Import(ctx, f.token, key(t), importer.ImportRequest{UploadID: u, DocumentPresent: true, VersionID: version, Metadata: metadata})
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	{

		e := f.core.Process(ctx, decoded(t, r)["job_id"])
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

	v, e := f.store.Version(ctx, version)
	Expect(e != nil || v.Title != "Exact Unicode 日本語" || v.SourceBasis != "evidence_recorded" || v.ManifestSHA == "" || v.MetadataHash == "").To(BeFalse(), func() string { return fmt.Sprint("optional metadata identity/index lost", v, e) })

	var generated map[string]any
	e = f.store.Read(ctx, domain.Object{Hash: v.ManifestSHA, Size: objectSize(t, f.store, v.ManifestSHA)}, domain.Pin{Kind: "test", OwnerID: version}, func(reader io.ReadSeeker) error { return json.NewDecoder(reader).Decode(&generated) })
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	document := generated["document"].(map[string]any)
	Expect(len(document["question"].(string)) != int(questionBytes) || document["title"] != v.Title || generated["source_basis"] != "evidence_recorded").To(BeFalse(), func() string { return fmt.Sprint("generated immutable metadata changed author fields") })
	Expect(generated["version"].(map[string]any)["source_intent"] != "historical").To(BeFalse(), func() string { return fmt.Sprint("source intent lost") })
	Expect(len(generated["references"].([]any)) != 1).To(BeFalse(), func() string { return fmt.Sprint("unresolved authored relation omitted") })
	{

		_, e := f.store.Evidence(ctx, version, "evidence-一")
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}
	{

		_, e := f.store.Region(ctx, version, "hello.html", "overview")
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

})

var _ = It("TestImportDefaultSelectionNameIsSemanticOnlyWhenUsed", Label("unit"), func() {
	t := GinkgoT()

	f := newFixture(t)
	named := func(name string, document *string) string {
		GinkgoHelper()
		target, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": document})
		r, err := f.core.Create(ctx, f.token, key(t), importer.CreateRequest{Purpose: "result", InputMode: "directory", SelectionName: name, Target: target})
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

		var created struct {
			ID string `json:"upload_id"`
		}
		{
			err = json.Unmarshal(r.Body, &created)
			Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
		}

		upload := created.ID
		content := []byte("<html>identical payload</html>")
		hash := sha256.Sum256(content)
		length := int64(len(content))
		ack, err := f.core.Put(ctx, f.token, upload, importer.Chunk{Path: "hello.html", Kind: "file", Hash: hex.EncodeToString(hash[:]), Length: &length, Final: true}, bytes.NewReader(content))
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

		cp := ack.Checkpoint
		cp.Generation++
		cp.Complete = true
		r, err = f.core.Complete(ctx, f.token, upload, key(t), cp)
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
		{

			err = f.core.Process(ctx, decoded(t, r)["job_id"])
			Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
		}

		return upload
	}
	a, same, changed := named("name A", nil), named("name A", nil), named("name B", nil)
	operation := key(t)
	request := importer.ImportRequest{UploadID: a, DocumentPresent: true}
	first, err := f.core.Import(ctx, f.token, operation, request)
	Expect(err != nil || first.Status != 202).To(BeFalse(), func() string { return fmt.Sprint(first, err) })

	request.UploadID = same
	replay, err := f.core.Import(ctx, f.token, operation, request)
	Expect(err != nil || !bytes.Equal(first.Body, replay.Body)).To(BeFalse(), func() string { return fmt.Sprint("equivalent named upload failed replay", err) })

	request.UploadID = changed
	{
		_, err = f.core.Import(ctx, f.token, operation, request)
		Expect(!errors.Is(err, domain.ErrConflict)).To(BeFalse(), func() string {
			return fmt.Sprintf("changed selection name used for generated title must conflict: %v", err)
		})
	}

	// An explicit authored title makes the transport selection name irrelevant.
	operation = key(t)
	metadata := `{"schema_version":"1.0","document":{"title":"explicit title"}}`
	request = importer.ImportRequest{UploadID: a, DocumentPresent: true, Metadata: bytes.NewBufferString(metadata)}
	first, err = f.core.Import(ctx, f.token, operation, request)
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

	request.UploadID, request.Metadata = changed, bytes.NewBufferString(metadata)
	replay, err = f.core.Import(ctx, f.token, operation, request)
	Expect(err != nil || !bytes.Equal(first.Body, replay.Body)).To(BeFalse(), func() string { return fmt.Sprint("unused selection name changed explicit-title identity", err) })

	// Existing-document defaults use the document title, not the selected name.
	document, version := f.imported(t, same, "")
	a, changed = named("existing A", &document), named("existing B", &document)
	operation = key(t)
	request = importer.ImportRequest{UploadID: a, DocumentPresent: true, DocumentID: &document, BasePresent: true, BaseVersionID: &version}
	first, err = f.core.Import(ctx, f.token, operation, request)
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

	request.UploadID = changed
	replay, err = f.core.Import(ctx, f.token, operation, request)
	Expect(err != nil || !bytes.Equal(first.Body, replay.Body)).To(BeFalse(), func() string { return fmt.Sprint("unused selection name changed existing-document identity", err) })

})

type scopeFailureStore struct {
	app.Store
	failure error
}
type scopeFailureTx struct {
	app.WriteTx
	failure error
}

func (s *scopeFailureStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.Store.Write(ctx, func(tx app.WriteTx) error { return fn(&scopeFailureTx{WriteTx: tx, failure: s.failure}) })
}
func (t *scopeFailureTx) Scope(string) (domain.ScopeState, error) {
	return domain.ScopeState{}, t.failure
}

var _ = It("TestUploadDiscoveryPropagatesOperationalAuthorityFailure", Label("unit"), func() {
	t := GinkgoT()

	f := newFixture(t)
	f.sealed(t, nil, "<html>list</html>")
	f.core.Store = &scopeFailureStore{Store: f.store, failure: syscall.EIO}
	{
		_, err := f.core.Uploads(ctx, f.token, importer.UploadQuery{})
		Expect(!errors.Is(err, syscall.EIO)).To(BeFalse(), func() string { return fmt.Sprintf("authority storage failure hidden as list success: %v", err) })
	}

	f.core.Store = &scopeFailureStore{Store: f.store, failure: domain.ErrNotFound}
	{
		page, err := f.core.Uploads(ctx, f.token, importer.UploadQuery{})
		Expect(err != nil || len(page.Items) != 0).To(BeFalse(), func() string { return fmt.Sprint("known hidden target was not filtered", page, err) })
	}

})

var _ = It("TestActualCompetingPublicationAndOnceCapturedBasePreserveReplay", Label("unit"), func() {
	t := GinkgoT()

	f := newFixture(t)
	document, base := f.imported(t, f.sealed(t, nil, "<html>base</html>"), "")
	publish := func(upload, base string) (string, string) {
		GinkgoHelper()
		op, version := key(t), key(t)
		r, e := f.core.Import(ctx, f.token, op, importer.ImportRequest{UploadID: upload, DocumentPresent: true, DocumentID: &document, BasePresent: true, BaseVersionID: &base, VersionID: version})
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

		job := decoded(t, r)["job_id"]
		{
			e = f.core.Process(ctx, job)
			Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
		}

		return op, version
	}
	staged := f.sealed(t, &document, "<html>pre-transfer base intent</html>")
	_, winner := publish(f.sealed(t, &document, "<html>first competitor</html>"), base)
	staleOperation := key(t)
	{
		_, e := f.core.Import(ctx, f.token, staleOperation, importer.ImportRequest{UploadID: staged, DocumentPresent: true, DocumentID: &document, BasePresent: true, BaseVersionID: &base})
		Expect(!errors.Is(e, importer.ErrVersionConflict)).To(BeFalse(), func() string { return fmt.Sprint("actual competing publication did not reject original base", e) })
	}

	record, e := f.auth.Authenticate(ctx, f.token)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	{

		_, e = f.store.Receipt(ctx, domain.OperationKey{PrincipalID: record.PrincipalID, OperationID: staleOperation})
		Expect(!errors.Is(e, domain.ErrNotFound)).To(BeFalse(), func() string { return fmt.Sprint("stale admission left durable effect", e) })
	}

	operation := key(t)
	request := importer.ImportRequest{UploadID: staged, DocumentPresent: true, DocumentID: &document}
	accepted, e := f.core.Import(ctx, f.token, operation, request)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	job := decoded(t, accepted)["job_id"]
	receipt, e := f.store.Receipt(ctx, domain.OperationKey{PrincipalID: record.PrincipalID, OperationID: operation})
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	var normalization struct {
		Base string `json:"base_version_id"`
	}
	{
		e = json.Unmarshal(receipt.Normalization, &normalization)
		Expect(e != nil || normalization.Base != winner).To(BeFalse(), func() string { return fmt.Sprint("omitted base not captured at reservation", normalization, e) })
	}

	_, current := publish(f.sealed(t, &document, "<html>second competitor</html>"), winner)
	replay, e := f.core.Import(ctx, f.token, operation, request)
	Expect(e != nil || !bytes.Equal(accepted.Body, replay.Body)).To(BeFalse(), func() string { return fmt.Sprint("old accepted response lost to new latest", e) })
	{

		e = f.core.Process(ctx, job)
		Expect(!errors.Is(e, importer.ErrVersionConflict)).To(BeFalse(), func() string { return fmt.Sprint("omitted base recaptured at worker rather than reservation", e) })
	}

	before, e := f.store.Document(ctx, document)
	Expect(e != nil || before.LatestVersionID != current).To(BeFalse(), func() string { return fmt.Sprint(before, e) })

	upload := f.sealed(t, &document, "<html>successful replay</html>")
	op, version := key(t), key(t)
	request = importer.ImportRequest{UploadID: upload, DocumentPresent: true, DocumentID: &document, BasePresent: true, BaseVersionID: &current, VersionID: version}
	accepted, e = f.core.Import(ctx, f.token, op, request)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	{

		e = f.core.Process(ctx, decoded(t, accepted)["job_id"])
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

	before, e = f.store.Document(ctx, document)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	replay, e = f.core.Import(ctx, f.token, op, request)
	Expect(e != nil || !bytes.Equal(accepted.Body, replay.Body)).To(BeFalse(), func() string { return fmt.Sprint("successful same-key original now-stale base failed replay", e) })

	after, e := f.store.Document(ctx, document)
	Expect(e != nil || after.Revision != before.Revision || after.LatestVersionID != version).To(BeFalse(), func() string { return fmt.Sprint("replay published again", after, e) })

})
