# Authentication, device pairing and authorization

**Owner direction:** a personal developer tool with one owner and remembered devices. **Proposal:** revocable bearer sessions for local and private remote use, without a separate administrative identity system. [G-AUTH is `pass` for the bounded TASK-001-03 experiment](../testing/auth-ingress-spike.md); [TASK-002-03](../testing/authenticated-sessions.md) implements the current headless owner-session boundary; its task evidence distinguishes production checks from the earlier experiment and later private-ingress/native gates.

## Headless retirement amendment (TASK-015-02)

[TASK-015-02](../testing/trusted-ui-retirement.md) retires Browser Connect pairing (`/api/v1/auth/pairings*`, `/local/v1/pairings*`, `haeryong auth pairings/approve/reject`) and browser-only `remember_device_default` / `pairing_expiry_seconds` configuration at SQLite schema revision `36`. Pre-upgrade active paired `device_sessions` are revoked with `session_kind = "legacy_paired"` and `revocation_reason = "retired_legacy_paired_session_epic_015"` while retaining full history. Local CLI and owned-skill owner sessions are issued directly via HMAC-signed loopback-only `POST /local/v1/owner-sessions` (`haeryong auth connect [new]`), enforcing loopback peer, exact `Host`, absent `Origin`, and absent `Forwarded`/`X-Forwarded-*` headers, and returning the raw bearer token once on `201 Created` (`operation_receipts` remain secret-free; identical replay returns `200` without the secret; mutated body returns `409`). All retired pairing endpoints return typed JSON `404 NOT_FOUND` (`details.reason = "browser_pairing_retired"` on `/api/v1/auth/pairings*`). The same-UID Cockpit Unix-domain socket (`ADR-010`) remains unchanged.

## Trust model

A service instance has one owner identity with several device sessions. Owner sessions can read and manage that owner's library, approve another device and change settings. Delete/purge, exposure, source expansion and consequential retention changes use explicit impact and confirmation flows where applicable; they do not require a second administrative grant or per-operation elevation. A confirmed automatic-purge policy authorizes the daemon to process eligible future runs. Each run still derives an exact plan and rechecks current policy and eligibility, without repeated owner confirmation unless the policy or changed conditions require it.

Haeryong trusts the owner and the generated/imported content they choose to run. Artifacts remain separate from the trusted application's origin, owner/agent credentials and native bridge. Public hostile-content hosting and containment of an unrestricted process running as the owner are outside this personal baseline.

Each owner/agent bearer is bound to its library, principal and scopes. The daemon checks current session revocation and applicable resource/workflow scope on requests. Haeryong-issued agent sessions are scoped automatically to the selected workflow and do not authorize personal review, pairing, policy changes or purge. Application scopes do not sandbox an external agent's existing OS environment. Local bootstrap remains a protected recovery path and is not passed to artifacts or deliberately supplied as model input.

`principal_id` identifies the stable owner or remembered scoped workflow within the library; it is distinct from a device session, token and transport request. The owner's identity is shared across its paired devices. A newly paired device or rotated/replacement credential for that same owner or workflow retains the `(principal_id, operation_id)` receipt namespace, so reconnecting does not silently turn recovery into a new mutation. A genuinely different workflow has its own scoped principal. Every receipt lookup or replay still authenticates the current session and rechecks its current scopes, resource visibility and lifecycle; knowing an operation ID or retaining the same principal never restores revoked authority. See the [shared registry](schema-registry.md#operation-identity-and-preconditions) and [HTTP retry rules](http-api.md#preconditions-receipts-and-retry-matrix).

## Initial local bootstrap

At first explicit initialization, create `library_id` and a local control credential/IPC endpoint with owner-only filesystem permissions. Do not expose it in arguments, URLs, package manifests or logs. Local CLI or desktop bootstrap approves the first exact pairing request. After that, any existing owner session may approve another device. Bootstrap remains available when every device is logged out or revoked.

The unauthenticated listener may serve the trusted connect screen and liveness, but no project list, private title, provider account, document counts or private assets. A loopback address, missing Origin or proxy-looking header does not create an owner session.

## Cockpit socket credential

The single exception to the local-peer rule is a verified same-UID peer on
Haeryong's owner-only Unix-domain socket, using literal `Host: localhost`.
The socket peer acts as the owner under the cockpit manifest class ceiling.
This credential uses no bearer or device session. Its cockpit principal
shares the owner's `principal_id` and the same receipt namespace. Every
lookup or replay checks the current ceiling and resource authority.

