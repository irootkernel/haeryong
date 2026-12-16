import { test } from "node:test";
import assert from "node:assert/strict";
import { ApiError, DispatchBlockedError, NetworkError, UncertainResponseError } from "../client/types.ts";
import type { OperationView, RenderSessionView } from "../client/types.ts";
import { RenderSessionLease, renderDeliveryRefused, draftSessionClient, draftCandidateIdentity } from "./render-session.ts";
const storage = () => {
  const values = new Map<string, string>();
  return { getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => { values.set(key, value); }, removeItem: (key: string) => { values.delete(key); }, values };
};
const view = (id = "delivery"): RenderSessionView => ({
  version_id: "version",
  session_id: id,
  delivery: "single_port_opaque_sandbox",
  state: "active",
  content_base_url: `/r/cap-${id}/`,
  entry_url: `/r/cap-${id}/`,
  expires_at: new Date(Date.now() + 600_000).toISOString(),
  renew_url: `/api/v1/versions/version/render-sessions/${id}/renew`,
  close_url: `/api/v1/versions/version/render-sessions/${id}/close`,
});
test("temporary delivery failures and recoverable session/operation errors preserve host edits while confirmed refusal revokes the Reader", () => {
  for (const error of [
    new NetworkError(),
    new DispatchBlockedError(),
    new Error("local handoff failed"),
    new ApiError(503, "UNAVAILABLE", true),
    new ApiError(503, "FEATURE_NOT_READY", false),
    new ApiError(404, "NOT_FOUND", false, 0, { reason: "render_session_not_found" }, { operation: "reader_renew" }),
    new ApiError(409, "OPERATION_CONFLICT", false, 0, {}, { operation: "reader_open" }),
    new ApiError(409, "OPERATION_RECONCILIATION_REQUIRED", false, 0, {}, { operation: "reader_open" }),
    new ApiError(409, "INVALID_TRANSITION", false, 0, { reason: "render_session_closed" }, { operation: "reader_renew" }),
    new ApiError(409, "INVALID_TRANSITION", false, 0, { reason: "render_session_stale" }, { operation: "reader_renew" }),
  ]) {
    assert.equal(renderDeliveryRefused(error), false);
  }
  for (const error of [
    new ApiError(401, "SESSION_EXPIRED", false, 0, {}, { operation: "reader_open" }),
    new ApiError(403, "ORIGIN_REJECTED", false, 0, {}, { operation: "reader_open" }),
    new ApiError(404, "NOT_FOUND", false, 0, {}, { operation: "reader_open" }),
    new ApiError(409, "INVALID_TRANSITION", false, 0, { reason: "delivery_denied" }, { operation: "reader_renew" }),
    new ApiError(410, "TARGET_GONE", false, 0, {}, { operation: "reader_open" }),
  ]) {
    assert.equal(renderDeliveryRefused(error), true);
  }
});
test("an unknown open retries the exact journalled K and stores no handoff secret", async () => {
  const journal = storage(), keys: string[] = [];
  const client = {
    async renderSessionOpen(_version: string, key: string) { keys.push(key); assert.equal([...journal.values.values()][0], key); if (keys.length === 1) throw new Error("reply lost"); return view(); },
    async renderSessionRenew() {}, async renderSessionClose() {},
  };
  const lease = new RenderSessionLease({ client, version: "version", owner: "owner", context: "frame", storage: journal, guard() {}, failure() {} });
  await assert.rejects(lease.start(), /reply lost/);
  assert.equal(journal.values.size, 1);
  await lease.start();
  assert.equal(keys[0], keys[1]); assert.equal(journal.values.size, 0);
  await lease.stop();
});
test("a confirmed dead recovered delivery is closed before a new K is issued", async () => {
  const journal = storage(), keys: string[] = [], closed: string[] = [];
  const client = {
    async renderSessionOpen(_version: string, key: string) { keys.push(key); return view(keys.length === 1 ? "old" : "new"); },
    async renderSessionRenew(_version: string, id: string) { if (id === "old") throw new ApiError(404, "NOT_FOUND", false); },
    async renderSessionClose(_version: string, id: string) { closed.push(id); },
  };
  const lease = new RenderSessionLease({ client, version: "version", owner: "owner", context: "frame", storage: journal, guard() {}, failure() {} });
  assert.equal((await lease.start()).session_id, "new");
  assert.notEqual(keys[0], keys[1]); assert.deepEqual(closed, ["old"]);
  await lease.stop(); assert.deepEqual(closed, ["old", "new"]);
});
test("same-frame effect reacquisition shares an opening and does not close the live delivery", async () => {
  let complete!: (value: RenderSessionView) => void;
  const pending = new Promise<RenderSessionView>((resolve) => { complete = resolve; });
  const closed: string[] = []; let opens = 0;
  const lease = new RenderSessionLease({
    client: { async renderSessionOpen() { opens++; return pending; }, async renderSessionRenew() {}, async renderSessionClose(_version, id) { closed.push(id); } },
    version: "version", owner: "owner", context: "frame", storage: storage(), guard() {}, failure() {},
  });
  const first = lease.start(), stopping = lease.stop(), second = lease.start();
  complete(view()); await Promise.all([first, second, stopping]);
  assert.equal(opens, 1); assert.deepEqual(closed, []);
  await lease.stop(); assert.deepEqual(closed, ["delivery"]);
});

test("known delivery stop is shared and retains ownership until its close is confirmed", async () => {
  let release!: () => void, started!: () => void, closes = 0;
  const closing = new Promise<void>((resolve) => { release = resolve; });
  const dispatched = new Promise<void>((resolve) => { started = resolve; });
  const lease = new RenderSessionLease({
    client: { async renderSessionOpen() { return view("known"); }, async renderSessionRenew() {}, async renderSessionClose(_version, id) { assert.equal(id, "known"); closes++; started(); await closing; } },
    version: "version", owner: "owner", context: "frame", storage: storage(), guard() {}, failure() {},
  });
  await lease.start(); const first = lease.stop(); await dispatched; const second = lease.stop();
  assert.equal(first, second); assert.equal(closes, 1);
  release(); await Promise.all([first, second]);
  await lease.stop(); assert.equal(closes, 1);
});

