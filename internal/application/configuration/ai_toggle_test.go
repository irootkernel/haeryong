package configuration

import (
	"bytes"
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/tests/contracts"
)

var _ = It("TestDefaultsAIEnabledAndContractParity", Label("unit"), func() {
	embedded := app.DefaultConfiguration()
	Expect(bytes.HasSuffix(embedded, []byte("\n"))).To(BeTrue())

	decoded, err := Decode(bytes.NewReader(embedded), "json")
	Expect(err).NotTo(HaveOccurred())
	Expect(Validate(decoded)).To(Succeed())
	Expect(AIEnabled(decoded)).To(BeFalse())
	Expect(decoded["ai"]).To(Equal(map[string]any{"enabled": false}))

	var schema struct {
		Defs map[string]struct {
			Properties map[string]any `json:"properties"`
		} `json:"$defs"`
	}
	Expect(json.Unmarshal([]byte(contracts.Schema), &schema)).To(Succeed())
	Expect(schema.Defs["config"].Properties).To(HaveKey("ai"))
	aiSchema, ok := schema.Defs["config"].Properties["ai"].(map[string]any)
	Expect(ok).To(BeTrue())
	Expect(aiSchema["type"]).To(Equal("object"))
	Expect(aiSchema["required"]).To(Equal([]any{"enabled"}))
	Expect(aiSchema["additionalProperties"]).To(Equal(false))
	aiProps, ok := aiSchema["properties"].(map[string]any)
	Expect(ok).To(BeTrue())
	Expect(aiProps).To(HaveKeyWithValue("enabled", map[string]any{"type": "boolean"}))
	Expect(aiProps).To(HaveKey("dolgorae"))
	Expect(aiProps).To(HaveKey("providers"))
	Expect(aiProps).To(HaveKey("defaults"))
	Expect(aiProps).To(HaveKey("gate_approvals"))
})

var _ = It("TestAIEnabledHelperAndLegacyCompatibility", Label("unit"), func() {
	Expect(AIEnabled(nil)).To(BeFalse())
	Expect(AIEnabled(map[string]any{})).To(BeFalse())
	Expect(AIEnabled(map[string]any{"ai": nil})).To(BeFalse())
	Expect(AIEnabled(map[string]any{"ai": "yes"})).To(BeFalse())
	Expect(AIEnabled(map[string]any{"ai": map[string]any{}})).To(BeFalse())
	Expect(AIEnabled(map[string]any{"ai": map[string]any{"enabled": "true"}})).To(BeFalse())
	Expect(AIEnabled(map[string]any{"ai": map[string]any{"enabled": false}})).To(BeFalse())
	Expect(AIEnabled(map[string]any{"ai": map[string]any{"enabled": true}})).To(BeTrue())

	// Legacy profiles omitting the top-level ai key remain valid in JSON and YAML
	// and safely resolve to AIEnabled == false without storage migration.
	legacy := decodeDefault()
	delete(legacy, "ai")
	Expect(Validate(legacy)).To(Succeed())
	Expect(AIEnabled(legacy)).To(BeFalse())

	legacyJSON, err := Decode(bytes.NewReader(Canonical(legacy)), "json")
	Expect(err).NotTo(HaveOccurred())
	Expect(Validate(legacyJSON)).To(Succeed())
	_, hasAI := legacyJSON["ai"]
	Expect(hasAI).To(BeFalse())
	Expect(AIEnabled(legacyJSON)).To(BeFalse())

	legacyYAML, err := EncodeYAML(legacy)
	Expect(err).NotTo(HaveOccurred())
	legacyFromYAML, err := Decode(bytes.NewReader(legacyYAML), "yaml")
	Expect(err).NotTo(HaveOccurred())
	Expect(Validate(legacyFromYAML)).To(Succeed())
	_, hasAIYAML := legacyFromYAML["ai"]
	Expect(hasAIYAML).To(BeFalse())
	Expect(AIEnabled(legacyFromYAML)).To(BeFalse())

	for _, enabled := range []bool{false, true} {
		cfg := Merge(decodeDefault(), map[string]any{"ai": map[string]any{"enabled": enabled}})
		Expect(Validate(cfg)).To(Succeed())
		Expect(AIEnabled(cfg)).To(Equal(enabled))

		rawJSON := Canonical(cfg)
		fromJSON, err := Decode(bytes.NewReader(rawJSON), "json")
		Expect(err).NotTo(HaveOccurred())
		Expect(Validate(fromJSON)).To(Succeed())
		Expect(AIEnabled(fromJSON)).To(Equal(enabled))

		rawYAML, err := EncodeYAML(cfg)
		Expect(err).NotTo(HaveOccurred())
		fromYAML, err := Decode(bytes.NewReader(rawYAML), "yaml")
		Expect(err).NotTo(HaveOccurred())
		Expect(Validate(fromYAML)).To(Succeed())
		Expect(AIEnabled(fromYAML)).To(Equal(enabled))
	}

	// Merging an empty ai patch onto a config that already sets ai.enabled keeps it intact.
	noop := Merge(decodeDefault(), map[string]any{"ai": map[string]any{}})
	Expect(Validate(noop)).To(Succeed())
	Expect(noop["ai"]).To(Equal(map[string]any{"enabled": false}))
	Expect(AIEnabled(noop)).To(BeFalse())

	enabledBase := Merge(decodeDefault(), map[string]any{"ai": map[string]any{"enabled": true}})
	noopEnabled := Merge(enabledBase, map[string]any{"ai": map[string]any{}})
	Expect(Validate(noopEnabled)).To(Succeed())
	Expect(noopEnabled["ai"]).To(Equal(map[string]any{"enabled": true}))
	Expect(AIEnabled(noopEnabled)).To(BeTrue())
})

