package manager

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/scan"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type ProposeLifecycleArgs struct {
	DocumentID          string                   `json:"document_id"`
	VersionID           string                   `json:"version_id"`
	Operation           string                   `json:"operation"`
	ReasonClass         string                   `json:"reason_class"`
	ReplacingDocumentID *string                  `json:"replacing_document_id,omitempty"`
	Rationale           string                   `json:"rationale"`
	Uncertainty         string                   `json:"uncertainty,omitempty"`
	Evidence            []domain.FindingEvidence `json:"evidence"`
}

func effectivePolicyForTx(tx app.WriteTx, scanJobID string, cfg domain.Configuration, projectIDs []string) (domain.ScanPolicySnapshot, error) {
	if scanJobID != "" {
		if run, err := tx.ScanRun(scanJobID); err == nil {
			return app.ResolveCurrentScanPolicy(cfg, run.EffectivePolicy, projectIDs...)
		}
	}
	return scan.ResolveEffectivePolicy(cfg, projectIDs, "")
}

func stampAttemptFacts(propMap map[string]any, facts domain.ManagerAttemptFacts) {
	if facts.AttemptID != "" || facts.WebSearchRecorded || facts.EndedWithoutOutput {
		propMap["attempt_facts"] = facts
	}
}

func lifecycleDigestItems(items []domain.LifecycleItem) string {
	filtered := make([]domain.LifecycleItem, 0, len(items))
	for _, i := range items {
		if i.Kind != "reading_position" && i.Kind != "page_position" && i.Kind != "reader_preference" {
			filtered = append(filtered, i)
		}
	}
	raw, _ := json.Marshal(filtered)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func summarizeLifecycleImpact(items []domain.LifecycleItem) (map[string]int, int) {
	counts := map[string]int{}
	incoming := 0
	for _, item := range items {
		counts[item.Kind]++
		if item.Kind == "incoming" {
			incoming++
		}
	}
	return counts, incoming
}

func commitLifecycleViaPlanTx(tx app.WriteTx, ownerID, docID, operation, origin, nowStr string, cfgRev int64, expectedDocRev int64, expectedImpactDigest string) (domain.LifecyclePlan, domain.LifecycleResult, error) {
	d, err := tx.LifecycleDocument(docID)
	if err != nil {
		return domain.LifecyclePlan{}, domain.LifecycleResult{}, err
	}
	if expectedDocRev > 0 && d.Revision != expectedDocRev {
		return domain.LifecyclePlan{}, domain.LifecycleResult{}, domain.ErrManagerStaleBase
	}
	prev := ""
	if d.PreviousLifecycle != nil {
		prev = *d.PreviousLifecycle
	}
	next, err := query.LifecycleNext(d.Lifecycle, prev, operation)
	if err != nil {
		return domain.LifecyclePlan{}, domain.LifecycleResult{}, domain.ErrTransition
	}
	sc, err := tx.Scope(d.ProjectID)
	if err != nil {
		return domain.LifecyclePlan{}, domain.LifecycleResult{}, err
	}
	items, err := tx.LifecycleImpact(docID)
	if err != nil {
		return domain.LifecyclePlan{}, domain.LifecycleResult{}, err
	}
	impactDigest := lifecycleDigestItems(items)
	if expectedImpactDigest != "" && impactDigest != expectedImpactDigest {
		return domain.LifecyclePlan{}, domain.LifecycleResult{}, domain.ErrPrecondition
	}
	impactCounts, _ := summarizeLifecycleImpact(items)
	planID, err := service.NewID()
	if err != nil {
		return domain.LifecyclePlan{}, domain.LifecycleResult{}, err
	}
	plan := domain.LifecyclePlan{
		ID:                  planID,
		OwnerID:             ownerID,
		DocumentID:          docID,
		Operation:           operation,
		State:               "open",
		From:                d.Lifecycle,
		To:                  next,
		ExpectedRevision:    d.Revision,
		ConfigRevision:      cfgRev,
		PermissionsRevision: sc.Project.PermissionsRevision,
		ExpiresAt:           time.Now().UTC().Add(15 * time.Minute).Format(time.RFC3339Nano),
		Impact:              impactCounts,
		Digest:              impactDigest,
		Origin:              origin,
	}
	if err := tx.PutLifecyclePlan(plan, items); err != nil {
		return domain.LifecyclePlan{}, domain.LifecycleResult{}, err
	}
	result := domain.LifecycleResult{
		OperationID:       planID,
		PlanID:            planID,
		DocumentID:        docID,
		Lifecycle:         next,
		PreviousLifecycle: d.PreviousLifecycle,
		TrashedAt:         d.TrashedAt,
		Revision:          d.Revision,
		Changed:           next != d.Lifecycle,
	}
	if result.Changed {
		result.Revision++
		if next == "trash" {
			stamp := nowStr
			previous := d.Lifecycle
			result.PreviousLifecycle = &previous
			result.TrashedAt = &stamp
		} else {
			result.PreviousLifecycle = nil
			result.TrashedAt = nil
		}
	}
	if err := tx.CommitLifecycle(plan, result, ownerID); err != nil {
		return domain.LifecyclePlan{}, domain.LifecycleResult{}, err
	}
	plan.State = "committed"
	plan.Result = &result
	return plan, result, nil
}

// ProposeLifecycle records an Archive or Trash lifecycle proposal finding under
// the current policy categories and attempt safety guards.
// Trash is never auto-applied under any configuration.
func (s *Service) ProposeLifecycle(ctx context.Context, cred domain.ManagerCredential, args ProposeLifecycleArgs) (domain.Finding, error) {
	return s.proposeLifecycleWithAudit(ctx, cred, args, nil)
}

func (s *Service) proposeLifecycleWithAudit(ctx context.Context, cred domain.ManagerCredential, args ProposeLifecycleArgs, audit func(app.WriteTx) error) (domain.Finding, error) {
	var zero domain.Finding
	if args.DocumentID == "" || args.VersionID == "" ||
		!domain.ValidLifecycleProposalOperation(args.Operation) ||
		!domain.ValidLifecycleReasonClass(args.ReasonClass) ||
		strings.TrimSpace(args.Rationale) == "" || len(args.Evidence) == 0 {
		return zero, domain.ErrInvalidTarget
	}
	if args.ReplacingDocumentID != nil {
		trimmed := strings.TrimSpace(*args.ReplacingDocumentID)
		if trimmed == "" || trimmed == args.DocumentID {
			return zero, domain.ErrInvalidTarget
		}
		args.ReplacingDocumentID = &trimmed
	}
	if args.Uncertainty == "" {
		args.Uncertainty = "low"
	}
	var out domain.Finding
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		if err := checkManagerJobNotCancelled(tx, cred); err != nil {
			return err
		}
		v, d, err := checkVisibleVersion(tx, args.VersionID)
		if err != nil || d.ID != args.DocumentID {
			if err == nil {
				return domain.ErrInvalidTarget
			}
			return err
		}
		if args.ReplacingDocumentID != nil {
			if _, err := checkVisibleDocument(tx, *args.ReplacingDocumentID); err != nil {
				return domain.ErrInvalidTarget
			}
		}
		evProjects, err := validateProposalEvidence(tx, args.Evidence)
		if err != nil {
			return err
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var runPtr *domain.ScanRun
		if cred.ScanJobID != nil && *cred.ScanJobID != "" {
			if r, rErr := tx.ScanRun(*cred.ScanJobID); rErr == nil {
				runPtr = &r
			}
		}
		scanJobID := ""
		if runPtr != nil {
			scanJobID = runPtr.JobID
		}
		policy, err := effectivePolicyForTx(tx, scanJobID, cfg, []string{d.ProjectID})
		if err != nil {
			return err
		}
		// Enforce category policy at action time.
		var mode string
		if args.Operation == "archive" {
			mode = policy.AutoApply.ArchiveProposal
		} else {
			mode = policy.AutoApply.TrashProposal
			// Hard invariant: Trash can never be auto-applied.
			if mode == "auto" {
				mode = "propose"
			}
		}
		if mode == "disabled" {
			return fmt.Errorf("%w: lifecycle %s policy is disabled", domain.ErrDenied, args.Operation)
		}
		scanJobID, _, perms, err := s.ensureAttemptScanRun(tx, cred, cfg, append([]string{d.ProjectID}, evProjects...))
		if err != nil {
			return err
		}
		if run, rErr := tx.ScanRun(scanJobID); rErr == nil {
			runPtr = &run
		}
		facts := loadAttemptFactsTx(tx, cred.AttemptID, runPtr)
		fid, err := service.NewID()
		if err != nil {
			return err
		}
		evRaw, _ := json.Marshal(args.Evidence)
		propMap := map[string]any{
			"origin_unit": map[string]any{
				"project_id":  d.ProjectID,
				"document_id": d.ID,
				"version_id":  v.ID,
			},
			"operation":    args.Operation,
			"reason_class": args.ReasonClass,
		}
		if args.ReplacingDocumentID != nil {
			propMap["replacing_document_id"] = *args.ReplacingDocumentID
		}
		stampAttemptFacts(propMap, facts)
		propRaw, _ := json.Marshal(propMap)
		now := s.now()
		docID, verID := d.ID, v.ID

		status := "proposed"
		approvalReq := true
		reason := ""
		// Default: proposal intake always stays proposed; settlement checks safety facts and policy.
		if facts.EndedWithoutOutput {
			status = "blocked"
			approvalReq = true
			reason = "attempt_no_final_output"
		} else if facts.WebSearchRecorded {
			status = "proposed"
			approvalReq = true
			reason = "web_search_recorded"
		}

		f := domain.Finding{
			ID:                     fid,
			JobID:                  scanJobID,
			Kind:                   "lifecycle_proposal",
			Origin:                 "ai",
			ProjectID:              d.ProjectID,
			DocumentID:             &docID,
			VersionID:              &verID,
			Evidence:               evRaw,
			EvidenceFingerprint:    domain.ManagementDigest([]any{"lifecycle_proposal", docID, verID, args.Operation, args.ReasonClass, args.ReplacingDocumentID, args.Evidence}),
			Rationale:              args.Rationale,
			Uncertainty:            args.Uncertainty,
			CapturedConfigRevision: cfg.Revision,
			PermissionsRevision:    perms[d.ProjectID],
			Proposal:               propRaw,
			Status:                 status,
			ApprovalRequired:       approvalReq,
			Reason:                 reason,
			AppliedRef:             json.RawMessage("null"),
			Revision:               1,
			CreatedAt:              now,
			UpdatedAt:              now,
		}
		// H1: ALWAYS record findings as proposed at intake; auto-apply and auto-draft
		// are deferred until SettleAttemptFindings verifies has_final_output && !web_search_recorded.
		if _, err := scan.RecordProposalFindingMode(tx, &f, "propose", cfg.Revision, now); err != nil {
			return err
		}

		if audit != nil {
			if err := audit(tx); err != nil {
				return err
			}
		}
		f.ETag = domain.FindingETag(f)
		out = f
		return nil
	})
	return out, err
}

