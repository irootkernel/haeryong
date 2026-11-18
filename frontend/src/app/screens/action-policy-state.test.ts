import test from "node:test";
import assert from "node:assert/strict";
import type {ConfigurationPlanView, ConfigurationView} from "../../client/types.ts";
import {actionPolicyDraft, actionPolicyDraftFromPlan, actionPolicyChanges, effectiveActionPolicy, effectiveMaintenancePolicy, readSchedulerStatus, reconcileActionPolicyDraft, scheduleTriggerOutcomeLabel, setScheduleMode} from "./action-policy-state.ts";

function view(): ConfigurationView {
  return {config_revision: 7, configuration: {
    maintenance: {auto_apply: {backlink_index_repair: "auto", related_explanation: "propose", topic_assignment: "disabled", freshness_assessment: "auto"}, content_generation: "propose"},
    projects: {p: {maintenance: {auto_apply: {related_explanation: "auto", topic_assignment: "auto", freshness_assessment: "disabled"}, content_generation: "draft"}}},
  }} as unknown as ConfigurationView;
}

test("T00804 project saved overrides stay separate from current library eligibility", () => {
  const current = view(), before = structuredClone(current);
  const draft = actionPolicyDraft(current, "p");
  assert.equal(draft.auto_apply.related_explanation, "auto");
  assert.equal(draft.content_generation, "draft");
  assert.deepEqual(effectiveActionPolicy(current, draft), {
    auto_apply: {backlink_index_repair: "auto", related_explanation: "propose", topic_assignment: "disabled", freshness_assessment: "disabled"},
    content_generation: "propose",
  });
  assert.deepEqual(current, before);
});

test("T00804 policy changes contain only categories and cannot publish content or disclose sources", () => {
  const draft = actionPolicyDraft(view(), "p");
  const polluted = {...draft, sources: [{root_path: "/private"}], provider_id: "other"};
  const changes = actionPolicyChanges(polluted);
  assert.deepEqual(Object.keys(changes.maintenance).sort(), ["auto_apply", "content_generation"]);
  changes.maintenance.auto_apply.related_explanation = "disabled";
  assert.equal(draft.auto_apply.related_explanation, "auto");
  assert.throws(() => actionPolicyChanges({...draft, content_generation: "auto" as never}));
  assert.throws(() => actionPolicyChanges({...draft, auto_apply: {...draft.auto_apply, topic_assignment: "draft" as never}}));
});

