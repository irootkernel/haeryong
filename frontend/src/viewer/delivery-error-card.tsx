import { useState } from "react";
import type { ClassifiedDeliveryError, RecoveryActionSpec } from "./delivery-errors.ts";

export interface DeliveryErrorCardProps {
  error: ClassifiedDeliveryError;
  /** Optional prefix line preserved for screen-specific context (e.g. "페이지 연결을 확인하지 못했습니다"). */
  contextPrefix?: string;
  /** Heading level (1 for full-screen revoked Reader view, 2/3 for inline panels). */
  headingLevel?: 1 | 2 | 3;
  /** True when mounted in Gul hosted mode; double-guards against rendering /connect links. */
  hosted?: boolean;
  /** Optional href translator from shell navigation context. */
  href?: (path: string) => string;
  /** Optional SPA navigation handler. */
  onNavigate?: (path: string) => void;
  /** Busy flag for reopen/retry actions. */
  busy?: boolean;
  busyLabel?: string;
  onRetry?: () => void;
  onReopen?: () => void;
  onReconnect?: () => void;
  onReload?: () => void;
  onClosePreview?: () => void;
}

export function DeliveryErrorCard({
  error,
  contextPrefix,
  headingLevel = 3,
  hosted = false,
  href,
  onNavigate,
  busy = false,
  busyLabel = "처리 중…",
  onRetry,
  onReopen,
  onReconnect,
  onReload,
  onClosePreview,
}: DeliveryErrorCardProps) {
  const [copyStatus, setCopyStatus] = useState("");
  const [copyFallback, setCopyFallback] = useState(false);

  const { diagnostics } = error;
  const hasDiagnostics =
    diagnostics.httpStatus !== null ||
    diagnostics.code !== null ||
    diagnostics.reason !== null ||
    diagnostics.operation !== null ||
    diagnostics.requestId !== null;

  const resolveHref = (path: string): string => (href ? href(path) : path);

  const handleCopy = async () => {
    try {
      if (typeof navigator !== "undefined" && navigator.clipboard && typeof navigator.clipboard.writeText === "function") {
        await navigator.clipboard.writeText(error.copyText);
        setCopyFallback(false);
        setCopyStatus("진단 정보를 복사했습니다.");
        return;
      }
    } catch {
      // Clipboard API may be unavailable on non-secure or restricted mobile contexts.
    }
    setCopyFallback(true);
    setCopyStatus("자동 복사를 사용할 수 없습니다. 아래 상자에서 직접 복사하세요.");
  };

  const renderAction = (action: RecoveryActionSpec) => {
    // Double-guard: never render a /connect link in hosted (Gul) mode.
    if (hosted && (action.kind === "connect" || action.href === "/connect")) {
      return null;
    }

    if (action.kind === "connect") {
      const target = action.href ?? "/connect";
      return (
        <a
          key={action.kind}
          className={action.primary ? "action-link primary" : "action-link"}
          href={resolveHref(target)}
          data-recovery-action={action.kind}
          onClick={(event) => {
            if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
            if (onReconnect) {
              event.preventDefault();
              onReconnect();
            } else if (onNavigate) {
              event.preventDefault();
              onNavigate(target);
            }
          }}
        >
          {action.label}
        </a>
      );
    }

    if (action.kind === "open_trash" || action.kind === "open_library" || action.kind === "open_settings") {
      const target = action.href ?? (action.kind === "open_trash" ? "/trash" : action.kind === "open_settings" ? "/settings" : "/library");
      return (
        <a
          key={action.kind}
          className={action.primary ? "action-link primary" : "action-link"}
          href={resolveHref(target)}
          data-recovery-action={action.kind}
          onClick={(event) => {
            if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
            if (onNavigate) {
              event.preventDefault();
              onNavigate(target);
            }
          }}
        >
          {action.label}
        </a>
      );
    }

    if (action.kind === "host_reconnect") {
      if (!onReconnect) return null;
      return (
        <button
          key={action.kind}
          type="button"
          className={action.primary ? "primary" : undefined}
          data-recovery-action={action.kind}
          disabled={busy}
          onClick={onReconnect}
        >
          {action.label}
        </button>
      );
    }

    if (action.kind === "reopen_session" || action.kind === "retry_fresh_key" || action.kind === "reconcile_operation") {
      const handler = onReopen ?? onRetry;
      if (!handler) return null;
      return (
        <button
          key={action.kind}
          type="button"
          className={action.primary ? "primary" : undefined}
          data-recovery-action={action.kind}
          disabled={busy}
          onClick={handler}
        >
          {busy ? busyLabel : action.label}
        </button>
      );
    }

    if (action.kind === "retry") {
      const handler = onRetry ?? onReopen;
      if (!handler) return null;
      return (
        <button
          key={action.kind}
          type="button"
          className={action.primary ? "primary" : undefined}
          data-recovery-action={action.kind}
          disabled={busy}
          onClick={handler}
        >
          {busy ? busyLabel : action.label}
        </button>
      );
    }

    if (action.kind === "reload_page") {
      const handler = onReload ?? (() => { if (typeof location !== "undefined") location.reload(); });
      return (
        <button
          key={action.kind}
          type="button"
          className={action.primary ? "primary" : undefined}
          data-recovery-action={action.kind}
          onClick={handler}
        >
          {action.label}
        </button>
      );
    }

    if (action.kind === "close_preview") {
      if (!onClosePreview) return null;
      return (
        <button
          key={action.kind}
          type="button"
          className={action.primary ? "primary" : undefined}
          data-recovery-action={action.kind}
          disabled={busy}
          onClick={onClosePreview}
        >
          {busy ? busyLabel : action.label}
        </button>
      );
    }

    return null;
  };

  const renderedActions = error.actions.map(renderAction).filter(Boolean);

  return (
    <section
      className="delivery-error-card"
      data-tone={error.tone}
      data-error-kind={error.kind}
      data-testid="delivery-error-card"
    >
      <div className="delivery-error-alert" role="alert">
        {headingLevel === 1 ? (
          <h1 className="delivery-error-title">{error.title}</h1>
        ) : headingLevel === 2 ? (
          <h2 className="delivery-error-title">{error.title}</h2>
        ) : (
          <h3 className="delivery-error-title">{error.title}</h3>
        )}
        {contextPrefix && (
          <p className="delivery-error-context">
            {contextPrefix}: {error.title}
          </p>
        )}
        <p className="delivery-error-guidance">{error.guidance}</p>
      </div>

      {hasDiagnostics && (
        <div className="delivery-diagnostics" data-testid="delivery-diagnostics">
          <dl className="delivery-diagnostics-list">
            {diagnostics.httpStatus !== null && (
              <div className="delivery-diagnostic-row">
                <dt>HTTP 상태</dt>
                <dd data-diagnostic="http-status">HTTP {diagnostics.httpStatus}</dd>
              </div>
            )}
            {diagnostics.code !== null && (
              <div className="delivery-diagnostic-row">
                <dt>오류 코드</dt>
                <dd data-diagnostic="error-code">{diagnostics.code}</dd>
              </div>
            )}
            {diagnostics.reason !== null && (
              <div className="delivery-diagnostic-row">
                <dt>상세 사유</dt>
                <dd data-diagnostic="error-reason">{diagnostics.reason}</dd>
              </div>
            )}
            {diagnostics.operation !== null && (
              <div className="delivery-diagnostic-row">
                <dt>작업</dt>
                <dd data-diagnostic="operation">{diagnostics.operation}</dd>
              </div>
            )}
            {diagnostics.requestId !== null && (
              <div className="delivery-diagnostic-row">
                <dt>Request ID</dt>
                <dd data-diagnostic="request-id">Request ID: {diagnostics.requestId}</dd>
              </div>
            )}
          </dl>
          <div className="delivery-diagnostics-copy">
            <button
              type="button"
              className="delivery-copy-button"
              data-testid="delivery-copy-diagnostics"
              onClick={() => void handleCopy()}
            >
              진단 정보 복사
            </button>
            <span className="delivery-copy-status" role="status" aria-live="polite">
              {copyStatus}
            </span>
          </div>
          {copyFallback && (
            <label className="field delivery-copy-fallback">
              <span>진단 요약 (직접 선택하여 복사)</span>
              <textarea
                readOnly
                rows={4}
                value={error.copyText}
                onFocus={(event) => event.currentTarget.select()}
              />
            </label>
          )}
        </div>
      )}

      {renderedActions.length > 0 && (
        <div className="form-row delivery-error-actions" data-testid="delivery-error-actions">
          {renderedActions}
        </div>
      )}
    </section>
  );
}