The socket dispatches registered `/api/v1` operations permitted by the
manifest ceiling and two discovery reads. Operations classified as
`local_only` are refused. Pairing, workflow grants, backup,
export, restore, stop and every `/local/v1` route are refused. `GET /api/v1/session`
and `DELETE /api/v1/session` return `403 FORBIDDEN` because they require a
current device. The same ceiling applies to the original method and path of
every receipt including accepted and reconciling receipts. Query values remain
part of the original request for retry identity and resource authorization.
Shell-origin configuration is owned by TASK-014-03. Gul handles
authenticated browser origin and step-up at its own boundary. A loopback
TCP address, missing Origin, forwarded headers and advisory `Aquarium-*`
headers grant no identity or scope. Restore invalidates cockpit delivery
sessions and event cursors as well as the existing restore-bound authority.

A cockpit request binds the owner, library and auth epoch to the current daemon
instance. A saved delivery checks that same tuple and the existing resource and
runtime-generation fences. New cockpit context records use the daemon instance
as their originating session. After restart, a fresh-use proof for that context
returns `412 PRECONDITION_FAILED`; an authorized recovery read still works.
Completed inline-context receipts retain their original normalization across
restart and across socket/TCP retries. [TASK-014-02](../tasks/EPIC-014/TASK-014-02.md)
implements this boundary under [ADR-010](../adr/ADR-010.md).

## Pairing sequence

1. Browser POSTs a pairing request with a bounded device label. The service creates an opaque request ID, human comparison code and 256-bit random polling secret. The proposed request expiry is 5 minutes within configurable bounds. This pending-request secret stays in memory and never enters a URL.
2. The owner approves the exact displayed code through local bootstrap or an existing owner session. Show the label and creation time as descriptive context; a label alone is not the comparison code. Concurrent requests must not allow accidental approval of a merely similar device.
3. Browser polls with request ID and polling secret in the body. Successful redemption atomically consumes the request and returns one revocable bearer. Repeated or expired redemption cannot mint another session. A lost pending polling secret requires a new pairing request.
4. With **Remember device** selected by default, store the bearer in the trusted origin's localStorage. The owner may choose memory-only use for that device. Fetch `/session` with `Authorization: Bearer <token>` and continue to a validated internal route.
5. Logout revokes that session and removes the local stored token. The owner can revoke any device from another owner session. New requests fail and protected streams terminate. Disconnecting or closing a browser does not cancel accepted jobs.

Approve and reject require the exact comparison code and requesting origin in the closed body `{code,origin}`, a canonical Idempotency-Key and the pairing item's strong If-Match ETag. Rejection is valid for pending or approved-but-unredeemed requests. A pending approve/reject race has one winner; the stale request gets 412. A later rejection uses a new operation key and the current approved ETag. Redemption and rejection serialize through that same mutable identity. Matching authorized receipt replay precedes the original now-stale ETag; an already consumed request never mints another bearer. Pre-acceptance code/state/precondition rejection rolls back the reservation and effect together, leaving no durable accepted intent or receipt. This does not discard already accepted, definitively saved, completed-202 or reconciling records.

Production uses the catalog's POST `/api/v1/auth/pairings/{id}/poll` for both state polling and approved single-use redemption. There is no separate redeem route. After an uncertain approved-redemption response, the client starts a new pairing request rather than automatically repeating issuance. Raw bearers/polling secrets and comparison codes are never persisted in receipts. For approval/rejection retry identity, the saved semantic request substitutes a domain-separated code verifier bound to the pairing ID; changing the code still conflicts. The wire request remains `{code,origin}`.

Apply modest creation/polling limits and an instance-wide pending cap. Initial proposals are 5 pending requests, 2 creates/minute per reliably attributed client when available, and polling no faster than every 2 seconds. Do not trust arbitrary forwarded headers to invent client identities. Store only token/secret hashes on the server and keep codes and secrets out of logs.

## Remembered sessions and transport

