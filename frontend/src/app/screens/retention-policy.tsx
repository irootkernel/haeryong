import { useEffect, useRef, useState } from "react";
import type { PendingClockReconcile, ShellController } from "../../client/controller.ts";
import type {
  ConfigurationPlanView,
  ConfigurationView,
  RetentionAuditEntry,
  RetentionClockReconcileResult,
  RetentionEligibilityReport,
} from "../../client/types.ts";
import { ApiError, StaleResponseError } from "../../client/types.ts";
import { PendingSourceWriteError, reconcileSourceWrite } from "../../client/source-operations.ts";
import { resolveWriteIntent } from "../../client/source-write-intents.ts";
import type { ConfigurationIntent } from "../../client/source-write-intents.ts";
import { useNavigation } from "../router.tsx";
import { useReviewInvalidation } from "./review-refresh.ts";
import {
  PROTECTED_TREE_LABELS,
  RETENTION_CATEGORIES,
  retentionExecutionOverview,
  retentionPolicyChanges,
  retentionPolicyDraft,
  retentionPolicyDraftFromPlan,
  retentionPreviewSummary,
} from "./retention-policy-state.ts";
import type { RetentionCategory, RetentionPolicyDraft } from "./retention-policy-state.ts";
import { otherSettingsLinks } from "./viewer-visibility.ts";

const CATEGORY_LABELS: Record<RetentionCategory, string> = {
  trash: "휴지통 보관 기간 (trash)",
  backups: "백업 세트 보관 기간 (backups)",
  completed_job_detail: "완료된 작업 상세 보관 기간 (completed_job_detail)",
  diagnostic_data: "진단 데이터 보관 기간 (diagnostic_data)",
};