test("F07: a successor never dispatches before an old held Open settles; the old reply closes nothing of the successor", async () => {
  const journal = storage();
  let releaseOld!: (value: RenderSessionView) => void;
  const heldOld = new Promise<RenderSessionView>((resolve) => { releaseOld = resolve; });
  let successorOpened = false;
  const opened: string[] = [];
  const client = {
    async renderSessionOpen(_version: string, key: string) {
      opened.push(key);
      if (opened.length === 1) return heldOld;
      successorOpened = true;
      return view("successor-s");
    },
    async renderSessionRenew() {},
    async renderSessionClose(_version: string, id: string) { closed.push(id); },
  };
  const closed: string[] = [];
  const old = new RenderSessionLease({ client, version: "version", owner: "owner", context: "frame", storage: journal, guard() {}, failure() {} });
  const oldStart = old.start();
  const stopping = old.stop();
  // The successor is a different instance of the same logical context.
  const successor = new RenderSessionLease({ client, version: "version", owner: "owner", context: "frame", storage: journal, guard() {}, failure() {} });
  const successorStart = successor.start();
  await new Promise((resolve) => setTimeout(resolve, 25));
  assert.equal(successorOpened, false, "successor dispatched Open before the old retirement settled");
  releaseOld(view("old-s"));
  await Promise.all([oldStart.catch(() => undefined), stopping]);
  const successorView = await successorStart;
  assert.equal(successorView.session_id, "successor-s");
  // The old instance's late reply settled into its retirement record: it
  // retired the journal K and closed its OWN captured S only.
  assert.deepEqual(closed, ["old-s"]);
  assert.equal(journal.values.size, 0);
  await successor.stop();
  assert.deepEqual(closed, ["old-s", "successor-s"]);
});

test("F07: a held FIRST renew (known S, journal K still stored) retires the K before Close; the successor uses a fresh K", async () => {
  const journal = storage();
  let releaseRenew!: () => void;
  const heldRenew = new Promise<void>((resolve) => { releaseRenew = resolve; });
  const opened: string[] = []; const closed: string[] = [];
  let renewHeld = false;
  const client = {
    async renderSessionOpen(_version: string, key: string) { opened.push(key); return view("old-s"); },
    async renderSessionRenew() { if (renewHeld) await heldRenew; },
    async renderSessionClose(_version: string, id: string) { closed.push(id); },
  };
  const old = new RenderSessionLease({ client, version: "version", owner: "owner", context: "frame", storage: journal, guard() {}, failure() {} });
  renewHeld = true;
  const oldStart = old.start();
  await new Promise((resolve) => setTimeout(resolve, 25));
  // #view is set (S learned) while the FIRST renew is held and the journal K
  // is still stored — the exact 131046 shape.
  const stopping = old.stop();
  const successor = new RenderSessionLease({ client, version: "version", owner: "owner", context: "frame", storage: journal, guard() {}, failure() {} });
  const successorStart = successor.start();
  await new Promise((resolve) => setTimeout(resolve, 25));
  assert.equal(opened.length, 1, "successor dispatched a fresh Open before the known-S retirement settled");
  releaseRenew();
  await Promise.all([oldStart, stopping]);
  const successorView = await successorStart;
  assert.equal(successorView.session_id, "old-s"); // fresh delivery id from its own open
  assert.notEqual(opened[1], opened[0], "successor must use a fresh K, never the retired one");
  assert.deepEqual(closed, ["old-s"]);
  await successor.stop();
  assert.deepEqual(closed, ["old-s", "old-s"]);
});

test("F07: unknown Open failure keeps the original K and dispatches no Close; the successor replays the same K", async () => {
  const journal = storage();
  const opened: string[] = []; const closed: string[] = [];
  const client = {
    async renderSessionOpen(_version: string, key: string) { opened.push(key); if (opened.length === 1) throw new Error("network lost"); return view("replayed-s"); },
    async renderSessionRenew() {},
    async renderSessionClose(_version: string, id: string) { closed.push(id); },
  };
  const old = new RenderSessionLease({ client, version: "version", owner: "owner", context: "frame", storage: journal, guard() {}, failure() {} });
  await assert.rejects(old.start(), /network lost/);
  await old.stop();
  assert.deepEqual(closed, [], "no Close is dispatched for an unknown Open with no S learned");
  const successor = new RenderSessionLease({ client, version: "version", owner: "owner", context: "frame", storage: journal, guard() {}, failure() {} });
  const successorView = await successor.start();
  assert.equal(opened[1], opened[0], "the successor must replay the original K");
  assert.equal(successorView.session_id, "replayed-s");
  await successor.stop();
});

test("F07: a settled Close failure rejects visibly and retries the same S without a new K", async () => {
  const journal = storage();
  let closeAttempts = 0; const notices: { message: string; retry?: () => void }[] = [];
  const client = {
    async renderSessionOpen() { return view("failing-s"); },
    async renderSessionRenew() {},
    async renderSessionClose() { closeAttempts++; if (closeAttempts === 1) throw new Error("transport lost"); },
  };
  const lease = new RenderSessionLease({ client, version: "version", owner: "owner", context: "frame", storage: journal, guard() {}, failure() {}, notice: (n) => notices.push(n) });
  await lease.start();
  await assert.rejects(lease.stop(), /transport lost/);
  assert.equal(journal.values.size, 0, "K must be durably retired before a possibly committed Close");
  await lease.stop();
  assert.equal(closeAttempts, 2);
});

test("F07: different logical contexts never wait on each other", async () => {
  let release!: (value: RenderSessionView) => void;
  const held = new Promise<RenderSessionView>((resolve) => { release = resolve; });
  const journalA = storage(); const journalB = storage();
  // Hold EXACTLY context A's known key. A suffix fixture would also capture
  // a random context-B key that happens to end in the same hex digit (1/16),
  // deadlocking B on A's barrier before the test releases it.
  const keyA = "00000000-0000-4000-8000-00000000000a";
  const client = {
    async renderSessionOpen(_version: string, key: string) { if (key === keyA) return held; return view("b-s"); },
    async renderSessionRenew() {}, async renderSessionClose() {},
  };
  const leaseA = new RenderSessionLease({ client, version: "version", owner: "owner", context: "a", storage: journalA, guard() {}, failure() {} });
  // Force a distinguishable K per context through the journal.
  journalA.values.set("haeryong.reader.open.v1:" + JSON.stringify(["owner", "version", "a"]), keyA);
  const startA = leaseA.start();
  const stoppingA = leaseA.stop();
  const leaseB = new RenderSessionLease({ client, version: "version", owner: "owner", context: "b", storage: journalB, guard() {}, failure() {} });
  try {
    const viewB = await leaseB.start();
    assert.equal(viewB.session_id, "b-s");
    release(view("a-s"));
  } finally {
    // Release every held barrier and stop both leases even when an assertion
    // fails: a failed assertion must never leave a hanging five-minute run.
    release(view("a-s"));
    await startA.catch(() => undefined);
    await stoppingA.catch(() => undefined);
    await leaseB.stop().catch(() => undefined);
  }
});

