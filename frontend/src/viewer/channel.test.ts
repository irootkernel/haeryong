import { test } from "node:test";
import assert from "node:assert/strict";
import { featureEnabled } from "../app/screens/library-data.ts";
import { ViewerChannel, computeSessionProof, containsCapabilityToken, extractCapabilityToken, sanitizeLogicalParam, type DisplayContext, type PageBinding } from "./channel.ts";
import type { ContextTransferHost } from "./context-transfer.ts";

const page = { document_id: "document", version_id: "version", page_path: "pages/한글.html" };
const origin = "http://127.0.0.1:9281";
const wait = () => new Promise((resolve) => setTimeout(resolve, 5));
async function until(check: () => boolean) { for (let i = 0; i < 200; i++) { if (check()) return; await wait(); } assert.fail("page channel did not settle"); }

function fixture(verify: (ref: string) => Promise<boolean> = async () => false) {
  let child: MessagePort | null = null;
  let active = true, ready = 0, transfers = 0;
  const display: DisplayContext[] = [], errors: string[] = [];
  const requested: string[] = [], outgoing: { type: string; payload: DisplayContext }[] = [];
  const connections: unknown[] = [];
  const frame = { postMessage(message: unknown, target: string, ports: MessagePort[]) {
    assert.equal(target, origin); connections.push(message); child = ports[0]!; child.onmessage = ({ data }) => outgoing.push(data); child.start();
  } } as unknown as Window;
  const host = new ViewerChannel({ frame, origin, page, guard() { if (!active) throw new Error("authority replaced"); }, contexts(_binding, guard) {
    return { async acceptsEcho(ref: string) { return verify(ref); }, async handle() { guard(); transfers++; return { type: "context.transfer.ack", payload: { transfer_id: "transfer", next_offset: 0, credit_bytes: 65536 } }; } } as unknown as ContextTransferHost;
  }, ready() { ready++; }, display(_type, payload) { display.push(payload); }, error(code) { errors.push(code); } });
  const binding: PageBinding = { ...page, render_instance_id: crypto.randomUUID() };
  const announcement = { type: "viewer.loaded", announcement_id: crypto.randomUUID(), session_id: "sess-opaque-1", ...binding };
  const connect = () => host.accept({ source: frame, origin, data: announcement });
  let sequence = 0;
  const send = (type: string, payload: DisplayContext = {}, override: DisplayContext = {}) => child!.postMessage({ protocol_version: "1.0", ...binding, sequence: ++sequence, type, payload, ...override });
  return { requested, outgoing, gate(features?: Record<string, boolean>) { host.referenceNavigation(featureEnabled(features, "references") ? id => requested.push(id) : undefined); }, host, frame, binding, announcement, connections, display, errors, connect, send, counts: () => ({ ready, transfers }), deactivate() { active = false; }, close() { host.dispose(); child?.close(); } };
}


test("unpublished display handshake has no context or personal transfer host", async () => {
  let child: MessagePort | null = null, ready = 0;
  const outgoing: { type: string; payload: DisplayContext }[] = [], display: DisplayContext[] = [];
  const frame = { postMessage(_message: unknown, target: string, ports: MessagePort[]) {
    assert.equal(target, origin); child = ports[0]!; child.onmessage = ({ data }) => outgoing.push(data); child.start();
  } } as unknown as Window;
  const host = new ViewerChannel({ frame, origin, page, guard() {}, ready() { ready++; host.referenceNavigation(); },
    display(_type, payload) { display.push(payload); }, error(code) { assert.fail(code); } });
  const binding = { ...page, render_instance_id: crypto.randomUUID() };
  try {
    host.accept({ source: frame, origin, data: { type: "viewer.loaded", announcement_id: crypto.randomUUID(), ...binding } });
    const send = (sequence: number, type: string, payload: DisplayContext) => child!.postMessage({ protocol_version: "1.0", ...binding, sequence, type, payload });
    send(1, "viewer.ready", { profile: "html_js_v1" }); await until(() => ready === 1 && outgoing.length === 1);
    assert.deepEqual(outgoing[0], { ...outgoing[0], type: "reference.navigation", payload: { enabled: false } });
    send(2, "context.transfer.begin", { transfer_id: "forged" });
    send(3, "state.changed", { context_ref: "foreign" });
    send(4, "state.changed", { state: "ordinary display" }); await until(() => display.length === 1);
    await wait(); assert.equal(outgoing.length, 1); assert.equal(display[0]!.state, "ordinary display");
  } finally { host.dispose(); (child as MessagePort | null)?.close(); }
});

