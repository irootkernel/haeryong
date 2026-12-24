package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"haeryong.local/haeryong/internal/contextrefs"
	"regexp"
	"strconv"
	"strings"
)

var ErrFeatureNotReady = errors.New("feature not ready")

type ScanAutoApplyPolicy struct {
	BacklinkIndexRepair string `json:"backlink_index_repair"`
	RelatedExplanation  string `json:"related_explanation"`
	TopicAssignment     string `json:"topic_assignment"`
	FreshnessAssessment string `json:"freshness_assessment"`
	ArchiveProposal     string `json:"archive_proposal,omitempty"`
	TrashProposal       string `json:"trash_proposal,omitempty"`
}

type ScanSchedulePolicy struct {
	Mode            string  `json:"mode"`
	IntervalSeconds *int64  `json:"interval_seconds"`
	Cron            *string `json:"cron"`
	Timezone        string  `json:"timezone"`
	RunKind         string  `json:"run_kind,omitempty"`
}

type ScanPolicySnapshot struct {
	Schedule                  *ScanSchedulePolicy `json:"schedule,omitempty"`
	ScheduleOverridden        bool                `json:"schedule_overridden,omitempty"`
	Scope                     string              `json:"scope"`
	ProjectIDs                []string            `json:"project_ids"`
	Depth                     string              `json:"depth"`
	MissedRuns                string              `json:"missed_runs,omitempty"`
	MaxConcurrentAIJobs       int                 `json:"max_concurrent_ai_jobs"`
	MaxProviderAttemptsPerRun int                 `json:"max_provider_attempts_per_run"`
	MaxRunSeconds             int                 `json:"max_run_seconds"`
	AutoApply                 ScanAutoApplyPolicy `json:"auto_apply"`
	ContentGeneration         string              `json:"content_generation"`
	TextCorrection            string              `json:"text_correction,omitempty"`
}

type ScanSourceSelector struct {
	ProjectID   string   `json:"project_id,omitempty"`
	SourceID    string   `json:"source_id,omitempty"`
	SourceIDs   []string `json:"source_ids,omitempty"`
	Mode        string   `json:"mode,omitempty"`
	Revision    string   `json:"revision,omitempty"`
	Branch      string   `json:"branch,omitempty"`
	SnapshotID  string   `json:"snapshot_id,omitempty"`
	TargetSetID string   `json:"target_set_id,omitempty"`
}

type ScanRequestedScope struct {
	OwnerRevisions          map[string]int64     `json:"owner_decision_revisions,omitempty"`
	OwnerBasisCaptured      bool                 `json:"owner_basis_captured,omitempty"`
	FindingID               string               `json:"finding_id,omitempty"`
	ExpectedFindingRevision *int64               `json:"expected_finding_revision,omitempty"`
	Scope                   string               `json:"scope"`
	ProjectIDs              []string             `json:"project_ids"`
	DocumentID              string               `json:"document_id,omitempty"`
	DocumentIDs             []string             `json:"document_ids,omitempty"`
	VersionID               string               `json:"version_id,omitempty"`
	PathPrefix              string               `json:"path_prefix,omitempty"`
	PagePath                string               `json:"page_path,omitempty"`
	RegionID                string               `json:"region_id,omitempty"`
	Depth                   string               `json:"depth"`
	SourceMode              string               `json:"source_mode,omitempty"`
	TargetSetID             string               `json:"target_set_id,omitempty"`
	Sources                 []ScanSourceSelector `json:"sources,omitempty"`
	RunKind                 string               `json:"run_kind,omitempty"`
	PersonaID               string               `json:"persona_id,omitempty"`
	WebSearch               bool                 `json:"web_search,omitempty"`
}

type ScanSourceTarget struct {
	ProjectID          string             `json:"project_id"`
	SourceID           string             `json:"source_id"`
	Kind               string             `json:"kind"`
	Mode               string             `json:"mode"`
	SelectionSource    string             `json:"selection_source"`
	ResolvedRevision   string             `json:"resolved_revision,omitempty"`
	SnapshotSHA256     string             `json:"snapshot_sha256,omitempty"`
	AssetPath          string             `json:"asset_path,omitempty"`
	BytesOrigin        string             `json:"bytes_origin,omitempty"`
	Availability       string             `json:"availability"`
	Reason             string             `json:"reason,omitempty"`
	ReassessmentNeeded bool               `json:"reassessment_required,omitempty"`
	CapturedAt         string             `json:"captured_at"`
	RequestedSelection ScanSourceSelector `json:"requested_selection"`
}

type ScanDenominator struct {
	Projects          int `json:"projects"`
	Documents         int `json:"documents"`
	Versions          int `json:"versions"`
	Pages             int `json:"pages"`
	Regions           int `json:"regions"`
	Entries           int `json:"entries"`
	Sources           int `json:"sources"`
	Indexes           int `json:"indexes"`
	ExcludedDocuments int `json:"excluded_documents"`
	TotalUnits        int `json:"total_units"`
}

