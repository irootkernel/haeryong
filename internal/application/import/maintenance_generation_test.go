package importer_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	httprenderer "haeryong.local/haeryong/internal/adapters/http/renderer"
	"haeryong.local/haeryong/internal/application/generation"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/render"
	"haeryong.local/haeryong/internal/application/scan"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/skills"
)

func findingGenerationFixture(f *fixture, mode, kind string, actors ...func(string, string) string) (*generation.Service, *scan.Worker, domain.Finding) {
	return findingGenerationFixtureWithPurpose(f, mode, kind, "", actors...)
}
func findingGenerationFixtureWithPurpose(f *fixture, mode, kind, purpose string, actors ...func(string, string) string) (*generation.Service, *scan.Worker, domain.Finding) {
	return findingGenerationFixtureWithRequest(f, mode, kind, purpose, nil, actors...)
}

func findingGenerationFixtureWithRequest(f *fixture, mode, kind, purpose string, shape func(domain.ScanRequest) domain.ScanRequest, actors ...func(string, string) string) (*generation.Service, *scan.Worker, domain.Finding) {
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
	svc := scan.New(f.store, f.auth, f.store, nil)
	request := domain.ScanRequest{ProjectID: f.project, DocumentID: doc, VersionID: version, Depth: "full_scope"}
	if shape != nil {
		request = shape(request)
	}
	raw, _ := json.Marshal(request)
	token := f.token
	if len(actors) > 0 {
		token = actors[0](doc, version)
	}
	accepted, err := svc.StartScan(ctx, token, keyUUID(), raw, request)
	Expect(err).NotTo(HaveOccurred())
	var response struct {
		JobID string `json:"job_id"`
	}
	Expect(json.Unmarshal(accepted.Body, &response)).To(Succeed())
	Expect(response.JobID).NotTo(BeEmpty())
	worker := scan.NewWorker(f.store, f.store)
	for i := 0; i < 100; i++ {
		Expect(worker.Process(ctx, response.JobID)).To(Succeed())
		var complete bool
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			r, e := tx.ScanRun(response.JobID)
			complete = r.EnumerationComplete
			return e
		})).To(Succeed())
		if complete {
			break
		}
	}
	var finding domain.Finding
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		run, err := tx.ScanRun(response.JobID)
		if err != nil {
			return err
		}
		finding = domain.Finding{ID: "fnd-" + response.JobID + "-selected-gap", JobID: response.JobID, Kind: kind, Origin: "ai", ProjectID: f.project, DocumentID: &doc, VersionID: &version, Evidence: json.RawMessage("{}"), EvidenceFingerprint: strings.Repeat("a", 64), Rationale: "Selected supported gap", Uncertainty: "Controlled fixture only", CapturedConfigRevision: run.ConfigRevision, PermissionsRevision: run.PermissionsRevisions[f.project], Status: "proposed", ApprovalRequired: true, AppliedRef: json.RawMessage("null"), Revision: 1, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
		finding.Proposal, _ = json.Marshal(map[string]any{"origin_unit": map[string]any{"project_id": f.project, "document_id": doc, "version_id": version, "unit_kind": "version"}, "theme": "Explain the missing connection"})
		if err = tx.PutFinding(finding); err != nil {
			return err
		}
		k, material, err := scan.DecisionIdentity(tx, finding)
		if err != nil {
			return err
		}
		return tx.SaveFindingDecisionBasis(domain.FindingDecisionBasis{FindingID: finding.ID, Key: k, Material: material})
	})).To(Succeed())
	privateRoot, err := filepath.EvalSymlinks(GinkgoT().TempDir())
	Expect(err).NotTo(HaveOccurred())
	skillPath, owned, err := skills.Materialize(privateRoot)
	Expect(err).NotTo(HaveOccurred())
	gen := generation.New(f.store, f.auth, nil, domain.GenerationInvocation{SkillPath: skillPath, SkillSHA: owned.SHA256, SkillVersion: owned.Version}, codex.SemanticRequestSHA)
	worker.AutoDraft = gen.StartScanDraft
	return gen, worker, finding
}
func selectedGeneration(f *fixture, finding domain.Finding) generation.Request {
	input := generation.Request{ProjectID: f.project, DocumentPresent: true, BasePresent: true, Intent: "draft", ProviderID: "codex", Prompt: "Create a complete unpublished explanation of the supported selected gap", FindingID: finding.ID, FindingRevision: &finding.Revision}
	if finding.Kind == "new_version_proposal" {
		input.DocumentID = finding.DocumentID
		input.BaseVersionID = finding.VersionID
	}
	return input
}

