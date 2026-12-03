package importer_test

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/application/generation"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/contextrefs"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/skills"
)

// This controlled in-process driver supplies explicitly synthetic transport
// facts to exercise consumers; it proves no native process or real provider.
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

var _ = Describe("Task01102 managed authoring", Label("persistence"), func() {
	It("AW10 release then real admission captures binding revision and drains controlled saved output before guarded complete-tree install", func() {
		for _, lateEdit := range []bool{false, true} {
			f := newAuthoringFixture()
			released, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "release", WorkID: f.view.WorkID, Precondition: &f.view.Precondition})
			Expect(e).To(Succeed())
			path := f.view.AbsolutePath
			Expect(json.Unmarshal(released.Body, &f.view)).To(Succeed())
			f.view.AbsolutePath = path
			pathSkill, owned, e := skills.Materialize(GinkgoT().TempDir())
			Expect(e).To(Succeed())
			gen := generation.New(f.store, f.auth, nil, domain.GenerationInvocation{SkillPath: pathSkill, SkillSHA: owned.SHA256, SkillVersion: owned.Version}, codex.SemanticRequestSHA)
			admissionPrecondition := f.view.Precondition
			originalRefs := contextrefs.Refs{"aq:dolgorae:session:original"}
			in := generation.Request{ContextRefs: originalRefs, ProjectID: f.project, DocumentID: nil, DocumentPresent: true, BasePresent: true, Intent: "draft", Prompt: "controlled complete directory", ProviderID: "codex", Sources: source.CaptureRequest{Selections: []source.CaptureSelection{}}, WorkspaceUpdate: &admissionPrecondition}
			in.ValidateWorkspace = func(c context.Context, tx app.WriteTx, p *domain.WorkspaceUpdate) error {
				_, e := importer.CaptureWorkspaceUpdate(c, tx, f.token, f.a, p)
				return e
			}
			operation := key(GinkgoT())
			in.BindWorkspace = func(c context.Context, tx app.WriteTx, g domain.GenerationIntent) (*domain.WorkspaceUpdate, error) {
				return f.a.BindGeneration(c, tx, f.token, operation, g)
			}
			admitted, e := gen.Start(ctx, f.token, operation, in)
			Expect(e).To(Succeed())
			var accepted struct {
				Job   string `json:"job_id"`
				Draft string `json:"draft_id"`
			}
			Expect(json.Unmarshal(admitted.Body, &accepted)).To(Succeed())
			var saved domain.GenerationIntent
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; saved, e = tx.GenerationIntent(accepted.Job); return e })).To(Succeed())
			Expect(saved.WorkspaceUpdate.Revision).To(Equal(f.view.Precondition.Revision + 1))
			f.view.Precondition = *saved.WorkspaceUpdate
			driver := &authoringManagedDriver{generationDriver: generationDriver{data: generationArchive()}, f: f.fixture, cwd: GinkgoT().TempDir()}
			coordinator := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
			Expect(coordinator.Process(ctx, accepted.Job)).To(Succeed())
			draft, e := f.core.Draft(ctx, f.token, accepted.Draft)
			Expect(e).To(Succeed())
			Expect(draft.State).To(Equal("ready"))
			if lateEdit {
				f.core.Bytes = &authoringReadBytes{Bytes: f.store, change: func() { f.write("owner-edit.txt", "retain displaced edit") }}
			}
			materializationKey := key(GinkgoT())
			materialization := importer.AuthoringRequest{Action: "materialize", WorkID: f.view.WorkID, Precondition: &f.view.Precondition, CandidateID: draft.ID, CandidateRevision: draft.Revision}
			response, e := f.a.Request(ctx, f.token, materializationKey, f.checkout, materialization)
			if lateEdit {
				Expect(e).To(MatchError(domain.ErrPrecondition))
				bytes, e := os.ReadFile(filepath.Join(path, "owner-edit.txt"))
				Expect(e).To(Succeed())
				Expect(string(bytes)).To(Equal("retain displaced edit"))
				unchanged, e := f.core.Draft(ctx, f.token, draft.ID)
				Expect(e).To(Succeed())
				Expect(unchanged).To(Equal(draft))
			} else {
				Expect(e).To(Succeed())
				Expect(response.Status).To(Equal(200))
				Expect(filepath.Join(path, "read.html")).To(BeAnExistingFile())
				Expect(filepath.Join(path, "nested", "next.html")).To(BeAnExistingFile())
				var inventory []string
				Expect(filepath.WalkDir(path, func(item string, entry os.DirEntry, err error) error {
					if err != nil {
						return err
					}
					if item != path {
						relative, err := filepath.Rel(path, item)
						if err != nil {
							return err
						}
						inventory = append(inventory, filepath.ToSlash(relative))
					}
					return nil
				})).To(Succeed())
				Expect(inventory).To(Equal([]string{"assets", "assets/app.js", "empty", "nested", "nested/next.html", "read.html"}))
				for _, sentinel := range []string{".agents/skills/use-haeryong/SKILL.md", "abandoned-attempt/old.html"} {
					bytes, e := os.ReadFile(filepath.Join(driver.cwd, filepath.FromSlash(sentinel)))
					Expect(e).To(Succeed())
					Expect(string(bytes)).To(Equal("private excluded sentinel"))
				}
				var savedCandidate domain.Draft
				Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; savedCandidate, e = tx.Draft(draft.ID); return e })).To(Succeed())
				Expect(authoringFileBytes(f.fixture, savedCandidate.ContentSetID)).To(Equal(map[string]string{"read.html": "<html>read.html</html>", "nested/next.html": "<html>nested/next.html</html>", "assets/app.js": "<html>assets/app.js</html>"}))
				var binding domain.AuthoringWork
				Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; binding, e = tx.AuthoringWork(f.view.WorkID); return e })).To(Succeed())
				Expect(binding.Displaced).NotTo(BeEmpty())
				Expect(binding.Displaced).NotTo(HavePrefix(path + string(os.PathSeparator)))
				f.write("later-edit.txt", "never overwrite on acknowledgement recovery")
				replay, e := f.a.Request(ctx, f.token, materializationKey, f.checkout, materialization)
				Expect(e).To(Succeed())
				Expect(replay.Body).To(Equal(response.Body))
				Expect(filepath.Join(path, "later-edit.txt")).To(BeAnExistingFile())
				var materialized importer.AuthoringView
				Expect(json.Unmarshal(response.Body, &materialized)).To(Succeed())
				opened, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout,
					importer.AuthoringRequest{Action: "open", WorkID: f.view.WorkID, Precondition: &materialized.Precondition})
				Expect(e).To(Succeed())
				Expect(json.Unmarshal(opened.Body, &materialized)).To(Succeed())
				digest, e := importer.AuthoringDigest(ctx, path)
				Expect(e).To(Succeed())
				replacementRefs := contextrefs.Refs{"aq:gul:session:replacement", "aq:gaori:run:later"}
				submitKey := key(GinkgoT())
				submit := importer.AuthoringRequest{Action: "submit", WorkID: f.view.WorkID,
					Precondition: &materialized.Precondition, SubmittedDigest: digest, ContextRefs: replacementRefs}
				submitted, e := f.a.Request(ctx, f.token, submitKey, f.checkout, submit)
				Expect(e).To(Succeed())
				submit.ContextRefs = originalRefs
				replayed, e := f.a.Request(ctx, f.token, submitKey, f.checkout, submit)
				Expect(e).To(Succeed())
				Expect(replayed.Body).To(Equal(submitted.Body))
				Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
					current, e := tx.Draft(draft.ID)
					Expect(e).NotTo(HaveOccurred())
					Expect(current.ContextRefs).To(Equal(replacementRefs))
					history, e := tx.DraftHistory(draft.ID, 0, 20)
					Expect(e).NotTo(HaveOccurred())
					Expect(history[0].ContextRefs).To(Equal(originalRefs))
					Expect(history[len(history)-1].ContextRefs).To(Equal(replacementRefs))
					return nil
				})).To(Succeed())
				current, e := f.core.Draft(ctx, f.token, draft.ID)
				Expect(e).To(Succeed())
				_, e = f.core.PublishDraft(ctx, f.token, key(GinkgoT()), current.ID, current.ETag)
				Expect(e).To(Succeed())
				current, e = f.core.Draft(ctx, f.token, draft.ID)
				Expect(e).To(Succeed())
				Expect(current.PublishedVersionID).NotTo(BeNil())
				published, e := f.store.Version(ctx, *current.PublishedVersionID)
				Expect(e).To(Succeed())
				Expect(published.ContextRefs).To(Equal(replacementRefs))
				original, e := f.store.Job(ctx, accepted.Job)
				Expect(e).To(Succeed())
				Expect(original.ContextRefs).To(Equal(originalRefs))
				Expect(string(original.Scope)).NotTo(ContainSubstring(originalRefs[0]))
				Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
					binding, e = tx.AuthoringWork(f.view.WorkID)
					Expect(binding.DocumentID).NotTo(BeNil())
					return e
				})).To(Succeed())
			}
			Expect(driver.calls.Load()).To(Equal(int32(1)))
			// Reconciliation of the original admission never dispatches another call.
			replay, e := gen.Start(ctx, f.token, operation, in)
			Expect(e).To(Succeed())
			Expect(replay.Body).To(Equal(admitted.Body))
			Expect(driver.calls.Load()).To(Equal(int32(1)))
		}
	})
})
