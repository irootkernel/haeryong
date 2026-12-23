package importer_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	httpv1 "haeryong.local/haeryong/internal/adapters/http/v1"
	auth "haeryong.local/haeryong/internal/application/auth"
	config "haeryong.local/haeryong/internal/application/configuration"
	generation "haeryong.local/haeryong/internal/application/generation"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/questions"
	"haeryong.local/haeryong/internal/application/scan"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
	"haeryong.local/haeryong/skills"
)

var ctx = context.Background()

// importerMemStore extends storagetest.MemoryStore locally for cross-service
// importer/generation/lifecycle/question integration tests without touching
// internal/application/storage/storagetest/*.
type importerMemStore struct {
	*storagetest.MemoryStore
	extMu         sync.Mutex
	findings      map[string]domain.Finding
	decisions     map[string]domain.FindingDecision
	decisionBasis map[string]domain.FindingDecisionBasis
}

func newImporterMemStore() *importerMemStore {
	ms := storagetest.New()
	ms.SetProviderRegistry(domain.NewProviderRegistry(codex.Declaration()))
	return &importerMemStore{
		MemoryStore:   ms,
		findings:      map[string]domain.Finding{},
		decisions:     map[string]domain.FindingDecision{},
		decisionBasis: map[string]domain.FindingDecisionBasis{},
	}
}

func (s *importerMemStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.MemoryStore.Write(ctx, func(tx app.WriteTx) error {
		s.extMu.Lock()
		snapFindings := maps.Clone(s.findings)
		snapDecisions := maps.Clone(s.decisions)
		snapBasis := maps.Clone(s.decisionBasis)
		s.extMu.Unlock()

		committed := false
		defer func() {
			if !committed {
				s.extMu.Lock()
				s.findings = snapFindings
				s.decisions = snapDecisions
				s.decisionBasis = snapBasis
				s.extMu.Unlock()
			}
		}()
		if err := fn(&importerMemTx{WriteTx: tx, s: s}); err != nil {
			return err
		}
		committed = true
		return nil
	})
}

func (s *importerMemStore) Put(ctx context.Context, r io.Reader, commit func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	return s.MemoryStore.Put(ctx, r, func(tx app.WriteTx, obj domain.Object) error {
		if commit == nil {
			return nil
		}
		return commit(&importerMemTx{WriteTx: tx, s: s}, obj)
	})
}

type importerMemTx struct {
	app.WriteTx
	s *importerMemStore
}

func (t *importerMemTx) PutFinding(f domain.Finding) error {
	t.s.extMu.Lock()
	defer t.s.extMu.Unlock()
	t.s.findings[f.ID] = f
	return nil
}

func (t *importerMemTx) Finding(id string) (domain.Finding, error) {
	t.s.extMu.Lock()
	defer t.s.extMu.Unlock()
	f, ok := t.s.findings[id]
	if !ok {
		return domain.Finding{}, domain.ErrNotFound
	}
	return f, nil
}

func (t *importerMemTx) ReviseFinding(f domain.Finding, expected int64) error {
	t.s.extMu.Lock()
	defer t.s.extMu.Unlock()
	cur, ok := t.s.findings[f.ID]
	if !ok {
		return domain.ErrNotFound
	}
	if cur.Revision != expected {
		return domain.ErrConflict
	}
	t.s.findings[f.ID] = f
	return nil
}

func (t *importerMemTx) FindingDecision(k string) (domain.FindingDecision, bool, error) {
	t.s.extMu.Lock()
	defer t.s.extMu.Unlock()
	d, ok := t.s.decisions[k]
	return d, ok, nil
}

func (t *importerMemTx) SaveFindingDecision(d domain.FindingDecision, expected int64) error {
	t.s.extMu.Lock()
	defer t.s.extMu.Unlock()
	if cur, ok := t.s.decisions[d.Key]; ok && cur.Revision != expected {
		return domain.ErrConflict
	}
	t.s.decisions[d.Key] = d
	return nil
}

func (t *importerMemTx) FindingDecisionBasis(id string) (domain.FindingDecisionBasis, bool, error) {
	t.s.extMu.Lock()
	defer t.s.extMu.Unlock()
	b, ok := t.s.decisionBasis[id]
	return b, ok, nil
}

func (t *importerMemTx) SaveFindingDecisionBasis(b domain.FindingDecisionBasis) error {
	t.s.extMu.Lock()
	defer t.s.extMu.Unlock()
	t.s.decisionBasis[b.FindingID] = b
	return nil
}

func (t *importerMemTx) CreateGenerationLink(l domain.GenerationLink) error {
	if l.PredecessorDraftID != nil && *l.PredecessorDraftID != "" {
		for _, existing := range t.s.Imports.GenerationLinks {
			if existing.PredecessorDraftID != nil && *existing.PredecessorDraftID == *l.PredecessorDraftID {
				return domain.ErrConflict
			}
		}
	}
	t.s.Imports.GenerationLinks[l.JobID] = l
	return nil
}

func (t *importerMemTx) GenerationSuccessor(predecessor string) (domain.GenerationLink, bool, error) {
	for _, existing := range t.s.Imports.GenerationLinks {
		if existing.PredecessorDraftID != nil && *existing.PredecessorDraftID == predecessor {
			return existing, true, nil
		}
	}
	return domain.GenerationLink{}, false, nil
}

func (t *importerMemTx) CompleteProviderReconciliation(job, attempt string) error {
	delete(t.s.Provider.ReconcileIntents, job+"\x00"+attempt)
	return nil
}

