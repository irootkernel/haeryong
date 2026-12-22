package codex

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/adapters/content/staging"
	"haeryong.local/haeryong/internal/testutil/fakeexec"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

// memDirFS adapts memfs.MemFS to staging.DirectoryFS for in-memory generation archive capture.
type memStagingRoot struct {
	fs  *memfs.MemFS
	dir string
}

func (r memStagingRoot) join(name string) string {
	if name == "." || name == "" {
		return r.dir
	}
	return path.Join(r.dir, filepath.ToSlash(name))
}
func (r memStagingRoot) Open(name string) (staging.DirectoryFile, error) {
	return r.fs.Open(r.join(name))
}
func (r memStagingRoot) Stat(name string) (fs.FileInfo, error)  { return r.fs.Stat(r.join(name)) }
func (r memStagingRoot) Lstat(name string) (fs.FileInfo, error) { return r.fs.Lstat(r.join(name)) }
func (r memStagingRoot) Readlink(name string) (string, error)   { return r.fs.Readlink(r.join(name)) }
func (r memStagingRoot) Close() error                           { return nil }

type memStagingFS struct {
	fs *memfs.MemFS
}

func (d memStagingFS) Lstat(name string) (fs.FileInfo, error) { return d.fs.Lstat(name) }
func (d memStagingFS) OpenRoot(name string) (staging.DirectoryRoot, error) {
	return memStagingRoot{fs: d.fs, dir: name}, nil
}
func (d memStagingFS) SameFile(a, b fs.FileInfo) bool { return d.fs.SameFile(a, b) }

// memScratchFS adapts memfs.MemFS to ScratchFS with zero real disk I/O.
type memScratchFS struct {
	fs *memfs.MemFS
}

func newMemScratchFS(root string) *memScratchFS {
	fsys := memfs.New()
	Expect(fsys.MkdirAll(root, 0700)).To(Succeed())
	Expect(fsys.Chmod(root, 0700)).To(Succeed())
	return &memScratchFS{fs: fsys}
}

func (m *memScratchFS) CreateTemp(dir, pattern string) (ScratchFile, error) {
	return m.fs.CreateTemp(dir, pattern)
}
func (m *memScratchFS) Open(name string) (ScratchFile, error) { return m.fs.Open(name) }
func (m *memScratchFS) OpenFile(name string, flag int, perm fs.FileMode) (ScratchFile, error) {
	return m.fs.OpenFile(name, flag, perm)
}
func (m *memScratchFS) Lstat(name string) (fs.FileInfo, error) { return m.fs.Lstat(name) }
func (m *memScratchFS) EvalSymlinks(p string) (string, error) {
	if _, err := m.fs.Lstat(p); err != nil {
		return "", err
	}
	return path.Clean(filepath.ToSlash(p)), nil
}
func (m *memScratchFS) Mkdir(name string, perm fs.FileMode) error { return m.fs.Mkdir(name, perm) }
func (m *memScratchFS) MkdirAll(name string, perm fs.FileMode) error {
	return m.fs.MkdirAll(name, perm)
}
func (m *memScratchFS) ReadDir(name string) ([]fs.DirEntry, error) { return m.fs.ReadDir(name) }
func (m *memScratchFS) Remove(name string) error                   { return m.fs.Remove(name) }
func (m *memScratchFS) SameFile(a, b fs.FileInfo) bool             { return m.fs.SameFile(a, b) }
func (m *memScratchFS) DirectoryFS() staging.DirectoryFS           { return memStagingFS{fs: m.fs} }

// scriptedTraceEntry records one JSON-RPC request observed by the in-memory codex double.
type scriptedTraceEntry struct {
	Method    string `json:"method"`
	PID       int    `json:"pid"`
	ItemsView string `json:"items_view,omitempty"`
	View      string `json:"view,omitempty"`
}

type scriptedProc struct {
	inner    *fakeexec.FakeProcess
	cancel   context.CancelFunc
	exited   atomic.Bool
	exitCode atomic.Int32
	doneCh   chan struct{}
	cwd      atomic.Value // string
	killedBy atomic.Int32
	waitOnce sync.Once
	waitErr  error
}

func (p *scriptedProc) Stdin() io.WriteCloser { return p.inner.Stdin() }
func (p *scriptedProc) Stdout() io.ReadCloser { return p.inner.Stdout() }
func (p *scriptedProc) PID() int              { return p.inner.PID() }
func (p *scriptedProc) ExitCode() (int, bool) {
	if !p.exited.Load() {
		return 0, false
	}
	return int(p.exitCode.Load()), true
}
func (p *scriptedProc) Wait() error {
	p.waitOnce.Do(func() {
		err := p.inner.Wait()
		<-p.doneCh
		if p.killedBy.Load() != 0 {
			err = nil
		}
		p.waitErr = err
	})
	return p.waitErr
}

