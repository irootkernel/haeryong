package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

// Manager tool server constants and default/maximum pagination and slice bounds.
// Documented in docs/testing/manager-tools.md.
const (
	ManagerCredentialVersion = 1
	ManagerDefaultLimit      = 50
	ManagerMaxLimit          = 200
	ManagerDefaultLineLimit  = 200
	ManagerMaxLineLimit      = 1000
	ManagerDefaultMaxBytes   = 65536
	ManagerMaxBytes          = 262144
	ManagerMinTTLSeconds     = 1
	ManagerMaxTTLSeconds     = 86400
)

var managerAttemptIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

var (
	ErrManagerAuth             = errors.New("manager credential unauthorized")
	ErrManagerExpired          = errors.New("manager credential expired")
	ErrManagerRevoked          = errors.New("manager credential revoked")
	ErrManagerMismatch         = errors.New("manager credential attempt mismatch")
	ErrManagerSourceDenied     = errors.New("source denied for manager provider")
	ErrManagerNoMatch          = errors.New("correction old_text not found")
	ErrManagerAmbiguous        = errors.New("correction old_text matched multiple times")
	ErrManagerStaleBase        = errors.New("correction base_version_id is not latest")
	ErrManagerTrashAutoBlocked = errors.New("trash proposals cannot be auto-applied")
	ErrManagerCancelled        = errors.New("manager run cancelled")
	ErrManagerWebSearchHeld    = errors.New("finding held because attempt recorded web search")
	ErrManagerNoOutputHeld     = errors.New("finding held because attempt ended without final output")
	ErrManagerBudgetExhausted  = errors.New("manager run budget exhausted")
)

// ManagerCredential records an attempt-scoped manager tool server credential.
// Only the SHA-256 hex digest of the bearer token is stored.
type ManagerCredential struct {
	ID         string  `json:"credential_id"`
	AttemptID  string  `json:"attempt_id"`
	ProviderID string  `json:"provider_id"`
	TokenHash  string  `json:"-"`
	CreatedAt  string  `json:"created_at"`
	ExpiresAt  string  `json:"expires_at"`
	Revoked    bool    `json:"revoked"`
	ScanJobID  *string `json:"scan_job_id,omitempty"`
}

// ManagerCredentialFile is the private 0600 regular file passed to
// `haeryong manager-mcp --credential-file <path>`. Never emit its Token in
// argv, logs, events, or tool call audit rows.
type ManagerCredentialFile struct {
	Version      int    `json:"version"`
	CredentialID string `json:"credential_id"`
	AttemptID    string `json:"attempt_id"`
	ProviderID   string `json:"provider_id"`
	Token        string `json:"token"`
	ExpiresAt    string `json:"expires_at"`
}

// ManagerToolCall is one durable audit entry for a manager MCP tool invocation.
type ManagerToolCall struct {
	Sequence     int64  `json:"sequence"`
	ID           string `json:"call_id"`
	AttemptID    string `json:"attempt_id"`
	CredentialID string `json:"credential_id"`
	ToolName     string `json:"tool_name"`
	ArgsSHA256   string `json:"args_sha256"`
	Outcome      string `json:"outcome"`
	ErrorCode    string `json:"error_code,omitempty"`
	CalledAt     string `json:"called_at"`
}

// ManagerToolCallPage is a paginated list of audit rows for one attempt.
type ManagerToolCallPage struct {
	AttemptID  string            `json:"attempt_id"`
	Items      []ManagerToolCall `json:"items"`
	NextCursor *string           `json:"next_cursor"`
}

// ManagerTextCorrectionProposal is the structured proposal payload stored in a
// `new_version_proposal` finding created by `propose_text_correction`.
type ManagerTextCorrectionProposal struct {
	OriginUnit struct {
		ProjectID  string `json:"project_id"`
		DocumentID string `json:"document_id"`
		VersionID  string `json:"version_id"`
	} `json:"origin_unit"`
	Correction struct {
		PagePath string `json:"page_path"`
		OldText  string `json:"old_text"`
		NewText  string `json:"new_text"`
	} `json:"correction"`
}

