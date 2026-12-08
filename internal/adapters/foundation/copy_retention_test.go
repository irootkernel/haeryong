package foundation

import (
	"context"
	"encoding/json"
	"path"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/application/retention"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

var _ = Describe("T00905 Foundation Guarded Backup Retirement, Ownership & Protected Trees", Label("unit"), func() {
	It("T00905-P1 manifestMatchesBackupRow binds fallback ownership strictly to set, library, profile, snapshot, inventory, and object count", func() {
		profID, libID, setID := testUUID(501), testUUID(502), testUUID(503)
		lib := domain.Library{ID: libID, ProfileID: profID, RuntimeGeneration: "rt-1"}
		row := domain.CopySet{
			ID:           setID,
			LibraryID:    libID,
			SnapshotSHA:  testSHA256("snapshot"),
			InventorySHA: testSHA256("inventory"),
			ObjectCount:  7,
		}
		valid := backupManifest{
			SetID:           setID,
			LibraryID:       libID,
			OriginProfileID: profID,
			SnapshotSHA:     row.SnapshotSHA,
			InventorySHA:    row.InventorySHA,
			ObjectCount:     7,
		}
		Expect(manifestMatchesBackupRow(valid, row, lib, profID)).To(BeTrue())

		// Foreign profile (e.g. checksum-coherent backup from another profile) MUST be refused.
		foreignProfile := valid
		foreignProfile.OriginProfileID = testUUID(599)
		Expect(manifestMatchesBackupRow(foreignProfile, row, lib, profID)).To(BeFalse())

		// Foreign library MUST be refused.
		foreignLib := valid
		foreignLib.LibraryID = testUUID(598)
		Expect(manifestMatchesBackupRow(foreignLib, row, lib, profID)).To(BeFalse())

		// Foreign set_id MUST be refused.
		foreignSet := valid
		foreignSet.SetID = testUUID(597)
		Expect(manifestMatchesBackupRow(foreignSet, row, lib, profID)).To(BeFalse())

		// Mismatched snapshot, inventory, or object count MUST be refused.
		badSnap := valid
		badSnap.SnapshotSHA = testSHA256("other-snap")
		Expect(manifestMatchesBackupRow(badSnap, row, lib, profID)).To(BeFalse())

		badInv := valid
		badInv.InventorySHA = testSHA256("other-inv")
		Expect(manifestMatchesBackupRow(badInv, row, lib, profID)).To(BeFalse())

		badCount := valid
		badCount.ObjectCount = 8
		Expect(manifestMatchesBackupRow(badCount, row, lib, profID)).To(BeFalse())

		// Empty SnapshotSHA or InventorySHA in row MUST never match.
		emptySnapRow := row
		emptySnapRow.SnapshotSHA = ""
		Expect(manifestMatchesBackupRow(valid, emptySnapRow, lib, profID)).To(BeFalse())
	})

	It("T00905-P1 listOwnedCompleteBackupsNewestFirst filters foreign/incomplete backups and sorts newest first", func() {
		ctx := context.Background()
		f := newMemFoundationFixture()
		ownerID := testUUID(510)
		cfgJSON := []byte(`{"security":{"pairing_expiry_seconds":300}}`)

		sOld := domain.CopySet{ID: testUUID(511), Kind: "backup", Stage: "complete", Runtime: "rt-1", LibraryID: f.profile.LibraryID, OwnerID: ownerID, CompletedAt: "2026-11-20T08:00:00Z"}
		sNew := domain.CopySet{ID: testUUID(512), Kind: "backup", Stage: "complete", Runtime: "rt-1", LibraryID: f.profile.LibraryID, OwnerID: ownerID, CompletedAt: "2026-11-20T10:00:00Z"}
		sForeignRT := domain.CopySet{ID: testUUID(513), Kind: "backup", Stage: "complete", Runtime: "origin-rt", LibraryID: f.profile.LibraryID, OwnerID: ownerID, CompletedAt: "2026-11-20T11:00:00Z"}
		sIncomplete := domain.CopySet{ID: testUUID(514), Kind: "backup", Stage: "copying", Runtime: "rt-1", LibraryID: f.profile.LibraryID, OwnerID: ownerID, CompletedAt: "2026-11-20T11:30:00Z"}

		bOld, _ := json.Marshal(sOld)
		bNew, _ := json.Marshal(sNew)
		bFor, _ := json.Marshal(sForeignRT)
		bInc, _ := json.Marshal(sIncomplete)

		f.mock.ExpectBegin()
		f.mock.ExpectQuery(`SELECT library_id,profile_id,schema_revision,runtime_generation,stream_epoch,auth_epoch,unfiled_project_id FROM libraries`).
			WillReturnRows(sqlmock.NewRows("library_id", "profile_id", "schema_revision", "runtime_generation", "stream_epoch", "auth_epoch", "unfiled_project_id").
				AddRow(f.profile.LibraryID, f.profile.ProfileID, 30, "rt-1", "se", "ae", testUUID(515)))
		f.mock.ExpectQuery(`SELECT library_id,auth_epoch,principal_id FROM libraries,auth_owner`).
			WillReturnRows(sqlmock.NewRows("library_id", "auth_epoch", "principal_id").AddRow(f.profile.LibraryID, "ae", ownerID))
		f.mock.ExpectQuery(`SELECT validated_json FROM config_revisions`).
			WillReturnRows(sqlmock.NewRows("validated_json").AddRow(cfgJSON))
		f.mock.ExpectQuery(`SELECT value FROM copy_sets WHERE`).
			WithArgs("backup", "backup", "", 64).
			WillReturnRows(sqlmock.NewRows("value").AddRow(bOld).AddRow(bNew).AddRow(bFor).AddRow(bInc))
		f.mock.ExpectCommit()

		sets, _, _, err := f.s.listOwnedCompleteBackupsNewestFirst(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(sets).To(HaveLen(2))
		Expect(sets[0].ID).To(Equal(sNew.ID))
		Expect(sets[1].ID).To(Equal(sOld.ID))
		Expect(f.mock.ExpectationsWereMet()).To(Succeed())
	})

	It("T00905-P3 retirement state transitions (commitBackupExpired, markRetirementUnavailable, scheduleRetirementRetry) and exponential backoff use exact stages and audit metadata", func() {
		ctx := context.Background()
		baseTime := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		clk := retention.NewFakeClock(baseTime)

		// Backoff ladder: 1s, 5s, 15s, 60s, 5m (capped).
		Expect(retirementBackoff(1, clk.WallNow())).To(Equal(baseTime.Add(time.Second).Format(time.RFC3339Nano)))
		Expect(retirementBackoff(2, clk.WallNow())).To(Equal(baseTime.Add(5 * time.Second).Format(time.RFC3339Nano)))
		Expect(retirementBackoff(3, clk.WallNow())).To(Equal(baseTime.Add(15 * time.Second).Format(time.RFC3339Nano)))
		Expect(retirementBackoff(4, clk.WallNow())).To(Equal(baseTime.Add(60 * time.Second).Format(time.RFC3339Nano)))
		Expect(retirementBackoff(5, clk.WallNow())).To(Equal(baseTime.Add(5 * time.Minute).Format(time.RFC3339Nano)))
		Expect(retirementBackoff(99, clk.WallNow())).To(Equal(baseTime.Add(5 * time.Minute).Format(time.RFC3339Nano)))

		f := newMemFoundationFixture()
		f.s.SetClock(clk)
		set := domain.CopySet{
			ID:                       testUUID(520),
			Kind:                     "backup",
			Stage:                    "retiring_custody",
			RetirementConfigRevision: 4,
			RetirementRunJobID:       testUUID(521),
		}

		// 1. commitBackupExpired -> transitions to expired and appends audit with config revision 4.
		f.mock.ExpectBegin()
		f.mock.ExpectExec(`UPDATE copy_sets SET stage=\?,value=\? WHERE set_id=\? AND stage=\?`).
			WithArgs("expired", sqlmock.AnyArg(), set.ID, "retiring_custody").WillReturnResult(0, 1)
		f.mock.ExpectExec(`INSERT INTO retention_audit`).
			WithArgs(sqlmock.AnyArg(), set.RetirementRunJobID, int64(4), "backups", "backup_set", set.ID, "expired", "post_custody_unlink_reconciled", sqlmock.AnyArg(), baseTime.Format(time.RFC3339Nano)).
			WillReturnResult(1, 1)
		f.mock.ExpectCommit()

		outcome, reason, err := f.s.commitBackupExpired(ctx, set, "retiring_custody", "post_custody_unlink_reconciled", "reconciled", clk.WallNow())
		Expect(err).NotTo(HaveOccurred())
		Expect(outcome).To(Equal("expired"))
		Expect(reason).To(Equal("post_custody_unlink_reconciled"))

		// 2. markRetirementUnavailable -> transitions expiring -> retirement_unavailable with protected audit.
		expiring := set
		expiring.Stage = "expiring"
		f.mock.ExpectBegin()
		f.mock.ExpectExec(`UPDATE copy_sets SET stage=\?,value=\? WHERE set_id=\? AND stage=\?`).
			WithArgs("retirement_unavailable", sqlmock.AnyArg(), expiring.ID, "expiring").WillReturnResult(0, 1)
		f.mock.ExpectExec(`INSERT INTO retention_audit`).
			WithArgs(sqlmock.AnyArg(), expiring.RetirementRunJobID, int64(4), "backups", "backup_set", expiring.ID, "protected", "pre_custody_target_missing", sqlmock.AnyArg(), baseTime.Format(time.RFC3339Nano)).
			WillReturnResult(1, 1)
		f.mock.ExpectCommit()
		Expect(f.s.markRetirementUnavailable(ctx, expiring, "expiring", "pre_custody_target_missing", clk.WallNow())).To(Succeed())

		// 3. scheduleRetirementRetry -> keeps current stage and increments attempt backoff.
		f.mock.ExpectBegin()
		f.mock.ExpectExec(`UPDATE copy_sets SET stage=\?,value=\? WHERE set_id=\? AND stage=\?`).
			WithArgs("expiring", sqlmock.AnyArg(), expiring.ID, "expiring").WillReturnResult(0, 1)
		f.mock.ExpectCommit()
		Expect(f.s.scheduleRetirementRetry(ctx, expiring, "lock_busy", clk.WallNow())).To(Succeed())
		Expect(f.mock.ExpectationsWereMet()).To(Succeed())
	})

	It("T00905-P4 DiscoverProtectedTrees discovers all four protected authoring and recovery tree classes in memfs without leaking host paths", func() {
		ctx := context.Background()
		f := newMemFoundationFixture()
		f.s.readDir = f.fsys.ReadDir
		dataDir := f.profile.DataDir

		// Class 1: open_or_conflicted_authoring_roots (physical spool dir)
		Expect(f.fsys.MkdirAll(path.Join(dataDir, "storage", "provider-spool", "proj-1", "work-spool-1"), 0700)).To(Succeed())
		Expect(f.fsys.WriteFile(path.Join(dataDir, "storage", "provider-spool", "proj-1", "work-spool-1", "draft.html"), []byte("spool bytes"), 0600)).To(Succeed())

		// Class 3: retained_displaced_trees (physical retained dir)
		Expect(f.fsys.MkdirAll(path.Join(dataDir, "storage", "authoring-retained", "displaced-1"), 0700)).To(Succeed())
		Expect(f.fsys.WriteFile(path.Join(dataDir, "storage", "authoring-retained", "displaced-1", "index.html"), []byte("retained"), 0600)).To(Succeed())

		// Class 4: restore_prior_trees (physical .restore-<id>.prior dir)
		Expect(f.fsys.MkdirAll(path.Join(dataDir, ".restore-plan-1.prior"), 0700)).To(Succeed())
		Expect(f.fsys.WriteFile(path.Join(dataDir, ".restore-plan-1.prior", "marker"), []byte("restore prior"), 0600)).To(Succeed())

		// Class 2 (plus DB authoring work metadata): unresolved_install_journals
		workID := testUUID(530)
		workJSON, _ := json.Marshal(map[string]any{
			"project_id":   "proj-1",
			"status":       "open",
			"installing":   "install-journal-1",
			"displaced":    "/secret/host/path/displaced-1",
			"retained_dir": "/secret/host/path/retained-2",
		})
		f.mock.ExpectBegin()
		f.mock.ExpectQuery(`SELECT work_id,value FROM authoring_works ORDER BY work_id`).
			WillReturnRows(sqlmock.NewRows("work_id", "value").AddRow(workID, workJSON))
		f.mock.ExpectCommit()

		summary, err := f.s.DiscoverProtectedTrees(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(summary.Policy).To(Equal("indefinite_protected"))
		Expect(summary.TotalCount).To(BeNumerically(">=", 4))

		countsByClass := map[string]int{}
		for _, cls := range summary.Classes {
			Expect(cls.Policy).To(Equal("indefinite_protected"))
			countsByClass[cls.Class] = cls.Count
		}
		Expect(countsByClass["open_or_conflicted_authoring_roots"]).To(BeNumerically(">=", 2))
		Expect(countsByClass["unresolved_install_journals"]).To(Equal(1))
		Expect(countsByClass["retained_displaced_trees"]).To(Equal(2))
		Expect(countsByClass["restore_prior_trees"]).To(Equal(1))

		// Summary must never leak raw host filesystem paths.
		rawSummary, err := json.Marshal(summary)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(rawSummary)).NotTo(ContainSubstring("/secret/host/path"))
		Expect(string(rawSummary)).NotTo(ContainSubstring(dataDir))
		Expect(f.mock.ExpectationsWereMet()).To(Succeed())
	})
})