var _ = It("T806GEN01 explicit owner admission and new-linked rejected retry retain exact CAS/base/root and durable replay without the completed scan clock", Label("persistence"), func() {
	for _, kind := range []string{"new_version_proposal", "new_document_proposal"} {
		f := newFixture(GinkgoT())
		gen, worker, finding := findingGenerationFixture(f, "disabled", kind)
		for i := 0; i < 100; i++ {
			j, e := f.store.Job(ctx, finding.JobID)
			Expect(e).NotTo(HaveOccurred())
			if j.State == "completed" {
				break
			}
			scanGenerationTurn(f, worker, j.ID)
		}
		completed, e := f.store.Job(ctx, finding.JobID)
		Expect(e).NotTo(HaveOccurred())
		Expect(completed.State).To(Equal("completed"))
		frozen := string(completed.Result)
		input := selectedGeneration(f, finding)
		admitted, e := gen.Start(ctx, f.token, keyUUID(), input)
		Expect(e).NotTo(HaveOccurred())
		root := decoded(GinkgoT(), admitted)
		var current domain.Finding
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; current, e = tx.Finding(finding.ID); return e })).To(Succeed())
		Expect(current.Status).To(Equal("applied"))
		Expect(current.Revision).To(Equal(int64(2)))
		driver := &generationDriver{data: generationArchive()}
		provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
		Expect(provider.Process(ctx, root["job_id"])).To(Succeed())
		before, e := f.core.Draft(ctx, f.token, root["draft_id"])
		Expect(e).NotTo(HaveOccurred())
		Expect(before.State).To(Equal("ready"))
		Expect(before.Lineage.RootDraftID).To(Equal(before.ID))
		_, e = f.core.RejectDraft(ctx, f.token, keyUUID(), before.ID, before.ETag)
		Expect(e).NotTo(HaveOccurred())
		rejected, e := f.core.Draft(ctx, f.token, before.ID)
		Expect(e).NotTo(HaveOccurred())
		input.FindingRevision = &current.Revision
		retryKey := keyUUID()
		retry, e := gen.Retry(ctx, f.token, retryKey, before.ID, rejected.ETag, input)
		Expect(e).NotTo(HaveOccurred())
		replay, e := gen.Retry(ctx, f.token, retryKey, before.ID, rejected.ETag, input)
		Expect(e).NotTo(HaveOccurred())
		Expect(replay).To(Equal(retry))
		_, e = gen.Retry(ctx, f.token, keyUUID(), before.ID, rejected.ETag, input)
		Expect(e).To(HaveOccurred())
		next := decoded(GinkgoT(), retry)
		Expect(next["draft_id"]).NotTo(Equal(before.ID))
		Expect(next["job_id"]).NotTo(Equal(root["job_id"]))
		Expect(provider.Process(ctx, next["job_id"])).To(Succeed())
		successor, e := f.core.Draft(ctx, f.token, next["draft_id"])
		Expect(e).NotTo(HaveOccurred())
		Expect(successor.State).To(Equal("ready"))
		Expect(successor.Lineage.RootDraftID).To(Equal(before.ID))
		Expect(successor.Lineage.PredecessorDraftID).To(Equal(&before.ID))
		Expect(successor.DocumentID).To(Equal(before.DocumentID))
		Expect(successor.BaseVersionID).To(Equal(before.BaseVersionID))
		historical, e := f.core.Draft(ctx, f.token, before.ID)
		Expect(e).NotTo(HaveOccurred())
		Expect(historical).To(Equal(rejected))
		Expect(driver.calls.Load()).To(Equal(int32(2)))
		completed, e = f.store.Job(ctx, finding.JobID)
		Expect(e).NotTo(HaveOccurred())
		Expect(string(completed.Result)).To(Equal(frozen))
		report, e := scan.New(f.store, f.auth, f.store, nil).MaintenanceReport(ctx, f.token, finding.JobID)
		Expect(e).NotTo(HaveOccurred())
		Expect(report.SnapshotBasis.Kind).To(Equal("terminal"))
		Expect(report.RunSnapshot.Drafts).To(BeZero())
		Expect(report.RunSnapshot.ProviderAttempts).To(BeZero())
		Expect(report.Current.Drafts).To(Equal(2))
		Expect(report.Current.ExplicitAttempts).To(Equal(2))
		Expect(report.Current.AutomaticAttempts).To(BeZero())
		f.reopen(GinkgoT())
		replay, e = gen.Retry(ctx, f.token, retryKey, before.ID, rejected.ETag, input)
		Expect(e).NotTo(HaveOccurred())
		Expect(replay).To(Equal(retry))
	}
})

