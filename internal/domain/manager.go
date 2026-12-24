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
	ErrManagerAuth         = errors.New("manager credential unauthorized")
	ErrManagerExpired      = errors.New("manager credential expired")
	ErrManagerRevoked      = errors.New("manager credential revoked")
	ErrManagerMismatch     = errors.New("manager credential attempt mismatch")
	ErrManagerSourceDenied = errors.New("source denied for manager provider")
	ErrManagerNoMatch      = errors.New("correction old_text not found")
	ErrManagerAmbiguous    = errors.New("correction old_text matched multiple times")
	ErrManagerStaleBase    = errors.New("correction base_version_id is not latest")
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
