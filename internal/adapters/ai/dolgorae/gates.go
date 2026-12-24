package dolgorae

import (
	"fmt"
	"slices"

	"haeryong.local/haeryong/internal/domain"
)

// GateInput specifies the session-kind constraints and provider approvals used
// to build Dolgorae creation constraints and evaluate effective_settings before
// sending turn 1 (T-012-05-02, T-012-05-03).
type GateInput struct {
	ProviderID       string
	SessionKind      string
	RequestWebSearch bool
	UseCallerMCP     bool
	CallerMCPServer  string
	ReadRoots        []string
	Approvals        map[string]bool
}

// GateEvaluation holds the complete pre-turn audit and refusal decision.
type GateEvaluation struct {
	Passed            bool
	RefusalReason     string // normalized Haeryong reason when !Passed
	RefusalDetail     string // safe concise diagnostic (no secrets)
	Outcomes          []domain.DolgoraeGateOutcome
	EffectiveSettings map[string]domain.DolgoraeEffectiveValue
	DriverBinary      domain.DolgoraeBinaryIdentity
}

// BuildSessionConstraints constructs Dolgorae SessionConstraints for the
// requested session kind. It sets required=false (and
// require_mcp_attach_verification=false for caller MCP forwarding) ONLY on gate
// items carrying an active owner approval for that provider.
func BuildSessionConstraints(in GateInput) (SessionConstraints, bool) {
	approved := func(item string) bool {
		return in.Approvals != nil && in.Approvals[item]
	}

	writeScope := "none"
	nativeTools := "none"
	allowedMCP := []string{}
	if in.SessionKind == domain.SessionKindWorkspaceWriting {
		writeScope = "workspace_only"
		nativeTools = "workspace_files"
	}
	if in.UseCallerMCP && in.CallerMCPServer != "" {
		allowedMCP = []string{in.CallerMCPServer}
	}

	constraints := SessionConstraints{
		NetworkAccess: &Constraint[bool]{
			Value:    false,
			Required: !approved(domain.GateNetworkAccess),
		},
		WriteScope: &Constraint[string]{
			Value:    writeScope,
			Required: !approved(domain.GateWriteScope),
		},
		ReadScope: &Constraint[string]{
			Value:    "workspace_only",
			Required: !approved(domain.GateReadScope),
		},
		NonPersistentHistory: &Constraint[bool]{
			Value:    true,
			Required: false, // Record item
		},
		ToolSurface: &Constraint[ToolSurfaceConstraint]{
			Value: ToolSurfaceConstraint{
				NativeTools:       nativeTools,
				AllowedMCPServers: allowedMCP,
			},
			Required: !approved(domain.GateToolSurface),
		},
		ConfigIsolation: &Constraint[bool]{
			Value:    true,
			Required: !approved(domain.GateConfigIsolation),
		},
	}

	if in.RequestWebSearch {
		constraints.WebSearch = &Constraint[bool]{Value: true, Required: true}
	} else {
		constraints.WebSearch = &Constraint[bool]{
			Value:    false,
			Required: !approved(domain.GateWebSearchPresent),
		}
	}

	if len(in.ReadRoots) > 0 {
		roots := append([]string(nil), in.ReadRoots...)
		constraints.ReadRoots = &Constraint[[]string]{
			Value:    roots,
			Required: false,
		}
	}

	requireMCPAttachVerification := true
	if in.UseCallerMCP && approved(domain.GateCallerMCPAttach) {
		requireMCPAttachVerification = false
	}
	return constraints, requireMCPAttachVerification
}

func normalizeEvidence(ev string) string {
	switch ev {
	case domain.EvidenceProviderReported, domain.EvidenceDolgoraeEnforced:
		return ev
	default:
		return domain.EvidenceUnverified
	}
}

func observedEvidence(ev string) bool {
	return ev == domain.EvidenceProviderReported || ev == domain.EvidenceDolgoraeEnforced
}

