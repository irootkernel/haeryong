// Package auth adapts current owner-session authority to the application HTTP
// listener. Protected local-control HMAC routing remains a separate boundary.
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"haeryong.local/haeryong/internal/adapters/http/requestmeta"
	appauth "haeryong.local/haeryong/internal/application/auth"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/render"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/security/session"
	"haeryong.local/haeryong/internal/webassets"
)

type Policy struct{ Hosts, Origins, RendererOrigins []string }
type identityKey struct{}

func SessionFromContext(ctx context.Context) (domain.Session, bool) {
	value, ok := ctx.Value(identityKey{}).(domain.Session)
	return value, ok
}

type handler struct {
	core           *appauth.Service
	hosts, origins map[string]bool
	hostOrigins    map[string]map[string]bool
	csp            string
	protected      http.Handler
}

func New(core *appauth.Service, policy Policy, protected http.Handler) (http.Handler, error) {
	if core == nil || len(policy.Hosts) == 0 || len(policy.Origins) == 0 {
		return nil, errors.New("auth core and exact hosts/origins required")
	}
	h := &handler{
		core:        core,
		hosts:       map[string]bool{},
		origins:     map[string]bool{},
		hostOrigins: map[string]map[string]bool{},
		protected:   protected,
	}
	httpsHosts := map[string]bool{}
	for _, origin := range policy.Origins {
		if u, err := url.Parse(origin); err == nil && u.Scheme == "https" && u.Host != "" {
			httpsHosts[u.Host] = true
		}
	}
	for _, host := range policy.Hosts {
		u, err := url.Parse("http://" + host)
		if err != nil || u.Host != host || u.User != nil || u.Hostname() == "" || u.Path != "" || strings.ContainsAny(host, "*\\\r\n\t /?#") {
			return nil, errors.New("invalid expected Host")
		}
		if port := u.Port(); port != "" {
			number, err := strconv.Atoi(port)
			if err != nil || number < 1 || number > 65535 || (!httpsHosts[host] && (u.Hostname() == "127.0.0.1" || strings.EqualFold(u.Hostname(), "localhost")) && number < 1024) {
				return nil, errors.New("invalid expected Host port")
			}
		} else if !httpsHosts[host] && (u.Hostname() == "127.0.0.1" || strings.EqualFold(u.Hostname(), "localhost")) {
			return nil, errors.New("invalid expected Host port")
		}
		h.hosts[host] = true
	}
	managementAuth := map[string]bool{}
	managementScheme := map[string]string{}
	for _, origin := range policy.Origins {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.String() != origin || !h.hosts[u.Host] {
			return nil, errors.New("invalid exact browser Origin")
		}
		if u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || strings.EqualFold(u.Hostname(), "localhost")) {
			number, err := strconv.Atoi(u.Port())
			if err != nil || number < 1024 || number > 65535 {
				return nil, errors.New("invalid expected Host port")
			}
		}
		canonicalOrigin, canonicalHost, authKey, ok := appconfig.CanonicalOrigin(origin)
		if !ok {
			return nil, errors.New("invalid exact browser Origin")
		}
		if prev, exists := managementScheme[authKey]; exists && prev != u.Scheme {
			return nil, errors.New("ambiguous management Host across schemes")
		}
		managementScheme[authKey] = u.Scheme
		h.origins[origin] = true
		h.origins[canonicalOrigin] = true
		h.hosts[canonicalHost] = true
		managementAuth[authKey] = true
		for _, hostKey := range []string{u.Host, canonicalHost} {
			if h.hostOrigins[hostKey] == nil {
				h.hostOrigins[hostKey] = map[string]bool{}
			}
			h.hostOrigins[hostKey][origin] = true
			h.hostOrigins[hostKey][canonicalOrigin] = true
		}
	}
	formAction := "form-action 'self' http://127.0.0.1:* https://127.0.0.1:*"
	frameSrc := "frame-src 'self' http://127.0.0.1:* https://127.0.0.1:*"
	seenRenderer := map[string]bool{}
	for _, origin := range policy.RendererOrigins {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.String() != origin || strings.ContainsAny(origin, "*\\\r\n\t ;'") {
			return nil, errors.New("invalid exact renderer Origin")
		}
		if port := u.Port(); port != "" {
			number, err := strconv.Atoi(port)
			if err != nil || number < 1 || number > 65535 {
				return nil, errors.New("invalid exact renderer Origin port")
			}
		}
		canonicalOrigin, canonicalHost, authKey, ok := appconfig.CanonicalOrigin(origin)
		if !ok || !strings.HasPrefix(canonicalOrigin, "https://") {
			return nil, errors.New("invalid exact renderer Origin")
		}
		if managementAuth[authKey] || h.hosts[u.Host] || h.hosts[canonicalHost] || h.origins[origin] || h.origins[canonicalOrigin] || seenRenderer[origin] || seenRenderer[canonicalOrigin] || seenRenderer[authKey] {
			return nil, errors.New("renderer Origin conflicts with management endpoint")
		}
		seenRenderer[origin] = true
		seenRenderer[canonicalOrigin] = true
		seenRenderer[authKey] = true
		formAction += " " + canonicalOrigin
		frameSrc += " " + canonicalOrigin
	}
	h.csp = "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src data:; base-uri 'none'; object-src 'none'; frame-ancestors 'none'; " + formAction + "; " + frameSrc
	return h, nil
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// This precedes the outer Guard, hence the first authentication/lock wait.
	if isReferenceRead(r) {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		r = r.WithContext(ctx)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", h.csp)
	rawOrigins := r.Header.Values("Origin")
	for _, rawOrigin := range rawOrigins {
		if strings.EqualFold(strings.TrimSpace(rawOrigin), "null") {
			requestmeta.SetReason(r, "null_origin_rejected")
			fail(w, r, session.ErrOrigin)
			return
		}
	}
	if appauth.IsCockpit(r.Context()) {
		requestmeta.SetIngress(r, "cockpit")
		h.serveAPI(w, r, "")
		return
	}
	if !h.hosts[r.Host] {
		requestmeta.SetReason(r, "host_rejected")
		fail(w, r, session.ErrOrigin)
		return
	}
	for origin := range h.hostOrigins[r.Host] {
		if strings.HasPrefix(origin, "https://") {
			r = r.WithContext(appauth.WithRemoteManagement(r.Context()))
			requestmeta.SetIngress(r, "remote")
			break
		}
	}
	if len(rawOrigins) > 1 || (len(rawOrigins) == 1 && strings.TrimSpace(rawOrigins[0]) == "") {
		requestmeta.SetReason(r, "origin_rejected")
		fail(w, r, session.ErrOrigin)
		return
	}
	origin := ""
	if len(rawOrigins) == 1 {
		origin = rawOrigins[0]
	}
	if origin != "" && (!h.origins[origin] || !h.hostOrigins[r.Host][origin]) {
		requestmeta.SetReason(r, "origin_rejected")
		fail(w, r, session.ErrOrigin)
		return
	}
	if origin != "" {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Expose-Headers", "ETag, Retry-After, Repr-Digest, Content-Digest, Content-Range, Accept-Ranges, Haeryong-Request-Id, Haeryong-Requested-Path, Haeryong-Resolved-Path, Haeryong-Context-Verified")
	}
	if r.Method == http.MethodOptions && strings.HasPrefix(r.URL.Path, "/api/v1/") {
		if origin == "" {
			requestmeta.SetReason(r, "missing_origin")
			fail(w, r, session.ErrOrigin)
			return
		}
		for _, header := range strings.Split(r.Header.Get("Access-Control-Request-Headers"), ",") {
			switch strings.ToLower(strings.TrimSpace(header)) {
			case "", "authorization", "content-type", "if-match", "idempotency-key", "last-event-id", "range", "if-range", "if-none-match", "haeryong-upload-offset", "haeryong-upload-chunk-sha256", "haeryong-upload-length", "haeryong-upload-final", "haeryong-context-binding", "haeryong-passive-read":
			default:
				requestmeta.SetReason(r, "cors_header_rejected")
				fail(w, r, session.ErrOrigin)
				return
			}
		}
		switch r.Header.Get("Access-Control-Request-Method") {
		case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE":
		default:
			requestmeta.SetReason(r, "cors_method_rejected")
			fail(w, r, session.ErrOrigin)
			return
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PUT, PATCH, DELETE")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, If-Match, Idempotency-Key, Last-Event-ID, Range, If-Range, If-None-Match, Haeryong-Upload-Offset, Haeryong-Upload-Chunk-SHA256, Haeryong-Upload-Length, Haeryong-Upload-Final, Haeryong-Context-Binding, Haeryong-Passive-Read")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method == http.MethodGet && (shellPath(r.URL.Path) || strings.HasPrefix(r.URL.Path, "/assets/")) {
		// The committed compiled shell is served by this Go binary; there is no
		// development server and no private caching layer.
		dist := webassets.Dist()
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			// Clean rejects traversal before any embedded read.
			name := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/assets/"))
			if name == "/" || strings.Contains(name, "..") {
				fail(w, r, domain.ErrNotFound)
				return
			}
			body, err := fs.ReadFile(dist, "assets"+name)
			if err != nil {
				fail(w, r, domain.ErrNotFound)
				return
			}
			media := mime.TypeByExtension(path.Ext(name))
			if media == "" {
				media = "application/octet-stream"
			}
			w.Header().Set("Content-Type", media)
			w.Write(body)
			return
		}
		body, err := webassets.Index()
		if err != nil {
			fail(w, r, err)
			return
		}
		settings, err := h.core.Settings(r.Context())
		if err != nil {
			fail(w, r, err)
			return
		}
		defaults := "remember-device=true"
		if !settings.RememberDeviceDefault {
			defaults = "remember-device=false"
		}
		body = []byte(strings.Replace(string(body), `content="remember-device"`, `content="`+defaults+`"`, 1))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(body)
		return
	}
	h.serveAPI(w, r, origin)
}

