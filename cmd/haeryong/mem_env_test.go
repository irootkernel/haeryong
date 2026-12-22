package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/adapters/clientstate"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	appauth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/application/transfer"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
	"haeryong.local/haeryong/internal/testutil/fakeexec"
	"haeryong.local/haeryong/internal/testutil/memfs"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

// memCmdFS adapts memfs.MemFS to cmdFS, service.FS, and importer.AuthoringFS
// completely in memory with zero disk I/O or OS locks.
type memCmdFS struct {
	fsys    *memfs.MemFS
	mu      sync.Mutex
	cwd     string
	locks   map[string]bool
	mounts  map[string]bool
	failMnt map[string]error
}

func newMemCmdFS() *memCmdFS {
	m := memfs.New()
	_ = m.MkdirAll("/mem/work", 0o700)
	_ = m.MkdirAll("/tmp", 0o777)
	return &memCmdFS{
		fsys:    m,
		cwd:     "/mem/work",
		locks:   map[string]bool{},
		mounts:  map[string]bool{},
		failMnt: map[string]error{},
	}
}

func (m *memCmdFS) SetCwd(dir string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cwd = filepath.ToSlash(dir)
}

func (m *memCmdFS) Getwd() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cwd, nil
}

func (m *memCmdFS) absPath(p string) string {
	p = filepath.ToSlash(p)
	if !strings.HasPrefix(p, "/") {
		m.mu.Lock()
		cwd := m.cwd
		m.mu.Unlock()
		p = path.Join(cwd, p)
	}
	return path.Clean(p)
}

// cmdFS methods
func (m *memCmdFS) ReadFile(name string) ([]byte, error) { return m.fsys.ReadFile(m.absPath(name)) }
func (m *memCmdFS) WriteFile(name string, data []byte, perm fs.FileMode) error {
	return m.fsys.WriteFile(m.absPath(name), data, perm)
}
func (m *memCmdFS) Open(name string) (io.ReadCloser, error) { return m.fsys.Open(m.absPath(name)) }
func (m *memCmdFS) OpenFile(name string, flag int, perm fs.FileMode) (cmdFile, error) {
	p := m.absPath(name)
	if flag&syscall.O_NOFOLLOW != 0 {
		if info, err := m.fsys.Lstat(p); err == nil && info.Mode()&fs.ModeSymlink != 0 {
			return nil, syscall.ELOOP
		}
	}
	return m.fsys.OpenFile(p, flag, perm)
}
func (m *memCmdFS) CreateTemp(dir, pattern string) (cmdFile, error) {
	return m.fsys.CreateTemp(m.absPath(dir), pattern)
}
func (m *memCmdFS) Stat(name string) (fs.FileInfo, error)  { return m.fsys.Stat(m.absPath(name)) }
func (m *memCmdFS) Lstat(name string) (fs.FileInfo, error) { return m.fsys.Lstat(m.absPath(name)) }
func (m *memCmdFS) Mkdir(name string, perm fs.FileMode) error {
	return m.fsys.Mkdir(m.absPath(name), perm)
}
func (m *memCmdFS) MkdirAll(p string, perm fs.FileMode) error {
	return m.fsys.MkdirAll(m.absPath(p), perm)
}
func (m *memCmdFS) ReadDir(name string) ([]fs.DirEntry, error) {
	return m.fsys.ReadDir(m.absPath(name))
}
func (m *memCmdFS) Remove(name string) error    { return m.fsys.Remove(m.absPath(name)) }
func (m *memCmdFS) RemoveAll(name string) error { return m.fsys.RemoveAll(m.absPath(name)) }
func (m *memCmdFS) Rename(oldpath, newpath string) error {
	return m.fsys.Rename(m.absPath(oldpath), m.absPath(newpath))
}
func (m *memCmdFS) Symlink(oldname, newname string) error {
	return m.fsys.Symlink(oldname, m.absPath(newname))
}
func (m *memCmdFS) Chmod(name string, mode fs.FileMode) error {
	return m.fsys.Chmod(m.absPath(name), mode)
}
func (m *memCmdFS) SameFile(fi1, fi2 fs.FileInfo) bool { return m.fsys.SameFile(fi1, fi2) }
func (m *memCmdFS) CheckPrivateFileOwner(info fs.FileInfo) error {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok && (stat.Uid != 0 || stat.Nlink > 1) {
		return commandError{3, errors.New("launchd state must be a private user-owned regular file")}
	}
	return nil
}
func (m *memCmdFS) CheckOwnedDir(info fs.FileInfo) error {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok && stat.Uid != 0 {
		return commandError{3, errors.New("LaunchAgent directories must be real, user-owned directories without group/world write access")}
	}
	return nil
}
func (m *memCmdFS) EvalSymlinks(p string) (string, error) {
	return m.evalSymlinks(m.absPath(p), 0)
}
func (m *memCmdFS) evalSymlinks(p string, depth int) (string, error) {
	if depth > 40 {
		return "", syscall.ELOOP
	}
	p = path.Clean(p)
	if p == "/" {
		return "/", nil
	}
	parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
	cur := "/"
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		next := path.Join(cur, part)
		info, err := m.fsys.Lstat(next)
		if err != nil {
			return "", err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			target, err := m.fsys.Readlink(next)
			if err != nil {
				return "", err
			}
			if !strings.HasPrefix(target, "/") {
				target = path.Join(cur, target)
			}
			resolved, err := m.evalSymlinks(target, depth+1)
			if err != nil {
				return "", err
			}
			cur = resolved
			continue
		}
		cur = next
	}
	return cur, nil
}
func (m *memCmdFS) SyncDir(p string) error {
	_, err := m.fsys.Stat(m.absPath(p))
	return err
}

