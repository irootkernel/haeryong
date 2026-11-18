import type {
  ConfigurationPlanView,
  ConfigurationView,
  MaintenanceScheduleState,
  ScheduleTriggerReport,
  ScheduleUncheckedWindow,
} from "../../client/types.ts";

export const ACTION_CATEGORIES = ["backlink_index_repair", "related_explanation", "topic_assignment", "freshness_assessment"] as const;
export type ActionCategory = typeof ACTION_CATEGORIES[number];
export type ActionMode = "disabled" | "propose" | "auto";
export type ContentGenerationMode = "disabled" | "propose" | "draft";
export const SCHEDULE_MODES = ["manual", "interval", "calendar"] as const;
export type ScheduleMode = typeof SCHEDULE_MODES[number];
export const SCOPE_MODES = ["selected_projects", "all_allowed_projects"] as const;
export type MaintenanceScopeMode = typeof SCOPE_MODES[number];
export type ScopeMode = MaintenanceScopeMode;
export const DEPTH_MODES = ["change_focused", "full_scope", "deep_semantic"] as const;
export type MaintenanceDepthMode = typeof DEPTH_MODES[number];
export type DepthMode = MaintenanceDepthMode;
export const MISSED_RUN_POLICIES = ["coalesce_one"] as const;
export type MissedRunsMode = typeof MISSED_RUN_POLICIES[number];
export type MissedRunPolicy = MissedRunsMode;

export interface ScheduleDraft {
  mode: ScheduleMode;
  interval_seconds: number | null;
  cron: string | null;
  timezone: string;
}

export interface ActionPolicyDraft {
  targetScope: "library" | "project";
  projectId?: string;
  schedule: ScheduleDraft;
  scheduleInherited: boolean;
  baselineHadScheduleOverride: boolean;
  scheduleEdited?: boolean;
  scope: MaintenanceScopeMode;
  project_ids: string[];
  depth: MaintenanceDepthMode;
  depthOverridden: boolean;
  baselineHadDepthOverride: boolean;
  depthEdited?: boolean;
  missed_runs: MissedRunsMode;
  max_concurrent_ai_jobs: number;
  max_provider_attempts_per_run: number;
  max_run_seconds: number;
  budgetsOverridden: boolean;
  baselineHadBudgetsOverride: boolean;
  budgetsEdited?: boolean;
  auto_apply: Record<ActionCategory, ActionMode>;
  content_generation: ContentGenerationMode;
}

export interface EffectiveMaintenancePolicy {
  schedule: ScheduleDraft;
  scheduleOverridden: boolean;
  inLibraryScope: boolean;
  scope: MaintenanceScopeMode;
  project_ids: string[];
  depth: MaintenanceDepthMode;
  missed_runs: MissedRunsMode;
  max_concurrent_ai_jobs: number;
  max_provider_attempts_per_run: number;
  max_run_seconds: number;
  auto_apply: Record<ActionCategory, ActionMode>;
  content_generation: ContentGenerationMode;
}

export interface SchedulerStatusSummary {
  available: boolean;
  paused: boolean;
  reason: string | null;
  last_checked_at: string | null;
  next_due_at: string | null;
  schedules: MaintenanceScheduleState[];
  recent_coalesced: ScheduleTriggerReport[];
  unchecked_windows: ScheduleUncheckedWindow[];
}

const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const CRON_TERM_PATTERN = /^(\*|[0-9]+(?:-[0-9]+)?)(?:\/([0-9]+))?$/;

function record(value: unknown): Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value) ? value as Record<string, unknown> : {};
}

function positiveInt(value: unknown, fallback: number): number {
  return typeof value === "number" && Number.isInteger(value) && value >= 1 ? value : fallback;
}

