package render

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/origins"
	app "haeryong.local/haeryong/internal/application/storage"
)

type OriginBinding struct {
	VersionID string `json:"version_id"`
	Origin    string `json:"origin"`
}

type ContentOriginBindings struct {
	Local    []string        `json:"local"`
	Upstream []OriginBinding `json:"upstream"`
	Remote   []OriginBinding `json:"remote"`
}

func EmptyContentOriginBindings() ContentOriginBindings {
	return ContentOriginBindings{Local: []string{}, Upstream: []OriginBinding{}, Remote: []OriginBinding{}}
}

// ContentOrigins projects the single-port content delivery origin for
// aquarium.describe/v1 without constructing the lazy renderer, binding
// renderer_pool ports, or requiring origin-state/ledger.json.
func ContentOrigins(ctx context.Context, store app.Store, _ func() ([]origins.Record, error), management string) ([]string, ContentOriginBindings, error) {
	bindings := EmptyContentOriginBindings()
	err := store.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		value, err := appconfig.Decode(bytes.NewReader(cfg.Value), "json")
		if err != nil {
			return err
		}
		localOrigin := management
		if localOrigin == "" {
			if network, ok := value["network"].(map[string]any); ok {
				if listener, ok := network["listener"].(map[string]any); ok {
					localOrigin = "http://" + fmt.Sprint(listener["bind"]) + ":" + fmt.Sprint(listener["port"])
				}
			}
		}
		if canonical, _, _, ok := appconfig.CanonicalOrigin(localOrigin); ok {
			bindings.Local = append(bindings.Local, canonical)
		}
		return nil
	})
	slices.Sort(bindings.Local)
	bindings.Local = slices.Compact(bindings.Local)
	all := append([]string{}, bindings.Local...)
	slices.Sort(all)
	return slices.Compact(all), bindings, err
}
