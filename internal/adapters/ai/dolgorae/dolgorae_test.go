package dolgorae

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing/fstest"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

// handlerRoundTripper dispatches HTTP requests directly to an http.Handler
// via httptest.ResponseRecorder with zero OS sockets (Guard 2 compliant).
type handlerRoundTripper struct {
	handler http.Handler
}

func (rt handlerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	rt.handler.ServeHTTP(rec, req)
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

// fakeProcess and fakeLauncher satisfy Process/Launcher with zero os/exec.
type fakeProcess struct {
	pid     int
	done    chan struct{}
	once    sync.Once
	mu      sync.Mutex
	signals []os.Signal
	killed  bool
	waitErr error
}

func newFakeProcess(pid int) *fakeProcess {
	return &fakeProcess{pid: pid, done: make(chan struct{})}
}

func (p *fakeProcess) PID() int { return p.pid }
func (p *fakeProcess) Wait() error {
	<-p.done
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.waitErr
}
func (p *fakeProcess) Signal(sig os.Signal) error {
	p.mu.Lock()
	p.signals = append(p.signals, sig)
	p.mu.Unlock()
	p.exit(nil)
	return nil
}
func (p *fakeProcess) Kill() error {
	p.mu.Lock()
	p.killed = true
	p.mu.Unlock()
	p.exit(errors.New("killed"))
	return nil
}
func (p *fakeProcess) exit(err error) {
	p.once.Do(func() {
		p.mu.Lock()
		p.waitErr = err
		p.mu.Unlock()
		close(p.done)
	})
}

type fakeLauncher struct {
	mu      sync.Mutex
	version string
	starts  int
	args    [][]string
	envs    [][]string
	procs   []*fakeProcess
}

func (l *fakeLauncher) Version(_ context.Context, _ string, _ []string) (string, error) {
	return l.version, nil
}

func (l *fakeLauncher) Start(_ context.Context, _ string, args []string, env []string) (Process, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.starts++
	l.args = append(l.args, append([]string(nil), args...))
	l.envs = append(l.envs, append([]string(nil), env...))
	p := newFakeProcess(1000 + l.starts)
	l.procs = append(l.procs, p)
	return p, nil
}

type fakeFS struct {
	files fstest.MapFS
	dirs  []string
}

func (f *fakeFS) MkdirAll(path string, _ os.FileMode) error {
	f.dirs = append(f.dirs, path)
	return nil
}
func (f *fakeFS) Open(path string) (io.ReadCloser, error) {
	key := strings.TrimPrefix(path, "/")
	data, ok := f.files[key]
	if !ok {
		return nil, os.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(data.Data)), nil
}
func (f *fakeFS) Stat(path string) (os.FileInfo, error) {
	return f.files.Stat(strings.TrimPrefix(path, "/"))
}

type instantClock struct{ t time.Time }

func (c instantClock) Now() time.Time { return c.t }
func (c instantClock) After(d time.Duration) <-chan time.Time {
	if d >= time.Second {
		return make(chan time.Time)
	}
	ch := make(chan time.Time, 1)
	ch <- c.t
	return ch
}

type fakeDolgorae struct {
	mu sync.Mutex

	artifactID        string
	artifactBytes     []byte
	artifactSHA       string
	artifactReads     int
	healthPID         int
	healthStatus      string
	settings          SessionEffectiveSettings
	exitProof         *ExitProof
	purgeConfirmed    bool
	purgeErrCode      string
	sessions          map[string]*SessionSnapshot
	turns             map[string][]*TurnRecord
	turnResults       map[string]string
	turnSequence      []string
	submitErr         error
	createErrCode     string
	createErrNative   string
	mailbox           []MailboxMessage
	lastCreateReq     *CreateSessionRequest
	submitCalls       int
	interruptCalls    int
	resultReads       int
	timelineReads     int
	mailboxReads      int
	listTurnCalls     int
	purgeCalls        int
	closeCalls        int
	sseBody           string
	nextSessionNumber int
	nextTurnNumber    int
}

func newFakeDolgorae() *fakeDolgorae {
	return &fakeDolgorae{
		healthPID:      1001,
		healthStatus:   "ok",
		settings:       satisfiedSettings(domain.SessionKindJudgment),
		exitProof:      &ExitProof{LeaderExit: LeaderExitStatus{Kind: "code", Code: intPtr(0)}, PGIDEmpty: "empty"},
		purgeConfirmed: true,
		sessions:       map[string]*SessionSnapshot{},
		turns:          map[string][]*TurnRecord{},
		turnResults:    map[string]string{},
		turnSequence:   []string{"completed"},
	}
}

func ptr[T any](v T) *T   { return &v }
func intPtr(v int) *int   { return &v }
func sha64(c byte) string { return strings.Repeat(string(c), 64) }

func satisfiedSettings(kind string) SessionEffectiveSettings {
	ws := "none"
	nt := "none"
	if kind == domain.SessionKindWorkspaceWriting {
		ws = "workspace_only"
		nt = "workspace_files"
	}
	return SessionEffectiveSettings{
		WorkingDirectory:     EffectiveSetting[string]{Value: ptr("/workspace"), Evidence: domain.EvidenceDolgoraeEnforced},
		WriteScope:           EffectiveSetting[string]{Value: ptr(ws), Evidence: domain.EvidenceDolgoraeEnforced},
		ReadScope:            EffectiveSetting[string]{Value: ptr("workspace_only"), Evidence: domain.EvidenceDolgoraeEnforced},
		NetworkAccess:        EffectiveSetting[bool]{Value: ptr(false), Evidence: domain.EvidenceDolgoraeEnforced},
		WebSearch:            EffectiveSetting[bool]{Value: ptr(false), Evidence: domain.EvidenceProviderReported},
		NonPersistentHistory: EffectiveSetting[bool]{Value: ptr(true), Evidence: domain.EvidenceDolgoraeEnforced},
		AuthMode:             EffectiveAuthMode{Value: "subscription", Evidence: domain.EvidenceProviderReported},
		ToolSurface: EffectiveSetting[ToolSurfaceReport]{
			Value: &ToolSurfaceReport{
				NativeTools: ptr(nt),
				Form:        "removed",
				Enforcer:    "provider",
			},
			Evidence: domain.EvidenceProviderReported,
		},
		ConfigIsolation: ConfigIsolationReport{
			Group1: EffectiveSetting[ConfigIsolationGroup1]{
				Value:    &ConfigIsolationGroup1{Isolated: true, HooksRemoved: true, PluginsRemoved: true, UserMCPServersRemoved: true},
				Evidence: domain.EvidenceDolgoraeEnforced,
			},
			Group2: EffectiveSetting[ConfigIsolationGroup2]{
				Value:    &ConfigIsolationGroup2{Isolated: true, LoadedInstructionSources: []string{"~/.codex/AGENTS.md"}, RemainingSkills: []string{"sample-skill"}},
				Evidence: domain.EvidenceProviderReported,
			},
		},
		MCPServers: EffectiveSetting[[]AttachedMcpServer]{
			Value:    &[]AttachedMcpServer{{Name: CallerMCPServerName, Attached: true, ToolCount: 5, RunsOutsideProviderSandbox: true}},
			Evidence: domain.EvidenceProviderReported,
		},
		DriverBinary: EffectiveSetting[DriverBinaryIdentity]{
			Value:    &DriverBinaryIdentity{Path: ptr("/usr/local/bin/cli"), SHA256: ptr(sha64('a')), Version: ptr("2.1.356"), Qualified: true},
			Evidence: domain.EvidenceDolgoraeEnforced,
		},
	}
}

func (f *fakeDolgorae) client() *Client {
	return NewClient(handlerRoundTripper{handler: f})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakeDolgorae) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	path := r.URL.Path
	switch {
	case r.Method == http.MethodGet && path == "/v2/health":
		writeJSON(w, 200, HealthResponse{Status: f.healthStatus, Version: "0.2.0", APIVersion: "v2", PID: f.healthPID})
		return
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/v2/artifacts/"):
		f.artifactReads++
		offset := 0
		maxBytes := 262144
		if raw := r.URL.Query().Get("offset"); raw != "" {
			for _, ch := range raw {
				if ch >= '0' && ch <= '9' {
					offset = offset*10 + int(ch-'0')
				}
			}
		}
		if raw := r.URL.Query().Get("max_bytes"); raw != "" {
			v := 0
			for _, ch := range raw {
				if ch >= '0' && ch <= '9' {
					v = v*10 + int(ch-'0')
				}
			}
			if v > 0 {
				maxBytes = v
			}
		}
		end := offset + maxBytes
		if end > len(f.artifactBytes) {
			end = len(f.artifactBytes)
		}
		var chunk []byte
		if offset < len(f.artifactBytes) {
			chunk = f.artifactBytes[offset:end]
		}
		if f.artifactSHA != "" {
			w.Header().Set("x-dolgorae-sha256", f.artifactSHA)
		}
		w.WriteHeader(200)
		_, _ = w.Write(chunk)
		return
	case r.Method == http.MethodGet && path == "/v2/capabilities":
		writeJSON(w, 200, CapabilitiesSnapshot{
			APIVersion: "v2",
			Drivers: []DriverCapabilities{
				{DriverID: domain.DolgoraeDriverCodex, CLIVersion: ptr(domain.DolgoraeMinVersionCodex), MinimumVersion: ptr(domain.DolgoraeMinVersionCodex), Available: true},
				{DriverID: domain.DolgoraeDriverClaude, CLIVersion: ptr(domain.DolgoraeMinVersionClaude), MinimumVersion: ptr(domain.DolgoraeMinVersionClaude), Available: true},
				{DriverID: domain.DolgoraeDriverAgy, CLIVersion: ptr(domain.DolgoraeMinVersionAgy), MinimumVersion: ptr(domain.DolgoraeMinVersionAgy), Available: true},
			},
		})
		return
	case r.Method == http.MethodGet && path == "/v2/sessions":
		ref := r.URL.Query().Get("context_ref")
		out := []SessionSnapshot{}
		for _, s := range f.sessions {
			if ref != "" {
				found := false
				for _, cr := range s.ContextRefs {
					if cr == ref {
						found = true
						break
					}
				}
				if !found {
					continue
				}
			}
			out = append(out, *s)
		}
		writeJSON(w, 200, ListSessionsResponse{Sessions: out})
		return
	case r.Method == http.MethodPost && path == "/v2/sessions":
		if f.createErrCode != "" {
			writeJSON(w, 501, map[string]any{
				"error": map[string]any{
					"code":    f.createErrCode,
					"message": "rejected",
					"details": map[string]any{"native_code": f.createErrNative},
				},
			})
			return
		}
		var req CreateSessionRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		cp := req
		f.lastCreateReq = &cp
		f.nextSessionNumber++
		id := "sess-" + string(rune('0'+f.nextSessionNumber))
		snap := &SessionSnapshot{
			SessionID:         id,
			Driver:            *req.Driver,
			Workspace:         req.Workspace,
			Status:            "active",
			ContextRefs:       req.ContextRefs,
			EffectiveSettings: f.settings,
		}
		if req.InlineInstructions != nil {
			name := req.InlineInstructions.Name
			digest := sha64('b')
			snap.InstructionName = &name
			snap.InstructionSHA256 = &digest
		}
		f.sessions[id] = snap
		writeJSON(w, 201, snap)
		return
	}

	if !strings.HasPrefix(path, "/v2/sessions/") {
		writeJSON(w, 404, map[string]any{"error": map[string]any{"code": "NOT_FOUND", "message": path}})
		return
	}
	rest := strings.TrimPrefix(path, "/v2/sessions/")
	parts := strings.Split(rest, "/")
	sessID := parts[0]

	switch {
	case len(parts) == 1 && r.Method == http.MethodDelete:
		f.closeCalls++
		snap := f.sessions[sessID]
		if snap == nil {
			snap = &SessionSnapshot{SessionID: sessID}
		}
		snap.Status = "closed"
		snap.ExitProof = f.exitProof
		writeJSON(w, 200, snap)
	case len(parts) == 2 && parts[1] == "purge" && r.Method == http.MethodPost:
		f.purgeCalls++
		if f.purgeErrCode != "" {
			writeJSON(w, 500, map[string]any{"error": map[string]any{"code": f.purgeErrCode, "message": "purge failed"}})
			return
		}
		writeJSON(w, 200, PurgeSessionResponse{SessionID: sessID, Purged: f.purgeConfirmed, PurgedAt: "2026-12-24T00:00:00Z"})
	case len(parts) == 2 && parts[1] == "mailbox" && r.Method == http.MethodPost:
		var req PostMailboxRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		msg := MailboxMessage{MessageID: "msg-1", Cursor: "1", SessionID: sessID, Kind: req.Kind, SenderKind: "host", Subject: req.Subject, InlineBody: &req.Body}
		f.mailbox = append(f.mailbox, msg)
		writeJSON(w, 201, msg)
	case len(parts) == 2 && parts[1] == "mailbox" && r.Method == http.MethodGet:
		f.mailboxReads++
		writeJSON(w, 200, MailboxPage{HighestCursor: "1", Messages: f.mailbox})
	case len(parts) == 2 && parts[1] == "timeline" && r.Method == http.MethodGet:
		f.timelineReads++
		writeJSON(w, 200, map[string]any{"items": []any{}})
	case len(parts) == 2 && parts[1] == "events" && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		_, _ = io.WriteString(w, f.sseBody)
	case len(parts) == 2 && parts[1] == "turns" && r.Method == http.MethodGet:
		f.listTurnCalls++
		var recs []TurnRecord
		for _, t := range f.turns[sessID] {
			recs = append(recs, *t)
		}
		writeJSON(w, 200, TurnListResponse{SessionID: sessID, Revision: 1, HeadCursor: "1", Turns: recs})
	case len(parts) == 2 && parts[1] == "turns" && r.Method == http.MethodPost:
		f.submitCalls++
		if f.submitErr != nil {
			writeJSON(w, 500, map[string]any{"error": map[string]any{"code": "INTERNAL_ERROR", "message": "lost response"}})
			return
		}
		f.nextTurnNumber++
		tid := "turn-" + string(rune('0'+f.nextTurnNumber))
		idx := f.submitCalls - 1
		status := "completed"
		if idx < len(f.turnSequence) {
			status = f.turnSequence[idx]
		}
		rec := &TurnRecord{TurnID: tid, SessionID: sessID, SessionGeneration: 1, Status: status, CreatedAt: "2026-12-24T00:00:00Z"}
		f.turns[sessID] = append(f.turns[sessID], rec)
		if status == "completed" {
			f.turnResults[tid] = "final answer " + tid
		}
		writeJSON(w, 202, TurnAccepted{SessionID: sessID, TurnID: tid, Revision: 1, HeadCursor: "1"})
	case len(parts) == 3 && parts[1] == "turns" && r.Method == http.MethodGet:
		tid := parts[2]
		for _, t := range f.turns[sessID] {
			if t.TurnID == tid {
				writeJSON(w, 200, t)
				return
			}
		}
		writeJSON(w, 404, map[string]any{"error": map[string]any{"code": "NOT_FOUND", "message": tid}})
	case len(parts) == 4 && parts[1] == "turns" && parts[3] == "result" && r.Method == http.MethodGet:
		f.resultReads++
		tid := parts[2]
		text, ok := f.turnResults[tid]
		if !ok {
			if f.artifactID != "" {
				writeJSON(w, 200, TurnResult{
					SessionID:  sessID,
					Revision:   1,
					HeadCursor: "1",
					Turn:       TurnRecord{TurnID: tid, SessionID: sessID, Status: "completed"},
					AssistantMessage: &TurnAssistantOutput{
						Cursor:    "1",
						CreatedAt: "2026-12-24T00:00:00Z",
						Artifact:  &ArtifactRef{ArtifactID: f.artifactID, SHA256: f.artifactSHA, MediaType: "text/plain", ByteLen: uint64(len(f.artifactBytes))},
					},
				})
				return
			}
			writeJSON(w, 200, TurnResult{SessionID: sessID, Revision: 1, HeadCursor: "1", Turn: TurnRecord{TurnID: tid, Status: "completed"}})
			return
		}
		writeJSON(w, 200, TurnResult{
			SessionID:        sessID,
			Revision:         1,
			HeadCursor:       "1",
			Turn:             TurnRecord{TurnID: tid, SessionID: sessID, Status: "completed"},
			AssistantMessage: &TurnAssistantOutput{Cursor: "1", CreatedAt: "2026-12-24T00:00:00Z", InlineText: ptr(text)},
		})
	case len(parts) == 4 && parts[1] == "turns" && parts[3] == "interrupt" && r.Method == http.MethodPost:
		f.interruptCalls++
		writeJSON(w, 202, map[string]any{"status": "interrupt_requested"})
	default:
		writeJSON(w, 404, map[string]any{"error": map[string]any{"code": "NOT_FOUND", "message": path}})
	}
}

