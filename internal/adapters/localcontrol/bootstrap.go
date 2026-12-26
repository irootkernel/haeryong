package localcontrol

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	sec "haeryong.local/haeryong/internal/security/session"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"haeryong.local/haeryong/internal/adapters/http/requestmeta"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/domain"
)

const (
	pairingsPath      = "/local/v1/pairings"
	ownerSessionsPath = "/local/v1/owner-sessions"
)

// Dedicated HMAC domains bind every headless CLI owner-session request and
// response field to the exact profile, library, daemon instance, key and body.
func ownerSessionRequestProof(p service.Profile, id service.Identity, nonce, method, path, key string, body []byte) string {
	digest := sha256.Sum256(body)
	return signature(p.ControlKey, "cli-session-request-v1", nonce, []byte(method+"\n"+path+"\n"+id.InstanceID+"\n"+p.ProfileID+"\n"+p.LibraryID+"\n"+key+"\n"+hex.EncodeToString(digest[:])))
}

func ownerSessionResponseProof(p service.Profile, nonce string, status int, body []byte) string {
	return signature(p.ControlKey, "cli-session-response-v1", nonce, append([]byte(strconv.Itoa(status)+"\n"), body...))
}

func (h *HTTP) mountBootstrap(mux *http.ServeMux, p service.Profile, id service.Identity) {
	retiredPairing := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":{"code":"NOT_FOUND","message":"browser pairing retired; use local-control owner-sessions"}}`)
	}
	mux.HandleFunc(pairingsPath, retiredPairing)
	mux.HandleFunc(pairingsPath+"/", retiredPairing)
	mux.HandleFunc(ownerSessionsPath, func(w http.ResponseWriter, r *http.Request) { h.issueOwnerSession(w, r, p, id) })
}

func (h *HTTP) issueOwnerSession(w http.ResponseWriter, r *http.Request, p service.Profile, id service.Identity) {
	if reason := forbiddenLoopbackHeaderReason(r.Header); reason != "" {
		requestmeta.SetReason(r, reason)
		w.WriteHeader(http.StatusForbidden)
		return
	}
	peer, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil || net.ParseIP(peer) == nil || !net.ParseIP(peer).IsLoopback() {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 16385))
	if err != nil || len(body) > 16384 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	nonce := r.Header.Get("X-Haeryong-Nonce")
	key := r.Header.Get("Idempotency-Key")
	decoded, e := hex.DecodeString(nonce)
	if e != nil || len(decoded) != 32 || len(r.Header.Values("X-Haeryong-Nonce")) != 1 || len(r.Header.Values("X-Haeryong-Proof")) != 1 || len(r.Header.Values("Idempotency-Key")) > 1 || !hmac.Equal([]byte(r.Header.Get("X-Haeryong-Proof")), []byte(ownerSessionRequestProof(p, id, nonce, r.Method, r.URL.Path, key, body))) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	writeSigned := func(status int, payload []byte) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Haeryong-Proof", ownerSessionResponseProof(p, nonce, status, payload))
		w.WriteHeader(status)
		_, _ = w.Write(payload)
	}
	var req domain.LocalOwnerSessionRequest
	if err := decodeOwnerSessionRequest(body, &req); err != nil {
		payload, _ := json.Marshal(map[string]any{"error": map[string]string{"code": "INVALID_REQUEST", "message": "invalid local owner-session request"}})
		writeSigned(http.StatusBadRequest, payload)
		return
	}
	if req.Origin != id.Endpoint {
		payload, _ := json.Marshal(map[string]any{"error": map[string]string{"code": "ORIGIN_REJECTED", "message": "local owner-session origin must match daemon loopback endpoint"}})
		writeSigned(http.StatusForbidden, payload)
		return
	}
	req.OperationID = key
	result, err := h.Auth.IssueLocalOwnerSession(r.Context(), req)
	if err != nil {
		status := http.StatusServiceUnavailable
		code := "SERVICE_RECOVERING"
		switch {
		case errors.Is(err, sec.ErrMissing):
			status = http.StatusPreconditionRequired
			code = "PRECONDITION_REQUIRED"
		case errors.Is(err, sec.ErrInvalid):
			status = http.StatusBadRequest
			code = "INVALID_REQUEST"
		case errors.Is(err, domain.ErrConflict):
			status = http.StatusConflict
			code = "OPERATION_CONFLICT"
		case errors.Is(err, domain.ErrReconciliation):
			status = http.StatusConflict
			code = "OPERATION_RECONCILIATION_REQUIRED"
		case errors.Is(err, domain.ErrDenied):
			status = http.StatusForbidden
			code = "FORBIDDEN"
		}
		payload, _ := json.Marshal(map[string]any{"error": map[string]string{"code": code, "message": "local owner-session request not accepted"}})
		writeSigned(status, payload)
		return
	}
	writeSigned(result.Status, result.Body)
}

