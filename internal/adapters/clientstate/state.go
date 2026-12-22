// Package clientstate owns protected caller journals and immutable input copies.
// Only files created in this caller profile are renamed or removed.
package clientstate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/transfer"
	"haeryong.local/haeryong/internal/domain"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// File is the minimal file/directory handle required by FS.
type File interface {
	io.ReadWriteSeeker
	io.Closer
	Name() string
	Stat() (fs.FileInfo, error)
	Sync() error
	ReadDir(n int) ([]fs.DirEntry, error)
}

// AnchorRoot abstracts a confined directory tree opened by FS.OpenRoot.
type AnchorRoot interface {
	Lstat(name string) (fs.FileInfo, error)
	Readlink(name string) (string, error)
	Open(name string) (File, error)
	OpenFile(name string, flag int, perm fs.FileMode) (File, error)
	Close() error
}

// FS abstracts filesystem and lock operations for Store. When nil, Store uses
// real OS operations.
type FS interface {
	Abs(path string) (string, error)
	MkdirAll(path string, perm fs.FileMode) error
	Mkdir(name string, perm fs.FileMode) error
	Lstat(name string) (fs.FileInfo, error)
	Open(name string) (File, error)
	OpenFile(name string, flag int, perm fs.FileMode) (File, error)
	CreateTemp(dir, pattern string) (File, error)
	Rename(oldpath, newpath string) error
	Remove(name string) error
	SyncDir(path string) error
	SameFile(fi1, fi2 fs.FileInfo) bool
	OpenRoot(name string) (AnchorRoot, error)
	Lock(ctx context.Context, path string) (func() error, error)
}

type osAnchorRoot struct{ root *os.Root }

func (r osAnchorRoot) Lstat(name string) (fs.FileInfo, error) { return r.root.Lstat(name) }
func (r osAnchorRoot) Readlink(name string) (string, error)   { return r.root.Readlink(name) }
func (r osAnchorRoot) Open(name string) (File, error)         { return r.root.Open(name) }
func (r osAnchorRoot) OpenFile(name string, flag int, perm fs.FileMode) (File, error) {
	return r.root.OpenFile(name, flag, perm)
}
func (r osAnchorRoot) Close() error { return r.root.Close() }

type osFS struct{}

func (osFS) Abs(path string) (string, error)              { return filepath.Abs(path) }
func (osFS) MkdirAll(path string, perm fs.FileMode) error { return os.MkdirAll(path, perm) }
func (osFS) Mkdir(name string, perm fs.FileMode) error    { return os.Mkdir(name, perm) }
func (osFS) Lstat(name string) (fs.FileInfo, error)       { return os.Lstat(name) }
func (osFS) Open(name string) (File, error)               { return os.Open(name) }
func (osFS) OpenFile(name string, flag int, perm fs.FileMode) (File, error) {
	return os.OpenFile(name, flag, perm)
}
func (osFS) CreateTemp(dir, pattern string) (File, error) { return os.CreateTemp(dir, pattern) }
func (osFS) Rename(oldpath, newpath string) error         { return os.Rename(oldpath, newpath) }
func (osFS) Remove(name string) error                     { return os.Remove(name) }
func (osFS) SyncDir(path string) error                    { return syncDir(path) }
func (osFS) SameFile(a, b fs.FileInfo) bool               { return os.SameFile(a, b) }
func (osFS) OpenRoot(name string) (AnchorRoot, error) {
	r, err := os.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	return osAnchorRoot{root: r}, nil
}
func lockWithRetry(ctx context.Context, tryLock func() (func() error, bool, error), interval time.Duration, after func(time.Duration) <-chan time.Time) (func() error, error) {
	if interval <= 0 {
		interval = 50 * time.Millisecond
	}
	if after == nil {
		after = time.After
	}
	for {
		unlock, contended, err := tryLock()
		if err != nil {
			return nil, err
		}
		if !contended {
			return unlock, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-after(interval):
		}
	}
}

func (osFS) Lock(ctx context.Context, path string) (func() error, error) {
	if info, e := os.Lstat(path); e == nil && !info.Mode().IsRegular() {
		return nil, fmt.Errorf("unsafe lock file")
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return nil, e
	}
	unlock, e := lockWithRetry(ctx, func() (func() error, bool, error) {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return f.Close, false, nil
		}
		if err == syscall.EWOULDBLOCK || err == syscall.EAGAIN {
			return nil, true, nil
		}
		return nil, false, err
	}, 0, nil)
	if e != nil {
		f.Close()
		return nil, e
	}
	return unlock, nil
}

type Store struct {
	Root string
	fs   FS
}

func (s *Store) fsys() FS {
	if s.fs != nil {
		return s.fs
	}
	return osFS{}
}

func New(root string) (*Store, error) {
	return openState(root, true, nil)
}

