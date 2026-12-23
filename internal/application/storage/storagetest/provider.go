package storagetest

import (
	"encoding/json"
	"maps"
	"reflect"
	"sort"
	"time"

	"haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// ReconcileIntent tracks a pending or executing reconciliation intent in ProviderMemory,
// matching SQLite's provider_reconcile_intents CHECK(state IN ('pending','executing')).
type ReconcileIntent struct {
	JobID     string
	AttemptID string
	State     string // pending, executing
	Runtime   string
}

// ProviderRestoreFact records an orphaned restore carrier fact in ProviderMemory.
type ProviderRestoreFact struct {
	ID              string
	SHA             string
	JobID           string
	Generation      int64
	PrincipalID     string
	JobState        string
	CancelRequested bool
	RequestID       string
	SessionID       string
	Target          json.RawMessage
}

// ProviderMemory holds durable provider attempts, inputs, retry/reconcile authorizations,
// transport audit, and lookup audit state.
type ProviderMemory struct {
	Attempts           map[string]domain.ProviderAttempt
	Orphans            map[string]ProviderRestoreFact
	RestartGen         map[string]int64
	ByJob              map[string][]string
	Inputs             map[string][]domain.ProviderInput
	RetryAuth          map[string]map[int64]bool
	LinkedAuth         map[string]string          // jobID -> decision ("retry" or "reconcile_only")
	LinkedPredecessors map[string]map[string]bool // jobID -> priorAttemptID -> authorized
	ReconcileIntents   map[string]ReconcileIntent // jobID\x00attemptID -> intent
	Transport          map[string]domain.ProviderTransport
	Lookups            map[string][]domain.ProviderLookup
}

func newProviderMemory() ProviderMemory {
	return ProviderMemory{
		Attempts:           map[string]domain.ProviderAttempt{},
		Orphans:            map[string]ProviderRestoreFact{},
		RestartGen:         map[string]int64{},
		ByJob:              map[string][]string{},
		Inputs:             map[string][]domain.ProviderInput{},
		RetryAuth:          map[string]map[int64]bool{},
		LinkedAuth:         map[string]string{},
		LinkedPredecessors: map[string]map[string]bool{},
		ReconcileIntents:   map[string]ReconcileIntent{},
		Transport:          map[string]domain.ProviderTransport{},
		Lookups:            map[string][]domain.ProviderLookup{},
	}
}

func (m *ProviderMemory) clone() ProviderMemory {
	out := ProviderMemory{
		Attempts:           maps.Clone(m.Attempts),
		Orphans:            maps.Clone(m.Orphans),
		RestartGen:         maps.Clone(m.RestartGen),
		ByJob:              make(map[string][]string, len(m.ByJob)),
		Inputs:             make(map[string][]domain.ProviderInput, len(m.Inputs)),
		RetryAuth:          make(map[string]map[int64]bool, len(m.RetryAuth)),
		LinkedAuth:         maps.Clone(m.LinkedAuth),
		LinkedPredecessors: make(map[string]map[string]bool, len(m.LinkedPredecessors)),
		ReconcileIntents:   maps.Clone(m.ReconcileIntents),
		Transport:          maps.Clone(m.Transport),
		Lookups:            make(map[string][]domain.ProviderLookup, len(m.Lookups)),
	}
	for k, v := range m.ByJob {
		out.ByJob[k] = append([]string(nil), v...)
	}
	for k, v := range m.Inputs {
		out.Inputs[k] = append([]domain.ProviderInput(nil), v...)
	}
	for k, v := range m.RetryAuth {
		out.RetryAuth[k] = maps.Clone(v)
	}
	for k, v := range m.LinkedPredecessors {
		out.LinkedPredecessors[k] = maps.Clone(v)
	}
	for k, v := range m.Lookups {
		out.Lookups[k] = append([]domain.ProviderLookup(nil), v...)
	}
	return out
}

func (m *ProviderMemory) populateProviderJob(j *domain.Job) {
	pending := 0
	for _, intent := range m.ReconcileIntents {
		if intent.JobID == j.ID && (intent.State == "pending" || intent.State == "executing") {
			pending++
		}
	}
	type attemptFact struct {
		id         string
		generation int64
		state      string
		unresolved bool
	}
	isUnresolved := func(st string) bool {
		return st == "dispatching" || st == "running" || st == "outcome_unknown"
	}
	var facts []attemptFact
	for _, id := range m.ByJob[j.ID] {
		a := m.Attempts[id]
		facts = append(facts, attemptFact{id: a.ID, generation: a.Generation, state: a.State, unresolved: isUnresolved(a.State)})
	}
	reconcileLinked := m.LinkedAuth[j.ID] == "reconcile_only"
	for _, orphan := range m.Orphans {
		if orphan.JobID == j.ID || (reconcileLinked && m.LinkedPredecessors[j.ID][orphan.ID]) {
			facts = append(facts, attemptFact{id: orphan.ID, generation: orphan.Generation, state: orphan.JobState, unresolved: isUnresolved(orphan.JobState)})
		}
	}
	unique := make(map[string]bool, len(facts))
	var latest attemptFact
	hasLatest := false
	for _, f := range facts {
		unique[f.id] = unique[f.id] || f.unresolved
		if !hasLatest || f.generation > latest.generation || (f.generation == latest.generation && f.unresolved && !latest.unresolved) {
			latest = f
			hasLatest = true
		}
	}
	summary := &domain.ProviderAttemptSummary{
		Count:                 len(unique),
		ReconciliationPending: pending,
		LatestState:           latest.state,
	}
	for _, unresolved := range unique {
		if unresolved {
			summary.Unknown++
		}
	}
	if summary.Unknown > 0 {
		summary.UnknownReason = "outcome_unknown"
	}
	j.ProviderAttempts = summary
}

// RetainProviderOrphan records an orphan restore fact in ProviderMemory (test helper replacing sqlite.RetainProviderOrphans).
func (s *MemoryStore) RetainProviderOrphan(fact ProviderRestoreFact) {
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	s.Provider.Orphans[fact.ID] = fact
}

// SimulateRestart simulates a store reopen matching sqlite.Store.recoverLocalJobs:
// preserves RuntimeGeneration and StreamEpoch, resets executing reconcile intents
// to pending, marks dispatching/running provider attempts as outcome_unknown
// (reason=transport_unknown), bumps restart_generation (matching application_generation
// or restart_generation) and attempt_generation on running/cancelling/reconciling/
// paused+cancel_requested jobs, marks them interrupted, and emits job.updated events.
func (s *MemoryStore) SimulateRestart() {
	s.BaseStore.Lock()
	defer s.BaseStore.Unlock()
	needsRecovery := func(j domain.Job) bool {
		return j.State == "running" || j.State == "cancelling" || j.State == "reconciling" || (j.State == "paused" && j.CancelRequested)
	}
	needsJobs := map[string]int64{}
	for id, j := range s.Ops.Jobs {
		if needsRecovery(j) {
			needsJobs[id] = j.AttemptGeneration
		}
	}
	pending := 0
	for _, intent := range s.Provider.ReconcileIntents {
		if intent.State == "executing" {
			pending++
		}
	}
	for _, a := range s.Provider.Attempts {
		if a.State == "dispatching" || a.State == "running" {
			pending++
		}
	}
	if len(needsJobs) == 0 && pending == 0 {
		return
	}
	for k, intent := range s.Provider.ReconcileIntents {
		if intent.State == "executing" {
			intent.State = "pending"
			intent.Runtime = ""
			s.Provider.ReconcileIntents[k] = intent
		}
	}
	for id, a := range s.Provider.Attempts {
		if prevGen, ok := needsJobs[a.JobID]; ok {
			if a.State == "result_saved" || a.State == "dispatching" || a.State == "running" || a.State == "outcome_unknown" {
				if a.ApplyGeneration == prevGen || s.Provider.RestartGen[id] == prevGen {
					s.Provider.RestartGen[id] = prevGen + 1
				}
			}
		}
		if a.State == "dispatching" || a.State == "running" {
			a.State = "outcome_unknown"
			a.Reason = "transport_unknown"
			s.Provider.Attempts[id] = a
		}
	}
	jobIDs := make([]string, 0, len(needsJobs))
	for id := range needsJobs {
		jobIDs = append(jobIDs, id)
	}
	sort.Strings(jobIDs)
	for _, id := range jobIDs {
		j := s.Ops.Jobs[id]
		j.State = "interrupted"
		j.AttemptGeneration++
		j.Revision++
		s.Ops.Jobs[id] = j
		s.Ops.EventSeq++
		s.Ops.Events = append(s.Ops.Events, domain.Event{
			StreamEpoch:  s.Auth.Library.StreamEpoch,
			Sequence:     s.Ops.EventSeq,
			ResourceKind: "job",
			ResourceID:   id,
			Kind:         "job.updated",
			Revision:     j.Revision,
		})
	}
}

func (m *ProviderMemory) hasUnresolvedAttempt(jobID string) bool {
	for _, id := range m.ByJob[jobID] {
		a := m.Attempts[id]
		if a.State == "dispatching" || a.State == "running" || a.State == "outcome_unknown" {
			return true
		}
	}
	for _, o := range m.Orphans {
		if o.JobID == jobID {
			return true
		}
	}
	return false
}

func (m *ProviderMemory) hasSavedResult(jobID string) bool {
	for _, id := range m.ByJob[jobID] {
		if m.Attempts[id].State == "result_saved" {
			return true
		}
	}
	return false
}

func (t *memoryTx) providerUpdated(jobID string) error {
	j, ok := t.s.Ops.Jobs[jobID]
	if !ok {
		return nil
	}
	j.Revision++
	t.s.Ops.Jobs[jobID] = j
	return t.jobUpdated(jobID)
}

func (t *memoryTx) ProviderAttempt(id string) (domain.ProviderAttempt, error) {
	a, ok := t.s.Provider.Attempts[id]
	if !ok {
		return domain.ProviderAttempt{}, domain.ErrNotFound
	}
	if tr, ok := t.s.Provider.Transport[id]; ok {
		cp := tr
		a.Transport = &cp
	}
	return a, nil
}

func (t *memoryTx) ProviderAttempts(jobID string) ([]domain.ProviderAttempt, error) {
	ids := t.s.Provider.ByJob[jobID]
	out := make([]domain.ProviderAttempt, 0, len(ids))
	for _, id := range ids {
		a, err := t.ProviderAttempt(id)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Generation < out[j].Generation })
	return out, nil
}

