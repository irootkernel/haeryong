package importer_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"haeryong.local/haeryong/internal/application/render"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/scan"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

func c01Config(f *fixture, change func(map[string]any)) {
	GinkgoHelper()
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var value map[string]any
		if err = json.Unmarshal(cfg.Value, &value); err != nil {
			return err
		}
		change(value)
		cfg.Value, err = json.Marshal(value)
		if err != nil {
			return err
		}
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())
}
func c01Links(f *fixture, scanID string) (links []domain.GenerationLink) {
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		var err error
		links, err = tx.GenerationLinks(scanID, "", 256)
		return err
	})).To(Succeed())
	return
}
func c01CompleteScan(f *fixture, worker *scan.Worker, id string) {
	GinkgoHelper()
	for i := 0; i < 100; i++ {
		j, err := f.store.Job(ctx, id)
		Expect(err).NotTo(HaveOccurred())
		if j.State == "completed" {
			return
		}
		scanGenerationTurn(f, worker, id)
	}
	Fail("selected scan did not settle")
}
func c01Ready(f *fixture, mode, kind string) (domain.Finding, domain.GenerationLink, *generationDriver) {
	gen, worker, finding := findingGenerationFixture(f, mode, kind)
	if mode == "draft" {
		Expect(worker.Process(ctx, finding.JobID)).To(Succeed())
	} else {
		_, err := gen.Start(ctx, f.token, keyUUID(), selectedGeneration(f, finding))
		Expect(err).NotTo(HaveOccurred())
	}
	links := c01Links(f, finding.JobID)
	Expect(links).To(HaveLen(1))
	driver := &generationDriver{data: generationArchive()}
	provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(provider.Process(ctx, links[0].JobID)).To(Succeed())
	c01CompleteScan(f, worker, finding.JobID)
	return finding, links[0], driver
}

var _ = It("T806C01PUB01 settled automatic and explicit ready publication keeps exact base history and separate replay", Label("persistence"), func() {
	for _, mode := range []string{"disabled", "draft"} {
		for _, kind := range []string{"new_version_proposal", "new_document_proposal"} {
			f := newFixture(GinkgoT())
			finding, link, driver := c01Ready(f, mode, kind)
			before, err := f.core.Draft(ctx, f.token, link.DraftID)
			Expect(err).NotTo(HaveOccurred())
			actor, err := f.auth.Authenticate(ctx, f.token)
			Expect(err).NotTo(HaveOccurred())
			_, err = query.New(f.store, f.auth, nil).ReviewPut(ctx, f.token, keyUUID(), *finding.VersionID, "", true, []byte(`{"action":"complete","state":"reviewed"}`))
			Expect(err).NotTo(HaveOccurred())
			var review domain.Review
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				var e error
				review, e = tx.Review(actor.PrincipalID, *finding.VersionID)
				return e
			})).To(Succeed())
			key := keyUUID()
			published, err := f.core.PublishDraft(ctx, f.token, key, before.ID, before.ETag)
			Expect(err).NotTo(HaveOccurred())
			replay, err := f.core.PublishDraft(ctx, f.token, key, before.ID, before.ETag)
			Expect(err).NotTo(HaveOccurred())
			Expect(replay).To(Equal(published))
			after, err := f.core.Draft(ctx, f.token, before.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(after.State).To(Equal("published"))
			Expect(after.BaseVersionID).To(Equal(before.BaseVersionID))
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				now, e := tx.Review(actor.PrincipalID, *finding.VersionID)
				Expect(now).To(Equal(review))
				return e
			})).To(Succeed())
			_, err = f.core.PublishDraft(ctx, f.token, keyUUID(), before.ID, before.ETag)
			Expect(err).To(HaveOccurred())
			Expect(driver.calls.Load()).To(Equal(int32(1)))
		}
	}
})

func c01Invalidate(f *fixture, finding domain.Finding, change string) {
	GinkgoHelper()
	if change == "trash" || change == "purge" {
		lifecycleRaceChange(f, *finding.DocumentID, "trash")
		if change == "purge" {
			lifecycleRaceChange(f, *finding.DocumentID, "purge")
		}
		return
	}
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		if change == "permissions" {
			p, e := tx.Scope(f.project)
			if e != nil {
				return e
			}
			return tx.ApplyProjectConfiguration(f.project, "", "", true, p.Project.PermissionsRevision)
		}
		current, e := tx.Finding(finding.ID)
		if e != nil {
			return e
		}
		if change == "material" {
			old := current.Revision
			current.Evidence = json.RawMessage(`{"changed":true}`)
			current.Revision++
			return tx.ReviseFinding(current, old)
		}
		key, material, e := scan.DecisionIdentity(tx, current)
		if e != nil {
			return e
		}
		decision, _, e := tx.FindingDecision(key)
		if e != nil {
			return e
		}
		old := decision.Revision
		decision.Key = key
		decision.Material = material
		decision.Action = "reject"
		decision.Revision++
		return tx.SaveFindingDecision(decision, old)
	})).To(Succeed())
}

var _ = It("T806C01PUB02 origin Trash purge permission and owner material fence linked publication before and during metadata preparation", Label("persistence"), func() {
	for _, change := range []string{"trash", "purge", "permissions", "material", "owner"} {
		for _, during := range []bool{false, true} {
			f := newFixture(GinkgoT())
			finding, link, driver := c01Ready(f, "disabled", "new_document_proposal")
			before, err := f.core.Draft(ctx, f.token, link.DraftID)
			Expect(err).NotTo(HaveOccurred())
			// The normal sealed replacement supplies real metadata, so the preparation
			// barrier is outside the writer and before guarded parsing/final publication.
			operation := keyUUID()
			ref := draftMetadata(f, before.ID, operation, `{"schema_version":"1.0","document":{"title":"Current candidate"},"content":{"default_page":"new/only.html"},"pages":[{"page_path":"new/only.html"}]}`)
			_, err = f.core.ReplaceDraft(ctx, f.token, operation, before.ID, before.ETag, draftUpload(f, before.ID, nil, "retained replacement"), ref)
			Expect(err).NotTo(HaveOccurred())
			before, err = f.core.Draft(ctx, f.token, before.ID)
			Expect(err).NotTo(HaveOccurred())
			var expected domain.Draft
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; expected, e = tx.Draft(before.ID); return e })).To(Succeed())
			if during {
				barrier := &lifecycleRaceBytes{Bytes: f.store, entered: make(chan struct{}), release: make(chan struct{})}
				f.core.Bytes = barrier
				done := make(chan error, 1)
				go func() {
					defer GinkgoRecover()
					_, e := f.core.PublishDraft(ctx, f.token, keyUUID(), before.ID, before.ETag)
					done <- e
				}()
				var release sync.Once
				DeferCleanup(func() { release.Do(func() { close(barrier.release) }) })
				lifecycleAwaitBarrier(barrier.entered)
				c01Invalidate(f, finding, change)
				release.Do(func() { close(barrier.release) })
				Eventually(done, 10*time.Second).Should(Receive(&err))
			} else {
				c01Invalidate(f, finding, change)
				_, err = f.core.PublishDraft(ctx, f.token, keyUUID(), before.ID, before.ETag)
			}
			Expect(err).To(HaveOccurred(), change)
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				current, e := tx.Draft(before.ID)
				Expect(current).To(Equal(expected))
				_, published := tx.PublishedVersion(expected.ProposedVersionID)
				Expect(published).To(HaveOccurred())
				return e
			})).To(Succeed())
			Expect(driver.calls.Load()).To(Equal(int32(1)))
		}
	}
})

var _ = It("T806C01LIFE01 unobserved output or origin Trash Restore permanently ends old preview and file streams while fresh authorization succeeds", Label("persistence"), func() {
	for _, kind := range []string{"new_version_proposal", "new_document_proposal"} {
		f := newFixture(GinkgoT())
		finding, link, _ := c01Ready(f, "disabled", kind)
		draft, err := f.core.Draft(ctx, f.token, link.DraftID)
		Expect(err).NotTo(HaveOccurred())
		renderer, h := draftReadHTTP(f)
		delivery := draftReadOpen(h, f.token, draft, keyUUID())
		frame, cookie := draftReadFrame(renderer, delivery)
		// No protected read or renewal occurs between these normal lifecycle actions.
		lifecycleRaceChange(f, *finding.DocumentID, "trash")
		lifecycleRaceChange(f, *finding.DocumentID, "restore")
		Expect(draftReadAsset(frame, delivery, cookie).Code).NotTo(Equal(200))
		_, err = renderer.RenewDraftWithIngress(ctx, f.token, draft.ID, delivery.Session, render.Ingress{})
		Expect(err).To(HaveOccurred())
		closed, err := renderer.CloseDraft(ctx, f.token, draft.ID, delivery.Session)
		Expect(err).NotTo(HaveOccurred())
		Expect(closed.Status).To(Equal(204))
		fresh := draftReadOpen(h, f.token, draft, keyUUID())
		freshFrame, freshCookie := draftReadFrame(renderer, fresh)
		Expect(draftReadAsset(freshFrame, fresh, freshCookie).Code).To(Equal(200))
		Expect(f.core.ReadDraftFile(ctx, f.token, draft.ID, draft.Revision, "assets/app.js", func(_ importer.ResolvedDraftFile, r io.ReadSeeker) error {
			one := make([]byte, 1)
			_, e := r.Read(one)
			Expect(e).NotTo(HaveOccurred())
			lifecycleRaceChange(f, *finding.DocumentID, "trash")
			lifecycleRaceChange(f, *finding.DocumentID, "restore")
			n, e := r.Read(one)
			Expect(n).To(BeZero())
			Expect(e).To(HaveOccurred())
			return e
		})).To(HaveOccurred())
	}
})

