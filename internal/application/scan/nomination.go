package scan

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

const (
	MaxNominationCardsPerBatch  = 64
	MaxNominationCardJSONBytes  = 8192
	MaxNominationFrameBytes     = 144 * 1024
	NominationFixedFrameReserve = 8192

	nominationHeadTailSeparator = "\n...\n"
)

type plannedNominationBatch struct {
	BatchID string
	Pass    int
	Items   []domain.JobItem
}

func nominationChildDefinitelyUnsent(tx app.WriteTx, jobID string) (bool, error) {
	if strings.TrimSpace(jobID) == "" {
		return false, nil
	}
	cj, err := tx.Job(jobID)
	if err != nil {
		return false, err
	}
	if cj.ProviderAttempts != nil && (cj.ProviderAttempts.Unknown > 0 || cj.ProviderAttempts.ReconciliationPending > 0) {
		return false, nil
	}
	atts, err := tx.ProviderAttempts(jobID)
	if err != nil {
		return false, err
	}
	if cj.ProviderAttempts == nil || cj.ProviderAttempts.Count != len(atts) {
		return false, nil
	}
	if cj.ProviderAttempts.LatestState != "" && cj.ProviderAttempts.LatestState != "prepared" && cj.ProviderAttempts.LatestState != "cancelled" {
		return false, nil
	}
	for _, a := range atts {
		if a.MayHaveDispatched {
			return false, nil
		}
		if a.State != "prepared" && !(a.State == "cancelled" && a.Reason == "cancel_before_dispatch") {
			return false, nil
		}
	}
	return true, nil
}

func nominationChildAwaitingLiveLocalCancel(tx app.WriteTx, child domain.Job) bool {
	if child.State == "completed" || child.State == "failed" || child.State == "cancelled" {
		return false
	}
	if !child.CancelRequested || child.AttemptGeneration <= 1 {
		return false
	}
	if child.ProviderAttempts == nil ||
		child.ProviderAttempts.Unknown != 1 ||
		child.ProviderAttempts.ReconciliationPending > 0 ||
		child.ProviderAttempts.LatestState == "result_saved" {
		return false
	}
	lib, err := tx.Library()
	if err != nil || lib.RuntimeGeneration == "" {
		return false
	}
	att, ok, err := app.ProviderAttemptByGeneration(tx, child.ID, child.AttemptGeneration-1)
	if err != nil || !ok {
		return false
	}
	return (att.State == "dispatching" || att.State == "running") && att.Runtime == lib.RuntimeGeneration
}

func batchReplanGen(batchID string) int {
	rest := batchID
	if strings.HasPrefix(rest, "nomination:prov:") {
		after := rest[len("nomination:prov:"):]
		if idx := strings.IndexByte(after, ':'); idx >= 0 {
			rest = "nomination:" + after[idx+1:]
		}
	}
	if strings.HasPrefix(rest, "nomination:r") {
		rest = rest[len("nomination:r"):]
		if idx := strings.IndexByte(rest, ':'); idx > 0 {
			if n, err := strconv.Atoi(rest[:idx]); err == nil && n > 0 {
				return n
			}
		}
	}
	return 0
}

func plannedBatchCoveredByExisting(b plannedNominationBatch, existing map[string]domain.MaintenanceIntent) bool {
	if len(b.Items) == 0 {
		return true
	}
	for _, m := range existing {
		if m.Purged || m.NominationState == "invalidated" || m.NominationState == "skipped" {
			continue
		}
		if m.BatchPass != b.Pass || len(m.BatchItemIDs) == 0 {
			continue
		}
		covered := make(map[string]bool, len(m.BatchItemIDs))
		for _, id := range m.BatchItemIDs {
			covered[id] = true
		}
		allInM := true
		for _, it := range b.Items {
			if !covered[it.ItemID] {
				allInM = false
				break
			}
		}
		if allInM {
			return true
		}
	}
	return false
}

type aggregatedUnitNomination struct {
	Abstained          bool
	AbstainReason      string
	HasCompletedResult bool
	Candidates         []domain.MaintenanceNominatedCandidate
	VisitedBatchIDs    []string
}

type globalNominationStatus struct {
	Settled           bool
	Coverage          string
	TotalPlanned      int
	VisitedBatchIDs   []string
	ByItemID          map[string]aggregatedUnitNomination
	ItemByID          map[string]domain.JobItem
	EligibleUnitCount int
}

func truncateUTF8Bytes(s string, maxBytes int) (string, bool) {
	s = strings.TrimSpace(s)
	if maxBytes <= 0 {
		if s == "" {
			return "", false
		}
		return "", true
	}
	if len(s) <= maxBytes {
		return s, false
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimSpace(s[:cut]), true
}

func truncateUTF8HeadTailBytes(s string, maxBytes int) (string, bool) {
	s = strings.TrimSpace(s)
	if maxBytes <= 0 {
		if s == "" {
			return "", false
		}
		return "", true
	}
	if len(s) <= maxBytes {
		return s, false
	}
	if maxBytes <= len(nominationHeadTailSeparator) {
		return truncateUTF8Bytes(s, maxBytes)
	}
	avail := maxBytes - len(nominationHeadTailSeparator)
	headBudget := (avail * 3) / 5
	if headBudget < 1 {
		headBudget = 1
	}
	tailBudget := avail - headBudget
	if tailBudget < 1 {
		return truncateUTF8Bytes(s, maxBytes)
	}
	headEnd := headBudget
	for headEnd > 0 && !utf8.RuneStart(s[headEnd]) {
		headEnd--
	}
	tailStart := len(s) - tailBudget
	for tailStart < len(s) && !utf8.RuneStart(s[tailStart]) {
		tailStart++
	}
	head := strings.TrimSpace(s[:headEnd])
	tail := strings.TrimSpace(s[tailStart:])
	if head == "" || tail == "" || headEnd >= tailStart {
		return truncateUTF8Bytes(s, maxBytes)
	}
	return head + nominationHeadTailSeparator + tail, true
}

func truncateUTF8Slice(in []string, maxItems, maxItemBytes int) ([]string, bool) {
	if len(in) == 0 {
		return nil, false
	}
	truncated := false
	limit := len(in)
	if limit > maxItems {
		limit = maxItems
		truncated = true
	}
	out := make([]string, 0, limit)
	for i := 0; i < limit; i++ {
		val, t := truncateUTF8Bytes(in[i], maxItemBytes)
		if t {
			truncated = true
		}
		if val != "" {
			out = append(out, val)
		}
	}
	return out, truncated
}

func toProjectedNominationCard(card domain.MaintenanceNominationCard) domain.MaintenanceProjectedCard {
	return domain.MaintenanceProjectedCard{
		UnitID:              card.UnitID,
		UnitKind:            card.UnitKind,
		ProjectID:           card.ProjectID,
		VersionID:           card.VersionID,
		Title:               card.Title,
		Headings:            card.Headings,
		DeclaredTopics:      card.DeclaredTopics,
		SourcePaths:         card.SourcePaths,
		BodyExcerpt:         card.BodyExcerpt,
		ExcerptCoverage:     card.ExcerptCoverage,
		TotalBodyBytes:      card.TotalBodyBytes,
		AuthoredRefUnitIDs:  card.AuthoredRefUnitIDs,
		SharedSourceUnitIDs: card.SharedSourceUnitIDs,
	}
}

// encodedJSONTextBytes returns the exact byte count produced when raw JSON text is
// marshaled into a JSON string literal (including the 2 outer quotes).
func encodedJSONTextBytes(raw []byte) int {
	return encodedJSONFragmentBytes(raw) + 2
}

// encodedJSONFragmentBytes returns the exact byte count of raw when escaped inside
// a Go encoding/json string literal (excluding the 2 outer quotes).
func encodedJSONFragmentBytes(raw []byte) int {
	n := 0
	for i := 0; i < len(raw); {
		b := raw[i]
		if b < utf8.RuneSelf {
			switch {
			case b == '"' || b == '\\' || b == '\b' || b == '\t' || b == '\n' || b == '\f' || b == '\r':
				n += 2
			case b < 0x20 || b == '<' || b == '>' || b == '&':
				n += 6
			default:
				n++
			}
			i++
			continue
		}
		r, size := utf8.DecodeRune(raw[i:])
		if r == utf8.RuneError && size == 1 {
			n += 3
		} else if r == '\u2028' || r == '\u2029' {
			n += 6
		} else {
			n += size
		}
		i += size
	}
	return n
}

// jsonStringRawAndEncLens returns (len(json.Marshal(s)), encodedJSONFragmentBytes(json.Marshal(s)))
// without allocating intermediate JSON buffers.
func jsonStringRawAndEncLens(s string) (int, int) {
	rawLen := 2 // outer '"' and '"'
	encLen := 4 // outer '\"' and '\"'
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			switch {
			case b == '"' || b == '\\':
				rawLen += 2
				encLen += 4
			case b == '\b' || b == '\t' || b == '\n' || b == '\f' || b == '\r':
				rawLen += 2
				encLen += 3
			case b < 0x20 || b == '<' || b == '>' || b == '&':
				rawLen += 6
				encLen += 7
			default:
				rawLen++
				encLen++
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			rawLen += 3
			encLen += 3
		} else if r == '\u2028' || r == '\u2029' {
			rawLen += 6
			encLen += 7
		} else {
			rawLen += size
			encLen += size
		}
		i += size
	}
	return rawLen, encLen
}

