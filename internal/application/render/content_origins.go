package render

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"

	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/origins"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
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

// ContentOrigins projects the current configuration and atomically published
// ledger without constructing the lazy renderer or opening a listener.
func ContentOrigins(ctx context.Context, store app.Store, records func() ([]origins.Record, error), management string) ([]string, ContentOriginBindings, error) {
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
		lib, err := tx.Library()
		if err != nil {
			return err
		}
		if records == nil {
			return nil
		}
		rows, err := records()
		if err != nil {
			return err
		}
		pool, excluded, err := currentPool(cfg.Value)
		if err != nil {
			return err
		}
		taken := map[int]origins.Record{}
		for _, row := range rows {
			taken[row.Port] = row
		}
		_, _, managementHost, _ := appconfig.CanonicalOrigin(management)
		for port := pool.BasePort; port < pool.BasePort+pool.Count; port++ {
			origin := origins.Origin(port)
			_, _, host, _ := appconfig.CanonicalOrigin(origin)
			if _, reserved := taken[port]; !reserved && !excluded(port) && !origins.LegacyReserved(port) && host != managementHost {
				bindings.Local = append(bindings.Local, origin)
			}
		}
		for _, row := range rows {
			if row.State != origins.StateActive || row.LibraryID != lib.ID {
				continue
			}
			v, err := visibleVersion(tx, row.VersionID)
			if errors.Is(err, domain.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if row.ContentSetID == v.ContentSetID && row.PayloadSHA256 == v.PayloadSHA {
				bindings.Local = append(bindings.Local, origins.Origin(row.Port))
			}
		}
		for _, mapping := range appconfig.RendererMappings(value) {
			if _, err := visibleVersion(tx, mapping.VersionID); err != nil {
				if errors.Is(err, domain.ErrNotFound) {
					continue
				}
				return err
			}
			origin, _, _, _ := appconfig.CanonicalOrigin(mapping.Origin)
			upstream, _, host, _ := appconfig.CanonicalOrigin(mapping.Upstream)
			_, port, _ := net.SplitHostPort(host)
			number, _ := strconv.Atoi(port)
			if host == managementHost || !origins.MappingAvailable(rows, lib.ID, mapping.VersionID, number, origin) {
				continue
			}
			bindings.Upstream = append(bindings.Upstream, OriginBinding{mapping.VersionID, upstream})
			bindings.Remote = append(bindings.Remote, OriginBinding{mapping.VersionID, origin})
		}
		return nil
	})
	slices.Sort(bindings.Local)
	bindings.Local = slices.Compact(bindings.Local)
	byVersion := func(a, b OriginBinding) int { return strings.Compare(a.VersionID, b.VersionID) }
	slices.SortFunc(bindings.Upstream, byVersion)
	slices.SortFunc(bindings.Remote, byVersion)
	all := append([]string{}, bindings.Local...)
	for _, pair := range append(slices.Clone(bindings.Upstream), bindings.Remote...) {
		all = append(all, pair.Origin)
	}
	slices.Sort(all)
	return slices.Compact(all), bindings, err
}

// Keep the last announced record in the existing resource/outbox transaction.
// A retry after interrupted publication announces a durable ledger change once.
func publishContentOrigin(tx app.WriteTx, record origins.Record) error {
	const kind = "renderer_origin_binding"
	serialized, err := json.Marshal(record)
	if err != nil {
		return err
	}
	// Only the announcement identity belongs in the library. Immutable
	// ownership metadata remains in its permanent ledger.
	raw := []byte(strconv.Quote(hashOf(string(serialized))))
	previous, err := tx.ResourceRow(kind, record.VersionID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	if bytes.Equal(raw, previous.Value) {
		return nil
	}
	_, err = tx.MutateResource(domain.Resource{Kind: kind, ID: record.VersionID, Value: raw}, previous.Revision, "resource.invalidated")
	return err
}