var _ = It("T806C01BUDGET01 automatic attempt refusal preserves explicit owner Create without a second automatic allowance", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	gen, worker, finding := findingGenerationFixture(f, "draft", "new_version_proposal")
	c01Config(f, func(v map[string]any) { v["maintenance"].(map[string]any)["max_provider_attempts_per_run"] = 1 })
	Expect(worker.Process(ctx, finding.JobID)).To(Succeed())
	links := c01Links(f, finding.JobID)
	Expect(links).To(HaveLen(1))
	automatic := links[0]
	Expect(automatic.AdmissionKind).To(Equal("scan_policy"))
	driver := &generationDriver{data: generationArchive()}
	p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(p.Process(ctx, links[0].JobID)).To(Succeed())
	second := finding
	second.ID += "-second"
	second.Proposal = json.RawMessage(strings.ReplaceAll(string(second.Proposal), "missing connection", "second gap"))
	second.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { return tx.PutFinding(second) })).To(Succeed())
	for i := 0; i < 100; i++ {
		scanGenerationTurn(f, worker, finding.JobID)
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; second, e = tx.Finding(second.ID); return e })).To(Succeed())
		if second.Status == "blocked" {
			break
		}
	}
	Expect(second.Status).To(Equal("blocked"))
	Expect(second.Reason).To(Equal("provider_attempt_budget_exhausted"))
	Expect(c01Links(f, finding.JobID)).To(HaveLen(1))
	admitted, err := gen.Start(ctx, f.token, keyUUID(), selectedGeneration(f, second))
	Expect(err).NotTo(HaveOccurred())
	ownerJob := decoded(GinkgoT(), admitted)["job_id"]
	Expect(p.Process(ctx, ownerJob)).To(Succeed())
	Expect(driver.calls.Load()).To(Equal(int32(2)))
	links = c01Links(f, finding.JobID)
	Expect(links).To(HaveLen(2))
	Expect(links).To(ContainElement(automatic))
	var ownerLink domain.GenerationLink
	for _, link := range links {
		if link.JobID == ownerJob {
			ownerLink = link
		}
	}
	Expect(ownerLink.JobID).To(Equal(ownerJob))
	Expect(ownerLink.FindingID).To(Equal(second.ID))
	Expect(ownerLink.AdmissionKind).To(Equal("owner_selected"))
})

var _ = It("T806C01WORKFLOW01 exact captured workflow mutation and generation authority admits automatic output while absent or current narrowed action refuses", Label("persistence"), func() {
	for _, kind := range []string{"generation", "scan", "narrowed"} {
		f := newFixture(GinkgoT())
		var principal string
		_, worker, finding := findingGenerationFixture(f, "draft", "new_version_proposal", func(_, version string) string {
			c01Config(f, func(v map[string]any) {
				v["projects"].(map[string]any)[f.project].(map[string]any)["post_work_scan_enabled"] = true
			})
			token, e := sec.Secret()
			Expect(e).NotTo(HaveOccurred())
			workflow := kind
			if kind == "narrowed" {
				workflow = "generation"
			}
			response, e := f.auth.IssueWorkflowGrant(ctx, f.token, keyUUID(), auth.WorkflowGrantRequest{BindingID: keyUUID(), CredentialID: keyUUID(), TokenVerifier: sec.Verifier("workflow", token), Workflow: workflow, ProjectID: f.project, VersionIDs: []string{version}})
			Expect(e).NotTo(HaveOccurred())
			var grant auth.WorkflowGrant
			Expect(json.Unmarshal(response.Body, &grant)).To(Succeed())
			principal = grant.PrincipalID
			return token
		})
		if kind == "narrowed" {
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				p, e := tx.WorkflowPrincipal(principal)
				if e != nil {
					return e
				}
				p.Scope.Actions = []string{"scan.request", "version.read", "source.read", "project.read"}
				return tx.PutWorkflowPrincipal(p)
			})).To(Succeed())
		}
		Expect(worker.Process(ctx, finding.JobID)).To(Succeed())
		links := c01Links(f, finding.JobID)
		if kind != "generation" {
			Expect(links).To(BeEmpty())
			continue
		}
		Expect(links).To(HaveLen(1))
		driver := &generationDriver{data: generationArchive()}
		p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
		Expect(p.Process(ctx, links[0].JobID)).To(Succeed())
		draft, e := f.core.Draft(ctx, f.token, links[0].DraftID)
		Expect(e).NotTo(HaveOccurred())
		Expect(draft.State).To(Equal("ready"))
		Expect(driver.calls.Load()).To(Equal(int32(1)))
	}
})

var _ = It("T806C01RESUME01 real saved automatic child resumes atomically with queued parent across reopen without Execute and current policy narrowing rolls back", Label("persistence"), func() {
	for _, narrow := range []bool{false, true} {
		f := newFixture(GinkgoT())
		_, worker, finding := findingGenerationFixture(f, "draft", "new_version_proposal")
		Expect(worker.Process(ctx, finding.JobID)).To(Succeed())
		link := c01Links(f, finding.JobID)[0]
		driver := &generationDriver{data: generationArchive()}
		stopped := errors.New("controlled preparation interruption after real saved output")
		p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: func(context.Context, domain.ProviderAttempt) error { return stopped }, Apply: f.core.ApplyGeneration}
		_ = p.Process(ctx, link.JobID)
		parent, e := f.store.Job(ctx, finding.JobID)
		Expect(e).NotTo(HaveOccurred())
		Expect(parent.State).To(Equal("paused"))
		f.reopen(GinkgoT())
		if narrow {
			c01Config(f, func(v map[string]any) { v["maintenance"].(map[string]any)["content_generation"] = "propose" })
		}
		e = f.store.Write(ctx, func(tx app.WriteTx) error {
			j, e := tx.Job(finding.JobID)
			if e != nil {
				return e
			}
			_, e = tx.ResumeProviderJob(j.ID, j.AttemptGeneration, "continue")
			return e
		})
		if narrow {
			Expect(e).To(HaveOccurred())
			parent, e = f.store.Job(ctx, finding.JobID)
			Expect(e).NotTo(HaveOccurred())
			Expect(parent.State).To(Equal("paused"))
			Expect(driver.calls.Load()).To(Equal(int32(1)))
			continue
		}
		Expect(e).NotTo(HaveOccurred())
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			rows, e := tx.ProviderAttempts(link.JobID)
			if e != nil {
				return e
			}
			Expect(rows).To(HaveLen(1))
			Expect(rows[0].State).To(Equal("result_saved"))
			Expect(rows[0].ResultHash).NotTo(BeEmpty())
			Expect(app.GuardProviderContinuation(tx, rows[0])).To(Succeed())
			Expect(app.GuardProvider(tx, rows[0])).To(MatchError(domain.ErrStaleWorker))
			return nil
		})).To(Succeed())
		worker = scan.NewWorker(f.store, f.store)
		Expect(worker.Process(ctx, finding.JobID)).To(Succeed())
		p = &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
		Expect(p.Process(ctx, link.JobID)).To(Succeed())
		draft, e := f.core.Draft(ctx, f.token, link.DraftID)
		Expect(e).NotTo(HaveOccurred())
		Expect(draft.State).To(Equal("ready"))
		Expect(driver.calls.Load()).To(Equal(int32(1)))
		c01CompleteScan(f, worker, finding.JobID)
	}
})

var _ = It("T806C01RACE01 same and different-key selected admissions and successor publication serialize without duplicate lineage", Label("persistence"), func() {
	for _, same := range []bool{true, false} {
		f := newFixture(GinkgoT())
		gen, _, finding := findingGenerationFixture(f, "disabled", "new_version_proposal")
		input := selectedGeneration(f, finding)
		k := keyUUID()
		type result struct {
			response domain.Response
			err      error
		}
		results := make(chan result, 2)
		start := make(chan struct{})
		for i := 0; i < 2; i++ {
			key := k
			if !same && i == 1 {
				key = keyUUID()
			}
			go func(key string) {
				defer GinkgoRecover()
				<-start
				r, e := gen.Start(ctx, f.token, key, input)
				results <- result{r, e}
			}(key)
		}
		close(start)
		for i := 0; i < 2; i++ {
			Eventually(results, 10*time.Second).Should(Receive())
		}
		links := c01Links(f, finding.JobID)
		Expect(links).To(HaveLen(1))
		driver := &generationDriver{data: generationArchive()}
		p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
		Expect(p.Process(ctx, links[0].JobID)).To(Succeed())
		d, e := f.core.Draft(ctx, f.token, links[0].DraftID)
		Expect(e).NotTo(HaveOccurred())
		_, e = f.core.RejectDraft(ctx, f.token, keyUUID(), d.ID, d.ETag)
		Expect(e).NotTo(HaveOccurred())
		rejected, e := f.core.Draft(ctx, f.token, d.ID)
		Expect(e).NotTo(HaveOccurred())
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			cur, e := tx.Finding(finding.ID)
			input.FindingRevision = &cur.Revision
			return e
		})).To(Succeed())
		start = make(chan struct{})
		for i := 0; i < 2; i++ {
			go func() {
				defer GinkgoRecover()
				<-start
				r, e := gen.Retry(ctx, f.token, keyUUID(), d.ID, rejected.ETag, input)
				results <- result{r, e}
			}()
		}
		close(start)
		for i := 0; i < 2; i++ {
			Eventually(results, 10*time.Second).Should(Receive())
		}
		links = c01Links(f, finding.JobID)
		Expect(links).To(HaveLen(2))
		var successor domain.GenerationLink
		for _, l := range links {
			if l.PredecessorDraftID != nil {
				successor = l
			}
		}
		Expect(successor.PredecessorDraftID).To(Equal(&d.ID))
		Expect(p.Process(ctx, successor.JobID)).To(Succeed())
		next, e := f.core.Draft(ctx, f.token, successor.DraftID)
		Expect(e).NotTo(HaveOccurred())
		start = make(chan struct{})
		for i := 0; i < 2; i++ {
			go func() {
				defer GinkgoRecover()
				<-start
				r, e := f.core.PublishDraft(ctx, f.token, keyUUID(), next.ID, next.ETag)
				results <- result{r, e}
			}()
		}
		close(start)
		successes := 0
		for i := 0; i < 2; i++ {
			var r result
			Eventually(results, 10*time.Second).Should(Receive(&r))
			if r.err == nil {
				successes++
			}
		}
		Expect(successes).To(Equal(1))
		Expect(driver.calls.Load()).To(Equal(int32(2)))
	}
})