var _ = It("T806GEN02 draft policy admits through the existing dispatcher and parent waits for the actual automatic child; propose never dispatches", Label("persistence"), func() {
	for _, mode := range []string{"propose", "draft"} {
		f := newFixture(GinkgoT())
		_, worker, finding := findingGenerationFixture(f, mode, "new_version_proposal")
		admit := worker.AutoDraft
		worker.AutoDraft = func(c context.Context, scanID, findingID string) error {
			e := admit(c, scanID, findingID)
			Expect(e).NotTo(HaveOccurred())
			return e
		}
		Expect(worker.Process(ctx, finding.JobID)).To(Succeed())
		var links []domain.GenerationLink
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			var e error
			links, e = tx.GenerationLinks(finding.JobID, "", 256)
			return e
		})).To(Succeed())
		if mode == "propose" {
			Expect(links).To(BeEmpty())
			continue
		}
		Expect(links).To(HaveLen(1))
		Expect(links[0].AdmissionKind).To(Equal("scan_policy"))
		parent, e := f.store.Job(ctx, finding.JobID)
		Expect(e).NotTo(HaveOccurred())
		Expect(parent.State).To(Equal("running"))
		child, e := f.store.Job(ctx, links[0].JobID)
		Expect(e).NotTo(HaveOccurred())
		Expect(child.ParentID).To(Equal(parent.ID))
		driver := &generationDriver{data: generationArchive()}
		provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
		Expect(provider.Process(ctx, child.ID)).To(Succeed())
		draft, e := f.core.Draft(ctx, f.token, links[0].DraftID)
		Expect(e).NotTo(HaveOccurred())
		Expect(draft.State).To(Equal("ready"))
		for i := 0; i < 100; i++ {
			parent, e = f.store.Job(ctx, parent.ID)
			Expect(e).NotTo(HaveOccurred())
			if parent.State == "completed" {
				break
			}
			scanGenerationTurn(f, worker, parent.ID)
		}
		var pending []domain.JobItem
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; pending, e = tx.JobItems(parent.ID, 0, 256); return e })).To(Succeed())
		summary, _ := json.Marshal(pending)
		Expect(parent.State).To(Equal("completed"), string(summary))
		Expect(driver.calls.Load()).To(Equal(int32(1)))
		report, e := scan.New(f.store, f.auth, f.store, nil).MaintenanceReport(ctx, f.token, parent.ID)
		Expect(e).NotTo(HaveOccurred())
		Expect(report.SnapshotBasis.Kind).To(Equal("terminal"))
		Expect(report.RunSnapshot.Drafts).To(Equal(1))
		Expect(report.RunSnapshot.ProviderAttempts).To(Equal(1))
		Expect(report.Current.AutomaticAttempts).To(Equal(1))
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			n, e := tx.ScanProviderAttemptCount(parent.ID, "")
			Expect(n).To(Equal(1))
			return e
		})).To(Succeed())
	}
})

