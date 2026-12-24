package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"
	"time"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func jobRow(ctx context.Context, q rowReader, id string) (domain.Job, error) {
	j := domain.Job{ID: id}
	var permissions, result []byte
	err := q.QueryRowContext(ctx, "SELECT kind,state,attempt_generation,cancel_requested,coalesce(parent_id,''),coalesce(upload_id,''),error,scope,config_revision,permissions_revisions,coalesce(deadline,''),revision,result,context_refs FROM jobs WHERE job_id=?", id).Scan(&j.Kind, &j.State, &j.AttemptGeneration, &j.CancelRequested, &j.ParentID, &j.UploadID, &j.Error, &j.Scope, &j.ConfigRevision, &permissions, &j.Deadline, &j.Revision, &result, &j.ContextRefs)
	if err != nil {
		return j, notFound(err)
	}
	j.Result = result
	if err := json.Unmarshal(permissions, &j.Permissions); err != nil {
		return j, err
	}
	return j, nil
}

func populateProviderJobAttempts(ctx context.Context, q rowReader, j *domain.Job) error {
	summary := &domain.ProviderAttemptSummary{}
	err := q.QueryRowContext(ctx, `WITH facts AS (
 SELECT attempt_id,attempt_generation AS generation,state FROM provider_attempts WHERE job_id=?
 UNION ALL SELECT attempt_id,coalesce(json_extract(value,'$.attempt_generation'),0),state FROM provider_orphans WHERE json_extract(value,'$.job_id')=? OR attempt_id IN(SELECT prior_attempt_id FROM provider_linked_retry_authorizations WHERE job_id=? AND decision='reconcile_only')
 ), unique_facts AS(SELECT attempt_id,max(state IN ('dispatching','running','outcome_unknown')) AS unresolved FROM facts GROUP BY attempt_id)
 SELECT count(*),coalesce(sum(unresolved),0),coalesce((SELECT state FROM facts ORDER BY generation DESC,(state IN ('dispatching','running','outcome_unknown')) DESC LIMIT 1),''),(SELECT count(*) FROM provider_reconcile_intents WHERE job_id=?) FROM unique_facts`, j.ID, j.ID, j.ID, j.ID).Scan(&summary.Count, &summary.Unknown, &summary.LatestState, &summary.ReconciliationPending)
	if err != nil {
		return err
	}
	if summary.Unknown > 0 {
		summary.UnknownReason = "outcome_unknown"
	}
	j.ProviderAttempts = summary
	return nil
}

