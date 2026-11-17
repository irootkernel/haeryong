import test from "node:test";
import assert from "node:assert/strict";
import type { ConfigurationPlanView, ConfigurationView } from "../../client/types.ts";
import {
  retentionDurationSeconds,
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
