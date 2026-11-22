package scan

import (
	"context"
	"errors"
	"time"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func hasUnreadyStage1UnitsOnly(tx app.WriteTx, scanJobID string) (bool, error) {
	afterOrd := 0
	totalSemanticUnits := 0
	for {
		items, err := tx.JobItems(scanJobID, afterOrd, 256)
		if err != nil {
			return false, err
		}
		if len(items) == 0 {
			break
		}
		for _, it := range items {
			afterOrd = it.Ordinal
			if it.UnitKind == "page" || it.UnitKind == "region" {
				totalSemanticUnits++
				if it.State == "completed" || isStructuralReadyItem(it) {
					return false, nil
				}
			}
		}
		if len(items) < 256 {
			break
		}
	}
	return totalSemanticUnits > 0, nil
}

func hasPriorScanPolicyLink(tx app.WriteTx, scanJobID, findingID string) (bool, error) {
	after := ""
	for {
		links, err := tx.GenerationLinks(scanJobID, after, 256)
		if err != nil {
			return false, err
		}
		for _, l := range links {
			after = l.DraftID
			if l.FindingID == findingID && l.AdmissionKind == "scan_policy" {
				return true, nil
			}
		}
		if len(links) < 256 {
			return false, nil
		}
	}
}

// policyDraftCandidate uses the existing captured scan policy and current
// narrowing. It never interprets a read-project union as mutation authority.
func policyDraftCandidate(tx app.WriteTx, w *Worker, run *domain.ScanRun) (domain.Finding, bool, error) {
	if run.EffectivePolicy.ContentGeneration != "draft" {
		return domain.Finding{}, false, nil
	}
	cfg, err := tx.Configuration()
	if err != nil {
		return domain.Finding{}, false, err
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
				fenced, fErr := app.IsFindingAutoDraftFenced(tx, f)
				if fErr != nil {
					return domain.Finding{}, false, fErr
				}
				if fenced {
					continue
				}
				priorLink, lErr := hasPriorScanPolicyLink(tx, run.JobID, f.ID)
				if lErr != nil {
					return domain.Finding{}, false, lErr
				}
				if priorLink {
					continue
				}
				pPol, pErr := app.ResolveCurrentScanPolicy(cfg, run.EffectivePolicy, f.ProjectID)
				if pErr != nil {
					return domain.Finding{}, false, pErr
				}
				if pPol.ContentGeneration != "draft" {
					shouldFence := f.Reason != ""
					if !shouldFence {
						unreadyStage1Only, sErr := hasUnreadyStage1UnitsOnly(tx, run.JobID)
						if sErr != nil {
							return domain.Finding{}, false, sErr
						}
						shouldFence = !unreadyStage1Only
					}
					if shouldFence {
						if err := app.FenceFindingAutoDraft(tx, f.ID, "content_generation_policy_narrowed", cfg.Revision); err != nil {
							return domain.Finding{}, false, err
						}
						app.RecordScanPolicyAudit(tx, run, "content_generation_policy_narrowed", f.ProjectID)
						if w != nil {
							run.UpdatedAt = w.now().Format(time.RFC3339Nano)
						}
						if err := tx.UpdateScanRun(*run); err != nil {
							return domain.Finding{}, false, err
						}
					}
					continue
				}
				if cfg.Revision != run.ConfigRevision {
					app.RecordScanPolicyAudit(tx, run, "policy_draft_evaluated", f.ProjectID)
					if w != nil {
						run.UpdatedAt = w.now().Format(time.RFC3339Nano)
					}
					if err := tx.UpdateScanRun(*run); err != nil {
						return domain.Finding{}, false, err
					}
				}
				return f, true, nil
			}
		}
		if len(rows) < 256 {
			return domain.Finding{}, false, nil
		}
	}
}

func scanProviderStopReason(reason string) bool {
	switch reason {
	case "quota_exhausted", "provider_budget_exhausted", "usage_not_allowed", "provider_attempt_budget_exhausted":
		return true
	}
	return false
}

func findingHasExplicitOwnerDecision(tx app.WriteTx, f domain.Finding) (bool, error) {
	if (f.DecidedBy != nil && *f.DecidedBy != "") || f.Status == "rejected" || f.Status == "undone" {
		return true, nil
	}
	b, ok, err := tx.FindingDecisionBasis(f.ID)
	if err != nil {
		return false, err
	}
	if !ok || b.Key == "" {
		return false, nil
	}
	d, found, err := tx.FindingDecision(b.Key)
	if err != nil {
		return false, err
	}
	if !found {
		return false, nil
	}
	if d.Revision != b.OwnerRevision || d.Action == "reject" || d.Action == "undo" {
		return true, nil
	}
	return false, nil
}

