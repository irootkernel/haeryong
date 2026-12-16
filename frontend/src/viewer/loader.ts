// Automatic artifact integration. This bundle has no host client, bearer,
// storage access or native bridge. Only a parent-bound MessagePort is exposed.
import { sha256 } from "@noble/hashes/sha2.js";
import { SnapshotCursor, hex } from "./snapshot.ts";

const script = document.currentScript as HTMLScriptElement | null;
// The Go tag encodes the exact page identity with url.PathEscape plus the
// literal '~' -> '%7E' post-step; reverse it with exactly one
// decodeURIComponent call (never plus-to-space, never double decoding).
// There is exactly one encoding: malformed percent escapes or invalid UTF-8
// in generated metadata cannot be this contract, so the integration bootstrap
// fails honestly (no viewer.loaded, no ready, no context dispatch) while the
// authored page itself still renders normally.
let identityPage: string | null = null;
try {
  identityPage = decodeURIComponent(script?.dataset.haeryongPage ?? "");
} catch {
  identityPage = null;
}
const identity = identityPage === null
  ? null
  : {
      document_id: script?.dataset.haeryongDocument ?? "",
      version_id: script?.dataset.haeryongVersion ?? "",
      page_path: identityPage,
    };
const PROTOCOL = "1.0";
const ownSessionId: string | null = script?.dataset.haeryongSession ? script.dataset.haeryongSession : null;
let announcement = crypto.randomUUID();
let renderInstance = crypto.randomUUID();
let port: MessagePort | null = null;
let parentOrigin: string | null = null;
let handshaken = false;
let referencesEnabled = false;
let sequence = 0, hostSequence = 0, generation = 0;
type Payload = Record<string, unknown>;
let latestError: Payload | null = null;
type Transfer = { id: string; cursor: SnapshotCursor; maxSent: number; resolve: (value: Payload) => void; reject: (error: Error) => void; completed: boolean; retries: number; retryTimer: ReturnType<typeof setTimeout> | null };
const transfers = new Map<string, Transfer>();
const binding = () => ({ ...identity, render_instance_id: renderInstance });
const object = (value: unknown): value is Payload => !!value && typeof value === "object" && !Array.isArray(value);

