package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Provider identifier scheme (TASK-012-01):
//   - provider_id names the final model provider that receives disclosed bytes
//     (e.g., "codex", "claude", "agy"). Per-source allow lists (provider_ids)
//     and semantic request identities key on this identifier.
//   - transport_id names the runtime transport/program used to reach that
//     provider (e.g., "codex-app-server", future "dolgorae"). It is distinct
//     from provider_id so source disclosure rules keep their meaning regardless
//     of which transport reaches the final model provider.
var providerIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

var (
	ErrProviderInvalid    = errors.New("invalid provider declaration")
	ErrProviderDuplicate  = errors.New("duplicate provider registration")
	ErrProviderRegistered = errors.New("provider not registered")
)

// ValidProviderID reports whether id matches the canonical provider identifier
// grammar (lowercase ASCII slug starting with a letter, up to 64 bytes).
func ValidProviderID(id string) bool {
	return providerIDPattern.MatchString(id)
}

// ProviderDeclaration is the immutable identity, audit-validation and
// credential-exclusion contract declared by a registered provider.
type ProviderDeclaration struct {
	ID                string   `json:"provider_id"`
	TransportID       string   `json:"transport_id,omitempty"`
	Version           string   `json:"version"`
	RequireBinarySHA  bool     `json:"require_binary_sha256"`
	BinarySHA         string   `json:"binary_sha256,omitempty"`
	AuthModes         []string `json:"authentication_modes"`
	ApprovalPolicies  []string `json:"approval_policies"`
	SkillRelativePath string   `json:"skill_relative_path,omitempty"`
	// CredentialPaths returns concrete host-owned configuration and credential
	// paths for this provider so managed source collection excludes them without
	// reading their contents.
	CredentialPaths func(envLookup func(string) (string, bool), userHomeDir func() (string, error), userConfigDir func() (string, error)) []string `json:"-"`
	// LegacyFallback validates pre-existing historical attempts recorded under an
	// earlier transport (e.g., codex-app-server) when a replacement transport is
	// active, without broadening the active transport's own auth modes (N7).
	LegacyFallback *ProviderDeclaration `json:"-"`
}

// EffectiveTransportID returns TransportID when set, otherwise ID.
func (d ProviderDeclaration) EffectiveTransportID() string {
	if d.TransportID != "" {
		return d.TransportID
	}
	return d.ID
}

// DisclosureProviderID returns the canonical final model provider identifier
// used for source disclosure allow-list checks, independent of transport.
func (d ProviderDeclaration) DisclosureProviderID() string {
	return d.ID
}

// AllowsAuthMode reports whether mode is declared valid for this provider.
func (d ProviderDeclaration) AllowsAuthMode(mode string) bool {
	for _, allowed := range d.AuthModes {
		if allowed == mode {
			return true
		}
	}
	return false
}

// AllowsApproval reports whether policy is declared valid for this provider.
func (d ProviderDeclaration) AllowsApproval(policy string) bool {
	for _, allowed := range d.ApprovalPolicies {
		if allowed == policy {
			return true
		}
	}
	return false
}

// ValidateTransport verifies that an attempt transport audit record conforms
// to this provider's declared identity, version, binary digest requirement,
// authentication mode, and approval policy.
func (d ProviderDeclaration) ValidateTransport(v ProviderTransport) error {
	if v.Dolgorae == nil && d.LegacyFallback != nil {
		return d.LegacyFallback.ValidateTransport(v)
	}
	if v.Provider != d.ID {
		return ErrInvalidTarget
	}
	if d.Version != "" && v.Version != d.Version {
		return ErrInvalidTarget
	}
	if d.Version == "" && v.Version == "" {
		return ErrInvalidTarget
	}
	if d.RequireBinarySHA {
		if len(v.BinarySHA) != 64 {
			return ErrInvalidTarget
		}
		if _, err := hex.DecodeString(v.BinarySHA); err != nil {
			return ErrInvalidTarget
		}
	} else if v.BinarySHA != "" {
		if len(v.BinarySHA) != 64 {
			return ErrInvalidTarget
		}
		if _, err := hex.DecodeString(v.BinarySHA); err != nil {
			return ErrInvalidTarget
		}
	}
	if d.BinarySHA != "" && v.BinarySHA != d.BinarySHA {
		return ErrInvalidTarget
	}
	if v.PreparedAt == "" {
		return ErrInvalidTarget
	}
	if !d.AllowsAuthMode(v.AuthMode) || !d.AllowsApproval(v.Approval) {
		return ErrInvalidTarget
	}
	return nil
}