| Client | Credential handling | Normal behavior |
| --- | --- | --- |
| Local browser | Revocable bearer in trusted-origin localStorage by default | Reload, new tab and browser restart reuse the device session |
| Private HTTPS browser | Same bearer flow and Remember device choice | Reuse the paired origin while its stored credential and server session remain valid |
| Memory-only browser | Bearer held in the current document | Reload or a new tab needs pairing again; accepted jobs remain durable |
| Native/CLI | Bearer or protected local control through approved OS storage/IPC | Normal process restart preserves valid owner access |
| Haeryong-issued agent session | Workflow-scoped credential or internal context | Limited to the selected import/generation/maintenance work |

The application uses one loopback listener, proposed at `127.0.0.1:9270`. Optional private HTTPS ingress proxies to that same listener. Both local and remote trusted UI use header bearers. Owner/agent management routes have no ambient cookie authentication or cookie-only recovery endpoint. No second upstream port or cookie-hostname reservation is mandatory. Configure exact expected Host and browser Origin values for the actual local and remote URLs.

localStorage is scoped by browser origin. Changing scheme, hostname or port may require pairing the new origin; normal reloads on the same origin do not. Only the trusted UI loads the stored token. It must never be passed into artifact frames, messages, URLs, copied links, referrers, logs or generated packages. Scripts deliberately installed in the trusted UI share its access; artifact code runs outside that origin.

Remembered access depends on the browser retaining its storage. Explicit site-data deletion, private browsing and platform storage policies can remove the credential without revoking the server record. If it is missing, show Connect, preserve the safe internal return route and pair through an existing owner device or local bootstrap; do not claim a daemon failure or erase accepted jobs. If storage writes fail, offer memory-only use and state that it will reconnect after the document closes. Safari's documented ITP cap concerns [seven days of Safari use without site interaction](https://webkit.org/blog/10218/full-third-party-cookie-blocking-and-more/), not an application-mandated seven-day login expiry. Home Screen web applications have an exception under the [WebKit policy](https://webkit.org/tracking-prevention/), but are a separate storage context: optional Home Screen use may help remembered access and does not guarantee that a browser's existing pairing transfers. Record the actual supported browser and Home Screen behavior separately. Do not add a periodic pairing requirement or assume every eight-calendar-day absence deletes storage. The owner can revoke obsolete server sessions through the existing device list.

Proposed `session_idle_seconds` and `session_absolute_seconds` default to null, meaning no automatic expiry. Sessions last until logout, revocation or application-managed restore. Positive configured limits are checked on requests and protected event delivery. `remember_device_default: true` controls the initial browser choice. Normal daemon or browser restart does not rotate sessions or require pairing.

Browser events use an authenticated fetch stream or backoff polling so the bearer stays in a header. Imports, page assets and downloads use authorized streaming transport, with resumable/chunked transfer and range retrieval where specified in the [HTTP API](http-api.md). A large file or directory export must not require a complete in-memory Blob or JSON envelope before transfer. Select and verify a browser/native download handoff that streams bytes on the supported target; a trusted-origin service-worker or platform transport is an implementation option. Do not put owner/agent bearers in EventSource, asset or download URLs. Revoke temporary object URLs when no longer needed and clear private views on logout/revocation.

## Content delivery authority

