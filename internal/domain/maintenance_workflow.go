package domain

import "encoding/json"

// OwnerContentCreateEligible separates automatic admission refusal from the
// owner\'s explicit request. Current authority and revision guards still apply.
func OwnerContentCreateEligible(f Finding) bool {
	if f.Kind != "new_version_proposal" && f.Kind != "new_document_proposal" {
		return false
	}
	if f.Status == "proposed" {
		return true
	}
	if f.Status != "blocked" {
		return false
	}
	switch f.Reason {
	case "generation_admission_refused", "generation_unavailable", "provider_attempt_budget_exhausted", "run_budget_exhausted", "quota_exhausted", "provider_budget_exhausted", "usage_not_allowed":
		return true
	default:
		return false
	}
}

// DraftLineage records admission, independently of candidate and job state.
// The root finding and every predecessor remain historical after a retry.
type DraftLineage struct {
	FindingID          string  `json:"finding_id"`
	FindingRevision    int64   `json:"finding_revision"`
	ScanJobID          string  `json:"scan_job_id"`
	AdmissionKind      string  `json:"admission_kind"`
	RootDraftID        string  `json:"root_draft_id"`
	PredecessorDraftID *string `json:"predecessor_draft_id"`
}

// GenerationLink adds no execution state: the existing job, draft and provider
// attempt own work. The association provides immutable origin and retry CAS.
type GenerationLink struct {
	DraftLineage
	JobID, DraftID, CreatedAt string
	OwnerBasis                json.RawMessage
	OriginVersions            []string
	Permissions               map[string]int64
}

type ScanSnapshotBasis struct {
	Kind        string          `json:"kind"`
	AsOf        *string         `json:"as_of"`
	RunRevision int64           `json:"run_revision"`
	MetricKnown map[string]bool `json:"metric_known"`
}

type MaintenanceCounts struct {
	AsOf                     string          `json:"as_of"`
	Basis                    string          `json:"basis"`
	Drafts                   int             `json:"drafts"`
	DraftsByState            map[string]int  `json:"drafts_by_state"`
	DraftsByAdmission        map[string]int  `json:"drafts_by_admission"`
	ProviderAttempts         int             `json:"provider_attempts"`
	AutomaticAttempts        int             `json:"automatic_attempts"`
	ExplicitAttempts         int             `json:"explicit_attempts"`
	Usage                    json.RawMessage `json:"usage"`
	AffectedReviewedVersions int             `json:"affected_reviewed_versions"`
}

type MaintenanceReport struct {
	JobID         string            `json:"job_id"`
	RunSnapshot   ScanReport        `json:"run_snapshot"`
	SnapshotBasis ScanSnapshotBasis `json:"snapshot_basis"`
	Current       MaintenanceCounts `json:"current"`
	MembersURL    string            `json:"members_url"`
	ItemsURL      string            `json:"items_url"`
	FindingsURL   string            `json:"findings_url"`
	DraftsURL     string            `json:"drafts_url"`
	ETag          string            `json:"etag"`
}

// A masked member retains its ordinal/denominator while disclosing no removed
// identity. Fixed membership is never substituted for an actual source capture.
type ScanMember struct {
	Ordinal           int             `json:"ordinal"`
	Availability      string          `json:"availability"`
	ProjectID         *string         `json:"project_id"`
	DocumentID        *string         `json:"document_id"`
	VersionID         *string         `json:"version_id"`
	ExclusionReason   *string         `json:"exclusion_reason"`
	MaterializedUnits int             `json:"materialized_units"`
	RequiredUnits     int             `json:"required_units"`
	EnumerationState  string          `json:"enumeration_state"`
	Coverage          json.RawMessage `json:"coverage"`
	ReviewedImpact    []ReviewImpact  `json:"reviewed_impact"`
}

type ReviewImpact struct {
	ReviewRevision int64   `json:"review_revision"`
	ReviewedAt     *string `json:"reviewed_at"`
	Kind           string  `json:"kind"`
	FindingID      *string `json:"finding_id"`
	AssessmentID   *string `json:"assessment_id"`
	DraftID        *string `json:"draft_id"`
}

type ScanItemView struct {
	Ordinal      int     `json:"ordinal"`
	Availability string  `json:"availability"`
	UnitKind     string  `json:"unit_kind"`
	VersionID    *string `json:"version_id"`
	PagePath     *string `json:"page_path"`
	RegionID     *string `json:"region_id"`
	State        string  `json:"state"`
	Reason       *string `json:"reason"`
	FindingID    *string `json:"finding_id"`
}

type ScanPage[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
	ETag       string  `json:"etag"`
}
