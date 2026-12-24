package storage

import (
	"encoding/json"
	"errors"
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
	if len(extraProjectIDs) > 0 {
		seen := make(map[string]bool, len(pids)+len(extraProjectIDs))
		for _, p := range pids {
			seen[p] = true
		}
		for _, p := range extraProjectIDs {
			p = strings.TrimSpace(p)
			if p != "" && !seen[p] {
				seen[p] = true
				pids = append(pids, p)
			}
		}
		sort.Strings(pids)
	}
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

func NormalizeScanDepth(depth string) (string, error) {
	d := strings.TrimSpace(depth)
	if d == "" {
		return "", nil
	}
	switch d {
	case "change_focused", "change-focused":
		return "change_focused", nil
	case "full_scope", "full-scope":
		return "full_scope", nil
	case "deep_semantic", "deep-semantic":
		return "deep_semantic", nil
	default:
		return "", domain.ErrInvalidTarget
	}
}

func ValidateScanAutoApplyMode(mode string) bool {
	switch mode {
	case "disabled", "propose", "auto":
		return true
	default:
		return false
	}
}

func ValidateTrashProposalMode(mode string) bool {
	switch mode {
	case "disabled", "propose":
		return true
	default:
		return false
	}
}

func ValidateTextCorrectionMode(mode string) bool {
	switch mode {
	case "disabled", "propose", "draft":
		return true
	default:
		return false
	}
}

func StricterAutoApplyMode(a, b string) string {
	rank := func(m string) int {
		switch m {
		case "disabled":
			return 0
		case "propose":
			return 1
		case "auto":
			return 2
		default:
			return 0
		}
	}
	if rank(a) <= rank(b) {
		return a
	}
	return b
}

func StricterContentGeneration(a, b string) string {
	rank := func(m string) int {
		switch m {
		case "disabled":
			return 0
		case "propose":
			return 1
		case "draft":
			return 2
		default:
			return 0
		}
	}
	if rank(a) <= rank(b) {
		return a
	}
	return b
}

// ResolveEffectiveScanPolicy resolves the library and per-project maintenance
// policy from a configuration snapshot into a canonical ScanPolicySnapshot.
func ResolveEffectiveScanPolicy(cfg domain.Configuration, projectIDs []string, reqDepth string) (domain.ScanPolicySnapshot, error) {
	normDepth, err := NormalizeScanDepth(reqDepth)
	if err != nil {
		return domain.ScanPolicySnapshot{}, err
	}
	var parsed struct {
		Maintenance struct {
			Schedule *struct {
				Mode            string  `json:"mode"`
				IntervalSeconds *int64  `json:"interval_seconds"`
				Cron            *string `json:"cron"`
				Timezone        string  `json:"timezone"`
				RunKind         string  `json:"run_kind"`
			} `json:"schedule"`
			Scope                     string                     `json:"scope"`
			ProjectIDs                []string                   `json:"project_ids"`
			Depth                     string                     `json:"depth"`
			MissedRuns                string                     `json:"missed_runs"`
			MaxConcurrentAIJobs       int                        `json:"max_concurrent_ai_jobs"`
			MaxProviderAttemptsPerRun int                        `json:"max_provider_attempts_per_run"`
			MaxRunSeconds             int                        `json:"max_run_seconds"`
			AutoApply                 domain.ScanAutoApplyPolicy `json:"auto_apply"`
			ContentGeneration         string                     `json:"content_generation"`
			TextCorrection            string                     `json:"text_correction"`
		} `json:"maintenance"`
		Projects map[string]struct {
			Maintenance *struct {
				Schedule *struct {
					Mode            *string `json:"mode"`
					IntervalSeconds *int64  `json:"interval_seconds"`
					Cron            *string `json:"cron"`
					Timezone        *string `json:"timezone"`
					RunKind         *string `json:"run_kind"`
				} `json:"schedule"`
				Depth                     *string `json:"depth"`
				MaxConcurrentAIJobs       *int    `json:"max_concurrent_ai_jobs"`
				MaxProviderAttemptsPerRun *int    `json:"max_provider_attempts_per_run"`
				MaxRunSeconds             *int    `json:"max_run_seconds"`
				AutoApply                 *struct {
					BacklinkIndexRepair *string `json:"backlink_index_repair"`
					RelatedExplanation  *string `json:"related_explanation"`
					TopicAssignment     *string `json:"topic_assignment"`
					FreshnessAssessment *string `json:"freshness_assessment"`
					ArchiveProposal     *string `json:"archive_proposal"`
					TrashProposal       *string `json:"trash_proposal"`
				} `json:"auto_apply"`
				ContentGeneration *string `json:"content_generation"`
				TextCorrection    *string `json:"text_correction"`
			} `json:"maintenance"`
		} `json:"projects"`
	}
	raw := cfg.Value
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return domain.ScanPolicySnapshot{}, err
	}
	effectiveSched := &domain.ScanSchedulePolicy{
		Mode:     "manual",
		Timezone: "UTC",
	}
	if parsed.Maintenance.Schedule != nil {
		if parsed.Maintenance.Schedule.Mode != "" {
			effectiveSched.Mode = parsed.Maintenance.Schedule.Mode
		}
		if parsed.Maintenance.Schedule.Timezone != "" {
			effectiveSched.Timezone = parsed.Maintenance.Schedule.Timezone
		}
		if parsed.Maintenance.Schedule.RunKind != "" {
			effectiveSched.RunKind = parsed.Maintenance.Schedule.RunKind
		}
		if effectiveSched.Mode == "interval" && parsed.Maintenance.Schedule.IntervalSeconds != nil {
			v := *parsed.Maintenance.Schedule.IntervalSeconds
			effectiveSched.IntervalSeconds = &v
		}
		if effectiveSched.Mode == "calendar" && parsed.Maintenance.Schedule.Cron != nil {
			v := *parsed.Maintenance.Schedule.Cron
			effectiveSched.Cron = &v
		}
	}
	schedOverridden := false
	if len(projectIDs) == 1 {
		if p, ok := parsed.Projects[projectIDs[0]]; ok && p.Maintenance != nil && p.Maintenance.Schedule != nil {
			schedOverridden = true
			ps := p.Maintenance.Schedule
			if ps.Timezone != nil && *ps.Timezone != "" {
				effectiveSched.Timezone = *ps.Timezone
			}
			if ps.RunKind != nil && *ps.RunKind != "" {
				effectiveSched.RunKind = *ps.RunKind
			}
			if ps.Mode != nil && *ps.Mode != "" {
				effectiveSched.Mode = *ps.Mode
				switch effectiveSched.Mode {
				case "manual":
					effectiveSched.IntervalSeconds = nil
					effectiveSched.Cron = nil
				case "interval":
					effectiveSched.Cron = nil
				case "calendar":
					effectiveSched.IntervalSeconds = nil
				}
			}
			if effectiveSched.Mode == "interval" && ps.IntervalSeconds != nil {
				v := *ps.IntervalSeconds
				effectiveSched.IntervalSeconds = &v
			}
			if effectiveSched.Mode == "calendar" && ps.Cron != nil {
				v := *ps.Cron
				effectiveSched.Cron = &v
			}
		}
	}
	out := domain.ScanPolicySnapshot{
		Schedule:                  effectiveSched,
		ScheduleOverridden:        schedOverridden,
		Scope:                     parsed.Maintenance.Scope,
		ProjectIDs:                append([]string(nil), parsed.Maintenance.ProjectIDs...),
		Depth:                     parsed.Maintenance.Depth,
		MissedRuns:                parsed.Maintenance.MissedRuns,
		MaxConcurrentAIJobs:       parsed.Maintenance.MaxConcurrentAIJobs,
		MaxProviderAttemptsPerRun: parsed.Maintenance.MaxProviderAttemptsPerRun,
		MaxRunSeconds:             parsed.Maintenance.MaxRunSeconds,
		AutoApply:                 parsed.Maintenance.AutoApply,
		ContentGeneration:         parsed.Maintenance.ContentGeneration,
		TextCorrection:            parsed.Maintenance.TextCorrection,
	}
	if out.Scope == "" {
		out.Scope = "selected_projects"
	}
	if out.ProjectIDs == nil {
		out.ProjectIDs = []string{}
	}
	if out.Depth == "" {
		out.Depth = "change_focused"
	}
	if out.MaxConcurrentAIJobs <= 0 {
		out.MaxConcurrentAIJobs = 1
	}
	if out.MaxProviderAttemptsPerRun <= 0 {
		out.MaxProviderAttemptsPerRun = 20
	}
	if out.MaxRunSeconds <= 0 {
		out.MaxRunSeconds = 1800
	}
	if out.AutoApply.BacklinkIndexRepair == "" {
		out.AutoApply.BacklinkIndexRepair = "auto"
	}
	if out.AutoApply.RelatedExplanation == "" {
		out.AutoApply.RelatedExplanation = "propose"
	}
	if out.AutoApply.TopicAssignment == "" {
		out.AutoApply.TopicAssignment = "propose"
	}
	if out.AutoApply.FreshnessAssessment == "" {
		out.AutoApply.FreshnessAssessment = "propose"
	}
	if out.AutoApply.ArchiveProposal == "" {
		out.AutoApply.ArchiveProposal = "propose"
	}
	if out.AutoApply.TrashProposal == "" || !ValidateTrashProposalMode(out.AutoApply.TrashProposal) {
		out.AutoApply.TrashProposal = "propose"
	}
	if out.ContentGeneration == "" {
		out.ContentGeneration = "propose"
	}
	if out.TextCorrection == "" || !ValidateTextCorrectionMode(out.TextCorrection) {
		out.TextCorrection = "propose"
	}
	if len(projectIDs) == 1 {
		if p, ok := parsed.Projects[projectIDs[0]]; ok && p.Maintenance != nil && p.Maintenance.Depth != nil && *p.Maintenance.Depth != "" {
			if pd, e := NormalizeScanDepth(*p.Maintenance.Depth); e == nil && pd != "" {
				out.Depth = pd
			}
		}
	}
	for _, pid := range projectIDs {
		p, ok := parsed.Projects[pid]
		if !ok || p.Maintenance == nil {
			continue
		}
		if p.Maintenance.MaxConcurrentAIJobs != nil && *p.Maintenance.MaxConcurrentAIJobs > 0 && *p.Maintenance.MaxConcurrentAIJobs < out.MaxConcurrentAIJobs {
			out.MaxConcurrentAIJobs = *p.Maintenance.MaxConcurrentAIJobs
		}
		if p.Maintenance.MaxProviderAttemptsPerRun != nil && *p.Maintenance.MaxProviderAttemptsPerRun > 0 && *p.Maintenance.MaxProviderAttemptsPerRun < out.MaxProviderAttemptsPerRun {
			out.MaxProviderAttemptsPerRun = *p.Maintenance.MaxProviderAttemptsPerRun
		}
		if p.Maintenance.MaxRunSeconds != nil && *p.Maintenance.MaxRunSeconds > 0 && *p.Maintenance.MaxRunSeconds < out.MaxRunSeconds {
			out.MaxRunSeconds = *p.Maintenance.MaxRunSeconds
		}
		if p.Maintenance.AutoApply != nil {
			aa := p.Maintenance.AutoApply
			if aa.BacklinkIndexRepair != nil && *aa.BacklinkIndexRepair != "" {
				out.AutoApply.BacklinkIndexRepair = StricterAutoApplyMode(out.AutoApply.BacklinkIndexRepair, *aa.BacklinkIndexRepair)
			}
			if aa.RelatedExplanation != nil && *aa.RelatedExplanation != "" {
				out.AutoApply.RelatedExplanation = StricterAutoApplyMode(out.AutoApply.RelatedExplanation, *aa.RelatedExplanation)
			}
			if aa.TopicAssignment != nil && *aa.TopicAssignment != "" {
				out.AutoApply.TopicAssignment = StricterAutoApplyMode(out.AutoApply.TopicAssignment, *aa.TopicAssignment)
			}
			if aa.FreshnessAssessment != nil && *aa.FreshnessAssessment != "" {
				out.AutoApply.FreshnessAssessment = StricterAutoApplyMode(out.AutoApply.FreshnessAssessment, *aa.FreshnessAssessment)
			}
			if aa.ArchiveProposal != nil && *aa.ArchiveProposal != "" {
				out.AutoApply.ArchiveProposal = StricterAutoApplyMode(out.AutoApply.ArchiveProposal, *aa.ArchiveProposal)
			}
			if aa.TrashProposal != nil && *aa.TrashProposal != "" {
				if ValidateTrashProposalMode(*aa.TrashProposal) {
					out.AutoApply.TrashProposal = StricterAutoApplyMode(out.AutoApply.TrashProposal, *aa.TrashProposal)
				} else {
					out.AutoApply.TrashProposal = "propose"
				}
			}
		}
		if p.Maintenance.ContentGeneration != nil && *p.Maintenance.ContentGeneration != "" {
			out.ContentGeneration = StricterContentGeneration(out.ContentGeneration, *p.Maintenance.ContentGeneration)
		}
		if p.Maintenance.TextCorrection != nil && *p.Maintenance.TextCorrection != "" {
			if ValidateTextCorrectionMode(*p.Maintenance.TextCorrection) {
				out.TextCorrection = StricterContentGeneration(out.TextCorrection, *p.Maintenance.TextCorrection)
			} else {
				out.TextCorrection = "propose"
			}
		}
	}
	if normDepth != "" {
		out.Depth = normDepth
	}
	return out, nil
}

