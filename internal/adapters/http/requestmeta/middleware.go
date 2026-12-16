package requestmeta

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/service"
	appstorage "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/tests/contracts"
)

// RejectionLog is the strict closed schema for non-sensitive host HTTP
// rejection logs. It never carries tokens, cookies, capability secrets,
// Authorization headers, raw Host values, raw URL paths/queries, or freeform
// strings.
type RejectionLog struct {
	Timestamp         string `json:"timestamp"`
	Status            int    `json:"status"`
	ErrorCode         string `json:"error_code"`
	ReasonCode        string `json:"reason_code"`
	RequestID         string `json:"request_id"`
	ReplayedRequestID string `json:"replayed_request_id,omitempty"`
	Method            string `json:"method"`
	RoutePattern      string `json:"route_pattern"`
	Ingress           string `json:"ingress"`
}

type MiddlewareOptions struct {
	Log     io.Writer
	NewID   func() (string, error)
	Now     func() time.Time
	Ingress func(*http.Request) string
	OnLog   func(RejectionLog)
}

var (
	canonicalUUIDRE    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	canonicalUUID16RE  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{2}$`)
	canonicalHex16RE   = regexp.MustCompile(`^[0-9a-f]{16}$`)
	canonicalReqPrefRE = regexp.MustCompile(`^req-(?:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{8,32})$`)
)

// Closed allowlist of canonical Haeryong HTTP error codes (F8).
var allowedErrorCodes = map[string]bool{
	"AUTH_REQUIRED":                     true,
	"CONFLICT":                          true,
	"CONTENT_INTEGRITY_ERROR":           true,
	"DELIVERY_DENIED":                   true,
	"FEATURE_NOT_READY":                 true,
	"FILE_ACCESS_ERROR":                 true,
	"FORBIDDEN":                         true,
	"HASH_MISMATCH":                     true,
	"HTTP_ERROR":                        true,
	"IMMUTABLE_VERSION_CONFLICT":        true,
	"INPUT_CHANGED":                     true,
	"INVALID_REQUEST":                   true,
	"INVALID_TRANSITION":                true,
	"METHOD_NOT_ALLOWED":                true,
	"NOT_FOUND":                         true,
	"OPERATION_CONFLICT":                true,
	"OPERATION_RECONCILIATION_REQUIRED": true,
	"ORIGIN_REJECTED":                   true,
	"PACKAGE_INVALID":                   true,
	"PRECONDITION_FAILED":               true,
	"PRECONDITION_REQUIRED":             true,
	"RANGE_NOT_SATISFIABLE":             true,
	"RATE_LIMITED":                      true,
	"RESOURCE_EXHAUSTED":                true,
	"SERVICE_RECOVERING":                true,
	"SERVICE_UNAVAILABLE":               true,
	"SESSION_EXPIRED":                   true,
	"SESSION_REVOKED":                   true,
	"SOURCE_UNAVAILABLE":                true,
	"STALE_PLAN":                        true,
	"TARGET_GONE":                       true,
	"TRANSFER_INTERRUPTED":              true,
	"UNCLASSIFIED_ERROR":                true,
	"VERSION_CONFLICT":                  true,
}

// Closed allowlist of canonical non-sensitive reason_code tokens (F8).
var allowedReasonCodes = map[string]bool{
	"auth_required":                     true,
	"authority_recheck_failed":          true,
	"capability_expired":                true,
	"companion_origin_rejected":         true,
	"config_changed":                    true,
	"conflict":                          true,
	"content_integrity_error":           true,
	"cors_header_rejected":              true,
	"cors_method_rejected":              true,
	"deadline_unavailable":              true,
	"delivery_denied":                   true,
	"expectation_read_failed":           true,
	"expected_excerpt_ref_not_utf8":     true,
	"external_cookie_slot_occupied":     true,
	"feature_not_ready":                 true,
	"file_access_error":                 true,
	"forbidden":                         true,
	"handoff_origin_denied":             true,
	"hash_mismatch":                     true,
	"host_rejected":                     true,
	"http_error":                        true,
	"immutable_version_conflict":        true,
	"input_changed":                     true,
	"interrupted_before_commit":         true,
	"invalid_request":                   true,
	"invalid_transition":                true,
	"mapping_ambiguous":                 true,
	"method_not_allowed":                true,
	"missing_origin":                    true,
	"not_found":                         true,
	"null_origin_rejected":              true,
	"operation_conflict":                true,
	"operation_reconciliation_required": true,
	"origin_rejected":                   true,
	"owner_check_retryable":             true,
	"package_invalid":                   true,
	"precondition_failed":               true,
	"precondition_required":             true,
	"range_not_satisfiable":             true,
	"rate_limited":                      true,
	"render_principal_ended":            true,
	"render_session_closed":             true,
	"render_session_not_found":          true,
	"render_session_stale":              true,
	"renderer_bind_conflict":            true,
	"renderer_binding_mismatch":         true,
	"renderer_ledger_closed":            true,
	"renderer_origin_rejected":          true,
	"renderer_pool_exhausted":           true,
	"renderer_remote_ingress":           true,
	"renderer_unavailable_account":      true,
	"resource_exhausted":                true,
	"service_closing":                   true,
	"service_recovering":                true,
	"service_unavailable":               true,
	"session_expired":                   true,
	"session_invalidated_mid_check":     true,
	"session_revoked":                   true,
	"shell_origin_scope_mismatch":       true,
	"shell_origin_unregistered":         true,
	"source_unavailable":                true,
	"stage_failure":                     true,
	"stale_plan":                        true,
	"target_gone":                       true,
	"target_no_longer_visible":          true,
	"transfer_interrupted":              true,
	"unspecified":                       true,
	"validation_failed":                 true,
	"version_conflict":                  true,
}

func isAllowedErrorCode(v string) bool { return allowedErrorCodes[v] }
func isAllowedReasonCode(v string) bool {
	return allowedReasonCodes[v]
}

// isCanonicalServerRequestID matches only server-generated request IDs (canonical
// lowercase UUID, UUID[:16] recovery prefix, 16-char lowercase hex stamp, or
// req- prefixed UUID/hex) and rejects arbitrary alphanumeric strings, numeric
// pairing codes, or degenerate hyphen strings like req---------.
func isCanonicalServerRequestID(v string) bool {
	return canonicalUUIDRE.MatchString(v) || canonicalUUID16RE.MatchString(v) || canonicalHex16RE.MatchString(v) || canonicalReqPrefRE.MatchString(v)
}

var apiRoutePatterns = func() [][]string {
	var manifest struct {
		Operations []struct {
			Path string `json:"path"`
		} `json:"operations"`
	}
	seen := map[string]bool{}
	var out [][]string
	if err := json.Unmarshal([]byte(contracts.OperationManifest), &manifest); err == nil {
		for _, op := range manifest.Operations {
			p := strings.TrimSpace(op.Path)
			if p == "" || seen[p] {
				continue
			}
			seen[p] = true
			out = append(out, strings.Split(strings.Trim(p, "/"), "/"))
		}
	}
	return out
}()

type routeEntry struct {
	segments []string
	pattern  string
}

var compiledAPIRoutes = func() []routeEntry {
	entries := make([]routeEntry, 0, len(apiRoutePatterns))
	for _, segs := range apiRoutePatterns {
		entries = append(entries, routeEntry{
			segments: segs,
			pattern:  "/" + strings.Join(segs, "/"),
		})
	}
	return entries
}()

// RoutePattern maps an HTTP request path to a non-sensitive parameterized
// route template. Raw paths, query strings, document/version/session IDs, and
// /r/<token> or /rd/<token> capability secrets never appear in the result.
func RoutePattern(rawPath string) string {
	switch {
	case rawPath == "" || rawPath == "/":
		return "/"
	case rawPath == "/__haeryong/loader.js":
		return "/__haeryong/loader.js"
	case strings.HasPrefix(rawPath, "/r/"):
		return "/r/{session_token}/{path}"
	case strings.HasPrefix(rawPath, "/rd/"):
		return "/rd/{session_token}/{path}"
	case rawPath == "/health/live",
		rawPath == "/local/v1/identity",
		rawPath == "/local/v1/stop",
		rawPath == "/local/v1/bootstrap/pairings",
		rawPath == "/local/v1/authoring",
		rawPath == "/local/v1/copies",
		rawPath == "/cockpit/v1/describe",
		rawPath == "/cockpit/v1/manifest":
		return rawPath
	case strings.HasPrefix(rawPath, "/local/v1/bootstrap/pairings/"):
		return "/local/v1/bootstrap/pairings/{pairing_id}/{action}"
	case strings.HasPrefix(rawPath, "/local/v1/workflow-grants"):
		return "/local/v1/workflow-grants/{id}"
	case strings.HasPrefix(rawPath, "/assets/"):
		return "/assets/{asset}"
	case strings.HasPrefix(rawPath, "/versions/"):
		return "/versions/{version_id}/{path}"
	case strings.HasPrefix(rawPath, "/drafts/"):
		return "/drafts/{draft_id}/{path}"
	case strings.HasPrefix(rawPath, "/api/v1/"):
		trimmed := strings.Trim(rawPath, "/")
		parts := strings.Split(trimmed, "/")
		// Exact literal match pass first so static segments beat parameter templates.
		for _, entry := range compiledAPIRoutes {
			if len(entry.segments) != len(parts) {
				continue
			}
			exact := true
			for i, seg := range entry.segments {
				if seg != parts[i] {
					exact = false
					break
				}
			}
			if exact {
				return entry.pattern
			}
		}
		for _, entry := range compiledAPIRoutes {
			if len(entry.segments) != len(parts) {
				continue
			}
			matched := true
			for i, seg := range entry.segments {
				if seg != parts[i] && !(strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") && parts[i] != "") {
					matched = false
					break
				}
			}
			if matched {
				return entry.pattern
			}
		}
	}
	return "/{unknown}"
}

func safeMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return method
	default:
		return "OTHER"
	}
}

func defaultIngress(r *http.Request) string {
	if appauth.IsCockpit(r.Context()) {
		return "cockpit"
	}
	host := r.Host
	if host == "" {
		return "local"
	}
	h := host
	if split, _, err := net.SplitHostPort(host); err == nil {
		h = split
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		h = host[1 : len(host)-1]
	}
	if strings.EqualFold(h, "localhost") {
		return "local"
	}
	if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
		return "local"
	}
	return "remote"
}

func defaultErrorCodeForStatus(status int, route string) string {
	if strings.HasPrefix(route, "/r/") || strings.HasPrefix(route, "/rd/") {
		switch status {
		case http.StatusForbidden:
			return "DELIVERY_DENIED"
		case http.StatusNotFound:
			return "NOT_FOUND"
		case http.StatusMethodNotAllowed:
			return "METHOD_NOT_ALLOWED"
		case http.StatusServiceUnavailable:
			return "SERVICE_RECOVERING"
		}
	}
	switch status {
	case http.StatusBadRequest:
		return "INVALID_REQUEST"
	case http.StatusUnauthorized:
		return "AUTH_REQUIRED"
	case http.StatusForbidden:
		return "FORBIDDEN"
	case http.StatusNotFound:
		return "NOT_FOUND"
	case http.StatusConflict:
		return "CONFLICT"
	case http.StatusGone:
		return "TARGET_GONE"
	case http.StatusPreconditionFailed:
		return "PRECONDITION_FAILED"
	case http.StatusPreconditionRequired:
		return "PRECONDITION_REQUIRED"
	case http.StatusUnprocessableEntity:
		return "INVALID_REQUEST"
	case http.StatusTooManyRequests:
		return "RATE_LIMITED"
	case http.StatusServiceUnavailable:
		return "SERVICE_RECOVERING"
	default:
		return "HTTP_ERROR"
	}
}

const maxCaptureBytes = 4096

type captureWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	buf         bytes.Buffer
}

func (w *captureWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *captureWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *captureWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hj, ok := w.ResponseWriter.(http.Hijacker); ok {
		return hj.Hijack()
	}
	return nil, nil, errors.New("hijack not supported")
}

func (w *captureWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.status = code
		w.wroteHeader = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *captureWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.status = http.StatusOK
		w.wroteHeader = true
	}
	if w.status >= 400 && w.buf.Len() < maxCaptureBytes {
		rem := maxCaptureBytes - w.buf.Len()
		if len(p) < rem {
			rem = len(p)
		}
		_, _ = w.buf.Write(p[:rem])
	}
	return w.ResponseWriter.Write(p)
}

// Middleware allocates one server-generated request_id at the outermost HTTP
// edge (reusing any pre-allocated cockpit audit ID), sets Haeryong-Request-Id
// on every response, and emits exactly ONE scrubbed structured JSON rejection
// log entry per HTTP 4xx/5xx rejection even when middlewares are nested.
func Middleware(opts MiddlewareOptions, next http.Handler) http.Handler {
	newID := opts.NewID
	if newID == nil {
		newID = service.NewID
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	logWriter := NewSyncLogWriter(opts.Log)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := ExistingID(r)
		if !ok {
			generated, err := newID()
			if err != nil || generated == "" {
				generated = "unavailable"
			}
			id = generated
			r = WithID(r, id)
		}
		r, diag, owned := withDiag(r)
		if opts.Ingress != nil {
			if ing := opts.Ingress(r); ing == "local" || ing == "remote" || ing == "cockpit" {
				diag.mu.Lock()
				if diag.ingress == "" {
					diag.ingress = ing
				}
				diag.mu.Unlock()
			}
		}
		if !owned {
			// An outer requestmeta.Middleware already owns Haeryong-Request-Id,
			// replay observation, and single-line RejectionLog emission.
			next.ServeHTTP(w, r)
			return
		}

		ctx := appstorage.WithRequestID(r.Context(), id)
		ctx = appstorage.WithReplayObserver(ctx, func(storedBody []byte) {
			var env struct {
				RequestID string `json:"request_id"`
			}
			if json.Unmarshal(storedBody, &env) == nil && isCanonicalServerRequestID(env.RequestID) {
				diag.mu.Lock()
				diag.replayedID = env.RequestID
				diag.mu.Unlock()
			}
		})
		r = r.WithContext(ctx)
		w.Header().Set(RequestIDHeader, id)

		rec := &captureWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		if rec.status < 400 || (logWriter == nil && opts.OnLog == nil) {
			return
		}
		route := RoutePattern(r.URL.Path)
		errCode := ""
		reasonCode := ""

		ct := rec.Header().Get("Content-Type")
		if strings.Contains(strings.ToLower(ct), "application/json") && rec.buf.Len() > 0 {
			var env struct {
				Error struct {
					Code    string         `json:"code"`
					Details map[string]any `json:"details"`
				} `json:"error"`
			}
			if json.Unmarshal(rec.buf.Bytes(), &env) == nil {
				if env.Error.Code != "" {
					if isAllowedErrorCode(env.Error.Code) {
						errCode = env.Error.Code
					} else {
						errCode = "UNCLASSIFIED_ERROR"
					}
				}
				if rawReason, ok := env.Error.Details["reason"].(string); ok && isAllowedReasonCode(rawReason) {
					reasonCode = rawReason
				} else if env.Error.Code == "INVALID_REQUEST" && len(env.Error.Details) > 0 {
					reasonCode = "validation_failed"
				}
			}
		}

		diag.mu.Lock()
		diagReason := diag.reason
		diagIngress := diag.ingress
		diagReplayedID := diag.replayedID
		diag.mu.Unlock()

		if reasonCode == "" && isAllowedReasonCode(diagReason) {
			reasonCode = diagReason
		}
		if errCode == "" {
			errCode = defaultErrorCodeForStatus(rec.status, route)
		}
		if reasonCode == "" {
			lower := strings.ToLower(errCode)
			if isAllowedReasonCode(lower) {
				reasonCode = lower
			} else {
				reasonCode = "unspecified"
			}
		}
		replayedID := ""
		if diagReplayedID != "" && diagReplayedID != id && isCanonicalServerRequestID(diagReplayedID) {
			replayedID = diagReplayedID
		}

		ingress := diagIngress
		if ingress != "local" && ingress != "remote" && ingress != "cockpit" {
			ingress = defaultIngress(r)
		}

		entry := RejectionLog{
			Timestamp:         nowFn().UTC().Format(time.RFC3339),
			Status:            rec.status,
			ErrorCode:         errCode,
			ReasonCode:        reasonCode,
			RequestID:         id,
			ReplayedRequestID: replayedID,
			Method:            safeMethod(r.Method),
			RoutePattern:      route,
			Ingress:           ingress,
		}
		if opts.OnLog != nil {
			opts.OnLog(entry)
		}
		if logWriter != nil {
			if encoded, err := json.Marshal(entry); err == nil {
				encoded = append(encoded, '\n')
				_, _ = logWriter.Write(encoded)
			}
		}
	})
}
