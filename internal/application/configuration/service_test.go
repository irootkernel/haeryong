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
	// Schedule impact reports scheduler_available=true, reason=nil, and distinguishes preserves_existing_basis vs future_only_recompute
	schedImpUnchanged := scheduleImpact(oldCfg, nextCfg)
	Expect(schedImpUnchanged["scheduler_available"]).To(Equal(true))
	Expect(schedImpUnchanged["reason"]).To(BeNil())
	Expect(schedImpUnchanged["effective_timing"]).To(Equal("preserves_existing_basis"))

	changedSchedCfg := decodeDefault()
	changedSchedCfg["maintenance"].(map[string]any)["schedule"].(map[string]any)["mode"] = "interval"
	changedSchedCfg["maintenance"].(map[string]any)["schedule"].(map[string]any)["interval_seconds"] = 300
	schedImpChanged := scheduleImpact(oldCfg, changedSchedCfg)
	Expect(schedImpChanged["scheduler_available"]).To(Equal(true))
	Expect(schedImpChanged["reason"]).To(BeNil())
	Expect(schedImpChanged["effective_timing"]).To(Equal("future_only_recompute"))

	_ = json.Number("1")
	_ = time.Second
})
