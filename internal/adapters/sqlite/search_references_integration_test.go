package sqlite

import (
	"context"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite FTS5 search, references, and backlinks on real SQLite", Label("integration"), func() {
	It("rejects invalid search chunks, merge args, and snapshot stages cleanly", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.PutSearchChunk(domain.SearchChunk{UnitID: 1, Part: "bad", Ordinal: 0})).To(MatchError(domain.ErrUnsupportedDerivedData))
			Expect(tx.PutSearchChunk(domain.SearchChunk{UnitID: 1, Part: "body", Ordinal: -1})).To(MatchError(domain.ErrUnsupportedDerivedData))
			Expect(tx.PutSearchChunk(domain.SearchChunk{UnitID: 1, Part: "body", Ordinal: 0, Body: strings.Repeat("x", domain.SearchPostingBytes+1)})).To(MatchError(domain.ErrUnsupportedDerivedData))
			Expect(tx.MergeSearch(-1, domain.SearchMergePages)).To(MatchError(domain.ErrUnsupportedDerivedData))
			Expect(tx.MergeSearch(2, domain.SearchMergePages)).To(MatchError(domain.ErrUnsupportedDerivedData))
			Expect(tx.MergeSearch(0, domain.SearchMergePages+1)).To(MatchError(domain.ErrUnsupportedDerivedData))
			_, err := tx.SearchSnapshotSlice(domain.SearchSelection{}, "unknown_stage", 0)
			Expect(err).To(MatchError(domain.ErrUnsupportedDerivedData))
			return nil
		})).To(Succeed())
	})

	It("indexes real FTS5 search_words and search_grams via triggers, runs short-literal instr and quoted FTS MATCH, and merges", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		f.seedObject(testSHA("sr-obj"), 1)
		f.seedContentSet("cs-sr", testSHA("sr-cs"), 1)
		f.seedDocument("doc-sr", f.lib.UnfiledProjectID, "Home")
		f.seedVersion("v1", "doc-sr", "cs-sr", 1)
		f.exec("UPDATE documents SET latest_version_id='v1' WHERE document_id='doc-sr'")
		f.exec("INSERT INTO search_indexes(version_id,job_id,extractor_revision,revision,discovery_complete,state,reason) VALUES('v1',NULL,2,2,1,'ready','')")
		f.exec("INSERT INTO device_sessions(session_id,principal_id,library_id,auth_epoch,token_hash,device_label,origin,created_at,last_seen_at,revoked,revision) VALUES('sess-1',?,?,?,'th-1','Mac','http://127.0.0.1',1,1,0,1)", f.ownerID, f.lib.ID, f.lib.AuthEpoch)
		f.exec("INSERT INTO workflow_principals(principal_id,binding_id,active,scope,revision) VALUES('wp-sr','bind-sr',1,?,1)", []byte(`{"kind":"workflow","actions":["project.read"],"project_ids":["`+f.lib.UnfiledProjectID+`"]}`))
		f.exec("INSERT INTO scoped_credentials(credential_id,principal_id,token_hash,auth_epoch,scope,permissions,config_revision,created_at,expires_at,revoked,revision) VALUES('cred-sr','wp-sr','th-sr',?,?,?,1,1,NULL,0,1)", f.lib.AuthEpoch, []byte(`{"kind":"workflow","actions":["project.read"],"project_ids":["`+f.lib.UnfiledProjectID+`"]}`), []byte(`{"`+f.lib.UnfiledProjectID+`":1}`))

		var unitID int64
		var wfStampInitial string
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			var err error
			unitID, err = tx.PutSearchUnit(domain.SearchUnit{
				VersionID: "v1", Kind: "page", PagePath: "index.html", Title: "Alpha Home",
				State: "ready", BodyState: "complete", AnchorState: "not_applicable",
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(tx.PutSearchChunk(domain.SearchChunk{
				UnitID: unitID, Part: "body", Ordinal: 0,
				Title: "Alpha Home", Path: "index.html",
				Body: "alpha unique searchable phrase", DisplayBody: "Alpha unique searchable phrase",
			})).To(Succeed())

			// Authority stamps across cockpit, owner session, and workflow credential.
			st, err := tx.SearchAuthorityStamp(domain.Session{Cockpit: true})
			Expect(err).NotTo(HaveOccurred())
			Expect(st).To(ContainSubstring(f.ownerID))

			st, err = tx.SearchAuthorityStamp(domain.Session{ID: "sess-1", Scope: domain.CredentialScope{Kind: "owner"}})
			Expect(err).NotTo(HaveOccurred())
			Expect(st).To(ContainSubstring(f.lib.AuthEpoch))

			wfStampInitial, err = tx.SearchAuthorityStamp(domain.Session{ID: "cred-sr", Scope: domain.CredentialScope{Kind: "workflow"}})
			Expect(err).NotTo(HaveOccurred())
			Expect(wfStampInitial).To(ContainSubstring(f.lib.AuthEpoch))

			// Verify FTS5 trigger populated search_words and search_grams.
			sel := domain.SearchSelection{Scope: domain.CredentialScope{Kind: "owner"}, Lifecycle: "all", Versions: "all"}
			shortHit, err := tx.SearchCandidates(sel, "al", 0, 100)
			Expect(err).NotTo(HaveOccurred())
			Expect(shortHit.Candidates).To(HaveLen(1))

			ftsHit, err := tx.SearchCandidates(sel, "searchable", 0, 100)
			Expect(err).NotTo(HaveOccurred())
			Expect(ftsHit.Candidates).To(HaveLen(1))

			// Quoted literal with embedded quote does not break FTS syntax.
			quotedMiss, err := tx.SearchCandidates(sel, `a"bdef`, 0, 100)
			Expect(err).NotTo(HaveOccurred())
			Expect(quotedMiss.Candidates).To(BeEmpty())

			// FTS merge executes cleanly on both virtual tables.
			Expect(tx.MergeSearch(0, domain.SearchMergePages)).To(Succeed())
			return tx.MergeSearch(1, domain.SearchMergePages)
		})).To(Succeed())

		// Workflow credential stamp must mutate on permission revision change and on revocation.
		f.exec("UPDATE projects SET permissions_revision=permissions_revision+1 WHERE project_id=?", f.lib.UnfiledProjectID)
		var wfStampPermChanged, wfStampRevoked string
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			var err error
			wfStampPermChanged, err = tx.SearchAuthorityStamp(domain.Session{ID: "cred-sr", Scope: domain.CredentialScope{Kind: "workflow"}})
			return err
		})).To(Succeed())
		Expect(wfStampPermChanged).NotTo(Equal(wfStampInitial))

		f.exec("UPDATE scoped_credentials SET revoked=1,revision=revision+1 WHERE credential_id='cred-sr'")
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			var err error
			wfStampRevoked, err = tx.SearchAuthorityStamp(domain.Session{ID: "cred-sr", Scope: domain.CredentialScope{Kind: "workflow"}})
			return err
		})).To(Succeed())
		Expect(wfStampRevoked).NotTo(Equal(wfStampPermChanged))
	})

	It("verifies real authored_edges_target index definition, REINDEX, RebuildIndexes guard, CanonicalEdgeKey, and HasIndexedEdge", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		f.seedObject(testSHA("ref-obj"), 1)
		f.seedContentSet("cs-ref", testSHA("ref-cs"), 1)
		f.seedDocument("doc-a", f.lib.UnfiledProjectID, "Doc A")
		f.seedDocument("doc-b", f.lib.UnfiledProjectID, "Doc B")
		f.seedVersion("v1", "doc-a", "cs-ref", 1)
		f.seedVersion("v2", "doc-b", "cs-ref", 1)
		f.seedJob("job-ref", "derived", "running")
		f.exec("INSERT INTO derived_work(job_id,version_id,work_kind,extractor_revision,after_path) VALUES('job-ref','v1','references',1,'')")
		f.exec("INSERT INTO reference_materializations(from_version_id,manifest_sha256,reference_revision,state,job_id,revision) VALUES('v1',?,1,'ready','job-ref',1)", testSHA("man"))
		f.exec("INSERT INTO authored_references(from_version_id,metadata_reference_id,from_page_path,from_region_id,target_document_id,target_version_id,target_page_path,target_region_id,page_query,page_fragment,relation,label,authored_json) VALUES('v1','ref-1',NULL,NULL,'doc-b','v2',NULL,NULL,'','',NULL,NULL,'{}')")
		f.exec("INSERT INTO authored_edges(edge_id,from_version_id,metadata_reference_id,from_page_path,from_region_id,target_project_id,target_document_id,target_version_id,target_page_path,target_region_id,from_page_sha256,from_anchor_sha256,target_page_sha256,target_anchor_sha256,anchor_revision) VALUES('edge-1','v1','ref-1',NULL,NULL,?,'doc-b','v2',NULL,NULL,NULL,NULL,NULL,NULL,1)", f.lib.UnfiledProjectID)

		var rowID int64
		Expect(f.db.QueryRowContext(ctx, "SELECT rowid FROM authored_edges WHERE edge_id='edge-1'").Scan(&rowID)).To(Succeed())

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			reason, err := tx.ReferenceIndexDefinition()
			Expect(err).NotTo(HaveOccurred())
			Expect(reason).To(BeEmpty())

			Expect(tx.ReindexReferences()).To(Succeed())

			_, err = tx.RebuildIndexes("v1", "references")
			Expect(err).To(MatchError(domain.ErrConflict))

			key, err := tx.CanonicalEdgeKey(rowID)
			Expect(err).NotTo(HaveOccurred())
			ok, err := tx.HasIndexedEdge(key)
			Expect(err).NotTo(HaveOccurred())
			Expect(ok).To(BeTrue())

			_, err = tx.CanonicalEdgeKey(99999)
			Expect(err).To(MatchError(domain.ErrContentIntegrity))
			return nil
		})).To(Succeed())

		// Altered index definition is detected and refuses REINDEX.
		f.exec("DROP INDEX authored_edges_target")
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			reason, err := tx.ReferenceIndexDefinition()
			Expect(err).NotTo(HaveOccurred())
			Expect(reason).To(Equal("reverse_index_definition_missing"))
			return nil
		})).To(Succeed())

		f.exec("CREATE INDEX authored_edges_target ON authored_edges(from_version_id)")
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			reason, err := tx.ReferenceIndexDefinition()
			Expect(err).NotTo(HaveOccurred())
			Expect(reason).To(Equal("reverse_index_definition_changed"))
			return tx.ReindexReferences()
		})).To(MatchError(domain.ErrUnsupportedDerivedData))
	})
})
