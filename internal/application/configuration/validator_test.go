package configuration

import (
	"bytes"
	"encoding/json"

	"fmt"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/tests/contracts"
	"math"
	"reflect"
	"strings"
)

var _ = It("TestSchemaClosureMatchesSelectedMachineAuthority", Label("unit"), func() {

	var schema struct {
		Defs map[string]any `json:"$defs"`
	}
	{
		e := json.Unmarshal([]byte(contracts.Schema), &schema)
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

	for name, v := range definitions {
		want := schema.Defs[name]
		if name == "config" {
			// Option A (EPIC-015): tests/contracts/schema.json remains frozen for the Gul
			// E32-T3 SHA-256 pin; embedded configuration schema strips only the 5 retired
			// browser/Tailscale keys.
			raw, err := json.Marshal(want)
			Expect(err).NotTo(HaveOccurred())
			var projected map[string]any
			Expect(json.Unmarshal(raw, &projected)).To(Succeed())
			filterRequired := func(obj map[string]any, drop ...string) {
				dropped := map[string]bool{}
				for _, k := range drop {
					dropped[k] = true
				}
				var kept []any
				for _, item := range obj["required"].([]any) {
					if !dropped[item.(string)] {
						kept = append(kept, item)
					}
				}
				obj["required"] = kept
			}
			props := projected["properties"].(map[string]any)
			netObj := props["network"].(map[string]any)
			netProps := netObj["properties"].(map[string]any)
			delete(netProps, "remote_enabled")
			delete(netProps, "external_base_url")
			delete(netProps, "allowed_origins")
			filterRequired(netObj, "remote_enabled", "external_base_url", "allowed_origins")
			secObj := props["security"].(map[string]any)
			secProps := secObj["properties"].(map[string]any)
			delete(secProps, "remember_device_default")
			delete(secProps, "pairing_expiry_seconds")
			filterRequired(secObj, "remember_device_default", "pairing_expiry_seconds")
			want = projected
		}
		Expect(!reflect.DeepEqual(v, want)).To(BeFalse(), func() string { return fmt.Sprintf("embedded selected definition changed: %s", name) })
	}
})
var _ = It("TestJSONYAMLShareStrictEffectiveValidator", Label("unit"), func() {

	original, e := Decode(bytes.NewReader(app.DefaultConfiguration()), "json")
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	{

		e = Validate(original)
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

	yamlBytes, e := EncodeYAML(original)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	fromYAML, e := Decode(bytes.NewReader(yamlBytes), "yaml")
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	{

		e = Validate(fromYAML)
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}
	Expect(!reflect.DeepEqual(original, fromYAML)).To(BeFalse(), func() string { return fmt.Sprint("JSON/YAML semantic values differ") })

	for _, bad := range []string{"a: 1\na: 2\n", "a: &v hi\nb: *v\n", "a: !!str hi\n", "a: !custom hi\n", "a: 1\n---\na: 2\n", "a: {<<: {b: 1}}\n"} {
		{
			_, e = Decode(strings.NewReader(bad), "yaml")
			Expect(e == nil).To(BeFalse(), func() string { return fmt.Sprintf("unsafe YAML accepted: %q", bad) })
		}

	}
	{
		_, e = Decode(strings.NewReader(`{"network":{},"network":{}}`), "json")
		Expect(e == nil).To(BeFalse(), func() string { return fmt.Sprint("duplicate JSON accepted") })
	}

	for _, change := range []map[string]any{
		{"size_limit": json.Number("1")},
		{"security": map[string]any{"session_idle_seconds": json.Number("0")}},
		{"security": map[string]any{"remember_device_default": false}},
		{"security": map[string]any{"pairing_expiry_seconds": json.Number("300")}},
		{"network": map[string]any{"remote_enabled": true}},
		{"network": map[string]any{"external_base_url": "https://node.private:9270"}},
		{"network": map[string]any{"allowed_origins": []any{"http://127.0.0.1:9270"}}},
		{"network": map[string]any{"listener": map[string]any{"port": json.Number("1023")}}},
		{"maintenance": map[string]any{"schedule": map[string]any{"mode": "calendar", "cron": "99 * * * *"}}},
		{"retention": map[string]any{"trash": "0d"}},
	} {
		{
			e = Validate(Merge(original, change))
			Expect(e == nil).To(BeFalse(), func() string { return fmt.Sprintf("invalid change accepted: %v", change) })
		}

	}
	valid := Merge(original, map[string]any{"security": map[string]any{"session_idle_seconds": json.Number("1800")}, "maintenance": map[string]any{"schedule": map[string]any{"mode": "calendar", "cron": "*/5 0-23 * * 0,6"}}})
	{
		e = Validate(valid)
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

})
var _ = It("TestIntegerLexemesAndExplicitIANATimezones", Label("unit"), func() {

	for _, format := range []string{"json", "yaml"} {
		for _, lexeme := range []string{"20.0", "2e1"} {
			raw := `{"maintenance":{"max_provider_attempts_per_run":` + lexeme + `}}`
			if format == "yaml" {
				raw = "maintenance:\n  max_provider_attempts_per_run: " + lexeme + "\n"
			}
			change, e := Decode(strings.NewReader(raw), format)
			if e != nil {
				continue
			}
			base, e := Decode(bytes.NewReader(app.DefaultConfiguration()), "json")
			Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
			{

				e = Validate(Merge(base, change))
				Expect(e == nil).To(BeFalse(), func() string { return fmt.Sprintf("non-integer %s lexeme accepted: %s", format, lexeme) })
			}

		}
		for _, zone := range []string{"Local", "UTC", "Asia/Seoul"} {
			raw := `{"maintenance":{"schedule":{"timezone":"` + zone + `"}}}`
			if format == "yaml" {
				raw = "maintenance:\n  schedule:\n    timezone: " + zone + "\n"
			}
			change, e := Decode(strings.NewReader(raw), format)
			Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

			base, e := Decode(bytes.NewReader(app.DefaultConfiguration()), "json")
			Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

			value := Merge(base, change)
			e = Validate(value)
			if zone == "Local" {
				Expect(e == nil).To(BeFalse(), func() string { return fmt.Sprint("host-local timezone accepted as explicit IANA zone", format) })

				continue
			}
			Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(zone, e) })

			exported, e := EncodeYAML(value)
			Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

			roundtrip, e := Decode(bytes.NewReader(exported), "yaml")
			Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
			{

				e = Validate(roundtrip)
				Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
			}

		}
	}
})

var _ = It("TestScheduleOverrideMergeResetAndRetentionActionValidation", Label("unit"), func() {
	pid := "00000000-0000-0000-0000-000000000001"
	base := decodeDefault()

	// Library interval schedule with interval_seconds=3600
	libInterval := Merge(base, map[string]any{
		"maintenance": map[string]any{
			"schedule": map[string]any{
				"mode":             "interval",
				"interval_seconds": json.Number("3600"),
			},
		},
	})
	Expect(Validate(libInterval)).To(Succeed())

	// Project override switching to calendar without repeating interval_seconds:null succeeds
	projCal := Merge(libInterval, map[string]any{
		"projects": map[string]any{
			pid: map[string]any{
				"maintenance": map[string]any{
					"schedule": map[string]any{
						"mode":     "calendar",
						"cron":     "0 3 * * *",
						"timezone": "UTC",
					},
					"depth": "full_scope",
					"auto_apply": map[string]any{
						"backlink_index_repair": "auto",
						"related_explanation":   "auto",
						"topic_assignment":      "auto",
						"freshness_assessment":  "auto",
					},
					"content_generation": "draft",
				},
			},
		},
	})
	Expect(Validate(projCal)).To(Succeed())

	// Project override switching to manual without repeating cron:null succeeds
	projManual := Merge(projCal, map[string]any{
		"projects": map[string]any{
			pid: map[string]any{
				"maintenance": map[string]any{
					"schedule": map[string]any{
						"mode": "manual",
					},
				},
			},
		},
	})
	Expect(Validate(projManual)).To(Succeed())

	// Unrelated project edit while overridden preserves explicit schedule override
	projKeepOverride := Merge(projManual, map[string]any{
		"projects": map[string]any{
			pid: map[string]any{
				"maintenance": map[string]any{
					"depth": "deep_semantic",
				},
			},
		},
	})
	Expect(Validate(projKeepOverride)).To(Succeed())
	pm := projKeepOverride["projects"].(map[string]any)[pid].(map[string]any)["maintenance"].(map[string]any)
	Expect(pm["schedule"]).NotTo(BeNil())
	Expect(pm["depth"]).To(Equal("deep_semantic"))

	// Explicit project schedule:null resets to library inheritance while preserving sibling fields (EEP-T01-01)
	projReset := Merge(projKeepOverride, map[string]any{
		"projects": map[string]any{
			pid: map[string]any{
				"maintenance": map[string]any{
					"schedule": nil,
				},
			},
		},
	})
	Expect(Validate(projReset)).To(Succeed())
	pmAfterReset := projReset["projects"].(map[string]any)[pid].(map[string]any)["maintenance"].(map[string]any)
	_, hasSched := pmAfterReset["schedule"]
	Expect(hasSched).To(BeFalse())
	Expect(pmAfterReset["depth"]).To(Equal("deep_semantic"))

	// Unrelated project edit while inheriting does not freeze library schedule onto project
	projUnrelatedWhileInheriting := Merge(projReset, map[string]any{
		"projects": map[string]any{
			pid: map[string]any{
				"maintenance": map[string]any{
					"content_generation": "propose",
				},
			},
		},
	})
	Expect(Validate(projUnrelatedWhileInheriting)).To(Succeed())
	_, hasSchedAfterUnrelated := projUnrelatedWhileInheriting["projects"].(map[string]any)[pid].(map[string]any)["maintenance"].(map[string]any)["schedule"]
	Expect(hasSchedAfterUnrelated).To(BeFalse())

	// Q2: no-op reset on a project without prior settings does not create empty project or maintenance state
	otherPID := "00000000-0000-0000-0000-000000000002"
	noopReset := Merge(base, map[string]any{
		"projects": map[string]any{
			otherPID: map[string]any{
				"maintenance": map[string]any{
					"schedule": nil,
				},
			},
		},
	})
	Expect(Validate(noopReset)).To(Succeed())
	_, hasOther := noopReset["projects"].(map[string]any)[otherPID]
	Expect(hasOther).To(BeFalse())

	// Negative cases: root schedule:null, explicit conflicting schedule fields, invalid action modes, and zero/unitless retention durations
	for _, invalidPatch := range []map[string]any{
		{"maintenance": map[string]any{"schedule": nil}},
		{"maintenance": map[string]any{"schedule": map[string]any{"mode": "manual", "interval_seconds": json.Number("300")}}},
		{"maintenance": map[string]any{"schedule": map[string]any{"mode": "interval", "interval_seconds": json.Number("300"), "cron": "0 3 * * *"}}},
		{"maintenance": map[string]any{"schedule": map[string]any{"mode": "calendar", "interval_seconds": json.Number("300"), "cron": "0 3 * * *"}}},
		{"maintenance": map[string]any{"schedule": map[string]any{"mode": "interval", "interval_seconds": json.Number("59")}}},
		{"projects": map[string]any{pid: map[string]any{"maintenance": map[string]any{"schedule": map[string]any{"mode": "manual", "cron": "0 3 * * *"}}}}},
		{"maintenance": map[string]any{"schedule": map[string]any{"mode": "calendar", "cron": "+5 * * * *"}}},
		{"maintenance": map[string]any{"schedule": map[string]any{"mode": "calendar", "cron": "*/0 * * * *"}}},
		{"maintenance": map[string]any{"schedule": map[string]any{"mode": "calendar", "cron": "*/99999999999999999999999999999 * * * *"}}},
		{"maintenance": map[string]any{"schedule": map[string]any{"mode": "calendar", "cron": "5/-1 * * * *"}}},
		{"maintenance": map[string]any{"schedule": map[string]any{"mode": "calendar", "cron": "10-5 * * * *"}}},
		{"maintenance": map[string]any{"auto_apply": map[string]any{"freshness_assessment": "invalid"}}},
		{"maintenance": map[string]any{"content_generation": "auto"}},
		{"retention": map[string]any{"trash": "0"}},
		{"retention": map[string]any{"backups": "0s"}},
		{"retention": map[string]any{"completed_job_detail": "0d"}},
		{"retention": map[string]any{"diagnostic_data": "-5d"}},
		{"retention": map[string]any{"trash": "30"}},
	} {
		beforeCanonical := Canonical(libInterval)
		Expect(Validate(Merge(libInterval, invalidPatch))).To(HaveOccurred(), fmt.Sprintf("expected error for patch %v", invalidPatch))
		Expect(Canonical(libInterval)).To(Equal(beforeCanonical))
	}

	// EE-T02-R01: previously admitted cron expressions ('5/15 * * * *', '*/61 * * * *', huge strconv.Atoi step) remain valid
	for _, validCron := range []string{
		"5/15 * * * *",
		"*/61 * * * *",
		"0-30/15 1/6 * * 1-5/2",
		fmt.Sprintf("5/%d * * * *", math.MaxInt),
	} {
		patched := Merge(libInterval, map[string]any{
			"maintenance": map[string]any{
				"schedule": map[string]any{
					"mode":     "calendar",
					"cron":     validCron,
					"timezone": "UTC",
				},
			},
		})
		Expect(Validate(patched)).To(Succeed(), fmt.Sprintf("expected valid cron %q to succeed", validCron))
	}
})

var _ = It("TASK-017-02 permanently reserves frozen Companion port 9271 and legacy ports 9272..9273 on network.listener.port", Label("unit"), func() {
	base, err := Decode(bytes.NewReader(app.DefaultConfiguration()), "json")
	Expect(err).NotTo(HaveOccurred())
	for _, reservedPort := range []string{"9271", "9272", "9273"} {
		candidate := Merge(base, map[string]any{
			"network": map[string]any{
				"listener": map[string]any{
					"port": json.Number(reservedPort),
				},
			},
		})
		Expect(Validate(candidate)).To(HaveOccurred(), "port %s must remain permanently reserved", reservedPort)
	}
})
