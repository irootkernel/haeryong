package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"

	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httprenderer "haeryong.local/haeryong/internal/adapters/http/renderer"
	"haeryong.local/haeryong/internal/adapters/http/requestmeta"
	httpv1 "haeryong.local/haeryong/internal/adapters/http/v1"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	appauth "haeryong.local/haeryong/internal/application/auth"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/render"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/domain"
)

func productHandler(core *appauth.Service, local string, configuration []byte, protected ...http.Handler) (http.Handler, error) {
	return productHandlerWithLog(core, local, configuration, nil, protected...)
}

func productHandlerWithLog(core *appauth.Service, local string, configuration []byte, logSink io.Writer, protected ...http.Handler) (http.Handler, error) {
	var c struct {
		Network struct {
			RemoteEnabled bool     `json:"remote_enabled"`
			External      *string  `json:"external_base_url"`
			Allowed       []string `json:"allowed_origins"`
		} `json:"network"`
	}
	if err := json.Unmarshal(configuration, &c); err != nil {
		return nil, err
	}
	var value map[string]any
	if err := json.Unmarshal(configuration, &value); err != nil {
		return nil, err
	}
	u, err := url.Parse(local)
	if err != nil {
		return nil, err
	}
	_, localCanonicalHost, localAuth, localOK := appconfig.CanonicalOrigin(local)
	mappings := appconfig.RendererMappings(value)
	for _, mapping := range mappings {
		_, originCanonicalHost, originAuth, originOK := appconfig.CanonicalOrigin(mapping.Origin)
		if (originOK && localOK && (originAuth == localAuth || originCanonicalHost == localCanonicalHost)) || (!originOK && func() bool {
			originURL, err := url.Parse(mapping.Origin)
			return err == nil && originURL.Host == u.Host
		}()) {
			return nil, errors.New("configured renderer mapping origin host must differ from the actual local management listener host")
		}
		_, upstreamCanonicalHost, upstreamAuth, upstreamOK := appconfig.CanonicalOrigin(mapping.Upstream)
		if (upstreamOK && localOK && (upstreamAuth == localAuth || upstreamCanonicalHost == localCanonicalHost)) || (!upstreamOK && func() bool {
			upstreamURL, err := url.Parse(mapping.Upstream)
			return err == nil && upstreamURL.Host == u.Host
		}()) {
			return nil, errors.New("configured renderer mapping upstream must differ from the actual local management listener host")
		}
	}
	policy := httpauth.Policy{Hosts: []string{u.Host}, Origins: []string{local}}
	// Explicit daemon --port selects its actual local origin. Remote trust remains
	// an exact configured HTTPS endpoint, never inferred from forwarded headers.
	if c.Network.RemoteEnabled {
		if c.Network.External == nil {
			return nil, errors.New("remote endpoint configuration missing")
		}
		remote, err := url.Parse(*c.Network.External)
		if err != nil || remote.Scheme != "https" || remote.Host == "" || remote.User != nil || remote.Path != "" || remote.RawQuery != "" || remote.Fragment != "" {
			return nil, errors.New("invalid configured private HTTPS origin")
		}
		remoteCanonicalOrigin, remoteCanonicalHost, remoteAuth, remoteOK := appconfig.CanonicalOrigin(*c.Network.External)
		if !remoteOK {
			return nil, errors.New("invalid configured private HTTPS origin")
		}
		allowed := false
		for _, origin := range c.Network.Allowed {
			if origin == *c.Network.External {
				allowed = true
				break
			}
			if normAllowed, _, _, ok := appconfig.CanonicalOrigin(origin); ok && normAllowed == remoteCanonicalOrigin {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, errors.New("private HTTPS endpoint is not an allowed origin")
		}
		policy.Hosts = append(policy.Hosts, remoteCanonicalHost)
		policy.Origins = append(policy.Origins, remoteCanonicalOrigin)
		if remote.Host == u.Host || (localOK && (remoteAuth == localAuth || remoteCanonicalHost == localCanonicalHost)) {
			// The request Host header carries no scheme, so an external URL
			// differing only by scheme from the actual local endpoint cannot
			// be distinguished on the wire. Serving such a tuple would let
			// ordinary local callers be classified as remote ingress, so
			// construction fails visibly instead (including startup from an
			// externally modified persisted configuration).
			return nil, errors.New("configured external base URL host must differ from the actual local management listener host")
		}
		for _, mapping := range mappings {
			_, originCanonicalHost, originAuth, originOK := appconfig.CanonicalOrigin(mapping.Origin)
			if (originOK && (originAuth == remoteAuth || originCanonicalHost == remoteCanonicalHost)) || (!originOK && func() bool {
				originURL, err := url.Parse(mapping.Origin)
				return err == nil && originURL.Host == remote.Host
			}()) {
				return nil, errors.New("configured renderer mapping origin host must differ from the external management host")
			}
			if appconfig.PrivateRendererMappingReason(*c.Network.External, mapping, local) == "" {
				policy.RendererOrigins = append(policy.RendererOrigins, mapping.Origin)
			}
		}
	}
	var next http.Handler
	if len(protected) > 0 {
		next = protected[0]
	}
	authHandler, err := httpauth.New(core, policy, next)
	if err != nil {
		return nil, err
	}
	var inner http.Handler = authHandler
	if facade := extractRenderFacade(next); facade != nil {
		localHosts := []string{u.Host}
		hosts := append([]string(nil), policy.Hosts...)
		if localOK && localCanonicalHost != "" {
			localHosts = append(localHosts, localCanonicalHost)
			hosts = append(hosts, localCanonicalHost)
		}
		if c.Network.RemoteEnabled && c.Network.External != nil {
			if _, remoteCanonicalHost, _, ok := appconfig.CanonicalOrigin(*c.Network.External); ok && remoteCanonicalHost != "" {
				hosts = append(hosts, remoteCanonicalHost)
			}
		}
		content := &httprenderer.Handler{
			Render:           facade,
			AllowedHosts:     func() []string { return hosts },
			LocalHosts:       func() []string { return localHosts },
			PublicReaderBase: func() string { return local },
		}
		inner = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !appauth.IsCockpit(r.Context()) && content.Handles(r) {
				content.ServeHTTP(w, r)
				return
			}
			authHandler.ServeHTTP(w, r)
		})
	}
	return requestmeta.Middleware(requestmeta.MiddlewareOptions{Log: logSink}, inner), nil
}

