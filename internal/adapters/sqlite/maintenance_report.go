package sqlite

import "haeryong.local/haeryong/internal/domain"

// Main's worker invokes this after its native UpdateScanRun refresh, in the
// same writer transaction. Existing rows hold the snapshot; no new ledger or
// schema is introduced. Reads and owner generation never call this write hook.
func (t *writeTx) SaveScanReportSnapshot(jobID string, report domain.ScanReport) error {
	if report.JobID != "" && report.JobID != jobID {
		return domain.ErrInvalidTarget
	}
	if report.ScheduleTrigger == nil || len(report.CoalescedTriggers) == 0 {
		if stored, err := t.ScanRun(jobID); err == nil {
			if report.ScheduleTrigger == nil && stored.Report.ScheduleTrigger != nil {
				report.ScheduleTrigger = stored.Report.ScheduleTrigger
			}
			if len(report.CoalescedTriggers) == 0 && len(stored.Report.CoalescedTriggers) > 0 {
				report.CoalescedTriggers = stored.Report.CoalescedTriggers
			}
		}
	}
	raw := jsonBytes(report)
	if err := t.exec(`UPDATE scan_runs SET report=? WHERE job_id=?`, raw, jobID); err != nil {
		return err
	}
	return t.SetJobResult(jobID, raw)
}

// MaintenanceAttempts returns actual durable attempt identities, never budget
// reservations or a count inferred from job/draft state. Proven pre-dispatch
// cancellations are excluded exactly as in the existing automatic budget read.
func (t *writeTx) MaintenanceAttempts(scan string) (map[string]string, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT a.attempt_id,coalesce(g.admission_kind,'scan_policy') FROM provider_attempts a JOIN jobs j ON j.job_id=a.job_id LEFT JOIN finding_generations g ON g.job_id=j.job_id WHERE (g.scan_job_id=? OR (j.kind='maintenance' AND j.parent_id=?)) AND a.may_have_dispatched=1 UNION SELECT o.attempt_id,coalesce(g.admission_kind,'scan_policy') FROM provider_orphans o LEFT JOIN jobs j ON j.job_id=json_extract(o.value,'$.job_id') OR o.attempt_id IN (SELECT prior_attempt_id FROM provider_linked_retry_authorizations lr WHERE lr.job_id=j.job_id AND lr.decision='reconcile_only') LEFT JOIN finding_generations g ON g.job_id=j.job_id WHERE (g.scan_job_id=? OR (j.kind='maintenance' AND j.parent_id=?)) AND (coalesce(json_extract(o.value,'$.may_have_dispatched'),1)!=0 OR o.state IN ('dispatching','running','outcome_unknown')) ORDER BY 1`, scan, scan, scan, scan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, kind string
		if err = rows.Scan(&id, &kind); err != nil {
			return nil, err
		}
		out[id] = kind
	}
	return out, rows.Err()
}

// Membership is exact (target, kind, page, region). A later run's contribution
// at the same target cannot be counted as work performed by this scan.
func (t *writeTx) MaintenanceAssessmentUnits(scan, version string) ([]domain.AssessmentUnit, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT u.coverage_set_id,u.assessment_id,u.target_set_id,u.kind,u.page_path,u.region_id,u.outcome,coalesce(u.discrepancy,''),coalesce(u.reason,''),a.created_at FROM assessment_units u JOIN assessments a USING(assessment_id) JOIN coverage_sets c ON c.coverage_set_id=u.coverage_set_id WHERE a.version_id=? AND c.origin=? ORDER BY a.created_at,a.assessment_id,u.kind,u.page_path,u.region_id`, version, "freshness:"+scan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.AssessmentUnit{}
	for rows.Next() {
		var u domain.AssessmentUnit
		if err = rows.Scan(&u.CoverageSetID, &u.AssessmentID, &u.TargetSetID, &u.Kind, &u.PagePath, &u.RegionID, &u.Outcome, &u.Discrepancy, &u.Reason, &u.AssessedAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// One scan-scoped read replaces one assessment query per captured member on
// every progress snapshot. Keep complete tuple/provenance rows; actor visibility
// and exact Reviewed state are still checked by the caller in this transaction.
func (t *writeTx) MaintenanceAssessmentUnitsByVersion(scan string) (map[string][]domain.AssessmentUnit, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT a.version_id,u.coverage_set_id,u.assessment_id,u.target_set_id,u.kind,u.page_path,u.region_id,u.outcome,coalesce(u.discrepancy,''),coalesce(u.reason,''),a.created_at FROM assessment_units u JOIN assessments a USING(assessment_id) JOIN coverage_sets c ON c.coverage_set_id=u.coverage_set_id WHERE a.version_id IN (SELECT version_id FROM scan_captured_versions WHERE job_id=?) AND c.origin=? ORDER BY a.version_id,a.created_at,a.assessment_id,u.kind,u.page_path,u.region_id`, scan, "freshness:"+scan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]domain.AssessmentUnit{}
	for rows.Next() {
		var version string
		var u domain.AssessmentUnit
		if err = rows.Scan(&version, &u.CoverageSetID, &u.AssessmentID, &u.TargetSetID, &u.Kind, &u.PagePath, &u.RegionID, &u.Outcome, &u.Discrepancy, &u.Reason, &u.AssessedAt); err != nil {
			return nil, err
		}
		out[version] = append(out[version], u)
	}
	return out, rows.Err()
}
