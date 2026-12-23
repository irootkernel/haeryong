package importer_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/application/generation"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/contextrefs"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

type intMemAuthoringFS struct {
	*memfs.MemFS
}

func newIntMemAuthoringFS() *intMemAuthoringFS {
	return &intMemAuthoringFS{MemFS: memfs.New()}
}

func (m *intMemAuthoringFS) EvalSymlinks(raw string) (string, error) {
	cleaned := path.Clean(filepath.ToSlash(raw))
	if cleaned == "" || cleaned == "." || !strings.HasPrefix(cleaned, "/") {
		return "", os.ErrNotExist
	}
	parts := strings.Split(strings.TrimPrefix(cleaned, "/"), "/")
	cur := "/"
	hops := 0
	for i := 0; i < len(parts); i++ {
		seg := parts[i]
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			cur = path.Dir(cur)
			continue
		}
		next := path.Join(cur, seg)
		info, err := m.Lstat(next)
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			hops++
			if hops > 40 {
				return "", errors.New("too many symlinks")
			}
			target, err := m.Readlink(next)
			if err != nil {
				return "", err
			}
			target = filepath.ToSlash(target)
			rest := parts[i+1:]
			var combined string
			if strings.HasPrefix(target, "/") {
				combined = target
			} else {
				combined = path.Join(cur, target)
			}
			combined = path.Clean(combined)
			parts = append(strings.Split(strings.TrimPrefix(combined, "/"), "/"), rest...)
			cur = "/"
			i = -1
			continue
		}
		cur = next
	}
	if _, err := m.Stat(cur); err != nil {
		return "", err
	}
	return cur, nil
}

func (m *intMemAuthoringFS) OpenRoot(name string) (importer.AuthoringRoot, error) {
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
	return &intMemAuthoringRoot{fs: m.MemFS, dir: resolved}, nil
}

func (m *intMemAuthoringFS) SyncDir(p string) error {
	_, err := m.Stat(p)
	return err
}

type intMemAuthoringRoot struct {
	fs  *memfs.MemFS
	dir string
}

func (r *intMemAuthoringRoot) confine(name string) (string, error) {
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
	parts := strings.Split(cleaned, "/")
	cur := r.dir
	for i, seg := range parts {
		cur = path.Join(cur, seg)
		if i < len(parts)-1 {
			info, err := r.fs.Lstat(cur)
			if err == nil && info.Mode()&os.ModeSymlink != 0 {
				return "", os.ErrPermission
			}
		}
	}
	return cur, nil
}

func (r *intMemAuthoringRoot) FS() fs.FS { return intMemRootFS{r: r} }
func (r *intMemAuthoringRoot) Lstat(name string) (fs.FileInfo, error) {
	p, err := r.confine(name)
	if err != nil {
		return nil, err
	}
	return r.fs.Lstat(p)
}
func (r *intMemAuthoringRoot) Readlink(name string) (string, error) {
	p, err := r.confine(name)
	if err != nil {
		return "", err
	}
	return r.fs.Readlink(p)
}
func (r *intMemAuthoringRoot) Open(name string) (importer.AuthoringFile, error) {
	p, err := r.confine(name)
	if err != nil {
		return nil, err
	}
	return r.fs.Open(p)
}
func (r *intMemAuthoringRoot) OpenFile(name string, flag int, perm fs.FileMode) (importer.AuthoringFile, error) {
	p, err := r.confine(name)
	if err != nil {
		return nil, err
	}
	return r.fs.OpenFile(p, flag, perm)
}
func (r *intMemAuthoringRoot) MkdirAll(p string, perm fs.FileMode) error {
	full, err := r.confine(p)
	if err != nil {
		return err
	}
	return r.fs.MkdirAll(full, perm)
}
func (r *intMemAuthoringRoot) Symlink(oldname, newname string) error {
	full, err := r.confine(newname)
	if err != nil {
		return err
	}
	return r.fs.Symlink(oldname, full)
}
func (r *intMemAuthoringRoot) Close() error { return nil }

type intMemRootFS struct{ r *intMemAuthoringRoot }

func (m intMemRootFS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	p, err := m.r.confine(name)
	if err != nil {
		return nil, err
	}
	return m.r.fs.Open(p)
}
func (m intMemRootFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrInvalid}
	}
	p, err := m.r.confine(name)
	if err != nil {
		return nil, err
	}
	return m.r.fs.ReadDir(p)
}
func (m intMemRootFS) Stat(name string) (fs.FileInfo, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrInvalid}
	}
	p, err := m.r.confine(name)
	if err != nil {
		return nil, err
	}
	return m.r.fs.Lstat(p)
}

type authoringFixture struct {
	*fixture
	fsys     *intMemAuthoringFS
	profile  service.Profile
	a        *importer.Authoring
	checkout string
	view     importer.AuthoringView
}

