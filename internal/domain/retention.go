package domain

import (
	"encoding/json"
	"time"
)

// Clock separates pure wall-clock UTC readings (monotonic reading stripped)
// from monotonic elapsed process time.
type Clock interface {
	WallNow() time.Time
	MonoNow() time.Duration
}

type RetentionPolicy struct {
	AutoPurgeEnabled   bool   `json:"auto_purge_enabled"`
	Trash              string `json:"trash"`
	Backups            string `json:"backups"`
	CompletedJobDetail string `json:"completed_job_detail"`
	DiagnosticData     string `json:"diagnostic_data"`
}

type RetentionConfirmation struct {
	ConfigRevision   int64  `json:"config_revision"`
	PlanID           string `json:"plan_id"`
	OwnerPrincipalID string `json:"owner_principal_id"`
	ConfirmedAt      string `json:"confirmed_at"`
}

type RetentionState struct {
	LastObservedWallAt     string `json:"last_observed_wall_at"`
	ClockAnomalyPaused     bool   `json:"clock_anomaly_paused"`
	ClockAnomalyReason     string `json:"clock_anomaly_reason"`
	ClockAnomalyFromAt     string `json:"clock_anomaly_from_at"`
	ClockAnomalyToAt       string `json:"clock_anomaly_to_at"`
	ClockAnomalyDetectedAt string `json:"clock_anomaly_detected_at"`
	ClockReconciledAt      string `json:"clock_reconciled_at"`
	ClockReconciledBy      string `json:"clock_reconciled_by"`
	LastEvaluatedAt        string `json:"last_evaluated_at"`
	LastRunJobID           string `json:"last_run_job_id"`
	LastConfigRevision     int64  `json:"last_config_revision"`
	UpdatedAt              string `json:"updated_at"`
}

type RetentionRun struct {
	JobID             string          `json:"job_id"`
	RuntimeGeneration string          `json:"runtime_generation"`
	ConfigRevision    int64           `json:"config_revision"`
	OwnerID           string          `json:"owner_id"`
	TriggerKind       string          `json:"trigger_kind"`
	Stage             string          `json:"stage"`
	ActiveSlot        *int            `json:"active_slot,omitempty"`
	PauseReason       string          `json:"pause_reason,omitempty"`
	CursorJSON        json.RawMessage `json:"cursor_json"`
	SummaryJSON       json.RawMessage `json:"summary_json"`
	StartedAt         string          `json:"started_at"`
	UpdatedAt         string          `json:"updated_at"`
	FinishedAt        *string         `json:"finished_at,omitempty"`
}

type RetentionAuditEntry struct {
	AuditID           string          `json:"audit_id"`
	JobID             *string         `json:"job_id"`
	RunConfigRevision int64           `json:"run_config_revision"`
	Category          string          `json:"category"`
	TargetKind        string          `json:"target_kind"`
	TargetID          string          `json:"target_id"`
	Outcome           string          `json:"outcome"`
	Reason            string          `json:"reason"`
	Detail            json.RawMessage `json:"detail"`
	CreatedAt         string          `json:"created_at"`
}

type RetentionAuditPage struct {
	Items      []RetentionAuditEntry `json:"items"`
	NextCursor *string               `json:"next_cursor"`
}

type ProtectedTreeItem struct {
	ID     string `json:"id"`
	Class  string `json:"class"`
	Reason string `json:"reason"`
}

type ProtectedTreeClassSummary struct {
	Class  string              `json:"class"`
	Policy string              `json:"policy"`
	Count  int                 `json:"count"`
	Items  []ProtectedTreeItem `json:"items"`
}

type ProtectedTreesSummary struct {
	Policy     string                      `json:"policy"`
	TotalCount int                         `json:"total_count"`
	Classes    []ProtectedTreeClassSummary `json:"classes"`
}

type ProtectedTreeDBRow struct {
	WorkID         string
	ProjectID      string
	Status         string
	Installing     string
	Displaced      string
	RetainedDir    string
	ConflictReason string
	LeaseExpiresAt string
}

type RetentionClockStatus struct {
	Paused             bool   `json:"paused"`
	Reason             string `json:"reason,omitempty"`
	FromAt             string `json:"from_at,omitempty"`
	ToAt               string `json:"to_at,omitempty"`
	DetectedAt         string `json:"detected_at,omitempty"`
	ReconciledAt       string `json:"reconciled_at,omitempty"`
	LastObservedWallAt string `json:"last_observed_wall_at,omitempty"`
}

