package storagetest

import (
	"maps"
	"sort"
	"time"

	"haeryong.local/haeryong/internal/domain"
)

// ManagerMemory holds in-memory manager credentials, tool call audit records, and scoped notes.
type ManagerMemory struct {
	CredsByAttempt map[string]domain.ManagerCredential
	CredsByHash    map[string]string
	Calls          []domain.ManagerToolCall
	Notes          map[string]domain.ManagerNote
	NextSeq        int64
}

func newManagerMemory() ManagerMemory {
	return ManagerMemory{
		CredsByAttempt: map[string]domain.ManagerCredential{},
		CredsByHash:    map[string]string{},
		Notes:          map[string]domain.ManagerNote{},
		NextSeq:        1,
	}
}

func cloneNote(n domain.ManagerNote) domain.ManagerNote {
	out := n
	if n.ScopeTargets != nil {
		out.ScopeTargets = append([]string(nil), n.ScopeTargets...)
	}
	if n.ExpiresAt != nil {
		s := *n.ExpiresAt
		out.ExpiresAt = &s
	}
	if n.DeletedAt != nil {
		s := *n.DeletedAt
		out.DeletedAt = &s
	}
	return out
}

func (m *ManagerMemory) clone() ManagerMemory {
	out := ManagerMemory{
		CredsByAttempt: make(map[string]domain.ManagerCredential, len(m.CredsByAttempt)),
		CredsByHash:    maps.Clone(m.CredsByHash),
		Calls:          append([]domain.ManagerToolCall(nil), m.Calls...),
		Notes:          make(map[string]domain.ManagerNote, len(m.Notes)),
		NextSeq:        m.NextSeq,
	}
	for k, v := range m.CredsByAttempt {
		if v.ScanJobID != nil {
			s := *v.ScanJobID
			v.ScanJobID = &s
		}
		out.CredsByAttempt[k] = v
	}
	for k, n := range m.Notes {
		out.Notes[k] = cloneNote(n)
	}
	return out
}

func (t *memoryTx) CreateManagerCredential(c domain.ManagerCredential) error {
	if _, exists := t.s.Manager.CredsByAttempt[c.AttemptID]; exists {
		return domain.ErrConflict
	}
	if _, exists := t.s.Manager.CredsByHash[c.TokenHash]; exists {
		return domain.ErrConflict
	}
	t.s.Manager.CredsByAttempt[c.AttemptID] = c
	t.s.Manager.CredsByHash[c.TokenHash] = c.AttemptID
	return nil
}

func (t *memoryTx) ManagerCredentialByAttempt(attemptID string) (domain.ManagerCredential, error) {
	c, ok := t.s.Manager.CredsByAttempt[attemptID]
	if !ok {
		return domain.ManagerCredential{}, domain.ErrNotFound
	}
	return c, nil
}

func (t *memoryTx) ManagerCredentialByHash(tokenHash string) (domain.ManagerCredential, error) {
	attemptID, ok := t.s.Manager.CredsByHash[tokenHash]
	if !ok {
		return domain.ManagerCredential{}, domain.ErrNotFound
	}
	c, ok := t.s.Manager.CredsByAttempt[attemptID]
	if !ok {
		return domain.ManagerCredential{}, domain.ErrNotFound
	}
	return c, nil
}

func (t *memoryTx) BindManagerCredentialScanJob(credentialID, scanJobID string) error {
	for attemptID, c := range t.s.Manager.CredsByAttempt {
		if c.ID == credentialID {
			if c.ScanJobID != nil && *c.ScanJobID != scanJobID {
				return domain.ErrConflict
			}
			s := scanJobID
			c.ScanJobID = &s
			t.s.Manager.CredsByAttempt[attemptID] = c
			return nil
		}
	}
	return domain.ErrConflict
}

func (t *memoryTx) RevokeManagerCredential(attemptID string) error {
	c, ok := t.s.Manager.CredsByAttempt[attemptID]
	if !ok {
		return domain.ErrNotFound
	}
	c.Revoked = true
	t.s.Manager.CredsByAttempt[attemptID] = c
	return nil
}

