package storagetest

import (
	"encoding/json"
	"maps"
	"sort"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// SourceMemory holds in-memory source-target captures, captured reads,
// citation verifications, check intents, observation runs, and source captures.
type SourceMemory struct {
	TargetSets           map[string]domain.TargetSet
	CapturedReads        map[string]domain.CapturedRead
	Verifications        map[string]domain.CitationVerification
	CheckIntents         map[string]domain.CheckIntent
	ObservationRuns      map[string]domain.ObservationRun
	SourceObservations   map[string][]domain.SourceObservation // runID -> observations
	ReassessmentTriggers []domain.ReassessmentTrigger
	TriggerResolutions   map[string]string // triggerID -> assessmentID
	SourceCaptures       map[string]domain.SourceCapture
	SourceCaptureReads   map[string]domain.SourceCaptureRead
	JobInputs            map[string]map[string]bool // jobID -> readID -> present
	LatestStatuses       []domain.SourceStatus
}

func newSourceMemory() SourceMemory {
	return SourceMemory{
		TargetSets:         map[string]domain.TargetSet{},
		CapturedReads:      map[string]domain.CapturedRead{},
		Verifications:      map[string]domain.CitationVerification{},
		CheckIntents:       map[string]domain.CheckIntent{},
		ObservationRuns:    map[string]domain.ObservationRun{},
		SourceObservations: map[string][]domain.SourceObservation{},
		TriggerResolutions: map[string]string{},
		SourceCaptures:     map[string]domain.SourceCapture{},
		SourceCaptureReads: map[string]domain.SourceCaptureRead{},
		JobInputs:          map[string]map[string]bool{},
	}
}

func (m *SourceMemory) clone() SourceMemory {
	out := SourceMemory{
		TargetSets:           maps.Clone(m.TargetSets),
		CapturedReads:        maps.Clone(m.CapturedReads),
		Verifications:        maps.Clone(m.Verifications),
		CheckIntents:         maps.Clone(m.CheckIntents),
		ObservationRuns:      maps.Clone(m.ObservationRuns),
		SourceObservations:   make(map[string][]domain.SourceObservation, len(m.SourceObservations)),
		ReassessmentTriggers: append([]domain.ReassessmentTrigger(nil), m.ReassessmentTriggers...),
		TriggerResolutions:   maps.Clone(m.TriggerResolutions),
		SourceCaptures:       maps.Clone(m.SourceCaptures),
		SourceCaptureReads:   maps.Clone(m.SourceCaptureReads),
		JobInputs:            make(map[string]map[string]bool, len(m.JobInputs)),
		LatestStatuses:       append([]domain.SourceStatus(nil), m.LatestStatuses...),
	}
	for k, v := range m.SourceObservations {
		out.SourceObservations[k] = append([]domain.SourceObservation(nil), v...)
	}
	for k, v := range m.JobInputs {
		out.JobInputs[k] = maps.Clone(v)
	}
	return out
}

func (s *MemoryStore) computeObservationSummaries(projectFilter string) []domain.SourceStatus {
	if len(s.Source.LatestStatuses) > 0 && projectFilter == "" {
		return append([]domain.SourceStatus(nil), s.Source.LatestStatuses...)
	}
	type obsRow struct {
		project string
		obs     domain.SourceObservation
	}
	var all []obsRow
	for runID, list := range s.Source.SourceObservations {
		run, ok := s.Source.ObservationRuns[runID]
		if !ok {
			continue
		}
		v, ok := s.Query.Versions[run.VersionID]
		if !ok {
			continue
		}
		d, ok := s.Query.Documents[v.DocumentID]
		if !ok {
			continue
		}
		if projectFilter != "" && d.ProjectID != projectFilter {
			continue
		}
		for _, o := range list {
			all = append(all, obsRow{project: d.ProjectID, obs: o})
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].obs.SourceID != all[j].obs.SourceID {
			return all[i].obs.SourceID < all[j].obs.SourceID
		}
		if all[i].obs.ObservedAt != all[j].obs.ObservedAt {
			return all[i].obs.ObservedAt < all[j].obs.ObservedAt
		}
		return all[i].obs.ID < all[j].obs.ID
	})
	type fold struct{ at, availability, reason string }
	latest := map[[2]string]fold{}
	revisions := map[[2]string]string{}
	for _, r := range all {
		k := [2]string{r.project, r.obs.SourceID}
		latest[k] = fold{at: r.obs.ObservedAt, availability: r.obs.Availability, reason: r.obs.Reason}
		if r.obs.ObservedRevision != "" {
			revisions[k] = r.obs.ObservedRevision
		}
	}
	out := make([]domain.SourceStatus, 0, len(latest))
	for k, v := range latest {
		out = append(out, domain.SourceStatus{
			ProjectID:        k[0],
			SourceID:         k[1],
			LastObservedAt:   v.at,
			LastAvailability: v.availability,
			LastReason:       v.reason,
			LastRevision:     revisions[k],
			Observed:         true,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ProjectID != out[j].ProjectID {
			return out[i].ProjectID < out[j].ProjectID
		}
		return out[i].SourceID < out[j].SourceID
	})
	return out
}

func (m *SourceMemory) observationSummaries() []domain.SourceStatus {
	if len(m.LatestStatuses) > 0 {
		return append([]domain.SourceStatus(nil), m.LatestStatuses...)
	}
	return []domain.SourceStatus{}
}

func (t *memoryTx) PutTargetSet(ts domain.TargetSet) error {
	t.s.Source.TargetSets[ts.ID] = ts
	return nil
}

func (t *memoryTx) PutCapturedRead(r domain.CapturedRead) error {
	t.s.Source.CapturedReads[r.ID] = r
	return nil
}

func (t *memoryTx) CapturedRead(id string) (domain.CapturedRead, error) {
	r, ok := t.s.Source.CapturedReads[id]
	if !ok {
		return domain.CapturedRead{}, domain.ErrNotFound
	}
	return r, nil
}

func (t *memoryTx) PutVerification(v domain.CitationVerification) error {
	t.s.Source.Verifications[v.ID] = v
	return nil
}

func (t *memoryTx) Verification(id string) (domain.CitationVerification, error) {
	v, ok := t.s.Source.Verifications[id]
	if !ok {
		return domain.CitationVerification{}, domain.ErrNotFound
	}
	return v, nil
}

func (t *memoryTx) PutCheckIntent(i domain.CheckIntent) error {
	t.s.Source.CheckIntents[i.ID] = i
	return nil
}

func (t *memoryTx) CheckIntent(id string) (domain.CheckIntent, error) {
	i, ok := t.s.Source.CheckIntents[id]
	if !ok {
		return domain.CheckIntent{}, domain.ErrNotFound
	}
	return i, nil
}

func (t *memoryTx) CheckIntentByOperation(principalID, operationID string) (domain.CheckIntent, error) {
	var best domain.CheckIntent
	found := false
	for _, i := range t.s.Source.CheckIntents {
		if i.PrincipalID != principalID || i.OperationID != operationID {
			continue
		}
		if !found || i.CreatedAt > best.CreatedAt || (i.CreatedAt == best.CreatedAt && i.ID > best.ID) {
			best = i
			found = true
		}
	}
	if !found {
		return domain.CheckIntent{}, domain.ErrNotFound
	}
	return best, nil
}

func (t *memoryTx) OpenCheckIntents() ([]domain.CheckIntent, error) {
	out := []domain.CheckIntent{}
	for _, i := range t.s.Source.CheckIntents {
		if i.State == "open" {
			out = append(out, i)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt < out[j].CreatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (t *memoryTx) ResolveCheckIntent(id, state, reason, resolvedAt string) error {
	if state != "completed" && state != "failed" {
		return domain.ErrTransition
	}
	i, ok := t.s.Source.CheckIntents[id]
	if !ok || i.State != "open" {
		return domain.ErrTransition
	}
	i.State = state
	i.FailureReason = reason
	i.ResolvedAt = resolvedAt
	t.s.Source.CheckIntents[id] = i
	return nil
}

func (t *memoryTx) ReleaseCheckIntentPins(intentID string) error {
	return t.ReleaseOwnerPins(domain.CheckIntentPinOwner, intentID)
}

func (t *memoryTx) CleanupCheckIntentPins() error {
	for id, p := range t.s.Ops.Pins {
		if p.Kind != domain.CheckIntentPinOwner {
			continue
		}
		if intent, ok := t.s.Source.CheckIntents[p.OwnerID]; !ok || intent.State != "open" {
			delete(t.s.Ops.Pins, id)
		}
	}
	return nil
}

func (t *memoryTx) TestReplaceEvidence(version, evidence string, metadata []byte) error {
	if evs, ok := t.s.Query.Evidence[version]; ok {
		if ev, ok := evs[evidence]; ok {
			ev.Metadata = append([]byte(nil), metadata...)
			evs[evidence] = ev
		}
	}
	return nil
}

func (t *memoryTx) TestReopenIntent(operationID, principalID string) error {
	changed := 0
	for id, i := range t.s.Source.CheckIntents {
		if i.OperationID == operationID && i.PrincipalID == principalID {
			i.State = "open"
			i.ResolvedAt = ""
			i.FailureReason = ""
			t.s.Source.CheckIntents[id] = i
			changed++
		}
	}
	if changed != 1 {
		return domain.ErrNotFound
	}
	return nil
}

func (t *memoryTx) TestReopenResolveFail(operationID string) error {
	changed := 0
	for id, i := range t.s.Source.CheckIntents {
		if i.OperationID == operationID && i.State == "open" {
			i.State = "failed"
			i.ResolvedAt = "2026-01-01T00:00:00.000Z"
			t.s.Source.CheckIntents[id] = i
			changed++
		}
	}
	if changed != 1 {
		return domain.ErrNotFound
	}
	return nil
}

func (t *memoryTx) VerificationByOperation(principalID, operationID string) (domain.CitationVerification, bool, error) {
	for _, v := range t.s.Source.Verifications {
		if v.PrincipalID == principalID && v.OperationID == operationID {
			return v, true, nil
		}
	}
	return domain.CitationVerification{}, false, nil
}

func (t *memoryTx) Verifications(versionID, evidenceID, afterCheckedAt, afterID string, limit int) ([]domain.CitationVerification, error) {
	out := []domain.CitationVerification{}
	for _, v := range t.s.Source.Verifications {
		if v.VersionID != versionID || v.EvidenceID != evidenceID {
			continue
		}
		if v.CheckedAt < afterCheckedAt || (v.CheckedAt == afterCheckedAt && v.ID <= afterID) {
			continue
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CheckedAt != out[j].CheckedAt {
			return out[i].CheckedAt < out[j].CheckedAt
		}
		return out[i].ID < out[j].ID
	})
	max := clampBatch(limit)
	if len(out) > max {
		out = out[:max]
	}
	return out, nil
}

func (t *memoryTx) LatestVerification(versionID, evidenceID string) (domain.CitationVerification, error) {
	var best domain.CitationVerification
	found := false
	for _, v := range t.s.Source.Verifications {
		if v.VersionID != versionID || v.EvidenceID != evidenceID {
			continue
		}
		if !found || v.CheckedAt > best.CheckedAt || (v.CheckedAt == best.CheckedAt && v.ID > best.ID) {
			best = v
			found = true
		}
	}
	if !found {
		return domain.CitationVerification{}, domain.ErrNotFound
	}
	return best, nil
}

func (t *memoryTx) LatestEvidenceObservation(versionID, sourceID string) (domain.SourceObservation, error) {
	var best domain.SourceObservation
	found := false
	for _, list := range t.s.Source.SourceObservations {
		for _, o := range list {
			if o.VersionID != versionID || o.SourceID != sourceID {
				continue
			}
			if !found || o.ObservedAt > best.ObservedAt || (o.ObservedAt == best.ObservedAt && o.ID > best.ID) {
				best = o
				found = true
			}
		}
	}
	if !found {
		return domain.SourceObservation{}, domain.ErrNotFound
	}
	return best, nil
}

func (t *memoryTx) SourceCaptures(projectID string) ([]domain.TargetSet, error) {
	out := []domain.TargetSet{}
	for _, ts := range t.s.Source.TargetSets {
		if ts.ProjectID == projectID {
			out = append(out, ts)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CapturedAt != out[j].CapturedAt {
			return out[i].CapturedAt < out[j].CapturedAt
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (t *memoryTx) PutObservationRun(r domain.ObservationRun) error {
	t.s.Source.ObservationRuns[r.ID] = r
	return nil
}

func (t *memoryTx) PutSourceObservation(o domain.SourceObservation) error {
	t.s.Source.SourceObservations[o.RunID] = append(t.s.Source.SourceObservations[o.RunID], o)
	return nil
}

func (t *memoryTx) PutReassessmentTrigger(g domain.ReassessmentTrigger) error {
	t.s.Source.ReassessmentTriggers = append(t.s.Source.ReassessmentTriggers, g)
	return nil
}

func (t *memoryTx) PutCoverageSet(c domain.CoverageSet) error {
	t.s.Query.CoverageSets[c.ID] = c
	if _, exists := t.s.Query.CoverageSetOrder[c.ID]; !exists {
		t.s.Query.NextCoverageRowID++
		t.s.Query.CoverageSetOrder[c.ID] = t.s.Query.NextCoverageRowID
	}
	return nil
}

func (t *memoryTx) PutRequiredUnit(u domain.RequiredUnit) error {
	t.s.Query.RequiredUnits[u.CoverageSetID] = append(t.s.Query.RequiredUnits[u.CoverageSetID], u)
	return nil
}

func (t *memoryTx) enrichRun(r domain.ObservationRun) domain.ObservationRun {
	r.Committed = len(t.s.Source.SourceObservations[r.ID]) > 0
	return r
}

func (t *memoryTx) ObservationRunsByVersion(versionID string) ([]domain.ObservationRun, error) {
	out := []domain.ObservationRun{}
	for _, r := range t.s.Source.ObservationRuns {
		if r.VersionID == versionID {
			out = append(out, t.enrichRun(r))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt < out[j].CreatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (t *memoryTx) ObservationRunByID(runID string) (domain.ObservationRun, error) {
	r, ok := t.s.Source.ObservationRuns[runID]
	if !ok {
		return domain.ObservationRun{}, domain.ErrNotFound
	}
	return t.enrichRun(r), nil
}

func (t *memoryTx) ObservationRunByTargetSet(targetSetID string) (domain.ObservationRun, bool, error) {
	var best domain.ObservationRun
	found := false
	for _, r := range t.s.Source.ObservationRuns {
		if r.TargetSetID != targetSetID {
			continue
		}
		if !found || r.CreatedAt < best.CreatedAt || (r.CreatedAt == best.CreatedAt && r.ID < best.ID) {
			best = r
			found = true
		}
	}
	if !found {
		return domain.ObservationRun{}, false, nil
	}
	return t.enrichRun(best), true, nil
}

func (t *memoryTx) ObservationRunForOperation(principalID, operationID string) (domain.ObservationRun, bool, error) {
	for _, r := range t.s.Source.ObservationRuns {
		if r.PrincipalID == principalID && r.OperationID == operationID {
			return t.enrichRun(r), true, nil
		}
	}
	return domain.ObservationRun{}, false, nil
}

func sortObservations(out []domain.SourceObservation) {
	sort.Slice(out, func(i, j int) bool {
		if out[i].SourceID != out[j].SourceID {
			return out[i].SourceID < out[j].SourceID
		}
		if out[i].ObservedAt != out[j].ObservedAt {
			return out[i].ObservedAt < out[j].ObservedAt
		}
		return out[i].ID < out[j].ID
	})
}

func (t *memoryTx) ObservationsByRun(runID string) ([]domain.SourceObservation, error) {
	out := append([]domain.SourceObservation(nil), t.s.Source.SourceObservations[runID]...)
	sortObservations(out)
	return out, nil
}

func (t *memoryTx) ObservationsByOperation(principalID, operationID string) ([]domain.SourceObservation, error) {
	out := []domain.SourceObservation{}
	for runID, list := range t.s.Source.SourceObservations {
		run, ok := t.s.Source.ObservationRuns[runID]
		if !ok || run.PrincipalID != principalID {
			continue
		}
		for _, o := range list {
			if o.OperationID == operationID {
				out = append(out, o)
			}
		}
	}
	sortObservations(out)
	return out, nil
}

func (t *memoryTx) TriggersByTargetSet(versionID, targetSetID string) ([]domain.ReassessmentTrigger, error) {
	out := []domain.ReassessmentTrigger{}
	for _, g := range t.s.Source.ReassessmentTriggers {
		if g.VersionID == versionID && g.TargetSetID == targetSetID && t.s.Source.TriggerResolutions[g.ID] == "" {
			out = append(out, g)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].AnchorKind != out[j].AnchorKind {
			return out[i].AnchorKind < out[j].AnchorKind
		}
		if out[i].PagePath != out[j].PagePath {
			return out[i].PagePath < out[j].PagePath
		}
		if out[i].RegionID != out[j].RegionID {
			return out[i].RegionID < out[j].RegionID
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (t *memoryTx) CoverageSetByRun(runID string) (domain.CoverageSet, error) {
	var best domain.CoverageSet
	found := false
	for _, c := range t.s.Query.CoverageSets {
		if c.RunID != runID {
			continue
		}
		if !found || c.CapturedAt < best.CapturedAt || (c.CapturedAt == best.CapturedAt && c.ID < best.ID) {
			best = c
			found = true
		}
	}
	if !found {
		return domain.CoverageSet{}, domain.ErrNotFound
	}
	return best, nil
}

func (t *memoryTx) CoverageSetByID(id string) (domain.CoverageSet, error) {
	c, ok := t.s.Query.CoverageSets[id]
	if !ok {
		return domain.CoverageSet{}, domain.ErrNotFound
	}
	return c, nil
}

func (t *memoryTx) RequiredUnits(coverageSetID, afterKind, afterPage, afterRegion string, limit int) ([]domain.RequiredUnit, error) {
	out := []domain.RequiredUnit{}
	for _, u := range t.s.Query.RequiredUnits[coverageSetID] {
		if u.Kind < afterKind ||
			(u.Kind == afterKind && u.PagePath < afterPage) ||
			(u.Kind == afterKind && u.PagePath == afterPage && u.RegionID <= afterRegion) {
			continue
		}
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		if out[i].PagePath != out[j].PagePath {
			return out[i].PagePath < out[j].PagePath
		}
		return out[i].RegionID < out[j].RegionID
	})
	max := clampBatch(limit)
	if len(out) > max {
		out = out[:max]
	}
	return out, nil
}

func (t *memoryTx) TargetSetByID(id string) (domain.TargetSet, error) {
	ts, ok := t.s.Source.TargetSets[id]
	if !ok {
		return domain.TargetSet{}, domain.ErrNotFound
	}
	return ts, nil
}

func (t *memoryTx) VersionCapture(versionID, targetSetID string) (domain.TargetSet, error) {
	ts, ok := t.s.Source.TargetSets[targetSetID]
	if !ok {
		return domain.TargetSet{}, domain.ErrNotFound
	}
	for _, v := range t.s.Source.Verifications {
		if v.TargetSetID == targetSetID && v.VersionID == versionID {
			return ts, nil
		}
	}
	for _, r := range t.s.Source.ObservationRuns {
		if r.TargetSetID == targetSetID && r.VersionID == versionID && len(t.s.Source.SourceObservations[r.ID]) > 0 {
			return ts, nil
		}
	}
	for _, c := range t.s.Query.CoverageSets {
		if c.VersionID == versionID && c.TargetSetID == targetSetID && len(c.Origin) >= len("freshness:") && c.Origin[:len("freshness:")] == "freshness:" {
			if sc, found, _ := t.SourceCaptureByTargetSet(targetSetID); found && sc.State == "completed" {
				return ts, nil
			}
		}
	}
	return domain.TargetSet{}, domain.ErrNotFound
}

func (t *memoryTx) VerificationCaptures(versionID, projectID string) ([]domain.TargetSet, error) {
	out := []domain.TargetSet{}
	for _, ts := range t.s.Source.TargetSets {
		if ts.ProjectID != projectID {
			continue
		}
		var sel struct {
			Mode string `json:"mode"`
		}
		if json.Unmarshal(ts.RequestedSelection, &sel) != nil || sel.Mode != "pinned" {
			continue
		}
		hasVer := false
		for _, v := range t.s.Source.Verifications {
			if v.TargetSetID == ts.ID && v.VersionID == versionID {
				hasVer = true
				break
			}
		}
		if !hasVer {
			continue
		}
		hasRun := false
		for _, r := range t.s.Source.ObservationRuns {
			if r.TargetSetID == ts.ID {
				hasRun = true
				break
			}
		}
		if hasRun {
			continue
		}
		out = append(out, ts)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CapturedAt != out[j].CapturedAt {
			return out[i].CapturedAt < out[j].CapturedAt
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (t *memoryTx) VersionSources(versionID string) ([]domain.Source, error) {
	out := []domain.Source{}
	for _, s := range t.s.Query.Sources[versionID] {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (t *memoryTx) VersionEvidence(versionID string) ([]domain.Evidence, error) {
	out := []domain.Evidence{}
	for _, e := range t.s.Query.Evidence[versionID] {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (t *memoryTx) VersionPages(versionID string) ([]domain.Page, error) {
	out := []domain.Page{}
	for _, p := range t.s.Query.Pages[versionID] {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func (t *memoryTx) VersionRegionEvidence(versionID string) ([]domain.RegionEvidence, error) {
	out := append([]domain.RegionEvidence(nil), t.s.Query.RegionEvidence[versionID]...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].PagePath != out[j].PagePath {
			return out[i].PagePath < out[j].PagePath
		}
		if out[i].RegionID != out[j].RegionID {
			return out[i].RegionID < out[j].RegionID
		}
		return out[i].EvidenceID < out[j].EvidenceID
	})
	return out, nil
}

func (t *memoryTx) LatestObservationBySource(projectID string) ([]domain.SourceStatus, error) {
	return t.s.computeObservationSummaries(projectID), nil
}

func (t *memoryTx) CreateSourceCapture(c domain.SourceCapture) error {
	if c.ID == "" || c.State != "capturing" || c.TargetSetID == "" {
		return domain.ErrInvalidTarget
	}
	t.s.Source.SourceCaptures[c.ID] = c
	return nil
}

func (t *memoryTx) SourceCapture(id string) (domain.SourceCapture, error) {
	c, ok := t.s.Source.SourceCaptures[id]
	if !ok {
		return domain.SourceCapture{}, domain.ErrNotFound
	}
	return c, nil
}

func (t *memoryTx) SourceCaptureByTargetSet(targetSetID string) (domain.SourceCapture, bool, error) {
	var best domain.SourceCapture
	found := false
	for _, c := range t.s.Source.SourceCaptures {
		if c.TargetSetID != targetSetID {
			continue
		}
		if !found || c.CapturedAt > best.CapturedAt || (c.CapturedAt == best.CapturedAt && c.ID > best.ID) {
			best = c
			found = true
		}
	}
	return best, found, nil
}

func (t *memoryTx) PutSourceCaptureRead(r domain.SourceCaptureRead) error {
	c, err := t.SourceCapture(r.CaptureID)
	if err != nil {
		return err
	}
	if c.State != "capturing" {
		return domain.ErrTransition
	}
	if r.Availability == "available" {
		obj, err := t.Object(r.Hash)
		if err != nil {
			return err
		}
		if obj.State != "ready" || obj.Size != r.Size {
			return domain.ErrInvalidTarget
		}
	} else if r.Hash != "" || r.Reason == "" || (r.Availability != "unavailable" && r.Availability != "denied") {
		return domain.ErrInvalidTarget
	}
	if existing, ok := t.s.Source.SourceCaptureReads[r.ID]; ok {
		if existing.CaptureID == r.CaptureID && existing.SourceID == r.SourceID && string(existing.LocationJSON) == string(r.LocationJSON) && existing.RetentionMode == r.RetentionMode {
			existing.SourceJSON = r.SourceJSON
			existing.Hash = r.Hash
			existing.Size = r.Size
			existing.Availability = r.Availability
			existing.Reason = r.Reason
			t.s.Source.SourceCaptureReads[r.ID] = existing
		}
	} else {
		t.s.Source.SourceCaptureReads[r.ID] = r
	}
	pinID := "source-capture:" + c.ID + ":" + r.ID
	if r.Availability != "available" {
		return t.ReleasePin(pinID)
	}
	return t.AcquirePin(domain.Pin{ID: pinID, Kind: "source_capture", OwnerID: c.ID, Hash: r.Hash})
}

func (t *memoryTx) SourceCaptureRead(id string) (domain.SourceCaptureRead, error) {
	r, ok := t.s.Source.SourceCaptureReads[id]
	if !ok {
		return domain.SourceCaptureRead{}, domain.ErrNotFound
	}
	return r, nil
}

func (t *memoryTx) SourceCaptureReads(id, after string, limit int) ([]domain.SourceCaptureRead, error) {
	out := []domain.SourceCaptureRead{}
	for _, r := range t.s.Source.SourceCaptureReads {
		if r.CaptureID == id && r.ID > after {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	max := clampBatch(limit)
	if len(out) > max {
		out = out[:max]
	}
	return out, nil
}

func (t *memoryTx) FinishSourceCapture(id, state, reason string) error {
	c, err := t.SourceCapture(id)
	if err != nil {
		return err
	}
	if c.State != "capturing" || (state != "completed" && state != "failed") {
		return domain.ErrTransition
	}
	if state == "completed" {
		if _, err := t.TargetSetByID(c.TargetSetID); err != nil {
			return err
		}
		after := ""
		for {
			rows, err := t.SourceCaptureReads(id, after, 64)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				break
			}
			for _, r := range rows {
				if err := t.PutCapturedRead(domain.CapturedRead{
					ID:                  r.ID,
					TargetSetID:         c.TargetSetID,
					Basis:               "project_source",
					SourceJSON:          r.SourceJSON,
					LocationJSON:        r.LocationJSON,
					BytesSHA:            r.Hash,
					ConfigRevision:      c.ConfigRevision,
					PermissionsRevision: c.PermissionsRevision,
					CreatedAt:           c.CapturedAt,
				}); err != nil {
					return err
				}
				if r.RetentionMode == "selected_snapshot" {
					if err := t.Adopt(domain.Reference{Kind: "selected_snapshot", ID: r.ID, Hash: r.Hash}, "source-capture:"+id+":"+r.ID); err != nil {
						return err
					}
				}
				after = r.ID
			}
		}
	}
	c.State = state
	c.Reason = reason
	t.s.Source.SourceCaptures[id] = c
	if state == "failed" {
		return t.ReleaseOwnerPins("source_capture", id)
	}
	return nil
}

func (t *memoryTx) AttachSourceInputs(jobID string, reads []string) error {
	j, err := t.Job(jobID)
	if err != nil {
		return err
	}
	if !domain.ProviderJob(j.Kind) || j.State != "queued" || j.CancelRequested {
		return domain.ErrTransition
	}
	var scope domain.ProviderScope
	if json.Unmarshal(j.Scope, &scope) != nil || len(reads) != len(scope.ReadIDs) {
		return domain.ErrInvalidTarget
	}
	expected := map[string]bool{}
	for _, id := range scope.ReadIDs {
		if expected[id] {
			return domain.ErrInvalidTarget
		}
		expected[id] = true
	}
	for _, id := range reads {
		if !expected[id] {
			return domain.ErrInvalidTarget
		}
		delete(expected, id)
		r, err := t.SourceCaptureRead(id)
		if err != nil {
			return err
		}
		c, err := t.SourceCapture(r.CaptureID)
		if err != nil {
			return err
		}
		if scope.ProviderID == "" {
			return domain.ErrDenied
		}
		if _, err := app.ManagedSourcePolicy(t, c.ProjectID, r.SourceID, scope.ProviderID); err != nil {
			return err
		}
		owner, err := t.AuthState()
		if err != nil {
			return err
		}
		project, err := app.TargetProject(t, scope.Target)
		if err != nil {
			return err
		}
		expectedTargetSet, expectedProject, _, ok := domain.MaintenanceReadTarget(scope, scope.TargetSetID, project, id)
		if !ok || c.State != "completed" || c.TargetSetID != expectedTargetSet || c.PrincipalID != scope.PrincipalID || r.Availability != "available" {
			return domain.ErrDenied
		}
		if scope.AuthEpoch != owner.AuthEpoch || expectedProject != c.ProjectID {
			return domain.ErrDenied
		}
		if j.Kind == "generation" && scope.Purpose == "body" {
			if err := app.AuthorizeGeneration(t, scope); err != nil {
				return err
			}
		} else if j.Kind == "maintenance" && scope.Purpose == "body" {
			if err := app.AuthorizeMaintenance(t, j, scope, "", ""); err != nil {
				return err
			}
		} else if scope.PrincipalID != owner.OwnerID {
			return domain.ErrDenied
		}
		current, err := t.Scope(expectedProject)
		if err != nil {
			return err
		}
		if j.Permissions[expectedProject] != current.Project.PermissionsRevision {
			return domain.ErrPrecondition
		}
		sharedFreshness := j.Kind == "maintenance" && scope.Invocation != nil && scope.Invocation.Maintenance != nil && scope.Invocation.Maintenance.Mode == domain.MaintenanceModeFreshness
		pinned := false
		if p, ok := t.s.Ops.Pins["source-capture:"+c.ID+":"+id]; ok && p.Kind == "source_capture" && p.OwnerID == c.ID && p.Hash == r.Hash {
			pinned = true
		}
		if p, ok := t.s.Ops.Pins["job-input:"+jobID+":"+id]; ok && p.Kind == "job_input" && p.OwnerID == jobID && p.Hash == r.Hash {
			pinned = true
		}
		if r.RetentionMode == "selected_snapshot" {
			if ref, ok := t.s.Ops.ObjectRefs[refKey(domain.Reference{Kind: "selected_snapshot", ID: id, Hash: r.Hash})]; ok && ref.Hash == r.Hash {
				pinned = true
			}
		}
		if sharedFreshness {
			if p, ok := t.s.Ops.Pins["job-source:"+j.ParentID+":"+id]; ok && p.Kind == "job" && p.OwnerID == j.ParentID && p.Hash == r.Hash {
				pinned = true
			}
		}
		if !pinned {
			return domain.ErrReconciliation
		}
		if err := app.GuardSourceInput(t, scope, id); err != nil {
			return err
		}
		if t.s.Source.JobInputs[jobID] == nil {
			t.s.Source.JobInputs[jobID] = map[string]bool{}
		}
		t.s.Source.JobInputs[jobID][id] = true
		if err := t.AcquirePin(domain.Pin{ID: "job-input:" + jobID + ":" + id, Kind: "job_input", OwnerID: jobID, Hash: r.Hash}); err != nil {
			return err
		}
	}
	return nil
}

func (t *memoryTx) SourceCaptureDiff(left, right, source, location string, limit int) ([]domain.SourceCaptureDelta, error) {
	type locKey struct{ source, location string }
	leftMap := map[locKey]domain.SourceCaptureRead{}
	rightMap := map[locKey]domain.SourceCaptureRead{}
	allKeys := map[locKey]bool{}
	for _, r := range t.s.Source.SourceCaptureReads {
		k := locKey{source: r.SourceID, location: string(r.LocationJSON)}
		if r.CaptureID == left {
			leftMap[k] = r
			allKeys[k] = true
		}
		if r.CaptureID == right {
			rightMap[k] = r
			allKeys[k] = true
		}
	}
	sorted := make([]locKey, 0, len(allKeys))
	for k := range allKeys {
		if k.source < source || (k.source == source && k.location <= location) {
			continue
		}
		sorted = append(sorted, k)
	}
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].source != sorted[j].source {
			return sorted[i].source < sorted[j].source
		}
		return sorted[i].location < sorted[j].location
	})
	out := []domain.SourceCaptureDelta{}
	max := clampBatch(limit)
	for _, k := range sorted {
		l, hasL := leftMap[k]
		r, hasR := rightMap[k]
		different := !hasL || !hasR
		if hasL && hasR {
			la, lr := l.CaptureFacts()
			ra, rr := r.CaptureFacts()
			different = l.Hash != r.Hash || la != ra || lr != rr
		}
		if !different {
			continue
		}
		d := domain.SourceCaptureDelta{SourceID: k.source, Location: json.RawMessage(k.location)}
		if hasL {
			lc := l
			d.Before = &lc
		}
		if hasR {
			rc := r
			d.After = &rc
		}
		out = append(out, d)
		if len(out) >= max {
			break
		}
	}
	return out, nil
}
