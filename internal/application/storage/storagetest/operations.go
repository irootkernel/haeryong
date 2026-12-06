package storagetest

import (
	"encoding/json"
	"errors"
	"maps"
	"sort"

	"haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// OperationMemory holds operation receipts, events, generic resources, jobs,
// durable object metadata, pins, and object references.
type OperationMemory struct {
	Receipts   map[string]domain.Receipt
	Events     []domain.Event
	EventSeq   int64
	Resources  map[string]domain.Resource
	Jobs       map[string]domain.Job
	JobOrder   []string
	Objects    map[string]domain.Object
	Pins       map[string]domain.Pin
	ObjectRefs map[string]domain.Reference // key: kind|id|hash
	CopySets   map[string]domain.CopySet
}

func newOperationMemory() OperationMemory {
	return OperationMemory{
		Receipts:   map[string]domain.Receipt{},
		Resources:  map[string]domain.Resource{},
		Jobs:       map[string]domain.Job{},
		Objects:    map[string]domain.Object{},
		Pins:       map[string]domain.Pin{},
		ObjectRefs: map[string]domain.Reference{},
		CopySets:   map[string]domain.CopySet{},
	}
}

func (o *OperationMemory) clone() OperationMemory {
	out := *o
	out.Receipts = make(map[string]domain.Receipt, len(o.Receipts))
	for k, v := range o.Receipts {
		if v.Response != nil {
			cp := *v.Response
			cp.Body = append([]byte(nil), cp.Body...)
			v.Response = &cp
		}
		v.Normalization = append([]byte(nil), v.Normalization...)
		out.Receipts[k] = v
	}
	out.Events = append([]domain.Event(nil), o.Events...)
	out.Resources = make(map[string]domain.Resource, len(o.Resources))
	for k, v := range o.Resources {
		v.Value = append([]byte(nil), v.Value...)
		out.Resources[k] = v
	}
	out.Jobs = make(map[string]domain.Job, len(o.Jobs))
	for k, v := range o.Jobs {
		v.Scope = append([]byte(nil), v.Scope...)
		v.Result = append([]byte(nil), v.Result...)
		v.Permissions = maps.Clone(v.Permissions)
		out.Jobs[k] = v
	}
	out.JobOrder = append([]string(nil), o.JobOrder...)
	out.Objects = maps.Clone(o.Objects)
	out.Pins = maps.Clone(o.Pins)
	out.ObjectRefs = maps.Clone(o.ObjectRefs)
	out.CopySets = maps.Clone(o.CopySets)
	return out
}

func opKey(k domain.OperationKey) string { return k.PrincipalID + "\x00" + k.OperationID }
func resKey(kind, id string) string      { return kind + "\x00" + id }
func refKey(r domain.Reference) string   { return r.Kind + "\x00" + r.ID + "\x00" + r.Hash }

func clampBatch(limit int) int {
	if limit < 1 || limit > 256 {
		return 256
	}
	return limit
}

func (t *memoryTx) Receipt(key domain.OperationKey) (domain.Receipt, error) {
	r, ok := t.s.Ops.Receipts[opKey(key)]
	if !ok {
		return domain.Receipt{}, domain.ErrNotFound
	}
	return r, nil
}

func (t *memoryTx) ReserveOperation(request domain.Request, normalize func() ([]byte, error)) (domain.Receipt, bool, error) {
	if existing, ok := t.s.Ops.Receipts[opKey(request.Key)]; ok {
		if purged, err := storage.CheckPurgedReceipt(request, existing); purged || err != nil {
			return existing, true, err
		}
		fp, err := storage.Fingerprint(request, existing.Normalization)
		if err != nil {
			return existing, true, err
		}
		if fp != existing.Fingerprint {
			return existing, true, domain.ErrConflict
		}
		return existing, true, nil
	}
	norm := []byte(`{}`)
	if normalize != nil {
		var err error
		norm, err = normalize()
		if err != nil {
			return domain.Receipt{}, false, err
		}
		if norm == nil {
			norm = []byte(`{}`)
		}
	}
	fp, err := storage.Fingerprint(request, norm)
	if err != nil {
		return domain.Receipt{}, false, err
	}
	rec := domain.Receipt{
		Key:           request.Key,
		Fingerprint:   fp,
		Original:      request,
		Normalization: append([]byte(nil), norm...),
		State:         "accepted",
	}
	t.s.Ops.Receipts[opKey(request.Key)] = rec
	return rec, false, nil
}

func (t *memoryTx) CompleteOperation(key domain.OperationKey, response domain.Response) error {
	if response.Status < 100 || response.Status > 599 {
		return errors.New("invalid recorded HTTP status")
	}
	rec, ok := t.s.Ops.Receipts[opKey(key)]
	if !ok {
		return domain.ErrNotFound
	}
	if rec.State == "completed" || rec.State == "failed" {
		oldJSON, _ := json.Marshal(rec.Response)
		newJSON, _ := json.Marshal(response)
		if string(oldJSON) == string(newJSON) {
			return nil
		}
		return domain.ErrConflict
	}
	respCopy := response
	respCopy.Body = append([]byte(nil), response.Body...)
	if response.Status >= 400 {
		rec.State = "failed"
	} else {
		rec.State = "completed"
	}
	rec.Response = &respCopy
	t.s.Ops.Receipts[opKey(key)] = rec
	return nil
}

func (t *memoryTx) ReconcileOperation(key domain.OperationKey) error {
	rec, ok := t.s.Ops.Receipts[opKey(key)]
	if !ok {
		return nil
	}
	if rec.State == "accepted" {
		rec.State = "reconciling"
		t.s.Ops.Receipts[opKey(key)] = rec
	}
	return nil
}

func (t *memoryTx) ResourceRow(kind, id string) (domain.Resource, error) {
	r, ok := t.s.Ops.Resources[resKey(kind, id)]
	if !ok {
		return domain.Resource{}, domain.ErrNotFound
	}
	r.Value = append([]byte(nil), r.Value...)
	return r, nil
}

func (t *memoryTx) MutateResource(r domain.Resource, expected int64, kind string) (domain.Resource, error) {
	if r.Kind == "" || r.ID == "" || kind == "" {
		return r, errors.New("resource/event identity required")
	}
	old, ok := t.s.Ops.Resources[resKey(r.Kind, r.ID)]
	if (!ok && expected != 0) || (ok && old.Revision != expected) {
		return r, domain.ErrPrecondition
	}
	r.Revision = expected + 1
	r.Value = append([]byte(nil), r.Value...)
	t.s.Ops.Resources[resKey(r.Kind, r.ID)] = r
	return r, t.AppendEvent(r.Kind, r.ID, kind, r.Revision, nil)
}

func (t *memoryTx) AppendEvent(resourceKind, id, kind string, revision int64, body []byte) error {
	t.s.Ops.EventSeq++
	var bodyCopy []byte
	if body != nil {
		bodyCopy = append([]byte(nil), body...)
	}
	t.s.Ops.Events = append(t.s.Ops.Events, domain.Event{
		StreamEpoch:  t.s.Auth.Library.StreamEpoch,
		Sequence:     t.s.Ops.EventSeq,
		ResourceKind: resourceKind,
		ResourceID:   id,
		Kind:         kind,
		Revision:     revision,
		Body:         bodyCopy,
	})
	return nil
}

func (t *memoryTx) EventHead() (string, int64, error) {
	epoch := t.s.Auth.Library.StreamEpoch
	var head int64
	for _, ev := range t.s.Ops.Events {
		if ev.StreamEpoch == epoch && ev.Sequence > head {
			head = ev.Sequence
		}
	}
	return epoch, head, nil
}

func (t *memoryTx) Events(epoch string, after int64, limit int) ([]domain.Event, error) {
	current := t.s.Auth.Library.StreamEpoch
	if epoch != "" && epoch != current {
		return nil, domain.ErrPrecondition
	}
	max := clampBatch(limit)
	out := []domain.Event{}
	for _, ev := range t.s.Ops.Events {
		if ev.StreamEpoch == current && ev.Sequence > after {
			out = append(out, ev)
			if len(out) >= max {
				break
			}
		}
	}
	return out, nil
}

func (t *memoryTx) Object(hash string) (domain.Object, error) {
	o, ok := t.s.Ops.Objects[hash]
	if !ok {
		return domain.Object{}, domain.ErrNotFound
	}
	return o, nil
}

func (t *memoryTx) PutDurableObject(o domain.Object) error {
	if existing, ok := t.s.Ops.Objects[o.Hash]; ok {
		if existing.State == "deleting" {
			return domain.ErrDeleting
		}
		if existing.Size != o.Size {
			return domain.ErrConflict
		}
		return nil
	}
	o.State = "ready"
	o.GCToken = ""
	t.s.Ops.Objects[o.Hash] = o
	return nil
}

func (t *memoryTx) AcquirePin(p domain.Pin) error {
	o, ok := t.s.Ops.Objects[p.Hash]
	if !ok {
		return domain.ErrNotFound
	}
	if o.State != "ready" {
		return domain.ErrDeleting
	}
	if existing, ok := t.s.Ops.Pins[p.ID]; ok {
		if existing != p {
			return domain.ErrConflict
		}
		return nil
	}
	t.s.Ops.Pins[p.ID] = p
	return nil
}

func (t *memoryTx) ReleasePin(id string) error {
	delete(t.s.Ops.Pins, id)
	return nil
}

func (t *memoryTx) ReleaseOwnerPins(kind, ownerID string) error {
	for id, pin := range t.s.Ops.Pins {
		if pin.Kind == kind && pin.OwnerID == ownerID {
			delete(t.s.Ops.Pins, id)
		}
	}
	return nil
}

func (t *memoryTx) Adopt(ref domain.Reference, stagingPin string) error {
	o, ok := t.s.Ops.Objects[ref.Hash]
	if !ok {
		return domain.ErrNotFound
	}
	if o.State != "ready" {
		return domain.ErrDeleting
	}
	if stagingPin != "" {
		pin, ok := t.s.Ops.Pins[stagingPin]
		if !ok {
			return domain.ErrNotFound
		}
		if pin.Hash != ref.Hash {
			return domain.ErrConflict
		}
		if pin.Kind == "upload" {
			u, err := t.Upload(pin.OwnerID)
			if err != nil {
				return err
			}
			if u.State != "sealed" {
				return domain.ErrTransition
			}
		}
	}
	t.s.Ops.ObjectRefs[refKey(ref)] = ref
	if stagingPin != "" {
		delete(t.s.Ops.Pins, stagingPin)
	}
	return nil
}

func (t *memoryTx) ReserveGC(hash, token string) (domain.GCReservation, error) {
	r := domain.GCReservation{Hash: hash, Token: token}
	if token == "" {
		return r, errors.New("GC reservation token required")
	}
	o, ok := t.s.Ops.Objects[hash]
	if !ok {
		return r, domain.ErrNotFound
	}
	if o.State != "ready" {
		return r, domain.ErrDeleting
	}
	for _, cs := range t.s.Ops.CopySets {
		if cs.Stage == "capturing" {
			return r, domain.ErrPinned
		}
	}
	for _, pin := range t.s.Ops.Pins {
		if pin.Hash == hash {
			return r, domain.ErrPinned
		}
	}
	for _, ref := range t.s.Ops.ObjectRefs {
		if ref.Hash == hash {
			return r, domain.ErrPinned
		}
	}
	for _, entries := range t.s.Imports.Entries {
		for _, e := range entries {
			if e.Hash == hash {
				return r, domain.ErrPinned
			}
		}
	}
	for _, ctxRec := range t.s.Query.Contexts {
		if ctxRec.Object.Hash == hash {
			return r, domain.ErrPinned
		}
	}
	for _, mi := range t.s.Imports.MetadataIndexes {
		if mi.Hash == hash {
			return r, domain.ErrPinned
		}
	}
	for _, v := range t.s.Query.Versions {
		if v.ManifestSHA == hash || v.MetadataHash == hash {
			return r, domain.ErrPinned
		}
	}
	o.State = "deleting"
	o.GCToken = token
	t.s.Ops.Objects[hash] = o
	return r, nil
}

func (t *memoryTx) FinishGC(r domain.GCReservation) error {
	o, ok := t.s.Ops.Objects[r.Hash]
	if !ok || o.State != "deleting" {
		return domain.ErrNotFound
	}
	if o.GCToken != r.Token {
		return domain.ErrConflict
	}
	delete(t.s.Ops.Objects, r.Hash)
	return nil
}

func jobTerminal(state string) bool {
	return state == "completed" || state == "failed" || state == "cancelled"
}

func (t *memoryTx) jobUpdated(id string) error {
	j, ok := t.s.Ops.Jobs[id]
	if !ok {
		return domain.ErrNotFound
	}
	return t.AppendEvent("job", id, "job.updated", j.Revision, nil)
}

func (t *memoryTx) populateJob(j domain.Job) domain.Job {
	if domain.ProviderJob(j.Kind) {
		t.s.Provider.populateProviderJob(&j)
	}
	return j
}

func (t *memoryTx) JobRow(id string) (domain.Job, error) {
	j, ok := t.s.Ops.Jobs[id]
	if !ok {
		return domain.Job{}, domain.ErrNotFound
	}
	return j, nil
}

func (t *memoryTx) Job(id string) (domain.Job, error) {
	j, ok := t.s.Ops.Jobs[id]
	if !ok {
		return domain.Job{}, domain.ErrNotFound
	}
	return t.populateJob(j), nil
}

func (t *memoryTx) ScanRun(jobID string) (domain.ScanRun, error) {
	return domain.ScanRun{}, domain.ErrNotFound
}

func (t *memoryTx) Jobs() ([]domain.Job, error) {
	ids := make([]string, 0, len(t.s.Ops.Jobs))
	for id := range t.s.Ops.Jobs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]domain.Job, 0, len(ids))
	for _, id := range ids {
		out = append(out, t.populateJob(t.s.Ops.Jobs[id]))
	}
	return out, nil
}

