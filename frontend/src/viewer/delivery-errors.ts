// Composite Reader and Draft delivery error classifier and non-sensitive
// diagnostic formatter (TASK-017-04). Never fabricates unobserved HTTP status,
// details.reason, or request_id, and scrubs secrets before rendering or copy.
import { ApiError, NetworkError, UncertainResponseError } from "../client/types.ts";
import { containsCapabilityToken } from "./channel.ts";

export type DeliveryOperation =
  | "reader_open"
  | "reader_renew"
  | "reader_close"
  | "reader_bootstrap"
  | "document_load"
  | "document_lifecycle"
  | "version_files"
  | "draft_open"
  | "draft_renew"
  | "draft_close"
  | "draft_load"
  | "viewer_handshake"
  | "viewer_load"
  | "operation_lookup"
  | "unknown";

export type DeliveryErrorKind =
  | "auth_required"
  | "origin_or_access_denied"
  | "render_session_expired"
  | "document_unavailable"
  | "operation_conflict"
  | "reconciliation_required"
  | "render_session_stale"
  | "feature_not_ready"
  | "service_recovering"
  | "viewer_connection_failed"
  | "network_error"
  | "unknown_error";

export type RecoveryActionKind =
  | "connect"
  | "host_reconnect"
  | "reopen_session"
  | "retry"
  | "retry_fresh_key"
  | "reconcile_operation"
  | "reload_page"
  | "open_trash"
  | "open_library"
  | "open_settings"
  | "close_preview";

export type ViewerHandshakePhase = "iframe_load" | "handshake_timeout" | "channel_error" | "viewer_error";

/** Client-side iframe load or ViewerChannel handshake failure (never carries a fabricated HTTP status or request_id). */
export class ViewerConnectionError extends Error {
  readonly code: string;
  readonly phase: ViewerHandshakePhase;
  readonly reason: string | null;
  constructor(phase: ViewerHandshakePhase, code: string, message: string, reason: string | null = null) {
    super(message);
    this.name = "ViewerConnectionError";
    this.phase = phase;
    this.code = code;
    this.reason = reason;
  }
}

export interface DiagnosticFields {
  operation: string | null;
  httpStatus: number | null;
  code: string | null;
  reason: string | null;
  requestId: string | null;
  retryable: boolean | null;
}

export interface RecoveryActionSpec {
  kind: RecoveryActionKind;
  label: string;
  href?: string;
  primary?: boolean;
}

export interface DeliveryErrorContext {
  operation?: DeliveryOperation | string | null;
  /** True when mounted inside Gul or another external host shell (controller.hostMode). */
  hosted?: boolean;
  /** True when classifying a DraftPreview error instead of a published Reader error. */
  draft?: boolean;
  /** Known document lifecycle ("active" | "archived" | "trash" | "purged") when observed. */
  lifecycle?: string | null;
  /** Optional active capability token to scrub if accidentally echoed in any field. */
  activeCapabilityToken?: string | null;
}

export interface ClassifiedDeliveryError {
  kind: DeliveryErrorKind;
  tone: "warning" | "danger";
  closeIframe: boolean;
  /** True when ReaderScreen must clear protected views and replace the shell screen with this classified card. */
  revokeProtectedReader: boolean;
  title: string;
  guidance: string;
  diagnostics: DiagnosticFields;
  actions: RecoveryActionSpec[];
  copyText: string;
}

// Strict canonical token allowlists (F5): no dots, colons, hosts, URLs, or long hex secrets.
const SAFE_CODE_RE = /^[A-Z][A-Z0-9_]{0,63}$/;
const SAFE_REASON_RE = /^[a-z][a-z0-9_]{0,63}$/;
const SAFE_OPERATION_RE = /^[a-z][a-z0-9_]{0,47}$/;

// Canonical Haeryong server request_id formats (matches internal/adapters/http/requestmeta/middleware.go:46-49,154-159,
// while capping hex suffix at 31 chars so 32+ hex secrets are always rejected).
const CANONICAL_UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const CANONICAL_UUID16_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{2}$/;
const CANONICAL_HEX16_RE = /^[0-9a-f]{16}$/;
const CANONICAL_REQ_PREF_RE = /^req-(?:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{8,31})$/;

// Unanchored 32+ hex secret detector (catches req-<64-hex>, prefix_<32-hex>, raw tokens).
const RAW_HEX_SECRET_RE = /[0-9a-f]{32,}/i;
const SENSITIVE_MARKER_RE = /(?:bearer[\s_:-]+|authorization|set-cookie|cookie|host\s*[:=]|https?:\/\/|\/rd?\/)/i;
const HOST_PORT_OR_FQDN_RE = /\b(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+(?::\d{1,5})?|localhost:\d{1,5}|\[[0-9a-f:]+\](?::\d{1,5})?)\b/i;

const ORIGIN_REASONS = new Set([
  "origin_rejected",
  "host_rejected",
  "null_origin_rejected",
  "missing_origin",
  "companion_origin_rejected",
  "renderer_origin_rejected",
  "cors_header_rejected",
  "cors_method_rejected",
  "shell_origin_unregistered",
  "shell_origin_scope_mismatch",
]);

const FEATURE_NOT_READY_REASONS = new Set([
  "feature_not_ready",
  "ai_disabled",
  "renderer_remote_ingress",
  "renderer_account_unsupported",
]);

const DELETED_DOC_REASONS = new Set([
  "document_not_found",
  "version_not_found",
  "document_trashed",
  "document_purged",
  "target_no_longer_visible",
  "target_gone",
]);

