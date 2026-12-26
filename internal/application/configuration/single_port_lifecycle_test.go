package configuration

import (
	"context"
	"encoding/json"
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/auth/authtest"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("Headless local-only port, retired-key rejection, and permanent reservations", Label("unit"), func() {
	It("accepts loopback listener port changes and explicitly rejects retired browser and Tailscale exposure keys", func() {
		base := decodeDefault()

		// 1. Change port 9270 -> 9370 succeeds cleanly without browser-only keys.
		portChanged := Merge(base, map[string]any{
			"network": map[string]any{
				"listener": map[string]any{"port": json.Number("9370")},
			},
		})
		Expect(Validate(portChanged)).To(Succeed())

		// 2. All 5 retired keys are explicitly rejected with field-pointed *Error.
		retiredCases := []struct {
			changes map[string]any
			field   string
		}{
			{map[string]any{"network": map[string]any{"remote_enabled": true}}, "/network/remote_enabled"},
			{map[string]any{"network": map[string]any{"external_base_url": "https://node.private.ts.net:9270"}}, "/network/external_base_url"},
			{map[string]any{"network": map[string]any{"allowed_origins": []any{"http://127.0.0.1:9270"}}}, "/network/allowed_origins"},
			{map[string]any{"security": map[string]any{"remember_device_default": false}}, "/security/remember_device_default"},
			{map[string]any{"security": map[string]any{"pairing_expiry_seconds": json.Number("180")}}, "/security/pairing_expiry_seconds"},
		}
		for _, tc := range retiredCases {
			err := Validate(Merge(base, tc.changes))
			var cfgErr *Error
			Expect(errors.As(err, &cfgErr)).To(BeTrue(), "expected *Error for %s", tc.field)
			Expect(cfgErr.Field).To(Equal(tc.field))
			Expect(cfgErr.Reason).To(ContainSubstring("retired"))
		}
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
		polled, err := authtest.IssueOwner(ctx, authSvc, "http://127.0.0.1:9270", "owner-binding-test")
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
			Changes:          map[string]any{"security": map[string]any{"session_idle_seconds": json.Number("1800")}},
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
			Changes:          map[string]any{"security": map[string]any{"session_idle_seconds": json.Number("1800")}},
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

	It("F7 escapes RFC 6901 JSON pointers", func() {
		Expect(EscapeJSONPointerToken("a/b~c")).To(Equal("a~1b~0c"))
		Expect(JSONPointer("a/b~c")).To(Equal("/a~1b~0c"))
		Expect(JSONPointer("scope", "a/b~c")).To(Equal("/scope/a~1b~0c"))
	})
})