type ScanStructuralCounts struct {
	Checked              int `json:"checked"`
	CheckedIndexItems    int `json:"checked_index_items"`
	Repaired             int `json:"repaired"`
	Failed               int `json:"failed"`
	AnomaliesReported    int `json:"anomalies_reported"`
	Excluded             int `json:"excluded"`
	Blocked              int `json:"blocked"`
	Skipped              int `json:"skipped"`
	RegionlessVersions   int `json:"regionless_versions"`
	MetadataLessVersions int `json:"metadata_less_versions"`
}

type ScanSemanticCounts struct {
	Eligible   int    `json:"eligible"`
	Assessed   int    `json:"assessed"`
	Skipped    int    `json:"skipped"`
	Unresolved int    `json:"unresolved"`
	Complete   bool   `json:"complete"`
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
}

type ScanOverlayCounts struct {
	Applied  int `json:"applied"`
	Proposed int `json:"proposed"`
	Rejected int `json:"rejected"`
}

type ScanFindingSummary struct {
	Total    int `json:"total"`
	Proposed int `json:"proposed"`
	Applied  int `json:"applied"`
	Rejected int `json:"rejected"`
	Stale    int `json:"stale"`
	Blocked  int `json:"blocked"`
	Undone   int `json:"undone"`
}

type ScanStopIntent struct {
	Reason              string `json:"reason"`
	OwnerGeneration     int64  `json:"owner_generation,omitempty"`
	Phase               string `json:"phase,omitempty"`
	Cursor              string `json:"cursor,omitempty"`
	ChildCleanupPending bool   `json:"child_cleanup_pending,omitempty"`
	ConfigRevision      int64  `json:"config_revision,omitempty"`
	TriggeredAt         string `json:"triggered_at,omitempty"`
}

type ScanPolicyProjectModes struct {
	AutoApply         ScanAutoApplyPolicy `json:"auto_apply"`
	ContentGeneration string              `json:"content_generation"`
	TextCorrection    string              `json:"text_correction,omitempty"`
}

type ScanPolicyRevisionObservation struct {
	ConfigRevision       int64                `json:"config_revision"`
	PermissionsRevisions map[string]int64     `json:"permissions_revisions,omitempty"`
	Trigger              string               `json:"trigger,omitempty"`
	ProjectID            string               `json:"project_id,omitempty"`
	AutoApply            *ScanAutoApplyPolicy `json:"auto_apply,omitempty"`
	ContentGeneration    string               `json:"content_generation,omitempty"`
	TextCorrection       string               `json:"text_correction,omitempty"`
}

type ScanPolicyAudit struct {
	CapturedConfigRevision            int64                             `json:"captured_config_revision"`
	LastEvaluatedConfigRevision       int64                             `json:"last_evaluated_config_revision"`
	CapturedPermissionsRevisions      map[string]int64                  `json:"captured_permissions_revisions,omitempty"`
	LastEvaluatedPermissionsRevisions map[string]int64                  `json:"last_evaluated_permissions_revisions,omitempty"`
	CapturedPolicy                    *ScanPolicySnapshot               `json:"captured_policy,omitempty"`
	EffectivePolicy                   *ScanPolicySnapshot               `json:"effective_policy,omitempty"`
	ProjectModes                      map[string]ScanPolicyProjectModes `json:"project_modes,omitempty"`
	Observations                      []ScanPolicyRevisionObservation   `json:"observations,omitempty"`
}

type ScheduleUncheckedWindow struct {
	ScheduleKey          string `json:"schedule_key,omitempty"`
	FromAt               string `json:"from_at"`
	FirstMissedDueAt     string `json:"first_missed_due_at"`
	ToAt                 string `json:"to_at"`
	MissedDueCount       int    `json:"missed_due_count"`
	CoalescedMissedCount int    `json:"coalesced_missed_count"`
	Reason               string `json:"reason"`
}

type ScheduleTriggerReport struct {
	OccurrenceID         string                   `json:"occurrence_id"`
	ScheduleKey          string                   `json:"schedule_key"`
	ConfigRevision       int64                    `json:"config_revision"`
	ScheduledDueAt       string                   `json:"scheduled_due_at"`
	TriggeredAt          string                   `json:"triggered_at"`
	Outcome              string                   `json:"outcome"`
	JobID                string                   `json:"job_id,omitempty"`
	TargetJobState       string                   `json:"target_job_state,omitempty"`
	OperationID          string                   `json:"operation_id,omitempty"`
	CoalescedMissedCount int                      `json:"coalesced_missed_count"`
	MissedDueCount       int                      `json:"missed_due_count"`
	UncheckedWindow      *ScheduleUncheckedWindow `json:"unchecked_window"`
}

