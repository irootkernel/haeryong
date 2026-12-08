package staging

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"path"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

type memDirRoot struct {
	fs  *memfs.MemFS
	dir string
}

func (r memDirRoot) join(name string) string { return path.Join(r.dir, name) }
func (r memDirRoot) Open(name string) (DirectoryFile, error) {
	return r.fs.Open(r.join(name))
}
func (r memDirRoot) Stat(name string) (fs.FileInfo, error)  { return r.fs.Stat(r.join(name)) }
func (r memDirRoot) Lstat(name string) (fs.FileInfo, error) { return r.fs.Lstat(r.join(name)) }
func (r memDirRoot) Readlink(name string) (string, error)   { return r.fs.Readlink(r.join(name)) }
func (r memDirRoot) Close() error                           { return nil }

type memDirFS struct {
	fs *memfs.MemFS
}

func (d memDirFS) Lstat(name string) (fs.FileInfo, error) { return d.fs.Lstat(name) }
func (d memDirFS) OpenRoot(name string) (DirectoryRoot, error) {
	return memDirRoot{fs: d.fs, dir: name}, nil
}
func (d memDirFS) SameFile(a, b fs.FileInfo) bool { return d.fs.SameFile(a, b) }

var _ = Describe("staging ArchiveDirectoryFS DI seam", Label("unit"), func() {
	It("archives an in-memory directory tree and expands it cleanly without touching disk", func() {
		fsys := memfs.New()
		Expect(fsys.WriteBytes("/out/index.html", []byte("<h1>hello</h1>"), 0600)).To(Succeed())
		Expect(fsys.WriteBytes("/out/assets/app.js", []byte("console.log(1)"), 0600)).To(Succeed())
		Expect(fsys.Symlink("index.html", "/out/main.html")).To(Succeed())

		var buf bytes.Buffer
		Expect(ArchiveDirectoryFS(context.Background(), memDirFS{fs: fsys}, "/out", &buf, func() error { return nil })).To(Succeed())

		got := map[string]string{}
		codec := New()
		err := codec.Expand(context.Background(), bytes.NewReader(buf.Bytes()), int64(buf.Len()), func(entry importer.EntryInput, body io.Reader) error {
			if entry.Kind == "file" {
				raw, readErr := io.ReadAll(body)
				if readErr != nil {
					return readErr
				}
				got[entry.Path] = string(raw)
			} else if entry.Kind == "symlink" {
				got[entry.Path] = "->" + entry.LinkTarget
			}
			return nil
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(map[string]string{
			"index.html":    "<h1>hello</h1>",
			"assets/app.js": "console.log(1)",
			"main.html":     "->index.html",
		}))
	})
})
