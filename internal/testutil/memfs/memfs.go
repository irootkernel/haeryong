// Package memfs provides an offline, race-safe in-memory filesystem double
// with injectable fault hooks for unit and integration tests.
package memfs

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Op identifies a filesystem operation for FaultFunc injection.
type Op string

const (
	OpReadFile   Op = "read_file"
	OpWriteFile  Op = "write_file"
	OpOpen       Op = "open"
	OpOpenFile   Op = "open_file"
	OpCreate     Op = "create"
	OpCreateTemp Op = "create_temp"
	OpMkdir      Op = "mkdir"
	OpMkdirAll   Op = "mkdir_all"
	OpStat       Op = "stat"
	OpLstat      Op = "lstat"
	OpReadDir    Op = "read_dir"
	OpRemove     Op = "remove"
	OpRemoveAll  Op = "remove_all"
	OpRename     Op = "rename"
	OpChmod      Op = "chmod"
	OpSymlink    Op = "symlink"
	OpReadlink   Op = "readlink"
	OpRead       Op = "read"
	OpWrite      Op = "write"
	OpSync       Op = "sync"
)

// FaultFunc injects deterministic errors (e.g. syscall.EXDEV, os.ErrPermission,
// syscall.ENOSPC, syscall.EIO) for matching operations and paths.
type FaultFunc func(op Op, targetPath string) error

// File is the common file/directory handle contract returned by FS.
type File interface {
	io.Reader
	io.Writer
	io.ReaderAt
	io.Seeker
	io.Closer
	Name() string
	Stat() (fs.FileInfo, error)
	Sync() error
	Truncate(size int64) error
	ReadDir(n int) ([]fs.DirEntry, error)
}

// FS is the clean filesystem interface implemented by MemFS.
type FS interface {
	ReadFile(name string) ([]byte, error)
	WriteFile(name string, data []byte, perm fs.FileMode) error
	CreateTemp(dir, pattern string) (File, error)
	Rename(oldpath, newpath string) error
	Mkdir(name string, perm fs.FileMode) error
	MkdirAll(targetPath string, perm fs.FileMode) error
	Stat(name string) (fs.FileInfo, error)
	Lstat(name string) (fs.FileInfo, error)
	ReadDir(name string) ([]fs.DirEntry, error)
	Remove(name string) error
	RemoveAll(targetPath string) error
	Chmod(name string, mode fs.FileMode) error
	Symlink(oldname, newname string) error
	Readlink(name string) (string, error)
	Open(name string) (File, error)
	Create(name string) (File, error)
	OpenFile(name string, flag int, perm fs.FileMode) (File, error)
	SameFile(fi1, fi2 fs.FileInfo) bool
}

type node struct {
	id      uint64
	mode    fs.FileMode
	data    []byte
	target  string // symlink target
	modTime time.Time
}

// MemFS is a race-safe in-memory implementation of FS with zero disk I/O.
type MemFS struct {
	mu      sync.RWMutex
	nodes   map[string]*node
	nextID  uint64
	tempSeq uint64
	now     func() time.Time
	lastTS  time.Time
	fault   FaultFunc
}

// New creates an empty in-memory filesystem rooted at "/".
func New() *MemFS {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := &MemFS{
		nodes:  make(map[string]*node),
		nextID: 1,
		lastTS: base,
	}
	m.nodes["/"] = &node{
		id:      m.allocIDLocked(),
		mode:    fs.ModeDir | 0755,
		modTime: base,
	}
	return m
}

// SetFault registers (or clears with nil) an operation fault hook.
func (m *MemFS) SetFault(fn FaultFunc) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fault = fn
}

// SetNow overrides the timestamp generator used for node ModTime updates.
func (m *MemFS) SetNow(fn func() time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now = fn
}

func (m *MemFS) allocIDLocked() uint64 {
	id := m.nextID
	m.nextID++
	return id
}