const LIFECYCLE_CONFLICT_REASONS = new Set([
  "delivery_denied",
  "target_no_longer_visible",
  "document_trashed",
  "document_purged",
  "document_archived",
]);

const SESSION_CONTROL_OPERATIONS = new Set([
  "reader_renew",
  "reader_close",
  "draft_renew",
  "draft_close",
]);

const NATIVE_AUTH_CODES = new Set([
  "NATIVE_SESSION_NOT_ATTACHED",
  "NATIVE_NO_CREDENTIAL",
  "NATIVE_SESSION_LOGGED_OUT",
  "NATIVE_CREDENTIAL_MISMATCHED",
]);

function hasSensitiveMarker(value: string, activeToken?: string | null): boolean {
  if (containsCapabilityToken(value, activeToken)) return true;
  if (SENSITIVE_MARKER_RE.test(value)) return true;
  if (HOST_PORT_OR_FQDN_RE.test(value)) return true;
  if (RAW_HEX_SECRET_RE.test(value)) return true;
  if (activeToken && activeToken.length >= 6 && value.toLowerCase().includes(activeToken.toLowerCase())) return true;
  return false;
}

export function sanitizeDiagnosticCode(raw: unknown, activeToken?: string | null): string | null {
  if (typeof raw !== "string") return null;
  const trimmed = raw.trim();
  if (!trimmed || !SAFE_CODE_RE.test(trimmed)) return null;
  if (hasSensitiveMarker(trimmed, activeToken)) return null;
  return trimmed;
}

export function sanitizeDiagnosticReason(raw: unknown, activeToken?: string | null): string | null {
  if (typeof raw !== "string") return null;
  const trimmed = raw.trim();
  if (!trimmed || !SAFE_REASON_RE.test(trimmed)) return null;
  if (hasSensitiveMarker(trimmed, activeToken)) return null;
  return trimmed;
}

export function sanitizeRequestId(raw: unknown, activeToken?: string | null): string | null {
  if (typeof raw !== "string") return null;
  const trimmed = raw.trim();
  if (!trimmed) return null;
  const matchesCanonical =
    CANONICAL_UUID_RE.test(trimmed) ||
    CANONICAL_UUID16_RE.test(trimmed) ||
    CANONICAL_HEX16_RE.test(trimmed) ||
    CANONICAL_REQ_PREF_RE.test(trimmed);
  if (!matchesCanonical) return null;
  if (hasSensitiveMarker(trimmed, activeToken)) return null;
  return trimmed;
}

function sanitizeOperation(raw: unknown, activeToken?: string | null): string | null {
  if (typeof raw !== "string") return null;
  const trimmed = raw.trim();
  if (!trimmed || trimmed === "unknown" || !SAFE_OPERATION_RE.test(trimmed)) return null;
  if (hasSensitiveMarker(trimmed, activeToken)) return null;
  return trimmed;
}

function sanitizeLifecycle(raw: unknown): string | null {
  if (typeof raw !== "string") return null;
  const trimmed = raw.trim().toLowerCase();
  if (["active", "archived", "trash", "purged"].includes(trimmed)) return trimmed;
  return null;
}

/**
 * Scrub bearer tokens, full Cookie/Set-Cookie/Authorization header lines,
 * raw or arbitrarily percent-encoded capability path tokens (/r/<t>, /rd/<t>),
 * Host:/host= headers, URLs, hostnames/host:port, and unanchored 32+ hex secrets.
 */
