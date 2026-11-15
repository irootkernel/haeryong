package storage

import (
	"encoding/json"
	"time"

	"haeryong.local/haeryong/internal/domain"
)

// GuardGenerationLink retains the exact finding's authority during detached
// work. Owner choices are narrow semantic-key generations, not a global epoch.
func GuardGenerationLink(tx WriteTx, g domain.GenerationIntent, scope domain.ProviderScope) error {
	return guardGenerationLink(tx, g, scope, false)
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
	return guardGenerationLink(tx, g, scope, true)
}

func guardGenerationLink(tx WriteTx, g domain.GenerationIntent, scope domain.ProviderScope, queuedContinuation bool) error {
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
		return guardScanGeneration(tx, l, scope, "", false, queuedContinuation)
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
	return guardScanGeneration(tx, link, scope, excludeAttempt, admission, false)
}

func guardScanGeneration(tx WriteTx, link domain.GenerationLink, scope domain.ProviderScope, excludeAttempt string, admission, queuedContinuation bool) error {
	run, err := tx.ScanRun(link.ScanJobID)
	if err != nil {
		return err
	}
	parent, err := tx.Job(run.JobID)
	if err != nil {
		return err
	}
	if (parent.State != "running" && !(queuedContinuation && parent.State == "queued")) || parent.CancelRequested {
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
		return domain.ErrDenied
	}
	minimum := func(a, b int) int {
		if b > 0 && (a <= 0 || b < a) {
			return b
		}
		return a
	}
	maxAttempts := minimum(run.EffectivePolicy.MaxProviderAttemptsPerRun, policy.Maintenance.MaxAttempts)
	maxSeconds := minimum(run.EffectivePolicy.MaxRunSeconds, policy.Maintenance.MaxSeconds)
	concurrency := minimum(run.EffectivePolicy.MaxConcurrentAIJobs, policy.Maintenance.Concurrency)
	if policy.Maintenance.ContentGeneration != "draft" {
		return domain.ErrDenied
	}
	for _, id := range run.RequestedScope.ProjectIDs {
		if p, ok := policy.Projects[id]; ok && p.Maintenance != nil {
			if p.Maintenance.ContentGeneration != nil && *p.Maintenance.ContentGeneration != "draft" {
				return domain.ErrDenied
			}
			if p.Maintenance.MaxAttempts != nil {
				maxAttempts = minimum(maxAttempts, *p.Maintenance.MaxAttempts)
			}
			if p.Maintenance.MaxSeconds != nil {
				maxSeconds = minimum(maxSeconds, *p.Maintenance.MaxSeconds)
			}
			if p.Maintenance.Concurrency != nil {
				concurrency = minimum(concurrency, *p.Maintenance.Concurrency)
			}
		}
	}
	elapsed := run.ElapsedMs
	if run.StartedAt != nil {
		if started, e := time.Parse(time.RFC3339Nano, *run.StartedAt); e == nil {
			if delta := time.Since(started).Milliseconds(); delta > 0 {
				elapsed += delta
			}
		}
	}
	if maxSeconds > 0 && elapsed >= int64(maxSeconds)*1000 {
		return domain.ErrDenied
	}
	if !admission && excludeAttempt == "" {
		return nil
	}
	count, err := tx.ScanProviderAttemptCount(run.JobID, excludeAttempt)
	if err != nil {
		return err
	}
	jobs, err := ScanProviderChildren(tx, run.JobID)
	if err != nil {
		return err
	}
	active := 0
	for _, job := range jobs {
		if job.ParentID != run.JobID || (job.Kind != "generation" && job.Kind != "maintenance") || job.ID == link.JobID {
			continue
		}
		if job.State == "queued" || job.State == "running" || job.State == "paused" || job.State == "interrupted" {
			active++
			attempts, e := tx.ProviderAttempts(job.ID)
			if e != nil {
				return e
			}
			if len(attempts) == 0 {
				count++
			}
		}
	}
	if maxAttempts > 0 && count >= maxAttempts {
		return domain.ErrDenied
	}
	if concurrency > 0 && active >= concurrency {
		return domain.ErrDenied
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
			attempts, err := tx.ProviderAttempts(job.ID)
			if err != nil {
				return 0, err
			}
			if len(attempts) == 0 {
				count++
			}
		}
		if len(links) < 256 {
			return count, nil
		}
	}
}
