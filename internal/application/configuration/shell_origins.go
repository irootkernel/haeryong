package configuration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/origins"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type ShellOrigin struct {
	Origin              string `json:"origin"`
	Scope               string `json:"scope"`
	ReaderRouteTemplate string `json:"reader_route_template"`
}

const companionPort = 9271

var routeSegment = regexp.MustCompile(`^[A-Za-z0-9._~!$&'()+,;=:@-]+$`)

func CanonicalShellOrigin(raw, scope string) (string, bool) {
	origin, _, _, ok := CanonicalOrigin(raw)
	if !ok || strings.ContainsAny(raw, ";'\x00") || strings.HasSuffix(raw, ":") {
		return "", false
	}
	u, _ := url.Parse(origin)
	host := u.Hostname()
	ip := net.ParseIP(host)
	if ip == nil && (!regexpHostname.MatchString(host) || numericHostEnd.MatchString(host)) {
		return "", false
	}
	switch scope {
	case "local":
		input, _ := url.Parse(raw)
		return origin, u.Scheme == "http" && host == "127.0.0.1" && input.Port() != ""
	case "remote":
		return origin, u.Scheme == "https" && host != "localhost" && !strings.HasSuffix(host, ".localhost") &&
			(ip == nil || !ip.IsLoopback() && !ip.IsUnspecified())
	}
	return "", false
}

var numericHostEnd = regexp.MustCompile(`(^|\.)([0-9]+|0x[0-9a-f]*)$`)

var regexpHostname = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)

func validReaderRoute(route string) bool {
	if !strings.HasPrefix(route, "/") {
		return false
	}
	version, document := 0, 0
	for _, part := range strings.Split(route[1:], "/") {
		switch part {
		case "{version_id}":
			version++
		case "{document_id}":
			document++
		default:
			if part == "." || part == ".." || !routeSegment.MatchString(part) {
				return false
			}
		}
	}
	return version == 1 && document <= 1
}

func ShellOrigins(value map[string]any) []ShellOrigin {
	items, _ := value["shell_origins"].([]any)
	out := make([]ShellOrigin, 0, len(items))
	for _, raw := range items {
		item := raw.(map[string]any)
		scope := item["scope"].(string)
		origin, _ := CanonicalShellOrigin(item["origin"].(string), scope)
		out = append(out, ShellOrigin{origin, scope, item["reader_route_template"].(string)})
	}
	slices.SortFunc(out, func(a, b ShellOrigin) int { return strings.Compare(a.Origin, b.Origin) })
	return out
}

func (s ShellOrigin) ReaderURL(document, version string) string {
	return s.Origin + strings.NewReplacer("{document_id}", url.PathEscape(document), "{version_id}", url.PathEscape(version)).Replace(s.ReaderRouteTemplate)
}

func shellAuthorities(value map[string]any, runtimeEndpoint string, records []origins.Record) error {
	network := value["network"].(map[string]any)
	listener := network["listener"].(map[string]any)
	management := []string{origins.Origin(mustPort(listener["port"])), runtimeEndpoint}
	if external, ok := network["external_base_url"].(string); ok {
		management = append(management, external)
	}
	reserved := map[string]bool{}
	managed := map[string]bool{}
	for _, endpoint := range management {
		if _, _, authority, ok := CanonicalOrigin(endpoint); ok {
			managed[authority] = true
			reserved[authority] = true
		}
	}
	base, count := RendererPool(value)
	for _, mapping := range RendererMappings(value) {
		for _, endpoint := range []string{mapping.Origin, mapping.Upstream} {
			_, _, authority, _ := CanonicalOrigin(endpoint)
			reserved[authority] = true
		}
	}
	for _, record := range records {
		for _, endpoint := range append([]string{origins.Origin(record.Port)}, record.ExternalOrigins...) {
			_, _, authority, _ := CanonicalOrigin(endpoint)
			if managed[authority] {
				return invalid("/network", "management endpoint conflicts with permanent renderer ownership")
			}
			reserved[authority] = true
		}
	}
	seen := map[string]bool{}
	items, _ := value["shell_origins"].([]any)
	for _, raw := range items {
		item := raw.(map[string]any)
		origin, ok := CanonicalShellOrigin(item["origin"].(string), item["scope"].(string))
		if !ok || !validReaderRoute(item["reader_route_template"].(string)) {
			return invalid("/shell_origins", "exact scoped origin and absolute Reader route template required")
		}
		_, _, authority, _ := CanonicalOrigin(origin)
		host, port, _ := net.SplitHostPort(authority)
		n, _ := strconv.Atoi(port)
		if reserved[authority] || seen[authority] || host == "127.0.0.1" &&
			(n == companionPort || origins.LegacyReserved(n) || n >= base && n < base+count) {
			return invalid("/shell_origins", "shell origin conflicts with another endpoint or permanent renderer ownership")
		}
		seen[authority] = true
	}
	return nil
}

func mustPort(value any) int {
	port, _ := integerValue(value, "/network/listener/port")
	return port
}

