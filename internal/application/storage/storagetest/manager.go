package storagetest

import (
	"maps"

	"haeryong.local/haeryong/internal/domain"
)

// ManagerMemory holds in-memory manager credentials and tool call audit records.
type ManagerMemory struct {
	CredsByAttempt map[string]domain.ManagerCredential
	CredsByHash    map[string]string
	Calls          []domain.ManagerToolCall
	NextSeq        int64
}

func newManagerMemory() ManagerMemory {
	return ManagerMemory{
		CredsByAttempt: map[string]domain.ManagerCredential{},
		CredsByHash:    map[string]string{},
		NextSeq:        1,
	}
}

func (m *ManagerMemory) clone() ManagerMemory {
	out := ManagerMemory{
		CredsByAttempt: make(map[string]domain.ManagerCredential, len(m.CredsByAttempt)),
		CredsByHash:    maps.Clone(m.CredsByHash),
		Calls:          append([]domain.ManagerToolCall(nil), m.Calls...),
		NextSeq:        m.NextSeq,
	}
	for k, v := range m.CredsByAttempt {
		if v.ScanJobID != nil {
			s := *v.ScanJobID
			v.ScanJobID = &s
		}
		out.CredsByAttempt[k] = v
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
