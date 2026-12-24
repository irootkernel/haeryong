package dolgorae

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"haeryong.local/haeryong/internal/domain"
)

// Process abstracts a running Dolgorae child process for offline unit testing.
type Process interface {
	PID() int
	Wait() error
	Signal(sig os.Signal) error
	Kill() error
}

// Launcher abstracts spawning the Dolgorae binary and probing its version.
type Launcher interface {
	Start(ctx context.Context, binary string, args []string, env []string) (Process, error)
	Version(ctx context.Context, binary string, env []string) (string, error)
}

// FileSystem abstracts directory creation and binary reads for offline tests.
type FileSystem interface {
	MkdirAll(path string, perm os.FileMode) error
	Open(path string) (io.ReadCloser, error)
	Stat(path string) (os.FileInfo, error)
}

// Clock abstracts time and timers so tests never call time.Sleep.
type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

type realFS struct{}

func (realFS) MkdirAll(path string, perm os.FileMode) error {
	if err := os.MkdirAll(path, perm); err != nil {
		return err
	}
	return os.Chmod(path, perm)
}
func (realFS) Open(path string) (io.ReadCloser, error) { return os.Open(path) }
func (realFS) Stat(path string) (os.FileInfo, error)   { return os.Stat(path) }

type osProcess struct{ cmd *exec.Cmd }

func (p *osProcess) PID() int {
	if p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}
func (p *osProcess) Wait() error                { return p.cmd.Wait() }
func (p *osProcess) Signal(sig os.Signal) error { return p.cmd.Process.Signal(sig) }
func (p *osProcess) Kill() error                { return p.cmd.Process.Kill() }

type osLauncher struct{}

// KillOrphan sends SIGTERM to a stale surviving Dolgorae PID detected on the
// profile socket before starting a fresh owned instance (F7).
func (osLauncher) KillOrphan(pid int) error {
	if pid <= 1 {
		return nil
	}
	return syscall.Kill(pid, syscall.SIGTERM)
}

func (osLauncher) Start(_ context.Context, binary string, args []string, env []string) (Process, error) {
	cmd := exec.Command(binary, args...)
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &osProcess{cmd: cmd}, nil
}

func (osLauncher) Version(ctx context.Context, binary string, env []string) (string, error) {
	cmd := exec.CommandContext(ctx, binary, "--version")
	cmd.Env = env
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return strings.TrimSpace(buf.String()), nil
}

// SupervisorConfig configures Haeryong's single owned Dolgorae daemon instance.
type SupervisorConfig struct {
	BinaryPath      string
	ProfileDataDir  string
	HomeDir         string // defaults to <ProfileDataDir>/dolgorae/home
	SocketPath      string // defaults to <ProfileDataDir>/dolgorae/run/dolgorae.sock
	BaseEnv         []string
	HealthTimeout   time.Duration
	PollInterval    time.Duration
	ShutdownTimeout time.Duration
	Secrets         []string
}

// SupervisorStatus is a safe, secret-free snapshot of the owned Dolgorae instance.
type SupervisorStatus struct {
	Running         bool                          `json:"running"`
	Ready           bool                          `json:"ready"`
	Reconciled      bool                          `json:"reconciled"`
	PID             int                           `json:"pid,omitempty"`
	HomeDir         string                        `json:"home_dir"`
	SocketPath      string                        `json:"socket_path"`
	Binary          domain.DolgoraeBinaryIdentity `json:"binary"`
	OpenSessions    int                           `json:"open_sessions"`
	LastError       string                        `json:"last_error,omitempty"`
	RestartCount    int                           `json:"restart_count"`
	LastReconcileAt string                        `json:"last_reconcile_at,omitempty"`
}

// Supervisor owns exactly one Dolgorae child process inside the selected
// profile while AI is enabled (T-012-05-01, T-012-05-06).
type Supervisor struct {
	cfg      SupervisorConfig
	launcher Launcher
	fs       FileSystem
	clock    Clock
	client   *Client

	OnReconcile func(ctx context.Context, open []SessionSnapshot) error

	mu              sync.Mutex
	proc            Process
	waitDone        chan struct{}
	running         bool
	ready           bool
	reconciled      bool
	binary          domain.DolgoraeBinaryIdentity
	openSessions    int
	lastError       string
	restartCount    int
	lastReconcileAt string
	lastEnv         []string
	stopRequested   bool
}

