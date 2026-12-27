// Package localcontrol adapts the service lifecycle to protected loopback HTTP.
// This is OS-user local control, not browser pairing or product API authority.
package localcontrol

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"haeryong.local/haeryong/internal/adapters/cockpit"
	"haeryong.local/haeryong/internal/adapters/http/requestmeta"
	appauth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/recovery"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/domain"
)

const livePath = "/health/live"
const identityPath = "/local/v1/identity"
const stopPath = "/local/v1/stop"
const managerMCPToolPath = "/local/v1/manager/mcp-tool"

// HTTP implements service.Endpoint. Its lifetime is independent of any desktop.
type HTTP struct {
	Authoring         *importer.Authoring
	AuthoringGenerate func(context.Context, string, string, AuthoringInvocation) (domain.Response, error)
	ManagerMCPTool    func(context.Context, domain.ManagerCredentialFile, string, string, json.RawMessage) (int, []byte, error)
	Auth              *appauth.Service
	Copies            *recovery.Service
	Product           func(string) (http.Handler, error)
	Cockpit           func(service.Profile, service.Identity, http.Handler) (http.Handler, error)
	socket            *cockpit.Endpoint
	// BeforeDrain ends accepted application work before waiting for handlers.
	BeforeDrain func()
	// Listen overrides net.Listen for in-memory transport tests; defaults to net.Listen.
	Listen func(network, address string) (net.Listener, error)
	// ListenCockpit overrides cockpit.Listen for in-memory tests; defaults to cockpit.Listen.
	ListenCockpit func(ctx context.Context, profile string) (*cockpit.Listener, error)
	// Log receives scrubbed non-sensitive JSON rejection logs when configured.
	Log              io.Writer
	authoringHandler authoringHandler
	server           *http.Server
	listener         net.Listener
	done             chan error
	cancelRequests   context.CancelFunc
	requestMu        sync.Mutex
	closing          bool
	active           sync.WaitGroup
}