func c01HElapsed(f *fixture, scanID string, elapsed int64) {
	GinkgoHelper()
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		run, e := tx.ScanRun(scanID)
		if e != nil {
			return e
		}
		run.ElapsedMs = elapsed
		return tx.UpdateScanRun(run)
	})).To(Succeed())
}
func c01HSecondFinding(f *fixture, first domain.Finding) domain.Finding {
	GinkgoHelper()
	second := first
	second.ID += "-h-second"
	second.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	second.Proposal = json.RawMessage(strings.ReplaceAll(string(first.Proposal), "missing connection", "another bounded gap"))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		if e := tx.PutFinding(second); e != nil {
			return e
		}
		key, material, e := scan.DecisionIdentity(tx, second)
		if e != nil {
			return e
		}
		return tx.SaveFindingDecisionBasis(domain.FindingDecisionBasis{FindingID: second.ID, Key: key, Material: material})
	})).To(Succeed())
	return second
}
func c01HObserved(f *fixture, link domain.GenerationLink) (domain.Job, []domain.ProviderAttempt, domain.Draft) {
	GinkgoHelper()
	job, e := f.store.Job(ctx, link.JobID)
	Expect(e).NotTo(HaveOccurred())
	var attempts []domain.ProviderAttempt
	var draft domain.Draft
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		attempts, e = tx.ProviderAttempts(link.JobID)
		if e != nil {
			return e
		}
		draft, e = tx.Draft(link.DraftID)
		return e
	})).To(Succeed())
	return job, attempts, draft
}
func c01HPins(f *fixture, owner string) int {
	GinkgoHelper()
	db, e := sql.Open("sqlite", "file:"+f.dbPath+"?mode=ro")
	Expect(e).NotTo(HaveOccurred())
	defer db.Close()
	var n int
	Expect(db.QueryRow("SELECT count(*) FROM object_pins WHERE owner_id=?", owner).Scan(&n)).To(Succeed())
	return n
}

// Test-only Driver composition uses the normal synchronous send fence. No
// ready/failed/result/attempt row or product hook is supplied by this fixture.
type c01HDriver struct {
	*generationDriver
	entered, release, cancelled chan struct{}
	sent, cancels               atomic.Int32
	cancelOnce                  sync.Once
	unknown                     bool
}

func (d *c01HDriver) Execute(c context.Context, a domain.ProviderAttempt, in []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	fence := func() error {
		if !d.unknown && d.entered != nil {
			close(d.entered)
			select {
			case <-d.release:
			case <-c.Done():
				return c.Err()
			}
		}
		e := send()
		if e == nil {
			d.sent.Add(1)
		}
		return e
	}
	if !d.unknown {
		return d.generationDriver.Execute(c, a, in, fence, ack)
	}
	d.calls.Add(1)
	if e := fence(); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	if e := ack(work.ProviderProgress{RequestID: "h-unknown-request", SessionID: "h-unknown-session"}); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	close(d.entered)
	select {
	case <-d.release:
	case <-c.Done():
	}
	return work.ProviderOutcome{State: "outcome_unknown", Reason: "transport_unknown", LocalClosed: true, RequestID: "h-unknown-request", SessionID: "h-unknown-session"}, nil
}
func (d *c01HDriver) Cancel(context.Context, domain.ProviderAttempt) error {
	d.cancels.Add(1)
	if d.cancelled != nil {
		d.cancelOnce.Do(func() { close(d.cancelled) })
	}
	return nil
}

var _ = It("T806H01 automatic elapsed admission honors captured ceiling and current stricter project seconds without creating a child", Label("persistence"), func() {
	for _, narrow := range []bool{false, true} {
		f := newFixture(GinkgoT())
		gen, _, finding := findingGenerationFixture(f, "draft", "new_version_proposal", func(_, _ string) string {
			c01Config(f, func(v map[string]any) { v["maintenance"].(map[string]any)["max_run_seconds"] = 60 })
			return f.token
		})
		c01Config(f, func(v map[string]any) {
			v["maintenance"].(map[string]any)["max_run_seconds"] = 300
			if narrow {
				v["projects"].(map[string]any)[f.project].(map[string]any)["maintenance"] = map[string]any{"max_run_seconds": 15}
			}
		})
		elapsed := int64(61000)
		if narrow {
			elapsed = 20000
		}
		c01HElapsed(f, finding.JobID, elapsed)
		err := gen.StartScanDraft(ctx, finding.JobID, finding.ID)
		var run domain.ScanRun
		var count int
		var current domain.Finding
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			var e error
			run, e = tx.ScanRun(finding.JobID)
			if e != nil {
				return e
			}
			count, e = tx.ScanProviderAttemptCount(finding.JobID, "")
			if e != nil {
				return e
			}
			current, e = tx.Finding(finding.ID)
			return e
		})).To(Succeed())
		AddReportEntry("automatic-elapsed", map[string]any{"current_project_narrowed": narrow, "elapsed_ms": run.ElapsedMs, "captured_seconds": run.EffectivePolicy.MaxRunSeconds, "attempts": count, "links": len(c01Links(f, finding.JobID)), "error": fmt.Sprint(err)})
		Expect(errors.Is(err, domain.ErrDenied)).To(BeTrue())
		Expect(run.EffectivePolicy.MaxRunSeconds).To(Equal(60))
		Expect(count).To(BeZero())
		Expect(c01Links(f, finding.JobID)).To(BeEmpty())
		Expect(current.Status).To(Equal("proposed"))
	}
})

// This admitted maintenance input is only a queued no-attempt reservation, made
// through the existing validating application/storage constructor. It neither
// dispatches nor manufactures a semantic result.
func c01HMaintenanceReservation(f *fixture, finding domain.Finding, capturePending ...bool) string {
	GinkgoHelper()
	pending := len(capturePending) > 0 && capturePending[0]
	id := keyUUID()
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		parent, e := tx.Job(finding.JobID)
		if e != nil {
			return e
		}
		actor, e := f.auth.AuthenticateWrite(ctx, tx, f.token)
		if e != nil {
			return e
		}
		v, e := tx.PublishedVersion(*finding.VersionID)
		if e != nil {
			return e
		}
		o, e := tx.Object(v.ManifestSHA)
		if e != nil {
			return e
		}
		items, e := tx.JobItems(parent.ID, 0, 256)
		if e != nil {
			return e
		}
		var item domain.JobItem
		for _, candidate := range items {
			if candidate.VersionID == v.ID && candidate.Stage == "inspect" && candidate.State == "pending" && (!pending || candidate.UnitKind == "page") {
				item = candidate
				break
			}
		}
		if item.ItemID == "" {
			return domain.ErrNotFound
		}
		var pagePath *string
		if item.PagePath != "" {
			pagePath = &item.PagePath
		}
		target, _ := json.Marshal(map[string]string{"project_id": f.project})
		scope, _ := json.Marshal(domain.ProviderScope{PrincipalID: actor.PrincipalID, AuthEpoch: actor.AuthEpoch, CredentialScope: actor.Scope, ProviderID: "codex", Target: target, RequestSHA: strings.Repeat("b", 64), Invocation: &domain.ProviderInvocation{Prompt: "Controlled queued reservation only", Maintenance: &domain.MaintenanceInvocation{ScanJobID: parent.ID, ItemID: item.ItemID, UnitKind: item.UnitKind, ProjectID: f.project, DocumentID: *finding.DocumentID, VersionID: v.ID, PagePath: pagePath, SourceMode: "pinned", Explanations: []domain.MaintenanceExplanation{{Role: "focal", ProjectID: f.project, DocumentID: *finding.DocumentID, VersionID: v.ID, ObjectHash: o.Hash, Size: o.Size}}}}})
		return tx.CreateMaintenanceJob(domain.Job{ID: id, Kind: "maintenance", ParentID: parent.ID, Scope: scope, ConfigRevision: parent.ConfigRevision, Permissions: parent.Permissions}, domain.MaintenanceIntent{JobID: id, ScanJobID: parent.ID, ItemID: item.ItemID, ProjectID: f.project, DocumentID: *finding.DocumentID, VersionID: v.ID, UnitKind: item.UnitKind, PagePath: item.PagePath, AdmissionReady: !pending})
	})).To(Succeed())
	return id
}