// IntersectScanPolicySnapshot intersects current resolved policy against the
// run's captured admission policy ceiling so that later policy expansion never
// retroactively widens an admitted run (M12 / R19).
func IntersectScanPolicySnapshot(capturedCeiling, current domain.ScanPolicySnapshot) domain.ScanPolicySnapshot {
	out := current
	if capturedCeiling.Scope != "" {
		out.Scope = capturedCeiling.Scope
	}
	if capturedCeiling.ProjectIDs != nil {
		allowed := make(map[string]bool, len(capturedCeiling.ProjectIDs))
		for _, pid := range capturedCeiling.ProjectIDs {
			pid = strings.TrimSpace(pid)
			if pid != "" {
				allowed[pid] = true
			}
		}
		var clamped []string
		for _, pid := range current.ProjectIDs {
			pid = strings.TrimSpace(pid)
			if pid != "" && allowed[pid] {
				clamped = append(clamped, pid)
			}
		}
		if len(clamped) == 0 && len(capturedCeiling.ProjectIDs) > 0 && len(current.ProjectIDs) == 0 {
			clamped = append(clamped, capturedCeiling.ProjectIDs...)
		}
		out.ProjectIDs = clamped
	}
	if capturedCeiling.Depth != "" {
		out.Depth = capturedCeiling.Depth
	}
	out.MaxConcurrentAIJobs = StricterPositiveInt(capturedCeiling.MaxConcurrentAIJobs, current.MaxConcurrentAIJobs)
	out.MaxProviderAttemptsPerRun = StricterPositiveInt(capturedCeiling.MaxProviderAttemptsPerRun, current.MaxProviderAttemptsPerRun)
	out.MaxRunSeconds = StricterPositiveInt(capturedCeiling.MaxRunSeconds, current.MaxRunSeconds)
	if capturedCeiling.AutoApply.BacklinkIndexRepair != "" {
		out.AutoApply.BacklinkIndexRepair = StricterAutoApplyMode(capturedCeiling.AutoApply.BacklinkIndexRepair, current.AutoApply.BacklinkIndexRepair)
	}
	if capturedCeiling.AutoApply.RelatedExplanation != "" {
		out.AutoApply.RelatedExplanation = StricterAutoApplyMode(capturedCeiling.AutoApply.RelatedExplanation, current.AutoApply.RelatedExplanation)
	}
	if capturedCeiling.AutoApply.TopicAssignment != "" {
		out.AutoApply.TopicAssignment = StricterAutoApplyMode(capturedCeiling.AutoApply.TopicAssignment, current.AutoApply.TopicAssignment)
	}
	if capturedCeiling.AutoApply.FreshnessAssessment != "" {
		out.AutoApply.FreshnessAssessment = StricterAutoApplyMode(capturedCeiling.AutoApply.FreshnessAssessment, current.AutoApply.FreshnessAssessment)
	}
	if capturedCeiling.AutoApply.ArchiveProposal != "" {
		out.AutoApply.ArchiveProposal = StricterAutoApplyMode(capturedCeiling.AutoApply.ArchiveProposal, current.AutoApply.ArchiveProposal)
	}
	if capturedCeiling.AutoApply.TrashProposal != "" {
		out.AutoApply.TrashProposal = StricterAutoApplyMode(capturedCeiling.AutoApply.TrashProposal, current.AutoApply.TrashProposal)
	}
	if out.AutoApply.TrashProposal == "auto" {
		out.AutoApply.TrashProposal = "propose"
	}
	if capturedCeiling.ContentGeneration != "" {
		out.ContentGeneration = StricterContentGeneration(capturedCeiling.ContentGeneration, current.ContentGeneration)
	}
	if capturedCeiling.TextCorrection != "" {
		out.TextCorrection = StricterContentGeneration(capturedCeiling.TextCorrection, current.TextCorrection)
	}
	return out
}

