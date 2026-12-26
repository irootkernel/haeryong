package configuration

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"haeryong.local/haeryong/internal/adapters/http/requestmeta"
	appauth "haeryong.local/haeryong/internal/application/auth"
	app "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/retention"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

type Handler struct{ Core *app.Service }

func New(core *app.Service) *Handler { return &Handler{core} }

func (*Handler) Handles(r *http.Request) bool {
	p := strings.TrimPrefix(r.URL.Path, "/api/v1/")
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	return p == "status" && read ||
		p == "configuration" && read ||
		p == "retention/eligibility" && read ||
		p == "retention/audit" && read ||
		p == "retention/reconcile-clock" && r.Method == http.MethodPost ||
		p == "configuration/plans" && r.Method == http.MethodPost ||
		strings.HasPrefix(p, "configuration/plans/") && strings.HasSuffix(p, "/commit") && r.Method == http.MethodPost
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	requestID := requestmeta.ID(r, func() string { id, _ := service.NewID(); return id })
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON := func(status int, payload any) {
		w.WriteHeader(status)
		if r.Method == http.MethodHead {
			return
		}
		_ = json.NewEncoder(w).Encode(payload)
	}
	fail := func(e error) {
		status, code := 503, "SERVICE_RECOVERING"
		var invalid *app.Error
		switch {
		case errors.As(e, &invalid) || errors.Is(e, sec.ErrInvalid) || errors.Is(e, retention.ErrInvalidRetention):
			status, code = 400, "INVALID_REQUEST"
		case errors.Is(e, retention.ErrIdempotencyRequired):
			status, code = 428, "PRECONDITION_REQUIRED"
		case errors.Is(e, sec.ErrRequired) || errors.Is(e, sec.ErrRevoked) || errors.Is(e, sec.ErrExpired):
			status, code = 401, e.Error()
		case errors.Is(e, domain.ErrDenied):
			status, code = 403, "FORBIDDEN"
		case errors.Is(e, domain.ErrNotFound):
			status, code = 404, "NOT_FOUND"
		case errors.Is(e, app.ErrStalePlan):
			status, code = 409, "STALE_PLAN"
		case errors.Is(e, domain.ErrConflict):
			status, code = 409, "OPERATION_CONFLICT"
		case errors.Is(e, domain.ErrPrecondition):
			status, code = 412, "PRECONDITION_FAILED"
		case errors.Is(e, domain.ErrReconciliation):
			status, code = 409, "OPERATION_RECONCILIATION_REQUIRED"
		}
		detail := map[string]any{}
		if invalid != nil {
			detail["field"] = invalid.Field
			detail["reason"] = invalid.Reason
		}
		writeJSON(status, map[string]any{"data": nil, "error": map[string]any{"code": code, "message": code, "retryable": status == 503, "details": detail}, "request_id": requestID})
	}
	token := ""
	if !appauth.IsCockpit(r.Context()) {
		tokens := r.Header.Values("Authorization")
		if len(tokens) != 1 || !strings.HasPrefix(tokens[0], "Bearer ") {
			fail(sec.ErrRequired)
			return
		}
		token = strings.TrimPrefix(tokens[0], "Bearer ")
	}
	// Authentication and owner authority precede control parsing and receipt lookup.
	view, e := h.Core.Read(r.Context(), token)
	if e != nil {
		fail(e)
		return
	}

	if r.URL.Path == "/api/v1/retention/audit" {
		q := r.URL.Query()
		for k, vals := range q {
			if len(vals) != 1 || (k != "cursor" && k != "limit" && k != "category" && k != "job_id") {
				fail(sec.ErrInvalid)
				return
			}
		}
		limit := 0
		if raw := q.Get("limit"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > 256 {
				fail(sec.ErrInvalid)
				return
			}
			limit = n
		}
		if h.Core.RetentionAudit == nil {
			fail(errors.New("retention_unavailable"))
			return
		}
		page, err := h.Core.RetentionAudit(r.Context(), q.Get("category"), q.Get("job_id"), q.Get("cursor"), limit)
		if err != nil {
			fail(err)
			return
		}
		if err := h.Core.Auth.Guard(r.Context(), token, func() error {
			writeJSON(http.StatusOK, map[string]any{"data": page, "request_id": requestID})
			return nil
		}); err != nil {
			fail(err)
		}
		return
	}

	if len(r.URL.Query()) != 0 {
		fail(sec.ErrInvalid)
		return
	}

	if r.URL.Path == "/api/v1/retention/eligibility" {
		if h.Core.RetentionEligibility == nil {
			fail(errors.New("retention_unavailable"))
			return
		}
		report, err := h.Core.RetentionEligibility(r.Context())
		if err != nil {
			fail(err)
			return
		}
		if err := h.Core.Auth.Guard(r.Context(), token, func() error {
			writeJSON(http.StatusOK, map[string]any{"data": report, "request_id": requestID})
			return nil
		}); err != nil {
			fail(err)
		}
		return
	}

	if r.URL.Path == "/api/v1/status" {
		var configured struct {
			Network struct {
				Listener json.RawMessage `json:"listener"`
			} `json:"network"`
		}
		if e = json.Unmarshal(view.Value, &configured); e != nil {
			fail(e)
			return
		}
		health, e := h.Core.Store.Health(r.Context())
		if e != nil {
			fail(e)
			return
		}
		staging, e := h.Core.Staging(r.Context(), token)
		if e != nil {
			fail(e)
			return
		}
		e = h.Core.Auth.Guard(r.Context(), token, func() error {
			// W3b L8: a storage error deriving the source section fails the
			// request instead of reading as never observed.
			source, err := h.Core.SourceSummary(r.Context())
			if err != nil {
				return err
			}
			var backup any = map[string]any{"mode": "manual", "available": false, "reason": "backup_status_unavailable", "last_complete_verified": nil, "last_attempt": nil, "last_trial_restore": map[string]any{"state": "not_run", "completed_at": nil}}
			if h.Core.Backup != nil {
				backup, err = h.Core.Backup(r.Context())
				if err != nil {
					return err
				}
			}
			provider := map[string]any{
				"enabled":              false,
				"available":            false,
				"reason":               "ai_disabled",
				"generation_available": false,
				"question_available":   false,
			}
			if h.Core.AIEnabled {
				if h.Core.ProviderTransportAvailable {
					provider = map[string]any{
						"enabled":              true,
						"transport_available":  true,
						"available":            nil,
						"reason":               "status_not_observed",
						"status_url":           "/api/v1/providers",
						"generation_available": h.Core.GenerationAvailable,
						"question_available":   h.Core.QuestionsAvailable,
					}
				} else {
					provider = map[string]any{
						"enabled":              true,
						"available":            false,
						"reason":               "feature_not_ready",
						"generation_available": false,
						"question_available":   false,
					}
				}
			}
			scheduler, err := h.Core.SchedulerStatus(r.Context())
			if err != nil {
				return err
			}
			var retentionStatus any = map[string]any{"available": false, "reason": "feature_not_ready"}
			if h.Core.RetentionStatus != nil {
				retentionStatus, err = h.Core.RetentionStatus(r.Context())
				if err != nil {
					return err
				}
			}
			cockpit := domain.CockpitStatus{State: "unavailable"}
			if h.Core.Cockpit != nil {
				cockpit = h.Core.Cockpit()
			}
			originLedger := h.Core.InspectOriginLedger(r.Context())
			listenerMap := map[string]any{
				"endpoint":           h.Core.RuntimeEndpoint,
				"ephemeral_override": h.Core.ListenerOverride,
				"configured":         configured.Network.Listener,
				"cockpit":            cockpit,
			}
			if originLedger.Status != "not_configured" {
				listenerMap["origin_ledger"] = originLedger
			}
			if notices, nErr := h.Core.MigrationNotices(r.Context()); nErr == nil && len(notices) > 0 {
				listenerMap["migration_notices"] = notices
			}
			writeJSON(http.StatusOK, map[string]any{"data": map[string]any{"library_id": health.Library.ID, "schema_revision": health.Library.SchemaRevision, "runtime_generation": health.Library.RuntimeGeneration, "storage": map[string]any{"state": "ready", "journal": health.Journal, "foreign_keys": health.ForeignKeys, "staging_bytes": staging.Bytes, "pending_upload_count": staging.PendingUploads, "pending_uploads_url": staging.PendingUploadsURL}, "source": source, "config_revision": view.ConfigRevision, "listener": listenerMap, "provider": provider, "scheduler": scheduler, "backup": backup, "retention": retentionStatus}, "request_id": requestID})
			return nil
		})
		if e != nil {
			fail(e)
		}
		return
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		w.Header().Set("ETag", view.ETag)
		writeJSON(http.StatusOK, map[string]any{"data": view, "request_id": requestID})
		return
	}
	value, e := app.Decode(r.Body, "json")
	if e != nil {
		fail(e)
		return
	}
	body := app.Canonical(value)
	key := ""
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) > 1 || len(keys) == 1 && keys[0] == "" {
		fail(&app.Error{Field: "/Idempotency-Key", Reason: "one non-empty canonical UUID required"})
		return
	}
	if len(keys) == 1 {
		key = keys[0]
	}
	var response domain.Response
	if r.URL.Path == "/api/v1/retention/reconcile-clock" {
		if key == "" {
			fail(retention.ErrIdempotencyRequired)
			return
		}
		for field := range value {
			if field != "expected_config_revision" && field != "confirmed" {
				fail(&app.Error{Field: app.JSONPointer(field), Reason: "unknown field"})
				return
			}
		}
		if rawRev, exists := value["expected_config_revision"]; !exists {
			fail(&app.Error{Field: "/expected_config_revision", Reason: "required field missing"})
			return
		} else if !isStrictPositiveInt(rawRev) {
			fail(&app.Error{Field: "/expected_config_revision", Reason: "positive integer required"})
			return
		}
		if rawConfirmed, exists := value["confirmed"]; !exists {
			fail(&app.Error{Field: "/confirmed", Reason: "required field missing"})
			return
		} else if _, ok := rawConfirmed.(bool); !ok {
			fail(&app.Error{Field: "/confirmed", Reason: "boolean required"})
			return
		}
		var input retention.ReconcileClockRequest
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.UseNumber()
		if e = decoder.Decode(&input); e != nil {
			fail(&app.Error{Field: "", Reason: "invalid reconcile-clock request body"})
			return
		}
		if h.Core.RetentionReconcileClock == nil {
			fail(errors.New("retention_unavailable"))
			return
		}
		response, e = h.Core.RetentionReconcileClock(r.Context(), token, key, input.ExpectedConfigRevision, input.Confirmed)
	} else if r.URL.Path == "/api/v1/configuration/plans" {
		for field := range value {
			if field != "scope" && field != "changes" && field != "expected_config_revision" {
				fail(&app.Error{Field: app.JSONPointer(field), Reason: "unknown field"})
				return
			}
		}
		scope, ok := value["scope"].(map[string]any)
		if !ok {
			fail(&app.Error{Field: "/scope", Reason: "object required"})
			return
		}
		for field := range scope {
			if field != "kind" && field != "project_id" {
				fail(&app.Error{Field: app.JSONPointer("scope", field), Reason: "unknown field"})
				return
			}
		}
		rawKind, exists := scope["kind"]
		if !exists {
			fail(&app.Error{Field: "/scope/kind", Reason: "required field missing"})
			return
		}
		kindStr, ok := rawKind.(string)
		if !ok {
			fail(&app.Error{Field: "/scope/kind", Reason: "string required"})
			return
		}
		if rawProj, exists := scope["project_id"]; exists {
			if kindStr == "library" {
				fail(&app.Error{Field: "/scope/project_id", Reason: "project_id is forbidden for library scope"})
				return
			}
			if _, ok := rawProj.(string); !ok {
				fail(&app.Error{Field: "/scope/project_id", Reason: "string required"})
				return
			}
		}
		if rawChanges, exists := value["changes"]; !exists {
			fail(&app.Error{Field: "/changes", Reason: "required field missing"})
			return
		} else if _, ok := rawChanges.(map[string]any); !ok {
			fail(&app.Error{Field: "/changes", Reason: "object required"})
			return
		}
		if rawRev, exists := value["expected_config_revision"]; !exists {
			fail(&app.Error{Field: "/expected_config_revision", Reason: "required field missing"})
			return
		} else if !isStrictPositiveInt(rawRev) {
			fail(&app.Error{Field: "/expected_config_revision", Reason: "positive integer required"})
			return
		}
		var input app.PlanRequest
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.UseNumber()
		if e = decoder.Decode(&input); e != nil {
			fail(&app.Error{Field: "", Reason: "invalid configuration plan request"})
			return
		}
		response, e = h.Core.Plan(r.Context(), token, key, input)
	} else {
		for field := range value {
			if field != "confirmed" && field != "expected_config_revision" {
				fail(&app.Error{Field: app.JSONPointer(field), Reason: "unknown field"})
				return
			}
		}
		if rawRev, exists := value["expected_config_revision"]; !exists {
			fail(&app.Error{Field: "/expected_config_revision", Reason: "required field missing"})
			return
		} else if !isStrictPositiveInt(rawRev) {
			fail(&app.Error{Field: "/expected_config_revision", Reason: "positive integer required"})
			return
		}
		if rawConfirmed, exists := value["confirmed"]; !exists {
			fail(&app.Error{Field: "/confirmed", Reason: "required field missing"})
			return
		} else if _, ok := rawConfirmed.(bool); !ok {
			fail(&app.Error{Field: "/confirmed", Reason: "boolean required"})
			return
		}
		var input app.CommitRequest
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.UseNumber()
		if e = decoder.Decode(&input); e != nil {
			fail(&app.Error{Field: "", Reason: "invalid configuration commit request"})
			return
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) != 6 {
			fail(domain.ErrNotFound)
			return
		}
		response, e = h.Core.Commit(r.Context(), token, parts[4], key, input)
	}
	if e != nil {
		fail(e)
		return
	}
	for k, v := range response.Headers {
		w.Header().Set(k, v)
	}
	writeJSON(response.Status, map[string]any{"data": json.RawMessage(response.Body), "request_id": requestID})
}

func isStrictPositiveInt(raw any) bool {
	num, ok := raw.(json.Number)
	if !ok {
		return false
	}
	text := num.String()
	if len(text) == 0 || text[0] < '1' || text[0] > '9' {
		return false
	}
	for i := 1; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return false
		}
	}
	v, err := strconv.ParseInt(text, 10, 64)
	return err == nil && v >= 1
}
