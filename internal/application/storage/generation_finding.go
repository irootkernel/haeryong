package storage

import (
	"encoding/json"
	"time"

	"haeryong.local/haeryong/internal/domain"
)

// GuardGenerationLink retains the exact finding's authority during detached
// work. Owner choices are narrow semantic-key generations, not a global epoch.
func GuardGenerationLink(tx WriteTx, g domain.GenerationIntent, scope domain.ProviderScope) error {
	return guardGenerationLinkWithState(tx, g, scope, false, false)
}

// GuardGenerationContinuation is only the exact next queued saved-result
// reservation. It supplies no authority for a running callback or a new Execute.
func GuardGenerationContinuation(tx WriteTx, g domain.GenerationIntent, scope domain.ProviderScope, a domain.ProviderAttempt) error {
	j, err := tx.Job(g.JobID)
	if err != nil {
		return err
	}
	if a.JobID != g.JobID || j.State != "queued" || j.CancelRequested || a.State != "result_saved" || a.ApplyGeneration != j.AttemptGeneration+1 {
		return domain.ErrStaleWorker
	}
	return guardGenerationLinkWithState(tx, g, scope, true, false)
}

func guardGenerationLink(tx WriteTx, g domain.GenerationIntent, scope domain.ProviderScope, queuedContinuation bool) error {
	return guardGenerationLinkWithState(tx, g, scope, queuedContinuation, false)
}

func guardGenerationLinkWithState(tx WriteTx, g domain.GenerationIntent, scope domain.ProviderScope, queuedContinuation, reconciling bool) error {
	if err := GuardGenerationLinkAuthority(tx, g, scope); err != nil {
		return err
	}
	if g.Link == nil {
		return nil
	}
	l, err := tx.GenerationLink(g.JobID)
	if err != nil {
		return err
	}
	if l.AdmissionKind == "scan_policy" {
		return guardScanGeneration(tx, l, scope, "", false, queuedContinuation, reconciling)
	}
	return nil
}

// GuardGenerationLinkAuthority checks durable origin and owner material without
// a worker-state or automatic-clock requirement. Ready publication uses it after
// the scan and its generation child have settled.
func GuardGenerationLinkAuthority(tx WriteTx, g domain.GenerationIntent, scope domain.ProviderScope) error {
	if g.Link == nil {
		return nil
	}
	l, err := tx.GenerationLink(g.JobID)
	if err != nil {
		return err
	}
	if l.DraftID != g.DraftID || l.FindingID != g.Link.FindingID {
		return domain.ErrReconciliation
	}
	f, err := tx.Finding(l.FindingID)
	if err != nil {
		return err
	}
	if f.JobID != l.ScanJobID || f.Status != "applied" {
		return domain.ErrDenied
	}
	if l.AdmissionKind == "scan_policy" {
		if fenced, fErr := IsFindingAutoDraftFenced(tx, f); fErr != nil {
			return fErr
		} else if fenced {
			return domain.ErrDenied
		}
	}
	parent, err := tx.Job(l.ScanJobID)
	if err != nil {
		return err
	}
	if parent.CancelRequested || parent.State == "cancelled" {
		return domain.ErrDenied
	}
	var basis domain.FindingDecisionBasis
	if json.Unmarshal(l.OwnerBasis, &basis) != nil || basis.Key == "" || basis.Material == "" {
		return domain.ErrDenied
	}
	choice, _, err := tx.FindingDecision(basis.Key)
	if err != nil {
		return err
	}
	if choice.Revision != basis.OwnerRevision || choice.Action == "reject" || choice.Action == "undo" {
		return domain.ErrDenied
	}
	actor := domain.Session{PrincipalID: scope.PrincipalID, AuthEpoch: scope.AuthEpoch, Scope: scope.CredentialScope}
	for _, version := range l.OriginVersions {
		if _, _, err = CheckSourceVersion(tx, actor, version); err != nil {
			return err
		}
	}
	for project, revision := range l.Permissions {
		p, e := tx.Scope(project)
		if e != nil {
			return e
		}
		if p.Project.PermissionsRevision != revision {
			return domain.ErrDenied
		}
	}
	key, material, err := FindingDecisionIdentity(tx, f)
	if err != nil {
		return err
	}
	if key != basis.Key || material != basis.Material {
		return domain.ErrDenied
	}
	return nil
}