// clone copies mutable slices so callers cannot mutate registered declarations.
func (d ProviderDeclaration) clone() ProviderDeclaration {
	out := d
	if d.AuthModes != nil {
		out.AuthModes = append([]string(nil), d.AuthModes...)
	}
	if d.ApprovalPolicies != nil {
		out.ApprovalPolicies = append([]string(nil), d.ApprovalPolicies...)
	}
	return out
}

// ProviderRegistry stores immutable ProviderDeclaration records in deterministic
// registration order. It is safe for concurrent use.
type ProviderRegistry struct {
	mu      sync.RWMutex
	order   []string
	entries map[string]ProviderDeclaration
}

// NewProviderRegistry constructs a registry pre-populated with valid decls.
// Invalid or duplicate declarations panic because they are static composition bugs.
func NewProviderRegistry(decls ...ProviderDeclaration) *ProviderRegistry {
	r := &ProviderRegistry{entries: map[string]ProviderDeclaration{}}
	for _, decl := range decls {
		if err := r.Register(decl); err != nil {
			panic(err)
		}
	}
	return r
}

// Register validates and adds decl to the registry.
func (r *ProviderRegistry) Register(decl ProviderDeclaration) error {
	if !ValidProviderID(decl.ID) {
		return ErrProviderInvalid
	}
	if decl.TransportID != "" && !ValidProviderID(decl.TransportID) {
		return ErrProviderInvalid
	}
	if len(decl.AuthModes) == 0 || len(decl.ApprovalPolicies) == 0 {
		return ErrProviderInvalid
	}
	for _, m := range decl.AuthModes {
		if m == "" {
			return ErrProviderInvalid
		}
	}
	for _, p := range decl.ApprovalPolicies {
		if p == "" {
			return ErrProviderInvalid
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.entries == nil {
		r.entries = map[string]ProviderDeclaration{}
	}
	if _, exists := r.entries[decl.ID]; exists {
		return ErrProviderDuplicate
	}
	r.entries[decl.ID] = decl.clone()
	r.order = append(r.order, decl.ID)
	return nil
}

// Lookup returns the declaration registered for id.
func (r *ProviderRegistry) Lookup(id string) (ProviderDeclaration, bool) {
	if r == nil || id == "" {
		return ProviderDeclaration{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	decl, ok := r.entries[id]
	if !ok {
		return ProviderDeclaration{}, false
	}
	return decl.clone(), true
}

// Has reports whether id is registered.
func (r *ProviderRegistry) Has(id string) bool {
	_, ok := r.Lookup(id)
	return ok
}

// ResolveDisclosure maps a provider ID or transport ID to its canonical final
// model provider ID for source disclosure checks. Unknown identifiers return
// ("", false) so callers never confuse an unregistered transport with an allowed
// provider.
func (r *ProviderRegistry) ResolveDisclosure(id string) (string, bool) {
	if r == nil || id == "" {
		return "", false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if decl, ok := r.entries[id]; ok {
		return decl.DisclosureProviderID(), true
	}
	var matched string
	for _, key := range r.order {
		decl := r.entries[key]
		if decl.EffectiveTransportID() == id {
			if matched != "" && matched != decl.ID {
				return "", false
			}
			matched = decl.DisclosureProviderID()
		}
	}
	if matched != "" {
		return matched, true
	}
	return "", false
}

// Declarations returns defensive copies of all registered declarations in order.
func (r *ProviderRegistry) Declarations() []ProviderDeclaration {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ProviderDeclaration, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.entries[id].clone())
	}
	return out
}

// DefaultID returns the sole/first registered provider ID, or "" if empty.
func (r *ProviderRegistry) DefaultID() string {
	if r == nil {
		return ""
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.order) == 0 {
		return ""
	}
	return r.order[0]
}

// CredentialPaths gathers deduplicated host-owned configuration and credential
// paths declared by every registered provider.
func (r *ProviderRegistry) CredentialPaths(envLookup func(string) (string, bool), userHomeDir func() (string, error), userConfigDir func() (string, error)) []string {
	if r == nil {
		return nil
	}
	decls := r.Declarations()
	var out []string
	seen := map[string]bool{}
	for _, decl := range decls {
		if decl.CredentialPaths == nil {
			continue
		}
		for _, p := range decl.CredentialPaths(envLookup, userHomeDir, userConfigDir) {
			if p == "" || seen[p] {
				continue
			}
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// ValidateTransport looks up v.Provider and validates v against its declaration.
func (r *ProviderRegistry) ValidateTransport(v ProviderTransport) error {
	decl, ok := r.Lookup(v.Provider)
	if !ok {
		return ErrInvalidTarget
	}
	return decl.ValidateTransport(v)
}

type semanticInput struct {
	Source   json.RawMessage `json:"source"`
	Location json.RawMessage `json:"location"`
	Hash     string          `json:"hash"`
}

func semanticIdentity(r CapturedRead) (semanticInput, error) {
	var source map[string]json.RawMessage
	if json.Unmarshal(r.SourceJSON, &source) != nil {
		return semanticInput{}, ErrInvalidTarget
	}
	delete(source, "snapshot_id")
	raw, e := json.Marshal(source)
	if e != nil {
		return semanticInput{}, e
	}
	return semanticInput{Source: raw, Location: r.LocationJSON, Hash: r.BytesSHA}, nil
}

func semanticKey(item semanticInput) string { raw, _ := json.Marshal(item); return string(raw) }

func normalizeMaintenancePrompt(prompt string) string {
	var payload map[string]any
	if err := json.Unmarshal([]byte(prompt), &payload); err != nil {
		return prompt
	}
	delete(payload, "scan_job_id")
	delete(payload, "item_id")
	delete(payload, "batch_id")
	delete(payload, "target_set_id")
	delete(payload, "capture_id")
	delete(payload, "operation_id")
	if reqScope, ok := payload["requested_scope"].(map[string]any); ok {
		delete(reqScope, "target_set_id")
		delete(reqScope, "capture_id")
		if srcs, ok := reqScope["sources"].([]any); ok {
			for _, elem := range srcs {
				if sm, ok := elem.(map[string]any); ok {
					delete(sm, "target_set_id")
					delete(sm, "capture_id")
				}
			}
		}
	}
	if cands, ok := payload["candidates"].([]any); ok {
		for _, elem := range cands {
			if cm, ok := elem.(map[string]any); ok {
				delete(cm, "target_set_id")
				delete(cm, "capture_id")
				delete(cm, "read_id")
				delete(cm, "scan_job_id")
				delete(cm, "item_id")
			}
		}
		sort.SliceStable(cands, func(i, j int) bool {
			mi, _ := cands[i].(map[string]any)
			mj, _ := cands[j].(map[string]any)
			vi, _ := mi["version_id"].(string)
			vj, _ := mj["version_id"].(string)
			if vi != vj {
				return vi < vj
			}
			pi, _ := mi["page_path"].(string)
			pj, _ := mj["page_path"].(string)
			if pi != pj {
				return pi < pj
			}
			ri, _ := mi["region_id"].(string)
			rj, _ := mj["region_id"].(string)
			return ri < rj
		})
	}
	out, err := json.Marshal(payload)
	if err != nil {
		return prompt
	}
	return string(out)
}

// ProviderSemanticRequestSHA computes the canonical semantic request SHA-256
// bound to providerID. Passing "codex" produces byte-identical digests to the
// original Codex SemanticRequestSHA calculation.
func ProviderSemanticRequestSHA(providerID, principal string, target json.RawMessage, invocation ProviderInvocation, reads []CapturedRead) (string, error) {
	if !ValidProviderID(providerID) {
		return "", ErrInvalidTarget
	}
	modes := 0
	if invocation.Generation != nil {
		modes++
	}
	if invocation.Question != nil {
		modes++
	}
	if invocation.Maintenance != nil {
		modes++
	}
	if modes > 1 {
		return "", ErrInvalidTarget
	}
	if invocation.Generation != nil {
		if invocation.PromptRef != nil && invocation.Prompt != "" {
			return "", ErrInvalidTarget
		}
		if invocation.PromptRef == nil {
			hash := sha256.Sum256([]byte(invocation.Prompt))
			invocation.PromptRef = &ProviderText{Hash: hex.EncodeToString(hash[:]), Size: int64(len(invocation.Prompt))}
		}
		if len(invocation.PromptRef.Hash) != 64 || invocation.PromptRef.Size < 0 {
			return "", ErrInvalidTarget
		}
		invocation.Prompt = ""
		managed := *invocation.Generation
		managed.SkillPath = ""
		invocation.Generation = &managed
		invocation.CWD = "" // allocated per actual attempt, never semantic request identity
		var fields map[string]json.RawMessage
		if json.Unmarshal(target, &fields) != nil {
			return "", ErrInvalidTarget
		}
		delete(fields, "operation_id")
		target, _ = json.Marshal(fields)
	}
	if invocation.Question != nil {
		if invocation.PromptRef == nil || invocation.Prompt != "" || len(invocation.PromptRef.Hash) != 64 || invocation.PromptRef.Size < 0 {
			return "", ErrInvalidTarget
		}
		question := *invocation.Question
		question.QuestionID = ""
		if question.Context != nil {
			ctxCopy := *question.Context
			ctxCopy.ID = ""
			ctxCopy.RenderInstanceID = nil
			question.Context = &ctxCopy
		}
		invocation.Question = &question
		invocation.CWD = ""
		var fields map[string]json.RawMessage
		if json.Unmarshal(target, &fields) != nil {
			return "", ErrInvalidTarget
		}
		delete(fields, "operation_id")
		target, _ = json.Marshal(fields)
	}
	if invocation.Maintenance != nil {
		if invocation.PromptRef != nil || strings.TrimSpace(invocation.Prompt) == "" || len(invocation.Maintenance.Explanations) == 0 {
			return "", ErrInvalidTarget
		}
		maint := *invocation.Maintenance
		maint.ScanJobID = ""
		maint.ItemID = ""
		maint.BatchID = ""
		maint.BatchItemIDs = nil
		maint.CoverageSetID = ""
		exps := make([]MaintenanceExplanation, len(maint.Explanations))
		copy(exps, maint.Explanations)
		for i := range exps {
			exps[i].TargetSetID = ""
			exps[i].ItemID = ""
		}
		ptrStr := func(p *string) string {
			if p == nil {
				return ""
			}
			return *p
		}
		sort.SliceStable(exps, func(i, j int) bool {
			if exps[i].Role != exps[j].Role {
				return exps[i].Role < exps[j].Role
			}
			if exps[i].UnitID != exps[j].UnitID {
				return exps[i].UnitID < exps[j].UnitID
			}
			if exps[i].VersionID != exps[j].VersionID {
				return exps[i].VersionID < exps[j].VersionID
			}
			if ptrStr(exps[i].PagePath) != ptrStr(exps[j].PagePath) {
				return ptrStr(exps[i].PagePath) < ptrStr(exps[j].PagePath)
			}
			if ptrStr(exps[i].RegionID) != ptrStr(exps[j].RegionID) {
				return ptrStr(exps[i].RegionID) < ptrStr(exps[j].RegionID)
			}
			return exps[i].ObjectHash < exps[j].ObjectHash
		})
		maint.Explanations = exps
		maint.ReadBindings = nil
		invocation.Maintenance = &maint
		invocation.Prompt = normalizeMaintenancePrompt(invocation.Prompt)
		invocation.CWD = ""
		var fields map[string]json.RawMessage
		if json.Unmarshal(target, &fields) != nil {
			return "", ErrInvalidTarget
		}
		delete(fields, "operation_id")
		delete(fields, "scan_job_id")
		delete(fields, "item_id")
		delete(fields, "batch_id")
		delete(fields, "target_set_id")
		delete(fields, "capture_id")
		target, _ = json.Marshal(fields)
	}
	if invocation.Session != nil {
		sess := *invocation.Session
		if !ValidSessionKind(sess.SessionKind) {
			return "", ErrInvalidTarget
		}
		if sess.PersonaID != "" && !ValidPersonaID(sess.PersonaID) {
			return "", ErrInvalidTarget
		}
		if len(sess.InstructionDigest) != 64 {
			return "", ErrInvalidTarget
		}
		if _, err := hex.DecodeString(sess.InstructionDigest); err != nil {
			return "", ErrInvalidTarget
		}
		sortedIDs, expectedDigest := ComputeNoteIDsDigest(sess.NoteIDs)
		if sess.NoteIDsDigest != "" && sess.NoteIDsDigest != expectedDigest {
			return "", ErrInvalidTarget
		}
		if len(sortedIDs) == 0 {
			sess.NoteIDs = nil
		} else {
			sess.NoteIDs = sortedIDs
		}
		sess.NoteIDsDigest = expectedDigest
		invocation.Session = &sess
	}
	stable := []semanticInput{}
	for _, r := range reads {
		item, e := semanticIdentity(r)
		if e != nil {
			return "", e
		}
		stable = append(stable, item)
	}
	sort.Slice(stable, func(i, j int) bool { return semanticKey(stable[i]) < semanticKey(stable[j]) })
	raw, e := json.Marshal(struct {
		Principal  string
		Target     json.RawMessage
		Provider   string
		Invocation ProviderInvocation
		Inputs     []semanticInput
	}{principal, target, providerID, invocation, stable})
	if e != nil {
		return "", e
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
