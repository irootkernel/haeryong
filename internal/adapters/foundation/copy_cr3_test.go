package foundation

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

var _ = Describe("CR3 restore terminal replay and owned-identity invariants", Label("unit"), func() {
	DescribeTable("CR3 G2 terminal replay ignores later dataset collisions and never touches DB for known bindings", func(failed bool) {
		ctx := context.Background()
		fsys := memfs.New()
		prof := sampleRestoreProfile("/cr3-replay")
		firstID, laterID, boundAlias, newAlias := testUUID(450), testUUID(451), testUUID(452), testUUID(453)

		term := restoreTerminal{
			ID:      firstID,
			Profile: prof.ProfileID,
			Result:  map[string]any{"state": "complete"},
		}
		if failed {
			term.Error = "restore_health_failed"
			term.Result["state"] = "rolled_back"
		}
		writeMemRestoreJSON(fsys, path.Join(prof.DataDir, "runtime", "restore-result-"+firstID+".json"), term)
		writeMemRestoreJSON(fsys, path.Join(prof.DataDir, "runtime", "restore-operation-"+boundAlias+".json"), firstID)
		// Later restore now occupies restore-active.json.
		writeMemRestoreJSON(fsys, path.Join(prof.DataDir, "runtime", "restore-active.json"), restoreSwitch{ID: laterID, Phase: "complete"})

		dbCalls := 0
		var dbKeys []string
		dbCheck := func(_ context.Context, _ service.Profile, _ string, keys []string) error {
			dbCalls++
			dbKeys = append([]string(nil), keys...)
			return domain.ErrConflict
		}

		// Natural replay (nil) and already-bound alias replay require zero DB checks!
		Expect(admitRestoreBindingsFS(ctx, memRestoreFS{fs: fsys}, prof, firstID, nil, dbCheck)).To(Succeed())
		Expect(admitRestoreBindingsFS(ctx, memRestoreFS{fs: fsys}, prof, firstID, []string{boundAlias}, dbCheck)).To(Succeed())
		Expect(dbCalls).To(Equal(0))

		// Introducing a brand-new alias MUST invoke DB admission check and propagate ErrConflict.
		err := admitRestoreBindingsFS(ctx, memRestoreFS{fs: fsys}, prof, firstID, []string{newAlias}, dbCheck)
		Expect(err).To(MatchError(domain.ErrConflict))
		Expect(dbCalls).To(Equal(1))
		Expect(dbKeys).To(Equal([]string{newAlias}))
	},
		Entry("success", false),
		Entry("rolled-back failure", true),
	)

	It("CR3 G2 latest completed restore with existing alias still checks DB projection keys", func() {
		ctx := context.Background()
		fsys := memfs.New()
		prof := sampleRestoreProfile("/cr3-latest")
		firstID, boundAlias := testUUID(454), testUUID(455)

		writeMemRestoreJSON(fsys, path.Join(prof.DataDir, "runtime", "restore-result-"+firstID+".json"),
			restoreTerminal{ID: firstID, Profile: prof.ProfileID, Result: map[string]any{"state": "complete"}})
		writeMemRestoreJSON(fsys, path.Join(prof.DataDir, "runtime", "restore-operation-"+boundAlias+".json"), firstID)
		// firstID is still the latest active restore (success).
		writeMemRestoreJSON(fsys, path.Join(prof.DataDir, "runtime", "restore-active.json"), restoreSwitch{ID: firstID, Phase: "complete"})

		var seen []string
		err := admitRestoreBindingsFS(ctx, memRestoreFS{fs: fsys}, prof, firstID, []string{boundAlias}, func(_ context.Context, _ service.Profile, _ string, keys []string) error {
			seen = keys
			return nil
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(seen).To(Equal([]string{firstID, boundAlias}))
	})

	DescribeTable("CR3 G2 owned role and profile identity refuse foreign adoption", func(mode string) {
		ctx := context.Background()
		oldProf := sampleRestoreProfile("/cr3-owned")
		planID := testUUID(460)
		newLib := domain.Library{
			ID:                testUUID(461),
			ProfileID:         oldProf.ProfileID,
			RuntimeGeneration: "incoming-rt",
			AuthEpoch:         "incoming-ae",
			StreamEpoch:       "incoming-se",
		}
		newKey := "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
		state := sampleRestoreSwitch(planID, oldProf, newLib, newKey, "switching")

		switch mode {
		case "profile":
			tampered := oldProf
			tampered.ControlKey = strings.Repeat("ab", 32)
			Expect(ownedRestorePaths(tampered, state)).To(MatchError(domain.ErrContentIntegrity))
		case "staging_path":
			tampered := state
			tampered.Staging = "/cr3-owned/foreign-staging"
			Expect(ownedRestorePaths(oldProf, tampered)).To(MatchError(domain.ErrContentIntegrity))
		case "incoming_runtime":
			f := newMemFoundationFixture()
			updatedProf := oldProf
			updatedProf.LibraryID = newLib.ID
			updatedProf.ControlKey = newKey
			holdJSON, _ := json.Marshal(domain.RecoveryHold{ID: planID, State: "pending"})

			f.mock.ExpectBegin()
			f.mock.ExpectQuery(`SELECT library_id,profile_id,schema_revision,runtime_generation,stream_epoch,auth_epoch,unfiled_project_id FROM libraries`).
				WillReturnRows(sqlmock.NewRows("library_id", "profile_id", "schema_revision", "runtime_generation", "stream_epoch", "auth_epoch", "unfiled_project_id").
					AddRow(newLib.ID, newLib.ProfileID, 30, "foreign-runtime", newLib.StreamEpoch, newLib.AuthEpoch, testUUID(462)))
			f.mock.ExpectQuery(`SELECT value FROM recovery_holds WHERE singleton=1`).
				WillReturnRows(sqlmock.NewRows("value").AddRow(holdJSON))
			f.mock.ExpectRollback()

			err := f.s.checkRestoreIdentity(ctx, updatedProf, state)
			Expect(errors.Is(err, domain.ErrContentIntegrity)).To(BeTrue())
			Expect(f.mock.ExpectationsWereMet()).To(Succeed())
		}
	},
		Entry("profile identity", "profile"),
		Entry("staging path identity", "staging_path"),
		Entry("incoming runtime identity", "incoming_runtime"),
	)
})