func findingSuppressedByOwnerTx(tx app.WriteTx, f domain.Finding) bool {
	if f.Reason == "owner_decision_requires_approval" || f.Reason == "owner_decision_suppressed" || f.Reason == "owner_decision_changed" {
		return true
	}
	b, ok, err := tx.FindingDecisionBasis(f.ID)
	if err != nil || !ok {
		return false
	}
	d, found, err := tx.FindingDecision(b.Key)
	if err != nil || !found {
		return false
	}
	return d.Action == "reject" || d.Action == "undo"
}

func checkAutoApplyFreshnessTx(tx app.WriteTx, f domain.Finding, run *domain.ScanRun) string {
	if f.VersionID == nil || *f.VersionID == "" {
		return "document_updated"
	}
	v, d, err := checkVisibleVersion(tx, *f.VersionID)
	if err != nil {
		return "document_updated"
	}
	if d.LatestVersionID != v.ID {
		return "document_updated"
	}
	sc, err := tx.Scope(d.ProjectID)
	if err != nil {
		return "source_authority_changed"
	}
	expectedPerm := f.PermissionsRevision
	if run != nil {
		if rp, ok := run.PermissionsRevisions[d.ProjectID]; ok {
			expectedPerm = rp
		}
	}
	if sc.Project.PermissionsRevision != expectedPerm {
		return "source_authority_changed"
	}
	if f.Kind == "related_explanation" {
		var tgt struct {
			TargetVersionID string `json:"target_version_id"`
		}
		if json.Unmarshal(f.Proposal, &tgt) == nil && tgt.TargetVersionID != "" {
			_, td, tErr := checkVisibleVersion(tx, tgt.TargetVersionID)
			if tErr != nil {
				return "document_updated"
			}
			if run != nil {
				if rp, ok := run.PermissionsRevisions[td.ProjectID]; ok {
					if tsc, sErr := tx.Scope(td.ProjectID); sErr != nil || tsc.Project.PermissionsRevision != rp {
						return "source_authority_changed"
					}
				}
			}
		}
	}
	return ""
}

