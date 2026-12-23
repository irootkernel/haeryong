package sqlite

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite contexts, purpose queries, lifecycle, references, and question recovery behavior", Label("integration"), func() {
	It("validates PutContext fields and detects empty stored page/render bindings on Context reads", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		hash := testSHA("ctx-obj")
		f.seedObject(hash, 12)

		empty := ""
		validPage := "index.html"
		renderID := "r-1"
		validCtx := domain.ContextRecord{
			ID: "ctx-1", PrincipalID: f.ownerID, VersionID: "v1", PagePath: &validPage, RenderInstanceID: &renderID,
			SessionID: "sess-1", MediaType: "application/json", Object: domain.Object{Hash: hash, Size: 12},
			CreatedAt: "2026-12-08T00:00:00Z",
		}
		badMedia := validCtx
		badMedia.MediaType = "text/html"
		badPage := validCtx
		badPage.PagePath = &empty

		f.exec("INSERT INTO contexts(context_id,principal_id,version_id,page_path,render_instance_id,origin_session_id,media_type,content_hash,byte_size,created_at) VALUES('ctx-bad-page',?,'v1','',NULL,'sess-1','text/plain',?,5,'2026-12-08T00:00:00Z')", f.ownerID, hash)

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.PutContext(badMedia)).To(MatchError("invalid context record"))
			Expect(tx.PutContext(badPage)).To(MatchError("invalid context page binding"))
			Expect(tx.PutContext(validCtx)).To(Succeed())

			_, err := tx.Context("ctx-bad-page")
			Expect(err).To(MatchError("invalid stored context page binding"))

			got, err := tx.Context("ctx-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Object.State).To(Equal("ready"))
			Expect(got.PagePath).To(HaveValue(Equal("index.html")))
			Expect(got.RenderInstanceID).To(HaveValue(Equal("r-1")))
			return nil
		})).To(Succeed())
	})

	It("queries document metadata with context_refs validation and enforces CommitLifecycle CAS conflict", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		f.seedObject(testSHA("lc-obj"), 1)
		f.seedContentSet("cs-lc", testSHA("lc-cs"), 1)
		f.seedDocument("doc-1", f.lib.UnfiledProjectID, "Doc 1")
		f.seedVersion("v1", "doc-1", "cs-lc", 1)
		f.exec("UPDATE documents SET latest_version_id='v1',revision=1 WHERE document_id='doc-1'")
		f.exec("UPDATE document_versions SET document_purpose='explanation',context_refs=? WHERE version_id='v1'", `["aq:proj:task:item-1"]`)

		f.seedDocument("doc-bad", f.lib.UnfiledProjectID, "Bad")
		f.seedVersion("v2", "doc-bad", "cs-lc", 1)
		f.exec("UPDATE documents SET latest_version_id='v2' WHERE document_id='doc-bad'")
		f.exec("UPDATE document_versions SET document_purpose='explanation',context_refs=? WHERE version_id='v2'", `["invalid-ref"]`)

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			ver, err := tx.QueryDocumentMetadata(domain.CredentialScope{Kind: "owner"}, "doc-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(ver.ID).To(Equal("v1"))
			Expect(ver.DocumentPurpose).To(Equal("explanation"))
			Expect([]string(ver.ContextRefs.Array())).To(Equal([]string{"aq:proj:task:item-1"}))

			_, err = tx.QueryDocumentMetadata(domain.CredentialScope{Kind: "owner"}, "doc-bad")
			Expect(err).To(HaveOccurred())

			_, err = tx.LifecyclePlan("plan-missing")
			Expect(err).To(MatchError(domain.ErrNotFound))

			return tx.CommitLifecycle(
				domain.LifecyclePlan{ID: "plan-1", DocumentID: "doc-1", ExpectedRevision: 99},
				domain.LifecycleResult{Changed: true, Lifecycle: "archived"},
				f.ownerID,
			)
		})).To(MatchError(domain.ErrConflict))
	})

	It("rejects unprepared PutAuthoredReference and recovers cleanly with no paused questions", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutAuthoredReference(app.PreparedReference{})
		})).To(MatchError(domain.ErrUnsupportedDerivedData))
		Expect(f.store.recoverQuestions(ctx)).To(Succeed())
	})
})