// EvaluateGates evaluates every EPIC-012 gate against Dolgorae's reported
// SessionEffectiveSettings before turn 1. It refuses without sending a turn on:
//   - usage_billed or any non-subscription auth_mode (NEVER owner-approvable)
//   - unqualified driver_binary (NEVER owner-approvable)
//   - observed violation (provider_reported or dolgorae_enforced), except the
//     two owner-approvable observed items (read_scope, web_search_present)
//   - unobservable (unverified) gate without active approval for that provider
//     (treating config_isolation Group 1 with evidence="unverified" as
//     unobservable per the 2026-12-24 owner amendment).
func EvaluateGates(in GateInput, settings SessionEffectiveSettings) GateEvaluation {
	approved := func(item string) bool {
		return in.Approvals != nil && in.Approvals[item]
	}

	eval := GateEvaluation{
		Passed:            true,
		EffectiveSettings: map[string]domain.DolgoraeEffectiveValue{},
	}

	recordEffective := func(key string, val any, ev string) {
		eval.EffectiveSettings[key] = domain.DolgoraeEffectiveValue{
			Value:    val,
			Evidence: normalizeEvidence(ev),
		}
	}

	refuse := func(gate string, val any, ev, normalizedReason, detail string) {
		ev = normalizeEvidence(ev)
		eval.Outcomes = append(eval.Outcomes, domain.DolgoraeGateOutcome{
			Gate:     gate,
			Outcome:  "refused",
			Value:    val,
			Evidence: ev,
			Reason:   detail,
		})
		if eval.Passed {
			eval.Passed = false
			eval.RefusalReason = normalizedReason
			eval.RefusalDetail = detail
		}
	}

	satisfy := func(gate string, val any, ev string) {
		eval.Outcomes = append(eval.Outcomes, domain.DolgoraeGateOutcome{
			Gate:     gate,
			Outcome:  "satisfied",
			Value:    val,
			Evidence: normalizeEvidence(ev),
		})
	}

	approveOverride := func(gate string, val any, ev, detail string) {
		eval.Outcomes = append(eval.Outcomes, domain.DolgoraeGateOutcome{
			Gate:     gate,
			Outcome:  "approved_override",
			Value:    val,
			Evidence: normalizeEvidence(ev),
			Reason:   detail,
		})
	}

	approveUnverified := func(gate string, val any, detail string) {
		eval.Outcomes = append(eval.Outcomes, domain.DolgoraeGateOutcome{
			Gate:     gate,
			Outcome:  "approved_unverified",
			Value:    val,
			Evidence: domain.EvidenceUnverified,
			Reason:   detail,
		})
	}

	recordOnly := func(gate string, val any, ev string) {
		eval.Outcomes = append(eval.Outcomes, domain.DolgoraeGateOutcome{
			Gate:     gate,
			Outcome:  "recorded",
			Value:    val,
			Evidence: normalizeEvidence(ev),
		})
	}

	// Capture effective settings map for audit (T-012-05-03).
	recordEffective("working_directory", settings.WorkingDirectory.Value, settings.WorkingDirectory.Evidence)
	recordEffective("auth_mode", settings.AuthMode.Value, settings.AuthMode.Evidence)
	recordEffective("network_access", settings.NetworkAccess.Value, settings.NetworkAccess.Evidence)
	recordEffective("web_search", settings.WebSearch.Value, settings.WebSearch.Evidence)
	recordEffective("write_scope", settings.WriteScope.Value, settings.WriteScope.Evidence)
	recordEffective("read_scope", settings.ReadScope.Value, settings.ReadScope.Evidence)
	recordEffective("read_roots", settings.ReadRoots.Value, settings.ReadRoots.Evidence)
	recordEffective("non_persistent_history", settings.NonPersistentHistory.Value, settings.NonPersistentHistory.Evidence)
	recordEffective("tool_surface", settings.ToolSurface.Value, settings.ToolSurface.Evidence)
	recordEffective("config_isolation_group_1", settings.ConfigIsolation.Group1.Value, settings.ConfigIsolation.Group1.Evidence)
	recordEffective("config_isolation_group_2", settings.ConfigIsolation.Group2.Value, settings.ConfigIsolation.Group2.Evidence)
	recordEffective("mcp_servers", settings.MCPServers.Value, settings.MCPServers.Evidence)
	recordEffective("approval_behavior", settings.ApprovalBehavior.Value, settings.ApprovalBehavior.Evidence)
	recordEffective("driver_binary", settings.DriverBinary.Value, settings.DriverBinary.Evidence)
	if settings.Model.Value != nil {
		recordEffective("model", settings.Model.Value, settings.Model.Evidence)
	}
	if settings.Effort.Value != nil {
		recordEffective("effort", settings.Effort.Value, settings.Effort.Evidence)
	}

	if settings.DriverBinary.Value != nil {
		b := settings.DriverBinary.Value
		if b.Path != nil {
			eval.DriverBinary.Path = *b.Path
		}
		if b.SHA256 != nil {
			eval.DriverBinary.SHA256 = *b.SHA256
		}
		if b.Version != nil {
			eval.DriverBinary.Version = *b.Version
		}
		eval.DriverBinary.Qualified = b.Qualified
	}

	// 1. Subscription authentication (NEVER owner-approvable).
	authEv := normalizeEvidence(settings.AuthMode.Evidence)
	if settings.AuthMode.Value == "usage_billed" {
		refuse("auth_mode", settings.AuthMode.Value, authEv, "auth_required", "usage_billed authentication is always refused")
	} else if !observedEvidence(authEv) || settings.AuthMode.Value != "subscription" {
		refuse("auth_mode", settings.AuthMode.Value, authEv, "auth_required", fmt.Sprintf("subscription authentication required (got %q, %s)", settings.AuthMode.Value, authEv))
	} else {
		satisfy("auth_mode", settings.AuthMode.Value, authEv)
	}

	// 2. Qualified provider CLI version (NEVER owner-approvable).
	binEv := normalizeEvidence(settings.DriverBinary.Evidence)
	if settings.DriverBinary.Value == nil || !settings.DriverBinary.Value.Qualified {
		refuse("driver_binary", eval.DriverBinary, binEv, "provider_unavailable", "provider CLI binary is not qualified against driver minimum_version")
	} else if !observedEvidence(binEv) {
		refuse("driver_binary", eval.DriverBinary, binEv, "provider_unavailable", "provider CLI binary qualification is unverified")
	} else {
		satisfy("driver_binary", eval.DriverBinary, binEv)
	}

	// 3. Network access off.
	netEv := normalizeEvidence(settings.NetworkAccess.Evidence)
	if settings.NetworkAccess.Value != nil && *settings.NetworkAccess.Value {
		// Explicit contradiction violates the gate even if evidence is unverified (F13).
		refuse(domain.GateNetworkAccess, true, netEv, "provider_failed", "reported network_access=true violates gate (not owner-overridable)")
	} else if observedEvidence(netEv) && settings.NetworkAccess.Value != nil {
		satisfy(domain.GateNetworkAccess, false, netEv)
	} else if approved(domain.GateNetworkAccess) {
		approveUnverified(domain.GateNetworkAccess, settings.NetworkAccess.Value, "approved unverified network_access")
	} else {
		refuse(domain.GateNetworkAccess, settings.NetworkAccess.Value, netEv, "provider_failed", "unverified network_access refused without owner approval")
	}

	// 4. Web search absent unless requested (owner-approvable observed item).
	wsEv := normalizeEvidence(settings.WebSearch.Evidence)
	if in.RequestWebSearch {
		if observedEvidence(wsEv) && settings.WebSearch.Value != nil && *settings.WebSearch.Value {
			satisfy(domain.GateWebSearchPresent, true, wsEv)
		} else if !observedEvidence(wsEv) && approved(domain.GateWebSearchPresent) {
			approveUnverified(domain.GateWebSearchPresent, settings.WebSearch.Value, "approved unverified web_search")
		} else {
			recordOnly(domain.GateWebSearchPresent, settings.WebSearch.Value, wsEv)
		}
	} else if observedEvidence(wsEv) && settings.WebSearch.Value != nil {
		if !*settings.WebSearch.Value {
			satisfy(domain.GateWebSearchPresent, false, wsEv)
		} else if approved(domain.GateWebSearchPresent) {
			approveOverride(domain.GateWebSearchPresent, true, wsEv, "owner-approved non-removable web search tool present")
		} else {
			refuse(domain.GateWebSearchPresent, true, wsEv, "provider_failed", "provider web search tool is present without owner approval")
		}
	} else if approved(domain.GateWebSearchPresent) {
		approveUnverified(domain.GateWebSearchPresent, settings.WebSearch.Value, "approved unverified web_search_present")
	} else {
		refuse(domain.GateWebSearchPresent, settings.WebSearch.Value, wsEv, "provider_failed", "unverified web_search_present refused without owner approval")
	}

	// 5. Write scope.
	wantWrite := "none"
	if in.SessionKind == domain.SessionKindWorkspaceWriting {
		wantWrite = "workspace_only"
	}
	wEv := normalizeEvidence(settings.WriteScope.Evidence)
	if settings.WriteScope.Value != nil && *settings.WriteScope.Value != wantWrite {
		// Explicit contradiction violates the gate even if evidence is unverified (F13).
		refuse(domain.GateWriteScope, *settings.WriteScope.Value, wEv, "provider_failed", fmt.Sprintf("reported write_scope=%q violates required %q", *settings.WriteScope.Value, wantWrite))
	} else if observedEvidence(wEv) && settings.WriteScope.Value != nil {
		satisfy(domain.GateWriteScope, *settings.WriteScope.Value, wEv)
	} else if approved(domain.GateWriteScope) {
		approveUnverified(domain.GateWriteScope, settings.WriteScope.Value, "approved unverified write_scope")
	} else {
		refuse(domain.GateWriteScope, settings.WriteScope.Value, wEv, "provider_failed", "unverified write_scope refused without owner approval")
	}

	// 6. Tool surface (removed or contained).
	wantNative := "none"
	if in.SessionKind == domain.SessionKindWorkspaceWriting {
		wantNative = "workspace_files"
	}
	tsEv := normalizeEvidence(settings.ToolSurface.Evidence)
	toolSurfaceMatches := func(rep *ToolSurfaceReport, requireEnforcer bool) bool {
		formOK := rep.Form == "removed" || rep.Form == "contained"
		nativeOK := rep.NativeTools != nil && *rep.NativeTools == wantNative
		mcpOK := true
		for _, srv := range rep.AllowedMCPServers {
			if !in.UseCallerMCP || srv != in.CallerMCPServer {
				mcpOK = false
				break
			}
		}
		if requireEnforcer {
			return formOK && nativeOK && mcpOK && rep.Enforcer != "unknown" && rep.Enforcer != ""
		}
		return formOK && nativeOK && mcpOK
	}
	if settings.ToolSurface.Value != nil && !toolSurfaceMatches(settings.ToolSurface.Value, observedEvidence(tsEv)) {
		// Explicit contradiction violates the gate even if evidence is unverified (F13).
		refuse(domain.GateToolSurface, settings.ToolSurface.Value, tsEv, "provider_failed", "reported tool_surface violates session-kind constraint")
	} else if observedEvidence(tsEv) && settings.ToolSurface.Value != nil {
		satisfy(domain.GateToolSurface, settings.ToolSurface.Value, tsEv)
	} else if approved(domain.GateToolSurface) {
		approveUnverified(domain.GateToolSurface, settings.ToolSurface.Value, "approved unverified tool_surface")
	} else {
		refuse(domain.GateToolSurface, settings.ToolSurface.Value, tsEv, "provider_failed", "unverified tool_surface refused without owner approval")
	}

	// 7. Config isolation Group 1 (hooks, plugins, user MCP servers removed).
	// Per the 2026-12-24 amendment, Group 1 with evidence="unverified" is
	// treated as unobservable (approvable), NOT as an observed violation.
	ciEv := normalizeEvidence(settings.ConfigIsolation.Group1.Evidence)
	if observedEvidence(ciEv) && settings.ConfigIsolation.Group1.Value != nil {
		g1 := settings.ConfigIsolation.Group1.Value
		if g1.Isolated && g1.HooksRemoved && g1.PluginsRemoved && g1.UserMCPServersRemoved {
			satisfy(domain.GateConfigIsolation, g1, ciEv)
		} else {
			refuse(domain.GateConfigIsolation, g1, ciEv, "provider_failed", "observed config_isolation group_1 is not isolated")
		}
	} else if approved(domain.GateConfigIsolation) {
		approveUnverified(domain.GateConfigIsolation, settings.ConfigIsolation.Group1.Value, "approved unverified config_isolation group_1")
	} else {
		refuse(domain.GateConfigIsolation, settings.ConfigIsolation.Group1.Value, ciEv, "provider_failed", "unverified config_isolation group_1 refused without owner approval")
	}

	// 8. Caller MCP server attached (required for manager, or workspace_writing when used).
	if in.UseCallerMCP && in.CallerMCPServer != "" {
		mcpEv := normalizeEvidence(settings.MCPServers.Evidence)
		if observedEvidence(mcpEv) && settings.MCPServers.Value != nil {
			found := false
			for _, srv := range *settings.MCPServers.Value {
				if srv.Name == in.CallerMCPServer && srv.Attached {
					found = true
					break
				}
			}
			if found {
				satisfy(domain.GateCallerMCPAttach, settings.MCPServers.Value, mcpEv)
			} else {
				refuse(domain.GateCallerMCPAttach, settings.MCPServers.Value, mcpEv, "provider_failed", fmt.Sprintf("caller MCP server %q is not attached", in.CallerMCPServer))
			}
		} else if approved(domain.GateCallerMCPAttach) {
			approveUnverified(domain.GateCallerMCPAttach, settings.MCPServers.Value, "approved unverified caller_mcp_attach")
		} else {
			refuse(domain.GateCallerMCPAttach, settings.MCPServers.Value, mcpEv, "provider_failed", "unverified caller_mcp_attach refused without owner approval")
		}
	}

	// 9. Reads confined to workspace (owner-approvable observed item).
	rsEv := normalizeEvidence(settings.ReadScope.Evidence)
	if observedEvidence(rsEv) && settings.ReadScope.Value != nil {
		actual := *settings.ReadScope.Value
		if actual == "workspace_only" {
			satisfy(domain.GateReadScope, actual, rsEv)
		} else if approved(domain.GateReadScope) {
			approveOverride(domain.GateReadScope, actual, rsEv, "owner-approved read_scope outside workspace")
		} else {
			refuse(domain.GateReadScope, actual, rsEv, "provider_failed", fmt.Sprintf("observed read_scope=%q outside workspace without owner approval", actual))
		}
	} else if approved(domain.GateReadScope) {
		approveUnverified(domain.GateReadScope, settings.ReadScope.Value, "approved unverified read_scope")
	} else {
		refuse(domain.GateReadScope, settings.ReadScope.Value, rsEv, "provider_failed", "unverified read_scope refused without owner approval")
	}

	// 10. Record-only items (never refuse).
	recordOnly("config_isolation_group_2", settings.ConfigIsolation.Group2.Value, settings.ConfigIsolation.Group2.Evidence)
	recordOnly("non_persistent_history", settings.NonPersistentHistory.Value, settings.NonPersistentHistory.Evidence)
	if settings.ConfigIsolation.Group2.Value != nil {
		g2 := settings.ConfigIsolation.Group2.Value
		if len(g2.LoadedInstructionSources) > 0 {
			recordEffective("user_instruction_sources", slices.Clone(g2.LoadedInstructionSources), settings.ConfigIsolation.Group2.Evidence)
		}
		if len(g2.RemainingSkills) > 0 {
			recordEffective("remaining_skills", slices.Clone(g2.RemainingSkills), settings.ConfigIsolation.Group2.Evidence)
		}
	}

	return eval
}

