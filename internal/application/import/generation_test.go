package importer_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	query "haeryong.local/haeryong/internal/application/query"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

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
	if e := send(); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	if e := ack(work.ProviderProgress{RequestID: "controlled-turn", SessionID: "controlled-thread"}); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	closed, cleanup, late := true, error(nil), error(nil)
	if a.JobID == d.faultJob {
		closed, cleanup, late = !d.unknownDrain, d.cleanup, d.late
	}
	return work.ProviderOutcome{State: "result_saved", CompletionObserved: true, LocalClosed: closed, CleanupError: cleanup, RequestID: "controlled-turn", SessionID: "controlled-thread", Body: io.NopCloser(bytes.NewReader(d.data))}, late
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
		w, e := z.Create(p)
		Expect(e).NotTo(HaveOccurred())
		if !strings.HasSuffix(p, "/") {
			_, e = w.Write([]byte("<html>" + p + "</html>"))
			Expect(e).NotTo(HaveOccurred())
		}
	}
	Expect(z.Close()).To(Succeed())
	return out.Bytes()
}
func generationJob(f *fixture, intent string, doc, base *string) domain.GenerationIntent {
	t := GinkgoT()
	request := sha256.Sum256([]byte("independent requested explanation " + key(t)))
	g := domain.GenerationIntent{JobID: key(t), ProjectID: f.project, AllocatedDocumentID: key(t), VersionID: key(t), DraftID: key(t), Intent: intent, RequestHash: hex.EncodeToString(request[:]), Title: "complete generated explanation", CreatedAt: "2026-10-30T12:00:00Z", DocumentID: doc, BaseVersionID: base}
	actor, e := f.auth.Authenticate(ctx, f.token)
	Expect(e).NotTo(HaveOccurred())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		p, e := tx.Scope(f.project)
		if e != nil {
			return e
		}
		if doc != nil {
			d, e := tx.Document(*doc)
			if e != nil {
				return e
			}
			g.AllocatedDocumentID = d.ID
			g.DocumentRevision = d.Revision
		}
		target, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": doc})
		scope, _ := json.Marshal(domain.ProviderScope{PrincipalID: actor.PrincipalID, AuthEpoch: actor.AuthEpoch, CredentialScope: actor.Scope, Target: target, RequestSHA: g.RequestHash})
		if e = tx.CreateJob(domain.Job{ID: g.JobID, Kind: "generation", Scope: scope, ConfigRevision: cfg.Revision, Permissions: map[string]int64{f.project: p.Project.PermissionsRevision}}); e != nil {
			return e
		}
		if e = tx.CreateDraft(domain.Draft{ID: g.DraftID, ProjectID: g.ProjectID, DocumentID: doc, BaseVersionID: base, AllocatedDocumentID: g.AllocatedDocumentID, ProposedVersionID: g.VersionID, JobID: g.JobID, State: "preparing", Intent: intent, CreatedAt: g.CreatedAt}); e != nil {
			return e
		}
		return tx.CreateGenerationIntent(g)
	})).To(Succeed())
	return g
}