var _ = It("T806PREVIEW01 unpublished multi-page candidate uses isolated permanent origin and exact close; reject invalidates reads without publishing", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	g, driver := readyGeneration(f, nil, nil)
	draft, e := f.core.Draft(ctx, f.token, g.DraftID)
	Expect(e).NotTo(HaveOccurred())
	files, e := f.core.DraftFiles(ctx, f.token, g.DraftID, draft.Revision, "")
	Expect(e).NotTo(HaveOccurred())
	Expect(files.Items).To(HaveLen(6))
	Expect(f.core.ReadDraftFile(ctx, f.token, g.DraftID, draft.Revision, "assets/app.js", func(info importer.ResolvedDraftFile, reader io.ReadSeeker) error {
		body, e := io.ReadAll(reader)
		Expect(string(body)).To(ContainSubstring("assets/app.js"))
		return e
	})).To(Succeed())
	probe, e := net.Listen("tcp", "127.0.0.1:0")
	Expect(e).NotTo(HaveOccurred())
	port := probe.Addr().(*net.TCPAddr).Port
	Expect(probe.Close()).To(Succeed())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var value map[string]any
		if e = json.Unmarshal(cfg.Value, &value); e != nil {
			return e
		}
		value["network"].(map[string]any)["renderer_pool"] = map[string]any{"base_port": port, "count": 1}
		cfg.Value, _ = json.Marshal(value)
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())
	var renderer *render.Service
	renderer, e = render.New(f.store, f.auth, f.store, render.Options{AppStateDir: filepath.Join(GinkgoT().TempDir(), "preview-origins"), NewServer: func(origin string, binding render.Binding) render.Server {
		return httprenderer.New(renderer, origin, binding)
	}})
	Expect(e).NotTo(HaveOccurred())
	defer func() { Expect(renderer.Shutdown()).To(Succeed()) }()
	opened, e := renderer.OpenDraftWithIngress(ctx, f.token, keyUUID(), draft.ID, "read.html", draft.ETag, render.Ingress{})
	Expect(e).NotTo(HaveOccurred())
	var delivery struct {
		Channel string                       `json:"version_id"`
		Session string                       `json:"session_id"`
		Origin  string                       `json:"render_origin"`
		Handoff struct{ URL, Secret string } `json:"handoff"`
	}
	Expect(json.Unmarshal(opened.Body, &delivery)).To(Succeed())
	Expect(delivery.Channel).NotTo(Equal(g.VersionID))
	_, e = f.store.Version(ctx, g.VersionID)
	Expect(errors.Is(e, domain.ErrNotFound)).To(BeTrue())
	jar, e := cookiejar.New(nil)
	Expect(e).NotTo(HaveOccurred())
	client := &http.Client{Jar: jar, Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	handoff, e := client.PostForm(delivery.Handoff.URL+"?page="+url.QueryEscape("/read.html"), url.Values{"secret": {delivery.Handoff.Secret}})
	Expect(e).NotTo(HaveOccurred())
	Expect(handoff.StatusCode).To(Equal(200))
	Expect(handoff.Body.Close()).To(Succeed())
	for _, page := range []string{"read.html", "nested/next.html", "assets/app.js"} {
		request, e := http.NewRequest("GET", delivery.Origin+"/"+page, nil)
		Expect(e).NotTo(HaveOccurred())
		request.Header.Set("Sec-Fetch-Site", "same-origin")
		response, e := client.Do(request)
		Expect(e).NotTo(HaveOccurred())
		body, e := io.ReadAll(response.Body)
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Body.Close()).To(Succeed())
		Expect(response.StatusCode).To(Equal(200))
		Expect(string(body)).To(ContainSubstring(page))
	}
	closed, e := renderer.CloseDraft(ctx, f.token, draft.ID, delivery.Session)
	Expect(e).NotTo(HaveOccurred())
	Expect(closed.Status).To(Equal(204))
	_, e = renderer.RenewDraftWithIngress(ctx, f.token, draft.ID, delivery.Session, render.Ingress{})
	Expect(e).To(HaveOccurred())
	again, e := renderer.OpenDraftWithIngress(ctx, f.token, keyUUID(), draft.ID, "nested/next.html", draft.ETag, render.Ingress{})
	Expect(e).NotTo(HaveOccurred())
	var second struct {
		Origin  string `json:"render_origin"`
		Session string `json:"session_id"`
	}
	Expect(json.Unmarshal(again.Body, &second)).To(Succeed())
	Expect(second.Origin).To(Equal(delivery.Origin))
	_, e = f.core.RejectDraft(ctx, f.token, keyUUID(), draft.ID, draft.ETag)
	Expect(e).NotTo(HaveOccurred())
	Expect(renderer.GuardDelivery(ctx, delivery.Channel, second.Session)).To(HaveOccurred())
	_, e = f.core.DraftFiles(ctx, f.token, draft.ID, draft.Revision, "")
	Expect(e).To(HaveOccurred())
	closed, e = renderer.CloseDraft(ctx, f.token, draft.ID, second.Session)
	Expect(e).NotTo(HaveOccurred())
	Expect(closed.Status).To(Equal(204))
	Expect(driver.calls.Load()).To(Equal(int32(1)))
})

