package configuration

import (
	"context"
	"encoding/json"
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("Single-port configurable port, Tailscale ON/OFF, legacy migration, and permanent reservations", Label("unit"), func() {
	It("auto-reconciles allowed_origins across port change and Tailscale ON/OFF without requiring manual allowed_origins", func() {
		base := decodeDefault()

		// 1. Change port 9270 -> 9370 while Tailscale OFF.
		portChanged := Merge(base, map[string]any{
			"network": map[string]any{
				"listener": map[string]any{"port": json.Number("9370")},
			},
		})
		Expect(Validate(portChanged)).To(Succeed())
		Expect(ValidateSinglePortAlignment(portChanged, false)).To(Succeed())
		net1 := portChanged["network"].(map[string]any)
		Expect(net1["allowed_origins"]).To(Equal([]any{"http://127.0.0.1:9370"}))

		// 2. Enable Tailscale ON with uppercase host matching port 9370 -> normalized + auto-reconciled.
		tailscaleOn := Merge(portChanged, map[string]any{
			"network": map[string]any{
				"remote_enabled":    true,
				"external_base_url": "https://Node.Private.TS.Net:9370",
			},
		})
		Expect(Validate(tailscaleOn)).To(Succeed())
		Expect(ValidateSinglePortAlignment(tailscaleOn, false)).To(Succeed())
		net2 := tailscaleOn["network"].(map[string]any)
		Expect(net2["external_base_url"]).To(Equal("https://node.private.ts.net:9370"))
		Expect(net2["allowed_origins"]).To(Equal([]any{"http://127.0.0.1:9370", "https://node.private.ts.net:9370"}))

		// 3. Toggle Tailscale OFF -> drops external origin cleanly from allowed_origins.
		tailscaleOff := Merge(tailscaleOn, map[string]any{
			"network": map[string]any{
				"remote_enabled":    false,
				"external_base_url": nil,
			},
		})
		Expect(Validate(tailscaleOff)).To(Succeed())
		Expect(ValidateSinglePortAlignment(tailscaleOff, false)).To(Succeed())
		net3 := tailscaleOff["network"].(map[string]any)
		Expect(net3["allowed_origins"]).To(Equal([]any{"http://127.0.0.1:9370"}))
	})

	It("loads legacy :443+:9270 and renderer_mappings profiles while enforcing single-port alignment on new/modified network endpoints", func() {
		legacy := decodeDefault()
		netCfg := legacy["network"].(map[string]any)
		netCfg["remote_enabled"] = true
		netCfg["external_base_url"] = "https://legacy.private.ts.net"
		netCfg["allowed_origins"] = []any{"http://127.0.0.1:9270", "https://legacy.private.ts.net"}
		netCfg["renderer_pool"] = map[string]any{"base_port": json.Number("9350"), "count": json.Number("4")}
		netCfg["renderer_mappings"] = []any{map[string]any{
			"version_id":   "00000000-0000-0000-0000-000000000001",
			"origin":       "https://legacy.private.ts.net:9361",
			"upstream":     "http://127.0.0.1:9361",
			"reassignable": false,
		}}

		// Legacy profile remains loadable and unrelated edits stay valid.
		Expect(Validate(legacy)).To(Succeed())
		Expect(ValidateSinglePortAlignment(legacy, true)).To(Succeed())
		unrelated := Merge(legacy, map[string]any{
			"security": map[string]any{"pairing_expiry_seconds": json.Number("180")},
		})
		Expect(networkEndpointChanged(legacy, unrelated)).To(BeFalse())
		Expect(ValidateSinglePortAlignment(unrelated, !networkEndpointChanged(legacy, unrelated))).To(Succeed())

		// Any new/modified network endpoint requires ext_port == listener_port.
		mismatched := Merge(decodeDefault(), map[string]any{
			"network": map[string]any{
				"remote_enabled":    true,
				"external_base_url": "https://node.private.ts.net:9443",
			},
		})
		Expect(networkEndpointChanged(decodeDefault(), mismatched)).To(BeTrue())
		err := ValidateSinglePortAlignment(mismatched, false)
		var cfgErr *Error
		Expect(errors.As(err, &cfgErr)).To(BeTrue())
		Expect(cfgErr.Field).To(Equal("/network/external_base_url"))
		Expect(cfgErr.Reason).To(ContainSubstring("9443"))
		Expect(cfgErr.Reason).To(ContainSubstring("9270"))
	})

	It("rejects WHATWG shorthand/hex IPv4, invalid LDH hosts, control characters, and normalizes IPv6 literals", func() {
		badURLs := []string{
			"https://100.64.1:9270",
			"https://127.1:9270",
			"https://0x7f000001:9270",
			"https://100.64.1.0x:9270",
			"https://100.64.1.0X:9270",
			"https://bad_host.ts.net:9270",
			"https://-leading.ts.net:9270",
			"https://node.ts.net::9270",
			"https://node.ts.net:9270\n",
			"https://node.ts.net:9270/path",
		}
		for _, raw := range badURLs {
			val := decodeDefault()
			netCfg := val["network"].(map[string]any)
			netCfg["remote_enabled"] = true
			netCfg["external_base_url"] = raw
			netCfg["allowed_origins"] = []any{"http://127.0.0.1:9270"}
			err := Validate(val)
			Expect(err).To(HaveOccurred(), "expected rejection for %q", raw)
			var cfgErr *Error
			Expect(errors.As(err, &cfgErr)).To(BeTrue(), "expected *Error for %q", raw)
			Expect(cfgErr.Field).To(Equal("/network/external_base_url"), "expected field pointer for %q", raw)
			Expect(cfgErr.Reason).NotTo(ContainSubstring("does not match allowed types"), "expected concrete reason for %q", raw)
		}

		// Canonical IPv6 compression succeeds and reconciles allowed_origins.
		v6 := Merge(decodeDefault(), map[string]any{
			"network": map[string]any{
				"listener":          map[string]any{"port": json.Number("9370")},
				"remote_enabled":    true,
				"external_base_url": "https://[fd7a:0000:0000:0000::1]:9370",
			},
		})
		Expect(Validate(v6)).To(Succeed())
		Expect(ValidateSinglePortAlignment(v6, false)).To(Succeed())
		Expect(v6["network"].(map[string]any)["external_base_url"]).To(Equal("https://[fd7a::1]:9370"))
		Expect(v6["network"].(map[string]any)["allowed_origins"]).To(Equal([]any{"http://127.0.0.1:9370", "https://[fd7a::1]:9370"}))
	})

	It("enforces permanent reservation of 9271, 9272-9273, and origin-state/ledger.json entries with recovery guidance", func() {
		for _, port := range []int{9271, 9272, 9273} {
			err := ValidateReservedPort(port)
			var cfgErr *Error
			Expect(errors.As(err, &cfgErr)).To(BeTrue())
			Expect(cfgErr.Field).To(Equal("/network/listener/port"))
			Expect(cfgErr.Reason).To(ContainSubstring("permanently reserved"))

			val := Merge(decodeDefault(), map[string]any{
				"network": map[string]any{
					"listener": map[string]any{"port": json.Number(json.Number(string(rune('0'+port/1000)) + string(rune('0'+(port/100)%10)) + string(rune('0'+(port/10)%10)) + string(rune('0'+port%10))))},
				},
			})
			valErr := Validate(val)
			var vErr *Error
			Expect(errors.As(valErr, &vErr)).To(BeTrue())
			Expect(vErr.Field).To(Equal("/network/listener/port"))
		}

		records := []origins.Record{
			{
				VersionID:       "00000000-0000-0000-0000-000000000001",
				Port:            9388,
				ExternalOrigins: []string{"https://old.private.ts.net:9389", "https://[fd7a::9]:9390"},
			},
		}

		// Loopback ledger port conflict -> /network/listener/port
		err := ValidatePortAgainstLedger(9388, records)
		var cfgErr *Error
		Expect(errors.As(err, &cfgErr)).To(BeTrue())
		Expect(cfgErr.Field).To(Equal("/network/listener/port"))
		Expect(cfgErr.Reason).To(ContainSubstring("origin-state/ledger.json"))

		svc := &Service{
			OriginRecords: func() ([]origins.Record, error) { return records, nil },
		}

		// External HTTPS ledger conflict -> /network/external_base_url
		extConflict := Merge(decodeDefault(), map[string]any{
			"network": map[string]any{
				"listener":          map[string]any{"port": json.Number("9389")},
				"remote_enabled":    true,
				"external_base_url": "https://old.private.ts.net:9389",
			},
		})
		Expect(Validate(extConflict)).To(Succeed())
		err = svc.ValidateRuntimeOrigins(extConflict)
		Expect(errors.As(err, &cfgErr)).To(BeTrue())
		Expect(cfgErr.Field).To(Equal("/network/external_base_url"))
		Expect(cfgErr.Reason).To(ContainSubstring("origin-state/ledger.json"))

		// IPv6 canonicalized external HTTPS ledger conflict -> /network/external_base_url
		extV6Conflict := Merge(decodeDefault(), map[string]any{
			"network": map[string]any{
				"listener":          map[string]any{"port": json.Number("9390")},
				"remote_enabled":    true,
				"external_base_url": "https://[fd7a:0:0:0::9]:9390",
			},
		})
		Expect(Validate(extV6Conflict)).To(Succeed())
		err = svc.ValidateRuntimeOrigins(extV6Conflict)
		Expect(errors.As(err, &cfgErr)).To(BeTrue())
		Expect(cfgErr.Field).To(Equal("/network/external_base_url"))

		// Missing/corrupt ledger returns *Error with recovery guidance AND preserves errors.Is.
		sentinel := errors.New("corrupt ledger file")
		brokenSvc := &Service{
			OriginRecords: func() ([]origins.Record, error) { return nil, sentinel },
		}
		portChange := Merge(decodeDefault(), map[string]any{
			"network": map[string]any{
				"listener": map[string]any{"port": json.Number("9370")},
			},
		})
		err = brokenSvc.ValidateRuntimeOrigins(portChange)
		Expect(errors.Is(err, sentinel)).To(BeTrue())
		Expect(errors.As(err, &cfgErr)).To(BeTrue())
		Expect(cfgErr.Field).To(Equal("/network/listener/port"))
		Expect(cfgErr.Reason).To(ContainSubstring("origin-state/ledger.json"))
	})

	It("F1 verifies persisted origin_ledger_binding fail-closed even on port 9270 while allowing fresh unbound profiles", func() {
		ctx := context.Background()
		freshStore := storagetest.New()
		freshSvc := &Service{
			Store:         freshStore,
			OriginRecords: func() ([]origins.Record, error) { return nil, nil },
			OriginBindingMatch: func([]byte) error {
				return &origins.Error{Reason: origins.ReasonCorruptState}
			},
		}
		// Fresh profile with NO origin_ledger_binding starts cleanly on default port 9270.
		Expect(freshSvc.ValidateStoredRuntimeOrigins(ctx, decodeDefault())).To(Succeed())
		Expect(freshSvc.InspectOriginLedger(ctx).Status).To(Equal("uninitialized"))

		// Persist an origin_ledger_binding row for the library.
		health, err := freshStore.Health(ctx)
		Expect(err).NotTo(HaveOccurred())
		bindingBytes := []byte(`{"ledger_id":"00000000-0000-4000-8000-00000000abcd","path":"/mem/origin-state/ledger.json"}`)
		Expect(freshStore.Write(ctx, func(tx storage.WriteTx) error {
			_, err := tx.MutateResource(domain.Resource{Kind: "origin_ledger_binding", ID: health.Library.ID, Value: bindingBytes}, 0, "origin.bound")
			return err
		})).To(Succeed())

		// (a) Missing ledger+marker: OriginRecords returns (nil, nil), but OriginBindingMatch fails -> MUST fail closed on port 9270!
		err = freshSvc.ValidateStoredRuntimeOrigins(ctx, decodeDefault())
		Expect(err).To(HaveOccurred())
		var cfgErr *Error
		Expect(errors.As(err, &cfgErr)).To(BeTrue())
		Expect(cfgErr.Field).To(Equal("/network/listener/port"))
		Expect(cfgErr.Reason).To(ContainSubstring("origin_ledger_binding"))
		Expect(freshSvc.InspectOriginLedger(ctx).Status).To(Equal("missing_or_mismatched"))

		// (b) Swapped/mismatched ledger ID/path -> MUST fail closed on port 9270!
		freshSvc.OriginBindingMatch = func([]byte) error {
			return &origins.Error{Reason: origins.ReasonBindingMismatch}
		}
		err = freshSvc.ValidateStoredRuntimeOrigins(ctx, decodeDefault())
		Expect(err).To(HaveOccurred())
		Expect(freshSvc.InspectOriginLedger(ctx).Status).To(Equal("missing_or_mismatched"))

		// (c) Matching binding succeeds and reports ok.
		freshSvc.OriginBindingMatch = func(got []byte) error {
			Expect(got).To(Equal(bindingBytes))
			return nil
		}
		Expect(freshSvc.ValidateStoredRuntimeOrigins(ctx, decodeDefault())).To(Succeed())
		Expect(freshSvc.InspectOriginLedger(ctx).Status).To(Equal("ok"))

		// (d) Direct negative regression on Service.Plan() and Service.Commit() with mismatched origin_ledger_binding.
		authSvc := appauth.New(freshStore)
		pair, err := authSvc.CreatePairing(ctx, "http://127.0.0.1:9270", "owner-binding-test", "fixture")
		Expect(err).NotTo(HaveOccurred())
		opID, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		_, err = authSvc.BootstrapDecide(ctx, domain.PairingDecision{ID: pair.ID, Code: pair.Code, Origin: pair.Origin, ETag: pair.ETag, OperationID: opID, Action: "approve"})
		Expect(err).NotTo(HaveOccurred())
		polled, err := authSvc.Poll(ctx, pair.ID, pair.PollingSecret, pair.Origin)
		Expect(err).NotTo(HaveOccurred())

		cfgSvc := New(freshStore, authSvc, nil)
		cfgSvc.OriginRecords = func() ([]origins.Record, error) { return nil, nil }
		cfgSvc.OriginBindingMatch = func([]byte) error { return &origins.Error{Reason: origins.ReasonBindingMismatch} }
		view, err := cfgSvc.Read(ctx, polled.Token)
		Expect(err).NotTo(HaveOccurred())

		// Service.Plan() MUST fail closed even on an unrelated security edit when persisted binding mismatches!
		_, err = cfgSvc.Plan(ctx, polled.Token, "", PlanRequest{
			Scope:            Scope{Kind: "library"},
			ExpectedRevision: view.ConfigRevision,
			Changes:          map[string]any{"security": map[string]any{"pairing_expiry_seconds": json.Number("180")}},
		})
		Expect(err).To(HaveOccurred())
		Expect(errors.As(err, &cfgErr)).To(BeTrue())
		Expect(cfgErr.Field).To(Equal("/network/listener/port"))
		Expect(cfgErr.Reason).To(ContainSubstring("origin_ledger_binding"))

		// Plan succeeds while binding is valid, then ledger vanishes/mismatches BEFORE Commit() -> Service.Commit() MUST fail closed!
		cfgSvc.OriginBindingMatch = func([]byte) error { return nil }
		planResp, err := cfgSvc.Plan(ctx, polled.Token, "", PlanRequest{
			Scope:            Scope{Kind: "library"},
			ExpectedRevision: view.ConfigRevision,
			Changes:          map[string]any{"security": map[string]any{"pairing_expiry_seconds": json.Number("180")}},
		})
		Expect(err).NotTo(HaveOccurred())
		var planned struct {
			ID string `json:"plan_id"`
		}
		Expect(json.Unmarshal(planResp.Body, &planned)).To(Succeed())

		cfgSvc.OriginBindingMatch = func([]byte) error { return &origins.Error{Reason: origins.ReasonCorruptState} }
		_, err = cfgSvc.Commit(ctx, polled.Token, planned.ID, "", CommitRequest{ExpectedRevision: view.ConfigRevision, Confirmed: true})
		Expect(err).To(HaveOccurred())
		Expect(errors.As(err, &cfgErr)).To(BeTrue())
		Expect(cfgErr.Field).To(Equal("/network/listener/port"))
		Expect(cfgErr.Reason).To(ContainSubstring("origin_ledger_binding"))
	})

	It("F2 canonicalizes explicit mixed-case allowed_origins on Merge, rejects trailing colon in CanonicalOrigin, and escapes RFC 6901 JSON pointers", func() {
		merged := Merge(decodeDefault(), map[string]any{
			"network": map[string]any{
				"remote_enabled":    true,
				"external_base_url": "https://Node.Private.TS.Net:9270",
				"allowed_origins":   []any{"http://127.0.0.1:9270", "https://Node.Private.TS.Net:9270"},
			},
		})
		Expect(Validate(merged)).To(Succeed())
		netCfg := merged["network"].(map[string]any)
		Expect(netCfg["external_base_url"]).To(Equal("https://node.private.ts.net:9270"))
		Expect(netCfg["allowed_origins"]).To(Equal([]any{"http://127.0.0.1:9270", "https://node.private.ts.net:9270"}))

		// Trailing colon is strictly rejected by config format validation on both external_base_url and explicit allowed_origins.
		trailingColon := Merge(decodeDefault(), map[string]any{
			"network": map[string]any{
				"remote_enabled":    true,
				"external_base_url": "https://node.private.ts.net:",
				"allowed_origins":   []any{"http://127.0.0.1:9270", "https://node.private.ts.net:"},
			},
		})
		Expect(Validate(trailingColon)).To(HaveOccurred())

		// F7: RFC 6901 escaping (~ -> ~0, / -> ~1).
		Expect(EscapeJSONPointerToken("a/b~c")).To(Equal("a~1b~0c"))
		Expect(JSONPointer("a/b~c")).To(Equal("/a~1b~0c"))
		Expect(JSONPointer("scope", "a/b~c")).To(Equal("/scope/a~1b~0c"))
	})
})