// service.FS methods
type memServiceFS struct {
	*memCmdFS
}

func (m memServiceFS) Abs(p string) (string, error) { return m.absPath(p), nil }
func (m memServiceFS) CreateTemp(dir, pattern string) (service.File, error) {
	return m.fsys.CreateTemp(m.absPath(dir), pattern)
}
func (m memServiceFS) OpenPrivateFile(p string, flags int) (service.File, error) {
	abs := m.absPath(p)
	if info, err := m.fsys.Lstat(abs); err == nil {
		if info.Mode()&fs.ModeSymlink != 0 {
			return nil, syscall.ELOOP
		}
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
			return nil, fmt.Errorf("profile record must be a private regular file: %s", abs)
		}
	}
	return m.fsys.OpenFile(abs, flags, 0o600)
}
func (m memServiceFS) CheckPrivateDir(p string) error {
	abs := m.absPath(p)
	info, err := m.fsys.Lstat(abs)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm() != 0o700 {
		return fmt.Errorf("profile directory must be owned by this user with mode 0700: %s", abs)
	}
	return nil
}
func (m memServiceFS) TryLock(f service.File) (func(), error) {
	key := m.absPath(f.Name())
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.locks[key] {
		return nil, service.ErrLocked
	}
	m.locks[key] = true
	return func() {
		m.mu.Lock()
		delete(m.locks, key)
		m.mu.Unlock()
	}, nil
}
func (m memServiceFS) RequireMount(p string) error {
	m.mu.Lock()
	err := m.failMnt[m.absPath(p)]
	m.mu.Unlock()
	return err
}

// importer.AuthoringFS adapter over memCmdFS
type memCmdAuthoringRoot struct {
	fs   *memfs.MemFS
	root string
}

func (r *memCmdAuthoringRoot) resolve(name string) (string, error) {
	cleaned := path.Clean("/" + strings.TrimPrefix(filepath.ToSlash(name), "/"))
	if cleaned == "/" {
		return r.root, nil
	}
	return path.Join(r.root, strings.TrimPrefix(cleaned, "/")), nil
}
func (r *memCmdAuthoringRoot) FS() fs.FS { return memSubFS{fs: r.fs, root: r.root} }
func (r *memCmdAuthoringRoot) Lstat(name string) (fs.FileInfo, error) {
	p, err := r.resolve(name)
	if err != nil {
		return nil, err
	}
	return r.fs.Lstat(p)
}
func (r *memCmdAuthoringRoot) Readlink(name string) (string, error) {
	p, err := r.resolve(name)
	if err != nil {
		return "", err
	}
	return r.fs.Readlink(p)
}
func (r *memCmdAuthoringRoot) Open(name string) (importer.AuthoringFile, error) {
	p, err := r.resolve(name)
	if err != nil {
		return nil, err
	}
	return r.fs.Open(p)
}
func (r *memCmdAuthoringRoot) OpenFile(name string, flag int, perm fs.FileMode) (importer.AuthoringFile, error) {
	p, err := r.resolve(name)
	if err != nil {
		return nil, err
	}
	return r.fs.OpenFile(p, flag, perm)
}
func (r *memCmdAuthoringRoot) MkdirAll(p string, perm fs.FileMode) error {
	full, err := r.resolve(p)
	if err != nil {
		return err
	}
	return r.fs.MkdirAll(full, perm)
}
func (r *memCmdAuthoringRoot) Symlink(oldname, newname string) error {
	full, err := r.resolve(newname)
	if err != nil {
		return err
	}
	return r.fs.Symlink(oldname, full)
}
func (r *memCmdAuthoringRoot) Close() error { return nil }

type memSubFS struct {
	fs   *memfs.MemFS
	root string
}

func (s memSubFS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	full := s.root
	if name != "." {
		full = path.Join(s.root, name)
	}
	return s.fs.Open(full)
}

func (s memSubFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrInvalid}
	}
	full := s.root
	if name != "." {
		full = path.Join(s.root, name)
	}
	return s.fs.ReadDir(full)
}

func (m *memCmdFS) OpenRoot(name string) (importer.AuthoringRoot, error) {
	abs := m.absPath(name)
	info, err := m.fsys.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("not a directory: %s", abs)
	}
	return &memCmdAuthoringRoot{fs: m.fsys, root: abs}, nil
}

// memCallerState is an offline in-memory implementation of callerState backed by memCmdFS.
type memCallerState struct {
	root            string
	fs              *memCmdFS
	mu              sync.Mutex
	failSave        error
	journals        map[string]transfer.Journal
	pending         map[string]string
	commandPending  map[string]string
	association     *transfer.Selection
	pairing         *clientstate.Pairing
	workflows       map[string]clientstate.WorkflowJournal
	activeWorkflow  map[string]clientstate.WorkflowJournal
	workflowBinding map[string]string
	locks           map[string]*sync.Mutex
	snapshots       map[string]map[string][]byte
}