function deferred<T>() {
  let resolve!: (value: T) => void, reject!: (error: unknown) => void;
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no; });
  return { promise, resolve, reject };
}
const turn = () => new Promise<void>((resolve) => setImmediate(resolve));

test("a canceled waiting B cannot replace A's barrier or dispatch before C", async () => {
  const journal = storage(), pending = deferred<RenderSessionView>();
  const keys: string[] = [], closed: string[] = [];
  const client = {
    async renderSessionOpen(_v: string, key: string) { keys.push(key); return keys.length === 1 ? pending.promise : view("C"); },
    async renderSessionRenew() {}, async renderSessionClose(_v: string, id: string) { closed.push(id); },
  };
  const options = { client, version: "version", owner: crypto.randomUUID(), context: "chain", storage: journal, guard() {}, failure() {} };
  const a = new RenderSessionLease(options), aStart = a.start(), aStop = a.stop();
  const b = new RenderSessionLease(options), bStart = b.start();
  const canceled = assert.rejects(bStart, /이전 읽기/);
  await b.stop(); await canceled;
  const c = new RenderSessionLease(options), cStart = c.start();
  await turn(); assert.equal(keys.length, 1); assert.equal(journal.values.size, 1);
  pending.resolve(view("A")); await Promise.all([aStart, aStop]);
  assert.equal((await cStart).session_id, "C"); assert.deepEqual(closed, ["A"]);
  assert.notEqual(keys[0], keys[1]); await c.stop();
});

test("first Renew rejection after retirement still closes the learned S, never replays its K", async () => {
  const journal = storage(), renew = deferred<void>(), entered = deferred<void>();
  const keys: string[] = [], closed: string[] = [];
  const client = {
    async renderSessionOpen(_v: string, key: string) { keys.push(key); return view(keys.length === 1 ? "A" : "B"); },
    async renderSessionRenew(_v: string, id: string) { if (id === "A") { entered.resolve(); await renew.promise; } },
    async renderSessionClose(_v: string, id: string) { assert.equal(journal.values.size, 0); closed.push(id); },
  };
  const options = { client, version: "version", owner: crypto.randomUUID(), context: "renew-failure", storage: journal, guard() {}, failure() {} };
  const a = new RenderSessionLease(options), failed = assert.rejects(a.start(), /renew failed/);
  await entered.promise; const stopped = a.stop();
  const b = new RenderSessionLease(options), next = b.start();
  await turn(); assert.equal(keys.length, 1);
  renew.reject(new Error("renew failed")); await Promise.all([failed, stopped]);
  assert.equal((await next).session_id, "B"); assert.deepEqual(closed, ["A"]); assert.notEqual(keys[0], keys[1]);
  await b.stop();
});

test("known-S journal failure sends zero Close and remains retryable by a successor", async () => {
  const journal = storage(); let deny = true, opens = 0, closes = 0;
  const store = { ...journal, removeItem(key: string) { if (deny) throw new Error("disk denied"); journal.removeItem(key); } };
  const client = {
    async renderSessionOpen() { return view(++opens === 1 ? "A" : "B"); },
    async renderSessionRenew(_v: string, id: string) { if (id === "A") throw new Error("first renew failed"); },
    async renderSessionClose() { closes++; },
  };
  const options = { client, version: "version", owner: crypto.randomUUID(), context: "storage", storage: store, guard() {}, failure() {} };
  const a = new RenderSessionLease(options); await assert.rejects(a.start(), /first renew/);
  await assert.rejects(a.stop(), /disk denied/); assert.equal(closes, 0); assert.equal(journal.values.size, 1);
  const b = new RenderSessionLease(options); await assert.rejects(b.start(), /disk denied/); assert.equal(opens, 1); assert.equal(closes, 0);
  deny = false; assert.equal((await b.start()).session_id, "B"); assert.equal(closes, 1); await b.stop();
});

test("same instance after irreversible K retirement waits for Close and opens a fresh S", async () => {
  const journal = storage(), close = deferred<void>(), entered = deferred<void>(); let opens = 0;
  const keys: string[] = [], closed: string[] = [];
  const client = {
    async renderSessionOpen(_v: string, key: string) { keys.push(key); return view(++opens === 1 ? "A" : "B"); },
    async renderSessionRenew() {},
    async renderSessionClose(_v: string, id: string) { closed.push(id); if (id === "A") { entered.resolve(); await close.promise; } },
  };
  const lease = new RenderSessionLease({ client, version: "version", owner: crypto.randomUUID(), context: "irreversible", storage: journal, guard() {}, failure() {} });
  await lease.start(); const stopping = lease.stop(); await entered.promise;
  const next = lease.start(); await turn(); assert.equal(opens, 1); assert.equal(journal.values.size, 0);
  close.resolve(); await stopping; assert.equal((await next).session_id, "B"); assert.notEqual(keys[0], keys[1]);
  await lease.stop(); assert.deepEqual(closed, ["A", "B"]);
});

test("same-owner authority replacement can safely leave an old Close unconfirmed after K retirement", async () => {
  const journal = storage(), close = deferred<void>(), entered = deferred<void>(); let oldValid = true, opens = 0;
  const keys: string[] = [], closed: string[] = [];
  const client = {
    async renderSessionOpen(_v: string, key: string) { keys.push(key); return view(++opens === 1 ? "A" : "B"); },
    async renderSessionRenew() {},
    async renderSessionClose(_v: string, id: string) { if (id === "A") { entered.resolve(); await close.promise; } closed.push(id); },
  };
  const options = { client, version: "version", owner: crypto.randomUUID(), context: "authority", storage: journal, failure() {} };
  const a = new RenderSessionLease({ ...options, guard() { if (!oldValid) throw new Error("old authority"); } });
  await a.start(); const stopping = a.stop(); await entered.promise; oldValid = false;
  const b = new RenderSessionLease({ ...options, guard() {} });
  assert.equal((await b.start()).session_id, "B"); assert.deepEqual(closed, []); assert.notEqual(keys[0], keys[1]);
  close.resolve(); await stopping; assert.deepEqual(closed, ["A"]); await b.stop();
});

