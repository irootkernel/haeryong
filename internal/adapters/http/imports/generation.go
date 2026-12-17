package imports

import (
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	generation "haeryong.local/haeryong/internal/application/generation"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/security/session"
)

// NewGeneration delivers the existing imports and the Task04 generation/draft
// routes. Read-only/status clients do not gain generation by adapter presence.
var draftValidator = regexp.MustCompile(`^"draft-[0-9a-f]{64}"$`)

// NewDrafts serves imports and non-AI draft lifecycle/preview routes without
// enabling AI generation or retry endpoints.
func NewDrafts(core *importer.Service, preview ...http.Handler) http.Handler {
	h := &handler{core: core, drafts: true}
	if len(preview) > 0 {
		h.preview = preview[0]
	}
	return h
}

func NewGeneration(core *importer.Service, gen *generation.Service) http.Handler {
	return &handler{core: core, drafts: true, generation: gen}
}

func isDraftPath(path string) bool {
	return path == "drafts" || strings.HasPrefix(path, "drafts/")
}

func isDraftRetryPath(path string) bool {
	parts := strings.Split(path, "/")
	return len(parts) == 3 && parts[0] == "drafts" && parts[2] == "retry"
}

func (h *handler) generationRoutes(w http.ResponseWriter, r *http.Request, token, path string, parts []string, q url.Values) bool {
	if path != "generations" && !isDraftPath(path) {
		return false
	}
	if path == "generations" || isDraftRetryPath(path) {
		if h.generation == nil {
			return false
		}
	} else if !h.drafts && h.generation == nil {
		return false
	}
	if len(parts) >= 3 && parts[0] == "drafts" && (parts[2] == "files" || parts[2] == "file" || parts[2] == "render-sessions") {
		if h.preview == nil {
			fail(w, r, domain.ErrFeatureNotReady)
		} else {
			h.preview.ServeHTTP(w, r)
		}
		return true
	}
	isRead := r.Method == http.MethodGet || r.Method == http.MethodHead
	if isRead && parts[0] == "drafts" {
		var value any
		var err error
		switch {
		case len(parts) == 1:
			if !only(q, "project_id", "cursor", "scan_job_id") || q.Has("project_id") && q.Get("project_id") == "" || q.Has("cursor") && q.Get("cursor") == "" {
				fail(w, r, session.ErrInvalid)
				return true
			}
			value, err = h.core.DraftPage(r.Context(), token, q.Get("project_id"), q.Get("cursor"), q.Get("scan_job_id"))
		case len(parts) == 2:
			if !only(q) {
				fail(w, r, session.ErrInvalid)
				return true
			}
			var draft importer.DraftView
			draft, err = h.core.Draft(r.Context(), token, parts[1])
			value = draft
			if err == nil {
				w.Header().Set("ETag", draft.ETag)
			}
		case len(parts) == 3 && parts[2] == "history":
			if !only(q, "cursor") || q.Has("cursor") && q.Get("cursor") == "" {
				fail(w, r, session.ErrInvalid)
				return true
			}
			value, err = h.core.DraftHistoryPage(r.Context(), token, parts[1], q.Get("cursor"))
		default:
			fail(w, r, domain.ErrNotFound)
			return true
		}
		if err != nil {
			fail(w, r, err)
			return true
		}
		err = h.core.Auth.Guard(r.Context(), token, func() error {
			if r.Method == http.MethodHead {
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(200)
			} else {
				respond(w, r, 200, value)
			}
			return nil
		})
		if err != nil {
			fail(w, r, err)
		}
		return true
	}
	mutation := path == "generations" && r.Method == http.MethodPost || len(parts) == 2 && parts[0] == "drafts" && r.Method == http.MethodPatch || len(parts) == 3 && parts[0] == "drafts" && (parts[2] == "publish" || parts[2] == "reject" || parts[2] == "retry") && r.Method == http.MethodPost
	if !mutation {
		fail(w, r, domain.ErrNotFound)
		return true
	}
	if !only(q) {
		fail(w, r, session.ErrInvalid)
		return true
	}
	media, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || media != "application/json" || len(r.Header.Values("Content-Type")) != 1 {
		fail(w, r, session.ErrInvalid)
		return true
	}
	key, e := operationKey(r, false)
	if e != nil {
		fail(w, r, e)
		return true
	}
	if path == "generations" {
		input, e := generation.DecodeRequest(r.Body)
		if e != nil {
			fail(w, r, e)
			return true
		}
		response, e := h.generation.Start(r.Context(), token, key, input)
		durable(w, r, response, e)
		return true
	}
	etag, e := singleHeader(r, "If-Match", true)
	if e != nil {
		if len(r.Header.Values("If-Match")) == 0 {
			e = session.ErrMissing
		}
		fail(w, r, e)
		return true
	}
	if !draftValidator.MatchString(etag) {
		fail(w, r, session.ErrInvalid)
		return true
	}
	if len(parts) == 3 && parts[2] == "retry" {
		input, err := generation.DecodeRequest(r.Body)
		if err != nil {
			fail(w, r, err)
			return true
		}
		response, err := h.generation.Retry(r.Context(), token, key, parts[1], etag, input)
		durable(w, r, response, err)
		return true
	}
	if len(parts) == 3 {
		var empty struct{}
		if e = closedJSON(r.Body, &empty, nil); e != nil {
			fail(w, r, e)
			return true
		}
		var response domain.Response
		if parts[2] == "reject" {
			response, e = h.core.RejectDraftPost(r.Context(), token, key, parts[1], etag)
		} else {
			response, e = h.core.PublishDraft(r.Context(), token, key, parts[1], etag)
		}
		durable(w, r, response, e)
		return true
	}
	var input struct {
		Action   string              `json:"action"`
		Upload   *string             `json:"upload_id"`
		Metadata *importer.ObjectRef `json:"metadata_ref"`
	}
	if e = closedJSON(r.Body, &input, []string{"action"}); e != nil {
		fail(w, r, e)
		return true
	}
	switch input.Action {
	case "reject":
		if input.Upload != nil || input.Metadata != nil {
			fail(w, r, session.ErrInvalid)
			return true
		}
		response, e := h.core.RejectDraft(r.Context(), token, key, parts[1], etag)
		durable(w, r, response, e)
	case "replace":
		if input.Upload == nil {
			fail(w, r, session.ErrInvalid)
			return true
		}
		response, e := h.core.ReplaceDraft(r.Context(), token, key, parts[1], etag, *input.Upload, input.Metadata)
		durable(w, r, response, e)
	default:
		fail(w, r, session.ErrInvalid)
	}
	return true
}
