package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func (t *writeTx) ActiveCoalescedScan(scopeHash string) (domain.Job, bool, error) {
	var id string
	err := t.tx.QueryRowContext(t.ctx, `SELECT j.job_id FROM scan_runs s JOIN jobs j USING(job_id) WHERE s.scope_hash=? AND j.state IN ('queued','running','interrupted','paused','reconciling') AND j.cancel_requested=0 AND NOT (j.state IN ('paused','reconciling') AND COALESCE(json_extract(CAST(s.report AS TEXT),'$.budget_exhausted'),0)!=0) AND NOT EXISTS(SELECT 1 FROM resource_revisions h WHERE h.resource_kind='restore_job_hold' AND h.resource_id=j.job_id) ORDER BY s.captured_at,j.job_id LIMIT 1`, scopeHash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Job{}, false, nil
	}
	if err != nil {
		return domain.Job{}, false, err
	}
	j, err := t.Job(id)
	if err != nil {
		return domain.Job{}, false, err
	}
	return j, true, nil
}

func (t *writeTx) CreateScanRun(run domain.ScanRun, versions []domain.ScanCapturedVersion) error {
	if run.ScheduleTrigger != nil && run.Report.ScheduleTrigger == nil {
		run.Report.ScheduleTrigger = run.ScheduleTrigger
		run.ReportJSON = nil
	} else if run.Report.ScheduleTrigger != nil && run.ScheduleTrigger == nil {
		run.ScheduleTrigger = run.Report.ScheduleTrigger
	}
	if len(run.RequestedScopeJSON) == 0 {
		run.RequestedScopeJSON = jsonBytes(run.RequestedScope)
	}
	if len(run.EffectivePolicyJSON) == 0 {
		run.EffectivePolicyJSON = jsonBytes(run.EffectivePolicy)
	}
	if len(run.DenominatorJSON) == 0 {
		run.DenominatorJSON = jsonBytes(run.Denominator)
	}
	if len(run.ReportJSON) == 0 {
		run.ReportJSON = jsonBytes(run.Report)
	}
	if run.NextItemOrdinal < 1 {
		run.NextItemOrdinal = 1
	}
	if run.Stage == "" {
		run.Stage = "inventory"
	}
	perms := jsonBytes(run.PermissionsRevisions)
	if len(perms) == 0 || string(perms) == "null" {
		perms = []byte("{}")
	}
	if err := t.exec(`INSERT INTO scan_runs(job_id,principal_id,auth_kind,scope_hash,target_set_id,requested_scope,effective_policy,config_revision,permissions_revisions,stage,enum_version_ordinal,enum_after_path,enum_after_region,enumeration_complete,next_item_ordinal,denominator,report,captured_at,started_at,elapsed_ms,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		run.JobID, run.PrincipalID, run.AuthKind, run.ScopeHash, nullable(run.TargetSetID),
		run.RequestedScopeJSON, run.EffectivePolicyJSON, run.ConfigRevision, perms,
		run.Stage, run.EnumVersionOrdinal, run.EnumAfterPath, run.EnumAfterRegion,
		boolInt(run.EnumerationComplete), run.NextItemOrdinal, run.DenominatorJSON, run.ReportJSON,
		run.CapturedAt, nullablePtr(run.StartedAt), run.ElapsedMs, run.UpdatedAt,
	); err != nil {
		return err
	}
	for _, v := range versions {
		sel := v.SelectionJSON
		if len(sel) == 0 {
			sel = []byte("{}")
		}
		targets := v.TargetsJSON
		if len(targets) == 0 {
			targets = []byte("[]")
		}
		enumState := v.EnumState
		if enumState == "" {
			enumState = "pending"
		}
		mode := v.SelectedMode
		if mode == "" {
			mode = "pinned"
		}
		selSource := v.SelectionSource
		if selSource == "" {
			selSource = "default_pinned"
		}
		if err := t.exec(`INSERT INTO scan_captured_versions(job_id,version_ordinal,project_id,document_id,version_id,content_set_id,manifest_sha256,metadata_sha256,source_basis,source_intent,selected_mode,selection_source,target_set_id,requested_selection,targets_json,exclusion_reason,page_count,region_count,entry_count,source_count,unit_count,enum_state,enum_after_path,enum_after_region,entry_after_path,source_after_idx,materialized_units,entries_checked,captured_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			run.JobID, v.VersionOrdinal, v.ProjectID, v.DocumentID, v.VersionID, v.ContentSetID,
			v.ManifestSHA256, v.MetadataSHA256, v.SourceBasis, nullablePtr(v.SourceIntent),
			mode, selSource, v.TargetSetID, sel, targets, v.ExclusionReason,
			v.PageCount, v.RegionCount, v.EntryCount, v.SourceCount, v.UnitCount,
			enumState, v.EnumAfterPath, v.EnumAfterRegion, v.EntryAfterPath, v.SourceAfterIdx,
			v.MaterializedUnits, v.EntriesChecked, v.CapturedAt,
		); err != nil {
			return err
		}
		if v.ExclusionReason == "" && v.VersionID != "" {
			for _, hash := range []string{v.ManifestSHA256, v.MetadataSHA256} {
				if hash == "" {
					continue
				}
				if obj, e := t.Object(hash); e == nil && obj.State == "ready" {
					pinID := "scan:" + run.JobID + ":" + v.VersionID + ":" + hash
					if err := t.AcquirePin(domain.Pin{ID: pinID, Kind: "job", OwnerID: run.JobID, Hash: hash}); err != nil {
						return err
					}
				}
			}
		}
	}
	if err := t.SetJobResult(run.JobID, run.ReportJSON); err != nil {
		return err
	}
	return t.captureMaintenanceSnapshot(run, false)
}

func (t *writeTx) ScanRun(jobID string) (domain.ScanRun, error) {
	var run domain.ScanRun
	var targetSet, started sql.NullString
	var reqScopeRaw, effPolicyRaw, permsRaw, denomRaw, reportRaw []byte
	var enumComplete int
	err := t.tx.QueryRowContext(t.ctx, `SELECT job_id,principal_id,auth_kind,scope_hash,target_set_id,requested_scope,effective_policy,config_revision,permissions_revisions,stage,enum_version_ordinal,enum_after_path,enum_after_region,enumeration_complete,next_item_ordinal,denominator,report,captured_at,started_at,elapsed_ms,updated_at FROM scan_runs WHERE job_id=?`, jobID).Scan(
		&run.JobID, &run.PrincipalID, &run.AuthKind, &run.ScopeHash, &targetSet,
		&reqScopeRaw, &effPolicyRaw, &run.ConfigRevision, &permsRaw,
		&run.Stage, &run.EnumVersionOrdinal, &run.EnumAfterPath, &run.EnumAfterRegion,
		&enumComplete, &run.NextItemOrdinal, &denomRaw, &reportRaw,
		&run.CapturedAt, &started, &run.ElapsedMs, &run.UpdatedAt,
	)
	if err != nil {
		return run, notFound(err)
	}
	run.RequestedScopeJSON = reqScopeRaw
	run.EffectivePolicyJSON = effPolicyRaw
	run.DenominatorJSON = denomRaw
	run.ReportJSON = reportRaw
	if targetSet.Valid {
		run.TargetSetID = targetSet.String
	}
	if started.Valid {
		s := started.String
		run.StartedAt = &s
	}
	run.EnumerationComplete = enumComplete != 0
	_ = json.Unmarshal(run.RequestedScopeJSON, &run.RequestedScope)
	_ = json.Unmarshal(run.EffectivePolicyJSON, &run.EffectivePolicy)
	_ = json.Unmarshal(permsRaw, &run.PermissionsRevisions)
	_ = json.Unmarshal(run.DenominatorJSON, &run.Denominator)
	_ = json.Unmarshal(run.ReportJSON, &run.Report)
	run.ScheduleTrigger = run.Report.ScheduleTrigger
	if j, err := t.JobRow(jobID); err == nil && len(j.Scope) > 0 {
		var js struct {
			CredScope         domain.CredentialScope `json:"credential_scope"`
			MutationProjectID string                 `json:"mutation_project_id"`
		}
		if json.Unmarshal(j.Scope, &js) == nil {
			run.CapturedScope = js.CredScope
			run.MutationProjectID = js.MutationProjectID
		}
	}
	return run, nil
}

