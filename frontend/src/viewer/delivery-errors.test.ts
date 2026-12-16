import { test } from "node:test";
import assert from "node:assert/strict";
import { ApiError, NetworkError, UncertainResponseError } from "../client/types.ts";
import { HttpHaeryongClient } from "../client/http.ts";
import { HostHaeryongClient } from "../client/host.ts";
import { ShellController } from "../client/controller.ts";
import { MemoryCredentialStore } from "../client/store.ts";
import { createNativePort } from "../client/native-wire.ts";
import { connectionDestination } from "../app/routes.ts";
import { draftPreviewPolicy } from "../app/screens/viewer-visibility.ts";
import {
  classifyDeliveryError,
  classifyDocumentLifecycleClosed,
  classifyHostedDraftPreviewBlocked,
  createFrameLoadTracker,
  isFatalDraftChannelError,
  scrubDiagnosticText,
  ViewerConnectionError,
} from "./delivery-errors.ts";

test("T-017-04-01: 401 standalone vs Gul hosted preserves shell diagnostics and never leaks /connect in Gul", () => {
  for (const code of ["AUTH_REQUIRED", "SESSION_EXPIRED", "SESSION_REVOKED"] as const) {
    const err = new ApiError(401, code, false, 0, {}, { requestId: "req-4010aaaa1111", operation: "reader_open" });
    const standalone = classifyDeliveryError(err, { hosted: false });
    assert.equal(standalone.kind, "auth_required");
    assert.equal(standalone.closeIframe, true);
    assert.equal(standalone.revokeProtectedReader, true);
    assert.notEqual(standalone.title, "이 문서를 더 이상 표시할 수 없습니다.");
    assert.equal(standalone.diagnostics.httpStatus, 401);
    assert.equal(standalone.diagnostics.code, code);
    assert.equal(standalone.diagnostics.requestId, "req-4010aaaa1111");
    assert.equal(standalone.diagnostics.operation, "reader_open");
    assert.ok(standalone.actions.some((a) => a.kind === "connect" && a.href === "/connect"));

    const hosted = classifyDeliveryError(err, { hosted: true });
    assert.equal(hosted.kind, "auth_required");
    assert.equal(hosted.closeIframe, true);
    assert.equal(hosted.revokeProtectedReader, true);
    assert.ok(hosted.actions.some((a) => a.kind === "host_reconnect"));
    assert.equal(hosted.actions.some((a) => a.kind === "connect" || a.href === "/connect"), false);
    assert.equal(hosted.guidance.includes("/connect"), false, "Gul hosted 401 guidance must never leak /connect");
    assert.ok(hosted.copyText.includes("HTTP 401"));
    assert.ok(hosted.copyText.includes(`code: ${code}`));
    assert.ok(hosted.copyText.includes("Request ID: req-4010aaaa1111"));
  }
});

test("T-017-04-01: 403 distinguishes standalone Tailscale/Origin vs Gul hosted boundary and honors remote error.details ceiling", () => {
  const originErr = new ApiError(
    403,
    "ORIGIN_REJECTED",
    false,
    0,
    { reason: "null_origin_rejected" },
    { requestId: "550e8400-e29b-41d4-a716-446655440000", operation: "reader_open" },
  );
  const standalone = classifyDeliveryError(originErr, { hosted: false });
  assert.equal(standalone.kind, "origin_or_access_denied");
  assert.equal(standalone.revokeProtectedReader, true);
  assert.match(standalone.guidance, /Tailscale|external_base_url|tailscale serve/);
  assert.equal(standalone.diagnostics.httpStatus, 403);
  assert.equal(standalone.diagnostics.code, "ORIGIN_REJECTED");
  assert.equal(standalone.diagnostics.reason, "null_origin_rejected");
  assert.equal(standalone.diagnostics.requestId, "550e8400-e29b-41d4-a716-446655440000");
  assert.ok(standalone.actions.some((a) => a.kind === "open_settings" && a.href === "/settings"));

  // Gul remote projection ceiling strips error.details (reason absent): never fabricate reason, never leak /connect.
  const gulRemoteForbidden = new ApiError(403, "FORBIDDEN", false, 0, {}, { requestId: "req-000000000001", operation: "draft_open" });
  const hostedDraft = classifyDeliveryError(gulRemoteForbidden, { hosted: true, draft: true });
  assert.equal(hostedDraft.kind, "origin_or_access_denied");
  assert.equal(hostedDraft.diagnostics.httpStatus, 403);
  assert.equal(hostedDraft.diagnostics.code, "FORBIDDEN");
  assert.equal(hostedDraft.diagnostics.reason, null);
  assert.equal(hostedDraft.copyText.includes("reason:"), false);
  assert.equal(hostedDraft.actions.some((a) => a.kind === "connect" || a.href === "/connect"), false);
  assert.ok(hostedDraft.actions.some((a) => a.kind === "host_reconnect"));
  assert.ok(hostedDraft.actions.some((a) => a.kind === "close_preview"));

  const gulShellMismatch = new ApiError(403, "FORBIDDEN", false, 0, { reason: "shell_origin_scope_mismatch" }, { operation: "reader_open" });
  const hostedShell = classifyDeliveryError(gulShellMismatch, { hosted: true });
  assert.equal(hostedShell.kind, "origin_or_access_denied");
  assert.equal(hostedShell.diagnostics.reason, "shell_origin_scope_mismatch");
  assert.equal(hostedShell.diagnostics.requestId, null);
  assert.equal(hostedShell.actions.some((a) => a.kind === "connect"), false);
});

