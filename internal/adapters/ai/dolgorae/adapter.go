package dolgorae

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

const (
	// CallerMCPServerName is the reserved name for Haeryong's manager MCP server.
	CallerMCPServerName = "haeryong-manager"
	// denialFollowUpPrompt is submitted exactly once after a turn ends by a denied request.
	denialFollowUpPrompt = "Your previous turn ended after a denied request without producing a final answer. Provide your final answer using only the allowed tools and workspace."
	// defaultInterruptWaitTimeout bounds polling after InterruptTurn (F15, N4).
	defaultInterruptWaitTimeout = 5 * time.Second
)

// NoteMessage represents one scoped note posted to Dolgorae's mailbox before turn 1.
type NoteMessage struct {
	Subject string
	Body    string
}

// Adapter implements work.ProviderDriver for a single final model provider
// (codex, claude, or agy) reached through Haeryong's owned Dolgorae daemon.
type Adapter struct {
	ProviderID           string
	DriverID             string
	MinVersion           string
	Client               *Client
	Supervisor           *Supervisor
	Store                app.Store
	Bytes                ObjectReader
	Clock                Clock
	FS                   FileSystem
	WorkspaceRoot        string
	ConfigFunc           func() (domain.DolgoraeConfig, error)
	PollInterval         time.Duration
	InterruptWaitTimeout time.Duration
	InterruptWaitPolls   int
	Secrets              []string
	EnableMailboxTools   bool

	// Optional hooks for manager/workspace-writing flows (TASK-012-06).
	CallerMCP           func(sessionKind string) *McpServerInjection
	CallerMCPFor        func(ctx context.Context, att domain.ProviderAttempt, sessionKind string) (*McpServerInjection, func(), error)
	ComposeInstructions func(ctx context.Context, inv domain.ProviderInvocation) (name, text string, err error)
	NotesFor            func(ctx context.Context, a domain.ProviderAttempt, inv domain.ProviderInvocation) ([]NoteMessage, error)
	OnMailboxNotes      func(ctx context.Context, att domain.ProviderAttempt, notes []CollectedNote) error
	OnAttemptFacts      func(ctx context.Context, att domain.ProviderAttempt, facts domain.ManagerAttemptFacts) error
	OnWorkspaceCaptured func(ctx context.Context, att domain.ProviderAttempt, resultDir string, removedPaths []string, exitProof *domain.DolgoraeExitProof) (string, error)
	ReadRootsFor        func(sessionKind string) []string

	mu     sync.Mutex
	active map[string]activeSession
}

type activeSession struct {
	sessionID   string
	turnID      string
	interrupted bool
}

// NewAdapter constructs an Adapter for providerID (codex, claude, or agy).
func NewAdapter(providerID string, client *Client, sup *Supervisor) *Adapter {
	driverID, minVer, _ := domain.DolgoraeDriverForProvider(providerID)
	return &Adapter{
		ProviderID:           providerID,
		DriverID:             driverID,
		MinVersion:           minVer,
		Client:               client,
		Supervisor:           sup,
		Clock:                realClock{},
		FS:                   realFS{},
		PollInterval:         20 * time.Millisecond,
		InterruptWaitTimeout: defaultInterruptWaitTimeout,
		active:               map[string]activeSession{},
	}
}

func (a *Adapter) now() time.Time {
	if a.Clock != nil {
		return a.Clock.Now()
	}
	return time.Now()
}

func (a *Adapter) after(d time.Duration) <-chan time.Time {
	if a.Clock != nil {
		return a.Clock.After(d)
	}
	return time.After(d)
}

func (a *Adapter) pollInterval() time.Duration {
	if a.PollInterval > 0 {
		return a.PollInterval
	}
	return 20 * time.Millisecond
}

func (a *Adapter) fsys() FileSystem {
	if a.FS != nil {
		return a.FS
	}
	return realFS{}
}

func (a *Adapter) client() *Client {
	if a.Client != nil {
		return a.Client
	}
	if a.Supervisor != nil {
		return a.Supervisor.Client()
	}
	return nil
}

