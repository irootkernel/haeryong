package storage

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"haeryong.local/haeryong/internal/domain"
)

// FoldScanElapsedMs folds nonnegative active elapsed milliseconds since startedAt
// into baseElapsedMs with saturation only at math.MaxInt64 (EP04).
func FoldScanElapsedMs(baseElapsedMs int64, startedAt *string, now time.Time) int64 {
	if baseElapsedMs < 0 {
		baseElapsedMs = 0
	}
	if startedAt == nil || strings.TrimSpace(*startedAt) == "" {
		return baseElapsedMs
	}
	ts, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(*startedAt))
	if err != nil || !now.After(ts) {
		return baseElapsedMs
	}
	delta := now.Sub(ts).Milliseconds()
	if delta <= 0 {
		return baseElapsedMs
	}
	if math.MaxInt64-baseElapsedMs < delta {
		return math.MaxInt64
	}
	return baseElapsedMs + delta
}

// IsScanRunSecondsExhausted compares nonnegative elapsed_ms / 1000 >= max_run_seconds
// for a positive limit, avoiding int64 overflow on large accepted max_run_seconds (EP04).
func IsScanRunSecondsExhausted(elapsedMs int64, maxRunSeconds int) bool {
	if maxRunSeconds <= 0 || elapsedMs < 0 {
		return false
	}
	return (elapsedMs / 1000) >= int64(maxRunSeconds)
}

// StricterPositiveInt returns the smaller positive integer when both are > 0,
// or the positive one when the other is <= 0.
func StricterPositiveInt(captured, current int) int {
	if captured <= 0 {
		return current
	}
	if current <= 0 {
		return captured
	}
	if current < captured {
		return current
	}
	return captured
}

// CapturedScanProjectIDs returns the sorted distinct set of eligible project IDs.
// When child-specific extraProjectIDs are supplied, their actual captured project
// set controls (C3). Otherwise run.RequestedScope.ProjectIDs (persisted at scan
// admission in scan/service.go:869) is used directly, falling back to
// ScanCapturedVersions only for legacy/synthetic fixtures without RequestedScope.ProjectIDs.
func CapturedScanProjectIDs(tx WriteTx, run domain.ScanRun, extraProjectIDs ...string) ([]string, error) {
	seen := map[string]bool{}
	add := func(pid string) {
		pid = strings.TrimSpace(pid)
		if pid != "" {
			seen[pid] = true
		}
	}
	for _, pid := range extraProjectIDs {
		add(pid)
	}
	if len(seen) == 0 {
		for _, pid := range run.RequestedScope.ProjectIDs {
			add(pid)
		}
	}
	if len(seen) == 0 && run.JobID != "" {
		afterOrd := 0
		for {
			cvs, err := tx.ScanCapturedVersions(run.JobID, afterOrd, 256)
			if err != nil {
				return nil, err
			}
			if len(cvs) == 0 {
				break
			}
			for _, cv := range cvs {
				if cv.VersionOrdinal > afterOrd {
					afterOrd = cv.VersionOrdinal
				} else {
					afterOrd++
				}
				if cv.ProjectID != "" && cv.ExclusionReason == "" && cv.EnumState != "purged" {
					add(cv.ProjectID)
				}
			}
			if len(cvs) < 256 {
				break
			}
		}
	}
	out := make([]string, 0, len(seen))
	for pid := range seen {
		out = append(out, pid)
	}
	sort.Strings(out)
	return out, nil
}

type parsedMaintenanceNumericConfig struct {
	Maintenance struct {
		MaxConcurrentAIJobs       int `json:"max_concurrent_ai_jobs"`
		MaxProviderAttemptsPerRun int `json:"max_provider_attempts_per_run"`
		MaxRunSeconds             int `json:"max_run_seconds"`
	} `json:"maintenance"`
	Projects map[string]struct {
		Maintenance *struct {
			MaxConcurrentAIJobs       *int `json:"max_concurrent_ai_jobs"`
			MaxProviderAttemptsPerRun *int `json:"max_provider_attempts_per_run"`
			MaxRunSeconds             *int `json:"max_run_seconds"`
		} `json:"maintenance"`
	} `json:"projects"`
}

