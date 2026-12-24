package manager

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"haeryong.local/haeryong/internal/adapters/http/requestmeta"
	appauth "haeryong.local/haeryong/internal/application/auth"
	appmanager "haeryong.local/haeryong/internal/application/manager"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/security/session"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type handler struct {
	core *appmanager.Service
	auth *appauth.Service
}

type missingHeader string

func (e missingHeader) Error() string { return "missing required header" }

// New returns the additive owner-only HTTP handler for manager tool-call audit
// reads and accepting text correction proposals into unpublished draft candidates.
func New(core *appmanager.Service, auth *appauth.Service) http.Handler {
	return &handler{core: core, auth: auth}
}

func route(r *http.Request) []string {
	trimmed := strings.Trim(strings.TrimPrefix(r.URL.EscapedPath(), "/api/v1/"), "/")
	if trimmed == "" {
		return nil
	}
	parts := strings.Split(trimmed, "/")
	for i, part := range parts {
		decoded, err := url.PathUnescape(part)
		if err != nil {
			return nil
		}
		parts[i] = decoded
	}
	return parts
}

func (h *handler) Handles(r *http.Request) bool {
	if h == nil || h.core == nil || h.auth == nil {
		return false
	}
	p := route(r)
	if len(p) == 3 && p[0] == "findings" && p[1] != "" && p[2] == "correction-draft" && r.Method == http.MethodPost {
		return true
	}
	if len(p) == 4 && p[0] == "manager" && p[1] == "attempts" && p[2] != "" && p[3] == "tool-calls" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		return true
	}
	if len(p) == 2 && p[0] == "manager" && p[1] == "notes" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		return true
	}
	if len(p) == 3 && p[0] == "manager" && p[1] == "notes" && p[2] != "" && (r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodDelete) {
		return true
	}
	if len(p) == 2 && p[0] == "manager" && p[1] == "personas" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		return true
	}
	return false
}

func bearer(r *http.Request) (string, error) {
	if appauth.IsCockpit(r.Context()) {
		return "", nil
	}
	values := r.Header.Values("Authorization")
	if len(values) == 0 {
		return "", session.ErrRequired
	}
	if len(values) != 1 || !strings.HasPrefix(values[0], "Bearer ") {
		return "", session.ErrInvalid
	}
	token := strings.TrimPrefix(values[0], "Bearer ")
	if !session.ValidSecret(token) {
		return "", session.ErrInvalid
	}
	return token, nil
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, data any) {
	id := requestmeta.ID(r, func() string { return "" })
	if id != "" {
		w.Header().Set(requestmeta.RequestIDHeader, id)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data, "request_id": id})
	}
}