// maxUnixSocketPathBytes stays safely below macOS's 104-byte sockaddr_un limit.
const maxUnixSocketPathBytes = 100

// defaultDolgoraeSocketPath keeps the socket inside ProfileDataDir when it fits
// under macOS's Unix domain socket limit, and falls back to a deterministic
// short directory under os.TempDir() (or /tmp) for deep profile paths.
func defaultDolgoraeSocketPath(profileDataDir string) string {
	candidate := filepath.Join(profileDataDir, "dolgorae", "run", "dolgorae.sock")
	if len(candidate) <= maxUnixSocketPathBytes {
		return candidate
	}
	sum := sha256.Sum256([]byte(filepath.Clean(profileDataDir)))
	tag := hex.EncodeToString(sum[:8])
	tmpCandidate := filepath.Join(os.TempDir(), "haeryong-dolgorae-"+tag, "d.sock")
	if len(tmpCandidate) <= maxUnixSocketPathBytes {
		return tmpCandidate
	}
	return filepath.Join("/tmp", "hd-"+tag, "d.sock")
}

// NewSupervisor creates a Supervisor wired with production OS defaults unless
// custom seams (Launcher, FileSystem, Clock, Client) are supplied.
func NewSupervisor(cfg SupervisorConfig, launcher Launcher, fs FileSystem, clock Clock, client *Client) *Supervisor {
	if cfg.HomeDir == "" && cfg.ProfileDataDir != "" {
		cfg.HomeDir = filepath.Join(cfg.ProfileDataDir, "dolgorae", "home")
	}
	if cfg.SocketPath == "" && cfg.ProfileDataDir != "" {
		cfg.SocketPath = defaultDolgoraeSocketPath(cfg.ProfileDataDir)
	}
	if cfg.HealthTimeout <= 0 {
		cfg.HealthTimeout = 10 * time.Second
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 25 * time.Millisecond
	}
	if cfg.ShutdownTimeout <= 0 {
		cfg.ShutdownTimeout = 5 * time.Second
	}
	if launcher == nil {
		launcher = osLauncher{}
	}
	if fs == nil {
		fs = realFS{}
	}
	if clock == nil {
		clock = realClock{}
	}
	if client == nil {
		client = NewUnixClient(cfg.SocketPath)
	}
	if len(cfg.Secrets) > 0 {
		client.Secrets = append([]string(nil), cfg.Secrets...)
	}
	return &Supervisor{
		cfg:      cfg,
		launcher: launcher,
		fs:       fs,
		clock:    clock,
		client:   client,
	}
}

// Client returns the HTTP/SSE /v2 client bound to the owned Dolgorae socket.
func (s *Supervisor) Client() *Client { return s.client }

// HomeDir returns the dedicated Dolgorae home directory inside the profile.
func (s *Supervisor) HomeDir() string { return s.cfg.HomeDir }

// SocketPath returns the dedicated Dolgorae Unix domain socket path.
func (s *Supervisor) SocketPath() string { return s.cfg.SocketPath }

// BinaryIdentity returns the recorded Dolgorae binary path, SHA-256, and version.
func (s *Supervisor) BinaryIdentity() domain.DolgoraeBinaryIdentity {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.binary
}

// LastEnv returns a copy of the scrubbed environment passed to the child process.
func (s *Supervisor) LastEnv() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.lastEnv...)
}

// Ready reports whether the owned instance is running, healthy, and reconciled.
func (s *Supervisor) Ready() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running && s.ready && s.reconciled
}

// Status returns a secret-free status snapshot.
func (s *Supervisor) Status() SupervisorStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	pid := 0
	if s.proc != nil {
		pid = s.proc.PID()
	}
	return SupervisorStatus{
		Running:         s.running,
		Ready:           s.ready,
		Reconciled:      s.reconciled,
		PID:             pid,
		HomeDir:         s.cfg.HomeDir,
		SocketPath:      s.cfg.SocketPath,
		Binary:          s.binary,
		OpenSessions:    s.openSessions,
		LastError:       s.lastError,
		RestartCount:    s.restartCount,
		LastReconcileAt: s.lastReconcileAt,
	}
}

