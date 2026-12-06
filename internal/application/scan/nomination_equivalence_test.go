package scan

import (
	"encoding/json"
	"fmt"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
)

// referenceEncodedJSONTextBytes is the original json.Marshal(string(raw)) implementation.
func referenceEncodedJSONTextBytes(raw []byte) int {
	encoded, _ := json.Marshal(string(raw))
	return len(encoded)
}

func referenceEncodedJSONFragmentBytes(raw []byte) int {
	return referenceEncodedJSONTextBytes(raw) - 2
}

// referenceShrinkNominationCardWithOrigBody is a test-local copy of HEAD's
// uncached per-iteration json.Marshal implementation.
func referenceShrinkNominationCardWithOrigBody(card domain.MaintenanceNominationCard, origBody string, maxRawBytes, maxEncodedBytes int) (domain.MaintenanceProjectedCard, domain.MaintenanceNominationCard, error) {
	proj := toProjectedNominationCard(card)
	b, err := json.Marshal(proj)
	if err != nil {
		return domain.MaintenanceProjectedCard{}, domain.MaintenanceNominationCard{}, err
	}
	fits := func(raw []byte) bool {
		return len(raw) <= maxRawBytes && referenceEncodedJSONFragmentBytes(raw) <= maxEncodedBytes
	}
	if fits(b) {
		return proj, card, nil
	}

	card.ExcerptCoverage = "truncated"
	proj.ExcerptCoverage = "truncated"

	curBodyLimit := len(card.BodyExcerpt)
	if len(origBody) < curBodyLimit {
		origBody = card.BodyExcerpt
	}
	for curBodyLimit > 0 {
		rawExcess := len(b) - maxRawBytes
		encExcess := referenceEncodedJSONFragmentBytes(b) - maxEncodedBytes
		excess := rawExcess
		if encExcess > excess {
			excess = encExcess
		}
		step := excess / 2
		if step < 16 {
			step = 16
		}
		nextLen := curBodyLimit - step
		if nextLen < 0 {
			nextLen = 0
		}
		card.BodyExcerpt, _ = truncateUTF8HeadTailBytes(origBody, nextLen)
		if len(card.BodyExcerpt) < nextLen {
			curBodyLimit = len(card.BodyExcerpt)
		} else {
			curBodyLimit = nextLen
		}
		proj = toProjectedNominationCard(card)
		b, err = json.Marshal(proj)
		if err != nil {
			return domain.MaintenanceProjectedCard{}, domain.MaintenanceNominationCard{}, err
		}
		if fits(b) {
			return proj, card, nil
		}
	}

	dropStep := func() bool {
		if len(card.Headings) > 0 {
			card.Headings = card.Headings[:len(card.Headings)-1]
			return true
		}
		if len(card.DeclaredTopics) > 0 {
			card.DeclaredTopics = card.DeclaredTopics[:len(card.DeclaredTopics)-1]
			return true
		}
		if len(card.SourcePaths) > 0 {
			card.SourcePaths = card.SourcePaths[:len(card.SourcePaths)-1]
			return true
		}
		if len(card.SharedSourceUnitIDs) > 0 {
			card.SharedSourceUnitIDs = card.SharedSourceUnitIDs[:len(card.SharedSourceUnitIDs)-1]
			return true
		}
		if len(card.AuthoredRefUnitIDs) > 0 {
			card.AuthoredRefUnitIDs = card.AuthoredRefUnitIDs[:len(card.AuthoredRefUnitIDs)-1]
			return true
		}
		if len(card.Title) > 0 {
			next := len(card.Title) / 2
			card.Title, _ = truncateUTF8Bytes(card.Title, next)
			return true
		}
		return false
	}

	for !fits(b) && dropStep() {
		proj = toProjectedNominationCard(card)
		b, err = json.Marshal(proj)
		if err != nil {
			return domain.MaintenanceProjectedCard{}, domain.MaintenanceNominationCard{}, err
		}
	}
	if !fits(b) {
		return domain.MaintenanceProjectedCard{}, domain.MaintenanceNominationCard{}, ErrMaintenanceInvalid
	}
	return proj, card, nil
}