export function isValidCronExpression(cron: string): boolean {
  const fields = cron.trim().split(/\s+/);
  if (fields.length !== 5) return false;
  const bounds: [number, number][] = [[0, 59], [0, 23], [1, 31], [1, 12], [0, 6]];
  for (let i = 0; i < 5; i++) {
    const [low, high] = bounds[i]!;
    for (const part of fields[i]!.split(",")) {
      const match = CRON_TERM_PATTERN.exec(part);
      if (!match) return false;
      if (match[2] !== undefined) {
        const step = Number(match[2]);
        if (!Number.isInteger(step) || step < 1) return false;
      }
      if (match[1] !== "*") {
        const range = match[1]!.split("-");
        const a = Number(range[0]);
        if (!Number.isInteger(a) || a < low || a > high) return false;
        if (range.length === 2) {
          const b = Number(range[1]);
          if (!Number.isInteger(b) || b < a || b > high) return false;
        }
      }
    }
  }
  return true;
}

export function validateScheduleDraft(schedule: ScheduleDraft): ScheduleDraft {
  if (!["manual", "interval", "calendar"].includes(schedule.mode)) {
    throw new Error("지원하지 않는 일정 모드입니다.");
  }
  const timezone = typeof schedule.timezone === "string" ? schedule.timezone.trim() : "";
  if (!timezone || timezone === "Local") {
    throw new Error("유효한 IANA 시간대를 입력해 주세요 (Local 사용 불가).");
  }
  if (schedule.mode === "manual") {
    if (schedule.interval_seconds !== null || schedule.cron !== null) {
      throw new Error("수동(manual) 모드에는 주기(interval_seconds)나 cron을 함께 지정할 수 없습니다.");
    }
    return {mode: "manual", interval_seconds: null, cron: null, timezone};
  }
  if (schedule.mode === "interval") {
    if (schedule.cron !== null || typeof schedule.interval_seconds !== "number" || !Number.isInteger(schedule.interval_seconds) || schedule.interval_seconds < 60) {
      throw new Error("주기(interval) 모드는 60초 이상의 정수가 필요하며 cron을 함께 지정할 수 없습니다.");
    }
    return {mode: "interval", interval_seconds: schedule.interval_seconds, cron: null, timezone};
  }
  const cron = typeof schedule.cron === "string" ? schedule.cron.trim() : "";
  if (schedule.interval_seconds !== null || !cron || !isValidCronExpression(cron)) {
    throw new Error("캘린더(calendar) 모드는 5필드 cron 식이 필요하며 interval_seconds를 함께 지정할 수 없습니다.");
  }
  return {mode: "calendar", interval_seconds: null, cron, timezone};
}

function parseSchedule(raw: Record<string, unknown>, fallback?: ScheduleDraft): ScheduleDraft {
  const mode = (raw.mode ?? fallback?.mode ?? "manual") as ScheduleMode;
  const timezone = typeof raw.timezone === "string" && raw.timezone.trim() !== "" ? raw.timezone : (fallback?.timezone ?? "Asia/Seoul");
  const interval_seconds = mode === "interval"
    ? (typeof raw.interval_seconds === "number" ? raw.interval_seconds : (fallback?.mode === "interval" ? fallback.interval_seconds : 3600))
    : null;
  const cron = mode === "calendar"
    ? (typeof raw.cron === "string" ? raw.cron : (fallback?.mode === "calendar" ? fallback.cron : "0 3 * * *"))
    : null;
  return {mode, interval_seconds, cron, timezone};
}

