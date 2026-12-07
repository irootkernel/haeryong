package importer_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/application/generation"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/skills"
)

type authoringInstallStore struct {
	app.Store
	work, mode string
	failure    error
	moved      bool
}

func (s *authoringInstallStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	e := s.Store.Write(ctx, func(tx app.WriteTx) error {
		if e := fn(tx); e != nil {
			return e
		}
		w, e := tx.AuthoringWork(s.work)
		if e != nil {
			return e
		}
		if s.mode == "commit" && w.Installing == "" && w.Displaced != "" {
			return s.failure
		}
		return nil
	})
	if e != nil {
		return e
	}
	if s.mode == "missing-prepared" && !s.moved {
		var w domain.AuthoringWork
		e = s.Store.Write(ctx, func(tx app.WriteTx) error { var e error; w, e = tx.AuthoringWork(s.work); return e })
		if e != nil {
			return e
		}
		if w.Installing != "" {
			s.moved = true
			return os.Rename(w.Installing, w.Installing+".retained")
		}
	}
	return nil
}
func readyAuthoringManaged(f *authoringFixture) domain.DraftView {
	released, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "release", WorkID: f.view.WorkID, Precondition: &f.view.Precondition})
	Expect(e).To(Succeed())
	path := f.view.AbsolutePath
	Expect(json.Unmarshal(released.Body, &f.view)).To(Succeed())
	f.view.AbsolutePath = path
	skillRoot, e := filepath.EvalSymlinks(GinkgoT().TempDir())
	Expect(e).To(Succeed())
	skill, owned, e := skills.Materialize(skillRoot)
	Expect(e).To(Succeed())
	gen := generation.New(f.store, f.auth, nil, domain.GenerationInvocation{SkillPath: skill, SkillSHA: owned.SHA256, SkillVersion: owned.Version}, codex.SemanticRequestSHA)
	precondition := f.view.Precondition
	operation := key(GinkgoT())
	in := generation.Request{ProjectID: f.project, DocumentPresent: true, BasePresent: true, Intent: "draft", Prompt: "synthetic saved output", ProviderID: "codex", Sources: source.CaptureRequest{Selections: []source.CaptureSelection{}}, WorkspaceUpdate: &precondition}
	in.ValidateWorkspace = func(c context.Context, tx app.WriteTx, p *domain.WorkspaceUpdate) error {
		_, e := importer.CaptureWorkspaceUpdate(c, tx, f.token, f.a, p)
		return e
	}
	in.BindWorkspace = func(c context.Context, tx app.WriteTx, g domain.GenerationIntent) (*domain.WorkspaceUpdate, error) {
		return f.a.BindGeneration(c, tx, f.token, operation, g)
	}
	r, e := gen.Start(ctx, f.token, operation, in)
	Expect(e).To(Succeed())
	var out struct {
		Job   string `json:"job_id"`
		Draft string `json:"draft_id"`
	}
	Expect(json.Unmarshal(r.Body, &out)).To(Succeed())
	var g domain.GenerationIntent
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; g, e = tx.GenerationIntent(out.Job); return e })).To(Succeed())
	f.view.Precondition = *g.WorkspaceUpdate
	driver := &authoringManagedDriver{generationDriver: generationDriver{data: generationArchive()}, f: f.fixture, cwd: GinkgoT().TempDir()}
	coordinator := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(coordinator.Process(ctx, out.Job)).To(Succeed())
	draft, e := f.core.Draft(ctx, f.token, out.Draft)
	Expect(e).To(Succeed())
	return draft
}

var _ = Describe("Task01102 interrupted install", Label("integration"), func() {
	for _, mode := range []string{"commit", "missing-prepared"} {
		mode := mode
		It("AW11 explicit reopen recovers "+mode+" without losing the retained displaced tree or requiring Execute", func() {
			f := newAuthoringFixture()
			draft := readyAuthoringManaged(f)
			root := f.view.AbsolutePath
			failure := errors.New("controlled post-rename transaction rollback")
			original := f.core.Store
			f.core.Store = &authoringInstallStore{Store: original, work: f.view.WorkID, mode: mode, failure: failure}
			_, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "materialize", WorkID: f.view.WorkID, Precondition: &f.view.Precondition, CandidateID: draft.ID, CandidateRevision: draft.Revision})
			Expect(e).To(HaveOccurred())
			f.core.Store = original
			var interrupted domain.AuthoringWork
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; interrupted, e = tx.AuthoringWork(f.view.WorkID); return e })).To(Succeed())
			Expect(interrupted.Installing).NotTo(BeEmpty())
			Expect(interrupted.Displaced).To(BeADirectory())
			if mode == "missing-prepared" {
				_, e = os.Stat(root)
				Expect(os.IsNotExist(e)).To(BeTrue())
			}
			// A normal open/takeover must not turn either journal fault window
			// into a newly leased empty or uncommitted tree.
			for _, action := range []string{"open", "takeover"} {
				_, err := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: action, WorkID: f.view.WorkID})
				Expect(err).To(MatchError(domain.ErrReconciliation))
				Expect(authoringBinding(f, f.view.WorkID)).To(Equal(interrupted))
				if mode == "missing-prepared" {
					_, err = os.Stat(root)
					Expect(os.IsNotExist(err)).To(BeTrue())
				}
			}
			f.fixture.reopen(GinkgoT())
			reopened, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "reopen", WorkID: f.view.WorkID})
			Expect(e).To(Succeed())
			Expect(json.Unmarshal(reopened.Body, &f.view)).To(Succeed())
			Expect(filepath.Join(root, "read.html")).To(BeAnExistingFile())
			Expect(interrupted.Displaced).To(BeADirectory())
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				w, e := tx.AuthoringWork(f.view.WorkID)
				Expect(w.Installing).To(BeEmpty())
				return e
			})).To(Succeed())
			candidate, e := f.core.Draft(ctx, f.token, draft.ID)
			Expect(e).To(Succeed())
			Expect(candidate).To(Equal(draft))
			// Reopen is a new writer lease; the superseded materialization cannot apply.
			_, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "materialize", WorkID: f.view.WorkID, Precondition: &f.view.Precondition, CandidateID: draft.ID, CandidateRevision: draft.Revision})
			Expect(e).To(MatchError(domain.ErrConflict))
		})
	}
})