test("window handshake requires the exact frame, origin and immutable page before assigning a private port", async () => {
  const f = fixture();
  try {
    assert.equal(f.host.accept({ source: {} as Window, origin, data: f.announcement }), false);
    assert.equal(f.host.accept({ source: f.frame, origin: "http://127.0.0.1:9282", data: f.announcement }), false);
    assert.equal(f.host.accept({ source: f.frame, origin, data: { ...f.announcement, page_path: "different.html" } }), false);
    assert.equal(f.connections.length, 0);
    assert.equal(f.connect(), true); assert.equal(f.connect(), true); assert.equal(f.connections.length, 1);
    f.send("viewer.ready", { profile: "html_js_v1" }); await until(() => f.counts().ready === 1);
    f.send("state.changed", { page_query: "q=%23", page_fragment: "region" }); await until(() => f.display.length === 1);
    assert.equal(f.display[0]!.page_query, "q=%23");
  } finally { f.close(); }
});

test("region.focused carries only the typed honest result and never a dispatch ack or upgrade", async () => {
  const f = fixture();
  try {
    f.connect();
    f.send("viewer.ready", { profile: "html_js_v1" }); await until(() => f.counts().ready === 1);
    f.send("region.focused", { region_id: "overview", found: true, focused: false });
    await until(() => f.display.length === 1);
    assert.equal(f.display[0]!.region_id, "overview");
    assert.equal(f.display[0]!.found, true);
    assert.equal(f.display[0]!.focused, false);
    // Missing region_id is not a typed region message and is ignored.
    f.send("region.focused", { found: true, focused: true });
    await wait();
    assert.equal(f.display.length, 1);
    // A disposed channel's port is closed: even a well-formed stale ack from
    // the old page cannot reach display after disposal.
    f.host.dispose();
    f.send("region.focused", { region_id: "stale", found: true, focused: true });
    await wait();
    assert.equal(f.display.length, 1);
  } finally { f.close(); }
});

test("forged management calls, buffers, wrong binding and stale sequence cannot update display or dispatch staging", async () => {
  const f = fixture();
  try {
    f.connect(); f.send("context.transfer.begin", { transfer_id: "transfer", media_type: "application/json" });
    f.send("viewer.ready", { profile: "html_js_v1" }); await until(() => f.counts().ready === 1);
    for (const type of ["review.complete", "delete", "policy.set", "fetch", "native.call"]) f.send(type, { target: "/api/v1/documents/document" });
    f.send("state.changed", { state: new ArrayBuffer(8) });
    f.send("state.changed", {}, { document_id: "another-document" });
    f.send("state.changed", {}, { render_instance_id: crypto.randomUUID() });
    f.send("state.changed", {}, { sequence: 1 });
    f.send("state.changed", { context_ref: "foreign-ref" });
    await wait(); await wait();
    assert.equal(f.display.length, 0); assert.equal(f.counts().transfers, 0);
    const state = Object.fromEntries(Array.from({ length: 1000 }, (_, i) => [`field${i}`, "한글".repeat(100)]));
    f.send("state.changed", { state }); await until(() => f.display.length === 1);
    assert.deepEqual(f.display[0]!.state, state);
    f.send("context.transfer.begin", { transfer_id: "transfer", media_type: "application/json" }); await until(() => f.counts().transfers === 1);
    f.host.dispose(); f.send("context.transfer.begin", { transfer_id: "transfer", media_type: "application/json" }); await wait();
    assert.equal(f.counts().transfers, 1);
  } finally { f.close(); }
});

test("late verified echoes cannot replace newer display state or survive channel disposal", async () => {
  let release: ((accepted: boolean) => void) | undefined;
  const f = fixture(() => new Promise<boolean>((resolve) => { release = resolve; }));
  try {
    f.connect(); f.send("viewer.ready", { profile: "html_js_v1" }); await until(() => f.counts().ready === 1);
    f.send("state.changed", { context_ref: "old-ref" }); await until(() => !!release);
    f.send("state.changed", { state: { latest: true } }); await until(() => f.display.length === 1);
    release!(true); await wait(); assert.equal(f.display.length, 1);
    release = undefined;
    f.send("state.changed", { context_ref: "other-ref" }); await until(() => !!release);
    f.host.dispose(); release!(true); await wait(); assert.equal(f.display.length, 1);
  } finally { f.close(); }
});