type MaintenanceScheduleState struct {
	ScheduleKey         string          `json:"schedule_key"`
	ScopeKind           string          `json:"scope_kind"`
	ProjectID           string          `json:"project_id,omitempty"`
	Mode                string          `json:"mode"`
	IntervalSeconds     int64           `json:"interval_seconds,omitempty"`
	CronExpr            string          `json:"cron,omitempty"`
	Timezone            string          `json:"timezone"`
	CoalescePolicy      string          `json:"coalesce_policy"`
	SpecHash            string          `json:"spec_hash,omitempty"`
	ConfigRevision      int64           `json:"config_revision"`
	EffectivePolicyJSON json.RawMessage `json:"effective_policy,omitempty"`
	BasisAt             string          `json:"basis_at"`
	NextDueAt           *string         `json:"next_due_at"`
	LastCheckedAt       *string         `json:"last_checked_at"`
	LastTriggeredAt     *string         `json:"last_triggered_at"`
	LastOccurrenceID    *string         `json:"last_occurrence_id"`
	LastJobID           *string         `json:"last_job_id"`
	LastOutcome         string          `json:"last_outcome,omitempty"`
	LastCoalescedCount  int             `json:"last_coalesced_count"`
	UncheckedFromAt     string          `json:"-"`
	FirstMissedDueAt    string          `json:"-"`
	UncheckedToAt       string          `json:"-"`
	MissedDueCount      int             `json:"-"`
	UncheckedReason     string          `json:"reason,omitempty"`
	UpdatedAt           string          `json:"updated_at"`
}

type ScheduleOccurrence struct {
	OccurrenceID         string          `json:"occurrence_id"`
	ScheduleKey          string          `json:"schedule_key"`
	ConfigRevision       int64           `json:"config_revision"`
	ScheduledDueAt       string          `json:"scheduled_due_at"`
	TriggeredAt          string          `json:"triggered_at"`
	Outcome              string          `json:"outcome"`
	Reason               string          `json:"reason,omitempty"`
	JobID                string          `json:"job_id,omitempty"`
	OperationID          string          `json:"operation_id,omitempty"`
	CoalescedMissedCount int             `json:"coalesced_missed_count"`
	MissedDueCount       int             `json:"missed_due_count"`
	UncheckedFromAt      string          `json:"unchecked_from_at,omitempty"`
	FirstMissedDueAt     string          `json:"first_missed_due_at,omitempty"`
	UncheckedToAt        string          `json:"unchecked_to_at,omitempty"`
	UncheckedReason      string          `json:"unchecked_reason,omitempty"`
	TriggerJSON          json.RawMessage `json:"trigger_json,omitempty"`
}

type SchedulerStatus struct {
	Available        bool                       `json:"available"`
	Paused           bool                       `json:"paused"`
	Reason           *string                    `json:"reason"`
	LastCheckedAt    *string                    `json:"last_checked_at"`
	NextDueAt        *string                    `json:"next_due_at"`
	Schedules        []MaintenanceScheduleState `json:"schedules"`
	RecentCoalesced  []ScheduleTriggerReport    `json:"recent_coalesced"`
	UncheckedWindows []ScheduleUncheckedWindow  `json:"unchecked_windows"`
}

type ScanReport struct {
	SnapshotBasis               *ScanSnapshotBasis      `json:"snapshot_basis,omitempty"`
	ScheduleTrigger             *ScheduleTriggerReport  `json:"schedule_trigger,omitempty"`
	CoalescedTriggers           []ScheduleTriggerReport `json:"coalesced_triggers,omitempty"`
	JobID                       string                  `json:"job_id,omitempty"`
	Stage                       string                  `json:"stage"`
	EnumerationComplete         bool                    `json:"enumeration_complete"`
	BudgetExhausted             bool                    `json:"budget_exhausted,omitempty"`
	TargetSetID                 string                  `json:"target_set_id,omitempty"`
	ConfigRevision              int64                   `json:"config_revision,omitempty"`
	PermissionsRevisions        map[string]int64        `json:"permissions_revisions,omitempty"`
	RequestedScope              *ScanRequestedScope     `json:"requested_scope,omitempty"`
	EffectivePolicy             *ScanPolicySnapshot     `json:"effective_policy,omitempty"`
	PolicyAudit                 *ScanPolicyAudit        `json:"policy_audit,omitempty"`
	SourceTargets               []ScanSourceTarget      `json:"source_targets,omitempty"`
	IncompleteReferenceRepairs  []string                `json:"incomplete_reference_repairs,omitempty"`
	RescanRecommended           bool                    `json:"rescan_recommended,omitempty"`
	Captured                    ScanDenominator         `json:"captured"`
	Structural                  ScanStructuralCounts    `json:"structural"`
	Semantic                    ScanSemanticCounts      `json:"semantic"`
	InspectedCandidateRelations int                     `json:"inspected_candidate_relations"`
	Overlays                    ScanOverlayCounts       `json:"overlays"`
	Drafts                      int                     `json:"drafts"`
	OutdatedUnits               int                     `json:"outdated_units"`
	AffectedReviewedVersions    int                     `json:"affected_reviewed_versions"`
	ProviderAttempts            int                     `json:"provider_attempts"`
	Findings                    ScanFindingSummary      `json:"findings"`
}