func (h *handler) serveAPI(w http.ResponseWriter, r *http.Request, origin string) {
	if !strings.HasPrefix(r.URL.Path, "/api/v1/") {
		fail(w, r, domain.ErrNotFound)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
	parts := strings.Split(path, "/")
	public := r.Method == http.MethodPost && (path == "auth/pairings" || (len(parts) == 4 && parts[0] == "auth" && parts[1] == "pairings" && parts[3] == "poll"))
	if ctx, err := appauth.ValidatePassiveRead(r.Context(), r.Method, r.Header.Values("Haeryong-Passive-Read")); err != nil {
		fail(w, r, err)
		return
	} else {
		r = r.WithContext(ctx)
	}
	token := bearer(r)
	if public {
		if origin == "" {
			fail(w, r, session.ErrOrigin)
			return
		}
	} else {
		authenticate := h.core.Authenticate
		if passiveAuthRoute(r.Method, path) || appauth.IsPassiveRead(r.Context()) {
			authenticate = h.core.AuthenticatePassive
		}
		identity, err := authenticate(r.Context(), token)
		if err != nil {
			fail(w, r, err)
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), identityKey{}, identity))
	}
	if !appauth.IsCockpit(r.Context()) && r.Method != http.MethodGet && r.Method != http.MethodHead && origin == "" && r.Header.Get("Sec-Fetch-Site") != "" {
		fail(w, r, session.ErrOrigin)
		return
	}
	switch {
	case path == "auth/pairings" && r.Method == http.MethodPost:
		var input struct {
			Label string `json:"device_label"`
		}
		if err := decode(w, r, &input); err != nil {
			fail(w, r, err)
			return
		}
		client, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			client = "unattributed"
		}
		value, err := h.core.CreatePairing(r.Context(), origin, input.Label, client)
		respond(w, r, 201, value, err)
	case path == "auth/pairings" && r.Method == http.MethodGet:
		value, err := h.core.Pairings(r.Context(), token)
		h.private(w, r, token, func() { respond(w, r, 200, commonList(value), err) })
	case len(parts) == 4 && parts[0] == "auth" && parts[1] == "pairings" && parts[3] == "poll" && r.Method == http.MethodPost:
		var input struct {
			Secret string `json:"polling_secret"`
		}
		if err := decode(w, r, &input); err != nil {
			fail(w, r, err)
			return
		}
		value, err := h.core.Poll(r.Context(), parts[2], input.Secret, origin)
		respond(w, r, 200, value, err)
	case len(parts) == 4 && parts[0] == "auth" && parts[1] == "pairings" && (parts[3] == "approve" || parts[3] == "reject") && r.Method == http.MethodPost:
		if err := mutationHeaders(r, true); err != nil {
			fail(w, r, err)
			return
		}
		var input struct {
			Code   string `json:"code"`
			Origin string `json:"origin"`
		}
		if err := decode(w, r, &input); err != nil {
			fail(w, r, err)
			return
		}
		value, err := h.core.Decide(r.Context(), token, domain.PairingDecision{ID: parts[2], Code: input.Code, Origin: input.Origin, ETag: r.Header.Get("If-Match"), OperationID: r.Header.Get("Idempotency-Key"), Action: parts[3]})
		durable(w, r, value, err)
	case path == "session" && r.Method == http.MethodGet:
		value, err := h.core.AuthenticatePassive(r.Context(), token)
		h.private(w, r, token, func() {
			if err == nil {
				w.Header().Set("ETag", value.ETag)
			}
			respond(w, r, 200, value, err)
		})
	case path == "session" && r.Method == http.MethodDelete:
		identity, _ := SessionFromContext(r.Context())
		_, err := h.core.Revoke(r.Context(), token, identity.ID)
		respond(w, r, 204, nil, err)
	case path == "sessions" && r.Method == http.MethodGet:
		value, err := h.core.Sessions(r.Context(), token)
		h.private(w, r, token, func() { respond(w, r, 200, commonList(value), err) })
	case len(parts) == 2 && parts[0] == "sessions" && r.Method == http.MethodDelete:
		_, err := h.core.Revoke(r.Context(), token, parts[1])
		respond(w, r, 204, nil, err)
	case len(parts) == 2 && parts[0] == "operations" && r.Method == http.MethodGet:
		value, err := h.core.Operation(r.Context(), token, parts[1])
		if err != nil {
			fail(w, r, err)
			return
		}
		data := map[string]any{"operation_id": value.Key.OperationID, "state": value.State, "original_status": nil, "result_ref": nil, "job_id": nil, "result_metadata": nil}
		if value.Response != nil {
			data["original_status"] = value.Response.Status
			data["result_metadata"] = json.RawMessage(value.Response.Body)
		}
		h.private(w, r, token, func() { respond(w, r, 200, data, nil) })
	case path == "jobs" && r.Method == http.MethodGet:
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(q["context_ref"]) > 1 || q.Has("context_ref") && q.Get("context_ref") == "" {
			fail(w, r, session.ErrInvalid)
			return
		}
		value, err := h.core.Jobs(r.Context(), token, q["context_ref"]...)
		items := make([]map[string]any, 0, len(value))
		for _, job := range value {
			items = append(items, jobWire(job))
		}
		h.private(w, r, token, func() { respond(w, r, 200, commonList(items), err) })
	case len(parts) == 2 && parts[0] == "jobs" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		value, err := h.core.Job(r.Context(), token, parts[1])
		data := jobWire(value)
		h.private(w, r, token, func() {
			if err != nil {
				fail(w, r, err)
				return
			}
			w.Header().Set("ETag", data["etag"].(string))
			if r.Method == http.MethodHead {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(200)
				return
			}
			respond(w, r, 200, data, nil)
		})
	case len(parts) == 3 && parts[0] == "jobs" && parts[2] == "resume" && r.Method == http.MethodPost:
		if err := mutationHeaders(r, false); err != nil {
			fail(w, r, err)
			return
		}
		matches := r.Header.Values("If-Match")
		if len(matches) == 0 {
			fail(w, r, missingHeader("If-Match"))
			return
		}
		if len(matches) != 1 || !strings.HasPrefix(matches[0], `"`) || !strings.HasSuffix(matches[0], `"`) || strings.Count(matches[0], `"`) != 2 {
			fail(w, r, session.ErrInvalid)
			return
		}
		var input appauth.ResumeJobRequest
		if err := decode(w, r, &input); err != nil {
			fail(w, r, err)
			return
		}
		value, err := h.core.ResumeJob(r.Context(), token, parts[1], r.Header.Get("Idempotency-Key"), r.Header.Get("If-Match"), input)
		h.durable(w, r, value, err)
	case len(parts) == 3 && parts[0] == "jobs" && parts[2] == "cancel" && r.Method == http.MethodPost:
		if err := mutationHeaders(r, false); err != nil {
			fail(w, r, err)
			return
		}
		var input struct{}
		if err := decode(w, r, &input); err != nil {
			fail(w, r, err)
			return
		}
		value, err := h.core.CancelJob(r.Context(), token, parts[1], r.Header.Get("Idempotency-Key"))
		durable(w, r, value, err)
	case path == "status" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		if route, ok := h.protected.(interface{ Handles(*http.Request) bool }); ok && route.Handles(r) {
			h.private(w, r, token, func() { h.protected.ServeHTTP(w, r) })
			return
		}
		value, err := h.core.Health(r.Context(), token)
		h.private(w, r, token, func() { respond(w, r, 200, value, err) })
	case path == "events" && r.Method == http.MethodGet:
		if r.URL.Query().Get("transport") == "poll" {
			h.pollEvents(w, r, token)
		} else {
			h.events(w, r, token)
		}
	default:
		if h.protected != nil {
			router, scoped := h.protected.(interface{ Handles(*http.Request) bool })
			if !scoped || router.Handles(r) {
				h.private(w, r, token, func() { h.protected.ServeHTTP(w, r) })
				return
			}
		}
		if futureCapability(r.Method, path) {
			h.fail(w, r, errFeatureNotReady)
		} else {
			fail(w, r, domain.ErrNotFound)
		}
	}
}