var _ = It("T806H02 queued generation and maintenance reservations saturate automatic capacity then release under a current narrower concurrency ceiling", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	gen, worker, finding := findingGenerationFixture(f, "draft", "new_version_proposal", func(_, _ string) string {
		c01Config(f, func(v map[string]any) { v["maintenance"].(map[string]any)["max_concurrent_ai_jobs"] = 2 })
		return f.token
	})
	second := c01HSecondFinding(f, finding)
	Expect(gen.StartScanDraft(ctx, finding.JobID, finding.ID)).To(Succeed())
	first := c01Links(f, finding.JobID)
	Expect(first).To(HaveLen(1))
	maintenance := c01HMaintenanceReservation(f, finding)
	var reserved, attempts int
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		reserved, e = app.PendingScanGenerationAttempts(tx, finding.JobID)
		if e != nil {
			return e
		}
		attempts, e = tx.ScanProviderAttemptCount(finding.JobID, "")
		return e
	})).To(Succeed())
	Expect(reserved).To(Equal(1))
	Expect(attempts).To(BeZero())
	Expect(worker.Process(ctx, finding.JobID)).To(Succeed())
	Expect(c01Links(f, finding.JobID)).To(HaveLen(1))
	waiting, e := f.store.Job(ctx, finding.JobID)
	Expect(e).NotTo(HaveOccurred())
	Expect(waiting.State).To(Equal("running"))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		run, e := tx.ScanRun(finding.JobID)
		Expect(run.Stage).NotTo(Equal("complete"))
		pending, e2 := tx.Finding(second.ID)
		Expect(pending.Status).To(Equal("proposed"))
		return errors.Join(e, e2)
	})).To(Succeed())
	c01Config(f, func(v map[string]any) {
		v["projects"].(map[string]any)[f.project].(map[string]any)["maintenance"] = map[string]any{"max_concurrent_ai_jobs": 1}
	})
	_, err := f.auth.CancelJob(ctx, f.token, maintenance, keyUUID())
	Expect(err).NotTo(HaveOccurred())
	Expect(worker.Process(ctx, finding.JobID)).To(Succeed())
	Expect(c01Links(f, finding.JobID)).To(HaveLen(1))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		v, e := tx.Finding(second.ID)
		Expect(v.Status).To(Equal("proposed"))
		return e
	})).To(Succeed())
	before, err := f.core.Draft(ctx, f.token, first[0].DraftID)
	Expect(err).NotTo(HaveOccurred())
	_, err = f.core.RejectDraft(ctx, f.token, keyUUID(), before.ID, before.ETag)
	Expect(err).NotTo(HaveOccurred())
	Expect(worker.Process(ctx, finding.JobID)).To(Succeed())
	links := c01Links(f, finding.JobID)
	Expect(links).To(HaveLen(2))
	var next domain.GenerationLink
	for _, l := range links {
		if l.FindingID == second.ID {
			next = l
		}
	}
	Expect(next.JobID).NotTo(BeEmpty())
	driver := &generationDriver{data: generationArchive()}
	p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(p.Process(ctx, next.JobID)).To(Succeed())
	job, actual, draft := c01HObserved(f, next)
	AddReportEntry("automatic-capacity-release", map[string]any{"initial_reservation": reserved, "initial_attempts": attempts, "links_after_release": len(links), "child_state": job.State, "draft_state": draft.State, "actual_attempts": len(actual), "execute_calls": driver.calls.Load()})
	Expect(job.State).To(Equal("completed"))
	Expect(draft.State).To(Equal("ready"))
	Expect(actual).To(HaveLen(1))
	Expect(driver.calls.Load()).To(Equal(int32(1)))
})

// Reuse the existing blocked generation driver; the later maintenance turn
// deliberately returns a known provider failure, not a fabricated semantic result.
type c01SerialDriver struct {
	*c01HDriver
	maintenance      string
	maintenanceCalls atomic.Int32
}

func (d *c01SerialDriver) Execute(c context.Context, a domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	if a.JobID != d.maintenance {
		return d.c01HDriver.Execute(c, a, inputs, send, ack)
	}
	if e := send(); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	d.maintenanceCalls.Add(1)
	if e := ack(work.ProviderProgress{RequestID: "serial-maintenance", SessionID: "serial-maintenance"}); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	return work.ProviderOutcome{State: "failed", Reason: "provider_failed", LocalClosed: true}, nil
}

var _ = It("T806SAT01 draft saturation yields to unavailable maintenance settlement and preserves active-child progress and captured membership", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	_, worker, finding := findingGenerationFixture(f, "draft", "new_version_proposal", func(_, _ string) string {
		c01Config(f, func(v map[string]any) { v["maintenance"].(map[string]any)["max_concurrent_ai_jobs"] = 1 })
		return f.token
	})
	svc := scan.New(f.store, f.auth, f.store, nil)
	members, err := svc.JobMembers(ctx, f.token, finding.JobID, scan.MaintenancePageOptions{Limit: 50})
	Expect(err).NotTo(HaveOccurred())
	Expect(members.Items).To(HaveLen(1))
	worker.Identity = codex.SemanticRequestSHA
	// Reach the real structural-ready producer prerequisite without admitting F.
	c01Config(f, func(v map[string]any) { v["maintenance"].(map[string]any)["content_generation"] = "propose" })
	structuralReady := false
	readyPageID := ""
	for turn := 0; turn < 64; turn++ {
		scanGenerationTurn(f, worker, finding.JobID)
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			items, e := tx.JobItems(finding.JobID, 0, 256)
			for _, item := range items {
				var detail map[string]any
				_ = json.Unmarshal(item.Detail, &detail)
				if item.UnitKind == "page" && detail["structural_ready"] == true && item.State == "pending" {
					structuralReady, readyPageID = true, item.ItemID
				}
			}
			return e
		})).To(Succeed())
		if structuralReady {
			break
		}
	}
	Expect(structuralReady).To(BeTrue(), "M1 must be owned by a page that reached normal Stage2 readiness")
	Expect(c01Links(f, finding.JobID)).To(BeEmpty())
	c01Config(f, func(v map[string]any) { v["maintenance"].(map[string]any)["content_generation"] = "draft" })
	maintenance := c01HMaintenanceReservation(f, finding, true)
	driver := &generationDriver{data: generationArchive()}
	provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	DeferCleanup(func() { Expect(provider.StopProviders()).To(Succeed()) })
	// The ordinary missing-capture handler, rather than a fabricated terminal row.
	Expect(provider.Process(ctx, maintenance)).To(Succeed())
	m1, err := f.store.Job(ctx, maintenance)
	Expect(err).NotTo(HaveOccurred())
	Expect(m1.State).To(Equal("paused"))
	Expect(m1.Error).To(Equal("source_capture_unavailable"))
	var intent domain.MaintenanceIntent
	var itemCount int
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		intent, e = tx.MaintenanceIntent(maintenance)
		if e != nil {
			return e
		}
		Expect(intent.UnitKind).To(Equal("page"), "M1 belongs to a different captured item from the version-origin finding")
		Expect(intent.ItemID).To(Equal(readyPageID))
		item, e := tx.JobItem(finding.JobID, intent.ItemID)
		if e != nil {
			return e
		}
		var detail map[string]any
		Expect(json.Unmarshal(item.Detail, &detail)).To(Succeed())
		Expect(detail["structural_ready"]).To(Equal(true))
		items, e := tx.JobItems(finding.JobID, 0, 256)
		itemCount = len(items)
		pendingPages := 0
		for _, candidate := range items {
			if candidate.UnitKind == "page" && candidate.State == "pending" {
				pendingPages++
			}
		}
		Expect(pendingPages).To(Equal(1))
		return e
	})).To(Succeed())
	for turn := 0; turn < 64; turn++ {
		Expect(c01Links(f, finding.JobID)).To(BeEmpty(), "occupied capacity must still defer generation admission")
		scanGenerationTurn(f, worker, finding.JobID)
		m1, err = f.store.Job(ctx, maintenance)
		Expect(err).NotTo(HaveOccurred())
		Expect(driver.calls.Load()).To(BeZero())
		if m1.State == "cancelled" {
			break
		}
	}
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		items, e := tx.JobItems(finding.JobID, 0, 256)
		if e != nil {
			return e
		}
		rows := []map[string]any{}
		for _, item := range items {
			var detail map[string]any
			_ = json.Unmarshal(item.Detail, &detail)
			row := map[string]any{"id": item.ItemID, "kind": item.UnitKind, "state": item.State, "stage": item.Stage, "reason": item.Reason, "structural_ready": detail["structural_ready"], "repair_job_id": item.RepairJobID}
			if item.RepairJobID != "" {
				child, e := tx.Job(item.RepairJobID)
				if e != nil {
					return e
				}
				row["repair_kind"], row["repair_state"] = child.Kind, child.State
			}
			rows = append(rows, row)
		}
		root, e := tx.Job(finding.JobID)
		if e != nil {
			return e
		}
		AddReportEntry("SAT01-settlement-metadata", map[string]any{"root_state": root.State, "M1_state": m1.State, "M1_error": m1.Error, "M1_item": intent.ItemID, "items": rows})
		return nil
	})).To(Succeed())
	Expect(m1.State).To(Equal("cancelled"), "saturation must not starve the normal inspector that settles unavailable M1")
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		item, e := tx.JobItem(finding.JobID, intent.ItemID)
		Expect(item.State).To(Equal("completed"))
		Expect(string(item.Detail)).To(ContainSubstring("provider_unavailable"))
		return e
	})).To(Succeed())
	scanGenerationTurn(f, worker, finding.JobID)
	links := c01Links(f, finding.JobID)
	Expect(links).To(HaveLen(1))
	Expect(links[0].AdmissionKind).To(Equal("scan_policy"))
	Expect(links[0].FindingID).To(Equal(finding.ID))
	child, err := f.store.Job(ctx, links[0].JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(child.State).To(Equal("queued"))
	// Unlike maintenance-only cleanup, an admitted automatic child at limit1
	// retains its reservation until it runs; inspection resumes after settlement.
	var beforeItems []domain.JobItem
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		beforeItems, e = tx.JobItems(finding.JobID, 0, 256)
		Expect(beforeItems).To(HaveLen(itemCount))
		return e
	})).To(Succeed())
	scanGenerationTurn(f, worker, finding.JobID)
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		items, e := tx.JobItems(finding.JobID, 0, 256)
		Expect(items).To(Equal(beforeItems))
		return e
	})).To(Succeed())
	parent, err := f.store.Job(ctx, finding.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(parent.State).To(Equal("running"))
	progress, err := svc.MaintenanceReport(ctx, f.token, finding.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(progress.SnapshotBasis.Kind).NotTo(Equal("legacy_unmeasured"))
	Expect(progress.Current.Drafts).To(Equal(1))
	Expect(progress.Current.DraftsByState["preparing"]).To(Equal(1))
	Expect(progress.Current.ProviderAttempts).To(BeZero())
	Expect(provider.Process(ctx, child.ID)).To(Succeed())
	job, attempts, draft := c01HObserved(f, links[0])
	Expect(job.State).To(Equal("completed"))
	Expect(draft.State).To(Equal("ready"))
	Expect(attempts).To(HaveLen(1))
	Expect(driver.calls.Load()).To(Equal(int32(1)))
	for turn := 0; turn < 64; turn++ {
		scanGenerationTurn(f, worker, finding.JobID)
		parent, err = f.store.Job(ctx, finding.JobID)
		Expect(err).NotTo(HaveOccurred())
		if parent.State == "completed" {
			break
		}
	}
	Expect(parent.State).To(Equal("completed"))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		items, e := tx.JobItems(finding.JobID, 0, 256)
		Expect(items).To(HaveLen(itemCount))
		for _, item := range items {
			Expect(item.State).NotTo(BeElementOf("pending", "running"))
		}
		return e
	})).To(Succeed())
	final, err := svc.MaintenanceReport(ctx, f.token, finding.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(final.RunSnapshot.BudgetExhausted).To(BeFalse())
	Expect(final.Current.DraftsByState["ready"]).To(Equal(1))
	Expect(final.Current.AutomaticAttempts).To(Equal(1))
	afterMembers, err := svc.JobMembers(ctx, f.token, finding.JobID, scan.MaintenancePageOptions{Limit: 50})
	Expect(err).NotTo(HaveOccurred())
	Expect(afterMembers.Items).To(HaveLen(len(members.Items)))
	Expect(afterMembers.Items[0].Ordinal).To(Equal(members.Items[0].Ordinal))
	Expect(afterMembers.Items[0].VersionID).To(Equal(members.Items[0].VersionID))
	AddReportEntry("saturated-child-settlement", map[string]any{"M1": m1.State, "item_count": itemCount, "captured_members": len(afterMembers.Items), "automatic_job": job.State, "draft": draft.State, "parent": parent.State, "actual_attempts": len(attempts), "fake_Execute": driver.calls.Load(), "progress_snapshot": progress.SnapshotBasis.Kind, "terminal_snapshot": final.SnapshotBasis.Kind})
})

