package service

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// File represents an opened profile record or temporary file.
type File interface {
	io.Reader
	io.Writer
	io.Closer
	Name() string
	Stat() (fs.FileInfo, error)
	Sync() error
}

// FS abstracts host filesystem, symlink, permission, mount, and advisory lock
// operations for the local profile and single-writer lifecycle. When nil on a
// Selection, osFS is used with identical host OS semantics.
type FS interface {
	Abs(path string) (string, error)
	EvalSymlinks(path string) (string, error)
	Lstat(path string) (fs.FileInfo, error)
	Mkdir(path string, perm fs.FileMode) error
	MkdirAll(path string, perm fs.FileMode) error
	ReadDir(path string) ([]fs.DirEntry, error)
	Remove(path string) error
	Rename(oldpath, newpath string) error
	CreateTemp(dir, pattern string) (File, error)
	OpenPrivateFile(path string, flags int) (File, error)
	CheckPrivateDir(path string) error
	SyncDir(path string) error
	TryLock(f File) (func(), error)
	RequireMount(path string) error
}

func fsOrDefault(fsys FS) FS {
	if fsys != nil {
		return fsys
	}
	return osFS{}
}

type lockHandle struct {
	file   File
	unlock func()
	once   sync.Once
}

func (h *lockHandle) Close() error {
	var err error
	h.once.Do(func() {
		if h.unlock != nil {
			h.unlock()
		}
		if h.file != nil {
			err = h.file.Close()
		}
	})
	return err
}

type osFS struct{}

func (osFS) Abs(path string) (string, error)                { return filepath.Abs(path) }
func (osFS) EvalSymlinks(path string) (string, error)       { return filepath.EvalSymlinks(path) }
func (osFS) Lstat(path string) (fs.FileInfo, error)         { return os.Lstat(path) }
func (osFS) Mkdir(path string, perm fs.FileMode) error      { return os.Mkdir(path, perm) }
func (osFS) MkdirAll(path string, perm fs.FileMode) error   { return os.MkdirAll(path, perm) }
func (osFS) ReadDir(path string) ([]fs.DirEntry, error)     { return os.ReadDir(path) }
func (osFS) Remove(path string) error                       { return os.Remove(path) }
func (osFS) Rename(oldpath, newpath string) error           { return os.Rename(oldpath, newpath) }
func (osFS) CreateTemp(dir, pattern string) (File, error)   { return os.CreateTemp(dir, pattern) }
func (osFS) OpenPrivateFile(p string, fl int) (File, error) { return privateFile(p, fl) }
func (osFS) CheckPrivateDir(path string) error              { return privateDir(path) }
func (osFS) SyncDir(path string) error                      { return syncDir(path) }
func (osFS) RequireMount(path string) error                 { return requireMount(path) }

func (osFS) TryLock(f File) (func(), error) {
	osf, ok := f.(*os.File)
	if !ok {
		return nil, fmt.Errorf("unexpected lock file handle %T", f)
	}
	if err := syscall.Flock(int(osf.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrLocked
		}
		return nil, err
	}
	return nil, nil
}