// scriptedCodexRunner is an offline, race-safe in-memory ProcessRunner double
// that implements all protocol, generation, question, and fault scenarios
// without spawning OS subprocesses or touching disk.
// Test-only in-memory signal identifiers matched by fakeexec.FakeProcess
// (no real OS processes or signals are ever dispatched in unit/integration tests).
const (
	sigGraceful = syscall.Signal(15)
	sigForce    = syscall.Signal(9)
)

type scriptedCodexRunner struct {
	mode          string
	directoryMode bool
	questionMode  bool
	version       string
	root          string
	fsys          *memfs.MemFS

	mu            sync.Mutex
	nextPID       int
	procs         map[int]*scriptedProc
	traces        []scriptedTraceEntry
	denied        bool
	completeFlag  bool
	lateWritten   bool
	wholeChecked  string
	startCount    int
	failAssertion error
	blockedOnce   sync.Once
	blockedCh     chan struct{}
}

func newScriptedRunner(mode, root string, fsys *memfs.MemFS) *scriptedCodexRunner {
	return &scriptedCodexRunner{
		mode:      mode,
		version:   Version,
		root:      root,
		fsys:      fsys,
		nextPID:   6000,
		procs:     map[int]*scriptedProc{},
		blockedCh: make(chan struct{}),
	}
}

func (r *scriptedCodexRunner) signalBlocked() {
	r.blockedOnce.Do(func() {
		close(r.blockedCh)
	})
}

func (r *scriptedCodexRunner) setComplete() {
	r.mu.Lock()
	r.completeFlag = true
	r.mu.Unlock()
}

func (r *scriptedCodexRunner) isComplete() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.completeFlag
}

func (r *scriptedCodexRunner) isLateWritten() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lateWritten
}

func (r *scriptedCodexRunner) recordTrace(e scriptedTraceEntry) {
	r.mu.Lock()
	r.traces = append(r.traces, e)
	r.mu.Unlock()
}

func (r *scriptedCodexRunner) traceSnapshot() []scriptedTraceEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]scriptedTraceEntry(nil), r.traces...)
}

func (r *scriptedCodexRunner) startedCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.startCount
}

func (r *scriptedCodexRunner) Run(_ context.Context, spec ProcessSpec) ([]byte, error) {
	if len(spec.Args) == 1 && spec.Args[0] == "--version" {
		return []byte("codex-cli " + r.version + "\n"), nil
	}
	return nil, fmt.Errorf("unexpected run: %v", spec.Args)
}

func (r *scriptedCodexRunner) Observe(pid int) (*int, *int, bool) {
	pgid := pid
	uid := os.Geteuid()
	return &pgid, &uid, true
}

func (r *scriptedCodexRunner) GroupStopped(group int) (bool, error) {
	r.mu.Lock()
	p := r.procs[group]
	r.mu.Unlock()
	if p == nil {
		return true, nil
	}
	select {
	case <-p.doneCh:
		return true, nil
	default:
		return false, nil
	}
}

func (r *scriptedCodexRunner) Signal(pid int, sig syscall.Signal) error {
	target := pid
	if target < 0 {
		target = -target
	}
	r.mu.Lock()
	p := r.procs[target]
	r.mu.Unlock()
	if p == nil {
		return syscall.ESRCH
	}
	select {
	case <-p.doneCh:
		return syscall.ESRCH
	default:
	}

	if r.directoryMode && r.mode == "late_writer" && sig == sigGraceful {
		if cwd, ok := p.cwd.Load().(string); ok && cwd != "" {
			_ = r.fsys.WriteBytes(path.Join(cwd, "result", "drained.txt"), []byte("late owned writer drained"), 0600)
			r.mu.Lock()
			r.lateWritten = true
			r.mu.Unlock()
		}
		p.exited.Store(true)
		p.exitCode.Store(0)
		p.cancel()
		_ = p.inner.Kill()
		return nil
	}

	if r.mode == "cleanup" && sig == sigGraceful {
		// Ignore graceful TERM; remain alive until force KILL arrives.
		return nil
	}

	p.killedBy.Store(int32(sig))
	p.cancel()
	_ = p.inner.Kill()
	return nil
}

func sendFragmented(w io.Writer, value any) {
	raw, _ := json.Marshal(value)
	encoded := append(raw, '\n')
	for start := 0; start < len(encoded); start += 7 {
		end := start + 7
		if end > len(encoded) {
			end = len(encoded)
		}
		_, _ = w.Write(encoded[start:end])
	}
}

