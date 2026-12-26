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
	"haeryong.local/haeryong/internal/application/auth/authtest"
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

		// Issue a second owner session via local-control and revoke it via CLI.
		ctx := context.Background()
		polled, err := authtest.IssueOwner(ctx, f.auth, f.base, "second-device")
		Expect(err).NotTo(HaveOccurred())
		wCLI(f.w, 0, append([]string{"auth", "sessions", "revoke", polled.Session.ID}, flags...)...)
	})

	It("T-017-03-01 and T-017-03-02 apply local port changes, reject reserved/retired keys with exact field+reason across HTTP and CLI, and enforce re-auth on origin change", Label("integration"), func() {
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

		// 1. Port change 9270 -> 9370 succeeds cleanly and projects local endpoint exposure.
		view, err := f.configuration.Read(context.Background(), f.token)
		Expect(err).NotTo(HaveOccurred())
		planFile := path.Join(f.w.MemDir(), "port-change.json")
		Expect(f.w.fs.WriteFile(planFile, []byte(`{"network":{"listener":{"port":9370}}}`), 0o600)).To(Succeed())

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
					Configured string `json:"configured_local_endpoint"`
				} `json:"after"`
			} `json:"exposure"`
		}
		Expect(json.Unmarshal(planned.Data.Result.Impact, &impact)).To(Succeed())
		Expect(impact.Exposure.Changed).To(BeTrue())
		Expect(impact.Exposure.After.Configured).To(Equal("http://127.0.0.1:9370"))

		wCLI(f.w, 0, append([]string{"config", "apply", planned.Data.Result.ID, "--expected-config-revision", strconv.FormatInt(view.ConfigRevision, 10), "--confirmed"}, flags...)...)
		Expect(restarts.Load()).To(Equal(int64(1)))

		view2, err := f.configuration.Read(context.Background(), f.token)
		Expect(err).NotTo(HaveOccurred())

		// 2. Field-level CLI + HTTP diagnostics for reserved ports, ledger port, and retired browser/Tailscale keys.
		badCases := []struct {
			name       string
			payload    string
			wantField  string
			wantReason string
		}{
			{"companion_9271", `{"network":{"listener":{"port":9271}}}`, "/network/listener/port", "port 9271 is permanently reserved for the frozen local Companion origin (http://127.0.0.1:9271); choose an alternate non-privileged port"},
			{"legacy_9272", `{"network":{"listener":{"port":9272}}}`, "/network/listener/port", "port is permanently reserved as a historical renderer origin (9272-9273); choose an alternate non-privileged port"},
			{"ledger_9388", `{"network":{"listener":{"port":9388}}}`, "/network/listener/port", "port 9388 is permanently reserved in origin-state/ledger.json as a historical renderer origin; recover or inspect origin-state/ledger.json or choose an unreserved alternate non-privileged port"},
			{"retired_remote_enabled", `{"network":{"remote_enabled":true}}`, "/network/remote_enabled", ""},
			{"retired_pairing_expiry", `{"security":{"pairing_expiry_seconds":180}}`, "/security/pairing_expiry_seconds", ""},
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

		// 3. HTTP schema validation error (unknown top-level key) preserves exact field + reason.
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

		// 4. Mandatory CLI re-authentication on origin change: credential bound to old origin refuses new origin without sending bearer token.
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

	It("T-015-02-04 evaluates headless doctor states including legacy keys, port mismatch, ledger reservation, and migration notices without Tailscale Serve probes", Label("integration"), func() {
		makeDoctorEnv := func(runtimeEndpoint string, addLegacy bool, notices []map[string]any) doctorEndpoints {
			w := newMemWorld()
			value, err := config.Decode(bytes.NewReader(app.DefaultConfiguration()), "json")
			Expect(err).NotTo(HaveOccurred())
			netCfg := value["network"].(map[string]any)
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
					listener := map[string]any{"endpoint": runtimeEndpoint, "ephemeral_override": ephemeral}
					if len(notices) > 0 {
						listener["migration_notices"] = notices
					}
					_ = json.NewEncoder(rw).Encode(map[string]any{
						"data": map[string]any{
							"config_revision": 3,
							"listener":        listener,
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

		// Clean loopback -> configured/bound/local_delivery=pass.
		clean := makeDoctorEnv("http://127.0.0.1:9270", false, nil)
		Expect(clean.States.Configured.Status).To(Equal("pass"))
		Expect(clean.States.Bound.Status).To(Equal("pass"))
		Expect(clean.States.LocalDelivery.Status).To(Equal("pass"))

		// Legacy renderer_mappings + migration_notices surfaced clearly.
		withNotices := makeDoctorEnv("http://127.0.0.1:9270", true, []map[string]any{
			{"id": "epic-015-headless-config", "removed_keys": []string{"network.remote_enabled"}},
		})
		Expect(withNotices.RendererMappings).To(HaveLen(1))
		Expect(withNotices.RendererMappings[0].Supported).To(BeFalse())
		Expect(hasAnomaly(withNotices, "legacy_deprecated_keys")).To(BeTrue())
		Expect(hasAnomaly(withNotices, "retired_keys_migrated")).To(BeTrue())
		Expect(withNotices.MigrationNotices).To(HaveLen(1))

		// Port mismatch (configured 9270 vs runtime 9490).
		portMismatch := makeDoctorEnv("http://127.0.0.1:9490", false, nil)
		Expect(portMismatch.States.Bound.MatchesConfigured).To(BeFalse())
		Expect(hasAnomaly(portMismatch, "port_mismatch")).To(BeTrue())

		// Ephemeral --port override active while persisted configuredPort is reserved in ledger -> configured fail.
		wPol := newMemWorld()
		wPol.originRecords = func() ([]origins.Record, error) {
			return []origins.Record{{VersionID: "00000000-0000-0000-0000-000000000001", Port: 9270}}, nil
		}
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

	It("F4 remote HTTPS doctor skips CLI-host ledger reads and reports ledger binding mismatch from status", Label("integration"), func() {
		w := newMemWorld()
		var localLedgerCalls atomic.Int64
		w.originRecords = func() ([]origins.Record, error) {
			localLedgerCalls.Add(1)
			return nil, errors.New("cli host ledger must not be read for remote target")
		}
		val, err := config.Decode(bytes.NewReader(app.DefaultConfiguration()), "json")
		Expect(err).NotTo(HaveOccurred())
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
		Expect(checks.Reachability["connected_endpoint"]).To(Equal("verified"))
	})

	It("F7 F9 F5 F6 verifies RFC 6901 schema pointers, Origin header count/empty-first rejection, composed single-line cockpit logging, localcontrol early rejection, and non-replayed fresh source errors", Label("integration"), func() {
		f := newCommandFixture(GinkgoT())
		ctx := context.Background()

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
