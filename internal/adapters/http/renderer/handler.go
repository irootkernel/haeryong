// Package renderer serves one loopback renderer origin: authored version
// bytes verified before consumption, the automatic loader derivative, the
// one-use authenticated handoff and the narrow per-delivery cookie. It
// never hosts the management API and never enters management
// allowed_origins; ordinary requests are same-origin only, with same-site
// cross-port initiators rejected because loopback ports share cookies.
package renderer

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/render"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/webassets"
)

// Handler serves one loopback renderer origin bound to one immutable version,
// and optionally its configured private HTTPS renderer origin.
type Handler struct {
	Core    *render.Service
	Origin  string
	Binding render.Binding
	// PublicReaderBase supplies the trusted management browser origin for
	// the unprivileged top-level redirect document. Nil keeps ordinary
	// delivery for every request.
	PublicReaderBase func() string

	endpointMu            sync.RWMutex
	remoteOrigin          string
	remoteCanonicalOrigin string
	remoteHost            string
	remoteCanonicalHost   string
	remoteParent          string
	remoteCanonicalParent string
}

type endpointContext struct {
	deliveryOrigin    string
	rawDeliveryOrigin string
	parentOrigin      string
	rawParentOrigin   string
	remote            bool
}

// New builds the per-origin HTTP server product wiring hands to the render
// service's lazy listener lifecycle.
func New(core *render.Service, origin string, binding render.Binding) *Server {
	handler := &Handler{Core: core, Origin: origin, Binding: binding}
	server := &Server{handler: handler}
	server.Server = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		server.mu.Lock()
		if server.closed {
			server.mu.Unlock()
			http.Error(w, "renderer stopped", http.StatusServiceUnavailable)
			return
		}
		server.requests.Add(1)
		server.mu.Unlock()
		defer server.requests.Done()
		handler.ServeHTTP(w, r)
	})}
	return server
}

// Server closes sockets and drains every handler before storage is released.
// http.Server.Close alone does not wait for active handlers to return.
type Server struct {
	*http.Server
	handler  *Handler
	mu       sync.Mutex
	closed   bool
	requests sync.WaitGroup
}

// SetPublicReaderBase supplies the trusted management browser origin used by
// the unprivileged top-level redirect document.
func (s *Server) SetPublicReaderBase(base func() string) { s.handler.PublicReaderBase = base }

// SetRemoteEndpoint activates or clears the exact private HTTPS renderer
// origin and its trusted management parent for this listener.
func (s *Server) SetRemoteEndpoint(origin, parent string) {
	s.handler.SetRemoteEndpoint(origin, parent)
}

// SetRemoteEndpoint activates or clears the exact private HTTPS renderer
// origin and its trusted management parent for this handler.
func (h *Handler) SetRemoteEndpoint(origin, parent string) {
	canonicalOrigin, canonicalHost, _, originOK := appconfig.CanonicalOrigin(origin)
	canonicalParent, _, _, parentOK := appconfig.CanonicalOrigin(parent)
	rawHost := ""
	if originOK && strings.HasPrefix(canonicalOrigin, "https://") {
		if u, err := url.Parse(origin); err == nil {
			rawHost = u.Host
		}
	}
	if !parentOK || !strings.HasPrefix(canonicalParent, "https://") {
		parent, canonicalParent = "", ""
	}
	h.endpointMu.Lock()
	if rawHost == "" {
		h.remoteOrigin, h.remoteCanonicalOrigin, h.remoteHost, h.remoteCanonicalHost, h.remoteParent, h.remoteCanonicalParent = "", "", "", "", "", ""
	} else {
		h.remoteOrigin, h.remoteCanonicalOrigin = origin, canonicalOrigin
		h.remoteHost, h.remoteCanonicalHost = rawHost, canonicalHost
		h.remoteParent, h.remoteCanonicalParent = parent, canonicalParent
	}
	h.endpointMu.Unlock()
}

func (s *Server) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	err := s.Server.Close()
	s.requests.Wait()
	return err
}