var _ = It("GGEN05 complete saved directory is prepared outside the writer and atomically published without requiring an index page", Label("unit"), func() {
	f := newFixture(GinkgoT())
	g := generationJob(f, "publish", nil, nil)
	driver := &generationDriver{data: generationArchive()}
	p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(p.Process(ctx, g.JobID)).To(Succeed())
	Expect(driver.calls.Load()).To(Equal(int32(1)))
	j, e := f.store.Job(ctx, g.JobID)
	Expect(e).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("completed"), j.Error)
	v, e := f.store.Version(ctx, g.VersionID)
	Expect(e).NotTo(HaveOccurred())
	Expect(v.DocumentID).To(Equal(g.AllocatedDocumentID))
	Expect(v.DefaultPage).NotTo(BeNil())
	Expect(*v.DefaultPage).To(Equal("nested/next.html"))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		d, e := tx.Draft(g.DraftID)
		if e != nil {
			return e
		}
		Expect(d.State).To(Equal("published"))
		Expect(d.PublishedVersionID).To(Equal(v.ID))
		rows, e := tx.Entries(v.ContentSetID, "", 64)
		if e != nil {
			return e
		}
		Expect(rows).To(HaveLen(6))
		_, e = tx.Page(v.ID, "read.html")
		return e
	})).To(Succeed())
	var result map[string]any
	Expect(json.Unmarshal(j.Result, &result)).To(Succeed())
	Expect(result["version_id"]).To(Equal(v.ID))
})
var _ = It("GGEN06 stale publication keeps a complete ready draft and exact saved continuation performs no Execute", Label("unit"), func() {
	f := newFixture(GinkgoT())
	u := f.sealed(GinkgoT(), nil, "<html>old base</html>")
	doc, base := f.imported(GinkgoT(), u, key(GinkgoT()))
	g := generationJob(f, "publish", &doc, &base)
	driver := &generationDriver{data: generationArchive()}
	p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	// A deliberately newer independent publication, not an overwritten captured base.
	upload := f.sealed(GinkgoT(), &doc, "<html>new current</html>")
	r, e := f.core.Import(ctx, f.token, key(GinkgoT()), importer.ImportRequest{UploadID: upload, DocumentID: &doc, DocumentPresent: true, BaseVersionID: &base, BasePresent: true})
	Expect(e).NotTo(HaveOccurred())
	Expect(f.core.Process(ctx, decoded(GinkgoT(), r)["job_id"])).To(Succeed())
	Expect(p.Process(ctx, g.JobID)).To(Succeed())
	Expect(driver.calls.Load()).To(Equal(int32(1)))
	j, e := f.store.Job(ctx, g.JobID)
	Expect(e).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("paused"))
	Expect(j.Error).To(Equal("VERSION_CONFLICT"))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		d, e := tx.Draft(g.DraftID)
		if e != nil {
			return e
		}
		Expect(d.State).To(Equal("ready"))
		Expect(*d.BaseVersionID).To(Equal(base))
		Expect(d.ContentSetID).NotTo(BeEmpty())
		history, e := tx.DraftHistory(d.ID, 0, 64)
		if e != nil {
			return e
		}
		Expect(history).To(HaveLen(2))
		_, e = tx.ResumeProviderJob(j.ID, j.AttemptGeneration, "continue")
		return e
	})).To(Succeed())
	p.Driver = nil
	Expect(p.Process(ctx, g.JobID)).To(Succeed())
	Expect(driver.calls.Load()).To(Equal(int32(1)))
	j, e = f.store.Job(ctx, g.JobID)
	Expect(e).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("paused"))
	Expect(j.Error).To(Equal("VERSION_CONFLICT"))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		d, e := tx.Draft(g.DraftID)
		if e != nil {
			return e
		}
		Expect(d.State).To(Equal("ready"))
		h, e := tx.DraftHistory(d.ID, 0, 64)
		Expect(h).To(HaveLen(2))
		return e
	})).To(Succeed())
})

var _ = It("GGEN07 phase collection retains preparation and independent cleanup diagnostics while Reader Review and subsequent work remain available", Label("unit"), func() {
	for _, mode := range []string{"safe", "unknown-drain", "cleanup-failure", "late-protocol"} {
		f := newFixture(GinkgoT())
		baselineUpload := f.sealed(GinkgoT(), nil, "<html>Reader remains independent</html>")
		_, version := f.imported(GinkgoT(), baselineUpload, key(GinkgoT()))
		first := generationJob(f, "draft", nil, nil)
		next := generationJob(f, "draft", nil, nil)
		preparation := errors.New("controlled generation preparation failure")
		independent := errors.New("independent native diagnostic")
		d := &generationDriver{data: generationArchive(), faultJob: first.JobID, unknownDrain: mode == "unknown-drain"}
		if mode == "cleanup-failure" {
			d.cleanup = independent
		}
		if mode == "late-protocol" {
			d.late = independent
		}
		p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: d, Apply: f.core.ApplyGeneration, Prepare: func(c context.Context, a domain.ProviderAttempt) error {
			if a.JobID == first.JobID {
				return preparation
			}
			return f.core.PrepareGeneration(c, a)
		}}
		Expect(p.ScheduleProvider(ctx, first.JobID)).To(Succeed())
		Eventually(func() string {
			j, e := f.store.Job(ctx, first.JobID)
			if e != nil {
				return e.Error()
			}
			return j.State
		}, 5*time.Second).Should(Equal("paused"))
		// The second Execute can start only after Poll collected the first phase.
		Eventually(func() int32 {
			Expect(p.PollProvider(ctx)).To(Succeed())
			Expect(p.ScheduleProvider(ctx, next.JobID)).To(Succeed())
			return d.calls.Load()
		}, 5*time.Second).Should(Equal(int32(2)))
		Eventually(func() string {
			j, e := f.store.Job(ctx, next.JobID)
			if e != nil {
				return e.Error()
			}
			return j.State
		}, 5*time.Second).Should(Equal("completed"))
		q := query.New(f.store, f.auth, f.store)
		Expect(q.ReadFile(ctx, f.token, version, "hello.html", false, func(_ query.ResolvedFile, r io.ReadSeeker) error {
			b, e := io.ReadAll(r)
			Expect(string(b)).To(ContainSubstring("Reader remains independent"))
			return e
		})).To(Succeed())
		review, e := q.ReviewGet(ctx, f.token, version)
		Expect(e).NotTo(HaveOccurred())
		Expect(review.Value.State).To(Equal("unreviewed"))
		stop := p.StopProviders()
		Expect(errors.Is(stop, preparation)).To(BeTrue(), mode)
		Expect(work.ProviderRestartDiagnostics(stop)).To(Equal(mode == "safe" || mode == "late-protocol"), mode)
		if mode == "cleanup-failure" || mode == "late-protocol" {
			Expect(errors.Is(stop, independent)).To(BeTrue())
		}
		Expect(errors.Is(p.StopProviders(), preparation)).To(BeTrue(), "first diagnostic survives final repeated Stop")
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			rows, e := tx.ProviderAttempts(first.JobID)
			if e != nil {
				return e
			}
			Expect(rows).To(HaveLen(1))
			Expect(rows[0].State).To(Equal("result_saved"))
			Expect(rows[0].ResultHash).NotTo(BeEmpty())
			return nil
		})).To(Succeed())
	}
})

