package importer_test

import (
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	"haeryong.local/haeryong/internal/adapters/foundation"
	"haeryong.local/haeryong/internal/adapters/sqlite"
	auth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

var _ = It("GDF07 draft publication commit failure rolls back candidate state and version together and exact retry does not Execute", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	g, driver := readyGeneration(f, nil, nil)
	before, e := f.core.Draft(ctx, f.token, g.DraftID)
	Expect(e).NotTo(HaveOccurred())
	fault := errors.New("controlled draft publication commit")
	f.dbFault = func(b sqlite.Boundary) error {
		if b == sqlite.BeforePublicationCommit {
			return fault
		}
		return nil
	}
	k := key(GinkgoT())
	_, e = f.core.PublishDraft(ctx, f.token, k, g.DraftID, before.ETag)
	Expect(errors.Is(e, fault)).To(BeTrue())
	f.dbFault = nil
	after, e := f.core.Draft(ctx, f.token, g.DraftID)
	Expect(e).NotTo(HaveOccurred())
	Expect(after).To(Equal(before))
	_, e = f.store.Version(ctx, g.VersionID)
	Expect(errors.Is(e, domain.ErrNotFound)).To(BeTrue())
	_, e = f.core.PublishDraft(ctx, f.token, k, g.DraftID, before.ETag)
	Expect(e).NotTo(HaveOccurred())
	Expect(driver.calls.Load()).To(Equal(int32(1)))
})

var _ = It("GDF08 exact draft_replace metadata remains optional, validates consuming operation and survives actual store reopen with its indexed publication", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	g, driver := readyGeneration(f, nil, nil)
	other, _ := readyGeneration(f, nil, nil)
	before, e := f.core.Draft(ctx, f.token, g.DraftID)
	Expect(e).NotTo(HaveOccurred())
	upload := draftUpload(f, g.DraftID, nil, "new whole tree")
	raw := `{"schema_version":"1.0","document":{"title":"Replacement 日本語"},"content":{"default_page":"new/only.html"},"pages":[{"page_path":"new/only.html","label":"Replacement page"}]}`
	operation := key(GinkgoT())
	ref := draftMetadata(f, g.DraftID, operation, raw)
	_, e = f.core.ReplaceDraft(ctx, f.token, key(GinkgoT()), g.DraftID, before.ETag, upload, ref)
	Expect(errors.Is(e, sec.ErrInvalid)).To(BeTrue(), "metadata bound to a different consuming operation")
	wrong := draftMetadata(f, other.DraftID, operation, raw)
	_, e = f.core.ReplaceDraft(ctx, f.token, operation, g.DraftID, before.ETag, upload, wrong)
	Expect(errors.Is(e, sec.ErrInvalid)).To(BeTrue(), "metadata bound to a different draft")
	mismatch := *ref
	mismatch.Size = "1"
	_, e = f.core.ReplaceDraft(ctx, f.token, operation, g.DraftID, before.ETag, upload, &mismatch)
	Expect(errors.Is(e, sec.ErrInvalid)).To(BeTrue())
	response, e := f.core.ReplaceDraft(ctx, f.token, operation, g.DraftID, before.ETag, upload, ref)
	Expect(e).NotTo(HaveOccurred())
	after, e := f.core.Draft(ctx, f.token, g.DraftID)
	Expect(e).NotTo(HaveOccurred())
	Expect(after.MetadataSHA).To(Equal(&ref.Hash))
	Expect(f.closeStore()).To(Succeed())
	reopened := foundation.New(nil)
	_, closeStore, e := reopened.Prepare(ctx, f.profile)
	Expect(e).NotTo(HaveOccurred())
	f.store = reopened
	f.closeStore = closeStore
	f.auth = auth.New(reopened)
	f.core = importer.New(reopened, f.auth, reopened, staging.New())
	current, e := f.core.Draft(ctx, f.token, g.DraftID)
	Expect(e).NotTo(HaveOccurred())
	Expect(current).To(Equal(after))
	replay, e := f.core.ReplaceDraft(ctx, f.token, operation, g.DraftID, before.ETag, upload, ref)
	Expect(e).NotTo(HaveOccurred())
	Expect(replay).To(Equal(response))
	history, e := f.core.DraftHistory(ctx, f.token, g.DraftID, 0)
	Expect(e).NotTo(HaveOccurred())
	Expect(history.Items).To(HaveLen(3))
	Expect(history.Items[1].PayloadSHA).To(Equal(before.PayloadSHA))
	_, e = f.core.PublishDraft(ctx, f.token, key(GinkgoT()), g.DraftID, current.ETag)
	Expect(e).NotTo(HaveOccurred())
	published, e := f.core.Draft(ctx, f.token, g.DraftID)
	Expect(e).NotTo(HaveOccurred())
	v, e := f.store.Version(ctx, *published.PublishedVersionID)
	Expect(e).NotTo(HaveOccurred())
	Expect(v.Title).To(Equal("Replacement 日本語"))
	Expect(v.DefaultPage).To(Equal(strTest("new/only.html")))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		page, e := tx.Page(v.ID, "new/only.html")
		if e != nil {
			return e
		}
		Expect(string(page.Metadata)).To(ContainSubstring("Replacement page"))
		old, e := tx.GenerationIntent(g.JobID)
		if e != nil {
			return e
		}
		entries, e := tx.Entries(old.ContentSetID, "", 64)
		Expect(entries).To(HaveLen(6))
		return e
	})).To(Succeed())
	Expect(driver.calls.Load()).To(Equal(int32(1)))
})
