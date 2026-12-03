import { useEffect, useRef, useState } from "react";
import type { ShellController } from "../../client/controller.ts";
import type {
  ConfigurationPlanView,
  ConfigurationView,
  ProjectView,
} from "../../client/types.ts";
import { ApiError, StaleResponseError } from "../../client/types.ts";
import { PendingSourceWriteError, reconcileSourceWrite } from "../../client/source-operations.ts";
import { resolveWriteIntent } from "../../client/source-write-intents.ts";
import type { ConfigurationIntent } from "../../client/source-write-intents.ts";
import { useNavigation } from "../router.tsx";
import { useReviewInvalidation } from "./review-refresh.ts";
import { otherSettingsLinks } from "./viewer-visibility.ts";
import {
  ACTION_CATEGORIES,
  DEPTH_MODES,
  MISSED_RUN_POLICIES,
  SCHEDULE_MODES,
  SCOPE_MODES,
  actionPolicyChanges,
  actionPolicyDraft,
  actionPolicyDraftFromPlan,
  effectiveActionPolicy,
  effectiveMaintenancePolicy,
  readSchedulerStatus,
  reconcileActionPolicyDraft,
  scheduleTriggerOutcomeLabel,
  setScheduleMode,
} from "./action-policy-state.ts";
import type {
  ActionMode,
  ActionPolicyDraft,
  DepthMode,
  MissedRunPolicy,
  ScheduleMode,
  ScopeMode,
} from "./action-policy-state.ts";

async function collectProjects(controller: ShellController): Promise<ProjectView[]> {
  const items: ProjectView[] = [];
  let cursor: string | undefined;
  do {
    const page = await controller.client.listProjects(cursor);
    items.push(...page.items);
    cursor = page.next_cursor ?? undefined;
  } while (cursor !== undefined);
  return items;
}