func (m *MemFS) nextModTimeLocked() time.Time {
	var t time.Time
	if m.now != nil {
		t = m.now().UTC()
	} else {
		t = m.lastTS.Add(time.Millisecond)
	}
	if !t.After(m.lastTS) {
		t = m.lastTS.Add(time.Nanosecond)
	}
	m.lastTS = t
	return t
}

func (m *MemFS) checkFaultLocked(op Op, p string) error {
	if m.fault != nil {
		return m.fault(op, p)
	}
	return nil
}

func (m *MemFS) touchParentLocked(childPath string) {
	if childPath == "/" {
		return
	}
	parent := path.Dir(childPath)
	if pNode, ok := m.nodes[parent]; ok && pNode.mode.IsDir() {
		pNode.modTime = m.nextModTimeLocked()
	}
}

func cleanPath(p string) string {
	if p == "" {
		return "/"
	}
	// Normalize Windows-style separators if any appear in tests.
	p = strings.ReplaceAll(p, "\\", "/")
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return path.Clean(p)
}

const maxSymlinkHops = 40

func (m *MemFS) resolvePathLocked(raw string, followLast bool) (string, error) {
	p := cleanPath(raw)
	if p == "/" {
		return "/", nil
	}
	hops := 0
	parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
	cur := "/"
	for i := 0; i < len(parts); i++ {
		part := parts[i]
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			cur = path.Dir(cur)
			continue
		}
		curNode, ok := m.nodes[cur]
		if !ok {
			return "", &fs.PathError{Op: "stat", Path: raw, Err: fs.ErrNotExist}
		}
		if !curNode.mode.IsDir() {
			return "", &fs.PathError{Op: "stat", Path: raw, Err: syscall.ENOTDIR}
		}
		next := path.Join(cur, part)
		n, exists := m.nodes[next]
		isLast := i == len(parts)-1
		if !exists {
			if isLast {
				return next, nil
			}
			return "", &fs.PathError{Op: "stat", Path: raw, Err: fs.ErrNotExist}
		}
		if n.mode&fs.ModeSymlink != 0 && (!isLast || followLast) {
			hops++
			if hops > maxSymlinkHops {
				return "", &fs.PathError{Op: "stat", Path: raw, Err: syscall.ELOOP}
			}
			target := n.target
			var resolved string
			if strings.HasPrefix(target, "/") {
				resolved = cleanPath(target)
			} else {
				resolved = cleanPath(path.Join(cur, target))
			}
			remaining := parts[i+1:]
			if resolved == "/" {
				cur = "/"
				parts = remaining
				i = -1
			} else {
				combined := strings.Split(strings.TrimPrefix(resolved, "/"), "/")
				combined = append(combined, remaining...)
				cur = "/"
				parts = combined
				i = -1
			}
			continue
		}
		cur = next
	}
	return cur, nil
}

func (m *MemFS) infoForLocked(p string, n *node) fs.FileInfo {
	name := path.Base(p)
	if p == "/" {
		name = "/"
	}
	size := int64(len(n.data))
	if n.mode&fs.ModeSymlink != 0 {
		size = int64(len(n.target))
	}
	return &memFileInfo{
		id:      n.id,
		name:    name,
		size:    size,
		mode:    n.mode,
		modTime: n.modTime,
	}
}

// ReadBytes returns a defensive copy of the file contents at targetPath.
func (m *MemFS) ReadBytes(targetPath string) ([]byte, error) {
	return m.ReadFile(targetPath)
}

// WriteBytes creates any missing parent directories (mode 0700) and writes data
// to targetPath with perm.
func (m *MemFS) WriteBytes(targetPath string, data []byte, perm fs.FileMode) error {
	p := cleanPath(targetPath)
	parent := path.Dir(p)
	if parent != "/" {
		if err := m.MkdirAll(parent, 0700); err != nil {
			return err
		}
	}
	return m.WriteFile(p, data, perm)
}

