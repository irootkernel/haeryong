package contentstore

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"syscall"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/testutil/memfs"
)

type memStatFileInfo struct {
	fs.FileInfo
	nlink uint16
}

func (i memStatFileInfo) Sys() any {
	return &syscall.Stat_t{Uid: uint32(os.Getuid()), Nlink: i.nlink}
}

type memRootFile struct {
	memfs.File
	nlink uint16
}

func (f memRootFile) Stat() (fs.FileInfo, error) {
	info, err := f.File.Stat()
	if err != nil {
		return nil, err
	}
	if f.nlink > 0 {
		return memStatFileInfo{FileInfo: info, nlink: f.nlink}, nil
	}
	return info, nil
}

type memRootFS struct {
	fs        *memfs.MemFS
	dir       string
	hardlinks map[string]bool
}

func (r memRootFS) join(name string) string { return path.Join(r.dir, name) }
func (r memRootFS) nlinkFor(name string) uint16 {
	if r.hardlinks != nil && r.hardlinks[name] {
		return 2
	}
	return 0
}
func (r memRootFS) Open(name string) (RootFile, error) {
	f, err := r.fs.Open(r.join(name))
	if err != nil {
		return nil, err
	}
	return memRootFile{File: f, nlink: r.nlinkFor(name)}, nil
}
func (r memRootFS) OpenFile(name string, flag int, perm fs.FileMode) (RootFile, error) {
	f, err := r.fs.OpenFile(r.join(name), flag, perm)
	if err != nil {
		return nil, err
	}
	return memRootFile{File: f, nlink: r.nlinkFor(name)}, nil
}
func (r memRootFS) Lstat(name string) (fs.FileInfo, error) {
	info, err := r.fs.Lstat(r.join(name))
	if err != nil {
		return nil, err
	}
	if n := r.nlinkFor(name); n > 0 {
		return memStatFileInfo{FileInfo: info, nlink: n}, nil
	}
	return info, nil
}
func (r memRootFS) Rename(oldname, newname string) error {
	return r.fs.Rename(r.join(oldname), r.join(newname))
}
func (r memRootFS) Remove(name string) error { return r.fs.Remove(r.join(name)) }
func (r memRootFS) SameFile(a, b fs.FileInfo) bool {
	if w, ok := a.(memStatFileInfo); ok {
		a = w.FileInfo
	}
	if w, ok := b.(memStatFileInfo); ok {
		b = w.FileInfo
	}
	return r.fs.SameFile(a, b)
}
func (r memRootFS) SyncDir() error { return nil }
func (r memRootFS) Close() error   { return nil }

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
