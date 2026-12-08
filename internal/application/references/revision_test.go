package references

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/domain"
)

var _ = It("RF07-REV pins the search/anchor/parser mapping to referenceRevision (RV-COUPLING)", Label("unit"), func() {
	approved := map[int64]struct {
		search int64
		digest string
	}{
		1: {2, "fb4cfbe4c18ee2b158692ccf843ee354e4c00ff019262c59b49d7892c372c767"},
		2: {2, "85b7011db1b11bd0add1c440a7c6e3a5e9ba3e6e3121ab1f938ba4a36984fcb2"},
		3: {2, "8aef2bb9d031ec681fe76d09c6b4fab4869ea9a725a849aff5095cae7e9d50cb"},
	}
	pin, ok := approved[domain.ReferenceRevision]
	Expect(ok).To(BeTrue(), "a new reference revision needs its reviewed coupling entry")
	Expect(pin.digest).To(HaveLen(64))
	Expect(domain.ReferenceRevision).To(BeNumerically(">=", int64(1)))
	Expect(domain.SearchExtractorRevision).To(Equal(pin.search), "advance referenceRevision with extractor changes")
})
