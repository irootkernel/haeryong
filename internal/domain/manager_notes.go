package domain

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Scoped manager note scope vocabulary and default delivery limits.
const (
	NoteScopeProject  = "project"
	NoteScopeProjects = "projects"
	NoteScopeLibrary  = "library"
	NoteScopeTopic    = "topic"

	ManagerDefaultNoteMaxCount = 20
	ManagerDefaultNoteMaxBytes = 32768
)

// ManagerNote is a reference-only handoff record left by one session for later sessions.
// Note bodies are excluded from search, Reader, citations, logs, events, and list summaries.
type ManagerNote struct {
	ID              string   `json:"note_id"`
	ScopeKind       string   `json:"scope_kind"`
	ScopeTargets    []string `json:"scope_targets"`
	Kind            string   `json:"kind"`
	Body            string   `json:"body"`
	OriginAttemptID string   `json:"origin_attempt_id"`
	CreatedAt       string   `json:"created_at"`
	ExpiresAt       *string  `json:"expires_at"`
	DeletedAt       *string  `json:"deleted_at,omitempty"`
}

// String redacts the note body so formatting a note in logs or errors never leaks it.
func (n ManagerNote) String() string {
	return fmt.Sprintf("ManagerNote{id=%s scope_kind=%s kind=%s body_bytes=%d}", n.ID, n.ScopeKind, n.Kind, len(n.Body))
}

// ManagerNoteSummary is the owner list projection without note body bytes.
type ManagerNoteSummary struct {
	ID              string   `json:"note_id"`
	ScopeKind       string   `json:"scope_kind"`
	ScopeTargets    []string `json:"scope_targets"`
	Kind            string   `json:"kind"`
	BodyBytes       int      `json:"body_bytes"`
	OriginAttemptID string   `json:"origin_attempt_id"`
	CreatedAt       string   `json:"created_at"`
	ExpiresAt       *string  `json:"expires_at"`
	Expired         bool     `json:"expired"`
}

// Summary projects n into a body-free summary evaluated against now.
func (n ManagerNote) Summary(now time.Time) ManagerNoteSummary {
	targets := make([]string, len(n.ScopeTargets))
	copy(targets, n.ScopeTargets)
	return ManagerNoteSummary{
		ID:              n.ID,
		ScopeKind:       n.ScopeKind,
		ScopeTargets:    targets,
		Kind:            n.Kind,
		BodyBytes:       len(n.Body),
		OriginAttemptID: n.OriginAttemptID,
		CreatedAt:       n.CreatedAt,
		ExpiresAt:       n.ExpiresAt,
		Expired:         NoteExpired(n, now),
	}
}

// ManagerNoteSummaryPage is a paginated owner list of body-free note summaries.
type ManagerNoteSummaryPage struct {
	Items      []ManagerNoteSummary `json:"items"`
	NextCursor *string              `json:"next_cursor"`
}

// ManagerNoteFilter filters owner note list queries.
type ManagerNoteFilter struct {
	ScopeKind      string
	ProjectID      string
	Topic          string
	IncludeExpired bool
	Now            string
}

// ManagerNoteScope describes the scope of a session selecting notes for delivery.
type ManagerNoteScope struct {
	ProjectIDs []string
	Topics     []string
}

// ManagerNoteSelectLimits caps note delivery count and total UTF-8 body bytes.
type ManagerNoteSelectLimits struct {
	MaxCount int
	MaxBytes int
}

// ManagerNoteDelivery contains the bounded set of notes selected for a session
// plus its canonical identity digest bound into ProviderSemanticRequestSHA.
type ManagerNoteDelivery struct {
	Notes         []ManagerNote `json:"notes"`
	NoteIDs       []string      `json:"note_ids"`
	NoteIDsDigest string        `json:"note_ids_digest"`
	TotalBytes    int           `json:"total_bytes"`
	OmittedCount  int           `json:"omitted_count"`
}

