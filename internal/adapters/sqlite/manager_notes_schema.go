package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"haeryong.local/haeryong/internal/domain"
)

const managerNotesMigration = `
CREATE TABLE manager_notes(
  note_id TEXT PRIMARY KEY,
  scope_kind TEXT NOT NULL CHECK(scope_kind IN ('project','projects','library','topic')),
  scope_targets_json TEXT NOT NULL CHECK(json_valid(scope_targets_json)),
  kind TEXT NOT NULL CHECK(kind <> ''),
  body TEXT NOT NULL,
  origin_attempt_id TEXT NOT NULL CHECK(origin_attempt_id <> ''),
  created_at TEXT NOT NULL CHECK(created_at <> ''),
  expires_at TEXT,
  deleted_at TEXT
);
CREATE INDEX manager_notes_by_scope ON manager_notes(scope_kind, created_at, note_id);
CREATE INDEX manager_notes_active ON manager_notes(deleted_at, expires_at, created_at, note_id);
`

func (s *Store) validateManagerNotesDeclarations(ctx context.Context) error {
	return s.validateDDL(ctx, managerNotesMigration, "manager notes")
}

func (t *writeTx) CreateManagerNote(n domain.ManagerNote) error {
	canon, err := domain.NormalizeAndValidateNote(n)
	if err != nil {
		return err
	}
	targetsRaw, err := json.Marshal(canon.ScopeTargets)
	if err != nil {
		return err
	}
	err = t.exec(
		`INSERT INTO manager_notes(note_id,scope_kind,scope_targets_json,kind,body,origin_attempt_id,created_at,expires_at,deleted_at) VALUES(?,?,?,?,?,?,?,?,NULL)`,
		canon.ID, canon.ScopeKind, string(targetsRaw), canon.Kind, canon.Body, canon.OriginAttemptID, canon.CreatedAt, canon.ExpiresAt,
	)
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return domain.ErrConflict
	}
	return err
}

func scanManagerNote(scan func(dest ...any) error) (domain.ManagerNote, error) {
	var n domain.ManagerNote
	var targetsJSON string
	var expires, deleted sql.NullString
	if err := scan(&n.ID, &n.ScopeKind, &targetsJSON, &n.Kind, &n.Body, &n.OriginAttemptID, &n.CreatedAt, &expires, &deleted); err != nil {
		return domain.ManagerNote{}, err
	}
	if err := json.Unmarshal([]byte(targetsJSON), &n.ScopeTargets); err != nil {
		return domain.ManagerNote{}, err
	}
	if n.ScopeTargets == nil {
		n.ScopeTargets = []string{}
	}
	if expires.Valid {
		v := expires.String
		n.ExpiresAt = &v
	}
	if deleted.Valid {
		v := deleted.String
		n.DeletedAt = &v
	}
	return n, nil
}

func (t *writeTx) ManagerNote(noteID string) (domain.ManagerNote, error) {
	row := t.tx.QueryRowContext(
		t.ctx,
		`SELECT note_id,scope_kind,scope_targets_json,kind,body,origin_attempt_id,created_at,expires_at,deleted_at FROM manager_notes WHERE note_id=? AND deleted_at IS NULL`,
		noteID,
	)
	n, err := scanManagerNote(row.Scan)
	if err != nil {
		return domain.ManagerNote{}, notFound(err)
	}
	return n, nil
}

func (t *writeTx) ListManagerNotes(filter domain.ManagerNoteFilter, afterCreatedAt, afterID string, limit int) ([]domain.ManagerNote, error) {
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

	out := make([]domain.ManagerNote, 0, min(limit, 16))
	curCreated := afterCreatedAt
	curID := afterID
	batchSize := max(limit, 64)

	for len(out) < limit {
		var where []string
		var args []any
		where = append(where, "deleted_at IS NULL")
		if filter.ScopeKind != "" {
			where = append(where, "scope_kind=?")
			args = append(args, filter.ScopeKind)
		}
		if filter.ProjectID != "" {
			where = append(where, "scope_kind IN ('project','projects')")
			where = append(where, "EXISTS (SELECT 1 FROM json_each(scope_targets_json) WHERE value=?)")
			args = append(args, filter.ProjectID)
		}
		if wantTopic != "" {
			where = append(where, "scope_kind='topic'")
			where = append(where, "EXISTS (SELECT 1 FROM json_each(scope_targets_json) WHERE lower(trim(value))=?)")
			args = append(args, wantTopic)
		}
		if curCreated != "" {
			where = append(where, "(created_at<? OR (created_at=? AND note_id>?))")
			args = append(args, curCreated, curCreated, curID)
		}
		args = append(args, batchSize)
		query := `SELECT note_id,scope_kind,scope_targets_json,kind,body,origin_attempt_id,created_at,expires_at,deleted_at FROM manager_notes WHERE ` + strings.Join(where, " AND ") + ` ORDER BY created_at DESC, note_id ASC LIMIT ?`

		rows, err := t.tx.QueryContext(t.ctx, query, args...)
		if err != nil {
			return nil, err
		}
		fetched := 0
		var lastCreated, lastID string
		var scanErr error
		for rows.Next() {
			fetched++
			n, err := scanManagerNote(rows.Scan)
			if err != nil {
				scanErr = err
				break
			}
			lastCreated = n.CreatedAt
			lastID = n.ID
			if !filter.IncludeExpired && hasNow && domain.NoteExpired(n, nowTime) {
				continue
			}
			out = append(out, n)
			if len(out) >= limit {
				break
			}
		}
		if err := errors.Join(scanErr, rows.Err(), rows.Close()); err != nil {
			return nil, err
		}
		if fetched < batchSize || len(out) >= limit {
			break
		}
		curCreated = lastCreated
		curID = lastID
	}
	return out, nil
}

func (t *writeTx) DeleteManagerNote(noteID, deletedAt string) error {
	if noteID == "" || deletedAt == "" {
		return domain.ErrInvalidTarget
	}
	res, err := t.tx.ExecContext(
		t.ctx,
		`UPDATE manager_notes SET deleted_at=?, body='' WHERE note_id=? AND deleted_at IS NULL`,
		deletedAt, noteID,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}