func (h *Handler) matchEndpoint(r *http.Request) (endpointContext, bool) {
	if r.Host == "" {
		return endpointContext{}, false
	}
	if "http://"+r.Host == h.Origin {
		parent := ""
		if h.PublicReaderBase != nil {
			parent = h.PublicReaderBase()
		}
		if parent == "" && h.Core != nil {
			parent = h.Core.ManagementOrigin()
		}
		return endpointContext{deliveryOrigin: h.Origin, rawDeliveryOrigin: h.Origin, parentOrigin: parent, rawParentOrigin: parent, remote: false}, true
	}
	h.endpointMu.RLock()
	remoteOrigin, remoteCanonicalOrigin := h.remoteOrigin, h.remoteCanonicalOrigin
	remoteHost, remoteCanonicalHost := h.remoteHost, h.remoteCanonicalHost
	remoteParent, remoteCanonicalParent := h.remoteParent, h.remoteCanonicalParent
	h.endpointMu.RUnlock()
	if remoteCanonicalHost != "" && (r.Host == remoteHost || r.Host == remoteCanonicalHost) {
		return endpointContext{
			deliveryOrigin:    remoteCanonicalOrigin,
			rawDeliveryOrigin: remoteOrigin,
			parentOrigin:      remoteCanonicalParent,
			rawParentOrigin:   remoteParent,
			remote:            true,
		}, true
	}
	return endpointContext{}, false
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Exact origin binding: Host names this local or activated remote renderer origin only.
	endpoint, ok := h.matchEndpoint(r)
	if !ok {
		http.Error(w, "unknown origin", http.StatusNotFound)
		return
	}
	// No management handlers are mounted here. Authored directories named
	// api or __haeryong remain ordinary payload paths.
	if r.URL.Path == "/__haeryong/handoff" && r.Method == http.MethodPost {
		h.handoff(w, r, endpoint)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "read only", http.StatusMethodNotAllowed)
		return
	}
	// A proven top-level navigation (Sec-Fetch-Dest=document + navigate), or
	// the conservative headerless missing-cookie navigation-shaped fallback,
	// receives the small daemon-owned UNPRIVILEGED redirect document instead
	// of delivery: the document reads its own exact location and moves the
	// tab to the credential-free public management browser Reader route.
	if h.topLevelNavigation(r) && h.redirectDocument(w, r, endpoint) {
		return
	}
	// Ordinary content requests are same-origin only. Cookies share a
	// hostname across ports, so a same-site cross-port initiator (another
	// renderer origin or the trusted host) is rejected even when this
	// origin's cookie is attached; only the one-use authenticated handoff is
	// cross-port.
	origins := r.Header.Values("Origin")
	supplied := r.Header.Get("Origin")
	site := r.Header.Get("Sec-Fetch-Site")
	if len(origins) > 1 || (len(origins) == 1 && supplied == "") || (supplied != "" && supplied != endpoint.deliveryOrigin && supplied != endpoint.rawDeliveryOrigin) || (supplied == "" && site != "same-origin" && site != "none") {
		http.Error(w, "same-origin delivery context required", http.StatusForbidden)
		return
	}
	delivery := h.authorize(w, r, endpoint)
	if delivery == nil {
		return
	}
	if r.URL.Path == "/__haeryong/loader.js" && r.URL.Query().Get("__haeryong_loader") == render.RendererVersion {
		h.loader(w, r, delivery)
		return
	}
	h.serve(w, r, delivery)
}

// topLevelNavigation identifies a proven top-level document navigation, or
// the conservative fallback for headerless navigation-shaped requests with
// no delivery cookie (authenticated ordinary HTML fetches stay unchanged).
func (h *Handler) topLevelNavigation(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	dest, mode := r.Header.Get("Sec-Fetch-Dest"), r.Header.Get("Sec-Fetch-Mode")
	if dest != "" || mode != "" {
		return dest == "document" && mode == "navigate"
	}
	if !strings.Contains(r.Header.Get("Accept"), "text/html") {
		return false
	}
	if h.hasLegacyCookie(r) {
		return false
	}
	for _, cookie := range r.Cookies() {
		if strings.HasPrefix(cookie.Name, "hyr_ext_"+h.Binding.VersionID+"_") {
			site := r.Header.Get("Sec-Fetch-Site")
			return site == "" || site == "none"
		}
	}
	return true
}

