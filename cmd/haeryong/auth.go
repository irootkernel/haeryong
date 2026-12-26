package main

import (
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
	// Headless local-only management listener: accepts ONLY the exact bound
	// loopback Host/Origin. External gateway exposure is owned exclusively by Gul.
	policy := httpauth.Policy{Hosts: []string{u.Host}, Origins: []string{local}}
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

func bootstrapCommand(_ context.Context, opt options, _ func(any) error, _ io.Reader) error {
	if len(opt.command) >= 2 && (opt.command[1] == "pairings" || opt.command[1] == "approve" || opt.command[1] == "reject") {
		return invalid("Browser Connect pairing is retired in EPIC-015; use `haeryong auth connect` for headless local-control CLI authentication")
	}
	return invalid("use auth connect [new], auth sessions list|revoke <session-id>, or auth grant create|show|revoke")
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
