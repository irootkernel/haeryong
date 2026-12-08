package source_test

import (
	"context"
	"errors"
	"os"
	"path"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/gitreader"
	"haeryong.local/haeryong/internal/application/query"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/fakeexec"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

type fakeGitCommandRunner struct {
	inner *fakeexec.FakeRunner
}

func (f fakeGitCommandRunner) Run(ctx context.Context, spec gitreader.CommandSpec) ([]byte, error) {
	res, err := f.inner.Run(ctx, fakeexec.CommandSpec{Name: spec.Binary, Args: spec.Args, Dir: spec.Dir, Env: spec.Env})
	return res.Stdout, err
}

func (f fakeGitCommandRunner) Start(ctx context.Context, spec gitreader.CommandSpec) (gitreader.CommandProcess, error) {
	return f.inner.Start(ctx, fakeexec.CommandSpec{Name: spec.Binary, Args: spec.Args, Dir: spec.Dir, Env: spec.Env})
}

func seedMemGitRepo(fsys *memfs.MemFS, root string) {
	GinkgoHelper()
	Expect(fsys.MkdirAll(path.Join(root, ".git", "objects"), 0700)).To(Succeed())
	Expect(fsys.MkdirAll(path.Join(root, ".git", "refs"), 0700)).To(Succeed())
	Expect(fsys.WriteBytes(path.Join(root, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0600)).To(Succeed())
}

func sourceRow(run map[string]any, id string) map[string]any {
	for _, item := range run["sources"].([]any) {
		row := item.(map[string]any)
		if row["source_id"] == id {
			return row
		}
	}
	return nil
}

type observationState struct {
	receipt   string
	intent    string
	rows      int
	runExists bool
}

func readObservationState(t GinkgoTInterface, f *observationFixture, key string) observationState {
	t.Helper()
	owner := ownerPrincipal(&f.vFixture)
	out := observationState{}
	ExpectWithOffset(1, f.store.Write(context.Background(), func(tx app.WriteTx) error {
		receipt, e := tx.Receipt(domain.OperationKey{PrincipalID: owner, OperationID: key})
		if e == nil {
			out.receipt = receipt.State
		} else if !errors.Is(e, domain.ErrNotFound) {
			return e
		}
		intent, e := tx.CheckIntentByOperation(owner, key)
		if e == nil {
			out.intent = intent.State
		} else if !errors.Is(e, domain.ErrNotFound) {
			return e
		}
		rows, e := tx.ObservationsByOperation(owner, key)
		if e != nil {
			return e
		}
		out.rows = len(rows)
		_, exists, e := tx.ObservationRunForOperation(owner, key)
		out.runExists = exists
		return e
	})).To(Succeed())
	return out
}

var _ = Describe("observation, query, and gitreader pure in-memory composition", Label("integration"), func() {
	It("keeps captures, coverage units, and triggers stable across restart", func() {
		t := GinkgoT()
		f := newObservationFixture(t, "current")
		f.repoA.commit(map[string]string{"a.txt": "alpha changed\n"})
		first, e := f.observe("31000000-0000-4000-8000-00000000000b", "")
		Expect(e).NotTo(HaveOccurred())
		run1 := outcome(t, first)
		target1, captured1, set1 := mapString(run1["target_set_id"]), mapString(run1["captured_at"]), mapString(run1["coverage_set_id"])
		units := f.coverage(t, set1, "")
		triggers := f.triggers(t, target1)
		f.store.SimulateRestart()
		Expect(f.core.Recover(context.Background())).To(Succeed())
		applicable := f.applicable(t, query.AssessmentQuery{})
		Expect(applicable["target_set_id"]).To(Equal(target1))
		Expect(applicable["captured_at"]).To(Equal(captured1))
		Expect(applicable["reassessment_required"]).To(BeTrue())
		Expect(applicable["coverage"].(map[string]any)["coverage_set_id"]).To(Equal(set1))
		Expect(f.coverage(t, set1, "")).To(Equal(units))
		Expect(f.triggers(t, target1)).To(Equal(triggers))
		f.repoA.reset(f.baseA)
		second, e := f.observe("31000000-0000-4000-8000-00000000000c", "")
		Expect(e).NotTo(HaveOccurred())
		Expect(mapString(outcome(t, second)["target_set_id"])).NotTo(Equal(target1))
		explicit := f.applicable(t, query.AssessmentQuery{TargetSetID: target1})
		Expect(explicit["captured_at"]).To(Equal(captured1))
		Expect(explicit["reassessment_required"]).To(BeTrue())
	})

	It("excludes a dangling stage-2 capture from query selection after a crash", func() {
		t := GinkgoT()
		f := newObservationFixture(t, "current")
		cs := &crashableStore{MemoryStore: f.store}
		f.core.Store = cs
		f.repoA.commit(map[string]string{"a.txt": "alpha changed\n"})
		key := "32000000-0000-4000-8000-000000000002"
		f.core.Reader = &parkingReader{
			inner: f.core.Reader,
			at:    "diff",
			park: func() {
				cs.closed.Store(true)
			},
		}
		_, e := f.observe(key, "")
		Expect(e).To(HaveOccurred())
		cs.closed.Store(false)
		f.core.Store = f.store
		f.store.SimulateRestart()
		Expect(f.core.Recover(context.Background())).To(Succeed())
		receipt, e := f.auth.Operation(context.Background(), f.token, key)
		Expect(e).NotTo(HaveOccurred())
		Expect(receipt.State).To(Equal("failed"))
		Expect(string(receipt.Response.Body)).To(ContainSubstring("interrupted_before_commit"))
		owner := ownerPrincipal(&f.vFixture)
		var run domain.ObservationRun
		var runExists bool
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			var e error
			run, runExists, e = tx.ObservationRunForOperation(owner, key)
			return e
		})).To(Succeed())
		Expect(runExists).To(BeTrue())
		Expect(run.Committed).To(BeFalse())
		applicable := f.applicable(t, query.AssessmentQuery{})
		Expect(applicable["target_set_id"]).To(BeNil())
		Expect(applicable["status"]).To(Equal("not_assessed"))
	})

	It("wires gitreader missing HEAD, execution failure, signalled git, mode-only diff, and unreadable checkout into source and query via fakeexec + memfs", func() {
		t := GinkgoT()
		// 1. Missing HEAD on repoB records missing_source while repoA remains available.
		f := newObservationFixture(t, "current")
		fsys := memfs.New()
		seedMemGitRepo(fsys, f.repoA.root)
		seedMemGitRepo(fsys, f.repoB.root)
		execDouble := fakeexec.NewFakeRunner()
		execDouble.On(func(fakeexec.CommandSpec) bool { return true }, func(_ context.Context, spec fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
			args := strings.Join(spec.Args, " ")
			if strings.Contains(args, "rev-parse") {
				if spec.Dir == f.repoA.root {
					return fakeexec.CommandResult{Stdout: []byte(f.baseA + "\n")}, nil
				}
				return fakeexec.CommandResult{}, &fakeexec.ExitError{ExitCode: 1}
			}
			if strings.Contains(args, "cat-file -e") {
				return fakeexec.CommandResult{}, nil
			}
			return fakeexec.CommandResult{}, nil
		})
		r := gitreader.New()
		r.FS = fsys
		r.Runner = fakeGitCommandRunner{inner: execDouble}
		f.core.Reader = r
		key := "31000000-0000-4000-8000-000000000081"
		response, e := f.observe(key, "")
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(201))
		run := outcome(t, response)
		Expect(sourceRow(run, "git-2")["availability"]).To(Equal("unavailable"))
		Expect(sourceRow(run, "git-2")["reason"]).To(Equal("missing_source"))
		Expect(sourceRow(run, "git-1")["availability"]).To(Equal("available"))
		applicable := f.applicable(t, query.AssessmentQuery{})
		Expect(applicable["status"]).To(Equal("unable_to_verify"))
		setID := mapString(applicable["coverage"].(map[string]any)["coverage_set_id"])
		reasons := map[string]string{}
		for _, unit := range f.coverage(t, setID, "") {
			reasons[mapString(unit["page_path"])] = mapString(unit["reason"])
		}
		Expect(reasons).To(Equal(map[string]string{"pages/first.html": "", "pages/second.html": "missing_source"}))

		// 2. Missing git binary and signalled git settle 503 git_unavailable without source facts.
		for _, errCase := range []struct {
			key string
			err error
		}{
			{"31000000-0000-4000-8000-000000000082", os.ErrNotExist},
			{"31000000-0000-4000-8000-000000000083", &fakeexec.ExitError{ExitCode: -1, Signaled: true}},
		} {
			f2 := newObservationFixture(t, "current")
			fs2 := memfs.New()
			seedMemGitRepo(fs2, f2.repoA.root)
			seedMemGitRepo(fs2, f2.repoB.root)
			ed2 := fakeexec.NewFakeRunner()
			ed2.On(func(fakeexec.CommandSpec) bool { return true }, func(context.Context, fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
				return fakeexec.CommandResult{}, errCase.err
			})
			r2 := gitreader.New()
			r2.FS = fs2
			r2.Runner = fakeGitCommandRunner{inner: ed2}
			f2.core.Reader = r2
			resp, err := f2.observe(errCase.key, "")
			Expect(err).NotTo(HaveOccurred())
			Expect(resp.Status).To(Equal(503))
			Expect(errorCode(t, resp)).To(Equal("FILE_ACCESS_ERROR"))
			Expect(errorReason(t, resp)).To(Equal("git_unavailable"))
			st := readObservationState(t, f2, errCase.key)
			Expect(st.rows).To(Equal(0))
			Expect(st.runExists).To(BeFalse())
			Expect(st.receipt).To(Equal("failed"))
			Expect(st.intent).To(Equal("failed"))
		}

		// 3. Mode-only diff is indirect (no changed_paths); unreadable .git settles 503 source_read_failed on observe and verify.
		f3 := newObservationFixture(t, "current")
		fs3 := memfs.New()
		seedMemGitRepo(fs3, f3.repoA.root)
		seedMemGitRepo(fs3, f3.repoB.root)
		nextRev := strings.Repeat("c", 40)
		ed3 := fakeexec.NewFakeRunner()
		ed3.On(func(fakeexec.CommandSpec) bool { return true }, func(_ context.Context, spec fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
			args := strings.Join(spec.Args, " ")
			if strings.Contains(args, "rev-parse") {
				if spec.Dir == f3.repoA.root {
					return fakeexec.CommandResult{Stdout: []byte(nextRev + "\n")}, nil
				}
				return fakeexec.CommandResult{Stdout: []byte(f3.baseB + "\n")}, nil
			}
			if strings.Contains(args, "diff-tree") {
				// Mode-only change (identical blob SHA).
				blob := strings.Repeat("9", 40)
				return fakeexec.CommandResult{Stdout: []byte(":100644 100755 " + blob + " " + blob + " M\x00a.txt\x00")}, nil
			}
			return fakeexec.CommandResult{}, nil
		})
		r3 := gitreader.New()
		r3.FS = fs3
		r3.Runner = fakeGitCommandRunner{inner: ed3}
		f3.core.Reader = r3
		modeRun, err := f3.observe("3a000000-0000-4000-8000-000000000001", "")
		Expect(err).NotTo(HaveOccurred())
		Expect(modeRun.Status).To(Equal(201))
		Expect(sourceRow(outcome(t, modeRun), "git-1")["classification"]).To(Equal("indirect"))
		Expect(sourceRow(outcome(t, modeRun), "git-1")["changed_paths"]).To(BeEmpty())

		fs3.SetFault(func(_ memfs.Op, target string) error {
			if strings.HasPrefix(target, path.Join(f3.repoA.root, ".git")) {
				return os.ErrPermission
			}
			return nil
		})
		obsDenied, err := f3.observe("3a000000-0000-4000-8000-000000000002", "")
		Expect(err).NotTo(HaveOccurred())
		Expect(obsDenied.Status).To(Equal(503))
		Expect(errorCode(t, obsDenied)).To(Equal("FILE_ACCESS_ERROR"))
		Expect(errorReason(t, obsDenied)).To(Equal("source_read_failed"))
		verDenied, err := f3.core.Verify(context.Background(), f3.token, f3.version, "evA", "3a000000-0000-4000-8000-000000000021", []byte(`{}`))
		Expect(err).NotTo(HaveOccurred())
		Expect(verDenied.Status).To(Equal(503))
		Expect(errorCode(t, verDenied)).To(Equal("FILE_ACCESS_ERROR"))
		Expect(errorReason(t, verDenied)).To(Equal("source_read_failed"))
	})
})
