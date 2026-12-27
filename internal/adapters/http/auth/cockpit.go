package auth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"haeryong.local/haeryong/internal/contextrefs"
	"io"
	"net/http"
	"sort"
	"strings"

	"haeryong.local/haeryong/internal/adapters/cockpit"
	"haeryong.local/haeryong/internal/adapters/http/requestmeta"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/render"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/security/session"
	"haeryong.local/haeryong/tests/contracts"
)

type manifestOperation struct {
	ID, Method, Path, Class string
	Remote                  bool `json:"remote"`
}

type cockpitManifest map[string][]manifestOperation

func loadCockpitManifest() (cockpitManifest, error) {
	var manifest struct {
		Operations []manifestOperation
	}
	if err := json.Unmarshal([]byte(contracts.OperationManifest), &manifest); err != nil {
		return nil, err
	}
	out := make(cockpitManifest)
	for _, op := range manifest.Operations {
		if strings.HasPrefix(op.Path, "/api/v1/") && op.Class != "local_only" && op.Path != "/api/v1/session" {
			out[op.Method] = append(out[op.Method], op)
		}
	}
	return out, nil
}

func (m cockpitManifest) match(method, path string) (manifestOperation, bool) {
	parts := strings.Split(path, "/")
	for _, op := range m[method] {
		template := strings.Split(op.Path, "/")
		if len(parts) != len(template) {
			continue
		}
		match := true
		for i, segment := range template {
			if segment != parts[i] && !(strings.HasPrefix(segment, "{") && parts[i] != "") {
				match = false
				break
			}
		}
		if match {
			return op, true
		}
	}
	return manifestOperation{}, false
}