// ResolveCurrentScanPolicy resolves current configuration for the target project set
// and intersects it with capturedCeiling so project-specific narrowing applies
// immediately while expansion beyond capturedCeiling is ignored.
func ResolveCurrentScanPolicy(cfg domain.Configuration, capturedCeiling domain.ScanPolicySnapshot, projectIDs ...string) (domain.ScanPolicySnapshot, error) {
	seen := map[string]bool{}
	var normProjects []string
	for _, pid := range projectIDs {
		pid = strings.TrimSpace(pid)
		if pid != "" && !seen[pid] {
			seen[pid] = true
			normProjects = append(normProjects, pid)
		}
	}
	sort.Strings(normProjects)
	cur, err := ResolveEffectiveScanPolicy(cfg, normProjects, capturedCeiling.Depth)
	if err != nil {
		return IntersectScanPolicySnapshot(capturedCeiling, capturedCeiling), err
	}
	out := IntersectScanPolicySnapshot(capturedCeiling, cur)
	if len(normProjects) > 0 && len(out.ProjectIDs) > 0 {
		var clamped []string
		for _, pid := range out.ProjectIDs {
			if seen[pid] {
				clamped = append(clamped, pid)
			}
		}
		out.ProjectIDs = clamped
	}
	return out, nil
}