// Files returns a sorted list of all regular file and symlink paths stored in MemFS.
func (m *MemFS) Files() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]string, 0, len(m.nodes))
	for p, n := range m.nodes {
		if !n.mode.IsDir() {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

func (m *MemFS) ReadFile(name string) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if err := m.checkFaultLocked(OpReadFile, name); err != nil {
		return nil, err
	}
	p, err := m.resolvePathLocked(name, true)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: unwrapPathErr(err)}
	}
	n, ok := m.nodes[p]
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	if n.mode.IsDir() {
		return nil, &fs.PathError{Op: "read", Path: name, Err: syscall.EISDIR}
	}
	cp := make([]byte, len(n.data))
	copy(cp, n.data)
	return cp, nil
}

func (m *MemFS) WriteFile(name string, data []byte, perm fs.FileMode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkFaultLocked(OpWriteFile, name); err != nil {
		return err
	}
	p, err := m.resolvePathLocked(name, true)
	if err != nil {
		return &fs.PathError{Op: "open", Path: name, Err: unwrapPathErr(err)}
	}
	if existing, ok := m.nodes[p]; ok {
		if existing.mode.IsDir() {
			return &fs.PathError{Op: "open", Path: name, Err: syscall.EISDIR}
		}
		cp := make([]byte, len(data))
		copy(cp, data)
		existing.data = cp
		existing.modTime = m.nextModTimeLocked()
		return nil
	}
	parent := path.Dir(p)
	pNode, ok := m.nodes[parent]
	if !ok {
		return &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	if !pNode.mode.IsDir() {
		return &fs.PathError{Op: "open", Path: name, Err: syscall.ENOTDIR}
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	m.nodes[p] = &node{
		id:      m.allocIDLocked(),
		mode:    perm.Perm(),
		data:    cp,
		modTime: m.nextModTimeLocked(),
	}
	m.touchParentLocked(p)
	return nil
}

func (m *MemFS) Mkdir(name string, perm fs.FileMode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkFaultLocked(OpMkdir, name); err != nil {
		return err
	}
	p, err := m.resolvePathLocked(name, false)
	if err != nil {
		return &fs.PathError{Op: "mkdir", Path: name, Err: unwrapPathErr(err)}
	}
	if _, exists := m.nodes[p]; exists {
		return &fs.PathError{Op: "mkdir", Path: name, Err: fs.ErrExist}
	}
	parent := path.Dir(p)
	pNode, ok := m.nodes[parent]
	if !ok {
		return &fs.PathError{Op: "mkdir", Path: name, Err: fs.ErrNotExist}
	}
	if !pNode.mode.IsDir() {
		return &fs.PathError{Op: "mkdir", Path: name, Err: syscall.ENOTDIR}
	}
	m.nodes[p] = &node{
		id:      m.allocIDLocked(),
		mode:    fs.ModeDir | perm.Perm(),
		modTime: m.nextModTimeLocked(),
	}
	m.touchParentLocked(p)
	return nil
}

func (m *MemFS) MkdirAll(targetPath string, perm fs.FileMode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkFaultLocked(OpMkdirAll, targetPath); err != nil {
		return err
	}
	p := cleanPath(targetPath)
	if p == "/" {
		return nil
	}
	parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
	cur := "/"
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		next := path.Join(cur, part)
		if existing, ok := m.nodes[next]; ok {
			if existing.mode&fs.ModeSymlink != 0 {
				resolved, err := m.resolvePathLocked(next, true)
				if err != nil {
					return &fs.PathError{Op: "mkdir", Path: targetPath, Err: unwrapPathErr(err)}
				}
				targetNode, ok := m.nodes[resolved]
				if !ok || !targetNode.mode.IsDir() {
					return &fs.PathError{Op: "mkdir", Path: targetPath, Err: syscall.ENOTDIR}
				}
				cur = resolved
				continue
			}
			if !existing.mode.IsDir() {
				return &fs.PathError{Op: "mkdir", Path: targetPath, Err: syscall.ENOTDIR}
			}
			cur = next
			continue
		}
		m.nodes[next] = &node{
			id:      m.allocIDLocked(),
			mode:    fs.ModeDir | perm.Perm(),
			modTime: m.nextModTimeLocked(),
		}
		m.touchParentLocked(next)
		cur = next
	}
	return nil
}

func (m *MemFS) Stat(name string) (fs.FileInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if err := m.checkFaultLocked(OpStat, name); err != nil {
		return nil, err
	}
	p, err := m.resolvePathLocked(name, true)
	if err != nil {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: unwrapPathErr(err)}
	}
	n, ok := m.nodes[p]
	if !ok {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
	}
	return m.infoForLocked(p, n), nil
}

