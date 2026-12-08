package importer

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// AuthoringFile is the minimal file handle required by AuthoringFS.
type AuthoringFile interface {
	io.ReadWriteSeeker
	io.Closer
	Sync() error
}

// AuthoringRoot abstracts a confined directory tree opened by AuthoringFS.
type AuthoringRoot interface {
	FS() fs.FS
	Lstat(name string) (fs.FileInfo, error)
	Readlink(name string) (string, error)
	Open(name string) (AuthoringFile, error)
	OpenFile(name string, flag int, perm fs.FileMode) (AuthoringFile, error)
	MkdirAll(path string, perm fs.FileMode) error
	Symlink(oldname, newname string) error
	Close() error
}

// AuthoringFS abstracts the filesystem operations used by Authoring so tests
// can run in memory without OS disk I/O. Leaving Authoring.FS nil preserves
// the production os implementation.
type AuthoringFS interface {
	Stat(name string) (fs.FileInfo, error)
	Lstat(name string) (fs.FileInfo, error)
	SameFile(fi1, fi2 fs.FileInfo) bool
	EvalSymlinks(path string) (string, error)
	Mkdir(name string, perm fs.FileMode) error
	MkdirAll(path string, perm fs.FileMode) error
	Rename(oldpath, newpath string) error
	OpenRoot(name string) (AuthoringRoot, error)
	SyncDir(path string) error
}

type osAuthoringRoot struct {
	root *os.Root
}

func (r osAuthoringRoot) FS() fs.FS                              { return r.root.FS() }
func (r osAuthoringRoot) Lstat(name string) (fs.FileInfo, error) { return r.root.Lstat(name) }
func (r osAuthoringRoot) Readlink(name string) (string, error)   { return r.root.Readlink(name) }
func (r osAuthoringRoot) Open(name string) (AuthoringFile, error) {
	f, err := r.root.Open(name)
	if err != nil {
		return nil, err
	}
	return f, nil
}
func (r osAuthoringRoot) OpenFile(name string, flag int, perm fs.FileMode) (AuthoringFile, error) {
	f, err := r.root.OpenFile(name, flag, perm)
	if err != nil {
		return nil, err
	}
	return f, nil
}
func (r osAuthoringRoot) MkdirAll(path string, perm fs.FileMode) error {
	return r.root.MkdirAll(path, perm)
}
func (r osAuthoringRoot) Symlink(oldname, newname string) error {
	return r.root.Symlink(oldname, newname)
}
func (r osAuthoringRoot) Close() error { return r.root.Close() }

type osAuthoringFS struct{}

func (osAuthoringFS) Stat(name string) (fs.FileInfo, error)     { return os.Stat(name) }
func (osAuthoringFS) Lstat(name string) (fs.FileInfo, error)    { return os.Lstat(name) }
func (osAuthoringFS) SameFile(fi1, fi2 fs.FileInfo) bool        { return os.SameFile(fi1, fi2) }
func (osAuthoringFS) EvalSymlinks(path string) (string, error)  { return filepath.EvalSymlinks(path) }
func (osAuthoringFS) Mkdir(name string, perm fs.FileMode) error { return os.Mkdir(name, perm) }
func (osAuthoringFS) MkdirAll(path string, perm fs.FileMode) error {
	return os.MkdirAll(path, perm)
}
func (osAuthoringFS) Rename(oldpath, newpath string) error { return os.Rename(oldpath, newpath) }
func (osAuthoringFS) OpenRoot(name string) (AuthoringRoot, error) {
	root, err := os.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	return osAuthoringRoot{root: root}, nil
}
func (osAuthoringFS) SyncDir(path string) error {
	dir, e := os.Open(path)
	if e != nil {
		return e
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func (a *Authoring) fsys() AuthoringFS {
	if a != nil && a.FS != nil {
		return a.FS
	}
	return osAuthoringFS{}
}