func extractRenderFacade(next http.Handler) *render.Lazy {
	switch h := next.(type) {
	case *httpv1.Handler:
		return h.Render
	case productRoutes:
		for _, item := range h {
			if facade := extractRenderFacade(item); facade != nil {
				return facade
			}
		}
	}
	return nil
}

// configuredExternalOrigin extracts the trusted external HTTPS origin from a
// persisted configuration value for runtime ingress classification; it
// returns the empty string when remote ingress is disabled. The same value
// productHandler validates is the single source of the external endpoint.
func configuredExternalOrigin(configuration []byte) string {
	var c struct {
		Network struct {
			RemoteEnabled bool    `json:"remote_enabled"`
			External      *string `json:"external_base_url"`
		} `json:"network"`
	}
	if json.Unmarshal(configuration, &c) != nil || !c.Network.RemoteEnabled || c.Network.External == nil {
		return ""
	}
	return *c.Network.External
}

func bootstrapCommand(ctx context.Context, opt options, emit func(any) error, input io.Reader) error {
	if opt.endpoint != "" {
		return invalid("local bootstrap uses verified profile discovery")
	}
	p, err := loadProfileCtx(ctx, opt.selection)
	if err != nil {
		return err
	}
	id, err := readDiscoveryCtx(ctx, p)
	if err != nil {
		return err
	}
	if len(opt.command) == 2 && opt.command[1] == "pairings" {
		rows, err := bootstrapPairingsCtx(ctx, p, id)
		if err != nil {
			return err
		}
		return emit(rows)
	}
	if len(opt.command) != 3 || (opt.command[1] != "approve" && opt.command[1] != "reject") {
		return invalid("use auth pairings, or auth approve/reject <pairing_id> with exact JSON intent on stdin")
	}
	body, err := io.ReadAll(io.LimitReader(input, 16385))
	if err != nil {
		return err
	}
	if len(body) > 16384 {
		return invalid("bootstrap control envelope too large")
	}
	var v struct {
		Code        string `json:"code"`
		Origin      string `json:"origin"`
		ETag        string `json:"etag"`
		OperationID string `json:"operation_id"`
	}
	// The stdin intent is a small strict control envelope, not authored content.
	scan := json.NewDecoder(bytes.NewReader(body))
	token, e := scan.Token()
	if e != nil || token != json.Delim('{') {
		return invalid("bootstrap intent must be an object")
	}
	seen := map[string]bool{}
	for scan.More() {
		token, e := scan.Token()
		if e != nil {
			return invalid("invalid bootstrap intent")
		}
		key, ok := token.(string)
		if !ok || seen[key] {
			return invalid("duplicate bootstrap field")
		}
		seen[key] = true
		var raw json.RawMessage
		if scan.Decode(&raw) != nil || bytes.Equal(raw, []byte("null")) {
			return invalid("invalid bootstrap field")
		}
	}
	if _, e := scan.Token(); e != nil || len(seen) != 4 {
		return invalid("exact bootstrap fields required")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&v) != nil || v.Code == "" || v.Origin == "" || v.ETag == "" || v.OperationID == "" {
		return invalid("exact code, origin, etag and operation_id are required on stdin")
	}
	if decoder.Decode(new(any)) != io.EOF {
		return invalid("one bootstrap intent required")
	}
	out, err := bootstrapDecisionCtx(ctx, p, id, domain.PairingDecision{ID: opt.command[2], Action: opt.command[1], Code: v.Code, Origin: v.Origin, ETag: v.ETag, OperationID: v.OperationID})
	if err != nil {
		var failure *localcontrol.BootstrapError
		if errors.As(err, &failure) {
			if failure.Status == 400 {
				return commandError{2, err}
			}
			if failure.Status == 409 || failure.Status == 412 || failure.Status == 428 {
				return commandError{4, err}
			}
		}
		return err
	}
	return emit(out)
}

