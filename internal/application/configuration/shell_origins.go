package configuration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// ValidateReservedPort checks whether a loopback management port collides with
// the frozen local Companion port (9271) or frozen legacy fixture ports
// (9272..9273).
func ValidateReservedPort(port int) error {
	if port < 1024 || port > 65535 {
		return invalid("/network/listener/port", "port must be between 1024 and 65535")
	}
	if port == companionPort {
		return invalid("/network/listener/port", "port 9271 is permanently reserved for the frozen local Companion origin (http://127.0.0.1:9271); choose an alternate non-privileged port")
	}
	if origins.LegacyReserved(port) {
		return invalid("/network/listener/port", "port is permanently reserved as a historical renderer origin (9272-9273); choose an alternate non-privileged port")
	}
	return nil
}

// ValidatePortAgainstLedger checks a candidate loopback management port against
// permanent historical renderer reservations in origin-state/ledger.json.
func ValidatePortAgainstLedger(port int, records []origins.Record) error {
	if err := ValidateReservedPort(port); err != nil {
		return err
	}
	_, _, localAuth, ok := CanonicalOrigin(origins.Origin(port))
	if !ok {
		return invalid("/network/listener/port", "valid loopback listener port required")
	}
	for _, record := range records {
		if record.Port == port {
			return invalid("/network/listener/port", fmt.Sprintf("port %d is permanently reserved in origin-state/ledger.json as a historical renderer origin; recover or inspect origin-state/ledger.json or choose an unreserved alternate non-privileged port", port))
		}
		for _, endpoint := range record.ExternalOrigins {
			if _, _, authKey, ok := CanonicalOrigin(endpoint); ok && authKey == localAuth {
				return invalid("/network/listener/port", fmt.Sprintf("port %d is permanently reserved in origin-state/ledger.json as a historical renderer origin; recover or inspect origin-state/ledger.json or choose an unreserved alternate non-privileged port", port))
			}
		}
	}
	return nil
}