var _ = It("T806SAT02 saturated proposed draft yields to actual unknown maintenance and pauses the parent without admission or budget exhaustion", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	_, worker, finding := findingGenerationFixture(f, "draft", "new_version_proposal", func(_, _ string) string {
		c01Config(f, func(v map[string]any) { v["maintenance"].(map[string]any)["max_concurrent_ai_jobs"] = 1 })
		return f.token
	})
	svc := scan.New(f.store, f.auth, f.store, nil)
	members, err := svc.JobMembers(ctx, f.token, finding.JobID, scan.MaintenancePageOptions{Limit: 50})
	Expect(err).NotTo(HaveOccurred())
	Expect(members.Items).To(HaveLen(1))
	worker.Identity = codex.SemanticRequestSHA
	// Reach the real structural-ready producer prerequisite without admitting F.
	c01Config(f, func(v map[string]any) { v["maintenance"].(map[string]any)["content_generation"] = "propose" })
	structuralReady := false
	readyPageID := ""
	for turn := 0; turn < 64; turn++ {
		scanGenerationTurn(f, worker, finding.JobID)
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			items, e := tx.JobItems(finding.JobID, 0, 256)
			for _, item := range items {
				var detail map[string]any
				_ = json.Unmarshal(item.Detail, &detail)
				if item.UnitKind == "page" && detail["structural_ready"] == true && item.State == "pending" {
					structuralReady, readyPageID = true, item.ItemID
				}
			}
			return e
		})).To(Succeed())
		if structuralReady {
			break
		}
	}
	Expect(structuralReady).To(BeTrue(), "M1 must be owned by a page that reached normal Stage2 readiness")
	Expect(c01Links(f, finding.JobID)).To(BeEmpty())
	c01Config(f, func(v map[string]any) { v["maintenance"].(map[string]any)["content_generation"] = "draft" })
	maintenance := c01HMaintenanceReservation(f, finding, false)
	var intent domain.MaintenanceIntent
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		intent, e = tx.MaintenanceIntent(maintenance)
		Expect(intent.ItemID).To(Equal(readyPageID))
		Expect(intent.AdmissionReady).To(BeTrue())
		return e
	})).To(Succeed())
	release := make(chan struct{})
	close(release)
	driver := &c01HDriver{generationDriver: &generationDriver{data: generationArchive()}, unknown: true, entered: make(chan struct{}), release: release}
	provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver}
	DeferCleanup(func() { Expect(provider.StopProviders()).To(Succeed()) })
	Expect(provider.Process(ctx, maintenance)).To(Succeed())
	m1, err := f.store.Job(ctx, maintenance)
	Expect(err).NotTo(HaveOccurred())
	Expect(m1.State).To(Equal("paused"))
	Expect(m1.Error).NotTo(BeEmpty())
	var attempts []domain.ProviderAttempt
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		attempts, e = tx.ProviderAttempts(maintenance)
		return e
	})).To(Succeed())
	Expect(attempts).To(HaveLen(1))
	Expect(attempts[0].State).To(Equal("outcome_unknown"))
	Expect(attempts[0].MayHaveDispatched).To(BeTrue())
	autoStarts := 0
	admit := worker.AutoDraft
	worker.AutoDraft = func(c context.Context, run, id string) error {
		autoStarts++
		return admit(c, run, id)
	}
	var parent domain.Job
	for turn := 0; turn < 64; turn++ {
		scanGenerationTurn(f, worker, finding.JobID)
		parent, err = f.store.Job(ctx, finding.JobID)
		Expect(err).NotTo(HaveOccurred())
		if parent.State == "paused" {
			break
		}
	}
	Expect(parent.State).To(Equal("paused"))
	Expect(parent.Error).To(Equal(m1.Error))
	Expect(autoStarts).To(BeZero())
	Expect(c01Links(f, finding.JobID)).To(BeEmpty())
	Expect(driver.calls.Load()).To(Equal(int32(1)))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		current, e := tx.Finding(finding.ID)
		Expect(current.Status).To(Equal("proposed"))
		return e
	})).To(Succeed())
	report, err := svc.MaintenanceReport(ctx, f.token, finding.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(report.RunSnapshot.BudgetExhausted).To(BeFalse())
	Expect(report.Current.AutomaticAttempts).To(Equal(1))
	Expect(report.Current.Drafts).To(BeZero())
	after, err := svc.JobMembers(ctx, f.token, finding.JobID, scan.MaintenancePageOptions{Limit: 50})
	Expect(err).NotTo(HaveOccurred())
	Expect(after.Items).To(HaveLen(len(members.Items)))
	Expect(after.Items[0].VersionID).To(Equal(members.Items[0].VersionID))
	Expect(c01HPins(f, maintenance)).To(BeNumerically(">", 0))
	AddReportEntry("saturated-unknown-parent", map[string]any{"M1": m1.State, "attempt": attempts[0].State, "parent": parent.State, "parent_error": parent.Error, "fake_Execute": driver.calls.Load(), "new_generation_admissions": autoStarts, "members": len(after.Items)})
})

var _ = It("T806SAT03 one normal shared coordinator serializes automatic generation and queued maintenance through collection", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	gen, _, finding := findingGenerationFixture(f, "draft", "new_version_proposal", func(_, _ string) string {
		c01Config(f, func(v map[string]any) { v["maintenance"].(map[string]any)["max_concurrent_ai_jobs"] = 1 })
		return f.token
	})
	Expect(gen.StartScanDraft(ctx, finding.JobID, finding.ID)).To(Succeed())
	links := c01Links(f, finding.JobID)
	Expect(links).To(HaveLen(1))
	// Separate scan reservations keep each strict limit1 admission valid; the
	// single coordinator still owns one execution phase across both AI kinds.
	_, _, otherFinding := findingGenerationFixture(f, "draft", "new_version_proposal")
	maintenance := c01HMaintenanceReservation(f, otherFinding)
	gate := &c01HDriver{generationDriver: &generationDriver{data: generationArchive()}, entered: make(chan struct{}), release: make(chan struct{})}
	driver := &c01SerialDriver{c01HDriver: gate, maintenance: maintenance}
	provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	DeferCleanup(func() { Expect(provider.StopProviders()).To(Succeed()) })
	Expect(provider.ScheduleProvider(ctx, links[0].JobID)).To(Succeed())
	Eventually(gate.entered, 5*time.Second).Should(BeClosed())
	assertQueued := func() {
		GinkgoHelper()
		job, e := f.store.Job(ctx, maintenance)
		Expect(e).NotTo(HaveOccurred())
		Expect(job.State).To(Equal("queued"))
		Expect(driver.maintenanceCalls.Load()).To(BeZero())
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			attempts, e := tx.ProviderAttempts(maintenance)
			Expect(attempts).To(BeEmpty())
			return e
		})).To(Succeed())
	}
	Expect(provider.ScheduleProvider(ctx, maintenance)).To(Succeed())
	assertQueued()
	close(gate.release)
	Eventually(func() string {
		job, e := f.store.Job(ctx, links[0].JobID)
		Expect(e).NotTo(HaveOccurred())
		return job.State
	}, 10*time.Second).Should(Equal("completed"))
	// Even a returned turn owns the shared slot until the normal collection.
	Expect(provider.ScheduleProvider(ctx, maintenance)).To(Succeed())
	assertQueued()
	Eventually(func() int32 {
		Expect(provider.PollProvider(ctx)).To(Succeed())
		Expect(provider.ScheduleProvider(ctx, maintenance)).To(Succeed())
		return driver.maintenanceCalls.Load()
	}, 5*time.Second).Should(Equal(int32(1)))
	Eventually(func() string {
		Expect(provider.PollProvider(ctx)).To(Succeed())
		job, e := f.store.Job(ctx, maintenance)
		Expect(e).NotTo(HaveOccurred())
		return job.State
	}, 5*time.Second).Should(Equal("paused"))
	Expect(provider.PollProvider(ctx)).To(Succeed())
	Expect(gate.calls.Load()).To(Equal(int32(1)))
	Expect(driver.maintenanceCalls.Load()).To(Equal(int32(1)))
	_, attempts, draft := c01HObserved(f, links[0])
	Expect(attempts).To(HaveLen(1))
	Expect(draft.State).To(Equal("ready"))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		attempts, e := tx.ProviderAttempts(maintenance)
		Expect(attempts).To(HaveLen(1))
		return e
	})).To(Succeed())
	AddReportEntry("shared-provider-exclusivity", map[string]any{"generation_Execute": gate.calls.Load(), "maintenance_Execute": driver.maintenanceCalls.Load(), "queued_attempts_before_collection": 0, "generation_draft": draft.State, "maintenance_outcome": "known controlled provider failure"})
})

