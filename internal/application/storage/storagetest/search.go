package storagetest

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"haeryong.local/haeryong/internal/domain"
)

// SearchMemory holds in-memory search indexes, units, and chunks for CLI/HTTP integration tests.
type SearchMemory struct {
	Indexes     map[string]domain.SearchIndex
	Units       map[int64]domain.SearchUnit
	Chunks      map[int64]domain.SearchChunk
	NextUnitID  int64
	NextChunkID int64
	Generation  int64
}

func newSearchMemory() SearchMemory {
	return SearchMemory{
		Indexes: map[string]domain.SearchIndex{},
		Units:   map[int64]domain.SearchUnit{},
		Chunks:  map[int64]domain.SearchChunk{},
	}
}

func (m *SearchMemory) clone() SearchMemory {
	return SearchMemory{
		Indexes:     maps.Clone(m.Indexes),
		Units:       maps.Clone(m.Units),
		Chunks:      maps.Clone(m.Chunks),
		NextUnitID:  m.NextUnitID,
		NextChunkID: m.NextChunkID,
		Generation:  m.Generation,
	}
}

func (t *memoryTx) EnqueueSearch(versionID string, extractorRevision int64) (string, error) {
	v, ok := t.s.Query.Versions[versionID]
	if !ok {
		return "", domain.ErrNotFound
	}
	if cur, exists := t.s.Search.Indexes[versionID]; exists && cur.JobID != "" {
		return cur.JobID, nil
	}
	d, ok := t.s.Query.Documents[v.DocumentID]
	if !ok {
		return "", domain.ErrNotFound
	}
	p, ok := t.s.Query.Projects[d.ProjectID]
	if !ok {
		return "", domain.ErrNotFound
	}
	if d.Lifecycle == "trash" || d.Lifecycle == "purged" || p.Lifecycle == "trash" || p.Lifecycle == "purged" {
		return "", nil
	}
	jobID := NewUUID()
	captured := domain.SearchMaintenanceScope{
		Actor:             "system",
		LibraryID:         t.s.Auth.Library.ID,
		ProjectID:         d.ProjectID,
		DocumentID:        d.ID,
		VersionID:         v.ID,
		ContentSetID:      v.ContentSetID,
		PayloadSHA:        v.PayloadSHA,
		ManifestSHA:       v.ManifestSHA,
		ExtractorRevision: extractorRevision,
	}
	scope, _ := json.Marshal(captured)
	if err := t.CreateJob(domain.Job{ID: jobID, Kind: "derived_index", Scope: scope, ConfigRevision: t.s.Config.Current.Revision, Permissions: map[string]int64{d.ProjectID: p.PermissionsRevision}}); err != nil {
		return "", err
	}
	old := t.s.Search.Indexes[versionID]
	rev := old.Revision + 1
	t.s.Search.Indexes[versionID] = domain.SearchIndex{
		VersionID:         versionID,
		State:             "pending",
		JobID:             jobID,
		ExtractorRevision: extractorRevision,
		Revision:          rev,
	}
	t.s.Search.Generation++
	if err := t.AppendEvent("version", versionID, "search.index_updated", rev, nil); err != nil {
		return "", err
	}
	return jobID, nil
}

func (t *memoryTx) SearchIndex(versionID string) (domain.SearchIndex, error) {
	idx, ok := t.s.Search.Indexes[versionID]
	if !ok {
		return domain.SearchIndex{}, domain.ErrNotFound
	}
	return idx, nil
}

func (t *memoryTx) PutSearchIndex(idx domain.SearchIndex) error {
	if idx.VersionID == "" {
		return domain.ErrInvalidTarget
	}
	if idx.Revision <= 0 {
		idx.Revision = 1
	}
	t.s.Search.Indexes[idx.VersionID] = idx
	t.s.Search.Generation++
	return nil
}

func (t *memoryTx) PutSearchUnit(u domain.SearchUnit) (int64, error) {
	if u.ID == 0 {
		t.s.Search.NextUnitID++
		u.ID = t.s.Search.NextUnitID
	} else if u.ID > t.s.Search.NextUnitID {
		t.s.Search.NextUnitID = u.ID
	}
	t.s.Search.Units[u.ID] = u
	t.s.Search.Generation++
	return u.ID, nil
}

func (t *memoryTx) SearchUnit(id int64) (domain.SearchUnit, error) {
	u, ok := t.s.Search.Units[id]
	if !ok {
		return domain.SearchUnit{}, domain.ErrNotFound
	}
	return u, nil
}

func (t *memoryTx) PutSearchChunk(c domain.SearchChunk) error {
	if c.ID == 0 {
		t.s.Search.NextChunkID++
		c.ID = t.s.Search.NextChunkID
	} else if c.ID > t.s.Search.NextChunkID {
		t.s.Search.NextChunkID = c.ID
	}
	t.s.Search.Chunks[c.ID] = c
	t.s.Search.Generation++
	return nil
}

