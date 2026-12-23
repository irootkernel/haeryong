package source_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	appauth "haeryong.local/haeryong/internal/application/auth"
	generation "haeryong.local/haeryong/internal/application/generation"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/skills"
)

var errGenerationAuditFailure = errors.New("controlled final generation audit failure")

type generationAuditFaultStore struct {
	app.Store
	failFinal atomic.Bool
}

type generationAuditFaultTx struct {
	app.WriteTx
	owner *generationAuditFaultStore
}

func (s *generationAuditFaultStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.Store.Write(ctx, func(tx app.WriteTx) error { return fn(generationAuditFaultTx{tx, s}) })
}

func (t generationAuditFaultTx) RecordProviderTransport(id string, v domain.ProviderTransport) error {
	if t.owner.failFinal.Load() && v.FinishedAt != "" {
		return errGenerationAuditFailure
	}
	return t.WriteTx.RecordProviderTransport(id, v)
}

type generationTransportDriver struct {
	store       app.Store
	calls       atomic.Int32
	expectedRef *domain.GenerationReference
	files       map[string]string
}

func (d *generationTransportDriver) Execute(ctx context.Context, a domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	if e := send(); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	d.calls.Add(1)
	owned, e := skills.Owned()
	Expect(e).NotTo(HaveOccurred())
	var job domain.Job
	job, e = d.store.Job(ctx, a.JobID)
	Expect(e).NotTo(HaveOccurred())
	var scope domain.ProviderScope
	Expect(json.Unmarshal(job.Scope, &scope)).To(Succeed())
	var refs []domain.GenerationReference
	if d.expectedRef != nil {
		Expect(scope.Invocation.Generation.References).To(Equal([]domain.GenerationReference{*d.expectedRef}))
		refs = []domain.GenerationReference{*d.expectedRef}
	}
	observed := make([]domain.ProviderInput, 0, len(inputs))
	for _, in := range inputs {
		in.ObservedOrigin = "daemon_supplied"
		observed = append(observed, in)
	}
	if e := ack(work.ProviderProgress{RequestID: "pipeline-turn", SessionID: "pipeline-thread", Observed: observed}); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	files := d.files
	if len(files) == 0 {
		files = map[string]string{
			"read.html":        `<a href="nested/next.html">complete explanation</a><script src="app.js"></script>`,
			"nested/next.html": `<html>nested explanation</html>`,
			"app.js":           `globalThis.retained=true`,
		}
	}
	archive := buildZipBytes(files, "empty")
	now := "2026-12-08T09:00:02Z"
	binarySHA := codex.Declaration().BinarySHA
	if binarySHA == "" {
		binarySHA = strings.Repeat("a", 64)
	}
	transport := &domain.ProviderTransport{
		Provider:      "codex",
		Version:       "0.164.0",
		BinarySHA:     binarySHA,
		PreparedAt:    "2026-12-08T09:00:00Z",
		AcceptedAt:    "2026-12-08T09:00:01Z",
		FinishedAt:    now,
		AuthMode:      "chatgpt",
		Approval:      "never",
		Sandbox:       "workspace-write",
		CWD:           "/mem/provider-cwd/" + a.ID,
		LocalClosed:   true,
		CleanupState:  "drained",
		CleanupReason: "natural_exit",
		Generation: &domain.GenerationTransport{
			Format:                  "directory_zip",
			SkillSHA:                owned.SHA256,
			SkillVersion:            owned.Version,
			AdmittedSkillPath:       "/mem/skills/use-haeryong/SKILL.md",
			NativeSkillPath:         "/mem/provider-cwd/" + a.ID + "/.agents/skills/use-haeryong/SKILL.md",
			OutputDirectory:         "/mem/provider-cwd/" + a.ID + "/result",
			SkillDiscovered:         true,
			SkillInputAcknowledged:  true,
			Prompt:                  scope.Invocation.PromptRef,
			PromptInputAcknowledged: true,
			References:              refs,
			ReferencesAcknowledged:  len(refs) > 0,
			PublicFinalSHA:          strings.Repeat("b", 64),
			PublicFinalSize:         int64(len("Native directory ready")),
			CapturedAt:              now,
		},
	}
	return work.ProviderOutcome{
		State:              "result_saved",
		CompletionObserved: true,
		LocalClosed:        true,
		RequestID:          "pipeline-turn",
		SessionID:          "pipeline-thread",
		Transport:          transport,
		Body:               io.NopCloser(bytes.NewReader(archive)),
	}, nil
}
func (*generationTransportDriver) Cancel(context.Context, domain.ProviderAttempt) error { return nil }
func (*generationTransportDriver) Reconcile(context.Context, domain.ProviderAttempt, bool) (work.ProviderOutcome, error) {
	return work.ProviderOutcome{State: "outcome_unknown", LocalClosed: true}, nil
}