func (m *MemFS) Lstat(name string) (fs.FileInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if err := m.checkFaultLocked(OpLstat, name); err != nil {
		return nil, err
	}
	p, err := m.resolvePathLocked(name, false)
	if err != nil {
		return nil, &fs.PathError{Op: "lstat", Path: name, Err: unwrapPathErr(err)}
	}
	n, ok := m.nodes[p]
	if !ok {
		return nil, &fs.PathError{Op: "lstat", Path: name, Err: fs.ErrNotExist}
	}
	return m.infoForLocked(p, n), nil
}

func (m *MemFS) readDirLocked(dirPath string) ([]fs.DirEntry, error) {
	n, ok := m.nodes[dirPath]
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: dirPath, Err: fs.ErrNotExist}
	}
	if !n.mode.IsDir() {
		return nil, &fs.PathError{Op: "readdirent", Path: dirPath, Err: syscall.ENOTDIR}
	}
	prefix := dirPath
	if prefix != "/" {
		prefix += "/"
	}
	var entries []fs.DirEntry
	for p, child := range m.nodes {
		if p == dirPath || !strings.HasPrefix(p, prefix) {
			continue
		}
		rest := strings.TrimPrefix(p, prefix)
		if strings.Contains(rest, "/") {
			continue
		}
		entries = append(entries, &memDirEntry{info: m.infoForLocked(p, child)})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	return entries, nil
}

func (m *MemFS) ReadDir(name string) ([]fs.DirEntry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if err := m.checkFaultLocked(OpReadDir, name); err != nil {
		return nil, err
	}
	p, err := m.resolvePathLocked(name, true)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: unwrapPathErr(err)}
	}
	return m.readDirLocked(p)
}

func (m *MemFS) Remove(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkFaultLocked(OpRemove, name); err != nil {
		return err
	}
	p, err := m.resolvePathLocked(name, false)
	if err != nil {
		return &fs.PathError{Op: "remove", Path: name, Err: unwrapPathErr(err)}
	}
	if p == "/" {
		return &fs.PathError{Op: "remove", Path: name, Err: syscall.EBUSY}
	}
	n, ok := m.nodes[p]
	if !ok {
		return &fs.PathError{Op: "remove", Path: name, Err: fs.ErrNotExist}
	}
	if n.mode.IsDir() {
		prefix := p + "/"
		for child := range m.nodes {
			if strings.HasPrefix(child, prefix) {
				return &fs.PathError{Op: "remove", Path: name, Err: syscall.ENOTEMPTY}
			}
		}
	}
	delete(m.nodes, p)
	m.touchParentLocked(p)
	return nil
}

func (m *MemFS) RemoveAll(targetPath string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkFaultLocked(OpRemoveAll, targetPath); err != nil {
		return err
	}
	p, err := m.resolvePathLocked(targetPath, false)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return &fs.PathError{Op: "remove", Path: targetPath, Err: unwrapPathErr(err)}
	}
	if p == "/" {
		removed := false
		for k := range m.nodes {
			if k != "/" {
				delete(m.nodes, k)
				removed = true
			}
		}
		if removed {
			m.nodes["/"].modTime = m.nextModTimeLocked()
		}
		return nil
	}
	if _, ok := m.nodes[p]; !ok {
		return nil
	}
	prefix := p + "/"
	for k := range m.nodes {
		if k == p || strings.HasPrefix(k, prefix) {
			delete(m.nodes, k)
		}
	}
	m.touchParentLocked(p)
	return nil
}

