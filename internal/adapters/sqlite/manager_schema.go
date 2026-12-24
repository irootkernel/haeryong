package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"haeryong.local/haeryong/internal/domain"
)

const managerMigration = `
CREATE TABLE manager_credentials(
  credential_id TEXT PRIMARY KEY,
  attempt_id TEXT NOT NULL UNIQUE,
  provider_id TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  revoked INTEGER NOT NULL DEFAULT 0 CHECK(revoked IN (0,1)),
  scan_job_id TEXT
);
CREATE INDEX manager_credentials_by_attempt ON manager_credentials(attempt_id);
CREATE TABLE manager_tool_calls(
  sequence INTEGER PRIMARY KEY AUTOINCREMENT,
  call_id TEXT NOT NULL UNIQUE,
  attempt_id TEXT NOT NULL,
  credential_id TEXT NOT NULL REFERENCES manager_credentials(credential_id),
  tool_name TEXT NOT NULL,
  args_sha256 TEXT NOT NULL,
  outcome TEXT NOT NULL CHECK(outcome IN ('ok','denied','invalid','not_found','conflict','error')),
  error_code TEXT NOT NULL DEFAULT '',
  called_at TEXT NOT NULL
);
CREATE INDEX manager_tool_calls_by_attempt ON manager_tool_calls(attempt_id, sequence);
`

func (s *Store) validateManagerDeclarations(ctx context.Context) error {
	return s.validateDDL(ctx, managerMigration, "manager")
}

func (t *writeTx) CreateManagerCredential(c domain.ManagerCredential) error {
	if c.ID == "" || !domain.ValidManagerAttemptID(c.AttemptID) || !domain.ValidProviderID(c.ProviderID) || len(c.TokenHash) != 64 || c.CreatedAt == "" || c.ExpiresAt == "" {
		return domain.ErrInvalidTarget
	}
	return t.exec(
		`INSERT INTO manager_credentials(credential_id,attempt_id,provider_id,token_hash,created_at,expires_at,revoked,scan_job_id) VALUES(?,?,?,?,?,?,?,?)`,
		c.ID, c.AttemptID, c.ProviderID, c.TokenHash, c.CreatedAt, c.ExpiresAt, boolInt(c.Revoked), c.ScanJobID,
	)
}

func scanManagerCredential(row *sql.Row) (domain.ManagerCredential, error) {
	var c domain.ManagerCredential
	var revoked int
	var scanJob sql.NullString
	err := row.Scan(&c.ID, &c.AttemptID, &c.ProviderID, &c.TokenHash, &c.CreatedAt, &c.ExpiresAt, &revoked, &scanJob)
	if err != nil {
		return c, notFound(err)
	}
	c.Revoked = revoked != 0
	if scanJob.Valid {
		v := scanJob.String
		c.ScanJobID = &v
	}
	return c, nil
}

func (t *writeTx) ManagerCredentialByAttempt(attemptID string) (domain.ManagerCredential, error) {
	row := t.tx.QueryRowContext(
		t.ctx,
		`SELECT credential_id,attempt_id,provider_id,token_hash,created_at,expires_at,revoked,scan_job_id FROM manager_credentials WHERE attempt_id=?`,
		attemptID,
	)
	return scanManagerCredential(row)
}

func (t *writeTx) ManagerCredentialByHash(tokenHash string) (domain.ManagerCredential, error) {
	row := t.tx.QueryRowContext(
		t.ctx,
		`SELECT credential_id,attempt_id,provider_id,token_hash,created_at,expires_at,revoked,scan_job_id FROM manager_credentials WHERE token_hash=?`,
		tokenHash,
	)
	return scanManagerCredential(row)
}

func (t *writeTx) BindManagerCredentialScanJob(credentialID, scanJobID string) error {
	res, err := t.tx.ExecContext(
		t.ctx,
		`UPDATE manager_credentials SET scan_job_id=? WHERE credential_id=? AND (scan_job_id IS NULL OR scan_job_id=?)`,
		scanJobID, credentialID, scanJobID,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrConflict
	}
	return nil
}

func (t *writeTx) RevokeManagerCredential(attemptID string) error {
	res, err := t.tx.ExecContext(
		t.ctx,
		`UPDATE manager_credentials SET revoked=1 WHERE attempt_id=?`,
		attemptID,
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

func (t *writeTx) AppendManagerToolCall(call domain.ManagerToolCall) error {
	if call.ID == "" || !domain.ValidManagerAttemptID(call.AttemptID) || call.CredentialID == "" || call.ToolName == "" || len(call.ArgsSHA256) != 64 || call.CalledAt == "" {
		return domain.ErrInvalidTarget
	}
	return t.exec(
		`INSERT INTO manager_tool_calls(call_id,attempt_id,credential_id,tool_name,args_sha256,outcome,error_code,called_at) VALUES(?,?,?,?,?,?,?,?)`,
		call.ID, call.AttemptID, call.CredentialID, call.ToolName, call.ArgsSHA256, call.Outcome, call.ErrorCode, call.CalledAt,
	)
}

func (t *writeTx) ListManagerToolCalls(attemptID string, afterSeq int64, limit int) ([]domain.ManagerToolCall, error) {
	if limit < 1 {
		limit = domain.ManagerDefaultLimit
	}
	if limit > domain.ManagerMaxLimit+1 {
		limit = domain.ManagerMaxLimit + 1
	}
	rows, err := t.tx.QueryContext(
		t.ctx,
		`SELECT sequence,call_id,attempt_id,credential_id,tool_name,args_sha256,outcome,error_code,called_at FROM manager_tool_calls WHERE attempt_id=? AND sequence>? ORDER BY sequence ASC LIMIT ?`,
		attemptID, afterSeq, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ManagerToolCall{}
	for rows.Next() {
		var c domain.ManagerToolCall
		if err := rows.Scan(&c.Sequence, &c.ID, &c.AttemptID, &c.CredentialID, &c.ToolName, &c.ArgsSHA256, &c.Outcome, &c.ErrorCode, &c.CalledAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := errors.Join(rows.Err()); err != nil {
		return nil, err
	}
	return out, nil
}
