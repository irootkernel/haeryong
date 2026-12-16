import type { HaeryongClient, OperationView, RenderSessionView, DraftView } from "../client/types.ts";
import { ApiError, HostMountClosedError } from "../client/types.ts";
import { classifyDeliveryError, type DeliveryErrorContext, type DeliveryOperation } from "./delivery-errors.ts";

/**
 * Composite refusal check backed by classifyDeliveryError: returns true ONLY when
 * the error requires closing the live iframe and revoking the protected Reader
 * (e.g., 401 auth loss, 403 access/origin denial, 404/410 deleted/trashed document,
 * or 409 lifecycle conflict) — NOT for recoverable 404 unknown render sessions,
 * 409 operation/reconciliation/stale-session errors, 503s, or transport/handshake failures.
 */
export const renderDeliveryRefused = (error: unknown, context: DeliveryErrorContext = {}): boolean =>
  classifyDeliveryError(error, context).revokeProtectedReader;

function tagOperation(error: unknown, operation: DeliveryOperation): unknown {
  if (error instanceof ApiError && error.operation === null) {
    return new ApiError(error.status, error.code, error.retryable, error.retryAfter, error.details, {
      requestId: error.requestId,
      operation,
      statusObserved: error.statusObserved,
    });
  }
  return error;
}

type SessionClient = Pick<HaeryongClient, "renderSessionOpen" | "renderSessionRenew" | "renderSessionClose"> & Partial<Pick<HaeryongClient, "operation">>;
type SessionStorage = Pick<Storage, "getItem" | "setItem" | "removeItem">;
interface Actor { client: SessionClient; guard(): void; closed?(status:RetirementCloseStatus):void; scope: "reader" | "draft" }
export interface RetirementNotice { message: string }
export type RetirementCloseStatus = "not-dispatched" | "in-flight" | "unconfirmed-failure" | "confirmed-closed" | "observed-unavailable";
interface Opening {
  active: boolean;
  dispatched: boolean;
  failed: boolean;
  ready: boolean;
  key: string | null;
  view: RenderSessionView | null;
  promise: Promise<RenderSessionView> | null;
  timer: ReturnType<typeof setTimeout> | null;
  abortWait: (() => void) | null;
  retirement: Retirement | null;
  validation: Promise<void> | null;
}
function unavailable(error: unknown): boolean {
  if (!(error instanceof ApiError)) return false;
  if (error.code === "TRANSPORT_ERROR" || error.code === "UNCERTAIN_RESPONSE") return false;
  if (error.status === 404 || error.status === 410) return true;
  return error.status === 409 && ["render_session_closed", "render_session_stale"].includes(String(error.details?.reason));
}
const TERMINAL_DOC_REASONS = new Set([
  "document_not_found",
  "version_not_found",
  "document_trashed",
  "document_purged",
  "target_no_longer_visible",
  "target_gone",
]);
function isTerminalDocumentRevocation(error: unknown): boolean {
  if (!(error instanceof ApiError)) return false;
  if (error.code === "TRANSPORT_ERROR" || error.code === "UNCERTAIN_RESPONSE") return false;
  const reason = typeof error.details?.reason === "string" ? error.details.reason : "";
  const lifecycle = typeof error.details?.lifecycle === "string" ? error.details.lifecycle : "";
  if (error.status === 410) return true;
  if (error.status === 404 && (TERMINAL_DOC_REASONS.has(reason) || lifecycle === "trash" || lifecycle === "purged")) return true;
  if (error.status === 409 && (reason === "delivery_denied" || reason === "target_no_longer_visible" || lifecycle === "trash" || lifecycle === "purged")) return true;
  return false;
}
function isRecoverableStaleSession(error: unknown): boolean {
  if (!(error instanceof ApiError)) return false;
  if (error.code === "TRANSPORT_ERROR" || error.code === "UNCERTAIN_RESPONSE") return false;
  if (isTerminalDocumentRevocation(error)) return false;
  if (error.status === 404) return true;
  return error.status === 409 && ["render_session_closed", "render_session_stale"].includes(String(error.details?.reason));
}
function isConfirmedLookupFailure(error: unknown): boolean {
  return error instanceof ApiError
    && error.status !== 404
    && error.status !== 503
    && error.code !== "TRANSPORT_ERROR"
    && error.code !== "UNCERTAIN_RESPONSE";
}
function confirmedSessionAbsent(error: unknown): boolean {
  return error instanceof ApiError
    && (error.status === 404 || error.status === 410)
    && error.code !== "TRANSPORT_ERROR"
    && error.code !== "UNCERTAIN_RESPONSE";
}
function isReconciliationRequired(error: unknown): boolean {
  return error instanceof ApiError && error.status === 409 && error.code === "OPERATION_RECONCILIATION_REQUIRED";
}
function isConfirmedOpenNonAcceptance(error: unknown): boolean {
  return error instanceof ApiError && error.code !== "TRANSPORT_ERROR" && error.code !== "UNCERTAIN_RESPONSE" && !isReconciliationRequired(error);
}
function extractReceiptSession(op: OperationView): { version_id?: string; session_id?: string; content_base_url?: string } | null {
  const meta = op.result_metadata;
  if (!meta || typeof meta !== "object" || Array.isArray(meta)) return null;
  const record = meta as Record<string, unknown>;
  if (typeof record.session_id !== "string" || !record.session_id) return null;
  return {
    version_id: typeof record.version_id === "string" ? record.version_id : undefined,
    session_id: record.session_id,
    content_base_url: typeof record.content_base_url === "string" ? record.content_base_url : undefined,
  };
}

