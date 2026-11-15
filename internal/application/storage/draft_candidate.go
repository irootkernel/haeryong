package storage

import "haeryong.local/haeryong/internal/domain"

// DraftCandidate resolves an unpublished complete candidate without creating a
// published version or allocating a public document identity.
func DraftCandidate(tx WriteTx, id string, revision int64) (domain.Draft, error) {
	d, err := tx.Draft(id)
	if err != nil {
		return d, err
	}
	if revision > 0 && d.Revision != revision {
		return d, domain.ErrPrecondition
	}
	if d.State != "ready" || d.ContentSetID == "" || len(d.PayloadSHA) != 64 {
		return d, domain.ErrTransition
	}
	if _, err = tx.Scope(d.ProjectID); err != nil {
		return d, err
	}
	if d.DocumentID != nil {
		document, e := tx.Document(*d.DocumentID)
		if e != nil {
			return d, e
		}
		if document.ProjectID != d.ProjectID || document.Lifecycle == "trash" || document.Lifecycle == "purged" {
			return d, domain.ErrNotFound
		}
	}
	if d.Lineage != nil {
		link, e := tx.GenerationLink(d.JobID)
		if e != nil {
			return d, e
		}
		for project, revision := range link.Permissions {
			current, e := tx.Scope(project)
			if e != nil {
				return d, e
			}
			if current.Project.PermissionsRevision != revision {
				return d, domain.ErrNotFound
			}
		}
		for _, id := range link.OriginVersions {
			if _, _, e := CheckSourceVersion(tx, domain.Session{Scope: domain.CredentialScope{Kind: "owner"}}, id); e != nil {
				return d, e
			}
		}
	}
	return d, nil
}

// DraftCandidateLifecycle freezes every output/origin document's monotonic
// invalidation generation for one delivery. Restore permits a fresh delivery;
// it cannot revive an existing delivery that missed the Trash interval.
func DraftCandidateLifecycle(tx WriteTx, d domain.Draft) (map[string]int64, error) {
	ids := map[string]bool{}
	if d.DocumentID != nil {
		ids[*d.DocumentID] = true
	}
	if d.Origin == "local_authoring" {
		if _, err := LocalCandidateIntent(tx, d); err != nil {
			return nil, err
		}
	} else {
		if d.Origin != "" {
			return nil, domain.ErrInvalidTarget
		}
		g, err := tx.GenerationIntent(d.JobID)
		if err != nil {
			return nil, err
		}
		for _, ref := range g.PriorReferences {
			ids[ref.DocumentID] = true
		}
	}
	if d.Lineage != nil {
		link, err := tx.GenerationLink(d.JobID)
		if err != nil {
			return nil, err
		}
		for _, id := range link.OriginVersions {
			v, err := tx.PublishedVersion(id)
			if err != nil {
				return nil, err
			}
			ids[v.DocumentID] = true
		}
	}
	out := map[string]int64{}
	for id := range ids {
		doc, err := tx.LifecycleDocument(id)
		if err != nil {
			return nil, err
		}
		if doc.Lifecycle == "trash" || doc.Lifecycle == "purged" {
			return nil, domain.ErrNotFound
		}
		out[id] = doc.TrashGeneration
	}
	return out, nil
}
