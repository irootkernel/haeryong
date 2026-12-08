package importer_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

// memAuthoringFS adapts memfs.MemFS to importer.AuthoringFS purely in memory.
type memAuthoringFS struct {
	*memfs.MemFS
}

func newMemAuthoringFS() *memAuthoringFS {
	return &memAuthoringFS{MemFS: memfs.New()}
}

func (m *memAuthoringFS) EvalSymlinks(raw string) (string, error) {
	cleaned := path.Clean(filepath.ToSlash(raw))
	if cleaned == "" || cleaned == "." {
		return "", os.ErrNotExist
	}
	if !strings.HasPrefix(cleaned, "/") {
		return "", os.ErrNotExist
	}
	parts := strings.Split(strings.TrimPrefix(cleaned, "/"), "/")
	cur := "/"
	hops := 0
	for i := 0; i < len(parts); i++ {
		seg := parts[i]
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			cur = path.Dir(cur)
			continue
		}
		next := path.Join(cur, seg)
		info, err := m.Lstat(next)
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			hops++
			if hops > 40 {
				return "", errors.New("too many symlinks")
			}
			target, err := m.Readlink(next)
			if err != nil {
				return "", err
			}
			target = filepath.ToSlash(target)
			rest := parts[i+1:]
			var combined string
			if strings.HasPrefix(target, "/") {
				combined = target
			} else {
				combined = path.Join(cur, target)
			}
			combined = path.Clean(combined)
			parts = append(strings.Split(strings.TrimPrefix(combined, "/"), "/"), rest...)
			cur = "/"
			i = -1
			continue
		}
		cur = next
	}
	if _, err := m.Stat(cur); err != nil {
		return "", err
	}
	return cur, nil
}

func (m *memAuthoringFS) OpenRoot(name string) (importer.AuthoringRoot, error) {
	resolved, err := m.EvalSymlinks(name)
	if err != nil {
		return nil, err
	}
	info, err := m.Stat(resolved)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("not a directory")
	}
	return &memAuthoringRoot{fs: m.MemFS, dir: resolved}, nil
}

func (m *memAuthoringFS) SyncDir(p string) error {
	_, err := m.Stat(p)
	return err
}

type memAuthoringRoot struct {
	fs  *memfs.MemFS
	dir string
}

func (r *memAuthoringRoot) confine(name string) (string, error) {
	slash := filepath.ToSlash(name)
	if slash == "" || slash == "." {
		return r.dir, nil
	}
	if strings.HasPrefix(slash, "/") {
		return "", os.ErrPermission
	}
	cleaned := path.Clean(slash)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", os.ErrPermission
	}
	// Check intermediate components for symlink escapes outside r.dir.
	parts := strings.Split(cleaned, "/")
	cur := r.dir
	for i, seg := range parts {
		cur = path.Join(cur, seg)
		if i < len(parts)-1 {
			info, err := r.fs.Lstat(cur)
			if err == nil && info.Mode()&os.ModeSymlink != 0 {
				return "", os.ErrPermission
			}
		}
	}
	return cur, nil
}

func (r *memAuthoringRoot) FS() fs.FS { return memRootFS{r: r} }

func (r *memAuthoringRoot) Lstat(name string) (fs.FileInfo, error) {
	p, err := r.confine(name)
	if err != nil {
		return nil, err
	}
	return r.fs.Lstat(p)
}

func (r *memAuthoringRoot) Readlink(name string) (string, error) {
	p, err := r.confine(name)
	if err != nil {
		return "", err
	}
	return r.fs.Readlink(p)
}

func (r *memAuthoringRoot) Open(name string) (importer.AuthoringFile, error) {
	p, err := r.confine(name)
	if err != nil {
		return nil, err
	}
	return r.fs.Open(p)
}

func (r *memAuthoringRoot) OpenFile(name string, flag int, perm fs.FileMode) (importer.AuthoringFile, error) {
	p, err := r.confine(name)
	if err != nil {
		return nil, err
	}
	return r.fs.OpenFile(p, flag, perm)
}

func (r *memAuthoringRoot) MkdirAll(p string, perm fs.FileMode) error {
	full, err := r.confine(p)
	if err != nil {
		return err
	}
	return r.fs.MkdirAll(full, perm)
}

func (r *memAuthoringRoot) Symlink(oldname, newname string) error {
	full, err := r.confine(newname)
	if err != nil {
		return err
	}
	return r.fs.Symlink(oldname, full)
}

func (r *memAuthoringRoot) Close() error { return nil }

