package importer_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	auth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/scan"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

type c01HDriver struct {
	*generationDriver
	entered chan struct{}
	release chan struct{}
	sent    atomic.Int32
}

func (d *c01HDriver) Execute(c context.Context, a domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	if d.entered != nil {
		close(d.entered)
	}
	if d.release != nil {
		select {
		case <-d.release:
		case <-c.Done():
			return work.ProviderOutcome{LocalClosed: true}, c.Err()
		}
	}
	return d.generationDriver.Execute(c, a, inputs, func() error {
		if err := send(); err != nil {
			return err
		}
		d.sent.Add(1)
		return nil
	}, ack)
}

type c01AttemptBudgetBarrierDriver struct {
	*generationDriver
	entered chan string
	release map[string]chan struct{}
	sent    atomic.Int32
}

func (d *c01AttemptBudgetBarrierDriver) Execute(c context.Context, a domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	if d.entered != nil {
		d.entered <- a.JobID
	}
	if ch, ok := d.release[a.JobID]; ok && ch != nil {
		select {
		case <-ch:
		case <-c.Done():
			return work.ProviderOutcome{LocalClosed: true}, c.Err()
		}
	}
	return d.generationDriver.Execute(c, a, inputs, func() error {
		if err := send(); err != nil {
			return err
		}
		d.sent.Add(1)
		return nil
	}, ack)
}

func c01MutateScanRun(f *fixture, scanJobID string, fn func(*domain.ScanRun)) {
	GinkgoHelper()
	f.store.BaseStore.Lock()
	run := f.store.Scans.Runs[scanJobID]
	fn(&run)
	f.store.Scans.Runs[scanJobID] = run
	f.store.BaseStore.Unlock()
}

func c01HObserved(f *fixture, link domain.GenerationLink) (domain.Job, []domain.ProviderAttempt, domain.Draft) {
	GinkgoHelper()
	var job domain.Job
	var attempts []domain.ProviderAttempt
	var draft domain.Draft
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		var err error
		job, err = tx.Job(link.JobID)
		if err != nil {
			return err
		}
		attempts, err = tx.ProviderAttempts(link.JobID)
		if err != nil {
			return err
		}
		draft, err = tx.Draft(link.DraftID)
		return err
	})).To(Succeed())
	return job, attempts, draft
}

func c01HSecondFinding(f *fixture, first domain.Finding) domain.Finding {
	GinkgoHelper()
	second := first
	second.ID += "-h-second"
	second.Revision = 1
	second.Status = "proposed"
	second.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	second.Proposal = json.RawMessage(strings.ReplaceAll(string(first.Proposal), "missing connection", "another bounded gap"))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.PutFinding(second); err != nil {
			return err
		}
		dk, dm, err := scan.DecisionIdentity(tx, second)
		if err != nil {
			return err
		}
		return tx.SaveFindingDecisionBasis(domain.FindingDecisionBasis{
			FindingID: second.ID,
			Key:       dk,
			Material:  dm,
		})
	})).To(Succeed())
	return second
}

var _ = It("T806H01 automatic elapsed admission honors captured ceiling and current stricter project seconds without creating a child", Label("integration"), func() {
	for _, narrow := range []bool{false, true} {
		f := newFixture(GinkgoT())
		gen, finding := seededFindingFixture(f, "draft", "new_version_proposal", "", "")
		c01MutateScanRun(f, finding.JobID, func(run *domain.ScanRun) {
			run.EffectivePolicy.MaxRunSeconds = 60
		})
		c01Config(f, func(v map[string]any) {
			v["maintenance"].(map[string]any)["max_run_seconds"] = 300
			if narrow {
				projects, _ := v["projects"].(map[string]any)
				if projects == nil {
					projects = map[string]any{}
					v["projects"] = projects
				}
				entry, _ := projects[f.project].(map[string]any)
				if entry == nil {
					entry = map[string]any{}
					projects[f.project] = entry
				}
				entry["maintenance"] = map[string]any{"max_run_seconds": 15}
			}
		})
		elapsed := int64(61000)
		if narrow {
			elapsed = 20000
		}
		c01MutateScanRun(f, finding.JobID, func(run *domain.ScanRun) {
			run.ElapsedMs = elapsed
		})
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
		Expect(errors.Is(err, domain.ErrDenied)).To(BeTrue(), "err=%v", err)
		Expect(run.EffectivePolicy.MaxRunSeconds).To(Equal(60))
		Expect(count).To(BeZero())
		Expect(c01Links(f, finding.JobID)).To(BeEmpty())
		Expect(current.Status).To(Equal("proposed"))
	}
})