// NewCockpit mounts the same product stack after the verified socket edge.
// Initialize the application's narrow ceiling before either listener serves.
func NewCockpit(core *appauth.Service, product http.Handler, instance, version string, features func() map[string]bool, projectOrigins ...func(context.Context) ([]string, render.ContentOriginBindings, error)) (http.Handler, error) {
	manifest, err := loadCockpitManifest()
	if err != nil {
		return nil, err
	}
	core.CockpitInstance = instance
	core.CockpitAllows = func(method, path string) bool {
		_, ok := manifest.match(method, path)
		return ok
	}
	core.CockpitAllowsRemote = func(method, path string) bool {
		op, ok := manifest.match(method, path)
		return ok && op.Remote
	}
	schemaDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(contracts.Schema)))
	describe := func(ctx context.Context) (string, error) {
		capabilities := []string{}
		if features != nil {
			for key, enabled := range features() {
				if enabled {
					capabilities = append(capabilities, "features."+key)
				}
			}
		}
		sort.Strings(capabilities)
		origins, bindings := []string{}, render.EmptyContentOriginBindings()
		if len(projectOrigins) != 0 {
			var err error
			origins, bindings, err = projectOrigins[0](ctx)
			if err != nil {
				return "", err
			}
		}
		body, _ := json.Marshal(map[string]any{
			"schema": "aquarium.describe/v1", "tool": "haeryong", "tool_version": version,
			"instance_id": instance, "peer_check": "uid", "manifest": cockpit.ManifestPath,
			"api": []map[string]string{{"base": "/api/v1", "contract": "json-schema-2020-12",
				"digest": schemaDigest, "envelope": "haeryong.v1"}},
			"native_ref_forms": []string{"aq:haeryong:document:<uuid>", "aq:haeryong:version:<uuid>", "aq:haeryong:job:<uuid>", "aq:haeryong:draft:<uuid>", "aq:haeryong:question:<uuid>"},
			"events":           []map[string]string{{"mode": "sse", "scope": "tool", "path": "/api/v1/events", "resync_event": "resync.required"}},
			"required_headers": []string{}, "capabilities": capabilities, "content_origins": origins, "content_origin_bindings": bindings,
		})
		return string(body), nil
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		requestmeta.SetIngress(r, "cockpit")
		id, ok := requestmeta.ExistingID(r)
		if !ok {
			var err error
			id, err = service.NewID()
			if err != nil {
				fail(w, r, session.ErrUnavailable)
				return
			}
			r = requestmeta.WithID(r, id)
		}
		w.Header().Set(requestmeta.RequestIDHeader, id)
		if r.Host != "localhost" {
			requestmeta.SetReason(r, "host_rejected")
			fail(w, r, session.ErrOrigin)
			return
		}
		for _, rawOrigin := range r.Header.Values("Origin") {
			if strings.EqualFold(strings.TrimSpace(rawOrigin), "null") {
				requestmeta.SetReason(r, "null_origin_rejected")
				fail(w, r, session.ErrOrigin)
				return
			}
		}
		if len(r.Header.Values("Haeryong-Companion-Origin")) != 0 {
			requestmeta.SetReason(r, "companion_origin_rejected")
			fail(w, r, domain.ErrDenied)
			return
		}

		path := r.URL.EscapedPath()
		op, allowed := manifest.match(r.Method, path)
		name := "unrouted"
		var discovery func(context.Context) (string, error)
		if r.Method == http.MethodGet {
			switch path {
			case cockpit.DescribePath:
				name, discovery = "aquarium-describe", describe
			case cockpit.ManifestPath:
				name, discovery = "aquarium-operations", func(context.Context) (string, error) { return contracts.OperationManifest, nil }
			}
		}
		if allowed {
			name = op.ID
		}
		audit := parseClientContext(r.Header)
		audit.RequestID, audit.OperationName, audit.Method = id, name, r.Method
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
			http.MethodDelete, http.MethodOptions, http.MethodTrace, http.MethodConnect:
		default:
			audit.Method = "OTHER"
		}
		ctx, err := core.AdmitCockpit(r.Context(), audit)
		if err != nil {
			fail(w, r, session.ErrUnavailable)
			return
		}
		refs, err := contextrefs.ParseHeader(r.Header.Values(contextrefs.Header))
		if err != nil {
			fail(w, r, session.ErrInvalid)
			return
		}
		ctx = contextrefs.WithHeader(ctx, refs)
		if discovery == nil {
			origin, err := cockpitDeclaredOrigin(r.Header.Values("Aquarium-Origin"))
			if err != nil {
				fail(w, r, err)
				return
			}
			if !allowed {
				fail(w, r, domain.ErrDenied)
				return
			}
			if origin == "remote" {
				if !op.Remote {
					fail(w, r, domain.ErrDenied)
					return
				}
				ctx = appauth.WithCockpitRemote(ctx)
			}
		}
		ctx, err = appauth.ValidatePassiveRead(ctx, r.Method, r.Header.Values("Haeryong-Passive-Read"))
		alias := r.Header.Values("Aquarium-Passive-Read")
		if err == nil && len(alias) != 0 {
			ctx, err = appauth.ValidatePassiveRead(ctx, r.Method, alias)
			if err == nil && op.Class != "read" {
				err = session.ErrInvalid
			}
		}
		if err != nil {
			fail(w, r, err)
			return
		}
		if discovery != nil {
			body, err := discovery(ctx)
			if err != nil {
				fail(w, r, session.ErrUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body)
			return
		}
		product.ServeHTTP(w, r.WithContext(ctx))
	}), nil
}

// cockpitDeclaredOrigin strictly validates the single-valued Aquarium-Origin
// header on non-discovery cockpit routes: absent defaults to "local", one value
// must be literal "local" or "remote", and repeated or malformed values fail
// with 400 INVALID_REQUEST before remote policy or downstream dispatch.
func cockpitDeclaredOrigin(values []string) (string, error) {
	if len(values) == 0 {
		return "local", nil
	}
	if len(values) != 1 || (values[0] != "local" && values[0] != "remote") {
		return "", session.ErrInvalid
	}
	return values[0], nil
}