func (m *MemFS) Chmod(name string, mode fs.FileMode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkFaultLocked(OpChmod, name); err != nil {
		return err
	}
	p, err := m.resolvePathLocked(name, true)
	if err != nil {
		return &fs.PathError{Op: "chmod", Path: name, Err: unwrapPathErr(err)}
	}
	n, ok := m.nodes[p]
	if !ok {
		return &fs.PathError{Op: "chmod", Path: name, Err: fs.ErrNotExist}
	}
	n.mode = (n.mode & fs.ModeType) | mode.Perm()
	return nil
}

func (m *MemFS) Symlink(oldname, newname string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkFaultLocked(OpSymlink, newname); err != nil {
		return err
	}
	p, err := m.resolvePathLocked(newname, false)
	if err != nil {
		return &os.LinkError{Op: "symlink", Old: oldname, New: newname, Err: unwrapPathErr(err)}
	}
	if _, exists := m.nodes[p]; exists {
		return &os.LinkError{Op: "symlink", Old: oldname, New: newname, Err: fs.ErrExist}
	}
	parent := path.Dir(p)
	pNode, ok := m.nodes[parent]
	if !ok {
		return &os.LinkError{Op: "symlink", Old: oldname, New: newname, Err: fs.ErrNotExist}
	}
	if !pNode.mode.IsDir() {
		return &os.LinkError{Op: "symlink", Old: oldname, New: newname, Err: syscall.ENOTDIR}
	}
	m.nodes[p] = &node{
		id:      m.allocIDLocked(),
		mode:    fs.ModeSymlink | 0777,
		target:  oldname,
		modTime: m.nextModTimeLocked(),
	}
	m.touchParentLocked(p)
	return nil
}

func (m *MemFS) Readlink(name string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if err := m.checkFaultLocked(OpReadlink, name); err != nil {
		return "", err
	}
	p, err := m.resolvePathLocked(name, false)
	if err != nil {
		return "", &fs.PathError{Op: "readlink", Path: name, Err: unwrapPathErr(err)}
	}
	n, ok := m.nodes[p]
	if !ok {
		return "", &fs.PathError{Op: "readlink", Path: name, Err: fs.ErrNotExist}
	}
	if n.mode&fs.ModeSymlink == 0 {
		return "", &fs.PathError{Op: "readlink", Path: name, Err: syscall.EINVAL}
	}
	return n.target, nil
}

func (m *MemFS) Rename(oldpath, newpath string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkFaultLocked(OpRename, oldpath); err != nil {
		return err
	}
	if err := m.checkFaultLocked(OpRename, newpath); err != nil {
		return err
	}
	oldResolved, err := m.resolvePathLocked(oldpath, false)
	if err != nil {
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: unwrapPathErr(err)}
	}
	oldNode, ok := m.nodes[oldResolved]
	if !ok {
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: fs.ErrNotExist}
	}
	newResolved, err := m.resolvePathLocked(newpath, false)
	if err != nil {
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: unwrapPathErr(err)}
	}
	if oldResolved == newResolved {
		return nil
	}
	newParent := path.Dir(newResolved)
	pNode, ok := m.nodes[newParent]
	if !ok {
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: fs.ErrNotExist}
	}
	if !pNode.mode.IsDir() {
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: syscall.ENOTDIR}
	}
	if existing, exists := m.nodes[newResolved]; exists {
		if existing.mode.IsDir() && !oldNode.mode.IsDir() {
			return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: syscall.EISDIR}
		}
		if !existing.mode.IsDir() && oldNode.mode.IsDir() {
			return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: syscall.ENOTDIR}
		}
		if existing.mode.IsDir() {
			prefix := newResolved + "/"
			for k := range m.nodes {
				if strings.HasPrefix(k, prefix) {
					return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: syscall.ENOTEMPTY}
				}
			}
		}
	}
	if oldNode.mode.IsDir() && strings.HasPrefix(newResolved, oldResolved+"/") {
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: syscall.EINVAL}
	}
	if oldNode.mode.IsDir() {
		oldPrefix := oldResolved + "/"
		toMove := make(map[string]*node)
		for k, v := range m.nodes {
			if k == oldResolved {
				toMove[newResolved] = v
				delete(m.nodes, k)
			} else if strings.HasPrefix(k, oldPrefix) {
				toMove[newResolved+"/"+strings.TrimPrefix(k, oldPrefix)] = v
				delete(m.nodes, k)
			}
		}
		for k, v := range toMove {
			m.nodes[k] = v
		}
		m.touchParentLocked(oldResolved)
		if path.Dir(newResolved) != path.Dir(oldResolved) {
			m.touchParentLocked(newResolved)
		}
		return nil
	}
	delete(m.nodes, oldResolved)
	m.nodes[newResolved] = oldNode
	m.touchParentLocked(oldResolved)
	if path.Dir(newResolved) != path.Dir(oldResolved) {
		m.touchParentLocked(newResolved)
	}
	return nil
}

