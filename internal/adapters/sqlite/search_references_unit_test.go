package sqlite

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite search, references, and backlinks pure validators", Label("unit"), func() {
	It("validates derived work, search index, page anchor, search unit, and reference SQL normalization", func() {
		Expect(validateDerivedWork(domain.DerivedWork{JobID: "j1", VersionID: "v1", WorkKind: "search", ExtractorRevision: 1})).To(Succeed())
		Expect(validateDerivedWork(domain.DerivedWork{JobID: "j1", VersionID: "v1", WorkKind: "references", ExtractorRevision: 1})).To(Succeed())
		Expect(validateDerivedWork(domain.DerivedWork{JobID: "j1", VersionID: "v1", WorkKind: "future", ExtractorRevision: 1})).To(MatchError(domain.ErrUnsupportedDerivedData))
		Expect(validateDerivedWork(domain.DerivedWork{JobID: "j1", VersionID: "v1", WorkKind: "search", ExtractorRevision: 0})).To(MatchError(domain.ErrUnsupportedDerivedData))

		Expect(validateSearchIndex(domain.SearchIndex{VersionID: "v1", ExtractorRevision: 1, Revision: 1, State: "pending"})).To(Succeed())
		Expect(validateSearchIndex(domain.SearchIndex{VersionID: "v1", ExtractorRevision: 1, Revision: 1, State: "bogus"})).To(MatchError(domain.ErrUnsupportedDerivedData))
		Expect(validateSearchIndex(domain.SearchIndex{VersionID: "v1", ExtractorRevision: 1, Revision: 0, State: "pending"})).To(MatchError(domain.ErrUnsupportedDerivedData))

		Expect(validatePageAnchor(domain.PageAnchor{VersionID: "v1", PagePath: "p.html", ID: "r1", LocatorKind: "both", Occurrences: 1})).To(Succeed())
		Expect(validatePageAnchor(domain.PageAnchor{VersionID: "v1", PagePath: "p.html", ID: "r1", LocatorKind: "css", Occurrences: 1})).To(MatchError(domain.ErrUnsupportedDerivedData))
		Expect(validatePageAnchor(domain.PageAnchor{VersionID: "v1", PagePath: "p.html", ID: "r1", LocatorKind: "id", Occurrences: 0})).To(MatchError(domain.ErrUnsupportedDerivedData))

		valid := domain.SearchUnit{VersionID: "v1", Kind: "region", PagePath: "p.html", RegionID: "r1", State: "pending", BodyState: "pending", AnchorState: "pending"}
		Expect(validateSearchUnit(valid)).To(Succeed())
		for _, u := range []domain.SearchUnit{
			{VersionID: "v1", Kind: "future", PagePath: "p", RegionID: "r", State: "pending", BodyState: "pending", AnchorState: "pending"},
			{VersionID: "v1", Kind: "region", PagePath: "p", RegionID: "r", State: "future", BodyState: "pending", AnchorState: "pending"},
			{VersionID: "v1", Kind: "region", PagePath: "p", RegionID: "r", State: "pending", BodyState: "future", AnchorState: "pending"},
			{VersionID: "v1", Kind: "region", PagePath: "p", RegionID: "r", State: "pending", BodyState: "pending", AnchorState: "future"},
			{VersionID: "v1", Kind: "region", PagePath: "", RegionID: "r", State: "pending", BodyState: "pending", AnchorState: "pending"},
			{VersionID: "v1", Kind: "document", PagePath: "p", State: "pending", BodyState: "pending", AnchorState: "pending"},
			{VersionID: "v1", Kind: "page", State: "pending", BodyState: "pending", AnchorState: "pending"},
			{VersionID: "v1", Kind: "page", PagePath: "p", RegionID: "r", State: "pending", BodyState: "pending", AnchorState: "pending"},
			{VersionID: "v1", Kind: "attachment", PagePath: "p", SourceID: "s", State: "pending", BodyState: "pending", AnchorState: "pending"},
			{VersionID: "v1", Kind: "source", SourceID: "s", PagePath: "p", State: "pending", BodyState: "pending", AnchorState: "pending"},
		} {
			Expect(validateSearchUnit(u)).To(MatchError(domain.ErrUnsupportedDerivedData))
		}

		Expect(normalizeReferenceSQL("  CREATE  INDEX   foo;\n")).To(Equal("CREATE INDEX foo"))
	})
})
