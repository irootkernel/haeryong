package importer_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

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

var _ = Describe("Task01102 managed authoring", Label("integration"), func() {
	It("AW10 release then real admission captures binding revision and drains controlled saved output before guarded complete-tree install", func() {
		for _, lateEdit := range []bool{false, true} {
			f := newAuthoringFixture()
			released, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "release", WorkID: f.view.WorkID, Precondition: &f.view.Precondition})
			Expect(e).To(Succeed())
			path := f.view.AbsolutePath
			Expect(json.Unmarshal(released.Body, &f.view)).To(Succeed())
			f.view.AbsolutePath = path
			skillRoot, e := filepath.EvalSymlinks(GinkgoT().TempDir())
			Expect(e).To(Succeed())
			pathSkill, owned, e := skills.Materialize(skillRoot)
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

	It("AW04 refuses checkout-contained and aliased targets before creating payload directories", func() {
		f := newFixture(GinkgoT())
		a := &importer.Authoring{Core: f.core, Profile: f.profile, Instance: key(GinkgoT())}
		_, e := a.Request(ctx, f.token, key(GinkgoT()), filepath.Dir(f.profile.DataDir), importer.AuthoringRequest{Action: "open", ProjectID: f.project})
		Expect(e).To(MatchError(domain.ErrDenied))
		_, e = os.Stat(filepath.Join(f.profile.DataDir, "storage", "provider-spool"))
		Expect(os.IsNotExist(e)).To(BeTrue())
		alias := strings.Replace(filepath.Dir(f.profile.DataDir), "/private/tmp/", "/private/TMP/", 1)
		if alias != filepath.Dir(f.profile.DataDir) {
			ordinary, e1 := os.Stat(filepath.Dir(f.profile.DataDir))
			aliased, e2 := os.Stat(alias)
			if e1 == nil && e2 == nil && os.SameFile(ordinary, aliased) {
				_, e = a.Request(ctx, f.token, key(GinkgoT()), alias, importer.AuthoringRequest{Action: "open", ProjectID: f.project})
				Expect(e).To(MatchError(domain.ErrDenied))
			}
		}
		a.Profile.StorageState = "pending"
		_, e = a.Request(ctx, f.token, key(GinkgoT()), GinkgoT().TempDir(), importer.AuthoringRequest{Action: "open", ProjectID: f.project})
		Expect(e).To(MatchError(domain.ErrDenied))
	})
})
