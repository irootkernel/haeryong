package render

import (
	"context"

	appauth "haeryong.local/haeryong/internal/application/auth"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

type draftSelection struct {
	ID, Page, ETag string
	Revision       int64
}

// DraftChannel is an opaque renderer identity, never a published version ID.
// Every replacement receives permanent distinct origin ownership, even when
// its authored bytes happen to match a previous revision.
func DraftChannel(d domain.Draft) string { return domain.DraftPreviewChannel(d) }

func renderTarget(tx app.WriteTx, channel string, candidate *draftSelection) (domain.Version, domain.Document, error) {
	if candidate == nil {
		v, err := visibleVersion(tx, channel)
		if err != nil {
			return v, domain.Document{}, err
		}
		d, err := tx.Document(v.DocumentID)
		return v, d, err
	}
	d, err := app.DraftCandidate(tx, candidate.ID, candidate.Revision)
	if err != nil {
		return domain.Version{}, domain.Document{}, err
	}
	if domain.DraftValidator(d) != candidate.ETag {
		return domain.Version{}, domain.Document{}, domain.ErrPrecondition
	}
	if DraftChannel(d) != channel {
		return domain.Version{}, domain.Document{}, domain.ErrPrecondition
	}
	entry, err := lookupTx(tx, d.ContentSetID, candidate.Page)
	if err != nil {
		return domain.Version{}, domain.Document{}, err
	}
	if entry.Kind != "file" || !domain.IsHTMLPath(entry.Path) {
		return domain.Version{}, domain.Document{}, domain.ErrInvalidTarget
	}
	// This internal content descriptor is never inserted into versions and its
	// document identity belongs only to the isolated candidate loader.
	return domain.Version{ID: channel, DocumentID: d.ID, ContentSetID: d.ContentSetID, PayloadSHA: d.PayloadSHA}, domain.Document{ID: d.ID, ProjectID: d.ProjectID}, nil
}

func (s *Service) OpenDraftWithIngress(ctx context.Context, token, key, id, page, etag string, ingress Ingress) (domain.Response, error) {
	if appauth.IsCockpit(ctx) && ingress.Remote {
		return domain.Response{}, domain.ErrDenied
	}
	if etag == "" {
		return domain.Response{}, sec.ErrMissing
	}
	if err := validPath(page); err != nil {
		return domain.Response{}, err
	}
	var d domain.Draft
	err := s.store.Write(ctx, func(tx app.WriteTx) error {
		_, err := s.auth.AuthenticateRequestWrite(ctx, tx, token, domain.Request{Method: "GET", Target: "/api/v1/drafts/" + id})
		if err != nil {
			return err
		}
		d, err = app.DraftCandidate(tx, id, 0)
		if err != nil {
			return err
		}
		if domain.DraftValidator(d) != etag {
			return domain.ErrPrecondition
		}
		return nil
	})
	if err != nil {
		return domain.Response{}, err
	}
	return s.open(ctx, token, key, DraftChannel(d), ingress, &draftSelection{ID: id, Page: page, ETag: etag, Revision: d.Revision})
}

func (s *Service) draftAuthorityCurrent(tx app.WriteTx, current snapshot) error {
	if err := s.auth.DraftDeliveryAuthorityCurrent(tx, current.authorityKind, current.authorityID, current.principalID, current.binding.DraftID); err != nil {
		return err
	}
	d, err := app.DraftCandidate(tx, current.binding.DraftID, current.binding.DraftRevision)
	if err != nil {
		if err == domain.ErrTransition || err == domain.ErrPrecondition {
			return domain.ErrNotFound
		}
		return err
	}
	if DraftChannel(d) != current.binding.VersionID {
		return domain.ErrNotFound
	}
	lifecycle, err := app.DraftCandidateLifecycle(tx, d)
	if err != nil {
		return err
	}
	if len(lifecycle) != len(current.draftLifecycle) {
		return domain.ErrNotFound
	}
	for id, generation := range lifecycle {
		if captured, ok := current.draftLifecycle[id]; !ok || captured != generation {
			return domain.ErrNotFound
		}
	}
	return nil
}

func (s *Service) draftControlChannel(ctx context.Context, token, id, sessionID string, ingress Ingress) (string, error) {
	current := s.snapshot(sessionID)
	if current.ID == "" || current.binding.DraftID != id {
		return "", &Error{Reason: ReasonUnknownSession}
	}
	if _, err := s.controlKnownSession(ctx, token, current.binding.VersionID, sessionID, ingress); err != nil {
		return "", err
	}
	return current.binding.VersionID, nil
}
func (s *Service) RenewDraftWithIngress(ctx context.Context, token, id, sessionID string, ingress Ingress) (domain.Response, error) {
	return s.renew(ctx, token, "", id, sessionID, ingress)
}
func (s *Service) CloseDraft(ctx context.Context, token, id, sessionID string) (domain.Response, error) {
	return s.CloseDraftWithIngress(ctx, token, id, sessionID, Ingress{})
}

func (s *Service) CloseDraftWithIngress(ctx context.Context, token, id, sessionID string, ingress Ingress) (domain.Response, error) {
	if appauth.IsCockpit(ctx) && ingress.Remote {
		return domain.Response{}, domain.ErrDenied
	}
	channel, err := s.draftControlChannel(ctx, token, id, sessionID, ingress)
	if err != nil {
		return domain.Response{}, err
	}
	return s.CloseWithIngress(ctx, token, channel, sessionID, ingress)
}
func (s *Service) contentVersion(tx app.WriteTx, id string) (domain.Version, error) {
	binding, found := s.BindingFor(id)
	if !found || binding.DraftID == "" {
		return visibleVersion(tx, id)
	}
	d, err := app.DraftCandidate(tx, binding.DraftID, binding.DraftRevision)
	if err != nil {
		return domain.Version{}, err
	}
	if DraftChannel(d) != id {
		return domain.Version{}, domain.ErrNotFound
	}
	return domain.Version{ID: id, DocumentID: d.ID, ContentSetID: d.ContentSetID, PayloadSHA: d.PayloadSHA}, nil
}
