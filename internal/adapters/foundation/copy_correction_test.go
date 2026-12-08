package foundation

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

func sampleRestoreProfile(dataDir string) service.Profile {
	return service.Profile{
		Format:       2,
		ProfileID:    testUUID(401),
		LibraryID:    testUUID(402),
		DataDir:      dataDir,
		ControlKey:   "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		StorageState: "ready",
	}
}

func sampleRestoreSwitch(id string, oldProf service.Profile, newLib domain.Library, newKey, phase string) restoreSwitch {
	return restoreSwitch{
		ID:         id,
		Phase:      phase,
		Input:      "/backups/source-set",
		Staging:    path.Join(oldProf.DataDir, ".restore-"+id+".staging"),
		Rollback:   path.Join(oldProf.DataDir, ".restore-"+id+".prior"),
		OldProfile: oldProf,
		OldLibrary: domain.Library{ID: oldProf.LibraryID, ProfileID: oldProf.ProfileID, RuntimeGeneration: "old-rt", AuthEpoch: "old-auth", StreamEpoch: "old-stream"},
		Library:    newLib,
		NewKey:     newKey,
	}
}

var _ = It("CR1 G1 rollback terminal result and identity predicates stay consistent across rollback phases", Label("unit"), func() {
	ctx := context.Background()
	fsys := memfs.New()
	oldProf := sampleRestoreProfile("/profile")
	newLib := domain.Library{
		ID:                testUUID(403),
		ProfileID:         oldProf.ProfileID,
		RuntimeGeneration: "new-rt",
		AuthEpoch:         "new-auth",
		StreamEpoch:       "new-stream",
	}
	newKey := "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	planID := testUUID(404)

	state := sampleRestoreSwitch(planID, oldProf, newLib, newKey, "rolled_back")
	Expect(ownedRestorePaths(oldProf, state)).To(Succeed())

	// Updated profile matches new library + new control key
	updatedProf := oldProf
	updatedProf.LibraryID = newLib.ID
	updatedProf.ControlKey = newKey
	Expect(ownedRestorePaths(updatedProf, state)).To(Succeed())

	// Saving terminal record for rolled_back records restore_health_failed and round-trips cleanly.
	Expect(saveRestoreTerminalFS(memRestoreFS{fs: fsys}, oldProf, state)).To(Succeed())
	loaded, err := loadRestoreTerminalFS(memRestoreFS{fs: fsys}, oldProf, planID)
	Expect(err).NotTo(HaveOccurred())
	Expect(loaded.ID).To(Equal(planID))
	Expect(loaded.Profile).To(Equal(oldProf.ProfileID))
	Expect(loaded.Error).To(Equal("restore_health_failed"))
	Expect(loaded.Result["state"]).To(Equal("rolled_back"))

	// Check restoreIdentity against sqlmock for matching and mismatched recovery hold / runtime.
	f := newMemFoundationFixture()
	holdJSON, _ := json.Marshal(domain.RecoveryHold{ID: planID, State: "pending"})
	f.mock.ExpectBegin()
	f.mock.ExpectQuery(`SELECT library_id,profile_id,schema_revision,runtime_generation,stream_epoch,auth_epoch,unfiled_project_id FROM libraries`).
		WillReturnRows(sqlmock.NewRows("library_id", "profile_id", "schema_revision", "runtime_generation", "stream_epoch", "auth_epoch", "unfiled_project_id").
			AddRow(newLib.ID, newLib.ProfileID, 30, newLib.RuntimeGeneration, newLib.StreamEpoch, newLib.AuthEpoch, testUUID(405)))
	f.mock.ExpectQuery(`SELECT value FROM recovery_holds WHERE singleton=1`).
		WillReturnRows(sqlmock.NewRows("value").AddRow(holdJSON))
	f.mock.ExpectCommit()
	Expect(f.s.checkRestoreIdentity(ctx, updatedProf, state)).To(Succeed())

	// Mismatched ControlKey refuses before even opening a DB tx.
	badProf := updatedProf
	badProf.ControlKey = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	Expect(f.s.checkRestoreIdentity(ctx, badProf, state)).To(MatchError(domain.ErrContentIntegrity))
	Expect(f.mock.ExpectationsWereMet()).To(Succeed())
})

