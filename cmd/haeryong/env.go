package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/adapters/clientstate"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/transfer"
	"haeryong.local/haeryong/internal/domain"
)

// callerState abstracts *clientstate.Store for in-memory CLI tests.
// Production always wraps *clientstate.Store via osCallerState.
type callerState interface {
	transfer.State
	RootDir() string
	UseCommandPending(context.Context, transfer.Identity, clientstate.CommandIntent, string) (string, error)
	CommandPending(transfer.Identity, clientstate.CommandIntent) (string, error)
	FinishCommandPending(context.Context, transfer.Identity, clientstate.CommandIntent, string) error
	GenerationGrantInput(context.Context, transfer.Identity, string, any) (string, func() error, error)
	Pairing() (clientstate.Pairing, error)
	SavePairing(clientstate.Pairing) error
	ClearPairing() error
	LoadWorkflow(string) (clientstate.WorkflowJournal, error)
	SaveWorkflow(clientstate.WorkflowJournal) error
	WorkflowBinding(context.Context, transfer.Identity, string, string) (string, error)
	ActiveWorkflow(string) (clientstate.WorkflowJournal, error)
	ActivateWorkflow(clientstate.WorkflowJournal) error
}

type osCallerState struct {
	*clientstate.Store
}

func (s osCallerState) RootDir() string { return s.Root }

// cmdFile is the minimal file handle required by cmdFS.
type cmdFile interface {
	io.Reader
	io.Writer
	io.Closer
	Name() string
	Stat() (fs.FileInfo, error)
	Sync() error
}

// cmdFS abstracts OS filesystem operations used by cmd/haeryong so tests can
// run completely in memory without touching disk.
type cmdFS interface {
	ReadFile(name string) ([]byte, error)
	WriteFile(name string, data []byte, perm fs.FileMode) error
	Open(name string) (io.ReadCloser, error)
	OpenFile(name string, flag int, perm fs.FileMode) (cmdFile, error)
	CreateTemp(dir, pattern string) (cmdFile, error)
	Stat(name string) (fs.FileInfo, error)
	Lstat(name string) (fs.FileInfo, error)
	Mkdir(path string, perm fs.FileMode) error
	MkdirAll(path string, perm fs.FileMode) error
	Remove(name string) error
	Rename(oldpath, newpath string) error
	SameFile(fi1, fi2 fs.FileInfo) bool
	EvalSymlinks(path string) (string, error)
	Getwd() (string, error)
	SyncDir(path string) error
	CheckPrivateFileOwner(info fs.FileInfo) error
	CheckOwnedDir(info fs.FileInfo) error
}

type osCmdFS struct{}

func (osCmdFS) ReadFile(name string) ([]byte, error) { return os.ReadFile(name) }
func (osCmdFS) WriteFile(name string, data []byte, perm fs.FileMode) error {
	return os.WriteFile(name, data, perm)
}
func (osCmdFS) Open(name string) (io.ReadCloser, error) { return os.Open(name) }
func (osCmdFS) OpenFile(name string, flag int, perm fs.FileMode) (cmdFile, error) {
	return os.OpenFile(name, flag, perm)
}
func (osCmdFS) CreateTemp(dir, pattern string) (cmdFile, error) {
	return os.CreateTemp(dir, pattern)
}
func (osCmdFS) Stat(name string) (fs.FileInfo, error)  { return os.Stat(name) }
func (osCmdFS) Lstat(name string) (fs.FileInfo, error) { return os.Lstat(name) }
func (osCmdFS) Mkdir(path string, perm fs.FileMode) error {
	return os.Mkdir(path, perm)
}
func (osCmdFS) MkdirAll(path string, perm fs.FileMode) error {
	return os.MkdirAll(path, perm)
}
func (osCmdFS) Remove(name string) error                 { return os.Remove(name) }
func (osCmdFS) Rename(oldpath, newpath string) error     { return os.Rename(oldpath, newpath) }
func (osCmdFS) SameFile(fi1, fi2 fs.FileInfo) bool       { return os.SameFile(fi1, fi2) }
func (osCmdFS) EvalSymlinks(path string) (string, error) { return filepath.EvalSymlinks(path) }
func (osCmdFS) Getwd() (string, error)                   { return os.Getwd() }
func (osCmdFS) SyncDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
func (osCmdFS) CheckPrivateFileOwner(info fs.FileInfo) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Getuid()) || stat.Nlink != 1 {
		return commandError{3, errors.New("launchd state must be a private user-owned regular file")}
	}
	return nil
}
func (osCmdFS) CheckOwnedDir(info fs.FileInfo) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Getuid()) {
		return commandError{3, errors.New("LaunchAgent directories must be real, user-owned directories without group/world write access")}
	}
	return nil
}

