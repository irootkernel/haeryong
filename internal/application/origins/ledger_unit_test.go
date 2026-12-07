package origins

import (
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// id builds a canonical UUID-shaped identifier from a short numeric seed so
// ledger validation sees realistic hex-only service identities.
func id(seed int) string {
	return fmt.Sprintf("00000000-0000-0000-0000-%012d", seed)
}

func digestFor(seed byte) string {
	out := make([]byte, 64)
	for i := range out {
		out[i] = '0' + seed%10
	}
	return string(out)
}

func reservation(library, version, set, digest string) Reservation {
	return Reservation{LibraryID: library, VersionID: version, ContentSetID: set, PayloadSHA256: digest}
}

var _ = Describe("Pool and origin math", Label("unit"), func() {
	It("canonicalizes origins to exact loopback strings", func() {
		Expect(Origin(9281)).To(Equal("http://127.0.0.1:9281"))
	})
	It("bounds the pool", func() {
		pool := Pool{BasePort: 9281, Count: 8}
		Expect(pool.Contains(9280)).To(BeFalse())
		Expect(pool.Contains(9281)).To(BeTrue())
		Expect(pool.Contains(9288)).To(BeTrue())
		Expect(pool.Contains(9289)).To(BeFalse())
	})
	It("refuses exactly the frozen legacy fixture ports", func() {
		Expect(LegacyReserved(9271)).To(BeFalse())
		Expect(LegacyReserved(9272)).To(BeTrue())
		Expect(LegacyReserved(9273)).To(BeTrue())
		Expect(LegacyReserved(9274)).To(BeFalse())
	})
	It("rejects non-canonical reservation inputs before touching state", func() {
		// Empty base fails with ReasonPrivatePath if Reserve ever reaches the
		// filesystem lock path, so ReasonInvalidLedger proves pure pre-touch refusal.
		manager := NewManager("", Faults{})
		_, err := manager.Reserve(reservation("not-a-uuid", id(101), id(201), digestFor(1)), Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&Error{Reason: ReasonInvalidLedger}))
		_, err = manager.Reserve(reservation(id(1), "not-a-uuid", id(201), digestFor(1)), Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&Error{Reason: ReasonInvalidLedger}))
		_, err = manager.Reserve(reservation(id(1), id(101), "not-a-uuid", digestFor(1)), Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&Error{Reason: ReasonInvalidLedger}))
		_, err = manager.Reserve(reservation(id(1), id(101), id(201), "not-a-digest"), Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&Error{Reason: ReasonInvalidLedger}))
		_, err = manager.Reserve(reservation(id(1), id(101), id(201), digestFor(1)), Pool{BasePort: 80, Count: 8}, nil)
		Expect(err).To(MatchError(&Error{Reason: ReasonInvalidLedger}))
		_, err = manager.Reserve(reservation(id(1), id(101), id(201), digestFor(1)), Pool{BasePort: 9281, Count: 0}, nil)
		Expect(err).To(MatchError(&Error{Reason: ReasonInvalidLedger}))
		badPort := reservation(id(1), id(101), id(201), digestFor(1))
		badPort.PreferredPort = 80
		_, err = manager.Reserve(badPort, Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&Error{Reason: ReasonInvalidLedger}))
		badAlias := reservation(id(1), id(101), id(201), digestFor(1))
		badAlias.ExternalOrigin = "http://node.tailnet.ts.net:9291"
		_, err = manager.Reserve(badAlias, Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&Error{Reason: ReasonInvalidLedger}))
	})
	It("canonicalizes external HTTPS origins and rejects non-origin forms", func() {
		Expect(CanonicalExternalOrigin("https://Node.Tailnet.ts.net:443")).To(Equal("https://node.tailnet.ts.net"))
		Expect(CanonicalExternalOrigin("https://node.tailnet.ts.net")).To(Equal("https://node.tailnet.ts.net"))
		Expect(CanonicalExternalOrigin("https://Node.Tailnet.ts.net:09291")).To(Equal("https://node.tailnet.ts.net:9291"))
		for _, invalid := range []string{
			"",
			"http://node.tailnet.ts.net:9291",
			"HTTPS://node.tailnet.ts.net:9291",
			"https://node.tailnet.ts.net:9291/",
			"https://node.tailnet.ts.net:9291?x=1",
			"https://node.tailnet.ts.net:9291#frag",
			"https://user@node.tailnet.ts.net:9291",
			"https://*.tailnet.ts.net:9291",
			"https://node.tailnet.ts.net:70000",
		} {
			_, err := CanonicalExternalOrigin(invalid)
			Expect(err).To(HaveOccurred(), "expected %q to fail canonicalization", invalid)
		}
	})
})