func (t *writeTx) UpdateScanRun(run domain.ScanRun) error {
	stored, err := t.ScanRun(run.JobID)
	if err != nil {
		return err
	}
	job, err := t.JobRow(run.JobID)
	if err != nil {
		return err
	}
	frozen := terminal(job.State) || stored.Report.SnapshotBasis != nil && stored.Report.SnapshotBasis.Kind == "terminal"
	shortFenceOrSlice := app.IsScanDeadlineFenced(run) && run.Stage != "complete" && run.StartedAt == nil
	var stopIntent domain.ScanStopIntent
	var hasStopIntent bool
	if app.IsScheduledScanOrigin(run) || app.IsScheduledScanOrigin(stored) {
		var stopErr error
		stopIntent, hasStopIntent, stopErr = app.ScanStopIntent(t, run.JobID)
		if stopErr != nil {
			return stopErr
		}
	}
	shortTypedStopSlice := !shortFenceOrSlice && hasStopIntent && run.Stage != "complete" && run.StartedAt == nil
	if !frozen && run.Report.PolicyAudit == nil && stored.Report.PolicyAudit != nil {
		run.Report.PolicyAudit = stored.Report.PolicyAudit
	}
	if frozen {
		run.Report = stored.Report
	} else if shortFenceOrSlice {
		fencedRep := stored.Report
		if run.Report.PolicyAudit != nil {
			fencedRep.PolicyAudit = run.Report.PolicyAudit
		}
		fencedRep.BudgetExhausted = true
		fencedRep.Stage = run.Stage
		fencedRep.EnumerationComplete = run.EnumerationComplete
		fencedRep.Semantic.Complete = false
		fencedRep.Semantic.Reason = "run_budget_exhausted"
		run.Report = fencedRep
	} else if shortTypedStopSlice {
		stoppedRep := stored.Report
		if run.Report.PolicyAudit != nil {
			stoppedRep.PolicyAudit = run.Report.PolicyAudit
		}
		stoppedRep.Stage = run.Stage
		stoppedRep.EnumerationComplete = run.EnumerationComplete
		stoppedRep.Semantic.Complete = false
		if stopIntent.Reason == "authority_revoked" {
			stoppedRep.Semantic.Reason = "authority_revoked"
			stoppedRep.Semantic.Status = "unable_to_verify"
		} else {
			stoppedRep.Semantic.Reason = "cancelled"
			if stoppedRep.Semantic.Status == "" || stoppedRep.Semantic.Status == "complete" {
				stoppedRep.Semantic.Status = "not_assessed"
			}
		}
		run.Report = stoppedRep
	} else if err := t.refreshScanReportCounts(&run); err != nil {
		return err
	}
	if !frozen && run.Report.ScheduleTrigger == nil {
		if run.ScheduleTrigger != nil {
			run.Report.ScheduleTrigger = run.ScheduleTrigger
		} else if stored.Report.ScheduleTrigger != nil {
			run.Report.ScheduleTrigger = stored.Report.ScheduleTrigger
		}
	}
	if !frozen && len(run.Report.CoalescedTriggers) == 0 && len(stored.Report.CoalescedTriggers) > 0 {
		run.Report.CoalescedTriggers = stored.Report.CoalescedTriggers
	}
	run.ScheduleTrigger = run.Report.ScheduleTrigger
	run.DenominatorJSON = jsonBytes(run.Denominator)
	run.ReportJSON = jsonBytes(run.Report)
	if run.UpdatedAt == "" {
		run.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	// Insert-only merge for permissions_revisions so newly discovered cross-project
	// targets (e.g. manager ProposeRelation A->B) persist without ever overwriting
	// already-captured project revisions.
	mergedPerms := make(map[string]int64, len(stored.PermissionsRevisions)+len(run.PermissionsRevisions))
	for k, v := range stored.PermissionsRevisions {
		mergedPerms[k] = v
	}
	for k, v := range run.PermissionsRevisions {
		if k == "" || v <= 0 {
			continue
		}
		if _, exists := mergedPerms[k]; !exists {
			mergedPerms[k] = v
		}
	}
	run.PermissionsRevisions = mergedPerms
	if err := t.exec(`UPDATE scan_runs SET stage=?,enum_version_ordinal=?,enum_after_path=?,enum_after_region=?,enumeration_complete=?,next_item_ordinal=?,denominator=?,report=?,permissions_revisions=?,started_at=?,elapsed_ms=?,updated_at=? WHERE job_id=?`,
		run.Stage, run.EnumVersionOrdinal, run.EnumAfterPath, run.EnumAfterRegion,
		boolInt(run.EnumerationComplete), run.NextItemOrdinal, run.DenominatorJSON, run.ReportJSON,
		jsonBytes(mergedPerms),
		nullablePtr(run.StartedAt), run.ElapsedMs, run.UpdatedAt, run.JobID,
	); err != nil {
		return err
	}
	if err := t.SetJobResult(run.JobID, run.ReportJSON); err != nil {
		return err
	}
	if frozen || shortFenceOrSlice || shortTypedStopSlice {
		return nil
	}
	return t.captureMaintenanceSnapshot(run, false)
}

const capturedVersionColumns = `job_id,version_ordinal,project_id,document_id,version_id,content_set_id,manifest_sha256,metadata_sha256,source_basis,source_intent,selected_mode,selection_source,target_set_id,requested_selection,targets_json,exclusion_reason,page_count,region_count,entry_count,source_count,unit_count,enum_state,enum_after_path,enum_after_region,entry_after_path,source_after_idx,materialized_units,entries_checked,captured_at`

func scanCapturedVersionRow(scan func(...any) error) (domain.ScanCapturedVersion, error) {
	var v domain.ScanCapturedVersion
	var intent sql.NullString
	var selRaw, targetsRaw []byte
	err := scan(
		&v.JobID, &v.VersionOrdinal, &v.ProjectID, &v.DocumentID, &v.VersionID, &v.ContentSetID,
		&v.ManifestSHA256, &v.MetadataSHA256, &v.SourceBasis, &intent,
		&v.SelectedMode, &v.SelectionSource, &v.TargetSetID, &selRaw, &targetsRaw,
		&v.ExclusionReason, &v.PageCount, &v.RegionCount, &v.EntryCount, &v.SourceCount, &v.UnitCount,
		&v.EnumState, &v.EnumAfterPath, &v.EnumAfterRegion, &v.EntryAfterPath, &v.SourceAfterIdx,
		&v.MaterializedUnits, &v.EntriesChecked, &v.CapturedAt,
	)
	if err != nil {
		return v, err
	}
	v.SelectionJSON = selRaw
	v.TargetsJSON = targetsRaw
	if intent.Valid {
		s := intent.String
		v.SourceIntent = &s
	}
	v.Targets = unmarshalScanTargets(v.TargetsJSON)
	return v, nil
}

func unmarshalScanTargets(raw []byte) []domain.ScanSourceTarget {
	if len(raw) == 0 {
		return nil
	}
	var env struct {
		Sources []domain.ScanSourceTarget `json:"sources"`
	}
	if json.Unmarshal(raw, &env) == nil && env.Sources != nil {
		return env.Sources
	}
	var list []domain.ScanSourceTarget
	if json.Unmarshal(raw, &list) == nil {
		return list
	}
	return nil
}

func (t *writeTx) ScanCapturedVersions(jobID string, afterOrdinal, limit int) ([]domain.ScanCapturedVersion, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT `+capturedVersionColumns+` FROM scan_captured_versions WHERE job_id=? AND version_ordinal>? ORDER BY version_ordinal LIMIT ?`, jobID, afterOrdinal, batch(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ScanCapturedVersion{}
	for rows.Next() {
		v, e := scanCapturedVersionRow(rows.Scan)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (t *writeTx) ScanCapturedVersion(jobID string, ordinal int) (domain.ScanCapturedVersion, error) {
	v, err := scanCapturedVersionRow(t.tx.QueryRowContext(t.ctx, `SELECT `+capturedVersionColumns+` FROM scan_captured_versions WHERE job_id=? AND version_ordinal=?`, jobID, ordinal).Scan)
	return v, notFound(err)
}

func (t *writeTx) ScanCapturedVersionByID(jobID, versionID string) (domain.ScanCapturedVersion, error) {
	v, err := scanCapturedVersionRow(t.tx.QueryRowContext(t.ctx, `SELECT `+capturedVersionColumns+` FROM scan_captured_versions WHERE job_id=? AND version_id=? ORDER BY version_ordinal LIMIT 1`, jobID, versionID).Scan)
	return v, notFound(err)
}

func (t *writeTx) UpdateScanCapturedVersion(v domain.ScanCapturedVersion) error {
	if err := t.exec(`UPDATE scan_captured_versions SET exclusion_reason=?,enum_state=?,enum_after_path=?,enum_after_region=?,entry_after_path=?,source_after_idx=?,materialized_units=?,entries_checked=? WHERE job_id=? AND version_ordinal=?`,
		v.ExclusionReason, v.EnumState, v.EnumAfterPath, v.EnumAfterRegion, v.EntryAfterPath, v.SourceAfterIdx, v.MaterializedUnits, v.EntriesChecked, v.JobID, v.VersionOrdinal,
	); err != nil {
		return err
	}
	if (v.EnumState == "purged" || v.ExclusionReason == "document_purged") && v.DocumentID != "" {
		return t.redactPurgedScanRecords(v.DocumentID)
	}
	return nil
}

const jobItemColumns = `job_id,item_id,ordinal,unit_kind,project_id,document_id,version_id,page_path,region_id,source_id,target_set_id,stage,state,attempt_generation,reason,detail,finding_id,repair_job_id,updated_at`

func scanJobItemRow(scan func(...any) error) (domain.JobItem, error) {
	var item domain.JobItem
	var detail []byte
	err := scan(
		&item.JobID, &item.ItemID, &item.Ordinal, &item.UnitKind, &item.ProjectID,
		&item.DocumentID, &item.VersionID, &item.PagePath, &item.RegionID, &item.SourceID,
		&item.TargetSetID, &item.Stage, &item.State, &item.AttemptGeneration, &item.Reason,
		&detail, &item.FindingID, &item.RepairJobID, &item.UpdatedAt,
	)
	item.Detail = detail
	return item, err
}

func (t *writeTx) PutJobItem(item domain.JobItem) error {
	detail := item.Detail
	if len(detail) == 0 {
		detail = []byte("{}")
	}
	if item.UpdatedAt == "" {
		item.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	return t.exec(`INSERT INTO job_items(job_id,item_id,ordinal,unit_kind,project_id,document_id,version_id,page_path,region_id,source_id,target_set_id,stage,state,attempt_generation,reason,detail,finding_id,repair_job_id,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(job_id,ordinal) DO NOTHING`,
		item.JobID, item.ItemID, item.Ordinal, item.UnitKind, item.ProjectID,
		item.DocumentID, item.VersionID, item.PagePath, item.RegionID, item.SourceID,
		item.TargetSetID, item.Stage, item.State, item.AttemptGeneration, item.Reason,
		detail, item.FindingID, item.RepairJobID, item.UpdatedAt,
	)
}

func (t *writeTx) JobItem(jobID, itemID string) (domain.JobItem, error) {
	item, err := scanJobItemRow(t.tx.QueryRowContext(t.ctx, `SELECT `+jobItemColumns+` FROM job_items WHERE job_id=? AND item_id=?`, jobID, itemID).Scan)
	return item, notFound(err)
}

func (t *writeTx) JobItems(jobID string, afterOrdinal, limit int) ([]domain.JobItem, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT `+jobItemColumns+` FROM job_items WHERE job_id=? AND ordinal>? ORDER BY ordinal LIMIT ?`, jobID, afterOrdinal, batch(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.JobItem{}
	for rows.Next() {
		item, e := scanJobItemRow(rows.Scan)
		if e != nil {
			return nil, e
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (t *writeTx) JobItemsByState(jobID, state string, afterOrdinal, limit int) ([]domain.JobItem, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT `+jobItemColumns+` FROM job_items WHERE job_id=? AND state=? AND ordinal>? ORDER BY ordinal LIMIT ?`, jobID, state, afterOrdinal, batch(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.JobItem{}
	for rows.Next() {
		item, e := scanJobItemRow(rows.Scan)
		if e != nil {
			return nil, e
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (t *writeTx) NextPendingJobItem(jobID string) (domain.JobItem, bool, error) {
	item, err := scanJobItemRow(t.tx.QueryRowContext(t.ctx, `SELECT `+jobItemColumns+` FROM job_items WHERE job_id=? AND state='pending' ORDER BY CASE WHEN coalesce(json_extract(detail,'$.structural_ready'),0)=1 THEN 1 ELSE 0 END, ordinal LIMIT 1`, jobID).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.JobItem{}, false, nil
	}
	if err != nil {
		return domain.JobItem{}, false, err
	}
	return item, true, nil
}

func (t *writeTx) UpdateJobItem(item domain.JobItem) error {
	detail := item.Detail
	if len(detail) == 0 {
		detail = []byte("{}")
	}
	if item.UpdatedAt == "" {
		item.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if err := t.exec(`UPDATE job_items SET page_path=?,region_id=?,source_id=?,target_set_id=?,stage=?,state=?,attempt_generation=?,reason=?,detail=?,finding_id=?,repair_job_id=?,updated_at=? WHERE job_id=? AND item_id=?`,
		item.PagePath, item.RegionID, item.SourceID, item.TargetSetID, item.Stage, item.State, item.AttemptGeneration, item.Reason, detail, item.FindingID, item.RepairJobID, item.UpdatedAt, item.JobID, item.ItemID,
	); err != nil {
		return err
	}
	if item.Reason == "document_purged" && item.DocumentID != "" {
		return t.redactPurgedScanRecords(item.DocumentID)
	}
	return nil
}

func (t *writeTx) SkipRemainingScanItems(jobID, reason string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return t.exec(`UPDATE job_items SET state='skipped',reason=?,stage='complete',updated_at=? WHERE job_id=? AND state IN ('pending','running')`, reason, now, jobID)
}

func (t *writeTx) ActiveDerivedWorkJob(versionID, workKind string) (domain.Job, bool, error) {
	var id string
	err := t.tx.QueryRowContext(t.ctx, `SELECT j.job_id FROM derived_work w JOIN jobs j USING(job_id) WHERE w.version_id=? AND w.work_kind=? AND j.state NOT IN ('completed','failed','cancelled') ORDER BY j.job_id LIMIT 1`, versionID, workKind).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Job{}, false, nil
	}
	if err != nil {
		return domain.Job{}, false, err
	}
	j, err := t.Job(id)
	if err != nil {
		return domain.Job{}, false, err
	}
	return j, true, nil
}

func stricterRepairMode(a, b string) string {
	rank := func(m string) int {
		switch m {
		case "disabled":
			return 0
		case "propose":
			return 1
		case "auto":
			return 2
		default:
			return 0
		}
	}
	if rank(a) <= rank(b) {
		return a
	}
	return b
}

func (t *writeTx) currentProjectRepairMode(projectID string) (string, error) {
	cfg, err := t.Configuration()
	if err != nil {
		return "", err
	}
	var parsed struct {
		Maintenance struct {
			AutoApply struct {
				BacklinkIndexRepair string `json:"backlink_index_repair"`
			} `json:"auto_apply"`
		} `json:"maintenance"`
		Projects map[string]struct {
			Maintenance *struct {
				AutoApply *struct {
					BacklinkIndexRepair *string `json:"backlink_index_repair"`
				} `json:"auto_apply"`
			} `json:"maintenance"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(cfg.Value, &parsed); err != nil {
		return "", err
	}
	mode := parsed.Maintenance.AutoApply.BacklinkIndexRepair
	if mode == "" {
		mode = "auto"
	}
	if p, ok := parsed.Projects[projectID]; ok && p.Maintenance != nil && p.Maintenance.AutoApply != nil && p.Maintenance.AutoApply.BacklinkIndexRepair != nil && *p.Maintenance.AutoApply.BacklinkIndexRepair != "" {
		mode = stricterRepairMode(mode, *p.Maintenance.AutoApply.BacklinkIndexRepair)
	}
	return mode, nil
}

func (t *writeTx) currentProjectPostWorkScanEnabled(projectID string) (bool, error) {
	cfg, err := t.Configuration()
	if err != nil {
		return false, err
	}
	var parsed struct {
		Projects map[string]struct {
			PostWorkScanEnabled bool `json:"post_work_scan_enabled"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(cfg.Value, &parsed); err != nil {
		return false, err
	}
	return parsed.Projects[projectID].PostWorkScanEnabled, nil
}

func sliceContainsStr(list []string, val string) bool {
	for _, x := range list {
		if x == val {
			return true
		}
	}
	return false
}

func (t *writeTx) effectiveScanMaxRunSeconds(run domain.ScanRun, projectID string) (int, error) {
	_, _, maxRunSec, err := app.EffectiveScanNumericBounds(t, run, projectID)
	if err != nil {
		return run.EffectivePolicy.MaxRunSeconds, err
	}
	return maxRunSec, nil
}

func (t *writeTx) effectiveScanMaxProviderAttempts(run domain.ScanRun, projectID string) (int, error) {
	_, maxAttempts, _, err := app.EffectiveScanNumericBounds(t, run, projectID)
	if err != nil {
		return run.EffectivePolicy.MaxProviderAttemptsPerRun, err
	}
	return maxAttempts, nil
}

// scanRepairAuthority checks that a parent scan job associated with a repair
// child (or about to enqueue one) still has active authority, matching attempt
// generation, requesting-principal/workflow/source authority, target visibility,
// and an effective 'auto' backlink_index_repair policy under the stricter of
// captured and current policies.
func (t *writeTx) scanRepairAuthority(scanJobID, itemID, versionID string) error {
	parent, err := t.Job(scanJobID)
	if err != nil {
		return err
	}
	if parent.Kind != "scan" || parent.CancelRequested || (parent.State != "running" && parent.State != "queued" && parent.State != "interrupted") {
		return domain.ErrStaleWorker
	}
	var held bool
	if err := t.tx.QueryRowContext(t.ctx, `SELECT EXISTS(SELECT 1 FROM resource_revisions WHERE resource_kind='restore_job_hold' AND resource_id=?)`, scanJobID).Scan(&held); err != nil {
		return err
	}
	if held {
		return domain.ErrStaleWorker
	}
	run, err := t.ScanRun(scanJobID)
	if err != nil {
		return err
	}
	item, err := t.JobItem(scanJobID, itemID)
	if err != nil {
		return err
	}
	if item.VersionID != versionID || (item.State != "pending" && item.State != "running") {
		return domain.ErrStaleWorker
	}
	if item.AttemptGeneration != parent.AttemptGeneration {
		return domain.ErrStaleWorker
	}
	authState, err := t.AuthState()
	if err != nil {
		return err
	}
	var parentScope struct {
		PrincipalID string                 `json:"principal_id"`
		AuthEpoch   string                 `json:"auth_epoch"`
		AuthKind    string                 `json:"auth_kind"`
		ProjectIDs  []string               `json:"project_ids"`
		CredScope   domain.CredentialScope `json:"credential_scope"`
	}
	_ = json.Unmarshal(parent.Scope, &parentScope)
	if parentScope.AuthEpoch != "" && parentScope.AuthEpoch != authState.AuthEpoch {
		return domain.ErrSearchRestricted
	}
	actor := domain.Session{
		PrincipalID: run.PrincipalID,
		AuthEpoch:   authState.AuthEpoch,
	}
	if run.AuthKind == "owner" {
		if authState.OwnerID == "" || run.PrincipalID != authState.OwnerID {
			return domain.ErrSearchRestricted
		}
		actor.Scope = domain.CredentialScope{Kind: "owner"}
	} else {
		wp, e := t.WorkflowPrincipal(run.PrincipalID)
		if e != nil || !wp.Active {
			return domain.ErrSearchRestricted
		}
		effScope := domain.RestrictCredentialScope(parentScope.CredScope, wp.Scope)
		if !sliceContainsStr(effScope.Actions, "scan.request") || !sliceContainsStr(effScope.Actions, "version.read") {
			return domain.ErrSearchRestricted
		}
		actor.Scope = effScope
	}
	_, d, err := app.CheckSourceVersion(t, actor, versionID)
	if err != nil {
		return domain.ErrSearchRestricted
	}
	if !sliceContainsStr(run.RequestedScope.ProjectIDs, d.ProjectID) {
		return domain.ErrSearchRestricted
	}
	p, err := t.Scope(d.ProjectID)
	if err != nil {
		return err
	}
	if d.Lifecycle == "trash" || d.Lifecycle == "purged" || p.Project.Lifecycle == "trash" || p.Project.Lifecycle == "purged" {
		return domain.ErrSearchRestricted
	}
	if capturedPerm, ok := run.PermissionsRevisions[d.ProjectID]; !ok || capturedPerm != p.Project.PermissionsRevision {
		return domain.ErrSearchRestricted
	}
	if run.AuthKind != "owner" {
		enabled, e := t.currentProjectPostWorkScanEnabled(d.ProjectID)
		if e != nil || !enabled {
			return domain.ErrSearchRestricted
		}
	}
	cv, err := t.ScanCapturedVersionByID(scanJobID, versionID)
	if err != nil || cv.ExclusionReason != "" {
		return domain.ErrSearchRestricted
	}
	if cv.SourceCount > 0 && run.AuthKind != "owner" && !sliceContainsStr(actor.Scope.Actions, "source.read") {
		return domain.ErrSearchRestricted
	}
	currentMode, err := t.currentProjectRepairMode(d.ProjectID)
	if err != nil {
		return err
	}
	effective := stricterRepairMode(run.EffectivePolicy.AutoApply.BacklinkIndexRepair, currentMode)
	if effective != "auto" {
		return domain.ErrSearchRestricted
	}
	maxRunSec, err := t.effectiveScanMaxRunSeconds(run, d.ProjectID)
	if err != nil {
		return err
	}
	if maxRunSec > 0 {
		elapsedMs := app.FoldScanElapsedMs(run.ElapsedMs, run.StartedAt, time.Now().UTC())
		if app.IsScanRunSecondsExhausted(elapsedMs, maxRunSec) {
			return domain.ErrSearchRestricted
		}
	}
	return nil
}

func (t *writeTx) RebuildScanReferences(scanJobID, itemID, versionID string) (string, error) {
	parent, err := t.Job(scanJobID)
	if err != nil {
		return "", err
	}
	if err := t.scanRepairAuthority(scanJobID, itemID, versionID); err != nil {
		return "", err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	ids, err := t.RebuildIndexes(versionID, "references")
	if err != nil {
		return "", err
	}
	if len(ids) == 0 || ids[0] == "" {
		return "", domain.ErrConflict
	}
	childID := ids[0]
	if err := t.exec(`UPDATE job_items SET repair_job_id=?,stage='repair',attempt_generation=?,updated_at=? WHERE job_id=? AND item_id=?`, childID, parent.AttemptGeneration, now, scanJobID, itemID); err != nil {
		return "", err
	}
	return childID, nil
}

func unitKindAtVersionOffset(cv domain.ScanCapturedVersion, idx int) string {
	if cv.ExclusionReason != "" || cv.VersionID == "" {
		return "document"
	}
	if idx == 0 {
		return "version"
	}
	rem := idx - 1
	if rem < cv.PageCount {
		return "page"
	}
	rem -= cv.PageCount
	if rem < cv.RegionCount {
		return "region"
	}
	rem -= cv.RegionCount
	if rem < cv.EntryCount {
		return "entry"
	}
	rem -= cv.EntryCount
	srcUnits := cv.SourceCount
	if srcUnits == 0 {
		srcUnits = 1
	}
	if rem < srcUnits {
		return "source"
	}
	return "index"
}

func (t *writeTx) finalizeUnmaterializedScanUnits(jobID, defaultState, defaultReason, now string) error {
	run, err := t.ScanRun(jobID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	afterOrd := 0
	for {
		versions, err := t.ScanCapturedVersions(jobID, afterOrd, 256)
		if err != nil {
			return err
		}
		if len(versions) == 0 {
			break
		}
		for _, cv := range versions {
			afterOrd = cv.VersionOrdinal
			for uIdx := cv.MaterializedUnits; uIdx < cv.UnitCount; uIdx++ {
				ord := run.NextItemOrdinal
				run.NextItemOrdinal++
				uKind := unitKindAtVersionOffset(cv, uIdx)
				uState, uReason := defaultState, defaultReason
				detail := json.RawMessage(`{}`)
				if cv.ExclusionReason != "" || cv.EnumState == "purged" {
					uState = "skipped"
					uReason = cv.ExclusionReason
					if uReason == "" && cv.EnumState == "purged" {
						uReason = "document_purged"
					}
					if uReason == "document_purged" || cv.EnumState == "purged" {
						detail = json.RawMessage(`{"purged":true}`)
					}
				}
				if err := t.PutJobItem(domain.JobItem{
					JobID:       jobID,
					ItemID:      fmt.Sprintf("item-%06d", ord),
					Ordinal:     ord,
					UnitKind:    uKind,
					ProjectID:   cv.ProjectID,
					DocumentID:  cv.DocumentID,
					VersionID:   cv.VersionID,
					TargetSetID: cv.TargetSetID,
					Stage:       "complete",
					State:       uState,
					Reason:      uReason,
					Detail:      detail,
					UpdatedAt:   now,
				}); err != nil {
					return err
				}
			}
			if cv.MaterializedUnits < cv.UnitCount || (cv.EnumState != "complete" && cv.EnumState != "purged") {
				cv.MaterializedUnits = cv.UnitCount
				if cv.EnumState == "purged" || cv.ExclusionReason == "document_purged" {
					cv.EnumState = "purged"
				} else {
					cv.EnumState = "complete"
				}
				cv.EnumAfterPath = ""
				cv.EnumAfterRegion = ""
				cv.EntryAfterPath = ""
				cv.SourceAfterIdx = 0
				if err := t.UpdateScanCapturedVersion(cv); err != nil {
					return err
				}
			}
			run.EnumVersionOrdinal = cv.VersionOrdinal
		}
	}
	run.EnumerationComplete = true
	run.Stage = "complete"
	run.UpdatedAt = now
	return t.UpdateScanRun(run)
}

func (t *writeTx) refreshScanReportCounts(run *domain.ScanRun) error {
	var st domain.ScanStructuralCounts
	st.RegionlessVersions = run.Report.Structural.RegionlessVersions
	st.MetadataLessVersions = run.Report.Structural.MetadataLessVersions
	var eligible, semSkipped, semUnresolved int
	var incompleteRepairs []string
	seenIncomplete := map[string]bool{}
	afterOrd := 0
	for {
		items, err := t.JobItems(run.JobID, afterOrd, 256)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			break
		}
		for _, it := range items {
			afterOrd = it.Ordinal
			switch it.State {
			case "completed":
				st.Checked++
				if it.UnitKind == "index" {
					st.CheckedIndexItems++
					if it.Reason == "repaired_auto" {
						st.Repaired++
					} else if it.Reason == "reference_index_divergence" || it.Reason == "repair_proposed" {
						st.AnomaliesReported++
					}
				} else if it.Reason == "search_index_divergence" || it.Reason == "anchor_missing" || it.Reason == "anchor_unresolved" {
					st.AnomaliesReported++
				}
				if it.UnitKind == "page" || it.UnitKind == "region" {
					eligible++
				}
			case "failed":
				st.Failed++
				st.AnomaliesReported++
				if it.UnitKind == "index" {
					st.CheckedIndexItems++
					if it.VersionID != "" && !seenIncomplete[it.VersionID] {
						seenIncomplete[it.VersionID] = true
						incompleteRepairs = append(incompleteRepairs, it.VersionID)
					}
				}
				semUnresolved++
			case "blocked":
				st.Blocked++
				if it.UnitKind == "index" && it.VersionID != "" && !seenIncomplete[it.VersionID] {
					seenIncomplete[it.VersionID] = true
					incompleteRepairs = append(incompleteRepairs, it.VersionID)
				}
				semUnresolved++
			case "skipped":
				st.Skipped++
				if it.Reason == "document_trashed" || it.Reason == "document_purged" || it.Reason == "no_published_version" {
					st.Excluded++
				}
				if it.UnitKind == "index" && it.RepairJobID != "" && it.VersionID != "" && it.Reason != "document_purged" && !seenIncomplete[it.VersionID] {
					seenIncomplete[it.VersionID] = true
					incompleteRepairs = append(incompleteRepairs, it.VersionID)
				}
				semSkipped++
			case "cancelled":
				if it.UnitKind == "index" && it.RepairJobID != "" && it.VersionID != "" && !seenIncomplete[it.VersionID] {
					seenIncomplete[it.VersionID] = true
					incompleteRepairs = append(incompleteRepairs, it.VersionID)
				}
			}
		}
	}
	if !run.EnumerationComplete {
		afterCVOrd := 0
		for {
			cvs, err := t.ScanCapturedVersions(run.JobID, afterCVOrd, 256)
			if err != nil {
				return err
			}
			if len(cvs) == 0 {
				break
			}
			for _, cv := range cvs {
				afterCVOrd = cv.VersionOrdinal
				if (cv.ExclusionReason != "" || cv.EnumState == "purged") && cv.MaterializedUnits < cv.UnitCount {
					rem := cv.UnitCount - cv.MaterializedUnits
					st.Skipped += rem
					semSkipped += rem
					if cv.ExclusionReason == "document_trashed" || cv.ExclusionReason == "document_purged" || cv.ExclusionReason == "no_published_version" || cv.EnumState == "purged" {
						st.Excluded += rem
					}
				}
			}
		}
	}
	fSummary, err := t.ScanFindingSummary(run.JobID)
	if err != nil {
		return err
	}
	provAttempts, err := t.ScanProviderAttemptCount(run.JobID, "")
	if err != nil {
		return err
	}
	var inspectedRelations int
	if err := t.tx.QueryRowContext(t.ctx, `SELECT coalesce(sum(CASE WHEN json_type(m.value,'$.shortlist.candidates')='array' THEN json_array_length(m.value,'$.shortlist.candidates') ELSE 0 END),0) FROM maintenance_intents m JOIN jobs j ON j.job_id=m.job_id WHERE m.scan_job_id=? AND j.state='completed' AND coalesce(json_extract(m.value,'$.mode'),'')='' AND coalesce(json_extract(m.value,'$.purged'),0)=0`, run.JobID).Scan(&inspectedRelations); err != nil {
		return err
	}
	var itemInspected int
	if err := t.tx.QueryRowContext(t.ctx, `SELECT coalesce(sum(CASE WHEN json_type(detail,'$.inspected_candidates')='integer' THEN CAST(json_extract(detail,'$.inspected_candidates') AS INTEGER) ELSE 0 END),0) FROM job_items WHERE job_id=?`, run.JobID).Scan(&itemInspected); err != nil {
		return err
	}
	if itemInspected > inspectedRelations {
		inspectedRelations = itemInspected
	}
	if inspectedRelations > run.Report.InspectedCandidateRelations {
		run.Report.InspectedCandidateRelations = inspectedRelations
	}
	var hasAttemptBudgetExhausted, hasProviderUnavailable, hasQuotaExhausted, hasProviderBudgetExhausted, hasUsageNotAllowed int
	_ = t.tx.QueryRowContext(t.ctx, `SELECT coalesce(sum(CASE WHEN json_extract(detail,'$.semantic_reason')='provider_attempt_budget_exhausted' THEN 1 ELSE 0 END),0), coalesce(sum(CASE WHEN json_extract(detail,'$.semantic_reason')='provider_unavailable' THEN 1 ELSE 0 END),0), coalesce(sum(CASE WHEN json_extract(detail,'$.semantic_reason')='quota_exhausted' THEN 1 ELSE 0 END),0), coalesce(sum(CASE WHEN json_extract(detail,'$.semantic_reason')='provider_budget_exhausted' THEN 1 ELSE 0 END),0), coalesce(sum(CASE WHEN json_extract(detail,'$.semantic_reason')='usage_not_allowed' THEN 1 ELSE 0 END),0) FROM job_items WHERE job_id=?`, run.JobID).Scan(&hasAttemptBudgetExhausted, &hasProviderUnavailable, &hasQuotaExhausted, &hasProviderBudgetExhausted, &hasUsageNotAllowed)
	priorSemanticReason := run.Report.Semantic.Reason
	if !run.Report.BudgetExhausted && (priorSemanticReason == "provider_attempt_budget_exhausted" || hasAttemptBudgetExhausted > 0) {
		_, maxAttempts, _, err := app.EffectiveScanNumericBounds(t, *run)
		if err != nil {
			return err
		}
		_, _, _, exhausted, err := app.ScanAttemptBudgetStatus(t, run.JobID, "", "", maxAttempts)
		if err != nil {
			return err
		}
		run.Report.BudgetExhausted = exhausted
	}
	run.Report.ProviderAttempts = provAttempts
	run.Report.Stage = run.Stage
	run.Report.EnumerationComplete = run.EnumerationComplete
	run.Report.Structural = st
	run.Report.Findings = fSummary
	// Content proposals and structural findings are not management overlays.
	if err := t.tx.QueryRowContext(t.ctx, `SELECT coalesce(sum(status='applied'),0),coalesce(sum(status='proposed'),0),coalesce(sum(status='rejected'),0) FROM findings WHERE job_id=? AND kind IN ('related_explanation','topic_assignment','freshness_assessment')`, run.JobID).Scan(&run.Report.Overlays.Applied, &run.Report.Overlays.Proposed, &run.Report.Overlays.Rejected); err != nil {
		return err
	}
	run.Report.IncompleteReferenceRepairs = incompleteRepairs
	run.Report.RescanRecommended = len(incompleteRepairs) > 0
	run.Report.Semantic.Eligible = eligible
	run.Report.Semantic.Skipped = semSkipped
	run.Report.Semantic.Unresolved = semUnresolved
	run.Report.Semantic.Assessed = 0
	run.Report.Semantic.Complete = false
	var stopIntent domain.ScanStopIntent
	var hasStopIntent bool
	if app.IsScheduledScanOrigin(*run) {
		var stopErr error
		stopIntent, hasStopIntent, stopErr = app.ScanStopIntent(t, run.JobID)
		if stopErr != nil {
			return stopErr
		}
	}
	if run.Report.BudgetExhausted && priorSemanticReason == "run_budget_exhausted" {
		if st.Failed > 0 || st.Blocked > 0 || hasQuotaExhausted > 0 || hasProviderBudgetExhausted > 0 || hasUsageNotAllowed > 0 || hasProviderUnavailable > 0 || hasAttemptBudgetExhausted > 0 {
			run.Report.Semantic.Status = "unable_to_verify"
		} else {
			run.Report.Semantic.Status = "not_assessed"
		}
		run.Report.Semantic.Reason = "run_budget_exhausted"
	} else if (hasStopIntent && stopIntent.Reason == "authority_revoked") || (!hasStopIntent && priorSemanticReason == "authority_revoked") {
		run.Report.Semantic.Status = "unable_to_verify"
		run.Report.Semantic.Reason = "authority_revoked"
	} else if (hasStopIntent && stopIntent.Reason == "cancelled") || (!hasStopIntent && priorSemanticReason == "cancelled") {
		if st.Failed > 0 || st.Blocked > 0 {
			run.Report.Semantic.Status = "unable_to_verify"
		} else {
			run.Report.Semantic.Status = "not_assessed"
		}
		run.Report.Semantic.Reason = "cancelled"
	} else if priorSemanticReason == "quota_exhausted" || hasQuotaExhausted > 0 {
		run.Report.Semantic.Status = "unable_to_verify"
		run.Report.Semantic.Reason = "quota_exhausted"
	} else if priorSemanticReason == "provider_budget_exhausted" || hasProviderBudgetExhausted > 0 {
		run.Report.Semantic.Status = "unable_to_verify"
		run.Report.Semantic.Reason = "provider_budget_exhausted"
	} else if priorSemanticReason == "usage_not_allowed" || hasUsageNotAllowed > 0 {
		run.Report.Semantic.Status = "unable_to_verify"
		run.Report.Semantic.Reason = "usage_not_allowed"
	} else if priorSemanticReason == "provider_unavailable" || hasProviderUnavailable > 0 {
		run.Report.Semantic.Status = "unable_to_verify"
		run.Report.Semantic.Reason = "provider_unavailable"
	} else if priorSemanticReason == "provider_attempt_budget_exhausted" || hasAttemptBudgetExhausted > 0 {
		run.Report.Semantic.Status = "unable_to_verify"
		run.Report.Semantic.Reason = "provider_attempt_budget_exhausted"
	} else if run.Report.BudgetExhausted {
		if st.Failed > 0 || st.Blocked > 0 {
			run.Report.Semantic.Status = "unable_to_verify"
		} else {
			run.Report.Semantic.Status = "not_assessed"
		}
		run.Report.Semantic.Reason = "run_budget_exhausted"
	} else if st.Failed > 0 || st.Blocked > 0 {
		run.Report.Semantic.Status = "unable_to_verify"
		run.Report.Semantic.Reason = "structural_or_source_blocked"
	} else {
		run.Report.Semantic.Status = "not_assessed"
		run.Report.Semantic.Reason = "semantic_assessment_not_run"
	}
	return t.refreshFreshnessCounts(run)
}

const findingColumns = `finding_id,job_id,project_id,document_id,version_id,page_path,region_id,kind,origin,target_set_id,evidence_json,evidence_fingerprint,rationale,uncertainty,proposal_json,status,approval_required,reason,config_revision,permissions_revision,applied_ref_json,decided_by,decided_at,revision,created_at,updated_at`

func scanFindingRow(scan func(...any) error) (domain.Finding, error) {
	var f domain.Finding
	var doc, ver, page, reg, targetSet, decidedBy, decidedAt sql.NullString
	var evidence, proposal, applied []byte
	var approval int
	err := scan(
		&f.ID, &f.JobID, &f.ProjectID, &doc, &ver, &page, &reg,
		&f.Kind, &f.Origin, &targetSet, &evidence, &f.EvidenceFingerprint,
		&f.Rationale, &f.Uncertainty, &proposal, &f.Status, &approval,
		&f.Reason, &f.CapturedConfigRevision, &f.PermissionsRevision,
		&applied, &decidedBy, &decidedAt, &f.Revision, &f.CreatedAt, &f.UpdatedAt,
	)
	if err != nil {
		return f, err
	}
	if doc.Valid {
		s := doc.String
		f.DocumentID = &s
	}
	if ver.Valid {
		s := ver.String
		f.VersionID = &s
	}
	if page.Valid {
		s := page.String
		f.PagePath = &s
	}
	if reg.Valid {
		s := reg.String
		f.RegionID = &s
	}
	if targetSet.Valid {
		s := targetSet.String
		f.TargetSetID = &s
	}
	if decidedBy.Valid {
		s := decidedBy.String
		f.DecidedBy = &s
	}
	if decidedAt.Valid {
		s := decidedAt.String
		f.DecidedAt = &s
	}
	if len(evidence) == 0 {
		evidence = []byte("[]")
	}
	if len(proposal) == 0 {
		proposal = []byte("{}")
	}
	f.Evidence = evidence
	f.Proposal = proposal
	if len(applied) > 0 {
		f.AppliedRef = applied
	} else {
		f.AppliedRef = []byte("null")
	}
	f.ApprovalRequired = approval != 0
	f.ETag = domain.FindingETag(f)
	return f, nil
}

func (t *writeTx) PutFinding(f domain.Finding) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if f.CreatedAt == "" {
		f.CreatedAt = now
	}
	if f.UpdatedAt == "" {
		f.UpdatedAt = now
	}
	if f.Revision < 1 {
		f.Revision = 1
	}
	evidence := f.Evidence
	if len(evidence) == 0 {
		evidence = []byte("[]")
	}
	proposal := f.Proposal
	if len(proposal) == 0 {
		proposal = []byte("{}")
	}
	var applied any
	if len(f.AppliedRef) > 0 && string(f.AppliedRef) != "null" {
		applied = []byte(f.AppliedRef)
	}
	var exists bool
	if err := t.tx.QueryRowContext(t.ctx, `SELECT EXISTS(SELECT 1 FROM findings WHERE finding_id=?)`, f.ID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		if err := t.exec(`INSERT INTO findings(finding_id,job_id,project_id,document_id,version_id,page_path,region_id,kind,origin,target_set_id,evidence_json,evidence_fingerprint,rationale,uncertainty,proposal_json,status,approval_required,reason,config_revision,permissions_revision,applied_ref_json,decided_by,decided_at,revision,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			f.ID, f.JobID, f.ProjectID, nullablePtr(f.DocumentID), nullablePtr(f.VersionID),
			nullablePtr(f.PagePath), nullablePtr(f.RegionID), f.Kind, f.Origin, nullablePtr(f.TargetSetID),
			evidence, f.EvidenceFingerprint, f.Rationale, f.Uncertainty, proposal,
			f.Status, boolInt(f.ApprovalRequired), f.Reason, f.CapturedConfigRevision, f.PermissionsRevision,
			applied, nullablePtr(f.DecidedBy), nullablePtr(f.DecidedAt), f.Revision, f.CreatedAt, f.UpdatedAt,
		); err != nil {
			return err
		}
		return t.appendEvent("finding", f.ID, "finding.created", f.Revision, jsonBytes(map[string]any{"finding_id": f.ID, "job_id": f.JobID, "kind": f.Kind, "status": f.Status}))
	}
	if err := t.exec(`UPDATE findings SET evidence_json=?,rationale=?,uncertainty=?,proposal_json=?,status=?,approval_required=?,reason=?,applied_ref_json=?,decided_by=?,decided_at=?,revision=?,updated_at=? WHERE finding_id=?`,
		evidence, f.Rationale, f.Uncertainty, proposal, f.Status, boolInt(f.ApprovalRequired),
		f.Reason, applied, nullablePtr(f.DecidedBy), nullablePtr(f.DecidedAt), f.Revision, f.UpdatedAt, f.ID,
	); err != nil {
		return err
	}
	return t.appendEvent("finding", f.ID, "finding.updated", f.Revision, jsonBytes(map[string]any{"finding_id": f.ID, "job_id": f.JobID, "kind": f.Kind, "status": f.Status}))
}

func (t *writeTx) Finding(findingID string) (domain.Finding, error) {
	f, err := scanFindingRow(t.tx.QueryRowContext(t.ctx, `SELECT `+findingColumns+` FROM findings WHERE finding_id=?`, findingID).Scan)
	return f, notFound(err)
}

func (t *writeTx) FindingByFingerprint(jobID, kind, fingerprint string) (domain.Finding, bool, error) {
	f, err := scanFindingRow(t.tx.QueryRowContext(t.ctx, `SELECT `+findingColumns+` FROM findings WHERE job_id=? AND kind=? AND evidence_fingerprint=? ORDER BY created_at DESC,finding_id DESC LIMIT 1`, jobID, kind, fingerprint).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Finding{}, false, nil
	}
	if err != nil {
		return domain.Finding{}, false, err
	}
	return f, true, nil
}

func (t *writeTx) JobFindings(filter domain.FindingFilter, afterCreatedAt, afterID string) ([]domain.Finding, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 201 {
		limit = 201
	}
	rows, err := t.tx.QueryContext(t.ctx, `SELECT `+findingColumns+` FROM findings WHERE job_id=? AND (?='' OR kind=?) AND (?='' OR status=?) AND reason!='document_purged' AND NOT EXISTS(SELECT 1 FROM documents d WHERE d.document_id=findings.document_id AND d.lifecycle IN ('trash','purged')) AND NOT EXISTS(SELECT 1 FROM purged_versions pv WHERE pv.version_id=findings.version_id) AND NOT EXISTS(SELECT 1 FROM documents td WHERE td.document_id=json_extract(findings.proposal_json,'$.target_document_id') AND td.lifecycle IN ('trash','purged')) AND NOT EXISTS(SELECT 1 FROM purged_versions tpv WHERE tpv.version_id=json_extract(findings.proposal_json,'$.target_version_id')) AND NOT EXISTS(SELECT 1 FROM projects tp WHERE tp.project_id=json_extract(findings.proposal_json,'$.target_project_id') AND tp.lifecycle!='active') AND NOT EXISTS(SELECT 1 FROM documents od WHERE (od.document_id=json_extract(findings.proposal_json,'$.origin_unit.document_id') OR od.document_id IN(SELECT dv.document_id FROM document_versions dv WHERE dv.version_id=json_extract(findings.proposal_json,'$.origin_unit.version_id'))) AND od.lifecycle IN ('trash','purged')) AND NOT EXISTS(SELECT 1 FROM purged_versions opv WHERE opv.version_id=json_extract(findings.proposal_json,'$.origin_unit.version_id')) AND NOT EXISTS(SELECT 1 FROM json_each(CASE WHEN json_type(findings.evidence_json)='array' THEN findings.evidence_json ELSE '[]' END) ev WHERE json_extract(ev.value,'$.version_id') IN(SELECT pv.version_id FROM purged_versions pv UNION SELECT dv.version_id FROM document_versions dv JOIN documents d ON d.document_id=dv.document_id WHERE d.lifecycle IN ('trash','purged'))) AND (created_at>? OR (created_at=? AND finding_id>?)) ORDER BY created_at,finding_id LIMIT ?`,
		filter.JobID, filter.Kind, filter.Kind, filter.Status, filter.Status, afterCreatedAt, afterCreatedAt, afterID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Finding{}
	for rows.Next() {
		f, e := scanFindingRow(rows.Scan)
		if e != nil {
			return nil, e
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (t *writeTx) ScanFindingSummary(jobID string) (domain.ScanFindingSummary, error) {
	var s domain.ScanFindingSummary
	rows, err := t.tx.QueryContext(t.ctx, `SELECT status,count(*) FROM findings WHERE job_id=? GROUP BY status`, jobID)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return s, err
		}
		s.Total += n
		switch status {
		case "proposed":
			s.Proposed += n
		case "applied":
			s.Applied += n
		case "rejected":
			s.Rejected += n
		case "stale":
			s.Stale += n
		case "blocked":
			s.Blocked += n
		case "undone":
			s.Undone += n
		}
	}
	return s, rows.Err()
}

func (t *writeTx) ProjectDocumentsAll(projectID string) ([]domain.Document, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT document_id,project_id,title,lifecycle,coalesce(latest_version_id,''),revision FROM documents WHERE project_id=? ORDER BY document_id COLLATE BINARY`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Document{}
	for rows.Next() {
		var d domain.Document
		if err := rows.Scan(&d.ID, &d.ProjectID, &d.Title, &d.Lifecycle, &d.LatestVersionID, &d.Revision); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func normalizePathPrefix(prefix string) string {
	return strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(prefix), "/"), "/")
}

func (t *writeTx) CountVersionInventory(versionID, contentSetID, pathPrefix, regionID string) (pages, regions, entries, sources int, err error) {
	pfx := normalizePathPrefix(pathPrefix)
	if err = t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM version_pages WHERE version_id=? AND (?='' OR page_path=? OR substr(page_path,1,length(?)+1)=?||'/')`, versionID, pfx, pfx, pfx, pfx).Scan(&pages); err != nil {
		return
	}
	if err = t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM regions WHERE version_id=? AND (?='' OR page_path=? OR substr(page_path,1,length(?)+1)=?||'/') AND (?='' OR region_id=?)`, versionID, pfx, pfx, pfx, pfx, regionID, regionID).Scan(&regions); err != nil {
		return
	}
	if err = t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM version_entries WHERE content_set_id=? AND (?='' OR relative_path=? OR substr(relative_path,1,length(?)+1)=?||'/')`, contentSetID, pfx, pfx, pfx, pfx).Scan(&entries); err != nil {
		return
	}
	err = t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM version_sources WHERE version_id=?`, versionID).Scan(&sources)
	return
}

func (t *writeTx) VersionPagesAfter(versionID, pathPrefix, afterPath string, limit int) ([]domain.Page, error) {
	pfx := normalizePathPrefix(pathPrefix)
	rows, err := t.tx.QueryContext(t.ctx, `SELECT page_path,metadata FROM version_pages WHERE version_id=? AND (?='' OR page_path=? OR substr(page_path,1,length(?)+1)=?||'/') AND page_path>? COLLATE BINARY ORDER BY page_path COLLATE BINARY LIMIT ?`, versionID, pfx, pfx, pfx, pfx, afterPath, batch(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Page{}
	for rows.Next() {
		p := domain.Page{VersionID: versionID}
		if err := rows.Scan(&p.Path, &p.Metadata); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (t *writeTx) VersionRegionsAfter(versionID, pagePath, regionID, afterRegion string, limit int) ([]domain.Region, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT region_id,metadata FROM regions WHERE version_id=? AND page_path=? AND (?='' OR region_id=?) AND region_id>? COLLATE BINARY ORDER BY region_id COLLATE BINARY LIMIT ?`, versionID, pagePath, regionID, regionID, afterRegion, batch(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Region{}
	for rows.Next() {
		r := domain.Region{VersionID: versionID, PagePath: pagePath}
		if err := rows.Scan(&r.ID, &r.Metadata); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (t *writeTx) SourceCaptureByTargetSet(targetSetID string) (domain.SourceCapture, bool, error) {
	var c domain.SourceCapture
	err := t.tx.QueryRowContext(t.ctx, `SELECT capture_id,principal_id,project_id,target_set_id,state,requested_selection,config_revision,permissions_revision,captured_at,operation_id,reason FROM source_captures WHERE target_set_id=? ORDER BY captured_at DESC,capture_id DESC LIMIT 1`, targetSetID).Scan(
		&c.ID, &c.PrincipalID, &c.ProjectID, &c.TargetSetID, &c.State, &c.Selection,
		&c.ConfigRevision, &c.PermissionsRevision, &c.CapturedAt, &c.OperationID, &c.Reason,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.SourceCapture{}, false, nil
	}
	if err != nil {
		return domain.SourceCapture{}, false, err
	}
	return c, true, nil
}

func (t *writeTx) VerificationsByTargetSet(versionID, targetSetID string) ([]domain.CitationVerification, error) {
	rows, err := t.tx.QueryContext(t.ctx, "SELECT "+verificationColumns+" FROM citation_verifications WHERE version_id=? AND target_set_id=? ORDER BY checked_at,verification_id", versionID, targetSetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.CitationVerification{}
	for rows.Next() {
		v, e := scanVerification(rows.Scan)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (t *writeTx) ScanTargetSetCommitted(projectID, versionID, targetSetID string) (bool, error) {
	var ok bool
	err := t.tx.QueryRowContext(t.ctx, `SELECT EXISTS(SELECT 1 FROM scan_captured_versions WHERE project_id=? AND (?='' OR version_id=?) AND target_set_id=?)`, projectID, versionID, versionID, targetSetID).Scan(&ok)
	return ok, err
}

func (t *writeTx) CreateMaintenanceJob(j domain.Job, intent domain.MaintenanceIntent) error {
	if j.Kind != "maintenance" || j.ParentID == "" || j.ParentID != intent.ScanJobID || j.ID == "" || j.ID != intent.JobID || intent.ItemID == "" {
		return domain.ErrInvalidTarget
	}
	var scope domain.ProviderScope
	if json.Unmarshal(j.Scope, &scope) != nil || scope.Invocation == nil || scope.Invocation.Maintenance == nil || scope.Invocation.Generation != nil || scope.Invocation.Question != nil || len(scope.Invocation.Maintenance.Explanations) == 0 {
		return domain.ErrInvalidTarget
	}
	if err := t.CreateJob(j); err != nil {
		return err
	}
	if err := t.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`, intent.JobID, intent.ScanJobID, intent.ItemID, jsonBytes(intent)); err != nil {
		return err
	}
	if err := app.AuthorizeMaintenance(t, j, scope, "", ""); err != nil {
		return err
	}
	if !intent.AdmissionReady {
		if err := t.PauseProviderJob(j.ID, "source_capture_pending"); err != nil {
			return err
		}
	}
	objects, err := app.ProviderInputObjects(t, scope)
	if err != nil {
		return err
	}
	for _, object := range objects {
		if err := t.AcquirePin(domain.Pin{ID: "job-input:" + j.ID + ":exp:" + object.Hash, Kind: "job_input", OwnerID: j.ID, Hash: object.Hash}); err != nil {
			return err
		}
	}
	return nil
}

func (t *writeTx) MaintenanceIntent(jobID string) (domain.MaintenanceIntent, error) {
	var m domain.MaintenanceIntent
	var scanJobID, itemID string
	var raw []byte
	if err := t.tx.QueryRowContext(t.ctx, `SELECT scan_job_id,item_id,value FROM maintenance_intents WHERE job_id=?`, jobID).Scan(&scanJobID, &itemID, &raw); err != nil {
		return m, notFound(err)
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, err
	}
	if m.JobID == "" {
		m.JobID = jobID
		m.ScanJobID = scanJobID
		m.ItemID = itemID
	}
	if m.JobID != jobID || m.ScanJobID != scanJobID || m.ItemID != itemID {
		return m, domain.ErrContentIntegrity
	}
	return m, nil
}

func (t *writeTx) MaintenanceIntentByItem(scanJobID, itemID string) (domain.MaintenanceIntent, bool, error) {
	var jobID string
	err := t.tx.QueryRowContext(t.ctx, `SELECT job_id FROM maintenance_intents WHERE scan_job_id=? AND item_id=? ORDER BY job_id DESC LIMIT 1`, scanJobID, itemID).Scan(&jobID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.MaintenanceIntent{}, false, nil
	}
	if err != nil {
		return domain.MaintenanceIntent{}, false, err
	}
	m, err := t.MaintenanceIntent(jobID)
	if err != nil {
		return domain.MaintenanceIntent{}, false, err
	}
	return m, true, nil
}

func (t *writeTx) MaintenanceIntentsByScan(scanJobID string) ([]domain.MaintenanceIntent, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT job_id FROM maintenance_intents WHERE scan_job_id=? ORDER BY item_id ASC, job_id ASC`, scanJobID)
	if err != nil {
		return nil, err
	}
	var jobIDs []string
	for rows.Next() {
		var jid string
		if err := rows.Scan(&jid); err != nil {
			_ = rows.Close()
			return nil, err
		}
		jobIDs = append(jobIDs, jid)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	out := make([]domain.MaintenanceIntent, 0, len(jobIDs))
	for _, jid := range jobIDs {
		m, err := t.MaintenanceIntent(jid)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func (t *writeTx) UpdateMaintenanceIntent(intent domain.MaintenanceIntent) error {
	if intent.JobID == "" || intent.ScanJobID == "" || intent.ItemID == "" {
		return domain.ErrInvalidTarget
	}
	return t.exec(`UPDATE maintenance_intents SET value=? WHERE job_id=? AND scan_job_id=? AND item_id=?`, jsonBytes(intent), intent.JobID, intent.ScanJobID, intent.ItemID)
}

func (t *writeTx) AdmitMaintenanceCapture(next domain.Job, intent domain.MaintenanceIntent) error {
	old, err := t.Job(next.ID)
	if err != nil {
		return err
	}
	oldIntent, err := t.MaintenanceIntent(next.ID)
	if err != nil {
		return err
	}
	if old.Kind != "maintenance" || old.State != "paused" || old.Error != "source_capture_pending" || old.CancelRequested || oldIntent.AdmissionReady || old.AttemptGeneration != next.AttemptGeneration || intent.JobID != next.ID {
		return domain.ErrStaleWorker
	}
	before, after := old, next
	before.Scope, after.Scope = nil, nil
	before.Permissions, after.Permissions = nil, nil
	if !reflect.DeepEqual(before, after) {
		return domain.ErrInvalidTarget
	}
	attempts, err := t.ProviderAttempts(next.ID)
	if err != nil {
		return err
	}
	if len(attempts) != 0 {
		return domain.ErrReconciliation
	}
	var scope domain.ProviderScope
	if json.Unmarshal(next.Scope, &scope) != nil || scope.Invocation == nil || scope.Invocation.Maintenance == nil || len(scope.RequestSHA) != 64 {
		return domain.ErrInvalidTarget
	}
	intent.AdmissionReady = true
	if err := t.UpdateMaintenanceIntent(intent); err != nil {
		return err
	}
	if err := app.AuthorizeMaintenance(t, next, scope, "", ""); err != nil {
		return err
	}
	if err := t.exec(`UPDATE jobs SET scope=?,permissions_revisions=?,state='queued',error='',revision=revision+1 WHERE job_id=?`, next.Scope, jsonBytes(next.Permissions), next.ID); err != nil {
		return err
	}
	return t.jobUpdated(next.ID)
}

func (t *writeTx) PauseMaintenanceCapture(jobID, reason string, limitations []domain.MaintenanceLimitation) error {
	j, err := t.Job(jobID)
	if err != nil {
		return err
	}
	intent, err := t.MaintenanceIntent(jobID)
	if err != nil {
		return err
	}
	if j.Kind != "maintenance" || j.State != "paused" || j.Error != "source_capture_pending" || j.CancelRequested || intent.AdmissionReady {
		return domain.ErrStaleWorker
	}
	intent.Limitations = append(intent.Limitations, limitations...)
	if err := t.UpdateMaintenanceIntent(intent); err != nil {
		return err
	}
	if err := t.exec(`DELETE FROM object_pins WHERE owner_kind='job_input' AND owner_id=? AND pin_id NOT GLOB 'job-input:*:exp:*'`, jobID); err != nil {
		return err
	}
	return t.PauseProviderJob(jobID, reason)
}

func (t *writeTx) RecordPreparedMaintenanceOutput(jobID, attemptID string, output json.RawMessage) error {
	a, err := t.ProviderAttempt(attemptID)
	if err != nil {
		return err
	}
	if a.JobID != jobID || a.State != "result_saved" {
		return domain.ErrStaleWorker
	}
	intent, err := t.MaintenanceIntent(jobID)
	if err != nil {
		return err
	}
	if len(intent.PreparedOutputJSON) > 0 {
		if intent.PreparedAttemptID == attemptID && string(intent.PreparedOutputJSON) == string(output) {
			return nil
		}
		return domain.ErrConflict
	}
	intent.PreparedAttemptID = attemptID
	intent.PreparedOutputJSON = output
	return t.UpdateMaintenanceIntent(intent)
}

func (t *writeTx) ScanProviderAttemptCount(scanJobID, excludeAttemptID string) (int, error) {
	var n int
	err := t.tx.QueryRowContext(t.ctx, `WITH child_jobs AS (
		SELECT j.job_id
		FROM jobs j
		WHERE j.parent_id=? AND (j.kind='maintenance' OR (j.kind='generation' AND EXISTS(SELECT 1 FROM finding_generations fg WHERE fg.job_id=j.job_id AND fg.admission_kind='scan_policy')))
	), dispatched_attempts AS (
		SELECT a.attempt_id FROM provider_attempts a JOIN child_jobs c ON c.job_id=a.job_id WHERE a.may_have_dispatched=1 AND (?='' OR a.attempt_id!=?)
		UNION
		SELECT o.attempt_id FROM provider_orphans o WHERE (json_extract(o.value,'$.job_id') IN (SELECT job_id FROM child_jobs) OR o.attempt_id IN (SELECT prior_attempt_id FROM provider_linked_retry_authorizations WHERE job_id IN (SELECT job_id FROM child_jobs) AND decision='reconcile_only')) AND (?='' OR o.attempt_id!=?) AND (coalesce(json_extract(o.value,'$.may_have_dispatched'),1)!=0 OR o.state IN ('dispatching','running','outcome_unknown'))
	) SELECT count(*) FROM dispatched_attempts`, scanJobID, excludeAttemptID, excludeAttemptID, excludeAttemptID, excludeAttemptID).Scan(&n)
	return n, err
}

func (t *writeTx) ScanMaintenanceChildrenAfter(scanJobID, afterItemID string, afterRowID int64, limit int) ([]string, string, int64, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT job_id, item_id, rowid FROM maintenance_intents WHERE scan_job_id=? AND (item_id, rowid)>(?, ?) ORDER BY item_id ASC, rowid ASC LIMIT ?`, scanJobID, afterItemID, afterRowID, batch(limit))
	if err != nil {
		return nil, afterItemID, afterRowID, err
	}
	var ids []string
	nextItem := afterItemID
	nextRow := afterRowID
	for rows.Next() {
		var id, itemID string
		var rowID int64
		if err := rows.Scan(&id, &itemID, &rowID); err != nil {
			_ = rows.Close()
			return nil, afterItemID, afterRowID, err
		}
		ids = append(ids, id)
		nextItem = itemID
		nextRow = rowID
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, afterItemID, afterRowID, err
	}
	return ids, nextItem, nextRow, nil
}

func (t *writeTx) ScanGenerationChildrenAfter(scanJobID, afterDraftID string, limit int) ([]string, string, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT job_id, draft_id FROM finding_generations WHERE scan_job_id=? AND draft_id>? AND admission_kind='scan_policy' ORDER BY draft_id ASC LIMIT ?`, scanJobID, afterDraftID, batch(limit))
	if err != nil {
		return nil, afterDraftID, err
	}
	var ids []string
	nextDraft := afterDraftID
	for rows.Next() {
		var id, draftID string
		if err := rows.Scan(&id, &draftID); err != nil {
			_ = rows.Close()
			return nil, afterDraftID, err
		}
		ids = append(ids, id)
		nextDraft = draftID
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, afterDraftID, err
	}
	return ids, nextDraft, nil
}

func (t *writeTx) RequestScanChildCancel(jobID string) (domain.Job, error) {
	if jobID == "" {
		return domain.Job{}, nil
	}
	j, err := jobRow(t.ctx, t.tx, jobID)
	if err != nil {
		return j, err
	}
	if terminal(j.State) {
		return j, nil
	}
	if !domain.ProviderJob(j.Kind) {
		if j.State == "interrupted" {
			if err := t.ReconcileJob(j.ID); err != nil {
				return j, err
			}
			j, err = jobRow(t.ctx, t.tx, jobID)
			if err != nil {
				return j, err
			}
		}
		if !j.CancelRequested {
			if _, err := t.CancelJob(j.ID); err != nil {
				return j, err
			}
			j, err = jobRow(t.ctx, t.tx, jobID)
			if err != nil {
				return j, err
			}
		}
		if !terminal(j.State) {
			if err := t.ConfirmStop(j.ID, j.AttemptGeneration); err != nil {
				return j, err
			}
			j, err = jobRow(t.ctx, t.tx, jobID)
			if err != nil {
				return j, err
			}
		}
		return j, nil
	}
	if j.State == "interrupted" && !j.CancelRequested {
		if err := t.ReconcileJob(j.ID); err != nil {
			return j, err
		}
		j, err = jobRow(t.ctx, t.tx, jobID)
		if err != nil {
			return j, err
		}
	}
	if !j.CancelRequested {
		j.CancelRequested = true
		j.AttemptGeneration++
		j.State = "cancelling"
		if j.Error == "outcome_unknown" {
			j.Error = ""
		}
		j.Revision++
		if err := t.exec(`UPDATE jobs SET state='cancelling',cancel_requested=1,attempt_generation=?,error=?,revision=revision+1 WHERE job_id=?`, j.AttemptGeneration, j.Error, j.ID); err != nil {
			return j, err
		}
		return j, t.jobUpdated(j.ID)
	}
	if j.State != "cancelling" && j.State != "interrupted" && j.State != "paused" && j.State != "reconciling" {
		return j, domain.ErrStaleWorker
	}
	if j.State == "interrupted" {
		nextState := "cancelling"
		if j.Error == "outcome_unknown" {
			nextState = "paused"
		}
		if err := t.exec(`UPDATE jobs SET state=?,revision=revision+1 WHERE job_id=? AND state='interrupted' AND cancel_requested=1`, nextState, j.ID); err != nil {
			return j, err
		}
		j.State = nextState
		j.Revision++
		return j, t.jobUpdated(j.ID)
	}
	if j.State != "cancelling" && !(j.State == "paused" && j.Error == "outcome_unknown") {
		if err := t.exec(`UPDATE jobs SET state='cancelling',revision=revision+1 WHERE job_id=? AND cancel_requested=1`, j.ID); err != nil {
			return j, err
		}
		j.State = "cancelling"
		j.Revision++
		return j, t.jobUpdated(j.ID)
	}
	return j, nil
}

func (t *writeTx) pauseScanChildOutcomeUnknown(jobID string) error {
	j, err := jobRow(t.ctx, t.tx, jobID)
	if err != nil {
		return err
	}
	if terminal(j.State) || (j.State == "paused" && j.Error == "outcome_unknown") {
		return nil
	}
	if err := t.exec(`UPDATE jobs SET state='paused',error='outcome_unknown',revision=revision+1 WHERE job_id=?`, jobID); err != nil {
		return err
	}
	return t.jobUpdated(jobID)
}

func (t *writeTx) providerRevisionUpdated(id string) error {
	if e := t.exec(`UPDATE jobs SET revision=revision+1 WHERE job_id=?`, id); e != nil {
		return e
	}
	if e := t.jobUpdated(id); e != nil {
		return e
	}
	var kind, parentID string
	if e := t.tx.QueryRowContext(t.ctx, `SELECT kind,coalesce(parent_id,'') FROM jobs WHERE job_id=?`, id).Scan(&kind, &parentID); e == nil && (kind == "maintenance" || kind == "generation") && parentID != "" {
		if e := t.exec(`UPDATE jobs SET revision=revision+1 WHERE job_id=?`, parentID); e != nil {
			return e
		}
		if e := t.jobUpdated(parentID); e != nil {
			return e
		}
	}
	return nil
}

func (t *writeTx) settlePreparedScanChildAttempt(jobID, attemptID string, hasOrphan bool) error {
	if hasOrphan {
		if err := t.observeRetainedOrphan(attemptID, "cancelled", "", "", "cancel_before_dispatch"); err != nil {
			return err
		}
	}
	res, err := t.tx.ExecContext(t.ctx, `UPDATE provider_attempts SET state='cancelled',reason='cancel_before_dispatch' WHERE attempt_id=? AND job_id=? AND state='prepared' AND may_have_dispatched=0`, attemptID, jobID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n > 0 || hasOrphan {
		return t.providerRevisionUpdated(jobID)
	}
	return nil
}

func (t *writeTx) StepScanChildInspectCancelEvidence(jobID, subCursor string, limit int) (nextSubCursor string, done bool, used int, err error) {
	if limit < 1 {
		limit = 1
	}
	j, err := t.RequestScanChildCancel(jobID)
	if err != nil || j.ID == "" || terminal(j.State) || !domain.ProviderJob(j.Kind) {
		return "", true, 1, err
	}
	if subCursor == "" || strings.HasPrefix(subCursor, "a|") {
		var afterGen int64
		if strings.HasPrefix(subCursor, "a|") {
			afterGen, _ = strconv.ParseInt(subCursor[2:], 10, 64)
		}
		pageLimit := batch(limit)
		rows, err := t.tx.QueryContext(t.ctx, `SELECT attempt_id,attempt_generation,state,may_have_dispatched FROM provider_attempts WHERE job_id=? AND attempt_generation>? ORDER BY attempt_generation ASC LIMIT ?`, jobID, afterGen, pageLimit)
		if err != nil {
			return "", false, used, err
		}
		type localAttemptRow struct {
			id                string
			gen               int64
			state             string
			mayHaveDispatched bool
		}
		var localRows []localAttemptRow
		for rows.Next() {
			var r localAttemptRow
			var dispatched int
			if err := rows.Scan(&r.id, &r.gen, &r.state, &dispatched); err != nil {
				_ = rows.Close()
				return "", false, used, err
			}
			r.mayHaveDispatched = dispatched != 0
			localRows = append(localRows, r)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return "", false, used, err
		}
		hasUnknown := false
		for _, r := range localRows {
			used++
			afterGen = r.gen
			var orphanState string
			var orphanRaw []byte
			oErr := t.tx.QueryRowContext(t.ctx, `SELECT state,value FROM provider_orphans WHERE attempt_id=?`, r.id).Scan(&orphanState, &orphanRaw)
			if oErr != nil && !errors.Is(oErr, sql.ErrNoRows) {
				return "", false, used, oErr
			}
			hasOrphan := oErr == nil
			if hasOrphan {
				var fact providerRestoreFact
				if err := json.Unmarshal(orphanRaw, &fact); err != nil {
					return "", false, used, err
				}
				if orphanState == "dispatching" || orphanState == "running" || orphanState == "outcome_unknown" || hasProviderConflict(fact.Conflict) || r.state == "dispatching" || r.state == "running" || r.state == "outcome_unknown" {
					hasUnknown = true
				} else if r.state == "prepared" && !r.mayHaveDispatched && orphanState == "prepared" {
					if err := t.settlePreparedScanChildAttempt(jobID, r.id, true); err != nil {
						return "", false, used, err
					}
				}
			} else {
				if r.state == "dispatching" || r.state == "running" || r.state == "outcome_unknown" {
					hasUnknown = true
				} else if r.state == "prepared" && !r.mayHaveDispatched {
					if err := t.settlePreparedScanChildAttempt(jobID, r.id, false); err != nil {
						return "", false, used, err
					}
				}
			}
		}
		if hasUnknown {
			if err := t.pauseScanChildOutcomeUnknown(jobID); err != nil {
				return "", false, used, err
			}
		}
		if len(localRows) == pageLimit {
			var more int
			if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM provider_attempts WHERE job_id=? AND attempt_generation>? LIMIT 1)`, jobID, afterGen).Scan(&more); err != nil {
				return "", false, used, err
			}
			if more > 0 {
				return fmt.Sprintf("a|%d", afterGen), false, used, nil
			}
		}
		if used >= limit {
			var moreLinked int
			if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM provider_linked_retry_authorizations WHERE job_id=? AND prior_attempt_id>'' LIMIT 1)`, jobID).Scan(&moreLinked); err != nil {
				return "", false, used, err
			}
			if moreLinked > 0 {
				return "l|", false, used, nil
			}
			if used == 0 {
				used = 1
			}
			return "", true, used, nil
		}
		subCursor = "l|"
	}

	afterPriorID := ""
	if strings.HasPrefix(subCursor, "l|") {
		afterPriorID = subCursor[2:]
	}
	remLimit := limit - used
	if remLimit < 1 {
		remLimit = 1
	}
	remLimit = batch(remLimit)
	lRows, err := t.tx.QueryContext(t.ctx, `SELECT prior_attempt_id,decision FROM provider_linked_retry_authorizations WHERE job_id=? AND prior_attempt_id>? ORDER BY prior_attempt_id ASC LIMIT ?`, jobID, afterPriorID, remLimit)
	if err != nil {
		return "", false, used, err
	}
	type linkedAuthRow struct {
		priorID  string
		decision string
	}
	var linkedRows []linkedAuthRow
	for lRows.Next() {
		var r linkedAuthRow
		if err := lRows.Scan(&r.priorID, &r.decision); err != nil {
			_ = lRows.Close()
			return "", false, used, err
		}
		linkedRows = append(linkedRows, r)
	}
	if err := errors.Join(lRows.Err(), lRows.Close()); err != nil {
		return "", false, used, err
	}
	hasUnknown := false
	for _, lr := range linkedRows {
		used++
		afterPriorID = lr.priorID
		if lr.decision != "reconcile_only" {
			continue
		}
		pid := lr.priorID
		var orphanState string
		var orphanRaw []byte
		oErr := t.tx.QueryRowContext(t.ctx, `SELECT state,value FROM provider_orphans WHERE attempt_id=?`, pid).Scan(&orphanState, &orphanRaw)
		if oErr != nil && !errors.Is(oErr, sql.ErrNoRows) {
			return "", false, used, oErr
		}
		if oErr == nil {
			var fact providerRestoreFact
			if err := json.Unmarshal(orphanRaw, &fact); err != nil {
				return "", false, used, err
			}
			if orphanState == "dispatching" || orphanState == "running" || orphanState == "outcome_unknown" || hasProviderConflict(fact.Conflict) {
				hasUnknown = true
			}
		}
		var localState string
		lErr := t.tx.QueryRowContext(t.ctx, `SELECT state FROM provider_attempts WHERE attempt_id=?`, pid).Scan(&localState)
		if lErr != nil && !errors.Is(lErr, sql.ErrNoRows) {
			return "", false, used, lErr
		}
		if lErr == nil && (localState == "dispatching" || localState == "running" || localState == "outcome_unknown") {
			hasUnknown = true
		}
	}
	if hasUnknown {
		if err := t.pauseScanChildOutcomeUnknown(jobID); err != nil {
			return "", false, used, err
		}
	}
	if len(linkedRows) == remLimit {
		var more int
		if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM provider_linked_retry_authorizations WHERE job_id=? AND prior_attempt_id>? LIMIT 1)`, jobID, afterPriorID).Scan(&more); err != nil {
			return "", false, used, err
		}
		if more > 0 {
			return fmt.Sprintf("l|%s", afterPriorID), false, used, nil
		}
	}
	if used == 0 {
		used = 1
	}
	return "", true, used, nil
}

func (t *writeTx) isScanProviderChild(scanJobID, childJobID string) (bool, error) {
	if scanJobID == "" || childJobID == "" {
		return false, nil
	}
	var sID string
	err := t.tx.QueryRowContext(t.ctx, `SELECT scan_job_id FROM maintenance_intents WHERE job_id=?`, childJobID).Scan(&sID)
	if err == nil {
		return sID == scanJobID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	var admissionKind string
	err = t.tx.QueryRowContext(t.ctx, `SELECT scan_job_id,admission_kind FROM finding_generations WHERE job_id=?`, childJobID).Scan(&sID, &admissionKind)
	if err == nil {
		return sID == scanJobID && admissionKind == "scan_policy", nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	j, jErr := jobRow(t.ctx, t.tx, childJobID)
	if jErr == nil && j.ParentID == scanJobID && j.Kind == "maintenance" {
		return true, nil
	}
	return false, nil
}

func (t *writeTx) StepScanCancelOrphans(scanJobID, afterAttemptID string, limit int) (nextAttemptID string, done bool, used int, err error) {
	if limit < 1 {
		limit = 1
	}
	pageLimit := batch(limit)
	rows, err := t.tx.QueryContext(t.ctx, `SELECT attempt_id,state,coalesce(json_extract(value,'$.job_id'),''),value FROM provider_orphans WHERE attempt_id>? ORDER BY attempt_id ASC LIMIT ?`, afterAttemptID, pageLimit)
	if err != nil {
		return afterAttemptID, false, 0, err
	}
	type orphanRow struct {
		id    string
		state string
		jobID string
		raw   []byte
	}
	var list []orphanRow
	for rows.Next() {
		var r orphanRow
		if err := rows.Scan(&r.id, &r.state, &r.jobID, &r.raw); err != nil {
			_ = rows.Close()
			return afterAttemptID, false, 0, err
		}
		list = append(list, r)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return afterAttemptID, false, 0, err
	}
	nextAttemptID = afterAttemptID
	for _, r := range list {
		used++
		nextAttemptID = r.id
		if r.jobID == "" {
			continue
		}
		isChild, err := t.isScanProviderChild(scanJobID, r.jobID)
		if err != nil {
			return nextAttemptID, false, used, err
		}
		if !isChild {
			continue
		}
		if _, err := t.RequestScanChildCancel(r.jobID); err != nil {
			return nextAttemptID, false, used, err
		}
		var fact providerRestoreFact
		if err := json.Unmarshal(r.raw, &fact); err != nil {
			return nextAttemptID, false, used, err
		}
		if r.state == "dispatching" || r.state == "running" || r.state == "outcome_unknown" || hasProviderConflict(fact.Conflict) {
			if err := t.pauseScanChildOutcomeUnknown(r.jobID); err != nil {
				return nextAttemptID, false, used, err
			}
		} else if r.state == "prepared" {
			if err := t.settlePreparedScanChildAttempt(r.jobID, r.id, true); err != nil {
				return nextAttemptID, false, used, err
			}
		}
	}
	if len(list) == pageLimit {
		var more int
		if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM provider_orphans WHERE attempt_id>? LIMIT 1)`, nextAttemptID).Scan(&more); err != nil {
			return nextAttemptID, false, used, err
		}
		if more > 0 {
			return nextAttemptID, false, used, nil
		}
	}
	return nextAttemptID, true, used, nil
}

type ownedPinRecord struct {
	pinID string
	hash  string
}

func (t *writeTx) stepDeleteSettledOrphanInputPins(fact providerRestoreFact, startPin string, remBudget int) (string, bool, int, error) {
	settled, err := t.orphanInputsSettled(fact)
	if err != nil || !settled {
		return "", true, 0, err
	}
	lowerPin := "provider-orphan:" + fact.ID + ":"
	if startPin != "" {
		lowerPin = startPin
	}
	upperPin := "provider-orphan:" + fact.ID + ";"
	resExact := "provider-orphan:" + fact.ID + ":result"
	resLower := "provider-orphan:" + fact.ID + ":result:"
	resUpper := "provider-orphan:" + fact.ID + ":result;"
	if remBudget <= 0 {
		var more int
		if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM object_pins WHERE pin_id>? AND pin_id<? AND owner_kind='provider_orphan' AND owner_id=? AND pin_id!=? AND NOT (pin_id>=? AND pin_id<?) LIMIT 1)`, lowerPin, upperPin, fact.ID, resExact, resLower, resUpper).Scan(&more); err != nil {
			return startPin, false, 0, err
		}
		if more > 0 {
			return startPin, false, 0, nil
		}
		return "", true, 0, nil
	}
	pinLimit := batch(remBudget)
	pRows, err := t.tx.QueryContext(t.ctx, `SELECT pin_id,content_hash FROM object_pins WHERE pin_id>? AND pin_id<? AND owner_kind='provider_orphan' AND owner_id=? AND pin_id!=? AND NOT (pin_id>=? AND pin_id<?) ORDER BY pin_id ASC LIMIT ?`, lowerPin, upperPin, fact.ID, resExact, resLower, resUpper, pinLimit)
	if err != nil {
		return startPin, false, 0, err
	}
	var pins []ownedPinRecord
	for pRows.Next() {
		var pr ownedPinRecord
		if err := pRows.Scan(&pr.pinID, &pr.hash); err != nil {
			_ = pRows.Close()
			return startPin, false, 0, err
		}
		pins = append(pins, pr)
	}
	if err := errors.Join(pRows.Err(), pRows.Close()); err != nil {
		return startPin, false, 0, err
	}
	lastPin := startPin
	deleted := 0
	for _, pr := range pins {
		if err := t.exec(`DELETE FROM object_pins WHERE pin_id=? AND owner_kind='provider_orphan' AND owner_id=? AND content_hash=?`, pr.pinID, fact.ID, pr.hash); err != nil {
			return lastPin, false, deleted, err
		}
		deleted++
		lastPin = pr.pinID
	}
	if len(pins) == pinLimit {
		var more int
		if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM object_pins WHERE pin_id>? AND pin_id<? AND owner_kind='provider_orphan' AND owner_id=? AND pin_id!=? AND NOT (pin_id>=? AND pin_id<?) LIMIT 1)`, lastPin, upperPin, fact.ID, resExact, resLower, resUpper).Scan(&more); err != nil {
			return lastPin, false, deleted, err
		}
		if more > 0 {
			return lastPin, false, deleted, nil
		}
	}
	return "", true, deleted, nil
}

func (t *writeTx) childHasUnresolvedProviderWork(jobID string) (bool, error) {
	if jobID == "" {
		return false, nil
	}
	var exists int
	err := t.tx.QueryRowContext(t.ctx, `SELECT CASE WHEN
		EXISTS(SELECT 1 FROM resource_revisions WHERE resource_kind='restore_job_hold' AND resource_id=?)
		OR EXISTS(SELECT 1 FROM provider_attempts WHERE job_id=? AND state IN ('dispatching','running','outcome_unknown'))
		OR EXISTS(SELECT 1 FROM provider_reconcile_intents WHERE job_id=? AND state IN ('pending','executing'))
		OR EXISTS(SELECT 1 FROM provider_orphans WHERE (coalesce(json_extract(value,'$.job_id'),'')=? OR attempt_id IN (SELECT prior_attempt_id FROM provider_linked_retry_authorizations WHERE job_id=? AND decision='reconcile_only')) AND (state IN ('dispatching','running','outcome_unknown') OR json_type(value,'$.conflicting_prior_fact')='object' OR coalesce(json_extract(value,'$.conflict'),'')!=''))
		OR EXISTS(SELECT 1 FROM provider_linked_retry_authorizations l JOIN provider_attempts a ON a.attempt_id=l.prior_attempt_id WHERE l.job_id=? AND l.decision='reconcile_only' AND a.state IN ('dispatching','running','outcome_unknown'))
		THEN 1 ELSE 0 END`, jobID, jobID, jobID, jobID, jobID, jobID).Scan(&exists)
	return exists != 0, err
}

func (t *writeTx) markTypedChildCleanupPending(isTypedChild bool, scanParentID string, stopIntent domain.ScanStopIntent) error {
	if !isTypedChild || scanParentID == "" || stopIntent.ChildCleanupPending {
		return nil
	}
	stopIntent.ChildCleanupPending = true
	return app.PutScanStopIntent(t, scanParentID, stopIntent)
}

func (t *writeTx) markTypedScanChildCleanupPending(scanJobID string) error {
	if scanJobID == "" {
		return nil
	}
	stopIntent, hasStop, err := app.ScanStopIntent(t, scanJobID)
	if err != nil || !hasStop || stopIntent.ChildCleanupPending {
		return err
	}
	pRun, rErr := t.ScanRun(scanJobID)
	if rErr != nil {
		if errors.Is(rErr, domain.ErrNotFound) {
			return nil
		}
		return rErr
	}
	if !app.IsScheduledScanOrigin(pRun) {
		return nil
	}
	stopIntent.ChildCleanupPending = true
	return app.PutScanStopIntent(t, scanJobID, stopIntent)
}

func (t *writeTx) StepScanChildSettleAndReleasePins(jobID, subCursor string, limit int) (nextSubCursor string, done bool, used int, err error) {
	if limit < 1 {
		limit = 1
	}
	j, err := jobRow(t.ctx, t.tx, jobID)
	if err != nil {
		return "", false, 0, err
	}
	if j.State == "interrupted" && j.CancelRequested && j.Error == "outcome_unknown" {
		if err := t.exec(`UPDATE jobs SET state='paused',revision=revision+1 WHERE job_id=? AND state='interrupted' AND cancel_requested=1`, jobID); err != nil {
			return "", false, 0, err
		}
		if err := t.jobUpdated(jobID); err != nil {
			return "", false, 0, err
		}
		isTypedChild, scanParentID, stopIntent, sErr := t.isStopFencedScheduledScanChild(jobID)
		if sErr != nil {
			return "", false, 0, sErr
		}
		if err := t.markTypedChildCleanupPending(isTypedChild, scanParentID, stopIntent); err != nil {
			return "", false, 0, err
		}
		return "", true, 1, nil
	}
	isTypedChild, scanParentID, stopIntent, sErr := t.isStopFencedScheduledScanChild(jobID)
	if sErr != nil {
		return "", false, 0, sErr
	}
	if (j.State == "completed" || j.State == "failed") && !isTypedChild {
		return "", true, 1, nil
	}
	if isTypedChild || j.State == "paused" {
		hasUnresolved, uErr := t.childHasUnresolvedProviderWork(jobID)
		if uErr != nil {
			return "", false, 0, uErr
		}
		if hasUnresolved {
			if err := t.markTypedChildCleanupPending(isTypedChild, scanParentID, stopIntent); err != nil {
				return "", false, 0, err
			}
			return "", true, 1, nil
		}
	}
	if j.State == "completed" || j.State == "failed" {
		return t.stepReleaseTerminalChildInputPins(jobID, subCursor, limit)
	}
	if j.State == "paused" {
		if err := t.exec(`UPDATE provider_attempts SET state='cancelled',reason='cancel_before_dispatch' WHERE job_id=? AND state='prepared' AND may_have_dispatched=0`, jobID); err != nil {
			return "", false, 0, err
		}
	}
	if j.State != "cancelled" {
		if isTypedChild {
			childErrReason := stopIntent.Reason
			if childErrReason == "" {
				childErrReason = "cancelled"
			}
			if err := t.exec(`UPDATE jobs SET state='cancelled',error=?,finished_at=coalesce(finished_at,?),revision=revision+1 WHERE job_id=?`, childErrReason, t.nowStamp(), jobID); err != nil {
				return "", false, 0, err
			}
		} else {
			if err := t.exec(`UPDATE jobs SET state='cancelled',finished_at=coalesce(finished_at,?),revision=revision+1 WHERE job_id=?`, t.nowStamp(), jobID); err != nil {
				return "", false, 0, err
			}
		}
		if err := t.jobUpdated(jobID); err != nil {
			return "", false, 0, err
		}
	}
	return t.stepReleaseTerminalChildInputPins(jobID, subCursor, limit)
}

func (t *writeTx) stepReleaseTerminalChildInputPins(jobID, subCursor string, limit int) (nextSubCursor string, done bool, used int, err error) {
	j, err := jobRow(t.ctx, t.tx, jobID)
	if err != nil {
		return "", false, 0, err
	}
	if !terminal(j.State) {
		return "", true, 0, nil
	}

	type attPair struct {
		id    string
		gen   int64
		state string
	}

	mode := "p"
	var afterGen, curGen int64
	var afterPinID string
	switch {
	case strings.HasPrefix(subCursor, "g|"):
		mode = "g"
		afterPinID = subCursor[2:]
	case strings.HasPrefix(subCursor, "o|"):
		mode = "o"
		afterPinID = subCursor[2:]
	case strings.HasPrefix(subCursor, "j|"):
		mode = "j"
		afterPinID = subCursor[2:]
	case strings.HasPrefix(subCursor, "a|"):
		mode = "a"
		rest := subCursor[2:]
		if idx := strings.IndexByte(rest, '|'); idx >= 0 {
			curGen, _ = strconv.ParseInt(rest[:idx], 10, 64)
			afterPinID = rest[idx+1:]
		} else {
			curGen, _ = strconv.ParseInt(rest, 10, 64)
		}
	case strings.HasPrefix(subCursor, "p|"):
		rest := subCursor[2:]
		if idx := strings.IndexByte(rest, '|'); idx >= 0 {
			afterGen, _ = strconv.ParseInt(rest[:idx], 10, 64)
			afterPinID = rest[idx+1:]
		} else {
			afterGen, _ = strconv.ParseInt(rest, 10, 64)
		}
		if afterPinID != "" {
			mode = "a"
			curGen = afterGen + 1
		}
	}

	var curAtt attPair
	for mode == "p" || mode == "a" {
		if mode == "p" {
			if used >= limit {
				var moreAtts int
				if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM provider_attempts WHERE job_id=? AND attempt_generation>? LIMIT 1)`, jobID, afterGen).Scan(&moreAtts); err != nil {
					return "", false, used, err
				}
				if moreAtts > 0 {
					return fmt.Sprintf("p|%d|", afterGen), false, used, nil
				}
				mode = "j"
				afterPinID = ""
				break
			}
			var ap attPair
			qErr := t.tx.QueryRowContext(t.ctx, `SELECT attempt_id,attempt_generation,state FROM provider_attempts WHERE job_id=? AND attempt_generation>? ORDER BY attempt_generation ASC LIMIT 1`, jobID, afterGen).Scan(&ap.id, &ap.gen, &ap.state)
			if errors.Is(qErr, sql.ErrNoRows) {
				mode = "j"
				afterPinID = ""
				break
			}
			if qErr != nil {
				return "", false, used, qErr
			}
			used++
			curAtt = ap
			curGen = ap.gen
			afterPinID = ""
			mode = "a"
		}

		if curAtt.id == "" {
			qErr := t.tx.QueryRowContext(t.ctx, `SELECT attempt_id,attempt_generation,state FROM provider_attempts WHERE job_id=? AND attempt_generation=? LIMIT 1`, jobID, curGen).Scan(&curAtt.id, &curAtt.gen, &curAtt.state)
			if errors.Is(qErr, sql.ErrNoRows) {
				afterGen = curGen
				afterPinID = ""
				curAtt = attPair{}
				mode = "p"
				continue
			}
			if qErr != nil {
				return "", false, used, qErr
			}
		}
		if curAtt.state == "prepared" || curAtt.state == "dispatching" || curAtt.state == "running" || curAtt.state == "outcome_unknown" {
			return "", true, used, nil
		}
		if !strings.HasPrefix(afterPinID, "provider-orphan:") {
			lowerPin := curAtt.id + ":"
			if afterPinID != "" {
				lowerPin = afterPinID
			}
			upperPin := curAtt.id + ";"
			resultPin := curAtt.id + ":result"
			pinBudget := limit - used
			if pinBudget <= 0 {
				var morePins int
				if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM object_pins WHERE pin_id>? AND pin_id<? AND owner_kind='provider_attempt' AND owner_id=? AND pin_id!=? LIMIT 1)`, lowerPin, upperPin, curAtt.id, resultPin).Scan(&morePins); err != nil {
					return "", false, used, err
				}
				if morePins > 0 {
					return fmt.Sprintf("a|%d|%s", curGen, afterPinID), false, used, nil
				}
			} else {
				pinLimit := batch(pinBudget)
				pRows, err := t.tx.QueryContext(t.ctx, `SELECT pin_id,content_hash FROM object_pins WHERE pin_id>? AND pin_id<? AND owner_kind='provider_attempt' AND owner_id=? AND pin_id!=? ORDER BY pin_id ASC LIMIT ?`, lowerPin, upperPin, curAtt.id, resultPin, pinLimit)
				if err != nil {
					return "", false, used, err
				}
				var pins []ownedPinRecord
				for pRows.Next() {
					var pr ownedPinRecord
					if err := pRows.Scan(&pr.pinID, &pr.hash); err != nil {
						_ = pRows.Close()
						return "", false, used, err
					}
					pins = append(pins, pr)
				}
				if err := errors.Join(pRows.Err(), pRows.Close()); err != nil {
					return "", false, used, err
				}
				for _, pr := range pins {
					if err := t.exec(`DELETE FROM object_pins WHERE pin_id=? AND owner_kind='provider_attempt' AND owner_id=? AND content_hash=?`, pr.pinID, curAtt.id, pr.hash); err != nil {
						return "", false, used, err
					}
					used++
					afterPinID = pr.pinID
				}
				if len(pins) == pinLimit {
					var morePins int
					if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM object_pins WHERE pin_id>? AND pin_id<? AND owner_kind='provider_attempt' AND owner_id=? AND pin_id!=? LIMIT 1)`, afterPinID, upperPin, curAtt.id, resultPin).Scan(&morePins); err != nil {
						return "", false, used, err
					}
					if morePins > 0 {
						return fmt.Sprintf("a|%d|%s", curGen, afterPinID), false, used, nil
					}
				}
			}
			afterPinID = ""
		}

		var orphanState string
		var orphanRaw []byte
		oErr := t.tx.QueryRowContext(t.ctx, `SELECT state,value FROM provider_orphans WHERE attempt_id=?`, curAtt.id).Scan(&orphanState, &orphanRaw)
		if oErr != nil && !errors.Is(oErr, sql.ErrNoRows) {
			return "", false, used, oErr
		}
		if oErr == nil {
			var fact providerRestoreFact
			if err := json.Unmarshal(orphanRaw, &fact); err != nil {
				return "", false, used, err
			}
			if orphanState == "dispatching" || orphanState == "running" || orphanState == "outcome_unknown" || hasProviderConflict(fact.Conflict) {
				return "", true, used, nil
			}
			startOrphanPin := ""
			if strings.HasPrefix(afterPinID, "provider-orphan:") {
				startOrphanPin = afterPinID
			}
			lastOPin, oDone, oDeleted, err := t.stepDeleteSettledOrphanInputPins(fact, startOrphanPin, limit-used)
			used += oDeleted
			if err != nil {
				return "", false, used, err
			}
			if !oDone {
				if lastOPin == "" {
					lastOPin = "provider-orphan:" + fact.ID + ":"
				}
				return fmt.Sprintf("a|%d|%s", curGen, lastOPin), false, used, nil
			}
		}
		afterGen = curGen
		afterPinID = ""
		curAtt = attPair{}
		mode = "p"
	}

	if mode == "j" {
		afterJobPinID := afterPinID
		lowerJobPin := "job-input:" + jobID + ":"
		if afterJobPinID != "" {
			lowerJobPin = afterJobPinID
		}
		upperJobPin := "job-input:" + jobID + ";"
		rem := limit - used
		if rem <= 0 {
			var moreJobPins int
			if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM object_pins WHERE pin_id>? AND pin_id<? AND owner_kind='job_input' AND owner_id=? LIMIT 1)`, lowerJobPin, upperJobPin, jobID).Scan(&moreJobPins); err != nil {
				return "", false, used, err
			}
			if moreJobPins > 0 {
				return fmt.Sprintf("j|%s", afterJobPinID), false, used, nil
			}
			mode = "o"
			afterPinID = ""
		} else {
			jobPinLimit := batch(rem)
			jpRows, err := t.tx.QueryContext(t.ctx, `SELECT pin_id,content_hash FROM object_pins WHERE pin_id>? AND pin_id<? AND owner_kind='job_input' AND owner_id=? ORDER BY pin_id ASC LIMIT ?`, lowerJobPin, upperJobPin, jobID, jobPinLimit)
			if err != nil {
				return "", false, used, err
			}
			var jobPins []ownedPinRecord
			for jpRows.Next() {
				var pr ownedPinRecord
				if err := jpRows.Scan(&pr.pinID, &pr.hash); err != nil {
					_ = jpRows.Close()
					return "", false, used, err
				}
				jobPins = append(jobPins, pr)
			}
			if err := errors.Join(jpRows.Err(), jpRows.Close()); err != nil {
				return "", false, used, err
			}
			for _, pr := range jobPins {
				if err := t.exec(`DELETE FROM object_pins WHERE pin_id=? AND owner_kind='job_input' AND owner_id=? AND content_hash=?`, pr.pinID, jobID, pr.hash); err != nil {
					return "", false, used, err
				}
				used++
				afterJobPinID = pr.pinID
			}
			if len(jobPins) == jobPinLimit {
				var moreJobPins int
				if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM object_pins WHERE pin_id>? AND pin_id<? AND owner_kind='job_input' AND owner_id=? LIMIT 1)`, afterJobPinID, upperJobPin, jobID).Scan(&moreJobPins); err != nil {
					return "", false, used, err
				}
				if moreJobPins > 0 {
					return fmt.Sprintf("j|%s", afterJobPinID), false, used, nil
				}
			}
			mode = "o"
			afterPinID = ""
		}
	}

	if mode == "o" {
		nextOwnerPin, ownerDone, ownerUsed, err := t.StepScanReleaseParentPins(jobID, afterPinID, limit-used)
		used += ownerUsed
		if err != nil {
			return "", false, used, err
		}
		if !ownerDone {
			return fmt.Sprintf("o|%s", nextOwnerPin), false, used, nil
		}
		mode = "g"
		afterPinID = ""
	}

	if mode == "g" {
		afterGenPinID := afterPinID
		lowerGenPin := "generation-input:" + jobID + ":"
		if afterGenPinID != "" {
			lowerGenPin = afterGenPinID
		}
		upperGenPin := "generation-input:" + jobID + ";"
		rem := limit - used
		if rem <= 0 {
			var moreGenPins int
			if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM object_pins WHERE pin_id>? AND pin_id<? AND owner_kind='job_input' AND owner_id=? LIMIT 1)`, lowerGenPin, upperGenPin, jobID).Scan(&moreGenPins); err != nil {
				return "", false, used, err
			}
			if moreGenPins > 0 {
				return fmt.Sprintf("g|%s", afterGenPinID), false, used, nil
			}
		} else {
			genPinLimit := batch(rem)
			gpRows, err := t.tx.QueryContext(t.ctx, `SELECT pin_id,content_hash FROM object_pins WHERE pin_id>? AND pin_id<? AND owner_kind='job_input' AND owner_id=? ORDER BY pin_id ASC LIMIT ?`, lowerGenPin, upperGenPin, jobID, genPinLimit)
			if err != nil {
				return "", false, used, err
			}
			var genPins []ownedPinRecord
			for gpRows.Next() {
				var pr ownedPinRecord
				if err := gpRows.Scan(&pr.pinID, &pr.hash); err != nil {
					_ = gpRows.Close()
					return "", false, used, err
				}
				genPins = append(genPins, pr)
			}
			if err := errors.Join(gpRows.Err(), gpRows.Close()); err != nil {
				return "", false, used, err
			}
			for _, pr := range genPins {
				if err := t.exec(`DELETE FROM object_pins WHERE pin_id=? AND owner_kind='job_input' AND owner_id=? AND content_hash=?`, pr.pinID, jobID, pr.hash); err != nil {
					return "", false, used, err
				}
				used++
				afterGenPinID = pr.pinID
			}
			if len(genPins) == genPinLimit {
				var moreGenPins int
				if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM object_pins WHERE pin_id>? AND pin_id<? AND owner_kind='job_input' AND owner_id=? LIMIT 1)`, afterGenPinID, upperGenPin, jobID).Scan(&moreGenPins); err != nil {
					return "", false, used, err
				}
				if moreGenPins > 0 {
					return fmt.Sprintf("g|%s", afterGenPinID), false, used, nil
				}
			}
		}
	}
	if used == 0 {
		used = 1
	}
	return "", true, used, nil
}

func (t *writeTx) StepScanReleaseParentPins(scanJobID, afterPinID string, limit int) (nextPinID string, done bool, used int, err error) {
	if scanJobID == "" {
		return "", true, 0, nil
	}
	if limit <= 0 {
		var more int
		if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM object_pins WHERE pin_id>? AND owner_kind='job' AND owner_id=? LIMIT 1)`, afterPinID, scanJobID).Scan(&more); err != nil {
			return afterPinID, false, 0, err
		}
		if more > 0 {
			return afterPinID, false, 0, nil
		}
		return "", true, 0, nil
	}
	pageLimit := batch(limit)
	rows, err := t.tx.QueryContext(t.ctx, `SELECT pin_id,content_hash FROM object_pins WHERE pin_id>? AND owner_kind='job' AND owner_id=? ORDER BY pin_id ASC LIMIT ?`, afterPinID, scanJobID, pageLimit)
	if err != nil {
		return afterPinID, false, 0, err
	}
	var pins []ownedPinRecord
	for rows.Next() {
		var pr ownedPinRecord
		if err := rows.Scan(&pr.pinID, &pr.hash); err != nil {
			_ = rows.Close()
			return afterPinID, false, 0, err
		}
		pins = append(pins, pr)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return afterPinID, false, 0, err
	}
	nextPinID = afterPinID
	for _, pr := range pins {
		if err := t.exec(`DELETE FROM object_pins WHERE pin_id=? AND owner_kind='job' AND owner_id=? AND content_hash=?`, pr.pinID, scanJobID, pr.hash); err != nil {
			return nextPinID, false, used, err
		}
		used++
		nextPinID = pr.pinID
	}
	if len(pins) == pageLimit {
		var more int
		if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM object_pins WHERE pin_id>? AND owner_kind='job' AND owner_id=? LIMIT 1)`, nextPinID, scanJobID).Scan(&more); err != nil {
			return nextPinID, false, used, err
		}
		if more > 0 {
			return nextPinID, false, used, nil
		}
	}
	return "", true, used, nil
}

func (t *writeTx) StepScanReleaseStandaloneOrphanPins(scanJobID, cursor string, limit int) (nextCursor string, done bool, used int, err error) {
	if limit < 1 {
		limit = 1
	}
	lib, err := t.Library()
	if err != nil {
		return cursor, false, 0, err
	}
	var activeOrphanID, afterPinID, afterOrphanID string
	if idx := strings.IndexByte(cursor, '|'); idx >= 0 {
		activeOrphanID = cursor[:idx]
		afterPinID = cursor[idx+1:]
	} else {
		afterOrphanID = cursor
	}

	releaseForOrphan := func(attemptID, orphanJobID string, orphanUnresolved bool, raw []byte, startPin string) (string, bool, error) {
		isChild, err := t.isScanProviderChild(scanJobID, orphanJobID)
		if err != nil || !isChild {
			return "", true, err
		}
		blocked, err := t.isHandoffChildBlocked(scanJobID, orphanJobID, lib.StreamEpoch)
		if err != nil {
			return "", false, err
		}
		if blocked || orphanUnresolved {
			if err := t.markTypedScanChildCleanupPending(scanJobID); err != nil {
				return "", false, err
			}
			return "", true, nil
		}
		var fact providerRestoreFact
		if err := json.Unmarshal(raw, &fact); err != nil {
			return "", false, err
		}
		lastPin, oDone, oDeleted, err := t.stepDeleteSettledOrphanInputPins(fact, startPin, limit-used)
		used += oDeleted
		return lastPin, oDone, err
	}

	if activeOrphanID != "" {
		var orphanJobID string
		var orphanUnresolved int
		var raw []byte
		oErr := t.tx.QueryRowContext(t.ctx, `SELECT coalesce(json_extract(value,'$.job_id'),''),CASE WHEN state IN ('dispatching','running','outcome_unknown') OR json_type(value,'$.conflicting_prior_fact')='object' OR coalesce(json_extract(value,'$.conflict'),'')!='' THEN 1 ELSE 0 END,value FROM provider_orphans WHERE attempt_id=?`, activeOrphanID).Scan(&orphanJobID, &orphanUnresolved, &raw)
		if oErr != nil && !errors.Is(oErr, sql.ErrNoRows) {
			return cursor, false, used, oErr
		}
		if oErr == nil && orphanJobID != "" {
			nextPin, finished, err := releaseForOrphan(activeOrphanID, orphanJobID, orphanUnresolved != 0, raw, afterPinID)
			if err != nil {
				return cursor, false, used, err
			}
			if !finished {
				return activeOrphanID + "|" + nextPin, false, used, nil
			}
		}
		afterOrphanID = activeOrphanID
		activeOrphanID = ""
		afterPinID = ""
	}

	rem := limit - used
	if rem <= 0 {
		var more int
		if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM provider_orphans WHERE attempt_id>? LIMIT 1)`, afterOrphanID).Scan(&more); err != nil {
			return afterOrphanID, false, used, err
		}
		if more > 0 {
			return afterOrphanID, false, used, nil
		}
		return afterOrphanID, true, used, nil
	}
	pageLimit := batch(rem)
	rows, err := t.tx.QueryContext(t.ctx, `SELECT attempt_id,coalesce(json_extract(value,'$.job_id'),''),CASE WHEN state IN ('dispatching','running','outcome_unknown') OR json_type(value,'$.conflicting_prior_fact')='object' OR coalesce(json_extract(value,'$.conflict'),'')!='' THEN 1 ELSE 0 END,value FROM provider_orphans WHERE attempt_id>? ORDER BY attempt_id ASC LIMIT ?`, afterOrphanID, pageLimit)
	if err != nil {
		return afterOrphanID, false, used, err
	}
	type oRow struct {
		id         string
		jobID      string
		unresolved int
		raw        []byte
	}
	var list []oRow
	for rows.Next() {
		var r oRow
		if err := rows.Scan(&r.id, &r.jobID, &r.unresolved, &r.raw); err != nil {
			_ = rows.Close()
			return afterOrphanID, false, used, err
		}
		list = append(list, r)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return afterOrphanID, false, used, err
	}
	if len(list) == 0 {
		return afterOrphanID, true, used, nil
	}
	for i, r := range list {
		if used >= limit {
			return afterOrphanID, false, used, nil
		}
		used++
		if r.jobID != "" {
			nextPin, finished, err := releaseForOrphan(r.id, r.jobID, r.unresolved != 0, r.raw, "")
			if err != nil {
				return afterOrphanID, false, used, err
			}
			if !finished {
				return r.id + "|" + nextPin, false, used, nil
			}
		}
		afterOrphanID = r.id
		if used >= limit && i < len(list)-1 {
			return afterOrphanID, false, used, nil
		}
	}
	if len(list) == pageLimit || used >= limit {
		var more int
		if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM provider_orphans WHERE attempt_id>? LIMIT 1)`, afterOrphanID).Scan(&more); err != nil {
			return afterOrphanID, false, used, err
		}
		if more > 0 {
			return afterOrphanID, false, used, nil
		}
	}
	return afterOrphanID, true, used, nil
}

const (
	scanDeadlinePinHandoffKind   = "scan_deadline_pin_handoff"
	scanDeadlinePinChildHoldKind = "scan_deadline_pin_child_hold"
	scanDeadlineRevokeKind       = "scan_deadline_revoke"
)

type scanDeadlineRevokeValue struct {
	Reason string `json:"reason"`
}

func (t *writeTx) SetScanDeadlineRevokeReason(scanJobID, reason string) error {
	if strings.TrimSpace(reason) == "" {
		reason = "authority_revoked"
	}
	return t.exec(`INSERT INTO resource_revisions(resource_kind,resource_id,revision,value) VALUES(?,?,1,?) ON CONFLICT(resource_kind,resource_id) DO NOTHING`,
		scanDeadlineRevokeKind, scanJobID, jsonBytes(scanDeadlineRevokeValue{Reason: reason}))
}

func (t *writeTx) ScanDeadlineRevokeReason(scanJobID string) (string, error) {
	var raw []byte
	err := t.tx.QueryRowContext(t.ctx, `SELECT value FROM resource_revisions WHERE resource_kind=? AND resource_id=?`,
		scanDeadlineRevokeKind, scanJobID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var rv scanDeadlineRevokeValue
	if err := json.Unmarshal(raw, &rv); err != nil {
		return "", err
	}
	if strings.TrimSpace(rv.Reason) == "" {
		return "authority_revoked", nil
	}
	return rv.Reason, nil
}

func (t *writeTx) ClearScanDeadlineRevokeReason(scanJobID string) error {
	return t.exec(`DELETE FROM resource_revisions WHERE resource_kind=? AND resource_id=?`, scanDeadlineRevokeKind, scanJobID)
}

func (t *writeTx) ensureScanDeadlinePinMarker(scanJobID, path, region string) error {
	if path != "deadline:settle:maint" && path != "deadline:settle:gen" && path != "deadline:orphans:release" {
		return nil
	}
	lib, err := t.Library()
	if err != nil {
		return err
	}
	cur := scanDeadlinePinHandoffCursor{
		StreamEpoch: lib.StreamEpoch,
		Path:        path,
		Region:      region,
	}
	return t.exec(`INSERT INTO resource_revisions(resource_kind,resource_id,revision,value) VALUES(?,?,1,?) ON CONFLICT(resource_kind,resource_id) DO NOTHING`,
		scanDeadlinePinHandoffKind, scanJobID, jsonBytes(cur))
}

func (t *writeTx) SyncScanDeadlinePinMarker(scanJobID, path, region string) error {
	var raw []byte
	err := t.tx.QueryRowContext(t.ctx, `SELECT value FROM resource_revisions WHERE resource_kind=? AND resource_id=?`,
		scanDeadlinePinHandoffKind, scanJobID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return t.ensureScanDeadlinePinMarker(scanJobID, path, region)
	}
	if err != nil {
		return err
	}
	var cur scanDeadlinePinHandoffCursor
	if err := json.Unmarshal(raw, &cur); err != nil {
		return err
	}
	cur.Path = path
	cur.Region = region
	return t.exec(`UPDATE resource_revisions SET revision=revision+1,value=? WHERE resource_kind=? AND resource_id=?`,
		jsonBytes(cur), scanDeadlinePinHandoffKind, scanJobID)
}

func (t *writeTx) IsScanDeadlinePinChildBlocked(scanJobID, childJobID string) (bool, error) {
	lib, err := t.Library()
	if err != nil {
		return false, err
	}
	return t.isHandoffChildBlocked(scanJobID, childJobID, lib.StreamEpoch)
}

func (t *writeTx) StepScanDeadlinePinVerify(scanJobID, path, region string, limit int) (done bool, used int, err error) {
	if limit < 1 {
		limit = 1
	}
	hold, err := t.RecoveryHold()
	if err != nil {
		return false, 0, err
	}
	if hold != nil && hold.State != "reviewed" {
		return false, 0, nil
	}
	lib, err := t.Library()
	if err != nil {
		return false, 0, err
	}
	var raw []byte
	qErr := t.tx.QueryRowContext(t.ctx, `SELECT value FROM resource_revisions WHERE resource_kind=? AND resource_id=?`,
		scanDeadlinePinHandoffKind, scanJobID).Scan(&raw)
	if errors.Is(qErr, sql.ErrNoRows) {
		if err := t.ensureScanDeadlinePinMarker(scanJobID, path, region); err != nil {
			return false, 0, err
		}
		return true, 0, nil
	}
	if qErr != nil {
		return false, 0, qErr
	}
	var cur scanDeadlinePinHandoffCursor
	if err := json.Unmarshal(raw, &cur); err != nil {
		return false, 0, err
	}
	cur.Path = path
	cur.Region = region
	if cur.StreamEpoch == lib.StreamEpoch && cur.VerifyPath == "" {
		return true, 0, nil
	}
	vDone, vUsed, err := t.stepVerifyScanDeadlinePinCursor(scanJobID, &cur, lib.StreamEpoch, limit)
	if err != nil {
		return false, vUsed, err
	}
	if err := t.exec(`UPDATE resource_revisions SET revision=revision+1,value=? WHERE resource_kind=? AND resource_id=?`,
		jsonBytes(cur), scanDeadlinePinHandoffKind, scanJobID); err != nil {
		return false, vUsed, err
	}
	return vDone, vUsed, nil
}

func (t *writeTx) StepScanDeadlinePinHoldsCleanup(scanJobID, afterHoldID string, limit int) (nextHoldID string, done bool, used int, err error) {
	lowerHold := scanJobID + ":"
	if afterHoldID != "" {
		lowerHold = afterHoldID
	}
	upperHold := scanJobID + ";"
	if limit <= 0 {
		var moreHolds int
		if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM resource_revisions WHERE resource_kind=? AND resource_id>? AND resource_id<? LIMIT 1)`,
			scanDeadlinePinChildHoldKind, lowerHold, upperHold).Scan(&moreHolds); err != nil {
			return afterHoldID, false, 0, err
		}
		if moreHolds > 0 {
			return afterHoldID, false, 0, nil
		}
		return "", true, 0, t.exec(`DELETE FROM resource_revisions WHERE resource_kind=? AND resource_id=?`, scanDeadlinePinHandoffKind, scanJobID)
	}
	holdLimit := batch(limit)
	hRows, err := t.tx.QueryContext(t.ctx, `SELECT resource_id FROM resource_revisions WHERE resource_kind=? AND resource_id>? AND resource_id<? ORDER BY resource_id ASC LIMIT ?`,
		scanDeadlinePinChildHoldKind, lowerHold, upperHold, holdLimit)
	if err != nil {
		return afterHoldID, false, 0, err
	}
	var holdIDs []string
	for hRows.Next() {
		var hid string
		if err := hRows.Scan(&hid); err != nil {
			_ = hRows.Close()
			return afterHoldID, false, 0, err
		}
		holdIDs = append(holdIDs, hid)
	}
	if err := errors.Join(hRows.Err(), hRows.Close()); err != nil {
		return afterHoldID, false, 0, err
	}
	nextHoldID = afterHoldID
	for _, hid := range holdIDs {
		if err := t.exec(`DELETE FROM resource_revisions WHERE resource_kind=? AND resource_id=?`, scanDeadlinePinChildHoldKind, hid); err != nil {
			return nextHoldID, false, used, err
		}
		nextHoldID = hid
		used++
	}
	if len(holdIDs) == holdLimit {
		var moreHolds int
		if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM resource_revisions WHERE resource_kind=? AND resource_id>? AND resource_id<? LIMIT 1)`,
			scanDeadlinePinChildHoldKind, nextHoldID, upperHold).Scan(&moreHolds); err != nil {
			return nextHoldID, false, used, err
		}
		if moreHolds > 0 {
			return nextHoldID, false, used, nil
		}
	}
	return "", true, used, t.exec(`DELETE FROM resource_revisions WHERE resource_kind=? AND resource_id=?`, scanDeadlinePinHandoffKind, scanJobID)
}

type scanDeadlinePinHandoffCursor struct {
	StreamEpoch  string `json:"stream_epoch,omitempty"`
	Path         string `json:"path"`
	Region       string `json:"region"`
	VerifyEpoch  string `json:"verify_epoch,omitempty"`
	VerifyPath   string `json:"verify_path,omitempty"`
	VerifyRegion string `json:"verify_region,omitempty"`
}

type scanDeadlinePinChildHoldValue struct {
	StreamEpoch string `json:"stream_epoch"`
}

func (t *writeTx) markHandoffChildBlocked(scanJobID, childJobID, verifyEpoch string) error {
	val := jsonBytes(scanDeadlinePinChildHoldValue{StreamEpoch: verifyEpoch})
	return t.exec(`INSERT INTO resource_revisions(resource_kind,resource_id,revision,value) VALUES(?,?,1,?) ON CONFLICT(resource_kind,resource_id) DO UPDATE SET revision=resource_revisions.revision+1,value=excluded.value`,
		scanDeadlinePinChildHoldKind, scanJobID+":"+childJobID, val)
}

func (t *writeTx) isHandoffChildBlocked(scanJobID, childJobID, streamEpoch string) (bool, error) {
	var raw []byte
	err := t.tx.QueryRowContext(t.ctx, `SELECT value FROM resource_revisions WHERE resource_kind=? AND resource_id=?`,
		scanDeadlinePinChildHoldKind, scanJobID+":"+childJobID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var hv scanDeadlinePinChildHoldValue
	if err := json.Unmarshal(raw, &hv); err != nil {
		return false, err
	}
	return hv.StreamEpoch == streamEpoch, nil
}

func (t *writeTx) PutScanStopIntentDirect(scanJobID string, intent domain.ScanStopIntent) error {
	val := jsonBytes(intent)
	return t.exec(`INSERT INTO resource_revisions(resource_kind,resource_id,revision,value) VALUES(?,?,1,?) ON CONFLICT(resource_kind,resource_id) DO UPDATE SET revision=resource_revisions.revision+1,value=excluded.value`,
		app.ScanStopIntentResourceKind, scanJobID, val)
}

func (t *writeTx) ClearScanStopIntentDirect(scanJobID string) error {
	return t.exec(`DELETE FROM resource_revisions WHERE resource_kind=? AND resource_id=?`,
		app.ScanStopIntentResourceKind, scanJobID)
}

func (t *writeTx) HasActiveOrUnresolvedScanProviderWork(scanJobID string) (bool, error) {
	var hasWork int
	err := t.tx.QueryRowContext(t.ctx, `WITH child_jobs AS (
		SELECT j.job_id,j.state,j.error
		FROM jobs j
		WHERE (j.kind='maintenance' AND (j.parent_id=? OR EXISTS(SELECT 1 FROM maintenance_intents mi WHERE mi.job_id=j.job_id AND mi.scan_job_id=?)))
		   OR (j.kind='generation' AND EXISTS(SELECT 1 FROM finding_generations fg WHERE fg.job_id=j.job_id AND fg.scan_job_id=? AND fg.admission_kind='scan_policy'))
	)
	SELECT CASE WHEN
		EXISTS(SELECT 1 FROM resource_revisions rr WHERE rr.resource_kind='restore_job_hold' AND (rr.resource_id=? OR rr.resource_id IN (SELECT job_id FROM child_jobs)))
		OR (SELECT count(*) FROM (SELECT 1 FROM object_pins op WHERE op.owner_kind='job' AND op.owner_id=? LIMIT 65)) > 64
		OR EXISTS(
			SELECT 1 FROM child_jobs cj WHERE
				cj.state IN ('running','reconciling','interrupted','cancelling')
				OR (cj.state='paused' AND cj.error IN ('outcome_unknown','saved_result_requires_continuation'))
				OR (SELECT count(*) FROM (SELECT 1 FROM object_pins op WHERE op.owner_kind IN ('job','job_input') AND op.owner_id=cj.job_id LIMIT 65)) > 64
				OR EXISTS(SELECT 1 FROM provider_attempts pa WHERE pa.job_id=cj.job_id AND pa.state IN ('prepared','dispatching','running','outcome_unknown','result_saved'))
				OR EXISTS(SELECT 1 FROM provider_reconcile_intents pr WHERE pr.job_id=cj.job_id AND pr.state IN ('pending','executing'))
				OR EXISTS(
					SELECT 1 FROM provider_linked_retry_authorizations pl
					WHERE pl.job_id=cj.job_id AND pl.decision='reconcile_only' AND (
						EXISTS(SELECT 1 FROM provider_orphans po WHERE po.attempt_id=pl.prior_attempt_id AND (po.state IN ('dispatching','running','outcome_unknown') OR json_type(po.value,'$.conflicting_prior_fact')='object' OR coalesce(json_extract(po.value,'$.conflict'),'')!=''))
						OR EXISTS(SELECT 1 FROM provider_attempts lpa WHERE lpa.attempt_id=pl.prior_attempt_id AND lpa.state IN ('prepared','dispatching','running','outcome_unknown'))
					)
				)
				OR EXISTS(SELECT 1 FROM provider_orphans po WHERE coalesce(json_extract(po.value,'$.job_id'),'')=cj.job_id AND (po.state IN ('dispatching','running','outcome_unknown') OR json_type(po.value,'$.conflicting_prior_fact')='object' OR coalesce(json_extract(po.value,'$.conflict'),'')!=''))
		)
		THEN 1 ELSE 0 END`, scanJobID, scanJobID, scanJobID, scanJobID, scanJobID).Scan(&hasWork)
	if err != nil {
		return false, err
	}
	return hasWork != 0, nil
}

func (t *writeTx) HandoffInterruptedScanDeadlinePins(scanJobID string) error {
	run, err := t.ScanRun(scanJobID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	stopFenced, stopErr := app.IsScanStopFenced(t, scanJobID)
	if stopErr != nil {
		return stopErr
	}
	if (!app.IsScanDeadlineFenced(run) && !stopFenced) || run.Stage == "complete" || run.StartedAt != nil {
		return nil
	}
	return t.ensureScanDeadlinePinMarker(scanJobID, run.EnumAfterPath, run.EnumAfterRegion)
}

func (t *writeTx) stepVerifyTerminalChildNoUnknown(jobID, subCursor string, limit int) (nextSubCursor string, done bool, hasUnknown bool, used int, err error) {
	if limit < 1 {
		limit = 1
	}
	j, err := jobRow(t.ctx, t.tx, jobID)
	if err != nil {
		return "", false, false, 0, err
	}
	if !terminal(j.State) {
		return "", true, true, 1, nil
	}
	if subCursor == "" || strings.HasPrefix(subCursor, "a|") {
		var afterGen int64
		if strings.HasPrefix(subCursor, "a|") {
			afterGen, _ = strconv.ParseInt(subCursor[2:], 10, 64)
		}
		pageLimit := batch(limit)
		rows, err := t.tx.QueryContext(t.ctx, `SELECT attempt_id,attempt_generation,state FROM provider_attempts WHERE job_id=? AND attempt_generation>? ORDER BY attempt_generation ASC LIMIT ?`, jobID, afterGen, pageLimit)
		if err != nil {
			return "", false, false, 0, err
		}
		type attRow struct {
			id    string
			gen   int64
			state string
		}
		var atts []attRow
		for rows.Next() {
			var r attRow
			if err := rows.Scan(&r.id, &r.gen, &r.state); err != nil {
				_ = rows.Close()
				return "", false, false, 0, err
			}
			atts = append(atts, r)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return "", false, false, 0, err
		}
		for _, a := range atts {
			used++
			afterGen = a.gen
			if a.state == "prepared" || a.state == "dispatching" || a.state == "running" || a.state == "outcome_unknown" {
				return "", true, true, used, nil
			}
			var orphanState string
			var orphanRaw []byte
			oErr := t.tx.QueryRowContext(t.ctx, `SELECT state,value FROM provider_orphans WHERE attempt_id=?`, a.id).Scan(&orphanState, &orphanRaw)
			if oErr != nil && !errors.Is(oErr, sql.ErrNoRows) {
				return "", false, false, used, oErr
			}
			if oErr == nil {
				var fact providerRestoreFact
				if err := json.Unmarshal(orphanRaw, &fact); err != nil {
					return "", false, false, used, err
				}
				if orphanState == "dispatching" || orphanState == "running" || orphanState == "outcome_unknown" || hasProviderConflict(fact.Conflict) {
					return "", true, true, used, nil
				}
			}
		}
		if len(atts) == pageLimit {
			var more int
			if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM provider_attempts WHERE job_id=? AND attempt_generation>? LIMIT 1)`, jobID, afterGen).Scan(&more); err != nil {
				return "", false, false, used, err
			}
			if more > 0 {
				return fmt.Sprintf("a|%d", afterGen), false, false, used, nil
			}
		}
		if used >= limit {
			var moreLinked int
			if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM provider_linked_retry_authorizations WHERE job_id=? AND prior_attempt_id>'' LIMIT 1)`, jobID).Scan(&moreLinked); err != nil {
				return "", false, false, used, err
			}
			if moreLinked > 0 {
				return "l|", false, false, used, nil
			}
			return "", true, false, used, nil
		}
		subCursor = "l|"
	}

	var afterPriorID string
	if strings.HasPrefix(subCursor, "l|") {
		afterPriorID = subCursor[2:]
	}
	remLimit := limit - used
	if remLimit < 1 {
		remLimit = 1
	}
	remLimit = batch(remLimit)
	lRows, err := t.tx.QueryContext(t.ctx, `SELECT prior_attempt_id,decision FROM provider_linked_retry_authorizations WHERE job_id=? AND prior_attempt_id>? ORDER BY prior_attempt_id ASC LIMIT ?`, jobID, afterPriorID, remLimit)
	if err != nil {
		return "", false, false, used, err
	}
	type linkedAuthRow struct {
		priorID  string
		decision string
	}
	var linkedRows []linkedAuthRow
	for lRows.Next() {
		var r linkedAuthRow
		if err := lRows.Scan(&r.priorID, &r.decision); err != nil {
			_ = lRows.Close()
			return "", false, false, used, err
		}
		linkedRows = append(linkedRows, r)
	}
	if err := errors.Join(lRows.Err(), lRows.Close()); err != nil {
		return "", false, false, used, err
	}
	for _, lr := range linkedRows {
		used++
		afterPriorID = lr.priorID
		if lr.decision != "reconcile_only" {
			continue
		}
		pid := lr.priorID
		var orphanState string
		var orphanRaw []byte
		oErr := t.tx.QueryRowContext(t.ctx, `SELECT state,value FROM provider_orphans WHERE attempt_id=?`, pid).Scan(&orphanState, &orphanRaw)
		if oErr != nil && !errors.Is(oErr, sql.ErrNoRows) {
			return "", false, false, used, oErr
		}
		if oErr == nil {
			var fact providerRestoreFact
			if err := json.Unmarshal(orphanRaw, &fact); err != nil {
				return "", false, false, used, err
			}
			if orphanState == "dispatching" || orphanState == "running" || orphanState == "outcome_unknown" || hasProviderConflict(fact.Conflict) {
				return "", true, true, used, nil
			}
		}
		var localState string
		lErr := t.tx.QueryRowContext(t.ctx, `SELECT state FROM provider_attempts WHERE attempt_id=?`, pid).Scan(&localState)
		if lErr != nil && !errors.Is(lErr, sql.ErrNoRows) {
			return "", false, false, used, lErr
		}
		if lErr == nil && (localState == "prepared" || localState == "dispatching" || localState == "running" || localState == "outcome_unknown") {
			return "", true, true, used, nil
		}
	}
	if len(linkedRows) == remLimit {
		var more int
		if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM provider_linked_retry_authorizations WHERE job_id=? AND prior_attempt_id>? LIMIT 1)`, jobID, afterPriorID).Scan(&more); err != nil {
			return "", false, false, used, err
		}
		if more > 0 {
			return fmt.Sprintf("l|%s", afterPriorID), false, false, used, nil
		}
	}
	if used == 0 {
		used = 1
	}
	return "", true, false, used, nil
}

