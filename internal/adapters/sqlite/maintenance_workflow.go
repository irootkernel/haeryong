package sqlite

import (
	"encoding/json"
	"errors"

	"haeryong.local/haeryong/internal/domain"
)

const maintenanceWorkflowMigration = `
CREATE TABLE finding_generations(job_id TEXT PRIMARY KEY REFERENCES generation_intents(job_id),draft_id TEXT NOT NULL UNIQUE REFERENCES drafts(draft_id),finding_id TEXT NOT NULL REFERENCES findings(finding_id) ON DELETE CASCADE,scan_job_id TEXT NOT NULL REFERENCES scan_runs(job_id),admission_kind TEXT NOT NULL CHECK(admission_kind IN ('scan_policy','owner_selected','owner_retry')),predecessor_draft_id TEXT UNIQUE REFERENCES drafts(draft_id),value BLOB NOT NULL CHECK(json_valid(value)));
CREATE UNIQUE INDEX finding_generations_root ON finding_generations(finding_id) WHERE predecessor_draft_id IS NULL;
CREATE INDEX finding_generations_scan ON finding_generations(scan_job_id,draft_id);
`

func (t *writeTx) CreateGenerationLink(v domain.GenerationLink) error {
	if v.FindingID == "" || v.FindingRevision < 1 || v.RootDraftID == "" || v.ScanJobID == "" || v.DraftID == "" || v.JobID == "" {
		return domain.ErrInvalidTarget
	}
	f, err := t.Finding(v.FindingID)
	if err != nil {
		return err
	}
	d, err := t.Draft(v.DraftID)
	if err != nil {
		return err
	}
	if f.JobID != v.ScanJobID || d.JobID != v.JobID || d.Lineage == nil || d.Lineage.FindingID != f.ID {
		return domain.ErrInvalidTarget
	}
	if v.PredecessorDraftID == nil {
		if v.RootDraftID != v.DraftID || v.AdmissionKind == "owner_retry" {
			return domain.ErrInvalidTarget
		}
		var n int
		if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM finding_generations WHERE finding_id=? AND predecessor_draft_id IS NULL`, v.FindingID).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return domain.ErrConflict
		}
	} else {
		if v.AdmissionKind != "owner_retry" {
			return domain.ErrInvalidTarget
		}
		old, err := t.Draft(*v.PredecessorDraftID)
		if err != nil {
			return err
		}
		if old.Lineage == nil || old.Lineage.RootDraftID != v.RootDraftID || old.Lineage.FindingID != v.FindingID || (old.State != "failed" && old.State != "rejected") {
			return domain.ErrTransition
		}
		if _, found, err := t.GenerationSuccessor(old.ID); err != nil {
			return err
		} else if found {
			return domain.ErrConflict
		}
	}
	if err := t.exec(`INSERT INTO finding_generations(job_id,draft_id,finding_id,scan_job_id,admission_kind,predecessor_draft_id,value) VALUES(?,?,?,?,?,?,?)`, v.JobID, v.DraftID, v.FindingID, v.ScanJobID, v.AdmissionKind, v.PredecessorDraftID, jsonBytes(v)); err != nil {
		return err
	}
	g, err := t.GenerationIntent(v.JobID)
	if err != nil {
		return err
	}
	if g.AdmissionReady {
		return t.authorizeFindingRetry(g)
	}
	return nil
}

func (t *writeTx) GenerationLink(job string) (domain.GenerationLink, error) {
	var out domain.GenerationLink
	var raw []byte
	if err := t.tx.QueryRowContext(t.ctx, `SELECT value FROM finding_generations WHERE job_id=?`, job).Scan(&raw); err != nil {
		return out, notFound(err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	if out.JobID != job {
		return out, domain.ErrInvalidTarget
	}
	return out, nil
}

func (t *writeTx) GenerationSuccessor(id string) (domain.GenerationLink, bool, error) {
	var job string
	if err := t.tx.QueryRowContext(t.ctx, `SELECT job_id FROM finding_generations WHERE predecessor_draft_id=?`, id).Scan(&job); err != nil {
		if errors.Is(notFound(err), domain.ErrNotFound) {
			return domain.GenerationLink{}, false, nil
		}
		return domain.GenerationLink{}, false, err
	}
	v, err := t.GenerationLink(job)
	return v, err == nil, err
}

func (t *writeTx) GenerationLinks(scan, after string, limit int) ([]domain.GenerationLink, error) {
	if limit < 1 || limit > 256 {
		return nil, domain.ErrInvalidTarget
	}
	rows, err := t.tx.QueryContext(t.ctx, `SELECT job_id FROM finding_generations WHERE (?='' OR scan_job_id=?) AND draft_id>? ORDER BY draft_id LIMIT ?`, scan, scan, after, limit)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	out := []domain.GenerationLink{}
	for _, id := range ids {
		v, e := t.GenerationLink(id)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, nil
}