// Start launches the single Dolgorae child process, waits for /v2/health, and
// reconciles open sessions before marking the supervisor ready to admit work.
func (s *Supervisor) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil
	}
	s.stopRequested = false
	s.ready = false
	s.reconciled = false
	s.lastError = ""
	s.mu.Unlock()

	if strings.TrimSpace(s.cfg.BinaryPath) == "" {
		return s.failStart(errors.New("dolgorae binary path is not configured"))
	}
	if s.cfg.HomeDir == "" || s.cfg.SocketPath == "" {
		return s.failStart(errors.New("dolgorae home directory and socket path are required"))
	}
	if err := s.fs.MkdirAll(s.cfg.HomeDir, 0o700); err != nil {
		return s.failStart(fmt.Errorf("create dolgorae home: %w", err))
	}
	if err := s.fs.MkdirAll(filepath.Dir(s.cfg.SocketPath), 0o700); err != nil {
		return s.failStart(fmt.Errorf("create dolgorae run dir: %w", err))
	}

	digest, err := s.hashBinary(s.cfg.BinaryPath)
	if err != nil {
		return s.failStart(fmt.Errorf("digest dolgorae binary: %w", err))
	}

	baseEnv := s.cfg.BaseEnv
	if baseEnv == nil {
		baseEnv = os.Environ()
	}
	childEnv := ScrubbedEnv(baseEnv, s.cfg.HomeDir, s.cfg.SocketPath)

	version, err := s.launcher.Version(ctx, s.cfg.BinaryPath, childEnv)
	if err != nil {
		return s.failStart(fmt.Errorf("probe dolgorae version: %w", err))
	}

	args := []string{
		"--home", s.cfg.HomeDir,
		"--socket", s.cfg.SocketPath,
		"serve",
	}
	// If an orphaned Dolgorae survived an earlier SIGKILLed Haeryong on this
	// profile socket, request graceful SIGTERM before spawning a fresh owner (F7).
	if stale, err := s.client.Health(ctx); err == nil && stale.PID > 1 {
		if killer, ok := s.launcher.(interface{ KillOrphan(pid int) error }); ok {
			_ = killer.KillOrphan(stale.PID)
			deadline := s.clock.Now().Add(s.cfg.ShutdownTimeout)
			for s.clock.Now().Before(deadline) {
				if _, err := s.client.Health(ctx); err != nil {
					break
				}
				select {
				case <-ctx.Done():
					return s.failStart(ctx.Err())
				case <-s.clock.After(s.cfg.PollInterval):
				}
			}
		}
	}
	proc, err := s.launcher.Start(ctx, s.cfg.BinaryPath, args, childEnv)
	if err != nil {
		return s.failStart(fmt.Errorf("start dolgorae: %w", err))
	}

	waitDone := make(chan struct{})
	s.mu.Lock()
	if s.binary.Path != "" {
		s.restartCount++
	}
	s.proc = proc
	s.waitDone = waitDone
	s.running = true
	s.lastEnv = append([]string(nil), childEnv...)
	s.binary = domain.DolgoraeBinaryIdentity{
		Path:      s.cfg.BinaryPath,
		SHA256:    digest,
		Version:   version,
		Qualified: digest != "" && version != "",
	}
	s.mu.Unlock()

	go func() {
		waitErr := proc.Wait()
		s.mu.Lock()
		if s.proc == proc {
			s.running = false
			s.ready = false
			s.reconciled = false
			if !s.stopRequested && waitErr != nil {
				s.lastError = RedactSecrets(waitErr.Error(), s.cfg.Secrets)
			}
			s.proc = nil
		}
		s.mu.Unlock()
		close(waitDone)
	}()

	if err := s.waitHealthy(ctx, proc.PID()); err != nil {
		_ = s.Stop(context.WithoutCancel(ctx))
		return s.failStart(err)
	}
	if err := s.ReconcileOpenSessions(ctx); err != nil {
		_ = s.Stop(context.WithoutCancel(ctx))
		return s.failStart(err)
	}
	return nil
}

