package importer_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	auth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/generation"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/render"
	"haeryong.local/haeryong/internal/application/scan"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

type automaticPromptCapture struct {
	*generationDriver
	f      *fixture
	prompt string
}

func (d *automaticPromptCapture) Execute(c context.Context, a domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	job, err := d.f.store.Job(c, a.JobID)
	Expect(err).NotTo(HaveOccurred())
	var scope domain.ProviderScope
	Expect(json.Unmarshal(job.Scope, &scope)).To(Succeed())
	Expect(scope.Invocation).NotTo(BeNil())
	Expect(scope.Invocation.PromptRef).NotTo(BeNil())
	var object domain.Object
	Expect(d.f.store.Write(c, func(tx app.WriteTx) error {
		var err error
		object, err = tx.Object(scope.Invocation.PromptRef.Hash)
		return err
	})).To(Succeed())
	Expect(d.f.store.Read(c, object, domain.Pin{Kind: "read", OwnerID: a.ID}, func(reader io.ReadSeeker) error {
		body, err := io.ReadAll(reader)
		d.prompt = string(body)
		return err
	})).To(Succeed())
	return d.generationDriver.Execute(c, a, inputs, send, ack)
}

func c01Links(f *fixture, scanJobID string) []domain.GenerationLink {
	var links []domain.GenerationLink
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		var err error
		links, err = tx.GenerationLinks(scanJobID, "", 256)
		return err
	})).To(Succeed())
	return links
}

func c01Config(f *fixture, mutate func(map[string]any)) {
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var value map[string]any
		if err = json.Unmarshal(cfg.Value, &value); err != nil {
			return err
		}
		mutate(value)
		cfg.Value, err = json.Marshal(value)
		if err != nil {
			return err
		}
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())
}

func c01Ready(f *fixture, mode, kind string) (domain.Finding, domain.GenerationLink, *generationDriver) {
	gen, finding := seededFindingFixture(f, mode, kind, "", "")
	var jobID string
	if mode == "draft" {
		Expect(gen.StartScanDraft(ctx, finding.JobID, finding.ID)).To(Succeed())
		links := c01Links(f, finding.JobID)
		Expect(links).To(HaveLen(1))
		jobID = links[0].JobID
	} else {
		admitted, err := gen.Start(ctx, f.token, keyUUID(), selectedGeneration(f, finding))
		Expect(err).NotTo(HaveOccurred())
		jobID = decoded(GinkgoT(), admitted)["job_id"]
	}
	driver := &generationDriver{data: generationArchive()}
	p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(p.Process(ctx, jobID)).To(Succeed())
	links := c01Links(f, finding.JobID)
	Expect(links).To(HaveLen(1))
	return finding, links[0], driver
}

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
			p, err := tx.Scope(f.project)
			if err != nil {
				return err
			}
			return tx.ApplyProjectConfiguration(f.project, "", "", true, p.Project.PermissionsRevision)
		}
		current, err := tx.Finding(finding.ID)
		if err != nil {
			return err
		}
		if change == "material" {
			old := current.Revision
			current.Evidence = json.RawMessage(`{"changed":true}`)
			current.Revision++
			return tx.ReviseFinding(current, old)
		}
		basis, ok, err := tx.FindingDecisionBasis(current.ID)
		if err != nil {
			return err
		}
		Expect(ok).To(BeTrue())
		decision, _, err := tx.FindingDecision(basis.Key)
		if err != nil {
			return err
		}
		old := decision.Revision
		decision.Key = basis.Key
		decision.Material = basis.Material
		decision.Action = "reject"
		decision.Revision++
		return tx.SaveFindingDecision(decision, old)
	})).To(Succeed())
}