func writeErr(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusServiceUnavailable
	code := "SERVICE_RECOVERING"
	var mh missingHeader
	details := map[string]any{}
	switch {
	case errors.As(err, &mh):
		status, code = http.StatusPreconditionRequired, "PRECONDITION_REQUIRED"
		details["missing"] = string(mh)
	case errors.Is(err, session.ErrRequired):
		status, code = http.StatusUnauthorized, "AUTH_REQUIRED"
	case errors.Is(err, session.ErrExpired):
		status, code = http.StatusUnauthorized, "SESSION_EXPIRED"
	case errors.Is(err, session.ErrRevoked):
		status, code = http.StatusUnauthorized, "SESSION_REVOKED"
	case errors.Is(err, session.ErrInvalid):
		status, code = http.StatusBadRequest, "INVALID_REQUEST"
	case errors.Is(err, domain.ErrDenied):
		status, code = http.StatusForbidden, "FORBIDDEN"
	case errors.Is(err, domain.ErrNotFound):
		status, code = http.StatusNotFound, "NOT_FOUND"
	case errors.Is(err, domain.ErrPrecondition):
		status, code = http.StatusPreconditionFailed, "PRECONDITION_FAILED"
	case errors.Is(err, domain.ErrManagerStaleBase):
		status, code = http.StatusConflict, "VERSION_CONFLICT"
	case errors.Is(err, domain.ErrManagerNoMatch):
		status, code = http.StatusConflict, "NO_MATCH"
	case errors.Is(err, domain.ErrManagerAmbiguous):
		status, code = http.StatusConflict, "AMBIGUOUS_MATCH"
	case errors.Is(err, domain.ErrConflict), errors.Is(err, domain.ErrTransition):
		status, code = http.StatusConflict, "INVALID_TRANSITION"
	case errors.Is(err, domain.ErrInvalidTarget):
		status, code = http.StatusBadRequest, "INVALID_REQUEST"
	}
	id := requestmeta.ID(r, func() string { return "" })
	if id != "" {
		w.Header().Set(requestmeta.RequestIDHeader, id)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		errObj := map[string]any{"code": code, "message": err.Error(), "retryable": false}
		if len(details) > 0 {
			errObj["details"] = details
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error":      errObj,
			"request_id": id,
		})
	}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	token, err := bearer(r)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	actor, err := h.auth.Authenticate(r.Context(), token)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	if actor.Scope.Kind != "owner" {
		writeErr(w, r, domain.ErrDenied)
		return
	}
	p := route(r)
	switch {
	case len(p) == 3 && p[0] == "findings" && p[2] == "correction-draft" && r.Method == http.MethodPost:
		keys := r.Header.Values("Idempotency-Key")
		if len(keys) == 0 {
			writeErr(w, r, missingHeader("Idempotency-Key"))
			return
		}
		if len(keys) != 1 || !uuidPattern.MatchString(keys[0]) {
			writeErr(w, r, session.ErrInvalid)
			return
		}
		tags := r.Header.Values("If-Match")
		if len(tags) == 0 {
			writeErr(w, r, missingHeader("If-Match"))
			return
		}
		if len(tags) != 1 || !strings.HasPrefix(tags[0], `"`) || !strings.HasSuffix(tags[0], `"`) {
			writeErr(w, r, session.ErrInvalid)
			return
		}
		req := domain.Request{
			Key:           domain.OperationKey{PrincipalID: actor.PrincipalID, OperationID: keys[0]},
			Method:        http.MethodPost,
			Target:        "/api/v1/findings/" + url.PathEscape(p[1]) + "/correction-draft",
			Body:          []byte("{}"),
			Preconditions: map[string]string{"if-match": tags[0]},
		}
		resp, err := h.core.AcceptTextCorrectionIdempotent(r.Context(), h.auth.Authority(token), req, actor.PrincipalID, p[1], tags[0])
		if err != nil {
			writeErr(w, r, err)
			return
		}
		for k, v := range resp.Headers {
			if k == "ETag" || k == "Location" {
				w.Header().Set(k, v)
			}
		}
		var data any
		if json.Unmarshal(resp.Body, &data) != nil {
			data = json.RawMessage(resp.Body)
		}
		writeJSON(w, r, resp.Status, data)
	case len(p) == 4 && p[0] == "manager" && p[1] == "attempts" && p[3] == "tool-calls":
		var afterSeq int64
		if raw := r.URL.Query().Get("cursor"); raw != "" {
			v, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || v < 0 {
				writeErr(w, r, domain.ErrInvalidTarget)
				return
			}
			afterSeq = v
		}
		var limit int
		if raw := r.URL.Query().Get("limit"); raw != "" {
			v, err := strconv.Atoi(raw)
			if err != nil {
				writeErr(w, r, domain.ErrInvalidTarget)
				return
			}
			limit = v
		}
		page, err := h.core.ListToolCalls(r.Context(), p[2], afterSeq, limit)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, r, http.StatusOK, page)
	case len(p) == 2 && p[0] == "manager" && p[1] == "notes" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		includeExpired := true
		if raw := r.URL.Query().Get("include_expired"); raw != "" {
			parsed, err := strconv.ParseBool(raw)
			if err != nil {
				writeErr(w, r, domain.ErrInvalidTarget)
				return
			}
			includeExpired = parsed
		}
		var limit int
		if raw := r.URL.Query().Get("limit"); raw != "" {
			v, err := strconv.Atoi(raw)
			if err != nil {
				writeErr(w, r, domain.ErrInvalidTarget)
				return
			}
			limit = v
		}
		filter := domain.ManagerNoteFilter{
			ScopeKind:      r.URL.Query().Get("scope_kind"),
			ProjectID:      r.URL.Query().Get("project_id"),
			Topic:          r.URL.Query().Get("topic"),
			IncludeExpired: includeExpired,
		}
		page, err := h.core.ListNotes(r.Context(), filter, r.URL.Query().Get("cursor"), limit)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, r, http.StatusOK, page)
	case len(p) == 3 && p[0] == "manager" && p[1] == "notes" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		note, err := h.core.GetNote(r.Context(), p[2])
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, r, http.StatusOK, note)
	case len(p) == 3 && p[0] == "manager" && p[1] == "notes" && r.Method == http.MethodDelete:
		if err := h.core.DeleteNote(r.Context(), p[2]); err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, r, http.StatusOK, map[string]any{"note_id": p[2], "deleted": true})
	case len(p) == 2 && p[0] == "manager" && p[1] == "personas" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		view, err := h.core.ListPersonas(r.Context())
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, r, http.StatusOK, view)
	default:
		writeErr(w, r, domain.ErrNotFound)
	}
}
