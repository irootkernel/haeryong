package configuration

import (
	"encoding/json"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = It("TestRetentionImpactAndRegisteredProjectValidation", Label("unit"), func() {
	oldCfg := decodeDefault()
	nextCfg := decodeDefault()

	// Indefinite -> finite reduces retention duration and requires confirmation
	nextCfg["retention"].(map[string]any)["backups"] = "7d"
	imp, confirm := retentionImpact(oldCfg, nextCfg, "2026-10-12T00:00:00Z")
	Expect(confirm).To(BeTrue())
	Expect(imp["duration_reduced"]).To(Equal(true))
	Expect(imp["purge_enablement_changed"]).To(Equal(false))
	Expect(imp["auto_purge_enabled"]).To(Equal(false))
	Expect(imp["last_verified_backup_at"]).To(Equal("2026-10-12T00:00:00Z"))
	Expect(imp["effective_timing"]).To(Equal("next_eligible_lifecycle_check"))

	// Longer finite duration does not count as reduction; enabling auto_purge_enabled requires confirmation
	longerCfg := decodeDefault()
	longerCfg["retention"].(map[string]any)["backups"] = "14d"
	imp2, confirm2 := retentionImpact(nextCfg, longerCfg, nil)
	Expect(confirm2).To(BeFalse())
	Expect(imp2["duration_reduced"]).To(Equal(false))
	Expect(imp2["last_verified_backup_at"]).To(BeNil())

	longerCfg["retention"].(map[string]any)["auto_purge_enabled"] = true
	imp3, confirm3 := retentionImpact(nextCfg, longerCfg, nil)
	Expect(confirm3).To(BeTrue())
	Expect(imp3["purge_enablement_changed"]).To(Equal(true))
	Expect(imp3["auto_purge_enabled"]).To(Equal(true))

	// Registered project validation allows empty selected_projects and rejects unknown root/project IDs
	known := map[string]bool{"00000000-0000-0000-0000-000000000001": true}
	Expect(validateRegisteredProjects(oldCfg, nil, known)).To(Succeed())

	withRegistered := Merge(oldCfg, map[string]any{
		"maintenance": map[string]any{
			"project_ids": []any{"00000000-0000-0000-0000-000000000001"},
		},
		"projects": map[string]any{
			"00000000-0000-0000-0000-000000000001": map[string]any{
				"maintenance": map[string]any{
					"project_ids": []any{"00000000-0000-0000-0000-000000000001"},
				},
			},
		},
	})
	Expect(validateRegisteredProjects(withRegistered, nil, known)).To(Succeed())

	unknownRoot := Merge(oldCfg, map[string]any{
		"maintenance": map[string]any{
			"project_ids": []any{"00000000-0000-0000-0000-000000000099"},
		},
	})
	Expect(validateRegisteredProjects(unknownRoot, nil, known)).To(MatchError(ContainSubstring("/maintenance/project_ids/0: existing project required")))

	unknownOverride := Merge(oldCfg, map[string]any{
		"projects": map[string]any{
			"00000000-0000-0000-0000-000000000001": map[string]any{
				"maintenance": map[string]any{
					"project_ids": []any{"00000000-0000-0000-0000-000000000099"},
				},
			},
		},
	})
	Expect(validateRegisteredProjects(unknownOverride, nil, known)).To(MatchError(ContainSubstring("/projects/00000000-0000-0000-0000-000000000001/maintenance/project_ids/0: existing project required")))

	// No-op reset on an unregistered project ID in changes is still rejected
	unknownChanges := map[string]any{
		"projects": map[string]any{
			"00000000-0000-0000-0000-000000000099": map[string]any{
				"maintenance": map[string]any{"schedule": nil},
			},
		},
	}
	Expect(validateRegisteredProjects(oldCfg, unknownChanges, known)).To(MatchError(ContainSubstring("/projects/00000000-0000-0000-0000-000000000099: existing project required")))
	// Schedule impact projects honest post-apply scheduler availability and reason
	// while distinguishing preserves_existing_basis vs future_only_recompute.
	aiOnCfg := Merge(decodeDefault(), map[string]any{"ai": map[string]any{"enabled": true}})
	aiOnNextCfg := Merge(nextCfg, map[string]any{"ai": map[string]any{"enabled": true}})
	changedSchedOffCfg := decodeDefault()
	changedSchedOffCfg["maintenance"].(map[string]any)["schedule"].(map[string]any)["mode"] = "interval"
	changedSchedOffCfg["maintenance"].(map[string]any)["schedule"].(map[string]any)["interval_seconds"] = 300
	changedSchedOnCfg := Merge(changedSchedOffCfg, map[string]any{"ai": map[string]any{"enabled": true}})

	// Staying AI ON with scheduler enabled -> available=true, reason=nil.
	schedImpOnUnchanged := scheduleImpact(aiOnCfg, aiOnNextCfg, true, true)
	Expect(schedImpOnUnchanged["scheduler_available"]).To(Equal(true))
	Expect(schedImpOnUnchanged["reason"]).To(BeNil())
	Expect(schedImpOnUnchanged["effective_timing"]).To(Equal("preserves_existing_basis"))

	schedImpOnChanged := scheduleImpact(aiOnCfg, changedSchedOnCfg, true, true)
	Expect(schedImpOnChanged["scheduler_available"]).To(Equal(true))
	Expect(schedImpOnChanged["reason"]).To(BeNil())
	Expect(schedImpOnChanged["effective_timing"]).To(Equal("future_only_recompute"))

	// Staying AI ON with runtime scheduler unavailable -> available=false, reason=feature_not_ready.
	schedImpNotReadyUnchanged := scheduleImpact(aiOnCfg, aiOnNextCfg, true, false)
	Expect(schedImpNotReadyUnchanged["scheduler_available"]).To(Equal(false))
	Expect(schedImpNotReadyUnchanged["reason"]).To(Equal("feature_not_ready"))
	Expect(schedImpNotReadyUnchanged["effective_timing"]).To(Equal("preserves_existing_basis"))

	schedImpNotReadyChanged := scheduleImpact(aiOnCfg, changedSchedOnCfg, true, false)
	Expect(schedImpNotReadyChanged["scheduler_available"]).To(Equal(false))
	Expect(schedImpNotReadyChanged["reason"]).To(Equal("feature_not_ready"))
	Expect(schedImpNotReadyChanged["effective_timing"]).To(Equal("future_only_recompute"))

	// Staying AI OFF (even if runtimeSchedulerAvailable is misconfigured true) -> available=false, reason=ai_disabled.
	for _, runtimeSched := range []bool{false, true} {
		schedImpOffUnchanged := scheduleImpact(oldCfg, nextCfg, false, runtimeSched)
		Expect(schedImpOffUnchanged["scheduler_available"]).To(Equal(false))
		Expect(schedImpOffUnchanged["reason"]).To(Equal("ai_disabled"))
		Expect(schedImpOffUnchanged["effective_timing"]).To(Equal("preserves_existing_basis"))

		schedImpOffChanged := scheduleImpact(oldCfg, changedSchedOffCfg, false, runtimeSched)
		Expect(schedImpOffChanged["scheduler_available"]).To(Equal(false))
		Expect(schedImpOffChanged["reason"]).To(Equal("ai_disabled"))
		Expect(schedImpOffChanged["effective_timing"]).To(Equal("future_only_recompute"))
	}

	// Toggling AI ON -> OFF projects post-restart disabled scheduler (ai_disabled).
	schedImpOnToOff := scheduleImpact(aiOnCfg, oldCfg, true, true)
	Expect(schedImpOnToOff["scheduler_available"]).To(Equal(false))
	Expect(schedImpOnToOff["reason"]).To(Equal("ai_disabled"))
	Expect(schedImpOnToOff["effective_timing"]).To(Equal("preserves_existing_basis"))

	// Toggling AI OFF -> ON projects post-restart enabled scheduler (reason=nil).
	schedImpOffToOn := scheduleImpact(oldCfg, aiOnCfg, false, false)
	Expect(schedImpOffToOn["scheduler_available"]).To(Equal(true))
	Expect(schedImpOffToOn["reason"]).To(BeNil())
	Expect(schedImpOffToOn["effective_timing"]).To(Equal("preserves_existing_basis"))

	schedImpOffToOnChanged := scheduleImpact(oldCfg, changedSchedOnCfg, false, false)
	Expect(schedImpOffToOnChanged["scheduler_available"]).To(Equal(true))
	Expect(schedImpOffToOnChanged["reason"]).To(BeNil())
	Expect(schedImpOffToOnChanged["effective_timing"]).To(Equal("future_only_recompute"))

	_ = json.Number("1")
	_ = time.Second
})
