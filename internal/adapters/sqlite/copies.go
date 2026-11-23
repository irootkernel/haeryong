package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"haeryong.local/haeryong/internal/domain"
)

const copyMigration = `CREATE TABLE copy_sets(set_id TEXT PRIMARY KEY,kind TEXT NOT NULL CHECK(kind IN ('backup','export')),stage TEXT NOT NULL,job_id TEXT,value BLOB NOT NULL CHECK(json_valid(value)));
CREATE INDEX copy_sets_kind ON copy_sets(kind,set_id);
CREATE TABLE copy_versions(set_id TEXT NOT NULL REFERENCES copy_sets(set_id),version_id TEXT NOT NULL,document_id TEXT NOT NULL,content_set_id TEXT NOT NULL,payload_sha TEXT NOT NULL,manifest_sha TEXT NOT NULL,metadata_sha TEXT NOT NULL,PRIMARY KEY(set_id,version_id));
CREATE TABLE recovery_holds(singleton INTEGER PRIMARY KEY CHECK(singleton=1),value BLOB NOT NULL CHECK(json_valid(value)));
`

func (s *Store) validateCopyDeclarations(ctx context.Context) error {
	normalize := func(v string) string { return strings.TrimSuffix(strings.Join(strings.Fields(v), " "), ";") }
	for _, m := range regexp.MustCompile(`(?s)CREATE (TABLE|INDEX) ([a-z_]+).*?;`).FindAllStringSubmatch(copyMigration, -1) {
		var actual string
		if e := s.db.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type=? AND name=?`, strings.ToLower(m[1]), m[2]).Scan(&actual); e != nil {
			return errors.New("missing copy schema declaration")
		}
		if normalize(actual) != normalize(m[0]) {
			return errors.New("changed copy schema declaration")
		}
	}
	return nil
}
func (t *writeTx) CopySet(id string) (out domain.CopySet, err error) {
	var raw []byte
	err = notFound(t.tx.QueryRowContext(t.ctx, `SELECT value FROM copy_sets WHERE set_id=?`, id).Scan(&raw))
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return
}
func (t *writeTx) PutCopySet(v domain.CopySet) error {
	if e := t.exec(`INSERT INTO copy_sets VALUES(?,?,?,?,?) ON CONFLICT(set_id) DO UPDATE SET stage=excluded.stage,job_id=excluded.job_id,value=excluded.value`, v.ID, v.Kind, v.Stage, nullable(v.JobID), jsonBytes(v)); e != nil {
		return e
	}
	if v.JobID != "" {
		progress := map[string]any{"set_id": v.ID, "stage": v.Stage, "verified_objects": strconv.FormatInt(v.ObjectCount, 10), "current_object_bytes": strconv.FormatInt(v.Offset, 10), "total_objects": nil, "total_bytes": nil, "checkpoint_id": v.ID}
		if v.Error != "" {
			progress["error"] = v.Error
		}
		if e := t.SetJobResult(v.JobID, jsonBytes(progress)); e != nil {
			return e
		}
		if e := t.exec(`UPDATE jobs SET revision=revision+1 WHERE job_id=?`, v.JobID); e != nil {
			return e
		}
		return t.jobUpdated(v.JobID)
	}
	return nil
}
func (t *writeTx) SetCopySetRetirement(v domain.CopySet, expectedStage string) error {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE copy_sets SET stage=?,value=? WHERE set_id=? AND stage=?`, v.Stage, jsonBytes(v), v.ID, expectedStage)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return domain.ErrConflict
	}
	return nil
}

const (
	canonicalUTCNanoLayout                   = "2006-01-02T15:04:05.000000000Z"
	dueCommittedBackupRetirementsEmptyNowSQL = `SELECT value FROM copy_sets WHERE kind='backup' AND stage IN ('expiring','retiring_custody') AND json_extract(value,'$.Runtime')=? AND json_extract(value,'$.LibraryID')=? AND json_extract(value,'$.OwnerID')=? AND ` + committedRetirementRetryKeyExpr + `<'~' ORDER BY ` + committedRetirementRetryKeyExpr + ` ASC, set_id ASC LIMIT ?`
	dueCommittedBackupRetirementsSQL         = `SELECT value FROM copy_sets WHERE kind='backup' AND stage IN ('expiring','retiring_custody') AND json_extract(value,'$.Runtime')=? AND json_extract(value,'$.LibraryID')=? AND json_extract(value,'$.OwnerID')=? AND ` + committedRetirementRetryKeyExpr + `<=? ORDER BY ` + committedRetirementRetryKeyExpr + ` ASC, set_id ASC LIMIT ?`
)