func commonList(items any) map[string]any { return map[string]any{"items": items, "next_cursor": nil} }

var errFeatureNotReady = errors.New("FEATURE_NOT_READY")

// This is the frozen HTTP catalog's unimplemented capability boundary, not a
// dispatcher. Implemented routes above take precedence; unmatched methods and
// paths stay unknown instead of pretending that an outage or feature exists.
var futureRoutes = func() [][]string {
	const catalog = `GET capabilities
GET providers
GET projects
POST projects
GET projects/{id}/sources
GET documents
GET documents/{id}
GET documents/{id}/versions
GET versions/{id}
POST uploads
GET uploads
GET uploads/{id}
GET uploads/{id}/pins
GET uploads/{id}/entries
GET uploads/{id}/ranges
PUT uploads/{id}/entries
POST uploads/{id}/complete
POST uploads/{id}/abandon
POST imports
POST packages/validate
GET versions/{id}/render-bootstrap
GET versions/{id}/files
GET versions/{id}/file
GET versions/{id}/metadata
GET versions/{id}/package
GET versions/{id}/source-evidence/{evidence_id}
POST versions/{id}/source-evidence/{evidence_id}/verifications
GET versions/{id}/source-evidence/{evidence_id}/verifications
GET versions/{id}/source-evidence-verifications
GET versions/{id}/assessments
GET versions/{id}/assessments/coverage
GET search
GET versions/{id}/references
GET versions/{id}/backlinks
GET versions/{id}/related
GET topic-assignments
PUT topic-assignments/{id}
GET versions/{id}/review
PUT versions/{id}/review
GET documents/{id}/revisit
PUT documents/{id}/revisit
GET versions/{id}/annotations
GET annotations/{id}
POST versions/{id}/annotations
PATCH annotations/{id}
DELETE annotations/{id}
POST documents/{id}/lifecycle-plans
POST lifecycle-plans/{id}/commit
POST versions/{id}/questions
GET versions/{id}/questions
GET questions/{id}
GET questions/{id}/answers
GET questions/{id}/text
GET questions/{id}/context
GET answers/{id}
GET answers/{id}/body
GET answers/{id}/citations/{index}/source
POST generations
GET drafts
GET drafts/{id}
PATCH drafts/{id}
POST drafts/{id}/publish
POST drafts/{id}/reject
POST drafts/{id}/retry
GET drafts/{id}/history
GET drafts/{id}/files
GET drafts/{id}/file
POST drafts/{id}/render-sessions
POST drafts/{id}/render-sessions/{session}/renew
DELETE drafts/{id}/render-sessions/{session}
POST scans
POST jobs/{id}/resume
GET jobs/{id}/findings
GET jobs/{id}/maintenance-report
GET jobs/{id}/members
GET jobs/{id}/items
POST findings/{id}/decisions
POST overlays/{id}/undo
GET configuration
POST configuration/plans
POST configuration/plans/{id}/commit`
	var routes [][]string
	for _, line := range strings.Split(catalog, "\n") {
		method, path, _ := strings.Cut(line, " ")
		routes = append(routes, append([]string{method}, strings.Split(path, "/")...))
	}
	return routes
}()