var _ = It("T806GEN01 explicit owner admission and new-linked rejected retry retain exact CAS/base/root and durable replay across restart", Label("integration"), func() {
	for _, kind := range []string{"new_version_proposal", "new_document_proposal"} {
		f := newFixture(GinkgoT())
		gen, finding := seededFindingFixture(f, "disabled", kind, "", "")
		input := selectedGeneration(f, finding)
		admitted, err := gen.Start(ctx, f.token, keyUUID(), input)
		Expect(err).NotTo(HaveOccurred())
		root := decoded(GinkgoT(), admitted)
		var current domain.Finding
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var err error; current, err = tx.Finding(finding.ID); return err })).To(Succeed())
		Expect(current.Status).To(Equal("applied"))
		Expect(current.Revision).To(Equal(int64(2)))
		driver := &generationDriver{data: generationArchive()}
		provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
		Expect(provider.Process(ctx, root["job_id"])).To(Succeed())
		before, err := f.core.Draft(ctx, f.token, root["draft_id"])
		Expect(err).NotTo(HaveOccurred())
		Expect(before.State).To(Equal("ready"))
		Expect(before.Lineage.RootDraftID).To(Equal(before.ID))
		_, err = f.core.RejectDraft(ctx, f.token, keyUUID(), before.ID, before.ETag)
		Expect(err).NotTo(HaveOccurred())
		rejected, err := f.core.Draft(ctx, f.token, before.ID)
		Expect(err).NotTo(HaveOccurred())
		input.FindingRevision = &current.Revision
		retryKey := keyUUID()
		retry, err := gen.Retry(ctx, f.token, retryKey, before.ID, rejected.ETag, input)
		Expect(err).NotTo(HaveOccurred())
		replay, err := gen.Retry(ctx, f.token, retryKey, before.ID, rejected.ETag, input)
		Expect(err).NotTo(HaveOccurred())
		Expect(replay).To(Equal(retry))
		_, err = gen.Retry(ctx, f.token, keyUUID(), before.ID, rejected.ETag, input)
		Expect(err).To(HaveOccurred())
		next := decoded(GinkgoT(), retry)
		Expect(next["draft_id"]).NotTo(Equal(before.ID))
		Expect(next["job_id"]).NotTo(Equal(root["job_id"]))
		Expect(provider.Process(ctx, next["job_id"])).To(Succeed())
		successor, err := f.core.Draft(ctx, f.token, next["draft_id"])
		Expect(err).NotTo(HaveOccurred())
		Expect(successor.State).To(Equal("ready"))
		Expect(successor.Lineage.RootDraftID).To(Equal(before.ID))
		Expect(successor.Lineage.PredecessorDraftID).To(Equal(&before.ID))
		Expect(successor.DocumentID).To(Equal(before.DocumentID))
		Expect(successor.BaseVersionID).To(Equal(before.BaseVersionID))
		historical, err := f.core.Draft(ctx, f.token, before.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(historical).To(Equal(rejected))
		Expect(driver.calls.Load()).To(Equal(int32(2)))
		f.reopen(GinkgoT())
		replay, err = gen.Retry(ctx, f.token, retryKey, before.ID, rejected.ETag, input)
		Expect(err).NotTo(HaveOccurred())
		Expect(replay).To(Equal(retry))
	}
})

