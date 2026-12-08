package source_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	adapter "haeryong.local/haeryong/internal/adapters/source"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/source"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

type memSourceFS struct {
	fs        *memfs.MemFS
	hardlinks map[string]string // alias path -> target path (shares SameFile identity)
	caseAlias map[string]string // alias dir prefix -> real dir prefix (simulates case-insensitive FS)
}

func newMemSourceFS() *memSourceFS {
	return &memSourceFS{
		fs:        memfs.New(),
		hardlinks: map[string]string{},
		caseAlias: map[string]string{},
	}
}

func (m *memSourceFS) rewrite(p string) string {
	cleaned := path.Clean(filepath.ToSlash(p))
	if target, ok := m.hardlinks[cleaned]; ok {
		return target
	}
	for alias, real := range m.caseAlias {
		if cleaned == alias {
			return real
		}
		if strings.HasPrefix(cleaned, alias+"/") {
			return real + strings.TrimPrefix(cleaned, alias)
		}
	}
	return cleaned
}

func (m *memSourceFS) resolveChain(raw string) (string, error) {
	cur := "/"
	parts := strings.Split(strings.TrimPrefix(m.rewrite(raw), "/"), "/")
	for i := 0; i < len(parts); i++ {
		part := parts[i]
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			cur = path.Dir(cur)
			continue
		}
		next := m.rewrite(path.Join(cur, part))
		info, err := m.fs.Lstat(next)
		if err != nil {
			return "", err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			target, err := m.fs.Readlink(next)
			if err != nil {
				return "", err
			}
			var combined string
			if strings.HasPrefix(target, "/") {
				combined = target
			} else {
				combined = path.Join(path.Dir(next), target)
			}
			rest := parts[i+1:]
			if len(rest) > 0 {
				combined = path.Join(combined, strings.Join(rest, "/"))
			}
			return m.resolveChain(combined)
		}
		cur = next
	}
	return cur, nil
}

func (m *memSourceFS) EvalSymlinks(p string) (string, error) {
	return m.resolveChain(p)
}

func (m *memSourceFS) Stat(name string) (fs.FileInfo, error) {
	return m.fs.Stat(m.rewrite(name))
}

func (m *memSourceFS) SameFile(a, b fs.FileInfo) bool {
	return m.fs.SameFile(a, b)
}

func (m *memSourceFS) Abs(p string) (string, error) {
	cleaned := filepath.ToSlash(p)
	if !strings.HasPrefix(cleaned, "/") {
		cleaned = "/" + cleaned
	}
	return path.Clean(cleaned), nil
}

type memSourceRoot struct {
	m    *memSourceFS
	root string
}

func (r memSourceRoot) OpenFile(name string, flag int, perm fs.FileMode) (adapter.File, error) {
	joined := path.Join(r.root, filepath.ToSlash(name))
	resolved, err := r.m.resolveChain(joined)
	if err != nil {
		// Check whether a dangling symlink escaped outside root, matching os.Root.
		cur := r.root
		for _, part := range strings.Split(filepath.ToSlash(name), "/") {
			if part == "" || part == "." {
				continue
			}
			next := r.m.rewrite(path.Join(cur, part))
			if info, lerr := r.m.fs.Lstat(next); lerr == nil && info.Mode()&fs.ModeSymlink != 0 {
				if target, rerr := r.m.fs.Readlink(next); rerr == nil {
					dest := target
					if !strings.HasPrefix(dest, "/") {
						dest = path.Clean(path.Join(path.Dir(next), target))
					}
					if dest != r.root && !strings.HasPrefix(dest, r.root+"/") {
						return nil, errors.New("path escapes from parent")
					}
				}
			}
			cur = next
		}
		return nil, err
	}
	if resolved != r.root && !strings.HasPrefix(resolved, r.root+"/") {
		return nil, errors.New("path escapes from parent")
	}
	return r.m.fs.OpenFile(resolved, flag, perm)
}

func (r memSourceRoot) Close() error { return nil }

func (m *memSourceFS) OpenRoot(name string) (adapter.Root, error) {
	resolved, err := m.resolveChain(name)
	if err != nil {
		return nil, err
	}
	info, err := m.fs.Stat(resolved)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fs.ErrInvalid
	}
	return memSourceRoot{m: m, root: resolved}, nil
}