func shrinkNominationCardToLimits(card domain.MaintenanceNominationCard, maxRawBytes, maxEncodedBytes int) (domain.MaintenanceProjectedCard, domain.MaintenanceNominationCard, error) {
	return shrinkNominationCardWithOrigBody(card, card.BodyExcerpt, maxRawBytes, maxEncodedBytes)
}

type cardSizeCache struct {
	rawLen   int
	encLen   int
	baseRaw  int
	baseEnc  int
	hasSizes bool
	hasBase  bool
}

func shrinkNominationCardWithOrigBody(card domain.MaintenanceNominationCard, origBody string, maxRawBytes, maxEncodedBytes int) (domain.MaintenanceProjectedCard, domain.MaintenanceNominationCard, error) {
	var cache cardSizeCache
	proj, st, err := shrinkNominationCardWithOrigBodyCached(card, origBody, maxRawBytes, maxEncodedBytes, &cache)
	return proj, st, err
}

func shrinkNominationCardWithOrigBodyCached(card domain.MaintenanceNominationCard, origBody string, maxRawBytes, maxEncodedBytes int, cache *cardSizeCache) (domain.MaintenanceProjectedCard, domain.MaintenanceNominationCard, error) {
	proj := toProjectedNominationCard(card)
	var rawLen, encLen int
	if cache != nil && cache.hasSizes {
		rawLen, encLen = cache.rawLen, cache.encLen
	} else {
		b, err := json.Marshal(proj)
		if err != nil {
			return domain.MaintenanceProjectedCard{}, domain.MaintenanceNominationCard{}, err
		}
		rawLen = len(b)
		encLen = encodedJSONFragmentBytes(b)
		if cache != nil {
			cache.rawLen, cache.encLen, cache.hasSizes = rawLen, encLen, true
		}
	}
	if rawLen <= maxRawBytes && encLen <= maxEncodedBytes {
		return proj, card, nil
	}

	prevCoverage := card.ExcerptCoverage
	card.ExcerptCoverage = "truncated"
	proj.ExcerptCoverage = "truncated"
	if cache != nil && prevCoverage != "truncated" {
		cache.hasBase = false
	}

	// Step 1: progressively trim BodyExcerpt from the unspliced original excerpt using UTF-8 head/tail windowing.
	curBodyLimit := len(card.BodyExcerpt)
	if len(origBody) < curBodyLimit {
		origBody = card.BodyExcerpt
	}
	if curBodyLimit > 0 {
		// All fields except BodyExcerpt stay constant in Step 1, and BodyExcerpt
		// has no omitempty tag, so exact raw/encoded card lengths are additive.
		var baseRaw, baseEnc int
		if cache != nil && cache.hasBase {
			baseRaw, baseEnc = cache.baseRaw, cache.baseEnc
		} else {
			baseProj := proj
			baseProj.BodyExcerpt = ""
			baseJSON, err := json.Marshal(baseProj)
			if err != nil {
				return domain.MaintenanceProjectedCard{}, domain.MaintenanceNominationCard{}, err
			}
			baseRaw = len(baseJSON) - 2
			baseEnc = encodedJSONFragmentBytes(baseJSON) - 4
			if cache != nil {
				cache.baseRaw, cache.baseEnc, cache.hasBase = baseRaw, baseEnc, true
			}
		}

		for curBodyLimit > 0 {
			rawExcess := rawLen - maxRawBytes
			encExcess := encLen - maxEncodedBytes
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
			bodyRaw, bodyEnc := jsonStringRawAndEncLens(card.BodyExcerpt)
			rawLen = baseRaw + bodyRaw
			encLen = baseEnc + bodyEnc
			if rawLen <= maxRawBytes && encLen <= maxEncodedBytes {
				proj = toProjectedNominationCard(card)
				if cache != nil {
					cache.rawLen, cache.encLen, cache.hasSizes = rawLen, encLen, true
				}
				return proj, card, nil
			}
		}
		proj = toProjectedNominationCard(card)
	}

	// Step 2: progressively drop tail display slices while preserving identity.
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

	dropped := false
	for !(rawLen <= maxRawBytes && encLen <= maxEncodedBytes) && dropStep() {
		dropped = true
		proj = toProjectedNominationCard(card)
		b, err := json.Marshal(proj)
		if err != nil {
			return domain.MaintenanceProjectedCard{}, domain.MaintenanceNominationCard{}, err
		}
		rawLen = len(b)
		encLen = encodedJSONFragmentBytes(b)
	}
	if cache != nil {
		cache.rawLen, cache.encLen, cache.hasSizes = rawLen, encLen, true
		if dropped {
			cache.hasBase = false
		}
	}
	if !(rawLen <= maxRawBytes && encLen <= maxEncodedBytes) {
		return domain.MaintenanceProjectedCard{}, domain.MaintenanceNominationCard{}, ErrMaintenanceInvalid
	}
	return proj, card, nil
}

// ProjectNominationCard enforces per-field UTF-8 limits and guarantees both the raw
// serialized card JSON and its frame-quoted JSON fragment are <= 8192 bytes while
// preserving full service identity and original TotalBodyBytes.
func ProjectNominationCard(raw domain.MaintenanceNominationCard) (domain.MaintenanceProjectedCard, domain.MaintenanceNominationCard, error) {
	var cache cardSizeCache
	return projectNominationCardCached(raw, &cache)
}

func projectNominationCardCached(raw domain.MaintenanceNominationCard, cache *cardSizeCache) (domain.MaintenanceProjectedCard, domain.MaintenanceNominationCard, error) {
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

	return shrinkNominationCardWithOrigBodyCached(card, raw.BodyExcerpt, MaxNominationCardJSONBytes, MaxNominationCardJSONBytes, cache)
}

