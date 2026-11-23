import type {
  ConfigurationPlanView,
  ConfigurationView,
  ProtectedTreeClassSummary,
  RetentionCategoryEligibility,
  RetentionEligibilityReport,
  RetentionStatusSummary,
} from "../../client/types.ts";

export const PROTECTED_TREE_CLASS_ORDER = [
  "open_or_conflicted_authoring_roots",
  "unresolved_install_journals",
  "retained_displaced_trees",
  "restore_prior_trees",
] as const;

export const PROTECTED_TREE_LABELS: Record<string, string> = {
  open_or_conflicted_authoring_roots: "진행 중·충돌 작성 루트 (open_or_conflicted_authoring_roots)",
  unresolved_install_journals: "미해결 설치 저널 (unresolved_install_journals)",
  retained_displaced_trees: "대체 보존 작성 트리 (retained_displaced_trees)",
  restore_prior_trees: "복원 이전 트리 (restore_prior_trees)",
};

export interface RetentionExecutionOverview {
  modeLabel: string;
  paused: boolean;
  pauseReason: string | null;
  clockPaused: boolean;
  clockReason: string | null;
  clockFromAt: string | null;
  clockToAt: string | null;
  clockDetectedAt: string | null;
  clockReconciledAt: string | null;
  activeJobId: string | null;
  activeJobState: string | null;
  activeJobPauseReason: string | null;
  lastRunJobId: string | null;
  lastEvaluatedAt: string | null;
  committedRetirementsPending: number;
  retirementUnavailableCount: number;
  protectedTreesCount: number;
  categories: RetentionCategoryEligibility[];
  protectedTreeClasses: ProtectedTreeClassSummary[];
}

export function retentionExecutionOverview(report: RetentionEligibilityReport | null): RetentionExecutionOverview | null {
  if (!report) return null;
  const st: RetentionStatusSummary = report.status;
  const modeLabel = !st.auto_purge_enabled
    ? "자동 영구 삭제 비활성화됨"
    : !st.owner_confirmed
      ? `소유자 확인 필요 (${st.confirmation_reason ?? "unconfirmed"})`
      : st.clock?.paused
        ? "시계 이상으로 일시 중지됨 (소유자 확인 필요)"
        : st.paused
          ? `일시 중지됨 (${st.pause_reason ?? "paused"})`
          : "명시적 승인 하에 활성";
  const byClass = new Map<string, ProtectedTreeClassSummary>();
  for (const c of report.protected_trees?.classes ?? []) {
    byClass.set(c.class, c);
  }
  const protectedTreeClasses: ProtectedTreeClassSummary[] = PROTECTED_TREE_CLASS_ORDER.map(
    (cls) => byClass.get(cls) ?? { class: cls, policy: "indefinite_protected", count: 0, items: [] },
  );
  return {
    modeLabel,
    paused: Boolean(st.paused),
    pauseReason: st.pause_reason ?? null,
    clockPaused: Boolean(st.clock?.paused),
    clockReason: st.clock?.reason ?? null,
    clockFromAt: st.clock?.from_at ?? null,
    clockToAt: st.clock?.to_at ?? null,
    clockDetectedAt: st.clock?.detected_at ?? null,
    clockReconciledAt: st.clock?.reconciled_at ?? null,
    activeJobId: st.active_job_id ?? null,
    activeJobState: st.active_job_state ?? null,
    activeJobPauseReason: st.active_job_pause_reason ?? null,
    lastRunJobId: st.last_run_job_id ?? null,
    lastEvaluatedAt: st.last_evaluated_at ?? null,
    committedRetirementsPending: st.committed_retirements_pending ?? 0,
    retirementUnavailableCount: st.retirement_unavailable_count ?? 0,
    protectedTreesCount: report.protected_trees?.total_count ?? st.protected_trees_count ?? 0,
    categories: report.categories ?? [],
    protectedTreeClasses,
  };
}

export const RETENTION_CATEGORIES = ["trash", "backups", "completed_job_detail", "diagnostic_data"] as const;
export type RetentionCategory = (typeof RETENTION_CATEGORIES)[number];

export const RETENTION_DURATION_RE = /^(indefinite|[1-9][0-9]*[smhdw])$/;

export interface RetentionPolicyDraft {
  trash: string;
  backups: string;
  completed_job_detail: string;
  diagnostic_data: string;
  auto_purge_enabled: boolean;
}

const DEFAULT_RETENTION: RetentionPolicyDraft = {
  trash: "30d",
  backups: "90d",
  completed_job_detail: "90d",
  diagnostic_data: "30d",
  auto_purge_enabled: false,
};