test("RF09-G channel ignores fabricated reference requests when absent/false and closes dispatch on live capability loss", async () => {
  for (const features of [undefined, {}, { references: false }, { references: true }] as (Record<string, boolean> | undefined)[]) {
    const f = fixture();
    try {
      f.connect(); f.send("viewer.ready", { profile: "html_js_v1" }); await until(() => f.counts().ready === 1);
      f.gate(features); await until(() => f.outgoing.length === 1);
      assert.deepEqual(f.outgoing[0]!.payload, { enabled: features?.references === true });
      f.send("reference.requested", { reference_id: "r" }); await wait();
      assert.deepEqual(f.requested, features?.references === true ? ["r"] : []);
      f.send("reference.requested", { reference_id: "forged", url: "/settings" }); await wait(); assert.equal(f.requested.length, features?.references === true ? 1 : 0);
      if (features?.references === true) {
        f.gate({ references: false }); await until(() => f.outgoing.length === 2);
        assert.deepEqual(f.outgoing[1]!.payload, { enabled: false });
        f.send("reference.requested", { reference_id: "stale" }); await wait(); assert.deepEqual(f.requested, ["r"]);
      }
    } finally { f.close(); }
  }
});

test("TASK-017-02 opaque null-origin channel separates outbound '*' from inbound 'null', rejects late/replayed/nested messages, and validates reader.open_tab", async () => {
  let child: MessagePort | null = null;
  let ready = 0;
  const targets: string[] = [];
  const connects: Record<string, unknown>[] = [];
  const openedTabs: { page_path: string; page_query: string; page_fragment: string }[] = [];
  const frame = {
    postMessage(message: Record<string, unknown>, target: string, ports: MessagePort[]) {
      targets.push(target);
      connects.push(message);
      child = ports[0]!;
      child.start();
    },
  } as unknown as Window;
  const nestedFrame = {} as Window;
  const host = new ViewerChannel({
    frame,
    origin: "null",
    targetOrigin: "*",
    parentOrigin: "http://127.0.0.1:9270",
    sessionId: "sess-opaque-1",
    page,
    guard() {},
    ready() { ready++; },
    display() {},
    error(code) { assert.fail(code); },
    openTab(target) { openedTabs.push(target); },
  });
  const binding: PageBinding = { ...page, render_instance_id: crypto.randomUUID() };
  const announcement = { type: "viewer.loaded", announcement_id: crypto.randomUUID(), session_id: "sess-opaque-1", ...binding };
  try {
    // Reject non-null origin and nested frame source.
    assert.equal(host.accept({ source: frame, origin: "http://127.0.0.1:9270", data: announcement }), false);
    assert.equal(host.accept({ source: nestedFrame, origin: "null", data: announcement }), false);
    // Accept opaque null-origin announcement from exact iframe.
    assert.equal(host.accept({ source: frame, origin: "null", data: announcement }), true);
    assert.deepEqual(targets, ["*"]);
    assert.equal(connects[0]!.parent_origin, "http://127.0.0.1:9270");
    assert.equal(connects[0]!.session_id, "sess-opaque-1");
    let seq = 0;
    const send = (type: string, payload: DisplayContext, sid = "sess-opaque-1") =>
      child!.postMessage({ protocol_version: "1.0", ...binding, session_id: sid, sequence: ++seq, type, payload });
    // Mismatched session_id on viewer.ready must be ignored.
    send("viewer.ready", { profile: "html_js_v1" }, "sess-wrong");
    await new Promise((resolve) => setTimeout(resolve, 20));
    assert.equal(ready, 0);
    // Exact session_id succeeds.
    send("viewer.ready", { profile: "html_js_v1" });
    await until(() => ready === 1);
    // Reject unsafe or extra-field reader.open_tab payloads.
    send("reader.open_tab", { page_path: "/r/tok/secret.html", page_query: "", page_fragment: "" });
    send("reader.open_tab", { page_path: "../escape.html", page_query: "", page_fragment: "" });
    send("reader.open_tab", { page_path: "https://evil.example/x", page_query: "", page_fragment: "" });
    send("reader.open_tab", { page_path: "pages/ok.html", page_query: "", page_fragment: "", extra: "forbidden" });
    // Accept clean logical target metadata only.
    send("reader.open_tab", { page_path: "pages/next.html", page_query: "a=1", page_fragment: "h2" });
    await until(() => openedTabs.length === 1);
    assert.deepEqual(openedTabs, [{ page_path: "pages/next.html", page_query: "a=1", page_fragment: "h2" }]);
    // Reject late bootstrap after dispose.
    host.dispose();
    const lateAnnouncement = { type: "viewer.loaded", announcement_id: crypto.randomUUID(), ...binding };
    assert.equal(host.accept({ source: frame, origin: "null", data: lateAnnouncement }), false);
  } finally {
    host.dispose();
    (child as MessagePort | null)?.close();
  }
});

