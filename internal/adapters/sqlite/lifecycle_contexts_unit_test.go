package sqlite

import (
	"context"
	"database/sql"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

var _ = Describe("sqlite contexts, purpose queries, lifecycle, references, and question recovery contracts", Label("unit"), func() {
	const validHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	It("validates PutContext fields and detects empty stored page/render bindings on Context reads", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		empty := ""
		validPage := "index.html"
		renderID := "r-1"
		validCtx := domain.ContextRecord{
			ID: "ctx-1", PrincipalID: "owner-1", VersionID: "v1", PagePath: &validPage, RenderInstanceID: &renderID,
			SessionID: "sess-1", MediaType: "application/json", Object: domain.Object{Hash: validHash, Size: 12},
			CreatedAt: "2026-12-08T00:00:00Z",
		}

		// Invalid media type and empty PagePath pointer fail before SQL
		badMedia := validCtx
		badMedia.MediaType = "text/html"
		badPage := validCtx
		badPage.PagePath = &empty

		mock.ExpectBegin()
		mock.ExpectExec(`INSERT INTO contexts`).
			WithArgs("ctx-1", "owner-1", "v1", "index.html", "r-1", "sess-1", "application/json", validHash, int64(12), "2026-12-08T00:00:00Z").
			WillReturnResult(1, 1)
		// Stored empty page_path rejected as corrupt
		mock.ExpectQuery(`SELECT context_id,principal_id,version_id,page_path,render_instance_id`).
			WithArgs("ctx-bad-page").WillReturnRows(sqlmock.NewRows("id", "p", "v", "pp", "ri", "si", "mt", "h", "sz", "ca").
			AddRow("ctx-bad-page", "owner-1", "v1", "", nil, "sess-1", "text/plain", validHash, int64(5), "2026-12-08T00:00:00Z"))
		// Stored valid context decodes with State="ready"
		mock.ExpectQuery(`SELECT context_id,principal_id,version_id,page_path,render_instance_id`).
			WithArgs("ctx-1").WillReturnRows(sqlmock.NewRows("id", "p", "v", "pp", "ri", "si", "mt", "h", "sz", "ca").
			AddRow("ctx-1", "owner-1", "v1", "index.html", "r-1", "sess-1", "application/json", validHash, int64(12), "2026-12-08T00:00:00Z"))
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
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

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("encodes firstContextRef, visibleVersionArgs, QueryDocumentMetadata, and CommitLifecycle CAS conflict", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		Expect(firstContextRef(nil)).To(Equal(""))
		Expect(firstContextRef([]string{"ref:a", "ref:b"})).To(Equal("ref:a"))
		args := visibleVersionArgs(domain.CredentialScope{Kind: "workflow", Actions: []string{"version.read"}, ProjectIDs: []string{"p1"}, VersionIDs: []string{"v1"}})
		Expect(args).To(Equal([]any{false, true, `["p1"]`, `["v1"]`}))

		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT pv\.version_id,coalesce\(pv\.document_purpose,''\)`).
			WithArgs(true, false, "null", "null", "doc-1").
			WillReturnRows(sqlmock.NewRows("vid", "dp", "pns", "cr").AddRow("v1", "reference", "Proj", []byte(`["aq:proj:task:item-1"]`)))
		mock.ExpectQuery(`SELECT pv\.version_id,coalesce\(pv\.document_purpose,''\)`).
			WithArgs(true, false, "null", "null", "doc-bad-ref").
			WillReturnRows(sqlmock.NewRows("vid", "dp", "pns", "cr").AddRow("v2", "reference", "Proj", []byte(`["invalid-ref"]`)))
		mock.ExpectQuery(`SELECT owner_id,permissions_revision,digest,value FROM lifecycle_plans WHERE plan_id=\?`).
			WithArgs("plan-missing").WillReturnError(sql.ErrNoRows)
		mock.ExpectExec(`UPDATE documents SET lifecycle=\?,previous_lifecycle=\?,trashed_at=\?,revision=revision\+1`).
			WithArgs("archived", nil, nil, false, "doc-1", int64(3)).WillReturnResult(0, 0)
		mock.ExpectRollback()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			ver, err := tx.QueryDocumentMetadata(domain.CredentialScope{Kind: "owner"}, "doc-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(ver.ID).To(Equal("v1"))
			Expect(ver.DocumentPurpose).To(Equal("reference"))
			Expect([]string(ver.ContextRefs.Array())).To(Equal([]string{"aq:proj:task:item-1"}))

			_, err = tx.QueryDocumentMetadata(domain.CredentialScope{Kind: "owner"}, "doc-bad-ref")
			Expect(err).To(HaveOccurred())

			_, err = tx.LifecyclePlan("plan-missing")
			Expect(err).To(MatchError(domain.ErrNotFound))

			return tx.CommitLifecycle(
				domain.LifecyclePlan{ID: "plan-1", DocumentID: "doc-1", ExpectedRevision: 3},
				domain.LifecycleResult{Changed: true, Lifecycle: "archived"},
				"owner-1",
			)
		})).To(MatchError(domain.ErrConflict))

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("enforces referenceLimit, PutAuthoredReference unprepared guard, transportOwnedObjects, and recoverQuestions empty path", func() {
		Expect(referenceLimit(0)).To(Equal(64))
		Expect(referenceLimit(65)).To(Equal(64))
		Expect(referenceLimit(10)).To(Equal(10))

		sha1 := strings.Repeat("1", 64)
		sha2 := strings.Repeat("2", 64)
		sha3 := strings.Repeat("3", 64)
		objs := transportOwnedObjects(&domain.ProviderTransport{
			Question: &domain.QuestionTransport{
				Text:        domain.ProviderText{Hash: sha1, Size: 5},
				Explanation: domain.GenerationReference{ObjectHash: sha2, Size: 10},
				Context:     &domain.QuestionContext{Hash: sha3, Size: 15},
			},
		})
		Expect(objs).To(Equal([]domain.ProviderText{
			{Hash: sha1, Size: 5},
			{Hash: sha2, Size: 10},
			{Hash: sha3, Size: 15},
		}))
		Expect(transportOwnedObjects(nil)).To(BeNil())

		store, mock := newMockStore()
		ctx := context.Background()

		// Unprepared reference rejected before SQL
		mock.ExpectBegin()
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutAuthoredReference(app.PreparedReference{})
		})).To(MatchError(domain.ErrUnsupportedDerivedData))

		// recoverQuestions with no paused rows commits cleanly
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT q\.job_id FROM questions q JOIN jobs j`).WillReturnRows(sqlmock.NewRows("job_id"))
		mock.ExpectQuery(`SELECT m\.job_id FROM maintenance_intents m JOIN jobs j`).WillReturnRows(sqlmock.NewRows("job_id"))
		mock.ExpectCommit()
		Expect(store.recoverQuestions(ctx)).To(Succeed())

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})
})
