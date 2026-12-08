package foundation_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	auth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

// foundationStore wraps storagetest.MemoryStore with package-local CopySet and
// Retention WriteTx methods so foundation integration tests run 100% in-memory
// without modifying shared storagetest.
type foundationStore struct {
	*storagetest.MemoryStore
	runs   map[string]domain.RetentionRun
	audits []domain.RetentionAuditEntry
	clock  func() time.Time
}

func newFoundationStore() *foundationStore {
	return &foundationStore{
		MemoryStore: storagetest.New(),
		runs:        map[string]domain.RetentionRun{},
	}
}

type foundationTx struct {
	app.WriteTx
	s *foundationStore
}

func (s *foundationStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.MemoryStore.Write(ctx, func(tx app.WriteTx) error {
		return fn(&foundationTx{WriteTx: tx, s: s})
	})
}

func (s *foundationStore) Put(ctx context.Context, r io.Reader, commit func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	return s.MemoryStore.Put(ctx, r, func(tx app.WriteTx, o domain.Object) error {
		return commit(&foundationTx{WriteTx: tx, s: s}, o)
	})
}

func (t *foundationTx) WallNow() time.Time {
	if t.s.clock != nil {
		return t.s.clock().UTC().Round(0)
	}
	return t.WriteTx.WallNow()
}

func (t *foundationTx) CopySet(id string) (domain.CopySet, error) {
	cs, ok := t.s.Ops.CopySets[id]
	if !ok {
		return domain.CopySet{}, domain.ErrNotFound
	}
	return cs, nil
}

func (t *foundationTx) PutCopySet(cs domain.CopySet) error {
	t.s.Ops.CopySets[cs.ID] = cs
	return nil
}

func (t *foundationTx) SetCopySetRetirement(cs domain.CopySet, _ string) error {
	t.s.Ops.CopySets[cs.ID] = cs
	return nil
}