var _ = It("T806EOJ01 owner rejects a finding-linked preparing draft after cancelled saved output and retries a new exact-base successor across restart", Label("integration"), func() {
	f := newFixture(GinkgoT())
	gen, finding := seededFindingFixture(f, "disabled", "new_version_proposal", "", "")
	input := selectedGeneration(f, finding)
	input.Title = "Controlled EO-J complete retained request"
	base, err := f.store.Version(ctx, *finding.VersionID)
	Expect(err).NotTo(HaveOccurred())
	input.PriorReferences = []domain.ExplanationReference{{VersionID: base.ID, Hash: base.PayloadSHA}}
	rootKey := keyUUID()
	accepted, err := gen.Start(ctx, f.token, rootKey, input)
	Expect(err).NotTo(HaveOccurred())
	root := decoded(GinkgoT(), accepted)
	originalJob, err := f.store.Job(ctx, root["job_id"])
	Expect(err).NotTo(HaveOccurred())
	var originalIntent domain.GenerationIntent
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		var err error
		originalIntent, err = tx.GenerationIntent(originalJob.ID)
		return err
	})).To(Succeed())

	entered := make(chan struct{})
	driver := &generationDriver{data: generationArchive()}
	var rootApplications, successorApplications atomic.Int32
	apply := func(tx app.WriteTx, a domain.ProviderAttempt) error {
		if a.JobID == originalJob.ID {
			rootApplications.Add(1)
		} else {
			successorApplications.Add(1)
		}
		return f.core.ApplyGeneration(tx, a)
	}
	provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Apply: apply, Prepare: func(c context.Context, _ domain.ProviderAttempt) error {
		close(entered)
		<-c.Done()
		return c.Err()
	}}
	DeferCleanup(func() { _ = provider.StopProviders() })
	Expect(provider.ScheduleProvider(ctx, originalJob.ID)).To(Succeed())
	Eventually(entered, 5*time.Second).Should(BeClosed())
	_, err = f.auth.CancelJob(ctx, f.token, originalJob.ID, keyUUID())
	Expect(err).NotTo(HaveOccurred())
	stopped := make(chan error, 1)
	go func() { stopped <- provider.StopProviders() }()
	var stop error
	Eventually(stopped, 5*time.Second).Should(Receive(&stop))
	Expect(errors.Is(stop, context.Canceled)).To(BeTrue())
	terminal, err := f.store.Job(ctx, originalJob.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(terminal.State).To(Equal("cancelled"))
	Expect(terminal.CancelRequested).To(BeTrue())
	var saved domain.ProviderAttempt
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		attempts, err := tx.ProviderAttempts(originalJob.ID)
		if err != nil {
			return err
		}
		Expect(attempts).To(HaveLen(1))
		saved = attempts[0]
		Expect(saved.State).To(Equal("result_saved"))
		Expect(saved.ResultHash).NotTo(BeEmpty())
		return nil
	})).To(Succeed())
	preparing, err := f.core.Draft(ctx, f.token, root["draft_id"])
	Expect(err).NotTo(HaveOccurred())
	Expect(preparing.State).To(Equal("preparing"))
	Expect(preparing.Lineage.FindingID).To(Equal(finding.ID))
	Expect(driver.calls.Load()).To(Equal(int32(1)))
	Expect(rootApplications.Load()).To(BeZero())
	f.reopen(GinkgoT())
	restored, err := f.core.Draft(ctx, f.token, preparing.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(restored).To(Equal(preparing))
	_, err = f.core.RejectDraft(ctx, f.token, keyUUID(), restored.ID, restored.ETag)
	Expect(err).NotTo(HaveOccurred())
	rejected, err := f.core.Draft(ctx, f.token, restored.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(rejected.State).To(Equal("rejected"))
	history, err := f.core.DraftHistory(ctx, f.token, rejected.ID, 0)
	Expect(err).NotTo(HaveOccurred())
	Expect(history.Items).To(HaveLen(2))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		current, err := tx.Finding(finding.ID)
		if err != nil {
			return err
		}
		input.FindingRevision = &current.Revision
		return nil
	})).To(Succeed())
	retryKey := keyUUID()
	retry, err := gen.Retry(ctx, f.token, retryKey, rejected.ID, rejected.ETag, input)
	Expect(err).NotTo(HaveOccurred())
	next := decoded(GinkgoT(), retry)
	Expect(next["job_id"]).NotTo(Equal(originalJob.ID))
	Expect(next["draft_id"]).NotTo(Equal(rejected.ID))
	nextJob, err := f.store.Job(ctx, next["job_id"])
	Expect(err).NotTo(HaveOccurred())
	Expect(nextJob.State).To(Equal("queued"))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		intent, err := tx.GenerationIntent(nextJob.ID)
		if err != nil {
			return err
		}
		Expect(intent.DocumentID).To(Equal(originalIntent.DocumentID))
		Expect(intent.BaseVersionID).To(Equal(originalIntent.BaseVersionID))
		Expect(intent.Title).To(Equal(originalIntent.Title))
		Expect(intent.PriorReferences).To(Equal(originalIntent.PriorReferences))
		Expect(intent.Link.RootDraftID).To(Equal(rejected.ID))
		Expect(intent.Link.PredecessorDraftID).To(Equal(&rejected.ID))
		Expect(intent.Link.AdmissionKind).To(Equal("owner_retry"))
		return nil
	})).To(Succeed())
	continued := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: apply}
	DeferCleanup(func() { Expect(continued.StopProviders()).To(Succeed()) })
	Expect(continued.Process(ctx, originalJob.ID)).To(Succeed())
	Expect(driver.calls.Load()).To(Equal(int32(1)))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		return f.core.ApplyGeneration(tx, saved)
	})).To(MatchError(domain.ErrStaleWorker))
	Expect(continued.Process(ctx, nextJob.ID)).To(Succeed())
	successor, err := f.core.Draft(ctx, f.token, next["draft_id"])
	Expect(err).NotTo(HaveOccurred())
	Expect(successor.State).To(Equal("ready"))
	Expect(driver.calls.Load()).To(Equal(int32(2)))
	Expect(rootApplications.Load()).To(BeZero())
	Expect(successorApplications.Load()).To(Equal(int32(1)))
	Expect(continued.StopProviders()).To(Succeed())
	f.reopen(GinkgoT())
	replay, err := gen.Retry(ctx, f.token, retryKey, rejected.ID, rejected.ETag, input)
	Expect(err).NotTo(HaveOccurred())
	Expect(replay).To(Equal(retry))
})

