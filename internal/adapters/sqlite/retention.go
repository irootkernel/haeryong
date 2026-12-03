package sqlite

import (
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"time"

	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func (t *writeTx) wallNow() time.Time {
	if t.clock != nil {
		return t.clock.WallNow().UTC().Round(0)
	}
	return time.Now().UTC().Round(0)
}

func (t *writeTx) WallNow() time.Time {
	return t.wallNow()
}

func (t *writeTx) nowStamp() string {
	return t.wallNow().Format(time.RFC3339Nano)
}

func parseRetentionPolicy(raw []byte) (domain.RetentionPolicy, error) {
	var wrapper struct {
		Retention domain.RetentionPolicy `json:"retention"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return domain.RetentionPolicy{}, err
	}
	return wrapper.Retention, nil
}

func parseRetentionDuration(raw string) (time.Duration, bool) {
	if raw == "" || raw == "indefinite" || len(raw) < 2 {
		return 0, false
	}
	n, err := strconv.ParseInt(raw[:len(raw)-1], 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	var unit time.Duration
	switch raw[len(raw)-1] {
	case 's':
		unit = time.Second
	case 'm':
		unit = time.Minute
	case 'h':
		unit = time.Hour
	case 'd':
		unit = 24 * time.Hour
	case 'w':
		unit = 7 * 24 * time.Hour
	default:
		return 0, false
	}
	if n > int64((1<<63-1)/unit) {
		return 0, false
	}
	return time.Duration(n) * unit, true
}

func (t *writeTx) RecordRetentionConfirmation(c domain.RetentionConfirmation) error {
	if c.ConfirmedAt == "" {
		c.ConfirmedAt = t.nowStamp()
	}
	return t.exec(`INSERT INTO retention_policy_confirmations(config_revision,plan_id,owner_principal_id,confirmed_at) VALUES(?,?,?,?) ON CONFLICT(config_revision) DO UPDATE SET plan_id=excluded.plan_id,owner_principal_id=excluded.owner_principal_id,confirmed_at=excluded.confirmed_at`, c.ConfigRevision, c.PlanID, c.OwnerPrincipalID, c.ConfirmedAt)
}

func (t *writeTx) RetentionConfirmation(configRevision int64, ownerID string) (domain.RetentionConfirmation, bool, error) {
	var out domain.RetentionConfirmation
	err := t.tx.QueryRowContext(t.ctx, `SELECT config_revision,plan_id,owner_principal_id,confirmed_at FROM retention_policy_confirmations WHERE config_revision=? AND owner_principal_id=?`, configRevision, ownerID).Scan(&out.ConfigRevision, &out.PlanID, &out.OwnerPrincipalID, &out.ConfirmedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	return out, true, nil
}

func (t *writeTx) ConfirmedRetentionPolicy() (domain.ConfirmedRetentionEvaluation, error) {
	var eval domain.ConfirmedRetentionEvaluation
	cfg, err := t.Configuration()
	if err != nil {
		return eval, err
	}
	policy, err := parseRetentionPolicy(cfg.Value)
	if err != nil {
		return eval, err
	}
	auth, err := t.AuthState()
	if err != nil {
		return eval, err
	}
	hold, err := t.RecoveryHold()
	if err != nil {
		return eval, err
	}
	eval.ConfigRevision = cfg.Revision
	eval.ConfigActor = cfg.Actor
	eval.OwnerPrincipalID = auth.OwnerID
	eval.Policy = policy
	eval.RecoveryHoldActive = hold != nil && hold.State != "reviewed"

	if cfg.Actor == auth.OwnerID && auth.OwnerID != "" {
		_, ok, err := t.RetentionConfirmation(cfg.Revision, auth.OwnerID)
		if err != nil {
			return eval, err
		}
		eval.OwnerConfirmed = ok
	}

	switch {
	case eval.RecoveryHoldActive:
		eval.Authorized = false
		eval.Reason = "recovery_hold_pending_review"
	case !policy.AutoPurgeEnabled:
		eval.Authorized = false
		eval.Reason = "auto_purge_disabled"
	case cfg.Actor != auth.OwnerID || auth.OwnerID == "":
		eval.Authorized = false
		eval.Reason = "owner_confirmation_required"
	case !eval.OwnerConfirmed:
		eval.Authorized = false
		eval.Reason = "owner_confirmation_required"
	default:
		eval.Authorized = true
		eval.Reason = ""
	}
	return eval, nil
}

func (t *writeTx) RetentionState() (domain.RetentionState, error) {
	var s domain.RetentionState
	var paused int
	err := t.tx.QueryRowContext(t.ctx, `SELECT last_observed_wall_at,clock_anomaly_paused,clock_anomaly_reason,clock_anomaly_from_at,clock_anomaly_to_at,clock_anomaly_detected_at,clock_reconciled_at,clock_reconciled_by,last_evaluated_at,last_run_job_id,last_config_revision,updated_at FROM retention_state WHERE singleton=1`).Scan(&s.LastObservedWallAt, &paused, &s.ClockAnomalyReason, &s.ClockAnomalyFromAt, &s.ClockAnomalyToAt, &s.ClockAnomalyDetectedAt, &s.ClockReconciledAt, &s.ClockReconciledBy, &s.LastEvaluatedAt, &s.LastRunJobID, &s.LastConfigRevision, &s.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	s.ClockAnomalyPaused = paused != 0
	return s, nil
}

func (t *writeTx) SaveRetentionState(s domain.RetentionState) error {
	paused := 0
	if s.ClockAnomalyPaused {
		paused = 1
	}
	if s.UpdatedAt == "" {
		s.UpdatedAt = t.nowStamp()
	}
	return t.exec(`INSERT INTO retention_state(singleton,last_observed_wall_at,clock_anomaly_paused,clock_anomaly_reason,clock_anomaly_from_at,clock_anomaly_to_at,clock_anomaly_detected_at,clock_reconciled_at,clock_reconciled_by,last_evaluated_at,last_run_job_id,last_config_revision,updated_at) VALUES(1,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(singleton) DO UPDATE SET last_observed_wall_at=excluded.last_observed_wall_at,clock_anomaly_paused=excluded.clock_anomaly_paused,clock_anomaly_reason=excluded.clock_anomaly_reason,clock_anomaly_from_at=excluded.clock_anomaly_from_at,clock_anomaly_to_at=excluded.clock_anomaly_to_at,clock_anomaly_detected_at=excluded.clock_anomaly_detected_at,clock_reconciled_at=excluded.clock_reconciled_at,clock_reconciled_by=excluded.clock_reconciled_by,last_evaluated_at=excluded.last_evaluated_at,last_run_job_id=excluded.last_run_job_id,last_config_revision=excluded.last_config_revision,updated_at=excluded.updated_at`, s.LastObservedWallAt, paused, s.ClockAnomalyReason, s.ClockAnomalyFromAt, s.ClockAnomalyToAt, s.ClockAnomalyDetectedAt, s.ClockReconciledAt, s.ClockReconciledBy, s.LastEvaluatedAt, s.LastRunJobID, s.LastConfigRevision, s.UpdatedAt)
}

func (t *writeTx) CreateRetentionRun(j domain.Job, r domain.RetentionRun) error {
	if err := t.CreateJob(j); err != nil {
		return err
	}
	slot := any(nil)
	if r.ActiveSlot != nil {
		slot = *r.ActiveSlot
	}
	if len(r.CursorJSON) == 0 {
		r.CursorJSON = []byte(`{}`)
	}
	if len(r.SummaryJSON) == 0 {
		r.SummaryJSON = []byte(`{}`)
	}
	if r.StartedAt == "" {
		r.StartedAt = t.nowStamp()
	}
	if r.UpdatedAt == "" {
		r.UpdatedAt = r.StartedAt
	}
	return t.exec(`INSERT INTO retention_runs(job_id,runtime_generation,config_revision,owner_id,trigger_kind,stage,active_slot,pause_reason,cursor_json,summary_json,started_at,updated_at,finished_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, r.JobID, r.RuntimeGeneration, r.ConfigRevision, r.OwnerID, r.TriggerKind, r.Stage, slot, r.PauseReason, r.CursorJSON, r.SummaryJSON, r.StartedAt, r.UpdatedAt, r.FinishedAt)
}

func (t *writeTx) RetentionRun(jobID string) (domain.RetentionRun, error) {
	var r domain.RetentionRun
	var slot sql.NullInt64
	var fin sql.NullString
	var cursorRaw, summaryRaw []byte
	err := t.tx.QueryRowContext(t.ctx, `SELECT job_id,runtime_generation,config_revision,owner_id,trigger_kind,stage,active_slot,pause_reason,cursor_json,summary_json,started_at,updated_at,finished_at FROM retention_runs WHERE job_id=?`, jobID).Scan(&r.JobID, &r.RuntimeGeneration, &r.ConfigRevision, &r.OwnerID, &r.TriggerKind, &r.Stage, &slot, &r.PauseReason, &cursorRaw, &summaryRaw, &r.StartedAt, &r.UpdatedAt, &fin)
	if err != nil {
		return r, notFound(err)
	}
	r.CursorJSON = append([]byte(nil), cursorRaw...)
	r.SummaryJSON = append([]byte(nil), summaryRaw...)
	if slot.Valid {
		v := int(slot.Int64)
		r.ActiveSlot = &v
	}
	if fin.Valid {
		v := fin.String
		r.FinishedAt = &v
	}
	return r, nil
}

func (t *writeTx) ActiveRetentionRun() (domain.RetentionRun, domain.Job, bool, error) {
	var jobID string
	err := t.tx.QueryRowContext(t.ctx, `SELECT job_id FROM retention_runs WHERE active_slot=1 LIMIT 1`).Scan(&jobID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RetentionRun{}, domain.Job{}, false, nil
	}
	if err != nil {
		return domain.RetentionRun{}, domain.Job{}, false, err
	}
	r, err := t.RetentionRun(jobID)
	if err != nil {
		return domain.RetentionRun{}, domain.Job{}, false, err
	}
	j, err := t.JobRow(jobID)
	if err != nil {
		return domain.RetentionRun{}, domain.Job{}, false, err
	}
	return r, j, true, nil
}

func (t *writeTx) UpdateRetentionRun(r domain.RetentionRun) error {
	slot := any(nil)
	if r.ActiveSlot != nil {
		slot = *r.ActiveSlot
	}
	if len(r.CursorJSON) == 0 {
		r.CursorJSON = []byte(`{}`)
	}
	if len(r.SummaryJSON) == 0 {
		r.SummaryJSON = []byte(`{}`)
	}
	if r.UpdatedAt == "" {
		r.UpdatedAt = t.nowStamp()
	}
	return t.exec(`UPDATE retention_runs SET config_revision=?,stage=?,active_slot=?,pause_reason=?,cursor_json=?,summary_json=?,updated_at=?,finished_at=? WHERE job_id=?`, r.ConfigRevision, r.Stage, slot, r.PauseReason, r.CursorJSON, r.SummaryJSON, r.UpdatedAt, r.FinishedAt, r.JobID)
}

func (t *writeTx) UpdateRetentionRunCursor(jobID string, cursor []byte) error {
	if len(cursor) == 0 {
		cursor = []byte(`{}`)
	}
	return t.exec(`UPDATE retention_runs SET cursor_json=?,updated_at=? WHERE job_id=?`, cursor, t.nowStamp(), jobID)
}

func (t *writeTx) FinishRetentionRun(jobID string, generation int64, failure string, summary []byte) error {
	if len(summary) == 0 {
		summary = []byte(`{}`)
	}
	now := t.nowStamp()
	if err := t.SetJobResult(jobID, summary); err != nil {
		return err
	}
	return t.FinishJob(jobID, generation, failure, func(tx app.WriteTx) error {
		return t.exec(`UPDATE retention_runs SET stage='complete',active_slot=NULL,pause_reason='',summary_json=?,updated_at=?,finished_at=? WHERE job_id=?`, summary, now, now, jobID)
	})
}

func (t *writeTx) finalizeRetentionRunSlot(jobID, now string) error {
	return t.exec(`UPDATE retention_runs SET active_slot=NULL,pause_reason='',updated_at=?,finished_at=coalesce(finished_at,?) WHERE job_id=?`, now, now, jobID)
}

func (t *writeTx) PauseRetentionRun(jobID string, generation int64, pauseReason string) error {
	j, err := jobRow(t.ctx, t.tx, jobID)
	if err != nil {
		return err
	}
	if terminal(j.State) || j.AttemptGeneration != generation {
		return domain.ErrStaleWorker
	}
	now := t.nowStamp()
	if err := t.exec(`UPDATE jobs SET state='paused',error=?,revision=revision+1 WHERE job_id=?`, pauseReason, jobID); err != nil {
		return err
	}
	if err := t.exec(`UPDATE retention_runs SET pause_reason=?,updated_at=? WHERE job_id=?`, pauseReason, now, jobID); err != nil {
		return err
	}
	return t.jobUpdated(jobID)
}

func (t *writeTx) DisposeClockPausedRetentionRuns(reason string) (int, error) {
	if reason == "" {
		reason = "clock_reconciled_superseded"
	}
	rows, err := t.tx.QueryContext(t.ctx, `SELECT r.job_id,r.config_revision FROM retention_runs r JOIN jobs j ON j.job_id=r.job_id WHERE r.pause_reason='clock_anomaly_paused' AND j.state='paused'`)
	if err != nil {
		return 0, err
	}
	type item struct {
		jobID     string
		configRev int64
	}
	var list []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.jobID, &it.configRev); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, it)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()

	now := t.nowStamp()
	for _, it := range list {
		if err := t.exec(`UPDATE jobs SET state='cancelled',error=?,finished_at=?,revision=revision+1 WHERE job_id=?`, reason, now, it.jobID); err != nil {
			return 0, err
		}
		if err := t.exec(`UPDATE retention_runs SET active_slot=NULL,pause_reason='',updated_at=?,finished_at=? WHERE job_id=?`, now, now, it.jobID); err != nil {
			return 0, err
		}
		if err := t.jobUpdated(it.jobID); err != nil {
			return 0, err
		}
		auditID, err := service.NewID()
		if err != nil {
			return 0, err
		}
		jid := it.jobID
		if err := t.AppendRetentionAudit(domain.RetentionAuditEntry{
			AuditID:           auditID,
			JobID:             &jid,
			RunConfigRevision: it.configRev,
			Category:          "clock",
			TargetKind:        "retention_run",
			TargetID:          it.jobID,
			Outcome:           "skipped",
			Reason:            reason,
			Detail:            jsonBytes(map[string]any{"disposed_from": "clock_anomaly_paused"}),
			CreatedAt:         now,
		}); err != nil {
			return 0, err
		}
	}
	return len(list), nil
}

func (t *writeTx) disposeRestoredRetentionRuns(now string) error {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT r.job_id,r.config_revision FROM retention_runs r JOIN jobs j ON j.job_id=r.job_id WHERE r.pause_reason='restored_paused' AND j.state='paused'`)
	if err != nil {
		return err
	}
	type item struct {
		jobID     string
		configRev int64
	}
	var list []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.jobID, &it.configRev); err != nil {
			rows.Close()
			return err
		}
		list = append(list, it)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	for _, it := range list {
		if err := t.exec(`UPDATE jobs SET state='cancelled',error='restored_non_revival',finished_at=?,revision=revision+1 WHERE job_id=?`, now, it.jobID); err != nil {
			return err
		}
		if err := t.exec(`UPDATE retention_runs SET active_slot=NULL,pause_reason='',updated_at=?,finished_at=? WHERE job_id=?`, now, now, it.jobID); err != nil {
			return err
		}
		if err := t.exec(`DELETE FROM resource_revisions WHERE resource_kind='restore_job_hold' AND resource_id=?`, it.jobID); err != nil {
			return err
		}
		if err := t.jobUpdated(it.jobID); err != nil {
			return err
		}
		auditID, err := service.NewID()
		if err != nil {
			return err
		}
		jid := it.jobID
		if err := t.AppendRetentionAudit(domain.RetentionAuditEntry{
			AuditID:           auditID,
			JobID:             &jid,
			RunConfigRevision: it.configRev,
			Category:          "clock",
			TargetKind:        "retention_run",
			TargetID:          it.jobID,
			Outcome:           "skipped",
			Reason:            "restored_non_revival",
			Detail:            jsonBytes(map[string]any{"disposed_from": "restored_paused"}),
			CreatedAt:         now,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (t *writeTx) AppendRetentionAudit(entry domain.RetentionAuditEntry) error {
	if entry.AuditID == "" {
		id, err := service.NewID()
		if err != nil {
			return err
		}
		entry.AuditID = id
	}
	if len(entry.Detail) == 0 {
		entry.Detail = []byte(`{}`)
	}
	if entry.CreatedAt == "" {
		entry.CreatedAt = t.nowStamp()
	}
	var jid any
	if entry.JobID != nil && *entry.JobID != "" {
		jid = *entry.JobID
	}
	return t.exec(`INSERT INTO retention_audit(audit_id,job_id,run_config_revision,category,target_kind,target_id,outcome,reason,detail_json,created_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, entry.AuditID, jid, entry.RunConfigRevision, entry.Category, entry.TargetKind, entry.TargetID, entry.Outcome, entry.Reason, entry.Detail, entry.CreatedAt)
}

func (t *writeTx) RetentionAudit(category, jobID, afterCreatedAt, afterID string, limit int) ([]domain.RetentionAuditEntry, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT audit_id,job_id,run_config_revision,category,target_kind,target_id,outcome,reason,detail_json,created_at FROM retention_audit WHERE (?='' OR category=?) AND (?='' OR job_id=?) AND (?='' OR created_at<? OR (created_at=? AND audit_id<?)) ORDER BY created_at DESC, audit_id DESC LIMIT ?`, category, category, jobID, jobID, afterCreatedAt, afterCreatedAt, afterCreatedAt, afterID, batch(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.RetentionAuditEntry{}
	for rows.Next() {
		var e domain.RetentionAuditEntry
		var jid sql.NullString
		var detailRaw []byte
		if err := rows.Scan(&e.AuditID, &jid, &e.RunConfigRevision, &e.Category, &e.TargetKind, &e.TargetID, &e.Outcome, &e.Reason, &detailRaw, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.Detail = append([]byte(nil), detailRaw...)
		if jid.Valid {
			v := jid.String
			e.JobID = &v
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// TrashPurgeBlocked checks all 7 pre-admission blocker classes against
// document_versions (not purged_versions, which is empty before StartPurge).
func (t *writeTx) TrashPurgeBlocked(documentID string) (bool, string, error) {
	checks := []struct {
		reason string
		query  string
		args   []any
	}{
		{
			reason: "purge_already_started",
			query:  `SELECT count(*) FROM purge_intents WHERE document_id=?`,
			args:   []any{documentID},
		},
		{
			reason: "active_or_unknown_provider_attempt",
			query:  sourceJobDependencies + `SELECT count(*) FROM provider_attempts a JOIN jobs j ON j.job_id=a.job_id WHERE a.state IN ('dispatching','running','outcome_unknown') AND (json_extract(j.scope,'$.target.document_id')=? OR json_extract(j.scope,'$.target.version_id') IN (SELECT version_id FROM document_versions WHERE document_id=?) OR a.job_id IN (SELECT job_id FROM source_job_contexts WHERE version_id IN (SELECT version_id FROM document_versions WHERE document_id=?)))`,
			args:   []any{documentID, documentID, documentID},
		},
		{
			reason: "unresolved_provider_orphan",
			query:  `SELECT count(*) FROM provider_orphans WHERE (coalesce(json_extract(value,'$.resolution_job_id'),'')='' OR json_extract(value,'$.state') IN ('dispatching','running','outcome_unknown')) AND (json_extract(value,'$.target.document_id')=? OR json_extract(value,'$.target.version_id') IN (SELECT version_id FROM document_versions WHERE document_id=?) OR EXISTS(SELECT 1 FROM json_each(CASE WHEN json_type(value,'$.inputs')='array' THEN json_extract(value,'$.inputs') ELSE '[]' END) inp WHERE json_extract(inp.value,'$.source_version_id') IN (SELECT version_id FROM document_versions WHERE document_id=?) OR EXISTS(SELECT 1 FROM json_each(CASE WHEN json_type(inp.value,'$.source_version_ids')='array' THEN json_extract(inp.value,'$.source_version_ids') ELSE '[]' END) sv WHERE sv.value IN (SELECT version_id FROM document_versions WHERE document_id=?))))`,
			args:   []any{documentID, documentID, documentID, documentID},
		},
		{
			reason: "pending_provider_reconcile",
			query:  sourceJobDependencies + `SELECT count(*) FROM provider_reconcile_intents pr JOIN jobs j ON j.job_id=pr.job_id WHERE pr.state IN ('pending','executing') AND (json_extract(j.scope,'$.target.document_id')=? OR json_extract(j.scope,'$.target.version_id') IN (SELECT version_id FROM document_versions WHERE document_id=?) OR j.job_id IN (SELECT job_id FROM source_job_contexts WHERE version_id IN (SELECT version_id FROM document_versions WHERE document_id=?)))`,
			args:   []any{documentID, documentID, documentID},
		},
		{
			reason: "active_document_job",
			query:  sourceJobDependencies + `SELECT count(*) FROM jobs WHERE state NOT IN ('completed','failed','cancelled') AND (job_id IN (SELECT job_id FROM derived_work WHERE version_id IN (SELECT version_id FROM document_versions WHERE document_id=?)) OR job_id IN (SELECT job_id FROM import_intents WHERE json_extract(value,'$.DocumentID')=?) OR (kind IN ('generation','question','maintenance') AND (json_extract(scope,'$.target.document_id')=? OR json_extract(scope,'$.target.version_id') IN (SELECT version_id FROM document_versions WHERE document_id=?))) OR job_id IN (SELECT job_id FROM maintenance_intents WHERE json_extract(value,'$.document_id')=? OR json_extract(value,'$.version_id') IN (SELECT version_id FROM document_versions WHERE document_id=?)) OR job_id IN (SELECT job_id FROM source_job_contexts WHERE version_id IN (SELECT version_id FROM document_versions WHERE document_id=?)) OR job_id IN (SELECT job_id FROM job_items WHERE state='running' AND (document_id=? OR version_id IN (SELECT version_id FROM document_versions WHERE document_id=?))))`,
			args:   []any{documentID, documentID, documentID, documentID, documentID, documentID, documentID, documentID, documentID},
		},
		{
			reason: "active_check_or_source_capture",
			query:  `SELECT (SELECT count(*) FROM check_intents WHERE state='open' AND (json_extract(canonical_target,'$.document_id')=? OR json_extract(canonical_target,'$.version_id') IN (SELECT version_id FROM document_versions WHERE document_id=?))) + (SELECT count(*) FROM source_captures WHERE state='capturing' AND (json_extract(requested_selection,'$.document_id')=? OR json_extract(requested_selection,'$.version_id') IN (SELECT version_id FROM document_versions WHERE document_id=?)))`,
			args:   []any{documentID, documentID, documentID, documentID},
		},
		{
			reason: "active_draft_or_authoring_work",
			query:  `SELECT (SELECT count(*) FROM drafts WHERE state IN ('preparing','ready') AND (document_id=? OR json_extract(value,'$.document_id')=? OR json_extract(value,'$.base_version_id') IN (SELECT version_id FROM document_versions WHERE document_id=?))) + (SELECT count(*) FROM authoring_works w WHERE (w.document_id=? OR json_extract(w.value,'$.document_id')=? OR json_extract(w.value,'$.base_version_id') IN (SELECT version_id FROM document_versions WHERE document_id=?)) AND (coalesce(json_extract(w.value,'$.released'),0)=0 OR coalesce(json_extract(w.value,'$.Installing'),'')!='' OR coalesce(json_extract(w.value,'$.Displaced'),'')!='' OR EXISTS(SELECT 1 FROM authoring_staging s WHERE s.work_id=w.work_id)))`,
			args:   []any{documentID, documentID, documentID, documentID, documentID, documentID},
		},
	}
	for _, c := range checks {
		var n int
		if err := t.tx.QueryRowContext(t.ctx, c.query, c.args...).Scan(&n); err != nil {
			return false, "", err
		}
		if n > 0 {
			return true, c.reason, nil
		}
	}
	return false, "", nil
}

func (t *writeTx) StartTimedTrashPurge(documentID string, expectedRevision int64, runJobID string, runGeneration int64, configRevision int64, initialCutoff, wallNow time.Time) (domain.PurgeIntent, bool, string, error) {
	eval, err := t.ConfirmedRetentionPolicy()
	if err != nil {
		return domain.PurgeIntent{}, false, "", err
	}
	if !eval.Authorized {
		return domain.PurgeIntent{}, false, eval.Reason, nil
	}
	dur, ok := parseRetentionDuration(eval.Policy.Trash)
	if !ok {
		return domain.PurgeIntent{}, false, "category_indefinite", nil
	}
	state, err := t.RetentionState()
	if err != nil {
		return domain.PurgeIntent{}, false, "", err
	}
	if state.ClockAnomalyPaused {
		return domain.PurgeIntent{}, false, "clock_anomaly_paused", nil
	}
	if runJobID != "" {
		rj, err := jobRow(t.ctx, t.tx, runJobID)
		if err != nil {
			return domain.PurgeIntent{}, false, "", err
		}
		if rj.CancelRequested || terminal(rj.State) || rj.State == "paused" || (runGeneration > 0 && rj.AttemptGeneration != runGeneration) {
			return domain.PurgeIntent{}, false, "run_cancelled_or_paused", nil
		}
	}
	doc, err := t.LifecycleDocument(documentID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.PurgeIntent{}, false, "document_not_found", nil
		}
		return domain.PurgeIntent{}, false, "", err
	}
	if doc.Lifecycle != "trash" {
		return domain.PurgeIntent{}, false, "not_in_trash", nil
	}
	if doc.Revision != expectedRevision {
		return domain.PurgeIntent{}, false, "document_revision_changed", nil
	}
	if doc.TrashedAt == nil || *doc.TrashedAt == "" {
		return domain.PurgeIntent{}, false, "missing_timestamp", nil
	}
	trashedAt, err := time.Parse(time.RFC3339Nano, *doc.TrashedAt)
	if err != nil {
		return domain.PurgeIntent{}, false, "invalid_timestamp", nil
	}
	trashedAt = trashedAt.UTC().Round(0)
	wallNow = wallNow.UTC().Round(0)
	if trashedAt.After(wallNow) {
		return domain.PurgeIntent{}, false, "future_timestamp", nil
	}
	liveCutoff := wallNow.Add(-dur)
	if trashedAt.After(liveCutoff) {
		if !initialCutoff.IsZero() && !trashedAt.After(initialCutoff.UTC().Round(0)) {
			return domain.PurgeIntent{}, false, "duration_lengthened_ineligible", nil
		}
		return domain.PurgeIntent{}, false, "within_retention_window", nil
	}
	blocked, reason, err := t.TrashPurgeBlocked(documentID)
	if err != nil {
		return domain.PurgeIntent{}, false, "", err
	}
	if blocked {
		return domain.PurgeIntent{}, false, reason, nil
	}
	scope, err := t.Scope(doc.ProjectID)
	if err != nil {
		return domain.PurgeIntent{}, false, "", err
	}
	// One-row CAS transition: assert RowsAffected() == 1.
	res, err := t.tx.ExecContext(t.ctx, `UPDATE documents SET lifecycle='purged',title='',latest_version_id=NULL,revision=revision+1,trash_generation=trash_generation+1 WHERE document_id=? AND lifecycle='trash' AND revision=?`, documentID, expectedRevision)
	if err != nil {
		return domain.PurgeIntent{}, false, "", err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return domain.PurgeIntent{}, false, "", err
	}
	if affected != 1 {
		return domain.PurgeIntent{}, false, "document_revision_changed", nil
	}
	// Share CommitLifecycle's exact document job cancellation and scan fencing primitive.
	if err := t.cancelDocumentWork(documentID, "purged"); err != nil {
		return domain.PurgeIntent{}, false, "", err
	}

	planID, err := service.NewID()
	if err != nil {
		return domain.PurgeIntent{}, false, "", err
	}
	childJobID, err := service.NewID()
	if err != nil {
		return domain.PurgeIntent{}, false, "", err
	}
	stamp := wallNow.Format(time.RFC3339Nano)
	nextRev := expectedRevision + 1
	lres := domain.LifecycleResult{
		PlanID:            planID,
		DocumentID:        documentID,
		Lifecycle:         "purged",
		PreviousLifecycle: doc.PreviousLifecycle,
		TrashedAt:         doc.TrashedAt,
		Revision:          nextRev,
		Changed:           true,
		JobID:             childJobID,
		JobURL:            "/api/v1/jobs/" + childJobID,
	}
	plan := domain.LifecyclePlan{
		ID:                  planID,
		OwnerID:             eval.OwnerPrincipalID,
		DocumentID:          documentID,
		Operation:           "purge",
		State:               "committed",
		From:                "trash",
		To:                  "purged",
		ExpectedRevision:    expectedRevision,
		ConfigRevision:      eval.ConfigRevision,
		PermissionsRevision: scope.Project.PermissionsRevision,
		ExpiresAt:           stamp,
		Impact:              map[string]int{},
		Result:              &lres,
		Digest:              "timed_retention",
		Origin:              "timed_retention",
		RetentionRunID:      runJobID,
	}
	if err := t.PutLifecyclePlan(plan, nil); err != nil {
		return domain.PurgeIntent{}, false, "", err
	}
	// Share StartPurge's exact job, purge_intents and permanent purged_versions reservation primitive.
	intent, err := t.startPurgeIntent(plan, lres, stamp)
	if err != nil {
		return domain.PurgeIntent{}, false, "", err
	}
	if err := t.appendEvent("document", documentID, "document.lifecycle_changed", nextRev, jsonBytes(map[string]any{"actor_session": "timed_retention", "plan_id": planID, "action": "purge", "from": "trash", "to": "purged", "retention_run_id": runJobID})); err != nil {
		return domain.PurgeIntent{}, false, "", err
	}
	var auditRunID *string
	if runJobID != "" {
		auditRunID = &runJobID
	}
	if err := t.AppendRetentionAudit(domain.RetentionAuditEntry{
		JobID:             auditRunID,
		RunConfigRevision: eval.ConfigRevision,
		Category:          "trash",
		TargetKind:        "document",
		TargetID:          documentID,
		Outcome:           "purged",
		Reason:            "timed_trash_purge_admitted",
		Detail:            jsonBytes(map[string]any{"purge_job_id": childJobID, "plan_id": planID, "document_revision": nextRev}),
		CreatedAt:         stamp,
	}); err != nil {
		return domain.PurgeIntent{}, false, "", err
	}
	return intent, true, "", nil
}

// TrimCompletedRetentionRunDetail trims ONLY producer-owned transient pagination
// and batch-trace keys (stage_cursor, batch_trace) inside retention_runs.cursor_json
// of settled terminal retention sweeps, preserving all unknown/preexisting keys by default.
func (t *writeTx) TrimCompletedRetentionRunDetail(cutoff, wallNow time.Time, limit int) ([]string, error) {
	cutoff = cutoff.UTC().Round(0)
	wallNow = wallNow.UTC().Round(0)
	rows, err := t.tx.QueryContext(t.ctx, `SELECT r.job_id,r.cursor_json,j.finished_at FROM retention_runs r JOIN jobs j ON j.job_id=r.job_id WHERE j.kind='lifecycle' AND j.state IN ('completed','failed','cancelled') AND j.finished_at IS NOT NULL AND j.finished_at!='' AND NOT EXISTS(SELECT 1 FROM resource_revisions h WHERE h.resource_kind='restore_job_hold' AND h.resource_id=j.job_id) AND NOT EXISTS(SELECT 1 FROM object_pins p WHERE p.owner_kind='job' AND p.owner_id=j.job_id) AND (json_type(r.cursor_json,'$.stage_cursor') IS NOT NULL OR json_type(r.cursor_json,'$.batch_trace') IS NOT NULL) ORDER BY j.finished_at ASC, r.job_id ASC LIMIT ?`, batch(limit))
	if err != nil {
		return nil, err
	}
	type candidate struct {
		jobID      string
		cursorRaw  []byte
		finishedAt string
	}
	var list []candidate
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.jobID, &c.cursorRaw, &c.finishedAt); err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	trimmed := []string{}
	now := wallNow.Format(time.RFC3339Nano)
	for _, c := range list {
		fin, err := time.Parse(time.RFC3339Nano, c.finishedAt)
		if err != nil {
			continue
		}
		fin = fin.UTC().Round(0)
		if fin.After(wallNow) || fin.After(cutoff) {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal(c.cursorRaw, &obj); err != nil || obj == nil {
			continue
		}
		_, hasStageCursor := obj["stage_cursor"]
		_, hasBatchTrace := obj["batch_trace"]
		if !hasStageCursor && !hasBatchTrace {
			continue
		}
		delete(obj, "stage_cursor")
		delete(obj, "batch_trace")
		obj["detail_trimmed"] = true
		updated, err := json.Marshal(obj)
		if err != nil {
			return nil, err
		}
		if err := t.exec(`UPDATE retention_runs SET cursor_json=?,updated_at=? WHERE job_id=?`, updated, now, c.jobID); err != nil {
			return nil, err
		}
		trimmed = append(trimmed, c.jobID)
	}
	return trimmed, nil
}

// TrimDiagnosticEventsPrefix deletes ONLY a strictly contiguous prefix of aged
// events per epoch, stopping at the first NULL/invalid/future/ineligible row and
// always retaining at least the head sequence of the current stream_epoch.
func (t *writeTx) TrimDiagnosticEventsPrefix(cutoff, wallNow time.Time, limit int) (int64, int64, error) {
	cutoff = cutoff.UTC().Round(0)
	wallNow = wallNow.UTC().Round(0)
	lib, err := t.Library()
	if err != nil {
		return 0, 0, err
	}
	var currentMaxSeq int64
	if err := t.tx.QueryRowContext(t.ctx, `SELECT coalesce(max(sequence),0) FROM events WHERE stream_epoch=?`, lib.StreamEpoch).Scan(&currentMaxSeq); err != nil {
		return 0, 0, err
	}
	// List distinct epochs ordered by oldest sequence first.
	epochRows, err := t.tx.QueryContext(t.ctx, `SELECT stream_epoch FROM events GROUP BY stream_epoch ORDER BY min(sequence) ASC`)
	if err != nil {
		return 0, 0, err
	}
	var epochs []string
	for epochRows.Next() {
		var ep string
		if err := epochRows.Scan(&ep); err != nil {
			epochRows.Close()
			return 0, 0, err
		}
		epochs = append(epochs, ep)
	}
	if err := epochRows.Err(); err != nil {
		epochRows.Close()
		return 0, 0, err
	}
	epochRows.Close()

	var totalDeleted int64
	var lastDeletedSeq int64
	remaining := batch(limit)
	for _, ep := range epochs {
		if remaining <= 0 {
			break
		}
		rows, err := t.tx.QueryContext(t.ctx, `SELECT sequence,created_at FROM events WHERE stream_epoch=? ORDER BY sequence ASC LIMIT ?`, ep, remaining)
		if err != nil {
			return totalDeleted, lastDeletedSeq, err
		}
		var maxEligibleSeq int64
		var eligibleCount int64
		for rows.Next() {
			var seq int64
			var created sql.NullString
			if err := rows.Scan(&seq, &created); err != nil {
				rows.Close()
				return totalDeleted, lastDeletedSeq, err
			}
			if ep == lib.StreamEpoch && seq >= currentMaxSeq {
				break
			}
			if !created.Valid || created.String == "" {
				break
			}
			ts, err := time.Parse(time.RFC3339Nano, created.String)
			if err != nil {
				break
			}
			ts = ts.UTC().Round(0)
			if ts.After(wallNow) || ts.After(cutoff) {
				break
			}
			maxEligibleSeq = seq
			eligibleCount++
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return totalDeleted, lastDeletedSeq, err
		}
		rows.Close()
		if eligibleCount > 0 {
			res, err := t.tx.ExecContext(t.ctx, `DELETE FROM events WHERE stream_epoch=? AND sequence<=?`, ep, maxEligibleSeq)
			if err != nil {
				return totalDeleted, lastDeletedSeq, err
			}
			n, _ := res.RowsAffected()
			totalDeleted += n
			lastDeletedSeq = maxEligibleSeq
			remaining -= int(n)
		}
	}
	return totalDeleted, lastDeletedSeq, nil
}

func (t *writeTx) latestRetentionAuditByCategory() (map[string]bool, error) {
	latestByCat := map[string]bool{}
	catRows, err := t.tx.QueryContext(t.ctx, `SELECT category,audit_id FROM (SELECT category,audit_id,row_number() OVER (PARTITION BY category ORDER BY created_at DESC, audit_id DESC) AS rn FROM retention_audit) WHERE rn=1`)
	if err != nil {
		return nil, err
	}
	defer catRows.Close()
	for catRows.Next() {
		var cat, aid string
		if err := catRows.Scan(&cat, &aid); err != nil {
			return nil, err
		}
		latestByCat[aid] = true
	}
	return latestByCat, catRows.Err()
}

// classifyRetentionAuditRow is the single shared disposition policy used by both
// TrimRetentionAudit and CountRetentionEligibility so eligibility counts and
// actual diagnostic audit trimming never drift.
func classifyRetentionAuditRow(aid, cat string, jid sql.NullString, created string, state domain.RetentionState, latestByCat map[string]bool, diagFinite bool, diagDur time.Duration, wallNow time.Time) (string, string) {
	if !diagFinite {
		return "ineligible", "category_indefinite"
	}
	if latestByCat[aid] {
		return "protected", "latest_category_audit"
	}
	if state.LastRunJobID != "" && jid.Valid && jid.String == state.LastRunJobID {
		return "protected", "last_run_audit"
	}
	if state.ClockAnomalyPaused && cat == "clock" {
		return "protected", "clock_anomaly_audit"
	}
	if created == "" {
		return "ineligible", "missing_timestamp"
	}
	ts, err := time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return "ineligible", "invalid_timestamp"
	}
	ts = ts.UTC().Round(0)
	if ts.After(wallNow) {
		return "ineligible", "future_timestamp"
	}
	if wallNow.Sub(ts) < diagDur {
		return "ineligible", "within_retention_window"
	}
	return "eligible", ""
}

// TrimRetentionAudit trims aged retention_audit rows while always preserving
// last_run_job_id rows, active/unreconciled clock rows, and the latest row per category.
// Pagination advances past protected rows so protected rows cannot starve eligible rows.
func (t *writeTx) TrimRetentionAudit(cutoff, wallNow time.Time, limit int) (int64, error) {
	cutoff = cutoff.UTC().Round(0)
	wallNow = wallNow.UTC().Round(0)
	diagDur := wallNow.Sub(cutoff)
	state, err := t.RetentionState()
	if err != nil {
		return 0, err
	}
	latestByCat, err := t.latestRetentionAuditByCategory()
	if err != nil {
		return 0, err
	}

	target := batch(limit)
	var toDelete []string
	afterCreated, afterID := "", ""
	for len(toDelete) < target {
		rows, err := t.tx.QueryContext(t.ctx, `SELECT audit_id,job_id,category,created_at FROM retention_audit WHERE (?='' OR created_at>? OR (created_at=? AND audit_id>?)) ORDER BY created_at ASC, audit_id ASC LIMIT 128`, afterCreated, afterCreated, afterCreated, afterID)
		if err != nil {
			return 0, err
		}
		pageCount := 0
		for rows.Next() {
			pageCount++
			var aid, cat, created string
			var jid sql.NullString
			if err := rows.Scan(&aid, &jid, &cat, &created); err != nil {
				rows.Close()
				return 0, err
			}
			afterCreated, afterID = created, aid
			if len(toDelete) >= target {
				continue
			}
			disp, _ := classifyRetentionAuditRow(aid, cat, jid, created, state, latestByCat, true, diagDur, wallNow)
			if disp == "eligible" {
				toDelete = append(toDelete, aid)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return 0, err
		}
		rows.Close()
		if pageCount < 128 {
			break
		}
	}
	var deleted int64
	for _, aid := range toDelete {
		res, err := t.tx.ExecContext(t.ctx, `DELETE FROM retention_audit WHERE audit_id=?`, aid)
		if err != nil {
			return deleted, err
		}
		n, _ := res.RowsAffected()
		deleted += n
	}
	return deleted, nil
}

func (t *writeTx) CountRetentionEligibility(wallNow time.Time, policy domain.RetentionPolicy) (domain.RetentionEligibilityCounts, error) {
	wallNow = wallNow.UTC().Round(0)
	out := domain.RetentionEligibilityCounts{
		TrashReasons:       map[string]int{},
		BackupsReasons:     map[string]int{},
		DetailReasons:      map[string]int{},
		DiagnosticReasons:  map[string]int{},
		BackupsUnavailable: []domain.BackupRetirementSummary{},
	}

	// 1. Trash eligibility
	trashDur, trashFinite := parseRetentionDuration(policy.Trash)
	trashRows, err := t.tx.QueryContext(t.ctx, `SELECT document_id,trashed_at FROM documents WHERE lifecycle='trash' ORDER BY document_id`)
	if err != nil {
		return out, err
	}
	type trashRow struct {
		id        string
		trashedAt sql.NullString
	}
	var trashed []trashRow
	for trashRows.Next() {
		var tr trashRow
		if err := trashRows.Scan(&tr.id, &tr.trashedAt); err != nil {
			trashRows.Close()
			return out, err
		}
		trashed = append(trashed, tr)
	}
	if err := trashRows.Err(); err != nil {
		trashRows.Close()
		return out, err
	}
	trashRows.Close()
	for _, tr := range trashed {
		if !trashFinite {
			out.TrashIneligible++
			out.TrashReasons["category_indefinite"]++
			continue
		}
		if !tr.trashedAt.Valid || tr.trashedAt.String == "" {
			out.TrashIneligible++
			out.TrashReasons["missing_timestamp"]++
			continue
		}
		ts, err := time.Parse(time.RFC3339Nano, tr.trashedAt.String)
		if err != nil {
			out.TrashIneligible++
			out.TrashReasons["invalid_timestamp"]++
			continue
		}
		ts = ts.UTC().Round(0)
		if ts.After(wallNow) {
			out.TrashIneligible++
			out.TrashReasons["future_timestamp"]++
			continue
		}
		if wallNow.Sub(ts) < trashDur {
			out.TrashIneligible++
			out.TrashReasons["within_retention_window"]++
			continue
		}
		blocked, reason, err := t.TrashPurgeBlocked(tr.id)
		if err != nil {
			return out, err
		}
		if blocked {
			out.TrashProtected++
			out.TrashReasons[reason]++
			continue
		}
		out.TrashEligible++
	}

	// 2. Backups eligibility
	lib, err := t.Library()
	if err != nil {
		return out, err
	}
	auth, err := t.AuthState()
	if err != nil {
		return out, err
	}
	backupDur, backupFinite := parseRetentionDuration(policy.Backups)
	after := ""
	var ownedComplete []domain.CopySet
	for {
		sets, err := t.CopySets("backup", after, 64)
		if err != nil {
			return out, err
		}
		if len(sets) == 0 {
			break
		}
		for _, set := range sets {
			after = set.ID
			switch set.Stage {
			case "expiring", "retiring_custody":
				if set.Runtime == lib.RuntimeGeneration && set.LibraryID == lib.ID && set.OwnerID == auth.OwnerID {
					out.BackupsPending++
					out.BackupsReasons["committed_retirement_pending"]++
				}
			case "retirement_unavailable":
				reason := set.RetirementLastError
				if reason == "" {
					reason = "retirement_unavailable"
				}
				out.BackupsUnavailable = append(out.BackupsUnavailable, domain.BackupRetirementSummary{
					SetID:       set.ID,
					Stage:       set.Stage,
					Disposition: "reconciliation_required",
					Reason:      reason,
					CompletedAt: set.CompletedAt,
				})
				out.BackupsProtected++
				out.BackupsReasons[reason]++
			case "complete":
				if set.Runtime != lib.RuntimeGeneration || set.LibraryID != lib.ID || set.OwnerID != auth.OwnerID {
					out.BackupsProtected++
					out.BackupsReasons["foreign_or_restored_runtime"]++
					continue
				}
				ownedComplete = append(ownedComplete, set)
			case "expired":
			default:
				out.BackupsProtected++
				out.BackupsReasons["non_complete_backup"]++
			}
		}
	}
	sort.Slice(ownedComplete, func(i, j int) bool {
		if ownedComplete[i].CompletedAt != ownedComplete[j].CompletedAt {
			return ownedComplete[i].CompletedAt > ownedComplete[j].CompletedAt
		}
		return ownedComplete[i].ID > ownedComplete[j].ID
	})
	if !backupFinite {
		for range ownedComplete {
			out.BackupsIneligible++
			out.BackupsReasons["category_indefinite"]++
		}
	} else if len(ownedComplete) == 1 {
		out.BackupsProtected++
		out.BackupsReasons["last_verified_backup"]++
	} else if len(ownedComplete) > 1 {
		// Classify age-and-state candidacy before expensive disk custody checks,
		// reserving the newest owned complete backup as last_verified_backup when no
		// other owned complete backup is already ineligible/retained.
		ageEligibleIdx := make([]int, 0, len(ownedComplete))
		nonEligibleCount := 0
		for idx, set := range ownedComplete {
			ts, err := time.Parse(time.RFC3339Nano, set.CompletedAt)
			if err != nil {
				out.BackupsIneligible++
				out.BackupsReasons["missing_timestamp"]++
				nonEligibleCount++
				continue
			}
			ts = ts.UTC().Round(0)
			if ts.After(wallNow) {
				out.BackupsIneligible++
				out.BackupsReasons["future_timestamp"]++
				nonEligibleCount++
				continue
			}
			if wallNow.Sub(ts) < backupDur {
				out.BackupsIneligible++
				out.BackupsReasons["within_retention_window"]++
				nonEligibleCount++
				continue
			}
			ageEligibleIdx = append(ageEligibleIdx, idx)
		}
		if len(ageEligibleIdx) > 0 {
			if nonEligibleCount == 0 {
				// Reserve newest backup (index 0 in newest-first order) as fallback.
				out.BackupsProtected++
				out.BackupsReasons["last_verified_backup"]++
				out.BackupsEligible += len(ageEligibleIdx) - 1
			} else {
				out.BackupsEligible += len(ageEligibleIdx)
			}
		}
	}

	// 3. Completed job detail (retention_runs.cursor_json with stage_cursor/batch_trace)
	detailDur, detailFinite := parseRetentionDuration(policy.CompletedJobDetail)
	detRows, err := t.tx.QueryContext(t.ctx, `SELECT j.finished_at,EXISTS(SELECT 1 FROM resource_revisions h WHERE h.resource_kind='restore_job_hold' AND h.resource_id=j.job_id),EXISTS(SELECT 1 FROM object_pins p WHERE p.owner_kind='job' AND p.owner_id=j.job_id) FROM retention_runs r JOIN jobs j ON j.job_id=r.job_id WHERE j.kind='lifecycle' AND j.state IN ('completed','failed','cancelled') AND (json_type(r.cursor_json,'$.stage_cursor') IS NOT NULL OR json_type(r.cursor_json,'$.batch_trace') IS NOT NULL)`)
	if err != nil {
		return out, err
	}
	for detRows.Next() {
		var fin sql.NullString
		var held, pinned int
		if err := detRows.Scan(&fin, &held, &pinned); err != nil {
			detRows.Close()
			return out, err
		}
		if !detailFinite {
			out.DetailIneligible++
			out.DetailReasons["category_indefinite"]++
			continue
		}
		if held != 0 || pinned != 0 {
			out.DetailProtected++
			out.DetailReasons["held_or_pinned"]++
			continue
		}
		if !fin.Valid || fin.String == "" {
			out.DetailIneligible++
			out.DetailReasons["missing_timestamp"]++
			continue
		}
		ts, err := time.Parse(time.RFC3339Nano, fin.String)
		if err != nil {
			out.DetailIneligible++
			out.DetailReasons["invalid_timestamp"]++
			continue
		}
		ts = ts.UTC().Round(0)
		if ts.After(wallNow) {
			out.DetailIneligible++
			out.DetailReasons["future_timestamp"]++
			continue
		}
		if wallNow.Sub(ts) < detailDur {
			out.DetailIneligible++
			out.DetailReasons["within_retention_window"]++
			continue
		}
		out.DetailEligible++
	}
	if err := detRows.Err(); err != nil {
		detRows.Close()
		return out, err
	}
	detRows.Close()

	// 4. Diagnostic data (contiguous events prefix + trimmable retention_audit)
	diagDur, diagFinite := parseRetentionDuration(policy.DiagnosticData)
	var cockpitTotal int
	if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM cockpit_request_audit`).Scan(&cockpitTotal); err != nil {
		return out, err
	}
	if !diagFinite {
		out.DiagnosticIneligible += cockpitTotal
		if cockpitTotal > 0 {
			out.DiagnosticReasons["category_indefinite"] += cockpitTotal
		}
	} else {
		var eligible, future int
		if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM cockpit_request_audit WHERE recorded_at_ms<=?`, wallNow.Add(-diagDur).UnixMilli()).Scan(&eligible); err != nil {
			return out, err
		}
		if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM cockpit_request_audit WHERE recorded_at_ms>?`, wallNow.UnixMilli()).Scan(&future); err != nil {
			return out, err
		}
		within := cockpitTotal - eligible - future
		out.DiagnosticEligible += eligible
		out.DiagnosticIneligible += within + future
		if within > 0 {
			out.DiagnosticReasons["within_retention_window"] += within
		}
		if future > 0 {
			out.DiagnosticReasons["future_timestamp"] += future
		}
	}
	var currentMaxSeq int64
	if err := t.tx.QueryRowContext(t.ctx, `SELECT coalesce(max(sequence),0) FROM events WHERE stream_epoch=?`, lib.StreamEpoch).Scan(&currentMaxSeq); err != nil {
		return out, err
	}
	evRows, err := t.tx.QueryContext(t.ctx, `SELECT stream_epoch,sequence,created_at FROM events ORDER BY stream_epoch,sequence ASC`)
	if err != nil {
		return out, err
	}
	stoppedEpoch := map[string]bool{}
	for evRows.Next() {
		var ep string
		var seq int64
		var created sql.NullString
		if err := evRows.Scan(&ep, &seq, &created); err != nil {
			evRows.Close()
			return out, err
		}
		if !diagFinite {
			out.DiagnosticIneligible++
			out.DiagnosticReasons["category_indefinite"]++
			continue
		}
		if ep == lib.StreamEpoch && seq >= currentMaxSeq {
			out.DiagnosticProtected++
			out.DiagnosticReasons["event_stream_head"]++
			stoppedEpoch[ep] = true
			continue
		}
		if stoppedEpoch[ep] {
			out.DiagnosticIneligible++
			out.DiagnosticReasons["after_ineligible_prefix"]++
			continue
		}
		if !created.Valid || created.String == "" {
			out.DiagnosticIneligible++
			out.DiagnosticReasons["missing_timestamp"]++
			stoppedEpoch[ep] = true
			continue
		}
		ts, err := time.Parse(time.RFC3339Nano, created.String)
		if err != nil {
			out.DiagnosticIneligible++
			out.DiagnosticReasons["invalid_timestamp"]++
			stoppedEpoch[ep] = true
			continue
		}
		ts = ts.UTC().Round(0)
		if ts.After(wallNow) {
			out.DiagnosticIneligible++
			out.DiagnosticReasons["future_timestamp"]++
			stoppedEpoch[ep] = true
			continue
		}
		if wallNow.Sub(ts) < diagDur {
			out.DiagnosticIneligible++
			out.DiagnosticReasons["within_retention_window"]++
			stoppedEpoch[ep] = true
			continue
		}
		out.DiagnosticEligible++
	}
	if err := evRows.Err(); err != nil {
		evRows.Close()
		return out, err
	}
	evRows.Close()

	// Include retention_audit rows using the exact same disposition rules as TrimRetentionAudit.
	retState, err := t.RetentionState()
	if err != nil {
		return out, err
	}
	latestByCat, err := t.latestRetentionAuditByCategory()
	if err != nil {
		return out, err
	}
	audRows, err := t.tx.QueryContext(t.ctx, `SELECT audit_id,job_id,category,created_at FROM retention_audit ORDER BY created_at ASC, audit_id ASC`)
	if err != nil {
		return out, err
	}
	for audRows.Next() {
		var aid, cat, created string
		var jid sql.NullString
		if err := audRows.Scan(&aid, &jid, &cat, &created); err != nil {
			audRows.Close()
			return out, err
		}
		disp, reason := classifyRetentionAuditRow(aid, cat, jid, created, retState, latestByCat, diagFinite, diagDur, wallNow)
		switch disp {
		case "eligible":
			out.DiagnosticEligible++
		case "protected":
			out.DiagnosticProtected++
			if reason != "" {
				out.DiagnosticReasons[reason]++
			}
		default:
			out.DiagnosticIneligible++
			if reason != "" {
				out.DiagnosticReasons[reason]++
			}
		}
	}
	if err := audRows.Err(); err != nil {
		audRows.Close()
		return out, err
	}
	audRows.Close()

	return out, nil
}

func (t *writeTx) AuthoringWorksForProtectedTrees() ([]domain.ProtectedTreeDBRow, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT work_id,value FROM authoring_works ORDER BY work_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ProtectedTreeDBRow{}
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		var v struct {
			ProjectID      string `json:"project_id"`
			Status         string `json:"status"`
			Released       bool   `json:"released"`
			Installing     string `json:"installing"`
			Displaced      string `json:"displaced"`
			RetainedDir    string `json:"retained_dir"`
			ConflictReason string `json:"conflict_reason"`
			LeaseExpiresAt string `json:"lease_expires_at"`
		}
		if json.Unmarshal(raw, &v) != nil {
			continue
		}
		status := v.Status
		if status == "" && !v.Released {
			status = "open"
		}
		out = append(out, domain.ProtectedTreeDBRow{
			WorkID:         id,
			ProjectID:      v.ProjectID,
			Status:         status,
			Installing:     v.Installing,
			Displaced:      v.Displaced,
			RetainedDir:    v.RetainedDir,
			ConflictReason: v.ConflictReason,
			LeaseExpiresAt: v.LeaseExpiresAt,
		})
	}
	return out, rows.Err()
}