func ComputeCardPayloadDigest(cards []domain.MaintenanceProjectedCard) (string, error) {
	raw, err := json.Marshal(cards)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func marshalNominationEnvelope(cards []domain.MaintenanceProjectedCard) ([]byte, error) {
	envelope := struct {
		Consumer string                            `json:"consumer"`
		Cards    []domain.MaintenanceProjectedCard `json:"cards"`
	}{
		Consumer: "managed-maintenance-nomination",
		Cards:    cards,
	}
	return json.Marshal(envelope)
}

func BuildNominationBatchPrompt(cards []domain.MaintenanceProjectedCard) (string, string, error) {
	if len(cards) == 0 || len(cards) > MaxNominationCardsPerBatch {
		return "", "", ErrMaintenanceInvalid
	}
	for i := range cards {
		rawCard, err := json.Marshal(cards[i])
		if err != nil || len(rawCard) > MaxNominationCardJSONBytes || encodedJSONFragmentBytes(rawCard) > MaxNominationCardJSONBytes {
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
		encodedJSONTextBytes(promptBytes)+NominationFixedFrameReserve > MaxNominationFrameBytes {
		return "", "", ErrMaintenanceInvalid
	}
	return string(promptBytes), digest, nil
}

// ProjectNominationBatchCards deterministically projects and shrinks a batch of <= 64
// nomination cards so the complete frame-encoded prompt + fixed reserve fits within
// 144 KiB BEFORE computing final stored cards, projected cards, and CardPayloadDigest.
func ProjectNominationBatchCards(rawCards []domain.MaintenanceNominationCard) ([]domain.MaintenanceNominationCard, []domain.MaintenanceProjectedCard, string, string, error) {
	if len(rawCards) == 0 || len(rawCards) > MaxNominationCardsPerBatch {
		return nil, nil, "", "", ErrMaintenanceInvalid
	}
	emptyEnv, err := marshalNominationEnvelope([]domain.MaintenanceProjectedCard{})
	if err != nil {
		return nil, nil, "", "", err
	}
	// JSON array elements are separated by ',' (1 byte raw and 1 byte frame-encoded)
	// and marshaled card objects are valid UTF-8 JSON fragments, so envelope byte
	// lengths are exact additive sums over per-card cached sizes.
	totalRaw := len(emptyEnv) + len(rawCards) - 1
	totalEnc := encodedJSONTextBytes(emptyEnv) + len(rawCards) - 1

	stored := make([]domain.MaintenanceNominationCard, len(rawCards))
	projected := make([]domain.MaintenanceProjectedCard, len(rawCards))
	caches := make([]cardSizeCache, len(rawCards))
	for i := range rawCards {
		proj, st, err := projectNominationCardCached(rawCards[i], &caches[i])
		if err != nil {
			return nil, nil, "", "", err
		}
		stored[i] = st
		projected[i] = proj
		totalRaw += caches[i].rawLen
		totalEnc += caches[i].encLen
	}

	maxAllowedEncodedPrompt := MaxNominationFrameBytes - NominationFixedFrameReserve
	for {
		if totalRaw <= maxAllowedEncodedPrompt && totalEnc <= maxAllowedEncodedPrompt {
			break
		}
		maxIdx := -1
		maxEnc := 0
		for i := range caches {
			if caches[i].encLen > maxEnc {
				maxEnc = caches[i].encLen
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
		oldRaw, oldEnc := caches[maxIdx].rawLen, caches[maxIdx].encLen
		newProj, newStored, err := shrinkNominationCardWithOrigBodyCached(stored[maxIdx], rawCards[maxIdx].BodyExcerpt, MaxNominationCardJSONBytes, targetEnc, &caches[maxIdx])
		if err != nil {
			return nil, nil, "", "", err
		}
		if caches[maxIdx].encLen >= maxEnc {
			return nil, nil, "", "", ErrMaintenanceInvalid
		}
		totalRaw += caches[maxIdx].rawLen - oldRaw
		totalEnc += caches[maxIdx].encLen - oldEnc
		stored[maxIdx] = newStored
		projected[maxIdx] = newProj
	}

	promptStr, digest, err := BuildNominationBatchPrompt(projected)
	if err != nil {
		return nil, nil, "", "", err
	}
	return stored, projected, promptStr, digest, nil
}

// PlanNominationBatches deterministically plans <= 1 batch when N <= 64 and
// <= 2*ceil(N/64) two-pass cross-project interleaved batches when N > 64.
func PlanNominationBatches(items []domain.JobItem) []plannedNominationBatch {
	sorted := make([]domain.JobItem, len(items))
	copy(sorted, items)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].ProjectID != sorted[j].ProjectID {
			return sorted[i].ProjectID < sorted[j].ProjectID
		}
		if sorted[i].VersionID != sorted[j].VersionID {
			return sorted[i].VersionID < sorted[j].VersionID
		}
		if sorted[i].PagePath != sorted[j].PagePath {
			return sorted[i].PagePath < sorted[j].PagePath
		}
		if sorted[i].RegionID != sorted[j].RegionID {
			return sorted[i].RegionID < sorted[j].RegionID
		}
		return sorted[i].ItemID < sorted[j].ItemID
	})

	n := len(sorted)
	if n < 2 {
		return nil
	}
	if n <= MaxNominationCardsPerBatch {
		return []plannedNominationBatch{
			{
				BatchID: "nomination:p0:b0000",
				Pass:    0,
				Items:   sorted,
			},
		}
	}

	numBatches := (n + MaxNominationCardsPerBatch - 1) / MaxNominationCardsPerBatch
	pass0 := make([][]domain.JobItem, numBatches)
	for idx, it := range sorted {
		b := idx % numBatches
		pass0[b] = append(pass0[b], it)
	}

	var out []plannedNominationBatch
	for b := 0; b < numBatches; b++ {
		if len(pass0[b]) >= 2 {
			out = append(out, plannedNominationBatch{
				BatchID: fmt.Sprintf("nomination:p0:b%04d", b),
				Pass:    0,
				Items:   pass0[b],
			})
		}
	}

	// Pass 1 permutes each Pass-0 coordinate (b, slot) -> b' = (b + slot + 1) % numBatches
	// so units from distinct Pass-0 windows co-occur in <= 2*ceil(N/64) total batches.
	pass1 := make([][]domain.JobItem, numBatches)
	maxSlots := 0
	for b := 0; b < numBatches; b++ {
		if len(pass0[b]) > maxSlots {
			maxSlots = len(pass0[b])
		}
	}
	for slot := 0; slot < maxSlots; slot++ {
		for b := 0; b < numBatches; b++ {
			if slot >= len(pass0[b]) {
				continue
			}
			targetB := (b + slot + 1) % numBatches
			if len(pass1[targetB]) >= MaxNominationCardsPerBatch {
				// Find first batch with remaining capacity.
				for off := 1; off < numBatches; off++ {
					alt := (targetB + off) % numBatches
					if len(pass1[alt]) < MaxNominationCardsPerBatch {
						targetB = alt
						break
					}
				}
			}
			pass1[targetB] = append(pass1[targetB], pass0[b][slot])
		}
	}
	for b := 0; b < numBatches; b++ {
		if len(pass1[b]) >= 2 {
			out = append(out, plannedNominationBatch{
				BatchID: fmt.Sprintf("nomination:p1:b%04d", b),
				Pass:    1,
				Items:   pass1[b],
			})
		}
	}
	return out
}

func decodeMaintenanceNominationOutput(
	raw []byte,
	cards []domain.MaintenanceNominationCard,
) (domain.MaintenanceNominationEnvelope, map[string]domain.MaintenanceNominationFocalResult, error) {
	var env domain.MaintenanceNominationEnvelope
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || len(cards) == 0 || len(cards) > MaxNominationCardsPerBatch {
		return env, nil, ErrMaintenanceInvalid
	}

	var topMap map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &topMap); err != nil {
		return env, nil, ErrMaintenanceInvalid
	}
	if _, hasNominations := topMap["nominations"]; !hasNominations || len(topMap) != 1 {
		return env, nil, ErrMaintenanceInvalid
	}

	type strictCandidate struct {
		CandidateUnitID *string `json:"candidate_unit_id"`
		Rationale       *string `json:"rationale"`
	}
	type strictFocalResult struct {
		FocalUnitID   *string           `json:"focal_unit_id"`
		Abstained     *bool             `json:"abstained"`
		AbstainReason *string           `json:"abstain_reason,omitempty"`
		Candidates    []strictCandidate `json:"candidates"`
	}
	type strictEnvelope struct {
		Nominations []strictFocalResult `json:"nominations"`
	}

	var sEnv strictEnvelope
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sEnv); err != nil {
		return env, nil, ErrMaintenanceInvalid
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return env, nil, ErrMaintenanceInvalid
	}
	if sEnv.Nominations == nil || len(sEnv.Nominations) == 0 || len(sEnv.Nominations) != len(cards) {
		return env, nil, ErrMaintenanceInvalid
	}

	cardByUnitID := make(map[string]domain.MaintenanceNominationCard, len(cards))
	for _, c := range cards {
		if c.UnitID == "" || c.ItemID == "" {
			return env, nil, ErrMaintenanceInvalid
		}
		cardByUnitID[c.UnitID] = c
	}

	seenFocal := make(map[string]bool, len(sEnv.Nominations))
	resolvedByItem := make(map[string]domain.MaintenanceNominationFocalResult, len(sEnv.Nominations))
	env.Nominations = make([]domain.MaintenanceNominationFocalResult, 0, len(sEnv.Nominations))

	for i := range sEnv.Nominations {
		nom := sEnv.Nominations[i]
		if nom.FocalUnitID == nil || nom.Abstained == nil || nom.Candidates == nil {
			return env, nil, ErrMaintenanceInvalid
		}
		focalUID := strings.TrimSpace(*nom.FocalUnitID)
		focalCard, ok := cardByUnitID[focalUID]
		if !ok || seenFocal[focalUID] {
			return env, nil, ErrMaintenanceInvalid
		}
		seenFocal[focalUID] = true
		if len(nom.Candidates) > maxShortlistCandidates {
			return env, nil, ErrMaintenanceInvalid
		}
		abstained := *nom.Abstained
		abstainReason := ""
		if nom.AbstainReason != nil {
			abstainReason = strings.TrimSpace(*nom.AbstainReason)
		}
		if abstained {
			if len(nom.Candidates) > 0 || abstainReason == "" {
				return env, nil, ErrMaintenanceInvalid
			}
		} else {
			if len(nom.Candidates) == 0 || abstainReason != "" {
				return env, nil, ErrMaintenanceInvalid
			}
		}

		seenCand := make(map[string]bool, len(nom.Candidates))
		rawCands := make([]domain.MaintenanceNominatedCandidate, 0, len(nom.Candidates))
		resolvedCands := make([]domain.MaintenanceNominatedCandidate, 0, len(nom.Candidates))
		for _, c := range nom.Candidates {
			if c.CandidateUnitID == nil || c.Rationale == nil {
				return env, nil, ErrMaintenanceInvalid
			}
			candUID := strings.TrimSpace(*c.CandidateUnitID)
			candCard, cOK := cardByUnitID[candUID]
			if !cOK {
				return env, nil, ErrMaintenanceInvalid
			}
			if candUID == focalUID || candCard.ItemID == focalCard.ItemID {
				return env, nil, ErrMaintenanceInvalid
			}
			if seenCand[candUID] {
				return env, nil, ErrMaintenanceInvalid
			}
			seenCand[candUID] = true
			rat := strings.TrimSpace(*c.Rationale)
			if rat == "" {
				return env, nil, ErrMaintenanceInvalid
			}
			rawCands = append(rawCands, domain.MaintenanceNominatedCandidate{
				CandidateUnitID: candUID,
				Rationale:       rat,
			})
			resolvedCands = append(resolvedCands, domain.MaintenanceNominatedCandidate{
				CandidateUnitID: candCard.ItemID,
				Rationale:       rat,
			})
		}

		env.Nominations = append(env.Nominations, domain.MaintenanceNominationFocalResult{
			FocalUnitID:   focalUID,
			Abstained:     abstained,
			AbstainReason: abstainReason,
			Candidates:    rawCands,
		})
		resolvedByItem[focalCard.ItemID] = domain.MaintenanceNominationFocalResult{
			FocalUnitID:   focalCard.ItemID,
			Abstained:     abstained,
			AbstainReason: abstainReason,
			Candidates:    resolvedCands,
		}
	}
	if len(seenFocal) != len(cards) {
		return env, nil, ErrMaintenanceInvalid
	}

	return env, resolvedByItem, nil
}

