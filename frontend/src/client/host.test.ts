import assert from "node:assert/strict";
import { test } from "node:test";
import { HostHaeryongClient } from "./host.ts";
import { ShellController } from "./controller.ts";
import { ApiError, HostMountClosedError, StaleResponseError } from "./types.ts";
import type { HostIdentity, HostRequest, HostTransport } from "./host-contract.d.ts";
import { MemoryCredentialStore } from "./store.ts";
import { PersonalOperations } from "../app/screens/personal-operations.ts";

const origin = "https://shell.test";
const identity: HostIdentity = { principal_id: "owner", library_id: "library", scope: { kind: "owner" }, journalScopeId: "stable-host-scope" };
const caps = { library_id: "library", api_version: "1.0", runtime_generation: "runtime", stream_epoch: "epoch", unfiled_project_id: "project", features: {} };
const json = (data: unknown, status = 200) => new Response(JSON.stringify({ data }), { status });
const stream = (line: string) => new Response(line, { headers: { "Content-Type": "text/event-stream" } });

test("host reuses wire bodies, preconditions, receipts and passive intent without bearer or device calls", async () => {
  const requests: HostRequest[] = [];
  const transport: HostTransport = {
    identity: async () => identity,
    events: async () => stream(""),
    async request(req) {
      requests.push(req);
      if (req.method === "PUT" && req.path.includes("/review")) throw Error("reply dropped after commit");
      if (req.path.endsWith("/operations/key")) return json({ operation_id: "key", state: "completed", original_status: 200, result_metadata: { version_id: "v", state: "reviewed" } });
      if (req.path.includes("/entries?")) return json({ offset: 3 });
      if (req.path.includes("/file?")) return new Response(new Uint8Array([1, 2, 3]));
      return json({ version_id: "v", state: "reviewed" });
    },
  };
  const client = new HostHaeryongClient(transport, origin);
  assert.deepEqual(await client.hostIdentity(), identity);
  await client.reviewPut("v", { action: "complete", state: "reviewed" }, { ifMatch: '"prior"' }, "key");
  await client.passive().reviewGet("v");
  const bytes = new Uint8Array([1, 2, 3]);
  await client.putUploadEntry("u", { kind: "file", path: "a", bytes, chunkSha256: "0".repeat(64), offset: 0, final: true });
  const download = await client.fileStream("v", "a");
  assert.deepEqual(new Uint8Array(await new Response(download.body).arrayBuffer()), bytes);
  download.cancel();
  await assert.rejects(client.currentSession(), (error: ApiError) => error.status === 403);
  await assert.rejects(client.pair("device"), (error: ApiError) => error.status === 403);
  assert.equal(requests.filter(req => req.method === "PUT" && req.path.endsWith("/review")).length, 1);
  assert.equal(requests[0]?.headers.get("Idempotency-Key"), "key");
  assert.equal(requests[0]?.headers.get("If-Match"), '"prior"');
  assert.equal(requests[1]?.path, "/api/v1/operations/key");
  assert.equal(requests[2]?.passive, true);
  assert.deepEqual(requests[3]?.body, bytes);
  assert.equal(requests[4]?.signal.aborted, true);
  assert.ok(requests.every(req => !req.headers.has("Authorization")));
});

test("host stream cursor waits for the shared barrier and replaced authority fences pending reads", async () => {
  const cursors: Array<string | null> = [];
  const passive: boolean[] = [];
  const transportSignals: AbortSignal[] = [];
  let active = identity;
  let oldRead: ((response: Response) => void) | undefined;
  let finishBarrier = () => {};
  let barrierStarted = () => {};
  const pendingBarrier = new Promise<void>(resolve => { finishBarrier = resolve; });
  const seenBarrier = new Promise<void>(resolve => { barrierStarted = resolve; });
  const controller = new ShellController(new HostHaeryongClient({
    async identity({ passive: read }) { passive.push(read); return active; },
    async request(req) {
      if (req.path.endsWith("/capabilities")) return json(caps);
      return new Promise(resolve => { oldRead = resolve; });
    },
    async events({ cursor, signal }) {
      cursors.push(cursor);
      transportSignals.push(signal);
      return cursors.length === 1
        ? stream('id: epoch:1\nevent: resync.required\ndata: {"reason":"epoch_changed","stream_epoch":"epoch","head":"1","resume_cursor":"epoch:1"}\n\n')
        : new Response(new ReadableStream({ start(controller) { signal.addEventListener("abort", () => controller.close(), { once: true }); } }));
    },
  }, origin), new MemoryCredentialStore());
  const off = controller.subscribeInvalidation(async event => {
    if (event?.resync) { barrierStarted(); await pendingBarrier; }
  });
  try {
    await controller.verify();
    const before = controller.captureDispatchAuthority();
    const readGeneration = controller.readGeneration;
    const outstanding = controller.client.documentDetail("previous");
    await seenBarrier;
    assert.deepEqual(cursors, [null]);
    assert.equal(controller.isCurrentReadAuthority(before, readGeneration), false);
    assert.ok(passive.includes(true));
    finishBarrier();
    for (let attempt = 0; cursors.length < 2 && attempt < 100; attempt++) {
      await new Promise(resolve => setTimeout(resolve, 10));
    }
    assert.deepEqual(cursors, [null, "epoch:1"]);
    active = { ...identity, principal_id: "other", journalScopeId: "other-scope" };
    await controller.verify();
    oldRead?.(json({ document_id: "previous" }));
    await assert.rejects(outstanding, StaleResponseError);
    assert.equal(controller.journalScopeId, "other-scope");
    assert.equal(controller.isCurrentDispatchAuthority(before), false);
    assert.equal(transportSignals[1]?.aborted, true);
  } finally {
    finishBarrier();
    off();
    controller.stop();
  }
  assert.equal(transportSignals.at(-1)?.aborted, true);
});

