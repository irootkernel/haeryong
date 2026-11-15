package auth

import (
	"encoding/json"
	"errors"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func visibleAuthoringRequest(tx app.WriteTx, r domain.Request) error {
	var in struct {
		Work         string                  `json:"work_id"`
		Project      string                  `json:"project_id"`
		Document     *string                 `json:"document_id"`
		Receipt      string                  `json:"receipt_id"`
		Precondition *domain.WorkspaceUpdate `json:"precondition"`
	}
	if json.Unmarshal(r.Body, &in) != nil {
		return domain.ErrInvalidTarget
	}
	work := in.Work
	if in.Precondition != nil {
		work = in.Precondition.WorkID
	}
	var w domain.AuthoringWork
	var e error
	switch {
	case work != "":
		w, e = tx.AuthoringWork(work)
	case in.Receipt != "":
		w, e = tx.AuthoringByOperation(r.Key.PrincipalID, in.Receipt)
	case in.Document != nil:
		w, e = tx.AuthoringByDocument(*in.Document)
		if errors.Is(e, domain.ErrNotFound) {
			d, err := tx.Document(*in.Document)
			if err != nil {
				return err
			}
			if d.ProjectID != in.Project || d.Lifecycle == "trash" || d.Lifecycle == "purged" {
				return domain.ErrNotFound
			}
			_, err = tx.Scope(d.ProjectID)
			return err
		}
	default:
		w, e = tx.AuthoringByOperation(r.Key.PrincipalID, r.Key.OperationID)
		if errors.Is(e, domain.ErrNotFound) && in.Project != "" {
			_, e = tx.Scope(in.Project)
			return e
		}
	}
	if e != nil {
		return e
	}
	if w.PrincipalID != r.Key.PrincipalID {
		return domain.ErrDenied
	}
	if _, e = tx.Scope(w.ProjectID); e != nil {
		return e
	}
	if w.DocumentID != nil {
		d, e := tx.Document(*w.DocumentID)
		if e != nil {
			return e
		}
		if d.Lifecycle == "trash" || d.Lifecycle == "purged" {
			return domain.ErrNotFound
		}
	}
	return nil
}