func (w *Worker) buildBatchNominationCards(
	tx app.WriteTx,
	run domain.ScanRun,
	items []domain.JobItem,
) ([]domain.MaintenanceNominationCard, []domain.MaintenanceProjectedCard, []domain.MaintenanceExplanation, string, string, error) {
	if len(items) < 2 || len(items) > MaxNominationCardsPerBatch {
		return nil, nil, nil, "", "", ErrMaintenanceInvalid
	}

	unitIDByKey := make(map[string]string, len(items))
	unitIDByVer := make(map[string][]string, len(items))
	unitIDByVerPage := make(map[string][]string, len(items))
	sigs := make([]unitSignals, len(items))
	exps := make([]domain.MaintenanceExplanation, len(items))
	cvs := make([]domain.ScanCapturedVersion, len(items))
	docs := make([]domain.Document, len(items))
	rawBodies := make([]string, len(items))

	cfgNom, err := tx.Configuration()
	if err != nil {
		return nil, nil, nil, "", "", err
	}
	for i, it := range items {
		uid := fmt.Sprintf("u%02d", i+1)
		itemProvider, ok := w.projectProviderID(tx, cfgNom.Value, it.ProjectID)
		if !ok {
			return nil, nil, nil, "", "", domain.ErrDenied
		}
		cv, doc, _, ok := w.checkCandidateTargetFence(tx, run, it.VersionID, itemProvider)
		if !ok {
			return nil, nil, nil, "", "", domain.ErrDenied
		}
		sig, err := extractScopeThemes(tx, cv, it.PagePath, it.RegionID)
		if err != nil {
			return nil, nil, nil, "", "", err
		}
		exp, expOK := w.resolveUnitExplanation(tx, cv, doc.ID, it.PagePath, it.RegionID, "card", sig.Title)
		if !expOK {
			return nil, nil, nil, "", "", domain.ErrNotFound
		}
		exp.UnitID = uid
		exp.UnitKind = it.UnitKind
		exp.ItemID = it.ItemID

		_, _, _, sBody, _ := tx.ScanSearchText(it.VersionID, it.PagePath, it.RegionID)
		if strings.TrimSpace(sBody) == "" {
			sBody = sig.Excerpt
		}

		cvs[i] = cv
		docs[i] = doc
		sigs[i] = sig
		exps[i] = exp
		rawBodies[i] = strings.TrimSpace(sBody)

		uKey := candidateUnitKeyString(it.VersionID, it.PagePath, it.RegionID)
		unitIDByKey[uKey] = uid
		unitIDByVer[it.VersionID] = append(unitIDByVer[it.VersionID], uid)
		unitIDByVerPage[it.VersionID+"\x00"+it.PagePath] = append(unitIDByVerPage[it.VersionID+"\x00"+it.PagePath], uid)
	}

	rawCards := make([]domain.MaintenanceNominationCard, len(items))

	for i, it := range items {
		uid := fmt.Sprintf("u%02d", i+1)
		sig := sigs[i]

		var srcPaths []string
		for sp := range sig.SourcePaths {
			srcPaths = append(srcPaths, sp)
		}
		sort.Strings(srcPaths)

		var authoredUIDs []string
		seenRefUID := map[string]bool{}
		for _, ref := range sig.OutgoingRefs {
			var refPage, refReg string
			if ref.TargetPagePath != nil {
				refPage = *ref.TargetPagePath
			}
			if ref.TargetRegionID != nil {
				refReg = *ref.TargetRegionID
			}
			var matched []string
			if uKey := candidateUnitKeyString(ref.TargetVersionID, refPage, refReg); unitIDByKey[uKey] != "" {
				matched = append(matched, unitIDByKey[uKey])
			} else if refReg == "" && refPage != "" {
				matched = append(matched, unitIDByVerPage[ref.TargetVersionID+"\x00"+refPage]...)
			} else if refPage == "" && refReg == "" {
				matched = append(matched, unitIDByVer[ref.TargetVersionID]...)
			}
			for _, mUID := range matched {
				if mUID != "" && mUID != uid && !seenRefUID[mUID] {
					seenRefUID[mUID] = true
					authoredUIDs = append(authoredUIDs, mUID)
				}
			}
		}
		sort.Strings(authoredUIDs)

		var sharedSourceUIDs []string
		if len(sig.SourcePaths) > 0 {
			for j := range items {
				if i == j {
					continue
				}
				otherUID := fmt.Sprintf("u%02d", j+1)
				for sp := range sig.SourcePaths {
					if sigs[j].SourcePaths[sp] {
						sharedSourceUIDs = append(sharedSourceUIDs, otherUID)
						break
					}
				}
			}
			sort.Strings(sharedSourceUIDs)
		}

		bodyText := rawBodies[i]
		totalBodyBytes := len(bodyText)
		rawCards[i] = domain.MaintenanceNominationCard{
			UnitID:              uid,
			ItemID:              it.ItemID,
			UnitKind:            it.UnitKind,
			ProjectID:           it.ProjectID,
			DocumentID:          docs[i].ID,
			VersionID:           it.VersionID,
			PagePath:            it.PagePath,
			RegionID:            it.RegionID,
			TargetSetID:         cvs[i].TargetSetID,
			ObjectHash:          exps[i].ObjectHash,
			ByteSize:            exps[i].Size,
			Title:               sig.Title,
			Headings:            sig.Headings,
			DeclaredTopics:      sig.Themes,
			SourcePaths:         srcPaths,
			BodyExcerpt:         bodyText,
			ExcerptCoverage:     "full",
			TotalBodyBytes:      totalBodyBytes,
			AuthoredRefUnitIDs:  authoredUIDs,
			SharedSourceUnitIDs: sharedSourceUIDs,
		}
	}

	cards, projected, promptStr, digest, err := ProjectNominationBatchCards(rawCards)
	if err != nil {
		return nil, nil, nil, "", "", err
	}
	return cards, projected, exps, promptStr, digest, nil
}

func isStructuralReadyItem(item domain.JobItem) bool {
	if len(item.Detail) == 0 {
		return false
	}
	var d struct {
		StructuralReady bool `json:"structural_ready"`
	}
	if json.Unmarshal(item.Detail, &d) != nil {
		return false
	}
	return d.StructuralReady
}

