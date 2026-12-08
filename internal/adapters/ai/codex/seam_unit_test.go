package codex

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"syscall"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/testutil/fakeexec"
)

type fakeCodexProcess struct {
	inner *fakeexec.FakeProcess
}

func (p *fakeCodexProcess) Stdin() io.WriteCloser { return p.inner.Stdin() }
func (p *fakeCodexProcess) Stdout() io.ReadCloser { return p.inner.Stdout() }
func (p *fakeCodexProcess) Wait() error           { return p.inner.Wait() }
func (p *fakeCodexProcess) PID() int              { return p.inner.PID() }
func (p *fakeCodexProcess) ExitCode() (int, bool) { return 0, true }

type fakeCodexRunner struct {
	mu      sync.Mutex
	active  *fakeexec.FakeProcess
	version string
}

func (r *fakeCodexRunner) Run(_ context.Context, spec ProcessSpec) ([]byte, error) {
	if len(spec.Args) == 1 && spec.Args[0] == "--version" {
		return []byte("codex-cli " + r.version + "\n"), nil
	}
	return nil, fmt.Errorf("unexpected run: %v", spec.Args)
}

func (r *fakeCodexRunner) Start(ctx context.Context, _ ProcessSpec) (Process, error) {
	fp := fakeexec.NewFakeProcess(ctx, 5150, func(_ context.Context, stdin io.Reader, stdout, _ io.Writer) error {
		scanner := bufio.NewScanner(stdin)
		for scanner.Scan() {
			var req struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if json.Unmarshal(scanner.Bytes(), &req) != nil || len(req.ID) == 0 {
				continue
			}
			var result any
			switch req.Method {
			case "initialize":
				result = map[string]any{"ok": true}
			case "account/read":
				result = map[string]any{"requiresOpenaiAuth": true, "account": map[string]any{"type": "chatgpt"}}
			case "config/read":
				result = map[string]any{"config": map[string]any{"model_provider": "openai"}}
			case "account/rateLimits/read":
				result = map[string]any{"ordinaryUsageAllowed": true}
			case "model/list":
				result = map[string]any{"data": []map[string]string{{"model": "gpt-5"}}}
			case "thread/start":
				var p struct {
					CWD string `json:"cwd"`
				}
				_ = json.Unmarshal(req.Params, &p)
				result = map[string]any{
					"approvalPolicy":  "never",
					"cwd":             p.CWD,
					"model":           "gpt-5",
					"modelProvider":   "openai",
					"reasoningEffort": "medium",
					"sandbox":         map[string]any{"type": "readOnly", "networkAccess": false},
					"thread":          map[string]any{"id": "thr-1"},
				}
			default:
				result = map[string]any{}
			}
			raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
			_, _ = stdout.Write(append(raw, '\n'))
		}
		return nil
	})
	r.mu.Lock()
	r.active = fp
	r.mu.Unlock()
	return &fakeCodexProcess{inner: fp}, nil
}

func (r *fakeCodexRunner) Signal(_ int, _ syscall.Signal) error {
	r.mu.Lock()
	fp := r.active
	r.mu.Unlock()
	if fp != nil {
		_ = fp.Kill()
	}
	return nil
}

func (r *fakeCodexRunner) Observe(pid int) (*int, *int, bool) {
	pgid, uid := pid, 1000
	return &pgid, &uid, true
}

func (r *fakeCodexRunner) GroupStopped(_ int) (bool, error) {
	return true, nil
}

var _ = Describe("codex ProcessRunner DI seam", Label("unit"), func() {
	It("executes Status end-to-end against an in-memory ProcessRunner with zero OS subprocesses or disk reads", func() {
		binaryBytes := "fake-codex-binary-v1"
		sum := sha256.Sum256([]byte(binaryBytes))

		driver := New(nil, nil, "/mem/scratch")
		driver.Binary = "/mem/bin/codex"
		driver.BinarySHA = hex.EncodeToString(sum[:])
		driver.ReadBinary = func(string) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader(binaryBytes)), nil
		}
		driver.Runner = &fakeCodexRunner{version: Version}

		status := driver.Status(context.Background(), "/mem/workspace")
		Expect(status.State).To(Equal("ready"))
		Expect(status.Provider).To(Equal("codex"))
		Expect(status.Version).To(Equal(Version))
		Expect(status.Models).To(Equal([]string{"gpt-5"}))
		Expect(status.ReadOnly).To(BeTrue())
	})

	It("guards pid <= 0 in transport.close without ever signalling process group 0", func() {
		signaled := false
		for _, badPID := range []int{0, -1} {
			pr, pw := io.Pipe()
			fp := fakeexec.NewFakeProcess(context.Background(), badPID, func(_ context.Context, _ io.Reader, _, _ io.Writer) error {
				return nil
			})
			t := &transport{
				proc:   &fakeCodexProcess{inner: fp},
				in:     pw,
				out:    pr,
				done:   make(chan struct{}),
				signal: func(int, syscall.Signal) error { signaled = true; return nil },
			}
			close(t.done)
			err := t.close()
			Expect(err).To(MatchError(errCleanup))
			Expect(t.cleanupReason).To(Equal("invalid_process_id"))
			Expect(signaled).To(BeFalse())
			Expect(fp.Wait()).To(Succeed())
		}
	})
})
