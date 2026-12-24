package domain

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Canonical provider and Dolgorae transport identifiers (TASK-012-05).
const (
	ProviderCodex     = "codex"
	ProviderClaude    = "claude"
	ProviderAgy       = "agy"
	TransportDolgorae = "dolgorae"
)

// Pinned Dolgorae driver identifiers and verified minimum_version floors
// recorded from the TASK-012-05 read-only entry preflight (dolgorae v0.2.0,
// commit da6c8a62611ebc54e81fd93601f9765982258c22).
const (
	DolgoraeDriverCodex  = "codex-app"
	DolgoraeDriverClaude = "claude-wire"
	DolgoraeDriverAgy    = "agy-acp"

	DolgoraeMinVersionCodex  = "0.179.0"
	DolgoraeMinVersionClaude = "2.1.356"
	DolgoraeMinVersionAgy    = "1.6.2"
)

// Owner-approvable gate items (2 observed-value items + 5 unverified ACP items).
const (
	GateReadScope        = "read_scope"
	GateWebSearchPresent = "web_search_present"
	GateNetworkAccess    = "network_access"
	GateWriteScope       = "write_scope"
	GateToolSurface      = "tool_surface"
	GateConfigIsolation  = "config_isolation"
	GateCallerMCPAttach  = "caller_mcp_attach"
)

// Non-overridable gate items that configuration schema and validators must
// always reject as owner approvals (T-012-05-08).
const (
	GateExitProof    = "exit_proof"
	GateAuthMode     = "auth_mode"
	GateUsageBilled  = "usage_billed"
	GateDriverBinary = "driver_binary"
	GateQualified    = "qualified"
)

// Gate evidence levels reported by Dolgorae (N1).
const (
	EvidenceProviderReported = "provider_reported"
	EvidenceDolgoraeEnforced = "dolgorae_enforced"
	EvidenceUnverified       = "unverified"
)

var dolgoraeProviders = []string{ProviderCodex, ProviderClaude, ProviderAgy}

var approvableGates = []string{
	GateReadScope,
	GateWebSearchPresent,
	GateNetworkAccess,
	GateWriteScope,
	GateToolSurface,
	GateConfigIsolation,
	GateCallerMCPAttach,
}

var observedApprovableGates = map[string]bool{
	GateReadScope:        true,
	GateWebSearchPresent: true,
}

var approvableGateSet = map[string]bool{
	GateReadScope:        true,
	GateWebSearchPresent: true,
	GateNetworkAccess:    true,
	GateWriteScope:       true,
	GateToolSurface:      true,
	GateConfigIsolation:  true,
	GateCallerMCPAttach:  true,
}

// DolgoraeProviders returns the ordered final model providers reached through Dolgorae.
func DolgoraeProviders() []string {
	return append([]string(nil), dolgoraeProviders...)
}

// IsDolgoraeProvider reports whether id is one of codex, claude, or agy.
func IsDolgoraeProvider(id string) bool {
	return id == ProviderCodex || id == ProviderClaude || id == ProviderAgy
}

// DolgoraeDriverForProvider returns the Dolgorae driver ID and verified
// minimum_version floor for a final model provider ID.
func DolgoraeDriverForProvider(providerID string) (driverID, minVersion string, ok bool) {
	switch providerID {
	case ProviderCodex:
		return DolgoraeDriverCodex, DolgoraeMinVersionCodex, true
	case ProviderClaude:
		return DolgoraeDriverClaude, DolgoraeMinVersionClaude, true
	case ProviderAgy:
		return DolgoraeDriverAgy, DolgoraeMinVersionAgy, true
	default:
		return "", "", false
	}
}

// ApprovableGateItems returns all owner-approvable gate item identifiers.
func ApprovableGateItems() []string {
	return append([]string(nil), approvableGates...)
}

// IsApprovableGate reports whether item is one of the 7 owner-approvable gate items.
func IsApprovableGate(item string) bool {
	return approvableGateSet[item]
}

// IsObservedApprovableGate reports whether item is one of the 2 owner-approvable
// observed-value gate items (read_scope, web_search_present).
func IsObservedApprovableGate(item string) bool {
	return observedApprovableGates[item]
}

// StandingAgyGateApprovals returns Master's 2026-12-24 standing Agy approval set
// (both owner-approvable observed-value items plus Agy's five unverified ACP gates).
func StandingAgyGateApprovals() []string {
	out := make([]string, len(approvableGates))
	copy(out, approvableGates)
	sort.Strings(out)
	return out
}

// StandingCodexGateApprovals returns Master's 2026-12-25 standing Codex
// approval set (`read_scope` only, because codex-app reports read_scope as
// unverified while satisfying all other 8 gates natively).
func StandingCodexGateApprovals() []string {
	return []string{GateReadScope}
}

