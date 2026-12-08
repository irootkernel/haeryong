package gitreader_test

import (
	"context"
	"io"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/adapters/gitreader"
	"haeryong.local/haeryong/internal/testutil/fakeexec"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

type fakeGitRunner struct {
	inner *fakeexec.FakeRunner
}

func (f fakeGitRunner) Run(ctx context.Context, spec gitreader.CommandSpec) ([]byte, error) {
	res, err := f.inner.Run(ctx, fakeexec.CommandSpec{
		Name: spec.Binary,
		Args: spec.Args,
		Dir:  spec.Dir,
		Env:  spec.Env,
	})
	return res.Stdout, err
}

func (f fakeGitRunner) Start(ctx context.Context, spec gitreader.CommandSpec) (gitreader.CommandProcess, error) {
	proc, err := f.inner.Start(ctx, fakeexec.CommandSpec{
		Name: spec.Binary,
		Args: spec.Args,
		Dir:  spec.Dir,
		Env:  spec.Env,
	})
	if err != nil {
		return nil, err
	}
	return proc, nil
}

var _ = Describe("gitreader Runner and FS DI seams", Label("unit"), func() {
	It("resolves revisions, head, changed paths, and streams blobs using fakeexec + memfs with zero real git or disk I/O", func() {
		fsys := memfs.New()
		Expect(fsys.MkdirAll("/repo/.git/objects", 0700)).To(Succeed())
		Expect(fsys.MkdirAll("/repo/.git/refs", 0700)).To(Succeed())
		Expect(fsys.WriteBytes("/repo/.git/HEAD", []byte("ref: refs/heads/main\n"), 0600)).To(Succeed())

		rev := "0123456789abcdef0123456789abcdef01234567"
		execDouble := fakeexec.NewFakeRunner()
		execDouble.OnCommand("git", []string{"rev-parse", "--verify", "--quiet", "HEAD^{commit}"}, fakeexec.CommandResult{
			Stdout: []byte(rev + "\n"),
		}, nil)
		execDouble.OnCommand("git", []string{"cat-file", "-e", rev + "^{commit}"}, fakeexec.CommandResult{}, nil)
		execDouble.OnCommand("git", []string{"cat-file", "-e", rev + ":README.md"}, fakeexec.CommandResult{}, nil)
		execDouble.OnCommand("git", []string{"cat-file", "blob", rev + ":README.md"}, fakeexec.CommandResult{
			Stdout: []byte("# In-memory blob\n"),
		}, nil)
		execDouble.OnCommand("git", []string{"diff-tree"}, fakeexec.CommandResult{
			Stdout: []byte(":100644 100644 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb M\x00README.md\x00"),
		}, nil)

		r := gitreader.New()
		r.FS = fsys
		r.Runner = fakeGitRunner{inner: execDouble}

		head, err := r.ResolveHead(context.Background(), "/repo")
		Expect(err).NotTo(HaveOccurred())
		Expect(head).To(Equal(rev))

		Expect(r.ResolveRevision(context.Background(), "/repo", rev)).To(Succeed())

		changed, err := r.ChangedPaths(context.Background(), "/repo", rev, rev, []string{"README.md"})
		Expect(err).NotTo(HaveOccurred())
		Expect(changed).To(Equal([]string{"README.md"}))

		stream, err := r.ReadBlob(context.Background(), "/repo", rev, "README.md")
		Expect(err).NotTo(HaveOccurred())
		data, err := io.ReadAll(stream)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(data)).To(Equal("# In-memory blob\n"))
		Expect(stream.Close()).To(Succeed())

		// Missing root fails without touching OS disk.
		Expect(r.ResolveRevision(context.Background(), "/does-not-exist", rev)).To(MatchError(gitreader.ErrInvalidRoot))
	})
})
