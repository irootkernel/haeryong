package importer_test

import (
	"encoding/json"
	"io"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
)

var _ = It("Task01102 AW19 local ready candidate uses real isolated Preview and public Replace while stale candidate bases cannot silently rebase or allocate after Publish", Label("persistence"), func() {
	f := newAuthoringFixture()
	f.write("read.html", "<h1>local complete candidate</h1>")
	f.write("assets/app.js", "globalThis.local=true")
	operation := key(GinkgoT())
	first, e := f.submit(operation)
	Expect(e).To(Succeed())
	draft := f.saved(first)
	renderer, handler := draftReadHTTP(f.fixture)
	delivery := draftReadOpen(handler, f.token, draft, key(GinkgoT()))
	frame, cookie := draftReadFrame(renderer, delivery)
	Expect(draftReadAsset(frame, delivery, cookie).Body.String()).To(Equal("globalThis.local=true"))
	Expect(f.core.ReadDraftFile(ctx, f.token, draft.ID, draft.Revision, "read.html", func(_ importer.ResolvedDraftFile, r io.ReadSeeker) error {
		bytes, e := io.ReadAll(r)
		Expect(string(bytes)).To(Equal("<h1>local complete candidate</h1>"))
		return e
	})).To(Succeed())
	upload := draftUpload(f.fixture, draft.ID, nil, "separate explicit whole replacement")
	changed, e := f.core.ReplaceDraft(ctx, f.token, key(GinkgoT()), draft.ID, draft.ETag, upload, nil)
	Expect(e).To(Succeed())
	var replacement importer.DraftView
	Expect(json.Unmarshal(changed.Body, &replacement)).To(Succeed())
	Expect(replacement.CandidateOrigin).To(Equal("owner_replacement"))
	Expect(replacement.ID).To(Equal(draft.ID))
	Expect(replacement.Revision).To(Equal(draft.Revision + 1))
	Expect(renderer.GuardDelivery(ctx, delivery.Channel, delivery.Session)).To(HaveOccurred())
	// Ordinary candidate mutation does not update an outstanding workspace lease.
	_, e = f.submit(key(GinkgoT()))
	Expect(e).To(HaveOccurred())
	refreshed, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "takeover", WorkID: f.view.WorkID})
	Expect(e).To(Succeed())
	Expect(json.Unmarshal(refreshed.Body, &f.view)).To(Succeed())
	Expect(f.view.Precondition.CandidateBaseID).To(Equal(replacement.ID))
	Expect(f.view.Precondition.CandidateBaseRevision).To(Equal(replacement.Revision))
	_, e = f.core.PublishDraft(ctx, f.token, key(GinkgoT()), replacement.ID, replacement.ETag)
	Expect(e).To(Succeed())
	_, e = f.submit(key(GinkgoT()))
	Expect(e).To(HaveOccurred())
	all, e := f.core.Drafts(ctx, f.token, f.project, "")
	Expect(e).To(Succeed())
	Expect(all.Items).To(HaveLen(1))
	Expect(all.Items[0].State).To(Equal("published"))
})
