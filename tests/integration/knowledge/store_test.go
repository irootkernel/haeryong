package knowledge_test

import (
	"bytes"
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"sync"

	"haeryong.local/haeryong/internal/application/search"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

type memSpool struct {
	buf bytes.Buffer
}

func newMemSpool() (search.Spool, error) { return &memSpool{}, nil }

func (s *memSpool) Write(p []byte) (int, error) { return s.buf.Write(p) }
func (s *memSpool) ReadAt(p []byte, off int64) (int, error) {
	return bytes.NewReader(s.buf.Bytes()).ReadAt(p, off)
}
func (s *memSpool) Close() error { return nil }

type knowledgeStore struct {
	*storagetest.MemoryStore

	kmu          sync.Mutex
	anchors      map[string]domain.PageAnchor               // version\x00page\x00id
	mats         map[string]domain.ReferenceMaterialization // versionID
	refs         map[string]domain.AuthoredReference        // version\x00refID
	edges        map[string]domain.AuthoredEdge             // version\x00refID
	indexedEdges map[string]bool                            // derived reverse index projection
	edgeRow      map[string]int64                           // version\x00refID -> rowid
	nextRow      int64
}

func newKnowledgeStore() *knowledgeStore {
	s := &knowledgeStore{
		MemoryStore:  storagetest.New(),
		anchors:      map[string]domain.PageAnchor{},
		mats:         map[string]domain.ReferenceMaterialization{},
		refs:         map[string]domain.AuthoredReference{},
		edges:        map[string]domain.AuthoredEdge{},
		indexedEdges: map[string]bool{},
		edgeRow:      map[string]int64{},
	}
	s.MemoryStore.MemoryBytes.SetStore(s)
	return s
}

func (s *knowledgeStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.MemoryStore.Write(ctx, func(tx app.WriteTx) error {
		return fn(&knowledgeTx{WriteTx: tx, s: s})
	})
}

type knowledgeTx struct {
	app.WriteTx
	s *knowledgeStore
}

func (t *knowledgeTx) WorkJobs(limit int) ([]domain.Job, error) {
	var out []domain.Job
	for _, id := range t.s.Ops.JobOrder {
		j, ok := t.s.Ops.Jobs[id]
		if !ok {
			continue
		}
		if j.Kind == "derived_index" {
			if j.State != "queued" && j.State != "interrupted" && j.State != "cancelling" && j.State != "running" && j.State != "paused" {
				continue
			}
			if w, err := t.DerivedWork(id); err == nil && w.WorkKind == "references" && !j.CancelRequested {
				ready, _ := t.ReferenceSearchTerminal(w.VersionID)
				if !ready {
					continue
				}
			}
			out = append(out, j)
		} else if j.State == "queued" || j.State == "interrupted" || (j.State == "cancelling" && j.CancelRequested) {
			out = append(out, j)
		}
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (t *knowledgeTx) FinalizeImport(i domain.ImportIntent, v domain.Version) error {
	if err := t.WriteTx.FinalizeImport(i, v); err != nil {
		return err
	}
	if idx, err := t.SearchIndex(v.ID); err == nil && idx.JobID != "" {
		if _, err := t.DerivedWork(idx.JobID); err != nil {
			_ = t.PutDerivedWork(domain.DerivedWork{JobID: idx.JobID, VersionID: v.ID, WorkKind: "search", ExtractorRevision: idx.ExtractorRevision})
		}
	}
	_, err := t.EnqueueReferences(v.ID, domain.ReferenceRevision)
	return err
}

func (t *knowledgeTx) FinishJob(id string, generation int64, failure string, apply func(app.WriteTx) error) error {
	if apply != nil {
		orig := apply
		apply = func(inner app.WriteTx) error {
			return orig(&knowledgeTx{WriteTx: inner, s: t.s})
		}
	}
	return t.WriteTx.FinishJob(id, generation, failure, apply)
}

func (t *knowledgeTx) PublishVersion(id string, expected int64) error {
	if err := t.WriteTx.PublishVersion(id, expected); err != nil {
		return err
	}
	if idx, err := t.SearchIndex(id); err == nil && idx.JobID != "" {
		if _, err := t.DerivedWork(idx.JobID); err != nil {
			_ = t.PutDerivedWork(domain.DerivedWork{JobID: idx.JobID, VersionID: id, WorkKind: "search", ExtractorRevision: idx.ExtractorRevision})
		}
	}
	_, err := t.EnqueueReferences(id, domain.ReferenceRevision)
	return err
}

func (t *knowledgeTx) SearchFence(jobID string, gen int64) (domain.DerivedWork, error) {
	j, err := t.Job(jobID)
	if err != nil {
		return domain.DerivedWork{}, err
	}
	if j.State != "running" || j.CancelRequested || j.AttemptGeneration != gen {
		return domain.DerivedWork{}, domain.ErrStaleWorker
	}
	w, err := t.DerivedWork(jobID)
	if err != nil {
		return domain.DerivedWork{}, err
	}
	v, err := t.PublishedVersion(w.VersionID)
	if err != nil {
		return domain.DerivedWork{}, err
	}
	d, err := t.Document(v.DocumentID)
	if err != nil {
		return domain.DerivedWork{}, err
	}
	p, ok := t.s.Query.Projects[d.ProjectID]
	if !ok || d.Lifecycle == "trash" || d.Lifecycle == "purged" || p.Lifecycle == "trash" || p.Lifecycle == "purged" {
		return domain.DerivedWork{}, domain.ErrSearchRestricted
	}
	return w, nil
}

func (t *knowledgeTx) SuspendSearch(jobID string, gen int64) error {
	j, ok := t.s.Ops.Jobs[jobID]
	if !ok || j.AttemptGeneration != gen {
		return domain.ErrStaleWorker
	}
	j.State = "paused"
	j.Revision++
	t.s.Ops.Jobs[jobID] = j
	return nil
}

func (t *knowledgeTx) ResumeSearch(jobID string, gen int64, _ bool) error {
	j, ok := t.s.Ops.Jobs[jobID]
	if !ok || j.AttemptGeneration != gen {
		return domain.ErrStaleWorker
	}
	j.State = "queued"
	j.Revision++
	t.s.Ops.Jobs[jobID] = j
	return nil
}

func (t *knowledgeTx) ClearSearchData(versionID, page string, _ int) (bool, error) {
	if page == "" {
		for id, u := range t.s.Search.Units {
			if u.VersionID == versionID {
				delete(t.s.Search.Units, id)
				for cid, c := range t.s.Search.Chunks {
					if c.UnitID == id {
						delete(t.s.Search.Chunks, cid)
					}
				}
			}
		}
		t.s.kmu.Lock()
		for k, a := range t.s.anchors {
			if a.VersionID == versionID {
				delete(t.s.anchors, k)
			}
		}
		t.s.kmu.Unlock()
		return true, nil
	}
	for id, u := range t.s.Search.Units {
		if u.VersionID == versionID && u.PagePath == page {
			for cid, c := range t.s.Search.Chunks {
				if c.UnitID == id && c.Part == "body" {
					delete(t.s.Search.Chunks, cid)
				}
			}
		}
	}
	t.s.kmu.Lock()
	for k, a := range t.s.anchors {
		if a.VersionID == versionID && a.PagePath == page {
			delete(t.s.anchors, k)
		}
	}
	t.s.kmu.Unlock()
	return true, nil
}

func (t *knowledgeTx) SearchInventory(versionID, kind, after string, limit int) ([]domain.SearchInventoryItem, error) {
	v, err := t.PublishedVersion(versionID)
	if err != nil {
		return nil, err
	}
	var out []domain.SearchInventoryItem
	switch kind {
	case "entry":
		entries, err := t.Entries(v.ContentSetID, after, limit)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.Kind != "file" {
				continue
			}
			isHTML := strings.HasSuffix(strings.ToLower(e.Path), ".html") || strings.HasSuffix(strings.ToLower(e.Path), ".htm")
			bodyState := "unsupported"
			anchorState := "not_applicable"
			unitKind := "attachment"
			if isHTML {
				bodyState = "pending"
				anchorState = "pending"
				unitKind = "page"
			}
			out = append(out, domain.SearchInventoryItem{
				Key: e.Path,
				Unit: domain.SearchUnit{
					VersionID:   versionID,
					Kind:        unitKind,
					PagePath:    e.Path,
					InputHash:   e.Hash,
					State:       "ready",
					BodyState:   bodyState,
					AnchorState: anchorState,
				},
			})
		}
	case "source":
		var keys []string
		for _, src := range t.s.Query.Sources[versionID] {
			if src.ID > after {
				keys = append(keys, src.ID)
			}
		}
		sort.Strings(keys)
		if limit > 0 && len(keys) > limit {
			keys = keys[:limit]
		}
		for _, id := range keys {
			src := t.s.Query.Sources[versionID][id]
			out = append(out, domain.SearchInventoryItem{
				Key:      id,
				Metadata: src.Metadata,
				Unit: domain.SearchUnit{
					VersionID:   versionID,
					Kind:        "source",
					SourceID:    id,
					State:       "ready",
					BodyState:   "not_applicable",
					AnchorState: "not_applicable",
				},
			})
		}
	case "region":
		var keys []string
		byKey := map[string]domain.Region{}
		for _, r := range t.s.Query.Regions[versionID] {
			k := r.PagePath + "\x00" + r.ID
			if k > after {
				keys = append(keys, k)
				byKey[k] = r
			}
		}
		sort.Strings(keys)
		if limit > 0 && len(keys) > limit {
			keys = keys[:limit]
		}
		for _, k := range keys {
			r := byKey[k]
			out = append(out, domain.SearchInventoryItem{
				Key:      k,
				Metadata: r.Metadata,
				Unit: domain.SearchUnit{
					VersionID:   versionID,
					Kind:        "region",
					PagePath:    r.PagePath,
					RegionID:    r.ID,
					State:       "ready",
					BodyState:   "pending",
					AnchorState: "pending",
				},
			})
		}
	}
	return out, nil
}

func (t *knowledgeTx) NextSearchPage(versionID string) (domain.SearchUnit, error) {
	var best *domain.SearchUnit
	for _, u := range t.s.Search.Units {
		if u.VersionID == versionID && u.Kind == "page" && u.BodyState == "pending" {
			if best == nil || u.PagePath < best.PagePath {
				cp := u
				best = &cp
			}
		}
	}
	if best == nil {
		return domain.SearchUnit{}, domain.ErrNotFound
	}
	return *best, nil
}

func (t *knowledgeTx) CompleteSearchPage(unitID int64) error {
	u, ok := t.s.Search.Units[unitID]
	if !ok {
		return domain.ErrNotFound
	}
	u.BodyState = "complete"
	u.AnchorState = "complete"
	t.s.Search.Units[unitID] = u
	for id, reg := range t.s.Search.Units {
		if reg.VersionID == u.VersionID && reg.Kind == "region" && reg.PagePath == u.PagePath {
			reg.State = "ready"
			reg.BodyState = "complete"
			reg.AnchorState = "complete"
			t.s.Search.Units[id] = reg
		}
	}
	return nil
}

func (t *knowledgeTx) FailSearchPage(_ string, _ int64, unitID int64, reason string) error {
	u, ok := t.s.Search.Units[unitID]
	if ok {
		u.BodyState = "failed"
		u.Reason = reason
		t.s.Search.Units[unitID] = u
	}
	return nil
}

func (t *knowledgeTx) SearchRegionUnit(versionID, pagePath, regionID string) (domain.SearchUnit, error) {
	for _, u := range t.s.Search.Units {
		if u.VersionID == versionID && u.Kind == "region" && u.PagePath == pagePath && u.RegionID == regionID {
			return u, nil
		}
	}
	return domain.SearchUnit{}, domain.ErrNotFound
}

func (t *knowledgeTx) SearchProgress(jobID, stage string) error {
	j, ok := t.s.Ops.Jobs[jobID]
	if !ok {
		return domain.ErrNotFound
	}
	w, err := t.DerivedWork(jobID)
	if err != nil {
		return err
	}
	var pagesTotal, pagesDone, failed int64
	for _, u := range t.s.Search.Units {
		if u.VersionID == w.VersionID && u.Kind == "page" {
			pagesTotal++
			if u.BodyState == "complete" {
				pagesDone++
			}
			if u.BodyState == "failed" {
				failed++
			}
		}
	}
	raw, _ := json.Marshal(map[string]any{
		"version_id":  w.VersionID,
		"work_kind":   "search",
		"stage":       stage,
		"pages_done":  strconv.FormatInt(pagesDone, 10),
		"pages_total": strconv.FormatInt(pagesTotal, 10),
		"failed":      strconv.FormatInt(failed, 10),
	})
	j.Result = raw
	j.Revision++
	t.s.Ops.Jobs[jobID] = j
	return nil
}

func (t *knowledgeTx) SearchIndexUpdated(versionID string) error {
	idx := t.s.Search.Indexes[versionID]
	return t.AppendEvent("version", versionID, "search.index_updated", idx.Revision, nil)
}

func (t *knowledgeTx) SearchCandidates(o domain.SearchSelection, literal string, afterID, through int64) (domain.SearchSlice, error) {
	var out domain.SearchSlice
	ids := make([]int64, 0, len(t.s.Search.Chunks))
	for id := range t.s.Search.Chunks {
		if id > afterID && id <= through {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if len(ids) > domain.SearchSliceRows {
		ids = ids[:domain.SearchSliceRows]
	}
	out.Examined = len(ids)
	if len(ids) == 0 {
		return out, nil
	}
	out.After = ids[len(ids)-1]
	normLit := search.Normalize(literal)
	for _, id := range ids {
		c := t.s.Search.Chunks[id]
		u, ok := t.s.Search.Units[c.UnitID]
		if !ok || u.State != "ready" {
			continue
		}
		if c.Part != "metadata" && u.BodyState != "complete" {
			continue
		}
		if o.Kind != "" && u.Kind != o.Kind {
			continue
		}
		idx, ok := t.s.Search.Indexes[u.VersionID]
		if !ok || idx.State == "pending" {
			continue
		}
		v, ok := t.s.Query.Versions[u.VersionID]
		if !ok {
			continue
		}
		d, ok := t.s.Query.Documents[v.DocumentID]
		if !ok {
			continue
		}
		p, ok := t.s.Query.Projects[d.ProjectID]
		if !ok {
			continue
		}
		if o.Project != "" && d.ProjectID != o.Project {
			continue
		}
		if o.Lifecycle == "active" && ((d.Lifecycle != "" && d.Lifecycle != "active") || (p.Lifecycle != "" && p.Lifecycle != "active")) {
			continue
		}
		if o.Lifecycle == "archived" && d.Lifecycle != "archived" {
			continue
		}
		if o.Lifecycle == "active_or_archived" && d.Lifecycle != "active" && d.Lifecycle != "archived" {
			continue
		}
		if d.Lifecycle == "trash" || d.Lifecycle == "purged" || p.Lifecycle == "trash" || p.Lifecycle == "purged" {
			continue
		}
		if o.Versions == "latest" && d.LatestVersionID != v.ID {
			continue
		}
		if o.Scope.Kind == "workflow" {
			allowedProj := false
			for _, pid := range o.Scope.ProjectIDs {
				if pid == d.ProjectID {
					allowedProj = true
					break
				}
			}
			if !allowedProj {
				continue
			}
			if len(o.Scope.VersionIDs) > 0 {
				allowedVer := false
				for _, vid := range o.Scope.VersionIDs {
					if vid == v.ID {
						allowedVer = true
						break
					}
				}
				if !allowedVer {
					continue
				}
			}
		}
		matched := strings.Contains(c.Title, literal) ||
			strings.Contains(c.Path, literal) ||
			strings.Contains(c.Terms, literal) ||
			strings.Contains(c.Body, literal) ||
			strings.Contains(c.DisplayBody, literal) ||
			(normLit != "" && (strings.Contains(search.Normalize(c.DisplayBody), normLit) || strings.Contains(search.Normalize(c.Title), normLit)))
		if !matched {
			continue
		}
		if strings.HasPrefix(c.Body, domain.SearchNominationPrefix) {
			if c.Part == "metadata" {
				var display struct {
					Literal *string `json:"literal"`
					Display *string `json:"display"`
				}
				if json.Unmarshal([]byte(c.DisplayBody), &display) == nil && display.Literal != nil && display.Display != nil {
					c.Body, c.DisplayBody = *display.Literal, *display.Display
				}
			} else if c.Ordinal%2 == 0 {
				authoredNeighbor := ""
				for _, other := range t.s.Search.Chunks {
					if other.UnitID == c.UnitID && other.Part == c.Part && other.Ordinal == c.Ordinal+1 {
						authoredNeighbor = other.DisplayBody
						break
					}
				}
				c.Body, c.DisplayBody = c.DisplayBody, authoredNeighbor
			} else {
				c.Body = ""
			}
		}
		var meta json.RawMessage
		if c.Part == "metadata" && u.Kind == "page" {
			if pg, ok := t.s.Query.Pages[u.VersionID][u.PagePath]; ok {
				meta = pg.Metadata
			}
		}
		out.Candidates = append(out.Candidates, domain.SearchCandidate{
			Unit:     u,
			Chunk:    c,
			Metadata: meta,
		})
	}
	return out, nil
}

func (t *knowledgeTx) TestTrashDocument(id string) error {
	if err := t.WriteTx.TestTrashDocument(id); err != nil {
		return err
	}
	t.s.Search.Generation++
	return nil
}

func (t *knowledgeTx) MergeSearch(int, int) error { return nil }

func (t *knowledgeTx) PutPageAnchor(a domain.PageAnchor) error {
	t.s.kmu.Lock()
	defer t.s.kmu.Unlock()
	t.s.anchors[a.VersionID+"\x00"+a.PagePath+"\x00"+a.ID] = a
	return nil
}

// Reference & backlink worker/query methods (package-local in-memory extension).

func (t *knowledgeTx) EnqueueReferences(versionID string, refRevision int64) (string, error) {
	v, err := t.PublishedVersion(versionID)
	if err != nil {
		return "", err
	}
	d, err := t.Document(v.DocumentID)
	if err != nil {
		return "", err
	}
	p := t.s.Query.Projects[d.ProjectID]
	if d.Lifecycle == "trash" || d.Lifecycle == "purged" || p.Lifecycle == "trash" || p.Lifecycle == "purged" {
		return "", nil
	}
	t.s.kmu.Lock()
	existing, has := t.s.mats[versionID]
	t.s.kmu.Unlock()
	if has && existing.JobID != "" {
		if j, err := t.Job(existing.JobID); err == nil && (j.State == "queued" || j.State == "running" || j.State == "interrupted" || j.State == "paused") {
			return existing.JobID, nil
		}
	}
	jobID := storagetest.NewUUID()
	scope, _ := json.Marshal(map[string]any{"version_id": versionID, "work_kind": "references"})
	if err := t.CreateJob(domain.Job{ID: jobID, Kind: "derived_index", Scope: scope, ConfigRevision: t.s.Config.Current.Revision, Permissions: map[string]int64{d.ProjectID: p.PermissionsRevision}}); err != nil {
		return "", err
	}
	if err := t.PutDerivedWork(domain.DerivedWork{JobID: jobID, VersionID: versionID, WorkKind: "references", ExtractorRevision: refRevision}); err != nil {
		return "", err
	}
	rev := existing.Revision + 1
	t.s.kmu.Lock()
	t.s.mats[versionID] = domain.ReferenceMaterialization{
		FromVersionID:     versionID,
		ManifestSHA:       v.ManifestSHA,
		State:             "building",
		JobID:             jobID,
		ReferenceRevision: refRevision,
		Revision:          rev,
	}
	t.s.kmu.Unlock()
	return jobID, nil
}

func (t *knowledgeTx) EnqueueSearch(versionID string, extractorRevision int64) (string, error) {
	jobID, err := t.WriteTx.EnqueueSearch(versionID, extractorRevision)
	if err != nil || jobID == "" {
		return jobID, err
	}
	if _, err := t.DerivedWork(jobID); err != nil {
		if err := t.PutDerivedWork(domain.DerivedWork{JobID: jobID, VersionID: versionID, WorkKind: "search", ExtractorRevision: extractorRevision}); err != nil {
			return "", err
		}
	}
	return jobID, nil
}

func (t *knowledgeTx) ReferenceSearchTerminal(versionID string) (bool, error) {
	idx, err := t.SearchIndex(versionID)
	if err != nil {
		return false, nil
	}
	return idx.State == "complete" || idx.State == "failed", nil
}

func (t *knowledgeTx) ReferenceFence(jobID string, gen int64) (domain.DerivedWork, error) {
	j, err := t.Job(jobID)
	if err != nil {
		return domain.DerivedWork{}, err
	}
	if j.State != "running" || j.CancelRequested || j.AttemptGeneration != gen {
		return domain.DerivedWork{}, domain.ErrStaleWorker
	}
	return t.DerivedWork(jobID)
}

func (t *knowledgeTx) SuspendReferences(jobID string, gen int64) error {
	return t.SuspendSearch(jobID, gen)
}

func (t *knowledgeTx) ResumeReferences(jobID string, gen int64) error {
	return t.ResumeSearch(jobID, gen, false)
}

func (t *knowledgeTx) ClearReferenceData(versionID string, _ int) (bool, error) {
	t.s.kmu.Lock()
	defer t.s.kmu.Unlock()
	for k, r := range t.s.refs {
		if r.FromVersionID == versionID {
			delete(t.s.refs, k)
		}
	}
	for k, e := range t.s.edges {
		if e.FromVersionID == versionID {
			delete(t.s.edges, k)
			delete(t.s.edgeRow, k)
		}
	}
	return true, nil
}

func (t *knowledgeTx) ReferenceProgress(jobID, stage, checkpoint string, _, _ int64) error {
	j, ok := t.s.Ops.Jobs[jobID]
	if !ok {
		return domain.ErrNotFound
	}
	w, err := t.DerivedWork(jobID)
	if err != nil {
		return err
	}
	w.AfterPath = checkpoint
	if err := t.PutDerivedWork(w); err != nil {
		return err
	}
	raw, _ := json.Marshal(map[string]any{"version_id": w.VersionID, "work_kind": "references", "stage": stage})
	j.Result = raw
	j.Revision++
	t.s.Ops.Jobs[jobID] = j
	return nil
}

func (t *knowledgeTx) CompleteReferences(jobID string) error {
	w, err := t.DerivedWork(jobID)
	if err != nil {
		return err
	}
	t.s.kmu.Lock()
	m := t.s.mats[w.VersionID]
	m.State = "ready"
	m.Revision++
	t.s.mats[w.VersionID] = m
	t.s.kmu.Unlock()
	return nil
}

func (t *knowledgeTx) FailReferences(jobID string) error {
	w, err := t.DerivedWork(jobID)
	if err != nil {
		return err
	}
	j, err := t.Job(jobID)
	if err != nil {
		return err
	}
	t.s.kmu.Lock()
	m := t.s.mats[w.VersionID]
	m.State = "failed"
	m.Revision++
	t.s.mats[w.VersionID] = m
	t.s.kmu.Unlock()
	return t.FinishJob(jobID, j.AttemptGeneration, "reference_failed", nil)
}

func (t *knowledgeTx) ReferenceAnchor(versionID, pagePath, regionID string) (domain.ReferenceAnchor, error) {
	idx, err := t.SearchIndex(versionID)
	if err != nil {
		return domain.ReferenceAnchor{Reason: "anchor_pending"}, nil
	}
	if idx.State != "complete" {
		return domain.ReferenceAnchor{Reason: "anchor_pending", SearchJob: idx.JobID, SearchRevision: idx.ExtractorRevision, IndexRevision: idx.Revision}, nil
	}
	var pageHash string
	for _, u := range t.s.Search.Units {
		if u.VersionID == versionID && u.Kind == "page" && u.PagePath == pagePath {
			pageHash = u.InputHash
			break
		}
	}
	if pageHash == "" {
		return domain.ReferenceAnchor{Reason: "page_missing", SearchJob: idx.JobID, SearchRevision: idx.ExtractorRevision, IndexRevision: idx.Revision}, nil
	}
	out := domain.ReferenceAnchor{PageHash: pageHash, SearchJob: idx.JobID, SearchRevision: idx.ExtractorRevision, IndexRevision: idx.Revision}
	if regionID == "" {
		return out, nil
	}
	t.s.kmu.Lock()
	a, ok := t.s.anchors[versionID+"\x00"+pagePath+"\x00"+regionID]
	t.s.kmu.Unlock()
	if !ok {
		out.Reason = "missing_region"
		return out, nil
	}
	if a.Occurrences > 1 {
		out.Reason = "ambiguous_region"
		return out, nil
	}
	out.AnchorHash = a.TextSHA256
	return out, nil
}

func (t *knowledgeTx) PutReferenceMaterialization(m domain.ReferenceMaterialization) error {
	t.s.kmu.Lock()
	defer t.s.kmu.Unlock()
	t.s.mats[m.FromVersionID] = m
	return nil
}

func (t *knowledgeTx) ReferenceMaterialization(versionID string) (domain.ReferenceMaterialization, error) {
	t.s.kmu.Lock()
	defer t.s.kmu.Unlock()
	m, ok := t.s.mats[versionID]
	if !ok {
		return domain.ReferenceMaterialization{}, domain.ErrNotFound
	}
	return m, nil
}

func (t *knowledgeTx) PutAuthoredReference(p app.PreparedReference) error {
	r := p.Columns()
	r.AuthoredJSON = []byte(p.JSON())
	t.s.kmu.Lock()
	defer t.s.kmu.Unlock()
	t.s.refs[r.FromVersionID+"\x00"+r.ID] = r
	return nil
}

func (t *knowledgeTx) AuthoredReference(versionID, refID string) (domain.AuthoredReference, error) {
	t.s.kmu.Lock()
	defer t.s.kmu.Unlock()
	r, ok := t.s.refs[versionID+"\x00"+refID]
	if !ok {
		return domain.AuthoredReference{}, domain.ErrNotFound
	}
	return r, nil
}

func (t *knowledgeTx) AuthoredReferences(versionID, after string, limit int) ([]domain.AuthoredReference, error) {
	t.s.kmu.Lock()
	defer t.s.kmu.Unlock()
	var ids []string
	for _, r := range t.s.refs {
		if r.FromVersionID == versionID && r.ID > after {
			ids = append(ids, r.ID)
		}
	}
	sort.Strings(ids)
	if limit > 0 && len(ids) > limit {
		ids = ids[:limit]
	}
	out := make([]domain.AuthoredReference, 0, len(ids))
	for _, id := range ids {
		out = append(out, t.s.refs[versionID+"\x00"+id])
	}
	return out, nil
}

func (t *knowledgeTx) IncomingReferences(targetVersionID, afterVersion, afterID string, limit int) ([]domain.AuthoredReference, error) {
	t.s.kmu.Lock()
	defer t.s.kmu.Unlock()
	var list []domain.AuthoredReference
	for _, r := range t.s.refs {
		if r.TargetVersionID != targetVersionID {
			continue
		}
		if r.FromVersionID > afterVersion || (r.FromVersionID == afterVersion && r.ID > afterID) {
			list = append(list, r)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].FromVersionID != list[j].FromVersionID {
			return list[i].FromVersionID < list[j].FromVersionID
		}
		return list[i].ID < list[j].ID
	})
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	return list, nil
}

func (t *knowledgeTx) PutAuthoredEdge(e domain.AuthoredEdge) error {
	t.s.kmu.Lock()
	defer t.s.kmu.Unlock()
	k := e.FromVersionID + "\x00" + e.ReferenceID
	t.s.edges[k] = e
	t.s.indexedEdges[k] = true
	if _, exists := t.s.edgeRow[k]; !exists {
		t.s.nextRow++
		t.s.edgeRow[k] = t.s.nextRow
	}
	return nil
}

func (t *knowledgeTx) AuthoredEdge(versionID, refID string) (domain.AuthoredEdge, error) {
	t.s.kmu.Lock()
	defer t.s.kmu.Unlock()
	e, ok := t.s.edges[versionID+"\x00"+refID]
	if !ok {
		return domain.AuthoredEdge{}, domain.ErrNotFound
	}
	return e, nil
}

func (t *knowledgeTx) ReferenceLifecycle(documentID string) (domain.ReferenceLifecycle, error) {
	d, ok := t.s.Query.Documents[documentID]
	if !ok {
		return domain.ReferenceLifecycle{}, domain.ErrNotFound
	}
	return domain.ReferenceLifecycle{ProjectID: d.ProjectID, Lifecycle: d.Lifecycle}, nil
}

func (t *knowledgeTx) edgeKeyOf(k string, e domain.AuthoredEdge) domain.EdgeKey {
	return domain.EdgeKey{
		RowID:         t.s.edgeRow[k],
		TargetVersion: e.TargetVersionID,
		Page:          e.TargetPagePath,
		Region:        e.TargetRegionID,
		SourceVersion: e.FromVersionID,
		Reference:     e.ReferenceID,
	}
}

func (t *knowledgeTx) IncomingEdgeKeys(targetVersion string, page, region *string, after *domain.EdgeKey, limit int) ([]domain.EdgeKey, error) {
	t.s.kmu.Lock()
	defer t.s.kmu.Unlock()
	var keys []domain.EdgeKey
	for k, e := range t.s.edges {
		if e.TargetVersionID != targetVersion {
			continue
		}
		if page != nil && (e.TargetPagePath == nil || *e.TargetPagePath != *page) {
			continue
		}
		if region != nil && (e.TargetRegionID == nil || *e.TargetRegionID != *region) {
			continue
		}
		ek := t.edgeKeyOf(k, e)
		if after != nil && ek.RowID <= after.RowID {
			continue
		}
		keys = append(keys, ek)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].RowID < keys[j].RowID })
	if limit > 0 && len(keys) > limit {
		keys = keys[:limit]
	}
	return keys, nil
}

func (t *knowledgeTx) OutgoingEdgeKeys(fromVersion, after string, limit int) ([]domain.EdgeKey, error) {
	t.s.kmu.Lock()
	defer t.s.kmu.Unlock()
	var keys []domain.EdgeKey
	for k, e := range t.s.edges {
		if e.FromVersionID == fromVersion && e.ReferenceID > after {
			keys = append(keys, t.edgeKeyOf(k, e))
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Reference < keys[j].Reference })
	if limit > 0 && len(keys) > limit {
		keys = keys[:limit]
	}
	return keys, nil
}

func (t *knowledgeTx) CanonicalEdgeKeys(afterRow int64, limit int) ([]domain.EdgeKey, error) {
	t.s.kmu.Lock()
	defer t.s.kmu.Unlock()
	var keys []domain.EdgeKey
	for k, e := range t.s.edges {
		ek := t.edgeKeyOf(k, e)
		if ek.RowID > afterRow {
			keys = append(keys, ek)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].RowID < keys[j].RowID })
	if limit > 0 && len(keys) > limit {
		keys = keys[:limit]
	}
	return keys, nil
}

