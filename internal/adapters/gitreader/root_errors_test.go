package gitreader_test

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/adapters/gitreader"
	"haeryong.local/haeryong/internal/testutil/fakeexec"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

var _ = Describe("checkout read failures", Label("unit"), func() {
	// W3d (S12): only absence or an invalid structure makes a root invalid;
	// an unreadable checkout is an I/O failure that propagates.
	It("propagates an unreadable checkout instead of calling it missing", func() {
		fsys := memfs.New()
		repoDir := newMemRepo(fsys, "/repo")
		gitDir := path.Join(repoDir, ".git")
		fsys.SetFault(func(_ memfs.Op, target string) error {
			if target == gitDir || strings.HasPrefix(target, gitDir+"/") {
				return fs.ErrPermission
			}
			return nil
		})

		reader := &gitreader.Reader{Binary: "git", FS: fsys, Runner: fakeGitRunner{inner: fakeexec.NewFakeRunner()}}
		_, err := reader.ResolveHead(context.Background(), repoDir)
		Expect(err).To(HaveOccurred())
		Expect(errors.Is(err, gitreader.ErrInvalidRoot)).To(BeFalse(), "an unreadable checkout is no missing source")
		Expect(errors.Is(err, fs.ErrPermission)).To(BeTrue(), "the I/O error propagates")

		_, err = reader.ResolveHead(context.Background(), path.Join(repoDir, "absent"))
		Expect(err).To(MatchError(gitreader.ErrInvalidRoot), "an absent checkout stays invalid")
	})
})