// cmdExecResult captures stdout, stderr, exit code, and error from a command invocation.
type cmdExecResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
	Err      error
}

// cmdEnv carries optional per-context test doubles for cmd/haeryong.
// When absent (all production calls), every helper uses the real OS/network implementation.
type cmdEnv struct {
	Transport            func(origin string) http.RoundTripper
	OpenState            func(root string, readOnly bool) (callerState, error)
	LoadCredential       func(path string) (client.Credential, error)
	SaveCredential       func(path string, c client.Credential) error
	FS                   cmdFS
	ServiceFS            service.FS
	Stdin                io.Reader
	RunCommand           func(ctx context.Context, dir string, env []string, stdin io.Reader, name string, args ...string) cmdExecResult
	Realpath             func(path string) (string, error)
	AuthoringDigest      func(ctx context.Context, root string) (string, error)
	BootstrapPairings    func(ctx context.Context, p service.Profile, id service.Identity) ([]domain.Pairing, error)
	BootstrapDecision    func(ctx context.Context, p service.Profile, id service.Identity, d domain.PairingDecision) (domain.Pairing, error)
	InitProfile          func(s service.Selection) (service.Profile, error)
	LoadProfile          func(s service.Selection) (service.Profile, error)
	ReadDiscovery        func(p service.Profile) (service.Identity, error)
	ReadDiscoveryProc    func(p service.Profile, pid int) (service.Identity, error)
	WaitStopped          func(ctx context.Context, p service.Profile) error
	OpenWriter           func(s service.Selection) (io.Closer, error)
	VerifyLocal          func(ctx context.Context, p service.Profile, expected service.Identity) (service.Identity, error)
	StopLocal            func(ctx context.Context, p service.Profile, expected service.Identity) error
	Executable           func() (string, error)
	OriginRecords        func() ([]origins.Record, error)
	OriginBindingMatch   func([]byte) error
	TailscaleServeStatus func(ctx context.Context) ([]byte, error)
	EnvLookup            func(string) (string, bool)
	Environ              func() []string
	UserHomeDir          func() (string, error)
	UserConfigDir        func() (string, error)
	TempRoot             func() string
}

type cmdEnvKey struct{}

func withCmdEnv(ctx context.Context, env *cmdEnv) context.Context {
	if env == nil {
		return ctx
	}
	return context.WithValue(ctx, cmdEnvKey{}, env)
}

func envFrom(ctx context.Context) *cmdEnv {
	if ctx == nil {
		return nil
	}
	env, _ := ctx.Value(cmdEnvKey{}).(*cmdEnv)
	return env
}

func fsFor(ctx context.Context) cmdFS {
	if env := envFrom(ctx); env != nil && env.FS != nil {
		return env.FS
	}
	return osCmdFS{}
}

func stdinFor(ctx context.Context) io.Reader {
	if env := envFrom(ctx); env != nil && env.Stdin != nil {
		return env.Stdin
	}
	return os.Stdin
}

func envLookupFor(ctx context.Context) func(string) (string, bool) {
	if env := envFrom(ctx); env != nil && env.EnvLookup != nil {
		return env.EnvLookup
	}
	return os.LookupEnv
}

func environFor(ctx context.Context) []string {
	if env := envFrom(ctx); env != nil && env.Environ != nil {
		return env.Environ()
	}
	return os.Environ()
}

func userConfigDirFor(ctx context.Context) func() (string, error) {
	if env := envFrom(ctx); env != nil && env.UserConfigDir != nil {
		return env.UserConfigDir
	}
	return os.UserConfigDir
}

func tempDirFor(ctx context.Context) string {
	if env := envFrom(ctx); env != nil && env.TempRoot != nil {
		return env.TempRoot()
	}
	return os.TempDir()
}

func openCallerState(ctx context.Context, root string, readOnly bool) (callerState, error) {
	if env := envFrom(ctx); env != nil && env.OpenState != nil {
		return env.OpenState(root, readOnly)
	}
	var (
		s *clientstate.Store
		e error
	)
	if readOnly {
		s, e = clientstate.OpenReadOnly(root)
	} else {
		s, e = clientstate.New(root)
	}
	if e != nil {
		return nil, e
	}
	return osCallerState{Store: s}, nil
}

func loadCredentialCtx(ctx context.Context, path string) (client.Credential, error) {
	if env := envFrom(ctx); env != nil && env.LoadCredential != nil {
		return env.LoadCredential(path)
	}
	return client.LoadCredential(path)
}