for (const [status, code] of [[401, "SESSION_REVOKED"], [403, "FORBIDDEN"], [409, "INVALID_TRANSITION"]] as const) {
  test(`Close ${status}/${code} is not unavailable proof; a new instance retries the captured S`, async () => {
    const journal = storage(); let blocked = true, opens = 0; const closed: string[] = [];
    const client = {
      async renderSessionOpen() { return view(++opens === 1 ? "A" : "B"); },
      async renderSessionRenew() {}, async renderSessionClose(_v: string, id: string) { closed.push(id); if (blocked) throw new ApiError(status, code, false); },
    };
    const options = { client, version: "version", owner: crypto.randomUUID(), context: "status", storage: journal, guard() {}, failure() {} };
    const a = new RenderSessionLease(options); await a.start(); await assert.rejects(a.stop(), (e) => e instanceof ApiError && e.status === status);
    const b = new RenderSessionLease(options); await assert.rejects(b.start(), (e) => e instanceof ApiError && e.status === status);
    assert.equal(opens, 1); blocked = false; assert.equal((await b.start()).session_id, "B"); assert.deepEqual(closed, ["A", "A", "A"]); await b.stop();
  });
}

test("lifecycle: a readable document cannot revive its refused existing delivery", async () => {
  const journal = storage(); let opens = 0, renews = 0, revoked = false;
  const failures: unknown[] = [];
  const client = {
    async renderSessionOpen() { opens++; return view("before-trash"); },
    async renderSessionRenew(_v: string, id: string) {
      renews++; assert.equal(id, "before-trash");
      if (revoked) throw new ApiError(404, "NOT_FOUND", false);
    },
    async renderSessionClose() {},
  };
  const lease = new RenderSessionLease({client, version:"version", owner:crypto.randomUUID(), context:"fast-restore", storage:journal, guard(){}, failure:e=>failures.push(e)});
  try {
    await lease.start();
    // Another session has already completed trash -> restore. Version GET is
    // readable again, but Renew must still check the original delivery S.
    revoked = true;
    await assert.rejects(lease.revalidate(), (e:unknown)=>e instanceof ApiError && e.status===404);
    await lease.revalidate();
    assert.equal(failures.length,1); assert.equal(opens,1); assert.equal(renews,2);
  } finally { await lease.stop(); }
});

test("lifecycle: reconnect and resync share one existing-delivery probe and never Open", async () => {
  const journal = storage(), pending = deferred<void>(); let opens=0, renews=0, failures=0;
  const client = {
    async renderSessionOpen() { opens++; return view("missed-trash"); },
    async renderSessionRenew() { if(++renews>1)await pending.promise; }, async renderSessionClose(){},
  };
  const lease=new RenderSessionLease({client,version:"version",owner:crypto.randomUUID(),context:"resync",storage:journal,guard(){},failure(){failures++;}});
  try {
    await lease.start();
    const reconnect=lease.revalidate(),resync=lease.revalidate();
    assert.equal(reconnect,resync);assert.equal(renews,2);
    const denied=assert.rejects(reconnect,(e:unknown)=>e instanceof ApiError && e.status===410);
    pending.reject(new ApiError(410,"INVALID_TRANSITION",false,0,{reason:"render_session_stale"}));await denied;
    await lease.revalidate();assert.equal(failures,1);assert.equal(opens,1);
  } finally { await lease.stop(); }
});

test("lifecycle: scheduled renewal refusal is terminal until explicit navigation", {timeout:5000}, async () => {
  let opens=0,renews=0,failed!:()=>void;
  const failure=new Promise<void>(resolve=>{failed=resolve;});
  const client={
    async renderSessionOpen(){opens++;return {...view("lease-refused"),expires_at:new Date(Date.now()+90).toISOString()};},
    async renderSessionRenew(){if(++renews>1)throw new ApiError(403,"FORBIDDEN",false);},async renderSessionClose(){},
  };
  const lease=new RenderSessionLease({client,version:"version",owner:crypto.randomUUID(),context:"lease",storage:storage(),guard(){},failure:failed});
  try {await lease.start();await failure;await lease.revalidate();assert.equal(opens,1);assert.equal(renews,2);}finally{await lease.stop();}
});


const candidate=(revision=1):import("../client/types.ts").DraftView=>({draft_id:"draft",project_id:"project",document_id:null,base_version_id:null,job_id:"job",state:"ready",intent:"draft",revision,created_at:"",updated_at:"",payload_sha256:String(revision).repeat(64),metadata_sha256:null,published_version_id:null,failure_reason:null,etag:`"candidate-${revision}"`});
test("T00806 candidate channel is opaque; renewal/close use exact draft-scoped route and replacement has separate lease identity",async()=>{
 const calls:unknown[]=[],closed:string[]=[];const client={draftRenderSessionCreate:async(id:string,page:string,etag:string,key:string)=>{calls.push([id,page,etag,key]);return{...view(etag),version_id:"opaque candidate channel",draft_id:id,revision:etag.includes("2")?2:1,page_path:page};},draftRenderSessionRenew:async(...args:unknown[])=>{calls.push(["renew",...args]);},draftRenderSessionClose:async(...args:unknown[])=>{calls.push(["close",...args]);}};
 const journal=storage(),a=candidate(),b=candidate(2);assert.notEqual(draftCandidateIdentity(a),draftCandidateIdentity(b));
 const one=new RenderSessionLease({client:draftSessionClient(client,a,"pages/first.html"),version:draftCandidateIdentity(a),owner:"owner",context:"draft:first",storage:journal,guard(){},failure(){},closed:status=>closed.push(status)});
 assert.equal((await one.start()).version_id,"opaque candidate channel");await one.stop();assert.equal(closed[0],"confirmed-closed");assert.deepEqual(calls[1],["renew","draft",'"candidate-1"']);assert.deepEqual(calls[2],["close","draft",'"candidate-1"']);
 const two=new RenderSessionLease({client:draftSessionClient(client,b,"pages/second.html"),version:draftCandidateIdentity(b),owner:"owner",context:"draft:second",storage:journal,guard(){},failure(){}});await two.start();await two.stop();assert.notEqual((calls[0] as unknown[])[3],(calls[3] as unknown[])[3]);assert.equal((calls[3] as unknown[])[1],"pages/second.html");
});
test("T00806 late candidate Open closes only its learned session; old404 remains observed-unavailable rather than204",async()=>{
 const pending: {resolve?:(view:import("../client/types.ts").DraftRenderSessionView)=>void}={};const old=new Promise<import("../client/types.ts").DraftRenderSessionView>(resolve=>{pending.resolve=resolve;});const closed:unknown[]=[],statuses:string[]=[];
 const client={draftRenderSessionCreate:async()=>old,draftRenderSessionRenew:async()=>{},draftRenderSessionClose:async(id:string,session:string)=>{closed.push([id,session]);throw new ApiError(404,"NOT_FOUND",false);}};
 const lease=new RenderSessionLease({client:draftSessionClient(client,candidate(),"pages/first.html"),version:draftCandidateIdentity(candidate()),owner:"owner",context:"draft:late",storage:storage(),guard(){},failure(){},closed:status=>statuses.push(status)});const opening=lease.start(),stopping=lease.stop();pending.resolve!({...view("late-old"),draft_id:"draft",revision:1,page_path:"pages/first.html"});await opening;await stopping;assert.deepEqual(closed,[["draft","late-old"]]);assert.deepEqual(statuses,["observed-unavailable"]);
});
test("T00806 mismatched candidate reply cannot attach and closes its own scoped session",async()=>{
 const closed:unknown[]=[];const client={draftRenderSessionCreate:async()=>({...view(),draft_id:"other",revision:2,page_path:"other.html"}),draftRenderSessionRenew:async()=>{throw new Error("must not renew");},draftRenderSessionClose:async(...args:unknown[])=>{closed.push(args);}};
 await assert.rejects(draftSessionClient(client,candidate(),"pages/first.html").renderSessionOpen("ignored","K"),/다른 초안/);assert.deepEqual(closed,[["draft","delivery"]]);
});