func (r *scriptedCodexRunner) Start(ctx context.Context, spec ProcessSpec) (Process, error) {
	if r.mode == "env" {
		for _, entry := range spec.Env {
			k, _, _ := strings.Cut(entry, "=")
			switch k {
			case "OPENAI_API_KEY", "CODEX_API_KEY", "OPENAI_ADMIN_KEY", "AZURE_OPENAI_API_KEY", "OPENAI_BASE_URL":
				return nil, fmt.Errorf("leaked credential override env var %s", k)
			}
		}
	}

	r.mu.Lock()
	r.nextPID++
	pid := r.nextPID
	r.startCount++
	r.mu.Unlock()

	procCtx, cancel := context.WithCancel(context.Background())
	doneCh := make(chan struct{})
	sp := &scriptedProc{cancel: cancel, doneCh: doneCh}

	fp := fakeexec.NewFakeProcess(procCtx, pid, func(pctx context.Context, stdin io.Reader, stdout, _ io.Writer) error {
		defer close(doneCh)
		if r.directoryMode {
			return r.runDirectoryLoop(pctx, pid, sp, stdin, stdout)
		}
		return r.runStandardLoop(pctx, pid, sp, stdin, stdout, spec.Stderr)
	})
	sp.inner = fp

	r.mu.Lock()
	r.procs[pid] = sp
	r.mu.Unlock()
	return sp, nil
}

func (r *scriptedCodexRunner) standardTerminal(status string) map[string]any {
	var errObj any
	if status == "failed" {
		code := "usageLimitExceeded"
		if r.mode == "backend_auth" {
			code = "unauthorized"
		}
		errObj = map[string]any{"codexErrorInfo": code}
	}
	var phase any = "final_answer"
	if r.mode == "unknown_phase" {
		phase = nil
	}
	return map[string]any{
		"id":     "turn",
		"status": status,
		"error":  errObj,
		"items": []map[string]any{
			{"type": "reasoning", "summary": []string{"PRIVATE_REASONING"}},
			{"type": "agentMessage", "phase": "commentary", "text": "NOT_FINAL"},
			{"type": "agentMessage", "phase": phase, "text": "Grounded final answer"},
		},
	}
}