func (t *importerMemTx) ScanCapturedVersions(jobID string, afterOrdinal, limit int) ([]domain.ScanCapturedVersion, error) {
	all := t.s.Scans.CapturedVersions[jobID]
	out := []domain.ScanCapturedVersion{}
	for _, v := range all {
		if v.VersionOrdinal > afterOrdinal {
			out = append(out, v)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (t *importerMemTx) ScanProviderAttemptCount(scanJobID, excludeAttemptID string) (int, error) {
	n := 0
	for _, l := range t.s.Imports.GenerationLinks {
		if l.ScanJobID != scanJobID || l.AdmissionKind != "scan_policy" {
			continue
		}
		attempts, err := t.ProviderAttempts(l.JobID)
		if err != nil {
			return 0, err
		}
		for _, a := range attempts {
			if !a.MayHaveDispatched || a.ID == excludeAttemptID {
				continue
			}
			n++
		}
	}
	return n, nil
}

func (t *importerMemTx) withDetachedLink(jobID string, fn func() error) error {
	if g, ok := t.s.Imports.GenerationIntents[jobID]; ok && g.Link != nil {
		savedLink := g.Link
		g.Link = nil
		t.s.Imports.GenerationIntents[jobID] = g
		err := fn()
		cur := t.s.Imports.GenerationIntents[jobID]
		cur.Link = savedLink
		t.s.Imports.GenerationIntents[jobID] = cur
		return err
	}
	return fn()
}

func (t *importerMemTx) guardLinkedAttempt(a domain.ProviderAttempt) error {
	if g, ok := t.s.Imports.GenerationIntents[a.JobID]; ok && g.Link != nil {
		j, err := t.Job(a.JobID)
		if err != nil {
			return err
		}
		if j.State == "queued" {
			return app.GuardProviderContinuation(t, a)
		}
		return app.GuardProvider(t, a)
	}
	return nil
}

func (t *importerMemTx) CheckProviderPolicy(a domain.ProviderAttempt) error {
	if g, ok := t.s.Imports.GenerationIntents[a.JobID]; ok && g.Link != nil {
		j, err := t.Job(a.JobID)
		if err != nil {
			return err
		}
		var scope domain.ProviderScope
		if json.Unmarshal(j.Scope, &scope) != nil {
			return domain.ErrInvalidTarget
		}
		if j.State == "queued" && a.State == "result_saved" {
			if err := app.GuardGenerationContinuation(t, g, scope, a); err != nil {
				return err
			}
		} else {
			if err := app.GuardGenerationLink(t, g, scope); err != nil {
				return err
			}
		}
		if g.Link.AdmissionKind == "scan_policy" && (a.State == "prepared" || a.State == "") {
			if err := app.GuardScanGeneration(t, *g.Link, scope, a.ID, false); err != nil {
				return err
			}
		}
	}
	return t.withDetachedLink(a.JobID, func() error { return t.WriteTx.CheckProviderPolicy(a) })
}

func (t *importerMemTx) PrepareProviderAttempt(a domain.ProviderAttempt, inputs []domain.ProviderInput) error {
	if err := t.guardLinkedAttempt(a); err != nil {
		return err
	}
	return t.withDetachedLink(a.JobID, func() error { return t.WriteTx.PrepareProviderAttempt(a, inputs) })
}

func (t *importerMemTx) DispatchProviderAttempt(id string) error {
	a, err := t.ProviderAttempt(id)
	if err != nil {
		return err
	}
	if err := t.guardLinkedAttempt(a); err != nil {
		return err
	}
	return t.withDetachedLink(a.JobID, func() error { return t.WriteTx.DispatchProviderAttempt(id) })
}

func (t *importerMemTx) SaveProviderResult(id string, obj domain.Object) error {
	a, err := t.ProviderAttempt(id)
	if err != nil {
		return err
	}
	if err := t.guardLinkedAttempt(a); err != nil {
		return err
	}
	return t.withDetachedLink(a.JobID, func() error { return t.WriteTx.SaveProviderResult(id, obj) })
}

func (t *importerMemTx) ApplyProviderResult(id string, apply func(app.WriteTx) error) error {
	a, err := t.ProviderAttempt(id)
	if err != nil {
		return err
	}
	if err := t.guardLinkedAttempt(a); err != nil {
		return err
	}
	var savedLink *domain.GenerationLink
	if g, ok := t.s.Imports.GenerationIntents[a.JobID]; ok && g.Link != nil {
		savedLink = g.Link
		g.Link = nil
		t.s.Imports.GenerationIntents[a.JobID] = g
		defer func() {
			cur := t.s.Imports.GenerationIntents[a.JobID]
			cur.Link = savedLink
			t.s.Imports.GenerationIntents[a.JobID] = cur
		}()
	}
	return t.WriteTx.ApplyProviderResult(id, func(inner app.WriteTx) error {
		if apply == nil {
			return nil
		}
		if savedLink != nil {
			cur := t.s.Imports.GenerationIntents[a.JobID]
			cur.Link = savedLink
			t.s.Imports.GenerationIntents[a.JobID] = cur
		}
		return apply(&importerMemTx{WriteTx: inner, s: t.s})
	})
}

func (t *importerMemTx) RebindProviderResult(id string) error {
	a, err := t.ProviderAttempt(id)
	if err != nil {
		return err
	}
	if err := t.guardLinkedAttempt(a); err != nil {
		return err
	}
	return t.withDetachedLink(a.JobID, func() error { return t.WriteTx.RebindProviderResult(id) })
}

func (t *importerMemTx) GuardProviderPayload(jobID, attemptID string, reconcile bool) error {
	a, err := t.ProviderAttempt(attemptID)
	if err != nil {
		return err
	}
	if !reconcile {
		if err := t.guardLinkedAttempt(a); err != nil {
			return err
		}
	}
	return t.withDetachedLink(jobID, func() error { return t.WriteTx.GuardProviderPayload(jobID, attemptID, reconcile) })
}

func (t *importerMemTx) PrepareGenerationIntent(v domain.GenerationIntent) error {
	a, err := t.ProviderAttempt(v.PreparationAttemptID)
	if err == nil {
		if err := t.guardLinkedAttempt(a); err != nil {
			return err
		}
	}
	return t.withDetachedLink(v.JobID, func() error {
		vNoLink := v
		vNoLink.Link = nil
		return t.WriteTx.PrepareGenerationIntent(vNoLink)
	})
}

func (t *importerMemTx) CommitLifecycle(p domain.LifecyclePlan, r domain.LifecycleResult, actor string) error {
	if err := t.WriteTx.CommitLifecycle(p, r, actor); err != nil {
		return err
	}
	if r.Changed && (r.Lifecycle == "trash" || r.Lifecycle == "purged") {
		for id, intent := range t.s.Imports.ImportIntents {
			if intent.DocumentID == p.DocumentID {
				if j, ok := t.s.Ops.Jobs[id]; ok && (j.State == "queued" || j.State == "running") {
					_, _ = t.CancelJob(id)
				}
			}
		}
	}
	return nil
}

func (t *importerMemTx) PurgeStep(jobID string, _ int64, _ int) (bool, error) {
	intent, ok := t.s.Lifecycle.PurgeIntents[jobID]
	if !ok {
		return true, nil
	}
	for vid, v := range t.s.Query.Versions {
		if v.DocumentID == intent.DocumentID {
			t.s.Lifecycle.TombstonedVers[vid] = true
			delete(t.s.Query.Versions, vid)
		}
	}
	return true, nil
}

type fixture struct {
	store          *importerMemStore
	core           *importer.Service
	auth           *auth.Service
	token, project string
}

func newFixture(t GinkgoTInterface) *fixture {
	GinkgoHelper()
	store := newImporterMemStore()
	a := auth.New(store)
	c := importer.New(store, a, store, staging.New())
	h, err := store.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	p, err := a.CreatePairing(ctx, "http://127.0.0.1:9270", "pure importer fixture", "test")
	Expect(err).NotTo(HaveOccurred())
	_, err = a.BootstrapDecide(ctx, domain.PairingDecision{
		ID: p.ID, Code: p.Code, Origin: p.Origin, ETag: p.ETag, OperationID: key(t), Action: "approve",
	})
	Expect(err).NotTo(HaveOccurred())
	poll, err := a.Poll(ctx, p.ID, p.PollingSecret, p.Origin)
	Expect(err).NotTo(HaveOccurred())
	return &fixture{store: store, core: c, auth: a, token: poll.Token, project: h.Library.UnfiledProjectID}
}

func key(t GinkgoTInterface) string {
	GinkgoHelper()
	id, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	return id
}

func keyUUID() string { return key(GinkgoT()) }

func decoded(t GinkgoTInterface, r domain.Response) map[string]string {
	GinkgoHelper()
	var values map[string]json.RawMessage
	Expect(json.Unmarshal(r.Body, &values)).To(Succeed())
	delete(values, "context_refs")
	out := make(map[string]string, len(values))
	for name, raw := range values {
		var value string
		Expect(json.Unmarshal(raw, &value)).To(Succeed())
		out[name] = value
	}
	return out
}

func encodedTest(value any) []byte { b, _ := json.Marshal(value); return b }

func (f *fixture) reopen(_ GinkgoTInterface) {
	f.store.SimulateRestart()
}

func (f *fixture) pendingSeal(t GinkgoTInterface, doc *string, content string) (string, string, domain.Checkpoint) {
	GinkgoHelper()
	target, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": doc})
	r, err := f.core.Create(ctx, f.token, key(t), importer.CreateRequest{
		Purpose: "result", InputMode: "directory", SelectionName: "ordinary result", Target: target,
	})
	Expect(err).NotTo(HaveOccurred())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	hash := sha256.Sum256([]byte(content))
	length := int64(len(content))
	ack, err := f.core.Put(ctx, f.token, created.ID, importer.Chunk{
		Path: "hello.html", Kind: "file", Hash: hex.EncodeToString(hash[:]), Length: &length, Final: true,
	}, bytes.NewBufferString(content))
	Expect(err).NotTo(HaveOccurred())
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, err = f.core.Complete(ctx, f.token, created.ID, key(t), cp)
	Expect(err).NotTo(HaveOccurred())
	return created.ID, decoded(t, r)["job_id"], cp
}

func (f *fixture) sealed(t GinkgoTInterface, doc *string, content string) string {
	GinkgoHelper()
	u, j, _ := f.pendingSeal(t, doc, content)
	Expect(f.core.Process(ctx, j)).To(Succeed())
	return u
}

func (f *fixture) imported(t GinkgoTInterface, upload, version string) (string, string) {
	GinkgoHelper()
	r, err := f.core.Import(ctx, f.token, key(t), importer.ImportRequest{
		UploadID: upload, DocumentPresent: true, VersionID: version,
	})
	Expect(err).NotTo(HaveOccurred())
	job := decoded(t, r)["job_id"]
	Expect(f.core.Process(ctx, job)).To(Succeed())
	j, err := f.store.Job(ctx, job)
	Expect(err).NotTo(HaveOccurred())
	var result map[string]any
	Expect(json.Unmarshal(j.Result, &result)).To(Succeed())
	return result["document_id"].(string), result["version_id"].(string)
}

func (f *fixture) seedScoped(t GinkgoTInterface, scope domain.CredentialScope) string {
	GinkgoHelper()
	token, err := sec.Secret()
	Expect(err).NotTo(HaveOccurred())
	principal, binding, credential := key(t), key(t), key(t)
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		l, err := tx.Library()
		if err != nil {
			return err
		}
		p, err := tx.Scope(f.project)
		if err != nil {
			return err
		}
		if err = tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{ID: principal, BindingID: binding, Active: true, Scope: scope}); err != nil {
			return err
		}
		if err = tx.PutWorkflowSelection(domain.WorkflowSelection{BindingID: binding, PrincipalID: principal, ProjectID: f.project}, 0); err != nil {
			return err
		}
		return tx.PutScopedCredential(domain.ScopedCredential{
			ID: credential, PrincipalID: principal, TokenHash: sec.Verifier("workflow", token),
			AuthEpoch: l.AuthEpoch, Scope: scope, MutationProjectID: f.project,
			Permissions:    map[string]int64{f.project: p.Project.PermissionsRevision},
			ConfigRevision: p.ConfigRevision, CreatedAt: time.Now().UTC().Truncate(time.Millisecond),
		})
	})).To(Succeed())
	return token
}