func (t *writeTx) stepVerifyScanOrphansNoUnknown(scanJobID, afterAttemptID, verifyEpoch string, limit int) (nextAttemptID string, done bool, used int, err error) {
	if limit < 1 {
		limit = 1
	}
	pageLimit := batch(limit)
	rows, err := t.tx.QueryContext(t.ctx, `SELECT attempt_id,state,coalesce(json_extract(value,'$.job_id'),''),value FROM provider_orphans WHERE attempt_id>? ORDER BY attempt_id ASC LIMIT ?`, afterAttemptID, pageLimit)
	if err != nil {
		return afterAttemptID, false, 0, err
	}
	type orphanRow struct {
		id    string
		state string
		jobID string
		raw   []byte
	}
	var list []orphanRow
	for rows.Next() {
		var r orphanRow
		if err := rows.Scan(&r.id, &r.state, &r.jobID, &r.raw); err != nil {
			_ = rows.Close()
			return afterAttemptID, false, 0, err
		}
		list = append(list, r)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return afterAttemptID, false, 0, err
	}
	nextAttemptID = afterAttemptID
	for _, r := range list {
		used++
		nextAttemptID = r.id
		if r.jobID == "" {
			continue
		}
		isChild, err := t.isScanProviderChild(scanJobID, r.jobID)
		if err != nil {
			return nextAttemptID, false, used, err
		}
		if !isChild {
			continue
		}
		var fact providerRestoreFact
		if err := json.Unmarshal(r.raw, &fact); err != nil {
			return nextAttemptID, false, used, err
		}
		if r.state == "dispatching" || r.state == "running" || r.state == "outcome_unknown" || hasProviderConflict(fact.Conflict) {
			if err := t.markHandoffChildBlocked(scanJobID, r.jobID, verifyEpoch); err != nil {
				return nextAttemptID, false, used, err
			}
		}
	}
	if len(list) == pageLimit {
		var more int
		if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM provider_orphans WHERE attempt_id>? LIMIT 1)`, nextAttemptID).Scan(&more); err != nil {
			return nextAttemptID, false, used, err
		}
		if more > 0 {
			return nextAttemptID, false, used, nil
		}
	}
	return nextAttemptID, true, used, nil
}

func (t *writeTx) stepVerifyScanDeadlinePinCursor(scanJobID string, cur *scanDeadlinePinHandoffCursor, streamEpoch string, limit int) (done bool, used int, err error) {
	if limit < 1 {
		limit = 1
	}
	budget := batch(limit)
	if cur.StreamEpoch != streamEpoch {
		if cur.VerifyPath == "" || cur.VerifyEpoch != streamEpoch {
			cur.VerifyEpoch = streamEpoch
			cur.VerifyPath = "verify:attempts:maint"
			cur.VerifyRegion = ""
		}
	}
	if cur.VerifyPath == "verify:attempts:maint" {
		var afterItemID, activeChildID, subCursor string
		var afterRowID int64
		if cur.VerifyRegion != "" {
			parts := strings.SplitN(cur.VerifyRegion, "\x00", 4)
			if len(parts) >= 2 {
				afterItemID = parts[0]
				afterRowID, _ = strconv.ParseInt(parts[1], 10, 64)
			}
			if len(parts) == 4 {
				activeChildID = parts[2]
				subCursor = parts[3]
			}
		}
		verifyMaint := func(cid, curSub string) (bool, error) {
			if budget <= 0 {
				return false, nil
			}
			nextSub, childDone, hasUnk, cUsed, err := t.stepVerifyTerminalChildNoUnknown(cid, curSub, budget)
			if err != nil {
				return false, err
			}
			if hasUnk {
				if err := t.markHandoffChildBlocked(scanJobID, cid, cur.VerifyEpoch); err != nil {
					return false, err
				}
			}
			charge := cUsed
			if charge == 0 {
				charge = 1
			}
			budget -= charge
			if !childDone {
				cur.VerifyRegion = afterItemID + "\x00" + strconv.FormatInt(afterRowID, 10) + "\x00" + cid + "\x00" + nextSub
				return false, nil
			}
			cur.VerifyRegion = afterItemID + "\x00" + strconv.FormatInt(afterRowID, 10)
			return true, nil
		}
		if activeChildID != "" {
			ok, err := verifyMaint(activeChildID, subCursor)
			if err != nil {
				return false, batch(limit) - budget, err
			}
			if !ok {
				return false, batch(limit) - budget, nil
			}
		}
		for visited := 0; visited < 64; visited++ {
			childIDs, nextItemID, nextRowID, err := t.ScanMaintenanceChildrenAfter(scanJobID, afterItemID, afterRowID, 1)
			if err != nil {
				return false, batch(limit) - budget, err
			}
			if len(childIDs) == 0 {
				cur.VerifyPath = "verify:attempts:gen"
				cur.VerifyRegion = ""
				break
			}
			if budget <= 0 {
				return false, batch(limit) - budget, nil
			}
			afterItemID, afterRowID = nextItemID, nextRowID
			ok, err := verifyMaint(childIDs[0], "")
			if err != nil {
				return false, batch(limit) - budget, err
			}
			if !ok {
				return false, batch(limit) - budget, nil
			}
		}
		if cur.VerifyPath == "verify:attempts:maint" {
			more, _, _, err := t.ScanMaintenanceChildrenAfter(scanJobID, afterItemID, afterRowID, 1)
			if err != nil {
				return false, batch(limit) - budget, err
			}
			if len(more) > 0 {
				return false, batch(limit) - budget, nil
			}
			cur.VerifyPath = "verify:attempts:gen"
			cur.VerifyRegion = ""
		}
	}
	if cur.VerifyPath == "verify:attempts:gen" {
		var afterDraftID, activeChildID, subCursor string
		if cur.VerifyRegion != "" {
			parts := strings.SplitN(cur.VerifyRegion, "\x00", 3)
			afterDraftID = parts[0]
			if len(parts) == 3 {
				activeChildID = parts[1]
				subCursor = parts[2]
			}
		}
		verifyGen := func(cid, curSub string) (bool, error) {
			if budget <= 0 {
				return false, nil
			}
			nextSub, childDone, hasUnk, cUsed, err := t.stepVerifyTerminalChildNoUnknown(cid, curSub, budget)
			if err != nil {
				return false, err
			}
			if hasUnk {
				if err := t.markHandoffChildBlocked(scanJobID, cid, cur.VerifyEpoch); err != nil {
					return false, err
				}
			}
			charge := cUsed
			if charge == 0 {
				charge = 1
			}
			budget -= charge
			if !childDone {
				cur.VerifyRegion = afterDraftID + "\x00" + cid + "\x00" + nextSub
				return false, nil
			}
			cur.VerifyRegion = afterDraftID
			return true, nil
		}
		if activeChildID != "" {
			ok, err := verifyGen(activeChildID, subCursor)
			if err != nil {
				return false, batch(limit) - budget, err
			}
			if !ok {
				return false, batch(limit) - budget, nil
			}
		}
		for visited := 0; visited < 64; visited++ {
			childIDs, nextDraftID, err := t.ScanGenerationChildrenAfter(scanJobID, afterDraftID, 1)
			if err != nil {
				return false, batch(limit) - budget, err
			}
			if len(childIDs) == 0 {
				cur.VerifyPath = "verify:orphans"
				cur.VerifyRegion = ""
				break
			}
			if budget <= 0 {
				return false, batch(limit) - budget, nil
			}
			afterDraftID = nextDraftID
			ok, err := verifyGen(childIDs[0], "")
			if err != nil {
				return false, batch(limit) - budget, err
			}
			if !ok {
				return false, batch(limit) - budget, nil
			}
		}
		if cur.VerifyPath == "verify:attempts:gen" {
			more, _, err := t.ScanGenerationChildrenAfter(scanJobID, afterDraftID, 1)
			if err != nil {
				return false, batch(limit) - budget, err
			}
			if len(more) > 0 {
				return false, batch(limit) - budget, nil
			}
			cur.VerifyPath = "verify:orphans"
			cur.VerifyRegion = ""
		}
	}
	if cur.VerifyPath == "verify:orphans" {
		if budget <= 0 {
			return false, batch(limit) - budget, nil
		}
		nextOrphanID, orphansDone, oUsed, err := t.stepVerifyScanOrphansNoUnknown(scanJobID, cur.VerifyRegion, cur.VerifyEpoch, budget)
		if err != nil {
			return false, batch(limit) - budget, err
		}
		budget -= oUsed
		cur.VerifyRegion = nextOrphanID
		if !orphansDone {
			return false, batch(limit) - budget, nil
		}
		cur.StreamEpoch = cur.VerifyEpoch
		cur.VerifyEpoch = ""
		cur.VerifyPath = ""
		cur.VerifyRegion = ""
	}
	return true, batch(limit) - budget, nil
}

func (t *writeTx) StepScanDeadlinePinHandoff(afterScanJobID string, limit int) (nextScanJobID string, stepped bool, err error) {
	if limit < 1 {
		limit = 1
	}
	budget := batch(limit)
	hold, err := t.RecoveryHold()
	if err != nil {
		return "", false, err
	}
	if hold != nil && hold.State != "reviewed" {
		return "", false, nil
	}
	lib, err := t.Library()
	if err != nil {
		return "", false, err
	}

	type rawHandoffRow struct {
		id  string
		raw []byte
	}
	fetchPage := func(afterID string, maxRows int) ([]rawHandoffRow, error) {
		rows, qErr := t.tx.QueryContext(t.ctx, `SELECT resource_id,value FROM resource_revisions WHERE resource_kind=? AND resource_id>? ORDER BY resource_id ASC LIMIT ?`, scanDeadlinePinHandoffKind, afterID, batch(maxRows))
		if qErr != nil {
			return nil, qErr
		}
		var out []rawHandoffRow
		for rows.Next() {
			var r rawHandoffRow
			if err := rows.Scan(&r.id, &r.raw); err != nil {
				_ = rows.Close()
				return nil, err
			}
			out = append(out, r)
		}
		return out, errors.Join(rows.Err(), rows.Close())
	}

	page, err := fetchPage(afterScanJobID, budget)
	if err != nil {
		return "", false, err
	}
	if afterScanJobID != "" && len(page) < budget {
		wrapped, wErr := fetchPage("", budget-len(page))
		if wErr != nil {
			return "", false, wErr
		}
		for _, wRow := range wrapped {
			if wRow.id > afterScanJobID {
				break
			}
			page = append(page, wRow)
		}
	}
	if len(page) == 0 {
		return "", false, nil
	}

	var scanJobID string
	var raw []byte
	for _, r := range page {
		nextScanJobID = r.id
		var held int
		if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM resource_revisions WHERE resource_kind='restore_job_hold' AND resource_id=?`, r.id).Scan(&held); err != nil {
			return "", false, err
		}
		if held > 0 {
			budget--
			if budget <= 0 {
				return nextScanJobID, true, nil
			}
			continue
		}
		var activeStage, activePath string
		if sErr := t.tx.QueryRowContext(t.ctx, `SELECT stage,enum_after_path FROM scan_runs WHERE job_id=?`, r.id).Scan(&activeStage, &activePath); sErr == nil && activeStage != "complete" && activePath != "" {
			continue
		}
		scanJobID = r.id
		raw = r.raw
		break
	}
	if scanJobID == "" {
		return nextScanJobID, true, nil
	}

	var cur scanDeadlinePinHandoffCursor
	if err := json.Unmarshal(raw, &cur); err != nil {
		return "", false, err
	}
	saveHandoff := func() error {
		return t.exec(`UPDATE resource_revisions SET revision=revision+1,value=? WHERE resource_kind=? AND resource_id=?`, jsonBytes(cur), scanDeadlinePinHandoffKind, scanJobID)
	}
	deleteHandoff := func() error {
		return t.exec(`DELETE FROM resource_revisions WHERE resource_kind=? AND resource_id=?`, scanDeadlinePinHandoffKind, scanJobID)
	}

	if cur.StreamEpoch != lib.StreamEpoch || cur.VerifyPath != "" {
		vDone, vUsed, err := t.stepVerifyScanDeadlinePinCursor(scanJobID, &cur, lib.StreamEpoch, budget)
		if err != nil {
			return "", false, err
		}
		budget -= vUsed
		if !vDone {
			return scanJobID, true, saveHandoff()
		}
	}

	if cur.Path == "deadline:settle:maint" {
		var afterItemID, activeChildID, subCursor string
		var afterRowID int64
		if cur.Region != "" {
			parts := strings.SplitN(cur.Region, "\x00", 4)
			if len(parts) >= 2 {
				afterItemID = parts[0]
				afterRowID, _ = strconv.ParseInt(parts[1], 10, 64)
			}
			if len(parts) == 4 {
				activeChildID = parts[2]
				subCursor = parts[3]
			}
		}
		drainMaintChild := func(cid, curSub string) (bool, error) {
			blocked, err := t.isHandoffChildBlocked(scanJobID, cid, cur.StreamEpoch)
			if err != nil {
				return false, err
			}
			if blocked {
				cur.Region = afterItemID + "\x00" + strconv.FormatInt(afterRowID, 10)
				budget--
				return true, nil
			}
			if budget <= 0 {
				return false, nil
			}
			nextSub, childDone, used, err := t.stepReleaseTerminalChildInputPins(cid, curSub, budget)
			if err != nil {
				return false, err
			}
			charge := used
			if charge == 0 {
				charge = 1
			}
			budget -= charge
			if !childDone {
				cur.Region = afterItemID + "\x00" + strconv.FormatInt(afterRowID, 10) + "\x00" + cid + "\x00" + nextSub
				return false, nil
			}
			cur.Region = afterItemID + "\x00" + strconv.FormatInt(afterRowID, 10)
			return true, nil
		}
		if activeChildID != "" {
			ok, err := drainMaintChild(activeChildID, subCursor)
			if err != nil {
				return "", false, err
			}
			if !ok {
				return scanJobID, true, saveHandoff()
			}
		}
		for visited := 0; visited < 64; visited++ {
			childIDs, nextItemID, nextRowID, err := t.ScanMaintenanceChildrenAfter(scanJobID, afterItemID, afterRowID, 1)
			if err != nil {
				return "", false, err
			}
			if len(childIDs) == 0 {
				cur.Path = "deadline:settle:gen"
				cur.Region = ""
				break
			}
			if budget <= 0 {
				return scanJobID, true, saveHandoff()
			}
			afterItemID, afterRowID = nextItemID, nextRowID
			ok, err := drainMaintChild(childIDs[0], "")
			if err != nil {
				return "", false, err
			}
			if !ok {
				return scanJobID, true, saveHandoff()
			}
		}
		if cur.Path == "deadline:settle:maint" {
			more, _, _, err := t.ScanMaintenanceChildrenAfter(scanJobID, afterItemID, afterRowID, 1)
			if err != nil {
				return "", false, err
			}
			if len(more) > 0 {
				return scanJobID, true, saveHandoff()
			}
			cur.Path = "deadline:settle:gen"
			cur.Region = ""
		}
	}

	if cur.Path == "deadline:settle:gen" {
		var afterDraftID, activeChildID, subCursor string
		if cur.Region != "" {
			parts := strings.SplitN(cur.Region, "\x00", 3)
			afterDraftID = parts[0]
			if len(parts) == 3 {
				activeChildID = parts[1]
				subCursor = parts[2]
			}
		}
		drainGenChild := func(cid, curSub string) (bool, error) {
			blocked, err := t.isHandoffChildBlocked(scanJobID, cid, cur.StreamEpoch)
			if err != nil {
				return false, err
			}
			if blocked {
				cur.Region = afterDraftID
				budget--
				return true, nil
			}
			if budget <= 0 {
				return false, nil
			}
			nextSub, childDone, used, err := t.stepReleaseTerminalChildInputPins(cid, curSub, budget)
			if err != nil {
				return false, err
			}
			charge := used
			if charge == 0 {
				charge = 1
			}
			budget -= charge
			if !childDone {
				cur.Region = afterDraftID + "\x00" + cid + "\x00" + nextSub
				return false, nil
			}
			cur.Region = afterDraftID
			return true, nil
		}
		if activeChildID != "" {
			ok, err := drainGenChild(activeChildID, subCursor)
			if err != nil {
				return "", false, err
			}
			if !ok {
				return scanJobID, true, saveHandoff()
			}
		}
		for visited := 0; visited < 64; visited++ {
			childIDs, nextDraftID, err := t.ScanGenerationChildrenAfter(scanJobID, afterDraftID, 1)
			if err != nil {
				return "", false, err
			}
			if len(childIDs) == 0 {
				cur.Path = "deadline:orphans:release"
				cur.Region = ""
				break
			}
			if budget <= 0 {
				return scanJobID, true, saveHandoff()
			}
			afterDraftID = nextDraftID
			ok, err := drainGenChild(childIDs[0], "")
			if err != nil {
				return "", false, err
			}
			if !ok {
				return scanJobID, true, saveHandoff()
			}
		}
		if cur.Path == "deadline:settle:gen" {
			more, _, err := t.ScanGenerationChildrenAfter(scanJobID, afterDraftID, 1)
			if err != nil {
				return "", false, err
			}
			if len(more) > 0 {
				return scanJobID, true, saveHandoff()
			}
			cur.Path = "deadline:orphans:release"
			cur.Region = ""
		}
	}

	if cur.Path == "deadline:orphans:release" {
		if budget <= 0 {
			return scanJobID, true, saveHandoff()
		}
		nextCur, relDone, used, err := t.StepScanReleaseStandaloneOrphanPins(scanJobID, cur.Region, budget)
		if err != nil {
			return "", false, err
		}
		budget -= used
		cur.Region = nextCur
		if !relDone {
			return scanJobID, true, saveHandoff()
		}
		cur.Path = "deadline:holds:cleanup"
		cur.Region = ""
	}

	if cur.Path == "deadline:holds:cleanup" {
		lowerHold := scanJobID + ":"
		if cur.Region != "" {
			lowerHold = cur.Region
		}
		upperHold := scanJobID + ";"
		if budget <= 0 {
			var moreHolds int
			if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM resource_revisions WHERE resource_kind=? AND resource_id>? AND resource_id<? LIMIT 1)`,
				scanDeadlinePinChildHoldKind, lowerHold, upperHold).Scan(&moreHolds); err != nil {
				return "", false, err
			}
			if moreHolds > 0 {
				return scanJobID, true, saveHandoff()
			}
			return "", true, deleteHandoff()
		}
		holdLimit := batch(budget)
		hRows, err := t.tx.QueryContext(t.ctx, `SELECT resource_id FROM resource_revisions WHERE resource_kind=? AND resource_id>? AND resource_id<? ORDER BY resource_id ASC LIMIT ?`,
			scanDeadlinePinChildHoldKind, lowerHold, upperHold, holdLimit)
		if err != nil {
			return "", false, err
		}
		var holdIDs []string
		for hRows.Next() {
			var hid string
			if err := hRows.Scan(&hid); err != nil {
				_ = hRows.Close()
				return "", false, err
			}
			holdIDs = append(holdIDs, hid)
		}
		if err := errors.Join(hRows.Err(), hRows.Close()); err != nil {
			return "", false, err
		}
		for _, hid := range holdIDs {
			if err := t.exec(`DELETE FROM resource_revisions WHERE resource_kind=? AND resource_id=?`, scanDeadlinePinChildHoldKind, hid); err != nil {
				return "", false, err
			}
			cur.Region = hid
			budget--
		}
		if len(holdIDs) == holdLimit {
			var moreHolds int
			if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM resource_revisions WHERE resource_kind=? AND resource_id>? AND resource_id<? LIMIT 1)`,
				scanDeadlinePinChildHoldKind, cur.Region, upperHold).Scan(&moreHolds); err != nil {
				return "", false, err
			}
			if moreHolds > 0 {
				return scanJobID, true, saveHandoff()
			}
		}
	}

	return "", true, deleteHandoff()
}

