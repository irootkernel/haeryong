// Package renderer serves single-port response-enforced opaque-sandbox
// capability routes (/r/{session_token}/... for published versions,
// /rd/{session_token}/... for unpublished drafts, and /__haeryong/loader.js)
// directly on the single configured listener, strictly separated from
// management API CSP, CORS, and owner authentication.
package renderer

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"haeryong.local/haeryong/internal/adapters/http/requestmeta"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/render"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/webassets"
)

const inertCSP = "sandbox; default-src 'none'; frame-ancestors 'none'"

const maxParamDecodePasses = 64

var capabilityPathSegmentRE = regexp.MustCompile(`(?i)(?:^|[/?&#=\s])rd?/[0-9a-f]{32,}(?:[/?&#=\s]|$)`)

func decodePercentOnce(value string) string {
	if !strings.ContainsRune(value, '%') {
		return value
	}
	if decoded, err := url.PathUnescape(value); err == nil {
		return decoded
	}
	var out strings.Builder
	out.Grow(len(value))
	for i := 0; i < len(value); {
		if value[i] == '%' && i+2 < len(value) {
			if decoded, err := url.PathUnescape(value[i : i+3]); err == nil {
				out.WriteString(decoded)
				i += 3
				continue
			}
		}
		out.WriteByte(value[i])
		i++
	}
	return out.String()
}

// containsCapabilityToken checks raw and iteratively percent-decoded forms for
// the active capability token or any /r(d)/<hex32+> segment. If decoding does
// not converge within maxParamDecodePasses, it fails closed (returns true).
func containsCapabilityToken(value, activeToken string) bool {
	if value == "" {
		return false
	}
	needle := strings.ToLower(activeToken)
	current := value
	for pass := 0; pass < maxParamDecodePasses; pass++ {
		if needle != "" && strings.Contains(strings.ToLower(current), needle) {
			return true
		}
		if capabilityPathSegmentRE.MatchString(current) {
			return true
		}
		decoded := decodePercentOnce(current)
		if decoded == current {
			return false
		}
		current = decoded
	}
	// Fail closed if nested percent-encoding did not converge within the bound.
	return true
}

func sanitizeLogicalParam(value, activeToken string) string {
	if containsCapabilityToken(value, activeToken) {
		return ""
	}
	return value
}

// Handler serves /r/{session_token}/..., /rd/{session_token}/..., and
// /__haeryong/loader.js on the single configured listener.
type Handler struct {
	// Render is the lazy renderer facade wired in production. Content requests
	// peek it without constructing a cold renderer.
	Render *render.Lazy
	// Core may be supplied directly in focused unit/integration tests when
	// Render is nil.
	Core *render.Service
	// AllowedHosts returns the configured local and optional external
	// management Host values accepted on this listener. When nil, host
	// filtering is omitted (in-memory test convenience).
	AllowedHosts func() []string
	// LocalHosts returns only the local loopback Host values accepted on this
	// listener. Companion-bound render sessions are restricted strictly to
	// loopback local hosts and rejected on external hosts.
	LocalHosts func() []string
	// PublicReaderBase returns the local management origin used to construct
	// credential-free logical Reader deflection URLs for top-level navigation.
	PublicReaderBase func() string
}

// Handles reports whether r targets a single-port renderer infrastructure path.
func (h *Handler) Handles(r *http.Request) bool {
	if r == nil || r.URL == nil {
		return false
	}
	p := r.URL.Path
	return p == "/__haeryong/loader.js" || strings.HasPrefix(p, "/r/") || strings.HasPrefix(p, "/rd/")
}