func (r *scriptedCodexRunner) runStandardLoop(ctx context.Context, pid int, sp *scriptedProc, stdin io.Reader, stdout io.Writer, stderr io.Writer) error {
	reader := bufio.NewReaderSize(stdin, 1024*1024)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) == 0 && err != nil {
			break
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params map[string]any  `json:"params"`
		}
		if json.Unmarshal(bytes.TrimSpace(line), &req) != nil {
			if err != nil {
				break
			}
			continue
		}
		method := req.Method
		itemsView, _ := req.Params["itemsView"].(string)
		r.recordTrace(scriptedTraceEntry{Method: method, PID: pid, ItemsView: itemsView})

		if method == "initialize" && r.mode == "initialize_error" {
			if stderr != nil {
				_, _ = io.WriteString(stderr, "WARNING: PATH alias permission denied\nError: operation not permitted during controlled setup\n")
			}
			sendFragmented(stdout, map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32603}})
			continue
		}

		result := map[string]any{}
		switch method {
		case "initialize":
			result = map[string]any{"userAgent": "codex", "codexHome": "PRIVATE_PATH", "platformFamily": "unix", "platformOs": "macos"}
			if r.mode == "server_request" {
				sendFragmented(stdout, map[string]any{"jsonrpc": "2.0", "id": "unsolicited", "method": "permission/request", "params": map[string]any{}})
				replyLine, rerr := reader.ReadBytes('\n')
				if rerr == nil {
					var denied struct {
						Error struct {
							Code int `json:"code"`
						} `json:"error"`
					}
					if json.Unmarshal(replyLine, &denied) == nil && denied.Error.Code == -32601 {
						r.mu.Lock()
						r.denied = true
						r.mu.Unlock()
					}
				}
			}
		case "initialized":
			if r.mode == "ignore_pipe" {
				r.signalBlocked()
				<-ctx.Done()
				return ctx.Err()
			}
			continue
		case "account/read":
			if r.mode == "stalled" {
				r.signalBlocked()
				<-ctx.Done()
				return ctx.Err()
			}
			acctType := "chatgpt"
			if r.mode == "api_key" {
				acctType = "apiKey"
			}
			var reqAuth any = true
			if r.mode == "auth_not_required" {
				reqAuth = false
			} else if r.mode == "auth_unknown" {
				reqAuth = nil
			}
			result = map[string]any{
				"account":            map[string]any{"type": acctType, "email": "PRIVATE_EMAIL", "planType": "pro"},
				"requiresOpenaiAuth": reqAuth,
			}
		case "config/read":
			cwdVal, _ := req.Params["cwd"].(string)
			if r.questionMode {
				if !strings.HasPrefix(path.Base(cwdVal), "question-") {
					return fmt.Errorf("expected question-* cwd, got %q", cwdVal)
				}
			} else if cwdVal != r.root {
				return fmt.Errorf("expected cwd %q, got %q", r.root, cwdVal)
			}
			if r.mode == "null_config" {
				result = map[string]any{"config": nil}
			} else {
				cfg := map[string]any{
					"model_provider": "openai",
					"instructions":   "PRIVATE_INSTRUCTIONS",
					"web_search":     "disabled",
				}
				switch r.mode {
				case "custom_provider":
					cfg["model_provider"] = "different"
				case "custom_root_route":
					cfg["openai_base_url"] = "https://different.invalid/v1"
				case "custom_chatgpt_route":
					cfg["chatgpt_base_url"] = "https://different.invalid/backend-api/"
				case "official_default":
					cfg["chatgpt_base_url"] = "https://chatgpt.com/backend-api/"
				case "official_openai":
					cfg["openai_base_url"] = "https://api.openai.com/v1"
				}
				result = map[string]any{"config": cfg}
			}
		case "account/rateLimits/read":
			var allowed any
			if r.mode == "quota" {
				allowed = false
			}
			result = map[string]any{"ordinaryUsageAllowed": allowed}
		case "model/list":
			result = map[string]any{"data": []map[string]any{{"model": "gpt-5.4"}}, "nextCursor": nil}
		case "thread/start":
			if r.mode == "stalled_thread" {
				<-ctx.Done()
				return ctx.Err()
			}
			if r.questionMode {
				if req.Params["sandbox"] != "read-only" || req.Params["approvalPolicy"] != "never" {
					return fmt.Errorf("question thread/start sandbox mismatch")
				}
			}
			model := "gpt-5.4"
			if m, ok := req.Params["model"].(string); ok && m != "" {
				model = m
			}
			effort := "high"
			if cfg, ok := req.Params["config"].(map[string]any); ok {
				if ef, ok := cfg["model_reasoning_effort"].(string); ok && ef != "" {
					effort = ef
				}
			}
			cwd, _ := req.Params["cwd"].(string)
			sandbox := map[string]any{"type": "readOnly", "networkAccess": false}
			approval := "never"
			switch r.mode {
			case "wrong_mode":
				sandbox["networkAccess"] = true
			case "wrong_cwd":
				cwd = "/unrelated"
			case "wrong_approval":
				approval = "on-request"
			case "wrong_model":
				model = "different"
			case "wrong_effort":
				effort = "different"
			}
			result = map[string]any{
				"approvalPolicy":     approval,
				"cwd":                cwd,
				"model":              model,
				"reasoningEffort":    effort,
				"modelProvider":      "openai",
				"sandbox":            sandbox,
				"thread":             map[string]any{"id": "thread"},
				"instructionSources": []string{"PRIVATE_PATH"},
				"disabledPluginIds":  []string{},
			}
		case "mcpServerStatus/list":
			if r.mode == "stalled_mcp" {
				r.signalBlocked()
				<-ctx.Done()
				return ctx.Err()
			}
			if r.mode == "unknown_mcp" {
				sendFragmented(stdout, map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32601, "message": "unsupported"}})
				continue
			}
			srv := map[string]any{
				"runtimeStatus": "connected",
				"tools":         map[string]any{"PRIVATE_TOOL": map[string]any{"description": "PRIVATE_DESCRIPTION"}},
			}
			if r.mode == "missing_tools" {
				delete(srv, "tools")
			}
			result = map[string]any{"data": []map[string]any{srv}, "nextCursor": nil}
		case "turn/start":
			inputs, _ := req.Params["input"].([]any)
			if r.questionMode {
				if _, hasPolicy := req.Params["sandboxPolicy"]; hasPolicy {
					return fmt.Errorf("question turn/start must not set sandboxPolicy")
				}
				if len(inputs) == 0 {
					return fmt.Errorf("missing question input")
				}
				first, _ := inputs[0].(map[string]any)
				if first["text"] != "Whole saved version question π" {
					return fmt.Errorf("unexpected question prompt: %v", first["text"])
				}
				expFiles := 0
				for _, item := range inputs {
					m, _ := item.(map[string]any)
					if m["type"] != "text" {
						return fmt.Errorf("question input must be text only, got %v", m["type"])
					}
					txt, _ := m["text"].(string)
					if strings.HasPrefix(txt, "{") {
						var meta map[string]any
						if json.Unmarshal([]byte(txt), &meta) == nil && meta["basis"] == "explanation_file" {
							expFiles++
						}
					}
				}
				if expFiles != 68 {
					return fmt.Errorf("expected 68 explanation files, got %d", expFiles)
				}
			} else {
				if len(inputs) < 3 {
					return fmt.Errorf("expected >=3 input items, got %d", len(inputs))
				}
				third, _ := inputs[2].(map[string]any)
				if third["text"] != "Exact source: π\n" {
					return fmt.Errorf("unexpected source text: %v", third["text"])
				}
			}
			if r.mode == "eof" {
				sp.exited.Store(true)
				sp.exitCode.Store(0)
				return nil
			}
			result = map[string]any{"turn": map[string]any{"id": "turn", "status": "inProgress", "items": []any{}}}
		case "thread/turns/list":
			if r.mode == "full_rpc_error" && itemsView == "full" {
				sendFragmented(stdout, map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32603}})
				continue
			}
			st := "completed"
			if r.mode == "history_interrupted" {
				st = "interrupted"
			}
			val := r.standardTerminal(st)
			if r.mode == "summary" {
				val["items"] = []map[string]any{
					{"type": "agentMessage", "phase": "final_answer", "text": "First final"},
					{"type": "agentMessage", "phase": "final_answer", "text": "Second final"},
				}
			}
			if r.mode == "nonfull" {
				val["itemsView"] = "summary"
			}
			if r.mode == "full_failed" && itemsView == "full" {
				val = r.standardTerminal("failed")
			}
			if itemsView == "notLoaded" {
				val["items"] = []any{}
			}
			cursor, _ := req.Params["cursor"].(string)
			if r.mode == "multipage" && cursor == "" {
				poison := r.standardTerminal("completed")
				poison["id"] = "foreign"
				poison["items"].([]map[string]any)[2]["text"] = "FOREIGN_PAGE_POISON"
				result = map[string]any{"data": []map[string]any{poison}, "nextCursor": "page2"}
			} else {
				if r.mode == "missing_full" && itemsView == "full" {
					val["id"] = "foreign"
					val["items"].([]map[string]any)[2]["text"] = "FOREIGN_PAGE_POISON"
				}
				if r.mode == "wrong_lookup" {
					val["id"] = "foreign"
				}
				result = map[string]any{"data": []map[string]any{val}, "nextCursor": nil}
			}
		case "turn/interrupt":
			sendFragmented(stdout, map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{}})
			if r.mode == "interrupt_ack_only" {
				continue
			}
			sendFragmented(stdout, map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"threadId": "thread", "turn": r.standardTerminal("interrupted")}})
			continue
		}

		sendFragmented(stdout, map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})

		if method == "turn/start" && r.mode != "cancel" && r.mode != "interrupt_ack_only" {
			poison := r.standardTerminal("completed")
			poison["items"] = []map[string]any{{"type": "agentMessage", "phase": "final_answer", "text": "WRONG_THREAD_POISON"}}
			sendFragmented(stdout, map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"threadId": "unrelated", "turn": poison}})
			poison2 := r.standardTerminal("completed")
			poison2["id"] = "unrelated-turn"
			poison2["items"] = []map[string]any{{"type": "agentMessage", "phase": "final_answer", "text": "WRONG_TURN_POISON"}}
			sendFragmented(stdout, map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"threadId": "thread", "turn": poison2}})

			st := "completed"
			if r.mode == "backend_auth" || r.mode == "backend_quota" {
				st = "failed"
			}
			val := r.standardTerminal(st)
			if r.mode == "malformed_completion" {
				sendFragmented(stdout, map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"threadId": "", "turn": val}})
				continue
			}
			if r.mode == "summary" || r.mode == "nonfull" || r.mode == "full_rpc_error" {
				val["itemsView"] = "summary"
				val["items"] = []map[string]any{{"type": "agentMessage", "phase": "final_answer", "text": "Second final"}}
			}
			sendFragmented(stdout, map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"threadId": "thread", "turn": val}})
		}
		if err != nil {
			break
		}
	}
	if r.mode == "cleanup" {
		<-ctx.Done()
		return ctx.Err()
	}
	sp.exited.Store(true)
	sp.exitCode.Store(0)
	return nil
}

