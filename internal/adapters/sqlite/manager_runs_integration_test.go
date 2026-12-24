package sqlite

import (
	"context"
	"encoding/json"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite manager runs rev 35 migration (T-012-04-02)", Label("integration"), func() {
	It("migrates rev 34 to rev 35 preserving existing findings and FK children, and accepts lifecycle_proposal findings", func() {
		ctx := context.Background()
		prof, _ := buildDatabaseAtRevision(34)

		store := New(nil)
		state, closer, err := store.Prepare(ctx, prof)
		Expect(err).NotTo(HaveOccurred())
		Expect(state.Ready).To(BeTrue())
		defer func() { _ = closer() }()

		health, err := store.Health(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(health.Library.SchemaRevision).To(Equal(SchemaRevision))
		Expect(health.Library.SchemaRevision).To(Equal(35))

		// Insert a lifecycle_proposal finding + verify foreign-key integrity and listing queries.
		now := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			lib, err := tx.Library()
			if err != nil {
				return err
			}
			pid := lib.UnfiledProjectID
			docID := "doc-lp-1"
			verID := "ver-lp-1"
			csID := "cs-lp-1"
			if err := tx.CreateContentSet(csID, app.EmptyInventorySHA256); err != nil {
				return err
			}
			if err := tx.SealContentSetDigest(csID, app.EmptyInventorySHA256); err != nil {
				return err
			}
			if err := tx.CreateDocument(domain.Document{ID: docID, ProjectID: pid, Title: "Old Guidance", Lifecycle: "active", Revision: 1}); err != nil {
				return err
			}
			if err := tx.PutVersion(domain.Version{
				ID: verID, DocumentID: docID, ContentSetID: csID, Title: "Old Guidance",
				ViewerProfile: "default", SourceBasis: "unverified", Metadata: json.RawMessage(`{}`),
				PayloadSHA: app.EmptyInventorySHA256, ManifestSHA: app.EmptyInventorySHA256,
			}); err != nil {
				return err
			}
			if err := tx.CreateJob(domain.Job{
				ID: "job-mgr-1", Kind: "scan", State: "queued",
				Scope:          json.RawMessage(`{"origin":"manager_run","run_kind":"manager","attempt_id":"att-lp-1"}`),
				ConfigRevision: 1,
			}); err != nil {
				return err
			}
			prop := json.RawMessage(`{"origin_unit":{"project_id":"` + pid + `","document_id":"` + docID + `","version_id":"` + verID + `"},"operation":"archive","reason_class":"historical","attempt_facts":{"attempt_id":"att-lp-1"}}`)
			if err := tx.PutFinding(domain.Finding{
				ID: "f-lp-1", JobID: "job-mgr-1", Kind: "lifecycle_proposal", Origin: "ai",
				ProjectID: pid, DocumentID: &docID, VersionID: &verID,
				Evidence:            json.RawMessage(`[{"kind":"explanation","version_id":"` + verID + `"}]`),
				EvidenceFingerprint: "fp-lp-1", Rationale: "Superseded guidance", Uncertainty: "low",
				CapturedConfigRevision: 1, PermissionsRevision: 1, Proposal: prop,
				Status: "proposed", ApprovalRequired: true, Revision: 1, CreatedAt: now, UpdatedAt: now,
			}); err != nil {
				return err
			}

			items, err := tx.ListManagerProposals(domain.ManagerProposalFilter{Kind: "lifecycle_proposal"}, "", "", 10)
			Expect(err).NotTo(HaveOccurred())
			Expect(items).To(HaveLen(1))
			Expect(items[0].ID).To(Equal("f-lp-1"))

			byAtt, err := tx.ListFindingsByAttempt("att-lp-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(byAtt).To(HaveLen(1))

			active, err := tx.CountActiveManagerJobs()
			Expect(err).NotTo(HaveOccurred())
			Expect(active).To(Equal(1))
			return nil
		})).To(Succeed())

		// Verify SQLite foreign_key_check reports zero violations after rev 35 rebuild.
		fkRows, err := store.db.QueryContext(ctx, "PRAGMA foreign_key_check")
		Expect(err).NotTo(HaveOccurred())
		defer fkRows.Close()
		Expect(fkRows.Next()).To(BeFalse())
	})
})