func newMemCallerState(root string, fsys *memCmdFS) *memCallerState {
	return &memCallerState{
		root:            root,
		fs:              fsys,
		journals:        map[string]transfer.Journal{},
		pending:         map[string]string{},
		commandPending:  map[string]string{},
		workflows:       map[string]clientstate.WorkflowJournal{},
		activeWorkflow:  map[string]clientstate.WorkflowJournal{},
		workflowBinding: map[string]string{},
		locks:           map[string]*sync.Mutex{},
		snapshots:       map[string]map[string][]byte{},
	}
}

func (s *memCallerState) SetSaveError(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failSave = err
}

func (s *memCallerState) DeleteJournal(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.journals, id)
}

func (s *memCallerState) JournalIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.journals))
	for id := range s.journals {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (s *memCallerState) RootDir() string { return s.root }

func (s *memCallerState) PendingKeys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for _, id := range s.pending {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, id := range s.commandPending {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

func (s *memCallerState) Lock(ctx context.Context, id string) (func() error, error) {
	if len(id) != 36 || strings.ContainsAny(id, "/\\.") {
		return nil, fmt.Errorf("invalid operation ID")
	}
	s.mu.Lock()
	lk, ok := s.locks[id]
	if !ok {
		lk = &sync.Mutex{}
		s.locks[id] = lk
	}
	s.mu.Unlock()
	lk.Lock()
	return func() error { lk.Unlock(); return nil }, nil
}

func (s *memCallerState) Load(id string) (transfer.Journal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.journals[id]
	if !ok {
		return transfer.Journal{}, domain.ErrNotFound
	}
	raw, err := json.Marshal(j)
	if err != nil {
		return transfer.Journal{}, err
	}
	var copyJ transfer.Journal
	if err := json.Unmarshal(raw, &copyJ); err != nil {
		return transfer.Journal{}, err
	}
	return copyJ, nil
}

func (s *memCallerState) Save(j transfer.Journal) error {
	raw, err := json.Marshal(j)
	if err != nil {
		return err
	}
	var copyJ transfer.Journal
	if err := json.Unmarshal(raw, &copyJ); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failSave != nil {
		return s.failSave
	}
	s.journals[j.OperationID] = copyJ
	return nil
}

func (s *memCallerState) Association() (transfer.Selection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.association == nil {
		return transfer.Selection{}, domain.ErrNotFound
	}
	return *s.association, nil
}

func (s *memCallerState) Remember(sel transfer.Selection) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := sel
	s.association = &c
	return nil
}

func memPendingKey(identity transfer.Identity, input transfer.Input) string {
	b, _ := json.Marshal([]any{
		identity.LibraryID, identity.PrincipalID,
		input.Path, input.Metadata, input.ProjectID, input.DocumentID,
		input.BaseVersionID, input.VersionID, input.NewDocument, input.Validate, input.ResumeUploadID,
	})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (s *memCallerState) UsePending(_ context.Context, identity transfer.Identity, input transfer.Input, candidate string) (string, error) {
	key := memPendingKey(identity, input)
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.pending[key]; ok {
		return existing, nil
	}
	s.pending[key] = candidate
	return candidate, nil
}

func (s *memCallerState) FinishPending(_ context.Context, identity transfer.Identity, input transfer.Input, id string) error {
	key := memPendingKey(identity, input)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending[key] == id {
		delete(s.pending, key)
	}
	return nil
}

func memCommandKey(identity transfer.Identity, intent clientstate.CommandIntent) (string, error) {
	if identity.LibraryID == "" || identity.PrincipalID == "" || intent.Method == "" || intent.Method != strings.ToUpper(intent.Method) {
		return "", fmt.Errorf("invalid pending command binding")
	}
	if intent.SourcePath != "" {
		intent.SourcePath = path.Clean(filepath.ToSlash(intent.SourcePath))
	}
	b, err := json.Marshal([]any{"command-v1", identity.LibraryID, identity.PrincipalID, intent})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func (s *memCallerState) UseCommandPending(_ context.Context, identity transfer.Identity, intent clientstate.CommandIntent, candidate string) (string, error) {
	key, err := memCommandKey(identity, intent)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.commandPending[key]; ok {
		return existing, nil
	}
	s.commandPending[key] = candidate
	return candidate, nil
}

func (s *memCallerState) CommandPending(identity transfer.Identity, intent clientstate.CommandIntent) (string, error) {
	key, err := memCommandKey(identity, intent)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.commandPending[key]; ok {
		return existing, nil
	}
	return "", domain.ErrNotFound
}

func (s *memCallerState) FinishCommandPending(_ context.Context, identity transfer.Identity, intent clientstate.CommandIntent, op string) error {
	key, err := memCommandKey(identity, intent)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.commandPending[key] == op {
		delete(s.commandPending, key)
	}
	return nil
}

func (s *memCallerState) GenerationGrantInput(_ context.Context, identity transfer.Identity, project string, value any) (string, func() error, error) {
	if identity.LibraryID == "" || identity.PrincipalID == "" || len(project) != 36 {
		return "", nil, transfer.ErrIntent
	}
	h := sha256.Sum256([]byte("generation-grant-v1\n" + identity.LibraryID + "\n" + identity.PrincipalID + "\n" + project))
	key := hex.EncodeToString(h[:])
	raw, err := json.Marshal(value)
	if err != nil {
		return "", nil, err
	}
	p := path.Join(s.root, "journals", "generation-selection-"+key+".json")
	if err := s.fs.MkdirAll(path.Dir(p), 0o700); err != nil {
		return "", nil, err
	}
	if err := s.fs.WriteFile(p, raw, 0o600); err != nil {
		return "", nil, err
	}
	return p, func() error { return nil }, nil
}

func (s *memCallerState) Pairing() (clientstate.Pairing, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pairing == nil {
		return clientstate.Pairing{}, domain.ErrNotFound
	}
	return *s.pairing, nil
}

func (s *memCallerState) SavePairing(p clientstate.Pairing) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := p
	s.pairing = &cp
	return nil
}

func (s *memCallerState) ClearPairing() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pairing = nil
	return nil
}

func (s *memCallerState) LoadWorkflow(id string) (clientstate.WorkflowJournal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.workflows[id]
	if !ok {
		return clientstate.WorkflowJournal{}, domain.ErrNotFound
	}
	raw, err := json.Marshal(j)
	if err != nil {
		return clientstate.WorkflowJournal{}, err
	}
	var out clientstate.WorkflowJournal
	if err := json.Unmarshal(raw, &out); err != nil {
		return clientstate.WorkflowJournal{}, err
	}
	return out, nil
}

func (s *memCallerState) SaveWorkflow(j clientstate.WorkflowJournal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.workflows[j.OperationID]; ok {
		before, after := old, j
		before.Response, after.Response = nil, nil
		if !reflect.DeepEqual(before, after) {
			return transfer.ErrIntent
		}
		if old.Response != nil && !reflect.DeepEqual(old.Response, j.Response) {
			return transfer.ErrIntent
		}
	}
	raw, err := json.Marshal(j)
	if err != nil {
		return err
	}
	var cp clientstate.WorkflowJournal
	if err := json.Unmarshal(raw, &cp); err != nil {
		return err
	}
	s.workflows[j.OperationID] = cp
	return nil
}

func (s *memCallerState) WorkflowBinding(_ context.Context, identity transfer.Identity, inputPath, candidate string) (string, error) {
	raw, _ := json.Marshal([]string{identity.LibraryID, identity.PrincipalID, path.Clean(filepath.ToSlash(inputPath))})
	sum := sha256.Sum256(raw)
	key := hex.EncodeToString(sum[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.workflowBinding[key]; ok {
		return existing, nil
	}
	s.workflowBinding[key] = candidate
	return candidate, nil
}

func (s *memCallerState) ActiveWorkflow(binding string) (clientstate.WorkflowJournal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.activeWorkflow[binding]
	if !ok {
		return clientstate.WorkflowJournal{}, domain.ErrNotFound
	}
	raw, err := json.Marshal(j)
	if err != nil {
		return clientstate.WorkflowJournal{}, err
	}
	var out clientstate.WorkflowJournal
	if err := json.Unmarshal(raw, &out); err != nil {
		return clientstate.WorkflowJournal{}, err
	}
	return out, nil
}

func (s *memCallerState) ActivateWorkflow(j clientstate.WorkflowJournal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(j)
	if err != nil {
		return err
	}
	var cp clientstate.WorkflowJournal
	if err := json.Unmarshal(raw, &cp); err != nil {
		return err
	}
	s.activeWorkflow[j.Request.BindingID] = cp
	return nil
}

func (s *memCallerState) Capture(ctx context.Context, input string) (transfer.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return transfer.Snapshot{}, err
	}
	abs := s.fs.absPath(input)
	info, err := s.fs.Lstat(abs)
	if err != nil {
		return transfer.Snapshot{}, err
	}
	id, err := service.NewID()
	if err != nil {
		return transfer.Snapshot{}, err
	}
	mode := "file"
	selName := path.Base(abs)
	if info.IsDir() {
		mode = "directory"
	} else if strings.EqualFold(path.Ext(abs), ".zip") {
		mode = "archive"
	}
	objects := map[string][]byte{}
	var manifestBuf bytes.Buffer
	digest := sha256.New()
	enc := json.NewEncoder(io.MultiWriter(&manifestBuf, digest))
	enc.SetEscapeHTML(false)

	var walk func(cur, rel string) error
	walk = func(cur, rel string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		linfo, err := s.fs.Lstat(cur)
		if err != nil {
			return err
		}
		if rel != "" {
			if err := importer.ValidatePath(rel); err != nil {
				return err
			}
		}
		switch {
		case linfo.Mode()&fs.ModeSymlink != 0:
			if rel == "" {
				return fmt.Errorf("select a symlink through its containing directory")
			}
			target, err := s.fs.fsys.Readlink(cur)
			if err != nil {
				return err
			}
			return enc.Encode(transfer.Entry{Path: rel, Kind: "symlink", Link: target})
		case linfo.IsDir():
			if rel != "" {
				if err := enc.Encode(transfer.Entry{Path: rel, Kind: "directory"}); err != nil {
					return err
				}
			}
			entries, err := s.fs.ReadDir(cur)
			if err != nil {
				return err
			}
			sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
			for _, entry := range entries {
				childRel := entry.Name()
				if rel != "" {
					childRel = rel + "/" + entry.Name()
				}
				if err := walk(path.Join(cur, entry.Name()), childRel); err != nil {
					return err
				}
			}
			return nil
		case linfo.Mode().IsRegular():
			data, err := s.fs.ReadFile(cur)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			hash := hex.EncodeToString(sum[:])
			objects[hash] = append([]byte(nil), data...)
			entryPath := rel
			if mode != "directory" {
				entryPath = "_input"
			}
			return enc.Encode(transfer.Entry{
				Path: entryPath, Kind: "file", Hash: hash, Size: int64(len(data)),
			})
		default:
			return transfer.ErrInvalid
		}
	}
	if err := walk(abs, ""); err != nil {
		return transfer.Snapshot{}, err
	}
	snapDir := path.Join(s.root, "snapshots", id)
	if err := s.fs.MkdirAll(snapDir, 0o700); err != nil {
		return transfer.Snapshot{}, err
	}
	if err := s.fs.WriteFile(path.Join(snapDir, "entries.jsonl"), manifestBuf.Bytes(), 0o600); err != nil {
		return transfer.Snapshot{}, err
	}
	s.mu.Lock()
	s.snapshots[id] = objects
	s.mu.Unlock()
	return transfer.Snapshot{ID: id, Mode: mode, SelectionName: selName, Identity: hex.EncodeToString(digest.Sum(nil))}, nil
}

func (s *memCallerState) Entries(snapshot transfer.Snapshot, consume func(transfer.Entry) error) error {
	raw, err := s.fs.ReadFile(path.Join(s.root, "snapshots", snapshot.ID, "entries.jsonl"))
	if err != nil {
		return err
	}
	hash := sha256.New()
	dec := json.NewDecoder(io.TeeReader(bytes.NewReader(raw), hash))
	for {
		var entry transfer.Entry
		err := dec.Decode(&entry)
		if err == io.EOF {
			if hex.EncodeToString(hash.Sum(nil)) != snapshot.Identity {
				return importer.ErrInputChanged
			}
			return nil
		}
		if err != nil {
			return err
		}
		if err := consume(entry); err != nil {
			return err
		}
	}
}

type bytesReadSeekCloser struct {
	*bytes.Reader
}

func (bytesReadSeekCloser) Close() error { return nil }

func (s *memCallerState) Open(snapshot transfer.Snapshot, entry transfer.Entry) (io.ReadSeekCloser, error) {
	s.mu.Lock()
	objects, ok := s.snapshots[snapshot.ID]
	s.mu.Unlock()
	if !ok {
		return nil, domain.ErrNotFound
	}
	data, ok := objects[entry.Hash]
	if !ok {
		return nil, domain.ErrNotFound
	}
	if int64(len(data)) != entry.Size {
		return nil, importer.ErrInputChanged
	}
	return bytesReadSeekCloser{bytes.NewReader(data)}, nil
}

// memWorld provides a complete isolated in-memory runtime for cmd/haeryong tests:
// memfs, memnet, fakeexec, in-memory callerState, and in-memory service.FS.
type memWorld struct {
	fs                   *memCmdFS
	runner               *fakeexec.FakeRunner
	mu                   sync.Mutex
	states               map[string]*memCallerState
	transports           map[string]http.RoundTripper
	dials                map[string]func(context.Context, string, string) (net.Conn, error)
	auths                map[string]*appauth.Service
	stdin                io.Reader
	executable           string
	originRecords        func() ([]origins.Record, error)
	originBindingMatch   func([]byte) error
	tailscaleServeStatus func(context.Context) ([]byte, error)
	nextPort             atomic.Int32
	nextDir              atomic.Int32
}

func newMemWorld() *memWorld {
	w := &memWorld{
		fs:                   newMemCmdFS(),
		runner:               fakeexec.NewFakeRunner(),
		states:               map[string]*memCallerState{},
		transports:           map[string]http.RoundTripper{},
		dials:                map[string]func(context.Context, string, string) (net.Conn, error){},
		auths:                map[string]*appauth.Service{},
		executable:           "/mem/bin/haeryong",
		originRecords:        func() ([]origins.Record, error) { return nil, nil },
		originBindingMatch:   func([]byte) error { return nil },
		tailscaleServeStatus: func(context.Context) ([]byte, error) { return nil, errors.New("tailscale not mocked") },
	}
	w.nextPort.Store(19300)
	// Default fake plutil converting JSON <-> XML-tagged JSON for launchd tests.
	w.runner.On(func(spec fakeexec.CommandSpec) bool {
		return spec.Name == "/usr/bin/plutil"
	}, func(ctx context.Context, spec fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
		if err := ctx.Err(); err != nil {
			return fakeexec.CommandResult{}, err
		}
		var in []byte
		if spec.Stdin != nil {
			var err error
			in, err = io.ReadAll(spec.Stdin)
			if err != nil {
				return fakeexec.CommandResult{}, err
			}
		}
		if len(spec.Args) >= 2 && spec.Args[1] == "xml1" {
			return fakeexec.CommandResult{Stdout: append([]byte("<!--plist-->\n"), in...)}, nil
		}
		trimmed := bytes.TrimPrefix(in, []byte("<!--plist-->\n"))
		if !json.Valid(trimmed) {
			return fakeexec.CommandResult{
				Stderr:   []byte("<stdin>: Property List error: malformed\n"),
				ExitCode: 1,
			}, &fakeexec.ExitError{ExitCode: 1, Stderr: []byte("<stdin>: Property List error: malformed\n")}
		}
		return fakeexec.CommandResult{Stdout: trimmed}, nil
	})
	return w
}

func (w *memWorld) MemDir() string {
	n := w.nextDir.Add(1)
	dir := fmt.Sprintf("/mem/tmp-%d", n)
	_ = w.fs.MkdirAll(dir, 0o700)
	return dir
}

func (w *memWorld) EnableStandaloneCheckout() {
	w.runner.On(func(spec fakeexec.CommandSpec) bool {
		return spec.Name == "git" && len(spec.Args) >= 1 && spec.Args[0] == "rev-parse"
	}, func(_ context.Context, _ fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
		return fakeexec.CommandResult{ExitCode: 128}, &fakeexec.ExitError{ExitCode: 128}
	})
	w.runner.On(func(spec fakeexec.CommandSpec) bool {
		return spec.Name == "git" && len(spec.Args) >= 1 && spec.Args[0] == "config"
	}, func(_ context.Context, _ fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
		return fakeexec.CommandResult{}, nil
	})
}

func (w *memWorld) Selection() service.Selection {
	root := w.MemDir()
	return service.Selection{
		Profile: "test",
		DataDir: path.Join(root, "library"),
		FS:      memServiceFS{w.fs},
	}
}

func (w *memWorld) NextOrigin() string {
	p := w.nextPort.Add(1)
	return fmt.Sprintf("http://127.0.0.1:%d", p)
}

func (w *memWorld) RegisterHandler(h http.Handler) string {
	origin := w.NextOrigin()
	w.BindHandler(origin, h)
	return origin
}

func (w *memWorld) BindHandler(origin string, h http.Handler) {
	w.BindTransport(origin, memnet.HandlerRoundTripper(h))
}

func (w *memWorld) RegisterTransport(rt http.RoundTripper) string {
	origin := w.NextOrigin()
	w.BindTransport(origin, rt)
	return origin
}

func (w *memWorld) BindTransport(origin string, rt http.RoundTripper) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.transports[origin] = rt
}

func (w *memWorld) BindPipe(origin string, pl *memnet.PipeListener) {
	u, err := url.Parse(origin)
	Expect(err).NotTo(HaveOccurred())
	w.mu.Lock()
	w.dials[u.Host] = pl.DialContext
	w.transports[origin] = &http.Transport{DialContext: pl.DialContext}
	w.mu.Unlock()
}

func (w *memWorld) BindAuth(origin string, a *appauth.Service) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.auths[origin] = a
}

func (w *memWorld) State(root string) *memCallerState {
	abs := w.fs.absPath(root)
	w.mu.Lock()
	defer w.mu.Unlock()
	s, ok := w.states[abs]
	if !ok {
		s = newMemCallerState(abs, w.fs)
		w.states[abs] = s
	}
	return s
}

func (w *memWorld) Env() *cmdEnv {
	return &cmdEnv{
		FS:        w.fs,
		ServiceFS: memServiceFS{w.fs},
		TempRoot:  func() string { return "/tmp" },
		Transport: func(origin string) http.RoundTripper {
			w.mu.Lock()
			defer w.mu.Unlock()
			if rt, ok := w.transports[origin]; ok {
				return rt
			}
			// Match by scheme://host if full URL was passed.
			if u, err := url.Parse(origin); err == nil && u.Host != "" {
				if rt, ok := w.transports[u.Scheme+"://"+u.Host]; ok {
					return rt
				}
			}
			return errorRoundTripper{err: fmt.Errorf("memWorld: no transport registered for %s", origin)}
		},
		OpenState: func(root string, readOnly bool) (callerState, error) {
			abs := w.fs.absPath(root)
			if !readOnly {
				for _, sub := range []string{abs, path.Join(abs, "journals"), path.Join(abs, "snapshots")} {
					if err := w.fs.MkdirAll(sub, 0o700); err != nil {
						return nil, err
					}
				}
			}
			return w.State(abs), nil
		},
		LoadCredential: func(p string) (client.Credential, error) {
			abs := w.fs.absPath(p)
			info, err := w.fs.Lstat(abs)
			if err != nil {
				return client.Credential{}, err
			}
			if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
				return client.Credential{}, fmt.Errorf("credential must be a protected regular file")
			}
			raw, err := w.fs.ReadFile(abs)
			if err != nil {
				return client.Credential{}, err
			}
			var c client.Credential
			d := json.NewDecoder(bytes.NewReader(raw))
			d.DisallowUnknownFields()
			if err := d.Decode(&c); err != nil {
				return c, err
			}
			if !sec.ValidSecret(c.Token) || c.Profile == "" || c.LibraryID == "" {
				return c, fmt.Errorf("credential binding missing")
			}
			return c, nil
		},
		SaveCredential: func(p string, c client.Credential) error {
			abs := w.fs.absPath(p)
			if err := w.fs.MkdirAll(path.Dir(abs), 0o700); err != nil {
				return err
			}
			raw, err := json.Marshal(c)
			if err != nil {
				return err
			}
			return w.fs.WriteFile(abs, raw, 0o600)
		},
		Stdin: w.stdin,
		RunCommand: func(ctx context.Context, dir string, env []string, stdin io.Reader, name string, args ...string) cmdExecResult {
			res, err := w.runner.Run(ctx, fakeexec.CommandSpec{
				Name:  name,
				Args:  args,
				Dir:   dir,
				Env:   env,
				Stdin: stdin,
			})
			code := res.ExitCode
			if err != nil && code == 0 {
				var ee *fakeexec.ExitError
				if errors.As(err, &ee) {
					code = ee.ExitCode
				} else {
					code = -1
				}
			}
			return cmdExecResult{Stdout: res.Stdout, Stderr: res.Stderr, ExitCode: code, Err: err}
		},
		Realpath: func(p string) (string, error) { return w.fs.EvalSymlinks(p) },
		AuthoringDigest: func(ctx context.Context, root string) (string, error) {
			return importer.AuthoringDigestFS(ctx, w.fs, root)
		},
		InitProfile: func(s service.Selection) (service.Profile, error) {
			s.FS = memServiceFS{w.fs}
			return service.Initialize(s)
		},
		LoadProfile: func(s service.Selection) (service.Profile, error) {
			s.FS = memServiceFS{w.fs}
			return service.Load(s)
		},
		ReadDiscovery: func(p service.Profile) (service.Identity, error) {
			if loaded, err := service.Load(service.Selection{Profile: p.Name, DataDir: p.DataDir, FS: memServiceFS{w.fs}}); err == nil {
				return service.ReadDiscovery(loaded)
			}
			raw, err := w.fs.ReadFile(path.Join(p.DataDir, "runtime", "endpoint.json"))
			if err != nil {
				return service.Identity{}, err
			}
			var id service.Identity
			if err := json.Unmarshal(raw, &id); err != nil {
				return service.Identity{}, err
			}
			if id.LibraryID != p.LibraryID || id.ProfileID != p.ProfileID || id.API != service.APIVersion || !id.ControlReady {
				return service.Identity{}, errors.New("discovery library/profile/API identity mismatch")
			}
			return id, nil
		},
		ReadDiscoveryProc: func(p service.Profile, pid int) (service.Identity, error) {
			if loaded, err := service.Load(service.Selection{Profile: p.Name, DataDir: p.DataDir, FS: memServiceFS{w.fs}}); err == nil {
				return service.ReadDiscoveryForProcess(loaded, pid)
			}
			return service.Identity{}, service.ErrDiscoveryProcessMismatch
		},
		WaitStopped: func(ctx context.Context, p service.Profile) error {
			if loaded, err := service.Load(service.Selection{Profile: p.Name, DataDir: p.DataDir, FS: memServiceFS{w.fs}}); err == nil {
				return service.WaitStopped(ctx, loaded)
			}
			return nil
		},
		BootstrapPairings: func(ctx context.Context, _ service.Profile, id service.Identity) ([]domain.Pairing, error) {
			w.mu.Lock()
			a := w.auths[id.Endpoint]
			w.mu.Unlock()
			if a == nil {
				return nil, fmt.Errorf("memWorld: no auth service bound for %s", id.Endpoint)
			}
			return a.BootstrapPairings(ctx)
		},
		BootstrapDecision: func(ctx context.Context, _ service.Profile, id service.Identity, d domain.PairingDecision) (domain.Pairing, error) {
			w.mu.Lock()
			a := w.auths[id.Endpoint]
			w.mu.Unlock()
			if a == nil {
				return domain.Pairing{}, fmt.Errorf("memWorld: no auth service bound for %s", id.Endpoint)
			}
			r, err := a.BootstrapDecide(ctx, d)
			if err != nil {
				return domain.Pairing{}, err
			}
			var out domain.Pairing
			if err := json.Unmarshal(r.Body, &out); err != nil {
				return out, err
			}
			return out, nil
		},
		Executable: func() (string, error) { return w.executable, nil },
		OriginRecords: func() ([]origins.Record, error) {
			w.mu.Lock()
			fn := w.originRecords
			w.mu.Unlock()
			if fn != nil {
				return fn()
			}
			return nil, nil
		},
		OriginBindingMatch: func(binding []byte) error {
			w.mu.Lock()
			fn := w.originBindingMatch
			w.mu.Unlock()
			if fn != nil {
				return fn(binding)
			}
			return nil
		},
		TailscaleServeStatus: func(ctx context.Context) ([]byte, error) {
			w.mu.Lock()
			fn := w.tailscaleServeStatus
			w.mu.Unlock()
			if fn != nil {
				return fn(ctx)
			}
			return nil, errors.New("tailscale not mocked")
		},
	}
}

