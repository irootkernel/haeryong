package storagetest

import (
	"encoding/json"
	"errors"
	"maps"
	"sort"
	"strings"
	"time"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// QueryMemory holds in-memory projects, documents, versions, pages, regions,
// sources, evidence, region-evidence links, contexts, annotations, and revisits.
type QueryMemory struct {
	Projects          map[string]domain.Project
	ProjectUpdated    map[string]string
	Documents         map[string]domain.Document
	DocumentUpdated   map[string]string
	Versions          map[string]domain.Version
	Pages             map[string]map[string]domain.Page     // versionID -> pagePath -> page
	Regions           map[string]map[string]domain.Region   // versionID -> pagePath\x00regionID -> region
	Sources           map[string]map[string]domain.Source   // versionID -> sourceID -> source
	Evidence          map[string]map[string]domain.Evidence // versionID -> evidenceID -> evidence
	RegionEvidence    map[string][]domain.RegionEvidence    // versionID -> links
	Contexts          map[string]domain.ContextRecord
	Annotations       map[string]domain.Annotation
	AnnotationHistory map[string][]domain.Annotation
	Revisits          map[string]domain.Revisit // owner\x00docID -> revisit
	CoverageSets      map[string]domain.CoverageSet
	CoverageSetOrder  map[string]int64
	NextCoverageRowID int64
	RequiredUnits     map[string][]domain.RequiredUnit
	Assessments       map[string][]domain.Assessment // versionID -> assessments
	AssessmentUnits   map[string][]domain.AssessmentUnit
	DerivedWorks      map[string]domain.DerivedWork
}

func newQueryMemory() QueryMemory {
	return QueryMemory{
		Projects:          map[string]domain.Project{},
		ProjectUpdated:    map[string]string{},
		Documents:         map[string]domain.Document{},
		DocumentUpdated:   map[string]string{},
		Versions:          map[string]domain.Version{},
		Pages:             map[string]map[string]domain.Page{},
		Regions:           map[string]map[string]domain.Region{},
		Sources:           map[string]map[string]domain.Source{},
		Evidence:          map[string]map[string]domain.Evidence{},
		RegionEvidence:    map[string][]domain.RegionEvidence{},
		Contexts:          map[string]domain.ContextRecord{},
		Annotations:       map[string]domain.Annotation{},
		AnnotationHistory: map[string][]domain.Annotation{},
		Revisits:          map[string]domain.Revisit{},
		CoverageSets:      map[string]domain.CoverageSet{},
		CoverageSetOrder:  map[string]int64{},
		RequiredUnits:     map[string][]domain.RequiredUnit{},
		Assessments:       map[string][]domain.Assessment{},
		AssessmentUnits:   map[string][]domain.AssessmentUnit{},
		DerivedWorks:      map[string]domain.DerivedWork{},
	}
}

func (q *QueryMemory) clone() QueryMemory {
	out := QueryMemory{
		Projects:          maps.Clone(q.Projects),
		ProjectUpdated:    maps.Clone(q.ProjectUpdated),
		Documents:         maps.Clone(q.Documents),
		DocumentUpdated:   maps.Clone(q.DocumentUpdated),
		Versions:          maps.Clone(q.Versions),
		Pages:             make(map[string]map[string]domain.Page, len(q.Pages)),
		Regions:           make(map[string]map[string]domain.Region, len(q.Regions)),
		Sources:           make(map[string]map[string]domain.Source, len(q.Sources)),
		Evidence:          make(map[string]map[string]domain.Evidence, len(q.Evidence)),
		RegionEvidence:    make(map[string][]domain.RegionEvidence, len(q.RegionEvidence)),
		Contexts:          maps.Clone(q.Contexts),
		Annotations:       maps.Clone(q.Annotations),
		AnnotationHistory: make(map[string][]domain.Annotation, len(q.AnnotationHistory)),
		Revisits:          maps.Clone(q.Revisits),
		CoverageSets:      maps.Clone(q.CoverageSets),
		CoverageSetOrder:  maps.Clone(q.CoverageSetOrder),
		NextCoverageRowID: q.NextCoverageRowID,
		RequiredUnits:     make(map[string][]domain.RequiredUnit, len(q.RequiredUnits)),
		Assessments:       make(map[string][]domain.Assessment, len(q.Assessments)),
		AssessmentUnits:   make(map[string][]domain.AssessmentUnit, len(q.AssessmentUnits)),
		DerivedWorks:      maps.Clone(q.DerivedWorks),
	}
	for k, v := range q.Pages {
		out.Pages[k] = maps.Clone(v)
	}
	for k, v := range q.Regions {
		out.Regions[k] = maps.Clone(v)
	}
	for k, v := range q.Sources {
		out.Sources[k] = maps.Clone(v)
	}
	for k, v := range q.Evidence {
		out.Evidence[k] = maps.Clone(v)
	}
	for k, v := range q.RegionEvidence {
		out.RegionEvidence[k] = append([]domain.RegionEvidence(nil), v...)
	}
	for k, v := range q.AnnotationHistory {
		out.AnnotationHistory[k] = append([]domain.Annotation(nil), v...)
	}
	for k, v := range q.RequiredUnits {
		out.RequiredUnits[k] = append([]domain.RequiredUnit(nil), v...)
	}
	for k, v := range q.Assessments {
		out.Assessments[k] = append([]domain.Assessment(nil), v...)
	}
	for k, v := range q.AssessmentUnits {
		out.AssessmentUnits[k] = append([]domain.AssessmentUnit(nil), v...)
	}
	return out
}

func nowStamp() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func (t *memoryTx) Scope(projectID string) (domain.ScopeState, error) {
	p, ok := t.s.Query.Projects[projectID]
	if !ok {
		return domain.ScopeState{}, domain.ErrNotFound
	}
	return domain.ScopeState{
		Project:        p,
		ConfigRevision: t.s.Config.Current.Revision,
	}, nil
}

func (t *memoryTx) CreateProject(p domain.Project) error {
	if p.Lifecycle == "" {
		p.Lifecycle = "active"
	}
	if p.Revision == 0 {
		p.Revision = 1
	}
	if p.PermissionsRevision == 0 {
		p.PermissionsRevision = 1
	}
	t.s.Query.Projects[p.ID] = p
	t.s.Query.ProjectUpdated[p.ID] = nowStamp()
	return nil
}

func (t *memoryTx) RegisterProject(p domain.Project) error {
	if _, exists := t.s.Query.Projects[p.ID]; exists {
		return domain.ErrConflict
	}
	if err := t.CreateProject(p); err != nil {
		return err
	}
	return t.AppendEvent("project", p.ID, "project.created", 1, nil)
}

func (t *memoryTx) CreateDocument(d domain.Document) error {
	if _, ok := t.s.Query.Projects[d.ProjectID]; !ok {
		return domain.ErrNotFound
	}
	if d.Lifecycle == "" {
		d.Lifecycle = "active"
	}
	if d.Revision == 0 {
		d.Revision = 1
	}
	t.s.Query.Documents[d.ID] = d
	t.s.Query.DocumentUpdated[d.ID] = nowStamp()
	return nil
}

func (t *memoryTx) Document(id string) (domain.Document, error) {
	d, ok := t.s.Query.Documents[id]
	if !ok {
		return domain.Document{}, domain.ErrNotFound
	}
	return d, nil
}

func (t *memoryTx) TestTrashDocument(id string) error {
	d, ok := t.s.Query.Documents[id]
	if !ok {
		return domain.ErrNotFound
	}
	d.Lifecycle = "trash"
	d.Revision++
	t.s.Query.Documents[id] = d
	return nil
}

func (t *memoryTx) QueryDocument(id string) (domain.QueryDocument, error) {
	d, ok := t.s.Query.Documents[id]
	if !ok {
		return domain.QueryDocument{}, domain.ErrNotFound
	}
	upd := t.s.Query.DocumentUpdated[id]
	if upd == "" {
		upd = nowStamp()
	}
	return domain.QueryDocument{Document: d, UpdatedAt: upd}, nil
}

func (t *memoryTx) QueryProject(id string) (domain.QueryProject, error) {
	p, ok := t.s.Query.Projects[id]
	if !ok {
		return domain.QueryProject{}, domain.ErrNotFound
	}
	upd := t.s.Query.ProjectUpdated[id]
	if upd == "" {
		upd = nowStamp()
	}
	return domain.QueryProject{Project: p, UpdatedAt: upd}, nil
}

func (t *memoryTx) Version(id string) (domain.Version, error) {
	v, ok := t.s.Query.Versions[id]
	if !ok {
		return domain.Version{}, domain.ErrNotFound
	}
	return v, nil
}

func (t *memoryTx) PublishedVersion(id string) (domain.Version, error) {
	v, ok := t.s.Query.Versions[id]
	if !ok || v.Sequence == 0 {
		return domain.Version{}, domain.ErrNotFound
	}
	return v, nil
}

func (t *memoryTx) Page(versionID, path string) (domain.Page, error) {
	pages := t.s.Query.Pages[versionID]
	p, ok := pages[path]
	if !ok {
		return domain.Page{}, domain.ErrNotFound
	}
	return p, nil
}

func (t *memoryTx) VersionRegion(versionID, pagePath, regionID string) (domain.Region, error) {
	regs := t.s.Query.Regions[versionID]
	r, ok := regs[pagePath+"\x00"+regionID]
	if !ok {
		return domain.Region{}, domain.ErrNotFound
	}
	return r, nil
}

func (t *memoryTx) QueryEvidence(versionID, id string) (domain.Evidence, error) {
	evs := t.s.Query.Evidence[versionID]
	e, ok := evs[id]
	if !ok {
		return domain.Evidence{}, domain.ErrNotFound
	}
	return e, nil
}

func (t *memoryTx) QuerySource(versionID, id string) (domain.Source, error) {
	srcs := t.s.Query.Sources[versionID]
	s, ok := srcs[id]
	if !ok {
		return domain.Source{}, domain.ErrNotFound
	}
	return s, nil
}

func (t *memoryTx) QueryEntry(contentSetID, path string) (domain.Entry, error) {
	entries := t.s.Imports.Entries[contentSetID]
	e, ok := entries[path]
	if !ok {
		return domain.Entry{}, domain.ErrNotFound
	}
	return e, nil
}

func (t *memoryTx) QueryEntries(contentSetID, after, directory, kind string, limit int) ([]domain.Entry, error) {
	entries := t.s.Imports.Entries[contentSetID]
	paths := []string{}
	for p, e := range entries {
		if p <= after {
			continue
		}
		if directory != "" && !strings.HasPrefix(p, directory+"/") {
			continue
		}
		if kind != "" && e.Kind != kind {
			continue
		}
		paths = append(paths, p)
	}
	sort.Strings(paths)
	max := clampBatch(limit)
	if len(paths) > max {
		paths = paths[:max]
	}
	out := make([]domain.Entry, 0, len(paths))
	for _, p := range paths {
		out = append(out, entries[p])
	}
	return out, nil
}

func (t *memoryTx) PutVersion(v domain.Version) error {
	v.ContextRefs = v.ContextRefs.Array()
	t.s.Query.Versions[v.ID] = v
	return nil
}

func (t *memoryTx) PutPage(p domain.Page) error {
	if t.s.Query.Pages[p.VersionID] == nil {
		t.s.Query.Pages[p.VersionID] = map[string]domain.Page{}
	}
	t.s.Query.Pages[p.VersionID][p.Path] = p
	return nil
}

func (t *memoryTx) PutRegion(r domain.Region) error {
	if t.s.Query.Regions[r.VersionID] == nil {
		t.s.Query.Regions[r.VersionID] = map[string]domain.Region{}
	}
	t.s.Query.Regions[r.VersionID][r.PagePath+"\x00"+r.ID] = r
	return nil
}

func (t *memoryTx) PutSource(s domain.Source) error {
	if t.s.Query.Sources[s.VersionID] == nil {
		t.s.Query.Sources[s.VersionID] = map[string]domain.Source{}
	}
	t.s.Query.Sources[s.VersionID][s.ID] = s
	return nil
}

func (t *memoryTx) PutEvidence(e domain.Evidence) error {
	if t.s.Query.Evidence[e.VersionID] == nil {
		t.s.Query.Evidence[e.VersionID] = map[string]domain.Evidence{}
	}
	t.s.Query.Evidence[e.VersionID][e.ID] = e
	return nil
}

func (t *memoryTx) LinkRegionEvidence(versionID, pagePath, regionID, evidenceID string) error {
	t.s.Query.RegionEvidence[versionID] = append(t.s.Query.RegionEvidence[versionID], domain.RegionEvidence{
		VersionID:  versionID,
		PagePath:   pagePath,
		RegionID:   regionID,
		EvidenceID: evidenceID,
	})
	return nil
}

func (t *memoryTx) PublishVersion(id string, expected int64) error {
	v, ok := t.s.Query.Versions[id]
	if !ok {
		return domain.ErrNotFound
	}
	if v.Sequence > 0 {
		return domain.ErrConflict
	}
	cs, ok := t.s.Imports.ContentSets[v.ContentSetID]
	if !ok {
		return domain.ErrNotFound
	}
	if !cs.Sealed {
		return domain.ErrTransition
	}
	if v.DefaultPage != nil {
		if _, ok := t.s.Query.Pages[id][*v.DefaultPage]; !ok {
			return domain.ErrPrecondition
		}
	}
	doc, ok := t.s.Query.Documents[v.DocumentID]
	if !ok {
		return domain.ErrNotFound
	}
	if doc.Revision != expected {
		return domain.ErrPrecondition
	}
	if v.BaseVersionID != doc.LatestVersionID {
		return domain.ErrPrecondition
	}
	var maxSeq int64
	for _, other := range t.s.Query.Versions {
		if other.DocumentID == v.DocumentID && other.Sequence > maxSeq {
			maxSeq = other.Sequence
		}
	}
	for _, e := range t.s.Imports.Entries[v.ContentSetID] {
		if e.Kind == "file" {
			o, ok := t.s.Ops.Objects[e.Hash]
			if !ok || o.State != "ready" {
				return domain.ErrDeleting
			}
		}
	}
	v.Sequence = maxSeq + 1
	t.s.Query.Versions[id] = v
	doc.LatestVersionID = id
	doc.Title = v.Title
	doc.Revision++
	t.s.Query.Documents[v.DocumentID] = doc
	t.s.Query.DocumentUpdated[v.DocumentID] = nowStamp()
	if err := t.AppendEvent("document", v.DocumentID, "version.published", doc.Revision, []byte(id)); err != nil {
		return err
	}
	_, err := t.EnqueueSearch(id, domain.SearchExtractorRevision)
	return err
}

func (t *memoryTx) EnqueueReferences(versionID string, refRevision int64) (string, error) {
	return "", nil
}

func (t *memoryTx) SearchVersions(after string, limit int) ([]string, error) {
	out := []string{}
	for id, v := range t.s.Query.Versions {
		if v.Sequence <= 0 || id <= after {
			continue
		}
		out = append(out, id)
	}
	sort.Strings(out)
	max := clampBatch(limit)
	if len(out) > max {
		out = out[:max]
	}
	return out, nil
}

func scopeContains(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func matchesPurposeAndRef(pv *domain.Version, purpose, ref string) bool {
	if purpose != "" {
		if pv == nil {
			return false
		}
		if purpose == "unclassified" {
			if pv.DocumentPurpose != "" {
				return false
			}
		} else if pv.DocumentPurpose != purpose {
			return false
		}
	}
	if ref != "" {
		if pv == nil {
			return false
		}
		if !scopeContains(pv.ContextRefs, ref) {
			return false
		}
	}
	return true
}

func (t *memoryTx) latestVisibleVersion(scope domain.CredentialScope, doc domain.Document) *domain.Version {
	owner := scope.Kind == "owner"
	verRead := scopeContains(scope.Actions, "version.read")
	var best *domain.Version
	for _, v := range t.s.Query.Versions {
		if v.DocumentID != doc.ID || v.Sequence <= 0 {
			continue
		}
		if !owner && !(verRead && scopeContains(scope.ProjectIDs, doc.ProjectID) && scopeContains(scope.VersionIDs, v.ID)) {
			continue
		}
		if best == nil || v.Sequence > best.Sequence {
			vc := v
			best = &vc
		}
	}
	return best
}

func (t *memoryTx) QueryDocuments(scope domain.CredentialScope, project, lifecycle, purpose, afterUpdated, afterID string, limit int, refFilter ...string) ([]domain.QueryDocument, error) {
	ref := ""
	if len(refFilter) > 0 {
		ref = refFilter[0]
	}
	owner := scope.Kind == "owner"
	projRead := scopeContains(scope.Actions, "project.read")
	out := []domain.QueryDocument{}
	for id, d := range t.s.Query.Documents {
		p, ok := t.s.Query.Projects[d.ProjectID]
		if !ok || p.Lifecycle == "trash" || p.Lifecycle == "purged" {
			continue
		}
		if d.Lifecycle == "trash" || d.Lifecycle == "purged" {
			continue
		}
		if !owner && !(projRead && scopeContains(scope.ProjectIDs, d.ProjectID)) {
			continue
		}
		if project != "" && d.ProjectID != project {
			continue
		}
		if lifecycle != "" && d.Lifecycle != lifecycle {
			continue
		}
		pv := t.latestVisibleVersion(scope, d)
		if !matchesPurposeAndRef(pv, purpose, ref) {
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

func (t *memoryTx) QueryDocumentMetadata(scope domain.CredentialScope, document string) (domain.Version, error) {
	d, ok := t.s.Query.Documents[document]
	if !ok || d.Lifecycle == "trash" || d.Lifecycle == "purged" {
		return domain.Version{}, domain.ErrNotFound
	}
	pv := t.latestVisibleVersion(scope, d)
	if pv == nil {
		return domain.Version{}, domain.ErrNotFound
	}
	return domain.Version{
		ID:                  pv.ID,
		DocumentPurpose:     pv.DocumentPurpose,
		ProjectNameSnapshot: pv.ProjectNameSnapshot,
		ContextRefs:         append([]string(nil), pv.ContextRefs...),
	}, nil
}

func (t *memoryTx) QueryVersions(scope domain.CredentialScope, document string, afterSequence int64, limit int) ([]domain.Version, error) {
	d, ok := t.s.Query.Documents[document]
	if !ok || d.Lifecycle == "trash" || d.Lifecycle == "purged" {
		return []domain.Version{}, nil
	}
	owner := scope.Kind == "owner"
	verRead := scopeContains(scope.Actions, "version.read")
	out := []domain.Version{}
	for _, v := range t.s.Query.Versions {
		if v.DocumentID != document || v.Sequence <= afterSequence {
			continue
		}
		if !owner && !(verRead && scopeContains(scope.VersionIDs, v.ID) && scopeContains(scope.ProjectIDs, d.ProjectID)) {
			continue
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sequence < out[j].Sequence })
	max := clampBatch(limit)
	if len(out) > max {
		out = out[:max]
	}
	return out, nil
}

func (t *memoryTx) PutContext(c domain.ContextRecord) error {
	if c.ID == "" || c.PrincipalID == "" || c.VersionID == "" || c.SessionID == "" || (c.MediaType != "application/json" && c.MediaType != "text/plain") || len(c.Object.Hash) != 64 || c.Object.Size < 0 || c.CreatedAt == "" {
		return errors.New("invalid context record")
	}
	if c.PagePath != nil && *c.PagePath == "" {
		return errors.New("invalid context page binding")
	}
	t.s.Query.Contexts[c.ID] = c
	return nil
}

func (t *memoryTx) Context(id string) (domain.ContextRecord, error) {
	c, ok := t.s.Query.Contexts[id]
	if !ok {
		return domain.ContextRecord{}, domain.ErrNotFound
	}
	return c, nil
}

func (t *memoryTx) Annotation(id string) (domain.Annotation, error) {
	n, ok := t.s.Query.Annotations[id]
	if !ok {
		return domain.Annotation{}, domain.ErrNotFound
	}
	return n, nil
}

func (t *memoryTx) AnnotationTarget(id string) (domain.AnnotationTarget, error) {
	n, err := t.Annotation(id)
	return domain.AnnotationTarget{
		ID:        id,
		VersionID: n.Anchor.VersionID,
		PagePath:  n.Anchor.PagePath,
		Deleted:   n.DeletedAt != nil,
		Revision:  n.Revision,
	}, err
}

func (t *memoryTx) AnnotationRevision(id string, rev int64) (domain.Annotation, error) {
	owner := ""
	if cur, ok := t.s.Query.Annotations[id]; ok {
		owner = cur.OwnerID
	}
	for _, h := range t.s.Query.AnnotationHistory[id] {
		if h.Revision == rev {
			h.OwnerID = owner
			return h, nil
		}
	}
	return domain.Annotation{}, domain.ErrNotFound
}

func (t *memoryTx) Annotations(owner, version, after string, limit int) ([]domain.Annotation, error) {
	out := []domain.Annotation{}
	for _, n := range t.s.Query.Annotations {
		if n.OwnerID != owner || n.Anchor.VersionID != version || n.DeletedAt != nil || n.ID <= after {
			continue
		}
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	max := clampBatch(limit)
	if len(out) > max {
		out = out[:max]
	}
	return out, nil
}

func (t *memoryTx) AnnotationHistory(id string, after int64, limit int) ([]domain.Annotation, error) {
	out := []domain.Annotation{}
	for _, h := range t.s.Query.AnnotationHistory[id] {
		if h.Revision > after {
			out = append(out, h)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Revision < out[j].Revision })
	max := clampBatch(limit)
	if len(out) > max {
		out = out[:max]
	}
	return out, nil
}

func (t *memoryTx) SaveAnnotation(n domain.Annotation) error {
	t.s.Query.Annotations[n.ID] = n
	t.s.Query.AnnotationHistory[n.ID] = append(t.s.Query.AnnotationHistory[n.ID], n)
	body, _ := json.Marshal(map[string]any{
		"owner_id":      n.OwnerID,
		"document_id":   n.DocumentID,
		"version_id":    n.Anchor.VersionID,
		"actor_session": n.ActorSession,
		"operation_id":  n.OperationID,
		"action":        n.Action,
	})
	return t.AppendEvent("annotation", n.ID, "resource.invalidated", n.Revision, body)
}

func revisitKey(owner, doc string) string { return owner + "\x00" + doc }

func (t *memoryTx) Revisit(owner, document string) (domain.Revisit, error) {
	r, ok := t.s.Query.Revisits[revisitKey(owner, document)]
	if !ok {
		return domain.Revisit{OwnerID: owner, DocumentID: document}, domain.ErrNotFound
	}
	return r, nil
}

func (t *memoryTx) SaveRevisit(n domain.Revisit, actor, key string) error {
	t.s.Query.Revisits[revisitKey(n.OwnerID, n.DocumentID)] = n
	body, _ := json.Marshal(map[string]any{
		"owner_id":      n.OwnerID,
		"document_id":   n.DocumentID,
		"actor_session": actor,
		"operation_id":  key,
		"flag":          n.Flag,
	})
	return t.AppendEvent("revisit", n.DocumentID, "resource.invalidated", n.Revision, body)
}

func (t *memoryTx) QueryRevisitDocuments(owner, project, lifecycle, review, flag, purpose, afterUpdated, afterID string, limit int, refFilter ...string) ([]domain.QueryDocument, error) {
	ref := ""
	if len(refFilter) > 0 {
		ref = refFilter[0]
	}
	wantFlag := flag == "true"
	out := []domain.QueryDocument{}
	for id, d := range t.s.Query.Documents {
		p, ok := t.s.Query.Projects[d.ProjectID]
		if !ok || p.Lifecycle == "trash" || p.Lifecycle == "purged" {
			continue
		}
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
		rv := t.s.Query.Revisits[revisitKey(owner, id)]
		if rv.Flag != wantFlag {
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

func (t *memoryTx) CoverageSetsByVersion(version, target string) ([]domain.CoverageSet, error) {
	out := []domain.CoverageSet{}
	for _, c := range t.s.Query.CoverageSets {
		if c.VersionID != version {
			continue
		}
		if target != "" && c.TargetSetID != target {
			continue
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CapturedAt != out[j].CapturedAt {
			return out[i].CapturedAt < out[j].CapturedAt
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func assessmentInstantKey(stamp string) string {
	if at, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
		return at.UTC().Format("2006-01-02T15:04:05.000000000")
	}
	return stamp
}

func (t *memoryTx) PutAssessment(a domain.Assessment, units []domain.AssessmentUnit) error {
	set, err := t.CoverageSetByID(a.CoverageSetID)
	if err != nil {
		return err
	}
	if a.ID == "" || set.VersionID != a.VersionID || set.TargetSetID != a.TargetSetID || string(set.ScopeJSON) != string(a.ScopeJSON) || len(units) == 0 {
		return domain.ErrInvalidTarget
	}
	for _, list := range t.s.Query.Assessments {
		for _, existing := range list {
			if existing.ID == a.ID {
				return domain.ErrConflict
			}
		}
	}
	required, err := app.AllRequiredUnits(t, set.ID)
	if err != nil {
		return err
	}
	if len(required) != len(units) {
		return domain.ErrInvalidTarget
	}
	seen := map[string]bool{}
	stored := make([]domain.AssessmentUnit, 0, len(units))
	for _, u := range units {
		key := u.Kind + "\x00" + u.PagePath + "\x00" + u.RegionID
		if seen[key] || u.AssessmentID != a.ID || u.CoverageSetID != set.ID || u.TargetSetID != set.TargetSetID {
			return domain.ErrInvalidTarget
		}
		seen[key] = true
		found := false
		for _, r := range required {
			if r.Kind == u.Kind && r.PagePath == u.PagePath && r.RegionID == u.RegionID {
				found = true
				break
			}
		}
		if !found || (u.Outcome != "assessed" && u.Outcome != "partial" && u.Outcome != "blocked" && u.Outcome != "not_checked") || (u.Outcome != "assessed" && u.Reason == "") {
			return domain.ErrInvalidTarget
		}
		stored = append(stored, u)
	}
	t.s.Query.Assessments[a.VersionID] = append(t.s.Query.Assessments[a.VersionID], a)
	t.s.Query.AssessmentUnits[a.ID] = stored
	return nil
}

func (t *memoryTx) ClearAssessmentTriggers(a domain.Assessment) error {
	at, err := time.Parse(time.RFC3339Nano, a.AssessedAt)
	if err != nil {
		return domain.ErrContentIntegrity
	}
	cutoff := at.UTC().Format("2006-01-02T15:04:05.000000000")
	aUnits := t.s.Query.AssessmentUnits[a.ID]
	for _, g := range t.s.Source.ReassessmentTriggers {
		if g.VersionID != a.VersionID || g.TargetSetID != a.TargetSetID || assessmentInstantKey(g.CreatedAt) > cutoff {
			continue
		}
		if t.s.Source.TriggerResolutions[g.ID] != "" {
			continue
		}
		for _, u := range aUnits {
			if u.Outcome != "assessed" {
				continue
			}
			matched := u.Kind == "version" ||
				(u.Kind == "page" && (g.AnchorKind == "page" || g.AnchorKind == "region") && g.PagePath == u.PagePath) ||
				(u.Kind == "region" && g.AnchorKind == "region" && g.PagePath == u.PagePath && g.RegionID == u.RegionID)
			if matched {
				t.s.Source.TriggerResolutions[g.ID] = a.ID
				break
			}
		}
	}
	sets, err := t.CoverageSetsByVersion(a.VersionID, a.TargetSetID)
	if err != nil {
		return err
	}
	for _, set := range sets {
		var scope struct {
			Kind string `json:"kind"`
		}
		if json.Unmarshal(set.ScopeJSON, &scope) != nil {
			return domain.ErrContentIntegrity
		}
		if scope.Kind != "version" {
			continue
		}
		units, err := app.AllRequiredUnits(t, set.ID)
		if err != nil {
			return err
		}
		complete := len(units) > 0
		for _, r := range units {
			u, ok, err := t.LatestAssessmentUnit(a.VersionID, a.TargetSetID, r)
			if err != nil {
				return err
			}
			if !ok || u.Outcome != "assessed" {
				complete = false
				break
			}
		}
		if complete {
			for _, g := range t.s.Source.ReassessmentTriggers {
				if g.VersionID == a.VersionID && g.TargetSetID == a.TargetSetID && g.AnchorKind == "version" && assessmentInstantKey(g.CreatedAt) <= cutoff {
					if t.s.Source.TriggerResolutions[g.ID] == "" {
						t.s.Source.TriggerResolutions[g.ID] = a.ID
					}
				}
			}
			return nil
		}
	}
	return nil
}

func (t *memoryTx) CoverageSetsByVersionAfter(version, afterID string, limit int) ([]domain.CoverageSet, error) {
	capLimit := clampBatch(limit)
	type orderedSet struct {
		set   domain.CoverageSet
		rowID int64
	}
	all := []orderedSet{}
	for _, c := range t.s.Query.CoverageSets {
		if c.VersionID != version || c.TargetSetID == "" {
			continue
		}
		all = append(all, orderedSet{set: c, rowID: t.s.Query.CoverageSetOrder[c.ID]})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].set.TargetSetID != all[j].set.TargetSetID {
			return all[i].set.TargetSetID < all[j].set.TargetSetID
		}
		if all[i].rowID != all[j].rowID {
			return all[i].rowID < all[j].rowID
		}
		return all[i].set.ID < all[j].set.ID
	})
	var anchorTarget string
	var anchorRowID int64
	hasAnchor := false
	if afterID != "" {
		if anchor, ok := t.s.Query.CoverageSets[afterID]; ok && anchor.VersionID == version && anchor.TargetSetID != "" {
			anchorTarget = anchor.TargetSetID
			anchorRowID = t.s.Query.CoverageSetOrder[afterID]
			hasAnchor = true
		}
	}
	out := make([]domain.CoverageSet, 0, capLimit)
	for _, item := range all {
		if hasAnchor {
			if item.set.TargetSetID < anchorTarget || (item.set.TargetSetID == anchorTarget && item.rowID <= anchorRowID) {
				continue
			}
		}
		out = append(out, item.set)
		if len(out) >= capLimit {
			break
		}
	}
	return out, nil
}

func (t *memoryTx) AssessmentsByVersion(version, afterTime, afterID string, limit int) ([]domain.Assessment, error) {
	afterKey := ""
	if afterTime != "" {
		at, err := time.Parse(time.RFC3339Nano, afterTime)
		if err != nil {
			return nil, domain.ErrInvalidTarget
		}
		afterKey = at.UTC().Format("2006-01-02T15:04:05.000000000")
	}
	type row struct {
		key string
		a   domain.Assessment
	}
	rows := []row{}
	for _, a := range t.s.Query.Assessments[version] {
		k := assessmentInstantKey(a.AssessedAt)
		if afterKey != "" || afterID != "" {
			if k < afterKey || (k == afterKey && a.ID <= afterID) {
				continue
			}
		}
		rows = append(rows, row{key: k, a: a})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].key != rows[j].key {
			return rows[i].key < rows[j].key
		}
		return rows[i].a.ID < rows[j].a.ID
	})
	if limit >= 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	out := make([]domain.Assessment, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.a)
	}
	return out, nil
}

func (t *memoryTx) LatestAssessmentUnit(version, target string, r domain.RequiredUnit) (domain.AssessmentUnit, bool, error) {
	var best domain.AssessmentUnit
	var bestKey, bestID string
	found := false
	for _, a := range t.s.Query.Assessments[version] {
		if a.TargetSetID != target {
			continue
		}
		aKey := assessmentInstantKey(a.AssessedAt)
		for _, u := range t.s.Query.AssessmentUnits[a.ID] {
			if u.TargetSetID != target || u.Kind != r.Kind || u.PagePath != r.PagePath || u.RegionID != r.RegionID {
				continue
			}
			inRequired := false
			for _, req := range t.s.Query.RequiredUnits[u.CoverageSetID] {
				if req.Kind == u.Kind && req.PagePath == u.PagePath && req.RegionID == u.RegionID {
					inRequired = true
					break
				}
			}
			if !inRequired {
				continue
			}
			if !found || aKey > bestKey || (aKey == bestKey && a.ID > bestID) {
				u.AssessedAt = a.AssessedAt
				best = u
				bestKey = aKey
				bestID = a.ID
				found = true
			}
		}
	}
	return best, found, nil
}

func (t *memoryTx) PutDerivedWork(w domain.DerivedWork) error {
	t.s.Query.DerivedWorks[w.JobID] = w
	return nil
}

func (t *memoryTx) DerivedWork(jobID string) (domain.DerivedWork, error) {
	w, ok := t.s.Query.DerivedWorks[jobID]
	if !ok {
		return domain.DerivedWork{}, domain.ErrNotFound
	}
	return w, nil
}

func (t *memoryTx) ActiveDerivedWorkJob(versionID, workKind string) (domain.Job, bool, error) {
	for _, w := range t.s.Query.DerivedWorks {
		if w.VersionID != versionID || w.WorkKind != workKind {
			continue
		}
		j, ok := t.s.Ops.Jobs[w.JobID]
		if ok && (j.State == "queued" || j.State == "running" || j.State == "canceling") {
			return j, true, nil
		}
	}
	return domain.Job{}, false, nil
}

func (t *memoryTx) QueryProjects(scope domain.CredentialScope, afterUpdated, afterID string, limit int) ([]domain.QueryProject, error) {
	owner := scope.Kind == "owner"
	projectRead := false
	for _, a := range scope.Actions {
		if a == "project.read" {
			projectRead = true
		}
	}
	allowedProj := map[string]bool{}
	for _, id := range scope.ProjectIDs {
		allowedProj[id] = true
	}
	out := []domain.QueryProject{}
	for id, p := range t.s.Query.Projects {
		if !owner && !(projectRead && allowedProj[id]) {
			continue
		}
		upd := t.s.Query.ProjectUpdated[id]
		if upd < afterUpdated || (upd == afterUpdated && id <= afterID) {
			continue
		}
		out = append(out, domain.QueryProject{Project: p, UpdatedAt: upd})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt == out[j].UpdatedAt {
			return out[i].ID < out[j].ID
		}
		return out[i].UpdatedAt < out[j].UpdatedAt
	})
	max := clampBatch(limit)
	if len(out) > max {
		out = out[:max]
	}
	return out, nil
}