func (t *knowledgeTx) CanonicalEdgeKey(rowID int64) (domain.EdgeKey, error) {
	t.s.kmu.Lock()
	defer t.s.kmu.Unlock()
	for k, e := range t.s.edges {
		if t.s.edgeRow[k] == rowID {
			return t.edgeKeyOf(k, e), nil
		}
	}
	return domain.EdgeKey{}, domain.ErrNotFound
}

func (t *knowledgeTx) ReferenceIndexDefinition() (string, error) { return "", nil }
func (t *knowledgeTx) HasIndexedEdge(k domain.EdgeKey) (bool, error) {
	t.s.kmu.Lock()
	defer t.s.kmu.Unlock()
	return t.s.indexedEdges[k.SourceVersion+"\x00"+k.Reference], nil
}
func (t *knowledgeTx) ReindexReferences() error {
	t.s.kmu.Lock()
	defer t.s.kmu.Unlock()
	t.s.indexedEdges = map[string]bool{}
	for k := range t.s.edges {
		t.s.indexedEdges[k] = true
	}
	return nil
}

func (t *knowledgeTx) RebuildIndexes(versionID, kind string) ([]string, error) {
	var ids []string
	if kind == "search" || kind == "all" {
		id, err := t.EnqueueSearch(versionID, domain.SearchExtractorRevision)
		if err != nil {
			return nil, err
		}
		if id != "" {
			ids = append(ids, id)
		}
	}
	if kind == "references" || kind == "all" {
		id, err := t.EnqueueReferences(versionID, domain.ReferenceRevision)
		if err != nil {
			return nil, err
		}
		if id != "" {
			ids = append(ids, id)
		}
	}
	return ids, nil
}