test("T-017-04-01 & T-017-04-03: 404 unknown render session vs 404/410 deleted or trashed document", () => {
  // 404 unknown/expired render session (explicit reason or session-control renew/close even under Gul remote ceiling) -> recoverable reopen.
  const unknownByReason = classifyDeliveryError(
    new ApiError(404, "NOT_FOUND", false, 0, { reason: "render_session_not_found" }, { requestId: "req-00000404", operation: "reader_open" }),
  );
  assert.equal(unknownByReason.kind, "render_session_expired");
  assert.equal(unknownByReason.revokeProtectedReader, false);
  assert.notEqual(unknownByReason.title, "이 문서를 더 이상 표시할 수 없습니다.");
  assert.ok(unknownByReason.actions.some((a) => a.kind === "reopen_session"));

  const unknownByCode = classifyDeliveryError(
    new ApiError(404, "RENDER_SESSION_NOT_FOUND", false, 0, {}, { operation: "reader_renew" }),
  );
  assert.equal(unknownByCode.kind, "render_session_expired");
  assert.equal(unknownByCode.revokeProtectedReader, false);

  // Gul remote ceiling strips details.reason on renew 404: still classified as recoverable render session, NOT deleted doc.
  const gulRenew404 = classifyDeliveryError(
    new ApiError(404, "NOT_FOUND", false, 0, {}, { operation: "reader_renew" }),
    { hosted: true },
  );
  assert.equal(gulRenew404.kind, "render_session_expired");
  assert.equal(gulRenew404.revokeProtectedReader, false);
  assert.equal(gulRenew404.diagnostics.reason, null);

  // Missing page during render-bootstrap on a readable document keeps Reader alive.
  const missingPage = classifyDeliveryError(
    new ApiError(404, "NOT_FOUND", false, 0, {}, { operation: "reader_bootstrap" }),
  );
  assert.equal(missingPage.revokeProtectedReader, false);
  assert.notEqual(missingPage.title, "이 문서를 더 이상 표시할 수 없습니다.");

  // 404 deleted/trashed document -> immediately closes iframe & revokes protected Reader, directing to /trash and /library.
  const deletedDoc404 = classifyDeliveryError(
    new ApiError(404, "NOT_FOUND", false, 0, {}, { requestId: "req-d0c00404", operation: "document_load" }),
  );
  assert.equal(deletedDoc404.kind, "document_unavailable");
  assert.equal(deletedDoc404.closeIframe, true);
  assert.equal(deletedDoc404.revokeProtectedReader, true);
  assert.equal(deletedDoc404.title, "이 문서를 더 이상 표시할 수 없습니다.");
  assert.ok(deletedDoc404.actions.some((a) => a.kind === "open_trash" && a.href === "/trash"));
  assert.ok(deletedDoc404.actions.some((a) => a.kind === "open_library" && a.href === "/library"));

  // 410 TARGET_GONE -> immediately closes iframe & revokes protected Reader.
  const gone410 = classifyDeliveryError(
    new ApiError(410, "TARGET_GONE", false, 0, {}, { requestId: "req-d0c00410", operation: "reader_open" }),
  );
  assert.equal(gone410.kind, "document_unavailable");
  assert.equal(gone410.closeIframe, true);
  assert.equal(gone410.revokeProtectedReader, true);
  assert.equal(gone410.title, "이 문서를 더 이상 표시할 수 없습니다.");
  assert.equal(gone410.diagnostics.httpStatus, 410);
  assert.ok(gone410.copyText.includes("HTTP 410"));
  assert.ok(gone410.copyText.includes("code: TARGET_GONE"));
  assert.ok(gone410.copyText.includes("Request ID: req-d0c00410"));
});

test("T-017-04-01: 409 strictly distinguishes all 4 sub-cases (lifecycle, OPERATION_CONFLICT, OPERATION_RECONCILIATION_REQUIRED, stale/closed session)", () => {
  // 1. OPERATION_CONFLICT
  const conflict = classifyDeliveryError(
    new ApiError(409, "OPERATION_CONFLICT", false, 0, {}, { requestId: "req-00004091", operation: "reader_open" }),
  );
  assert.equal(conflict.kind, "operation_conflict");
  assert.equal(conflict.revokeProtectedReader, false);
  assert.ok(conflict.actions.some((a) => a.kind === "retry_fresh_key"));

  // 2. OPERATION_RECONCILIATION_REQUIRED
  const reconcile = classifyDeliveryError(
    new ApiError(409, "OPERATION_RECONCILIATION_REQUIRED", false, 0, {}, { requestId: "req-00004092", operation: "reader_open" }),
  );
  assert.equal(reconcile.kind, "reconciliation_required");
  assert.equal(reconcile.revokeProtectedReader, false);
  assert.ok(reconcile.actions.some((a) => a.kind === "reconcile_operation"));

  // 3. render_session_closed & render_session_stale
  for (const reason of ["render_session_closed", "render_session_stale"] as const) {
    const stale = classifyDeliveryError(
      new ApiError(409, "INVALID_TRANSITION", false, 0, { reason }, { requestId: "req-00004093", operation: "reader_renew" }),
    );
    assert.equal(stale.kind, "render_session_stale");
    assert.equal(stale.revokeProtectedReader, false);
    assert.equal(stale.diagnostics.reason, reason);
    assert.ok(stale.actions.some((a) => a.kind === "reopen_session"));
  }

  // 4. Lifecycle revocation conflict (trashed/purged/delivery_denied) — archived alone does NOT prove revocation.
  for (const details of [
    { lifecycle: "trash" },
    { lifecycle: "purged" },
    { reason: "delivery_denied" },
  ]) {
    const life = classifyDeliveryError(
      new ApiError(409, "INVALID_TRANSITION", false, 0, details, { operation: "reader_renew" }),
    );
    assert.equal(life.kind, "document_unavailable");
    assert.equal(life.closeIframe, true);
    assert.equal(life.revokeProtectedReader, true);
    assert.equal(life.title, "이 문서를 더 이상 표시할 수 없습니다.");
    assert.ok(life.actions.some((a) => a.kind === "open_trash"));
    assert.ok(life.actions.some((a) => a.kind === "open_library"));
  }
});