This section is the normative authority for renderer and download credentials and lifetime; the [viewer contract](viewer-protocol.md#artifact-and-trusted-host-separation) maps it to the selected browser/native construction. The trusted host automatically authorizes delivery for the selected immutable directory version or selected file/export. Normal page navigation and asset requests reuse that selection without pairing or approval per file. The renderer receives no owner/agent bearer or arbitrary management API proxy. A `context_ref` identifies stored JSON/text and grants no authorization by possession.

An optional **content-delivery credential** may authorize a narrowly scoped read when ordinary page/module/worker/media requests or a native browser download cannot carry the owner's header. It is a credential with bearer-like possession semantics, not a harmless identifier. Its opaque, unguessable value is distinct from owner/agent sessions, pairing secrets and context handles. If the selected construction uses a credential in a renderer or download URL, only this narrowly scoped content-delivery credential is permitted; owner/agent bearers remain forbidden there. Copied document links remain logical trusted-reader links without a delivery credential. Do not call such a renderer token-free. The exact transport and routes remain an EPIC-001 implementation selection. A renderer-only scoped cookie is a candidate and grants no management authority; its usability in the actual Safari embedding is an evidence question, not a promised platform capability.

A **delivery session** binds that authority to the originating owner session, library and exact version, with only the selected version's file reads or the selected immutable object/export reads permitted. It grants no management, pairing, source collection, arbitrary filesystem, context-object or other-version access. Check its binding and current owner/resource access on every protected request, including ranges and retries. Logout, revocation, configured owner-session expiry, trash/purge, application-managed restore or an observed explicit delivery close ends new protected retrieval. An authenticated host close ends the corresponding renderer delivery; a crash, lost connection or mobile background suspension is not an observed close. A separately started download has its own delivery lifetime and can continue after page navigation while current owner access remains valid.

Record the selected delivery lifetime, automatic renewal/reauthorization and closure observation before G-CONTRACT. A renewable lease may expire when its renewal signal is lost; foreground/reload recovery automatically reauthorizes the exact immutable selection through the existing valid owner session. Active delivery or download progress can renew its own authority independently of a suspended page channel. There is no total deadline for a progressing transfer and no pairing or approval per renewal. Lease expiry ends that credential's new retrieval until authorized recovery; it is not evidence that a resumable result/context upload was abandoned and never by itself authorizes staging cleanup. Current adoption and persisted transfer/job/recovery pins still govern those bytes.

Delivery state may be ephemeral and recreated after an ordinary daemon restart. Recheck current owner/resource authority and immutable identity before issuing replacement delivery authority; retaining a delivery ID or old URL alone cannot recreate it. Use existing session/state facilities and record a nonsecret correlation identity where needed, without requiring a separate persistent session platform. This restart recovery never overrides application-managed restore invalidation.

A delivery session can serve many assets and repeated Range/retry/resume requests. Consuming a one-time handoff must establish that scoped session or an equivalent resumable transport; it cannot make only the first HTTP request valid and then break ordinary asset loading or download recovery. Reauthorization retains the exact immutable content identity and rechecks scope. Store a verifier rather than a raw reusable secret where applicable, redact the credential from logs/proxy diagnostics and use a no-referrer response policy for delivery URLs. It is never author packaging metadata or model input. Record credential placement and the actual exposure of direct renderer/new-tab/download URLs to history, bookmarks, diagnostics and external requests. A no-referrer policy controls `Referer` behavior; it does not remove a credential embedded in the origin from a CORS `Origin` header, which contains no URL path ([Fetch Standard](https://fetch.spec.whatwg.org/#origin-header)). Author code may also deliberately transmit a delivery credential it receives. The selected construction must account for that narrow credential's exposure without treating it as an owner bearer or disabling ordinary networking. Already delivered or externally transmitted bytes cannot be recalled.

## Request protections

Validate the configured Host on HTTP requests. Validate a supplied browser Origin, and require an exact allowed Origin for browser pairing and mutations. Reject opaque/null origins on management routes. Valid native/CLI requests authenticate through their issued credential or local control path; absence of Origin alone grants nothing. Keep API CORS closed by default. Reverse-proxy identity and forwarding headers are not Haeryong credentials.

Use POST/PUT/PATCH/DELETE for changes. GET cannot approve devices, publish content or change personal review. Private reads, source excerpts, render bytes, directory listings, streamed/range downloads, assets, events and receipt replay require current authorization. Renderer content delivery checks the automatically established version scope rather than forwarding the management bearer into author content. Header bearers avoid the need for a cookie-session CSRF token; ordinary Host/Origin validation still applies.

Use no-store for private responses and renderers. Any selected local cache remains subject to current delivery authorization before new protected retrieval; immutable bytes alone do not justify bypassing revocation. Render notes/answers safely in the trusted UI as specified in [security](../operations/security.md). Source, project and provider selections are remembered. Rechecking the saved policy is an automatic service operation, not a per-read approval prompt.

Application-managed restore creates fresh `auth_epoch`, `runtime_generation` and `stream_epoch` values and invalidates restored device/agent sessions, delivery sessions and pending pairing requests once. Bootstrap reconnects the owner, who reviews the restore's policy impact as described in [backup and recovery](../operations/backup-recovery.md). Subsequent normal restarts reuse the new sessions. Full operating-system or VM rollback detection is not promised.

## Focused gate evidence

[G-AUTH passes the bounded TASK-001-03 experiment](../testing/auth-ingress-spike.md): initial bootstrap, owner-session approval of a second exact code, atomic redemption, token hash storage, remembered reload/new-tab/browser/server restart, optional memory-only behavior, logout/revocation, configured expiry, private GET authorization, exact Host/Origin validation and one real private HTTPS route. The fixture also verifies receipt reuse under the same owner with current revocation restrictions, storage loss/write failure and absence of the owner bearer from synthetic artifact messages/URLs. These executed checks do not prove the production API or the selected renderer. Production receipt lookup/replay must still authenticate a replacement device or rotated credential for the same principal, reconcile the same authorized receipt without repeating its effect, and enforce current revocation and scope restrictions.

TASK-001-04 owns selected renderer/download delivery proof after that groundwork: exact scope, rejection outside it, multi-request Range/retry/resume, redaction, observed closure, lease interruption and automatic authorized recovery, and termination under the rules above. It also records the trusted/render origins and actual proxy Host/Origin handling; one loopback API listener is not proof of one browser origin. Exercise storage loss and an unavailable localStorage write separately from ordinary remembered restart on the owner-selected agent-operated Aside private HTTPS environment under the [current amendment](../decisions.md#owner-amendment-2026-10-15-agent-operated-private-browser-gate). Android Chrome and Safari remain later platform-support obligations, including optional Home Screen use as a separate storage context. Missing required G-VIEW client evidence is blocked, not inferred from another construction. No physical-device result is claimed. Production delivery and later-platform obligations do not become additional G-AUTH closing criteria.

Restore testing must show that old sessions fail, one new pairing succeeds and later normal restarts retain it. These are implementation checks for the selected construction, not a new identity platform or a claim that this specification has run them.

## Implemented headless scope (TASK-002-03)

The protected `/local/v1/pairings` queue and exact approve/reject control operations are available only through profile-key HMAC proof on the loopback listener, with no browser Origin. The proof binds the daemon instance, method, path, operation ID, If-Match and exact body digest in a separate enrollment domain. The signed response binds its status and body. Lifecycle proofs cannot approve pairings, and the bootstrap key is never an HTTP bearer. `haeryong auth pairings` reads the protected queue; `haeryong auth approve <pairing_id>` or `auth reject <pairing_id>` reads the closed `{code,origin,etag,operation_id}` intent from stdin so the code is absent from argv. Existing verified profile discovery still precedes these calls.

Current production sessions are owner devices only; workflow credential issuance remains with its implementing feature. Every paired device shares one persisted owner principal and ordinary owner authority. Public session views include `scope:{kind:"owner"}` and no verifier. Normal restart preserves session/library/auth/stream identity. Configured positive expiry is checked before requests, receipt lookup, writer application and protected delivery. Passive SSE checks and heartbeats do not update session activity. Local bootstrap can reconnect after every device is revoked; a labelled auth-epoch change test exercises restore invalidation without claiming the full future restore engine.

The trusted connect shell remembers the bearer in origin-local localStorage by default and supports memory-only fallback. Canonical logical deep links remain content-free during reconnect. Generated frames receive no management bearer, bootstrap key or management-message/native proxy. Production directory rendering and actual Wails embedding remain TASK-003-03; real private ingress and physical second-device UX remain EPIC-007. [Task evidence](../testing/authenticated-sessions.md) owns actual browser/runtime scope and limitations.

## Current scoped credential enforcement (TASK-002-05)

The bounded production verifier also accepts persisted workflow credentials, separate from owner-device session rows. A stable server principal/binding and immutable credential scope/epoch/project-permission snapshot determine authority; effective scope is captured scope intersected with current binding. Current restriction/deactivation applies, while later expansion cannot widen a captured token. Hash verifiers remain the only stored bearer representation. Accepted seal/import jobs retain exact captured authority independently of the creator credential's logout or expiry, with current binding, lifecycle, project permission generations and attempt fences checked before application.

Disposable typed principal/credential seeds exercise the real verifier, HTTP middleware and SQLite path for draft-write-only staging/sealing and denied publication/personal/config/session management. No public issuer, grant rotation CLI or remembered workflow CRUD is claimed. All paired owner devices retain the same owner principal and management authority. Protected local control remains separate, and generated children receive no management bearer/native bridge. [Task05 evidence](../testing/query-cli-configuration.md) owns the new scope contribution; the Task03 device/browser evidence remains historical within its original source boundary.

## Protected host-local copies and restore (TASK-005-05)

Local profile proof is necessary but insufficient for backup/export: current owner device
authority is required before receipt lookup and writes. Workflow credentials cannot gain
personal export authority from package.export. Protected local submission is body/bearer/
operation/instance bound with signed responses. Remote product routes do not accept host
copy paths. Backup snapshots exclude credential rows and host secrets. Offline restore
rotates runtime/auth/stream epochs once, invalidates sessions/pairings/workflow/delivery
authority and requires a new bootstrap; later normal restarts retain the new session.
A missing older-snapshot receipt never authorizes external redispatch.

## Production private ingress boundary (TASK-007-01)

The same owner header-bearer model now serves the configured private HTTPS
management route. Exact configured Host/Origin pairs remain distinct from
renderer-only CSP sources; supplied forwarded/Tailscale identity never
substitutes for current bearer authority. A renderer-only cookie cannot log in
to the management API. External browser pairing and remembered storage remain
origin-scoped and use the existing local-owner approval flow.

Supported same-host HTTPS mappings use the existing one-use POST handoff and
version/session-scoped HttpOnly delivery cookie with Secure, SameSite=Strict and
Path=/. The exact external trusted parent or literal `null` Origin of the existing
sandboxed form is accepted remotely, always with the one-use secret; local
headerless/native and fixed companion-origin exceptions do not authorize remote
handoffs. Bad/duplicate Origin leaves the handoff unconsumed. Current owner and
version access is checked on each protected asset, including after revoke,
restart or route changes. No owner bearer enters the renderer. Receipt replay
retains the original result, while the expired in-memory handoff remains dead
after restart; an authorized Reader selection obtains a fresh session.

See [private ingress evidence](../testing/private-ingress.md) for same-host actual
HTTPS web observations and their physical-device/native qualification limits.

## Private browser pairing, sessions and security policy (TASK-007-02)

Passive status and lease-renewal routes (`GET /api/v1/session`, `GET /api/v1/events`,
`GET`/`HEAD /api/v1/capabilities` and
`POST /api/v1/versions/{id}/render-sessions/{id}/renew`) authenticate without
updating `last_seen_at`, while still enforcing revocation, epoch, idle and
absolute expiry. Active owner reads (`GET /api/v1/sessions`,
`GET /api/v1/auth/pairings`, `GET /api/v1/configuration`, Reader/library
queries) and mutations update `last_seen_at`, so background polling and active
Reader lease renewal cannot mask configured idle expiry. Background SSE stream
open/close/invalidation notifications on `/settings/sessions` and `/connect` do
not automatically issue active touching reads.

`/connect` exposes the authenticated pairing queue (`GET /api/v1/auth/pairings`
with list/item ETags), exact `{code,origin}` approve/reject with `If-Match` and
`Idempotency-Key`, and a connected device list (`device_label`, `(이 장치)`,
`state`, current-session logout `DELETE /api/v1/session` and peer
`DELETE /api/v1/sessions/{id}`). `/settings/sessions` links to `/connect` for
pairing approvals, displays the full session inventory (`GET /api/v1/sessions`)
including `origin`, `created_at`, `last_seen_at` and `expires_at`, and edits
`security`-scope configuration (`remember_device_default`,
`session_idle_seconds`, `session_absolute_seconds`) via plan/commit after a fresh
authorized `GET /api/v1/sessions` read.
If a security policy commit applies a stricter limit that immediately expires the
submitting session and returns `401` (`SESSION_EXPIRED` or `SESSION_REVOKED`),
encounters a retryable `503 SERVICE_RECOVERING` or network error after dispatch,
or if a post-reconnect receipt lookup returns `404` or remains unreadable, the
client retains the original `operation_id` as `UNKNOWN` and reconciles it via
`GET /api/v1/operations/{id}` under authorized same-owner access before claiming
applied or not-applied state. See
[private device session evidence](../testing/private-device-sessions.md) for
executed local, browser and private HTTPS cohort coverage and its physical-device
exclusions.

## Passive background read header and native flag (TASK-007-04)

In addition to always-passive status/event/capability/renew routes, background
invalidation refreshes, `resync.required` barrier sweeps, `visibilitychange`
rechecks and background status polls on otherwise touching `GET`/`HEAD` routes
may send `Haeryong-Passive-Read: 1` (or `passive: true` on closed read-only
native facade operations). The HTTP adapters validate `Haeryong-Passive-Read`
before touching session activity: only `GET` and `HEAD` accept a single exact
`"1"` header value; any other value, multiple header values, or any mutating
method (`POST`, `PUT`, `PATCH`, `DELETE`) returns `400 INVALID_REQUEST` without
advancing `last_seen_at`. Valid passive reads still enforce revocation,
`auth_epoch`, configured idle expiry and absolute expiry. Interactive owner
reads and mutations omit the header and continue to update `last_seen_at`. See
[multi-device reconciliation evidence](../testing/multi-device-reconciliation.md).

On the cockpit socket, `Aquarium-Passive-Read: 1` is a passive alias on
manifest-class `read` operations. Each header is validated individually. If
both are present, both must be valid. A malformed value, duplicate or
occurrence on a write returns `400 INVALID_REQUEST`. The Aquarium alias also
returns that error outside the manifest `read` class. A cockpit request has no
device idle window. TCP retains the existing Haeryong header behavior.

### Cockpit renderer delivery

On the verified cockpit socket, an Open or Renew for a version or draft
requires one valid `Aquarium-Principal-Ref`, one `Aquarium-Shell-Origin` and one
`Aquarium-Origin` (`local` or `remote`). Malformed, missing or repeated
headers yield `400 INVALID_REQUEST`. An unregistered origin or scope mismatch
yields `403 FORBIDDEN` with `shell_origin_unregistered` or
`shell_origin_scope_mismatch`. Renew and Close use the exact stored delivery
binding. Open fingerprints bind a domain-separated ref digest. Operation
lookup and keyed replay of an Open also require that ref and live authority.

`POST /api/v1/render-delivery/principal-end` accepts an empty body and one
valid ref on the verified socket. It returns empty `204` on first, duplicate
and unknown-ref cleanup. A loopback TCP bearer receives `403 FORBIDDEN`.
Open and End are ordered for the ref. End cancels active delivery and unused
handoffs. Its in-memory tombstone lasts at least 35 minutes and survives
controlled reconfiguration within the same process. A retained receipt
cannot revive delivery after tombstone expiry or a process restart.

## Single-port capability tokens and four-environment policy (TASK-017-01)

Under the [2026-12-16 owner amendment](../decisions.md#owner-amendment-2026-12-16-single-port-configurable-tailscale-runtime-actionable-diagnostics-and-complete-ui-redesign),
single-port opaque-sandbox delivery replaces per-version renderer cookies with
short-lived, unguessable per-session capability path tokens on `/r/{session_token}/...`
(published versions) and `/rd/{session_token}/...` (unpublished drafts):

- **Capability-token binding and revocation:** Each capability token is
  cryptographically random, stored server-side only as a hash/verifier, and bound
  to the originating owner session (or verified cockpit `Aquarium-Principal-Ref`),
  library ID, `auth_epoch`, `runtime_generation`, document trash generation, exact
  immutable version or exact draft revision, and permitted parent scope (Haeryong
  origin, registered Gul shell origin, or local Companion `http://127.0.0.1:9271`
  strictly for local Companion sessions — **amended `TASK-015-03`:** local
  Companion framing/handoff is retired and unconditionally rejected with `403`,
  while port `9271` remains permanently reserved). Every content read (including relative
  assets and Range requests) rechecks current authority; logout, session
  revocation, `principal-end`, explicit Close, lease expiry, document Trash/Purge,
  or draft revision change/publish/reject terminates token validity immediately.
- **Receipt, replay, backup, and restore non-reactivation (and lost-`201`
  recovery):** Raw capability tokens are never persisted in `operation_receipts`,
  backups, portable exports, or logs, and same-key `Open` replays return only
  non-secret session metadata (`session_id`, `state`, `expires_at`) without ever
  re-emitting raw `session_token`. If a client loses the initial `201` `Open`
  response and discovers an existing `session_id` via
  `GET /api/v1/operations/{id}`, same-key replay, or
  `409 OPERATION_RECONCILIATION_REQUIRED`, it has no raw token and MUST retire
  that unreachable `session_id` via Close
  (`POST /api/v1/versions/{id}/render-sessions/{session_id}/close` or
  `DELETE /api/v1/drafts/{id}/render-sessions/{session_id}`), discard the
  retired key only after confirmed Close or unavailability (`404`/`410`), and
  open a fresh session with a new `Idempotency-Key`. Authorized Open receipt
  replay never reactivates an expired, closed, or revoked capability token.
  Daemon restart, session/authority loss, document Trash→Restore, and
  application-managed restore (which rotates `auth_epoch`/`runtime_generation`)
  permanently invalidate prior tokens; callers must obtain a fresh authorized
  Open.
- **Frozen Companion origin isolation (`9271`):** Port `9271`
  (`http://127.0.0.1:9271`) is permanently reserved for the frozen local
  Companion and forbidden as `network.listener.port` or `--port`, ensuring
  `'self'` can never collide with the Companion-only `frame-ancestors` origin.
  *(Amended `TASK-015-03`: Companion is retired and its origins/headers
  `http://127.0.0.1:9271`, `http://localhost:9271`, `wails://...`,
  `wails.localhost`, and `Haeryong-Companion-Origin` are unconditionally refused
  with `403`; port `9271` remains permanently reserved against reuse in
  `network.listener.port`, `--port`, and `shell_origins`.)*
- **Opaque-origin rejection on management APIs:** All `/api/v1/*` routes reject
  `Origin: null` unconditionally. Capability tokens grant read-only access only to
  their bound immutable version or draft revision under `/r/` or `/rd/` and never
  authenticate any `/api/v1/*` or `/local/v1/*` route.
- **Mandatory re-authentication on origin change:** Changing
  `network.listener.port`, `--port`, or `network.external_base_url` establishes a
  new origin. Neither browser `localStorage` nor bound CLI `--credential` files
  automatically carry bearer credentials across origins; both browser and CLI
  require explicit re-authentication/pairing on the new origin.

### Four-environment policy matrix (`Haeryong`, `Gul`, and frozen `Companion`)

| Environment | Credential & ingress | Content framing (`frame-ancestors`) | Published `/r/` | Draft `/rd/` | Draft publish/reject & Config plan/commit | Remote `error.details` projection |
| --- | --- | --- | --- | --- | --- | --- |
| `Haeryong local` | Owner bearer over `http://127.0.0.1:<port>` | `'self'` (+ registered Gul origins) | Allowed | Allowed | Allowed (owner) | Full field-level `error.details` |
| `Haeryong Tailscale` | Owner bearer over `https://<host>.ts.net:<port>` (`remote_enabled: true`) | `'self'` (+ registered Gul origins) | Allowed | Allowed | Allowed (owner; excludes `/local/v1` and host-local copy paths) | Full non-sensitive field-level `error.details` |
| `Gul local` | Same-UID cockpit socket + registered local `shell_origins` | `'self'` + registered Gul origins (independent of Haeryong `remote_enabled`) | Allowed | Allowed | Draft publish/reject allowed; `config plan/commit` Mac-local per manifest (no `shell_origins` edits) | Local cockpit projection |
| `Gul remote` | Same-UID cockpit socket (strict single `Aquarium-Origin: remote`; repeated/malformed -> `400 INVALID_REQUEST`) + registered remote `shell_origins` | `'self'` + registered Gul origins (independent of Haeryong `remote_enabled`; `render_origin` omitted) | Allowed (`remote: true`) | **Allowed** (`remote: true`, independent of Haeryong `remote_enabled`) | `POST /drafts/{id}/publish` and `POST /drafts/{id}/reject` **Allowed** (`remote: true`); `PATCH /drafts/{id}`, `config plan/commit`, `POST /contexts`, `uploads*`, `imports`, `DELETE /session(s)`, `providers`, `render-principal-end` **Disallowed** (`remote: false`, generic `403 FORBIDDEN`) | **Preserved** (`response-sensitivity.json`: `remote_error_fields: ["code","class","retryable"]`, `error.details.principal_id` Mac-only) |
| `Companion` (retired in `TASK-015-03`) | Local-only loopback + narrow native facade (`http://127.0.0.1:9271`) — **retired**: prior sessions revoked (`401`), pairing routes return `404`, Companion origins and `Haeryong-Companion-Origin` return `403` | Retired (`http://127.0.0.1:9271` never emitted in `frame-ancestors`; port `9271` stays permanently reserved) | Refused (`403`) | Refused (`403`) | Retired | Retired |

> **`TASK-015-03` amendment:** `Haeryong Companion.app` framing and handoff now unconditionally return `403` (`companion_origin_rejected` / `handoff_origin_denied`), across both HTTP and Cockpit UDS render-session ingress, while port `9271` stays permanently reserved. (Haeryong's own trusted web UI shell and Tailscale Serve row entries above were likewise retired in `TASK-015-02`/`TASK-015-03`; Gul is the sole interactive UI and external Tailscale gateway.)
