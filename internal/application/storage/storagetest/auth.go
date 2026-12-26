package storagetest

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"sort"
	"strings"
	"time"

	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

// AuthMemory holds in-memory library identity, owner sessions, device pairings,
// scoped workflow credentials/principals, and cockpit audit rows.
type AuthMemory struct {
	Library            domain.Library
	OwnerID            string
	Sessions           map[string]domain.Session
	SessionByHash      map[string]string
	Pairings           map[string]domain.Pairing
	WorkflowPrincipals map[string]domain.WorkflowPrincipal
	ScopedCredentials  map[string]domain.ScopedCredential
	CredentialByHash   map[string]string
	WorkflowSelections map[string]domain.WorkflowSelection
	CockpitAudits      []domain.CockpitRequestAudit
}

func newAuthMemory() AuthMemory {
	libID := NewUUID()
	profileID := NewUUID()
	ownerID := NewUUID()
	unfiledID := NewUUID()
	return AuthMemory{
		Library: domain.Library{
			ID:                libID,
			ProfileID:         profileID,
			SchemaRevision:    35,
			RuntimeGeneration: NewUUID(),
			AuthEpoch:         NewUUID(),
			StreamEpoch:       NewUUID(),
			UnfiledProjectID:  unfiledID,
		},
		OwnerID:            ownerID,
		Sessions:           map[string]domain.Session{},
		SessionByHash:      map[string]string{},
		Pairings:           map[string]domain.Pairing{},
		WorkflowPrincipals: map[string]domain.WorkflowPrincipal{},
		ScopedCredentials:  map[string]domain.ScopedCredential{},
		CredentialByHash:   map[string]string{},
		WorkflowSelections: map[string]domain.WorkflowSelection{},
	}
}

func (a *AuthMemory) clone() AuthMemory {
	out := *a
	out.Sessions = maps.Clone(a.Sessions)
	out.SessionByHash = maps.Clone(a.SessionByHash)
	out.Pairings = maps.Clone(a.Pairings)
	out.WorkflowPrincipals = maps.Clone(a.WorkflowPrincipals)
	out.ScopedCredentials = make(map[string]domain.ScopedCredential, len(a.ScopedCredentials))
	for k, v := range a.ScopedCredentials {
		v.Permissions = maps.Clone(v.Permissions)
		out.ScopedCredentials[k] = v
	}
	out.CredentialByHash = maps.Clone(a.CredentialByHash)
	out.WorkflowSelections = maps.Clone(a.WorkflowSelections)
	out.CockpitAudits = append([]domain.CockpitRequestAudit(nil), a.CockpitAudits...)
	return out
}

func (t *memoryTx) Library() (domain.Library, error) {
	return t.s.Auth.Library, nil
}

func (t *memoryTx) AuthState() (domain.AuthState, error) {
	s := domain.AuthState{
		LibraryID: t.s.Auth.Library.ID,
		AuthEpoch: t.s.Auth.Library.AuthEpoch,
		OwnerID:   t.s.Auth.OwnerID,
	}
	var v struct {
		Security domain.AuthSettings `json:"security"`
	}
	if err := json.Unmarshal(t.s.Config.Current.Value, &v); err != nil {
		return s, err
	}
	s.Settings = v.Security
	for _, p := range []*int64{s.Settings.SessionIdleSeconds, s.Settings.SessionAbsoluteSeconds} {
		if p != nil && *p < 1 {
			return s, fmt.Errorf("invalid session expiry policy")
		}
	}
	return s, nil
}

func (t *memoryTx) SessionByHash(hash string) (domain.Session, error) {
	id, ok := t.s.Auth.SessionByHash[hash]
	if !ok {
		return domain.Session{}, domain.ErrNotFound
	}
	s, ok := t.s.Auth.Sessions[id]
	if !ok {
		return domain.Session{}, domain.ErrNotFound
	}
	return s, nil
}