func signature(key, domain, nonce string, body []byte) string {
	bytes, _ := hex.DecodeString(key) // Profile loading validates the key once.
	mac := hmac.New(sha256.New, bytes)
	mac.Write([]byte(domain))
	mac.Write([]byte{0})
	mac.Write([]byte(nonce))
	mac.Write([]byte{0})
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// forbiddenLoopbackHeaderReason returns a non-empty rejection reason whenever a
// local-control request carries any Origin, Haeryong-Companion-Origin,
// Forwarded, or X-Forwarded-* header key (even with an empty value, and
// regardless of header-name casing).
func forbiddenLoopbackHeaderReason(h http.Header) string {
	hasOrigin := false
	hasCompanionOrigin := false
	hasForwarded := false
	for name := range h {
		lower := strings.ToLower(name)
		if lower == "origin" {
			hasOrigin = true
		} else if lower == "haeryong-companion-origin" {
			hasCompanionOrigin = true
		} else if lower == "forwarded" || strings.HasPrefix(lower, "x-forwarded-") {
			hasForwarded = true
		}
	}
	if hasOrigin {
		return "origin_rejected"
	}
	if hasCompanionOrigin {
		return "companion_origin_rejected"
	}
	if hasForwarded {
		return "forwarded_header_rejected"
	}
	return ""
}

func requestProof(key, nonce, method, path, instance string) string {
	return signature(key, "request", nonce, []byte(method+"\n"+path+"\n"+instance))
}

func (h *HTTP) Start(ctx context.Context, p service.Profile, id service.Identity, port int, stop func()) (service.Identity, error) {
	listen := h.Listen
	if listen == nil {
		listen = net.Listen
	}
	listener, err := listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return id, fmt.Errorf("configured listener unavailable (no fallback): %w", err)
	}
	id.Endpoint = "http://" + listener.Addr().String()
	id.ControlReady = true
	mux := http.NewServeMux()
	mux.HandleFunc(livePath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"live":true}`+"\n")
	})
	respond := func(w http.ResponseWriter, r *http.Request, method string, after func()) {
		if r.Method != method {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		nonce := r.Header.Get("X-Haeryong-Nonce")
		decoded, err := hex.DecodeString(nonce)
		if err != nil || len(decoded) != 32 || !hmac.Equal([]byte(r.Header.Get("X-Haeryong-Proof")), []byte(requestProof(p.ControlKey, nonce, r.Method, r.URL.Path, id.InstanceID))) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		// The instance is in every request proof. Captured requests from a previous
		// daemon cannot stop a restarted daemon. Stop is idempotent within an instance.
		body, err := json.Marshal(id)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Haeryong-Proof", signature(p.ControlKey, "response", nonce, body))
		w.Write(body)
		if after != nil {
			after()
		}
	}
	mux.HandleFunc(identityPath, func(w http.ResponseWriter, r *http.Request) { respond(w, r, http.MethodGet, nil) })
	mux.HandleFunc(stopPath, func(w http.ResponseWriter, r *http.Request) { respond(w, r, http.MethodPost, stop) })
	if id.Storage.Ready && h.Auth != nil {
		h.mountBootstrap(mux, p, id)
		if h.Authoring != nil || h.authoringHandler != nil {
			if h.Authoring != nil {
				h.Authoring.Profile = p
				h.Authoring.Instance = id.InstanceID
			}
			mux.HandleFunc(authoringPath, func(w http.ResponseWriter, r *http.Request) { h.authoring(w, r, p, id) })
		}
		mux.HandleFunc(workflowGrantsPath, func(w http.ResponseWriter, r *http.Request) { h.workflowGrant(w, r, p, id) })
		mux.HandleFunc(workflowGrantsPath+"/", func(w http.ResponseWriter, r *http.Request) { h.workflowGrant(w, r, p, id) })
		if h.Copies != nil {
			mux.HandleFunc(copiesPath, func(w http.ResponseWriter, r *http.Request) { h.copyRequest(w, r, p, id) })
		}
		mux.HandleFunc(managerMCPToolPath, func(w http.ResponseWriter, r *http.Request) {
			if err := http.NewResponseController(w).SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = io.WriteString(w, `{"error":{"code":"INTERNAL_ERROR","message":"write deadline error"}}`)
				return
			}
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if h.ManagerMCPTool == nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, `{"error":{"code":"FEATURE_NOT_READY","message":"manager mcp relay unavailable"}}`)
				return
			}
			var req struct {
				Credential domain.ManagerCredentialFile `json:"credential"`
				AttemptID  string                       `json:"attempt_id"`
				ToolName   string                       `json:"tool_name"`
				Arguments  json.RawMessage              `json:"arguments"`
			}
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024*1024))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&req); err != nil || req.ToolName == "" || !domain.ValidManagerAttemptID(req.AttemptID) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"code":"INVALID_REQUEST","message":"invalid manager mcp relay payload"}}`)
				return
			}
			status, body, err := h.ManagerMCPTool(r.Context(), req.Credential, req.AttemptID, req.ToolName, req.Arguments)
			w.Header().Set("Content-Type", "application/json")
			if err != nil {
				if status < 400 {
					status = http.StatusUnauthorized
				}
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"error":{"code":"FORBIDDEN","message":"unauthorized"}}`)
				return
			}
			if status == 0 {
				status = http.StatusOK
			}
			w.WriteHeader(status)
			_, _ = w.Write(body)
		})
	}
	var product http.Handler
	if id.Storage.Ready && h.Product != nil {
		product, err = h.Product(id.Endpoint)
		if err != nil {
			listener.Close()
			return id, err
		}
	}
	expectedHost := listener.Addr().String()
	track := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.requestMu.Lock()
			if h.closing {
				h.requestMu.Unlock()
				requestmeta.SetReason(r, "service_closing")
				w.WriteHeader(503)
				return
			}
			h.active.Add(1)
			h.requestMu.Unlock()
			defer h.active.Done()
			next.ServeHTTP(w, r)
		})
	}
	handler := requestmeta.Middleware(requestmeta.MiddlewareOptions{Log: h.Log}, track(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		// Control is not a browser API. Reject browser origins and alternate Host
		// values even if they can reach loopback; no proxy/forwarded trust exists.
		if product != nil && !strings.HasPrefix(r.URL.Path, "/local/v1") && r.URL.Path != livePath {
			// Product verification can outlast the bounded control response. File
			// delivery and event streams renew their own socket-write deadlines;
			// request cancellation still interrupts product work.
			if err := http.NewResponseController(w).SetWriteDeadline(time.Time{}); err != nil {
				requestmeta.SetReason(r, "deadline_unavailable")
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			product.ServeHTTP(w, r)
			return
		}
		if reason := forbiddenLoopbackHeaderReason(r.Header); reason != "" {
			requestmeta.SetReason(r, reason)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Host != expectedHost {
			requestmeta.SetReason(r, "host_rejected")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})))
	requests, cancelRequests := context.WithCancel(ctx)
	h.done = make(chan error, 2)
	if id.Storage.Ready && h.Cockpit != nil {
		socketHandler, err := h.Cockpit(p, id, product)
		if err == nil {
			listenCockpit := h.ListenCockpit
			if listenCockpit == nil {
				listenCockpit = cockpit.Listen
			}
			var socket *cockpit.Listener
			socket, err = listenCockpit(requests, p.DataDir)
			if err == nil {
				cockpitEdge := requestmeta.Middleware(requestmeta.MiddlewareOptions{
					Log:     h.Log,
					Ingress: func(*http.Request) string { return "cockpit" },
				}, track(socketHandler))
				h.socket = cockpit.NewEndpoint(requests, socket, cockpitEdge)
				h.socket.Start(h.done)
			}
		}
		if err != nil {
			cancelRequests()
			return id, errors.Join(err, listener.Close())
		}
	}
	h.cancelRequests = cancelRequests
	h.listener = listener
	h.server = &http.Server{Handler: handler, BaseContext: func(net.Listener) context.Context { return requests }, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second}
	go func() {
		err := h.server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		h.done <- err
	}()
	return id, nil
}

func (h *HTTP) CockpitStatus(p service.Profile) domain.CockpitStatus {
	if h.socket != nil {
		return h.socket.Status()
	}
	return domain.CockpitStatus{Path: cockpit.Path(p.DataDir), State: "unavailable"}
}

func (h *HTTP) Done() <-chan error { return h.done }
func (h *HTTP) Close(ctx context.Context) error {
	h.requestMu.Lock()
	h.closing = true
	h.requestMu.Unlock()
	if h.BeforeDrain != nil {
		h.BeforeDrain()
	}
	if h.cancelRequests != nil {
		h.cancelRequests()
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := h.server.Shutdown(ctx)
	if err != nil {
		err = errors.Join(err, h.server.Close())
	}
	if h.socket != nil {
		err = errors.Join(err, h.socket.Shutdown(ctx))
	}
	h.active.Wait()
	if h.socket != nil {
		err = errors.Join(err, h.socket.Release())
	}
	return err
}

func endpointURL(endpoint string) (*url.URL, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1024 || port > 65535 || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || strings.Contains(u.Host, "%") {
		return nil, errors.New("local endpoint must be an exact http://127.0.0.1:<port> origin")
	}
	return u, nil
}

// Verify authenticates the server's challenge response, then compares all
// identities with protected local discovery. The shared secret is never sent to
// a listener, redirect target, HTTP proxy, argv, log or public health response.
func Verify(ctx context.Context, p service.Profile, expected service.Identity) (service.Identity, error) {
	return call(ctx, p, expected, http.MethodGet, identityPath)
}
func Stop(ctx context.Context, p service.Profile, expected service.Identity) error {
	if _, err := Verify(ctx, p, expected); err != nil {
		return err
	}
	_, err := call(ctx, p, expected, http.MethodPost, stopPath)
	return err
}

type dialContextKey struct{}

// WithDialContext attaches a custom DialContext function to ctx for in-memory
// localcontrol client calls in tests without opening real OS sockets.
func WithDialContext(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error)) context.Context {
	return context.WithValue(ctx, dialContextKey{}, dial)
}

func dialContextFor(ctx context.Context) func(context.Context, string, string) (net.Conn, error) {
	if dial, ok := ctx.Value(dialContextKey{}).(func(context.Context, string, string) (net.Conn, error)); ok && dial != nil {
		return dial
	}
	return (&net.Dialer{Timeout: 3 * time.Second}).DialContext
}

func call(ctx context.Context, p service.Profile, expected service.Identity, method, path string) (service.Identity, error) {
	u, err := endpointURL(expected.Endpoint)
	if err != nil {
		return service.Identity{}, err
	}
	nonceBytes := make([]byte, 32)
	if _, err := rand.Read(nonceBytes); err != nil {
		return service.Identity{}, err
	}
	nonce := hex.EncodeToString(nonceBytes)
	req, err := http.NewRequestWithContext(ctx, method, u.String()+path, nil)
	if err != nil {
		return service.Identity{}, err
	}
	req.Header.Set("X-Haeryong-Nonce", nonce)
	req.Header.Set("X-Haeryong-Proof", requestProof(p.ControlKey, nonce, method, path, expected.InstanceID))
	transport := &http.Transport{Proxy: nil, DialContext: dialContextFor(ctx)}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		return service.Identity{}, fmt.Errorf("local service unavailable: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return service.Identity{}, fmt.Errorf("local identity not verified: HTTP %d", response.StatusCode)
	}
	// Local-control responses have a finite protocol envelope, not content limits.
	body, err := io.ReadAll(io.LimitReader(response.Body, 16385))
	if err != nil {
		return service.Identity{}, err
	}
	if len(body) > 16384 || !hmac.Equal([]byte(response.Header.Get("X-Haeryong-Proof")), []byte(signature(p.ControlKey, "response", nonce, body))) {
		return service.Identity{}, errors.New("local server proof invalid; identity not verified")
	}
	var actual service.Identity
	if err := json.Unmarshal(body, &actual); err != nil {
		return actual, err
	}
	if actual != expected || actual.LibraryID != p.LibraryID || actual.ProfileID != p.ProfileID || actual.API != service.APIVersion || !actual.ControlReady {
		return service.Identity{}, errors.New("local library/profile/API/instance identity mismatch")
	}
	return actual, nil
}