// ManagerCorrectionResult is returned when an accepted text correction finding
// is materialized as an unpublished draft candidate via the existing draft engine.
type ManagerCorrectionResult struct {
	FindingID         string    `json:"finding_id"`
	DraftID           string    `json:"draft_id"`
	BaseVersionID     string    `json:"base_version_id"`
	ProposedVersionID string    `json:"proposed_version_id"`
	PagePath          string    `json:"page_path"`
	PayloadSHA256     string    `json:"payload_sha256"`
	Draft             DraftView `json:"draft"`
}

// ManagerAttemptFacts records server-observed attempt safety facts that force
// findings to remain proposals (never auto-applied or auto-drafted).
type ManagerAttemptFacts struct {
	AttemptID          string `json:"attempt_id,omitempty"`
	WebSearchRecorded  bool   `json:"web_search_recorded,omitempty"`
	EndedWithoutOutput bool   `json:"ended_without_output,omitempty"`
	HasFinalOutput     bool   `json:"has_final_output,omitempty"`
}

// ManagerSettlementResult summarizes post-attempt policy settlement for an attempt.
type ManagerSettlementResult struct {
	AttemptID string `json:"attempt_id"`
	Applied   int    `json:"applied"`
	Drafted   int    `json:"drafted"`
	Held      int    `json:"held"`
	Skipped   int    `json:"skipped"`
}

// ManagerApproveRequest carries optional owner lifecycle preconditions matching
// the displayed revision and impact digest.
type ManagerApproveRequest struct {
	ExpectedRevision *int64 `json:"expected_revision,omitempty"`
	ImpactDigest     string `json:"impact_digest,omitempty"`
}

// ManagerLifecycleProposal is the structured proposal payload stored in a
// `lifecycle_proposal` finding created by `propose_lifecycle`.
type ManagerLifecycleProposal struct {
	OriginUnit struct {
		ProjectID  string `json:"project_id"`
		DocumentID string `json:"document_id"`
		VersionID  string `json:"version_id"`
	} `json:"origin_unit"`
	Operation           string               `json:"operation"`
	ReasonClass         string               `json:"reason_class"`
	ReplacingDocumentID *string              `json:"replacing_document_id,omitempty"`
	AttemptFacts        *ManagerAttemptFacts `json:"attempt_facts,omitempty"`
}

// ManagerCorrectionDetail exposes before/after text and target version currency
// for owner-facing text correction proposals.
type ManagerCorrectionDetail struct {
	PagePath        string `json:"page_path"`
	BeforeText      string `json:"before_text"`
	AfterText       string `json:"after_text"`
	TargetVersionID string `json:"target_version_id"`
	BaseIsCurrent   bool   `json:"base_is_current"`
}

// ManagerLifecycleDetail exposes operation, reason class, optional replacing
// document, and live lifecycle impact counts for owner-facing lifecycle proposals.
type ManagerLifecycleDetail struct {
	Operation           string         `json:"operation"`
	ReasonClass         string         `json:"reason_class"`
	ReplacingDocumentID *string        `json:"replacing_document_id,omitempty"`
	CurrentLifecycle    string         `json:"current_lifecycle"`
	ExpectedRevision    int64          `json:"expected_revision"`
	ImpactDigest        string         `json:"impact_digest"`
	Impact              map[string]int `json:"impact"`
	AffectedReferences  int            `json:"affected_references"`
}

