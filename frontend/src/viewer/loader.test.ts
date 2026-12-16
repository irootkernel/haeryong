// Node exercises the actual loader module and real MessagePorts with explicit
// DOM seams. This is protocol-unit evidence; browser/Wails proof is separate.
import { test } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";

type Message = Record<string, unknown> & { payload: Record<string, unknown> };
const pause = () => new Promise((resolve) => setTimeout(resolve, 5));
async function until(check: () => boolean) { for (let i = 0; i < 1000; i++) { if (check()) return; await pause(); } assert.fail("loader protocol did not settle"); }

// Region-focus seam: fake in-page elements so the loader's honest
// found/focused result is observable without a real DOM.
const fakeRegions = new Map<string, { hasAttribute(): boolean; setAttribute(): void; focus(): void; scrollIntoView(): void }>();

async function page() {
  const handlers = new Map<string, ((event: unknown) => void)[]>();
  const announcements: Record<string, unknown>[] = [];
  const parent = { postMessage(message: Record<string, unknown>) { announcements.push(message); } };
  let baseTarget: string | null = null;
  const document = {
    currentScript: { dataset: { haeryongDocument: "document", haeryongVersion: "version", haeryongPage: encodeURI("한글.html") } },
    readyState: "complete" as const,
    activeElement: null as unknown,
    querySelector() { return baseTarget === null ? null : { getAttribute() { return baseTarget; } }; },
    getElementById(id: string) { return fakeRegions.get(id) ?? null; },
    querySelectorAll() { return [...fakeRegions].map(([id, region]) => Object.assign(region, { getAttribute(name: string) { return name === "id" ? id : null; } })); },
  };
  const replacements: Record<string, unknown> = {
    window: globalThis, parent, scrollX: 0, scrollY: 0,
    location: { search: "?scenario=%23", hash: "#한글", pathname: "/" + encodeURIComponent("한글.html"), origin: "http://renderer.invalid", replace() {} },
    history: { pushState() {}, replaceState() {} },
    document,
    addEventListener(name: string, handler: (event: unknown) => void) { const list = handlers.get(name) ?? []; list.push(handler); handlers.set(name, list); },
  };
  const originals = new Map<string, PropertyDescriptor | undefined>();
  for (const name of [...Object.keys(replacements), "__haeryong"]) originals.set(name, Object.getOwnPropertyDescriptor(globalThis, name));
  for (const [name, value] of Object.entries(replacements)) Object.defineProperty(globalThis, name, { value, configurable: true, writable: true });
  await import("./loader.ts?case=" + crypto.randomUUID());
  const announcement = announcements[0]!;
  assert.match(String(announcement.render_instance_id), /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/);
  const binding = { document_id: announcement.document_id, version_id: announcement.version_id, page_path: announcement.page_path, render_instance_id: announcement.render_instance_id };
  const messages: Message[] = [];
  const channel = new MessageChannel();
  channel.port1.onmessage = ({ data }) => { messages.push(data as Message); };
  channel.port1.start();
  const connect = () => handlers.get("message")![0]!({ source: parent, origin: "http://trusted.invalid", data: { type: "host.connect", announcement_id: announcement.announcement_id, binding }, ports: [channel.port2] });
  let sequence = 0;
  const send = (type: string, payload: Record<string, unknown>, overrides: Record<string, unknown> = {}) => channel.port1.postMessage({ protocol_version: "1.0", ...binding, sequence: ++sequence, type, payload, ...overrides });
  const api = (globalThis as typeof globalThis & { __haeryong: { state(value: unknown): Promise<void>; sendContext(value: unknown): Promise<Record<string, unknown>> } }).__haeryong;
  return { setBaseTarget(value: string | null) { baseTarget = value; }, handlers, announcements, messages, connect, send, api, close() {
    for (const handler of handlers.get("pagehide") ?? []) handler({});
    channel.port1.close(); channel.port2.close();
    for (const [name, descriptor] of originals) { if (descriptor) Object.defineProperty(globalThis, name, descriptor); else Reflect.deleteProperty(globalThis, name); }
  } };
}

