package storagetest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// ImportMemory holds in-memory uploads, upload entries/ranges, content sets,
// entries, import intents, metadata indexes, authoring works, and drafts.
type ImportMemory struct {
	Uploads           map[string]domain.Upload
	UploadEntries     map[string]map[string]domain.UploadEntry   // uploadID -> path -> entry
	UploadRanges      map[string]map[string][]domain.UploadRange // uploadID -> path -> ranges
	ContentSets       map[string]contentSetState
	Entries           map[string]map[string]domain.Entry // contentSetID -> path -> entry
	ImportIntents     map[string]domain.ImportIntent
	MetadataIndexes   map[string]domain.MetadataIndex
	ImportMetadata    map[string]map[string]map[string][]byte // indexOrJobID -> kind -> itemID -> value
	AuthoringStaging  map[string]string                       // contentSetID -> workID
	AuthoringWorks    map[string]domain.AuthoringWork
	AuthoringOps      map[string]string // principal\x00op -> workID
	LocalDraftIntents map[string]domain.LocalDraftIntent
	Drafts            map[string]domain.Draft
	DraftHistory      map[string][]domain.Draft
	GenerationIntents map[string]domain.GenerationIntent
	GenerationLinks   map[string]domain.GenerationLink
}

type contentSetState struct {
	PayloadSHA string
	Sealed     bool
}

func newImportMemory() ImportMemory {
	return ImportMemory{
		Uploads:           map[string]domain.Upload{},
		UploadEntries:     map[string]map[string]domain.UploadEntry{},
		UploadRanges:      map[string]map[string][]domain.UploadRange{},
		ContentSets:       map[string]contentSetState{},
		Entries:           map[string]map[string]domain.Entry{},
		ImportIntents:     map[string]domain.ImportIntent{},
		MetadataIndexes:   map[string]domain.MetadataIndex{},
		ImportMetadata:    map[string]map[string]map[string][]byte{},
		AuthoringStaging:  map[string]string{},
		AuthoringWorks:    map[string]domain.AuthoringWork{},
		AuthoringOps:      map[string]string{},
		LocalDraftIntents: map[string]domain.LocalDraftIntent{},
		Drafts:            map[string]domain.Draft{},
		DraftHistory:      map[string][]domain.Draft{},
		GenerationIntents: map[string]domain.GenerationIntent{},
		GenerationLinks:   map[string]domain.GenerationLink{},
	}
}

func (m *ImportMemory) clone() ImportMemory {
	out := ImportMemory{
		Uploads:           maps.Clone(m.Uploads),
		UploadEntries:     make(map[string]map[string]domain.UploadEntry, len(m.UploadEntries)),
		UploadRanges:      make(map[string]map[string][]domain.UploadRange, len(m.UploadRanges)),
		ContentSets:       maps.Clone(m.ContentSets),
		Entries:           make(map[string]map[string]domain.Entry, len(m.Entries)),
		ImportIntents:     maps.Clone(m.ImportIntents),
		MetadataIndexes:   maps.Clone(m.MetadataIndexes),
		ImportMetadata:    make(map[string]map[string]map[string][]byte, len(m.ImportMetadata)),
		AuthoringStaging:  maps.Clone(m.AuthoringStaging),
		AuthoringWorks:    maps.Clone(m.AuthoringWorks),
		AuthoringOps:      maps.Clone(m.AuthoringOps),
		LocalDraftIntents: maps.Clone(m.LocalDraftIntents),
		Drafts:            maps.Clone(m.Drafts),
		DraftHistory:      make(map[string][]domain.Draft, len(m.DraftHistory)),
		GenerationIntents: maps.Clone(m.GenerationIntents),
		GenerationLinks:   maps.Clone(m.GenerationLinks),
	}
	for k, v := range m.UploadEntries {
		out.UploadEntries[k] = maps.Clone(v)
	}
	for k, v := range m.UploadRanges {
		cp := make(map[string][]domain.UploadRange, len(v))
		for p, rs := range v {
			cp[p] = append([]domain.UploadRange(nil), rs...)
		}
		out.UploadRanges[k] = cp
	}
	for k, v := range m.Entries {
		out.Entries[k] = maps.Clone(v)
	}
	for k, byKind := range m.ImportMetadata {
		cpKind := make(map[string]map[string][]byte, len(byKind))
		for kind, items := range byKind {
			cpItems := make(map[string][]byte, len(items))
			for itemID, val := range items {
				cpItems[itemID] = append([]byte(nil), val...)
			}
			cpKind[kind] = cpItems
		}
		out.ImportMetadata[k] = cpKind
	}
	for k, v := range m.DraftHistory {
		out.DraftHistory[k] = append([]domain.Draft(nil), v...)
	}
	return out
}

func isValidSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func (t *memoryTx) Upload(id string) (domain.Upload, error) {
	u, ok := t.s.Imports.Uploads[id]
	if !ok {
		return domain.Upload{}, domain.ErrNotFound
	}
	return u, nil
}

func (t *memoryTx) CreateUpload(u domain.Upload) error {
	if u.State != "" && u.State != "open" {
		return domain.ErrTransition
	}
	if u.SealJobID != "" || u.ContentSetID != "" {
		return domain.ErrTransition
	}
	if len(u.Target) == 0 || u.PrincipalID == "" {
		return errors.New("upload principal and exact purpose/target required")
	}
	normalizedTarget, err := storage.NormalizeTarget(u.Purpose, u.Target)
	if err != nil {
		return err
	}
	switch u.Purpose {
	case "result", "context", "body", "metadata":
	default:
		return errors.New("invalid upload purpose")
	}
	u.State = "open"
	u.Target = normalizedTarget
	if u.Checkpoint.AcceptedBytes == "" {
		u.Checkpoint.AcceptedBytes = "0"
	}
	t.s.Imports.Uploads[u.ID] = u
	return nil
}

func (t *memoryTx) Uploads(after, state string, unadopted bool, limit int) ([]domain.Upload, error) {
	return t.AuthorizedUploads("", after, state, unadopted, limit, domain.CredentialScope{Kind: "owner"})
}