function errorText(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

export function RetentionPolicySettings({ controller }: { controller: ShellController }) {
  const { href, navigate } = useNavigation();
  const [view, setView] = useState<ConfigurationView | null>(null);
  const [eligibility, setEligibility] = useState<RetentionEligibilityReport | null>(null);
  const [eligibilityError, setEligibilityError] = useState<string | null>(null);
  const [eligibilityStale, setEligibilityStale] = useState(false);
  const [auditEntries, setAuditEntries] = useState<RetentionAuditEntry[] | null>(null);
  const [auditError, setAuditError] = useState<string | null>(null);
  const [auditStale, setAuditStale] = useState(false);
  const [clockConfirm, setClockConfirm] = useState(false);
  const [clockBusy, setClockBusy] = useState(false);
  const [clockMessage, setClockMessage] = useState<string | null>(null);
  const [clockError, setClockError] = useState<string | null>(null);
  const [pendingClock, setPendingClock] = useState<PendingClockReconcile | null>(() => controller.pendingClockReconcile());
  const [draft, setDraft] = useState<RetentionPolicyDraft | null>(null);
  const [dirty, setDirty] = useState(false);
  const [plan, setPlan] = useState<ConfigurationPlanView | null>(null);
  const [issue, setIssue] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [confirmed, setConfirmed] = useState(false);
  const [pending, setPending] = useState(false);

  const generation = useRef(0);
  const clockGeneration = useRef(0);
  const mounted = useRef(true);
  const key = "retention:library";
  const intents = controller.sourceWriteIntents();
  const verified = controller.state.phase === "verified";

  async function load(resetDraft = false) {
    if (!resetDraft && intents.configurations.has(key) && view !== null) return;
    const own = ++generation.current;
    const auth = controller.captureDispatchAuthority();
    setBusy(true);
    setIssue(null);
    try {
      controller.requireVerifiedDispatch(auth);
      const [viewRes, eligRes, auditRes] = await Promise.allSettled([
        controller.client.configurationView(),
        controller.client.retentionEligibility
          ? controller.client.retentionEligibility()
          : Promise.reject(new Error("retentionEligibility unavailable")),
        controller.client.retentionAudit
          ? controller.client.retentionAudit({ limit: 20 })
          : Promise.reject(new Error("retentionAudit unavailable")),
      ]);
      controller.requireVerifiedDispatch(auth);
      if (!mounted.current || own !== generation.current) return;

      if (viewRes.status === "rejected") {
        setIssue(errorText(viewRes.reason));
      } else {
        const v = viewRes.value;
        const existingIntent = !resetDraft ? intents.configurations.get(key) : undefined;
        setView(v);
        if (existingIntent) {
          setPending(true);
          setPlan(null);
          setConfirmed(false);
          if (existingIntent.draft) {
            setDraft(structuredClone(existingIntent.draft as RetentionPolicyDraft));
            setDirty(true);
          } else if (existingIntent.plan) {
            setDraft(retentionPolicyDraftFromPlan(v, existingIntent.plan));
            setDirty(true);
          } else if (draft === null) {
            setDraft(retentionPolicyDraft(v));
          }
        } else {
          setPlan(null);
          setConfirmed(false);
          if (resetDraft || draft === null || !dirty) {
            setDraft(retentionPolicyDraft(v));
            if (resetDraft) setDirty(false);
          }
          setPending(false);
        }
      }

      if (eligRes.status === "fulfilled") {
        setEligibility(eligRes.value);
        setEligibilityError(null);
        setEligibilityStale(false);
      } else {
        setEligibilityError(`보관 실행 현황을 불러오지 못했습니다: ${errorText(eligRes.reason)}`);
        setEligibilityStale((prev) => prev || eligibility !== null);
      }

      if (auditRes.status === "fulfilled") {
        setAuditEntries(auditRes.value.items ?? []);
        setAuditError(null);
        setAuditStale(false);
      } else {
        setAuditError(`보관 감사 기록을 불러오지 못했습니다: ${errorText(auditRes.reason)}`);
        setAuditStale((prev) => prev || auditEntries !== null);
      }

      setPendingClock(controller.pendingClockReconcile());
    } catch (e) {
      if (mounted.current && own === generation.current) {
        setIssue(errorText(e));
      }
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
        clockGeneration.current++;
        setView(null);
        setEligibility(null);
        setEligibilityError(null);
        setEligibilityStale(false);
        setAuditEntries(null);
        setAuditError(null);
        setAuditStale(false);
        setClockConfirm(false);
        setClockBusy(false);
        setClockError(null);
        setPendingClock(null);
        setPlan(null);
        setConfirmed(false);
        setBusy(false);
      }
    });
    return () => {
      mounted.current = false;
      generation.current++;
      clockGeneration.current++;
      off();
    };
  }, [controller]);

  useReviewInvalidation(
    controller,
    verified,
    async (ev) => {
      if (busy || clockBusy || intents.configurations.has(key)) return;
      const auth = controller.captureDispatchAuthority();
      const readGen = ev?.readGeneration ?? controller.readGeneration;
      const own = ++generation.current;
      try {
        const [viewRes, eligRes, auditRes] = await Promise.allSettled([
          controller.passiveClient.configurationView(),
          controller.passiveClient.retentionEligibility
            ? controller.passiveClient.retentionEligibility()
            : Promise.reject(new Error("retentionEligibility unavailable")),
          controller.passiveClient.retentionAudit
            ? controller.passiveClient.retentionAudit({ limit: 20 })
            : Promise.reject(new Error("retentionAudit unavailable")),
        ]);
        if (!mounted.current || !controller.isCurrentReadAuthority(auth, readGen)) return;
        if (own !== generation.current) {
          if (ev?.resync) throw new StaleResponseError();
          return;
        }
        if (viewRes.status === "fulfilled") {
          const v = viewRes.value;
          setView(v);
          if (!dirty && !plan) {
            setDraft(retentionPolicyDraft(v));
          }
        } else {
          setIssue(errorText(viewRes.reason));
          if (ev?.resync) throw viewRes.reason;
        }
        if (eligRes.status === "fulfilled") {
          setEligibility(eligRes.value);
          setEligibilityError(null);
          setEligibilityStale(false);
        } else {
          setEligibilityError(`보관 실행 현황 갱신에 실패했습니다: ${errorText(eligRes.reason)}`);
          setEligibilityStale(true);
        }
        if (auditRes.status === "fulfilled") {
          setAuditEntries(auditRes.value.items ?? []);
          setAuditError(null);
          setAuditStale(false);
        } else {
          setAuditError(`보관 감사 기록 갱신에 실패했습니다: ${errorText(auditRes.reason)}`);
          setAuditStale(true);
        }
      } catch (e) {
        if (mounted.current && own === generation.current && controller.isCurrentReadAuthority(auth, readGen)) {
          setIssue(errorText(e));
        }
        if (ev?.resync) throw e;
      }
    },
    () => busy || clockBusy,
  );

  function edit(next: RetentionPolicyDraft) {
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
      if (intents.configurations.get(key) === intent) {
        intents.configurations.delete(key);
      }
    }
    const prefix =
      e instanceof ApiError && (e.status === 409 || e.status === 412)
        ? "구성이 변경되었습니다. 로컬 입력은 유지됩니다. 현재 구성을 읽고 새 미리보기를 만드세요. "
        : "";
    setIssue(prefix + errorText(e));
  }

  async function preview() {
    if (!draft || !view || busy || intents.configurations.has(key)) return;
    let changes: ReturnType<typeof retentionPolicyChanges>;
    try {
      changes = retentionPolicyChanges(draft);
    } catch (e) {
      setIssue(errorText(e));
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
            scope: { kind: "library" },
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
          setDraft(retentionPolicyDraftFromPlan(currentView, recoveredPlan));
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

  function applyReconcileResult(res: RetentionClockReconcileResult) {
    controller.setPendingClockReconcile(null);
    setPendingClock(null);
    setClockConfirm(false);
    setClockError(null);
    setClockMessage(
      `시계 이상 확인 완료 (정리된 일시 중지 작업: ${res.disposed_runs}건, 리비전 ${res.config_revision})`,
    );
  }

  async function reconcileClock() {
    if (
      !view ||
      !clockConfirm ||
      clockBusy ||
      busy ||
      !verified ||
      pendingClock !== null ||
      overview?.pauseReason === "recovery_hold_pending_review" ||
      !controller.client.retentionReconcileClock
    ) {
      return;
    }
    const clockOwn = ++clockGeneration.current;
    const auth = controller.captureDispatchAuthority();
    const record: PendingClockReconcile = {
      operationId: crypto.randomUUID(),
      expectedConfigRevision: view.config_revision,
      anomalyDetectedAt: overview?.clockDetectedAt ?? "",
      anomalyReason: overview?.clockReason ?? "",
    };
    setClockBusy(true);
    setClockError(null);
    setClockMessage(null);
    let needsReload = false;
    try {
      controller.requireVerifiedDispatch(auth);
      const res = await controller.client.retentionReconcileClock(
        { expected_config_revision: record.expectedConfigRevision, confirmed: true },
        record.operationId,
      );
      controller.requireVerifiedDispatch(auth);
      if (mounted.current && clockOwn === clockGeneration.current) {
        applyReconcileResult(res);
        needsReload = true;
      }
    } catch (e) {
      if (mounted.current && clockOwn === clockGeneration.current) {
        if (e instanceof PendingSourceWriteError || e instanceof StaleResponseError) {
          if (controller.hostMode && auth?.nonce !== controller.authorityGeneration) return;
          controller.setPendingClockReconcile(record);
          setPendingClock(record);
          setClockError("시계 이상 확인 요청의 응답을 확인하지 못했습니다. 새 요청을 보내지 말고 동일 요청 결과를 확인하세요.");
        } else {
          setClockError(errorText(e));
        }
      }
    } finally {
      if (mounted.current && clockOwn === clockGeneration.current) {
        setClockBusy(false);
      }
    }
    if (needsReload && mounted.current && clockOwn === clockGeneration.current) {
      await load(false);
    }
  }

  async function recoverClockReconcile() {
    const record = controller.pendingClockReconcile() ?? pendingClock;
    if (!record || clockBusy || busy || !verified) return;
    const clockOwn = ++clockGeneration.current;
    const auth = controller.captureDispatchAuthority();
    setClockBusy(true);
    setClockError(null);
    let needsReload = false;
    try {
      controller.requireVerifiedDispatch(auth);
      const recovered = (await reconcileSourceWrite(record.operationId, (id) =>
        controller.client.operation(id),
      )) as RetentionClockReconcileResult;
      controller.requireVerifiedDispatch(auth);
      if (mounted.current && clockOwn === clockGeneration.current) {
        applyReconcileResult(recovered);
        needsReload = true;
      }
    } catch (e) {
      if (mounted.current && clockOwn === clockGeneration.current) {
        if (e instanceof PendingSourceWriteError || e instanceof StaleResponseError) {
          setClockError("이전 시계 이상 확인 요청이 아직 확정되지 않았습니다. 잠시 후 동일 요청 결과를 다시 확인하세요.");
        } else {
          controller.setPendingClockReconcile(null);
          setPendingClock(null);
          setClockConfirm(false);
          setClockError(`이전 시계 이상 확인 요청이 실패했습니다: ${errorText(e)}`);
        }
      }
    } finally {
      if (mounted.current && clockOwn === clockGeneration.current) {
        setClockBusy(false);
      }
    }
    if (needsReload && mounted.current && clockOwn === clockGeneration.current) {
      await load(false);
    }
  }

  let summary = null;
  if (view && draft) {
    try {
      summary = retentionPreviewSummary(view, draft, plan);
    } catch {
      summary = null;
    }
  }
  const overview = retentionExecutionOverview(eligibility);
  const recoveryHoldActive = overview?.pauseReason === "recovery_hold_pending_review";
  const pendingClockAnomalyMismatch =
    pendingClock !== null &&
    Boolean(overview?.clockDetectedAt) &&
    Boolean(pendingClock.anomalyDetectedAt) &&
    overview?.clockDetectedAt !== pendingClock.anomalyDetectedAt;

  return (
    <section className="panel" aria-label="보관 및 자동 삭제 정책" data-retention-policy>
      <h1>보관 및 자동 삭제 정책</h1>
      <p>
        서재 전체 보관 정책 · 리비전 <span data-testid="retention-config-revision">{view?.config_revision ?? "확인 필요"}</span>
      </p>
      <p>
        보관 기간(<code>trash</code>, <code>backups</code>, <code>completed_job_detail</code>, <code>diagnostic_data</code>)과 자동 영구 삭제 활성화(
        <code>auto_purge_enabled</code>)는 별개입니다. 자동 영구 삭제가 꺼져 있으면 보관 기간을 변경하거나 단축해도 백업을 포함한 어떠한 항목도 자동 삭제되지 않습니다.
        원격 네트워크 노출(<code>network.remote_enabled</code>) 설정과는 독립적으로 동작합니다.
      </p>
      {!verified && <p role="alert">연결을 확인한 뒤 보관 정책을 편집할 수 있습니다.</p>}
      {issue && (
        <p role="alert" data-testid="retention-issue">
          {issue}
        </p>
      )}
      <div className="form-row">
        <button
          type="button"
          data-testid="retention-reload-button"
          disabled={busy || clockBusy || !verified || pending}
          onClick={() => void load()}
        >
          현재 구성 다시 읽기 (입력 유지)
        </button>
      </div>

      {view === null && !busy && (
        <div role="status" data-testid="retention-unloaded-notice">
          <p>현재 구성을 불러오지 못해 기본값을 편집할 수 없습니다. 다시 읽기를 시도하세요.</p>
        </div>
      )}

      {view !== null && draft !== null && (
        <fieldset disabled={!verified || busy || pending} data-testid="retention-editor-fieldset">
          <legend>보관 기간 및 자동 영구 삭제 설정</legend>
          <p className="hint">
            허용 형식: <code>indefinite</code> 또는 양의 정수+단위(<code>s</code>, <code>m</code>, <code>h</code>, <code>d</code>, <code>w</code>). <code>0</code>이나{" "}
            <code>0d</code>는 허용되지 않습니다.
          </p>
          {RETENTION_CATEGORIES.map((category) => (
            <label key={category} className="field">
              <span>{CATEGORY_LABELS[category]}</span>
              <input
                type="text"
                aria-label={category}
                data-testid={`retention-input-${category}`}
                value={draft[category]}
                onChange={(e) => edit({ ...draft, [category]: e.target.value })}
              />
            </label>
          ))}
          <label className="choice">
            <input
              type="checkbox"
              aria-label="auto_purge_enabled"
              data-testid="retention-auto-purge-checkbox"
              checked={draft.auto_purge_enabled}
              onChange={(e) => edit({ ...draft, auto_purge_enabled: e.target.checked })}
            />
            <span>자동 영구 삭제 활성화 (auto_purge_enabled) — 해제 시 모든 보관 대상 자동 삭제 중단</span>
          </label>
          <div className="form-row">
            <button type="button" data-testid="retention-preview-button" onClick={() => void preview()}>
              영향 미리보기
            </button>
          </div>
        </fieldset>
      )}

      {plan && (
        <section aria-label="보관 정책 영향 미리보기" data-testid="retention-preview-panel">
          <h2>적용 전 확인</h2>
          {summary && (
            <dl data-testid="retention-impact-summary">
              <dt>적용 시점</dt>
              <dd data-testid="retention-effective-timing">{summary.effectiveTiming}</dd>
              <dt>자동 영구 삭제 상태</dt>
              <dd data-testid="retention-preview-auto-purge">{summary.autoPurgeEnabled ? "활성화됨" : "비활성화됨 (자동 삭제 없음)"}</dd>
              <dt>보관 기간 단축 포함 여부</dt>
              <dd data-testid="retention-duration-reduced">{summary.durationReduced ? "예 (보관 기간 단축 포함)" : "아니오"}</dd>
              <dt>자동 영구 삭제 설정 변경 여부</dt>
              <dd data-testid="retention-purge-changed">{summary.purgeEnablementChanged ? "변경됨" : "변경 없음"}</dd>
              <dt>마지막 검증된 백업 시각 (참고 정보)</dt>
              <dd data-testid="retention-last-verified-backup">{summary.lastVerifiedBackupLabel}</dd>
            </dl>
          )}
          <pre className="management-detail">{JSON.stringify(plan, null, 2)}</pre>
          <label className="choice">
            <input
              type="checkbox"
              data-testid="retention-confirm-checkbox"
              checked={confirmed}
              onChange={(e) => setConfirmed(e.target.checked)}
            />
            <span>현재 리비전과 보관·자동 삭제 정책 변경 영향을 확인했습니다</span>
          </label>
          <div className="form-row">
            <button
              type="button"
              data-testid="retention-commit-button"
              disabled={!confirmed || busy || !verified || pending}
              onClick={() => void commit()}
            >
              확인한 보관 정책 적용
            </button>
            <button
              type="button"
              data-testid="retention-cancel-button"
              disabled={busy || pending}
              onClick={() => {
                setPlan(null);
                setConfirmed(false);
              }}
            >
              미리보기 취소
            </button>
          </div>
        </section>
      )}

      {pending && (
        <div role="status" data-testid="retention-pending-panel">
          이전 요청의 결과를 확인해야 합니다.
          <button type="button" data-testid="retention-recover-button" disabled={busy || !verified} onClick={() => void recover()}>
            동일 요청 결과 확인
          </button>
        </div>
      )}

      {(overview || eligibilityError || auditError || clockMessage || clockError || pendingClock) && (
        <section aria-label="보관 실행 현황" data-testid="retention-execution-panel">
          <h2>보관 실행 현황 및 보호 트리</h2>

          {eligibilityError && (
            <div role="alert" data-testid="retention-eligibility-error">
              <p>
                {eligibilityError}
                {eligibilityStale ? " (아래 표시된 값은 이전 확인 스냅샷입니다.)" : ""}
              </p>
            </div>
          )}

          {overview && (
            <>
              <dl data-testid="retention-status-summary">
                <dt>실행 상태</dt>
                <dd data-testid="retention-execution-mode">{overview.modeLabel}</dd>
                <dt>활성 작업</dt>
                <dd data-testid="retention-active-job">
                  {overview.activeJobId
                    ? `${overview.activeJobId} (${overview.activeJobState ?? "unknown"}${overview.activeJobPauseReason ? ` · ${overview.activeJobPauseReason}` : ""})`
                    : "없음"}
                </dd>
                <dt>마지막 평가 시각</dt>
                <dd data-testid="retention-last-evaluated">{overview.lastEvaluatedAt ?? "아직 평가되지 않음"}</dd>
                <dt>진행 중인 백업 정리 / 확인 필요</dt>
                <dd data-testid="retention-backup-retirement-counts">
                  진행 중 {overview.committedRetirementsPending}건 · 확인 필요 {overview.retirementUnavailableCount}건
                </dd>
                <dt>무기한 보호 트리 (indefinite_protected)</dt>
                <dd data-testid="retention-protected-trees-count">{overview.protectedTreesCount}개</dd>
              </dl>

              {overview.clockPaused && (
                <div role="alert" data-testid="retention-clock-anomaly-panel">
                  <h3>시계 이상 감지로 자동 영구 삭제 일시 중지됨</h3>
                  <p data-testid="retention-clock-anomaly-reason">
                    사유: {overview.clockReason ?? "clock_anomaly"} ({overview.clockFromAt ?? "?"} → {overview.clockToAt ?? "?"})
                  </p>
                  {recoveryHoldActive && (
                    <p data-testid="retention-clock-recovery-hold-note">
                      복원 검토 보류(<code>recovery_hold_pending_review</code>)가 활성 상태이므로 복원 검토 완료 전에는 시계 재개를 확정할 수 없습니다.
                    </p>
                  )}
                  <label className="choice">
                    <input
                      type="checkbox"
                      data-testid="retention-clock-reconcile-confirm"
                      checked={clockConfirm}
                      disabled={clockBusy || busy || !verified || recoveryHoldActive || pendingClock !== null}
                      onChange={(e) => setClockConfirm(e.target.checked)}
                    />
                    <span>호스트 시계를 확인했으며 일시 중지된 보관 작업을 종료하고 시계 기준을 재설정합니다</span>
                  </label>
                  <div className="form-row">
                    <button
                      type="button"
                      data-testid="retention-clock-reconcile-button"
                      disabled={!clockConfirm || clockBusy || busy || !verified || recoveryHoldActive || pendingClock !== null}
                      onClick={() => void reconcileClock()}
                    >
                      시계 이상 확인 및 재개 준비
                    </button>
                  </div>
                </div>
              )}

              {pendingClock && (
                <div role="status" data-testid="retention-clock-pending-panel">
                  <p>
                    이전 시계 이상 확인 요청(<code>{pendingClock.operationId}</code>)의 결과를 확인해야 합니다.
                    {pendingClockAnomalyMismatch
                      ? " 현재 감지된 시계 이상 시각이 이전 요청과 다르므로 결과 확인 후 새 이상을 별도로 검토하세요."
                      : ""}
                  </p>
                  <button
                    type="button"
                    data-testid="retention-clock-recover-button"
                    disabled={clockBusy || busy || !verified}
                    onClick={() => void recoverClockReconcile()}
                  >
                    동일 시계 확인 요청 결과 확인
                  </button>
                </div>
              )}

              {clockError && (
                <p role="alert" data-testid="retention-clock-reconcile-error">
                  {clockError}
                </p>
              )}

              {clockMessage && (
                <p role="status" data-testid="retention-clock-reconcile-status">
                  {clockMessage}
                </p>
              )}

              <div data-testid="retention-eligibility-panel">
                <h3>범주별 만료 및 보호 현황</h3>
                <p className="hint">
                  <code>backups</code> 만료 대상 수는 디스크 수탁·폴백 검증 전 연령·상태 후보이며, 최신 검증 백업 1개는 폴백으로 예약됩니다.
                </p>
                <table>
                  <thead>
                    <tr>
                      <th>범주</th>
                      <th>설정 기간</th>
                      <th>승인 여부</th>
                      <th>만료 대상</th>
                      <th>보호됨</th>
                      <th>미도래/제외</th>
                      <th>확인 필요</th>
                    </tr>
                  </thead>
                  <tbody>
                    {overview.categories.map((cat) => (
                      <tr key={cat.category} data-testid={`retention-eligibility-row-${cat.category}`}>
                        <td><code>{cat.category}</code></td>
                        <td>{cat.configured_duration}</td>
                        <td>{cat.authorized ? "승인됨" : `차단 (${cat.blocked_reason ?? "disabled"})`}</td>
                        <td>{cat.eligible_count}</td>
                        <td>{cat.protected_count}</td>
                        <td>{cat.ineligible_count}</td>
                        <td>{cat.reconciliation_count}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>

              {eligibility && eligibility.unavailable_retirements.length > 0 && (
                <div data-testid="retention-unavailable-retirements">
                  <h3>수동 확인이 필요한 백업 세트</h3>
                  <ul>
                    {eligibility.unavailable_retirements.map((item) => (
                      <li key={item.set_id}>
                        <code>{item.set_id}</code> · {item.stage} · {item.disposition} ({item.reason})
                      </li>
                    ))}
                  </ul>
                </div>
              )}

              <div data-testid="retention-protected-trees">
                <h3>무기한 보호 트리 (자동 삭제 제외)</h3>
                <ul>
                  {overview.protectedTreeClasses.map((cls) => (
                    <li key={cls.class} data-testid={`retention-protected-class-${cls.class}`}>
                      {PROTECTED_TREE_LABELS[cls.class] ?? cls.class}: <strong>{cls.count}</strong>개 (<code>{cls.policy}</code>)
                    </li>
                  ))}
                </ul>
              </div>
            </>
          )}

          <div data-testid="retention-audit-panel">
            <h3>최근 보관 감사 기록</h3>
            {auditError && (
              <p role="alert" data-testid="retention-audit-error">
                {auditError}
                {auditStale ? " (아래 목록은 이전 확인 스냅샷입니다.)" : ""}
              </p>
            )}
            {auditEntries === null ? (
              !auditError && <p data-testid="retention-audit-loading">보관 감사 기록을 불러오는 중입니다.</p>
            ) : auditEntries.length === 0 ? (
              <p data-testid="retention-audit-empty">아직 기록된 보관 실행 감사 내역이 없습니다.</p>
            ) : (
              <ul>
                {auditEntries.map((entry) => (
                  <li key={entry.audit_id} data-testid="retention-audit-item">
                    <code>{entry.created_at}</code> · <code>{entry.category}</code> · {entry.target_kind} <code>{entry.target_id}</code> · <strong>{entry.outcome}</strong> ({entry.reason}) [rev {entry.run_config_revision}]
                  </li>
                ))}
              </ul>
            )}
          </div>
        </section>
      )}

      <nav aria-label="다른 설정" className="form-row">
        {otherSettingsLinks(controller.state.capabilities?.features, "/settings/retention", controller.hostMode).map((item) => (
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