export function ActionPolicySettings({
  controller,
  projectId,
}: {
  controller: ShellController;
  projectId?: string;
}) {
  const { href, navigate } = useNavigation();
  const [view, setView] = useState<ConfigurationView | null>(null);
  const [draft, setDraft] = useState<ActionPolicyDraft | null>(null);
  const [dirty, setDirty] = useState(false);
  const [plan, setPlan] = useState<ConfigurationPlanView | null>(null);
  const [serviceStatus, setServiceStatus] = useState<unknown>(null);
  const [projects, setProjects] = useState<ProjectView[]>([]);
  const [issue, setIssue] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [confirmed, setConfirmed] = useState(false);
  const [pending, setPending] = useState(false);

  const generation = useRef(0);
  const mounted = useRef(true);
  const key = "maintenance:" + (projectId ?? "library");
  const intents = controller.sourceWriteIntents();
  const verified = controller.state.phase === "verified";
  const effective = projectId && view && draft ? effectiveActionPolicy(view, draft) : null;
  const effectiveFull = view && draft ? effectiveMaintenancePolicy(view, draft, projectId) : null;
  const scheduler = readSchedulerStatus(serviceStatus);

  async function load(reset = false) {
    if (!reset && intents.configurations.has(key) && view !== null) return;
    const own = ++generation.current;
    const auth = controller.captureDispatchAuthority();
    setBusy(true);
    setIssue(null);
    try {
      controller.requireVerifiedDispatch(auth);
      const v = await controller.client.configurationView();
      const [st, projs] = await Promise.all([
        controller.client.serviceStatus().catch(() => null),
        collectProjects(controller).catch(() => [] as ProjectView[]),
      ]);
      controller.requireVerifiedDispatch(auth);
      if (!mounted.current || own !== generation.current) return;
      const existingIntent = !reset ? intents.configurations.get(key) : undefined;
      setView(v);
      if (st) setServiceStatus(st);
      setProjects(projs);
      if (existingIntent) {
        setPending(true);
        setPlan(null);
        setConfirmed(false);
        if (existingIntent.draft) {
          setDraft(
            reconcileActionPolicyDraft(
              structuredClone(existingIntent.draft as ActionPolicyDraft),
              v,
              projectId,
            ),
          );
          setDirty(true);
        } else if (existingIntent.plan) {
          setDraft(actionPolicyDraftFromPlan(v, existingIntent.plan, projectId));
          setDirty(true);
        } else if (draft === null) {
          setDraft(actionPolicyDraft(v, projectId));
        }
      } else {
        setPlan(null);
        setConfirmed(false);
        if (reset || draft === null || !dirty || draft.projectId !== projectId) {
          setDraft(actionPolicyDraft(v, projectId));
          if (reset || draft?.projectId !== projectId) setDirty(false);
        } else {
          setDraft((current) =>
            current && current.projectId === projectId
              ? reconcileActionPolicyDraft(current, v, projectId)
              : actionPolicyDraft(v, projectId),
          );
        }
        setPending(false);
      }
    } catch (e) {
      if (mounted.current && own === generation.current) setIssue(String(e));
    } finally {
      if (mounted.current && own === generation.current) setBusy(false);
    }
  }

  useEffect(() => {
    mounted.current = true;
    void load();
    const off = controller.subscribe(() => {
      if (controller.state.phase !== "verified") {
        generation.current++;
        setView(null);
        setPlan(null);
        setConfirmed(false);
        setBusy(false);
      }
    });
    return () => {
      mounted.current = false;
      generation.current++;
      off();
    };
  }, [controller, projectId]);

  useReviewInvalidation(
    controller,
    verified,
    async (ev) => {
      if (busy || intents.configurations.has(key)) return;
      const auth = controller.captureDispatchAuthority();
      const readGen = ev?.readGeneration ?? controller.readGeneration;
      const own = ++generation.current;
      try {
        const v = await controller.passiveClient.configurationView();
        if (!mounted.current || !controller.isCurrentReadAuthority(auth, readGen)) return;
        if (own !== generation.current) {
          if (ev?.resync) throw new StaleResponseError();
          return;
        }
        setView(v);
        if (!dirty && !plan) {
          setDraft(actionPolicyDraft(v, projectId));
        } else {
          setDraft((current) =>
            current && current.projectId === projectId
              ? reconcileActionPolicyDraft(current, v, projectId)
              : actionPolicyDraft(v, projectId),
          );
        }
      } catch (e) {
        if (mounted.current && own === generation.current && controller.isCurrentReadAuthority(auth, readGen)) {
          setIssue(String(e));
        }
        if (ev?.resync) throw e;
      }
    },
    () => busy,
  );

  function edit(next: ActionPolicyDraft) {
    setDraft(next);
    setDirty(true);
    setPlan(null);
    setConfirmed(false);
    setIssue(null);
  }

  function failure(e: unknown, intent: ConfigurationIntent) {
    const uncertain = e instanceof PendingSourceWriteError || e instanceof StaleResponseError;
    setPending(uncertain);
    if (!uncertain) {
      setPlan(null);
      setConfirmed(false);
      if (intents.configurations.get(key) === intent) intents.configurations.delete(key);
    }
    setIssue(
      (e instanceof ApiError && (e.status === 409 || e.status === 412)
        ? "구성이 변경되었습니다. 로컬 입력은 유지됩니다. 현재 구성을 읽고 새 미리보기를 만드세요. "
        : "") + String(e),
    );
  }

  async function preview() {
    if (!draft || !view || busy || intents.configurations.has(key)) return;
    let changes: Record<string, unknown>;
    try {
      changes = actionPolicyChanges(draft);
    } catch (e) {
      setIssue(e instanceof Error ? e.message : String(e));
      return;
    }
    const own = ++generation.current;
    const auth = controller.captureDispatchAuthority();
    const intent: ConfigurationIntent = {
      kind: "preview",
      operationId: crypto.randomUUID(),
      outcome: { state: "pending" },
      draft: structuredClone(draft),
    };
    try {
      controller.requireVerifiedDispatch(auth);
      intents.configurations.set(key, intent);
      setBusy(true);
      setPlan(null);
      setConfirmed(false);
      setIssue(null);
      const result = await resolveWriteIntent(intent, () => {
        controller.requireVerifiedDispatch(auth);
        return controller.client.configurationPlan(
          {
            scope: projectId ? { kind: "project", project_id: projectId } : { kind: "library" },
            expected_config_revision: view.config_revision,
            changes,
          },
          intent.operationId,
        );
      });
      controller.requireVerifiedDispatch(auth);
      if (mounted.current && own === generation.current) {
        setPlan(result as ConfigurationPlanView);
        intents.configurations.delete(key);
        setPending(false);
      }
    } catch (e) {
      if (mounted.current && own === generation.current) failure(e, intent);
    } finally {
      if (mounted.current && own === generation.current) setBusy(false);
    }
  }

  async function commit() {
    if (!plan || !confirmed || busy || intents.configurations.has(key)) return;
    const own = ++generation.current;
    const auth = controller.captureDispatchAuthority();
    const intent: ConfigurationIntent = {
      kind: "commit",
      operationId: plan.plan_id,
      outcome: { state: "pending" },
      planId: plan.plan_id,
      baseRevision: plan.base_config_revision,
      draft: draft ? structuredClone(draft) : undefined,
      plan,
    };
    try {
      controller.requireVerifiedDispatch(auth);
      intents.configurations.set(key, intent);
      setBusy(true);
      setIssue(null);
      await resolveWriteIntent(intent, () => {
        controller.requireVerifiedDispatch(auth);
        return controller.client.configurationPlanCommit(
          plan.plan_id,
          { expected_config_revision: plan.base_config_revision, confirmed: true },
          intent.operationId,
        );
      });
      controller.requireVerifiedDispatch(auth);
      if (mounted.current && own === generation.current) {
        intents.configurations.delete(key);
        setPending(false);
        setPlan(null);
        setConfirmed(false);
        await load(true);
      }
    } catch (e) {
      if (mounted.current && own === generation.current) failure(e, intent);
    } finally {
      if (mounted.current && own === generation.current) setBusy(false);
    }
  }

  async function recover() {
    const intent = intents.configurations.get(key);
    if (!intent || busy) return;
    const own = ++generation.current;
    const auth = controller.captureDispatchAuthority();
    setBusy(true);
    setIssue(null);
    try {
      controller.requireVerifiedDispatch(auth);
      const result = await resolveWriteIntent(intent, () =>
        reconcileSourceWrite(intent.operationId, (id) => controller.client.operation(id)),
      );
      const currentView = view ?? (await controller.client.configurationView());
      controller.requireVerifiedDispatch(auth);
      if (mounted.current && own === generation.current) {
        if (!view) setView(currentView);
        intents.configurations.delete(key);
        setPending(false);
        if (intent.kind === "preview") {
          const recoveredPlan = result as ConfigurationPlanView;
          setPlan(recoveredPlan);
          setConfirmed(false);
          setDraft(
            actionPolicyDraftFromPlan(
              currentView,
              recoveredPlan,
              projectId,
              intent.draft as ActionPolicyDraft | undefined,
            ),
          );
          setDirty(true);
        } else {
          setPlan(null);
          setConfirmed(false);
          await load(true);
        }
      }
    } catch (e) {
      if (mounted.current && own === generation.current) failure(e, intent);
    } finally {
      if (mounted.current && own === generation.current) setBusy(false);
    }
  }

  const knownProjectIds = Array.from(
    new Set([
      ...projects.map((p) => p.project_id),
      ...Object.keys(view?.configuration?.projects ?? {}),
      ...(projectId ? [projectId] : []),
    ]),
  );

  return (
    <section className="panel" aria-label="정비 적용 정책" data-action-policy>
      <h1>정비 적용 정책</h1>
      <p>
        {projectId ? "프로젝트 " + projectId + " · 서재 정책보다 넓힐 수 없습니다." : "서재 기본 정책"} · 리비전{" "}
        <span data-testid="maintenance-config-revision">{view?.config_revision ?? "확인 필요"}</span>
      </p>
      <div data-testid="scheduler-status-banner">
        <p>
          정책 변경은 원본 게시·개인 Review·새 출처 공개를 승인하지 않습니다. 스케줄러 상태:{" "}
          <code>{scheduler.available ? (scheduler.paused ? "paused" : "available") : (scheduler.reason ?? "feature_not_ready")}</code>
          {" · "}사유: <code>{scheduler.reason ?? "none"}</code>
          {" · "}일시 중지: <code>{String(scheduler.paused)}</code>
          {" · "}다음 예정 실행: <code>{scheduler.next_due_at ?? "없음(manual/보류)"}</code>
          {" · "}마지막 점검: <code>{scheduler.last_checked_at ?? "미기록"}</code>.
          {scheduler.reason === "ai_disabled"
            ? " AI 기능이 꺼져 있어 정비 스케줄러가 비활성화되었습니다. AI 기능 설정에서 켤 수 있으며 적용 시 데몬이 제어 재시작됩니다."
            : scheduler.paused
              ? " 복원 보류(recovery_hold_pending_review) 검토 전까지 정기 일정 실행이 일시 중지됩니다. 보호 복원 시 서재 및 프로젝트 일정 재정의는 모두 수동(manual)으로 초기화되므로, 서재 일정을 다시 활성화한 뒤에도 기존 프로젝트 일정 재정의는 개별 재설정 또는 상속 복귀(schedule: null) 전까지 수동(manual) 상태로 유지됩니다."
              : " 정기 일정은 구성된 주기/캘린더(coalesce_one)에 따라 실행되며, 보호 복원 후에는 프로젝트별 수동(manual) 재정의가 개별 재설정 또는 상속 복귀(schedule: null) 전까지 유지됩니다. 수동 정비는 언제든 실행할 수 있습니다."}
        </p>
        {scheduler.recent_coalesced.length > 0 && (
          <div data-testid="scheduler-recent-coalesced">
            <p>최근 병합 일정 경계({scheduler.recent_coalesced.length}건):</p>
            <ul>
              {scheduler.recent_coalesced.map((c) => {
                const hasJob = typeof c.job_id === "string" && c.job_id.trim() !== "";
                return (
                  <li key={c.occurrence_id}>
                    <code>{c.schedule_key}</code> · {scheduleTriggerOutcomeLabel(c.outcome, hasJob)} · outcome=
                    <code>{c.outcome}</code> · coalesced_missed_count=
                    <code>{c.coalesced_missed_count}</code> · missed_due_count=<code>{c.missed_due_count}</code> · due=
                    <code>{c.scheduled_due_at}</code>
                    {c.unchecked_window ? (
                      <>
                        {" · "}unchecked_reason=<code>{c.unchecked_window.reason}</code> ({c.unchecked_window.from_at} ~{" "}
                        {c.unchecked_window.to_at}, first_missed_due_at={c.unchecked_window.first_missed_due_at})
                      </>
                    ) : null}
                    {hasJob ? (
                      <>
                        {" · "}대상 작업:{" "}
                        <button
                          type="button"
                          className="link"
                          onClick={() => navigate(`/maintenance/jobs/${encodeURIComponent(c.job_id!)}`)}
                        >
                          {c.job_id}
                        </button>
                      </>
                    ) : (
                      <>
                        {" · "}대상 작업: <span>대상 작업 없음(job 미생성)</span>
                      </>
                    )}
                    {c.target_job_state ? (
                      <>
                        {" · "}target_job_state=<code>{c.target_job_state}</code>
                        {c.target_job_state === "paused"
                          ? " (대상 스캔 일시 정지됨 — 완료된 평가 커버리지를 뜻하지 않음)"
                          : ""}
                      </>
                    ) : null}
                  </li>
                );
              })}
            </ul>
          </div>
        )}
        <p data-testid="scheduler-unchecked-windows">
          미점검 구간({scheduler.unchecked_windows.length}건):{" "}
          {scheduler.unchecked_windows.length === 0
            ? "기록된 미점검 구간 없음"
            : scheduler.unchecked_windows
                .map(
                  (w) =>
                    `${w.schedule_key ? `${w.schedule_key}: ` : ""}${w.reason} (${w.from_at} ~ ${w.to_at}, first_missed_due_at=${w.first_missed_due_at}, missed_due_count=${w.missed_due_count}, coalesced_missed_count=${w.coalesced_missed_count})`,
                )
                .join(" · ")}
        </p>
      </div>

      <div className="form-row">
        <label>
          대상 범위 선택
          <select
            aria-label="대상 범위 선택"
            data-testid="maintenance-scope-selector"
            value={projectId ?? ""}
            onChange={(e) => {
              const target = e.target.value;
              navigate(target ? `/settings/maintenance?project=${target}` : "/settings/maintenance");
            }}
          >
            <option value="">서재 기본 정책 (Library)</option>
            {knownProjectIds.map((id) => {
              const found = projects.find((p) => p.project_id === id);
              return (
                <option key={id} value={id}>
                  {found ? `${found.name} (${id})` : id}
                </option>
              );
            })}
          </select>
        </label>
        <button
          type="button"
          data-testid="maintenance-reload-button"
          disabled={busy || !verified || pending}
          onClick={() => void load()}
        >
          현재 구성 다시 읽기 (입력 유지)
        </button>
      </div>

      {!verified && <p role="alert">연결을 확인한 뒤 정책을 편집할 수 있습니다.</p>}
      {issue && (
        <p role="alert" data-testid="maintenance-issue">
          {issue}
        </p>
      )}

      {view === null && !busy && (
        <div role="status" data-testid="maintenance-unloaded-notice">
          <p>현재 구성을 불러오지 못해 기본값을 편집할 수 없습니다. 다시 읽기를 시도하세요.</p>
        </div>
      )}

      {view !== null && draft !== null && (
        <>
          <fieldset disabled={!verified || busy || pending} data-testid="schedule-settings-fieldset">
            <legend>정비 일정 설정</legend>
            {projectId && (
              <div className="form-row" data-testid="project-schedule-inheritance-controls">
                <label className="choice">
                  <input
                    type="checkbox"
                    aria-label="프로젝트 개별 일정 사용"
                    data-testid="project-schedule-override-checkbox"
                    checked={!draft.scheduleInherited}
                    onChange={(e) => {
                      const nextInherited = !e.target.checked;
                      edit({
                        ...draft,
                        scheduleInherited: nextInherited,
                        scheduleEdited: !nextInherited || draft.baselineHadScheduleOverride,
                      });
                    }}
                  />
                  <span>프로젝트 개별 일정 사용 (해제 시 서재 기본 일정 상속)</span>
                </label>
                <button
                  type="button"
                  data-testid="project-schedule-reset-inherit"
                  disabled={draft.scheduleInherited}
                  onClick={() =>
                    edit({
                      ...draft,
                      scheduleInherited: true,
                      scheduleEdited: draft.baselineHadScheduleOverride,
                    })
                  }
                >
                  서재 기본 일정 상속으로 복귀
                </button>
                {effectiveFull && (
                  <>
                    <p className="hint" data-testid="project-effective-schedule">
                      유효 일정 ({effectiveFull.scheduleOverridden ? "프로젝트 개별 일정 적용" : "서재 기본 일정 상속"}):{" "}
                      <code>{effectiveFull.schedule.mode}</code>
                      {effectiveFull.schedule.mode === "interval" && ` (${effectiveFull.schedule.interval_seconds}초)`}
                      {effectiveFull.schedule.mode === "calendar" &&
                        ` (${effectiveFull.schedule.cron} · ${effectiveFull.schedule.timezone})`}
                    </p>
                    <p className="hint" data-testid="project-effective-scope">
                      서재 정기 점검 범위(<code>{effectiveFull.scope}</code>) 포함 여부:{" "}
                      <strong data-testid="project-in-library-scope">
                        {effectiveFull.inLibraryScope
                          ? "포함됨 (정기 일정 대상)"
                          : "제외됨 (수동 실행 전용 · 서재 project_ids 미포함)"}
                      </strong>
                    </p>
                  </>
                )}
              </div>
            )}

            {(!projectId || !draft.scheduleInherited) && (
              <div data-testid="schedule-fields">
                <label>
                  일정 모드 (schedule.mode)
                  <select
                    aria-label="schedule_mode"
                    data-testid="schedule-mode-select"
                    value={draft.schedule.mode}
                    onChange={(e) =>
                      edit({
                        ...draft,
                        scheduleInherited: false,
                        scheduleEdited: true,
                        schedule: setScheduleMode(draft.schedule, e.target.value as ScheduleMode),
                      })
                    }
                  >
                    {SCHEDULE_MODES.map((m) => (
                      <option key={m} value={m}>
                        {m}
                      </option>
                    ))}
                  </select>
                </label>
                {draft.schedule.mode === "interval" && (
                  <label>
                    주기 (초, 60 이상)
                    <input
                      type="number"
                      aria-label="interval_seconds"
                      data-testid="schedule-interval-seconds"
                      min={60}
                      value={draft.schedule.interval_seconds ?? 3600}
                      onChange={(e) =>
                        edit({
                          ...draft,
                          scheduleInherited: false,
                          scheduleEdited: true,
                          schedule: {
                            ...draft.schedule,
                            interval_seconds: Number.parseInt(e.target.value || "0", 10),
                          },
                        })
                      }
                    />
                  </label>
                )}
                {draft.schedule.mode === "calendar" && (
                  <>
                    <label>
                      5필드 Cron 식 (분 시 일 월 요일)
                      <input
                        type="text"
                        aria-label="schedule_cron"
                        data-testid="schedule-cron"
                        value={draft.schedule.cron ?? ""}
                        onChange={(e) =>
                          edit({
                            ...draft,
                            scheduleInherited: false,
                            scheduleEdited: true,
                            schedule: { ...draft.schedule, cron: e.target.value },
                          })
                        }
                      />
                    </label>
                    <label>
                      IANA 시간대 (예: UTC, Asia/Seoul · Local 불가)
                      <input
                        type="text"
                        aria-label="schedule_timezone"
                        data-testid="schedule-timezone"
                        value={draft.schedule.timezone}
                        onChange={(e) =>
                          edit({
                            ...draft,
                            scheduleInherited: false,
                            scheduleEdited: true,
                            schedule: { ...draft.schedule, timezone: e.target.value },
                          })
                        }
                      />
                    </label>
                  </>
                )}
              </div>
            )}
          </fieldset>

          {!projectId && (
            <fieldset disabled={!verified || busy || pending} data-testid="library-scope-fieldset">
              <legend>서재 정비 범위 및 누락 실행 정책</legend>
              <label>
                대상 범위 (scope)
                <select
                  aria-label="maintenance_scope"
                  data-testid="maintenance-scope-select"
                  value={draft.scope}
                  onChange={(e) => edit({ ...draft, scope: e.target.value as ScopeMode })}
                >
                  {SCOPE_MODES.map((s) => (
                    <option key={s} value={s}>
                      {s}
                    </option>
                  ))}
                </select>
              </label>
              <label>
                선택된 프로젝트 ID (쉼표 구분, 비워두면 수동 실행 전용/선택 없음)
                <input
                  type="text"
                  aria-label="maintenance_project_ids"
                  data-testid="maintenance-project-ids-input"
                  value={draft.project_ids.join(", ")}
                  onChange={(e) => {
                    const ids = e.target.value
                      .split(",")
                      .map((s) => s.trim())
                      .filter((s) => s.length > 0);
                    edit({ ...draft, project_ids: ids });
                  }}
                />
              </label>
              <label>
                누락 실행 처리 (missed_runs)
                <select
                  aria-label="missed_runs"
                  data-testid="maintenance-missed-runs"
                  value={draft.missed_runs}
                  onChange={(e) => edit({ ...draft, missed_runs: e.target.value as MissedRunPolicy })}
                >
                  {MISSED_RUN_POLICIES.map((m) => (
                    <option key={m} value={m}>
                      {m}
                    </option>
                  ))}
                </select>
              </label>
            </fieldset>
          )}

          <fieldset disabled={!verified || busy || pending} data-testid="depth-budgets-fieldset">
            <legend>점검 깊이 및 작업 예산</legend>
            {projectId && (
              <div>
                <label className="choice">
                  <input
                    type="checkbox"
                    aria-label="프로젝트 깊이 재정의"
                    data-testid="project-depth-override-checkbox"
                    checked={draft.depthOverridden}
                    disabled={draft.baselineHadDepthOverride}
                    onChange={(e) => {
                      if (draft.baselineHadDepthOverride && !e.target.checked) return;
                      edit({
                        ...draft,
                        depthOverridden: e.target.checked,
                        depthEdited: e.target.checked,
                      });
                    }}
                  />
                  <span>
                    프로젝트 점검 깊이 재정의
                    {draft.baselineHadDepthOverride
                      ? " (이미 저장된 재정의는 해제할 수 없으며 값만 변경할 수 있습니다)"
                      : " (미저장 선택은 적용 전 취소 가능)"}
                  </span>
                </label>
                {draft.baselineHadDepthOverride && (
                  <p className="hint" data-testid="project-depth-override-locked-note">
                    이미 저장된 프로젝트 점검 깊이 재정의는 현재 병합 계약상 삭제(상속 복귀)할 수 없으며, 허용된 깊이 값(
                    <code>change_focused</code> / <code>full_scope</code> / <code>deep_semantic</code>)으로만 변경할 수 있습니다.
                  </p>
                )}
              </div>
            )}
            {(!projectId || draft.depthOverridden) && (
              <label>
                점검 깊이 (depth)
                <select
                  aria-label="maintenance_depth"
                  data-testid="maintenance-depth-select"
                  value={draft.depth}
                  onChange={(e) =>
                    edit({
                      ...draft,
                      depthOverridden: true,
                      depthEdited: true,
                      depth: e.target.value as DepthMode,
                    })
                  }
                >
                  {DEPTH_MODES.map((d) => (
                    <option key={d} value={d}>
                      {d}
                    </option>
                  ))}
                </select>
                {projectId && effectiveFull && <span>유효 깊이: {effectiveFull.depth}</span>}
              </label>
            )}
            {projectId && effectiveFull && (
              <p className="hint" data-testid="project-effective-depth">
                유효 점검 깊이 ({draft.depthOverridden ? "프로젝트 개별 재정의 적용" : "서재 기본 깊이 상속"}):{" "}
                <code>{effectiveFull.depth}</code>
              </p>
            )}

            {projectId && (
              <div>
                <label className="choice">
                  <input
                    type="checkbox"
                    aria-label="프로젝트 작업 예산 재정의"
                    data-testid="project-budgets-override-checkbox"
                    checked={draft.budgetsOverridden}
                    disabled={draft.baselineHadBudgetsOverride}
                    onChange={(e) => {
                      if (draft.baselineHadBudgetsOverride && !e.target.checked) return;
                      edit({
                        ...draft,
                        budgetsOverridden: e.target.checked,
                        budgetsEdited: e.target.checked,
                      });
                    }}
                  />
                  <span>
                    프로젝트 작업 예산 재정의 (서재 상한 이내
                    {draft.baselineHadBudgetsOverride
                      ? " · 이미 저장된 재정의는 해제할 수 없으며 값만 변경할 수 있습니다"
                      : " · 미저장 선택은 적용 전 취소 가능"}
                    )
                  </span>
                </label>
                {draft.baselineHadBudgetsOverride && (
                  <p className="hint" data-testid="project-budgets-override-locked-note">
                    이미 저장된 프로젝트 작업 예산 재정의는 현재 병합 계약상 삭제(상속 복귀)할 수 없으며, 서재 상한 이내에서 값만 변경할 수 있습니다.
                  </p>
                )}
              </div>
            )}
            {(!projectId || draft.budgetsOverridden) && (
              <div data-testid="budgets-fields">
                <label>
                  최대 동시 AI 작업 수 (1 이상)
                  <input
                    type="number"
                    aria-label="max_concurrent_ai_jobs"
                    data-testid="budget-max-concurrent-ai-jobs"
                    min={1}
                    value={draft.max_concurrent_ai_jobs}
                    onChange={(e) =>
                      edit({
                        ...draft,
                        budgetsOverridden: true,
                        budgetsEdited: true,
                        max_concurrent_ai_jobs: Number.parseInt(e.target.value || "0", 10),
                      })
                    }
                  />
                </label>
                <label>
                  실행당 최대 제공자 시도 수 (1 이상)
                  <input
                    type="number"
                    aria-label="max_provider_attempts_per_run"
                    data-testid="budget-max-provider-attempts"
                    min={1}
                    value={draft.max_provider_attempts_per_run}
                    onChange={(e) =>
                      edit({
                        ...draft,
                        budgetsOverridden: true,
                        budgetsEdited: true,
                        max_provider_attempts_per_run: Number.parseInt(e.target.value || "0", 10),
                      })
                    }
                  />
                </label>
                <label>
                  최대 실행 시간 (초, 1 이상)
                  <input
                    type="number"
                    aria-label="max_run_seconds"
                    data-testid="budget-max-run-seconds"
                    min={1}
                    value={draft.max_run_seconds}
                    onChange={(e) =>
                      edit({
                        ...draft,
                        budgetsOverridden: true,
                        budgetsEdited: true,
                        max_run_seconds: Number.parseInt(e.target.value || "0", 10),
                      })
                    }
                  />
                </label>
              </div>
            )}
            {projectId && effectiveFull && (
              <p className="hint" data-testid="project-effective-budgets">
                유효 작업 예산 (서재 상한 적용): 동시 AI 작업 <code>{effectiveFull.max_concurrent_ai_jobs}</code> · 실행당 제공자 시도{" "}
                <code>{effectiveFull.max_provider_attempts_per_run}</code> · 최대 실행 시간{" "}
                <code>{effectiveFull.max_run_seconds}</code>초
              </p>
            )}
          </fieldset>

          <fieldset disabled={!verified || busy || pending} data-testid="action-categories-fieldset">
            <legend>작업별 적용 방식</legend>
            {ACTION_CATEGORIES.map((category) => (
              <label key={category}>
                {category}
                <select
                  aria-label={category}
                  value={draft.auto_apply[category]}
                  onChange={(e) =>
                    edit({
                      ...draft,
                      auto_apply: { ...draft.auto_apply, [category]: e.target.value as ActionMode },
                    })
                  }
                >
                  {["disabled", "propose", "auto"].map((mode) => (
                    <option key={mode} value={mode}>
                      {mode}
                    </option>
                  ))}
                </select>
                {effective && <span>현재 서재 상한 적용: {effective.auto_apply[category]}</span>}
              </label>
            ))}
            <label>
              content_generation
              <select
                aria-label="content_generation"
                value={draft.content_generation}
                onChange={(e) =>
                  edit({
                    ...draft,
                    content_generation: e.target.value as ActionPolicyDraft["content_generation"],
                  })
                }
              >
                {["disabled", "propose", "draft"].map((mode) => (
                  <option key={mode} value={mode}>
                    {mode}
                  </option>
                ))}
              </select>
              {effective && <span>현재 서재 상한 적용: {effective.content_generation}</span>}
            </label>
            <button type="button" data-testid="maintenance-preview-button" onClick={() => void preview()}>
              영향 미리보기
            </button>
          </fieldset>
        </>
      )}

      {plan && (
        <section aria-label="정책 영향 미리보기" data-testid="maintenance-preview-panel">
          <h2>적용 전 확인</h2>
          {plan.impact.maintenance_schedule && (
            <p data-testid="preview-schedule-impact">
              일정 영향: <code>{plan.impact.maintenance_schedule.effective_timing}</code> (스케줄러:{" "}
              <code>
                {plan.impact.maintenance_schedule.scheduler_available
                  ? "available"
                  : (plan.impact.maintenance_schedule.reason ?? "feature_not_ready")}
              </code>
              {plan.impact.maintenance_schedule.reason ? (
                <>
                  {" · "}사유: <code>{plan.impact.maintenance_schedule.reason}</code>
                </>
              ) : null}
              )
            </p>
          )}
          {plan.impact.maintenance_policy && (
            <p data-testid="preview-policy-impact">
              정책·예산 반영 시점: <code>{plan.impact.maintenance_policy.effective_timing}</code>
            </p>
          )}
          <pre className="management-detail">{JSON.stringify(plan, null, 2)}</pre>
          <label>
            <input
              type="checkbox"
              data-testid="maintenance-confirm-checkbox"
              checked={confirmed}
              onChange={(e) => setConfirmed(e.target.checked)}
            />
            현재 리비전과 정책 변경 영향을 확인했습니다
          </label>
          <button
            type="button"
            data-testid="maintenance-commit-button"
            disabled={!confirmed || busy || !verified || pending}
            onClick={() => void commit()}
          >
            확인한 정책 적용
          </button>
          <button
            type="button"
            data-testid="maintenance-cancel-button"
            disabled={busy || pending}
            onClick={() => {
              setPlan(null);
              setConfirmed(false);
            }}
          >
            미리보기 취소
          </button>
        </section>
      )}

      {pending && (
        <div role="status" data-testid="maintenance-pending-panel">
          이전 요청의 결과를 확인해야 합니다.
          <button type="button" data-testid="maintenance-recover-button" disabled={busy || !verified} onClick={() => void recover()}>
            동일 요청 결과 확인
          </button>
        </div>
      )}

      <nav aria-label="다른 설정" className="form-row">
        {otherSettingsLinks(controller.state.capabilities?.features, "/settings/maintenance", controller.hostMode).map((item) => (
          <a
            className="action-link"
            key={item.path}
            href={href(item.path)}
            onClick={(event) => {
              if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
              event.preventDefault();
              navigate(item.path);
            }}
          >
            {item.label}
          </a>
        ))}
      </nav>
    </section>
  );
}