type ScanCapturedVersion struct {
	JobID             string             `json:"job_id"`
	VersionOrdinal    int                `json:"version_ordinal"`
	ProjectID         string             `json:"project_id"`
	DocumentID        string             `json:"document_id"`
	VersionID         string             `json:"version_id"`
	ContentSetID      string             `json:"content_set_id"`
	ManifestSHA256    string             `json:"manifest_sha256"`
	MetadataSHA256    string             `json:"metadata_sha256,omitempty"`
	SourceBasis       string             `json:"source_basis,omitempty"`
	SourceIntent      *string            `json:"source_intent,omitempty"`
	SelectedMode      string             `json:"selected_mode"`
	SelectionSource   string             `json:"selection_source"`
	TargetSetID       string             `json:"target_set_id,omitempty"`
	SelectionJSON     json.RawMessage    `json:"requested_selection"`
	TargetsJSON       json.RawMessage    `json:"targets"`
	Targets           []ScanSourceTarget `json:"-"`
	ExclusionReason   string             `json:"exclusion_reason,omitempty"`
	Regionless        bool               `json:"-"`
	MetadataLess      bool               `json:"-"`
	PageCount         int                `json:"page_count"`
	RegionCount       int                `json:"region_count"`
	EntryCount        int                `json:"entry_count"`
	SourceCount       int                `json:"source_count"`
	UnitCount         int                `json:"unit_count"`
	EnumState         string             `json:"enum_state"`
	EnumAfterPath     string             `json:"enum_after_path,omitempty"`
	EnumAfterRegion   string             `json:"enum_after_region,omitempty"`
	EntryAfterPath    string             `json:"entry_after_path,omitempty"`
	SourceAfterIdx    int                `json:"source_after_idx"`
	MaterializedUnits int                `json:"materialized_units"`
	EntriesChecked    int                `json:"entries_checked"`
	CapturedAt        string             `json:"captured_at"`
}

type ScanRun struct {
	JobID                string                 `json:"job_id"`
	PrincipalID          string                 `json:"principal_id"`
	AuthKind             string                 `json:"auth_kind"`
	CapturedScope        CredentialScope        `json:"-"`
	MutationProjectID    string                 `json:"-"`
	ScopeHash            string                 `json:"scope_hash"`
	TargetSetID          string                 `json:"target_set_id,omitempty"`
	ScheduleTrigger      *ScheduleTriggerReport `json:"schedule_trigger,omitempty"`
	RequestedScopeJSON   json.RawMessage        `json:"requested_scope"`
	RequestedScope       ScanRequestedScope     `json:"-"`
	EffectivePolicyJSON  json.RawMessage        `json:"effective_policy"`
	EffectivePolicy      ScanPolicySnapshot     `json:"-"`
	ConfigRevision       int64                  `json:"config_revision"`
	PermissionsRevisions map[string]int64       `json:"permissions_revisions"`
	Stage                string                 `json:"stage"`
	EnumVersionOrdinal   int                    `json:"enum_version_ordinal"`
	EnumAfterPath        string                 `json:"enum_after_path,omitempty"`
	EnumAfterRegion      string                 `json:"enum_after_region,omitempty"`
	EnumerationComplete  bool                   `json:"enumeration_complete"`
	NextItemOrdinal      int                    `json:"next_item_ordinal"`
	DenominatorJSON      json.RawMessage        `json:"denominator"`
	Denominator          ScanDenominator        `json:"-"`
	ReportJSON           json.RawMessage        `json:"report"`
	Report               ScanReport             `json:"-"`
	CapturedAt           string                 `json:"captured_at"`
	StartedAt            *string                `json:"started_at,omitempty"`
	ElapsedMs            int64                  `json:"elapsed_ms"`
	UpdatedAt            string                 `json:"updated_at"`
}

type JobItem struct {
	JobID             string          `json:"job_id"`
	ItemID            string          `json:"item_id"`
	Ordinal           int             `json:"ordinal"`
	UnitKind          string          `json:"unit_kind"`
	ProjectID         string          `json:"project_id"`
	DocumentID        string          `json:"document_id,omitempty"`
	VersionID         string          `json:"version_id,omitempty"`
	PagePath          string          `json:"page_path,omitempty"`
	RegionID          string          `json:"region_id,omitempty"`
	SourceID          string          `json:"source_id,omitempty"`
	TargetSetID       string          `json:"target_set_id,omitempty"`
	Stage             string          `json:"stage"`
	State             string          `json:"state"`
	AttemptGeneration int64           `json:"attempt_generation"`
	Reason            string          `json:"reason,omitempty"`
	Detail            json.RawMessage `json:"detail"`
	FindingID         string          `json:"finding_id,omitempty"`
	RepairJobID       string          `json:"repair_job_id,omitempty"`
	UpdatedAt         string          `json:"updated_at"`
}