var _ = It("SCAP01 actual opened files keep arbitrary binary bytes and reject outside symlinks and known live paths", Label("unit"), func() {
	mfs := newMemSourceFS()
	dir := "/mem/scap01"
	root := path.Join(dir, "selected")
	Expect(mfs.fs.MkdirAll(root, 0700)).To(Succeed())
	body := []byte{0, 255, 13, 10, 1}
	Expect(mfs.fs.WriteFile(path.Join(root, ".ordinary.unknown"), body, 0600)).To(Succeed())
	outside := path.Join(dir, "outside")
	Expect(mfs.fs.WriteFile(outside, body, 0600)).To(Succeed())
	Expect(mfs.fs.Symlink(outside, path.Join(root, "escape"))).To(Succeed())
	reader := adapter.Files{ExcludedPaths: []string{path.Join(root, "auth-store")}, FS: mfs}
	Expect(mfs.fs.WriteFile(path.Join(root, "auth-store"), body, 0600)).To(Succeed())

	stream, e := reader.Open(context.Background(), root, ".ordinary.unknown")
	Expect(e).NotTo(HaveOccurred())
	got, e := io.ReadAll(stream)
	Expect(e).NotTo(HaveOccurred())
	Expect(stream.Close()).To(Succeed())
	Expect(got).To(Equal(body))

	_, e = reader.Open(context.Background(), root, "escape")
	Expect(e).To(MatchError(app.ErrInvalidLocation))
	_, e = reader.Open(context.Background(), root, "auth-store")
	Expect(e).To(MatchError(app.ErrSourceDenied))

	mfs.hardlinks[path.Join(root, "hard-alias")] = path.Join(root, "auth-store")
	_, e = reader.Open(context.Background(), root, "hard-alias")
	Expect(e).To(MatchError(app.ErrSourceDenied))

	Expect(mfs.fs.Symlink(path.Join(dir, "missing-outside"), path.Join(root, "missing-escape"))).To(Succeed())
	_, e = reader.Open(context.Background(), root, "missing-escape")
	Expect(e).To(MatchError(app.ErrInvalidLocation), "out-of-root existence must not change refusal")

	Expect(mfs.fs.WriteFile(path.Join(root, "auth.json"), body, 0600)).To(Succeed())
	ordinary, e := reader.Open(context.Background(), root, "auth.json")
	Expect(e).NotTo(HaveOccurred())
	Expect(ordinary.Close()).To(Succeed(), "ordinary names are not secret heuristics")
})

var _ = It("SCAP25 protected directory identities fence Git preflight aliases and actual opened case aliases", Label("unit"), func() {
	mfs := newMemSourceFS()
	dir := "/mem/scap25"
	profile := path.Join(dir, "OwnedProfile")
	Expect(mfs.fs.MkdirAll(profile, 0700)).To(Succeed())
	Expect(mfs.fs.WriteFile(path.Join(profile, "profile.json"), []byte("synthetic-bootstrap-control"), 0600)).To(Succeed())
	Expect(mfs.fs.WriteFile(path.Join(dir, "ordinary"), []byte("ordinary source"), 0600)).To(Succeed())
	Expect(mfs.fs.Symlink(profile, path.Join(dir, "profile-alias"))).To(Succeed())
	// Simulate a case-insensitive filesystem alias sharing directory identity.
	mfs.caseAlias[path.Join(dir, "ownedprofile")] = profile

	reader := adapter.Files{ExcludedPaths: []string{profile}, FS: mfs}
	ordinary, e := reader.Open(context.Background(), dir, "ordinary")
	Expect(e).NotTo(HaveOccurred())
	Expect(ordinary.Close()).To(Succeed())
	Expect(reader.CheckLocation(context.Background(), dir, "profile-alias/profile.json")).To(MatchError(app.ErrSourceDenied))

	alias, e := mfs.Stat(path.Join(dir, "ownedprofile"))
	Expect(e).NotTo(HaveOccurred())
	original, e := mfs.Stat(profile)
	Expect(e).NotTo(HaveOccurred())
	Expect(mfs.SameFile(alias, original)).To(BeTrue())
	stream, e := reader.Open(context.Background(), dir, "ownedprofile/profile.json")
	if stream != nil {
		Expect(stream.Close()).To(Succeed())
	}
	Expect(e).To(MatchError(app.ErrSourceDenied))
	Expect(reader.CheckLocation(context.Background(), dir, "ownedprofile/not-present-yet")).To(MatchError(app.ErrSourceDenied))
})