export function actionPolicyDraft(view: ConfigurationView, projectId?: string): ActionPolicyDraft {
  const base = record(view.configuration.maintenance);
  const baseSched = parseSchedule(record(base.schedule));
  const projectMaint = projectId ? record(record(view.configuration.projects[projectId]).maintenance) : {};
  const hasProjectScheduleOverride = Boolean(
    projectId &&
    typeof projectMaint.schedule === "object" &&
    projectMaint.schedule !== null &&
    !Array.isArray(projectMaint.schedule),
  );
  const schedule = projectId
    ? (hasProjectScheduleOverride ? parseSchedule(record(projectMaint.schedule), baseSched) : structuredClone(baseSched))
    : baseSched;
  const defaults = record(base.auto_apply), overrides = record(projectMaint.auto_apply);
  const auto_apply = Object.fromEntries(ACTION_CATEGORIES.map(category => [category,
    overrides[category] ?? defaults[category] ?? (category === "backlink_index_repair" ? "auto" : "propose"),
  ])) as ActionPolicyDraft["auto_apply"];
  const content_generation = (projectMaint.content_generation ?? base.content_generation ?? "propose") as ContentGenerationMode;
  const scope = (base.scope === "all_allowed_projects" ? "all_allowed_projects" : "selected_projects") as MaintenanceScopeMode;
  const project_ids = Array.isArray(base.project_ids)
    ? base.project_ids.filter((id): id is string => typeof id === "string")
    : [];
  const baselineHadDepthOverride = Boolean(projectId && typeof projectMaint.depth === "string");
  const depthOverridden = baselineHadDepthOverride;
  const depth = ((projectId ? projectMaint.depth : undefined) ?? base.depth ?? "change_focused") as MaintenanceDepthMode;
  const missed_runs = (base.missed_runs ?? "coalesce_one") as MissedRunsMode;
  const baselineHadBudgetsOverride = Boolean(
    projectId && (
      typeof projectMaint.max_concurrent_ai_jobs === "number" ||
      typeof projectMaint.max_provider_attempts_per_run === "number" ||
      typeof projectMaint.max_run_seconds === "number"
    ),
  );
  const budgetsOverridden = baselineHadBudgetsOverride;
  const max_concurrent_ai_jobs = positiveInt(
    projectId ? (projectMaint.max_concurrent_ai_jobs ?? base.max_concurrent_ai_jobs) : base.max_concurrent_ai_jobs,
    1,
  );
  const max_provider_attempts_per_run = positiveInt(
    projectId ? (projectMaint.max_provider_attempts_per_run ?? base.max_provider_attempts_per_run) : base.max_provider_attempts_per_run,
    20,
  );
  const max_run_seconds = positiveInt(
    projectId ? (projectMaint.max_run_seconds ?? base.max_run_seconds) : base.max_run_seconds,
    1800,
  );
  return {
    targetScope: projectId ? "project" : "library",
    projectId,
    schedule,
    scheduleInherited: projectId ? !hasProjectScheduleOverride : false,
    baselineHadScheduleOverride: hasProjectScheduleOverride,
    scheduleEdited: false,
    scope,
    project_ids,
    depth,
    depthOverridden,
    baselineHadDepthOverride,
    depthEdited: false,
    missed_runs,
    max_concurrent_ai_jobs,
    max_provider_attempts_per_run,
    max_run_seconds,
    budgetsOverridden,
    baselineHadBudgetsOverride,
    budgetsEdited: false,
    auto_apply,
    content_generation,
  };
}

