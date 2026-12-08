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

var _ = Describe("git command termination", Label("unit"), func() {
	It("keeps signal termination distinct from missing targets", func() {
		fsys := memfs.New()
		repoDir := newMemRepo(fsys, "/repo")
		revision := "1111111111111111111111111111111111111111"

		runner := fakeexec.NewFakeRunner()
		runner.SetDefault(func(_ context.Context, _ fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
			return fakeexec.CommandResult{ExitCode: 137}, &fakeexec.ExitError{ExitCode: 137, Signaled: true}
		})
		reader := &gitreader.Reader{Binary: "git", FS: fsys, Runner: fakeGitRunner{inner: runner}}

		ctx := context.Background()
		head, err := reader.ResolveHead(ctx, repoDir)
		Expect(err).To(MatchError(gitreader.ErrGitUnavailable))
		Expect(head).To(BeEmpty())
		Expect(reader.ResolveRevision(ctx, repoDir, revision)).To(MatchError(gitreader.ErrGitUnavailable))
		stream, err := reader.ReadBlob(ctx, repoDir, revision, "f.txt")
		Expect(err).To(MatchError(gitreader.ErrGitUnavailable))
		Expect(stream).To(BeNil())
		Expect(ctx.Err()).NotTo(HaveOccurred(), "the process ended without context cancellation")
	})

	DescribeTable("classifies the blob process when closing its stream", func(waitErr error, cancelled bool, expected error) {
		fsys := memfs.New()
		repoDir := newMemRepo(fsys, "/repo")
		revision := "1111111111111111111111111111111111111111"

		runner := fakeexec.NewFakeRunner()
		runner.OnCommand("git", []string{"cat-file", "-e", revision + ":f.txt"}, fakeexec.CommandResult{}, nil)
		runner.OnStart(func(spec fakeexec.CommandSpec) bool {
			return len(spec.Args) >= 2 && spec.Args[0] == "cat-file" && spec.Args[1] == "blob"
		}, func(ctx context.Context, _ fakeexec.CommandSpec) (fakeexec.Process, error) {
			return fakeexec.NewFakeProcess(ctx, 4242, func(_ context.Context, _ io.Reader, _, _ io.Writer) error {
				return waitErr
			}), nil
		})
		reader := &gitreader.Reader{Binary: "git", FS: fsys, Runner: fakeGitRunner{inner: runner}}

		ctx, cancel := context.WithCancel(context.Background())
		DeferCleanup(cancel)
		stream, err := reader.ReadBlob(ctx, repoDir, revision, "f.txt")
		Expect(err).NotTo(HaveOccurred())
		_, err = io.ReadAll(stream)
		Expect(err).NotTo(HaveOccurred())
		if cancelled {
			cancel()
		}
		Expect(stream.Close()).To(MatchError(expected))
	},
		Entry("a signal is infrastructure failure", &fakeexec.ExitError{ExitCode: 137, Signaled: true}, false, gitreader.ErrGitUnavailable),
		Entry("a normal failure remains an early-ended stream", &fakeexec.ExitError{ExitCode: 1, Signaled: false}, false, io.ErrUnexpectedEOF),
		Entry("cancellation takes precedence over the process outcome", &fakeexec.ExitError{ExitCode: 137, Signaled: true}, true, context.Canceled),
	)

	It("preserves cancellation for target resolution and the blob pre-check", func() {
		fsys := memfs.New()
		repoDir := newMemRepo(fsys, "/repo")
		revision := "1111111111111111111111111111111111111111"

		runner := fakeexec.NewFakeRunner()
		runner.SetDefault(func(ctx context.Context, _ fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
			return fakeexec.CommandResult{}, ctx.Err()
		})
		reader := &gitreader.Reader{Binary: "git", FS: fsys, Runner: fakeGitRunner{inner: runner}}

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := reader.ResolveHead(ctx, repoDir)
		Expect(err).To(MatchError(context.Canceled))
		Expect(reader.ResolveRevision(ctx, repoDir, revision)).To(MatchError(context.Canceled))
		stream, err := reader.ReadBlob(ctx, repoDir, revision, "f.txt")
		Expect(err).To(MatchError(context.Canceled))
		Expect(stream).To(BeNil())
	})
})
