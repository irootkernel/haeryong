import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigation } from "../router.tsx";
import type { ShellController } from "../../client/controller.ts";
import type { ProviderState } from "../../client/types.ts";
import {
  AiToggleFlow,
  ProviderProbeController,
  aiRuntimeMismatch,
  aiSettingsAuthorityKey,
} from "./ai-settings-state.ts";
import type { AiTogglePhase, AiToggleState, ProviderProbeSnapshot } from "./ai-settings-state.ts";
import { useReviewInvalidation } from "./review-refresh.ts";
import { aiFeatureEnabled, otherSettingsLinks } from "./viewer-visibility.ts";

const labels: Record<ProviderState, string> = {
  ready: "연결 확인됨", auth_required: "호스트에서 지원되는 Codex 구독 로그인을 확인하세요",
  quota_unavailable: "연결은 확인했으나 사용량 정보가 없습니다", quota_exhausted: "구독 사용량이 소진되었습니다",
  unsupported_version: "검증된 Codex 버전이 아닙니다", source_unavailable: "요청한 소스를 사용할 수 없습니다",
  paused: "제공자 실행이 일시 중지되었습니다", provider_error: "제공자 연결을 확인할 수 없습니다",
};

const reasons: Record<string, string> = {
  unsupported_provider: "현재 호스트의 제공자 또는 연결 주소는 지원되지 않습니다",
  mode_unavailable: "읽기 전용 실행 모드를 확인할 수 없습니다",
  usage_not_allowed: "일반 구독 사용이 현재 허용되지 않습니다. 소진 여부는 확인되지 않았습니다",
  unsupported_authentication: "현재 로그인 방식은 지원되지 않습니다",
  login_required: "호스트에서 Codex 구독 로그인을 확인하세요",
  quota_unknown: "구독 사용량 정보가 제공되지 않았습니다",
  config_unavailable: "선택한 작업 폴더의 실행 설정을 확인할 수 없습니다",
  config_read_failed: "호스트 실행 설정을 읽을 수 없습니다",
  account_read_failed: "호스트 로그인 상태를 읽을 수 없습니다",
  catalog_read_failed: "모델 목록을 확인할 수 없습니다",
  cleanup_unknown: "로컬 제공자 연결의 종료를 확인할 수 없습니다",
  initialize_failed: "로컬 제공자 연결을 시작할 수 없습니다",
  transport_unavailable: "로컬 제공자 연결을 사용할 수 없습니다",
};

const RESTART_POLL_INITIAL_DELAY_MS = 500;
const RESTART_POLL_INTERVAL_MS = 1000;
const RESTART_POLL_MAX_ATTEMPTS = 60;
const RESTART_POLL_MAX_DURATION_MS = 60_000;
const RESTART_TIMEOUT_MESSAGE =
  "데몬 재시작이 아직 확인되지 않았습니다. '연결 상태 다시 확인'을 누르거나 데몬 상태를 확인하세요.";