test("T00901 schedule mode switching, inheritance reset (schedule: null), depth/budget ceilings, and scheduler status", () => {
  const current = {
    config_revision: 8,
    configuration: {
      maintenance: {
        schedule: {mode: "interval", interval_seconds: 1800, cron: null, timezone: "UTC"},
        scope: "selected_projects",
        project_ids: [],
        depth: "full_scope",
        missed_runs: "coalesce_one",
        max_concurrent_ai_jobs: 2,
        max_provider_attempts_per_run: 10,
        max_run_seconds: 1200,
        auto_apply: {backlink_index_repair: "auto", related_explanation: "propose", topic_assignment: "disabled", freshness_assessment: "auto"},
        content_generation: "propose",
      },
      projects: {
        p: {
          maintenance: {
            schedule: {mode: "calendar", interval_seconds: null, cron: "0 3 * * *", timezone: "UTC"},
            depth: "deep_semantic",
            max_concurrent_ai_jobs: 4,
            max_provider_attempts_per_run: 50,
            max_run_seconds: 7200,
            auto_apply: {related_explanation: "auto", freshness_assessment: "propose"},
            content_generation: "draft",
          },
        },
        q: {
          maintenance: {
            auto_apply: {related_explanation: "disabled"},
          },
        },
      },
    },
  } as unknown as ConfigurationView;

  // Library draft & mode switch interval -> calendar
  const libDraft = actionPolicyDraft(current);
  assert.equal(libDraft.schedule.mode, "interval");
  assert.equal(libDraft.schedule.interval_seconds, 1800);
  const switchedSchedule = setScheduleMode(libDraft.schedule, "calendar");
  const libCalendarChanges = actionPolicyChanges({
    ...libDraft,
    schedule: {...switchedSchedule, cron: "15 4 * * 1-5", timezone: "Asia/Seoul"},
  });
  assert.deepEqual(libCalendarChanges.maintenance.schedule, {
    mode: "calendar",
    interval_seconds: null,
    cron: "15 4 * * 1-5",
    timezone: "Asia/Seoul",
  });

  // Project p has explicit schedule, depth, and budget overrides:
  // - effective schedule uses override
  // - effective depth uses project explicit override ("deep_semantic") matching scan.ResolveEffectivePolicy (no library depth ceiling)
  // - effective budgets are clamped by library ceiling
  // - library scope membership reflects selected_projects vs project_ids
  const pDraft = actionPolicyDraft(current, "p");
  assert.equal(pDraft.scheduleInherited, false);
  assert.equal(pDraft.baselineHadScheduleOverride, true);
  assert.equal(pDraft.depthOverridden, true);
  assert.equal(pDraft.baselineHadDepthOverride, true);
  assert.equal(pDraft.budgetsOverridden, true);
  assert.equal(pDraft.baselineHadBudgetsOverride, true);
  const pEff = effectiveMaintenancePolicy(current, pDraft, "p");
  assert.equal(pEff.scheduleOverridden, true);
  assert.equal(pEff.schedule.mode, "calendar");
  assert.equal(pEff.depth, "deep_semantic");
  assert.equal(pEff.inLibraryScope, false);
  assert.equal(pEff.scope, "selected_projects");
  assert.equal(pEff.max_concurrent_ai_jobs, 2);
  assert.equal(pEff.max_provider_attempts_per_run, 10);
  assert.equal(pEff.max_run_seconds, 1200);
  assert.equal(pEff.auto_apply.freshness_assessment, "propose");

  // Persisted project depth/budget overrides cannot be unchecked/removed, only edited
  assert.throws(
    () => actionPolicyChanges({...pDraft, depthOverridden: false}),
    /이미 저장된 프로젝트 점검 깊이 재정의는 해제할 수 없으며/,
  );
  assert.throws(
    () => actionPolicyChanges({...pDraft, budgetsOverridden: false}),
    /이미 저장된 프로젝트 작업 예산 재정의는 해제할 수 없으며/,
  );
  const pEditedDepthChanges = actionPolicyChanges({...pDraft, depth: "change_focused"});
  assert.equal(pEditedDepthChanges.maintenance.depth, "change_focused");

  // Returning p from explicit override to inheritance emits schedule: null
  const pResetChanges = actionPolicyChanges({...pDraft, scheduleInherited: true});
  assert.equal(pResetChanges.maintenance.schedule, null);

  // Project q has no persisted schedule, depth, or budget overrides:
  // - unrelated edits omit schedule/depth/budgets
  // - unsaved depth/budget override selection can be toggled on and cancelled back off before commit
  const qDraft = actionPolicyDraft(current, "q");
  assert.equal(qDraft.scheduleInherited, true);
  assert.equal(qDraft.baselineHadScheduleOverride, false);
  assert.equal(qDraft.depthOverridden, false);
  assert.equal(qDraft.baselineHadDepthOverride, false);
  assert.equal(qDraft.budgetsOverridden, false);
  assert.equal(qDraft.baselineHadBudgetsOverride, false);
  const qUnsavedToggleOn = {...qDraft, depthOverridden: true, depth: "deep_semantic" as const, budgetsOverridden: true, max_concurrent_ai_jobs: 1};
  assert.equal(effectiveMaintenancePolicy(current, qUnsavedToggleOn, "q").depth, "deep_semantic");
  assert.equal(effectiveMaintenancePolicy(current, qUnsavedToggleOn, "q").max_concurrent_ai_jobs, 1);
  const qUnsavedCancelled = {...qUnsavedToggleOn, depthOverridden: false, budgetsOverridden: false};
  assert.equal(effectiveMaintenancePolicy(current, qUnsavedCancelled, "q").depth, "full_scope");
  assert.equal(effectiveMaintenancePolicy(current, qUnsavedCancelled, "q").max_concurrent_ai_jobs, 2);
  const qChanges = actionPolicyChanges(qUnsavedCancelled);
  assert.equal("schedule" in qChanges.maintenance, false);
  assert.equal("depth" in qChanges.maintenance, false);
  assert.equal("max_concurrent_ai_jobs" in qChanges.maintenance, false);

  // Plan hydration restores previewed changes while preserving baseline override flags
  const recoveredProjectPlan = {
    normalized_changes: {
      projects: {
        p: {
          maintenance: {
            schedule: null,
            depth: "change_focused",
            max_concurrent_ai_jobs: 1,
            max_provider_attempts_per_run: 5,
            max_run_seconds: 600,
            auto_apply: pDraft.auto_apply,
            content_generation: "propose",
          },
        },
      },
    },
  } as unknown as ConfigurationPlanView;
  const hydratedP = actionPolicyDraftFromPlan(current, recoveredProjectPlan, "p");
  assert.equal(hydratedP.scheduleInherited, true);
  assert.equal(hydratedP.baselineHadScheduleOverride, true);
  assert.equal(hydratedP.depth, "change_focused");
  assert.equal(hydratedP.baselineHadDepthOverride, true);
  assert.equal(hydratedP.max_concurrent_ai_jobs, 1);
  assert.equal(hydratedP.baselineHadBudgetsOverride, true);
  assert.equal(hydratedP.content_generation, "propose");

  // Validation rejects Local timezone, 6-field cron, and out-of-range interval/budgets
  assert.throws(() =>
    actionPolicyChanges({
      ...libDraft,
      schedule: {...setScheduleMode(libDraft.schedule, "calendar"), cron: "0 3 * * *", timezone: "Local"},
    }),
  );
  assert.throws(() =>
    actionPolicyChanges({
      ...libDraft,
      schedule: {...setScheduleMode(libDraft.schedule, "calendar"), cron: "0 0 3 * * *", timezone: "UTC"},
    }),
  );
  assert.throws(() =>
    actionPolicyChanges({
      ...libDraft,
      schedule: {...setScheduleMode(libDraft.schedule, "interval"), interval_seconds: 30},
    }),
  );
  assert.throws(() =>
    actionPolicyChanges({
      ...libDraft,
      max_concurrent_ai_jobs: 0,
    }),
  );

  // Honest scheduler status readout
  assert.deepEqual(readSchedulerStatus(null), {
    available: false,
    paused: false,
    reason: "feature_not_ready",
    last_checked_at: null,
    next_due_at: null,
    schedules: [],
    recent_coalesced: [],
    unchecked_windows: [],
  });
  assert.deepEqual(
    readSchedulerStatus({
      scheduler: {
        available: true,
        paused: false,
        reason: null,
        last_checked_at: "2026-11-18T00:00:00Z",
        next_due_at: "2026-11-18T01:00:00Z",
        schedules: [],
        recent_coalesced: [],
        unchecked_windows: [],
      },
    } as never),
    {
      available: true,
      paused: false,
      reason: null,
      last_checked_at: "2026-11-18T00:00:00Z",
      next_due_at: "2026-11-18T01:00:00Z",
      schedules: [],
      recent_coalesced: [],
      unchecked_windows: [],
    },
  );
  assert.deepEqual(
    readSchedulerStatus({
      scheduler: {
        available: true,
        paused: true,
        reason: "recovery_hold_pending_review",
        last_checked_at: "2026-11-18T00:00:00Z",
        next_due_at: null,
        schedules: [],
        recent_coalesced: [],
        unchecked_windows: [],
      },
    } as never),
    {
      available: true,
      paused: true,
      reason: "recovery_hold_pending_review",
      last_checked_at: "2026-11-18T00:00:00Z",
      next_due_at: null,
      schedules: [],
      recent_coalesced: [],
      unchecked_windows: [],
    },
  );

  // D1 (EE-T01-AF1 / TO2-R-F2 / TE-R1): Reconciling a dirty project draft against a newer baseline
  // where a competing owner persisted depth, budget, and schedule overrides
  const newerView = structuredClone(current);
  newerView.config_revision = 9;
  newerView.configuration.projects.q = {
    maintenance: {
      schedule: {mode: "calendar", interval_seconds: null, cron: "0 5 * * *", timezone: "UTC"},
      depth: "deep_semantic",
      max_concurrent_ai_jobs: 1,
      max_provider_attempts_per_run: 5,
      max_run_seconds: 600,
      auto_apply: {related_explanation: "disabled"},
    },
  } as never;

  // 1) qDraft had only a dirty content_generation edit while inheriting schedule, depth, and budgets:
  //    reconcile adopts the newly persisted schedule/depth/budgets without creating an unchecked+disabled trap
  //    or manufacturing an unrequested schedule: null
  const qDirtyOtherOnly = {...qDraft, content_generation: "draft" as const};
  const qReconciled = reconcileActionPolicyDraft(qDirtyOtherOnly, newerView, "q");
  assert.equal(qReconciled.content_generation, "draft");
  assert.equal(qReconciled.depthOverridden, true);
  assert.equal(qReconciled.baselineHadDepthOverride, true);
  assert.equal(qReconciled.depth, "deep_semantic");
  assert.equal(qReconciled.budgetsOverridden, true);
  assert.equal(qReconciled.baselineHadBudgetsOverride, true);
  assert.equal(qReconciled.max_concurrent_ai_jobs, 1);
  assert.equal(qReconciled.max_provider_attempts_per_run, 5);
  assert.equal(qReconciled.max_run_seconds, 600);
  assert.equal(qReconciled.scheduleInherited, false);
  assert.equal(qReconciled.baselineHadScheduleOverride, true);
  assert.equal(qReconciled.schedule.mode, "calendar");
  assert.equal(qReconciled.schedule.cron, "0 5 * * *");
  const qReconciledEff = effectiveMaintenancePolicy(newerView, qReconciled, "q");
  assert.equal(qReconciledEff.depth, "deep_semantic");
  assert.equal(qReconciledEff.max_concurrent_ai_jobs, 1);
  assert.equal(qReconciledEff.scheduleOverridden, true);
  assert.equal(qReconciledEff.schedule.cron, "0 5 * * *");
  const qReconciledChanges = actionPolicyChanges(qReconciled);
  assert.equal(qReconciledChanges.maintenance.depth, "deep_semantic");
  assert.equal(qReconciledChanges.maintenance.max_concurrent_ai_jobs, 1);
  assert.notEqual(qReconciledChanges.maintenance.schedule, null);
  assert.equal(qReconciledChanges.maintenance.content_generation, "draft");

  // 2) Active local depth/budget/schedule override edits in the dirty draft are preserved while locking baselineHad*Override
  const qDirtyWithLocalOverrides = {
    ...qDraft,
    scheduleInherited: false,
    scheduleEdited: true,
    schedule: {mode: "interval" as const, interval_seconds: 900, cron: null, timezone: "UTC"},
    depthOverridden: true,
    depthEdited: true,
    depth: "change_focused" as const,
    budgetsOverridden: true,
    budgetsEdited: true,
    max_concurrent_ai_jobs: 2,
    max_provider_attempts_per_run: 8,
    max_run_seconds: 900,
  };
  const qReconciledLocal = reconcileActionPolicyDraft(qDirtyWithLocalOverrides, newerView, "q");
  assert.equal(qReconciledLocal.baselineHadScheduleOverride, true);
  assert.equal(qReconciledLocal.scheduleInherited, false);
  assert.equal(qReconciledLocal.scheduleEdited, true);
  assert.equal(qReconciledLocal.schedule.mode, "interval");
  assert.equal(qReconciledLocal.schedule.interval_seconds, 900);
  assert.equal(qReconciledLocal.baselineHadDepthOverride, true);
  assert.equal(qReconciledLocal.depthOverridden, true);
  assert.equal(qReconciledLocal.depthEdited, true);
  assert.equal(qReconciledLocal.depth, "change_focused");
  assert.equal(qReconciledLocal.baselineHadBudgetsOverride, true);
  assert.equal(qReconciledLocal.budgetsOverridden, true);
  assert.equal(qReconciledLocal.budgetsEdited, true);
  assert.equal(qReconciledLocal.max_concurrent_ai_jobs, 2);

  // 3) Genuine explicit owner schedule reset (baselineHadScheduleOverride===true && scheduleInherited===true && scheduleEdited===true) is preserved
  const pDirtyExplicitReset = {...pDraft, scheduleInherited: true, scheduleEdited: true, content_generation: "propose" as const};
  const pReconciledReset = reconcileActionPolicyDraft(pDirtyExplicitReset, newerView, "p");
  assert.equal(pReconciledReset.baselineHadScheduleOverride, true);
  assert.equal(pReconciledReset.scheduleInherited, true);
  assert.equal(pReconciledReset.scheduleEdited, true);
  const pReconciledResetChanges = actionPolicyChanges(pReconciledReset);
  assert.equal(pReconciledResetChanges.maintenance.schedule, null);

  // 4) D2 (TE-D1-R1): Already-persisted overrides that the local owner did NOT edit (scheduleEdited/depthEdited/budgetsEdited===false)
  //    follow remote modifications or remote removal/reset under an unrelated dirty edit (content_generation="propose")
  assert.equal(pDraft.scheduleEdited, false);
  assert.equal(pDraft.depthEdited, false);
  assert.equal(pDraft.budgetsEdited, false);
  const pDirtyContentOnly = {...pDraft, content_generation: "propose" as const};

  const peerModifiedAndResetView = structuredClone(current);
  peerModifiedAndResetView.config_revision = 10;
  peerModifiedAndResetView.configuration.projects.p = {
    maintenance: {
      depth: "change_focused",
      max_concurrent_ai_jobs: 1,
      max_provider_attempts_per_run: 5,
      max_run_seconds: 600,
      auto_apply: {related_explanation: "auto", freshness_assessment: "propose"},
      content_generation: "draft",
    },
  } as never;

  const pReconciledUntouched = reconcileActionPolicyDraft(pDirtyContentOnly, peerModifiedAndResetView, "p");
  assert.equal(pReconciledUntouched.content_generation, "propose");
  assert.equal(pReconciledUntouched.scheduleInherited, true);
  assert.equal(pReconciledUntouched.baselineHadScheduleOverride, false);
  assert.equal(pReconciledUntouched.scheduleEdited, false);
  assert.equal(pReconciledUntouched.schedule.mode, "interval");
  assert.equal(pReconciledUntouched.depth, "change_focused");
  assert.equal(pReconciledUntouched.depthOverridden, true);
  assert.equal(pReconciledUntouched.baselineHadDepthOverride, true);
  assert.equal(pReconciledUntouched.depthEdited, false);
  assert.equal(pReconciledUntouched.max_concurrent_ai_jobs, 1);
  assert.equal(pReconciledUntouched.max_provider_attempts_per_run, 5);
  assert.equal(pReconciledUntouched.max_run_seconds, 600);
  assert.equal(pReconciledUntouched.budgetsOverridden, true);
  assert.equal(pReconciledUntouched.baselineHadBudgetsOverride, true);
  assert.equal(pReconciledUntouched.budgetsEdited, false);
  const pReconciledEff = effectiveMaintenancePolicy(peerModifiedAndResetView, pReconciledUntouched, "p");
  assert.equal(pReconciledEff.scheduleOverridden, false);
  assert.equal(pReconciledEff.schedule.mode, "interval");
  assert.equal(pReconciledEff.depth, "change_focused");
  assert.equal(pReconciledEff.max_concurrent_ai_jobs, 1);
  const pReconciledChanges = actionPolicyChanges(pReconciledUntouched);
  assert.equal("schedule" in pReconciledChanges.maintenance, false);
  assert.equal(pReconciledChanges.maintenance.depth, "change_focused");
  assert.equal(pReconciledChanges.maintenance.max_concurrent_ai_jobs, 1);
  assert.equal(pReconciledChanges.maintenance.content_generation, "propose");

  // And if a peer full-config import removes persisted depth/budget overrides while local owner did not edit them:
  const peerRemovedAllOverridesView = structuredClone(current);
  peerRemovedAllOverridesView.config_revision = 11;
  peerRemovedAllOverridesView.configuration.projects.p = {
    maintenance: {
      auto_apply: {related_explanation: "auto", freshness_assessment: "propose"},
      content_generation: "draft",
    },
  } as never;
  const pReconciledRemoved = reconcileActionPolicyDraft(pDirtyContentOnly, peerRemovedAllOverridesView, "p");
  assert.equal(pReconciledRemoved.scheduleInherited, true);
  assert.equal(pReconciledRemoved.depthOverridden, false);
  assert.equal(pReconciledRemoved.baselineHadDepthOverride, false);
  assert.equal(pReconciledRemoved.depth, "full_scope");
  assert.equal(pReconciledRemoved.budgetsOverridden, false);
  assert.equal(pReconciledRemoved.baselineHadBudgetsOverride, false);
  const pReconciledRemovedChanges = actionPolicyChanges(pReconciledRemoved);
  assert.equal("schedule" in pReconciledRemovedChanges.maintenance, false);
  assert.equal("depth" in pReconciledRemovedChanges.maintenance, false);
  assert.equal("max_concurrent_ai_jobs" in pReconciledRemovedChanges.maintenance, false);
  assert.equal(pReconciledRemovedChanges.maintenance.content_generation, "propose");

  // 5) D3 (TE-D2-R1): actionPolicyDraftFromPlan with originDraft preserves the origin's 3 *Edited flags
  //    (leaving untouched persisted overrides false and keeping normalized plan values identical),
  //    while absent-origin fallback retains existing key-based inference
  const pPreviewChanges = actionPolicyChanges(pDirtyContentOnly);
  const pRecoveredPlan = {
    plan_id: "plan-d3-recover",
    base_config_revision: 5,
    scope: {kind: "project" as const, project_id: "p"},
    normalized_changes: pPreviewChanges,
    impact: {},
    confirmation_required: true,
    created_at: "2026-04-04T00:00:00Z",
  };
  const pRecoveredFallback = actionPolicyDraftFromPlan(current, pRecoveredPlan as never, "p");
  assert.equal(pRecoveredFallback.scheduleEdited, true);
  assert.equal(pRecoveredFallback.depthEdited, true);
  assert.equal(pRecoveredFallback.budgetsEdited, true);

  const pRecoveredWithOrigin = actionPolicyDraftFromPlan(current, pRecoveredPlan as never, "p", pDirtyContentOnly);
  assert.equal(pRecoveredWithOrigin.scheduleEdited, false);
  assert.equal(pRecoveredWithOrigin.depthEdited, false);
  assert.equal(pRecoveredWithOrigin.budgetsEdited, false);
  assert.deepEqual(
    {...pRecoveredWithOrigin, scheduleEdited: true, depthEdited: true, budgetsEdited: true},
    pRecoveredFallback,
  );

  // After peer modifies depth/budgets and resets schedule, stale commit 409 + Reload reconciles pRecoveredWithOrigin to follow peer changes:
  const pRecoveredAfterReload = reconcileActionPolicyDraft(pRecoveredWithOrigin, peerModifiedAndResetView, "p");
  assert.equal(pRecoveredAfterReload.content_generation, "propose");
  assert.equal(pRecoveredAfterReload.scheduleInherited, true);
  assert.equal(pRecoveredAfterReload.scheduleEdited, false);
  assert.equal(pRecoveredAfterReload.depth, "change_focused");
  assert.equal(pRecoveredAfterReload.depthEdited, false);
  assert.equal(pRecoveredAfterReload.max_concurrent_ai_jobs, 1);
  assert.equal(pRecoveredAfterReload.budgetsEdited, false);
  const pRecoveredReloadChanges = actionPolicyChanges(pRecoveredAfterReload);
  assert.equal("schedule" in pRecoveredReloadChanges.maintenance, false);
  assert.equal(pRecoveredReloadChanges.maintenance.depth, "change_focused");
  assert.equal(pRecoveredReloadChanges.maintenance.max_concurrent_ai_jobs, 1);

  // Genuine local edit or explicit schedule reset in originDraft stays true after actionPolicyDraftFromPlan(..., originDraft):
  const pResetPreviewChanges = actionPolicyChanges(pDirtyExplicitReset);
  const pResetRecoveredPlan = {
    ...pRecoveredPlan,
    plan_id: "plan-d3-reset-recover",
    normalized_changes: pResetPreviewChanges,
  };
  const pResetRecoveredWithOrigin = actionPolicyDraftFromPlan(
    current,
    pResetRecoveredPlan as never,
    "p",
    pDirtyExplicitReset,
  );
  assert.equal(pResetRecoveredWithOrigin.scheduleInherited, true);
  assert.equal(pResetRecoveredWithOrigin.scheduleEdited, true);
  assert.equal(pResetRecoveredWithOrigin.depthEdited, false);
  assert.equal(pResetRecoveredWithOrigin.budgetsEdited, false);
  const pResetAfterCompetingReload = reconcileActionPolicyDraft(pResetRecoveredWithOrigin, newerView, "p");
  assert.equal(pResetAfterCompetingReload.scheduleInherited, true);
  assert.equal(pResetAfterCompetingReload.scheduleEdited, true);
  assert.equal(actionPolicyChanges(pResetAfterCompetingReload).maintenance.schedule, null);

  // 6) EE-T02-R02: scheduleTriggerOutcomeLabel distinguishes triggered, coalesced_active, non-job skip/hold/failure outcomes, and unknown outcomes without claiming a new scan started when hasJob is false:
  assert.equal(scheduleTriggerOutcomeLabel("triggered", true), "미실행 경계 병합 후 새 스캔 시작 (triggered)");
  assert.equal(scheduleTriggerOutcomeLabel("triggered", false), "정기 일정 실행 기록됨 (작업 미생성, triggered)");
  assert.equal(scheduleTriggerOutcomeLabel("coalesced_active", true), "진행 중/일시 정지된 동일 범위 스캔에 병합 (coalesced_active)");
  for (const nonJobOutcome of ["skipped_empty_scope", "skipped_no_targets", "paused_recovery_hold", "failed_admission", "custom_unknown"]) {
    const label = scheduleTriggerOutcomeLabel(nonJobOutcome, false);
    assert.equal(label.includes(nonJobOutcome), true);
    assert.equal(label.includes("작업 미생성"), true);
    assert.equal(label.includes("새 스캔 시작"), false);
  }
  const skippedSummary = readSchedulerStatus({
    scheduler: {
      available: true,
      paused: false,
      reason: null,
      last_checked_at: "2026-11-18T01:03:00Z",
      next_due_at: "2026-11-18T01:04:00Z",
      schedules: [],
      recent_coalesced: [
        {
          occurrence_id: "88888888-8888-4888-8888-888888888883",
          schedule_key: "library",
          config_revision: 3,
          scheduled_due_at: "2026-11-18T01:00:00Z",
          triggered_at: "2026-11-18T01:03:00Z",
          outcome: "skipped_empty_scope",
          operation_id: "88888888-8888-4888-8888-888888888883",
          coalesced_missed_count: 2,
          missed_due_count: 3,
          unchecked_window: {
            schedule_key: "library",
            from_at: "2026-11-18T00:59:00Z",
            first_missed_due_at: "2026-11-18T01:00:00Z",
            to_at: "2026-11-18T01:03:00Z",
            missed_due_count: 3,
            coalesced_missed_count: 2,
            reason: "service_stopped",
          },
        },
      ],
      unchecked_windows: [],
    },
  });
  assert.equal(skippedSummary.recent_coalesced.length, 1);
  assert.equal(skippedSummary.recent_coalesced[0]?.outcome, "skipped_empty_scope");
  assert.equal(skippedSummary.recent_coalesced[0]?.job_id, undefined);
  assert.equal(skippedSummary.recent_coalesced[0]?.coalesced_missed_count, 2);
  assert.equal(skippedSummary.recent_coalesced[0]?.missed_due_count, 3);
  assert.equal(skippedSummary.recent_coalesced[0]?.unchecked_window?.reason, "service_stopped");
});