test("the actual loader snapshots large state, obeys credit, retries the same transfer and validates final readiness", async () => {
  const p = await page();
  try {
    p.handlers.get("error")![0]!({ message: "Initial authored script failed" });
    p.connect(); await until(() => p.messages.length === 2);
    assert.equal(p.messages[0]!.type, "viewer.ready"); assert.equal(p.messages[1]!.payload.message, "Initial authored script failed");
    const value = { text: "🌊한글".repeat(2_000_000) };
    const expected = createHash("sha256").update(JSON.stringify(value)).digest("hex");
    const work = p.api.state(value); value.text = "changed live state";
    let cursor = 2, offset = 0, transferId = "", begins = 0, interrupted = false, ended = false;
    const hash = createHash("sha256");
    for (let steps = 0; !ended && steps < 10000; steps++) {
      await until(() => p.messages.length > cursor);
      const message = p.messages[cursor++]!, payload = message.payload;
      if (message.type === "context.transfer.begin") {
        begins++;
        if (!transferId) transferId = String(payload.transfer_id);
        assert.equal(payload.transfer_id, transferId);
        // A wrong binding and impossible credit must not advance hostSequence.
        p.send("context.transfer.ack", { transfer_id: transferId, next_offset: offset, credit_bytes: 8192 }, { version_id: "foreign-version", sequence: 90000 });
        p.send("context.transfer.ack", { transfer_id: transferId, next_offset: offset, credit_bytes: 0 });
        p.send("context.transfer.ack", { transfer_id: transferId, next_offset: offset, credit_bytes: 8192 });
      } else if (message.type === "context.transfer.chunk") {
        assert.equal(payload.transfer_id, transferId); assert.equal(payload.offset, offset);
        assert.ok(payload.bytes instanceof ArrayBuffer);
        const bytes = new Uint8Array(payload.bytes); assert.ok(bytes.length <= 8192);
        assert.equal(payload.bytes_sha256, createHash("sha256").update(bytes).digest("hex"));
        hash.update(bytes); offset += bytes.length;
        if (!interrupted) { interrupted = true; p.send("context.transfer.error", { transfer_id: transferId, code: "TRANSIENT_BACKEND", retryable: true }); }
        else p.send("context.transfer.ack", { transfer_id: transferId, next_offset: offset, credit_bytes: 8192 });
      } else if (message.type === "context.transfer.end") {
        assert.equal(payload.bytes_sha256, expected); assert.equal(hash.digest("hex"), expected);
        p.send("context.transfer.ready", { transfer_id: transferId, context_ref: "wrong-digest", bytes_sha256: "0".repeat(64) });
        p.send("context.transfer.ready", { transfer_id: transferId, context_ref: "actual-sealed-ref", bytes_sha256: expected });
        ended = true;
      } else assert.fail("Unexpected loader transfer message " + message.type);
    }
    assert.equal(ended, true); assert.equal(begins, 2); assert.ok(offset > 17_825_760);
    await work; await until(() => p.messages.length > cursor);
    assert.equal(p.messages[cursor]!.type, "state.changed"); assert.equal(p.messages[cursor]!.payload.context_ref, "actual-sealed-ref");
    assert.equal(p.messages[cursor]!.payload.page_query, "scenario=%23");
  } finally { p.close(); }
});

test("page disposal rejects pending state and prevents its scheduled retry from reaching a new channel", async () => {
  const p = await page();
  try {
    p.connect(); await until(() => p.messages.length === 1);
    const work = p.api.sendContext({ text: "retained until page loss" });
    await until(() => p.messages.length === 2);
    const id = p.messages[1]!.payload.transfer_id;
    p.send("context.transfer.error", { transfer_id: id, code: "TRANSIENT_BACKEND", retryable: true });
    await pause();
    const rejected = assert.rejects(work, /interrupted/);
    p.handlers.get("pagehide")![0]!({}); await rejected;
    const count = p.messages.length;
    await new Promise((resolve) => setTimeout(resolve, 300));
    assert.equal(p.messages.length, count);
  } finally { p.close(); }
});

test("malformed v2 page metadata fails the integration bootstrap without guessing raw", async () => {
  const originals = new Map<string, PropertyDescriptor | undefined>();
  const received: Record<string, unknown>[] = [];
  const parent = { postMessage(message: Record<string, unknown>) { received.push(message); } };
  for (const name of ["window", "open", "parent", "scrollX", "scrollY", "location", "document", "addEventListener", "__haeryong"]) originals.set(name, Object.getOwnPropertyDescriptor(globalThis, name));
  const handlers = new Map<string, ((event: unknown) => void)[]>();
  for (const [name, value] of Object.entries({ window: globalThis, parent, scrollX: 0, scrollY: 0, location: { search: "", hash: "", pathname: "/test.html", origin: "http://renderer.invalid" }, addEventListener(name: string, handler: (event: unknown) => void) { const list = handlers.get(name) ?? []; list.push(handler); handlers.set(name, list); } })) Object.defineProperty(globalThis, name, { value, configurable: true, writable: true });
  for (const bad of ["%", "a%2", "%FF", "%zz"]) {
    received.length = 0;
    Object.defineProperty(globalThis, "document", { value: { currentScript: { dataset: { haeryongDocument: "d", haeryongVersion: "v", haeryongPage: bad } }, readyState: "complete", getElementById() { return null; } }, configurable: true, writable: true });
    await import("./loader.ts?malformed=" + encodeURIComponent(bad) + "&" + crypto.randomUUID());
    assert.equal(received.filter((m) => m.type === "viewer.loaded").length, 0, "malformed metadata must not announce: " + bad);
  }
  // Valid U+FFFD is a filename character, not malformed UTF-8. Percent
  // literals, C1 controls and URI-looking text each decode exactly once.
  for (const name of ["%FF", "\\uFFFD.html", "\\u0080.html", "€.html", "a+%2F\\\\~&copy.html", "a\\r\\nb.html"]) {
    received.length = 0;
    Object.defineProperty(globalThis, "document", { value: { currentScript: { dataset: { haeryongDocument: "d", haeryongVersion: "v", haeryongPage: encodeURIComponent(name) } }, readyState: "complete", getElementById() { return null; } }, configurable: true, writable: true });
    await import("./loader.ts?literal=" + encodeURIComponent(name) + "&" + crypto.randomUUID());
    const loaded = received.find((m) => m.type === "viewer.loaded") as { page_path?: string } | undefined;
    assert.ok(loaded, "legitimate encoded path must announce");
    assert.equal(loaded.page_path, name);
  }
  for (const [name, descriptor] of originals) { if (descriptor) Object.defineProperty(globalThis, name, descriptor); else Reflect.deleteProperty(globalThis, name); }
});