// Inside an opaque-sandbox iframe (without allow-same-origin), location.origin
// is "null", while new URL(location.href).origin preserves the physical host
// origin for same-document capability prefix checks and N1 iframe hydration.
const CAPABILITY_PREFIX = /^(\/rd?\/([^/]+)\/)(.*)$/;
const CAPABILITY_PATH_RE = /(?:^|[/?&#=\s])rd?\/[0-9a-f]{32,}(?:[/?&#=\s]|$)/i;
const MAX_PARAM_DECODE_PASSES = 64;
const SESSION_PROOF_DOMAIN = "haeryong.viewer.session.v1:";

function currentSessionProof(): string | null {
  const cap = parseCapabilityPrefix(location.pathname);
  if (!cap) return null;
  return hex(sha256(new TextEncoder().encode(SESSION_PROOF_DOMAIN + cap.token)));
}

function physicalOrigin(): string | null {
  try {
    const href = typeof location.href === "string" && location.href ? location.href : (location.origin && location.origin !== "null" ? location.origin + location.pathname : "");
    if (!href) return null;
    const parsed = new URL(href);
    return parsed.origin && parsed.origin !== "null" ? parsed.origin : null;
  } catch {
    return null;
  }
}

function parseCapabilityPrefix(pathname: string): { prefix: string; token: string; rest: string } | null {
  const match = CAPABILITY_PREFIX.exec(pathname);
  return match ? { prefix: match[1]!, token: match[2]!, rest: match[3]! } : null;
}

function stringContainsCapabilityToken(value: string): boolean {
  if (!value) return false;
  const cap = parseCapabilityPrefix(location.pathname);
  const needle = cap ? cap.token.toLowerCase() : "";
  let current = value;
  for (let pass = 0; pass < MAX_PARAM_DECODE_PASSES; pass++) {
    if (needle && current.toLowerCase().includes(needle)) return true;
    if (CAPABILITY_PATH_RE.test(current)) return true;
    let decoded: string;
    try {
      decoded = decodeURIComponent(current);
    } catch {
      decoded = current.replace(/%[0-9a-f]{2}/gi, (seq) => {
        try { return decodeURIComponent(seq); } catch { return seq; }
      });
    }
    if (decoded === current) return false;
    current = decoded;
  }
  return true;
}

function scrubContextValue(value: unknown, seen = new Set<object>()): unknown {
  if (typeof value === "string") {
    return stringContainsCapabilityToken(value) ? "[redacted]" : value;
  }
  if (!value || typeof value !== "object") return value;
  if (seen.has(value)) return value;
  if (Array.isArray(value)) {
    seen.add(value);
    const out = value.map((item) => scrubContextValue(item, seen));
    seen.delete(value);
    return out;
  }
  if (Object.getPrototypeOf(value) === Object.prototype) {
    seen.add(value);
    const out: Record<string, unknown> = {};
    for (const [k, v] of Object.entries(value)) {
      const safeKey = stringContainsCapabilityToken(k) ? "[redacted]" : k;
      Object.defineProperty(out, safeKey, {
        value: scrubContextValue(v, seen),
        enumerable: true,
        writable: true,
        configurable: true,
      });
    }
    seen.delete(value);
    return out;
  }
  return value;
}

function stripCapabilityFromParam(value: string): string {
  if (!value) return "";
  return stringContainsCapabilityToken(value) ? "" : value;
}

function logicalPathFromPathname(pathname: string): string {
  const cap = parseCapabilityPrefix(pathname);
  const raw = cap ? cap.rest : pathname.slice(1);
  try { return decodeURIComponent(raw); } catch { return raw; }
}

function send(type: string, payload: Payload): void {
  if (!port) throw new Error("Page channel interrupted; staged work is retained");
  const message = {
    protocol_version: PROTOCOL,
    ...binding(),
    ...(ownSessionId !== null ? { session_id: ownSessionId } : {}),
    sequence: ++sequence,
    type,
    payload,
  };
  port.postMessage(message, type === "context.transfer.chunk" && payload.bytes instanceof ArrayBuffer ? [payload.bytes] : []);
}

function announce(): void {
  if (parent === window || identity === null) return;
  const sessionProof = currentSessionProof();
  parent.postMessage({
    type: "viewer.loaded",
    announcement_id: announcement,
    ...binding(),
    ...(ownSessionId !== null ? { session_id: ownSessionId } : {}),
    ...(sessionProof !== null ? { session_proof: sessionProof } : {}),
    document_loaded: typeof document !== "undefined" && document.readyState === "complete",
    location: locationState(),
  }, "*");
}

function locationState(): Payload {
  const page_path = logicalPathFromPathname(location.pathname);
  return {
    page_query: stripCapabilityFromParam(location.search.slice(1)),
    page_fragment: stripCapabilityFromParam(location.hash.slice(1)),
    scroll_x: scrollX,
    scroll_y: scrollY,
    page_path: identity?.page_path ?? "",
    navigation_path: page_path,
  };
}

function dispose(): void {
  generation++; referencesEnabled = false;
  port?.close(); port = null; sequence = 0; hostSequence = 0;
  for (const transfer of transfers.values()) {
    if (transfer.retryTimer !== null) clearTimeout(transfer.retryTimer);
    transfer.reject(new Error("Page channel interrupted; incomplete staging was not abandoned"));
  }
  transfers.clear();
}

function begin(transfer: Transfer): void {
  send("context.transfer.begin", { transfer_id: transfer.id, media_type: "application/json" });
}

let logicalRouteTemplate: string | null = null;
let userScrolled = false;
const appliedCorrelations = new Map<string, Payload>();
const applied = (correlation: string, result: Payload) => { appliedCorrelations.set(correlation, result); send("reader.position.applied", { correlation_id: correlation, ...result }); };

function reply(data: unknown): void {
  if (
    !object(data) ||
    data.protocol_version !== PROTOCOL ||
    (ownSessionId !== null && data.session_id !== ownSessionId) ||
    !Object.entries(binding()).every(([key, value]) => data[key] === value) ||
    !Number.isSafeInteger(data.sequence) ||
    (data.sequence as number) <= hostSequence ||
    !object(data.payload)
  ) return;
  const payload = data.payload;
  if (data.type === "reference.navigation" && Object.keys(payload).length === 1 && typeof payload.enabled === "boolean") {
    hostSequence = data.sequence as number; referencesEnabled = payload.enabled; return;
  }
  if (data.type === "region.focus" && typeof payload.region_id === "string") {
    hostSequence = data.sequence as number;
    // A host outline selection must give the region itself real document
    // focus (visible focus ring, screen-reader position), not only a scroll.
    // tabindex="-1" is added only when the author did not declare one, and
    // the honest result (found/focused) is reported back — a modal overlay
    // or a logical region without a matching element never fakes success.
    const candidates = Array.from(document.querySelectorAll<HTMLElement>("[id],[data-haeryong-region]"))
      .filter(element => element.getAttribute("id") === payload.region_id || element.getAttribute("data-haeryong-region") === payload.region_id);
    const region = candidates.length === 1 ? candidates[0] : null;
    let found = false, focused = false;
    if (region) {
      found = true;
      if (!region.hasAttribute("tabindex")) region.setAttribute("tabindex", "-1");
      region.focus({ preventScroll: true });
      focused = document.activeElement === region;
      if (focused) region.scrollIntoView();
    }
    send("region.focused", { region_id: payload.region_id, found, focused });
    return;
  }
  if (data.type === "reader.logical_route" && typeof payload.template === "string") {
    hostSequence = data.sequence as number;
    logicalRouteTemplate = payload.template; return;
  }
  if (data.type === "reader.position.apply" && typeof payload.correlation_id === "string" && payload.correlation_id) {
    hostSequence = data.sequence as number;
    const correlation = payload.correlation_id;
    if (appliedCorrelations.has(correlation)) {
      send("reader.position.applied", { correlation_id: correlation, ...appliedCorrelations.get(correlation) }); return;
    }
    if (userScrolled) {
      // Live user intent wins over a late restore; data is never lost.
      applied(correlation, { applied: "none", reason: "user_scrolled" }); return;
    }
    const position = object(payload.position) ? payload.position : {};
    const fragment = typeof payload.fragment === "string" ? payload.fragment : null;
    if (fragment !== null && fragment) {
      const anchor = document.getElementById(fragment);
      if (anchor) { anchor.scrollIntoView(); applied(correlation, { applied: "fragment" }); return; }
    }
    const x = Number(position.scroll_x), y = Number(position.scroll_y);
    if (Number.isFinite(x) && Number.isFinite(y)) {
      scrollTo(x, y);
      applied(correlation, { applied: "scroll" }); return;
    }
    applied(correlation, { applied: "none", reason: "invalid_position" }); return;
  }
  if (data.type === "reader.position.request" && typeof payload.correlation_id === "string" && payload.correlation_id) {
    hostSequence = data.sequence as number;
    send("reader.position.snapshot", { correlation_id: payload.correlation_id, position: { scroll_x: scrollX, scroll_y: scrollY, scroll_height: document.documentElement.scrollHeight, client_height: document.documentElement.clientHeight } }); return;
  }
  if (typeof payload.transfer_id !== "string") return;
  const transfer = transfers.get(payload.transfer_id);
  if (!transfer) return;
  if (data.type === "context.transfer.ack") {
    const offset = payload.next_offset, credit = payload.credit_bytes;
    if (!Number.isSafeInteger(offset) || (offset as number) < 0 || (offset as number) > transfer.maxSent || !Number.isSafeInteger(credit) || (credit as number) <= 0 || transfer.completed) return;
    hostSequence = data.sequence as number;
    if (transfer.retryTimer !== null) clearTimeout(transfer.retryTimer);
    transfer.retryTimer = null; transfer.retries = 0;
    try {
      transfer.cursor.resume(offset as number);
      const bytes = transfer.cursor.read(credit as number);
      if (bytes.length) {
        transfer.maxSent = Math.max(transfer.maxSent, transfer.cursor.offset);
        send("context.transfer.chunk", { transfer_id: transfer.id, offset, bytes_sha256: hex(sha256(bytes)), bytes: bytes.buffer });
      } else {
        send("context.transfer.end", { transfer_id: transfer.id, bytes_sha256: transfer.cursor.digest() });
      }
    } catch (error) {
      transfer.reject(error instanceof Error ? error : new Error(String(error)));
      send("context.transfer.abort", { transfer_id: transfer.id });
      transfers.delete(transfer.id);
    }
  } else if (data.type === "context.transfer.ready") {
    if (!transfer.cursor.done || typeof payload.context_ref !== "string" || !payload.context_ref || payload.bytes_sha256 !== transfer.cursor.digest()) return;
    hostSequence = data.sequence as number; transfer.completed = true;
    if (transfer.retryTimer !== null) clearTimeout(transfer.retryTimer);
    transfer.resolve(payload); transfers.delete(transfer.id);
  } else if (data.type === "context.transfer.error" && typeof payload.code === "string" && typeof payload.retryable === "boolean") {
    hostSequence = data.sequence as number;
    // Retry the original immutable snapshot and identity with backpressure.
    // There is no total transfer deadline or new operation on response loss.
    if (transfer.retryTimer !== null) clearTimeout(transfer.retryTimer);
    if (payload.retryable) {
      const active = generation;
      transfer.retryTimer = setTimeout(() => {
        transfer.retryTimer = null;
        if (active === generation && transfers.get(transfer.id) === transfer && port) begin(transfer);
      }, Math.min(5000, 250 * 2 ** Math.min(transfer.retries++, 5)));
    } else {
      transfer.reject(new Error(`${payload.code}; incomplete staging was retained`));
      transfers.delete(transfer.id);
    }
  }
}

addEventListener("message", (event: MessageEvent) => {
  const data: unknown = event.data;
  if (
    event.source !== parent ||
    parent === window ||
    identity === null ||
    handshaken ||
    !event.origin ||
    event.origin === "null" ||
    !object(data) ||
    data.type !== "host.connect" ||
    data.announcement_id !== announcement ||
    !object(data.binding) ||
    !event.ports[0] ||
    (parentOrigin !== null && event.origin !== parentOrigin) ||
    (data.parent_origin !== undefined && data.parent_origin !== event.origin) ||
    (ownSessionId !== null ? data.session_id !== ownSessionId : data.session_id !== undefined)
  ) {
    return;
  }
  if (!Object.entries(binding()).every(([key, value]) => (data.binding as Payload)[key] === value)) { event.ports[0].close(); return; }
  dispose(); handshaken = true; parentOrigin = event.origin;
  port = event.ports[0];
  const active = generation;
  port.onmessage = ({ data: message }) => { if (active === generation) reply(message); };
  port.start();
  send("viewer.ready", { profile: "html_js_v1", ...locationState() });
  // The host supplies the public route template for new-window mapping via
  // reader.logical_route after this announcement; no separate request cycle.
  if (latestError) send("viewer.error", latestError);
});

const integration = {
  sendContext(value: unknown): Promise<Payload> {
    if (!port) return Promise.reject(new Error("Page channel is not ready"));
    let cursor: SnapshotCursor;
    try { cursor = new SnapshotCursor(scrubContextValue(value)); } catch (error) { return Promise.reject(error); }
    return new Promise((resolve, reject) => {
      const transfer: Transfer = { id: crypto.randomUUID(), cursor, maxSent: 0, resolve, reject, completed: false, retries: 0, retryTimer: null };
      transfers.set(transfer.id, transfer); begin(transfer);
    });
  },
  retryContext(transferId: string): Promise<Payload> {
    const transfer = transfers.get(transferId);
    if (!transfer || !port) return Promise.reject(new Error("Original snapshot is unavailable; staging remains interrupted"));
    if (transfer.retryTimer !== null) clearTimeout(transfer.retryTimer);
    transfer.retryTimer = null;
    return new Promise((resolve, reject) => { transfer.resolve = resolve; transfer.reject = reject; begin(transfer); });
  },
  async state(value: Payload = {}): Promise<void> {
    const active = generation;
    const ready = await integration.sendContext(value);
    if (active !== generation) throw new Error("Previous page context interrupted");
    send("state.changed", { context_ref: ready.context_ref, ...locationState() });
  },
  async select(regionId: string, value: Payload = {}): Promise<void> {
    const active = generation;
    const ready = await integration.sendContext(value);
    if (active !== generation) throw new Error("Previous page context interrupted");
    const safeSelectedText = typeof value.selected_text === "string"
      ? (stringContainsCapabilityToken(value.selected_text) ? "[redacted]" : value.selected_text)
      : undefined;
    send("region.selected", { context_ref: ready.context_ref, region_id: regionId, ...(safeSelectedText !== undefined ? { selected_text: safeSelectedText } : {}), ...locationState() });
  },
};
Object.defineProperty(window, "__haeryong", { value: integration, configurable: true });

// ---- Navigation mirroring: the child owns ordinary navigation/hash/history;
// the host mirrors with replaceState only. Wrappers preserve the original
// result and errors; integration report failures never change the author's
// original return or exception contract.
const reportLocation = () => {
  if (!port) return;
  try { send("viewer.location", locationState()); } catch { /* Closed integration cannot change author history semantics. */ }
};
if (typeof history !== "undefined" && typeof history.pushState === "function") {
  for (const method of ["pushState", "replaceState"] as const) {
    const original = history[method].bind(history);
    history[method] = ((data: unknown, unused: string, url?: string | URL | null) => {
      const result = original(data, unused, url);
      reportLocation();
      return result;
    }) as typeof history.pushState;
  }
  addEventListener("popstate", reportLocation);
  addEventListener("hashchange", reportLocation);
}

// ---- Closed position protocol state: a user scroll before a late restore
// wins; duplicates are idempotent. The apply/request handlers live in the
// host-message dispatch above.

// ---- New-window interception: inside an opaque sandbox (without
// allow-popups-to-escape-sandbox), iframe-side window.open() would create a
// sandboxed popup. Instead, NEW-WINDOW intents targeting a logical page in the
// same result directory send a validated reader.open_tab message (logical
// target metadata only, zero capability tokens) so the trusted parent opens an
// unsandboxed authenticated Reader tab. Named in-frame targets, _self/_parent/
// _top and external URLs keep ordinary behavior untouched.
const resolveLogicalTarget = (destination: URL): { page_path: string; page_query: string; page_fragment: string } | null => {
  if (logicalRouteTemplate === null) return null;
  const currentOrigin = physicalOrigin();
  if (!currentOrigin || destination.origin !== currentOrigin) return null;
  const currentCap = parseCapabilityPrefix(location.pathname);
  let rawRel: string;
  if (currentCap) {
    if (!destination.pathname.startsWith(currentCap.prefix)) return null;
    rawRel = destination.pathname.slice(currentCap.prefix.length);
  } else {
    rawRel = destination.pathname.slice(1);
  }
  let page: string;
  try { page = decodeURIComponent(rawRel); } catch { return null; }
  if (!page) page = identity?.page_path ?? "";
  if (!page || page.startsWith("/") || page.includes("\0") || page.split("/").includes("..")) return null;
  return {
    page_path: page,
    page_query: stripCapabilityFromParam(destination.search.slice(1)),
    page_fragment: stripCapabilityFromParam(destination.hash.slice(1)),
  };
};
const requestParentTab = (destination: URL): boolean => {
  if (!port) return false;
  const target = resolveLogicalTarget(destination);
  if (target === null) return false;
  send("reader.open_tab", target);
  return true;
};
const interceptNewWindow = (event: Event): void => {
  if (event.defaultPrevented) return;
  const anchor = (event.target as Element | null)?.closest?.("a");
  if (!anchor) return;
  // A non-blank explicit target (named frame, _self, _parent, _top) is not a
  // new-window intent; only _blank or no target qualifies.
  const target = anchor.target;
  if (target && target !== "_blank") return;
  // An empty href is valid and resolves to the current URL by ordinary rules.
  const href = anchor.getAttribute("href") ?? "";
  let resolved: URL;
  try { resolved = new URL(href, document.baseURI); } catch { return; }
  if (!requestParentTab(resolved)) return;
  event.preventDefault();
};
addEventListener("click", (event) => {
  const mouse = event as MouseEvent;
  const anchor = (event.target as Element | null)?.closest?.("a[data-haeryong-reference]");
  if (!referencesEnabled || !port || event.defaultPrevented || mouse.button !== 0 || mouse.metaKey || mouse.ctrlKey || mouse.shiftKey || mouse.altKey || !anchor || anchor.hasAttribute("download")) return;
  const target = anchor.getAttribute("target") || document.querySelector("base[target]")?.getAttribute("target") || "";
  if (target && target.toLowerCase() !== "_self") return;
  const id = anchor.getAttribute("data-haeryong-reference");
  if (!id) return;
  event.preventDefault(); send("reference.requested", { reference_id: id });
}, true);
addEventListener("click", (event) => {
  const mouse = event as MouseEvent;
  if (mouse.button !== 0 && mouse.button !== 1) return;
  if (mouse.button === 0 && !mouse.metaKey && !mouse.ctrlKey && !mouse.shiftKey && !(event.target as Element | null)?.closest?.("a[target='_blank']")) return;
  interceptNewWindow(event);
}, true);
addEventListener("auxclick", (event) => { if ((event as MouseEvent).button === 1) interceptNewWindow(event); }, true);
const originalOpen = typeof window.open === "function" ? window.open.bind(window) : null;
window.open = ((url?: string | URL, target?: string, features?: string) => {
  // Map only a genuine new-window intent (no explicit named/non-blank
  // target); every other call keeps the author's target and features.
  if ((!target || target === "_blank") && (typeof url === "string" || url instanceof URL)) {
    let resolved: URL;
    try { resolved = new URL(url, document.baseURI); } catch { resolved = null as unknown as URL; }
    if (resolved && requestParentTab(resolved)) return null;
  }
  return originalOpen ? originalOpen(url, target, features) : null;
}) as typeof window.open;

// ---- N1 nested relative iframe hydration (ADR-006): because HTTP
// frame-ancestors strictly forbids opaque-origin parents from framing
// /r/{token}/... via src, hydrate same-document relative nested iframes (e.g.
// stack-diagram diagrams/*.html) via fetch + <base href> + srcdoc while
// preserving inherited opaque sandbox isolation and stripping injected loader.
const LOADER_SCRIPT_PATTERN = /<script\b[^>]*\bsrc=(?:"\/__haeryong\/loader\.js[^"]*"|'\/__haeryong\/loader\.js[^']*')[^>]*><\/script>/gi;
const BASE_HREF_PATTERN = /(<base\b[^>]*\bhref=)(["'])([^"']*)\2/i;
const HEAD_OPEN_PATTERN = /<head\b[^>]*>/i;
const DOCTYPE_OR_HTML_PATTERN = /(?:<!doctype\b[^>]*>\s*)?(?:<html\b[^>]*>)?/i;

function escapeHtmlAttr(value: string): string {
  return value.replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

function prepareNestedSrcdoc(html: string, resolvedHref: string): string {
  let cleaned = html.replace(LOADER_SCRIPT_PATTERN, "");
  if (BASE_HREF_PATTERN.test(cleaned)) {
    cleaned = cleaned.replace(BASE_HREF_PATTERN, (_match, prefix: string, quote: string, existing: string) => {
      let rewritten = resolvedHref;
      try { rewritten = new URL(existing, resolvedHref).href; } catch { /* fall back to document href */ }
      return `${prefix}${quote}${escapeHtmlAttr(rewritten)}${quote}`;
    });
    return cleaned;
  }
  const baseTag = `<base href="${escapeHtmlAttr(resolvedHref)}">`;
  if (HEAD_OPEN_PATTERN.test(cleaned)) {
    return cleaned.replace(HEAD_OPEN_PATTERN, (match) => match + baseTag);
  }
  const prefixMatch = DOCTYPE_OR_HTML_PATTERN.exec(cleaned);
  if (prefixMatch && prefixMatch[0]) {
    const idx = prefixMatch.index + prefixMatch[0].length;
    return cleaned.slice(0, idx) + baseTag + cleaned.slice(idx);
  }
  return baseTag + cleaned;
}

function isHydratableNestedUrl(rawSrc: string): URL | null {
  const trimmed = rawSrc.trim();
  if (!trimmed || /^(?:javascript|data|blob|about):/i.test(trimmed)) return null;
  const currentOrigin = physicalOrigin();
  const base = typeof document.baseURI === "string" && document.baseURI ? document.baseURI : location.href;
  if (!currentOrigin || !base) return null;
  let resolved: URL;
  try { resolved = new URL(trimmed, base); } catch { return null; }
  if (resolved.origin !== currentOrigin) return null;
  if (resolved.pathname === "/__haeryong/loader.js") return null;
  const currentCap = parseCapabilityPrefix(location.pathname);
  if (currentCap && !resolved.pathname.startsWith(currentCap.prefix)) return null;
  return resolved;
}

const HYDRATED_SRC_ATTR = "data-haeryong-hydrated-src";
const hydratingIframes = new WeakMap<HTMLIFrameElement, string>();
const loaderOwnedSrcdoc = new WeakMap<HTMLIFrameElement, { src: string; srcdoc: string }>();

function currentSrcdocValue(iframe: HTMLIFrameElement): string | null {
  if (!iframe.hasAttribute("srcdoc")) return null;
  const attr = iframe.getAttribute("srcdoc");
  if (attr !== null) return attr;
  return typeof iframe.srcdoc === "string" ? iframe.srcdoc : null;
}

function releaseLoaderOwnedSrcdoc(iframe: HTMLIFrameElement, clearSrcdocAttr: boolean): void {
  const hadOwned = loaderOwnedSrcdoc.delete(iframe);
  hydratingIframes.delete(iframe);
  if (hadOwned) {
    iframe.removeAttribute(HYDRATED_SRC_ATTR);
    if (clearSrcdocAttr) {
      iframe.removeAttribute("srcdoc");
    }
  }
}

function reconcileSrcdocOwnership(iframe: HTMLIFrameElement): void {
  const owned = loaderOwnedSrcdoc.get(iframe);
  if (!owned) return;
  const actual = currentSrcdocValue(iframe);
  if (actual !== owned.srcdoc) {
    releaseLoaderOwnedSrcdoc(iframe, false);
  }
}

function hydrateNestedIframe(iframe: HTMLIFrameElement): void {
  if (typeof fetch !== "function") return;
  reconcileSrcdocOwnership(iframe);
  const rawSrc = iframe.getAttribute("src");
  if (rawSrc === null) {
    hydratingIframes.delete(iframe);
    return;
  }
  // Preserve author-provided or author-replaced srcdoc; only hydrate or clear
  // when srcdoc is absent or still equals the last value written by this loader.
  if (iframe.hasAttribute("srcdoc") && !loaderOwnedSrcdoc.has(iframe)) return;
  const resolved = isHydratableNestedUrl(rawSrc);
  if (!resolved) {
    // Switching src to about:blank, an external URL, or another non-hydratable
    // target must clear loader-owned srcdoc so the browser navigates src cleanly.
    releaseLoaderOwnedSrcdoc(iframe, true);
    return;
  }
  const owned = loaderOwnedSrcdoc.get(iframe);
  if (owned && owned.src === resolved.href && iframe.hasAttribute("srcdoc")) return;
  if (hydratingIframes.get(iframe) === resolved.href) return;
  hydratingIframes.set(iframe, resolved.href);
  void fetch(resolved.href, { credentials: "omit", cache: "no-store" })
    .then(async (response) => {
      if (!response.ok) {
        if (hydratingIframes.get(iframe) === resolved.href) hydratingIframes.delete(iframe);
        return;
      }
      const contentType = (response.headers?.get?.("content-type") ?? "").toLowerCase();
      if (contentType && !contentType.includes("text/html") && !contentType.includes("application/xhtml+xml")) {
        if (hydratingIframes.get(iframe) === resolved.href) hydratingIframes.delete(iframe);
        return;
      }
      const html = await response.text();
      // Re-verify all preconditions right before applying the async fetch result:
      // author srcdoc replacement, src change/removal, or detach aborts hydration.
      reconcileSrcdocOwnership(iframe);
      if (hydratingIframes.get(iframe) !== resolved.href) return;
      if ("isConnected" in iframe && !iframe.isConnected) {
        hydratingIframes.delete(iframe);
        return;
      }
      const liveSrc = iframe.getAttribute("src");
      const liveResolved = liveSrc ? isHydratableNestedUrl(liveSrc) : null;
      if (!liveResolved || liveResolved.href !== resolved.href) {
        hydratingIframes.delete(iframe);
        return;
      }
      if (iframe.hasAttribute("srcdoc") && !loaderOwnedSrcdoc.has(iframe)) {
        hydratingIframes.delete(iframe);
        return;
      }
      const nextSrcdoc = prepareNestedSrcdoc(html, resolved.href);
      hydratingIframes.delete(iframe);
      iframe.setAttribute(HYDRATED_SRC_ATTR, resolved.href);
      iframe.removeAttribute("src");
      iframe.srcdoc = nextSrcdoc;
      const stored = currentSrcdocValue(iframe) ?? nextSrcdoc;
      loaderOwnedSrcdoc.set(iframe, { src: resolved.href, srcdoc: stored });
    })
    .catch(() => {
      if (hydratingIframes.get(iframe) === resolved.href) hydratingIframes.delete(iframe);
    });
}

function hydrateNestedIframesIn(root: ParentNode | null | undefined): void {
  if (!root || typeof root.querySelectorAll !== "function") return;
  for (const node of Array.from(root.querySelectorAll("iframe[src]"))) {
    hydrateNestedIframe(node as HTMLIFrameElement);
  }
}

if (typeof MutationObserver === "function" && typeof document.documentElement === "object" && document.documentElement) {
  const observer = new MutationObserver((records) => {
    for (const record of records) {
      if (record.type === "attributes" && record.target && (record.target as Element).tagName === "IFRAME") {
        const el = record.target as HTMLIFrameElement;
        reconcileSrcdocOwnership(el);
        if (!record.attributeName || record.attributeName === "src") {
          hydrateNestedIframe(el);
        }
      } else if (record.type === "childList") {
        for (const node of Array.from(record.addedNodes)) {
          if (!node || typeof node !== "object") continue;
          const el = node as Element;
          if (el.tagName === "IFRAME") hydrateNestedIframe(el as HTMLIFrameElement);
          else if (typeof el.querySelectorAll === "function") hydrateNestedIframesIn(el);
        }
      }
    }
  });
  observer.observe(document.documentElement, { childList: true, subtree: true, attributes: true, attributeFilter: ["src", "srcdoc"] });
}

addEventListener("error", (event: ErrorEvent) => {
  latestError = { code: "AUTHORED_SCRIPT_ERROR", message: event.message || "Page resource failed" };
  if (port) send("viewer.error", latestError);
}, true);
addEventListener("unhandledrejection", () => {
  latestError = { code: "AUTHORED_PROMISE_ERROR", message: "Page script failed" };
  if (port) send("viewer.error", latestError);
});
for (const type of ["wheel", "touchmove", "pointerdown", "keydown"]) addEventListener(type, () => { userScrolled = true; }, { passive: true });
addEventListener("pagehide", dispose);
addEventListener("pageshow", (event: PageTransitionEvent) => { if (event.persisted) { dispose(); handshaken = false; announcement = crypto.randomUUID(); renderInstance = crypto.randomUUID(); announce(); } });
const bootstrap = () => { hydrateNestedIframesIn(document); announce(); };
if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", bootstrap, { once: true }); else bootstrap();