type Finding struct {
	Effect                 *ManagementEffect  `json:"effect,omitempty"`
	OwnerDecision          *OwnerDecisionView `json:"owner_decision,omitempty"`
	ID                     string             `json:"finding_id"`
	JobID                  string             `json:"job_id"`
	Kind                   string             `json:"kind"`
	Origin                 string             `json:"origin"`
	ProjectID              string             `json:"project_id"`
	DocumentID             *string            `json:"document_id"`
	VersionID              *string            `json:"version_id"`
	PagePath               *string            `json:"page_path"`
	RegionID               *string            `json:"region_id"`
	TargetSetID            *string            `json:"target_set_id"`
	Evidence               json.RawMessage    `json:"evidence"`
	EvidenceFingerprint    string             `json:"evidence_fingerprint"`
	Rationale              string             `json:"rationale"`
	Uncertainty            string             `json:"uncertainty"`
	CapturedConfigRevision int64              `json:"captured_config_revision"`
	PermissionsRevision    int64              `json:"permissions_revision"`
	Proposal               json.RawMessage    `json:"proposal"`
	Status                 string             `json:"status"`
	ApprovalRequired       bool               `json:"approval_required"`
	Reason                 string             `json:"reason,omitempty"`
	AppliedRef             json.RawMessage    `json:"applied_ref"`
	DecidedBy              *string            `json:"decided_by,omitempty"`
	DecidedAt              *string            `json:"decided_at,omitempty"`
	Revision               int64              `json:"revision"`
	ETag                   string             `json:"etag"`
	CreatedAt              string             `json:"created_at"`
	UpdatedAt              string             `json:"updated_at"`
}

func FindingETag(f Finding) string {
	return fmt.Sprintf("\"finding-%s-r%d\"", f.ID, f.Revision)
}

func FindingPageETag(jobID string, jobRev int64, kind, status string, items []Finding, nextCursor *string) string {
	raw, _ := json.Marshal([]any{jobID, jobRev, kind, status, items, nextCursor})
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("\"sha256-%s\"", hex.EncodeToString(sum[:]))
}

type FindingFilter struct {
	JobID  string
	Kind   string
	Status string
	Limit  int
	Cursor string
}

type FindingPage struct {
	Items      []Finding `json:"items"`
	NextCursor *string   `json:"next_cursor"`
	ETag       string    `json:"-"`
}

type ScanRequest struct {
	ContextRefs             contextrefs.Refs     `json:"context_refs,omitempty"`
	Scope                   string               `json:"scope,omitempty"`
	ProjectID               string               `json:"project_id,omitempty"`
	ProjectIDs              []string             `json:"project_ids,omitempty"`
	DocumentID              string               `json:"document_id,omitempty"`
	DocumentIDs             []string             `json:"document_ids,omitempty"`
	VersionID               string               `json:"version_id,omitempty"`
	PathPrefix              string               `json:"path_prefix,omitempty"`
	PagePath                string               `json:"page_path,omitempty"`
	RegionID                string               `json:"region_id,omitempty"`
	Depth                   string               `json:"depth,omitempty"`
	SourceMode              string               `json:"source_mode,omitempty"`
	TargetSetID             string               `json:"target_set_id,omitempty"`
	Sources                 []ScanSourceSelector `json:"sources,omitempty"`
	FindingID               string               `json:"finding_id,omitempty"`
	ExpectedFindingRevision *int64               `json:"expected_finding_revision,omitempty"`
	RunKind                 string               `json:"run_kind,omitempty"`
}

func intersectScopeStrings(a, b []string) []string {
	allowed, seen := make(map[string]bool, len(b)), make(map[string]bool, len(a))
	for _, v := range b {
		allowed[v] = true
	}
	out := []string{}
	for _, v := range a {
		if allowed[v] && !seen[v] {
			out = append(out, v)
			seen[v] = true
		}
	}
	return out
}

func RestrictCredentialScope(captured, current CredentialScope) CredentialScope {
	return CredentialScope{
		Kind:       "workflow",
		Actions:    intersectScopeStrings(captured.Actions, current.Actions),
		ProjectIDs: intersectScopeStrings(captured.ProjectIDs, current.ProjectIDs),
		DraftIDs:   intersectScopeStrings(captured.DraftIDs, current.DraftIDs),
		VersionIDs: intersectScopeStrings(captured.VersionIDs, current.VersionIDs),
	}
}