var _ = It("T806H03 admitted automatic children recheck content output and elapsed authority at send and saved-result application boundaries", Label("persistence"), func() {
	for _, phase := range []string{"send", "apply"} {
		for _, change := range []string{"content", "output", "elapsed"} {
			f := newFixture(GinkgoT())
			var principal string
			var actors []func(string, string) string
			if change == "output" {
				actors = append(actors, func(_, version string) string {
					c01Config(f, func(v map[string]any) {
						v["projects"].(map[string]any)[f.project].(map[string]any)["post_work_scan_enabled"] = true
					})
					token, e := sec.Secret()
					Expect(e).NotTo(HaveOccurred())
					r, e := f.auth.IssueWorkflowGrant(ctx, f.token, keyUUID(), auth.WorkflowGrantRequest{BindingID: keyUUID(), CredentialID: keyUUID(), TokenVerifier: sec.Verifier("workflow", token), Workflow: "generation", ProjectID: f.project, VersionIDs: []string{version}})
					Expect(e).NotTo(HaveOccurred())
					var grant auth.WorkflowGrant
					Expect(json.Unmarshal(r.Body, &grant)).To(Succeed())
					principal = grant.PrincipalID
					return token
				})
			}
			gen, _, finding := findingGenerationFixture(f, "draft", "new_version_proposal", actors...)
			Expect(gen.StartScanDraft(ctx, finding.JobID, finding.ID)).To(Succeed())
			links := c01Links(f, finding.JobID)
			Expect(links).To(HaveLen(1))
			link := links[0]
			_, _, before := c01HObserved(f, link)
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			DeferCleanup(func() { once.Do(func() { close(release) }) })
			driver := &c01HDriver{generationDriver: &generationDriver{data: generationArchive()}}
			p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
			if phase == "send" {
				driver.entered, driver.release = entered, release
			} else {
				p.Prepare = func(c context.Context, a domain.ProviderAttempt) error {
					if e := f.core.PrepareGeneration(c, a); e != nil {
						return e
					}
					close(entered)
					select {
					case <-release:
						return nil
					case <-c.Done():
						return c.Err()
					}
				}
			}
			done := make(chan error, 1)
			finished := false
			go func() { done <- p.Process(ctx, link.JobID) }()
			DeferCleanup(func() {
				once.Do(func() { close(release) })
				if !finished {
					select {
					case <-done:
					case <-time.After(8 * time.Second):
						Fail("controlled Process did not drain")
					}
				}
				Expect(p.StopProviders()).To(Succeed())
			})
			Eventually(entered, 8*time.Second).Should(BeClosed())
			switch change {
			case "content":
				c01Config(f, func(v map[string]any) { v["maintenance"].(map[string]any)["content_generation"] = "propose" })
			case "output":
				Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
					v, e := tx.WorkflowPrincipal(principal)
					if e != nil {
						return e
					}
					v.Scope.ProjectIDs = nil
					return tx.PutWorkflowPrincipal(v)
				})).To(Succeed())
			case "elapsed":
				c01HElapsed(f, finding.JobID, 20000)
				c01Config(f, func(v map[string]any) {
					v["projects"].(map[string]any)[f.project].(map[string]any)["maintenance"] = map[string]any{"max_run_seconds": 15}
				})
			}
			once.Do(func() { close(release) })
			var processErr error
			Eventually(done, 8*time.Second).Should(Receive(&processErr))
			finished = true
			job, attempts, draft := c01HObserved(f, link)
			AddReportEntry("automatic-boundary:"+phase+":"+change, map[string]any{"job_state": job.State, "attempt_states": c01HStates(attempts), "draft_state": draft.State, "send_count": driver.sent.Load(), "process_error": fmt.Sprint(processErr)})
			Expect(processErr).NotTo(HaveOccurred())
			Expect(job.State).To(Equal("paused"))
			Expect(draft).To(Equal(before))
			Expect(attempts).To(HaveLen(1))
			if phase == "send" {
				Expect(driver.sent.Load()).To(BeZero())
				Expect(attempts[0].MayHaveDispatched).To(BeFalse())
				Expect(attempts[0].ResultHash).To(BeEmpty())
			} else {
				Expect(driver.sent.Load()).To(Equal(int32(1)))
				Expect(attempts[0].State).To(Equal("result_saved"))
				Expect(attempts[0].ResultHash).NotTo(BeEmpty())
				Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
					g, e := tx.GenerationIntent(link.JobID)
					Expect(g.PreparedVersion).NotTo(BeNil())
					return e
				})).To(Succeed())
			}
			// Paused work is not a new dispatcher admission; no implicit resume.
			Expect(p.Process(ctx, link.JobID)).To(MatchError(domain.ErrTransition))
			Expect(driver.calls.Load()).To(Equal(int32(1)))
		}
	}
})

var _ = It("T806H04 normal parent Cancel drains definite saved work and preserves actual unknown automatic child pins without repeat or late application", Label("persistence"), func() {
	for _, unknown := range []bool{false, true} {
		f := newFixture(GinkgoT())
		gen, worker, finding := findingGenerationFixture(f, "draft", "new_version_proposal")
		Expect(gen.StartScanDraft(ctx, finding.JobID, finding.ID)).To(Succeed())
		links := c01Links(f, finding.JobID)
		Expect(links).To(HaveLen(1))
		link := links[0]
		_, _, before := c01HObserved(f, link)
		Expect(c01HPins(f, finding.JobID)).To(BeNumerically(">", 0))
		entered, release, cancelled := make(chan struct{}), make(chan struct{}), make(chan struct{})
		var once sync.Once
		driver := &c01HDriver{generationDriver: &generationDriver{data: generationArchive()}, unknown: unknown, cancelled: cancelled}
		p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
		if unknown {
			driver.entered, driver.release = entered, release
		} else {
			p.Prepare = func(c context.Context, a domain.ProviderAttempt) error {
				if e := f.core.PrepareGeneration(c, a); e != nil {
					return e
				}
				close(entered)
				select {
				case <-release:
					return nil
				case <-c.Done():
					return c.Err()
				}
			}
		}
		done := make(chan error, 1)
		finished := false
		go func() { done <- p.Process(ctx, link.JobID) }()
		DeferCleanup(func() {
			once.Do(func() { close(release) })
			if !finished {
				select {
				case <-done:
				case <-time.After(8 * time.Second):
					Fail("controlled Process did not drain")
				}
			}
			Expect(p.StopProviders()).To(Succeed())
		})
		Eventually(entered, 8*time.Second).Should(BeClosed())
		_, err := f.auth.CancelJob(ctx, f.token, finding.JobID, keyUUID())
		Expect(err).NotTo(HaveOccurred())
		if unknown {
			Eventually(cancelled, 8*time.Second).Should(BeClosed())
		}
		once.Do(func() { close(release) })
		var processErr error
		Eventually(done, 8*time.Second).Should(Receive(&processErr))
		finished = true
		// The normal dispatcher gives the parent its own settlement turn after
		// the owned child phase drains. A cancel receipt can remain cancelling.
		Expect(worker.Process(ctx, finding.JobID)).To(Succeed())
		child, attempts, draft := c01HObserved(f, link)
		parent, err := f.store.Job(ctx, finding.JobID)
		Expect(err).NotTo(HaveOccurred())
		pins := c01HPins(f, finding.JobID)
		AddReportEntry("automatic-parent-cancel", map[string]any{"unknown": unknown, "parent": parent.State, "child": child.State, "attempt_states": c01HStates(attempts), "parent_pins": pins, "execute_calls": driver.calls.Load(), "process_error": fmt.Sprint(processErr)})
		Expect(processErr).NotTo(HaveOccurred())
		Expect(parent.CancelRequested).To(BeTrue())
		Expect(child.CancelRequested).To(BeTrue())
		Expect(attempts).To(HaveLen(1))
		Expect(draft).To(Equal(before))
		if unknown {
			Expect(parent.State).To(Equal("paused"))
			Expect(parent.Error).To(Equal("outcome_unknown"))
			Expect(child.State).To(Equal("paused"))
			Expect(attempts[0].State).To(Equal("outcome_unknown"))
			Expect(pins).To(BeNumerically(">", 0))
			Expect(p.Process(ctx, link.JobID)).To(Succeed())
			Expect(worker.Process(ctx, finding.JobID)).To(Succeed())
		} else {
			Expect(parent.State).To(Equal("cancelled"))
			Expect(child.State).To(Equal("cancelled"))
			Expect(attempts[0].State).To(Equal("result_saved"))
			Expect(attempts[0].ResultHash).NotTo(BeEmpty())
			Expect(pins).To(BeZero())
		}
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			Expect(f.core.ApplyGeneration(tx, attempts[0])).To(MatchError(domain.ErrStaleWorker))
			return nil
		})).To(Succeed())
		_, _, after := c01HObserved(f, link)
		Expect(after).To(Equal(before))
		Expect(driver.calls.Load()).To(Equal(int32(1)))
	}
})