test("TASK-017-02 Case 1: confirmed server Open non-acceptance discards matching key only", async () => {
  const journal = storage();
  const keys: string[] = [];
  const client = {
    async renderSessionOpen(_version: string, key: string) {
      keys.push(key);
      if (keys.length === 1) throw new ApiError(403, "FORBIDDEN", false);
      return view("fresh");
    },
    async renderSessionRenew() {},
    async renderSessionClose() {},
  };
  const lease = new RenderSessionLease({ client, version: "version", owner: crypto.randomUUID(), context: "case1", storage: journal, guard() {}, failure() {} });
  await assert.rejects(lease.start(), (e: unknown) => e instanceof ApiError && e.status === 403);
  assert.equal(journal.values.size, 0, "confirmed server rejection must discard matching Idempotency-Key");
  const next = await lease.start();
  assert.equal(next.session_id, "fresh");
  assert.notEqual(keys[0], keys[1], "retry after confirmed rejection must use a fresh Idempotency-Key");
  await lease.stop();

  // Does not discard a key if storage was updated to a different key concurrently.
  const otherKey = crypto.randomUUID();
  const journal2 = storage();
  const keySlot = "haeryong.reader.open.v1:" + JSON.stringify(["owner-other", "version", "case1b"]);
  const lease2 = new RenderSessionLease({
    client: {
      async renderSessionOpen() {
        journal2.values.set(keySlot, otherKey);
        throw new ApiError(404, "NOT_FOUND", false);
      },
      async renderSessionRenew() {},
      async renderSessionClose() {},
    },
    version: "version", owner: "owner-other", context: "case1b", storage: journal2, guard() {}, failure() {},
  });
  await assert.rejects(lease2.start(), (e: unknown) => e instanceof ApiError && e.status === 404);
  assert.equal(journal2.getItem(keySlot), otherKey, "must not discard a non-matching stored key");
});

test("TASK-017-02 Case 2: lost 201 / non-JSON proxy error queries operation, retires unreachable F1 session, and opens fresh", async () => {
  for (const transportErr of [new UncertainResponseError(), new ApiError(502, "TRANSPORT_ERROR", true), new NetworkError()]) {
    const journal = storage();
    const keys: string[] = [], closed: string[] = [], lookedUp: string[] = [];
    const client = {
      async renderSessionOpen(_version: string, key: string) {
        keys.push(key);
        if (keys.length === 1) throw transportErr;
        return view("recovered-fresh");
      },
      async operation(id: string): Promise<OperationView> {
        lookedUp.push(id);
        return {
          operation_id: id,
          state: "completed",
          original_status: 201,
          result_ref: null,
          job_id: null,
          // F1 durable receipt omits raw content_base_url / session_token.
          result_metadata: { version_id: "version", session_id: "unreachable-s", delivery: "single_port_opaque_sandbox", state: "active", expires_at: new Date(Date.now() + 600_000).toISOString() },
        };
      },
      async renderSessionRenew() {},
      async renderSessionClose(_version: string, id: string) { closed.push(id); },
    };
    const lease = new RenderSessionLease({ client, version: "version", owner: crypto.randomUUID(), context: "case2", storage: journal, guard() {}, failure() {} });
    const result = await lease.start();
    assert.equal(result.session_id, "recovered-fresh");
    assert.deepEqual(lookedUp, [keys[0]]);
    assert.deepEqual(closed, ["unreachable-s"]);
    assert.notEqual(keys[0], keys[1]);
    assert.equal(journal.values.size, 0);
    await lease.stop();
  }
});

test("TASK-017-02 Case 3: 409 OPERATION_RECONCILIATION_REQUIRED queries operation first and retires unreachable session", async () => {
  const journal = storage();
  const keys: string[] = [], closed: string[] = [], lookedUp: string[] = [];
  const client = {
    async renderSessionOpen(_version: string, key: string) {
      keys.push(key);
      if (keys.length === 1) throw new ApiError(409, "OPERATION_RECONCILIATION_REQUIRED", false);
      return view("reconciled-fresh");
    },
    async operation(id: string): Promise<OperationView> {
      lookedUp.push(id);
      return {
        operation_id: id,
        state: "completed",
        original_status: 201,
        result_ref: null,
        job_id: null,
        result_metadata: { version_id: "version", session_id: "reconciled-old", delivery: "single_port_opaque_sandbox", state: "active", expires_at: new Date(Date.now() + 600_000).toISOString() },
      };
    },
    async renderSessionRenew() {},
    async renderSessionClose(_version: string, id: string) { closed.push(id); },
  };
  const lease = new RenderSessionLease({ client, version: "version", owner: crypto.randomUUID(), context: "case3", storage: journal, guard() {}, failure() {} });
  const result = await lease.start();
  assert.equal(result.session_id, "reconciled-fresh");
  assert.deepEqual(lookedUp, [keys[0]]);
  assert.deepEqual(closed, ["reconciled-old"]);
  assert.notEqual(keys[0], keys[1]);
  await lease.stop();
});

test("TASK-017-02 Case 5 / F1 replay: same-key replay missing content_base_url or expired session never activates and retires before fresh Open", async () => {
  const journal = storage();
  const keys: string[] = [], closed: string[] = [];
  const client = {
    async renderSessionOpen(_version: string, key: string): Promise<RenderSessionView> {
      keys.push(key);
      if (keys.length === 1) {
        // F1 same-key replay: non-secret metadata only, no content_base_url.
        return { version_id: "version", session_id: "replayed-no-token", delivery: "single_port_opaque_sandbox", state: "active", expires_at: new Date(Date.now() + 600_000).toISOString() };
      }
      if (keys.length === 2) {
        // Already expired capability token: never reactivated.
        return { ...view("expired-s"), expires_at: new Date(Date.now() - 1000).toISOString() };
      }
      return view("active-fresh");
    },
    async renderSessionRenew() {},
    async renderSessionClose(_version: string, id: string) { closed.push(id); },
  };
  const lease = new RenderSessionLease({ client, version: "version", owner: crypto.randomUUID(), context: "case5", storage: journal, guard() {}, failure() {} });
  const result = await lease.start();
  assert.equal(result.session_id, "active-fresh");
  assert.deepEqual(closed, ["replayed-no-token", "expired-s"]);
  assert.equal(new Set(keys).size, 3);
  await lease.stop();
});