export function ProviderScreen({ controller, initialProbeAllowed }: { controller: ShellController; initialProbeAllowed: boolean }) {
  const { href, navigate } = useNavigation();
  const verified = controller.state.phase === "verified";
  const isOwner = controller.state.session?.scope.kind === "owner";
  const features = controller.state.capabilities?.features;
  const aiEnabled = aiFeatureEnabled(features);
  const providerAvailable = features?.provider === true;
  const probeCapable = aiEnabled && providerAvailable;
  const ownerAuthorityKey = aiSettingsAuthorityKey(controller.state);
  const authority = `${controller.state.capabilities?.library_id}:${controller.state.capabilities?.runtime_generation}:${controller.state.session?.principal_id}`;

  const toggleFlow = useMemo(() => new AiToggleFlow(controller.client, controller), [controller, ownerAuthorityKey]);
  const [toggleState, setToggleState] = useState<AiToggleState>(() => toggleFlow.snapshot());
  const [toggleConfirmed, setToggleConfirmed] = useState(false);
  const [restartTimedOut, setRestartTimedOut] = useState(false);

  const toggleSectionHeadingRef = useRef<HTMLHeadingElement | null>(null);
  const togglePreviewButtonRef = useRef<HTMLButtonElement | null>(null);
  const toggleConfirmRef = useRef<HTMLInputElement | null>(null);
  const togglePreviewPanelRef = useRef<HTMLDivElement | null>(null);
  const toggleRestartButtonRef = useRef<HTMLButtonElement | null>(null);
  const toggleRecoverButtonRef = useRef<HTMLButtonElement | null>(null);
  const toggleReloadButtonRef = useRef<HTMLButtonElement | null>(null);
  const prevTogglePhaseRef = useRef<AiTogglePhase>(toggleState.phase);
  const lastToggleLoadKeyRef = useRef<string | null>(null);

  useEffect(() => {
    lastToggleLoadKeyRef.current = null;
    setToggleState(toggleFlow.snapshot());
    setToggleConfirmed(false);
    setRestartTimedOut(false);
    const off = toggleFlow.subscribe(() => setToggleState(toggleFlow.snapshot()));
    return () => {
      off();
      toggleFlow.dispose();
    };
  }, [toggleFlow]);

  useEffect(() => {
    if (!verified) return;
    const snap = toggleFlow.snapshot();
    const loadKey = `${isOwner}:${authority}`;
    const keyChanged = lastToggleLoadKeyRef.current !== loadKey;
    if (snap.phase === "restarting") {
      if (snap.targetEnabled !== null && aiEnabled === snap.targetEnabled) {
        lastToggleLoadKeyRef.current = loadKey;
        void toggleFlow.load({ afterRestart: true });
      }
      return;
    }
    if (!keyChanged && snap.phase === "done" && snap.configuredEnabled === aiEnabled && snap.configuration !== null) {
      return;
    }
    if (!keyChanged && snap.phase === "loading") {
      return;
    }
    lastToggleLoadKeyRef.current = loadKey;
    void toggleFlow.load();
  }, [toggleFlow, verified, isOwner, authority, aiEnabled]);

  const recheckConnection = useCallback(async () => {
    setRestartTimedOut(false);
    await controller.verify();
    if (controller.state.phase === "verified") {
      const snap = toggleFlow.snapshot();
      const liveAi = aiFeatureEnabled(controller.state.capabilities?.features);
      const resolvedRestart =
        snap.phase === "restarting" &&
        snap.targetEnabled !== null &&
        liveAi === snap.targetEnabled;
      await toggleFlow.load(resolvedRestart ? { afterRestart: true } : undefined);
    }
  }, [controller, toggleFlow]);

  useEffect(() => {
    if (toggleState.phase !== "restarting") {
      setRestartTimedOut(false);
      return;
    }
    setRestartTimedOut(false);
    // Controlled restart preserves runtime_generation; chain non-overlapping
    // verify() calls until live capabilities flip or the 60s bound expires.
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | null = null;
    const startedAt = Date.now();
    let attempts = 0;

    const schedule = (delayMs: number) => {
      if (cancelled) return;
      timer = setTimeout(() => {
        void step();
      }, delayMs);
    };

    const step = async () => {
      if (cancelled) return;
      attempts += 1;
      try {
        await controller.verify();
      } catch {
        // Keep retrying until the bounded restart timeout expires.
      }
      if (cancelled) return;
      const snap = toggleFlow.snapshot();
      if (snap.phase !== "restarting") return;
      const liveAi = aiFeatureEnabled(controller.state.capabilities?.features);
      if (
        controller.state.phase === "verified" &&
        snap.targetEnabled !== null &&
        liveAi === snap.targetEnabled
      ) {
        await toggleFlow.load({ afterRestart: true });
        return;
      }
      if (attempts >= RESTART_POLL_MAX_ATTEMPTS || Date.now() - startedAt >= RESTART_POLL_MAX_DURATION_MS) {
        setRestartTimedOut(true);
        return;
      }
      schedule(RESTART_POLL_INTERVAL_MS);
    };

    schedule(RESTART_POLL_INITIAL_DELAY_MS);
    return () => {
      cancelled = true;
      if (timer !== null) clearTimeout(timer);
    };
  }, [controller, toggleFlow, toggleState.phase]);

  useEffect(() => {
    const prev = prevTogglePhaseRef.current;
    const next = toggleState.phase;
    prevTogglePhaseRef.current = next;
    if (prev === next) return;
    if (next === "preview") {
      (toggleConfirmRef.current ?? togglePreviewPanelRef.current)?.focus({ preventScroll: true });
    } else if (next === "restarting") {
      (toggleRestartButtonRef.current ?? toggleSectionHeadingRef.current)?.focus({ preventScroll: true });
    } else if (next === "done") {
      (togglePreviewButtonRef.current ?? toggleSectionHeadingRef.current)?.focus({ preventScroll: true });
    } else if (next === "ready" && prev === "preview") {
      (togglePreviewButtonRef.current ?? toggleSectionHeadingRef.current)?.focus({ preventScroll: true });
    } else if (next === "pending") {
      (toggleRecoverButtonRef.current ?? toggleSectionHeadingRef.current)?.focus({ preventScroll: true });
    } else if (next === "stale") {
      (toggleReloadButtonRef.current ?? toggleSectionHeadingRef.current)?.focus({ preventScroll: true });
    }
  }, [toggleState.phase]);

  const probe = useMemo(
    () =>
      new ProviderProbeController(controller.client, {
        initialProbeAllowed,
        verified: controller.state.phase === "verified",
        phase: controller.state.phase,
        probeCapable:
          aiFeatureEnabled(controller.state.capabilities?.features) &&
          controller.state.capabilities?.features.provider === true,
      }),
    [controller],
  );
  const [probeState, setProbeState] = useState<ProviderProbeSnapshot>(() => probe.snapshot());

  useEffect(() => {
    setProbeState(probe.snapshot());
    const off = probe.subscribe(() => setProbeState(probe.snapshot()));
    return () => {
      off();
      probe.dispose();
    };
  }, [probe]);

  useEffect(() => {
    void probe.sync({
      verified,
      phase: controller.state.phase,
      authority,
      aiEnabled,
      providerAvailable,
    });
  }, [probe, verified, controller.state.phase, authority, aiEnabled, providerAvailable]);

  const refreshPassive = useCallback((ev?: { resync?: boolean; resyncReason?: string }) => {
    if (!ev?.resync) return;
    probe.handleResync(verified, ev.resyncReason);
  }, [probe, verified]);

  useReviewInvalidation(controller, verified && probeCapable, refreshPassive, () => probe.busy);

  const genEnabled = Boolean(features?.generation);
  const askEnabled = Boolean(features?.questions);
  const { status, error, loading, staleAfterResync } = probeState;
  const mismatch = aiRuntimeMismatch(toggleState.configuration, features);
  const configuredEnabled = toggleState.configuredEnabled ?? aiEnabled;
  const nextToggleTarget = !configuredEnabled;
  const toggleNeedsConfirmation =
    toggleState.plan?.impact.requires_confirmation === true ||
    toggleState.plan?.impact.controlled_restart_required === true;
  const navLinks = otherSettingsLinks(features, "/settings/ai", controller.hostMode);

  const toggleLiveAnnouncement =
    toggleState.phase === "loading"
      ? "AI 설정을 불러오는 중입니다."
      : toggleState.phase === "previewing"
        ? "AI 설정 변경 계획을 확인하는 중입니다."
        : toggleState.phase === "committing"
          ? "AI 설정 변경을 적용하는 중입니다."
          : toggleState.phase === "restarting"
            ? restartTimedOut
              ? RESTART_TIMEOUT_MESSAGE
              : "설정이 적용되었습니다. 데몬 제어 재시작 후 자동으로 다시 연결됩니다…"
            : toggleState.phase === "done"
              ? "AI 설정 변경이 반영되었습니다."
              : toggleState.phase === "stale"
                ? "설정 리비전이 변경되었거나 계획이 만료되었습니다. 현재 설정을 다시 불러온 뒤 진행하세요."
                : toggleState.phase === "error" && toggleState.reason
                  ? toggleState.reason
                  : "";

  return <section className="panel screen" data-provider-screen>
    <h1>AI 제공자</h1>

    <section className="home-section" aria-label="AI 기능 설정" data-testid="ai-toggle-section">
      <h2 ref={toggleSectionHeadingRef} tabIndex={-1}>AI 기능 설정</h2>
      <p>
        현재 실행 상태: <strong data-testid="ai-live-state">{aiEnabled ? "켜짐" : "꺼짐"}</strong>
        {toggleState.configuration !== null ? (
          <>
            {" · "}저장된 설정: <strong data-testid="ai-configured-state">{toggleState.configuredEnabled ? "켜짐" : "꺼짐"}</strong>
            {" · "}리비전 <span className="muted-code">{toggleState.configuration.config_revision}</span>
          </>
        ) : null}
      </p>
      <p className="sr-only" aria-live="polite" aria-atomic="true" data-testid="ai-toggle-live">
        {toggleLiveAnnouncement}
      </p>
      {mismatch?.pendingRestart && toggleState.phase !== "restarting" && (
        <div className="banner" data-tone="warning" data-testid="ai-pending-restart">
          <p>
            저장된 AI 설정({mismatch.configuredEnabled ? "켜짐" : "꺼짐"})과 현재 실행 중인 서비스 상태({mismatch.liveEnabled ? "켜짐" : "꺼짐"})가 다릅니다. 데몬 재시작이 완료되면 새 설정이 반영됩니다.
          </p>
          <button type="button" onClick={() => void recheckConnection()}>연결 상태 다시 확인</button>
        </div>
      )}
      {!verified && <p className="hint">연결이 확인된 소유자 세션에서 AI 기능 설정을 변경할 수 있습니다.</p>}
      {verified && (!isOwner || toggleState.phase === "forbidden") && (
        <p className="hint">AI 기능 설정은 소유자 세션에서만 변경할 수 있습니다.</p>
      )}
      {toggleState.reason && <p role="alert">{toggleState.reason}</p>}
      {toggleState.phase === "error" && toggleState.configuration === null && (
        <div className="form-row">
          <button type="button" disabled={!verified || !isOwner} onClick={() => void toggleFlow.load()}>현재 설정 다시 불러오기</button>
        </div>
      )}
      {toggleState.configuration !== null && ["ready", "done", "error"].includes(toggleState.phase) && (
        <div className="form-row">
          <button
            ref={togglePreviewButtonRef}
            type="button"
            data-testid="ai-toggle-preview"
            disabled={!verified || !isOwner}
            onClick={() => {
              setToggleConfirmed(false);
              void toggleFlow.preview(nextToggleTarget);
            }}
          >
            {mismatch?.pendingRestart
              ? (configuredEnabled ? "저장된 AI 설정 다시 끄기" : "저장된 AI 설정 다시 켜기")
              : (configuredEnabled ? "AI 기능 끄기" : "AI 기능 켜기")}
          </button>
        </div>
      )}
      {(toggleState.phase === "previewing" || toggleState.phase === "committing") && (
        <p className="hint" data-testid="ai-toggle-busy">AI 설정 작업을 처리하는 중…</p>
      )}
      {toggleState.phase === "preview" && toggleState.plan && (
        <div ref={togglePreviewPanelRef} tabIndex={-1} data-testid="ai-toggle-preview-panel">
          <p>
            변경 예정: AI 기능 <strong>{toggleState.targetEnabled ? "켜기" : "끄기"}</strong> (기준 리비전 {toggleState.plan.base_config_revision})
          </p>
          <p>
            {toggleState.plan.impact.controlled_restart_required === true
              ? "적용 시 데몬 제어 재시작이 필요합니다. 재시작 동안 잠시 연결이 끊겼다가 자동으로 다시 연결됩니다."
              : "변경 사항이 없어 데몬 재시작이 필요하지 않습니다."}
          </p>
          {toggleNeedsConfirmation && (
            <label className="choice">
              <input
                ref={toggleConfirmRef}
                type="checkbox"
                data-testid="ai-toggle-confirm"
                checked={toggleConfirmed}
                onChange={(event) => setToggleConfirmed(event.target.checked)}
              />
              데몬 제어 재시작 및 AI 기능 변경 영향을 확인했습니다
            </label>
          )}
          <div className="form-row">
            <button
              type="button"
              className="primary"
              data-testid="ai-toggle-commit"
              disabled={!verified || !isOwner || (toggleNeedsConfirmation && !toggleConfirmed)}
              onClick={() => void toggleFlow.commit(toggleConfirmed)}
            >
              확인 후 적용
            </button>
            <button
              type="button"
              data-testid="ai-toggle-cancel"
              onClick={() => {
                toggleFlow.cancel();
                setToggleConfirmed(false);
              }}
            >
              취소
            </button>
          </div>
        </div>
      )}
      {toggleState.phase === "pending" && (
        <div data-testid="ai-toggle-pending">
          <p>이전 AI 설정 요청의 결과를 확인해야 합니다. 작업 ID: <span className="muted-code">{toggleState.pending?.operationId}</span></p>
          <button ref={toggleRecoverButtonRef} type="button" data-testid="ai-toggle-recover" disabled={!verified || !isOwner} onClick={() => void toggleFlow.recover()}>작업 결과 확인</button>
        </div>
      )}
      {toggleState.phase === "stale" && (
        <div data-testid="ai-toggle-stale">
          <p>설정 리비전이 변경되었거나 계획이 만료되었습니다. 현재 설정을 다시 불러온 뒤 진행하세요.</p>
          <button ref={toggleReloadButtonRef} type="button" data-testid="ai-toggle-reload" disabled={!verified || !isOwner} onClick={() => void toggleFlow.load()}>현재 설정 다시 불러오기</button>
        </div>
      )}
      {toggleState.phase === "restarting" && (
        <div data-testid="ai-toggle-restarting">
          <p>{restartTimedOut ? RESTART_TIMEOUT_MESSAGE : "설정이 적용되었습니다. 데몬 제어 재시작 후 자동으로 다시 연결됩니다…"}</p>
          <button ref={toggleRestartButtonRef} type="button" data-testid="ai-toggle-recheck" onClick={() => void recheckConnection()}>연결 상태 다시 확인</button>
        </div>
      )}
      {toggleState.phase === "done" && (
        <p className="hint" data-testid="ai-toggle-done">AI 설정 변경이 반영되었습니다.</p>
      )}
    </section>

    {!aiEnabled ? (
      <div className="home-section" data-testid="ai-disabled-panel">
        <p>현재 AI 기능이 꺼져 있습니다. Codex 연결을 확인하거나 외부 제공자를 호출하지 않습니다.</p>
        <p className="hint">문서 가져오기, 읽기, 검색, 참조·백링크, 검토, 노트, 초안 관리 및 백업 기능은 AI 없이 그대로 사용할 수 있습니다.</p>
      </div>
    ) : (
      <>
        <p>호스트의 Codex 구독 연결 상태입니다. 서비스 기능 지원과 계정 준비는 별개입니다.</p>
        <p>생성 {genEnabled?"지원됨":"제공되지 않음"} · 질문 {askEnabled?"지원됨":"제공되지 않음"}. 연결 확인은 요청의 완료나 원본 접근을 보장하지 않습니다.</p>
        {controller.state.capabilities && !genEnabled && !askEnabled && <p data-provider-feature-absence>현재 이 서비스에서는 생성과 질문 기능이 모두 제공되지 않습니다. 이는 서비스 기능 설정에 따른 것이며 호스트 Codex 계정 로그인이나 사용량 문제와는 별개입니다.</p>}
        <button type="button" aria-disabled={!verified || !providerAvailable || loading} onClick={() => { void probe.refresh({ verified, phase: controller.state.phase, authority, aiEnabled, providerAvailable }); }}>제공자 상태 새로 고침</button>
        <p role="status" aria-live="polite" aria-atomic="true">{!verified ? "서비스 연결이 확인되지 않아 현재 제공자 준비 상태를 확인할 수 없습니다. 연결 복구 후 새로 고침하세요." : !providerAvailable ? "현재 이 서비스에서는 AI 제공자 연결 확인이 제공되지 않습니다." : loading ? "제공자 상태 확인 중…" : error ? "제공자 상태 확인 실패" : status ? labels[status.state] : staleAfterResync ? "연결 복구 또는 상태 동기화 후 제공자 준비 상태를 다시 확인해야 합니다. 새로 고침하세요." : "연결 상태를 확인할 수 없습니다"}</p>
        {error && <p role="alert">{error}</p>}
        {verified && status && <div data-provider-status>
          <h2>Codex</h2><p data-provider-state>{labels[status.state]}</p>
          {status.reason && <p data-provider-reason>{reasons[status.reason] ?? "호스트에서 제공자 상태를 확인하세요"}</p>}
          <dl><dt>로그인 방식</dt><dd>{status.authentication_mode === "chatgpt" ? "ChatGPT 구독" : status.authentication_mode === "apiKey" ? "API 키 로그인 (지원되지 않음)" : "확인되지 않음"}</dd>
            <dt>일반 구독 사용</dt><dd>{status.ordinary_usage_allowed == null ? "사용량 정보 없음" : status.ordinary_usage_allowed ? "현재 허용됨" : "현재 허용되지 않음"}</dd>
            <dt>실행 모드</dt><dd>{status.read_only ? "읽기 전용 · 추가 승인 없음" : "확인되지 않음"}</dd>
            {status.model && <><dt>현재 모델</dt><dd>{status.model}{status.effort ? ` · ${status.effort}` : ""}</dd></>}
          </dl>
          <p>모델 목록과 사용량 조회는 실제 요청의 접근 권한이나 완료를 보장하지 않습니다. 사용량 정보가 없을 때 한도를 추정하지 않습니다.</p>
        </div>}
        <p>로그인·계정·결제 설정은 호스트의 Codex에서 관리합니다. 연결이 없어도 기존 문서 읽기와 Review는 계속 사용할 수 있습니다.</p>
      </>
    )}

    <nav aria-label="다른 설정" className="form-row">
      {navLinks.map((item) =>
        <a className="action-link" key={item.path} href={href(item.path)} onClick={event => {
          if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
          event.preventDefault();
          navigate(item.path);
        }}>{item.label}</a>)}
    </nav>
  </section>;
}