func (f *fixture) versionCount(document string) int {
	n := 0
	for _, v := range f.store.Query.Versions {
		if v.DocumentID == document && v.Sequence > 0 {
			n++
		}
	}
	return n
}

func lifecycleRaceChange(f *fixture, document, operation string) {
	GinkgoHelper()
	d, err := f.store.Document(ctx, document)
	Expect(err).NotTo(HaveOccurred())
	q := query.New(f.store, f.auth, nil)
	r, err := q.LifecyclePlanCreate(ctx, f.token, "", document, encodedTest(map[string]any{"operation": operation, "expected_revision": d.Revision}))
	Expect(err).NotTo(HaveOccurred())
	var plan domain.LifecyclePage
	Expect(json.Unmarshal(r.Body, &plan)).To(Succeed())
	_, err = q.LifecycleCommit(ctx, f.token, plan.ID, "", encodedTest(map[string]any{"plan_id": plan.ID, "expected_revision": plan.ExpectedRevision, "confirmed": true}))
	Expect(err).NotTo(HaveOccurred())
}

type generationDriver struct {
	data         []byte
	calls        atomic.Int32
	faultJob     string
	unknownDrain bool
	cleanup      error
	late         error
}

func (d *generationDriver) Execute(_ context.Context, a domain.ProviderAttempt, _ []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	d.calls.Add(1)
	if err := send(); err != nil {
		return work.ProviderOutcome{LocalClosed: true}, err
	}
	if err := ack(work.ProviderProgress{RequestID: "controlled-turn", SessionID: "controlled-thread"}); err != nil {
		return work.ProviderOutcome{LocalClosed: true}, err
	}
	closed, cleanup, late := true, error(nil), error(nil)
	if a.JobID == d.faultJob {
		closed, cleanup, late = !d.unknownDrain, d.cleanup, d.late
	}
	return work.ProviderOutcome{
		State: "result_saved", CompletionObserved: true, LocalClosed: closed,
		CleanupError: cleanup, RequestID: "controlled-turn", SessionID: "controlled-thread",
		Body: io.NopCloser(bytes.NewReader(d.data)),
	}, late
}

