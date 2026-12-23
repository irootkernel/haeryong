package sqlite

import (
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("sqlite retention and UTC timestamp parsers", Label("unit"), func() {
	It("validates canonical UTC retry timestamps strictly", func() {
		ts, ok := parseCanonicalUTCRetryAt("2026-12-08T01:02:03Z")
		Expect(ok).To(BeTrue())
		Expect(ts.Format(time.RFC3339)).To(Equal("2026-12-08T01:02:03Z"))

		_, ok = parseCanonicalUTCRetryAt("2026-12-08T01:02:03.123456789Z")
		Expect(ok).To(BeTrue())

		for _, bad := range []string{
			"",
			"2026-12-08T01:02:03+09:00",
			"2026-12-08 01:02:03Z",
			"2026-12-08T01:02:03.Z",
			"2026-12-08T01:02:03.1234567890Z",
			"2026-02-30T01:02:03Z",
		} {
			_, ok = parseCanonicalUTCRetryAt(bad)
			Expect(ok).To(BeFalse(), "expected invalid timestamp: %q", bad)
		}
	})

	It("parses retention durations strictly", func() {
		d, ok := parseRetentionDuration("30d")
		Expect(ok).To(BeTrue())
		Expect(d).To(Equal(30 * 24 * time.Hour))

		d, ok = parseRetentionDuration("2w")
		Expect(ok).To(BeTrue())
		Expect(d).To(Equal(14 * 24 * time.Hour))

		for _, bad := range []string{"", "indefinite", "0d", "-5h", "10y", "999999999999999d", "abc"} {
			_, ok := parseRetentionDuration(bad)
			Expect(ok).To(BeFalse(), "expected rejected duration: %q", bad)
		}
	})
})
