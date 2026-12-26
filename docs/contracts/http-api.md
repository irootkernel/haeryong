# HTTP API v1

TASK-006-01 implements owner-only `POST /api/v1/jobs/{id}/resume` for provider
jobs. It requires Idempotency-Key, the job's strong If-Match and the closed
`job_resume` body from the schema registry. The original response replays before
its original precondition is re-evaluated, subject to current authorization.
Hidden provider targets expose minimal owner operational status and permit only
reconcile-only recovery; source/result delivery and continue/retry retain normal
current visibility. [The foundation record](../testing/provider-attempts.md)
states current behavior and qualification limits. A permanently superseded
saved-result continuation returns 409 INVALID_TRANSITION, not retryable service
recovery. Authentication, current ETag and expected-generation checks retain
precedence. Safe saved continuation queues the job; it does not dispatch again.
Under the default AI-OFF release baseline (`ai.enabled: false`), provider and scan
job resume instead fails closed with `503 FEATURE_NOT_READY` (`reason: "ai_disabled"`)
before consulting `operation_receipts`; see
[Default AI-OFF fail-closed guards and drafts decoupling](#default-ai-off-fail-closed-guards-and-drafts-decoupling-owner-amendment-2026-11-26).

Provider job detail/list exposes the scoped provider_attempts summary: count,
unknown, latest_state, reconciliation_pending and unknown_outcome_reason when
needed. A completed current job can still have older unknown attempts. No native
request/session IDs, source or output bodies enter that summary. The same fields
participate in job ETags across detail, resume and receipt replay. Explicit
reconcile_only may authorize a finite server-captured older-attempt set while
preserving terminal job state, current result and generation; it performs status
lookups only and cannot dispatch/apply again.

**Proposed contract, documentation baseline 1.6.1.** Common prefix `/api/v1`. JSON is UTF-8. The [shared registry](schema-registry.md) defines shared enums, errors, resource validators and browser routes; it delegates exact upload/import fields and composite-command semantics to [import workflow](import-workflow.md). Private responses use `Cache-Control: no-store`; trusted content-hashed UI assets may be cached, but private result pages/assets/source excerpts may not.

## Headless retirement amendment (TASK-015-02)

[TASK-015-02](../testing/trusted-ui-retirement.md) removes trusted web UI shell/asset serving from the management listener and retires Browser Connect pairing at SQLite schema revision `36`:

- Any non-`/api/v1/` and non-`/health/live` route (including former shell routes `/`, `/connect`, `/library`, `/projects`, `/maintenance`, `/trash`, `/settings`, and `/assets/*`) returns typed JSON `404 NOT_FOUND` with `details.reason = "trusted_ui_retired"`, `Content-Type: application/json; charset=utf-8`, `Cache-Control: no-store`, and `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'`.
- All five `/api/v1/auth/pairings*` routes return typed JSON `404 NOT_FOUND` (`details.reason = "browser_pairing_retired"`) on TCP and `403 FORBIDDEN` on the Cockpit UDS. Under Option A, those five entries stay in frozen `tests/contracts/operation-manifest.json` until post-cutover Gul `E33-T1` retires the `E32-T3` (`5624be70`) digest pin.
- `GET/DELETE /api/v1/session`, `GET/DELETE /api/v1/sessions/{id}`, and all non-pairing `/api/v1/*` routes remain live; local-control `POST /local/v1/owner-sessions` replaces `/local/v1/pairings*`.
- `GET /api/v1/status` emits `listener.migration_notices` (inside the Mac-only `listener` object) when rev `35 -> 36` retired-key migration notices are recorded.

## Principal model

The owner is one person across devices; principal identity is distinct from a session. Scoped agents receive only approved projects/actions, including an explicit `scan.request` grant when post-work scans are authorized. They cannot modify personal review, sessions, security/deletion policy or grant themselves publication/disclosure authority. Workers are job-bound and submit only captured-scope results.

First-owner enrollment and recovery use local bootstrap. After pairing, every owner session can approve another device, manage remembered project/source/provider settings, archive/trash/restore, write personal state and confirm purge or retention changes. Consequential changes use the normal explicit impact-confirmation flow, with no separate administrator role or per-plan credential. Managed workflow credentials remain scoped to their requested tasks and do not gain personal review or purge authority.

One loopback listener and an optional private HTTPS proxy use the same per-device revocable bearer model for local and remote clients. Remember device defaults to origin-scoped localStorage so reload, new tab and browser restart reuse the session; memory-only storage is optional. Cookie authentication is not used for owner/agent management authority; a renderer-only scoped credential candidate follows authentication and G-VIEW/G-AUTH. Exact Host/Origin validation, TLS and credential handling follow [authentication](authentication.md). Never infer principal from User-Agent, a CLI flag, a loopback peer or a forwarded header.

The registry owns workflow scope names, including project.read, version.read, source.read, package.export, context.write, import.publish, generation.request, draft.write, draft.publish, scan.request, job.read and job.cancel. A listed scope is always limited to the captured project/resource/job set and current policy. The application derives the needed subset from the owner's requested workflow and remembered selections; it is not a new interactive grant step. The server allocates a stable workflow_binding_id/principal_id independent of credentials and mutable selections. Owner-authenticated local CLI/IPC, exposed by auth grant create/revoke and reusable by the trusted workflow launcher, issues/rotates/revokes credentials for that binding; no remote issuance route is required. Owner-only actions remain unavailable to workflow credentials. First local bootstrap acts as the library owner only for its documented enrollment/recovery flow; an arbitrary local peer or polling secret is not that principal.

The [cockpit socket credential](authentication.md#cockpit-socket-credential)
is the single same-UID exception to the local-peer rule. The existing TCP,
Origin and forwarded-header rules apply to the current listener. See
[the native envelope and digest](schema-registry.md#aquarium-native-envelope-and-digest)
for the planned describe declaration.

## Endpoint catalog

Each method in a `GET/HEAD` cell denotes a distinct operation. Paths include
the full API prefix. Query names shown here are separate from path templates.
The route descriptions below the catalog give the request and response details.
Retry identities are defined in the [retry matrix](#preconditions-receipts-and-retry-matrix).

### Product API

| Method and full path | Query | Principal / precondition | Result and semantics | Retry identity |
| --- | --- | --- | --- | --- |
| `GET/HEAD /api/v1/annotations/{id}` | — | owner | One original anchored note/current revision and allowed history | - |
| `PATCH /api/v1/annotations/{id}` | — | owner + individual If-Match | Body edit or explicit reattachment; stale edit fails, old anchor/history retained | K |
| `DELETE /api/v1/annotations/{id}` | — | owner + individual If-Match | Explicit note deletion, separate from document lifecycle | K |
| `GET/HEAD /api/v1/annotations/{id}/body` | revision | Owner | Exact saved Markdown bytes. | - |
| `GET/HEAD /api/v1/annotations/{id}/context` | revision | Owner | Exact saved context bytes. | - |
| `GET/HEAD /api/v1/annotations/{id}/history` | cursor, limit | Owner | Exact note revision history. | - |
| `GET/HEAD /api/v1/answers/{id}` | — | Owner | Producing-attempt answer and current citation availability. | - |
| `GET/HEAD /api/v1/answers/{id}/body` | — | Owner | Complete retained answer text. | - |
| `GET/HEAD /api/v1/answers/{id}/citations/{index}/source` | — | Owner and current source authority | Accepted exact retained citation bytes. | - |
| `POST /api/v1/auth/pairings` | — | bounded unauthenticated browser flow | Pending ID, display code and memory-held one-time polling secret | N |
| `GET /api/v1/auth/pairings` | — | owner or first local bootstrap | Bounded pending queue with IDs, requesting origin, creation/expiry and untrusted device labels; no polling secrets | - |
| `POST /api/v1/auth/pairings/{id}/approve` | — | first local bootstrap or existing owner session + pairing If-Match | Body {code,origin}; verify exact comparison code and requesting device/origin; approve only that request | K |
| `POST /api/v1/auth/pairings/{id}/poll` | — | polling secret in body, configured browser origin | pending/approved/rejected/expired; one approved redemption issues a revocable device bearer for the selected remembered/memory-only storage | N |
| `POST /api/v1/auth/pairings/{id}/reject` | — | first local bootstrap or existing owner session + pairing If-Match | Body {code,origin}; reject an unredeemed pending/approved request; polling returns rejected and issues no bearer | K |
| `GET/HEAD /api/v1/capabilities` | — | authenticated | Library/API identity, runtime_generation, stream_epoch, implemented html_js_v1/multi-page loader, streaming/resumable transfers, `features.ai` (default `false`), decoupled `features.drafts` (`true`), `features.scheduler` (`true` only when `ai.enabled: true` and wired) and actual preview support; no secrets or artificial package/count ceilings | - |
| `GET/HEAD /api/v1/configuration` | — | owner | Effective redacted policy, config_revision and ETag | - |
| `POST /api/v1/configuration/plans` | — | owner | {scope,expected_config_revision,changes}; library or project-scoped normalized diff, impact/restart effects and exact config revision | O |
| `POST /api/v1/configuration/plans/{id}/commit` | — | owner + confirmed: true + expected config revision | One exact plan result; settings and impact confirmation use the same owner session locally or remotely | N |
| `POST /api/v1/contexts` | version_id, page_path, render_instance_id, input | owner/scoped context-writing workflow | Accept a direct JSON/text stream or a sealed purpose=context uploaded-object reference and return scoped context_ref; large transfer chunks/resumes automatically | K |
| `GET /api/v1/contexts/{id}` | — | current authorized record/context scope | Stream exact context bytes; an opaque reference never authenticates the read by itself. An optional fresh-proof mode (below) returns a body-less 304 proof instead | - |
| `GET/HEAD /api/v1/documents` | project_id, lifecycle, review, revisit, document_purpose, cursor, limit | scoped authenticated | Filtered, paginated list with exact version/review/freshness/lifecycle summaries from registry | - |
| `GET/HEAD /api/v1/documents/{id}` | — | scoped authenticated | Metadata, latest published pointer, summary and allowed actions | - |
| `POST /api/v1/documents/{id}/lifecycle-plans` | — | owner | Exact archive/trash/restore/purge impact at resource revision | O |
| `GET/HEAD /api/v1/documents/{id}/revisit` | — | owner | Independent document flag and individual/create precondition | - |
| `PUT /api/v1/documents/{id}/revisit` | — | owner + individual/create precondition | Body {flag}; independent of review | K |
| `GET/HEAD /api/v1/documents/{id}/versions` | cursor, limit | scoped authenticated | Immutable identities, source basis and review per version | - |
| `GET/HEAD /api/v1/drafts` | project_id, cursor, scan_job_id | owner or current draft.write/draft.publish scope for the exact draft | Unpublished candidates/status with individual validators and captured base | - |
| `GET/HEAD /api/v1/drafts/{id}` | — | owner or current draft.write/draft.publish scope for the exact draft | Unpublished candidates/status with individual validators and captured base | - |
| `PATCH /api/v1/drafts/{id}` | — | owner or current draft.write scope + draft If-Match | Reject preparing/ready work or replace a ready candidate from sealed result staging; retain prior candidate/history and captured base, never publish implicitly | K |
| `GET/HEAD /api/v1/drafts/{id}/file` | revision, path | owner or existing exact-draft read authority, exact revision and path | Guarded attachment stream; no management-origin inline HTML | - |
| `GET/HEAD /api/v1/drafts/{id}/files` | revision, cursor | owner or existing exact-draft read authority, exact revision | Complete paginated sealed candidate inventory | - |
| `GET/HEAD /api/v1/drafts/{id}/history` | cursor | Owner or exact draft scope | Cursor history of candidate changes. | - |
| `POST /api/v1/drafts/{id}/publish` | — | owner or current draft.publish scope + draft If-Match | Publish ready candidate only if base is current; 409 on stale base, draft remains available | K |
| `POST /api/v1/drafts/{id}/reject` | — | owner or current draft.write scope + draft If-Match | Reject preparing/ready draft with closed `{}` body; return `200 OK` `DraftView` + `ETag` (allowlisted under `action_projections` in `response-sensitivity.json`); fence linked preparation job; remote-eligible under Gul single-gateway policy | K |
| `POST /api/v1/drafts/{id}/render-sessions` | — | owner or existing exact-draft read authority + draft If-Match | Exact ready candidate/page in isolated renderer; 201 | K |
| `DELETE /api/v1/drafts/{id}/render-sessions/{session_id}` | — | authenticated owning principal, exact draft/session | Close candidate delivery; 204 | - |
| `POST /api/v1/drafts/{id}/render-sessions/{session_id}/renew` | — | originating owner/workflow authority, exact draft/session | Recheck candidate and current authority; renew existing lease | - |
| `POST /api/v1/drafts/{id}/retry` | — | owner + predecessor draft If-Match | Full finding-bound generation request; failed/rejected predecessor, new linked job/draft, captured base retained | K |
| `GET /api/v1/events` | transport, stream_epoch, after | authenticated, current event visibility | SSE-format notifications via bearer-authenticated fetch or polling; no private model reasoning | - |
| `POST /api/v1/findings/{id}/decisions` | — | owner + finding If-Match | Body decision approve/reject; apply authorized overlay atomically, publication stays separate | K |
| `POST /api/v1/generations` | — | owner or current generation.request scope; finding-bound requests owner-only | Explicit scope and publication/draft intent; finding-bound intent is draft; durable job | K |
| `POST /api/v1/imports` | — | owner or current import.publish scope | Canonical import request requires upload_id and explicit document_id; publish 201, return identical explicit version 200, or commit a 202 receipt for job.kind=import pending atomic publication | K |
| `GET /api/v1/jobs` | — | owner/scoped job principal | Confirmed state, coverage, attempts, cancellation/unknown-outcome reason and individual ETag | - |
| `GET/HEAD /api/v1/jobs/{id}` | — | owner/scoped job principal | Confirmed state, coverage, attempts, cancellation/unknown-outcome reason and individual ETag | - |
| `POST /api/v1/jobs/{id}/cancel` | — | owner or current job.cancel scope for the exact job | Durable cancel intent; late result application fenced; external cancellation may remain unknown | K |
| `GET/HEAD /api/v1/jobs/{id}/findings` | kind, status, cursor, limit | owner | Exact context, evidence, approval_required and individual finding/overlay validators | - |
| `GET/HEAD /api/v1/jobs/{id}/items` | cursor | owner | Stored work-unit ordinals/outcomes by cursor; current-authority identity masking | - |
| `GET/HEAD /api/v1/jobs/{id}/maintenance-report` | — | owner | Stored run snapshot/basis, current counts and resource links | - |
| `GET/HEAD /api/v1/jobs/{id}/members` | cursor, impact | owner | Complete fixed roster by cursor; optional impact=reviewed; unavailable placeholders preserve counts | - |
| `POST /api/v1/jobs/{id}/resume` | — | owner + current job If-Match + explicit reconciliation/retry decision | Safe resumed work only; new external attempt requires its recorded authorization | K |
| `GET/HEAD /api/v1/lifecycle-plans/{id}` | cursor, limit | Owner | Exact saved plan and paged impact. | - |
| `POST /api/v1/lifecycle-plans/{id}/commit` | — | owner + expected revision + confirmed: true | One unexpired exact-impact plan, rechecked eligibility and resource/config revisions | N |
| `GET /api/v1/operations/{operation_id}` | — | original principal with current scopes | K/O-key receipt or committed natural-plan result; no cross-principal disclosure or fresh dispatch | - |
| `POST /api/v1/overlays/{id}/undo` | — | owner + current overlay If-Match | Conflict-safe reversal, not replay of obsolete metadata | K |
| `POST /api/v1/packages/validate` | — | owner/scoped agent | Validate a sealed upload or stream a raw directory/archive/file into validation staging; optional metadata, no author manifest or arbitrary server path | O |
| `GET/HEAD /api/v1/projects` | cursor, limit | scoped authenticated | Visible registered projects | - |
| `POST /api/v1/projects` | — | owner | Register logical identity; source/disclosure choices are explicit remembered configuration | K |
| `POST /api/v1/projects/{id}/source-captures` | — | Owner or current version.read and source.read | Capture exact source selection and record its reads. | K |
| `GET/HEAD /api/v1/projects/{id}/source-reads` | source_id, cursor | Current source authority | Retained or reference-only read summaries. | - |
| `GET/HEAD /api/v1/projects/{id}/sources` | cursor, limit | approved project visibility | Logical source identities, exact revisions, retention/disclosure policy and current availability; no arbitrary root paths | - |
| `GET/HEAD /api/v1/providers` | — | Owner | Active provider status probe. | - |
| `GET/HEAD /api/v1/questions/{id}` | — | owner | Original question, target/read context, completed answers/citations, limitations, separately labelled partial/error state | - |
| `GET/HEAD /api/v1/questions/{id}/answers` | cursor | Owner | Cursor history of immutable final, partial and error answers. | - |
| `GET/HEAD /api/v1/questions/{id}/context` | — | Owner | Complete retained display snapshot. | - |
| `GET/HEAD /api/v1/questions/{id}/text` | — | Owner | Complete retained question text. | - |
| `GET/HEAD /api/v1/retention/audit` | category, job_id, cursor, limit | Owner | Cursor retention audit with run configuration revision. | - |
| `GET/HEAD /api/v1/retention/eligibility` | — | Owner | Retention eligibility and protected-tree counts. | - |
| `POST /api/v1/retention/reconcile-clock` | — | Owner | Confirmed clock reconciliation at the expected config revision. | K |
| `POST /api/v1/scans` | — | owner or project-scoped scan.request grant | Captured scope/depth/current target set/config_revision; no policy/budget expansion; durable 202 job | K |
| `GET/HEAD /api/v1/search` | q, project_id, lifecycle, versions, kind, cursor, limit, document_purpose | scoped authenticated | Title/text/region/topic/source results with eligibility filtering before counts/snippets | - |
| `GET /api/v1/session` | — | authenticated | Owner/device/session identity, nullable expiry and current credential scope; no bearer secret echoed | - |
| `DELETE /api/v1/session` | — | current authenticated session | Revoke current session and streams; clear its remembered client credential | N |
| `GET /api/v1/sessions` | — | owner | Revocable device/session list, no raw secrets | - |
| `DELETE /api/v1/sessions/{id}` | — | owner | Revoke exact device/session and protected streams | N |
| `GET/HEAD /api/v1/source-captures/{id}` | cursor | Current source authority | Capture metadata and read page. | - |
| `GET/HEAD /api/v1/source-captures/{id}/diff` | other, cursor | Current source authority | Compare two persisted captures. | - |
| `GET/HEAD /api/v1/source-captures/{id}/reads` | cursor | Current source authority | Capture metadata and read page. | - |
| `GET/HEAD /api/v1/source-reads/{id}` | — | Current source authority | Verified exact bytes from an authorized source. | - |
| `GET/HEAD /api/v1/status` | — | owner | Redacted service, provider (`enabled`, `available`, `reason: "ai_disabled"\|"feature_not_ready"\|"status_not_observed"`), backup and retention status, closed `scheduler` status (`available: false, paused: false, reason: "ai_disabled"\|"feature_not_ready"` when AI or scheduler is off; `{available: true, paused: boolean, reason: "recovery_hold_pending_review"\|null, last_checked_at, next_due_at, schedules, recent_coalesced, unchecked_windows}` when enabled), staging byte/count summary and pending-upload link, available actions and actionable unavailable reason | - |
| `GET/HEAD /api/v1/topic-assignments` | document_id, version_id, page_path, region_id, cursor, limit | owner, exact document/version/page/region filters | Existing assignments including owner pin/rejection state and each ETag | - |
| `PUT /api/v1/topic-assignments/{id}` | — | owner + individual If-Match | Set pinned/accepted-or-rejected decision; record rejection fingerprint and prevent silent AI override | K |
| `GET/HEAD /api/v1/trash` | project_id, cursor, limit | Owner | Trash page with purge eligibility. | - |
| `POST /api/v1/uploads` | — | owner or exact scope-by-purpose authority from import workflow | Create bound result/context/body/metadata staging; the canonical purpose/target table governs draft-only versus publication preparation | K |
| `GET /api/v1/uploads` | cursor, state, unadopted | owner | Cursor pending-upload discovery, including uploads whose originating workflow credential is gone; state/unadopted filters and actual bytes/activity/target/reuse/pins | - |
| `GET /api/v1/uploads/{id}` | — | owner or originating workflow principal, with current target scope | Confirmed staging state/checkpoints, reusable/unavailable_reason and cursor-linked entry/pin progress; no publication | - |
| `POST /api/v1/uploads/{id}/abandon` | — | owner or originating workflow principal, with current purpose/target scope | Stop further transfer/seal acceptance, retain existing adopted references and protect active/unknown work before reclaiming unreferenced staging | K |
| `POST /api/v1/uploads/{id}/complete` | — | owner or originating workflow principal, with current purpose/target scope | Seal an exact end-of-input checkpoint; expose sealing progress or sealed result and retain resumable open state on a recoverable failure | K |
| `GET /api/v1/uploads/{id}/entries` | cursor | same current upload authority | Cursor entry identity/kind and accepted progress; no whole-inventory requirement | - |
| `PUT /api/v1/uploads/{id}/entries` | path, kind | owner or originating workflow principal, with current purpose/target scope | Stream regular-file bytes/chunks, archive transport bytes or typed directory/link entry data; resumable exact path/offset identity; file chunks carry the byte offset in `Haeryong-Upload-Offset` | N |
| `GET /api/v1/uploads/{id}/pins` | cursor | same current upload authority | Cursor pin/adoption references and reasons preventing reclamation, without secret material | - |
| `GET /api/v1/uploads/{id}/ranges` | path, cursor | same current upload authority | Cursor accepted byte ranges for exact paths, optionally filtered by path, bound to the confirmed checkpoint | - |
| `GET/HEAD /api/v1/versions/{id}` | — | scoped authenticated | Normalized metadata summary, immutable manifest/inventory references, actual source basis, default page and personal-state links; no requirement to inline the full directory | - |
| `GET/HEAD /api/v1/versions/{id}/annotations` | cursor, limit | owner | Anchors/notes with each individual ETag | - |
| `POST /api/v1/versions/{id}/annotations` | — | owner | New version/page/region note with inline text/context or immutable body/context references; no total note/state size cap | K |
| `GET/HEAD /api/v1/versions/{id}/assessments` | target_set_id, scope_kind, page_path, region_id, cursor, limit | authorized version/target scope | Published history, target_set_id and version/page/region scope filters, typed coverage and selected applicable summary; no unknown or zero-unit scope is silently aligned | - |
| `GET/HEAD /api/v1/versions/{id}/assessments/coverage` | coverage_set_id, attempt_run_id, scan_job_id, cursor, limit | authorized version/target scope | Cursor fixed required-unit tuples, outcome/reason/discrepancy and contributing assessment_id/target_set_id; counts derive from these records | - |
| `GET/HEAD /api/v1/versions/{id}/backlinks` | page_path, region_id, cursor, limit | scoped authenticated | Incoming canonical edges with visibility filtering | - |
| `GET/HEAD /api/v1/versions/{id}/file` | path, resolve_link | owner or current version.read scope | Stream an immutable regular file or return typed directory/link metadata; resolve_link=true explicitly resolves in-version links and reports exact requested/resolved paths and target validator | - |
| `GET/HEAD /api/v1/versions/{id}/files` | directory, kind, cursor, limit | owner or current version.read scope | Cursor listing/stream of exact file/page/directory/link entries, byte sizes, media/preview metadata and digests | - |
| `POST /api/v1/versions/{id}/indexes/rebuild` | — | owner | Exact-version same-revision replacement jobs; kind search/references/all; no job resume | K |
| `GET/HEAD /api/v1/versions/{id}/indexes/validate` | kind | owner | Read-only deterministic derived-index comparison; honest consistent/inconsistent/incomplete result | - |
| `GET/HEAD /api/v1/versions/{id}/metadata` | kind | owner or current version.read scope | Stream exact normalized or explicitly supplied metadata; absent supplied metadata is explicit, not an injected payload file | - |
| `GET/HEAD /api/v1/versions/{id}/package` | — | owner or current package.export scope | Stream an exact version's directory archive as an attachment, preserving payload paths/bytes; optional service metadata is separate | - |
| `GET/HEAD /api/v1/versions/{id}/page-position` | page | owner | Exact page's position/navigation state and its individual validator/create precondition | - |
| `PUT /api/v1/versions/{id}/page-position` | page | owner + individual/create precondition | Save {page_query,page_fragment,position} for this page only; does not move the last-opened pointer | K |
| `POST /api/v1/versions/{id}/questions` | — | owner, remembered/default or explicit source mode and exact page/context | Records pinned/current choice, page/region, requested targets/read set and durable job; 202 with question_id/job_id; missing source cannot count as verified | K |
| `GET/HEAD /api/v1/versions/{id}/questions` | cursor | owner | Saved question summaries, exact context, job state and latest completed answer identity | - |
| `GET/HEAD /api/v1/versions/{id}/reader-preference` | — | owner | Version-specific personal preferred default page and individual validator/create precondition | - |
| `PUT /api/v1/versions/{id}/reader-preference` | — | owner + individual/create precondition | Save {default_page:path-or-null}; null clears the personal override without editing immutable metadata | K |
| `GET/HEAD /api/v1/versions/{id}/reading-position` | — | owner | Version's last-opened page/navigation pointer and first/last-opened times, with its own validator/create precondition | - |
| `PUT /api/v1/versions/{id}/reading-position` | — | owner + individual/create precondition | Save {page_path,page_query,page_fragment,opened}; pointer/observation only, no per-page position or review transition | K |
| `GET/HEAD /api/v1/versions/{id}/references` | cursor, limit | scoped authenticated | Source-only cursor collection of persisted declarations and guarded live resolution states | - |
| `GET/HEAD /api/v1/versions/{id}/references/resolve` | reference_id, page_path, region_id | scoped authenticated | One immutable query-form ID, optional bound source page_path/region_id; exact authorized target or minimal historical gone | - |
| `GET/HEAD /api/v1/versions/{id}/related` | page_path, region_id, cursor, limit | scoped authenticated | Separate overlays with rationale, origin, current decision and individual validators | - |
| `GET/HEAD /api/v1/versions/{id}/render-bootstrap` | page_path | authenticated host with version.read scope | Small selected-version/default-page/loader context; no whole-directory envelope or owner bearer. Single-port delivery reports renderer_available=true and delivery=single_port_opaque_sandbox for local and Tailscale remote callers without per-version mappings; legacy loopback_renderer_origin/private_renderer_origin and unmapped-HTTPS renderer_remote_ingress attachment fallback apply only to legacy multi-port delivery. Availability describes configured construction, not successful reservation or reachability | - |
| `POST /api/v1/render-delivery/principal-end` | — | verified cockpit socket and one valid Aquarium-Principal-Ref | End the ref's live deliveries and unused handoffs. Empty 204 on first, duplicate or unknown ref. TCP bearer calls receive 403 FORBIDDEN | N |
| `POST /api/v1/versions/{id}/render-sessions` | — | owner or current version.read for the exact version/project | Single-port delivery returns 201 with `{session_id,delivery:"single_port_opaque_sandbox",content_base_url,entry_url,expires_at,renew_url,close_url}` (no cookie or form-POST; durable receipts/replays never re-emit raw session_token). Sticky origin reservation, one-use form-POST handoff, and unmapped-HTTPS 503 FEATURE_NOT_READY (`renderer_remote_ingress`) apply only to legacy multi-port delivery | K |
| `POST /api/v1/versions/{id}/render-sessions/{session_id}/close` | — | current principal owning that known session | Idempotent terminal close, including after document visibility changes and from remote ingress; never release any legacy origin reservation | N |
| `POST /api/v1/versions/{id}/render-sessions/{session_id}/renew` | — | same current originating principal and exact known session | Reauthorize a live selection under current owner, version and route authority; single-port delivery returns 200 extending `expires_at` on the existing `session_id` without minting or returning a new capability token. Lease expiry alone is not logout; explicit close is terminal. Unmapped-HTTPS 503 FEATURE_NOT_READY applies only to legacy multi-port delivery | N |
| `GET/HEAD /api/v1/versions/{id}/review` | — | owner | State, exists, revision/etag or explicit create precondition | - |
| `PUT /api/v1/versions/{id}/review` | — | owner + individual precondition | Body {action, state}; explicit start/complete/reopen/clear for exact version, with history | K |
| `GET/HEAD /api/v1/versions/{id}/review/history` | cursor, limit | owner | Cursor history of exact-version explicit transitions; no page completion telemetry | - |
| `GET/HEAD /api/v1/versions/{id}/source-evidence` | evidence_id | same evidence-view authority | Lossless single-item alias for arbitrary nonempty Unicode local IDs; HEAD has the same authority and an empty body | - |
| `POST /api/v1/versions/{id}/source-evidence-verifications` | evidence_id | owner with source authority, or current version.read + source.read scopes | Explicit bounded exact-target check; optional expected digest/excerpt, separate durable result, no AI dispatch or provenance rewrite | K |
| `GET /api/v1/versions/{id}/source-evidence-verifications` | evidence_id, cursor, limit | same evidence-view authority | Canonical lossless history locator with optional cursor/limit; implemented without a new source read | - |
| `GET/HEAD /api/v1/versions/{id}/source-evidence/{evidence_id}` | — | owner or version.read; exact source bytes require current source authority | Immutable authored capture_status plus separate service_verification/history and currently authorized excerpt or typed unavailable state | - |
| `GET /api/v1/versions/{id}/source-evidence/{evidence_id}/verifications` | cursor, limit | same evidence-view authority | Cursor verification history, no new source check | - |
| `POST /api/v1/versions/{id}/source-evidence/{evidence_id}/verifications` | — | Owner or current version.read and source.read | Path-form exact-target check. | K |
| `POST /api/v1/versions/{id}/source-observations` | — | owner only | Explicit current Git observation; durable run, fixed coverage and target-bound structural triggers; additive provisional route | K |

### Protected local control

| Method and full path | Query | Principal / precondition | Result and semantics | Retry identity |
| --- | --- | --- | --- | --- |
| `POST /local/v1/authoring` | — | Protected local control and owner bearer | Submit exact local authoring work. | K |
| `POST /local/v1/copy-requests` | — | Protected local control and authorized caller | Submit a backup or portable export request. | K |
| `GET /local/v1/identity` | — | Protected local control | Read verified daemon identity. | - |
| `GET /local/v1/pairings` | — | Protected local bootstrap | Read pending pairings. | - |
| `POST /local/v1/pairings/{id}/approve` | — | Protected local bootstrap | Approve the exact pairing request. | K |
| `POST /local/v1/pairings/{id}/reject` | — | Protected local bootstrap | Reject the exact pairing request. | K |
| `POST /local/v1/stop` | — | Protected local control | Request graceful service stop. | N |
| `POST /local/v1/workflow-grants` | — | Protected workflow issuance | Issue the exact scoped workflow grant. | K |
| `GET /local/v1/workflow-grants/{id}` | — | Protected known-grant read | Read exact grant state. | - |
| `POST /local/v1/workflow-grants/{id}/revoke` | — | Protected known-grant control | Revoke the exact grant. | N |

### Infrastructure outside the manifest

`GET /health/live` is public root liveness and returns bare JSON. Browser CORS
`OPTIONS` preflight, the trusted SPA and its static assets, and the isolated
renderer `/__haeryong/*` handoff, loader and payload routes are infrastructure.
The auth router's `futureRoutes` fallback reports capability unavailability
when an implementing handler is absent. It contributes no product operation.

The peer-verified socket serves two infrastructure GETs with literal
`Host: localhost`. `GET /aquarium/v1/describe` returns the bare
`aquarium.describe/v1` document with the current instance, `peer_check: "uid"`,
the selected API, contract pin, manifest URL, tool-level SSE source and its
`resync.required` event. The registry defines the capability projection and `native_ref_forms`.
`GET /aquarium/v1/operations` returns the raw embedded operation manifest
including `errors[]` in its original byte representation. Discovery is
socket-only. See the [contract pins](schema-registry.md#aquarium-native-envelope-and-digest).

Admitted socket requests receive one server-generated ID. JSON envelopes use
that value in `request_id`. The `Haeryong-Request-Id` response header carries
the same ID on raw and bodyless responses, streams, and stored failure
replays. A stored source failure retains its original body bytes. An audit
commit failure returns typed `503 SERVICE_RECOVERING` before dispatch. The
authenticated `/api/v1/status` response includes `listener.cockpit` with
`{path, state}`, where state is `listening` or `unavailable`.


The [wire mode notes](../testing/cockpit-operation-contract.md#wire-modes) cover
bodyless replies, raw streams and endpoints with alternate native shapes.

One-time source/provider setup and local filesystem operations may use the owner CLI; their remembered configuration is reused for routine work. Service installation, coherent backup/restore and portable-export execution run where the daemon's local files are accessible, without a mandatory new remote endpoint or a separate Haeryong administrator identity. Import/content/source-read endpoints address explicit logical resources rather than arbitrary server paths. One package download is the complete selected directory version, not a full backup. Included source material follows the configured read/export scope.

## Transfers and on-demand files

No endpoint imposes a Haeryong maximum on HTML bytes, result-directory bytes, file/page count, nesting, note/state text or output size. Clients use staged uploads, cursor/stream inventories and per-file reads; no giant manifest, JSON body, Blob or render envelope is required. UI/CLI preparation is automatic and does not ask the author to split a result into multiple documents. Actual filesystem, browser, network/proxy or provider failures identify their component and preserve useful staging; finite chunk/buffer sizes are transport mechanics.

Uploads declare purpose result/context/body/metadata and the authorized target scope. purpose=result uses directory/archive/file input; context/body/metadata use the same resumable single-object transport without publishing a document. The service/clients choose internal transfer labels automatically, not author payload filename requirements. Sealed uploaded-object references may supply POST contexts, metadata_ref inputs or large body_ref inputs to their owning mutation; that operation validates purpose, digest and current target authority before adopting the object. A context-only workflow cannot reinterpret its staging handle as a publishable result.

Large context/text/metadata must not depend on one uninterrupted HTTP body fitting a proxy's request ceiling. Clients can use the same checkpointed smaller-chunk upload path, then send a small reference-bearing request to the original operation. Direct-stream and uploaded-reference submissions normalize to the same exact object bytes and semantic context for retry identity; operation receipts still govern lost-response recovery. Finite proxy/chunk sizes constrain a transport step, not total saved input/output.

Upload path is an exact normalized relative UTF-8 payload path, percent-encoded once in transport. The client preserves the original selection_name separately from payload paths; all protocol preparation is automatic. The following v1 shapes are frozen only after their G-CONTRACT fixtures pass, and are the proposed shared HTTP/CLI semantics.

| Step | Proposed wire shape and required behavior |
| --- | --- |
| Create | POST /uploads with {purpose,target,input_mode,selection_name?}. result accepts directory/archive/file; other purposes use object. Validate the exact [purpose/target and authority table](import-workflow.md#purpose-target-and-authority), including draft-specific targets and body/metadata action variants. Return upload_id, state=open and checkpoint. This preparation has its own key, distinct from the final consumer key. |
| Directory file chunk | PUT /uploads/{id}/entries?path={encoded_path}&kind=file with raw application/octet-stream bytes, Haeryong-Upload-Offset (nonnegative decimal), Haeryong-Upload-Chunk-SHA256 (hex digest), optional Haeryong-Upload-Length (total entry length) and Haeryong-Upload-Final:true on the last chunk. A zero-length final chunk represents an empty file. The Haeryong client computes headers, not the artifact author. |
| Directory/link entry | The same PUT uses kind=directory with JSON {} or kind=symlink with JSON {link_target}. Entry identity is upload_id plus exact path/kind; a repeated identical entry succeeds and changed kind/link data fails 409 INPUT_CHANGED. No external link target is copied. |
| Archive/file/object mode | The service returns an automatically chosen transport entry label and the client uses the same file-chunk protocol for that one stream. The label is not an author filename requirement or an injected payload entry. Archive expansion produces the directory inventory; file mode preserves the selected filename; object mode seals opaque context/body/metadata bytes. |
| Chunk acknowledgement | Return accepted offset/ranges and the confirmed checkpoint only after persisting the accepted bytes and checkpoint. A byte offset and length describe bytes, never Unicode characters. Identical accepted bytes replay; changed bytes or incompatible overlap at an accepted offset fail 409 INPUT_CHANGED. Chunk digest mismatch is 422 HASH_MISMATCH. Overlap/gap rules never mark unreceived bytes complete. |
| Complete | POST /uploads/{id}/complete with {checkpoint}. Missing ranges/end markers fail 409 INVALID_TRANSITION with the required progress. Reserve complete input, enter sealing and forbid writes. A completed 200 receipt describes sealed staging; a completed 202 receipt describes upload_seal work, never publication. The same active checkpoint under a different valid key commits that request's own 202 receipt pointing to the existing job. Same-key replay returns its original outcome; a different checkpoint while sealing conflicts. See [completion recovery](import-workflow.md#composite-operation-ids-and-recovery). |
| Failure/recovery | Retain checkpoints and the actual error. Under the [coupled seal rules](import-workflow.md#cancelling-sealing-versus-abandoning-an-upload), return to open only after confirmed recoverable failure/cancel and worker stop, and only if the upload is not abandoned. Reconciliation may retain an already committed seal but cannot let a fenced attempt finalize or reopen an abandoned upload. A deliberate new completion uses a new key; a lost-response retry retains its original key/checkpoint. No content or progressing-transfer deadline is added. |
| Abandon | POST /uploads/{id}/abandon with {} atomically records abandoned and fences new writes/adoption/seal finalization. Record cancel intent on an active upload_seal job; finish it as cancelled only after stop is confirmed. A completed seal job is not rewritten. Preserve adopted objects and active/recovery pins; later failed-worker results cannot reopen the upload. Replay returns the same effect under current authority. |

upload.state is open/sealing/sealed/abandoned; adoption remains a separate reference relationship. GET /uploads defaults to open/sealing/sealed and accepts state filters and unadopted=true. The exact [summary/detail field table](import-workflow.md#upload-list-and-detail-shapes) governs all clients: list items have detail_url and summaries, while checkpoint, error and ranges/entries links are detail-only. Owner recovery can inspect/resume/complete/abandon after originating credential loss under current target authority. No original bearer is required.

[Import workflow](import-workflow.md) defines exact-target reuse, pin acquisition and seal cancel/abandon coupling. A sealed result may support a deliberately new base of the same document, never a changed project/document/draft target. reusable depends on actual bytes and current authority, not state alone. Cancel an upload_seal job to stop verification while retaining the input; only explicit upload abandon discards its future reuse. Do not reopen writes until the cancelled worker is stopped/reconciled. Detail/pin lists remain cursor-capable.

An idle connection may close and resume from its checkpoint without abandoning the upload. Staging cleanup requires proven abandonment or completed ownership transfer plus no active, unknown, saved or pending-adoption reference. Simple age, a lost connection, page close or expired renderer-delivery lease cannot establish upload abandonment, release such pins, discard progressing work or delete a completed library result. The selected janitor trigger and recoverable idle policy are implementation choices, not an artifact quota.

POST imports consumes a sealed snapshot and semantic intent. It does not read a still-changing client directory at commit. Optional Haeryong metadata is supplied explicitly inline or by uploaded immutable metadata_ref; any payload manifest.json is an ordinary file. Missing service IDs are assigned once to the import operation. A 202 receipt means durable accepted work, not a published partial directory; the job/operation result identifies the complete version only after atomic publication. Cancellation/integrity failure leaves no visible prefix version.

POST /imports uses the complete [canonical request and acceptance rules](import-workflow.md#client-association-and-import-request). Clients resolve remembered choices before transfer and send document_id explicitly; missing is INVALID_REQUEST and null selects a new document. project_id, when omitted, comes only from the sealed upload target. Ordinary UI/CLI send their pre-transfer base explicitly; low-level omission captures latest once at the first valid POST /imports reservation. Receipt replay reuses that captured base. No handler consults hidden workflow defaults, changes the target or captures a fresh base on retry.

GET file preserves exact content bytes and returns its strong content validator. Path lookup follows the [package exact-first rule](package.md#directory-paths-and-page-identity): only a unique canonical-equivalent Unicode fallback is allowed, ambiguity is INVALID_REQUEST with reason ambiguous_path, and case-folding/renaming never occurs. Report actual resolved_path and preserve requested_path/navigation_path when spelling differs. Range reads and resumptions use the same immutable object; a mismatched If-Range falls back to the complete current immutable object response, never stitches different versions. The loader verifies requested bytes incrementally or through verified chunk/object delivery as specified by the package/viewer contracts. Cursor file lists may filter by directory/page/preview type without excluding unlisted files from the stored snapshot. The renderer uses an unprivileged version-specific content root with these same exact path semantics, including root-relative links and concurrent pages; a mutable global current-version asset root is insufficient.

Without resolve_link, a directory or symlink returns typed metadata {path,kind,link_target?,files_url?}. With resolve_link=true, follow only links resolved inside the immutable version with that same exact-first lookup and report requested_path, resolved_path and the resolved file's validator. A directory still returns listing metadata; cycles, outside-tree targets and missing targets return NOT_FOUND with reason=unresolved_link to an authorized caller, without filesystem access outside the result. An unprivileged loader applies the same resolution. Canonical page/region identity uses the actual resolved HTML entry's exact page_path; optional navigation_path preserves an authored alias as navigation context, never as a new page or source identity. Range is defined for regular-file bytes, not directory/link metadata; unsatisfiable byte ranges return 416 without a success body.

Large JSON/text fields use an immutable body_ref, metadata_ref or context_ref plus digest and streamed retrieval. References are bound to the authorized record/scope and normalized by content identity for semantic request fingerprints. Saved notes/questions/jobs adopt context objects with their own pins, so disposing a render channel does not erase saved context. Control messages carry the handle; callbacks/native handles/owner credentials are never serialized as management authority. There is no total serialized-author-state cap or silent prefix truncation. Actual provider context/output windows constrain a selected AI call separately, not storage or rendering.

POST /contexts uses an explicit input selector and binding: input=direct (default) accepts the exact UTF-8 JSON or text request bytes under its Content-Type; input=upload accepts a small JSON {upload_id} naming a sealed purpose=context object. The input selector and binding use query parameters under [context binding normalization](import-workflow.md#context-binding-transport-normalization): version_id is required, and omitted page_path/render_instance_id becomes null. The upload's JSON target still requires all three keys explicitly. Fresh submissions must match the current channel/workflow and the complete normalized uploaded target; omission never clears or inherits a non-null render binding. After channel loss, an authorized owner recovery may resume/adopt the original persisted context/action binding under current version/target authority; it does not retarget the object to a new render_instance_id or claim that a new page supplied old data. A handle alone grants no recovery authority. Both forms normalize to identical context bytes/digest and binding for retry identity. The response supplies context_ref, bytes_sha256 and media_type; GET /contexts/{id} uses that exact context_ref as id. The host, not page code, performs this authenticated operation after the sender-bound context.transfer protocol. A ready context is not yet a saved note or question; an accepted Save/Ask transaction adopts it and its pins. A transient data reference is never an authentication credential.

GET /contexts/{id} also carries a closed **fresh-binding proof mode**, selected only by the presence of the `Haeryong-Context-Binding` request header: canonical unpadded base64url of one UTF-8 JSON object with exactly `version_id`, `page_path` and `render_instance_id` (JSON null as the only absent form; the same [context binding normalization](import-workflow.md#context-binding-transport-normalization) family). The mode additionally requires exactly one strong `If-None-Match: "sha256-<hash>"` naming the expected object digest from the host's receipt, and rejects a combined `Range`. In one transaction the server proves current record authorization, that the caller is the exact originating session, and that the persisted tuple and digest match; success is a `304` with no body and no Content-Length, carrying the record's strong `ETag` and the `Haeryong-Context-Verified: fresh` response marker (exposed to permitted cross-origin trusted callers). A mismatch returns `412 PRECONDITION_FAILED` (retryable false); malformed, duplicate, padded, CR/LF-carrying, non-canonically-encoded or structurally invalid header values return `400 INVALID_REQUEST`. This private mode redefines If-None-Match semantics relative to a standard conditional GET (match is a 304 success, mismatch a 412 rejection) and never streams bytes; the staged object is not opened for the metadata proof. Absent the binding header, the ordinary authorized recovery GET keeps its exact current behavior — including ignoring standalone If-None-Match/If-Match/Range headers with a full-byte 200 — and never emits the marker; `HEAD` remains unrouted. The planned M2 native transport maps a closed `verifyContextFresh` named operation (exact context id, immutable tuple and bytes_sha256, typed verified/ETag result, no byte-stream fabrication and no generic header passthrough) to this same header pair Go-side; until that bridge exists a native call fails honestly as an unimplemented operation.

## Concrete composed response shapes

Successful responses use `data`, `request_id` and applicable resource identity/revision/etag. Durable K responses and plan commits retain operation_id, including committed 202 job-creation and replay responses; the operation is not identified only by job_id. A read of absent review/Revisit/reading state follows the registry's explicit exists/create-precondition shape. Lists return each mutable item's validator, never require a client to use the collection validator for a member.

A saved question contains question_id, version_id, nullable page_path/region_id, artifact page_query/page_fragment, optional navigation_path, question text or body_ref, inline display_state or context_ref, source_mode, target_set_id, resolved targets, created_at and job_id. A non-null region_id always includes its exact canonical page_path. Each completed answer has answer_id, body or body_ref, created_at, project-source citations, separate explanation_references and limitations. explanation_references follow the registry's exact version/page/hash object and never claim project-source observation.

Completed citations follow the normative [shared citation union](schema-registry.md#source-and-assessment-views). observed_input requires an actual producing-attempt observation; posthoc_verified requires a successful captured/matched exact-target verification and does not prove original provider input. Model-authored IDs, paths or labels cannot create those records. Compose current availability and excerpt access without rewriting the original evidence.

These basis values describe evidence acquisition, not semantic claim support or complete coverage. Record the claim-support evaluation and its limits separately. Unobserved/unverified authored citations may remain in raw imported metadata or labelled incomplete output, but cannot be represented as a service-verified citation. An optional package_evidence_ref {version_id,evidence_id} is valid only where that immutable entry matches the same source/location/bytes; current-source work at B cannot reinterpret A's evidence or append evidence to its immutable version.

GET /questions/{id} composes authorized recorded excerpts or explicit current availability/bytes_origin/reason with citations. A citation does not authorize a fresh arbitrary source read. If requested pinned/current source is unavailable, persist the limitation or unable_to_verify outcome; never silently substitute explanation-only success or an empty verified target set. Clearly labelled explanation-only commentary may cite supplied explanation bytes without claiming project source was checked. Partial output remains distinct from a complete answer and the end of a stream does not upgrade it. Provider session/request IDs remain server-side in attempt records.

Assessment history returns assessment_id, version_id, scope {kind:version|page|region,page_path,region_id}, target_set_id, coverage, state, evidence/rationale/limitations, origin, config_revision and time. Applicable freshness has source_intent, target_set_id, captured_at, scope, status, coverage {coverage_set_id,unit_kind:version|page|region,eligible,assessed,complete,units_url}, assessed_at and reassessment_required. The coverage resource enumerates the fixed required tuples {kind,page_path,region_id} with outcome, discrepancy, reason and nullable assessment_id plus target_set_id. Summary counts derive from these persisted records; omitted/blocked units cannot disappear from the denominator. Counts are nonnegative integers from an explicit eligible scope; complete is false for zero/unknown eligibility, missing target or partial/unavailable required coverage. The registry defines aggregation and target precedence, including compatible same-target page contributions from separate coverage sets without overlapping counts. Return each contribution's source assessment/coverage-set identity. Unapproved proposals remain findings. The reassessment flag can coexist with an outdated status and is not a synonym for one status value.

Topic-assignment PUT accepts {pinned,decision}, with decision accepted/rejected; pinned plus rejected is invalid. Rejected applied assignments retain prior evidence/history. Reading-position PUT accepts {page_path,page_query,page_fragment,opened:boolean} and changes only the owner/version last-opened pointer and service-assigned first/last-opened timestamps. A null page_path is the whole-version/listing context. GET links the selected page-position resource without lending its pointer ETag to that record. Page-position PUT accepts {page_query,page_fragment,position} for the exact query page and uses its own owner/version/page validator; position may carry page-local region and offset/progress. Saving it never silently moves the version pointer. Reader-preference PUT accepts {default_page:path-or-null}; a valid selected HTML path overrides the immutable default for that owner/version, and null clears the preference. Explicit page/deep links remain first priority. Continue follows the version's last-opened pointer, whereas open-without-page chooses personal default, immutable default, root index.html, sole HTML, then Files/Pages in that order. None of these actions publishes a version or changes Review. Clients coalesce and serialize autosaves per resource using the latest acknowledged validator and one ID per submitted save, not one receipt per scroll event. On 412, retain unsaved state, re-read and reconcile navigation intent before another write.

Source status uses the registry's immutable source identity, retention_mode, availability, bytes_origin and typed reason. GET /status composes service (readiness/runtime_generation), provider (implemented capabilities and normalized availability/limits without account secrets) and backup. Backup exposes mode=manual when no schedule is configured, last_complete_verified {set_id,completed_at,verified_at,age_seconds} or null, last_attempt {job_id,state,stage,completed_at,error?} or null, and last_trial_restore {state:not_run|passed|failed,completed_at,error?}. A not_run trial has completed_at:null; errors are sanitized and no raw path is returned. A latest failed/incomplete attempt does not erase the previous complete verified set. No complete set is shown as not yet created; checksum verification cannot imply a trial restore ran. Storage reports staging_bytes, pending_upload_count and pending_uploads_url from upload/reference accounting, without a quota or expiry policy. Unsupported sections say unavailable with capability/reason, not fabricated healthy status.

Pairing rejection acts only on pending or approved-but-unredeemed requests, atomically prevents redemption and produces rejected polling status. Reject/approve use the normal K receipt rule; an already issued session is revoked through the session route. Client Cancel merely stops polling and forgets the polling secret, leaving server expiry or owner rejection to close the request.

Draft PATCH {action:reject} is valid for preparing/ready and records rejection plus durable cancellation/fencing of linked work. {action:replace,upload_id,metadata_ref?} requires ready and a reusable sealed purpose=result upload whose target.draft_id equals the draft in the route and whose project/document intent also matches. Null or another draft_id is INVALID_REQUEST; owner authority does not retarget the handle. Any metadata_ref must match the metadata/draft_replace target and this operation ID under [upload purpose and authority](import-workflow.md#purpose-target-and-authority). Replacement creates a new draft revision while preserving its captured base and prior candidate/history, and does not publish. Published drafts cannot be edited. Changing a stale base requires an explicit new linked generation/draft workflow, not overwriting base_version_id through replacement.

A finding's Create draft action uses POST /generations with finding_id, expected_finding_revision, intent=draft and the explicit captured generation scope. Request reassessment uses POST /scans with that originating finding identity/revision when applicable and its captured scope/depth/target selection. The service checks current finding applicability, source/provider authority and budgets. Neither action approves other findings, changes policy or publishes content. Version comparison composes the two authorized path-ordered file inventories and metadata; no separate diff endpoint or manual topic CRUD is implied by the UI.

POST /jobs/{id}/resume carries {decision:reconcile_only|continue|retry,expected_attempt_generation}. Reconcile_only observes existing work without a new dispatch; continue resumes only an uncancelled attempt with a confirmed safe continuation; retry requires the explicit retry decision and current scope/budget. Cancel intent is monotonic: a cancel-marked job cannot dispatch or apply through resume, including via paused to queued. Further requested work uses a new linked job. See the job contract for unknown/orphan accounting.

### Versions client composition (TASK-004-05)

The shared S05 screen reuses document/version reads, two exact path-ordered file
inventories, verified supplied metadata, file streams and assessment coverage. It
merges finite cursor pages in unsigned UTF-8 path order, exposes unfinished/error scope
and retries the failed cursor. Completion requires both inventories to end. File kind,
digest and symlink target changes remain structural observations; metadata/region
comparison retains exact page-local identities. Unavailable metadata is not an empty
successful comparison. Text previews read blocks on demand and verify complete bytes;
unsupported content retains original-file download. TASK-004-05 added no diff or
Review API; TASK-005-01 now supplies Review/history and the last-Reviewed default.
The [route registry](schema-registry.md#deep-link-and-versions-consumption-task-004-05)
owns additive S05 selection queries, copied-link base resolution and login return.

## Imported evidence verification

POST /versions/{id}/source-evidence-verifications?evidence_id={evidence_id} accepts JSON {} or optional {expected_bytes_sha256,expected_excerpt,expected_excerpt_ref}, plus the required operation key. It checks the immutable authored evidence's exact source identity and bounded location under current version/source authority. It never resolves that evidence to a newer branch revision, dispatches AI or changes capture_status. Expectations are optional: the digest covers the exact bounded captured bytes, and an expected_excerpt must equal those entire bytes encoded as UTF-8, without trimming or Unicode/line-ending normalization. All supplied expectations must match. Binary expectations can use a digest without text. expected_excerpt and expected_excerpt_ref are mutually exclusive; expected_excerpt_ref uses the existing purpose=body immutable body_ref transfer bound to this exact evidence/check operation. Both forms compare the same exact UTF-8 bytes and normalize identically for retry identity.

The synchronous operation creates a durable check record and returns 201 with data {operation_id,verification_id,version_id,evidence_id,outcome,target_set_id,source,location,bytes_sha256,checked_at,verified_at,reason}. outcome is captured when exact target bytes were obtained without an expectation, matched when every supplied expectation matched, mismatch when any comparison failed, or unavailable when the exact target could not be obtained. target_set_id/bytes_sha256 may be null when unavailable; verified_at is populated only for captured/matched, while checked_at records every actual check. A 201 means the check record was saved, not that source verification succeeded; clients display its outcome. Invalid input or unauthorized identity fails with ordinary registry errors before disclosure. The record retains supplied expectations or their immutable referenced bytes, permissions/config revisions and any retained-object linkage, without placing a required quote in author metadata.

GET /versions/{id}/source-evidence/{evidence_id} returns immutable authored metadata and a separate nullable service_verification (latest checked_at, then ID) with verifications_url. GET that /verifications URL lists prior records with cursors. These reads report current availability and disclose excerpts only under current source authority; they start no new source/AI work. A later restriction may make bytes unavailable without rewriting any earlier result or original generation manifest. No record becomes observed_input or proves semantic claim truth. Mismatch/unavailable records do not qualify as verified citations; captured means only limited exact-target resolution/capture. Acquire allowed existing/temporary source pins before checking, verify the same pinned bytes, recheck current authority through completion and release only when the owning check/reference no longer needs them, following source-retention policy.

## Preconditions, receipts and retry matrix

The receipt primary key is `(principal_id, operation_id)` across route families. The fingerprint includes method, actual canonical route/target, validated body and original semantic preconditions; see the shared registry for upload identity and excluded transport fields. The caller can retrieve it using just its operation ID and principal. Import receipts retain their original caller intent and one normalization_context for generated IDs, created_at, defaults and normalizer/schema version. An existing operation reuses that context before deriving a metadata digest, including when an equivalent sealed upload has a new upload_id. Incoming caller fields/metadata/content/preconditions are still compared as originally supplied; saved generated values cannot mask changed input. Transport timestamps and freshly guessed defaults are not part of retry identity.

Order: authenticate/current authorization; receipt lookup and fingerprint comparison; matching receipt replay/reconciliation; only then check original preconditions for new work. This permits recovery after a successful PUT's response was lost while rejecting a new stale edit. A replay never returns a now-hidden body or bypasses permission revocation. Completed receipt metadata is kept sufficient to reconcile without rerunning domain effects. accepted means only a durable reservation: an identical concurrent request receives the registry's stable pending response and polls operations, without a second effect. Durable job creation atomically commits a completed receipt with original_status 202 and operation_id/job_id; subsequent job failure/completion never rewrites that response. reconciling is reserved for recovery uncertainty, not ordinary in-progress work.

| Operation class | Rule |
| --- | --- |
| K mutations/jobs/import/publication | Each request's Idempotency-Key equals its own receipt operation_id. For a composite CLI command, --operation-id selects only the final domain request; upload creation, sealing and other preparation use distinct persisted UUIDs under [composite IDs](import-workflow.md#composite-operation-ids-and-recovery). Keys use one unquoted lowercase canonical UUID per request intent. Missing key is 428 PRECONDITION_REQUIRED (details.missing Idempotency-Key); invalid/quoted/multiple keys are 400 INVALID_REQUEST. An identical accepted reservation returns stable 202 pending data {operation_id,state:accepted,operation_url}; a committed response replays its original outcome. Changed request is 409 OPERATION_CONFLICT. PUT has the same receipt semantics. |
| Lifecycle/config plan commit | plan_id is the natural operation/result lookup ID when no key is supplied. Identical committed replay returns its original result after current authorization. An optional key aliases the same plan/request outcome and cannot overwrite a receipt for unrelated work. A new commit of an expired unconsumed plan is STALE_PLAN; changed inputs conflict. |
| Pairing request/redemption | No operation receipt is created; use pairing_id and polling status. The polling secret is a single-use redemption capability. Lost approved-redemption response never mints a second credential; reconnect starts a fresh request. Approve/reject remain K operations. |
| Session revocation | No separate operation receipt; session_id is the natural identity. Already revoked returns confirmed revocation if current authority permits it; revoking the caller's own credential may produce 401 on repeated logout. |
| Validation and plan preview | A supplied key creates a retrievable operation receipt with ordinary fingerprint rules. Without a key, use the returned preview/plan identity or request a new bounded preview; no hidden mutation receipt or domain effect is implied. |
| GET/status/replay | Never redispatch an AI request or apply a mutation just to reconstruct a response. |

Use individual If-Match for mutable resources and If-None-Match: * for create-if-absent personal state. Require 428 when a listed precondition is missing and 412 when it is stale. For a new commit, plan_id, expected revision and confirmed: true describe the exact owner-approved change; the service rechecks current target/config revision and owner session. Confirmation is not an authentication token. Receipt replay is not a new commit.

Unfinished/unknown external receipts cannot expire through diagnostic retention. A missing receipt after restore does not authorize repeating uncertain work. A client observing a changed runtime_generation fetches confirmed state and uses explicit reconciliation; it does not invent a new operation ID to retry automatically. Never return mutation success before durable commit. SSE disconnection is not proof of failure.

## Response, pagination and errors

The proposed list batch size is 50 and may adapt to response buffering; it is not a total-result or imported-file limit. All entries remain reachable through cursors/streaming. Mutable library lists use updated time plus ID; immutable file lists use exact path order and bind the cursor to the version/content set. Every cursor is bound to filters and runtime_generation. Reject a filter/cursor mismatch. Permission/lifecycle filtering precedes pagination/counts/snippets. Concurrent updates may require a fresh list; do not claim a frozen snapshot unless a snapshot token is explicitly returned.

The [error registry](schema-registry.md#error-registry) is shared by HTTP and CLI. Errors have code, a readable message, retryable and authorized details, with a cursor/object reference for additional issue data when needed. 412 preserves the client's unsaved draft; provider auth/quota errors do not pretend the owner's browser session expired. A typed unavailable evidence view may return 200 when its identity is authorized, while a new action requiring those unavailable bytes fails with the registered reason. The explicit verification operation instead records a typed unavailable check outcome; creating that record does not claim a successful source read.

## Events, downloads and shell routing

Composite commands follow [distinct preparation and final operation IDs](import-workflow.md#composite-operation-ids-and-recovery); a final import/question key is never reused for upload creation or sealing.

Both local and remote browser event delivery use fetch with Authorization and an SSE parser, or authenticated polling. The management bearer comes from trusted origin storage or the device's optional memory-only choice; it never appears in EventSource, asset, download or copied-document URLs. Cookie streams are not used. Large downloads use streaming handoff to destination storage without an all-in-memory Blob requirement. Browser-initiated asset/download transport follows the normative [content-delivery authority](authentication.md#content-delivery-authority), including any explicitly selected limited credential, repeated Range requests, automatic recovery and access termination. Management bearers never enter the renderer. G-VIEW/G-AUTH must demonstrate the selected Wails/private-browser construction; this API summary does not create a second credential policy. The unprivileged loader preserves normal HTML/JavaScript/module/worker/network behavior without receiving the owner bearer.

[Jobs/events](jobs-events.md) defines stream_epoch/sequence replay, restore resync and invalidation for already displayed resources. New restrictive policy, trash, purge or access loss must invalidate a renderer even when normal subsequent resource reads/events are denied.

The content-free shell serves routes from the [canonical route registry](schema-registry.md#browser-route-registry), including direct deep links. It checks session and capabilities before private metadata. Preserve exact internal version/page/region and encoded page_query/page_fragment through login; reject external/protocol-relative shell return routes. A local-only copied URL may use the configured loopback base but never makes that address canonical identity. An old client rechecks capabilities/runtime_generation and fails safely on incompatible contracts; it cannot migrate the DB.

## Current owner-session implementation

[TASK-002-03 evidence](../testing/authenticated-sessions.md) records the implemented pairing/session/device list/revocation, local job read/cancel, receipt reconciliation and authenticated SSE subset. The content-free trusted connect shell runs on the same listener. Private future feature routes remain authenticated but unavailable. Status currently reports the storage/identity foundation, not fabricated provider/backup capability. Pairing creation/polling/redemption and session revocation retain their natural identities; only approve/reject and job cancellation use K receipts here. DELETE session routes add no mandatory Idempotency-Key or If-Match.

The selected auth request/response shapes and existing authentication error mappings are additive machine-contract selections. Mandatory individual If-Match on approve/reject is an owner-approved breaking requirement for clients that omitted that header; no earlier production auth API was delivered. The old G-AUTH spike's short routes remain historical experiment adapters and were not rewritten. Successful poll is the single-use redemption boundary; no new `/redeem` endpoint or wire `redeemed` state is introduced.

## Current upload/import implementation (TASK-002-04)

The same authenticated listener now implements upload creation/list/detail, entry/range/pin discovery, streamed entry transfer, completion, abandon, POST /imports and sealed-upload POST /packages/validate. [The transfer contract](import-workflow.md#implemented-backend-transfer-boundary-task-002-04) defines end-input checkpoint promotion and replay/admission ordering. Jobs/events/operations retain current authorization and result visibility. New upload, inline metadata and file bytes are streamed independently of the bounded authentication-control JSON envelope; no authored-content quota is introduced. Known future capabilities remain FEATURE_NOT_READY, and unknown routes remain NOT_FOUND. Query/file delivery, final import/validate CLI and renderer integration are not supplied by this subset.

## Current query and configuration delivery (TASK-002-05)

Current implemented read routes include capabilities, projects/documents/versions and individual items, version files/file/metadata/render-bootstrap/source-evidence, and existing principal-scoped operations/jobs/session/events. Configuration/status use the existing same-listener owner boundary. Unknown routes remain404; known unavailable catalog capabilities return503 FEATURE_NOT_READY, while actual storage/service failures retain their typed failure codes. Capabilities report actual query/stream/resume support; stored viewer_profile html_js_v1 does not advertise an implemented renderer or loader.

Project/document cursor order is observed `updated_at, id`, ascending, with exact lifecycle/current scope predicates applied before pagination. Migration backfill is observed migration time. Semantic changes update ordering; no-op/replayed operations do not. Cursors bind library runtime identity, route/filters, principal/effective scope and current project permissions; normal restart preserves runtime identity, while mismatch requires fresh reads. Version lists order immutable sequence; file inventories order exact UTF-8 path. File `directory` filters include all descendants after exact-first/unique canonical lookup. Page size1..200 is a transport selection, not a total count limit.

The selected concrete read DTO fields are in the [registry](schema-registry.md#selected-current-query-and-configuration-shapes-task-002-05) and machine definitions. Normalized metadata streams the verified full generated manifest; `kind=supplied` streams exact supplied metadata or404 with reason metadata_not_supplied. Source evidence returns authored identity plus separate nullable service verification and the principal-specific retained/recorded/not_read_by_view states delivered by TASK-004-01; it performs no fresh Git read.

Regular-file delivery uses one verified pinned handle for full/Range/HEAD/conditional reads. Strong ETag and Repr-Digest identify the full immutable representation. Content-Digest is present for the complete200 response body, and omitted for206/HEAD; Content-Range describes206. Empty/unsatisfiable ranges return416. Requested/resolved-path headers use URL-query escaping and preserve literal names. Current authority/visibility is rechecked during delivery; bytes are withheld on stored integrity failure and read-owned pins are released. Attachment, nosniff and sandbox policy prevent imported HTML from executing in the trusted host origin.

Poll and SSE validate the entire available batch's sequence continuity before emitting domain events or advancing a cursor. A first/interior gap, foreign epoch or invalid/future cursor returns content-free resync with the current head. A hidden target is a content-free invalidation. Resync does not acknowledge unsaved client work. Status storage fields report distinct upload-owned retained-object bytes, pending open/sealing/sealed upload count and the pending-upload URL; deduplicated hash accounting is not a filesystem free-space estimate. Unavailable provider/scheduler/backup sections give explicit reasons.

## Reader foundation delivery (TASK-003-03, in progress)

The renderer-session routes above are implemented alongside the independent
reader-preference, reading-position and page-position resources. This is an
implementation boundary, not Task acceptance or browser/native qualification;
[the Reader record](../testing/reader-viewer.md) tracks unfinished work.
Render control accepts an empty body or `{}` only. Null, unknown fields and
trailing values fail before construction or operation reservation. The open K
replays its original response; renew/close use the exact natural session ID.
Closing is terminal and idempotent, including when its document is hidden.

Open returns `{version_id,render_origin,session_id,handoff:{url,secret,expires_at},lease_expires_at}`
under **legacy multi-port delivery** (`loopback_renderer_origin` /
`private_renderer_origin`), superseded for new single-port delivery by
[Single-port delivery (TASK-017-01)](#single-port-delivery-outermost-request-ids-and-field-level-diagnostics-task-017-01).
In that legacy multi-port construction, the one-use secret is submitted by form
POST to the renderer, never placed in a URL. The renderer-only HttpOnly cookie
grants no management authority. Origin ownership remains durable after delivery
close and daemon restart. A completed open receipt does not resurrect its
ephemeral handoff after restart; an active selection obtains a new session under
current owner authority.

Capabilities and bootstrap reflect the actual wired renderer facade without
constructing it during a read. An unavailable facade retains authenticated
attachment delivery. Bootstrap's loopback construction adds `render_sessions_url`
and `renderer_construction`; it contains no authored HTML, bulk assets or bearer.
Selection-specific bind/exhaustion failures remain explicit open failures.

Renderer failures use the existing error registry and `details.reason`:
unknown session is `NOT_FOUND`; closed/stale delivery, pool exhaustion, bind
conflict or definitive delivery denial is `INVALID_TRANSITION`; unsupported
account lookup is `FEATURE_NOT_READY`; ledger/binding repair or transient owner
lookup uses `SERVICE_RECOVERING`. Only the transient owner check is automatically
retryable among these renderer conditions. Pool exhaustion supplies the explicit
pool-expansion/restart remedy. A hidden document's delivery denial does not
revoke a still-valid owner session or become an indefinite transient retry.

## Evidence presentation consumption (TASK-003-04)

The single-item query alias uses the same evidence read, version visibility and
post-read authority guard as the legacy path form. It accepts exactly one
nonempty `evidence_id`, decoded once with ordinary URL-query rules; unknown,
duplicate, empty or malformed query values are 400, and a missing ID is 400
`evidence_id_required`. The legacy item path continues to reject all query keys.
Thus `.`, `..`, literal `%2e`, slash-containing and Unicode IDs remain distinct
without an author naming restriction or double decoding.

The browser uses this item alias; the native Go item read retains the exact
escaped legacy path. Both clients use the fixed history query alias, and every
service-composed `verifications_url` names it. This changes a derived locator,
not stored authored metadata. TASK-004-01 now implements GET history and the
canonical query-form POST on that alias. The legacy path-form check/history
also remain available; clients use the query alias for lossless local IDs.
Both history forms remain GET-only: HEAD is unknown (404) with no response body.
The POST on the query alias is the separate explicit verification action.

The implemented `GET /versions/{id}/metadata?kind=supplied` and
`GET /versions/{id}/source-evidence/{evidence_id}` now also serve the shared
Reader's evidence presentation. The supplied-metadata stream carries the
immutable object's strong ETag beside the exact bytes; verifying every supplied
validator over the complete bytes before parsing is the documented client
obligation in the
[registry selection](schema-registry.md#selected-current-evidence-presentation-shapes-task-003-04).
Evidence item views keep the authored records separate from the current service
truth, including retained-byte availability and the explicit `not_read_by_view`
state described below. They never start a new Git read or upgrade `capture_status`.
A successful authorized retained-byte view optionally includes
`excerpt:{bytes_sha256,data_base64?}`. The digest covers the exact bounded bytes;
data_base64 carries their complete encoding only for a nonempty selection of at
most 64 KiB. Larger or empty selections keep the digest and omit data_base64.
No excerpt is emitted for denied/unavailable/not_read_by_view states, and no
truncated payload or source/content quota follows from this inline display bound.

TASK-004-01 implements verification history, assessments and coverage reads as
specified below. Assessment producers and semantic verdicts remain future work.

## Source observation delivery (TASK-004-01)

Compatibility: implementing the catalogued check/history/assessment routes, the
`bytes_origin` result field, recorded source status, error details and
`features.source_verification` is **additive** within runtime schema 1.0.
`POST /versions/{id}/source-observations` and the selected project-source view
are **additive provisional** contracts. They introduce no config schema change,
AI call, job kind, import gate or semantic assessment producer.

| Route (under /api/v1) | Current authority and result |
| --- | --- |
| POST /projects | Owner; K; `{name}` (nonblank UTF-8, at most 128 characters), 201 shared project projection including ETag; generated identity is replay-stable |
| GET /projects/{id}/sources | Owner or current project.read in this project; `{items,next_cursor}`, sorted by source_id; logical identities only |
| POST /versions/{id}/source-evidence-verifications?evidence_id=... | Owner or current version.read + source.read for the target; K; 201 check result or stable 202 |
| GET /versions/{id}/source-evidence-verifications?evidence_id=... | Same evidence-view authority; `{items,next_cursor}`; optional cursor/limit; legacy path history supports both too |
| POST /versions/{id}/source-observations | Owner only; K; 201 run result or stable 202; scoped callers receive FORBIDDEN |
| GET /versions/{id}/assessments | Current version/anchor authority; target_set_id, scope_kind, page_path, region_id, cursor, limit; `{items:[],next_cursor:null,applicable}` in this Task |
| GET /versions/{id}/assessments/coverage | Current version/scope authority; required coverage_set_id, optional attempt_run_id, cursor, limit; `{items,next_cursor}` |

The verification POST accepts `{}` or optional `expected_bytes_sha256`,
`expected_excerpt`, `expected_excerpt_ref:{upload_id}`. Excerpt and reference
are mutually exclusive; null expectations are invalid. Inline UTF-8 excerpt
bytes are bounded to 64 KiB; larger text uses the immutable body upload bound
to this exact operation, version and evidence. Inclusive 1-based line bounds
retain line terminators, CR bytes and a missing final terminator. A digest
covers exactly those selected bytes. No text normalization is performed.

The 201 `data` is `{operation_id,verification_id,version_id,evidence_id,outcome,
target_set_id,source,location,bytes_sha256,bytes_origin,checked_at,verified_at,reason}`.
Target, hash, origin, verified_at and reason are nullable; verified_at is set
only for captured/matched. Outcome is captured, matched, mismatch or unavailable.
`source` preserves the exact recorded kind/retention/repository/revision or
snapshot identity; `location` is path with optional line_start/line_end.
History rows are `{verification_id,outcome,checked_at,verified_at}` with reason
only when applicable. Stored errors replay their original request_id.

The observation request is one closed JSON object: `{}` or optional
`source_ids:[source_id,...]`, `scope:{kind,page_path?,region_id?}`. Scope is also
closed and non-null. Unused anchors may be omitted or empty strings (never
null); page requires page_path and region requires both. Unknown keys and null values fail 400 before reservation.
Omitted scope means version. Selection is cited Git sources linked to approved
mappings, optionally narrowed by source_ids, and must be nonempty.
The 201 `data` is `{operation_id,run_id,target_set_id,captured_at,observed_at,
scope,coverage_set_id,sources}`. Its **five-field** scope is
`{kind,page_path:null|string,region_id:null|string,declared:boolean,reason:null|string}`,
identical to the copy stored on the run and coverage set. An undeclared region
records declared false/reason region_not_declared and fabricates no unit.
The fixed three-field applicable.scope does not gain these two fields.
`sources`, ordered by source_id (including recovery), contains
`{source_id,observation_id,availability,classification,reason,changed_paths:[],
dependency_scope:[],reassessment_required}`. Availability is available,
unavailable or denied; classification is direct, indirect, unchanged,
unavailable or denied. Nullable target/capture time denotes no valid capture;
an attempted denominator may still have a non-null coverage_set_id.

A missing checkout, current object **or declared base object** records
missing_source. Ambiguous approved linkage fails pre-reservation with 409
SOURCE_UNAVAILABLE, details.reason mapping_ambiguous. A nonexistent requested
page fails pre-reservation with 400 INVALID_REQUEST, details.page_path. Neither
creates a receipt/intent. Invalid or mismatched cursors and page sizes return
400 (cursor_mismatch / invalid_page_size). Authorized missing target/set/attempt
reads return 404 NOT_FOUND with respectively details.target_set_id,
details.coverage_set_id or details.attempt_run_id (alongside the existing reason);
otherwise retain nondisclosing 404 behavior.

Stored post-reservation error envelopes have **retryable:false**, even 503:
400 INVALID_REQUEST / expected_excerpt_ref_not_utf8; 412 PRECONDITION_FAILED
for policy changes; 503 SERVICE_RECOVERING / stage_failure,
check_bound_exceeded or interrupted_before_commit; 503 FILE_ACCESS_ERROR /
git_unavailable, source_read_failed, expectation_read_failed or
missing_retained_bytes. Authority invalidation settles its actual 401/403/404
class. The pre-reservation 409/400 errors above also have retryable false.
An adapter-level infrastructure error that could not be stored returns 503
with retryable true and Retry-After: 2; do not reinterpret a stored 503 as
permission to dispatch a new operation. Reconcile its receipt first.

Identical in-flight K requests return stable 202
`{operation_id,state:"accepted",operation_url}`. Browser/native/desktop and CLI
keep the **original key** for 201/202 and uncertain responses, read the named
operation until definitive, and never repeat the POST merely to recover a lost
response. The shared controller-owned intent store binds library, principal,
version and evidence; it survives panel/route/runtime remounts and retains
pending/completed/failed outcomes until the active consumer consumes them.
A replaced selection cannot receive the old result. Refresh uses the current
selection guard. Registration/configuration flows retain the same intent
ownership through remounts; cancelling a preview discards only that flow's
preview, while an in-flight commit cannot be cancelled as an unsent preview.

`GET /status` adds source
`{available,reason:null|string,configured_source_count,last_observed_at:null|time}`.
It uses configuration and the latest per-source **observation-run** rows, never
Git/filesystem probes or verification checks. All configured sources must have
an available observation for available true. No configured/observed source
means available false/reason not_observed. Failure precedence, strongest first:
source_not_registered, missing_source, missing_retained_bytes,
retained_bytes_corrupt, source_denied, not_observed. A later weaker observation
replaces that source's prior status; aggregate precedence applies after this
replacement. Storage failure returns 503 SERVICE_RECOVERING, never fabricated
not_observed health. See [selection and scope rules](schema-registry.md#source-and-assessment-views).


## Provisional static search selection (TASK-004-02 M1)

M4 implements this additive provisional selection. M5 ships the shared Library
UI and all three transports together and enables `features.search=true`. GET/HEAD `/api/v1/search` accepts only q, project_id, lifecycle
(active default/archived/all), versions (latest default/all), optional kind
(document/page/region/source/attachment), cursor and limit (50 default, 1–200).
Only q may be empty. Duplicate, unknown or other empty fields are invalid. HEAD
uses the same status/headers and no body. Successful GET uses the closed
`search_response` `{data,request_id}` schema; see the [registry](schema-registry.md#selected-static-search-foundation-task-004-02-m1m2).
Empty q produces no MATCH, zero items/count and honest index status/reasons.
Pending/partial is HTTP 200 rather than a false complete no-match.

Selected 400 INVALID_REQUEST details.reason values are invalid_query,
query_too_long, malformed_phrase, invalid_lifecycle, invalid_versions, invalid_kind,
invalid_page_size, cursor_mismatch and unknown_duplicate_or_empty_query.
Authentication remains 401; absent version.read is 403; hidden targets are
nondisclosing 404. Recovering/timeouts use 503 SERVICE_RECOVERING, retryable=true,
Retry-After: 2. A query deadline has details.reason=query_timeout; other
search storage failures have empty details. Both use the same bodyless HEAD guard.
Eligibility reuses source.Check unchanged: owner or existing version.read with
both project and exact-version scope anchors, before results/counts/snippets/
coverage/cursors/events. No search.read, source.read or project.read is added.

M4 search evaluates literal AND clauses, unicode61/trigram candidates and a direct
1–2-character fallback over the eligible ready corpus. Long phrases nominate a
bounded prefix candidate superset, then verify the entire normalized literal in
one source chunk. Aliases may satisfy unquoted components only. Repetition and
hidden corpus frequency do not increase rank. Order is exact identity/title/path,
literal title/region phrase, literal path/topic/source phrase, full components,
then substring. Descending per-clause field score weights are title=8, region=6,
path=5, topic=4, source=4 and body=1, once per clause/field. Equal (tier, score)
results compare a one-based ordinal within exact (version_id, page_path) groups,
computed in the existing tuple order over eligible fully matched one-hit-per-unit
results before cursor/LIMIT, resetting per strength block. Unchanged keys follow:
project, document, sequence descending, kind, binary page_path, region_id, source_id.
Ordering revision 2 invalidates pre-A1 cursor bindings; the strict decoder rejects
missing, zero and negative ordinals.
Candidate discovery and snapshot streams examine at most 64 physical rows per
transaction, including misses, and yield after the first completed row at an
8 ms row-iteration budget. These are work budgets, not author input limits or a hard
wall-clock promise for an individual SQLite operation. SQL preparation and
nomination have the independent 64-row work bound; their time is recorded
separately from each iterator's elapsed budget. Snapshot versions, page
and file inventory, unit facts and metadata chunks are paged separately; counts,
validation projections, encoding and hashing run outside the store lock. Selected Store-owned visibility generations bracket the complete snapshot.
Visible changes between its pages require a restart; hidden publications, staged
pages and quarantined unit/chunk/anchor cleanup do not. Physical connection
replacement preserves those generations. Each candidate slice checks current authority
generations and applies the captured eligibility relation; full authentication
runs at the start and end, and a changed authority generation requires the
ordinary full check. Authentication, permission and explicit-target failures
retain their normal error classes. Start/end selected visible-state bindings
must match. A visible change restarts once; a second change returns retryable
503 query_timeout rather than mixed results. Hidden-only changes between
complete snapshots preserve the selected binding. The 30-second request
deadline starts before the first authentication, store-lock waits observe
cancellation, and post-processing checks cancellation before successful return.
Empty queries return current corpus coverage without matching. `kind` narrows
hits rather than coverage. Coverage reasons count distinct selected versions and
never expose job errors or private diagnostics.

Search cursors bind the normalized parsed clauses, filters/page size, principal,
library/runtime/auth/stream identity and selected visible version/index/unit
projection. In all-version mode they exclude mutable document revision/title/
latest and hidden publications. Visible changes return 400 cursor_mismatch;
normal restart with unchanged selected state preserves continuation. Search GET
never enqueues work, reads configured sources or invokes AI. Unsupported methods
retain ordinary protected route handling. No maintenance/retry route is added.


## Implemented pinned-reference reads (TASK-004-03 M3)

The product router selects `GET/HEAD /api/v1/versions/{source_version}/references`
and its `/resolve` child before the preserved future-route catalogue. List accepts
only `cursor` and `limit` (default 50, range 1–200), ordered by the binary immutable
metadata reference ID. Data is exactly `{items,next_cursor,materialization:{state,reason}}`.
Materialization is `pending/materialization_pending`, `ready/null` or
`failed/materialization_failed`. Ready describes source declaration completeness,
not target resolution. Single resolution requires `reference_id`, decoded once
as a query value; optional `page_path` and `region_id` describe the source context.
A region requires its page. No supplied target or latest-version switch is accepted.

Authenticate first, then apply `source.Check` to the referring version and target.
Current intersected `version.read` and exact project/version anchors suffice;
`source.read` is not required. Active and archived targets are eligible. Unknown,
mismatched, denied and trash targets give an unavailable list row, with null
label/target/edge/route, or a generic 404 with empty details for single resolution.
D4 historical gone requires an existing consistent structural edge, a retained
purged document, source eligibility, and current target authority (owner or exact
project/version anchors with `version.read`). List returns a minimal tombstoned
target; single returns 410 `TARGET_GONE` with only `document_id` and `version_id`
in details. No prior read witness is required; no purged bytes/title is inspected.

Read-only projections never create edges, enqueue work or update reference/job/
checkpoint/revision/outbox state. Eligible but incomplete structural work returns
200 `unresolved` with `resolution_pending`; missing/ambiguous/pending/drifting
anchors keep their specific safe reason. A bound click first proves the static
marked source context in verified bytes outside the writer transaction. Reference
placement shares the search extractor's HTML element scope/implied-end grammar;
valid omitted end tags stay valid, while links in later paragraph/list/table
siblings fail `source_context_mismatch` before any target projection. Detached
work rejoins current authority and the same immutable inventory/anchor snapshots
before output. Target lifecycle is checked before target anchor diagnostics.

Cursors bind library/runtime, current principal/scope, source manifest/reference
revision/materialization readiness revision, limit and last binary ID. Target
existence, indexes, edges and outbox heads are excluded. A target-only update may
change a row's live resolution, never its membership or cursor bytes. Enumeration
uses at most 64 rows per transaction and yields after 8 ms of cooperative work.
The 30-second request deadline starts before outer authentication. The resolver's
own store operations and lock waits observe cancellation, and successful output
checks the context again. The existing foundation reader's pin release after a
source-context read is the exception: `foundation.Store.Read` uses
`context.Background()` for that release, which is not cancellable, so a cancelled
or expired request returns once the store gate frees.

Every HEAD path is bodyless, including errors, with the GET status and headers.
400 `INVALID_REQUEST` details contain the offending `pointer` and safe `reason`;
this covers malformed UUID/query, duplicate/unknown/empty parameters, absent ID,
region without page, invalid page size and cursor mismatch. Authentication uses
existing 401 mappings; missing `version.read` is 403. Storage/deadline failures
are retryable 503 `SERVICE_RECOVERING`, with `Retry-After: 2` and
`details.reason=query_timeout` for deadline/cancellation. M4 delivers both named
reference operations through HTTP, the native transport/facade and the shared
Reader, and advertises `features.references=true`. The clients still require
explicit true: absent/false installs no reference callback or interception and
performs no resolver call. Ordinary href fallback remains usable. The
[pinned-reference record](../testing/pinned-references.md) distinguishes actual
browser/native proof from test-owned capability and error projections.

## Backlinks and deterministic index recovery (TASK-004-04)

These additive provisional operations reuse schema revision 9. `/related` remains
catalogued as 503 FEATURE_NOT_READY; no related-operation client or AI producer is enabled.
`capabilities.features.backlinks=true` advertises the complete shared Links delivery.

`GET/HEAD /api/v1/versions/{id}/backlinks` accepts only `page_path`, `region_id`,
`cursor`, `limit` (default 50, 1–200). Region requires page. Paths/IDs are decoded
once; the selected page is resolved through the existing exact-first path rules.
Omitted page selects the exact version; page selects that target page including
its regions; page+region selects the exact page-local region. Whole-version edges
are never attributed to every page. Data is the closed `backlink_page` registry
shape: `{scope,items,next_cursor,counts:{edge_count,referring_document_count}}`.
Items contain edge/reference IDs, exact source/target document/version/page/region,
nullable authored relation/label and a relative Reader URL to the referring anchor.
Counts are decimal strings over all matching currently validated visible edges;
referring documents are distinct across their versions. A free-text authored
relation is not proof of a code dependency or an AI recommendation.

Read-time two-endpoint source.Check, current intersected scopes/permissions,
lifecycle and live anchor/hash validation precede rows, labels, counts and cursor
binding. Active/archived are eligible; unknown, denied, trash and purged incoming
endpoints contribute nothing. A direct backlink request for a hidden/trash/purged
selected version is 404. An authorized referring document still uses the existing
D4 minimal historical tombstone/410 rule; no purged title/body or latest target is
substituted. Optional unresolved declarations remain source-context information,
never validated backlinks.

Incoming iteration uses the existing target index's NULL-first page/region,
source-version/local-reference order, at most 64 raw rows per store turn before
projection. Document deduplication uses a request-local set of admitted IDs.
Work scales with that selected incoming scope; outgoing reference counts scan only
the selected source version. Memory scales with admitted distinct documents plus
the finite slice/result page. Hidden raw positions never enter a public cursor.
Backlink cursors bind current principal/grant/scope, library/runtime, selected
manifest/filter/limit and visible projection/count state. Visible changes require
a fresh first page; denied-only mutations cannot invalidate the binding. Reads
recheck detached snapshots and perform no indexing or durable writes.

`GET/HEAD .../references` adds live decimal
`counts:{edge_count,referenced_document_count}` for resolved eligible canonical
outgoing edges/distinct target documents across target versions. Its declaration
membership, order and source-only cursor binding are unchanged. Live counts may
change between requests independently of that declaration cursor.

Input/cursor errors are 400 INVALID_REQUEST with safe pointer/reason, authentication
uses the existing 401/403 registry, and hidden identities are non-disclosing 404.
Every HEAD, including errors, is bodyless with GET status/headers. Storage/deadline
errors are retryable 503 SERVICE_RECOVERING with Retry-After: 2 and safe
query_timeout for deadline/cancellation. The read deadline begins before authentication.

Owner-only `GET/HEAD /versions/{id}/indexes/validate?kind=search|references`
returns `{version_id,kind,state,counts:{checked,missing,unexpected,mismatched},reasons}`.
Counts are decimal structural check observations, not semantic coverage or global
library totals. A completed 200 can be consistent, inconsistent or incomplete.
Reference validation checks exact migration-9 reverse-index DDL first, manifest
versus declarations, expected structural resolution, and canonical NOT INDEXED
versus forced covering-index tuples with bounded independent traversals. Safe
missing/changed-definition reasons replace raw SQLite diagnostics. Search validation
checks current index ownership/revision/readiness and compares immutable inventory
with required units, deterministic metadata/body chunk ordinals and static anchors.
Traversal uses selected-version/unit prefixes, with at most 64 raw rows per turn;
missing required units/chunks/anchors are inconsistent even if completion markers
remain. Empty extraction legitimately requires no body chunks. Pending admitted
anchor prerequisites are incomplete with `anchor_prerequisite_pending`; completed
missing/ambiguous anchors remain legitimate structural observations. Reverse
covering tuples are compared with a canonical `NOT INDEXED` rowid point lookup
after both physical and canonical endpoint eligibility checks; an admitted
mismatch is retryable SERVICE_RECOVERING on public reads and `mismatched` in owner
validation. Returned references and live counts are rejoined after counting;
changes restart within the deadline without changing source-only cursors. It does not rerun ranking,
certify arbitrary FTS posting bytes, read Git or establish semantic correctness.

Owner-only K `POST /versions/{id}/indexes/rebuild`, body
`{kind:"search"|"references"|"all"}`, requires Idempotency-Key and returns durable
202 `{version_id,kind,job_ids,operation_id}`. Unknown/duplicate body members are
invalid. It rejects affected nonterminal work with 409 OPERATION_CONFLICT. In one
current-owner receipt transaction it replaces terminal current-revision derived_work
slots with new queued derived_index jobs, retaining historical jobs/results/events,
object_pins, intact declarations and canonical/D4 edges. Same-key replay returns the
same job IDs; a different body conflicts. Search/all queues search before references;
reference-only replays declarations/outgoing/incoming without destructive cleanup.

Physical reverse repair is only REINDEX main.authored_edges_target under the exact
intact DDL, with its private checkpoint committed atomically. This explicit owner
maintenance step is the sole full-index store-gate exception. Durable owner cancel
is honored at pre/post-step boundaries; an arriving cancel waits for the gate and
cannot interrupt running SQL or become durable before its transaction commits.
Daemon-context cancellation rolls back uncommitted SQL/checkpoint changes; restart
fences the old attempt and resumes its last committed checkpoint. No resume route,
new migration, offline repair command, DROP/CREATE or sqlite_master edit is exposed.

Online recovery covers reconstructible failed/partial/stale derived rows and reverse
content divergence under an intact definition while the library can open. Missing
or altered DDL remains strictly startup-refused and rebuild-refused. There is no
supported repair for that startup-blocking damage before EPIC-005's verified restore;
preserve the library and do not bypass validation or claim an existing snapshot is
a general restore guarantee. Conflicting authoritative hashes/identities or lost
historical edge evidence are not repaired by inventing provenance.


## Implemented explicit Review (TASK-005-01)

Review GET/HEAD, PUT and cursor history use the closed
[Review registry](schema-registry.md#explicit-version-review-additions-task-005-01)
shapes. GET returns the exact absent/default or existing resource; PUT returns 200
with the confirmed view and operation_id, and an individual ETag when existing.
Both use the ordinary data/request_id envelope and no-store owner authority. The
shared receipt order and 412/428/409 mappings above apply, including no-op writes.
Workflow credentials cannot read/write personal Review. Authorized trash/purged new
writes report INVALID_TRANSITION with lifecycle; current hidden targets/receipt
reads remain nondisclosing. No renderer message is a Review mutation.

Document list/detail add latest review_state/reviewed_at, last_reviewed_version_id,
updated_since_review and continue_review_version_id, null for scoped readers.
Owner list filters review=reviewing|updated_since_review apply before cursor paging.
These are additive provisional selections under API v1, advertised by features.review;
Revisit, notes and real lifecycle mutations remain with their owning Tasks.

## Anchored notes and Revisit (TASK-005-02)

The [selected additions](schema-registry.md#anchored-notes-and-revisit-additions-task-005-02)
are additive provisional contracts, implemented behind features.annotations/revisit.
Owner-only GET/HEAD annotation list/one and Revisit reads, POST annotation create,
PATCH edit/explicit reattach, DELETE soft deletion and Revisit PUT follow those closed
shapes. New owner-only read routes are:

| Route | Result |
| --- | --- |
| GET/HEAD /annotations/{id}/history | Cursor revision views, including permitted original anchors/content and explicit reattachment/deletion |
| GET/HEAD /annotations/{id}/body?revision=N | Exact referenced Markdown bytes of that saved revision |
| GET/HEAD /annotations/{id}/context?revision=N | Exact adopted context bytes, selected from that current/history revision's context_ref |

Stream reads carry Content-Type, Content-Length and the immutable object's strong ETag,
with attachment disposition and a restrictive document policy. Neither the content ETag
nor context_ref authorizes a note edit. Current owner/document/history authorization
is checked before and throughout delivery; pins retain the selected object. No live
renderer or originating session is needed for saved context recovery. A missing context
or revision is 404 and never falls back to a different revision. Annotation history
cursors bind the note, owner and runtime generation; list cursors bind the exact version.

Create returns 201, edit/reattach/delete and Revisit PUT return 200, with operation_id
and applicable individual ETag. Every mutation is K; malformed/missing/stale controls
remain 400/428/412 and replay uses the saved key/conditions before new-work CAS. Revisit
GET exposes its own individual ETag or explicit absence. GET documents accepts the
additional owner-only revisit=true|false filter, including in combination with review.

## Document lifecycle (TASK-005-03)

Additive provisional v1 implementation: `features.lifecycle` advertises availability;
all lifecycle administration requires a current owner. Ordinary document, version,
personal-record and asset reads continue to hide trash. Workflow credentials cannot
create/read/commit plans or list Trash. No generated-frame message is a management action.

- POST `/documents/{id}/lifecycle-plans`: closed `{operation,expected_revision}`;
  operations archive/trash/restore use the document revision. Optional Idempotency-Key
  uses preview receipt semantics; a keyless request creates only the returned plan.
  Returns 201 `lifecycle_plan_page`.
- GET `/lifecycle-plans/{id}?cursor=&limit=` returns 200 `lifecycle_plan_page`.
  The saved item inventory is immutable. Every page/replay/operation response rechecks
  incoming-source eligibility and recomputes authorized counts; newly hidden source
  identities/details never leave via nested items. New references require a new plan.
- POST `/lifecycle-plans/{id}/commit`: closed
  `{plan_id,expected_revision,confirmed:true}`, with matching body/path identity.
  Returns 200 `lifecycle_result`. Plan ID is the natural commit/operation identity;
  an optional key aliases the same definitive outcome without overwriting another receipt.
- GET `/trash?project_id=&cursor=&limit=` returns 200 `trash_page`: owner metadata only,
  with deletion time, previous lifecycle and nullable informational purge eligibility.
  This does not enable purge. GET/HEAD do not apply domain effects.

Plans last 15 minutes. Strict closed-body/type/confirmation validation precedes
receipt lookup. Missing, false, null or non-boolean confirmation is always 400
INVALID_REQUEST, including keyless/keyed committed replays. Missing expected_revision
is 428 PRECONDITION_REQUIRED. For valid requests: authenticate/current authorization,
receipt fingerprint/replay, then new-work revision/freshness/transition checks.
A changed valid expected_revision on an already committed plan is 409 OPERATION_CONFLICT.
An identical committed replay after expiry returns its original result (200 for preserving actions; 202 for purge). First
commit of an expired plan is 409 STALE_PLAN; new stale document revision is 412
PRECONDITION_FAILED; changed config/permissions/impact is STALE_PLAN. Invalid transitions
return 409 INVALID_TRANSITION with authorized details.lifecycle. TASK-005-04 implements purge as described below. Unknown/unauthorized identities remain nondisclosing.

For archive/trash/restore, freshness binds document revision/versions, config and permission generations, explicit
Notes/history/bindings, Review/history, Revisit and eligible incoming references.
Automatic reading/page positions and reader preferences are as-of-plan information:
values/revisions/new rows do not invalidate a plan and all current rows remain preserved.
Archive/Trash never changes Review or removes personal data/object ownership. Restore
returns the exact same identities to prior active/archived state. Old accepted jobs and
renderer sessions cannot regain application/delivery authority after trash→restore.
The safe lifecycle result remains owner-reconcilable while trash; ordinary saved personal
responses remain masked. No generic exception exposes hidden personal bodies.

## Guarded manual purge (TASK-005-04)

Additive provisional v1: the existing lifecycle plan endpoints now implement
`operation:purge` for trash only. Their owner, exact confirmation, natural plan ID,
optional alias, current-authority and replay/error precedence remain unchanged.
Purge alone returns a completed **202** acceptance receipt with the existing
lifecycle result plus `job_id` and `job_url`. This response never changes to a
completion receipt. The atomic decision makes restore and cancellation impossible;
restore-first instead stales the purge plan without any deletion.

Purge plans include the registry's real `purge_backup` projection: not_created, verified or unavailable, with separate attempt and trial observations. Independent copies outside the local ledger are not inferred. TASK-005-05 supplies this status.
The owner need not create a new backup before confirming. The impact separates
versions, notes/history, Review history, distinct referring documents and edges.
Unlike preserving lifecycle actions, purge freshness includes current reader rows.

`features.purge` gates the action independently of lifecycle. Ordinary owner job
GET/list and existing CLI jobs show reveal only safe purge progress, including
paused reason, retry time, remaining objects and metadata-removal status. No new
resume route is implemented. Current/scoped data reads stay hidden; incoming
historical references retain the D4 minimal IDs/410 result. A purged version ID is
permanently reserved at import acceptance and final publication.

## Current local-copy and backup status (TASK-005-05)

GET /api/v1/status now reads real backup status and the purge impact projects the same
source. It distinguishes no completed set, prior complete plus failed attempt,
inaccessible destination and actual isolated trial. It does not add a backup prerequisite.
The earlier TASK-005-04 placeholder is superseded by the registry's widened purge_backup.

POST /local/v1/authoring is the [trusted profile-local authoring interface](local-authoring.md), not a product/browser/remote endpoint. Its named launcher-only absolute-path response exception is excluded from generic operation receipts, jobs/events and generated-page access. Current owner and exact protected serving-profile/instance proofs remain required.

POST /local/v1/copy-requests is protected loopback control, not a product/browser API.
Profile discovery proof precedes submission; domain-separated HMAC binds nonce, exact
body, bearer digest, operation ID, profile/library and daemon instance. The body carries
runtime_generation. A current owner session is checked before receipt replay and commit.
Wrong Host, Origin, forwarding headers, peer, profile, instance, proof and non-owner
credentials are rejected. Client proxying and redirects are disabled. Responses bind
nonce/status/body. The closed actions and semantic conditions are in the registry;
there is no /api/v1 counterpart or browser/native host-path submission method.

## Implemented managed source capture transport (TASK-006-02)

These additive authenticated operations use only configured logical source IDs
and clean relative selected paths. They add no server-filesystem browsing API,
provider call or generation/question admission endpoint.

| Method and route | Implemented behavior |
| --- | --- |
| POST /projects/{project_id}/source-captures | Strict CaptureRequest JSON and Idempotency-Key. Reserve receipt/selection, capture outside writer, recheck current authority, then atomically publish the complete target/read set or retain an incomplete selection. 201 carries the capture projection, whose complete flag and nullable target distinguish partial capture. Policy/config failure returns its retained typed error response. |
| GET/HEAD /source-captures/{capture_id} | Current-authorized metadata and first read page; optional cursor enumerates reads. No source/Git/AI work. |
| GET/HEAD /source-captures/{capture_id}/reads | The same capture/read projection and cursor semantics. |
| GET/HEAD /source-captures/{capture_id}/diff?other={capture_id} | Persisted exact-byte/availability comparison with optional cursor bound to that pair. No source or AI read. |
| GET/HEAD /source-reads/{read_id} | Explicit verified retained read or exact reference-only source reread. Current source/session/version authority precedes delivery and each consumer read. Inert octet-stream attachment with nosniff, exact digest ETag and private no-store. HEAD performs the same verification without delivering bytes. |

Capture mode/default/intent, selected-path shape and pagination are in the
[registry](schema-registry.md#additive-managed-capture-dtos-task-006-02). A scoped
principal requires version.read and source.read for its exact project/version,
and can inspect only its own captures. The owner may inspect permitted project
history, while byte reads still obey current source policy and target lifecycle.
Replay through both POST and operation receipts reapplies current visibility.
Partial/missing source is never represented as a successful empty target set.
Canonical 409 SOURCE_UNAVAILABLE covers missing or changed exact source, and
503 CONTENT_INTEGRITY_ERROR withholds corrupt stored bytes. Ordinary authority
errors remain actual read failures; capture/history alone never promises current byte access.
No raw source, provider credentials or host root paths enter diagnostic output.

Capture operation failures preserve the existing authority error code/status
(including 401 SESSION_REVOKED), 412 configuration fencing, and a settled
nonretryable receipt. Detached stage/deadline/interruption failures use 503
SERVICE_RECOVERING; storage exhaustion uses 503 RESOURCE_EXHAUSTED. Exclusive
restart settles interrupted unpublished capture as interrupted_before_commit,
retaining its original selection and receipt. These failures cannot be retried
automatically under the original operation ID. Metadata view and both diff sides
use the registry's same current-availability projection without reading bytes.

## Provider transport status (TASK-006-03)

GET/HEAD /api/v1/providers returns the owner-only credential-free
[provider status list](schema-registry.md#provider-status-list-and-identifier-scheme-task-012-01)
(`data.items`, updated in `TASK-012-01` for Gul-native multi-provider
consumption without new Haeryong web or Companion screens).
The service authenticates before native preflight and rechecks the current
owner session before response. It reads native account/effective mode/catalog/
allowance without inference, source disclosure, login/logout or configuration
changes. HEAD returns the same status/headers without a body. Existing Reader,
file and personal Review routes do not depend on provider availability.

/api/v1/status distinguishes installed transport from as-yet unobserved native
availability and points to /providers. Task03 did not implement generation or
question admission. Task04 now separately exposes generation_available through
its wired factory; Task05 separately composes question_available. Transport support alone
does not establish actual availability or grant an unimplemented paid action.

## Generation and drafts implementation (TASK-006-04)

POST /generations accepts the closed JSON object
`{project_id,document_id,base_version_id?,intent,prompt?|body_ref?,title?,provider_id?,model?,effort?,source_selection,explanation_references?,finding_id?,expected_finding_revision?}`.
`document_id` is required and explicitly nullable. A non-null document requires
its captured existing published base; a new document cannot name another base.
`intent` is exactly `publish` or `draft`. Exactly one prompt selector is required;
blank/non-UTF-8 body input is invalid. `source_selection` uses the existing
capture selection/mode/intent/provider shape with no `version_id` override.
An empty selection is supported and never establishes source verification.
Unknown, duplicate and invalid-null fields fail before admission.

Large text is automatically staged with purpose=body, input_mode=object and
`target={operation_id,action:generation,project_id,document_id}` under distinct
preparation keys. `body_ref={object_id,bytes_sha256,byte_size,media_type:text/plain}`
names sealed exact UTF-8 bytes. Inline and body_ref normalize by actual content
identity, not handle. Receipt-first replay uses the original key/body before
fresh preparation; current authority is still checked. Accepted work retains its
captured principal/binding/current epoch and project/source restrictions; ordinary
bearer expiry after acceptance is not inferred revocation. Invalid workflow
authentication never falls back to an owner credential.

A locally issued workflow credential privately captures its selected mutation
project independently of prior-explanation read projects in the public scope.
Fresh generation, generation-body staging, result/import-metadata staging,
source capture and import admission require both that captured project and the
current remembered project selection. Changing selections without revoking an
older credential cannot expand its output authority. Missing captured facts
refuse fresh effects; they are not guessed from the current selection or a
union of read projects. Exact prior-version reads and draft-specific anchors
keep their own scope rules. Existing receipts retain fingerprint/current-scope
checks, and accepted work retains its captured authority and current
principal/epoch/project restrictions. A remembered document remains a default,
not an additional immutable credential target.

The creation response is 202 with
`{operation_id,job_id,draft_id,intent,job_url}`. It means durable admission, not
publication or completed AI work. The existing operation/job routes own status,
unknown effects, cancellation and explicit resume decisions. features.generation
is set only by the wired production factory; it is not provider entitlement or
quota availability. Task05 composes features.questions separately.

GET /drafts supports optional project_id/scan_job_id/cursor; GET /drafts/{id}/history supports
cursor. Lists are `{items,next_cursor}` with cursors bound to library, runtime,
principal/current scope, current visible-project permission generations, filter
and resource. Individual drafts expose the registry projection and strong ETag;
GET/HEAD share the representation media type. Missing required If-Match is 428;
malformed/weak/multiple/wildcard validators are 400, while an exact stale
individual validator is 412. Reject/replace/publish retain their existing exact
upload-purpose/target, current authority and lifecycle rules. A ready candidate
replacement fences its old linked generation: continuing that job cannot publish
the old prepared candidate or label the replacement published. History retains
prior candidate inventories. Publication is atomic with its receipt and outbox.

Closed shared native operations are generationStart, draftList, draftGet,
draftHistory, draftPatch, draftPublish, draftRetry, draftFiles, draftFile,
draftRenderSessionCreate, draftRenderSessionRenew, draftRenderSessionClose and
jobResume. Their operation-specific
payloads contain no arbitrary URL/method. Unknown/duplicate/malformed fields do
not reach HTTP. Owner-only resume retains the existing job ETag, exact expected
attempt generation and original operation key; no new resume authority is given
to a generation workflow bearer.


### Finding-bound draft generation and retry (TASK-008-06)

The optional finding_id and positive expected_finding_revision must occur
together. Their presence requires current owner authority before finding lookup,
revision disclosure or replay, intent=draft and an explicitly supplied
base_version_id. A new_version_proposal keeps its origin project/document/version
as destination and base; a new_document_proposal keeps the origin project with
explicit document_id:null and base_version_id:null. Create requires an applicable
proposed content finding, or a content finding blocked solely by automatic
admission refusal (generation_admission_refused or generation_unavailable).
The latter retains its refusal reason and current revision until explicit owner
admission succeeds; all current dependency, owner-material and source/base guards
still apply. Other blocked or historical findings require the appropriate new
assessment/decision, not a force option. Ordinary unbound generation keeps
its existing workflow scope and publish/draft behavior.

Explicit owner Create and Retry use ordinary generation accounting and current
source/provider/output authority. Automatic content_generation disabled/propose/
draft controls automatic nomination/dispatch; it does not prohibit an otherwise
authorized explicit owner request or charge it to a completed scan's clock.
Automatic work uses captured/current policy and allowance without owner-token
fallback. Admission creates a preparing draft, generation job and immutable link;
the finding's applied_ref identifies root admission, not readiness, publication
or personal Review.

Separate draft publication revalidates the retained finding, origin/prior version
visibility, dependency permission generations and exact owner decision/material
during metadata preparation and in the final publication writer. A ready automatic
child can publish after its parent scan and generation job have completed; it
neither restarts those jobs nor reuses an automatic run clock. Current publication
authority, captured base, candidate CAS and immutable history remain required.
For finding-linked ready drafts, publication additionally retains the original
generation authorization epoch and every project permission revision captured by
that generation job, alongside the current publisher grant. A change to that
epoch or any captured project permission revision refuses with ordinary 403;
the existing draft and history remain intact. Authority is never silently rebound
and the old generation is not repeated. Explicitly Reject, then request a NEW
linked Retry only when all current guards permit it.

POST /drafts/{id}/retry accepts the full closed generation request above,
including prompt or body_ref, source selection, the current finding pair and
explicit original destination/base. It requires Idempotency-Key and the strong
If-Match of a failed/rejected linked predecessor. A successful 202 names NEW
job/draft IDs and preserves the root and predecessor lineage, original history
and root finding applied_ref. It neither resets the predecessor nor resumes its
rejected/cancelled job. Each predecessor admits at most one successor. A new-key
attempt after that returns409 INVALID_TRANSITION with
reason=draft_retry_successor_exists. Exact same-key receipt replay precedes old
precondition reevaluation; changed intent under that key conflicts. A moved base
returns409 VERSION_CONFLICT without rebasing. Missing/malformed/stale draft
validators retain the existing 428/400/412 rules.

Preparing describes candidate completeness independently from the linked job.
A cancelled or terminal job may retain a preparing draft and saved result; it is
not relabelled failed. The explicit normal route for new linked work is Reject
preparing/ready with its current validator, then Retry the rejected predecessor
with the full request and original base. Conditional failed-state Retry remains
valid when that state exists; job recovery and retained result history keep their
existing semantics.

Clients retain the exact request, key, predecessor validator and original runtime
in the existing generation journal before dispatch. Lost acknowledgement first
reads GET /operations/{id}, then refreshes current job/draft state. Refresh or
reconnect never automatically sends a new Create/Retry. A missing receipt across
a changed/unknown runtime permits no resend. Same-runtime recovery may reuse only
the exact saved request after an explicit recovery action. Confirmed refusal is
retained before explicit acknowledgement permits a new action; uncertainty keeps
the original request. Authority changes clear protected late results.

### Sealed draft files and isolated preview (TASK-008-06)

GET/HEAD /drafts/{id}/files requires positive revision and optional cursor;
/drafts/{id}/file requires revision and path. No other query controls are allowed.
Files returns {items,next_cursor,etag} with the registry's DraftFile entries;
continue through next_cursor:null. Both routes require owner or existing exact-
draft draft.write/draft.publish read authority for the current ready sealed
candidate, including matching project/draft, current lifecycle, origin-version
and permission dependencies. version.read or possession of an ID alone grants
no candidate access. No new grant or action is issued. Historical inventories do not grant byte delivery.
File delivery uses no-store attachment bytes, digest/ETag and existing range
semantics, with authority checked throughout streaming. It never executes HTML
on the management origin; native saving uses the scoped explicit destination.

POST /drafts/{id}/render-sessions carries {page_path}, Idempotency-Key and the
current strong draft If-Match. Its 201 response extends RenderSessionView with
draft_id, revision and page_path. The returned version_id is an opaque candidate
channel identity, NEVER a published Reader locator; the loader's document identity
is draft_id. Opening a preview creates no published version or public reserved
new-document identity. Relative pages/assets use the same isolated candidate.
Renew uses POST /drafts/{id}/render-sessions/{session}/renew with an empty control;
close uses DELETE /drafts/{id}/render-sessions/{session} with an empty control and
returns204. Published Reader sessions retain their existing POST-close route.

List, stream and renew recheck exact candidate/current authority. Existing
sessions and file streams also retain monotonic Trash generations for their
output and origin/prior document dependencies. Trash then Restore with no
intervening protected request keeps the old delivery invalid; fresh current
authorization may open a new delivery. Replacement, rejection, publication or
authority loss invalidates old delivery. Close never
reassigns a permanent candidate origin to another candidate. Renderer exhaustion
or unavailable ingress returns FEATURE_NOT_READY with the existing renderer
reason, without an unsafe fallback. Already delivered bytes cannot be recalled;
confirmed204, late404, unconfirmed close and lease expiry remain distinct facts.

### Generation caller recovery and source chooser

The shared generation/draft clients journal the original runtime generation
before dispatch. A job-resume subrequest captures its own runtime, exact decision,
expected generation, key and job ETag before POST; it does not inherit the parent
generation's runtime. Pending resume recovery first GETs its original receipt.
Current-authority receipt lookup remains available after a runtime change;
receipt 404 permits no POST/PATCH when that subrequest's original runtime is
different or absent. Same-runtime recovery reuses its exact saved key/body and
validator. Completed receipt recovery followed by a current job read sends no
new mutation. Pending/refused resume remains visible when the job is no longer
paused.

Draft PRECONDITION_FAILED 412 or VERSION_CONFLICT 409, job-resume
PRECONDITION_FAILED 412 or INVALID_TRANSITION 409, and confirmed failed receipts
permit explicit acknowledgement/new action. The old request is retained as
history before only its exact active slot is released under the journal lock.
Operation-identity conflicts and network/lookup uncertainty retain the original
request. A newer journal slot cannot be cleared by an older callback. Replacing
a ready result retains its original base; changing base requires explicit new
linked generation/draft work, never automatic rebasing.

`GET/HEAD /projects/{id}/source-reads` requires a single nonempty source_id and
optional cursor, with no other query fields. It projects the existing completed
managed capture inventory as `{items,next_cursor}` using the existing read DTO
plus its original capture timestamp `captured_at`, under current capture/source
authority. The timestamp is copied from that capture, not invented at listing. It does not read source/object bytes or
create observed_input. Pages contain at most 64 records; the opaque continuation
is bound to current library/runtime/auth/principal/scope/project/configuration
and source selection. GET/HEAD share the representation media type; HEAD has no
body. The closed native operation is retainedSourceReads with only
`{project_id,source_id,cursor?}`. Unknown/duplicate payload fields do not reach
HTTP. Its selection feeds the already defined exact pinned files read_id
contract rather than changing capture or generation authority.

The owner-authenticated local workflow-grant route carries complete source and
prior-context selections, unlike the bounded pairing/session control DTOs. It
authenticates the owner before complete-body processing and verifies the exact
nonce/request/body proof; complete responses retain their nonce/status/body
proof. It imposes no total selection-length limit. Pairing/session control
limits remain unchanged. Logical-body tamper, changed-body/same-key replay, scoped-current
authority and private verifier/credential rules remain in force.

## Saved question routes (TASK-006-05)

The composed production factory enables features.questions and status provider
question_available independently of native account readiness. Bare query and
configuration services leave support false. An unobserved account remains
`available:null,reason:status_not_observed`; these feature flags never probe or
permit a request by themselves.

All routes below require the current owner and exact visible version. POST
requires the standard Idempotency-Key and the registry's closed captured request.
GET/HEAD are reads and cannot capture source, invoke a provider or change Review.

| Route | Meaning |
| --- | --- |
| POST /versions/{id}/questions | Atomically record the captured question and existing provider job; 202 is admission, not an answer |
| GET/HEAD /versions/{id}/questions?cursor=... | Cursor-enumerate saved owner/version question summaries |
| GET/HEAD /questions/{id} | Exact saved scope, current job and first answer page |
| GET/HEAD /questions/{id}/answers?cursor=... | Enumerate every immutable final/partial/error answer |
| GET/HEAD /answers/{id} | One producing-attempt answer and current citation availability |
| GET/HEAD /questions/{id}/text | Stream complete retained UTF-8 question text |
| GET/HEAD /questions/{id}/context | Stream the complete adopted display snapshot with its original media type |
| GET/HEAD /answers/{id}/body | Stream complete retained UTF-8 answer text |
| GET/HEAD /answers/{id}/citations/{index}/source | Explicitly inspect the accepted exact retained citation bytes; zero-based canonical decimal index |

List cursors bind library/runtime/current owner epoch/version/resource and
project permission revision; session clock touches do not invalidate them.
Unknown query keys and empty cursor values are invalid. Saved stream responses
carry no-store, nosniff, Content-Length and the exact SHA-256 ETag. Authorization
and object integrity are checked incrementally; a late denial aborts the stream
rather than completing a prefix. Descriptor byte_size uses decimal strings.
The text, display context and answer are separately streamed, not silently
truncated into a small control response.

Mode resolves once as explicit request choice, otherwise immutable historical
version intent (pinned), otherwise remembered project default, initially pinned.
Default targets come only from exact declared evidence and unambiguous approved
mappings. Missing source yields an explicit limitation/unavailable path; it is
not an empty verified target set. Later defaults/navigation cannot retarget an
accepted question or change its saved selected rows. Explanation-only discussion
remains visibly distinct from checked project-source claims.

The current owner can inspect a saved answer after ordinary restart or protected
restore without its old renderer/session. Source citation availability is checked
as a current owner read, not under the old execution epoch or AI disclosure list.
Provider dispatch/continue retain their stricter current epoch/disclosure guards.
The question/answer routes never accept broader source collection from returned
citation IDs. See [saved questions](../testing/saved-questions.md) for verification
scope and the separately required rendered/real-provider evidence.


Question citation source reads bind the current owner, saved answer/version,
accepted producing-attempt read or exact posthoc ancestry, and citation digest.
They reuse the retained source reader and complete object-integrity checks.
Only `selected_snapshot` bytes are available; `reference_only` does not trigger
filesystem/Git rereading or new collection. Missing/unretained bytes return
unavailable, while current source denial refuses access. The stream is inert
`application/octet-stream` with attachment/nosniff/no-store, Content-Length and
`"sha256-<digest>"` ETag. HEAD rechecks the same answer/source authority without
returning bytes. It also guards every native pull before prefetched delivery.
Posthoc citations preserve their null producing read_id/input_origin and never
become original-input observations merely because the owner inspected bytes.

A new-operation source-policy refusal atomically commits a terminal failed
operation receipt, with no Question, job, context adoption or source capture.
Its original_status is 403 and result_metadata retains the normal error object
with code FORBIDDEN, message Forbidden, retryable false and details
`{question_admission:"refused_before_admission",operation_id,runtime_generation,principal_id}`.
POST and early replay project that committed response through the existing typed
error envelope. Existing accepted/pending keys cannot become this refusal.
The stable failed key fences even an earlier same-key server request still
preparing outside the admission writer; restoring source disclosure cannot
reopen that key or permit its delayed admission.

The shared client requires the original key lock, current owner/original runtime
and the matching authoritative terminal failed403 receipt before explicit
acknowledgement. A matching failure observation conservatively persists the
original dispatch phase before readback, so a failed readback cannot un-fence a
retained preparation prefix. Lost refusal replies recover the original receipt
before preparing bytes or sending another POST. Acknowledgement rechecks the
terminal proof and preserves the immutable original request/key/history; only a
subsequent explicit new intent gets a new key. Receipt404 is never proof that an
in-flight request drained. Generic status/visibility failures, transport
uncertainty, pending/conflict and changed-runtime cases remain fenced.

## Private browser renderer delivery (TASK-007-01)

*Scope note (2026-12-16):* This section describes **legacy multi-port delivery**
(`private_renderer_origin` / `private_https_renderer_origin` with form-POST
handoff, narrow delivery cookie, and unmapped-HTTPS `503 FEATURE_NOT_READY`
`renderer_remote_ingress`), superseded for new single-port local and Tailscale
delivery by
[Single-port delivery, outermost request IDs, and field-level diagnostics (TASK-017-01)](#single-port-delivery-outermost-request-ids-and-field-level-diagnostics-task-017-01).

A supported exact HTTPS mapping adds bootstrap delivery
`private_renderer_origin` and construction `private_https_renderer_origin`, with
the same Open/renew/close response shape.
The configured external origin is the trusted parent; its renderer origin and
loopback listener are separate from the sticky local binding. Capability reads
are nonconstructing and advertise support only when mappings support the current
request context. An unmapped version retains attachment/bootstrap access and
Open/renew return 503 `FEATURE_NOT_READY`, reason `renderer_remote_ingress`,
without reserving an operation, warming the ledger or opening a socket. Closed
known-session cleanup remains available. Current configuration, exact route and
version authority are rechecked before reservation/replay and by the response
guard; a completed receipt cannot be replayed into a newly unsupported route.

The handoff checks the exact canonical renderer Host and external parent Origin.
A duplicate or foreign Origin cannot consume its secret. Headerless native and
the fixed local companion `http://127.0.0.1:9271` handoff remain local-only
*(amended `TASK-015-03`: Companion framing/handoff and `Haeryong-Companion-Origin`
now unconditionally return `403`, while port `9271` remains permanently reserved)*; remote
handoffs accept the selected external parent or the existing literal `null`
Origin from the sandboxed form; neither is itself authentication without the
one-use handoff secret. Remote delivery keeps the existing
per-version/session cookie name and uses Secure, HttpOnly, SameSite=Strict,
Path=/ with no management authority. Renderer origins enter only the trusted
shell's CSP frame/form sources and never its management allowlist. Exact local
and remote Host/Origin pairs cannot be crossed. Forwarded/Tailscale identity
headers grant no session authority. The local-only native facade masks remote
renderer capabilities and rejects remote Open/renew before dispatch; general
native APIs and Close keep their existing scope.

## Multi-device reconciliation and passive reads (TASK-007-04)

Touching `GET`/`HEAD` routes across `/api/v1/*` accept the optional request
header `Haeryong-Passive-Read: 1` for background invalidation, `resync.required`
barrier sweeps, `visibilitychange` rechecks and background status polling.
Only `GET` and `HEAD` permit a single exact `"1"` header value; any other value,
multiple values or any non-`GET`/`HEAD` method fails `400 INVALID_REQUEST`
before touching `last_seen_at`. Valid passive reads still enforce session
revocation, `auth_epoch`, idle expiry and absolute expiry without advancing
`last_seen_at`. Closed read-only native operations in `desktop/readerfacade`
accept optional `passive: true` and forward `Haeryong-Passive-Read: 1`.

Personal reader state (`reader-preference`, `reading-position` and per-page
`page-position?page={path}`), version `review`, document `revisit` and anchored
`annotations` maintain independent validators (`ETag` / `If-None-Match: *`).
Updating `page-position` on one page never alters `reading-position` or another
page's `page-position` validator. When a mutation response is lost (`503`,
network failure or post-commit `401`), clients query `GET /api/v1/operations/{id}`
first: a `completed` receipt proves only that the historical operation committed
(`result_metadata`) and is always followed by a fresh passive `GET` on the target
resource so the client adopts the current server `ETag` and preserves any newer
queued local edit as an explicit conflict if a peer modified the resource after
that receipt. A `404` receipt under the same `runtime_generation` refreshes the
resource and retries with the same `operation_id` only if the captured
precondition is still current; a changed `runtime_generation` never auto-resends.
See [multi-device reconciliation evidence](../testing/multi-device-reconciliation.md).

## Scan admission and findings read delivery (TASK-008-01)

`POST /api/v1/scans` is a keyed (`Idempotency-Key`) mutation available to the
owner or a derived workflow credential with `scan.request`. It decodes the
closed `ScanRequest` shape (`scope`, `project_id`, `project_ids`, `document_id`,
`document_ids`, `version_id`, `path_prefix`, `page_path`, `region_id`, `depth`
in `change_focused` | `full_scope` | `deep_semantic` with hyphenated aliases,
`source_mode`, `target_set_id`, `sources`, `finding_id`,
`expected_finding_revision`) with duplicate-key and unknown-field rejection
(`400 INVALID_REQUEST`, including forbidden `max_files_inspect` caps). TASK-008-05
implements owner-only finding-bound reassessment as specified below; unbound
workflow scan.request admission remains unchanged.

Admission captures the authorized document/version roster (`ORDER BY document_id COLLATE BINARY`,
excluding pre-existing trashed documents as `document_trashed` in
`result.captured.excluded_documents` without adding them to
`active_document_ids`), resolves pre-dispatch source target sets outside the
SQLite writer, and commits or coalesces the scan job (`202 Accepted` with
`{operation_id, job_id, job_url, coalesced, target_set_id}`). `ScopeHash` binds
the admitting `PrincipalID`, `AuthKind`, and `CredentialScope` so distinct
workflow principals and the owner principal never coalesce across principals,
while equivalent requests sharing the same authorized principal, `auth_kind`,
and `credential_scope` (including different remembered owner device sessions)
coalesce onto an active `queued`, `running`, or `interrupted` scan job.

`GET/HEAD /api/v1/jobs/{id}/findings` is an owner-only read accepting optional
`kind`, `status`, `limit` (`1..200`, default `50`), and keyset `cursor`. It
returns `{items, next_cursor}` with a strong SHA-256 `ETag` and `304 Not Modified`
on matching `If-None-Match`. Current-authority visibility across `GET /api/v1/jobs/{id}`,
`GET /api/v1/jobs`, `GET /api/v1/events`, `GET /api/v1/operations/{id}`,
`POST /api/v1/jobs/{id}/cancel`, and `GET /api/v1/jobs/{id}/findings` hides
single-target scans whose document is in Trash or purged (`404 NOT_FOUND`) and
hides workflow scan jobs when the workflow principal's project/version scope no
longer covers all active captured targets. See
[scan inventory evidence](../testing/scan-inventory.md).

## Maintenance report and membership reads (TASK-008-06)

These owner-only scan reads authenticate before looking up the job and accept
GET or HEAD. They require no mutation key and start no source read, provider
attempt or background work.

| Resource under /api/v1/jobs/{id} | Query | Data |
| --- | --- | --- |
| /maintenance-report | None | MaintenanceReport with labelled run_snapshot, snapshot_basis, current counts and members/items/findings/drafts URLs |
| /members | cursor?, impact?:reviewed | `ScanPage<ScanMember>` in captured version-ordinal order |
| /items | cursor? | `ScanPage<ScanItemView>` in stored work-unit ordinal order |

Unknown, repeated or empty query values are invalid; these list routes expose no
limit parameter. Follow next_cursor until null rather than treating a page as
the complete roster. Cursors bind the library/runtime, owner principal/scope,
current project permissions and visibility, run revision/scope, resource, filter
and position. A changed binding returns 400 INVALID_REQUEST; restart the read
instead of combining pages from different authority states.

Membership does not require a source capture. Captured source-less,
metadata-less, no-version/no-HTML, excluded and unattempted members remain
discoverable. Hidden or purged targets retain nonidentifying rows and counts;
their identities, coverage locator and detailed reasons are masked. Available
member coverage includes the exact units_url; preserve coverage_set_id and
scan_job_id when following it. scan_job_id binds contributions to that scan;
it is distinct from the existing observation attempt_run_id selector. The
selectors cannot be combined, and a foreign run/coverage pairing is invalid.

The report projects the persisted job.result with current-authority identity and
source-selector masking, while preserving captured totals. Current counts have
their own as_of/current_authority basis and may differ from the frozen run
snapshot. See [snapshot accounting](jobs-events.md#maintenance-report-snapshot-and-current-counts-task-008-06)
and the [report DTOs](schema-registry.md#maintenance-report-and-membership-projections-task-008-06).
Responses carry strong ETag values and honor If-None-Match; HEAD sends no body.

The closed native reads are jobMaintenanceReport {job_id},
jobMembersList {job_id,cursor?,impact?:reviewed} and jobItemsList
{job_id,cursor?}. Each also accepts the existing optional passive control through
the native read wrapper. Unknown/duplicate/null payload fields are rejected;
the wrapper constructs only these fixed GET routes with Go-held credentials.

## Management read delivery (TASK-008-04)

GET/HEAD `/api/v1/versions/{id}/related` now returns a `management_page`
of visible applied relations. Optional `page_path`, `region_id`, `cursor`
and `limit` select exact scope; region requires page. GET/HEAD
`/api/v1/topic-assignments` is owner-only with additional exact
`document_id`/`version_id` filters; page requires version. Limit defaults to
50 and accepts 1..200. Cursor binding includes principal/scope, runtime, filters
and page size; every page rechecks current focal/endpoint/evidence visibility.
Available items carry `availability=available`. A visible focal relation whose
target or evidence is inaccessible, in Trash or purged instead returns the same
closed `availability=unavailable` row: overlay_id, kind=related_explanation,
authorized from anchor, origin=ai, decision, revision and etag only. It has no
target/evidence identity, label, rationale, actor, finding/job ID, semantic digest
or raw detail. No reason distinguishes permission loss from deletion. Focal
authority loss still removes all rows/refuses an exact scoped read.
Responses have collection ETag and individual effect ETags. HEAD returns no body.
Unknown/duplicate/empty controls fail; cursors authorize no access.

`features.management_overlays` advertises these implemented reads. Effects
retain original AI origin after authorization; actor/revision/decision are
separate fields. New topic proposal/effect evidence_basis is explanation_text or
source_verified, selected from the established focal evidence; captured source
availability alone is not source verification. Missing/noncanonical legacy
topic basis is projected as legacy_unknown on both finding and effect reads,
without rewriting stored proposals/effects/history or inventing verification.
Proposals remain in job findings, never authored references.
TASK-008-05 adds the owner mutations below; finding-bound generation/draft flow
stays TASK-008-06.
The earlier /related unavailable statement describes its historical checkpoint.

## Owner finding decisions (TASK-008-05)

All three routes require current owner authority, Idempotency-Key and the
individual strong If-Match (428 if absent, 412 if stale). Closed application/json
bodies reject duplicate/unknown controls. IDs of findings are opaque strings.

| Route | Body | Result |
|---|---|---|
| POST /findings/{id}/decisions | {decision: approve or reject} | 200 completed; deterministic repair admission 202 repair_pending |
| PUT /topic-assignments/{id} | {pinned: boolean, decision: accepted or rejected} | 200 completed |
| POST /overlays/{id}/undo | {} | 200 completed |

Success data is {operation_id,state,finding,effect,job_id}; absent objects/job
are null. Finding reads may add current authorized effect (with its own ETag)
and owner_decision {action,revision}. Historical applied_ref does not authorize
a current mutation. A separate owner approval linking a new finding advances the
current effect validator and existing active link revisions atomically; an old
Undo or Topic PUT returns412 without modifying the post-approval state. Unrelated
saved semantic keys remain independently actionable. Approval and rejected-topic
reactivation recheck captured/current policy and every actual version dependency's
captured/current project permission generation inside the final writer.
Current undone Topic PUT is409 INVALID_TRANSITION, reason
undone_requires_reassessment_approve; pinned+rejected is400. Historical finding
transitions, owner/policy/version conflicts and unverified retained proof are
refused without force. After normal authentication, current visibility and
individual ETag checks, content approval returns409 INVALID_TRANSITION with
reason=content_requires_draft_generation. It starts no provider/draft/publication
work; the separate owner Create draft request owns that intent. Other safe
failures use the existing error schema.

Exact authorized receipt replay precedes old precondition reevaluation. Same-key
different intent conflicts. Applicable stale/blocked refusals commit a failed
receipt with the finding status; authentication/precondition failures do not.
GET /operations/{id} recovers the original result under current authority.

Finding-bound POST /scans requires paired finding_id/expected_finding_revision,
explicit document_id/version_id/depth/source_mode and exact page/region when
scoped. Either selector enforces owner-only before lookup/revision/replay.
Only the same document and deliberately selected existing version/anchors are
allowed; no implicit successor or path-prefix widening. Origin pair, captured
owner generations and exact normalized scope participate in coalescing; unbound
requests cannot absorb the origin. Admission rechecks authority/origin revision
after retained source preparation. See [finding decision evidence](../testing/finding-decisions.md).

## Document purpose metadata (TASK-011-01)

### Purpose discovery (TASK-011-03)

GET/HEAD `/documents` and `/search` accept one optional
`document_purpose=plan|result_report|decision_request|investigation|explanation|unclassified`.
Unknown, duplicate and explicitly empty selections are INVALID_REQUEST.
`unclassified` selects missing immutable purpose; it is never stored metadata.
Existing project/lifecycle/personal or version/kind filters still apply on the
server before pagination, match counts, coverage, snippets and search cache reuse.
A cursor binds this selection and current authority. List counts remain counts of
loaded rows until the client exhausts the cursor.

Document summaries add optional `purpose_version_id`, `document_purpose` and
`project_name_snapshot`. The first names the greatest-sequence published version
readable under owner or exact `version.read` grant authority. Metadata and the
Library Read/Files/download actions use that exact basis. The existing
`latest_version_id` remains the document's current publication pointer.
A project-only summary has no readable-purpose basis and exposes neither its
classification nor snapshot; a purpose selector excludes it, including
`unclassified`. A readable older version remains eligible when absolute latest
is outside the grant. Review/Revisit remain owner-only and compose the selector
before LIMIT. Unpublished candidates cannot reclassify these lists.

Search hits add each returned version's own optional purpose and producing-time
project-name snapshot. Latest/all retain the existing search version selection;
a historical hit never borrows the current version's classification. Purpose
changes corpus eligibility and coverage, not only rendered hits. Browser/native
named reads and CLI forward supplied selections without converting invalid empty
values to absence. Native JSON null/non-string and unknown fields are refused by
the closed decoder. No provider call or source observation is implied.


Current `POST /imports` accepts optional `document.purpose` through its existing supplied metadata or metadata-reference input. Current `POST /generations` and linked retry requests accept optional `document_purpose`; this participates in semantic request identity. Exact version and draft reads expose optional `document_purpose` and `project_name_snapshot`, shared with native and CLI consumers. No new route is added. `features.document_purpose` advertises metadata support. `features.purpose_discovery` separately enables the implemented listing/search selector; older metadata-only services do not advertise this feature. See [shared schema meanings](schema-registry.md#document-purpose-views-task-011-01) and [current proof](../testing/document-purpose.md).

## Running-job policy audit and stop-fenced resume controls (TASK-009-04)

`GET /api/v1/jobs/{id}` (`result` for `job.kind = "scan"`) and `GET /api/v1/jobs/{id}/maintenance-report` (`run_snapshot`) project optional `policy_audit` (`scan_policy_audit`) when a running scan evaluates a changed `config_revision`, `permissions_revisions`, or narrowed action-category policy (`ResolveCurrentScanPolicy(captured, current)`). When a scan job is stop-fenced (`cancel_requested = true` or `result.semantic.reason` in `"authority_revoked"` | `"cancelled"`), `POST /api/v1/jobs/{id}/resume` and the shared `/maintenance/jobs/{id}` controls permit only `decision = "reconcile_only"` to settle uncertain external attempts (`outcome_unknown`) without new provider dispatch. See [running-job restriction evidence](../testing/running-job-restrictions.md).


## Retention execution, eligibility, audit and clock reconciliation (TASK-009-05)

Owner-authenticated HTTP endpoints expose retention execution state and explicit
clock reconciliation while denying workflow/non-owner credentials (`403` / `404`):

- `GET`/`HEAD /api/v1/status` adds the `retention` object reporting
  `available`, `auto_purge_enabled`, `owner_confirmed`, `confirmation_reason`,
  `config_revision`, `paused`, `pause_reason`, `clock`, `active_job_id`,
  `active_job_state`, `active_job_pause_reason`, `last_run_job_id`,
  `last_evaluated_at`, `committed_retirements_pending`,
  `retirement_unavailable_count`, `protected_trees_count`, and `categories`.
- `GET`/`HEAD /api/v1/retention/eligibility` (owner-only, `Haeryong-Passive-Read: 1`
  supported, rejecting any query parameters with `400 INVALID_REQUEST`) returns
  the current retention status, per-category counts/blockers for `trash`,
  `backups` (age-and-state candidacy prior to disk custody/fallback
  verification, reserving the newest owned verified backup as
  `last_verified_backup`), `completed_job_detail`, and `diagnostic_data`
  (counting both contiguous `events` prefixes and eligible `retention_audit`
  rows under the shared `classifyRetentionAuditRow` rules), pathless
  `protected_trees` (`policy: "indefinite_protected"` across all four
  authoring/recovery tree classes), and any `unavailable_retirements` requiring
  manual owner inspection.
- `GET`/`HEAD /api/v1/retention/audit` (owner-only, `Haeryong-Passive-Read: 1`
  supported) accepts only optional `category`, `job_id`, `cursor`, and `limit`
  (`1..256`), returning newest-first `{items, next_cursor}` audit records with
  exact `run_config_revision`.
- `POST /api/v1/retention/reconcile-clock` requires a non-empty
  `Idempotency-Key` header (`428 PRECONDITION_REQUIRED` when absent) and closed
  JSON body `{"expected_config_revision": N, "confirmed": true}`, clearing
  `clock_anomaly_paused`, disposing clock-paused sweeps to `cancelled`,
  returning the closed `retention_reconcile_clock_result` payload
  (`{reconciled, was_paused, config_revision, reconciled_at, reconciled_by, clock_paused, disposed_runs, operation_id}`),
  and replaying identically through `operation_receipts`. See
  [retention execution evidence](../testing/retention-execution.md).

## Default AI-OFF fail-closed guards and drafts decoupling (Owner amendment 2026-11-26)

Under the [2026-11-26 owner amendment](../decisions.md#owner-amendment-2026-11-26-release-first-planreport-viewer-baseline-and-default-ai-off),
internal AI routes fail closed by default (`ai.enabled: false`) while non-AI
Plan/Report reading, drafting, review, lifecycle, backup, and retention stay
active:

- **Capabilities (`GET /api/v1/capabilities`):** `features.ai` reflects
  effective `ai.enabled` (default `false`), while `features.drafts` is decoupled
  and remains `true` for non-AI local authoring drafts, preview, replace,
  reject, and publish. Under `ai.enabled: false`, all seven AI capability flags
  (`ai`, `provider`, `generation`, `questions`, `scans`, `scheduler`,
  `management_overlays`) report `false` (`internal/application/query/service.go`).
- **AI-OFF `/api/v1` fail-closed `503 FEATURE_NOT_READY` matrix:** Under
  `ai.enabled: false`, every `/api/v1` AI route below returns HTTP `503` with
  `error.code: "FEATURE_NOT_READY"`, `error.retryable: false`,
  `error.details.reason: "ai_disabled"`, **no `Retry-After` header**, and an
  empty `HEAD` response body preserving `Content-Length`:
  - Provider status: `GET`/`HEAD /api/v1/providers`
  - Generation and AI draft retry: `POST /api/v1/generations`,
    `POST /api/v1/drafts/{id}/retry` (while non-AI `GET`/`HEAD /api/v1/drafts`,
    `GET`/`HEAD /api/v1/drafts/{id}`, `PATCH /api/v1/drafts/{id}`,
    `POST /api/v1/drafts/{id}/publish`, `POST /api/v1/drafts/{id}/reject`,
    `GET`/`HEAD /api/v1/drafts/{id}/history`,
    `GET`/`HEAD /api/v1/drafts/{id}/files`, `GET`/`HEAD /api/v1/drafts/{id}/file`,
    and draft render-session routes remain active under `features.drafts`)
  - Saved Q&A: `POST`/`GET`/`HEAD /api/v1/versions/{id}/questions`,
    `GET`/`HEAD /api/v1/questions/{id}`,
    `GET`/`HEAD /api/v1/questions/{id}/answers`,
    `GET`/`HEAD /api/v1/questions/{id}/text`,
    `GET`/`HEAD /api/v1/questions/{id}/context`,
    `GET`/`HEAD /api/v1/answers/{id}`,
    `GET`/`HEAD /api/v1/answers/{id}/body`,
    `GET`/`HEAD /api/v1/answers/{id}/citations/{index}/source`
  - Scans, findings, overlays, and topic assignments: `POST /api/v1/scans`,
    `GET`/`HEAD /api/v1/jobs/{id}/findings`,
    `GET`/`HEAD /api/v1/jobs/{id}/maintenance-report`,
    `GET`/`HEAD /api/v1/jobs/{id}/members`,
    `GET`/`HEAD /api/v1/jobs/{id}/items`,
    `POST /api/v1/findings/{id}/decisions`,
    `POST /api/v1/overlays/{id}/undo`,
    `GET`/`HEAD /api/v1/versions/{id}/related`,
    `GET`/`HEAD /api/v1/topic-assignments`,
    `PUT /api/v1/topic-assignments/{id}` (unmatched methods/paths such as
    `GET /api/v1/topic-assignments/{id}` and `PUT /api/v1/topic-assignments`
    remain `404 NOT_FOUND`)
- **Local-control `POST /local/v1/authoring` distinct error shape:** On the
  separate local-control socket, `POST /local/v1/authoring` with
  `action: "generate"` fails closed with HTTP `503` via
  `workflowFailure(domain.ErrFeatureNotReady)`
  (`internal/adapters/localcontrol/authoring.go`, `workflow_grants.go`),
  returning `{"error":{"code":"FEATURE_NOT_READY","message":"local owner workflow request not accepted"}}`
  without `retryable` or `details.reason: "ai_disabled"`. Non-AI local authoring
  actions (`open`, `submit`, `release`, `takeover`, `reopen`, `show`,
  `materialize`) remain active; only `action: "generate"` is gated behind
  `h.AuthoringGenerate` (`503 FEATURE_NOT_READY`).
- **`POST /api/v1/jobs/{id}/resume` replay precedence under AI OFF (`S2 N-02`):**
  When `AIDisabled == true`, after validating headers/body and owner
  authentication, `ResumeJob` (`internal/application/auth/provider_jobs.go`)
  inspects the target job kind and returns `503 FEATURE_NOT_READY`
  (`retryable: false`, `details.reason: "ai_disabled"`, no `Retry-After`) for
  provider jobs (`generation`, `question`, `maintenance`) and `scan` jobs
  **before consulting `operation_receipts`**. Even a replayed `Idempotency-Key`
  originally committed while AI was enabled receives `503 FEATURE_NOT_READY`
  (`ai_disabled`) while AI remains disabled. `GET /api/v1/operations/{id}`
  remains readable for receipt inspection, and normal `operation_receipts`
  replay resumes once `ai.enabled: true` is re-enabled.
- **Recovery-hold visibility priority in `GET /api/v1/status` under AI OFF:**
  When both `ai.enabled: false` and an unreviewed `RecoveryHold` are active,
  `status.scheduler` is masked by `{available: false, paused: false, reason: "ai_disabled", last_checked_at: null, next_due_at: null, schedules: [], recent_coalesced: [], unchecked_windows: []}`
  (with zero SQLite scheduler queries), while `status.retention` continues to
  report `paused: true, pause_reason: "recovery_hold_pending_review"`.

## Correlation on admission and readback

See the [array, header and filter wire rules](schema-registry.md#aquarium-correlation-refs).
`features.context_refs` applies to the additive field. Existing operations
retain their authorization, idempotency, precondition and feature gates.
On the socket, strict context header validation follows request-ID allocation
and audit admission. Import admission uses optional body `context_refs` and
returns the stored array on a 202 or explicit-version 200. Document and Job
lists accept one `?context_ref=` value. Retrieval of result bodies, provider
inputs and saved context does not use the filter.

## Single-port delivery, outermost request IDs, and field-level diagnostics (TASK-017-01)

Under the [2026-12-16 owner amendment](../decisions.md#owner-amendment-2026-12-16-single-port-configurable-tailscale-runtime-actionable-diagnostics-and-complete-ui-redesign),
single-port capability delivery adds three infrastructure paths outside the
`/api/v1` operation manifest (`/r/{session_token}/...`, `/rd/{session_token}/...`,
and `/__haeryong/loader.js`) alongside unified outermost request correlation and
actionable diagnostics:

- **Single-port `Open` (`201`), `Renew` (`200`), and lost-`201` recovery:**
  - `Open` (`POST /api/v1/versions/{id}/render-sessions` or
    `POST /api/v1/drafts/{id}/render-sessions`) returns `201` with
    `{session_id, delivery: "single_port_opaque_sandbox", content_base_url, entry_url, expires_at, renew_url, close_url}`,
    where `content_base_url` is `/r/{session_token}/` (published version) or
    `/rd/{session_token}/` (unpublished draft), with **no delivery cookie** and
    **no form-POST handoff**.
  - `Renew` (`POST .../render-sessions/{session_id}/renew`) returns `200`
    extending `expires_at` on the existing `session_id` without minting or
    returning a new `session_token`.
  - *Lost-initial-`201`-response recovery (hash-only capability token
    invariant):* Durable operation receipts and same-key `Open` replays store
    and return only non-secret session metadata (`session_id`, `state`,
    `expires_at`; only the token hash is stored server-side and raw
    `session_token` is **never** persisted or re-emitted on replay). When a
    client loses the initial `201` response and discovers an existing
    `session_id` via `GET /api/v1/operations/{id}`, same-key replay, or
    `409 OPERATION_RECONCILIATION_REQUIRED`, it has no raw `session_token` and
    MUST retire that unreachable `session_id` via Close
    (`POST /api/v1/versions/{id}/render-sessions/{session_id}/close` for
    versions; `DELETE /api/v1/drafts/{id}/render-sessions/{session_id}` for
    drafts), discard the retired `Idempotency-Key` only after confirmed Close or
    confirmed session unavailability (`404`/`410`), and open a fresh render
    session with a new `Idempotency-Key`.
- **Single-port content headers and top-level deflection:** Every `/r/` and `/rd/`
  response (HTML, SVG, XHTML, XML, and all executable formats) sends
  `Content-Security-Policy: sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self' <registered-gul-origins>`
  (adding frozen local Companion `http://127.0.0.1:9271` **exclusively** for local
  Companion-bound render sessions, never remote or non-Companion sessions —
  **amended `TASK-015-03`:** Companion framing/handoff is retired and returns `403`,
  `http://127.0.0.1:9271` is never emitted in `frame-ancestors`, and port `9271`
  remains permanently reserved),
  `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`,
  `Referrer-Policy: no-referrer`, and scoped read-only
  `Access-Control-Allow-Origin: *`. Direct top-level browser navigations to `/r/`
  or `/rd/` are deflected safely (non-executable response or credential-free
  logical Reader route redirect) so capability paths never execute as interactive
  top-level management-origin documents. Management API routes (`/api/v1/*`) keep
  closed CORS and reject `Origin: null`.
- **Four-environment policy boundary:** The
  [four-environment policy matrix](authentication.md#four-environment-policy-matrix-haeryong-gul-and-frozen-companion)
  governs `Haeryong local`, `Haeryong Tailscale`, `Gul local`, `Gul remote`, and
  frozen local-only `Companion` *(amended `TASK-015-03`: Companion framing/handoff
  is retired and returns `403`, while port `9271` remains permanently reserved)*. `tests/contracts/operation-manifest.json` and
  `tests/contracts/response-sensitivity.json` enforce Gul's single-gateway remote
  permission ceiling (published and draft render sessions, `POST /api/v1/drafts/{id}/publish`,
  and `POST /api/v1/drafts/{id}/reject` `remote: true`; `PATCH /api/v1/drafts/{id}`,
  `POST /api/v1/contexts`, `uploads*`, `imports`, `DELETE /session(s)`,
  `configuration/plans`, `/commit`, `providers`, and `render-principal-end` `remote: false`)
  and remote error projection ceiling (`remote_error_fields: ["code","class","retryable"]`).
  On non-discovery cockpit routes, Haeryong strictly validates single-valued
  `Aquarium-Origin` (`400 INVALID_REQUEST` on repeated or malformed values) and
  generically refuses any `remote: false` operation with `403 FORBIDDEN` under
  validated `Aquarium-Origin: remote` before body or precondition parsing.
- **Outermost middleware `request_id` allocation:** The outermost HTTP middleware
  allocates one server-generated `request_id` **before** `Host`, `Origin`, TLS, or
  authentication guards and sets `Haeryong-Request-Id` on every response.
  - For **newly generated rejections** (including earliest `Host`/`Origin`
    `403 ORIGIN_REJECTED` rejections and all downstream
    `401`/`403`/`404`/`409`/`410`/`503` responses), the same outermost
    `request_id` appears identically in `Haeryong-Request-Id`, the JSON error
    envelope `request_id`, and the scrubbed host rejection log entry (exact 1:1
    correlation between UI diagnostics and host logs).
  - For **idempotent replayed stored-error responses**, the replayed JSON error
    body preserves its original stored `request_id` verbatim (per idempotent
    receipt replay semantics), while the current `Haeryong-Request-Id` response
    header and current scrubbed host rejection log record the current request's
    outermost `request_id` (optionally alongside a non-sensitive
    `replayed_request_id` field); UI diagnostics display the observed response
    `request_id` honestly without overwriting or fabricating.
- **Scrubbed non-sensitive host rejection log format:** Foreground and macOS
  LaunchAgent logs emit one structured non-sensitive rejection record per HTTP
  rejection (`401`, `403`, `404`, `409`, `410`, `503`) containing strictly:
  `timestamp` (UTC RFC 3339), `status`, `error_code`, `reason_code`, `request_id`,
  `method`, `route_pattern` (parameterized route template, never a raw path with
  capability secrets or query strings), and `ingress` (`local` | `remote` |
  `cockpit`). Logs MUST NOT contain bearer tokens, cookies, capability path
  tokens, `Authorization` headers, raw `Host`, raw URL path/query, or freeform
  sensitive strings.
- **Field-level `400 INVALID_REQUEST` `error.details`:** Validation rejections on
  configuration plans and request bodies populate `error.details` with exact JSON
  Pointer `field` (e.g., `/network/listener/port`, `/network/external_base_url`,
  `/network/allowed_origins`) and concrete non-sensitive `reason` identifying the
  invalid/conflicting/reserved port or malformed Tailscale origin, subject to Gul's
  remote projection ceiling on the cockpit remote surface.

## Manager audit and correction-draft endpoints (TASK-012-02)

Strictly additive, owner-only endpoints (existing response shapes unchanged):

- `POST /api/v1/findings/{id}/correction-draft` — requires `Idempotency-Key`
  (UUID) and `If-Match` (finding ETag). Validates that `base_version_id` is the
  document's latest version and `old_text` matches exactly once, builds an
  unpublished `ready` draft candidate through the existing `local_authoring`
  draft engine, and returns `201 Created` with `ManagerCorrectionResult` and
  the draft `ETag`. Never publishes automatically.
- `GET /api/v1/manager/attempts/{attempt_id}/tool-calls` — optional `cursor`
  (sequence integer) and `limit` (`1..200`). Returns `200 OK` with paginated
  `manager_tool_calls` audit entries (`args_sha256` digest only; never raw
  tokens or arguments).

## Manager notes and persona read endpoints (TASK-012-03)

Strictly additive, owner-only, local-only (`remote: false`) endpoints registered
in `tests/contracts/operation-manifest.json` (`210` total routes: `200`
`/api/v1/` + `10` `/local/v1/`):

- `GET/HEAD /api/v1/manager/notes` — paginated owner list of non-deleted note
  summaries without bodies (`?scope_kind=&project_id=&topic=&include_expired=&limit=&cursor=`).
  Each item carries `expired: bool` and `body_bytes`, never `body`.
- `GET/HEAD /api/v1/manager/notes/{id}` — single non-deleted note including
  `body` (`404 NOT_FOUND` if missing or deleted).
- `DELETE /api/v1/manager/notes/{id}` — owner soft-delete clearing `body=''`
  and emitting `manager_note.deleted` with nil body (`200 OK` `{note_id, deleted: true}`).
- `GET/HEAD /api/v1/manager/personas` — read-only view of `config_revision`,
  `default_persona_id`, `items`, `projects`, and immutable embedded
  `role_contracts` SHA-256 digests. Persona mutations reuse the existing
  `POST /api/v1/configuration/plans` and `POST /api/v1/configuration/plans/{id}/commit`
  endpoints.

### Manager runs and proposals (TASK-012-04)

- `POST /api/v1/manager/runs` — AI-gated (`requires: "features.ai"`, fails
  closed with `503 FEATURE_NOT_READY` under default `ai.enabled: false`).
  Requires `Idempotency-Key`. Admits one session job per target project and,
  when `include_library: true`, one library-wide job spanning all active
  projects, reusing coalescing and stop fences. Excess jobs queue cleanly as
  `state: "queued"` with `max_concurrent_ai_jobs` bounded at dispatch time
  (`TASK-009-03`).
- `GET/HEAD /api/v1/manager/proposals` — non-AI-gated owner list of manager
  proposals (`?project_id=&kind=&status=&attempt_id=&limit=&cursor=`). Projects
  `correction` (`page_path`, `before_text`, `after_text`, `target_version_id`,
  `base_is_current`) for text corrections and `lifecycle` (`operation`,
  `reason_class`, `replacing_document_id`, live `impact`, `affected_references`)
  for lifecycle proposals, plus `held_reason`, `web_search_recorded`, and
  `ended_without_output`.
- `GET/HEAD /api/v1/manager/proposals/{id}` — non-AI-gated single proposal view
  with `ETag`.
- `POST /api/v1/manager/proposals/{id}/approve` — non-AI-gated owner approval
  (`class: "destructive"`, `preconditions: [If-Match]`) requiring
  `Idempotency-Key` and `If-Match`. Optional JSON body carries
  `expected_revision` and `impact_digest` to bind lifecycle approvals to the
  displayed document revision (`409 VERSION_CONFLICT`) and impact digest
  (`412 PRECONDITION_FAILED`). Text corrections reuse
  `AcceptTextCorrectionIdempotent` (refusing stale base with `409 VERSION_CONFLICT`
  and building an unpublished draft only). Lifecycle proposals commit through
  the existing lifecycle impact plan path (`lifecycle_plans` + `CommitLifecycle`).
  Explicit owner approval and rejection also apply to findings held with
  `status: "blocked"` and `reason: "attempt_no_final_output"`.

## Manager provider status, runs, and attempt audit (TASK-012-06)

- `GET/HEAD /api/v1/manager/providers` — non-AI-gated owner read returning
  `ManagerProvidersView` (`ai_enabled`, `config_revision`,
  `dolgorae_configured`, `dolgorae_ready`, session-kind `defaults`, and per-provider
  `provider_id`, `driver_id`, `transport_id`, `minimum_version`, `enabled`,
  `state`, `reason`, `version`, `authentication_mode`, active `approvals`,
  `standing_agy_applied`, `web_search_present`, and `workspace_file_deletion`).
- `GET/HEAD /api/v1/manager/runs` — non-AI-gated owner list of admitted manager
  runs (`job_id`, `scope_kind`, `project_ids`, `persona_id`, `provider_id`,
  `web_search`, `origin`, `state`, `stage`, `attempt_ids`, `gates_passed`,
  `refusal_reason`), supporting `?cursor=` / `?limit=` pagination with
  `next_cursor` when truncated.
- `POST /local/v1/manager/mcp-tool` — loopback-only local-control relay route
  (`class: "local_only"`, `remote: false`) authenticated by the attempt-scoped
  manager credential file so daemon-spawned `haeryong manager-mcp` processes
  execute tools through the running daemon without contending for `writer.lock`.
- `GET/HEAD /api/v1/manager/attempts/{id}/audit` — non-AI-gated owner read of
  one attempt's `DolgoraeSessionAudit` (`gates` with `outcome` and `evidence`,
  `refusal_reason`, `delivered_mailbox_message_ids`, `collected_note_ids`,
  `web_search_present`, `web_search_activity`, `changed_paths`, `removed_paths`,
  `draft_id`, `workspace_capture_error`, `exit_proof`, `purge`, `denial_follow_up`,
  `denial_no_output`) plus `active_approvals` and `attempt_facts`.
- `POST /api/v1/manager/runs` includes `provider_id` alongside `persona_id` on
  each returned job item.
- `GET/HEAD /api/v1/providers` (when `ai.enabled: true`) includes optional
  Dolgorae fields (`driver_id`, `minimum_version`, `enabled`, `approvals`,
  `web_search_present`, `workspace_file_deletion`). No Haeryong web or Companion
  UI screens are added. See [session flows record](../testing/session-flows.md).
