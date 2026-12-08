package clientstate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/transfer"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

type memStateFS struct {
	fs    *memfs.MemFS
	mu    sync.Mutex
	locks map[string]bool
	// trackedDirs maps a directory's FileInfo identity (captured at OpenRoot) to
	// its current path across Rename calls, simulating an open directory fd.
	trackedDirs map[*memAnchorRoot]string
}

func newMemStateFS() *memStateFS {
	return &memStateFS{
		fs:          memfs.New(),
		locks:       map[string]bool{},
		trackedDirs: map[*memAnchorRoot]string{},
	}
}

func (m *memStateFS) Abs(p string) (string, error) {
	cleaned := filepath.ToSlash(p)
	if !strings.HasPrefix(cleaned, "/") {
		cleaned = "/" + cleaned
	}
	return path.Clean(cleaned), nil
}
func (m *memStateFS) MkdirAll(p string, perm fs.FileMode) error { return m.fs.MkdirAll(p, perm) }
func (m *memStateFS) Mkdir(name string, perm fs.FileMode) error { return m.fs.Mkdir(name, perm) }
func (m *memStateFS) Lstat(name string) (fs.FileInfo, error)    { return m.fs.Lstat(name) }
func (m *memStateFS) Open(name string) (File, error)            { return m.fs.Open(name) }
func (m *memStateFS) OpenFile(name string, flag int, perm fs.FileMode) (File, error) {
	return m.fs.OpenFile(name, flag, perm)
}
func (m *memStateFS) CreateTemp(dir, pattern string) (File, error) {
	return m.fs.CreateTemp(dir, pattern)
}
func (m *memStateFS) Rename(oldpath, newpath string) error {
	if err := m.fs.Rename(oldpath, newpath); err != nil {
		return err
	}
	oldClean := path.Clean(filepath.ToSlash(oldpath))
	newClean := path.Clean(filepath.ToSlash(newpath))
	m.mu.Lock()
	for anchor, cur := range m.trackedDirs {
		if cur == oldClean {
			m.trackedDirs[anchor] = newClean
		} else if strings.HasPrefix(cur, oldClean+"/") {
			m.trackedDirs[anchor] = newClean + strings.TrimPrefix(cur, oldClean)
		}
	}
	m.mu.Unlock()
	return nil
}
func (m *memStateFS) Remove(name string) error       { return m.fs.Remove(name) }
func (m *memStateFS) SyncDir(string) error           { return nil }
func (m *memStateFS) SameFile(a, b fs.FileInfo) bool { return m.fs.SameFile(a, b) }

func (m *memStateFS) Lock(ctx context.Context, lockPath string) (func() error, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.locks[lockPath] {
		return nil, fmt.Errorf("lock already held: %s", lockPath)
	}
	m.locks[lockPath] = true
	return func() error {
		m.mu.Lock()
		delete(m.locks, lockPath)
		m.mu.Unlock()
		return nil
	}, nil
}

type memAnchorRoot struct {
	m *memStateFS
}

func (r *memAnchorRoot) base() string {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	return r.m.trackedDirs[r]
}

func (r *memAnchorRoot) resolve(name string) string {
	if name == "." || name == "" {
		return r.base()
	}
	return path.Join(r.base(), filepath.ToSlash(name))
}

func (r *memAnchorRoot) Lstat(name string) (fs.FileInfo, error) { return r.m.fs.Lstat(r.resolve(name)) }
func (r *memAnchorRoot) Readlink(name string) (string, error) {
	return r.m.fs.Readlink(r.resolve(name))
}
func (r *memAnchorRoot) Open(name string) (File, error) { return r.m.fs.Open(r.resolve(name)) }
func (r *memAnchorRoot) OpenFile(name string, flag int, perm fs.FileMode) (File, error) {
	return r.m.fs.OpenFile(r.resolve(name), flag, perm)
}
func (r *memAnchorRoot) Close() error {
	r.m.mu.Lock()
	delete(r.m.trackedDirs, r)
	r.m.mu.Unlock()
	return nil
}