func (t *memoryTx) SessionByID(id string) (domain.Session, error) {
	s, ok := t.s.Auth.Sessions[id]
	if !ok {
		return domain.Session{}, domain.ErrNotFound
	}
	return s, nil
}

func (t *memoryTx) Sessions() ([]domain.Session, error) {
	out := make([]domain.Session, 0, len(t.s.Auth.Sessions))
	for _, s := range t.s.Auth.Sessions {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func (t *memoryTx) PutSession(s domain.Session) error {
	s.CreatedAt = time.UnixMilli(s.CreatedAt.UnixMilli()).UTC()
	s.LastSeenAt = time.UnixMilli(s.LastSeenAt.UnixMilli()).UTC()
	if existing, ok := t.s.Auth.Sessions[s.ID]; ok {
		if s.LastSeenAt.After(existing.LastSeenAt) || (s.Revoked && !existing.Revoked) {
			existing.Revision++
		}
		if s.LastSeenAt.After(existing.LastSeenAt) {
			existing.LastSeenAt = s.LastSeenAt
		}
		if s.Revoked {
			existing.Revoked = true
			if existing.RevocationReason == "" && s.RevocationReason != "" {
				existing.RevocationReason = s.RevocationReason
			}
			if existing.RevokedAt == nil && s.RevokedAt != nil {
				existing.RevokedAt = s.RevokedAt
			}
		}
		t.s.Auth.Sessions[s.ID] = existing
		return nil
	}
	if s.SessionKind == "" {
		s.SessionKind = "cli_local"
	}
	if s.Revision == 0 {
		s.Revision = 1
	}
	t.s.Auth.Sessions[s.ID] = s
	if s.TokenHash != "" {
		t.s.Auth.SessionByHash[s.TokenHash] = s.ID
	}
	return nil
}

func pairingWithETag(p domain.Pairing) domain.Pairing {
	p.CreatedAt = time.UnixMilli(p.CreatedAt.UnixMilli()).UTC()
	p.ExpiresAt = time.UnixMilli(p.ExpiresAt.UnixMilli()).UTC()
	p.PollAfter = time.UnixMilli(p.PollAfter.UnixMilli()).UTC()
	p.ETag = fmt.Sprintf(`"pairing-%s-r%d"`, p.ID, p.Revision)
	return p
}

func (t *memoryTx) Pairing(id string) (domain.Pairing, error) {
	p, ok := t.s.Auth.Pairings[id]
	if !ok {
		return domain.Pairing{}, domain.ErrNotFound
	}
	return pairingWithETag(p), nil
}

func (t *memoryTx) Pairings(pending bool) ([]domain.Pairing, error) {
	out := []domain.Pairing{}
	for _, p := range t.s.Auth.Pairings {
		if pending && ((p.State != "pending" && p.State != "approved") || p.Consumed) {
			continue
		}
		out = append(out, pairingWithETag(p))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func (t *memoryTx) PairingStats(epoch string, now int64, clientHash string) (int, int, error) {
	pending, created := 0, 0
	for _, p := range t.s.Auth.Pairings {
		if p.AuthEpoch == epoch && (p.State == "pending" || p.State == "approved") && !p.Consumed && p.ExpiresAt.UnixMilli() > now {
			pending++
		}
		if p.ClientHash == clientHash && p.CreatedAt.UnixMilli() > now-60000 {
			created++
		}
	}
	return pending, created, nil
}

func (t *memoryTx) PutPairing(p domain.Pairing) error {
	p = pairingWithETag(p)
	if existing, ok := t.s.Auth.Pairings[p.ID]; ok {
		existing.State = p.State
		existing.Revision = p.Revision
		existing.PollAfter = p.PollAfter
		existing.Consumed = p.Consumed
		t.s.Auth.Pairings[p.ID] = pairingWithETag(existing)
		return nil
	}
	t.s.Auth.Pairings[p.ID] = p
	return nil
}

func (t *memoryTx) AuthAudit(actor, target, kind string) error {
	resourceKind := "pairing"
	revision := int64(1)
	event := "resource.invalidated"
	if strings.HasPrefix(kind, "session_") {
		resourceKind = "session"
		rec, err := t.SessionByID(target)
		if err != nil {
			return err
		}
		revision = rec.Revision
		if kind == "session_revoked" {
			event = "session.revoked"
		}
	} else {
		rec, err := t.Pairing(target)
		if err != nil {
			return err
		}
		revision = rec.Revision
	}
	body, _ := json.Marshal(map[string]string{"actor": actor})
	return t.AppendEvent(resourceKind, target, event, revision, body)
}

func (t *memoryTx) PutCockpitRequestAudit(a domain.CockpitRequestAudit) error {
	t.s.Auth.CockpitAudits = append(t.s.Auth.CockpitAudits, a)
	return nil
}

func (t *memoryTx) WorkflowPrincipal(id string) (domain.WorkflowPrincipal, error) {
	p, ok := t.s.Auth.WorkflowPrincipals[id]
	if !ok {
		return domain.WorkflowPrincipal{}, domain.ErrNotFound
	}
	return p, nil
}

func (t *memoryTx) WorkflowPrincipalByBinding(bindingID string) (domain.WorkflowPrincipal, error) {
	for _, p := range t.s.Auth.WorkflowPrincipals {
		if p.BindingID == bindingID {
			return p, nil
		}
	}
	return domain.WorkflowPrincipal{}, domain.ErrNotFound
}

func (t *memoryTx) PutWorkflowPrincipal(p domain.WorkflowPrincipal) error {
	if p.ID == "" || p.BindingID == "" || p.Scope.Kind != "workflow" {
		return domain.ErrInvalidTarget
	}
	if existing, ok := t.s.Auth.WorkflowPrincipals[p.ID]; ok {
		if existing.BindingID != p.BindingID {
			return nil
		}
		if existing.Active != p.Active || !reflect.DeepEqual(existing.Scope, p.Scope) {
			existing.Revision++
		}
		existing.Active = p.Active
		existing.Scope = p.Scope
		t.s.Auth.WorkflowPrincipals[p.ID] = existing
		return nil
	}
	p.Revision = 1
	t.s.Auth.WorkflowPrincipals[p.ID] = p
	return nil
}

func (t *memoryTx) WorkflowSelection(bindingID string) (domain.WorkflowSelection, error) {
	sel, ok := t.s.Auth.WorkflowSelections[bindingID]
	if !ok {
		return domain.WorkflowSelection{}, domain.ErrNotFound
	}
	return sel, nil
}

func (t *memoryTx) PutWorkflowSelection(sel domain.WorkflowSelection, expected int64) error {
	existing, ok := t.s.Auth.WorkflowSelections[sel.BindingID]
	if ok {
		if existing.Revision != expected {
			return domain.ErrPrecondition
		}
		sel.Revision = expected + 1
	} else {
		if expected != 0 {
			return domain.ErrPrecondition
		}
		sel.Revision = 1
	}
	t.s.Auth.WorkflowSelections[sel.BindingID] = sel
	return nil
}

func (t *memoryTx) ScopedCredential(id string) (domain.ScopedCredential, error) {
	c, ok := t.s.Auth.ScopedCredentials[id]
	if !ok {
		return domain.ScopedCredential{}, domain.ErrNotFound
	}
	c.Permissions = maps.Clone(c.Permissions)
	return c, nil
}

func (t *memoryTx) ScopedCredentialByHash(hash string) (domain.ScopedCredential, error) {
	id, ok := t.s.Auth.CredentialByHash[hash]
	if !ok {
		return domain.ScopedCredential{}, domain.ErrNotFound
	}
	return t.ScopedCredential(id)
}

func (t *memoryTx) PutScopedCredential(c domain.ScopedCredential) error {
	if c.ID == "" || c.PrincipalID == "" || c.TokenHash == "" || c.Scope.Kind != "workflow" {
		return domain.ErrInvalidTarget
	}
	if c.MutationProjectID != "" {
		found := false
		for _, id := range c.Scope.ProjectIDs {
			if id == c.MutationProjectID {
				found = true
				break
			}
		}
		if !found {
			return domain.ErrInvalidTarget
		}
	}
	c.CreatedAt = time.UnixMilli(c.CreatedAt.UnixMilli()).UTC()
	if c.ExpiresAt != nil {
		v := time.UnixMilli(c.ExpiresAt.UnixMilli()).UTC()
		c.ExpiresAt = &v
	}
	if old, ok := t.s.Auth.ScopedCredentials[c.ID]; ok {
		if old.PrincipalID != c.PrincipalID || old.TokenHash != c.TokenHash || old.AuthEpoch != c.AuthEpoch || old.MutationProjectID != c.MutationProjectID || !reflect.DeepEqual(old.Scope, c.Scope) || !reflect.DeepEqual(old.Permissions, c.Permissions) || old.ConfigRevision != c.ConfigRevision || !old.CreatedAt.Equal(c.CreatedAt) || !reflect.DeepEqual(old.ExpiresAt, c.ExpiresAt) {
			return domain.ErrConflict
		}
		if c.Revoked && !old.Revoked {
			old.Revoked = true
			old.Revision++
		}
		t.s.Auth.ScopedCredentials[c.ID] = old
		return nil
	}
	principal, err := t.WorkflowPrincipal(c.PrincipalID)
	if err != nil {
		return err
	}
	if !principal.Active {
		return domain.ErrDenied
	}
	state, err := t.AuthState()
	if err != nil {
		return err
	}
	if c.AuthEpoch != state.AuthEpoch {
		return domain.ErrDenied
	}
	for _, project := range c.Scope.ProjectIDs {
		scope, err := t.Scope(project)
		if err != nil {
			return err
		}
		revision, ok := c.Permissions[project]
		if !ok || revision != scope.Project.PermissionsRevision || c.ConfigRevision != scope.ConfigRevision {
			return domain.ErrDenied
		}
	}
	for _, action := range c.Scope.Actions {
		allowed := false
		for _, current := range principal.Scope.Actions {
			if action == current {
				allowed = true
			}
		}
		if !allowed {
			return domain.ErrDenied
		}
	}
	for _, pair := range [][2][]string{{c.Scope.ProjectIDs, principal.Scope.ProjectIDs}, {c.Scope.DraftIDs, principal.Scope.DraftIDs}, {c.Scope.VersionIDs, principal.Scope.VersionIDs}} {
		for _, id := range pair[0] {
			allowed := false
			for _, current := range pair[1] {
				if id == current {
					allowed = true
				}
			}
			if !allowed {
				return domain.ErrDenied
			}
		}
	}
	c.Revision = 1
	c.Permissions = maps.Clone(c.Permissions)
	t.s.Auth.ScopedCredentials[c.ID] = c
	t.s.Auth.CredentialByHash[c.TokenHash] = c.ID
	return nil
}

// AddOwnerSession inserts an active remembered owner session directly and returns its raw token.
func (s *MemoryStore) AddOwnerSession(label string, now time.Time) (string, domain.Session) {
	token, err := sec.Secret()
	if err != nil {
		panic(fmt.Sprintf("storagetest: secret failed: %v", err))
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = time.UnixMilli(now.UnixMilli()).UTC()
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	sess := domain.Session{
		ID:          NewUUID(),
		PrincipalID: s.Auth.OwnerID,
		LibraryID:   s.Auth.Library.ID,
		AuthEpoch:   s.Auth.Library.AuthEpoch,
		TokenHash:   sec.Verifier("session", token),
		DeviceLabel: label,
		Origin:      "http://127.0.0.1:9270",
		CreatedAt:   now,
		LastSeenAt:  now,
		Scope:       domain.CredentialScope{Kind: "owner"},
		State:       "active",
		Revision:    1,
		SessionKind: "cli_local",
	}
	s.Auth.Sessions[sess.ID] = sess
	s.Auth.SessionByHash[sess.TokenHash] = sess.ID
	return token, sess
}
