package configuration

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"haeryong.local/haeryong/internal/domain"
)

var nonOverridableGateSet = map[string]bool{
	domain.GateExitProof:    true,
	domain.GateAuthMode:     true,
	domain.GateUsageBilled:  true,
	domain.GateDriverBinary: true,
	domain.GateQualified:    true,
}

func validateDolgoraeAI(value map[string]any) error {
	rawAI, exists := value["ai"]
	if !exists {
		return nil
	}
	ai, ok := rawAI.(map[string]any)
	if !ok {
		return invalid("/ai", "object required")
	}
	if rawDolgorae, ok := ai["dolgorae"]; ok && rawDolgorae != nil {
		dm, ok := rawDolgorae.(map[string]any)
		if !ok {
			return invalid("/ai/dolgorae", "object required")
		}
		if rawBin, exists := dm["binary_path"]; exists && rawBin != nil {
			bp, ok := rawBin.(string)
			if !ok {
				return invalid("/ai/dolgorae/binary_path", "string required")
			}
			if strings.TrimSpace(bp) == "" {
				return invalid("/ai/dolgorae/binary_path", "binary_path must not be blank")
			}
			if strings.ContainsAny(bp, "\x00\r\n") {
				return invalid("/ai/dolgorae/binary_path", "binary_path must not contain control characters")
			}
		}
	}
	if rawProviders, ok := ai["providers"]; ok && rawProviders != nil {
		pm, ok := rawProviders.(map[string]any)
		if !ok {
			return invalid("/ai/providers", "object required")
		}
		for pid, v := range pm {
			path := "/ai/providers/" + pointer(pid)
			if !domain.IsDolgoraeProvider(pid) {
				return invalid(path, "unsupported provider; expected codex, claude, or agy")
			}
			if _, ok := v.(bool); !ok {
				return invalid(path, "boolean required")
			}
		}
	}
	if rawDefaults, ok := ai["defaults"]; ok && rawDefaults != nil {
		dm, ok := rawDefaults.(map[string]any)
		if !ok {
			return invalid("/ai/defaults", "object required")
		}
		for kind, v := range dm {
			path := "/ai/defaults/" + pointer(kind)
			if !domain.ValidSessionKind(kind) {
				return invalid(path, "unsupported session kind")
			}
			pid, ok := v.(string)
			if !ok || !domain.IsDolgoraeProvider(pid) {
				return invalid(path, "provider must be codex, claude, or agy")
			}
		}
	}
	if rawApprovals, ok := ai["gate_approvals"]; ok && rawApprovals != nil {
		am, ok := rawApprovals.(map[string]any)
		if !ok {
			return invalid("/ai/gate_approvals", "object required")
		}
		for pid, v := range am {
			pPath := "/ai/gate_approvals/" + pointer(pid)
			if !domain.IsDolgoraeProvider(pid) {
				return invalid(pPath, "unsupported provider; expected codex, claude, or agy")
			}
			list, ok := v.([]any)
			if !ok {
				return invalid(pPath, "array required")
			}
			seen := map[string]bool{}
			for i, rawItem := range list {
				iPath := pPath + "/" + strconv.Itoa(i)
				item, ok := rawItem.(string)
				if !ok {
					return invalid(iPath, "string required")
				}
				if nonOverridableGateSet[item] {
					return invalid(iPath, fmt.Sprintf("gate %q is non-overridable and cannot be owner-approved", item))
				}
				if !domain.IsApprovableGate(item) {
					return invalid(iPath, fmt.Sprintf("unsupported gate approval item %q", item))
				}
				if seen[item] {
					return invalid(iPath, fmt.Sprintf("duplicate gate approval %q", item))
				}
				seen[item] = true
			}
		}
	}
	return nil
}

// ExtractDolgoraeConfig extracts validated Dolgorae binary, provider enablement,
// session-kind defaults, and gate approvals from an effective configuration JSON.
// When ai.gate_approvals.agy is omitted, Master's 2026-12-24 standing Agy
// approval (both observed-value items plus all 5 unverified ACP items) applies
// automatically without requiring a new confirmation.
func ExtractDolgoraeConfig(raw []byte) (domain.DolgoraeConfig, error) {
	return domain.ExtractDolgoraeConfig(raw)
}

// ResolveProviderForSession selects the final model provider for a session:
// a persona's driver overrides the default for its session kind, and any
// disabled or unknown provider is refused with domain.ErrDenied (T-012-05-07).
func ResolveProviderForSession(cfg domain.DolgoraeConfig, sessionKind string, personaDriver *string) (string, error) {
	return domain.ResolveProviderForSession(cfg, sessionKind, personaDriver)
}

