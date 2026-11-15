package domain

// AuthoringWork is a durable selection, never publication authority. Physical
// payloads are mutable and deliberately excluded from coherent backups.
type AuthoringWork struct {
	ID                    string  `json:"work_id"`
	ProjectID             string  `json:"project_id"`
	DocumentID            *string `json:"document_id"`
	BaseVersionID         *string `json:"base_version_id"`
	DraftID               string  `json:"draft_id,omitempty"`
	CandidateBaseID       string  `json:"candidate_base_id,omitempty"`
	CandidateBaseRevision int64   `json:"candidate_base_revision,omitempty"`
	OperationID           string  `json:"operation_id,omitempty"`
	PrincipalID           string
	Revision              int64  `json:"revision"`
	Runtime               string `json:"profile_generation"`
	Lease                 string `json:"lease,omitempty"`
	Released              bool   `json:"released"`
	Instance              string
	Digest                string `json:"tree_sha256"`
	Checkout              string
	Superseded            []string `json:"superseded_leases,omitempty"`
	Installing            string
	Displaced             string
}

// LocalDraftIntent explicitly accounts for a non-provider candidate. It cannot
// contain generation/finding authorization or represent an executed attempt.
type LocalDraftIntent struct {
	JobID, DraftID, WorkID, PrincipalID, AuthEpoch string
	PermissionsRevision                            int64
	Import                                         ImportIntent
}

// WorkspaceUpdate is captured at admission, never inferred from output bytes.
type WorkspaceUpdate struct {
	CandidateBaseID       string  `json:"candidate_base_id,omitempty"`
	CandidateBaseRevision int64   `json:"candidate_base_revision,omitempty"`
	WorkID                string  `json:"work_id"`
	Lease                 string  `json:"lease"`
	Runtime               string  `json:"profile_generation"`
	Revision              int64   `json:"work_revision"`
	Digest                string  `json:"tree_sha256"`
	BaseVersionID         *string `json:"base_version_id"`
}