func settleLocalNarrowedOrRevokedDraftChild(tx app.WriteTx, w *Worker, run *domain.ScanRun, link domain.GenerationLink, child domain.Job, nowStr string) (bool, error) {
	cfg, err := tx.Configuration()
	if err != nil {
		return false, err
	}
	f, fErr := tx.Finding(link.FindingID)
	if fErr != nil && !errors.Is(fErr, domain.ErrNotFound) {
		return false, fErr
	}
	d, dErr := tx.Draft(link.DraftID)
	if dErr != nil && !errors.Is(dErr, domain.ErrNotFound) {
		return false, dErr
	}
	projID := ""
	if fErr == nil && f.ProjectID != "" {
		projID = f.ProjectID
	} else if dErr == nil && d.ProjectID != "" {
		projID = d.ProjectID
	}
	settleReason := "authority_revoked"
	findingStatus := "blocked"
	if fErr == nil && f.DocumentID != nil && *f.DocumentID != "" {
		doc, docErr := tx.Document(*f.DocumentID)
		if docErr != nil && !errors.Is(docErr, domain.ErrNotFound) {
			return false, docErr
		}
		if errors.Is(docErr, domain.ErrNotFound) || (docErr == nil && doc.Lifecycle == "purged") {
			settleReason = "document_purged"
			findingStatus = "stale"
		} else if docErr == nil && doc.Lifecycle == "trash" {
			settleReason = "document_trashed"
			findingStatus = "stale"
		} else if docErr == nil && f.Kind == "new_version_proposal" && f.VersionID != nil && doc.LatestVersionID != *f.VersionID {
			settleReason = "target_superseded"
			findingStatus = "stale"
		}
	}
	if settleReason == "authority_revoked" && child.Error == "VERSION_CONFLICT" {
		settleReason = "target_superseded"
		findingStatus = "stale"
	}
	if settleReason == "authority_revoked" && projID != "" {
		pPol, pErr := app.ResolveCurrentScanPolicy(cfg, run.EffectivePolicy, projID)
		if pErr != nil {
			return false, pErr
		}
		if pPol.ContentGeneration != "draft" {
			settleReason = "policy_narrowed"
			if pPol.ContentGeneration == "propose" {
				findingStatus = "proposed"
			} else {
				findingStatus = "blocked"
			}
		}
	}
	if child.ProviderAttempts == nil || child.ProviderAttempts.Unknown == 0 {
		if err := w.cancelSingleRepairChild(tx, child.ID, settleReason, nowStr); err != nil {
			return false, err
		}
	}
	if dErr == nil && link.AdmissionKind == "scan_policy" && d.Origin == "" && d.ContentOrigin == "" && d.PublishedVersionID == "" && (d.State == "preparing" || d.State == "ready") {
		prevRev := d.Revision
		d.State = "failed"
		d.FailureReason = settleReason
		d.Revision++
		if err := tx.UpdateDraft(d, prevRev); err != nil {
			return false, err
		}
	}
	if fErr == nil {
		if settleReason == "policy_narrowed" {
			if err := app.FenceFindingAutoDraft(tx, f.ID, settleReason, cfg.Revision); err != nil {
				return false, err
			}
		}
		ownerDecided, oErr := findingHasExplicitOwnerDecision(tx, f)
		if oErr != nil {
			return false, oErr
		}
		if !ownerDecided && (f.Status == "proposed" || (f.Status == "applied" && f.Reason == "draft_admitted")) {
			f.Status = findingStatus
			f.ApprovalRequired = findingStatus == "proposed" || findingStatus == "blocked"
			f.Reason = settleReason
			f.AppliedRef = nil
			f.UpdatedAt = nowStr
			prev := f.Revision
			f.Revision++
			if err := tx.ReviseFinding(f, prev); err != nil {
				return false, err
			}
		}
	}
	app.RecordScanPolicyAudit(tx, run, settleReason, projID)
	run.UpdatedAt = nowStr
	if err := tx.UpdateScanRun(*run); err != nil {
		return false, err
	}
	return true, nil
}