func (m *memStateFS) OpenRoot(name string) (AnchorRoot, error) {
	// Resolve symlinks on the root path just like os.OpenRoot, then anchor to that target.
	cur := path.Clean(filepath.ToSlash(name))
	if info, err := m.fs.Lstat(cur); err != nil {
		return nil, err
	} else if info.Mode()&fs.ModeSymlink != 0 {
		target, err := m.fs.Readlink(cur)
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(target, "/") {
			target = path.Clean(path.Join(path.Dir(cur), target))
		}
		cur = target
	}
	if info, err := m.fs.Stat(cur); err != nil {
		return nil, err
	} else if !info.IsDir() {
		return nil, fs.ErrInvalid
	}
	anchor := &memAnchorRoot{m: m}
	m.mu.Lock()
	m.trackedDirs[anchor] = cur
	m.mu.Unlock()
	return anchor, nil
}

var _ = It("TestSnapshotManifestRejectsCompleteRecordPrefix", Label("unit"), func() {
	mfs := newMemStateFS()
	root := "/mem/manifest"
	input := path.Join(root, "selected")
	Expect(mfs.fs.MkdirAll(input, 0700)).To(Succeed())

	for _, name := range []string{"first.html", "second.html"} {
		Expect(mfs.fs.WriteFile(path.Join(input, name), []byte(name), 0600)).To(Succeed())
	}
	store, e := NewWithFS(path.Join(root, "caller"), mfs)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	snapshot, e := store.Capture(context.Background(), input)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	manifest := path.Join(store.Root, "snapshots", snapshot.ID, "entries.jsonl")
	original, e := mfs.fs.ReadFile(manifest)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	boundary := bytes.IndexByte(original, '\n') + 1
	Expect(boundary <= 0 || boundary == len(original)).To(BeFalse(), func() string { return fmt.Sprint("fixture lacks two complete records") })

	Expect(mfs.fs.WriteFile(manifest, original[:boundary], 0600)).To(Succeed())

	e = store.Entries(snapshot, func(transfer.Entry) error { return nil })
	Expect(!errors.Is(e, importer.ErrInputChanged)).To(BeFalse(), func() string { return fmt.Sprint("valid JSON prefix was treated as complete selected input", e) })

	Expect(mfs.fs.WriteFile(manifest, original, 0600)).To(Succeed())

	count := 0
	e = store.Entries(snapshot, func(transfer.Entry) error { count++; return nil })
	Expect(e != nil || count != 2).To(BeFalse(), func() string { return fmt.Sprint("original snapshot did not recover", count, e) })
})

// Err is called at the existing traversal/read boundaries. The callback changes
// directory names in MemFS only; it does not change the capture implementation.
type traversalContext struct {
	context.Context
	boundary func()
}

func (c traversalContext) Err() error { c.boundary(); return nil }

var _ = It("TestSelectedDirectorySwapNeverCapturesOutsideBytes", Label("unit"), func() {
	mfs := newMemStateFS()
	root := "/mem/swap"
	selected, parked, outside := path.Join(root, "selected"), path.Join(root, "parked"), path.Join(root, "outside")
	for _, p := range []string{selected, outside} {
		Expect(mfs.fs.MkdirAll(p, 0700)).To(Succeed())
	}
	for _, name := range []string{"first.html", "second.html"} {
		Expect(mfs.fs.WriteFile(path.Join(selected, name), []byte("selected:"+name), 0600)).To(Succeed())
		Expect(mfs.fs.WriteFile(path.Join(outside, name), []byte("OUTSIDE:"+name), 0600)).To(Succeed())
	}
	store, e := NewWithFS(path.Join(root, "caller"), mfs)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	calls, swapped, restored := 0, false, false
	restore := func() {
		if swapped && !restored {
			Expect(mfs.Remove(selected)).To(Succeed())
			Expect(mfs.Rename(parked, selected)).To(Succeed())
			restored = true
		}
	}
	defer restore()
	ctx := traversalContext{Context: context.Background(), boundary: func() {
		calls++
		if calls == 3 {
			Expect(mfs.Rename(selected, parked)).To(Succeed())
			Expect(mfs.fs.Symlink(outside, selected)).To(Succeed())
			swapped = true
			return
		}
		if swapped && !restored {
			entries, e := mfs.fs.ReadDir(path.Join(store.Root, "snapshots"))
			Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

			for _, snapshot := range entries {
				objects, e := mfs.fs.ReadDir(path.Join(store.Root, "snapshots", snapshot.Name(), "objects"))
				Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

				for _, object := range objects {
					if !strings.HasPrefix(object.Name(), ".stage-") {
						restore()
						return
					}
				}
			}
		}
	}}
	snapshot, e := store.Capture(ctx, selected)
	Expect(!swapped).To(BeFalse(), func() string { return fmt.Sprint("directory-open/child-walk barrier was not reached") })

	if e != nil {
		return
	}
	Expect(!restored).To(BeFalse(), func() string { return fmt.Sprint("counterexample did not restore original directory identity") })

	e = store.Entries(snapshot, func(entry transfer.Entry) error {
		if entry.Kind != "file" {
			return nil
		}
		f, e := store.Open(snapshot, entry)
		if e != nil {
			return e
		}
		defer f.Close()
		b := make([]byte, 8)
		n, _ := f.Read(b)
		Expect(strings.HasPrefix(string(b[:n]), "OUTSIDE:")).To(BeFalse(), func() string { return fmt.Sprint("outside bytes were captured through replaced directory pathname") })
		return nil
	})
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
})

