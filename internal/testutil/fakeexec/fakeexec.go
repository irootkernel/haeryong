// Package fakeexec provides an offline, race-safe injectable command-runner
// double for simulating git, codex, launchctl, and streaming child processes
// without spawning OS subprocesses.
package fakeexec

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

// CommandSpec describes a subprocess invocation.
type CommandSpec struct {
	Name    string
	Args    []string
	Dir     string
	Env     []string
	Stdin   io.Reader
	Setpgid bool
}

// CommandResult captures stdout, stderr, and exit status from a completed command.
type CommandResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// Process represents a running streaming subprocess.
type Process interface {
	Stdout() io.ReadCloser
	Stderr() io.ReadCloser
	Stdin() io.WriteCloser
	Wait() error
	Kill() error
	PID() int
}

// Runner executes synchronous or streaming subprocesses.
type Runner interface {
	Run(ctx context.Context, spec CommandSpec) (CommandResult, error)
	Start(ctx context.Context, spec CommandSpec) (Process, error)
}

// ExitError models a non-zero process exit or signal termination without
// requiring a real *os.ProcessState.
type ExitError struct {
	ExitCode int
	Stderr   []byte
	Signaled bool
	Err      error
}

func (e *ExitError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	if e.Signaled {
		return fmt.Sprintf("process killed by signal (exit %d)", e.ExitCode)
	}
	return fmt.Sprintf("exit status %d", e.ExitCode)
}

func (e *ExitError) Unwrap() error { return e.Err }

// Exited reports whether the process exited normally (not killed by a signal).
func (e *ExitError) Exited() bool { return !e.Signaled }

// Code returns the exit status code.
func (e *ExitError) Code() int { return e.ExitCode }

// Handler produces a canned CommandResult for FakeRunner.Run.
type Handler func(ctx context.Context, spec CommandSpec) (CommandResult, error)

// StartHandler produces a fake Process for FakeRunner.Start.
type StartHandler func(ctx context.Context, spec CommandSpec) (Process, error)

// RecordedCall records a single invocation observed by FakeRunner.
type RecordedCall struct {
	Mode string // "run" or "start"
	Spec CommandSpec
}

type runRule struct {
	match   func(CommandSpec) bool
	handler Handler
}

type startRule struct {
	match   func(CommandSpec) bool
	handler StartHandler
}

// FakeRunner is a race-safe in-memory Runner double that never spawns OS processes.
type FakeRunner struct {
	mu           sync.Mutex
	runRules     []runRule
	startRules   []startRule
	defaultRun   Handler
	defaultStart StartHandler
	calls        []RecordedCall
	nextPID      atomic.Int64
}

var _ Runner = (*FakeRunner)(nil)

// NewFakeRunner constructs an empty FakeRunner.
func NewFakeRunner() *FakeRunner {
	r := &FakeRunner{}
	r.nextPID.Store(10000)
	return r
}

// On registers a matcher and handler for Run (and as a fallback for Start).
// The first matching rule wins.
func (r *FakeRunner) On(match func(CommandSpec) bool, handler Handler) *FakeRunner {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runRules = append(r.runRules, runRule{match: match, handler: handler})
	return r
}

// OnCommand registers a canned result when spec.Name (or its basename) equals
// name and spec.Args starts with argsPrefix.
func (r *FakeRunner) OnCommand(name string, argsPrefix []string, result CommandResult, err error) *FakeRunner {
	prefix := append([]string(nil), argsPrefix...)
	resCopy := CommandResult{
		Stdout:   append([]byte(nil), result.Stdout...),
		Stderr:   append([]byte(nil), result.Stderr...),
		ExitCode: result.ExitCode,
	}
	return r.On(func(spec CommandSpec) bool {
		if spec.Name != name && filepath.Base(spec.Name) != name {
			return false
		}
		if len(spec.Args) < len(prefix) {
			return false
		}
		for i, want := range prefix {
			if spec.Args[i] != want {
				return false
			}
		}
		return true
	}, func(ctx context.Context, _ CommandSpec) (CommandResult, error) {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return CommandResult{}, ctxErr
		}
		out := CommandResult{
			Stdout:   append([]byte(nil), resCopy.Stdout...),
			Stderr:   append([]byte(nil), resCopy.Stderr...),
			ExitCode: resCopy.ExitCode,
		}
		if err != nil {
			return out, err
		}
		if out.ExitCode != 0 {
			return out, &ExitError{ExitCode: out.ExitCode, Stderr: out.Stderr}
		}
		return out, nil
	})
}

