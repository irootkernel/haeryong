package foundation

import (
	"encoding/json"
	"errors"
	"path"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

func writeMemRestoreJSON(fsys *memfs.MemFS, p string, v any) {
	GinkgoHelper()
	Expect(fsys.MkdirAll(path.Dir(p), 0700)).To(Succeed())
	raw, err := json.Marshal(v)
	Expect(err).NotTo(HaveOccurred())
	Expect(fsys.WriteFile(p, raw, 0600)).To(Succeed())
}

var _ = Describe("CR2 restore external bindings and terminal record invariants", Label("unit"), func() {
	DescribeTable("CR2 G2 natural alias receipt namespace rejects colliding plan, result, or active IDs", func(mode string) {
		fsys := memfs.New()
		prof := sampleRestoreProfile("/cr2")
		firstID := testUUID(430)
		aliasID := testUUID(431)

		switch mode {
		case "completed":
			writeMemRestoreJSON(fsys, path.Join(prof.DataDir, "runtime", "restore-result-"+aliasID+".json"),
				restoreTerminal{ID: aliasID, Profile: prof.ProfileID, Result: map[string]any{"state": "complete"}})
		case "planned":
			writeMemRestoreJSON(fsys, path.Join(prof.DataDir, "runtime", "restore-plan-"+aliasID+".json"),
				RestorePlan{ID: aliasID})
		case "active":
			writeMemRestoreJSON(fsys, path.Join(prof.DataDir, "runtime", "restore-active.json"),
				restoreSwitch{ID: aliasID, Phase: "complete"})
		}

		_, err := restoreExternalBindingsFS(memRestoreFS{fs: fsys}, prof, firstID, []string{aliasID})
		Expect(err).To(MatchError(domain.ErrConflict))
		// No alias file was written on refusal.
		_, statErr := fsys.Lstat(path.Join(prof.DataDir, "runtime", "restore-operation-"+aliasID+".json"))
		Expect(statErr).To(HaveOccurred())
	},
		Entry("completed natural", "completed"),
		Entry("unexecuted natural", "planned"),
		Entry("active switch natural", "active"),
	)

	DescribeTable("CR2 G8 visible older terminal record adoption repeats failed parent sync", func(attempts int) {
		fsys := memfs.New()
		prof := sampleRestoreProfile("/cr2-sync")
		firstID := testUUID(432)
		newLib := domain.Library{ID: testUUID(433), ProfileID: prof.ProfileID, RuntimeGeneration: "rt-1"}
		state := sampleRestoreSwitch(firstID, prof, newLib, prof.ControlKey, "complete")

		// Seed already-visible terminal record.
		Expect(saveRestoreTerminalFS(memRestoreFS{fs: fsys}, prof, state)).To(Succeed())

		failure := errors.New("actual runtime parent sync failure")
		calls := 0
		for i := 0; i < attempts; i++ {
			err := saveRestoreTerminalFS(memRestoreFS{fs: fsys}, prof, state, func(at string) error {
				if at == "record_parent_sync:restore-result-"+firstID+".json" {
					calls++
					return failure
				}
				return nil
			})
			Expect(err).To(MatchError(failure))
		}
		Expect(calls).To(Equal(attempts))
		// Clean retry succeeds without modifying record.
		Expect(saveRestoreTerminalFS(memRestoreFS{fs: fsys}, prof, state)).To(Succeed())
	},
		Entry("single retry fault", 1),
		Entry("repeated retry faults", 2),
	)

	It("CR2 G2 all namespace bindings are preflighted and natural admission cannot follow a foreign alias", func() {
		fsys := memfs.New()
		prof := sampleRestoreProfile("/cr2-preflight")
		firstID, secondID, freshID, plannedID := testUUID(434), testUUID(435), testUUID(436), testUUID(437)

		writeMemRestoreJSON(fsys, path.Join(prof.DataDir, "runtime", "restore-result-"+secondID+".json"),
			restoreTerminal{ID: secondID, Profile: prof.ProfileID, Result: map[string]any{"state": "complete"}})

		// Preflighting (freshID, secondID) fails atomically and leaves no freshID alias file.
		_, err := restoreExternalBindingsFS(memRestoreFS{fs: fsys}, prof, firstID, []string{freshID, secondID})
		Expect(err).To(MatchError(domain.ErrConflict))
		_, statErr := fsys.Lstat(path.Join(prof.DataDir, "runtime", "restore-operation-"+freshID+".json"))
		Expect(statErr).To(HaveOccurred())

		// Durable foreign operation binding on plannedID -> firstID refuses natural admission of plannedID.
		writeMemRestoreJSON(fsys, path.Join(prof.DataDir, "runtime", "restore-operation-"+plannedID+".json"), firstID)
		_, err = restoreExternalBindingsFS(memRestoreFS{fs: fsys}, prof, plannedID, nil)
		Expect(err).To(MatchError(domain.ErrConflict))

		// Invalid non-UUID alias returns ErrInvalidTarget.
		_, err = restoreExternalBindingsFS(memRestoreFS{fs: fsys}, prof, firstID, []string{"not-a-uuid"})
		Expect(err).To(MatchError(domain.ErrInvalidTarget))
	})

	It("CR2 G1 rolled_back terminal record integrity rejects profile or ID tampering", func() {
		fsys := memfs.New()
		prof := sampleRestoreProfile("/cr2-term")
		planID := testUUID(438)
		newLib := domain.Library{ID: testUUID(439), ProfileID: prof.ProfileID, RuntimeGeneration: "rt-1"}
		state := sampleRestoreSwitch(planID, prof, newLib, prof.ControlKey, "rolled_back")

		Expect(saveRestoreTerminalFS(memRestoreFS{fs: fsys}, prof, state)).To(Succeed())
		loaded, err := loadRestoreTerminalFS(memRestoreFS{fs: fsys}, prof, planID)
		Expect(err).NotTo(HaveOccurred())
		Expect(loaded.Error).To(Equal("restore_health_failed"))
		Expect(loaded.Result["state"]).To(Equal("rolled_back"))

		// Foreign profile cannot load this terminal record.
		otherProf := prof
		otherProf.ProfileID = testUUID(440)
		_, err = loadRestoreTerminalFS(memRestoreFS{fs: fsys}, otherProf, planID)
		Expect(err).To(MatchError(domain.ErrContentIntegrity))

		// Corrupt restore-active.json fails readRestoreSwitchFS with ErrContentIntegrity.
		Expect(fsys.WriteFile(path.Join(prof.DataDir, "runtime", "restore-active.json"), []byte(`{"ID":"not-uuid"}`), 0600)).To(Succeed())
		_, err = readRestoreSwitchFS(memRestoreFS{fs: fsys}, prof)
		Expect(err).To(MatchError(domain.ErrContentIntegrity))
	})
})