test("T-017-04-01: 503 distinguishes FEATURE_NOT_READY vs SERVICE_RECOVERING with standalone Settings guidance", () => {
  const notReady = classifyDeliveryError(
    new ApiError(503, "FEATURE_NOT_READY", false, 0, { reason: "renderer_remote_ingress" }, { requestId: "req-00005031", operation: "reader_open" }),
    { hosted: false },
  );
  assert.equal(notReady.kind, "feature_not_ready");
  assert.equal(notReady.revokeProtectedReader, false);
  assert.equal(notReady.diagnostics.httpStatus, 503);
  assert.equal(notReady.diagnostics.code, "FEATURE_NOT_READY");
  assert.equal(notReady.diagnostics.reason, "renderer_remote_ingress");
  assert.ok(notReady.actions.some((a) => a.kind === "open_settings" && a.href === "/settings"));

  const notReadyHosted = classifyDeliveryError(
    new ApiError(503, "FEATURE_NOT_READY", false, 0, {}, { operation: "reader_open" }),
    { hosted: true },
  );
  assert.equal(notReadyHosted.kind, "feature_not_ready");
  assert.equal(notReadyHosted.actions.some((a) => a.kind === "open_settings"), false);

  const recovering = classifyDeliveryError(
    new ApiError(503, "SERVICE_RECOVERING", true, 2, {}, { requestId: "req-00005032", operation: "reader_open" }),
    { hosted: false },
  );
  assert.equal(recovering.kind, "service_recovering");
  assert.equal(recovering.revokeProtectedReader, false);
  assert.ok(recovering.actions.some((a) => a.kind === "reopen_session"));
  assert.ok(recovering.actions.some((a) => a.kind === "open_settings"));
});

test("T-017-04-01 & T-017-04-02: iframe load / ViewerChannel handshake failure and network error NEVER fabricate HTTP status or request_id", () => {
  const handshake = classifyDeliveryError(
    new ViewerConnectionError("handshake_timeout", "VIEWER_HANDSHAKE_TIMEOUT", "timeout", "handshake_timeout"),
    { operation: "viewer_handshake" },
  );
  assert.equal(handshake.kind, "viewer_connection_failed");
  assert.equal(handshake.title, "뷰어 연결 실패");
  assert.equal(handshake.revokeProtectedReader, false);
  assert.equal(handshake.diagnostics.httpStatus, null);
  assert.equal(handshake.diagnostics.requestId, null);
  assert.equal(handshake.diagnostics.code, "VIEWER_HANDSHAKE_TIMEOUT");
  assert.equal(handshake.diagnostics.reason, "handshake_timeout");
  assert.equal(handshake.copyText.includes("HTTP "), false);
  assert.equal(handshake.copyText.includes("Request ID:"), false);
  assert.ok(handshake.actions.some((a) => a.kind === "reopen_session"));
  assert.ok(handshake.actions.some((a) => a.kind === "reload_page"));
  assert.ok(handshake.copyText.includes("code: VIEWER_HANDSHAKE_TIMEOUT"));
  assert.ok(handshake.copyText.includes("reason: handshake_timeout"));

  const iframeLoad = classifyDeliveryError(
    new ViewerConnectionError("iframe_load", "IFRAME_LOAD_FAILED", "load error", "iframe_load_error"),
  );
  assert.equal(iframeLoad.kind, "viewer_connection_failed");
  assert.equal(iframeLoad.diagnostics.operation, "viewer_load");
  assert.equal(iframeLoad.diagnostics.httpStatus, null);
  assert.equal(iframeLoad.diagnostics.requestId, null);

  for (const netErr of [new NetworkError(), new UncertainResponseError(), new ApiError(0, "NETWORK_ERROR", true)]) {
    const net = classifyDeliveryError(netErr, { operation: "reader_open" });
    assert.equal(net.kind, "network_error");
    assert.equal(net.diagnostics.httpStatus, null);
    assert.equal(net.diagnostics.requestId, null);
    assert.equal(net.copyText.includes("HTTP "), false);
    assert.equal(net.copyText.includes("Request ID:"), false);
  }
});

test("T-017-04-02: secret scrubbing removes bearer tokens, cookies, capability tokens, raw Host, and raw hex from diagnostics", () => {
  const capToken = "a".repeat(64);
  const poisoned = new ApiError(
    403,
    `Bearer_${capToken}`,
    false,
    0,
    { reason: `https://my-host.tail1234.ts.net:9270/r/${capToken}/index.html` },
    { requestId: `Cookie=session_secret_${capToken}`, operation: "reader_open" },
  );
  const classified = classifyDeliveryError(poisoned, { activeCapabilityToken: capToken });
  assert.equal(classified.diagnostics.code, null);
  assert.equal(classified.diagnostics.reason, null);
  assert.equal(classified.diagnostics.requestId, null);
  assert.equal(classified.copyText.includes(capToken), false);
  assert.equal(classified.copyText.includes("tail1234"), false);
  assert.equal(classified.copyText.includes("Cookie"), false);

  const scrubbed = scrubDiagnosticText(
    `Authorization: Bearer secret-xyz Cookie: sid=999 Host: node.ts.net:9270 /rd/${capToken}/p.html https://node.ts.net:9270/api`,
    capToken,
  );
  assert.equal(scrubbed.includes("secret-xyz"), false);
  assert.equal(scrubbed.includes("sid=999"), false);
  assert.equal(scrubbed.includes("node.ts.net"), false);
  assert.equal(scrubbed.includes(capToken), false);
});