func configureCockpit(endpoint *localcontrol.HTTP, core *appauth.Service, configuration *appconfig.Service, queries *query.Service, renderer *render.Lazy, logSinks ...io.Writer) {
	var logSink io.Writer
	if len(logSinks) > 0 {
		logSink = logSinks[0]
	}
	if configuration.OriginRecords == nil {
		configuration.OriginRecords = configuredOriginRecords
	}
	if configuration.OriginBindingMatch == nil {
		configuration.OriginBindingMatch = configuredOriginBindingMatch
	}
	core.GuardConfigurationReceipt = appconfig.GuardRegistryReceipt
	core.GuardRenderReceipt = renderer.GuardReceipt
	endpoint.Cockpit = func(p service.Profile, id service.Identity, product http.Handler) (http.Handler, error) {
		configuration.Cockpit = func() domain.CockpitStatus { return endpoint.CockpitStatus(p) }
		cockpitHandler, err := httpauth.NewCockpit(core, product, id.InstanceID, binaryVersion, func() map[string]bool {
			features := queries.Features()
			if !renderer.Unavailable() {
				features["html_js_v1"], features["multi_page_loader"], features["renderer"] = true, true, true
			}
			return features
		}, func(ctx context.Context) ([]string, render.ContentOriginBindings, error) {
			return render.ContentOrigins(ctx, configuration.Store, configuration.OriginRecords, configuration.RuntimeEndpoint)
		})
		if err != nil {
			return nil, err
		}
		return requestmeta.Middleware(requestmeta.MiddlewareOptions{
			Log:     logSink,
			Ingress: func(*http.Request) string { return "cockpit" },
		}, cockpitHandler), nil
	}
}