test("F-03 strips raw and arbitrary nested percent-encoded active capability tokens (failing closed past bound)", async () => {
  const token = "deadbeef0123456789abcdef0123456789abcdef0123456789abcdef01234567";
  assert.equal(extractCapabilityToken(`/r/${token}/`), token);
  assert.equal(extractCapabilityToken(`/rd/${token}/`), token);
  assert.equal(containsCapabilityToken(`return=/r/${token}/a.html`, token), true);
  assert.equal(containsCapabilityToken(`return=${encodeURIComponent(`/r/${token}/a.html`)}`, token), true);
  assert.equal(containsCapabilityToken(`return=${encodeURIComponent(encodeURIComponent(token))}`, token), true);
  // 8x nested percent-encoding (exceeds old 6-pass cap).
  let nested8 = `/r/${token}/a.html`;
  for (let i = 0; i < 8; i++) nested8 = encodeURIComponent(nested8);
  assert.equal(containsCapabilityToken(`return=${nested8}`, token), true);
  assert.equal(sanitizeLogicalParam(`return=${nested8}`, token), "");
  // Non-convergent 70x nested percent-encoding fails closed.
  let nested70 = "clean-value";
  for (let i = 0; i < 70; i++) nested70 = encodeURIComponent("%" + nested70);
  assert.equal(containsCapabilityToken(`return=${nested70}`, token), true);
  assert.equal(sanitizeLogicalParam(`return=${nested70}`, token), "");
  assert.equal(sanitizeLogicalParam(`return=${encodeURIComponent(`/rd/${token}/x`)}`, token), "");
  assert.equal(sanitizeLogicalParam("tab=1&filter=clean", token), "tab=1&filter=clean");
  assert.equal(sanitizeLogicalParam("ratio=100%&q=%23", token), "ratio=100%&q=%23");

  let child: MessagePort | null = null;
  const readyPayloads: DisplayContext[] = [];
  const locations: Record<string, unknown>[] = [];
  const tabs: { page_path: string; page_query: string; page_fragment: string }[] = [];
  const frame = {
    postMessage(_msg: unknown, _target: string, ports: MessagePort[]) {
      child = ports[0]!;
      child.start();
    },
  } as unknown as Window;
  const host = new ViewerChannel({
    frame,
    origin: "null",
    targetOrigin: "*",
    sessionId: "sess-scrub",
    capabilityToken: token,
    page,
    guard() {},
    ready(p) { readyPayloads.push(p); },
    display() {},
    location(r) { locations.push(r); },
    openTab(t) { tabs.push(t); },
    error(code) { assert.fail(code); },
  });
  const binding: PageBinding = { ...page, render_instance_id: crypto.randomUUID() };
  try {
    assert.equal(host.accept({ source: frame, origin: "null", data: { type: "viewer.loaded", announcement_id: crypto.randomUUID(), session_id: "sess-scrub", session_proof: computeSessionProof(token), ...binding } }), true);
    let seq = 0;
    const send = (type: string, payload: DisplayContext) =>
      child!.postMessage({ protocol_version: "1.0", ...binding, session_id: "sess-scrub", sequence: ++seq, type, payload });
    send("viewer.ready", { profile: "html_js_v1", page_path: page.page_path, page_query: `next=${nested8}`, page_fragment: token });
    await until(() => readyPayloads.length === 1);
    assert.equal(readyPayloads[0]!.page_query, "");
    assert.equal(readyPayloads[0]!.page_fragment, "");
    send("viewer.location", { page_path: page.page_path, page_query: `leak=${encodeURIComponent(encodeURIComponent(token))}`, page_fragment: "clean-frag" });
    await until(() => locations.length === 1);
    assert.equal(locations[0]!.page_query, "");
    assert.equal(locations[0]!.page_fragment, "clean-frag");
    send("reader.open_tab", { page_path: `pages/${token}.html`, page_query: "ok=1", page_fragment: "h" });
    send("reader.open_tab", { page_path: "pages/next.html", page_query: `ret=${nested8}`, page_fragment: encodeURIComponent(token) });
    await until(() => tabs.length === 1);
    assert.deepEqual(tabs, [{ page_path: "pages/next.html", page_query: "", page_fragment: "" }]);
  } finally {
    host.dispose();
    (child as MessagePort | null)?.close();
  }
});