var _ = Describe("Dolgorae supervisor, client, gates, and adapter (TASK-012-05)", Label("unit"), func() {
	It("scrubs API-key and tool-server credentials from child env and redacts secrets (T-012-05-06)", func() {
		base := []string{
			"PATH=/usr/bin:/bin",
			"HOME=/Users/owner",
			"OPENAI_API_KEY=sk-openai-secret",
			"ANTHROPIC_API_KEY=sk-ant-secret",
			"GEMINI_API_KEY=gem-secret",
			"GOOGLE_API_KEY=goog-secret",
			"GOOGLE_GENAI_USE_VERTEXAI=true",
			"CODEX_API_KEY=cx-secret",
			"CLAUDE_API_KEY=cl-secret",
			"DOLGORAE_ACTOR_TOKEN=actor-tok",
			"HAERYONG_TOOL_TOKEN=tool-tok",
			"CUSTOM_API_KEY=custom-secret",
			"MCP_SECRET_TOKEN=mcp-secret",
			"AWS_BEARER_TOKEN_BEDROCK=bedrock-secret",
		}
		scrubbed := ScrubbedEnv(base, "/profile/dolgorae/home", "/profile/dolgorae/run/dolgorae.sock")
		joined := strings.Join(scrubbed, "\n")
		for _, forbidden := range []string{"sk-openai-secret", "sk-ant-secret", "gem-secret", "goog-secret", "VERTEXAI", "cx-secret", "cl-secret", "actor-tok", "tool-tok", "custom-secret", "mcp-secret", "bedrock-secret"} {
			Expect(joined).NotTo(ContainSubstring(forbidden))
		}
		Expect(scrubbed).To(ContainElement("PATH=/usr/bin:/bin"))
		Expect(scrubbed).To(ContainElement("DOLGORAE_HOME=/profile/dolgorae/home"))
		Expect(scrubbed).To(ContainElement("DOLGORAE_SOCKET=/profile/dolgorae/run/dolgorae.sock"))

		Expect(RedactSecrets("failed with sk-openai-secret and tool-tok", []string{"sk-openai-secret", "tool-tok"})).
			To(Equal("failed with [REDACTED] and [REDACTED]"))
	})

	It("starts one owned instance, records binary identity, reconciles on restart, and stops cleanly (T-012-05-01)", func() {
		fake := newFakeDolgorae()
		fake.sessions["sess-open"] = &SessionSnapshot{SessionID: "sess-open", Status: "active"}
		fake.sessions["sess-closed"] = &SessionSnapshot{SessionID: "sess-closed", Status: "closed"}

		launcher := &fakeLauncher{version: "dolgorae v0.2.0"}
		fs := &fakeFS{files: fstest.MapFS{"bin/dolgorae": &fstest.MapFile{Data: []byte("fake-binary-bytes")}}}
		sup := NewSupervisor(SupervisorConfig{
			BinaryPath:     "/bin/dolgorae",
			ProfileDataDir: "/profiles/p1",
			BaseEnv:        []string{"PATH=/usr/bin", "OPENAI_API_KEY=secret-val"},
		}, launcher, fs, instantClock{t: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)}, fake.client())

		var reconciled []string
		sup.OnReconcile = func(_ context.Context, open []SessionSnapshot) error {
			for _, s := range open {
				reconciled = append(reconciled, s.SessionID)
			}
			return nil
		}

		ctx := context.Background()
		Expect(sup.Start(ctx)).To(Succeed())
		Expect(sup.Ready()).To(BeTrue())
		Expect(launcher.starts).To(Equal(1))
		Expect(launcher.args[0]).To(Equal([]string{"--home", "/profiles/p1/dolgorae/home", "--socket", "/profiles/p1/dolgorae/run/dolgorae.sock", "serve"}))
		Expect(strings.Join(sup.LastEnv(), "\n")).NotTo(ContainSubstring("OPENAI_API_KEY"))
		Expect(reconciled).To(Equal([]string{"sess-open"}))

		bin := sup.BinaryIdentity()
		Expect(bin.Path).To(Equal("/bin/dolgorae"))
		Expect(bin.Version).To(Equal("dolgorae v0.2.0"))
		Expect(len(bin.SHA256)).To(Equal(64))

		// Second Start while running is a no-op (strictly 1 instance).
		Expect(sup.Start(ctx)).To(Succeed())
		Expect(launcher.starts).To(Equal(1))

		// Crash then restart reconciles open sessions before Ready() becomes true again.
		reconciled = nil
		launcher.procs[0].exit(errors.New("crash"))
		Eventually(sup.Ready).Should(BeFalse())
		fake.healthPID = 1002
		Expect(sup.Start(ctx)).To(Succeed())
		Expect(sup.Status().RestartCount).To(Equal(1))
		Expect(reconciled).To(Equal([]string{"sess-open"}))

		Expect(sup.Stop(ctx)).To(Succeed())
		Expect(launcher.procs[1].signals).To(HaveLen(1))
		Expect(launcher.procs[1].signals[0].String()).To(Equal("terminated"))

		// Mismatched health PID (surviving orphan) is refused (F7).
		fakeMismatch := newFakeDolgorae()
		fakeMismatch.healthPID = 99999
		supMismatch := NewSupervisor(SupervisorConfig{
			BinaryPath:     "/bin/dolgorae",
			ProfileDataDir: "/profiles/p2",
		}, &fakeLauncher{version: "dolgorae v0.2.0"}, fs, instantClock{t: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)}, fakeMismatch.client())
		err := supMismatch.Start(ctx)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("PID mismatch"))
	})

	It("falls back to a deterministic short Unix socket path when ProfileDataDir exceeds macOS socket limit", func() {
		shortSup := NewSupervisor(SupervisorConfig{ProfileDataDir: "/profiles/p1"}, nil, nil, nil, nil)
		Expect(shortSup.SocketPath()).To(Equal("/profiles/p1/dolgorae/run/dolgorae.sock"))

		deepA := "/very/deep/profile/path/" + strings.Repeat("nested-dir/", 10) + "profile-a"
		deepB := "/very/deep/profile/path/" + strings.Repeat("nested-dir/", 10) + "profile-b"
		supA1 := NewSupervisor(SupervisorConfig{ProfileDataDir: deepA}, nil, nil, nil, nil)
		supA2 := NewSupervisor(SupervisorConfig{ProfileDataDir: deepA}, nil, nil, nil, nil)
		supB := NewSupervisor(SupervisorConfig{ProfileDataDir: deepB}, nil, nil, nil, nil)

		Expect(len(supA1.SocketPath())).To(BeNumerically("<=", 100))
		Expect(supA1.SocketPath()).To(Equal(supA2.SocketPath()))
		Expect(supA1.SocketPath()).NotTo(Equal(supB.SocketPath()))
		Expect(supA1.SocketPath()).NotTo(HavePrefix(deepA))
	})

	It("evaluates every gate, rejects usage_billed and unqualified binaries, and passes required=false only when approved (T-012-05-02, T-012-05-07)", func() {
		for _, kind := range []string{domain.SessionKindJudgment, domain.SessionKindManager, domain.SessionKindWorkspaceWriting} {
			s := satisfiedSettings(kind)
			in := GateInput{ProviderID: domain.ProviderClaude, SessionKind: kind, UseCallerMCP: kind == domain.SessionKindManager, CallerMCPServer: CallerMCPServerName}
			eval := EvaluateGates(in, s)
			Expect(eval.Passed).To(BeTrue(), kind)

			// usage_billed is ALWAYS refused even with all approvals.
			allApproved := map[string]bool{}
			for _, g := range domain.ApprovableGateItems() {
				allApproved[g] = true
			}
			inAll := in
			inAll.Approvals = allApproved
			sBilled := satisfiedSettings(kind)
			sBilled.AuthMode = EffectiveAuthMode{Value: "usage_billed", Evidence: domain.EvidenceProviderReported}
			Expect(EvaluateGates(inAll, sBilled).Passed).To(BeFalse(), kind)

			// Unqualified driver binary is ALWAYS refused even with all approvals.
			sUnqual := satisfiedSettings(kind)
			sUnqual.DriverBinary.Value.Qualified = false
			Expect(EvaluateGates(inAll, sUnqual).Passed).To(BeFalse(), kind)

			// Observed network violation is NEVER overridable.
			sNet := satisfiedSettings(kind)
			sNet.NetworkAccess = EffectiveSetting[bool]{Value: ptr(true), Evidence: domain.EvidenceDolgoraeEnforced}
			Expect(EvaluateGates(inAll, sNet).Passed).To(BeFalse(), kind)

			// Observed read_scope & web_search_present are refused without approval and allowed with approval.
			sRead := satisfiedSettings(kind)
			sRead.ReadScope = EffectiveSetting[string]{Value: ptr("unrestricted"), Evidence: domain.EvidenceProviderReported}
			Expect(EvaluateGates(in, sRead).Passed).To(BeFalse(), kind)
			Expect(EvaluateGates(GateInput{ProviderID: domain.ProviderAgy, SessionKind: kind, Approvals: map[string]bool{domain.GateReadScope: true}}, sRead).Passed).To(BeTrue(), kind)

			sWS := satisfiedSettings(kind)
			sWS.WebSearch = EffectiveSetting[bool]{Value: ptr(true), Evidence: domain.EvidenceProviderReported}
			Expect(EvaluateGates(in, sWS).Passed).To(BeFalse(), kind)
			Expect(EvaluateGates(GateInput{ProviderID: domain.ProviderAgy, SessionKind: kind, Approvals: map[string]bool{domain.GateWebSearchPresent: true}}, sWS).Passed).To(BeTrue(), kind)
		}

		// Standing Agy approval allows all 5 unverified ACP gates (including config_isolation Group 1 unverified).
		agyIn := GateInput{
			ProviderID:      domain.ProviderAgy,
			SessionKind:     domain.SessionKindManager,
			UseCallerMCP:    true,
			CallerMCPServer: CallerMCPServerName,
			Approvals:       map[string]bool{},
		}
		for _, g := range domain.StandingAgyGateApprovals() {
			agyIn.Approvals[g] = true
		}
		c, reqMCPVerify := BuildSessionConstraints(agyIn)
		Expect(c.NetworkAccess.Required).To(BeFalse())
		Expect(c.WriteScope.Required).To(BeFalse())
		Expect(c.ToolSurface.Required).To(BeFalse())
		Expect(c.ConfigIsolation.Required).To(BeFalse())
		Expect(c.ReadScope.Required).To(BeFalse())
		Expect(c.WebSearch.Required).To(BeFalse())
		Expect(reqMCPVerify).To(BeFalse())

		// Without approvals, required=true and require_mcp_attach_verification=true.
		strictIn := GateInput{ProviderID: domain.ProviderClaude, SessionKind: domain.SessionKindManager, UseCallerMCP: true, CallerMCPServer: CallerMCPServerName}
		strictC, strictMCPVerify := BuildSessionConstraints(strictIn)
		Expect(strictC.NetworkAccess.Required).To(BeTrue())
		Expect(strictC.ConfigIsolation.Required).To(BeTrue())
		Expect(strictMCPVerify).To(BeTrue())

		unverified := SessionEffectiveSettings{
			AuthMode:     EffectiveAuthMode{Value: "subscription", Evidence: domain.EvidenceProviderReported},
			DriverBinary: EffectiveSetting[DriverBinaryIdentity]{Value: &DriverBinaryIdentity{Version: ptr("1.6.2"), Qualified: true}, Evidence: domain.EvidenceDolgoraeEnforced},
			ConfigIsolation: ConfigIsolationReport{
				Group1: EffectiveSetting[ConfigIsolationGroup1]{
					Value:    &ConfigIsolationGroup1{Isolated: false},
					Evidence: domain.EvidenceUnverified,
				},
			},
			MCPServers: EffectiveSetting[[]AttachedMcpServer]{Value: nil, Evidence: domain.EvidenceUnverified},
		}
		Expect(EvaluateGates(strictIn, unverified).Passed).To(BeFalse())
		Expect(EvaluateGates(agyIn, unverified).Passed).To(BeTrue())

		// F13: Explicit contradiction violates gate even when evidence is "unverified".
		contradicted := unverified
		contradicted.NetworkAccess = EffectiveSetting[bool]{Value: ptr(true), Evidence: domain.EvidenceUnverified}
		Expect(EvaluateGates(agyIn, contradicted).Passed).To(BeFalse())
		contradictedWrite := unverified
		contradictedWrite.WriteScope = EffectiveSetting[string]{Value: ptr("workspace_only"), Evidence: domain.EvidenceUnverified}
		Expect(EvaluateGates(agyIn, contradictedWrite).Passed).To(BeFalse())
		contradictedSurface := unverified
		contradictedSurface.ToolSurface = EffectiveSetting[ToolSurfaceReport]{
			Value:    &ToolSurfaceReport{NativeTools: ptr("full"), Form: "unrestricted"},
			Evidence: domain.EvidenceUnverified,
		}
		Expect(EvaluateGates(agyIn, contradictedSurface).Passed).To(BeFalse())
	})

	It("sends no turn on gate refusal and records audit; status-only reconcile reads no output body (T-012-05-02, T-012-05-03)", func() {
		fake := newFakeDolgorae()
		fake.settings.AuthMode = EffectiveAuthMode{Value: "usage_billed", Evidence: domain.EvidenceProviderReported}

		ad := NewAdapter(domain.ProviderClaude, fake.client(), nil)
		ad.WorkspaceRoot = "/profiles/ws"
		ad.FS = &fakeFS{files: fstest.MapFS{}}
		out, err := ad.Execute(context.Background(), domain.ProviderAttempt{ID: "att-refuse"}, nil, nil, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(out.State).To(Equal("failed"))
		Expect(out.Reason).To(Equal("auth_required"))
		Expect(fake.submitCalls).To(Equal(0))
		Expect(out.Transport.Dolgorae.GatesPassed).To(BeFalse())
		Expect(out.Transport.Dolgorae.EffectiveSettings).To(HaveKey("auth_mode"))
		Expect(out.Transport.Sandbox).To(Equal("read-only"))
		Expect(fake.lastCreateReq.ContextRefs).To(Equal([]string{"aq:haeryong:attempt:att-refuse"}))
		Expect(fake.lastCreateReq.Constraints.ToolSurface.Value.AllowedMCPServers).NotTo(BeNil())
		Expect(fake.purgeCalls).To(Equal(1))

		// Orphan discovery + status-only reconciliation never reads /result, /timeline, or /mailbox.
		fake.sessions["sess-orphan"] = &SessionSnapshot{SessionID: "sess-orphan", ContextRefs: []string{CallerRef("att-orphan")}, Status: "closed"}
		fake.turns["sess-orphan"] = []*TurnRecord{{TurnID: "turn-99", SessionID: "sess-orphan", Status: "completed"}}
		fake.turnResults["turn-99"] = "secret output body"
		recOut, recErr := ad.Reconcile(context.Background(), domain.ProviderAttempt{ID: "att-orphan"}, false)
		Expect(recErr).NotTo(HaveOccurred())
		Expect(recOut.SessionID).To(Equal("sess-orphan"))
		Expect(recOut.RequestID).To(Equal("turn-99"))
		Expect(recOut.Body).To(BeNil())
		Expect(fake.listTurnCalls).To(Equal(1))
		Expect(fake.resultReads).To(Equal(0))
		Expect(fake.timelineReads).To(Equal(0))
		Expect(fake.mailboxReads).To(Equal(0))

		// F11: Reconcile on completed_after_denial inspects follow-up turn and never reads /result for turn 1.
		fake.sessions["sess-denial-rec"] = &SessionSnapshot{SessionID: "sess-denial-rec", ContextRefs: []string{CallerRef("att-denial-rec")}, Status: "active"}
		fake.turns["sess-denial-rec"] = []*TurnRecord{
			{TurnID: "turn-1", SessionID: "sess-denial-rec", Status: "completed_after_denial"},
		}
		dOut, _ := ad.Reconcile(context.Background(), domain.ProviderAttempt{ID: "att-denial-rec", RequestID: "turn-1"}, true)
		Expect(dOut.State).To(Equal("failed"))
		Expect(dOut.Reason).To(Equal("result_unavailable"))
		Expect(fake.resultReads).To(Equal(0))

		fake.turns["sess-denial-rec"] = append(fake.turns["sess-denial-rec"], &TurnRecord{TurnID: "turn-2", SessionID: "sess-denial-rec", Status: "completed"})
		fake.turnResults["turn-2"] = "recovered answer"
		dOut2, _ := ad.Reconcile(context.Background(), domain.ProviderAttempt{ID: "att-denial-rec", RequestID: "turn-1"}, true)
		Expect(dOut2.State).To(Equal("result_saved"))
		// N1: keep turn 1's ID as durable RequestID so ObserveProviderAttempt never conflicts.
		Expect(dOut2.RequestID).To(Equal("turn-1"))
		Expect(fake.resultReads).To(Equal(1))
		_ = dOut2.Body.Close()
	})

	It("handles denial follow-up once, unconfirmed purge, lost response, artifacts, and cancel (T-012-05-04, T-012-05-05)", func() {
		fs := &fakeFS{files: fstest.MapFS{}}
		// 1. completed_after_denial followed by completed -> exactly 2 turns, acks turn 2, returns result_saved.
		fake := newFakeDolgorae()
		fake.turnSequence = []string{"completed_after_denial", "completed"}
		ad := NewAdapter(domain.ProviderCodex, fake.client(), nil)
		ad.WorkspaceRoot = "/profiles/ws"
		ad.FS = fs
		ad.Clock = instantClock{t: time.Now()}
		var acked []string
		out, err := ad.Execute(context.Background(), domain.ProviderAttempt{ID: "att-denial-ok"}, nil, nil, func(p work.ProviderProgress) error {
			acked = append(acked, p.RequestID)
			return nil
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(fake.submitCalls).To(Equal(2))
		// N1: ack only turn 1; follow-up turn ID lives inside DolgoraeSessionAudit.
		Expect(acked).To(HaveLen(1))
		Expect(out.RequestID).To(Equal(acked[0]))
		Expect(out.State).To(Equal("result_saved"))
		// N3: remote close/purge is deferred to AfterSave until durable save succeeds.
		Expect(fake.closeCalls).To(Equal(0))
		Expect(fake.purgeCalls).To(Equal(0))
		Expect(out.AfterSave).NotTo(BeNil())
		afterTR, afterErr := out.AfterSave(context.Background())
		Expect(afterErr).NotTo(HaveOccurred())
		Expect(fake.closeCalls).To(Equal(1))
		Expect(fake.purgeCalls).To(Equal(1))
		Expect(afterTR.Dolgorae.DenialFollowUp).To(BeTrue())
		Expect(afterTR.Dolgorae.FollowUpTurnID).NotTo(BeEmpty())
		Expect(afterTR.Dolgorae.FollowUpTurnID).NotTo(Equal(out.RequestID))
		Expect(afterTR.Dolgorae.DenialNoOutput).To(BeFalse())
		body, _ := io.ReadAll(out.Body)
		_ = out.Body.Close()
		Expect(string(body)).To(ContainSubstring("final answer"))

		// 2. completed_after_denial followed by completed_after_denial -> failed without output, unconfirmed purge flagged.
		fake2 := newFakeDolgorae()
		fake2.turnSequence = []string{"completed_after_denial", "completed_after_denial"}
		fake2.purgeConfirmed = false
		ad2 := NewAdapter(domain.ProviderAgy, fake2.client(), nil)
		ad2.WorkspaceRoot = "/profiles/ws"
		ad2.FS = fs
		ad2.Clock = instantClock{t: time.Now()}
		out2, err := ad2.Execute(context.Background(), domain.ProviderAttempt{ID: "att-denial-fail"}, nil, nil, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(fake2.submitCalls).To(Equal(2))
		Expect(out2.State).To(Equal("failed"))
		Expect(out2.Reason).To(Equal("result_unavailable"))
		Expect(out2.Transport.Dolgorae.DenialFollowUp).To(BeTrue())
		Expect(out2.Transport.Dolgorae.DenialNoOutput).To(BeTrue())
		Expect(out2.Transport.Dolgorae.Purge.Confirmed).To(BeFalse())
		Expect(out2.Transport.CleanupState).To(Equal("purge_unconfirmed"))

		// 3. Lost SubmitTurn response -> outcome_unknown, zero duplicate turns, session left OPEN (F4).
		fake3 := newFakeDolgorae()
		fake3.submitErr = errors.New("lost")
		ad3 := NewAdapter(domain.ProviderClaude, fake3.client(), nil)
		ad3.WorkspaceRoot = "/profiles/ws"
		ad3.FS = fs
		out3, err := ad3.Execute(context.Background(), domain.ProviderAttempt{ID: "att-lost"}, nil, nil, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(fake3.submitCalls).To(Equal(1))
		Expect(out3.State).To(Equal("outcome_unknown"))
		Expect(out3.Reason).To(Equal("transport_unknown"))
		Expect(out3.LocalClosed).To(BeFalse())
		Expect(fake3.closeCalls).To(Equal(0))
		Expect(fake3.purgeCalls).To(Equal(0))

		// 4. Native error code preserved (N14); BAD_REQUEST mentioning "context" is NOT provider_context_limit (F1).
		fake4 := newFakeDolgorae()
		fake4.createErrCode = "DRIVER_UNSUPPORTED"
		fake4.createErrNative = "ACP_E_32000"
		ad4 := NewAdapter(domain.ProviderAgy, fake4.client(), nil)
		ad4.WorkspaceRoot = "/profiles/ws"
		ad4.FS = fs
		out4, err := ad4.Execute(context.Background(), domain.ProviderAttempt{ID: "att-err"}, nil, nil, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(out4.State).To(Equal("failed"))
		Expect(out4.Transport.Dolgorae.NativeErrorCode).To(Equal("ACP_E_32000"))

		badCtxReason, _ := mapError(&APIError{HTTPStatus: 400, Code: "BAD_REQUEST", Message: "invalid context_ref"})
		Expect(badCtxReason).To(Equal("provider_failed"))

		// 5. F12: Artifact-backed >256 KiB turn result fetched in chunks with SHA-256 verification.
		big := bytes.Repeat([]byte("A"), 300*1024)
		sum := sha256.Sum256(big)
		fakeArt := newFakeDolgorae()
		fakeArt.turnSequence = []string{"completed"}
		fakeArt.artifactID = "art-big"
		fakeArt.artifactBytes = big
		fakeArt.artifactSHA = hex.EncodeToString(sum[:])
		adArt := NewAdapter(domain.ProviderCodex, fakeArt.client(), nil)
		adArt.WorkspaceRoot = "/profiles/ws"
		adArt.FS = fs
		adArt.Clock = instantClock{t: time.Now()}
		origServe := fakeArt.ServeHTTP
		_ = origServe
		// Trigger artifact branch by clearing inline text map after turn submission.
		artClient := NewClient(handlerRoundTripper{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/result") {
				fakeArt.mu.Lock()
				delete(fakeArt.turnResults, "turn-1")
				fakeArt.mu.Unlock()
			}
			fakeArt.ServeHTTP(w, r)
		})})
		adArt.Client = artClient
		artOut, artErr := adArt.Execute(context.Background(), domain.ProviderAttempt{ID: "att-art"}, nil, nil, nil)
		Expect(artErr).NotTo(HaveOccurred())
		Expect(artOut.State).To(Equal("result_saved"))
		Expect(fakeArt.artifactReads).To(Equal(2))
		artBody, _ := io.ReadAll(artOut.Body)
		_ = artOut.Body.Close()
		Expect(artBody).To(Equal(big))

		// 6. Cancel calls interrupt endpoint and bounds waitTurn (F15).
		ad4.registerActive("att-active", "sess-1", "turn-1")
		Expect(ad4.Cancel(context.Background(), domain.ProviderAttempt{ID: "att-active"})).To(Succeed())
		Expect(fake4.interruptCalls).To(Equal(1))

		fakeStuck := newFakeDolgorae()
		fakeStuck.sessions["sess-stuck"] = &SessionSnapshot{SessionID: "sess-stuck", Status: "active"}
		fakeStuck.turns["sess-stuck"] = []*TurnRecord{{TurnID: "turn-stuck", SessionID: "sess-stuck", Status: "running"}}
		adStuck := NewAdapter(domain.ProviderClaude, fakeStuck.client(), nil)
		adStuck.Clock = instantClock{t: time.Now()}
		adStuck.InterruptWaitPolls = 3
		adStuck.registerActive("att-stuck", "sess-stuck", "turn-stuck")
		Expect(adStuck.Cancel(context.Background(), domain.ProviderAttempt{ID: "att-stuck"})).To(Succeed())
		_, waitErr := adStuck.waitTurn(context.Background(), fakeStuck.client(), "att-stuck", "sess-stuck", "turn-stuck")
		Expect(waitErr).To(HaveOccurred())
	})

	It("enforces exit_proof as an unoverridable capture condition (T-012-05-08)", func() {
		Expect(EvaluateExitProof(nil).WorkspaceCaptureAllowed).To(BeFalse())
		Expect(EvaluateExitProof(&ExitProof{LeaderExit: LeaderExitStatus{Kind: "code", Code: intPtr(0)}, PGIDEmpty: "empty"}).WorkspaceCaptureAllowed).To(BeTrue())
		Expect(EvaluateExitProof(&ExitProof{LeaderExit: LeaderExitStatus{Kind: "signal", Signal: intPtr(15)}, PGIDEmpty: "empty"}).WorkspaceCaptureAllowed).To(BeTrue())
		Expect(EvaluateExitProof(&ExitProof{LeaderExit: LeaderExitStatus{Kind: "unknown"}, PGIDEmpty: "empty"}).WorkspaceCaptureAllowed).To(BeFalse())
		Expect(EvaluateExitProof(&ExitProof{LeaderExit: LeaderExitStatus{Kind: "code", Code: intPtr(0)}, PGIDEmpty: "not_empty"}).WorkspaceCaptureAllowed).To(BeFalse())
		Expect(EvaluateExitProof(&ExitProof{LeaderExit: LeaderExitStatus{Kind: "code", Code: intPtr(0)}, PGIDEmpty: "unknown"}).WorkspaceCaptureAllowed).To(BeFalse())
	})

	It("registers all three providers under transport_id dolgorae, reports unknown auth, checks SemVer, and parses SSE frames (F14)", func() {
		fake := newFakeDolgorae()
		fake.sseBody = "id: 1\nevent: turn_started\ndata: {\"ok\":true}\n\nevent: heartbeat\ndata: {}\n\n"
		reg := NewRegistry(RegistryOptions{Client: fake.client()})
		for _, pid := range []string{domain.ProviderCodex, domain.ProviderClaude, domain.ProviderAgy} {
			entry, ok := reg.Lookup(pid)
			Expect(ok).To(BeTrue())
			Expect(entry.Declaration.TransportID).To(Equal(domain.TransportDolgorae))
		}
		statuses := reg.StatusList(context.Background())
		Expect(statuses.Items).To(HaveLen(3))
		for _, st := range statuses.Items {
			Expect(st.State).To(Equal("ready"))
			Expect(st.TransportID).To(Equal(domain.TransportDolgorae))
			Expect(st.Authentication).To(Equal("unknown"))
		}

		Expect(meetsMinimumVersion("0.179.0", "0.179.0")).To(BeTrue())
		Expect(meetsMinimumVersion("0.180.1", "0.179.0")).To(BeTrue())
		Expect(meetsMinimumVersion("0.178.9", "0.179.0")).To(BeFalse())
		Expect(meetsMinimumVersion("0.179.0-rc.1", "0.179.0")).To(BeFalse())
		Expect(meetsMinimumVersion("0.179.0+build.1", "0.179.0")).To(BeFalse())
		// N2: raw --version strings extracted before strict SemVer check.
		Expect(meetsMinimumVersion("codex-cli 0.179.0", "0.179.0")).To(BeTrue())
		Expect(meetsMinimumVersion("2.1.356 (Claude Code)", "2.1.356")).To(BeTrue())
		Expect(meetsMinimumVersion("codex-cli 0.178.9", "0.179.0")).To(BeFalse())
		Expect(meetsMinimumVersion("2.1.356-rc.1 (Claude Code)", "2.1.356")).To(BeFalse())

		// N7: legacy Codex fallback validates pre-existing attempts without Dolgorae audit.
		legacyDecl := domain.ProviderDeclaration{
			ID:               domain.ProviderCodex,
			TransportID:      "codex-app-server",
			Version:          "0.164.0",
			RequireBinarySHA: false,
			AuthModes:        []string{"chatgpt"},
			ApprovalPolicies: []string{"never"},
		}
		regWithLegacy := NewRegistry(RegistryOptions{Client: fake.client(), LegacyCodexFallback: &legacyDecl})
		codexEntry, ok := regWithLegacy.Lookup(domain.ProviderCodex)
		Expect(ok).To(BeTrue())
		Expect(codexEntry.Declaration.AllowsAuthMode("chatgpt")).To(BeFalse())
		Expect(codexEntry.Declaration.ValidateTransport(domain.ProviderTransport{
			Provider:   domain.ProviderCodex,
			Version:    "0.164.0",
			PreparedAt: "2026-12-24T00:00:00Z",
			AuthMode:   "chatgpt",
			Approval:   "never",
		})).To(Succeed())

		var events []SSEEvent
		Expect(fake.client().StreamEvents(context.Background(), "sess-1", "", func(ev SSEEvent) error {
			events = append(events, ev)
			return nil
		})).To(Succeed())
		Expect(events).To(HaveLen(2))
		Expect(events[0].ID).To(Equal("1"))
		Expect(events[0].Event).To(Equal("turn_started"))
		Expect(events[1].ID).To(BeEmpty())
		Expect(events[1].Event).To(Equal("heartbeat"))
	})

	It("N3: emits shared default maintenance rules and closed schema verbatim matching codex", func() {
		inv := domain.ProviderInvocation{
			Prompt: `{"focal_unit":"u01"}`,
			Maintenance: &domain.MaintenanceInvocation{
				UnitKind:   "version",
				ProjectID:  "p1",
				DocumentID: "d1",
				VersionID:  "v1",
				SourceMode: "explanation_only",
			},
		}
		prompt, obs, err := buildMaintenancePrompt(context.Background(), nil, nil, domain.ProviderAttempt{ID: "a1", JobID: "j1"}, inv, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(obs).To(BeEmpty())
		Expect(prompt).To(ContainSubstring(domain.DefaultMaintenanceRules()))
		Expect(prompt).To(ContainSubstring(string(domain.DefaultMaintenanceSchema())))
		Expect(prompt).To(ContainSubstring(`"target_version_id"`))
		Expect(prompt).To(ContainSubstring(`"relation_type"`))
		Expect(prompt).To(ContainSubstring(`"content_gaps"`))
	})
})
