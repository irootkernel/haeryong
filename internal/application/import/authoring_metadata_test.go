package importer_test

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
)

var _ = It("Task01102 AW18 complete ready replacement inherits the current candidate purpose and title rather than its original admission defaults", Label("unit"), func() {
	f := newAuthoringFixture()
	f.write("overview.html", "original")
	save := func(title string, purpose *string) {
		digest, e := importer.AuthoringDigestFS(ctx, f.fsys, f.view.AbsolutePath)
		Expect(e).To(Succeed())
		r, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "submit", Precondition: &f.view.Precondition, SubmittedDigest: digest, Title: title, DocumentPurpose: purpose})
		Expect(e).To(Succeed())
		f.saved(r)
	}
	initial := "plan"
	save("original title", &initial)
	changed := "decision_request"
	f.write("overview.html", "new purpose")
	save("current title", &changed)
	f.write("overview.html", "another complete revision")
	save("", nil)
	d, e := f.core.Draft(ctx, f.token, f.view.DraftID)
	Expect(e).To(Succeed())
	Expect(d.DocumentPurpose).To(Equal(changed))
	r, e := f.core.PublishDraft(ctx, f.token, key(GinkgoT()), d.ID, d.ETag)
	Expect(e).To(Succeed())
	var published importer.DraftView
	Expect(json.Unmarshal(r.Body, &published)).To(Succeed())
	version, e := f.store.Version(ctx, *published.PublishedVersionID)
	Expect(e).To(Succeed())
	Expect(version.DocumentPurpose).To(Equal(changed))
	Expect(version.Title).To(Equal("current title"))
})
