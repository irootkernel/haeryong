# TASK-014-03 cockpit renderer evidence

This record describes the frozen C2 writer candidate (`t03-c2`, after bounded
correction `t03-corr-01`) over `ec4b2336`. The second origin is an offline
fixture shell on a disposable Haeryong profile. Its local HTTPS relay exercises
private mapping without changing Tailnet state. Real Gul and device
qualification retain their ordered owners.

| Criterion | C1 check |
| --- | --- |
| T-014-03-01 | Socket E2E rejects invalid and unregistered claims before creating a ledger or receipt. The Chrome driver requires nested frames, two pages, a module and a worker. |
| T-014-03-02 | The driver probes another registered shell, management, renderer, null and absent handoff origins. It sends an authorized handoff under an unauthorized top ancestor and requires actual CSP blocking. |
| T-014-03-03 | Chrome compares the full URL with encoded Unicode path, reserved characters, duplicate authored query keys and a fragment. The pinned Gul Go overlay can take the exact URL from the fixture receipt and checks the actual 303 and reconstructed Reader selection. |
| T-014-03-04 | Fixture HTTPS on separate ports of one host, cross-site refusal, unmapped refusal and retained attachment access. The relay observes the host-only shell cookie on a request with no renderer cookie and verifies refusal. |
| T-014-03-05 | Socket E2E checks flat and typed projection against pool, mapping, ledger and mapping removal. It checks both event types and Host/Origin/CORS/pairing refusal, including the retained alias. |
| T-014-03-06 | Race units check the exact expiration boundary, tombstone expiry, cancellation and blocked writes. Socket cases check management TCP bearer refusal, ref-bound Renew and receipt reads, durable reservation, and inert multi-cookie navigation. The browser checks both parents, End and cookie-slot recovery at new login. |
| T-014-03-07 | Browser probes the shell DOM and storage, management/renderer APIs, native surface and sender-bound messaging. It attempts reads after route policy replacement, registry removal, Trash and purge without a client event or Renew. |
| T-014-03-08 | Existing Haeryong Reader and Companion transport checks remain required. Their compiled assets are reused as-is. |
| T-014-03-09 | Socket and local HTTP E2E exercise ordinary configuration commit, mixed-plan denial, denial before commit and through natural, alias and keyed-plan replay and outcome lookup. The CLI reapplies the same registry delta after the local HTTP round trip. |

## Execution record (2026-12-03, Darwin ARM64)

### Writer sandbox checks

- `make test-prepare KEEP_GOING=1` (four headless builds, dependency
  direction, vet, formatting, documentation integrity), 131 pure Python
  contract cases, 131 non-socket Go race unit specs across seven suites, and
  `git diff --check` passed. `frontend/` and `internal/webassets/dist/` remain
  byte-unchanged.

### Coordinator unsandboxed verification

Executed on Darwin ARM64 with Go 1.27.1, Python 3.14.6, Chrome via
`playwright-cli`, and a physical `0700` temporary root:

- **Affected Go `--race` (`unit || integration || persistence`, 10 packages)**:
  `configuration` 26/26, `origins` 35/35, `render` 14/14, `application/auth`
  18/18, `http/auth` 68/68 (re-verified after mapping ended render receipts to
  `409 INVALID_TRANSITION`), `configuration-http` 17/17, `v1` 82/82,
  `Renderer delivery` 20/20, `cockpit` 4/4, and `cmd/haeryong` 104/104 all
  passed (`388/388`).
- **Offline fixture-shell Chrome driver (`check_cockpit_renderer.py`)**:
  Passed (`passed: true`, `provider_calls: 0`) on a second-origin loopback
  fixture shell and local HTTPS relay (clearly labelled as a fixture, not real
  Gul): verified multi-page HTML + nested frames + ES modules + workers,
  wrong-parent/null/absent handoff refusal and CSP blocking, exact top-level
  redirect URL with Unicode/reserved characters/duplicate authored query keys
  and fragment, local HTTPS private mapping + unmapped refusal + attachment
  retention + shell-cookie non-leakage, frame isolation (no shell DOM/storage,
  management/renderer API, native bridge, or unauthorized messages), live
  invalidation after Trash/purge/route policy/shell-origin removal/principal
  end without Renew/events, and two-parent same-version isolation plus
  post-end cookie-slot recovery.
- **Focused pytest + pinned Gul `057ea9ca` Go overlay (`tests/contracts` +
  `tests/e2e/test_cockpit.py`)**: Passed `141/141` with
  `HAERYONG_GUL_CONTRACT_SOURCE` pinned to Gul
  `057ea9ca09c8bb7669deb51ec293d7725afe6006` and
  `HAERYONG_COCKPIT_BROWSER_RECEIPT` bound to the live Chrome receipt,
  verifying `ReadDescribe`, `ReadManifest`, `AllowsPrincipalCleanup`/`204`,
  loopback TCP bearer `403` refusal on `principal-end`, all four `T-014-03-09`
  plan/commit/replay cases, `content_origins` + `content_origin_bindings`
  updates and management allowlist exclusion, and Gul's real
  `libraryLogicalRedirect` (`303`) and `librarySelection` reconstruction from
  the Chrome redirect URL.
- **Legacy Haeryong shell (`check_reader.py --cockpit-compatibility-only`)**:
  Passed (`complete: true`), observing Open `201`, Renew `200`, Close `204`,
  and legacy popup redirect unchanged.