func job(ctx context.Context, q rowReader, id string) (domain.Job, error) {
	j, err := jobRow(ctx, q, id)
	if err != nil {
		return j, err
	}
	if domain.ProviderJob(j.Kind) {
		if err := populateProviderJobAttempts(ctx, q, &j); err != nil {
			return j, err
		}
	} else if j.Kind == "scan" {
		summary := &domain.ProviderAttemptSummary{}
		err = q.QueryRowContext(ctx, `WITH child_jobs AS (
 SELECT j.job_id,j.revision,j.rowid AS child_seq FROM jobs j WHERE (j.kind='maintenance' AND (j.parent_id=? OR EXISTS(SELECT 1 FROM maintenance_intents mi WHERE mi.job_id=j.job_id AND mi.scan_job_id=?))) OR (j.kind='generation' AND EXISTS(SELECT 1 FROM finding_generations fg WHERE fg.job_id=j.job_id AND fg.scan_job_id=? AND fg.admission_kind='scan_policy'))
 ), facts AS (
 SELECT a.attempt_id,a.attempt_generation AS generation,a.state,c.revision AS child_rev,c.child_seq,c.job_id AS child_id,a.rowid AS seq FROM provider_attempts a JOIN child_jobs c ON c.job_id=a.job_id
 UNION ALL SELECT a.attempt_id,a.attempt_generation AS generation,a.state,0 AS child_rev,0 AS child_seq,a.job_id AS child_id,a.rowid AS seq FROM provider_attempts a WHERE a.job_id=?
 UNION ALL SELECT o.attempt_id,coalesce(json_extract(o.value,'$.attempt_generation'),0),o.state,coalesce(c.revision,0),coalesce(c.child_seq,0),coalesce(c.job_id,coalesce(json_extract(o.value,'$.job_id'),'')),0 FROM provider_orphans o LEFT JOIN child_jobs c ON c.job_id=json_extract(o.value,'$.job_id') WHERE json_extract(o.value,'$.job_id') IN (SELECT job_id FROM child_jobs) OR json_extract(o.value,'$.job_id')=? OR o.attempt_id IN(SELECT prior_attempt_id FROM provider_linked_retry_authorizations WHERE job_id IN (SELECT job_id FROM child_jobs) AND decision='reconcile_only')
 ), unique_facts AS(SELECT attempt_id,max(state IN ('dispatching','running','outcome_unknown')) AS unresolved FROM facts GROUP BY attempt_id),
 retained_gen_jobs AS (
 SELECT j.job_id FROM jobs j WHERE j.kind='generation' AND j.parent_id=? AND j.state IN ('completed','failed','cancelled') AND NOT EXISTS(SELECT 1 FROM finding_generations fg WHERE fg.job_id=j.job_id)
 ), retained_gen_facts AS (
 SELECT a.attempt_id,CASE WHEN a.state IN ('result_saved','failed','cancelled') THEN 0 ELSE 1 END AS unresolved FROM provider_attempts a JOIN retained_gen_jobs r ON r.job_id=a.job_id
 UNION ALL SELECT o.attempt_id,CASE WHEN o.state IN ('result_saved','failed','cancelled') AND coalesce(json_type(o.value,'$.conflicting_prior_fact'),'')!='object' AND coalesce(json_extract(o.value,'$.conflict'),'')='' THEN 0 ELSE 1 END AS unresolved FROM provider_orphans o WHERE json_extract(o.value,'$.job_id') IN (SELECT job_id FROM retained_gen_jobs) OR o.attempt_id IN(SELECT prior_attempt_id FROM provider_linked_retry_authorizations WHERE job_id IN (SELECT job_id FROM retained_gen_jobs) AND decision='reconcile_only')
 ), retained_gen_settled AS (
 SELECT attempt_id FROM retained_gen_facts WHERE attempt_id NOT IN (SELECT attempt_id FROM unique_facts) GROUP BY attempt_id HAVING max(unresolved)=0
 )
 SELECT count(*)+(SELECT count(*) FROM retained_gen_settled),coalesce(sum(unresolved),0),coalesce((SELECT state FROM facts ORDER BY (state IN ('dispatching','running','outcome_unknown')) DESC,(state='result_saved') DESC,child_rev DESC,child_seq DESC,child_id DESC,generation DESC,seq DESC LIMIT 1),''),(SELECT count(*) FROM provider_reconcile_intents WHERE job_id IN (SELECT job_id FROM child_jobs) OR job_id=?) FROM unique_facts`, id, id, id, id, id, id, id).Scan(&summary.Count, &summary.Unknown, &summary.LatestState, &summary.ReconciliationPending)
		if err != nil {
			return j, err
		}
		if summary.Count > 0 || summary.Unknown > 0 || summary.ReconciliationPending > 0 {
			if summary.Unknown > 0 {
				summary.UnknownReason = "outcome_unknown"
			}
			j.ProviderAttempts = summary
		}
	}
	return j, nil
}
func (s *Store) Job(ctx context.Context, id string) (domain.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return domain.Job{}, errors.New("store closed")
	}
	return job(ctx, s.db, id)
}
func (t *writeTx) CreateJob(j domain.Job) error {
	switch j.Kind {
	case "local_authoring", "upload_seal", "import", "lifecycle", "backup", "export", "restore", "derived_index", "generation", "question", "scan", "maintenance":
	default:
		return errors.New("local job kind not implemented")
	}
	if j.AttemptGeneration == 0 {
		j.AttemptGeneration = 1
	}
	if j.State == "" {
		j.State = "queued"
	}
	if j.State != "queued" || j.CancelRequested {
		return domain.ErrTransition
	}
	if j.Scope == nil {
		j.Scope = []byte(`{}`)
	}
	if j.Permissions == nil {
		j.Permissions = map[string]int64{}
	}
	if j.ConfigRevision == 0 {
		if err := t.tx.QueryRowContext(t.ctx, "SELECT max(config_revision) FROM config_revisions").Scan(&j.ConfigRevision); err != nil {
			return err
		}
	}
	if err := t.exec("INSERT INTO jobs(job_id,kind,state,attempt_generation,cancel_requested,parent_id,upload_id,error,scope,config_revision,permissions_revisions,deadline,context_refs) VALUES(?,?,?,?,0,?,?,?,?,?,?,?,?)", j.ID, j.Kind, j.State, j.AttemptGeneration, nullable(j.ParentID), nullable(j.UploadID), j.Error, j.Scope, j.ConfigRevision, jsonBytes(j.Permissions), nullable(j.Deadline), string(jsonBytes(j.ContextRefs.Array()))); err != nil {
		return err
	}
	return t.jobUpdated(j.ID)
}
func (t *writeTx) ClaimJob(id string) (domain.Job, error) {
	j, err := jobRow(t.ctx, t.tx, id)
	if err != nil {
		return j, err
	}
	if domain.ProviderJob(j.Kind) {
		if err := populateProviderJobAttempts(t.ctx, t.tx, &j); err != nil {
			return j, err
		}
	}
	if j.State != "queued" || j.CancelRequested {
		return j, domain.ErrTransition
	}
	j.AttemptGeneration++
	j.State = "running"
	j.Revision++
	if err := t.exec("UPDATE jobs SET state='running',attempt_generation=?,revision=revision+1 WHERE job_id=?", j.AttemptGeneration, id); err != nil {
		return j, err
	}
	if j.Kind == "scan" {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		if err := t.exec("UPDATE scan_runs SET started_at=CASE WHEN (coalesce(json_extract(report,'$.budget_exhausted'),0)!=0 AND coalesce(json_extract(report,'$.semantic.reason'),'')='run_budget_exhausted') OR EXISTS(SELECT 1 FROM resource_revisions si WHERE si.resource_kind='scan_stop_intent' AND si.resource_id=scan_runs.job_id) THEN started_at ELSE coalesce(started_at,?) END,updated_at=? WHERE job_id=?", now, now, id); err != nil {
			return j, err
		}
	}
	return j, t.jobUpdated(id)
}
func terminal(state string) bool {
	return state == "completed" || state == "failed" || state == "cancelled"
}
func (t *writeTx) CancelJob(id string) (domain.Job, error) {
	jRow, err := jobRow(t.ctx, t.tx, id)
	if err != nil {
		return jRow, err
	}
	if jRow.Kind == "scan" {
		run, rErr := t.ScanRun(id)
		if rErr != nil && !errors.Is(rErr, domain.ErrNotFound) {
			return jRow, rErr
		}
		var stopFenced bool
		if rErr == nil && app.IsScheduledScanOrigin(run) {
			var stopErr error
			stopFenced, stopErr = app.IsScanStopFenced(t, id)
			if stopErr != nil {
				return jRow, stopErr
			}
		}
		isElapsedFenced := rErr == nil && app.IsScanDeadlineFenced(run)
		var hasActiveProviderWork bool
		if rErr == nil && !isElapsedFenced && !stopFenced && app.IsScheduledScanOrigin(run) && run.Stage != "complete" && (jRow.State == "running" || jRow.State == "interrupted" || jRow.State == "cancelling") {
			var pErr error
			hasActiveProviderWork, pErr = app.HasActiveOrUnresolvedScanProviderWork(t, id)
			if pErr != nil {
				return jRow, pErr
			}
		}
		isScheduledActive := rErr == nil && !isElapsedFenced && (stopFenced || hasActiveProviderWork)
		if isElapsedFenced || isScheduledActive {
			if terminal(jRow.State) || jRow.CancelRequested {
				if run.Stage != "complete" || stopFenced {
					return jRow, nil
				}
				return job(t.ctx, t.tx, id)
			}
			if err := t.exec(`DELETE FROM resource_revisions WHERE resource_kind='restore_job_hold' AND resource_id=?`, id); err != nil {
				return jRow, err
			}
			now := time.Now().UTC()
			nowStr := now.Format(time.RFC3339Nano)
			if isScheduledActive {
				cfg, cErr := t.Configuration()
				if cErr != nil {
					return jRow, cErr
				}
				run.ElapsedMs = app.FoldScanElapsedMs(run.ElapsedMs, run.StartedAt, now)
				run.StartedAt = nil
				run.UpdatedAt = nowStr
				if !stopFenced {
					if !strings.HasPrefix(run.EnumAfterPath, "deadline:") {
						run.EnumAfterPath = "deadline:children"
						run.EnumAfterRegion = ""
					}
					if err := app.PutScanStopIntent(t, id, domain.ScanStopIntent{
						Reason:          "cancelled",
						OwnerGeneration: jRow.AttemptGeneration + 1,
						Phase:           run.EnumAfterPath,
						Cursor:          run.EnumAfterRegion,
						ConfigRevision:  cfg.Revision,
						TriggeredAt:     nowStr,
					}); err != nil {
						return jRow, err
					}
				}
				if err := app.RecordScanPolicyAuditWithConfig(t, cfg, &run, "job_cancelled"); err != nil {
					return jRow, err
				}
				if err := t.UpdateScanRun(run); err != nil {
					return jRow, err
				}
			} else if run.StartedAt != nil && *run.StartedAt != "" {
				run.ElapsedMs = app.FoldScanElapsedMs(run.ElapsedMs, run.StartedAt, now)
				run.StartedAt = nil
				run.UpdatedAt = nowStr
				if err := t.UpdateScanRun(run); err != nil {
					return jRow, err
				}
			}
			jRow.CancelRequested = true
			jRow.AttemptGeneration++
			jRow.State = "cancelling"
			jRow.Error = ""
			jRow.Revision++
			if err := t.exec("UPDATE jobs SET state='cancelling',cancel_requested=1,attempt_generation=?,error='',revision=revision+1 WHERE job_id=?", jRow.AttemptGeneration, id); err != nil {
				return jRow, err
			}
			if run.Stage != "complete" && (run.EnumAfterPath == "deadline:settle:maint" || run.EnumAfterPath == "deadline:settle:gen" || run.EnumAfterPath == "deadline:orphans:release") {
				if err := t.ensureScanDeadlinePinMarker(id, run.EnumAfterPath, run.EnumAfterRegion); err != nil {
					return jRow, err
				}
			}
			if run.Stage == "complete" {
				if err := t.ConfirmStop(id, jRow.AttemptGeneration); err != nil {
					return jRow, err
				}
				if isScheduledActive {
					return jobRow(t.ctx, t.tx, id)
				}
				return job(t.ctx, t.tx, id)
			}
			return jRow, t.jobUpdated(id)
		}
	}
	j, err := job(t.ctx, t.tx, id)
	if err != nil {
		return j, err
	}
	isRetentionRun := false
	if j.Kind == "lifecycle" {
		if _, err := t.PurgeIntent(id); err == nil {
			return j, domain.ErrTransition
		} else if !errors.Is(err, domain.ErrNotFound) {
			return j, err
		}
		if _, err := t.RetentionRun(id); err == nil {
			isRetentionRun = true
		} else if !errors.Is(err, domain.ErrNotFound) {
			return j, err
		}
	}
	// The public cancel receipt and recovered-state normalization share this
	// writer transaction. Its bodyless outbox records the ordered revisions.
	if domain.ProviderJob(j.Kind) && j.State == "interrupted" {
		if err = t.ReconcileJob(id); err != nil {
			return j, err
		}
		j, err = job(t.ctx, t.tx, id)
		if err != nil {
			return j, err
		}
		if j.CancelRequested {
			if err = t.ConfirmStop(id, j.AttemptGeneration); err != nil {
				return j, err
			}
			return job(t.ctx, t.tx, id)
		}
	}
	if terminal(j.State) || j.CancelRequested {
		return j, nil
	}
	wasQueued := j.State == "queued" || ((j.Kind == "scan" || j.Kind == "derived_index" || isRetentionRun) && j.State == "paused")
	if isRetentionRun {
		if err := t.exec(`DELETE FROM resource_revisions WHERE resource_kind='restore_job_hold' AND resource_id=?`, id); err != nil {
			return j, err
		}
	}
	if j.Kind == "scan" {
		if err := t.exec(`DELETE FROM resource_revisions WHERE resource_kind='restore_job_hold' AND resource_id=?`, id); err != nil {
			return j, err
		}
		if err := t.settleScanOwnedRepairs(id); err != nil {
			return j, err
		}
	}
	prevState := j.State
	j.CancelRequested = true
	j.AttemptGeneration++
	j.State = "cancelling"
	j.Revision++
	if err := t.exec("UPDATE jobs SET state='cancelling',cancel_requested=1,attempt_generation=?,revision=revision+1 WHERE job_id=?", j.AttemptGeneration, id); err != nil {
		return j, err
	}
	if wasQueued || domain.ProviderJob(j.Kind) {
		if err := t.ConfirmStop(id, j.AttemptGeneration); err != nil {
			return j, err
		}
		return job(t.ctx, t.tx, id)
	}
	if j.Kind == "scan" {
		// Keep a running manager scan in 'cancelling' so WorkJobs continues
		// dispatching it to Worker.Process -> CancelManagerJob, and the running
		// goroutine owns ConfirmStop settlement (B1 R2).
		sr, srErr := t.ScanRun(id)
		isRunningManager := srErr == nil && sr.RequestedScope.RunKind == "manager" && prevState == "running"
		if !isRunningManager {
			updated, err := job(t.ctx, t.tx, id)
			if err != nil {
				return j, err
			}
			if updated.ProviderAttempts != nil && updated.ProviderAttempts.Unknown > 0 {
				if err := t.ConfirmStop(id, updated.AttemptGeneration); err != nil {
					return j, err
				}
				return job(t.ctx, t.tx, id)
			}
		}
	}
	return j, t.jobUpdated(id)
}
func (t *writeTx) ConfirmStop(id string, generation int64) error {
	jRow, err := jobRow(t.ctx, t.tx, id)
	if err != nil {
		return err
	}
	isRetentionRun := false
	if jRow.Kind == "lifecycle" {
		if _, rErr := t.RetentionRun(id); rErr == nil {
			isRetentionRun = true
		} else if !errors.Is(rErr, domain.ErrNotFound) {
			return rErr
		}
	}
	if jRow.AttemptGeneration != generation || !jRow.CancelRequested || (jRow.State != "cancelling" && jRow.State != "interrupted" && jRow.State != "cancelled" && !(domain.ProviderJob(jRow.Kind) && (jRow.State == "paused" || jRow.State == "reconciling")) && !((jRow.Kind == "scan" || jRow.Kind == "derived_index" || isRetentionRun) && jRow.State == "paused")) {
		return domain.ErrStaleWorker
	}
	if jRow.Kind == "scan" {
		run, rErr := t.ScanRun(id)
		if rErr != nil && !errors.Is(rErr, domain.ErrNotFound) {
			return rErr
		}
		var stopFenced bool
		if rErr == nil && app.IsScheduledScanOrigin(run) {
			var stopErr error
			stopFenced, stopErr = app.IsScanStopFenced(t, id)
			if stopErr != nil {
				return stopErr
			}
		}
		if rErr == nil && (app.IsScanDeadlineFenced(run) || stopFenced) {
			if run.Stage != "complete" {
				if jRow.State != "cancelling" {
					if err := t.exec("UPDATE jobs SET state='cancelling',error='',revision=revision+1 WHERE job_id=?", id); err != nil {
						return err
					}
					return t.jobUpdated(id)
				}
				return nil
			}
			if err := t.ClearScanDeadlineRevokeReason(id); err != nil {
				return err
			}
			if stopFenced {
				hasUnresolved, uErr := t.HasUnresolvedScanProviderWork(id)
				if uErr != nil {
					return uErr
				}
				if hasUnresolved {
					return t.PauseProviderJob(id, "outcome_unknown")
				}
				stopIntent, hasIntent, sErr := app.ScanStopIntent(t, id)
				if sErr != nil {
					return sErr
				}
				verifiedCleanup := hasIntent && stopIntent.Phase == "deadline:cleanup:verified" && !stopIntent.ChildCleanupPending
				if !verifiedCleanup {
					owed, oErr := t.scanHasOwedChildCleanup(id)
					if oErr != nil {
						return oErr
					}
					var parentPinCount int
					if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM object_pins WHERE owner_kind='job' AND owner_id=? LIMIT 65)`, id).Scan(&parentPinCount); err != nil {
						return err
					}
					if owed || parentPinCount > 64 {
						return t.FinalizeStoppedScanAfterReconcile(id, generation)
					}
				}
				if err := app.ClearScanStopIntent(t, id); err != nil {
					return err
				}
				targetState := "cancelled"
				if hasIntent && stopIntent.Reason == "authority_revoked" {
					targetState = "completed"
				}
				if jRow.State != targetState {
					if err := t.exec("UPDATE jobs SET state=?,error='',finished_at=?,revision=revision+1 WHERE job_id=?", targetState, t.nowStamp(), id); err != nil {
						return err
					}
					if err := t.jobUpdated(id); err != nil {
						return err
					}
				}
				if !verifiedCleanup {
					_, _, _, err := t.StepScanReleaseParentPins(id, "", 64)
					return err
				}
				return nil
			}
			j, err := job(t.ctx, t.tx, id)
			if err != nil {
				return err
			}
			if j.ProviderAttempts != nil && j.ProviderAttempts.Unknown > 0 {
				return t.PauseProviderJob(id, "outcome_unknown")
			}
			if err := app.ClearScanStopIntent(t, id); err != nil {
				return err
			}
			if j.State != "cancelled" {
				if err := t.exec("UPDATE jobs SET state='cancelled',error='',finished_at=?,revision=revision+1 WHERE job_id=?", t.nowStamp(), id); err != nil {
					return err
				}
				if err := t.jobUpdated(id); err != nil {
					return err
				}
			}
			return t.ReleaseOwnerPins("job", id)
		}
	}
	if domain.ProviderJob(jRow.Kind) {
		isTypedChild, _, stopIntent, sErr := t.isStopFencedScheduledScanChild(id)
		if sErr != nil {
			return sErr
		}
		if isTypedChild {
			hasUnresolved, uErr := t.childHasUnresolvedProviderWork(id)
			if uErr != nil {
				return uErr
			}
			if hasUnresolved {
				return t.PauseProviderJob(id, "outcome_unknown")
			}
			if err := t.exec(`UPDATE provider_attempts SET state='cancelled',reason='cancel_before_dispatch' WHERE job_id=? AND state='prepared' AND may_have_dispatched=0`, id); err != nil {
				return err
			}
			childErrReason := stopIntent.Reason
			if childErrReason == "" {
				childErrReason = "cancelled"
			}
			return t.PauseProviderJob(id, childErrReason)
		}
	}
	j, err := job(t.ctx, t.tx, id)
	if err != nil {
		return err
	}
	if domain.ProviderJob(j.Kind) {
		if j.ProviderAttempts != nil && j.ProviderAttempts.Unknown > 0 {
			return t.PauseProviderJob(id, "outcome_unknown")
		}
		attempts, e := t.providerJobEffects(id)
		if e != nil {
			return e
		}
		for _, a := range attempts {
			if a.State == "dispatching" || a.State == "running" || a.State == "outcome_unknown" {
				return t.PauseProviderJob(id, "outcome_unknown")
			}
			if a.State == "prepared" {
				if e = t.ObserveProviderAttempt(a.ID, "cancelled", "", "", "cancel_before_dispatch"); e != nil {
					return e
				}
			}
		}
	}
	if j.Kind == "scan" {
		if err := t.settleScanOwnedRepairs(id); err != nil {
			return err
		}
		j, err = job(t.ctx, t.tx, id)
		if err != nil {
			return err
		}
		var unresolvedChildren int
		if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM jobs j WHERE ((j.kind='maintenance' AND (j.parent_id=? OR EXISTS(SELECT 1 FROM maintenance_intents mi WHERE mi.job_id=j.job_id AND mi.scan_job_id=?))) OR (j.kind='generation' AND EXISTS(SELECT 1 FROM finding_generations fg WHERE fg.job_id=j.job_id AND fg.scan_job_id=? AND fg.admission_kind='scan_policy'))) AND j.state NOT IN ('completed','failed','cancelled')`, id, id, id).Scan(&unresolvedChildren); err != nil {
			return err
		}
		if (j.ProviderAttempts != nil && j.ProviderAttempts.Unknown > 0) || unresolvedChildren > 0 {
			return t.PauseProviderJob(id, "outcome_unknown")
		}
	}
	if j.State != "cancelled" {
		now := t.nowStamp()
		if err := t.exec("UPDATE jobs SET state='cancelled',finished_at=?,revision=revision+1 WHERE job_id=?", now, id); err != nil {
			return err
		}
		if isRetentionRun {
			if err := t.finalizeRetentionRunSlot(id, now); err != nil {
				return err
			}
		}
		if err := t.jobUpdated(id); err != nil {
			return err
		}
	} else if isRetentionRun {
		if err := t.finalizeRetentionRunSlot(id, t.nowStamp()); err != nil {
			return err
		}
	}
	if domain.ProviderJob(j.Kind) {
		if err := t.releaseProviderInputs(id); err != nil {
			return err
		}
	}
	if err := t.stoppedOwnership(j); err != nil {
		return err
	}
	if j.UploadID != "" {
		if err := t.exec("UPDATE uploads SET state='open' WHERE upload_id=? AND state='sealing' AND seal_job_id=?", j.UploadID, id); err != nil {
			return err
		}
		// Abandon releases staging only after stop is confirmed. Other consumer,
		// active read, backup and recovery ownership is deliberately untouched.
		return t.exec("DELETE FROM object_pins WHERE owner_kind='upload' AND owner_id=? AND EXISTS(SELECT 1 FROM uploads WHERE upload_id=? AND state='abandoned')", j.UploadID, j.UploadID)
	}
	return nil
}
func (t *writeTx) ReconcileJob(id string) error {
	j, err := jobRow(t.ctx, t.tx, id)
	if err != nil {
		return err
	}
	if j.State != "interrupted" {
		return domain.ErrTransition
	}
	if domain.ProviderJob(j.Kind) {
		if err = t.exec(`UPDATE jobs SET state='reconciling',revision=revision+1 WHERE job_id=?`, id); err != nil {
			return err
		}
		return t.jobUpdated(id)
	}
	if j.CancelRequested {
		return t.ConfirmStop(id, j.AttemptGeneration)
	}
	if err := t.exec("UPDATE jobs SET state='queued',revision=revision+1 WHERE job_id=?", id); err != nil {
		return err
	}
	return t.jobUpdated(id)
}
func (t *writeTx) RetryJob(id, newID string) (domain.Job, error) {
	old, err := job(t.ctx, t.tx, id)
	if err != nil {
		return domain.Job{}, err
	}
	if !terminal(old.State) || newID == id {
		return domain.Job{}, domain.ErrTransition
	}
	next := domain.Job{ID: newID, Kind: old.Kind, ParentID: id, UploadID: old.UploadID, Scope: old.Scope, ConfigRevision: old.ConfigRevision, Permissions: old.Permissions, Deadline: old.Deadline, State: "queued", AttemptGeneration: 1, Revision: 1}
	return next, t.CreateJob(next)
}
func (t *writeTx) FinishJob(id string, generation int64, failure string, apply func(app.WriteTx) error) error {
	j, err := jobRow(t.ctx, t.tx, id)
	if err != nil {
		return err
	}
	if j.State != "running" || j.CancelRequested || j.AttemptGeneration != generation {
		return domain.ErrStaleWorker
	}
	if failure != "" {
		j.Error = failure
		now := t.nowStamp()
		if err := t.exec("UPDATE jobs SET state='failed',error=?,finished_at=?,revision=revision+1 WHERE job_id=?", failure, now, id); err != nil {
			return err
		}
		if j.Kind == "lifecycle" {
			if err := t.finalizeRetentionRunSlot(id, now); err != nil {
				return err
			}
		}
		if j.UploadID != "" {
			if err := t.exec("UPDATE uploads SET state='open',error=? WHERE upload_id=? AND state='sealing' AND seal_job_id=?", failure, j.UploadID, id); err != nil {
				return err
			}
		}
		if err := t.stoppedOwnership(j); err != nil {
			return err
		}
		if domain.ProviderJob(j.Kind) {
			if err := t.releaseProviderInputs(id); err != nil {
				return err
			}
		}
		return t.jobUpdated(id)
	}
	if apply != nil {
		if err := apply(t); err != nil {
			return err
		}
	}
	if j.Kind == "derived_index" {
		if err := t.completeOwnerRepair(id); err != nil {
			return err
		}
	}
	now := t.nowStamp()
	if err := t.exec("UPDATE jobs SET state='completed',finished_at=?,revision=revision+1 WHERE job_id=?", now, id); err != nil {
		return err
	}
	if j.Kind == "lifecycle" {
		if err := t.finalizeRetentionRunSlot(id, now); err != nil {
			return err
		}
	}
	if domain.ProviderJob(j.Kind) {
		if err := t.releaseProviderInputs(id); err != nil {
			return err
		}
	}
	return t.jobUpdated(id)
}

func upload(ctx context.Context, q rowReader, id string) (domain.Upload, error) {
	u := domain.Upload{ID: id}
	var checkpoint []byte
	err := q.QueryRowContext(ctx, "SELECT principal_id,purpose,input_mode,selection_name,target,state,checkpoint,coalesce(seal_job_id,''),coalesce(sealed_content_set_id,''),error,coalesce(originating_device_id,''),created_at,updated_at,revision,coalesce(seal_operation_id,''),coalesce(sealed_object_hash,'') FROM uploads WHERE upload_id=?", id).Scan(&u.PrincipalID, &u.Purpose, &u.InputMode, &u.SelectionName, &u.Target, &u.State, &checkpoint, &u.SealJobID, &u.ContentSetID, &u.Error, &u.DeviceID, &u.CreatedAt, &u.UpdatedAt, &u.Revision, &u.SealOperationID, &u.ObjectHash)
	if err != nil {
		return u, notFound(err)
	}
	cp, err := app.ParseCheckpoint(checkpoint)
	u.Checkpoint = cp
	return u, err
}
func (s *Store) Upload(ctx context.Context, id string) (domain.Upload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return upload(ctx, s.db, id)
}
func (t *writeTx) CreateUpload(u domain.Upload) error {
	if err := app.ValidateCheckpoint(u.Checkpoint); err != nil {
		return err
	}
	if u.Checkpoint.Generation != 1 || u.Checkpoint.AcceptedBytes != "0" || u.Checkpoint.Complete || u.Checkpoint.InventorySHA256 != app.EmptyInventorySHA256 {
		return domain.ErrTransition
	}
	if (u.Purpose == "result" && u.InputMode != "directory" && u.InputMode != "archive" && u.InputMode != "file") || (u.Purpose != "result" && u.InputMode != "object") {
		return errors.New("invalid purpose/input_mode combination")
	}
	if u.State != "" && u.State != "open" {
		return domain.ErrTransition
	}
	if u.SealJobID != "" || u.ContentSetID != "" {
		return domain.ErrTransition
	}
	if len(u.Target) == 0 || u.PrincipalID == "" {
		return errors.New("upload principal and exact purpose/target required")
	}
	normalizedTarget, err := app.NormalizeTarget(u.Purpose, u.Target)
	if err != nil {
		return err
	}
	u.Target = normalizedTarget
	switch u.Purpose {
	case "result", "context", "body", "metadata":
	default:
		return errors.New("invalid upload purpose")
	}
	return t.exec("INSERT INTO uploads(upload_id,principal_id,purpose,input_mode,selection_name,target,state,checkpoint,seal_job_id,sealed_content_set_id,error,originating_device_id,created_at,updated_at) VALUES(?,?,?,?,?,?,'open',?,NULL,NULL,'',?,?,?)", u.ID, u.PrincipalID, u.Purpose, u.InputMode, u.SelectionName, u.Target, jsonBytes(u.Checkpoint), nullable(u.DeviceID), u.CreatedAt, u.UpdatedAt)
}
func (t *writeTx) RecordRange(r domain.UploadRange, expectedGeneration int64, inventory string) (domain.Checkpoint, error) {
	u, err := upload(t.ctx, t.tx, r.UploadID)
	if err != nil {
		return u.Checkpoint, err
	}
	if u.State != "open" || u.Checkpoint.Complete {
		return u.Checkpoint, domain.ErrTransition
	}
	if r.Offset < 0 || r.Size < 0 || r.Size > math.MaxInt64-r.Offset || !hashPattern.MatchString(inventory) {
		return u.Checkpoint, errors.New("invalid physical file range/digest")
	}
	var size int64
	var hash string
	err = t.tx.QueryRowContext(t.ctx, "SELECT byte_size,content_hash FROM upload_ranges WHERE upload_id=? AND relative_path=? AND range_offset=?", r.UploadID, r.Path, r.Offset).Scan(&size, &hash)
	if err == nil {
		if size != r.Size || hash != r.Hash {
			return u.Checkpoint, domain.ErrConflict
		}
		return u.Checkpoint, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return u.Checkpoint, err
	}
	if u.Checkpoint.Generation != expectedGeneration {
		return u.Checkpoint, domain.ErrPrecondition
	}
	var overlaps int
	if err := t.tx.QueryRowContext(t.ctx, "SELECT count(*) FROM upload_ranges WHERE upload_id=? AND relative_path=? AND range_offset<? AND range_offset+byte_size>?", r.UploadID, r.Path, r.Offset+r.Size, r.Offset).Scan(&overlaps); err != nil {
		return u.Checkpoint, err
	}
	if overlaps != 0 {
		return u.Checkpoint, domain.ErrConflict
	}
	obj, err := t.Object(r.Hash)
	if err != nil {
		return u.Checkpoint, err
	}
	if obj.Size != r.Size {
		return u.Checkpoint, domain.ErrConflict
	}
	if err := t.AcquirePin(domain.Pin{ID: fmt.Sprintf("upload:%s:%s:%d", r.UploadID, r.Path, r.Offset), Kind: "upload", OwnerID: r.UploadID, Hash: r.Hash}); err != nil {
		return u.Checkpoint, err
	}
	if err := t.exec("INSERT INTO upload_ranges VALUES(?,?,?,?,?)", r.UploadID, r.Path, r.Offset, r.Size, r.Hash); err != nil {
		return u.Checkpoint, err
	}
	count, _ := new(big.Int).SetString(u.Checkpoint.AcceptedBytes, 10)
	count.Add(count, big.NewInt(r.Size))
	u.Checkpoint.Generation++
	u.Checkpoint.AcceptedBytes = count.String()
	u.Checkpoint.InventorySHA256 = inventory
	return u.Checkpoint, t.exec("UPDATE uploads SET checkpoint=? WHERE upload_id=?", jsonBytes(u.Checkpoint), r.UploadID)
}
func (t *writeTx) CompleteCheckpoint(id string, expected int64, inventory string) (domain.Checkpoint, error) {
	u, err := upload(t.ctx, t.tx, id)
	if err != nil {
		return u.Checkpoint, err
	}
	if u.State != "open" {
		return u.Checkpoint, domain.ErrTransition
	}
	if u.Checkpoint.Generation != expected {
		return u.Checkpoint, domain.ErrPrecondition
	}
	if !hashPattern.MatchString(inventory) {
		return u.Checkpoint, errors.New("invalid inventory digest")
	}
	if !u.Checkpoint.Complete {
		u.Checkpoint.Generation++
	}
	u.Checkpoint.Complete = true
	u.Checkpoint.InventorySHA256 = inventory
	return u.Checkpoint, t.exec("UPDATE uploads SET checkpoint=? WHERE upload_id=?", jsonBytes(u.Checkpoint), id)
}
func (t *writeTx) CompleteUpload(id string, checkpoint domain.Checkpoint, jobID string) (domain.Response, error) {
	if err := app.ValidateCheckpoint(checkpoint); err != nil {
		return domain.Response{}, err
	}
	u, err := upload(t.ctx, t.tx, id)
	if err != nil {
		return domain.Response{}, err
	}
	if !checkpoint.Complete || u.Checkpoint != checkpoint || u.State == "abandoned" {
		return domain.Response{}, domain.ErrTransition
	}
	if u.State == "sealed" {
		return domain.Response{Status: 200, Body: jsonBytes(map[string]string{"upload_id": id, "content_set_id": u.ContentSetID})}, nil
	}
	if u.State == "open" {
		if err := t.CreateJob(domain.Job{ID: jobID, Kind: "upload_seal", UploadID: id, ParentID: u.SealJobID}); err != nil {
			return domain.Response{}, err
		}
		if err := t.exec("UPDATE uploads SET state='sealing',seal_job_id=?,error='' WHERE upload_id=?", jobID, id); err != nil {
			return domain.Response{}, err
		}
		u.SealJobID = jobID
	}
	return domain.Response{Status: 202, Body: jsonBytes(map[string]string{"upload_id": id, "job_id": u.SealJobID})}, nil
}
func (t *writeTx) FinishSeal(id string, generation int64, setID string) error {
	j, err := job(t.ctx, t.tx, id)
	if err != nil {
		return err
	}
	if j.Kind != "upload_seal" {
		return domain.ErrTransition
	}
	return t.FinishJob(id, generation, "", func(app.WriteTx) error {
		u, err := upload(t.ctx, t.tx, j.UploadID)
		if err != nil {
			return err
		}
		if u.State != "sealing" || u.SealJobID != id {
			return domain.ErrStaleWorker
		}
		var sealed bool
		if err := t.tx.QueryRowContext(t.ctx, "SELECT sealed FROM content_sets WHERE content_set_id=?", setID).Scan(&sealed); err != nil {
			return notFound(err)
		}
		if !sealed {
			return domain.ErrTransition
		}
		return t.exec("UPDATE uploads SET state='sealed',sealed_content_set_id=? WHERE upload_id=?", setID, j.UploadID)
	})
}
func (t *writeTx) AbandonUpload(id string) error {
	u, err := upload(t.ctx, t.tx, id)
	if err != nil {
		return err
	}
	if u.State == "abandoned" {
		return nil
	}
	if err := t.exec("UPDATE uploads SET state='abandoned' WHERE upload_id=?", id); err != nil {
		return err
	}
	if u.SealJobID != "" {
		j, err := t.CancelJob(u.SealJobID)
		if err != nil {
			return err
		}
		if !terminal(j.State) {
			return nil
		}
	}
	return t.exec("DELETE FROM object_pins WHERE owner_kind='upload' AND owner_id=?", id)
}
func (s *Store) Ranges(ctx context.Context, id, afterPath string, afterOffset int64, limit int) ([]domain.UploadRange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx, "SELECT upload_id,relative_path,range_offset,byte_size,content_hash FROM upload_ranges WHERE upload_id=? AND (relative_path>? COLLATE BINARY OR (relative_path=? AND range_offset>?)) ORDER BY relative_path COLLATE BINARY,range_offset LIMIT ?", id, afterPath, afterPath, afterOffset, batch(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.UploadRange{}
	for rows.Next() {
		var r domain.UploadRange
		if err := rows.Scan(&r.UploadID, &r.Path, &r.Offset, &r.Size, &r.Hash); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

func (t *writeTx) AdoptUploadObject(id, purpose string, target []byte, ref domain.Reference, pin string) error {
	u, err := upload(t.ctx, t.tx, id)
	if err != nil {
		return err
	}
	if u.State != "sealed" || u.Purpose != purpose {
		return domain.ErrTransition
	}
	normalized, err := app.NormalizeTarget(purpose, target)
	if err != nil {
		return err
	}
	if string(normalized) != string(u.Target) {
		return domain.ErrConflict
	}
	var count int
	if err := t.tx.QueryRowContext(t.ctx, "SELECT (SELECT count(*) FROM upload_ranges WHERE upload_id=? AND content_hash=?)+(SELECT count(*) FROM version_entries WHERE content_set_id=? AND content_hash=?)", id, ref.Hash, u.ContentSetID, ref.Hash).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		return domain.ErrConflict
	}
	return t.Adopt(ref, pin)
}

func (t *writeTx) jobUpdated(id string) error {
	j, err := jobRow(t.ctx, t.tx, id)
	if err != nil {
		return err
	}
	if err := t.captureTerminalMaintenanceSnapshot(j); err != nil {
		return err
	}
	return t.appendEvent("job", id, "job.updated", j.Revision, nil)
}
func (s *Store) recoverLocalJobs(ctx context.Context) error {
	const needs = "state IN ('running','cancelling','reconciling') OR (state='paused' AND cancel_requested=1)"
	var count int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM jobs WHERE "+needs).Scan(&count); err != nil {
		return err
	}
	var pending int
	if err := s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM provider_reconcile_intents WHERE state='executing')+(SELECT count(*) FROM provider_attempts WHERE state IN ('dispatching','running'))+(SELECT count(*) FROM job_items WHERE state='running')`).Scan(&pending); err != nil {
		return err
	}
	if count == 0 && pending == 0 {
		return nil
	}
	// Prepare already owns s.mu and the profile lock. Start the private SQL
	// transaction here rather than recursively acquiring Store.Write's mutex.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	t := &writeTx{tx: tx, ctx: ctx, clock: s.clock}
	if err := t.exec(`UPDATE provider_reconcile_intents SET state='pending',runtime_generation='' WHERE state='executing'`); err != nil {
		return err
	}
	if err := t.exec(`UPDATE provider_attempts SET restart_generation=(SELECT attempt_generation+1 FROM jobs WHERE jobs.job_id=provider_attempts.job_id) WHERE state IN ('result_saved','dispatching','running','outcome_unknown') AND (application_generation=(SELECT attempt_generation FROM jobs WHERE jobs.job_id=provider_attempts.job_id) OR restart_generation=(SELECT attempt_generation FROM jobs WHERE jobs.job_id=provider_attempts.job_id)) AND job_id IN(SELECT job_id FROM jobs WHERE ` + needs + `)`); err != nil {
		return err
	}
	if err := t.exec(`UPDATE provider_attempts SET state='outcome_unknown',reason='transport_unknown' WHERE state IN ('dispatching','running')`); err != nil {
		return err
	}
	if err := t.exec(`UPDATE job_items SET state='pending' WHERE state='running'`); err != nil {
		return err
	}
	if err := t.exec("INSERT INTO events(stream_epoch,resource_kind,resource_id,kind,revision,body,created_at) SELECT libraries.stream_epoch,'job',jobs.job_id,'job.updated',jobs.revision+1,NULL,? FROM jobs CROSS JOIN libraries WHERE libraries.singleton=1 AND ("+needs+")", t.nowStamp()); err != nil {
		return err
	}
	if err := t.exec("UPDATE jobs SET state='interrupted',attempt_generation=attempt_generation+1,revision=revision+1 WHERE " + needs); err != nil {
		return err
	}
	if err := s.boundary(BeforeCommit); err != nil {
		return err
	}
	return tx.Commit()
}

func (t *writeTx) stoppedOwnership(j domain.Job) error {
	switch j.Kind {
	case "backup", "export":
		// Failure finalization also calls stoppedOwnership. Preserve its precise
		// failed stage/error; only confirmed cancellation becomes interrupted.
		if !j.CancelRequested {
			return nil
		}
		var scope map[string]json.RawMessage
		if json.Unmarshal(j.Scope, &scope) != nil || scope == nil {
			return domain.ErrInvalidTarget
		}
		raw, declared := scope["copy_set_id"]
		var id string
		if declared && (json.Unmarshal(raw, &id) != nil || id == "") {
			return domain.ErrInvalidTarget
		}
		// Generic local ledger jobs predate the copy coordinator. Absence of a
		// declaration is unowned only when no set claims this job in reverse.
		var owners int
		var bound string
		if err := t.tx.QueryRowContext(t.ctx, "SELECT count(*),coalesce(min(set_id),'') FROM copy_sets WHERE job_id=?", j.ID).Scan(&owners, &bound); err != nil {
			return err
		}
		if owners > 1 || owners == 1 && (!declared || bound != id) {
			return domain.ErrInvalidTarget
		}
		if !declared {
			return nil
		}
		set, err := t.CopySet(id)
		if err != nil {
			return err
		}
		if set.ID != id || set.Kind != j.Kind || (set.JobID == j.ID) != (owners == 1) {
			return domain.ErrInvalidTarget
		}
		// A former linked job cannot touch its replacement. An already
		// interrupted set has no new progress/revision/event to record.
		if set.JobID == j.ID && set.Stage != "interrupted" && set.Stage != "complete" && set.Stage != "abandoned" && set.Stage != "expired" && set.Stage != "restored_paused" {
			set.Stage = "interrupted"
			// Capture barriers and copy pins remain until exact resume/abandon.
			return t.PutCopySet(set)
		}
		return nil
	case "derived_index":
		reason := j.Error
		if j.CancelRequested {
			reason = "cancelled"
		}
		if reason == "" {
			reason = "interrupted"
		}
		w, err := t.DerivedWork(j.ID)
		if err != nil {
			return err
		}
		if w.WorkKind == "references" {
			if err = t.FailReferences(j.ID); err != nil {
				return err
			}
			return t.ReferenceProgress(j.ID, "complete", w.AfterPath, 0, 0)
		}
		return t.FailSearch(j.ID, reason)
	case "import":
		if err := t.exec("DELETE FROM metadata_indexes WHERE job_id=?", j.ID); err != nil {
			return err
		}
	case "upload_seal":
		if err := t.DiscardContentSet(j.ID); err != nil {
			return err
		}
	case "scan":
		if err := t.settleScanOwnedRepairs(j.ID); err != nil {
			return err
		}
		itemState := "failed"
		reason := j.Error
		if j.CancelRequested {
			itemState = "cancelled"
			reason = "cancelled"
		}
		if reason == "" {
			reason = itemState
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		if err := t.exec(`UPDATE job_items SET state=?,reason=?,stage='complete',updated_at=? WHERE job_id=? AND state IN ('pending','running')`, itemState, reason, now, j.ID); err != nil {
			return err
		}
		if err := t.finalizeUnmaterializedScanUnits(j.ID, itemState, reason, now); err != nil {
			return err
		}
	default:
		return nil
	}
	if err := t.ReleaseOwnerPins("job", j.ID); err != nil {
		return err
	}
	if j.UploadID != "" {
		return t.ReclaimAbandonedUpload(j.UploadID)
	}
	return nil
}

func (t *writeTx) settleScanOwnedRepairs(scanJobID string) error {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT DISTINCT repair_job_id FROM job_items WHERE job_id=? AND repair_job_id!='' UNION SELECT job_id FROM jobs WHERE parent_id=? AND kind IN ('maintenance','generation') ORDER BY 1`, scanJobID, scanJobID)
	if err != nil {
		return err
	}
	childIDs := []string{}
	for rows.Next() {
		var cid string
		if err := rows.Scan(&cid); err != nil {
			rows.Close()
			return err
		}
		childIDs = append(childIDs, cid)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, cid := range childIDs {
		if err := t.exec(`DELETE FROM resource_revisions WHERE resource_kind='restore_job_hold' AND resource_id=?`, cid); err != nil {
			return err
		}
		child, e := job(t.ctx, t.tx, cid)
		if errors.Is(e, domain.ErrNotFound) {
			continue
		}
		if e != nil {
			return e
		}
		if !terminal(child.State) {
			if !child.CancelRequested {
				child, e = t.CancelJob(cid)
				if e != nil {
					return e
				}
			}
			if !terminal(child.State) && !domain.ProviderJob(child.Kind) {
				if e = t.ConfirmStop(cid, child.AttemptGeneration); e != nil {
					return e
				}
			}
			if !terminal(child.State) && domain.ProviderJob(child.Kind) && (child.ProviderAttempts == nil || child.ProviderAttempts.Unknown == 0) {
				if e = t.ConfirmStop(cid, child.AttemptGeneration); e != nil {
					return e
				}
			}
		}
	}
	return t.HandoffInterruptedScanDeadlinePins(scanJobID)
}