test("T-017-04-02: ApiHaeryongClient and NativeWire extract observed request_id and operation without fabricating absent IDs", async () => {
  const originalFetch = globalThis.fetch;
  try {
    // 1. JSON top-level request_id + Haeryong-Request-Id header (header wins on stored-error replay).
    globalThis.fetch = (async () => new Response(
      JSON.stringify({ error: { code: "OPERATION_CONFLICT", retryable: false, details: {} }, request_id: "req-stored-old-0001" }),
      { status: 409, headers: { "Content-Type": "application/json", "Haeryong-Request-Id": "req-live-header-0002" } },
    )) as typeof fetch;
    const http = new HttpHaeryongClient();
    await assert.rejects(
      http.renderSessionOpen("ver-1", "00000000-0000-4000-8000-000000000001"),
      (err: unknown) => {
        assert.ok(err instanceof ApiError);
        assert.equal(err.status, 409);
        assert.equal(err.code, "OPERATION_CONFLICT");
        assert.equal(err.operation, "reader_open");
        assert.equal(err.requestId, "req-live-header-0002");
        return true;
      },
    );

    // 2. JSON error.request_id without header.
    globalThis.fetch = (async () => new Response(
      JSON.stringify({ error: { code: "ORIGIN_REJECTED", retryable: false, details: { reason: "host_rejected" }, request_id: "req-body-err-0003" } }),
      { status: 403, headers: { "Content-Type": "application/json" } },
    )) as typeof fetch;
    await assert.rejects(
      http.draftRenderSessionCreate("draft-1", "index.html", '"etag-1"', "00000000-0000-4000-8000-000000000002"),
      (err: unknown) => {
        assert.ok(err instanceof ApiError);
        assert.equal(err.status, 403);
        assert.equal(err.operation, "draft_open");
        assert.equal(err.requestId, "req-body-err-0003");
        return true;
      },
    );

    // 3. Non-JSON proxy 502 with NO Haeryong-Request-Id header -> requestId MUST stay null!
    globalThis.fetch = (async () => new Response("<html>Bad Gateway</html>", { status: 502, headers: { "Content-Type": "text/html" } })) as typeof fetch;
    await assert.rejects(
      http.renderSessionRenew("ver-1", "sess-1"),
      (err: unknown) => {
        assert.ok(err instanceof ApiError);
        assert.equal(err.status, 502);
        assert.equal(err.code, "TRANSPORT_ERROR");
        assert.equal(err.operation, "reader_renew");
        assert.equal(err.requestId, null);
        return true;
      },
    );

    // 4. HostHaeryongClient extracts observed header request_id and logical operation.
    const host = new HostHaeryongClient({
      request: async () => new Response(
        JSON.stringify({ error: { code: "FORBIDDEN", retryable: false } }),
        { status: 403, headers: { "Content-Type": "application/json", "Haeryong-Request-Id": "req-cockpit-0004" } },
      ),
      events: async () => new Response("", { status: 200 }),
      identity: async () => null,
    }, "https://gul.test");
    await assert.rejects(
      host.documentDetail("doc-1"),
      (err: unknown) => {
        assert.ok(err instanceof ApiError);
        assert.equal(err.status, 403);
        assert.equal(err.operation, "document_load");
        assert.equal(err.requestId, "req-cockpit-0004");
        return true;
      },
    );
  } finally {
    globalThis.fetch = originalFetch;
  }

  // 5. NativeWire preserves observed request_id and maps logical operation (never fabricates when absent).
  const port = createNativePort({
    async invoke(op) {
      if (op === "renderSessionOpen") {
        return { ok: false, error: { status: 503, code: "SERVICE_RECOVERING", retryable: true, request_id: "req-native-0005", details: {} } };
      }
      return { ok: false, error: { status: 404, code: "NOT_FOUND", retryable: false, details: { reason: "render_session_not_found" } } };
    },
  });
  await assert.rejects(
    port.call("renderSessionOpen", { version_id: "v", operation_id: "op" }),
    (err: unknown) => err instanceof ApiError && err.operation === "reader_open" && err.requestId === "req-native-0005",
  );
  await assert.rejects(
    port.call("draftRenderSessionRenew", { draft_id: "d", session_id: "s" }),
    (err: unknown) => err instanceof ApiError && err.operation === "draft_renew" && err.requestId === null,
  );
});

test("T-017-04-03: DraftPreview parity and explicit lifecycle trash closure", () => {
  const closed = classifyDocumentLifecycleClosed("trash", false);
  assert.equal(closed.kind, "document_unavailable");
  assert.equal(closed.title, "이 문서를 더 이상 표시할 수 없습니다.");
  assert.equal(closed.diagnostics.httpStatus, null);
  assert.equal(closed.diagnostics.requestId, null);
  assert.ok(closed.actions.some((a) => a.kind === "open_trash" && a.href === "/trash"));
  assert.ok(closed.actions.some((a) => a.kind === "open_library" && a.href === "/library"));

  const draft404Session = classifyDeliveryError(
    new ApiError(404, "NOT_FOUND", false, 0, { reason: "render_session_not_found" }, { requestId: "req-draft-rs", operation: "draft_renew" }),
    { draft: true },
  );
  assert.equal(draft404Session.kind, "render_session_expired");
  assert.equal(draft404Session.revokeProtectedReader, false);
  assert.ok(draft404Session.actions.some((a) => a.kind === "reopen_session"));
  assert.ok(draft404Session.actions.some((a) => a.kind === "close_preview"));

  const draft410 = classifyDeliveryError(
    new ApiError(410, "TARGET_GONE", false, 0, {}, { operation: "draft_open" }),
    { draft: true },
  );
  assert.equal(draft410.kind, "document_unavailable");
  assert.equal(draft410.closeIframe, true);
  assert.ok(draft410.actions.some((a) => a.kind === "close_preview"));
});

