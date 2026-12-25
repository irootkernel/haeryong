package sqlite

import (
	"database/sql"
	"strings"

	"haeryong.local/haeryong/internal/domain"
)

// managerRunsMigration rebuilds findings (and its foreign-key children, following
// the migration-13 lifecycle_plans pattern) so findings.kind permits
// 'lifecycle_proposal' while keeping exact DDL parity with validateDDL.
const managerRunsMigration = `
ALTER TABLE finding_effects RENAME TO lp_saved_finding_effects;
ALTER TABLE finding_decision_bases RENAME TO lp_saved_finding_decision_bases;
ALTER TABLE management_link_states RENAME TO lp_saved_management_link_states;
ALTER TABLE finding_generations RENAME TO lp_saved_finding_generations;
ALTER TABLE findings RENAME TO lp_saved_findings;
DROP INDEX IF EXISTS findings_by_job_order;
DROP INDEX IF EXISTS findings_by_version_status;
DROP INDEX IF EXISTS findings_by_project_status;
DROP INDEX IF EXISTS findings_by_fingerprint;
DROP INDEX IF EXISTS finding_effects_effect;
DROP INDEX IF EXISTS management_link_states_effect;
DROP INDEX IF EXISTS finding_generations_root;
DROP INDEX IF EXISTS finding_generations_scan;
CREATE TABLE findings(finding_id TEXT PRIMARY KEY,job_id TEXT NOT NULL REFERENCES jobs(job_id) ON DELETE CASCADE,project_id TEXT NOT NULL REFERENCES projects(project_id),document_id TEXT,version_id TEXT,page_path TEXT,region_id TEXT,kind TEXT NOT NULL CHECK(kind IN ('backlink_index_repair','related_explanation','topic_assignment','freshness_assessment','new_version_proposal','new_document_proposal','lifecycle_proposal')),origin TEXT NOT NULL CHECK(origin IN ('deterministic','ai')),target_set_id TEXT,evidence_json BLOB NOT NULL DEFAULT '[]' CHECK(json_valid(evidence_json)),evidence_fingerprint TEXT NOT NULL,rationale TEXT NOT NULL DEFAULT '',uncertainty TEXT NOT NULL DEFAULT '',proposal_json BLOB NOT NULL DEFAULT '{}' CHECK(json_valid(proposal_json)),status TEXT NOT NULL CHECK(status IN ('proposed','applied','rejected','stale','blocked','undone')),approval_required INTEGER NOT NULL CHECK(approval_required IN (0,1)),reason TEXT NOT NULL DEFAULT '',config_revision INTEGER NOT NULL CHECK(config_revision>=1),permissions_revision INTEGER NOT NULL CHECK(permissions_revision>=1),applied_ref_json BLOB CHECK(applied_ref_json IS NULL OR json_valid(applied_ref_json)),decided_by TEXT,decided_at TEXT,revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>=1),created_at TEXT NOT NULL,updated_at TEXT NOT NULL,CHECK(region_id IS NULL OR page_path IS NOT NULL),CHECK(kind='new_document_proposal' OR (document_id IS NOT NULL AND document_id!='' AND version_id IS NOT NULL AND version_id!='')));
CREATE INDEX findings_by_job_order ON findings(job_id,created_at,finding_id);
CREATE INDEX findings_by_version_status ON findings(version_id,status,finding_id);
CREATE INDEX findings_by_project_status ON findings(project_id,status,created_at,finding_id);
CREATE INDEX findings_by_fingerprint ON findings(project_id,kind,evidence_fingerprint);
CREATE TABLE finding_effects(finding_id TEXT PRIMARY KEY REFERENCES findings(finding_id) ON DELETE CASCADE,effect_id TEXT NOT NULL,kind TEXT NOT NULL,effect_revision INTEGER NOT NULL CHECK(effect_revision>=1));
CREATE INDEX finding_effects_effect ON finding_effects(effect_id,finding_id);
CREATE TABLE finding_decision_bases(finding_id TEXT PRIMARY KEY REFERENCES findings(finding_id) ON DELETE CASCADE,value BLOB NOT NULL CHECK(json_valid(value)));
CREATE TABLE management_link_states(finding_id TEXT PRIMARY KEY REFERENCES findings(finding_id) ON DELETE CASCADE,effect_id TEXT NOT NULL,finding_revision INTEGER NOT NULL CHECK(finding_revision>=1),active INTEGER NOT NULL CHECK(active IN (0,1)));
CREATE INDEX management_link_states_effect ON management_link_states(effect_id,finding_id);
CREATE TABLE finding_generations(job_id TEXT PRIMARY KEY REFERENCES generation_intents(job_id),draft_id TEXT NOT NULL UNIQUE REFERENCES drafts(draft_id),finding_id TEXT NOT NULL REFERENCES findings(finding_id) ON DELETE CASCADE,scan_job_id TEXT NOT NULL REFERENCES scan_runs(job_id),admission_kind TEXT NOT NULL CHECK(admission_kind IN ('scan_policy','owner_selected','owner_retry')),predecessor_draft_id TEXT UNIQUE REFERENCES drafts(draft_id),value BLOB NOT NULL CHECK(json_valid(value)));
CREATE UNIQUE INDEX finding_generations_root ON finding_generations(finding_id) WHERE predecessor_draft_id IS NULL;
CREATE INDEX finding_generations_scan ON finding_generations(scan_job_id,draft_id);
INSERT INTO findings SELECT * FROM lp_saved_findings;
INSERT INTO finding_effects SELECT * FROM lp_saved_finding_effects;
INSERT INTO finding_decision_bases SELECT * FROM lp_saved_finding_decision_bases;
INSERT INTO management_link_states SELECT * FROM lp_saved_management_link_states;
INSERT INTO finding_generations SELECT * FROM lp_saved_finding_generations;
DROP TABLE lp_saved_finding_generations;
DROP TABLE lp_saved_management_link_states;
DROP TABLE lp_saved_finding_decision_bases;
DROP TABLE lp_saved_finding_effects;
DROP TABLE lp_saved_findings;
`