func (m *MemFS) Open(name string) (File, error) {
	return m.openInternal(OpOpen, name, os.O_RDONLY, 0)
}

func (m *MemFS) Create(name string) (File, error) {
	return m.openInternal(OpCreate, name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0666)
}

func (m *MemFS) OpenFile(name string, flag int, perm fs.FileMode) (File, error) {
	return m.openInternal(OpOpenFile, name, flag, perm)
}

func (m *MemFS) CreateTemp(dir, pattern string) (File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if dir == "" {
		dir = "/"
	}
	if err := m.checkFaultLocked(OpCreateTemp, dir); err != nil {
		return nil, err
	}
	resolvedDir, err := m.resolvePathLocked(dir, true)
	if err != nil {
		return nil, &fs.PathError{Op: "createtemp", Path: dir, Err: unwrapPathErr(err)}
	}
	dNode, ok := m.nodes[resolvedDir]
	if !ok {
		return nil, &fs.PathError{Op: "createtemp", Path: dir, Err: fs.ErrNotExist}
	}
	if !dNode.mode.IsDir() {
		return nil, &fs.PathError{Op: "createtemp", Path: dir, Err: syscall.ENOTDIR}
	}
	prefix, suffix := pattern, ""
	if idx := strings.LastIndex(pattern, "*"); idx >= 0 {
		prefix = pattern[:idx]
		suffix = pattern[idx+1:]
	}
	for {
		m.tempSeq++
		candidate := path.Join(resolvedDir, prefix+strconv.FormatUint(m.tempSeq, 10)+suffix)
		if _, exists := m.nodes[candidate]; exists {
			continue
		}
		n := &node{
			id:      m.allocIDLocked(),
			mode:    0600,
			modTime: m.nextModTimeLocked(),
		}
		m.nodes[candidate] = n
		m.touchParentLocked(candidate)
		return &memFile{fs: m, node: n, name: candidate, flag: os.O_RDWR | os.O_CREATE | os.O_EXCL}, nil
	}
}

func (m *MemFS) openInternal(op Op, name string, flag int, perm fs.FileMode) (File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkFaultLocked(op, name); err != nil {
		return nil, err
	}
	followLast := flag&syscall.O_NOFOLLOW == 0
	p, err := m.resolvePathLocked(name, followLast)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: unwrapPathErr(err)}
	}
	n, exists := m.nodes[p]
	if exists {
		if n.mode&fs.ModeSymlink != 0 && !followLast {
			return nil, &fs.PathError{Op: "open", Path: name, Err: syscall.ELOOP}
		}
		if flag&os.O_CREATE != 0 && flag&os.O_EXCL != 0 {
			return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrExist}
		}
		if n.mode.IsDir() {
			if flag&(os.O_WRONLY|os.O_RDWR|os.O_TRUNC|os.O_APPEND) != 0 {
				return nil, &fs.PathError{Op: "open", Path: name, Err: syscall.EISDIR}
			}
			return &memFile{fs: m, node: n, name: p, flag: flag}, nil
		}
		if flag&os.O_TRUNC != 0 {
			n.data = nil
			n.modTime = m.nextModTimeLocked()
		}
		offset := int64(0)
		if flag&os.O_APPEND != 0 {
			offset = int64(len(n.data))
		}
		return &memFile{fs: m, node: n, name: p, flag: flag, offset: offset}, nil
	}
	if flag&os.O_CREATE == 0 {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	parent := path.Dir(p)
	pNode, ok := m.nodes[parent]
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	if !pNode.mode.IsDir() {
		return nil, &fs.PathError{Op: "open", Path: name, Err: syscall.ENOTDIR}
	}
	n = &node{
		id:      m.allocIDLocked(),
		mode:    perm.Perm(),
		modTime: m.nextModTimeLocked(),
	}
	m.nodes[p] = n
	m.touchParentLocked(p)
	return &memFile{fs: m, node: n, name: p, flag: flag}, nil
}

