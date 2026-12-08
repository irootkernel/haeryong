package importer

import (
	"context"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// WorkspaceAdmission validates physical baseline outside the SQL writer. Native
// results are never installed automatically: explicit materialize rechecks it.
func (a *Authoring) BindGeneration(ctx context.Context, tx app.WriteTx, token, operation string, g domain.GenerationIntent) (*domain.WorkspaceUpdate, error) {
	w, e := a.current(ctx, tx, token, g.WorkspaceUpdate)
	if e != nil {
		return nil, e
	}
	if !w.Released || w.ProjectID != g.ProjectID || value(w.DocumentID) != value(g.DocumentID) || value(w.BaseVersionID) != value(g.BaseVersionID) {
		return nil, domain.ErrConflict
	}
	if w.DraftID != "" {
		old, e := tx.Draft(w.DraftID)
		if e != nil {
			return nil, e
		}
		if old.State == "preparing" || old.State == "ready" {
			return nil, domain.ErrConflict
		}
	}
	w.DraftID = g.DraftID
	w.OperationID = operation
	if e = tx.PutAuthoringWork(w, w.Revision); e != nil {
		return nil, e
	}
	w, e = tx.AuthoringWork(w.ID)
	if e != nil {
		return nil, e
	}
	view := authoringView(w, "")
	return &view.Precondition, nil
}

func (a *Authoring) WorkspaceAdmission(ctx context.Context, token, checkout string, p *domain.WorkspaceUpdate) (domain.AuthoringWork, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var w domain.AuthoringWork
	e := a.Core.Store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		w, e = a.current(ctx, tx, token, p)
		if e != nil {
			return e
		}
		if !w.Released {
			return domain.ErrConflict
		}
		return nil
	})
	if e != nil {
		return w, e
	}
	root, e := a.location(ctx, w, checkout)
	if e != nil {
		return w, e
	}
	digest, e := AuthoringDigestFS(ctx, a.fsys(), root)
	if e != nil {
		return w, e
	}
	if digest != p.Digest {
		return w, domain.ErrPrecondition
	}
	return w, nil
}