func (w *memWorld) Context() context.Context {
	ctx := withCmdEnv(context.Background(), w.Env())
	ctx = localcontrol.WithDialContext(ctx, func(ctx context.Context, network, addr string) (net.Conn, error) {
		w.mu.Lock()
		dial := w.dials[addr]
		w.mu.Unlock()
		if dial == nil {
			return nil, &net.OpError{Op: "dial", Net: network, Err: syscall.ECONNREFUSED}
		}
		return dial(ctx, network, addr)
	})
	return ctx
}

func (w *memWorld) HTTPClient(origin string) *http.Client {
	return &http.Client{Transport: w.Env().Transport(origin)}
}

func (w *memWorld) NewClient(endpoint, profile string, c client.Credential) (*client.Client, error) {
	return newClientCtx(w.Context(), endpoint, profile, c)
}

func (w *memWorld) CallerProfile(s service.Selection, session domain.Session, token, base string) (string, []string) {
	GinkgoHelper()
	root := path.Join(w.MemDir(), "caller")
	Expect(w.fs.MkdirAll(root, 0o700)).To(Succeed())
	credPath := path.Join(root, "credential.json")
	b, _ := json.Marshal(client.Credential{Endpoint: base, Profile: s.Profile, LibraryID: session.LibraryID, Token: token})
	Expect(w.fs.WriteFile(credPath, b, 0o600)).To(Succeed())
	return root, []string{"--profile", s.Profile, "--client-dir", root, "--credential", credPath, "--json"}
}