var _ = It("T806H03 admitted automatic children recheck content output and elapsed authority at send and saved-result application boundaries", Label("integration"), func() {
	for _, phase := range []string{"send", "apply"} {
		for _, change := range []string{"content", "output", "elapsed"} {
			f := newFixture(GinkgoT())
			var principal string
			var actorFn func(doc, version string) string
			if change == "output" {
				actorFn = func(_, version string) string {
					token, err := sec.Secret()
					Expect(err).NotTo(HaveOccurred())
					r, err := f.auth.IssueWorkflowGrant(ctx, f.token, keyUUID(), auth.WorkflowGrantRequest{
						BindingID: keyUUID(), CredentialID: keyUUID(), TokenVerifier: sec.Verifier("workflow", token),
						Workflow: "generation", ProjectID: f.project, VersionIDs: []string{version},
					})
					Expect(err).NotTo(HaveOccurred())
					var grant auth.WorkflowGrant
					Expect(json.Unmarshal(r.Body, &grant)).To(Succeed())
					principal = grant.PrincipalID
					return token
				}
			}
			gen, finding := seededFindingFixtureWithActor(f, "draft", "new_version_proposal", "", actorFn)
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
				c01MutateScanRun(f, finding.JobID, func(run *domain.ScanRun) {
					run.ElapsedMs = 20000
				})
				c01Config(f, func(v map[string]any) {
					projects, _ := v["projects"].(map[string]any)
					if projects == nil {
						projects = map[string]any{}
						v["projects"] = projects
					}
					entry, _ := projects[f.project].(map[string]any)
					if entry == nil {
						entry = map[string]any{}
						projects[f.project] = entry
					}
					entry["maintenance"] = map[string]any{"max_run_seconds": 15}
				})
			}
			once.Do(func() { close(release) })
			var processErr error
			Eventually(done, 8*time.Second).Should(Receive(&processErr))
			finished = true
			job, attempts, draft := c01HObserved(f, link)
			Expect(processErr).NotTo(HaveOccurred(), fmt.Sprintf("phase=%s change=%s", phase, change))
			Expect(job.State).To(Equal("paused"), fmt.Sprintf("phase=%s change=%s", phase, change))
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
			Expect(p.Process(ctx, link.JobID)).To(MatchError(domain.ErrTransition))
			Expect(driver.calls.Load()).To(Equal(int32(1)))
		}
	}
})

var _ = It("T00903 DOWN04 completes one already-prepared durable send after the attempt cap drops", Label("integration"), func() {
	f := newFixture(GinkgoT())
	gen, finding := seededFindingFixture(f, "draft", "new_version_proposal", "", "")
	c01Config(f, func(v map[string]any) {
		settings := v["maintenance"].(map[string]any)
		settings["max_concurrent_ai_jobs"] = 2
		settings["max_provider_attempts_per_run"] = 2
	})
	c01MutateScanRun(f, finding.JobID, func(run *domain.ScanRun) {
		run.EffectivePolicy.MaxConcurrentAIJobs = 2
		run.EffectivePolicy.MaxProviderAttemptsPerRun = 2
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
		release: map[string]chan struct{}{
			selected.JobID: make(chan struct{}),
			excess.JobID:   make(chan struct{}),
		},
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
	parent, err := f.store.Job(ctx, finding.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(parent.State).NotTo(Equal("paused"))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		count, err := tx.ScanProviderAttemptCount(finding.JobID, "")
		Expect(count).To(Equal(1))
		return err
	})).To(Succeed())
})

var _ = It("T00903 DOWN05 a sibling project's current stricter policy fences an already-prepared single-project automatic child", Label("integration"), func() {
	for _, restriction := range []string{"elapsed", "content_generation"} {
		f := newFixture(GinkgoT())
		childProject, sibling := f.project, keyUUID()
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.CreateProject(domain.Project{ID: sibling, Name: "Second captured scope"})
		})).To(Succeed())
		f.project = sibling
		siblingDoc, siblingVer := f.imported(GinkgoT(), f.sealed(GinkgoT(), nil, "sibling explanation"), keyUUID())
		f.project = childProject
		gen, finding := seededFindingFixture(f, "draft", "new_version_proposal", "", "")
		var sv domain.Version
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			var err error
			sv, err = tx.PublishedVersion(siblingVer)
			return err
		})).To(Succeed())
		f.store.BaseStore.Lock()
		run := f.store.Scans.Runs[finding.JobID]
		run.EffectivePolicy.Scope = "selected_projects"
		run.EffectivePolicy.ProjectIDs = []string{childProject, sibling}
		f.store.Scans.Runs[finding.JobID] = run
		f.store.Scans.CapturedVersions[finding.JobID] = append(f.store.Scans.CapturedVersions[finding.JobID], domain.ScanCapturedVersion{
			JobID: finding.JobID, VersionOrdinal: 2, ProjectID: sibling, DocumentID: siblingDoc,
			VersionID: siblingVer, ManifestSHA256: sv.ManifestSHA, MetadataSHA256: sv.MetadataHash,
		})
		f.store.BaseStore.Unlock()

		Expect(gen.StartScanDraft(ctx, finding.JobID, finding.ID)).To(Succeed())
		links := c01Links(f, finding.JobID)
		Expect(links).To(HaveLen(1))
		link := links[0]
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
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

		c01Config(f, func(v map[string]any) {
			projects, _ := v["projects"].(map[string]any)
			if projects == nil {
				projects = map[string]any{}
				v["projects"] = projects
			}
			m := map[string]any{}
			if restriction == "elapsed" {
				m["max_run_seconds"] = 1
			} else {
				m["content_generation"] = "disabled"
			}
			projects[sibling] = map[string]any{"maintenance": m}
		})
		if restriction == "elapsed" {
			c01MutateScanRun(f, finding.JobID, func(run *domain.ScanRun) {
				run.ElapsedMs = 2_000
			})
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
