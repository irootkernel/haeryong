package importer_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	"haeryong.local/haeryong/internal/application/generation"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/skills"
)

func authoringBinding(f *authoringFixture, id string) domain.AuthoringWork {
	var w domain.AuthoringWork
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; w, e = tx.AuthoringWork(id); return e })).To(Succeed())
	return w
}
func secondAuthoring(f *authoringFixture) importer.AuthoringView {
	response, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "open", ProjectID: f.project})
	Expect(e).To(Succeed())
	var v importer.AuthoringView
	Expect(json.Unmarshal(response.Body, &v)).To(Succeed())
	return v
}
func releaseAuthoring(f *authoringFixture, v importer.AuthoringView) importer.AuthoringView {
	response, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "release", WorkID: v.WorkID, Precondition: &v.Precondition})
	Expect(e).To(Succeed())
	path := v.AbsolutePath
	Expect(json.Unmarshal(response.Body, &v)).To(Succeed())
	v.AbsolutePath = path
	return v
}
func signedAuthoring(f *authoringFixture, generate func(context.Context, string, string, localcontrol.AuthoringInvocation) (domain.Response, error)) func(string, importer.AuthoringRequest) (json.RawMessage, error) {
	endpoint := &localcontrol.HTTP{Auth: f.auth, Authoring: f.a, AuthoringGenerate: generate}
	id, e := endpoint.Start(ctx, f.profile, service.Identity{InstanceID: key(GinkgoT()), LibraryID: f.profile.LibraryID, ProfileID: f.profile.ProfileID, API: service.APIVersion, Storage: service.StorageState{Ready: true}}, 0, func() {})
	Expect(e).To(Succeed())
	DeferCleanup(func() { Expect(endpoint.Close(ctx)).To(Succeed()) })
	return func(operation string, in importer.AuthoringRequest) (json.RawMessage, error) {
		return localcontrol.AuthoringCall(ctx, f.profile, id, f.token, operation, localcontrol.AuthoringInvocation{Request: in, InvocationCheckout: f.checkout})
	}
}
func managedAuthoringCandidate(f *authoringFixture, v *importer.AuthoringView) (domain.DraftView, *authoringManagedDriver) {
	skillRoot, e := filepath.EvalSymlinks(GinkgoT().TempDir())
	Expect(e).To(Succeed())
	skill, owned, e := skills.Materialize(skillRoot)
	Expect(e).To(Succeed())
	gen := generation.New(f.store, f.auth, nil, domain.GenerationInvocation{SkillPath: skill, SkillSHA: owned.SHA256, SkillVersion: owned.Version}, codex.SemanticRequestSHA)
	p := v.Precondition
	input := generation.Request{ProjectID: f.project, DocumentPresent: true, BasePresent: true, Intent: "draft", Prompt: "controlled cross-binding candidate", ProviderID: "codex", Sources: source.CaptureRequest{Selections: []source.CaptureSelection{}}, WorkspaceUpdate: &p}
	input.ValidateWorkspace = func(c context.Context, tx app.WriteTx, p *domain.WorkspaceUpdate) error {
		_, e := importer.CaptureWorkspaceUpdate(c, tx, f.token, f.a, p)
		return e
	}
	operation := key(GinkgoT())
	input.BindWorkspace = func(c context.Context, tx app.WriteTx, g domain.GenerationIntent) (*domain.WorkspaceUpdate, error) {
		return f.a.BindGeneration(c, tx, f.token, operation, g)
	}
	response, e := gen.Start(ctx, f.token, operation, input)
	Expect(e).To(Succeed())
	var accepted struct {
		Job   string `json:"job_id"`
		Draft string `json:"draft_id"`
	}
	Expect(json.Unmarshal(response.Body, &accepted)).To(Succeed())
	var saved domain.GenerationIntent
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; saved, e = tx.GenerationIntent(accepted.Job); return e })).To(Succeed())
	v.Precondition = *saved.WorkspaceUpdate
	driver := &authoringManagedDriver{generationDriver: generationDriver{data: generationArchive()}, f: f.fixture, cwd: GinkgoT().TempDir()}
	coordinator := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(coordinator.Process(ctx, accepted.Job)).To(Succeed())
	draft, e := f.core.Draft(ctx, f.token, accepted.Draft)
	Expect(e).To(Succeed())
	Expect(draft.State).To(Equal("ready"))
	return draft, driver
}
func expectBindingRefusal(e error) {
	var failure *localcontrol.BootstrapError
	Expect(errors.As(e, &failure)).To(BeTrue(), "signed conflicting selector must be refused")
	Expect(failure.Code).To(Equal("PRECONDITION_FAILED"))
}

