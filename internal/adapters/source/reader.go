// Package source opens only selected ordinary files beneath configured roots.
// It does not enumerate arbitrary host paths, edit source, or confine other tools.
package source

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	app "haeryong.local/haeryong/internal/application/source"
	"haeryong.local/haeryong/internal/domain"
)

// File is the minimal opened-file handle required by FS.
type File interface {
	io.ReadCloser
	Stat() (fs.FileInfo, error)
}

// Root is a confined root directory opened by FS.
type Root interface {
	OpenFile(name string, flag int, perm fs.FileMode) (File, error)
	Close() error
}

// FS abstracts filesystem lookups and confined opens for Files. When nil, Files
// uses real OS operations.
type FS interface {
	EvalSymlinks(path string) (string, error)
	OpenRoot(name string) (Root, error)
	Stat(name string) (fs.FileInfo, error)
	SameFile(fi1, fi2 fs.FileInfo) bool
	Abs(path string) (string, error)
}

type osRoot struct{ root *os.Root }

func (r osRoot) OpenFile(name string, flag int, perm fs.FileMode) (File, error) {
	return r.root.OpenFile(name, flag, perm)
}
func (r osRoot) Close() error { return r.root.Close() }

type osFS struct{}

func (osFS) EvalSymlinks(path string) (string, error) { return filepath.EvalSymlinks(path) }
func (osFS) OpenRoot(name string) (Root, error) {
	r, err := os.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	return osRoot{root: r}, nil
}
func (osFS) Stat(name string) (fs.FileInfo, error) { return os.Stat(name) }
func (osFS) SameFile(fi1, fi2 fs.FileInfo) bool    { return os.SameFile(fi1, fi2) }
func (osFS) Abs(path string) (string, error)       { return filepath.Abs(path) }

// Files receives concrete host-owned exclusions (profile and authentication
// paths), not filename heuristics. Ordinary hidden/binary/large files are valid.
type Files struct {
	ExcludedPaths []string
	FS            FS
}

func (f Files) fsys() FS {
	if f.FS != nil {
		return f.FS
	}
	return osFS{}
}

type ownedRead struct {
	File
	root Root
	ctx  context.Context
}

func (r *ownedRead) Read(p []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.File.Read(p)
}
func (r *ownedRead) Close() error { return errors.Join(r.File.Close(), r.root.Close()) }
func within(root, path string) bool {
	relative, e := filepath.Rel(root, path)
	return e == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) && !filepath.IsAbs(relative)
}

func (f Files) Open(ctx context.Context, root, path string) (io.ReadCloser, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if path == "" || filepath.IsAbs(path) || filepath.Clean(path) != path || path == "." || strings.ContainsRune(path, 0) || strings.HasPrefix(path, "../") {
		return nil, app.ErrInvalidLocation
	}
	fsys := f.fsys()
	canonical, e := fsys.EvalSymlinks(root)
	if e != nil {
		return nil, e
	}
	if e = f.CheckLocation(ctx, canonical, path); e != nil {
		return nil, e
	}
	r, e := fsys.OpenRoot(canonical)
	if e != nil {
		return nil, e
	}
	file, e := r.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if e != nil {
		r.Close()
		if strings.Contains(e.Error(), "path escapes") {
			return nil, app.ErrInvalidLocation
		}
		return nil, e
	}
	fail := func(e error) (io.ReadCloser, error) { file.Close(); r.Close(); return nil, e }
	info, e := file.Stat()
	if e != nil {
		return fail(e)
	}
	if !info.Mode().IsRegular() {
		return fail(app.ErrInvalidLocation)
	}
	resolved, e := fsys.EvalSymlinks(filepath.Join(canonical, path))
	if e != nil {
		return fail(e)
	}
	if !within(canonical, resolved) {
		return fail(app.ErrInvalidLocation)
	}
	expected, e := fsys.Stat(resolved)
	if e != nil || !fsys.SameFile(info, expected) {
		return fail(app.ErrSourceChanged)
	}
	if e = f.checkExcluded(resolved, info); e != nil {
		return fail(e)
	}
	return &ownedRead{file, r, ctx}, nil
}

