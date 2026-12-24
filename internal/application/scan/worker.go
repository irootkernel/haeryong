package scan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/search"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type Worker struct {
	Store                    app.Store
	Bytes                    search.ObjectReader
	Sources                  *source.Service
	Scheduler                *Service
	Identity                 func(string, json.RawMessage, domain.ProviderInvocation, []domain.CapturedRead) (string, error)
	Providers                *domain.ProviderRegistry
	IdentityByProvider       func(string) (func(string, json.RawMessage, domain.ProviderInvocation, []domain.CapturedRead) (string, error), bool)
	Now                      func() time.Time
	StepHook                 func(jobID, stage string)
	AutoDraft                func(context.Context, string, string) error
	ManagerRunner            func(context.Context, string) error
	MaxConcurrentManagerJobs int
	schedOnce                sync.Once
	autoSched                *Service
	deadlineCursorMu         sync.Mutex
	deadlineCursor           string
	handoffCursor            string
	managerMu                sync.Mutex
	managerActive            map[string]context.CancelFunc
	managerWG                sync.WaitGroup
}

// WaitManagerJobs cancels nothing and waits for any in-flight asynchronous
// manager session goroutines to exit cleanly during daemon shutdown (N2).
func (w *Worker) WaitManagerJobs() {
	w.managerWG.Wait()
}