func (t *memoryTx) ProviderInputs(attemptID string) ([]domain.ProviderInput, error) {
	return append([]domain.ProviderInput(nil), t.s.Provider.Inputs[attemptID]...), nil
}

func (t *memoryTx) PrepareProviderAttempt(a domain.ProviderAttempt, inputs []domain.ProviderInput) error {
	if a.ID == "" || a.MayHaveDispatched || a.State != "prepared" || a.RequestID != "" || a.SessionID != "" || a.ResultHash != "" || a.Reason != "" || len(a.RequestSHA) != 64 {
		return domain.ErrInvalidTarget
	}
	if err := storage.GuardProvider(t, a); err != nil {
		return err
	}
	j, err := t.Job(a.JobID)
	if err != nil {
		return err
	}
	var scope domain.ProviderScope
	if json.Unmarshal(j.Scope, &scope) != nil {
		return domain.ErrInvalidTarget
	}
	owned, err := storage.ProviderInputObjects(t, scope)
	if err != nil {
		return err
	}
	if len(scope.ReadIDs) != len(inputs) {
		return domain.ErrInvalidTarget
	}
	if a.ApplyGeneration == 0 {
		a.ApplyGeneration = a.Generation
	}
	if a.Provider == "" && scope.ProviderID != "" {
		a.Provider = scope.ProviderID
	}
	t.s.Provider.Attempts[a.ID] = a
	t.s.Provider.ByJob[a.JobID] = append(t.s.Provider.ByJob[a.JobID], a.ID)
	t.s.Provider.Inputs[a.ID] = append([]domain.ProviderInput(nil), inputs...)
	for _, v := range inputs {
		if err := t.AcquirePin(domain.Pin{ID: a.ID + ":" + v.ReadID, Kind: "provider_attempt", OwnerID: a.ID, Hash: v.Hash}); err != nil {
			return err
		}
	}
	for _, obj := range owned {
		if err := t.AcquirePin(domain.Pin{ID: a.ID + ":owned:" + obj.Hash, Kind: "provider_attempt", OwnerID: a.ID, Hash: obj.Hash}); err != nil {
			return err
		}
	}
	return t.providerUpdated(a.JobID)
}

