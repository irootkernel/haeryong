package query_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	"haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/recovery"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

var ctx = context.Background()

func key() string {
	GinkgoHelper()
	id, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	return id
}

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// intMemStore extends storagetest.MemoryStore with package-local CopyTx,
// PurgeStep/PurgeCandidates, and trash-to-provider-cancel wiring so multi-component
// integration tests run strictly in memory with zero external components.
type intMemStore struct {
	*storagetest.MemoryStore
	copyVersions    map[string][]domain.CopyVersion
	purgeCandidates map[string]map[string]domain.Object
}

func newIntMemStore() *intMemStore {
	return &intMemStore{
		MemoryStore:     storagetest.New(),
		copyVersions:    map[string][]domain.CopyVersion{},
		purgeCandidates: map[string]map[string]domain.Object{},
	}
}

func (s *intMemStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.MemoryStore.Write(ctx, func(tx app.WriteTx) error {
		return fn(&intMemTx{WriteTx: tx, s: s})
	})
}

type intMemTx struct {
	app.WriteTx
	s *intMemStore
}

func (t *intMemTx) CopySet(id string) (domain.CopySet, error) {
	set, ok := t.s.Ops.CopySets[id]
	if !ok {
		return domain.CopySet{}, domain.ErrNotFound
	}
	return set, nil
}

func (t *intMemTx) PutCopySet(set domain.CopySet) error {
	t.s.Ops.CopySets[set.ID] = set
	return nil
}

func (t *intMemTx) CaptureCopyVersions(setID string, r domain.CopyRequest) error {
	effective := r.Lifecycle
	if effective == "" {
		effective = "active"
	}
	matchLife := func(life string) bool {
		if effective == "all" {
			return life == "active" || life == "archived" || life == "trash"
		}
		return life == effective
	}
	var out []domain.CopyVersion
	for _, v := range t.s.Query.Versions {
		if v.Sequence <= 0 {
			continue
		}
		d, ok := t.s.Query.Documents[v.DocumentID]
		if !ok || !matchLife(d.Lifecycle) {
			continue
		}
		switch {
		case r.VersionID != "":
			if v.ID != r.VersionID {
				continue
			}
		case r.DocumentID != "":
			if v.DocumentID != r.DocumentID {
				continue
			}
			if r.Versions == "latest" && d.LatestVersionID != v.ID {
				continue
			}
		case r.ProjectID != "":
			if d.ProjectID != r.ProjectID {
				continue
			}
			if r.Versions == "latest" && d.LatestVersionID != v.ID {
				continue
			}
		}
		out = append(out, domain.CopyVersion{
			DocumentID:  v.DocumentID,
			VersionID:   v.ID,
			PayloadSHA:  v.PayloadSHA,
			ManifestSHA: v.ManifestSHA,
		})
	}
	if len(out) == 0 {
		return domain.ErrNotFound
	}
	sort.Slice(out, func(i, j int) bool { return out[i].VersionID < out[j].VersionID })
	t.s.copyVersions[setID] = out
	return nil
}

