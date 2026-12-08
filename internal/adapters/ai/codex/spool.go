package codex

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"haeryong.local/haeryong/internal/adapters/content/staging"
)

// ScratchFile is the minimal file handle required by ScratchFS.
type ScratchFile interface {
	io.ReadWriteSeeker
	io.ReaderAt
	io.Closer
	Name() string
	Stat() (fs.FileInfo, error)
	Sync() error
}

// ScratchFS abstracts filesystem operations for Driver scratch, spool, skill,
// and output-directory handling. When nil, Driver uses real OS calls.
type ScratchFS interface {
	CreateTemp(dir, pattern string) (ScratchFile, error)
	Open(name string) (ScratchFile, error)
	OpenFile(name string, flag int, perm fs.FileMode) (ScratchFile, error)
	Lstat(name string) (fs.FileInfo, error)
	EvalSymlinks(path string) (string, error)
	Mkdir(name string, perm fs.FileMode) error
	MkdirAll(path string, perm fs.FileMode) error
	ReadDir(name string) ([]fs.DirEntry, error)
	Remove(name string) error
	SameFile(fi1, fi2 fs.FileInfo) bool
	DirectoryFS() staging.DirectoryFS
}

type osScratchFS struct{}

func (osScratchFS) CreateTemp(dir, pattern string) (ScratchFile, error) {
	return os.CreateTemp(dir, pattern)
}
func (osScratchFS) Open(name string) (ScratchFile, error) { return os.Open(name) }
func (osScratchFS) OpenFile(name string, flag int, perm fs.FileMode) (ScratchFile, error) {
	return os.OpenFile(name, flag, perm)
}
func (osScratchFS) Lstat(name string) (fs.FileInfo, error)       { return os.Lstat(name) }
func (osScratchFS) EvalSymlinks(path string) (string, error)     { return filepath.EvalSymlinks(path) }
func (osScratchFS) Mkdir(name string, perm fs.FileMode) error    { return os.Mkdir(name, perm) }
func (osScratchFS) MkdirAll(path string, perm fs.FileMode) error { return os.MkdirAll(path, perm) }
func (osScratchFS) ReadDir(name string) ([]fs.DirEntry, error)   { return os.ReadDir(name) }
func (osScratchFS) Remove(name string) error                     { return os.Remove(name) }
func (osScratchFS) SameFile(a, b fs.FileInfo) bool               { return os.SameFile(a, b) }
func (osScratchFS) DirectoryFS() staging.DirectoryFS             { return nil }

func (d *Driver) fsys() ScratchFS {
	if d.FS != nil {
		return d.FS
	}
	return osScratchFS{}
}

// RecoverSpool runs only after production profile writer ownership is acquired.
// It removes this adapter's abandoned payload spools, never native account data.
func (d *Driver) RecoverSpool() error {
	fsys := d.fsys()
	if e := fsys.MkdirAll(d.Scratch, 0700); e != nil {
		return e
	}
	entries, e := fsys.ReadDir(d.Scratch)
	if e != nil {
		return e
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "provider-input-") || strings.HasPrefix(entry.Name(), "provider-output-") {
			if e = fsys.Remove(filepath.Join(d.Scratch, entry.Name())); e != nil {
				return e
			}
		}
	}
	return nil
}