func (t *memoryTx) DispatchProviderAttempt(id string) error {
	a, err := t.ProviderAttempt(id)
	if err != nil {
		return err
	}
	if a.State != "prepared" {
		return domain.ErrTransition
	}
	if err := storage.GuardProvider(t, a); err != nil {
		return err
	}
	a.State = "dispatching"
	a.MayHaveDispatched = true
	t.s.Provider.Attempts[id] = a
	return t.providerUpdated(a.JobID)
}

func (t *memoryTx) ObserveProviderInput(id, readID, origin string) error {
	if origin != "daemon_supplied" && origin != "native_observed" {
		return domain.ErrInvalidTarget
	}
	a, err := t.ProviderAttempt(id)
	if err != nil {
		return err
	}
	if a.State != "dispatching" && a.State != "running" && a.State != "outcome_unknown" {
		return domain.ErrTransition
	}
	inputs := t.s.Provider.Inputs[id]
	for i := range inputs {
		if inputs[i].ReadID == readID {
			if inputs[i].ObservedOrigin != "" && inputs[i].ObservedOrigin != origin {
				return domain.ErrConflict
			}
			if inputs[i].ObservedOrigin == "" {
				inputs[i].ObservedOrigin = origin
				ts := time.Now().UTC().Format(time.RFC3339Nano)
				inputs[i].ObservedAt = &ts
				t.s.Provider.Inputs[id] = inputs
			}
			return nil
		}
	}
	return domain.ErrNotFound
}

func (t *memoryTx) ObserveProviderAttempt(id, state, requestID, sessionID, reason string) error {
	a, err := t.ProviderAttempt(id)
	if err != nil {
		return err
	}
	if a.State == "prepared" && (requestID != "" || sessionID != "" || reason == "cancel_confirmed" || reason == "result_unavailable") {
		return domain.ErrTransition
	}
	allowed := false
	switch a.State {
	case "dispatching", "running":
		allowed = state == "running" || state == "failed" || state == "cancelled" || state == "outcome_unknown"
	case "outcome_unknown":
		allowed = state == "failed" || state == "cancelled" || state == "outcome_unknown"
	case "prepared":
		allowed = state == "cancelled" || state == "failed"
	}
	if !allowed {
		return domain.ErrTransition
	}
	if requestID == "" {
		requestID = a.RequestID
	}
	if sessionID == "" {
		sessionID = a.SessionID
	}
	if a.Transport != nil && a.Transport.SetupThread != "" && sessionID != "" && a.Transport.SetupThread != sessionID {
		return domain.ErrConflict
	}
	if (a.RequestID != "" && requestID != a.RequestID) || (a.SessionID != "" && sessionID != a.SessionID) {
		return domain.ErrConflict
	}
	if a.Reason == "result_retrieval_pending" && state == "outcome_unknown" {
		reason = a.Reason
	}
	if a.State != "prepared" {
		a.MayHaveDispatched = true
	}
	a.State = state
	a.RequestID = requestID
	a.SessionID = sessionID
	a.Reason = reason
	t.s.Provider.Attempts[id] = a
	return t.providerUpdated(a.JobID)
}

