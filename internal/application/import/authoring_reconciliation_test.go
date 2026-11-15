package importer_test

import (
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

func externalAuthoringVersion(f *authoringFixture, document, base, content string) string {
	upload := f.sealed(GinkgoT(), &document, content)
	response, e := f.core.Import(ctx, f.token, key(GinkgoT()), importer.ImportRequest{UploadID: upload, DocumentPresent: true, DocumentID: &document, BasePresent: true, BaseVersionID: &base})
	Expect(e).To(Succeed())
	job := decoded(GinkgoT(), response)["job_id"]
	Expect(f.core.Process(ctx, job)).To(Succeed())
	current, e := f.store.Document(ctx, document)
	Expect(e).To(Succeed())
	Expect(current.LatestVersionID).NotTo(Equal(base))
	return current.LatestVersionID
}

var _ = Describe("Task01102 explicit reconciliation", Label("persistence"), func() {
	It("AW39 independent finding-bound publication preserves exact stale local candidate until explicit resolution on the same document", func() {
		f := newAuthoringFixture()
		gen, worker, finding := findingGenerationFixture(f.fixture, "disabled", "new_version_proposal")
		opened, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "open", ProjectID: f.project, DocumentID: finding.DocumentID})
		Expect(e).To(Succeed())
		Expect(json.Unmarshal(opened.Body, &f.view)).To(Succeed())
		f.write("hello.html", "old-base candidate")
		originalOperation := key(GinkgoT())
		r, e := f.submit(originalOperation)
		Expect(e).To(Succeed())
		local := f.saved(r)
		before := authoringFileBytes(f.fixture, authoringCandidateSet(f, local.ID))
		_, e = gen.Start(ctx, f.token, key(GinkgoT()), selectedGeneration(f.fixture, finding))
		Expect(e).To(Succeed())
		links := c01Links(f.fixture, finding.JobID)
		Expect(links).To(HaveLen(1))
		driver := &generationDriver{data: generationArchive()}
		coordinator := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
		Expect(coordinator.Process(ctx, links[0].JobID)).To(Succeed())
		c01CompleteScan(f.fixture, worker, finding.JobID)
		independent, e := f.core.Draft(ctx, f.token, links[0].DraftID)
		Expect(e).To(Succeed())
		_, e = f.core.PublishDraft(ctx, f.token, key(GinkgoT()), independent.ID, independent.ETag)
		Expect(e).To(Succeed())
		f.view = releaseAuthoring(f, f.view)
		reopen := importer.AuthoringRequest{Action: "reopen", WorkID: f.view.WorkID, Precondition: &f.view.Precondition}
		_, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, reopen)
		Expect(e).To(MatchError(importer.ErrVersionConflict))
		same, e := f.core.Draft(ctx, f.token, local.ID)
		Expect(e).To(Succeed())
		Expect(same).To(Equal(local))
		Expect(authoringFileBytes(f.fixture, authoringCandidateSet(f, local.ID))).To(Equal(before))
		_, e = f.core.RejectDraft(ctx, f.token, key(GinkgoT()), local.ID, local.ETag)
		Expect(e).To(Succeed())
		r, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, reopen)
		Expect(e).To(Succeed())
		Expect(json.Unmarshal(r.Body, &f.view)).To(Succeed())
		Expect(f.view.DocumentID).To(Equal(finding.DocumentID))
		published, e := f.core.Draft(ctx, f.token, independent.ID)
		Expect(e).To(Succeed())
		Expect(f.view.BaseVersionID).To(Equal(published.PublishedVersionID))
		Expect(driver.calls.Load()).To(Equal(int32(1)))
		original, e := f.auth.Operation(ctx, f.token, originalOperation)
		Expect(e).To(Succeed())
		Expect(original.Response.Status).To(Equal(200))
	})
	for _, state := range []string{"ready-held", "ready-released", "published-held", "published-released"} {
		It("AW31 "+state+" external publication retains old candidate and recovers the same binding explicitly", func() {
			f := newAuthoringFixture()
			f.write("hello.html", "exact first")
			receipt := key(GinkgoT())
			response, e := f.submit(receipt)
			Expect(e).To(Succeed())
			first := f.saved(response)
			_, e = f.core.PublishDraft(ctx, f.token, key(GinkgoT()), first.ID, first.ETag)
			Expect(e).To(Succeed())
			taken, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "takeover", WorkID: f.view.WorkID})
			Expect(e).To(Succeed())
			Expect(json.Unmarshal(taken.Body, &f.view)).To(Succeed())
			f.write("hello.html", "exact retained candidate")
			response, e = f.submit(key(GinkgoT()))
			Expect(e).To(Succeed())
			candidate := f.saved(response)
			if state == "published-held" || state == "published-released" {
				_, e = f.core.PublishDraft(ctx, f.token, key(GinkgoT()), candidate.ID, candidate.ETag)
				Expect(e).To(Succeed())
				taken, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "takeover", WorkID: f.view.WorkID})
				Expect(e).To(Succeed())
				Expect(json.Unmarshal(taken.Body, &f.view)).To(Succeed())
			}
			if state == "ready-released" || state == "published-released" {
				f.view = releaseAuthoring(f, f.view)
			}
			old := authoringBinding(f, f.view.WorkID)
			original, e := f.core.Draft(ctx, f.token, candidate.ID)
			Expect(e).To(Succeed())
			history, e := f.core.DraftHistory(ctx, f.token, candidate.ID, 0)
			Expect(e).To(Succeed())
			savedReceipt := responseForReceipt(f, receipt)
			latest := externalAuthoringVersion(f, *old.DocumentID, *old.BaseVersionID, "independent latest")
			tree, e := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
			Expect(e).To(Succeed())
			if !old.Released {
				f.view = releaseAuthoring(f, f.view)
			}
			Expect(f.view.WorkID).To(Equal(old.ID))
			reopen := importer.AuthoringRequest{Action: "reopen", WorkID: old.ID, Precondition: &f.view.Precondition}
			if state == "ready-held" || state == "ready-released" {
				_, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, reopen)
				Expect(e).To(MatchError(importer.ErrVersionConflict))
				current, e := f.core.Draft(ctx, f.token, candidate.ID)
				Expect(e).To(Succeed())
				Expect(current).To(Equal(original))
				h, e := f.core.DraftHistory(ctx, f.token, candidate.ID, 0)
				Expect(e).To(Succeed())
				Expect(h).To(Equal(history))
				digest, e := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
				Expect(e).To(Succeed())
				Expect(digest).To(Equal(tree))
				_, e = f.core.RejectDraft(ctx, f.token, key(GinkgoT()), candidate.ID, original.ETag)
				Expect(e).To(Succeed())
			}
			response, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, reopen)
			Expect(e).To(Succeed())
			Expect(json.Unmarshal(response.Body, &f.view)).To(Succeed())
			Expect(f.view.WorkID).To(Equal(old.ID))
			Expect(*f.view.DocumentID).To(Equal(*old.DocumentID))
			Expect(*f.view.BaseVersionID).To(Equal(latest))
			bytes, e := os.ReadFile(filepath.Join(f.view.AbsolutePath, "hello.html"))
			Expect(e).To(Succeed())
			Expect(string(bytes)).To(Equal("independent latest"))
			originalReceipt, e := f.auth.Operation(ctx, f.token, receipt)
			Expect(e).To(Succeed())
			Expect(originalReceipt.Response.Body).To(Equal(savedReceipt))
			f.write("hello.html", "third authored revision")
			response, e = f.submit(key(GinkgoT()))
			Expect(e).To(Succeed())
			next := f.saved(response)
			_, e = f.core.PublishDraft(ctx, f.token, key(GinkgoT()), next.ID, next.ETag)
			Expect(e).To(Succeed())
			current, e := f.store.Document(ctx, *old.DocumentID)
			Expect(e).To(Succeed())
			Expect(current.LatestVersionID).NotTo(Equal(latest))
		})
	}
	It("AW33 missing issued root refuses open and takeover then explicit released reopen restores exact saved candidate", func() {
		f := newAuthoringFixture()
		f.write("nested/saved.html", "saved exact")
		response, e := f.submit(key(GinkgoT()))
		Expect(e).To(Succeed())
		candidate := f.saved(response)
		f.view = releaseAuthoring(f, f.view)
		before := authoringBinding(f, f.view.WorkID)
		Expect(os.RemoveAll(f.view.AbsolutePath)).To(Succeed())
		for _, action := range []string{"open", "takeover"} {
			_, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: action, WorkID: f.view.WorkID})
			Expect(e).To(MatchError(domain.ErrReconciliation))
			Expect(authoringBinding(f, before.ID)).To(Equal(before))
			_, e = os.Stat(f.view.AbsolutePath)
			Expect(os.IsNotExist(e)).To(BeTrue())
		}
		response, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "reopen", WorkID: before.ID})
		Expect(e).To(Succeed())
		Expect(json.Unmarshal(response.Body, &f.view)).To(Succeed())
		bytes, e := os.ReadFile(filepath.Join(f.view.AbsolutePath, "nested/saved.html"))
		Expect(e).To(Succeed())
		Expect(string(bytes)).To(Equal("saved exact"))
		saved, e := f.core.Draft(ctx, f.token, candidate.ID)
		Expect(e).To(Succeed())
		Expect(saved).To(Equal(candidate))
	})
	It("AW34 exact binding survives removal of historical caller while current caller remains verified", func() {
		f := newAuthoringFixture()
		old := f.view
		Expect(os.Remove(f.checkout)).To(Succeed())
		f.checkout = GinkgoT().TempDir()
		response, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "show", WorkID: old.WorkID})
		Expect(e).To(Succeed())
		Expect(json.Unmarshal(response.Body, &f.view)).To(Succeed())
		Expect(f.view).To(Equal(old))
		f.view = releaseAuthoring(f, f.view)
		response, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "reopen", WorkID: old.WorkID, Precondition: &f.view.Precondition})
		Expect(e).To(Succeed())
	})
})

func authoringCandidateSet(f *authoringFixture, id string) string {
	var candidate domain.Draft
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; candidate, e = tx.Draft(id); return e })).To(Succeed())
	return candidate.ContentSetID
}

func responseForReceipt(f *authoringFixture, operation string) []byte {
	r, e := f.auth.Operation(ctx, f.token, operation)
	Expect(e).To(Succeed())
	return r.Response.Body
}