func (t *memoryTx) AppendManagerToolCall(call domain.ManagerToolCall) error {
	call.Sequence = t.s.Manager.NextSeq
	t.s.Manager.NextSeq++
	t.s.Manager.Calls = append(t.s.Manager.Calls, call)
	return nil
}

func (t *memoryTx) ListManagerToolCalls(attemptID string, afterSeq int64, limit int) ([]domain.ManagerToolCall, error) {
	if limit < 1 {
		limit = domain.ManagerDefaultLimit
	}
	if limit > domain.ManagerMaxLimit+1 {
		limit = domain.ManagerMaxLimit + 1
	}
	out := []domain.ManagerToolCall{}
	for _, c := range t.s.Manager.Calls {
		if c.AttemptID == attemptID && c.Sequence > afterSeq {
			out = append(out, c)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (t *memoryTx) CreateManagerNote(n domain.ManagerNote) error {
	canon, err := domain.NormalizeAndValidateNote(n)
	if err != nil {
		return err
	}
	if _, exists := t.s.Manager.Notes[canon.ID]; exists {
		return domain.ErrConflict
	}
	t.s.Manager.Notes[canon.ID] = cloneNote(canon)
	return nil
}

func (t *memoryTx) ManagerNote(noteID string) (domain.ManagerNote, error) {
	n, ok := t.s.Manager.Notes[noteID]
	if !ok || (n.DeletedAt != nil && *n.DeletedAt != "") {
		return domain.ManagerNote{}, domain.ErrNotFound
	}
	return cloneNote(n), nil
}

func (t *memoryTx) ListManagerNotes(filter domain.ManagerNoteFilter, afterCreatedAt, afterID string, limit int) ([]domain.ManagerNote, error) {
	if limit < 1 {
		limit = domain.ManagerDefaultLimit
	}
	if limit > domain.ManagerMaxLimit+1 {
		limit = domain.ManagerMaxLimit + 1
	}
	var nowTime time.Time
	hasNow := false
	if !filter.IncludeExpired && filter.Now != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, filter.Now); err == nil {
			nowTime = parsed
			hasNow = true
		}
	}
	wantTopic := ""
	if filter.Topic != "" {
		wantTopic = domain.NormalizeTopicSlug(filter.Topic)
	}
	all := make([]domain.ManagerNote, 0, len(t.s.Manager.Notes))
	for _, n := range t.s.Manager.Notes {
		if n.DeletedAt != nil && *n.DeletedAt != "" {
			continue
		}
		if filter.ScopeKind != "" && n.ScopeKind != filter.ScopeKind {
			continue
		}
		if filter.ProjectID != "" {
			if n.ScopeKind != domain.NoteScopeProject && n.ScopeKind != domain.NoteScopeProjects {
				continue
			}
			matched := false
			for _, pid := range n.ScopeTargets {
				if pid == filter.ProjectID {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		if wantTopic != "" {
			if n.ScopeKind != domain.NoteScopeTopic || len(n.ScopeTargets) != 1 || domain.NormalizeTopicSlug(n.ScopeTargets[0]) != wantTopic {
				continue
			}
		}
		if !filter.IncludeExpired && hasNow && domain.NoteExpired(n, nowTime) {
			continue
		}
		all = append(all, cloneNote(n))
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].CreatedAt != all[j].CreatedAt {
			return all[i].CreatedAt > all[j].CreatedAt
		}
		return all[i].ID < all[j].ID
	})
	out := make([]domain.ManagerNote, 0, min(len(all), limit))
	for _, n := range all {
		if afterCreatedAt != "" {
			if n.CreatedAt > afterCreatedAt || (n.CreatedAt == afterCreatedAt && n.ID <= afterID) {
				continue
			}
		}
		out = append(out, n)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (t *memoryTx) DeleteManagerNote(noteID, deletedAt string) error {
	n, ok := t.s.Manager.Notes[noteID]
	if !ok || (n.DeletedAt != nil && *n.DeletedAt != "") {
		return domain.ErrNotFound
	}
	d := deletedAt
	n.DeletedAt = &d
	n.Body = ""
	t.s.Manager.Notes[noteID] = n
	return nil
}