test("F1: prepareReconnect clears stale verified standalone session so /connect?return=... never bounces back to Reader", async () => {
  const originalLocation = Object.getOwnPropertyDescriptor(globalThis, "location");
  const originalFetch = globalThis.fetch;
  Object.defineProperty(globalThis, "location", {
    value: new URL("https://haeryong.test/documents/12345678-1234-1234-1234-123456789abc/versions/87654321-4321-4321-4321-cba987654321"),
    configurable: true,
  });
  const capsPayload = {
    library_id: "lib-1",
    api_version: "1.0",
    runtime_generation: "gen-1",
    stream_epoch: "epoch-1",
    unfiled_project_id: "unfiled",
    features: { reader: true },
  };
  const sessionPayload = {
    session_id: "sess-1",
    principal_id: "owner-1",
    library_id: "lib-1",
    device_label: "Test",
    origin: "https://haeryong.test",
    state: "active",
    created_at: "2026-10-17T00:00:00Z",
    last_seen_at: "2026-10-17T00:00:00Z",
    expires_at: null,
    revision: 1,
    etag: '"s1"',
    scope: { kind: "owner" },
  };
  let controller: ShellController | null = null;
  let hostController: ShellController | null = null;
  try {
    let sessionChecks = 0;
    globalThis.fetch = (async (input: string | URL | Request) => {
      const url = new URL(typeof input === "string" ? input : input instanceof URL ? input.href : input.url, "https://haeryong.test");
      if (url.pathname === "/api/v1/capabilities") return Response.json({ data: capsPayload });
      if (url.pathname === "/api/v1/session") { sessionChecks++; return Response.json({ data: sessionPayload }); }
      return new Response("", { status: 200, headers: { "Content-Type": "text/event-stream" } });
    }) as typeof fetch;

    const store = new MemoryCredentialStore();
    store.write("tok-valid");
    controller = new ShellController(new HttpHaeryongClient(), store);
    await controller.verify();
    assert.equal(controller.state.phase, "verified");

    const readerPath = "/documents/12345678-1234-1234-1234-123456789abc/versions/87654321-4321-4321-4321-cba987654321";
    const connectUrl = "/connect?" + new URLSearchParams({ return: readerPath });
    // Before prepareReconnect, verified state would bounce straight back to Reader.
    assert.equal(connectionDestination(controller.state.phase, connectUrl), readerPath);

    // Clicking standalone reconnect invalidates stale verified state BEFORE navigating.
    controller.prepareReconnect("SESSION_EXPIRED");
    assert.equal(controller.state.phase, "unauthenticated");
    assert.equal(store.read(), null);
    assert.equal(connectionDestination(controller.state.phase, connectUrl), null, "must stay on /connect without bouncing back");

    // Once user re-authenticates, /connect?return=... resumes the original Reader URL.
    store.write("tok-new");
    await controller.verify();
    assert.equal(controller.state.phase, "verified");
    assert.equal(connectionDestination(controller.state.phase, connectUrl), readerPath);
    assert.ok(sessionChecks >= 2);

    // In Gul hostMode, prepareReconnect triggers host verify() without touching standalone credentials.
    let hostVerifyCalls = 0;
    const hostClient = new HostHaeryongClient({
      request: async ({ path }) => {
        if (path === "/api/v1/capabilities") return Response.json({ data: capsPayload });
        return Response.json({ data: { ...sessionPayload, session_id: "sess-h", origin: "https://gul.test" } });
      },
      events: async () => new Response("", { status: 200 }),
      identity: async () => {
        hostVerifyCalls++;
        return {
          principal_id: "owner-1",
          library_id: "lib-1",
          origin: "https://gul.test",
          scope: { kind: "owner" },
          journalScopeId: "gul-scope-1",
        };
      },
    }, "https://gul.test");
    hostController = new ShellController(hostClient, new MemoryCredentialStore());
    await hostController.verify();
    assert.equal(hostController.hostMode, true);
    assert.equal(hostController.state.phase, "verified");
    const beforeHost = hostVerifyCalls;
    hostController.prepareReconnect("AUTH_REQUIRED");
    await new Promise((r) => setTimeout(r, 10));
    assert.ok(hostVerifyCalls > beforeHost, "Gul hostMode prepareReconnect must trigger host verify()");
  } finally {
    hostController?.stop();
    controller?.stop();
    globalThis.fetch = originalFetch;
    if (originalLocation) Object.defineProperty(globalThis, "location", originalLocation);
    else Reflect.deleteProperty(globalThis, "location");
  }
});