func directoryFullTurn() map[string]any {
	return map[string]any{
		"id":        "generation-turn",
		"status":    "completed",
		"itemsView": "full",
		"items": []map[string]any{
			{"type": "reasoning", "summary": []string{"PRIVATE_REASONING"}},
			{"type": "agentMessage", "phase": "final_answer", "text": "First final"},
			{"type": "agentMessage", "phase": "commentary", "text": "COMMENTARY"},
			{"type": "agentMessage", "phase": "final_answer", "text": "Second final"},
		},
	}
}

func (r *scriptedCodexRunner) runDirectoryLoop(ctx context.Context, pid int, sp *scriptedProc, stdin io.Reader, stdout io.Writer) error {
	reader := bufio.NewReaderSize(stdin, 4*1024*1024)
	cwd := ""
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) == 0 && err != nil {
			break
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params map[string]any  `json:"params"`
		}
		if json.Unmarshal(bytes.TrimSpace(line), &req) != nil {
			if err != nil {
				break
			}
			continue
		}
		method := req.Method
		view, _ := req.Params["itemsView"].(string)
		r.recordTrace(scriptedTraceEntry{Method: method, PID: pid, View: view})

		if method == "initialized" {
			continue
		}
		result := map[string]any{}
		switch method {
		case "initialize":
			result = map[string]any{"userAgent": "controlled"}
		case "account/read":
			result = map[string]any{"requiresOpenaiAuth": true, "account": map[string]any{"type": "chatgpt"}}
		case "config/read":
			result = map[string]any{"config": map[string]any{}}
		case "account/rateLimits/read":
			result = map[string]any{"ordinaryUsageAllowed": nil}
		case "model/list":
			result = map[string]any{"data": []map[string]any{{"model": "controlled-model"}}, "nextCursor": nil}
		case "thread/start":
			cwd, _ = req.Params["cwd"].(string)
			sp.cwd.Store(cwd)
			if req.Params["sandbox"] != "workspace-write" || req.Params["approvalPolicy"] != "never" {
				return fmt.Errorf("unexpected generation thread/start params")
			}
			sbType := "workspaceWrite"
			if r.mode == "wrong_mode" {
				sbType = "readOnly"
			}
			result = map[string]any{
				"approvalPolicy": "never",
				"cwd":            cwd,
				"model":          "controlled-model",
				"modelProvider":  "openai",
				"sandbox":        map[string]any{"type": sbType, "networkAccess": false},
				"thread":         map[string]any{"id": "generation-thread"},
			}
		case "skills/list":
			cwds, _ := req.Params["cwds"].([]any)
			selected, _ := cwds[0].(string)
			skillPath := path.Join(selected, ".agents", "skills", "use-haeryong", "SKILL.md")
			if info, statErr := r.fsys.Lstat(skillPath); statErr != nil || !info.Mode().IsRegular() {
				return fmt.Errorf("skill file missing at %s", skillPath)
			}
			skillsList := []map[string]any{}
			if r.mode != "skill_missing" {
				skillsList = append(skillsList, map[string]any{
					"name":    "use-haeryong",
					"path":    skillPath,
					"enabled": r.mode != "skill_disabled",
				})
			}
			result = map[string]any{
				"data": []map[string]any{{"cwd": selected, "skills": skillsList, "errors": []any{}}},
			}
		case "turn/start":
			if verr := r.verifyAndProduceDirectoryTurn(cwd, req.Params); verr != nil {
				return verr
			}
			sendFragmented(stdout, map[string]any{"id": req.ID, "result": map[string]any{"turn": map[string]any{"id": "generation-turn", "status": "inProgress", "items": []any{}}}})
			if r.mode == "unknown" {
				sp.exited.Store(true)
				sp.exitCode.Store(0)
				return nil
			}
			terminal := directoryFullTurn()
			if r.mode == "summary" {
				terminal["itemsView"] = "summary"
				items := terminal["items"].([]map[string]any)
				terminal["items"] = items[len(items)-1:]
			}
			sendFragmented(stdout, map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": "generation-thread", "turn": terminal}})
			continue
		case "thread/turns/list":
			complete := r.mode != "unknown" || r.isComplete()
			var terminal map[string]any
			if complete {
				terminal = directoryFullTurn()
			} else {
				terminal = map[string]any{"id": "generation-turn", "status": "inProgress", "items": []any{}}
			}
			terminal["itemsView"] = view
			if view == "notLoaded" {
				delete(terminal, "items")
			}
			result = map[string]any{"data": []map[string]any{terminal}, "nextCursor": nil}
		}

		sendFragmented(stdout, map[string]any{"id": req.ID, "result": result})
		if err != nil {
			break
		}
	}
	if r.mode == "late_writer" {
		<-ctx.Done()
		return ctx.Err()
	}
	sp.exited.Store(true)
	sp.exitCode.Store(0)
	return nil
}