// ManagerProposalView is the owner-facing projection returned by HTTP/CLI
// manager proposal list/show surfaces.
type ManagerProposalView struct {
	FindingID        string                   `json:"finding_id"`
	JobID            string                   `json:"job_id"`
	Kind             string                   `json:"kind"`
	Status           string                   `json:"status"`
	ApprovalRequired bool                     `json:"approval_required"`
	Reason           string                   `json:"reason,omitempty"`
	HeldReason       string                   `json:"held_reason,omitempty"`
	Rationale        string                   `json:"rationale"`
	Uncertainty      string                   `json:"uncertainty,omitempty"`
	ProjectID        string                   `json:"project_id"`
	DocumentID       *string                  `json:"document_id"`
	VersionID        *string                  `json:"version_id"`
	PagePath         *string                  `json:"page_path,omitempty"`
	AttemptID        string                   `json:"attempt_id,omitempty"`
	WebSearch        bool                     `json:"web_search_recorded,omitempty"`
	NoFinalOutput    bool                     `json:"ended_without_output,omitempty"`
	Correction       *ManagerCorrectionDetail `json:"correction,omitempty"`
	Lifecycle        *ManagerLifecycleDetail  `json:"lifecycle,omitempty"`
	AppliedRef       json.RawMessage          `json:"applied_ref,omitempty"`
	DecidedBy        *string                  `json:"decided_by,omitempty"`
	DecidedAt        *string                  `json:"decided_at,omitempty"`
	Revision         int64                    `json:"revision"`
	ETag             string                   `json:"etag"`
	CreatedAt        string                   `json:"created_at"`
	UpdatedAt        string                   `json:"updated_at"`
}

// ManagerProposalFilter filters owner-facing manager proposal list queries.
type ManagerProposalFilter struct {
	ProjectID      string
	DocumentID     string
	Kind           string
	Status         string
	AttemptID      string
	ExcludeTrashed bool
	Limit          int
	Cursor         string
}

// ManagerProposalPage is a paginated list of owner-facing manager proposals.
type ManagerProposalPage struct {
	Items      []ManagerProposalView `json:"items"`
	NextCursor *string               `json:"next_cursor"`
}

// ManagerLifecycleApprovalResult is returned when an owner approves a
// `lifecycle_proposal` finding through the existing lifecycle impact plan path.
type ManagerLifecycleApprovalResult struct {
	FindingID string          `json:"finding_id"`
	Status    string          `json:"status"`
	Plan      LifecyclePlan   `json:"plan"`
	Result    LifecycleResult `json:"result"`
}

// ManagerRunRequest requests admission of a manual or scheduled manager run.
type ManagerRunRequest struct {
	ProjectIDs     []string `json:"project_ids,omitempty"`
	IncludeLibrary bool     `json:"include_library,omitempty"`
	PersonaID      string   `json:"persona_id,omitempty"`
	WebSearch      bool     `json:"web_search,omitempty"`
	Origin         string   `json:"-"`
	ScheduleKey    string   `json:"-"`
	OccurrenceID   string   `json:"-"`
}

// ManagerRunJobResult describes one admitted or coalesced manager session job.
type ManagerRunJobResult struct {
	JobID      string   `json:"job_id"`
	ScopeKind  string   `json:"scope_kind"` // "project" or "library"
	ProjectID  string   `json:"project_id,omitempty"`
	ProjectIDs []string `json:"project_ids"`
	PersonaID  string   `json:"persona_id,omitempty"`
	ProviderID string   `json:"provider_id,omitempty"`
	WebSearch  bool     `json:"web_search"`
	State      string   `json:"state"`
	Coalesced  bool     `json:"coalesced"`
	ScopeHash  string   `json:"scope_hash"`
}

// ManagerProviderStatusView exposes owner-visible status, approvals, defaults,
// and latest capability observations for one final model provider.
type ManagerProviderStatusView struct {
	ProviderID            string   `json:"provider_id"`
	DriverID              string   `json:"driver_id"`
	TransportID           string   `json:"transport_id"`
	MinimumVersion        string   `json:"minimum_version"`
	Enabled               bool     `json:"enabled"`
	State                 string   `json:"state"`
	Reason                string   `json:"reason,omitempty"`
	Version               string   `json:"version,omitempty"`
	AuthenticationMode    string   `json:"authentication_mode"`
	Approvals             []string `json:"approvals"`
	StandingAgyApplied    bool     `json:"standing_agy_applied,omitempty"`
	WebSearchPresent      *bool    `json:"web_search_present,omitempty"`
	WorkspaceFileDeletion *bool    `json:"workspace_file_deletion,omitempty"`
}

