package manager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// SessionExecutor executes one prepared manager session attempt through the
// configured Dolgorae provider adapter and returns server-observed outcome facts.
type SessionExecutor func(ctx context.Context, att domain.ProviderAttempt, inv domain.ProviderInvocation, notes []domain.ManagerNote) (SessionRunOutcome, error)

// SessionRunOutcome reports server-observed completion facts from a manager session.
type SessionRunOutcome struct {
	State              string
	Reason             string
	RequestID          string
	SessionID          string
	HasFinalOutput     bool
	WebSearchRecorded  bool
	EndedWithoutOutput bool
}

// ManagerRunner executes admitted manager runs (`run_kind == "manager"`) by
// claiming the job, resolving persona & scoped notes, composing the fixed role
// contract plus persona, invoking SessionExecutor, recording sticky safety
// facts, and settling proposals under live policy (H1).
type ManagerRunner struct {
	Service  *Service
	Executor SessionExecutor
}

// Run claims and executes one queued manager scan job end-to-end.
// It persists job.Scope.invocation and prepares the provider_attempts row
// before invoking Executor so RecordProviderTransport and
// loadInvocationAndDisclosure work against real SQLite (N1).
func (r *ManagerRunner) Run(ctx context.Context, jobID string) error {
	if r == nil || r.Service == nil || r.Executor == nil {
		return domain.ErrFeatureNotReady
	}
	var (
		preJob     domain.Job
		personaID  string
		providerID string
		projectIDs []string
		webSearch  bool
		authEpoch  string
		ownerID    string
		scopeKind  string
	)
	if err := r.Service.Store.Write(ctx, func(tx app.WriteTx) error {
		cur, err := tx.JobRow(jobID)
		if err != nil {
			return err
		}
		if cur.Kind != "scan" {
			return domain.ErrTransition
		}
		if cur.CancelRequested {
			return tx.ConfirmStop(jobID, cur.AttemptGeneration)
		}
		if cur.State != "queued" {
			return nil
		}
		sr, err := tx.ScanRun(jobID)
		if err != nil {
			return err
		}
		if sr.RequestedScope.RunKind != "manager" {
			return nil
		}
		st, err := tx.AuthState()
		if err != nil {
			return err
		}
		var sc struct {
			ScopeKind  string   `json:"scope_kind"`
			ProjectIDs []string `json:"project_ids"`
			PersonaID  string   `json:"persona_id"`
			ProviderID string   `json:"provider_id"`
			WebSearch  bool     `json:"web_search"`
		}
		_ = json.Unmarshal(cur.Scope, &sc)
		preJob = cur
		scopeKind = sc.ScopeKind
		projectIDs = sc.ProjectIDs
		if len(projectIDs) == 0 {
			projectIDs = sr.RequestedScope.ProjectIDs
		}
		personaID = sc.PersonaID
		if personaID == "" {
			personaID = sr.RequestedScope.PersonaID
		}
		providerID = sc.ProviderID
		webSearch = sc.WebSearch || sr.RequestedScope.WebSearch
		authEpoch = st.AuthEpoch
		ownerID = st.OwnerID
		return nil
	}); err != nil {
		return err
	}
	if preJob.ID == "" {
		return nil
	}

	projForPersona := ""
	if len(projectIDs) == 1 {
		projForPersona = projectIDs[0]
	}
	resolved, _, instrDigest, err := r.Service.ResolveProjectPersona(ctx, projForPersona, personaID, domain.SessionKindManager)
	if err != nil {
		return r.claimAndFail(ctx, jobID, "provider_unavailable")
	}
	if resolved.WebSearch != nil && *resolved.WebSearch {
		webSearch = true
	}
	if providerID == "" {
		cfg, cErr := r.Service.Store.Configuration(ctx)
		if cErr != nil {
			return r.claimAndFail(ctx, jobID, "provider_unavailable")
		}
		dolgCfg, dErr := domain.ExtractDolgoraeConfig(cfg.Value)
		if dErr != nil {
			return r.claimAndFail(ctx, jobID, "provider_unavailable")
		}
		selected, sErr := domain.ResolveProviderForSession(dolgCfg, domain.SessionKindManager, resolved.Driver)
		if sErr != nil {
			return r.claimAndFail(ctx, jobID, "provider_unavailable")
		}
		providerID = selected
	}

	delivery, err := r.Service.SelectNotesForSession(ctx, domain.ManagerNoteScope{
		ProjectIDs: projectIDs,
	}, domain.ManagerNoteSelectLimits{})
	if err != nil {
		return r.claimAndFail(ctx, jobID, "source_unavailable")
	}

	brief := fmt.Sprintf("Inspect wiki scope (%s: %s) using Haeryong tools, record justified proposals, and leave any handoff notes via mailbox.", scopeKind, strings.Join(projectIDs, ","))
	inv := domain.ProviderInvocation{
		Prompt: brief,
		Session: &domain.ManagerSessionBinding{
			SessionKind:       domain.SessionKindManager,
			ProjectID:         projForPersona,
			PersonaID:         resolved.PersonaID,
			InstructionDigest: instrDigest,
			NoteIDs:           delivery.NoteIDs,
			NoteIDsDigest:     delivery.NoteIDsDigest,
			WebSearch:         webSearch,
		},
	}
	if resolved.Model != nil {
		inv.Model = *resolved.Model
	}
	if resolved.Effort != nil {
		inv.Effort = *resolved.Effort
	}

	attemptID, err := service.NewID()
	if err != nil {
		return r.claimAndFail(ctx, jobID, "provider_unavailable")
	}
	target := json.RawMessage(`{}`)
	reqSHA, err := domain.ProviderSemanticRequestSHA(providerID, ownerID, target, inv, nil)
	if err != nil {
		return r.claimAndFail(ctx, jobID, "provider_failed")
	}

	// Atomically merge ProviderScope fields (including invocation) into job.Scope
	// while queued, claim the job, and persist the prepared provider_attempts row
	// BEFORE calling Executor (N1).
	var (
		job domain.Job
		att domain.ProviderAttempt
	)
	if err := r.Service.Store.Write(ctx, func(tx app.WriteTx) error {
		cur, err := tx.JobRow(jobID)
		if err != nil {
			return err
		}
		if cur.CancelRequested {
			return tx.ConfirmStop(jobID, cur.AttemptGeneration)
		}
		if cur.State != "queued" {
			return nil
		}
		mergedScope := map[string]any{}
		if len(cur.Scope) > 0 {
			_ = json.Unmarshal(cur.Scope, &mergedScope)
		}
		mergedScope["purpose"] = "body"
		mergedScope["provider_id"] = providerID
		mergedScope["principal_id"] = ownerID
		mergedScope["auth_epoch"] = authEpoch
		mergedScope["credential_scope"] = domain.CredentialScope{Kind: "owner"}
		mergedScope["target"] = target
		mergedScope["request_sha256"] = reqSHA
		mergedScope["invocation"] = inv
		rawScope, err := json.Marshal(mergedScope)
		if err != nil {
			return err
		}
		cur.Scope = rawScope
		if err := tx.ConfigureJobScope(cur); err != nil {
			return err
		}
		claimed, err := tx.ClaimJob(jobID)
		if err != nil {
			return err
		}
		lib, err := tx.Library()
		if err != nil {
			return err
		}
		prepared := domain.ProviderAttempt{
			ID:         attemptID,
			JobID:      claimed.ID,
			Provider:   providerID,
			Generation: claimed.AttemptGeneration,
			State:      "prepared",
			Runtime:    lib.RuntimeGeneration,
			RequestSHA: reqSHA,
		}
		if err := tx.PrepareProviderAttempt(prepared, nil); err != nil {
			return err
		}
		job = claimed
		att = prepared
		return nil
	}); err != nil {
		if errors.Is(err, domain.ErrReconciliation) {
			return r.Service.Store.Write(context.WithoutCancel(ctx), func(tx app.WriteTx) error {
				return tx.PauseProviderJob(jobID, "outcome_unknown")
			})
		}
		return err
	}
	if job.ID == "" {
		return nil
	}

	outcome, execErr := r.Executor(ctx, att, inv, delivery.Notes)
	accounting := context.WithoutCancel(ctx)

	// Reconcile cancellation BEFORE FinishJob: ConfirmStop marks the job
	// cancelled only when Unknown == 0 and pauses with outcome_unknown when
	// the manager job's own attempt remains unresolved (B1).
	var cancelHandled bool
	if err := r.Service.Store.Write(accounting, func(tx app.WriteTx) error {
		cur, curErr := tx.JobRow(job.ID)
		if curErr != nil {
			return curErr
		}
		if !cur.CancelRequested {
			return nil
		}
		cancelHandled = true
		if err := tx.ConfirmStop(job.ID, cur.AttemptGeneration); err != nil {
			return err
		}
		after, aErr := tx.JobRow(job.ID)
		if aErr != nil {
			return aErr
		}
		if after.State == "cancelled" {
			sr, sErr := tx.ScanRun(job.ID)
			if sErr == nil {
				sr.Stage = "complete"
				sr.UpdatedAt = r.Service.now()
				_ = tx.UpdateScanRun(sr)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if cancelHandled {
		if outcome.EndedWithoutOutput {
			_, _ = r.Service.HoldAttemptFindings(accounting, attemptID)
		}
		return nil
	}
	if outcome.State == "outcome_unknown" {
		return r.Service.Store.Write(accounting, func(tx app.WriteTx) error {
			return tx.PauseProviderJob(job.ID, "outcome_unknown")
		})
	}
	if execErr != nil && !outcome.EndedWithoutOutput && !outcome.HasFinalOutput {
		return r.finishFailed(accounting, job, "provider_failed")
	}

	// Persist sticky server-observed safety facts before settling proposals.
	facts := domain.ManagerAttemptFacts{
		AttemptID:          attemptID,
		WebSearchRecorded:  webSearch || outcome.WebSearchRecorded,
		EndedWithoutOutput: outcome.EndedWithoutOutput,
		HasFinalOutput:     outcome.HasFinalOutput && !outcome.EndedWithoutOutput,
	}
	if err := r.Service.RecordAttemptFacts(accounting, attemptID, facts); err != nil {
		return err
	}
	if facts.EndedWithoutOutput {
		if _, err := r.Service.HoldAttemptFindings(accounting, attemptID); err != nil {
			return err
		}
		return r.finishFailed(accounting, job, "result_unavailable")
	}
	if _, err := r.Service.SettleAttemptFindings(accounting, attemptID); err != nil && !errors.Is(err, domain.ErrManagerCancelled) {
		return err
	}
	if outcome.State != "" && outcome.State != "result_saved" && outcome.State != "completed" {
		reason := outcome.Reason
		if reason == "" {
			reason = "provider_failed"
		}
		return r.finishFailed(accounting, job, reason)
	}
	return r.Service.Store.Write(accounting, func(tx app.WriteTx) error {
		sr, sErr := tx.ScanRun(job.ID)
		if sErr == nil {
			sr.Stage = "complete"
			sr.UpdatedAt = r.Service.now()
			_ = tx.UpdateScanRun(sr)
		}
		return tx.FinishJob(job.ID, job.AttemptGeneration, "", nil)
	})
}

func (r *ManagerRunner) claimAndFail(ctx context.Context, jobID, reason string) error {
	return r.Service.Store.Write(ctx, func(tx app.WriteTx) error {
		cur, err := tx.JobRow(jobID)
		if err != nil {
			return err
		}
		if cur.State != "queued" {
			return nil
		}
		claimed, err := tx.ClaimJob(jobID)
		if err != nil {
			return err
		}
		sr, sErr := tx.ScanRun(claimed.ID)
		if sErr == nil {
			sr.Stage = "complete"
			sr.UpdatedAt = r.Service.now()
			_ = tx.UpdateScanRun(sr)
		}
		return tx.FinishJob(claimed.ID, claimed.AttemptGeneration, reason, nil)
	})
}

func (r *ManagerRunner) finishFailed(ctx context.Context, job domain.Job, reason string) error {
	return r.Service.Store.Write(ctx, func(tx app.WriteTx) error {
		sr, sErr := tx.ScanRun(job.ID)
		if sErr == nil {
			sr.Stage = "complete"
			sr.UpdatedAt = r.Service.now()
			_ = tx.UpdateScanRun(sr)
		}
		return tx.FinishJob(job.ID, job.AttemptGeneration, reason, nil)
	})
}