func newAuthoringFixture() *authoringFixture {
	f := newFixture(GinkgoT())
	fsys := newIntMemAuthoringFS()
	dataDir := "/mem/profile-" + keyUUID() + "/library"
	checkout := "/mem/checkout-" + keyUUID()
	Expect(fsys.MkdirAll(path.Join(dataDir, "storage"), 0o700)).To(Succeed())
	Expect(fsys.WriteFile(path.Join(dataDir, "profile.json"), []byte(`{"profile":"test"}`), 0o600)).To(Succeed())
	Expect(fsys.MkdirAll(checkout, 0o700)).To(Succeed())
	h, err := f.store.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	prof := service.Profile{ProfileID: h.Library.ProfileID, LibraryID: h.Library.ID, DataDir: dataDir, StorageState: "ready"}
	a := &importer.Authoring{Core: f.core, Profile: prof, Instance: keyUUID(), FS: fsys}
	out := &authoringFixture{fixture: f, fsys: fsys, profile: prof, a: a, checkout: checkout}
	r, err := a.Request(ctx, f.token, keyUUID(), checkout, importer.AuthoringRequest{Action: "open", ProjectID: f.project})
	Expect(err).To(Succeed())
	Expect(json.Unmarshal(r.Body, &out.view)).To(Succeed())
	return out
}

func (f *authoringFixture) write(rel, body string) {
	dest := path.Join(f.view.AbsolutePath, filepath.ToSlash(rel))
	Expect(f.fsys.MkdirAll(path.Dir(dest), 0o700)).To(Succeed())
	Expect(f.fsys.WriteFile(dest, []byte(body), 0o600)).To(Succeed())
}

func (f *authoringFixture) digest(root string) string {
	d, err := importer.AuthoringDigestFS(ctx, f.fsys, root)
	Expect(err).To(Succeed())
	return d
}

func (f *authoringFixture) submit(operation string) (domain.Response, error) {
	d := f.digest(f.view.AbsolutePath)
	return f.a.Request(ctx, f.token, operation, f.checkout, importer.AuthoringRequest{
		Action: "submit", Precondition: &f.view.Precondition, SubmittedDigest: d, Title: "local plan",
	})
}

func (f *authoringFixture) saved(r domain.Response) domain.DraftView {
	var out struct {
		Work  importer.AuthoringView `json:"work"`
		Draft domain.DraftView       `json:"draft"`
	}
	Expect(json.Unmarshal(r.Body, &out)).To(Succeed())
	p := f.view.AbsolutePath
	f.view = out.Work
	f.view.AbsolutePath = p
	return out.Draft
}

func (f *authoringFixture) binding(id string) domain.AuthoringWork {
	var w domain.AuthoringWork
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var err error; w, err = tx.AuthoringWork(id); return err })).To(Succeed())
	return w
}

func (f *authoringFixture) release(v importer.AuthoringView) importer.AuthoringView {
	r, err := f.a.Request(ctx, f.token, keyUUID(), f.checkout, importer.AuthoringRequest{
		Action: "release", WorkID: v.WorkID, Precondition: &v.Precondition,
	})
	Expect(err).To(Succeed())
	p := v.AbsolutePath
	Expect(json.Unmarshal(r.Body, &v)).To(Succeed())
	v.AbsolutePath = p
	return v
}

func (f *authoringFixture) second() importer.AuthoringView {
	r, err := f.a.Request(ctx, f.token, keyUUID(), f.checkout, importer.AuthoringRequest{Action: "open", ProjectID: f.project})
	Expect(err).To(Succeed())
	var v importer.AuthoringView
	Expect(json.Unmarshal(r.Body, &v)).To(Succeed())
	return v
}

func authoringFileBytes(f *fixture, set string) map[string]string {
	files := map[string]string{}
	after := ""
	for {
		entries, err := f.store.Entries(ctx, set, after, 64)
		Expect(err).To(Succeed())
		for _, entry := range entries {
			after = entry.Path
			if entry.Kind != "file" {
				continue
			}
			var object domain.Object
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var err error; object, err = tx.Object(entry.Hash); return err })).To(Succeed())
			Expect(f.store.Read(ctx, object, domain.Pin{Kind: "authoring_test", OwnerID: set}, func(reader io.ReadSeeker) error {
				b, err := io.ReadAll(reader)
				files[entry.Path] = string(b)
				return err
			})).To(Succeed())
		}
		if len(entries) < 64 {
			return files
		}
	}
}

func authoringCandidateSet(f *authoringFixture, id string) string {
	var candidate domain.Draft
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var err error; candidate, err = tx.Draft(id); return err })).To(Succeed())
	return candidate.ContentSetID
}

type authoringManagedDriver struct {
	generationDriver
	f *fixture
}