// IsScheduledScanOrigin reports whether run originated from scheduled admission
// rather than manual admission (with or without later coalesced triggers) (R2).
func IsScheduledScanOrigin(run domain.ScanRun) bool {
	trig := run.ScheduleTrigger
	if trig == nil {
		trig = run.Report.ScheduleTrigger
	}
	if trig == nil || strings.TrimSpace(trig.OccurrenceID) == "" || strings.TrimSpace(trig.ScheduleKey) == "" {
		return false
	}
	if trig.Outcome != "" && trig.Outcome != "triggered" {
		return false
	}
	if trig.JobID != "" && run.JobID != "" && trig.JobID != run.JobID {
		return false
	}
	return true
}

const ScanStopIntentResourceKind = "scan_stop_intent"

// ScanFindingAutoDraftFenceResourceKind records that a pending content-gap
// proposal was evaluated while content_generation was narrowed (propose/disabled),
// fencing it against retroactive automatic scan_policy draft admission on later
// re-expansion while preserving its pending proposed state for explicit owner action.
const ScanFindingAutoDraftFenceResourceKind = "scan_finding_auto_draft_fence"

type scanFindingAutoDraftFenceValue struct {
	FindingID      string `json:"finding_id"`
	Reason         string `json:"reason"`
	ConfigRevision int64  `json:"config_revision"`
}

// AutoDraftPolicyDeniedError is returned by atomic automatic scan_policy draft
// admission when content_generation is narrowed or the proposal is already fenced,
// preserving the exact configuration revision rejected at the admission guard even
// if configuration re-expands before the scan worker consumes the failure.
type AutoDraftPolicyDeniedError struct {
	FindingID       string
	FindingRevision int64
	ProjectID       string
	ConfigRevision  int64
	EffectiveMode   string
}

func (e *AutoDraftPolicyDeniedError) Error() string {
	return domain.ErrDenied.Error()
}

func (e *AutoDraftPolicyDeniedError) Unwrap() error {
	return domain.ErrDenied
}

// FenceFindingAutoDraft durably marks findingID ineligible for automatic
// scan_policy draft admission while leaving its pending Finding row available
// for explicit owner-selected draft creation.
func FenceFindingAutoDraft(tx WriteTx, findingID, reason string, configRevision int64) error {
	findingID = strings.TrimSpace(findingID)
	if findingID == "" {
		return domain.ErrInvalidTarget
	}
	if reason == "" {
		reason = "content_generation_policy_narrowed"
	}
	raw, err := json.Marshal(scanFindingAutoDraftFenceValue{
		FindingID:      findingID,
		Reason:         reason,
		ConfigRevision: configRevision,
	})
	if err != nil {
		return err
	}
	_, err = tx.ResourceRow(ScanFindingAutoDraftFenceResourceKind, findingID)
	if err == nil {
		return nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	_, err = tx.MutateResource(domain.Resource{
		Kind:  ScanFindingAutoDraftFenceResourceKind,
		ID:    findingID,
		Value: raw,
	}, 0, "resource.updated")
	return err
}

// IsFindingAutoDraftFenced reports whether finding f has already been evaluated
// and left pending under a narrowed content_generation policy. Read errors fail
// closed with (true, err).
func IsFindingAutoDraftFenced(tx WriteTx, f domain.Finding) (bool, error) {
	if f.Reason == "policy_narrowed" || f.Reason == "content_generation_policy_narrowed" {
		return true, nil
	}
	id := strings.TrimSpace(f.ID)
	if id == "" {
		return false, nil
	}
	_, err := tx.ResourceRow(ScanFindingAutoDraftFenceResourceKind, id)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return true, err
	}
	return true, nil
}

// ScanStopIntent loads the durable typed stop intent for scanJobID from resource_revisions.
// Only domain.ErrNotFound represents authoritative absence (ok=false, err=nil).
// Any read failure or malformed/unknown stored payload fails closed with a non-nil error.
func ScanStopIntent(tx WriteTx, scanJobID string) (domain.ScanStopIntent, bool, error) {
	if strings.TrimSpace(scanJobID) == "" {
		return domain.ScanStopIntent{}, false, nil
	}
	res, err := tx.ResourceRow(ScanStopIntentResourceKind, scanJobID)
	if err != nil {
		if err == domain.ErrNotFound {
			return domain.ScanStopIntent{}, false, nil
		}
		return domain.ScanStopIntent{}, false, err
	}
	if len(res.Value) == 0 {
		return domain.ScanStopIntent{}, true, fmt.Errorf("%w: empty scan_stop_intent payload", domain.ErrContentIntegrity)
	}
	var intent domain.ScanStopIntent
	if err := json.Unmarshal(res.Value, &intent); err != nil {
		return domain.ScanStopIntent{}, true, fmt.Errorf("%w: invalid scan_stop_intent json: %v", domain.ErrContentIntegrity, err)
	}
	if intent.Reason != "authority_revoked" && intent.Reason != "cancelled" {
		return domain.ScanStopIntent{}, true, fmt.Errorf("%w: invalid scan_stop_intent reason %q", domain.ErrContentIntegrity, intent.Reason)
	}
	return intent, true, nil
}

// HasScanStopIntent reports whether a valid durable typed stop intent exists for scanJobID.
func HasScanStopIntent(tx WriteTx, scanJobID string) bool {
	_, ok, err := ScanStopIntent(tx, scanJobID)
	return err == nil && ok
}

type directScanStopIntentTx interface {
	PutScanStopIntentDirect(scanJobID string, intent domain.ScanStopIntent) error
	ClearScanStopIntentDirect(scanJobID string) error
}

