package contentstore

import (
	"context"
	"io"
	"io/fs"
	"path"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/testutil/memfs"
)

type memRootFS struct {
	fs  *memfs.MemFS
	dir string
}

func (r memRootFS) join(name string) string { return path.Join(r.dir, name) }
func (r memRootFS) Open(name string) (RootFile, error) {
	return r.fs.Open(r.join(name))
}
func (r memRootFS) OpenFile(name string, flag int, perm fs.FileMode) (RootFile, error) {
	return r.fs.OpenFile(r.join(name), flag, perm)
}
func (r memRootFS) Lstat(name string) (fs.FileInfo, error) { return r.fs.Lstat(r.join(name)) }
func (r memRootFS) Rename(oldname, newname string) error {
	return r.fs.Rename(r.join(oldname), r.join(newname))
}
func (r memRootFS) Remove(name string) error       { return r.fs.Remove(r.join(name)) }
func (r memRootFS) SameFile(a, b fs.FileInfo) bool { return r.fs.SameFile(a, b) }
func (r memRootFS) SyncDir() error                 { return nil }
func (r memRootFS) Close() error                   { return nil }

var _ = Describe("contentstore NewWithRoot DI seam", Label("unit"), func() {
	It("stages, finalizes, verified-reads, and deletes objects in memfs with zero disk I/O", func() {
		fsys := memfs.New()
		Expect(fsys.MkdirAll("/objects", 0700)).To(Succeed())

		store, err := NewWithRoot(memRootFS{fs: fsys, dir: "/objects"})
		Expect(err).NotTo(HaveOccurred())
		defer store.Close()

		ctx := context.Background()
		staged, err := store.Stage(ctx, strings.NewReader("in-memory object bytes"))
		Expect(err).NotTo(HaveOccurred())

		obj, err := store.Finalize(ctx, staged, func(_ Object, publish func() error) error {
			return publish()
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(obj.Size).To(Equal(int64(len("in-memory object bytes"))))

		var readBack string
		Expect(store.VerifiedRead(ctx, obj, func(r io.ReadSeeker) error {
			raw, readErr := io.ReadAll(r)
			readBack = string(raw)
			return readErr
		})).To(Succeed())
		Expect(readBack).To(Equal("in-memory object bytes"))

		Expect(store.Delete(obj)).To(Succeed())
		Expect(fsys.Files()).To(BeEmpty())
	})
})