var _ = It("GGEN08 phase Stop cancels new heavy preparation while the complete saved directory can continue without Execute", Label("unit"), func() {
	f := newFixture(GinkgoT())
	g := generationJob(f, "draft", nil, nil)
	entered := make(chan struct{})
	d := &generationDriver{data: generationArchive()}
	p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: d, Apply: f.core.ApplyGeneration, Prepare: func(c context.Context, _ domain.ProviderAttempt) error { close(entered); <-c.Done(); return c.Err() }}
	Expect(p.ScheduleProvider(ctx, g.JobID)).To(Succeed())
	Eventually(entered, 5*time.Second).Should(BeClosed())
	stopped := make(chan error, 1)
	go func() { stopped <- p.StopProviders() }()
	var stop error
	Eventually(stopped, 5*time.Second).Should(Receive(&stop))
	Expect(errors.Is(stop, context.Canceled)).To(BeTrue())
	j, e := f.store.Job(ctx, g.JobID)
	Expect(e).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("paused"))
	Expect(j.CancelRequested).To(BeFalse())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		_, e := tx.ResumeProviderJob(j.ID, j.AttemptGeneration, "continue")
		return e
	})).To(Succeed())
	p.Prepare = f.core.PrepareGeneration
	p.Driver = nil
	Expect(p.Process(ctx, g.JobID)).To(Succeed())
	Expect(d.calls.Load()).To(Equal(int32(1)))
	j, e = f.store.Job(ctx, g.JobID)
	Expect(e).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("completed"))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		draft, e := tx.Draft(g.DraftID)
		if e != nil {
			return e
		}
		Expect(draft.State).To(Equal("ready"))
		return nil
	})).To(Succeed())
})

var _ = It("GGEN09 explicit owner cancellation during preparation stays terminal and cannot apply its retained complete result", Label("unit"), func() {
	f := newFixture(GinkgoT())
	g := generationJob(f, "draft", nil, nil)
	entered := make(chan struct{})
	d := &generationDriver{data: generationArchive()}
	p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: d, Apply: f.core.ApplyGeneration, Prepare: func(c context.Context, _ domain.ProviderAttempt) error { close(entered); <-c.Done(); return c.Err() }}
	Expect(p.ScheduleProvider(ctx, g.JobID)).To(Succeed())
	Eventually(entered, 5*time.Second).Should(BeClosed())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { _, e := tx.CancelJob(g.JobID); return e })).To(Succeed())
	stopped := make(chan error, 1)
	go func() { stopped <- p.StopProviders() }()
	var stop error
	Eventually(stopped, 5*time.Second).Should(Receive(&stop))
	Expect(errors.Is(stop, context.Canceled)).To(BeTrue())
	j, e := f.store.Job(ctx, g.JobID)
	Expect(e).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("cancelled"))
	Expect(j.CancelRequested).To(BeTrue())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		rows, e := tx.ProviderAttempts(j.ID)
		if e != nil {
			return e
		}
		Expect(rows).To(HaveLen(1))
		Expect(rows[0].State).To(Equal("result_saved"))
		draft, e := tx.Draft(g.DraftID)
		if e != nil {
			return e
		}
		Expect(draft.State).To(Equal("preparing"))
		Expect(draft.ContentSetID).To(BeEmpty())
		_, e = tx.ResumeProviderJob(j.ID, j.AttemptGeneration, "continue")
		Expect(e).To(HaveOccurred())
		return nil
	})).To(Succeed())
})