- **Frozen Companion native ReaderMode (`check_reader_native.py --stages
  cockpit-compatibility` with disposable `dist-native` prepared in scratch via
  `frontend/check_build.py --prepared-output-dir`)**: Passed (`complete: true`),
  observing Open `201`, Renew `200`, and Close `204` on the pinned Wails v3
  harness without modifying committed `internal/webassets/dist/`.
- **`make test-prepare KEEP_GOING=1`**, `python3 -B docs/testing/validate_docs.py`
  (`issues: []`), and `git diff --check` passed on the frozen candidate.

### Bounded C2 correction (`t03-corr-01`) and Coordinator C2 verification

After independent C1 review (EE passed; TE and two non-authoring reviewers
identified six surgical defects), `t03-corr-01` corrected:

1. Stale `hyr_ext_` cookies after daemon restart are evicted during new
   external handoff and no longer block valid Haeryong `hyr_view_` Reader
   cookies.
2. Loader, metadata, and external redirect responses enforce delivery deadline
   and termination cancellation through `fenceDeliveryWrite`.
3. `Describe` (`content_origins` / `content_origin_bindings`) and `Open`
   validate sticky-port ownership against the active runtime mapping.
4. Socket `Renew` preserves `403` for unregistered shell / scope mismatch and
   `503` for invalidated remote mapping.
5. Removing and re-registering the same shell origin advances generation so
   prior deliveries remain revoked.
6. `ValidateRuntimeOrigins` scopes ledger read errors to renderer-origin
   configuration rather than unrelated settings.

Re-executed unsandboxed on Darwin ARM64 with Go 1.27.1, Python 3.14.6, Chrome
via `playwright-cli`, and a physical `0700` temporary root (`t03-c2`):

- **Affected Go `--race` (7 changed packages)**: `configuration` 27/27,
  `origins` 35/35, `render` 19/19, `Renderer delivery` 25/25, `http/auth`
  71/71, `http/v1` 82/82, and `cmd/haeryong` (unit+integration) 43/43 all
  passed (`302/302`). Unchanged C1 suites (`application/auth` 18/18,
  `configuration-http` 17/17, `cockpit` 4/4, `cmd/haeryong` persistence 61/61)
  are preserved with no delta in their inputs or code.
- **Offline fixture-shell Chrome driver (`check_cockpit_renderer.py`)**:
  Passed (`passed: true`, `provider_calls: 0`), now also verifying post-restart
  same-profile external handoff `200` with stale `hyr_ext_` cookie eviction and
  shell-origin remove+re-register revocation.
- **Focused pytest + pinned Gul `057ea9ca` Go overlay (`tests/contracts` +
  `tests/e2e/test_cockpit.py`)**: Passed `141/141` consuming the live C2 Chrome
  receipt through Gul's real `ReadDescribe`, `ReadManifest`,
  `AllowsPrincipalCleanup`/`204`, `libraryLogicalRedirect` (`303`), and
  `librarySelection`.
- **Legacy Haeryong shell (`check_reader.py --cockpit-compatibility-only`)**:
  Passed (`complete: true`: Open `201`, Renew `200`, Close `204`).
- **Frozen Companion native ReaderMode (`check_reader_native.py`)**: Preserved
  from C1 (`complete: true`: Open `201`, Renew `200`, Close `204`; `frontend/`
  and `internal/webassets/dist/` remain byte-unchanged).
- **`make test-prepare KEEP_GOING=1`**, `python3 -B docs/testing/validate_docs.py`
  (`issues: []`), and `git diff --check` passed on `t03-c2`.

### Qualification limits

- The offline second-origin browser shell and local HTTPS relay are test
  fixtures; real Gul shell observation belongs to `TASK-015-05` (D39/D45) and
  does not transfer `G-VIEW` qualification.
- Per Master's 2026-12-03 R1-01 decision, v1 same-Tailnet-hostname residual
  cookie scope risk is accepted under Gul's strict Origin/`Sec-Fetch-*`
  boundary and zero credential leakage into frames/URLs/postMessage.
- Full canonical `make test KEEP_GOING=1` remains owned by `TASK-014-05`.

### Independent review and delegated member acceptance

- Independent C2 affected assessment: both the Task Evaluator and the
  continuous Epic Evaluator passed `t03-c2` with `0` blockers and confirmed
  all nine criteria `T-014-03-01`..`T-014-03-09` met. Both non-authoring C2
  reviewers confirmed all six `t03-corr-01` fixes; their remaining objections
  (per-tab cookie attribution inside a shared browser cookie jar without
  changing the renderer loader protocol, degraded startup on an unreadable
  origin ledger when custom shell origins or mappings are configured, and
  Gul-side DOM iframe teardown in an offline fixture) are recorded as
  non-blocking boundaries outside `TASK-014-03` scope (standard RFC 6265
  origin-cookie sharing with fail-closed `403` on concurrent active sessions,
  fail-closed ledger validation for custom origins, and `TASK-015-05` ownership
  of real Gul shell UI reaction).
- Factual closeout documentation updates (`docs/tasks/EPIC-014/TASK-014-03.md`,
  `docs/epics/EPIC-014.md`, `docs/testing/cockpit-renderer.md`,
  `docs/MANIFEST.md`) preserve all `t03-c2` code, contract, asset, and runtime
  check inputs unchanged; prior `t03-c2` Go, pytest, Chrome, and Companion
  receipts are reused with `validate_docs.py` (`issues: []`) and
  `git diff --check` re-verified on the final tree.
- Delegated member acceptance is recorded for `TASK-014-03` under the approved
  `EPIC-014` Execution Envelope; overall Epic acceptance remains with Master
  after `TASK-014-05` and assembled integration validation.
