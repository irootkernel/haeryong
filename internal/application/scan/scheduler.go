package scan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

const (
	NormalPollTolerance     = 5 * time.Second
	OverdueLatencyTolerance = 5 * time.Second
	HeartbeatInterval       = 60 * time.Second
)

// scheduledOwnerAuthority is an unexported package-private app.Authority
// confined strictly to internal scheduled scan admissions in package scan.
// Public HTTP, CLI, and native bearer endpoints never construct or reach it.
type scheduledOwnerAuthority struct {
	ownerID   string
	authEpoch string
	scope     domain.CredentialScope
}

func (a scheduledOwnerAuthority) Authorize(_ context.Context, r domain.Request) error {
	if a.ownerID == "" || a.authEpoch == "" || a.scope.Kind != "owner" {
		return domain.ErrDenied
	}
	if r.Key.PrincipalID != a.ownerID || r.Key.OperationID == "" {
		return domain.ErrDenied
	}
	if r.Method != "POST" || r.Target != "/api/v1/scans" {
		return domain.ErrDenied
	}
	return nil
}

func (a scheduledOwnerAuthority) AuthorizeWrite(ctx context.Context, tx app.WriteTx, r domain.Request) error {
	if err := a.Authorize(ctx, r); err != nil {
		return err
	}
	state, err := tx.AuthState()
	if err != nil {
		return err
	}
	if state.OwnerID == "" || state.OwnerID != a.ownerID || state.OwnerID != r.Key.PrincipalID || state.AuthEpoch != a.authEpoch {
		return domain.ErrDenied
	}
	hold, err := tx.RecoveryHold()
	if err != nil {
		return err
	}
	if hold != nil && hold.State != "reviewed" {
		return domain.ErrPrecondition
	}
	return nil
}

func (a scheduledOwnerAuthority) Filter(ctx context.Context, r domain.Request, resp domain.Response) (domain.Response, error) {
	if err := a.Authorize(ctx, r); err != nil {
		return domain.Response{}, err
	}
	return resp, nil
}