type MaintenanceCaptureStep struct {
	ProjectID       string          `json:"project_id"`
	OperationID     string          `json:"operation_id"`
	SourceMode      string          `json:"source_mode,omitempty"`
	VersionID       string          `json:"version_id,omitempty"`
	VersionIDs      []string        `json:"version_ids,omitempty"`
	SourceSelection json.RawMessage `json:"source_selection,omitempty"`
	CaptureID       string          `json:"capture_id,omitempty"`
	TargetSetID     string          `json:"target_set_id,omitempty"`
	ReadIDs         []string        `json:"read_ids,omitempty"`
	State           string          `json:"state,omitempty"`
	Reason          string          `json:"reason,omitempty"`
	Finished        bool            `json:"finished"`
}

const MaintenanceModeSemanticNomination = "semantic_nomination"

type MaintenanceNominationCard struct {
	UnitID              string   `json:"unit_id"`
	ItemID              string   `json:"item_id"`
	UnitKind            string   `json:"unit_kind"`
	ProjectID           string   `json:"project_id"`
	DocumentID          string   `json:"document_id"`
	VersionID           string   `json:"version_id"`
	PagePath            string   `json:"page_path,omitempty"`
	RegionID            string   `json:"region_id,omitempty"`
	TargetSetID         string   `json:"target_set_id,omitempty"`
	ObjectHash          string   `json:"object_hash"`
	ByteSize            int64    `json:"byte_size"`
	Title               string   `json:"title,omitempty"`
	Headings            []string `json:"headings,omitempty"`
	DeclaredTopics      []string `json:"declared_topics,omitempty"`
	SourcePaths         []string `json:"source_paths,omitempty"`
	BodyExcerpt         string   `json:"body_excerpt"`
	ExcerptCoverage     string   `json:"excerpt_coverage"`
	TotalBodyBytes      int      `json:"total_body_bytes"`
	AuthoredRefUnitIDs  []string `json:"authored_ref_unit_ids,omitempty"`
	SharedSourceUnitIDs []string `json:"shared_source_unit_ids,omitempty"`
}

type MaintenanceProjectedCard struct {
	UnitID              string   `json:"unit_id"`
	UnitKind            string   `json:"unit_kind"`
	ProjectID           string   `json:"project_id"`
	VersionID           string   `json:"version_id"`
	Title               string   `json:"title,omitempty"`
	Headings            []string `json:"headings,omitempty"`
	DeclaredTopics      []string `json:"declared_topics,omitempty"`
	SourcePaths         []string `json:"source_paths,omitempty"`
	BodyExcerpt         string   `json:"body_excerpt"`
	ExcerptCoverage     string   `json:"excerpt_coverage"`
	TotalBodyBytes      int      `json:"total_body_bytes"`
	AuthoredRefUnitIDs  []string `json:"authored_ref_unit_ids,omitempty"`
	SharedSourceUnitIDs []string `json:"shared_source_unit_ids,omitempty"`
}

type MaintenanceNominatedCandidate struct {
	CandidateUnitID string `json:"candidate_unit_id"`
	Rationale       string `json:"rationale"`
}

type MaintenanceNominationFocalResult struct {
	FocalUnitID   string                          `json:"focal_unit_id"`
	Abstained     bool                            `json:"abstained"`
	AbstainReason string                          `json:"abstain_reason,omitempty"`
	Candidates    []MaintenanceNominatedCandidate `json:"candidates"`
}

type MaintenanceNominationEnvelope struct {
	Nominations []MaintenanceNominationFocalResult `json:"nominations"`
}

type PreparedMaintenanceNominationPayload struct {
	BatchID           string                                      `json:"batch_id"`
	Pass              int                                         `json:"pass"`
	Coverage          string                                      `json:"coverage"`
	InputDigest       string                                      `json:"input_digest"`
	CardPayloadDigest string                                      `json:"card_payload_digest"`
	VisitedItemIDs    []string                                    `json:"visited_item_ids"`
	Shortlists        map[string]MaintenanceNominationFocalResult `json:"shortlists"`
}

