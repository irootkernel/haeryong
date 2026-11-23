package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"haeryong.local/haeryong/internal/domain"
)

const (
	committedRetirementRetryRawSQL  = `json_extract(value,'$.retirement_next_retry_at')`
	committedRetirementRetrySecSQL  = `substr(` + committedRetirementRetryRawSQL + `,1,19)`
	committedRetirementRetryFracSQL = `substr(` + committedRetirementRetryRawSQL + `,21,length(` + committedRetirementRetryRawSQL + `)-21)`
	committedRetirementCalendarSQL  = `substr(` + committedRetirementRetryRawSQL + `,12,2)<='23' AND strftime('%Y-%m-%dT%H:%M:%S',` + committedRetirementRetrySecSQL + `||'Z')=` + committedRetirementRetrySecSQL
	committedRetirementRetryKeyExpr = `CASE` +
		` WHEN coalesce(` + committedRetirementRetryRawSQL + `,'')='' THEN ''` +
		` WHEN typeof(` + committedRetirementRetryRawSQL + `)='text'` +
		` AND ` + committedRetirementRetryRawSQL + ` GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]Z'` +
		` AND ` + committedRetirementCalendarSQL +
		` THEN ` + committedRetirementRetrySecSQL + `||'.000000000Z'` +
		` WHEN typeof(` + committedRetirementRetryRawSQL + `)='text'` +
		` AND length(` + committedRetirementRetryRawSQL + `) BETWEEN 22 AND 30` +
		` AND ` + committedRetirementRetryRawSQL + ` GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9].[0-9]*Z'` +
		` AND ` + committedRetirementRetryFracSQL + ` NOT GLOB '*[^0-9]*'` +
		` AND ` + committedRetirementCalendarSQL +
		` THEN ` + committedRetirementRetrySecSQL + `||'.'||substr(` + committedRetirementRetryFracSQL + `||'000000000',1,9)||'Z'` +
		` ELSE '~' END`
)

const retentionMigration = `ALTER TABLE jobs ADD COLUMN finished_at TEXT;
ALTER TABLE events ADD COLUMN created_at TEXT;
CREATE TABLE retention_policy_confirmations(config_revision INTEGER PRIMARY KEY REFERENCES config_revisions(config_revision),plan_id TEXT NOT NULL REFERENCES configuration_plans(plan_id),owner_principal_id TEXT NOT NULL REFERENCES auth_owner(principal_id),confirmed_at TEXT NOT NULL);
CREATE TABLE retention_state(singleton INTEGER PRIMARY KEY CHECK(singleton=1),last_observed_wall_at TEXT NOT NULL DEFAULT '',clock_anomaly_paused INTEGER NOT NULL DEFAULT 0 CHECK(clock_anomaly_paused IN (0,1)),clock_anomaly_reason TEXT NOT NULL DEFAULT '',clock_anomaly_from_at TEXT NOT NULL DEFAULT '',clock_anomaly_to_at TEXT NOT NULL DEFAULT '',clock_anomaly_detected_at TEXT NOT NULL DEFAULT '',clock_reconciled_at TEXT NOT NULL DEFAULT '',clock_reconciled_by TEXT NOT NULL DEFAULT '',last_evaluated_at TEXT NOT NULL DEFAULT '',last_run_job_id TEXT NOT NULL DEFAULT '',last_config_revision INTEGER NOT NULL DEFAULT 0 CHECK(last_config_revision>=0),updated_at TEXT NOT NULL DEFAULT '');
CREATE TABLE retention_runs(job_id TEXT PRIMARY KEY REFERENCES jobs(job_id) ON DELETE CASCADE,runtime_generation TEXT NOT NULL,config_revision INTEGER NOT NULL CHECK(config_revision>=1),owner_id TEXT NOT NULL,trigger_kind TEXT NOT NULL CHECK(trigger_kind IN ('scheduled','manual')),stage TEXT NOT NULL CHECK(stage IN ('trash','backups','completed_job_detail','diagnostic_data','complete')),active_slot INTEGER CHECK(active_slot IS NULL OR active_slot=1),pause_reason TEXT NOT NULL DEFAULT '',cursor_json BLOB NOT NULL DEFAULT '{}' CHECK(json_valid(cursor_json)),summary_json BLOB NOT NULL DEFAULT '{}' CHECK(json_valid(summary_json)),started_at TEXT NOT NULL,updated_at TEXT NOT NULL,finished_at TEXT);
CREATE UNIQUE INDEX retention_runs_single_active ON retention_runs(active_slot) WHERE active_slot=1;
CREATE INDEX retention_runs_by_time ON retention_runs(started_at DESC, job_id DESC);
CREATE TABLE retention_audit(audit_id TEXT PRIMARY KEY,job_id TEXT REFERENCES jobs(job_id) ON DELETE SET NULL,run_config_revision INTEGER NOT NULL CHECK(run_config_revision>=1),category TEXT NOT NULL CHECK(category IN ('trash','backups','completed_job_detail','diagnostic_data','authoring_tree','recovery_tree','clock')),target_kind TEXT NOT NULL,target_id TEXT NOT NULL,outcome TEXT NOT NULL CHECK(outcome IN ('purged','expired','trimmed','protected','skipped','paused','failed')),reason TEXT NOT NULL,detail_json BLOB NOT NULL DEFAULT '{}' CHECK(json_valid(detail_json)),created_at TEXT NOT NULL);
CREATE INDEX retention_audit_by_time ON retention_audit(created_at DESC, audit_id DESC);
CREATE INDEX retention_audit_by_job ON retention_audit(job_id, created_at DESC, audit_id DESC);
CREATE INDEX retention_audit_by_category_time ON retention_audit(category, created_at DESC, audit_id DESC);
CREATE INDEX events_by_epoch_seq ON events(stream_epoch, sequence);
CREATE INDEX object_pins_by_owner ON object_pins(owner_kind, owner_id, pin_id);
CREATE INDEX copy_sets_committed_retirement_due ON copy_sets(json_extract(value,'$.Runtime'), json_extract(value,'$.LibraryID'), json_extract(value,'$.OwnerID'), ` + committedRetirementRetryKeyExpr + `, set_id) WHERE kind='backup' AND stage IN ('expiring','retiring_custody');
`