// SettleAttemptFindings evaluates pending proposals for attemptID only after
// server-observed attempt facts are settled. It re-evaluates live policy
// (T-012-04-05), owner-decision suppression (H4), stop fences, and sticky
// attempt safety flags (H1/T-012-04-04) before applying any overlay, Archive,
// or unpublished text-correction draft.
func (s *Service) SettleAttemptFindings(ctx context.Context, attemptID string) (domain.ManagerSettlementResult, error) {
	out := domain.ManagerSettlementResult{AttemptID: attemptID}
	if !domain.ValidManagerAttemptID(attemptID) {
		return out, domain.ErrInvalidTarget
	}
	type pendingDraft struct {
		id   string
		etag string
	}
	var pendingDrafts []pendingDraft

	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		findings, err := tx.ListFindingsByAttempt(attemptID)
		if err != nil {
			return err
		}
		if len(findings) == 0 {
			return nil
		}
		var runPtr *domain.ScanRun
		if cred, cErr := tx.ManagerCredentialByAttempt(attemptID); cErr == nil && cred.ScanJobID != nil && *cred.ScanJobID != "" {
			if r, rErr := tx.ScanRun(*cred.ScanJobID); rErr == nil {
				runPtr = &r
			}
			if err := checkManagerJobNotCancelled(tx, cred); err != nil {
				return err
			}
		} else if r, rErr := tx.ScanRun(findings[0].JobID); rErr == nil {
			runPtr = &r
		}
		facts := loadAttemptFactsTx(tx, attemptID, runPtr)
		now := s.now()

		// Hold findings when attempt ended without final output.
		if facts.EndedWithoutOutput {
			for _, f := range findings {
				if f.Status != "proposed" {
					continue
				}
				prevRev := f.Revision
				f.Status = "blocked"
				f.ApprovalRequired = true
				f.Reason = "attempt_no_final_output"
				f.Revision++
				f.UpdatedAt = now
				if err := tx.ReviseFinding(f, prevRev); err != nil {
					return err
				}
				out.Held++
			}
			return nil
		}

		// Keep findings as proposals when web search was recorded.
		if facts.WebSearchRecorded {
			for _, f := range findings {
				if f.Status != "proposed" {
					continue
				}
				if f.Reason != "web_search_recorded" {
					prevRev := f.Revision
					f.ApprovalRequired = true
					f.Reason = "web_search_recorded"
					f.Revision++
					f.UpdatedAt = now
					if err := tx.ReviseFinding(f, prevRev); err != nil {
						return err
					}
				}
				out.Held++
			}
			return nil
		}

		// Refuse auto-apply while the attempt lacks confirmed final output.
		if !facts.HasFinalOutput {
			for _, f := range findings {
				if f.Status == "proposed" {
					out.Skipped++
				}
			}
			return nil
		}

		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		authState, err := tx.AuthState()
		if err != nil {
			return err
		}
		for _, f := range findings {
			if f.Status != "proposed" {
				continue
			}
			if findingSuppressedByOwnerTx(tx, f) {
				out.Held++
				continue
			}
			projects := []string{f.ProjectID}
			var targetProj struct {
				TargetDocumentID string `json:"target_document_id"`
			}
			if json.Unmarshal(f.Proposal, &targetProj) == nil && targetProj.TargetDocumentID != "" {
				if td, tErr := tx.QueryDocument(targetProj.TargetDocumentID); tErr == nil && td.ProjectID != "" && td.ProjectID != f.ProjectID {
					projects = append(projects, td.ProjectID)
				}
			}
			policy, pErr := effectivePolicyForTx(tx, f.JobID, cfg, projects)
			if pErr != nil {
				return pErr
			}
			switch f.Kind {
			case "related_explanation", "topic_assignment":
				mode := policy.AutoApply.RelatedExplanation
				if f.Kind == "topic_assignment" {
					mode = policy.AutoApply.TopicAssignment
				}
				if mode == "auto" {
					if blockReason := checkAutoApplyFreshnessTx(tx, f, runPtr); blockReason != "" {
						prevRev := f.Revision
						f.Status = "blocked"
						f.ApprovalRequired = true
						f.Reason = blockReason
						f.Revision++
						f.UpdatedAt = now
						if err := tx.ReviseFinding(f, prevRev); err != nil {
							return err
						}
						out.Held++
						continue
					}
					f.Revision++
					f.UpdatedAt = now
					if err := scan.ApplyAutoOverlayFinding(tx, &f, cfg.Revision, now); err != nil {
						return err
					}
					if f.Status == "applied" {
						out.Applied++
					} else {
						out.Held++
					}
				} else {
					out.Skipped++
				}
			case "lifecycle_proposal":
				var prop domain.ManagerLifecycleProposal
				if json.Unmarshal(f.Proposal, &prop) != nil {
					out.Skipped++
					continue
				}
				// Trash never auto-applies under any policy.
				if prop.Operation == "archive" && policy.AutoApply.ArchiveProposal == "auto" {
					if blockReason := checkAutoApplyFreshnessTx(tx, f, runPtr); blockReason != "" {
						prevRev := f.Revision
						f.Status = "blocked"
						f.ApprovalRequired = true
						f.Reason = blockReason
						f.Revision++
						f.UpdatedAt = now
						if err := tx.ReviseFinding(f, prevRev); err != nil {
							return err
						}
						out.Held++
						continue
					}
					plan, res, cErr := commitLifecycleViaPlanTx(tx, authState.OwnerID, prop.OriginUnit.DocumentID, "archive", "manager_auto", now, cfg.Revision, 0, "")
					if cErr != nil {
						out.Held++
						continue
					}
					prevRev := f.Revision
					f.Status = "applied"
					f.ApprovalRequired = false
					f.Reason = "policy_auto_applied"
					autoActor := "auto"
					f.DecidedBy = &autoActor
					f.DecidedAt = &now
					f.AppliedRef, _ = json.Marshal(map[string]any{
						"plan_id":        plan.ID,
						"operation":      "archive",
						"from_lifecycle": plan.From,
						"to_lifecycle":   res.Lifecycle,
						"impact":         plan.Impact,
					})
					f.Revision++
					f.UpdatedAt = now
					if err := tx.ReviseFinding(f, prevRev); err != nil {
						return err
					}
					out.Applied++
				} else {
					out.Skipped++
				}
			case "new_version_proposal":
				if policy.TextCorrection == "draft" && s.Bytes != nil {
					pendingDrafts = append(pendingDrafts, pendingDraft{id: f.ID, etag: domain.FindingETag(f)})
				} else {
					out.Skipped++
				}
			default:
				out.Skipped++
			}
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	for _, pd := range pendingDrafts {
		if _, dErr := s.buildPolicyTextCorrectionDraft(ctx, pd.id, pd.etag); dErr == nil {
			out.Drafted++
		} else {
			out.Held++
		}
	}
	return out, nil
}

func projectProposalViewTx(tx app.WriteTx, f domain.Finding) domain.ManagerProposalView {
	view := domain.ManagerProposalView{
		FindingID:        f.ID,
		JobID:            f.JobID,
		Kind:             f.Kind,
		Status:           f.Status,
		ApprovalRequired: f.ApprovalRequired,
		Reason:           f.Reason,
		Rationale:        f.Rationale,
		Uncertainty:      f.Uncertainty,
		ProjectID:        f.ProjectID,
		DocumentID:       f.DocumentID,
		VersionID:        f.VersionID,
		PagePath:         f.PagePath,
		AppliedRef:       f.AppliedRef,
		DecidedBy:        f.DecidedBy,
		DecidedAt:        f.DecidedAt,
		Revision:         f.Revision,
		ETag:             domain.FindingETag(f),
		CreatedAt:        f.CreatedAt,
		UpdatedAt:        f.UpdatedAt,
	}
	var factsWrap struct {
		AttemptFacts *domain.ManagerAttemptFacts `json:"attempt_facts"`
	}
	if json.Unmarshal(f.Proposal, &factsWrap) == nil && factsWrap.AttemptFacts != nil {
		view.AttemptID = factsWrap.AttemptFacts.AttemptID
		view.WebSearch = factsWrap.AttemptFacts.WebSearchRecorded
		view.NoFinalOutput = factsWrap.AttemptFacts.EndedWithoutOutput
	}
	if f.Reason == "web_search_recorded" || f.Reason == "attempt_no_final_output" || f.Reason == "policy_narrowed" {
		view.HeldReason = f.Reason
	}
	if f.Kind == "new_version_proposal" {
		var prop domain.ManagerTextCorrectionProposal
		if json.Unmarshal(f.Proposal, &prop) == nil && prop.Correction.PagePath != "" {
			baseCurrent := false
			if d, err := tx.QueryDocument(prop.OriginUnit.DocumentID); err == nil {
				baseCurrent = d.LatestVersionID == prop.OriginUnit.VersionID
			}
			view.Correction = &domain.ManagerCorrectionDetail{
				PagePath:        prop.Correction.PagePath,
				BeforeText:      prop.Correction.OldText,
				AfterText:       prop.Correction.NewText,
				TargetVersionID: prop.OriginUnit.VersionID,
				BaseIsCurrent:   baseCurrent,
			}
		}
	}
	if f.Kind == "lifecycle_proposal" {
		var prop domain.ManagerLifecycleProposal
		if json.Unmarshal(f.Proposal, &prop) == nil && prop.Operation != "" {
			detail := &domain.ManagerLifecycleDetail{
				Operation:           prop.Operation,
				ReasonClass:         prop.ReasonClass,
				ReplacingDocumentID: prop.ReplacingDocumentID,
				Impact:              map[string]int{},
			}
			if d, err := tx.LifecycleDocument(prop.OriginUnit.DocumentID); err == nil {
				detail.CurrentLifecycle = d.Lifecycle
				detail.ExpectedRevision = d.Revision
			}
			if items, err := tx.LifecycleImpact(prop.OriginUnit.DocumentID); err == nil {
				counts, incoming := summarizeLifecycleImpact(items)
				detail.Impact = counts
				detail.AffectedReferences = incoming
				detail.ImpactDigest = lifecycleDigestItems(items)
			}
			view.Lifecycle = detail
		}
	}
	return view
}

// ListProposals lists owner-visible manager proposals with before/after correction
// details and lifecycle impact summaries.
func (s *Service) ListProposals(ctx context.Context, filter domain.ManagerProposalFilter) (domain.ManagerProposalPage, error) {
	out := domain.ManagerProposalPage{Items: []domain.ManagerProposalView{}}
	if filter.Kind != "" && !scan.ValidFindingKind(filter.Kind) {
		return out, domain.ErrInvalidTarget
	}
	if filter.Status != "" && !scan.ValidFindingStatus(filter.Status) {
		return out, domain.ErrInvalidTarget
	}
	limit, err := normalizeLimit(filter.Limit)
	if err != nil {
		return out, err
	}
	type propCursor struct {
		CreatedAt string `json:"c"`
		ID        string `json:"i"`
	}
	var cur propCursor
	if err := decodeCursor(filter.Cursor, &cur); err != nil {
		return out, err
	}
	err = s.Store.Write(ctx, func(tx app.WriteTx) error {
		rows, err := tx.ListManagerProposals(filter, cur.CreatedAt, cur.ID, limit+1)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			last := rows[len(rows)-1]
			c := encodeCursor(propCursor{CreatedAt: last.CreatedAt, ID: last.ID})
			out.NextCursor = &c
		}
		for _, f := range rows {
			out.Items = append(out.Items, projectProposalViewTx(tx, f))
		}
		return nil
	})
	return out, err
}