export function actionPolicyDraftFromPlan(
  view: ConfigurationView,
  plan: ConfigurationPlanView,
  projectId?: string,
  originDraft?: Partial<Pick<ActionPolicyDraft, "scheduleEdited" | "depthEdited" | "budgetsEdited">>,
): ActionPolicyDraft {
  const baseline = actionPolicyDraft(view, projectId);
  const nextView = structuredClone(view);
  const changes = record(plan.normalized_changes);
  let scheduleEdited = false;
  let depthEdited = false;
  let budgetsEdited = false;
  if (!projectId) {
    const rawMaint = record(changes.maintenance);
    if (Object.keys(rawMaint).length > 0) {
      const baseMaint = record(nextView.configuration.maintenance);
      nextView.configuration.maintenance = {
        ...baseMaint,
        ...rawMaint,
        auto_apply: {
          ...record(baseMaint.auto_apply),
          ...record(rawMaint.auto_apply),
        },
      } as never;
    }
  } else {
    const rawProjects = record(changes.projects);
    const rawProj = record(rawProjects[projectId]);
    const rawMaint = Object.keys(rawProj).length > 0 ? record(rawProj.maintenance) : record(changes.maintenance);
    if (Object.keys(rawMaint).length > 0) {
      scheduleEdited = "schedule" in rawMaint;
      depthEdited = "depth" in rawMaint;
      budgetsEdited =
        "max_concurrent_ai_jobs" in rawMaint ||
        "max_provider_attempts_per_run" in rawMaint ||
        "max_run_seconds" in rawMaint;
      const existingProj = record(nextView.configuration.projects[projectId]);
      const existingMaint = { ...record(existingProj.maintenance) };
      for (const [k, v] of Object.entries(rawMaint)) {
        if (k === "schedule" && v === null) {
          delete existingMaint.schedule;
        } else if (k === "auto_apply") {
          existingMaint.auto_apply = {
            ...record(existingMaint.auto_apply),
            ...record(v),
          };
        } else {
          existingMaint[k] = v;
        }
      }
      nextView.configuration.projects = {
        ...nextView.configuration.projects,
        [projectId]: {
          ...existingProj,
          maintenance: existingMaint,
        } as never,
      };
    }
  }
  if (originDraft) {
    scheduleEdited = Boolean(originDraft.scheduleEdited);
    depthEdited = Boolean(originDraft.depthEdited);
    budgetsEdited = Boolean(originDraft.budgetsEdited);
  }
  const hydrated = actionPolicyDraft(nextView, projectId);
  return {
    ...hydrated,
    baselineHadScheduleOverride: baseline.baselineHadScheduleOverride,
    scheduleEdited,
    baselineHadDepthOverride: baseline.baselineHadDepthOverride,
    depthEdited,
    baselineHadBudgetsOverride: baseline.baselineHadBudgetsOverride,
    budgetsEdited,
  };
}

/**
 * Reconcile a dirty ActionPolicyDraft against a newly fetched ConfigurationView
 * on manual Reload or passive invalidation refresh:
 * - Use explicit per-group scheduleEdited / depthEdited / budgetsEdited flags as the
 *   single source of local-edit intent (loaded baseline overrides start false; direct UI
 *   edits/reset set true; cancelling an unsaved override clears the group's flag).
 * - Untouched groups (!scheduleEdited, !depthEdited, !budgetsEdited) adopt the refreshed
 *   server baseline values and override/inheritance state even if previously persisted,
 *   while locally edited groups and genuine explicit schedule resets are preserved.
 */
export function reconcileActionPolicyDraft(
  draft: ActionPolicyDraft,
  nextView: ConfigurationView,
  projectId?: string,
): ActionPolicyDraft {
  const effectiveProjectId = projectId ?? draft.projectId;
  const base = actionPolicyDraft(nextView, effectiveProjectId);
  if (!effectiveProjectId && draft.targetScope !== "project") {
    return {
      ...draft,
      baselineHadScheduleOverride: false,
      baselineHadDepthOverride: false,
      baselineHadBudgetsOverride: false,
    };
  }

  const baselineHadScheduleOverride = base.baselineHadScheduleOverride;
  let schedule: ScheduleDraft;
  let scheduleInherited: boolean;
  let scheduleEdited = Boolean(draft.scheduleEdited);
  if (!scheduleEdited) {
    schedule = structuredClone(base.schedule);
    scheduleInherited = base.scheduleInherited;
  } else if (draft.scheduleInherited) {
    schedule = structuredClone(base.schedule);
    scheduleInherited = true;
    scheduleEdited = baselineHadScheduleOverride;
  } else {
    schedule = structuredClone(draft.schedule);
    scheduleInherited = false;
  }

  const baselineHadDepthOverride = base.baselineHadDepthOverride;
  const depthEdited = Boolean(draft.depthEdited);
  const depthOverridden = depthEdited
    ? draft.depthOverridden || baselineHadDepthOverride
    : base.depthOverridden;
  const depth = depthEdited ? draft.depth : base.depth;

  const baselineHadBudgetsOverride = base.baselineHadBudgetsOverride;
  const budgetsEdited = Boolean(draft.budgetsEdited);
  const budgetsOverridden = budgetsEdited
    ? draft.budgetsOverridden || baselineHadBudgetsOverride
    : base.budgetsOverridden;
  const max_concurrent_ai_jobs = budgetsEdited
    ? draft.max_concurrent_ai_jobs
    : base.max_concurrent_ai_jobs;
  const max_provider_attempts_per_run = budgetsEdited
    ? draft.max_provider_attempts_per_run
    : base.max_provider_attempts_per_run;
  const max_run_seconds = budgetsEdited
    ? draft.max_run_seconds
    : base.max_run_seconds;

  return {
    ...draft,
    projectId: effectiveProjectId,
    schedule,
    scheduleInherited,
    baselineHadScheduleOverride,
    scheduleEdited,
    depth,
    depthOverridden,
    baselineHadDepthOverride,
    depthEdited,
    max_concurrent_ai_jobs,
    max_provider_attempts_per_run,
    max_run_seconds,
    budgetsOverridden,
    baselineHadBudgetsOverride,
    budgetsEdited,
  };
}