// PutScanStopIntent persists or updates the durable typed stop intent for scanJobID.
// Once a first effective stop cause and cutoff identity (Reason, TriggeredAt,
// ConfigRevision, OwnerGeneration) are recorded, subsequent writes preserve them
// in both directions while updating phase/cursor progress.
func PutScanStopIntent(tx WriteTx, scanJobID string, intent domain.ScanStopIntent) error {
	if strings.TrimSpace(scanJobID) == "" {
		return domain.ErrInvalidTarget
	}
	if intent.Reason != "authority_revoked" && intent.Reason != "cancelled" {
		return domain.ErrInvalidTarget
	}
	existing, ok, err := ScanStopIntent(tx, scanJobID)
	if err != nil {
		return err
	}
	if ok {
		if existing.Reason == "authority_revoked" || existing.Reason == "cancelled" {
			intent.Reason = existing.Reason
		}
		if existing.TriggeredAt != "" {
			intent.TriggeredAt = existing.TriggeredAt
		}
		if existing.ConfigRevision != 0 {
			intent.ConfigRevision = existing.ConfigRevision
		}
		if existing.OwnerGeneration != 0 {
			intent.OwnerGeneration = existing.OwnerGeneration
		}
	}
	if dtx, ok := tx.(directScanStopIntentTx); ok {
		return dtx.PutScanStopIntentDirect(scanJobID, intent)
	}
	raw, err := json.Marshal(intent)
	if err != nil {
		return err
	}
	cur, err := tx.ResourceRow(ScanStopIntentResourceKind, scanJobID)
	expectedRev := int64(0)
	if err == nil {
		expectedRev = cur.Revision
	} else if err != domain.ErrNotFound {
		return err
	}
	_, err = tx.MutateResource(domain.Resource{
		Kind:  ScanStopIntentResourceKind,
		ID:    scanJobID,
		Value: raw,
	}, expectedRev, "resource.updated")
	return err
}

// ClearScanStopIntent removes the durable typed stop intent for scanJobID.
func ClearScanStopIntent(tx WriteTx, scanJobID string) error {
	if strings.TrimSpace(scanJobID) == "" {
		return nil
	}
	if dtx, ok := tx.(directScanStopIntentTx); ok {
		return dtx.ClearScanStopIntentDirect(scanJobID)
	}
	return nil
}

// IsScanStopFenced checks only the durable typed scan_stop_intent identity
// without inferring a fence from mutable report Semantic.Reason. Read or
// integrity errors fail closed with (true, err).
func IsScanStopFenced(tx WriteTx, scanJobID string) (bool, error) {
	_, ok, err := ScanStopIntent(tx, scanJobID)
	if err != nil {
		return true, err
	}
	return ok, nil
}

type stoppedScanFinalizerTx interface {
	FinalizeStoppedScanAfterReconcile(scanJobID string, expectedGeneration int64) error
}

type parentScanPinReleaserTx interface {
	StepScanReleaseParentPins(scanJobID, afterPinID string, limit int) (nextPinID string, done bool, used int, err error)
}

// StepScanReleaseParentPins deletes up to limit owner_kind='job' pins owned by
// scanJobID after afterPinID in deterministic pin_id order. It fails visibly
// if tx does not implement the bounded parent pin release port, never falling
// back to unbounded ReleaseOwnerPins.
func StepScanReleaseParentPins(tx WriteTx, scanJobID, afterPinID string, limit int) (string, bool, int, error) {
	if strings.TrimSpace(scanJobID) == "" {
		return "", true, 0, nil
	}
	if ptx, ok := tx.(parentScanPinReleaserTx); ok {
		return ptx.StepScanReleaseParentPins(scanJobID, afterPinID, limit)
	}
	return "", false, 0, errors.New("bounded parent scan pin release port not supported by transaction")
}

type activeScanProviderWorkTx interface {
	HasActiveOrUnresolvedScanProviderWork(scanJobID string) (bool, error)
}

type providerAttemptByGenerationTx interface {
	ProviderAttemptByGeneration(jobID string, generation int64) (domain.ProviderAttempt, bool, error)
}

// ProviderAttemptByGeneration loads the exact durable provider attempt for
// (jobID, generation) using the unique index on provider_attempts without
// scanning earlier attempt history.
func ProviderAttemptByGeneration(tx WriteTx, jobID string, generation int64) (domain.ProviderAttempt, bool, error) {
	if strings.TrimSpace(jobID) == "" || generation <= 0 {
		return domain.ProviderAttempt{}, false, nil
	}
	if gtx, ok := tx.(providerAttemptByGenerationTx); ok {
		return gtx.ProviderAttemptByGeneration(jobID, generation)
	}
	atts, err := tx.ProviderAttempts(jobID)
	if err != nil {
		return domain.ProviderAttempt{}, false, err
	}
	for _, a := range atts {
		if a.Generation == generation {
			return a, true, nil
		}
	}
	return domain.ProviderAttempt{}, false, nil
}

