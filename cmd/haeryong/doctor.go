package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"haeryong.local/haeryong/internal/adapters/client"
	config "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/origins"
)

type doctorMapping struct {
	config.RendererMapping
	Configured bool `json:"configured"`
	Supported  bool `json:"supported"`
	Deprecated bool `json:"deprecated"`
	Reason     any  `json:"reason"`
}

type doctorState struct {
	Status string `json:"status"` // "pass" | "fail" | "not_tested"
	OK     *bool  `json:"ok"`
	Reason string `json:"reason,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type doctorBoundState struct {
	Status            string `json:"status"`
	OK                *bool  `json:"ok"`
	Endpoint          string `json:"endpoint,omitempty"`
	MatchesConfigured bool   `json:"matches_configured"`
	Reason            string `json:"reason,omitempty"`
	Detail            string `json:"detail,omitempty"`
}

type doctorLocalDeliveryState struct {
	Status           string `json:"status"`
	OK               *bool  `json:"ok"`
	HealthLive       bool   `json:"health_live"`
	AuthenticatedAPI bool   `json:"authenticated_api"`
	RendererReady    bool   `json:"renderer_ready"`
	Reason           string `json:"reason,omitempty"`
	Detail           string `json:"detail,omitempty"`
}

type doctorStates struct {
	Configured    doctorState              `json:"configured"`
	Bound         doctorBoundState         `json:"bound"`
	LocalDelivery doctorLocalDeliveryState `json:"local_delivery"`
	NotTested     []string                 `json:"not_tested"`
}

type doctorAnomaly struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Field    string `json:"field,omitempty"`
	Reason   string `json:"reason"`
	Guidance string `json:"guidance"`
}

type doctorEndpoints struct {
	DeliveryMode            string            `json:"delivery_mode"`
	ConnectedEndpoint       string            `json:"connected_endpoint"`
	ConfiguredLocalEndpoint string            `json:"configured_local_endpoint"`
	RuntimeLocalEndpoint    string            `json:"runtime_local_endpoint"`
	EphemeralOverride       bool              `json:"ephemeral_override"`
	States                  doctorStates      `json:"states"`
	Anomalies               []doctorAnomaly   `json:"anomalies"`
	LegacyDeprecatedKeys    []string          `json:"legacy_deprecated_keys"`
	MigrationNotices        []map[string]any  `json:"migration_notices,omitempty"`
	RendererMappings        []doctorMapping   `json:"renderer_mappings"`
	Reachability            map[string]string `json:"reachability"`
	LocalRecovery           map[string]string `json:"local_recovery"`
}

type doctorProbeInput struct {
	HealthLiveChecked bool
	HealthLiveOK      bool
	AuthenticatedAPI  bool
	Features          map[string]bool
	OriginRecords     []origins.Record
	OriginRecordsErr  error
	OriginRecordsRead bool
}

func boolPtr(v bool) *bool { return &v }

func isLoopbackOriginURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" {
		return false
	}
	host := u.Hostname()
	return host == "127.0.0.1" || host == "::1" || strings.EqualFold(host, "localhost")
}

func endpointChecks(connected string, status map[string]json.RawMessage, view config.View) (doctorEndpoints, error) {
	return endpointChecksWithProbes(connected, status, view, doctorProbeInput{})
}

func endpointChecksWithProbes(connected string, status map[string]json.RawMessage, view config.View, probe doctorProbeInput) (doctorEndpoints, error) {
	var revision int64
	if e := json.Unmarshal(status["config_revision"], &revision); e != nil {
		return doctorEndpoints{}, fmt.Errorf("invalid status configuration revision: %w", e)
	}
	if revision != view.ConfigRevision {
		return doctorEndpoints{}, commandError{4, fmt.Errorf("configuration changed during endpoint checks; retry doctor")}
	}
	var listener struct {
		Endpoint          string                     `json:"endpoint"`
		EphemeralOverride bool                       `json:"ephemeral_override"`
		OriginLedger      *config.OriginLedgerStatus `json:"origin_ledger"`
		MigrationNotices  []map[string]any           `json:"migration_notices"`
	}
	if e := json.Unmarshal(status["listener"], &listener); e != nil {
		return doctorEndpoints{}, fmt.Errorf("invalid status listener: %w", e)
	}
	value, e := config.Decode(bytes.NewReader(view.Value), "json")
	if e != nil {
		return doctorEndpoints{}, e
	}
	network := value["network"].(map[string]any)
	configured := network["listener"].(map[string]any)
	configuredPortStr := fmt.Sprint(configured["port"])
	configuredPort, _ := strconv.Atoi(configuredPortStr)
	local := "http://" + configured["bind"].(string) + ":" + configuredPortStr

	effectivePort := configuredPort
	if runtimePort, ok := config.EffectiveOriginPort(listener.Endpoint); ok {
		effectivePort = runtimePort
	}
	if effectivePort == 0 {
		effectivePort = 9270
	}

	anomalies := []doctorAnomaly{}
	legacyKeys := []string{}
	notTestedSet := map[string]bool{}

	// 1. Configured state: valid headless config + daemon origin_ledger_binding + unreserved ports/origins.
	cfgState := doctorState{Status: "pass", OK: boolPtr(true)}
	if err := config.Validate(value); err != nil {
		cfgState = doctorState{Status: "fail", OK: boolPtr(false), Reason: "invalid_configuration", Detail: err.Error()}
	} else if listener.OriginLedger != nil && (listener.OriginLedger.Status == "missing_or_mismatched" || listener.OriginLedger.Status == "unreadable") {
		reason := listener.OriginLedger.Reason
		if reason == "" {
			reason = "origin_ledger_unreadable"
		}
		cfgState = doctorState{
			Status: "fail",
			OK:     boolPtr(false),
			Reason: reason,
			Detail: "daemon origin_ledger_binding or origin-state/ledger.json could not be verified; recover origin-state/ledger.json or select an unreserved alternate non-privileged port",
		}
		anomalies = append(anomalies, doctorAnomaly{
			Code:     reason,
			Severity: "error",
			Field:    "/network/listener/port",
			Reason:   "daemon persisted origin_ledger_binding missing, corrupt, or mismatched with origin-state/ledger.json",
			Guidance: "Recover the original origin-state/ledger.json on the daemon host or select an unreserved alternate non-privileged port.",
		})
	} else if probe.OriginRecordsRead {
		if probe.OriginRecordsErr != nil {
			cfgState = doctorState{
				Status: "fail",
				OK:     boolPtr(false),
				Reason: "origin_ledger_unreadable",
				Detail: "origin-state/ledger.json could not be verified; recover origin-state/ledger.json or select an unreserved alternate non-privileged port",
			}
			anomalies = append(anomalies, doctorAnomaly{
				Code:     "origin_ledger_unreadable",
				Severity: "error",
				Field:    "/network/listener/port",
				Reason:   "origin-state/ledger.json missing, corrupt, or mismatched",
				Guidance: "Recover origin-state/ledger.json or select an unreserved alternate non-privileged port before changing listener endpoints.",
			})
		} else {
			portsToCheck := []int{effectivePort}
			if configuredPort != 0 && configuredPort != effectivePort {
				portsToCheck = append(portsToCheck, configuredPort)
			}
			for _, p := range portsToCheck {
				if err := config.ValidatePortAgainstLedger(p, probe.OriginRecords); err != nil {
					cfgState = doctorState{Status: "fail", OK: boolPtr(false), Reason: "reserved_origin_port", Detail: err.Error()}
					anomalies = append(anomalies, doctorAnomaly{
						Code:     "reserved_origin_port",
						Severity: "error",
						Field:    "/network/listener/port",
						Reason:   err.Error(),
						Guidance: "Choose an unreserved alternate non-privileged port (never 9271, 9272-9273, or a port recorded in origin-state/ledger.json).",
					})
					break
				}
			}
		}
	} else if !isLoopbackOriginURL(connected) && listener.OriginLedger == nil {
		notTestedSet["origin_ledger_verification"] = true
	}

	// Legacy deprecated keys detection.
	rawMappings := config.RendererMappings(value)
	if len(rawMappings) > 0 {
		legacyKeys = append(legacyKeys, "network.renderer_mappings")
	}
	if _, hasPool := network["renderer_pool"]; hasPool {
		legacyKeys = append(legacyKeys, "network.renderer_pool")
	}
	if len(legacyKeys) > 0 {
		anomalies = append(anomalies, doctorAnomaly{
			Code:     "legacy_deprecated_keys",
			Severity: "info",
			Field:    "/network",
			Reason:   "legacy multi-port keys present (" + strings.Join(legacyKeys, ", ") + "); superseded by single-port opaque-sandbox delivery",
			Guidance: "New single-port deliveries ignore renderer_mappings and renderer_pool. Existing profiles stay loadable without data loss.",
		})
	}
	for _, notice := range listener.MigrationNotices {
		if removed, ok := notice["removed_keys"].([]any); ok && len(removed) > 0 {
			names := make([]string, 0, len(removed))
			for _, item := range removed {
				if s, ok := item.(string); ok {
					names = append(names, s)
				}
			}
			anomalies = append(anomalies, doctorAnomaly{
				Code:     "retired_keys_migrated",
				Severity: "info",
				Field:    "/network",
				Reason:   "EPIC-015 retired browser-only/Tailscale keys removed during migration (" + strings.Join(names, ", ") + ")",
				Guidance: "Gul is the sole interactive UI and external gateway. Use `haeryong auth connect` for local CLI authentication.",
			})
		}
	}

	mappings := []doctorMapping{}
	for _, mapping := range rawMappings {
		mappings = append(mappings, doctorMapping{
			RendererMapping: mapping,
			Configured:      true,
			Supported:       false,
			Deprecated:      true,
			Reason:          "legacy_deprecated_single_port_active",
		})
	}

	// 2. Bound state: target local daemon listener is actively bound on the expected loopback port.
	boundState := doctorBoundState{
		Status:            "pass",
		OK:                boolPtr(true),
		Endpoint:          listener.Endpoint,
		MatchesConfigured: listener.Endpoint == local,
	}
	if listener.Endpoint == "" {
		boundState = doctorBoundState{
			Status:            "fail",
			OK:                boolPtr(false),
			MatchesConfigured: false,
			Reason:            "listener_not_bound",
			Detail:            "daemon status reported no active local listener endpoint",
		}
	} else if listener.Endpoint != local {
		boundState.Reason = "port_override_active"
		boundState.Detail = fmt.Sprintf("bound runtime endpoint %s differs from persisted configured endpoint %s", listener.Endpoint, local)
		anomalies = append(anomalies, doctorAnomaly{
			Code:     "port_mismatch",
			Severity: "warning",
			Field:    "/network/listener/port",
			Reason:   "configured_vs_runtime_port_mismatch",
			Guidance: fmt.Sprintf("Runtime is bound to %s while persisted network.listener.port is %d (precedence: foreground --port > LaunchAgent --port > network.listener.port). Reconcile persisted config or reinstall LaunchAgent without --port.", listener.Endpoint, configuredPort),
		})
	}

	// 3. Local delivery state: /health/live + authenticated API + single-port renderer readiness.
	var localDelivery doctorLocalDeliveryState
	switch {
	case !isLoopbackOriginURL(connected):
		localDelivery = doctorLocalDeliveryState{
			Status:           "not_tested",
			OK:               nil,
			AuthenticatedAPI: probe.AuthenticatedAPI,
			RendererReady:    probe.Features["renderer"] && probe.Features["html_js_v1"],
			Reason:           "connected_via_remote_endpoint",
		}
		notTestedSet["local_delivery"] = true
	case !probe.HealthLiveChecked && !probe.AuthenticatedAPI:
		localDelivery = doctorLocalDeliveryState{
			Status: "not_tested",
			OK:     nil,
			Reason: "local_delivery_not_probed",
		}
		notTestedSet["local_delivery"] = true
	default:
		rendererReady := probe.Features["renderer"] && probe.Features["html_js_v1"]
		healthOK := probe.HealthLiveChecked && probe.HealthLiveOK
		if healthOK && probe.AuthenticatedAPI && rendererReady {
			localDelivery = doctorLocalDeliveryState{
				Status:           "pass",
				OK:               boolPtr(true),
				HealthLive:       true,
				AuthenticatedAPI: true,
				RendererReady:    true,
			}
		} else {
			reason := "local_delivery_incomplete"
			switch {
			case !healthOK:
				reason = "health_live_failed"
			case !probe.AuthenticatedAPI:
				reason = "authenticated_api_failed"
			case !rendererReady:
				reason = "renderer_unavailable"
			}
			localDelivery = doctorLocalDeliveryState{
				Status:           "fail",
				OK:               boolPtr(false),
				HealthLive:       healthOK,
				AuthenticatedAPI: probe.AuthenticatedAPI,
				RendererReady:    rendererReady,
				Reason:           reason,
			}
		}
	}

	notTested := make([]string, 0, len(notTestedSet))
	for k := range notTestedSet {
		notTested = append(notTested, k)
	}
	sort.Strings(notTested)

	return doctorEndpoints{
		DeliveryMode:            "single_port_opaque_sandbox",
		ConnectedEndpoint:       connected,
		ConfiguredLocalEndpoint: local,
		RuntimeLocalEndpoint:    listener.Endpoint,
		EphemeralOverride:       listener.EphemeralOverride,
		States: doctorStates{
			Configured:    cfgState,
			Bound:         boundState,
			LocalDelivery: localDelivery,
			NotTested:     notTested,
		},
		Anomalies:            anomalies,
		LegacyDeprecatedKeys: legacyKeys,
		MigrationNotices:     listener.MigrationNotices,
		RendererMappings:     mappings,
		Reachability:         map[string]string{"connected_endpoint": "verified", "other_endpoints": "not_tested"},
		LocalRecovery: map[string]string{
			"configured_endpoint": local,
			"runtime_endpoint":    listener.Endpoint,
			"instruction":         "Use haeryong daemon run with the same --profile/--data-dir selection. Precedence: foreground --port > LaunchAgent --port > network.listener.port. For a port conflict choose an explicit unused, unreserved --port (never 9271, 9272-9273, or origin-state/ledger.json ports), then rerun doctor; --port is ephemeral.",
		},
	}, nil
}

// selectedClient has already verified the captured endpoint/library credential.
// Doctor verifies only the captured local loopback endpoint and host-local
// origin-state/ledger.json; external Tailscale gateway checks belong to Gul.
func doctorCommand(ctx context.Context, api *client.Client, emit func(any) error) error {
	var status map[string]json.RawMessage
	if _, e := api.JSON(ctx, "GET", "/api/v1/status", "", nil, &status); e != nil {
		return productError(e)
	}
	var view config.View
	if _, e := api.JSON(ctx, "GET", "/api/v1/configuration", "", nil, &view); e != nil {
		return productError(e)
	}

	probe := doctorProbeInput{
		AuthenticatedAPI: true,
		Features:         api.Features(),
	}
	if isLoopbackOriginURL(api.Endpoint()) {
		liveOK, liveErr := api.HealthLive(ctx)
		probe.HealthLiveChecked = true
		probe.HealthLiveOK = liveErr == nil && liveOK

		records, recErr := configuredOriginRecordsCtx(ctx)
		probe.OriginRecordsRead = true
		probe.OriginRecords = records
		probe.OriginRecordsErr = recErr
	}

	checks, e := endpointChecksWithProbes(api.Endpoint(), status, view, probe)
	if e != nil {
		return e
	}
	encoded, e := json.Marshal(checks)
	if e != nil {
		return e
	}
	status["endpoint_checks"] = encoded
	return emit(status)
}
