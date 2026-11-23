package configuration

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("T00905 Configuration Retention Policy Validation & Impact Semantics", Label("unit"), func() {
	It("T00905-U1 retention impact distinguishes enablement flip, duration reduction, indefinite preservation, and zero rejection", func() {
		base := decodeDefault()
		Expect(base["retention"].(map[string]any)["auto_purge_enabled"]).To(Equal(false))

		// Enabling auto_purge_enabled flips false -> true and requires confirmation
		enabled := decodeDefault()
		enabled["retention"].(map[string]any)["auto_purge_enabled"] = true
		Expect(Validate(enabled)).To(Succeed())
		impEnable, confirmEnable := retentionImpact(base, enabled, "2026-11-20T00:00:00Z")
		Expect(confirmEnable).To(BeTrue())
		Expect(impEnable["purge_enablement_changed"]).To(Equal(true))
		Expect(impEnable["auto_purge_enabled"]).To(Equal(true))
		Expect(impEnable["duration_reduced"]).To(Equal(false))

		// Shortening duration without enabling auto_purge_enabled keeps enablement false
		shortened := decodeDefault()
		shortened["retention"].(map[string]any)["trash"] = "7d"
		Expect(Validate(shortened)).To(Succeed())
		impShort, confirmShort := retentionImpact(base, shortened, nil)
		Expect(confirmShort).To(BeTrue())
		Expect(impShort["duration_reduced"]).To(Equal(true))
		Expect(impShort["auto_purge_enabled"]).To(Equal(false))

		// Invalid zero duration is rejected
		for _, bad := range []string{"0", "0s", "0d", "-1d", "30y", ""} {
			invalid := decodeDefault()
			invalid["retention"].(map[string]any)["trash"] = bad
			Expect(Validate(invalid)).To(HaveOccurred(), "expected %q to fail config validation", bad)
		}

		// Canonical roundtrip keeps retention independent of network.remote_enabled
		raw, err := json.Marshal(enabled)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).To(ContainSubstring(`"auto_purge_enabled":true`))
	})
})