func (t *memoryTx) SearchHighWater() (int64, error) {
	var maxID int64
	for id := range t.s.Search.Chunks {
		if id > maxID {
			maxID = id
		}
	}
	return maxID, nil
}

func (t *memoryTx) SearchReadStamp(o domain.SearchSelection) (string, error) {
	return fmt.Sprintf("%d:%d:%d", t.s.Search.Generation, len(t.s.Query.Versions), t.s.Config.Current.Revision), nil
}

func (t *memoryTx) SearchAuthorityStamp(record domain.Session) (string, error) {
	cfgRev := t.s.Config.Current.Revision
	lib := t.s.Auth.Library
	switch {
	case record.Cockpit:
		return fmt.Sprintf("cockpit:%s:%s:%s:%d", t.s.Auth.OwnerID, lib.ID, lib.AuthEpoch, cfgRev), nil
	case record.Scope.Kind == "owner":
		s, ok := t.s.Auth.Sessions[record.ID]
		if !ok {
			return "", domain.ErrNotFound
		}
		return fmt.Sprintf("owner:%v:%s:%s:%s:%s:%s:%s:%s:%s:%d", s.Revoked, s.AuthEpoch, s.PrincipalID, s.LibraryID, s.TokenHash, s.CreatedAt, lib.AuthEpoch, lib.ID, t.s.Auth.OwnerID, cfgRev), nil
	default:
		c, ok := t.s.Auth.ScopedCredentials[record.ID]
		if !ok {
			return "", domain.ErrNotFound
		}
		p, ok := t.s.Auth.WorkflowPrincipals[c.PrincipalID]
		if !ok {
			return "", domain.ErrNotFound
		}
		exp := ""
		if c.ExpiresAt != nil {
			exp = c.ExpiresAt.UTC().String()
		}
		permKeys := make([]string, 0, len(c.Permissions))
		for k := range c.Permissions {
			permKeys = append(permKeys, k)
		}
		sort.Strings(permKeys)
		var perms strings.Builder
		for _, k := range permKeys {
			projRev := int64(0)
			if proj, ok := t.s.Query.Projects[k]; ok {
				projRev = proj.PermissionsRevision
			}
			fmt.Fprintf(&perms, "%s=%d/%d;", k, c.Permissions[k], projRev)
		}
		return fmt.Sprintf("scoped:%d:%v:%s:%s:%s:%d:%v:%v:%d:%s", c.Revision, c.Revoked, c.AuthEpoch, exp, lib.AuthEpoch, p.Revision, p.Active, p.Scope.Actions, cfgRev, perms.String()), nil
	}
}

func (t *memoryTx) searchVersionEligible(o domain.SearchSelection, v domain.Version, d domain.Document) bool {
	if v.Sequence <= 0 || d.Lifecycle == "trash" || d.Lifecycle == "purged" {
		return false
	}
	if o.Scope.Kind != "owner" {
		if !slices.Contains(o.Scope.Actions, "version.read") {
			return false
		}
		if !slices.Contains(o.Scope.ProjectIDs, d.ProjectID) {
			return false
		}
		if o.VersionSet != nil {
			if !o.VersionSet[v.ID] {
				return false
			}
		} else if !slices.Contains(o.Scope.VersionIDs, v.ID) {
			return false
		}
	}
	if o.Project != "" && o.Project != d.ProjectID {
		return false
	}
	if o.Lifecycle != "all" && o.Lifecycle != d.Lifecycle {
		return false
	}
	if o.Versions != "all" && d.LatestVersionID != v.ID {
		return false
	}
	return domain.MatchesPurposeFilter(o.Purpose, v.DocumentPurpose)
}

func (t *memoryTx) SearchCorpus(o domain.SearchSelection) ([]domain.SearchVersionState, error) {
	page, err := t.SearchSnapshotSlice(o, "versions", 0)
	return page.Versions, err
}

