package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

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

type doctorRemoteState struct {
	Status       string `json:"status"`
	OK           *bool  `json:"ok"`
	ServeChecked bool   `json:"serve_checked"`
	Reason       string `json:"reason,omitempty"`
	Detail       string `json:"detail,omitempty"`
}

type doctorStates struct {
	Configured     doctorState              `json:"configured"`
	Bound          doctorBoundState         `json:"bound"`
	LocalDelivery  doctorLocalDeliveryState `json:"local_delivery"`
	RemoteVerified doctorRemoteState        `json:"remote_verified"`
	NotTested      []string                 `json:"not_tested"`
}

type doctorAnomaly struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Field    string `json:"field,omitempty"`
	Reason   string `json:"reason"`
	Guidance string `json:"guidance"`
}

type doctorTailscaleGuidance struct {
	PersistentCommand string `json:"persistent_command"`
	ForegroundWarning string `json:"foreground_warning"`
}

type doctorEndpoints struct {
	DeliveryMode            string                  `json:"delivery_mode"`
	ConnectedEndpoint       string                  `json:"connected_endpoint"`
	ConfiguredLocalEndpoint string                  `json:"configured_local_endpoint"`
	RuntimeLocalEndpoint    string                  `json:"runtime_local_endpoint"`
	EphemeralOverride       bool                    `json:"ephemeral_override"`
	RemoteEnabled           bool                    `json:"remote_enabled"`
	ExternalBaseURL         any                     `json:"external_base_url"`
	States                  doctorStates            `json:"states"`
	Anomalies               []doctorAnomaly         `json:"anomalies"`
	LegacyDeprecatedKeys    []string                `json:"legacy_deprecated_keys"`
	TailscaleGuidance       doctorTailscaleGuidance `json:"tailscale_guidance"`
	RendererMappings        []doctorMapping         `json:"renderer_mappings"`
	Reachability            map[string]string       `json:"reachability"`
	LocalRecovery           map[string]string       `json:"local_recovery"`
}

type doctorProbeInput struct {
	HealthLiveChecked bool
	HealthLiveOK      bool
	AuthenticatedAPI  bool
	Features          map[string]bool
	ServeStatusJSON   []byte
	ServeStatusErr    error
	ServeChecked      bool
	OriginRecords     []origins.Record
	OriginRecordsErr  error
	OriginRecordsRead bool
}