func saveCredentialCtx(ctx context.Context, path string, c client.Credential) error {
	if env := envFrom(ctx); env != nil && env.SaveCredential != nil {
		return env.SaveCredential(path, c)
	}
	return client.SaveCredential(path, c)
}

func newClientCtx(ctx context.Context, endpoint, profile string, c client.Credential) (*client.Client, error) {
	if env := envFrom(ctx); env != nil && env.Transport != nil {
		if rt := env.Transport(endpoint); rt != nil {
			return client.New(endpoint, profile, c, client.WithTransport(rt))
		}
	}
	return client.New(endpoint, profile, c)
}

func transportFor(ctx context.Context, origin string) http.RoundTripper {
	if env := envFrom(ctx); env != nil && env.Transport != nil {
		return env.Transport(origin)
	}
	return nil
}

func runCommandCtx(ctx context.Context, dir string, env []string, stdin io.Reader, name string, args ...string) cmdExecResult {
	if ce := envFrom(ctx); ce != nil && ce.RunCommand != nil {
		return ce.RunCommand(ctx, dir, env, stdin, name, args...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	cmd.Stdin = stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		} else {
			code = -1
		}
	}
	return cmdExecResult{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), ExitCode: code, Err: err}
}

func realpathCtx(ctx context.Context, path string) (string, error) {
	if env := envFrom(ctx); env != nil && env.Realpath != nil {
		return env.Realpath(path)
	}
	return gitRealpath(path)
}

func authoringDigestCtx(ctx context.Context, root string) (string, error) {
	if env := envFrom(ctx); env != nil && env.AuthoringDigest != nil {
		return env.AuthoringDigest(ctx, root)
	}
	return importer.AuthoringDigest(ctx, root)
}

func initProfileCtx(ctx context.Context, s service.Selection) (service.Profile, error) {
	if env := envFrom(ctx); env != nil && env.InitProfile != nil {
		return env.InitProfile(s)
	}
	return service.Initialize(s)
}

func loadProfileCtx(ctx context.Context, s service.Selection) (service.Profile, error) {
	if env := envFrom(ctx); env != nil && env.LoadProfile != nil {
		return env.LoadProfile(s)
	}
	return service.Load(s)
}

func readDiscoveryCtx(ctx context.Context, p service.Profile) (service.Identity, error) {
	if env := envFrom(ctx); env != nil && env.ReadDiscovery != nil {
		return env.ReadDiscovery(p)
	}
	return service.ReadDiscovery(p)
}

func readDiscoveryProcCtx(ctx context.Context, p service.Profile, pid int) (service.Identity, error) {
	if env := envFrom(ctx); env != nil && env.ReadDiscoveryProc != nil {
		return env.ReadDiscoveryProc(p, pid)
	}
	return service.ReadDiscoveryForProcess(p, pid)
}

func waitStoppedCtx(ctx context.Context, p service.Profile) error {
	if env := envFrom(ctx); env != nil && env.WaitStopped != nil {
		return env.WaitStopped(ctx, p)
	}
	return service.WaitStopped(ctx, p)
}

func openWriterCtx(ctx context.Context, s service.Selection) (io.Closer, error) {
	if env := envFrom(ctx); env != nil {
		if env.OpenWriter != nil {
			return env.OpenWriter(s)
		}
		if s.FS == nil && env.ServiceFS != nil {
			s.FS = env.ServiceFS
		}
	}
	return service.OpenWriter(s)
}

func verifyLocalCtx(ctx context.Context, p service.Profile, expected service.Identity) (service.Identity, error) {
	if env := envFrom(ctx); env != nil && env.VerifyLocal != nil {
		return env.VerifyLocal(ctx, p, expected)
	}
	return localcontrol.Verify(ctx, p, expected)
}

func stopLocalCtx(ctx context.Context, p service.Profile, expected service.Identity) error {
	if env := envFrom(ctx); env != nil && env.StopLocal != nil {
		return env.StopLocal(ctx, p, expected)
	}
	return localcontrol.Stop(ctx, p, expected)
}

func bootstrapPairingsCtx(ctx context.Context, p service.Profile, id service.Identity) ([]domain.Pairing, error) {
	if env := envFrom(ctx); env != nil && env.BootstrapPairings != nil {
		return env.BootstrapPairings(ctx, p, id)
	}
	return localcontrol.BootstrapPairings(ctx, p, id)
}

func bootstrapDecisionCtx(ctx context.Context, p service.Profile, id service.Identity, d domain.PairingDecision) (domain.Pairing, error) {
	if env := envFrom(ctx); env != nil && env.BootstrapDecision != nil {
		return env.BootstrapDecision(ctx, p, id, d)
	}
	return localcontrol.BootstrapDecision(ctx, p, id, d)
}