func (t *intMemTx) CopyVersions(setID, after string, limit int) ([]domain.CopyVersion, error) {
	all := t.s.copyVersions[setID]
	out := make([]domain.CopyVersion, 0, limit)
	for _, v := range all {
		if after != "" && v.VersionID <= after {
			continue
		}
		out = append(out, v)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (t *intMemTx) CancelJob(id string) (domain.Job, error) {
	j, err := t.WriteTx.CancelJob(id)
	if err != nil {
		return j, err
	}
	if j.State == "cancelled" && (j.Kind == "backup" || j.Kind == "export") {
		var scope struct {
			ID string `json:"copy_set_id"`
		}
		if json.Unmarshal(j.Scope, &scope) == nil && scope.ID != "" {
			if set, ok := t.s.Ops.CopySets[scope.ID]; ok && set.JobID == id && set.Stage != "complete" && set.Stage != "abandoned" {
				set.Stage = "interrupted"
				set.Capturing = false
				t.s.Ops.CopySets[scope.ID] = set
			}
		}
	}
	return j, nil
}

func (t *intMemTx) ConfirmStop(id string, gen int64) error {
	if err := t.WriteTx.ConfirmStop(id, gen); err != nil {
		return err
	}
	if j, ok := t.s.Ops.Jobs[id]; ok && (j.Kind == "backup" || j.Kind == "export") {
		var scope struct {
			ID string `json:"copy_set_id"`
		}
		if json.Unmarshal(j.Scope, &scope) == nil && scope.ID != "" {
			if set, ok := t.s.Ops.CopySets[scope.ID]; ok && set.JobID == id && set.Stage != "complete" && set.Stage != "abandoned" {
				set.Stage = "interrupted"
				set.Capturing = false
				t.s.Ops.CopySets[scope.ID] = set
			}
		}
	}
	return nil
}

func (t *intMemTx) CommitLifecycle(p domain.LifecyclePlan, r domain.LifecycleResult, actor string) error {
	if err := t.WriteTx.CommitLifecycle(p, r, actor); err != nil {
		return err
	}
	// Mirror production CommitLifecycle: trashing a document fences active provider jobs targeting it.
	if r.Changed && r.Lifecycle == "trash" {
		for jid, j := range t.s.Ops.Jobs {
			if !domain.ProviderJob(j.Kind) || j.State == "completed" || j.State == "failed" || j.State == "cancelled" {
				continue
			}
			var ps domain.ProviderScope
			if json.Unmarshal(j.Scope, &ps) != nil {
				continue
			}
			var target struct {
				DocumentID string `json:"document_id"`
			}
			if json.Unmarshal(ps.Target, &target) == nil && target.DocumentID == p.DocumentID {
				j.CancelRequested = true
				j.State = "paused"
				j.AttemptGeneration++
				j.Revision++
				t.s.Ops.Jobs[jid] = j
			}
		}
	}
	return nil
}

func (t *intMemTx) StartPurge(p domain.LifecyclePlan, r domain.LifecycleResult) error {
	if err := t.WriteTx.StartPurge(p, r); err != nil {
		return err
	}
	cands := map[string]domain.Object{}
	for _, v := range t.s.Query.Versions {
		if v.DocumentID != p.DocumentID {
			continue
		}
		if o, ok := t.s.Ops.Objects[v.ManifestSHA]; ok {
			cands[o.Hash] = o
		}
		for _, e := range t.s.Imports.Entries[v.ContentSetID] {
			if e.Hash != "" {
				if o, ok := t.s.Ops.Objects[e.Hash]; ok {
					cands[o.Hash] = o
				}
			}
		}
	}
	t.s.purgeCandidates[r.JobID] = cands
	return nil
}

func (t *intMemTx) PurgeStep(id string, generation int64, _ int) (bool, error) {
	j, ok := t.s.Ops.Jobs[id]
	if !ok {
		return false, domain.ErrNotFound
	}
	if j.AttemptGeneration != generation {
		return false, domain.ErrStaleWorker
	}
	intent, ok := t.s.Lifecycle.PurgeIntents[id]
	if !ok {
		return false, domain.ErrNotFound
	}
	// Block metadata removal while unresolved provider work targets this document.
	for _, pj := range t.s.Ops.Jobs {
		if !domain.ProviderJob(pj.Kind) || pj.State == "completed" || pj.State == "failed" || pj.State == "cancelled" {
			continue
		}
		var ps domain.ProviderScope
		if json.Unmarshal(pj.Scope, &ps) != nil {
			continue
		}
		var target struct {
			DocumentID string `json:"document_id"`
		}
		if json.Unmarshal(ps.Target, &target) == nil && target.DocumentID == intent.DocumentID {
			return false, domain.ErrPrecondition
		}
	}
	// Block metadata removal while an in-flight source capture targets any version of this document.
	for _, cap := range t.s.Source.SourceCaptures {
		if cap.State == "in_progress" || cap.State == "capturing" || cap.State == "running" {
			var sel struct {
				VersionID string `json:"version_id"`
			}
			if json.Unmarshal(cap.Selection, &sel) == nil && sel.VersionID != "" {
				if v, ok := t.s.Query.Versions[sel.VersionID]; ok && v.DocumentID == intent.DocumentID {
					return false, nil
				}
			}
		}
	}
	if !intent.MetadataRemoved {
		for vid, v := range t.s.Query.Versions {
			if v.DocumentID != intent.DocumentID {
				continue
			}
			// Release version-owned object references and tombstone the version ID.
			for rk, ref := range t.s.Ops.ObjectRefs {
				if ref.ID == vid || ref.ID == v.ContentSetID {
					delete(t.s.Ops.ObjectRefs, rk)
				}
			}
			intent.RetainedSets = append(intent.RetainedSets, v.ContentSetID)
			t.s.Lifecycle.TombstonedVers[vid] = true
			delete(t.s.Query.Versions, vid)
		}
		intent.MetadataRemoved = true
		t.s.Lifecycle.PurgeIntents[id] = intent
	}
	// Release retained content-set entries once no active upload still owns them.
	if len(intent.RetainedSets) > 0 {
		remaining := make([]string, 0, len(intent.RetainedSets))
		for _, setID := range intent.RetainedSets {
			pinnedByUpload := false
			for _, u := range t.s.Imports.Uploads {
				if u.ContentSetID == setID && u.State != "abandoned" {
					pinnedByUpload = true
					break
				}
			}
			if pinnedByUpload {
				remaining = append(remaining, setID)
			} else {
				delete(t.s.Imports.Entries, setID)
			}
		}
		intent.RetainedSets = remaining
		t.s.Lifecycle.PurgeIntents[id] = intent
	}
	return true, nil
}

func (t *intMemTx) ApplyProviderResult(id string, apply func(app.WriteTx) error) error {
	a, err := t.ProviderAttempt(id)
	if err != nil {
		return err
	}
	if err := t.WriteTx.ApplyProviderResult(id, apply); err != nil {
		return err
	}
	// Release execution-only input pins on successful terminal apply, retaining result pin.
	for pid, pin := range t.s.Ops.Pins {
		if pin.Kind == "provider_attempt" && pin.OwnerID == id && pin.Hash != a.ResultHash {
			delete(t.s.Ops.Pins, pid)
		}
	}
	return nil
}

func (t *intMemTx) PurgeCandidates(id string, limit int) ([]domain.Object, error) {
	m := t.s.purgeCandidates[id]
	var out []domain.Object
	for _, o := range m {
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Hash < out[j].Hash })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (t *intMemTx) PurgeCandidateDone(id, h string) error {
	if m := t.s.purgeCandidates[id]; m != nil {
		delete(m, h)
	}
	return nil
}

func (t *intMemTx) PausePurge(id string, gen int64, reason, nextRetry string) error {
	if err := t.WriteTx.PausePurge(id, gen, reason, nextRetry); err != nil {
		return err
	}
	if intent, ok := t.s.Lifecycle.PurgeIntents[id]; ok {
		intent.Retry++
		t.s.Lifecycle.PurgeIntents[id] = intent
	}
	return nil
}

type intFixture struct {
	store             *intMemStore
	auth              *auth.Service
	imports           *importer.Service
	queries           *query.Service
	token, project    string
	document, version string
}

func newIntFixture() *intFixture {
	GinkgoHelper()
	s := newIntMemStore()
	a := auth.New(s)
	imp := importer.New(s, a, s, staging.New())
	q := query.New(s, a, s)

	h, err := s.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	p, err := a.CreatePairing(ctx, "http://127.0.0.1:9270", "integration fixture", "test")
	Expect(err).NotTo(HaveOccurred())
	_, err = a.BootstrapDecide(ctx, domain.PairingDecision{ID: p.ID, Code: p.Code, Origin: p.Origin, ETag: p.ETag, OperationID: key(), Action: "approve"})
	Expect(err).NotTo(HaveOccurred())
	poll, err := a.Poll(ctx, p.ID, p.PollingSecret, p.Origin)
	Expect(err).NotTo(HaveOccurred())

	f := &intFixture{
		store:   s,
		auth:    a,
		imports: imp,
		queries: q,
		token:   poll.Token,
		project: h.Library.UnfiledProjectID,
	}
	f.publishVersion(map[string]string{
		"hello.html":        "<html>main</html>",
		"pages/nested.html": "<html>nested</html>",
	})
	return f
}

func (f *intFixture) publishVersion(files map[string]string) {
	GinkgoHelper()
	targetJSON, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": nil})
	r, err := f.imports.Create(ctx, f.token, key(), importer.CreateRequest{Purpose: "result", InputMode: "directory", Target: targetJSON})
	Expect(err).NotTo(HaveOccurred())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	var ack importer.ChunkResult
	for path, content := range files {
		length := int64(len(content))
		ack, err = f.imports.Put(ctx, f.token, created.ID, importer.Chunk{Path: path, Kind: "file", Hash: hash(content), Length: &length, Final: true}, strings.NewReader(content))
		Expect(err).NotTo(HaveOccurred())
	}
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, err = f.imports.Complete(ctx, f.token, created.ID, key(), cp)
	Expect(err).NotTo(HaveOccurred())
	var sealEnv struct {
		JobID string `json:"job_id"`
	}
	Expect(json.Unmarshal(r.Body, &sealEnv)).To(Succeed())
	Expect(f.imports.Process(ctx, sealEnv.JobID)).To(Succeed())

	r, err = f.imports.Import(ctx, f.token, key(), importer.ImportRequest{UploadID: created.ID, DocumentPresent: true, VersionID: key()})
	Expect(err).NotTo(HaveOccurred())
	var impEnv struct {
		JobID string `json:"job_id"`
	}
	Expect(json.Unmarshal(r.Body, &impEnv)).To(Succeed())
	Expect(f.imports.Process(ctx, impEnv.JobID)).To(Succeed())
	j, err := f.store.Job(ctx, impEnv.JobID)
	Expect(err).NotTo(HaveOccurred())
	var result struct {
		DocumentID string `json:"document_id"`
		VersionID  string `json:"version_id"`
	}
	Expect(json.Unmarshal(j.Result, &result)).To(Succeed())
	f.document, f.version = result.DocumentID, result.VersionID
}

func (f *intFixture) abandonUploads() {
	GinkgoHelper()
	var ids []string
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		for id := range f.store.Imports.Uploads {
			ids = append(ids, id)
		}
		return nil
	})).To(Succeed())
	for _, id := range ids {
		_, err := f.imports.Abandon(ctx, f.token, id, key())
		Expect(err).NotTo(HaveOccurred())
	}
}