func (m *MemFS) SameFile(fi1, fi2 fs.FileInfo) bool {
	if fi1 == nil || fi2 == nil {
		return false
	}
	m1, ok1 := fi1.(*memFileInfo)
	m2, ok2 := fi2.(*memFileInfo)
	if ok1 && ok2 {
		return m1.id == m2.id
	}
	return os.SameFile(fi1, fi2)
}

func unwrapPathErr(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

type memFile struct {
	mu         sync.Mutex
	fs         *MemFS
	node       *node
	name       string
	flag       int
	offset     int64
	closed     bool
	dirLoaded  bool
	dirEntries []fs.DirEntry
	dirOffset  int
}

func (f *memFile) Name() string { return f.name }

func (f *memFile) Read(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return 0, fs.ErrClosed
	}
	if f.flag&os.O_WRONLY != 0 {
		return 0, &fs.PathError{Op: "read", Path: f.name, Err: syscall.EBADF}
	}
	f.fs.mu.RLock()
	defer f.fs.mu.RUnlock()
	if err := f.fs.checkFaultLocked(OpRead, f.name); err != nil {
		return 0, err
	}
	if f.node.mode.IsDir() {
		return 0, &fs.PathError{Op: "read", Path: f.name, Err: syscall.EISDIR}
	}
	if f.offset >= int64(len(f.node.data)) {
		return 0, io.EOF
	}
	n := copy(p, f.node.data[f.offset:])
	f.offset += int64(n)
	return n, nil
}

func (f *memFile) ReadAt(p []byte, off int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return 0, fs.ErrClosed
	}
	if off < 0 {
		return 0, &fs.PathError{Op: "read", Path: f.name, Err: syscall.EINVAL}
	}
	f.fs.mu.RLock()
	defer f.fs.mu.RUnlock()
	if err := f.fs.checkFaultLocked(OpRead, f.name); err != nil {
		return 0, err
	}
	if f.node.mode.IsDir() {
		return 0, &fs.PathError{Op: "read", Path: f.name, Err: syscall.EISDIR}
	}
	if off >= int64(len(f.node.data)) {
		return 0, io.EOF
	}
	n := copy(p, f.node.data[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (f *memFile) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return 0, fs.ErrClosed
	}
	if f.flag&(os.O_WRONLY|os.O_RDWR) == 0 {
		return 0, &fs.PathError{Op: "write", Path: f.name, Err: syscall.EBADF}
	}
	f.fs.mu.Lock()
	defer f.fs.mu.Unlock()
	if err := f.fs.checkFaultLocked(OpWrite, f.name); err != nil {
		return 0, err
	}
	if f.node.mode.IsDir() {
		return 0, &fs.PathError{Op: "write", Path: f.name, Err: syscall.EISDIR}
	}
	if f.flag&os.O_APPEND != 0 {
		f.offset = int64(len(f.node.data))
	}
	end := f.offset + int64(len(p))
	if end > int64(len(f.node.data)) {
		grown := make([]byte, end)
		copy(grown, f.node.data)
		f.node.data = grown
	}
	n := copy(f.node.data[f.offset:], p)
	f.offset += int64(n)
	f.node.modTime = f.fs.nextModTimeLocked()
	return n, nil
}