func (t *memoryTx) SearchSnapshotSlice(o domain.SearchSelection, stage string, after int64) (domain.SearchSnapshotSlice, error) {
	var out domain.SearchSnapshotSlice
	switch stage {
	case "versions":
		ids := make([]string, 0, len(t.s.Query.Versions))
		for id := range t.s.Query.Versions {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for i, id := range ids {
			row := int64(i + 1)
			if row <= after {
				continue
			}
			out.Examined++
			out.After = row
			v := t.s.Query.Versions[id]
			d, ok := t.s.Query.Documents[v.DocumentID]
			if !ok {
				continue
			}
			if _, ok := t.s.Query.Projects[d.ProjectID]; !ok {
				continue
			}
			if !t.searchVersionEligible(o, v, d) {
				continue
			}
			idx := t.s.Search.Indexes[v.ID]
			if idx.State == "" {
				idx.State = "pending"
			}
			out.Versions = append(out.Versions, domain.SearchVersionState{
				ID:                  v.ID,
				ContentSetID:        v.ContentSetID,
				ProjectID:           d.ProjectID,
				DocumentID:          v.DocumentID,
				Title:               v.Title,
				Lifecycle:           d.Lifecycle,
				PayloadSHA:          v.PayloadSHA,
				ManifestSHA:         v.ManifestSHA,
				Sequence:            v.Sequence,
				IndexState:          idx.State,
				Reason:              idx.Reason,
				IndexRevision:       idx.Revision,
				ExtractorRevision:   idx.ExtractorRevision,
				DiscoveryComplete:   idx.DiscoveryComplete,
				SnapshotRow:         row,
				DocumentPurpose:     v.DocumentPurpose,
				ProjectNameSnapshot: v.ProjectNameSnapshot,
			})
			if out.Examined >= domain.SearchSliceRows {
				break
			}
		}
	case "pages":
		type pageRow struct{ v, p string }
		all := make([]pageRow, 0)
		for vid, pm := range t.s.Query.Pages {
			for path := range pm {
				all = append(all, pageRow{vid, path})
			}
		}
		sort.Slice(all, func(i, j int) bool {
			if all[i].v != all[j].v {
				return all[i].v < all[j].v
			}
			return all[i].p < all[j].p
		})
		for i, pr := range all {
			row := int64(i + 1)
			if row <= after {
				continue
			}
			out.Examined++
			out.After = row
			out.Pages = append(out.Pages, domain.SearchSnapshotPage{VersionID: pr.v, Path: pr.p})
			if out.Examined >= domain.SearchSliceRows {
				break
			}
		}
	case "entries":
		type entryRow struct{ cs, p string }
		all := make([]entryRow, 0)
		for cs, em := range t.s.Imports.Entries {
			for path := range em {
				all = append(all, entryRow{cs, path})
			}
		}
		sort.Slice(all, func(i, j int) bool {
			if all[i].cs != all[j].cs {
				return all[i].cs < all[j].cs
			}
			return all[i].p < all[j].p
		})
		for i, er := range all {
			row := int64(i + 1)
			if row <= after {
				continue
			}
			out.Examined++
			out.After = row
			out.Entries = append(out.Entries, domain.SearchSnapshotEntry{ContentSetID: er.cs, Path: er.p})
			if out.Examined >= domain.SearchSliceRows {
				break
			}
		}
	case "units":
		ids := make([]int64, 0, len(t.s.Search.Units))
		for id := range t.s.Search.Units {
			if id > after {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		for _, id := range ids {
			out.Examined++
			out.After = id
			u := t.s.Search.Units[id]
			out.Units = append(out.Units, domain.SearchSnapshotUnit{
				Unit:            u,
				ReadState:       u.State,
				ReadBodyState:   u.BodyState,
				ReadAnchorState: u.AnchorState,
			})
			if out.Examined >= domain.SearchSliceRows {
				break
			}
		}
	case "chunks":
		ids := make([]int64, 0, len(t.s.Search.Chunks))
		for id := range t.s.Search.Chunks {
			if id > after {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		for _, id := range ids {
			out.Examined++
			out.After = id
			c := t.s.Search.Chunks[id]
			if c.Part != "metadata" {
				c.Title, c.Path, c.Terms, c.Body, c.DisplayBody = "", "", "", "", ""
			}
			out.Chunks = append(out.Chunks, c)
			if out.Examined >= domain.SearchSliceRows {
				break
			}
		}
	default:
		return out, domain.ErrUnsupportedDerivedData
	}
	return out, nil
}

func (t *memoryTx) SearchCandidates(o domain.SearchSelection, literal string, afterID, through int64) (domain.SearchSlice, error) {
	var out domain.SearchSlice
	ids := make([]int64, 0, len(t.s.Search.Chunks))
	for id := range t.s.Search.Chunks {
		if id > afterID && id <= through {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	if len(ids) > domain.SearchSliceRows {
		ids = ids[:domain.SearchSliceRows]
	}
	out.Examined = len(ids)
	if len(ids) == 0 {
		return out, nil
	}
	out.After = ids[len(ids)-1]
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
		if !ok || !t.searchVersionEligible(o, v, d) {
			continue
		}
		if !strings.Contains(c.Title, literal) && !strings.Contains(c.Path, literal) && !strings.Contains(c.Terms, literal) && !strings.Contains(c.Body, literal) && !strings.Contains(c.DisplayBody, literal) {
			continue
		}
		var meta json.RawMessage
		if c.Part == "metadata" && u.Kind == "page" {
			if p, ok := t.s.Query.Pages[u.VersionID][u.PagePath]; ok {
				meta = p.Metadata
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
