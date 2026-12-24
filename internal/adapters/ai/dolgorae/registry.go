package dolgorae

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

// CredentialPaths returns host-owned credential file paths for each final
// model provider reached through Dolgorae so managed source collection excludes
// them without reading their contents.
func CredentialPaths(providerID string) func(func(string) (string, bool), func() (string, error), func() (string, error)) []string {
	return func(envLookup func(string) (string, bool), userHomeDir func() (string, error), _ func() (string, error)) []string {
		ownerHome := ""
		if userHomeDir != nil {
			ownerHome, _ = userHomeDir()
		}
		switch providerID {
		case domain.ProviderCodex:
			home := ""
			if envLookup != nil {
				home, _ = envLookup("CODEX_HOME")
			}
			if home == "" && ownerHome != "" {
				home = filepath.Join(ownerHome, ".codex")
			}
			if home == "" {
				return nil
			}
			return []string{filepath.Join(home, "auth.json"), filepath.Join(home, "config.toml")}
		case domain.ProviderClaude:
			home := ""
			if envLookup != nil {
				home, _ = envLookup("CLAUDE_CONFIG_DIR")
			}
			if home == "" && ownerHome != "" {
				home = filepath.Join(ownerHome, ".claude")
			}
			if home == "" {
				return nil
			}
			return []string{filepath.Join(home, ".credentials.json"), filepath.Join(home, "settings.json")}
		case domain.ProviderAgy:
			home := ""
			if envLookup != nil {
				home, _ = envLookup("GEMINI_DIR")
			}
			if home == "" && ownerHome != "" {
				home = filepath.Join(ownerHome, ".gemini")
			}
			if home == "" {
				return nil
			}
			return []string{filepath.Join(home, "oauth_creds.json"), filepath.Join(home, "settings.json")}
		default:
			return nil
		}
	}
}

// Declaration returns the immutable provider declaration for providerID reached
// through Dolgorae (transport_id: "dolgorae").
func Declaration(providerID string) domain.ProviderDeclaration {
	_, _, _ = domain.DolgoraeDriverForProvider(providerID)
	return domain.ProviderDeclaration{
		ID:               providerID,
		TransportID:      domain.TransportDolgorae,
		Version:          "",
		RequireBinarySHA: false,
		// All observed Dolgorae auth modes are accepted by the audit schema so
		// pre-turn refusals (including usage_billed) retain exact audit facts.
		AuthModes:        []string{"subscription", "usage_billed", "login_required", "unknown"},
		ApprovalPolicies: []string{"auto_deny", "auto_approve_scoped", "interactive", "never"},
		CredentialPaths:  CredentialPaths(providerID),
	}
}

// RegistryOptions configures registration of codex, claude, and agy adapters
// backed by a single Haeryong-owned Dolgorae supervisor.
type RegistryOptions struct {
	Supervisor          *Supervisor
	Client              *Client
	Store               app.Store
	Bytes               ObjectReader
	Clock               Clock
	FS                  FileSystem
	WorkspaceRoot       string
	Secrets             []string
	LegacyCodexFallback *domain.ProviderDeclaration
	ConfigFunc          func() (domain.DolgoraeConfig, error)
	EnableMailboxTools  bool
	CallerMCPFor        func(ctx context.Context, att domain.ProviderAttempt, sessionKind string) (*McpServerInjection, func(), error)
	NotesFor            func(ctx context.Context, a domain.ProviderAttempt, inv domain.ProviderInvocation) ([]NoteMessage, error)
	OnMailboxNotes      func(ctx context.Context, att domain.ProviderAttempt, notes []CollectedNote) error
	OnAttemptFacts      func(ctx context.Context, att domain.ProviderAttempt, facts domain.ManagerAttemptFacts) error
	OnWorkspaceCaptured func(ctx context.Context, att domain.ProviderAttempt, resultDir string, removedPaths []string, exitProof *domain.DolgoraeExitProof) (string, error)
}