// redirectDocument serves the daemon-owned unprivileged redirect page for a
// top-level navigation of an HTML entry. Non-HTML targets keep ordinary
// delivery. The page composes the public Reader route from its own exact
// location: the authored query string and fragment never pass through the
// server, and page_query/page_fragment names are never reinterpreted as
// host parameters — they may be legitimate artifact query names.
func (h *Handler) redirectDocument(w http.ResponseWriter, r *http.Request, endpoint endpointContext) bool {
	var external *render.DeliveryView
	slots := h.externalCookies(r, endpoint)
	if len(slots) != 0 || h.Core.HasExternalDelivery(h.Binding.VersionID, endpoint.deliveryOrigin) {
		delivery, err := h.selectBrowserDelivery(w, r, endpoint, slots)
		if err != nil || delivery == nil {
			http.Error(w, "delivery denied", http.StatusForbidden)
			return true
		}
		if delivery.Shell.Origin != "" {
			external = delivery
		}
	}
	base := ""
	if endpoint.remote {
		base = endpoint.parentOrigin
	} else if h.PublicReaderBase != nil {
		base = h.PublicReaderBase()
	}
	if base == "" && external == nil {
		return false
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	content, err := h.Core.ResolveVersionContent(r.Context(), h.Binding.VersionID, name)
	if err != nil || content.Kind != "file" || !content.HTML {
		return false
	}
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		return true
	}
	// Canonical identity from the verified stored metadata: the resolved
	// page path (exact, NFC/symlink resolved) and its document, never the
	// request's percent-encoded spelling.
	target := base + "/documents/" + content.DocumentID + "/versions/" + h.Binding.VersionID
	if external != nil {
		target = external.Shell.ReaderURL(content.DocumentID, h.Binding.VersionID)
	}
	route, err := json.Marshal(target)
	if err != nil {
		http.Error(w, "reader route unavailable", http.StatusServiceUnavailable)
		return true
	}
	page, err := json.Marshal(content.Path)
	if err != nil {
		http.Error(w, "reader route unavailable", http.StatusServiceUnavailable)
		return true
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// The page owns its location: the raw artifact query moves to the host
	// page_query parameter exactly once, and the artifact hash moves to
	// page_fragment once. No parameter name is parsed or reinterpreted.
	body := fmt.Sprintf(`<!doctype html><meta charset="utf-8"><title>Haeryong Reader</title><script>`+
		`((base,page)=>{const q=new URLSearchParams();q.set("page",page);`+
		`if(location.search.length>1)q.set("page_query",location.search.slice(1));`+
		`if(location.hash.length>1)q.set("page_fragment",location.hash.slice(1));`+
		`location.replace(base+"?"+q.toString());})(%s,%s)</script>`, route, page)
	if external == nil {
		_, _ = io.WriteString(w, body)
	} else if err := h.writeDeliveryResponse(w, r, external, http.StatusOK, []byte(body)); err != nil {
		http.Error(w, "delivery denied", http.StatusForbidden)
	}
	return true
}

// authorize validates the narrow per-delivery cookie and the current owner
// authority. A definitively invalid or expired cookie is cleared; a
// transient owner check is retryable.
func (h *Handler) authorize(w http.ResponseWriter, r *http.Request, endpoint endpointContext) *render.DeliveryView {
	delivery, err := h.selectBrowserDelivery(w, r, endpoint, h.externalCookies(r, endpoint))
	if delivery != nil {
		return delivery
	}
	var typed *render.Error
	if errors.As(err, &typed) {
		switch typed.Reason {
		case render.ReasonCookieSlot:
			http.Error(w, "delivery denied", http.StatusForbidden)
			return nil
		case render.ReasonTransientOwner:
			w.Header().Set("Retry-After", "1")
			http.Error(w, "owner check retryable", http.StatusServiceUnavailable)
			return nil
		}
	}
	http.Error(w, "delivery denied", http.StatusUnauthorized)
	return nil
}

// Select only currently authorized external slots. Stale slots can remain
// until the next handoff without masking a valid legacy cookie.
func (h *Handler) selectBrowserDelivery(w http.ResponseWriter, r *http.Request, endpoint endpointContext, slots []render.CookieSlot) (*render.DeliveryView, error) {
	var external *render.DeliveryView
	for _, slot := range slots {
		delivery, err := h.cookieDelivery(r, endpoint, slot)
		var typed *render.Error
		if errors.As(err, &typed) && typed.Reason == render.ReasonTransientOwner {
			return nil, err
		}
		if delivery == nil {
			continue
		}
		if external != nil || h.hasLegacyCookie(r) {
			return nil, &render.Error{Reason: render.ReasonCookieSlot}
		}
		external = delivery
	}
	if external != nil {
		return external, nil
	}
	return h.legacyDelivery(w, r, endpoint)
}

func (h *Handler) externalCookies(r *http.Request, endpoint endpointContext) []render.CookieSlot {
	prefix := render.ExternalCookiePrefix(h.Binding.VersionID, endpoint.deliveryOrigin)
	var slots []render.CookieSlot
	for _, cookie := range r.Cookies() {
		if strings.HasPrefix(cookie.Name, prefix) {
			slots = append(slots, render.CookieSlot{Name: cookie.Name, Value: cookie.Value})
		}
	}
	return slots
}

func (h *Handler) hasLegacyCookie(r *http.Request) bool {
	prefix := "hyr_view_" + h.Binding.VersionID + "_"
	for _, cookie := range r.Cookies() {
		if strings.HasPrefix(cookie.Name, prefix) {
			return true
		}
	}
	return false
}

func (h *Handler) cookieDelivery(r *http.Request, endpoint endpointContext, slot render.CookieSlot) (*render.DeliveryView, error) {
	id, secret, ok := strings.Cut(slot.Value, ".")
	if !ok {
		return nil, nil
	}
	return h.Core.AuthorizeNamedDelivery(r.Context(), h.Binding.VersionID, endpoint.deliveryOrigin, id, secret, slot.Name)
}

func (h *Handler) legacyDelivery(w http.ResponseWriter, r *http.Request, endpoint endpointContext) (*render.DeliveryView, error) {
	prefix := "hyr_view_" + h.Binding.VersionID + "_"
	for _, cookie := range r.Cookies() {
		if !strings.HasPrefix(cookie.Name, prefix) {
			continue
		}
		delivery, err := h.cookieDelivery(r, endpoint, render.CookieSlot{Name: cookie.Name, Value: cookie.Value})
		if delivery != nil {
			return delivery, nil
		}
		var typed *render.Error
		if errors.As(err, &typed) && typed.Reason == render.ReasonTransientOwner {
			return nil, err
		}
		h.clearCookie(w, cookie.Name, endpoint.remote)
	}
	return nil, nil
}

func (h *Handler) clearCookie(w http.ResponseWriter, name string, secure bool) {
	http.SetCookie(w, &http.Cookie{Name: name, Path: "/", MaxAge: -1, HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode})
}

func validHandoffOrigin(r *http.Request, endpoint endpointContext) bool {
	values := r.Header.Values("Origin")
	if len(values) == 0 {
		return !endpoint.remote
	}
	if len(values) != 1 {
		return false
	}
	origin := values[0]
	if origin == "" || strings.ContainsAny(origin, ", \t\r\n") {
		return false
	}
	if origin == "null" {
		return true
	}
	if endpoint.parentOrigin != "" && (origin == endpoint.parentOrigin || origin == endpoint.rawParentOrigin) {
		return true
	}
	if !endpoint.remote && origin == render.CompanionUIOrigin {
		return true
	}
	return false
}

// handoff consumes the one-use secret (the only cross-port allowance) and
// establishes the narrow delivery cookie, landing the frame on the target
// page through a client redirect.
func (h *Handler) handoff(w http.ResponseWriter, r *http.Request, endpoint endpointContext) {
	if r.Method != http.MethodPost {
		http.Error(w, "handoff is a form POST", http.StatusMethodNotAllowed)
		return
	}
	parent := ""
	if values := r.Header.Values("Origin"); len(values) == 1 {
		parent = values[0]
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "handoff requires the one-use secret", http.StatusBadRequest)
		return
	}
	secret := r.PostFormValue("secret")
	if secret == "" {
		http.Error(w, "handoff requires the one-use secret", http.StatusBadRequest)
		return
	}
	delivery, evict, err := h.Core.ConsumeBrowserHandoff(r.Context(), h.Binding.VersionID, endpoint.deliveryOrigin, secret, parent, validHandoffOrigin(r, endpoint), h.externalCookies(r, endpoint))
	if err != nil {
		var refusal *render.Error
		if errors.As(err, &refusal) && (refusal.Reason == render.ReasonHandoffOrigin || refusal.Reason == render.ReasonCookieSlot) {
			http.Error(w, "handoff denied", http.StatusForbidden)
			return
		}
		var typed *render.Error
		if errors.As(err, &typed) && typed.Reason == render.ReasonTransientOwner {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "owner check retryable", http.StatusServiceUnavailable)
			return
		}
		if !validHandoffOrigin(r, endpoint) {
			http.Error(w, "handoff denied", http.StatusForbidden)
			return
		}
		http.Error(w, "delivery denied", http.StatusUnauthorized)
		return
	}
	name, value, ok := h.Core.Cookie(delivery.ID)
	if !ok {
		http.Error(w, "delivery denied", http.StatusUnauthorized)
		return
	}
	for _, staleName := range evict {
		if staleName != name {
			h.clearCookie(w, staleName, endpoint.remote)
		}
	}
	if delivery.Shell.Origin != "" {
		w.Header().Set("Content-Security-Policy", "frame-ancestors "+delivery.Shell.Origin)
	}
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: endpoint.remote, SameSite: http.SameSiteStrictMode})
	target := render.SanitizeHandoffTarget(r.URL.Query().Get("page"))
	landing, err := json.Marshal(target)
	if err != nil {
		landing = []byte(`"/"`)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><title>Delivery established</title><script>location.replace(%s)</script>`, landing)
}

// loader serves the automatic integration loader with its strong validator.
func (h *Handler) loader(w http.ResponseWriter, r *http.Request, delivery *render.DeliveryView) {
	script, err := webassets.RendererLoader()
	if err != nil {
		http.Error(w, "renderer integration unavailable", http.StatusServiceUnavailable)
		return
	}
	digest := sha256.Sum256(script)
	etag := `"sha256-` + hex.EncodeToString(digest[:]) + `"`
	w.Header().Set("ETag", etag)
	status := http.StatusNotModified
	if !matchNone(r.Header.Get("If-None-Match"), etag) {
		status = http.StatusOK
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Content-Length", strconv.Itoa(len(script)))
	}
	if err := h.writeDeliveryResponse(w, r, delivery, status, script); err != nil {
		h.fail(w, r, err)
	}
}

// serve streams one resolved entry. HTML pages are served as the loader
// derivative keyed by (content digest, exact page path, renderer version);
// every file is the same verified pinned handle the guard rechecks around
// each write. Ranges and If-Range follow the trusted file-delivery
// discipline, including the explicit empty-file 416.
func (h *Handler) serve(w http.ResponseWriter, r *http.Request, delivery *render.DeliveryView) {
	name := strings.TrimPrefix(r.URL.Path, "/")
	content, err := h.Core.ResolveVersionContent(r.Context(), h.Binding.VersionID, name)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if content.Kind != "file" {
		h.metadata(w, r, delivery, content)
		return
	}
	writer, r, stop := h.streamWriter(w, r, delivery)
	defer stop()
	err = h.Core.ReadVersionContent(r.Context(), delivery.ID, h.Binding.VersionID, content, func(handle io.ReadSeeker) error {
		media := contentMediaType(content.Path)
		etag := "\"sha256-" + content.Hash + "\""
		representation := handle
		integrated := false
		if content.HTML {
			if delivery.Shell.Origin != "" {
				w.Header().Set("Content-Security-Policy", "frame-ancestors 'self' "+delivery.Shell.Origin)
			}
			// The delivered page is a derivative; stored/exported bytes are
			// never rewritten. Derivative identity = content digest + exact
			// page path + renderer version. A malformed encoding prefix
			// serves the raw original bytes honestly with only the
			// derivative marker omitted.
			var derivative render.Derivative
			var err error
			derivative, err = render.LoaderPage(handle, content.Size, content.Hash, h.Binding.VersionID, content.DocumentID, content.Path)
			if err != nil {
				return err
			}
			representation, etag, media, integrated = derivative.Body, derivative.ETag, derivative.MIME, derivative.Integrate
			if integrated {
				w.Header().Set("Haeryong-Derivative", render.RendererVersion)
			}
			w.Header().Set("Haeryong-Content-Digest", content.Hash)
			w.Header().Set("Haeryong-Payload-Digest", h.Binding.PayloadSHA256)
			// Path headers are percent-encoded exactly once, like the v1 file
			// handler: Go's header serialization would otherwise replace raw
			// CR/LF with spaces and corrupt exact page identity on the wire.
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
		http.Error(w, http.StatusText(writer.status), writer.status)
	}
}

// metadata answers a directory or symlink request with typed JSON metadata,
// never a filesystem listing outside the version.
func (h *Handler) metadata(w http.ResponseWriter, r *http.Request, delivery *render.DeliveryView, content render.ResolvedContent) {
	body, err := json.Marshal(map[string]any{"path": content.Path, "kind": content.Kind})
	if err != nil {
		http.Error(w, "metadata error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	if err := h.writeDeliveryResponse(w, r, delivery, http.StatusOK, body); err != nil {
		h.fail(w, r, err)
	}
}

// fail maps typed renderer conditions to honest plain responses; renderer
// origins never speak the management error registry.
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var typed *render.Error
	if errors.As(err, &typed) {
		switch typed.Reason {
		case render.ReasonTransientOwner:
			w.Header().Set("Retry-After", "1")
			http.Error(w, "owner check retryable", http.StatusServiceUnavailable)
			return
		case render.ReasonDeniedDelivery, render.ReasonClosedSession:
			http.Error(w, "delivery denied", http.StatusUnauthorized)
			return
		case "unresolved_link":
			http.Error(w, "unresolved link", http.StatusNotFound)
			return
		case "ambiguous_path", "invalid_path":
			http.Error(w, typed.Reason, http.StatusBadRequest)
			return
		}
	}
	if errors.Is(err, domain.ErrNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if errors.Is(err, domain.ErrPrecondition) {
		http.Error(w, "precondition failed", http.StatusPreconditionFailed)
		return
	}
	if errors.Is(err, domain.ErrContentIntegrity) {
		http.Error(w, "content integrity error", http.StatusServiceUnavailable)
		return
	}
	http.Error(w, "renderer error", http.StatusServiceUnavailable)
}

func contentMediaType(name string) string {
	if strings.EqualFold(path.Ext(name), ".html") || strings.EqualFold(path.Ext(name), ".htm") {
		return "text/html; charset=utf-8"
	}
	if media := mime.TypeByExtension(path.Ext(name)); media != "" {
		// Authored CSS/classic scripts keep browser encoding fallback.
		// Modules decode as UTF-8; our own loader stays explicitly UTF-8.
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