test("region.focus answers with the observed result: missing element, focused element and modal-blocked element", async () => {
  const p = await page();
  try {
    p.connect(); await until(() => p.messages.some((m) => m.type === "viewer.ready"));
    const acks = () => p.messages.filter((m) => m.type === "region.focused");
    p.send("region.focus", { region_id: "missing" });
    await until(() => acks().length === 1);
    assert.deepEqual({ ...acks()[0]!.payload }, { region_id: "missing", found: false, focused: false });
    const doc = (globalThis as { document: { activeElement: unknown } }).document;
    const region: { hasAttribute(): boolean; setAttribute(): void; focus(): void; scrollIntoView(): void } = {
      hasAttribute: () => false, setAttribute() {}, scrollIntoView() {}, focus() { doc.activeElement = region; },
    };
    fakeRegions.set("overview", region);
    p.send("region.focus", { region_id: "overview" });
    await until(() => acks().length === 2);
    assert.equal(acks()[1]!.payload.found, true);
    assert.equal(acks()[1]!.payload.focused, true);
    const blocked: typeof region = { hasAttribute: () => false, setAttribute() {}, scrollIntoView() {}, focus() {} };
    fakeRegions.set("blocked", blocked);
    p.send("region.focus", { region_id: "blocked" });
    await until(() => acks().length === 3);
    assert.equal(acks()[2]!.payload.found, true);
    assert.equal(acks()[2]!.payload.focused, false);
  } finally { fakeRegions.clear(); p.close(); }
});

test("RF09-G actual loader defaults disabled, intercepts only enabled primary marked activation, and revokes on the live channel", async () => {
  const p = await page();
  try {
    p.connect(); await until(() => p.messages.length === 1);
    const click = (options: Record<string, unknown> = {}) => {
      let prevented = false;
      const attrs = new Map<string, string>([["href", "fallback.html"], ["data-haeryong-reference", "r/%2F +"]]);
      if (options.unmarked) attrs.delete("data-haeryong-reference");
      if (options.download) attrs.set("download", "");
      if (options.target) attrs.set("target", String(options.target));
      const anchor = { target: options.target ?? "", getAttribute(name: string) { return attrs.get(name) ?? null; }, hasAttribute(name: string) { return attrs.has(name); } };
      const event = { button: 0, ctrlKey: false, metaKey: false, shiftKey: false, altKey: false, ...options, target: { closest(selector: string) { return selector === "a[data-haeryong-reference]" ? attrs.has("data-haeryong-reference") ? anchor : null : selector === "a[target='_blank']" ? attrs.get("target") === "_blank" ? anchor : null : anchor; } }, get defaultPrevented() { return prevented; }, preventDefault() { prevented = true; } };
      for (const handler of p.handlers.get("click")!) handler(event);
      return prevented;
    };
    assert.equal(click(), false);
    p.send("reference.navigation", { enabled: false }); await pause(); assert.equal(click(), false);
    p.send("reference.navigation", { enabled: true }, { render_instance_id: crypto.randomUUID() }); await pause(); assert.equal(click(), false);
    p.send("reference.navigation", { enabled: true, url: "/settings" }); await pause(); assert.equal(click(), false);
    p.send("reference.navigation", { enabled: true }); await pause();
    for (const options of [{ ctrlKey: true }, { metaKey: true }, { shiftKey: true }, { altKey: true }, { button: 1 }, { target: "_blank" }, { target: "named" }, { unmarked: true }, { download: true }]) assert.equal(click(options), false);
    p.setBaseTarget("_blank"); assert.equal(click(), false); p.setBaseTarget(null);
    assert.equal(click(), true); await until(() => p.messages.some(message => message.type === "reference.requested"));
    assert.deepEqual(p.messages.filter(message => message.type === "reference.requested").map(message => message.payload), [{ reference_id: "r/%2F +" }]);
    p.send("reference.navigation", { enabled: false }); await pause(); assert.equal(click(), false);
    await pause(); assert.equal(p.messages.filter(message => message.type === "reference.requested").length, 1);
  } finally { p.close(); }
});