// GetProposal loads one owner-visible manager proposal with live base currency
// (for corrections) or live lifecycle impact counts (for lifecycle proposals).
func (s *Service) GetProposal(ctx context.Context, findingID string) (domain.ManagerProposalView, error) {
	var out domain.ManagerProposalView
	if findingID == "" {
		return out, domain.ErrInvalidTarget
	}
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		f, err := tx.Finding(findingID)
		if err != nil {
			return err
		}
		if f.Origin != "ai" || f.Reason == "document_purged" {
			return domain.ErrNotFound
		}
		out = projectProposalViewTx(tx, f)
		return nil
	})
	return out, err
}

// ApproveLifecycleProposal commits an owner-approved `lifecycle_proposal` finding
// through the existing lifecycle impact plan path (never bypassing Archive/Trash
// or restore invariants). Optional expectedDocRev and expectedImpactDigest bind
// approval to the displayed document revision and impact digest (M1).
func (s *Service) ApproveLifecycleProposal(ctx context.Context, ownerPrincipalID, findingID, expectedETag string, opts ...domain.ManagerApproveRequest) (domain.ManagerLifecycleApprovalResult, error) {
	var out domain.ManagerLifecycleApprovalResult
	if findingID == "" || expectedETag == "" {
		return out, domain.ErrInvalidTarget
	}
	var expectedDocRev int64
	var expectedImpactDigest string
	if len(opts) > 0 {
		if opts[0].ExpectedRevision != nil {
			expectedDocRev = *opts[0].ExpectedRevision
		}
		expectedImpactDigest = opts[0].ImpactDigest
	}
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		authState, err := tx.AuthState()
		if err != nil {
			return err
		}
		if ownerPrincipalID != "" && ownerPrincipalID != authState.OwnerID {
			return domain.ErrDenied
		}
		ownerID := authState.OwnerID
		f, err := tx.Finding(findingID)
		if err != nil {
			return err
		}
		if domain.FindingETag(f) != expectedETag {
			return domain.ErrPrecondition
		}
		if f.Kind != "lifecycle_proposal" || (f.Status != "proposed" && !(f.Status == "blocked" && f.Reason == "attempt_no_final_output")) {
			return domain.ErrTransition
		}
		var prop domain.ManagerLifecycleProposal
		if err := json.Unmarshal(f.Proposal, &prop); err != nil {
			return domain.ErrInvalidTarget
		}
		if !domain.ValidLifecycleProposalOperation(prop.Operation) || prop.OriginUnit.DocumentID == "" {
			return domain.ErrInvalidTarget
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		now := s.now()
		plan, res, err := commitLifecycleViaPlanTx(tx, ownerID, prop.OriginUnit.DocumentID, prop.Operation, "manager_approved", now, cfg.Revision, expectedDocRev, expectedImpactDigest)
		if err != nil {
			return err
		}
		// Refresh finding after CommitLifecycle (because CommitLifecycle marks
		// pending `proposed` findings targeting a trashed document as `stale`).
		curF, rErr := tx.Finding(findingID)
		if rErr != nil {
			return rErr
		}
		prevRev := curF.Revision
		curF.Status = "applied"
		curF.ApprovalRequired = false
		curF.Reason = "owner_approved"
		curF.DecidedBy = &ownerID
		curF.DecidedAt = &now
		curF.AppliedRef, _ = json.Marshal(map[string]any{
			"plan_id":        plan.ID,
			"operation":      prop.Operation,
			"from_lifecycle": plan.From,
			"to_lifecycle":   res.Lifecycle,
			"impact":         plan.Impact,
		})
		curF.Revision++
		curF.UpdatedAt = now
		if err := tx.ReviseFinding(curF, prevRev); err != nil {
			return err
		}
		out = domain.ManagerLifecycleApprovalResult{
			FindingID: curF.ID,
			Status:    curF.Status,
			Plan:      plan,
			Result:    res,
		}
		return nil
	})
	return out, err
}

