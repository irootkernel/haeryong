import { useEffect, useRef, useState } from "react";
import type { ShellController } from "../../client/controller.ts";
import type { ConfigurationPlanView, ConfigurationView } from "../../client/types.ts";
import { ApiError, StaleResponseError } from "../../client/types.ts";
import { PendingSourceWriteError, reconcileSourceWrite } from "../../client/source-operations.ts";
import { resolveWriteIntent } from "../../client/source-write-intents.ts";
import type { ConfigurationIntent } from "../../client/source-write-intents.ts";
import { navigate } from "../router.tsx";
import { useReviewInvalidation } from "./review-refresh.ts";
import {
  RETENTION_CATEGORIES,
  retentionPolicyChanges,
  retentionPolicyDraft,
  retentionPolicyDraftFromPlan,
  retentionPreviewSummary,
} from "./retention-policy-state.ts";
import type { RetentionCategory, RetentionPolicyDraft } from "./retention-policy-state.ts";

const CATEGORY_LABELS: Record<RetentionCategory, string> = {
  trash: "휴지통 보관 기간 (trash)",
  backups: "백업 세트 보관 기간 (backups)",
  completed_job_detail: "완료된 작업 상세 보관 기간 (completed_job_detail)",
  diagnostic_data: "진단 데이터 보관 기간 (diagnostic_data)",
};

export function RetentionPolicySettings({ controller }: { controller: ShellController }) {
  const [view, setView] = useState<ConfigurationView | null>(null);
  const [draft, setDraft] = useState<RetentionPolicyDraft | null>(null);
  const [dirty, setDirty] = useState(false);
  const [plan, setPlan] = useState<ConfigurationPlanView | null>(null);
  const [issue, setIssue] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [confirmed, setConfirmed] = useState(false);
  const [pending, setPending] = useState(false);

  const generation = useRef(0);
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
      const v = await controller.client.configurationView();
      controller.requireVerifiedDispatch(auth);
      if (!mounted.current || own !== generation.current) return;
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
    } catch (e) {
      if (mounted.current && own === generation.current) {
        setIssue(e instanceof Error ? e.message : String(e));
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
  }, [controller]);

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
          setDraft(retentionPolicyDraft(v));
        }
      } catch (e) {
        if (mounted.current && own === generation.current && controller.isCurrentReadAuthority(auth, readGen)) {
          setIssue(e instanceof Error ? e.message : String(e));
        }
        if (ev?.resync) throw e;
      }
    },
    () => busy,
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
    setIssue(prefix + (e instanceof Error ? e.message : String(e)));
  }

  async function preview() {
    if (!draft || !view || busy || intents.configurations.has(key)) return;
    let changes: ReturnType<typeof retentionPolicyChanges>;
    try {
      changes = retentionPolicyChanges(draft);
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

  let summary = null;
  if (view && draft) {
    try {
      summary = retentionPreviewSummary(view, draft, plan);
    } catch {
      summary = null;
    }
  }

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
          disabled={busy || !verified || pending}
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

      <nav aria-label="다른 설정" className="form-row">
        {[
          ["/settings/maintenance", "정비 일정 및 적용 정책"],
          ["/settings/sessions", "세션 및 보안 정책"],
          ["/settings/ai", "AI 제공자"],
          ["/settings/projects", "프로젝트 및 소스"],
          ["/settings/backup", "백업 및 내보내기"],
          ["/settings/storage", "저장 공간"],
        ].map(([path, label]) => (
          <a
            className="action-link"
            key={path}
            href={path}
            onClick={(event) => {
              if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
              event.preventDefault();
              navigate(path);
            }}
          >
            {label}
          </a>
        ))}
      </nav>
    </section>
  );
}