// HasActiveOrUnresolvedScanProviderWork reports whether scanJobID currently owns
// any active, prepared, in-flight, unresolved, or input-pinned automatic
// provider child (maintenance or scan_policy generation). Local deterministic
// repairs and queued/paused children without provider attempts or input pins do
// not count as active external work.
func HasActiveOrUnresolvedScanProviderWork(tx WriteTx, scanJobID string) (bool, error) {
	if strings.TrimSpace(scanJobID) == "" {
		return false, nil
	}
	if atx, ok := tx.(activeScanProviderWorkTx); ok {
		return atx.HasActiveOrUnresolvedScanProviderWork(scanJobID)
	}
	childHasActiveProviderWork := func(cid, expectedKind string) (bool, error) {
		jRow, jErr := tx.JobRow(cid)
		if jErr != nil {
			if errors.Is(jErr, domain.ErrNotFound) {
				return false, nil
			}
			return false, jErr
		}
		if jRow.Kind != expectedKind {
			return false, nil
		}
		if jRow.State == "running" || jRow.State == "reconciling" || jRow.State == "interrupted" || jRow.State == "cancelling" {
			return true, nil
		}
		if jRow.State == "paused" && (jRow.Error == "outcome_unknown" || jRow.Error == "saved_result_requires_continuation") {
			return true, nil
		}
		if jRow.ProviderAttempts != nil && (jRow.ProviderAttempts.Unknown > 0 || jRow.ProviderAttempts.ReconciliationPending > 0) {
			return true, nil
		}
		atts, aErr := tx.ProviderAttempts(cid)
		if aErr != nil {
			return false, aErr
		}
		for _, a := range atts {
			if a.State == "prepared" || a.State == "dispatching" || a.State == "running" || a.State == "outcome_unknown" || a.State == "result_saved" {
				return true, nil
			}
		}
		return false, nil
	}
	var afterItemID string
	var afterRowID int64
	for {
		mIDs, nextItem, nextRow, err := tx.ScanMaintenanceChildrenAfter(scanJobID, afterItemID, afterRowID, 64)
		if err != nil {
			return false, err
		}
		for _, cid := range mIDs {
			active, cErr := childHasActiveProviderWork(cid, "maintenance")
			if cErr != nil {
				return false, cErr
			}
			if active {
				return true, nil
			}
		}
		if len(mIDs) < 64 {
			break
		}
		afterItemID, afterRowID = nextItem, nextRow
	}
	var afterDraftID string
	for {
		gIDs, nextDraft, err := tx.ScanGenerationChildrenAfter(scanJobID, afterDraftID, 64)
		if err != nil {
			return false, err
		}
		for _, cid := range gIDs {
			active, cErr := childHasActiveProviderWork(cid, "generation")
			if cErr != nil {
				return false, cErr
			}
			if active {
				return true, nil
			}
		}
		if len(gIDs) < 64 {
			break
		}
		afterDraftID = nextDraft
	}
	return false, nil
}

// FinalizeStoppedScanAfterReconcile settles a paused stopped scan (under scan_stop_intent)
// once its last unknown child attempt is reconciled.
func FinalizeStoppedScanAfterReconcile(tx WriteTx, scanJobID string, expectedGeneration int64) error {
	if ftx, ok := tx.(stoppedScanFinalizerTx); ok {
		return ftx.FinalizeStoppedScanAfterReconcile(scanJobID, expectedGeneration)
	}
	return nil
}

type unresolvedScanProviderWorkTx interface {
	HasUnresolvedScanProviderWork(scanJobID string) (bool, error)
}

// HasUnresolvedScanProviderWork reports whether scanJobID still has any
// unresolved provider attempts, orphans, pending/executing reconciliation
// intents, or restore_job_hold rows using bounded SQL existence checks without
// running full parent tx.Job(scanJobID) aggregation.
func HasUnresolvedScanProviderWork(tx WriteTx, scanJobID string) (bool, error) {
	if strings.TrimSpace(scanJobID) == "" {
		return false, nil
	}
	if utx, ok := tx.(unresolvedScanProviderWorkTx); ok {
		return utx.HasUnresolvedScanProviderWork(scanJobID)
	}
	j, err := tx.Job(scanJobID)
	if err != nil {
		return false, err
	}
	return j.ProviderAttempts != nil && (j.ProviderAttempts.Unknown > 0 || j.ProviderAttempts.ReconciliationPending > 0), nil
}

type directScanPolicyAuditTx interface {
	PersistScanPolicyAuditDirect(scanJobID string, audit *domain.ScanPolicyAudit) error
}

// PersistScanPolicyAudit durably writes run.Report.PolicyAudit into scan_runs
// and jobs.result in O(1) without rewriting scan_captured_versions or aggregating
// job_items.
func PersistScanPolicyAudit(tx WriteTx, run domain.ScanRun) error {
	if strings.TrimSpace(run.JobID) == "" || run.Report.PolicyAudit == nil {
		return domain.ErrInvalidTarget
	}
	if dtx, ok := tx.(directScanPolicyAuditTx); ok {
		return dtx.PersistScanPolicyAuditDirect(run.JobID, run.Report.PolicyAudit)
	}
	return tx.UpdateScanRun(run)
}

func isCutoffPolicyTrigger(trigger string) bool {
	switch trigger {
	case "", "semantic_unit_policy_evaluated", "policy_draft_check", "policy_draft_evaluated", "freshness_apply_policy_evaluated", "scan_complete":
		return false
	default:
		return true
	}
}

func appendScanPolicyObservation(audit *domain.ScanPolicyAudit, obs domain.ScanPolicyRevisionObservation) {
	if audit == nil || obs.Trigger == "" {
		return
	}
	aaEq := func(a, b *domain.ScanAutoApplyPolicy) bool {
		if a == nil || b == nil {
			return a == b
		}
		return *a == *b
	}
	if n := len(audit.Observations); n > 0 {
		last := audit.Observations[n-1]
		if last.ConfigRevision == obs.ConfigRevision &&
			last.Trigger == obs.Trigger &&
			last.ProjectID == obs.ProjectID &&
			aaEq(last.AutoApply, obs.AutoApply) &&
			last.ContentGeneration == obs.ContentGeneration {
			audit.Observations[n-1] = obs
			return
		}
	}
	if !isCutoffPolicyTrigger(obs.Trigger) {
		for i := range audit.Observations {
			cur := audit.Observations[i]
			if cur.ConfigRevision == obs.ConfigRevision &&
				cur.Trigger == obs.Trigger &&
				cur.ProjectID == obs.ProjectID &&
				aaEq(cur.AutoApply, obs.AutoApply) &&
				cur.ContentGeneration == obs.ContentGeneration {
				audit.Observations[i] = obs
				return
			}
		}
	}
	if len(audit.Observations) < 32 {
		audit.Observations = append(audit.Observations, obs)
		return
	}
	if !isCutoffPolicyTrigger(obs.Trigger) {
		for i := len(audit.Observations) - 1; i >= 0; i-- {
			if !isCutoffPolicyTrigger(audit.Observations[i].Trigger) {
				copy(audit.Observations[i:], audit.Observations[i+1:])
				audit.Observations[len(audit.Observations)-1] = obs
				return
			}
		}
		return
	}
	for i := 0; i < len(audit.Observations); i++ {
		if !isCutoffPolicyTrigger(audit.Observations[i].Trigger) {
			copy(audit.Observations[i:], audit.Observations[i+1:])
			audit.Observations[len(audit.Observations)-1] = obs
			return
		}
	}
	copy(audit.Observations[1:], audit.Observations[2:])
	audit.Observations[len(audit.Observations)-1] = obs
}