// OnStart registers a matcher and handler for streaming Start invocations.
func (r *FakeRunner) OnStart(match func(CommandSpec) bool, handler StartHandler) *FakeRunner {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.startRules = append(r.startRules, startRule{match: match, handler: handler})
	return r
}

// SetDefault installs a fallback handler for unmatched Run calls.
func (r *FakeRunner) SetDefault(handler Handler) *FakeRunner {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.defaultRun = handler
	return r
}

// SetDefaultStart installs a fallback handler for unmatched Start calls.
func (r *FakeRunner) SetDefaultStart(handler StartHandler) *FakeRunner {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.defaultStart = handler
	return r
}

func cloneSpec(spec CommandSpec) CommandSpec {
	return CommandSpec{
		Name:    spec.Name,
		Args:    append([]string(nil), spec.Args...),
		Dir:     spec.Dir,
		Env:     append([]string(nil), spec.Env...),
		Stdin:   spec.Stdin,
		Setpgid: spec.Setpgid,
	}
}

// Run records the invocation and dispatches to the first matching rule.
func (r *FakeRunner) Run(ctx context.Context, spec CommandSpec) (CommandResult, error) {
	if err := ctx.Err(); err != nil {
		return CommandResult{}, err
	}
	copied := cloneSpec(spec)
	r.mu.Lock()
	r.calls = append(r.calls, RecordedCall{Mode: "run", Spec: copied})
	var handler Handler
	for _, rule := range r.runRules {
		if rule.match != nil && rule.match(copied) {
			handler = rule.handler
			break
		}
	}
	if handler == nil {
		handler = r.defaultRun
	}
	r.mu.Unlock()

	if handler == nil {
		return CommandResult{}, fmt.Errorf("fakeexec: unexpected command %q %v", spec.Name, spec.Args)
	}
	return handler(ctx, copied)
}

// Start records the invocation and dispatches to the first matching Start rule,
// falling back to a matching Run rule wrapped in a static in-memory Process.
func (r *FakeRunner) Start(ctx context.Context, spec CommandSpec) (Process, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	copied := cloneSpec(spec)
	r.mu.Lock()
	r.calls = append(r.calls, RecordedCall{Mode: "start", Spec: copied})
	var startHandler StartHandler
	for _, rule := range r.startRules {
		if rule.match != nil && rule.match(copied) {
			startHandler = rule.handler
			break
		}
	}
	if startHandler == nil {
		startHandler = r.defaultStart
	}
	var runHandler Handler
	if startHandler == nil {
		for _, rule := range r.runRules {
			if rule.match != nil && rule.match(copied) {
				runHandler = rule.handler
				break
			}
		}
		if runHandler == nil {
			runHandler = r.defaultRun
		}
	}
	r.mu.Unlock()

	if startHandler != nil {
		return startHandler(ctx, copied)
	}
	if runHandler != nil {
		res, err := runHandler(ctx, copied)
		pid := int(r.nextPID.Add(1))
		return StaticProcess(pid, res, err), nil
	}
	return nil, fmt.Errorf("fakeexec: unexpected start %q %v", spec.Name, spec.Args)
}

// Calls returns a defensive snapshot of all recorded invocations.
func (r *FakeRunner) Calls() []RecordedCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]RecordedCall, len(r.calls))
	for i, c := range r.calls {
		out[i] = RecordedCall{Mode: c.Mode, Spec: cloneSpec(c.Spec)}
	}
	return out
}

// CallCount returns the number of recorded invocations.
func (r *FakeRunner) CallCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

// Reset clears recorded invocations while preserving configured rules.
func (r *FakeRunner) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = nil
}

// EnvValue looks up the last occurrence of key in spec.Env ("KEY=VALUE").
func EnvValue(spec CommandSpec, key string) (string, bool) {
	prefix := key + "="
	found := false
	val := ""
	for _, entry := range spec.Env {
		if strings.HasPrefix(entry, prefix) {
			val = strings.TrimPrefix(entry, prefix)
			found = true
		}
	}
	return val, found
}

// StaticProcess constructs an in-memory Process returning fixed stdout/stderr
// bytes and wait error without spawning a goroutine or OS process.
func StaticProcess(pid int, result CommandResult, waitErr error) Process {
	if waitErr == nil && result.ExitCode != 0 {
		waitErr = &ExitError{ExitCode: result.ExitCode, Stderr: result.Stderr}
	}
	return &staticProcess{
		pid:     pid,
		stdout:  io.NopCloser(bytes.NewReader(append([]byte(nil), result.Stdout...))),
		stderr:  io.NopCloser(bytes.NewReader(append([]byte(nil), result.Stderr...))),
		stdin:   nopWriteCloser{},
		waitErr: waitErr,
	}
}