func policyDraftChildren(tx app.WriteTx, w *Worker, run *domain.ScanRun) (active, paused bool, pauseReason string, err error) {
	after := ""
	nowStr := w.now().Format(time.RFC3339Nano)
	for {
		links, e := tx.GenerationLinks(run.JobID, after, 256)
		if e != nil {
			return false, false, "", e
		}
		for _, link := range links {
			after = link.DraftID
			if link.AdmissionKind != "scan_policy" {
				continue
			}
			child, e := tx.Job(link.JobID)
			if e != nil {
				return false, false, "", e
			}
			switch child.State {
			case "queued", "running", "interrupted", "reconciling", "cancelling":
				active = true
			case "paused":
				hasUnknown := child.ProviderAttempts != nil && child.ProviderAttempts.Unknown > 0
				hasSaved := child.ProviderAttempts != nil && child.ProviderAttempts.LatestState == "result_saved"
				if child.CancelRequested {
					if _, sErr := settleLocalNarrowedOrRevokedDraftChild(tx, w, run, link, child, nowStr); sErr != nil {
						return false, false, "", sErr
					}
					continue
				}
				if !hasUnknown && (child.Error == "authority_reconciliation_required" || child.Error == "dispatch_not_authorized" || child.Error == "captured_input_unavailable" || child.Error == "captured_input_invalid" || child.Error == "VERSION_CONFLICT") {
					if _, sErr := settleLocalNarrowedOrRevokedDraftChild(tx, w, run, link, child, nowStr); sErr != nil {
						return false, false, "", sErr
					}
					continue
				}
				hasUnresolved := hasUnknown || hasSaved
				if !hasUnresolved && (scanProviderStopReason(child.Error)) {
					stopReason := child.Error
					if err := w.cancelSingleRepairChild(tx, child.ID, stopReason, nowStr); err != nil {
						return false, false, "", err
					}
					f, fe := tx.Finding(link.FindingID)
					if fe != nil && !errors.Is(fe, domain.ErrNotFound) {
						return false, false, "", fe
					}
					if fe == nil && f.Status == "proposed" {
						ownerDecided, oErr := findingHasExplicitOwnerDecision(tx, f)
						if oErr != nil {
							return false, false, "", oErr
						}
						if !ownerDecided {
							f.Status, f.Reason, f.UpdatedAt = "blocked", stopReason, nowStr
							prev := f.Revision
							f.Revision++
							if err := tx.ReviseFinding(f, prev); err != nil {
								return false, false, "", err
							}
						}
					}
					run.Report.Semantic.Reason = stopReason
					run.Report.Semantic.Status = "unable_to_verify"
					run.UpdatedAt = nowStr
					if err := tx.UpdateScanRun(*run); err != nil {
						return false, false, "", err
					}
					continue
				}
				active, paused = true, true
				if pauseReason == "" {
					if child.Error == "auth_required" || child.Error == "provider_rate_limited" || child.Error == "outcome_unknown" || child.Error == "saved_result_requires_continuation" {
						pauseReason = child.Error
					} else {
						pauseReason = "child_requires_owner_resume"
					}
				}
			case "failed", "cancelled":
				if child.State == "cancelled" {
					f, fe := tx.Finding(link.FindingID)
					if fe != nil && !errors.Is(fe, domain.ErrNotFound) {
						return false, false, "", fe
					}
					if fe == nil && f.Status == "applied" && f.Reason == "draft_admitted" && f.DecidedBy == nil {
						if _, sErr := settleLocalNarrowedOrRevokedDraftChild(tx, w, run, link, child, nowStr); sErr != nil {
							return false, false, "", sErr
						}
					}
				}
				if scanProviderStopReason(child.Error) {
					f, fe := tx.Finding(link.FindingID)
					if fe != nil && !errors.Is(fe, domain.ErrNotFound) {
						return false, false, "", fe
					}
					if fe == nil && f.Status == "proposed" {
						ownerDecided, oErr := findingHasExplicitOwnerDecision(tx, f)
						if oErr != nil {
							return false, false, "", oErr
						}
						if !ownerDecided {
							f.Status, f.Reason, f.UpdatedAt = "blocked", child.Error, nowStr
							prev := f.Revision
							f.Revision++
							if err := tx.ReviseFinding(f, prev); err != nil {
								return false, false, "", err
							}
						}
					}
					run.Report.Semantic.Reason = child.Error
					run.Report.Semantic.Status = "unable_to_verify"
					run.UpdatedAt = nowStr
					if err := tx.UpdateScanRun(*run); err != nil {
						return false, false, "", err
					}
				}
			}
		}
		if len(links) < 256 {
			return active, paused, pauseReason, nil
		}
	}
}