func getOnlyFutureRoute(parts []string) bool {
	return len(parts) == 3 && parts[0] == "versions" && parts[1] != "" && parts[2] == "source-evidence-verifications" ||
		len(parts) == 5 && parts[0] == "versions" && parts[1] != "" && parts[2] == "source-evidence" && parts[3] != "" && parts[4] == "verifications"
}

func futureCapability(method, path string) bool {
	pathParts := strings.Split(path, "/")
	if method == http.MethodHead && getOnlyFutureRoute(pathParts) {
		return false
	}
	matchMethod := method
	if matchMethod == http.MethodHead {
		matchMethod = http.MethodGet
	}
	actual := append([]string{matchMethod}, pathParts...)
	for _, route := range futureRoutes {
		if len(route) != len(actual) {
			continue
		}
		matched := true
		for i, part := range route {
			if (strings.HasPrefix(part, "{") && actual[i] != "") || part == actual[i] {
				continue
			}
			matched = false
			break
		}
		if matched {
			return true
		}
	}
	return false
}

func passiveAuthRoute(method, path string) bool {
	trimmed := strings.TrimSuffix(path, "/")
	switch {
	case (trimmed == "session" || trimmed == "events") && method == http.MethodGet:
		return true
	case trimmed == "capabilities" && (method == http.MethodGet || method == http.MethodHead):
		return true
	case method == http.MethodPost:
		parts := strings.Split(trimmed, "/")
		return len(parts) == 5 && parts[0] == "versions" && parts[1] != "" && parts[2] == "render-sessions" && parts[3] != "" && parts[4] == "renew"
	default:
		return false
	}
}