test("F-04 requires independent session_id and session_proof on initial viewer.loaded and preserves seenAnnouncements across A -> B -> A swaps", async () => {
  const token = "f04a0123456789abcdef0123456789abcdef0123456789abcdef0123456789ab";
  const proof = computeSessionProof(token);
  const ports: MessagePort[] = [];
  let readyCount = 0;
  const frame = {
    postMessage(_msg: unknown, _target: string, transferred: MessagePort[]) {
      ports.push(transferred[0]!);
      transferred[0]!.start();
    },
  } as unknown as Window;
  const seen = new Set<string>();
  const mkChannel = () => new ViewerChannel({
    frame,
    origin: "null",
    targetOrigin: "*",
    sessionId: "sess-active",
    capabilityToken: token,
    seenAnnouncements: seen,
    page,
    guard() {},
    ready() { readyCount++; },
    display() {},
    error(code) { assert.fail(code); },
  });
  const annA = crypto.randomUUID(), annB = crypto.randomUUID();
  const bindA: PageBinding = { ...page, render_instance_id: crypto.randomUUID() };
  const bindB: PageBinding = { ...page, render_instance_id: crypto.randomUUID() };
  const missingSessionEvent = { source: frame, origin: "null", data: { type: "viewer.loaded", announcement_id: crypto.randomUUID(), session_proof: proof, ...bindA } };
  const badSessionEvent = { source: frame, origin: "null", data: { type: "viewer.loaded", announcement_id: crypto.randomUUID(), session_id: "sess-foreign", session_proof: proof, ...bindA } };
  const missingProofEvent = { source: frame, origin: "null", data: { type: "viewer.loaded", announcement_id: crypto.randomUUID(), session_id: "sess-active", ...bindA } };
  const badProofEvent = { source: frame, origin: "null", data: { type: "viewer.loaded", announcement_id: crypto.randomUUID(), session_id: "sess-active", session_proof: "0".repeat(64), ...bindA } };
  const eventA = { source: frame, origin: "null", data: { type: "viewer.loaded", announcement_id: annA, session_id: "sess-active", session_proof: proof, ...bindA } };
  const eventB = { source: frame, origin: "null", data: { type: "viewer.loaded", announcement_id: annB, session_id: "sess-active", session_proof: proof, ...bindB } };

  const chA = mkChannel();
  // Attacker iframe omitting or forging session_id or session_proof never receives host.connect / MessagePort.
  assert.equal(chA.accept(missingSessionEvent), false);
  assert.equal(chA.accept(badSessionEvent), false);
  assert.equal(chA.accept(missingProofEvent), false);
  assert.equal(chA.accept(badProofEvent), false);
  assert.equal(ports.length, 0);
  assert.equal(readyCount, 0);

  // Genuine iframe proves session_id + session_proof on initial viewer.loaded.
  assert.equal(chA.accept(eventA), true);
  assert.equal(ports.length, 1);
  assert.equal(seen.has(annA), true);

  // Swap to channel B while sharing the session-scoped seenAnnouncements set.
  chA.dispose();
  const chB = mkChannel();
  assert.equal(chB.accept(eventB), true);
  assert.equal(seen.has(annB), true);

  // Replaying A against active channel B (or a fresh channel sharing seen) must be rejected without disposing B.
  assert.equal(chB.accept(eventA), false);
  const chC = mkChannel();
  assert.equal(chC.accept(eventA), false);

  // Channel B stays alive and reaches ready.
  ports[1]!.postMessage({ protocol_version: "1.0", ...bindB, session_id: "sess-active", sequence: 1, type: "viewer.ready", payload: { profile: "html_js_v1" } });
  await until(() => readyCount === 1);

  chB.dispose();
  chC.dispose();
  for (const p of ports) p.close();
});

