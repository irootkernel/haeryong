package manager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"haeryong.local/haeryong/internal/application/scan"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

const managerAttemptFactsKind = "manager_attempt_facts"

// RecordAttemptFacts durably records server-observed safety facts for a manager
// attempt (such as recorded web search or ending without final output).
// Model tool arguments can never write or clear these facts.
func (s *Service) RecordAttemptFacts(ctx context.Context, attemptID string, facts domain.ManagerAttemptFacts) error {
	if !domain.ValidManagerAttemptID(attemptID) {
		return domain.ErrInvalidTarget
	}
	facts.AttemptID = attemptID
	return s.Store.Write(ctx, func(tx app.WriteTx) error {
		var expected int64
		existing, err := tx.ResourceRow(managerAttemptFactsKind, attemptID)
		if err == nil {
			expected = existing.Revision
			var prev domain.ManagerAttemptFacts
			if json.Unmarshal(existing.Value, &prev) == nil {
				// Sticky safety flags: once recorded for an attempt, web search or
				// no-final-output can never be cleared, and ended_without_output always
				// supersedes has_final_output.
				facts.WebSearchRecorded = facts.WebSearchRecorded || prev.WebSearchRecorded
				facts.EndedWithoutOutput = facts.EndedWithoutOutput || prev.EndedWithoutOutput
				if facts.EndedWithoutOutput {
					facts.HasFinalOutput = false
				} else {
					facts.HasFinalOutput = facts.HasFinalOutput || prev.HasFinalOutput
				}
			}
		} else if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		raw, err := json.Marshal(facts)
		if err != nil {
			return err
		}
		_, err = tx.MutateResource(domain.Resource{
			Kind:  managerAttemptFactsKind,
			ID:    attemptID,
			Value: raw,
		}, expected, "manager.attempt_facts_recorded")
		return err
	})
}

func loadAttemptFactsTx(tx app.WriteTx, attemptID string, run *domain.ScanRun) domain.ManagerAttemptFacts {
	out := domain.ManagerAttemptFacts{AttemptID: attemptID}
	if attemptID != "" {
		if res, err := tx.ResourceRow(managerAttemptFactsKind, attemptID); err == nil {
			var stored domain.ManagerAttemptFacts
			if json.Unmarshal(res.Value, &stored) == nil {
				out.WebSearchRecorded = stored.WebSearchRecorded
				out.EndedWithoutOutput = stored.EndedWithoutOutput
				out.HasFinalOutput = stored.HasFinalOutput && !stored.EndedWithoutOutput
			}
		}
	}
	if run != nil && run.RequestedScope.WebSearch {
		out.WebSearchRecorded = true
	}
	return out
}

// HoldAttemptFindings records ended_without_output for attemptID and holds all
// proposed findings from that attempt so they are never auto-applied.
func (s *Service) HoldAttemptFindings(ctx context.Context, attemptID string) (int, error) {
	if !domain.ValidManagerAttemptID(attemptID) {
		return 0, domain.ErrInvalidTarget
	}
	if err := s.RecordAttemptFacts(ctx, attemptID, domain.ManagerAttemptFacts{EndedWithoutOutput: true}); err != nil {
		return 0, err
	}
	held := 0
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		findings, err := tx.ListFindingsByAttempt(attemptID)
		if err != nil {
			return err
		}
		now := s.now()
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
			held++
		}
		return nil
	})
	return held, err
}

func checkManagerJobNotCancelled(tx app.WriteTx, cred domain.ManagerCredential) error {
	scanJobID := ""
	if cred.ScanJobID != nil {
		scanJobID = *cred.ScanJobID
	}
	if scanJobID == "" && cred.AttemptID != "" {
		if latest, err := tx.ManagerCredentialByAttempt(cred.AttemptID); err == nil && latest.ScanJobID != nil {
			scanJobID = *latest.ScanJobID
		}
	}
	if scanJobID == "" {
		return nil
	}
	j, err := tx.Job(scanJobID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		return err
	}
	if j.CancelRequested || j.State == "cancelled" {
		return domain.ErrManagerCancelled
	}
	return nil
}