func referenceProjectNominationCard(raw domain.MaintenanceNominationCard) (domain.MaintenanceProjectedCard, domain.MaintenanceNominationCard, error) {
	card := raw
	truncated := card.ExcerptCoverage == "truncated" || len(card.BodyExcerpt) < card.TotalBodyBytes

	var t bool
	card.Title, t = truncateUTF8Bytes(card.Title, 200)
	if t {
		truncated = true
	}
	card.Headings, t = truncateUTF8Slice(card.Headings, 8, 120)
	if t {
		truncated = true
	}
	card.DeclaredTopics, t = truncateUTF8Slice(card.DeclaredTopics, 12, 80)
	if t {
		truncated = true
	}
	card.SourcePaths, t = truncateUTF8Slice(card.SourcePaths, 12, 160)
	if t {
		truncated = true
	}
	card.AuthoredRefUnitIDs, t = truncateUTF8Slice(card.AuthoredRefUnitIDs, 8, 16)
	if t {
		truncated = true
	}
	card.SharedSourceUnitIDs, t = truncateUTF8Slice(card.SharedSourceUnitIDs, 8, 16)
	if t {
		truncated = true
	}
	if truncated {
		card.ExcerptCoverage = "truncated"
	} else {
		card.ExcerptCoverage = "full"
	}
	return referenceShrinkNominationCardWithOrigBody(card, raw.BodyExcerpt, MaxNominationCardJSONBytes, MaxNominationCardJSONBytes)
}

func referenceBuildNominationBatchPrompt(cards []domain.MaintenanceProjectedCard) (string, string, error) {
	if len(cards) == 0 || len(cards) > MaxNominationCardsPerBatch {
		return "", "", ErrMaintenanceInvalid
	}
	for i := range cards {
		rawCard, err := json.Marshal(cards[i])
		if err != nil || len(rawCard) > MaxNominationCardJSONBytes || referenceEncodedJSONFragmentBytes(rawCard) > MaxNominationCardJSONBytes {
			return "", "", ErrMaintenanceInvalid
		}
	}
	digest, err := ComputeCardPayloadDigest(cards)
	if err != nil {
		return "", "", err
	}
	promptBytes, err := marshalNominationEnvelope(cards)
	if err != nil {
		return "", "", err
	}
	if len(promptBytes)+NominationFixedFrameReserve > MaxNominationFrameBytes ||
		referenceEncodedJSONTextBytes(promptBytes)+NominationFixedFrameReserve > MaxNominationFrameBytes {
		return "", "", ErrMaintenanceInvalid
	}
	return string(promptBytes), digest, nil
}

// referenceProjectNominationBatchCards preserves the exact original uncached
// water-filling algorithm for byte-for-byte equivalence verification.
func referenceProjectNominationBatchCards(rawCards []domain.MaintenanceNominationCard) ([]domain.MaintenanceNominationCard, []domain.MaintenanceProjectedCard, string, string, error) {
	if len(rawCards) == 0 || len(rawCards) > MaxNominationCardsPerBatch {
		return nil, nil, "", "", ErrMaintenanceInvalid
	}
	stored := make([]domain.MaintenanceNominationCard, len(rawCards))
	projected := make([]domain.MaintenanceProjectedCard, len(rawCards))
	for i := range rawCards {
		proj, st, err := referenceProjectNominationCard(rawCards[i])
		if err != nil {
			return nil, nil, "", "", err
		}
		stored[i] = st
		projected[i] = proj
	}

	maxAllowedEncodedPrompt := MaxNominationFrameBytes - NominationFixedFrameReserve
	for {
		promptBytes, err := marshalNominationEnvelope(projected)
		if err != nil {
			return nil, nil, "", "", err
		}
		if len(promptBytes) <= maxAllowedEncodedPrompt && referenceEncodedJSONTextBytes(promptBytes) <= maxAllowedEncodedPrompt {
			break
		}
		maxIdx := -1
		maxEnc := 0
		for i := range projected {
			cb, err := json.Marshal(projected[i])
			if err != nil {
				return nil, nil, "", "", err
			}
			enc := referenceEncodedJSONFragmentBytes(cb)
			if enc > maxEnc {
				maxEnc = enc
				maxIdx = i
			}
		}
		if maxIdx < 0 || maxEnc <= 160 {
			return nil, nil, "", "", ErrMaintenanceInvalid
		}
		targetEnc := maxEnc - 64
		if targetEnc < 160 {
			targetEnc = 160
		}
		newProj, newStored, err := referenceShrinkNominationCardWithOrigBody(stored[maxIdx], rawCards[maxIdx].BodyExcerpt, MaxNominationCardJSONBytes, targetEnc)
		if err != nil {
			return nil, nil, "", "", err
		}
		nb, _ := json.Marshal(newProj)
		if referenceEncodedJSONFragmentBytes(nb) >= maxEnc {
			return nil, nil, "", "", ErrMaintenanceInvalid
		}
		stored[maxIdx] = newStored
		projected[maxIdx] = newProj
	}

	promptStr, digest, err := referenceBuildNominationBatchPrompt(projected)
	if err != nil {
		return nil, nil, "", "", err
	}
	return stored, projected, promptStr, digest, nil
}

