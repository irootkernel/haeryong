// Package requestmeta carries server-assigned HTTP request metadata, outermost
// request_id allocation, and scrubbed non-sensitive host rejection logging.
package requestmeta

import (
	"context"
	"io"
	"net/http"
	"sync"
)

const RequestIDHeader = "Haeryong-Request-Id"

type requestIDKey struct{}
type diagKey struct{}

type diagState struct {
	mu         sync.Mutex
	reason     string
	ingress    string
	replayedID string
}

// SyncLogWriter serializes concurrent JSON log writes across multiple HTTP
// listeners (TCP product, localcontrol, and cockpit Unix socket) sharing one
// destination writer.
type SyncLogWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func NewSyncLogWriter(w io.Writer) io.Writer {
	if w == nil {
		return nil
	}
	if existing, ok := w.(*SyncLogWriter); ok {
		return existing
	}
	return &SyncLogWriter{w: w}
}

func (s *SyncLogWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

func WithID(r *http.Request, id string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id))
}

func ExistingID(r *http.Request) (string, bool) {
	if r == nil {
		return "", false
	}
	id, ok := r.Context().Value(requestIDKey{}).(string)
	return id, ok && id != ""
}

func ID(r *http.Request, fallback func() string) string {
	if id, ok := ExistingID(r); ok {
		return id
	}
	return fallback()
}

// withDiag attaches diagState if absent and returns owned=true ONLY for the
// outermost Middleware call so nested middlewares never double-log a request.
func withDiag(r *http.Request) (*http.Request, *diagState, bool) {
	if state, ok := r.Context().Value(diagKey{}).(*diagState); ok && state != nil {
		return r, state, false
	}
	state := &diagState{}
	return r.WithContext(context.WithValue(r.Context(), diagKey{}, state)), state, true
}

// SetReason records a closed non-sensitive reason_code token for the current
// request's scrubbed host rejection log.
func SetReason(r *http.Request, reason string) {
	if r == nil || !isAllowedReasonCode(reason) {
		return
	}
	if state, ok := r.Context().Value(diagKey{}).(*diagState); ok && state != nil {
		state.mu.Lock()
		state.reason = reason
		state.mu.Unlock()
	}
}

// SetIngress records the classified ingress ("local", "remote", or "cockpit")
// for the current request's scrubbed host rejection log.
func SetIngress(r *http.Request, ingress string) {
	if r == nil || (ingress != "local" && ingress != "remote" && ingress != "cockpit") {
		return
	}
	if state, ok := r.Context().Value(diagKey{}).(*diagState); ok && state != nil {
		state.mu.Lock()
		state.ingress = ingress
		state.mu.Unlock()
	}
}

// MarkReplayed records that the current HTTP rejection is an explicit F8
// stored-error replay carrying a canonical server-generated stored request_id.
func MarkReplayed(r *http.Request, storedRequestID string) {
	if r == nil || !isCanonicalServerRequestID(storedRequestID) {
		return
	}
	if state, ok := r.Context().Value(diagKey{}).(*diagState); ok && state != nil {
		state.mu.Lock()
		state.replayedID = storedRequestID
		state.mu.Unlock()
	}
}