func (t *memoryTx) SaveProviderResult(id string, o domain.Object) error {
	a, err := t.ProviderAttempt(id)
	if err != nil {
		return err
	}
	if a.State != "dispatching" && a.State != "running" && a.State != "outcome_unknown" {
		return domain.ErrTransition
	}
	actual, err := t.Object(o.Hash)
	if err != nil {
		return err
	}
	if actual.State != "ready" || actual.Size != o.Size {
		return domain.ErrInvalidTarget
	}
	if err := t.AcquirePin(domain.Pin{ID: a.ID + ":result", Kind: "provider_attempt", OwnerID: a.ID, Hash: o.Hash}); err != nil {
		return err
	}
	a.State = "result_saved"
	a.ResultHash = o.Hash
	a.Reason = ""
	t.s.Provider.Attempts[id] = a
	return t.providerUpdated(a.JobID)
}

func (t *memoryTx) ApplyProviderResult(id string, apply func(storage.WriteTx) error) error {
	a, err := t.ProviderAttempt(id)
	if err != nil {
		return err
	}
	if a.State != "result_saved" || a.ResultHash == "" {
		return domain.ErrTransition
	}
	if obj, err := t.Object(a.ResultHash); err != nil || obj.State != "ready" {
		return domain.ErrReconciliation
	}
	if err := storage.GuardProvider(t, a); err != nil {
		return err
	}
	resJSON, _ := json.Marshal(map[string]string{"attempt_id": a.ID, "result_sha256": a.ResultHash})
	if err := t.SetJobResult(a.JobID, resJSON); err != nil {
		return err
	}
	if apply != nil {
		if err := apply(t); err != nil {
			return err
		}
	}
	j, err := t.Job(a.JobID)
	if err != nil {
		return err
	}
	if j.Kind == "generation" && j.State == "paused" && j.Error == "VERSION_CONFLICT" {
		return nil
	}
	return t.FinishJob(a.JobID, a.ApplyGeneration, "", nil)
}

func (t *memoryTx) RebindProviderResult(id string) error {
	a, err := t.ProviderAttempt(id)
	if err != nil {
		return err
	}
	if a.State != "result_saved" {
		return domain.ErrTransition
	}
	if obj, err := t.Object(a.ResultHash); err != nil || obj.State != "ready" {
		return domain.ErrReconciliation
	}
	j, err := t.Job(a.JobID)
	if err != nil {
		return err
	}
	restart := t.s.Provider.RestartGen[id]
	if a.ApplyGeneration != j.AttemptGeneration && restart != j.AttemptGeneration && !(j.State == "queued" && a.ApplyGeneration == j.AttemptGeneration+1) {
		return domain.ErrStaleWorker
	}
	a.ApplyGeneration = j.AttemptGeneration
	if j.State == "queued" {
		a.ApplyGeneration++
		if err := storage.GuardProviderContinuation(t, a); err != nil {
			return err
		}
	} else if err := storage.GuardProvider(t, a); err != nil {
		return err
	}
	if _, err := storage.ProviderSavedObjects(t, a); err != nil {
		return err
	}
	t.s.Provider.Attempts[id] = a
	return nil
}

func (t *memoryTx) PauseProviderJob(id, reason string) error {
	j, err := t.JobRow(id)
	if err != nil {
		return err
	}
	if (!domain.ProviderJob(j.Kind) && j.Kind != "scan") || jobTerminal(j.State) {
		return domain.ErrTransition
	}
	j.State = "paused"
	j.Error = reason
	j.Revision++
	t.s.Ops.Jobs[id] = j
	return t.jobUpdated(id)
}

func (t *memoryTx) RequeueProviderJob(id string, expectedGeneration int64) error {
	j, err := t.Job(id)
	if err != nil {
		return err
	}
	if j.State != "running" || j.CancelRequested || j.AttemptGeneration != expectedGeneration || !domain.ProviderJob(j.Kind) {
		return domain.ErrStaleWorker
	}
	if t.s.Provider.RetryAuth[id][expectedGeneration-1] {
		if t.s.Provider.RetryAuth[id] == nil {
			t.s.Provider.RetryAuth[id] = map[int64]bool{}
		}
		t.s.Provider.RetryAuth[id][expectedGeneration] = true
	}
	j.State = "queued"
	j.Error = ""
	j.Revision++
	t.s.Ops.Jobs[id] = j
	return t.jobUpdated(id)
}

func sameProviderTarget(a, b json.RawMessage) bool {
	var left, right any
	if len(a) == 0 || len(b) == 0 || json.Unmarshal(a, &left) != nil || json.Unmarshal(b, &right) != nil {
		return false
	}
	return reflect.DeepEqual(left, right)
}

func reliableProviderLookup(v domain.ProviderLookup) bool {
	return v.BackendState == "completed" || v.BackendState == "failed" || (v.BackendState == "interrupted" && v.Source == "live_event")
}