var _ = It("T806PROMPT01 automatic draft dispatch supplies actual retained prompt bytes with real field newlines to the controlled provider", Label("integration"), func() {
	f := newFixture(GinkgoT())
	gen, finding := seededFindingFixture(f, "draft", "new_version_proposal", "", "")
	Expect(gen.StartScanDraft(ctx, finding.JobID, finding.ID)).To(Succeed())
	links := c01Links(f, finding.JobID)
	Expect(links).To(HaveLen(1))
	Expect(links[0].AdmissionKind).To(Equal("scan_policy"))
	driver := &automaticPromptCapture{generationDriver: &generationDriver{data: generationArchive()}, f: f}
	provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(provider.Process(ctx, links[0].JobID)).To(Succeed())
	Expect(driver.calls.Load()).To(Equal(int32(1)))
	Expect(driver.prompt).To(ContainSubstring(string(finding.Proposal) + "\nReason: " + finding.Rationale + "\nLimitations: " + finding.Uncertainty))
	Expect(driver.prompt).NotTo(ContainSubstring("\\nReason:"))
	draft, err := f.core.Draft(ctx, f.token, links[0].DraftID)
	Expect(err).NotTo(HaveOccurred())
	Expect(draft.State).To(Equal("ready"))
})

var _ = It("T806C01PUB01 settled automatic and explicit ready publication keeps exact base history and separate replay", Label("integration"), func() {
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
				var err error
				review, err = tx.Review(actor.PrincipalID, *finding.VersionID)
				return err
			})).To(Succeed())
			opKey := keyUUID()
			published, err := f.core.PublishDraft(ctx, f.token, opKey, before.ID, before.ETag)
			Expect(err).NotTo(HaveOccurred())
			replay, err := f.core.PublishDraft(ctx, f.token, opKey, before.ID, before.ETag)
			Expect(err).NotTo(HaveOccurred())
			Expect(replay).To(Equal(published))
			after, err := f.core.Draft(ctx, f.token, before.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(after.State).To(Equal("published"))
			Expect(after.BaseVersionID).To(Equal(before.BaseVersionID))
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				now, err := tx.Review(actor.PrincipalID, *finding.VersionID)
				Expect(now).To(Equal(review))
				return err
			})).To(Succeed())
			_, err = f.core.PublishDraft(ctx, f.token, keyUUID(), before.ID, before.ETag)
			Expect(err).To(HaveOccurred())
			Expect(driver.calls.Load()).To(Equal(int32(1)))
		}
	}
})