// ApproveLifecycleProposalIdempotent wraps ApproveLifecycleProposal in the
// standard operation receipt pipeline for HTTP retries.
func (s *Service) ApproveLifecycleProposalIdempotent(ctx context.Context, auth app.Authority, req domain.Request, ownerPrincipalID, findingID, expectedETag string, opts ...domain.ManagerApproveRequest) (domain.Response, error) {
	if auth == nil {
		return domain.Response{}, domain.ErrDenied
	}
	if resp, found, err := app.Replay(ctx, s.Store, auth, req); err != nil || found {
		return resp, err
	}
	var expectedDocRev int64
	var expectedImpactDigest string
	if len(opts) > 0 {
		if opts[0].ExpectedRevision != nil {
			expectedDocRev = *opts[0].ExpectedRevision
		}
		expectedImpactDigest = opts[0].ImpactDigest
	}
	return app.Execute(ctx, s.Store, auth, req, nil, func(tx app.WriteTx, _ domain.Receipt) (domain.Response, error) {
		authState, err := tx.AuthState()
		if err != nil {
			return domain.Response{}, err
		}
		if ownerPrincipalID != "" && ownerPrincipalID != authState.OwnerID {
			return domain.Response{}, domain.ErrDenied
		}
		ownerID := authState.OwnerID
		f, err := tx.Finding(findingID)
		if err != nil {
			return domain.Response{}, err
		}
		if domain.FindingETag(f) != expectedETag {
			return domain.Response{}, domain.ErrPrecondition
		}
		if f.Kind != "lifecycle_proposal" || (f.Status != "proposed" && !(f.Status == "blocked" && f.Reason == "attempt_no_final_output")) {
			return domain.Response{}, domain.ErrTransition
		}
		var prop domain.ManagerLifecycleProposal
		if err := json.Unmarshal(f.Proposal, &prop); err != nil {
			return domain.Response{}, domain.ErrInvalidTarget
		}
		if !domain.ValidLifecycleProposalOperation(prop.Operation) || prop.OriginUnit.DocumentID == "" {
			return domain.Response{}, domain.ErrInvalidTarget
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return domain.Response{}, err
		}
		now := s.now()
		plan, res, err := commitLifecycleViaPlanTx(tx, ownerID, prop.OriginUnit.DocumentID, prop.Operation, "manager_approved", now, cfg.Revision, expectedDocRev, expectedImpactDigest)
		if err != nil {
			return domain.Response{}, err
		}
		curF, rErr := tx.Finding(findingID)
		if rErr != nil {
			return domain.Response{}, rErr
		}
		prevRev := curF.Revision
		curF.Status = "applied"
		curF.ApprovalRequired = false
		curF.Reason = "owner_approved"
		curF.DecidedBy = &ownerID
		curF.DecidedAt = &now
		curF.AppliedRef, _ = json.Marshal(map[string]any{
			"plan_id":        plan.ID,
			"operation":      prop.Operation,
			"from_lifecycle": plan.From,
			"to_lifecycle":   res.Lifecycle,
			"impact":         plan.Impact,
		})
		curF.Revision++
		curF.UpdatedAt = now
		if err := tx.ReviseFinding(curF, prevRev); err != nil {
			return domain.Response{}, err
		}
		body, _ := json.Marshal(domain.ManagerLifecycleApprovalResult{
			FindingID: curF.ID,
			Status:    curF.Status,
			Plan:      plan,
			Result:    res,
		})
		return domain.Response{
			Status:  200,
			Headers: map[string]string{"ETag": domain.FindingETag(curF)},
			Body:    body,
		}, nil
	})
}

// ApproveProposalIdempotent dispatches owner proposal approval by finding kind.
// It checks app.Replay before reading f.Kind so retries after approval replay
// the original response cleanly (TE L4).
func (s *Service) ApproveProposalIdempotent(ctx context.Context, auth app.Authority, req domain.Request, ownerPrincipalID, findingID, expectedETag string, opts ...domain.ManagerApproveRequest) (domain.Response, error) {
	if auth == nil {
		return domain.Response{}, domain.ErrDenied
	}
	if resp, found, err := app.Replay(ctx, s.Store, auth, req); err != nil || found {
		return resp, err
	}
	var kind string
	if err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		f, err := tx.Finding(findingID)
		if err != nil {
			return err
		}
		kind = f.Kind
		return nil
	}); err != nil {
		return domain.Response{}, err
	}
	switch kind {
	case "new_version_proposal":
		return s.AcceptTextCorrectionIdempotent(ctx, auth, req, ownerPrincipalID, findingID, expectedETag)
	case "lifecycle_proposal":
		return s.ApproveLifecycleProposalIdempotent(ctx, auth, req, ownerPrincipalID, findingID, expectedETag, opts...)
	default:
		return domain.Response{}, domain.ErrTransition
	}
}