// Called outside the writer. Admission is a short atomic transaction in the
// shared generation service; execution belongs to the existing dispatcher.
func (w *Worker) processPolicyDrafts(ctx context.Context, j domain.Job) (bool, error) {
	var candidate domain.Finding
	var found, active, paused, saturated bool
	var stopBlockReason string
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
		var pauseReason string
		active, paused, pauseReason, err = policyDraftChildren(tx, w, &run)
		if err != nil {
			return err
		}
		if paused {
			if pauseReason == "" {
				pauseReason = "child_requires_owner_resume"
			}
			return tx.PauseProviderJob(j.ID, pauseReason)
		}
		candidate, found, err = policyDraftCandidate(tx, w, &run)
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
		maxAttempts := StricterPositiveInt(run.EffectivePolicy.MaxProviderAttemptsPerRun, policy.MaxProviderAttemptsPerRun)
		jobs, err := app.ScanProviderChildren(tx, run.JobID)
		if err != nil {
			return err
		}
		count := 0
		for _, child := range jobs {
			if child.ParentID == run.JobID && (child.Kind == "generation" || child.Kind == "maintenance") && !child.CancelRequested && (child.State == "queued" || child.State == "running" || child.State == "interrupted" || child.State == "paused") {
				count++
			}
		}
		saturated = limit > 0 && count >= limit
		if found {
			if scanProviderStopReason(run.Report.Semantic.Reason) {
				stopBlockReason = run.Report.Semantic.Reason
				return nil
			}
			_, _, canAdmit, exhausted, bErr := app.ScanAttemptBudgetStatus(tx, run.JobID, "", "", maxAttempts)
			if bErr != nil {
				return bErr
			}
			if maxAttempts > 0 && !canAdmit {
				if !exhausted {
					saturated = true
					return nil
				}
				run.Report.BudgetExhausted = true
				run.Report.Semantic.Reason = "provider_attempt_budget_exhausted"
				run.UpdatedAt = w.now().Format(time.RFC3339Nano)
				if err := tx.UpdateScanRun(run); err != nil {
					return err
				}
				stopBlockReason = "provider_attempt_budget_exhausted"
			}
		}
		return nil
	})
	if err != nil || paused {
		return paused, err
	}
	if stopBlockReason != "" && found {
		return true, w.Store.Write(ctx, func(tx app.WriteTx) error {
			f, e := tx.Finding(candidate.ID)
			if e != nil {
				return e
			}
			if f.Status != "proposed" || f.Revision != candidate.Revision {
				return nil
			}
			f.Status, f.Reason, f.UpdatedAt = "blocked", stopBlockReason, w.now().Format(time.RFC3339Nano)
			previous := f.Revision
			f.Revision++
			return tx.ReviseFinding(f, previous)
		})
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
		var policyDenied *app.AutoDraftPolicyDeniedError
		if errors.As(err, &policyDenied) {
			return false, w.Store.Write(ctx, func(tx app.WriteTx) error {
				f, e := tx.Finding(candidate.ID)
				if e != nil {
					return e
				}
				if f.Status != "proposed" || f.Revision != candidate.Revision {
					return nil
				}
				fencedRev := policyDenied.ConfigRevision
				if fencedRev == 0 {
					if cfg, cErr := tx.Configuration(); cErr == nil {
						fencedRev = cfg.Revision
					}
				}
				if err := app.FenceFindingAutoDraft(tx, f.ID, "content_generation_policy_narrowed", fencedRev); err != nil {
					return err
				}
				run, rErr := tx.ScanRun(j.ID)
				if rErr != nil {
					return rErr
				}
				app.RecordScanPolicyRejectedObservation(tx, &run, "content_generation_policy_narrowed", fencedRev, policyDenied.EffectiveMode, f.ProjectID)
				run.UpdatedAt = w.now().Format(time.RFC3339Nano)
				return tx.UpdateScanRun(run)
			})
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
	active, _, _, err := policyDraftChildren(tx, w, &run)
	if err != nil || active {
		return active, err
	}
	_, found, err := policyDraftCandidate(tx, w, &run)
	return found, err
}