var _ = It("T806C01PUB02 origin Trash purge permission and owner material fence linked publication before and during metadata preparation", Label("integration"), func() {
	for _, change := range []string{"trash", "purge", "permissions", "material", "owner"} {
		for _, during := range []bool{false, true} {
			f := newFixture(GinkgoT())
			finding, link, driver := c01Ready(f, "disabled", "new_document_proposal")
			before, err := f.core.Draft(ctx, f.token, link.DraftID)
			Expect(err).NotTo(HaveOccurred())
			operation := keyUUID()
			ref := draftMetadata(f, before.ID, operation, `{"schema_version":"1.0","document":{"title":"Current candidate"},"content":{"default_page":"new/only.html"},"pages":[{"page_path":"new/only.html"}]}`)
			_, err = f.core.ReplaceDraft(ctx, f.token, operation, before.ID, before.ETag, draftUpload(f, before.ID, nil, "retained replacement"), ref)
			Expect(err).NotTo(HaveOccurred())
			before, err = f.core.Draft(ctx, f.token, before.ID)
			Expect(err).NotTo(HaveOccurred())
			var expected domain.Draft
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var err error; expected, err = tx.Draft(before.ID); return err })).To(Succeed())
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
				current, err := tx.Draft(before.ID)
				Expect(current).To(Equal(expected))
				_, published := tx.PublishedVersion(expected.ProposedVersionID)
				Expect(published).To(HaveOccurred())
				return err
			})).To(Succeed())
			Expect(driver.calls.Load()).To(Equal(int32(1)))
		}
	}
})

var _ = It("T806C01LIFE01 unobserved output or origin Trash Restore permanently ends old preview and file streams while fresh authorization succeeds", Label("integration"), func() {
	for _, kind := range []string{"new_version_proposal", "new_document_proposal"} {
		f := newFixture(GinkgoT())
		finding, link, _ := c01Ready(f, "disabled", kind)
		draft, err := f.core.Draft(ctx, f.token, link.DraftID)
		Expect(err).NotTo(HaveOccurred())
		renderer, h := draftReadHTTP(f)
		delivery := draftReadOpen(h, f.token, draft, keyUUID())
		frame, cookie := draftReadFrame(renderer, delivery)
		// No protected read or renewal occurs between Trash and Restore.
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
			_, err := r.Read(one)
			Expect(err).NotTo(HaveOccurred())
			lifecycleRaceChange(f, *finding.DocumentID, "trash")
			lifecycleRaceChange(f, *finding.DocumentID, "restore")
			n, err := r.Read(one)
			Expect(n).To(BeZero())
			Expect(err).To(HaveOccurred())
			return err
		})).To(HaveOccurred())
	}
})

var _ = It("T806C01BUDGET01 automatic attempt refusal preserves explicit owner Create without a second automatic allowance", Label("integration"), func() {
	f := newFixture(GinkgoT())
	gen, finding := seededFindingFixture(f, "draft", "new_version_proposal", "", "")
	c01Config(f, func(v map[string]any) { v["maintenance"].(map[string]any)["max_provider_attempts_per_run"] = 1 })
	Expect(gen.StartScanDraft(ctx, finding.JobID, finding.ID)).To(Succeed())
	links := c01Links(f, finding.JobID)
	Expect(links).To(HaveLen(1))
	automatic := links[0]
	Expect(automatic.AdmissionKind).To(Equal("scan_policy"))
	driver := &generationDriver{data: generationArchive()}
	p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(p.Process(ctx, automatic.JobID)).To(Succeed())

	second := finding
	second.ID += "-second"
	second.Proposal = json.RawMessage(strings.ReplaceAll(string(second.Proposal), "missing connection", "second gap"))
	second.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.PutFinding(second); err != nil {
			return err
		}
		dk, dm, err := scan.DecisionIdentity(tx, second)
		if err != nil {
			return err
		}
		return tx.SaveFindingDecisionBasis(domain.FindingDecisionBasis{FindingID: second.ID, Key: dk, Material: dm})
	})).To(Succeed())
	Expect(gen.StartScanDraft(ctx, finding.JobID, second.ID)).To(MatchError(domain.ErrDenied))
	Expect(c01Links(f, finding.JobID)).To(HaveLen(1))

	admitted, err := gen.Start(ctx, f.token, keyUUID(), selectedGeneration(f, second))
	Expect(err).NotTo(HaveOccurred())
	ownerJob := decoded(GinkgoT(), admitted)["job_id"]
	Expect(p.Process(ctx, ownerJob)).To(Succeed())
	Expect(driver.calls.Load()).To(Equal(int32(2)))
	links = c01Links(f, finding.JobID)
	Expect(links).To(HaveLen(2))
	Expect(links).To(ContainElement(automatic))
})