// ManagedFiles wires the actual service profile and default client store
// exclusions explicitly. Provider credential locations are added via
// ManagedFilesWithProviders. No global configuration or credential content is read.
func ManagedFiles(profileDir string, extraOwnedPaths ...string) Files {
	return ManagedFilesWithProviders(profileDir, nil, nil, nil, nil, extraOwnedPaths...)
}

// ManagedFilesWith builds ManagedFiles using optional envLookup, userHomeDir,
// and userConfigDir functions, falling back to OS defaults when nil.
func ManagedFilesWith(profileDir string, envLookup func(string) (string, bool), userHomeDir func() (string, error), userConfigDir func() (string, error), extraOwnedPaths ...string) Files {
	return ManagedFilesWithProviders(profileDir, nil, envLookup, userHomeDir, userConfigDir, extraOwnedPaths...)
}

// ManagedFilesWithProviders extends profile and client exclusions with the
// concrete configuration and credential locations declared by every registered
// provider without reading their contents.
func ManagedFilesWithProviders(profileDir string, providers *domain.ProviderRegistry, envLookup func(string) (string, bool), userHomeDir func() (string, error), userConfigDir func() (string, error), extraOwnedPaths ...string) Files {
	if envLookup == nil {
		envLookup = os.LookupEnv
	}
	if userHomeDir == nil {
		userHomeDir = os.UserHomeDir
	}
	if userConfigDir == nil {
		userConfigDir = os.UserConfigDir
	}
	excluded := []string{profileDir, filepath.Join(profileDir, "profile.json")}
	excluded = append(excluded, extraOwnedPaths...)
	excluded = append(excluded, providers.CredentialPaths(envLookup, userHomeDir, userConfigDir)...)
	if config, e := userConfigDir(); e == nil {
		excluded = append(excluded, filepath.Join(config, "haeryong", "clients"))
	}
	return Files{ExcludedPaths: excluded}
}

// CheckLocation excludes concrete live host paths before a Git object read as
// well as before opening a working-copy file. It is not a secret-name filter.
func (f Files) CheckLocation(ctx context.Context, root, path string) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	if path == "" || filepath.IsAbs(path) || filepath.Clean(path) != path || path == "." || strings.ContainsRune(path, 0) || strings.HasPrefix(path, "../") {
		return app.ErrInvalidLocation
	}
	return f.checkExcluded(filepath.Join(root, path), nil)
}

// Directory identity, rather than caller spelling, fences case/firmlink and
// symlink aliases. Walking existing ancestors also protects a missing Git path
// beneath a known live store. Stat never reads the excluded file contents.
func (f Files) checkExcluded(candidate string, opened fs.FileInfo) error {
	fsys := f.fsys()
	for _, excluded := range f.ExcludedPaths {
		protected, e := fsys.Abs(excluded)
		if e != nil {
			return e
		}
		if real, err := fsys.EvalSymlinks(protected); err == nil {
			protected = real
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if within(protected, candidate) {
			return app.ErrSourceDenied
		}
		identity, e := fsys.Stat(protected)
		if errors.Is(e, fs.ErrNotExist) {
			continue
		}
		if e != nil {
			return e
		}
		if opened != nil && fsys.SameFile(opened, identity) {
			return app.ErrSourceDenied
		}
		for ancestor := candidate; ; ancestor = filepath.Dir(ancestor) {
			actual, e := fsys.Stat(ancestor)
			if e != nil && !errors.Is(e, fs.ErrNotExist) {
				return e
			}
			if e == nil && fsys.SameFile(actual, identity) {
				return app.ErrSourceDenied
			}
			if parent := filepath.Dir(ancestor); parent == ancestor {
				break
			}
		}
	}
	return nil
}
