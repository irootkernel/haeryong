package importer

import (
	"context"
	"reflect"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

// authoringSelection requires every supplied selector to describe one binding.
// A valid lease for another same-project pending work never selects this tree.
func authoringSelection(tx app.WriteTx, w domain.AuthoringWork, in AuthoringRequest) error {
	if in.WorkID != "" && in.WorkID != w.ID ||
		in.ProjectID != "" && in.ProjectID != w.ProjectID ||
		in.DocumentID != nil && !reflect.DeepEqual(in.DocumentID, w.DocumentID) ||
		in.Precondition != nil && in.Precondition.WorkID != w.ID {
		return domain.ErrPrecondition
	}
	if in.ReceiptID != "" {
		selected, e := tx.AuthoringByOperation(w.PrincipalID, in.ReceiptID)
		if e != nil {
			return e
		}
		if selected.ID != w.ID {
			return domain.ErrPrecondition
		}
	}
	return nil
}

// ValidateSelection checks stable binding identity without reevaluating mutable
// lease/base/digest state. Exact completed receipts still replay before those
// stale preconditions, under the existing current-authority receipt guard.
func (a *Authoring) ValidateSelection(ctx context.Context, token string, in AuthoringRequest) error {
	if in.Precondition == nil {
		return sec.ErrMissing
	}
	return a.Core.Store.Write(ctx, func(tx app.WriteTx) error {
		actor, _, e := a.owner(ctx, tx, token)
		if e != nil {
			return e
		}
		w, e := tx.AuthoringWork(in.Precondition.WorkID)
		if e != nil {
			return e
		}
		if w.PrincipalID != actor.PrincipalID {
			return domain.ErrDenied
		}
		return authoringSelection(tx, w, in)
	})
}
