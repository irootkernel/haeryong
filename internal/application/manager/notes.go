package manager

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type noteCursor struct {
	CreatedAt string `json:"c"`
	ID        string `json:"id"`
	Filter    string `json:"f"`
}

func noteFilterDigest(filter domain.ManagerNoteFilter) string {
	raw, _ := json.Marshal(struct {
		ScopeKind      string `json:"scope_kind"`
		ProjectID      string `json:"project_id"`
		Topic          string `json:"topic"`
		IncludeExpired bool   `json:"include_expired"`
	}{
		ScopeKind:      filter.ScopeKind,
		ProjectID:      filter.ProjectID,
		Topic:          domain.NormalizeTopicSlug(filter.Topic),
		IncludeExpired: filter.IncludeExpired,
	})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func encodeNoteCursor(createdAt, id, filterDigest string) string {
	raw, _ := json.Marshal(noteCursor{CreatedAt: createdAt, ID: id, Filter: filterDigest})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeNoteCursor(raw, filterDigest string) (createdAt, id string, err error) {
	if raw == "" {
		return "", "", nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return "", "", fmt.Errorf("%w: invalid cursor", domain.ErrInvalidTarget)
	}
	var c noteCursor
	if err := json.Unmarshal(decoded, &c); err != nil || c.CreatedAt == "" || c.ID == "" {
		return "", "", fmt.Errorf("%w: invalid cursor", domain.ErrInvalidTarget)
	}
	if c.Filter != filterDigest {
		return "", "", fmt.Errorf("%w: cursor filter mismatch", domain.ErrInvalidTarget)
	}
	return c.CreatedAt, c.ID, nil
}

// CreateNote validates and stores a reference-only scoped manager note.
// Note bodies are never included in error messages or emitted events.
func (s *Service) CreateNote(ctx context.Context, note domain.ManagerNote) (domain.ManagerNote, error) {
	if note.ID == "" {
		id, err := service.NewID()
		if err != nil {
			return domain.ManagerNote{}, err
		}
		note.ID = id
	}
	if note.CreatedAt == "" {
		note.CreatedAt = s.now()
	}
	canon, err := domain.NormalizeAndValidateNote(note)
	if err != nil {
		return domain.ManagerNote{}, err
	}
	canon.DeletedAt = nil
	if err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		return tx.CreateManagerNote(canon)
	}); err != nil {
		return domain.ManagerNote{}, err
	}
	return canon, nil
}

// GetNote returns one non-deleted note including its body.
func (s *Service) GetNote(ctx context.Context, noteID string) (domain.ManagerNote, error) {
	if strings.TrimSpace(noteID) == "" {
		return domain.ManagerNote{}, fmt.Errorf("%w: note_id is required", domain.ErrInvalidTarget)
	}
	var out domain.ManagerNote
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		out, e = tx.ManagerNote(noteID)
		return e
	})
	return out, err
}

// ListNotes returns a paginated owner list of note summaries without bodies.
func (s *Service) ListNotes(ctx context.Context, filter domain.ManagerNoteFilter, cursor string, limit int) (domain.ManagerNoteSummaryPage, error) {
	if filter.ScopeKind != "" && !domain.ValidNoteScopeKind(filter.ScopeKind) {
		return domain.ManagerNoteSummaryPage{}, fmt.Errorf("%w: invalid scope_kind", domain.ErrInvalidTarget)
	}
	effLimit, err := normalizeLimit(limit)
	if err != nil {
		return domain.ManagerNoteSummaryPage{}, err
	}
	filterDigest := noteFilterDigest(filter)
	afterCreated, afterID, err := decodeNoteCursor(cursor, filterDigest)
	if err != nil {
		return domain.ManagerNoteSummaryPage{}, err
	}
	nowTime := s.nowTime()
	filter.Now = nowTime.Format("2006-01-02T15:04:05.999999999Z07:00")
	var rows []domain.ManagerNote
	if err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		rows, e = tx.ListManagerNotes(filter, afterCreated, afterID, effLimit+1)
		return e
	}); err != nil {
		return domain.ManagerNoteSummaryPage{}, err
	}
	var nextCursor *string
	if len(rows) > effLimit {
		last := rows[effLimit-1]
		c := encodeNoteCursor(last.CreatedAt, last.ID, filterDigest)
		nextCursor = &c
		rows = rows[:effLimit]
	}
	items := make([]domain.ManagerNoteSummary, len(rows))
	for i, n := range rows {
		items[i] = n.Summary(nowTime)
	}
	return domain.ManagerNoteSummaryPage{
		Items:      items,
		NextCursor: nextCursor,
	}, nil
}