func decodeOwnerSessionRequest(body []byte, out *domain.LocalOwnerSessionRequest) error {
	fields := map[string]json.RawMessage{}
	decoder := json.NewDecoder(bytes.NewReader(body))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return sec.ErrInvalid
	}
	for decoder.More() {
		k, err := decoder.Token()
		if err != nil {
			return sec.ErrInvalid
		}
		name, ok := k.(string)
		if !ok || fields[name] != nil {
			return sec.ErrInvalid
		}
		var value json.RawMessage
		if decoder.Decode(&value) != nil || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return sec.ErrInvalid
		}
		fields[name] = value
	}
	if _, err := decoder.Token(); err != nil {
		return sec.ErrInvalid
	}
	if _, err := decoder.Token(); err != io.EOF {
		return sec.ErrInvalid
	}
	if len(fields) != 2 || fields["device_label"] == nil || fields["origin"] == nil {
		return sec.ErrInvalid
	}
	if err := json.Unmarshal(body, out); err != nil || out.DeviceLabel == "" || out.Origin == "" {
		return sec.ErrInvalid
	}
	return nil
}

// IssueOwnerSession issues a revocable cli_local owner session over HMAC-signed
// loopback local control without any browser pairing protocol.
func IssueOwnerSession(ctx context.Context, p service.Profile, id service.Identity, operationID, deviceLabel string) (domain.LocalOwnerSessionResult, error) {
	if _, err := Verify(ctx, p, id); err != nil {
		return domain.LocalOwnerSessionResult{}, err
	}
	u, err := endpointURL(id.Endpoint)
	if err != nil {
		return domain.LocalOwnerSessionResult{}, err
	}
	body, err := json.Marshal(map[string]string{
		"device_label": deviceLabel,
		"origin":       id.Endpoint,
	})
	if err != nil {
		return domain.LocalOwnerSessionResult{}, err
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return domain.LocalOwnerSessionResult{}, err
	}
	nonce := hex.EncodeToString(b)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String()+ownerSessionsPath, bytes.NewReader(body))
	if err != nil {
		return domain.LocalOwnerSessionResult{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Haeryong-Nonce", nonce)
	if operationID != "" {
		request.Header.Set("Idempotency-Key", operationID)
	}
	request.Header.Set("X-Haeryong-Proof", ownerSessionRequestProof(p, id, nonce, http.MethodPost, ownerSessionsPath, operationID, body))
	transport := &http.Transport{Proxy: nil, DialContext: dialContextFor(ctx)}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return domain.LocalOwnerSessionResult{}, err
	}
	defer response.Body.Close()
	result, err := io.ReadAll(io.LimitReader(response.Body, 16385))
	if err != nil {
		return domain.LocalOwnerSessionResult{}, err
	}
	if len(result) > 16384 || len(response.Header.Values("X-Haeryong-Proof")) != 1 || !hmac.Equal([]byte(response.Header.Get("X-Haeryong-Proof")), []byte(ownerSessionResponseProof(p, nonce, response.StatusCode, result))) {
		return domain.LocalOwnerSessionResult{}, errors.New("local owner-session response not verified")
	}
	if response.StatusCode != http.StatusCreated && response.StatusCode != http.StatusOK {
		var failure struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(result, &failure)
		return domain.LocalOwnerSessionResult{}, &BootstrapError{Status: response.StatusCode, Code: failure.Error.Code}
	}
	var out domain.LocalOwnerSessionResult
	if err := json.Unmarshal(result, &out); err != nil {
		return domain.LocalOwnerSessionResult{}, err
	}
	return out, nil
}

type BootstrapError struct {
	Status int
	Code   string
}

func (e *BootstrapError) Error() string { return "local bootstrap request failed: " + e.Code }

func bootstrapResponseProof(key, nonce string, status int, body []byte) string {
	return signature(key, "bootstrap-response", nonce, append([]byte(strconv.Itoa(status)+"\n"), body...))
}