var _ = It("T806C01WORKFLOW01 exact captured workflow mutation and generation authority admits automatic output while absent or current narrowed action refuses", Label("integration"), func() {
	for _, kind := range []string{"generation", "scan", "narrowed"} {
		f := newFixture(GinkgoT())
		var principal string
		gen, finding := seededFindingFixtureWithActor(f, "draft", "new_version_proposal", "", func(_, version string) string {
			c01Config(f, func(v map[string]any) {
				projects := v["projects"].(map[string]any)
				proj, ok := projects[f.project].(map[string]any)
				if !ok {
					proj = map[string]any{}
					projects[f.project] = proj
				}
				proj["post_work_scan_enabled"] = true
			})
			token, err := sec.Secret()
			Expect(err).NotTo(HaveOccurred())
			workflow := kind
			if kind == "narrowed" {
				workflow = "generation"
			}
			response, err := f.auth.IssueWorkflowGrant(ctx, f.token, keyUUID(), auth.WorkflowGrantRequest{
				BindingID: keyUUID(), CredentialID: keyUUID(), TokenVerifier: sec.Verifier("workflow", token),
				Workflow: workflow, ProjectID: f.project, VersionIDs: []string{version},
			})
			Expect(err).NotTo(HaveOccurred())
			var grant auth.WorkflowGrant
			Expect(json.Unmarshal(response.Body, &grant)).To(Succeed())
			principal = grant.PrincipalID
			return token
		})
		if kind == "narrowed" {
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				p, err := tx.WorkflowPrincipal(principal)
				if err != nil {
					return err
				}
				p.Scope.Actions = []string{"scan.request", "version.read", "source.read", "project.read"}
				return tx.PutWorkflowPrincipal(p)
			})).To(Succeed())
		}
		err := gen.StartScanDraft(ctx, finding.JobID, finding.ID)
		links := c01Links(f, finding.JobID)
		if kind != "generation" {
			Expect(err).To(MatchError(domain.ErrDenied))
			Expect(links).To(BeEmpty())
			continue
		}
		Expect(err).NotTo(HaveOccurred())
		Expect(links).To(HaveLen(1))
		driver := &generationDriver{data: generationArchive()}
		p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
		Expect(p.Process(ctx, links[0].JobID)).To(Succeed())
		draft, err := f.core.Draft(ctx, f.token, links[0].DraftID)
		Expect(err).NotTo(HaveOccurred())
		Expect(draft.State).To(Equal("ready"))
		Expect(driver.calls.Load()).To(Equal(int32(1)))
	}
})

