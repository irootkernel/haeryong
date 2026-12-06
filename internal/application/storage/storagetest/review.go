package storagetest

import (
	"encoding/json"
	"errors"
	"maps"
	"sort"

	"haeryong.local/haeryong/internal/domain"
)

// ReviewMemory holds owner-specific version reviews and their append-only history.
type ReviewMemory struct {
	Reviews  map[string]domain.Review        // owner\x00versionID -> review
	History  map[string][]domain.ReviewEvent // owner\x00versionID -> events
	EventSeq int64
}

func newReviewMemory() ReviewMemory {
	return ReviewMemory{
		Reviews: map[string]domain.Review{},
		History: map[string][]domain.ReviewEvent{},
	}
}

func (m *ReviewMemory) clone() ReviewMemory {
	out := ReviewMemory{
		Reviews:  maps.Clone(m.Reviews),
		History:  make(map[string][]domain.ReviewEvent, len(m.History)),
		EventSeq: m.EventSeq,
	}
	for k, v := range m.History {
		out.History[k] = append([]domain.ReviewEvent(nil), v...)
	}
	return out
}

func reviewKey(owner, version string) string { return owner + "\x00" + version }

func (t *memoryTx) Review(owner, version string) (domain.Review, error) {
	r, ok := t.s.Review.Reviews[reviewKey(owner, version)]
	if !ok {
		return domain.Review{OwnerID: owner, VersionID: version}, domain.ErrNotFound
	}
	return r, nil
}

func (t *memoryTx) SaveReview(r domain.Review, e domain.ReviewEvent) error {
	t.s.Review.EventSeq++
	seq := t.s.Review.EventSeq
	e.Sequence = seq
	k := reviewKey(r.OwnerID, r.VersionID)
	t.s.Review.History[k] = append(t.s.Review.History[k], e)
	r.EventSequence = seq
	t.s.Review.Reviews[k] = r
	body, _ := json.Marshal(map[string]any{
		"owner_id":      r.OwnerID,
		"version_id":    r.VersionID,
		"actor_session": e.ActorSession,
		"operation_id":  e.OperationID,
		"action":        e.Action,
		"old_state":     e.OldState,
		"new_state":     e.NewState,
	})
	return t.AppendEvent("review", r.VersionID, "resource.invalidated", r.Revision, body)
}

func (t *memoryTx) ReviewHistory(owner, version string, after int64, limit int) ([]domain.ReviewEvent, error) {
	out := []domain.ReviewEvent{}
	for _, e := range t.s.Review.History[reviewKey(owner, version)] {
		if e.Sequence > after {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sequence < out[j].Sequence })
	max := clampBatch(limit)
	if len(out) > max {
		out = out[:max]
	}
	return out, nil
}

func (t *memoryTx) ReviewSummary(owner, document string) (domain.ReviewSummary, error) {
	out := domain.ReviewSummary{}
	d, err := t.QueryDocument(document)
	if err != nil {
		return out, err
	}
	updated := false
	out.UpdatedSinceReview = &updated
	if d.LatestVersionID != "" {
		state := "unreviewed"
		out.State = &state
		r, err := t.Review(owner, d.LatestVersionID)
		if err == nil {
			s := r.State
			out.State = &s
			out.ReviewedAt = r.ReviewedAt
		} else if !errors.Is(err, domain.ErrNotFound) {
			return out, err
		}
	}
	var lastRevID string
	var lastRevVerSeq int64
	var lastRevEventSeq int64
	var contID string
	var contEventSeq int64
	for _, r := range t.s.Review.Reviews {
		if r.OwnerID != owner {
			continue
		}
		v, ok := t.s.Query.Versions[r.VersionID]
		if !ok || v.DocumentID != document {
			continue
		}
		if r.State == "reviewed" && r.EventSequence > lastRevEventSeq {
			lastRevEventSeq = r.EventSequence
			lastRevID = r.VersionID
			lastRevVerSeq = v.Sequence
		}
		if r.State == "reviewing" && r.EventSequence > contEventSeq {
			contEventSeq = r.EventSequence
			contID = r.VersionID
		}
	}
	if lastRevID != "" {
		id := lastRevID
		out.LastReviewedVersionID = &id
		if d.LatestVersionID != "" {
			if latestV, ok := t.s.Query.Versions[d.LatestVersionID]; ok {
				updated = lastRevVerSeq < latestV.Sequence
			}
		}
	}
	if contID != "" {
		id := contID
		out.ContinueVersionID = &id
	}
	return out, nil
}

func (t *memoryTx) matchesReviewFilter(owner, docID, latestVersionID, review string) bool {
	switch review {
	case "":
		return true
	case "reviewing":
		for _, r := range t.s.Review.Reviews {
			if r.OwnerID != owner || r.State != "reviewing" {
				continue
			}
			if v, ok := t.s.Query.Versions[r.VersionID]; ok && v.DocumentID == docID {
				return true
			}
		}
		return false
	case "updated_since_review":
		var bestEvent int64
		var bestVerSeq int64
		found := false
		for _, r := range t.s.Review.Reviews {
			if r.OwnerID != owner || r.State != "reviewed" {
				continue
			}
			v, ok := t.s.Query.Versions[r.VersionID]
			if !ok || v.DocumentID != docID {
				continue
			}
			if !found || r.EventSequence > bestEvent {
				bestEvent = r.EventSequence
				bestVerSeq = v.Sequence
				found = true
			}
		}
		if !found || latestVersionID == "" {
			return false
		}
		latestV, ok := t.s.Query.Versions[latestVersionID]
		return ok && bestVerSeq < latestV.Sequence
	default:
		return false
	}
}

func (t *memoryTx) QueryReviewDocuments(owner, project, lifecycle, review, purpose, afterUpdated, afterID string, limit int, refFilter ...string) ([]domain.QueryDocument, error) {
	ref := ""
	if len(refFilter) > 0 {
		ref = refFilter[0]
	}
	out := []domain.QueryDocument{}
	for id, d := range t.s.Query.Documents {
		if d.Lifecycle == "trash" || d.Lifecycle == "purged" {
			continue
		}
		if project != "" && d.ProjectID != project {
			continue
		}
		if lifecycle != "" && d.Lifecycle != lifecycle {
			continue
		}
		var pv *domain.Version
		if d.LatestVersionID != "" {
			if v, ok := t.s.Query.Versions[d.LatestVersionID]; ok {
				vc := v
				pv = &vc
			}
		}
		if !matchesPurposeAndRef(pv, purpose, ref) {
			continue
		}
		if !t.matchesReviewFilter(owner, id, d.LatestVersionID, review) {
			continue
		}
		upd := t.s.Query.DocumentUpdated[id]
		if upd < afterUpdated || (upd == afterUpdated && id <= afterID) {
			continue
		}
		out = append(out, domain.QueryDocument{Document: d, UpdatedAt: upd})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt < out[j].UpdatedAt
		}
		return out[i].ID < out[j].ID
	})
	max := clampBatch(limit)
	if len(out) > max {
		out = out[:max]
	}
	return out, nil
}