func lifecyclePlan(f *intFixture, op string) domain.LifecyclePage {
	GinkgoHelper()
	d, err := f.store.Document(ctx, f.document)
	Expect(err).NotTo(HaveOccurred())
	r, err := f.queries.LifecyclePlanCreate(ctx, f.token, "", f.document, []byte(fmt.Sprintf(`{"operation":%q,"expected_revision":%d}`, op, d.Revision)))
	Expect(err).NotTo(HaveOccurred())
	var p domain.LifecyclePage
	Expect(json.Unmarshal(r.Body, &p)).To(Succeed())
	return p
}

func lifecycleBody(p domain.LifecyclePage) []byte {
	return []byte(fmt.Sprintf(`{"plan_id":%q,"expected_revision":%d,"confirmed":true}`, p.ID, p.ExpectedRevision))
}

func lifecycleCommit(f *intFixture, p domain.LifecyclePage) domain.LifecycleResult {
	GinkgoHelper()
	r, err := f.queries.LifecycleCommit(ctx, f.token, p.ID, "", lifecycleBody(p))
	Expect(err).NotTo(HaveOccurred())
	var v domain.LifecycleResult
	Expect(json.Unmarshal(r.Body, &v)).To(Succeed())
	return v
}

func purgeAccept(f *intFixture) (domain.LifecyclePage, domain.LifecycleResult) {
	GinkgoHelper()
	lifecycleCommit(f, lifecyclePlan(f, "trash"))
	p := lifecyclePlan(f, "purge")
	return p, lifecycleCommit(f, p)
}