func (d *authoringManagedDriver) Execute(ctx context.Context, a domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	out, err := d.generationDriver.Execute(ctx, a, inputs, send, ack)
	if err != nil {
		return out, err
	}
	j, err := d.f.store.Job(ctx, a.JobID)
	if err != nil {
		return out, err
	}
	var s domain.ProviderScope
	_ = json.Unmarshal(j.Scope, &s)
	g := s.Invocation.Generation
	binarySHA := codex.Declaration().BinarySHA
	if binarySHA == "" {
		binarySHA = strings.Repeat("a", 64)
	}
	out.Transport = &domain.ProviderTransport{
		Provider: "codex", Version: "0.164.0", BinarySHA: binarySHA,
		PreparedAt: "2026-11-14T00:00:00Z", AcceptedAt: "2026-11-14T00:00:01Z",
		AuthMode: "chatgpt", Approval: "never", Sandbox: "workspace-write",
		CWD: "/mem/managed-cwd", LocalClosed: true, CleanupState: "drained", CleanupReason: "natural_exit",
		Generation: &domain.GenerationTransport{
			Format: "directory_zip", SkillSHA: g.SkillSHA, SkillVersion: g.SkillVersion,
			AdmittedSkillPath: g.SkillPath, NativeSkillPath: "/mem/managed-cwd/.agents/skills/use-haeryong/SKILL.md",
			OutputDirectory: "/mem/managed-cwd/result", SkillDiscovered: true, SkillInputAcknowledged: true,
			Prompt: s.Invocation.PromptRef, PromptInputAcknowledged: true, References: g.References,
			PublicFinalSHA: strings.Repeat("b", 64), PublicFinalSize: 12, CapturedAt: "2026-11-14T00:00:02Z",
		},
	}
	return out, nil
}

type authoringReadHook struct {
	importer.Bytes
	once   sync.Once
	change func()
}

func (b *authoringReadHook) Read(ctx context.Context, o domain.Object, p domain.Pin, fn func(io.ReadSeeker) error) error {
	b.once.Do(b.change)
	return b.Bytes.Read(ctx, o, p, fn)
}

type authoringPutHook struct {
	importer.Bytes
	once   sync.Once
	change func()
}

func (b *authoringPutHook) Put(ctx context.Context, r io.Reader, commit func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	b.once.Do(b.change)
	return b.Bytes.Put(ctx, r, commit)
}

type authoringInstallFaultStore struct {
	app.Store
	fsys       *intMemAuthoringFS
	work, mode string
	failure    error
	moved      bool
}

func (s *authoringInstallFaultStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		if err := fn(tx); err != nil {
			return err
		}
		w, err := tx.AuthoringWork(s.work)
		if err != nil {
			return err
		}
		if s.mode == "commit" && w.Installing == "" && w.Displaced != "" {
			return s.failure
		}
		return nil
	})
	if err != nil {
		return err
	}
	if s.mode == "missing-prepared" && !s.moved {
		var w domain.AuthoringWork
		if err := s.Store.Write(ctx, func(tx app.WriteTx) error { var err error; w, err = tx.AuthoringWork(s.work); return err }); err != nil {
			return err
		}
		if w.Installing != "" {
			s.moved = true
			return s.fsys.Rename(w.Installing, w.Installing+".retained")
		}
	}
	return nil
}

func managedAuthoringCandidate(f *authoringFixture, v *importer.AuthoringView) (domain.DraftView, *authoringManagedDriver) {
	gen := generation.New(f.store, f.auth, nil, ownedGenerationInvocation(), codex.SemanticRequestSHA)
	p := v.Precondition
	operation := keyUUID()
	input := generation.Request{
		ProjectID: f.project, DocumentPresent: true, BasePresent: true, Intent: "draft",
		Prompt: "controlled managed authoring candidate", ProviderID: "codex",
		Sources: source.CaptureRequest{Selections: []source.CaptureSelection{}}, WorkspaceUpdate: &p,
	}
	input.ValidateWorkspace = func(c context.Context, tx app.WriteTx, wu *domain.WorkspaceUpdate) error {
		_, err := importer.CaptureWorkspaceUpdate(c, tx, f.token, f.a, wu)
		return err
	}
	input.BindWorkspace = func(c context.Context, tx app.WriteTx, g domain.GenerationIntent) (*domain.WorkspaceUpdate, error) {
		return f.a.BindGeneration(c, tx, f.token, operation, g)
	}
	response, err := gen.Start(ctx, f.token, operation, input)
	Expect(err).To(Succeed())
	var accepted struct {
		Job   string `json:"job_id"`
		Draft string `json:"draft_id"`
	}
	Expect(json.Unmarshal(response.Body, &accepted)).To(Succeed())
	var saved domain.GenerationIntent
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var err error; saved, err = tx.GenerationIntent(accepted.Job); return err })).To(Succeed())
	v.Precondition = *saved.WorkspaceUpdate
	driver := &authoringManagedDriver{generationDriver: generationDriver{data: generationArchive()}, f: f.fixture}
	coordinator := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(coordinator.Process(ctx, accepted.Job)).To(Succeed())
	draft, err := f.core.Draft(ctx, f.token, accepted.Draft)
	Expect(err).To(Succeed())
	Expect(draft.State).To(Equal("ready"))
	return draft, driver
}

func readyAuthoringManaged(f *authoringFixture) domain.DraftView {
	f.view = f.release(f.view)
	draft, _ := managedAuthoringCandidate(f, &f.view)
	return draft
}

