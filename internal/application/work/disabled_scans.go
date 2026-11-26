package work

import (
	"context"

	app "haeryong.local/haeryong/internal/application/storage"
)

// DisabledScans settles non-terminal scan jobs when AI is disabled without
// running scan execution, schedule polling, or deadline loops. It intentionally
// implements only Processor (not PollSchedules/StopSchedules/PollScanDeadlines)
// so Dispatcher's scheduler and deadline loops remain inactive under AI OFF.
type DisabledScans struct {
	Store app.Store
}

func (d DisabledScans) Process(ctx context.Context, id string) error {
	if d.Store == nil {
		return nil
	}
	return d.Store.Write(ctx, func(tx app.WriteTx) error {
		j, err := tx.JobRow(id)
		if err != nil {
			return err
		}
		if j.Kind != "scan" || j.State == "paused" || j.State == "completed" || j.State == "failed" || j.State == "cancelled" {
			return nil
		}
		if j.CancelRequested {
			if j.State == "queued" || j.State == "running" {
				if j, err = tx.CancelJob(id); err != nil {
					return err
				}
				if j.State == "cancelled" || j.State == "completed" || j.State == "failed" {
					return nil
				}
			}
			if err = tx.ConfirmStop(id, j.AttemptGeneration); err != nil {
				return err
			}
			cur, err := tx.JobRow(id)
			if err != nil {
				return err
			}
			// A deadline- or stop-fenced mid-stage scan requires the scan worker to
			// finish staged cleanup; pause it under AI OFF so WorkJobs does not spin.
			if cur.State == "cancelling" {
				return tx.PauseProviderJob(id, "ai_disabled")
			}
			return nil
		}
		return tx.PauseProviderJob(id, "ai_disabled")
	})
}
