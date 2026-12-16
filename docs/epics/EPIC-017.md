---
id: "EPIC-017"
type: "epic"
title: "Single-port configurable local and Tailscale runtime, isolated delivery, and actionable diagnostics"
status: "in_progress"
depends_on: ["EPIC-016"]
completion_requires: ["TASK-017-01","TASK-017-02","TASK-017-03","TASK-017-04","TASK-017-05"]
---

# EPIC-017: Single-port configurable local and Tailscale runtime, isolated delivery, and actionable diagnostics

## Goal

Make Haeryong genuinely usable across local macOS and private Tailscale desktop/mobile browsers on **one configurable listening port** (`network.listener.port`, default `9270`) controlled by a simple **Tailscale ON/OFF** setting, eliminating the unscalable per-version `network.renderer_mappings` requirement, the local-versus-remote `origin-state/ledger.json` Catch-22 deadlock, frontend error masking on mobile browsers, and host-side diagnostic blind spots.

This Epic is an adopted implementation plan, not a delivered capability. All member assertions are unexecuted. Registration changes no runtime behavior, configuration schema, SQLite schema, owned skill, or compiled frontend assets; AI remains off by default (`ai.enabled: false`).

## Detailed SOT

[EPIC-017 execution dossier](../todo/TODO-EPIC-017-single-port-tailscale.md) links the Sorage feedback provenance (`aquarium` Handoffs `a5972e6a-ea1b-418b-a62d-854be47c626b` and `93a6f78e-2139-41ad-8433-52966294109d`), single-port opaque-sandbox invariants, Gul cockpit alignment, and real-environment verification requirements.

## Entry gate and execution order