var _ = It("CR1 G2 completion-record failure retries without rollback or drift", Label("unit"), func() {
	fsys := memfs.New()
	prof := sampleRestoreProfile("/terminal")
	planID := testUUID(410)
	newLib := domain.Library{ID: testUUID(411), ProfileID: prof.ProfileID, RuntimeGeneration: "rt-1", AuthEpoch: "ae-1", StreamEpoch: "se-1"}
	state := sampleRestoreSwitch(planID, prof, newLib, prof.ControlKey, "complete")

	failure := errors.New("terminal record sync unavailable")
	calls := 0
	err := saveRestoreTerminalFS(memRestoreFS{fs: fsys}, prof, state, func(at string) error {
		if at == "record_parent_sync:restore-result-"+planID+".json" {
			calls++
			return failure
		}
		return nil
	})
	Expect(err).To(MatchError(failure))
	Expect(calls).To(Equal(1))

	// Retrying saveRestoreTerminalFS after fault clears succeeds idempotently on the existing record.
	Expect(saveRestoreTerminalFS(memRestoreFS{fs: fsys}, prof, state)).To(Succeed())
	Expect(saveRestoreTerminalFS(memRestoreFS{fs: fsys}, prof, state)).To(Succeed())

	// Attempting to overwrite the terminal record with a conflicting phase fails with ErrConflict.
	drifted := state
	drifted.Phase = "rolled_back"
	Expect(saveRestoreTerminalFS(memRestoreFS{fs: fsys}, prof, drifted)).To(MatchError(domain.ErrConflict))
})

var _ = It("T-009-01-03 retentionDuration and ownedBackupTx enforce policy and origin ownership bounds", Label("unit"), func() {
	// Duration parsing covers indefinite, valid units, and rejects non-positive/invalid specs.
	_, ok := retentionDuration("indefinite")
	Expect(ok).To(BeFalse())
	d, ok := retentionDuration("1s")
	Expect(ok).To(BeTrue())
	Expect(d).To(Equal(time.Second))
	d, ok = retentionDuration("2w")
	Expect(ok).To(BeTrue())
	Expect(d).To(Equal(14 * 24 * time.Hour))
	for _, bad := range []string{"", "0s", "-5m", "10x", "9999999999999999999w"} {
		_, ok = retentionDuration(bad)
		Expect(ok).To(BeFalse(), bad)
	}

	// ownedBackupTx refuses foreign runtime_generation (e.g. restored origin backup row).
	f := newMemFoundationFixture()
	ownerID := testUUID(420)
	setID := testUUID(421)
	originSet := domain.CopySet{
		ID: setID, Kind: "backup", Stage: "complete",
		LibraryID: f.profile.LibraryID, OwnerID: ownerID,
		Runtime: "origin-runtime-gen", Directory: "/backups/" + setID,
	}
	setJSON, _ := json.Marshal(originSet)
	cfgJSON := []byte(`{"security":{"pairing_expiry_seconds":300}}`)

	f.mock.ExpectBegin()
	f.mock.ExpectQuery(`SELECT library_id,profile_id,schema_revision,runtime_generation,stream_epoch,auth_epoch,unfiled_project_id FROM libraries`).
		WillReturnRows(sqlmock.NewRows("library_id", "profile_id", "schema_revision", "runtime_generation", "stream_epoch", "auth_epoch", "unfiled_project_id").
			AddRow(f.profile.LibraryID, f.profile.ProfileID, 30, "restored-runtime-gen", "se", "ae", testUUID(422)))
	f.mock.ExpectQuery(`SELECT library_id,auth_epoch,principal_id FROM libraries,auth_owner`).
		WillReturnRows(sqlmock.NewRows("library_id", "auth_epoch", "principal_id").AddRow(f.profile.LibraryID, "ae", ownerID))
	f.mock.ExpectQuery(`SELECT validated_json FROM config_revisions`).
		WillReturnRows(sqlmock.NewRows("validated_json").AddRow(cfgJSON))
	f.mock.ExpectQuery(`SELECT value FROM copy_sets WHERE set_id=\?`).
		WithArgs(setID).WillReturnRows(sqlmock.NewRows("value").AddRow(setJSON))
	f.mock.ExpectRollback()

	err := f.s.Write(context.Background(), func(tx app.WriteTx) error {
		_, _, _, err := ownedBackupTx(tx, f.profile.ProfileID, originSet, "complete")
		return err
	})
	Expect(err).To(MatchError(domain.ErrDenied))
	Expect(f.mock.ExpectationsWereMet()).To(Succeed())
})
