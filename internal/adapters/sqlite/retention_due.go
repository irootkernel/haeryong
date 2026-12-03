package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"time"

	"haeryong.local/haeryong/internal/domain"
)

const (
	defaultDueProbeBudget    = 16
	maxDueProbeBudget        = 32
	defaultCategoryProbeMax  = 8
	probeDetailHoldAndPinSQL = `SELECT EXISTS(SELECT 1 FROM resource_revisions h WHERE h.resource_kind='restore_job_hold' AND h.resource_id=?),EXISTS(SELECT 1 FROM object_pins p WHERE p.owner_kind='job' AND p.owner_id=?)`
)

// ProbeRetentionDueWork inspects at most a bounded physical-row budget across
// rotating finite categories and strict keyset cursors inside a short
// Store.Write transaction. Every SQL query uses an index-backed keyset seek
// (no OR empty-sentinels, no DISTINCT full scans, no TEMP B-TREE) and pages
// physical index ranges before filtering non-matching stage/state/JSON rows.
func (t *writeTx) ProbeRetentionDueWork(wallNow time.Time, policy domain.RetentionPolicy, cursor domain.RetentionDueProbeCursor, pageLimit int) (domain.RetentionDueProbeResult, error) {
	wallNow = wallNow.UTC().Round(0)
	budget := pageLimit
	if budget <= 0 {
		budget = defaultDueProbeBudget
	}
	if budget > maxDueProbeBudget {
		budget = maxDueProbeBudget
	}
	next := cursor
	if next.CategoryIndex < 0 || next.CategoryIndex >= 4 {
		next.CategoryIndex = 0
	}
	res := domain.RetentionDueProbeResult{NextCursor: next}

	startCat := next.CategoryIndex
	for offset := 0; offset < 4 && res.ScannedRows < budget; offset++ {
		catIdx := (startCat + offset) % 4
		rem := budget - res.ScannedRows
		step := rem
		if step > defaultCategoryProbeMax {
			step = defaultCategoryProbeMax
		}
		// Advance starting category for the next poll regardless of hit/miss so no
		// populated category can starve the other three categories.
		res.NextCursor.CategoryIndex = (catIdx + 1) % 4
		if next.SkipCategories[catIdx] {
			continue
		}

		switch catIdx {
		case 0: // trash
			dur, finite := parseRetentionDuration(policy.Trash)
			if !finite {
				continue
			}
			found, key, scanned, afterID, err := t.probeTrashDue(wallNow, dur, res.NextCursor.TrashAfterID, step)
			if err != nil {
				return res, err
			}
			res.ScannedRows += scanned
			res.NextCursor.TrashAfterID = afterID
			if found {
				res.HasDue = true
				res.DueCategory = "trash"
				res.DueKey = key
				return res, nil
			}

		case 1: // backups
			dur, finite := parseRetentionDuration(policy.Backups)
			if !finite {
				continue
			}
			found, key, scanned, nextAfter, nextOwned, nextAged, err := t.probeBackupsDue(
				wallNow, dur,
				res.NextCursor.BackupAfterID,
				res.NextCursor.BackupOwnedCount,
				res.NextCursor.BackupFirstAgedID,
				step,
			)
			if err != nil {
				return res, err
			}
			res.ScannedRows += scanned
			res.NextCursor.BackupAfterID = nextAfter
			res.NextCursor.BackupOwnedCount = nextOwned
			res.NextCursor.BackupFirstAgedID = nextAged
			if found {
				res.HasDue = true
				res.DueCategory = "backups"
				res.DueKey = key
				return res, nil
			}

		case 2: // completed_job_detail
			dur, finite := parseRetentionDuration(policy.CompletedJobDetail)
			if !finite {
				continue
			}
			found, key, scanned, afterID, err := t.probeDetailDue(wallNow, dur, res.NextCursor.DetailAfterID, step)
			if err != nil {
				return res, err
			}
			res.ScannedRows += scanned
			res.NextCursor.DetailAfterID = afterID
			if found {
				res.HasDue = true
				res.DueCategory = "completed_job_detail"
				res.DueKey = key
				return res, nil
			}

		case 3: // diagnostic_data (events prefix + retention_audit)
			dur, finite := parseRetentionDuration(policy.DiagnosticData)
			if !finite {
				continue
			}
			// The age index can answer whether there is an eligible audit row
			// without walking the protected event/audit cursors.
			var cockpitDue bool
			if err := t.tx.QueryRowContext(t.ctx, `SELECT EXISTS(SELECT 1 FROM cockpit_request_audit WHERE recorded_at_ms<=?)`, wallNow.Add(-dur).UnixMilli()).Scan(&cockpitDue); err != nil {
				return res, err
			}
			if cockpitDue {
				res.ScannedRows++
				res.HasDue = true
				res.DueCategory = "diagnostic_data"
				res.DueKey = "cockpit_request_audit"
				return res, nil
			}
			evStep := step / 2
			if evStep < 1 {
				evStep = 1
			}
			found, key, scanned, nextEpoch, err := t.probeDiagnosticEventsDue(wallNow, dur, res.NextCursor.EventAfterEpoch, evStep)
			if err != nil {
				return res, err
			}
			res.ScannedRows += scanned
			res.NextCursor.EventAfterEpoch = nextEpoch
			if found {
				res.HasDue = true
				res.DueCategory = "diagnostic_data"
				res.DueKey = key
				return res, nil
			}
			audStep := step - scanned
			if audStep < 1 && res.ScannedRows < budget {
				audStep = 1
			}
			if audStep > 0 {
				found, key, audScanned, nextAT, nextAID, err := t.probeDiagnosticAuditDue(wallNow, dur, res.NextCursor.AuditAfterTime, res.NextCursor.AuditAfterID, audStep)
				if err != nil {
					return res, err
				}
				res.ScannedRows += audScanned
				res.NextCursor.AuditAfterTime = nextAT
				res.NextCursor.AuditAfterID = nextAID
				if found {
					res.HasDue = true
					res.DueCategory = "diagnostic_data"
					res.DueKey = key
					return res, nil
				}
			}
		}
	}
	return res, nil
}