var _ = Describe("generation, provider coordinator, importer, and query composition", Label("integration"), func() {
	It("GGEN16 selected immutable explanation context is delivered and acknowledged separately from source inputs and resolves via query", func() {
		ctx := context.Background()
		f, _, _ := managedFixture("selected_snapshot")
		ref := publishedGenerationContext(f)
		core := generationService(f)
		input := generation.Request{
			ProjectID:       f.project,
			DocumentPresent: true,
			ProviderID:      "codex",
			Intent:          "publish",
			Prompt:          strings.Repeat("Use the selected prior explanation as context, retaining unknown source basis. ", 128),
			PriorReferences: []domain.ExplanationReference{ref},
		}
		r, e := core.Start(ctx, f.token, sid(), input)
		Expect(e).NotTo(HaveOccurred())
		job, _ := generatedIDs(r)
		var reference domain.GenerationReference
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			g, e := tx.GenerationIntent(job)
			if e != nil {
				return e
			}
			Expect(g.PriorReferences).To(HaveLen(1))
			reference = g.PriorReferences[0]
			Expect(reference.ExplanationReference).To(Equal(ref))
			return nil
		})).To(Succeed())
		driver := &generationTransportDriver{
			store:       f.store,
			expectedRef: &reference,
			files: map[string]string{
				"read.html":        `<a href="nested/next.html">complete explanation</a><script src="app.js"></script>`,
				"nested/next.html": `<html>nested explanation</html>`,
				"app.js":           `globalThis.retained=true`,
			},
		}
		imports := importer.New(f.store, f.auth, f.store, staging.New())
		p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: imports.PrepareGeneration, Apply: imports.ApplyGeneration}
		Expect(p.Process(ctx, job)).To(Succeed())
		j, e := f.store.Job(ctx, job)
		Expect(e).NotTo(HaveOccurred())
		Expect(j.State).To(Equal("completed"))
		var scope domain.ProviderScope
		Expect(json.Unmarshal(j.Scope, &scope)).To(Succeed())
		Expect(scope.ReadIDs).To(BeEmpty())
		Expect(scope.TargetSetID).To(BeEmpty())
		var producedVersion string
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			attempts, e := tx.ProviderAttempts(job)
			if e != nil {
				return e
			}
			Expect(attempts).To(HaveLen(1))
			a := attempts[0]
			Expect(a.State).To(Equal("result_saved"))
			Expect(a.Transport.Generation.ReferencesAcknowledged).To(BeTrue())
			Expect(a.Transport.Generation.References).To(Equal([]domain.GenerationReference{reference}))
			Expect(a.Transport.Generation.PromptInputAcknowledged).To(BeTrue())
			inputs, e := tx.ProviderInputs(a.ID)
			if e != nil {
				return e
			}
			Expect(inputs).To(BeEmpty())
			g, e := tx.GenerationIntent(job)
			if e != nil {
				return e
			}
			v, e := tx.PublishedVersion(g.VersionID)
			if e != nil {
				return e
			}
			Expect(v.SourceBasis).To(Equal("unverified"))
			producedVersion = v.ID
			return nil
		})).To(Succeed())
		q := query.New(f.store, f.auth, f.store)
		Expect(q.ReadFile(ctx, f.token, producedVersion, "nested/next.html", false, func(file query.ResolvedFile, r io.ReadSeeker) error {
			data, e := io.ReadAll(r)
			Expect(string(data)).To(ContainSubstring("nested explanation"))
			Expect(file.ResolvedPath).To(Equal("nested/next.html"))
			return e
		})).To(Succeed())
	})

	It("GGEN17 prior-context authority uses captured and current exact version scope independently of source.read and accepted bearer expiry", func() {
		for _, mode := range []string{"version-revoked", "source-read-removed", "expired"} {
			ctx := context.Background()
			f, _, _ := managedFixture("selected_snapshot")
			ref := publishedGenerationContext(f)
			token, principal, expiry := generationWorkflow(f, ref.VersionID)
			core := generationService(f)
			input := generation.Request{ProjectID: f.project, DocumentPresent: true, ProviderID: "codex", Intent: "draft", Prompt: "Use the selected explanation only", PriorReferences: []domain.ExplanationReference{ref}}
			wrong := input
			wrong.PriorReferences = append([]domain.ExplanationReference{}, input.PriorReferences...)
			wrong.PriorReferences[0].Hash = strings.Repeat("0", 64)
			_, e := core.Start(ctx, token, sid(), wrong)
			Expect(e).To(HaveOccurred())
			r, e := core.Start(ctx, token, sid(), input)
			Expect(e).NotTo(HaveOccurred())
			job, _ := generatedIDs(r)
			switch mode {
			case "version-revoked":
				principal.Scope.VersionIDs = nil
			case "source-read-removed":
				principal.Scope.Actions = []string{"generation.request", "project.read", "version.read"}
			case "expired":
				f.auth.Now = func() time.Time { return expiry.Add(time.Second) }
			}
			if mode != "expired" {
				Expect(f.store.Write(ctx, func(tx app.WriteTx) error { return tx.PutWorkflowPrincipal(principal) })).To(Succeed())
			}
			imports := importer.New(f.store, f.auth, f.store, staging.New())
			driver := &admittedDirectoryDriver{f: f}
			p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: imports.PrepareGeneration, Apply: imports.ApplyGeneration}
			e = p.Process(ctx, job)
			if mode == "version-revoked" {
				Expect(e).To(HaveOccurred())
				Expect(driver.calls).To(BeZero())
			} else {
				Expect(e).NotTo(HaveOccurred())
				Expect(driver.calls).To(Equal(1))
			}
		}
	})

	It("GGEN20 cancelled queued or failed-capture admission releases temporary request pins without creating source input facts", func() {
		for _, selected := range []bool{false, true} {
			ctx := context.Background()
			f, _, sourceID := managedFixture("selected_snapshot")
			core := generationService(f)
			input := generation.Request{ProjectID: f.project, DocumentPresent: true, ProviderID: "codex", Intent: "draft", Prompt: "Unique retained request " + sid()}
			if selected {
				input.Sources = managedRequest(sourceID, "missing-source.txt")
			}
			response, e := core.Start(ctx, f.token, sid(), input)
			Expect(e).NotTo(HaveOccurred())
			job, _ := generatedIDs(response)
			j, e := f.store.Job(ctx, job)
			Expect(e).NotTo(HaveOccurred())
			if selected {
				Expect(j.State).To(Equal("paused"))
			} else {
				Expect(j.State).To(Equal("queued"))
			}
			countPins := func() int {
				n := 0
				for _, p := range f.store.Ops.Pins {
					if p.Kind == "job_input" && p.OwnerID == job {
						n++
					}
				}
				return n
			}
			Expect(countPins()).To(Equal(1))
			Expect(f.store.Source.JobInputs[job]).To(BeEmpty())
			_, e = f.auth.CancelJob(ctx, f.token, job, sid())
			Expect(e).NotTo(HaveOccurred())
			j, e = f.store.Job(ctx, job)
			Expect(e).NotTo(HaveOccurred())
			Expect(j.State).To(Equal("cancelled"))
		}
	})

	It("C04COMPOSE1 preserves saved whole tree across selective final audit failure, store reopen, and no-Execute publication", func() {
		ctx := context.Background()
		f, root, id := managedFixture("selected_snapshot")
		f.files.set(root, "readme.txt", []byte("exact source delivered to controlled peer"))
		input := generationInput(f, id)
		input.Intent = "publish"
		response, e := generationService(f).Start(ctx, f.token, sid(), input)
		Expect(e).NotTo(HaveOccurred())
		job, _ := generatedIDs(response)
		faultStore := &generationAuditFaultStore{Store: f.store}
		faultStore.failFinal.Store(true)
		driver := &generationTransportDriver{store: faultStore}
		imports := importer.New(faultStore, f.auth, f.store, staging.New())
		p := &work.ProviderCoordinator{Store: faultStore, Bytes: f.store, Driver: driver, Prepare: imports.PrepareGeneration, Apply: imports.ApplyGeneration}
		Expect(p.Process(ctx, job)).To(MatchError(errGenerationAuditFailure))
		var attempt domain.ProviderAttempt
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			rows, e := tx.ProviderAttempts(job)
			if e != nil {
				return e
			}
			Expect(rows).To(HaveLen(1))
			attempt = rows[0]
			return nil
		})).To(Succeed())
		Expect(attempt.State).To(Equal("result_saved"))
		Expect(attempt.ResultHash).NotTo(BeEmpty())
		Expect(work.ProviderRestartDiagnostics(p.StopProviders())).To(BeTrue())
		j, e := f.store.Job(ctx, job)
		Expect(e).NotTo(HaveOccurred())
		Expect(j.State).To(Equal("paused"))
		Expect(j.Error).To(Equal("provider_accounting_unavailable"))
		// Simulate reopen and continue without Driver (zero Execute).
		f.store.SimulateRestart()
		faultStore.failFinal.Store(false)
		j, e = f.store.Job(ctx, job)
		Expect(e).NotTo(HaveOccurred())
		_, e = f.auth.ResumeJob(ctx, f.token, job, sid(), appauth.JobETag(j), appauth.ResumeJobRequest{Decision: "continue", ExpectedGeneration: j.AttemptGeneration})
		Expect(e).NotTo(HaveOccurred())
		reopenedImports := importer.New(f.store, f.auth, f.store, staging.New())
		current := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Prepare: reopenedImports.PrepareGeneration, Apply: reopenedImports.ApplyGeneration}
		Expect(current.Process(ctx, job)).To(Succeed())
		j, e = f.store.Job(ctx, job)
		Expect(e).NotTo(HaveOccurred())
		Expect(j.State).To(Equal("completed"))
		var result struct {
			Version  string `json:"version_id"`
			Document string `json:"document_id"`
		}
		Expect(json.Unmarshal(j.Result, &result)).To(Succeed())
		Expect(result.Version).NotTo(BeEmpty())
		q := query.New(f.store, f.auth, f.store)
		Expect(q.ReadFile(ctx, f.token, result.Version, "nested/next.html", false, func(_ query.ResolvedFile, r io.ReadSeeker) error {
			b, e := io.ReadAll(r)
			Expect(string(b)).To(ContainSubstring("nested explanation"))
			return e
		})).To(Succeed())
		review, e := q.ReviewGet(ctx, f.token, result.Version)
		Expect(e).NotTo(HaveOccurred())
		Expect(review.Value.State).To(Equal("unreviewed"))
		Expect(driver.calls.Load()).To(Equal(int32(1)))
	})

	It("T4R3PREP01 typed prepared generation retry refuses before assignment while exact saved continuation and a new linked request remain usable", func() {
		ctx := context.Background()
		f, _, _ := managedFixture("selected_snapshot")
		ref := publishedGenerationContext(f)
		base, e := f.store.Version(ctx, ref.VersionID)
		Expect(e).NotTo(HaveOccurred())
		core := generationService(f)
		input := generation.Request{ProjectID: f.project, DocumentPresent: true, DocumentID: &base.DocumentID, BasePresent: true, BaseVersionID: &base.ID, ProviderID: "codex", Intent: "publish", Prompt: "An explicit publication retaining its original captured base"}
		accepted, e := core.Start(ctx, f.token, sid(), input)
		Expect(e).NotTo(HaveOccurred())
		job, draftID := generatedIDs(accepted)
		newer, e := core.Start(ctx, f.token, sid(), input)
		Expect(e).NotTo(HaveOccurred())
		newerJob, _ := generatedIDs(newer)
		imports := importer.New(f.store, f.auth, f.store, staging.New())
		winning := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: &admittedDirectoryDriver{f: f}, Prepare: imports.PrepareGeneration, Apply: imports.ApplyGeneration}
		Expect(winning.Process(ctx, newerJob)).To(Succeed())
		driver := &admittedDirectoryDriver{f: f}
		coordinator := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: imports.PrepareGeneration, Apply: imports.ApplyGeneration}
		Expect(coordinator.Process(ctx, job)).To(Succeed())
		before, e := f.store.Job(ctx, job)
		Expect(e).NotTo(HaveOccurred())
		Expect(before.State).To(Equal("paused"))
		Expect(before.Error).To(Equal("VERSION_CONFLICT"))
		var original domain.GenerationIntent
		var draft domain.Draft
		var history []domain.Draft
		var attempts []domain.ProviderAttempt
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			var err error
			original, err = tx.GenerationIntent(job)
			if err != nil {
				return err
			}
			Expect(original.PreparedVersion).NotTo(BeNil())
			Expect(original.PreparationAttemptID).NotTo(BeEmpty())
			draft, err = tx.Draft(draftID)
			if err != nil {
				return err
			}
			history, err = tx.DraftHistory(draftID, 0, 64)
			if err != nil {
				return err
			}
			attempts, err = tx.ProviderAttempts(job)
			return err
		})).To(Succeed())
		snapshotPins := func() []string {
			var values []string
			for _, p := range f.store.Ops.Pins {
				values = append(values, p.ID+":"+p.Kind+":"+p.OwnerID+":"+p.Hash)
			}
			sort.Strings(values)
			return values
		}
		originalPins := snapshotPins()
		_, e = f.auth.ResumeJob(ctx, f.token, job, sid(), appauth.JobETag(before), appauth.ResumeJobRequest{ExpectedGeneration: before.AttemptGeneration, Decision: "retry"})
		Expect(e).To(MatchError(domain.ErrTransition))
		after, e := f.store.Job(ctx, job)
		Expect(e).NotTo(HaveOccurred())
		Expect(after).To(Equal(before))
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			current, err := tx.GenerationIntent(job)
			if err != nil {
				return err
			}
			Expect(current).To(Equal(original))
			d, err := tx.Draft(draftID)
			if err != nil {
				return err
			}
			Expect(d).To(Equal(draft))
			h, err := tx.DraftHistory(draftID, 0, 64)
			if err != nil {
				return err
			}
			Expect(h).To(Equal(history))
			a, err := tx.ProviderAttempts(job)
			if err != nil {
				return err
			}
			Expect(a).To(Equal(attempts))
			return nil
		})).To(Succeed())
		Expect(snapshotPins()).To(Equal(originalPins))
		Expect(coordinator.Process(ctx, job)).To(MatchError(domain.ErrTransition))
		Expect(driver.calls).To(Equal(1))
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.ResumeProviderJob(job, before.AttemptGeneration, "continue")
			return err
		})).To(Succeed())
		coordinator.Driver = nil
		Expect(coordinator.Process(ctx, job)).To(Succeed())
		Expect(driver.calls).To(Equal(1))
		after, e = f.store.Job(ctx, job)
		Expect(e).NotTo(HaveOccurred())
		Expect(after.State).To(Equal("paused"))
		Expect(after.Error).To(Equal("VERSION_CONFLICT"))
		current, e := f.store.Document(ctx, base.DocumentID)
		Expect(e).NotTo(HaveOccurred())
		input.BaseVersionID = &current.LatestVersionID
		linked, e := core.Start(ctx, f.token, sid(), input)
		Expect(e).NotTo(HaveOccurred())
		linkedJob, _ := generatedIDs(linked)
		coordinator.Driver = driver
		Expect(coordinator.Process(ctx, linkedJob)).To(Succeed())
		Expect(driver.calls).To(Equal(2))
		final, e := f.store.Job(ctx, linkedJob)
		Expect(e).NotTo(HaveOccurred())
		Expect(final.State).To(Equal("completed"))
	})

	It("T4R3PREP02 a typed generation without prepared candidate can explicitly retry and apply its fresh result", func() {
		ctx := context.Background()
		f, _, _ := managedFixture("selected_snapshot")
		input := generation.Request{ProjectID: f.project, DocumentPresent: true, ProviderID: "codex", Intent: "draft", Prompt: "Retry only a candidate which has not been prepared"}
		response, e := generationService(f).Start(ctx, f.token, sid(), input)
		Expect(e).NotTo(HaveOccurred())
		job, draftID := generatedIDs(response)
		imports := importer.New(f.store, f.auth, f.store, staging.New())
		driver := &admittedDirectoryDriver{f: f}
		controlledPreparation := errors.New("controlled preparation unavailable")
		coordinator := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Apply: imports.ApplyGeneration, Prepare: func(context.Context, domain.ProviderAttempt) error {
			return controlledPreparation
		}}
		preparationError := coordinator.Process(ctx, job)
		Expect(preparationError).To(MatchError(controlledPreparation))
		before, e := f.store.Job(ctx, job)
		Expect(e).NotTo(HaveOccurred())
		Expect(before.State).To(Equal("paused"))
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			g, e := tx.GenerationIntent(job)
			if e != nil {
				return e
			}
			Expect(g.PreparedVersion).To(BeNil())
			d, e := tx.Draft(draftID)
			Expect(d.State).To(Equal("preparing"))
			return e
		})).To(Succeed())
		_, e = f.auth.ResumeJob(ctx, f.token, job, sid(), appauth.JobETag(before), appauth.ResumeJobRequest{ExpectedGeneration: before.AttemptGeneration, Decision: "retry"})
		Expect(e).NotTo(HaveOccurred())
		coordinator.Prepare = imports.PrepareGeneration
		Expect(coordinator.Process(ctx, job)).To(Succeed())
		Expect(driver.calls).To(Equal(2))
		after, e := f.store.Job(ctx, job)
		Expect(e).NotTo(HaveOccurred())
		Expect(after.State).To(Equal("completed"))
	})
})