test("F2 & F4: reader_bootstrap and version_files/document_load failures surface observed API errors and enforce revocation", () => {
  const boot410 = classifyDeliveryError(
    new ApiError(410, "TARGET_GONE", false, 0, { reason: "document_purged" }, { requestId: "550e8400-e29b-41d4-a716-446655440001", operation: "reader_bootstrap" }),
  );
  assert.equal(boot410.kind, "document_unavailable");
  assert.equal(boot410.revokeProtectedReader, true);
  assert.equal(boot410.diagnostics.httpStatus, 410);
  assert.equal(boot410.diagnostics.requestId, "550e8400-e29b-41d4-a716-446655440001");

  const boot503 = classifyDeliveryError(
    new ApiError(503, "SERVICE_RECOVERING", true, 3, {}, { requestId: "req-boot503", operation: "reader_bootstrap" }),
  );
  assert.equal(boot503.kind, "service_recovering");
  assert.equal(boot503.revokeProtectedReader, false);
  assert.equal(boot503.diagnostics.httpStatus, 503);

  const files410 = classifyDeliveryError(
    new ApiError(410, "TARGET_GONE", false, 0, {}, { requestId: "req-files410", operation: "version_files" }),
  );
  assert.equal(files410.kind, "document_unavailable");
  assert.equal(files410.revokeProtectedReader, true);

  const files404 = classifyDeliveryError(
    new ApiError(404, "NOT_FOUND", false, 0, {}, { operation: "version_files" }),
  );
  assert.equal(files404.kind, "document_unavailable");
  assert.equal(files404.revokeProtectedReader, true);

  const files503 = classifyDeliveryError(
    new ApiError(503, "SERVICE_RECOVERING", true, 1, {}, { operation: "version_files" }),
  );
  assert.equal(files503.kind, "service_recovering");
  assert.equal(files503.revokeProtectedReader, false);
});

test("F5: complete secret scrubbing blocks multi-cookie headers, host=values, hostname:port reasons, req-<64-hex>, and multi-encoded capability URLs", () => {
  const capHex = "deadbeef".repeat(8); // 64 hex
  // 1. Multi-cookie Cookie / Set-Cookie header + activeToken inside Cookie + bracketed Authorization header
  const activeTok = "deadbeef".repeat(4); // 32 hex
  const scrubbedCookie = scrubDiagnosticText("Cookie: sid=demo; second=demo2; third=secret3\nSet-Cookie: auth=xyz; HttpOnly");
  assert.equal(scrubbedCookie.includes("demo"), false);
  assert.equal(scrubbedCookie.includes("demo2"), false);
  assert.equal(scrubbedCookie.includes("secret3"), false);
  assert.equal(scrubbedCookie.includes("auth=xyz"), false);

  const scrubbedActiveCookie = scrubDiagnosticText(`Cookie:sid=${activeTok}; second=demo2`, activeTok);
  assert.equal(scrubbedActiveCookie.includes(activeTok), false);
  assert.equal(scrubbedActiveCookie.includes("second=demo2"), false);

  const scrubbedBracketAuth = scrubDiagnosticText("[Authorization: Basic dummy]");
  assert.equal(scrubbedBracketAuth.includes("Basic"), false);
  assert.equal(scrubbedBracketAuth.includes("dummy"), false);

  // 2. host=demo.invalid & hostname:port in text and structured fields
  const scrubbedHost = scrubDiagnosticText("rejected host=demo.invalid target demo.invalid:9270");
  assert.equal(scrubbedHost.includes("demo.invalid"), false);
  assert.equal(scrubbedHost.includes("9270"), false);

  // 3. details.reason = "demo.invalid:9270" rejected by canonical reason regex
  const hostInReason = classifyDeliveryError(
    new ApiError(403, "FORBIDDEN", false, 0, { reason: "demo.invalid:9270" }, { operation: "reader_open" }),
  );
  assert.equal(hostInReason.diagnostics.reason, null);
  assert.equal(hostInReason.copyText.includes("demo.invalid"), false);

  // 4. Canonical Go server requestId formats accepted; non-canonical & secret-like IDs rejected
  for (const badId of [`req-${capHex}`, "req-123456", "req-private_value", "req-UPPER1234"]) {
    const rejected = classifyDeliveryError(
      new ApiError(403, "FORBIDDEN", false, 0, {}, { requestId: badId, operation: "reader_open" }),
    );
    assert.equal(rejected.diagnostics.requestId, null, `must reject non-canonical requestId ${badId}`);
    assert.equal(rejected.copyText.includes(badId), false);
  }

  for (const goodId of [
    "550e8400-e29b-41d4-a716-446655440000",
    "12345678-9abc-4d",
    "0123456789abcdef",
    "req-550e8400-e29b-41d4-a716-446655440000",
    "req-abcdef1234567890",
  ]) {
    const accepted = classifyDeliveryError(
      new ApiError(403, "FORBIDDEN", false, 0, {}, { requestId: goodId, operation: "reader_open" }),
    );
    assert.equal(accepted.diagnostics.requestId, goodId, `must accept canonical server requestId ${goodId}`);
  }

  // 5. Multi-percent-encoded capability URL /r/<token> in viewer.error text
  const encodedCap = `%252fr%252f${capHex}%252findex.html`;
  const scrubbedEncoded = scrubDiagnosticText(`failed loading ${encodedCap} in iframe`, capHex);
  assert.equal(scrubbedEncoded.includes(capHex), false);
  assert.equal(scrubbedEncoded.includes("deadbeef"), false);
});