// DeleteNote soft-deletes a note and clears its body. It emits an event with
// nil body so note contents never enter events or logs.
func (s *Service) DeleteNote(ctx context.Context, noteID string) error {
	if strings.TrimSpace(noteID) == "" {
		return fmt.Errorf("%w: note_id is required", domain.ErrInvalidTarget)
	}
	deletedAt := s.now()
	return s.Store.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.DeleteManagerNote(noteID, deletedAt); err != nil {
			return err
		}
		if err := tx.AppendEvent("manager_note", noteID, "manager_note.deleted", 1, nil); err != nil {
			return err
		}
		return nil
	})
}

// SelectNotesForSession collects all non-deleted, non-expired notes matching
// scope within the given count and byte limits, returning delivered note IDs
// and their canonical SHA-256 digest for request-identity binding.
func (s *Service) SelectNotesForSession(ctx context.Context, scope domain.ManagerNoteScope, limits domain.ManagerNoteSelectLimits) (domain.ManagerNoteDelivery, error) {
	nowTime := s.nowTime()
	filter := domain.ManagerNoteFilter{
		IncludeExpired: false,
		Now:            nowTime.Format("2006-01-02T15:04:05.999999999Z07:00"),
	}
	var candidates []domain.ManagerNote
	var afterCreated, afterID string
	const batch = domain.ManagerMaxLimit
	if err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		for {
			rows, err := tx.ListManagerNotes(filter, afterCreated, afterID, batch)
			if err != nil {
				return err
			}
			candidates = append(candidates, rows...)
			if len(rows) < batch {
				break
			}
			last := rows[len(rows)-1]
			afterCreated, afterID = last.CreatedAt, last.ID
		}
		return nil
	}); err != nil {
		return domain.ManagerNoteDelivery{}, err
	}
	return domain.SelectNotesForSession(candidates, scope, nowTime, limits), nil
}

// ListPersonas reads the revisioned effective configuration and returns the
// owner-configured persona library, project assignments, and immutable embedded
// role-contract summaries. Persona mutations go exclusively through the
// revisioned configuration plan/commit path.
func (s *Service) ListPersonas(ctx context.Context) (domain.PersonaListView, error) {
	cfg, err := s.Store.Configuration(ctx)
	if err != nil {
		return domain.PersonaListView{}, err
	}
	lib, projects, err := appconfig.ExtractPersonasConfig(cfg.Value)
	if err != nil {
		return domain.PersonaListView{}, err
	}
	return domain.PersonaListView{
		ConfigRevision:   cfg.Revision,
		DefaultPersonaID: lib.DefaultPersonaID,
		Items:            lib.Items,
		Projects:         projects,
		RoleContracts:    domain.AllRoleContractSummaries(),
	}, nil
}

// ResolveProjectPersona resolves the effective persona for projectID and optional
// explicitPersonaID using canonical precedence (explicit -> project default ->
// library default -> none), together with its composed instructions and digest.
func (s *Service) ResolveProjectPersona(ctx context.Context, projectID, explicitPersonaID, sessionKind string) (domain.ResolvedPersona, string, string, error) {
	cfg, err := s.Store.Configuration(ctx)
	if err != nil {
		return domain.ResolvedPersona{}, "", "", err
	}
	lib, projects, err := appconfig.ExtractPersonasConfig(cfg.Value)
	if err != nil {
		return domain.ResolvedPersona{}, "", "", err
	}
	var projCfg domain.ProjectPersonasConfig
	if projectID != "" {
		projCfg = projects[projectID]
	}
	resolved, err := domain.ResolvePersona(lib, projCfg, explicitPersonaID)
	if err != nil {
		return domain.ResolvedPersona{}, "", "", err
	}
	if sessionKind == "" {
		sessionKind = domain.SessionKindManager
	}
	composed, digest, err := domain.ComposeSessionInstructions(sessionKind, resolved.Instructions)
	if err != nil {
		return domain.ResolvedPersona{}, "", "", err
	}
	return resolved, composed, digest, nil
}