// ReconcileOpenSessions lists open Dolgorae sessions after start or restart and
// invokes OnReconcile before marking the supervisor ready to admit new work.
func (s *Supervisor) ReconcileOpenSessions(ctx context.Context) error {
	sessions, err := s.client.ListSessions(ctx, "", "")
	if err != nil {
		s.mu.Lock()
		s.reconciled = false
		s.lastError = RedactSecrets(err.Error(), s.cfg.Secrets)
		s.mu.Unlock()
		return fmt.Errorf("reconcile open dolgorae sessions: %w", err)
	}
	var open []SessionSnapshot
	for _, snap := range sessions {
		if snap.Status == "active" || snap.Status == "idle" {
			open = append(open, snap)
		}
	}
	if s.OnReconcile != nil {
		if err := s.OnReconcile(ctx, open); err != nil {
			s.mu.Lock()
			s.reconciled = false
			s.lastError = RedactSecrets(err.Error(), s.cfg.Secrets)
			s.mu.Unlock()
			return fmt.Errorf("reconcile callback failed: %w", err)
		}
	}
	s.mu.Lock()
	s.openSessions = len(open)
	s.reconciled = true
	s.lastReconcileAt = s.clock.Now().UTC().Format(time.RFC3339Nano)
	s.mu.Unlock()
	return nil
}

// Stop cleanly terminates the owned Dolgorae child process (SIGTERM then SIGKILL
// if it does not exit within ShutdownTimeout).
func (s *Supervisor) Stop(ctx context.Context) error {
	s.mu.Lock()
	s.stopRequested = true
	proc := s.proc
	waitDone := s.waitDone
	if proc == nil {
		s.running = false
		s.ready = false
		s.reconciled = false
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	_ = proc.Signal(syscall.SIGTERM)

	deadline := s.cfg.ShutdownTimeout
	if deadline <= 0 {
		deadline = 5 * time.Second
	}
	select {
	case <-waitDone:
		return nil
	default:
	}

	select {
	case <-waitDone:
		return nil
	case <-s.clock.After(deadline):
		_ = proc.Kill()
	case <-ctx.Done():
		_ = proc.Kill()
	}

	select {
	case <-waitDone:
		return nil
	default:
	}

	select {
	case <-waitDone:
		return nil
	case <-s.clock.After(1 * time.Second):
		return errors.New("dolgorae child process did not exit after SIGKILL")
	}
}

func (s *Supervisor) waitHealthy(ctx context.Context, expectedPID int) error {
	deadline := s.clock.Now().Add(s.cfg.HealthTimeout)
	var lastErr error
	for {
		health, err := s.client.Health(ctx)
		if err == nil && health.Status == "ok" {
			// Reject a mismatched PID so a surviving orphan Dolgorae from an
			// earlier SIGKILLed Haeryong is never accepted as owned (F7).
			if expectedPID > 0 && health.PID > 0 && health.PID != expectedPID {
				return fmt.Errorf("dolgorae health PID mismatch: expected owned pid %d, got %d (possible orphan daemon)", expectedPID, health.PID)
			}
			s.mu.Lock()
			s.ready = true
			if health.Version != "" && s.binary.Version == "" {
				s.binary.Version = health.Version
			}
			s.mu.Unlock()
			return nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("unexpected health status %q", health.Status)
		}
		s.mu.Lock()
		running := s.running
		s.mu.Unlock()
		if !running {
			return fmt.Errorf("dolgorae exited before becoming healthy: %w", lastErr)
		}
		if !s.clock.Now().Before(deadline) {
			return fmt.Errorf("dolgorae health check timed out: %w", lastErr)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.clock.After(s.cfg.PollInterval):
		}
	}
}

func (s *Supervisor) hashBinary(path string) (string, error) {
	rc, err := s.fs.Open(path)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	h := sha256.New()
	if _, err := io.Copy(h, rc); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (s *Supervisor) failStart(err error) error {
	msg := RedactSecrets(err.Error(), s.cfg.Secrets)
	s.mu.Lock()
	s.ready = false
	s.reconciled = false
	s.lastError = msg
	s.mu.Unlock()
	return errors.New(msg)
}