// NewWithFS constructs a Store backed by fsys (defaulting to real OS when nil).
func NewWithFS(root string, fsys FS) (*Store, error) {
	return openState(root, true, fsys)
}

// OpenReadOnly checks existing state paths without creating caller state.
func OpenReadOnly(root string) (*Store, error) {
	return openState(root, false, nil)
}

// OpenReadOnlyWithFS checks existing state paths using fsys without creating state.
func OpenReadOnlyWithFS(root string, fsys FS) (*Store, error) {
	return openState(root, false, fsys)
}

func openState(root string, create bool, fsys FS) (*Store, error) {
	if fsys == nil {
		fsys = osFS{}
	}
	root, e := fsys.Abs(root)
	if e != nil {
		return nil, e
	}
	if create {
		if e = fsys.MkdirAll(root, 0700); e != nil {
			return nil, e
		}
	}
	info, e := fsys.Lstat(root)
	if !create && errors.Is(e, os.ErrNotExist) {
		return &Store{Root: root, fs: fsys}, nil
	}
	if e != nil {
		return nil, e
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("caller profile must be a protected directory")
	}
	for _, name := range []string{"journals", "locks", "snapshots", "pending"} {
		path := filepath.Join(root, name)
		if create {
			if e = fsys.Mkdir(path, 0700); e != nil && !errors.Is(e, os.ErrExist) {
				return nil, e
			}
		}
		info, e = fsys.Lstat(path)
		if !create && errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
			return nil, fmt.Errorf("unsafe caller state directory")
		}
	}
	return &Store{Root: root, fs: fsys}, nil
}
func validID(id string) bool { return len(id) == 36 && !strings.ContainsAny(id, "/\\.") }
func (s *Store) Lock(ctx context.Context, id string) (func() error, error) {
	if !validID(id) {
		return nil, fmt.Errorf("invalid operation ID")
	}
	path := filepath.Join(s.Root, "locks", id)
	return s.fsys().Lock(ctx, path)
}
func syncDir(path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	return errors.Join(f.Sync(), f.Close())
}
func (s *Store) write(name string, value any) error {
	fsys := s.fsys()
	parent := filepath.Dir(filepath.Join(s.Root, name))
	f, e := fsys.CreateTemp(parent, ".pending-")
	if e != nil {
		return e
	}
	path := f.Name()
	defer fsys.Remove(path)
	if e = json.NewEncoder(f).Encode(value); e != nil {
		f.Close()
		return e
	}
	if e = errors.Join(f.Sync(), f.Close()); e != nil {
		return e
	}
	target := filepath.Join(s.Root, name)
	if info, e := fsys.Lstat(target); e == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("unsafe state file")
	}
	if e = fsys.Rename(path, target); e != nil {
		return e
	}
	return fsys.SyncDir(parent)
}
func (s *Store) read(name string, value any) error {
	fsys := s.fsys()
	path := filepath.Join(s.Root, name)
	f, e := fsys.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if errors.Is(e, os.ErrNotExist) {
		return domain.ErrNotFound
	}
	if e != nil {
		return e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("unsafe state file")
	}
	return json.NewDecoder(f).Decode(value)
}
func (s *Store) Load(id string) (transfer.Journal, error) {
	var j transfer.Journal
	if !validID(id) {
		return j, fmt.Errorf("invalid operation ID")
	}
	e := s.read(filepath.Join("journals", id+".json"), &j)
	if e == nil && j.OperationID != id {
		return j, fmt.Errorf("journal identity mismatch")
	}
	return j, e
}
func (s *Store) Save(j transfer.Journal) error {
	if !validID(j.OperationID) {
		return fmt.Errorf("invalid operation ID")
	}
	return s.write(filepath.Join("journals", j.OperationID+".json"), j)
}
func (s *Store) Association() (transfer.Selection, error) {
	var selected transfer.Selection
	e := s.read("association.json", &selected)
	return selected, e
}
func (s *Store) Remember(selected transfer.Selection) error {
	return s.write("association.json", selected)
}
func (s *Store) Capture(ctx context.Context, input string) (transfer.Snapshot, error) {
	var out transfer.Snapshot
	fsys := s.fsys()
	id, e := service.NewID()
	if e != nil {
		return out, e
	}
	root := filepath.Join(s.Root, "snapshots", id)
	if e = fsys.Mkdir(root, 0700); e != nil {
		return out, e
	}
	if e = fsys.Mkdir(filepath.Join(root, "objects"), 0700); e != nil {
		return out, e
	}
	manifest, e := fsys.OpenFile(filepath.Join(root, "entries.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return out, e
	}
	defer manifest.Close()
	digest := sha256.New()
	writer := io.MultiWriter(manifest, digest)
	encoder := json.NewEncoder(writer)
	encoder.SetEscapeHTML(false)
	full, e := fsys.Abs(input)
	if e != nil {
		return out, e
	}
	info, e := fsys.Lstat(full)
	if e != nil {
		return out, e
	}
	out = transfer.Snapshot{ID: id, Mode: "file", SelectionName: filepath.Base(full)}
	if !utf8.ValidString(out.SelectionName) {
		return out, importer.ErrInputChanged
	}
	if info.IsDir() {
		out.Mode = "directory"
	} else if strings.EqualFold(filepath.Ext(full), ".zip") {
		out.Mode = "archive"
	}
	// Anchor traversal to the selected directory handle. A pathname swap cannot
	// redirect child opens outside the selected tree.
	anchorPath, selectedPath := full, "."
	if !info.IsDir() {
		anchorPath, selectedPath = filepath.Dir(full), filepath.Base(full)
	}
	if e := ctx.Err(); e != nil {
		return out, e
	}
	anchor, e := fsys.OpenRoot(anchorPath)
	if e != nil {
		return out, e
	}
	defer anchor.Close()
	opened, e := anchor.Lstat(selectedPath)
	if e != nil || !fsys.SameFile(info, opened) || info.Mode().Type() != opened.Mode().Type() {
		return out, importer.ErrInputChanged
	}
	var walk func(string, string) error
	walk = func(path, relative string) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		before, e := anchor.Lstat(path)
		if e != nil {
			return e
		}
		entry := transfer.Entry{Path: relative}
		if relative != "" {
			if e = importer.ValidatePath(relative); e != nil {
				return e
			}
		}
		switch {
		case before.Mode()&os.ModeSymlink != 0:
			entry.Kind = "symlink"
			entry.Link, e = anchor.Readlink(path)
			if e != nil {
				return e
			}
			if !utf8.ValidString(entry.Link) {
				return importer.ErrInputChanged
			}
			if relative == "" {
				return fmt.Errorf("select a symlink through its containing directory")
			}
			return encoder.Encode(entry)
		case before.IsDir():
			if relative != "" {
				entry.Kind = "directory"
				if e = encoder.Encode(entry); e != nil {
					return e
				}
			}
			dir, e := anchor.Open(path)
			if e != nil {
				return e
			}
			defer dir.Close()
			actual, e := dir.Stat()
			if e != nil || !fsys.SameFile(before, actual) {
				return importer.ErrInputChanged
			}
			for {
				children, e := dir.ReadDir(64)
				for _, child := range children {
					rel := child.Name()
					if relative != "" {
						rel = relative + "/" + rel
					}
					if e = walk(filepath.Join(path, child.Name()), rel); e != nil {
						return e
					}
				}
				if e == io.EOF {
					break
				}
				if e != nil {
					return e
				}
			}
		case before.Mode().IsRegular():
			entry.Kind = "file"
			if out.Mode != "directory" {
				entry.Path = "_input"
			}
			source, e := anchor.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
			if e != nil {
				return e
			}
			actual, e := source.Stat()
			if e != nil || !fsys.SameFile(before, actual) {
				source.Close()
				return importer.ErrInputChanged
			}
			stage, e := fsys.CreateTemp(filepath.Join(root, "objects"), ".stage-")
			if e != nil {
				source.Close()
				return e
			}
			hash := sha256.New()
			n, e := io.CopyBuffer(io.MultiWriter(stage, hash), &contextReader{ctx, source}, make([]byte, 64*1024))
			after, statError := source.Stat()
			closeError := source.Close()
			if e = errors.Join(e, statError, closeError); e != nil {
				stage.Close()
				return e
			}
			if !fsys.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) || n != before.Size() {
				stage.Close()
				return importer.ErrInputChanged
			}
			if e = errors.Join(stage.Sync(), stage.Close()); e != nil {
				return e
			}
			entry.Hash = hex.EncodeToString(hash.Sum(nil))
			entry.Size = n
			destination := filepath.Join(root, "objects", entry.Hash)
			if e = fsys.Rename(stage.Name(), destination); e != nil {
				return e
			}
			if e = encoder.Encode(entry); e != nil {
				return e
			}
		default:
			return fmt.Errorf("unsupported filesystem entry: %s", relative)
		}
		after, e := anchor.Lstat(path)
		if e != nil {
			return e
		}
		if !fsys.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
			return importer.ErrInputChanged
		}
		return nil
	}
	if e = walk(selectedPath, ""); e != nil {
		return out, e
	}
	if e = errors.Join(manifest.Sync(), manifest.Close()); e != nil {
		return out, e
	}
	if e = fsys.SyncDir(filepath.Join(root, "objects")); e != nil {
		return out, e
	}
	if e = fsys.SyncDir(root); e != nil {
		return out, e
	}
	if e = fsys.SyncDir(filepath.Dir(root)); e != nil {
		return out, e
	}
	out.Identity = hex.EncodeToString(digest.Sum(nil))
	return out, nil
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r *contextReader) Read(p []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.r.Read(p)
}
func (s *Store) Entries(snapshot transfer.Snapshot, consume func(transfer.Entry) error) error {
	if !validID(snapshot.ID) {
		return fmt.Errorf("invalid snapshot identity")
	}
	f, e := s.fsys().OpenFile(filepath.Join(s.Root, "snapshots", snapshot.ID, "entries.jsonl"), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return e
	}
	defer f.Close()
	hash := sha256.New()
	decoder := json.NewDecoder(io.TeeReader(f, hash))
	for {
		var entry transfer.Entry
		e = decoder.Decode(&entry)
		if e == io.EOF {
			if hex.EncodeToString(hash.Sum(nil)) != snapshot.Identity {
				return importer.ErrInputChanged
			}
			return nil
		}
		if e != nil {
			return e
		}
		if e = consume(entry); e != nil {
			return e
		}
	}
}
func (s *Store) Open(snapshot transfer.Snapshot, entry transfer.Entry) (io.ReadSeekCloser, error) {
	if !validID(snapshot.ID) || len(entry.Hash) != 64 || strings.ContainsAny(entry.Hash, "/\\.") {
		return nil, fmt.Errorf("invalid snapshot object")
	}
	f, e := s.fsys().OpenFile(filepath.Join(s.Root, "snapshots", snapshot.ID, "objects", entry.Hash), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return nil, e
	}
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Size() != entry.Size {
		f.Close()
		return nil, importer.ErrInputChanged
	}
	return f, nil
}