func shellAuthorities(value map[string]any, runtimeEndpoint string, records []origins.Record) error {
	network := value["network"].(map[string]any)
	listener := network["listener"].(map[string]any)
	localEndpoints := []string{origins.Origin(mustPort(listener["port"])), runtimeEndpoint}
	externalEndpoint, _ := network["external_base_url"].(string)
	reserved := map[string]bool{}
	localManaged := map[string]bool{}
	externalManaged := map[string]bool{}
	for _, endpoint := range localEndpoints {
		if _, _, authority, ok := CanonicalOrigin(endpoint); ok {
			localManaged[authority] = true
			reserved[authority] = true
		}
	}
	if externalEndpoint != "" {
		if _, _, authority, ok := CanonicalOrigin(externalEndpoint); ok {
			externalManaged[authority] = true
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
			_, _, authority, ok := CanonicalOrigin(endpoint)
			if !ok {
				continue
			}
			if localManaged[authority] {
				return invalid("/network/listener/port", fmt.Sprintf("port %d is permanently reserved in origin-state/ledger.json as a historical renderer origin; recover or inspect origin-state/ledger.json or choose an unreserved alternate non-privileged port", record.Port))
			}
			if externalManaged[authority] {
				return invalid("/network/external_base_url", "origin is permanently reserved in origin-state/ledger.json as a historical renderer origin; choose an unreserved alternate origin/port")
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

const originLedgerBindingResource = "origin_ledger_binding"

// OriginLedgerStatus summarizes the daemon's own host-side origin ledger and
// per-library origin_ledger_binding verification without disclosing host paths
// or ledger IDs.
type OriginLedgerStatus struct {
	Bound  bool   `json:"bound"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

func (s *Service) verifyOriginBindingTx(tx app.WriteTx) (bool, error) {
	if tx == nil {
		return false, nil
	}
	lib, err := tx.Library()
	if err != nil {
		return false, err
	}
	row, err := tx.ResourceRow(originLedgerBindingResource, lib.ID)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return true, err
	}
	if s.OriginBindingMatch != nil {
		if matchErr := s.OriginBindingMatch(row.Value); matchErr != nil {
			return true, invalidCause("/network/listener/port", "persisted origin_ledger_binding does not match origin-state/ledger.json; recover origin-state/ledger.json or select an unreserved alternate non-privileged port", matchErr)
		}
	}
	return true, nil
}

// InspectOriginLedgerTx evaluates the library's origin_ledger_binding and
// origin-state/ledger.json state inside a transaction for /api/v1/status.
func (s *Service) InspectOriginLedgerTx(tx app.WriteTx) OriginLedgerStatus {
	if s.OriginRecords == nil && s.OriginBindingMatch == nil {
		return OriginLedgerStatus{Bound: false, Status: "not_configured"}
	}
	bound, err := s.verifyOriginBindingTx(tx)
	if err != nil {
		return OriginLedgerStatus{Bound: bound, Status: "missing_or_mismatched", Reason: "origin_ledger_binding_mismatch"}
	}
	if s.OriginRecords != nil {
		if _, recErr := s.OriginRecords(); recErr != nil {
			return OriginLedgerStatus{Bound: bound, Status: "unreadable", Reason: "origin_ledger_unreadable"}
		}
	}
	if !bound {
		return OriginLedgerStatus{Bound: false, Status: "uninitialized"}
	}
	return OriginLedgerStatus{Bound: true, Status: "ok"}
}

// InspectOriginLedger evaluates the daemon host's origin_ledger_binding and
// origin-state/ledger.json status for GET /api/v1/status.
func (s *Service) InspectOriginLedger(ctx context.Context) OriginLedgerStatus {
	if s.OriginRecords == nil && s.OriginBindingMatch == nil {
		return OriginLedgerStatus{Bound: false, Status: "not_configured"}
	}
	if s.Store == nil {
		if s.OriginRecords != nil {
			if _, err := s.OriginRecords(); err != nil {
				return OriginLedgerStatus{Bound: false, Status: "unreadable", Reason: "origin_ledger_unreadable"}
			}
		}
		return OriginLedgerStatus{Bound: false, Status: "uninitialized"}
	}
	var out OriginLedgerStatus
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		out = s.InspectOriginLedgerTx(tx)
		return nil
	})
	if err != nil {
		return OriginLedgerStatus{Bound: false, Status: "unreadable", Reason: "origin_ledger_unreadable"}
	}
	return out
}

// ValidateStoredRuntimeOrigins verifies persisted origin_ledger_binding (if
// present in Store) plus runtime/configured port reservation against
// origin-state/ledger.json. A profile with a persisted origin_ledger_binding
// fails closed even on default port 9270 if the ledger/marker is missing or
// mismatched.
func (s *Service) ValidateStoredRuntimeOrigins(ctx context.Context, value map[string]any) error {
	if s.Store == nil {
		return s.ValidateRuntimeOrigins(value)
	}
	var hasBinding bool
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		var bindErr error
		hasBinding, bindErr = s.verifyOriginBindingTx(tx)
		return bindErr
	})
	if err != nil {
		return err
	}
	if hasBinding {
		return s.validateRuntimeOrigins(value, true, true)
	}
	return s.ValidateRuntimeOrigins(value)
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
	return s.validateRuntimeOriginChangeTx(nil, old, next)
}

func (s *Service) validateRuntimeOriginChangeTx(tx app.WriteTx, old, next map[string]any) error {
	before := old["network"].(map[string]any)
	after := next["network"].(map[string]any)
	changed := !slices.Equal(ShellOrigins(old), ShellOrigins(next)) ||
		!slices.Equal(RendererMappings(old), RendererMappings(next)) || networkPool(old) != networkPool(next) ||
		!reflect.DeepEqual(before["listener"], after["listener"]) ||
		before["remote_enabled"] != after["remote_enabled"] || before["external_base_url"] != after["external_base_url"]
	hasBinding, err := s.verifyOriginBindingTx(tx)
	if err != nil {
		return err
	}
	if hasBinding {
		return s.validateRuntimeOrigins(next, true, true)
	}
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
			field := "/network/listener/port"
			if len(ShellOrigins(value)) > 0 {
				if network, ok := value["network"].(map[string]any); ok {
					if listener, ok := network["listener"].(map[string]any); ok && mustPort(listener["port"]) == 9270 && network["remote_enabled"] != true && !s.ListenerOverride {
						field = "/shell_origins"
					}
				}
			}
			return invalidCause(field, "origin-state/ledger.json could not be verified ("+err.Error()+"); recover origin-state/ledger.json or select an unreserved alternate non-privileged port", err)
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