func resolveManagerPersona(cfg domain.Configuration, requested string, projectIDs []string) (domain.ResolvedPersona, error) {
	var parsed struct {
		Personas domain.PersonasConfig `json:"personas"`
		Projects map[string]struct {
			PersonaIDs       []string `json:"persona_ids"`
			DefaultPersonaID *string  `json:"default_persona_id"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(cfg.Value, &parsed); err != nil {
		return domain.ResolvedPersona{}, err
	}
	var projCfg domain.ProjectPersonasConfig
	if len(projectIDs) == 1 {
		if p, ok := parsed.Projects[projectIDs[0]]; ok {
			projCfg = domain.ProjectPersonasConfig{
				PersonaIDs:       p.PersonaIDs,
				DefaultPersonaID: p.DefaultPersonaID,
			}
		}
	}
	return domain.ResolvePersona(parsed.Personas, projCfg, requested)
}

func managerScopeHash(scopeKind string, projectIDs []string, personaID string, webSearch bool, perms map[string]int64, policy domain.ScanPolicySnapshot) string {
	pol := policy
	pol.Schedule = nil
	pol.ScheduleOverridden = false
	sorted := append([]string(nil), projectIDs...)
	sort.Strings(sorted)
	return domain.ManagementDigest([]any{
		"manager_run",
		scopeKind,
		sorted,
		personaID,
		webSearch,
		perms,
		pol,
	})
}

func (s *Service) admitManagerRunTx(tx app.WriteTx, ownerID, authEpoch string, cfg domain.Configuration, req domain.ManagerRunRequest, now string) (domain.ManagerRunResult, error) {
	origin := req.Origin
	if origin == "" {
		origin = "manual"
	}
	out := domain.ManagerRunResult{
		Origin:         origin,
		ConfigRevision: cfg.Revision,
		Jobs:           []domain.ManagerRunJobResult{},
	}

	// Deduplicate and verify target projects are active.
	seen := map[string]bool{}
	projects := make([]string, 0, len(req.ProjectIDs))
	for _, raw := range req.ProjectIDs {
		pid := strings.TrimSpace(raw)
		if pid == "" || seen[pid] {
			continue
		}
		sc, err := tx.Scope(pid)
		if err != nil {
			return out, err
		}
		if sc.Project.Lifecycle != "active" {
			return out, domain.ErrNotFound
		}
		seen[pid] = true
		projects = append(projects, pid)
	}
	sort.Strings(projects)

	if len(projects) == 0 && !req.IncludeLibrary {
		return out, fmt.Errorf("%w: at least one project_id or include_library is required", domain.ErrInvalidTarget)
	}

	type targetJob struct {
		scopeKind  string
		projectID  string
		projectIDs []string
	}
	var targets []targetJob
	for _, pid := range projects {
		targets = append(targets, targetJob{
			scopeKind:  "project",
			projectID:  pid,
			projectIDs: []string{pid},
		})
	}
	if req.IncludeLibrary {
		// H3: A library-wide job always spans all active projects, independent of req.ProjectIDs.
		libSeen := map[string]bool{}
		libProjects := make([]string, 0)
		afterU, afterID := "", ""
		for {
			rows, err := tx.QueryProjects(domain.CredentialScope{Kind: "owner"}, afterU, afterID, 256)
			if err != nil {
				return out, err
			}
			if len(rows) == 0 {
				break
			}
			for _, p := range rows {
				afterU, afterID = p.UpdatedAt, p.ID
				if p.Lifecycle == "active" && !libSeen[p.ID] {
					libSeen[p.ID] = true
					libProjects = append(libProjects, p.ID)
				}
			}
			if len(rows) < 256 {
				break
			}
		}
		sort.Strings(libProjects)
		targets = append(targets, targetJob{
			scopeKind:  "library",
			projectIDs: libProjects,
		})
	}

	// H2: Pre-validate and prepare ALL targets before creating any job or scan_run
	// so partial failures never leave orphan jobs behind. Excess jobs queue cleanly
	// as state='queued' per TASK-009-03 (max_concurrent_ai_jobs bounds dispatch concurrency).
	type preparedTarget struct {
		target     targetJob
		personaID  string
		providerID string
		policy     domain.ScanPolicySnapshot
		perms      map[string]int64
		scopeHash  string
		coalesced  *domain.Job
	}
	dolgCfg, dolgErr := domain.ExtractDolgoraeConfig(cfg.Value)
	prepared := make([]preparedTarget, 0, len(targets))
	for _, t := range targets {
		resolvedPersona, err := resolveManagerPersona(cfg, req.PersonaID, t.projectIDs)
		if err != nil {
			return out, err
		}
		personaID := resolvedPersona.PersonaID
		providerID := ""
		if dolgErr == nil {
			selected, pErr := domain.ResolveProviderForSession(dolgCfg, domain.SessionKindManager, resolvedPersona.Driver)
			if pErr != nil {
				return out, pErr
			}
			providerID = selected
		}
		policy, err := scan.ResolveEffectivePolicy(cfg, t.projectIDs, "")
		if err != nil {
			return out, err
		}
		perms := make(map[string]int64, len(t.projectIDs))
		for _, pid := range t.projectIDs {
			sc, err := tx.Scope(pid)
			if err != nil {
				return out, err
			}
			perms[pid] = sc.Project.PermissionsRevision
		}
		scopeHash := managerScopeHash(t.scopeKind, t.projectIDs, personaID, req.WebSearch, perms, policy)
		var existing *domain.Job
		if activeJob, found, err := tx.ActiveCoalescedScan(scopeHash); err != nil {
			return out, err
		} else if found && activeJob.ID != "" && !activeJob.CancelRequested {
			jCopy := activeJob
			existing = &jCopy
		}
		prepared = append(prepared, preparedTarget{
			target:     t,
			personaID:  personaID,
			providerID: providerID,
			policy:     policy,
			perms:      perms,
			scopeHash:  scopeHash,
			coalesced:  existing,
		})
	}

	for _, pt := range prepared {
		t := pt.target
		if pt.coalesced != nil {
			out.Jobs = append(out.Jobs, domain.ManagerRunJobResult{
				JobID:      pt.coalesced.ID,
				ScopeKind:  t.scopeKind,
				ProjectID:  t.projectID,
				ProjectIDs: t.projectIDs,
				PersonaID:  pt.personaID,
				ProviderID: pt.providerID,
				WebSearch:  req.WebSearch,
				State:      pt.coalesced.State,
				Coalesced:  true,
				ScopeHash:  pt.scopeHash,
			})
			continue
		}
		jobID, err := service.NewID()
		if err != nil {
			return out, err
		}
		scopeMap := map[string]any{
			"principal_id":     ownerID,
			"auth_epoch":       authEpoch,
			"origin":           "manager_run",
			"run_kind":         "manager",
			"admission_origin": origin,
			"scope_kind":       t.scopeKind,
			"project_ids":      t.projectIDs,
			"persona_id":       pt.personaID,
			"web_search":       req.WebSearch,
			"credential_scope": domain.CredentialScope{Kind: "owner"},
		}
		if pt.providerID != "" {
			scopeMap["provider_id"] = pt.providerID
		}
		if t.projectID != "" {
			scopeMap["project_id"] = t.projectID
		}
		if req.ScheduleKey != "" {
			scopeMap["schedule_key"] = req.ScheduleKey
		}
		if req.OccurrenceID != "" {
			scopeMap["occurrence_id"] = req.OccurrenceID
		}
		scopeJSON, _ := json.Marshal(scopeMap)
		if err := tx.CreateJob(domain.Job{
			ID:             jobID,
			Kind:           "scan",
			Scope:          scopeJSON,
			ConfigRevision: cfg.Revision,
			Permissions:    pt.perms,
		}); err != nil {
			return out, err
		}
		reqScope := domain.ScanRequestedScope{
			Scope:      map[bool]string{true: "all_allowed_projects", false: "selected_projects"}[t.scopeKind == "library"],
			ProjectIDs: t.projectIDs,
			Depth:      pt.policy.Depth,
			RunKind:    "manager",
			PersonaID:  pt.personaID,
			WebSearch:  req.WebSearch,
		}
		run := domain.ScanRun{
			JobID:                jobID,
			PrincipalID:          ownerID,
			AuthKind:             "owner",
			ScopeHash:            pt.scopeHash,
			RequestedScope:       reqScope,
			EffectivePolicy:      pt.policy,
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: pt.perms,
			Stage:                "inventory",
			EnumerationComplete:  false,
			CapturedAt:           now,
			UpdatedAt:            now,
		}
		if err := tx.CreateScanRun(run, nil); err != nil {
			return out, err
		}
		out.Jobs = append(out.Jobs, domain.ManagerRunJobResult{
			JobID:      jobID,
			ScopeKind:  t.scopeKind,
			ProjectID:  t.projectID,
			ProjectIDs: t.projectIDs,
			PersonaID:  pt.personaID,
			ProviderID: pt.providerID,
			WebSearch:  req.WebSearch,
			State:      "queued",
			Coalesced:  false,
			ScopeHash:  pt.scopeHash,
		})
	}
	return out, nil
}

// AdmitManagerRun admits a manual manager run: one session job per target project
// and, when IncludeLibrary is true, one library-wide job. Equivalent active runs
// coalesce via ActiveCoalescedScan; excess jobs queue as state='queued' with
// concurrency bounded at dispatch time (TASK-009-03).
func (s *Service) AdmitManagerRun(ctx context.Context, ownerPrincipalID string, req domain.ManagerRunRequest) (domain.ManagerRunResult, error) {
	if req.Origin == "" {
		req.Origin = "manual"
	}
	var out domain.ManagerRunResult
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		authState, err := tx.AuthState()
		if err != nil {
			return err
		}
		if ownerPrincipalID != "" && ownerPrincipalID != authState.OwnerID {
			return domain.ErrDenied
		}
		hold, err := tx.RecoveryHold()
		if err != nil {
			return err
		}
		if hold != nil && hold.State != "reviewed" {
			return domain.ErrPrecondition
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		out, err = s.admitManagerRunTx(tx, authState.OwnerID, authState.AuthEpoch, cfg, req, s.now())
		return err
	})
	return out, err
}

// AdmitManagerRunIdempotent wraps AdmitManagerRun in the standard operation
// receipt pipeline so HTTP retries replay cleanly and GET /api/v1/operations/{id}
// reports the committed outcome.
func (s *Service) AdmitManagerRunIdempotent(ctx context.Context, auth app.Authority, opReq domain.Request, ownerPrincipalID string, req domain.ManagerRunRequest) (domain.Response, error) {
	if auth == nil {
		return domain.Response{}, domain.ErrDenied
	}
	if resp, found, err := app.Replay(ctx, s.Store, auth, opReq); err != nil || found {
		return resp, err
	}
	if req.Origin == "" {
		req.Origin = "manual"
	}
	return app.Execute(ctx, s.Store, auth, opReq, nil, func(tx app.WriteTx, _ domain.Receipt) (domain.Response, error) {
		authState, err := tx.AuthState()
		if err != nil {
			return domain.Response{}, err
		}
		if ownerPrincipalID != "" && ownerPrincipalID != authState.OwnerID {
			return domain.Response{}, domain.ErrDenied
		}
		hold, err := tx.RecoveryHold()
		if err != nil {
			return domain.Response{}, err
		}
		if hold != nil && hold.State != "reviewed" {
			return domain.Response{}, domain.ErrPrecondition
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return domain.Response{}, err
		}
		res, err := s.admitManagerRunTx(tx, authState.OwnerID, authState.AuthEpoch, cfg, req, s.now())
		if err != nil {
			return domain.Response{}, err
		}
		body, _ := json.Marshal(res)
		return domain.Response{Status: 202, Body: body}, nil
	})
}

// AdmitScheduledManagerRun satisfies scan.Service.OnManagerScheduleDue so the
// existing maintenance_schedules evaluator admits manager runs cleanly.
func (s *Service) AdmitScheduledManagerRun(
	ctx context.Context,
	sched domain.MaintenanceScheduleState,
	targetProjects []string,
	includeLibrary bool,
	occurrenceID, firstDueStr, nowStr string,
	nextDuePtr *string,
	coalescedMissedCount, elapsedSteps int,
	uncheckedWindow *domain.ScheduleUncheckedWindow,
) (bool, error) {
	admitted := false
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		hold, err := tx.RecoveryHold()
		if err != nil {
			return err
		}
		if hold != nil && hold.State != "reviewed" {
			return nil
		}
		persisted, found, err := tx.MaintenanceSchedule(sched.ScheduleKey)
		if err != nil || !found || persisted.NextDueAt == nil || *persisted.NextDueAt != firstDueStr {
			return err
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		// L3: Re-check config revision and SpecHash inside the commit transaction.
		if persisted.ConfigRevision != cfg.Revision || persisted.SpecHash != sched.SpecHash || cfg.Revision != sched.ConfigRevision {
			return nil
		}
		authState, err := tx.AuthState()
		if err != nil {
			return err
		}
		recordOcc := func(outcome, reason, jobID string) error {
			occ := domain.ScheduleOccurrence{
				OccurrenceID:         occurrenceID,
				ScheduleKey:          sched.ScheduleKey,
				ConfigRevision:       cfg.Revision,
				ScheduledDueAt:       firstDueStr,
				TriggeredAt:          nowStr,
				Outcome:              outcome,
				Reason:               reason,
				JobID:                jobID,
				OperationID:          occurrenceID,
				CoalescedMissedCount: coalescedMissedCount,
				MissedDueCount:       elapsedSteps,
			}
			if uncheckedWindow != nil {
				occ.UncheckedFromAt = uncheckedWindow.FromAt
				occ.FirstMissedDueAt = uncheckedWindow.FirstMissedDueAt
				occ.UncheckedToAt = uncheckedWindow.ToAt
				occ.UncheckedReason = uncheckedWindow.Reason
			}
			if err := tx.RecordScheduleOccurrence(occ); err != nil {
				return err
			}
			persisted.NextDueAt = nextDuePtr
			persisted.LastCheckedAt = &nowStr
			persisted.LastTriggeredAt = &nowStr
			persisted.LastOccurrenceID = &occurrenceID
			if jobID != "" {
				persisted.LastJobID = &jobID
			}
			persisted.LastOutcome = outcome
			persisted.LastCoalescedCount = coalescedMissedCount
			if uncheckedWindow != nil {
				persisted.UncheckedFromAt = uncheckedWindow.FromAt
				persisted.FirstMissedDueAt = uncheckedWindow.FirstMissedDueAt
				persisted.UncheckedToAt = uncheckedWindow.ToAt
				persisted.MissedDueCount = uncheckedWindow.MissedDueCount
				persisted.UncheckedReason = uncheckedWindow.Reason
			} else {
				persisted.UncheckedFromAt = ""
				persisted.FirstMissedDueAt = ""
				persisted.UncheckedToAt = ""
				persisted.MissedDueCount = 0
				persisted.UncheckedReason = ""
			}
			persisted.UpdatedAt = nowStr
			return tx.UpsertMaintenanceSchedule(persisted)
		}
		if len(targetProjects) == 0 {
			return recordOcc("skipped_empty_scope", "empty_scope", "")
		}
		res, err := s.admitManagerRunTx(tx, authState.OwnerID, authState.AuthEpoch, cfg, domain.ManagerRunRequest{
			ProjectIDs:     targetProjects,
			IncludeLibrary: includeLibrary,
			Origin:         "schedule",
			ScheduleKey:    sched.ScheduleKey,
			OccurrenceID:   occurrenceID,
		}, nowStr)
		if err != nil {
			if errors.Is(err, domain.ErrManagerBudgetExhausted) || errors.Is(err, domain.ErrInvalidTarget) || errors.Is(err, domain.ErrNotFound) {
				return recordOcc("failed_admission", err.Error(), "")
			}
			return err
		}
		if len(res.Jobs) == 0 {
			return recordOcc("skipped_no_targets", "no_eligible_targets", "")
		}
		allCoalesced := true
		for _, j := range res.Jobs {
			if !j.Coalesced {
				allCoalesced = false
				break
			}
		}
		outcome := "triggered"
		if allCoalesced {
			outcome = "coalesced_active"
		}
		admitted = !allCoalesced
		return recordOcc(outcome, "", res.Jobs[0].JobID)
	})
	return admitted, err
}

// CancelManagerJob cancels a manager session job via the existing stop fence.
func (s *Service) CancelManagerJob(ctx context.Context, jobID string) (domain.Job, error) {
	var out domain.Job
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		j, err := tx.CancelJob(jobID)
		if err != nil {
			return err
		}
		if j.State == "queued" || j.State == "paused" || j.State == "interrupted" {
			if err := tx.ConfirmStop(jobID, j.AttemptGeneration); err != nil {
				return err
			}
			j, err = tx.Job(jobID)
			if err != nil {
				return err
			}
		}
		out = j
		return nil
	})
	return out, err
}