Complete and review [EPIC-016](EPIC-016.md), including its exit gate, before implementation. Apply the [execution protocol](../execution-protocol.md), the [2026-12-16 owner amendment](../decisions.md#owner-amendment-2026-12-16-single-port-configurable-tailscale-runtime-actionable-diagnostics-and-complete-ui-redesign), and the [2026-12-16 pre-freeze probe ratification (W1/N1) and local-verified execution scope](../decisions.md#owner-execution-direction-2026-12-16-epic-017-pre-freeze-probe-ratification-w1n1-and-local-verified-execution-scope).

This Epic runs immediately after completed `EPIC-016` and precedes [EPIC-018](EPIC-018.md), [EPIC-012](EPIC-012.md), and [EPIC-015](EPIC-015.md) (`EPIC-016 -> EPIC-017 -> EPIC-018 -> EPIC-012 -> EPIC-015`).

## Ordered tasks

| Order | Task | Outcome area | Dependency |
| --- | --- | --- | --- |
| 1 | [TASK-017-01](../tasks/EPIC-017/TASK-017-01.md) | Amend contracts, ADRs, and configuration schema for configurable single-port Tailscale delivery | EPIC-016 |
| 2 | [TASK-017-02](../tasks/EPIC-017/TASK-017-02.md) | Implement single-port opaque-sandbox renderer delivery for versions and drafts | TASK-017-01 |
| 3 | [TASK-017-03](../tasks/EPIC-017/TASK-017-03.md) | Deliver configurable port and Tailscale ON/OFF lifecycle, accurate doctor, and host HTTP diagnostics | TASK-017-02 |
| 4 | [TASK-017-04](../tasks/EPIC-017/TASK-017-04.md) | Unmask Reader and Draft delivery errors with mobile-readable diagnostics and recovery actions | TASK-017-03 |
| 5 | [TASK-017-05](../tasks/EPIC-017/TASK-017-05.md) | Execute real Tailscale, configurable-port, and mobile/desktop verification gate and close EPIC-017 | TASK-017-04 |

## Single-port architecture and diagnostics contract to implement

### 1. Single configurable port, legacy origin protection, and Tailscale ON/OFF

- One configurable port (`network.listener.port`, default `9270`, valid non-privileged TCP range) serves both local (`http://127.0.0.1:<port>`) and Tailscale remote (`https://<host>.ts.net:<port>`) traffic for management UI/API, published result directories, and unpublished draft previews.
- Turning Tailscale remote access ON or OFF requires only toggling the Tailscale remote setting (with the host's Tailnet HTTPS origin); `network.allowed_origins` is automatically reconciled before impact preview and revalidated at commit rather than requiring manual duplicate edits.
- Legacy profiles carrying `network.renderer_mappings`, `network.renderer_pool`, or external `:443` + `:9270` configurations open without data loss or startup failure; however, **permanent reservation protection for historically used renderer origins/ports** (frozen `9272..9273` and prior `origin-state/ledger.json` loopback/HTTPS origins) remains strictly enforced across `network.listener.port`, `--port` overrides, LaunchAgent migration, config plans, and restored profiles so management endpoints never inherit legacy authored browser storage or Service Workers.
- Existing macOS LaunchAgent plists that pinned `--port` have an explicit migration path, precedence rule (foreground vs. ephemeral `--port` vs. LaunchAgent), occupied-port recovery, Serve cutover (distinguishing persistent `tailscale serve --bg` from foreground execution), mandatory re-authentication on a new origin (no automatic credential carry-over), and rollback.
- `haeryong config plan` returns structured field-level validation diagnostics (JSON pointer, conflicting port/field, and concrete reason) consistently across HTTP and CLI.

### 2. Single-port response-enforced opaque-sandbox delivery (`1-A`) and Gul boundary

- Published versions render via ephemeral unguessable per-session capability path tokens (`/r/{session_token}/...`) and unpublished drafts render via `/rd/{session_token}/...` directly on the single configured port, eliminating new-delivery `renderer_mappings`, `renderer_pool` port binding, and `origin-state/ledger.json` Catch-22 deadlocks.
- Isolation is enforced at **both** the iframe attribute level (`<iframe sandbox="allow-scripts allow-forms allow-popups">`, omitting `allow-same-origin` and `allow-popups-to-escape-sandbox`) **and** the HTTP response level (`Content-Security-Policy: sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self' <registered-gul-origins>`, plus the frozen local Companion fixed origin `http://127.0.0.1:9271` exclusively for local Companion-bound render sessions and never remote or non-Companion sessions) across HTML and all other executable document formats (SVG, XHTML, XML, etc.). Direct top-level navigation to `/r/` or `/rd/` is safely deflected (non-executable response or credential-free logical Reader route), and management API CSP/CORS/auth policies remain strictly separated from content responses.
- `ViewerChannel` separates initial outbound `postMessage` target from `event.origin === "null"` inbound verification and binds registered parent, active session, exact logical page, one-time handshake, and document generation. Automatic `loader.js` injection and path handling separate physical capability URLs from logical result-directory `page_path`, stripping capability tokens from Copy link, new-window links, history, positions, saved context, and logs. Opening a logical Reader page in a new tab (`target="_blank"` / `Ctrl/Cmd+Click`) delegates from the frame to the **trusted parent shell** over `ViewerChannel` rather than iframe-side `window.open()`, so the new logical Reader tab runs unsandboxed with normal authentication while authored content cannot escape sandbox.
- Accepted D-08 personal-tool trade-offs: authored documents use relative URLs (`./`, matching `use-haeryong`) rather than root-relative `/assets/...`, and in-iframe `localStorage`/`IndexedDB` is unavailable. `TASK-017-01` runs a real-browser feasibility probe (relative ES modules, dynamic `import()`, relative `fetch()`, Classic/Module `Worker`, nested `stack-diagram`, concurrent versions/drafts) BEFORE freezing the contract; any `Worker` incompatibility escalates for explicit owner decision prior to `TASK-017-02`.
- `RenderSessionLease` discards a stored `Idempotency-Key` only on confirmed server Open non-acceptance (preserving keys on transport loss, non-JSON proxy errors, and `409 OPERATION_RECONCILIATION_REQUIRED`, and keeping Close retirement after initial Renew failure). Capability-token receipt, replay, backup, and restore rules forbid reactivating expired/revoked tokens.
- A four-environment policy matrix (`Haeryong local`, `Haeryong Tailscale`, `Gul local`, `Gul remote`) preserves [EPIC-014](EPIC-014.md) Gul's existing remote permission ceiling (published render sessions allowed remotely; draft render sessions, draft publish, config plan/commit disallowed; remote `error.details` projection ceiling preserved; registered Gul external shells remain usable without enabling Haeryong's own Tailscale management UI) and keeps frozen Companion local-only delivery intact.

### 3. Actionable error transparency and host observability

- Frontend Reader and Draft Preview classify errors by `(operation, status, code, reason, retryable, lifecycle)` instead of bare HTTP status, stopping the collapse of `401`, `403`, `404`, `409`, `410`, and `503` into `"이 문서를 더 이상 표시할 수 없습니다."`. Content iframe load/handshake failures stay distinct from server-confirmed API errors, unobserved HTTP statuses/request IDs are never fabricated, and non-sensitive `status`, `error.code`, `details.reason`, and `request_id` appear directly on mobile screens.
- `haeryong doctor --json` separates `configured`, `bound`, `local_delivery`, `remote_verified`, and `not_tested` states (catching OFF+stale Serve, ON+missing Serve, and wrong upstream) instead of reporting static syntax alone.
- Bare or invalid `haeryong auth sessions` subcommands fail locally with exit-code-2 usage guidance (`use auth sessions list|revoke`) before authentication or network calls rather than falling through to `FEATURE_NOT_READY`.
- Outermost HTTP middleware assigns one `request_id` shared across earliest `Host`/`Origin` rejections and all downstream handlers; default macOS LaunchAgent and foreground logs emit scrubbed non-sensitive HTTP rejection diagnostics (`status`, `code`, `reason`, `request_id`, route pattern, ingress class — zero tokens, cookies, capability path secrets, raw Host/path/query, or freeform sensitive strings).

## Preserved invariants

- Default `ai.enabled: false` with zero provider calls in canonical tests.
- Frozen `desktop/` Companion (local-only delivery compatibility only; add no Companion features).
- Immutable published snapshots, explicit Review/Revisit/Notes/Lifecycle boundaries, and `EPIC-016` three-layer race-enabled test guards (Go `unit` + FakeClock, pure in-memory Go `integration`, Python black-box E2E, separate real-browser and real-Tailscale gates).
- Zero SQLite schema changes unless strictly required and approved; zero public Internet/Funnel exposure.

## Exit gate

All five member Tasks and their original assertions (`T-017-01-01` through `T-017-05-07`) must be `done` and independently reviewed. The canonical 4-stage `make test` gate, updated browser/E2E harnesses, `validate_docs.py`, and the **four-tier real-environment verification suite** (`TASK-017-05`, separating local `390×844` viewport, real Tailscale desktop HTTPS, actual separate-device Tailnet mobile browser, and background resume/reconnect) must pass with honest scope recording via the [Epic gate template](../templates/epic-gate.md), followed by Master overall acceptance. Per [execution-protocol.md](../execution-protocol.md), if Tier 3 separate-device mobile hardware is not observed, `TASK-017-05` and this Epic gate remain **`blocked`** unless Master explicitly approves a recorded scope reduction/waiver marking Tier 3 `unverified`.
