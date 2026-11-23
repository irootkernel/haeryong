package retention

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var (
	ErrIdempotencyRequired = errors.New("idempotency_key_required")
	ErrInvalidRetention    = errors.New("invalid_retention_request")
)

type auditCursor struct {
	CreatedAt string `json:"created_at"`
	AuditID   string `json:"audit_id"`
}

func encodeAuditCursor(createdAt, auditID string) string {
	raw, _ := json.Marshal(auditCursor{CreatedAt: createdAt, AuditID: auditID})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeAuditCursor(raw string) (auditCursor, error) {
	if raw == "" {
		return auditCursor{}, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return auditCursor{}, ErrInvalidRetention
	}
	var c auditCursor
	if err := json.Unmarshal(b, &c); err != nil || c.CreatedAt == "" || c.AuditID == "" {
		return auditCursor{}, ErrInvalidRetention
	}
	return c, nil
}

func (c *Coordinator) Status(ctx context.Context) (domain.RetentionStatusSummary, error) {
	var trees domain.ProtectedTreesSummary
	if c.Trees != nil {
		var err error
		trees, err = c.Trees.DiscoverProtectedTrees(ctx)
		if err != nil {
			return domain.RetentionStatusSummary{}, err
		}
	} else {
		trees = emptyProtectedTrees()
	}
	wallNow := c.wallNow()
	var out domain.RetentionStatusSummary
	err := c.Store.Write(ctx, func(tx app.WriteTx) error {
		eval, err := tx.ConfirmedRetentionPolicy()
		if err != nil {
			return err
		}
		state, err := tx.RetentionState()
		if err != nil {
			return err
		}
		activeRun, activeJob, hasActive, err := tx.ActiveRetentionRun()
		if err != nil {
			return err
		}
		counts, err := tx.CountRetentionEligibility(wallNow, eval.Policy)
		if err != nil {
			return err
		}
		out = buildStatusSummary(eval, state, activeRun, activeJob, hasActive, counts, trees.TotalCount)
		return nil
	})
	return out, err
}

func (c *Coordinator) Eligibility(ctx context.Context) (domain.RetentionEligibilityReport, error) {
	var trees domain.ProtectedTreesSummary
	if c.Trees != nil {
		var err error
		trees, err = c.Trees.DiscoverProtectedTrees(ctx)
		if err != nil {
			return domain.RetentionEligibilityReport{}, err
		}
	} else {
		trees = emptyProtectedTrees()
	}
	wallNow := c.wallNow()
	var report domain.RetentionEligibilityReport
	err := c.Store.Write(ctx, func(tx app.WriteTx) error {
		eval, err := tx.ConfirmedRetentionPolicy()
		if err != nil {
			return err
		}
		state, err := tx.RetentionState()
		if err != nil {
			return err
		}
		activeRun, activeJob, hasActive, err := tx.ActiveRetentionRun()
		if err != nil {
			return err
		}
		counts, err := tx.CountRetentionEligibility(wallNow, eval.Policy)
		if err != nil {
			return err
		}
		status := buildStatusSummary(eval, state, activeRun, activeJob, hasActive, counts, trees.TotalCount)

		catAuth := func(raw string) (bool, bool, string) {
			_, finite := ParseDuration(raw)
			if state.ClockAnomalyPaused {
				return finite, false, "clock_anomaly_paused"
			}
			if !eval.Authorized {
				return finite, false, eval.Reason
			}
			if !finite {
				return false, false, "category_indefinite"
			}
			return true, true, ""
		}

		tFin, tAuth, tBlock := catAuth(eval.Policy.Trash)
		bFin, bAuth, bBlock := catAuth(eval.Policy.Backups)
		dFin, dAuth, dBlock := catAuth(eval.Policy.CompletedJobDetail)
		gFin, gAuth, gBlock := catAuth(eval.Policy.DiagnosticData)

		report = domain.RetentionEligibilityReport{
			Status: status,
			Categories: []domain.RetentionCategoryEligibility{
				{
					Category:           "trash",
					ConfiguredDuration: eval.Policy.Trash,
					Finite:             tFin,
					Authorized:         tAuth,
					BlockedReason:      tBlock,
					EligibleCount:      counts.TrashEligible,
					ProtectedCount:     counts.TrashProtected,
					IneligibleCount:    counts.TrashIneligible,
					Reasons:            counts.TrashReasons,
				},
				{
					Category:            "backups",
					ConfiguredDuration:  eval.Policy.Backups,
					Finite:              bFin,
					Authorized:          bAuth,
					BlockedReason:       bBlock,
					EligibleCount:       counts.BackupsEligible,
					ProtectedCount:      counts.BackupsProtected,
					IneligibleCount:     counts.BackupsIneligible,
					ReconciliationCount: len(counts.BackupsUnavailable),
					Reasons:             counts.BackupsReasons,
				},
				{
					Category:           "completed_job_detail",
					ConfiguredDuration: eval.Policy.CompletedJobDetail,
					Finite:             dFin,
					Authorized:         dAuth,
					BlockedReason:      dBlock,
					EligibleCount:      counts.DetailEligible,
					ProtectedCount:     counts.DetailProtected,
					IneligibleCount:    counts.DetailIneligible,
					Reasons:            counts.DetailReasons,
				},
				{
					Category:           "diagnostic_data",
					ConfiguredDuration: eval.Policy.DiagnosticData,
					Finite:             gFin,
					Authorized:         gAuth,
					BlockedReason:      gBlock,
					EligibleCount:      counts.DiagnosticEligible,
					ProtectedCount:     counts.DiagnosticProtected,
					IneligibleCount:    counts.DiagnosticIneligible,
					Reasons:            counts.DiagnosticReasons,
				},
			},
			ProtectedTrees:         trees,
			UnavailableRetirements: counts.BackupsUnavailable,
		}
		return nil
	})
	return report, err
}

func buildStatusSummary(eval domain.ConfirmedRetentionEvaluation, state domain.RetentionState, activeRun domain.RetentionRun, activeJob domain.Job, hasActive bool, counts domain.RetentionEligibilityCounts, protectedTreeCount int) domain.RetentionStatusSummary {
	paused := eval.RecoveryHoldActive || state.ClockAnomalyPaused
	pauseReason := ""
	switch {
	case eval.RecoveryHoldActive:
		pauseReason = "recovery_hold_pending_review"
	case state.ClockAnomalyPaused:
		pauseReason = state.ClockAnomalyReason
		if pauseReason == "" {
			pauseReason = "clock_anomaly_paused"
		}
	}
	// TE note: always expose an occupied/clock-paused active slot even if the owner
	// subsequently disabled automatic retention.
	var activeJobID, activeJobState, activeJobPause *string
	if hasActive {
		id := activeRun.JobID
		st := activeJob.State
		activeJobID = &id
		activeJobState = &st
		if activeRun.PauseReason != "" {
			pr := activeRun.PauseReason
			activeJobPause = &pr
		}
	}
	var lastRunID, lastEval *string
	if state.LastRunJobID != "" {
		v := state.LastRunJobID
		lastRunID = &v
	}
	if state.LastEvaluatedAt != "" {
		v := state.LastEvaluatedAt
		lastEval = &v
	}
	return domain.RetentionStatusSummary{
		Available:          true,
		AutoPurgeEnabled:   eval.Policy.AutoPurgeEnabled,
		OwnerConfirmed:     eval.OwnerConfirmed,
		ConfirmationReason: eval.Reason,
		ConfigRevision:     eval.ConfigRevision,
		Paused:             paused,
		PauseReason:        pauseReason,
		Clock: domain.RetentionClockStatus{
			Paused:             state.ClockAnomalyPaused,
			Reason:             state.ClockAnomalyReason,
			FromAt:             state.ClockAnomalyFromAt,
			ToAt:               state.ClockAnomalyToAt,
			DetectedAt:         state.ClockAnomalyDetectedAt,
			ReconciledAt:       state.ClockReconciledAt,
			LastObservedWallAt: state.LastObservedWallAt,
		},
		ActiveJobID:                 activeJobID,
		ActiveJobState:              activeJobState,
		ActiveJobPauseReason:        activeJobPause,
		LastRunJobID:                lastRunID,
		LastEvaluatedAt:             lastEval,
		CommittedRetirementsPending: counts.BackupsPending,
		RetirementUnavailableCount:  len(counts.BackupsUnavailable),
		ProtectedTreesCount:         protectedTreeCount,
		Categories: map[string]string{
			"trash":                eval.Policy.Trash,
			"backups":              eval.Policy.Backups,
			"completed_job_detail": eval.Policy.CompletedJobDetail,
			"diagnostic_data":      eval.Policy.DiagnosticData,
		},
	}
}

func emptyProtectedTrees() domain.ProtectedTreesSummary {
	return domain.ProtectedTreesSummary{
		Policy:     "indefinite_protected",
		TotalCount: 0,
		Classes: []domain.ProtectedTreeClassSummary{
			{Class: "open_or_conflicted_authoring_roots", Policy: "indefinite_protected", Count: 0, Items: []domain.ProtectedTreeItem{}},
			{Class: "unresolved_install_journals", Policy: "indefinite_protected", Count: 0, Items: []domain.ProtectedTreeItem{}},
			{Class: "retained_displaced_trees", Policy: "indefinite_protected", Count: 0, Items: []domain.ProtectedTreeItem{}},
			{Class: "restore_prior_trees", Policy: "indefinite_protected", Count: 0, Items: []domain.ProtectedTreeItem{}},
		},
	}
}

func validAuditCategory(cat string) bool {
	if cat == "" {
		return true
	}
	switch cat {
	case "trash", "backups", "completed_job_detail", "diagnostic_data", "authoring_tree", "recovery_tree", "clock":
		return true
	default:
		return false
	}
}

func (c *Coordinator) Audit(ctx context.Context, category, jobID, cursor string, limit int) (domain.RetentionAuditPage, error) {
	if !validAuditCategory(category) {
		return domain.RetentionAuditPage{}, ErrInvalidRetention
	}
	if limit == 0 {
		limit = 50
	}
	if limit < 1 || limit > 256 {
		return domain.RetentionAuditPage{}, ErrInvalidRetention
	}
	cur, err := decodeAuditCursor(cursor)
	if err != nil {
		return domain.RetentionAuditPage{}, err
	}
	var page domain.RetentionAuditPage
	err = c.Store.Write(ctx, func(tx app.WriteTx) error {
		items, err := tx.RetentionAudit(category, jobID, cur.CreatedAt, cur.AuditID, limit+1)
		if err != nil {
			return err
		}
		if len(items) > limit {
			last := items[limit-1]
			next := encodeAuditCursor(last.CreatedAt, last.AuditID)
			page.NextCursor = &next
			items = items[:limit]
		}
		page.Items = items
		return nil
	})
	return page, err
}

type ReconcileClockRequest struct {
	ExpectedConfigRevision int64 `json:"expected_config_revision"`
	Confirmed              bool  `json:"confirmed"`
}

func (c *Coordinator) ReconcileClock(ctx context.Context, token, idempotencyKey string, input ReconcileClockRequest) (domain.Response, error) {
	if idempotencyKey == "" {
		return domain.Response{}, ErrIdempotencyRequired
	}
	if !input.Confirmed || input.ExpectedConfigRevision < 1 {
		return domain.Response{}, ErrInvalidRetention
	}
	actor, err := c.Auth.Authenticate(ctx, token)
	if err != nil {
		return domain.Response{}, err
	}
	if actor.Scope.Kind != "owner" {
		return domain.Response{}, domain.ErrDenied
	}
	body, _ := json.Marshal(input)
	req := domain.Request{
		Key:    domain.OperationKey{PrincipalID: actor.PrincipalID, OperationID: idempotencyKey},
		Method: "POST",
		Target: "/api/v1/retention/reconcile-clock",
		Body:   body,
	}
	applied := false
	var committedWall time.Time
	var committedMono time.Duration
	resp, err := app.Execute(ctx, c.Store, c.Auth.Authority(token), req, nil, func(tx app.WriteTx, _ domain.Receipt) (domain.Response, error) {
		owner, err := c.Auth.AuthenticateWrite(ctx, tx, token)
		if err != nil {
			return domain.Response{}, err
		}
		if owner.Scope.Kind != "owner" {
			return domain.Response{}, domain.ErrDenied
		}
		eval, err := tx.ConfirmedRetentionPolicy()
		if err != nil {
			return domain.Response{}, err
		}
		if eval.RecoveryHoldActive {
			return domain.Response{}, domain.ErrReconciliation
		}
		if eval.ConfigRevision != input.ExpectedConfigRevision {
			return domain.Response{}, domain.ErrPrecondition
		}
		state, err := tx.RetentionState()
		if err != nil {
			return domain.Response{}, err
		}
		wallNow := c.wallNow()
		monoNow := c.monoNow()
		stamp := wallNow.Format(time.RFC3339Nano)
		wasPaused := state.ClockAnomalyPaused

		state.ClockAnomalyPaused = false
		state.ClockAnomalyReason = ""
		state.ClockAnomalyFromAt = ""
		state.ClockAnomalyToAt = ""
		state.ClockAnomalyDetectedAt = ""
		state.ClockReconciledAt = stamp
		state.ClockReconciledBy = owner.PrincipalID
		state.LastObservedWallAt = stamp
		state.UpdatedAt = stamp
		if err := tx.SaveRetentionState(state); err != nil {
			return domain.Response{}, err
		}
		disposedRuns, err := tx.DisposeClockPausedRetentionRuns("clock_reconciled_superseded")
		if err != nil {
			return domain.Response{}, err
		}
		auditID, err := service.NewID()
		if err != nil {
			return domain.Response{}, err
		}
		if err := tx.AppendRetentionAudit(domain.RetentionAuditEntry{
			AuditID:           auditID,
			RunConfigRevision: eval.ConfigRevision,
			Category:          "clock",
			TargetKind:        "retention_clock",
			TargetID:          "singleton",
			Outcome:           "skipped",
			Reason:            "clock_reconciled",
			Detail:            mustJSON(map[string]any{"was_paused": wasPaused, "reconciled_at": stamp, "disposed_runs": disposedRuns}),
			CreatedAt:         stamp,
		}); err != nil {
			return domain.Response{}, err
		}
		committedWall = wallNow
		committedMono = monoNow
		applied = true
		resBody := mustJSON(map[string]any{
			"reconciled":      true,
			"was_paused":      wasPaused,
			"config_revision": eval.ConfigRevision,
			"reconciled_at":   stamp,
			"reconciled_by":   owner.PrincipalID,
			"clock_paused":    false,
			"disposed_runs":   disposedRuns,
			"operation_id":    idempotencyKey,
		})
		return domain.Response{Status: 200, Body: resBody}, nil
	})
	if err == nil && applied {
		// Publish the exact paired wall/mono sample committed in the fresh transaction
		// (never a new post-commit sample, and never on receipt replay).
		c.setClockBaseline(committedWall, committedMono)
	}
	return resp, err
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