test("F-04 fails closed when contentBaseUrl is malformed or mismatches explicit capabilityToken", () => {
  const validToken = "f04b0123456789abcdef0123456789abcdef0123456789abcdef0123456789ab";
  const otherToken = "f04c0123456789abcdef0123456789abcdef0123456789abcdef0123456789ab";
  const validProof = computeSessionProof(validToken);
  const ports: MessagePort[] = [];
  const frame = {
    postMessage(_msg: unknown, _target: string, transferred: MessagePort[]) {
      ports.push(transferred[0]!);
      transferred[0]!.start();
    },
  } as unknown as Window;
  const bind: PageBinding = { ...page, render_instance_id: crypto.randomUUID() };
  const proofless = { source: frame, origin: "null", data: { type: "viewer.loaded", announcement_id: crypto.randomUUID(), session_id: "sess-malformed", ...bind } };
  const fakeProof = { source: frame, origin: "null", data: { type: "viewer.loaded", announcement_id: crypto.randomUUID(), session_id: "sess-malformed", session_proof: "a".repeat(64), ...bind } };
  const matchingProof = { source: frame, origin: "null", data: { type: "viewer.loaded", announcement_id: crypto.randomUUID(), session_id: "sess-malformed", session_proof: validProof, ...bind } };

  for (const extra of [
    { contentBaseUrl: "/malformed/no-capability-prefix/" },
    { contentBaseUrl: `http://127.0.0.1:9270/?x=/r/${validToken}/` },
    { contentBaseUrl: `http://127.0.0.1:9270/?x=/r/${validToken}/`, capabilityToken: validToken },
    { contentBaseUrl: `http://127.0.0.1:9270/r/${validToken}/extra/path` },
    { contentBaseUrl: `http://127.0.0.1:9270/r/${validToken}/extra/path`, capabilityToken: validToken },
    { contentBaseUrl: `/prefix/r/${validToken}/`, capabilityToken: validToken },
    { contentBaseUrl: `https://example.test/prefix/../r/${validToken}/`, capabilityToken: validToken },
    { contentBaseUrl: "", capabilityToken: validToken },
    { contentBaseUrl: `//evil.test/r/${validToken}/`, capabilityToken: validToken },
    { contentBaseUrl: `/r/${validToken}/#frag`, capabilityToken: validToken },
    { contentBaseUrl: `/r/${validToken}/`, capabilityToken: otherToken },
    { capabilityToken: null },
    { capabilityToken: "" },
    { requireSessionProof: true },
  ]) {
    const ch = new ViewerChannel({
      frame,
      origin: "null",
      targetOrigin: "*",
      sessionId: "sess-malformed",
      ...extra,
      page,
      guard() {},
      ready() { assert.fail("malformed capability channel must never reach ready"); },
      display() {},
      error(code) { assert.fail(code); },
    });
    assert.equal(ch.accept(proofless), false);
    assert.equal(ch.accept(fakeProof), false);
    assert.equal(ch.accept(matchingProof), false);
    ch.dispose();
  }
  assert.equal(ports.length, 0);

  // Exact canonical contentBaseUrl + matching explicit token succeeds cleanly.
  const okCh = new ViewerChannel({
    frame,
    origin: "null",
    targetOrigin: "*",
    sessionId: "sess-malformed",
    contentBaseUrl: `/r/${validToken}/`,
    capabilityToken: validToken,
    requireSessionProof: true,
    page,
    guard() {},
    ready() {},
    display() {},
    error(code) { assert.fail(code); },
  });
  assert.equal(okCh.accept(matchingProof), true);
  assert.equal(ports.length, 1);
  okCh.dispose();
  for (const p of ports) p.close();
});