func c01HStates(attempts []domain.ProviderAttempt) []string {
	out := []string{}
	for _, a := range attempts {
		out = append(out, a.State+":"+a.Reason)
	}
	return out
}

// Block one ordinary generation turn so the real dispatcher visits the target
// parent while its automatic generation is still queued, before preparation.
type c01DispatcherGateDriver struct {
	*generationDriver
	blockedJob       string
	entered, release chan struct{}
}

func (d *c01DispatcherGateDriver) Execute(c context.Context, a domain.ProviderAttempt, in []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	if a.JobID != d.blockedJob {
		return d.generationDriver.Execute(c, a, in, send, ack)
	}
	return d.generationDriver.Execute(c, a, in, func() error {
		close(d.entered)
		select {
		case <-d.release:
		case <-c.Done():
			return c.Err()
		}
		return send()
	}, ack)
}

type c01ObservedScanProcessor struct {
	worker *scan.Worker
	target string
	turns  atomic.Int32
}

func (p *c01ObservedScanProcessor) Process(c context.Context, id string) error {
	err := p.worker.Process(c, id)
	if id == p.target {
		p.turns.Add(1)
	}
	return err
}

var _ = It("T806SAT04 normal dispatcher defers same-scan inspection behind a saturated queued automatic generation without spurious owner resume", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	gen, worker, finding := findingGenerationFixture(f, "draft", "new_version_proposal", func(_, _ string) string {
		c01Config(f, func(v map[string]any) { v["maintenance"].(map[string]any)["max_concurrent_ai_jobs"] = 1 })
		return f.token
	})
	worker.Identity = codex.SemanticRequestSHA
	c01Config(f, func(v map[string]any) { v["maintenance"].(map[string]any)["content_generation"] = "propose" })
	ready := false
	for turn := 0; turn < 64; turn++ {
		scanGenerationTurn(f, worker, finding.JobID)
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			items, e := tx.JobItems(finding.JobID, 0, 256)
			for _, item := range items {
				var detail map[string]any
				_ = json.Unmarshal(item.Detail, &detail)
				if item.UnitKind == "page" && item.State == "pending" && detail["structural_ready"] == true {
					ready = true
				}
			}
			return e
		})).To(Succeed())
		if ready {
			break
		}
	}
	Expect(ready).To(BeTrue())
	c01Config(f, func(v map[string]any) { v["maintenance"].(map[string]any)["content_generation"] = "draft" })
	Expect(gen.StartScanDraft(ctx, finding.JobID, finding.ID)).To(Succeed())
	target := c01Links(f, finding.JobID)[0]
	otherGen, _, other := findingGenerationFixture(f, "draft", "new_version_proposal")
	Expect(otherGen.StartScanDraft(ctx, other.JobID, other.ID)).To(Succeed())
	blocker := c01Links(f, other.JobID)[0]
	gate := &c01DispatcherGateDriver{generationDriver: &generationDriver{data: generationArchive()}, blockedJob: blocker.JobID, entered: make(chan struct{}), release: make(chan struct{})}
	provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: gate, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	var release sync.Once
	releaseBlocker := func() { release.Do(func() { close(gate.release) }) }
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	started, joined := false, false
	DeferCleanup(func() {
		cancel()
		releaseBlocker()
		if started && !joined {
			select {
			case err := <-done:
				Expect(err).NotTo(HaveOccurred())
			case <-time.After(8 * time.Second):
				Fail("normal dispatcher failed to drain")
			}
		} else if !started {
			Expect(provider.StopProviders()).To(Succeed())
		}
	})
	Expect(provider.ScheduleProvider(runCtx, blocker.JobID)).To(Succeed())
	Eventually(gate.entered, 5*time.Second).Should(BeClosed())
	observed := &c01ObservedScanProcessor{worker: worker, target: finding.JobID}
	dispatcher := work.Dispatcher{Store: f.store, Derived: work.NewMaintenance(f.store, f.store), Provider: provider, Scans: observed}
	started = true
	go func() { defer GinkgoRecover(); done <- dispatcher.Run(runCtx) }()
	var maintenance []domain.Job
	readTargetChildren := func() {
		GinkgoHelper()
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			jobs, e := app.ScanProviderChildren(tx, finding.JobID)
			maintenance = nil
			for _, child := range jobs {
				if child.Kind == "maintenance" {
					maintenance = append(maintenance, child)
				}
			}
			return e
		})).To(Succeed())
	}
	Eventually(func() bool {
		readTargetChildren()
		return len(maintenance) > 0 || observed.turns.Load() >= 64
	}, 15*time.Second).Should(BeTrue())
	queued, e := f.store.Job(ctx, target.JobID)
	Expect(e).NotTo(HaveOccurred())
	AddReportEntry("same-scan-before-generation-prepare", map[string]any{"target_generation": queued.State, "target_error": queued.Error, "parent_turns": observed.turns.Load(), "maintenance_children": len(maintenance), "blocker_Execute": gate.calls.Load()})
	Expect(len(maintenance)).To(BeZero(), "queued automatic generation at limit1 must not acquire a competing same-scan maintenance child")
	Expect(queued.State).To(Equal("queued"))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		attempts, e := tx.ProviderAttempts(target.JobID)
		Expect(attempts).To(BeEmpty())
		current, e2 := tx.Finding(finding.ID)
		Expect(current.Status).To(Equal("applied"), "exercise the no-proposed-candidate exit too")
		return errors.Join(e, e2)
	})).To(Succeed())
	releaseBlocker()
	Eventually(func() string {
		job, e := f.store.Job(ctx, target.JobID)
		Expect(e).NotTo(HaveOccurred())
		return job.State
	}, 15*time.Second).Should(Equal("completed"))
	job, attempts, draft := c01HObserved(f, target)
	Expect(attempts).To(HaveLen(1))
	Expect(draft.State).To(Equal("ready"))
	parent, e := f.store.Job(ctx, finding.JobID)
	Expect(e).NotTo(HaveOccurred())
	Expect(parent.State).NotTo(Equal("paused"))
	Expect(parent.Error).NotTo(Equal("child_requires_owner_resume"))
	Expect(job.Error).NotTo(Equal("authority_reconciliation_required"))
	cancel()
	select {
	case e := <-done:
		Expect(e).NotTo(HaveOccurred())
		joined = true
	case <-time.After(8 * time.Second):
		Fail("normal dispatcher failed to join")
	}
	Expect(gate.calls.Load()).To(Equal(int32(2)))
	AddReportEntry("same-scan-dispatcher-release", map[string]any{"generation": job.State, "draft": draft.State, "target_attempts": len(attempts), "all_generation_Execute": gate.calls.Load(), "parent": parent.State, "dispatcher_joined": joined})
})

var _ = It("T00903 DOWN03 scheduled generation reservations send once after a durable two-to-one attempt downshift", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	gen, worker, finding := findingGenerationFixture(f, "draft", "new_version_proposal", func(_, _ string) string {
		c01Config(f, func(v map[string]any) {
			settings := v["maintenance"].(map[string]any)
			settings["max_concurrent_ai_jobs"] = 2
			settings["max_provider_attempts_per_run"] = 2
		})
		return f.token
	})
	second := c01HSecondFinding(f, finding)
	Expect(gen.StartScanDraft(ctx, finding.JobID, finding.ID)).To(Succeed())
	Expect(gen.StartScanDraft(ctx, finding.JobID, second.ID)).To(Succeed())
	links := c01Links(f, finding.JobID)
	Expect(links).To(HaveLen(2))
	selected, excess := links[0], links[1]
	if selected.JobID > excess.JobID {
		selected, excess = excess, selected
	}
	c01Config(f, func(v map[string]any) {
		v["maintenance"].(map[string]any)["max_provider_attempts_per_run"] = 1
	})

	driver := &generationDriver{data: generationArchive()}
	provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(provider.Process(ctx, excess.JobID)).To(Succeed())
	excessJob, excessAttempts, _ := c01HObserved(f, excess)
	Expect(excessJob.State).To(Equal("queued"))
	Expect(excessAttempts).To(BeEmpty())
	Expect(driver.calls.Load()).To(BeZero())

	Expect(provider.Process(ctx, selected.JobID)).To(Succeed())
	selectedJob, selectedAttempts, _ := c01HObserved(f, selected)
	Expect(selectedJob.State).To(Equal("completed"))
	Expect(selectedAttempts).To(HaveLen(1))
	Expect(selectedAttempts[0].MayHaveDispatched).To(BeTrue())

	Expect(provider.Process(ctx, excess.JobID)).To(Succeed())
	excessJob, excessAttempts, _ = c01HObserved(f, excess)
	Expect(excessJob.State).To(Equal("paused"))
	Expect(excessJob.Error).To(Equal("provider_attempt_budget_exhausted"))
	Expect(excessAttempts).To(BeEmpty())
	Expect(driver.calls.Load()).To(Equal(int32(1)))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		count, e := tx.ScanProviderAttemptCount(finding.JobID, "")
		Expect(count).To(Equal(1))
		return e
	})).To(Succeed())

	Expect(worker.Process(ctx, finding.JobID)).To(Succeed())
	parent, err := f.store.Job(ctx, finding.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(parent.State).NotTo(Equal("paused"), "local attempt exhaustion requires no authority decision")
	excessJob, excessAttempts, _ = c01HObserved(f, excess)
	Expect(excessJob.State).To(Equal("cancelled"))
	Expect(excessAttempts).To(BeEmpty())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		run, err := tx.ScanRun(finding.JobID)
		if err != nil {
			return err
		}
		Expect(run.Report.BudgetExhausted).To(BeTrue())
		Expect(run.Report.Semantic.Complete).To(BeFalse())
		Expect(run.Report.Semantic.Reason).To(Equal("provider_attempt_budget_exhausted"))
		return nil
	})).To(Succeed())
})

