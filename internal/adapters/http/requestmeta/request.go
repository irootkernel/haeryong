// Package requestmeta carries server-assigned HTTP request metadata.
package requestmeta

import (
	"context"
	"net/http"
)

const RequestIDHeader = "Haeryong-Request-Id"

type requestIDKey struct{}

func WithID(r *http.Request, id string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id))
}

func ID(r *http.Request, fallback func() string) string {
	if id, ok := r.Context().Value(requestIDKey{}).(string); ok {
		return id
	}
	return fallback()
}
