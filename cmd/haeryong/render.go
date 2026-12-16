package main

import (
	"context"

	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/render"
	app "haeryong.local/haeryong/internal/application/storage"
)

// newRenderFacade wires the lazy single-port opaque-sandbox renderer
// subsystem. Single-port delivery serves /r/{token}/..., /rd/{token}/..., and
// /__haeryong/loader.js on the single configured listener without binding
// additional ports or mutating origin-state/ledger.json.
func newRenderFacade(store app.Store, core *appauth.Service, bytes query.Bytes, managementOrigin func() string, ended *render.PrincipalEnds) *render.Lazy {
	return render.NewLazyWithPrincipalEnds(func() (*render.Service, error) {
		options := render.Options{
			ManagementOrigin: managementOrigin,
		}
		return render.New(store, core, bytes, options)
	}, ended)
}

// Read discovery and configuration ownership without creating app state.
func configuredOriginRecords() ([]origins.Record, error) {
	base, err := renderStateBase()
	if err != nil {
		return nil, err
	}
	return origins.NewManager(base, origins.Faults{}).Records()
}

func configuredOriginRecordsCtx(ctx context.Context) ([]origins.Record, error) {
	if env := envFrom(ctx); env != nil && env.OriginRecords != nil {
		return env.OriginRecords()
	}
	return configuredOriginRecords()
}

func configuredOriginBindingMatch(value []byte) error {
	base, err := renderStateBase()
	if err != nil {
		return err
	}
	return origins.NewManager(base, origins.Faults{}).BindingMatch(value)
}

func configuredOriginBindingMatchCtx(ctx context.Context) func([]byte) error {
	if env := envFrom(ctx); env != nil && env.OriginBindingMatch != nil {
		return env.OriginBindingMatch
	}
	return configuredOriginBindingMatch
}