type c01AttemptBudgetBarrierDriver struct {
	*generationDriver
	entered chan string
	release map[string]chan struct{}
	sent    atomic.Int32
}

func (d *c01AttemptBudgetBarrierDriver) Execute(ctx context.Context, attempt domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, progress func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	d.entered <- attempt.JobID
	select {
	case <-ctx.Done():
		return work.ProviderOutcome{LocalClosed: true}, ctx.Err()
	case <-d.release[attempt.JobID]:
	}
	var denied error
	out, err := d.generationDriver.Execute(ctx, attempt, inputs, func() error {
		denied = send()
		if denied == nil {
			d.sent.Add(1)
		}
		return denied
	}, progress)
	if denied != nil {
		// Match the pinned Codex adapter's actual pre-send refusal shape.
		return work.ProviderOutcome{LocalClosed: true, Reason: "dispatch_not_authorized"}, nil
	}
	return out, err
}

var _ = It("T00903 DOWN04 completes one already-prepared durable send after the attempt cap drops", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	gen, worker, finding := findingGenerationFixture(f, "draft", "new_version_proposal", func(_, _ string) string {
		c01Config(f, func(v map[string]any) {
			settings := v["maintenance"].(map[string]any)
			settings["max_concurrent_ai_jobs"] = 2
			settings["max_provider_attempts_per_run"] = 2
		})
		return f.token
	})
	second := c01HSecondFinding(f, finding)
	Expect(gen.StartScanDraft(ctx, finding.JobID, finding.ID)).To(Succeed())
	Expect(gen.StartScanDraft(ctx, finding.JobID, second.ID)).To(Succeed())
	links := c01Links(f, finding.JobID)
	Expect(links).To(HaveLen(2))
	selected, excess := links[0], links[1]
	if selected.JobID > excess.JobID {
		selected, excess = excess, selected
	}

	driver := &c01AttemptBudgetBarrierDriver{
		generationDriver: &generationDriver{data: generationArchive()},
		entered:          make(chan string, 2),
		release:          map[string]chan struct{}{selected.JobID: make(chan struct{}), excess.JobID: make(chan struct{})},
	}
	provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	workCtx, cancel := context.WithCancel(ctx)
	DeferCleanup(func() {
		cancel()
		Expect(provider.StopProviders()).To(Succeed())
	})
	Expect(provider.ScheduleProvider(workCtx, selected.JobID)).To(Succeed())
	Expect(provider.ScheduleProvider(workCtx, excess.JobID)).To(Succeed())
	eventualJobs := map[string]bool{}
	for range 2 {
		var id string
		Eventually(driver.entered, 3*time.Second).Should(Receive(&id))
		eventualJobs[id] = true
	}
	Expect(eventualJobs).To(Equal(map[string]bool{selected.JobID: true, excess.JobID: true}))
	for _, link := range links {
		j, attempts, _ := c01HObserved(f, link)
		Expect(j.State).To(Equal("running"))
		Expect(attempts).To(HaveLen(1))
		Expect(attempts[0].State).To(Equal("prepared"))
		Expect(attempts[0].MayHaveDispatched).To(BeFalse())
	}
	c01Config(f, func(v map[string]any) {
		v["maintenance"].(map[string]any)["max_provider_attempts_per_run"] = 1
	})

	close(driver.release[excess.JobID])
	Eventually(func() string {
		Expect(provider.PollProvider(workCtx)).To(Succeed())
		j, _ := f.store.Job(ctx, excess.JobID)
		return j.State
	}, 4*time.Second).Should(Equal("queued"))
	_, excessAttempts, _ := c01HObserved(f, excess)
	Expect(excessAttempts).To(HaveLen(1))
	Expect(excessAttempts[0].State).To(Equal("cancelled"))
	Expect(excessAttempts[0].Reason).To(Equal("cancel_before_dispatch"))
	Expect(excessAttempts[0].MayHaveDispatched).To(BeFalse())
	Expect(driver.sent.Load()).To(BeZero())

	close(driver.release[selected.JobID])
	Eventually(func() string {
		Expect(provider.PollProvider(workCtx)).To(Succeed())
		j, _ := f.store.Job(ctx, selected.JobID)
		return j.State
	}, 4*time.Second).Should(Equal("completed"))
	Eventually(func() string {
		Expect(provider.PollProvider(workCtx)).To(Succeed())
		Expect(provider.ScheduleProvider(workCtx, excess.JobID)).To(Succeed())
		j, _ := f.store.Job(ctx, excess.JobID)
		return j.State
	}, 4*time.Second).Should(Equal("paused"))
	j, attempts, _ := c01HObserved(f, excess)
	Expect(j.Error).To(Equal("provider_attempt_budget_exhausted"))
	Expect(attempts).To(HaveLen(1))
	Expect(attempts[0].MayHaveDispatched).To(BeFalse())
	Expect(driver.calls.Load()).To(Equal(int32(2)))
	Expect(driver.sent.Load()).To(Equal(int32(1)))

	Expect(worker.Process(ctx, finding.JobID)).To(Succeed())
	parent, err := f.store.Job(ctx, finding.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(parent.State).NotTo(Equal("paused"))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		count, err := tx.ScanProviderAttemptCount(finding.JobID, "")
		Expect(count).To(Equal(1))
		return err
	})).To(Succeed())
})

var _ = It("T00903 DOWN05 a sibling project's current stricter policy fences an already-prepared single-project automatic child", Label("persistence"), func() {
	for _, restriction := range []string{"elapsed", "content_generation"} {
		f := newFixture(GinkgoT())
		childProject, sibling := f.project, keyUUID()
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.CreateProject(domain.Project{ID: sibling, Name: "Second captured scope"})
		})).To(Succeed())
		f.project = sibling
		f.imported(GinkgoT(), f.sealed(GinkgoT(), nil, "sibling explanation"), keyUUID())
		f.project = childProject
		gen, _, finding := findingGenerationFixtureWithRequest(f, "draft", "new_version_proposal", "", func(domain.ScanRequest) domain.ScanRequest {
			return domain.ScanRequest{Scope: "selected_projects", ProjectIDs: []string{childProject, sibling}, Depth: "full_scope"}
		})
		Expect(gen.StartScanDraft(ctx, finding.JobID, finding.ID)).To(Succeed())
		links := c01Links(f, finding.JobID)
		Expect(links).To(HaveLen(1))
		link := links[0]
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			run, err := tx.ScanRun(finding.JobID)
			if err != nil {
				return err
			}
			Expect(run.RequestedScope.ProjectIDs).To(ConsistOf(childProject, sibling))
			rows, err := tx.ScanCapturedVersions(finding.JobID, 0, 8)
			if err != nil {
				return err
			}
			projects := make([]string, 0, len(rows))
			for _, row := range rows {
				projects = append(projects, row.ProjectID)
			}
			Expect(projects).To(ConsistOf(childProject, sibling))
			job, err := tx.Job(link.JobID)
			if err != nil {
				return err
			}
			Expect(job.Permissions).NotTo(HaveKey(sibling), "the child actually captures only its own project")
			return nil
		})).To(Succeed())
		driver := &c01AttemptBudgetBarrierDriver{
			generationDriver: &generationDriver{data: generationArchive()},
			entered:          make(chan string, 1),
			release:          map[string]chan struct{}{link.JobID: make(chan struct{})},
		}
		provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
		workCtx, cancel := context.WithCancel(ctx)
		DeferCleanup(func() {
			cancel()
			Expect(provider.StopProviders()).To(Succeed())
		})
		Expect(provider.ScheduleProvider(workCtx, link.JobID)).To(Succeed())
		Eventually(driver.entered, 4*time.Second).Should(Receive(Equal(link.JobID)))
		preparedJob, attempts, _ := c01HObserved(f, link)
		Expect(preparedJob.State).To(Equal("running"))
		Expect(attempts).To(HaveLen(1))
		Expect(attempts[0].State).To(Equal("prepared"))
		Expect(attempts[0].MayHaveDispatched).To(BeFalse())

		c01Config(f, func(v map[string]any) {
			projects := v["projects"].(map[string]any)
			m := map[string]any{}
			if restriction == "elapsed" {
				m["max_run_seconds"] = 1
			} else {
				m["content_generation"] = "disabled"
			}
			projects[sibling] = map[string]any{"maintenance": m}
		})
		if restriction == "elapsed" {
			c01HElapsed(f, finding.JobID, 2_000)
		}
		close(driver.release[link.JobID])
		Eventually(func() string {
			Expect(provider.PollProvider(workCtx)).To(Succeed())
			job, _ := f.store.Job(ctx, link.JobID)
			return job.State
		}, 4*time.Second).Should(Equal("paused"), restriction)
		child, attempts, draft := c01HObserved(f, link)
		Expect(child.Error).To(Equal("dispatch_not_authorized"))
		Expect(attempts).To(HaveLen(1))
		Expect(attempts[0].MayHaveDispatched).To(BeFalse())
		Expect(driver.sent.Load()).To(BeZero())
		Expect(draft.State).NotTo(Equal("ready"))
		cancel()
		Expect(provider.StopProviders()).To(Succeed())
	}
})