func (r *scriptedCodexRunner) verifyAndProduceDirectoryTurn(cwd string, params map[string]any) error {
	policy, _ := params["sandboxPolicy"].(map[string]any)
	wantPolicy := map[string]any{
		"type":                "workspaceWrite",
		"writableRoots":       []any{cwd},
		"networkAccess":       false,
		"excludeTmpdirEnvVar": true,
		"excludeSlashTmp":     true,
	}
	gotPol, _ := json.Marshal(policy)
	wantPol, _ := json.Marshal(wantPolicy)
	if !bytes.Equal(gotPol, wantPol) {
		return fmt.Errorf("sandboxPolicy mismatch: got %s want %s", gotPol, wantPol)
	}
	inputs, _ := params["input"].([]any)
	expectedSkill := path.Join(cwd, ".agents", "skills", "use-haeryong", "SKILL.md")
	skillCount := 0
	for _, raw := range inputs {
		m, _ := raw.(map[string]any)
		if m["type"] == "skill" {
			skillCount++
			if m["path"] != expectedSkill {
				return fmt.Errorf("skill path mismatch: %v", m["path"])
			}
		}
	}
	if skillCount != 1 {
		return fmt.Errorf("expected 1 skill input, got %d", skillCount)
	}
	last, _ := inputs[len(inputs)-1].(map[string]any)
	if last["text"] != "Exact source: π\n" {
		return fmt.Errorf("unexpected trailing source input: %v", last["text"])
	}

	if r.mode == "prompt_ref" {
		first, _ := inputs[0].(map[string]any)
		if first["text"] != strings.Repeat("large exact request π\n", 4096) {
			return fmt.Errorf("prompt_ref mismatch")
		}
		foundCtx := 0
		for i, raw := range inputs {
			m, _ := raw.(map[string]any)
			txt, _ := m["text"].(string)
			if m["type"] == "text" && strings.HasPrefix(txt, `{"authority":`) {
				foundCtx++
				var c map[string]any
				if json.Unmarshal([]byte(txt), &c) != nil {
					return fmt.Errorf("invalid explanation context json")
				}
				ref, _ := c["reference"].(map[string]any)
				if c["basis"] != "explanation_context" || ref["version_id"] != "11111111-1111-4111-8111-111111111111" {
					return fmt.Errorf("explanation context reference mismatch")
				}
				next, _ := inputs[i+1].(map[string]any)
				nextTxt, _ := next["text"].(string)
				h := sha256.Sum256([]byte(nextTxt))
				sumHex := hex.EncodeToString(h[:])
				if sumHex != ref["bytes_sha256"] || sumHex != c["supplied_object_sha256"] {
					return fmt.Errorf("explanation context sha mismatch")
				}
			}
		}
		if foundCtx != 1 {
			return fmt.Errorf("expected 1 explanation_context, got %d", foundCtx)
		}
	}

	if r.mode == "whole_ref" {
		first, _ := inputs[0].(map[string]any)
		if first["text"] != "Generate using the complete prior version π" {
			return fmt.Errorf("whole_ref prompt mismatch")
		}
		type metaItem struct {
			idx int
			val map[string]any
		}
		var metas []metaItem
		for i, raw := range inputs {
			m, _ := raw.(map[string]any)
			if m["type"] != "text" {
				continue
			}
			txt, _ := m["text"].(string)
			var parsed map[string]any
			if json.Unmarshal([]byte(txt), &parsed) == nil && parsed != nil {
				metas = append(metas, metaItem{idx: i, val: parsed})
			}
		}
		var contexts []metaItem
		for _, m := range metas {
			if m.val["basis"] == "explanation_context" {
				contexts = append(contexts, m)
			}
		}
		if len(contexts) != 1 {
			return fmt.Errorf("expected 1 explanation_context, got %d", len(contexts))
		}
		ctxItem := contexts[0]
		ref, _ := ctxItem.val["reference"].(map[string]any)
		if ref["version_id"] != "11111111-1111-4111-8111-111111111111" || ref["page_path"] != nil || ref["region_id"] != nil || ref["bytes_sha256"] != strings.Repeat("b", 64) {
			return fmt.Errorf("whole_ref reference mismatch: %v", ref)
		}
		manifestStr, _ := inputs[ctxItem.idx+1].(map[string]any)["text"].(string)
		if manifestStr != `{"inventory":"immutable whole directory"}` {
			return fmt.Errorf("whole_ref manifest mismatch")
		}
		manifestSum := sha256.Sum256([]byte(manifestStr))
		if ctxItem.val["supplied_object_sha256"] != hex.EncodeToString(manifestSum[:]) {
			return fmt.Errorf("whole_ref manifest sha mismatch")
		}

		expected := map[string][]byte{
			"behavior.js":    []byte("globalThis.savedQuestion=true"),
			"attachment.bin": {0, 255, 1, 2},
		}
		for i := 0; i < 66; i++ {
			expected[fmt.Sprintf("pages/%02d.html", i)] = []byte(fmt.Sprintf("<html>complete page %d π</html>", i))
		}
		wantPaths := make([]string, 0, len(expected)+2)
		for k := range expected {
			wantPaths = append(wantPaths, k)
		}
		wantPaths = append(wantPaths, "empty", "alias.html")
		sort.Strings(wantPaths)

		var entries []metaItem
		var gotPaths []string
		for _, m := range metas {
			b, _ := m.val["basis"].(string)
			if b == "explanation_file" || b == "explanation_entry" {
				entries = append(entries, m)
				gotPaths = append(gotPaths, m.val["path"].(string))
			}
		}
		if strings.Join(gotPaths, "\x00") != strings.Join(wantPaths, "\x00") {
			return fmt.Errorf("whole_ref entries order/set mismatch")
		}
		files := 0
		for _, ent := range entries {
			p, _ := ent.val["path"].(string)
			if ent.val["basis"] == "explanation_entry" {
				continue
			}
			files++
			raw := expected[p]
			sum := sha256.Sum256(raw)
			if ent.val["bytes_sha256"] != hex.EncodeToString(sum[:]) {
				return fmt.Errorf("whole_ref file sha mismatch for %s", p)
			}
			bodyText, _ := inputs[ent.idx+1].(map[string]any)["text"].(string)
			if p == "attachment.bin" {
				decoded, decErr := base64.StdEncoding.DecodeString(bodyText)
				if decErr != nil || !bytes.Equal(decoded, raw) {
					return fmt.Errorf("whole_ref binary mismatch")
				}
			} else if bodyText != string(raw) {
				return fmt.Errorf("whole_ref text mismatch for %s", p)
			}
		}
		if len(entries) != 70 || files != 68 {
			return fmt.Errorf("whole_ref counts mismatch: entries=%d files=%d", len(entries), files)
		}
		r.mu.Lock()
		r.wholeChecked = fmt.Sprintf(`{"entries":%d,"files":%d}`, len(entries), files)
		r.mu.Unlock()
	}

	outDir := path.Join(cwd, "result")
	if err := r.fsys.MkdirAll(path.Join(outDir, "pages"), 0700); err != nil {
		return err
	}
	if err := r.fsys.MkdirAll(path.Join(outDir, "empty"), 0700); err != nil {
		return err
	}
	if err := r.fsys.WriteBytes(path.Join(outDir, "read.html"), []byte(`<a href="pages/next.html">next</a><script src="app.js"></script>`), 0600); err != nil {
		return err
	}
	if err := r.fsys.WriteBytes(path.Join(outDir, "pages", "next.html"), []byte("<html>complete next</html>"), 0600); err != nil {
		return err
	}
	if err := r.fsys.WriteBytes(path.Join(outDir, "app.js"), []byte("globalThis.complete=true"), 0600); err != nil {
		return err
	}
	if err := r.fsys.WriteBytes(path.Join(outDir, "attachment.任意"), []byte{0, 255, 1, 2}, 0600); err != nil {
		return err
	}
	if err := r.fsys.Symlink("pages/next.html", path.Join(outDir, "alias")); err != nil {
		return err
	}
	if r.mode == "bad_skill" {
		orig, _ := r.fsys.ReadFile(expectedSkill)
		_ = r.fsys.WriteFile(expectedSkill, append(orig, []byte("\nmodified guidance")...), 0600)
	}
	if r.mode == "symlink_root" {
		_ = r.fsys.RemoveAll(outDir)
		outside := path.Join(r.root, "outside")
		_ = r.fsys.MkdirAll(outside, 0700)
		_ = r.fsys.WriteBytes(path.Join(outside, "private.txt"), []byte("must not capture"), 0600)
		_ = r.fsys.Symlink(outside, outDir)
	}
	return nil
}

// memGlobScratch returns matching file paths directly inside dir in memfs.
func memGlobPrefix(fsys *memfs.MemFS, dir, prefix string) []string {
	entries, err := fsys.ReadDir(dir)
	Expect(err).NotTo(HaveOccurred())
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) {
			out = append(out, path.Join(dir, e.Name()))
		}
	}
	return out
}