// ResolveCurrentNumericBounds parses library and per-project numeric maintenance
// limits from a configuration snapshot using canonical defaults (1, 20, 1800).
func ResolveCurrentNumericBounds(cfg domain.Configuration, projectIDs []string) (libraryConcurrency int, projectConcurrency map[string]int, effConcurrency int, effAttempts int, effRunSeconds int) {
	libraryConcurrency = 1
	effAttempts = 20
	effRunSeconds = 1800
	projectConcurrency = map[string]int{}

	var parsed parsedMaintenanceNumericConfig
	if len(cfg.Value) > 0 && json.Unmarshal(cfg.Value, &parsed) == nil {
		if parsed.Maintenance.MaxConcurrentAIJobs > 0 {
			libraryConcurrency = parsed.Maintenance.MaxConcurrentAIJobs
		}
		if parsed.Maintenance.MaxProviderAttemptsPerRun > 0 {
			effAttempts = parsed.Maintenance.MaxProviderAttemptsPerRun
		}
		if parsed.Maintenance.MaxRunSeconds > 0 {
			effRunSeconds = parsed.Maintenance.MaxRunSeconds
		}
	}
	effConcurrency = libraryConcurrency
	for _, pid := range projectIDs {
		pid = strings.TrimSpace(pid)
		if pid == "" {
			continue
		}
		pCap := libraryConcurrency
		if p, ok := parsed.Projects[pid]; ok && p.Maintenance != nil {
			if p.Maintenance.MaxConcurrentAIJobs != nil && *p.Maintenance.MaxConcurrentAIJobs > 0 {
				pCap = StricterPositiveInt(pCap, *p.Maintenance.MaxConcurrentAIJobs)
				effConcurrency = StricterPositiveInt(effConcurrency, *p.Maintenance.MaxConcurrentAIJobs)
			}
			if p.Maintenance.MaxProviderAttemptsPerRun != nil && *p.Maintenance.MaxProviderAttemptsPerRun > 0 {
				effAttempts = StricterPositiveInt(effAttempts, *p.Maintenance.MaxProviderAttemptsPerRun)
			}
			if p.Maintenance.MaxRunSeconds != nil && *p.Maintenance.MaxRunSeconds > 0 {
				effRunSeconds = StricterPositiveInt(effRunSeconds, *p.Maintenance.MaxRunSeconds)
			}
		}
		projectConcurrency[pid] = pCap
	}
	return libraryConcurrency, projectConcurrency, effConcurrency, effAttempts, effRunSeconds
}

// EffectiveScanNumericBounds computes the stricter captured/current numeric bounds
// (concurrency, max_provider_attempts_per_run, max_run_seconds) across the scan's
// captured eligible project set and any extra child project IDs (EP01).
func EffectiveScanNumericBounds(tx WriteTx, run domain.ScanRun, extraProjectIDs ...string) (maxConcurrency int, maxAttempts int, maxRunSeconds int, err error) {
	pids, err := CapturedScanProjectIDs(tx, run)
	if err != nil {
		return 0, 0, 0, err
	}
	pids = append(pids, extraProjectIDs...)
	cfg, err := tx.Configuration()
	if err != nil {
		return run.EffectivePolicy.MaxConcurrentAIJobs, run.EffectivePolicy.MaxProviderAttemptsPerRun, run.EffectivePolicy.MaxRunSeconds, err
	}
	_, _, curConc, curAttempts, curSeconds := ResolveCurrentNumericBounds(cfg, pids)
	maxConcurrency = StricterPositiveInt(run.EffectivePolicy.MaxConcurrentAIJobs, curConc)
	maxAttempts = StricterPositiveInt(run.EffectivePolicy.MaxProviderAttemptsPerRun, curAttempts)
	maxRunSeconds = StricterPositiveInt(run.EffectivePolicy.MaxRunSeconds, curSeconds)
	return maxConcurrency, maxAttempts, maxRunSeconds, nil
}

// IsScanDeadlineFenced reports whether the scan run is already under an elapsed
// max_run_seconds expiry fence (or completed under run_budget_exhausted),
// distinct from attempt-budget or quota exhaustion.
func IsScanDeadlineFenced(run domain.ScanRun) bool {
	return run.Report.BudgetExhausted && run.Report.Semantic.Reason == "run_budget_exhausted"
}

// CheckScanRunDeadline evaluates the overflow-safe active elapsed time and
// stricter captured/current project-aware max_run_seconds limit (EP01, EP04).
func CheckScanRunDeadline(tx WriteTx, run domain.ScanRun, now time.Time, extraProjectIDs ...string) (elapsedMs int64, maxRunSeconds int, exhausted bool, err error) {
	_, _, maxRunSeconds, err = EffectiveScanNumericBounds(tx, run, extraProjectIDs...)
	if err != nil {
		return 0, 0, false, err
	}
	elapsedMs = FoldScanElapsedMs(run.ElapsedMs, run.StartedAt, now)
	exhausted = IsScanRunSecondsExhausted(elapsedMs, maxRunSeconds) || IsScanDeadlineFenced(run)
	return elapsedMs, maxRunSeconds, exhausted, nil
}