export function setScheduleMode(schedule: ScheduleDraft, mode: ScheduleMode): ScheduleDraft {
  if (mode === "manual") {
    return {mode: "manual", interval_seconds: null, cron: null, timezone: schedule.timezone || "Asia/Seoul"};
  }
  if (mode === "interval") {
    return {
      mode: "interval",
      interval_seconds: typeof schedule.interval_seconds === "number" && schedule.interval_seconds >= 60 ? schedule.interval_seconds : 3600,
      cron: null,
      timezone: schedule.timezone || "Asia/Seoul",
    };
  }
  return {
    mode: "calendar",
    interval_seconds: null,
    cron: typeof schedule.cron === "string" && schedule.cron.trim() !== "" ? schedule.cron : "0 3 * * *",
    timezone: schedule.timezone || "Asia/Seoul",
  };
}

export function actionPolicyChanges(draft: ActionPolicyDraft): {maintenance: Record<string, unknown> & {auto_apply: Record<ActionCategory, ActionMode>; content_generation: ContentGenerationMode}} {
  for (const category of ACTION_CATEGORIES) {
    if (!["disabled", "propose", "auto"].includes(draft.auto_apply[category])) {
      throw new Error("알 수 없는 자동 적용 정책입니다.");
    }
  }
  if (!["disabled", "propose", "draft"].includes(draft.content_generation)) {
    throw new Error("콘텐츠 생성에는 자동 게시 모드가 없습니다.");
  }

  const maintenance: Record<string, unknown> & {
    auto_apply: Record<ActionCategory, ActionMode>;
    content_generation: ContentGenerationMode;
  } = {
    auto_apply: Object.fromEntries(ACTION_CATEGORIES.map(category => [category, draft.auto_apply[category]])) as Record<ActionCategory, ActionMode>,
    content_generation: draft.content_generation,
  };

  const isProject = draft.targetScope === "project" || Boolean(draft.projectId);
  if (!isProject) {
    if (draft.schedule) {
      maintenance.schedule = validateScheduleDraft(draft.schedule);
    }
    if (draft.scope !== undefined) {
      if (!["selected_projects", "all_allowed_projects"].includes(draft.scope)) {
        throw new Error("알 수 없는 정비 대상 범위입니다.");
      }
      maintenance.scope = draft.scope;
    }
    if (draft.project_ids !== undefined) {
      for (const id of draft.project_ids) {
        if (!UUID_PATTERN.test(id)) {
          throw new Error(`유효하지 않은 프로젝트 ID입니다: ${id}`);
        }
      }
      maintenance.project_ids = [...draft.project_ids];
    }
    if (draft.depth !== undefined) {
      if (!["change_focused", "full_scope", "deep_semantic"].includes(draft.depth)) {
        throw new Error("알 수 없는 정비 깊이입니다.");
      }
      maintenance.depth = draft.depth;
    }
    if (draft.missed_runs !== undefined) {
      if (draft.missed_runs !== "coalesce_one") {
        throw new Error("지원하지 않는 누락 실행 처리 방식입니다.");
      }
      maintenance.missed_runs = draft.missed_runs;
    }
    if (draft.max_concurrent_ai_jobs !== undefined || draft.max_provider_attempts_per_run !== undefined || draft.max_run_seconds !== undefined) {
      const jobs = draft.max_concurrent_ai_jobs ?? 1;
      const attempts = draft.max_provider_attempts_per_run ?? 20;
      const seconds = draft.max_run_seconds ?? 1800;
      if (!Number.isInteger(jobs) || jobs < 1 || !Number.isInteger(attempts) || attempts < 1 || !Number.isInteger(seconds) || seconds < 1) {
        throw new Error("작업 예산은 1 이상의 정수여야 합니다.");
      }
      maintenance.max_concurrent_ai_jobs = jobs;
      maintenance.max_provider_attempts_per_run = attempts;
      maintenance.max_run_seconds = seconds;
    }
  } else {
    if (draft.scheduleInherited === false && draft.schedule) {
      maintenance.schedule = validateScheduleDraft(draft.schedule);
    } else if (draft.scheduleInherited === true && draft.baselineHadScheduleOverride === true) {
      maintenance.schedule = null;
    }
    if (draft.baselineHadDepthOverride && !draft.depthOverridden) {
      throw new Error("이미 저장된 프로젝트 점검 깊이 재정의는 해제할 수 없으며 값만 변경할 수 있습니다.");
    }
    if (draft.depthOverridden && draft.depth !== undefined) {
      if (!["change_focused", "full_scope", "deep_semantic"].includes(draft.depth)) {
        throw new Error("알 수 없는 정비 깊이입니다.");
      }
      maintenance.depth = draft.depth;
    }
    if (draft.baselineHadBudgetsOverride && !draft.budgetsOverridden) {
      throw new Error("이미 저장된 프로젝트 작업 예산 재정의는 해제할 수 없으며 값만 변경할 수 있습니다.");
    }
    if (draft.budgetsOverridden) {
      const jobs = draft.max_concurrent_ai_jobs ?? 1;
      const attempts = draft.max_provider_attempts_per_run ?? 20;
      const seconds = draft.max_run_seconds ?? 1800;
      if (!Number.isInteger(jobs) || jobs < 1 || !Number.isInteger(attempts) || attempts < 1 || !Number.isInteger(seconds) || seconds < 1) {
        throw new Error("작업 예산은 1 이상의 정수여야 합니다.");
      }
      maintenance.max_concurrent_ai_jobs = jobs;
      maintenance.max_provider_attempts_per_run = attempts;
      maintenance.max_run_seconds = seconds;
    }
  }

  return {maintenance};
}