test("RF10 duplicate static region anchors never focus an arbitrary first element", async () => {
  const p = await page();
  try {
    p.connect(); await until(() => p.messages.length === 1);
    const doc = document as unknown as { querySelectorAll(): unknown[] };
    doc.querySelectorAll = () => [1, 2].map(() => ({ getAttribute(name: string) { return name === "id" ? "duplicate" : null; }, focus() { assert.fail("ambiguous anchor received focus"); } }));
    p.send("region.focus", { region_id: "duplicate" }); await until(() => p.messages.length === 2);
    assert.deepEqual(p.messages[1]!.payload, { region_id: "duplicate", found: false, focused: false });
  } finally { p.close(); }
});

test("TASK-017-02 opaque-sandbox loader strips capability prefix, requests parent open_tab, and hydrates relative nested iframes (N1)", async () => {
  const originals = new Map<string, PropertyDescriptor | undefined>();
  const names = ["window", "open", "parent", "scrollX", "scrollY", "location", "history", "document", "addEventListener", "fetch", "MutationObserver", "__haeryong"];
  for (const name of names) originals.set(name, Object.getOwnPropertyDescriptor(globalThis, name));

  const handlers = new Map<string, ((event: unknown) => void)[]>();
  const announcements: Record<string, unknown>[] = [];
  const fetched: string[] = [];
  let iframeWindowOpens = 0;
  const parent = { postMessage(message: Record<string, unknown>) { announcements.push(message); } };

  const relativeAttrs = new Map<string, string>([["src", "./diagrams/arch.html"]]);
  const relativeIframe = {
    tagName: "IFRAME",
    isConnected: true,
    srcdoc: "",
    hasAttribute(name: string) { return name === "srcdoc" ? this.srcdoc !== "" : relativeAttrs.has(name); },
    getAttribute(name: string) { return relativeAttrs.get(name) ?? null; },
    setAttribute(name: string, value: string) { relativeAttrs.set(name, value); },
    removeAttribute(name: string) { relativeAttrs.delete(name); },
  };
  const externalAttrs = new Map<string, string>([["src", "https://external.example/embed.html"]]);
  const externalIframe = {
    tagName: "IFRAME",
    isConnected: true,
    srcdoc: "",
    hasAttribute(name: string) { return name === "srcdoc" ? this.srcdoc !== "" : externalAttrs.has(name); },
    getAttribute(name: string) { return externalAttrs.get(name) ?? null; },
    setAttribute(name: string, value: string) { externalAttrs.set(name, value); },
    removeAttribute(name: string) { externalAttrs.delete(name); },
  };

  const token = "a".repeat(64);
  const href = `http://127.0.0.1:9270/r/${token}/pages/${encodeURIComponent("한글.html")}?x=1#sec`;
  const mockDocument = {
    currentScript: { dataset: { haeryongDocument: "doc-1", haeryongVersion: "ver-1", haeryongPage: encodeURIComponent("pages/한글.html") } },
    readyState: "complete" as const,
    baseURI: href,
    documentElement: null,
    activeElement: null,
    querySelector() { return null; },
    getElementById() { return null; },
    querySelectorAll(selector: string) { return selector === "iframe[src]" ? [relativeIframe, externalIframe] : []; },
  };
  const replacements: Record<string, unknown> = {
    window: globalThis,
    parent,
    scrollX: 0,
    scrollY: 0,
    open: () => { iframeWindowOpens++; return null; },
    // Opaque sandbox: location.origin is "null" while location.href carries the physical capability URL.
    location: {
      href,
      origin: "null",
      pathname: `/r/${token}/pages/${encodeURIComponent("한글.html")}`,
      search: "?x=1",
      hash: "#sec",
      replace() {},
    },
    history: { pushState() {}, replaceState() {} },
    document: mockDocument,
    addEventListener(name: string, handler: (event: unknown) => void) {
      const list = handlers.get(name) ?? [];
      list.push(handler);
      handlers.set(name, list);
    },
    fetch: async (url: string) => {
      fetched.push(url);
      return {
        ok: true,
        headers: { get(name: string) { return name.toLowerCase() === "content-type" ? "text/html; charset=utf-8" : null; } },
        async text() {
          return `<!doctype html><html><head><script src="/__haeryong/loader.js?__haeryong_loader=haeryong-loader-v3" data-haeryong-version="ver-1"></script><title>Arch</title></head><body><svg></svg></body></html>`;
        },
      };
    },
    MutationObserver: undefined,
  };
  for (const [name, value] of Object.entries(replacements)) {
    Object.defineProperty(globalThis, name, { value, configurable: true, writable: true });
  }

  const channel = new MessageChannel();
  const messages: Message[] = [];
  channel.port1.onmessage = ({ data }) => { messages.push(data as Message); };
  channel.port1.start();
  try {
    await import("./loader.ts?singleport=" + crypto.randomUUID());
    // Wait for N1 nested iframe hydration to complete.
    await until(() => relativeIframe.srcdoc !== "");
    assert.deepEqual(fetched, [`http://127.0.0.1:9270/r/${token}/pages/diagrams/arch.html`]);
    assert.equal(relativeAttrs.has("src"), false, "hydrated iframe must remove src");
    assert.ok(relativeIframe.srcdoc.includes(`<base href="http://127.0.0.1:9270/r/${token}/pages/diagrams/arch.html">`));
    assert.equal(relativeIframe.srcdoc.includes("/__haeryong/loader.js"), false, "nested srcdoc must strip injected loader");
    assert.equal(externalIframe.srcdoc, "", "cross-origin iframe must not be hydrated");

    // Capability prefix must be stripped from viewer.loaded location.navigation_path.
    const announcement = announcements[0]!;
    const loc = announcement.location as Record<string, unknown>;
    assert.equal(loc.navigation_path, "pages/한글.html");
    assert.equal(String(loc.navigation_path).includes(token), false);

    // Reject null parent origin and mismatched parent_origin; accept exact trusted parent once.
    const binding = { document_id: announcement.document_id, version_id: announcement.version_id, page_path: announcement.page_path, render_instance_id: announcement.render_instance_id };
    const messageHandler = handlers.get("message")![0]!;
    const bogusChannel = new MessageChannel();
    messageHandler({ source: parent, origin: "null", data: { type: "host.connect", announcement_id: announcement.announcement_id, binding }, ports: [bogusChannel.port2] });
    messageHandler({ source: parent, origin: "http://127.0.0.1:9270", data: { type: "host.connect", announcement_id: announcement.announcement_id, binding, parent_origin: "http://other.invalid" }, ports: [bogusChannel.port2] });
    bogusChannel.port1.close(); bogusChannel.port2.close();
    assert.equal(messages.length, 0);

    messageHandler({ source: parent, origin: "http://127.0.0.1:9270", data: { type: "host.connect", announcement_id: announcement.announcement_id, binding, parent_origin: "http://127.0.0.1:9270" }, ports: [channel.port2] });
    await until(() => messages.some((m) => m.type === "viewer.ready"));
    assert.equal(messages[0]!.payload.navigation_path, "pages/한글.html");

    // Duplicate host.connect with same announcement_id must be ignored (one-time handshake).
    const dupChannel = new MessageChannel();
    messageHandler({ source: parent, origin: "http://127.0.0.1:9270", data: { type: "host.connect", announcement_id: announcement.announcement_id, binding }, ports: [dupChannel.port2] });
    await pause();
    assert.equal(messages.filter((m) => m.type === "viewer.ready").length, 1);
    dupChannel.port1.close(); dupChannel.port2.close();

    // Enable logical route -> target="_blank" click sends reader.open_tab without capability token or iframe window.open.
    channel.port1.postMessage({ protocol_version: "1.0", ...binding, sequence: 1, type: "reader.logical_route", payload: { template: "http://127.0.0.1:9270/documents/doc-1/versions/ver-1" } });
    await pause();
    let prevented = false;
    const anchor = { target: "_blank", getAttribute(name: string) { return name === "href" ? "./second.html?tab=1#top" : null; }, hasAttribute() { return false; } };
    const clickEvent = {
      button: 0, ctrlKey: false, metaKey: false, shiftKey: false, altKey: false,
      target: { closest(selector: string) { return selector === "a[target='_blank']" || selector === "a" ? anchor : null; } },
      get defaultPrevented() { return prevented; },
      preventDefault() { prevented = true; },
    };
    for (const handler of handlers.get("click")!) handler(clickEvent);
    assert.equal(prevented, true);
    await until(() => messages.some((m) => m.type === "reader.open_tab"));
    const openTabMsg = messages.find((m) => m.type === "reader.open_tab")!;
    assert.deepEqual(openTabMsg.payload, { page_path: "pages/second.html", page_query: "tab=1", page_fragment: "top" });
    assert.equal(JSON.stringify(openTabMsg).includes(token), false);
    assert.equal(iframeWindowOpens, 0, "logical Reader new tab must be opened by trusted parent, not iframe window.open");
  } finally {
    for (const handler of handlers.get("pagehide") ?? []) handler({});
    channel.port1.close();
    channel.port2.close();
    for (const [name, descriptor] of originals) {
      if (descriptor) Object.defineProperty(globalThis, name, descriptor);
      else Reflect.deleteProperty(globalThis, name);
    }
  }
});