var _ = It("SCAP26 actual managed factory excludes the native default client bearer store without filename heuristics", Label("unit"), func() {
	mfs := newMemSourceFS()
	dir := "/mem/scap26"
	GinkgoT().Setenv("HOME", dir)
	GinkgoT().Setenv("XDG_CONFIG_HOME", path.Join(dir, "config"))
	GinkgoT().Setenv("XDG_DATA_HOME", path.Join(dir, "data"))
	GinkgoT().Setenv("CODEX_HOME", path.Join(dir, "codex"))
	config, e := os.UserConfigDir()
	Expect(e).NotTo(HaveOccurred())
	clients := path.Join(filepath.ToSlash(config), "haeryong", "clients", "fixture")
	Expect(mfs.fs.MkdirAll(clients, 0700)).To(Succeed())
	secret := path.Join(clients, "credential.json")
	Expect(mfs.fs.WriteFile(secret, []byte("synthetic-native-owner-bearer"), 0600)).To(Succeed())
	Expect(mfs.fs.WriteFile(path.Join(dir, "credential.json"), []byte("ordinary source name"), 0600)).To(Succeed())
	profile := path.Join(dir, "profile")
	Expect(mfs.fs.MkdirAll(profile, 0700)).To(Succeed())
	Expect(mfs.fs.WriteFile(path.Join(profile, "profile.json"), []byte("synthetic-bootstrap-control"), 0600)).To(Succeed())
	mfs.hardlinks[path.Join(dir, "bootstrap-alias")] = path.Join(profile, "profile.json")
	mfs.hardlinks[path.Join(dir, "client-bearer-alias")] = secret

	profilesRoot, e := service.DefaultProfilesRoot()
	Expect(e).NotTo(HaveOccurred())
	profilesRootSlash := filepath.ToSlash(profilesRoot)
	profileRelative, e := filepath.Rel(dir, profilesRootSlash)
	Expect(e).NotTo(HaveOccurred())
	Expect(filepath.IsLocal(profileRelative)).To(BeTrue(), "default profile root must remain inside this fixture before any profile write")
	second := path.Join(profilesRootSlash, "second", "profile.json")
	Expect(mfs.fs.MkdirAll(path.Dir(second), 0700)).To(Succeed())
	Expect(mfs.fs.WriteFile(second, []byte("synthetic-second-profile-control"), 0600)).To(Succeed())
	Expect(mfs.fs.Symlink(profilesRootSlash, path.Join(dir, "profiles-alias"))).To(Succeed())

	reader := adapter.ManagedFiles(profile, profilesRootSlash, secret)
	reader.FS = mfs
	for _, p := range []string{second, path.Join(dir, "profiles-alias", "second", "profile.json")} {
		relative, e := filepath.Rel(dir, p)
		Expect(e).NotTo(HaveOccurred())
		Expect(reader.CheckLocation(context.Background(), dir, relative)).To(MatchError(app.ErrSourceDenied))
		stream, e := reader.Open(context.Background(), dir, relative)
		Expect(stream).To(BeNil())
		Expect(e).To(MatchError(app.ErrSourceDenied))
	}
	ordinaryProfiles := path.Join(dir, "ordinary-profiles", "second", "profile.json")
	Expect(mfs.fs.MkdirAll(path.Dir(ordinaryProfiles), 0700)).To(Succeed())
	Expect(mfs.fs.WriteFile(ordinaryProfiles, []byte("ordinary source name"), 0600)).To(Succeed())
	relativeOrdinary, e := filepath.Rel(dir, ordinaryProfiles)
	Expect(e).NotTo(HaveOccurred())
	ordinaryControl, e := reader.Open(context.Background(), dir, relativeOrdinary)
	Expect(e).NotTo(HaveOccurred())
	Expect(ordinaryControl.Close()).To(Succeed())
	ordinary, e := reader.Open(context.Background(), dir, "credential.json")
	Expect(e).NotTo(HaveOccurred())
	Expect(ordinary.Close()).To(Succeed())
	relative, e := filepath.Rel(dir, secret)
	Expect(e).NotTo(HaveOccurred())
	stream, e := reader.Open(context.Background(), dir, relative)
	if stream != nil {
		Expect(stream.Close()).To(Succeed())
	}
	Expect(e).To(MatchError(app.ErrSourceDenied))
	Expect(reader.CheckLocation(context.Background(), dir, relative)).To(MatchError(app.ErrSourceDenied))
	for _, alias := range []string{"bootstrap-alias", "client-bearer-alias"} {
		stream, e := reader.Open(context.Background(), dir, alias)
		if stream != nil {
			Expect(stream.Close()).To(Succeed())
		}
		Expect(e).To(MatchError(app.ErrSourceDenied))
		Expect(reader.CheckLocation(context.Background(), dir, alias)).To(MatchError(app.ErrSourceDenied))
	}
})