func (w *memWorld) AuthRequest(base, method, target, token string, body []byte) (int, []byte) {
	GinkgoHelper()
	req, err := http.NewRequest(method, base+target, bytes.NewReader(body))
	Expect(err).NotTo(HaveOccurred())
	req.Header.Set("Authorization", "Bearer "+token)
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := w.HTTPClient(base).Do(req)
	Expect(err).NotTo(HaveOccurred())
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	Expect(err).NotTo(HaveOccurred())
	return resp.StatusCode, raw
}

func (w *memWorld) ReadJournal(root, id string) transfer.Journal {
	GinkgoHelper()
	j, err := w.State(root).Load(id)
	Expect(err).NotTo(HaveOccurred())
	return j
}

func (w *memWorld) PendingOperations(root string) []string {
	return w.State(root).PendingKeys()
}

type loopbackPipeListener struct {
	*memnet.PipeListener
}

func (l loopbackPipeListener) Accept() (net.Conn, error) {
	c, err := l.PipeListener.Accept()
	if err != nil {
		return nil, err
	}
	return loopbackConn{Conn: c, local: l.PipeListener.Addr(), remote: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 54321}}, nil
}

type loopbackConn struct {
	net.Conn
	local  net.Addr
	remote net.Addr
}

func (c loopbackConn) LocalAddr() net.Addr  { return c.local }
func (c loopbackConn) RemoteAddr() net.Addr { return c.remote }