/** Show the existing service's stricter library/project policy separately from saved overrides. */
export function effectiveActionPolicy(view: ConfigurationView, draft: ActionPolicyDraft): Pick<ActionPolicyDraft, "auto_apply" | "content_generation"> {
  const base = actionPolicyDraft(view);
  const autoModes: ActionMode[] = ["disabled", "propose", "auto"];
  const contentModes: ContentGenerationMode[] = ["disabled", "propose", "draft"];
  return {
    auto_apply: Object.fromEntries(ACTION_CATEGORIES.map(category => [category,
      autoModes[Math.min(autoModes.indexOf(base.auto_apply[category]), autoModes.indexOf(draft.auto_apply[category]))],
    ])) as ActionPolicyDraft["auto_apply"],
    content_generation: contentModes[Math.min(contentModes.indexOf(base.content_generation), contentModes.indexOf(draft.content_generation))]!,
  };
}

/** Resolve complete effective schedule, scope membership, depth, budgets, and action policy for display. */
export function effectiveMaintenancePolicy(view: ConfigurationView, draft: ActionPolicyDraft, projectId?: string): EffectiveMaintenancePolicy {
  const base = actionPolicyDraft(view);
  const baseSchedule = base.schedule ?? {mode: "manual", interval_seconds: null, cron: null, timezone: "Asia/Seoul"};
  const actions = effectiveActionPolicy(view, draft);
  const effectiveProjectId = projectId ?? draft.projectId;
  const isProject = Boolean(effectiveProjectId) || draft.targetScope === "project";
  const baseDepth = base.depth ?? "change_focused";
  const depth = (isProject
    ? (draft.depthOverridden && draft.depth ? draft.depth : baseDepth)
    : (draft.depth ?? baseDepth)) as MaintenanceDepthMode;
  const scheduleOverridden = isProject ? draft.scheduleInherited === false : false;
  const schedule = scheduleOverridden && draft.schedule ? structuredClone(draft.schedule) : structuredClone(baseSchedule);
  const scope = base.scope ?? "selected_projects";
  const project_ids = base.project_ids ?? [];
  const inLibraryScope = !effectiveProjectId || scope === "all_allowed_projects" || project_ids.includes(effectiveProjectId);
  const baseJobs = base.max_concurrent_ai_jobs ?? 1;
  const baseAttempts = base.max_provider_attempts_per_run ?? 20;
  const baseSeconds = base.max_run_seconds ?? 1800;
  const draftJobs = (!isProject || draft.budgetsOverridden) ? (draft.max_concurrent_ai_jobs ?? baseJobs) : baseJobs;
  const draftAttempts = (!isProject || draft.budgetsOverridden) ? (draft.max_provider_attempts_per_run ?? baseAttempts) : baseAttempts;
  const draftSeconds = (!isProject || draft.budgetsOverridden) ? (draft.max_run_seconds ?? baseSeconds) : baseSeconds;
  return {
    schedule,
    scheduleOverridden,
    inLibraryScope,
    scope,
    project_ids,
    depth,
    missed_runs: base.missed_runs ?? "coalesce_one",
    max_concurrent_ai_jobs: isProject ? Math.min(baseJobs, draftJobs) : draftJobs,
    max_provider_attempts_per_run: isProject ? Math.min(baseAttempts, draftAttempts) : draftAttempts,
    max_run_seconds: isProject ? Math.min(baseSeconds, draftSeconds) : draftSeconds,
    auto_apply: actions.auto_apply,
    content_generation: actions.content_generation,
  };
}