test("F-03/F-04/F-07: loader proves session_id+session_proof from boot, scrubs 8x+ nested tokens, relinquishes ownership on author srcdoc replacement, and cancels stale mid-fetch hydration", async () => {
  const token = "f07a0123456789abcdef0123456789abcdef0123456789abcdef0123456789ab";
  const expectedProof = createHash("sha256").update("haeryong.viewer.session.v1:" + token).digest("hex");
  const handlers = new Map<string, ((event: unknown) => void)[]>();
  const posted: { message: Record<string, unknown>; target: string }[] = [];
  const fetched: string[] = [];
  let mutationCallback: ((records: unknown[]) => void) | null = null;
  let releaseDelayedFetch: ((body: string) => void) | null = null;
  const makeIframe = (attrs: Record<string, string>) => {
    const map = new Map<string, string>(Object.entries(attrs));
    const el: Record<string, unknown> = {
      tagName: "IFRAME",
      isConnected: true,
      hasAttribute(k: string) { return map.has(k); },
      getAttribute(k: string) { return map.get(k) ?? null; },
      setAttribute(k: string, v: string) { map.set(k, v); },
      removeAttribute(k: string) { map.delete(k); },
      get srcdoc() { return map.get("srcdoc") ?? ""; },
      set srcdoc(v: string) { map.set("srcdoc", v); },
    };
    return el;
  };
  const dynamicIframe = makeIframe({ src: "./diagrams/a.html" });
  const authorSrcdocIframe = makeIframe({ src: "./diagrams/a.html", srcdoc: "<p>author owned</p>" });
  const raceSrcdocIframe = makeIframe({ src: "./diagrams/slow-srcdoc.html" });
  const raceSrcChangeIframe = makeIframe({ src: "./diagrams/slow-src.html" });

  let nested8 = `/r/${token}/x`;
  for (let i = 0; i < 8; i++) nested8 = encodeURIComponent(nested8);

  const parent = { postMessage(message: Record<string, unknown>, target: string) { posted.push({ message, target }); } };
  const fakeWindow = {
    parent,
    open: () => null,
    addEventListener(type: string, listener: (event: unknown) => void) {
      handlers.set(type, [...(handlers.get(type) ?? []), listener]);
    },
  };
  const fakeDoc = {
    readyState: "complete",
    baseURI: `http://127.0.0.1:9270/r/${token}/pages/index.html`,
    currentScript: { dataset: { haeryongDocument: "doc-f07", haeryongVersion: "ver-f07", haeryongPage: "pages/index.html", haeryongSession: "sess-bound-42" } },
    documentElement: { scrollHeight: 100, clientHeight: 100 },
    addEventListener() {},
    querySelector() { return null; },
    querySelectorAll(selector: string) {
      if (selector === "iframe[src]") return [dynamicIframe, authorSrcdocIframe];
      return [];
    },
  };
  const fakeLocation = {
    origin: "null",
    href: `http://127.0.0.1:9270/r/${token}/pages/index.html`,
    pathname: `/r/${token}/pages/index.html`,
    search: `?leak=${nested8}`,
    hash: `#/r/${token}/p`,
  };
  const delayedResolvers = new Map<string, (body: string) => void>();
  const fakeFetch = async (url: string) => {
    fetched.push(url);
    if (url.includes("slow-")) {
      const body = await new Promise<string>((resolve) => {
        delayedResolvers.set(url, resolve);
        releaseDelayedFetch = resolve;
      });
      return { ok: true, headers: { get: () => "text/html; charset=utf-8" }, text: async () => body };
    }
    const body = url.endsWith("b.html") ? "<!doctype html><head></head><body>diagram-B</body>" : "<!doctype html><head></head><body>diagram-A</body>";
    return { ok: true, headers: { get: () => "text/html; charset=utf-8" }, text: async () => body };
  };
  class FakeMutationObserver {
    constructor(cb: (records: unknown[]) => void) { mutationCallback = cb; }
    observe() {}
    disconnect() {}
  }

  const originals = new Map<string, PropertyDescriptor | undefined>();
  const install = (name: string, value: unknown) => {
    originals.set(name, Object.getOwnPropertyDescriptor(globalThis, name));
    Object.defineProperty(globalThis, name, { value, configurable: true, writable: true });
  };
  install("window", fakeWindow);
  install("parent", parent);
  install("document", fakeDoc);
  install("location", fakeLocation);
  install("fetch", fakeFetch);
  install("MutationObserver", FakeMutationObserver);
  install("scrollX", 0);
  install("scrollY", 0);
  install("addEventListener", fakeWindow.addEventListener);

  const channel = new MessageChannel();
  const messages: Record<string, unknown>[] = [];
  channel.port1.onmessage = ({ data }) => messages.push(data);
  channel.port1.start();
  try {
    await import(`./loader.ts?f03f04f07=${crypto.randomUUID()}`);
    await until(() => String(dynamicIframe.srcdoc).includes("diagram-A"));
    assert.equal(authorSrcdocIframe.srcdoc, "<p>author owned</p>", "author-provided srcdoc must not be overwritten");
    assert.equal((dynamicIframe.getAttribute as (k: string) => string | null)("data-haeryong-hydrated-src"), `http://127.0.0.1:9270/r/${token}/pages/diagrams/a.html`);

    // F-07a: dynamically changing src on a loader-managed iframe re-hydrates to diagram-B.
    (dynamicIframe.setAttribute as (k: string, v: string) => void)("src", "./diagrams/b.html");
    mutationCallback!([{ type: "attributes", attributeName: "src", target: dynamicIframe }]);
    await until(() => String(dynamicIframe.srcdoc).includes("diagram-B"));
    assert.equal((dynamicIframe.getAttribute as (k: string) => string | null)("data-haeryong-hydrated-src"), `http://127.0.0.1:9270/r/${token}/pages/diagrams/b.html`);
    assert.equal(fetched.length, 2);

    // F-07a2: switching loader-managed iframe src to about:blank or external URL clears loader-owned srcdoc without touching author srcdoc.
    (dynamicIframe.setAttribute as (k: string, v: string) => void)("src", "about:blank");
    mutationCallback!([{ type: "attributes", attributeName: "src", target: dynamicIframe }]);
    assert.equal((dynamicIframe.hasAttribute as (k: string) => boolean)("srcdoc"), false, "switching to about:blank must clear loader-owned srcdoc");
    assert.equal((dynamicIframe.getAttribute as (k: string) => string | null)("data-haeryong-hydrated-src"), null);
    // Re-hydrate again, then switch to an external URL.
    (dynamicIframe.setAttribute as (k: string, v: string) => void)("src", "./diagrams/a.html");
    mutationCallback!([{ type: "attributes", attributeName: "src", target: dynamicIframe }]);
    await until(() => String(dynamicIframe.srcdoc).includes("diagram-A"));
    (dynamicIframe.setAttribute as (k: string, v: string) => void)("src", "https://example.com/");
    mutationCallback!([{ type: "attributes", attributeName: "src", target: dynamicIframe }]);
    assert.equal((dynamicIframe.hasAttribute as (k: string) => boolean)("srcdoc"), false, "switching to external URL must clear loader-owned srcdoc");
    assert.equal((dynamicIframe.getAttribute as (k: string) => string | null)("data-haeryong-hydrated-src"), null);
    // Switching src on an author-owned srcdoc iframe must leave author srcdoc untouched.
    (authorSrcdocIframe.setAttribute as (k: string, v: string) => void)("src", "about:blank");
    mutationCallback!([{ type: "attributes", attributeName: "src", target: authorSrcdocIframe }]);
    assert.equal(authorSrcdocIframe.srcdoc, "<p>author owned</p>", "author-owned srcdoc must remain untouched on src=about:blank");
    // Re-hydrate dynamicIframe once more before testing author srcdoc replacement below.
    (dynamicIframe.setAttribute as (k: string, v: string) => void)("src", "./diagrams/b.html");
    mutationCallback!([{ type: "attributes", attributeName: "src", target: dynamicIframe }]);
    await until(() => String(dynamicIframe.srcdoc).includes("diagram-B"));
    const fetchedBeforeAuthorTakeover = fetched.length;

    // F-07b: once authored script replaces iframe.srcdoc, loader relinquishes ownership so a later src change preserves author srcdoc.
    dynamicIframe.srcdoc = "<p>author replaced after hydration</p>";
    mutationCallback!([{ type: "attributes", attributeName: "srcdoc", target: dynamicIframe }]);
    assert.equal((dynamicIframe.getAttribute as (k: string) => string | null)("data-haeryong-hydrated-src"), null);
    (dynamicIframe.setAttribute as (k: string, v: string) => void)("src", "./diagrams/a.html");
    mutationCallback!([{ type: "attributes", attributeName: "src", target: dynamicIframe }]);
    await pause();
    assert.equal(dynamicIframe.srcdoc, "<p>author replaced after hydration</p>", "author-replaced srcdoc must not be overwritten on subsequent src mutation");
    assert.equal(fetched.length, fetchedBeforeAuthorTakeover);

    // F-07c: mid-fetch author srcdoc write aborts applying stale fetch result.
    mutationCallback!([{ type: "childList", addedNodes: [raceSrcdocIframe] }]);
    await until(() => delayedResolvers.has(`http://127.0.0.1:9270/r/${token}/pages/diagrams/slow-srcdoc.html`));
    raceSrcdocIframe.srcdoc = "<p>author wrote mid-fetch</p>";
    delayedResolvers.get(`http://127.0.0.1:9270/r/${token}/pages/diagrams/slow-srcdoc.html`)!("<!doctype html><head></head><body>stale-fetch</body>");
    await pause();
    assert.equal(raceSrcdocIframe.srcdoc, "<p>author wrote mid-fetch</p>");

    // F-07d: mid-fetch src change to external/different URL aborts applying stale fetch result.
    mutationCallback!([{ type: "childList", addedNodes: [raceSrcChangeIframe] }]);
    await until(() => delayedResolvers.has(`http://127.0.0.1:9270/r/${token}/pages/diagrams/slow-src.html`));
    (raceSrcChangeIframe.setAttribute as (k: string, v: string) => void)("src", "https://external.example/new.html");
    delayedResolvers.get(`http://127.0.0.1:9270/r/${token}/pages/diagrams/slow-src.html`)!("<!doctype html><head></head><body>stale-src-fetch</body>");
    await pause();
    assert.equal(raceSrcChangeIframe.srcdoc, "");
    void releaseDelayedFetch;

    // F-04: initial viewer.loaded carries server-bound session_id + capability-derived session_proof.
    const announcement = posted[0]!.message;
    assert.equal(announcement.session_id, "sess-bound-42");
    assert.equal(announcement.session_proof, expectedProof);
    assert.equal((announcement.location as Record<string, unknown>).page_query, "");
    assert.equal((announcement.location as Record<string, unknown>).page_fragment, "");
    const binding = { document_id: "doc-f07", version_id: "ver-f07", page_path: "pages/index.html", render_instance_id: announcement.render_instance_id };
    const messageHandler = handlers.get("message")![0]!;

    // Loader rejects host.connect carrying a mismatched session_id (never adopts/parrots parent session_id).
    const bogusChannel = new MessageChannel();
    messageHandler({
      source: parent,
      origin: "http://127.0.0.1:9270",
      data: { type: "host.connect", announcement_id: announcement.announcement_id, binding, parent_origin: "http://127.0.0.1:9270", session_id: "sess-attacker" },
      ports: [bogusChannel.port2],
    });
    await pause();
    assert.equal(messages.length, 0);
    bogusChannel.port1.close();
    bogusChannel.port2.close();

    // Matching session_id succeeds.
    messageHandler({
      source: parent,
      origin: "http://127.0.0.1:9270",
      data: { type: "host.connect", announcement_id: announcement.announcement_id, binding, parent_origin: "http://127.0.0.1:9270", session_id: "sess-bound-42" },
      ports: [channel.port2],
    });
    await until(() => messages.some((m) => m.type === "viewer.ready"));
    assert.equal(messages[0]!.session_id, "sess-bound-42");

    // Host message with wrong session_id is ignored; matching session_id enables logical route.
    channel.port1.postMessage({ protocol_version: "1.0", ...binding, session_id: "sess-wrong", sequence: 1, type: "reader.logical_route", payload: { template: "http://127.0.0.1:9270/documents/doc-f07/versions/ver-f07" } });
    await pause();
    channel.port1.postMessage({ protocol_version: "1.0", ...binding, session_id: "sess-bound-42", sequence: 1, type: "reader.logical_route", payload: { template: "http://127.0.0.1:9270/documents/doc-f07/versions/ver-f07" } });
    await pause();

    // F-03: reader.open_tab scrubs 8x nested encoded token from query/fragment.
    let prevented = false;
    const anchor = {
      target: "_blank",
      getAttribute(name: string) { return name === "href" ? `./other.html?ret=${nested8}#${nested8}` : null; },
      hasAttribute() { return false; },
    };
    const clickEvent = {
      button: 0, ctrlKey: false, metaKey: false, shiftKey: false, altKey: false,
      target: { closest(selector: string) { return selector === "a[target='_blank']" || selector === "a" ? anchor : null; } },
      get defaultPrevented() { return prevented; },
      preventDefault() { prevented = true; },
    };
    for (const handler of handlers.get("click")!) handler(clickEvent);
    await until(() => messages.some((m) => m.type === "reader.open_tab"));
    const openTab = messages.find((m) => m.type === "reader.open_tab")!;
    assert.equal(openTab.session_id, "sess-bound-42");
    assert.deepEqual(openTab.payload, { page_path: "pages/other.html", page_query: "", page_fragment: "" });
  } finally {
    for (const handler of handlers.get("pagehide") ?? []) handler({});
    channel.port1.close();
    channel.port2.close();
    for (const [name, descriptor] of originals) {
      if (descriptor) Object.defineProperty(globalThis, name, descriptor);
      else Reflect.deleteProperty(globalThis, name);
    }
  }
});