func (h *handler) private(w http.ResponseWriter, r *http.Request, token string, deliver func()) {
	delivered := false
	err := h.core.Guard(r.Context(), token, func() error { delivered = true; deliver(); return nil })
	if err != nil && !delivered {
		fail(w, r, err)
	}
}

func bearer(r *http.Request) string {
	if appauth.IsCockpit(r.Context()) {
		return ""
	}
	values := r.Header.Values("Authorization")
	if len(values) != 1 || !strings.HasPrefix(values[0], "Bearer ") {
		return ""
	}
	token := strings.TrimPrefix(values[0], "Bearer ")
	if !session.ValidSecret(token) {
		return ""
	}
	return token
}

func decode(w http.ResponseWriter, r *http.Request, value any) error {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return session.ErrInvalid
	}
	// Only small authentication control envelopes use this bound, never content.
	r.Body = http.MaxBytesReader(w, r.Body, 16384)
	decoder := json.NewDecoder(r.Body)
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return session.ErrInvalid
	}
	fields := map[string]reflect.Value{}
	target := reflect.ValueOf(value).Elem()
	for i := 0; i < target.NumField(); i++ {
		fields[target.Type().Field(i).Tag.Get("json")] = target.Field(i)
	}
	seen := map[string]bool{}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return session.ErrInvalid
		}
		name, ok := key.(string)
		field, allowed := fields[name]
		if !ok || !allowed || seen[name] {
			return session.ErrInvalid
		}
		seen[name] = true
		var raw json.RawMessage
		if decoder.Decode(&raw) != nil || string(raw) == "null" {
			return session.ErrInvalid
		}
		if err := json.Unmarshal(raw, field.Addr().Interface()); err != nil {
			return session.ErrInvalid
		}
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') || len(seen) != len(fields) {
		return session.ErrInvalid
	}
	var extra any
	if !errors.Is(decoder.Decode(&extra), io.EOF) {
		return session.ErrInvalid
	}
	return nil
}

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

var logicalShell = regexp.MustCompile(`^/(?:projects/[0-9a-f-]{36}(?:/sources)?|documents/[0-9a-f-]{36}/versions(?:/[0-9a-f-]{36})?|maintenance/jobs/[0-9a-f-]{36}|settings/(?:general|connection|sessions|projects|ai|maintenance|storage|retention|backup|about))$`)

func shellPath(path string) bool {
	switch path {
	case "/", "/connect", "/reader", "/library", "/projects", "/maintenance", "/trash", "/settings":
		return true
	}
	if !logicalShell.MatchString(path) {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if len(part) == 36 && !uuidPattern.MatchString(part) {
			return false
		}
	}
	return true
}

var pairingValidator = regexp.MustCompile(`^"pairing-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}-r[1-9][0-9]*"$`)

type missingHeader string