// A record owns captured work, including an Open reply that has not arrived
// yet. A waiting lease owns no work and never replaces this barrier.
const retirements = new Map<string, Retirement>();
// Tracks an unresolved Idempotency-Key awaiting GET /api/v1/operations/{K}
// reconciliation (or a discovered token-less session awaiting Close after a
// transient Close failure) so retry resumes without a redundant POST Open(K).
interface PendingReconciliation {
  key: string;
  error: unknown;
  recoveredSession?: { versionId: string; sessionId: string };
}
const pendingReconciliations = new Map<string, PendingReconciliation>();
class Retirement {
  readonly work: Opening;
  readonly predecessor: Retirement | null;
  readonly key: string;
  readonly storage: SessionStorage;
  readonly #waitForWork: boolean;
  actor: Actor;
  kRetired = false;
  closeStatus: RetirementCloseStatus = "not-dispatched";
  cancelled = false;
  released = false;
  #attempt: Promise<void> | null = null;

  constructor(work: Opening, key: string, storage: SessionStorage, actor: Actor, waitForWork = true) {
    this.work = work; this.key = key; this.storage = storage; this.actor = actor;
    this.#waitForWork = waitForWork;
    this.predecessor = retirements.get(key) ?? null;
    retirements.set(key, this);
  }
  #release(): void {
    this.released = true;
    if (retirements.get(this.key) === this) retirements.delete(this.key);
  }
  reacquire(work: Opening): boolean {
    if (this.work !== work || this.kRetired || this.closeStatus !== "not-dispatched" || this.predecessor || this.released) return false;
    this.cancelled = true;
    this.#release();
    return true;
  }
  wait(actor: Actor): Promise<void> {
    actor.guard();
    let previousAuthorityValid = true;
    try { this.actor.guard(); } catch { previousAuthorityValid = false; }
    this.actor = actor;
    // With K durably retired, a fresh K/S cannot be reached by an old Close.
    // Replacing invalid authority may release the barrier without claiming
    // that the old in-flight RPC was cancelled or acknowledged.
    if (!previousAuthorityValid && this.kRetired) {
      this.#release();
      void this.settle().catch(() => { /* Captured S falls back to lease expiry. */ });
      return Promise.resolve();
    }
    return this.settle();
  }
  settle(): Promise<void> {
    if (this.cancelled || this.released && ["confirmed-closed", "observed-unavailable"].includes(this.closeStatus)) return Promise.resolve();
    if (!this.#attempt) {
      // A synchronous StrictMode cleanup/setup gets its reversible window.
      const attempt = Promise.resolve().then(() => this.#run());
      this.#attempt = attempt;
      void attempt.finally(() => { if (this.#attempt === attempt) this.#attempt = null; }).catch(() => undefined);
    }
    return this.#attempt;
  }
  async #run(): Promise<void> {
    if (this.predecessor && !this.predecessor.released) await this.predecessor.wait(this.actor);
    if (this.#waitForWork) {
      try { await this.work.promise; } catch { /* A failed first Renew can still leave known S. */ }
    }
    if (this.cancelled) return;
    const view = this.work.view;
    if (!view) { this.#release(); return; } // Unknown Open: retain K, send no Close.
    // For a token-less F1 replayed session (content_base_url absent), retain
    // the stored Idempotency-Key across failed Close attempts until Close
    // succeeds or the server confirms session unavailability (404/410).
    const tokenlessReplay = typeof view.content_base_url !== "string" || view.content_base_url.length === 0;
    if (!tokenlessReplay && !this.kRetired) {
      const stored = this.storage.getItem(this.key);
      if (stored !== null) {
        if (stored !== this.work.key) throw new Error("다른 페이지 열기 기록이 남아 있어 이전 연결을 정리하지 못했습니다.");
        this.storage.removeItem(this.key);
        if (this.storage.getItem(this.key) !== null) throw new Error("이전 페이지 열기 기록을 지우지 못했습니다.");
      }
      this.kRetired = true;
    }
    try {
      this.actor.guard();
      this.closeStatus = "in-flight";
      await this.actor.client.renderSessionClose(view.version_id, view.session_id);
      this.closeStatus = "confirmed-closed";
    } catch (error) {
      // A destroyed standalone mount cannot send Close. Its server lease
      // expires independently, so release the captured local retirement.
      if (error instanceof HostMountClosedError) this.#release();
      const treatUnavailable = tokenlessReplay ? confirmedSessionAbsent(error) : unavailable(error);
      if (!treatUnavailable) { this.closeStatus = "unconfirmed-failure"; throw tagOperation(error, this.actor.scope === "draft" ? "draft_close" : "reader_close"); }
      this.closeStatus = "observed-unavailable";
    }
    if (tokenlessReplay && !this.kRetired) {
      const stored = this.storage.getItem(this.key);
      if (stored !== null && stored === this.work.key) {
        this.storage.removeItem(this.key);
      }
      this.kRetired = true;
    }
    this.actor.closed?.(this.closeStatus);
    this.#release();
  }
}

// Only uncertain Open K is durable. Handoff secrets and live generations stay
// in memory; the journal identity includes the complete owner/session.
export class RenderSessionLease {
  readonly #actor: Actor;
  readonly #version: string;
  readonly #storage: SessionStorage;
  readonly #key: string;
  readonly #failure: (error: unknown) => void;
  readonly #notice: (notice: RetirementNotice) => void;
  #work: Opening | null = null;
  constructor(options: {
    client: SessionClient; version: string; owner: string; context: string;
    storage: SessionStorage; guard(): void; failure(error: unknown): void;
    notice?(notice: RetirementNotice): void;
    closed?(status:RetirementCloseStatus):void;
    scope?: "reader" | "draft";
  }) {
    this.#actor = { client: options.client, guard: options.guard, closed: options.closed, scope: options.scope ?? "reader" };
    this.#version = options.version; this.#storage = options.storage;
    this.#key = "haeryong.reader.open.v1:" + JSON.stringify([options.owner, options.version, options.context]);
    this.#failure = options.failure; this.#notice = options.notice ?? (() => undefined);
  }
  #guard(work: Opening): void {
    if (!work.active || this.#work !== work) throw new Error("이전 읽기 화면의 요청입니다.");
    this.#actor.guard();
  }
  start(): Promise<RenderSessionView> {
    const previous = this.#work;
    if (previous?.active && previous.promise && !previous.failed) return previous.promise;
    try { this.#actor.guard(); } catch (error) { return Promise.reject(error); }
    if (previous?.retirement && !previous.failed && previous.retirement.reacquire(previous)) {
      previous.active = true; previous.retirement = null;
      if (previous.view && previous.ready) this.#schedule(previous, previous.view);
      return previous.promise!;
    }
    if (previous?.active) {
      previous.active = false;
      if (previous.view) previous.retirement ??= new Retirement(previous, this.#key, this.#storage, this.#actor);
    }
    const work: Opening = { active: true, dispatched: false, failed: false, ready: false, key: null, view: null, promise: null, timer: null, abortWait: null, retirement: null, validation: null };
    this.#work = work;
    work.promise = this.#open(work).catch((error) => { work.failed = true; throw error; });
    return work.promise;
  }
  async #open(work: Opening): Promise<RenderSessionView> {
    for (;;) {
      const retirement = retirements.get(this.#key);
      if (!retirement) break;
      this.#guard(work);
      this.#notice({ message: "이전 페이지 연결의 정리 결과를 확인하는 중입니다." });
      const aborted = new Promise<never>((_resolve, reject) => { work.abortWait = () => reject(new Error("이전 읽기 화면의 요청입니다.")); });
      try { await Promise.race([retirement.wait(this.#actor), aborted]); }
      finally { work.abortWait = null; }
      this.#guard(work);
    }
    for (;;) {
      this.#guard(work);
      let key = this.#storage.getItem(this.#key);
      if (key !== null && !/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(key)) throw new Error("페이지 열기 요청 기록을 확인하지 못했습니다.");
      key ??= crypto.randomUUID();
      this.#storage.setItem(this.#key, key);
      work.key = key; work.dispatched = true;

      // F8: When this exact key previously hit 409 OPERATION_RECONCILIATION_REQUIRED
      // (or a completed receipt's Close failed transiently), resume Close or
      // GET /api/v1/operations/{K} FIRST without sending a redundant POST Open(K).
      const pending = pendingReconciliations.get(this.#key);
      if (pending?.key === key) {
        if (pending.recoveredSession) {
          const { versionId: targetVersion, sessionId } = pending.recoveredSession;
          try {
            await this.#actor.client.renderSessionClose(targetVersion, sessionId);
          } catch (closeErr) {
            if (!confirmedSessionAbsent(closeErr)) throw tagOperation(closeErr, this.#actor.scope === "draft" ? "draft_close" : "reader_close");
          }
          pendingReconciliations.delete(this.#key);
          if (this.#storage.getItem(this.#key) === key) this.#storage.removeItem(this.#key);
          work.view = null;
          this.#guard(work);
          continue;
        }
        if (this.#actor.client.operation) {
          const outcome = await this.#reconcilePendingKey(work, key, pending.error, true);
          // Re-verify active & dispatch authority BEFORE dispatching Open or looping:
          // a lease stopped while awaiting Lookup(K) must NEVER send POST Open.
          this.#guard(work);
          if (outcome === "retry_fresh") continue;
          // outcome === "open_same_key" (404 confirmed no receipt exists): fall through to Open(key).
        }
      }

      let view: RenderSessionView;
      try {
        view = await this.#actor.client.renderSessionOpen(this.#version, key);
      } catch (rawError) {
        const error = tagOperation(rawError, this.#actor.scope === "draft" ? "draft_open" : "reader_open");
        if (!work.active) throw error;
        // Case 1: Confirmed server Open non-acceptance -> discard stored key
        // ONLY if it still matches this failed attempt.
        if (isConfirmedOpenNonAcceptance(error)) {
          pendingReconciliations.delete(this.#key);
          if (this.#storage.getItem(this.#key) === key) this.#storage.removeItem(this.#key);
          throw error;
        }
        // Cases 2 & 3: Transport disconnect / lost 201 / non-JSON proxy error
        // OR 409 OPERATION_RECONCILIATION_REQUIRED -> retain stored key and
        // query operation outcome when available; if an unreachable session
        // was committed without a raw token (F1), retire via Close -> discard
        // key -> fresh Open.
        if (isReconciliationRequired(error)) {
          pendingReconciliations.set(this.#key, { key, error });
        }
        if (this.#actor.client.operation) {
          const outcome = await this.#reconcilePendingKey(work, key, error, false);
          if (outcome === "retry_fresh") continue;
        }
        throw error;
      }
      pendingReconciliations.delete(this.#key);
      // Late replies update only captured work: retirement still needs its S.
      work.view = view;
      if (!work.active) return view;
      this.#guard(work);
      // F1 replay / Case 2 / Case 5: a same-key replay omits raw
      // content_base_url, and an expired session can never be reactivated.
      const hasCapability = typeof view.content_base_url === "string" && view.content_base_url.length > 0;
      const expiresAt = Date.parse(view.expires_at);
      let stale = !hasCapability || !Number.isFinite(expiresAt) || expiresAt <= Date.now();
      let terminalRevocation: unknown = null;
      if (!stale) {
        try { await this.#actor.client.renderSessionRenew(view.version_id, view.session_id); }
        catch (rawError) {
          const error = tagOperation(rawError, this.#actor.scope === "draft" ? "draft_renew" : "reader_renew");
          if (isTerminalDocumentRevocation(error)) terminalRevocation = error;
          else if (isRecoverableStaleSession(error)) stale = true;
          else throw error;
        }
      }
      if (!work.active) return view;
      this.#guard(work);
      if (terminalRevocation !== null) {
        // F3: Terminal document/version revocation (410 / deleted-doc 404 / lifecycle 409)
        // routes Close through the shared Retirement so a concurrent stop() awaits
        // the exact same single Close instead of sending a duplicate Close.
        // Preserve work.view whenever Close fails (e.g., 503) so a subsequent stop()
        // or successor lease still retries Close(S1) before any new Open(S2).
        work.retirement ??= new Retirement(work, this.#key, this.#storage, this.#actor, false);
        let closeSettled = false;
        try {
          await work.retirement.settle();
          closeSettled = true;
        } catch {
          /* Keep the original terminal revocation error primary; preserve work.view for stop() retry. */
        }
        if (closeSettled) {
          if (this.#storage.getItem(this.#key) === key) this.#storage.removeItem(this.#key);
          work.view = null;
        }
        throw terminalRevocation;
      }
      if (stale) {
        try { await this.#actor.client.renderSessionClose(view.version_id, view.session_id); }
        catch (error) {
          const treatUnavailable = !hasCapability ? confirmedSessionAbsent(error) : unavailable(error);
          if (!treatUnavailable) throw tagOperation(error, this.#actor.scope === "draft" ? "draft_close" : "reader_close");
        }
        this.#guard(work);
        if (this.#storage.getItem(this.#key) !== key) throw new Error("페이지 열기 요청 기록이 변경되었습니다.");
        this.#storage.removeItem(this.#key);
        if (this.#storage.getItem(this.#key) !== null) throw new Error("페이지 열기 요청 기록을 지우지 못했습니다.");
        work.view = null;
        continue;
      }
      if (this.#storage.getItem(this.#key) !== key) throw new Error("페이지 열기 요청 기록이 변경되었습니다.");
      this.#storage.removeItem(this.#key);
      if (this.#storage.getItem(this.#key) !== null) throw new Error("페이지 열기 요청 기록을 지우지 못했습니다.");
      work.ready = true;
      this.#schedule(work, view);
      return view;
    }
  }
  async #reconcilePendingKey(
    work: Opening,
    key: string,
    originalError: unknown,
    resuming: boolean,
  ): Promise<"retry_fresh" | "open_same_key"> {
    let op: OperationView;
    try {
      this.#guard(work);
      op = await this.#actor.client.operation!(key);
    } catch (rawLookupError) {
      const lookupError = tagOperation(rawLookupError, "operation_lookup");
      // F8: If Lookup confirms the session is already closed/stale (409 render_session_closed/stale),
      // clear pendingReconciliations and retire K so the next retry never loops Lookup(K) forever.
      if (
        lookupError instanceof ApiError &&
        lookupError.status === 409 &&
        (lookupError.details?.reason === "render_session_closed" || lookupError.details?.reason === "render_session_stale")
      ) {
        pendingReconciliations.delete(this.#key);
        if (this.#storage.getItem(this.#key) === key) this.#storage.removeItem(this.#key);
        throw lookupError;
      }
      // F8: Never mask a confirmed Lookup error (e.g. 401/403) behind an old 409.
      if (isConfirmedLookupFailure(lookupError)) {
        throw lookupError;
      }
      if (lookupError instanceof ApiError && lookupError.status === 404 && lookupError.code !== "TRANSPORT_ERROR" && lookupError.code !== "UNCERTAIN_RESPONSE") {
        if (resuming) {
          pendingReconciliations.delete(this.#key);
          this.#guard(work);
          return "open_same_key";
        }
      }
      throw resuming ? lookupError : originalError;
    }
    if (!work.active) throw originalError;
    this.#guard(work);
    if (op.state === "completed") {
      const recovered = extractReceiptSession(op);
      if (recovered?.session_id && !recovered.content_base_url) {
        const targetVersion = recovered.version_id || this.#version;
        // Retain discovered session_id across transient Close failures (e.g. 503) so
        // the next retry resumes Close without restarting POST Open(K).
        pendingReconciliations.set(this.#key, {
          key,
          error: originalError,
          recoveredSession: { versionId: targetVersion, sessionId: recovered.session_id },
        });
        try {
          await this.#actor.client.renderSessionClose(targetVersion, recovered.session_id);
        } catch (closeErr) {
          if (!confirmedSessionAbsent(closeErr)) throw tagOperation(closeErr, this.#actor.scope === "draft" ? "draft_close" : "reader_close");
        }
        pendingReconciliations.delete(this.#key);
        if (this.#storage.getItem(this.#key) === key) this.#storage.removeItem(this.#key);
        work.view = null;
        this.#guard(work);
        return "retry_fresh";
      }
      pendingReconciliations.delete(this.#key);
      if (resuming) {
        if (this.#storage.getItem(this.#key) === key) this.#storage.removeItem(this.#key);
        work.view = null;
        return "retry_fresh";
      }
    } else if (op.state === "failed") {
      pendingReconciliations.delete(this.#key);
      if (this.#storage.getItem(this.#key) === key) this.#storage.removeItem(this.#key);
      if (resuming || isReconciliationRequired(originalError)) return "retry_fresh";
    }
    throw originalError;
  }
  #schedule(work: Opening, view: RenderSessionView): void {
    if (work.timer !== null) clearTimeout(work.timer);
    if (!work.active || work.view !== view) return;
    const interval = Math.max(25, Math.min(60_000, (Date.parse(view.expires_at) - Date.now()) / 3));
    work.timer = setTimeout(() => {
      void this.revalidate().catch(() => { /* The captured delivery failure is reported once. */ });
    }, interval);
  }
  /** Check the EXISTING delivery after invalidation/reconnect, independently
   * of whether its document has already become readable again. Never Open. */
  revalidate(): Promise<void> {
    const work = this.#work, view = work?.view;
    if (!work?.active || !work.ready || !view) return Promise.resolve();
    if (work.validation) return work.validation;
    work.validation = (async () => {
      this.#guard(work);
      await this.#actor.client.renderSessionRenew(view.version_id, view.session_id);
      this.#guard(work);
      this.#schedule(work, view);
    })().catch((rawError) => {
      const error = tagOperation(rawError, this.#actor.scope === "draft" ? "draft_renew" : "reader_renew");
      if (work.active && this.#work === work) {
        work.ready = false; work.failed = true;
        if (work.timer !== null) { clearTimeout(work.timer); work.timer = null; }
        this.#failure(error);
      }
      throw error;
    }).finally(() => { work.validation = null; });
    return work.validation;
  }
  stop(): Promise<void> {
    const work = this.#work;
    if (!work) return Promise.resolve();
    work.active = false; work.abortWait?.();
    if (work.timer !== null) { clearTimeout(work.timer); work.timer = null; }
    if (!work.dispatched) return Promise.resolve();
    work.retirement ??= new Retirement(work, this.#key, this.#storage, this.#actor);
    return work.retirement.settle();
  }
}

/** Candidate channel identity remains opaque; only these captured draft routes control its lease. */
export function draftSessionClient(client:Pick<HaeryongClient,"draftRenderSessionCreate"|"draftRenderSessionRenew"|"draftRenderSessionClose">&Partial<Pick<HaeryongClient,"operation">>,draft:DraftView,page:string):SessionClient {
 const {draft_id:id,revision,etag}=draft;
 return {
  async renderSessionOpen(_channel,key){const session=await client.draftRenderSessionCreate(id,page,etag,key);if(session.draft_id!==id||session.revision!==revision||session.page_path!==page){await client.draftRenderSessionClose(id,session.session_id);throw new Error("다른 초안 후보의 연결을 적용하지 않았습니다.");}return session;},
  renderSessionRenew:(_channel,session)=>client.draftRenderSessionRenew(id,session),
  renderSessionClose:(_channel,session)=>client.draftRenderSessionClose(id,session),
  ...(client.operation ? { operation: (operationId: string) => client.operation!(operationId) } : {}),
 };
}
export function draftCandidateIdentity(draft:DraftView):string {return JSON.stringify([draft.draft_id,draft.revision,draft.payload_sha256,draft.metadata_sha256,draft.etag]);}