var _ = Describe("Task01102 exact binding boundary", Label("persistence"), func() {
	for _, transport := range []string{"direct", "signed"} {
		It("AW25 "+transport+" open cannot allocate a new binding using an existing work precondition alone", func() {
			f := newAuthoringFixture()
			f.write("payload.html", "retain original work")
			before := authoringBinding(f, f.view.WorkID)
			parent := filepath.Dir(f.view.AbsolutePath)
			roots, e := os.ReadDir(parent)
			Expect(e).To(Succeed())
			digest, e := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
			Expect(e).To(Succeed())
			tables := []string{"authoring_works", "authoring_operations", "operation_receipts", "documents", "document_versions", "drafts", "jobs", "provider_attempts", "local_draft_intents"}
			counts := map[string]int{}
			for _, table := range tables {
				counts[table] = f.pinCount("SELECT count(*) FROM " + table)
			}
			operation := key(GinkgoT())
			in := importer.AuthoringRequest{Action: "open", ProjectID: f.project, Precondition: &f.view.Precondition}
			if transport == "signed" {
				_, e = signedAuthoring(f, nil)(operation, in)
			} else {
				_, e = f.a.Request(ctx, f.token, operation, f.checkout, in)
			}
			afterRoots, readError := os.ReadDir(parent)
			Expect(readError).To(Succeed())
			afterCounts := map[string]int{}
			for _, table := range tables {
				afterCounts[table] = f.pinCount("SELECT count(*) FROM " + table)
			}
			afterBinding := authoringBinding(f, f.view.WorkID)
			afterDigest, hashError := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
			Expect(hashError).To(Succeed())
			AddReportEntry("unresolved open observation", map[string]any{"accepted": e == nil, "roots_before": len(roots), "roots_after": len(afterRoots), "rows_before": counts, "rows_after": afterCounts, "original_binding_changed": !reflect.DeepEqual(afterBinding, before), "original_tree_changed": afterDigest != digest})
			if transport == "signed" {
				expectBindingRefusal(e)
			} else {
				Expect(e).To(MatchError(domain.ErrPrecondition))
			}
			Expect(afterCounts).To(Equal(counts))
			Expect(afterRoots).To(Equal(roots))
			Expect(afterBinding).To(Equal(before))
			Expect(afterDigest).To(Equal(digest))
			_, e = f.auth.Operation(ctx, f.token, operation)
			Expect(e).To(MatchError(domain.ErrNotFound))

			// Explicit new work has no precondition. Its original acknowledgement
			// still replays after edits, and its receipt rediscovers that binding.
			freshKey := key(GinkgoT())
			freshInput := importer.AuthoringRequest{Action: "open", ProjectID: f.project}
			fresh, e := f.a.Request(ctx, f.token, freshKey, f.checkout, freshInput)
			Expect(e).To(Succeed())
			var opened importer.AuthoringView
			Expect(json.Unmarshal(fresh.Body, &opened)).To(Succeed())
			Expect(opened.WorkID).NotTo(Equal(f.view.WorkID))
			Expect(opened.Precondition.Lease).NotTo(BeEmpty())
			Expect(os.WriteFile(filepath.Join(opened.AbsolutePath, "later.txt"), []byte("after acknowledgement"), 0600)).To(Succeed())
			replay, e := f.a.Request(ctx, f.token, freshKey, f.checkout, freshInput)
			Expect(e).To(Succeed())
			Expect(replay.Body).To(Equal(fresh.Body))
			released := releaseAuthoring(f, opened)
			recovered, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "open", ReceiptID: freshKey, Precondition: &released.Precondition})
			Expect(e).To(Succeed())
			var selected importer.AuthoringView
			Expect(json.Unmarshal(recovered.Body, &selected)).To(Succeed())
			Expect(selected.WorkID).To(Equal(opened.WorkID))
			Expect(authoringBinding(f, f.view.WorkID)).To(Equal(before))
			Expect(f.pinCount("SELECT count(*) FROM authoring_works")).To(Equal(counts["authoring_works"] + 1))
		})
	}

	for _, selector := range []string{"work", "receipt"} {
		It("AW20 signed "+selector+" selection cannot release another pending work precondition", func() {
			f := newAuthoringFixture()
			v1 := releaseAuthoring(f, f.view)
			v2 := releaseAuthoring(f, secondAuthoring(f))
			before1, before2 := authoringBinding(f, v1.WorkID), authoringBinding(f, v2.WorkID)
			call := signedAuthoring(f, nil)
			in := importer.AuthoringRequest{Action: "release", Precondition: &v2.Precondition}
			if selector == "work" {
				in.WorkID = v1.WorkID
			} else {
				in.ReceiptID = f.view.OperationID
			}
			_, e := call(key(GinkgoT()), in)
			after1, after2 := authoringBinding(f, v1.WorkID), authoringBinding(f, v2.WorkID)
			AddReportEntry("cross-binding observation", map[string]any{"accepted": e == nil, "first_changed": after1.Revision != before1.Revision, "second_revision_before": before2.Revision, "second_revision_after": after2.Revision})
			expectBindingRefusal(e)
			Expect(after1).To(Equal(before1))
			Expect(after2).To(Equal(before2))
		})
		It("AW21 signed "+selector+" selection cannot install another pending work saved candidate", func() {
			f := newAuthoringFixture()
			v1 := releaseAuthoring(f, f.view)
			v2 := releaseAuthoring(f, secondAuthoring(f))
			draft, driver := managedAuthoringCandidate(f, &v2)
			before1, before2 := authoringBinding(f, v1.WorkID), authoringBinding(f, v2.WorkID)
			digest1, e := importer.AuthoringDigest(ctx, v1.AbsolutePath)
			Expect(e).To(Succeed())
			digest2, e := importer.AuthoringDigest(ctx, v2.AbsolutePath)
			Expect(e).To(Succeed())
			call := signedAuthoring(f, nil)
			in := importer.AuthoringRequest{Action: "materialize", Precondition: &v2.Precondition, CandidateID: draft.ID, CandidateRevision: draft.Revision}
			if selector == "work" {
				in.WorkID = v1.WorkID
			} else {
				in.ReceiptID = f.view.OperationID
			}
			_, e = call(key(GinkgoT()), in)
			after1, after2 := authoringBinding(f, v1.WorkID), authoringBinding(f, v2.WorkID)
			afterDigest1, hashError := importer.AuthoringDigest(ctx, v1.AbsolutePath)
			Expect(hashError).To(Succeed())
			AddReportEntry("cross-binding observation", map[string]any{"accepted": e == nil, "first_tree_changed": afterDigest1 != digest1, "first_revision_before": before1.Revision, "first_revision_after": after1.Revision, "controlled_execute_calls": driver.calls.Load()})
			expectBindingRefusal(e)
			Expect(after1).To(Equal(before1))
			Expect(after2).To(Equal(before2))
			Expect(afterDigest1).To(Equal(digest1))
			afterDigest2, e := importer.AuthoringDigest(ctx, v2.AbsolutePath)
			Expect(e).To(Succeed())
			Expect(afterDigest2).To(Equal(digest2))
			saved, e := f.core.Draft(ctx, f.token, draft.ID)
			Expect(e).To(Succeed())
			Expect(saved).To(Equal(draft))
			// A refused mixed request does not consume the key; corrected semantics may
			// use a new operation, and its exact receipt replays after later edits.
			in.WorkID = v2.WorkID
			in.ReceiptID = ""
			operation := key(GinkgoT())
			response, e := call(operation, in)
			Expect(e).To(Succeed())
			Expect(os.WriteFile(filepath.Join(v2.AbsolutePath, "later.txt"), []byte("retain"), 0600)).To(Succeed())
			replay, e := call(operation, in)
			Expect(e).To(Succeed())
			Expect(replay).To(Equal(response))
			Expect(filepath.Join(v2.AbsolutePath, "later.txt")).To(BeAnExistingFile())
			Expect(driver.calls.Load()).To(Equal(int32(1)))
		})
	}
	It("AW24 signed document selection cannot release a different pending binding", func() {
		f := newAuthoringFixture()
		document, _ := f.imported(GinkgoT(), f.sealed(GinkgoT(), nil, "existing document"), key(GinkgoT()))
		response, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "open", ProjectID: f.project, DocumentID: &document})
		Expect(e).To(Succeed())
		var existing importer.AuthoringView
		Expect(json.Unmarshal(response.Body, &existing)).To(Succeed())
		existing = releaseAuthoring(f, existing)
		other := releaseAuthoring(f, secondAuthoring(f))
		beforeExisting, beforeOther := authoringBinding(f, existing.WorkID), authoringBinding(f, other.WorkID)
		call := signedAuthoring(f, nil)
		_, e = call(key(GinkgoT()), importer.AuthoringRequest{Action: "release", DocumentID: &document, Precondition: &other.Precondition})
		expectBindingRefusal(e)
		Expect(authoringBinding(f, existing.WorkID)).To(Equal(beforeExisting))
		Expect(authoringBinding(f, other.WorkID)).To(Equal(beforeOther))
	})
	It("AW22 direct trusted submit refuses conflicting supplied binding selectors before saving a candidate", func() {
		f := newAuthoringFixture()
		other := secondAuthoring(f)
		before := authoringBinding(f, other.WorkID)
		digest, e := importer.AuthoringDigest(ctx, other.AbsolutePath)
		Expect(e).To(Succeed())
		documentSelector := key(GinkgoT())
		for _, selectors := range []importer.AuthoringRequest{
			{WorkID: f.view.WorkID}, {ReceiptID: f.view.OperationID}, {ProjectID: key(GinkgoT())}, {DocumentID: &documentSelector},
		} {
			selectors.Action, selectors.Precondition, selectors.SubmittedDigest = "submit", &other.Precondition, digest
			_, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, selectors)
			AddReportEntry("cross-binding observation", map[string]any{"accepted": e == nil, "draft_after": authoringBinding(f, other.WorkID).DraftID})
			Expect(e).To(MatchError(domain.ErrPrecondition))
			Expect(authoringBinding(f, other.WorkID)).To(Equal(before))
		}
	})
	It("AW23 signed generation refuses conflicting selection before invoking the trusted generation callback", func() {
		f := newAuthoringFixture()
		other := releaseAuthoring(f, secondAuthoring(f))
		calls := 0
		call := signedAuthoring(f, func(context.Context, string, string, localcontrol.AuthoringInvocation) (domain.Response, error) {
			calls++
			return domain.Response{Status: 200, Body: []byte("{}")}, nil
		})
		_, e := call(key(GinkgoT()), importer.AuthoringRequest{Action: "generate", WorkID: f.view.WorkID, Precondition: &other.Precondition})
		AddReportEntry("cross-binding observation", map[string]any{"accepted": e == nil, "callback_calls": calls})
		expectBindingRefusal(e)
		Expect(calls).To(BeZero())
	})
})