test("the same owner and library retire recovery state on scope or journal identity changes", async () => {
  let active: HostIdentity = { ...identity, scope: { kind: "owner", actions: ["review", "read"], project_ids: ["b", "a"] } };
  const controller = new ShellController(new HostHaeryongClient({
    identity: async () => active,
    request: async () => json(caps),
    events: async ({ signal }) => new Response(new ReadableStream({
      start(stream) { signal.addEventListener("abort", () => stream.close(), { once: true }); },
    })),
  }, origin), new MemoryCredentialStore());
  const registration = { operationId: "old", name: "old", outcome: { state: "pending" as const } };
  try {
    await controller.verify();
    const before = controller.captureDispatchAuthority();
    const beforeRead = controller.readGeneration;
    const oldJournal = controller.journalStorage;
    oldJournal.setItem("pending", "old");
    const intents = controller.sourceWriteIntents();
    intents.registration = registration;
    controller.setPendingClockReconcile({ operationId: "clock", expectedConfigRevision: 1, anomalyDetectedAt: "", anomalyReason: "" });
    controller.registerPolicyCommitIntent("plan", 1, "policy");

    active = { ...active, scope: { kind: "owner", actions: ["read", "review", "read"], project_ids: ["a", "b"] } };
    await controller.verify();
    assert.ok(controller.isCurrentReadAuthority(before, beforeRead));
    assert.equal(controller.journalStorage, oldJournal);
    assert.equal(controller.sourceWriteIntents().registration, registration);

    active = { ...active, scope: { ...active.scope, actions: ["read"] } };
    await controller.verify();
    assert.equal(controller.authorityGeneration, before!.nonce + 1);
    assert.equal(controller.readGeneration, beforeRead + 1);
    assert.equal(controller.isCurrentDispatchAuthority(before), false);
    assert.equal(oldJournal.getItem("pending"), null);
    oldJournal.setItem("pending", "late write from the retired scope");
    assert.equal(controller.journalStorage.getItem("pending"), null);
    assert.notEqual(controller.sourceWriteIntents(), intents);
    assert.equal(controller.sourceWriteIntents().registration, null);
    assert.equal(controller.pendingClockReconcile(), null);
    assert.equal(controller.pendingPolicyRecovery(), null);

    controller.journalStorage.setItem("pending", "current");
    controller.sourceWriteIntents().registration = registration;
    active = { ...active, journalScopeId: "replacement-scope" };
    await controller.verify();
    assert.equal(controller.authorityGeneration, before!.nonce + 2);
    assert.equal(controller.readGeneration, beforeRead + 2);
    assert.equal(controller.journalStorage.getItem("pending"), null);
    assert.equal(controller.sourceWriteIntents().registration, null);
  } finally { controller.stop(); }
});

test("standalone host viewer teardown aborts an in-flight reading position and fences the queued save", async () => {
  const target = { version: "v", kind: "reading-position" as const, page: null };
  const requests: HostRequest[] = [];
  let recordPut!: (request: HostRequest) => void;
  const putStarted = new Promise<HostRequest>(resolve => { recordPut = resolve; });
  let releaseQueued!: () => void;
  const queuedJournalWrite = new Promise<void>(resolve => { releaseQueued = resolve; });
  let holdJournal = false;
  const client = new HostHaeryongClient({
    identity: async () => identity,
    events: async () => stream(""),
    async request(request) {
      requests.push(request);
      if (request.method === "PUT") {
        recordPut(request);
        return new Promise((_resolve, reject) => {
          request.signal.addEventListener("abort", () => reject(request.signal.reason), { once: true });
        });
      }
      return json({ exists: false, value: {}, revision: null, etag: null, page_position_url: null });
    },
  }, origin);
  const personal = new PersonalOperations(client, {
    read: () => [],
    write: () => holdJournal ? queuedJournalWrite : undefined,
  }, () => {});
  const first = personal.save(target, { page_path: "first.html", page_query: "", page_fragment: "", opened: true });
  const inFlight = await putStarted;
  holdJournal = true;
  const queued = personal.save(target, { page_path: "second.html", page_query: "", page_fragment: "", opened: true });
  assert.ok(personal.entry(target)?.queued);

  client.dispose();
  personal.dispose();
  assert.equal(inFlight.signal.aborted, true);
  releaseQueued();
  await assert.rejects(queued);
  await first;
  await assert.rejects(client.passive().personalGet(target.kind, target.version), HostMountClosedError);
  assert.deepEqual(requests.map(request => request.method), ["GET", "PUT"]);
});
