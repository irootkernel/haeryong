package sqlite

import (
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"time"
)

// All progress refreshes and every actual scan terminal transition share this
// short writer transaction. Historical terminal rows are never backfilled.
func (t *writeTx) captureMaintenanceSnapshot(run domain.ScanRun, terminal bool) error {
	job, err := t.JobRow(run.JobID)
	if err != nil {
		return err
	}
	at := time.Now().UTC().Format(time.RFC3339Nano)
	return app.CaptureMaintenanceSnapshot(t, &run, job.Revision, at, terminal)
}
func (t *writeTx) captureTerminalMaintenanceSnapshot(job domain.Job) error {
	if job.Kind != "scan" || !terminal(job.State) {
		return nil
	}
	run, err := t.ScanRun(job.ID)
	if err != nil {
		if err == domain.ErrNotFound {
			return nil
		}
		return err
	}
	if run.Report.SnapshotBasis == nil || run.Report.SnapshotBasis.Kind != "progress" {
		return nil
	}
	return t.captureMaintenanceSnapshot(run, true)
}