func (f *memFile) Seek(offset int64, whence int) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return 0, fs.ErrClosed
	}
	f.fs.mu.RLock()
	size := int64(len(f.node.data))
	f.fs.mu.RUnlock()
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = f.offset + offset
	case io.SeekEnd:
		next = size + offset
	default:
		return 0, &fs.PathError{Op: "seek", Path: f.name, Err: syscall.EINVAL}
	}
	if next < 0 {
		return 0, &fs.PathError{Op: "seek", Path: f.name, Err: syscall.EINVAL}
	}
	f.offset = next
	return next, nil
}

func (f *memFile) Truncate(size int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return fs.ErrClosed
	}
	if size < 0 {
		return &fs.PathError{Op: "truncate", Path: f.name, Err: syscall.EINVAL}
	}
	if f.flag&(os.O_WRONLY|os.O_RDWR) == 0 {
		return &fs.PathError{Op: "truncate", Path: f.name, Err: syscall.EBADF}
	}
	f.fs.mu.Lock()
	defer f.fs.mu.Unlock()
	if f.node.mode.IsDir() {
		return &fs.PathError{Op: "truncate", Path: f.name, Err: syscall.EISDIR}
	}
	if size < int64(len(f.node.data)) {
		f.node.data = f.node.data[:size]
	} else if size > int64(len(f.node.data)) {
		grown := make([]byte, size)
		copy(grown, f.node.data)
		f.node.data = grown
	}
	f.node.modTime = f.fs.nextModTimeLocked()
	return nil
}

func (f *memFile) Stat() (fs.FileInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil, fs.ErrClosed
	}
	f.fs.mu.RLock()
	defer f.fs.mu.RUnlock()
	return f.fs.infoForLocked(f.name, f.node), nil
}

func (f *memFile) Sync() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return fs.ErrClosed
	}
	f.fs.mu.RLock()
	defer f.fs.mu.RUnlock()
	return f.fs.checkFaultLocked(OpSync, f.name)
}

func (f *memFile) ReadDir(n int) ([]fs.DirEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil, fs.ErrClosed
	}
	f.fs.mu.RLock()
	defer f.fs.mu.RUnlock()
	if !f.node.mode.IsDir() {
		return nil, &fs.PathError{Op: "readdirent", Path: f.name, Err: syscall.ENOTDIR}
	}
	if !f.dirLoaded {
		entries, err := f.fs.readDirLocked(f.name)
		if err != nil {
			return nil, err
		}
		f.dirEntries = entries
		f.dirLoaded = true
		f.dirOffset = 0
	}
	if n <= 0 {
		out := append([]fs.DirEntry(nil), f.dirEntries[f.dirOffset:]...)
		f.dirOffset = len(f.dirEntries)
		return out, nil
	}
	if f.dirOffset >= len(f.dirEntries) {
		return nil, io.EOF
	}
	end := f.dirOffset + n
	if end > len(f.dirEntries) {
		end = len(f.dirEntries)
	}
	out := append([]fs.DirEntry(nil), f.dirEntries[f.dirOffset:end]...)
	f.dirOffset = end
	return out, nil
}

func (f *memFile) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	return nil
}

type memFileInfo struct {
	id      uint64
	name    string
	size    int64
	mode    fs.FileMode
	modTime time.Time
}

func (i *memFileInfo) Name() string       { return i.name }
func (i *memFileInfo) Size() int64        { return i.size }
func (i *memFileInfo) Mode() fs.FileMode  { return i.mode }
func (i *memFileInfo) ModTime() time.Time { return i.modTime }
func (i *memFileInfo) IsDir() bool        { return i.mode.IsDir() }
func (i *memFileInfo) Sys() any           { return nil }

type memDirEntry struct {
	info fs.FileInfo
}

func (e *memDirEntry) Name() string               { return e.info.Name() }
func (e *memDirEntry) IsDir() bool                { return e.info.IsDir() }
func (e *memDirEntry) Type() fs.FileMode          { return e.info.Mode().Type() }
func (e *memDirEntry) Info() (fs.FileInfo, error) { return e.info, nil }

func (e *memDirEntry) String() string {
	return fmt.Sprintf("%s(%s)", e.Name(), e.Type())
}