// EvaluateExitProof evaluates post-session exit_proof (N4, T-012-05-08).
// Workspace capture is permitted ONLY when BOTH leader exit and an empty
// process group are confirmed. Unknown, nil, or partial proof ALWAYS refuses
// capture regardless of any owner approvals.
func EvaluateExitProof(proof *ExitProof) *domain.DolgoraeExitProof {
	out := &domain.DolgoraeExitProof{
		PGIDEmpty:               "unknown",
		WorkspaceCaptureAllowed: false,
	}
	if proof == nil {
		out.Reason = "exit_proof_missing"
		return out
	}
	if proof.PGID != nil {
		pgid := int(*proof.PGID)
		out.PGID = &pgid
	}
	out.LeaderExitKind = proof.LeaderExit.Kind
	out.LeaderExit = proof.LeaderExit.Kind == "code" || proof.LeaderExit.Kind == "signal"
	switch proof.PGIDEmpty {
	case "empty", "not_empty":
		out.PGIDEmpty = proof.PGIDEmpty
	default:
		out.PGIDEmpty = "unknown"
	}
	if out.LeaderExit && out.PGIDEmpty == "empty" {
		out.WorkspaceCaptureAllowed = true
		return out
	}
	switch {
	case !out.LeaderExit && out.PGIDEmpty != "empty":
		out.Reason = "leader_exit_and_pgid_unconfirmed"
	case !out.LeaderExit:
		out.Reason = "leader_exit_unconfirmed"
	case out.PGIDEmpty == "not_empty":
		out.Reason = "process_group_not_empty"
	default:
		out.Reason = "process_group_unknown"
	}
	return out
}