var _ = It("TestAIValidationRejectsInvalidValuesAndProjectScope", Label("unit"), func() {
	base := decodeDefault()
	legacy := decodeDefault()
	delete(legacy, "ai")

	cases := []struct {
		name  string
		cfg   map[string]any
		field string
	}{
		{
			name:  "ai null",
			cfg:   Merge(base, map[string]any{"ai": nil}),
			field: "/ai",
		},
		{
			name:  "ai empty object on legacy base",
			cfg:   Merge(legacy, map[string]any{"ai": map[string]any{}}),
			field: "/ai/enabled",
		},
		{
			name:  "ai enabled string yes",
			cfg:   Merge(base, map[string]any{"ai": map[string]any{"enabled": "yes"}}),
			field: "/ai/enabled",
		},
		{
			name:  "ai enabled string true",
			cfg:   Merge(base, map[string]any{"ai": map[string]any{"enabled": "true"}}),
			field: "/ai/enabled",
		},
		{
			name:  "ai enabled integer",
			cfg:   Merge(base, map[string]any{"ai": map[string]any{"enabled": json.Number("1")}}),
			field: "/ai/enabled",
		},
		{
			name:  "ai enabled null",
			cfg:   Merge(base, map[string]any{"ai": map[string]any{"enabled": nil}}),
			field: "/ai/enabled",
		},
		{
			name:  "ai unknown field",
			cfg:   Merge(base, map[string]any{"ai": map[string]any{"enabled": true, "provider": "codex"}}),
			field: "/ai/provider",
		},
		{
			name: "project scoped ai",
			cfg: Merge(base, map[string]any{
				"projects": map[string]any{
					"00000000-0000-0000-0000-000000000001": map[string]any{
						"ai": map[string]any{"enabled": true},
					},
				},
			}),
			field: "/projects/00000000-0000-0000-0000-000000000001/ai",
		},
	}

	for _, tc := range cases {
		err := Validate(tc.cfg)
		Expect(err).To(HaveOccurred(), tc.name)
		var cfgErr *Error
		Expect(err).To(BeAssignableToTypeOf(cfgErr), tc.name)
		Expect(err.(*Error).Field).To(Equal(tc.field), tc.name)
	}
})