var _ = It("TestSelectedDirectoryOpeningSwapRejectsDifferentInitialIdentity", Label("unit"), func() {
	mfs := newMemStateFS()
	root := "/mem/openswap"
	selected := path.Join(root, "selected")
	outside := path.Join(root, "outside")
	parked := path.Join(root, "parked")
	for _, p := range []string{selected, outside} {
		Expect(mfs.fs.MkdirAll(p, 0700)).To(Succeed())
	}
	Expect(mfs.fs.WriteFile(path.Join(selected, "page.html"), []byte("selected"), 0600)).To(Succeed())
	Expect(mfs.fs.WriteFile(path.Join(outside, "page.html"), []byte("OUTSIDE"), 0600)).To(Succeed())

	store, e := NewWithFS(path.Join(root, "caller"), mfs)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	swapped := false
	ctx := traversalContext{Context: context.Background(), boundary: func() {
		if !swapped {
			Expect(mfs.Rename(selected, parked)).To(Succeed())
			Expect(mfs.fs.Symlink(outside, selected)).To(Succeed())
			swapped = true
		}
	}}
	defer func() {
		if swapped {
			_ = mfs.Remove(selected)
			_ = mfs.Rename(parked, selected)
		}
	}()
	snapshot, e := store.Capture(ctx, selected)
	Expect(!swapped).To(BeFalse(), func() string { return fmt.Sprint("initial-stat/open boundary was not reached") })

	if e != nil {
		return
	}
	e = store.Entries(snapshot, func(entry transfer.Entry) error {
		if entry.Kind != "file" {
			return nil
		}
		f, e := store.Open(snapshot, entry)
		if e != nil {
			return e
		}
		defer f.Close()
		b := make([]byte, 7)
		n, _ := f.Read(b)
		if string(b[:n]) == "OUTSIDE" {
			Fail(fmt.Sprint("opened outside directory replaced initially selected identity"))
		}
		return nil
	})
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
})

var _ = It("Copies pending command actions survive reload and finishing one never clears another", Label("unit"), func() {
	mfs := newMemStateFS()
	root := "/mem/pending/caller"
	store, e := NewWithFS(root, mfs)
	Expect(e).NotTo(HaveOccurred())
	identity := transfer.Identity{LibraryID: "library", PrincipalID: "owner"}
	backup := CommandIntent{Method: "POST", Target: "/local/v1/copy-requests", CopyAction: "backup.create"}
	export := backup
	export.CopyAction = "export.plan"
	a := "11111111-1111-4111-8111-111111111111"
	b := "22222222-2222-4222-8222-222222222222"
	c := "33333333-3333-4333-8333-333333333333"
	id, e := store.UseCommandPending(context.Background(), identity, backup, a)
	Expect(e).NotTo(HaveOccurred())
	Expect(id).To(Equal(a))
	id, e = store.UseCommandPending(context.Background(), identity, export, b)
	Expect(e).NotTo(HaveOccurred())
	Expect(id).To(Equal(b))
	reopened, e := NewWithFS(root, mfs)
	Expect(e).NotTo(HaveOccurred())
	Expect(reopened.FinishCommandPending(context.Background(), identity, backup, a)).To(Succeed())
	id, e = reopened.UseCommandPending(context.Background(), identity, export, c)
	Expect(e).NotTo(HaveOccurred())
	Expect(id).To(Equal(b))
	id, e = reopened.UseCommandPending(context.Background(), identity, backup, c)
	Expect(e).NotTo(HaveOccurred())
	Expect(id).To(Equal(c))
	wrong := backup
	wrong.Target = "/local/v1/arbitrary"
	_, e = reopened.UseCommandPending(context.Background(), identity, wrong, a)
	Expect(e).To(HaveOccurred())
})