func (h *Handler) core() *render.Service {
	if h.Core != nil {
		return h.Core
	}
	if h.Render != nil {
		return h.Render.Peek()
	}
	return nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		requestmeta.SetReason(r, "method_not_allowed")
		w.Header().Set("Content-Security-Policy", inertCSP)
		http.Error(w, "read only", http.StatusMethodNotAllowed)
		return
	}

	if r.URL.Path == "/__haeryong/loader.js" {
		if !h.loaderHostAllowed(r) {
			requestmeta.SetReason(r, "unknown_host")
			w.Header().Set("Content-Security-Policy", inertCSP)
			http.Error(w, "unknown host", http.StatusNotFound)
			return
		}
		h.serveLoader(w, r)
		return
	}

	isDraft, token, relPath, ok := parseCapabilityPath(r.URL.EscapedPath())
	if !ok {
		requestmeta.SetReason(r, "invalid_capability_path")
		w.Header().Set("Content-Security-Policy", inertCSP)
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	core := h.core()
	if core == nil {
		requestmeta.SetReason(r, "renderer_unavailable")
		h.denyCapability(w, r, isTopLevelNavigation(r))
		return
	}

	delivery, err := core.AuthorizeCapability(r.Context(), isDraft, token)
	if err != nil {
		var typed *render.Error
		if errors.As(err, &typed) && typed.Reason == render.ReasonTransientOwner {
			requestmeta.SetReason(r, "transient_owner")
			w.Header().Set("Content-Security-Policy", inertCSP)
			w.Header().Set("Retry-After", "1")
			http.Error(w, "owner check retryable", http.StatusServiceUnavailable)
			return
		}
		requestmeta.SetReason(r, "capability_denied")
		h.denyCapability(w, r, isTopLevelNavigation(r))
		return
	}

	if delivery.CompanionLocal && !h.companionHostAllowed(r.Host) {
		requestmeta.SetReason(r, "companion_host_denied")
		h.denyCapability(w, r, isTopLevelNavigation(r))
		return
	}

	if !h.contentHostAllowed(r.Host, delivery) {
		requestmeta.SetReason(r, "unknown_host")
		w.Header().Set("Content-Security-Policy", inertCSP)
		http.Error(w, "unknown host", http.StatusNotFound)
		return
	}

	if isTopLevelNavigation(r) {
		h.deflectTopLevel(w, r, core, delivery, relPath, token)
		return
	}

	// Enforce response-level sandboxing and frame-ancestors on EVERY /r/ and
	// /rd/ content response (HTML, SVG, XHTML, XML, scripts, styles, data, etc.)
	// while strictly omitting allow-same-origin and allow-popups-to-escape-sandbox.
	w.Header().Set("Content-Security-Policy", contentCSP(delivery))
	w.Header().Set("Access-Control-Allow-Origin", "*")
	h.serveContent(w, r, core, delivery, relPath)
}

func (h *Handler) denyCapability(w http.ResponseWriter, r *http.Request, _ bool) {
	w.Header().Set("Content-Security-Policy", inertCSP)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, "delivery denied\n")
	}
}

func parseCapabilityPath(escapedPath string) (isDraft bool, token string, relPath string, ok bool) {
	var rest string
	switch {
	case strings.HasPrefix(escapedPath, "/r/"):
		rest = strings.TrimPrefix(escapedPath, "/r/")
	case strings.HasPrefix(escapedPath, "/rd/"):
		isDraft = true
		rest = strings.TrimPrefix(escapedPath, "/rd/")
	default:
		return false, "", "", false
	}
	slash := strings.IndexByte(rest, '/')
	if slash <= 0 {
		return isDraft, "", "", false
	}
	token = rest[:slash]
	if token == "" || strings.ContainsAny(token, "%\\ \t\r\n") {
		return isDraft, "", "", false
	}
	rawRel := rest[slash+1:]
	if rawRel == "" {
		return isDraft, token, "", true
	}
	decoded, err := url.PathUnescape(rawRel)
	if err != nil {
		return isDraft, token, "", false
	}
	return isDraft, token, decoded, true
}

func (h *Handler) loaderHostAllowed(r *http.Request) bool {
	if h.AllowedHosts == nil {
		return true
	}
	if r.Host == "" {
		return false
	}
	for _, host := range h.AllowedHosts() {
		if r.Host == host {
			return true
		}
	}
	if core := h.core(); core != nil {
		if hosts, err := core.RegisteredShellHosts(r.Context()); err == nil {
			for _, host := range hosts {
				if r.Host == host {
					return true
				}
			}
		}
	}
	return false
}

func (h *Handler) companionHostAllowed(host string) bool {
	if host == "" || !isLoopbackHost(host) {
		return false
	}
	if h.LocalHosts != nil {
		for _, allowed := range h.LocalHosts() {
			if host == allowed {
				return true
			}
		}
		return false
	}
	if h.AllowedHosts != nil {
		for _, allowed := range h.AllowedHosts() {
			if host == allowed {
				return true
			}
		}
		return false
	}
	return true
}