export function scrubDiagnosticText(value: string, activeToken?: string | null): string {
  // 1. Scrub full Cookie / Set-Cookie / Authorization header values FIRST (before
  // activeToken/capability replacement could break the header name/separator boundary),
  // using punctuation-safe boundaries so "[Authorization: Basic dummy]" and
  // "Cookie:sid=<activeToken>; second=demo2" leave zero secret fragments.
  let out = value.replace(
    /(^|[^a-z0-9_-])(?:Authorization|Set-Cookie|Cookie)\s*[:=]\s*[^\r\n]+/gi,
    (match, prefix: string) => {
      const closing = prefix === "[" && match.endsWith("]") ? "]" : "";
      return `${prefix}[redacted]${closing}`;
    },
  );

  // 2. Scrub whitespace-delimited tokens that embed raw or multi-encoded capability tokens.
  out = out
    .split(/(\s+)/)
    .map((part) => {
      if (!part || /^\s+$/.test(part)) return part;
      if (containsCapabilityToken(part, activeToken)) return "[redacted]";
      return part;
    })
    .join("");

  if (activeToken && activeToken.length >= 6) {
    out = out.split(activeToken).join("[redacted]");
    try {
      const encoded = encodeURIComponent(activeToken);
      if (encoded !== activeToken) out = out.split(encoded).join("[redacted]");
    } catch {
      // Ignore malformed encoding edge cases.
    }
  }
  out = out.replace(/\bBearer\s+\S+/gi, "Bearer [redacted]");
  out = out.replace(/\/rd?\/[0-9a-zA-Z_%-]{16,}/gi, "/r/[redacted]");
  out = out.replace(/\bhost\s*[:=]\s*[^\s;,]+/gi, "Host: [redacted]");
  out = out.replace(/https?:\/\/[^\s"'<>]+/gi, "[redacted-url]");
  out = out.replace(new RegExp(HOST_PORT_OR_FQDN_RE.source, "gi"), "[redacted-host]");
  out = out.replace(/[0-9a-f]{32,}/gi, "[redacted]");
  // Fail closed if nested percent-encoding or split capability fragments still trigger containsCapabilityToken.
  if (containsCapabilityToken(out, activeToken)) return "[redacted]";
  return out;
}

/**
 * True ONLY when a DraftPreview ViewerChannel error is fatal and must retire
 * the draft iframe. Post-ready authored script/promise errors remain non-fatal
 * notices so the readable draft preview stays mounted (matching IsolatedViewer).
 */
export function isFatalDraftChannelError(code: string, handshakeDone: boolean): boolean {
  if (code === "PAGE_CHANNEL_ERROR") return true;
  if (code === "AUTHORED_SCRIPT_ERROR" || code === "AUTHORED_PROMISE_ERROR") return false;
  return !handshakeDone;
}

/** Build a compact plain-text diagnostic summary containing ONLY actually observed non-sensitive fields. */
export function formatDiagnosticSummary(kind: DeliveryErrorKind, diagnostics: DiagnosticFields): string {
  const lines: string[] = [`kind: ${kind}`];
  if (diagnostics.operation !== null) lines.push(`operation: ${diagnostics.operation}`);
  if (diagnostics.httpStatus !== null) lines.push(`HTTP ${diagnostics.httpStatus}`);
  if (diagnostics.code !== null) lines.push(`code: ${diagnostics.code}`);
  if (diagnostics.reason !== null) lines.push(`reason: ${diagnostics.reason}`);
  if (diagnostics.requestId !== null) lines.push(`Request ID: ${diagnostics.requestId}`);
  return lines.join("\n");
}

function buildResult(
  kind: DeliveryErrorKind,
  tone: "warning" | "danger",
  closeIframe: boolean,
  revokeProtectedReader: boolean,
  title: string,
  guidance: string,
  diagnostics: DiagnosticFields,
  actions: RecoveryActionSpec[],
  hosted: boolean,
): ClassifiedDeliveryError {
  // Defense in depth: never leak /connect into Gul hosted shells.
  const safeActions = hosted ? actions.filter((action) => action.kind !== "connect" && action.href !== "/connect") : actions;
  return {
    kind,
    tone,
    closeIframe,
    revokeProtectedReader,
    title,
    guidance,
    diagnostics,
    actions: safeActions,
    copyText: formatDiagnosticSummary(kind, diagnostics),
  };
}

/** Classify an explicit pre-call hosted boundary block (e.g. remote Gul Draft Preview disallowed, zero HTTP calls sent). */
export function classifyHostedDraftPreviewBlocked(reason: string | null): ClassifiedDeliveryError {
  const sanitizedReason = sanitizeDiagnosticReason(reason);
  const featureBlocked = sanitizedReason === "feature_not_ready" || sanitizedReason === "renderer_remote_ingress";
  const diagnostics: DiagnosticFields = {
    operation: "draft_open",
    httpStatus: null,
    code: featureBlocked ? "FEATURE_NOT_READY" : "REMOTE_DRAFT_PREVIEW_DISALLOWED",
    reason: sanitizedReason,
    requestId: null,
    retryable: false,
  };
  return buildResult(
    featureBlocked ? "feature_not_ready" : "origin_or_access_denied",
    "warning",
    true,
    false,
    featureBlocked ? "초안 미리보기 기능이 비활성화되어 있습니다" : "원격 호스트에서 초안 미리보기가 제한됩니다",
    featureBlocked
      ? "현재 호스트 설정에서 초안 미리보기 기능을 사용할 수 없습니다."
      : "원격 호스트(Gul) 경계에서는 미게시 초안 미리보기(/rd/)가 허용되지 않습니다. 로컬 호스트 환경에서 초안을 확인하세요.",
    diagnostics,
    [{ kind: "close_preview", label: "미리보기 닫기", primary: true }],
    true,
  );
}

/** Classify an explicit owner lifecycle closure (e.g., moving the open document to Trash from the Reader). */
export function classifyDocumentLifecycleClosed(
  lifecycle: "trash" | "purged" | "archived",
  hosted = false,
): ClassifiedDeliveryError {
  const reason = lifecycle === "purged" ? "document_purged" : lifecycle === "archived" ? "document_archived" : "document_trashed";
  const code = lifecycle === "purged" ? "DOCUMENT_PURGED" : lifecycle === "archived" ? "DOCUMENT_ARCHIVED" : "DOCUMENT_TRASHED";
  const diagnostics: DiagnosticFields = {
    operation: "document_lifecycle",
    httpStatus: null,
    code,
    reason,
    requestId: null,
    retryable: false,
  };
  const guidance = lifecycle === "purged"
    ? "문서가 영구 삭제되어 페이지를 닫았습니다. 서재 또는 휴지통에서 상태를 확인하세요."
    : lifecycle === "archived"
      ? "문서가 보관 상태로 변경되어 페이지를 닫았습니다. 서재에서 다시 열 수 있습니다."
      : "문서가 휴지통으로 이동되어 페이지를 닫았습니다. 휴지통에서 복원하거나 서재로 이동하세요.";
  return buildResult(
    "document_unavailable",
    "danger",
    true,
    true,
    "이 문서를 더 이상 표시할 수 없습니다.",
    guidance,
    diagnostics,
    [
      { kind: "open_trash", label: "휴지통 열기", href: "/trash", primary: true },
      { kind: "open_library", label: "서재 열기", href: "/library" },
    ],
    hosted,
  );
}

/**
 * Composite `(operation, status, code, reason, retryable, lifecycle)` error classifier
 * shared across ReaderScreen, IsolatedViewer, DraftPreview, and mounted consumable viewers.
 */
export function classifyDeliveryError(error: unknown, context: DeliveryErrorContext = {}): ClassifiedDeliveryError {
  const hosted = Boolean(context.hosted);
  const activeToken = context.activeCapabilityToken ?? null;
  const rawOperation = (error instanceof ApiError && error.operation) ? error.operation : (context.operation ?? null);
  const operation = sanitizeOperation(rawOperation, activeToken);
  const draft = Boolean(context.draft) || (operation !== null && operation.startsWith("draft_"));

  // 1. Client-side content iframe load / ViewerChannel handshake failure (never fabricates HTTP status or request_id).
  if (error instanceof ViewerConnectionError) {
    const fallbackOp = error.phase === "iframe_load" ? "viewer_load" : "viewer_handshake";
    const diagnostics: DiagnosticFields = {
      operation: operation ?? fallbackOp,
      httpStatus: null,
      code: sanitizeDiagnosticCode(error.code, activeToken) ?? "VIEWER_CONNECTION_FAILED",
      reason: sanitizeDiagnosticReason(error.reason, activeToken),
      requestId: null,
      retryable: true,
    };
    const actions: RecoveryActionSpec[] = [
      { kind: "reopen_session", label: "다시 열기", primary: true },
      { kind: "reload_page", label: "화면 새로고침" },
      ...(draft ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }] : []),
    ];
    return buildResult(
      "viewer_connection_failed",
      "warning",
      true,
      false,
      "뷰어 연결 실패",
      "문서 뷰어 프레임 로드 또는 채널 핸드셰이크를 완료하지 못했습니다. 서버 API 거부와는 별개의 뷰어·브라우저 연결 문제일 수 있습니다. 다시 열거나 화면을 새로고침하세요.",
      diagnostics,
      actions,
      hosted,
    );
  }

  // 2. Local Companion facade errors whose status was synthesized locally (never print fabricated HTTP <status>).
  if (error instanceof ApiError && !error.statusObserved) {
    const code = sanitizeDiagnosticCode(error.code, activeToken);
    const reason = sanitizeDiagnosticReason(error.details.reason, activeToken);
    const requestId = sanitizeRequestId(error.requestId, activeToken);
    const diagnostics: DiagnosticFields = {
      operation,
      httpStatus: null,
      code,
      reason,
      requestId,
      retryable: error.retryable,
    };
    if (code === "RENDER_SESSION_NOT_FOUND") {
      return buildResult(
        "render_session_expired",
        "warning",
        true,
        false,
        "뷰어 세션이 만료되었거나 찾을 수 없습니다",
        "현재 로컬 뷰어 전달 세션을 찾을 수 없습니다. 문서는 삭제된 것이 아니며 새 세션으로 다시 열 수 있습니다.",
        diagnostics,
        [
          { kind: "reopen_session", label: "새 세션으로 다시 열기", primary: true },
          { kind: "reload_page", label: "화면 새로고침" },
          ...(draft ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }] : []),
        ],
        hosted,
      );
    }
    if (code !== null && NATIVE_AUTH_CODES.has(code)) {
      return buildResult(
        "auth_required",
        "danger",
        true,
        true,
        "로컬 세션 연결이 필요합니다",
        "로컬 앱 세션이 연결되어 있지 않거나 해제되었습니다. 다시 연결한 뒤 문서를 여세요.",
        diagnostics,
        hosted
          ? [{ kind: "host_reconnect", label: "호스트 연결 다시 확인", primary: true }, { kind: "reload_page", label: "화면 새로고침" }]
          : [{ kind: "connect", label: "다시 연결 (/connect)", href: "/connect", primary: true }, { kind: "reload_page", label: "화면 새로고침" }],
        hosted,
      );
    }
    if (code === "NATIVE_DAEMON_UNAVAILABLE") {
      return buildResult(
        "service_recovering",
        "warning",
        true,
        false,
        "로컬 서비스에 연결할 수 없습니다",
        "로컬 Haeryong 데몬에 연결하지 못했습니다. 데몬 실행 상태를 확인한 뒤 다시 시도하세요.",
        diagnostics,
        [
          { kind: "reopen_session", label: "다시 시도", primary: true },
          { kind: "reload_page", label: "화면 새로고침" },
          ...(draft ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }] : []),
        ],
        hosted,
      );
    }
    return buildResult(
      code === "NETWORK_ERROR" ? "network_error" : "unknown_error",
      "warning",
      true,
      false,
      code === "NETWORK_ERROR" ? "네트워크 또는 전송 오류" : "로컬 전송 오류",
      "로컬 전송 경계에서 요청을 완료하지 못했습니다. 진단 정보를 확인한 뒤 다시 시도하세요.",
      diagnostics,
      [
        { kind: "reopen_session", label: "다시 시도", primary: true },
        { kind: "reload_page", label: "화면 새로고침" },
        ...(draft ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }] : []),
      ],
      hosted,
    );
  }

  // 3. Network / transport drop without an observed HTTP status (never fabricates HTTP status or request_id).
  if (
    error instanceof NetworkError ||
    error instanceof UncertainResponseError ||
    (error instanceof ApiError && (!Number.isInteger(error.status) || error.status < 100 || error.status > 599 || error.code === "NETWORK_ERROR"))
  ) {
    const code = error instanceof UncertainResponseError
      ? "UNCERTAIN_RESPONSE"
      : error instanceof ApiError
        ? sanitizeDiagnosticCode(error.code, activeToken) ?? "NETWORK_ERROR"
        : "NETWORK_ERROR";
    const reason = error instanceof ApiError ? sanitizeDiagnosticReason(error.details.reason, activeToken) : null;
    const requestId = error instanceof ApiError ? sanitizeRequestId(error.requestId, activeToken) : null;
    const diagnostics: DiagnosticFields = {
      operation,
      httpStatus: null,
      code,
      reason,
      requestId,
      retryable: true,
    };
    const actions: RecoveryActionSpec[] = [
      { kind: "reopen_session", label: "다시 시도", primary: true },
      { kind: "reload_page", label: "화면 새로고침" },
      ...(draft ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }] : []),
    ];
    return buildResult(
      "network_error",
      "warning",
      true,
      false,
      "네트워크 또는 전송 오류",
      "서버 응답을 받지 못했습니다. 네트워크 연결 상태와 Haeryong 서비스 실행 여부를 확인한 뒤 다시 시도하세요.",
      diagnostics,
      actions,
      hosted,
    );
  }

  // 4. Structured or non-JSON HTTP ApiError with actual observed HTTP status (100..599).
  if (error instanceof ApiError) {
    const httpStatus = error.status;
    const code = sanitizeDiagnosticCode(error.code, activeToken);
    const reason = sanitizeDiagnosticReason(error.details.reason, activeToken);
    const requestId = sanitizeRequestId(error.requestId, activeToken);
    const lifecycle = sanitizeLifecycle(error.details.lifecycle) ?? sanitizeLifecycle(context.lifecycle);
    const diagnostics: DiagnosticFields = {
      operation,
      httpStatus,
      code,
      reason,
      requestId,
      retryable: error.retryable,
    };

    // 4a. Non-JSON proxy/transport 404/410 (TRANSPORT_ERROR / UNCERTAIN_RESPONSE):
    // never over-claim that the document or render session was deleted!
    if ((httpStatus === 404 || httpStatus === 410) && (code === "TRANSPORT_ERROR" || code === "UNCERTAIN_RESPONSE")) {
      const actions: RecoveryActionSpec[] = [
        { kind: "reopen_session", label: "다시 시도", primary: true },
        { kind: "reload_page", label: "화면 새로고침" },
        ...(draft ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }] : []),
      ];
      return buildResult(
        "network_error",
        "warning",
        true,
        false,
        "프록시 또는 전송 응답 오류",
        "Haeryong의 구조화된 API 응답이 아닌 비JSON 프록시·전송 응답을 받았습니다. 문서 삭제 여부가 확인되지 않았으므로 프록시 경로와 연결 상태를 확인한 뒤 다시 시도하세요.",
        diagnostics,
        actions,
        hosted,
      );
    }

    // 4b. HTTP 401: Auth required / Session expired / Session revoked.
    if (httpStatus === 401) {
      const title = code === "SESSION_EXPIRED"
        ? "세션이 만료되었습니다"
        : code === "SESSION_REVOKED"
          ? "기기 연결이 해제되었습니다"
          : "세션 인증이 필요합니다";
      const guidance = hosted
        ? "호스트 인증 세션이 만료되었거나 확인되지 않습니다. 아래 진단 정보를 확인한 뒤 호스트 연결을 다시 확인하거나 화면을 새로고침하세요."
        : "현재 기기 세션 인증이 유효하지 않거나 만료되었습니다. 아래 진단 정보를 확인한 뒤 연결 화면(/connect)에서 다시 인증하세요.";
      const actions: RecoveryActionSpec[] = hosted
        ? [
          { kind: "host_reconnect", label: "호스트 연결 다시 확인", primary: true },
          { kind: "reload_page", label: "화면 새로고침" },
          ...(draft ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }] : []),
        ]
        : [
          { kind: "connect", label: "다시 연결 (/connect)", href: "/connect", primary: true },
          { kind: "reload_page", label: "화면 새로고침" },
          ...(draft ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }] : []),
        ];
      return buildResult("auth_required", "danger", true, true, title, guidance, diagnostics, actions, hosted);
    }

    // 4c. HTTP 403: Origin rejected / Forbidden / Remote-prohibited Gul action.
    if (httpStatus === 403) {
      const isOriginError = code === "ORIGIN_REJECTED" || (reason !== null && ORIGIN_REASONS.has(reason));
      if (hosted) {
        let title = "호스트 접근 또는 출처(Origin)가 거부되었습니다";
        let guidance = "현재 호스트 접근 정책 또는 원격 권한 경계에서 이 요청이 거부되었습니다. 호스트 연결 상태를 다시 확인하거나 서재로 이동하세요.";
        if (isOriginError) {
          title = "호스트 출처(Origin) 경계에서 거부되었습니다";
          guidance = "현재 호스트 출처가 등록된 셸 출처 정책과 일치하지 않습니다. 호스트 셸 등록과 로컬·원격 경계를 확인한 뒤 다시 연결하세요.";
        } else if (reason === "render_principal_ended") {
          title = "호스트 뷰어 세션이 종료되었습니다";
          guidance = "호스트 인증 경계가 종료되어 기존 뷰어 전달이 중단되었습니다. 호스트 연결을 다시 확인하세요.";
        } else if (draft) {
          title = "호스트 접근 경계에서 초안이 거부되었습니다";
          guidance = "원격 호스트 경계 또는 현재 권한 범위에서는 이 초안 미리보기가 허용되지 않습니다. 로컬 호스트에서 확인하거나 호스트 연결을 다시 확인하세요.";
        }
        const actions: RecoveryActionSpec[] = [
          { kind: "host_reconnect", label: "호스트 연결 다시 확인", primary: true },
          ...(draft
            ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }]
            : [{ kind: "open_library" as const, label: "서재 열기", href: "/library" }]),
        ];
        return buildResult("origin_or_access_denied", "danger", true, true, title, guidance, diagnostics, actions, hosted);
      }

      const title = isOriginError ? "접근 출처(Origin)가 거부되었습니다" : "접근 권한이 거부되었습니다";
      const guidance = isOriginError
        ? "요청의 Host 또는 Origin이 허용된 접속 주소나 Tailscale 원격 설정과 일치하지 않습니다. 설정과 `haeryong doctor`로 포트·원격 주소(`external_base_url`) 및 `tailscale serve` 상태를 확인하세요."
        : "현재 세션 또는 권한 범위에서 이 문서·작업에 접근할 수 없습니다. 설정과 연결 권한을 확인하세요.";
      const actions: RecoveryActionSpec[] = [
        { kind: "open_settings", label: "설정 확인", href: "/settings", primary: true },
        { kind: "reload_page", label: "화면 새로고침" },
        ...(draft
          ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }]
          : [{ kind: "open_library" as const, label: "서재 열기", href: "/library" }]),
      ];
      return buildResult("origin_or_access_denied", "danger", true, true, title, guidance, diagnostics, actions, hosted);
    }

    // 4d. HTTP 404 vs 410: strictly distinguish unknown/expired render session from deleted/trashed document.
    if (httpStatus === 404) {
      const explicitDeletedDoc =
        (reason !== null && DELETED_DOC_REASONS.has(reason)) ||
        lifecycle === "trash" ||
        lifecycle === "purged";
      const isUnknownRenderSession =
        code === "RENDER_SESSION_NOT_FOUND" ||
        reason === "render_session_not_found" ||
        (operation !== null && SESSION_CONTROL_OPERATIONS.has(operation) && !explicitDeletedDoc);

      if (isUnknownRenderSession) {
        const actions: RecoveryActionSpec[] = [
          { kind: "reopen_session", label: "새 세션으로 다시 열기", primary: true },
          { kind: "reload_page", label: "화면 새로고침" },
          ...(draft ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }] : []),
        ];
        return buildResult(
          "render_session_expired",
          "warning",
          true,
          false,
          "뷰어 세션이 만료되었거나 찾을 수 없습니다",
          "문서가 삭제된 것이 아니라 현재 뷰어 전달 세션이 만료되었거나 서버 재시작으로 종료되었습니다. 새 세션으로 다시 열 수 있습니다.",
          diagnostics,
          actions,
          hosted,
        );
      }

      if (operation === "reader_bootstrap" && !explicitDeletedDoc) {
        return buildResult(
          "unknown_error",
          "warning",
          true,
          false,
          "요청한 페이지를 찾을 수 없습니다",
          "선택한 페이지 경로가 이 버전에 없거나 열 수 없습니다. 파일 목록에서 다른 페이지를 선택하거나 다시 불러오세요.",
          diagnostics,
          [
            { kind: "retry", label: "다시 불러오기", primary: true },
            { kind: "open_library", label: "서재 열기", href: "/library" },
          ],
          hosted,
        );
      }

      // Deleted / trashed / inaccessible document, version, or draft.
      const title = draft ? "이 초안을 더 이상 표시할 수 없습니다." : "이 문서를 더 이상 표시할 수 없습니다.";
      const guidance = draft
        ? "초안 또는 후보 리비전이 삭제되었거나 접근할 수 없어 미리보기를 닫았습니다."
        : "문서 또는 버전이 휴지통으로 이동되었거나 삭제되어 페이지를 닫았습니다. 휴지통에서 복원하거나 서재에서 확인하세요.";
      const actions: RecoveryActionSpec[] = draft
        ? [
          { kind: "close_preview", label: "미리보기 닫기", primary: true },
          { kind: "open_library", label: "서재 열기", href: "/library" },
        ]
        : [
          { kind: "open_trash", label: "휴지통 열기", href: "/trash", primary: true },
          { kind: "open_library", label: "서재 열기", href: "/library" },
        ];
      return buildResult("document_unavailable", "danger", true, true, title, guidance, diagnostics, actions, hosted);
    }

    if (httpStatus === 410) {
      const title = draft ? "이 초안을 더 이상 표시할 수 없습니다." : "이 문서를 더 이상 표시할 수 없습니다.";
      const guidance = draft
        ? "초안 또는 대상 버전이 영구 삭제(410)되어 미리보기를 닫았습니다."
        : "문서 또는 버전이 영구 삭제(410)되어 페이지를 닫았습니다. 휴지통과 서재에서 상태를 확인하세요.";
      const actions: RecoveryActionSpec[] = draft
        ? [
          { kind: "close_preview", label: "미리보기 닫기", primary: true },
          { kind: "open_library", label: "서재 열기", href: "/library" },
        ]
        : [
          { kind: "open_trash", label: "휴지통 열기", href: "/trash", primary: true },
          { kind: "open_library", label: "서재 열기", href: "/library" },
        ];
      return buildResult("document_unavailable", "danger", true, true, title, guidance, diagnostics, actions, hosted);
    }

    // 4e. HTTP 409: strictly distinguish all sub-cases without over-claiming when details are stripped.
    if (httpStatus === 409) {
      // Sub-case 1: Idempotency key conflict.
      if (code === "OPERATION_CONFLICT" || reason === "operation_conflict") {
        const actions: RecoveryActionSpec[] = [
          { kind: "retry_fresh_key", label: "새 키로 다시 시도", primary: true },
          { kind: "reload_page", label: "화면 새로고침" },
          ...(draft ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }] : []),
        ];
        return buildResult(
          "operation_conflict",
          "warning",
          true,
          false,
          "요청 식별자(Idempotency-Key) 충돌",
          "동일한 요청 키로 다른 요청이 이미 처리되어 충돌이 발생했습니다. 기존 키를 폐기하고 새 키로 다시 시도하세요.",
          diagnostics,
          actions,
          hosted,
        );
      }

      // Sub-case 2: Operation reconciliation required.
      if (code === "OPERATION_RECONCILIATION_REQUIRED" || reason === "operation_reconciliation_required") {
        const actions: RecoveryActionSpec[] = [
          { kind: "reconcile_operation", label: "기존 작업 결과 확인 후 다시 열기", primary: true },
          { kind: "reload_page", label: "화면 새로고침" },
          ...(draft ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }] : []),
        ];
        return buildResult(
          "reconciliation_required",
          "warning",
          true,
          false,
          "이전 요청 결과 확인(조정) 필요",
          "이전 요청의 서버 처리 결과를 먼저 조회해야 합니다. 새 요청을 바로 보내지 말고 기존 작업 결과를 확인한 뒤 다시 여세요.",
          diagnostics,
          actions,
          hosted,
        );
      }

      // Sub-case 3: Closed or stale render session (recoverable via clean reopen).
      if (reason === "render_session_closed" || reason === "render_session_stale") {
        const title = reason === "render_session_closed"
          ? "뷰어 세션이 종료되었습니다"
          : "뷰어 세션이 만료·변경되었습니다";
        const actions: RecoveryActionSpec[] = [
          { kind: "reopen_session", label: "새 세션으로 다시 열기", primary: true },
          { kind: "reload_page", label: "화면 새로고침" },
          ...(draft ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }] : []),
        ];
        return buildResult(
          "render_session_stale",
          "warning",
          true,
          false,
          title,
          "기존 뷰어 전달 세션이 종료되었거나 서버 세대가 변경되어 갱신할 수 없습니다. 새 세션으로 다시 열 수 있습니다.",
          diagnostics,
          actions,
          hosted,
        );
      }

      // Sub-case 4: Confirmed lifecycle revocation (document trashed / purged / delivery_denied).
      // Archived documents remain readable in Haeryong, so lifecycle === "archived" without
      // an explicit server reason NEVER proves a detail-stripped 409 INVALID_TRANSITION revoked access.
      const confirmedLifecycleConflict =
        code === "DELIVERY_DENIED" ||
        (reason !== null && LIFECYCLE_CONFLICT_REASONS.has(reason)) ||
        lifecycle === "trash" ||
        lifecycle === "purged";
      if (confirmedLifecycleConflict) {
        const title = draft ? "이 초안을 더 이상 표시할 수 없습니다." : "이 문서를 더 이상 표시할 수 없습니다.";
        const guidance = draft
          ? "초안 상태가 변경되어(발행·거부 또는 교체됨) 기존 미리보기를 닫았습니다."
          : "문서 수명주기 상태 또는 접근 권한이 변경되어 기존 페이지를 닫았습니다. 휴지통 또는 서재에서 상태를 확인하세요.";
        const actions: RecoveryActionSpec[] = draft
          ? [
            { kind: "close_preview", label: "미리보기 닫기", primary: true },
            { kind: "open_library", label: "서재 열기", href: "/library" },
          ]
          : [
            { kind: "open_trash", label: "휴지통 열기", href: "/trash", primary: true },
            { kind: "open_library", label: "서재 열기", href: "/library" },
          ];
        return buildResult("document_unavailable", "danger", true, true, title, guidance, diagnostics, actions, hosted);
      }

      // Sub-case 5 (F9): Detail-stripped 409 (e.g. Gul remote projection ceiling or readable archived doc)
      // with no confirmed lifecycle/deletion proof -> honest conflict recovery without closing live iframe
      // or falsely claiming document deletion.
      const actions: RecoveryActionSpec[] = [
        { kind: "reopen_session", label: "새 세션으로 다시 열기", primary: true },
        { kind: "reload_page", label: "화면 새로고침" },
        ...(draft
          ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }]
          : [{ kind: "open_library" as const, label: "서재 열기", href: "/library" }]),
      ];
      return buildResult(
        "render_session_stale",
        "warning",
        false,
        false,
        "요청 상태 충돌이 발생했습니다",
        "현재 세션 또는 문서 상태와 요청이 충돌했습니다(상세 사유 미제공). 새 세션으로 다시 열거나 화면을 새로고침하여 최신 상태를 확인하세요.",
        diagnostics,
        actions,
        hosted,
      );
    }

    // 4f. HTTP 503: FEATURE_NOT_READY vs retryable SERVICE_RECOVERING vs non-retryable unavailable (F9).
    if (httpStatus === 503) {
      const isFeatureNotReady = code === "FEATURE_NOT_READY" || (reason !== null && FEATURE_NOT_READY_REASONS.has(reason));
      if (isFeatureNotReady) {
        const guidance = reason === "renderer_remote_ingress"
          ? "이 원격 접속 경로에서는 렌더러 기능이 비활성화되어 있거나 준비되지 않았습니다." + (hosted ? " 호스트 설정을 확인하세요." : " 설정에서 원격 접속 및 렌더러 구성을 확인하세요.")
          : reason === "ai_disabled"
            ? "AI 기능이 꺼져 있어 이 요청을 수행할 수 없습니다." + (hosted ? "" : " 설정에서 AI 기능 상태를 확인하세요.")
            : "현재 서버 설정에서 이 기능이 비활성화되어 있거나 준비되지 않았습니다." + (hosted ? " 호스트 설정을 확인하세요." : " 설정에서 기능 상태를 확인하세요.");
        const actions: RecoveryActionSpec[] = [
          ...(!hosted ? [{ kind: "open_settings" as const, label: "설정 열기", href: "/settings", primary: true }] : []),
          { kind: "reopen_session", label: "다시 확인", primary: hosted },
          ...(draft ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }] : []),
        ];
        return buildResult(
          "feature_not_ready",
          "warning",
          true,
          false,
          "기능이 비활성화되었거나 준비되지 않았습니다",
          guidance,
          diagnostics,
          actions,
          hosted,
        );
      }

      if (!error.retryable) {
        const actions: RecoveryActionSpec[] = [
          ...(!hosted ? [{ kind: "open_settings" as const, label: "설정 확인", href: "/settings", primary: true }] : []),
          { kind: "reload_page", label: "화면 새로고침", primary: hosted },
          { kind: "reopen_session", label: "다시 확인" },
          ...(draft ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }] : []),
        ];
        return buildResult(
          "service_recovering",
          "danger",
          true,
          false,
          "서비스 또는 렌더러를 사용할 수 없습니다",
          "서버가 자동 복구 불가(non-retryable) 상태를 보고했습니다. 호스트 로그와 `haeryong doctor`로 구성 및 렌더러 상태를 점검하세요.",
          diagnostics,
          actions,
          hosted,
        );
      }

      const actions: RecoveryActionSpec[] = [
        { kind: "reopen_session", label: "다시 시도", primary: true },
        { kind: "reload_page", label: "화면 새로고침" },
        ...(!hosted ? [{ kind: "open_settings" as const, label: "설정 확인", href: "/settings" }] : []),
        ...(draft ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }] : []),
      ];
      return buildResult(
        "service_recovering",
        "warning",
        true,
        false,
        "서비스가 일시적으로 복구 중입니다",
        "서비스가 재시작·복구 중이거나 일시적으로 요청을 처리할 수 없습니다. 잠시 후 다시 시도하세요.",
        diagnostics,
        actions,
        hosted,
      );
    }

    // 4g. Other HTTP 5xx / 4xx responses (including non-JSON proxy 500/502/504 with TRANSPORT_ERROR).
    const isServerError = httpStatus >= 500;
    const actions: RecoveryActionSpec[] = [
      { kind: "reopen_session", label: "다시 시도", primary: true },
      { kind: "reload_page", label: "화면 새로고침" },
      ...(draft ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }] : []),
    ];
    return buildResult(
      isServerError ? "service_recovering" : "unknown_error",
      "warning",
      true,
      false,
      isServerError ? "서버 또는 프록시 응답 오류" : "요청을 처리하지 못했습니다",
      isServerError
        ? "서버 또는 프록시에서 오류 응답을 반환했습니다. 아래 진단 정보와 호스트 로그를 확인한 뒤 다시 시도하세요."
        : "서버가 요청을 거부했습니다. 아래 진단 정보를 확인한 뒤 다시 시도하세요.",
      diagnostics,
      actions,
      hosted,
    );
  }

  // 5. Non-API local Error or unknown failure (never fabricates HTTP status or request_id).
  const diagnostics: DiagnosticFields = {
    operation,
    httpStatus: null,
    code: null,
    reason: null,
    requestId: null,
    retryable: true,
  };
  const actions: RecoveryActionSpec[] = [
    { kind: "reopen_session", label: "다시 시도", primary: true },
    { kind: "reload_page", label: "화면 새로고침" },
    ...(draft ? [{ kind: "close_preview" as const, label: "미리보기 닫기" }] : []),
  ];
  return buildResult(
    "unknown_error",
    "warning",
    true,
    false,
    "페이지를 표시하지 못했습니다",
    "요청 처리 중 예기치 않은 오류가 발생했습니다. 다시 시도하거나 화면을 새로고침하세요.",
    diagnostics,
    actions,
    hosted,
  );
}