type staticProcess struct {
	mu      sync.Mutex
	pid     int
	stdout  io.ReadCloser
	stderr  io.ReadCloser
	stdin   io.WriteCloser
	waitErr error
	killed  bool
}

func (p *staticProcess) Stdout() io.ReadCloser { return p.stdout }
func (p *staticProcess) Stderr() io.ReadCloser { return p.stderr }
func (p *staticProcess) Stdin() io.WriteCloser { return p.stdin }
func (p *staticProcess) PID() int              { return p.pid }

func (p *staticProcess) Kill() error {
	p.mu.Lock()
	p.killed = true
	p.mu.Unlock()
	_ = p.stdout.Close()
	_ = p.stderr.Close()
	return nil
}

func (p *staticProcess) Wait() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.killed && p.waitErr == nil {
		return &ExitError{ExitCode: -1, Signaled: true}
	}
	return p.waitErr
}

type nopWriteCloser struct{}

func (nopWriteCloser) Write(p []byte) (int, error) { return len(p), nil }
func (nopWriteCloser) Close() error                { return nil }

// FakeProcess is an interactive in-memory Process backed by io.Pipe for
// simulating streaming protocols (such as JSON-RPC over stdio) with zero OS
// subprocesses.
type FakeProcess struct {
	pid     int
	cancel  context.CancelFunc
	stdinR  *io.PipeReader
	stdinW  *io.PipeWriter
	stdoutR *io.PipeReader
	stdoutW *io.PipeWriter
	stderrR *io.PipeReader
	stderrW *io.PipeWriter
	done    chan struct{}

	mu      sync.Mutex
	killed  bool
	waitErr error
}

// NewFakeProcess launches fn in a goroutine wired to in-memory stdin/stdout/stderr
// pipes. Closing/cancelling via ctx or Kill() interrupts fn and closes pipes
// cleanly.
func NewFakeProcess(ctx context.Context, pid int, fn func(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer) error) *FakeProcess {
	if ctx == nil {
		ctx = context.Background()
	}
	childCtx, cancel := context.WithCancel(ctx)
	stdinR, stdinW := io.Pipe()
	stdoutR, stdoutW := io.Pipe()
	stderrR, stderrW := io.Pipe()

	fp := &FakeProcess{
		pid:     pid,
		cancel:  cancel,
		stdinR:  stdinR,
		stdinW:  stdinW,
		stdoutR: stdoutR,
		stdoutW: stdoutW,
		stderrR: stderrR,
		stderrW: stderrW,
		done:    make(chan struct{}),
	}

	stopAfter := context.AfterFunc(ctx, func() {
		_ = fp.Kill()
	})

	go func() {
		defer close(fp.done)
		defer cancel()
		var err error
		if fn != nil {
			err = fn(childCtx, stdinR, stdoutW, stderrW)
		}
		cancelled := !stopAfter()
		_ = stdoutW.Close()
		_ = stderrW.Close()
		_ = stdinR.Close()

		fp.mu.Lock()
		if fp.killed || cancelled {
			fp.waitErr = &ExitError{ExitCode: -1, Signaled: true}
		} else {
			fp.waitErr = err
		}
		fp.mu.Unlock()
	}()

	return fp
}

func (p *FakeProcess) Stdout() io.ReadCloser { return p.stdoutR }
func (p *FakeProcess) Stderr() io.ReadCloser { return p.stderrR }
func (p *FakeProcess) Stdin() io.WriteCloser { return p.stdinW }
func (p *FakeProcess) PID() int              { return p.pid }

// Kill simulates terminating the child process, cancelling its context and
// closing pipes so blocked reads/writes unblock immediately.
func (p *FakeProcess) Kill() error {
	p.mu.Lock()
	p.killed = true
	p.mu.Unlock()
	p.cancel()
	_ = p.stdinW.Close()
	_ = p.stdinR.CloseWithError(io.ErrClosedPipe)
	_ = p.stdoutW.CloseWithError(io.ErrClosedPipe)
	_ = p.stderrW.CloseWithError(io.ErrClosedPipe)
	return nil
}

// Wait blocks until the fake process goroutine completes and returns its exit error.
func (p *FakeProcess) Wait() error {
	<-p.done
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.waitErr
}
