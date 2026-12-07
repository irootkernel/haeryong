package storagetest

import (
	"encoding/json"
	"maps"
	"sort"

	"haeryong.local/haeryong/internal/domain"
)

// LifecycleMemory holds document archive/trash/restore plans, items, and purge state.
type LifecycleMemory struct {
	Plans           map[string]domain.LifecyclePlan
	Items           map[string][]domain.LifecycleItem
	PurgeIntents    map[string]domain.PurgeIntent
	TombstonedVers  map[string]bool
	DocLifecycleExt map[string]docLifecycleExt
}

type docLifecycleExt struct {
	PreviousLifecycle *string
	TrashedAt         *string
	TrashGeneration   int64
}

func newLifecycleMemory() LifecycleMemory {
	return LifecycleMemory{
		Plans:           map[string]domain.LifecyclePlan{},
		Items:           map[string][]domain.LifecycleItem{},
		PurgeIntents:    map[string]domain.PurgeIntent{},
		TombstonedVers:  map[string]bool{},
		DocLifecycleExt: map[string]docLifecycleExt{},
	}
}

func (m *LifecycleMemory) clone() LifecycleMemory {
	out := LifecycleMemory{
		Plans:           maps.Clone(m.Plans),
		Items:           make(map[string][]domain.LifecycleItem, len(m.Items)),
		PurgeIntents:    maps.Clone(m.PurgeIntents),
		TombstonedVers:  maps.Clone(m.TombstonedVers),
		DocLifecycleExt: maps.Clone(m.DocLifecycleExt),
	}
	for k, v := range m.Items {
		out.Items[k] = append([]domain.LifecycleItem(nil), v...)
	}
	return out
}

func (t *memoryTx) TombstonedVersion(id string) (bool, error) {
	return t.s.Lifecycle.TombstonedVers[id], nil
}

func (t *memoryTx) LifecycleDocument(id string) (domain.LifecycleDocument, error) {
	d, err := t.Document(id)
	if err != nil {
		return domain.LifecycleDocument{}, err
	}
	ext := t.s.Lifecycle.DocLifecycleExt[id]
	return domain.LifecycleDocument{
		Document:          d,
		PreviousLifecycle: ext.PreviousLifecycle,
		TrashedAt:         ext.TrashedAt,
		TrashGeneration:   ext.TrashGeneration,
	}, nil
}