func (a *Adapter) collectSecrets(extra ...string) []string {
	var out []string
	if len(a.Secrets) > 0 {
		out = append(out, a.Secrets...)
	}
	if cli := a.client(); cli != nil && len(cli.Secrets) > 0 {
		out = append(out, cli.Secrets...)
	}
	for _, s := range extra {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (a *Adapter) config() (domain.DolgoraeConfig, error) {
	if a.ConfigFunc != nil {
		return a.ConfigFunc()
	}
	return domain.DolgoraeConfig{
		EnabledProviders: map[string]bool{
			domain.ProviderCodex:  true,
			domain.ProviderClaude: true,
			domain.ProviderAgy:    true,
		},
		Defaults: map[string]string{
			domain.SessionKindJudgment:         domain.ProviderCodex,
			domain.SessionKindManager:          domain.ProviderCodex,
			domain.SessionKindWorkspaceWriting: domain.ProviderCodex,
		},
		GateApprovals: map[string][]string{
			domain.ProviderCodex: domain.StandingCodexGateApprovals(),
			domain.ProviderAgy:   domain.StandingAgyGateApprovals(),
		},
		StandingAgyApplied: true,
	}, nil
}

func (a *Adapter) ensureWorkspace(attID string, inv domain.ProviderInvocation) (string, error) {
	if inv.CWD != "" && filepath.IsAbs(inv.CWD) {
		if err := a.fsys().MkdirAll(inv.CWD, 0o700); err != nil {
			return "", err
		}
		return inv.CWD, nil
	}
	base := a.WorkspaceRoot
	if base == "" && a.Supervisor != nil && a.Supervisor.HomeDir() != "" {
		base = filepath.Join(filepath.Dir(a.Supervisor.HomeDir()), "workspaces")
	}
	if base == "" {
		return "", errors.New("dolgorae workspace directory is not configured")
	}
	dir := filepath.Join(base, attID)
	if err := a.fsys().MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// Execute runs one gated Dolgorae session for attempt att:
//  1. Verify supervisor readiness, provider enablement, and supported invocation shape.
//  2. Create a private per-attempt workspace directory (never /workspace).
//  3. Create session with constraints matching active owner approvals.
//  4. Evaluate ALL gates and persist pre-turn audit BEFORE sending turn 1.
//  5. Post optional mailbox notes.
//  6. Invoke beforeSend fence immediately before SubmitTurn.
//  7. Wait for terminal status; send exactly ONE follow-up turn after denial.
//  8. On terminal outcomes, close session, evaluate exit_proof, and confirm purge.
//     On outcome_unknown, leave session OPEN so Reconcile can recover it (F4).
func (a *Adapter) Execute(
	ctx context.Context,
	att domain.ProviderAttempt,
	inputs []domain.ProviderInput,
	beforeSend func() error,
	ack func(work.ProviderProgress) error,
) (work.ProviderOutcome, error) {
	out := work.ProviderOutcome{
		State:       "failed",
		Reason:      "provider_unavailable",
		LocalClosed: true,
	}

	cli := a.client()
	if cli == nil {
		return out, nil
	}
	if a.Supervisor != nil && !a.Supervisor.Ready() {
		return out, nil
	}

	cfg, err := a.config()
	if err != nil {
		return out, nil
	}
	if !cfg.ProviderEnabled(a.ProviderID) {
		out.Reason = "provider_unavailable"
		return out, nil
	}

	inv, disclosure, err := a.loadInvocationAndDisclosure(ctx, att, inputs)
	if err != nil {
		out.Reason = "source_unavailable"
		return out, nil
	}
	// Refuse unsupported or unwired payload shapes before sending any turn.
	if inv.PromptRef != nil && inv.Question == nil && inv.Generation == nil {
		out.Reason = "provider_unavailable"
		return out, nil
	}
	if (inv.Question != nil || inv.Generation != nil || len(inputs) > 0) && (a.Bytes == nil || a.Store == nil) {
		out.Reason = "provider_unavailable"
		return out, nil
	}

	sessionKind := resolveSessionKind(inv)
	cwd, err := a.ensureWorkspace(att.ID, inv)
	if err != nil {
		out.Reason = "provider_unavailable"
		return out, nil
	}

	// Load persona metadata (instructions + web_search toggle) when referenced.
	personaInstr := ""
	personaWebSearch := false
	if inv.Session != nil && inv.Session.PersonaID != "" && a.Store != nil {
		if storedCfg, cErr := a.Store.Configuration(ctx); cErr == nil {
			var parsed struct {
				Personas domain.PersonasConfig `json:"personas"`
			}
			if json.Unmarshal(storedCfg.Value, &parsed) == nil {
				if p, ok := parsed.Personas.Items[inv.Session.PersonaID]; ok {
					personaInstr = p.Instructions
					if p.WebSearch != nil && *p.WebSearch {
						personaWebSearch = true
					}
				}
			}
		}
	}
	requestWebSearch := personaWebSearch || (inv.Session != nil && inv.Session.WebSearch)

	// Prepare typed prompt text, observed inputs, and transport metadata BEFORE
	// creating the session so bad local inputs fail cleanly without opening a session.
	turnText := inv.Prompt
	frameSHA := ""
	var observedInputs []domain.ProviderInput
	var questionTR *domain.QuestionTransport
	var generationTR *domain.GenerationTransport
	var reorgBaseVersionID string
	var reorgDocumentID string
	if inv.Session != nil {
		reorgBaseVersionID = inv.Session.BaseVersionID
		reorgDocumentID = inv.Session.DocumentID
	}

	switch {
	case inv.Question != nil:
		promptText, sha, obs, qErr := buildQuestionPrompt(ctx, a.Store, a.Bytes, att, inv, inputs)
		if qErr != nil {
			out.Reason = "source_unavailable"
			return out, nil
		}
		turnText = promptText
		frameSHA = sha
		observedInputs = obs
		q := inv.Question
		questionTR = &domain.QuestionTransport{
			QuestionID:  q.QuestionID,
			Text:        *inv.PromptRef,
			Context:     q.Context,
			Explanation: q.Explanation,
			SourceMode:  q.SourceMode,
		}
	case inv.Generation != nil:
		// Check base currency for reorganization before populating workspace.
		if baseVerID, docID := generationBaseVersion(ctx, a.Store, att.JobID); baseVerID != "" {
			reorgBaseVersionID = baseVerID
			reorgDocumentID = docID
			if _, pErr := PopulateBaseVersion(ctx, a.Store, a.Bytes, docID, baseVerID, filepath.Join(cwd, "result")); pErr != nil {
				if errors.Is(pErr, domain.ErrManagerStaleBase) {
					out.Reason = "result_unavailable"
				} else {
					out.Reason = "source_unavailable"
				}
				return out, nil
			}
		}
		promptText, gt, obs, gErr := buildGenerationPrompt(ctx, a.Store, a.Bytes, att, cwd, inv, inputs)
		if gErr != nil {
			out.Reason = "source_unavailable"
			return out, nil
		}
		turnText = promptText
		generationTR = gt
		observedInputs = obs
	case inv.Maintenance != nil:
		promptText, obs, mErr := buildMaintenancePrompt(ctx, a.Store, a.Bytes, att, inv, inputs)
		if mErr != nil {
			out.Reason = "source_unavailable"
			return out, nil
		}
		turnText = promptText
		observedInputs = obs
	case sessionKind == domain.SessionKindWorkspaceWriting && reorgBaseVersionID != "":
		if _, pErr := PopulateBaseVersion(ctx, a.Store, a.Bytes, reorgDocumentID, reorgBaseVersionID, filepath.Join(cwd, "result")); pErr != nil {
			if errors.Is(pErr, domain.ErrManagerStaleBase) {
				out.Reason = "result_unavailable"
			} else {
				out.Reason = "source_unavailable"
			}
			return out, nil
		}
		if len(inputs) > 0 {
			extra, obs, iErr := buildCapturedInputBlocks(ctx, a.Store, a.Bytes, att, inputs)
			if iErr != nil {
				out.Reason = "source_unavailable"
				return out, nil
			}
			turnText += extra
			observedInputs = obs
		}
	case sessionKind == domain.SessionKindWorkspaceWriting:
		if err := a.fsys().MkdirAll(filepath.Join(cwd, "result"), 0o700); err != nil {
			out.Reason = "provider_unavailable"
			return out, nil
		}
		if len(inputs) > 0 {
			extra, obs, iErr := buildCapturedInputBlocks(ctx, a.Store, a.Bytes, att, inputs)
			if iErr != nil {
				out.Reason = "source_unavailable"
				return out, nil
			}
			turnText += extra
			observedInputs = obs
		}
	default:
		if len(inputs) > 0 {
			extra, obs, iErr := buildCapturedInputBlocks(ctx, a.Store, a.Bytes, att, inputs)
			if iErr != nil {
				out.Reason = "source_unavailable"
				return out, nil
			}
			turnText += extra
			observedInputs = obs
		}
	}

	var mcpInjection *McpServerInjection
	var mcpCleanup func()
	var secretList []string
	useCallerMCP := sessionKind == domain.SessionKindManager
	callerMCPName := ""
	if a.CallerMCPFor != nil && (sessionKind == domain.SessionKindManager || sessionKind == domain.SessionKindWorkspaceWriting) {
		srv, cleanup, mErr := a.CallerMCPFor(ctx, att, sessionKind)
		if mErr != nil {
			out.Reason = "provider_unavailable"
			return out, nil
		}
		if cleanup != nil {
			mcpCleanup = cleanup
			defer mcpCleanup()
		}
		if srv != nil {
			mcpInjection = srv
			useCallerMCP = true
			callerMCPName = srv.Name
			for _, v := range srv.Env {
				secretList = append(secretList, v)
			}
		}
	} else if a.CallerMCP != nil {
		if srv := a.CallerMCP(sessionKind); srv != nil {
			mcpInjection = srv
			useCallerMCP = true
			callerMCPName = srv.Name
			for _, v := range srv.Env {
				secretList = append(secretList, v)
			}
		}
	}
	if useCallerMCP && callerMCPName == "" {
		callerMCPName = CallerMCPServerName
	}
	secrets := a.collectSecrets(secretList...)

	var readRoots []string
	if a.ReadRootsFor != nil {
		readRoots = a.ReadRootsFor(sessionKind)
	}

	gateIn := GateInput{
		ProviderID:       a.ProviderID,
		SessionKind:      sessionKind,
		RequestWebSearch: requestWebSearch,
		UseCallerMCP:     useCallerMCP,
		CallerMCPServer:  callerMCPName,
		ReadRoots:        readRoots,
		Approvals:        cfg.ApprovalMap(a.ProviderID),
	}
	constraints, requireMCPVerify := BuildSessionConstraints(gateIn)

	callerRef := CallerRef(att.ID)
	driverID := a.DriverID
	createReq := CreateSessionRequest{
		Workspace:      cwd,
		Driver:         &driverID,
		Access:         accessForSessionKind(sessionKind),
		ApprovalPolicy: "auto_deny",
		ContextRefs:    []string{callerRef},
		Constraints:    constraints,
		MCPServers:     []McpServerInjection{},
	}
	if sessionKind == domain.SessionKindWorkspaceWriting {
		createReq.OutputSchema = WorkspaceOutputSchema()
	}
	if sessionKind == domain.SessionKindManager && (a.EnableMailboxTools || a.OnMailboxNotes != nil) && mcpInjection != nil {
		createReq.MailboxTools = "self_only"
	}
	if inv.Model != "" {
		m := inv.Model
		createReq.Model = &m
	}
	if inv.Effort != "" {
		e := inv.Effort
		createReq.Effort = &e
	}
	if mcpInjection != nil {
		createReq.MCPServers = []McpServerInjection{*mcpInjection}
		reqVerify := requireMCPVerify
		createReq.RequireMCPAttachVerification = &reqVerify
	}
	if a.ComposeInstructions != nil {
		name, text, cErr := a.ComposeInstructions(ctx, inv)
		if cErr == nil && text != "" {
			if name == "" {
				name = "haeryong-" + sessionKind
			}
			createReq.InlineInstructions = &InlineInstructions{Name: name, Text: text}
		}
	} else if inv.Session != nil && inv.Session.SessionKind != "" {
		text, _, composeErr := domain.ComposeSessionInstructions(inv.Session.SessionKind, personaInstr)
		if composeErr == nil && text != "" {
			createReq.InlineInstructions = &InlineInstructions{
				Name: "haeryong-" + inv.Session.SessionKind,
				Text: text,
			}
		}
	}

	preparedAt := a.now().UTC().Format(time.RFC3339Nano)
	snap, err := cli.CreateSession(ctx, createReq)
	if err != nil {
		reason, nativeCode := mapError(err)
		out.Reason = reason
		audit := domain.DolgoraeSessionAudit{
			TransportID:     domain.TransportDolgorae,
			DriverID:        a.DriverID,
			SessionKind:     sessionKind,
			CallerRef:       callerRef,
			DaemonBinary:    a.daemonBinary(),
			GatesPassed:     false,
			RefusalReason:   reason,
			NativeErrorCode: nativeCode,
		}
		tr := a.buildTransport(preparedAt, cwd, inv, disclosure, audit)
		out.Transport = &tr
		persistErr := a.persistTransport(ctx, att.ID, tr)
		return out, persistErr
	}
	out.SessionID = snap.SessionID

	// Evaluate EVERY gate BEFORE sending turn 1 (T-012-05-02, T-012-05-03).
	eval := EvaluateGates(gateIn, snap.EffectiveSettings)
	audit := domain.DolgoraeSessionAudit{
		TransportID:       domain.TransportDolgorae,
		DriverID:          a.DriverID,
		SessionKind:       sessionKind,
		CallerRef:         callerRef,
		DaemonBinary:      a.daemonBinary(),
		DriverBinary:      eval.DriverBinary,
		EffectiveSettings: eval.EffectiveSettings,
		Gates:             eval.Outcomes,
		GatesPassed:       eval.Passed,
		RefusalReason:     eval.RefusalReason,
	}
	if snap.InstructionName != nil {
		audit.InstructionName = *snap.InstructionName
	}
	if snap.InstructionSHA256 != nil {
		audit.InstructionSHA256 = *snap.InstructionSHA256
	}
	if snap.EffectiveSettings.WebSearch.Value != nil && *snap.EffectiveSettings.WebSearch.Value {
		audit.WebSearchPresent = true
	}

	baseTR := a.buildTransport(preparedAt, cwd, inv, disclosure, audit)
	if frameSHA != "" {
		baseTR.FrameSHA = frameSHA
	}
	if questionTR != nil {
		qt := *questionTR
		baseTR.Question = &qt
	}
	if generationTR != nil {
		gt := *generationTR
		baseTR.Generation = &gt
	}
	if snap.EffectiveSettings.AuthMode.Value != "" {
		baseTR.AuthMode = snap.EffectiveSettings.AuthMode.Value
	}
	if eval.DriverBinary.Version != "" {
		baseTR.Version = eval.DriverBinary.Version
	}
	if len(eval.DriverBinary.SHA256) == 64 {
		baseTR.BinarySHA = eval.DriverBinary.SHA256
	}
	baseTR.SetupThread = snap.SessionID

	// Helper for terminal outcomes: closes session (unless already closed),
	// evaluates exit_proof, purges, and surfaces any transport-persistence error.
	sessionClosed := false
	buildClosedTransport := func(closeCtx context.Context) (*domain.ProviderTransport, error) {
		if !sessionClosed {
			sessionClosed = true
			if closed, closeErr := cli.CloseSession(closeCtx, snap.SessionID); closeErr == nil {
				audit.ExitProof = EvaluateExitProof(closed.ExitProof)
			} else {
				audit.ExitProof = EvaluateExitProof(nil)
			}
		}
		audit.Purge = a.purgeSession(closeCtx, cli, snap.SessionID, secrets)
		tr := baseTR
		auditCopy := audit
		tr.Dolgorae = &auditCopy
		tr.FinishedAt = a.now().UTC().Format(time.RFC3339Nano)
		tr.LocalClosed = true
		if audit.Purge != nil && audit.Purge.Confirmed {
			tr.CleanupState = "drained"
			if tr.Generation != nil && tr.Generation.CapturedAt == "" && tr.Generation.PublicFinalSHA != "" {
				tr.Generation.CapturedAt = a.now().UTC().Format(time.RFC3339Nano)
			}
		} else {
			tr.CleanupState = "purge_unconfirmed"
			if audit.Purge != nil {
				tr.CleanupReason = audit.Purge.Error
			}
		}
		out.Transport = &tr
		err := a.persistTransport(closeCtx, att.ID, tr)
		return &tr, err
	}
	finishSession := func() error {
		_, err := buildClosedTransport(context.WithoutCancel(ctx))
		return err
	}

	// Helper for outcome_unknown: keeps session OPEN so Reconcile can recover it
	// via caller reference without prematurely purging prompts/outputs (F4).
	leaveOpen := func() error {
		tr := baseTR
		auditCopy := audit
		tr.Dolgorae = &auditCopy
		tr.LocalClosed = false
		tr.CleanupState = "unknown"
		out.LocalClosed = false
		out.Transport = &tr
		return a.persistTransport(context.WithoutCancel(ctx), att.ID, tr)
	}

	// Persist pre-turn audit BEFORE sending turn 1; abort on persistence failure (F2).
	if err := a.persistTransport(ctx, att.ID, baseTR); err != nil {
		out.State = "failed"
		out.Reason = "provider_unavailable"
		return out, errors.Join(err, finishSession())
	}

	if !eval.Passed {
		out.State = "failed"
		out.Reason = eval.RefusalReason
		return out, finishSession()
	}

	// Deliver optional scoped notes via mailbox before turn 1 (N8, T-012-06-01).
	// Note bodies are NEVER embedded in SubmitTurnRequest.Text.
	if a.NotesFor != nil {
		notes, nErr := a.NotesFor(ctx, att, inv)
		if nErr != nil {
			out.State = "failed"
			out.Reason = "source_unavailable"
			return out, finishSession()
		}
		if len(notes) > MaxMailboxMessagesPerSession {
			out.State = "failed"
			out.Reason = "provider_failed"
			return out, finishSession()
		}
		for _, n := range notes {
			if len(n.Body) > MaxMailboxMessageBytes {
				out.State = "failed"
				out.Reason = "provider_context_limit"
				return out, finishSession()
			}
			var subj *string
			if n.Subject != "" {
				s := n.Subject
				subj = &s
			}
			if _, pErr := cli.PostMailbox(ctx, snap.SessionID, PostMailboxRequest{
				Kind:        "note",
				Subject:     subj,
				Body:        n.Body,
				ArtifactIDs: []string{},
			}); pErr != nil {
				reason, nativeCode := mapError(pErr)
				audit.NativeErrorCode = nativeCode
				out.State = "failed"
				out.Reason = reason
				return out, finishSession()
			}
		}
	}

	// Invoke send fence immediately before external turn submission.
	if beforeSend != nil {
		if err := beforeSend(); err != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				out.State = "cancelled"
				out.Reason = "cancel_before_dispatch"
			} else {
				out.State = "failed"
				out.Reason = "provider_unavailable"
			}
			return out, errors.Join(err, finishSession())
		}
	}

	accepted, err := cli.SubmitTurn(ctx, snap.SessionID, SubmitTurnRequest{Text: turnText})
	if err != nil {
		// Response may have been lost after server acceptance: mark unknown and
		// leave session open so Reconcile discovers it without duplicating turns (F4).
		_, nativeCode := mapError(err)
		audit.NativeErrorCode = nativeCode
		out.State = "outcome_unknown"
		out.Reason = "transport_unknown"
		return out, leaveOpen()
	}

	out.RequestID = accepted.TurnID
	a.registerActive(att.ID, snap.SessionID, accepted.TurnID)
	defer a.unregisterActive(att.ID)

	// Record input/skill acknowledgements strictly AFTER turn 1 is accepted (M9).
	acceptedAt := a.now().UTC().Format(time.RFC3339Nano)
	if baseTR.AcceptedAt == "" {
		baseTR.AcceptedAt = acceptedAt
	}
	if baseTR.Question != nil {
		baseTR.Question.PromptInputAcknowledged = true
		baseTR.Question.ExplanationInputAcknowledged = true
		baseTR.Question.ContextInputAcknowledged = baseTR.Question.Context != nil
	}
	if baseTR.Generation != nil {
		baseTR.Generation.SkillInputAcknowledged = true
		baseTR.Generation.PromptInputAcknowledged = baseTR.Generation.Prompt != nil
		baseTR.Generation.ReferencesAcknowledged = len(baseTR.Generation.References) > 0
	}

	if ack != nil {
		if err := ack(work.ProviderProgress{
			RequestID: accepted.TurnID,
			SessionID: snap.SessionID,
			Observed:  observedInputs,
		}); err != nil {
			out.State = "outcome_unknown"
			out.Reason = "transport_unknown"
			return out, errors.Join(err, leaveOpen())
		}
	}

	turnRec, err := a.waitTurn(ctx, cli, att.ID, snap.SessionID, accepted.TurnID)
	if err != nil {
		out.State = "outcome_unknown"
		out.Reason = "transport_unknown"
		return out, leaveOpen()
	}

	// Record delivered mailbox message IDs from turn 1 (T-012-06-01).
	deliveredIDs := append([]string(nil), turnRec.DeliveredMailboxMessageIDs...)

	// Handle completed_after_denial with EXACTLY ONE follow-up turn (T-012-05-05, F11).
	finalTurn := turnRec
	if turnRec.Status == "completed_after_denial" {
		audit.DenialFollowUp = true
		followUpAccepted, fErr := cli.SubmitTurn(ctx, snap.SessionID, SubmitTurnRequest{Text: denialFollowUpPrompt})
		if fErr != nil {
			_, nativeCode := mapError(fErr)
			audit.NativeErrorCode = nativeCode
			audit.DenialNoOutput = true
			out.State = "outcome_unknown"
			out.Reason = "transport_unknown"
			return out, leaveOpen()
		}
		// Keep turn 1's ID as the durable out.RequestID so ObserveProviderAttempt
		// never fails with ErrConflict; store turn 2 inside DolgoraeSessionAudit (N1).
		audit.FollowUpTurnID = followUpAccepted.TurnID
		a.registerActive(att.ID, snap.SessionID, followUpAccepted.TurnID)
		followUpRec, fErr := a.waitTurn(ctx, cli, att.ID, snap.SessionID, followUpAccepted.TurnID)
		if fErr != nil {
			out.State = "outcome_unknown"
			out.Reason = "transport_unknown"
			return out, leaveOpen()
		}
		deliveredIDs = append(deliveredIDs, followUpRec.DeliveredMailboxMessageIDs...)
		finalTurn = followUpRec
	}
	audit.DeliveredMailboxMessageIDs = dedupStrings(deliveredIDs)

	// Collect web search tool-activity events and session-authored mailbox notes
	// BEFORE purging the session (T-012-06-01, T-012-06-04, M3, M5).
	timelineItems, timelineComplete := a.collectTimeline(ctx, cli, snap.SessionID)
	if wsAct := ExtractWebSearchActivity(timelineItems, timelineComplete); wsAct != nil {
		audit.WebSearchActivity = wsAct
	}
	webSearchUsed := requestWebSearch || (audit.WebSearchActivity != nil && audit.WebSearchActivity.Used)

	if sessionKind == domain.SessionKindManager && a.OnMailboxNotes != nil {
		collected, mErr := a.collectSelfNotes(ctx, cli, snap.SessionID)
		if mErr != nil {
			out.State = "failed"
			out.Reason = "result_unavailable"
			return out, errors.Join(mErr, finishSession())
		}
		if len(collected) > 0 {
			if persistErr := a.OnMailboxNotes(ctx, att, collected); persistErr != nil {
				out.State = "failed"
				out.Reason = "result_unavailable"
				return out, errors.Join(persistErr, finishSession())
			}
			noteIDs := make([]string, 0, len(collected))
			for _, cn := range collected {
				noteIDs = append(noteIDs, cn.MessageID)
			}
			audit.CollectedNoteIDs = dedupStrings(noteIDs)
		}
	}

	leaveSessionOpen := false
	var zipTempPath string
	switch finalTurn.Status {
	case "completed", "completed_after_denial":
		if finalTurn.Status == "completed_after_denial" {
			audit.DenialNoOutput = true
			if a.OnAttemptFacts != nil {
				if fErr := a.OnAttemptFacts(ctx, att, domain.ManagerAttemptFacts{
					AttemptID:          att.ID,
					WebSearchRecorded:  webSearchUsed,
					EndedWithoutOutput: true,
				}); fErr != nil {
					out.State = "failed"
					out.Reason = "result_unavailable"
					return out, errors.Join(fErr, finishSession())
				}
			}
			out.State = "failed"
			out.Reason = "result_unavailable"
			break
		}
		text, assistantMsg, fetchErr := a.fetchTurnResult(ctx, cli, snap.SessionID, finalTurn.TurnID)
		if fetchErr != nil {
			out.CompletionObserved = true
			out.State = "outcome_unknown"
			out.Reason = "result_retrieval_pending"
			leaveSessionOpen = true
			break
		}
		if strings.TrimSpace(text) == "" && (assistantMsg == nil || len(assistantMsg.StructuredOutput) == 0) {
			if audit.DenialFollowUp {
				audit.DenialNoOutput = true
			}
			if a.OnAttemptFacts != nil {
				if fErr := a.OnAttemptFacts(ctx, att, domain.ManagerAttemptFacts{
					AttemptID:          att.ID,
					WebSearchRecorded:  webSearchUsed,
					EndedWithoutOutput: true,
				}); fErr != nil {
					out.State = "failed"
					out.Reason = "result_unavailable"
					return out, errors.Join(fErr, finishSession())
				}
			}
			out.State = "failed"
			out.Reason = "result_unavailable"
			break
		}
		if text == "" && assistantMsg != nil && len(assistantMsg.StructuredOutput) > 0 {
			text = string(assistantMsg.StructuredOutput)
		}

		// Workspace-writing capture requires confirmed exit proof (leader exit
		// AND pgid_empty == "empty") BEFORE reading or archiving workspace files.
		if sessionKind == domain.SessionKindWorkspaceWriting {
			wsOut, parseErr := ParseWorkspaceOutput(assistantMsg)
			if parseErr != nil {
				audit.WorkspaceCaptureError = parseErr.Error()
				out.State = "failed"
				out.Reason = "result_unavailable"
				break
			}
			audit.ChangedPaths = wsOut.ChangedPaths
			audit.RemovedPaths = wsOut.RemovedPaths

			// Close session NOW so exit_proof is evaluated BEFORE capture.
			sessionClosed = true
			if closed, closeErr := cli.CloseSession(context.WithoutCancel(ctx), snap.SessionID); closeErr == nil {
				audit.ExitProof = EvaluateExitProof(closed.ExitProof)
			} else {
				audit.ExitProof = EvaluateExitProof(nil)
			}
			if audit.ExitProof == nil || !audit.ExitProof.WorkspaceCaptureAllowed {
				if audit.ExitProof != nil {
					audit.WorkspaceCaptureError = audit.ExitProof.Reason
				} else {
					audit.WorkspaceCaptureError = "exit_proof_missing"
				}
				out.State = "failed"
				out.Reason = "result_unavailable"
				break
			}
			// Re-verify base version currency AND removed_paths against base (M1, M2).
			if reorgBaseVersionID != "" && a.Store != nil {
				stale := false
				baseFiles := map[string]bool{}
				_ = a.Store.Write(ctx, func(tx app.WriteTx) error {
					v, vErr := tx.PublishedVersion(reorgBaseVersionID)
					if vErr != nil {
						stale = true
						return nil
					}
					doc, dErr := tx.Document(v.DocumentID)
					if dErr != nil || doc.Lifecycle == "trash" || doc.Lifecycle == "purged" || doc.LatestVersionID != v.ID {
						stale = true
						return nil
					}
					after := ""
					for {
						rows, eErr := tx.Entries(v.ContentSetID, after, 128)
						if eErr != nil || len(rows) == 0 {
							break
						}
						for _, row := range rows {
							after = row.Path
							baseFiles[row.Path] = true
						}
						if len(rows) < 128 {
							break
						}
					}
					return nil
				})
				if stale {
					// Use allowed ObserveProviderAttempt reason (M2).
					audit.WorkspaceCaptureError = "stale_base_version"
					out.State = "failed"
					out.Reason = "result_unavailable"
					break
				}
				if rErr := ValidateRemovedPathsAgainstBase(wsOut.RemovedPaths, baseFiles); rErr != nil {
					audit.WorkspaceCaptureError = rErr.Error()
					out.State = "failed"
					out.Reason = "result_unavailable"
					break
				}
			}

			if inv.Generation != nil {
				finalSum := sha256.Sum256([]byte(text))
				baseTR.Generation.PublicFinalSHA = hex.EncodeToString(finalSum[:])
				baseTR.Generation.PublicFinalSize = int64(len(text))

				resultDir := filepath.Join(cwd, "result")
				tmpFile, tErr := os.CreateTemp(cwd, ".capture-*.zip")
				if tErr != nil {
					audit.WorkspaceCaptureError = tErr.Error()
					out.State = "failed"
					out.Reason = "result_unavailable"
					break
				}
				zipTempPath = tmpFile.Name()
				_, _, _, archErr := ArchiveWorkspaceResult(resultDir, wsOut.RemovedPaths, tmpFile, nil)
				syncErr := tmpFile.Sync()
				_, seekErr := tmpFile.Seek(0, io.SeekStart)
				if archErr != nil || syncErr != nil || seekErr != nil {
					_ = tmpFile.Close()
					_ = os.Remove(zipTempPath)
					zipTempPath = ""
					if archErr != nil {
						audit.WorkspaceCaptureError = archErr.Error()
					} else {
						audit.WorkspaceCaptureError = "workspace_archive_failed"
					}
					out.State = "failed"
					out.Reason = "result_unavailable"
					break
				}
				out.CompletionObserved = true
				out.State = "result_saved"
				out.Reason = ""
				out.Body = &tempFileReadCloser{File: tmpFile, path: zipTempPath}
				break
			}

			if a.OnWorkspaceCaptured != nil {
				draftID, capErr := a.OnWorkspaceCaptured(ctx, att, filepath.Join(cwd, "result"), wsOut.RemovedPaths, audit.ExitProof)
				if capErr != nil {
					audit.WorkspaceCaptureError = capErr.Error()
					out.State = "failed"
					out.Reason = "result_unavailable"
					break
				}
				audit.DraftID = draftID
			}
		}

		// Feed sticky safety facts (has_final_output, web_search_recorded) into manager settlement.
		if a.OnAttemptFacts != nil {
			if fErr := a.OnAttemptFacts(ctx, att, domain.ManagerAttemptFacts{
				AttemptID:         att.ID,
				WebSearchRecorded: webSearchUsed,
				HasFinalOutput:    true,
			}); fErr != nil {
				out.State = "failed"
				out.Reason = "result_unavailable"
				return out, errors.Join(fErr, finishSession())
			}
		}

		// Must be "result_saved" so ProviderCoordinator saves out.Body (F3).
		out.CompletionObserved = true
		out.State = "result_saved"
		out.Reason = ""
		out.Body = io.NopCloser(strings.NewReader(text))
	case "interrupted":
		out.State = "cancelled"
		out.Reason = "cancel_confirmed"
	case "failed":
		reason, nativeCode := mapTurnError(finalTurn)
		audit.NativeErrorCode = nativeCode
		out.State = "failed"
		out.Reason = reason
	default:
		// interrupted_unknown, unknown, or unrecognized status.
		out.State = "outcome_unknown"
		out.Reason = "transport_unknown"
		leaveSessionOpen = true
	}

	if leaveSessionOpen {
		return out, leaveOpen()
	}
	if out.State == "result_saved" {
		// Defer remote close + purge until ProviderCoordinator durably saves
		// out.Body (N3); a failed Put leaves the session open for recovery.
		out.LocalClosed = false
		out.Transport = &baseTR
		out.AfterSave = func(saveCtx context.Context) (*domain.ProviderTransport, error) {
			return buildClosedTransport(context.WithoutCancel(saveCtx))
		}
		return out, nil
	}
	return out, finishSession()
}

// Cancel requests interruption of the active Dolgorae turn for att.
func (a *Adapter) Cancel(ctx context.Context, att domain.ProviderAttempt) error {
	cli := a.client()
	if cli == nil {
		return domain.ErrReconciliation
	}
	a.mu.Lock()
	act, ok := a.active[att.ID]
	if !ok || act.sessionID == "" || act.turnID == "" {
		a.mu.Unlock()
		return domain.ErrReconciliation
	}
	act.interrupted = true
	a.active[att.ID] = act
	a.mu.Unlock()
	return cli.InterruptTurn(ctx, act.sessionID, act.turnID)
}

// Reconcile inspects Dolgorae turn status for att without submitting any turn.
// When outputAllowed is false (status-only reconciliation), it calls ONLY
// GET /v2/sessions/{id}/turns and never reads output bodies (T-012-05-03).
func (a *Adapter) Reconcile(ctx context.Context, att domain.ProviderAttempt, outputAllowed bool) (work.ProviderOutcome, error) {
	out := work.ProviderOutcome{
		State:       "outcome_unknown",
		Reason:      "provider_unavailable",
		RequestID:   att.RequestID,
		SessionID:   att.SessionID,
		LocalClosed: true,
	}
	cli := a.client()
	if cli == nil {
		return out, nil
	}
	if a.Supervisor != nil && !a.Supervisor.Ready() {
		return out, nil
	}

	sessionID := att.SessionID
	if sessionID == "" {
		sessions, err := cli.ListSessions(ctx, CallerRef(att.ID), "")
		if err != nil || len(sessions) == 0 {
			return out, nil
		}
		sessionID = sessions[0].SessionID
		out.SessionID = sessionID
	}

	turnsResp, err := cli.ListTurns(ctx, sessionID)
	if err != nil {
		out.Reason = "transport_unknown"
		return out, nil
	}
	if len(turnsResp.Turns) == 0 {
		out.Reason = "transport_unknown"
		return out, nil
	}

	// Keep turn 1's ID as the durable out.RequestID (never overwrite with turn 2's
	// ID, which fails ObserveProviderAttempt with ErrConflict) (N1).
	firstTurnIdx := len(turnsResp.Turns) - 1
	if att.RequestID != "" {
		for i := range turnsResp.Turns {
			if turnsResp.Turns[i].TurnID == att.RequestID {
				firstTurnIdx = i
				break
			}
		}
	}
	out.RequestID = turnsResp.Turns[firstTurnIdx].TurnID
	targetIdx := firstTurnIdx
	// If turn 1 ended completed_after_denial, inspect the subsequent follow-up
	// turn rather than treating turn 1 as a completed result (F11).
	if turnsResp.Turns[targetIdx].Status == "completed_after_denial" && targetIdx+1 < len(turnsResp.Turns) {
		targetIdx++
	}
	target := &turnsResp.Turns[targetIdx]
	followUpTurnID := ""
	if targetIdx != firstTurnIdx {
		followUpTurnID = target.TurnID
	}
	var reconciledExitProof *domain.DolgoraeExitProof
	attachReconcileAfterSave := func(trBase *domain.ProviderTransport) func(context.Context) (*domain.ProviderTransport, error) {
		if !outputAllowed {
			return nil
		}
		return func(saveCtx context.Context) (*domain.ProviderTransport, error) {
			closeCtx := context.WithoutCancel(saveCtx)
			// Reuse first CloseSession exit_proof when already closed during
			// workspace capture — Dolgorae returns ExitProof::unknown() on a
			// second close (N7).
			ep := reconciledExitProof
			if ep == nil {
				closed, closeErr := cli.CloseSession(closeCtx, sessionID)
				if closeErr == nil {
					ep = EvaluateExitProof(closed.ExitProof)
				} else {
					ep = EvaluateExitProof(nil)
				}
				reconciledExitProof = ep
			}
			purge := a.purgeSession(closeCtx, cli, sessionID, a.collectSecrets())
			if trBase == nil || trBase.Dolgorae == nil {
				return trBase, nil
			}
			cp := *trBase
			auditCopy := *trBase.Dolgorae
			if followUpTurnID != "" {
				auditCopy.DenialFollowUp = true
				auditCopy.FollowUpTurnID = followUpTurnID
			}
			auditCopy.ExitProof = ep
			auditCopy.Purge = purge
			cp.Dolgorae = &auditCopy
			cp.FinishedAt = a.now().UTC().Format(time.RFC3339Nano)
			cp.LocalClosed = true
			if purge != nil && purge.Confirmed {
				cp.CleanupState = "drained"
			} else {
				cp.CleanupState = "purge_unconfirmed"
				if purge != nil {
					cp.CleanupReason = purge.Error
				}
			}
			return &cp, nil
		}
	}

	now := a.now().UTC().Format(time.RFC3339Nano)
	switch target.Status {
	case "running":
		out.State = "outcome_unknown"
		out.Reason = "transport_unknown"
		out.Lookup = &domain.ProviderLookup{Source: "history", ObservedAt: now, BackendState: "inProgress", LocalClosed: true}
	case "completed_after_denial":
		// Do not read /result for completed_after_denial without a completed follow-up (F11).
		out.State = "failed"
		out.Reason = "result_unavailable"
		out.Lookup = &domain.ProviderLookup{Source: "history", ObservedAt: now, BackendState: "completed", LocalClosed: true}
		out.AfterSave = attachReconcileAfterSave(att.Transport)
	case "completed":
		out.Lookup = &domain.ProviderLookup{Source: "history", ObservedAt: now, BackendState: "completed", LocalClosed: true}
		out.CompletionObserved = true
		if !outputAllowed {
			// Status-only reconciliation: NEVER read output body (T-012-05-03).
			out.State = "failed"
			out.Reason = "result_unavailable"
			return out, nil
		}
		text, assistantMsg, rErr := a.fetchTurnResult(ctx, cli, sessionID, target.TurnID)
		if rErr != nil {
			out.State = "outcome_unknown"
			out.Reason = "result_retrieval_pending"
			return out, nil
		}
		if strings.TrimSpace(text) == "" && (assistantMsg == nil || len(assistantMsg.StructuredOutput) == 0) {
			out.State = "failed"
			out.Reason = "result_unavailable"
			out.AfterSave = attachReconcileAfterSave(att.Transport)
			return out, nil
		}
		// Collect self-authored mailbox notes before AfterSave purges the session.
		// On collection or persistence failure, leave the session OPEN (no purge)
		// and return outcome_unknown so notes are never silently lost (N6).
		reconcileKind := ""
		if att.Transport != nil && att.Transport.Dolgorae != nil {
			reconcileKind = att.Transport.Dolgorae.SessionKind
		}
		if reconcileKind == domain.SessionKindManager && a.OnMailboxNotes != nil {
			collected, mErr := a.collectSelfNotes(ctx, cli, sessionID)
			if mErr != nil {
				out.State = "outcome_unknown"
				out.Reason = "result_retrieval_pending"
				out.LocalClosed = false
				return out, mErr
			}
			if len(collected) > 0 {
				if pErr := a.OnMailboxNotes(ctx, att, collected); pErr != nil {
					out.State = "outcome_unknown"
					out.Reason = "result_retrieval_pending"
					out.LocalClosed = false
					return out, pErr
				}
				if att.Transport != nil && att.Transport.Dolgorae != nil {
					ids := make([]string, 0, len(collected))
					for _, cn := range collected {
						ids = append(ids, cn.MessageID)
					}
					att.Transport.Dolgorae.CollectedNoteIDs = dedupStrings(ids)
				}
			}
		}
		// Reconciling a generation/workspace-writing attempt must capture a ZIP
		// only after confirmed exit_proof — never save summary text as result_saved (H5).
		if reconcileKind == domain.SessionKindWorkspaceWriting && att.Transport != nil && att.Transport.Generation != nil {
			wsOut, parseErr := ParseWorkspaceOutput(assistantMsg)
			if parseErr != nil {
				out.State = "failed"
				out.Reason = "result_unavailable"
				out.AfterSave = attachReconcileAfterSave(att.Transport)
				return out, nil
			}
			closed, closeErr := cli.CloseSession(context.WithoutCancel(ctx), sessionID)
			if closeErr == nil {
				reconciledExitProof = EvaluateExitProof(closed.ExitProof)
			} else {
				reconciledExitProof = EvaluateExitProof(nil)
			}
			if reconciledExitProof == nil || !reconciledExitProof.WorkspaceCaptureAllowed {
				out.State = "failed"
				out.Reason = "result_unavailable"
				out.AfterSave = attachReconcileAfterSave(att.Transport)
				return out, nil
			}
			// Validate removed_paths against base version identically to Execute (N7).
			reorgBaseVersionID, _ := generationBaseVersion(ctx, a.Store, att.JobID)
			if reorgBaseVersionID != "" && a.Store != nil {
				stale := false
				baseFiles := map[string]bool{}
				_ = a.Store.Write(ctx, func(tx app.WriteTx) error {
					v, vErr := tx.PublishedVersion(reorgBaseVersionID)
					if vErr != nil {
						stale = true
						return nil
					}
					doc, dErr := tx.Document(v.DocumentID)
					if dErr != nil || doc.Lifecycle == "trash" || doc.Lifecycle == "purged" || doc.LatestVersionID != v.ID {
						stale = true
						return nil
					}
					after := ""
					for {
						rows, eErr := tx.Entries(v.ContentSetID, after, 128)
						if eErr != nil || len(rows) == 0 {
							break
						}
						for _, row := range rows {
							after = row.Path
							baseFiles[row.Path] = true
						}
						if len(rows) < 128 {
							break
						}
					}
					return nil
				})
				if stale || ValidateRemovedPathsAgainstBase(wsOut.RemovedPaths, baseFiles) != nil {
					out.State = "failed"
					out.Reason = "result_unavailable"
					out.AfterSave = attachReconcileAfterSave(att.Transport)
					return out, nil
				}
			}
			cwd := att.Transport.CWD
			if cwd == "" {
				out.State = "failed"
				out.Reason = "result_unavailable"
				out.AfterSave = attachReconcileAfterSave(att.Transport)
				return out, nil
			}
			tmpFile, tErr := os.CreateTemp(cwd, ".capture-reconcile-*.zip")
			if tErr != nil {
				out.State = "failed"
				out.Reason = "result_unavailable"
				out.AfterSave = attachReconcileAfterSave(att.Transport)
				return out, nil
			}
			_, _, _, archErr := ArchiveWorkspaceResult(filepath.Join(cwd, "result"), wsOut.RemovedPaths, tmpFile, nil)
			syncErr := tmpFile.Sync()
			_, seekErr := tmpFile.Seek(0, io.SeekStart)
			if archErr != nil || syncErr != nil || seekErr != nil {
				_ = tmpFile.Close()
				_ = os.Remove(tmpFile.Name())
				out.State = "failed"
				out.Reason = "result_unavailable"
				out.AfterSave = attachReconcileAfterSave(att.Transport)
				return out, nil
			}
			if text == "" && assistantMsg != nil && len(assistantMsg.StructuredOutput) > 0 {
				text = string(assistantMsg.StructuredOutput)
			}
			// When reconciling a pre-ack generation attempt whose turn 1 is now
			// confirmed on Dolgorae, populate AcceptedAt and ack flags alongside
			// PublicFinalSHA so RecordProviderTransport passes (N4).
			if att.Transport.AcceptedAt == "" {
				att.Transport.AcceptedAt = now
			}
			att.Transport.Generation.SkillInputAcknowledged = true
			if att.Transport.Generation.Prompt != nil {
				att.Transport.Generation.PromptInputAcknowledged = true
			}
			sum := sha256.Sum256([]byte(text))
			att.Transport.Generation.PublicFinalSHA = hex.EncodeToString(sum[:])
			att.Transport.Generation.PublicFinalSize = int64(len(text))
			out.State = "result_saved"
			out.Reason = ""
			out.Body = &tempFileReadCloser{File: tmpFile, path: tmpFile.Name()}
			out.AfterSave = attachReconcileAfterSave(att.Transport)
			return out, nil
		}
		out.State = "result_saved"
		out.Reason = ""
		out.Body = io.NopCloser(strings.NewReader(text))
		out.AfterSave = attachReconcileAfterSave(att.Transport)
	case "failed":
		reason, _ := mapTurnError(*target)
		out.State = "failed"
		out.Reason = reason
		out.Lookup = &domain.ProviderLookup{Source: "history", ObservedAt: now, BackendState: "failed", LocalClosed: true}
		out.AfterSave = attachReconcileAfterSave(att.Transport)
	case "interrupted":
		out.State = "cancelled"
		out.Reason = "cancel_confirmed"
		out.Lookup = &domain.ProviderLookup{Source: "history", ObservedAt: now, BackendState: "interrupted", LocalClosed: true}
		out.AfterSave = attachReconcileAfterSave(att.Transport)
	default:
		out.State = "outcome_unknown"
		out.Reason = "transport_unknown"
	}
	return out, nil
}

type tempFileReadCloser struct {
	*os.File
	path string
}

func (f *tempFileReadCloser) Close() error {
	err := f.File.Close()
	if f.path != "" {
		_ = os.Remove(f.path)
	}
	return err
}

func generationBaseVersion(ctx context.Context, store app.Store, jobID string) (baseVersionID, documentID string) {
	if store == nil || jobID == "" {
		return "", ""
	}
	_ = store.Write(ctx, func(tx app.WriteTx) error {
		gi, err := tx.GenerationIntent(jobID)
		if err != nil {
			return nil
		}
		if gi.BaseVersionID != nil && *gi.BaseVersionID != "" {
			baseVersionID = *gi.BaseVersionID
		}
		if gi.DocumentID != nil && *gi.DocumentID != "" {
			documentID = *gi.DocumentID
		}
		return nil
	})
	return baseVersionID, documentID
}

func (a *Adapter) fetchTurnResult(ctx context.Context, cli *Client, sessionID, turnID string) (string, *TurnAssistantOutput, error) {
	result, err := cli.GetTurnResult(ctx, sessionID, turnID)
	if err != nil {
		return "", nil, err
	}
	if result.AssistantMessage == nil {
		return "", nil, nil
	}
	if result.AssistantMessage.InlineText != nil && strings.TrimSpace(*result.AssistantMessage.InlineText) != "" {
		return *result.AssistantMessage.InlineText, result.AssistantMessage, nil
	}
	if result.AssistantMessage.Artifact != nil && result.AssistantMessage.Artifact.ArtifactID != "" {
		data, artErr := cli.GetArtifact(ctx, *result.AssistantMessage.Artifact)
		if artErr != nil {
			return "", nil, artErr
		}
		return string(data), result.AssistantMessage, nil
	}
	return "", result.AssistantMessage, nil
}

func (a *Adapter) fetchTurnOutputText(ctx context.Context, cli *Client, sessionID, turnID string) (string, error) {
	text, _, err := a.fetchTurnResult(ctx, cli, sessionID, turnID)
	return text, err
}

// collectTimeline fetches up to 20 pages (2,000 items) of Dolgorae timeline
// items. It returns complete=false on any error or when pagination is truncated
// so callers can fail closed on web-search detection (M3).
func (a *Adapter) collectTimeline(ctx context.Context, cli *Client, sessionID string) ([]TimelineItem, bool) {
	var all []TimelineItem
	pageToken := ""
	for i := 0; i < 20; i++ {
		page, err := cli.ListTimeline(ctx, sessionID, pageToken, 100)
		if err != nil {
			return all, false
		}
		all = append(all, page.Items...)
		if page.NextPageToken == nil || *page.NextPageToken == "" {
			return all, true
		}
		pageToken = *page.NextPageToken
	}
	return all, false
}

func (a *Adapter) collectSelfNotes(ctx context.Context, cli *Client, sessionID string) ([]CollectedNote, error) {
	var out []CollectedNote
	pageToken := ""
	for i := 0; i < 20; i++ {
		page, err := cli.ListMailboxPage(ctx, sessionID, pageToken, 100)
		if err != nil {
			return out, err
		}
		for _, msg := range page.Messages {
			if msg.SenderKind != "self" || msg.Kind != "note" {
				continue
			}
			body := ""
			if msg.InlineBody != nil {
				body = *msg.InlineBody
			} else if msg.Artifact != nil && msg.Artifact.ArtifactID != "" {
				data, aErr := cli.GetArtifact(ctx, *msg.Artifact)
				if aErr != nil {
					continue
				}
				body = string(data)
			}
			subj := ""
			if msg.Subject != nil {
				subj = *msg.Subject
			}
			out = append(out, CollectedNote{
				MessageID: msg.MessageID,
				Kind:      msg.Kind,
				Subject:   subj,
				Body:      body,
				CreatedAt: msg.CreatedAt,
			})
		}
		if page.NextPageToken == nil || *page.NextPageToken == "" {
			break
		}
		pageToken = *page.NextPageToken
	}
	return out, nil
}

func (a *Adapter) waitTurn(ctx context.Context, cli *Client, attemptID, sessionID, turnID string) (TurnRecord, error) {
	var interruptStart time.Time
	interruptPolls := 0
	maxWait := a.InterruptWaitTimeout
	if maxWait <= 0 {
		maxWait = defaultInterruptWaitTimeout
	}
	maxPolls := a.InterruptWaitPolls
	if maxPolls <= 0 {
		// Derive poll cap from timeout/interval (e.g., 5s / 20ms = 250) (N4).
		iv := a.pollInterval()
		maxPolls = int(maxWait / iv)
		if maxPolls < 1 {
			maxPolls = 1
		}
	}
	for {
		rec, err := cli.GetTurn(ctx, sessionID, turnID)
		if err != nil {
			return TurnRecord{}, err
		}
		if rec.Status != "running" {
			return rec, nil
		}
		// Bound wait after InterruptTurn so a stalled cancel becomes outcome_unknown (F15).
		a.mu.Lock()
		interrupted := a.active[attemptID].interrupted
		a.mu.Unlock()
		if interrupted {
			if interruptStart.IsZero() {
				interruptStart = a.now()
			}
			interruptPolls++
			if interruptPolls >= maxPolls || !a.now().Before(interruptStart.Add(maxWait)) {
				return TurnRecord{}, errors.New("interrupted turn remained running past bound")
			}
		}
		select {
		case <-ctx.Done():
			return TurnRecord{}, ctx.Err()
		case <-a.after(a.pollInterval()):
		}
	}
}

func (a *Adapter) purgeSession(ctx context.Context, cli *Client, sessionID string, secrets []string) *domain.DolgoraePurgeResult {
	res := &domain.DolgoraePurgeResult{Attempted: true}
	resp, err := cli.PurgeSession(ctx, sessionID)
	if err != nil {
		res.Confirmed = false
		res.Error = RedactSecrets(err.Error(), secrets)
		return res
	}
	if !resp.Purged {
		res.Confirmed = false
		res.Error = "purge not confirmed by dolgorae"
		return res
	}
	res.Confirmed = true
	res.PurgedAt = resp.PurgedAt
	return res
}

func (a *Adapter) daemonBinary() domain.DolgoraeBinaryIdentity {
	if a.Supervisor != nil {
		return a.Supervisor.BinaryIdentity()
	}
	return domain.DolgoraeBinaryIdentity{}
}

func (a *Adapter) buildTransport(preparedAt, cwd string, inv domain.ProviderInvocation, disclosure []domain.ProviderDisclosure, audit domain.DolgoraeSessionAudit) domain.ProviderTransport {
	if disclosure == nil {
		disclosure = []domain.ProviderDisclosure{}
	}
	ver := a.MinVersion
	if ver == "" {
		ver = "0.0.0"
	}
	// Canonical sandbox string required by sqlite/generation_transport.go (F2).
	sandbox := "read-only"
	if inv.Generation != nil {
		sandbox = "workspace-write"
	}
	auditCopy := audit
	return domain.ProviderTransport{
		Provider:   a.ProviderID,
		Version:    ver,
		PreparedAt: preparedAt,
		AuthMode:   "unknown",
		Model:      inv.Model,
		Effort:     inv.Effort,
		CWD:        cwd,
		Approval:   "auto_deny",
		Sandbox:    sandbox,
		Disclosure: disclosure,
		Dolgorae:   &auditCopy,
	}
}

func (a *Adapter) persistTransport(ctx context.Context, attemptID string, tr domain.ProviderTransport) error {
	if a.Store == nil {
		return nil
	}
	return a.Store.Write(context.WithoutCancel(ctx), func(tx app.WriteTx) error {
		return tx.RecordProviderTransport(attemptID, tr)
	})
}

func (a *Adapter) loadInvocationAndDisclosure(ctx context.Context, att domain.ProviderAttempt, inputs []domain.ProviderInput) (domain.ProviderInvocation, []domain.ProviderDisclosure, error) {
	if a.Store == nil {
		return domain.ProviderInvocation{}, []domain.ProviderDisclosure{}, nil
	}
	var inv domain.ProviderInvocation
	disclosure := make([]domain.ProviderDisclosure, 0, len(inputs))
	err := a.Store.Write(ctx, func(tx app.WriteTx) error {
		j, err := tx.Job(att.JobID)
		if err != nil {
			return err
		}
		var scope domain.ProviderScope
		if err := json.Unmarshal(j.Scope, &scope); err != nil {
			return err
		}
		if scope.Invocation != nil {
			inv = *scope.Invocation
		}
		for _, in := range inputs {
			read, err := tx.CapturedRead(in.ReadID)
			if err != nil {
				return err
			}
			obj, err := tx.Object(in.Hash)
			if err != nil {
				return err
			}
			disclosure = append(disclosure, domain.ProviderDisclosure{
				ReadID:   in.ReadID,
				Hash:     in.Hash,
				Size:     obj.Size,
				Source:   read.SourceJSON,
				Location: read.LocationJSON,
			})
		}
		return nil
	})
	return inv, disclosure, err
}

func (a *Adapter) registerActive(attemptID, sessionID, turnID string) {
	a.mu.Lock()
	prev := a.active[attemptID]
	a.active[attemptID] = activeSession{sessionID: sessionID, turnID: turnID, interrupted: prev.interrupted}
	a.mu.Unlock()
}

func (a *Adapter) unregisterActive(attemptID string) {
	a.mu.Lock()
	delete(a.active, attemptID)
	a.mu.Unlock()
}

// CallerRef returns the Aquarium I5 correlation reference attached to each
// Dolgorae session (`aq:<tool>:<kind>:<native-id>`) so orphaned sessions can be
// rediscovered on restart (F1).
func CallerRef(attemptID string) string {
	return "aq:haeryong:attempt:" + attemptID
}

// AttemptIDFromCallerRef extracts attemptID from an `aq:haeryong:attempt:<id>` ref.
func AttemptIDFromCallerRef(ref string) (string, bool) {
	id, ok := strings.CutPrefix(ref, "aq:haeryong:attempt:")
	if !ok || id == "" {
		return "", false
	}
	return id, true
}

func resolveSessionKind(inv domain.ProviderInvocation) string {
	if inv.Session != nil && domain.ValidSessionKind(inv.Session.SessionKind) {
		return inv.Session.SessionKind
	}
	if inv.Generation != nil {
		return domain.SessionKindWorkspaceWriting
	}
	return domain.SessionKindJudgment
}

func accessForSessionKind(kind string) string {
	if kind == domain.SessionKindWorkspaceWriting {
		return "workspace_write"
	}
	return "read_only"
}

func isContextWindowError(lower string) bool {
	return strings.Contains(lower, "context_window") ||
		strings.Contains(lower, "context window") ||
		strings.Contains(lower, "context_length") ||
		strings.Contains(lower, "context_limit") ||
		strings.Contains(lower, "context limit") ||
		strings.Contains(lower, "token limit")
}

// mapError maps a Dolgorae APIError to a normalized Haeryong attempt reason
// while preserving Dolgorae's native error code (N14).
func mapError(err error) (reason, nativeCode string) {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return "provider_unavailable", ""
	}
	nativeCode = apiErr.NativeCode
	if nativeCode == "" {
		nativeCode = apiErr.Code
	}
	switch apiErr.Code {
	case "UNAUTHORIZED":
		return "auth_required", nativeCode
	case "DRIVER_UNAVAILABLE":
		return "provider_unavailable", nativeCode
	case "DRIVER_UNSUPPORTED":
		return "provider_failed", nativeCode
	case "FORBIDDEN_SCOPE":
		return "provider_failed", nativeCode
	case "BAD_REQUEST":
		return "provider_failed", nativeCode
	case "PAYLOAD_TOO_LARGE":
		return "provider_context_limit", nativeCode
	default:
		lower := strings.ToLower(apiErr.DriverErrorKind + " " + apiErr.NativeCode + " " + apiErr.Message)
		switch {
		case strings.Contains(lower, "rate_limit"), strings.Contains(lower, "ratelimit"):
			return "provider_rate_limited", nativeCode
		case strings.Contains(lower, "quota"):
			return "quota_exhausted", nativeCode
		case strings.Contains(lower, "auth"), strings.Contains(lower, "login"):
			return "auth_required", nativeCode
		case isContextWindowError(lower):
			return "provider_context_limit", nativeCode
		case strings.Contains(lower, "budget"):
			return "provider_budget_exhausted", nativeCode
		default:
			return "provider_failed", nativeCode
		}
	}
}

func mapTurnError(rec TurnRecord) (reason, nativeCode string) {
	if rec.ErrorCode != nil {
		nativeCode = *rec.ErrorCode
	}
	if len(rec.ErrorDetails) > 0 {
		var details struct {
			NativeCode string `json:"native_code"`
		}
		if json.Unmarshal(rec.ErrorDetails, &details) == nil && details.NativeCode != "" {
			nativeCode = details.NativeCode
		}
	}
	msg := ""
	if rec.ErrorMessage != nil {
		msg = *rec.ErrorMessage
	}
	lower := strings.ToLower(nativeCode + " " + msg)
	switch {
	case strings.Contains(lower, "rate_limit"), strings.Contains(lower, "ratelimit"):
		return "provider_rate_limited", nativeCode
	case strings.Contains(lower, "quota"):
		return "quota_exhausted", nativeCode
	case strings.Contains(lower, "auth"), strings.Contains(lower, "login"):
		return "auth_required", nativeCode
	case isContextWindowError(lower):
		return "provider_context_limit", nativeCode
	case strings.Contains(lower, "budget"):
		return "provider_budget_exhausted", nativeCode
	default:
		return "provider_failed", nativeCode
	}
}