func (t *memoryTx) CreateJob(j domain.Job) error {
	switch j.Kind {
	case "local_authoring", "upload_seal", "import", "lifecycle", "backup", "export", "restore", "derived_index", "generation", "question", "scan", "maintenance":
	default:
		return errors.New("local job kind not implemented")
	}
	if j.AttemptGeneration == 0 {
		j.AttemptGeneration = 1
	}
	if j.State == "" {
		j.State = "queued"
	}
	if j.State != "queued" || j.CancelRequested {
		return domain.ErrTransition
	}
	if j.Scope == nil {
		j.Scope = []byte(`{}`)
	}
	if j.Permissions == nil {
		j.Permissions = map[string]int64{}
	}
	j.ContextRefs = j.ContextRefs.Array()
	if j.ConfigRevision == 0 {
		j.ConfigRevision = t.s.Config.Current.Revision
	}
	if j.Revision == 0 {
		j.Revision = 1
	}
	t.s.Ops.Jobs[j.ID] = j
	t.s.Ops.JobOrder = append(t.s.Ops.JobOrder, j.ID)
	return t.jobUpdated(j.ID)
}

func (t *memoryTx) ClaimJob(id string) (domain.Job, error) {
	j, ok := t.s.Ops.Jobs[id]
	if !ok {
		return domain.Job{}, domain.ErrNotFound
	}
	if j.State != "queued" || j.CancelRequested {
		return j, domain.ErrTransition
	}
	j.AttemptGeneration++
	j.State = "running"
	j.Revision++
	t.s.Ops.Jobs[id] = j
	return t.populateJob(j), t.jobUpdated(id)
}