func gateApprovalConsequence(providerID, item string, added bool) string {
	kind := "unverified ACP driver gate"
	if domain.IsObservedApprovableGate(item) {
		kind = "observed-value gate"
	}
	if added {
		switch item {
		case domain.GateCallerMCPAttach:
			return fmt.Sprintf("allows %s sessions to proceed with %s %q by sending require_mcp_attach_verification=false and recording unverified evidence in attempt audits", providerID, kind, item)
		case domain.GateConfigIsolation:
			return fmt.Sprintf("allows %s sessions to proceed when %s %q Group 1 reports unverified (sending required=false) while still refusing enforced/reported violations", providerID, kind, item)
		case domain.GateReadScope:
			return fmt.Sprintf("allows %s sessions to proceed even when native tools read outside the workspace (%s %q); records observed value and evidence in attempt audits", providerID, kind, item)
		case domain.GateWebSearchPresent:
			return fmt.Sprintf("allows %s sessions to proceed when a non-removable provider web search tool is present (%s %q); records observed value and evidence in attempt audits", providerID, kind, item)
		default:
			return fmt.Sprintf("allows %s sessions to proceed when %s %q is unobservable (sending required=false) and records unverified evidence in attempt audits", providerID, kind, item)
		}
	}
	return fmt.Sprintf("removes owner approval for %s gate %q; sessions will be refused before turn 1 if this gate is violated or unverified", providerID, item)
}

// dolgoraeBinaryPathChanged reports whether ai.dolgorae.binary_path changed.
func dolgoraeBinaryPathChanged(oldCfg, nextCfg map[string]any) bool {
	read := func(cfg map[string]any) string {
		ai, _ := cfg["ai"].(map[string]any)
		d, _ := ai["dolgorae"].(map[string]any)
		bp, _ := d["binary_path"].(string)
		return bp
	}
	return read(oldCfg) != read(nextCfg)
}

// dolgoraeImpact computes the configuration plan impact for Dolgorae binary,
// provider selection, session-kind defaults, and gate approvals (T-012-05-07).
func dolgoraeImpact(oldCfg, nextCfg map[string]any) (map[string]any, bool) {
	oldRaw, _ := json.Marshal(oldCfg)
	nextRaw, _ := json.Marshal(nextCfg)
	oldD, err1 := ExtractDolgoraeConfig(oldRaw)
	nextD, err2 := ExtractDolgoraeConfig(nextRaw)
	if err1 != nil || err2 != nil {
		return nil, false
	}
	binaryChanged := oldD.BinaryPath != nextD.BinaryPath
	providerChanges := map[string]any{}
	for _, pid := range domain.DolgoraeProviders() {
		o, n := oldD.ProviderEnabled(pid), nextD.ProviderEnabled(pid)
		if o != n {
			providerChanges[pid] = map[string]any{"before": o, "after": n}
		}
	}
	defaultChanges := map[string]any{}
	for _, kind := range []string{domain.SessionKindJudgment, domain.SessionKindManager, domain.SessionKindWorkspaceWriting} {
		o, n := oldD.DefaultProvider(kind), nextD.DefaultProvider(kind)
		if o != n {
			defaultChanges[kind] = map[string]any{"before": o, "after": n}
		}
	}
	approvalChanges := []map[string]any{}
	for _, pid := range domain.DolgoraeProviders() {
		oldSet := oldD.ApprovalMap(pid)
		nextSet := nextD.ApprovalMap(pid)
		for _, item := range domain.ApprovableGateItems() {
			had, has := oldSet[item], nextSet[item]
			if !had && has {
				approvalChanges = append(approvalChanges, map[string]any{
					"provider_id": pid,
					"gate":        item,
					"action":      "added",
					"consequence": gateApprovalConsequence(pid, item, true),
				})
			} else if had && !has {
				approvalChanges = append(approvalChanges, map[string]any{
					"provider_id": pid,
					"gate":        item,
					"action":      "removed",
					"consequence": gateApprovalConsequence(pid, item, false),
				})
			}
		}
	}
	changed := binaryChanged || len(providerChanges) > 0 || len(defaultChanges) > 0 || len(approvalChanges) > 0
	if !changed {
		return nil, false
	}
	out := map[string]any{
		"effective_timing":     "next_session_or_controlled_restart",
		"binary_path_changed":  binaryChanged,
		"standing_agy_applied": nextD.StandingAgyApplied,
		"standing_agy_gates":   domain.StandingAgyGateApprovals(),
	}
	if len(providerChanges) > 0 {
		out["provider_enablement_changes"] = providerChanges
	}
	if len(defaultChanges) > 0 {
		out["default_provider_changes"] = defaultChanges
	}
	if len(approvalChanges) > 0 {
		out["gate_approval_changes"] = approvalChanges
	}
	// Preserve slice stability for callers inspecting standing_agy_gates.
	if nextD.StandingAgyApplied && !slices.Equal(nextD.GateApprovals[domain.ProviderAgy], domain.StandingAgyGateApprovals()) {
		out["standing_agy_gates"] = nextD.GateApprovals[domain.ProviderAgy]
	}
	requiresConfirm := binaryChanged || len(approvalChanges) > 0
	return out, requiresConfirm
}