func (e missingHeader) Error() string        { return "missing precondition" }
func (e missingHeader) Is(target error) bool { return target == session.ErrMissing }
func mutationHeaders(r *http.Request, validator bool) error {
	for _, name := range []string{"Idempotency-Key", "If-Match"} {
		if name == "If-Match" && !validator {
			continue
		}
		values := r.Header.Values(name)
		if len(values) == 0 {
			return missingHeader(name)
		}
		if len(values) != 1 {
			return session.ErrInvalid
		}
		if (name == "Idempotency-Key" && !uuidPattern.MatchString(values[0])) || (name == "If-Match" && !pairingValidator.MatchString(values[0])) {
			return session.ErrInvalid
		}
	}
	return nil
}

func requestID() string {
	id, err := session.Secret()
	if err != nil {
		return "unavailable"
	}
	return id[:16]
}
func respond(w http.ResponseWriter, r *http.Request, status int, value any, err error) {
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if status != 204 {
		json.NewEncoder(w).Encode(map[string]any{"data": value, "request_id": requestmeta.ID(r, requestID)})
	}
}
func durable(w http.ResponseWriter, r *http.Request, response domain.Response, err error) {
	if err != nil {
		fail(w, r, err)
		return
	}
	for key, value := range response.Headers {
		if key == "ETag" || key == "Location" {
			w.Header().Set(key, value)
		}
	}
	var body any = json.RawMessage(response.Body)
	if strings.HasPrefix(r.URL.Path, "/api/v1/jobs/") && (strings.HasSuffix(r.URL.Path, "/cancel") || strings.HasSuffix(r.URL.Path, "/resume")) {
		var job domain.Job
		if json.Unmarshal(response.Body, &job) == nil {
			body = jobWire(job)
			if response.Headers["ETag"] != "" {
				body.(map[string]any)["etag"] = response.Headers["ETag"]
			}
			w.Header().Set("ETag", body.(map[string]any)["etag"].(string))
		}
	}
	respond(w, r, response.Status, body, nil)
}
func jobWire(job domain.Job) map[string]any {
	job.ContextRefs = job.ContextRefs.Array()
	bytes, _ := json.Marshal(job)
	var value map[string]any
	_ = json.Unmarshal(bytes, &value)
	value["etag"] = appauth.JobETag(job)
	if job.ProjectionETag != "" {
		value["etag"] = job.ProjectionETag
	}
	return value
}
func (h *handler) durable(w http.ResponseWriter, r *http.Request, response domain.Response, err error) {
	if err != nil {
		h.fail(w, r, err)
		return
	}
	durable(w, r, response, nil)
}
func (h *handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	failWithAI(w, r, err, h.core != nil && h.core.AIDisabled)
}
func fail(w http.ResponseWriter, r *http.Request, err error) {
	failWithAI(w, r, err, false)
}
func failWithAI(w http.ResponseWriter, r *http.Request, err error, aiDisabled bool) {
	status, code, retryable := 503, "SERVICE_RECOVERING", true
	for _, item := range []struct {
		err    error
		status int
		code   string
	}{
		{session.ErrRequired, 401, "AUTH_REQUIRED"}, {session.ErrExpired, 401, "SESSION_EXPIRED"}, {session.ErrRevoked, 401, "SESSION_REVOKED"},
		{session.ErrOrigin, 403, "ORIGIN_REJECTED"}, {session.ErrInvalid, 400, "INVALID_REQUEST"}, {session.ErrLimited, 429, "RATE_LIMITED"},
		{domain.ErrInvalidTarget, 400, "INVALID_REQUEST"},
		{session.ErrMissing, 428, "PRECONDITION_REQUIRED"}, {domain.ErrPrecondition, 412, "PRECONDITION_FAILED"}, {domain.ErrNotFound, 404, "NOT_FOUND"},
		{domain.ErrDenied, 403, "FORBIDDEN"}, {domain.ErrConflict, 409, "OPERATION_CONFLICT"}, {domain.ErrTransition, 409, "INVALID_TRANSITION"},
		{domain.ErrReconciliation, 409, "OPERATION_RECONCILIATION_REQUIRED"},
		{errFeatureNotReady, 503, "FEATURE_NOT_READY"},
		{domain.ErrFeatureNotReady, 503, "FEATURE_NOT_READY"},
	} {
		if errors.Is(err, item.err) {
			status, code, retryable = item.status, item.code, false
			break
		}
	}
	details := map[string]any{}
	var renderer *render.Error
	if errors.As(err, &renderer) {
		switch renderer.Reason {
		case render.ReasonUnknownSession:
			status, code, retryable = http.StatusNotFound, "NOT_FOUND", false
			details["reason"] = renderer.Reason
		case render.ReasonClosedSession, render.ReasonStaleSession, render.ReasonDeniedDelivery:
			status, code, retryable = http.StatusConflict, "INVALID_TRANSITION", false
			details["reason"] = renderer.Reason
		}
	}
	if status == 429 || (status == 503 && code != "FEATURE_NOT_READY") {
		w.Header().Set("Retry-After", "2")
		retryable = true
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	var missing missingHeader
	if errors.As(err, &missing) {
		details["missing"] = string(missing)
	}
	if isReferenceRead(r) && status == 503 && (errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)) {
		details["reason"] = "query_timeout"
	}
	message := http.StatusText(status)
	if code == "FEATURE_NOT_READY" {
		if aiDisabled {
			message = "AI capabilities are disabled."
			details["reason"] = "ai_disabled"
		} else {
			message = "This capability is not implemented yet."
		}
	}
	reqID := requestmeta.ID(r, requestID)
	if w.Header().Get(requestmeta.RequestIDHeader) == "" {
		w.Header().Set(requestmeta.RequestIDHeader, reqID)
	}
	body, _ := json.Marshal(map[string]any{"error": map[string]any{"code": code, "message": message, "retryable": retryable, "details": details}, "request_id": reqID})
	body = append(body, '\n')
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	if r.Method != "HEAD" {
		_, _ = w.Write(body)
	}
}