func isLoopbackHost(host string) bool {
	h := host
	if split, _, err := net.SplitHostPort(host); err == nil {
		h = split
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		h = host[1 : len(host)-1]
	}
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func (h *Handler) contentHostAllowed(host string, delivery *render.DeliveryView) bool {
	if h.AllowedHosts == nil {
		return true
	}
	if host == "" {
		return false
	}
	for _, allowed := range h.AllowedHosts() {
		if host == allowed {
			return true
		}
	}
	if delivery != nil && delivery.Shell.Origin != "" {
		if u, err := url.Parse(delivery.Shell.Origin); err == nil && u.Host != "" && host == u.Host {
			return true
		}
		if _, canonicalHost, _, ok := appconfig.CanonicalOrigin(delivery.Shell.Origin); ok && canonicalHost != "" && host == canonicalHost {
			return true
		}
	}
	return false
}

// isTopLevelNavigation identifies direct top-level browser document
// navigations (Sec-Fetch-Dest: document + Sec-Fetch-Mode: navigate) as well as
// headerless Accept: text/html navigation-shaped requests.
func isTopLevelNavigation(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	dest, mode := r.Header.Get("Sec-Fetch-Dest"), r.Header.Get("Sec-Fetch-Mode")
	if dest != "" || mode != "" {
		return dest == "document" && mode == "navigate"
	}
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

// contentCSP emits HTTP response-level opaque-sandbox CSP with exact
// frame-ancestors enforcement. Frozen local Companion (http://127.0.0.1:9271)
// is permitted EXCLUSIVELY for local Companion-bound render sessions.
func contentCSP(delivery *render.DeliveryView) string {
	ancestors := "'self'"
	switch {
	case delivery.Shell.Origin != "":
		ancestors += " " + delivery.Shell.Origin
	case delivery.CompanionLocal && !delivery.Remote:
		ancestors += " " + render.CompanionUIOrigin
	default:
		for _, origin := range delivery.RegisteredShells {
			if origin != "" && origin != render.CompanionUIOrigin {
				ancestors += " " + origin
			}
		}
	}
	return "sandbox allow-scripts allow-forms allow-popups; frame-ancestors " + ancestors
}

// deflectTopLevel prevents authored HTML or executable content from running
// with same-origin privilege in a top-level browser tab. For published HTML
// entries with a known Reader route, it serves a tiny daemon-owned
// opaque-sandboxed redirect page that strips the capability URL via
// location.replace() and moves the tab to the credential-free logical Reader
// route while preserving authored query and fragment. Drafts and non-HTML
// entries receive an inert non-executable 403 refusal.
func (h *Handler) deflectTopLevel(w http.ResponseWriter, r *http.Request, core *render.Service, delivery *render.DeliveryView, relPath, activeToken string) {
	if delivery.IsDraft {
		requestmeta.SetReason(r, "top_level_draft_deflected")
		w.Header().Set("Content-Security-Policy", inertCSP)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		if r.Method != http.MethodHead {
			_, _ = io.WriteString(w, "direct top-level navigation to draft capability URL is not permitted\n")
		}
		return
	}
	content, err := core.ResolveVersionContent(r.Context(), delivery.VersionID, relPath)
	if err != nil || content.Kind != "file" || !content.HTML {
		requestmeta.SetReason(r, "top_level_deflected")
		w.Header().Set("Content-Security-Policy", inertCSP)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		if r.Method != http.MethodHead {
			_, _ = io.WriteString(w, "direct top-level navigation to capability URL is not permitted\n")
		}
		return
	}
	target := ""
	if delivery.Shell.Origin != "" {
		target = delivery.Shell.ReaderURL(content.DocumentID, delivery.VersionID)
	} else {
		base := ""
		if delivery.Remote && delivery.ParentOrigin != "" {
			base = delivery.ParentOrigin
		} else if h.PublicReaderBase != nil {
			base = h.PublicReaderBase()
		} else if delivery.ParentOrigin != "" {
			base = delivery.ParentOrigin
		}
		if base != "" {
			target = base + "/documents/" + content.DocumentID + "/versions/" + delivery.VersionID
		}
	}
	if target == "" {
		w.Header().Set("Content-Security-Policy", inertCSP)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		if r.Method != http.MethodHead {
			_, _ = io.WriteString(w, "direct top-level navigation to capability URL is not permitted\n")
		}
		return
	}
	route, err := json.Marshal(target)
	if err != nil {
		w.Header().Set("Content-Security-Policy", inertCSP)
		http.Error(w, "reader route unavailable", http.StatusServiceUnavailable)
		return
	}
	page, err := json.Marshal(content.Path)
	if err != nil {
		w.Header().Set("Content-Security-Policy", inertCSP)
		http.Error(w, "reader route unavailable", http.StatusServiceUnavailable)
		return
	}
	safeQuery := sanitizeLogicalParam(r.URL.RawQuery, activeToken)
	queryJSON, err := json.Marshal(safeQuery)
	if err != nil {
		w.Header().Set("Content-Security-Policy", inertCSP)
		http.Error(w, "reader route unavailable", http.StatusServiceUnavailable)
		return
	}
	// Run the daemon-owned redirect document itself in an opaque sandbox so it
	// has zero same-origin privilege, no cookies/localStorage, scrubs raw and
	// multi-encoded capability tokens from query/fragment (failing closed on
	// non-convergent nested encoding), and replaces the capability URL in
	// history with the credential-free logical Reader route.
	w.Header().Set("Content-Security-Policy", "sandbox allow-scripts allow-top-navigation; frame-ancestors 'none'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	body := fmt.Sprintf(`<!doctype html><meta charset="utf-8"><title>Haeryong Reader</title><script>`+
		`((base,page,serverQuery)=>{const m=/^\/rd?\/([^/]+)\//.exec(location.pathname);const tok=m?m[1].toLowerCase():"";`+
		`const re=/(?:^|[/?&#=\s])rd?\/[0-9a-f]{32,}(?:[/?&#=\s]|$)/i;`+
		`const dec=s=>{try{return decodeURIComponent(s);}catch{return s.replace(/%%[0-9a-f]{2}/gi,x=>{try{return decodeURIComponent(x);}catch{return x;}});}};`+
		`const clean=v=>{if(!v)return "";let c=v;for(let i=0;i<64;i++){if((tok&&c.toLowerCase().includes(tok))||re.test(c))return "";const d=dec(c);if(d===c)return v;c=d;}return "";};`+
		`const q=new URLSearchParams();q.set("page",page);`+
		`const pq=clean(serverQuery);if(pq)q.set("page_query",pq);`+
		`const pf=clean(location.hash.length>1?location.hash.slice(1):"");if(pf)q.set("page_fragment",pf);`+
		`location.replace(base+(base.includes("?")?"&":"?")+q.toString());})(%s,%s,%s)</script>`, route, page, queryJSON)
	if err := h.writeDeliveryResponse(w, r, core, delivery, http.StatusOK, []byte(body)); err != nil {
		w.Header().Set("Content-Security-Policy", inertCSP)
		http.Error(w, "delivery denied", http.StatusForbidden)
	}
}

func (h *Handler) serveLoader(w http.ResponseWriter, r *http.Request) {
	script, err := webassets.RendererLoader()
	if err != nil {
		w.Header().Set("Content-Security-Policy", inertCSP)
		http.Error(w, "renderer integration unavailable", http.StatusServiceUnavailable)
		return
	}
	digest := sha256.Sum256(script)
	etag := `"sha256-` + hex.EncodeToString(digest[:]) + `"`
	w.Header().Set("Content-Security-Policy", inertCSP)
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("ETag", etag)
	if matchNone(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(script)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(script)
	}
}

func (h *Handler) serveContent(w http.ResponseWriter, r *http.Request, core *render.Service, delivery *render.DeliveryView, relPath string) {
	content, err := core.ResolveVersionContent(r.Context(), delivery.VersionID, relPath)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if content.Kind != "file" {
		h.metadata(w, r, core, delivery, content)
		return
	}
	writer, r, stop := h.streamWriter(w, r, core, delivery)
	defer stop()
	err = core.ReadVersionContent(r.Context(), delivery.ID, delivery.VersionID, content, func(handle io.ReadSeeker) error {
		media := contentMediaType(content.Path)
		etag := "\"sha256-" + content.Hash + "\""
		representation := handle
		integrated := false
		if content.HTML {
			derivative, err := render.LoaderPageWithSession(handle, content.Size, content.Hash, delivery.VersionID, content.DocumentID, content.Path, delivery.ID)
			if err != nil {
				return err
			}
			representation, etag, media, integrated = derivative.Body, derivative.ETag, derivative.MIME, derivative.Integrate
			if integrated {
				w.Header().Set("Haeryong-Derivative", render.RendererVersion)
			}
			w.Header().Set("Haeryong-Content-Digest", content.Hash)
			w.Header().Set("Haeryong-Payload-Digest", delivery.PayloadSHA256)
			w.Header().Set("Haeryong-Page-Path", url.QueryEscape(content.Path))
		}
		w.Header().Set("ETag", etag)
		w.Header().Set("Content-Type", media)
		w.Header().Set("Haeryong-Resolved-Path", url.QueryEscape(content.Path))
		if !integrated && content.Object.Size == 0 && r.Header.Get("Range") != "" && (r.Header.Get("If-Range") == "" || r.Header.Get("If-Range") == etag) && matchIfMatch(r.Header.Get("If-Match"), etag) && !matchNone(r.Header.Get("If-None-Match"), etag) {
			w.Header().Set("Content-Range", "bytes */0")
			writer.status = http.StatusRequestedRangeNotSatisfiable
			return nil
		}
		http.ServeContent(writer, r, content.Path, time.Time{}, representation)
		return writer.err
	})
	if err != nil {
		if writer.started {
			panic(http.ErrAbortHandler)
		}
		clearContentHeaders(w)
		h.fail(w, r, err)
		return
	}
	if writer.status >= 400 {
		clearContentHeaders(w)
		if err := writer.check(); err != nil {
			h.fail(w, r, err)
			return
		}
		w.Header().Set("Content-Security-Policy", inertCSP)
		http.Error(w, http.StatusText(writer.status), writer.status)
	}
}

func (h *Handler) metadata(w http.ResponseWriter, r *http.Request, core *render.Service, delivery *render.DeliveryView, content render.ResolvedContent) {
	body, err := json.Marshal(map[string]any{"path": content.Path, "kind": content.Kind})
	if err != nil {
		w.Header().Set("Content-Security-Policy", inertCSP)
		http.Error(w, "metadata error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	if err := h.writeDeliveryResponse(w, r, core, delivery, http.StatusOK, body); err != nil {
		h.fail(w, r, err)
	}
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Set("Content-Security-Policy", inertCSP)
	w.Header().Del("Access-Control-Allow-Origin")
	var typed *render.Error
	if errors.As(err, &typed) {
		switch typed.Reason {
		case render.ReasonTransientOwner:
			requestmeta.SetReason(r, "transient_owner")
			w.Header().Set("Retry-After", "1")
			http.Error(w, "owner check retryable", http.StatusServiceUnavailable)
			return
		case render.ReasonDeniedDelivery, render.ReasonClosedSession:
			requestmeta.SetReason(r, "delivery_denied")
			http.Error(w, "delivery denied", http.StatusForbidden)
			return
		case "unresolved_link":
			requestmeta.SetReason(r, "unresolved_link")
			http.Error(w, "unresolved link", http.StatusNotFound)
			return
		case "ambiguous_path", "invalid_path":
			requestmeta.SetReason(r, typed.Reason)
			http.Error(w, typed.Reason, http.StatusBadRequest)
			return
		}
	}
	if errors.Is(err, domain.ErrNotFound) {
		requestmeta.SetReason(r, "not_found")
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if errors.Is(err, domain.ErrPrecondition) {
		requestmeta.SetReason(r, "precondition_failed")
		http.Error(w, "precondition failed", http.StatusPreconditionFailed)
		return
	}
	if errors.Is(err, domain.ErrContentIntegrity) {
		requestmeta.SetReason(r, "content_integrity_error")
		http.Error(w, "content integrity error", http.StatusServiceUnavailable)
		return
	}
	requestmeta.SetReason(r, "renderer_error")
	http.Error(w, "renderer error", http.StatusServiceUnavailable)
}

func contentMediaType(name string) string {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".xhtml", ".xht":
		return "application/xhtml+xml; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".xml":
		return "application/xml; charset=utf-8"
	}
	if media := mime.TypeByExtension(ext); media != "" {
		kind, _, err := mime.ParseMediaType(media)
		if err == nil {
			switch kind {
			case "text/css", "text/javascript", "application/javascript", "text/ecmascript", "application/ecmascript":
				return kind
			}
		}
		return media
	}
	return "application/octet-stream"
}

func matchNone(header, etag string) bool {
	for _, value := range strings.Split(header, ",") {
		value = strings.TrimSpace(value)
		if value == "*" || strings.TrimPrefix(value, "W/") == etag {
			return true
		}
	}
	return false
}

func matchIfMatch(header, etag string) bool {
	if header == "" {
		return true
	}
	for _, value := range strings.Split(header, ",") {
		value = strings.TrimSpace(value)
		if value == "*" || value == etag {
			return true
		}
	}
	return false
}