// parseCanonicalUTCRetryAt accepts canonical UTC RFC3339 / RFC3339Nano
// timestamps (YYYY-MM-DDTHH:MM:SSZ or YYYY-MM-DDTHH:MM:SS.<1..9 digits>Z)
// matching committedRetirementRetryKeyExpr, rejecting non-UTC offsets,
// non-canonical forms, and invalid calendar dates.
func parseCanonicalUTCRetryAt(raw string) (time.Time, bool) {
	if len(raw) < 20 || len(raw) > 30 || raw[len(raw)-1] != 'Z' || raw[10] != 'T' {
		return time.Time{}, false
	}
	if len(raw) > 20 {
		if raw[19] != '.' || len(raw) < 22 {
			return time.Time{}, false
		}
		for i := 20; i < len(raw)-1; i++ {
			if raw[i] < '0' || raw[i] > '9' {
				return time.Time{}, false
			}
		}
	}
	ts, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, false
	}
	return ts.UTC().Round(0), true
}

func (t *writeTx) DueCommittedBackupRetirements(now string, limit int) ([]domain.CopySet, error) {
	hold, err := t.RecoveryHold()
	if err != nil {
		return nil, err
	}
	if hold != nil && hold.State != "reviewed" {
		return nil, nil
	}
	lib, err := t.Library()
	if err != nil {
		return nil, err
	}
	auth, err := t.AuthState()
	if err != nil {
		return nil, err
	}
	var (
		rows    *sql.Rows
		nowTime time.Time
	)
	if now == "" {
		rows, err = t.tx.QueryContext(t.ctx, dueCommittedBackupRetirementsEmptyNowSQL, lib.RuntimeGeneration, lib.ID, auth.OwnerID, batch(limit))
	} else {
		var ok bool
		nowTime, ok = parseCanonicalUTCRetryAt(now)
		if !ok {
			return nil, errors.New("invalid retention retry timestamp")
		}
		nowKey := nowTime.Format(canonicalUTCNanoLayout)
		rows, err = t.tx.QueryContext(t.ctx, dueCommittedBackupRetirementsSQL, lib.RuntimeGeneration, lib.ID, auth.OwnerID, nowKey, batch(limit))
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.CopySet{}
	for rows.Next() {
		var raw []byte
		var v domain.CopySet
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		if v.Runtime != lib.RuntimeGeneration || v.LibraryID != lib.ID || v.OwnerID != auth.OwnerID {
			continue
		}
		if v.RetirementNextRetryAt != "" {
			retryAt, ok := parseCanonicalUTCRetryAt(v.RetirementNextRetryAt)
			if !ok {
				continue
			}
			if now != "" && retryAt.After(nowTime) {
				continue
			}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (t *writeTx) CopySets(kind, after string, limit int) ([]domain.CopySet, error) {
	rows, e := t.tx.QueryContext(t.ctx, `SELECT value FROM copy_sets WHERE (?='' OR kind=?) AND set_id>? ORDER BY set_id LIMIT ?`, kind, kind, after, batch(limit))
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []domain.CopySet{}
	for rows.Next() {
		var raw []byte
		var v domain.CopySet
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &v); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (t *writeTx) CaptureCopyVersions(id string, r domain.CopyRequest) error {
	filter := ` AND (?='' OR d.document_id=?) AND (?='' OR d.project_id=?) AND (?='' OR v.version_id=?) AND (?='all' OR d.lifecycle=?)`
	if r.Versions != "all" && r.VersionID == "" {
		filter += ` AND v.version_id=d.latest_version_id`
	}
	_, e := t.tx.ExecContext(t.ctx, `INSERT INTO copy_versions SELECT ?,v.version_id,d.document_id,v.content_set_id,v.payload_sha256,v.manifest_sha256,coalesce(v.supplied_metadata_hash,'') FROM document_versions v JOIN documents d ON d.document_id=v.document_id WHERE v.sequence IS NOT NULL AND d.lifecycle!='purged'`+filter, id, r.DocumentID, r.DocumentID, r.ProjectID, r.ProjectID, r.VersionID, r.VersionID, r.Lifecycle, r.Lifecycle)
	if e != nil {
		return e
	}
	var n int
	if e = t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM copy_versions WHERE set_id=?`, id).Scan(&n); e != nil {
		return e
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}
func (t *writeTx) CopyVersions(id, after string, limit int) ([]domain.CopyVersion, error) {
	rows, e := t.tx.QueryContext(t.ctx, `SELECT document_id,version_id,content_set_id,payload_sha,manifest_sha,metadata_sha FROM copy_versions WHERE set_id=? AND version_id>? ORDER BY version_id LIMIT ?`, id, after, batch(limit))
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []domain.CopyVersion{}
	for rows.Next() {
		var v domain.CopyVersion
		if e = rows.Scan(&v.DocumentID, &v.VersionID, &v.ContentSetID, &v.PayloadSHA, &v.ManifestSHA, &v.MetadataSHA); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (t *writeTx) RecoveryHold() (*domain.RecoveryHold, error) {
	var raw []byte
	e := t.tx.QueryRowContext(t.ctx, `SELECT value FROM recovery_holds WHERE singleton=1`).Scan(&raw)
	if errors.Is(notFound(e), domain.ErrNotFound) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	var v domain.RecoveryHold
	e = json.Unmarshal(raw, &v)
	return &v, e
}