func (d *generationDriver) Cancel(context.Context, domain.ProviderAttempt) error {
	return domain.ErrReconciliation
}

func (d *generationDriver) Reconcile(context.Context, domain.ProviderAttempt, bool) (work.ProviderOutcome, error) {
	Fail("saved continuation must not query provider")
	return work.ProviderOutcome{}, domain.ErrReconciliation
}

func generationArchive() []byte {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, p := range []string{"read.html", "nested/next.html", "assets/app.js", "empty/"} {
		w, err := z.Create(p)
		Expect(err).NotTo(HaveOccurred())
		if !strings.HasSuffix(p, "/") {
			_, err = w.Write([]byte("<html>" + p + "</html>"))
			Expect(err).NotTo(HaveOccurred())
		}
	}
	Expect(z.Close()).To(Succeed())
	return out.Bytes()
}

func ownedGenerationInvocation() domain.GenerationInvocation {
	owned, err := skills.Owned()
	Expect(err).NotTo(HaveOccurred())
	return domain.GenerationInvocation{
		SkillPath:    "/mem/skills/use-haeryong/SKILL.md",
		SkillSHA:     owned.SHA256,
		SkillVersion: owned.Version,
	}
}

func generationJob(f *fixture, intent string, doc, base *string) domain.GenerationIntent {
	t := GinkgoT()
	request := sha256.Sum256([]byte("independent requested explanation " + key(t)))
	g := domain.GenerationIntent{
		JobID: key(t), ProjectID: f.project, AllocatedDocumentID: key(t),
		VersionID: key(t), DraftID: key(t), Intent: intent,
		RequestHash: hex.EncodeToString(request[:]), Title: "complete generated explanation",
		CreatedAt: "2026-10-30T12:00:00Z", DocumentID: doc, BaseVersionID: base,
	}
	actor, err := f.auth.Authenticate(ctx, f.token)
	Expect(err).NotTo(HaveOccurred())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		p, err := tx.Scope(f.project)
		if err != nil {
			return err
		}
		if doc != nil {
			d, err := tx.Document(*doc)
			if err != nil {
				return err
			}
			g.AllocatedDocumentID = d.ID
			g.DocumentRevision = d.Revision
		}
		target, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": doc})
		scope, _ := json.Marshal(domain.ProviderScope{
			PrincipalID: actor.PrincipalID, AuthEpoch: actor.AuthEpoch,
			CredentialScope: actor.Scope, Target: target, RequestSHA: g.RequestHash,
		})
		if err = tx.CreateJob(domain.Job{
			ID: g.JobID, Kind: "generation", Scope: scope,
			ConfigRevision: cfg.Revision, Permissions: map[string]int64{f.project: p.Project.PermissionsRevision},
		}); err != nil {
			return err
		}
		if err = tx.CreateDraft(domain.Draft{
			ID: g.DraftID, ProjectID: g.ProjectID, DocumentID: doc, BaseVersionID: base,
			AllocatedDocumentID: g.AllocatedDocumentID, ProposedVersionID: g.VersionID,
			JobID: g.JobID, State: "preparing", Intent: intent, CreatedAt: g.CreatedAt,
		}); err != nil {
			return err
		}
		return tx.CreateGenerationIntent(g)
	})).To(Succeed())
	return g
}

func readyGeneration(f *fixture, doc, base *string) (domain.GenerationIntent, *generationDriver) {
	g := generationJob(f, "draft", doc, base)
	driver := &generationDriver{data: generationArchive()}
	p := &work.ProviderCoordinator{
		Store: f.store, Bytes: f.store, Driver: driver,
		Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration,
	}
	Expect(p.Process(ctx, g.JobID)).To(Succeed())
	return g, driver
}