func (t *memoryTx) SetJobResult(id string, result []byte) error {
	j, ok := t.s.Ops.Jobs[id]
	if !ok {
		return domain.ErrNotFound
	}
	j.Result = append([]byte(nil), result...)
	t.s.Ops.Jobs[id] = j
	return nil
}

func (t *memoryTx) ConfigureJobScope(j domain.Job) error {
	cur, ok := t.s.Ops.Jobs[j.ID]
	if !ok {
		return domain.ErrNotFound
	}
	cur.Scope = append([]byte(nil), j.Scope...)
	cur.ConfigRevision = j.ConfigRevision
	cur.Permissions = maps.Clone(j.Permissions)
	t.s.Ops.Jobs[j.ID] = cur
	return nil
}

func (t *memoryTx) WorkJobs(limit int) ([]domain.Job, error) {
	max := clampBatch(limit)
	out := []domain.Job{}
	for _, id := range t.s.Ops.JobOrder {
		j, ok := t.s.Ops.Jobs[id]
		if !ok {
			continue
		}
		if j.State == "queued" || j.State == "interrupted" || (j.State == "cancelling" && j.CancelRequested) {
			out = append(out, t.populateJob(j))
			if len(out) >= max {
				break
			}
		}
	}
	return out, nil
}

func (t *memoryTx) CancelJob(id string) (domain.Job, error) {
	j, ok := t.s.Ops.Jobs[id]
	if !ok {
		return domain.Job{}, domain.ErrNotFound
	}
	if domain.ProviderJob(j.Kind) && j.State == "interrupted" {
		if err := t.ReconcileJob(id); err != nil {
			return j, err
		}
		j = t.s.Ops.Jobs[id]
		if j.CancelRequested {
			if err := t.ConfirmStop(id, j.AttemptGeneration); err != nil {
				return j, err
			}
			return t.Job(id)
		}
	}
	if jobTerminal(j.State) || j.CancelRequested {
		return t.populateJob(j), nil
	}
	wasQueued := j.State == "queued" || j.State == "paused"
	if domain.ProviderJob(j.Kind) && j.State == "paused" {
		// Provider paused job cancel transitions to cancelled (or preserves outcome_unknown if unsettled).
		if t.s.Provider.hasUnresolvedAttempt(id) {
			j.CancelRequested = true
			j.AttemptGeneration++
			j.Error = "outcome_unknown"
			j.Revision++
			t.s.Ops.Jobs[id] = j
			if err := t.jobUpdated(id); err != nil {
				return j, err
			}
			return t.populateJob(j), nil
		}
	}
	j.CancelRequested = true
	j.AttemptGeneration++
	j.Revision++
	if wasQueued {
		j.State = "cancelled"
		if j.UploadID != "" {
			if u, ok := t.s.Imports.Uploads[j.UploadID]; ok && u.State == "sealing" && u.SealJobID == id {
				u.State = "open"
				t.s.Imports.Uploads[j.UploadID] = u
			}
		}
		t.s.Ops.Jobs[id] = j
		if err := t.stoppedOwnership(j); err != nil {
			return j, err
		}
		if domain.ProviderJob(j.Kind) {
			_ = t.ReleaseOwnerPins("provider_input", id)
		}
		if err := t.jobUpdated(id); err != nil {
			return j, err
		}
		return t.populateJob(j), nil
	}
	j.State = "cancelling"
	t.s.Ops.Jobs[id] = j
	if err := t.jobUpdated(id); err != nil {
		return j, err
	}
	return t.populateJob(j), nil
}

