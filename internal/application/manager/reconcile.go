package manager

import (
	"context"
	"errors"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// OpenDolgoraeSession identifies one open Dolgorae session reported during
// daemon startup/restart reconciliation.
type OpenDolgoraeSession struct {
	SessionID   string
	ContextRefs []string
}

// DolgoraeTurnStatus carries only status metadata for one Dolgorae turn
// (never output bodies).
type DolgoraeTurnStatus struct {
	Status string
}

// DolgoraeReconcileClient exposes status-only session inspection and cleanup
// without importing the Dolgorae adapter into the application layer.
type DolgoraeReconcileClient interface {
	ListTurns(ctx context.Context, sessionID string) ([]DolgoraeTurnStatus, error)
	CloseSession(ctx context.Context, sessionID string) error
	PurgeSession(ctx context.Context, sessionID string) error
}

// ReconcileOpenDolgoraeSessions performs status-only inspection of open
// Dolgorae sessions on daemon startup or restart.
//
// For non-manager jobs (generation/maintenance), active or outcome_unknown
// attempts stay open for ProviderCoordinator reconciliation. For kind="scan"
// manager jobs whose attempts are in dispatching/running/outcome_unknown:
//   - running, interrupted_unknown, unknown, or unrecognized turn statuses stay
//     open with outcome_unknown preserved (preventing duplicate paid reruns);
//   - completed, completed_after_denial, or result_retrieval_pending settle in
//     SQLite as failed/result_unavailable before remote close/purge;
//   - cancelled or interrupted settle as cancelled/cancel_confirmed;
//   - failed or 0 turns settle as failed/provider_failed.
//
// SQLite is updated BEFORE remote close/purge so a DB write failure never
// destroys an open session needed for future reconciliation.
func ReconcileOpenDolgoraeSessions(
	ctx context.Context,
	store app.Store,
	cli DolgoraeReconcileClient,
	open []OpenDolgoraeSession,
	attemptIDFromRef func(string) (string, bool),
) error {
	if cli == nil || store == nil || attemptIDFromRef == nil {
		return nil
	}
	for _, snap := range open {
		attemptID := ""
		for _, ref := range snap.ContextRefs {
			if id, ok := attemptIDFromRef(ref); ok {
				attemptID = id
				break
			}
		}
		if attemptID == "" {
			continue
		}
		var (
			att       domain.ProviderAttempt
			found     bool
			isManager bool
			lookupErr error
		)
		_ = store.Write(ctx, func(tx app.WriteTx) error {
			a, err := tx.ProviderAttempt(attemptID)
			if err != nil {
				lookupErr = err
				return nil
			}
			found = true
			att = a
			if j, jErr := tx.JobRow(a.JobID); jErr == nil && j.Kind == "scan" {
				if sr, sErr := tx.ScanRun(j.ID); sErr == nil && sr.RequestedScope.RunKind == "manager" {
					isManager = true
				}
			}
			return nil
		})
		// Treat ONLY domain.ErrNotFound as an unowned orphan; on transient DB
		// errors leave the session open without closing or purging (N5).
		if lookupErr != nil && !errors.Is(lookupErr, domain.ErrNotFound) {
			continue
		}
		inFlight := found && (att.State == "dispatching" || att.State == "running" || att.State == "outcome_unknown")
		if inFlight && !isManager {
			// Non-manager jobs stay open for ProviderCoordinator reconciliation (F4).
			continue
		}
		turns, err := cli.ListTurns(ctx, snap.SessionID)
		if err != nil {
			continue
		}
		hasRunning := false
		hasUnknown := false
		hasCompleted := false
		hasCancelled := false
		hasFailed := false
		for _, t := range turns {
			switch t.Status {
			case "running":
				hasRunning = true
			case "interrupted_unknown", "unknown":
				hasUnknown = true
			case "completed", "completed_after_denial":
				hasCompleted = true
			case "cancelled", "interrupted":
				hasCancelled = true
			case "failed":
				hasFailed = true
			default:
				// Unrecognized statuses fail closed to outcome_unknown.
				hasUnknown = true
			}
		}
		if found && (hasRunning || hasUnknown) {
			continue
		}
		closeCtx := context.WithoutCancel(ctx)
		if !inFlight || !isManager {
			_ = cli.CloseSession(closeCtx, snap.SessionID)
			_ = cli.PurgeSession(closeCtx, snap.SessionID)
			continue
		}
		obsState, obsReason := "failed", "provider_failed"
		switch {
		case att.Reason == "result_retrieval_pending" || hasCompleted:
			obsState, obsReason = "failed", "result_unavailable"
		case hasCancelled:
			obsState, obsReason = "cancelled", "cancel_confirmed"
		case len(turns) == 0 || hasFailed:
			obsState, obsReason = "failed", "provider_failed"
		default:
			continue
		}
		// Commit SQLite state FIRST so a write error never purges an open session.
		writeErr := store.Write(closeCtx, func(tx app.WriteTx) error {
			cur, cErr := tx.ProviderAttempt(attemptID)
			if cErr != nil {
				return cErr
			}
			if cur.State != "dispatching" && cur.State != "running" && cur.State != "outcome_unknown" {
				return nil
			}
			if oErr := tx.ObserveProviderAttempt(attemptID, obsState, "", "", obsReason); oErr != nil {
				return oErr
			}
			j, jErr := tx.JobRow(cur.JobID)
			if jErr != nil || !j.CancelRequested || j.State == "completed" || j.State == "failed" || j.State == "cancelled" {
				return nil
			}
			if err := tx.ConfirmStop(j.ID, j.AttemptGeneration); errors.Is(err, domain.ErrTransition) {
				return nil
			} else {
				return err
			}
		})
		if writeErr != nil {
			continue
		}
		_ = cli.CloseSession(closeCtx, snap.SessionID)
		_ = cli.PurgeSession(closeCtx, snap.SessionID)
	}
	return nil
}
