package sqlite

import (
	"haeryong.local/haeryong/internal/application/auth"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/contextrefs"
	"haeryong.local/haeryong/internal/domain"
)

const dropContextRefsSchema = `ALTER TABLE import_intents DROP COLUMN context_refs;
ALTER TABLE document_versions DROP COLUMN context_refs;
ALTER TABLE jobs DROP COLUMN context_refs;`

var _ = It("T-014-05-08 populated revision 30 migrates exact version hashes and receipts and resumes a frozen rev 30 snapshot", Label("persistence"), func() {
	_, writer := profile(GinkgoT())
	s := openStore(GinkgoT(), writer, nil)
	token, owner := bootstrapOwnerToken(s)
	health, err := s.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	newID := func() string {
		id, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		return id
	}
	doc, ver, job, set, op := newID(), newID(), newID(), newID(), newID()
	hash := app.EmptyInventorySHA256
	manifest := digest([]byte("legacy manifest identity"))
	i := domain.ImportIntent{JobID: job, DocumentID: doc, VersionID: ver, ProjectID: health.Library.UnfiledProjectID, ContentSetID: set, PayloadSHA: hash, Normalization: []byte("null")}
	r := domain.Request{Key: domain.OperationKey{PrincipalID: owner, OperationID: op}, Method: "POST", Target: "/api/v1/imports", Body: []byte(`{"fixture":"revision-30"}`)}
	body := jsonBytes(map[string]string{"operation_id": op, "job_id": job})
	dedup := r
	dedup.Key.OperationID = newID()
	dedupBody := jsonBytes(map[string]string{"document_id": doc, "version_id": ver})
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		Expect(tx.CreateDocument(domain.Document{ID: doc, ProjectID: i.ProjectID, Title: "legacy"})).To(Succeed())
		Expect(tx.CreateContentSet(set, hash)).To(Succeed())
		Expect(tx.SealContentSet(set)).To(Succeed())
		Expect(tx.PutVersion(domain.Version{ID: ver, DocumentID: doc, ContentSetID: set,
			Title: "legacy", ViewerProfile: "html_js_v1", SourceBasis: "unverified", Metadata: []byte("{}"),
			PayloadSHA: hash, ManifestSHA: manifest})).To(Succeed())
		Expect(tx.PublishVersion(ver, 1)).To(Succeed())
		Expect(tx.CreateJob(domain.Job{ID: job, Kind: "import", Scope: []byte("{}")})).To(Succeed())
		Expect(tx.PutImportIntent(i)).To(Succeed())
		j, err := tx.ClaimJob(job)
		Expect(err).NotTo(HaveOccurred())
		Expect(tx.FinishJob(job, j.AttemptGeneration, "", nil)).To(Succeed())
		_, _, err = tx.ReserveOperation(r, func() ([]byte, error) { return []byte("{}"), nil })
		Expect(err).NotTo(HaveOccurred())
		Expect(tx.CompleteOperation(r.Key, domain.Response{Status: 202, Body: body})).To(Succeed())
		_, _, err = tx.ReserveOperation(dedup, nil)
		Expect(err).NotTo(HaveOccurred())
		return tx.CompleteOperation(dedup.Key, domain.Response{Status: 200, Body: dedupBody})
	})).To(Succeed())
	initial, err := s.Receipt(ctx, r.Key)
	Expect(err).NotTo(HaveOccurred())
	_, err = s.db.Exec(dropContextRefsSchema + `DELETE FROM schema_migrations WHERE revision=31;
		UPDATE libraries SET schema_revision=30; PRAGMA user_version=30`)
	Expect(err).NotTo(HaveOccurred())
	Expect(s.validateTables(ctx, 30)).To(Succeed())
	staging := filepath.Join(GinkgoT().TempDir(), "frozen.sqlite")
	Expect(s.SnapshotDatabase(ctx, staging)).To(Succeed())
	Expect(CheckCopyDatabase(ctx, staging)).NotTo(Succeed())
	Expect(UpgradeStagedCopyDatabase(ctx, staging, health.Library.ID, health.Library.ProfileID)).To(Succeed())
	Expect(UpgradeStagedCopyDatabase(ctx, staging, health.Library.ID, health.Library.ProfileID)).To(Succeed())
	stage, err := openCopy(staging)
	Expect(err).NotTo(HaveOccurred())
	var staged string
	Expect(stage.QueryRow("SELECT context_refs FROM document_versions WHERE version_id=?", ver).Scan(&staged)).To(Succeed())
	Expect(staged).To(Equal("[]"))
	Expect(stage.Close()).To(Succeed())
	Expect(s.Close()).To(Succeed())

	for range 2 {
		reopened := openStore(GinkgoT(), writer, nil)
		current, err := reopened.Health(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(current.Library).To(Equal(health.Library))
		Expect(reopened.Write(ctx, func(tx app.WriteTx) error {
			version, err := tx.PublishedVersion(ver)
			Expect(err).NotTo(HaveOccurred())
			Expect(version.DocumentID).To(Equal(doc))
			Expect(version.PayloadSHA).To(Equal(hash))
			Expect(version.ManifestSHA).To(Equal(manifest))
			Expect(version.ContextRefs).To(Equal(contextrefs.Refs{}))
			intent, err := tx.ImportIntent(job)
			Expect(err).NotTo(HaveOccurred())
			Expect(intent.ContextRefs).To(Equal(contextrefs.Refs{}))
			intent.ContextRefs = nil
			Expect(intent).To(Equal(i))
			got, err := tx.Job(job)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.ID).To(Equal(job))
			Expect(got.State).To(Equal("completed"))
			Expect(got.ContextRefs).To(Equal(contextrefs.Refs{}))
			return nil
		})).To(Succeed())
		receipt, err := reopened.Receipt(ctx, r.Key)
		Expect(err).NotTo(HaveOccurred())
		Expect(receipt).To(Equal(initial))
		core := auth.New(reopened)
		for _, operation := range []domain.Request{r, dedup} {
			saved, err := reopened.Receipt(ctx, operation.Key)
			Expect(err).NotTo(HaveOccurred())
			projected, found, err := app.Replay(ctx, reopened, core.Authority(token), operation)
			Expect(err).NotTo(HaveOccurred())
			Expect(found).To(BeTrue())
			Expect(projected.Status).To(Equal(saved.Response.Status))
			Expect(string(projected.Body)).To(ContainSubstring(`"context_refs":[]`))
			read, err := core.Operation(ctx, token, operation.Key.OperationID)
			Expect(err).NotTo(HaveOccurred())
			Expect(read.Response).To(Equal(&projected))
			stored, err := reopened.Receipt(ctx, operation.Key)
			Expect(err).NotTo(HaveOccurred())
			Expect(stored).To(Equal(saved))
		}
		Expect(reopened.Close()).To(Succeed())
	}
})