type memRootFS struct {
	r *memAuthoringRoot
}

func (m memRootFS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	p, err := m.r.confine(name)
	if err != nil {
		return nil, err
	}
	return m.r.fs.Open(p)
}

func (m memRootFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrInvalid}
	}
	p, err := m.r.confine(name)
	if err != nil {
		return nil, err
	}
	return m.r.fs.ReadDir(p)
}

func (m memRootFS) Stat(name string) (fs.FileInfo, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrInvalid}
	}
	p, err := m.r.confine(name)
	if err != nil {
		return nil, err
	}
	return m.r.fs.Lstat(p)
}

type pureAuthoringFixture struct {
	*pureImportFixture
	fsys     *memAuthoringFS
	profile  service.Profile
	a        *importer.Authoring
	checkout string
	view     importer.AuthoringView
}

func newPureAuthoringFixture(t GinkgoTInterface) *pureAuthoringFixture {
	t.Helper()
	base := newPureImportFixture(t)
	fsys := newMemAuthoringFS()
	dataDir := "/mem/profile-" + key(t) + "/library"
	checkout := "/mem/checkout-" + key(t)
	Expect(fsys.MkdirAll(path.Join(dataDir, "storage"), 0o700)).To(Succeed())
	Expect(fsys.WriteFile(path.Join(dataDir, "profile.json"), []byte(`{"profile":"test"}`), 0o600)).To(Succeed())
	Expect(fsys.MkdirAll(checkout, 0o700)).To(Succeed())
	h, err := base.store.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	prof := service.Profile{
		ProfileID:    h.Library.ProfileID,
		LibraryID:    h.Library.ID,
		DataDir:      dataDir,
		StorageState: "ready",
	}
	a := &importer.Authoring{Core: base.core, Profile: prof, Instance: key(t), FS: fsys}
	out := &pureAuthoringFixture{pureImportFixture: base, fsys: fsys, profile: prof, a: a, checkout: checkout}
	r, err := a.Request(ctx, base.token, key(t), checkout, importer.AuthoringRequest{Action: "open", ProjectID: base.project})
	Expect(err).NotTo(HaveOccurred())
	Expect(json.Unmarshal(r.Body, &out.view)).To(Succeed())
	return out
}

func (f *pureAuthoringFixture) write(rel, body string) {
	dest := path.Join(f.view.AbsolutePath, filepath.ToSlash(rel))
	Expect(f.fsys.MkdirAll(path.Dir(dest), 0o700)).To(Succeed())
	Expect(f.fsys.WriteFile(dest, []byte(body), 0o600)).To(Succeed())
}

func (f *pureAuthoringFixture) digest(root string) string {
	d, err := importer.AuthoringDigestFS(ctx, f.fsys, root)
	Expect(err).NotTo(HaveOccurred())
	return d
}

func (f *pureAuthoringFixture) submit(operation string) (domain.Response, error) {
	d := f.digest(f.view.AbsolutePath)
	return f.a.Request(ctx, f.token, operation, f.checkout, importer.AuthoringRequest{
		Action: "submit", Precondition: &f.view.Precondition, SubmittedDigest: d, Title: "local plan",
	})
}

func (f *pureAuthoringFixture) saved(r domain.Response) domain.DraftView {
	var out struct {
		Work  importer.AuthoringView `json:"work"`
		Draft domain.DraftView       `json:"draft"`
	}
	Expect(json.Unmarshal(r.Body, &out)).To(Succeed())
	p := f.view.AbsolutePath
	f.view = out.Work
	f.view.AbsolutePath = p
	return out.Draft
}

func (f *pureAuthoringFixture) binding(id string) domain.AuthoringWork {
	var w domain.AuthoringWork
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var err error; w, err = tx.AuthoringWork(id); return err })).To(Succeed())
	return w
}

func (f *pureAuthoringFixture) release(v importer.AuthoringView) importer.AuthoringView {
	r, err := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{
		Action: "release", WorkID: v.WorkID, Precondition: &v.Precondition,
	})
	Expect(err).NotTo(HaveOccurred())
	p := v.AbsolutePath
	Expect(json.Unmarshal(r.Body, &v)).To(Succeed())
	v.AbsolutePath = p
	return v
}

func (f *pureAuthoringFixture) openSecond() importer.AuthoringView {
	r, err := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "open", ProjectID: f.project})
	Expect(err).NotTo(HaveOccurred())
	var v importer.AuthoringView
	Expect(json.Unmarshal(r.Body, &v)).To(Succeed())
	return v
}