type fakeCopyBytes struct {
	mu        sync.Mutex
	store     *intMemStore
	processFn func(context.Context, string) error
}

func (b *fakeCopyBytes) CopyDestination(p string) (string, error) { return filepath.Clean(p), nil }
func (b *fakeCopyBytes) AbandonCopy(domain.CopySet) error         { return nil }
func (b *fakeCopyBytes) BackupStatus(context.Context) (domain.BackupStatus, error) {
	return domain.BackupStatus{Available: true}, nil
}

func (b *fakeCopyBytes) ProcessCopy(turnCtx context.Context, jobID string) error {
	b.mu.Lock()
	fn := b.processFn
	b.mu.Unlock()
	if fn != nil {
		return fn(turnCtx, jobID)
	}
	return b.completeCopy(turnCtx, jobID)
}

func (b *fakeCopyBytes) completeCopy(turnCtx context.Context, jobID string) error {
	return b.store.Write(turnCtx, func(tx app.WriteTx) error {
		j, err := tx.Job(jobID)
		if err != nil {
			return err
		}
		var scope struct {
			ID string `json:"copy_set_id"`
		}
		if err := json.Unmarshal(j.Scope, &scope); err != nil {
			return err
		}
		set, err := tx.CopySet(scope.ID)
		if err != nil {
			return err
		}
		if err := app.GuardCopy(tx, set, jobID, j.AttemptGeneration); err != nil {
			if errors.Is(err, domain.ErrDenied) || errors.Is(err, domain.ErrReconciliation) {
				code := "copy_authority_changed"
				if errors.Is(err, domain.ErrReconciliation) {
					code = "copy_reconciliation_required"
				}
				return app.FailCopy(tx, set, jobID, j.AttemptGeneration, code)
			}
			return err
		}
		set.Stage = "complete"
		set.Capturing = false
		if err := tx.PutCopySet(set); err != nil {
			return err
		}
		if err := tx.ReleaseOwnerPins("backup", set.ID); err != nil {
			return err
		}
		return tx.FinishJob(jobID, j.AttemptGeneration, "", nil)
	})
}

