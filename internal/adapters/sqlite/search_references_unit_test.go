package sqlite

import (
	"context"
	"database/sql"
	"regexp"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

var _ = Describe("sqlite search, references, and backlinks contracts", Label("unit"), func() {
	It("rejects every derived-search enum, shape, chunk-budget, and anchor violation before SQL", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		// Pure allowlist validation: validateDerivedWork / validateSearchIndex / validatePageAnchor
		Expect(validateDerivedWork(domain.DerivedWork{JobID: "j1", VersionID: "v1", WorkKind: "search", ExtractorRevision: 1})).To(Succeed())
		Expect(validateDerivedWork(domain.DerivedWork{JobID: "j1", VersionID: "v1", WorkKind: "references", ExtractorRevision: 1})).To(Succeed())
		Expect(validateDerivedWork(domain.DerivedWork{JobID: "j1", VersionID: "v1", WorkKind: "future", ExtractorRevision: 1})).To(MatchError(domain.ErrUnsupportedDerivedData))
		Expect(validateDerivedWork(domain.DerivedWork{JobID: "j1", VersionID: "v1", WorkKind: "search", ExtractorRevision: 0})).To(MatchError(domain.ErrUnsupportedDerivedData))

		Expect(validateSearchIndex(domain.SearchIndex{VersionID: "v1", ExtractorRevision: 1, Revision: 1, State: "pending"})).To(Succeed())
		Expect(validateSearchIndex(domain.SearchIndex{VersionID: "v1", ExtractorRevision: 1, Revision: 1, State: "bogus"})).To(MatchError(domain.ErrUnsupportedDerivedData))
		Expect(validateSearchIndex(domain.SearchIndex{VersionID: "v1", ExtractorRevision: 1, Revision: 0, State: "pending"})).To(MatchError(domain.ErrUnsupportedDerivedData))

		Expect(validatePageAnchor(domain.PageAnchor{VersionID: "v1", PagePath: "p.html", ID: "r1", LocatorKind: "both", Occurrences: 1})).To(Succeed())
		Expect(validatePageAnchor(domain.PageAnchor{VersionID: "v1", PagePath: "p.html", ID: "r1", LocatorKind: "css", Occurrences: 1})).To(MatchError(domain.ErrUnsupportedDerivedData))
		Expect(validatePageAnchor(domain.PageAnchor{VersionID: "v1", PagePath: "p.html", ID: "r1", LocatorKind: "id", Occurrences: 0})).To(MatchError(domain.ErrUnsupportedDerivedData))

		// Every SearchUnit kind/state/body_state/anchor_state/shape violation fails BEFORE touching SQL
		valid := domain.SearchUnit{VersionID: "v1", Kind: "region", PagePath: "p.html", RegionID: "r1", State: "pending", BodyState: "pending", AnchorState: "pending"}
		Expect(validateSearchUnit(valid)).To(Succeed())

		invalidUnits := []domain.SearchUnit{
			{VersionID: "v1", Kind: "future", PagePath: "p", RegionID: "r", State: "pending", BodyState: "pending", AnchorState: "pending"},
			{VersionID: "v1", Kind: "region", PagePath: "p", RegionID: "r", State: "future", BodyState: "pending", AnchorState: "pending"},
			{VersionID: "v1", Kind: "region", PagePath: "p", RegionID: "r", State: "pending", BodyState: "future", AnchorState: "pending"},
			{VersionID: "v1", Kind: "region", PagePath: "p", RegionID: "r", State: "pending", BodyState: "pending", AnchorState: "future"},
			{VersionID: "v1", Kind: "region", PagePath: "", RegionID: "r", State: "pending", BodyState: "pending", AnchorState: "pending"},
			{VersionID: "v1", Kind: "document", PagePath: "p", State: "pending", BodyState: "pending", AnchorState: "pending"},
			{VersionID: "v1", Kind: "page", State: "pending", BodyState: "pending", AnchorState: "pending"},
			{VersionID: "v1", Kind: "page", PagePath: "p", RegionID: "r", State: "pending", BodyState: "pending", AnchorState: "pending"},
			{VersionID: "v1", Kind: "attachment", PagePath: "p", SourceID: "s", State: "pending", BodyState: "pending", AnchorState: "pending"},
			{VersionID: "v1", Kind: "source", SourceID: "s", PagePath: "p", State: "pending", BodyState: "pending", AnchorState: "pending"},
		}

		mock.ExpectBegin()
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			for _, u := range invalidUnits {
				_, err := tx.PutSearchUnit(u)
				Expect(err).To(MatchError(domain.ErrUnsupportedDerivedData))
			}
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
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("executes SearchAuthorityStamp across cockpit/owner/workflow modes and SearchCandidates short-literal vs FTS nomination", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		// SearchAuthorityStamp for Cockpit, Owner, and Workflow principals
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT json_array\(o\.principal_id,l\.library_id,l\.auth_epoch`).
			WillReturnRows(sqlmock.NewRows("s").AddRow(`["owner-1","lib-1","ae-1",3]`))
		mock.ExpectQuery(`SELECT json_array\(s\.revoked,s\.auth_epoch,s\.principal_id`).
			WithArgs("sess-1").WillReturnRows(sqlmock.NewRows("s").AddRow(`[0,"ae-1","owner-1"]`))
		mock.ExpectQuery(`SELECT json_array\(c\.revision,c\.revoked,c\.auth_epoch`).
			WithArgs("cred-1").WillReturnRows(sqlmock.NewRows("s").AddRow(`[1,0,"ae-1"]`))
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			st, err := tx.SearchAuthorityStamp(domain.Session{Cockpit: true})
			Expect(err).NotTo(HaveOccurred())
			Expect(st).To(ContainSubstring("owner-1"))

			st, err = tx.SearchAuthorityStamp(domain.Session{ID: "sess-1", Scope: domain.CredentialScope{Kind: "owner"}})
			Expect(err).NotTo(HaveOccurred())
			Expect(st).To(ContainSubstring("ae-1"))

			st, err = tx.SearchAuthorityStamp(domain.Session{ID: "cred-1", Scope: domain.CredentialScope{Kind: "workflow"}})
			Expect(err).NotTo(HaveOccurred())
			Expect(st).To(ContainSubstring("ae-1"))
			return nil
		})).To(Succeed())

		// SearchCandidates with 2-rune literal uses instr() fallback and decodes rev>=2 metadata payload
		sel := domain.SearchSelection{
			Scope:     domain.CredentialScope{Kind: "owner"},
			Lifecycle: "all",
			Versions:  "all",
		}
		metaBody := domain.SearchNominationPrefix + "ab"
		metaDisplay := `{"literal":"alpha","display":"Alpha Display"}`
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT c\.chunk_id,u\.version_id FROM search_chunks c JOIN search_units u`).
			WithArgs(int64(0), int64(100), domain.SearchSliceRows).
			WillReturnRows(sqlmock.NewRows("cid", "vid").AddRow(int64(7), "v1"))
		mock.ExpectQuery(`instr\(c\.title,\?\)>0 OR instr\(c\.path,\?\)>0`).
			WillReturnRows(sqlmock.NewRows(
				"uid", "vid", "kind", "pp", "rid", "sid", "title", "ih", "st", "bst", "ast", "rsn",
				"cid", "part", "ord", "ct", "cp", "cterm", "cb", "cdb", "meta", "bef", "aft", "rev", "neigh",
			).AddRow(
				int64(1), "v1", "page", "index.html", "", "", "Home", "h", "ready", "complete", "not_applicable", "",
				int64(7), "metadata", int64(0), "Home", "index.html", "", metaBody, metaDisplay, []byte(`{}`), "", "", int64(2), "",
			))
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			slice, err := tx.SearchCandidates(sel, "ab", 0, 100)
			Expect(err).NotTo(HaveOccurred())
			Expect(slice.Examined).To(Equal(1))
			Expect(slice.After).To(Equal(int64(7)))
			Expect(slice.Candidates).To(HaveLen(1))
			Expect(slice.Candidates[0].Chunk.Body).To(Equal("alpha"))
			Expect(slice.Candidates[0].Chunk.DisplayBody).To(Equal("Alpha Display"))
			return nil
		})).To(Succeed())

		// SearchCandidates with >=3-rune literal uses FTS MATCH nomination with doubled quotes
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT c\.chunk_id,u\.version_id FROM search_chunks c JOIN search_units u`).
			WithArgs(int64(0), int64(100), domain.SearchSliceRows).
			WillReturnRows(sqlmock.NewRows("cid", "vid").AddRow(int64(9), "v1"))
		mock.ExpectQuery(`search_words MATCH \? AND rowid BETWEEN \? AND \?`).
			WillReturnRows(sqlmock.NewRows(
				"uid", "vid", "kind", "pp", "rid", "sid", "title", "ih", "st", "bst", "ast", "rsn",
				"cid", "part", "ord", "ct", "cp", "cterm", "cb", "cdb", "meta", "bef", "aft", "rev", "neigh",
			))
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			slice, err := tx.SearchCandidates(sel, `a"bdef`, 0, 100)
			Expect(err).NotTo(HaveOccurred())
			Expect(slice.Examined).To(Equal(1))
			Expect(slice.Candidates).To(BeEmpty())
			return nil
		})).To(Succeed())

		// MergeSearch executes FTS merge command for table 0 and 1
		mock.ExpectBegin()
		mock.ExpectExec(`INSERT INTO search_words\(search_words,rank\)VALUES\('merge',\?\)`).
			WithArgs(domain.SearchMergePages).WillReturnResult(0, 1)
		mock.ExpectExec(`INSERT INTO search_grams\(search_grams,rank\)VALUES\('merge',\?\)`).
			WithArgs(domain.SearchMergePages).WillReturnResult(0, 1)
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.MergeSearch(0, domain.SearchMergePages)).To(Succeed())
			return tx.MergeSearch(1, domain.SearchMergePages)
		})).To(Succeed())

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("verifies backlinks ReferenceIndexDefinition, ReindexReferences, RebuildIndexes, CanonicalEdgeKey, and HasIndexedEdge", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		expectedDDL := regexp.MustCompile(`(?s)CREATE INDEX authored_edges_target.*?;`).FindString(migrations[8])
		Expect(normalizeReferenceSQL("  CREATE  INDEX   foo;\n")).To(Equal("CREATE INDEX foo"))

		// ReferenceIndexDefinition: missing, changed, and matching
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT sql FROM sqlite_master WHERE type='index' AND name='authored_edges_target'`).
			WillReturnError(sql.ErrNoRows)
		mock.ExpectQuery(`SELECT sql FROM sqlite_master WHERE type='index' AND name='authored_edges_target'`).
			WillReturnRows(sqlmock.NewRows("sql").AddRow("CREATE INDEX authored_edges_target ON authored_edges(from_version_id)"))
		mock.ExpectQuery(`SELECT sql FROM sqlite_master WHERE type='index' AND name='authored_edges_target'`).
			WillReturnRows(sqlmock.NewRows("sql").AddRow(expectedDDL))
		mock.ExpectExec(`REINDEX main\.authored_edges_target`).WillReturnResult(0, 0)
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			reason, err := tx.ReferenceIndexDefinition()
			Expect(err).NotTo(HaveOccurred())
			Expect(reason).To(Equal("reverse_index_definition_missing"))

			reason, err = tx.ReferenceIndexDefinition()
			Expect(err).NotTo(HaveOccurred())
			Expect(reason).To(Equal("reverse_index_definition_changed"))

			return tx.ReindexReferences()
		})).To(Succeed())

		// ReindexReferences refuses changed definition before executing REINDEX
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT sql FROM sqlite_master WHERE type='index' AND name='authored_edges_target'`).
			WillReturnRows(sqlmock.NewRows("sql").AddRow("CREATE INDEX authored_edges_target ON authored_edges(wrong_col)"))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.ReindexReferences()
		})).To(MatchError(domain.ErrUnsupportedDerivedData))

		// RebuildIndexes refuses when an active derived job exists
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT EXISTS\(SELECT 1 FROM derived_work w JOIN jobs j`).
			WithArgs("v1", "references").WillReturnRows(sqlmock.NewRows("ex").AddRow(true))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.RebuildIndexes("v1", "references")
			return err
		})).To(MatchError(domain.ErrConflict))

		// CanonicalEdgeKey requires exactly 1 row; HasIndexedEdge matches RowID
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT rowid,target_version_id,target_page_path,target_region_id,from_version_id,metadata_reference_id FROM authored_edges NOT INDEXED WHERE rowid=\?`).
			WithArgs(int64(42)).WillReturnRows(sqlmock.NewRows("r", "tv", "tp", "tr", "fv", "mr"))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.CanonicalEdgeKey(42)
			return err
		})).To(MatchError(domain.ErrContentIntegrity))

		key := domain.EdgeKey{RowID: 7, TargetVersion: "v2", SourceVersion: "v1", Reference: "ref-1"}
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT rowid,target_version_id,target_page_path,target_region_id,from_version_id,metadata_reference_id FROM authored_edges INDEXED BY authored_edges_target`).
			WillReturnRows(sqlmock.NewRows("r", "tv", "tp", "tr", "fv", "mr").AddRow(int64(7), "v2", nil, nil, "v1", "ref-1"))
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			ok, err := tx.HasIndexedEdge(key)
			Expect(err).NotTo(HaveOccurred())
			Expect(ok).To(BeTrue())
			return nil
		})).To(Succeed())

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})
})