type MaintenanceIntent struct {
	FullCoverageSetID   string                      `json:"full_coverage_set_id,omitempty"`
	CoverageSetID       string                      `json:"coverage_set_id,omitempty"`
	JobID               string                      `json:"job_id"`
	ScanJobID           string                      `json:"scan_job_id"`
	ItemID              string                      `json:"item_id"`
	Mode                string                      `json:"mode,omitempty"`
	BatchID             string                      `json:"batch_id,omitempty"`
	BatchPass           int                         `json:"batch_pass,omitempty"`
	TotalPlannedBatches int                         `json:"total_planned_batches,omitempty"`
	BatchItemIDs        []string                    `json:"batch_item_ids,omitempty"`
	Cards               []MaintenanceNominationCard `json:"cards,omitempty"`
	CardPayloadDigest   string                      `json:"card_payload_digest,omitempty"`
	NominationState     string                      `json:"nomination_state,omitempty"`
	NominationReason    string                      `json:"nomination_reason,omitempty"`
	Purged              bool                        `json:"purged,omitempty"`
	UnitKind            string                      `json:"unit_kind"`
	ProjectID           string                      `json:"project_id"`
	DocumentID          string                      `json:"document_id"`
	VersionID           string                      `json:"version_id"`
	PagePath            string                      `json:"page_path,omitempty"`
	RegionID            string                      `json:"region_id,omitempty"`
	SourceMode          string                      `json:"source_mode,omitempty"`
	AdmissionReady      bool                        `json:"admission_ready"`
	Shortlist           CandidateShortlist          `json:"shortlist"`
	Captures            []MaintenanceCaptureStep    `json:"captures,omitempty"`
	SourceReadIDs       []string                    `json:"source_read_ids,omitempty"`
	ReadBindings        []MaintenanceReadBinding    `json:"read_bindings,omitempty"`
	Limitations         []MaintenanceLimitation     `json:"limitations,omitempty"`
	PreparedAttemptID   string                      `json:"prepared_attempt_id,omitempty"`
	PreparedOutputJSON  json.RawMessage             `json:"prepared_output_json,omitempty"`
}

type CandidateSignal struct {
	Kind   string  `json:"kind"`
	Weight float64 `json:"weight"`
	Detail string  `json:"detail,omitempty"`
}

type CandidateTarget struct {
	ProjectID   string            `json:"project_id"`
	DocumentID  string            `json:"document_id"`
	VersionID   string            `json:"version_id"`
	PagePath    string            `json:"page_path,omitempty"`
	RegionID    string            `json:"region_id,omitempty"`
	UnitKind    string            `json:"unit_kind"`
	TargetSetID string            `json:"target_set_id,omitempty"`
	Title       string            `json:"title,omitempty"`
	Score       float64           `json:"score"`
	Signals     []CandidateSignal `json:"signals"`
}

type CandidateShortlist struct {
	ItemID               string            `json:"item_id"`
	UnitKind             string            `json:"unit_kind"`
	VersionID            string            `json:"version_id"`
	PagePath             string            `json:"page_path,omitempty"`
	RegionID             string            `json:"region_id,omitempty"`
	ShortlistFingerprint string            `json:"shortlist_fingerprint"`
	Candidates           []CandidateTarget `json:"candidates"`
	Themes               []string          `json:"themes"`
}

type MaintenanceRelationProposal struct {
	TargetVersionID string `json:"target_version_id"`
	TargetPagePath  string `json:"target_page_path,omitempty"`
	TargetRegionID  string `json:"target_region_id,omitempty"`
	RelationType    string `json:"relation_type"`
	Rationale       string `json:"rationale"`
	Uncertainty     string `json:"uncertainty,omitempty"`
}

type MaintenanceTopicProposal struct {
	Topic       string `json:"topic"`
	Rationale   string `json:"rationale"`
	Uncertainty string `json:"uncertainty,omitempty"`
}

type MaintenanceGapProposal struct {
	Kind        string `json:"kind"`
	Theme       string `json:"theme"`
	Rationale   string `json:"rationale"`
	Uncertainty string `json:"uncertainty,omitempty"`
}

type MaintenanceLimitation struct {
	Code            string `json:"code,omitempty"`
	Message         string `json:"message,omitempty"`
	Kind            string `json:"kind,omitempty"`
	TargetVersionID string `json:"target_version_id,omitempty"`
	Reason          string `json:"reason,omitempty"`
}

type FindingEvidence struct {
	Kind           string `json:"kind"`
	Basis          string `json:"basis,omitempty"`
	ReadID         string `json:"read_id,omitempty"`
	InputOrigin    string `json:"input_origin,omitempty"`
	TargetSetID    string `json:"target_set_id,omitempty"`
	SourceID       string `json:"source_id,omitempty"`
	VersionID      string `json:"version_id,omitempty"`
	PagePath       string `json:"page_path,omitempty"`
	RegionID       string `json:"region_id,omitempty"`
	Path           string `json:"path,omitempty"`
	SnapshotSHA256 string `json:"snapshot_sha256,omitempty"`
	ByteSize       int64  `json:"byte_size,omitempty"`
}

type MaintenanceOutputEnvelope struct {
	Relations   []MaintenanceRelationProposal `json:"relations"`
	Topics      []MaintenanceTopicProposal    `json:"topics"`
	ContentGaps []MaintenanceGapProposal      `json:"content_gaps"`
	Limitations []MaintenanceLimitation       `json:"limitations"`
}