var _ = It("T806C01RACE01 same and different-key selected admissions, concurrent Retry, and concurrent PublishDraft serialize without duplicate lineage or publication", Label("integration"), func() {
	for _, same := range []bool{true, false} {
		f := newFixture(GinkgoT())
		gen, finding := seededFindingFixture(f, "disabled", "new_version_proposal", "", "")
		k := keyUUID()
		type result struct {
			response domain.Response
			err      error
		}
		results := make(chan result, 2)
		start := make(chan struct{})
		for i := 0; i < 2; i++ {
			opKey := k
			if !same && i == 1 {
				opKey = keyUUID()
			}
			req := selectedGeneration(f, finding)
			go func(op string, req generation.Request) {
				defer GinkgoRecover()
				<-start
				r, err := gen.Start(ctx, f.token, op, req)
				results <- result{response: r, err: err}
			}(opKey, req)
		}
		close(start)
		r1, r2 := <-results, <-results
		if same {
			Expect(r1.err).NotTo(HaveOccurred())
			Expect(r2.err).NotTo(HaveOccurred())
			Expect(r1.response).To(Equal(r2.response))
		} else {
			succeeded := 0
			failed := 0
			for _, r := range []result{r1, r2} {
				if r.err == nil {
					succeeded++
				} else {
					failed++
				}
			}
			Expect(succeeded).To(Equal(1))
			Expect(failed).To(Equal(1))
		}
		links := c01Links(f, finding.JobID)
		Expect(links).To(HaveLen(1))

		// Stage 2: process first draft, reject it, then race two concurrent Retries -> only 1 successor created.
		driver := &generationDriver{data: generationArchive()}
		p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
		Expect(p.Process(ctx, links[0].JobID)).To(Succeed())
		d, err := f.core.Draft(ctx, f.token, links[0].DraftID)
		Expect(err).NotTo(HaveOccurred())
		_, err = f.core.RejectDraft(ctx, f.token, keyUUID(), d.ID, d.ETag)
		Expect(err).NotTo(HaveOccurred())
		rejected, err := f.core.Draft(ctx, f.token, d.ID)
		Expect(err).NotTo(HaveOccurred())
		var curRev int64
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			cur, err := tx.Finding(finding.ID)
			curRev = cur.Revision
			return err
		})).To(Succeed())

		start = make(chan struct{})
		for i := 0; i < 2; i++ {
			req := selectedGeneration(f, finding)
			rev := curRev
			req.FindingRevision = &rev
			go func(req generation.Request) {
				defer GinkgoRecover()
				<-start
				r, err := gen.Retry(ctx, f.token, keyUUID(), d.ID, rejected.ETag, req)
				results <- result{response: r, err: err}
			}(req)
		}
		close(start)
		retryOK, retryErr := 0, 0
		for i := 0; i < 2; i++ {
			var r result
			Eventually(results, 5*time.Second).Should(Receive(&r))
			if r.err == nil {
				retryOK++
			} else {
				retryErr++
			}
		}
		Expect(retryOK).To(Equal(1))
		Expect(retryErr).To(Equal(1))
		links = c01Links(f, finding.JobID)
		Expect(links).To(HaveLen(2))
		var successor domain.GenerationLink
		for _, l := range links {
			if l.PredecessorDraftID != nil {
				successor = l
			}
		}
		Expect(successor.PredecessorDraftID).To(Equal(&d.ID))

		// Stage 3: process successor draft, then race two concurrent PublishDraft calls -> exactly 1 succeeds.
		Expect(p.Process(ctx, successor.JobID)).To(Succeed())
		next, err := f.core.Draft(ctx, f.token, successor.DraftID)
		Expect(err).NotTo(HaveOccurred())
		start = make(chan struct{})
		for i := 0; i < 2; i++ {
			go func() {
				defer GinkgoRecover()
				<-start
				r, err := f.core.PublishDraft(ctx, f.token, keyUUID(), next.ID, next.ETag)
				results <- result{response: r, err: err}
			}()
		}
		close(start)
		publishOK := 0
		for i := 0; i < 2; i++ {
			var r result
			Eventually(results, 5*time.Second).Should(Receive(&r))
			if r.err == nil {
				publishOK++
			}
		}
		Expect(publishOK).To(Equal(1))
		Expect(driver.calls.Load()).To(Equal(int32(2)))
	}
})
