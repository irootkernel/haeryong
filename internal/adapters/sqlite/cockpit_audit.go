package sqlite

import (
	"time"

	"haeryong.local/haeryong/internal/domain"
)

const cockpitAuditMigration = `
CREATE TABLE cockpit_request_audit(request_id TEXT PRIMARY KEY NOT NULL,recorded_at_ms INTEGER NOT NULL CHECK(recorded_at_ms>=0),principal_id TEXT NOT NULL,method TEXT NOT NULL,operation_name TEXT NOT NULL,context_source TEXT NOT NULL CHECK(context_source IN ('local_host','aquarium')),client TEXT,actor TEXT,actor_via TEXT,principal_ref TEXT,client_request_id TEXT,declared_origin TEXT,auth_strength TEXT,step_up_at TEXT,context_refs_json TEXT CHECK(context_refs_json IS NULL OR (json_valid(context_refs_json) AND json_type(context_refs_json)='array')));
CREATE INDEX cockpit_request_audit_age ON cockpit_request_audit(recorded_at_ms,request_id);
`

func (t *writeTx) PutCockpitRequestAudit(a domain.CockpitRequestAudit) error {
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO cockpit_request_audit
		(request_id,recorded_at_ms,principal_id,method,operation_name,context_source,client,actor,actor_via,principal_ref,client_request_id,declared_origin,auth_strength,step_up_at,context_refs_json)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, a.RequestID, a.RecordedAtMS, a.PrincipalID, a.Method, a.OperationName, a.ContextSource,
		a.Client, a.Actor, a.ActorVia, a.PrincipalRef, a.ClientRequestID, a.DeclaredOrigin, a.AuthStrength, a.StepUpAt, a.ContextRefsJSON)
	return err
}

func (t *writeTx) TrimCockpitRequestAudit(cutoff time.Time, limit int) (int64, error) {
	result, err := t.tx.ExecContext(t.ctx, `DELETE FROM cockpit_request_audit WHERE request_id IN
		(SELECT request_id FROM cockpit_request_audit WHERE recorded_at_ms<=? ORDER BY recorded_at_ms, request_id LIMIT ?)`, cutoff.UnixMilli(), limit)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
