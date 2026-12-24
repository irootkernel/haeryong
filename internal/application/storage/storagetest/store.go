package storagetest

import (
	"context"
	"sort"

	"haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// MemoryStore is a race-safe, composable in-memory Store + MemoryBytes fake for
// HTTP adapter and application tests without SQLite or foundation dependencies.
type MemoryStore struct {
	BaseStore
	*MemoryBytes
	Auth      AuthMemory
	Config    ConfigMemory
	Ops       OperationMemory
	Imports   ImportMemory
	Query     QueryMemory
	Source    SourceMemory
	Review    ReviewMemory
	Lifecycle LifecycleMemory
	Provider  ProviderMemory
	Questions QuestionMemory
	Search    SearchMemory
	Scans     ScanMemory
	Manager   ManagerMemory
	Providers *domain.ProviderRegistry
}

// SetProviderRegistry installs registered provider declarations on the fake store.
func (s *MemoryStore) SetProviderRegistry(r *domain.ProviderRegistry) {
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	s.Providers = r
}

// New constructs a ready-to-use MemoryStore initialized with a default library,
// unfiled active project, default configuration, and linked MemoryBytes.
func New() *MemoryStore {
	s := &MemoryStore{
		Auth:      newAuthMemory(),
		Config:    newConfigMemory(),
		Ops:       newOperationMemory(),
		Imports:   newImportMemory(),
		Query:     newQueryMemory(),
		Source:    newSourceMemory(),
		Review:    newReviewMemory(),
		Lifecycle: newLifecycleMemory(),
		Provider:  newProviderMemory(),
		Questions: newQuestionMemory(),
		Search:    newSearchMemory(),
		Scans:     newScanMemory(),
		Manager:   newManagerMemory(),
	}
	s.MemoryBytes = NewMemoryBytes(s)
	// Seed the default Unfiled project to match production initialization.
	unfiled := s.Auth.Library.UnfiledProjectID
	s.Query.Projects[unfiled] = domain.Project{
		ID:                  unfiled,
		Name:                "Unfiled",
		Lifecycle:           "active",
		Revision:            1,
		PermissionsRevision: 1,
	}
	return s
}

type storeSnapshot struct {
	auth      AuthMemory
	config    ConfigMemory
	ops       OperationMemory
	imports   ImportMemory
	query     QueryMemory
	source    SourceMemory
	review    ReviewMemory
	lifecycle LifecycleMemory
	provider  ProviderMemory
	questions QuestionMemory
	search    SearchMemory
	scans     ScanMemory
	manager   ManagerMemory
}

func (s *MemoryStore) snapshot() storeSnapshot {
	return storeSnapshot{
		auth:      s.Auth.clone(),
		config:    s.Config.clone(),
		ops:       s.Ops.clone(),
		imports:   s.Imports.clone(),
		query:     s.Query.clone(),
		source:    s.Source.clone(),
		review:    s.Review.clone(),
		lifecycle: s.Lifecycle.clone(),
		provider:  s.Provider.clone(),
		questions: s.Questions.clone(),
		search:    s.Search.clone(),
		scans:     s.Scans.clone(),
		manager:   s.Manager.clone(),
	}
}

func (s *MemoryStore) restore(snap storeSnapshot) {
	s.Auth = snap.auth
	s.Config = snap.config
	s.Ops = snap.ops
	s.Imports = snap.imports
	s.Query = snap.query
	s.Source = snap.source
	s.Review = snap.review
	s.Lifecycle = snap.lifecycle
	s.Provider = snap.provider
	s.Questions = snap.questions
	s.Search = snap.search
	s.Scans = snap.scans
	s.Manager = snap.manager
}

// Write executes fn under the store mutex with atomic rollback if fn returns an error or panics.
func (s *MemoryStore) Write(ctx context.Context, fn func(storage.WriteTx) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	snap := s.snapshot()
	tx := &memoryTx{s: s}
	committed := false
	defer func() {
		if !committed {
			s.restore(snap)
		}
	}()
	if err := fn(tx); err != nil {
		return err
	}
	committed = true
	return nil
}

// memoryTx embeds BaseWriteTx so any unimplemented method panics loudly.
type memoryTx struct {
	BaseWriteTx
	s *MemoryStore
}

func (t *memoryTx) Providers() *domain.ProviderRegistry { return t.s.Providers }

func (t *memoryTx) hasProvider(id string) bool {
	return t.s.Providers != nil && t.s.Providers.Has(id)
}

// Store read methods (all serialized under s.mu).

func (s *MemoryStore) Health(ctx context.Context) (domain.Health, error) {
	if err := ctx.Err(); err != nil {
		return domain.Health{}, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	return domain.Health{
		Library: s.Auth.Library,
		Engine:  "storagetest",
	}, nil
}

// PinCount returns the current number of active pins (for unit/integration assertions).
func (s *MemoryStore) PinCount() int {
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	return len(s.Ops.Pins)
}

// SourceCheckObservations returns active check_intent pin and verification reference counts,
// matching sqlite.Store.SourceCheckObservations.
func (s *MemoryStore) SourceCheckObservations(ctx context.Context) (pins, references int, err error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	for _, p := range s.Ops.Pins {
		if p.Kind == "check_intent" {
			pins++
		}
	}
	for _, r := range s.Ops.ObjectRefs {
		if r.Kind == "verification" {
			references++
		}
	}
	return pins, references, nil
}

func (s *MemoryStore) ReferencedObjects(ctx context.Context, after string, limit int) ([]domain.Object, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	referenced := map[string]bool{}
	for _, p := range s.Ops.Pins {
		referenced[p.Hash] = true
	}
	for _, r := range s.Ops.ObjectRefs {
		referenced[r.Hash] = true
	}
	hashes := make([]string, 0, len(referenced))
	for h := range referenced {
		if h > after {
			if _, ok := s.Ops.Objects[h]; ok {
				hashes = append(hashes, h)
			}
		}
	}
	sort.Strings(hashes)
	max := clampBatch(limit)
	if len(hashes) > max {
		hashes = hashes[:max]
	}
	out := make([]domain.Object, 0, len(hashes))
	for _, h := range hashes {
		out = append(out, s.Ops.Objects[h])
	}
	return out, nil
}

func (s *MemoryStore) Project(ctx context.Context, id string) (domain.Project, error) {
	if err := ctx.Err(); err != nil {
		return domain.Project{}, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	p, ok := s.Query.Projects[id]
	if !ok {
		return domain.Project{}, domain.ErrNotFound
	}
	return p, nil
}

func (s *MemoryStore) Document(ctx context.Context, id string) (domain.Document, error) {
	if err := ctx.Err(); err != nil {
		return domain.Document{}, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	return (&memoryTx{s: s}).Document(id)
}

func (s *MemoryStore) Version(ctx context.Context, id string) (domain.Version, error) {
	if err := ctx.Err(); err != nil {
		return domain.Version{}, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	return (&memoryTx{s: s}).Version(id)
}

func (s *MemoryStore) Page(ctx context.Context, versionID, path string) (domain.Page, error) {
	if err := ctx.Err(); err != nil {
		return domain.Page{}, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	return (&memoryTx{s: s}).Page(versionID, path)
}

func (s *MemoryStore) Region(ctx context.Context, versionID, pagePath, regionID string) (domain.Region, error) {
	if err := ctx.Err(); err != nil {
		return domain.Region{}, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	return (&memoryTx{s: s}).VersionRegion(versionID, pagePath, regionID)
}

func (s *MemoryStore) Evidence(ctx context.Context, versionID, id string) (domain.Evidence, error) {
	if err := ctx.Err(); err != nil {
		return domain.Evidence{}, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	return (&memoryTx{s: s}).QueryEvidence(versionID, id)
}

func (s *MemoryStore) Configuration(ctx context.Context) (domain.Configuration, error) {
	if err := ctx.Err(); err != nil {
		return domain.Configuration{}, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	return (&memoryTx{s: s}).Configuration()
}

func (s *MemoryStore) Receipt(ctx context.Context, key domain.OperationKey) (domain.Receipt, error) {
	if err := ctx.Err(); err != nil {
		return domain.Receipt{}, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	return (&memoryTx{s: s}).Receipt(key)
}

func (s *MemoryStore) Job(ctx context.Context, id string) (domain.Job, error) {
	if err := ctx.Err(); err != nil {
		return domain.Job{}, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	return (&memoryTx{s: s}).Job(id)
}

func (s *MemoryStore) Upload(ctx context.Context, id string) (domain.Upload, error) {
	if err := ctx.Err(); err != nil {
		return domain.Upload{}, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	return (&memoryTx{s: s}).Upload(id)
}

func (s *MemoryStore) Resource(ctx context.Context, kind, id string) (domain.Resource, error) {
	if err := ctx.Err(); err != nil {
		return domain.Resource{}, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	return (&memoryTx{s: s}).ResourceRow(kind, id)
}

func (s *MemoryStore) Events(ctx context.Context, epoch string, after int64, limit int) ([]domain.Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	if epoch != s.Auth.Library.StreamEpoch {
		return nil, domain.ErrPrecondition
	}
	return (&memoryTx{s: s}).Events(epoch, after, limit)
}

func (s *MemoryStore) Entries(ctx context.Context, contentSetID, after string, limit int) ([]domain.Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	return (&memoryTx{s: s}).Entries(contentSetID, after, limit)
}

func (s *MemoryStore) Ranges(ctx context.Context, uploadID, path string, after int64, limit int) ([]domain.UploadRange, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	return (&memoryTx{s: s}).Ranges(uploadID, path, after, limit)
}

// Collect performs pin-safe GC reservation, raw byte removal, and FinishGC,
// mirroring foundation.Store.Collect for in-memory GC tests.
func (s *MemoryStore) Collect(ctx context.Context, object domain.Object) error {
	var reservation domain.GCReservation
	if err := s.Write(ctx, func(tx storage.WriteTx) error {
		cur, err := tx.Object(object.Hash)
		if err != nil {
			return err
		}
		if cur.State == "deleting" {
			reservation = domain.GCReservation{Hash: cur.Hash, Token: cur.GCToken}
			return nil
		}
		var err2 error
		reservation, err2 = tx.ReserveGC(object.Hash, NewUUID())
		return err2
	}); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.MemoryBytes.DeleteObject(object.Hash)
	return s.Write(ctx, func(tx storage.WriteTx) error {
		return tx.FinishGC(reservation)
	})
}

// Test-only state mutation helpers (replaces direct sql.Open fixture mutations).

// RotateStreamEpoch switches the library stream_epoch in-place (retaining prior events).
func (s *MemoryStore) RotateStreamEpoch(newEpoch string) {
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	s.Auth.Library.StreamEpoch = newEpoch
}

// ResetEvents deletes all events and resets the event sequence counter to zero.
func (s *MemoryStore) ResetEvents() {
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	s.Ops.Events = nil
	s.Ops.EventSeq = 0
}

// EventCountForEpoch returns the number of stored events for a specific stream epoch.
func (s *MemoryStore) EventCountForEpoch(epoch string) int {
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	count := 0
	for _, ev := range s.Ops.Events {
		if ev.StreamEpoch == epoch {
			count++
		}
	}
	return count
}

// DeleteEvent removes the event with the given sequence number.
func (s *MemoryStore) DeleteEvent(seq int64) {
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	filtered := s.Ops.Events[:0]
	for _, ev := range s.Ops.Events {
		if ev.Sequence != seq {
			filtered = append(filtered, ev)
		}
	}
	s.Ops.Events = filtered
}

// UpdateEvent updates an event's kind and body in place by sequence number.
func (s *MemoryStore) UpdateEvent(seq int64, kind string, body []byte) bool {
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	for i := range s.Ops.Events {
		if s.Ops.Events[i].Sequence == seq {
			s.Ops.Events[i].Kind = kind
			s.Ops.Events[i].Body = append([]byte(nil), body...)
			return true
		}
	}
	return false
}

// AppendEventsAtomic appends events and optionally drops the first appended event
// inside a single mutex acquisition, matching atomic SQLite transaction fixture setup.
func (s *MemoryStore) AppendEventsAtomic(epoch string, resourceIDs []string, dropFirst bool) {
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	var firstSeq int64
	for i, id := range resourceIDs {
		s.Ops.EventSeq++
		if i == 0 {
			firstSeq = s.Ops.EventSeq
		}
		s.Ops.Events = append(s.Ops.Events, domain.Event{
			StreamEpoch:  epoch,
			Sequence:     s.Ops.EventSeq,
			ResourceKind: "fixture",
			ResourceID:   id,
			Kind:         "resource.invalidated",
			Revision:     1,
		})
	}
	if dropFirst && firstSeq > 0 {
		filtered := s.Ops.Events[:0]
		for _, ev := range s.Ops.Events {
			if ev.Sequence != firstSeq {
				filtered = append(filtered, ev)
			}
		}
		s.Ops.Events = filtered
	}
}

// SetDocumentLifecycle updates a document's lifecycle and bumps its revision.
func (s *MemoryStore) SetDocumentLifecycle(docID, lifecycle string) bool {
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	d, ok := s.Query.Documents[docID]
	if !ok {
		return false
	}
	d.Lifecycle = lifecycle
	d.Revision++
	s.Query.Documents[docID] = d
	return true
}

// SourceObservationSummaries satisfies storage.SourceReadStore.
func (s *MemoryStore) SourceObservationSummaries(ctx context.Context) ([]domain.SourceStatus, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	return s.computeObservationSummaries(""), nil
}

var (
	_ storage.Store           = (*MemoryStore)(nil)
	_ storage.SourceReadStore = (*MemoryStore)(nil)
)