test("F-05: failed Close (including 409 render_session_stale) on token-less F1 replayed session retains stored Idempotency-Key until 2xx or 404/410", async () => {
  const journal = storage();
  const keys: string[] = [];
  let closeCalls = 0;
  const client = {
    async renderSessionOpen(_version: string, key: string): Promise<RenderSessionView> {
      keys.push(key);
      if (keys.length === 1) {
        // Token-less F1 replay (content_base_url omitted).
        return { version_id: "version", session_id: "replayed-s", delivery: "single_port_opaque_sandbox", state: "active", expires_at: new Date(Date.now() + 600_000).toISOString() };
      }
      return view("fresh-after-close");
    },
    async renderSessionRenew() {},
    async renderSessionClose(_version: string, id: string) {
      assert.equal(id, "replayed-s");
      closeCalls++;
      if (closeCalls === 1) throw new NetworkError("close transport lost");
      if (closeCalls === 2) throw new ApiError(409, "INVALID_TRANSITION", false, 0, { reason: "render_session_stale" });
      if (closeCalls === 3) throw new ApiError(409, "INVALID_TRANSITION", false, 0, { reason: "render_session_closed" });
      if (closeCalls === 4) throw new ApiError(404, "TRANSPORT_ERROR", true);
      if (closeCalls === 5) throw new ApiError(410, "TRANSPORT_ERROR", true);
      // Sixth attempt confirms structured server unavailability (410 GONE).
      throw new ApiError(410, "GONE", false);
    },
  };
  const owner = crypto.randomUUID();
  const lease = new RenderSessionLease({ client, version: "version", owner, context: "f05", storage: journal, guard() {}, failure() {} });
  // Initial start hits token-less replay; Close attempt #1 fails with network error -> key must remain stored.
  await assert.rejects(lease.start(), /close transport lost/);
  assert.equal(journal.values.size, 1);
  const retainedKey = [...journal.values.values()][0];
  assert.equal(retainedKey, keys[0]);

  // stop() Close attempt #2 receives 409 render_session_stale -> key MUST STILL be retained!
  await assert.rejects(lease.stop(), (e: unknown) => e instanceof ApiError && e.status === 409);
  assert.equal(journal.values.size, 1);
  assert.equal([...journal.values.values()][0], retainedKey);

  // stop() Close attempt #3 receives 409 render_session_closed -> key MUST STILL be retained!
  await assert.rejects(lease.stop(), (e: unknown) => e instanceof ApiError && e.status === 409);
  assert.equal(journal.values.size, 1);
  assert.equal([...journal.values.values()][0], retainedKey);

  // stop() Close attempts #4/#5 receive non-JSON proxy 404/410 (TRANSPORT_ERROR) -> key MUST STILL be retained!
  await assert.rejects(lease.stop(), (e: unknown) => e instanceof ApiError && e.status === 404 && e.code === "TRANSPORT_ERROR");
  assert.equal(journal.values.size, 1);
  assert.equal([...journal.values.values()][0], retainedKey);

  await assert.rejects(lease.stop(), (e: unknown) => e instanceof ApiError && e.status === 410 && e.code === "TRANSPORT_ERROR");
  assert.equal(journal.values.size, 1);
  assert.equal([...journal.values.values()][0], retainedKey);

  // Next stop() observes structured daemon 410 GONE -> clears stored key cleanly.
  await lease.stop();
  assert.equal(closeCalls, 6);
  assert.equal(journal.values.size, 0);

  // Fresh successor now opens with a brand-new Idempotency-Key.
  const successor = new RenderSessionLease({
    client: { ...client, async renderSessionClose() {} },
    version: "version", owner, context: "f05", storage: journal, guard() {}, failure() {},
  });
  const fresh = await successor.start();
  assert.equal(fresh.session_id, "fresh-after-close");
  assert.notEqual(keys[1], retainedKey);
  await successor.stop();
});

test("F3: initial Renew 410 TARGET_GONE / deleted-document 404 closes once and stops without Open->Renew->Close loop", async () => {
  for (const terminalError of [
    new ApiError(410, "TARGET_GONE", false, 0, { reason: "document_purged" }, { requestId: "req-f3-410" }),
    new ApiError(404, "NOT_FOUND", false, 0, { reason: "document_trashed" }, { requestId: "req-f3-404" }),
  ]) {
    const journal = storage();
    let opens = 0, renews = 0, closes = 0;
    const client = {
      async renderSessionOpen() { opens++; return view("sess-f3"); },
      async renderSessionRenew() { renews++; throw terminalError; },
      async renderSessionClose() { closes++; },
    };
    const lease = new RenderSessionLease({
      client,
      version: "version",
      owner: crypto.randomUUID(),
      context: "f3-" + terminalError.status,
      storage: journal,
      guard() {},
      failure() {},
    });
    await assert.rejects(
      lease.start(),
      (err: unknown) => err instanceof ApiError
        && err.status === terminalError.status
        && err.code === terminalError.code
        && err.requestId === terminalError.requestId,
    );
    assert.equal(opens, 1, "must NOT loop Open after terminal document revocation");
    assert.equal(renews, 1);
    assert.equal(closes, 1, "must run Close cleanup once");
    assert.equal(journal.values.size, 0, "must clear stored key after terminal revocation");
  }
});

