package localcontrol

import (
	"context"
	"crypto/hmac"
	"encoding/hex"
	"encoding/json"
	"haeryong.local/haeryong/internal/contextrefs"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/domain"
)

const authoringPath = "/local/v1/authoring"

type authoringHandler interface {
	Request(ctx context.Context, token, key, checkout string, req importer.AuthoringRequest) (domain.Response, error)
	ValidateSelection(ctx context.Context, token string, req importer.AuthoringRequest) error
}

// InvocationCheckout is populated by the trusted CLI from its own process CWD,
// never accepted by browser/product generation admission.
type AuthoringInvocation struct {
	Request            importer.AuthoringRequest `json:"request"`
	InvocationCheckout string                    `json:"invocation_checkout"`
	Generation         json.RawMessage           `json:"generation,omitempty"`
}

func (h *HTTP) authoring(w http.ResponseWriter, r *http.Request, p service.Profile, id service.Identity) {
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	if r.Header.Get("Forwarded") != "" || r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Forwarded-Host") != "" || r.Header.Get("X-Forwarded-Proto") != "" {
		w.WriteHeader(403)
		return
	}
	peer, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil || net.ParseIP(peer) == nil || !net.ParseIP(peer).IsLoopback() {
		w.WriteHeader(403)
		return
	}
	nonce := r.Header.Get("X-Haeryong-Nonce")
	decoded, e := hex.DecodeString(nonce)
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	key := r.Header.Get("Idempotency-Key")
	if e != nil || len(decoded) != 32 || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || len(r.Header.Values("Authorization")) != 1 || len(r.Header.Values("X-Haeryong-Nonce")) != 1 || len(r.Header.Values("X-Haeryong-Proof")) != 1 || len(r.Header.Values("Idempotency-Key")) != 1 {
		w.WriteHeader(401)
		return
	}
	respond := func(response domain.Response) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Haeryong-Proof", workflowResponseProof(p, nonce, response.Status, response.Body))
		w.WriteHeader(response.Status)
		_, _ = w.Write(response.Body)
	}
	actor, e := h.Auth.Authenticate(r.Context(), token)
	if e != nil {
		respond(workflowFailure(e))
		return
	}
	if actor.Scope.Kind != "owner" {
		respond(workflowFailure(domain.ErrDenied))
		return
	}
	// Complete local capture/install is context-cancellable, not a fixed five-
	// second content-size/deadline gate. Header/identity handshakes stay bounded.
	control := http.NewResponseController(w)
	if e = control.SetReadDeadline(time.Time{}); e != nil {
		respond(workflowFailure(domain.ErrReconciliation))
		return
	}
	if e = control.SetWriteDeadline(time.Time{}); e != nil {
		respond(workflowFailure(domain.ErrReconciliation))
		return
	}
	body, e := io.ReadAll(r.Body)
	if e != nil {
		respond(workflowFailure(domain.ErrInvalidTarget))
		return
	}
	if !hmac.Equal([]byte(r.Header.Get("X-Haeryong-Proof")), []byte(workflowRequestProof(p, id, nonce, r.Method, r.URL.Path, key, token, body))) {
		w.WriteHeader(401)
		return
	}
	var in AuthoringInvocation
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&in) != nil || decoder.Decode(new(any)) != io.EOF {
		respond(workflowFailure(domain.ErrInvalidTarget))
		return
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil {
		respond(workflowFailure(domain.ErrInvalidTarget))
		return
	}
	_, _, hasRefs, refsErr := contextrefs.SplitObject(fields["request"])
	if refsErr != nil || hasRefs && in.Request.Action != "submit" {
		respond(workflowFailure(domain.ErrInvalidTarget))
		return
	}
	var authz authoringHandler = h.authoringHandler
	if authz == nil {
		authz = h.Authoring
	}
	var response domain.Response
	if in.Request.Action == "generate" {
		if h.AuthoringGenerate == nil {
			e = domain.ErrFeatureNotReady
		} else if e = authz.ValidateSelection(r.Context(), token, in.Request); e == nil {
			response, e = h.AuthoringGenerate(r.Context(), token, key, in)
		}
	} else {
		response, e = authz.Request(r.Context(), token, key, in.InvocationCheckout, in.Request)
	}
	if e != nil {
		response = workflowFailure(e)
	}
	respond(response)
}

// AuthoringCall is the named trusted-local-launcher path disclosure exception.
// Existing verified profile access, owner authentication, instance/body proofs,
// no proxy and no redirect policies all apply.
func AuthoringCall(ctx context.Context, p service.Profile, id service.Identity, owner, key string, in AuthoringInvocation) (json.RawMessage, error) {
	body, e := json.Marshal(in)
	if e != nil {
		return nil, e
	}
	if in.Request.Action == "generate" {
		return workflowCallTimeout(ctx, p, id, owner, "POST", authoringPath, key, body, 0, http.StatusAccepted)
	}
	return workflowCallTimeout(ctx, p, id, owner, "POST", authoringPath, key, body, 0)
}
