package configuration

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func ingressValue() map[string]any {
	value := decodeDefault()
	network := value["network"].(map[string]any)
	network["renderer_mappings"] = []any{map[string]any{
		"version_id": "00000000-0000-0000-0000-000000000001", "origin": "https://node.private:9291",
		"upstream": "http://127.0.0.1:9291", "reassignable": false,
	}}
	return value
}

var _ = It("TestConfigurationExposureCapturesLocalEndpointAndForwarding", Label("unit"), func() {
	s := &Service{}
	before := decodeDefault()
	changed := decodeDefault()
	changed["network"].(map[string]any)["listener"].(map[string]any)["port"] = json.Number("9390")
	Expect(Validate(changed)).To(Succeed())

	impact := s.exposureImpact(before, changed)
	Expect(impact.Changed).To(BeTrue())
	Expect(impact.Before.ConfiguredLocalEndpoint).To(Equal("http://127.0.0.1:9270"))
	Expect(impact.Before.LocalForwardingEndpoint).To(Equal("http://127.0.0.1:9270"))
	Expect(impact.After.ConfiguredLocalEndpoint).To(Equal("http://127.0.0.1:9390"))
	Expect(impact.After.LocalForwardingEndpoint).To(Equal("http://127.0.0.1:9390"))
	Expect(impact.ProxyConfigurationChangedByCommit).To(BeFalse())
	Expect(impact.PrivateProxyAction).To(Equal("reauthenticate_local_cli_on_new_port"))
	Expect(s.exposureImpact(changed, before).Changed).To(BeTrue())

	override := &Service{ListenerOverride: true, RuntimeEndpoint: "http://127.0.0.1:9490"}
	projected := override.exposureImpact(before, changed)
	Expect(projected.After.ConfiguredLocalEndpoint).To(Equal("http://127.0.0.1:9390"))
	Expect(projected.Before.LocalForwardingEndpoint).To(Equal("http://127.0.0.1:9490"))
	Expect(projected.After.LocalForwardingEndpoint).To(Equal("http://127.0.0.1:9490"))
})

var _ = It("TestConfigurationExposureIgnoresUnrelatedPolicyAndMappingOrder", Label("unit"), func() {
	s := &Service{}
	old, next := ingressValue(), ingressValue()
	next["security"].(map[string]any)["session_absolute_seconds"] = json.Number("3600")
	Expect(Validate(next)).To(Succeed())
	Expect(s.exposureImpact(old, next).Changed).To(BeFalse())
	Expect(s.exposureImpact(old, next).PrivateProxyAction).To(Equal("none"))
	second := map[string]any{"version_id": "00000000-0000-0000-0000-000000000002", "origin": "https://node.private:9292", "upstream": "http://127.0.0.1:9292", "reassignable": false}
	first := old["network"].(map[string]any)["renderer_mappings"].([]any)[0]
	old["network"].(map[string]any)["renderer_mappings"] = []any{first, second}
	next["network"].(map[string]any)["renderer_mappings"] = []any{second, first}
	Expect(s.exposureImpact(old, next).Changed).To(BeFalse())
})