test("F8: 409 OPERATION_RECONCILIATION_REQUIRED surfaces confirmed Lookup 401/403 and resumes Lookup(K) first on retry without redundant POST Open(K)", async () => {
  // Part A: Open(K) -> 409 -> Lookup(K) -> 401 SESSION_EXPIRED surfaces 401 instead of masking behind 409.
  {
    const journal = storage();
    const client = {
      async renderSessionOpen() {
        throw new ApiError(409, "OPERATION_RECONCILIATION_REQUIRED", false, 0, {}, { requestId: "req-f8-409" });
      },
      async renderSessionRenew() {},
      async renderSessionClose() {},
      async operation() {
        throw new ApiError(401, "SESSION_EXPIRED", false, 0, {}, { requestId: "req-f8-401" });
      },
    };
    const lease = new RenderSessionLease({
      client, version: "version", owner: crypto.randomUUID(), context: "f8-401", storage: journal, guard() {}, failure() {},
    });
    await assert.rejects(
      lease.start(),
      (err: unknown) => err instanceof ApiError && err.status === 401 && err.code === "SESSION_EXPIRED" && err.requestId === "req-f8-401",
    );
  }

  // Part B: Open(K) -> 409 -> Lookup(K, reconciling) -> retry calls Lookup(K) FIRST with zero redundant POST Open(K).
  {
    const journal = storage();
    const owner = crypto.randomUUID();
    const openKeys: string[] = [];
    const lookupKeys: string[] = [];
    const closedSessions: string[] = [];
    let lookupAttempt = 0;
    const client = {
      async renderSessionOpen(_v: string, key: string) {
        openKeys.push(key);
        if (openKeys.length === 1) {
          throw new ApiError(409, "OPERATION_RECONCILIATION_REQUIRED", false, 0, {}, { requestId: "req-f8-reconcile" });
        }
        return view("fresh-after-reconcile");
      },
      async renderSessionRenew() {},
      async renderSessionClose(_v: string, id: string) { closedSessions.push(id); },
      async operation(id: string) {
        lookupKeys.push(id);
        lookupAttempt++;
        if (lookupAttempt === 1) {
          return { operation_id: id, state: "reconciling" } as unknown as import("../client/types.ts").OperationView;
        }
        return {
          operation_id: id,
          state: "completed",
          result_metadata: { version_id: "version", session_id: "committed-before-disconnect" },
        } as unknown as import("../client/types.ts").OperationView;
      },
    };
    const lease1 = new RenderSessionLease({
      client, version: "version", owner, context: "f8-resume", storage: journal, guard() {}, failure() {},
    });
    await assert.rejects(
      lease1.start(),
      (err: unknown) => err instanceof ApiError && err.status === 409 && err.code === "OPERATION_RECONCILIATION_REQUIRED" && err.requestId === "req-f8-reconcile",
    );
    assert.equal(openKeys.length, 1);
    assert.equal(lookupKeys.length, 1);
    assert.equal(lookupKeys[0], openKeys[0]);

    // Retry creates a new lease for the same context: must call Lookup(K) FIRST without sending POST Open(K) again.
    const lease2 = new RenderSessionLease({
      client, version: "version", owner, context: "f8-resume", storage: journal, guard() {}, failure() {},
    });
    try {
      const session = await lease2.start();
      assert.equal(session.session_id, "fresh-after-reconcile");
      assert.equal(lookupKeys.length, 2);
      assert.equal(lookupKeys[1], openKeys[0], "retry must query Lookup(K) with the original key");
      assert.equal(openKeys.length, 2, "must NOT send a redundant POST Open(K) before Lookup(K)");
      assert.notEqual(openKeys[1], openKeys[0], "after closing unreachable session, fresh Open must use a new key");
      assert.deepEqual(closedSessions, ["committed-before-disconnect"]);
    } finally {
      await lease2.stop().catch(() => undefined);
    }
  }
});

test("F3 residual: concurrent stop() during initial Renew 410 Close shares one Retirement (closes === 1)", async () => {
  const journal = storage();
  const closeEntered = deferred<void>();
  const closeRelease = deferred<void>();
  let opens = 0, renews = 0, closes = 0;
  const client = {
    async renderSessionOpen() { opens++; return view("sess-f3-shared"); },
    async renderSessionRenew() {
      renews++;
      throw new ApiError(410, "TARGET_GONE", false, 0, { reason: "document_purged" }, { requestId: "req-0000f310" });
    },
    async renderSessionClose() {
      closes++;
      closeEntered.resolve();
      await closeRelease.promise;
    },
  };
  const lease = new RenderSessionLease({
    client,
    version: "version",
    owner: crypto.randomUUID(),
    context: "f3-concurrent-stop",
    storage: journal,
    guard() {},
    failure() {},
  });
  const starting = assert.rejects(
    lease.start(),
    (err: unknown) => err instanceof ApiError && err.status === 410 && err.code === "TARGET_GONE",
  );
  await closeEntered.promise;
  // Concurrent stop() while Close is in-flight must await the exact same Close (NO second Close!).
  const stopping = lease.stop();
  await turn();
  assert.equal(closes, 1);
  closeRelease.resolve();
  await Promise.all([starting, stopping]);
  assert.equal(opens, 1);
  assert.equal(renews, 1);
  assert.equal(closes, 1);
  assert.equal(journal.values.size, 0);
});

test("F8 residual #1: stopped lease must NOT dispatch Open when in-flight Lookup(K) resolves 404", async () => {
  const journal = storage();
  const owner = crypto.randomUUID();
  const lookupEntered = deferred<void>();
  const lookupRelease = deferred<void>();
  let opens = 0, lookups = 0;
  const client = {
    async renderSessionOpen() {
      opens++;
      throw new ApiError(409, "OPERATION_RECONCILIATION_REQUIRED", false, 0, {}, { requestId: "req-0000f801" });
    },
    async renderSessionRenew() {},
    async renderSessionClose() {},
    async operation(id: string) {
      lookups++;
      if (lookups === 1) {
        return { operation_id: id, state: "reconciling" } as unknown as import("../client/types.ts").OperationView;
      }
      lookupEntered.resolve();
      await lookupRelease.promise;
      throw new ApiError(404, "NOT_FOUND", false, 0, {});
    },
  };
  const lease1 = new RenderSessionLease({ client, version: "version", owner, context: "f8-stop-404", storage: journal, guard() {}, failure() {} });
  await assert.rejects(lease1.start(), (e: unknown) => e instanceof ApiError && e.status === 409);
  assert.equal(opens, 1);

  const lease2 = new RenderSessionLease({ client, version: "version", owner, context: "f8-stop-404", storage: journal, guard() {}, failure() {} });
  const retrying = assert.rejects(lease2.start(), /이전 읽기/);
  await lookupEntered.promise;
  const stopping = lease2.stop();
  lookupRelease.resolve();
  await Promise.all([retrying, stopping]);
  assert.equal(opens, 1, "stopped lease must NOT dispatch Open after Lookup(K) resolves 404");
});