func (t *memoryTx) AuthorizedUploads(principal, after, state string, unadopted bool, limit int, scope domain.CredentialScope) ([]domain.Upload, error) {
	adoptedUploads := map[string]bool{}
	if unadopted {
		for jobID, intent := range t.s.Imports.ImportIntents {
			if j, ok := t.s.Ops.Jobs[jobID]; ok && j.State == "completed" {
				adoptedUploads[intent.UploadID] = true
			}
		}
	}
	ids := make([]string, 0, len(t.s.Imports.Uploads))
	for id, u := range t.s.Imports.Uploads {
		if principal != "" && u.PrincipalID != principal {
			continue
		}
		if id <= after {
			continue
		}
		if state == "" {
			if u.State == "abandoned" {
				continue
			}
		} else if u.State != state {
			continue
		}
		if unadopted && adoptedUploads[id] {
			continue
		}
		if scope.Kind != "owner" {
			var tgt map[string]any
			_ = json.Unmarshal(u.Target, &tgt)
			action := ""
			switch u.Purpose {
			case "result":
				if tgt["draft_id"] != nil {
					action = "draft.write"
				} else {
					action = "import.publish"
				}
			case "metadata":
				if tgt["action"] == "draft_replace" {
					action = "draft.write"
				} else if tgt["action"] == "import" {
					action = "import.publish"
				}
			case "context":
				action = "context.write"
			case "body":
				if tgt["action"] == "generation" {
					action = "generation.request"
				}
			}
			if !slices.Contains(scope.Actions, action) {
				continue
			}
			if pid, ok := tgt["project_id"].(string); ok && pid != "" && !slices.Contains(scope.ProjectIDs, pid) {
				continue
			}
			if did, ok := tgt["draft_id"].(string); ok && did != "" && !slices.Contains(scope.DraftIDs, did) {
				continue
			}
			if vid, ok := tgt["version_id"].(string); ok && vid != "" && !slices.Contains(scope.VersionIDs, vid) {
				continue
			}
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	max := clampBatch(limit)
	if len(ids) > max {
		ids = ids[:max]
	}
	out := make([]domain.Upload, 0, len(ids))
	for _, id := range ids {
		out = append(out, t.s.Imports.Uploads[id])
	}
	return out, nil
}

func (t *memoryTx) UploadEntries(id, after string, limit int) ([]domain.UploadEntry, error) {
	entries := t.s.Imports.UploadEntries[id]
	paths := make([]string, 0, len(entries))
	for p := range entries {
		if p > after {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	max := clampBatch(limit)
	if len(paths) > max {
		paths = paths[:max]
	}
	out := make([]domain.UploadEntry, 0, len(paths))
	for _, p := range paths {
		e := entries[p]
		var total int64
		for _, r := range t.s.Imports.UploadRanges[id][p] {
			total += r.Size
		}
		e.Size = total
		out = append(out, e)
	}
	return out, nil
}

func (t *memoryTx) PutUploadEntry(e domain.UploadEntry) error {
	if t.s.Imports.UploadEntries[e.UploadID] == nil {
		t.s.Imports.UploadEntries[e.UploadID] = map[string]domain.UploadEntry{}
	}
	entries := t.s.Imports.UploadEntries[e.UploadID]
	if existing, ok := entries[e.Path]; ok {
		if existing.Kind != e.Kind || existing.LinkText != e.LinkText || (existing.ExpectedSize != nil && e.ExpectedSize != nil && *existing.ExpectedSize != *e.ExpectedSize) {
			return domain.ErrConflict
		}
		if (existing.Final || !e.Final) && (existing.ExpectedSize != nil || e.ExpectedSize == nil) {
			return nil
		}
		if existing.Final && !e.Final {
			return nil
		}
		if existing.ExpectedSize == nil && e.ExpectedSize != nil {
			v := *e.ExpectedSize
			existing.ExpectedSize = &v
		}
		if e.Final {
			existing.Final = true
		}
		entries[e.Path] = existing
		u := t.s.Imports.Uploads[e.UploadID]
		u.Checkpoint.Generation++
		t.s.Imports.Uploads[e.UploadID] = u
		return nil
	}
	for p, other := range entries {
		if (e.Kind != "directory" && strings.HasPrefix(p, e.Path+"/")) || (other.Kind != "directory" && strings.HasPrefix(e.Path, p+"/")) {
			return domain.ErrConflict
		}
	}
	if e.ExpectedSize != nil {
		v := *e.ExpectedSize
		e.ExpectedSize = &v
	}
	entries[e.Path] = e
	u := t.s.Imports.Uploads[e.UploadID]
	u.Checkpoint.Generation++
	t.s.Imports.Uploads[e.UploadID] = u
	return nil
}

func (t *memoryTx) RecordRange(r domain.UploadRange, expectedGeneration int64, inventory string) (domain.Checkpoint, error) {
	u, err := t.Upload(r.UploadID)
	if err != nil {
		return u.Checkpoint, err
	}
	if u.State != "open" || u.Checkpoint.Complete {
		return u.Checkpoint, domain.ErrTransition
	}
	if r.Offset < 0 || r.Size < 0 || r.Size > math.MaxInt64-r.Offset || !isValidSHA256(inventory) {
		return u.Checkpoint, errors.New("invalid physical file range/digest")
	}
	if t.s.Imports.UploadRanges[r.UploadID] == nil {
		t.s.Imports.UploadRanges[r.UploadID] = map[string][]domain.UploadRange{}
	}
	existing := t.s.Imports.UploadRanges[r.UploadID][r.Path]
	for _, er := range existing {
		if er.Offset == r.Offset {
			if er.Size != r.Size || er.Hash != r.Hash {
				return u.Checkpoint, domain.ErrConflict
			}
			return u.Checkpoint, nil
		}
		if er.Offset < r.Offset+r.Size && er.Offset+er.Size > r.Offset {
			return u.Checkpoint, domain.ErrConflict
		}
	}
	if u.Checkpoint.Generation != expectedGeneration {
		return u.Checkpoint, domain.ErrPrecondition
	}
	obj, err := t.Object(r.Hash)
	if err != nil {
		return u.Checkpoint, err
	}
	if obj.Size != r.Size {
		return u.Checkpoint, domain.ErrConflict
	}
	if err := t.AcquirePin(domain.Pin{ID: fmt.Sprintf("upload:%s:%s:%d", r.UploadID, r.Path, r.Offset), Kind: "upload", OwnerID: r.UploadID, Hash: r.Hash}); err != nil {
		return u.Checkpoint, err
	}
	t.s.Imports.UploadRanges[r.UploadID][r.Path] = append(existing, r)
	count, _ := new(big.Int).SetString(u.Checkpoint.AcceptedBytes, 10)
	if count == nil {
		count = big.NewInt(0)
	}
	count.Add(count, big.NewInt(r.Size))
	u.Checkpoint.Generation++
	u.Checkpoint.AcceptedBytes = count.String()
	u.Checkpoint.InventorySHA256 = inventory
	t.s.Imports.Uploads[r.UploadID] = u
	return u.Checkpoint, nil
}

func (t *memoryTx) Ranges(uploadID, path string, offset int64, limit int) ([]domain.UploadRange, error) {
	byPath := t.s.Imports.UploadRanges[uploadID]
	out := []domain.UploadRange{}
	for p, rs := range byPath {
		for _, r := range rs {
			if p > path || (p == path && r.Offset > offset) {
				out = append(out, r)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path == out[j].Path {
			return out[i].Offset < out[j].Offset
		}
		return out[i].Path < out[j].Path
	})
	max := clampBatch(limit)
	if len(out) > max {
		out = out[:max]
	}
	return out, nil
}

func (t *memoryTx) TransferDigest(id string) (string, error) {
	h := sha256.New()
	entries := t.s.Imports.UploadEntries[id]
	paths := make([]string, 0, len(entries))
	for p := range entries {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		e := entries[p]
		b, _ := json.Marshal([]any{e.Path, e.Kind, e.LinkText, e.ExpectedSize, e.Final})
		h.Write(b)
		h.Write([]byte{'\n'})
	}
	ranges := []domain.UploadRange{}
	for _, rs := range t.s.Imports.UploadRanges[id] {
		ranges = append(ranges, rs...)
	}
	sort.Slice(ranges, func(i, j int) bool {
		if ranges[i].Path == ranges[j].Path {
			return ranges[i].Offset < ranges[j].Offset
		}
		return ranges[i].Path < ranges[j].Path
	})
	for _, r := range ranges {
		b, _ := json.Marshal([]any{r.Path, r.Offset, r.Size, r.Hash})
		h.Write(b)
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (t *memoryTx) UploadComplete(id string) error {
	u, err := t.Upload(id)
	if err != nil {
		return err
	}
	entries := t.s.Imports.UploadEntries[id]
	for p, rs := range t.s.Imports.UploadRanges[id] {
		e, ok := entries[p]
		if !ok || e.Kind != "file" {
			return domain.ErrTransition
		}
		for _, r := range rs {
			if e.ExpectedSize != nil && r.Offset+r.Size > *e.ExpectedSize {
				return domain.ErrTransition
			}
		}
	}
	if u.InputMode != "directory" {
		e, ok := entries["_input"]
		if !ok || e.Kind != "file" {
			return domain.ErrTransition
		}
	}
	for p, e := range entries {
		if e.Kind != "file" {
			continue
		}
		var sum int64
		for _, r := range t.s.Imports.UploadRanges[id][p] {
			sum += r.Size
		}
		if !e.Final || e.ExpectedSize == nil || *e.ExpectedSize != sum {
			return domain.ErrTransition
		}
	}
	return nil
}

func (t *memoryTx) TouchUpload(id, at string) error {
	h, err := t.TransferDigest(id)
	if err != nil {
		return err
	}
	u, ok := t.s.Imports.Uploads[id]
	if !ok {
		return nil
	}
	if u.Checkpoint.InventorySHA256 != h {
		u.Checkpoint.InventorySHA256 = h
		u.UpdatedAt = at
		t.s.Imports.Uploads[id] = u
	}
	return nil
}

func (t *memoryTx) SetSealOperation(id, op string) error {
	u, ok := t.s.Imports.Uploads[id]
	if !ok {
		return nil
	}
	if u.SealOperationID == "" {
		u.SealOperationID = op
		t.s.Imports.Uploads[id] = u
	}
	return nil
}

func (t *memoryTx) CompleteCheckpoint(id string, expected int64, inventory string) (domain.Checkpoint, error) {
	u, err := t.Upload(id)
	if err != nil {
		return u.Checkpoint, err
	}
	if u.State != "open" {
		return u.Checkpoint, domain.ErrTransition
	}
	if u.Checkpoint.Generation != expected {
		return u.Checkpoint, domain.ErrPrecondition
	}
	if !isValidSHA256(inventory) {
		return u.Checkpoint, errors.New("invalid inventory digest")
	}
	if !u.Checkpoint.Complete {
		u.Checkpoint.Generation++
	}
	u.Checkpoint.Complete = true
	u.Checkpoint.InventorySHA256 = inventory
	t.s.Imports.Uploads[id] = u
	return u.Checkpoint, nil
}

func (t *memoryTx) CompleteUpload(id string, checkpoint domain.Checkpoint, jobID string) (domain.Response, error) {
	if err := storage.ValidateCheckpoint(checkpoint); err != nil {
		return domain.Response{}, err
	}
	u, err := t.Upload(id)
	if err != nil {
		return domain.Response{}, err
	}
	if !checkpoint.Complete || u.Checkpoint != checkpoint || u.State == "abandoned" {
		return domain.Response{}, domain.ErrTransition
	}
	if u.State == "sealed" {
		body, _ := json.Marshal(map[string]string{"upload_id": id, "content_set_id": u.ContentSetID})
		return domain.Response{Status: 200, Body: body}, nil
	}
	if u.State == "open" {
		if err := t.CreateJob(domain.Job{ID: jobID, Kind: "upload_seal", UploadID: id, ParentID: u.SealJobID}); err != nil {
			return domain.Response{}, err
		}
		u.State = "sealing"
		u.SealJobID = jobID
		u.Error = ""
		t.s.Imports.Uploads[id] = u
	}
	body, _ := json.Marshal(map[string]string{"upload_id": id, "job_id": u.SealJobID})
	return domain.Response{Status: 202, Body: body}, nil
}

func (t *memoryTx) FinishSeal(id string, generation int64, setID string) error {
	j, err := t.Job(id)
	if err != nil {
		return err
	}
	if j.Kind != "upload_seal" {
		return domain.ErrTransition
	}
	return t.FinishJob(id, generation, "", func(storage.WriteTx) error {
		u, err := t.Upload(j.UploadID)
		if err != nil {
			return err
		}
		if u.State != "sealing" || u.SealJobID != id {
			return domain.ErrStaleWorker
		}
		cs, ok := t.s.Imports.ContentSets[setID]
		if !ok {
			return domain.ErrNotFound
		}
		if !cs.Sealed {
			return domain.ErrTransition
		}
		u.State = "sealed"
		u.ContentSetID = setID
		t.s.Imports.Uploads[j.UploadID] = u
		return nil
	})
}

func (t *memoryTx) AbandonUpload(id string) error {
	u, err := t.Upload(id)
	if err != nil {
		return err
	}
	if u.State == "abandoned" {
		return nil
	}
	u.State = "abandoned"
	t.s.Imports.Uploads[id] = u
	if u.SealJobID != "" {
		j, err := t.CancelJob(u.SealJobID)
		if err != nil {
			return err
		}
		if !jobTerminal(j.State) {
			return nil
		}
	}
	return t.ReleaseOwnerPins("upload", id)
}

func (t *memoryTx) PutUploadObject(id, hash string) error {
	u, ok := t.s.Imports.Uploads[id]
	if !ok {
		return nil
	}
	u.ObjectHash = hash
	t.s.Imports.Uploads[id] = u
	return nil
}

func (t *memoryTx) AdoptUploadObject(id, purpose string, target []byte, ref domain.Reference, pin string) error {
	u, err := t.Upload(id)
	if err != nil {
		return err
	}
	if u.State != "sealed" || u.Purpose != purpose {
		return domain.ErrTransition
	}
	normalized, err := storage.NormalizeTarget(purpose, target)
	if err != nil {
		return err
	}
	if string(normalized) != string(u.Target) {
		return domain.ErrConflict
	}
	found := false
	for _, rs := range t.s.Imports.UploadRanges[id] {
		for _, r := range rs {
			if r.Hash == ref.Hash {
				found = true
				break
			}
		}
	}
	if !found && u.ContentSetID != "" {
		for _, e := range t.s.Imports.Entries[u.ContentSetID] {
			if e.Hash == ref.Hash {
				found = true
				break
			}
		}
	}
	if !found {
		return domain.ErrConflict
	}
	return t.Adopt(ref, pin)
}

func (t *memoryTx) uploadHashes(id string) map[string]bool {
	hashes := map[string]bool{}
	for _, rs := range t.s.Imports.UploadRanges[id] {
		for _, r := range rs {
			if r.Hash != "" {
				hashes[r.Hash] = true
			}
		}
	}
	if u, ok := t.s.Imports.Uploads[id]; ok {
		setID := u.ContentSetID
		if setID == "" {
			setID = u.SealJobID
		}
		if setID != "" {
			for _, e := range t.s.Imports.Entries[setID] {
				if e.Hash != "" {
					hashes[e.Hash] = true
				}
			}
		}
	}
	return hashes
}

func (t *memoryTx) uploadAllPins(id string) []domain.Pin {
	hashes := t.uploadHashes(id)
	publishedSets := map[string]bool{}
	for _, v := range t.s.Query.Versions {
		if v.Sequence > 0 {
			publishedSets[v.ContentSetID] = true
		}
	}
	pins := []domain.Pin{}
	for _, p := range t.s.Ops.Pins {
		if hashes[p.Hash] {
			pins = append(pins, p)
		}
	}
	for _, r := range t.s.Ops.ObjectRefs {
		if hashes[r.Hash] {
			kind := "adopted"
			if r.Kind == "content_set" && !publishedSets[r.ID] {
				kind = "staging"
			}
			pins = append(pins, domain.Pin{
				ID:      "reference:" + r.Kind + ":" + r.ID + ":" + r.Hash,
				Kind:    kind,
				OwnerID: r.ID,
				Hash:    r.Hash,
			})
		}
	}
	sort.Slice(pins, func(i, j int) bool { return pins[i].ID < pins[j].ID })
	return pins
}

func (t *memoryTx) UploadPins(id, after string, limit int) ([]domain.Pin, error) {
	all := t.uploadAllPins(id)
	out := []domain.Pin{}
	max := clampBatch(limit)
	for _, p := range all {
		if p.ID > after {
			out = append(out, p)
			if len(out) >= max {
				break
			}
		}
	}
	return out, nil
}

func (t *memoryTx) UploadStats(id string) (domain.UploadStats, error) {
	hashes := t.uploadHashes(id)
	var total int64
	for h := range hashes {
		if o, ok := t.s.Ops.Objects[h]; ok {
			total += o.Size
		}
	}
	out := domain.UploadStats{StagingBytes: strconv.FormatInt(total, 10)}
	for _, p := range t.uploadAllPins(id) {
		switch p.Kind {
		case "adopted":
			out.Adopted++
		case "job", "input", "upload_read":
			out.Active++
		case "backup", "recovery", "draft":
			out.Recovery++
		default:
			out.Staging++
		}
	}
	return out, nil
}

func (t *memoryTx) ReclaimAbandonedUpload(id string) error {
	u, err := t.Upload(id)
	if err != nil {
		return err
	}
	if u.State != "abandoned" {
		return nil
	}
	set := u.ContentSetID
	if set == "" {
		set = u.SealJobID
	}
	if set == "" {
		return nil
	}
	for _, v := range t.s.Query.Versions {
		if v.ContentSetID == set {
			return nil
		}
	}
	for jid, intent := range t.s.Imports.ImportIntents {
		if intent.ContentSetID == set {
			if j, ok := t.s.Ops.Jobs[jid]; ok && j.State != "failed" && j.State != "cancelled" {
				return nil
			}
		}
	}
	if j, ok := t.s.Ops.Jobs[u.SealJobID]; ok && !jobTerminal(j.State) {
		return nil
	}
	if t.generationSetOwners(set) > 0 {
		return nil
	}
	delete(t.s.Imports.Entries, set)
	for k, r := range t.s.Ops.ObjectRefs {
		if r.Kind == "content_set" && r.ID == set {
			delete(t.s.Ops.ObjectRefs, k)
		}
	}
	return nil
}

func (t *memoryTx) CreateContentSet(id, payloadSHA string) error {
	t.s.Imports.ContentSets[id] = contentSetState{PayloadSHA: payloadSHA, Sealed: false}
	return nil
}

func (t *memoryTx) ContentSet(id string) (string, bool, error) {
	cs, ok := t.s.Imports.ContentSets[id]
	if !ok {
		return "", false, domain.ErrNotFound
	}
	return cs.PayloadSHA, cs.Sealed, nil
}

func (t *memoryTx) SealContentSet(id string) error {
	cs, ok := t.s.Imports.ContentSets[id]
	if !ok {
		return domain.ErrNotFound
	}
	for _, e := range t.s.Imports.Entries[id] {
		if e.Kind == "file" {
			o, ok := t.s.Ops.Objects[e.Hash]
			if !ok || o.State != "ready" {
				return domain.ErrDeleting
			}
		}
	}
	cs.Sealed = true
	t.s.Imports.ContentSets[id] = cs
	return nil
}

func (t *memoryTx) SealContentSetDigest(id, hash string) error {
	if !isValidSHA256(hash) {
		return domain.ErrConflict
	}
	cs, ok := t.s.Imports.ContentSets[id]
	if !ok {
		return domain.ErrNotFound
	}
	if !cs.Sealed {
		cs.PayloadSHA = hash
		t.s.Imports.ContentSets[id] = cs
	}
	return t.SealContentSet(id)
}

func (t *memoryTx) PutEntry(e domain.Entry) error {
	if t.s.Imports.Entries[e.ContentSetID] == nil {
		t.s.Imports.Entries[e.ContentSetID] = map[string]domain.Entry{}
	}
	t.s.Imports.Entries[e.ContentSetID][e.Path] = e
	return nil
}

func (t *memoryTx) StageEntry(e domain.Entry) error {
	if existing, ok := t.s.Imports.Entries[e.ContentSetID][e.Path]; ok {
		if existing.Kind == "directory" && e.Kind == "directory" {
			return nil
		}
		return domain.ErrConflict
	}
	return t.PutEntry(e)
}

func (t *memoryTx) Entries(contentSetID, after string, limit int) ([]domain.Entry, error) {
	entries := t.s.Imports.Entries[contentSetID]
	paths := make([]string, 0, len(entries))
	for p := range entries {
		if p > after {
			paths = append(paths, p)
		}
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

func (t *memoryTx) generationSetOwners(setID string) int {
	n := 0
	for _, d := range t.s.Imports.Drafts {
		if d.ContentSetID == setID {
			n++
		}
	}
	for _, hist := range t.s.Imports.DraftHistory {
		for _, d := range hist {
			if d.ContentSetID == setID {
				n++
			}
		}
	}
	for _, gi := range t.s.Imports.GenerationIntents {
		if gi.ContentSetID == setID {
			n++
		}
	}
	return n
}

func (t *memoryTx) DiscardContentSet(id string) error {
	if t.generationSetOwners(id) != 0 {
		return domain.ErrPinned
	}
	for _, v := range t.s.Query.Versions {
		if v.ContentSetID == id {
			return domain.ErrPinned
		}
	}
	delete(t.s.Imports.Entries, id)
	for k, r := range t.s.Ops.ObjectRefs {
		if r.Kind == "content_set" && r.ID == id {
			delete(t.s.Ops.ObjectRefs, k)
		}
	}
	delete(t.s.Imports.ContentSets, id)
	return nil
}

func (t *memoryTx) PinContentSet(jobID, setID string) error {
	seen := map[string]bool{}
	for _, e := range t.s.Imports.Entries[setID] {
		if e.Kind == "file" {
			o, ok := t.s.Ops.Objects[e.Hash]
			if !ok || o.State != "ready" {
				return domain.ErrDeleting
			}
			if !seen[e.Hash] {
				seen[e.Hash] = true
				if err := t.AcquirePin(domain.Pin{ID: "job-content:" + jobID + ":" + e.Hash, Kind: "job", OwnerID: jobID, Hash: e.Hash}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (t *memoryTx) PutImportIntent(i domain.ImportIntent) error {
	i.ContextRefs = i.ContextRefs.Array()
	t.s.Imports.ImportIntents[i.JobID] = i
	return nil
}

func (t *memoryTx) ImportIntent(id string) (domain.ImportIntent, error) {
	i, ok := t.s.Imports.ImportIntents[id]
	if !ok {
		return domain.ImportIntent{}, domain.ErrNotFound
	}
	return i, nil
}

func (t *memoryTx) CreateMetadataIndex(i domain.MetadataIndex) error {
	t.s.Imports.MetadataIndexes[i.ID] = i
	return t.AcquirePin(domain.Pin{ID: "metadata-index:" + i.ID, Kind: "metadata_prepare", OwnerID: i.ID, Hash: i.Hash})
}

func (t *memoryTx) MetadataIndex(id string) (domain.MetadataIndex, error) {
	i, ok := t.s.Imports.MetadataIndexes[id]
	if !ok {
		return domain.MetadataIndex{}, domain.ErrNotFound
	}
	return i, nil
}

func (t *memoryTx) CompleteMetadataIndex(id string) error {
	i, ok := t.s.Imports.MetadataIndexes[id]
	if !ok || i.JobID != "" {
		return nil
	}
	i.Complete = true
	t.s.Imports.MetadataIndexes[id] = i
	return nil
}

func (t *memoryTx) ReleaseMetadataPreparation(id string) error {
	i, ok := t.s.Imports.MetadataIndexes[id]
	if ok && i.JobID == "" {
		_ = t.ReleasePin("metadata-index:" + id)
		delete(t.s.Imports.MetadataIndexes, id)
		delete(t.s.Imports.ImportMetadata, id)
	}
	return nil
}

func (t *memoryTx) LinkMetadataIndex(id, jobID string) error {
	i, ok := t.s.Imports.MetadataIndexes[id]
	if !ok || i.JobID != "" || !i.Complete {
		return domain.ErrTransition
	}
	delete(t.s.Imports.MetadataIndexes, id)
	i.ID = jobID
	i.JobID = jobID
	t.s.Imports.MetadataIndexes[jobID] = i
	if meta, ok := t.s.Imports.ImportMetadata[id]; ok {
		delete(t.s.Imports.ImportMetadata, id)
		t.s.Imports.ImportMetadata[jobID] = meta
	}
	return t.ReleasePin("metadata-index:" + id)
}

func (t *memoryTx) PutImportMetadata(id, kind, key string, b []byte) error {
	if t.s.Imports.ImportMetadata[id] == nil {
		t.s.Imports.ImportMetadata[id] = map[string]map[string][]byte{}
	}
	if t.s.Imports.ImportMetadata[id][kind] == nil {
		t.s.Imports.ImportMetadata[id][kind] = map[string][]byte{}
	}
	if _, exists := t.s.Imports.ImportMetadata[id][kind][key]; exists {
		return domain.ErrConflict
	}
	t.s.Imports.ImportMetadata[id][kind][key] = append([]byte(nil), b...)
	return nil
}

func (t *memoryTx) ImportMetadata(id, kind, after string, limit int) ([]domain.Resource, error) {
	items := t.s.Imports.ImportMetadata[id][kind]
	keys := make([]string, 0, len(items))
	for k := range items {
		if k > after {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	max := clampBatch(limit)
	if len(keys) > max {
		keys = keys[:max]
	}
	out := make([]domain.Resource, 0, len(keys))
	for _, k := range keys {
		out = append(out, domain.Resource{Kind: kind, ID: k, Value: append([]byte(nil), items[k]...)})
	}
	return out, nil
}

func (t *memoryTx) ValidateImportMetadata(jobID, setID string) (string, error) {
	entries := t.s.Imports.Entries[setID]
	meta := t.s.Imports.ImportMetadata[jobID]
	for _, raw := range meta["pages"] {
		var p struct {
			PagePath string `json:"page_path"`
		}
		_ = json.Unmarshal(raw, &p)
		e, ok := entries[p.PagePath]
		if !ok || e.Kind != "file" {
			return "/pages/page_path", nil
		}
	}
	for _, raw := range meta["sources"] {
		var s struct {
			RetentionMode  string `json:"retention_mode"`
			AssetPath      string `json:"asset_path"`
			BytesSHA256    string `json:"bytes_sha256"`
			SnapshotSHA256 string `json:"snapshot_sha256"`
		}
		_ = json.Unmarshal(raw, &s)
		if s.RetentionMode == "selected_snapshot" {
			e, ok := entries[s.AssetPath]
			wantHash := s.BytesSHA256
			if wantHash == "" {
				wantHash = s.SnapshotSHA256
			}
			if !ok || e.Kind != "file" || e.Hash != wantHash {
				return "/sources/asset_path", nil
			}
		}
	}
	for _, raw := range meta["evidence"] {
		var ev struct {
			SourceID string `json:"source_id"`
		}
		_ = json.Unmarshal(raw, &ev)
		if _, ok := meta["sources"][ev.SourceID]; !ok {
			return "/evidence/source_id", nil
		}
	}
	for _, raw := range meta["regions"] {
		var r struct {
			PagePath    string   `json:"page_path"`
			EvidenceIDs []string `json:"evidence_ids"`
		}
		_ = json.Unmarshal(raw, &r)
		e, ok := entries[r.PagePath]
		lower := strings.ToLower(r.PagePath)
		if !ok || e.Kind != "file" || (!strings.HasSuffix(lower, ".html") && !strings.HasSuffix(lower, ".htm")) {
			return "/regions/page_path", nil
		}
		for _, eid := range r.EvidenceIDs {
			if _, ok := meta["evidence"][eid]; !ok {
				return "/regions/evidence_ids", nil
			}
		}
	}
	return "", nil
}

func (t *memoryTx) FinalizeImport(i domain.ImportIntent, v domain.Version) error {
	if i.NewDocument {
		if err := t.CreateDocument(domain.Document{ID: i.DocumentID, ProjectID: i.ProjectID, Title: i.Title}); err != nil {
			return err
		}
	}
	v.ContextRefs = i.ContextRefs.Array()
	if err := t.PutVersion(v); err != nil {
		return err
	}
	for _, e := range t.s.Imports.Entries[v.ContentSetID] {
		lower := strings.ToLower(e.Path)
		if e.Kind == "file" && (strings.HasSuffix(lower, ".html") || strings.HasSuffix(lower, ".htm")) {
			if err := t.PutPage(domain.Page{VersionID: v.ID, Path: e.Path}); err != nil {
				return err
			}
		}
	}
	meta := t.s.Imports.ImportMetadata[i.JobID]
	for _, raw := range meta["pages"] {
		var p struct {
			PagePath string `json:"page_path"`
		}
		_ = json.Unmarshal(raw, &p)
		if err := t.PutPage(domain.Page{VersionID: v.ID, Path: p.PagePath, Metadata: raw}); err != nil {
			return err
		}
	}
	for itemID, raw := range meta["sources"] {
		if err := t.PutSource(domain.Source{VersionID: v.ID, ID: itemID, Metadata: raw}); err != nil {
			return err
		}
	}
	for itemID, raw := range meta["evidence"] {
		var ev struct {
			SourceID string `json:"source_id"`
		}
		_ = json.Unmarshal(raw, &ev)
		if err := t.PutEvidence(domain.Evidence{VersionID: v.ID, ID: itemID, SourceID: ev.SourceID, Metadata: raw}); err != nil {
			return err
		}
	}
	for _, raw := range meta["regions"] {
		var r struct {
			ID          string   `json:"id"`
			PagePath    string   `json:"page_path"`
			EvidenceIDs []string `json:"evidence_ids"`
		}
		_ = json.Unmarshal(raw, &r)
		if err := t.PutRegion(domain.Region{VersionID: v.ID, PagePath: r.PagePath, ID: r.ID, Metadata: raw}); err != nil {
			return err
		}
		for _, eid := range r.EvidenceIDs {
			if err := t.LinkRegionEvidence(v.ID, r.PagePath, r.ID, eid); err != nil {
				return err
			}
		}
	}
	if err := t.PublishVersion(v.ID, i.DocumentRevision); err != nil {
		return err
	}
	if _, err := t.EnqueueReferences(v.ID, domain.ReferenceRevision); err != nil {
		return err
	}
	if v.MetadataHash != "" {
		if err := t.Adopt(domain.Reference{Kind: "version_metadata", ID: v.ID, Hash: v.MetadataHash}, ""); err != nil {
			return err
		}
	}
	if v.ManifestSHA != "" {
		if err := t.Adopt(domain.Reference{Kind: "version_manifest", ID: v.ID, Hash: v.ManifestSHA}, ""); err != nil {
			return err
		}
	}
	return nil
}

// AuthoringTx methods

func (t *memoryTx) BeginAuthoringCapture(setID, workID string) error {
	t.s.Imports.AuthoringStaging[setID] = workID
	return nil
}

func (t *memoryTx) EndAuthoringCapture(setID string) error {
	delete(t.s.Imports.AuthoringStaging, setID)
	return nil
}

func (t *memoryTx) AuthoringWork(id string) (domain.AuthoringWork, error) {
	w, ok := t.s.Imports.AuthoringWorks[id]
	if !ok {
		return domain.AuthoringWork{}, domain.ErrNotFound
	}
	return w, nil
}

func (t *memoryTx) AuthoringByDocument(docID string) (domain.AuthoringWork, error) {
	for _, w := range t.s.Imports.AuthoringWorks {
		if w.DocumentID != nil && *w.DocumentID == docID {
			return w, nil
		}
	}
	return domain.AuthoringWork{}, domain.ErrNotFound
}

func (t *memoryTx) AuthoringByOperation(principal, opID string) (domain.AuthoringWork, error) {
	wid, ok := t.s.Imports.AuthoringOps[principal+"\x00"+opID]
	if !ok {
		return domain.AuthoringWork{}, domain.ErrNotFound
	}
	return t.AuthoringWork(wid)
}

func (t *memoryTx) PutAuthoringWork(v domain.AuthoringWork, expected int64) error {
	if v.ID == "" || v.ProjectID == "" || v.PrincipalID == "" {
		return domain.ErrInvalidTarget
	}
	if expected == 0 {
		v.Revision = 1
		t.s.Imports.AuthoringWorks[v.ID] = v
		if v.OperationID != "" {
			t.s.Imports.AuthoringOps[v.PrincipalID+"\x00"+v.OperationID] = v.ID
		}
		return nil
	}
	old, err := t.AuthoringWork(v.ID)
	if err != nil {
		return err
	}
	if old.Revision != expected {
		return domain.ErrPrecondition
	}
	if old.ProjectID != v.ProjectID || old.PrincipalID != v.PrincipalID || (old.DocumentID != nil && !reflect.DeepEqual(old.DocumentID, v.DocumentID)) {
		return domain.ErrInvalidTarget
	}
	v.Revision = expected + 1
	t.s.Imports.AuthoringWorks[v.ID] = v
	if v.OperationID != "" {
		key := v.PrincipalID + "\x00" + v.OperationID
		if _, exists := t.s.Imports.AuthoringOps[key]; !exists {
			t.s.Imports.AuthoringOps[key] = v.ID
		}
	}
	return nil
}

func (t *memoryTx) LocalDraftIntent(jobID string) (domain.LocalDraftIntent, error) {
	v, ok := t.s.Imports.LocalDraftIntents[jobID]
	if !ok {
		return domain.LocalDraftIntent{}, domain.ErrNotFound
	}
	return v, nil
}

func (t *memoryTx) CreateLocalDraftIntent(v domain.LocalDraftIntent) error {
	d, err := t.Draft(v.DraftID)
	if err != nil {
		return err
	}
	j, err := t.Job(v.JobID)
	if err != nil {
		return err
	}
	w, err := t.AuthoringWork(v.WorkID)
	if err != nil {
		return err
	}
	if d.Origin != "local_authoring" || d.Lineage != nil || d.JobID != j.ID || j.Kind != "local_authoring" || d.State != "preparing" || w.ProjectID != d.ProjectID || v.Import.ProjectID != d.ProjectID || v.Import.DocumentID != d.AllocatedDocumentID || v.PrincipalID != w.PrincipalID {
		return domain.ErrInvalidTarget
	}
	t.s.Imports.LocalDraftIntents[v.JobID] = v
	return nil
}

// Draft & GenerationTx methods

func (t *memoryTx) Draft(id string) (domain.Draft, error) {
	d, ok := t.s.Imports.Drafts[id]
	if !ok {
		return domain.Draft{}, domain.ErrNotFound
	}
	return d, nil
}

func (t *memoryTx) DraftTarget(id string) (domain.DraftTarget, error) {
	d, err := t.Draft(id)
	return domain.DraftTarget{ID: id, ProjectID: d.ProjectID, DocumentID: d.DocumentID, State: d.State, Revision: d.Revision}, err
}

func (t *memoryTx) saveDraftHistory(v domain.Draft) error {
	t.s.Imports.DraftHistory[v.ID] = append(t.s.Imports.DraftHistory[v.ID], v)
	if v.ContentSetID != "" {
		for _, e := range t.s.Imports.Entries[v.ContentSetID] {
			if e.Kind == "file" {
				ref := domain.Reference{Kind: "draft", ID: v.ID, Hash: e.Hash}
				t.s.Ops.ObjectRefs[refKey(ref)] = ref
			}
		}
	}
	for _, hash := range []string{v.ManifestSHA, v.MetadataHash} {
		if hash != "" {
			if err := t.Adopt(domain.Reference{Kind: "draft", ID: v.ID, Hash: hash}, ""); err != nil {
				return err
			}
		}
	}
	return t.AppendEvent("draft", v.ID, "draft.changed", v.Revision, nil)
}

func (t *memoryTx) CreateDraft(v domain.Draft) error {
	if v.ID == "" || v.ProjectID == "" || v.JobID == "" || v.AllocatedDocumentID == "" || v.ProposedVersionID == "" || v.State != "preparing" || v.ContentSetID != "" || (v.Intent != "draft" && v.Intent != "publish") {
		return domain.ErrInvalidTarget
	}
	j, err := t.Job(v.JobID)
	if err != nil {
		return err
	}
	if ((v.Origin == "" && j.Kind != "generation") || (v.Origin == "local_authoring" && (j.Kind != "local_authoring" || v.Lineage != nil)) || (v.Origin != "" && v.Origin != "local_authoring")) || j.State != "queued" || j.CancelRequested {
		return domain.ErrTransition
	}
	if _, err := t.Scope(v.ProjectID); err != nil {
		return err
	}
	if v.DocumentID != nil {
		d, err := t.Document(*v.DocumentID)
		if err != nil {
			return err
		}
		if d.ProjectID != v.ProjectID || d.ID != v.AllocatedDocumentID || d.Lifecycle == "trash" || d.Lifecycle == "purged" || v.BaseVersionID == nil {
			return domain.ErrInvalidTarget
		}
	} else if v.BaseVersionID != nil {
		return domain.ErrInvalidTarget
	}
	v.Revision = 1
	t.s.Imports.Drafts[v.ID] = v
	return t.saveDraftHistory(v)
}

func (t *memoryTx) UpdateDraft(v domain.Draft, expected int64) error {
	old, err := t.Draft(v.ID)
	if err != nil {
		return err
	}
	if expected != old.Revision {
		return domain.ErrPrecondition
	}
	if old.Origin != v.Origin || old.ProjectID != v.ProjectID || old.JobID != v.JobID || old.AllocatedDocumentID != v.AllocatedDocumentID || old.Intent != v.Intent || old.CreatedAt != v.CreatedAt || !reflect.DeepEqual(old.Lineage, v.Lineage) || !reflect.DeepEqual(old.DocumentID, v.DocumentID) || !reflect.DeepEqual(old.BaseVersionID, v.BaseVersionID) {
		return domain.ErrInvalidTarget
	}
	allowed := (old.State == "preparing" && (v.State == "ready" || v.State == "rejected" || v.State == "failed")) || (old.State == "ready" && (v.State == "ready" || v.State == "rejected" || v.State == "published"))
	if !allowed {
		return domain.ErrTransition
	}
	if old.State == "preparing" && old.ProposedVersionID != v.ProposedVersionID {
		return domain.ErrInvalidTarget
	}
	if v.State != "ready" && (old.ProposedVersionID != v.ProposedVersionID || old.ContentSetID != v.ContentSetID || old.PayloadSHA != v.PayloadSHA || old.ManifestSHA != v.ManifestSHA || old.MetadataHash != v.MetadataHash || !reflect.DeepEqual(old.Metadata, v.Metadata)) {
		return domain.ErrInvalidTarget
	}
	if v.State == "ready" || v.State == "published" {
		payload, sealed, err := t.ContentSet(v.ContentSetID)
		if err != nil {
			return err
		}
		if !sealed || payload != v.PayloadSHA || len(v.ManifestSHA) != 64 || v.ProposedVersionID == "" {
			return domain.ErrInvalidTarget
		}
		obj, err := t.Object(v.ManifestSHA)
		if err != nil {
			return err
		}
		if obj.State != "ready" {
			return domain.ErrDeleting
		}
	}
	v.Revision = expected + 1
	t.s.Imports.Drafts[v.ID] = v
	return t.saveDraftHistory(v)
}

func (t *memoryTx) Drafts(project, after string, limit int, scope domain.CredentialScope) ([]domain.Draft, error) {
	owner := scope.Kind == "owner"
	if !owner && !slices.Contains(scope.Actions, "draft.write") && !slices.Contains(scope.Actions, "draft.publish") {
		return nil, domain.ErrDenied
	}
	if limit < 1 || limit > 64 {
		return nil, domain.ErrInvalidTarget
	}
	ids := []string{}
	for id, d := range t.s.Imports.Drafts {
		if id <= after || (project != "" && d.ProjectID != project) {
			continue
		}
		if !owner && (!slices.Contains(scope.ProjectIDs, d.ProjectID) || !slices.Contains(scope.DraftIDs, d.ID)) {
			continue
		}
		if d.DocumentID != nil {
			doc, ok := t.s.Query.Documents[*d.DocumentID]
			if !ok || (doc.Lifecycle != "active" && doc.Lifecycle != "archived") {
				continue
			}
		}
		if d.State == "published" {
			doc, ok := t.s.Query.Documents[d.AllocatedDocumentID]
			if !ok || (doc.Lifecycle != "active" && doc.Lifecycle != "archived") {
				continue
			}
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if len(ids) > limit {
		ids = ids[:limit]
	}
	out := make([]domain.Draft, 0, len(ids))
	for _, id := range ids {
		out = append(out, t.s.Imports.Drafts[id])
	}
	return out, nil
}

func (t *memoryTx) DraftHistory(id string, after int64, limit int) ([]domain.Draft, error) {
	if limit < 1 || limit > 64 || after < 0 {
		return nil, domain.ErrInvalidTarget
	}
	out := []domain.Draft{}
	for _, d := range t.s.Imports.DraftHistory[id] {
		if d.Revision > after {
			out = append(out, d)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (t *memoryTx) GenerationIntent(jobID string) (domain.GenerationIntent, error) {
	g, ok := t.s.Imports.GenerationIntents[jobID]
	if !ok {
		return domain.GenerationIntent{}, domain.ErrNotFound
	}
	return g, nil
}

func (t *memoryTx) CreateGenerationIntent(v domain.GenerationIntent) error {
	j, e := t.Job(v.JobID)
	if e != nil {
		return e
	}
	if j.Kind != "generation" || j.State != "queued" || j.CancelRequested || v.ContentSetID != "" || v.PreparationAttemptID != "" || v.ProjectID == "" || v.DraftID == "" || v.VersionID == "" || v.AllocatedDocumentID == "" || len(v.RequestHash) != 64 || (v.Intent != "publish" && v.Intent != "draft") {
		return domain.ErrInvalidTarget
	}
	d, e := t.Draft(v.DraftID)
	if e != nil {
		return e
	}
	if d.JobID != v.JobID || d.ProjectID != v.ProjectID || d.State != "preparing" || d.ProposedVersionID != v.VersionID || d.AllocatedDocumentID != v.AllocatedDocumentID || !reflect.DeepEqual(d.DocumentID, v.DocumentID) || !reflect.DeepEqual(d.BaseVersionID, v.BaseVersionID) {
		return domain.ErrInvalidTarget
	}
	if _, exists := t.s.Imports.GenerationIntents[v.JobID]; exists {
		return domain.ErrConflict
	}
	t.s.Imports.GenerationIntents[v.JobID] = v
	return nil
}

func (t *memoryTx) AdmitGeneration(next domain.Job) error {
	old, e := t.Job(next.ID)
	if e != nil {
		return e
	}
	g, e := t.GenerationIntent(next.ID)
	if e != nil {
		return e
	}
	if old.Kind != "generation" || old.State != "paused" || old.Error != "source_capture_pending" || old.CancelRequested || old.AttemptGeneration != next.AttemptGeneration || g.AdmissionReady {
		return domain.ErrStaleWorker
	}
	attempts, e := t.ProviderAttempts(next.ID)
	if e != nil {
		return e
	}
	if len(attempts) != 0 {
		return domain.ErrReconciliation
	}
	before, after := old, next
	before.Scope, after.Scope = nil, nil
	before.Permissions, after.Permissions = nil, nil
	if !reflect.DeepEqual(before, after) {
		return domain.ErrInvalidTarget
	}
	var scope domain.ProviderScope
	if json.Unmarshal(next.Scope, &scope) != nil || scope.Invocation == nil || scope.Invocation.Generation == nil || len(scope.RequestSHA) != 64 || !t.hasProvider(scope.ProviderID) {
		return domain.ErrInvalidTarget
	}
	if e = storage.AuthorizeGeneration(t, scope); e != nil {
		return e
	}
	if e = storage.AuthorizeTarget(t, scope.Target); e != nil {
		return e
	}
	g.AdmissionReady = true
	t.s.Imports.GenerationIntents[g.JobID] = g
	cur := t.s.Ops.Jobs[next.ID]
	cur.Scope = append([]byte(nil), next.Scope...)
	cur.Permissions = maps.Clone(next.Permissions)
	cur.State = "queued"
	cur.Error = ""
	cur.Revision++
	t.s.Ops.Jobs[next.ID] = cur
	return t.jobUpdated(next.ID)
}

func (t *memoryTx) PrepareGenerationIntent(v domain.GenerationIntent) error {
	old, e := t.GenerationIntent(v.JobID)
	if e != nil {
		return e
	}
	before, after := old, v
	before.PreparedVersion, after.PreparedVersion = nil, nil
	before.OutputUploadID, after.OutputUploadID = "", ""
	before.ContentSetID, after.ContentSetID = "", ""
	before.MetadataHash, after.MetadataHash = "", ""
	before.PayloadSHA, after.PayloadSHA = "", ""
	before.PreparationAttemptID, after.PreparationAttemptID = "", ""
	if !reflect.DeepEqual(before, after) || v.PreparationAttemptID == "" || v.ContentSetID == "" || len(v.PayloadSHA) != 64 {
		return domain.ErrInvalidTarget
	}
	if old.ContentSetID != "" {
		if reflect.DeepEqual(old, v) {
			return nil
		}
		return domain.ErrConflict
	}
	a, e := t.ProviderAttempt(v.PreparationAttemptID)
	if e != nil {
		return e
	}
	if a.JobID != v.JobID || a.State != "result_saved" {
		return domain.ErrTransition
	}
	j, e := t.Job(v.JobID)
	if e != nil {
		return e
	}
	if j.State == "queued" {
		e = storage.GuardProviderContinuation(t, a)
	} else {
		e = storage.GuardProvider(t, a)
	}
	if e != nil {
		return e
	}
	hash, sealed, e := t.ContentSet(v.ContentSetID)
	if e != nil {
		return e
	}
	if !sealed || hash != v.PayloadSHA {
		return domain.ErrInvalidTarget
	}
	prepared := v.PreparedVersion
	base := ""
	if v.BaseVersionID != nil {
		base = *v.BaseVersionID
	}
	if prepared == nil || prepared.ID != v.VersionID || prepared.DocumentID != v.AllocatedDocumentID || prepared.BaseVersionID != base || prepared.ContentSetID != v.ContentSetID || prepared.PayloadSHA != v.PayloadSHA || prepared.MetadataHash != v.MetadataHash || len(prepared.ManifestSHA) != 64 {
		return domain.ErrInvalidTarget
	}
	manifest, e := t.Object(prepared.ManifestSHA)
	if e != nil {
		return e
	}
	if manifest.State != "ready" {
		return domain.ErrDeleting
	}
	t.s.Imports.GenerationIntents[v.JobID] = v
	return nil
}

func (t *memoryTx) GenerationLink(jobID string) (domain.GenerationLink, error) {
	l, ok := t.s.Imports.GenerationLinks[jobID]
	if !ok {
		return domain.GenerationLink{}, domain.ErrNotFound
	}
	return l, nil
}

func (t *memoryTx) GenerationLinks(scan, after string, limit int) ([]domain.GenerationLink, error) {
	if limit < 1 || limit > 256 {
		return nil, domain.ErrInvalidTarget
	}
	out := []domain.GenerationLink{}
	for _, l := range t.s.Imports.GenerationLinks {
		if (scan == "" || l.ScanJobID == scan) && l.DraftID > after {
			out = append(out, l)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DraftID < out[j].DraftID })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