func (t *writeTx) ScanDeadlineCandidates(afterJobID string, limit int) ([]domain.Job, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT jobs.job_id FROM scan_runs JOIN jobs ON jobs.job_id=scan_runs.job_id WHERE jobs.kind='scan' AND NOT EXISTS(SELECT 1 FROM resource_revisions hold WHERE hold.resource_kind='restore_job_hold' AND hold.resource_id=jobs.job_id) AND ((jobs.state IN ('running','interrupted') AND jobs.cancel_requested=0 AND scan_runs.started_at IS NOT NULL AND scan_runs.started_at!='') OR (jobs.state IN ('running','interrupted','cancelling') AND ((coalesce(json_extract(scan_runs.report,'$.budget_exhausted'),0)!=0 AND coalesce(json_extract(scan_runs.report,'$.semantic.reason'),'')='run_budget_exhausted') OR EXISTS(SELECT 1 FROM resource_revisions si WHERE si.resource_kind='scan_stop_intent' AND si.resource_id=scan_runs.job_id)) AND scan_runs.stage!='complete')) AND scan_runs.job_id>? ORDER BY scan_runs.job_id ASC LIMIT ?`, afterJobID, batch(limit))
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	out := make([]domain.Job, 0, len(ids))
	for _, id := range ids {
		j, err := jobRow(t.ctx, t.tx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, nil
}

func (t *writeTx) FinalizeExhaustedScanAfterReconcile(scanJobID string, expectedGeneration int64) error {
	j, err := t.Job(scanJobID)
	if err != nil {
		return err
	}
	if j.Kind != "scan" || j.CancelRequested || j.AttemptGeneration != expectedGeneration || j.State != "paused" {
		return nil
	}
	run, err := t.ScanRun(scanJobID)
	if err != nil {
		return err
	}
	if !run.Report.BudgetExhausted || run.Stage != "complete" {
		return nil
	}
	hold, err := t.RecoveryHold()
	if err != nil {
		return err
	}
	if hold != nil && hold.State != "reviewed" {
		return nil
	}
	var held int
	if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM resource_revisions WHERE resource_kind='restore_job_hold' AND (resource_id=? OR resource_id IN (SELECT j.job_id FROM jobs j LEFT JOIN finding_generations fg ON fg.job_id=j.job_id WHERE j.parent_id=? OR (j.kind='generation' AND fg.scan_job_id=? AND fg.admission_kind='scan_policy')))`, scanJobID, scanJobID, scanJobID).Scan(&held); err != nil {
		return err
	}
	if held > 0 {
		return nil
	}
	if j.ProviderAttempts != nil && (j.ProviderAttempts.Unknown > 0 || j.ProviderAttempts.ReconciliationPending > 0) {
		return nil
	}
	var activeChildren int
	if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM jobs j LEFT JOIN finding_generations fg ON fg.job_id=j.job_id WHERE (j.parent_id=? OR (j.kind='generation' AND fg.scan_job_id=? AND fg.admission_kind='scan_policy')) AND j.kind IN ('maintenance','generation') AND j.state IN ('queued','running','reconciling','interrupted')`, scanJobID, scanJobID).Scan(&activeChildren); err != nil {
		return err
	}
	if activeChildren > 0 {
		return nil
	}
	authState, err := t.AuthState()
	if err != nil {
		return err
	}
	var parentScope struct {
		AuthEpoch string `json:"auth_epoch"`
	}
	_ = json.Unmarshal(j.Scope, &parentScope)
	if (parentScope.AuthEpoch != "" && parentScope.AuthEpoch != authState.AuthEpoch) || (run.AuthKind == "owner" && (authState.OwnerID == "" || run.PrincipalID != authState.OwnerID)) {
		return t.PauseProviderJob(scanJobID, "authority_reconciliation_required")
	}
	if run.AuthKind != "owner" {
		wp, wpErr := t.WorkflowPrincipal(run.PrincipalID)
		if wpErr != nil || !wp.Active || !sliceContainsStr(domain.RestrictCredentialScope(run.CapturedScope, wp.Scope).Actions, "scan.request") {
			return t.PauseProviderJob(scanJobID, "authority_reconciliation_required")
		}
	}
	pRows, err := t.tx.QueryContext(t.ctx, `SELECT j.job_id FROM jobs j LEFT JOIN finding_generations fg ON fg.job_id=j.job_id WHERE (j.parent_id=? OR (j.kind='generation' AND fg.scan_job_id=? AND fg.admission_kind='scan_policy')) AND j.kind IN ('maintenance','generation') AND j.state='paused' ORDER BY j.job_id`, scanJobID, scanJobID)
	if err != nil {
		return err
	}
	var pausedChildren []string
	for pRows.Next() {
		var cid string
		if err := pRows.Scan(&cid); err != nil {
			pRows.Close()
			return err
		}
		pausedChildren = append(pausedChildren, cid)
	}
	pRows.Close()
	if err := pRows.Err(); err != nil {
		return err
	}
	for _, cid := range pausedChildren {
		if err := t.exec(`UPDATE provider_attempts SET state='cancelled',reason='cancel_before_dispatch' WHERE job_id=? AND state='prepared'`, cid); err != nil {
			return err
		}
		if err := t.ReleaseOwnerPins("job", cid); err != nil {
			return err
		}
		if err := t.exec(`UPDATE jobs SET state='cancelled',error='run_budget_exhausted',finished_at=coalesce(finished_at,?),revision=revision+1 WHERE job_id=?`, t.nowStamp(), cid); err != nil {
			return err
		}
		if err := t.jobUpdated(cid); err != nil {
			return err
		}
	}
	run.StartedAt = nil
	run.Report.BudgetExhausted = true
	if run.Report.Semantic.Reason == "" || run.Report.Semantic.Reason == "incomplete_semantic_coverage" || run.Report.Semantic.Reason == "structural_or_source_blocked" {
		run.Report.Semantic.Reason = "run_budget_exhausted"
	}
	run.Stage = "complete"
	run.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := t.UpdateScanRun(run); err != nil {
		return err
	}
	if err := t.ReleaseOwnerPins("job", scanJobID); err != nil {
		return err
	}
	if err := t.exec(`UPDATE jobs SET state='completed',error='',finished_at=coalesce(finished_at,?),revision=revision+1 WHERE job_id=?`, t.nowStamp(), scanJobID); err != nil {
		return err
	}
	return t.jobUpdated(scanJobID)
}

func (t *writeTx) PersistScanPolicyAuditDirect(scanJobID string, audit *domain.ScanPolicyAudit) error {
	if scanJobID == "" || audit == nil {
		return nil
	}
	var reportRaw []byte
	if err := t.tx.QueryRowContext(t.ctx, `SELECT report FROM scan_runs WHERE job_id=?`, scanJobID).Scan(&reportRaw); err != nil {
		return notFound(err)
	}
	var rep domain.ScanReport
	if len(reportRaw) > 0 {
		if err := json.Unmarshal(reportRaw, &rep); err != nil {
			return err
		}
	}
	rep.PolicyAudit = audit
	nextRaw := jsonBytes(rep)
	nowStr := time.Now().UTC().Format(time.RFC3339Nano)
	if err := t.exec(`UPDATE scan_runs SET report=?,updated_at=? WHERE job_id=?`, nextRaw, nowStr, scanJobID); err != nil {
		return err
	}
	return t.SetJobResult(scanJobID, nextRaw)
}

func (t *writeTx) HasUnresolvedScanProviderWork(scanJobID string) (bool, error) {
	if scanJobID == "" {
		return false, nil
	}
	var exists int
	err := t.tx.QueryRowContext(t.ctx, `WITH child_jobs AS (
		SELECT j.job_id
		FROM jobs j
		WHERE (j.kind='maintenance' AND (j.parent_id=? OR EXISTS(SELECT 1 FROM maintenance_intents mi WHERE mi.job_id=j.job_id AND mi.scan_job_id=?)))
		   OR (j.kind='generation' AND EXISTS(SELECT 1 FROM finding_generations fg WHERE fg.job_id=j.job_id AND fg.scan_job_id=? AND fg.admission_kind='scan_policy'))
	)
	SELECT CASE WHEN
		EXISTS(SELECT 1 FROM resource_revisions WHERE resource_kind='restore_job_hold' AND (resource_id=? OR resource_id IN (SELECT job_id FROM child_jobs)))
		OR EXISTS(SELECT 1 FROM provider_attempts WHERE job_id IN (SELECT job_id FROM child_jobs) AND state IN ('dispatching','running','outcome_unknown'))
		OR EXISTS(SELECT 1 FROM provider_reconcile_intents WHERE job_id IN (SELECT job_id FROM child_jobs) AND state IN ('pending','executing'))
		OR EXISTS(SELECT 1 FROM provider_orphans WHERE (coalesce(json_extract(value,'$.job_id'),'') IN (SELECT job_id FROM child_jobs) OR attempt_id IN (SELECT prior_attempt_id FROM provider_linked_retry_authorizations WHERE job_id IN (SELECT job_id FROM child_jobs) AND decision='reconcile_only')) AND (state IN ('dispatching','running','outcome_unknown') OR json_type(value,'$.conflicting_prior_fact')='object' OR coalesce(json_extract(value,'$.conflict'),'')!=''))
		OR EXISTS(SELECT 1 FROM provider_linked_retry_authorizations l JOIN provider_attempts a ON a.attempt_id=l.prior_attempt_id WHERE l.job_id IN (SELECT job_id FROM child_jobs) AND l.decision='reconcile_only' AND a.state IN ('dispatching','running','outcome_unknown'))
		THEN 1 ELSE 0 END`, scanJobID, scanJobID, scanJobID, scanJobID).Scan(&exists)
	return exists != 0, err
}

func (t *writeTx) scanHasOwedChildCleanup(scanJobID string) (bool, error) {
	var owed int
	err := t.tx.QueryRowContext(t.ctx, `WITH scan_children AS (
		SELECT j.job_id, j.state FROM jobs j
		WHERE (j.kind='maintenance' AND (j.parent_id=? OR EXISTS(SELECT 1 FROM maintenance_intents mi WHERE mi.job_id=j.job_id AND mi.scan_job_id=?)))
		   OR (j.kind='generation' AND EXISTS(SELECT 1 FROM finding_generations fg WHERE fg.job_id=j.job_id AND fg.scan_job_id=? AND fg.admission_kind='scan_policy'))
	)
	SELECT CASE WHEN
		EXISTS(SELECT 1 FROM scan_children WHERE state IN ('queued','running','reconciling','interrupted','cancelling','paused'))
		OR EXISTS(SELECT 1 FROM object_pins p WHERE p.owner_kind IN ('job','job_input') AND p.owner_id IN (SELECT job_id FROM scan_children))
		OR EXISTS(SELECT 1 FROM object_pins p JOIN provider_attempts a ON a.attempt_id=p.owner_id WHERE p.owner_kind='provider_attempt' AND a.job_id IN (SELECT job_id FROM scan_children) AND p.pin_id NOT LIKE '%:result' AND p.pin_id NOT LIKE '%:result:%')
		OR EXISTS(SELECT 1 FROM object_pins p JOIN provider_orphans o ON o.attempt_id=p.owner_id WHERE p.owner_kind='provider_orphan' AND coalesce(json_extract(o.value,'$.job_id'),'') IN (SELECT job_id FROM scan_children) AND p.pin_id NOT LIKE '%:result' AND p.pin_id NOT LIKE '%:result:%')
	THEN 1 ELSE 0 END`, scanJobID, scanJobID, scanJobID).Scan(&owed)
	return owed != 0, err
}

func (t *writeTx) FinalizeStoppedScanAfterReconcile(scanJobID string, expectedGeneration int64) error {
	stopIntent, hasStop, err := app.ScanStopIntent(t, scanJobID)
	if err != nil {
		return err
	}
	if !hasStop {
		return nil
	}
	j, err := jobRow(t.ctx, t.tx, scanJobID)
	if err != nil {
		return err
	}
	if j.Kind != "scan" || j.AttemptGeneration != expectedGeneration || (j.State != "paused" && j.State != "cancelling" && j.State != "interrupted") {
		return nil
	}
	run, err := t.ScanRun(scanJobID)
	if err != nil {
		return err
	}
	if run.Stage != "complete" {
		return nil
	}
	hold, err := t.RecoveryHold()
	if err != nil {
		return err
	}
	if hold != nil && hold.State != "reviewed" {
		return nil
	}
	hasUnresolved, err := t.HasUnresolvedScanProviderWork(scanJobID)
	if err != nil || hasUnresolved {
		return err
	}
	var activeChildren int
	if err := t.tx.QueryRowContext(t.ctx, `SELECT CASE WHEN EXISTS(SELECT 1 FROM jobs j WHERE ((j.kind='maintenance' AND (j.parent_id=? OR EXISTS(SELECT 1 FROM maintenance_intents mi WHERE mi.job_id=j.job_id AND mi.scan_job_id=?))) OR (j.kind='generation' AND EXISTS(SELECT 1 FROM finding_generations fg WHERE fg.job_id=j.job_id AND fg.scan_job_id=? AND fg.admission_kind='scan_policy'))) AND j.state IN ('queued','running','reconciling','interrupted','cancelling')) THEN 1 ELSE 0 END`, scanJobID, scanJobID, scanJobID).Scan(&activeChildren); err != nil {
		return err
	}
	if activeChildren > 0 {
		return nil
	}
	owed, err := t.scanHasOwedChildCleanup(scanJobID)
	if err != nil {
		return err
	}
	var parentPinCount int
	if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM (SELECT 1 FROM object_pins WHERE owner_kind='job' AND owner_id=? LIMIT 65)`, scanJobID).Scan(&parentPinCount); err != nil {
		return err
	}
	nowStr := time.Now().UTC().Format(time.RFC3339Nano)
	if owed || parentPinCount > 64 {
		stopIntent.Phase = "deadline:settle:maint"
		stopIntent.Cursor = "post_reconcile"
		stopIntent.ChildCleanupPending = false
		if err := app.PutScanStopIntent(t, scanJobID, stopIntent); err != nil {
			return err
		}
		if err := t.SyncScanDeadlinePinMarker(scanJobID, "deadline:settle:maint", ""); err != nil {
			return err
		}
		if err := t.exec(`UPDATE scan_runs SET stage='inspect',enum_after_path='deadline:settle:maint',enum_after_region='',started_at=NULL,updated_at=? WHERE job_id=?`, nowStr, scanJobID); err != nil {
			return err
		}
		nextState := "running"
		if j.CancelRequested {
			nextState = "cancelling"
		}
		if err := t.exec(`UPDATE jobs SET state=?,error='',revision=revision+1 WHERE job_id=?`, nextState, scanJobID); err != nil {
			return err
		}
		return t.jobUpdated(scanJobID)
	}
	run.StartedAt = nil
	if stopIntent.Reason == "authority_revoked" {
		run.Report.Semantic.Reason = "authority_revoked"
		run.Report.Semantic.Status = "unable_to_verify"
	} else {
		run.Report.Semantic.Reason = "cancelled"
	}
	run.Stage = "complete"
	run.Report.Stage = "complete"
	run.UpdatedAt = nowStr
	if err := app.RecordRequiredScanPolicyAudit(t, &run, "post_reconcile_finalize"); err != nil {
		return err
	}
	repRaw := jsonBytes(run.Report)
	if err := t.exec(`UPDATE scan_runs SET stage='complete',enum_after_path='',enum_after_region='',started_at=NULL,report=?,updated_at=? WHERE job_id=?`, repRaw, nowStr, scanJobID); err != nil {
		return err
	}
	if err := t.SetJobResult(scanJobID, repRaw); err != nil {
		return err
	}
	if _, _, _, err := t.StepScanReleaseParentPins(scanJobID, "", 64); err != nil {
		return err
	}
	if err := app.ClearScanStopIntent(t, scanJobID); err != nil {
		return err
	}
	if err := t.ClearScanDeadlineRevokeReason(scanJobID); err != nil {
		return err
	}
	targetState := "completed"
	if stopIntent.Reason == "cancelled" || (stopIntent.Reason != "authority_revoked" && j.CancelRequested) {
		targetState = "cancelled"
	}
	if err := t.exec(`UPDATE jobs SET state=?,error='',revision=revision+1 WHERE job_id=?`, targetState, scanJobID); err != nil {
		return err
	}
	return t.jobUpdated(scanJobID)
}