var _ = Describe("Task01102 cross-component authoring integration", Label("integration"), func() {
	It("AW10 release then managed admission captures binding revision and drains saved output before guarded complete-tree install", func() {
		for _, lateEdit := range []bool{false, true} {
			f := newAuthoringFixture()
			f.view = f.release(f.view)
			gen := generation.New(f.store, f.auth, nil, ownedGenerationInvocation(), codex.SemanticRequestSHA)
			admissionPrecondition := f.view.Precondition
			originalRefs := contextrefs.Refs{"aq:dolgorae:session:original"}
			operation := keyUUID()
			in := generation.Request{
				ContextRefs: originalRefs, ProjectID: f.project, DocumentPresent: true, BasePresent: true,
				Intent: "draft", Prompt: "controlled complete directory", ProviderID: "codex",
				Sources: source.CaptureRequest{Selections: []source.CaptureSelection{}}, WorkspaceUpdate: &admissionPrecondition,
			}
			in.ValidateWorkspace = func(c context.Context, tx app.WriteTx, p *domain.WorkspaceUpdate) error {
				_, err := importer.CaptureWorkspaceUpdate(c, tx, f.token, f.a, p)
				return err
			}
			in.BindWorkspace = func(c context.Context, tx app.WriteTx, g domain.GenerationIntent) (*domain.WorkspaceUpdate, error) {
				return f.a.BindGeneration(c, tx, f.token, operation, g)
			}
			admitted, err := gen.Start(ctx, f.token, operation, in)
			Expect(err).To(Succeed())
			var accepted struct {
				Job   string `json:"job_id"`
				Draft string `json:"draft_id"`
			}
			Expect(json.Unmarshal(admitted.Body, &accepted)).To(Succeed())
			var saved domain.GenerationIntent
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var err error; saved, err = tx.GenerationIntent(accepted.Job); return err })).To(Succeed())
			Expect(saved.WorkspaceUpdate.Revision).To(Equal(f.view.Precondition.Revision + 1))
			f.view.Precondition = *saved.WorkspaceUpdate

			driver := &authoringManagedDriver{generationDriver: generationDriver{data: generationArchive()}, f: f.fixture}
			coordinator := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
			Expect(coordinator.Process(ctx, accepted.Job)).To(Succeed())
			draft, err := f.core.Draft(ctx, f.token, accepted.Draft)
			Expect(err).To(Succeed())
			Expect(draft.State).To(Equal("ready"))

			if lateEdit {
				f.core.Bytes = &authoringReadHook{Bytes: f.store, change: func() { f.write("owner-edit.txt", "retain displaced edit") }}
			}
			matKey := keyUUID()
			matReq := importer.AuthoringRequest{
				Action: "materialize", WorkID: f.view.WorkID, Precondition: &f.view.Precondition,
				CandidateID: draft.ID, CandidateRevision: draft.Revision,
			}
			response, err := f.a.Request(ctx, f.token, matKey, f.checkout, matReq)
			if lateEdit {
				Expect(err).To(MatchError(domain.ErrPrecondition))
				data, err := f.fsys.ReadFile(path.Join(f.view.AbsolutePath, "owner-edit.txt"))
				Expect(err).To(Succeed())
				Expect(string(data)).To(Equal("retain displaced edit"))
				unchanged, err := f.core.Draft(ctx, f.token, draft.ID)
				Expect(err).To(Succeed())
				Expect(unchanged).To(Equal(draft))
			} else {
				Expect(err).To(Succeed())
				Expect(response.Status).To(Equal(200))
				_, err = f.fsys.Stat(path.Join(f.view.AbsolutePath, "read.html"))
				Expect(err).To(Succeed())
				_, err = f.fsys.Stat(path.Join(f.view.AbsolutePath, "nested/next.html"))
				Expect(err).To(Succeed())
				var savedCandidate domain.Draft
				Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var err error; savedCandidate, err = tx.Draft(draft.ID); return err })).To(Succeed())
				Expect(authoringFileBytes(f.fixture, savedCandidate.ContentSetID)).To(Equal(map[string]string{
					"read.html": "<html>read.html</html>", "nested/next.html": "<html>nested/next.html</html>", "assets/app.js": "<html>assets/app.js</html>",
				}))
				binding := f.binding(f.view.WorkID)
				Expect(binding.Displaced).NotTo(BeEmpty())
				Expect(binding.Displaced).NotTo(HavePrefix(f.view.AbsolutePath + "/"))
				f.write("later-edit.txt", "never overwrite on acknowledgement recovery")
				replay, err := f.a.Request(ctx, f.token, matKey, f.checkout, matReq)
				Expect(err).To(Succeed())
				Expect(replay.Body).To(Equal(response.Body))
				_, err = f.fsys.Stat(path.Join(f.view.AbsolutePath, "later-edit.txt"))
				Expect(err).To(Succeed())

				var materialized importer.AuthoringView
				Expect(json.Unmarshal(response.Body, &materialized)).To(Succeed())
				opened, err := f.a.Request(ctx, f.token, keyUUID(), f.checkout, importer.AuthoringRequest{
					Action: "open", WorkID: f.view.WorkID, Precondition: &materialized.Precondition,
				})
				Expect(err).To(Succeed())
				Expect(json.Unmarshal(opened.Body, &materialized)).To(Succeed())
				digest := f.digest(f.view.AbsolutePath)
				replacementRefs := contextrefs.Refs{"aq:gul:session:replacement", "aq:gaori:run:later"}
				submitKey := keyUUID()
				submit := importer.AuthoringRequest{
					Action: "submit", WorkID: f.view.WorkID, Precondition: &materialized.Precondition,
					SubmittedDigest: digest, ContextRefs: replacementRefs,
				}
				submitted, err := f.a.Request(ctx, f.token, submitKey, f.checkout, submit)
				Expect(err).To(Succeed())
				submit.ContextRefs = originalRefs
				replayed, err := f.a.Request(ctx, f.token, submitKey, f.checkout, submit)
				Expect(err).To(Succeed())
				Expect(replayed.Body).To(Equal(submitted.Body))
				current, err := f.core.Draft(ctx, f.token, draft.ID)
				Expect(err).To(Succeed())
				_, err = f.core.PublishDraft(ctx, f.token, keyUUID(), current.ID, current.ETag)
				Expect(err).To(Succeed())
				current, err = f.core.Draft(ctx, f.token, draft.ID)
				Expect(err).To(Succeed())
				Expect(current.PublishedVersionID).NotTo(BeNil())
				published, err := f.store.Version(ctx, *current.PublishedVersionID)
				Expect(err).To(Succeed())
				Expect(published.ContextRefs).To(Equal(replacementRefs))
				original, err := f.store.Job(ctx, accepted.Job)
				Expect(err).To(Succeed())
				Expect(original.ContextRefs).To(Equal(originalRefs))
				Expect(f.binding(f.view.WorkID).DocumentID).NotTo(BeNil())
			}
			Expect(driver.calls.Load()).To(Equal(int32(1)))
			replay, err := gen.Start(ctx, f.token, operation, in)
			Expect(err).To(Succeed())
			Expect(replay.Body).To(Equal(admitted.Body))
			Expect(driver.calls.Load()).To(Equal(int32(1)))
		}
	})

	for _, mode := range []string{"commit", "missing-prepared"} {
		mode := mode
		It("AW11 explicit reopen recovers "+mode+" without losing displaced tree or requiring Execute", func() {
			f := newAuthoringFixture()
			draft := readyAuthoringManaged(f)
			root := f.view.AbsolutePath
			original := f.core.Store
			f.core.Store = &authoringInstallFaultStore{Store: original, fsys: f.fsys, work: f.view.WorkID, mode: mode, failure: errors.New("controlled post-rename transaction rollback")}
			_, err := f.a.Request(ctx, f.token, keyUUID(), f.checkout, importer.AuthoringRequest{
				Action: "materialize", WorkID: f.view.WorkID, Precondition: &f.view.Precondition,
				CandidateID: draft.ID, CandidateRevision: draft.Revision,
			})
			Expect(err).To(HaveOccurred())
			f.core.Store = original
			interrupted := f.binding(f.view.WorkID)
			Expect(interrupted.Installing).NotTo(BeEmpty())
			info, err := f.fsys.Stat(interrupted.Displaced)
			Expect(err).To(Succeed())
			Expect(info.IsDir()).To(BeTrue())
			for _, action := range []string{"open", "takeover"} {
				_, err := f.a.Request(ctx, f.token, keyUUID(), f.checkout, importer.AuthoringRequest{Action: action, WorkID: f.view.WorkID})
				Expect(err).To(MatchError(domain.ErrReconciliation))
				Expect(f.binding(f.view.WorkID)).To(Equal(interrupted))
			}
			f.fixture.reopen(GinkgoT())
			reopened, err := f.a.Request(ctx, f.token, keyUUID(), f.checkout, importer.AuthoringRequest{Action: "reopen", WorkID: f.view.WorkID})
			Expect(err).To(Succeed())
			Expect(json.Unmarshal(reopened.Body, &f.view)).To(Succeed())
			_, err = f.fsys.Stat(path.Join(root, "read.html"))
			Expect(err).To(Succeed())
			Expect(f.binding(f.view.WorkID).Installing).To(BeEmpty())
			candidate, err := f.core.Draft(ctx, f.token, draft.ID)
			Expect(err).To(Succeed())
			Expect(candidate).To(Equal(draft))
			_, err = f.a.Request(ctx, f.token, keyUUID(), f.checkout, importer.AuthoringRequest{
				Action: "materialize", WorkID: f.view.WorkID, Precondition: &f.view.Precondition,
				CandidateID: draft.ID, CandidateRevision: draft.Revision,
			})
			Expect(err).To(MatchError(domain.ErrConflict))
		})
	}

	It("AW16 local complete replacement preserves finding lineage and rechecks owner authority before and during capture", func() {
		for _, timing := range []string{"current", "before", "during"} {
			f := newAuthoringFixture()
			gen, finding := seededFindingFixture(f.fixture, "disabled", "new_document_proposal", "", "")
			f.view = f.release(f.view)
			precondition := f.view.Precondition
			input := selectedGeneration(f.fixture, finding)
			input.WorkspaceUpdate = &precondition
			operation := keyUUID()
			input.ValidateWorkspace = func(c context.Context, tx app.WriteTx, p *domain.WorkspaceUpdate) error {
				_, err := importer.CaptureWorkspaceUpdate(c, tx, f.token, f.a, p)
				return err
			}
			input.BindWorkspace = func(c context.Context, tx app.WriteTx, g domain.GenerationIntent) (*domain.WorkspaceUpdate, error) {
				return f.a.BindGeneration(c, tx, f.token, operation, g)
			}
			_, err := gen.Start(ctx, f.token, operation, input)
			Expect(err).To(Succeed())
			links := c01Links(f.fixture, finding.JobID)
			Expect(links).To(HaveLen(1))
			driver := &generationDriver{data: generationArchive()}
			coordinator := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
			Expect(coordinator.Process(ctx, links[0].JobID)).To(Succeed())
			selected, err := f.core.Draft(ctx, f.token, links[0].DraftID)
			Expect(err).To(Succeed())
			opened, err := f.a.Request(ctx, f.token, keyUUID(), f.checkout, importer.AuthoringRequest{Action: "open", WorkID: f.view.WorkID})
			Expect(err).To(Succeed())
			Expect(json.Unmarshal(opened.Body, &f.view)).To(Succeed())
			f.write("overview.html", "explicit owner complete replacement")
			if timing == "before" {
				c01Invalidate(f.fixture, finding, "owner")
			}
			if timing == "during" {
				f.core.Bytes = &authoringPutHook{Bytes: f.store, change: func() { c01Invalidate(f.fixture, finding, "owner") }}
			}
			r, err := f.submit(keyUUID())
			if timing == "current" {
				Expect(err).To(Succeed())
				replacement := f.saved(r)
				Expect(replacement.ID).To(Equal(selected.ID))
				Expect(replacement.Lineage).To(Equal(selected.Lineage))
				Expect(replacement.CandidateOrigin).To(Equal("local_authoring"))
				_, err = f.core.PublishDraft(ctx, f.token, keyUUID(), replacement.ID, replacement.ETag)
				Expect(err).To(Succeed())
			} else {
				Expect(err).To(HaveOccurred())
				retained, err := f.core.Draft(ctx, f.token, selected.ID)
				Expect(err).To(Succeed())
				Expect(retained).To(Equal(selected))
			}
			data, err := f.fsys.ReadFile(path.Join(f.view.AbsolutePath, "overview.html"))
			Expect(err).To(Succeed())
			Expect(string(data)).To(Equal("explicit owner complete replacement"))
			Expect(driver.calls.Load()).To(Equal(int32(1)))
		}
	})

	It("AW17 config/locality change during managed tree preparation refuses installation and retains exact saved candidate", func() {
		f := newAuthoringFixture()
		draft := readyAuthoringManaged(f)
		root := f.view.AbsolutePath
		f.core.Bytes = &authoringReadHook{Bytes: f.store, change: func() {
			c01Config(f.fixture, func(value map[string]any) {
				value["projects"].(map[string]any)[f.project] = map[string]any{
					"sources": []domain.ManagedSourceMapping{{
						SourceID: "now-contained", Kind: "files", RootPath: root, RetentionMode: "reference_only", ProviderIDs: []string{},
					}},
				}
			})
		}}
		_, err := f.a.Request(ctx, f.token, keyUUID(), f.checkout, importer.AuthoringRequest{
			Action: "materialize", WorkID: f.view.WorkID, Precondition: &f.view.Precondition,
			CandidateID: draft.ID, CandidateRevision: draft.Revision,
		})
		Expect(err).To(MatchError(domain.ErrPrecondition))
		entries, err := f.fsys.ReadDir(root)
		Expect(err).To(Succeed())
		Expect(entries).To(BeEmpty())
		same, err := f.core.Draft(ctx, f.token, draft.ID)
		Expect(err).To(Succeed())
		Expect(same).To(Equal(draft))
	})

	It("AW19 local ready candidate reads files and public Replace invalidates stale workspace lease until takeover", func() {
		f := newAuthoringFixture()
		f.write("read.html", "<h1>local complete candidate</h1>")
		f.write("assets/app.js", "globalThis.local=true")
		first, err := f.submit(keyUUID())
		Expect(err).To(Succeed())
		draft := f.saved(first)
		Expect(f.core.ReadDraftFile(ctx, f.token, draft.ID, draft.Revision, "read.html", func(_ importer.ResolvedDraftFile, r io.ReadSeeker) error {
			b, err := io.ReadAll(r)
			Expect(string(b)).To(Equal("<h1>local complete candidate</h1>"))
			return err
		})).To(Succeed())
		upload := draftUpload(f.fixture, draft.ID, nil, "separate explicit whole replacement")
		changed, err := f.core.ReplaceDraft(ctx, f.token, keyUUID(), draft.ID, draft.ETag, upload, nil)
		Expect(err).To(Succeed())
		var replacement importer.DraftView
		Expect(json.Unmarshal(changed.Body, &replacement)).To(Succeed())
		Expect(replacement.CandidateOrigin).To(Equal("owner_replacement"))
		Expect(replacement.ID).To(Equal(draft.ID))
		Expect(replacement.Revision).To(Equal(draft.Revision + 1))
		_, err = f.submit(keyUUID())
		Expect(err).To(HaveOccurred())
		refreshed, err := f.a.Request(ctx, f.token, keyUUID(), f.checkout, importer.AuthoringRequest{Action: "takeover", WorkID: f.view.WorkID})
		Expect(err).To(Succeed())
		Expect(json.Unmarshal(refreshed.Body, &f.view)).To(Succeed())
		Expect(f.view.Precondition.CandidateBaseID).To(Equal(replacement.ID))
		Expect(f.view.Precondition.CandidateBaseRevision).To(Equal(replacement.Revision))
		_, err = f.core.PublishDraft(ctx, f.token, keyUUID(), replacement.ID, replacement.ETag)
		Expect(err).To(Succeed())
		_, err = f.submit(keyUUID())
		Expect(err).To(HaveOccurred())
		all, err := f.core.Drafts(ctx, f.token, f.project, "")
		Expect(err).To(Succeed())
		Expect(all.Items).To(HaveLen(1))
		Expect(all.Items[0].State).To(Equal("published"))
	})

	for _, selector := range []string{"work", "receipt"} {
		selector := selector
		It("AW21 "+selector+" selection cannot install another pending work saved candidate and corrected selector replays", func() {
			f := newAuthoringFixture()
			v1 := f.release(f.view)
			v2 := f.release(f.second())
			draft, driver := managedAuthoringCandidate(f, &v2)
			before1, before2 := f.binding(v1.WorkID), f.binding(v2.WorkID)
			digest1, digest2 := f.digest(v1.AbsolutePath), f.digest(v2.AbsolutePath)
			in := importer.AuthoringRequest{
				Action: "materialize", Precondition: &v2.Precondition,
				CandidateID: draft.ID, CandidateRevision: draft.Revision,
			}
			if selector == "work" {
				in.WorkID = v1.WorkID
			} else {
				in.ReceiptID = f.view.OperationID
			}
			_, err := f.a.Request(ctx, f.token, keyUUID(), f.checkout, in)
			Expect(err).To(MatchError(domain.ErrPrecondition))
			Expect(f.binding(v1.WorkID)).To(Equal(before1))
			Expect(f.binding(v2.WorkID)).To(Equal(before2))
			Expect(f.digest(v1.AbsolutePath)).To(Equal(digest1))
			Expect(f.digest(v2.AbsolutePath)).To(Equal(digest2))

			in.WorkID = v2.WorkID
			in.ReceiptID = ""
			op := keyUUID()
			response, err := f.a.Request(ctx, f.token, op, f.checkout, in)
			Expect(err).To(Succeed())
			Expect(f.fsys.WriteFile(path.Join(v2.AbsolutePath, "later.txt"), []byte("retain"), 0o600)).To(Succeed())
			replay, err := f.a.Request(ctx, f.token, op, f.checkout, in)
			Expect(err).To(Succeed())
			Expect(replay.Body).To(Equal(response.Body))
			_, err = f.fsys.Stat(path.Join(v2.AbsolutePath, "later.txt"))
			Expect(err).To(Succeed())
			Expect(driver.calls.Load()).To(Equal(int32(1)))
		})
	}

	It("AW39 independent finding-bound publication preserves exact stale local candidate until explicit resolution on the same document", func() {
		f := newAuthoringFixture()
		gen, finding := seededFindingFixture(f.fixture, "disabled", "new_version_proposal", "", "")
		opened, err := f.a.Request(ctx, f.token, keyUUID(), f.checkout, importer.AuthoringRequest{
			Action: "open", ProjectID: f.project, DocumentID: finding.DocumentID,
		})
		Expect(err).To(Succeed())
		Expect(json.Unmarshal(opened.Body, &f.view)).To(Succeed())
		f.write("hello.html", "old-base candidate")
		origOp := keyUUID()
		r, err := f.submit(origOp)
		Expect(err).To(Succeed())
		local := f.saved(r)
		before := authoringFileBytes(f.fixture, authoringCandidateSet(f, local.ID))
		_, err = gen.Start(ctx, f.token, keyUUID(), selectedGeneration(f.fixture, finding))
		Expect(err).To(Succeed())
		links := c01Links(f.fixture, finding.JobID)
		Expect(links).To(HaveLen(1))
		driver := &generationDriver{data: generationArchive()}
		coordinator := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
		Expect(coordinator.Process(ctx, links[0].JobID)).To(Succeed())
		independent, err := f.core.Draft(ctx, f.token, links[0].DraftID)
		Expect(err).To(Succeed())
		_, err = f.core.PublishDraft(ctx, f.token, keyUUID(), independent.ID, independent.ETag)
		Expect(err).To(Succeed())
		f.view = f.release(f.view)
		reopen := importer.AuthoringRequest{Action: "reopen", WorkID: f.view.WorkID, Precondition: &f.view.Precondition}
		_, err = f.a.Request(ctx, f.token, keyUUID(), f.checkout, reopen)
		Expect(err).To(MatchError(importer.ErrVersionConflict))
		same, err := f.core.Draft(ctx, f.token, local.ID)
		Expect(err).To(Succeed())
		Expect(same).To(Equal(local))
		Expect(authoringFileBytes(f.fixture, authoringCandidateSet(f, local.ID))).To(Equal(before))
		_, err = f.core.RejectDraft(ctx, f.token, keyUUID(), local.ID, local.ETag)
		Expect(err).To(Succeed())
		r, err = f.a.Request(ctx, f.token, keyUUID(), f.checkout, reopen)
		Expect(err).To(Succeed())
		Expect(json.Unmarshal(r.Body, &f.view)).To(Succeed())
		published, err := f.core.Draft(ctx, f.token, independent.ID)
		Expect(err).To(Succeed())
		Expect(f.view.BaseVersionID).To(Equal(published.PublishedVersionID))
		Expect(driver.calls.Load()).To(Equal(int32(1)))
		original, err := f.auth.Operation(ctx, f.token, origOp)
		Expect(err).To(Succeed())
		Expect(original.Response.Status).To(Equal(200))
	})

	It("AW43 takeover records supersession and rejects every old writer action without changing exact saved candidate", func() {
		f := newAuthoringFixture()
		candidate := readyAuthoringManaged(f)
		old := f.view
		before := f.binding(old.WorkID)
		r, err := f.a.Request(ctx, f.token, keyUUID(), f.checkout, importer.AuthoringRequest{Action: "takeover", WorkID: old.WorkID})
		Expect(err).To(Succeed())
		Expect(json.Unmarshal(r.Body, &f.view)).To(Succeed())
		current := f.binding(old.WorkID)
		Expect(current.Revision).To(Equal(before.Revision + 1))
		Expect(current.Superseded).To(ContainElement(old.Precondition.Lease))
		for _, action := range []string{"release", "submit", "materialize"} {
			_, err = f.a.Request(ctx, f.token, keyUUID(), f.checkout, importer.AuthoringRequest{
				Action: action, WorkID: old.WorkID, Precondition: &old.Precondition,
				SubmittedDigest: old.Precondition.Digest, CandidateID: candidate.ID, CandidateRevision: candidate.Revision,
			})
			Expect(err).To(MatchError(domain.ErrPrecondition))
			Expect(f.binding(old.WorkID)).To(Equal(current))
		}
		_, err = f.a.WorkspaceAdmission(ctx, f.token, f.checkout, &old.Precondition)
		Expect(err).To(MatchError(domain.ErrPrecondition))
		saved, err := f.core.Draft(ctx, f.token, candidate.ID)
		Expect(err).To(Succeed())
		Expect(saved).To(Equal(candidate))
	})

	It("AW44 pending saved work is absent from Library Trash and canonical document/version/reference targets", func() {
		f := newAuthoringFixture()
		f.write("pending.html", "not yet a document")
		r, err := f.submit(keyUUID())
		Expect(err).To(Succeed())
		candidate := f.saved(r)
		Expect(candidate.DocumentID).To(BeNil())
		Expect(f.view.DocumentID).To(BeNil())
		q := query.New(f.store, f.auth, f.store)
		documents, err := q.Documents(ctx, f.token, query.Options{})
		Expect(err).To(Succeed())
		Expect(documents.Items).To(BeEmpty())
		trash, err := q.Trash(ctx, f.token, query.Options{})
		Expect(err).To(Succeed())
		Expect(trash.Items).To(BeEmpty())
		_, err = q.Document(ctx, f.token, f.view.WorkID)
		Expect(err).To(MatchError(domain.ErrNotFound))
		_, err = q.Version(ctx, f.token, f.view.WorkID)
		Expect(err).To(MatchError(domain.ErrNotFound))
		_, err = q.ResolveReference(ctx, f.token, f.view.WorkID, "pending", query.ReferenceOptions{})
		Expect(err).To(MatchError(domain.ErrNotFound))
	})

	It("AW12 capture cleanup releases saved pins while preserving saved candidate bytes and unsaved edits", func() {
		f := newAuthoringFixture()
		f.write("overview.html", "saved complete bytes")
		r, err := f.submit(keyUUID())
		Expect(err).To(Succeed())
		d := f.saved(r)
		Expect(f.store.Imports.AuthoringStaging).To(BeEmpty())
		for _, p := range f.store.Ops.Pins {
			Expect(p.Kind).NotTo(Equal("authoring_capture"))
		}
		f.write("unsaved.txt", "still inspectable")
		data, err := f.fsys.ReadFile(path.Join(f.view.AbsolutePath, "unsaved.txt"))
		Expect(err).To(Succeed())
		Expect(string(data)).To(Equal("still inspectable"))
		Expect(authoringFileBytes(f.fixture, authoringCandidateSet(f, d.ID))).To(Equal(map[string]string{
			"overview.html": "saved complete bytes",
		}))
	})
})