func (t *memoryTx) LifecycleImpact(document string) ([]domain.LifecycleItem, error) {
	out := []domain.LifecycleItem{}
	verSet := map[string]bool{}
	for id, v := range t.s.Query.Versions {
		if v.DocumentID == document && v.Sequence > 0 {
			verSet[id] = true
			vid := id
			out = append(out, domain.LifecycleItem{Kind: "version", ID: id, VersionID: &vid})
		}
	}
	for _, r := range t.s.Review.Reviews {
		if verSet[r.VersionID] {
			vid := r.VersionID
			out = append(out, domain.LifecycleItem{Kind: "review", ID: r.OwnerID + "/" + r.VersionID, VersionID: &vid, Revision: r.Revision})
		}
	}
	for _, list := range t.s.Review.History {
		for _, e := range list {
			if verSet[e.VersionID] {
				vid := e.VersionID
				out = append(out, domain.LifecycleItem{Kind: "review_event", ID: e.ID, VersionID: &vid, Revision: e.Sequence})
			}
		}
	}
	ctxSeen := map[string]bool{}
	for _, a := range t.s.Query.Annotations {
		if a.DocumentID != document {
			continue
		}
		vid := a.Anchor.VersionID
		out = append(out, domain.LifecycleItem{Kind: "annotation", ID: a.ID, VersionID: &vid, PagePath: a.Anchor.PagePath, RegionID: a.Anchor.RegionID, Revision: a.Revision})
		for _, h := range t.s.Query.AnnotationHistory[a.ID] {
			hvid := h.Anchor.VersionID
			out = append(out, domain.LifecycleItem{Kind: "annotation_history", ID: h.ID + "/" + intToStr(h.Revision), VersionID: &hvid, PagePath: h.Anchor.PagePath, RegionID: h.Anchor.RegionID, Revision: h.Revision})
			if h.ContextRef != nil && *h.ContextRef != "" && !ctxSeen[*h.ContextRef] {
				ctxSeen[*h.ContextRef] = true
				out = append(out, domain.LifecycleItem{Kind: "context", ID: *h.ContextRef, VersionID: &hvid, PagePath: h.Anchor.PagePath})
			}
		}
	}
	for _, rv := range t.s.Query.Revisits {
		if rv.DocumentID == document {
			out = append(out, domain.LifecycleItem{Kind: "revisit", ID: rv.OwnerID + "/" + rv.DocumentID, Revision: rv.Revision})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func intToStr(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (t *memoryTx) PutLifecyclePlan(p domain.LifecyclePlan, items []domain.LifecycleItem) error {
	t.s.Lifecycle.Plans[p.ID] = p
	t.s.Lifecycle.Items[p.ID] = append([]domain.LifecycleItem(nil), items...)
	return nil
}

func (t *memoryTx) LifecyclePlan(id string) (domain.LifecyclePlan, error) {
	p, ok := t.s.Lifecycle.Plans[id]
	if !ok {
		return domain.LifecyclePlan{}, domain.ErrNotFound
	}
	return p, nil
}

func (t *memoryTx) LifecycleItems(id string) ([]domain.LifecycleItem, error) {
	return append([]domain.LifecycleItem(nil), t.s.Lifecycle.Items[id]...), nil
}

func (t *memoryTx) CommitLifecycle(p domain.LifecyclePlan, r domain.LifecycleResult, actor string) error {
	if r.Changed {
		d, ok := t.s.Query.Documents[p.DocumentID]
		if !ok || d.Revision != p.ExpectedRevision {
			return domain.ErrConflict
		}
		ext := t.s.Lifecycle.DocLifecycleExt[p.DocumentID]
		d.Lifecycle = r.Lifecycle
		d.Revision++
		ext.PreviousLifecycle = r.PreviousLifecycle
		ext.TrashedAt = r.TrashedAt
		if r.Lifecycle == "trash" {
			ext.TrashGeneration++
		}
		if r.Lifecycle == "purged" {
			d.Title = ""
			d.LatestVersionID = ""
			ext.TrashGeneration++
		}
		t.s.Query.Documents[p.DocumentID] = d
		t.s.Query.DocumentUpdated[p.DocumentID] = nowStamp()
		t.s.Lifecycle.DocLifecycleExt[p.DocumentID] = ext
		body, _ := json.Marshal(map[string]any{
			"actor_session": actor,
			"operation_id":  r.OperationID,
			"plan_id":       p.ID,
			"action":        p.Operation,
			"from":          p.From,
			"to":            p.To,
		})
		if err := t.AppendEvent("document", p.DocumentID, "document.lifecycle_changed", r.Revision, body); err != nil {
			return err
		}
	}
	p.State = "committed"
	rc := r
	p.Result = &rc
	t.s.Lifecycle.Plans[p.ID] = p
	return nil
}

func (t *memoryTx) TrashDocuments(project, after string, limit int) ([]domain.TrashItem, error) {
	out := []domain.TrashItem{}
	for id, d := range t.s.Query.Documents {
		if d.Lifecycle != "trash" || id <= after {
			continue
		}
		if project != "" && d.ProjectID != project {
			continue
		}
		ext := t.s.Lifecycle.DocLifecycleExt[id]
		var latest *string
		if d.LatestVersionID != "" {
			v := d.LatestVersionID
			latest = &v
		}
		out = append(out, domain.TrashItem{
			DocumentID:        id,
			ProjectID:         d.ProjectID,
			Title:             d.Title,
			LatestVersionID:   latest,
			Revision:          d.Revision,
			Lifecycle:         d.Lifecycle,
			PreviousLifecycle: ext.PreviousLifecycle,
			TrashedAt:         ext.TrashedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DocumentID < out[j].DocumentID })
	max := clampBatch(limit)
	if len(out) > max {
		out = out[:max]
	}
	return out, nil
}

func (t *memoryTx) PurgeIntent(id string) (domain.PurgeIntent, error) {
	p, ok := t.s.Lifecycle.PurgeIntents[id]
	if !ok {
		return domain.PurgeIntent{}, domain.ErrNotFound
	}
	return p, nil
}

func (t *memoryTx) PurgeImpact(document string) ([]domain.LifecycleItem, error) {
	return t.LifecycleImpact(document)
}

func (t *memoryTx) StartPurge(p domain.LifecyclePlan, r domain.LifecycleResult) error {
	scope, _ := json.Marshal(map[string]any{"document_id": p.DocumentID, "plan_id": p.ID})
	if err := t.CreateJob(domain.Job{ID: r.JobID, Kind: "lifecycle", State: "queued", Scope: scope}); err != nil {
		return err
	}
	t.s.Lifecycle.PurgeIntents[r.JobID] = domain.PurgeIntent{
		DocumentID: p.DocumentID,
		PlanID:     p.ID,
		JobID:      r.JobID,
		OwnerID:    p.OwnerID,
		Revision:   r.Revision,
	}
	return nil
}

func (t *memoryTx) ContinuePurge(id string, revision, gen int64) (domain.Job, error) {
	j, ok := t.s.Ops.Jobs[id]
	if !ok {
		return domain.Job{}, domain.ErrNotFound
	}
	j.State = "running"
	j.Revision = revision + 1
	j.AttemptGeneration = gen + 1
	t.s.Ops.Jobs[id] = j
	return j, nil
}

func (t *memoryTx) PurgeStep(string, int64, int) (bool, error) { return true, nil }

func (t *memoryTx) PurgeCandidates(string, int) ([]domain.Object, error) { return nil, nil }

func (t *memoryTx) PurgeCandidateDone(string, string) error { return nil }

func (t *memoryTx) PausePurge(id string, _ int64, reason, nextRetry string) error {
	j, ok := t.s.Ops.Jobs[id]
	if !ok {
		return domain.ErrNotFound
	}
	j.State = "paused"
	j.Error = reason
	t.s.Ops.Jobs[id] = j
	if intent, ok := t.s.Lifecycle.PurgeIntents[id]; ok {
		intent.NextRetry = nextRetry
		t.s.Lifecycle.PurgeIntents[id] = intent
	}
	return nil
}

func (t *memoryTx) FinishPurge(id string, _ int64) error {
	j, ok := t.s.Ops.Jobs[id]
	if !ok {
		return domain.ErrNotFound
	}
	j.State = "completed"
	j.Revision++
	t.s.Ops.Jobs[id] = j
	return nil
}