func (s *Service) ValidateRuntimeOrigins(value map[string]any) error {
	base, count := RendererPool(value)
	network, _ := value["network"].(map[string]any)
	listenerPort := 9270
	remoteEnabled := false
	if network != nil {
		remoteEnabled = network["remote_enabled"] == true
		if listener, ok := network["listener"].(map[string]any); ok {
			listenerPort = mustPort(listener["port"])
		}
	}
	effectivePort := listenerPort
	overrideActive := s.ListenerOverride
	if s.RuntimeEndpoint != "" {
		if _, _, authority, ok := CanonicalOrigin(s.RuntimeEndpoint); ok {
			if host, portText, err := net.SplitHostPort(authority); err == nil && host == "127.0.0.1" {
				if n, err := strconv.Atoi(portText); err == nil {
					effectivePort = n
					if n == companionPort || origins.LegacyReserved(n) {
						return invalid("/network/listener/port", "runtime listener port must not use reserved Companion or legacy renderer ports 9271-9273")
					}
				} else {
					overrideActive = true
				}
			} else {
				overrideActive = true
			}
		} else {
			overrideActive = true
		}
	}
	required := len(ShellOrigins(value)) != 0 || len(RendererMappings(value)) != 0 ||
		base != DefaultRendererPoolBase || count != DefaultRendererPoolCount ||
		listenerPort != 9270 || effectivePort != 9270 || overrideActive || remoteEnabled
	return s.validateRuntimeOrigins(value, true, required)
}

func (s *Service) validateRuntimeOriginChange(old, next map[string]any) error {
	before := old["network"].(map[string]any)
	after := next["network"].(map[string]any)
	changed := !slices.Equal(ShellOrigins(old), ShellOrigins(next)) ||
		!slices.Equal(RendererMappings(old), RendererMappings(next)) || networkPool(old) != networkPool(next) ||
		!reflect.DeepEqual(before["listener"], after["listener"]) ||
		before["remote_enabled"] != after["remote_enabled"] || before["external_base_url"] != after["external_base_url"]
	return s.validateRuntimeOrigins(next, changed, changed)
}

func (s *Service) validateRuntimeOrigins(value map[string]any, readLedger, requireLedger bool) error {
	if err := s.validateEffectiveEndpoint(value); err != nil {
		return err
	}
	var records []origins.Record
	if readLedger && s.OriginRecords != nil {
		var err error
		records, err = s.OriginRecords()
		if err != nil && requireLedger {
			return err
		}
	}
	return shellAuthorities(value, s.RuntimeEndpoint, records)
}

const shellOriginResource = "shell_origin_generation"

// ShellOriginGeneration is the last invalidation fence for this canonical
// origin. A registration that has never been removed or changed starts at zero.
func ShellOriginGeneration(tx app.WriteTx, origin string) (int64, error) {
	row, err := tx.ResourceRow(shellOriginResource, origin)
	if errors.Is(err, domain.ErrNotFound) {
		return 0, nil
	}
	return row.Revision, err
}

// AdvanceShellOriginGenerations runs in the configuration commit transaction.
// The revision remains after removal so re-registering the same shell cannot
// revive deliveries admitted before the removal.
func AdvanceShellOriginGenerations(tx app.WriteTx, before, after []ShellOrigin) error {
	current := make(map[string]ShellOrigin, len(after))
	for _, entry := range after {
		current[entry.Origin] = entry
	}
	for _, entry := range before {
		if current[entry.Origin] == entry {
			continue
		}
		generation, err := ShellOriginGeneration(tx, entry.Origin)
		if err != nil {
			return err
		}
		row := domain.Resource{Kind: shellOriginResource, ID: entry.Origin, Value: []byte("{}")}
		if _, err := tx.MutateResource(row, generation, "resource.invalidated"); err != nil {
			return err
		}
	}
	return nil
}

// GuardRegistryReceipt uses the stored plan's original impact, including
// after successful commit when the live value already equals the plan.
func GuardRegistryReceipt(tx app.WriteTx, receipt domain.Receipt) error {
	const prefix = "/api/v1/configuration/plans"
	target := receipt.Original.Target
	var id string
	switch {
	case target == prefix && receipt.Response != nil:
		var result struct {
			ID string `json:"plan_id"`
		}
		if err := json.Unmarshal(receipt.Response.Body, &result); err != nil {
			return err
		}
		id = result.ID
	case strings.HasPrefix(target, prefix+"/") && strings.HasSuffix(target, "/commit"):
		id = strings.TrimSuffix(strings.TrimPrefix(target, prefix+"/"), "/commit")
	}
	if id == "" {
		return nil
	}
	plan, err := tx.ConfigurationPlan(id)
	if err != nil {
		return err
	}
	return guardRegistryPlan(plan)
}

func guardRegistryPlan(plan domain.ConfigurationPlan) error {
	var impact map[string]json.RawMessage
	if err := json.Unmarshal(plan.Impact, &impact); err != nil {
		return err
	}
	if len(impact["shell_origins"]) != 0 {
		return domain.ErrDenied
	}
	return nil
}

type registryPlanAuthority struct{ app.Authority }

func (a registryPlanAuthority) AuthorizeWrite(ctx context.Context, tx app.WriteTx, request domain.Request) error {
	if err := a.Authority.AuthorizeWrite(ctx, tx, request); err != nil {
		return err
	}
	if !auth.RestrictedConfigurationIngress(ctx) {
		return nil
	}
	receipt, err := tx.Receipt(request.Key)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return GuardRegistryReceipt(tx, receipt)
}

func normalizeShellOrigins(value map[string]any) error {
	if _, exists := value["shell_origins"]; !exists {
		return nil
	}
	normalized := ShellOrigins(value)
	for i, shell := range normalized {
		// Preserve explicit registration of the default local port.
		if shell.Origin == "http://127.0.0.1" {
			normalized[i].Origin += ":80"
		}
	}
	var wire []any
	dec := json.NewDecoder(bytes.NewReader(encoded(normalized)))
	if err := dec.Decode(&wire); err != nil {
		return err
	}
	value["shell_origins"] = wire
	return nil
}