type RetentionStatusSummary struct {
	Available                   bool                 `json:"available"`
	AutoPurgeEnabled            bool                 `json:"auto_purge_enabled"`
	OwnerConfirmed              bool                 `json:"owner_confirmed"`
	ConfirmationReason          string               `json:"confirmation_reason,omitempty"`
	ConfigRevision              int64                `json:"config_revision"`
	Paused                      bool                 `json:"paused"`
	PauseReason                 string               `json:"pause_reason,omitempty"`
	Clock                       RetentionClockStatus `json:"clock"`
	ActiveJobID                 *string              `json:"active_job_id"`
	ActiveJobState              *string              `json:"active_job_state"`
	ActiveJobPauseReason        *string              `json:"active_job_pause_reason,omitempty"`
	LastRunJobID                *string              `json:"last_run_job_id"`
	LastEvaluatedAt             *string              `json:"last_evaluated_at"`
	CommittedRetirementsPending int                  `json:"committed_retirements_pending"`
	RetirementUnavailableCount  int                  `json:"retirement_unavailable_count"`
	ProtectedTreesCount         int                  `json:"protected_trees_count"`
	Categories                  map[string]string    `json:"categories"`
}

type RetentionCategoryEligibility struct {
	Category            string         `json:"category"`
	ConfiguredDuration  string         `json:"configured_duration"`
	Finite              bool           `json:"finite"`
	Authorized          bool           `json:"authorized"`
	BlockedReason       string         `json:"blocked_reason,omitempty"`
	EligibleCount       int            `json:"eligible_count"`
	ProtectedCount      int            `json:"protected_count"`
	IneligibleCount     int            `json:"ineligible_count"`
	ReconciliationCount int            `json:"reconciliation_count"`
	Reasons             map[string]int `json:"reasons,omitempty"`
}

type BackupRetirementSummary struct {
	SetID       string `json:"set_id"`
	Stage       string `json:"stage"`
	Disposition string `json:"disposition"`
	Reason      string `json:"reason"`
	CompletedAt string `json:"completed_at,omitempty"`
}

type RetentionEligibilityReport struct {
	Status                 RetentionStatusSummary         `json:"status"`
	Categories             []RetentionCategoryEligibility `json:"categories"`
	ProtectedTrees         ProtectedTreesSummary          `json:"protected_trees"`
	UnavailableRetirements []BackupRetirementSummary      `json:"unavailable_retirements"`
}

type ConfirmedRetentionEvaluation struct {
	ConfigRevision     int64
	ConfigActor        string
	OwnerPrincipalID   string
	Policy             RetentionPolicy
	RecoveryHoldActive bool
	OwnerConfirmed     bool
	Authorized         bool
	Reason             string
}

type RetentionEligibilityCounts struct {
	TrashEligible        int
	TrashProtected       int
	TrashIneligible      int
	TrashReasons         map[string]int
	BackupsEligible      int
	BackupsProtected     int
	BackupsIneligible    int
	BackupsPending       int
	BackupsUnavailable   []BackupRetirementSummary
	BackupsReasons       map[string]int
	DetailEligible       int
	DetailProtected      int
	DetailIneligible     int
	DetailReasons        map[string]int
	DiagnosticEligible   int
	DiagnosticProtected  int
	DiagnosticIneligible int
	DiagnosticReasons    map[string]int
}

// RetentionDueProbeCursor tracks bounded rotating scan progress across
// scheduled polls without scanning full histories under Store.Write.
type RetentionDueProbeCursor struct {
	CategoryIndex     int
	SkipCategories    [4]bool
	TrashAfterID      string
	BackupAfterID     string
	BackupOwnedCount  int
	BackupFirstAgedID string
	DetailAfterID     string
	EventAfterEpoch   string
	AuditAfterTime    string
	AuditAfterID      string
}

// RetentionDueProbeResult reports the outcome of one bounded scheduled probe.
type RetentionDueProbeResult struct {
	HasDue      bool
	DueCategory string
	DueKey      string
	NextCursor  RetentionDueProbeCursor
	ScannedRows int
}

// BackupRetirementDecision carries the exact outcome, reason, deciding
// configuration revision, and wall sample from a guarded backup retirement.
type BackupRetirementDecision struct {
	Outcome        string
	Reason         string
	ConfigRevision int64
	DecidedAt      time.Time
	AuditRecorded  bool
}
