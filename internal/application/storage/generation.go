package storage

import "haeryong.local/haeryong/internal/domain"

// GenerationTx stores typed local application intent on the existing job and
// whole unpublished candidates. It does not own provider dispatch or retry.
type GenerationTx interface {
	CreateGenerationLink(domain.GenerationLink) error
	GenerationLink(string) (domain.GenerationLink, error)
	GenerationLinks(string, string, int) ([]domain.GenerationLink, error)
	GenerationSuccessor(string) (domain.GenerationLink, bool, error)
	CreateGenerationIntent(domain.GenerationIntent) error
	GenerationIntent(string) (domain.GenerationIntent, error)
	AdmitGeneration(domain.Job) error
	PrepareGenerationIntent(domain.GenerationIntent) error
	CreateDraft(domain.Draft) error
	Draft(string) (domain.Draft, error)
	Drafts(string, string, int, domain.CredentialScope) ([]domain.Draft, error)
	DraftHistory(string, int64, int) ([]domain.Draft, error)
	UpdateDraft(domain.Draft, int64) error
	WorkflowSelection(string) (domain.WorkflowSelection, error)
	PutWorkflowSelection(domain.WorkflowSelection, int64) error
	WorkflowPrincipalByBinding(string) (domain.WorkflowPrincipal, error)
}

// ProviderInputObjects describes retained non-source request bytes. It does
// not create a source target set or a producing-source observation.
func ProviderInputObjects(tx WriteTx, scope domain.ProviderScope) ([]domain.Object, error) {
	out := []domain.Object{}
	if scope.Invocation == nil {
		return out, nil
	}
	inv := scope.Invocation
	if (inv.Generation != nil && inv.Question != nil) || (inv.Maintenance != nil && (inv.Generation != nil || inv.Question != nil)) {
		return nil, domain.ErrInvalidTarget
	}
	if inv.Generation == nil && inv.Question == nil && inv.Maintenance == nil {
		if inv.PromptRef != nil {
			return nil, domain.ErrInvalidTarget
		}
		return out, nil
	}
	refs := []domain.ProviderText{}
	if inv.PromptRef != nil {
		if inv.Prompt != "" || inv.Maintenance != nil {
			return nil, domain.ErrInvalidTarget
		}
		refs = append(refs, *inv.PromptRef)
	}
	if inv.Generation != nil {
		for _, ref := range inv.Generation.References {
			refs = append(refs, domain.ProviderText{Hash: ref.ObjectHash, Size: ref.Size})
		}
	}
	if inv.Question != nil {
		q := inv.Question
		refs = append(refs, domain.ProviderText{Hash: q.Explanation.ObjectHash, Size: q.Explanation.Size})
		if q.Context != nil {
			refs = append(refs, domain.ProviderText{Hash: q.Context.Hash, Size: q.Context.Size})
		}
	}
	if inv.Maintenance != nil {
		if inv.Prompt == "" {
			return nil, domain.ErrInvalidTarget
		}
		for _, exp := range inv.Maintenance.Explanations {
			if exp.ObjectHash != "" {
				refs = append(refs, domain.ProviderText{Hash: exp.ObjectHash, Size: exp.Size})
			}
		}
	}
	seen := map[string]bool{}
	for _, ref := range refs {
		object, e := tx.Object(ref.Hash)
		if e != nil {
			return nil, e
		}
		if object.State != "ready" || object.Size != ref.Size {
			return nil, domain.ErrContentIntegrity
		}
		if !seen[object.Hash] {
			out = append(out, object)
			seen[object.Hash] = true
		}
	}
	return out, nil
}
