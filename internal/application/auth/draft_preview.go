package auth

import (
	"encoding/json"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"strings"
)

// A draft renderer channel is not a published version locator. Only the exact
// authorized draft-open receipt may use this typed immutable candidate identity.
func candidateRenderResponse(tx app.WriteTx, actor domain.Session, r domain.Request, response domain.Response, channel string) (bool, error) {
	parts := strings.Split(strings.Trim(r.Target, "/"), "/")
	if len(parts) != 5 || parts[0] != "api" || parts[1] != "v1" || parts[2] != "drafts" || parts[4] != "render-sessions" || r.Method != "POST" || response.Status != 201 {
		return false, nil
	}
	if err := authorizeScope(tx, actor, domain.Request{Method: "GET", Target: "/api/v1/drafts/" + parts[3]}); err != nil {
		return false, err
	}
	var value struct {
		ID       string `json:"draft_id"`
		Revision int64  `json:"revision"`
		Page     string `json:"page_path"`
	}
	var input struct {
		Page string `json:"page_path"`
	}
	if json.Unmarshal(response.Body, &value) != nil || json.Unmarshal(r.Body, &input) != nil || value.ID != parts[3] || value.Page != input.Page || value.Revision < 1 {
		return false, domain.ErrReconciliation
	}
	draft, err := app.DraftCandidate(tx, value.ID, value.Revision)
	if err != nil {
		return false, err
	}
	if domain.DraftPreviewChannel(draft) != channel || domain.DraftValidator(draft) != r.Preconditions["if-match"] {
		return false, domain.ErrPrecondition
	}
	return true, nil
}

// DraftDeliveryAuthorityCurrent rechecks the original delivery credential and
// its captured/current exact-draft READ scope. Candidate/lifecycle checks remain
// with the renderer and receipt filter; cleanup of a known session is separate.
func (s *Service) DraftDeliveryAuthorityCurrent(tx app.WriteTx, kind, authorityID, principalID, draftID string) error {
	scope, err := s.deliveryScopeCurrent(tx, kind, authorityID, principalID)
	if err != nil {
		return err
	}
	return authorizeScope(tx, domain.Session{PrincipalID: principalID, Scope: scope}, domain.Request{Method: "GET", Target: "/api/v1/drafts/" + draftID})
}