// NormalizeTopicSlug normalizes a note or session topic scope label.
func NormalizeTopicSlug(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// ValidNoteScopeKind reports whether kind is in the closed note scope vocabulary.
func ValidNoteScopeKind(kind string) bool {
	switch kind {
	case NoteScopeProject, NoteScopeProjects, NoteScopeLibrary, NoteScopeTopic:
		return true
	default:
		return false
	}
}

// NormalizeAndValidateNote validates n and canonicalizes scope targets (sorted
// unique UUIDs for projects, normalized slug for topic, empty slice for library).
func NormalizeAndValidateNote(n ManagerNote) (ManagerNote, error) {
	if n.ID == "" {
		return ManagerNote{}, fmt.Errorf("%w: note_id is required", ErrInvalidTarget)
	}
	if !ValidNoteScopeKind(n.ScopeKind) {
		return ManagerNote{}, fmt.Errorf("%w: invalid note scope_kind %q", ErrInvalidTarget, n.ScopeKind)
	}
	if strings.TrimSpace(n.Kind) == "" {
		return ManagerNote{}, fmt.Errorf("%w: note kind is required", ErrInvalidTarget)
	}
	if !ValidManagerAttemptID(n.OriginAttemptID) {
		return ManagerNote{}, fmt.Errorf("%w: invalid origin_attempt_id", ErrInvalidTarget)
	}
	if _, err := time.Parse(time.RFC3339Nano, n.CreatedAt); err != nil {
		return ManagerNote{}, fmt.Errorf("%w: created_at must be RFC3339", ErrInvalidTarget)
	}
	if n.ExpiresAt != nil {
		if _, err := time.Parse(time.RFC3339Nano, *n.ExpiresAt); err != nil {
			return ManagerNote{}, fmt.Errorf("%w: expires_at must be RFC3339", ErrInvalidTarget)
		}
	}
	n.Kind = strings.TrimSpace(n.Kind)

	switch n.ScopeKind {
	case NoteScopeLibrary:
		if len(n.ScopeTargets) != 0 {
			return ManagerNote{}, fmt.Errorf("%w: library note must have no scope_targets", ErrInvalidTarget)
		}
		n.ScopeTargets = []string{}
	case NoteScopeProject:
		if len(n.ScopeTargets) != 1 || strings.TrimSpace(n.ScopeTargets[0]) == "" {
			return ManagerNote{}, fmt.Errorf("%w: project note requires exactly one project_id", ErrInvalidTarget)
		}
		n.ScopeTargets = []string{strings.TrimSpace(n.ScopeTargets[0])}
	case NoteScopeProjects:
		if len(n.ScopeTargets) < 2 {
			return ManagerNote{}, fmt.Errorf("%w: projects note requires at least two project_ids", ErrInvalidTarget)
		}
		seen := map[string]bool{}
		targets := make([]string, 0, len(n.ScopeTargets))
		for _, raw := range n.ScopeTargets {
			id := strings.TrimSpace(raw)
			if id == "" {
				return ManagerNote{}, fmt.Errorf("%w: empty project_id in scope_targets", ErrInvalidTarget)
			}
			if seen[id] {
				return ManagerNote{}, fmt.Errorf("%w: duplicate project_id in scope_targets", ErrInvalidTarget)
			}
			seen[id] = true
			targets = append(targets, id)
		}
		sort.Strings(targets)
		n.ScopeTargets = targets
	case NoteScopeTopic:
		if len(n.ScopeTargets) != 1 {
			return ManagerNote{}, fmt.Errorf("%w: topic note requires exactly one topic slug", ErrInvalidTarget)
		}
		slug := NormalizeTopicSlug(n.ScopeTargets[0])
		if slug == "" || strings.ContainsAny(slug, " \t\r\n") {
			return ManagerNote{}, fmt.Errorf("%w: invalid topic slug", ErrInvalidTarget)
		}
		n.ScopeTargets = []string{slug}
	}
	return n, nil
}

// NoteExpired reports whether n has an expiry instant at or before now.
func NoteExpired(n ManagerNote, now time.Time) bool {
	if n.ExpiresAt == nil || *n.ExpiresAt == "" {
		return false
	}
	exp, err := time.Parse(time.RFC3339Nano, *n.ExpiresAt)
	if err != nil {
		// Fail closed on malformed expiry timestamp.
		return true
	}
	return !exp.After(now)
}

// NoteMatchesScope reports whether a note's scope matches a session's target scope:
//   - library: matches every session
//   - project: matches iff its project_id is in scope.ProjectIDs
//   - projects: matches iff at least one of its project_ids is in scope.ProjectIDs
//   - topic: matches iff its normalized slug is in scope.Topics
func NoteMatchesScope(n ManagerNote, scope ManagerNoteScope) bool {
	switch n.ScopeKind {
	case NoteScopeLibrary:
		return true
	case NoteScopeProject, NoteScopeProjects:
		if len(scope.ProjectIDs) == 0 {
			return false
		}
		allowed := make(map[string]struct{}, len(scope.ProjectIDs))
		for _, id := range scope.ProjectIDs {
			allowed[strings.TrimSpace(id)] = struct{}{}
		}
		for _, target := range n.ScopeTargets {
			if _, ok := allowed[target]; ok {
				return true
			}
		}
		return false
	case NoteScopeTopic:
		if len(n.ScopeTargets) != 1 || len(scope.Topics) == 0 {
			return false
		}
		want := NormalizeTopicSlug(n.ScopeTargets[0])
		for _, topic := range scope.Topics {
			if NormalizeTopicSlug(topic) == want {
				return true
			}
		}
		return false
	default:
		return false
	}
}

// SelectNotesForSession filters non-deleted, non-expired, scope-matching notes,
// orders them deterministically (created_at DESC, note_id ASC), applies count
// and UTF-8 body-byte budgets, and returns the selected set plus canonical digest.
func SelectNotesForSession(candidates []ManagerNote, scope ManagerNoteScope, now time.Time, limits ManagerNoteSelectLimits) ManagerNoteDelivery {
	maxCount := limits.MaxCount
	if maxCount <= 0 {
		maxCount = ManagerDefaultNoteMaxCount
	}
	maxBytes := limits.MaxBytes
	if maxBytes <= 0 {
		maxBytes = ManagerDefaultNoteMaxBytes
	}

	matching := make([]ManagerNote, 0, len(candidates))
	for _, n := range candidates {
		if n.DeletedAt != nil && *n.DeletedAt != "" {
			continue
		}
		if NoteExpired(n, now) {
			continue
		}
		if !NoteMatchesScope(n, scope) {
			continue
		}
		matching = append(matching, n)
	}
	sort.Slice(matching, func(i, j int) bool {
		ti, errI := time.Parse(time.RFC3339Nano, matching[i].CreatedAt)
		tj, errJ := time.Parse(time.RFC3339Nano, matching[j].CreatedAt)
		if errI == nil && errJ == nil && !ti.Equal(tj) {
			return ti.After(tj)
		}
		if matching[i].CreatedAt != matching[j].CreatedAt {
			return matching[i].CreatedAt > matching[j].CreatedAt
		}
		return matching[i].ID < matching[j].ID
	})

	selected := make([]ManagerNote, 0, min(len(matching), maxCount))
	ids := make([]string, 0, min(len(matching), maxCount))
	totalBytes := 0
	omitted := 0
	for _, n := range matching {
		size := len(n.Body)
		if len(selected) >= maxCount || totalBytes+size > maxBytes {
			omitted++
			continue
		}
		selected = append(selected, n)
		ids = append(ids, n.ID)
		totalBytes += size
	}
	sortedIDs, digest := ComputeNoteIDsDigest(ids)
	return ManagerNoteDelivery{
		Notes:         selected,
		NoteIDs:       sortedIDs,
		NoteIDsDigest: digest,
		TotalBytes:    totalBytes,
		OmittedCount:  omitted,
	}
}