func (t *memoryTx) AuthorizeProviderRetry(jobID string, predecessors []string) error {
	j, err := t.Job(jobID)
	if err != nil {
		return err
	}
	if !domain.ProviderJob(j.Kind) || j.State != "queued" || j.CancelRequested || len(predecessors) == 0 {
		return domain.ErrTransition
	}
	var scope domain.ProviderScope
	if json.Unmarshal(j.Scope, &scope) != nil {
		return domain.ErrInvalidTarget
	}
	auth, err := t.AuthState()
	if err != nil {
		return err
	}
	if scope.PrincipalID != auth.OwnerID || scope.AuthEpoch != auth.AuthEpoch {
		return domain.ErrDenied
	}
	linked := false
	seen := map[string]bool{}
	if t.s.Provider.LinkedPredecessors[jobID] == nil {
		t.s.Provider.LinkedPredecessors[jobID] = map[string]bool{}
	}
	for _, id := range predecessors {
		if id == "" || seen[id] {
			return domain.ErrInvalidTarget
		}
		seen[id] = true
		fact, fromOrphan := t.s.Provider.Orphans[id]
		if !fromOrphan {
			a, err := t.ProviderAttempt(id)
			if err != nil {
				return err
			}
			prior, err := t.Job(a.JobID)
			if err != nil {
				return err
			}
			var priorScope domain.ProviderScope
			if json.Unmarshal(prior.Scope, &priorScope) != nil {
				return domain.ErrInvalidTarget
			}
			fact = ProviderRestoreFact{
				ID:              a.ID,
				SHA:             a.RequestSHA,
				JobID:           prior.ID,
				PrincipalID:     priorScope.PrincipalID,
				JobState:        prior.State,
				CancelRequested: prior.CancelRequested,
				Target:          priorScope.Target,
			}
		}
		if !sameProviderTarget(fact.Target, scope.Target) {
			return domain.ErrDenied
		}
		if fact.JobID == jobID || fact.SHA != scope.RequestSHA || fact.PrincipalID != scope.PrincipalID {
			return domain.ErrDenied
		}
		if !fromOrphan && !fact.CancelRequested && !jobTerminal(fact.JobState) {
			return domain.ErrTransition
		}
		_, originalExists := t.s.Ops.Jobs[fact.JobID]
		if fact.JobID == j.ParentID || (fromOrphan && !originalExists && j.ParentID == "") {
			linked = true
		}
		t.s.Provider.LinkedPredecessors[jobID][id] = true
	}
	if !linked {
		return domain.ErrInvalidTarget
	}
	t.s.Provider.LinkedAuth[jobID] = "retry"
	return t.providerUpdated(jobID)
}

func (t *memoryTx) AuthorizeProviderReconciliation(jobID string, ids []string) error {
	j, err := t.Job(jobID)
	if err != nil {
		return err
	}
	if !domain.ProviderJob(j.Kind) || j.CancelRequested || j.State != "queued" || j.AttemptGeneration != 1 || j.ParentID != "" || len(j.Result) > 0 || len(ids) == 0 {
		return domain.ErrTransition
	}
	var scope domain.ProviderScope
	if json.Unmarshal(j.Scope, &scope) != nil {
		return domain.ErrInvalidTarget
	}
	if scope.TargetSetID != "" || len(scope.ReadIDs) > 0 {
		return domain.ErrTransition
	}
	if len(t.s.Provider.ByJob[jobID]) > 0 || len(t.s.Provider.LinkedPredecessors[jobID]) > 0 || len(t.s.Provider.RetryAuth[jobID]) > 0 {
		return domain.ErrTransition
	}
	auth, err := t.AuthState()
	if err != nil {
		return err
	}
	if scope.PrincipalID != auth.OwnerID || scope.AuthEpoch != auth.AuthEpoch {
		return domain.ErrDenied
	}
	hold, err := t.RecoveryHold()
	if err != nil {
		return err
	}
	if hold != nil && hold.State != "reviewed" {
		return domain.ErrReconciliation
	}
	if t.s.Provider.LinkedPredecessors[jobID] == nil {
		t.s.Provider.LinkedPredecessors[jobID] = map[string]bool{}
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			return domain.ErrInvalidTarget
		}
		seen[id] = true
		fact, ok := t.s.Provider.Orphans[id]
		if !ok {
			return domain.ErrNotFound
		}
		if fact.PrincipalID != scope.PrincipalID || fact.SHA != scope.RequestSHA || !sameProviderTarget(fact.Target, scope.Target) {
			return domain.ErrDenied
		}
		t.s.Provider.LinkedPredecessors[jobID][id] = true
		grant, _ := json.Marshal(struct {
			AuthEpoch string `json:"auth_epoch"`
		}{AuthEpoch: auth.AuthEpoch})
		t.s.Ops.Resources[resKey("provider_reconciliation_authority", jobID)] = domain.Resource{
			Kind:     "provider_reconciliation_authority",
			ID:       jobID,
			Revision: 1,
			Value:    grant,
		}
		t.s.Provider.ReconcileIntents[jobID+"\x00"+id] = ReconcileIntent{
			JobID:     jobID,
			AttemptID: id,
			State:     "pending",
		}
	}
	t.s.Provider.LinkedAuth[jobID] = "reconcile_only"
	cur := t.s.Ops.Jobs[jobID]
	cur.State = "reconciling"
	cur.Revision++
	t.s.Ops.Jobs[jobID] = cur
	return t.providerUpdated(jobID)
}