func (w *Worker) collectEligibleSemanticItems(
	tx app.WriteTx,
	j domain.Job,
	run domain.ScanRun,
	cfgJSON []byte,
) ([]domain.JobItem, map[string]domain.JobItem, bool, error) {
	if !run.EnumerationComplete {
		return nil, nil, false, nil
	}
	var allItems []domain.JobItem
	afterOrdinal := 0
	for {
		page, err := tx.JobItems(j.ID, afterOrdinal, 128)
		if err != nil {
			return nil, nil, false, err
		}
		if len(page) == 0 {
			break
		}
		allItems = append(allItems, page...)
		afterOrdinal = page[len(page)-1].Ordinal
		if len(page) < 128 {
			break
		}
	}

	var eligible []domain.JobItem
	byID := make(map[string]domain.JobItem, len(allItems))
	allStructuralReady := true
	cfgObj := domain.Configuration{Value: cfgJSON}
	for _, it := range allItems {
		if (it.State == "pending" || it.State == "running") && !isStructuralReadyItem(it) {
			allStructuralReady = false
		}
		if it.UnitKind != "version" && it.UnitKind != "page" && it.UnitKind != "region" {
			continue
		}
		if !isStructuralReadyItem(it) {
			continue
		}
		if it.State != "pending" && it.State != "running" && it.State != "completed" {
			continue
		}
		if _, _, _, fenced := w.checkItemFence(tx, j, run, it); fenced {
			continue
		}
		itemProvider, itemProviderOK := w.projectProviderID(tx, cfgJSON, it.ProjectID)
		if !itemProviderOK {
			continue
		}
		pPol, pErr := app.ResolveCurrentScanPolicy(cfgObj, run.EffectivePolicy, it.ProjectID)
		if pErr != nil {
			continue
		}
		if pPol.AutoApply.RelatedExplanation == "disabled" &&
			pPol.AutoApply.TopicAssignment == "disabled" &&
			pPol.ContentGeneration == "disabled" {
			continue
		}
		cv, doc, _, ok := w.checkCandidateTargetFence(tx, run, it.VersionID, itemProvider)
		if !ok {
			continue
		}
		if _, expOK := w.resolveUnitExplanation(tx, cv, doc.ID, it.PagePath, it.RegionID, "card", ""); !expOK {
			continue
		}
		byID[it.ItemID] = it
		if it.Stage == "inspect" && (it.State == "pending" || it.State == "running") {
			eligible = append(eligible, it)
		}
	}
	return eligible, byID, allStructuralReady, nil
}

func planScopedNominationBatches(eligible []domain.JobItem, run domain.ScanRun, cfgJSON []byte, replanGen int) []plannedNominationBatch {
	if len(eligible) < 2 {
		return nil
	}
	byProvider := map[string][]domain.JobItem{}
	var providerOrder []string
	for _, it := range eligible {
		pid := projectConfiguredProviderID(cfgJSON, it.ProjectID)
		if _, seen := byProvider[pid]; !seen {
			providerOrder = append(providerOrder, pid)
		}
		byProvider[pid] = append(byProvider[pid], it)
	}
	if len(providerOrder) <= 1 {
		return planSingleProviderNominationBatches(eligible, run, cfgJSON, replanGen)
	}
	sort.Strings(providerOrder)
	var planned []plannedNominationBatch
	for _, pid := range providerOrder {
		items := byProvider[pid]
		if len(items) < 2 {
			continue
		}
		batches := planSingleProviderNominationBatches(items, run, cfgJSON, replanGen)
		for i := range batches {
			batches[i].BatchID = fmt.Sprintf("nomination:prov:%s:%s", pid, strings.TrimPrefix(batches[i].BatchID, "nomination:"))
		}
		planned = append(planned, batches...)
	}
	return planned
}

func planSingleProviderNominationBatches(eligible []domain.JobItem, run domain.ScanRun, cfgJSON []byte, replanGen int) []plannedNominationBatch {
	if len(eligible) < 2 {
		return nil
	}
	cfgObj := domain.Configuration{Value: cfgJSON}
	distinctProjects := map[string]bool{}
	for _, it := range eligible {
		if it.ProjectID != "" {
			distinctProjects[it.ProjectID] = true
		}
	}
	var rawPlanned []plannedNominationBatch
	if len(distinctProjects) <= 1 {
		rawPlanned = PlanNominationBatches(eligible)
	} else {
		var crossEligible []domain.JobItem
		sameProjectOnly := map[string][]domain.JobItem{}
		var sameProjectOrder []string
		for _, it := range eligible {
			pPol, pErr := app.ResolveCurrentScanPolicy(cfgObj, run.EffectivePolicy, it.ProjectID)
			if pErr == nil && pPol.AutoApply.RelatedExplanation != "disabled" {
				crossEligible = append(crossEligible, it)
			} else {
				if _, seen := sameProjectOnly[it.ProjectID]; !seen {
					sameProjectOrder = append(sameProjectOrder, it.ProjectID)
				}
				sameProjectOnly[it.ProjectID] = append(sameProjectOnly[it.ProjectID], it)
			}
		}
		if len(crossEligible) >= 2 {
			rawPlanned = append(rawPlanned, PlanNominationBatches(crossEligible)...)
		}
		sort.Strings(sameProjectOrder)
		for _, pid := range sameProjectOrder {
			pItems := sameProjectOnly[pid]
			if len(pItems) >= 2 {
				pBatches := PlanNominationBatches(pItems)
				for i := range pBatches {
					pBatches[i].BatchID = fmt.Sprintf("nomination:proj:%s:%s", pid, strings.TrimPrefix(pBatches[i].BatchID, "nomination:"))
				}
				rawPlanned = append(rawPlanned, pBatches...)
			}
		}
	}
	if replanGen > 0 {
		for i := range rawPlanned {
			rawPlanned[i].BatchID = fmt.Sprintf("nomination:r%d:%s", replanGen, strings.TrimPrefix(rawPlanned[i].BatchID, "nomination:"))
		}
	}
	return rawPlanned
}