func DeterministicOccurrenceID(scheduleKey string, configRevision int64, scheduledDueAtUTC string) string {
	raw := "haeryong:schedule_occurrence:v1|" + scheduleKey + "|" + strconv.FormatInt(configRevision, 10) + "|" + scheduledDueAtUTC
	sum := sha256.Sum256([]byte(raw))
	b := sum[:16]
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func ComputeScheduleSpecHash(scheduleKey, mode string, intervalSeconds int64, cronExpr, tzName, coalescePolicy string, targetProjects []string) string {
	projs := append([]string(nil), targetProjects...)
	sort.Strings(projs)
	raw := fmt.Sprintf("%s|%s|%d|%s|%s|%s|%s",
		scheduleKey,
		mode,
		intervalSeconds,
		strings.TrimSpace(cronExpr),
		strings.TrimSpace(tzName),
		coalescePolicy,
		strings.Join(projs, ","),
	)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

type configuredScheduleSpec struct {
	ScheduleKey         string
	ScopeKind           string
	ProjectID           string
	Mode                string
	IntervalSeconds     int64
	CronExpr            string
	Timezone            string
	CoalescePolicy      string
	SpecHash            string
	ConfigRevision      int64
	EffectivePolicy     domain.ScanPolicySnapshot
	EffectivePolicyJSON json.RawMessage
	TargetProjects      []string
}

func resolveConfiguredScheduleSpecs(tx app.WriteTx, cfg domain.Configuration) ([]configuredScheduleSpec, error) {
	var parsed struct {
		Maintenance struct {
			Schedule struct {
				Mode            string  `json:"mode"`
				IntervalSeconds *int64  `json:"interval_seconds"`
				Cron            *string `json:"cron"`
				Timezone        string  `json:"timezone"`
			} `json:"schedule"`
			Scope      string   `json:"scope"`
			ProjectIDs []string `json:"project_ids"`
			MissedRuns string   `json:"missed_runs"`
		} `json:"maintenance"`
		Projects map[string]struct {
			Maintenance *struct {
				Schedule json.RawMessage `json:"schedule"`
			} `json:"maintenance"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(cfg.Value, &parsed); err != nil {
		return nil, err
	}

	var inScopeProjects []string
	inScopeSet := map[string]bool{}
	ownerScope := domain.CredentialScope{Kind: "owner"}
	if parsed.Maintenance.Scope == "all_allowed_projects" {
		afterUpdated, afterID := "", ""
		for {
			projs, err := tx.QueryProjects(ownerScope, afterUpdated, afterID, 256)
			if err != nil {
				return nil, err
			}
			if len(projs) == 0 {
				break
			}
			for _, p := range projs {
				afterUpdated = p.UpdatedAt
				afterID = p.ID
				if p.Lifecycle == "active" && !inScopeSet[p.ID] {
					inScopeSet[p.ID] = true
					inScopeProjects = append(inScopeProjects, p.ID)
				}
			}
		}
	} else {
		for _, pid := range normalizeIDSlice("", parsed.Maintenance.ProjectIDs) {
			ps, err := tx.Scope(pid)
			if err == nil && ps.Project.Lifecycle == "active" && !inScopeSet[pid] {
				inScopeSet[pid] = true
				inScopeProjects = append(inScopeProjects, pid)
			}
		}
	}
	sort.Strings(inScopeProjects)

	// A project schedule override is active only when the project is within the
	// library's maintenance.scope ceiling (never widening library selected_projects).
	overriddenProjects := map[string]bool{}
	var sortedOverridden []string
	for _, pid := range inScopeProjects {
		pCfg, exists := parsed.Projects[pid]
		if exists && pCfg.Maintenance != nil && len(pCfg.Maintenance.Schedule) > 0 && string(pCfg.Maintenance.Schedule) != "null" {
			overriddenProjects[pid] = true
			sortedOverridden = append(sortedOverridden, pid)
		}
	}
	sort.Strings(sortedOverridden)

	var libraryTargetProjects []string
	for _, pid := range inScopeProjects {
		if !overriddenProjects[pid] {
			libraryTargetProjects = append(libraryTargetProjects, pid)
		}
	}

	libPolicy, err := ResolveEffectivePolicy(cfg, nil, "")
	if err != nil {
		return nil, err
	}
	libPolicy.ProjectIDs = append([]string(nil), libraryTargetProjects...)
	libPolicyJSON, _ := json.Marshal(libPolicy)

	libMode := "manual"
	var libInterval int64
	var libCron string
	libTZ := "UTC"
	if libPolicy.Schedule != nil {
		if libPolicy.Schedule.Mode != "" {
			libMode = libPolicy.Schedule.Mode
		}
		if libPolicy.Schedule.IntervalSeconds != nil {
			libInterval = *libPolicy.Schedule.IntervalSeconds
		}
		if libPolicy.Schedule.Cron != nil {
			libCron = strings.TrimSpace(*libPolicy.Schedule.Cron)
		}
		if libPolicy.Schedule.Timezone != "" {
			libTZ = libPolicy.Schedule.Timezone
		}
	}
	coalescePolicy := libPolicy.MissedRuns
	if coalescePolicy == "" {
		coalescePolicy = "coalesce_one"
	}
	libRunKind := ""
	if libPolicy.Schedule != nil && libPolicy.Schedule.RunKind == "manager" {
		libRunKind = "manager"
	}
	libSpecKey := "library"
	if libRunKind == "manager" {
		libSpecKey = "library#manager"
	}
	libSpecHash := ComputeScheduleSpecHash(libSpecKey, libMode, libInterval, libCron, libTZ, coalescePolicy, libraryTargetProjects)
	specs := []configuredScheduleSpec{
		{
			ScheduleKey:         "library",
			ScopeKind:           "library",
			ProjectID:           "",
			Mode:                libMode,
			IntervalSeconds:     libInterval,
			CronExpr:            libCron,
			Timezone:            libTZ,
			CoalescePolicy:      coalescePolicy,
			SpecHash:            libSpecHash,
			ConfigRevision:      cfg.Revision,
			EffectivePolicy:     libPolicy,
			EffectivePolicyJSON: libPolicyJSON,
			TargetProjects:      libraryTargetProjects,
		},
	}

	for _, pid := range sortedOverridden {
		projPolicy, err := ResolveEffectivePolicy(cfg, []string{pid}, "")
		if err != nil {
			return nil, err
		}
		projPolicyJSON, _ := json.Marshal(projPolicy)
		pMode := "manual"
		var pInterval int64
		var pCron string
		pTZ := libTZ
		if projPolicy.Schedule != nil {
			if projPolicy.Schedule.Mode != "" {
				pMode = projPolicy.Schedule.Mode
			}
			if projPolicy.Schedule.IntervalSeconds != nil {
				pInterval = *projPolicy.Schedule.IntervalSeconds
			}
			if projPolicy.Schedule.Cron != nil {
				pCron = strings.TrimSpace(*projPolicy.Schedule.Cron)
			}
			if projPolicy.Schedule.Timezone != "" {
				pTZ = projPolicy.Schedule.Timezone
			}
		}
		pCoalesce := projPolicy.MissedRuns
		if pCoalesce == "" {
			pCoalesce = "coalesce_one"
		}
		sKey := "project:" + pid
		pSpecKey := sKey
		if projPolicy.Schedule != nil && projPolicy.Schedule.RunKind == "manager" {
			pSpecKey = sKey + "#manager"
		}
		pSpecHash := ComputeScheduleSpecHash(pSpecKey, pMode, pInterval, pCron, pTZ, pCoalesce, []string{pid})
		specs = append(specs, configuredScheduleSpec{
			ScheduleKey:         sKey,
			ScopeKind:           "project",
			ProjectID:           pid,
			Mode:                pMode,
			IntervalSeconds:     pInterval,
			CronExpr:            pCron,
			Timezone:            pTZ,
			CoalescePolicy:      pCoalesce,
			SpecHash:            pSpecHash,
			ConfigRevision:      cfg.Revision,
			EffectivePolicy:     projPolicy,
			EffectivePolicyJSON: projPolicyJSON,
			TargetProjects:      []string{pid},
		})
	}
	return specs, nil
}

func (s *Service) nowUTC() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) NotifyScheduleChanged() {
	s.schedMu.Lock()
	s.forceCheck = true
	s.schedMu.Unlock()
	if s.Wake != nil {
		s.Wake()
	}
}

func (s *Service) RecordPollTick(at time.Time) {
	s.schedMu.Lock()
	s.startupReconciled = true
	s.prevPoll = at.UTC()
	s.lastCheckWall = at.UTC()
	s.schedMu.Unlock()
}

// SyncSchedules synchronizes persisted maintenance_schedules with the current
// committed configuration. When a schedule's effective spec_hash is unchanged,
// its basis_at and next_due_at are preserved across unrelated config_revision
// updates; when the spec is new or changed, basis_at is set to nowUTC and
// next_due_at is computed strictly in the future (> nowUTC).
func (s *Service) SyncSchedules(ctx context.Context) error {
	nowUTC := s.nowUTC()
	var hasAlreadyDue bool
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		hasAlreadyDue, e = s.syncSchedulesTx(ctx, tx, nowUTC)
		return e
	})
	if err != nil {
		return err
	}
	s.schedMu.Lock()
	s.forceCheck = true
	if !hasAlreadyDue && !s.startupReconciled {
		s.startupReconciled = true
		s.prevPoll = nowUTC
	}
	s.schedMu.Unlock()
	return nil
}

func (s *Service) syncSchedulesTx(ctx context.Context, tx app.WriteTx, nowUTC time.Time) (bool, error) {
	cfg, err := tx.Configuration()
	if err != nil {
		return false, err
	}
	specs, err := resolveConfiguredScheduleSpecs(tx, cfg)
	if err != nil {
		return false, err
	}
	activeKeys := make([]string, 0, len(specs))
	for _, sp := range specs {
		activeKeys = append(activeKeys, sp.ScheduleKey)
	}
	if err := tx.DeleteStaleMaintenanceSchedules(activeKeys); err != nil {
		return false, err
	}

	nowStr := nowUTC.Format(time.RFC3339Nano)
	hasAlreadyDue := false
	for _, sp := range specs {
		existing, found, err := tx.MaintenanceSchedule(sp.ScheduleKey)
		if err != nil {
			return false, err
		}
		state := domain.MaintenanceScheduleState{
			ScheduleKey:         sp.ScheduleKey,
			ScopeKind:           sp.ScopeKind,
			ProjectID:           sp.ProjectID,
			Mode:                sp.Mode,
			IntervalSeconds:     sp.IntervalSeconds,
			CronExpr:            sp.CronExpr,
			Timezone:            sp.Timezone,
			CoalescePolicy:      sp.CoalescePolicy,
			SpecHash:            sp.SpecHash,
			ConfigRevision:      sp.ConfigRevision,
			EffectivePolicyJSON: sp.EffectivePolicyJSON,
			BasisAt:             nowStr,
			LastCheckedAt:       &nowStr,
			UpdatedAt:           nowStr,
		}
		if found {
			state.LastCheckedAt = existing.LastCheckedAt
			if state.LastCheckedAt == nil {
				state.LastCheckedAt = &nowStr
			}
			state.LastTriggeredAt = existing.LastTriggeredAt
			state.LastOccurrenceID = existing.LastOccurrenceID
			state.LastJobID = existing.LastJobID
			state.LastOutcome = existing.LastOutcome
			state.LastCoalescedCount = existing.LastCoalescedCount
			state.UncheckedFromAt = existing.UncheckedFromAt
			state.FirstMissedDueAt = existing.FirstMissedDueAt
			state.UncheckedToAt = existing.UncheckedToAt
			state.MissedDueCount = existing.MissedDueCount
			state.UncheckedReason = existing.UncheckedReason
		}

		if sp.Mode == "manual" {
			if found && existing.BasisAt != "" {
				state.BasisAt = existing.BasisAt
			}
			state.NextDueAt = nil
			if err := tx.UpsertMaintenanceSchedule(state); err != nil {
				return false, err
			}
			continue
		}

		// Preserve basis_at and next_due_at when effective spec_hash (or effective schedule tuple) is unchanged.
		sameTuple := found && (existing.SpecHash == sp.SpecHash ||
			(existing.Mode == sp.Mode && existing.IntervalSeconds == sp.IntervalSeconds &&
				strings.TrimSpace(existing.CronExpr) == strings.TrimSpace(sp.CronExpr) &&
				strings.TrimSpace(existing.Timezone) == strings.TrimSpace(sp.Timezone) &&
				existing.CoalescePolicy == sp.CoalescePolicy))
		if sameTuple && (existing.Mode == "interval" || existing.Mode == "calendar") && existing.NextDueAt != nil && *existing.NextDueAt != "" {
			state.BasisAt = existing.BasisAt
			state.NextDueAt = existing.NextDueAt
			if dueTime, parseErr := time.Parse(time.RFC3339Nano, *existing.NextDueAt); parseErr == nil && !nowUTC.Before(dueTime) {
				hasAlreadyDue = true
			}
			if err := tx.UpsertMaintenanceSchedule(state); err != nil {
				return false, err
			}
			continue
		}

		// Spec is new or changed: reset basis_at = nowUTC and compute future next_due_at > nowUTC.
		state.BasisAt = nowStr
		state.LastCheckedAt = &nowStr
		state.UncheckedFromAt = ""
		state.FirstMissedDueAt = ""
		state.UncheckedToAt = ""
		state.MissedDueCount = 0
		state.UncheckedReason = ""

		dueTime, foundDue, err := computeNextDue(ctx, sp.Mode, sp.IntervalSeconds, sp.CronExpr, sp.Timezone, nowUTC, nowUTC)
		if err != nil {
			return false, err
		}
		if !foundDue {
			state.NextDueAt = nil
			state.LastOutcome = "skipped_no_match_within_horizon"
			state.UncheckedReason = "no_match_within_horizon"
			occID := DeterministicOccurrenceID(sp.ScheduleKey, sp.ConfigRevision, nowStr)
			state.LastOccurrenceID = &occID
			occ := domain.ScheduleOccurrence{
				OccurrenceID:         occID,
				ScheduleKey:          sp.ScheduleKey,
				ConfigRevision:       sp.ConfigRevision,
				ScheduledDueAt:       nowStr,
				TriggeredAt:          nowStr,
				Outcome:              "skipped_no_match_within_horizon",
				Reason:               "no_match_within_horizon",
				OperationID:          occID,
				CoalescedMissedCount: 0,
				MissedDueCount:       1,
			}
			if err := tx.RecordScheduleOccurrence(occ); err != nil {
				return false, err
			}
		} else {
			dueStr := dueTime.UTC().Format(time.RFC3339Nano)
			state.NextDueAt = &dueStr
		}
		if err := tx.UpsertMaintenanceSchedule(state); err != nil {
			return false, err
		}
	}
	return hasAlreadyDue, nil
}

func computeNextDue(ctx context.Context, mode string, intervalSeconds int64, cronExpr, tzName string, basisUTC, afterUTC time.Time) (time.Time, bool, error) {
	switch mode {
	case "interval":
		due, err := NextIntervalDueAfter(basisUTC, afterUTC, intervalSeconds)
		if errors.Is(err, ErrNoMatchWithinHorizon) {
			return time.Time{}, false, nil
		}
		if err != nil {
			return time.Time{}, false, err
		}
		return due, true, nil
	case "calendar":
		if tzName == "" {
			tzName = "UTC"
		}
		loc, err := time.LoadLocation(tzName)
		if err != nil {
			return time.Time{}, false, err
		}
		spec, err := ParseCronExpression(cronExpr)
		if err != nil {
			return time.Time{}, false, err
		}
		return NextCronDueAfter(ctx, spec, loc, afterUTC)
	default:
		return time.Time{}, false, nil
	}
}

func (s *Service) classifyUncheckedWindow(
	startupReconciled bool,
	prevPoll time.Time,
	sched domain.MaintenanceScheduleState,
	firstDueUTC, nowUTC time.Time,
	elapsedSteps int,
) *domain.ScheduleUncheckedWindow {
	if elapsedSteps < 1 {
		return nil
	}
	coalescedMissed := 0
	if elapsedSteps > 1 {
		coalescedMissed = elapsedSteps - 1
	}
	firstDueStr := firstDueUTC.UTC().Format(time.RFC3339Nano)
	nowStr := nowUTC.UTC().Format(time.RFC3339Nano)

	if !startupReconciled {
		fromAt := firstDueStr
		if sched.LastCheckedAt != nil && *sched.LastCheckedAt != "" {
			fromAt = *sched.LastCheckedAt
		} else if sched.BasisAt != "" {
			fromAt = sched.BasisAt
		}
		return &domain.ScheduleUncheckedWindow{
			ScheduleKey:          sched.ScheduleKey,
			FromAt:               fromAt,
			FirstMissedDueAt:     firstDueStr,
			ToAt:                 nowStr,
			MissedDueCount:       elapsedSteps,
			CoalescedMissedCount: coalescedMissed,
			Reason:               "service_stopped",
		}
	}

	effectivePrevPoll := prevPoll.UTC()
	if effectivePrevPoll.IsZero() {
		if sched.LastCheckedAt != nil && *sched.LastCheckedAt != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, *sched.LastCheckedAt); err == nil {
				effectivePrevPoll = parsed.UTC()
			}
		}
		if effectivePrevPoll.IsZero() {
			effectivePrevPoll = firstDueUTC.UTC()
		}
	}

	tickGap := nowUTC.Sub(effectivePrevPoll)
	overdueLag := nowUTC.Sub(firstDueUTC)

	if elapsedSteps == 1 && tickGap <= NormalPollTolerance && overdueLag <= OverdueLatencyTolerance {
		return nil
	}
	if tickGap > NormalPollTolerance {
		return &domain.ScheduleUncheckedWindow{
			ScheduleKey:          sched.ScheduleKey,
			FromAt:               effectivePrevPoll.Format(time.RFC3339Nano),
			FirstMissedDueAt:     firstDueStr,
			ToAt:                 nowStr,
			MissedDueCount:       elapsedSteps,
			CoalescedMissedCount: coalescedMissed,
			Reason:               "unobserved_poll_gap",
		}
	}

	fromAt := effectivePrevPoll.Format(time.RFC3339Nano)
	if effectivePrevPoll.After(firstDueUTC) {
		fromAt = firstDueStr
	}
	return &domain.ScheduleUncheckedWindow{
		ScheduleKey:          sched.ScheduleKey,
		FromAt:               fromAt,
		FirstMissedDueAt:     firstDueStr,
		ToAt:                 nowStr,
		MissedDueCount:       elapsedSteps,
		CoalescedMissedCount: coalescedMissed,
		Reason:               "scheduler_delayed",
	}
}

// EvaluateSchedules performs one full evaluation pass across all configured
// schedules at s.nowUTC().
func (s *Service) EvaluateSchedules(ctx context.Context) error {
	nowUTC := s.nowUTC()
	nowStr := nowUTC.Format(time.RFC3339Nano)

	s.schedMu.Lock()
	startupReconciled := s.startupReconciled
	prevPoll := s.prevPoll
	if s.pendingGap == nil {
		s.pendingGap = map[string]*domain.ScheduleUncheckedWindow{}
	}
	s.schedMu.Unlock()

	var (
		schedules  []domain.MaintenanceScheduleState
		specsByKey map[string]configuredScheduleSpec
		holdActive bool
	)

	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		specs, e := resolveConfiguredScheduleSpecs(tx, cfg)
		if e != nil {
			return e
		}
		specsByKey = make(map[string]configuredScheduleSpec, len(specs))
		for _, sp := range specs {
			specsByKey[sp.ScheduleKey] = sp
		}
		existing, e := tx.MaintenanceSchedules()
		if e != nil {
			return e
		}
		needSync := len(existing) == 0 || len(existing) != len(specs)
		if !needSync {
			for _, ex := range existing {
				sp, ok := specsByKey[ex.ScheduleKey]
				if !ok || ex.ConfigRevision != cfg.Revision || ex.SpecHash != sp.SpecHash {
					needSync = true
					break
				}
			}
		}
		if needSync {
			if _, e := s.syncSchedulesTx(ctx, tx, nowUTC); e != nil {
				return e
			}
			existing, e = tx.MaintenanceSchedules()
			if e != nil {
				return e
			}
		}
		schedules = existing

		hold, e := tx.RecoveryHold()
		if e != nil {
			return e
		}
		if hold != nil && hold.State != "reviewed" {
			holdActive = true
			for _, sched := range schedules {
				if (sched.Mode != "interval" && sched.Mode != "calendar") || sched.NextDueAt == nil || *sched.NextDueAt == "" {
					continue
				}
				firstDueUTC, parseErr := time.Parse(time.RFC3339Nano, *sched.NextDueAt)
				if parseErr != nil || nowUTC.Before(firstDueUTC) {
					continue
				}
				basisUTC, _ := time.Parse(time.RFC3339Nano, sched.BasisAt)
				if basisUTC.IsZero() {
					basisUTC = firstDueUTC
				}
				elapsedSteps, _, _, _ := CountDueSteps(ctx, sched.Mode, sched.IntervalSeconds, sched.CronExpr, sched.Timezone, basisUTC, firstDueUTC, nowUTC)
				if elapsedSteps < 1 {
					elapsedSteps = 1
				}
				coalescedMissed := 0
				if elapsedSteps > 1 {
					coalescedMissed = elapsedSteps - 1
				}
				fromAt := *sched.NextDueAt
				if sched.LastCheckedAt != nil && *sched.LastCheckedAt != "" {
					fromAt = *sched.LastCheckedAt
				} else if sched.BasisAt != "" {
					fromAt = sched.BasisAt
				}
				occID := DeterministicOccurrenceID(sched.ScheduleKey, sched.ConfigRevision, *sched.NextDueAt)
				occ := domain.ScheduleOccurrence{
					OccurrenceID:         occID,
					ScheduleKey:          sched.ScheduleKey,
					ConfigRevision:       sched.ConfigRevision,
					ScheduledDueAt:       *sched.NextDueAt,
					TriggeredAt:          nowStr,
					Outcome:              "paused_recovery_hold",
					Reason:               "recovery_hold",
					OperationID:          occID,
					CoalescedMissedCount: coalescedMissed,
					MissedDueCount:       elapsedSteps,
					UncheckedFromAt:      fromAt,
					FirstMissedDueAt:     *sched.NextDueAt,
					UncheckedToAt:        nowStr,
					UncheckedReason:      "recovery_hold",
				}
				if e := tx.RecordScheduleOccurrence(occ); e != nil {
					return e
				}
				sched.LastCheckedAt = &nowStr
				sched.LastOccurrenceID = &occID
				sched.LastOutcome = "paused_recovery_hold"
				sched.LastCoalescedCount = coalescedMissed
				sched.UncheckedFromAt = fromAt
				sched.FirstMissedDueAt = *sched.NextDueAt
				sched.UncheckedToAt = nowStr
				sched.MissedDueCount = elapsedSteps
				sched.UncheckedReason = "recovery_hold"
				sched.UpdatedAt = nowStr
				if e := tx.UpsertMaintenanceSchedule(sched); e != nil {
					return e
				}
			}
			return nil
		}

		// Update 60s heartbeat on non-due schedules.
		for _, sched := range schedules {
			if sched.NextDueAt != nil && *sched.NextDueAt != "" {
				if dueT, pe := time.Parse(time.RFC3339Nano, *sched.NextDueAt); pe == nil && !nowUTC.Before(dueT) {
					continue
				}
			}
			needHeartbeat := sched.LastCheckedAt == nil || *sched.LastCheckedAt == ""
			if !needHeartbeat {
				if lastT, pe := time.Parse(time.RFC3339Nano, *sched.LastCheckedAt); pe != nil || nowUTC.Sub(lastT) >= HeartbeatInterval {
					needHeartbeat = true
				}
			}
			if needHeartbeat {
				sched.LastCheckedAt = &nowStr
				sched.UpdatedAt = nowStr
				if e := tx.UpsertMaintenanceSchedule(sched); e != nil {
					return e
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.schedMu.Lock()
	if len(s.pendingGap) > 0 {
		activeOcc := make(map[string]bool, len(schedules))
		for _, sch := range schedules {
			if (sch.Mode == "interval" || sch.Mode == "calendar") && sch.NextDueAt != nil && *sch.NextDueAt != "" {
				activeOcc[DeterministicOccurrenceID(sch.ScheduleKey, sch.ConfigRevision, *sch.NextDueAt)] = true
			}
		}
		for occID := range s.pendingGap {
			if !activeOcc[occID] {
				delete(s.pendingGap, occID)
			}
		}
	}
	s.schedMu.Unlock()
	if holdActive {
		s.schedMu.Lock()
		s.prevPoll = nowUTC
		s.lastCheckWall = nowUTC
		s.forceCheck = false
		s.schedMu.Unlock()
		return nil
	}

	var woke bool
	for _, sched := range schedules {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if (sched.Mode != "interval" && sched.Mode != "calendar") || sched.NextDueAt == nil || *sched.NextDueAt == "" {
			continue
		}
		firstDueUTC, err := time.Parse(time.RFC3339Nano, *sched.NextDueAt)
		if err != nil || nowUTC.Before(firstDueUTC) {
			continue
		}
		spec, ok := specsByKey[sched.ScheduleKey]
		if !ok {
			continue
		}
		admittedJob, err := s.evaluateDueSchedule(ctx, sched, spec, firstDueUTC, nowUTC, startupReconciled, prevPoll)
		if err != nil {
			return err
		}
		if admittedJob {
			woke = true
		}
	}

	s.schedMu.Lock()
	s.startupReconciled = true
	s.prevPoll = nowUTC
	s.lastCheckWall = nowUTC
	s.forceCheck = false
	s.schedMu.Unlock()

	if woke && s.Wake != nil {
		s.Wake()
	}
	return nil
}

func applyUncheckedToSchedule(sched *domain.MaintenanceScheduleState, w *domain.ScheduleUncheckedWindow) {
	if w != nil {
		sched.UncheckedFromAt = w.FromAt
		sched.FirstMissedDueAt = w.FirstMissedDueAt
		sched.UncheckedToAt = w.ToAt
		sched.MissedDueCount = w.MissedDueCount
		sched.UncheckedReason = w.Reason
	} else {
		sched.UncheckedFromAt = ""
		sched.FirstMissedDueAt = ""
		sched.UncheckedToAt = ""
		sched.MissedDueCount = 0
		sched.UncheckedReason = ""
	}
}

func (s *Service) evaluateDueSchedule(
	ctx context.Context,
	sched domain.MaintenanceScheduleState,
	spec configuredScheduleSpec,
	firstDueUTC, nowUTC time.Time,
	startupReconciled bool,
	prevPoll time.Time,
) (bool, error) {
	firstDueStr := firstDueUTC.UTC().Format(time.RFC3339Nano)
	nowStr := nowUTC.UTC().Format(time.RFC3339Nano)
	expectedConfigRevision := sched.ConfigRevision
	expectedSpecHash := sched.SpecHash
	basisUTC, err := time.Parse(time.RFC3339Nano, sched.BasisAt)
	if err != nil || basisUTC.IsZero() {
		basisUTC = firstDueUTC
	}

	elapsedSteps, nextDueUTC, foundNext, err := CountDueSteps(ctx, sched.Mode, sched.IntervalSeconds, sched.CronExpr, sched.Timezone, basisUTC, firstDueUTC, nowUTC)
	if err != nil {
		return false, err
	}
	if elapsedSteps < 1 {
		elapsedSteps = 1
	}
	coalescedMissedCount := 0
	if elapsedSteps > 1 {
		coalescedMissedCount = elapsedSteps - 1
	}

	var nextDuePtr *string
	if foundNext {
		nd := nextDueUTC.UTC().Format(time.RFC3339Nano)
		nextDuePtr = &nd
	}

	occurrenceID := DeterministicOccurrenceID(sched.ScheduleKey, sched.ConfigRevision, firstDueStr)

	s.schedMu.Lock()
	uncheckedWindow := s.pendingGap[occurrenceID]
	if uncheckedWindow == nil {
		uncheckedWindow = s.classifyUncheckedWindow(startupReconciled, prevPoll, sched, firstDueUTC, nowUTC, elapsedSteps)
		if uncheckedWindow != nil {
			s.pendingGap[occurrenceID] = uncheckedWindow
		}
	} else {
		updated := *uncheckedWindow
		updated.ToAt = nowStr
		updated.MissedDueCount = elapsedSteps
		updated.CoalescedMissedCount = coalescedMissedCount
		uncheckedWindow = &updated
		s.pendingGap[occurrenceID] = uncheckedWindow
	}
	s.schedMu.Unlock()

	clearPendingGap := func() {
		s.schedMu.Lock()
		delete(s.pendingGap, occurrenceID)
		s.schedMu.Unlock()
	}

	recordNonJobOutcome := func(tx app.WriteTx, outcome, reason string) error {
		hold, err := tx.RecoveryHold()
		if err != nil {
			return err
		}
		if hold != nil && hold.State != "reviewed" {
			return nil
		}
		liveCfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		if liveCfg.Revision != expectedConfigRevision {
			return nil
		}
		liveSpecs, err := resolveConfiguredScheduleSpecs(tx, liveCfg)
		if err != nil {
			return err
		}
		var matchedLiveSpec *configuredScheduleSpec
		for i := range liveSpecs {
			if liveSpecs[i].ScheduleKey == sched.ScheduleKey {
				matchedLiveSpec = &liveSpecs[i]
				break
			}
		}
		if matchedLiveSpec == nil || matchedLiveSpec.SpecHash != expectedSpecHash {
			return nil
		}
		if outcome == "skipped_empty_scope" && len(matchedLiveSpec.TargetProjects) != 0 {
			return nil
		}
		persisted, found, err := tx.MaintenanceSchedule(sched.ScheduleKey)
		if err != nil {
			return err
		}
		if !found || persisted.ConfigRevision != expectedConfigRevision || persisted.SpecHash != expectedSpecHash || persisted.NextDueAt == nil || *persisted.NextDueAt != firstDueStr {
			return nil
		}
		authState, err := tx.AuthState()
		if err != nil {
			return err
		}
		if authState.OwnerID == "" || authState.AuthEpoch == "" {
			return domain.ErrDenied
		}
		occ := domain.ScheduleOccurrence{
			OccurrenceID:         occurrenceID,
			ScheduleKey:          sched.ScheduleKey,
			ConfigRevision:       expectedConfigRevision,
			ScheduledDueAt:       firstDueStr,
			TriggeredAt:          nowStr,
			Outcome:              outcome,
			Reason:               reason,
			JobID:                "",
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
		persisted.LastOutcome = outcome
		persisted.LastCoalescedCount = coalescedMissedCount
		applyUncheckedToSchedule(&persisted, uncheckedWindow)
		if !foundNext && persisted.UncheckedReason == "" {
			persisted.UncheckedReason = "no_match_within_horizon"
		}
		persisted.UpdatedAt = nowStr
		sched = persisted
		return tx.UpsertMaintenanceSchedule(persisted)
	}

	if spec.EffectivePolicy.Schedule != nil && spec.EffectivePolicy.Schedule.RunKind == "manager" && s.OnManagerScheduleDue != nil {
		if len(spec.TargetProjects) == 0 {
			err := s.Store.Write(ctx, func(tx app.WriteTx) error {
				return recordNonJobOutcome(tx, "skipped_empty_scope", "empty_scope")
			})
			return false, err
		}
		includeLibrary := spec.ScopeKind == "library" && spec.EffectivePolicy.Scope == "all_allowed_projects"
		admitted, err := s.OnManagerScheduleDue(
			ctx, sched, spec.TargetProjects, includeLibrary,
			occurrenceID, firstDueStr, nowStr, nextDuePtr, coalescedMissedCount, elapsedSteps, uncheckedWindow,
		)
		if err != nil {
			return false, err
		}
		if admitted {
			clearPendingGap()
		}
		return admitted, nil
	}

	if len(spec.TargetProjects) == 0 {
		err := s.Store.Write(ctx, func(tx app.WriteTx) error {
			return recordNonJobOutcome(tx, "skipped_empty_scope", "empty_scope")
		})
		return false, err
	}

	req := domain.ScanRequest{
		Scope:      "selected_projects",
		ProjectIDs: append([]string(nil), spec.TargetProjects...),
		Depth:      "",
		SourceMode: "",
	}
	rawBody, _ := json.Marshal(map[string]any{
		"schedule_key":     sched.ScheduleKey,
		"occurrence_id":    occurrenceID,
		"scheduled_due_at": firstDueStr,
		"config_revision":  sched.ConfigRevision,
		"project_ids":      spec.TargetProjects,
	})

	var admittedJob bool
	for attempt := 0; attempt < 3; attempt++ {
		var (
			snap       admissionSnapshot
			schedAuth  scheduledOwnerAuthority
			actor      domain.Session
			opReq      domain.Request
			noTargets  bool
			failedAdm  bool
			failReason string
		)

		err := s.Store.Write(ctx, func(tx app.WriteTx) error {
			hold, e := tx.RecoveryHold()
			if e != nil {
				return e
			}
			if hold != nil && hold.State != "reviewed" {
				noTargets = true
				return nil
			}
			liveCfg, e := tx.Configuration()
			if e != nil {
				return e
			}
			persisted, found, e := tx.MaintenanceSchedule(sched.ScheduleKey)
			if e != nil {
				return e
			}
			if !found || persisted.ConfigRevision != liveCfg.Revision {
				if _, e := s.syncSchedulesTx(ctx, tx, nowUTC); e != nil {
					return e
				}
				persisted, found, e = tx.MaintenanceSchedule(sched.ScheduleKey)
				if e != nil {
					return e
				}
			}
			if liveCfg.Revision != expectedConfigRevision || !found || persisted.ConfigRevision != expectedConfigRevision || persisted.SpecHash != expectedSpecHash || persisted.NextDueAt == nil || *persisted.NextDueAt != firstDueStr {
				noTargets = true
				return nil
			}
			sched = persisted
			liveSpecs, e := resolveConfiguredScheduleSpecs(tx, liveCfg)
			if e != nil {
				return e
			}
			var matchedLiveSpec *configuredScheduleSpec
			for i := range liveSpecs {
				if liveSpecs[i].ScheduleKey == sched.ScheduleKey {
					matchedLiveSpec = &liveSpecs[i]
					break
				}
			}
			if matchedLiveSpec == nil {
				_ = tx.DeleteStaleMaintenanceSchedules(func() []string {
					keys := make([]string, 0, len(liveSpecs))
					for _, ls := range liveSpecs {
						keys = append(keys, ls.ScheduleKey)
					}
					return keys
				}())
				noTargets = true
				return nil
			}
			if matchedLiveSpec.SpecHash != expectedSpecHash {
				noTargets = true
				return nil
			}
			if len(matchedLiveSpec.TargetProjects) == 0 {
				noTargets = true
				return recordNonJobOutcome(tx, "skipped_empty_scope", "empty_scope")
			}
			if strings.Join(matchedLiveSpec.TargetProjects, ",") != strings.Join(spec.TargetProjects, ",") {
				spec = *matchedLiveSpec
				req.ProjectIDs = append([]string(nil), spec.TargetProjects...)
				rawBody, _ = json.Marshal(map[string]any{
					"schedule_key":     sched.ScheduleKey,
					"occurrence_id":    occurrenceID,
					"scheduled_due_at": firstDueStr,
					"config_revision":  sched.ConfigRevision,
					"project_ids":      spec.TargetProjects,
				})
			}
			occurrenceID = DeterministicOccurrenceID(sched.ScheduleKey, sched.ConfigRevision, firstDueStr)
			authState, e := tx.AuthState()
			if e != nil {
				return e
			}
			if authState.OwnerID == "" || authState.AuthEpoch == "" {
				return domain.ErrDenied
			}
			actor = domain.Session{
				PrincipalID: authState.OwnerID,
				Scope:       domain.CredentialScope{Kind: "owner"},
			}
			schedAuth = scheduledOwnerAuthority{
				ownerID:   authState.OwnerID,
				authEpoch: authState.AuthEpoch,
				scope:     actor.Scope,
			}
			opReq = domain.Request{
				Key:    domain.OperationKey{PrincipalID: authState.OwnerID, OperationID: occurrenceID},
				Method: "POST",
				Target: "/api/v1/scans",
				Body:   rawBody,
			}
			authWrite := func(wtx app.WriteTx) (domain.Session, error) {
				if err := schedAuth.AuthorizeWrite(ctx, wtx, opReq); err != nil {
					return domain.Session{}, err
				}
				return actor, nil
			}
			snap, e = s.prepareAdmissionSnapshotWithAuth(ctx, tx, authWrite, schedAuth, actor, opReq, req, "", "", "")
			if e != nil {
				if errors.Is(e, domain.ErrInvalidTarget) || errors.Is(e, domain.ErrNotFound) {
					failedAdm = true
					failReason = e.Error()
					return recordNonJobOutcome(tx, "failed_admission", failReason)
				}
				return e
			}
			eligible := 0
			for _, entry := range snap.Entries {
				if entry.Version != nil && entry.ExclusionReason == "" {
					eligible++
				}
			}
			if eligible == 0 {
				noTargets = true
				return recordNonJobOutcome(tx, "skipped_no_targets", "no_eligible_targets")
			}
			return nil
		})
		if err != nil {
			return false, err
		}
		if noTargets || failedAdm {
			return false, nil
		}

		// Phase 2: Resolve manifest source intents and source targets outside the SQLite writer lock.
		if s.OnSchedulePhase2 != nil {
			s.OnSchedulePhase2(ctx, sched.ScheduleKey, occurrenceID)
		}
		if err := ctx.Err(); err != nil {
			return false, err
		}

		authWrite := func(wtx app.WriteTx) (domain.Session, error) {
			if err := schedAuth.AuthorizeWrite(ctx, wtx, opReq); err != nil {
				return domain.Session{}, err
			}
			return actor, nil
		}
		if err := s.resolveAdmissionIntentsWithAuth(ctx, authWrite, req, &snap); err != nil {
			if errors.Is(err, errAdmissionStateChanged) && attempt < 2 {
				continue
			}
			return false, err
		}

		decisions := map[string]VersionSourceDecision{}
		newTargetSets := map[string]*domain.TargetSet{}
		var phase2Err error
		for i := range snap.Entries {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			entry := &snap.Entries[i]
			if entry.PreparedSource == nil {
				continue
			}
			dec, newTS, err := s.resolveVersionSources(ctx, *entry.PreparedSource, nowStr)
			if err != nil {
				phase2Err = err
				break
			}
			decisions[entry.Version.ID] = dec
			if newTS != nil {
				newTargetSets[entry.Version.ID] = newTS
			}
		}
		if phase2Err != nil {
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			err := s.Store.Write(ctx, func(tx app.WriteTx) error {
				return recordNonJobOutcome(tx, "failed_admission", phase2Err.Error())
			})
			return false, err
		}

		// Phase 3: Atomic coalescing check (before PutTargetSet), job/receipt creation,
		// schedule_occurrences insertion, and maintenance_schedules advancement.
		var normPayload struct {
			ScopeHash   string   `json:"scope_hash"`
			ProjectIDs  []string `json:"project_ids"`
			DocumentIDs []string `json:"document_ids"`
		}
		_, err = app.ExecuteNormalized(ctx, s.Store, schedAuth, opReq, func(tx app.WriteTx) ([]byte, error) {
			current, e := authWrite(tx)
			if e != nil {
				return nil, e
			}
			if e := verifyAdmissionUnchanged(tx, current, snap); e != nil {
				return nil, e
			}
			hold, e := tx.RecoveryHold()
			if e != nil {
				return nil, e
			}
			if hold != nil && hold.State != "reviewed" {
				return nil, errAdmissionStateChanged
			}
			persisted, found, e := tx.MaintenanceSchedule(sched.ScheduleKey)
			if e != nil {
				return nil, e
			}
			if !found || persisted.NextDueAt == nil || *persisted.NextDueAt != firstDueStr || persisted.ConfigRevision != snap.ConfigRevision || persisted.ConfigRevision != expectedConfigRevision || persisted.SpecHash != expectedSpecHash {
				return nil, errAdmissionStateChanged
			}
			liveCfg, e := tx.Configuration()
			if e != nil {
				return nil, e
			}
			if liveCfg.Revision != expectedConfigRevision {
				return nil, errAdmissionStateChanged
			}
			liveSpecs, e := resolveConfiguredScheduleSpecs(tx, liveCfg)
			if e != nil {
				return nil, e
			}
			var matchedLiveSpec *configuredScheduleSpec
			for i := range liveSpecs {
				if liveSpecs[i].ScheduleKey == sched.ScheduleKey {
					matchedLiveSpec = &liveSpecs[i]
					break
				}
			}
			if matchedLiveSpec == nil || matchedLiveSpec.SpecHash != expectedSpecHash || strings.Join(matchedLiveSpec.TargetProjects, ",") != strings.Join(spec.TargetProjects, ",") {
				return nil, errAdmissionStateChanged
			}
			roster, _, _ := buildCapturedRoster(snap, decisions, nowStr)
			scopeHash := ComputeAuthorizedScopeHash(
				current,
				snap.LibraryID,
				snap.RequestedScope,
				roster,
				snap.ConfigRevision,
				snap.PermissionsRevisions,
				snap.EffectivePolicy,
			)
			docIDs := make([]string, 0, len(roster))
			for _, r := range roster {
				if r.DocumentID != "" && r.ExclusionReason == "" {
					docIDs = append(docIDs, r.DocumentID)
				}
			}
			normPayload.ScopeHash = scopeHash
			normPayload.ProjectIDs = snap.RequestedScope.ProjectIDs
			normPayload.DocumentIDs = docIDs
			return json.Marshal(normPayload)
		}, func(tx app.WriteTx, _ domain.Receipt) (domain.Response, error) {
			current, e := authWrite(tx)
			if e != nil {
				return domain.Response{}, e
			}
			if e := verifyAdmissionUnchanged(tx, current, snap); e != nil {
				return domain.Response{}, e
			}
			hold, e := tx.RecoveryHold()
			if e != nil {
				return domain.Response{}, e
			}
			if hold != nil && hold.State != "reviewed" {
				return domain.Response{}, errAdmissionStateChanged
			}
			persisted, found, e := tx.MaintenanceSchedule(sched.ScheduleKey)
			if e != nil {
				return domain.Response{}, e
			}
			if !found || persisted.NextDueAt == nil || *persisted.NextDueAt != firstDueStr || persisted.ConfigRevision != snap.ConfigRevision || persisted.ConfigRevision != expectedConfigRevision || persisted.SpecHash != expectedSpecHash {
				return domain.Response{}, errAdmissionStateChanged
			}
			liveCfg, e := tx.Configuration()
			if e != nil {
				return domain.Response{}, e
			}
			if liveCfg.Revision != expectedConfigRevision {
				return domain.Response{}, errAdmissionStateChanged
			}
			liveSpecs, e := resolveConfiguredScheduleSpecs(tx, liveCfg)
			if e != nil {
				return domain.Response{}, e
			}
			var matchedLiveSpec *configuredScheduleSpec
			for i := range liveSpecs {
				if liveSpecs[i].ScheduleKey == sched.ScheduleKey {
					matchedLiveSpec = &liveSpecs[i]
					break
				}
			}
			if matchedLiveSpec == nil || matchedLiveSpec.SpecHash != expectedSpecHash || strings.Join(matchedLiveSpec.TargetProjects, ",") != strings.Join(spec.TargetProjects, ",") {
				return domain.Response{}, errAdmissionStateChanged
			}
			roster, denom, primaryTS := buildCapturedRoster(snap, decisions, nowStr)
			scopeHash := ComputeAuthorizedScopeHash(
				current,
				snap.LibraryID,
				snap.RequestedScope,
				roster,
				snap.ConfigRevision,
				snap.PermissionsRevisions,
				snap.EffectivePolicy,
			)

			commitScheduleAndOccurrence := func(outcome, jobID string, trig domain.ScheduleTriggerReport) error {
				occ := domain.ScheduleOccurrence{
					OccurrenceID:         occurrenceID,
					ScheduleKey:          sched.ScheduleKey,
					ConfigRevision:       snap.ConfigRevision,
					ScheduledDueAt:       firstDueStr,
					TriggeredAt:          nowStr,
					Outcome:              outcome,
					Reason:               "",
					JobID:                jobID,
					OperationID:          occurrenceID,
					CoalescedMissedCount: coalescedMissedCount,
					MissedDueCount:       elapsedSteps,
					TriggerJSON:          mustMarshalJSON(trig),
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
				persisted.LastJobID = &jobID
				persisted.LastOutcome = outcome
				persisted.LastCoalescedCount = coalescedMissedCount
				applyUncheckedToSchedule(&persisted, uncheckedWindow)
				persisted.UpdatedAt = nowStr
				return tx.UpsertMaintenanceSchedule(persisted)
			}

			// Check ActiveCoalescedScan BEFORE PutTargetSet so coalesced runs never persist orphan target_sets.
			// Preserve the active job's originating ScheduleTrigger (manual nil or prior scheduled 'triggered' provenance)
			// intact while recording the coalesced occurrence in schedule_occurrences and activeRun.Report.CoalescedTriggers.
			if activeJob, foundActive, e := tx.ActiveCoalescedScan(scopeHash); e != nil {
				return domain.Response{}, e
			} else if foundActive && activeJob.ID != "" {
				if activeRun, re := tx.ScanRun(activeJob.ID); re == nil && activeRun.PrincipalID == current.PrincipalID && activeRun.AuthKind == current.Scope.Kind {
					activeTS := primaryTS
					if activeRun.TargetSetID != "" {
						activeTS = activeRun.TargetSetID
					}
					trig := domain.ScheduleTriggerReport{
						OccurrenceID:         occurrenceID,
						ScheduleKey:          sched.ScheduleKey,
						ConfigRevision:       snap.ConfigRevision,
						ScheduledDueAt:       firstDueStr,
						TriggeredAt:          nowStr,
						Outcome:              "coalesced_active",
						JobID:                activeJob.ID,
						TargetJobState:       activeJob.State,
						OperationID:          occurrenceID,
						CoalescedMissedCount: coalescedMissedCount,
						MissedDueCount:       elapsedSteps,
						UncheckedWindow:      uncheckedWindow,
					}
					alreadyRecorded := false
					for _, ct := range activeRun.Report.CoalescedTriggers {
						if ct.OccurrenceID == occurrenceID {
							alreadyRecorded = true
							break
						}
					}
					if !alreadyRecorded {
						activeRun.Report.CoalescedTriggers = append(activeRun.Report.CoalescedTriggers, trig)
					}
					if err := tx.SaveScanReportSnapshot(activeJob.ID, activeRun.Report); err != nil {
						return domain.Response{}, err
					}
					if err := commitScheduleAndOccurrence("coalesced_active", activeJob.ID, trig); err != nil {
						return domain.Response{}, err
					}
					body, _ := json.Marshal(map[string]any{
						"operation_id":  occurrenceID,
						"job_id":        activeJob.ID,
						"job_url":       "/api/v1/jobs/" + activeJob.ID,
						"coalesced":     true,
						"target_set_id": nullableStr(activeTS),
					})
					admittedJob = true
					return domain.Response{Status: 202, Body: body}, nil
				}
			}

			jobID, e := service.NewID()
			if e != nil {
				return domain.Response{}, e
			}
			activeDocIDs := make([]string, 0, len(roster))
			activeVerIDs := make([]string, 0, len(roster))
			for i := range roster {
				roster[i].JobID = jobID
				if roster[i].ExclusionReason == "" {
					if roster[i].DocumentID != "" {
						activeDocIDs = append(activeDocIDs, roster[i].DocumentID)
					}
					if roster[i].VersionID != "" {
						activeVerIDs = append(activeVerIDs, roster[i].VersionID)
					}
				}
				if ts := newTargetSets[roster[i].VersionID]; ts != nil {
					if err := tx.PutTargetSet(*ts); err != nil {
						return domain.Response{}, err
					}
				}
			}

			singleDoc := ""
			if len(snap.RequestedScope.DocumentIDs) == 1 {
				singleDoc = snap.RequestedScope.DocumentIDs[0]
			}
			scopeMeta, _ := json.Marshal(map[string]any{
				"principal_id":        current.PrincipalID,
				"auth_epoch":          snap.AuthEpoch,
				"auth_kind":           current.Scope.Kind,
				"credential_scope":    current.Scope,
				"mutation_project_id": current.MutationProjectID,
				"project_ids":         snap.RequestedScope.ProjectIDs,
				"document_id":         singleDoc,
				"document_ids":        snap.RequestedScope.DocumentIDs,
				"active_document_ids": activeDocIDs,
				"active_version_ids":  activeVerIDs,
				"version_id":          snap.RequestedScope.VersionID,
				"path_prefix":         snap.RequestedScope.PathPrefix,
				"region_id":           snap.RequestedScope.RegionID,
				"depth":               snap.EffectivePolicy.Depth,
				"target_set_id":       primaryTS,
				"scope_hash":          scopeHash,
			})
			job := domain.Job{
				ID:             jobID,
				Kind:           "scan",
				Scope:          scopeMeta,
				ConfigRevision: snap.ConfigRevision,
				Permissions:    snap.PermissionsRevisions,
			}
			if err := tx.CreateJob(job); err != nil {
				return domain.Response{}, err
			}
			pinnedIDs := map[string]bool{}
			for i := range roster {
				if roster[i].VersionID == "" {
					continue
				}
				dec := decisions[roster[i].VersionID]
				for _, objHash := range dec.RetainedObjectHashes {
					if objHash == "" {
						continue
					}
					pinID := "scan:" + jobID + ":" + roster[i].VersionID + ":" + objHash
					if pinnedIDs[pinID] {
						continue
					}
					if obj, oe := tx.Object(objHash); oe == nil && obj.State == "ready" {
						if err := tx.AcquirePin(domain.Pin{ID: pinID, Kind: "job", OwnerID: jobID, Hash: objHash}); err != nil {
							return domain.Response{}, err
						}
						pinnedIDs[pinID] = true
					}
				}
			}

			trig := domain.ScheduleTriggerReport{
				OccurrenceID:         occurrenceID,
				ScheduleKey:          sched.ScheduleKey,
				ConfigRevision:       snap.ConfigRevision,
				ScheduledDueAt:       firstDueStr,
				TriggeredAt:          nowStr,
				Outcome:              "triggered",
				JobID:                jobID,
				OperationID:          occurrenceID,
				CoalescedMissedCount: coalescedMissedCount,
				MissedDueCount:       elapsedSteps,
				UncheckedWindow:      uncheckedWindow,
			}
			initialReport := initialScanReport(jobID, primaryTS, snap.ConfigRevision, snap.PermissionsRevisions, snap.RequestedScope, snap.EffectivePolicy, denom, roster)
			initialReport.ScheduleTrigger = &trig
			run := domain.ScanRun{
				JobID:                jobID,
				PrincipalID:          current.PrincipalID,
				AuthKind:             current.Scope.Kind,
				CapturedScope:        current.Scope,
				MutationProjectID:    current.MutationProjectID,
				ScopeHash:            scopeHash,
				TargetSetID:          primaryTS,
				ScheduleTrigger:      &trig,
				RequestedScope:       snap.RequestedScope,
				EffectivePolicy:      snap.EffectivePolicy,
				ConfigRevision:       snap.ConfigRevision,
				PermissionsRevisions: snap.PermissionsRevisions,
				Stage:                "inventory",
				EnumVersionOrdinal:   0,
				EnumAfterPath:        "",
				EnumAfterRegion:      "",
				EnumerationComplete:  false,
				NextItemOrdinal:      1,
				ElapsedMs:            0,
				Denominator:          denom,
				Report:               initialReport,
				CapturedAt:           nowStr,
				UpdatedAt:            nowStr,
			}
			if err := tx.CreateScanRun(run, roster); err != nil {
				return domain.Response{}, err
			}
			if run.EffectivePolicy.AutoApply.FreshnessAssessment != "disabled" {
				for _, cv := range roster {
					if cv.VersionID != "" && cv.TargetSetID != "" && cv.ExclusionReason == "" {
						if _, _, err := freshnessMembership(tx, run, cv); err != nil {
							return domain.Response{}, err
						}
					}
				}
			}
			if err := commitScheduleAndOccurrence("triggered", jobID, trig); err != nil {
				return domain.Response{}, err
			}
			body, _ := json.Marshal(map[string]any{
				"operation_id":  occurrenceID,
				"job_id":        jobID,
				"job_url":       "/api/v1/jobs/" + jobID,
				"coalesced":     false,
				"target_set_id": nullableStr(primaryTS),
			})
			admittedJob = true
			return domain.Response{Status: 202, Body: body}, nil
		})
		if errors.Is(err, errAdmissionStateChanged) {
			if attempt < 2 {
				continue
			}
			return false, err
		}
		if err != nil {
			return false, err
		}
		clearPendingGap()
		return admittedJob, nil
	}
	return false, nil
}

// PollSchedules is invoked by Dispatcher.Run on its 50ms loop. It throttles
// schedule checks to once per 1s (or immediately on config change / startup)
// and dispatches at most one owned single-flight goroutine when a schedule is
// due so Phase 2 source resolution never blocks ordinary WorkJobs processing.
func (s *Service) PollSchedules(ctx context.Context) error {
	if ctx.Err() != nil {
		return nil
	}
	s.schedMu.Lock()
	if s.inFlight {
		select {
		case <-s.inFlightDone:
			s.inFlight = false
			s.inFlightCancel = nil
			s.inFlightDone = nil
			s.inFlightErr = nil
		default:
			s.schedMu.Unlock()
			return nil
		}
	}

	nowUTC := s.nowUTC()
	if s.startupReconciled && !s.forceCheck && !s.lastCheckWall.IsZero() {
		diff := nowUTC.Sub(s.lastCheckWall)
		if diff >= 0 && diff < time.Second {
			s.schedMu.Unlock()
			return nil
		}
	}

	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	s.inFlight = true
	s.inFlightCancel = cancel
	s.inFlightDone = done
	s.inFlightErr = nil
	s.schedMu.Unlock()

	go func() {
		defer close(done)
		err := s.EvaluateSchedules(runCtx)
		s.schedMu.Lock()
		s.inFlightErr = err
		s.schedMu.Unlock()
	}()
	return nil
}

// StopSchedules cancels any in-flight scheduled admission and waits for the
// owned single-flight worker goroutine to exit cleanly before returning.
func (s *Service) StopSchedules() error {
	s.schedMu.Lock()
	cancel := s.inFlightCancel
	done := s.inFlightDone
	s.schedMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
	s.schedMu.Lock()
	s.inFlight = false
	s.inFlightCancel = nil
	s.inFlightDone = nil
	s.inFlightErr = nil
	s.schedMu.Unlock()
	return nil
}

func (s *Service) WaitForScheduleIdle(ctx context.Context) error {
	s.schedMu.Lock()
	done := s.inFlightDone
	s.schedMu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
		s.schedMu.Lock()
		err := s.inFlightErr
		s.inFlight = false
		s.inFlightCancel = nil
		s.inFlightDone = nil
		s.inFlightErr = nil
		s.schedMu.Unlock()
		return err
	}
}

func mustMarshalJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