var _ = It("T-016-02-01 keeps ProjectNominationBatchCards byte-identical to the original uncached algorithm across empty, oversized, escape-heavy, multi-byte UTF-8, and 64-card inputs", Label("unit"), func() {
	makeCard := func(i int, title, body string, headings, topics, sources []string) domain.MaintenanceNominationCard {
		return domain.MaintenanceNominationCard{
			UnitID:              fmt.Sprintf("u%02d", i+1),
			ItemID:              fmt.Sprintf("item-%06d", i+1),
			UnitKind:            "region",
			ProjectID:           "proj-0001",
			DocumentID:          "doc-0001",
			VersionID:           "ver-0001",
			PagePath:            fmt.Sprintf("docs/page-%02d.html", i+1),
			RegionID:            fmt.Sprintf("reg-%02d", i+1),
			TargetSetID:         "ts-0001",
			ObjectHash:          strings.Repeat("a", 64),
			ByteSize:            8192,
			Title:               title,
			Headings:            headings,
			DeclaredTopics:      topics,
			SourcePaths:         sources,
			BodyExcerpt:         body,
			ExcerptCoverage:     "full",
			TotalBodyBytes:      len(body),
			AuthoredRefUnitIDs:  []string{"u02", "u03"},
			SharedSourceUnitIDs: []string{"u04"},
		}
	}

	assertEqualBatch := func(label string, input []domain.MaintenanceNominationCard) ([]domain.MaintenanceNominationCard, []domain.MaintenanceProjectedCard) {
		gotStored, gotProj, gotPrompt, gotDigest, gotErr := ProjectNominationBatchCards(input)
		wantStored, wantProj, wantPrompt, wantDigest, wantErr := referenceProjectNominationBatchCards(input)
		if wantErr != nil {
			Expect(gotErr).To(MatchError(wantErr), label)
			Expect(gotStored).To(BeNil(), label)
			Expect(gotProj).To(BeNil(), label)
			Expect(gotPrompt).To(BeEmpty(), label)
			Expect(gotDigest).To(BeEmpty(), label)
			return nil, nil
		}
		Expect(gotErr).NotTo(HaveOccurred(), label)
		gotStoredJSON, err := json.Marshal(gotStored)
		Expect(err).NotTo(HaveOccurred(), label)
		wantStoredJSON, err := json.Marshal(wantStored)
		Expect(err).NotTo(HaveOccurred(), label)
		Expect(gotStoredJSON).To(Equal(wantStoredJSON), "%s: stored bytes must match exactly", label)

		gotProjJSON, err := json.Marshal(gotProj)
		Expect(err).NotTo(HaveOccurred(), label)
		wantProjJSON, err := json.Marshal(wantProj)
		Expect(err).NotTo(HaveOccurred(), label)
		Expect(gotProjJSON).To(Equal(wantProjJSON), "%s: projected bytes must match exactly", label)

		Expect([]byte(gotPrompt)).To(Equal([]byte(wantPrompt)), "%s: prompt bytes must match exactly", label)
		Expect(gotDigest).To(Equal(wantDigest), "%s: CardPayloadDigest must match exactly", label)
		return gotStored, gotProj
	}

	// 0. Exact byte-count equivalence of encodedJSONTextBytes and jsonStringRawAndEncLens across all ASCII, UTF-8, U+2028/U+2029, and invalid bytes.
	for b := 0; b < 128; b++ {
		raw := []byte{byte(b)}
		Expect(encodedJSONTextBytes(raw)).To(Equal(referenceEncodedJSONTextBytes(raw)), "ascii 0x%02x", b)
		s := string(raw)
		m, err := json.Marshal(s)
		Expect(err).NotTo(HaveOccurred())
		rLen, eLen := jsonStringRawAndEncLens(s)
		Expect(rLen).To(Equal(len(m)), "raw len ascii 0x%02x", b)
		Expect(eLen).To(Equal(referenceEncodedJSONFragmentBytes(m)), "enc len ascii 0x%02x", b)
	}
	for _, sample := range []string{"한글", "🚀", "\u2028", "\u2029", "\ufffd", string([]byte{0xff, 0xfe}), "\"\\<>&\b\t\n\f\r\x00\x1f한국어"} {
		Expect(encodedJSONTextBytes([]byte(sample))).To(Equal(referenceEncodedJSONTextBytes([]byte(sample))))
		m, err := json.Marshal(sample)
		Expect(err).NotTo(HaveOccurred())
		rLen, eLen := jsonStringRawAndEncLens(sample)
		Expect(rLen).To(Equal(len(m)))
		Expect(eLen).To(Equal(referenceEncodedJSONFragmentBytes(m)))
	}

	// 1. Empty and >64 boundary inputs.
	assertEqualBatch("empty", nil)
	assertEqualBatch("empty-slice", []domain.MaintenanceNominationCard{})
	over64 := make([]domain.MaintenanceNominationCard, MaxNominationCardsPerBatch+1)
	for i := range over64 {
		over64[i] = makeCard(i, "Small", "body", nil, nil, nil)
	}
	assertEqualBatch("over-64", over64)

	// 2. Single oversized escape-heavy + multi-byte UTF-8 card (>8KiB raw/encoded).
	oversizedEscape := "HEAD-한국어-🚀 " + strings.Repeat("\"quote\"\\slash\t<tag>&\u2028\u2029한글\n", 450) + " TAIL-끝"
	assertEqualBatch("single-oversized-escape-utf8", []domain.MaintenanceNominationCard{
		makeCard(0, "Oversized \"Title\" \\ 한국어 <tag>", oversizedEscape,
			[]string{"H1 \"quoted\"", "H2 <angle>&amp;"}, []string{"topic-a"}, []string{"src/a.go"}),
	})

	// 3. Multi-card fitting batch without shrink loop.
	fitBatch := make([]domain.MaintenanceNominationCard, 6)
	for i := range fitBatch {
		fitBatch[i] = makeCard(i, fmt.Sprintf("Fit %d", i), "Plain body 한국어 "+strings.Repeat("x", 120),
			[]string{"Intro"}, []string{"search"}, []string{"pkg/a.go"})
	}
	assertEqualBatch("multi-card-fit", fitBatch)

	// 4. 64-card escape-heavy + multi-byte UTF-8 batch triggering Step-1 water-filling shrink loop and tie-breaking.
	escapeBase64 := "START-가나다 " + strings.Repeat(`"q\p"<tag>&한국어`+"\t\n", 31) + " END-마바사"
	batch64 := make([]domain.MaintenanceNominationCard, 64)
	for i := 0; i < 64; i++ {
		body := escapeBase64
		if i < 6 {
			// Tied largest cards exercise strict '>' lowest-index tie-breaking and multi-round shrink loop.
			body = escapeBase64 + strings.Repeat(`"tie\x"`, 38)
		}
		batch64[i] = makeCard(i, fmt.Sprintf(`Title "%02d" \\ 한국어`, i+1), body,
			[]string{`H1 "esc"`, `H2 <tag>&`}, []string{"lease-fencing", "quorum"}, []string{"internal/application/scan/nomination.go"})
	}
	batchEnv4, err := marshalNominationEnvelope(make([]domain.MaintenanceProjectedCard, len(batch64)))
	Expect(err).NotTo(HaveOccurred())
	singleInit4 := make([]domain.MaintenanceProjectedCard, len(batch64))
	for i := range batch64 {
		p, _, pErr := referenceProjectNominationCard(batch64[i])
		Expect(pErr).NotTo(HaveOccurred())
		singleInit4[i] = p
	}
	initEnv4, err := marshalNominationEnvelope(singleInit4)
	Expect(err).NotTo(HaveOccurred())
	Expect(referenceEncodedJSONTextBytes(initEnv4)).To(BeNumerically(">", MaxNominationFrameBytes-NominationFixedFrameReserve), "case 4 must exceed frame reserve %d", len(batchEnv4))
	gotStored4, _ := assertEqualBatch("64-card-escape-utf8-shrink", batch64)
	Expect(len(gotStored4[0].BodyExcerpt)).To(BeNumerically("<", len(batch64[0].BodyExcerpt)))
	Expect(gotStored4[0].ExcerptCoverage).To(Equal("truncated"))

	// 5. 64-card batch mixing baseline cards with heavy-metadata small/empty-body cards
	// (~144KB initial envelope) so the largest cards repeatedly reach Step-2 dropStep and post-drop cache reuse.
	dropBatch64 := make([]domain.MaintenanceNominationCard, 64)
	for i := 0; i < 64; i++ {
		if i < 8 {
			headings := make([]string, 8)
			for h := range headings {
				headings[h] = fmt.Sprintf("H%d-", h+1) + strings.Repeat(`"h\esc"`, 13)
			}
			topics := make([]string, 12)
			for t := range topics {
				topics[t] = fmt.Sprintf("topic-%02d-", t+1) + strings.Repeat("k", 60)
			}
			sources := make([]string, 12)
			for s := range sources {
				sources[s] = fmt.Sprintf("internal/application/scan/dir-%02d/", s+1) + strings.Repeat("file", 28) + ".go"
			}
			body := "M"
			if i >= 4 {
				// Empty-body heavy-metadata cards immediately hit Step-2 dropStep with zero Step-1 trim.
				body = ""
			}
			card := makeCard(i, strings.Repeat(`T한국어"\`, 18), body, headings, topics, sources)
			card.AuthoredRefUnitIDs = []string{"u-ref-000001", "u-ref-000002", "u-ref-000003", "u-ref-000004", "u-ref-000005", "u-ref-000006", "u-ref-000007", "u-ref-000008"}
			card.SharedSourceUnitIDs = []string{"u-src-000001", "u-src-000002", "u-src-000003", "u-src-000004", "u-src-000005", "u-src-000006", "u-src-000007", "u-src-000008"}
			dropBatch64[i] = card
		} else {
			dropBatch64[i] = makeCard(i, fmt.Sprintf("Baseline %02d", i), "B-"+strings.Repeat("xy", 720),
				[]string{"H1"}, []string{"topic"}, []string{"src/a.go"})
		}
	}
	gotStored5, _ := assertEqualBatch("64-card-drop-step", dropBatch64)
	droppedSmallBody := 0
	droppedEmptyBody := 0
	for i := 0; i < 8; i++ {
		if len(gotStored5[i].Headings) < len(dropBatch64[i].Headings) || len(gotStored5[i].DeclaredTopics) < len(dropBatch64[i].DeclaredTopics) {
			if dropBatch64[i].BodyExcerpt == "" {
				droppedEmptyBody++
			} else {
				droppedSmallBody++
			}
		}
	}
	Expect(droppedSmallBody).To(BeNumerically(">", 0), "case 5 must reach Step-2 dropStep on small-body cards")
	Expect(droppedEmptyBody).To(BeNumerically(">", 0), "case 5 must reach Step-2 dropStep on empty-body cards")

	// 6. Full-excerpt batch whose single cards fit as "full" and must transition
	// to "truncated" when batch shrinking trims BodyExcerpt below TotalBodyBytes.
	transitionBatch := make([]domain.MaintenanceNominationCard, 64)
	fullBody := "FULL-START " + strings.Repeat(`"k\v"<tag>&한글 `, 78) + " FULL-END"
	for i := 0; i < 64; i++ {
		card := makeCard(i, fmt.Sprintf("Transition %02d", i+1), fullBody,
			[]string{"H1"}, []string{"topic"}, []string{"src/a.go"})
		card.ExcerptCoverage = "full"
		card.TotalBodyBytes = len(fullBody)
		transitionBatch[i] = card
	}
	gotStored6, _ := assertEqualBatch("64-card-full-to-truncated-transition", transitionBatch)
	Expect(gotStored6[0].ExcerptCoverage).To(Equal("truncated"))

	// 7. Unshrinkable card whose non-body identity fields exceed MaxNominationCardJSONBytes.
	unshrinkable := makeCard(0, "Oversized-Identity", "small body", nil, nil, nil)
	unshrinkable.UnitID = strings.Repeat("unit-", 1800)
	_, _, _, _, refUnshrinkableErr := referenceProjectNominationBatchCards([]domain.MaintenanceNominationCard{unshrinkable})
	Expect(refUnshrinkableErr).To(MatchError(ErrMaintenanceInvalid))
	assertEqualBatch("unshrinkable-card-error", []domain.MaintenanceNominationCard{unshrinkable})
})