// ManagerProvidersView is returned by GET /api/v1/manager/providers and
// `haeryong manager providers`. Available under both ai.enabled: false and true.
type ManagerProvidersView struct {
	AIEnabled          bool                        `json:"ai_enabled"`
	ConfigRevision     int64                       `json:"config_revision"`
	DolgoraeConfigured bool                        `json:"dolgorae_configured"`
	DolgoraeReady      bool                        `json:"dolgorae_ready"`
	Defaults           map[string]string           `json:"defaults"`
	Items              []ManagerProviderStatusView `json:"items"`
}

// ManagerRunSummary describes one admitted manager run with its selected
// provider, persona, web_search flag, lifecycle state, and attempt count.
type ManagerRunSummary struct {
	JobID       string   `json:"job_id"`
	ScopeKind   string   `json:"scope_kind"`
	ProjectIDs  []string `json:"project_ids"`
	PersonaID   string   `json:"persona_id,omitempty"`
	ProviderID  string   `json:"provider_id,omitempty"`
	WebSearch   bool     `json:"web_search"`
	Origin      string   `json:"origin,omitempty"`
	State       string   `json:"state"`
	Stage       string   `json:"stage,omitempty"`
	AttemptIDs  []string `json:"attempt_ids"`
	GatesPassed *bool    `json:"gates_passed,omitempty"`
	Refusal     string   `json:"refusal_reason,omitempty"`
	CreatedAt   string   `json:"created_at"`
	UpdatedAt   string   `json:"updated_at"`
}

// ManagerRunListPage is returned by GET /api/v1/manager/runs.
type ManagerRunListPage struct {
	Items      []ManagerRunSummary `json:"items"`
	NextCursor *string             `json:"next_cursor"`
}

// ManagerAttemptAuditView exposes the owner-visible gate outcomes, evidence
// levels, refusal reasons, approvals context, mailbox delivery, web search
// usage, exit proof, and purge result for one provider attempt.
type ManagerAttemptAuditView struct {
	AttemptID    string                `json:"attempt_id"`
	JobID        string                `json:"job_id"`
	ProviderID   string                `json:"provider_id,omitempty"`
	PersonaID    string                `json:"persona_id,omitempty"`
	WebSearch    bool                  `json:"web_search"`
	State        string                `json:"state"`
	Reason       string                `json:"reason,omitempty"`
	RequestID    string                `json:"provider_request_id,omitempty"`
	SessionID    string                `json:"provider_session_id,omitempty"`
	Approvals    []string              `json:"active_approvals"`
	AttemptFacts *ManagerAttemptFacts  `json:"attempt_facts,omitempty"`
	Dolgorae     *DolgoraeSessionAudit `json:"dolgorae,omitempty"`
}

// ManagerRunResult is returned when a manager run is admitted.
type ManagerRunResult struct {
	Origin         string                `json:"origin"`
	ConfigRevision int64                 `json:"config_revision"`
	Jobs           []ManagerRunJobResult `json:"jobs"`
}

// ValidLifecycleProposalOperation checks whether op is a permitted lifecycle proposal target.
func ValidLifecycleProposalOperation(op string) bool {
	return op == "archive" || op == "trash"
}

// ValidLifecycleReasonClass checks whether reason is a valid outdated-document reason class.
func ValidLifecycleReasonClass(reason string) bool {
	switch reason {
	case "historical", "wrong", "duplicate", "replaced":
		return true
	default:
		return false
	}
}

// ValidManagerAttemptID checks whether id is a safe attempt identifier.
func ValidManagerAttemptID(id string) bool {
	return managerAttemptIDPattern.MatchString(id)
}

// HashManagerToken computes the lowercase hex SHA-256 digest of a raw token.
func HashManagerToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// HashManagerArgs computes a deterministic SHA-256 digest over tool arguments.
// It canonicalizes JSON objects (sorted keys, no extra whitespace) when valid JSON.
func HashManagerArgs(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		sum := sha256.Sum256([]byte("{}"))
		return hex.EncodeToString(sum[:])
	}
	var parsed any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
		if canon, err := json.Marshal(parsed); err == nil {
			sum := sha256.Sum256(canon)
			return hex.EncodeToString(sum[:])
		}
	}
	sum := sha256.Sum256([]byte(trimmed))
	return hex.EncodeToString(sum[:])
}