func (t *memoryTx) CheckProviderPolicy(a domain.ProviderAttempt) error {
	if t.s.Provider.LinkedAuth[a.JobID] == "reconcile_only" {
		return domain.ErrTransition
	}
	j, err := t.Job(a.JobID)
	if err != nil {
		return err
	}
	var scope domain.ProviderScope
	if json.Unmarshal(j.Scope, &scope) != nil {
		return domain.ErrInvalidTarget
	}
	if j.Kind == "maintenance" {
		st := a.State
		if j.State == "reconciling" {
			st = "reconciling"
		}
		if err = storage.AuthorizeMaintenance(t, j, scope, a.ID, st); err != nil {
			return err
		}
	}
	if j.Kind == "generation" {
		g, err := t.GenerationIntent(j.ID)
		if err != nil {
			return err
		}
		if j.State == "queued" && a.State == "result_saved" {
			err = storage.GuardGenerationContinuation(t, g, scope, a)
		} else {
			err = storage.GuardGenerationLink(t, g, scope)
		}
		if err != nil {
			return err
		}
		if g.Link != nil && g.Link.AdmissionKind == "scan_policy" && (a.State == "prepared" || a.State == "") {
			if err = storage.GuardScanGeneration(t, *g.Link, scope, a.ID, false); err != nil {
				return err
			}
		}
	}
	for _, readID := range scope.ReadIDs {
		read, ok := t.s.Source.SourceCaptureReads[readID]
		if !ok {
			if scope.ProviderID != "" {
				return domain.ErrDenied
			}
			continue
		}
		capRec, ok := t.s.Source.SourceCaptures[read.CaptureID]
		if !ok || scope.ProviderID == "" || capRec.State != "completed" || read.Availability != "available" {
			return domain.ErrDenied
		}
		if err = storage.GuardSourceInput(t, scope, readID); err != nil {
			return err
		}
		var reqSel struct {
			VersionID string `json:"version_id"`
		}
		if len(capRec.Selection) > 0 {
			_ = json.Unmarshal(capRec.Selection, &reqSel)
		}
		if reqSel.VersionID != "" {
			target, _ := json.Marshal(map[string]string{"project_id": capRec.ProjectID, "version_id": reqSel.VersionID})
			if err = storage.AuthorizeTarget(t, target); err != nil {
				return err
			}
		}
		if _, err = storage.ManagedSourcePolicy(t, capRec.ProjectID, read.SourceID, scope.ProviderID); err != nil {
			return err
		}
	}
	if j.ConfigRevision < 1 || j.ConfigRevision > t.s.Config.Current.Revision {
		return domain.ErrNotFound
	}
	return nil
}

func (t *memoryTx) RecordProviderTransport(attemptID string, v domain.ProviderTransport) error {
	a, ok := t.s.Provider.Attempts[attemptID]
	if !ok {
		return domain.ErrNotFound
	}
	if t.s.Providers != nil {
		decl, found := t.s.Providers.Lookup(v.Provider)
		if !found || decl.ValidateTransport(v) != nil {
			return domain.ErrInvalidTarget
		}
		if a.Provider != "" && a.Provider != v.Provider {
			return domain.ErrInvalidTarget
		}
	}
	if a.Provider == "" && v.Provider != "" {
		a.Provider = v.Provider
		t.s.Provider.Attempts[attemptID] = a
	}
	t.s.Provider.Transport[attemptID] = v
	return nil
}

func (t *memoryTx) RecordProviderLookup(attemptID, jobID string, l domain.ProviderLookup) error {
	if err := t.GuardProviderLookup(jobID, attemptID); err != nil {
		return err
	}
	switch l.BackendState {
	case "completed", "interrupted", "failed", "inProgress":
	default:
		return domain.ErrInvalidTarget
	}
	if l.ObservedAt == "" {
		return domain.ErrInvalidTarget
	}
	a, err := t.ProviderAttempt(attemptID)
	if err != nil {
		return err
	}
	if a.Transport == nil {
		return domain.ErrReconciliation
	}
	if l.Source != "" && l.Source != "history" && l.Source != "live_event" {
		return domain.ErrInvalidTarget
	}
	if tr, ok := t.s.Provider.Transport[attemptID]; ok {
		if prev := tr.LastLookup; prev != nil && reliableProviderLookup(*prev) {
			if reliableProviderLookup(l) && prev.BackendState != l.BackendState {
				return domain.ErrConflict
			}
			if !reliableProviderLookup(l) {
				return nil
			}
		}
		tr.LastLookup = &l
		t.s.Provider.Transport[attemptID] = tr
	}
	t.s.Provider.Lookups[attemptID] = append(t.s.Provider.Lookups[attemptID], l)
	return nil
}

func (t *memoryTx) GuardProviderPayload(jobID, attemptID string, reconcile bool) error {
	a, err := t.ProviderAttempt(attemptID)
	if err != nil {
		return err
	}
	if a.JobID != jobID || a.Runtime == "" {
		return domain.ErrDenied
	}
	if !reconcile {
		return storage.GuardProvider(t, a)
	}
	intent, ok := t.s.Provider.ReconcileIntents[jobID+"\x00"+attemptID]
	if !ok || intent.State != "executing" {
		return domain.ErrDenied
	}
	if intent.Runtime != t.s.Auth.Library.RuntimeGeneration {
		return domain.ErrStaleWorker
	}
	j, err := t.Job(jobID)
	if err != nil {
		return err
	}
	if j.CancelRequested || jobTerminal(j.State) {
		return domain.ErrDenied
	}
	a.Runtime = intent.Runtime
	return storage.GuardProviderReconciliation(t, j, a)
}

