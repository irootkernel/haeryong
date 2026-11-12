package scan

import (
	"context"
	"errors"
	"time"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// policyDraftCandidate uses the existing captured scan policy and current
// narrowing. It never interprets a read-project union as mutation authority.
func policyDraftCandidate(tx app.WriteTx, run domain.ScanRun) (domain.Finding, bool, error) {
	cfg, err := tx.Configuration()
	if err != nil {
		return domain.Finding{}, false, err
	}
	current, err := ResolveEffectivePolicy(cfg, run.RequestedScope.ProjectIDs, run.EffectivePolicy.Depth)
	if err != nil {
		return domain.Finding{}, false, err
	}
	if StricterContentGeneration(run.EffectivePolicy.ContentGeneration, current.ContentGeneration) != "draft" {
		return domain.Finding{}, false, nil
	}
	afterTime, afterID := "", ""
	for {
		rows, err := tx.JobFindings(domain.FindingFilter{JobID: run.JobID, Status: "proposed", Limit: 256}, afterTime, afterID)
		if err != nil {
			return domain.Finding{}, false, err
		}
		for _, f := range rows {
			afterTime, afterID = f.CreatedAt, f.ID
			if f.Kind == "new_version_proposal" || f.Kind == "new_document_proposal" {
				return f, true, nil
			}
		}
		if len(rows) < 256 {
			return domain.Finding{}, false, nil
		}
	}
}

func policyDraftChildren(tx app.WriteTx, scanID string) (active, paused bool, err error) {
	after := ""
	for {
		links, e := tx.GenerationLinks(scanID, after, 256)
		if e != nil {
			return false, false, e
		}
		for _, link := range links {
			after = link.DraftID
			if link.AdmissionKind != "scan_policy" {
				continue
			}
			child, e := tx.Job(link.JobID)
			if e != nil {
				return false, false, e
			}
			switch child.State {
			case "queued", "running", "interrupted":
				active = true
			case "paused":
				active, paused = true, true
			}
		}
		if len(links) < 256 {
			return active, paused, nil
		}
	}
}

// Called outside the writer. Admission is a short atomic transaction in the
// shared generation service; execution belongs to the existing dispatcher.
func (w *Worker) processPolicyDrafts(ctx context.Context, j domain.Job) (bool, error) {
	var candidate domain.Finding
	var found, active, paused, saturated bool
	err := w.Store.Write(ctx, func(tx app.WriteTx) error {
		current, err := tx.Job(j.ID)
		if err != nil {
			return err
		}
		if current.State != "running" || current.CancelRequested || current.AttemptGeneration != j.AttemptGeneration {
			return domain.ErrStaleWorker
		}
		run, err := tx.ScanRun(j.ID)
		if err != nil {
			return err
		}
		active, paused, err = policyDraftChildren(tx, j.ID)
		if err != nil {
			return err
		}
		if paused {
			return tx.PauseProviderJob(j.ID, "child_requires_owner_resume")
		}
		candidate, found, err = policyDraftCandidate(tx, run)
		if err != nil {
			return err
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		policy, err := ResolveEffectivePolicy(cfg, run.RequestedScope.ProjectIDs, run.EffectivePolicy.Depth)
		if err != nil {
			return err
		}
		limit := StricterPositiveInt(run.EffectivePolicy.MaxConcurrentAIJobs, policy.MaxConcurrentAIJobs)
		jobs, err := app.ScanProviderChildren(tx, run.JobID)
		if err != nil {
			return err
		}
		count := 0
		for _, child := range jobs {
			if child.ParentID == run.JobID && (child.Kind == "generation" || child.Kind == "maintenance") && (child.State == "queued" || child.State == "running" || child.State == "interrupted" || child.State == "paused") {
				count++
			}
		}
		saturated = limit > 0 && count >= limit
		return nil
	})
	if err != nil || paused {
		return paused, err
	}
	if active && saturated {
		// Preserve admitted automatic generation capacity before inspection can
		// queue competing maintenance, even when no proposed finding remains.
		return true, nil
	}
	if !found {
		return false, nil
	}
	if saturated {
		// Maintenance-only saturation must still reach ordinary child settlement.
		return false, nil
	}
	reason := "generation_unavailable"
	if w.AutoDraft != nil {
		err = w.AutoDraft(ctx, j.ID, candidate.ID)
		if err == nil {
			return true, nil
		}
		if active && (errors.Is(err, domain.ErrDenied) || errors.Is(err, domain.ErrConflict)) {
			// A running child may release a captured concurrency/attempt reservation.
			// Do not turn transient capacity into a permanent blocked finding.
			return false, nil
		}
		reason = "generation_admission_refused"
	}
	return true, w.Store.Write(ctx, func(tx app.WriteTx) error {
		f, e := tx.Finding(candidate.ID)
		if e != nil {
			return e
		}
		if f.Status != "proposed" || f.Revision != candidate.Revision {
			return nil
		}
		f.Status, f.Reason, f.UpdatedAt = "blocked", reason, w.now().Format(time.RFC3339Nano)
		previous := f.Revision
		f.Revision++
		return tx.ReviseFinding(f, previous)
	})
}

func (w *Worker) policyDraftPending(tx app.WriteTx, j domain.Job, run domain.ScanRun) (bool, error) {
	active, _, err := policyDraftChildren(tx, j.ID)
	if err != nil || active {
		return active, err
	}
	_, found, err := policyDraftCandidate(tx, run)
	return found, err
}