// CancelManagerJob cancels an active asynchronous manager session by job ID (N2).
func (w *Worker) CancelManagerJob(jobID string) bool {
	w.managerMu.Lock()
	cancel := w.managerActive[jobID]
	w.managerMu.Unlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

func (w *Worker) launchManagerAsync(parentCtx context.Context, jobID string) {
	if w.ManagerRunner == nil {
		return
	}
	capN := w.MaxConcurrentManagerJobs
	if capN <= 0 {
		capN = 1
	}
	w.managerMu.Lock()
	if w.managerActive == nil {
		w.managerActive = map[string]context.CancelFunc{}
	}
	if _, exists := w.managerActive[jobID]; exists || len(w.managerActive) >= capN {
		w.managerMu.Unlock()
		return
	}
	jobCtx, cancel := context.WithCancel(parentCtx)
	w.managerActive[jobID] = cancel
	w.managerWG.Add(1)
	w.managerMu.Unlock()

	go func() {
		defer func() {
			cancel()
			w.managerMu.Lock()
			delete(w.managerActive, jobID)
			w.managerMu.Unlock()
			w.managerWG.Done()
		}()
		_ = w.ManagerRunner(jobCtx, jobID)
	}()
}

func (w *Worker) schedulerService() *Service {
	if w.Scheduler != nil {
		return w.Scheduler
	}
	w.schedOnce.Do(func() {
		w.autoSched = New(w.Store, nil, w.Bytes, nil)
		w.autoSched.Now = w.now
	})
	return w.autoSched
}

func (w *Worker) PollSchedules(ctx context.Context) error {
	return w.schedulerService().PollSchedules(ctx)
}

func (w *Worker) StopSchedules() error {
	return w.schedulerService().StopSchedules()
}

func (w *Worker) PollScanDeadlines(ctx context.Context) error {
	if ctx.Err() != nil {
		return nil
	}
	w.deadlineCursorMu.Lock()
	startCursor := w.deadlineCursor
	startHandoff := w.handoffCursor
	w.deadlineCursorMu.Unlock()

	const batchLimit = 64
	var batch []domain.Job
	nextCursor := ""
	nextHandoff := ""
	err := w.Store.Write(ctx, func(tx app.WriteTx) error {
		var hErr error
		nextHandoff, _, hErr = tx.StepScanDeadlinePinHandoff(startHandoff, batchLimit)
		if hErr != nil {
			return hErr
		}
		first, e := tx.ScanDeadlineCandidates(startCursor, batchLimit)
		if e != nil {
			return e
		}
		batch = first
		if len(batch) == batchLimit {
			nextCursor = batch[len(batch)-1].ID
			return nil
		}
		if startCursor != "" && len(batch) < batchLimit {
			wrapped, wErr := tx.ScanDeadlineCandidates("", batchLimit-len(batch))
			if wErr != nil {
				return wErr
			}
			for _, c := range wrapped {
				if c.ID >= startCursor {
					break
				}
				batch = append(batch, c)
			}
		}
		nextCursor = ""
		return nil
	})
	if err != nil {
		return err
	}
	w.deadlineCursorMu.Lock()
	w.deadlineCursor = nextCursor
	w.handoffCursor = nextHandoff
	w.deadlineCursorMu.Unlock()
	if len(batch) == 0 {
		return nil
	}

	for _, cand := range batch {
		if ctx.Err() != nil {
			return nil
		}
		needsCleanupSlice := false
		cancelManager := false
		var authorityRevoked bool
		claimedGen := cand.AttemptGeneration
		err := w.Store.Write(ctx, func(tx app.WriteTx) error {
			if cand.ID == "" {
				return nil
			}
			hold, e := tx.RecoveryHold()
			if e != nil {
				return e
			}
			if hold != nil && hold.State != "reviewed" {
				return nil
			}
			if _, hErr := tx.ResourceRow("restore_job_hold", cand.ID); hErr == nil {
				return nil
			} else if !errors.Is(hErr, domain.ErrNotFound) {
				return hErr
			}
			curJob, e := tx.JobRow(cand.ID)
			if e != nil {
				if errors.Is(e, domain.ErrNotFound) {
					return nil
				}
				return e
			}
			if curJob.Kind != "scan" || curJob.AttemptGeneration != cand.AttemptGeneration {
				return nil
			}
			run, e := tx.ScanRun(curJob.ID)
			if e != nil {
				return e
			}
			// Leave interrupted manager job recovery to Worker.Process so restart
			// recovery never misclassifies it as budget_exhausted (B2).
			if run.RequestedScope.RunKind == "manager" && curJob.State == "interrupted" {
				return nil
			}
			fencedInProgress := app.IsScanDeadlineFenced(run) && run.Stage != "complete"
			var stopFenced bool
			if app.IsScheduledScanOrigin(run) {
				var stopErr error
				stopFenced, stopErr = app.IsScanStopFenced(tx, curJob.ID)
				if stopErr != nil {
					return stopErr
				}
			}
			stopInProgress := stopFenced && run.Stage != "complete"
			asyncCleanupInProgress := fencedInProgress || stopInProgress
			if !asyncCleanupInProgress {
				if curJob.CancelRequested || (curJob.State != "running" && curJob.State != "interrupted") || run.StartedAt == nil || *run.StartedAt == "" {
					return nil
				}
			} else {
				if curJob.State != "running" && curJob.State != "interrupted" && !(curJob.State == "cancelling" && curJob.CancelRequested) {
					return nil
				}
			}
			now := w.now()
			elapsedMs, exhausted := w.currentElapsedAndBudget(tx, run, now)
			preElapsedAuthorityLost := false
			if !exhausted && !asyncCleanupInProgress {
				if app.IsScheduledScanOrigin(run) {
					if aErr := w.checkGlobalRunAuthority(tx, curJob, run, now); aErr != nil {
						if errors.Is(aErr, domain.ErrSearchRestricted) || errors.Is(aErr, domain.ErrDenied) {
							preElapsedAuthorityLost = true
						} else {
							return aErr
						}
					}
				}
				if !preElapsedAuthorityLost {
					return nil
				}
			}
			if run.RequestedScope.RunKind == "manager" && (exhausted || preElapsedAuthorityLost) {
				cancelManager = true
				return nil
			}
			if curJob.State == "interrupted" {
				if e = tx.ReconcileJob(curJob.ID); e != nil {
					return e
				}
				reconciled, e := tx.JobRow(curJob.ID)
				if e != nil {
					return e
				}
				if asyncCleanupInProgress && reconciled.CancelRequested && reconciled.State == "cancelling" {
					if reconciled.AttemptGeneration != cand.AttemptGeneration {
						return nil
					}
					curJob = reconciled
					claimedGen = curJob.AttemptGeneration
				} else {
					if reconciled.CancelRequested || reconciled.State != "queued" || reconciled.AttemptGeneration != cand.AttemptGeneration {
						return nil
					}
					curJob, e = tx.ClaimJob(curJob.ID)
					if e != nil {
						return e
					}
					claimedGen = curJob.AttemptGeneration
				}
				run, e = tx.ScanRun(curJob.ID)
				if e != nil {
					return e
				}
				elapsedMs, exhausted = w.currentElapsedAndBudget(tx, run, now)
				if !exhausted && !asyncCleanupInProgress && !preElapsedAuthorityLost {
					return nil
				}
			}
			if !asyncCleanupInProgress {
				if err := w.checkGlobalRunAuthority(tx, curJob, run, now); err != nil {
					if errors.Is(err, domain.ErrSearchRestricted) || errors.Is(err, domain.ErrDenied) {
						qualifies, qErr := w.qualifiesForBoundedAuthorityRevoke(tx, run)
						if qErr != nil {
							return qErr
						}
						if qualifies {
							if err := w.fenceRunStopIntent(tx, curJob, &run, "authority_revoked", elapsedMs, now); err != nil {
								return err
							}
							needsCleanupSlice = true
							return nil
						}
						authorityRevoked = true
						return w.revokeRunAuthority(tx, curJob, run, "authority_revoked", now)
					}
					return err
				}
				if err := w.fenceRunBudget(tx, &run, elapsedMs, now); err != nil {
					return err
				}
			} else if fencedInProgress {
				revokedReason, rErr := tx.ScanDeadlineRevokeReason(curJob.ID)
				if rErr != nil {
					return rErr
				}
				if revokedReason == "" && !curJob.CancelRequested {
					if err := w.checkGlobalRunAuthority(tx, curJob, run, now); err != nil {
						if errors.Is(err, domain.ErrSearchRestricted) || errors.Is(err, domain.ErrDenied) {
							if sErr := tx.SetScanDeadlineRevokeReason(curJob.ID, "authority_revoked"); sErr != nil {
								return sErr
							}
							if run.EnumAfterPath == "deadline:settle:maint" || run.EnumAfterPath == "deadline:settle:gen" || run.EnumAfterPath == "deadline:orphans:release" {
								if _, _, vErr := tx.StepScanDeadlinePinVerify(curJob.ID, run.EnumAfterPath, run.EnumAfterRegion, 1); vErr != nil {
									return vErr
								}
							}
							authorityRevoked = true
							return nil
						}
						return err
					}
				}
			}
			needsCleanupSlice = true
			return nil
		})
		if err != nil {
			return err
		}
		if cancelManager {
			_ = w.CancelManagerJob(cand.ID)
			continue
		}
		if authorityRevoked || !needsCleanupSlice {
			continue
		}
		if _, err := w.stepExhaustRunBudgetSlice(ctx, cand.ID, claimedGen); err != nil {
			if errors.Is(err, domain.ErrStaleWorker) {
				continue
			}
			return err
		}
	}
	return nil
}

func NewWorker(store app.Store, bytes search.ObjectReader) *Worker {
	return &Worker{
		Store: store,
		Bytes: bytes,
		Now:   time.Now,
	}
}

func (w *Worker) now() time.Time {
	if w.Now != nil {
		return w.Now().UTC()
	}
	return time.Now().UTC()
}

func (w *Worker) Process(ctx context.Context, jobID string) error {
	var j domain.Job
	var run domain.ScanRun
	var budgetExhausted bool
	var authorityRevoked bool
	var runManager bool

	err := w.Store.Write(ctx, func(tx app.WriteTx) error {
		var err error
		j, err = tx.JobRow(jobID)
		if err != nil {
			return err
		}
		if j.Kind != "scan" {
			return domain.ErrTransition
		}
		preRun, preErr := tx.ScanRun(jobID)
		var stopFenced bool
		if preErr == nil && app.IsScheduledScanOrigin(preRun) {
			var stopErr error
			stopFenced, stopErr = app.IsScanStopFenced(tx, jobID)
			if stopErr != nil {
				return stopErr
			}
		}
		fencedInProgress := preErr == nil && app.IsScanDeadlineFenced(preRun) && preRun.Stage != "complete"
		stopInProgress := preErr == nil && stopFenced && preRun.Stage != "complete"
		asyncCleanupInProgress := fencedInProgress || stopInProgress
		// Manager session jobs are executed asynchronously by ManagerRunner (N2),
		// never blocking the single dispatcher loop. Forward cancellation if active;
		// only ConfirmStop once no async goroutine is running. Recover interrupted
		// manager jobs cleanly instead of stranding them (B1, B2).
		if preErr == nil && preRun.RequestedScope.RunKind == "manager" {
			// Always forward cancellation to an active async manager goroutine FIRST:
			// CancelJob may have already paused a running scan job with outcome_unknown
			// while its session goroutine is still executing (B1).
			if j.CancelRequested && w.CancelManagerJob(jobID) {
				return nil
			}
			if j.State == "paused" || j.State == "completed" || j.State == "failed" || j.State == "cancelled" {
				return nil
			}
			if j.CancelRequested {
				// Settle any pre-dispatch prepared attempts before ConfirmStop so
				// they do not remain stranded blocking identical retries (R2 #5).
				atts, aErr := tx.ProviderAttempts(jobID)
				if aErr != nil {
					return aErr
				}
				for _, a := range atts {
					if a.State == "prepared" {
						if oErr := tx.ObserveProviderAttempt(a.ID, "cancelled", "", "", "cancel_before_dispatch"); oErr != nil {
							return oErr
						}
					}
				}
				return tx.ConfirmStop(jobID, j.AttemptGeneration)
			}
			if j.State == "interrupted" {
				fullJob, fErr := tx.Job(jobID)
				if fErr != nil {
					return fErr
				}
				if fullJob.ProviderAttempts != nil && fullJob.ProviderAttempts.Unknown > 0 {
					return tx.PauseProviderJob(jobID, "outcome_unknown")
				}
				atts, aErr := tx.ProviderAttempts(jobID)
				if aErr != nil {
					return aErr
				}
				// Do not requeue when an attempt already saved output or ended with
				// result_unavailable; requeueing would self-block on
				// guardProviderDuplicate or re-run a paid session (R2 #2).
				for _, a := range atts {
					if a.State == "result_saved" || (a.State == "failed" && a.Reason == "result_unavailable") {
						return tx.PauseProviderJob(jobID, "outcome_unknown")
					}
				}
				for _, a := range atts {
					if a.State == "prepared" {
						if oErr := tx.ObserveProviderAttempt(a.ID, "failed", "", "", "provider_unavailable"); oErr != nil {
							return oErr
						}
					}
				}
				if err = tx.ReconcileJob(jobID); err != nil {
					return err
				}
				j, err = tx.JobRow(jobID)
				if err != nil {
					return err
				}
			}
			if j.State == "queued" {
				runManager = true
			}
			return nil
		}
		if !asyncCleanupInProgress && j.CancelRequested {
			return tx.ConfirmStop(jobID, j.AttemptGeneration)
		}
		if j.State == "paused" || j.State == "completed" || j.State == "failed" || j.State == "cancelled" {
			return nil
		}
		if j.State == "interrupted" {
			if err = tx.ReconcileJob(jobID); err != nil {
				return err
			}
			j, err = tx.JobRow(jobID)
			if err != nil {
				return err
			}
			if !asyncCleanupInProgress {
				if j.CancelRequested || j.State != "queued" {
					return nil
				}
			} else if j.State != "queued" && !(j.State == "cancelling" && j.CancelRequested) {
				return nil
			}
		}
		var hadStartedAt bool
		if j.State == "queued" {
			if preErr == nil && ((preRun.StartedAt != nil && *preRun.StartedAt != "") || asyncCleanupInProgress) {
				hadStartedAt = true
			}
			j, err = tx.ClaimJob(jobID)
			if err != nil {
				return err
			}
		} else {
			hadStartedAt = true
		}
		if !asyncCleanupInProgress && j.State != "running" {
			return nil
		}
		if asyncCleanupInProgress && j.State != "running" && !(j.State == "cancelling" && j.CancelRequested) {
			return nil
		}
		run, err = tx.ScanRun(jobID)
		if err != nil {
			return err
		}

		now := w.now()
		fencedInProgress = app.IsScanDeadlineFenced(run) && run.Stage != "complete"
		stopInProgress = stopFenced && run.Stage != "complete"
		asyncCleanupInProgress = fencedInProgress || stopInProgress
		if !asyncCleanupInProgress && (!hadStartedAt || run.StartedAt == nil || *run.StartedAt == "") {
			nowStr := now.Format(time.RFC3339Nano)
			run.StartedAt = &nowStr
			run.UpdatedAt = nowStr
			if err := tx.UpdateScanRun(run); err != nil {
				return err
			}
		}
		if !asyncCleanupInProgress {
			if err := w.checkGlobalRunAuthority(tx, j, run, now); err != nil {
				if errors.Is(err, domain.ErrSearchRestricted) || errors.Is(err, domain.ErrDenied) {
					authorityRevoked = true
					return w.revokeRunAuthority(tx, j, run, "authority_revoked", now)
				}
				return err
			}
		} else if fencedInProgress {
			revokedReason, rErr := tx.ScanDeadlineRevokeReason(jobID)
			if rErr != nil {
				return rErr
			}
			if revokedReason == "" && !j.CancelRequested {
				if err := w.checkGlobalRunAuthority(tx, j, run, now); err != nil {
					if errors.Is(err, domain.ErrSearchRestricted) || errors.Is(err, domain.ErrDenied) {
						if sErr := tx.SetScanDeadlineRevokeReason(jobID, "authority_revoked"); sErr != nil {
							return sErr
						}
					} else {
						return err
					}
				}
			}
		}
		if stopInProgress {
			budgetExhausted = true
			_, stepErr := w.stepExhaustRunBudgetBounded(tx, j, run, now)
			return stepErr
		}
		elapsedMs, exhausted := w.currentElapsedAndBudget(tx, run, now)
		if exhausted || fencedInProgress {
			budgetExhausted = true
			return w.exhaustRunBudget(tx, j, run, elapsedMs, now)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if runManager {
		w.launchManagerAsync(ctx, jobID)
		return nil
	}
	if j.CancelRequested || j.State != "running" || budgetExhausted || authorityRevoked {
		return nil
	}

	if w.StepHook != nil {
		w.StepHook(jobID, run.Stage)
	}

	if !run.EnumerationComplete {
		return w.stepInventory(ctx, j)
	}
	if handled, err := w.processPolicyDrafts(ctx, j); err != nil || handled {
		return err
	}
	return w.stepInspectAndRepair(ctx, j)
}

func (w *Worker) effectiveMaxRunSeconds(tx app.WriteTx, run domain.ScanRun) int {
	_, _, maxRunSec, err := app.EffectiveScanNumericBounds(tx, run)
	if err != nil {
		return run.EffectivePolicy.MaxRunSeconds
	}
	return maxRunSec
}

func (w *Worker) currentElapsedAndBudget(tx app.WriteTx, run domain.ScanRun, now time.Time) (int64, bool) {
	elapsedMs, _, exhausted, err := app.CheckScanRunDeadline(tx, run, now)
	if err != nil {
		elapsedMs = app.FoldScanElapsedMs(run.ElapsedMs, run.StartedAt, now)
		maxRunSec := w.effectiveMaxRunSeconds(tx, run)
		return elapsedMs, app.IsScanRunSecondsExhausted(elapsedMs, maxRunSec)
	}
	return elapsedMs, exhausted
}

func (w *Worker) checkGlobalRunAuthority(tx app.WriteTx, j domain.Job, run domain.ScanRun, now time.Time) error {
	authState, err := tx.AuthState()
	if err != nil {
		return err
	}
	var parentScope struct {
		PrincipalID string `json:"principal_id"`
		AuthEpoch   string `json:"auth_epoch"`
		AuthKind    string `json:"auth_kind"`
	}
	_ = json.Unmarshal(j.Scope, &parentScope)
	if parentScope.AuthEpoch != "" && parentScope.AuthEpoch != authState.AuthEpoch {
		return domain.ErrSearchRestricted
	}
	if run.AuthKind == "owner" {
		if authState.OwnerID == "" || run.PrincipalID != authState.OwnerID {
			return domain.ErrSearchRestricted
		}
	} else {
		wp, err := tx.WorkflowPrincipal(run.PrincipalID)
		if err != nil || !wp.Active {
			return domain.ErrSearchRestricted
		}
		effScope := auth.RestrictScope(run.CapturedScope, wp.Scope)
		if !containsScanAction(effScope.Actions, "scan.request") {
			return domain.ErrSearchRestricted
		}
	}
	return nil
}

func containsScanAction(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func (w *Worker) qualifiesForBoundedAuthorityRevoke(tx app.WriteTx, run domain.ScanRun) (bool, error) {
	if !app.IsScheduledScanOrigin(run) {
		return false, nil
	}
	stopFenced, stopErr := app.IsScanStopFenced(tx, run.JobID)
	if stopErr != nil {
		return false, stopErr
	}
	if stopFenced {
		return true, nil
	}
	if app.IsScanDeadlineFenced(run) || run.Stage == "complete" {
		return false, nil
	}
	return app.HasActiveOrUnresolvedScanProviderWork(tx, run.JobID)
}

func (w *Worker) fenceRunStopIntent(tx app.WriteTx, j domain.Job, run *domain.ScanRun, reason string, elapsedMs int64, now time.Time) error {
	nowStr := now.Format(time.RFC3339Nano)
	cfg, cErr := tx.Configuration()
	if cErr != nil {
		return cErr
	}
	cfgRev := cfg.Revision
	existing, hasExisting, err := app.ScanStopIntent(tx, run.JobID)
	if err != nil {
		return err
	}
	if hasExisting && (existing.Reason == "authority_revoked" || existing.Reason == "cancelled") {
		reason = existing.Reason
	}
	run.ElapsedMs = elapsedMs
	run.StartedAt = nil
	run.Report.Semantic.Complete = false
	if reason == "authority_revoked" {
		run.Report.Semantic.Reason = "authority_revoked"
		run.Report.Semantic.Status = "unable_to_verify"
	} else {
		run.Report.Semantic.Reason = "cancelled"
	}
	if !hasExisting {
		if run.EnumerationComplete {
			run.EnumVersionOrdinal = 0
		}
		if !strings.HasPrefix(run.EnumAfterPath, "deadline:") {
			run.EnumAfterPath = "deadline:children"
			run.EnumAfterRegion = ""
		}
		if err := app.PutScanStopIntent(tx, run.JobID, domain.ScanStopIntent{
			Reason:          reason,
			OwnerGeneration: j.AttemptGeneration,
			Phase:           run.EnumAfterPath,
			Cursor:          run.EnumAfterRegion,
			ConfigRevision:  cfgRev,
			TriggeredAt:     nowStr,
		}); err != nil {
			return err
		}
	}
	run.UpdatedAt = nowStr
	if err := app.RecordScanPolicyAuditWithConfig(tx, cfg, run, reason); err != nil {
		return err
	}
	return tx.UpdateScanRun(*run)
}

func (w *Worker) fenceRunBudget(tx app.WriteTx, run *domain.ScanRun, elapsedMs int64, now time.Time) error {
	nowStr := now.Format(time.RFC3339Nano)
	run.ElapsedMs = elapsedMs
	run.StartedAt = nil
	run.Report.BudgetExhausted = true
	run.Report.Semantic.Complete = false
	run.Report.Semantic.Reason = "run_budget_exhausted"
	if run.EnumerationComplete {
		run.EnumVersionOrdinal = 0
	}
	run.EnumAfterPath = "deadline:children"
	run.EnumAfterRegion = ""
	run.UpdatedAt = nowStr
	return tx.UpdateScanRun(*run)
}

func (w *Worker) stepExhaustRunBudgetSlice(ctx context.Context, jobID string, expectedGen int64) (bool, error) {
	var done bool
	err := w.Store.Write(ctx, func(tx app.WriteTx) error {
		hold, e := tx.RecoveryHold()
		if e != nil {
			return e
		}
		if hold != nil && hold.State != "reviewed" {
			done = true
			return nil
		}
		if _, hErr := tx.ResourceRow("restore_job_hold", jobID); hErr == nil {
			done = true
			return nil
		} else if !errors.Is(hErr, domain.ErrNotFound) {
			return hErr
		}
		curJob, e := tx.JobRow(jobID)
		if e != nil {
			if errors.Is(e, domain.ErrNotFound) {
				done = true
				return nil
			}
			return e
		}
		run, e := tx.ScanRun(jobID)
		if e != nil {
			return e
		}
		var stopFenced bool
		if app.IsScheduledScanOrigin(run) {
			var stopErr error
			stopFenced, stopErr = app.IsScanStopFenced(tx, jobID)
			if stopErr != nil {
				return stopErr
			}
		}
		fencedInProgress := app.IsScanDeadlineFenced(run) && run.Stage != "complete"
		stopInProgress := stopFenced && run.Stage != "complete"
		asyncCleanupInProgress := fencedInProgress || stopInProgress
		now := w.now()
		if !asyncCleanupInProgress {
			if curJob.CancelRequested {
				done = true
				return tx.ConfirmStop(jobID, curJob.AttemptGeneration)
			}
			if curJob.State != "running" || curJob.AttemptGeneration != expectedGen {
				return domain.ErrStaleWorker
			}
			if err := w.checkGlobalRunAuthority(tx, curJob, run, now); err != nil {
				if errors.Is(err, domain.ErrSearchRestricted) || errors.Is(err, domain.ErrDenied) {
					done = true
					return w.revokeRunAuthority(tx, curJob, run, "authority_revoked", now)
				}
				return err
			}
		} else {
			if curJob.AttemptGeneration != expectedGen || (curJob.State != "running" && !(curJob.State == "cancelling" && curJob.CancelRequested)) {
				return domain.ErrStaleWorker
			}
			if fencedInProgress {
				revokedReason, rErr := tx.ScanDeadlineRevokeReason(jobID)
				if rErr != nil {
					return rErr
				}
				if revokedReason == "" && !curJob.CancelRequested {
					if err := w.checkGlobalRunAuthority(tx, curJob, run, now); err != nil {
						if errors.Is(err, domain.ErrSearchRestricted) || errors.Is(err, domain.ErrDenied) {
							if sErr := tx.SetScanDeadlineRevokeReason(jobID, "authority_revoked"); sErr != nil {
								return sErr
							}
						} else {
							return err
						}
					}
				}
			}
		}
		var stepErr error
		done, stepErr = w.stepExhaustRunBudgetBounded(tx, curJob, run, now)
		return stepErr
	})
	return done, err
}

func (w *Worker) stepExhaustRunBudgetBounded(tx app.WriteTx, j domain.Job, run domain.ScanRun, now time.Time) (bool, error) {
	nowStr := now.Format(time.RFC3339Nano)
	budget := 64
	fencedInspectCredit := map[string]bool{}
	revokedReason, rErr := tx.ScanDeadlineRevokeReason(j.ID)
	if rErr != nil {
		return false, rErr
	}
	var stopIntent domain.ScanStopIntent
	var hasStopIntent bool
	if app.IsScheduledScanOrigin(run) {
		var stopErr error
		stopIntent, hasStopIntent, stopErr = app.ScanStopIntent(tx, j.ID)
		if stopErr != nil {
			return false, stopErr
		}
	}
	isTypedStop := !app.IsScanDeadlineFenced(run) && hasStopIntent
	itemState := "skipped"
	itemReason := "run_budget_exhausted"
	findingReason := "run_budget_exhausted"
	freshnessReason := "run_budget_exhausted"
	if isTypedStop {
		if stopIntent.Reason == "authority_revoked" {
			itemState = "blocked"
			itemReason = "authority_revoked"
			findingReason = "authority_revoked"
			freshnessReason = "authority_revoked"
		} else {
			itemState = "cancelled"
			itemReason = "cancelled"
			findingReason = "cancelled"
			freshnessReason = "cancelled"
		}
	} else if revokedReason != "" {
		itemState = "blocked"
		itemReason = revokedReason
		findingReason = revokedReason
	} else if j.CancelRequested {
		itemState = "cancelled"
		itemReason = "cancelled"
	}

	// Phase 1: Truly paginated index-aligned cancellation of scan-linked provider children.
	if run.EnumAfterPath == "deadline:children" {
		if budget <= 0 {
			run.UpdatedAt = nowStr
			return false, tx.UpdateScanRun(run)
		}
		var afterItemID string
		var afterRowID int64
		if run.EnumAfterRegion != "" {
			if idx := strings.LastIndexByte(run.EnumAfterRegion, '\x00'); idx >= 0 {
				afterItemID = run.EnumAfterRegion[:idx]
				afterRowID, _ = strconv.ParseInt(run.EnumAfterRegion[idx+1:], 10, 64)
			} else {
				afterItemID = run.EnumAfterRegion
			}
		}
		reqLimit := budget
		childIDs, nextItemID, nextRowID, err := tx.ScanMaintenanceChildrenAfter(j.ID, afterItemID, afterRowID, reqLimit)
		if err != nil {
			return false, err
		}
		for _, cid := range childIDs {
			if _, err := tx.RequestScanChildCancel(cid); err != nil {
				return false, err
			}
			fencedInspectCredit[cid] = true
			budget--
		}
		if len(childIDs) > 0 {
			run.EnumAfterRegion = nextItemID + "\x00" + strconv.FormatInt(nextRowID, 10)
		}
		if len(childIDs) == reqLimit {
			more, _, _, err := tx.ScanMaintenanceChildrenAfter(j.ID, nextItemID, nextRowID, 1)
			if err != nil {
				return false, err
			}
			if len(more) > 0 {
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
		}
		run.EnumAfterPath = "deadline:children:gen"
		run.EnumAfterRegion = ""
	}
	if run.EnumAfterPath == "deadline:children:gen" {
		if budget <= 0 {
			run.UpdatedAt = nowStr
			return false, tx.UpdateScanRun(run)
		}
		reqLimit := budget
		childIDs, nextDraftID, err := tx.ScanGenerationChildrenAfter(j.ID, run.EnumAfterRegion, reqLimit)
		if err != nil {
			return false, err
		}
		for _, cid := range childIDs {
			if _, err := tx.RequestScanChildCancel(cid); err != nil {
				return false, err
			}
			fencedInspectCredit[cid] = true
			budget--
		}
		if len(childIDs) > 0 {
			run.EnumAfterRegion = nextDraftID
		}
		if len(childIDs) == reqLimit {
			more, _, err := tx.ScanGenerationChildrenAfter(j.ID, nextDraftID, 1)
			if err != nil {
				return false, err
			}
			if len(more) > 0 {
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
		}
		run.EnumAfterPath = "deadline:attempts:maint"
		run.EnumAfterRegion = ""
	}
	if run.EnumAfterPath == "deadline:attempts:maint" {
		var afterItemID, activeChildID, subCursor string
		var afterRowID int64
		if run.EnumAfterRegion != "" {
			parts := strings.SplitN(run.EnumAfterRegion, "\x00", 4)
			if len(parts) >= 2 {
				afterItemID = parts[0]
				afterRowID, _ = strconv.ParseInt(parts[1], 10, 64)
			}
			if len(parts) == 4 {
				activeChildID = parts[2]
				subCursor = parts[3]
			}
		}
		inspectMaintChild := func(cid, curSub string) (bool, error) {
			avail := budget
			if fencedInspectCredit[cid] && curSub == "" {
				avail++
			}
			if avail <= 0 {
				return false, nil
			}
			nextSub, childDone, used, err := tx.StepScanChildInspectCancelEvidence(cid, curSub, avail)
			if err != nil {
				return false, err
			}
			charge := used
			if fencedInspectCredit[cid] && curSub == "" {
				delete(fencedInspectCredit, cid)
				if charge > 0 {
					charge--
				}
			}
			budget -= charge
			if !childDone {
				run.EnumAfterRegion = afterItemID + "\x00" + strconv.FormatInt(afterRowID, 10) + "\x00" + cid + "\x00" + nextSub
				return false, nil
			}
			run.EnumAfterRegion = afterItemID + "\x00" + strconv.FormatInt(afterRowID, 10)
			return true, nil
		}
		if activeChildID != "" {
			ok, err := inspectMaintChild(activeChildID, subCursor)
			if err != nil {
				return false, err
			}
			if !ok {
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
		}
		for visited := 0; visited < 64; visited++ {
			childIDs, nextItemID, nextRowID, err := tx.ScanMaintenanceChildrenAfter(j.ID, afterItemID, afterRowID, 1)
			if err != nil {
				return false, err
			}
			if len(childIDs) == 0 {
				run.EnumAfterPath = "deadline:attempts:gen"
				run.EnumAfterRegion = ""
				break
			}
			cid := childIDs[0]
			avail := budget
			if fencedInspectCredit[cid] {
				avail++
			}
			if avail <= 0 {
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
			afterItemID, afterRowID = nextItemID, nextRowID
			ok, err := inspectMaintChild(cid, "")
			if err != nil {
				return false, err
			}
			if !ok {
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
		}
		if run.EnumAfterPath == "deadline:attempts:maint" {
			more, _, _, err := tx.ScanMaintenanceChildrenAfter(j.ID, afterItemID, afterRowID, 1)
			if err != nil {
				return false, err
			}
			if len(more) > 0 {
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
			run.EnumAfterPath = "deadline:attempts:gen"
			run.EnumAfterRegion = ""
		}
	}
	if run.EnumAfterPath == "deadline:attempts:gen" {
		var afterDraftID, activeChildID, subCursor string
		if run.EnumAfterRegion != "" {
			parts := strings.SplitN(run.EnumAfterRegion, "\x00", 3)
			afterDraftID = parts[0]
			if len(parts) == 3 {
				activeChildID = parts[1]
				subCursor = parts[2]
			}
		}
		inspectGenChild := func(cid, curSub string) (bool, error) {
			avail := budget
			if fencedInspectCredit[cid] && curSub == "" {
				avail++
			}
			if avail <= 0 {
				return false, nil
			}
			nextSub, childDone, used, err := tx.StepScanChildInspectCancelEvidence(cid, curSub, avail)
			if err != nil {
				return false, err
			}
			charge := used
			if fencedInspectCredit[cid] && curSub == "" {
				delete(fencedInspectCredit, cid)
				if charge > 0 {
					charge--
				}
			}
			budget -= charge
			if !childDone {
				run.EnumAfterRegion = afterDraftID + "\x00" + cid + "\x00" + nextSub
				return false, nil
			}
			run.EnumAfterRegion = afterDraftID
			return true, nil
		}
		if activeChildID != "" {
			ok, err := inspectGenChild(activeChildID, subCursor)
			if err != nil {
				return false, err
			}
			if !ok {
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
		}
		for visited := 0; visited < 64; visited++ {
			childIDs, nextDraftID, err := tx.ScanGenerationChildrenAfter(j.ID, afterDraftID, 1)
			if err != nil {
				return false, err
			}
			if len(childIDs) == 0 {
				run.EnumAfterPath = "deadline:orphans"
				run.EnumAfterRegion = ""
				break
			}
			cid := childIDs[0]
			avail := budget
			if fencedInspectCredit[cid] {
				avail++
			}
			if avail <= 0 {
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
			afterDraftID = nextDraftID
			ok, err := inspectGenChild(cid, "")
			if err != nil {
				return false, err
			}
			if !ok {
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
		}
		if run.EnumAfterPath == "deadline:attempts:gen" {
			more, _, err := tx.ScanGenerationChildrenAfter(j.ID, afterDraftID, 1)
			if err != nil {
				return false, err
			}
			if len(more) > 0 {
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
			run.EnumAfterPath = "deadline:orphans"
			run.EnumAfterRegion = ""
		}
	}
	if run.EnumAfterPath == "deadline:orphans" {
		if budget <= 0 {
			run.UpdatedAt = nowStr
			return false, tx.UpdateScanRun(run)
		}
		nextAttemptID, orphansDone, used, err := tx.StepScanCancelOrphans(j.ID, run.EnumAfterRegion, budget)
		if err != nil {
			return false, err
		}
		budget -= used
		run.EnumAfterRegion = nextAttemptID
		if !orphansDone {
			run.UpdatedAt = nowStr
			return false, tx.UpdateScanRun(run)
		}
		run.EnumAfterPath = "deadline:settle:maint"
		run.EnumAfterRegion = ""
	}
	if run.EnumAfterPath == "deadline:settle:maint" || run.EnumAfterPath == "deadline:settle:gen" || run.EnumAfterPath == "deadline:orphans:release" {
		if budget <= 0 {
			run.UpdatedAt = nowStr
			return false, tx.UpdateScanRun(run)
		}
		vDone, vUsed, vErr := tx.StepScanDeadlinePinVerify(j.ID, run.EnumAfterPath, run.EnumAfterRegion, budget)
		if vErr != nil {
			return false, vErr
		}
		budget -= vUsed
		if !vDone || budget <= 0 {
			run.UpdatedAt = nowStr
			return false, tx.UpdateScanRun(run)
		}
	}
	noteBlockedTypedChildSkip := func() error {
		if !isTypedStop || stopIntent.ChildCleanupPending {
			return nil
		}
		stopIntent.ChildCleanupPending = true
		return app.PutScanStopIntent(tx, j.ID, stopIntent)
	}
	if run.EnumAfterPath == "deadline:settle:maint" {
		var afterItemID, activeChildID, subCursor string
		var afterRowID int64
		if run.EnumAfterRegion != "" {
			parts := strings.SplitN(run.EnumAfterRegion, "\x00", 4)
			if len(parts) >= 2 {
				afterItemID = parts[0]
				afterRowID, _ = strconv.ParseInt(parts[1], 10, 64)
			}
			if len(parts) == 4 {
				activeChildID = parts[2]
				subCursor = parts[3]
			}
		}
		settleMaintChild := func(cid, curSub string) (bool, error) {
			blocked, bErr := tx.IsScanDeadlinePinChildBlocked(j.ID, cid)
			if bErr != nil {
				return false, bErr
			}
			if blocked {
				if err := noteBlockedTypedChildSkip(); err != nil {
					return false, err
				}
				run.EnumAfterRegion = afterItemID + "\x00" + strconv.FormatInt(afterRowID, 10)
				budget--
				return true, nil
			}
			if budget <= 0 {
				return false, nil
			}
			nextSub, childDone, used, err := tx.StepScanChildSettleAndReleasePins(cid, curSub, budget)
			if err != nil {
				return false, err
			}
			budget -= used
			if !childDone {
				run.EnumAfterRegion = afterItemID + "\x00" + strconv.FormatInt(afterRowID, 10) + "\x00" + cid + "\x00" + nextSub
				return false, nil
			}
			run.EnumAfterRegion = afterItemID + "\x00" + strconv.FormatInt(afterRowID, 10)
			return true, nil
		}
		if activeChildID != "" {
			ok, err := settleMaintChild(activeChildID, subCursor)
			if err != nil {
				return false, err
			}
			if !ok {
				if err := tx.SyncScanDeadlinePinMarker(j.ID, run.EnumAfterPath, run.EnumAfterRegion); err != nil {
					return false, err
				}
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
		}
		for visited := 0; visited < 64; visited++ {
			childIDs, nextItemID, nextRowID, err := tx.ScanMaintenanceChildrenAfter(j.ID, afterItemID, afterRowID, 1)
			if err != nil {
				return false, err
			}
			if len(childIDs) == 0 {
				run.EnumAfterPath = "deadline:settle:gen"
				run.EnumAfterRegion = ""
				break
			}
			if budget <= 0 {
				if err := tx.SyncScanDeadlinePinMarker(j.ID, run.EnumAfterPath, run.EnumAfterRegion); err != nil {
					return false, err
				}
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
			afterItemID, afterRowID = nextItemID, nextRowID
			ok, err := settleMaintChild(childIDs[0], "")
			if err != nil {
				return false, err
			}
			if !ok {
				if err := tx.SyncScanDeadlinePinMarker(j.ID, run.EnumAfterPath, run.EnumAfterRegion); err != nil {
					return false, err
				}
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
		}
		if run.EnumAfterPath == "deadline:settle:maint" {
			more, _, _, err := tx.ScanMaintenanceChildrenAfter(j.ID, afterItemID, afterRowID, 1)
			if err != nil {
				return false, err
			}
			if len(more) > 0 {
				if err := tx.SyncScanDeadlinePinMarker(j.ID, run.EnumAfterPath, run.EnumAfterRegion); err != nil {
					return false, err
				}
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
			run.EnumAfterPath = "deadline:settle:gen"
			run.EnumAfterRegion = ""
		}
	}
	if run.EnumAfterPath == "deadline:settle:gen" {
		var afterDraftID, activeChildID, subCursor string
		if run.EnumAfterRegion != "" {
			parts := strings.SplitN(run.EnumAfterRegion, "\x00", 3)
			afterDraftID = parts[0]
			if len(parts) == 3 {
				activeChildID = parts[1]
				subCursor = parts[2]
			}
		}
		settleGenChild := func(cid, curSub string) (bool, error) {
			blocked, bErr := tx.IsScanDeadlinePinChildBlocked(j.ID, cid)
			if bErr != nil {
				return false, bErr
			}
			if blocked {
				if err := noteBlockedTypedChildSkip(); err != nil {
					return false, err
				}
				run.EnumAfterRegion = afterDraftID
				budget--
				return true, nil
			}
			if budget <= 0 {
				return false, nil
			}
			nextSub, childDone, used, err := tx.StepScanChildSettleAndReleasePins(cid, curSub, budget)
			if err != nil {
				return false, err
			}
			budget -= used
			if !childDone {
				run.EnumAfterRegion = afterDraftID + "\x00" + cid + "\x00" + nextSub
				return false, nil
			}
			run.EnumAfterRegion = afterDraftID
			return true, nil
		}
		if activeChildID != "" {
			ok, err := settleGenChild(activeChildID, subCursor)
			if err != nil {
				return false, err
			}
			if !ok {
				if err := tx.SyncScanDeadlinePinMarker(j.ID, run.EnumAfterPath, run.EnumAfterRegion); err != nil {
					return false, err
				}
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
		}
		for visited := 0; visited < 64; visited++ {
			childIDs, nextDraftID, err := tx.ScanGenerationChildrenAfter(j.ID, afterDraftID, 1)
			if err != nil {
				return false, err
			}
			if len(childIDs) == 0 {
				run.EnumAfterPath = "deadline:orphans:release"
				run.EnumAfterRegion = ""
				break
			}
			if budget <= 0 {
				if err := tx.SyncScanDeadlinePinMarker(j.ID, run.EnumAfterPath, run.EnumAfterRegion); err != nil {
					return false, err
				}
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
			afterDraftID = nextDraftID
			ok, err := settleGenChild(childIDs[0], "")
			if err != nil {
				return false, err
			}
			if !ok {
				if err := tx.SyncScanDeadlinePinMarker(j.ID, run.EnumAfterPath, run.EnumAfterRegion); err != nil {
					return false, err
				}
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
		}
		if run.EnumAfterPath == "deadline:settle:gen" {
			more, _, err := tx.ScanGenerationChildrenAfter(j.ID, afterDraftID, 1)
			if err != nil {
				return false, err
			}
			if len(more) > 0 {
				if err := tx.SyncScanDeadlinePinMarker(j.ID, run.EnumAfterPath, run.EnumAfterRegion); err != nil {
					return false, err
				}
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
			run.EnumAfterPath = "deadline:orphans:release"
			run.EnumAfterRegion = ""
		}
	}
	if run.EnumAfterPath == "deadline:orphans:release" {
		if budget <= 0 {
			if err := tx.SyncScanDeadlinePinMarker(j.ID, run.EnumAfterPath, run.EnumAfterRegion); err != nil {
				return false, err
			}
			run.UpdatedAt = nowStr
			return false, tx.UpdateScanRun(run)
		}
		nextCur, relDone, used, err := tx.StepScanReleaseStandaloneOrphanPins(j.ID, run.EnumAfterRegion, budget)
		if err != nil {
			return false, err
		}
		budget -= used
		run.EnumAfterRegion = nextCur
		if !relDone {
			if err := tx.SyncScanDeadlinePinMarker(j.ID, run.EnumAfterPath, run.EnumAfterRegion); err != nil {
				return false, err
			}
			run.UpdatedAt = nowStr
			return false, tx.UpdateScanRun(run)
		}
		run.EnumAfterPath = "deadline:holds:cleanup"
		run.EnumAfterRegion = ""
	}
	if run.EnumAfterPath == "deadline:holds:cleanup" {
		nextHold, holdsDone, holdsUsed, err := tx.StepScanDeadlinePinHoldsCleanup(j.ID, run.EnumAfterRegion, budget)
		if err != nil {
			return false, err
		}
		budget -= holdsUsed
		run.EnumAfterRegion = nextHold
		if !holdsDone {
			run.UpdatedAt = nowStr
			return false, tx.UpdateScanRun(run)
		}
		if isTypedStop && stopIntent.Cursor == "post_reconcile" {
			run.EnumAfterPath = "deadline:parent:pins"
			run.EnumAfterRegion = ""
		} else {
			run.EnumAfterPath = "deadline:items"
			run.EnumAfterRegion = "0"
		}
	}

	// Phase 2: Truly paginated keyset settlement of pre-existing job_items.
	if run.EnumAfterPath == "deadline:items" {
		if budget <= 0 {
			run.UpdatedAt = nowStr
			return false, tx.UpdateScanRun(run)
		}
		afterOrd, _ := strconv.Atoi(run.EnumAfterRegion)
		reqLimit := budget
		items, err := tx.JobItems(j.ID, afterOrd, reqLimit)
		if err != nil {
			return false, err
		}
		for _, it := range items {
			afterOrd = it.Ordinal
			run.EnumAfterRegion = strconv.Itoa(afterOrd)
			if it.RepairJobID != "" {
				if _, err := tx.RequestScanChildCancel(it.RepairJobID); err != nil {
					return false, err
				}
			}
			mIntent, ok, e := tx.MaintenanceIntentByItem(j.ID, it.ItemID)
			if e != nil {
				return false, e
			}
			if ok && mIntent.JobID != "" {
				mChild, cErr := tx.JobRow(mIntent.JobID)
				if cErr != nil {
					return false, cErr
				}
				if mChild.State != "completed" && mChild.State != "failed" && mChild.State != "cancelled" && !(mChild.State == "paused" && mChild.CancelRequested && mChild.Error == "outcome_unknown") {
					if _, err := tx.RequestScanChildCancel(mIntent.JobID); err != nil {
						return false, err
					}
					lim := budget
					if lim < 1 {
						lim = 1
					}
					_, done, used, err := tx.StepScanChildInspectCancelEvidence(mIntent.JobID, "", lim)
					if err != nil {
						return false, err
					}
					budget -= used
					if !done {
						run.EnumAfterPath = "deadline:attempts:maint"
						run.EnumAfterRegion = ""
						run.UpdatedAt = nowStr
						return false, tx.UpdateScanRun(run)
					}
					lim = budget
					if lim < 1 {
						lim = 1
					}
					_, done, used, err = tx.StepScanChildSettleAndReleasePins(mIntent.JobID, "", lim)
					if err != nil {
						return false, err
					}
					budget -= used
					if !done {
						run.EnumAfterPath = "deadline:settle:maint"
						run.EnumAfterRegion = ""
						run.UpdatedAt = nowStr
						return false, tx.UpdateScanRun(run)
					}
				}
			}
			if it.FindingID != "" {
				if f, e := tx.Finding(it.FindingID); e == nil && f.Status == "proposed" {
					f.Status = "blocked"
					f.Reason = findingReason
					f.Revision++
					f.UpdatedAt = nowStr
					if err := tx.PutFinding(f); err != nil {
						return false, err
					}
				}
			}
			if it.State == "pending" || it.State == "running" {
				it.State = itemState
				it.Reason = itemReason
				it.Stage = "complete"
				it.UpdatedAt = nowStr
				if err := tx.UpdateJobItem(it); err != nil {
					return false, err
				}
			}
			budget--
		}
		if len(items) == reqLimit {
			moreItems, err := tx.JobItems(j.ID, afterOrd, 1)
			if err != nil {
				return false, err
			}
			if len(moreItems) > 0 {
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
		}
		run.EnumAfterPath = ""
		run.EnumAfterRegion = ""
	}

	if run.EnumAfterPath != "deadline:parent:pins" {
		// Phase 3: Bounded unit materialization when enumeration was not complete.
		if !run.EnumerationComplete {
			if budget <= 0 {
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
			used, enumDone, err := w.materializeRemainingUnitsBounded(tx, &run, itemState, itemReason, false, nowStr, budget)
			if err != nil {
				return false, err
			}
			budget -= used
			if !enumDone || budget <= 0 {
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
		}

		// Phase 4: Bounded cursor-tracked freshness unattempted marking.
		if budget <= 0 {
			run.UpdatedAt = nowStr
			return false, tx.UpdateScanRun(run)
		}
		usedFresh, freshDone, err := markFreshnessUnattemptedBounded(tx, &run, freshnessReason, budget)
		if err != nil {
			return false, err
		}
		budget -= usedFresh
		if !freshDone {
			run.UpdatedAt = nowStr
			return false, tx.UpdateScanRun(run)
		}
		if isTypedStop {
			run.EnumAfterPath = "deadline:parent:pins"
			run.EnumAfterRegion = ""
		}
	}

	verifiedTypedCleanupDone := false
	if run.EnumAfterPath == "deadline:parent:pins" {
		hasUnresolved, err := app.HasUnresolvedScanProviderWork(tx, j.ID)
		if err != nil {
			return false, err
		}
		if !hasUnresolved {
			if isTypedStop {
				latestIntent, hasLatest, sErr := app.ScanStopIntent(tx, j.ID)
				if sErr != nil {
					return false, sErr
				}
				if hasLatest {
					stopIntent = latestIntent
				}
			}
			if isTypedStop && stopIntent.ChildCleanupPending {
				stopIntent.Phase = "deadline:settle:maint"
				stopIntent.Cursor = "post_reconcile"
				stopIntent.ChildCleanupPending = false
				if err := app.PutScanStopIntent(tx, j.ID, stopIntent); err != nil {
					return false, err
				}
				if err := tx.SyncScanDeadlinePinMarker(j.ID, "deadline:settle:maint", ""); err != nil {
					return false, err
				}
				run.EnumAfterPath = "deadline:settle:maint"
				run.EnumAfterRegion = ""
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
			nextPin, pinsDone, pinsUsed, err := app.StepScanReleaseParentPins(tx, j.ID, run.EnumAfterRegion, budget)
			if err != nil {
				return false, err
			}
			budget -= pinsUsed
			run.EnumAfterRegion = nextPin
			if !pinsDone {
				run.UpdatedAt = nowStr
				return false, tx.UpdateScanRun(run)
			}
			verifiedTypedCleanupDone = isTypedStop
		}
		run.EnumAfterPath = ""
		run.EnumAfterRegion = ""
	}

	if err := tx.ClearScanDeadlineRevokeReason(j.ID); err != nil {
		return false, err
	}
	run.StartedAt = nil
	run.Stage = "complete"
	if isTypedStop {
		run.Report.Semantic.Complete = false
		if stopIntent.Reason == "authority_revoked" {
			run.Report.Semantic.Reason = "authority_revoked"
			run.Report.Semantic.Status = "unable_to_verify"
		} else {
			run.Report.Semantic.Reason = "cancelled"
			if err := w.checkGlobalRunAuthority(tx, j, run, now); err != nil && (errors.Is(err, domain.ErrSearchRestricted) || errors.Is(err, domain.ErrDenied)) {
				if aErr := app.RecordRequiredScanPolicyAudit(tx, &run, "authority_revoked"); aErr != nil {
					return false, aErr
				}
			}
		}
		auditTrigger := "stop_complete"
		if stopIntent.Cursor == "post_reconcile" {
			auditTrigger = "post_reconcile_finalize"
		}
		if aErr := app.RecordRequiredScanPolicyAudit(tx, &run, auditTrigger); aErr != nil {
			return false, aErr
		}
	} else {
		run.Report.BudgetExhausted = true
		run.Report.Semantic.Complete = false
		run.Report.Semantic.Reason = "run_budget_exhausted"
	}
	run.UpdatedAt = nowStr
	if err := tx.UpdateScanRun(run); err != nil {
		return false, err
	}
	if j.CancelRequested {
		if verifiedTypedCleanupDone {
			stopIntent.Phase = "deadline:cleanup:verified"
			if err := app.PutScanStopIntent(tx, j.ID, stopIntent); err != nil {
				return false, err
			}
		}
		return true, tx.ConfirmStop(j.ID, j.AttemptGeneration)
	}
	if isTypedStop {
		curRow, err := tx.JobRow(j.ID)
		if err != nil {
			return false, err
		}
		hasUnresolved, err := app.HasUnresolvedScanProviderWork(tx, j.ID)
		if err != nil {
			return false, err
		}
		if hasUnresolved {
			return true, tx.PauseProviderJob(j.ID, "outcome_unknown")
		}
		if err := app.ClearScanStopIntent(tx, j.ID); err != nil {
			return false, err
		}
		return true, tx.FinishJob(j.ID, curRow.AttemptGeneration, "", nil)
	}
	curJob, err := tx.Job(j.ID)
	if err != nil {
		return false, err
	}
	if curJob.ProviderAttempts != nil && curJob.ProviderAttempts.Unknown > 0 {
		return true, tx.PauseProviderJob(j.ID, "outcome_unknown")
	}
	return true, tx.FinishJob(j.ID, curJob.AttemptGeneration, "", func(tx app.WriteTx) error {
		return tx.ReleaseOwnerPins("job", j.ID)
	})
}

func (w *Worker) exhaustRunBudget(tx app.WriteTx, j domain.Job, run domain.ScanRun, elapsedMs int64, now time.Time) error {
	if !app.IsScanDeadlineFenced(run) || run.Stage == "complete" {
		if err := w.fenceRunBudget(tx, &run, elapsedMs, now); err != nil {
			return err
		}
	}
	_, err := w.stepExhaustRunBudgetBounded(tx, j, run, now)
	return err
}

func (w *Worker) revokeRunAuthority(tx app.WriteTx, j domain.Job, run domain.ScanRun, reason string, now time.Time) error {
	qualifies, qErr := w.qualifiesForBoundedAuthorityRevoke(tx, run)
	if qErr != nil {
		return qErr
	}
	if qualifies {
		elapsedMs := app.FoldScanElapsedMs(run.ElapsedMs, run.StartedAt, now)
		if !app.HasScanStopIntent(tx, run.JobID) || run.StartedAt != nil {
			if err := w.fenceRunStopIntent(tx, j, &run, reason, elapsedMs, now); err != nil {
				return err
			}
		}
		_, err := w.stepExhaustRunBudgetBounded(tx, j, run, now)
		return err
	}
	nowStr := now.Format(time.RFC3339Nano)
	if err := w.cancelActiveRepairChildren(tx, j.ID, reason, nowStr); err != nil {
		return err
	}
	if err := tx.HandoffInterruptedScanDeadlinePins(j.ID); err != nil {
		return err
	}
	if err := w.materializeRemainingUnitsAs(tx, &run, "blocked", reason, false, nowStr); err != nil {
		return err
	}
	afterOrd := 0
	for {
		items, err := tx.JobItems(j.ID, afterOrd, 256)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			break
		}
		for _, it := range items {
			afterOrd = it.Ordinal
			if it.State == "pending" || it.State == "running" {
				it.State = "blocked"
				it.Reason = reason
				it.Stage = "complete"
				it.UpdatedAt = nowStr
				if err := tx.UpdateJobItem(it); err != nil {
					return err
				}
			}
		}
	}
	run.ElapsedMs = app.FoldScanElapsedMs(run.ElapsedMs, run.StartedAt, now)
	run.StartedAt = nil
	run.EnumAfterPath = ""
	run.EnumAfterRegion = ""
	run.Stage = "complete"
	run.UpdatedAt = nowStr
	if err := tx.UpdateScanRun(run); err != nil {
		return err
	}
	if curJob, err := tx.Job(j.ID); err == nil && curJob.ProviderAttempts != nil && curJob.ProviderAttempts.Unknown > 0 {
		return tx.PauseProviderJob(j.ID, "outcome_unknown")
	}
	return tx.FinishJob(j.ID, j.AttemptGeneration, "", func(tx app.WriteTx) error {
		return tx.ReleaseOwnerPins("job", j.ID)
	})
}

func (w *Worker) cancelActiveRepairChildren(tx app.WriteTx, scanJobID, reason, nowStr string) error {
	seenChild := map[string]bool{}
	cancelChildID := func(cid string) error {
		if cid == "" || seenChild[cid] {
			return nil
		}
		seenChild[cid] = true
		child, err := tx.Job(cid)
		if err != nil {
			return err
		}
		if child.State != "completed" && child.State != "failed" && child.State != "cancelled" {
			if !child.CancelRequested {
				child, err = tx.CancelJob(child.ID)
				if err != nil {
					return err
				}
			}
			if child.State != "completed" && child.State != "failed" && child.State != "cancelled" && (!domain.ProviderJob(child.Kind) || child.ProviderAttempts == nil || child.ProviderAttempts.Unknown == 0) {
				if err := tx.ConfirmStop(child.ID, child.AttemptGeneration); err != nil {
					return err
				}
			}
		}
		return nil
	}
	mIntents, err := tx.MaintenanceIntentsByScan(scanJobID)
	if err != nil {
		return err
	}
	for _, m := range mIntents {
		if err := cancelChildID(m.JobID); err != nil {
			return err
		}
	}
	after := ""
	for {
		links, err := tx.GenerationLinks(scanJobID, after, 256)
		if err != nil {
			return err
		}
		for _, link := range links {
			after = link.DraftID
			if link.AdmissionKind == "scan_policy" {
				if err := cancelChildID(link.JobID); err != nil {
					return err
				}
			}
		}
		if len(links) < 256 {
			break
		}
	}
	afterOrd := 0
	for {
		items, err := tx.JobItems(scanJobID, afterOrd, 256)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			break
		}
		for _, it := range items {
			afterOrd = it.Ordinal
			if it.RepairJobID != "" {
				if err := cancelChildID(it.RepairJobID); err != nil {
					return err
				}
			}
			mIntent, ok, e := tx.MaintenanceIntentByItem(scanJobID, it.ItemID)
			if e != nil {
				return e
			}
			if ok && mIntent.JobID != "" {
				if err := cancelChildID(mIntent.JobID); err != nil {
					return err
				}
			}
			if it.FindingID != "" {
				if f, e := tx.Finding(it.FindingID); e == nil && f.Status == "proposed" {
					f.Status = "blocked"
					f.Reason = reason
					f.Revision++
					f.UpdatedAt = nowStr
					if err := tx.PutFinding(f); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func (w *Worker) materializeRemainingUnitsAs(tx app.WriteTx, run *domain.ScanRun, state, reason string, purged bool, nowStr string) error {
	if run.EnumerationComplete {
		return nil
	}
	afterOrd := 0
	for {
		cvs, err := tx.ScanCapturedVersions(run.JobID, afterOrd, 64)
		if err != nil {
			return err
		}
		if len(cvs) == 0 {
			break
		}
		for _, cv := range cvs {
			afterOrd = cv.VersionOrdinal
			if err := w.materializeVersionRemainder(tx, run, &cv, state, reason, purged, nowStr); err != nil {
				return err
			}
			run.EnumVersionOrdinal = cv.VersionOrdinal
		}
	}
	run.EnumerationComplete = true
	run.EnumAfterPath = ""
	run.EnumAfterRegion = ""
	return nil
}

func (w *Worker) materializeVersionRemainder(tx app.WriteTx, run *domain.ScanRun, cv *domain.ScanCapturedVersion, state, reason string, purged bool, nowStr string) error {
	if cv.MaterializedUnits >= cv.UnitCount {
		if cv.EnumState != "complete" && cv.EnumState != "purged" {
			cv.EnumState = "complete"
			return tx.UpdateScanCapturedVersion(*cv)
		}
		return nil
	}
	detail := []byte("{}")
	if purged || cv.EnumState == "purged" || reason == "document_purged" {
		detail = []byte(`{"purged":true}`)
	}
	for idx := cv.MaterializedUnits; idx < cv.UnitCount; idx++ {
		ord := run.NextItemOrdinal
		run.NextItemOrdinal++
		itemState := state
		itemReason := reason
		if cv.ExclusionReason != "" {
			itemState = "skipped"
			itemReason = cv.ExclusionReason
		}
		uk := w.unitKindAtOffset(*cv, idx)
		item := domain.JobItem{
			JobID:       run.JobID,
			ItemID:      fmt.Sprintf("item-%06d", ord),
			Ordinal:     ord,
			UnitKind:    uk,
			ProjectID:   cv.ProjectID,
			DocumentID:  cv.DocumentID,
			VersionID:   cv.VersionID,
			TargetSetID: cv.TargetSetID,
			Stage:       "complete",
			State:       itemState,
			Reason:      itemReason,
			Detail:      detail,
			UpdatedAt:   nowStr,
		}
		if err := tx.PutJobItem(item); err != nil {
			return err
		}
		cv.MaterializedUnits++
	}
	if purged || cv.EnumState == "purged" || reason == "document_purged" || cv.ExclusionReason == "document_purged" {
		cv.EnumState = "purged"
	} else {
		cv.EnumState = "complete"
	}
	cv.EnumAfterPath = ""
	cv.EnumAfterRegion = ""
	cv.EntryAfterPath = ""
	cv.SourceAfterIdx = 0
	return tx.UpdateScanCapturedVersion(*cv)
}

func (w *Worker) materializeRemainingUnitsBounded(tx app.WriteTx, run *domain.ScanRun, state, reason string, purged bool, nowStr string, budget int) (int, bool, error) {
	if run.EnumerationComplete {
		return 0, true, nil
	}
	cvs, err := tx.ScanCapturedVersions(run.JobID, run.EnumVersionOrdinal, 16)
	if err != nil {
		return 0, false, err
	}
	if len(cvs) == 0 {
		run.EnumerationComplete = true
		run.EnumVersionOrdinal = 0
		run.EnumAfterPath = ""
		run.EnumAfterRegion = ""
		return 0, true, nil
	}
	usedTotal := 0
	for i := range cvs {
		if budget <= 0 {
			break
		}
		cv := cvs[i]
		used, done, err := w.materializeVersionRemainderBounded(tx, run, &cv, state, reason, purged, nowStr, budget)
		if err != nil {
			return usedTotal, false, err
		}
		usedTotal += used
		budget -= used
		if done {
			run.EnumVersionOrdinal = cv.VersionOrdinal
		} else {
			break
		}
	}
	rem, err := tx.ScanCapturedVersions(run.JobID, run.EnumVersionOrdinal, 1)
	if err != nil {
		return usedTotal, false, err
	}
	if len(rem) == 0 {
		run.EnumerationComplete = true
		run.EnumVersionOrdinal = 0
		run.EnumAfterPath = ""
		run.EnumAfterRegion = ""
		return usedTotal, true, nil
	}
	return usedTotal, false, nil
}

func (w *Worker) materializeVersionRemainderBounded(tx app.WriteTx, run *domain.ScanRun, cv *domain.ScanCapturedVersion, state, reason string, purged bool, nowStr string, budget int) (int, bool, error) {
	if cv.MaterializedUnits >= cv.UnitCount {
		if cv.EnumState != "complete" && cv.EnumState != "purged" {
			cv.EnumState = "complete"
			if err := tx.UpdateScanCapturedVersion(*cv); err != nil {
				return 0, false, err
			}
		}
		return 0, true, nil
	}
	detail := []byte("{}")
	if purged || cv.EnumState == "purged" || reason == "document_purged" {
		detail = []byte(`{"purged":true}`)
	}
	used := 0
	for cv.MaterializedUnits < cv.UnitCount && budget > 0 {
		idx := cv.MaterializedUnits
		ord := run.NextItemOrdinal
		run.NextItemOrdinal++
		itemState := state
		itemReason := reason
		if cv.ExclusionReason != "" {
			itemState = "skipped"
			itemReason = cv.ExclusionReason
		}
		uk := w.unitKindAtOffset(*cv, idx)
		item := domain.JobItem{
			JobID:       run.JobID,
			ItemID:      fmt.Sprintf("item-%06d", ord),
			Ordinal:     ord,
			UnitKind:    uk,
			ProjectID:   cv.ProjectID,
			DocumentID:  cv.DocumentID,
			VersionID:   cv.VersionID,
			TargetSetID: cv.TargetSetID,
			Stage:       "complete",
			State:       itemState,
			Reason:      itemReason,
			Detail:      detail,
			UpdatedAt:   nowStr,
		}
		if err := tx.PutJobItem(item); err != nil {
			return used, false, err
		}
		cv.MaterializedUnits++
		used++
		budget--
	}
	done := cv.MaterializedUnits >= cv.UnitCount
	if done {
		if purged || cv.EnumState == "purged" || reason == "document_purged" || cv.ExclusionReason == "document_purged" {
			cv.EnumState = "purged"
		} else {
			cv.EnumState = "complete"
		}
		cv.EnumAfterPath = ""
		cv.EnumAfterRegion = ""
		cv.EntryAfterPath = ""
		cv.SourceAfterIdx = 0
	}
	if err := tx.UpdateScanCapturedVersion(*cv); err != nil {
		return used, false, err
	}
	return used, done, nil
}

func (w *Worker) unitKindAtOffset(cv domain.ScanCapturedVersion, idx int) string {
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
	sourceUnits := cv.SourceCount
	if sourceUnits == 0 {
		sourceUnits = 1
	}
	if rem < sourceUnits {
		return "source"
	}
	return "index"
}

func (w *Worker) stepInventory(ctx context.Context, j domain.Job) error {
	return w.Store.Write(ctx, func(tx app.WriteTx) error {
		curJob, err := tx.Job(j.ID)
		if err != nil {
			return err
		}
		if curJob.CancelRequested {
			return tx.ConfirmStop(j.ID, curJob.AttemptGeneration)
		}
		if curJob.State != "running" || curJob.AttemptGeneration != j.AttemptGeneration {
			return domain.ErrStaleWorker
		}
		run, err := tx.ScanRun(j.ID)
		if err != nil {
			return err
		}
		if run.EnumerationComplete {
			return nil
		}
		nowStr := w.now().Format(time.RFC3339Nano)
		cvs, err := tx.ScanCapturedVersions(j.ID, run.EnumVersionOrdinal, 16)
		if err != nil {
			return err
		}
		if len(cvs) == 0 {
			run.EnumerationComplete = true
			run.Stage = "inspect"
			run.EnumAfterPath = ""
			run.EnumAfterRegion = ""
			run.UpdatedAt = nowStr
			return tx.UpdateScanRun(run)
		}

		budget := 64
		for i := range cvs {
			if budget <= 0 {
				break
			}
			cv := cvs[i]
			used, done, err := w.enumerateCapturedVersionBatch(tx, &run, &cv, budget, nowStr)
			if err != nil {
				return err
			}
			budget -= used
			if done {
				run.EnumVersionOrdinal = cv.VersionOrdinal
				run.EnumAfterPath = ""
				run.EnumAfterRegion = ""
			} else {
				run.EnumAfterPath = cv.EnumAfterPath
				run.EnumAfterRegion = cv.EnumAfterRegion
				break
			}
		}

		remaining, err := tx.ScanCapturedVersions(j.ID, run.EnumVersionOrdinal, 1)
		if err != nil {
			return err
		}
		if len(remaining) == 0 {
			run.EnumerationComplete = true
			run.Stage = "inspect"
			run.EnumAfterPath = ""
			run.EnumAfterRegion = ""
		}
		run.UpdatedAt = nowStr
		return tx.UpdateScanRun(run)
	})
}

func (w *Worker) enumerateCapturedVersionBatch(tx app.WriteTx, run *domain.ScanRun, cv *domain.ScanCapturedVersion, budget int, nowStr string) (int, bool, error) {
	if cv.MaterializedUnits >= cv.UnitCount {
		if cv.EnumState != "complete" && cv.EnumState != "purged" {
			cv.EnumState = "complete"
			if err := tx.UpdateScanCapturedVersion(*cv); err != nil {
				return 0, false, err
			}
		}
		return 0, true, nil
	}

	// Check if excluded at admission or if document was trashed/purged since admission.
	if cv.ExclusionReason != "" || cv.EnumState == "purged" {
		rem := cv.UnitCount - cv.MaterializedUnits
		reason := cv.ExclusionReason
		purged := cv.EnumState == "purged" || reason == "document_purged"
		if reason == "" && purged {
			reason = "document_purged"
		}
		if err := w.materializeVersionRemainder(tx, run, cv, "skipped", reason, purged, nowStr); err != nil {
			return 0, false, err
		}
		return rem, true, nil
	}

	if cv.DocumentID != "" {
		doc, err := tx.Document(cv.DocumentID)
		if errors.Is(err, domain.ErrNotFound) || (err == nil && doc.Lifecycle == "purged") {
			rem := cv.UnitCount - cv.MaterializedUnits
			cv.ExclusionReason = "document_purged"
			if err := w.materializeVersionRemainder(tx, run, cv, "skipped", "document_purged", true, nowStr); err != nil {
				return 0, false, err
			}
			return rem, true, nil
		}
		if err != nil {
			return 0, false, err
		}
		if doc.Lifecycle == "trash" {
			rem := cv.UnitCount - cv.MaterializedUnits
			cv.ExclusionReason = "document_trashed"
			if err := w.materializeVersionRemainder(tx, run, cv, "skipped", "document_trashed", false, nowStr); err != nil {
				return 0, false, err
			}
			return rem, true, nil
		}
	}

	// Check if project permissions changed since admission; if so, materialize remaining units as blocked without reading private tables.
	if pScope, err := tx.Scope(cv.ProjectID); err == nil {
		if capturedPerm, ok := run.PermissionsRevisions[cv.ProjectID]; !ok || capturedPerm != pScope.Project.PermissionsRevision {
			rem := cv.UnitCount - cv.MaterializedUnits
			if err := w.materializeVersionRemainder(tx, run, cv, "blocked", "permission_changed", false, nowStr); err != nil {
				return 0, false, err
			}
			return rem, true, nil
		}
	}
	if run.AuthKind != "owner" {
		cfg, cfgErr := tx.Configuration()
		wp, wpErr := tx.WorkflowPrincipal(run.PrincipalID)
		effScope := auth.RestrictScope(run.CapturedScope, wp.Scope)
		revoked := cfgErr != nil || !projectPostWorkScanEnabled(cfg.Value, cv.ProjectID) || wpErr != nil || !wp.Active || !containsScanAction(effScope.Actions, "scan.request") || !containsScanAction(effScope.ProjectIDs, cv.ProjectID)
		if !revoked && cv.VersionID != "" {
			authState, _ := tx.AuthState()
			actor := domain.Session{
				PrincipalID: run.PrincipalID,
				AuthEpoch:   authState.AuthEpoch,
				Scope:       effScope,
			}
			if _, _, err := app.CheckSourceVersion(tx, actor, cv.VersionID); err != nil {
				revoked = true
			}
		}
		if revoked {
			rem := cv.UnitCount - cv.MaterializedUnits
			if err := w.materializeVersionRemainder(tx, run, cv, "blocked", "authority_revoked", false, nowStr); err != nil {
				return 0, false, err
			}
			return rem, true, nil
		}
	}

	used := 0
	pEnd := 1 + cv.PageCount + cv.RegionCount
	eEnd := pEnd + cv.EntryCount
	sourceUnits := cv.SourceCount
	if sourceUnits == 0 {
		sourceUnits = 1
	}
	sEnd := eEnd + sourceUnits

	emit := func(unitKind, pagePath, regionID, sourceID string, detail []byte) error {
		ord := run.NextItemOrdinal
		run.NextItemOrdinal++
		item := domain.JobItem{
			JobID:       run.JobID,
			ItemID:      fmt.Sprintf("item-%06d", ord),
			Ordinal:     ord,
			UnitKind:    unitKind,
			ProjectID:   cv.ProjectID,
			DocumentID:  cv.DocumentID,
			VersionID:   cv.VersionID,
			PagePath:    pagePath,
			RegionID:    regionID,
			SourceID:    sourceID,
			TargetSetID: cv.TargetSetID,
			Stage:       "inspect",
			State:       "pending",
			Detail:      detail,
			UpdatedAt:   nowStr,
		}
		if err := tx.PutJobItem(item); err != nil {
			return err
		}
		cv.MaterializedUnits++
		used++
		budget--
		return nil
	}

	// 1. Version unit (offset 0).
	if cv.MaterializedUnits == 0 && budget > 0 {
		if err := emit("version", "", "", "", []byte("{}")); err != nil {
			return used, false, err
		}
	}

	// 2. Page and region units (offsets 1 .. pEnd-1).
	for cv.MaterializedUnits < pEnd && budget > 0 {
		if cv.RegionCount > 0 && cv.EnumAfterPath != "" && (cv.EnumAfterRegion != "" || cv.SourceAfterIdx == 1) {
			regs, err := tx.VersionRegionsAfter(cv.VersionID, cv.EnumAfterPath, run.RequestedScope.RegionID, cv.EnumAfterRegion, budget+1)
			if err != nil {
				return used, false, err
			}
			if len(regs) == 0 {
				cv.EnumAfterRegion = ""
				cv.SourceAfterIdx = 0
			} else {
				for idx, r := range regs {
					if cv.MaterializedUnits >= pEnd || budget <= 0 {
						break
					}
					if err := emit("region", r.PagePath, r.ID, "", []byte("{}")); err != nil {
						return used, false, err
					}
					if idx+1 < len(regs) {
						cv.EnumAfterRegion = r.ID
						cv.SourceAfterIdx = 1
					} else {
						cv.EnumAfterRegion = ""
						cv.SourceAfterIdx = 0
					}
				}
			}
			if cv.MaterializedUnits >= pEnd || budget <= 0 {
				break
			}
		}

		if cv.PageCount == 0 {
			break
		}
		pages, err := tx.VersionPagesAfter(cv.VersionID, run.RequestedScope.PathPrefix, cv.EnumAfterPath, 16)
		if err != nil {
			return used, false, err
		}
		if len(pages) == 0 {
			return used, false, domain.ErrContentIntegrity
		}
		for _, pg := range pages {
			if cv.MaterializedUnits >= pEnd || budget <= 0 {
				break
			}
			if err := emit("page", pg.Path, "", "", []byte("{}")); err != nil {
				return used, false, err
			}
			cv.EnumAfterPath = pg.Path
			cv.EnumAfterRegion = ""
			cv.SourceAfterIdx = 0

			if cv.RegionCount > 0 && cv.MaterializedUnits < pEnd {
				regs, err := tx.VersionRegionsAfter(cv.VersionID, pg.Path, run.RequestedScope.RegionID, "", budget+1)
				if err != nil {
					return used, false, err
				}
				if len(regs) > 0 && budget <= 0 {
					cv.SourceAfterIdx = 1
					break
				}
				for idx, r := range regs {
					if cv.MaterializedUnits >= pEnd || budget <= 0 {
						break
					}
					if err := emit("region", r.PagePath, r.ID, "", []byte("{}")); err != nil {
						return used, false, err
					}
					if idx+1 < len(regs) {
						cv.EnumAfterRegion = r.ID
						cv.SourceAfterIdx = 1
					} else {
						cv.EnumAfterRegion = ""
						cv.SourceAfterIdx = 0
					}
				}
			}
		}
	}
	if cv.MaterializedUnits >= pEnd {
		cv.SourceAfterIdx = 0
	}

	// 3. Entry units (offsets pEnd .. eEnd-1).
	for cv.MaterializedUnits >= pEnd && cv.MaterializedUnits < eEnd && budget > 0 {
		entries, err := tx.Entries(cv.ContentSetID, cv.EntryAfterPath, 64)
		if err != nil {
			return used, false, err
		}
		if len(entries) == 0 {
			return used, false, domain.ErrContentIntegrity
		}
		for _, e := range entries {
			cv.EntryAfterPath = e.Path
			if !matchesPathPrefix(e.Path, run.RequestedScope.PathPrefix) {
				continue
			}
			detailMap := map[string]any{
				"hash": e.Hash,
				"size": e.Size,
				"kind": e.Kind,
			}
			if e.Kind == "symlink" {
				detailMap["link_text"] = e.LinkText
			}
			detail, _ := json.Marshal(detailMap)
			if err := emit("entry", e.Path, "", "", detail); err != nil {
				return used, false, err
			}
			if cv.MaterializedUnits >= eEnd || budget <= 0 {
				break
			}
		}
	}

	// 4. Source units (offsets eEnd .. sEnd-1).
	if cv.MaterializedUnits >= eEnd && cv.MaterializedUnits < sEnd && budget > 0 {
		if cv.SourceCount == 0 {
			if err := emit("source", "", "", "", []byte("{}")); err != nil {
				return used, false, err
			}
		} else {
			sources, err := tx.VersionSources(cv.VersionID)
			if err != nil {
				return used, false, err
			}
			for _, src := range sources {
				if cv.EnumAfterRegion != "" && src.ID <= cv.EnumAfterRegion {
					continue
				}
				if cv.MaterializedUnits >= sEnd || budget <= 0 {
					break
				}
				if err := emit("source", "", "", src.ID, []byte("{}")); err != nil {
					return used, false, err
				}
				cv.EnumAfterRegion = src.ID
			}
			for cv.MaterializedUnits < sEnd && budget > 0 {
				if err := emit("source", "", "", "", []byte("{}")); err != nil {
					return used, false, err
				}
			}
			if cv.MaterializedUnits >= sEnd {
				cv.EnumAfterRegion = ""
			}
		}
	}

	// 5. Index unit (offset sEnd == cv.UnitCount-1).
	if cv.MaterializedUnits == sEnd && cv.MaterializedUnits < cv.UnitCount && budget > 0 {
		if err := emit("index", "", "", "", []byte("{}")); err != nil {
			return used, false, err
		}
	}

	done := cv.MaterializedUnits >= cv.UnitCount
	if done {
		cv.EnumState = "complete"
		cv.EnumAfterPath = ""
		cv.EnumAfterRegion = ""
	} else if cv.MaterializedUnits >= eEnd {
		cv.EnumState = "entries_done"
	} else if cv.MaterializedUnits >= pEnd {
		cv.EnumState = "regions_done"
	} else if cv.MaterializedUnits >= 1+cv.PageCount && cv.EnumAfterRegion == "" {
		cv.EnumState = "pages_done"
	} else {
		cv.EnumState = "pending"
	}
	if err := tx.UpdateScanCapturedVersion(*cv); err != nil {
		return used, false, err
	}
	return used, done, nil
}

func matchesPathPrefix(path, prefix string) bool {
	if prefix == "" {
		return true
	}
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}