func (w *Worker) stepGlobalNominationPrephase(
	tx app.WriteTx,
	j domain.Job,
	run *domain.ScanRun,
	cfgJSON []byte,
	maxAttempts int,
	nowStr string,
) (globalNominationStatus, error) {
	status := globalNominationStatus{
		ByItemID: map[string]aggregatedUnitNomination{},
		ItemByID: map[string]domain.JobItem{},
	}

	eligible, byID, allStructuralReady, err := w.collectEligibleSemanticItems(tx, j, *run, cfgJSON)
	if err != nil {
		return status, err
	}
	status.ItemByID = byID
	status.EligibleUnitCount = len(eligible)
	if !allStructuralReady {
		return status, nil
	}

	allIntents, err := tx.MaintenanceIntentsByScan(j.ID)
	if err != nil {
		return status, err
	}
	nomIntentsByBatch := map[string]domain.MaintenanceIntent{}
	var existingBatchOrder []string
	for _, m := range allIntents {
		if m.Mode == domain.MaintenanceModeSemanticNomination {
			bid := m.BatchID
			if bid == "" {
				bid = m.ItemID
			}
			if bid != "" {
				if _, seen := nomIntentsByBatch[bid]; !seen {
					existingBatchOrder = append(existingBatchOrder, bid)
				}
				nomIntentsByBatch[bid] = m
			}
		}
	}
	sort.Strings(existingBatchOrder)

	var planned []plannedNominationBatch
	preDispatchInvalidated := 0
	isPreDispatchInvalidated := map[string]bool{}
	handledByDispatchedOrCompleted := map[string]bool{}
	for bid, m := range nomIntentsByBatch {
		if m.Purged || m.NominationState == "invalidated" || m.NominationState == "skipped" {
			if m.JobID != "" {
				if unsent, uErr := nominationChildDefinitelyUnsent(tx, m.JobID); uErr == nil && unsent {
					preDispatchInvalidated++
					isPreDispatchInvalidated[bid] = true
					continue
				}
			}
			for _, itemID := range m.BatchItemIDs {
				handledByDispatchedOrCompleted[itemID] = true
			}
		}
	}
	for bid, m := range nomIntentsByBatch {
		if isPreDispatchInvalidated[bid] {
			continue
		}
		if batchReplanGen(bid) < preDispatchInvalidated {
			for _, itemID := range m.BatchItemIDs {
				handledByDispatchedOrCompleted[itemID] = true
			}
		}
	}
	if len(byID) == len(eligible) {
		var remainingEligible []domain.JobItem
		for _, it := range eligible {
			if it.State == "completed" || handledByDispatchedOrCompleted[it.ItemID] {
				continue
			}
			remainingEligible = append(remainingEligible, it)
		}
		if len(remainingEligible) >= 2 {
			planned = planScopedNominationBatches(remainingEligible, *run, cfgJSON, preDispatchInvalidated)
		}
	}
	if len(nomIntentsByBatch) == 0 && len(planned) == 0 {
		status.Settled = true
		status.Coverage = "single_batch"
		return status, nil
	}

	// Build ordered batch descriptors: preserve any already-created batch IDs first,
	// plus any remaining planned batches in deterministic order that are not already
	// covered by an active or completed same-pass batch.
	plannedByID := map[string]plannedNominationBatch{}
	var orderedBatchIDs []string
	seenBatchID := map[string]bool{}
	for _, bid := range existingBatchOrder {
		if !seenBatchID[bid] {
			seenBatchID[bid] = true
			orderedBatchIDs = append(orderedBatchIDs, bid)
		}
	}
	for _, b := range planned {
		if seenBatchID[b.BatchID] {
			plannedByID[b.BatchID] = b
			continue
		}
		if plannedBatchCoveredByExisting(b, nomIntentsByBatch) {
			continue
		}
		plannedByID[b.BatchID] = b
		seenBatchID[b.BatchID] = true
		orderedBatchIDs = append(orderedBatchIDs, b.BatchID)
	}
	// If existing active/completed batches recorded a smaller TotalPlannedBatches (e.g., single_batch=1)
	// without pre-dispatch replanning, cap orderedBatchIDs while preserving existingBatchOrder at the front.
	if preDispatchInvalidated == 0 {
		for _, m := range nomIntentsByBatch {
			if m.TotalPlannedBatches > 0 && len(orderedBatchIDs) > m.TotalPlannedBatches && len(existingBatchOrder) <= m.TotalPlannedBatches {
				orderedBatchIDs = orderedBatchIDs[:m.TotalPlannedBatches]
				break
			}
		}
	}
	totalPlanned := len(orderedBatchIDs) - preDispatchInvalidated
	if totalPlanned < 0 {
		totalPlanned = 0
	}
	status.TotalPlanned = totalPlanned

	partialLifecycle := false
	partialBudget := false
	cfgObj := domain.Configuration{Value: cfgJSON}

	for _, bid := range orderedBatchIDs {
		if intent, exists := nomIntentsByBatch[bid]; exists {
			if !isPreDispatchInvalidated[bid] && intent.TotalPlannedBatches > totalPlanned {
				totalPlanned = intent.TotalPlannedBatches
				status.TotalPlanned = totalPlanned
			}
			if intent.Purged || intent.NominationState == "invalidated" || intent.NominationState == "skipped" {
				if !isPreDispatchInvalidated[bid] || len(planned) == 0 {
					partialLifecycle = true
				}
				continue
			}

			child, cErr := tx.Job(intent.JobID)
			if cErr != nil {
				return status, cErr
			}
			childTerminal := child.State == "completed" || child.State == "failed" || child.State == "cancelled"

			// Check if any covered card in this batch is now fenced or policy-denied.
			cardFenced := false
			batchProjects := map[string]bool{}
			for _, card := range intent.Cards {
				if card.ProjectID != "" {
					batchProjects[card.ProjectID] = true
				}
			}
			crossProjBatch := len(batchProjects) > 1
			for _, card := range intent.Cards {
				it, itErr := tx.JobItem(j.ID, card.ItemID)
				if itErr != nil {
					cardFenced = true
					break
				}
				if _, _, _, fenced := w.checkItemFence(tx, j, *run, it); fenced {
					cardFenced = true
					break
				}
				cardProvider, ok := w.projectProviderID(tx, cfgJSON, card.ProjectID)
				if !ok {
					cardFenced = true
					break
				}
				if _, _, _, ok := w.checkCandidateTargetFence(tx, *run, card.VersionID, cardProvider); !ok {
					cardFenced = true
					break
				}
				pPol, pErr := app.ResolveCurrentScanPolicy(cfgObj, run.EffectivePolicy, card.ProjectID)
				if pErr != nil ||
					(pPol.AutoApply.RelatedExplanation == "disabled" && pPol.AutoApply.TopicAssignment == "disabled" && pPol.ContentGeneration == "disabled") ||
					(crossProjBatch && pPol.AutoApply.RelatedExplanation == "disabled") {
					cardFenced = true
					break
				}
			}

			if cardFenced {
				partialLifecycle = true
				if !childTerminal {
					if err := w.cancelSingleRepairChild(tx, child.ID, "batch_card_fenced", nowStr); err != nil {
						return status, err
					}
					child, cErr = tx.Job(intent.JobID)
					if cErr != nil {
						return status, cErr
					}
					childTerminal = child.State == "completed" || child.State == "failed" || child.State == "cancelled"
				}
				if child.ProviderAttempts != nil && (child.ProviderAttempts.Unknown > 0 || child.ProviderAttempts.LatestState == "result_saved") && !childTerminal {
					if nominationChildAwaitingLiveLocalCancel(tx, child) {
						return status, nil
					}
					reason := child.Error
					if reason == "" {
						reason = "outcome_unknown"
					}
					if err := tx.PauseProviderJob(j.ID, reason); err != nil {
						return status, err
					}
					return status, nil
				}
				if !childTerminal {
					return status, nil
				}
				intent.NominationState = "invalidated"
				intent.NominationReason = "batch_card_fenced"
				intent.PreparedOutputJSON = nil
				if err := tx.UpdateMaintenanceIntent(intent); err != nil {
					return status, err
				}
				app.RecordScanPolicyAudit(tx, run, "nomination_batch_invalidated")
				if err := tx.UpdateScanRun(*run); err != nil {
					return status, err
				}
				if unsent, uErr := nominationChildDefinitelyUnsent(tx, child.ID); uErr == nil && unsent {
					return status, nil
				}
				continue
			}

			switch child.State {
			case "completed":
				if intent.NominationState != "completed" {
					intent.NominationState = "completed"
					if err := tx.UpdateMaintenanceIntent(intent); err != nil {
						return status, err
					}
				}
				if len(intent.PreparedOutputJSON) > 0 {
					var prep domain.PreparedMaintenanceNominationPayload
					if json.Unmarshal(intent.PreparedOutputJSON, &prep) == nil {
						status.VisitedBatchIDs = append(status.VisitedBatchIDs, bid)
						for itemID, res := range prep.Shortlists {
							agg := status.ByItemID[itemID]
							agg.HasCompletedResult = true
							agg.VisitedBatchIDs = append(agg.VisitedBatchIDs, bid)
							if len(res.Candidates) > 0 {
								agg.Abstained = false
								agg.AbstainReason = ""
								agg.Candidates = append(agg.Candidates, res.Candidates...)
							} else if res.Abstained && len(agg.Candidates) == 0 {
								agg.Abstained = true
								if agg.AbstainReason == "" {
									agg.AbstainReason = res.AbstainReason
								}
							}
							status.ByItemID[itemID] = agg
						}
					}
				}
				continue

			case "queued", "running", "reconciling", "cancelling":
				return status, nil

			case "paused":
				if child.ProviderAttempts != nil && (child.ProviderAttempts.Unknown > 0 || child.ProviderAttempts.LatestState == "result_saved") {
					reason := child.Error
					if reason == "" {
						reason = "outcome_unknown"
					}
					if err := tx.PauseProviderJob(j.ID, reason); err != nil {
						return status, err
					}
					return status, nil
				}
				if child.Error == "authority_reconciliation_required" || child.Error == "dispatch_not_authorized" {
					if unsent, uErr := nominationChildDefinitelyUnsent(tx, child.ID); uErr == nil && unsent {
						if err := w.cancelSingleRepairChild(tx, child.ID, child.Error, nowStr); err != nil {
							return status, err
						}
						intent.NominationState = "invalidated"
						intent.NominationReason = child.Error
						intent.PreparedOutputJSON = nil
						if err := tx.UpdateMaintenanceIntent(intent); err != nil {
							return status, err
						}
						app.RecordScanPolicyAudit(tx, run, "nomination_batch_invalidated")
						if err := tx.UpdateScanRun(*run); err != nil {
							return status, err
						}
						return status, nil
					}
				}
				switch child.Error {
				case "outcome_unknown", "saved_result_requires_continuation", "reconciliation_required", "authority_reconciliation_required", "preparation_failed", "captured_input_unavailable", "captured_input_invalid", "auth_required", "provider_rate_limited":
					if err := tx.PauseProviderJob(j.ID, child.Error); err != nil {
						return status, err
					}
					return status, nil
				case "quota_exhausted", "provider_budget_exhausted", "usage_not_allowed", "provider_attempt_budget_exhausted":
					stopReason := child.Error
					if err := w.cancelSingleRepairChild(tx, child.ID, stopReason, nowStr); err != nil {
						return status, err
					}
					intent.NominationState = "invalidated"
					intent.NominationReason = stopReason
					intent.PreparedOutputJSON = nil
					if err := tx.UpdateMaintenanceIntent(intent); err != nil {
						return status, err
					}
					run.Report.Semantic.Reason = stopReason
					run.Report.Semantic.Status = "unable_to_verify"
					if err := tx.UpdateScanRun(*run); err != nil {
						return status, err
					}
					partialBudget = true
				default:
					cancelReason := child.Error
					if cancelReason == "" {
						cancelReason = "paused_child_cancelled"
					}
					if err := w.cancelSingleRepairChild(tx, child.ID, cancelReason, nowStr); err != nil {
						return status, err
					}
					child, cErr = tx.Job(intent.JobID)
					if cErr != nil {
						return status, cErr
					}
					childTerminal = child.State == "completed" || child.State == "failed" || child.State == "cancelled"
					if child.ProviderAttempts != nil && (child.ProviderAttempts.Unknown > 0 || child.ProviderAttempts.LatestState == "result_saved") && !childTerminal {
						reason := child.Error
						if reason == "" {
							reason = "outcome_unknown"
						}
						if err := tx.PauseProviderJob(j.ID, reason); err != nil {
							return status, err
						}
						return status, nil
					}
					if !childTerminal {
						return status, nil
					}
					intent.NominationState = "invalidated"
					intent.NominationReason = cancelReason
					intent.PreparedOutputJSON = nil
					if err := tx.UpdateMaintenanceIntent(intent); err != nil {
						return status, err
					}
					if unsent, uErr := nominationChildDefinitelyUnsent(tx, child.ID); uErr == nil && unsent {
						return status, nil
					}
					partialLifecycle = true
					continue
				}
				if partialBudget {
					break
				}

			default: // failed or cancelled
				if child.ProviderAttempts != nil && (child.ProviderAttempts.Unknown > 0 || child.ProviderAttempts.LatestState == "result_saved") {
					reason := child.Error
					if reason == "" {
						reason = "outcome_unknown"
					}
					if err := tx.PauseProviderJob(j.ID, reason); err != nil {
						return status, err
					}
					return status, nil
				}
				intent.NominationState = "invalidated"
				intent.NominationReason = child.Error
				intent.PreparedOutputJSON = nil
				if err := tx.UpdateMaintenanceIntent(intent); err != nil {
					return status, err
				}
				if scanProviderStopReason(child.Error) {
					run.Report.Semantic.Reason = child.Error
					run.Report.Semantic.Status = "unable_to_verify"
					if err := tx.UpdateScanRun(*run); err != nil {
						return status, err
					}
					partialBudget = true
					break
				}
				if unsent, uErr := nominationChildDefinitelyUnsent(tx, child.ID); uErr == nil && unsent {
					return status, nil
				}
				partialLifecycle = true
				continue
			}
		}

		// Batch intent does not exist yet; create the next planned nomination child job.
		plan, hasPlan := plannedByID[bid]
		if !hasPlan || len(plan.Items) < 2 {
			partialLifecycle = true
			continue
		}

		if scanProviderStopReason(run.Report.Semantic.Reason) {
			partialBudget = true
			break
		}
		_, _, canAdmit, exhausted, err := app.ScanAttemptBudgetStatus(tx, j.ID, "", "", maxAttempts)
		if err != nil {
			return status, err
		}
		if maxAttempts > 0 && !canAdmit {
			if !exhausted {
				return status, nil
			}
			run.Report.BudgetExhausted = true
			run.Report.Semantic.Reason = "provider_attempt_budget_exhausted"
			if err := tx.UpdateScanRun(*run); err != nil {
				return status, err
			}
			partialBudget = true
			break
		}

		cards, _, exps, promptStr, cardDigest, err := w.buildBatchNominationCards(tx, *run, plan.Items)
		if err != nil {
			partialLifecycle = true
			continue
		}

		childID, err := service.NewID()
		if err != nil {
			return status, err
		}
		batchItemIDs := make([]string, len(cards))
		for i, c := range cards {
			batchItemIDs[i] = c.ItemID
		}

		firstCard := cards[0]
		var pagePtr, regPtr *string
		if firstCard.PagePath != "" {
			p := firstCard.PagePath
			pagePtr = &p
		}
		if firstCard.RegionID != "" {
			r := firstCard.RegionID
			regPtr = &r
		}
		batchProvider, _ := w.projectProviderID(tx, cfgJSON, firstCard.ProjectID)
		firstCV, _, _, _ := w.checkCandidateTargetFence(tx, *run, firstCard.VersionID, batchProvider)

		maintInv := &domain.MaintenanceInvocation{
			Mode:              domain.MaintenanceModeSemanticNomination,
			ScanJobID:         j.ID,
			ItemID:            bid,
			BatchID:           bid,
			BatchItemIDs:      batchItemIDs,
			CardPayloadDigest: cardDigest,
			UnitKind:          firstCard.UnitKind,
			ProjectID:         firstCard.ProjectID,
			DocumentID:        firstCard.DocumentID,
			VersionID:         firstCard.VersionID,
			PagePath:          pagePtr,
			RegionID:          regPtr,
			SourceMode:        firstCV.SelectedMode,
			Explanations:      exps,
		}
		inv := domain.ProviderInvocation{
			Prompt:      promptStr,
			Maintenance: maintInv,
		}
		docIDCopy := firstCard.DocumentID
		targetBytes, _ := json.Marshal(map[string]any{
			"action":      "maintenance_nomination",
			"project_id":  firstCard.ProjectID,
			"document_id": &docIDCopy,
			"version_id":  firstCard.VersionID,
			"page_path":   pagePtr,
			"region_id":   regPtr,
			"scan_job_id": j.ID,
			"item_id":     bid,
			"batch_id":    bid,
		})

		identityFn, idOK := w.identityFor(batchProvider)
		if !idOK {
			return status, domain.ErrDenied
		}
		reqSHA, err := identityFn(run.PrincipalID, targetBytes, inv, nil)
		if err != nil {
			return status, err
		}
		authState, err := tx.AuthState()
		if err != nil {
			return status, err
		}
		credScope := run.CapturedScope
		if run.AuthKind == "owner" {
			credScope = domain.CredentialScope{Kind: "owner"}
		}

		pScope := domain.ProviderScope{
			Purpose:         "body",
			PrincipalID:     run.PrincipalID,
			AuthEpoch:       authState.AuthEpoch,
			CredentialScope: credScope,
			ProviderID:      batchProvider,
			RequestSHA:      reqSHA,
			Target:          targetBytes,
			Invocation:      &inv,
		}
		scopeBytes, _ := json.Marshal(pScope)

		perms := map[string]int64{}
		for _, exp := range exps {
			if rev, ok := run.PermissionsRevisions[exp.ProjectID]; ok {
				perms[exp.ProjectID] = rev
			}
		}

		coverageKind := "single_batch"
		if totalPlanned > 1 {
			coverageKind = "bounded_window_scope"
		}
		intent := domain.MaintenanceIntent{
			JobID:               childID,
			ScanJobID:           j.ID,
			ItemID:              bid,
			Mode:                domain.MaintenanceModeSemanticNomination,
			BatchID:             bid,
			BatchPass:           plan.Pass,
			TotalPlannedBatches: totalPlanned,
			BatchItemIDs:        batchItemIDs,
			Cards:               cards,
			CardPayloadDigest:   cardDigest,
			NominationState:     "pending",
			NominationReason:    coverageKind,
			UnitKind:            firstCard.UnitKind,
			ProjectID:           firstCard.ProjectID,
			DocumentID:          firstCard.DocumentID,
			VersionID:           firstCard.VersionID,
			PagePath:            firstCard.PagePath,
			RegionID:            firstCard.RegionID,
			SourceMode:          firstCV.SelectedMode,
			AdmissionReady:      true,
		}
		if err := tx.CreateMaintenanceJob(domain.Job{
			ID:             childID,
			Kind:           "maintenance",
			ParentID:       j.ID,
			State:          "queued",
			Scope:          scopeBytes,
			ConfigRevision: run.ConfigRevision,
			Permissions:    perms,
		}, intent); err != nil {
			return status, err
		}
		return status, nil
	}

	activeExistingCount := len(existingBatchOrder) - preDispatchInvalidated
	if activeExistingCount < totalPlanned && !partialBudget && !partialLifecycle {
		if run.Report.BudgetExhausted {
			partialBudget = true
		} else {
			partialLifecycle = true
		}
	}
	status.Settled = true
	switch {
	case partialBudget:
		status.Coverage = "partial_budget"
	case partialLifecycle:
		status.Coverage = "partial_lifecycle"
	case totalPlanned > 1:
		status.Coverage = "bounded_window_scope"
	default:
		status.Coverage = "single_batch"
	}
	return status, nil
}