func (s *Store) validateRetentionDeclarations(ctx context.Context) error {
	if err := s.validateColumnExists(ctx, "jobs", "finished_at"); err != nil {
		return errors.New("missing retention schema declaration")
	}
	if err := s.validateColumnExists(ctx, "events", "created_at"); err != nil {
		return errors.New("missing retention schema declaration")
	}
	return s.validateDDL(ctx, retentionMigration, "retention")
}

func (s *Store) validateColumnExists(ctx context.Context, table, column string) error {
	rows, err := s.db.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return err
		}
		if name == column {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return errors.New("missing column " + table + "." + column)
}

// backfillLegacyRetentionConfirmations binds legacy owner confirmation ONLY when
// a real completed operation_receipts commit matches its decoded original_request
// (POST /api/v1/configuration/plans/<planID>/commit with confirmed=true and
// expected_config_revision=rev-1), decoded result (plan_id and config_revision=rev),
// an existing configuration_plans row, and config_revisions.actor == auth_owner.
func backfillLegacyRetentionConfirmations(ctx context.Context, tx *sql.Tx) error {
	var ownerID string
	err := tx.QueryRowContext(ctx, `SELECT principal_id FROM auth_owner WHERE singleton=1`).Scan(&ownerID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT original_request,result FROM operation_receipts WHERE principal_id=? AND state='completed' AND original_status=200`, ownerID)
	if err != nil {
		return err
	}
	type candidate struct {
		configRev int64
		planID    string
	}
	var candidates []candidate
	for rows.Next() {
		var rawReq, rawRes []byte
		if err := rows.Scan(&rawReq, &rawRes); err != nil {
			rows.Close()
			return err
		}
		var req domain.Request
		if json.Unmarshal(rawReq, &req) != nil {
			continue
		}
		if req.Method != "POST" || !strings.HasPrefix(req.Target, "/api/v1/configuration/plans/") || !strings.HasSuffix(req.Target, "/commit") {
			continue
		}
		planID := strings.TrimSuffix(strings.TrimPrefix(req.Target, "/api/v1/configuration/plans/"), "/commit")
		if planID == "" || strings.Contains(planID, "/") {
			continue
		}
		var reqBody struct {
			ExpectedConfigRevision int64 `json:"expected_config_revision"`
			Confirmed              bool  `json:"confirmed"`
		}
		if json.Unmarshal(req.Body, &reqBody) != nil || !reqBody.Confirmed || reqBody.ExpectedConfigRevision < 1 {
			continue
		}
		var res domain.Response
		if json.Unmarshal(rawRes, &res) != nil || res.Status != 200 {
			continue
		}
		var resBody struct {
			PlanID         string `json:"plan_id"`
			ConfigRevision int64  `json:"config_revision"`
		}
		if json.Unmarshal(res.Body, &resBody) != nil {
			continue
		}
		if resBody.PlanID != planID || resBody.ConfigRevision != reqBody.ExpectedConfigRevision+1 {
			continue
		}
		candidates = append(candidates, candidate{configRev: resBody.ConfigRevision, planID: planID})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	for _, c := range candidates {
		var planExists int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM configuration_plans WHERE plan_id=?`, c.planID).Scan(&planExists); err != nil {
			return err
		}
		if planExists == 0 {
			continue
		}
		var actor, createdAt string
		err := tx.QueryRowContext(ctx, `SELECT actor,created_at FROM config_revisions WHERE config_revision=?`, c.configRev).Scan(&actor, &createdAt)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if actor != ownerID {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO retention_policy_confirmations(config_revision,plan_id,owner_principal_id,confirmed_at) VALUES(?,?,?,?)`, c.configRev, c.planID, ownerID, createdAt); err != nil {
			return err
		}
	}
	return nil
}