func draftUpload(f *fixture, draft string, doc *string, text string) string {
	target := encodedTest(map[string]any{"project_id": f.project, "document_id": doc, "draft_id": draft})
	r, err := f.core.Create(ctx, f.token, key(GinkgoT()), importer.CreateRequest{
		Purpose: "result", InputMode: "directory", Target: target,
	})
	Expect(err).NotTo(HaveOccurred())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	data := []byte(text)
	h := sha256.Sum256(data)
	size := int64(len(data))
	ack, err := f.core.Put(ctx, f.token, created.ID, importer.Chunk{
		Path: "new/only.html", Kind: "file", Hash: hex.EncodeToString(h[:]), Length: &size, Final: true,
	}, bytes.NewReader(data))
	Expect(err).NotTo(HaveOccurred())
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, err = f.core.Complete(ctx, f.token, created.ID, key(GinkgoT()), cp)
	Expect(err).NotTo(HaveOccurred())
	Expect(f.core.Process(ctx, decoded(GinkgoT(), r)["job_id"])).To(Succeed())
	return created.ID
}

func draftMetadata(f *fixture, draft, operation, raw string) *importer.ObjectRef {
	r, err := f.core.Create(ctx, f.token, key(GinkgoT()), importer.CreateRequest{
		Purpose: "metadata", InputMode: "object",
		Target: encodedTest(map[string]any{"action": "draft_replace", "operation_id": operation, "draft_id": draft}),
	})
	Expect(err).NotTo(HaveOccurred())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	b := []byte(raw)
	h := sha256.Sum256(b)
	size := int64(len(b))
	ack, err := f.core.Put(ctx, f.token, created.ID, importer.Chunk{
		Path: "_input", Kind: "file", Hash: hex.EncodeToString(h[:]), Length: &size, Final: true,
	}, bytes.NewReader(b))
	Expect(err).NotTo(HaveOccurred())
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, err = f.core.Complete(ctx, f.token, created.ID, key(GinkgoT()), cp)
	Expect(err).NotTo(HaveOccurred())
	Expect(f.core.Process(ctx, decoded(GinkgoT(), r)["job_id"])).To(Succeed())
	return &importer.ObjectRef{
		ID: created.ID, Hash: hex.EncodeToString(h[:]), Size: strconv.FormatInt(size, 10), MediaType: "application/json",
	}
}

func generationHTTP(f *fixture) http.Handler {
	gen := generation.New(f.store, f.auth, nil, ownedGenerationInvocation(), codex.SemanticRequestSHA)
	handler, err := httpauth.New(f.auth, httpauth.Policy{
		Hosts: []string{"127.0.0.1:9270"}, Origins: []string{"http://127.0.0.1:9270"},
	}, httpimports.NewGeneration(f.core, gen))
	Expect(err).NotTo(HaveOccurred())
	return handler
}

