package references

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/referencecodec"
	"haeryong.local/haeryong/internal/domain"
)

// Golden behavioral output digest replaces brittle raw .go source-file SHA-256
// pinning: refactoring comments, formatting, or local names passes unless
// extracted reference behavior or revision constants change.
var _ = It("RF07-REV pins deterministic reference extraction output digest to ReferenceRevision and SearchExtractorRevision", Label("unit"), func() {
	approved := map[int64]struct {
		search int64
		digest string
	}{
		3: {2, "5e21741423704581315d6cc214692a179593b63d6e3b67a228e40d8759855c44"},
	}
	pin, ok := approved[domain.ReferenceRevision]
	Expect(ok).To(BeTrue(), "a new reference revision needs its reviewed golden output entry")
	Expect(domain.ReferenceRevision).To(Equal(int64(3)))
	Expect(domain.SearchExtractorRevision).To(Equal(pin.search), "advance ReferenceRevision with SearchExtractorRevision changes")

	const manifestJSON = `{
		"schema_version": "1.0",
		"document": {"title": "Golden reference fixture"},
		"references": [
			{
				"id": "ref-1",
				"document_id": "11111111-1111-4111-8111-111111111111",
				"version_id": "22222222-2222-4222-8222-222222222222",
				"page_path": "index.html",
				"region_id": "summary",
				"relation": "supports",
				"label": "Overview link",
				"page_query": "scenario=partial",
				"page_fragment": "demo",
				"resolution": "resolved",
				"from": {"page_path": "pages/결과.html", "region_id": "overview"}
			}
		]
	}`
	reader := strings.NewReader(manifestJSON)
	var (
		items []manifestItem
		pos   manifestPosition
		done  bool
	)
	for range 32 {
		chunk, next, finished, err := manifestBatch(context.Background(), reader, "33333333-3333-4333-8333-333333333333", pos)
		Expect(err).NotTo(HaveOccurred())
		items = append(items, chunk...)
		pos = next
		if finished {
			done = true
			break
		}
	}
	Expect(done).To(BeTrue())
	Expect(items).To(HaveLen(1))

	type serializedBatchItem struct {
		Offset  int64                    `json:"offset"`
		JSON    string                   `json:"json"`
		Columns domain.AuthoredReference `json:"columns"`
	}
	batch := make([]serializedBatchItem, 0, len(items))
	for _, it := range items {
		Expect(it.prepared.Ready()).To(BeTrue())
		batch = append(batch, serializedBatchItem{
			Offset:  it.offset,
			JSON:    it.prepared.JSON(),
			Columns: it.prepared.Columns(),
		})
	}

	directRaw := json.RawMessage(`{"id":"ref-direct","document_id":"44444444-4444-4444-8444-444444444444","version_id":"55555555-5555-4555-8555-555555555555","page_path":null,"region_id":null,"from":{"page_path":"index.html","region_id":null}}`)
	decoded, err := referencecodec.DecodeReference(directRaw)
	Expect(err).NotTo(HaveOccurred())

	htmlPaths := make(map[string]bool)
	for _, p := range []string{"index.html", "UPPER.HTML", "page.htm", "doc.xhtml", "icon.svg", "notes.md", "", "dir/file"} {
		htmlPaths[p] = domain.IsHTMLPath(p)
	}

	encoded, err := json.Marshal(struct {
		ReferenceRevision       int64                    `json:"reference_revision"`
		SearchExtractorRevision int64                    `json:"search_extractor_revision"`
		HTMLPaths               map[string]bool          `json:"html_paths"`
		Batch                   []serializedBatchItem    `json:"batch"`
		Direct                  domain.AuthoredReference `json:"direct"`
	}{
		ReferenceRevision:       domain.ReferenceRevision,
		SearchExtractorRevision: domain.SearchExtractorRevision,
		HTMLPaths:               htmlPaths,
		Batch:                   batch,
		Direct:                  decoded,
	})
	Expect(err).NotTo(HaveOccurred())
	sum := sha256.Sum256(encoded)
	Expect(hex.EncodeToString(sum[:])).To(Equal(pin.digest))
})