func (f *pureAuthoringFixture) fileBytes(set string) map[string]string {
	files := map[string]string{}
	after := ""
	for {
		entries, err := f.store.Entries(ctx, set, after, 64)
		Expect(err).NotTo(HaveOccurred())
		for _, entry := range entries {
			after = entry.Path
			if entry.Kind != "file" {
				continue
			}
			var object domain.Object
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var err error; object, err = tx.Object(entry.Hash); return err })).To(Succeed())
			Expect(f.store.Read(ctx, object, domain.Pin{Kind: "authoring_test", OwnerID: set}, func(reader io.ReadSeeker) error {
				b, err := io.ReadAll(reader)
				files[entry.Path] = string(b)
				return err
			})).To(Succeed())
		}
		if len(entries) < 64 {
			return files
		}
	}
}

func (f *pureAuthoringFixture) initialPrior(t GinkgoTInterface) (string, string) {
	target, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": nil})
	r, err := f.core.Create(ctx, f.token, key(t), importer.CreateRequest{Purpose: "result", InputMode: "directory", Target: target})
	Expect(err).NotTo(HaveOccurred())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	var cp domain.Checkpoint
	for _, entry := range []struct{ p, body string }{
		{"prior.html", "<html>complete original</html>"},
		{"assets", ""},
		{"assets/app.js", "globalThis.prior=true"},
		{"assets/style.css", "body{color:blue}"},
	} {
		chunk := importer.Chunk{Path: entry.p, Kind: "directory", Final: true}
		if entry.body != "" {
			hash := sha256.Sum256([]byte(entry.body))
			size := int64(len(entry.body))
			chunk.Kind, chunk.Hash, chunk.Length = "file", hex.EncodeToString(hash[:]), &size
		}
		ack, err := f.core.Put(ctx, f.token, created.ID, chunk, strings.NewReader(entry.body))
		Expect(err).NotTo(HaveOccurred())
		cp = ack.Checkpoint
	}
	cp.Generation++
	cp.Complete = true
	r, err = f.core.Complete(ctx, f.token, created.ID, key(t), cp)
	Expect(err).NotTo(HaveOccurred())
	Expect(f.core.Process(ctx, decoded(t, r)["job_id"])).To(Succeed())
	return f.imported(t, created.ID, key(t))
}

func (f *pureAuthoringFixture) externalVersion(t GinkgoTInterface, document, base, content string) string {
	upload := f.sealed(t, &document, content)
	response, err := f.core.Import(ctx, f.token, key(t), importer.ImportRequest{
		UploadID: upload, DocumentPresent: true, DocumentID: &document, BasePresent: true, BaseVersionID: &base,
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(f.core.Process(ctx, decoded(t, response)["job_id"])).To(Succeed())
	current, err := f.store.Document(ctx, document)
	Expect(err).NotTo(HaveOccurred())
	Expect(current.LatestVersionID).NotTo(Equal(base))
	return current.LatestVersionID
}

type unitAuthoringPutHook struct {
	importer.Bytes
	once   sync.Once
	change func()
}

func (b *unitAuthoringPutHook) Put(ctx context.Context, r io.Reader, commit func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	b.once.Do(b.change)
	return b.Bytes.Put(ctx, r, commit)
}

type unitAuthoringReadHook struct {
	importer.Bytes
	once   sync.Once
	change func()
}

func (b *unitAuthoringReadHook) Read(ctx context.Context, o domain.Object, p domain.Pin, fn func(io.ReadSeeker) error) error {
	b.once.Do(b.change)
	return b.Bytes.Read(ctx, o, p, fn)
}

type unitAuthoringInstallFaultStore struct {
	app.Store
	fsys       *memAuthoringFS
	work, mode string
	failure    error
	moved      bool
}

func (s *unitAuthoringInstallFaultStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		if err := fn(tx); err != nil {
			return err
		}
		w, err := tx.AuthoringWork(s.work)
		if err != nil {
			return err
		}
		if s.mode == "commit" && w.Installing == "" && w.Displaced != "" {
			return s.failure
		}
		return nil
	})
	if err != nil {
		return err
	}
	if s.mode == "missing-prepared" && !s.moved {
		var w domain.AuthoringWork
		if err := s.Store.Write(ctx, func(tx app.WriteTx) error { var err error; w, err = tx.AuthoringWork(s.work); return err }); err != nil {
			return err
		}
		if w.Installing != "" {
			s.moved = true
			return s.fsys.Rename(w.Installing, w.Installing+".retained")
		}
	}
	return nil
}
