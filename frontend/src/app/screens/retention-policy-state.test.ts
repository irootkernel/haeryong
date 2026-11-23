import test from "node:test";
import assert from "node:assert/strict";
import type { ConfigurationPlanView, ConfigurationView, RetentionEligibilityReport } from "../../client/types.ts";
import {
  PROTECTED_TREE_CLASS_ORDER,
  retentionDurationSeconds,
  retentionExecutionOverview,
  retentionPolicyChanges,
  retentionPolicyDraft,
  retentionPolicyDraftFromPlan,
  retentionPreviewSummary,
} from "./retention-policy-state.ts";

function sampleView(): ConfigurationView {
  return {
    config_revision: 4,
    configuration: {
      retention: {
        trash: "30d",
        backups: "90d",
        completed_job_detail: "90d",
        diagnostic_data: "30d",
        auto_purge_enabled: false,
      },
      network: {
        remote_enabled: true,
      },
    },
  } as unknown as ConfigurationView;
}

test("T00901 retention duration grammar rejects 0/0s/0d/negative/unitless and accepts canonical durations", () => {
  assert.equal(retentionDurationSeconds("indefinite"), Number.MAX_SAFE_INTEGER);
  assert.equal(retentionDurationSeconds("30s"), 30);
  assert.equal(retentionDurationSeconds("15m"), 900);
  assert.equal(retentionDurationSeconds("12h"), 43200);
  assert.equal(retentionDurationSeconds("30d"), 30 * 86400);
  assert.equal(retentionDurationSeconds("2w"), 14 * 86400);

  for (const invalid of ["", "0", "0s", "0d", "-1d", "30", "30y", "forever"]) {
    assert.throws(() => retentionDurationSeconds(invalid), /유효하지 않은 보관 기간/);
  }
});

test("T00901 retention changes keep duration and auto_purge_enabled separate and never touch network.remote_enabled", () => {
  const current = sampleView();
  const draft = retentionPolicyDraft(current);
  assert.deepEqual(draft, {
    trash: "30d",
    backups: "90d",
    completed_job_detail: "90d",
    diagnostic_data: "30d",
    auto_purge_enabled: false,
  });

  const nextDraft = {
    ...draft,
    backups: "14d",
    auto_purge_enabled: false,
  };
  const changes = retentionPolicyChanges(nextDraft);
  assert.deepEqual(Object.keys(changes), ["retention"]);
  assert.deepEqual(changes.retention, {
    trash: "30d",
    backups: "14d",
    completed_job_detail: "90d",
    diagnostic_data: "30d",
    auto_purge_enabled: false,
  });

  const summaryNoBackup = retentionPreviewSummary(current, nextDraft, null);
  assert.equal(summaryNoBackup.durationReduced, true);
  assert.equal(summaryNoBackup.purgeEnablementChanged, false);
  assert.equal(summaryNoBackup.autoPurgeEnabled, false);
  assert.equal(summaryNoBackup.effectiveTiming, "next_eligible_lifecycle_check");
  assert.equal(summaryNoBackup.lastVerifiedBackupAt, null);
  assert.equal(summaryNoBackup.lastVerifiedBackupLabel, "아직 생성되지 않음");

  const planWithBackup = {
    impact: {
      requires_confirmation: true,
      retention: {
        effective_timing: "next_eligible_lifecycle_check",
        auto_purge_enabled: true,
        duration_reduced: true,
        purge_enablement_changed: true,
        last_verified_backup_at: "2026-11-17T02:00:00Z",
      },
    },
  } as unknown as ConfigurationPlanView;
  const summaryWithBackup = retentionPreviewSummary(current, { ...nextDraft, auto_purge_enabled: true }, planWithBackup);
  assert.equal(summaryWithBackup.autoPurgeEnabled, true);
  assert.equal(summaryWithBackup.purgeEnablementChanged, true);
  assert.equal(summaryWithBackup.lastVerifiedBackupAt, "2026-11-17T02:00:00Z");
  assert.equal(summaryWithBackup.lastVerifiedBackupLabel, "2026-11-17T02:00:00Z");

  const recoveredPlan = {
    normalized_changes: {
      retention: {
        trash: "14d",
        backups: "180d",
        completed_job_detail: "60d",
        diagnostic_data: "7d",
        auto_purge_enabled: true,
      },
    },
  } as unknown as ConfigurationPlanView;
  const hydrated = retentionPolicyDraftFromPlan(current, recoveredPlan);
  assert.deepEqual(hydrated, {
    trash: "14d",
    backups: "180d",
    completed_job_detail: "60d",
    diagnostic_data: "7d",
    auto_purge_enabled: true,
  });
});

test("T00905 retention execution overview exposes clock pause, active slot, and all four protected tree classes", () => {
  const report: RetentionEligibilityReport = {
    status: {
      available: true,
      auto_purge_enabled: true,
      owner_confirmed: true,
      config_revision: 7,
      paused: true,
      pause_reason: "clock_anomaly",
      clock: {
        paused: true,
        reason: "wall_clock_backward",
        from_at: "2026-11-23T05:00:00Z",
        to_at: "2026-11-23T01:00:00Z",
      },
      active_job_id: "job-ret-1",
      active_job_state: "paused",
      active_job_pause_reason: "clock_anomaly",
      last_run_job_id: "job-ret-0",
      last_evaluated_at: "2026-11-23T05:00:00Z",
      committed_retirements_pending: 1,
      retirement_unavailable_count: 2,
      protected_trees_count: 3,
      categories: { trash: "7d", backups: "30d", completed_job_detail: "30d", diagnostic_data: "14d" },
    },
    categories: [
      {
        category: "trash",
        configured_duration: "7d",
        finite: true,
        authorized: false,
        blocked_reason: "clock_anomaly_paused",
        eligible_count: 2,
        protected_count: 1,
        ineligible_count: 0,
        reconciliation_count: 0,
      },
    ],
    protected_trees: {
      policy: "indefinite_protected",
      total_count: 3,
      classes: [
        { class: "open_or_conflicted_authoring_roots", policy: "indefinite_protected", count: 2, items: [] },
        { class: "restore_prior_trees", policy: "indefinite_protected", count: 1, items: [] },
      ],
    },
    unavailable_retirements: [
      { set_id: "set-1", stage: "retirement_unavailable", disposition: "reconciliation_required", reason: "pre_custody_target_missing" },
    ],
  };

  const overview = retentionExecutionOverview(report);
  assert.ok(overview);
  assert.equal(overview.clockPaused, true);
  assert.equal(overview.clockReason, "wall_clock_backward");
  assert.equal(overview.activeJobId, "job-ret-1");
  assert.equal(overview.activeJobPauseReason, "clock_anomaly");
  assert.equal(overview.committedRetirementsPending, 1);
  assert.equal(overview.retirementUnavailableCount, 2);
  assert.equal(overview.protectedTreesCount, 3);
  assert.deepEqual(
    overview.protectedTreeClasses.map((c) => c.class),
    [...PROTECTED_TREE_CLASS_ORDER],
  );
  assert.deepEqual(
    overview.protectedTreeClasses.map((c) => c.count),
    [2, 0, 0, 1],
  );
});