func generationHTTPRequest(handler http.Handler, f *fixture, method, p, opKey, etag string, body []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:9270"+p, bytes.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+f.token)
	if opKey != "" {
		r.Header.Set("Idempotency-Key", opKey)
	}
	if etag != "" {
		r.Header.Set("If-Match", etag)
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

type draftReadGrant struct{ token, binding, principal string }

func draftReadCredential(f *fixture, kind, draft string, expires *time.Time) draftReadGrant {
	GinkgoHelper()
	token, err := sec.Secret()
	Expect(err).NotTo(HaveOccurred())
	g := draftReadGrant{token: token, binding: keyUUID()}
	r, err := f.auth.IssueWorkflowGrant(ctx, f.token, keyUUID(), auth.WorkflowGrantRequest{
		BindingID: g.binding, CredentialID: keyUUID(), TokenVerifier: sec.Verifier("workflow", token),
		Workflow: kind, ProjectID: f.project, DraftIDs: []string{draft}, ExpiresAt: expires,
	})
	Expect(err).NotTo(HaveOccurred())
	var view auth.WorkflowGrant
	Expect(json.Unmarshal(r.Body, &view)).To(Succeed())
	g.principal = view.PrincipalID
	return g
}

func draftFilesHTTP(f *fixture) http.Handler {
	GinkgoHelper()
	h := (&httpv1.Handler{}).DraftPreviewHandler(f.core)
	guarded, err := httpauth.New(f.auth, httpauth.Policy{
		Hosts: []string{"127.0.0.1:9270"}, Origins: []string{"http://127.0.0.1:9270"},
	}, h)
	Expect(err).NotTo(HaveOccurred())
	return guarded
}

func draftReadRequest(h http.Handler, token, method, p, opKey, etag string, body []byte) *httptest.ResponseRecorder {
	GinkgoHelper()
	r := httptest.NewRequest(method, "http://127.0.0.1:9270"+p, bytes.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	if opKey != "" {
		r.Header.Set("Idempotency-Key", opKey)
	}
	if etag != "" {
		r.Header.Set("If-Match", etag)
	}
	if len(body) > 0 {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// memCaptureFiles implements source.FileReader purely in memory.
type memCaptureFiles struct {
	mu    sync.RWMutex
	files map[string]map[string][]byte
}

func newMemCaptureFiles() *memCaptureFiles {
	return &memCaptureFiles{files: map[string]map[string][]byte{}}
}

func (m *memCaptureFiles) set(root, rel string, data []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.files[root] == nil {
		m.files[root] = map[string][]byte{}
	}
	m.files[root][path.Clean(rel)] = append([]byte(nil), data...)
}

func (m *memCaptureFiles) Open(_ context.Context, root, rel string) (io.ReadCloser, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	tree, ok := m.files[root]
	if !ok {
		return nil, source.ErrInvalidRoot
	}
	data, ok := tree[path.Clean(rel)]
	if !ok {
		return nil, os.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (m *memCaptureFiles) List(_ context.Context, root, prefix string) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	tree, ok := m.files[root]
	if !ok {
		return nil, source.ErrInvalidRoot
	}
	clean := strings.Trim(path.Clean(prefix), "/")
	if clean == "." {
		clean = ""
	}
	out := []string{}
	for p := range tree {
		if clean == "" || p == clean || strings.HasPrefix(p, clean+"/") {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out, nil
}

// fakeGitReader implements source.GitReader + source.CaptureGitReader purely in memory.
type fakeGitReader struct {
	mu    sync.RWMutex
	head  map[string]string
	blobs map[string]map[string]map[string][]byte // root -> rev -> path -> bytes
}

func newFakeGitReader() *fakeGitReader {
	return &fakeGitReader{
		head:  map[string]string{},
		blobs: map[string]map[string]map[string][]byte{},
	}
}

func (g *fakeGitReader) commit(root, rev string, files map[string][]byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.head[root] = rev
	if g.blobs[root] == nil {
		g.blobs[root] = map[string]map[string][]byte{}
	}
	cp := make(map[string][]byte, len(files))
	for k, v := range files {
		cp[path.Clean(k)] = append([]byte(nil), v...)
	}
	g.blobs[root][rev] = cp
}

func (g *fakeGitReader) ResolveRevision(_ context.Context, root, rev string) error {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.blobs[root] == nil {
		return source.ErrInvalidRoot
	}
	if _, ok := g.blobs[root][rev]; !ok {
		return source.ErrObjectMissing
	}
	return nil
}

func (g *fakeGitReader) ResolveHead(_ context.Context, root string) (string, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	h, ok := g.head[root]
	if !ok {
		return "", source.ErrInvalidRoot
	}
	return h, nil
}

func (g *fakeGitReader) ResolveRef(ctx context.Context, root, ref string) (string, error) {
	if ref == "" || ref == "HEAD" {
		return g.ResolveHead(ctx, root)
	}
	if err := g.ResolveRevision(ctx, root, ref); err != nil {
		return "", err
	}
	return ref, nil
}

func (g *fakeGitReader) ChangedPaths(_ context.Context, _, _, _ string, _ []string) ([]string, error) {
	return nil, nil
}

func (g *fakeGitReader) ReadBlob(_ context.Context, root, rev, rel string) (io.ReadCloser, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	revs, ok := g.blobs[root]
	if !ok {
		return nil, source.ErrInvalidRoot
	}
	tree, ok := revs[rev]
	if !ok {
		return nil, source.ErrObjectMissing
	}
	data, ok := tree[path.Clean(rel)]
	if !ok {
		return nil, source.ErrObjectMissing
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (g *fakeGitReader) ListTree(_ context.Context, root, rev, prefix string) ([]string, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	tree, ok := g.blobs[root][rev]
	if !ok {
		return nil, source.ErrObjectMissing
	}
	clean := strings.Trim(path.Clean(prefix), "/")
	if clean == "." {
		clean = ""
	}
	out := []string{}
	for p := range tree {
		if clean == "" || p == clean || strings.HasPrefix(p, clean+"/") {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out, nil
}

type countingQuestionFiles struct {
	source.FileReader
	opens int
}

func (f *countingQuestionFiles) Open(ctx context.Context, root, p string) (io.ReadCloser, error) {
	f.opens++
	return f.FileReader.Open(ctx, root, p)
}

func askFixture(f *fixture) (*questions.Service, *fakeGitReader, *memCaptureFiles, string, questions.Request) {
	_, version := f.imported(GinkgoT(), f.sealed(GinkgoT(), nil, "<html><body>exact explanation</body></html>"), key(GinkgoT()))
	git := newFakeGitReader()
	files := newMemCaptureFiles()
	sources := source.New(f.store, f.auth, f.store, git)
	sources.Files = files
	s := questions.New(f.store, f.auth, sources, codex.SemanticRequestSHA)
	page := "hello.html"
	return s, git, files, version, questions.Request{
		Question:       "Explain this captured page without inventing source verification.",
		PagePath:       &page,
		ProviderID:     "codex",
		SourcesPresent: true,
		Sources:        source.CaptureRequest{Selections: []source.CaptureSelection{}},
	}
}

func askStart(s *questions.Service, f *fixture, version string, input questions.Request) (string, string) {
	r, err := s.Start(ctx, f.token, key(GinkgoT()), version, input)
	Expect(err).NotTo(HaveOccurred())
	Expect(r.Status).To(Equal(202))
	var accepted map[string]string
	Expect(json.Unmarshal(r.Body, &accepted)).To(Succeed())
	return accepted["question_id"], accepted["job_id"]
}

func answerBytes(state, body string) []byte {
	b, err := json.Marshal(domain.AnswerEnvelope{
		State: state, Body: body,
		Citations: []domain.QuestionCitation{}, ExplanationReferences: []domain.ExplanationReference{}, Limitations: []domain.QuestionLimitation{},
	})
	Expect(err).NotTo(HaveOccurred())
	return b
}

func questionMapping(f *fixture, id, root string, allowed bool) {
	providers := []string{}
	if allowed {
		providers = append(providers, "codex")
	}
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var value map[string]any
		if err = json.Unmarshal(cfg.Value, &value); err != nil {
			return err
		}
		value["projects"] = map[string]any{
			f.project: map[string]any{
				"sources": []any{map[string]any{
					"source_id": id, "kind": "files", "root_path": root,
					"repo_id": nil, "retention_mode": "selected_snapshot", "provider_ids": providers,
				}},
			},
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		return tx.SetConfiguration(domain.Configuration{Revision: cfg.Revision, Value: raw, Actor: "controlled owner configuration"}, cfg.Revision)
	})).To(Succeed())
}

func questionSource(f *fixture, files *memCaptureFiles, input *questions.Request) (string, string) {
	root := "/mem/question-source-" + keyUUID()
	id := keyUUID()
	files.set(root, "selected.txt", []byte("exact selected project source\nsecond line\n"))
	questionMapping(f, id, root, true)
	input.Sources = source.CaptureRequest{
		SourceMode: "current",
		Selections: []source.CaptureSelection{{SourceID: id, Paths: []source.CapturePath{{Path: "selected.txt"}}}},
	}
	input.SourcesPresent = true
	return id, root
}

type questionCitationDriver struct {
	f       *fixture
	observe bool
	body    string
	calls   atomic.Int32
}

func (d *questionCitationDriver) Execute(ctx context.Context, a domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	d.calls.Add(1)
	if err := send(); err != nil {
		return work.ProviderOutcome{LocalClosed: true}, err
	}
	citations := []domain.QuestionCitation{}
	observed := []domain.ProviderInput{}
	for _, input := range inputs {
		var read domain.CapturedRead
		var object domain.Object
		err := d.f.store.Write(ctx, func(tx app.WriteTx) error {
			var err error
			read, err = tx.CapturedRead(input.ReadID)
			if err != nil {
				return err
			}
			object, err = tx.Object(input.Hash)
			return err
		})
		if err != nil {
			return work.ProviderOutcome{LocalClosed: true}, err
		}
		if err = d.f.store.Read(ctx, object, domain.Pin{Kind: "controlled_question_delivery", OwnerID: a.ID}, func(r io.ReadSeeker) error {
			_, err := io.Copy(io.Discard, r)
			return err
		}); err != nil {
			return work.ProviderOutcome{LocalClosed: true}, err
		}
		origin := "daemon_supplied"
		id := input.ReadID
		citations = append(citations, domain.QuestionCitation{
			Basis: "observed_input", ReadID: &id, InputOrigin: &origin,
			TargetSetID: a.TargetSetID, Source: read.SourceJSON, Location: read.LocationJSON, Hash: input.Hash,
		})
		if d.observe {
			observed = append(observed, domain.ProviderInput{AttemptID: a.ID, ReadID: id, ObservedOrigin: origin})
		}
	}
	if err := ack(work.ProviderProgress{RequestID: a.ID, SessionID: a.JobID, Observed: observed}); err != nil {
		return work.ProviderOutcome{LocalClosed: true}, err
	}
	answerBody := d.body
	if answerBody == "" {
		answerBody = "This controlled answer cites the exact supplied project file."
	}
	body, err := json.Marshal(domain.AnswerEnvelope{
		State: "final", Body: answerBody, Citations: citations,
		ExplanationReferences: []domain.ExplanationReference{}, Limitations: []domain.QuestionLimitation{},
	})
	if err != nil {
		return work.ProviderOutcome{LocalClosed: true}, err
	}
	return work.ProviderOutcome{
		State: "result_saved", CompletionObserved: true, LocalClosed: true,
		RequestID: a.ID, SessionID: a.JobID, Body: io.NopCloser(bytes.NewReader(body)),
	}, nil
}

func (d *questionCitationDriver) Cancel(context.Context, domain.ProviderAttempt) error {
	return domain.ErrReconciliation
}

func (d *questionCitationDriver) Reconcile(context.Context, domain.ProviderAttempt, bool) (work.ProviderOutcome, error) {
	Fail("saved question must not execute a provider lookup")
	return work.ProviderOutcome{}, domain.ErrReconciliation
}

func renamePurposeProject(f *fixture, name string) {
	settings := config.New(f.store, f.auth, nil)
	current, err := settings.Read(ctx, f.token)
	Expect(err).NotTo(HaveOccurred())
	response, err := settings.Plan(ctx, f.token, keyUUID(), config.PlanRequest{
		Scope: config.Scope{Kind: "project", ProjectID: f.project}, ExpectedRevision: current.ConfigRevision,
		Changes: map[string]any{"name": name},
	})
	Expect(err).NotTo(HaveOccurred())
	var plan domain.ConfigurationPlan
	Expect(json.Unmarshal(response.Body, &plan)).To(Succeed())
	_, err = settings.Commit(ctx, f.token, plan.ID, "", config.CommitRequest{ExpectedRevision: current.ConfigRevision, Confirmed: true})
	Expect(err).NotTo(HaveOccurred())
	project, err := f.store.Project(ctx, f.project)
	Expect(err).NotTo(HaveOccurred())
	Expect(project.Name).To(Equal(name))
}

func purposeMetadata(purpose *string) io.Reader {
	if purpose == nil {
		return nil
	}
	raw, err := json.Marshal(map[string]any{"document": map[string]any{"purpose": *purpose}})
	Expect(err).NotTo(HaveOccurred())
	return bytes.NewReader(raw)
}

func purposeImport(f *fixture, document, base *string, purpose *string) domain.Version {
	r, err := f.core.Import(ctx, f.token, keyUUID(), importer.ImportRequest{
		UploadID:   f.sealed(GinkgoT(), document, "complete unchanged purpose payload"),
		DocumentID: document, DocumentPresent: true,
		BaseVersionID: base, BasePresent: base != nil,
		Metadata: purposeMetadata(purpose),
	})
	Expect(err).NotTo(HaveOccurred())
	job := decoded(GinkgoT(), r)["job_id"]
	Expect(f.core.Process(ctx, job)).To(Succeed())
	j, err := f.store.Job(ctx, job)
	Expect(err).NotTo(HaveOccurred())
	var result map[string]any
	Expect(json.Unmarshal(j.Result, &result)).To(Succeed())
	v, err := f.store.Version(ctx, result["version_id"].(string))
	Expect(err).NotTo(HaveOccurred())
	return v
}

func seededFindingFixture(f *fixture, mode, kind, purpose string, actorToken string) (*generation.Service, domain.Finding) {
	return seededFindingFixtureWithActor(f, mode, kind, purpose, func(string, string) string { return actorToken })
}

func seededFindingFixtureWithActor(f *fixture, mode, kind, purpose string, actorFn func(doc, version string) string) (*generation.Service, domain.Finding) {
	var doc, version string
	if purpose == "" {
		doc, version = f.imported(GinkgoT(), f.sealed(GinkgoT(), nil, "original complete explanation"), keyUUID())
	} else {
		v := purposeImport(f, nil, nil, &purpose)
		doc, version = v.DocumentID, v.ID
	}
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var value map[string]any
		if err = json.Unmarshal(cfg.Value, &value); err != nil {
			return err
		}
		value["maintenance"].(map[string]any)["content_generation"] = mode
		projects := value["projects"].(map[string]any)
		project, ok := projects[f.project].(map[string]any)
		if !ok {
			project = map[string]any{}
			projects[f.project] = project
		}
		project["provider_id"] = "codex"
		cfg.Value, err = json.Marshal(value)
		if err != nil {
			return err
		}
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	tok := f.token
	if actorFn != nil {
		if custom := actorFn(doc, version); custom != "" {
			tok = custom
		}
	}
	actor, err := f.auth.Authenticate(ctx, tok)
	Expect(err).NotTo(HaveOccurred())

	scanJobID := keyUUID()
	var finding domain.Finding
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		sc, err := tx.Scope(f.project)
		if err != nil {
			return err
		}
		v, err := tx.PublishedVersion(version)
		if err != nil {
			return err
		}
		scopeBytes, _ := json.Marshal(map[string]any{
			"principal_id": actor.PrincipalID, "auth_epoch": actor.AuthEpoch,
			"credential_scope": actor.Scope,
		})
		if err := tx.CreateJob(domain.Job{
			ID: scanJobID, Kind: "scan", Scope: scopeBytes,
			ConfigRevision: cfg.Revision, Permissions: map[string]int64{f.project: sc.Project.PermissionsRevision},
		}); err != nil {
			return err
		}
		if _, err := tx.ClaimJob(scanJobID); err != nil {
			return err
		}
		run := domain.ScanRun{
			JobID:                scanJobID,
			PrincipalID:          actor.PrincipalID,
			AuthKind:             actor.Scope.Kind,
			CapturedScope:        actor.Scope,
			MutationProjectID:    f.project,
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: map[string]int64{f.project: sc.Project.PermissionsRevision},
			EffectivePolicy: domain.ScanPolicySnapshot{
				Scope:                     "project",
				ProjectIDs:                []string{f.project},
				Depth:                     "full_scope",
				ContentGeneration:         mode,
				MaxProviderAttemptsPerRun: 25,
				MaxRunSeconds:             3600,
				MaxConcurrentAIJobs:       2,
			},
			EnumerationComplete: true,
			Stage:               "generate",
		}
		if err := tx.CreateScanRun(run, []domain.ScanCapturedVersion{{
			JobID: scanJobID, VersionOrdinal: 1, ProjectID: f.project, DocumentID: doc,
			VersionID: version, ManifestSHA256: v.ManifestSHA, MetadataSHA256: v.MetadataHash,
		}}); err != nil {
			return err
		}
		finding = domain.Finding{
			ID: "fnd-" + scanJobID + "-selected-gap", JobID: scanJobID, Kind: kind, Origin: "ai",
			ProjectID: f.project, DocumentID: &doc, VersionID: &version,
			Evidence: json.RawMessage("{}"), EvidenceFingerprint: strings.Repeat("a", 64),
			Rationale: "Selected supported gap", Uncertainty: "Controlled fixture only",
			CapturedConfigRevision: cfg.Revision, PermissionsRevision: sc.Project.PermissionsRevision,
			Status: "proposed", ApprovalRequired: true, AppliedRef: json.RawMessage("null"),
			Revision: 1, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}
		finding.Proposal, _ = json.Marshal(map[string]any{
			"origin_unit": map[string]any{"project_id": f.project, "document_id": doc, "version_id": version, "unit_kind": "version"},
			"theme":       "Explain the missing connection",
		})
		if err := tx.PutFinding(finding); err != nil {
			return err
		}
		dk, dm, err := scan.DecisionIdentity(tx, finding)
		if err != nil {
			return err
		}
		return tx.SaveFindingDecisionBasis(domain.FindingDecisionBasis{
			FindingID: finding.ID,
			Key:       dk,
			Material:  dm,
		})
	})).To(Succeed())

	gen := generation.New(f.store, f.auth, nil, ownedGenerationInvocation(), codex.SemanticRequestSHA)
	return gen, finding
}

func selectedGeneration(f *fixture, finding domain.Finding) generation.Request {
	rev := finding.Revision
	input := generation.Request{
		ProjectID: f.project, DocumentPresent: true, BasePresent: true,
		Intent: "draft", ProviderID: "codex",
		Prompt:          "Create a complete unpublished explanation of the supported selected gap",
		FindingID:       finding.ID,
		FindingRevision: &rev,
	}
	if finding.Kind == "new_version_proposal" {
		if finding.DocumentID != nil {
			docID := *finding.DocumentID
			input.DocumentID = &docID
		}
		if finding.VersionID != nil {
			verID := *finding.VersionID
			input.BaseVersionID = &verID
		}
	}
	return input
}

type lifecycleRaceBytes struct {
	importer.Bytes
	once             sync.Once
	holdPut          bool
	entered, release chan struct{}
}

func (b *lifecycleRaceBytes) hold() { b.once.Do(func() { close(b.entered); <-b.release }) }
func (b *lifecycleRaceBytes) Put(ctx context.Context, r io.Reader, commit func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	o, err := b.Bytes.Put(ctx, r, commit)
	if err == nil && b.holdPut {
		b.hold()
	}
	return o, err
}
func (b *lifecycleRaceBytes) Read(ctx context.Context, o domain.Object, p domain.Pin, read func(io.ReadSeeker) error) error {
	if !b.holdPut {
		b.hold()
	}
	return b.Bytes.Read(ctx, o, p, read)
}
func lifecycleAwaitBarrier(entered <-chan struct{}) {
	GinkgoHelper()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		Fail("lifecycle worker barrier not reached")
	}
}