// NewRegistry registers one Dolgorae-backed ProviderEntry per final model
// provider (codex -> codex-app, claude -> claude-wire, agy -> agy-acp).
func NewRegistry(opts RegistryOptions) *work.ProviderRegistry {
	entries := make([]work.ProviderEntry, 0, 3)
	for _, pid := range domain.DolgoraeProviders() {
		pid := pid
		adapter := NewAdapter(pid, opts.Client, opts.Supervisor)
		adapter.Store = opts.Store
		adapter.Bytes = opts.Bytes
		adapter.ConfigFunc = opts.ConfigFunc
		adapter.WorkspaceRoot = opts.WorkspaceRoot
		adapter.EnableMailboxTools = opts.EnableMailboxTools
		adapter.CallerMCPFor = opts.CallerMCPFor
		adapter.NotesFor = opts.NotesFor
		adapter.OnMailboxNotes = opts.OnMailboxNotes
		adapter.OnAttemptFacts = opts.OnAttemptFacts
		adapter.OnWorkspaceCaptured = opts.OnWorkspaceCaptured
		if opts.FS != nil {
			adapter.FS = opts.FS
		}
		if len(opts.Secrets) > 0 {
			adapter.Secrets = append([]string(nil), opts.Secrets...)
		}
		if opts.Clock != nil {
			adapter.Clock = opts.Clock
		}
		driverID, _, _ := domain.DolgoraeDriverForProvider(pid)
		decl := Declaration(pid)
		if pid == domain.ProviderCodex && opts.LegacyCodexFallback != nil {
			fb := *opts.LegacyCodexFallback
			decl.LegacyFallback = &fb
		}
		entries = append(entries, work.ProviderEntry{
			Declaration: decl,
			Driver:      adapter,
			Identity: func(principal string, target json.RawMessage, invocation domain.ProviderInvocation, reads []domain.CapturedRead) (string, error) {
				return domain.ProviderSemanticRequestSHA(pid, principal, target, invocation, reads)
			},
			Status: func(ctx context.Context) domain.ProviderStatus {
				return probeProviderStatus(ctx, opts, pid, driverID)
			},
		})
	}
	return work.NewProviderRegistry(entries...)
}