test("F6: local Companion facade errors omit unobserved HTTP <status> from diagnostics and copyText", async () => {
  const port = createNativePort({
    async invoke(op) {
      if (op === "renderSessionOpen") {
        return { ok: false, error: { status: 503, code: "NATIVE_SESSION_NOT_ATTACHED", retryable: false, details: {} } };
      }
      return { ok: false, error: { status: 404, code: "RENDER_SESSION_NOT_FOUND", retryable: false, details: {} } };
    },
  });

  let nativeAuthErr: unknown;
  try { await port.call("renderSessionOpen", { version_id: "v", operation_id: "op" }); } catch (e) { nativeAuthErr = e; }
  assert.ok(nativeAuthErr instanceof ApiError);
  assert.equal(nativeAuthErr.statusObserved, false);
  const authClassified = classifyDeliveryError(nativeAuthErr, { operation: "reader_open" });
  assert.equal(authClassified.kind, "auth_required");
  assert.equal(authClassified.diagnostics.httpStatus, null);
  assert.equal(authClassified.diagnostics.code, "NATIVE_SESSION_NOT_ATTACHED");
  assert.equal(authClassified.copyText.includes("HTTP "), false);

  let nativeSessionErr: unknown;
  try { await port.call("renderSessionRenew", { version_id: "v", session_id: "s" }); } catch (e) { nativeSessionErr = e; }
  assert.ok(nativeSessionErr instanceof ApiError);
  assert.equal(nativeSessionErr.statusObserved, false);
  const sessionClassified = classifyDeliveryError(nativeSessionErr, { operation: "reader_renew" });
  assert.equal(sessionClassified.kind, "render_session_expired");
  assert.equal(sessionClassified.diagnostics.httpStatus, null);
  assert.equal(sessionClassified.copyText.includes("HTTP 404"), false);
});

test("F7: draftPreviewPolicy blocks Gul remote Draft Open pre-call without leaking /connect while allowing local Gul and Haeryong", () => {
  const caps = { features: { drafts: true } } as unknown as import("../client/types.ts").Capabilities;
  assert.deepEqual(draftPreviewPolicy(false, "https://haeryong.tailnet.ts.net", caps), { allowed: true, reason: null });
  assert.deepEqual(draftPreviewPolicy(true, "http://127.0.0.1:9270", caps), { allowed: true, reason: null });
  assert.deepEqual(draftPreviewPolicy(true, "http://localhost:9270", caps), { allowed: true, reason: null });
  assert.deepEqual(draftPreviewPolicy(true, "http://[::1]:9270", caps), { allowed: true, reason: null });
  assert.deepEqual(
    draftPreviewPolicy(true, "https://gul.tailnet.ts.net:9443", caps),
    { allowed: false, reason: "remote_draft_preview_disallowed" },
  );
  assert.deepEqual(
    draftPreviewPolicy(true, "http://127.0.0.1:9270", { features: { drafts: false } } as unknown as import("../client/types.ts").Capabilities),
    { allowed: false, reason: "feature_not_ready" },
  );

  const blocked = classifyHostedDraftPreviewBlocked("remote_draft_preview_disallowed");
  assert.equal(blocked.kind, "origin_or_access_denied");
  assert.equal(blocked.diagnostics.httpStatus, null);
  assert.equal(blocked.diagnostics.requestId, null);
  assert.equal(blocked.diagnostics.reason, "remote_draft_preview_disallowed");
  assert.equal(blocked.actions.some((a) => a.kind === "connect" || a.href === "/connect"), false);
  assert.equal(blocked.guidance.includes("/connect"), false);
  assert.ok(blocked.actions.some((a) => a.kind === "close_preview"));
});

test("F9: honors retryable on 503 SERVICE_RECOVERING and avoids false deletion claims on detail-stripped Gul 409 and non-JSON proxy 404/410", () => {
  // 1. 503 SERVICE_RECOVERING retryable: true vs false
  const transient503 = classifyDeliveryError(
    new ApiError(503, "SERVICE_RECOVERING", true, 2, {}, { requestId: "req-503-yes", operation: "reader_open" }),
    { hosted: false },
  );
  assert.equal(transient503.tone, "warning");
  assert.equal(transient503.diagnostics.retryable, true);
  assert.equal(transient503.actions[0]?.kind, "reopen_session");

  const persistent503 = classifyDeliveryError(
    new ApiError(503, "SERVICE_RECOVERING", false, 0, {}, { requestId: "req-503-no", operation: "reader_open" }),
    { hosted: false },
  );
  assert.equal(persistent503.tone, "danger");
  assert.equal(persistent503.diagnostics.retryable, false);
  assert.notEqual(persistent503.title, transient503.title);
  assert.ok(persistent503.actions.some((a) => a.kind === "open_settings"));

  // 2. Detail-stripped Gul 409 INVALID_TRANSITION without lifecycle evidence (including readable archived doc)
  // -> honest conflict, NOT deleted document, closeIframe: false, revokeProtectedReader: false.
  const stripped409 = classifyDeliveryError(
    new ApiError(409, "INVALID_TRANSITION", false, 0, {}, { requestId: "req-00000409", operation: "reader_open" }),
    { hosted: true },
  );
  assert.equal(stripped409.kind, "render_session_stale");
  assert.equal(stripped409.closeIframe, false);
  assert.equal(stripped409.revokeProtectedReader, false);
  assert.notEqual(stripped409.title, "이 문서를 더 이상 표시할 수 없습니다.");
  assert.equal(stripped409.diagnostics.reason, null);
  assert.ok(stripped409.actions.some((a) => a.kind === "reopen_session"));

  for (const archived409 of [
    classifyDeliveryError(
      new ApiError(409, "INVALID_TRANSITION", false, 0, {}, { requestId: "req-0000409a", operation: "document_load" }),
      { hosted: true, lifecycle: "archived" },
    ),
    classifyDeliveryError(
      new ApiError(409, "INVALID_TRANSITION", false, 0, { lifecycle: "archived" }, { requestId: "req-0000409b", operation: "reader_renew" }),
      { hosted: true },
    ),
  ]) {
    assert.equal(archived409.kind, "render_session_stale");
    assert.equal(archived409.closeIframe, false, "archived doc with detail-stripped 409 must NOT close iframe");
    assert.equal(archived409.revokeProtectedReader, false, "archived doc with detail-stripped 409 must NOT revoke Reader");
    assert.notEqual(archived409.title, "이 문서를 더 이상 표시할 수 없습니다.");
  }

  // 3. Non-JSON proxy 404 / 410 (TRANSPORT_ERROR / UNCERTAIN_RESPONSE) -> uncertain proxy/network error, NOT deleted document
  for (const status of [404, 410] as const) {
    const proxyErr = classifyDeliveryError(
      new ApiError(status, "TRANSPORT_ERROR", true, 0, {}, { operation: "reader_open" }),
    );
    assert.equal(proxyErr.kind, "network_error");
    assert.equal(proxyErr.revokeProtectedReader, false);
    assert.notEqual(proxyErr.title, "이 문서를 더 이상 표시할 수 없습니다.");
    assert.equal(proxyErr.diagnostics.httpStatus, status);
    assert.ok(proxyErr.actions.some((a) => a.kind === "reopen_session"));
  }
});