// RecordScanPolicyAudit updates run.Report.PolicyAudit at action-time privileged
// transitions, stops, or finalization without altering captured top-level fields,
// without fabricating current permissions from captured values when tx.Scope fails,
// and without scanning the captured version roster in bounded cutoff transactions.
func RecordScanPolicyAudit(tx WriteTx, run *domain.ScanRun, trigger string, projectIDs ...string) {
	if run == nil {
		return
	}
	cfg, err := tx.Configuration()
	if err != nil {
		return
	}
	_ = recordScanPolicyAudit(tx, cfg, run, trigger, false, projectIDs...)
}

// RecordRequiredScanPolicyAudit loads the current configuration in tx and
// records the mandatory policy audit observation on run, returning any
// configuration, scope-read, or policy-evaluation error.
func RecordRequiredScanPolicyAudit(tx WriteTx, run *domain.ScanRun, trigger string, projectIDs ...string) error {
	if run == nil {
		return domain.ErrInvalidTarget
	}
	cfg, err := tx.Configuration()
	if err != nil {
		return err
	}
	return recordScanPolicyAudit(tx, cfg, run, trigger, true, projectIDs...)
}

// RecordScanPolicyAuditWithConfig records a mandatory policy audit observation
// using the caller's already-evaluated configuration snapshot in the same
// transaction, propagating any scope-read or policy-evaluation error.
func RecordScanPolicyAuditWithConfig(tx WriteTx, cfg domain.Configuration, run *domain.ScanRun, trigger string, projectIDs ...string) error {
	return recordScanPolicyAudit(tx, cfg, run, trigger, true, projectIDs...)
}

func recordScanPolicyAudit(tx WriteTx, cfg domain.Configuration, run *domain.ScanRun, trigger string, strict bool, projectIDs ...string) error {
	if run == nil {
		return domain.ErrInvalidTarget
	}
	var runProjects []string
	allowedRunProj := map[string]bool{}
	for _, pid := range run.RequestedScope.ProjectIDs {
		pid = strings.TrimSpace(pid)
		if pid != "" && !allowedRunProj[pid] {
			allowedRunProj[pid] = true
			runProjects = append(runProjects, pid)
		}
	}
	if len(runProjects) == 0 {
		for _, pid := range run.EffectivePolicy.ProjectIDs {
			pid = strings.TrimSpace(pid)
			if pid != "" && !allowedRunProj[pid] {
				allowedRunProj[pid] = true
				runProjects = append(runProjects, pid)
			}
		}
	}
	if len(runProjects) == 0 {
		for pid := range run.PermissionsRevisions {
			pid = strings.TrimSpace(pid)
			if pid != "" && !allowedRunProj[pid] {
				allowedRunProj[pid] = true
				runProjects = append(runProjects, pid)
			}
		}
	}
	sort.Strings(runProjects)

	seenProj := map[string]bool{}
	var evalProjects []string
	for _, pid := range projectIDs {
		pid = strings.TrimSpace(pid)
		if pid != "" && !seenProj[pid] && (len(allowedRunProj) == 0 || allowedRunProj[pid]) {
			seenProj[pid] = true
			evalProjects = append(evalProjects, pid)
		}
	}
	if len(evalProjects) == 0 {
		for _, pid := range runProjects {
			if pid != "" && !seenProj[pid] {
				seenProj[pid] = true
				evalProjects = append(evalProjects, pid)
			}
		}
	}
	sort.Strings(evalProjects)

	capturedPerms := make(map[string]int64, len(run.PermissionsRevisions))
	for k, v := range run.PermissionsRevisions {
		if len(allowedRunProj) == 0 || allowedRunProj[k] {
			capturedPerms[k] = v
		}
	}

	clampSnapshotProjects := func(s domain.ScanPolicySnapshot) domain.ScanPolicySnapshot {
		if len(allowedRunProj) > 0 && len(s.ProjectIDs) > 0 {
			var clamped []string
			for _, pid := range s.ProjectIDs {
				if allowedRunProj[pid] {
					clamped = append(clamped, pid)
				}
			}
			s.ProjectIDs = clamped
		}
		return s
	}

	isCompleteSnapshot := func(s domain.ScanPolicySnapshot) bool {
		return s.Scope != "" &&
			s.Depth != "" &&
			s.MaxConcurrentAIJobs > 0 &&
			s.MaxProviderAttemptsPerRun > 0 &&
			s.MaxRunSeconds > 0 &&
			s.AutoApply.BacklinkIndexRepair != "" &&
			s.AutoApply.RelatedExplanation != "" &&
			s.AutoApply.TopicAssignment != "" &&
			s.AutoApply.FreshnessAssessment != "" &&
			s.ContentGeneration != ""
	}

	audit := run.Report.PolicyAudit
	if audit == nil {
		audit = &domain.ScanPolicyAudit{
			CapturedConfigRevision:       run.ConfigRevision,
			CapturedPermissionsRevisions: capturedPerms,
		}
		if isCompleteSnapshot(run.EffectivePolicy) {
			capCopy := clampSnapshotProjects(run.EffectivePolicy)
			audit.CapturedPolicy = &capCopy
		}
		run.Report.PolicyAudit = audit
	}
	if audit.CapturedConfigRevision == 0 {
		audit.CapturedConfigRevision = run.ConfigRevision
	}
	if len(audit.CapturedPermissionsRevisions) == 0 && len(capturedPerms) > 0 {
		audit.CapturedPermissionsRevisions = capturedPerms
	} else if len(allowedRunProj) > 0 && len(audit.CapturedPermissionsRevisions) > 0 {
		for pid := range audit.CapturedPermissionsRevisions {
			if !allowedRunProj[pid] {
				delete(audit.CapturedPermissionsRevisions, pid)
			}
		}
	}
	if audit.CapturedPolicy == nil && isCompleteSnapshot(run.EffectivePolicy) {
		capCopy := clampSnapshotProjects(run.EffectivePolicy)
		audit.CapturedPolicy = &capCopy
	} else if audit.CapturedPolicy != nil {
		if !isCompleteSnapshot(*audit.CapturedPolicy) {
			audit.CapturedPolicy = nil
		} else {
			capCopy := clampSnapshotProjects(*audit.CapturedPolicy)
			audit.CapturedPolicy = &capCopy
		}
	}
	audit.LastEvaluatedConfigRevision = cfg.Revision

	obsPerms := make(map[string]int64, len(evalProjects))
	if audit.LastEvaluatedPermissionsRevisions == nil && len(evalProjects) > 0 {
		audit.LastEvaluatedPermissionsRevisions = make(map[string]int64, len(evalProjects))
	}
	if len(allowedRunProj) > 0 && len(audit.LastEvaluatedPermissionsRevisions) > 0 {
		for pid := range audit.LastEvaluatedPermissionsRevisions {
			if !allowedRunProj[pid] {
				delete(audit.LastEvaluatedPermissionsRevisions, pid)
			}
		}
	}
	for _, pid := range evalProjects {
		if sc, sErr := tx.Scope(pid); sErr == nil {
			obsPerms[pid] = sc.Project.PermissionsRevision
			audit.LastEvaluatedPermissionsRevisions[pid] = sc.Project.PermissionsRevision
		} else {
			if strict && !errors.Is(sErr, domain.ErrNotFound) {
				return sErr
			}
			if audit.LastEvaluatedPermissionsRevisions != nil {
				delete(audit.LastEvaluatedPermissionsRevisions, pid)
			}
		}
	}
	if len(obsPerms) == 0 {
		obsPerms = nil
	}
	if len(audit.LastEvaluatedPermissionsRevisions) == 0 {
		audit.LastEvaluatedPermissionsRevisions = nil
	}

	effRun, err := ResolveCurrentScanPolicy(cfg, run.EffectivePolicy, runProjects...)
	if err == nil {
		effRun = clampSnapshotProjects(effRun)
		audit.EffectivePolicy = &effRun
	} else if strict && len(cfg.Value) > 0 {
		return err
	}
	if len(allowedRunProj) > 0 && len(audit.ProjectModes) > 0 {
		for pid := range audit.ProjectModes {
			if !allowedRunProj[pid] {
				delete(audit.ProjectModes, pid)
			}
		}
	}
	if len(evalProjects) > 0 {
		if audit.ProjectModes == nil {
			audit.ProjectModes = make(map[string]domain.ScanPolicyProjectModes, len(evalProjects))
		}
		for _, pid := range evalProjects {
			if pEff, pErr := ResolveCurrentScanPolicy(cfg, run.EffectivePolicy, pid); pErr == nil {
				audit.ProjectModes[pid] = domain.ScanPolicyProjectModes{
					AutoApply:         pEff.AutoApply,
					ContentGeneration: pEff.ContentGeneration,
				}
			} else if strict && len(cfg.Value) > 0 {
				return pErr
			}
		}
	}

	if trigger == "" {
		return nil
	}
	focalProj := ""
	if len(projectIDs) == 1 {
		p := strings.TrimSpace(projectIDs[0])
		if len(allowedRunProj) == 0 || allowedRunProj[p] {
			focalProj = p
		}
	}
	obsPolicy := effRun
	if focalProj != "" {
		if pEff, pErr := ResolveCurrentScanPolicy(cfg, run.EffectivePolicy, focalProj); pErr == nil {
			obsPolicy = pEff
		} else if strict && len(cfg.Value) > 0 {
			return pErr
		}
	}
	aaCopy := obsPolicy.AutoApply
	obs := domain.ScanPolicyRevisionObservation{
		ConfigRevision:       cfg.Revision,
		PermissionsRevisions: obsPerms,
		Trigger:              trigger,
		ProjectID:            focalProj,
		AutoApply:            &aaCopy,
		ContentGeneration:    obsPolicy.ContentGeneration,
	}
	appendScanPolicyObservation(audit, obs)
	return nil
}