func (t *writeTx) probeTrashDue(wallNow time.Time, dur time.Duration, afterID string, limit int) (bool, string, int, string, error) {
	var rows *sql.Rows
	var err error
	if afterID == "" {
		rows, err = t.tx.QueryContext(t.ctx, `SELECT document_id,trashed_at FROM documents WHERE lifecycle='trash' ORDER BY document_id ASC LIMIT ?`, limit)
	} else {
		rows, err = t.tx.QueryContext(t.ctx, `SELECT document_id,trashed_at FROM documents WHERE lifecycle='trash' AND document_id>? ORDER BY document_id ASC LIMIT ?`, afterID, limit)
	}
	if err != nil {
		return false, "", 0, afterID, err
	}
	type cand struct {
		id        string
		trashedAt sql.NullString
	}
	var batchRows []cand
	for rows.Next() {
		var c cand
		if err := rows.Scan(&c.id, &c.trashedAt); err != nil {
			rows.Close()
			return false, "", len(batchRows), afterID, err
		}
		batchRows = append(batchRows, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, "", len(batchRows), afterID, err
	}
	rows.Close()
	if len(batchRows) == 0 && afterID != "" {
		// Cursor sat at the exact last row; wrap once without consuming row budget.
		return t.probeTrashDue(wallNow, dur, "", limit)
	}

	nextAfter := afterID
	for i, c := range batchRows {
		nextAfter = c.id
		if !c.trashedAt.Valid || c.trashedAt.String == "" {
			continue
		}
		ts, err := time.Parse(time.RFC3339Nano, c.trashedAt.String)
		if err != nil {
			continue
		}
		ts = ts.UTC().Round(0)
		if ts.After(wallNow) || wallNow.Sub(ts) < dur {
			continue
		}
		// Keep scheduled Store.Write strictly O(1) indexed: only check unique-indexed
		// purge_intents here. The transitive TrashPurgeBlocked check runs outside
		// Store.mu on a cancellable read-only WAL snapshot (TrashCandidateBlockedReadOnly)
		// before admission and again atomically at action time (StartTimedTrashPurge).
		var hasPurge int
		if err := t.tx.QueryRowContext(t.ctx, `SELECT 1 FROM purge_intents WHERE document_id=? LIMIT 1`, c.id).Scan(&hasPurge); err == nil {
			continue
		} else if !errors.Is(err, sql.ErrNoRows) {
			return false, "", i + 1, nextAfter, err
		}
		return true, "trash:" + c.id, i + 1, nextAfter, nil
	}
	if len(batchRows) < limit {
		nextAfter = ""
	}
	return false, "", len(batchRows), nextAfter, nil
}

// TrashCandidateBlockedReadOnly checks all 7 pre-admission blocker classes for
// one aged Trash candidate against a cancellable read-only WAL snapshot strictly
// outside Store.mu so independent writers and the serial dispatcher never wait
// behind recursive source_job_contexts scans.
func (s *Store) TrashCandidateBlockedReadOnly(ctx context.Context, documentID string) (bool, string, error) {
	if err := s.mu.LockContext(ctx); err != nil {
		return false, "", err
	}
	if s.db == nil {
		s.mu.Unlock()
		return false, "", errors.New("store closed")
	}
	dataDir := s.profile.DataDir
	s.mu.Unlock()

	path := filepath.Join(dataDir, "storage", "library.sqlite")
	uri := url.URL{Scheme: "file", Path: path}
	q := uri.Query()
	q.Set("mode", "ro")
	for _, pragma := range []string{"busy_timeout(5000)", "query_only(ON)"} {
		q.Add("_pragma", pragma)
	}
	uri.RawQuery = q.Encode()

	roDB, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return false, "", err
	}
	defer roDB.Close()
	roDB.SetMaxOpenConns(1)

	tx, err := roDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false, "", err
	}
	defer tx.Rollback()
	return (&writeTx{tx: tx, ctx: ctx}).TrashPurgeBlocked(documentID)
}