func (w *Worker) mergeNominatedShortlist(
	tx app.WriteTx,
	cfg domain.Configuration,
	run domain.ScanRun,
	focalItem domain.JobItem,
	baseShortlist domain.CandidateShortlist,
	nomStatus globalNominationStatus,
) domain.CandidateShortlist {
	agg, hasNom := nomStatus.ByItemID[focalItem.ItemID]
	if !hasNom || len(agg.Candidates) == 0 {
		return baseShortlist
	}

	baseByUnit := map[string]domain.CandidateTarget{}
	var structuralAnchors []domain.CandidateTarget
	var lexicalFallbacks []domain.CandidateTarget
	for _, cand := range baseShortlist.Candidates {
		uKey := candidateUnitKeyString(cand.VersionID, cand.PagePath, cand.RegionID)
		baseByUnit[uKey] = cand
		isAnchor := false
		for _, sig := range cand.Signals {
			if sig.Kind == "authored_reference" || sig.Kind == "source_path_overlap" {
				isAnchor = true
				break
			}
		}
		if isAnchor {
			structuralAnchors = append(structuralAnchors, cand)
		} else {
			lexicalFallbacks = append(lexicalFallbacks, cand)
		}
	}

	selected := make([]domain.CandidateTarget, 0, maxShortlistCandidates)
	seenUnit := map[string]bool{}

	// 1. Structural anchors (authored_reference, source_path_overlap) first.
	for _, anc := range structuralAnchors {
		uKey := candidateUnitKeyString(anc.VersionID, anc.PagePath, anc.RegionID)
		if seenUnit[uKey] {
			continue
		}
		for _, nc := range agg.Candidates {
			if candIt, ok := nomStatus.ItemByID[nc.CandidateUnitID]; ok {
				if candidateUnitKeyString(candIt.VersionID, candIt.PagePath, candIt.RegionID) == uKey {
					anc.Signals = append(anc.Signals, domain.CandidateSignal{
						Kind:   "semantic_nomination",
						Weight: 5.5,
						Detail: formatUnverifiedNominationHint(nc.Rationale),
					})
					anc.Score += 5.5
					break
				}
			}
		}
		seenUnit[uKey] = true
		selected = append(selected, anc)
		if len(selected) >= maxShortlistCandidates {
			break
		}
	}

	// 2. Validated model-nominated candidates from completed valid nomination batches.
	for idx, nc := range agg.Candidates {
		if len(selected) >= maxShortlistCandidates {
			break
		}
		candItem, ok := nomStatus.ItemByID[nc.CandidateUnitID]
		if !ok {
			continue
		}
		if candItem.VersionID == focalItem.VersionID && candItem.PagePath == focalItem.PagePath && candItem.RegionID == focalItem.RegionID {
			continue
		}
		uKey := candidateUnitKeyString(candItem.VersionID, candItem.PagePath, candItem.RegionID)
		if seenUnit[uKey] {
			continue
		}
		candProvider, _ := w.projectProviderID(tx, cfg.Value, candItem.ProjectID)
		cv, doc, _, ok := w.checkCandidateTargetFence(tx, run, candItem.VersionID, candProvider)
		if !ok || !crossProjectCandidateAllowed(cfg, run, focalItem.ProjectID, doc.ProjectID) {
			continue
		}
		rankBoost := float64(maxShortlistCandidates-idx) * 0.1
		if existing, exists := baseByUnit[uKey]; exists {
			existing.Signals = append([]domain.CandidateSignal{
				{
					Kind:   "semantic_nomination",
					Weight: 5.5,
					Detail: formatUnverifiedNominationHint(nc.Rationale),
				},
			}, existing.Signals...)
			existing.Score += 5.5 + rankBoost
			seenUnit[uKey] = true
			selected = append(selected, existing)
			continue
		}

		candSig, err := extractScopeThemes(tx, cv, candItem.PagePath, candItem.RegionID)
		if err != nil {
			continue
		}
		seenUnit[uKey] = true
		selected = append(selected, domain.CandidateTarget{
			ProjectID:   cv.ProjectID,
			DocumentID:  doc.ID,
			VersionID:   cv.VersionID,
			PagePath:    candItem.PagePath,
			RegionID:    candItem.RegionID,
			UnitKind:    candItem.UnitKind,
			TargetSetID: cv.TargetSetID,
			Title:       candSig.Title,
			Score:       5.5 + rankBoost,
			Signals: []domain.CandidateSignal{
				{
					Kind:   "semantic_nomination",
					Weight: 5.5,
					Detail: formatUnverifiedNominationHint(nc.Rationale),
				},
			},
		})
	}

	// 3. Deterministic lexical candidates only for remaining slots up to maxShortlistCandidates.
	for _, lex := range lexicalFallbacks {
		if len(selected) >= maxShortlistCandidates {
			break
		}
		uKey := candidateUnitKeyString(lex.VersionID, lex.PagePath, lex.RegionID)
		if seenUnit[uKey] {
			continue
		}
		seenUnit[uKey] = true
		selected = append(selected, lex)
	}

	out := baseShortlist
	out.Candidates = selected
	fpCandidates := make([]domain.CandidateTarget, len(selected))
	copy(fpCandidates, selected)
	for i := range fpCandidates {
		fpCandidates[i].TargetSetID = ""
	}
	fpBytes, _ := json.Marshal(struct {
		VersionID  string                   `json:"version_id"`
		PagePath   string                   `json:"page_path"`
		RegionID   string                   `json:"region_id"`
		Themes     []string                 `json:"themes"`
		Candidates []domain.CandidateTarget `json:"candidates"`
	}{
		VersionID:  out.VersionID,
		PagePath:   out.PagePath,
		RegionID:   out.RegionID,
		Themes:     out.Themes,
		Candidates: fpCandidates,
	})
	sum := sha256.Sum256(fpBytes)
	out.ShortlistFingerprint = "sha256:" + hex.EncodeToString(sum[:])
	return out
}