// RecordScanPolicyRejectedObservation records an action-time policy denial
// observed at an atomic admission guard (rejectedRev, rejectedContentGen) even
// if the live configuration revision subsequently advances or re-expands before
// the outer worker transaction persists the fence.
func RecordScanPolicyRejectedObservation(tx WriteTx, run *domain.ScanRun, trigger string, rejectedRev int64, rejectedContentGen, projectID string) {
	if run == nil {
		return
	}
	cfg, err := tx.Configuration()
	if err != nil {
		return
	}
	if rejectedRev <= 0 || cfg.Revision == rejectedRev {
		RecordScanPolicyAudit(tx, run, trigger, projectID)
		return
	}
	RecordScanPolicyAudit(tx, run, "", projectID)
	if run.Report.PolicyAudit == nil {
		return
	}
	focalProj := strings.TrimSpace(projectID)
	var obsPerms map[string]int64
	if focalProj != "" {
		if sc, sErr := tx.Scope(focalProj); sErr == nil {
			obsPerms = map[string]int64{focalProj: sc.Project.PermissionsRevision}
		}
	}
	aaCopy := run.EffectivePolicy.AutoApply
	if run.Report.PolicyAudit.EffectivePolicy != nil {
		aaCopy = run.Report.PolicyAudit.EffectivePolicy.AutoApply
	}
	if focalProj != "" && run.Report.PolicyAudit.ProjectModes != nil {
		if pm, ok := run.Report.PolicyAudit.ProjectModes[focalProj]; ok {
			aaCopy = pm.AutoApply
		}
	}
	mode := strings.TrimSpace(rejectedContentGen)
	if mode == "" {
		mode = "propose"
	}
	appendScanPolicyObservation(run.Report.PolicyAudit, domain.ScanPolicyRevisionObservation{
		ConfigRevision:       rejectedRev,
		PermissionsRevisions: obsPerms,
		Trigger:              trigger,
		ProjectID:            focalProj,
		AutoApply:            &aaCopy,
		ContentGeneration:    mode,
	})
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