test("F10: DraftPreview keeps draft iframe open on post-ready AUTHORED_SCRIPT_ERROR / AUTHORED_PROMISE_ERROR", () => {
  assert.equal(isFatalDraftChannelError("AUTHORED_SCRIPT_ERROR", true), false);
  assert.equal(isFatalDraftChannelError("AUTHORED_PROMISE_ERROR", true), false);
  assert.equal(isFatalDraftChannelError("AUTHORED_SCRIPT_ERROR", false), false);
  assert.equal(isFatalDraftChannelError("PAGE_CHANNEL_ERROR", true), true);
  assert.equal(isFatalDraftChannelError("PAGE_CHANNEL_ERROR", false), true);
  assert.equal(isFatalDraftChannelError("UNKNOWN_HANDSHAKE_ERR", false), true);
  assert.equal(isFatalDraftChannelError("UNKNOWN_RUNTIME_ERR", true), false);
});

test("EPIC-017 cross-task #2: createFrameLoadTracker detects page-2+ silent loader failure across all load/announcement orders", () => {
  // Order A: Normal page 1 (viewer.loaded -> load) -> broken page 2 (load without viewer.loaded).
  const trackerA = createFrameLoadTracker();
  trackerA.onAnnouncement(1, false);
  assert.equal(trackerA.onFrameLoad(1), false, "page 1 load completes normal announcement");
  assert.equal(trackerA.onFrameLoad(1), true, "page 2 load without new viewer.loaded triggers re-arm");
  // After re-arming with generation 2 (documentLoaded=true), a 3rd broken load also triggers.
  trackerA.onAnnouncement(2, true);
  assert.equal(trackerA.onFrameLoad(2), true, "page 3 broken load also triggers");

  // Order B: Delayed page 1 announcement arriving after document load (both documentLoaded=true and documentLoaded=false) -> broken page 2.
  for (const docLoaded of [true, false]) {
    const trackerB = createFrameLoadTracker();
    assert.equal(trackerB.onFrameLoad(0), false, `initial load before delayed viewer.loaded (documentLoaded=${docLoaded})`);
    trackerB.onAnnouncement(1, docLoaded);
    assert.equal(trackerB.onFrameLoad(1), true, `page 2 load without viewer.loaded triggers even after delayed page 1 (documentLoaded=${docLoaded})`);
  }

  // Order C: Healthy page 1 -> healthy page 2 -> broken page 3.
  const trackerC = createFrameLoadTracker();
  trackerC.onAnnouncement(1, false);
  assert.equal(trackerC.onFrameLoad(1), false);
  trackerC.onAnnouncement(2, false);
  assert.equal(trackerC.onFrameLoad(2), false, "healthy page 2 load does not false-trigger");
  assert.equal(trackerC.onFrameLoad(2), true, "broken page 3 load triggers");

  // Order D: Healthy page 1 -> page 2 load before delayed announcement -> re-arm -> delayed page 2 announcement(false) -> broken page 3 load.
  for (const docLoaded of [true, false]) {
    const trackerD = createFrameLoadTracker();
    trackerD.onAnnouncement(1, false);
    assert.equal(trackerD.onFrameLoad(1), false, "page 1 normal load");
    assert.equal(trackerD.onFrameLoad(1), true, "page 2 load ahead of announcement triggers re-arm");
    trackerD.onReArm(2);
    trackerD.onAnnouncement(3, docLoaded);
    assert.equal(trackerD.onFrameLoad(3), true, `broken page 3 load triggers after delayed page 2 announcement (documentLoaded=${docLoaded})`);
  }

  // Order E: After Order D re-arm + delayed announcement, a healthy page 3 still completes without false trigger.
  const trackerE = createFrameLoadTracker();
  trackerE.onAnnouncement(1, false);
  assert.equal(trackerE.onFrameLoad(1), false);
  assert.equal(trackerE.onFrameLoad(1), true);
  trackerE.onReArm(2);
  trackerE.onAnnouncement(3, false);
  trackerE.onAnnouncement(4, false);
  assert.equal(trackerE.onFrameLoad(4), false, "healthy page 3 load after delayed page 2 does not false-trigger");
  assert.equal(trackerE.onFrameLoad(4), true, "broken page 4 load still triggers");

  // Reset clears state cleanly on reopen/new session.
  trackerC.reset();
  trackerC.onAnnouncement(1, false);
  assert.equal(trackerC.onFrameLoad(1), false);
});
