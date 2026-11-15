package importer_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("Task01102 current finding and locality", Label("persistence"), func() {
	It("AW16 local complete replacement preserves finding lineage and rechecks owner authority before and during capture", func() {
		for _, timing := range []string{"current", "before", "during"} {
			f := newAuthoringFixture()
			gen, worker, finding := findingGenerationFixture(f.fixture, "disabled", "new_document_proposal")
			released, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "release", WorkID: f.view.WorkID, Precondition: &f.view.Precondition})
			Expect(e).To(Succeed())
			Expect(json.Unmarshal(released.Body, &f.view)).To(Succeed())
			precondition := f.view.Precondition
			input := selectedGeneration(f.fixture, finding)
			input.WorkspaceUpdate = &precondition
			operation := key(GinkgoT())
			input.ValidateWorkspace = func(c context.Context, tx app.WriteTx, p *domain.WorkspaceUpdate) error {
				_, e := importer.CaptureWorkspaceUpdate(c, tx, f.token, f.a, p)
				return e
			}
			input.BindWorkspace = func(c context.Context, tx app.WriteTx, g domain.GenerationIntent) (*domain.WorkspaceUpdate, error) {
				return f.a.BindGeneration(c, tx, f.token, operation, g)
			}
			_, e = gen.Start(ctx, f.token, operation, input)
			Expect(e).To(Succeed())
			links := c01Links(f.fixture, finding.JobID)
			Expect(links).To(HaveLen(1))
			driver := &generationDriver{data: generationArchive()}
			coordinator := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
			Expect(coordinator.Process(ctx, links[0].JobID)).To(Succeed())
			c01CompleteScan(f.fixture, worker, finding.JobID)
			selected, e := f.core.Draft(ctx, f.token, links[0].DraftID)
			Expect(e).To(Succeed())
			opened, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "open", WorkID: f.view.WorkID})
			Expect(e).To(Succeed())
			Expect(json.Unmarshal(opened.Body, &f.view)).To(Succeed())
			f.write("overview.html", "explicit owner complete replacement")
			if timing == "before" {
				c01Invalidate(f.fixture, finding, "owner")
			}
			if timing == "during" {
				f.core.Bytes = &authoringBytes{Bytes: f.store, change: func() { c01Invalidate(f.fixture, finding, "owner") }}
			}
			r, e := f.submit(key(GinkgoT()))
			if timing == "current" {
				Expect(e).To(Succeed())
				replacement := f.saved(r)
				Expect(replacement.ID).To(Equal(selected.ID))
				Expect(replacement.Lineage).To(Equal(selected.Lineage))
				Expect(replacement.CandidateOrigin).To(Equal("local_authoring"))
				_, e = f.core.PublishDraft(ctx, f.token, key(GinkgoT()), replacement.ID, replacement.ETag)
				Expect(e).To(Succeed())
			} else {
				Expect(e).To(HaveOccurred())
				retained, e := f.core.Draft(ctx, f.token, selected.ID)
				Expect(e).To(Succeed())
				Expect(retained).To(Equal(selected))
			}
			bytes, e := os.ReadFile(filepath.Join(f.view.AbsolutePath, "overview.html"))
			Expect(e).To(Succeed())
			Expect(string(bytes)).To(Equal("explicit owner complete replacement"))
			Expect(driver.calls.Load()).To(Equal(int32(1)))
		}
	})
	It("AW17 config/locality change during managed tree preparation refuses installation and retains the exact saved candidate", func() {
		f := newAuthoringFixture()
		draft := readyAuthoringManaged(f)
		root := f.view.AbsolutePath
		f.core.Bytes = &authoringReadBytes{Bytes: f.store, change: func() {
			c01Config(f.fixture, func(value map[string]any) {
				value["projects"].(map[string]any)[f.project] = map[string]any{"sources": []domain.ManagedSourceMapping{{SourceID: "now-contained", Kind: "files", RootPath: root, RetentionMode: "reference_only", ProviderIDs: []string{}}}}
			})
		}}
		_, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "materialize", WorkID: f.view.WorkID, Precondition: &f.view.Precondition, CandidateID: draft.ID, CandidateRevision: draft.Revision})
		Expect(e).To(MatchError(domain.ErrPrecondition))
		entries, e := os.ReadDir(root)
		Expect(e).To(Succeed())
		Expect(entries).To(BeEmpty())
		same, e := f.core.Draft(ctx, f.token, draft.ID)
		Expect(e).To(Succeed())
		Expect(same).To(Equal(draft))
	})
})
