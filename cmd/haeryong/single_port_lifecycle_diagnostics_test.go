package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path"
	"strconv"
	"strings"
	"sync/atomic"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/client"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	"haeryong.local/haeryong/internal/adapters/http/requestmeta"
	httpsource "haeryong.local/haeryong/internal/adapters/http/source"
	httpv1 "haeryong.local/haeryong/internal/adapters/http/v1"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	config "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

func runCLIWithStderr(w *memWorld, args ...string) (int, []byte, []byte) {
	var stdout, stderr bytes.Buffer
	code := run(w.Context(), args, &stdout, &stderr)
	return code, stdout.Bytes(), stderr.Bytes()
}

var _ = Describe("TASK-017-03 single-port lifecycle, field diagnostics, 5-state doctor, auth sessions, and request_id logs", func() {
	It("T-017-03-04 rejects bare and invalid auth sessions subcommands locally with exit code 2 before auth or network", Label("unit"), func() {
		w := newMemWorld()
		var httpHits atomic.Int64
		trapOrigin := w.RegisterHandler(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			httpHits.Add(1)
			rw.WriteHeader(500)
		}))

		cases := [][]string{
			{"auth", "sessions"},
			{"auth", "sessions", "--json"},
			{"auth", "sessions", "bogus"},
			{"auth", "sessions", "revoke"},
			{"auth", "sessions", "list", "extra"},
			{"auth", "sessions", "revoke", "id-1", "extra"},
			{"auth", "sessions", "revoke", "../other"},
			{"auth", "sessions", "revoke", "bad/id"},
			{"auth", "sessions", "revoke", "not-a-uuid"},
			{"auth", "sessions", "--endpoint", trapOrigin, "--json"},
		}
		for _, args := range cases {
			code, stdout, stderr := runCLIWithStderr(w, args...)
			Expect(code).To(Equal(2), "args=%v stdout=%s stderr=%s", args, string(stdout), string(stderr))
			if len(args) > 0 && args[len(args)-1] == "--json" {
				var errEnv struct {
					Data  any `json:"data"`
					Error struct {
						Code string `json:"code"`
					} `json:"error"`
				}
				Expect(json.Unmarshal(stdout, &errEnv)).To(Succeed(), "args=%v stdout=%s", args, string(stdout))
				Expect(errEnv.Data).To(BeNil(), "args=%v", args)
				Expect(errEnv.Error.Code).To(Equal("INVALID_INPUT"), "args=%v", args)
			}
			Expect(string(stdout)+"\n"+string(stderr)).NotTo(ContainSubstring("FEATURE_NOT_READY"), "args=%v", args)
		}
		Expect(httpHits.Load()).To(BeZero())
	})

	It("T-017-03-04 keeps auth sessions list and revoke working unchanged", Label("integration"), func() {
		f := newCommandFixture(GinkgoT())
		_, flags := f.w.CallerProfile(f.selection, f.session, f.token, f.base)
		out := wCLI(f.w, 0, append([]string{"auth", "sessions", "list"}, flags...)...)
		var listed struct {
			Data struct {
				Items []struct {
					SessionID string `json:"session_id"`
				} `json:"items"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(out, &listed)).To(Succeed())
		Expect(listed.Data.Items).NotTo(BeEmpty())

		// Pair a second owner session and revoke it via CLI.
		ctx := context.Background()
		pair, err := f.auth.CreatePairing(ctx, f.base, "second-device", "fixture")
		Expect(err).NotTo(HaveOccurred())
		opID, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		_, err = f.auth.BootstrapDecide(ctx, domain.PairingDecision{ID: pair.ID, Code: pair.Code, Origin: pair.Origin, ETag: pair.ETag, OperationID: opID, Action: "approve"})
		Expect(err).NotTo(HaveOccurred())
		polled, err := f.auth.Poll(ctx, pair.ID, pair.PollingSecret, pair.Origin)
		Expect(err).NotTo(HaveOccurred())
		wCLI(f.w, 0, append([]string{"auth", "sessions", "revoke", polled.Session.ID}, flags...)...)
	})

	It("T-017-03-01 and T-017-03-02 auto-reconcile port/Tailscale changes, reject reserved ports/mismatches with exact field+reason across HTTP and CLI, and enforce re-auth on origin change", Label("integration"), func() {
		f := newCommandFixture(GinkgoT())
		f.configuration.OriginRecords = func() ([]origins.Record, error) {
			return []origins.Record{{
				VersionID:       "00000000-0000-0000-0000-000000000001",
				Port:            9388,
				ExternalOrigins: []string{"https://retired.private.ts.net:9389"},
			}}, nil
		}
		var restarts atomic.Int64
		f.configuration.Restart = func() { restarts.Add(1) }
		_, flags := f.w.CallerProfile(f.selection, f.session, f.token, f.base)

		// 1. Port change 9270 -> 9370 + Tailscale ON auto-reconciles allowed_origins without manual allowed_origins.
		view, err := f.configuration.Read(context.Background(), f.token)
		Expect(err).NotTo(HaveOccurred())
		planFile := path.Join(f.w.MemDir(), "port-and-tailscale-on.json")
		Expect(f.w.fs.WriteFile(planFile, []byte(`{
			"network": {
				"listener": {"port": 9370},
				"remote_enabled": true,
				"external_base_url": "https://Node.Private.TS.Net:9370"
			}
		}`), 0o600)).To(Succeed())

		out := wCLI(f.w, 0, append([]string{"config", "plan", planFile, "--expected-config-revision", strconv.FormatInt(view.ConfigRevision, 10)}, flags...)...)
		var planned struct {
			Data struct {
				Result domain.ConfigurationPlan `json:"result"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(out, &planned)).To(Succeed())
		var impact struct {
			Exposure struct {
				Changed bool `json:"changed"`
				After   struct {
					RemoteEnabled    bool   `json:"remote_enabled"`
					ManagementOrigin string `json:"management_origin"`
				} `json:"after"`
			} `json:"exposure"`
		}
		Expect(json.Unmarshal(planned.Data.Result.Impact, &impact)).To(Succeed())
		Expect(impact.Exposure.Changed).To(BeTrue())
		Expect(impact.Exposure.After.RemoteEnabled).To(BeTrue())
		Expect(impact.Exposure.After.ManagementOrigin).To(Equal("https://node.private.ts.net:9370"))

		wCLI(f.w, 0, append([]string{"config", "apply", planned.Data.Result.ID, "--expected-config-revision", strconv.FormatInt(view.ConfigRevision, 10), "--confirmed"}, flags...)...)
		Expect(restarts.Load()).To(Equal(int64(1)))

		viewAfterOn, err := f.configuration.Read(context.Background(), f.token)
		Expect(err).NotTo(HaveOccurred())
		var eff map[string]any
		Expect(json.Unmarshal(viewAfterOn.Value, &eff)).To(Succeed())
		effNet := eff["network"].(map[string]any)
		Expect(effNet["external_base_url"]).To(Equal("https://node.private.ts.net:9370"))
		Expect(effNet["allowed_origins"]).To(Equal([]any{"http://127.0.0.1:9370", "https://node.private.ts.net:9370"}))

		// 2. Toggle Tailscale OFF -> auto-reconciles allowed_origins back to loopback only.
		view2 := viewAfterOn
		offFile := path.Join(f.w.MemDir(), "tailscale-off.json")
		Expect(f.w.fs.WriteFile(offFile, []byte(`{"network":{"remote_enabled":false,"external_base_url":null}}`), 0o600)).To(Succeed())
		outOff := wCLI(f.w, 0, append([]string{"config", "plan", offFile, "--expected-config-revision", strconv.FormatInt(view2.ConfigRevision, 10)}, flags...)...)
		var plannedOff struct {
			Data struct {
				Result domain.ConfigurationPlan `json:"result"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(outOff, &plannedOff)).To(Succeed())
		wCLI(f.w, 0, append([]string{"config", "apply", plannedOff.Data.Result.ID, "--expected-config-revision", strconv.FormatInt(view2.ConfigRevision, 10), "--confirmed"}, flags...)...)
		viewAfterOff, err := f.configuration.Read(context.Background(), f.token)
		Expect(err).NotTo(HaveOccurred())
		var effOff map[string]any
		Expect(json.Unmarshal(viewAfterOff.Value, &effOff)).To(Succeed())
		Expect(effOff["network"].(map[string]any)["allowed_origins"]).To(Equal([]any{"http://127.0.0.1:9370"}))
		view2 = viewAfterOff

		// 3. Field-level CLI + HTTP diagnostics for reserved port, ledger port, mismatched port, and bad URL.
		badCases := []struct {
			name       string
			payload    string
			wantField  string
			wantReason string
		}{
			{"companion_9271", `{"network":{"listener":{"port":9271}}}`, "/network/listener/port", "port 9271 is permanently reserved for the frozen local Companion origin (http://127.0.0.1:9271); choose an alternate non-privileged port"},
			{"legacy_9272", `{"network":{"listener":{"port":9272}}}`, "/network/listener/port", "port is permanently reserved as a historical renderer origin (9272-9273); choose an alternate non-privileged port"},
			{"ledger_9388", `{"network":{"listener":{"port":9388}}}`, "/network/listener/port", "port 9388 is permanently reserved in origin-state/ledger.json as a historical renderer origin; recover or inspect origin-state/ledger.json or choose an unreserved alternate non-privileged port"},
			{"port_mismatch", `{"network":{"listener":{"port":9370},"remote_enabled":true,"external_base_url":"https://node.private.ts.net:9443"}}`, "/network/external_base_url", "single-port Tailscale external_base_url port (9443) must match network.listener.port (9370)"},
			{"shorthand_ipv4", `{"network":{"listener":{"port":9370},"remote_enabled":true,"external_base_url":"https://100.64.1:9370"}}`, "/network/external_base_url", ""},
		}
		for _, tc := range badCases {
			badPath := path.Join(f.w.MemDir(), tc.name+".json")
			Expect(f.w.fs.WriteFile(badPath, []byte(tc.payload), 0o600)).To(Succeed())
			code, stdout, stderr := runCLIWithStderr(f.w, append([]string{"config", "plan", badPath, "--expected-config-revision", strconv.FormatInt(view2.ConfigRevision, 10)}, flags...)...)
			Expect(code).To(Equal(2), "case=%s stdout=%s stderr=%s", tc.name, string(stdout), string(stderr))
			var errEnv struct {
				Error struct {
					Code    string         `json:"code"`
					Details map[string]any `json:"details"`
				} `json:"error"`
			}
			Expect(json.Unmarshal(stdout, &errEnv)).To(Succeed())
			Expect(errEnv.Error.Code).To(Equal("INVALID_INPUT"), "case=%s", tc.name)
			Expect(errEnv.Error.Details["field"]).To(Equal(tc.wantField), "case=%s", tc.name)
			if tc.wantReason != "" {
				Expect(errEnv.Error.Details["reason"]).To(Equal(tc.wantReason), "case=%s", tc.name)
			} else {
				Expect(errEnv.Error.Details["reason"]).NotTo(BeEmpty(), "case=%s", tc.name)
			}
			Expect(string(stderr)).To(ContainSubstring(tc.wantField), "lossy stderr drop for case=%s", tc.name)
		}

		// 4. HTTP schema validation error (unknown top-level key) preserves exact field + reason.
		statusCode, raw := f.w.AuthRequest(f.base, http.MethodPost, "/api/v1/configuration/plans", f.token, []byte(`{"scope":{"kind":"library"},"expected_config_revision":1,"changes":{},"bogus_field":true}`))
		Expect(statusCode).To(Equal(http.StatusBadRequest))
		var httpErr struct {
			Error struct {
				Code    string         `json:"code"`
				Details map[string]any `json:"details"`
			} `json:"error"`
		}
		Expect(json.Unmarshal(raw, &httpErr)).To(Succeed())
		Expect(httpErr.Error.Code).To(Equal("INVALID_REQUEST"))
		Expect(httpErr.Error.Details["field"]).To(Equal("/bogus_field"))
		Expect(httpErr.Error.Details["reason"]).To(ContainSubstring("unknown"))

		// 5. Mandatory CLI re-authentication on origin change: credential bound to old origin refuses new origin without sending bearer token.
		credPath := path.Join(f.w.MemDir(), "old-origin-cred.json")
		Expect(f.w.Env().SaveCredential(credPath, client.Credential{
			Endpoint:  "http://127.0.0.1:9270",
			Profile:   f.selection.Profile,
			LibraryID: f.session.LibraryID,
			Token:     f.token,
		})).To(Succeed())
		_, err = f.w.NewClient("http://127.0.0.1:9370", f.selection.Profile, client.Credential{
			Endpoint:  "http://127.0.0.1:9270",
			Profile:   f.selection.Profile,
			LibraryID: f.session.LibraryID,
			Token:     f.token,
		})
		Expect(err).To(HaveOccurred())
	})

	It("T-017-03-01 rejects reserved CLI --port 9271/9272/9273 locally with exit code 2", Label("unit"), func() {
		w := newMemWorld()
		for _, reserved := range []string{"9271", "9272", "9273"} {
			code, stdout, stderr := runCLIWithStderr(w, "--json", "daemon", "run", "--port", reserved)
			Expect(code).To(Equal(2), "port=%s stderr=%s", reserved, string(stderr))
			var errEnv struct {
				Data  any `json:"data"`
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			Expect(json.Unmarshal(stdout, &errEnv)).To(Succeed(), "port=%s stdout=%s", reserved, string(stdout))
			Expect(errEnv.Data).To(BeNil(), "port=%s", reserved)
			Expect(errEnv.Error.Code).To(Equal("INVALID_INPUT"), "port=%s", reserved)
		}
	})

	It("T-017-03-03 evaluates all 5 doctor states and detects OFF+stale Serve, ON+missing Serve, wrong upstream, Funnel, legacy keys, and port mismatch", Label("integration"), func() {
		makeDoctorEnv := func(remote bool, extURL string, runtimeEndpoint string, addLegacy bool, serveJSON []byte, serveErr error) doctorEndpoints {
			w := newMemWorld()
			w.tailscaleServeStatus = func(context.Context) ([]byte, error) { return serveJSON, serveErr }
			value, err := config.Decode(bytes.NewReader(app.DefaultConfiguration()), "json")
			Expect(err).NotTo(HaveOccurred())
			netCfg := value["network"].(map[string]any)
			netCfg["remote_enabled"] = remote
			if extURL != "" {
				netCfg["external_base_url"] = extURL
				netCfg["allowed_origins"] = []any{"http://127.0.0.1:9270", extURL}
			} else {
				netCfg["external_base_url"] = nil
				netCfg["allowed_origins"] = []any{"http://127.0.0.1:9270"}
			}
			if addLegacy {
				netCfg["renderer_mappings"] = []any{map[string]any{
					"version_id":   "00000000-0000-0000-0000-000000000001",
					"origin":       "https://node.private.ts.net:9291",
					"upstream":     "http://127.0.0.1:9291",
					"reassignable": false,
				}}
			}
			Expect(config.Validate(value)).To(Succeed())

			token, err := sec.Secret()
			Expect(err).NotTo(HaveOccurred())
			ephemeral := runtimeEndpoint != "http://127.0.0.1:9270"
			serverURL := w.RegisterHandler(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/health/live" {
					rw.Header().Set("Content-Type", "application/json")
					_, _ = rw.Write([]byte(`{"live":true}`))
					return
				}
				if r.Header.Get("Authorization") != "Bearer "+token {
					rw.WriteHeader(401)
					return
				}
				rw.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/v1/capabilities":
					_, _ = rw.Write([]byte(`{"data":{"library_id":"doc-lib","runtime_generation":"g1","features":{"renderer":true,"html_js_v1":true}}}`))
				case "/api/v1/session":
					_, _ = rw.Write([]byte(`{"data":{"library_id":"doc-lib","principal_id":"owner","scope":{"kind":"owner"}}}`))
				case "/api/v1/status":
					_ = json.NewEncoder(rw).Encode(map[string]any{
						"data": map[string]any{
							"config_revision": 3,
							"listener":        map[string]any{"endpoint": runtimeEndpoint, "ephemeral_override": ephemeral},
						},
					})
				case "/api/v1/configuration":
					_ = json.NewEncoder(rw).Encode(map[string]any{"data": config.View{ConfigRevision: 3, Value: config.Canonical(value)}})
				default:
					rw.WriteHeader(404)
				}
			}))
			root := w.MemDir()
			cred := path.Join(root, "owner.json")
			Expect(w.Env().SaveCredential(cred, client.Credential{Endpoint: serverURL, Profile: "doc", LibraryID: "doc-lib", Token: token})).To(Succeed())
			out := wCLI(w, 0, "doctor", "--profile", "doc", "--client-dir", root, "--credential", cred, "--json")
			var parsed struct {
				Data struct {
					EndpointChecks doctorEndpoints `json:"endpoint_checks"`
				} `json:"data"`
			}
			Expect(json.Unmarshal(out, &parsed)).To(Succeed())
			return parsed.Data.EndpointChecks
		}

		hasAnomaly := func(checks doctorEndpoints, code string) bool {
			for _, a := range checks.Anomalies {
				if a.Code == code {
					return true
				}
			}
			return false
		}

		// Case 1: Tailscale OFF + clean Serve -> remote_verified=not_tested, configured/bound/local_delivery=pass.
		offClean := makeDoctorEnv(false, "", "http://127.0.0.1:9270", false, []byte(`{"Web":{}}`), nil)
		Expect(offClean.States.Configured.Status).To(Equal("pass"))
		Expect(offClean.States.Bound.Status).To(Equal("pass"))
		Expect(offClean.States.LocalDelivery.Status).To(Equal("pass"))
		Expect(offClean.States.RemoteVerified.Status).To(Equal("not_tested"))
		Expect(offClean.States.NotTested).To(ContainElement("remote_verified"))

		// Case 2: Tailscale OFF + stale Serve (including trailing ?/# or subpath or IPv6 loopback proxy) -> off_stale_serve fail.
		for _, staleProxy := range []string{
			"http://127.0.0.1:9270",
			"http://127.0.0.1:9270?",
			"http://127.0.0.1:9270#",
			"http://127.0.0.1:9270/sub",
			"http://[::1]:9270",
		} {
			staleServe := []byte(`{"Web":{"node.private.ts.net:9270":{"Handlers":{"/":{"Proxy":"` + staleProxy + `"}}}}}`)
			offStale := makeDoctorEnv(false, "", "http://127.0.0.1:9270", false, staleServe, nil)
			Expect(offStale.States.RemoteVerified.Status).To(Equal("fail"), "staleProxy=%s", staleProxy)
			Expect(hasAnomaly(offStale, "off_stale_serve")).To(BeTrue(), "staleProxy=%s", staleProxy)
		}

		// Case 3: Tailscale ON + missing Serve -> on_missing_serve anomaly + persistent --bg command.
		onMissing := makeDoctorEnv(true, "https://node.private.ts.net:9270", "http://127.0.0.1:9270", false, []byte(`{"Web":{}}`), nil)
		Expect(onMissing.States.RemoteVerified.Status).To(Equal("fail"))
		Expect(onMissing.States.RemoteVerified.Reason).To(Equal("serve_https_listener_disabled"))
		Expect(hasAnomaly(onMissing, "on_missing_serve")).To(BeTrue())
		Expect(onMissing.TailscaleGuidance.PersistentCommand).To(Equal("tailscale serve --bg --https=9270 http://127.0.0.1:9270"))
		Expect(onMissing.TailscaleGuidance.ForegroundWarning).NotTo(BeEmpty())

		// Case 4: Tailscale ON + wrong upstream target (wrong port, IPv6 ::1, extra path/query, empty trailing ?/#, sensitive userinfo/query) -> wrong_upstream_target fail without echoing raw unvalidated upstream.
		for _, badProxy := range []string{
			"http://127.0.0.1:9999",
			"http://[::1]:9270",
			"http://127.0.0.1:9270/extra",
			"http://127.0.0.1:9270?foo=bar",
			"http://127.0.0.1:9270?",
			"http://127.0.0.1:9270#",
			"http://user:secretpass@127.0.0.1:9270/?token=secret123",
		} {
			wrongUpstream := []byte(`{"TCP":{"9270":{"HTTPS":true}},"Web":{"node.private.ts.net:9270":{"Handlers":{"/":{"Proxy":"` + badProxy + `"}}}}}`)
			onWrong := makeDoctorEnv(true, "https://node.private.ts.net:9270", "http://127.0.0.1:9270", false, wrongUpstream, nil)
			Expect(onWrong.States.RemoteVerified.Status).To(Equal("fail"), "proxy=%s", badProxy)
			Expect(hasAnomaly(onWrong, "wrong_upstream_target")).To(BeTrue(), "proxy=%s", badProxy)
			rawDoctor, _ := json.Marshal(onWrong)
			Expect(string(rawDoctor)).NotTo(ContainSubstring("secretpass"))
			Expect(string(rawDoctor)).NotTo(ContainSubstring("secret123"))
			Expect(string(rawDoctor)).NotTo(ContainSubstring("foo=bar"))
		}

		// Case 4b (F3): Tailscale ON + missing/false TCP.<port>.HTTPS -> serve_https_listener_disabled fail.
		noTCP := []byte(`{"TCP":{"9270":{"HTTPS":false}},"Web":{"node.private.ts.net:9270":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:9270"}}}}}`)
		onNoTCP := makeDoctorEnv(true, "https://node.private.ts.net:9270", "http://127.0.0.1:9270", false, noTCP, nil)
		Expect(onNoTCP.States.RemoteVerified.Status).To(Equal("fail"))
		Expect(onNoTCP.States.RemoteVerified.Reason).To(Equal("serve_https_listener_disabled"))

		// Case 4c (F3): Tailscale ON + external port != effective listener port -> remote_verified fail even with matching Serve JSON!
		extMismatchServe := []byte(`{"TCP":{"9443":{"HTTPS":true}},"Web":{"node.private.ts.net:9443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:9270"}}}}}`)
		onExtMismatch := makeDoctorEnv(true, "https://node.private.ts.net:9443", "http://127.0.0.1:9270", false, extMismatchServe, nil)
		Expect(onExtMismatch.States.RemoteVerified.Status).To(Equal("fail"))
		Expect(onExtMismatch.States.RemoteVerified.Reason).To(Equal("external_port_mismatch"))

		// Case 5: Tailscale ON + Funnel enabled -> funnel_enabled fail.
		funnelServe := []byte(`{"TCP":{"9270":{"HTTPS":true}},"AllowFunnel":{"node.private.ts.net:9270":true},"Web":{"node.private.ts.net:9270":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:9270"}}}}}`)
		onFunnel := makeDoctorEnv(true, "https://node.private.ts.net:9270", "http://127.0.0.1:9270", false, funnelServe, nil)
		Expect(onFunnel.States.RemoteVerified.Status).To(Equal("fail"))
		Expect(hasAnomaly(onFunnel, "funnel_enabled")).To(BeTrue())

		// Case 6: Tailscale ON + matching Serve (with TCP.<port>.HTTPS=true) + legacy renderer_mappings -> remote_verified=pass, not_tested includes remote_tailnet_reachability, supported=false, legacy_deprecated_keys.
		matchingServe := []byte(`{"TCP":{"9270":{"HTTPS":true}},"Web":{"node.private.ts.net:9270":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:9270"}}}}}`)
		onMatch := makeDoctorEnv(true, "https://node.private.ts.net:9270", "http://127.0.0.1:9270", true, matchingServe, nil)
		Expect(onMatch.States.RemoteVerified.Status).To(Equal("pass"))
		Expect(onMatch.States.NotTested).To(ContainElement("remote_tailnet_reachability"))
		Expect(onMatch.RendererMappings).To(HaveLen(1))
		Expect(onMatch.RendererMappings[0].Supported).To(BeFalse())
		Expect(hasAnomaly(onMatch, "legacy_deprecated_keys")).To(BeTrue())

		// Case 7: Port mismatch (configured 9270 vs runtime 9490) + external port mismatch.
		portMismatch := makeDoctorEnv(true, "https://node.private.ts.net:9270", "http://127.0.0.1:9490", false, nil, errors.New("not_tested"))
		Expect(portMismatch.States.Bound.MatchesConfigured).To(BeFalse())
		Expect(hasAnomaly(portMismatch, "port_mismatch")).To(BeTrue())
		Expect(hasAnomaly(portMismatch, "external_port_mismatch")).To(BeTrue())

		// Case 8 (TE Polish #2): Ephemeral --port override active while persisted configuredPort is reserved in ledger -> configured fail.
		wPol := newMemWorld()
		wPol.originRecords = func() ([]origins.Record, error) {
			return []origins.Record{{VersionID: "00000000-0000-0000-0000-000000000001", Port: 9270}}, nil
		}
		wPol.tailscaleServeStatus = func(context.Context) ([]byte, error) { return []byte(`{"Web":{}}`), nil }
		valPol, err := config.Decode(bytes.NewReader(app.DefaultConfiguration()), "json")
		Expect(err).NotTo(HaveOccurred())
		tokPol, err := sec.Secret()
		Expect(err).NotTo(HaveOccurred())
		srvPol := wPol.RegisterHandler(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/health/live" {
				_, _ = rw.Write([]byte(`{"live":true}`))
				return
			}
			rw.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/api/v1/capabilities":
				_, _ = rw.Write([]byte(`{"data":{"library_id":"pol-lib","runtime_generation":"g1","features":{"renderer":true,"html_js_v1":true}}}`))
			case "/api/v1/session":
				_, _ = rw.Write([]byte(`{"data":{"library_id":"pol-lib","principal_id":"owner","scope":{"kind":"owner"}}}`))
			case "/api/v1/status":
				_, _ = rw.Write([]byte(`{"data":{"config_revision":1,"listener":{"endpoint":"http://127.0.0.1:9490","ephemeral_override":true}}}`))
			case "/api/v1/configuration":
				_ = json.NewEncoder(rw).Encode(map[string]any{"data": config.View{ConfigRevision: 1, Value: config.Canonical(valPol)}})
			}
		}))
		rootPol := wPol.MemDir()
		credPol := path.Join(rootPol, "owner.json")
		Expect(wPol.Env().SaveCredential(credPol, client.Credential{Endpoint: srvPol, Profile: "pol", LibraryID: "pol-lib", Token: tokPol})).To(Succeed())
		outPol := wCLI(wPol, 0, "doctor", "--profile", "pol", "--client-dir", rootPol, "--credential", credPol, "--json")
		var parsedPol struct {
			Data struct {
				EndpointChecks doctorEndpoints `json:"endpoint_checks"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(outPol, &parsedPol)).To(Succeed())
		Expect(parsedPol.Data.EndpointChecks.States.Configured.Status).To(Equal("fail"))
		Expect(parsedPol.Data.EndpointChecks.States.Configured.Reason).To(Equal("reserved_origin_port"))
	})

	It("F4 remote HTTPS doctor skips CLI-host ledger and Tailscale Serve reads and reports remote_target_host_unverified", Label("integration"), func() {
		w := newMemWorld()
		var localLedgerCalls, localServeCalls atomic.Int64
		w.originRecords = func() ([]origins.Record, error) {
			localLedgerCalls.Add(1)
			return nil, errors.New("cli host ledger must not be read for remote target")
		}
		w.tailscaleServeStatus = func(context.Context) ([]byte, error) {
			localServeCalls.Add(1)
			return nil, errors.New("cli host serve must not be read for remote target")
		}
		val, err := config.Decode(bytes.NewReader(app.DefaultConfiguration()), "json")
		Expect(err).NotTo(HaveOccurred())
		netCfg := val["network"].(map[string]any)
		netCfg["remote_enabled"] = true
		netCfg["external_base_url"] = "https://remote.tailnet.ts.net:9270"
		netCfg["allowed_origins"] = []any{"http://127.0.0.1:9270", "https://remote.tailnet.ts.net:9270"}
		token, err := sec.Secret()
		Expect(err).NotTo(HaveOccurred())

		remoteOrigin := "https://remote.tailnet.ts.net:9270"
		w.BindHandler(remoteOrigin, http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			rw.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/api/v1/capabilities":
				_, _ = rw.Write([]byte(`{"data":{"library_id":"rem-lib","runtime_generation":"g1","features":{"renderer":true,"html_js_v1":true}}}`))
			case "/api/v1/session":
				_, _ = rw.Write([]byte(`{"data":{"library_id":"rem-lib","principal_id":"owner","scope":{"kind":"owner"}}}`))
			case "/api/v1/status":
				_, _ = rw.Write([]byte(`{"data":{"config_revision":2,"listener":{"endpoint":"http://127.0.0.1:9270","ephemeral_override":false,"origin_ledger":{"bound":true,"status":"missing_or_mismatched","reason":"origin_ledger_binding_mismatch"}}}}`))
			case "/api/v1/configuration":
				_ = json.NewEncoder(rw).Encode(map[string]any{"data": config.View{ConfigRevision: 2, Value: config.Canonical(val)}})
			}
		}))
		root := w.MemDir()
		cred := path.Join(root, "owner.json")
		Expect(w.Env().SaveCredential(cred, client.Credential{Endpoint: remoteOrigin, Profile: "rem", LibraryID: "rem-lib", Token: token})).To(Succeed())
		out := wCLI(w, 0, "doctor", "--profile", "rem", "--client-dir", root, "--credential", cred, "--json")
		Expect(localLedgerCalls.Load()).To(BeZero())
		Expect(localServeCalls.Load()).To(BeZero())
		var parsed struct {
			Data struct {
				EndpointChecks doctorEndpoints `json:"endpoint_checks"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(out, &parsed)).To(Succeed())
		checks := parsed.Data.EndpointChecks
		Expect(checks.States.Configured.Status).To(Equal("fail"))
		Expect(checks.States.Configured.Reason).To(Equal("origin_ledger_binding_mismatch"))
		Expect(checks.States.LocalDelivery.Status).To(Equal("not_tested"))
		Expect(checks.States.RemoteVerified.Status).To(Equal("not_tested"))
		Expect(checks.States.RemoteVerified.Reason).To(Equal("remote_target_host_unverified"))
		Expect(checks.Reachability["connected_endpoint"]).To(Equal("verified"))
	})

	It("F2 F7 F9 F5 F6 verifies mixed-case explicit allowed_origins startup, RFC 6901 schema pointers, Origin header count/empty-first rejection, composed single-line cockpit logging, localcontrol early rejection, and non-replayed fresh source errors", Label("integration"), func() {
		f := newCommandFixture(GinkgoT())
		ctx := context.Background()

		// F2: Plan + Commit mixed-case external_base_url + explicit mixed-case allowed_origins -> productHandlerWithLog starts cleanly!
		view, err := f.configuration.Read(ctx, f.token)
		Expect(err).NotTo(HaveOccurred())
		planResp, err := f.configuration.Plan(ctx, f.token, "", config.PlanRequest{
			Scope:            config.Scope{Kind: "library"},
			ExpectedRevision: view.ConfigRevision,
			Changes: map[string]any{
				"network": map[string]any{
					"remote_enabled":    true,
					"external_base_url": "https://MixedCase.Private.TS.Net:9270",
					"allowed_origins":   []any{"http://127.0.0.1:9270", "https://MixedCase.Private.TS.Net:9270"},
				},
			},
		})
		Expect(err).NotTo(HaveOccurred())
		var p struct {
			ID string `json:"plan_id"`
		}
		Expect(json.Unmarshal(planResp.Body, &p)).To(Succeed())
		_, err = f.configuration.Commit(ctx, f.token, p.ID, "", config.CommitRequest{ExpectedRevision: view.ConfigRevision, Confirmed: true})
		Expect(err).NotTo(HaveOccurred())
		updatedCfg, err := f.store.Configuration(ctx)
		Expect(err).NotTo(HaveOccurred())
		_, err = productHandlerWithLog(f.auth, "http://127.0.0.1:9270", updatedCfg.Value, nil)
		Expect(err).NotTo(HaveOccurred())

		// F7: Exact RFC 6901 JSON Pointers + strict integer / scope.kind / library project_id validation over HTTP.
		f7Cases := []struct {
			body      string
			wantField string
		}{
			{`{"scope":{"kind":123},"expected_config_revision":1,"changes":{}}`, "/scope/kind"},
			{`{"scope":{"kind":"library","project_id":null},"expected_config_revision":1,"changes":{}}`, "/scope/project_id"},
			{`{"scope":{"kind":"library","project_id":""},"expected_config_revision":1,"changes":{}}`, "/scope/project_id"},
			{`{"scope":{"kind":"library"},"expected_config_revision":1.5,"changes":{}}`, "/expected_config_revision"},
			{`{"scope":{"kind":"library"},"expected_config_revision":1,"changes":{},"a/b~c":true}`, "/a~1b~0c"},
		}
		for _, tc := range f7Cases {
			code, raw := f.w.AuthRequest(f.base, http.MethodPost, "/api/v1/configuration/plans", f.token, []byte(tc.body))
			Expect(code).To(Equal(http.StatusBadRequest), "body=%s raw=%s", tc.body, string(raw))
			var env struct {
				Error struct {
					Details map[string]any `json:"details"`
				} `json:"error"`
			}
			Expect(json.Unmarshal(raw, &env)).To(Succeed())
			Expect(env.Error.Details["field"]).To(Equal(tc.wantField), "body=%s", tc.body)
		}

		// F9: Tailscale OFF with local Host + remote Origin / empty Origin / empty-first duplicate Origin -> 403 ORIGIN_REJECTED.
		offCfg := app.DefaultConfiguration()
		var logBuf bytes.Buffer
		sharedLog := requestmeta.NewSyncLogWriter(&logBuf)
		srcCore := source.New(f.store, f.auth, f.store, nil)
		qCore := query.New(f.store, f.auth, f.store)
		prodHandler, err := productHandlerWithLog(f.auth, "http://127.0.0.1:9270", offCfg, sharedLog, productRoutes{
			httpsource.New(srcCore),
			httpv1.New(qCore, nil, nil),
		})
		Expect(err).NotTo(HaveOccurred())

		for _, tc := range []struct {
			name    string
			origins []string
		}{
			{"remote_origin_only_on_local_host", []string{"https://node.private.ts.net:9270"}},
			{"empty_origin_on_local_host", []string{""}},
			{"empty_first_duplicate_origin", []string{"", "https://node.private.ts.net:9270"}},
		} {
			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9270/api/v1/session", nil)
			req.Host = "127.0.0.1:9270"
			for _, o := range tc.origins {
				req.Header.Add("Origin", o)
			}
			rec := httptest.NewRecorder()
			prodHandler.ServeHTTP(rec, req)
			Expect(rec.Code).To(Equal(http.StatusForbidden), "case=%s", tc.name)
			Expect(rec.Body.String()).To(ContainSubstring("ORIGIN_REJECTED"), "case=%s", tc.name)
		}

		// F5 (composed): Wire real httpauth.NewCockpit wrapped by outermost cockpit middleware -> prodHandler on ONE sharedLog!
		logBuf.Reset()
		cockpitInner, err := httpauth.NewCockpit(f.auth, prodHandler, "inst-composed", "test", func() map[string]bool { return map[string]bool{} })
		Expect(err).NotTo(HaveOccurred())
		composedCockpit := requestmeta.Middleware(requestmeta.MiddlewareOptions{
			Log:     sharedLog,
			Ingress: func(*http.Request) string { return "cockpit" },
		}, cockpitInner)

		cReq := httptest.NewRequest(http.MethodGet, "http://localhost/api/v1/documents/11111111-1111-4111-8111-111111111111", nil)
		cRec := httptest.NewRecorder()
		composedCockpit.ServeHTTP(cRec, cReq)
		Expect(cRec.Code).To(Equal(http.StatusNotFound))
		cLines := strings.Split(strings.TrimSpace(logBuf.String()), "\n")
		Expect(cLines).To(HaveLen(1), "composed cockpit->product must emit EXACTLY ONE RejectionLog line")
		var cLog requestmeta.RejectionLog
		Expect(json.Unmarshal([]byte(cLines[0]), &cLog)).To(Succeed())
		Expect(cLog.Ingress).To(Equal("cockpit"))
		Expect(cLog.RequestID).To(Equal(cRec.Header().Get("Haeryong-Request-Id")))
		Expect(cLog.Status).To(Equal(404))

		// F5 (early localcontrol): Start localcontrol.HTTP on memnet.PipeListener with Log -> early Host rejection emits Haeryong-Request-Id + 1 scrubbed RejectionLog.
		logBuf.Reset()
		listenPipe, closePipe := f.w.ListenPipe()
		DeferCleanup(closePipe)
		lc := &localcontrol.HTTP{Listen: listenPipe, Log: sharedLog}
		instID, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		started, err := lc.Start(ctx, f.profile, service.Identity{
			LibraryID: f.profile.LibraryID, ProfileID: f.profile.ProfileID, InstanceID: instID, API: service.APIVersion,
		}, 19455, func() {})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { _ = lc.Close(context.Background()) })

		badLCReq, err := http.NewRequest(http.MethodGet, started.Endpoint+"/local/v1/identity", nil)
		Expect(err).NotTo(HaveOccurred())
		badLCReq.Header.Set("Origin", "https://evil.example:9270")
		lcResp, err := f.w.HTTPClient(started.Endpoint).Do(badLCReq)
		Expect(err).NotTo(HaveOccurred())
		_ = lcResp.Body.Close()
		Expect(lcResp.StatusCode).To(Equal(http.StatusForbidden))
		lcReqID := lcResp.Header.Get("Haeryong-Request-Id")
		Expect(lcReqID).NotTo(BeEmpty())
		lcLines := strings.Split(strings.TrimSpace(logBuf.String()), "\n")
		Expect(lcLines).To(HaveLen(1))
		var lcLog requestmeta.RejectionLog
		Expect(json.Unmarshal([]byte(lcLines[0]), &lcLog)).To(Succeed())
		Expect(lcLog.RequestID).To(Equal(lcReqID))
		Expect(lcLog.ReasonCode).To(Equal("origin_rejected"))

		// F5 (early localcontrol 503): Trigger deterministic shutting-down 503 inside BeforeDrain (h.closing == true while listener is still accepting).
		logBuf.Reset()
		var shutting503Status int
		var shutting503ReqID string
		var shutting503Err error
		lc.BeforeDrain = func() {
			req503, err := http.NewRequest(http.MethodGet, started.Endpoint+"/health/live", nil)
			if err != nil {
				shutting503Err = err
				return
			}
			resp503, err := f.w.HTTPClient(started.Endpoint).Do(req503)
			if err != nil {
				shutting503Err = err
				return
			}
			shutting503Status = resp503.StatusCode
			shutting503ReqID = resp503.Header.Get("Haeryong-Request-Id")
			_ = resp503.Body.Close()
		}
		Expect(lc.Close(context.Background())).To(Succeed())
		Expect(shutting503Err).NotTo(HaveOccurred())
		Expect(shutting503Status).To(Equal(http.StatusServiceUnavailable))
		Expect(shutting503ReqID).NotTo(BeEmpty())
		lc503Lines := strings.Split(strings.TrimSpace(logBuf.String()), "\n")
		Expect(lc503Lines).To(HaveLen(1))
		var lc503Log requestmeta.RejectionLog
		Expect(json.Unmarshal([]byte(lc503Lines[0]), &lc503Log)).To(Succeed())
		Expect(lc503Log.RequestID).To(Equal(shutting503ReqID))
		Expect(lc503Log.Status).To(Equal(503))
		Expect(lc503Log.ReasonCode).To(Equal("service_closing"))

		// F6: Fresh invalid-page source observation stamps live outermost request_id and emits NO replayed_request_id!
		logBuf.Reset()
		verID, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		docID, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		projID, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		zeroSHA := strings.Repeat("0", 64)
		repoID := "80000000-0000-4000-8000-000000000099"
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			if e := tx.RegisterProject(domain.Project{ID: projID, Name: "ObsProj"}); e != nil {
				return e
			}
			curCfg, e := tx.Configuration()
			if e != nil {
				return e
			}
			var cfgMap map[string]any
			if e := json.Unmarshal(curCfg.Value, &cfgMap); e != nil {
				return e
			}
			cfgMap["projects"].(map[string]any)[projID] = map[string]any{
				"sources": []any{map[string]any{
					"source_id": "git-obs-1", "kind": "git", "root_path": "/mem/repo", "repo_id": repoID, "retention_mode": "reference_only", "provider_ids": []string{},
				}},
			}
			rawCfg, e := json.Marshal(cfgMap)
			if e != nil {
				return e
			}
			if e := tx.SetConfiguration(domain.Configuration{Revision: curCfg.Revision, Value: rawCfg, Actor: "fixture"}, curCfg.Revision); e != nil {
				return e
			}
			if e := tx.CreateDocument(domain.Document{ID: docID, ProjectID: projID, Title: "ObsDoc"}); e != nil {
				return e
			}
			if e := tx.CreateContentSet("cs-obs", zeroSHA); e != nil {
				return e
			}
			if e := tx.SealContentSet("cs-obs"); e != nil {
				return e
			}
			if e := tx.PutVersion(domain.Version{ID: verID, DocumentID: docID, ContentSetID: "cs-obs", Title: "ObsVer", ViewerProfile: "html_js_v1", SourceBasis: "evidence_recorded", PayloadSHA: zeroSHA, ManifestSHA: zeroSHA}); e != nil {
				return e
			}
			if e := tx.PutSource(domain.Source{VersionID: verID, ID: "src", Metadata: json.RawMessage(`{"id":"src","kind":"git","retention_mode":"reference_only","repo_id":"` + repoID + `","object_format":"sha1","exact_revision":"` + strings.Repeat("a", 40) + `"}`)}); e != nil {
				return e
			}
			if e := tx.PutEvidence(domain.Evidence{VersionID: verID, ID: "ev", SourceID: "src", Metadata: json.RawMessage(`{"id":"ev","source_id":"src","capture_status":"reference_only","path":"pkg/main.go","line_start":1,"line_end":1}`)}); e != nil {
				return e
			}
			d, e := tx.QueryDocument(docID)
			if e != nil {
				return e
			}
			return tx.PublishVersion(verID, d.Revision)
		})).To(Succeed())
		opKey, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		obsReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9270/api/v1/versions/"+verID+"/source-observations", strings.NewReader(`{"scope":{"kind":"page","page_path":"missing-page.html"}}`))
		obsReq.Host = "127.0.0.1:9270"
		obsReq.Header.Set("Authorization", "Bearer "+f.token)
		obsReq.Header.Set("Content-Type", "application/json")
		obsReq.Header.Set("Idempotency-Key", opKey)
		obsRec := httptest.NewRecorder()
		prodHandler.ServeHTTP(obsRec, obsReq)
		Expect(obsRec.Code).To(Equal(http.StatusBadRequest))
		obsHeaderID := obsRec.Header().Get("Haeryong-Request-Id")
		var obsBody struct {
			RequestID string `json:"request_id"`
		}
		Expect(json.Unmarshal(obsRec.Body.Bytes(), &obsBody)).To(Succeed())
		Expect(obsBody.RequestID).To(Equal(obsHeaderID))
		obsLines := strings.Split(strings.TrimSpace(logBuf.String()), "\n")
		Expect(obsLines).To(HaveLen(1))
		var obsLog requestmeta.RejectionLog
		Expect(json.Unmarshal([]byte(obsLines[0]), &obsLog)).To(Succeed())
		Expect(obsLog.RequestID).To(Equal(obsHeaderID))
		Expect(obsLog.ReplayedRequestID).To(BeEmpty())
	})

	It("T-017-03-01 and T-017-03-05 reject remote Host/Origin when Tailscale is OFF and correlate outermost request_id 1:1 with scrubbed host logs", Label("integration"), func() {
		f := newCommandFixture(GinkgoT())
		var logBuf bytes.Buffer
		cfg, err := f.store.Configuration(context.Background())
		Expect(err).NotTo(HaveOccurred())
		h, err := productHandlerWithLog(f.auth, f.base, cfg.Value, &logBuf)
		Expect(err).NotTo(HaveOccurred())

		// Tailscale OFF: remote Host/Origin MUST be rejected with 403 ORIGIN_REJECTED and outermost request_id correlated 1:1 with host log.
		secretToken := "super-secret-bearer-token-abcdef123456"
		req := httptest.NewRequest(http.MethodGet, "http://node.private.ts.net:9270/api/v1/session?secret=should_not_log", nil)
		req.Host = "node.private.ts.net:9270"
		req.Header.Set("Origin", "https://node.private.ts.net:9270")
		req.Header.Set("Authorization", "Bearer "+secretToken)
		req.Header.Set("Cookie", "haeryong_session=secret-cookie-value")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		Expect(rec.Code).To(Equal(http.StatusForbidden))
		headerReqID := rec.Header().Get("Haeryong-Request-Id")
		Expect(headerReqID).NotTo(BeEmpty())

		var body struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
			RequestID string `json:"request_id"`
		}
		Expect(json.Unmarshal(rec.Body.Bytes(), &body)).To(Succeed())
		Expect(body.Error.Code).To(Equal("ORIGIN_REJECTED"))
		Expect(body.RequestID).To(Equal(headerReqID))

		// Verify scrubbed JSON log line matches headerReqID 1:1 and leaks ZERO secrets/hosts/queries.
		rawLog := strings.TrimSpace(logBuf.String())
		Expect(rawLog).NotTo(BeEmpty())
		for _, forbidden := range []string{secretToken, "secret-cookie-value", "should_not_log", "node.private.ts.net"} {
			Expect(rawLog).NotTo(ContainSubstring(forbidden))
		}
		var entry requestmeta.RejectionLog
		Expect(json.Unmarshal([]byte(rawLog), &entry)).To(Succeed())
		Expect(entry.RequestID).To(Equal(headerReqID))
		Expect(entry.Status).To(Equal(403))
		Expect(entry.ErrorCode).To(Equal("ORIGIN_REJECTED"))
		Expect(entry.RoutePattern).To(Equal("/api/v1/session"))
		Expect(entry.Ingress).To(Equal("remote"))

		// Cockpit handler also shares outermost request_id and emits ingress="cockpit" on rejection.
		var cockpitLogs bytes.Buffer
		cockpitInner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id, _ := requestmeta.ExistingID(r)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"NOT_FOUND","message":"missing","retryable":false,"details":{}},"request_id":"` + id + `"}`))
		})
		cockpitMW := requestmeta.Middleware(requestmeta.MiddlewareOptions{
			Log:     &cockpitLogs,
			Ingress: func(*http.Request) string { return "cockpit" },
		}, cockpitInner)
		cReq := httptest.NewRequest(http.MethodGet, "http://localhost/api/v1/documents/11111111-1111-4111-8111-111111111111", nil)
		cRec := httptest.NewRecorder()
		cockpitMW.ServeHTTP(cRec, cReq)
		Expect(cRec.Code).To(Equal(http.StatusNotFound))
		var cEntry requestmeta.RejectionLog
		Expect(json.Unmarshal([]byte(strings.TrimSpace(cockpitLogs.String())), &cEntry)).To(Succeed())
		Expect(cEntry.RequestID).To(Equal(cRec.Header().Get("Haeryong-Request-Id")))
		Expect(cEntry.Ingress).To(Equal("cockpit"))
		Expect(cEntry.RoutePattern).To(Equal("/api/v1/documents/{id}"))
	})
})