func (h *handler) events(w http.ResponseWriter, r *http.Request, token string) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		fail(w, r, session.ErrUnavailable)
		return
	}
	identity, err := h.core.AuthenticatePassive(r.Context(), token)
	if err != nil {
		fail(w, r, err)
		return
	}
	currentEpoch, head, err := h.core.EventHead(r.Context(), token)
	if err != nil {
		fail(w, r, err)
		return
	}
	epoch, after, resync, bootstrap := eventCursor(r, currentEpoch, head)
	events, replayReason, err := h.replayEvents(r.Context(), token, epoch, after, head, bootstrap)
	if err != nil {
		fail(w, r, err)
		return
	}
	if resync == "" && replayReason != "" {
		resync = replayReason
		after = head
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	write := func(event, id string, value any) error {
		if err := controller.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
		return h.core.Guard(r.Context(), token, func() error {
			var err error
			if event == "" {
				_, err = io.WriteString(w, ": connected\n\n")
			} else {
				body, e := json.Marshal(value)
				if e != nil {
					return e
				}
				_, err = fmt.Fprintf(w, "id: %s\nevent: %s\ndata: %s\n\n", id, event, body)
			}
			if err == nil {
				flusher.Flush()
			}
			return err
		})
	}
	if resync != "" {
		events = nil
		if err := write("resync.required", fmt.Sprintf("%s:%d", epoch, head), map[string]any{"reason": resync, "stream_epoch": epoch, "head": strconv.FormatInt(head, 10), "resume_cursor": fmt.Sprintf("%s:%d", epoch, head)}); err != nil {
			return
		}
	} else if write("", "", nil) != nil {
		return
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	for {
		// Deliver the validated initial batch once. Subsequent reads resume an
		// established position, even when that position is still zero.
		for _, event := range events {
			event, err = h.core.FilterEvent(r.Context(), token, event)
			if err != nil {
				return
			}
			kind := event.Kind
			if kind == "configuration.changed" {
				kind = "policy.changed"
			}
			if kind == "session_revoked" {
				kind = "session.revoked"
			}
			if !strings.Contains(kind, ".") {
				kind = "resource.invalidated"
			}
			data := map[string]any{"library_id": identity.LibraryID, "stream_epoch": event.StreamEpoch, "sequence": strconv.FormatInt(event.Sequence, 10), "type": kind, "resource": map[string]any{"type": event.ResourceKind, "id": event.ResourceID}, "revision": event.Revision}
			if event.ResourceKind == "library" && kind == "library.invalidated" {
				data["resource"] = nil
			}
			if err := write(kind, fmt.Sprintf("%s:%d", event.StreamEpoch, event.Sequence), data); err != nil {
				return
			}
			after = event.Sequence
		}
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if write("", "", nil) != nil {
				return
			}
			events = nil
			continue
		case <-ticker.C:
		}
		events, err = h.core.Events(r.Context(), token, epoch, after)
		if err != nil {
			return
		}
		if !continuousEvents(events, after, false) {
			current, head, e := h.core.EventHead(r.Context(), token)
			if e != nil {
				return
			}
			_ = write("resync.required", fmt.Sprintf("%s:%d", current, head), map[string]any{"reason": "sequence_gap", "stream_epoch": current, "head": strconv.FormatInt(head, 10), "resume_cursor": fmt.Sprintf("%s:%d", current, head)})
			return
		}
	}
}