func (t *memoryTx) GuardProviderLookup(jobID, attemptID string) error {
	intent, ok := t.s.Provider.ReconcileIntents[jobID+"\x00"+attemptID]
	if !ok || intent.State != "executing" {
		return domain.ErrNotFound
	}
	if intent.Runtime != t.s.Auth.Library.RuntimeGeneration {
		return domain.ErrStaleWorker
	}
	j, err := t.Job(jobID)
	if err != nil {
		return err
	}
	var scope domain.ProviderScope
	if json.Unmarshal(j.Scope, &scope) != nil {
		return domain.ErrDenied
	}
	auth, err := t.AuthState()
	if err != nil {
		return err
	}
	if scope.PrincipalID != auth.OwnerID {
		if j.Kind != "maintenance" {
			return domain.ErrDenied
		}
		if _, hasGrant := t.s.Ops.Resources[resKey("provider_reconciliation_authority", jobID)]; !hasGrant {
			p, pErr := t.WorkflowPrincipal(scope.PrincipalID)
			if pErr != nil || !p.Active {
				return domain.ErrDenied
			}
		}
	}
	if scope.AuthEpoch != auth.AuthEpoch {
		res, hasGrant := t.s.Ops.Resources[resKey("provider_reconciliation_authority", jobID)]
		if !hasGrant {
			return domain.ErrDenied
		}
		var grant struct {
			AuthEpoch string `json:"auth_epoch"`
		}
		if json.Unmarshal(res.Value, &grant) != nil || grant.AuthEpoch != auth.AuthEpoch {
			return domain.ErrDenied
		}
	}
	return nil
}

func (t *memoryTx) NextProviderReconciliation(jobID string) (string, error) {
	var best string
	for _, intent := range t.s.Provider.ReconcileIntents {
		if intent.JobID == jobID && intent.State == "pending" {
			if best == "" || intent.AttemptID < best {
				best = intent.AttemptID
			}
		}
	}
	if best == "" {
		return "", domain.ErrNotFound
	}
	return best, nil
}

func (t *memoryTx) ClaimProviderReconciliation(jobID, attemptID string) error {
	key := jobID + "\x00" + attemptID
	intent, ok := t.s.Provider.ReconcileIntents[key]
	if !ok || intent.State != "pending" {
		return domain.ErrTransition
	}
	intent.State = "executing"
	intent.Runtime = t.s.Auth.Library.RuntimeGeneration
	t.s.Provider.ReconcileIntents[key] = intent
	return nil
}

func (t *memoryTx) AbandonProviderReconciliation(jobID, attemptID, runtime string, generation int64, reason string) error {
	key := jobID + "\x00" + attemptID
	intent, ok := t.s.Provider.ReconcileIntents[key]
	if !ok || intent.State != "executing" {
		return domain.ErrNotFound
	}
	if runtime == "" || intent.Runtime != runtime || t.s.Auth.Library.RuntimeGeneration != runtime {
		return domain.ErrStaleWorker
	}
	j, err := t.Job(jobID)
	if err != nil {
		return err
	}
	if j.AttemptGeneration != generation && !(j.CancelRequested && j.AttemptGeneration == generation+1) {
		return domain.ErrStaleWorker
	}
	if reason != "provider_accounting_unavailable" {
		return domain.ErrInvalidTarget
	}
	for k, item := range t.s.Provider.ReconcileIntents {
		if item.JobID == jobID {
			delete(t.s.Provider.ReconcileIntents, k)
		}
	}
	delete(t.s.Ops.Resources, resKey("provider_reconciliation_authority", jobID))

	a, err := t.ProviderAttempt(attemptID)
	if err != nil {
		return err
	}
	if a.State == "dispatching" || a.State == "running" {
		if err = t.ObserveProviderAttempt(attemptID, "outcome_unknown", "", "", "transport_unknown"); err != nil {
			return err
		}
	}
	if !jobTerminal(j.State) {
		if j.CancelRequested {
			return t.ConfirmStop(jobID, j.AttemptGeneration)
		}
		return t.PauseProviderJob(jobID, reason)
	}
	return t.providerUpdated(jobID)
}