export function retentionDurationSeconds(raw: string): number {
  const value = typeof raw === "string" ? raw.trim() : "";
  if (!RETENTION_DURATION_RE.test(value)) {
    throw new Error(`유효하지 않은 보관 기간입니다: ${raw} (indefinite 또는 양의 정수+s/m/h/d/w 형식이어야 하며 0은 허용되지 않습니다)`);
  }
  if (value === "indefinite") return Number.MAX_SAFE_INTEGER;
  const unit = value[value.length - 1]!;
  const amount = Number.parseInt(value.slice(0, -1), 10);
  if (!Number.isSafeInteger(amount) || amount < 1) {
    throw new Error(`유효하지 않은 보관 기간입니다: ${raw}`);
  }
  const scale = unit === "s" ? 1 : unit === "m" ? 60 : unit === "h" ? 3600 : unit === "d" ? 86400 : 604800;
  return amount * scale;
}

export function retentionPolicyDraft(view: ConfigurationView): RetentionPolicyDraft {
  const r = (view.configuration?.retention ?? {}) as Record<string, unknown>;
  return {
    trash: typeof r.trash === "string" && RETENTION_DURATION_RE.test(r.trash) ? r.trash : DEFAULT_RETENTION.trash,
    backups: typeof r.backups === "string" && RETENTION_DURATION_RE.test(r.backups) ? r.backups : DEFAULT_RETENTION.backups,
    completed_job_detail:
      typeof r.completed_job_detail === "string" && RETENTION_DURATION_RE.test(r.completed_job_detail)
        ? r.completed_job_detail
        : DEFAULT_RETENTION.completed_job_detail,
    diagnostic_data:
      typeof r.diagnostic_data === "string" && RETENTION_DURATION_RE.test(r.diagnostic_data)
        ? r.diagnostic_data
        : DEFAULT_RETENTION.diagnostic_data,
    auto_purge_enabled: Boolean(r.auto_purge_enabled),
  };
}

export function retentionPolicyDraftFromPlan(
  view: ConfigurationView,
  plan: ConfigurationPlanView,
): RetentionPolicyDraft {
  const nextView = structuredClone(view);
  const rawRetention = plan.normalized_changes?.retention;
  if (typeof rawRetention === "object" && rawRetention !== null && !Array.isArray(rawRetention)) {
    nextView.configuration = {
      ...nextView.configuration,
      retention: {
        ...(nextView.configuration?.retention ?? {}),
        ...(rawRetention as Record<string, unknown>),
      } as ConfigurationView["configuration"]["retention"],
    };
  }
  return retentionPolicyDraft(nextView);
}

export function retentionPolicyChanges(draft: RetentionPolicyDraft): {
  retention: {
    trash: string;
    backups: string;
    completed_job_detail: string;
    diagnostic_data: string;
    auto_purge_enabled: boolean;
  };
} {
  for (const key of RETENTION_CATEGORIES) {
    retentionDurationSeconds(draft[key]);
  }
  if (typeof draft.auto_purge_enabled !== "boolean") {
    throw new Error("auto_purge_enabled must be boolean");
  }
  return {
    retention: {
      trash: draft.trash.trim(),
      backups: draft.backups.trim(),
      completed_job_detail: draft.completed_job_detail.trim(),
      diagnostic_data: draft.diagnostic_data.trim(),
      auto_purge_enabled: draft.auto_purge_enabled,
    },
  };
}

export interface RetentionPreviewSummary {
  durationReduced: boolean;
  purgeEnablementChanged: boolean;
  autoPurgeEnabled: boolean;
  effectiveTiming: string;
  lastVerifiedBackupAt: string | null;
  lastVerifiedBackupLabel: string;
}

export function retentionPreviewSummary(
  current: ConfigurationView,
  draft: RetentionPolicyDraft,
  plan?: ConfigurationPlanView | null,
): RetentionPreviewSummary {
  const base = retentionPolicyDraft(current);
  let durationReduced = false;
  for (const key of RETENTION_CATEGORIES) {
    if (retentionDurationSeconds(draft[key]) < retentionDurationSeconds(base[key])) {
      durationReduced = true;
    }
  }
  const purgeEnablementChanged = draft.auto_purge_enabled !== base.auto_purge_enabled;
  const impact = plan?.impact?.retention;
  const lastVerifiedBackupAt = impact?.last_verified_backup_at ?? null;
  return {
    durationReduced: impact?.duration_reduced ?? durationReduced,
    purgeEnablementChanged: impact?.purge_enablement_changed ?? purgeEnablementChanged,
    autoPurgeEnabled: impact?.auto_purge_enabled ?? draft.auto_purge_enabled,
    effectiveTiming: impact?.effective_timing ?? "next_eligible_lifecycle_check",
    lastVerifiedBackupAt,
    lastVerifiedBackupLabel: lastVerifiedBackupAt ?? "아직 생성되지 않음",
  };
}