// eventCursor is shared by SSE and polling. Resync publishes the current head,
// never an acknowledgement that the client has saved unsent local work.
func eventCursor(r *http.Request, currentEpoch string, head int64) (string, int64, string, bool) {
	var err error
	epoch := r.URL.Query().Get("stream_epoch")
	after := int64(0)
	resync := ""
	if len(r.Header.Values("Last-Event-ID")) > 1 {
		resync = "malformed_cursor"
	}
	if cursor := r.Header.Get("Last-Event-ID"); cursor != "" {
		parts := strings.Split(cursor, ":")
		if len(parts) != 2 || !uuidPattern.MatchString(parts[0]) {
			resync = "malformed_cursor"
		} else {
			epoch = parts[0]
			after, err = strconv.ParseInt(parts[1], 10, 64)
			if err != nil || after < 0 || strconv.FormatInt(after, 10) != parts[1] {
				resync = "malformed_cursor"
			}
		}
	}
	if value := r.URL.Query().Get("after"); value != "" {
		after, err = strconv.ParseInt(value, 10, 64)
		if err != nil || after < 0 {
			resync = "malformed_cursor"
		}
	}
	if epoch == "" {
		epoch = currentEpoch
	}
	if epoch != currentEpoch {
		resync = "epoch_changed"
	} else if after > head {
		resync = "future_cursor"
	}
	if resync != "" {
		epoch = currentEpoch
		after = head
	}
	bootstrap := len(r.Header.Values("Last-Event-ID")) == 0 && !r.URL.Query().Has("after") && !r.URL.Query().Has("stream_epoch")
	return epoch, after, resync, bootstrap
}
func eventWire(library string, event domain.Event) map[string]any {
	kind := event.Kind
	if kind == "configuration.changed" {
		kind = "policy.changed"
	}
	if !strings.Contains(kind, ".") {
		kind = "resource.invalidated"
	}
	data := map[string]any{"library_id": library, "stream_epoch": event.StreamEpoch, "sequence": strconv.FormatInt(event.Sequence, 10), "type": kind, "resource": map[string]any{"type": event.ResourceKind, "id": event.ResourceID}, "revision": event.Revision}
	if event.ResourceKind == "library" && kind == "library.invalidated" {
		data["resource"] = nil
	}
	return data
}

// Validate the complete retained batch before emitting any domain item or
// advancing its cursor. A missing interior sequence also requires fresh state.
func continuousEvents(events []domain.Event, after int64, bootstrap bool) bool {
	for i, event := range events {
		// Only a fresh cursorless batch may start above 1 after restore.
		// An explicit zero cursor or live position must not skip a prefix.
		if event.Sequence <= after || (i > 0 || after > 0 || !bootstrap) && event.Sequence-after != 1 {
			return false
		}
		after = event.Sequence
	}
	return true
}

func (h *handler) replayEvents(ctx context.Context, token, epoch string, after, head int64, bootstrap bool) ([]domain.Event, string, error) {
	if after > 0 {
		// A positive resume cursor must name retained current-epoch history.
		// Adjacency alone would admit the last sequence of the prior epoch.
		cursor, err := h.core.Events(ctx, token, epoch, after-1)
		if err != nil {
			return nil, "", err
		}
		if len(cursor) == 0 || cursor[0].Sequence != after {
			return nil, "trimmed_cursor", nil
		}
	}
	events, err := h.core.Events(ctx, token, epoch, after)
	if err != nil {
		return nil, "", err
	}
	if len(events) == 0 && after < head {
		return nil, "trimmed_cursor", nil
	}
	if !continuousEvents(events, after, bootstrap) {
		return nil, "sequence_gap", nil
	}
	return events, "", nil
}
func (h *handler) pollEvents(w http.ResponseWriter, r *http.Request, token string) {
	for key, values := range r.URL.Query() {
		if len(values) != 1 || (key != "transport" && key != "stream_epoch" && key != "after") {
			fail(w, r, session.ErrInvalid)
			return
		}
	}
	identity, e := h.core.AuthenticatePassive(r.Context(), token)
	if e != nil {
		fail(w, r, e)
		return
	}
	epoch, head, e := h.core.EventHead(r.Context(), token)
	if e != nil {
		fail(w, r, e)
		return
	}
	current, after, reason, bootstrap := eventCursor(r, epoch, head)
	events, replayReason, e := h.replayEvents(r.Context(), token, current, after, head, bootstrap)
	if e != nil {
		fail(w, r, e)
		return
	}
	if reason == "" && replayReason != "" {
		reason = replayReason
		after = head
		events = nil
	}
	items := []map[string]any{}
	if reason == "" {
		for _, event := range events {
			event, e = h.core.FilterEvent(r.Context(), token, event)
			if e != nil {
				fail(w, r, e)
				return
			}
			items = append(items, eventWire(identity.LibraryID, event))
			after = event.Sequence
		}
	}
	var resync any
	if reason != "" {
		resync = map[string]any{"type": "resync.required", "reason": reason, "stream_epoch": epoch, "head": strconv.FormatInt(head, 10), "resume_cursor": fmt.Sprintf("%s:%d", epoch, head)}
	}
	h.private(w, r, token, func() {
		respond(w, r, 200, map[string]any{"items": items, "stream_epoch": epoch, "head": strconv.FormatInt(head, 10), "next_cursor": fmt.Sprintf("%s:%d", epoch, after), "resync": resync}, nil)
	})
}

func isReferenceRead(r *http.Request) bool {
	if r.Method != "GET" && r.Method != "HEAD" {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(strings.TrimSuffix(r.URL.EscapedPath(), "/"), "/api/v1/"), "/")
	for i, part := range parts {
		decoded, err := url.PathUnescape(part)
		if err != nil {
			return false
		}
		parts[i] = decoded
	}
	return len(parts) >= 3 && parts[0] == "versions" && (parts[2] == "backlinks" && len(parts) == 3 || parts[2] == "indexes" && len(parts) == 4 && parts[3] == "validate" || parts[2] == "references" && (len(parts) == 3 || len(parts) == 4 && parts[3] == "resolve"))
}
