import { sha256 } from "@noble/hashes/sha2.js";
import { ContextTransferHost, contextFailure } from "./context-transfer.ts";
import { hex } from "./snapshot.ts";

export interface PageBinding { document_id: string; version_id: string; page_path: string; render_instance_id: string }
export type DisplayContext = Record<string, unknown>;
export interface OpenTabTarget { page_path: string; page_query: string; page_fragment: string }
export interface ChannelOptions {
  frame: Window;
  /** Expected inbound MessageEvent.origin ("null" for opaque-sandbox iframes). */
  origin: string;
  /** Outbound postMessage targetOrigin ("*" for opaque null-origin iframes). */
  targetOrigin?: string;
  /** Trusted parent origin sent in host.connect for child-side verification. */
  parentOrigin?: string;
  /** Non-secret active render session identifier bound to this channel. */
  sessionId?: string;
  /** Active ephemeral capability token used to scrub/reject leaks in query/fragment. Passing null/"" fails closed. */
  capabilityToken?: string | null;
  /** Physical capability base URL (/r/{token}/ or /rd/{token}/). When non-empty and malformed, handshake fails closed. */
  contentBaseUrl?: string;
  /** Require a verified session_proof on viewer.loaded; fails closed if no valid capability token can be extracted. */
  requireSessionProof?: boolean;
  /** Optional session-scoped set of already-seen announcement IDs preserved across channel swaps. */
  seenAnnouncements?: Set<string>;
  page: Omit<PageBinding, "render_instance_id">;
  guard(): void;
  contexts?(binding: PageBinding, guard: () => void): ContextTransferHost;
  ready(payload: DisplayContext): void;
  display(type: "state.changed" | "region.selected" | "region.focused", payload: DisplayContext): void;
  error(code: string, message: string): void;
  position?(correlationId: string, snapshot: { scroll_x?: unknown; scroll_y?: unknown }): void;
  positionApplied?(correlationId: string, result: Record<string, unknown>): void;
  location?(report: Record<string, unknown>): void;
  openTab?(target: OpenTabTarget): void;
}
const object = (value: unknown): value is Record<string, unknown> => !!value && typeof value === "object" && Object.getPrototypeOf(value) === Object.prototype;
const uuid = (value: unknown): value is string => typeof value === "string" && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(value);
const CAPABILITY_PATH_SEGMENT = /(?:^|[/?&#=\s])rd?\/[0-9a-f]{32,}(?:[/?&#=\s]|$)/i;
const MAX_PARAM_DECODE_PASSES = 64;
const SESSION_PROOF_DOMAIN = "haeryong.viewer.session.v1:";

/** Derive a one-way session binding proof from the active capability token without exposing the raw token. */
export function computeSessionProof(capabilityToken: string): string {
  return hex(sha256(new TextEncoder().encode(SESSION_PROOF_DOMAIN + capabilityToken)));
}

/** Extract the raw ephemeral capability token from an exact /r/{token}/ or /rd/{token}/ URL/path. */
export function extractCapabilityToken(contentBaseUrl: string | undefined | null): string | null {
  if (!contentBaseUrl || typeof contentBaseUrl !== "string") return null;
  if (contentBaseUrl.includes("?") || contentBaseUrl.includes("#") || contentBaseUrl.includes("\\")) return null;
  if (contentBaseUrl.startsWith("/")) {
    if (contentBaseUrl.startsWith("//")) return null;
    const match = /^\/rd?\/([0-9a-zA-Z_-]+)\/$/.exec(contentBaseUrl);
    return match && match[1] ? match[1] : null;
  }
  const rawMatch = /^https?:\/\/[^/?#\\\s]+(\/rd?\/([0-9a-zA-Z_-]+)\/)$/.exec(contentBaseUrl);
  if (!rawMatch || !rawMatch[1] || !rawMatch[2]) return null;
  let parsed: URL;
  try {
    parsed = new URL(contentBaseUrl);
  } catch {
    return null;
  }
  if ((parsed.protocol !== "http:" && parsed.protocol !== "https:") || parsed.search || parsed.hash || parsed.pathname !== rawMatch[1]) {
    return null;
  }
  return rawMatch[2];
}

/** Detect an active capability token or /r(d)/<hex-token> path in raw or arbitrary nested percent-encoded strings (failing closed if decoding does not converge). */
export function containsCapabilityToken(value: string, activeToken?: string | null): boolean {
  if (!value) return false;
  const needle = activeToken ? activeToken.toLowerCase() : "";
  let current = value;
  for (let pass = 0; pass < MAX_PARAM_DECODE_PASSES; pass++) {
    const lower = current.toLowerCase();
    if (needle && lower.includes(needle)) return true;
    if (CAPABILITY_PATH_SEGMENT.test(current)) return true;
    let decoded: string;
    try {
      decoded = decodeURIComponent(current);
    } catch {
      // Also try decoding valid percent sequences individually when mixed with malformed '%' literals.
      decoded = current.replace(/%[0-9a-f]{2}/gi, (seq) => {
        try { return decodeURIComponent(seq); } catch { return seq; }
      });
    }
    if (decoded === current) return false;
    current = decoded;
  }
  // Fail closed when nested percent-encoding did not converge within the safety bound.
  return true;
}

/** Strip a logical query or fragment value if it embeds any active or path-shaped capability token. */
export function sanitizeLogicalParam(value: string, activeToken?: string | null): string {
  return containsCapabilityToken(value, activeToken) ? "" : value;
}

// No field-count, string-size or nesting quotas. Transfer byte buffers are
// permitted only in their declared message, never in ordinary display JSON.
function plainJSON(value: unknown): boolean {
  const stack: { value: unknown; leave?: boolean }[] = [{ value }];
  const ancestors = new Set<object>();
  while (stack.length) {
    const item = stack.pop()!, current = item.value;
    if (item.leave) { ancestors.delete(current as object); continue; }
    if (current === null || typeof current === "string" || typeof current === "boolean" || (typeof current === "number" && Number.isFinite(current))) continue;
    if (!Array.isArray(current) && !object(current)) return false;
    if (ancestors.has(current)) return false;
    ancestors.add(current); stack.push({ value: current, leave: true });
    for (const child of Object.values(current)) stack.push({ value: child });
  }
  return true;
}

// Source and exact renderer origin are checked on the initial window message.
// Thereafter the private MessagePort and full binding identify one active page.
// The class has no generic RPC, management mutation or native binding surface.
export class ViewerChannel {
  readonly #options: ChannelOptions;
  #port: MessagePort | null = null;
  #binding: PageBinding | null = null;
  #contexts: ContextTransferHost | null = null;
  #generation = 0;
  #sequence = 0;
  #received = 0;
  #displaySequence = 0;
  #ready = false;
  #disposed = false;
  #announcement: string | null = null;
  readonly #seenAnnouncements: Set<string>;
  readonly #activeCapabilityToken: string | null;
  readonly #expectedSessionProof: string | null;
  readonly #proofUnsatisfiable: boolean;
  #reference: ((id: string) => void) | undefined;

  constructor(options: ChannelOptions) {
    this.#options = options;
    this.#seenAnnouncements = options.seenAnnouncements ?? new Set<string>();
    const hasExplicitToken = options.capabilityToken !== undefined;
    const hasContentBase = options.contentBaseUrl !== undefined;
    const explicitToken = typeof options.capabilityToken === "string" && options.capabilityToken.length > 0 ? options.capabilityToken : null;
    const baseToken = hasContentBase ? extractCapabilityToken(options.contentBaseUrl) : null;
    let resolvedToken: string | null = null;
    if (hasContentBase) {
      if (baseToken !== null && (!hasExplicitToken || explicitToken === baseToken)) {
        resolvedToken = baseToken;
      }
    } else if (hasExplicitToken) {
      resolvedToken = explicitToken;
    }
    const proofRequired = options.requireSessionProof === true || hasExplicitToken || hasContentBase;
    this.#activeCapabilityToken = resolvedToken;
    this.#expectedSessionProof = resolvedToken ? computeSessionProof(resolvedToken) : null;
    this.#proofUnsatisfiable = proofRequired && this.#expectedSessionProof === null;
  }

  accept(event: Pick<MessageEvent, "source" | "origin" | "data">): boolean {
    const data: unknown = event.data;
    if (
      this.#disposed ||
      this.#proofUnsatisfiable ||
      event.source !== this.#options.frame ||
      event.origin !== this.#options.origin ||
      !object(data) ||
      data.type !== "viewer.loaded" ||
      !uuid(data.announcement_id) ||
      !uuid(data.render_instance_id) ||
      (this.#options.sessionId !== undefined && data.session_id !== this.#options.sessionId) ||
      (this.#expectedSessionProof !== null && data.session_proof !== this.#expectedSessionProof) ||
      !Object.entries(this.#options.page).every(([key, value]) => data[key] === value)
    ) return false;
    this.#options.guard();
    if (data.announcement_id === this.#announcement) return true;
    if (this.#seenAnnouncements.has(data.announcement_id)) return false;
    this.#reset();
    this.#announcement = data.announcement_id;
    this.#seenAnnouncements.add(data.announcement_id);
    this.#binding = { ...this.#options.page, render_instance_id: data.render_instance_id };
    const generation = this.#generation;
    const guard = () => { this.#options.guard(); if (this.#disposed || generation !== this.#generation || !this.#port) throw new Error("Inactive page channel"); };
    const channel = new MessageChannel(); this.#port = channel.port1;
    this.#contexts = this.#options.contexts?.(this.#binding, guard) ?? null;
    channel.port1.onmessage = ({ data: message }) => { void this.#receive(message, generation).catch(() => undefined); };
    channel.port1.onmessageerror = () => { if (!this.#disposed && generation === this.#generation) this.#options.error("PAGE_CHANNEL_ERROR", "페이지 연결을 다시 열어 주세요."); };
    channel.port1.start();
    const targetOrigin = this.#options.targetOrigin ?? (this.#options.origin === "null" ? "*" : this.#options.origin);
    const connect: Record<string, unknown> = { type: "host.connect", announcement_id: data.announcement_id, binding: this.#binding };
    if (this.#options.parentOrigin) connect.parent_origin = this.#options.parentOrigin;
    if (this.#options.sessionId) connect.session_id = this.#options.sessionId;
    this.#options.frame.postMessage(connect, targetOrigin, [channel.port2]);
    return true;
  }

  async #receive(data: unknown, generation: number): Promise<void> {
    if (generation !== this.#generation || !this.#binding || !this.#port) return;
    this.#options.guard();
    if (
      !object(data) ||
      data.protocol_version !== "1.0" ||
      (this.#options.sessionId !== undefined && data.session_id !== this.#options.sessionId) ||
      !Object.entries(this.#binding).every(([key, value]) => data[key] === value) ||
      !Number.isSafeInteger(data.sequence) ||
      (data.sequence as number) <= this.#received ||
      typeof data.type !== "string" ||
      !object(data.payload)
    ) return;
    const type = data.type, payload = data.payload;
    if (type !== "context.transfer.chunk" && !plainJSON(payload)) return;
    if (type === "viewer.ready") {
      if (payload.profile !== "html_js_v1" || this.#ready) return;
      this.#received = data.sequence as number; this.#ready = true;
      const sanitizedReady: DisplayContext = { ...payload };
      if (typeof sanitizedReady.page_query === "string") sanitizedReady.page_query = sanitizeLogicalParam(sanitizedReady.page_query, this.#activeCapabilityToken);
      if (typeof sanitizedReady.page_fragment === "string") sanitizedReady.page_fragment = sanitizeLogicalParam(sanitizedReady.page_fragment, this.#activeCapabilityToken);
      this.#options.ready(sanitizedReady); return;
    }
    if (!this.#ready) return;
    if (["context.transfer.begin", "context.transfer.chunk", "context.transfer.end", "context.transfer.abort"].includes(type)) {
      if (!this.#contexts || typeof payload.transfer_id !== "string" || !payload.transfer_id) return;
      this.#received = data.sequence as number;
      try {
        const reply = await this.#contexts!.handle(type, payload);
        if (generation !== this.#generation) return;
        this.#options.guard(); this.#send(reply.type, reply.payload);
      } catch (error) {
        if (generation === this.#generation) {
          const failure = contextFailure(error);
          this.#options.guard(); this.#send("context.transfer.error", { transfer_id: payload.transfer_id, ...failure });
          this.#options.error(failure.code, failure.retryable ? "선택한 context 전송을 다시 시도합니다." : "선택한 context를 전송하지 못했습니다.");
        }
      }
      return;
    }
    if (type === "state.changed" || type === "region.selected" || type === "region.focused") {
      if (type !== "state.changed" && typeof payload.region_id !== "string") return;
      if (payload.context_ref !== undefined && typeof payload.context_ref !== "string") return;
      this.#received = data.sequence as number;
      this.#displaySequence = data.sequence as number;
      if (typeof payload.context_ref === "string" && (!this.#contexts || !(await this.#contexts.acceptsEcho(payload.context_ref)))) return;
      if (generation !== this.#generation || this.#displaySequence !== data.sequence) return;
      this.#options.guard(); this.#options.display(type, payload); return;
    }
    if (type === "viewer.error" && typeof payload.code === "string" && typeof payload.message === "string") {
      this.#received = data.sequence as number; this.#options.error(payload.code, payload.message);
    } else if (type === "reader.position.snapshot" && typeof payload.correlation_id === "string" && object(payload.position)) {
      this.#received = data.sequence as number; this.#options.position?.(payload.correlation_id, payload.position as { scroll_x?: unknown; scroll_y?: unknown });
    } else if (type === "reader.position.applied" && typeof payload.correlation_id === "string") {
      this.#received = data.sequence as number; this.#options.positionApplied?.(payload.correlation_id, payload);
    } else if (type === "viewer.location" && payload.page_path === this.#binding.page_path) {
      this.#received = data.sequence as number;
      const sanitizedLoc: Record<string, unknown> = { ...payload };
      if (typeof sanitizedLoc.page_query === "string") sanitizedLoc.page_query = sanitizeLogicalParam(sanitizedLoc.page_query, this.#activeCapabilityToken);
      if (typeof sanitizedLoc.page_fragment === "string") sanitizedLoc.page_fragment = sanitizeLogicalParam(sanitizedLoc.page_fragment, this.#activeCapabilityToken);
      this.#options.location?.(sanitizedLoc);
    } else if (type === "reference.requested" && this.#reference && Object.keys(payload).length === 1 && typeof payload.reference_id === "string" && payload.reference_id !== "") {
      this.#received = data.sequence as number; this.#reference(payload.reference_id);
    } else if (type === "reader.open_tab" && this.#options.openTab) {
      const keys = Object.keys(payload);
      const pagePath = payload.page_path;
      const pageQuery = payload.page_query ?? "";
      const pageFragment = payload.page_fragment ?? "";
      if (
        keys.some((k) => k !== "page_path" && k !== "page_query" && k !== "page_fragment") ||
        typeof pagePath !== "string" || pagePath === "" ||
        pagePath.startsWith("/") || pagePath.includes("\0") || pagePath.split("/").includes("..") ||
        /^[a-z][a-z0-9+.-]*:/i.test(pagePath) ||
        containsCapabilityToken(pagePath, this.#activeCapabilityToken) ||
        typeof pageQuery !== "string" || typeof pageFragment !== "string"
      ) return;
      this.#received = data.sequence as number;
      this.#options.openTab({
        page_path: pagePath,
        page_query: sanitizeLogicalParam(pageQuery, this.#activeCapabilityToken),
        page_fragment: sanitizeLogicalParam(pageFragment, this.#activeCapabilityToken),
      });
    }
  }

  #send(type: string, payload: DisplayContext): void {
    if (!this.#port || !this.#binding) return;
    this.#port.postMessage({
      protocol_version: "1.0",
      ...this.#binding,
      ...(this.#options.sessionId !== undefined ? { session_id: this.#options.sessionId } : {}),
      sequence: ++this.#sequence,
      type,
      payload,
    });
  }

  referenceNavigation(callback?: (id: string) => void): void {
    this.#options.guard(); this.#reference = callback;
    this.#send("reference.navigation", { enabled: callback !== undefined });
  }

  focus(region: string): void { this.#options.guard(); this.#send("region.focus", { region_id: region }); }

  /** Supply the host's public route template for new-window mapping. */
  route(template: string): void { this.#options.guard(); this.#send("reader.logical_route", { template }); }

  /** Closed initial position restore (correlated, idempotent duplicates re-ack). */
  applyPosition(payload: { correlation_id: string; position: { scroll_x?: unknown; scroll_y?: unknown }; fragment?: string }): void {
    this.#options.guard();
    this.#send("reader.position.apply", {
      correlation_id: payload.correlation_id,
      generation: this.#generation,
      position: { scroll_x: typeof payload.position.scroll_x === "number" ? payload.position.scroll_x : 0, scroll_y: typeof payload.position.scroll_y === "number" ? payload.position.scroll_y : 0 },
      ...(payload.fragment !== undefined ? { fragment: payload.fragment } : {}),
    });
  }

  /** Request the current page scroll snapshot for autosave. */
  requestSnapshot(correlationId: string): void { this.#options.guard(); this.#send("reader.position.request", { correlation_id: correlationId }); }

  #reset(): void {
    this.#generation++; this.#port?.close(); this.#port = null; this.#contexts = null;
    this.#binding = null; this.#ready = false; this.#reference = undefined; this.#announcement = null;
    this.#sequence = 0; this.#received = 0; this.#displaySequence = 0;
  }

  dispose(): void {
    this.#disposed = true;
    this.#reset();
  }
}
