package domain

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

//go:embed role_contracts/judgment.txt role_contracts/manager.txt role_contracts/workspace_writing.txt
var roleContractFS embed.FS

// Manager session kinds matching EPIC-012.
const (
	SessionKindJudgment         = "judgment"
	SessionKindManager          = "manager"
	SessionKindWorkspaceWriting = "workspace_writing"
)

var sessionKindOrder = []string{
	SessionKindJudgment,
	SessionKindManager,
	SessionKindWorkspaceWriting,
}

var personaIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

// ValidPersonaID reports whether id matches the canonical persona identifier grammar.
func ValidPersonaID(id string) bool {
	return personaIDPattern.MatchString(id)
}

// ValidSessionKind reports whether kind is one of the fixed release session kinds.
func ValidSessionKind(kind string) bool {
	switch kind {
	case SessionKindJudgment, SessionKindManager, SessionKindWorkspaceWriting:
		return true
	default:
		return false
	}
}

// RoleContract returns the immutable embedded fixed role contract for kind.
func RoleContract(kind string) (string, error) {
	if !ValidSessionKind(kind) {
		return "", fmt.Errorf("%w: unsupported session kind %q", ErrInvalidTarget, kind)
	}
	raw, err := roleContractFS.ReadFile("role_contracts/" + kind + ".txt")
	if err != nil {
		return "", err
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	return strings.TrimRight(text, "\n"), nil
}

// RoleContractSummary exposes immutable metadata about one embedded role contract.
type RoleContractSummary struct {
	SessionKind string `json:"session_kind"`
	SHA256      string `json:"sha256"`
	ByteSize    int    `json:"byte_size"`
}

// AllRoleContractSummaries returns deterministic summaries of all embedded role contracts.
func AllRoleContractSummaries() []RoleContractSummary {
	out := make([]RoleContractSummary, 0, len(sessionKindOrder))
	for _, kind := range sessionKindOrder {
		text, err := RoleContract(kind)
		if err != nil {
			continue
		}
		sum := sha256.Sum256([]byte(text))
		out = append(out, RoleContractSummary{
			SessionKind: kind,
			SHA256:      hex.EncodeToString(sum[:]),
			ByteSize:    len(text),
		})
	}
	return out
}

// Persona is an owner-authored behavior profile stored in effective configuration.
type Persona struct {
	Name         string  `json:"name"`
	Instructions string  `json:"instructions"`
	Driver       *string `json:"driver,omitempty"`
	Model        *string `json:"model,omitempty"`
	Effort       *string `json:"effort,omitempty"`
	WebSearch    *bool   `json:"web_search,omitempty"`
}

// PersonasConfig is the library-level persona library in effective configuration.
type PersonasConfig struct {
	DefaultPersonaID *string            `json:"default_persona_id,omitempty"`
	Items            map[string]Persona `json:"items,omitempty"`
}

// ProjectPersonasConfig captures per-project persona assignments in effective configuration.
type ProjectPersonasConfig struct {
	PersonaIDs       []string `json:"persona_ids,omitempty"`
	DefaultPersonaID *string  `json:"default_persona_id,omitempty"`
}

// ResolvedPersona is the effective persona selected for a run.
type ResolvedPersona struct {
	PersonaID    string  `json:"persona_id,omitempty"`
	Name         string  `json:"name,omitempty"`
	Instructions string  `json:"instructions,omitempty"`
	Driver       *string `json:"driver,omitempty"`
	Model        *string `json:"model,omitempty"`
	Effort       *string `json:"effort,omitempty"`
	WebSearch    *bool   `json:"web_search,omitempty"`
	Source       string  `json:"source"` // "explicit", "project_default", "library_default", or "none"
}

// PersonaListView is the owner-facing read projection for personas and embedded role contracts.
type PersonaListView struct {
	ConfigRevision   int64                            `json:"config_revision"`
	DefaultPersonaID *string                          `json:"default_persona_id"`
	Items            map[string]Persona               `json:"items"`
	Projects         map[string]ProjectPersonasConfig `json:"projects"`
	RoleContracts    []RoleContractSummary            `json:"role_contracts"`
}

// ResolvePersona selects the effective persona using the canonical precedence:
// explicit run persona -> project default -> library default -> empty/none.
func ResolvePersona(lib PersonasConfig, proj ProjectPersonasConfig, explicitID string) (ResolvedPersona, error) {
	lookup := func(id, source string) (ResolvedPersona, error) {
		p, ok := lib.Items[id]
		if !ok {
			return ResolvedPersona{}, fmt.Errorf("%w: persona %q not found", ErrNotFound, id)
		}
		return ResolvedPersona{
			PersonaID:    id,
			Name:         p.Name,
			Instructions: p.Instructions,
			Driver:       p.Driver,
			Model:        p.Model,
			Effort:       p.Effort,
			WebSearch:    p.WebSearch,
			Source:       source,
		}, nil
	}
	if explicitID != "" {
		if !ValidPersonaID(explicitID) {
			return ResolvedPersona{}, fmt.Errorf("%w: invalid persona_id %q", ErrInvalidTarget, explicitID)
		}
		return lookup(explicitID, "explicit")
	}
	if proj.DefaultPersonaID != nil && *proj.DefaultPersonaID != "" {
		return lookup(*proj.DefaultPersonaID, "project_default")
	}
	if lib.DefaultPersonaID != nil && *lib.DefaultPersonaID != "" {
		return lookup(*lib.DefaultPersonaID, "library_default")
	}
	return ResolvedPersona{Source: "none"}, nil
}

// ComposeSessionInstructions deterministically composes the fixed role contract
// followed by the owner-selected persona instructions and returns its SHA-256 hex digest.
func ComposeSessionInstructions(sessionKind, personaText string) (text, digest string, err error) {
	contract, err := RoleContract(sessionKind)
	if err != nil {
		return "", "", err
	}
	normalized := strings.ReplaceAll(personaText, "\r\n", "\n")
	if strings.TrimSpace(normalized) == "" {
		text = contract
	} else {
		text = contract + "\n\n" + normalized
	}
	sum := sha256.Sum256([]byte(text))
	return text, hex.EncodeToString(sum[:]), nil
}

// ComputeNoteIDsDigest returns the sorted unique note IDs and the SHA-256 hex
// digest of their canonical JSON array representation.
func ComputeNoteIDsDigest(ids []string) ([]string, string) {
	seen := make(map[string]struct{}, len(ids))
	sorted := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		sorted = append(sorted, id)
	}
	sort.Strings(sorted)
	raw, _ := json.Marshal(sorted)
	sum := sha256.Sum256(raw)
	return sorted, hex.EncodeToString(sum[:])
}

// ManagerSessionBinding binds immutable session kind, composed instruction digest,
// and delivered note identities into ProviderSemanticRequestSHA without exposing
// note bodies.
type ManagerSessionBinding struct {
	SessionKind       string   `json:"session_kind"`
	PersonaID         string   `json:"persona_id,omitempty"`
	InstructionDigest string   `json:"instruction_digest"`
	NoteIDs           []string `json:"note_ids,omitempty"`
	NoteIDsDigest     string   `json:"note_ids_digest"`
	WebSearch         bool     `json:"web_search,omitempty"`
	BaseVersionID     string   `json:"base_version_id,omitempty"`
	DocumentID        string   `json:"document_id,omitempty"`
	ProjectID         string   `json:"project_id,omitempty"`
}