func scanGenerationTurn(f *fixture, worker *scan.Worker, id string) {
	var jobs []domain.Job
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; jobs, e = tx.WorkJobs(256); return e })).To(Succeed())
	derived := work.NewMaintenance(f.store, f.store)
	for _, job := range jobs {
		if job.Kind == "derived_index" {
			Expect(derived.Process(ctx, job.ID)).To(Succeed())
		}
	}
	Expect(worker.Process(ctx, id)).To(Succeed())
}

var _ = It("T806EOJ01 owner rejects a finding-linked preparing draft after cancelled saved output and retries a new exact-base successor across restart", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	gen, worker, finding := findingGenerationFixture(f, "disabled", "new_version_proposal")
	for i := 0; i < 100; i++ {
		j, e := f.store.Job(ctx, finding.JobID)
		Expect(e).NotTo(HaveOccurred())
		if j.State == "completed" {
			break
		}
		scanGenerationTurn(f, worker, finding.JobID)
	}
	parent, e := f.store.Job(ctx, finding.JobID)
	Expect(e).NotTo(HaveOccurred())
	Expect(parent.State).To(Equal("completed"))
	input := selectedGeneration(f, finding)
	input.Title = "Controlled EO-J complete retained request"
	base, e := f.store.Version(ctx, *finding.VersionID)
	Expect(e).NotTo(HaveOccurred())
	input.PriorReferences = []domain.ExplanationReference{{VersionID: base.ID, Hash: base.PayloadSHA}}
	rootKey := keyUUID()
	accepted, e := gen.Start(ctx, f.token, rootKey, input)
	Expect(e).NotTo(HaveOccurred())
	root := decoded(GinkgoT(), accepted)
	originalJob, e := f.store.Job(ctx, root["job_id"])
	Expect(e).NotTo(HaveOccurred())
	var originalIntent domain.GenerationIntent
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		originalIntent, e = tx.GenerationIntent(originalJob.ID)
		return e
	})).To(Succeed())

	// GGEN09's ordinary saved-result/preparation cancellation, now admitted with
	// the real selected finding pair. Cancellation itself leaves preparing intact.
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
	_, e = f.auth.CancelJob(ctx, f.token, originalJob.ID, keyUUID())
	Expect(e).NotTo(HaveOccurred())
	stopped := make(chan error, 1)
	go func() { stopped <- provider.StopProviders() }()
	var stop error
	Eventually(stopped, 5*time.Second).Should(Receive(&stop))
	Expect(errors.Is(stop, context.Canceled)).To(BeTrue())
	terminal, e := f.store.Job(ctx, originalJob.ID)
	Expect(e).NotTo(HaveOccurred())
	Expect(terminal.State).To(Equal("cancelled"))
	Expect(terminal.CancelRequested).To(BeTrue())
	var saved domain.ProviderAttempt
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		attempts, e := tx.ProviderAttempts(originalJob.ID)
		if e != nil {
			return e
		}
		Expect(attempts).To(HaveLen(1))
		saved = attempts[0]
		Expect(saved.State).To(Equal("result_saved"))
		Expect(saved.ResultHash).NotTo(BeEmpty())
		return nil
	})).To(Succeed())
	preparing, e := f.core.Draft(ctx, f.token, root["draft_id"])
	Expect(e).NotTo(HaveOccurred())
	Expect(preparing.State).To(Equal("preparing"))
	Expect(preparing.Lineage.FindingID).To(Equal(finding.ID))
	Expect(preparing.Lineage.RootDraftID).To(Equal(preparing.ID))
	Expect(preparing.BaseVersionID).To(Equal(finding.VersionID))
	Expect(driver.calls.Load()).To(Equal(int32(1)))
	Expect(rootApplications.Load()).To(BeZero())
	f.reopen(GinkgoT())
	restored, e := f.core.Draft(ctx, f.token, preparing.ID)
	Expect(e).NotTo(HaveOccurred())
	Expect(restored).To(Equal(preparing))
	_, e = f.core.RejectDraft(ctx, f.token, keyUUID(), restored.ID, restored.ETag)
	Expect(e).NotTo(HaveOccurred())
	rejected, e := f.core.Draft(ctx, f.token, restored.ID)
	Expect(e).NotTo(HaveOccurred())
	Expect(rejected.State).To(Equal("rejected"))
	Expect(rejected.Lineage).To(Equal(preparing.Lineage))
	history, e := f.core.DraftHistory(ctx, f.token, rejected.ID, 0)
	Expect(e).NotTo(HaveOccurred())
	Expect(history.Items).To(HaveLen(2))
	Expect([]string{history.Items[0].State, history.Items[1].State}).To(ConsistOf("preparing", "rejected"))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		current, e := tx.Finding(finding.ID)
		if e != nil {
			return e
		}
		input.FindingRevision = &current.Revision
		return nil
	})).To(Succeed())
	retryKey := keyUUID()
	retry, e := gen.Retry(ctx, f.token, retryKey, rejected.ID, rejected.ETag, input)
	Expect(e).NotTo(HaveOccurred())
	next := decoded(GinkgoT(), retry)
	Expect(next["job_id"]).NotTo(Equal(originalJob.ID))
	Expect(next["draft_id"]).NotTo(Equal(rejected.ID))
	nextJob, e := f.store.Job(ctx, next["job_id"])
	Expect(e).NotTo(HaveOccurred())
	Expect(nextJob.State).To(Equal("queued"))
	var originalScope, nextScope domain.ProviderScope
	Expect(json.Unmarshal(originalJob.Scope, &originalScope)).To(Succeed())
	Expect(json.Unmarshal(nextJob.Scope, &nextScope)).To(Succeed())
	var originalTarget, nextTarget map[string]any
	Expect(json.Unmarshal(originalScope.Target, &originalTarget)).To(Succeed())
	Expect(json.Unmarshal(nextScope.Target, &nextTarget)).To(Succeed())
	Expect(originalTarget["operation_id"]).To(Equal(rootKey))
	Expect(nextTarget["operation_id"]).To(Equal(retryKey))
	Expect(retryKey).NotTo(Equal(rootKey), "a new linked retry has its own operation identity")
	delete(originalTarget, "operation_id")
	delete(nextTarget, "operation_id")
	Expect(nextTarget).To(Equal(originalTarget), "every captured target field except the separately asserted new operation key is retained")
	originalScope.Target, nextScope.Target = nil, nil
	Expect(nextScope).To(Equal(originalScope), "full prompt/skill/reference/provider/target semantic request is retained")
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		intent, e := tx.GenerationIntent(nextJob.ID)
		if e != nil {
			return e
		}
		Expect(intent.DocumentID).To(Equal(originalIntent.DocumentID))
		Expect(intent.BaseVersionID).To(Equal(originalIntent.BaseVersionID))
		Expect(intent.Title).To(Equal(originalIntent.Title))
		Expect(intent.SourceSelection).To(Equal(originalIntent.SourceSelection))
		Expect(intent.PriorReferences).To(Equal(originalIntent.PriorReferences))
		Expect(intent.PriorReferences).To(HaveLen(1))
		Expect(intent.Link.RootDraftID).To(Equal(rejected.ID))
		Expect(intent.Link.PredecessorDraftID).To(Equal(&rejected.ID))
		Expect(intent.Link.AdmissionKind).To(Equal("owner_retry"))
		attempts, e := tx.ProviderAttempts(nextJob.ID)
		Expect(attempts).To(BeEmpty(), "admission does not fabricate a dispatch")
		return e
	})).To(Succeed())
	continued := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: apply}
	DeferCleanup(func() { Expect(continued.StopProviders()).To(Succeed()) })
	Expect(continued.Process(ctx, originalJob.ID)).To(Succeed())
	Expect(driver.calls.Load()).To(Equal(int32(1)))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		return f.core.ApplyGeneration(tx, saved)
	})).To(MatchError(domain.ErrStaleWorker))
	Expect(continued.Process(ctx, nextJob.ID)).To(Succeed())
	successor, e := f.core.Draft(ctx, f.token, next["draft_id"])
	Expect(e).NotTo(HaveOccurred())
	Expect(successor.State).To(Equal("ready"))
	Expect(successor.DocumentID).To(Equal(preparing.DocumentID))
	Expect(successor.BaseVersionID).To(Equal(preparing.BaseVersionID))
	Expect(successor.Lineage.RootDraftID).To(Equal(rejected.ID))
	Expect(successor.Lineage.PredecessorDraftID).To(Equal(&rejected.ID))
	Expect(driver.calls.Load()).To(Equal(int32(2)))
	Expect(rootApplications.Load()).To(BeZero())
	Expect(successorApplications.Load()).To(Equal(int32(1)))
	Expect(continued.StopProviders()).To(Succeed())
	f.reopen(GinkgoT())
	restarted := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: apply}
	DeferCleanup(func() { Expect(restarted.StopProviders()).To(Succeed()) })
	replay, e := gen.Retry(ctx, f.token, retryKey, rejected.ID, rejected.ETag, input)
	Expect(e).NotTo(HaveOccurred())
	Expect(replay).To(Equal(retry))
	after, e := f.core.Draft(ctx, f.token, rejected.ID)
	Expect(e).NotTo(HaveOccurred())
	Expect(after).To(Equal(rejected))
	afterHistory, e := f.core.DraftHistory(ctx, f.token, rejected.ID, 0)
	Expect(e).NotTo(HaveOccurred())
	Expect(afterHistory).To(Equal(history))
	afterSuccessor, e := f.core.Draft(ctx, f.token, successor.ID)
	Expect(e).NotTo(HaveOccurred())
	Expect(afterSuccessor).To(Equal(successor))
	Expect(restarted.Process(ctx, originalJob.ID)).To(Succeed())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		j, e := tx.Job(originalJob.ID)
		if e != nil {
			return e
		}
		Expect(j.State).To(Equal("cancelled"))
		Expect(j.CancelRequested).To(BeTrue())
		attempts, e := tx.ProviderAttempts(j.ID)
		Expect(attempts).To(Equal([]domain.ProviderAttempt{saved}))
		return e
	})).To(Succeed())
	Expect(driver.calls.Load()).To(Equal(int32(2)))
	Expect(rootApplications.Load()).To(BeZero())
	AddReportEntry("EO-J-normal-cancel-reject-retry", map[string]any{"predecessor_job": originalJob.ID, "predecessor_state": "cancelled", "retained_attempt": saved.ID, "retained_state": saved.State, "root_draft": rejected.ID, "successor_job": nextJob.ID, "successor_draft": successor.ID, "fake_dispatches": driver.calls.Load(), "predecessor_applications": rootApplications.Load(), "successor_applications": successorApplications.Load(), "restart_history_equal": true, "native_model_calls": 0})
})
