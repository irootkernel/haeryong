package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"haeryong.local/haeryong/internal/domain"
	"reflect"
)

// Exclusive startup proves only the in-service snapshot consumer stopped.
// Mutable external authoring roots and install journals are never cleaned here.
func (s *Store) recoverAuthoringCaptures(ctx context.Context) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	rows, e := tx.QueryContext(ctx, "SELECT content_set_id FROM authoring_staging")
	if e != nil {
		return e
	}
	var sets []string
	for rows.Next() {
		var set string
		if e = rows.Scan(&set); e != nil {
			rows.Close()
			return e
		}
		sets = append(sets, set)
	}
	e = errors.Join(rows.Err(), rows.Close())
	if e != nil {
		return e
	}
	t := &writeTx{ctx: ctx, tx: tx}
	for _, set := range sets {
		if e = t.DiscardContentSet(set); e != nil && !errors.Is(e, domain.ErrPinned) {
			return e
		}
		if e = t.ReleaseOwnerPins("authoring_capture", set); e != nil {
			return e
		}
		if e = t.EndAuthoringCapture(set); e != nil {
			return e
		}
	}
	return tx.Commit()
}

const authoringMigration = `
CREATE TABLE authoring_works(work_id TEXT PRIMARY KEY,project_id TEXT NOT NULL REFERENCES projects(project_id),document_id TEXT UNIQUE REFERENCES documents(document_id),revision INTEGER NOT NULL CHECK(revision>=1),value BLOB NOT NULL CHECK(json_valid(value)));
CREATE TABLE authoring_operations(principal_id TEXT NOT NULL,operation_id TEXT NOT NULL,work_id TEXT NOT NULL REFERENCES authoring_works(work_id),PRIMARY KEY(principal_id,operation_id));
CREATE TABLE authoring_staging(content_set_id TEXT PRIMARY KEY,work_id TEXT NOT NULL REFERENCES authoring_works(work_id));
CREATE TABLE local_draft_intents(job_id TEXT PRIMARY KEY REFERENCES jobs(job_id),draft_id TEXT NOT NULL UNIQUE REFERENCES drafts(draft_id),work_id TEXT NOT NULL REFERENCES authoring_works(work_id),value BLOB NOT NULL CHECK(json_valid(value)));
`

func (t *writeTx) BeginAuthoringCapture(set, work string) error {
	return t.exec("INSERT INTO authoring_staging VALUES(?,?)", set, work)
}
func (t *writeTx) EndAuthoringCapture(set string) error {
	return t.exec("DELETE FROM authoring_staging WHERE content_set_id=?", set)
}

func (t *writeTx) AuthoringWork(id string) (domain.AuthoringWork, error) {
	var v domain.AuthoringWork
	var raw []byte
	var rev int64
	var project string
	var document *string
	e := t.tx.QueryRowContext(t.ctx, "SELECT project_id,document_id,revision,value FROM authoring_works WHERE work_id=?", id).Scan(&project, &document, &rev, &raw)
	if e != nil {
		return v, notFound(e)
	}
	if e = json.Unmarshal(raw, &v); e != nil {
		return v, e
	}
	if v.ID != id || v.ProjectID != project || v.Revision != rev || !reflect.DeepEqual(v.DocumentID, document) {
		return v, domain.ErrContentIntegrity
	}
	return v, nil
}
func (t *writeTx) AuthoringByDocument(id string) (domain.AuthoringWork, error) {
	var work string
	e := t.tx.QueryRowContext(t.ctx, "SELECT work_id FROM authoring_works WHERE document_id=?", id).Scan(&work)
	if e != nil {
		return domain.AuthoringWork{}, notFound(e)
	}
	return t.AuthoringWork(work)
}
func (t *writeTx) AuthoringByOperation(principal, id string) (domain.AuthoringWork, error) {
	var work string
	e := t.tx.QueryRowContext(t.ctx, "SELECT work_id FROM authoring_operations WHERE principal_id=? AND operation_id=?", principal, id).Scan(&work)
	if e != nil {
		return domain.AuthoringWork{}, notFound(e)
	}
	return t.AuthoringWork(work)
}
func (t *writeTx) PutAuthoringWork(v domain.AuthoringWork, expected int64) error {
	if v.ID == "" || v.ProjectID == "" || v.PrincipalID == "" {
		return domain.ErrInvalidTarget
	}
	if expected == 0 {
		v.Revision = 1
		if e := t.exec("INSERT INTO authoring_works VALUES(?,?,?,?,?)", v.ID, v.ProjectID, v.DocumentID, v.Revision, jsonBytes(v)); e != nil {
			return e
		}
		if v.OperationID != "" {
			return t.exec("INSERT INTO authoring_operations VALUES(?,?,?)", v.PrincipalID, v.OperationID, v.ID)
		}
		return nil
	}
	old, e := t.AuthoringWork(v.ID)
	if e != nil {
		return e
	}
	if old.Revision != expected {
		return domain.ErrPrecondition
	}
	if old.ProjectID != v.ProjectID || old.PrincipalID != v.PrincipalID || old.DocumentID != nil && !reflect.DeepEqual(old.DocumentID, v.DocumentID) {
		return domain.ErrInvalidTarget
	}
	v.Revision = expected + 1
	if e = t.exec("UPDATE authoring_works SET document_id=?,revision=?,value=? WHERE work_id=? AND revision=?", v.DocumentID, v.Revision, jsonBytes(v), v.ID, expected); e != nil {
		return e
	}
	if v.OperationID != "" {
		return t.exec("INSERT INTO authoring_operations VALUES(?,?,?) ON CONFLICT(principal_id,operation_id) DO NOTHING", v.PrincipalID, v.OperationID, v.ID)
	}
	return nil
}
func (t *writeTx) LocalDraftIntent(job string) (domain.LocalDraftIntent, error) {
	var v domain.LocalDraftIntent
	var raw []byte
	e := t.tx.QueryRowContext(t.ctx, "SELECT value FROM local_draft_intents WHERE job_id=?", job).Scan(&raw)
	if e != nil {
		return v, notFound(e)
	}
	if e = json.Unmarshal(raw, &v); e != nil {
		return v, e
	}
	if v.JobID != job {
		return v, domain.ErrInvalidTarget
	}
	return v, nil
}
func (t *writeTx) CreateLocalDraftIntent(v domain.LocalDraftIntent) error {
	d, e := t.Draft(v.DraftID)
	if e != nil {
		return e
	}
	j, e := t.Job(v.JobID)
	if e != nil {
		return e
	}
	w, e := t.AuthoringWork(v.WorkID)
	if e != nil {
		return e
	}
	if d.Origin != "local_authoring" || d.Lineage != nil || d.JobID != j.ID || j.Kind != "local_authoring" || d.State != "preparing" || w.ProjectID != d.ProjectID || v.Import.ProjectID != d.ProjectID || v.Import.DocumentID != d.AllocatedDocumentID || v.PrincipalID != w.PrincipalID {
		return domain.ErrInvalidTarget
	}
	return t.exec("INSERT INTO local_draft_intents VALUES(?,?,?,?)", v.JobID, v.DraftID, v.WorkID, jsonBytes(v))
}