func probeProviderStatus(ctx context.Context, opts RegistryOptions, providerID, driverID string) domain.ProviderStatus {
	_, fallbackMin, _ := domain.DolgoraeDriverForProvider(providerID)
	status := domain.ProviderStatus{
		Provider:       providerID,
		TransportID:    domain.TransportDolgorae,
		DriverID:       driverID,
		MinimumVersion: fallbackMin,
		InputFormats:   []string{"utf8_text"},
		OutputFormat:   "public_final_text",
		State:          "provider_error",
		Reason:         "transport_unavailable",
		Authentication: "unknown",
		Models:         []string{},
		ReadOnly:       true,
		Lookup:         true,
		Cancellation:   true,
	}
	if opts.ConfigFunc != nil {
		if cfg, err := opts.ConfigFunc(); err == nil {
			en := cfg.ProviderEnabled(providerID)
			status.Enabled = &en
			if approvals := cfg.GateApprovals[providerID]; len(approvals) > 0 {
				status.Approvals = append([]string(nil), approvals...)
			}
			if !en {
				status.State = "paused"
				status.Reason = "provider_disabled"
				return status
			}
		}
	}
	if opts.Supervisor != nil && !opts.Supervisor.Ready() {
		if startErr := opts.Supervisor.Status().LastError; startErr != "" {
			status.Reason = "dolgorae_unavailable"
			return status
		}
		status.Reason = "dolgorae_not_ready"
		return status
	}
	cli := opts.Client
	if cli == nil && opts.Supervisor != nil {
		cli = opts.Supervisor.Client()
	}
	if cli == nil {
		return status
	}
	caps, err := cli.Capabilities(ctx)
	if err != nil {
		status.Reason = "capabilities_unavailable"
		return status
	}
	for _, drv := range caps.Drivers {
		if drv.DriverID != driverID {
			continue
		}
		if drv.CLIVersion != nil {
			status.Version = *drv.CLIVersion
		}
		if drv.MinimumVersion != nil && *drv.MinimumVersion != "" {
			status.MinimumVersion = *drv.MinimumVersion
		}
		if drv.Features.WorkspaceFileDeletion != nil {
			v := *drv.Features.WorkspaceFileDeletion
			status.WorkspaceFileDeletion = &v
		}
		// Match Dolgorae's actual WebToolMode enum: search_only, search_and_fetch, none, unknown.
		// Agy's web search tool cannot be removed; codex/claude are toggleable (off by default).
		switch drv.Features.WebToolMode {
		case "none":
			f := false
			status.WebSearchPresent = &f
		case "search_only", "search_and_fetch":
			present := providerID == domain.ProviderAgy
			status.WebSearchPresent = &present
		default:
			if providerID == domain.ProviderAgy {
				t := true
				status.WebSearchPresent = &t
			}
		}
		for _, m := range drv.Models {
			status.Models = append(status.Models, m.ID)
		}
		if drv.Available {
			// Enforce strict MAJOR.MINOR.PATCH minimum_version floor (F14).
			_, fallbackMin, _ := domain.DolgoraeDriverForProvider(providerID)
			floor := fallbackMin
			if drv.MinimumVersion != nil && *drv.MinimumVersion != "" {
				floor = *drv.MinimumVersion
			}
			if drv.CLIVersion != nil && floor != "" && !meetsMinimumVersion(*drv.CLIVersion, floor) {
				status.State = "unsupported_version"
				status.Reason = "below_minimum_version"
				return status
			}
			status.State = "ready"
			status.Reason = ""
			// Capabilities do not report auth mode; never claim subscription (F14).
			status.Authentication = "unknown"
		} else {
			status.State = "provider_error"
			status.Reason = "driver_unavailable"
			if drv.UnavailableReason != nil && *drv.UnavailableReason != "" {
				status.Reason = RedactSecrets(*drv.UnavailableReason, cli.Secrets)
			}
		}
		return status
	}
	status.Reason = "driver_not_registered"
	return status
}

// extractVersionToken extracts the first version-like token from raw CLI
// --version output such as "codex-cli 0.179.0" or "2.1.356 (Claude Code)",
// preserving any pre-release (-) or build (+) suffix so parseStrictSemVer
// rejects it strictly per N15 (N2).
func extractVersionToken(raw string) string {
	for _, field := range strings.Fields(raw) {
		tok := strings.Trim(field, "(),;:")
		tok = strings.TrimPrefix(tok, "v")
		if len(tok) > 0 && tok[0] >= '0' && tok[0] <= '9' && strings.Contains(tok, ".") {
			return tok
		}
	}
	return strings.TrimSpace(raw)
}

// parseStrictSemVer parses MAJOR.MINOR.PATCH rejecting pre-release (-) and
// build (+) suffixes per the 2026-12-24 N15 owner amendment (F14, N2).
func parseStrictSemVer(raw string) ([3]int, bool) {
	var out [3]int
	s := extractVersionToken(raw)
	s = strings.TrimPrefix(s, "v")
	if s == "" || strings.ContainsAny(s, "-+") {
		return out, false
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, part := range parts {
		if part == "" {
			return out, false
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func meetsMinimumVersion(observed, floor string) bool {
	obs, ok1 := parseStrictSemVer(observed)
	min, ok2 := parseStrictSemVer(floor)
	if !ok1 || !ok2 {
		return false
	}
	for i := 0; i < 3; i++ {
		if obs[i] != min[i] {
			return obs[i] > min[i]
		}
	}
	return true
}