// GuardGenerationPublication retains generation authority independently of the
// separate publisher's current draft.publish grant.
func GuardGenerationPublication(tx WriteTx, d domain.Draft) error {
	if d.Origin == "local_authoring" {
		_, err := LocalCandidateIntent(tx, d)
		return err
	}
	if d.Origin != "" {
		return domain.ErrInvalidTarget
	}
	g, err := tx.GenerationIntent(d.JobID)
	if err != nil {
		return err
	}
	if g.Link == nil {
		return nil
	}
	j, err := tx.Job(g.JobID)
	if err != nil {
		return err
	}
	var scope domain.ProviderScope
	if json.Unmarshal(j.Scope, &scope) != nil {
		return domain.ErrDenied
	}
	if err = AuthorizeGeneration(tx, scope); err != nil {
		return err
	}
	for project, revision := range j.Permissions {
		current, err := tx.Scope(project)
		if err != nil {
			return err
		}
		if current.Project.PermissionsRevision != revision {
			return domain.ErrDenied
		}
	}
	return GuardGenerationLinkAuthority(tx, g, scope)
}

// Automatic limits apply only to scan-owned children. Ordinary owner generation
// has no inherited automatic run clock or newly imposed product attempt quota.
func GuardScanGeneration(tx WriteTx, link domain.GenerationLink, scope domain.ProviderScope, excludeAttempt string, admission bool) error {
	return guardScanGeneration(tx, link, scope, excludeAttempt, admission, false, false)
}

