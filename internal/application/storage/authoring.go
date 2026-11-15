package storage

import (
	"encoding/json"
	"haeryong.local/haeryong/internal/domain"
)

type AuthoringTx interface {
	BeginAuthoringCapture(string, string) error
	EndAuthoringCapture(string) error
	AuthoringWork(string) (domain.AuthoringWork, error)
	AuthoringByDocument(string) (domain.AuthoringWork, error)
	AuthoringByOperation(string, string) (domain.AuthoringWork, error)
	PutAuthoringWork(domain.AuthoringWork, int64) error
	LocalDraftIntent(string) (domain.LocalDraftIntent, error)
	CreateLocalDraftIntent(domain.LocalDraftIntent) error
}

// LocalCandidateIntent refuses absent, mixed or forged local provenance. This
// does not relax the independent managed/finding generation branch.
func LocalCandidateIntent(tx WriteTx, d domain.Draft) (domain.LocalDraftIntent, error) {
	var zero domain.LocalDraftIntent
	if d.Origin != "local_authoring" || d.Lineage != nil {
		return zero, domain.ErrInvalidTarget
	}
	v, e := tx.LocalDraftIntent(d.JobID)
	if e != nil {
		return zero, e
	}
	j, e := tx.Job(d.JobID)
	if e != nil {
		return zero, e
	}
	i := v.Import
	if j.Kind != "local_authoring" || v.DraftID != d.ID || i.ProjectID != d.ProjectID || i.DocumentID != d.AllocatedDocumentID || i.NewDocument != (d.DocumentID == nil) || i.BaseVersionID != authoringValue(d.BaseVersionID) {
		return zero, domain.ErrInvalidTarget
	}
	var actor struct {
		PrincipalID string                 `json:"principal_id"`
		Scope       domain.CredentialScope `json:"credential_scope"`
	}
	if json.Unmarshal(j.Scope, &actor) != nil || actor.PrincipalID != v.PrincipalID || actor.Scope.Kind != "owner" {
		return zero, domain.ErrDenied
	}
	auth, e := tx.AuthState()
	if e != nil {
		return zero, e
	}
	if auth.OwnerID != v.PrincipalID {
		return zero, domain.ErrDenied
	}
	scope, e := tx.Scope(d.ProjectID)
	if e != nil {
		return zero, e
	}
	if scope.Project.PermissionsRevision != v.PermissionsRevision {
		return zero, domain.ErrDenied
	}
	return v, nil
}
func authoringValue(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
