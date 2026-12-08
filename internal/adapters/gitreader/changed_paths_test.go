package gitreader_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/adapters/gitreader"
	"haeryong.local/haeryong/internal/testutil/fakeexec"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

var _ = Describe("changed path listing", Label("unit"), func() {
	// W3b L10: the listing is NUL-separated, so names with non-ASCII bytes,
	// spaces or quotes are never C-quoted and compare byte for byte with a
	// cited path.
	It("reports changed paths exactly, without C-quoting", func() {
		fsys := memfs.New()
		repoDir := newMemRepo(fsys, "/repo")
		base := "1111111111111111111111111111111111111111"
		tip := "2222222222222222222222222222222222222222"
		blobA := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		blobB := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

		runner := fakeexec.NewFakeRunner()
		runner.On(func(spec fakeexec.CommandSpec) bool {
			return len(spec.Args) > 0 && spec.Args[0] == "diff-tree"
		}, func(_ context.Context, spec fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
			Expect(spec.Args).To(ContainElement("-z"))
			// Check whether cited paths were passed after "--".
			for i, a := range spec.Args {
				if a == "--" && i+1 < len(spec.Args) && spec.Args[i+1] == "문서 a.txt" {
					return fakeexec.CommandResult{
						Stdout: []byte(":000000 100644 0000000000000000000000000000000000000000 " + blobB + " A\x00문서 a.txt\x00"),
					}, nil
				}
			}
			out := ":000000 100644 0000000000000000000000000000000000000000 " + blobA + " A\x00문서 a.txt\x00" +
				":000000 100644 0000000000000000000000000000000000000000 " + blobA + " A\x00quote\"d.txt\x00" +
				":000000 100644 0000000000000000000000000000000000000000 " + blobB + " A\x00dir/tab\tname.txt\x00"
			return fakeexec.CommandResult{Stdout: []byte(out)}, nil
		})

		reader := &gitreader.Reader{Binary: "git", FS: fsys, Runner: fakeGitRunner{inner: runner}}
		paths, err := reader.ChangedPaths(context.Background(), repoDir, base, tip, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(paths).To(ConsistOf("문서 a.txt", "quote\"d.txt", "dir/tab\tname.txt"))

		cited, err := reader.ChangedPaths(context.Background(), repoDir, base, tip, []string{"문서 a.txt"})
		Expect(err).NotTo(HaveOccurred())
		Expect(cited).To(Equal([]string{"문서 a.txt"}))
	})

	// W3d (plan r4 §7.6): a mode-only change keeps the blob, so it is no byte
	// difference.
	It("ignores a mode-only change", func() {
		fsys := memfs.New()
		repoDir := newMemRepo(fsys, "/repo")
		base := "1111111111111111111111111111111111111111"
		tip := "2222222222222222222222222222222222222222"
		changed := "3333333333333333333333333333333333333333"
		sameBlob := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		newBlob := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

		runner := fakeexec.NewFakeRunner()
		runner.On(func(spec fakeexec.CommandSpec) bool {
			return len(spec.Args) >= 7 && spec.Args[0] == "diff-tree" && spec.Args[5] == base && spec.Args[6] == tip
		}, func(_ context.Context, _ fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
			return fakeexec.CommandResult{
				Stdout: []byte(":100644 100755 " + sameBlob + " " + sameBlob + " M\x00run.sh\x00"),
			}, nil
		})
		runner.On(func(spec fakeexec.CommandSpec) bool {
			return len(spec.Args) >= 7 && spec.Args[0] == "diff-tree" && spec.Args[5] == tip && spec.Args[6] == changed
		}, func(_ context.Context, _ fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
			return fakeexec.CommandResult{
				Stdout: []byte(":100755 100755 " + sameBlob + " " + newBlob + " M\x00run.sh\x00"),
			}, nil
		})

		reader := &gitreader.Reader{Binary: "git", FS: fsys, Runner: fakeGitRunner{inner: runner}}
		paths, err := reader.ChangedPaths(context.Background(), repoDir, base, tip, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(paths).To(BeEmpty())

		paths, err = reader.ChangedPaths(context.Background(), repoDir, tip, changed, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(paths).To(Equal([]string{"run.sh"}), "a content change still counts")
	})
})