func guardScanGeneration(tx WriteTx, link domain.GenerationLink, scope domain.ProviderScope, excludeAttempt string, admission, queuedContinuation, reconciling bool) error {
	run, err := tx.ScanRun(link.ScanJobID)
	if err != nil {
		return err
	}
	parent, err := tx.Job(run.JobID)
	if err != nil {
		return err
	}
	if reconciling {
		if parent.CancelRequested || (parent.State != "running" && parent.State != "queued" && parent.State != "interrupted" && parent.State != "paused" && parent.State != "reconciling") {
			return domain.ErrStaleWorker
		}
	} else if (parent.State != "running" && !(queuedContinuation && parent.State == "queued")) || parent.CancelRequested {
		return domain.ErrStaleWorker
	}
	if scope.PrincipalID != run.PrincipalID {
		return domain.ErrDenied
	}
	if run.EffectivePolicy.ContentGeneration != "draft" {
		return domain.ErrDenied
	}
	cfg, err := tx.Configuration()
	if err != nil {
		return err
	}
	var policy struct {
		Maintenance struct {
			ContentGeneration string `json:"content_generation"`
			MaxAttempts       int    `json:"max_provider_attempts_per_run"`
			MaxSeconds        int    `json:"max_run_seconds"`
			Concurrency       int    `json:"max_concurrent_ai_jobs"`
		} `json:"maintenance"`
		Projects map[string]struct {
			Maintenance *struct {
				ContentGeneration *string `json:"content_generation"`
				MaxAttempts       *int    `json:"max_provider_attempts_per_run"`
				MaxSeconds        *int    `json:"max_run_seconds"`
				Concurrency       *int    `json:"max_concurrent_ai_jobs"`
			} `json:"maintenance"`
		} `json:"projects"`
	}
	if json.Unmarshal(cfg.Value, &policy) != nil {
		if reconciling {
			return domain.ErrContentIntegrity
		}
		return domain.ErrDenied
	}
	extraProjects := make([]string, 0, len(link.Permissions))
	for pid := range link.Permissions {
		extraProjects = append(extraProjects, pid)
	}
	var capturedProjects []string
	if IsScheduledScanOrigin(run) {
		capturedProjects, err = CapturedScanProjectIDs(tx, run, extraProjects...)
		if err != nil {
			return err
		}
	} else {
		capturedProjects, err = CapturedScanProjectIDs(tx, run)
		if err != nil {
			return err
		}
		if len(extraProjects) > 0 {
			seen := make(map[string]bool, len(capturedProjects)+len(extraProjects))
			for _, p := range capturedProjects {
				seen[p] = true
			}
			for _, p := range extraProjects {
				if p != "" && !seen[p] {
					seen[p] = true
					capturedProjects = append(capturedProjects, p)
				}
			}
		}
	}
	for _, id := range capturedProjects {
		pPol, pErr := ResolveCurrentScanPolicy(cfg, run.EffectivePolicy, id)
		if pErr != nil || pPol.ContentGeneration != "draft" {
			return domain.ErrDenied
		}
	}
	concurrency, maxAttempts, maxSeconds, err := EffectiveScanNumericBounds(tx, run, extraProjects...)
	if err != nil {
		return err
	}
	var stopFenced bool
	if IsScheduledScanOrigin(run) {
		var stopErr error
		stopFenced, stopErr = IsScanStopFenced(tx, run.JobID)
		if stopErr != nil {
			return stopErr
		}
	}
	elapsed := FoldScanElapsedMs(run.ElapsedMs, run.StartedAt, time.Now().UTC())
	if IsScanRunSecondsExhausted(elapsed, maxSeconds) || IsScanDeadlineFenced(run) || stopFenced {
		return domain.ErrDenied
	}
	if reconciling || (!admission && excludeAttempt == "") {
		return nil
	}
	if maxAttempts > 0 && !admission {
		return GuardScanAttemptBudget(tx, run.JobID, link.JobID, excludeAttempt, maxAttempts)
	}
	if maxAttempts > 0 {
		_, _, canSend, _, err := ScanAttemptBudgetStatus(tx, run.JobID, link.JobID, excludeAttempt, maxAttempts)
		if err != nil {
			return err
		}
		if !canSend {
			return domain.ErrDenied
		}
	}
	if admission && concurrency > 0 {
		jobs, err := ScanProviderChildren(tx, run.JobID)
		if err != nil {
			return err
		}
		active := 0
		for _, job := range jobs {
			if job.ParentID != run.JobID || (job.Kind != "generation" && job.Kind != "maintenance") || job.ID == link.JobID || job.CancelRequested {
				continue
			}
			if job.State == "queued" || job.State == "running" || (job.State == "paused" && job.Error == "source_capture_pending") {
				active++
			}
		}
		if active >= concurrency {
			return domain.ErrDenied
		}
	}
	return nil
}

// PendingScanGenerationAttempts accounts for already admitted automatic draft
// reservations before a maintenance producer consumes another run allowance.
// It is not an observed attempt count and is never exposed as provider usage.
func PendingScanGenerationAttempts(tx WriteTx, scan string) (int, error) {
	count := 0
	after := ""
	for {
		links, err := tx.GenerationLinks(scan, after, 256)
		if err != nil {
			return 0, err
		}
		for _, link := range links {
			after = link.DraftID
			if link.AdmissionKind != "scan_policy" {
				continue
			}
			job, err := tx.Job(link.JobID)
			if err != nil {
				return 0, err
			}
			if job.CancelRequested || job.State == "completed" || job.State == "failed" || job.State == "cancelled" {
				continue
			}
			isPendingState := job.State == "queued" || job.State == "running" || (job.State == "paused" && job.Error == "source_capture_pending")
			if !isPendingState {
				continue
			}
			activeSent, savedCont, err := ScanChildAttemptStatus(tx, job)
			if err != nil {
				return 0, err
			}
			if !activeSent && !savedCont {
				count++
			}
		}
		if len(links) < 256 {
			return count, nil
		}
	}
}