func (w *memWorld) ListenPipe() (func(network, address string) (net.Listener, error), func()) {
	var pl *memnet.PipeListener
	listen := func(network, address string) (net.Listener, error) {
		if strings.HasSuffix(address, ":0") {
			host := strings.TrimSuffix(address, ":0")
			address = fmt.Sprintf("%s:%d", host, w.nextPort.Add(1))
		}
		pl = memnet.NewPipeListenerWithAddr(network, address)
		origin := "http://" + address
		w.BindPipe(origin, pl)
		return loopbackPipeListener{PipeListener: pl}, nil
	}
	cleanup := func() {
		if pl != nil {
			_ = pl.Close()
		}
	}
	return listen, cleanup
}

type errorRoundTripper struct{ err error }

func (e errorRoundTripper) RoundTrip(*http.Request) (*http.Response, error) { return nil, e.err }

// faultRoundTripper wraps an inner http.Handler (via memnet.HandlerRoundTripper)
// and injects deterministic dropped-response or synthetic-status faults after
// letting the real handler commit — with zero TCP sockets or hijacking.
type faultRoundTripper struct {
	inner     http.Handler
	host      string
	method    string
	path      string
	drop      bool
	status    int
	mu        sync.Mutex
	triggered bool
}

func (f *faultRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	if f.host != "" {
		clone.Host = f.host
		clone.URL.Host = f.host
	}
	rt := memnet.HandlerRoundTripper(f.inner)
	resp, err := rt.RoundTrip(clone)
	if err != nil {
		return nil, err
	}
	if f.method != "" && req.Method != f.method {
		return resp, nil
	}
	if f.path != "" && !strings.Contains(req.URL.Path, f.path) {
		return resp, nil
	}
	f.mu.Lock()
	already := f.triggered
	if !already {
		f.triggered = true
	}
	f.mu.Unlock()
	if already {
		return resp, nil
	}
	if f.drop {
		if resp.Body != nil {
			_ = resp.Body.Close()
		}
		return nil, io.ErrUnexpectedEOF
	}
	if f.status != 0 {
		if resp.Body != nil {
			_ = resp.Body.Close()
		}
		body := fmt.Sprintf(`{"error":{"code":"SERVICE_RECOVERING","message":"injected %d","retryable":true,"details":{}},"request_id":"fault"}`, f.status)
		return &http.Response{
			StatusCode: f.status,
			Status:     fmt.Sprintf("%d %s", f.status, http.StatusText(f.status)),
			Header:     http.Header{"Content-Type": []string{"application/json; charset=utf-8"}},
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    req,
		}, nil
	}
	return resp, nil
}

// memRunnerStorage adapts storagetest.MemoryStore to service.Storage using memCmdFS.
type memRunnerStorage struct {
	store *storagetest.MemoryStore
	fs    *memCmdFS
}

func (m memRunnerStorage) Prepare(_ context.Context, p service.Profile) (service.StorageState, func() error, error) {
	if err := m.fs.MkdirAll(path.Join(p.DataDir, "storage"), 0o700); err != nil {
		return service.StorageState{}, nil, err
	}
	m.store.BaseStore.Lock()
	m.store.Auth.Library.ID = p.LibraryID
	m.store.Auth.Library.ProfileID = p.ProfileID
	m.store.BaseStore.Unlock()
	return service.StorageState{Ready: true, State: "ready"}, func() error { return nil }, nil
}
