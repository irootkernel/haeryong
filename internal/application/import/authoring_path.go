package importer

import (
	"context"
	"encoding/json"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// The stored receipt contains no path. Only a fresh verified local response
// may append the currently selected physical path.
func (a *Authoring) localPath(ctx context.Context, token, checkout, action string, r domain.Response) (domain.Response, error) {
	if action != "open" && action != "takeover" && action != "reopen" {
		return r, nil
	}
	var v AuthoringView
	if e := json.Unmarshal(r.Body, &v); e != nil {
		return domain.Response{}, e
	}
	var w domain.AuthoringWork
	e := a.Core.Store.Write(ctx, func(tx app.WriteTx) error {
		actor, lib, e := a.owner(ctx, tx, token)
		if e != nil {
			return e
		}
		w, e = tx.AuthoringWork(v.WorkID)
		if e != nil {
			return e
		}
		if w.PrincipalID != actor.PrincipalID || lib.RuntimeGeneration != v.Precondition.Runtime || w.Revision != v.Precondition.Revision || w.Lease != v.Precondition.Lease {
			return domain.ErrPrecondition
		}
		return nil
	})
	if e != nil {
		return domain.Response{}, e
	}
	path, e := a.location(ctx, w, checkout)
	if e != nil {
		return domain.Response{}, e
	}
	v.AbsolutePath = path
	r.Body = encoded(v)
	return r, nil
}