func (w *Worker) appendSiblingFallbackIfEmpty(
	tx app.WriteTx,
	run domain.ScanRun,
	focalItem domain.JobItem,
	focalCV domain.ScanCapturedVersion,
	focalDoc domain.Document,
	shortlist domain.CandidateShortlist,
) domain.CandidateShortlist {
	if len(shortlist.Candidates) > 0 || focalItem.UnitKind != "region" || focalItem.PagePath == "" {
		return shortlist
	}
	regs, err := tx.VersionRegionsAfter(focalItem.VersionID, focalItem.PagePath, "", "", maxShortlistCandidates+1)
	if err != nil || len(regs) == 0 {
		return shortlist
	}
	var cands []domain.CandidateTarget
	for _, r := range regs {
		if r.ID == "" || r.ID == focalItem.RegionID {
			continue
		}
		sig, sErr := extractScopeThemes(tx, focalCV, focalItem.PagePath, r.ID)
		title := focalDoc.Title
		if sErr == nil && sig.Title != "" {
			title = sig.Title
		}
		cands = append(cands, domain.CandidateTarget{
			ProjectID:   focalCV.ProjectID,
			DocumentID:  focalDoc.ID,
			VersionID:   focalCV.VersionID,
			PagePath:    focalItem.PagePath,
			RegionID:    r.ID,
			UnitKind:    "region",
			TargetSetID: focalCV.TargetSetID,
			Title:       title,
			Score:       1.0,
			Signals: []domain.CandidateSignal{
				{
					Kind:   "same_page_sibling",
					Weight: 1.0,
					Detail: r.ID,
				},
			},
		})
		if len(cands) >= maxShortlistCandidates {
			break
		}
	}
	if len(cands) == 0 {
		return shortlist
	}
	out := shortlist
	out.Candidates = cands
	fpCandidates := make([]domain.CandidateTarget, len(cands))
	copy(fpCandidates, cands)
	for i := range fpCandidates {
		fpCandidates[i].TargetSetID = ""
	}
	fpBytes, _ := json.Marshal(struct {
		VersionID  string                   `json:"version_id"`
		PagePath   string                   `json:"page_path"`
		RegionID   string                   `json:"region_id"`
		Themes     []string                 `json:"themes"`
		Candidates []domain.CandidateTarget `json:"candidates"`
	}{
		VersionID:  out.VersionID,
		PagePath:   out.PagePath,
		RegionID:   out.RegionID,
		Themes:     out.Themes,
		Candidates: fpCandidates,
	})
	sum := sha256.Sum256(fpBytes)
	out.ShortlistFingerprint = "sha256:" + hex.EncodeToString(sum[:])
	return out
}

const unverifiedNominationRoutingHintPrefix = "unverified_card_routing_hint: "

func formatUnverifiedNominationHint(rationale string) string {
	trimmed := strings.TrimSpace(rationale)
	if strings.HasPrefix(trimmed, unverifiedNominationRoutingHintPrefix) {
		return trimmed
	}
	return unverifiedNominationRoutingHintPrefix + trimmed
}