func (t *memoryTx) ConfirmStop(id string, generation int64) error {
	j, ok := t.s.Ops.Jobs[id]
	if !ok {
		return domain.ErrNotFound
	}
	if j.AttemptGeneration != generation {
		return domain.ErrStaleWorker
	}
	if jobTerminal(j.State) {
		return nil
	}
	if domain.ProviderJob(j.Kind) && t.s.Provider.hasUnresolvedAttempt(id) {
		j.State = "paused"
		j.Error = "outcome_unknown"
		j.Revision++
		t.s.Ops.Jobs[id] = j
		return t.jobUpdated(id)
	}
	j.State = "cancelled"
	j.Revision++
	t.s.Ops.Jobs[id] = j
	if err := t.stoppedOwnership(j); err != nil {
		return err
	}
	if domain.ProviderJob(j.Kind) {
		_ = t.ReleaseOwnerPins("provider_input", id)
	}
	return t.jobUpdated(id)
}

func (t *memoryTx) ReconcileJob(id string) error {
	j, ok := t.s.Ops.Jobs[id]
	if !ok {
		return domain.ErrNotFound
	}
	if j.State != "interrupted" {
		return nil
	}
	if domain.ProviderJob(j.Kind) {
		if t.s.Provider.hasUnresolvedAttempt(id) {
			j.State = "paused"
			j.Error = "outcome_unknown"
			j.Revision++
			t.s.Ops.Jobs[id] = j
			return t.jobUpdated(id)
		}
		if t.s.Provider.hasSavedResult(id) {
			j.State = "paused"
			j.Error = "restored_saved_result"
			j.Revision++
			t.s.Ops.Jobs[id] = j
			return t.jobUpdated(id)
		}
	}
	j.State = "queued"
	j.Revision++
	t.s.Ops.Jobs[id] = j
	return t.jobUpdated(id)
}