export function readSchedulerStatus(statusPayload: unknown): SchedulerStatusSummary {
  const root = record(statusPayload);
  const sched = record(root.scheduler);
  const available = sched.available === true;
  const paused = sched.paused === true;
  const reason =
    typeof sched.reason === "string"
      ? sched.reason
      : available
        ? null
        : "feature_not_ready";
  return {
    available,
    paused,
    reason,
    last_checked_at: typeof sched.last_checked_at === "string" ? sched.last_checked_at : null,
    next_due_at: typeof sched.next_due_at === "string" ? sched.next_due_at : null,
    schedules: Array.isArray(sched.schedules) ? (sched.schedules as MaintenanceScheduleState[]) : [],
    recent_coalesced: Array.isArray(sched.recent_coalesced)
      ? (sched.recent_coalesced as ScheduleTriggerReport[])
      : [],
    unchecked_windows: Array.isArray(sched.unchecked_windows)
      ? (sched.unchecked_windows as ScheduleUncheckedWindow[])
      : [],
  };
}

export function scheduleTriggerOutcomeLabel(outcome: string, hasJob: boolean): string {
  switch (outcome) {
    case "coalesced_active":
      return "진행 중/일시 정지된 동일 범위 스캔에 병합 (coalesced_active)";
    case "triggered":
      return hasJob
        ? "미실행 경계 병합 후 새 스캔 시작 (triggered)"
        : "정기 일정 실행 기록됨 (작업 미생성, triggered)";
    case "skipped_empty_scope":
      return "선택된 대상 프로젝트 없음으로 건너뜀 (작업 미생성, skipped_empty_scope)";
    case "skipped_no_targets":
      return "유효한 스캔 대상 없음으로 건너뜀 (작업 미생성, skipped_no_targets)";
    case "paused_recovery_hold":
      return "복원 보류(recovery_hold)로 일시 중지됨 (작업 미생성, paused_recovery_hold)";
    case "failed_admission":
      return "스캔 접수 실패로 중단됨 (작업 미생성, failed_admission)";
    default:
      return `정기 일정 처리 결과 확인 필요 (작업 미생성, ${outcome || "unknown"})`;
  }
}