type tailscaleServeDocument struct {
	TCP map[string]struct {
		HTTPS bool `json:"HTTPS"`
	} `json:"TCP"`
	Web map[string]struct {
		Handlers map[string]struct {
			Proxy string `json:"Proxy"`
		} `json:"Handlers"`
	} `json:"Web"`
	AllowFunnel map[string]bool `json:"AllowFunnel"`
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

func normalizeServeHostPort(key string) (string, int, bool) {
	if _, _, auth, ok := config.CanonicalOrigin("https://" + key); ok {
		_, portStr, err := net.SplitHostPort(auth)
		if err == nil {
			if p, err := strconv.Atoi(portStr); err == nil {
				return auth, p, true
			}
		}
	}
	return "", 0, false
}

func normalizeLoopbackProxy(proxy string) (string, int, bool) {
	trimmed := strings.TrimSpace(proxy)
	if strings.ContainsAny(trimmed, "?#") {
		return "", 0, false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme != "http" || u.Host == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", 0, false
	}
	host := strings.ToLower(u.Hostname())
	// localcontrol listens on IPv4-only tcp4 127.0.0.1; reject IPv6 ::1 upstreams.
	if host != "127.0.0.1" && host != "localhost" {
		return "", 0, false
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil || p < 1 || p > 65535 {
		return "", 0, false
	}
	return fmt.Sprintf("http://127.0.0.1:%d", p), p, true
}

// proxyTargetsLoopbackPort identifies whether a Tailscale Serve proxy string targets
// a loopback port for OFF-state stale-Serve detection, including malformed/extra-query/
// fragment/subpath/IPv6 loopback targets that ON-state strict verification would reject.
func proxyTargetsLoopbackPort(proxy string) (int, bool) {
	u, err := url.Parse(strings.TrimSpace(proxy))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return 0, false
	}
	host := strings.ToLower(u.Hostname())
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return 0, false
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil || p < 1 || p > 65535 {
		return 0, false
	}
	return p, true
}

func readTailscaleServeStatus(ctx context.Context) ([]byte, error) {
	if env := envFrom(ctx); env != nil && env.TailscaleServeStatus != nil {
		return env.TailscaleServeStatus(ctx)
	}
	// Strictly read-only status inspection; never mutates Tailscale Serve.
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	res := runCommandCtx(probeCtx, "", nil, nil, "tailscale", "serve", "status", "--json")
	if res.Err != nil {
		return nil, res.Err
	}
	return res.Stdout, nil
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
	parent, _ := network["external_base_url"].(string)
	remoteEnabled := network["remote_enabled"] == true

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

	// 1. Configured state: valid config + daemon origin_ledger_binding + unreserved ports/origins.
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
				Guidance: "Recover origin-state/ledger.json or select an unreserved alternate non-privileged port before changing listener/remote endpoints.",
			})
		} else {
			// Check both the active runtime port AND persisted configured port against the ledger.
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

	// Legacy renderer_mappings report: NEVER report supported: true from static config syntax alone.
	mappings := []doctorMapping{}
	for _, mapping := range rawMappings {
		reason := "legacy_deprecated_single_port_active"
		if !remoteEnabled {
			reason = "renderer_remote_ingress"
		}
		mappings = append(mappings, doctorMapping{
			RendererMapping: mapping,
			Configured:      true,
			Supported:       false,
			Deprecated:      true,
			Reason:          reason,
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

	// Detect external_base_url port mismatch against effective single port.
	if remoteEnabled && parent != "" {
		if extPort, ok := config.EffectiveOriginPort(parent); ok && extPort != effectivePort {
			anomalies = append(anomalies, doctorAnomaly{
				Code:     "external_port_mismatch",
				Severity: "warning",
				Field:    "/network/external_base_url",
				Reason:   fmt.Sprintf("external_base_url port (%d) does not match effective listener port (%d)", extPort, effectivePort),
				Guidance: fmt.Sprintf("Align network.external_base_url to port %d and run `tailscale serve --bg --https=%d http://127.0.0.1:%d`.", effectivePort, effectivePort, effectivePort),
			})
		}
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

	// 4. Remote verified state: inspect read-only tailscale serve status --json.
	remoteState := evaluateTailscaleServeState(remoteEnabled, parent, configuredPort, effectivePort, connected, probe, &anomalies, notTestedSet)

	// 5. Explicit sorted not_tested list.
	notTested := make([]string, 0, len(notTestedSet))
	for k := range notTestedSet {
		notTested = append(notTested, k)
	}
	sort.Strings(notTested)

	persistentCmd := fmt.Sprintf("tailscale serve --bg --https=%d http://127.0.0.1:%d", effectivePort, effectivePort)
	guidance := doctorTailscaleGuidance{
		PersistentCommand: persistentCmd,
		ForegroundWarning: fmt.Sprintf("Use `%s` for persistent background Tailscale Serve routing; foreground `tailscale serve` stops when the terminal closes. Preserve unrelated Serve routes and never enable Funnel.", persistentCmd),
	}

	return doctorEndpoints{
		DeliveryMode:            "single_port_opaque_sandbox",
		ConnectedEndpoint:       connected,
		ConfiguredLocalEndpoint: local,
		RuntimeLocalEndpoint:    listener.Endpoint,
		EphemeralOverride:       listener.EphemeralOverride,
		RemoteEnabled:           remoteEnabled,
		ExternalBaseURL:         network["external_base_url"],
		States: doctorStates{
			Configured:     cfgState,
			Bound:          boundState,
			LocalDelivery:  localDelivery,
			RemoteVerified: remoteState,
			NotTested:      notTested,
		},
		Anomalies:            anomalies,
		LegacyDeprecatedKeys: legacyKeys,
		TailscaleGuidance:    guidance,
		RendererMappings:     mappings,
		Reachability:         map[string]string{"connected_endpoint": "verified", "other_endpoints": "not_tested"},
		LocalRecovery: map[string]string{
			"configured_endpoint": local,
			"runtime_endpoint":    listener.Endpoint,
			"instruction":         "Use haeryong daemon run with the same --profile/--data-dir selection. Precedence: foreground --port > LaunchAgent --port > network.listener.port. For a port conflict choose an explicit unused, unreserved --port (never 9271, 9272-9273, or origin-state/ledger.json ports), then rerun doctor; --port is ephemeral.",
		},
	}, nil
}

func evaluateTailscaleServeState(
	remoteEnabled bool,
	externalBaseURL string,
	configuredPort int,
	effectivePort int,
	connected string,
	probe doctorProbeInput,
	anomalies *[]doctorAnomaly,
	notTestedSet map[string]bool,
) doctorRemoteState {
	persistentCmd := fmt.Sprintf("tailscale serve --bg --https=%d http://127.0.0.1:%d", effectivePort, effectivePort)
	expectedUpstream := fmt.Sprintf("http://127.0.0.1:%d", effectivePort)

	if !probe.ServeChecked || probe.ServeStatusErr != nil {
		notTestedSet["remote_verified"] = true
		reason := "not_tested"
		detail := ""
		if !isLoopbackOriginURL(connected) && !probe.ServeChecked {
			reason = "remote_target_host_unverified"
			detail = "remote target host identity cannot be verified locally; run haeryong doctor on the daemon host to inspect Tailscale Serve and origin-state/ledger.json"
		} else if probe.ServeChecked && probe.ServeStatusErr != nil {
			reason = "tailscale_serve_status_unavailable"
		} else if !remoteEnabled {
			reason = "remote_disabled"
		}
		return doctorRemoteState{
			Status:       "not_tested",
			OK:           nil,
			ServeChecked: false,
			Reason:       reason,
			Detail:       detail,
		}
	}

	var doc tailscaleServeDocument
	if len(bytes.TrimSpace(probe.ServeStatusJSON)) > 0 {
		if err := json.Unmarshal(probe.ServeStatusJSON, &doc); err != nil {
			notTestedSet["remote_verified"] = true
			return doctorRemoteState{
				Status:       "not_tested",
				OK:           nil,
				ServeChecked: true,
				Reason:       "tailscale_serve_status_unparseable",
			}
		}
	}

	var expectedExtAuth string
	if externalBaseURL != "" {
		if _, _, auth, ok := config.CanonicalOrigin(externalBaseURL); ok {
			expectedExtAuth = auth
		}
	}

	if !remoteEnabled {
		// Check for stale Serve route still targeting this Haeryong port or remembered external origin.
		for webKey, webCfg := range doc.Web {
			normKey, servePort, _ := normalizeServeHostPort(webKey)
			matchedExternal := expectedExtAuth != "" && normKey == expectedExtAuth
			matchedProxy := false
			for _, h := range webCfg.Handlers {
				if proxyPort, ok := proxyTargetsLoopbackPort(h.Proxy); ok && (proxyPort == effectivePort || proxyPort == configuredPort) {
					matchedProxy = true
					break
				}
			}
			if matchedExternal || matchedProxy {
				offPort := effectivePort
				if servePort != 0 {
					offPort = servePort
				}
				*anomalies = append(*anomalies, doctorAnomaly{
					Code:     "off_stale_serve",
					Severity: "warning",
					Field:    "/network/remote_enabled",
					Reason:   "tailscale_off_stale_serve",
					Guidance: fmt.Sprintf("Tailscale remote access is OFF, but a stale Serve route remains active on port %d. Remove only that route (`tailscale serve --https=%d off`) while preserving unrelated Serve routes, or re-enable network.remote_enabled.", offPort, offPort),
				})
				return doctorRemoteState{
					Status:       "fail",
					OK:           boolPtr(false),
					ServeChecked: true,
					Reason:       "tailscale_off_stale_serve",
					Detail:       fmt.Sprintf("remote_enabled is false, but Tailscale Serve still routes port %d to Haeryong", offPort),
				}
			}
		}
		notTestedSet["remote_verified"] = true
		return doctorRemoteState{
			Status:       "not_tested",
			OK:           nil,
			ServeChecked: true,
			Reason:       "remote_disabled",
		}
	}

	// remote_enabled == true: verify single-port alignment, active TCP.<port>.HTTPS
	// listener, exact Web authority + root '/' IPv4 loopback upstream, and no Funnel.
	if expectedExtAuth == "" {
		*anomalies = append(*anomalies, doctorAnomaly{
			Code:     "missing_external_base_url",
			Severity: "error",
			Field:    "/network/external_base_url",
			Reason:   "remote_enabled_without_valid_external_base_url",
			Guidance: "Configure a valid HTTPS network.external_base_url matching network.listener.port.",
		})
		return doctorRemoteState{
			Status:       "fail",
			OK:           boolPtr(false),
			ServeChecked: true,
			Reason:       "missing_external_base_url",
		}
	}
	extPort, extPortOK := config.EffectiveOriginPort(externalBaseURL)
	if !extPortOK || extPort != effectivePort {
		return doctorRemoteState{
			Status:       "fail",
			OK:           boolPtr(false),
			ServeChecked: true,
			Reason:       "external_port_mismatch",
			Detail:       fmt.Sprintf("external_base_url port (%d) does not match effective listener port (%d)", extPort, effectivePort),
		}
	}
	if tcpCfg, ok := doc.TCP[strconv.Itoa(extPort)]; !ok || !tcpCfg.HTTPS {
		*anomalies = append(*anomalies, doctorAnomaly{
			Code:     "on_missing_serve",
			Severity: "error",
			Field:    "/network/external_base_url",
			Reason:   "serve_https_listener_disabled",
			Guidance: fmt.Sprintf("Tailscale Serve TCP HTTPS listener for port %d is not active. Run `%s` (persistent `--bg` survives terminal exit; foreground `tailscale serve` does not).", extPort, persistentCmd),
		})
		return doctorRemoteState{
			Status:       "fail",
			OK:           boolPtr(false),
			ServeChecked: true,
			Reason:       "serve_https_listener_disabled",
			Detail:       fmt.Sprintf("Tailscale Serve TCP[%d].HTTPS is not enabled", extPort),
		}
	}

	found := false
	var observedProxy string
	funnelOn := false
	for webKey, webCfg := range doc.Web {
		normKey, _, ok := normalizeServeHostPort(webKey)
		if !ok || normKey != expectedExtAuth {
			continue
		}
		found = true
		if doc.AllowFunnel[webKey] || doc.AllowFunnel[normKey] {
			funnelOn = true
		}
		if root, ok := webCfg.Handlers["/"]; ok {
			observedProxy = strings.TrimSpace(root.Proxy)
		}
		break
	}

	if !found {
		*anomalies = append(*anomalies, doctorAnomaly{
			Code:     "on_missing_serve",
			Severity: "error",
			Field:    "/network/external_base_url",
			Reason:   "missing_serve_route",
			Guidance: fmt.Sprintf("Tailscale remote access is ON, but no matching Tailscale Serve route exists. Run `%s` (persistent `--bg` survives terminal exit; foreground `tailscale serve` does not).", persistentCmd),
		})
		return doctorRemoteState{
			Status:       "fail",
			OK:           boolPtr(false),
			ServeChecked: true,
			Reason:       "missing_serve_route",
			Detail:       fmt.Sprintf("no active Tailscale Serve route matches configured external origin for port %d", effectivePort),
		}
	}

	if funnelOn {
		*anomalies = append(*anomalies, doctorAnomaly{
			Code:     "funnel_enabled",
			Severity: "error",
			Field:    "/network/external_base_url",
			Reason:   "funnel_enabled_prohibited",
			Guidance: "Disable Tailscale Funnel immediately; Haeryong allows private tailnet Serve only, never public Funnel exposure.",
		})
		return doctorRemoteState{
			Status:       "fail",
			OK:           boolPtr(false),
			ServeChecked: true,
			Reason:       "funnel_enabled_prohibited",
		}
	}

	normProxy, _, proxyOK := normalizeLoopbackProxy(observedProxy)
	if !proxyOK || normProxy != expectedUpstream {
		safeObserved := "an invalid or non-IPv4-loopback upstream target"
		if proxyOK {
			safeObserved = normProxy
		}
		*anomalies = append(*anomalies, doctorAnomaly{
			Code:     "wrong_upstream_target",
			Severity: "error",
			Field:    "/network/listener/port",
			Reason:   "wrong_upstream_target",
			Guidance: fmt.Sprintf("Tailscale Serve points to %s instead of %s. Re-point persistently with `%s` (avoid foreground `tailscale serve`).", safeObserved, expectedUpstream, persistentCmd),
		})
		return doctorRemoteState{
			Status:       "fail",
			OK:           boolPtr(false),
			ServeChecked: true,
			Reason:       "wrong_upstream_target",
			Detail:       fmt.Sprintf("Tailscale Serve upstream (%s) does not match expected %s", safeObserved, expectedUpstream),
		}
	}

	if isLoopbackOriginURL(connected) {
		notTestedSet["remote_tailnet_reachability"] = true
	}
	return doctorRemoteState{
		Status:       "pass",
		OK:           boolPtr(true),
		ServeChecked: true,
		Reason:       "serve_mapping_verified",
	}
}

// selectedClient has already verified the captured endpoint/library credential.
// Doctor verifies only the captured endpoint plus read-only local Tailscale
// Serve status; it never probes arbitrary configured secondary URLs or mutates
// Tailscale Serve.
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
	// Host-local probes (loopback /health/live, CLI host's origin-state/ledger.json,
	// and CLI host's `tailscale serve status --json`) apply ONLY when connected to a
	// local loopback daemon. Remote targets never attribute the CLI machine's local
	// ledger or Serve state to the remote host.
	if isLoopbackOriginURL(api.Endpoint()) {
		liveOK, liveErr := api.HealthLive(ctx)
		probe.HealthLiveChecked = true
		probe.HealthLiveOK = liveErr == nil && liveOK

		records, recErr := configuredOriginRecordsCtx(ctx)
		probe.OriginRecordsRead = true
		probe.OriginRecords = records
		probe.OriginRecordsErr = recErr

		serveOut, serveErr := readTailscaleServeStatus(ctx)
		probe.ServeChecked = true
		probe.ServeStatusJSON = serveOut
		probe.ServeStatusErr = serveErr
	}

	checks, e := endpointChecksWithProbes(api.Endpoint(), status, view, probe)
	if e != nil {
		return e
	}
	encoded, e := json.Marshal(checks)
	if e != nil {
		return e
	}
	// Retain the original status values verbatim, including large JSON integers.
	status["endpoint_checks"] = encoded
	return emit(status)
}