func (t *writeTx) ScanSearchText(versionID, pagePath, regionID string) (title string, headings []string, terms []string, body string, err error) {
	var docTitle string
	_ = t.tx.QueryRowContext(t.ctx, `SELECT coalesce(d.title,'') FROM document_versions v JOIN documents d ON d.document_id=v.document_id WHERE v.version_id=?`, versionID).Scan(&docTitle)
	seenHeadings := map[string]bool{}
	addHeading := func(h string) {
		h = strings.TrimSpace(h)
		if h != "" && !seenHeadings[h] {
			seenHeadings[h] = true
			headings = append(headings, h)
			if title == "" {
				title = h
			}
		}
	}
	if pagePath != "" && regionID != "" {
		var anchorLabel string
		_ = t.tx.QueryRowContext(t.ctx, `SELECT coalesce(pa.label,'') FROM page_anchors pa WHERE pa.version_id=? AND pa.page_path=? AND pa.anchor_id=? AND NOT EXISTS(SELECT 1 FROM search_indexes si WHERE si.version_id=pa.version_id AND si.state='pending') AND EXISTS(SELECT 1 FROM (`+searchReadUnits+`) psu WHERE psu.version_id=pa.version_id AND coalesce(psu.page_path,'')=pa.page_path AND coalesce(psu.region_id,'')='' AND psu.read_state='ready' AND psu.read_body_state='complete') LIMIT 1`, versionID, pagePath, regionID).Scan(&anchorLabel)
		if strings.TrimSpace(anchorLabel) != "" && strings.TrimSpace(anchorLabel) != regionID {
			addHeading(anchorLabel)
		}
	} else if pagePath != "" {
		aRows, aErr := t.tx.QueryContext(t.ctx, `SELECT coalesce(pa.label,'') FROM page_anchors pa WHERE pa.version_id=? AND pa.page_path=? AND coalesce(pa.label,'')!='' AND coalesce(pa.label,'')!=pa.anchor_id AND NOT EXISTS(SELECT 1 FROM search_indexes si WHERE si.version_id=pa.version_id AND si.state='pending') AND EXISTS(SELECT 1 FROM (`+searchReadUnits+`) psu WHERE psu.version_id=pa.version_id AND coalesce(psu.page_path,'')=pa.page_path AND coalesce(psu.region_id,'')='' AND psu.read_state='ready' AND psu.read_body_state='complete') ORDER BY pa.ordinal ASC`, versionID, pagePath)
		if aErr == nil {
			for aRows.Next() {
				var lbl string
				if aRows.Scan(&lbl) == nil {
					addHeading(lbl)
				}
			}
			_ = aRows.Close()
		}
	}
	rows, err := t.tx.QueryContext(t.ctx, `SELECT u.kind,coalesce(u.title,''),coalesce(c.part,''),coalesce(c.ordinal,0),coalesce(c.title,''),coalesce(c.terms,''),coalesce(c.display_body,''),coalesce(c.body,'') FROM (`+searchReadUnits+`) u LEFT JOIN search_chunks c ON c.unit_id=u.unit_id AND (c.part='metadata' OR u.read_body_state='complete') WHERE u.version_id=? AND u.read_state='ready' AND NOT EXISTS(SELECT 1 FROM search_indexes si WHERE si.version_id=u.version_id AND si.state='pending') AND (?='' OR coalesce(u.page_path,'')=?) AND ((?='' AND (?='' OR coalesce(u.region_id,'')='')) OR (? !='' AND coalesce(u.region_id,'')=?)) ORDER BY u.unit_id,coalesce(c.ordinal,0)`, versionID, pagePath, pagePath, regionID, pagePath, regionID, regionID)
	if err != nil {
		if title == "" {
			title = docTitle
		}
		return title, nil, nil, "", err
	}
	defer rows.Close()
	seenTerms := map[string]bool{}
	seenBody := map[string]bool{}
	var bodyParts []string
	for rows.Next() {
		var uKind, uTitle, cPart, cTitle, cTerms, cDisplay, cBody string
		var cOrdinal int
		if err := rows.Scan(&uKind, &uTitle, &cPart, &cOrdinal, &cTitle, &cTerms, &cDisplay, &cBody); err != nil {
			if title == "" {
				title = docTitle
			}
			return title, nil, nil, "", err
		}
		for _, h := range []string{uTitle, cTitle} {
			addHeading(h)
		}
		if cPart != "body" {
			continue
		}
		for _, tok := range strings.Fields(cTerms) {
			tok = strings.TrimSpace(tok)
			if tok != "" && !seenTerms[tok] {
				seenTerms[tok] = true
				terms = append(terms, tok)
			}
		}
		txt := strings.TrimSpace(cDisplay)
		if txt == "" && cOrdinal%2 == 0 {
			rawBody := cBody
			if strings.HasPrefix(rawBody, domain.SearchNominationPrefix) {
				if nl := strings.IndexByte(rawBody, '\n'); nl >= 0 {
					rawBody = rawBody[nl+1:]
				} else {
					rawBody = ""
				}
			}
			txt = strings.TrimSpace(rawBody)
		}
		if txt != "" && !seenBody[txt] {
			seenBody[txt] = true
			bodyParts = append(bodyParts, txt)
		}
	}
	if err := rows.Err(); err != nil {
		if title == "" {
			title = docTitle
		}
		return title, nil, nil, "", err
	}
	if title == "" {
		title = docTitle
	}
	body = strings.Join(bodyParts, "\n")
	return title, headings, terms, body, nil
}