func (s *Store) pendingKey(identity transfer.Identity, input transfer.Input) (string, error) {
	path := ""
	var e error
	if input.Path != "" {
		path, e = filepath.Abs(input.Path)
		if e != nil {
			return "", e
		}
	}
	metadata := ""
	if input.Metadata != "" {
		metadata, e = filepath.Abs(input.Metadata)
		if e != nil {
			return "", e
		}
	}
	input.OperationID = ""
	input.Path = path
	input.Metadata = metadata
	b, e := json.Marshal([]any{identity.LibraryID, identity.PrincipalID, input})
	if e != nil {
		return "", e
	}
	hash := sha256.Sum256(b)
	return hex.EncodeToString(hash[:]), nil
}
func pendingLockID(key string) string {
	return key[:8] + "-" + key[8:12] + "-" + key[12:16] + "-" + key[16:20] + "-" + key[20:32]
}
func (s *Store) UsePending(ctx context.Context, identity transfer.Identity, input transfer.Input, candidate string) (string, error) {
	key, e := s.pendingKey(identity, input)
	if e != nil {
		return "", e
	}
	release, e := s.Lock(ctx, pendingLockID(key))
	if e != nil {
		return "", e
	}
	defer release()
	var value struct {
		ID string `json:"operation_id"`
	}
	e = s.read(filepath.Join("pending", key+".json"), &value)
	if e == nil {
		if !validID(value.ID) {
			return "", fmt.Errorf("invalid pending identity")
		}
		return value.ID, nil
	}
	if !errors.Is(e, domain.ErrNotFound) {
		return "", e
	}
	value.ID = candidate
	if e = s.write(filepath.Join("pending", key+".json"), value); e != nil {
		return "", e
	}
	return candidate, nil
}
func (s *Store) FinishPending(ctx context.Context, identity transfer.Identity, input transfer.Input, id string) error {
	if input.OperationID != "" {
		return nil
	}
	key, e := s.pendingKey(identity, input)
	if e != nil {
		return e
	}
	release, e := s.Lock(ctx, pendingLockID(key))
	if e != nil {
		return e
	}
	defer release()
	var value struct {
		ID string `json:"operation_id"`
	}
	if e = s.read(filepath.Join("pending", key+".json"), &value); errors.Is(e, domain.ErrNotFound) {
		return nil
	}
	if e != nil {
		return e
	}
	if value.ID != id {
		return transfer.ErrIntent
	}
	if e = s.fsys().Remove(filepath.Join(s.Root, "pending", key+".json")); e != nil {
		return e
	}
	return s.fsys().SyncDir(filepath.Join(s.Root, "pending"))
}

type Pairing struct {
	Endpoint string                `json:"endpoint"`
	Profile  string                `json:"profile"`
	Value    domain.PairingCreated `json:"pairing"`
}

func (s *Store) Pairing() (Pairing, error) {
	var p Pairing
	e := s.read("pairing.json", &p)
	return p, e
}
func (s *Store) SavePairing(p Pairing) error { return s.write("pairing.json", p) }
func (s *Store) ClearPairing() error {
	e := s.fsys().Remove(filepath.Join(s.Root, "pairing.json"))
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	return s.fsys().SyncDir(s.Root)
}