// probeBackupsDue pages the physical copy_sets_kind(kind, set_id) index strictly
// before filtering stage='complete' and ownership in Go so large expired/foreign
// histories cannot cause unbounded physical scans inside Store.Write.
func (t *writeTx) probeBackupsDue(wallNow time.Time, dur time.Duration, afterID string, ownedCount int, firstAgedID string, limit int) (bool, string, int, string, int, string, error) {
	lib, err := t.Library()
	if err != nil {
		return false, "", 0, afterID, ownedCount, firstAgedID, err
	}
	auth, err := t.AuthState()
	if err != nil {
		return false, "", 0, afterID, ownedCount, firstAgedID, err
	}
	var rows *sql.Rows
	if afterID == "" {
		rows, err = t.tx.QueryContext(t.ctx, `SELECT set_id,stage,value FROM copy_sets WHERE kind='backup' ORDER BY set_id ASC LIMIT ?`, limit)
	} else {
		rows, err = t.tx.QueryContext(t.ctx, `SELECT set_id,stage,value FROM copy_sets WHERE kind='backup' AND set_id>? ORDER BY set_id ASC LIMIT ?`, afterID, limit)
	}
	if err != nil {
		return false, "", 0, afterID, ownedCount, firstAgedID, err
	}
	type cand struct {
		id    string
		stage string
		raw   []byte
	}
	var batchRows []cand
	for rows.Next() {
		var c cand
		if err := rows.Scan(&c.id, &c.stage, &c.raw); err != nil {
			rows.Close()
			return false, "", len(batchRows), afterID, ownedCount, firstAgedID, err
		}
		batchRows = append(batchRows, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, "", len(batchRows), afterID, ownedCount, firstAgedID, err
	}
	rows.Close()
	if len(batchRows) == 0 && afterID != "" {
		return t.probeBackupsDue(wallNow, dur, "", 0, "", limit)
	}

	nextAfter := afterID
	for i, c := range batchRows {
		nextAfter = c.id
		if c.stage != "complete" {
			continue
		}
		var set domain.CopySet
		if json.Unmarshal(c.raw, &set) != nil {
			continue
		}
		if set.Runtime != lib.RuntimeGeneration || set.LibraryID != lib.ID || set.OwnerID != auth.OwnerID {
			continue
		}
		if ownedCount < 2 {
			ownedCount++
		}
		if firstAgedID == "" && set.CompletedAt != "" {
			if ts, err := time.Parse(time.RFC3339Nano, set.CompletedAt); err == nil {
				ts = ts.UTC().Round(0)
				if !ts.After(wallNow) && wallNow.Sub(ts) >= dur {
					firstAgedID = set.ID
				}
			}
		}
		if ownedCount >= 2 && firstAgedID != "" {
			return true, "backups:" + firstAgedID, i + 1, nextAfter, ownedCount, "", nil
		}
	}
	if len(batchRows) < limit {
		return false, "", len(batchRows), "", 0, "", nil
	}
	return false, "", len(batchRows), nextAfter, ownedCount, firstAgedID, nil
}

// probeDetailDue pages retention_runs by its primary-key index before checking
// terminal job state, transient cursor keys, and holds/pins so large already-
// trimmed histories cannot trigger unbounded scans.
func (t *writeTx) probeDetailDue(wallNow time.Time, dur time.Duration, afterID string, limit int) (bool, string, int, string, error) {
	var rows *sql.Rows
	var err error
	if afterID == "" {
		rows, err = t.tx.QueryContext(t.ctx, `SELECT r.job_id,r.cursor_json,j.kind,j.state,j.finished_at FROM retention_runs r JOIN jobs j ON j.job_id=r.job_id ORDER BY r.job_id ASC LIMIT ?`, limit)
	} else {
		rows, err = t.tx.QueryContext(t.ctx, `SELECT r.job_id,r.cursor_json,j.kind,j.state,j.finished_at FROM retention_runs r JOIN jobs j ON j.job_id=r.job_id WHERE r.job_id>? ORDER BY r.job_id ASC LIMIT ?`, afterID, limit)
	}
	if err != nil {
		return false, "", 0, afterID, err
	}
	type cand struct {
		jid    string
		cursor []byte
		kind   string
		state  string
		fin    sql.NullString
	}
	var batchRows []cand
	for rows.Next() {
		var c cand
		if err := rows.Scan(&c.jid, &c.cursor, &c.kind, &c.state, &c.fin); err != nil {
			rows.Close()
			return false, "", len(batchRows), afterID, err
		}
		batchRows = append(batchRows, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, "", len(batchRows), afterID, err
	}
	rows.Close()
	if len(batchRows) == 0 && afterID != "" {
		return t.probeDetailDue(wallNow, dur, "", limit)
	}

	nextAfter := afterID
	for i, c := range batchRows {
		nextAfter = c.jid
		if c.kind != "lifecycle" || (c.state != "completed" && c.state != "failed" && c.state != "cancelled") {
			continue
		}
		if !c.fin.Valid || c.fin.String == "" {
			continue
		}
		ts, err := time.Parse(time.RFC3339Nano, c.fin.String)
		if err != nil {
			continue
		}
		ts = ts.UTC().Round(0)
		if ts.After(wallNow) || wallNow.Sub(ts) < dur {
			continue
		}
		var obj map[string]json.RawMessage
		if json.Unmarshal(c.cursor, &obj) != nil {
			continue
		}
		if _, hasSC := obj["stage_cursor"]; !hasSC {
			if _, hasBT := obj["batch_trace"]; !hasBT {
				continue
			}
		}
		var held, pinned int
		if err := t.tx.QueryRowContext(t.ctx, probeDetailHoldAndPinSQL, c.jid, c.jid).Scan(&held, &pinned); err != nil {
			return false, "", i + 1, nextAfter, err
		}
		if held != 0 || pinned != 0 {
			continue
		}
		return true, "detail:" + c.jid, i + 1, nextAfter, nil
	}
	if len(batchRows) < limit {
		nextAfter = ""
	}
	return false, "", len(batchRows), nextAfter, nil
}

// probeDiagnosticEventsDue advances across distinct epochs using bounded index
// seeks on events_by_epoch_seq(stream_epoch, sequence) with zero DISTINCT full
// scan and zero temp B-tree.
func (t *writeTx) probeDiagnosticEventsDue(wallNow time.Time, dur time.Duration, afterEpoch string, limit int) (bool, string, int, string, error) {
	lib, err := t.Library()
	if err != nil {
		return false, "", 0, afterEpoch, err
	}
	var currentMaxSeq int64
	if err := t.tx.QueryRowContext(t.ctx, `SELECT coalesce(max(sequence),0) FROM events WHERE stream_epoch=?`, lib.StreamEpoch).Scan(&currentMaxSeq); err != nil {
		return false, "", 0, afterEpoch, err
	}

	nextEpoch := afterEpoch
	scanned := 0
	wrapped := false
	for scanned < limit {
		var ep string
		var qErr error
		if nextEpoch == "" {
			qErr = t.tx.QueryRowContext(t.ctx, `SELECT stream_epoch FROM events ORDER BY stream_epoch ASC, sequence ASC LIMIT 1`).Scan(&ep)
		} else {
			qErr = t.tx.QueryRowContext(t.ctx, `SELECT stream_epoch FROM events WHERE stream_epoch>? ORDER BY stream_epoch ASC, sequence ASC LIMIT 1`, nextEpoch).Scan(&ep)
		}
		if errors.Is(qErr, sql.ErrNoRows) {
			if scanned == 0 && afterEpoch != "" && !wrapped {
				wrapped = true
				nextEpoch = ""
				continue
			}
			return false, "", scanned, "", nil
		}
		if qErr != nil {
			return false, "", scanned, nextEpoch, qErr
		}
		scanned++
		nextEpoch = ep

		var seq int64
		var created sql.NullString
		err := t.tx.QueryRowContext(t.ctx, `SELECT sequence,created_at FROM events WHERE stream_epoch=? ORDER BY sequence ASC LIMIT 1`, ep).Scan(&seq, &created)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return false, "", scanned, nextEpoch, err
		}
		if ep == lib.StreamEpoch && seq >= currentMaxSeq {
			continue
		}
		if !created.Valid || created.String == "" {
			continue
		}
		ts, err := time.Parse(time.RFC3339Nano, created.String)
		if err != nil {
			continue
		}
		ts = ts.UTC().Round(0)
		if ts.After(wallNow) || wallNow.Sub(ts) < dur {
			continue
		}
		return true, fmt.Sprintf("events:%s:%d", ep, seq), scanned, nextEpoch, nil
	}
	return false, "", scanned, nextEpoch, nil
}

// probeDiagnosticAuditDue seeks strictly into retention_audit_by_time via
// composite row-value keyset comparison and checks latest-per-category via a
// single covering index seek on retention_audit_by_category_time.
func (t *writeTx) probeDiagnosticAuditDue(wallNow time.Time, dur time.Duration, afterCreated, afterID string, limit int) (bool, string, int, string, string, error) {
	state, err := t.RetentionState()
	if err != nil {
		return false, "", 0, afterCreated, afterID, err
	}
	var rows *sql.Rows
	if afterCreated == "" && afterID == "" {
		rows, err = t.tx.QueryContext(t.ctx, `SELECT audit_id,job_id,category,created_at FROM retention_audit ORDER BY created_at ASC, audit_id ASC LIMIT ?`, limit)
	} else {
		rows, err = t.tx.QueryContext(t.ctx, `SELECT audit_id,job_id,category,created_at FROM retention_audit WHERE (created_at,audit_id)>(?,?) ORDER BY created_at ASC, audit_id ASC LIMIT ?`, afterCreated, afterID, limit)
	}
	if err != nil {
		return false, "", 0, afterCreated, afterID, err
	}
	type cand struct {
		aid     string
		jid     sql.NullString
		cat     string
		created string
	}
	var batchRows []cand
	for rows.Next() {
		var c cand
		if err := rows.Scan(&c.aid, &c.jid, &c.cat, &c.created); err != nil {
			rows.Close()
			return false, "", len(batchRows), afterCreated, afterID, err
		}
		batchRows = append(batchRows, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, "", len(batchRows), afterCreated, afterID, err
	}
	rows.Close()
	if len(batchRows) == 0 && (afterCreated != "" || afterID != "") {
		return t.probeDiagnosticAuditDue(wallNow, dur, "", "", limit)
	}

	latestCache := map[string]string{}
	nextCreated, nextID := afterCreated, afterID
	for i, c := range batchRows {
		nextCreated, nextID = c.created, c.aid
		if state.LastRunJobID != "" && c.jid.Valid && c.jid.String == state.LastRunJobID {
			continue
		}
		if state.ClockAnomalyPaused && c.cat == "clock" {
			continue
		}
		if c.created == "" {
			continue
		}
		ts, err := time.Parse(time.RFC3339Nano, c.created)
		if err != nil {
			continue
		}
		ts = ts.UTC().Round(0)
		if ts.After(wallNow) || wallNow.Sub(ts) < dur {
			continue
		}
		latestID, ok := latestCache[c.cat]
		if !ok {
			if err := t.tx.QueryRowContext(t.ctx, `SELECT audit_id FROM retention_audit WHERE category=? ORDER BY created_at DESC, audit_id DESC LIMIT 1`, c.cat).Scan(&latestID); err != nil {
				return false, "", i + 1, nextCreated, nextID, err
			}
			latestCache[c.cat] = latestID
		}
		if latestID == c.aid {
			continue
		}
		return true, "audit:" + c.aid, i + 1, nextCreated, nextID, nil
	}
	if len(batchRows) < limit {
		return false, "", len(batchRows), "", "", nil
	}
	return false, "", len(batchRows), nextCreated, nextID, nil
}
