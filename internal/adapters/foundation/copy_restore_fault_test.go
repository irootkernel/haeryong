package foundation

import (
	"context"
	"path"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

var _ = Describe("Protected restore terminal replay and external binding invariants", Label("unit"), func() {
	It("T-014-02-08 restoreResult and terminal record round-trip preserve exact switch state across complete and rolled_back phases", func() {
		fsys := memfs.New()
		prof := sampleRestoreProfile("/restore-test")
		newLib := domain.Library{
			ID:                testUUID(471),
			ProfileID:         prof.ProfileID,
			RuntimeGeneration: "rt-new",
			AuthEpoch:         "ae-new",
			StreamEpoch:       "se-new",
		}

		// 1. Complete phase round-trip & idempotent replay.
		completeID := testUUID(470)
		completeState := sampleRestoreSwitch(completeID, prof, newLib, prof.ControlKey, "complete")
		res := restoreResult(completeState)
		Expect(res["state"]).To(Equal("complete"))
		Expect(res["restore_id"]).To(Equal(completeID))
		Expect(res["library_id"]).To(Equal(newLib.ID))
		Expect(res["runtime_generation"]).To(Equal("rt-new"))
		Expect(res["auth_epoch"]).To(Equal("ae-new"))
		Expect(res["stream_epoch"]).To(Equal("se-new"))
		Expect(res["job_id"]).To(Equal(completeID))
		Expect(res["next_action"]).To(Equal("bootstrap_new_owner_session_then_review_restored_preferences"))

		Expect(saveRestoreTerminalFS(memRestoreFS{fs: fsys}, prof, completeState)).To(Succeed())
		Expect(saveRestoreTerminalFS(memRestoreFS{fs: fsys}, prof, completeState)).To(Succeed())
		loaded, err := loadRestoreTerminalFS(memRestoreFS{fs: fsys}, prof, completeID)
		Expect(err).NotTo(HaveOccurred())
		Expect(loaded.Error).To(BeEmpty())
		Expect(loaded.Result).To(Equal(res))

		// Conflicting phase flip on an already recorded complete plan fails with ErrConflict.
		conflicting := completeState
		conflicting.Phase = "rolled_back"
		Expect(saveRestoreTerminalFS(memRestoreFS{fs: fsys}, prof, conflicting)).To(MatchError(domain.ErrConflict))

		// 2. Rolled-back phase preserves restore_health_failed error & rolled_back result.
		rbID := testUUID(469)
		rbState := sampleRestoreSwitch(rbID, prof, newLib, prof.ControlKey, "rolled_back")
		rbRes := restoreResult(rbState)
		Expect(rbRes["state"]).To(Equal("rolled_back"))
		Expect(rbRes["restore_id"]).To(Equal(rbID))
		Expect(saveRestoreTerminalFS(memRestoreFS{fs: fsys}, prof, rbState)).To(Succeed())
		rbLoaded, err := loadRestoreTerminalFS(memRestoreFS{fs: fsys}, prof, rbID)
		Expect(err).NotTo(HaveOccurred())
		Expect(rbLoaded.Error).To(Equal("restore_health_failed"))
		Expect(rbLoaded.Result).To(Equal(rbRes))
	})

	It("Copies restore completed replay ignores later state changes while foreign aliases fail with ErrConflict", func() {
		ctx := context.Background()
		fsys := memfs.New()
		prof := sampleRestoreProfile("/restore-classes")
		planID, laterID, aliasID, conflictID, newAliasID := testUUID(472), testUUID(473), testUUID(474), testUUID(475), testUUID(476)

		// Plan completed previously and was bound to aliasID; laterID is now active.
		writeMemRestoreJSON(fsys, path.Join(prof.DataDir, "runtime", "restore-result-"+planID+".json"),
			restoreTerminal{ID: planID, Profile: prof.ProfileID, Result: map[string]any{"state": "complete", "restore_id": planID}})
		writeMemRestoreJSON(fsys, path.Join(prof.DataDir, "runtime", "restore-operation-"+aliasID+".json"), planID)
		writeMemRestoreJSON(fsys, path.Join(prof.DataDir, "runtime", "restore-active.json"), restoreSwitch{ID: laterID, Phase: "complete"})
		writeMemRestoreJSON(fsys, path.Join(prof.DataDir, "runtime", "restore-operation-"+conflictID+".json"), "another-plan")

		// Natural and bound-alias replay succeed with zero DB calls.
		dbCalls := 0
		dbCheck := func(_ context.Context, _ service.Profile, _ string, _ []string) error {
			dbCalls++
			return nil
		}
		Expect(admitRestoreBindingsFS(ctx, memRestoreFS{fs: fsys}, prof, planID, nil, dbCheck)).To(Succeed())
		Expect(admitRestoreBindingsFS(ctx, memRestoreFS{fs: fsys}, prof, planID, []string{aliasID}, dbCheck)).To(Succeed())
		Expect(dbCalls).To(Equal(0))

		// New alias on completed plan triggers DB check and succeeds when DB approves.
		Expect(admitRestoreBindingsFS(ctx, memRestoreFS{fs: fsys}, prof, planID, []string{newAliasID}, dbCheck)).To(Succeed())
		Expect(dbCalls).To(Equal(1))

		// Conflicting foreign alias fails before DB check with ErrConflict.
		err := admitRestoreBindingsFS(ctx, memRestoreFS{fs: fsys}, prof, planID, []string{conflictID}, dbCheck)
		Expect(err).To(MatchError(domain.ErrConflict))
		Expect(dbCalls).To(Equal(1))
	})
})