func (t *memoryTx) ResumeProviderJob(id string, generation int64, decision string) (domain.Job, error) {
	j, err := t.Job(id)
	if err != nil {
		return j, err
	}
	if j.AttemptGeneration != generation {
		return j, domain.ErrPrecondition
	}
	if !domain.ProviderJob(j.Kind) {
		return j, domain.ErrTransition
	}
	if j.Kind == "generation" && decision != "reconcile_only" {
		var scope domain.ProviderScope
		if json.Unmarshal(j.Scope, &scope) != nil {
			return j, domain.ErrInvalidTarget
		}
		if scope.Invocation != nil && scope.Invocation.Generation != nil {
			intent, err := t.GenerationIntent(j.ID)
			if err != nil {
				return j, err
			}
			if !intent.AdmissionReady {
				return j, domain.ErrReconciliation
			}
			if decision == "retry" && intent.PreparedVersion != nil {
				return j, domain.ErrTransition
			}
		}
	}
	if j.Kind == "question" && decision != "reconcile_only" {
		var scope domain.ProviderScope
		if json.Unmarshal(j.Scope, &scope) != nil {
			return j, domain.ErrInvalidTarget
		}
		if scope.Invocation != nil && scope.Invocation.Question != nil {
			question, err := t.QuestionByJob(j.ID)
			if err != nil {
				return j, err
			}
			if !question.AdmissionReady {
				return j, domain.ErrReconciliation
			}
			if decision == "retry" && question.PreparedAnswer != nil {
				return j, domain.ErrTransition
			}
		}
	}
	if j.CancelRequested && decision != "reconcile_only" {
		return j, domain.ErrTransition
	}
	hold, err := t.RecoveryHold()
	if err != nil {
		return j, err
	}
	if hold != nil && hold.State != "reviewed" {
		return j, domain.ErrReconciliation
	}
	if t.s.Provider.LinkedAuth[id] == "reconcile_only" && decision != "reconcile_only" {
		return j, domain.ErrTransition
	}
	terminalReconcile := jobTerminal(j.State) && decision == "reconcile_only"
	if j.State != "paused" && !(j.State == "interrupted" && decision == "reconcile_only") && !terminalReconcile {
		return j, domain.ErrTransition
	}
	_, restoreHeld := t.s.Ops.Resources[resKey("restore_job_hold", id)]
	if restoreHeld && decision != "reconcile_only" {
		return j, domain.ErrReconciliation
	}
	rows, err := t.ProviderAttempts(id)
	if err != nil {
		return j, err
	}
	unknown := j.ProviderAttempts != nil && j.ProviderAttempts.Unknown > 0
	for _, a := range rows {
		if a.State == "dispatching" || a.State == "running" || a.State == "outcome_unknown" {
			unknown = true
		}
	}
	for _, intent := range t.s.Provider.ReconcileIntents {
		if intent.JobID == id && intent.State == "executing" && intent.Runtime == t.s.Auth.Library.RuntimeGeneration {
			return j, domain.ErrReconciliation
		}
	}
	state := "queued"
	var selectedSaved string
	switch decision {
	case "reconcile_only":
		eligible := false
		for _, a := range rows {
			if a.State == "dispatching" || a.State == "running" || a.State == "outcome_unknown" {
				eligible = true
			}
		}
		if !eligible && !restoreHeld && (j.ProviderAttempts == nil || j.ProviderAttempts.ReconciliationPending == 0) {
			return j, domain.ErrTransition
		}
		if terminalReconcile && !unknown && !restoreHeld && (j.ProviderAttempts == nil || j.ProviderAttempts.ReconciliationPending == 0) {
			return j, domain.ErrTransition
		}
		state = "reconciling"
		if terminalReconcile {
			state = j.State
		}
		for _, a := range rows {
			if a.State == "dispatching" || a.State == "running" || a.State == "outcome_unknown" {
				key := id + "\x00" + a.ID
				t.s.Provider.ReconcileIntents[key] = ReconcileIntent{JobID: id, AttemptID: a.ID, State: "pending"}
			}
		}
		delete(t.s.Ops.Resources, resKey("restore_job_hold", id))
	case "continue":
		if j.CancelRequested || unknown {
			return j, domain.ErrReconciliation
		}
		hasSaved := false
		for _, a := range rows {
			if a.State == "result_saved" {
				hasSaved = true
			}
		}
		for _, a := range rows {
			if !hasSaved && (a.State == "failed" || (a.State == "cancelled" && a.Reason != "cancel_before_dispatch")) {
				return j, domain.ErrReconciliation
			}
			if a.State == "prepared" {
				if err := t.ObserveProviderAttempt(a.ID, "cancelled", "", "", "cancel_before_dispatch"); err != nil {
					return j, err
				}
			}
		}
		for _, a := range rows {
			if a.State == "result_saved" {
				selectedSaved = a.ID
			}
		}
		if selectedSaved == "" && j.Error == "restored_saved_result" {
			return j, domain.ErrTransition
		}
	case "retry":
		if j.CancelRequested {
			return j, domain.ErrTransition
		}
		for _, a := range rows {
			if a.State == "prepared" {
				if err := t.ObserveProviderAttempt(a.ID, "cancelled", "", "", "cancel_before_dispatch"); err != nil {
					return j, err
				}
			}
		}
		for _, aID := range t.s.Provider.ByJob[id] {
			a := t.s.Provider.Attempts[aID]
			if a.ApplyGeneration == generation+1 {
				a.ApplyGeneration = generation
				t.s.Provider.Attempts[aID] = a
			}
		}
		if t.s.Provider.RetryAuth[id] == nil {
			t.s.Provider.RetryAuth[id] = map[int64]bool{}
		}
		t.s.Provider.RetryAuth[id][generation] = true
	default:
		return j, domain.ErrInvalidTarget
	}
	cur := t.s.Ops.Jobs[id]
	cur.State = state
	if !terminalReconcile {
		cur.Error = ""
	}
	cur.Revision++
	t.s.Ops.Jobs[id] = cur
	if err := t.jobUpdated(id); err != nil {
		return j, err
	}
	if selectedSaved != "" {
		if err := t.RebindProviderResult(selectedSaved); err != nil {
			return j, err
		}
	}
	return t.Job(id)
}