func copyPinCount(f *intFixture, setID string) int {
	GinkgoHelper()
	count := 0
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		for _, p := range f.store.Ops.Pins {
			if p.Kind == "backup" && p.OwnerID == setID {
				count++
			}
		}
		return nil
	})).To(Succeed())
	return count
}

func pendingSealJob(f *intFixture) string {
	GinkgoHelper()
	target, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": nil})
	r, err := f.imports.Create(ctx, f.token, key(), importer.CreateRequest{Purpose: "result", InputMode: "directory", Target: target})
	Expect(err).NotTo(HaveOccurred())
	var upload struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &upload)).To(Succeed())
	content := "independent queued seal"
	length := int64(len(content))
	ack, err := f.imports.Put(ctx, f.token, upload.ID, importer.Chunk{Path: "work.html", Kind: "file", Hash: hash(content), Length: &length, Final: true}, strings.NewReader(content))
	Expect(err).NotTo(HaveOccurred())
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, err = f.imports.Complete(ctx, f.token, upload.ID, key(), cp)
	Expect(err).NotTo(HaveOccurred())
	var job struct {
		ID string `json:"job_id"`
	}
	Expect(json.Unmarshal(r.Body, &job)).To(Succeed())
	return job.ID
}

var _ recovery.Bytes = (*fakeCopyBytes)(nil)