func (t *memoryTx) RetryJob(id, newID string) (domain.Job, error) {
	old, ok := t.s.Ops.Jobs[id]
	if !ok {
		return domain.Job{}, domain.ErrNotFound
	}
	if !jobTerminal(old.State) || old.State == "completed" {
		return domain.Job{}, domain.ErrTransition
	}
	next := domain.Job{
		ID:                newID,
		Kind:              old.Kind,
		ParentID:          id,
		UploadID:          old.UploadID,
		Scope:             append([]byte(nil), old.Scope...),
		ConfigRevision:    old.ConfigRevision,
		Permissions:       maps.Clone(old.Permissions),
		Deadline:          old.Deadline,
		State:             "queued",
		AttemptGeneration: 1,
		Revision:          1,
	}
	return next, t.CreateJob(next)
}

func (t *memoryTx) FinishJob(id string, generation int64, failure string, apply func(storage.WriteTx) error) error {
	j, ok := t.s.Ops.Jobs[id]
	if !ok {
		return domain.ErrNotFound
	}
	if j.State != "running" || j.CancelRequested || j.AttemptGeneration != generation {
		return domain.ErrStaleWorker
	}
	if failure != "" {
		j.State = "failed"
		j.Error = failure
		j.Revision++
		t.s.Ops.Jobs[id] = j
		if j.UploadID != "" {
			if u, ok := t.s.Imports.Uploads[j.UploadID]; ok && u.State == "sealing" && u.SealJobID == id {
				u.State = "open"
				u.Error = failure
				t.s.Imports.Uploads[j.UploadID] = u
			}
		}
		if err := t.stoppedOwnership(j); err != nil {
			return err
		}
		if domain.ProviderJob(j.Kind) {
			_ = t.ReleaseOwnerPins("provider_input", id)
		}
		return t.jobUpdated(id)
	}
	if apply != nil {
		if err := apply(t); err != nil {
			return err
		}
	}
	j = t.s.Ops.Jobs[id]
	j.State = "completed"
	j.Revision++
	t.s.Ops.Jobs[id] = j
	if domain.ProviderJob(j.Kind) {
		_ = t.ReleaseOwnerPins("provider_input", id)
	}
	return t.jobUpdated(id)
}

func (t *memoryTx) stoppedOwnership(j domain.Job) error {
	switch j.Kind {
	case "import":
		delete(t.s.Imports.MetadataIndexes, j.ID)
	case "upload_seal":
		if err := t.DiscardContentSet(j.ID); err != nil {
			return err
		}
	default:
		return nil
	}
	return t.ReleaseOwnerPins("job", j.ID)
}