func (t *writeTx) ListManagerProposals(filter domain.ManagerProposalFilter, afterCreatedAt, afterID string, limit int) ([]domain.Finding, error) {
	if limit < 1 {
		limit = domain.ManagerDefaultLimit
	}
	if limit > domain.ManagerMaxLimit+1 {
		limit = domain.ManagerMaxLimit + 1
	}
	var conds []string
	var args []any
	conds = append(conds, `f.origin='ai'`)
	conds = append(conds, `f.reason!='document_purged'`)
	conds = append(conds, `NOT EXISTS(SELECT 1 FROM documents d WHERE d.document_id=f.document_id AND d.lifecycle='purged')`)
	conds = append(conds, `NOT EXISTS(SELECT 1 FROM purged_versions pv WHERE pv.version_id=f.version_id)`)
	conds = append(conds, `(EXISTS(SELECT 1 FROM jobs j WHERE j.job_id=f.job_id AND (json_extract(j.scope,'$.origin') IN ('manager_mcp','manager_run') OR json_extract(j.scope,'$.run_kind')='manager' OR f.kind='lifecycle_proposal')) OR EXISTS(SELECT 1 FROM scan_runs sr WHERE sr.job_id=f.job_id AND json_extract(sr.requested_scope,'$.run_kind')='manager'))`)
	if filter.ProjectID != "" {
		conds = append(conds, `f.project_id=?`)
		args = append(args, filter.ProjectID)
	}
	if filter.DocumentID != "" {
		conds = append(conds, `f.document_id=?`)
		args = append(args, filter.DocumentID)
	}
	if filter.ExcludeTrashed {
		conds = append(conds, `NOT EXISTS(SELECT 1 FROM documents d WHERE d.document_id=f.document_id AND d.lifecycle IN ('trash','purged'))`)
		conds = append(conds, `NOT EXISTS(SELECT 1 FROM projects p WHERE p.project_id=f.project_id AND p.lifecycle!='active')`)
		conds = append(conds, `NOT EXISTS(SELECT 1 FROM documents td WHERE td.document_id=json_extract(f.proposal_json,'$.target_document_id') AND td.lifecycle IN ('trash','purged'))`)
		conds = append(conds, `NOT EXISTS(SELECT 1 FROM projects tp WHERE tp.project_id=json_extract(f.proposal_json,'$.target_project_id') AND tp.lifecycle!='active')`)
		conds = append(conds, `NOT EXISTS(SELECT 1 FROM documents rd WHERE rd.document_id=json_extract(f.proposal_json,'$.replacing_document_id') AND rd.lifecycle IN ('trash','purged'))`)
	}
	if filter.Kind != "" {
		conds = append(conds, `f.kind=?`)
		args = append(args, filter.Kind)
	}
	if filter.Status != "" {
		conds = append(conds, `f.status=?`)
		args = append(args, filter.Status)
	}
	if filter.AttemptID != "" {
		conds = append(conds, `(json_extract(f.proposal_json,'$.attempt_facts.attempt_id')=? OR EXISTS(SELECT 1 FROM jobs j WHERE j.job_id=f.job_id AND json_extract(j.scope,'$.attempt_id')=?))`)
		args = append(args, filter.AttemptID, filter.AttemptID)
	}
	if afterCreatedAt != "" {
		conds = append(conds, `(f.created_at<? OR (f.created_at=? AND f.finding_id>?))`)
		args = append(args, afterCreatedAt, afterCreatedAt, afterID)
	}
	cols := strings.ReplaceAll(findingColumns, ",", ",f.")
	cols = "f." + cols
	// Fix bare column names cleanly without altering findingColumns.
	query := `SELECT ` + cols + ` FROM findings f WHERE ` + strings.Join(conds, " AND ") + ` ORDER BY f.created_at DESC,f.finding_id ASC LIMIT ?`
	args = append(args, limit)
	rows, err := t.tx.QueryContext(t.ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Finding{}
	for rows.Next() {
		f, err := scanFindingRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (t *writeTx) ListFindingsByAttempt(attemptID string) ([]domain.Finding, error) {
	rows, err := t.tx.QueryContext(
		t.ctx,
		`SELECT `+findingColumns+` FROM findings WHERE json_extract(proposal_json,'$.attempt_facts.attempt_id')=? OR job_id IN (SELECT job_id FROM jobs WHERE json_extract(scope,'$.attempt_id')=?) ORDER BY created_at ASC,finding_id ASC`,
		attemptID, attemptID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Finding{}
	for rows.Next() {
		f, err := scanFindingRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (t *writeTx) CountActiveManagerJobs() (int, error) {
	var n int
	err := t.tx.QueryRowContext(
		t.ctx,
		`SELECT COUNT(*) FROM jobs WHERE kind='scan' AND cancel_requested=0 AND state IN ('queued','running','paused','interrupted') AND json_extract(scope,'$.run_kind')='manager'`,
	).Scan(&n)
	if err != nil && err != sql.ErrNoRows {
		return 0, err
	}
	return n, nil
}
