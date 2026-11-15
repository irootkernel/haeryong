package domain

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

type DraftView struct {
	CandidateOrigin     string        `json:"candidate_origin,omitempty"`
	DocumentPurpose     string        `json:"document_purpose,omitempty"`
	ProjectNameSnapshot string        `json:"project_name_snapshot,omitempty"`
	ID                  string        `json:"draft_id"`
	ProjectID           string        `json:"project_id"`
	DocumentID          *string       `json:"document_id"`
	BaseVersionID       *string       `json:"base_version_id"`
	JobID               string        `json:"job_id"`
	State               string        `json:"state"`
	Intent              string        `json:"intent"`
	Revision            int64         `json:"revision"`
	CreatedAt           string        `json:"created_at"`
	UpdatedAt           string        `json:"updated_at"`
	PayloadSHA          *string       `json:"payload_sha256"`
	MetadataSHA         *string       `json:"metadata_sha256"`
	PublishedVersionID  *string       `json:"published_version_id"`
	FailureReason       *string       `json:"failure_reason"`
	ETag                string        `json:"etag"`
	Lineage             *DraftLineage `json:"generation_link,omitempty"`
}

func ViewDraft(d Draft) DraftView {
	v := DraftView{ID: d.ID, ProjectID: d.ProjectID, DocumentID: d.DocumentID, BaseVersionID: d.BaseVersionID, JobID: d.JobID, State: d.State, Intent: d.Intent, Revision: d.Revision, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt, PayloadSHA: draftString(d.PayloadSHA), MetadataSHA: draftString(d.MetadataHash), PublishedVersionID: draftString(d.PublishedVersionID), FailureReason: draftString(d.FailureReason)}
	v.CandidateOrigin = d.ContentOrigin
	if v.CandidateOrigin == "" && d.Origin == "local_authoring" {
		v.CandidateOrigin = "local_authoring"
	}
	v.Lineage = d.Lineage
	v.DocumentPurpose = d.DocumentPurpose
	v.ProjectNameSnapshot = d.ProjectNameSnapshot
	v.ETag = fmt.Sprintf("\"draft-%x\"", sha256.Sum256(draftJSON(v)))
	return v
}

func DraftValidator(d Draft) string { return ViewDraft(d).ETag }
func draftString(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}
func draftJSON(v any) []byte { b, _ := json.Marshal(v); return b }
