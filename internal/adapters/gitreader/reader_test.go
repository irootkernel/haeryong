package gitreader_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"path"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/adapters/gitreader"
	"haeryong.local/haeryong/internal/application/source"
	"haeryong.local/haeryong/internal/testutil/fakeexec"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

func newMemRepo(fsys *memfs.MemFS, dir string) string {
	GinkgoHelper()
	Expect(fsys.MkdirAll(path.Join(dir, ".git", "objects"), 0o755)).To(Succeed())
	Expect(fsys.MkdirAll(path.Join(dir, ".git", "refs"), 0o755)).To(Succeed())
	Expect(fsys.WriteBytes(path.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)).To(Succeed())
	return dir
}

func sha(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }

func envMap(env []string) map[string]string {
	out := make(map[string]string, len(env))
	for _, entry := range env {
		if k, v, ok := strings.Cut(entry, "="); ok {
			out[k] = v
		}
	}
	return out
}

var _ = Describe("system git reader", Label("unit"), func() {
	var (
		fsys   *memfs.MemFS
		runner *fakeexec.FakeRunner
		reader *gitreader.Reader
		ctx    context.Context
	)
	BeforeEach(func() {
		fsys = memfs.New()
		runner = fakeexec.NewFakeRunner()
		reader = &gitreader.Reader{Binary: "git", FS: fsys, Runner: fakeGitRunner{inner: runner}}
		ctx = context.Background()
	})

	It("verifies a pinned commit exists and rejects unknown revisions", func() {
		dir := newMemRepo(fsys, "/repo")
		id := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		runner.OnCommand("git", []string{"cat-file", "-e", id + "^{commit}"}, fakeexec.CommandResult{}, nil)
		runner.SetDefault(func(_ context.Context, _ fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
			return fakeexec.CommandResult{ExitCode: 1}, &fakeexec.ExitError{ExitCode: 1}
		})

		Expect(reader.ResolveRevision(ctx, dir, id)).To(Succeed())
		Expect(reader.ResolveRevision(ctx, dir, strings.Repeat("0", len(id)))).To(MatchError(gitreader.ErrObjectMissing))
		Expect(reader.ResolveRevision(ctx, dir, "HEAD")).To(MatchError(gitreader.ErrObjectMissing), "branch labels are never accepted")
	})

	It("streams exact blob bytes at the pinned revision", func() {
		dir := newMemRepo(fsys, "/repo")
		id := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		content := "package main\n\nfunc main() {}\n"
		runner.OnCommand("git", []string{"cat-file", "-e", id + ":pkg/main.go"}, fakeexec.CommandResult{}, nil)
		runner.OnCommand("git", []string{"cat-file", "blob", id + ":pkg/main.go"}, fakeexec.CommandResult{Stdout: []byte(content)}, nil)

		stream, err := reader.ReadBlob(ctx, dir, id, "pkg/main.go")
		Expect(err).NotTo(HaveOccurred())
		blob, err := io.ReadAll(stream)
		Expect(err).NotTo(HaveOccurred())
		Expect(stream.Close()).To(Succeed())
		Expect(blob).To(Equal([]byte(content)))
	})

	It("keeps reading identical bytes while the working tree and branch move", func() {
		dir := newMemRepo(fsys, "/repo")
		id := "cccccccccccccccccccccccccccccccccccccccc"
		runner.OnCommand("git", []string{"cat-file", "-e", id + ":svc/retry.go"}, fakeexec.CommandResult{}, nil)
		runner.OnCommand("git", []string{"cat-file", "blob", id + ":svc/retry.go"}, fakeexec.CommandResult{Stdout: []byte("v1 line\n")}, nil)

		hashes := map[string]bool{}
		for i := 0; i < 3; i++ {
			Expect(fsys.WriteBytes(path.Join(dir, "svc/retry.go"), []byte("working copy mutation\n"), 0o644)).To(Succeed())
			stream, err := reader.ReadBlob(ctx, dir, id, "svc/retry.go")
			Expect(err).NotTo(HaveOccurred())
			result, err := source.SelectBounded(stream, 0, 0, 0)
			Expect(err).NotTo(HaveOccurred())
			Expect(stream.Close()).To(Succeed())
			hashes[result.SHA] = true
		}
		Expect(hashes).To(HaveLen(1), "pinned reads must stay byte-identical under races")
		Expect(hashes).To(HaveKey(sha([]byte("v1 line\n"))))
	})

	It("reports missing paths as object-missing facts", func() {
		dir := newMemRepo(fsys, "/repo")
		id := "dddddddddddddddddddddddddddddddddddddddd"
		runner.OnCommand("git", []string{"cat-file", "-e", id + ":missing.txt"}, fakeexec.CommandResult{ExitCode: 128}, &fakeexec.ExitError{ExitCode: 128})

		_, err := reader.ReadBlob(ctx, dir, id, "missing.txt")
		Expect(err).To(MatchError(gitreader.ErrObjectMissing))
	})

	It("rejects unclean repository-relative locations", func() {
		Expect(gitreader.ValidateLocation("../escape.go")).To(MatchError(gitreader.ErrInvalidLocation))
		Expect(gitreader.ValidateLocation("a/../b.go")).To(MatchError(gitreader.ErrInvalidLocation))
		Expect(gitreader.ValidateLocation("/abs.go")).To(MatchError(gitreader.ErrInvalidLocation))
		Expect(gitreader.ValidateLocation("")).To(MatchError(gitreader.ErrInvalidLocation))
		Expect(gitreader.ValidateLocation("pkg/main.go")).To(Succeed())
		Expect(gitreader.ValidateLocation("유니코드/파일.go")).To(Succeed())
	})

	DescribeTable("reports a missing HEAD commit as ErrObjectMissing", func(exitCode int) {
		dir := newMemRepo(fsys, "/repo")
		runner.OnCommand("git", []string{"rev-parse", "--verify", "--quiet", "HEAD^{commit}"}, fakeexec.CommandResult{ExitCode: exitCode}, &fakeexec.ExitError{ExitCode: exitCode})

		head, err := reader.ResolveHead(ctx, dir)
		Expect(err).To(MatchError(gitreader.ErrObjectMissing))
		Expect(head).To(BeEmpty())
	},
		Entry("unborn HEAD", 1),
		Entry("missing HEAD object", 128),
	)

	It("keeps HEAD execution failures distinct from missing objects", func() {
		dir := newMemRepo(fsys, "/repo")
		runner.SetDefault(func(_ context.Context, _ fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
			return fakeexec.CommandResult{}, errors.Join(fs.ErrNotExist, errors.New("executable file not found"))
		})
		unavailable := &gitreader.Reader{Binary: path.Join(dir, "absent-git"), FS: fsys, Runner: fakeGitRunner{inner: runner}}
		head, err := unavailable.ResolveHead(ctx, dir)
		Expect(err).To(MatchError(gitreader.ErrGitUnavailable))
		Expect(err).NotTo(MatchError(gitreader.ErrObjectMissing))
		Expect(head).To(BeEmpty())
	})

	It("resolves the branch head once and diffs cited paths only", func() {
		dir := newMemRepo(fsys, "/repo")
		base := "1111111111111111111111111111111111111111"
		tip := "2222222222222222222222222222222222222222"
		b1 := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		b2 := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

		runner.OnCommand("git", []string{"rev-parse", "--verify", "--quiet", "HEAD^{commit}"}, fakeexec.CommandResult{Stdout: []byte(tip + "\n")}, nil)
		runner.On(func(spec fakeexec.CommandSpec) bool {
			return len(spec.Args) > 0 && spec.Args[0] == "diff-tree"
		}, func(_ context.Context, spec fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
			for i, a := range spec.Args {
				if a == "--" {
					Expect(spec.Args[i+1:]).To(Equal([]string{"svc/retry.go"}))
					return fakeexec.CommandResult{
						Stdout: []byte(":100644 100644 " + b1 + " " + b2 + " M\x00svc/retry.go\x00"),
					}, nil
				}
			}
			return fakeexec.CommandResult{
				Stdout: []byte(":100644 100644 " + b1 + " " + b2 + " M\x00svc/retry.go\x00:100644 100644 " + b1 + " " + b2 + " M\x00ui/page.html\x00"),
			}, nil
		})

		head, err := reader.ResolveHead(ctx, dir)
		Expect(err).NotTo(HaveOccurred())
		Expect(head).To(Equal(tip))
		cited, err := reader.ChangedPaths(ctx, dir, base, tip, []string{"svc/retry.go"})
		Expect(err).NotTo(HaveOccurred())
		Expect(cited).To(ConsistOf("svc/retry.go"))
		all, err := reader.ChangedPaths(ctx, dir, base, tip, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(all).To(ConsistOf("svc/retry.go", "ui/page.html"))
	})
})

var _ = Describe("hardened reader environment", Label("unit"), func() {
	var (
		fsys   *memfs.MemFS
		runner *fakeexec.FakeRunner
		reader *gitreader.Reader
		ctx    context.Context
	)
	BeforeEach(func() {
		fsys = memfs.New()
		runner = fakeexec.NewFakeRunner()
		reader = &gitreader.Reader{Binary: "git", FS: fsys, Runner: fakeGitRunner{inner: runner}}
		ctx = context.Background()
	})

	It("ignores replace refs that would change exact-revision bytes", func() {
		GinkgoT().Setenv("GIT_DIR", "/poison/git")
		GinkgoT().Setenv("GIT_WORK_TREE", "/poison/work")
		dir := newMemRepo(fsys, "/repo")
		v1 := "1111111111111111111111111111111111111111"
		runner.OnCommand("git", []string{"cat-file", "-e", v1 + ":svc/a.go"}, fakeexec.CommandResult{}, nil)
		runner.OnCommand("git", []string{"cat-file", "blob", v1 + ":svc/a.go"}, fakeexec.CommandResult{Stdout: []byte("original bytes\n")}, nil)

		stream, err := reader.ReadBlob(ctx, dir, v1, "svc/a.go")
		Expect(err).NotTo(HaveOccurred())
		blob, err := io.ReadAll(stream)
		Expect(err).NotTo(HaveOccurred())
		Expect(stream.Close()).To(Succeed())
		Expect(string(blob)).To(Equal("original bytes\n"))

		calls := runner.Calls()
		Expect(calls).NotTo(BeEmpty())
		for _, call := range calls {
			env := envMap(call.Spec.Env)
			Expect(env["GIT_NO_REPLACE_OBJECTS"]).To(Equal("1"))
			Expect(env["GIT_NO_LAZY_FETCH"]).To(Equal("1"))
			Expect(env["GIT_CONFIG_NOSYSTEM"]).To(Equal("1"))
			Expect(env["GIT_TERMINAL_PROMPT"]).To(Equal("0"))
			Expect(env).NotTo(HaveKey("GIT_DIR"))
			Expect(env).NotTo(HaveKey("GIT_WORK_TREE"))
		}
	})

	It("treats cited paths as literal pathspecs, never magic", func() {
		dir := newMemRepo(fsys, "/repo")
		base := "1111111111111111111111111111111111111111"
		tip := "2222222222222222222222222222222222222222"
		b1 := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		b2 := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

		runner.On(func(spec fakeexec.CommandSpec) bool {
			return len(spec.Args) > 0 && spec.Args[0] == "diff-tree"
		}, func(_ context.Context, spec fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
			env := envMap(spec.Env)
			Expect(env["GIT_LITERAL_PATHSPECS"]).To(Equal("1"))
			for i, a := range spec.Args {
				if a == "--" && i+1 < len(spec.Args) && spec.Args[i+1] == "svc/a.go" {
					return fakeexec.CommandResult{
						Stdout: []byte(":100644 100644 " + b1 + " " + b2 + " M\x00svc/a.go\x00"),
					}, nil
				}
			}
			return fakeexec.CommandResult{}, nil
		})

		changed, err := reader.ChangedPaths(ctx, dir, base, tip, []string{":(glob)svc/*.go"})
		Expect(err).NotTo(HaveOccurred())
		Expect(changed).To(BeEmpty(), "magic pathspec was treated literally, matching no path")
		literal, err := reader.ChangedPaths(ctx, dir, base, tip, []string{"svc/a.go"})
		Expect(err).NotTo(HaveOccurred())
		Expect(literal).To(ConsistOf("svc/a.go"))
	})
})

var _ = Describe("infrastructure failures are never source facts", Label("unit"), func() {
	It("classifies a missing binary as ErrGitUnavailable (C12)", func() {
		fsys := memfs.New()
		root := newMemRepo(fsys, "/repo")
		other := "/other"
		Expect(fsys.MkdirAll(other, 0o755)).To(Succeed())

		runner := fakeexec.NewFakeRunner()
		runner.SetDefault(func(_ context.Context, _ fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
			return fakeexec.CommandResult{}, errors.Join(fs.ErrNotExist, errors.New("no such file or directory"))
		})
		reader := &gitreader.Reader{Binary: "/nonexistent/haeryong-git-probe", FS: fsys, Runner: fakeGitRunner{inner: runner}}

		err := reader.ResolveRevision(context.Background(), root, strings.Repeat("a1b2c3d4", 5))
		Expect(err).To(MatchError(gitreader.ErrGitUnavailable))
		Expect(err).NotTo(MatchError(gitreader.ErrObjectMissing))

		_, err = reader.ReadBlob(context.Background(), other, strings.Repeat("a1b2c3d4", 5), "f.txt")
		Expect(err).To(MatchError(gitreader.ErrGitUnavailable))
		Expect(err).NotTo(MatchError(gitreader.ErrObjectMissing))
	})
})

var _ = Describe("ceiling and invalid repositories (S10)", Label("unit"), func() {
	var (
		fsys   *memfs.MemFS
		runner *fakeexec.FakeRunner
		reader *gitreader.Reader
		ctx    context.Context
	)
	BeforeEach(func() {
		fsys = memfs.New()
		runner = fakeexec.NewFakeRunner()
		reader = &gitreader.Reader{Binary: "git", FS: fsys, Runner: fakeGitRunner{inner: runner}}
		ctx = context.Background()
	})

	It("never discovers a parent repository above the approved root", func() {
		parent := newMemRepo(fsys, "/parent")
		child := path.Join(parent, "child")
		Expect(fsys.MkdirAll(child, 0o755)).To(Succeed())
		Expect(fsys.WriteBytes(path.Join(child, ".git"), []byte("not a gitfile"), 0o644)).To(Succeed())

		err := reader.ResolveRevision(ctx, child, strings.Repeat("1", 40))
		Expect(err).To(MatchError(gitreader.ErrInvalidRoot))
		Expect(runner.Calls()).To(BeEmpty())
	})

	It("supports gitfile checkouts (.git file naming a gitdir)", func() {
		parent := newMemRepo(fsys, "/parent")
		admin := path.Join(parent, ".git", "worktrees", "wt")
		Expect(fsys.WriteBytes(path.Join(admin, "HEAD"), []byte("1111111111111111111111111111111111111111\n"), 0o644)).To(Succeed())
		Expect(fsys.WriteBytes(path.Join(admin, "commondir"), []byte("../..\n"), 0o644)).To(Succeed())
		work := "/wt"
		Expect(fsys.MkdirAll(work, 0o755)).To(Succeed())
		Expect(fsys.WriteBytes(path.Join(work, ".git"), []byte("gitdir: "+admin+"\n"), 0o644)).To(Succeed())

		head := "1111111111111111111111111111111111111111"
		runner.OnCommand("git", []string{"cat-file", "-e", head + "^{commit}"}, fakeexec.CommandResult{}, nil)
		Expect(reader.ResolveRevision(ctx, work, head)).To(Succeed())
	})
})

var _ = Describe("repository detection and the discovery ceiling", Label("unit"), func() {
	var (
		fsys   *memfs.MemFS
		runner *fakeexec.FakeRunner
		reader *gitreader.Reader
		ctx    context.Context
	)
	BeforeEach(func() {
		fsys = memfs.New()
		runner = fakeexec.NewFakeRunner()
		reader = &gitreader.Reader{Binary: "git", FS: fsys, Runner: fakeGitRunner{inner: runner}}
		ctx = context.Background()
	})

	It("never discovers the parent repository through an empty .git directory", func() {
		parent := newMemRepo(fsys, "/parent")
		child := path.Join(parent, "child")
		Expect(fsys.MkdirAll(path.Join(child, ".git"), 0o755)).To(Succeed())

		err := reader.ResolveRevision(ctx, child, strings.Repeat("1", 40))
		Expect(err).To(MatchError(gitreader.ErrInvalidRoot), "missing_source, never the parent's objects")
		Expect(runner.Calls()).To(BeEmpty())
	})

	It("never discovers the parent repository through a stray HEAD file", func() {
		parent := newMemRepo(fsys, "/parent")
		child := path.Join(parent, "child2")
		Expect(fsys.WriteBytes(path.Join(child, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)).To(Succeed())

		err := reader.ResolveRevision(ctx, child, strings.Repeat("1", 40))
		Expect(err).To(MatchError(gitreader.ErrInvalidRoot))
		Expect(runner.Calls()).To(BeEmpty())
	})

	It("rejects a half-built .git directory that git itself would not accept", func() {
		parent := newMemRepo(fsys, "/parent")
		child := path.Join(parent, "half")
		Expect(fsys.MkdirAll(path.Join(child, ".git", "objects"), 0o755)).To(Succeed())
		Expect(fsys.WriteBytes(path.Join(child, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)).To(Succeed())

		Expect(reader.ResolveRevision(ctx, child, strings.Repeat("1", 40))).To(MatchError(gitreader.ErrInvalidRoot))
		Expect(runner.Calls()).To(BeEmpty())
	})

	It("stops discovery at the resolved parent of a symlinked root", func() {
		parent := newMemRepo(fsys, "/parent")
		child := path.Join(parent, "half")
		Expect(fsys.MkdirAll(path.Join(child, ".git", "objects"), 0o755)).To(Succeed())
		Expect(fsys.WriteBytes(path.Join(child, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)).To(Succeed())
		Expect(fsys.MkdirAll("/external", 0o755)).To(Succeed())
		link := "/external/link"
		Expect(fsys.Symlink(child, link)).To(Succeed())

		reader.EvalSymlinks = func(p string) (string, error) {
			if p == link {
				return child, nil
			}
			return p, nil
		}
		head := "1111111111111111111111111111111111111111"
		runner.OnCommand("git", []string{"cat-file", "-e", head + ":p.txt"}, fakeexec.CommandResult{ExitCode: 128}, &fakeexec.ExitError{ExitCode: 128})

		Expect(reader.ResolveRevision(ctx, link, head)).To(MatchError(gitreader.ErrInvalidRoot))

		stream, err := reader.ReadBlob(ctx, link, head, "p.txt")
		Expect(err).To(MatchError(gitreader.ErrObjectMissing), "the blob read never reaches the parent repository")
		Expect(stream).To(BeNil())

		calls := runner.Calls()
		Expect(calls).To(HaveLen(1))
		Expect(envMap(calls[0].Spec.Env)["GIT_CEILING_DIRECTORIES"]).To(Equal(parent))
	})

	It("resolves a linked worktree through its common dir", func() {
		parent := newMemRepo(fsys, "/parent")
		admin := path.Join(parent, ".git", "worktrees", "wt")
		Expect(fsys.WriteBytes(path.Join(admin, "HEAD"), []byte("1111111111111111111111111111111111111111\n"), 0o644)).To(Succeed())
		Expect(fsys.WriteBytes(path.Join(admin, "commondir"), []byte("../..\n"), 0o644)).To(Succeed())
		work := "/wt"
		Expect(fsys.MkdirAll(work, 0o755)).To(Succeed())
		Expect(fsys.WriteBytes(path.Join(work, ".git"), []byte("gitdir: "+admin+"\n"), 0o644)).To(Succeed())

		// Verify admin itself has neither objects/ nor refs/ — both come from commondir.
		_, err := fsys.Stat(path.Join(admin, "objects"))
		Expect(err).To(HaveOccurred())
		_, err = fsys.Stat(path.Join(admin, "refs"))
		Expect(err).To(HaveOccurred())

		head := "1111111111111111111111111111111111111111"
		runner.OnCommand("git", []string{"cat-file", "-e", head + "^{commit}"}, fakeexec.CommandResult{}, nil)
		Expect(reader.ResolveRevision(ctx, work, head)).To(Succeed())
	})

	It("accepts a bare repository root", func() {
		bare := "/bare.git"
		Expect(fsys.MkdirAll(path.Join(bare, "objects"), 0o755)).To(Succeed())
		Expect(fsys.MkdirAll(path.Join(bare, "refs"), 0o755)).To(Succeed())
		Expect(fsys.WriteBytes(path.Join(bare, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)).To(Succeed())

		head := "1111111111111111111111111111111111111111"
		runner.OnCommand("git", []string{"cat-file", "-e", head + "^{commit}"}, fakeexec.CommandResult{}, nil)
		Expect(reader.ResolveRevision(ctx, bare, head)).To(Succeed())
	})
})