test("F8 residual #4: completed receipt Close 503 resumes Close without POST Open(K), and Lookup 409 render_session_closed clears pending reconciliation", async () => {
  // Part A: completed receipt Close fails with 503 -> next retry resumes Close directly without restarting POST Open(K).
  {
    const journal = storage();
    const owner = crypto.randomUUID();
    const openKeys: string[] = [];
    let lookups = 0, closes = 0;
    const client = {
      async renderSessionOpen(_v: string, key: string) {
        openKeys.push(key);
        if (openKeys.length === 1) {
          throw new ApiError(409, "OPERATION_RECONCILIATION_REQUIRED", false, 0, {}, { requestId: "req-0000f802" });
        }
        return view("fresh-after-503-close");
      },
      async renderSessionRenew() {},
      async renderSessionClose(_v: string, id: string) {
        assert.equal(id, "unreachable-sess-503");
        closes++;
        if (closes === 1) throw new ApiError(503, "SERVICE_RECOVERING", true, 1, {});
      },
      async operation(id: string) {
        lookups++;
        return {
          operation_id: id,
          state: "completed",
          result_metadata: { version_id: "version", session_id: "unreachable-sess-503" },
        } as unknown as import("../client/types.ts").OperationView;
      },
    };
    const lease1 = new RenderSessionLease({ client, version: "version", owner, context: "f8-close-503", storage: journal, guard() {}, failure() {} });
    await assert.rejects(lease1.start(), (e: unknown) => e instanceof ApiError && e.status === 503);
    assert.equal(openKeys.length, 1);
    assert.equal(lookups, 1);
    assert.equal(closes, 1);

    const lease2 = new RenderSessionLease({ client, version: "version", owner, context: "f8-close-503", storage: journal, guard() {}, failure() {} });
    try {
      const s = await lease2.start();
      assert.equal(s.session_id, "fresh-after-503-close");
      assert.equal(closes, 2, "must resume Close for unreachable session");
      assert.equal(openKeys.length, 2, "must NOT send redundant POST Open(K) before Close succeeds");
      assert.notEqual(openKeys[1], openKeys[0]);
    } finally {
      await lease2.stop().catch(() => undefined);
    }
  }

  // Part B: Lookup(K) returns 409 render_session_closed -> clears pendingReconciliations and retires K so next retry opens fresh K2 without looping Lookup(K).
  {
    const journal = storage();
    const owner = crypto.randomUUID();
    const openKeys: string[] = [];
    let lookups = 0;
    const client = {
      async renderSessionOpen(_v: string, key: string) {
        openKeys.push(key);
        if (openKeys.length === 1) {
          throw new ApiError(409, "OPERATION_RECONCILIATION_REQUIRED", false, 0, {}, { requestId: "req-0000f803" });
        }
        return view("fresh-after-closed-lookup");
      },
      async renderSessionRenew() {},
      async renderSessionClose() {},
      async operation() {
        lookups++;
        throw new ApiError(409, "INVALID_TRANSITION", false, 0, { reason: "render_session_closed" }, { requestId: "req-0000f804" });
      },
    };
    const lease1 = new RenderSessionLease({ client, version: "version", owner, context: "f8-lookup-409", storage: journal, guard() {}, failure() {} });
    await assert.rejects(
      lease1.start(),
      (e: unknown) => e instanceof ApiError && e.status === 409 && e.details.reason === "render_session_closed",
    );
    assert.equal(lookups, 1);
    assert.equal(journal.values.size, 0, "must retire K when Lookup confirms render_session_closed");

    const lease2 = new RenderSessionLease({ client, version: "version", owner, context: "f8-lookup-409", storage: journal, guard() {}, failure() {} });
    try {
      const s = await lease2.start();
      assert.equal(s.session_id, "fresh-after-closed-lookup");
      assert.equal(lookups, 1, "must NOT loop Lookup(K) on next retry");
      assert.equal(openKeys.length, 2);
      assert.notEqual(openKeys[1], openKeys[0]);
    } finally {
      await lease2.stop().catch(() => undefined);
    }
  }
});

test("F3 local-verified-fix: initial Renew 410 followed by Close 503 preserves work.view so subsequent stop() retries Close(S1) before any successor Open(S2)", async () => {
  const journal = storage();
  const owner = crypto.randomUUID();
  const opened: string[] = [];
  const closed: string[] = [];
  let closeAttempt = 0;
  let releaseFirstClose!: () => void;
  const firstCloseEntered = new Promise<void>((resolve) => {
    const gate = new Promise<void>((r) => { releaseFirstClose = r; });
    void gate;
    resolve();
  });
  let closeStarted!: () => void;
  const closeEntered = new Promise<void>((r) => { closeStarted = r; });
  const closeHold = new Promise<void>((r) => { releaseFirstClose = r; });

  const client = {
    async renderSessionOpen() {
      const id = opened.length === 0 ? "sess-s1" : "sess-s2";
      opened.push(id);
      return view(id);
    },
    async renderSessionRenew(_v: string, id: string) {
      if (id === "sess-s1") {
        throw new ApiError(410, "TARGET_GONE", false, 0, { reason: "document_purged" }, { requestId: "req-0000f310" });
      }
    },
    async renderSessionClose(_v: string, id: string) {
      closed.push(id);
      closeAttempt++;
      if (closeAttempt === 1) {
        closeStarted();
        await closeHold;
        throw new ApiError(503, "SERVICE_RECOVERING", true, 1, {}, { requestId: "req-0000f353" });
      }
    },
  };

  await firstCloseEntered;
  const lease1 = new RenderSessionLease({
    client, version: "version", owner, context: "f3-close-503-retry", storage: journal, guard() {}, failure() {},
  });
  const startPromise = lease1.start();
  await closeEntered;

  // Concurrent stop() shares the exact same Close(S1) attempt.
  const firstStop = lease1.stop();
  releaseFirstClose();

  await assert.rejects(firstStop, (e: unknown) => e instanceof ApiError && e.status === 503);
  await assert.rejects(startPromise, (e: unknown) => e instanceof ApiError && e.status === 410 && e.code === "TARGET_GONE");
  assert.deepEqual(opened, ["sess-s1"]);
  assert.deepEqual(closed, ["sess-s1"], "concurrent stop() must NOT issue duplicate Close");

  // Retry stop() MUST retry Close(S1) and confirm 204 instead of silently resolving without Close.
  await lease1.stop();
  assert.deepEqual(closed, ["sess-s1", "sess-s1"], "subsequent stop() must retry Close(S1) until confirmed");

  // Only after Close(S1) is confirmed can a successor Open(S2) proceed.
  const lease2 = new RenderSessionLease({
    client, version: "version", owner, context: "f3-close-503-retry", storage: journal, guard() {}, failure() {},
  });
  try {
    const s2 = await lease2.start();
    assert.equal(s2.session_id, "sess-s2");
    assert.deepEqual(opened, ["sess-s1", "sess-s2"]);
  } finally {
    await lease2.stop().catch(() => undefined);
  }
});