func (t *foundationTx) CopySets(kind, after string, limit int) ([]domain.CopySet, error) {
	out := make([]domain.CopySet, 0, len(t.s.Ops.CopySets))
	for _, cs := range t.s.Ops.CopySets {
		if kind != "" && cs.Kind != kind {
			continue
		}
		if after != "" && cs.ID <= after {
			continue
		}
		out = append(out, cs)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (t *foundationTx) DueCommittedBackupRetirements(_ string, limit int) ([]domain.CopySet, error) {
	out := []domain.CopySet{}
	for _, cs := range t.s.Ops.CopySets {
		if cs.Kind == "backup" && (cs.Stage == "expiring" || cs.Stage == "retiring_custody") {
			out = append(out, cs)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (t *foundationTx) ConfirmedRetentionPolicy() (domain.ConfirmedRetentionEvaluation, error) {
	cfg := t.s.Config.Current
	var root struct {
		Retention domain.RetentionPolicy `json:"retention"`
	}
	_ = json.Unmarshal(cfg.Value, &root)
	ownerID := cfg.Actor
	if ownerID == "" {
		for _, s := range t.s.Auth.Sessions {
			if !s.Revoked {
				ownerID = s.PrincipalID
				break
			}
		}
	}
	_, confirmed, _ := t.RetentionConfirmation(cfg.Revision, ownerID)
	holdActive := t.s.Config.RecoveryHold != nil && t.s.Config.RecoveryHold.State != "reviewed"
	authorized := confirmed && root.Retention.AutoPurgeEnabled && !holdActive
	reason := ""
	if !root.Retention.AutoPurgeEnabled {
		reason = "policy_disabled"
	} else if !confirmed {
		reason = "owner_confirmation_required"
	} else if holdActive {
		reason = "recovery_hold_active"
	}
	return domain.ConfirmedRetentionEvaluation{
		ConfigRevision:     cfg.Revision,
		ConfigActor:        cfg.Actor,
		OwnerPrincipalID:   ownerID,
		Policy:             root.Retention,
		RecoveryHoldActive: holdActive,
		OwnerConfirmed:     confirmed,
		Authorized:         authorized,
		Reason:             reason,
	}, nil
}

func (t *foundationTx) SaveRetentionState(st domain.RetentionState) error {
	t.s.Config.RetentionState = st
	return nil
}

func (t *foundationTx) CreateRetentionRun(j domain.Job, run domain.RetentionRun) error {
	if err := t.CreateJob(j); err != nil {
		return err
	}
	t.s.runs[run.JobID] = run
	return nil
}

func (t *foundationTx) RetentionRun(jobID string) (domain.RetentionRun, error) {
	run, ok := t.s.runs[jobID]
	if !ok {
		return domain.RetentionRun{}, domain.ErrNotFound
	}
	return run, nil
}

func (t *foundationTx) ActiveRetentionRun() (domain.RetentionRun, domain.Job, bool, error) {
	for id, run := range t.s.runs {
		if run.ActiveSlot != nil {
			j, err := t.Job(id)
			if err != nil {
				return domain.RetentionRun{}, domain.Job{}, false, err
			}
			return run, j, true, nil
		}
	}
	return domain.RetentionRun{}, domain.Job{}, false, nil
}

func (t *foundationTx) UpdateRetentionRun(run domain.RetentionRun) error {
	t.s.runs[run.JobID] = run
	return nil
}

func (t *foundationTx) UpdateRetentionRunCursor(jobID string, cursor []byte) error {
	run, ok := t.s.runs[jobID]
	if !ok {
		return domain.ErrNotFound
	}
	run.CursorJSON = append([]byte(nil), cursor...)
	t.s.runs[jobID] = run
	return nil
}

func (t *foundationTx) FinishRetentionRun(jobID string, generation int64, failure string, summary []byte) error {
	run, ok := t.s.runs[jobID]
	if !ok {
		return domain.ErrNotFound
	}
	now := t.WallNow().Format(time.RFC3339Nano)
	run.ActiveSlot = nil
	run.Stage = "complete"
	run.SummaryJSON = append([]byte(nil), summary...)
	run.FinishedAt = &now
	run.UpdatedAt = now
	t.s.runs[jobID] = run
	return t.FinishJob(jobID, generation, failure, nil)
}

func (t *foundationTx) PauseRetentionRun(jobID string, _ int64, pauseReason string) error {
	run, ok := t.s.runs[jobID]
	if !ok {
		return domain.ErrNotFound
	}
	run.PauseReason = pauseReason
	run.UpdatedAt = t.WallNow().Format(time.RFC3339Nano)
	t.s.runs[jobID] = run
	j := t.s.Ops.Jobs[jobID]
	j.State = "paused"
	j.Error = pauseReason
	j.Revision++
	t.s.Ops.Jobs[jobID] = j
	return nil
}

func (t *foundationTx) CancelJob(id string) (domain.Job, error) {
	j, err := t.WriteTx.CancelJob(id)
	if err != nil {
		return j, err
	}
	if run, ok := t.s.runs[id]; ok {
		now := t.WallNow().Format(time.RFC3339Nano)
		run.ActiveSlot = nil
		run.Stage = "complete"
		run.FinishedAt = &now
		run.UpdatedAt = now
		t.s.runs[id] = run
	}
	return j, nil
}

func (t *foundationTx) DisposeClockPausedRetentionRuns(_ string) (int, error) {
	return 0, nil
}

func (t *foundationTx) AppendRetentionAudit(entry domain.RetentionAuditEntry) error {
	t.s.audits = append(t.s.audits, entry)
	return nil
}

func (t *foundationTx) RetentionAudit(category, jobID, _, _ string, limit int) ([]domain.RetentionAuditEntry, error) {
	out := []domain.RetentionAuditEntry{}
	for i := len(t.s.audits) - 1; i >= 0; i-- {
		e := t.s.audits[i]
		if category != "" && e.Category != category {
			continue
		}
		if jobID != "" && (e.JobID == nil || *e.JobID != jobID) {
			continue
		}
		out = append(out, e)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (t *foundationTx) CountRetentionEligibility(wallNow time.Time, policy domain.RetentionPolicy) (domain.RetentionEligibilityCounts, error) {
	counts := domain.RetentionEligibilityCounts{
		TrashReasons:      map[string]int{},
		BackupsReasons:    map[string]int{},
		DetailReasons:     map[string]int{},
		DiagnosticReasons: map[string]int{},
	}
	dur, _ := time.ParseDuration(policy.Backups)
	var sets []domain.CopySet
	for _, cs := range t.s.Ops.CopySets {
		if cs.Kind == "backup" {
			sets = append(sets, cs)
		}
	}
	sort.Slice(sets, func(i, j int) bool { return sets[i].ID < sets[j].ID })
	completeCount := 0
	for _, cs := range sets {
		if cs.Stage == "complete" {
			completeCount++
		}
	}
	for _, cs := range sets {
		switch cs.Stage {
		case "retirement_unavailable":
			counts.BackupsUnavailable = append(counts.BackupsUnavailable, domain.BackupRetirementSummary{
				SetID:       cs.ID,
				Stage:       cs.Stage,
				Disposition: "reconciliation_required",
				Reason:      cs.RetirementLastError,
				CompletedAt: cs.CompletedAt,
			})
			counts.BackupsProtected++
			counts.BackupsReasons[cs.RetirementLastError]++
		case "expiring", "retiring_custody":
			counts.BackupsPending++
		case "complete":
			if dur > 0 {
				ts, err := time.Parse(time.RFC3339Nano, cs.CompletedAt)
				if err == nil && !wallNow.Before(ts.Add(dur)) && completeCount > 1 {
					counts.BackupsEligible++
				} else {
					counts.BackupsIneligible++
				}
			} else {
				counts.BackupsIneligible++
			}
		}
	}
	return counts, nil
}

func (t *foundationTx) ProbeRetentionDueWork(wallNow time.Time, policy domain.RetentionPolicy, cursor domain.RetentionDueProbeCursor, _ int) (domain.RetentionDueProbeResult, error) {
	counts, err := t.CountRetentionEligibility(wallNow, policy)
	if err != nil {
		return domain.RetentionDueProbeResult{}, err
	}
	if counts.BackupsEligible > 0 {
		return domain.RetentionDueProbeResult{HasDue: true, DueCategory: "backups", NextCursor: cursor, ScannedRows: len(t.s.Ops.CopySets)}, nil
	}
	return domain.RetentionDueProbeResult{HasDue: false, NextCursor: cursor, ScannedRows: len(t.s.Ops.CopySets)}, nil
}

func (t *foundationTx) TrimCompletedRetentionRunDetail(_, _ time.Time, _ int) ([]string, error) {
	return nil, nil
}
func (t *foundationTx) TrimRetentionAudit(_, _ time.Time, _ int) (int64, error) { return 0, nil }
func (t *foundationTx) TrimCockpitRequestAudit(_ time.Time, _ int) (int64, error) {
	return 0, nil
}
func (t *foundationTx) TrimDiagnosticEventsPrefix(_, _ time.Time, _ int) (int64, int64, error) {
	return 0, 0, nil
}

type fixture struct {
	ctx     context.Context
	fs      *memfs.MemFS
	store   *foundationStore
	auth    *auth.Service
	core    *importer.Service
	token   string
	project string
}

func newFixture(t GinkgoTInterface) *fixture {
	GinkgoHelper()
	f := &fixture{
		ctx:   context.Background(),
		fs:    memfs.New(),
		store: newFoundationStore(),
	}
	f.wireServices(t)
	p, err := f.auth.CreatePairing(f.ctx, "http://127.0.0.1:9270", "synthetic foundation fixture", "test")
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	_, err = f.auth.BootstrapDecide(f.ctx, domain.PairingDecision{ID: p.ID, Code: p.Code, Origin: p.Origin, ETag: p.ETag, OperationID: key(t), Action: "approve"})
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	poll, err := f.auth.Poll(f.ctx, p.ID, p.PollingSecret, p.Origin)
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	f.token = poll.Token
	return f
}

func (f *fixture) wireServices(t GinkgoTInterface) {
	GinkgoHelper()
	f.auth = auth.New(f.store)
	f.core = importer.New(f.store, f.auth, f.store, staging.New())
	health, err := f.store.Health(f.ctx)
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	f.project = health.Library.UnfiledProjectID
}

func (f *fixture) reopen(t GinkgoTInterface) {
	GinkgoHelper()
	f.store.SimulateRestart()
	f.wireServices(t)
}

func key(t GinkgoTInterface) string {
	GinkgoHelper()
	id, err := service.NewID()
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	return id
}

func responseID(t GinkgoTInterface, response domain.Response, field string) string {
	GinkgoHelper()
	var data map[string]json.RawMessage
	var value string
	err := json.Unmarshal(response.Body, &data)
	Expect(err != nil || json.Unmarshal(data[field], &value) != nil || value == "").To(BeFalse(), func() string { return fmt.Sprintf("missing %s in typed response", field) })
	return value
}

func digest(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func (f *fixture) create(t GinkgoTInterface) string {
	GinkgoHelper()
	target, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": nil})
	r, err := f.core.Create(f.ctx, f.token, key(t), importer.CreateRequest{Purpose: "result", InputMode: "directory", SelectionName: "foundation tree", Target: target})
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	return responseID(t, r, "upload_id")
}

func (f *fixture) put(t GinkgoTInterface, upload string, data []byte) domain.Checkpoint {
	GinkgoHelper()
	size := int64(len(data))
	ack, err := f.core.Put(f.ctx, f.token, upload, importer.Chunk{Path: "nested/한글.html", Kind: "file", Hash: digest(data), Length: &size, Final: true}, bytes.NewReader(data))
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	return ack.Checkpoint
}

func (f *fixture) complete(t GinkgoTInterface, upload string, checkpoint domain.Checkpoint, operation string) string {
	GinkgoHelper()
	checkpoint.Generation++
	checkpoint.Complete = true
	r, err := f.core.Complete(f.ctx, f.token, upload, operation, checkpoint)
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	return responseID(t, r, "job_id")
}