/**
 * Tracks iframe load events against viewer.loaded generations so page-2+ in-iframe
 * navigations that fail to run loader.js (no new viewer.loaded announcement) are
 * detected immediately on the iframe's native load event and re-arm the handshake timer.
 */
export interface FrameLoadTracker {
  reset(): void;
  onAnnouncement(generation: number, documentLoaded?: boolean): void;
  /** Marks a re-armed generation after an unannounced frame load so a delayed announcement consumes that load. */
  onReArm(generation: number): void;
  /** Returns true when a subsequent iframe load occurred without a new viewer.loaded announcement. */
  onFrameLoad(currentGeneration: number): boolean;
}

export function createFrameLoadTracker(): FrameLoadTracker {
  let loadedGeneration = -1;
  let pendingLoad = false;
  return {
    reset() {
      loadedGeneration = -1;
      pendingLoad = false;
    },
    onAnnouncement(generation: number, documentLoaded = false) {
      if (documentLoaded || pendingLoad) {
        loadedGeneration = generation;
        pendingLoad = false;
      }
    },
    onReArm(generation: number) {
      loadedGeneration = generation;
      pendingLoad = true;
    },
    onFrameLoad(currentGeneration: number): boolean {
      if (loadedGeneration === currentGeneration) {
        pendingLoad = true;
        return true;
      }
      loadedGeneration = currentGeneration;
      pendingLoad = currentGeneration === 0;
      return false;
    },
  };
}