func (t *writeTx) ScanCandidateUnits(scanJobID, focalVersionID, focalPagePath, focalRegionID string, terms, sourcePaths []string, limit int) ([]domain.CandidateTarget, int, error) {
	if limit <= 0 {
		limit = 64
	}
	var skipped int
	_ = t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM scan_captured_versions cv WHERE cv.job_id=? AND (cv.exclusion_reason!='' OR cv.enum_state='purged' OR cv.version_id='' OR EXISTS(SELECT 1 FROM documents d WHERE d.document_id=cv.document_id AND d.lifecycle IN ('trash','purged')) OR EXISTS(SELECT 1 FROM projects p WHERE p.project_id=cv.project_id AND p.lifecycle!='active') OR EXISTS(SELECT 1 FROM purged_versions pv WHERE pv.version_id=cv.version_id))`, scanJobID).Scan(&skipped)

	normTerms := []string{}
	seenTerms := map[string]bool{}
	for _, tok := range terms {
		tok = strings.ToLower(strings.TrimSpace(tok))
		if len(tok) >= 3 && !seenTerms[tok] {
			seenTerms[tok] = true
			normTerms = append(normTerms, tok)
			if len(normTerms) >= 64 {
				break
			}
		}
	}
	normPaths := []string{}
	normStems := []string{}
	seenPaths := map[string]bool{}
	seenStems := map[string]bool{}
	for _, sp := range sourcePaths {
		sp = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(sp), "/"))
		if sp != "" && !seenPaths[sp] {
			seenPaths[sp] = true
			normPaths = append(normPaths, sp)
		}
		base := sp
		if idx := strings.LastIndexByte(base, '/'); idx >= 0 {
			base = base[idx+1:]
		}
		if dot := strings.LastIndexByte(base, '.'); dot > 0 {
			base = base[:dot]
		}
		if len(base) >= 3 && !seenStems[base] {
			seenStems[base] = true
			normStems = append(normStems, base)
		}
	}
	termsJSON := string(jsonBytes(normTerms))
	pathsJSON := string(jsonBytes(normPaths))
	stemsJSON := string(jsonBytes(normStems))

	rows, err := t.tx.QueryContext(t.ctx, `
		WITH read_units AS (`+searchReadUnits+`),
		eligible_units AS (
			SELECT cv.project_id, cv.document_id, cv.version_id, r.page_path, r.region_id, 'region' AS unit_kind, cv.target_set_id, coalesce(d.title,'') AS doc_title, coalesce(CAST(r.metadata AS TEXT),'') AS unit_meta,
				coalesce((SELECT pa.label FROM page_anchors pa WHERE pa.version_id=cv.version_id AND pa.page_path=r.page_path AND pa.anchor_id=r.region_id AND NOT EXISTS(SELECT 1 FROM search_indexes si WHERE si.version_id=cv.version_id AND si.state='pending') AND EXISTS(SELECT 1 FROM read_units psu WHERE psu.version_id=cv.version_id AND coalesce(psu.page_path,'')=r.page_path AND coalesce(psu.region_id,'')='' AND psu.read_state='ready' AND psu.read_body_state='complete') LIMIT 1),'') AS anchor_label
			FROM scan_captured_versions cv
			JOIN documents d ON d.document_id=cv.document_id
			JOIN projects p ON p.project_id=cv.project_id
			JOIN regions r ON r.version_id=cv.version_id
			WHERE cv.job_id=? AND cv.exclusion_reason='' AND cv.enum_state!='purged' AND cv.version_id!=''
			  AND d.lifecycle NOT IN ('trash','purged') AND p.lifecycle='active'
			  AND NOT EXISTS(SELECT 1 FROM purged_versions pv WHERE pv.version_id=cv.version_id)
			UNION ALL
			SELECT cv.project_id, cv.document_id, cv.version_id, vp.page_path, '' AS region_id, 'page' AS unit_kind, cv.target_set_id, coalesce(d.title,'') AS doc_title, coalesce(CAST(vp.metadata AS TEXT),'') AS unit_meta, '' AS anchor_label
			FROM scan_captured_versions cv
			JOIN documents d ON d.document_id=cv.document_id
			JOIN projects p ON p.project_id=cv.project_id
			JOIN version_pages vp ON vp.version_id=cv.version_id
			WHERE cv.job_id=? AND cv.exclusion_reason='' AND cv.enum_state!='purged' AND cv.version_id!=''
			  AND d.lifecycle NOT IN ('trash','purged') AND p.lifecycle='active'
			  AND NOT EXISTS(SELECT 1 FROM purged_versions pv WHERE pv.version_id=cv.version_id)
			  AND NOT EXISTS(SELECT 1 FROM regions r WHERE r.version_id=vp.version_id AND r.page_path=vp.page_path)
			UNION ALL
			SELECT cv.project_id, cv.document_id, cv.version_id, '' AS page_path, '' AS region_id, 'version' AS unit_kind, cv.target_set_id, coalesce(d.title,'') AS doc_title, '' AS unit_meta, '' AS anchor_label
			FROM scan_captured_versions cv
			JOIN documents d ON d.document_id=cv.document_id
			JOIN projects p ON p.project_id=cv.project_id
			WHERE cv.job_id=? AND cv.exclusion_reason='' AND cv.enum_state!='purged' AND cv.version_id!=''
			  AND d.lifecycle NOT IN ('trash','purged') AND p.lifecycle='active'
			  AND NOT EXISTS(SELECT 1 FROM purged_versions pv WHERE pv.version_id=cv.version_id)
			  AND cv.page_count=0 AND cv.region_count=0
		),
		scored_units AS (
			SELECT u.project_id, u.document_id, u.version_id, u.page_path, u.region_id, u.unit_kind, u.target_set_id, u.doc_title,
				CASE WHEN EXISTS(
					SELECT 1 FROM authored_references ar
					WHERE ar.from_version_id=?
					  AND (?='' OR ar.from_page_path IS NULL OR ar.from_page_path=?)
					  AND (?='' OR ar.from_region_id IS NULL OR ar.from_region_id=?)
					  AND (ar.target_version_id=u.version_id OR ar.target_document_id=u.document_id)
					  AND (ar.target_page_path IS NULL OR ar.target_page_path='' OR ar.target_page_path=u.page_path)
					  AND (ar.target_region_id IS NULL OR ar.target_region_id='' OR ar.target_region_id=u.region_id)
				) THEN 1 ELSE 0 END AS ref_hit,
				CASE WHEN EXISTS(
					SELECT 1 FROM evidence ev
					LEFT JOIN region_evidence re ON re.version_id=ev.version_id AND re.evidence_id=ev.evidence_id
					WHERE ev.version_id=u.version_id
					  AND (u.page_path='' OR re.page_path IS NULL OR re.page_path=u.page_path)
					  AND (u.region_id='' OR re.region_id IS NULL OR re.region_id=u.region_id)
					  AND (
						lower(ltrim(coalesce(json_extract(ev.metadata,'$.locator.path'),json_extract(ev.metadata,'$.path'),''),'/')) IN (SELECT value FROM json_each(?))
						OR EXISTS(SELECT 1 FROM json_each(?) st WHERE instr(lower(coalesce(json_extract(ev.metadata,'$.locator.path'),json_extract(ev.metadata,'$.path'),'')), st.value)>0)
					  )
				) THEN 1 ELSE 0 END AS source_hit,
				coalesce((
					SELECT sum(CASE WHEN length(tm.value)>=7 THEN 3 WHEN length(tm.value)>=5 THEN 2 ELSE 1 END) FROM json_each(?) tm
					WHERE instr(lower(u.unit_meta), tm.value)>0
					   OR instr(lower(u.anchor_label), tm.value)>0
					   OR (u.unit_kind='version' AND instr(lower(u.doc_title), tm.value)>0)
					   OR EXISTS(
						   SELECT 1 FROM read_units su
						   LEFT JOIN search_chunks sc ON sc.unit_id=su.unit_id AND (sc.part='metadata' OR su.read_body_state='complete')
						   WHERE su.version_id=u.version_id
						     AND su.read_state='ready'
						     AND NOT EXISTS(SELECT 1 FROM search_indexes si WHERE si.version_id=su.version_id AND si.state='pending')
						     AND (u.page_path='' OR coalesce(su.page_path,'')=u.page_path)
						     AND (
							   (u.region_id!='' AND coalesce(su.region_id,'')=u.region_id)
							   OR (u.region_id='' AND coalesce(su.region_id,'')='')
							   OR (u.region_id!='' AND coalesce(su.region_id,'')='' AND su.read_body_state='complete' AND NOT EXISTS(SELECT 1 FROM read_units su2 WHERE su2.version_id=u.version_id AND coalesce(su2.page_path,'')=u.page_path AND coalesce(su2.region_id,'')=u.region_id))
						     )
						     AND (
							   instr(lower(coalesce(su.title,'')), tm.value)>0
							   OR instr(lower(coalesce(sc.title,'')), tm.value)>0
							   OR instr(' '||lower(coalesce(sc.terms,''))||' ', ' '||tm.value||' ')>0
							   OR (length(tm.value)>=5 AND instr(lower(coalesce(sc.terms,'')), tm.value)>0)
							   OR instr(lower(coalesce(sc.display_body,'')), tm.value)>0
							   OR instr(lower(coalesce(sc.body,'')), tm.value)>0
						     )
					   )
				), 0) AS search_hits
			FROM eligible_units u
			WHERE NOT (u.version_id=? AND u.page_path=? AND u.region_id=?)
		)
		SELECT project_id, document_id, version_id, page_path, region_id, unit_kind, target_set_id, doc_title
		FROM scored_units
		WHERE ref_hit>0 OR source_hit>0 OR search_hits>0
		ORDER BY (ref_hit*100 + source_hit*50 + search_hits) DESC, version_id ASC, page_path ASC, region_id ASC
		LIMIT ?`,
		scanJobID, scanJobID, scanJobID,
		focalVersionID, focalPagePath, focalPagePath, focalRegionID, focalRegionID,
		pathsJSON, stemsJSON, termsJSON,
		focalVersionID, focalPagePath, focalRegionID,
		limit,
	)
	if err != nil {
		return nil, skipped, err
	}
	defer rows.Close()
	var out []domain.CandidateTarget
	for rows.Next() {
		var c domain.CandidateTarget
		if err := rows.Scan(&c.ProjectID, &c.DocumentID, &c.VersionID, &c.PagePath, &c.RegionID, &c.UnitKind, &c.TargetSetID, &c.Title); err != nil {
			return nil, skipped, err
		}
		out = append(out, c)
	}
	return out, skipped, rows.Err()
}

func nullablePtr(p *string) any {
	if p == nil || *p == "" {
		return nil
	}
	return *p
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func optStrPtr(s string) *string {
	if s == "" {
		return nil
	}
	v := s
	return &v
}

const maintenanceScheduleColumns = `schedule_key, scope_kind, project_id, mode, interval_seconds, cron_expr, timezone, coalesce_policy, spec_hash, config_revision, effective_policy_json, basis_at, next_due_at, last_checked_at, last_triggered_at, last_occurrence_id, last_job_id, last_outcome, last_coalesced_count, unchecked_from_at, first_missed_due_at, unchecked_to_at, missed_due_count, unchecked_reason, updated_at`

func scanMaintenanceScheduleRow(scan func(...any) error) (domain.MaintenanceScheduleState, error) {
	var s domain.MaintenanceScheduleState
	var effRaw []byte
	var nextDue, lastChecked, lastTriggered, lastOcc, lastJob string
	err := scan(
		&s.ScheduleKey, &s.ScopeKind, &s.ProjectID, &s.Mode, &s.IntervalSeconds,
		&s.CronExpr, &s.Timezone, &s.CoalescePolicy, &s.SpecHash, &s.ConfigRevision,
		&effRaw, &s.BasisAt, &nextDue, &lastChecked, &lastTriggered,
		&lastOcc, &lastJob, &s.LastOutcome, &s.LastCoalescedCount,
		&s.UncheckedFromAt, &s.FirstMissedDueAt, &s.UncheckedToAt,
		&s.MissedDueCount, &s.UncheckedReason, &s.UpdatedAt,
	)
	if err != nil {
		return s, err
	}
	s.EffectivePolicyJSON = effRaw
	s.NextDueAt = optStrPtr(nextDue)
	s.LastCheckedAt = optStrPtr(lastChecked)
	s.LastTriggeredAt = optStrPtr(lastTriggered)
	s.LastOccurrenceID = optStrPtr(lastOcc)
	s.LastJobID = optStrPtr(lastJob)
	return s, nil
}

func (t *writeTx) UpsertMaintenanceSchedule(s domain.MaintenanceScheduleState) error {
	eff := s.EffectivePolicyJSON
	if len(eff) == 0 {
		eff = []byte("{}")
	}
	coalescePolicy := s.CoalescePolicy
	if coalescePolicy == "" {
		coalescePolicy = "coalesce_one"
	}
	tz := s.Timezone
	if tz == "" {
		tz = "UTC"
	}
	updatedAt := s.UpdatedAt
	if updatedAt == "" {
		updatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	basisAt := s.BasisAt
	if basisAt == "" {
		basisAt = updatedAt
	}
	return t.exec(`INSERT INTO maintenance_schedules(schedule_key, scope_kind, project_id, mode, interval_seconds, cron_expr, timezone, coalesce_policy, spec_hash, config_revision, effective_policy_json, basis_at, next_due_at, last_checked_at, last_triggered_at, last_occurrence_id, last_job_id, last_outcome, last_coalesced_count, unchecked_from_at, first_missed_due_at, unchecked_to_at, missed_due_count, unchecked_reason, updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(schedule_key) DO UPDATE SET scope_kind=excluded.scope_kind, project_id=excluded.project_id, mode=excluded.mode, interval_seconds=excluded.interval_seconds, cron_expr=excluded.cron_expr, timezone=excluded.timezone, coalesce_policy=excluded.coalesce_policy, spec_hash=excluded.spec_hash, config_revision=excluded.config_revision, effective_policy_json=excluded.effective_policy_json, basis_at=excluded.basis_at, next_due_at=excluded.next_due_at, last_checked_at=excluded.last_checked_at, last_triggered_at=excluded.last_triggered_at, last_occurrence_id=excluded.last_occurrence_id, last_job_id=excluded.last_job_id, last_outcome=excluded.last_outcome, last_coalesced_count=excluded.last_coalesced_count, unchecked_from_at=excluded.unchecked_from_at, first_missed_due_at=excluded.first_missed_due_at, unchecked_to_at=excluded.unchecked_to_at, missed_due_count=excluded.missed_due_count, unchecked_reason=excluded.unchecked_reason, updated_at=excluded.updated_at`,
		s.ScheduleKey, s.ScopeKind, s.ProjectID, s.Mode, s.IntervalSeconds,
		s.CronExpr, tz, coalescePolicy, s.SpecHash, s.ConfigRevision,
		eff, basisAt, derefStr(s.NextDueAt), derefStr(s.LastCheckedAt), derefStr(s.LastTriggeredAt),
		derefStr(s.LastOccurrenceID), derefStr(s.LastJobID), s.LastOutcome, s.LastCoalescedCount,
		s.UncheckedFromAt, s.FirstMissedDueAt, s.UncheckedToAt,
		s.MissedDueCount, s.UncheckedReason, updatedAt,
	)
}

func (t *writeTx) MaintenanceSchedule(scheduleKey string) (domain.MaintenanceScheduleState, bool, error) {
	s, err := scanMaintenanceScheduleRow(t.tx.QueryRowContext(t.ctx, `SELECT `+maintenanceScheduleColumns+` FROM maintenance_schedules WHERE schedule_key=?`, scheduleKey).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.MaintenanceScheduleState{}, false, nil
	}
	if err != nil {
		return domain.MaintenanceScheduleState{}, false, err
	}
	return s, true, nil
}

func (t *writeTx) MaintenanceSchedules() ([]domain.MaintenanceScheduleState, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT `+maintenanceScheduleColumns+` FROM maintenance_schedules ORDER BY CASE WHEN scope_kind='library' THEN 0 ELSE 1 END, schedule_key ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.MaintenanceScheduleState{}
	for rows.Next() {
		s, e := scanMaintenanceScheduleRow(rows.Scan)
		if e != nil {
			return nil, e
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (t *writeTx) DeleteStaleMaintenanceSchedules(activeKeys []string) error {
	if len(activeKeys) == 0 {
		return t.exec(`DELETE FROM maintenance_schedules WHERE scope_kind != 'library'`)
	}
	return t.exec(`DELETE FROM maintenance_schedules WHERE schedule_key NOT IN (SELECT value FROM json_each(?))`, string(jsonBytes(activeKeys)))
}

const scheduleOccurrenceColumns = `occurrence_id, schedule_key, config_revision, scheduled_due_at, triggered_at, outcome, reason, job_id, operation_id, coalesced_missed_count, missed_due_count, unchecked_from_at, first_missed_due_at, unchecked_to_at, unchecked_reason, trigger_json`

func scanScheduleOccurrenceRow(scan func(...any) error) (domain.ScheduleOccurrence, error) {
	var o domain.ScheduleOccurrence
	var trigRaw []byte
	err := scan(
		&o.OccurrenceID, &o.ScheduleKey, &o.ConfigRevision, &o.ScheduledDueAt,
		&o.TriggeredAt, &o.Outcome, &o.Reason, &o.JobID, &o.OperationID,
		&o.CoalescedMissedCount, &o.MissedDueCount, &o.UncheckedFromAt,
		&o.FirstMissedDueAt, &o.UncheckedToAt, &o.UncheckedReason, &trigRaw,
	)
	if err != nil {
		return o, err
	}
	o.TriggerJSON = trigRaw
	return o, nil
}

func triggerReportFromOccurrence(o domain.ScheduleOccurrence) domain.ScheduleTriggerReport {
	var rep domain.ScheduleTriggerReport
	if len(o.TriggerJSON) > 0 && json.Unmarshal(o.TriggerJSON, &rep) == nil && rep.OccurrenceID != "" {
		if rep.UncheckedWindow != nil && rep.UncheckedWindow.ScheduleKey == "" {
			rep.UncheckedWindow.ScheduleKey = o.ScheduleKey
		}
		return rep
	}
	rep = domain.ScheduleTriggerReport{
		OccurrenceID:         o.OccurrenceID,
		ScheduleKey:          o.ScheduleKey,
		ConfigRevision:       o.ConfigRevision,
		ScheduledDueAt:       o.ScheduledDueAt,
		TriggeredAt:          o.TriggeredAt,
		Outcome:              o.Outcome,
		JobID:                o.JobID,
		OperationID:          o.OperationID,
		CoalescedMissedCount: o.CoalescedMissedCount,
		MissedDueCount:       o.MissedDueCount,
	}
	if o.UncheckedReason != "" {
		rep.UncheckedWindow = &domain.ScheduleUncheckedWindow{
			ScheduleKey:          o.ScheduleKey,
			FromAt:               o.UncheckedFromAt,
			FirstMissedDueAt:     o.FirstMissedDueAt,
			ToAt:                 o.UncheckedToAt,
			MissedDueCount:       o.MissedDueCount,
			CoalescedMissedCount: o.CoalescedMissedCount,
			Reason:               o.UncheckedReason,
		}
	}
	return rep
}

func (t *writeTx) RecordScheduleOccurrence(occ domain.ScheduleOccurrence) error {
	if occ.MissedDueCount < 1 {
		occ.MissedDueCount = 1
	}
	trig := occ.TriggerJSON
	if len(trig) == 0 {
		trig = jsonBytes(triggerReportFromOccurrence(occ))
	}
	return t.exec(`INSERT INTO schedule_occurrences(occurrence_id, schedule_key, config_revision, scheduled_due_at, triggered_at, outcome, reason, job_id, operation_id, coalesced_missed_count, missed_due_count, unchecked_from_at, first_missed_due_at, unchecked_to_at, unchecked_reason, trigger_json) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(occurrence_id) DO UPDATE SET outcome=excluded.outcome, reason=excluded.reason, job_id=excluded.job_id, operation_id=excluded.operation_id, coalesced_missed_count=excluded.coalesced_missed_count, missed_due_count=excluded.missed_due_count, unchecked_from_at=excluded.unchecked_from_at, first_missed_due_at=excluded.first_missed_due_at, unchecked_to_at=excluded.unchecked_to_at, unchecked_reason=excluded.unchecked_reason, trigger_json=excluded.trigger_json`,
		occ.OccurrenceID, occ.ScheduleKey, occ.ConfigRevision, occ.ScheduledDueAt,
		occ.TriggeredAt, occ.Outcome, occ.Reason, occ.JobID, occ.OperationID,
		occ.CoalescedMissedCount, occ.MissedDueCount, occ.UncheckedFromAt,
		occ.FirstMissedDueAt, occ.UncheckedToAt, occ.UncheckedReason, trig,
	)
}

func (t *writeTx) ScheduleOccurrence(occurrenceID string) (domain.ScheduleOccurrence, bool, error) {
	o, err := scanScheduleOccurrenceRow(t.tx.QueryRowContext(t.ctx, `SELECT `+scheduleOccurrenceColumns+` FROM schedule_occurrences WHERE occurrence_id=?`, occurrenceID).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ScheduleOccurrence{}, false, nil
	}
	if err != nil {
		return domain.ScheduleOccurrence{}, false, err
	}
	return o, true, nil
}

func (t *writeTx) ScheduleOccurrences(scheduleKey string, limit int) ([]domain.ScheduleOccurrence, error) {
	if limit <= 0 {
		limit = 50
	}
	var (
		rows *sql.Rows
		err  error
	)
	if scheduleKey != "" {
		rows, err = t.tx.QueryContext(t.ctx, `SELECT `+scheduleOccurrenceColumns+` FROM schedule_occurrences WHERE schedule_key=? ORDER BY triggered_at DESC, occurrence_id DESC LIMIT ?`, scheduleKey, limit)
	} else {
		rows, err = t.tx.QueryContext(t.ctx, `SELECT `+scheduleOccurrenceColumns+` FROM schedule_occurrences ORDER BY triggered_at DESC, occurrence_id DESC LIMIT ?`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ScheduleOccurrence{}
	for rows.Next() {
		o, e := scanScheduleOccurrenceRow(rows.Scan)
		if e != nil {
			return nil, e
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (t *writeTx) SchedulerStatus() (domain.SchedulerStatus, error) {
	out := domain.SchedulerStatus{
		Available:        true,
		Paused:           false,
		Reason:           nil,
		Schedules:        []domain.MaintenanceScheduleState{},
		RecentCoalesced:  []domain.ScheduleTriggerReport{},
		UncheckedWindows: []domain.ScheduleUncheckedWindow{},
	}
	hold, err := t.RecoveryHold()
	if err != nil {
		return out, err
	}
	if hold != nil && hold.State != "reviewed" {
		out.Paused = true
		r := "recovery_hold_pending_review"
		out.Reason = &r
	}
	schedules, err := t.MaintenanceSchedules()
	if err != nil {
		return out, err
	}
	out.Schedules = schedules
	var maxChecked, minDue string
	for _, s := range schedules {
		if s.LastCheckedAt != nil && *s.LastCheckedAt != "" {
			if maxChecked == "" || *s.LastCheckedAt > maxChecked {
				maxChecked = *s.LastCheckedAt
			}
		}
		if !out.Paused && (s.Mode == "interval" || s.Mode == "calendar") && s.NextDueAt != nil && *s.NextDueAt != "" {
			if minDue == "" || *s.NextDueAt < minDue {
				minDue = *s.NextDueAt
			}
		}
	}
	out.LastCheckedAt = optStrPtr(maxChecked)
	if !out.Paused {
		out.NextDueAt = optStrPtr(minDue)
	}
	coalRows, err := t.tx.QueryContext(t.ctx, `SELECT `+scheduleOccurrenceColumns+` FROM schedule_occurrences WHERE outcome='coalesced_active' OR coalesced_missed_count > 0 ORDER BY triggered_at DESC, occurrence_id DESC LIMIT 20`)
	if err != nil {
		return out, err
	}
	var rawCoal []domain.ScheduleOccurrence
	for coalRows.Next() {
		o, e := scanScheduleOccurrenceRow(coalRows.Scan)
		if e != nil {
			coalRows.Close()
			return out, e
		}
		rawCoal = append(rawCoal, o)
	}
	if e := coalRows.Err(); e != nil {
		coalRows.Close()
		return out, e
	}
	coalRows.Close()
	for _, o := range rawCoal {
		rep := triggerReportFromOccurrence(o)
		if rep.JobID != "" {
			if j, je := t.Job(rep.JobID); je == nil {
				rep.TargetJobState = j.State
			}
		}
		out.RecentCoalesced = append(out.RecentCoalesced, rep)
	}

	seenUnchecked := map[string]bool{}
	uncRows, err := t.tx.QueryContext(t.ctx, `SELECT `+scheduleOccurrenceColumns+` FROM schedule_occurrences WHERE unchecked_reason != '' ORDER BY triggered_at DESC, occurrence_id DESC LIMIT 20`)
	if err != nil {
		return out, err
	}
	for uncRows.Next() {
		o, e := scanScheduleOccurrenceRow(uncRows.Scan)
		if e != nil {
			uncRows.Close()
			return out, e
		}
		w := domain.ScheduleUncheckedWindow{
			ScheduleKey:          o.ScheduleKey,
			FromAt:               o.UncheckedFromAt,
			FirstMissedDueAt:     o.FirstMissedDueAt,
			ToAt:                 o.UncheckedToAt,
			MissedDueCount:       o.MissedDueCount,
			CoalescedMissedCount: o.CoalescedMissedCount,
			Reason:               o.UncheckedReason,
		}
		key := w.ScheduleKey + "|" + w.FromAt + "|" + w.FirstMissedDueAt + "|" + w.ToAt + "|" + w.Reason
		if !seenUnchecked[key] {
			seenUnchecked[key] = true
			out.UncheckedWindows = append(out.UncheckedWindows, w)
		}
	}
	if e := uncRows.Err(); e != nil {
		uncRows.Close()
		return out, e
	}
	uncRows.Close()

	for _, s := range schedules {
		if s.UncheckedReason != "" && s.MissedDueCount >= 1 && s.FirstMissedDueAt != "" && (s.UncheckedFromAt != "" || s.UncheckedToAt != "") {
			coalesced := 0
			if s.MissedDueCount > 1 {
				coalesced = s.MissedDueCount - 1
			}
			w := domain.ScheduleUncheckedWindow{
				ScheduleKey:          s.ScheduleKey,
				FromAt:               s.UncheckedFromAt,
				FirstMissedDueAt:     s.FirstMissedDueAt,
				ToAt:                 s.UncheckedToAt,
				MissedDueCount:       s.MissedDueCount,
				CoalescedMissedCount: coalesced,
				Reason:               s.UncheckedReason,
			}
			key := w.ScheduleKey + "|" + w.FromAt + "|" + w.FirstMissedDueAt + "|" + w.ToAt + "|" + w.Reason
			if !seenUnchecked[key] {
				seenUnchecked[key] = true
				out.UncheckedWindows = append(out.UncheckedWindows, w)
			}
		}
	}
	return out, nil
}

func (s *Store) SchedulerStatus(ctx context.Context) (domain.SchedulerStatus, error) {
	var out domain.SchedulerStatus
	err := s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		out, e = tx.SchedulerStatus()
		return e
	})
	return out, err
}