// ScanChildAttemptStatus inspects a scan-linked automatic child job's attempts to
// determine whether it holds an active pre-send reservation or a saved continuation.
func ScanChildAttemptStatus(tx WriteTx, child domain.Job) (hasActiveSentAttempt bool, hasSavedContinuation bool, err error) {
	attempts, err := tx.ProviderAttempts(child.ID)
	if err != nil {
		return false, false, err
	}
	for _, a := range attempts {
		if a.MayHaveDispatched && (a.State == "dispatching" || a.State == "running") {
			hasActiveSentAttempt = true
		}
		if a.State == "result_saved" {
			if (child.State == "running" && a.ApplyGeneration == child.AttemptGeneration) ||
				(child.State == "queued" && a.ApplyGeneration == child.AttemptGeneration+1) ||
				(child.State == "paused" && child.Error == "saved_result_requires_continuation") {
				hasSavedContinuation = true
			}
		}
	}
	return hasActiveSentAttempt, hasSavedContinuation, nil
}

// ScanAttemptBudgetStatus separates durable sent/uncertain attempts from active
// pre-send child reservations and distinguishes reservation saturation from
// true settled budget exhaustion (EP02).
func ScanAttemptBudgetStatus(tx WriteTx, scanJobID, excludeJobID, excludeAttemptID string, maxAttempts int) (sentCount int, pendingReservations int, canAdmitOrSend bool, exhausted bool, err error) {
	sentCount, err = tx.ScanProviderAttemptCount(scanJobID, excludeAttemptID)
	if err != nil {
		return 0, 0, false, false, err
	}
	children, err := ScanProviderChildren(tx, scanJobID)
	if err != nil {
		return 0, 0, false, false, err
	}
	hasAnySavedContinuation := false
	hasActiveInFlight := false
	sendReadySelf := false
	sendReadyEarlier := 0
	for _, child := range children {
		if child.CancelRequested || child.State == "completed" || child.State == "failed" || child.State == "cancelled" {
			continue
		}
		activeSent, savedCont, err := ScanChildAttemptStatus(tx, child)
		if err != nil {
			return 0, 0, false, false, err
		}
		if savedCont {
			hasAnySavedContinuation = true
		}
		if activeSent || child.State == "running" || child.State == "queued" || child.State == "reconciling" || (child.State == "paused" && child.Error == "source_capture_pending") || (child.ProviderAttempts != nil && child.ProviderAttempts.Unknown > 0) {
			hasActiveInFlight = true
		}
		pendingSend := !activeSent && !savedCont
		sendReady := pendingSend && (child.State == "queued" || child.State == "running")
		if child.ID == excludeJobID {
			sendReadySelf = sendReady
			continue
		}
		if sendReady && child.ID < excludeJobID {
			sendReadyEarlier++
		}
		if sendReady || (pendingSend && child.State == "paused" && child.Error == "source_capture_pending") {
			pendingReservations++
		}
	}
	if maxAttempts <= 0 {
		return sentCount, pendingReservations, true, false, nil
	}
	canAdmitOrSend = (sentCount + pendingReservations) < maxAttempts
	if sendReadySelf {
		// Existing ready children compete deterministically for the current
		// remaining allowance. A capture-pending child still counts against new
		// admission, but cannot veto every already-send-ready child.
		canAdmitOrSend = (sentCount + sendReadyEarlier) < maxAttempts
	}
	exhausted = (sentCount >= maxAttempts) && (pendingReservations == 0) && !hasActiveInFlight && !hasAnySavedContinuation
	return sentCount, pendingReservations, canAdmitOrSend, exhausted, nil
}

var (
	ErrScanAttemptBudgetDeferred = fmt.Errorf("%w: automatic attempt reservation deferred", domain.ErrDenied)
	ErrScanAttemptBudgetSpent    = fmt.Errorf("%w: automatic attempt budget spent", domain.ErrDenied)
)

// GuardScanAttemptBudget applies only to preparation and sending of an existing
// admitted automatic child. New admission and owner retry retain their own
// reservation checks.
func GuardScanAttemptBudget(tx WriteTx, scanJobID, jobID, attemptID string, maxAttempts int) error {
	sent, _, allowed, _, err := ScanAttemptBudgetStatus(tx, scanJobID, jobID, attemptID, maxAttempts)
	if err != nil || allowed {
		return err
	}
	if sent >= maxAttempts {
		return ErrScanAttemptBudgetSpent
	}
	return ErrScanAttemptBudgetDeferred
}