// DolgoraeBinaryIdentity records the observed Dolgorae or provider CLI binary identity.
type DolgoraeBinaryIdentity struct {
	Path      string `json:"path,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
	Version   string `json:"version,omitempty"`
	Qualified bool   `json:"qualified"`
}

// DolgoraeEffectiveValue captures one reported effective setting and its evidence level.
type DolgoraeEffectiveValue struct {
	Value    any    `json:"value"`
	Evidence string `json:"evidence"`
}

// DolgoraeGateOutcome records the pre-turn evaluation outcome for a single gate.
type DolgoraeGateOutcome struct {
	Gate     string `json:"gate"`
	Outcome  string `json:"outcome"` // "satisfied", "approved_override", "approved_unverified", "refused", "recorded"
	Value    any    `json:"value,omitempty"`
	Evidence string `json:"evidence"`
	Reason   string `json:"reason,omitempty"`
}

// DolgoraeExitProof captures post-session leader exit and process group emptiness (N4).
type DolgoraeExitProof struct {
	LeaderExit              bool   `json:"leader_exit"`
	LeaderExitKind          string `json:"leader_exit_kind,omitempty"`
	PGID                    *int   `json:"pgid,omitempty"`
	PGIDEmpty               string `json:"pgid_empty"` // "empty", "not_empty", "unknown"
	WorkspaceCaptureAllowed bool   `json:"workspace_capture_allowed"`
	Reason                  string `json:"reason,omitempty"`
}

// DolgoraePurgeResult records whether post-session purge was confirmed (N6).
type DolgoraePurgeResult struct {
	Attempted bool   `json:"attempted"`
	Confirmed bool   `json:"confirmed"`
	PurgedAt  string `json:"purged_at,omitempty"`
	Error     string `json:"error,omitempty"`
}

// DolgoraeWebSearchActivity records provider web search usage reported by
// Dolgorae tool-activity events (T-012-06-04). When Used is true and neither
// Queries nor URLs were reported, Note is set to "none reported".
type DolgoraeWebSearchActivity struct {
	Used    bool     `json:"used"`
	Queries []string `json:"queries,omitempty"`
	URLs    []string `json:"urls,omitempty"`
	Note    string   `json:"note,omitempty"`
}

// DolgoraeSessionAudit is stored inside ProviderTransport.Dolgorae to record
// every effective setting, evidence level, binary identity, gate outcome,
// denial follow-up, mailbox delivery, web search usage, workspace capture,
// purge confirmation, exit proof, and native error code.
// It never stores secrets, credentials, tool server env values, or raw prompts.
type DolgoraeSessionAudit struct {
	TransportID                string                            `json:"transport_id"`
	DriverID                   string                            `json:"driver_id"`
	SessionKind                string                            `json:"session_kind"`
	CallerRef                  string                            `json:"caller_ref,omitempty"`
	DaemonBinary               DolgoraeBinaryIdentity            `json:"daemon_binary"`
	DriverBinary               DolgoraeBinaryIdentity            `json:"driver_binary"`
	InstructionName            string                            `json:"instruction_name,omitempty"`
	InstructionSHA256          string                            `json:"instruction_sha256,omitempty"`
	EffectiveSettings          map[string]DolgoraeEffectiveValue `json:"effective_settings,omitempty"`
	Gates                      []DolgoraeGateOutcome             `json:"gates,omitempty"`
	GatesPassed                bool                              `json:"gates_passed"`
	RefusalReason              string                            `json:"refusal_reason,omitempty"`
	DeliveredMailboxMessageIDs []string                          `json:"delivered_mailbox_message_ids,omitempty"`
	CollectedNoteIDs           []string                          `json:"collected_note_ids,omitempty"`
	WebSearchPresent           bool                              `json:"web_search_present,omitempty"`
	WebSearchActivity          *DolgoraeWebSearchActivity        `json:"web_search_activity,omitempty"`
	ChangedPaths               []string                          `json:"changed_paths,omitempty"`
	RemovedPaths               []string                          `json:"removed_paths,omitempty"`
	DraftID                    string                            `json:"draft_id,omitempty"`
	WorkspaceCaptureError      string                            `json:"workspace_capture_error,omitempty"`
	DenialFollowUp             bool                              `json:"denial_follow_up,omitempty"`
	DenialNoOutput             bool                              `json:"denial_no_output,omitempty"`
	FollowUpTurnID             string                            `json:"follow_up_turn_id,omitempty"`
	NativeErrorCode            string                            `json:"native_error_code,omitempty"`
	ExitProof                  *DolgoraeExitProof                `json:"exit_proof,omitempty"`
	Purge                      *DolgoraePurgeResult              `json:"purge,omitempty"`
}

// DolgoraeConfig holds the validated runtime configuration for Haeryong's owned
// Dolgorae instance, provider enablement, session-kind defaults, and approvals.
type DolgoraeConfig struct {
	BinaryPath         string              `json:"binary_path,omitempty"`
	EnabledProviders   map[string]bool     `json:"providers"`
	Defaults           map[string]string   `json:"defaults"`
	GateApprovals      map[string][]string `json:"gate_approvals"`
	StandingAgyApplied bool                `json:"standing_agy_applied"`
}

// ProviderEnabled reports whether providerID is enabled under this config.
func (c DolgoraeConfig) ProviderEnabled(providerID string) bool {
	if !IsDolgoraeProvider(providerID) {
		return false
	}
	if len(c.EnabledProviders) == 0 {
		return true
	}
	enabled, ok := c.EnabledProviders[providerID]
	if !ok {
		return true
	}
	return enabled
}

// HasGateApproval reports whether providerID holds an active owner approval for gateItem.
func (c DolgoraeConfig) HasGateApproval(providerID, gateItem string) bool {
	if !IsApprovableGate(gateItem) {
		return false
	}
	for _, item := range c.GateApprovals[providerID] {
		if item == gateItem {
			return true
		}
	}
	return false
}

// ApprovalMap returns the active approval lookup set for providerID.
func (c DolgoraeConfig) ApprovalMap(providerID string) map[string]bool {
	out := map[string]bool{}
	for _, item := range c.GateApprovals[providerID] {
		if IsApprovableGate(item) {
			out[item] = true
		}
	}
	return out
}

// DefaultProvider returns the configured default provider for sessionKind.
func (c DolgoraeConfig) DefaultProvider(sessionKind string) string {
	if p, ok := c.Defaults[sessionKind]; ok && p != "" {
		return p
	}
	return ProviderCodex
}

// ExplicitDefaultProvider returns the explicitly configured default provider
// for sessionKind without falling back to Codex.
func (c DolgoraeConfig) ExplicitDefaultProvider(sessionKind string) (string, bool) {
	p, ok := c.Defaults[sessionKind]
	return p, ok && p != ""
}

// ExtractDolgoraeConfig parses Dolgorae configuration settings directly from
// raw effective configuration JSON without importing the configuration package.
// When ai.gate_approvals.agy is omitted, Master's 2026-12-24 standing Agy
// approval applies automatically.
func ExtractDolgoraeConfig(raw []byte) (DolgoraeConfig, error) {
	var parsed struct {
		AI struct {
			Dolgorae *struct {
				BinaryPath string `json:"binary_path"`
			} `json:"dolgorae"`
			Providers     map[string]bool     `json:"providers"`
			Defaults      map[string]string   `json:"defaults"`
			GateApprovals map[string][]string `json:"gate_approvals"`
		} `json:"ai"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return DolgoraeConfig{}, err
	}
	out := DolgoraeConfig{
		EnabledProviders: map[string]bool{
			ProviderCodex:  true,
			ProviderClaude: true,
			ProviderAgy:    true,
		},
		Defaults:      map[string]string{},
		GateApprovals: map[string][]string{},
	}
	if parsed.AI.Dolgorae != nil {
		out.BinaryPath = parsed.AI.Dolgorae.BinaryPath
	}
	for pid, enabled := range parsed.AI.Providers {
		if IsDolgoraeProvider(pid) {
			out.EnabledProviders[pid] = enabled
		}
	}
	for kind, pid := range parsed.AI.Defaults {
		if ValidSessionKind(kind) && IsDolgoraeProvider(pid) {
			out.Defaults[kind] = pid
		}
	}
	for pid, items := range parsed.AI.GateApprovals {
		if !IsDolgoraeProvider(pid) {
			continue
		}
		cp := make([]string, 0, len(items))
		for _, item := range items {
			if IsApprovableGate(item) {
				cp = append(cp, item)
			}
		}
		sort.Strings(cp)
		out.GateApprovals[pid] = cp
	}
	if _, explicitAgy := parsed.AI.GateApprovals[ProviderAgy]; !explicitAgy {
		out.GateApprovals[ProviderAgy] = StandingAgyGateApprovals()
		out.StandingAgyApplied = true
	}
	if _, explicitCodex := parsed.AI.GateApprovals[ProviderCodex]; !explicitCodex {
		out.GateApprovals[ProviderCodex] = StandingCodexGateApprovals()
	}
	return out, nil
}

// ResolveProviderForSession selects the final model provider for a session:
// a persona's driver overrides the default for its session kind, and any
// disabled or unknown provider is refused with ErrDenied (T-012-05-07).
func ResolveProviderForSession(cfg DolgoraeConfig, sessionKind string, personaDriver *string) (string, error) {
	if !ValidSessionKind(sessionKind) {
		return "", fmt.Errorf("%w: invalid session kind %q", ErrInvalidTarget, sessionKind)
	}
	selected := cfg.DefaultProvider(sessionKind)
	if personaDriver != nil && strings.TrimSpace(*personaDriver) != "" {
		selected = strings.TrimSpace(*personaDriver)
	}
	if !IsDolgoraeProvider(selected) {
		return "", fmt.Errorf("%w: unsupported provider %q", ErrDenied, selected)
	}
	if !cfg.ProviderEnabled(selected) {
		return "", fmt.Errorf("%w: provider %q is disabled in configuration", ErrDenied, selected)
	}
	return selected, nil
}