type MaintenanceProposalDecision struct {
	Category        string `json:"category"`
	Decision        string `json:"decision"`
	Reason          string `json:"reason"`
	Uncertainty     string `json:"uncertainty,omitempty"`
	TargetVersionID string `json:"target_version_id,omitempty"`
	TargetPagePath  string `json:"target_page_path,omitempty"`
	TargetRegionID  string `json:"target_region_id,omitempty"`
	RelationType    string `json:"relation_type,omitempty"`
	DowngradedFrom  string `json:"downgraded_from,omitempty"`
	MechanismKey    string `json:"mechanism_key,omitempty"`
	Topic           string `json:"topic,omitempty"`
	Kind            string `json:"kind,omitempty"`
	Theme           string `json:"theme,omitempty"`
}

type PreparedMaintenancePayload struct {
	Envelope                  MaintenanceOutputEnvelope    `json:"envelope"`
	InputDigest               string                       `json:"input_digest"`
	VerifiedDependencies      map[string]string            `json:"verified_dependencies,omitempty"`
	VerifiedEvidenceByUnit    map[string][]FindingEvidence `json:"verified_evidence_by_unit,omitempty"`
	VerifiedEvidenceByVersion map[string][]FindingEvidence `json:"verified_evidence_by_version,omitempty"`
	VerifiedFocalSourceTerms  []string                     `json:"verified_focal_source_terms,omitempty"`
	PartialSourceUnits        map[string]bool              `json:"partial_source_units,omitempty"`
	PartialSourceVersions     map[string]bool              `json:"partial_source_versions,omitempty"`
}

type ParsedCronFields struct {
	Raw                   string
	Minutes               [60]bool
	Hours                 [24]bool
	DaysOfMonth           [32]bool
	Months                [13]bool
	DaysOfWeek            [7]bool
	DomWild               bool
	DowWild               bool
	MatchingMinutesPerDay int
}

var cronTermPattern = regexp.MustCompile(`^(\*|[0-9]+(?:-[0-9]+)?)(?:/([0-9]+))?$`)

func ParseCronFields(expr string) (ParsedCronFields, error) {
	var spec ParsedCronFields
	trimmed := strings.TrimSpace(expr)
	parts := strings.Fields(trimmed)
	if len(parts) != 5 {
		return spec, fmt.Errorf("invalid cron expression %q: expected 5 fields", expr)
	}
	spec.Raw = strings.Join(parts, " ")
	spec.DomWild = parts[2] == "*"
	spec.DowWild = parts[4] == "*"

	mins, err := parseCronField(parts[0], 0, 59)
	if err != nil {
		return spec, err
	}
	minCount := 0
	for i, v := range mins {
		spec.Minutes[i] = v
		if v {
			minCount++
		}
	}
	hrs, err := parseCronField(parts[1], 0, 23)
	if err != nil {
		return spec, err
	}
	hrCount := 0
	for i, v := range hrs {
		spec.Hours[i] = v
		if v {
			hrCount++
		}
	}
	spec.MatchingMinutesPerDay = minCount * hrCount

	doms, err := parseCronField(parts[2], 1, 31)
	if err != nil {
		return spec, err
	}
	for i, v := range doms {
		spec.DaysOfMonth[i] = v
	}
	mons, err := parseCronField(parts[3], 1, 12)
	if err != nil {
		return spec, err
	}
	for i, v := range mons {
		spec.Months[i] = v
	}
	dows, err := parseCronField(parts[4], 0, 6)
	if err != nil {
		return spec, err
	}
	for i, v := range dows {
		spec.DaysOfWeek[i] = v
	}
	return spec, nil
}

func parseCronField(field string, minVal, maxVal int) ([]bool, error) {
	out := make([]bool, maxVal+1)
	if field == "" {
		return nil, errors.New("empty cron field")
	}
	for _, item := range strings.Split(field, ",") {
		match := cronTermPattern.FindStringSubmatch(item)
		if match == nil {
			return nil, fmt.Errorf("invalid cron term %q", item)
		}
		step := 1
		hasStep := false
		if match[2] != "" {
			parsedStep, err := strconv.Atoi(match[2])
			if err != nil || parsedStep < 1 {
				return nil, fmt.Errorf("invalid cron step %q", match[2])
			}
			step = parsedStep
			hasStep = true
		}
		var start, end int
		if match[1] == "*" {
			start, end = minVal, maxVal
		} else {
			parts := strings.Split(match[1], "-")
			a, err := strconv.Atoi(parts[0])
			if err != nil || a < minVal || a > maxVal {
				return nil, fmt.Errorf("cron range outside field %q", match[1])
			}
			if len(parts) == 2 {
				b, err := strconv.Atoi(parts[1])
				if err != nil || b < a || b > maxVal {
					return nil, fmt.Errorf("cron range outside field %q", match[1])
				}
				start, end = a, b
			} else if hasStep {
				start, end = a, maxVal
			} else {
				start, end = a, a
			}
		}
		for v := start; v <= end; {
			out[v] = true
			if step > end-v {
				break
			}
			v += step
		}
	}
	return out, nil
}
