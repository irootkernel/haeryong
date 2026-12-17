---
id: "EPIC-017"
type: "epic"
title: "Single-port configurable local and Tailscale runtime, isolated delivery, and actionable diagnostics"
status: "done"
depends_on: ["EPIC-016"]
completion_requires: ["TASK-017-01","TASK-017-02","TASK-017-03","TASK-017-04","TASK-017-05"]
---

# EPIC-017: Single-port configurable local and Tailscale runtime, isolated delivery, and actionable diagnostics

## Goal

Make Haeryong genuinely usable across local macOS and private Tailscale desktop/mobile browsers on **one configurable listening port** (`network.listener.port`, default `9270`) controlled by a simple **Tailscale ON/OFF** setting, eliminating the unscalable per-version `network.renderer_mappings` requirement, the local-versus-remote `origin-state/ledger.json` Catch-22 deadlock, frontend error masking on mobile browsers, and host-side diagnostic blind spots.

All five ordered Tasks (`TASK-017-01` through `TASK-017-05`), whole-Epic cross-Task integration remediation (`5f82732`), and the parallel E2E `F12SearchProbe` timing fix (`b24aa04`) are `done` and independently reviewed ([epic-017-single-port-tailscale-gate.md](../testing/epic-017-single-port-tailscale-gate.md)). The canonical 4-stage `make test` gate passed `exit 0` (`36/36` parallel `-n 4` E2E, `SC20` `n=127` concurrent reads), Master verified live single-port Tailscale + physical mobile viewing on `https://karl-mbp-m5-pro.tailda92d7.ts.net:9270`, and Master granted overall acceptance on `2026-12-17` with honestly recorded residual verification limits. AI remains off by default (`ai.enabled: false`).

## Detailed SOT

[Canonical Outcomes](#canonical-outcomes) promote the durable single-port runtime architecture, diagnostics contract, verified boundaries, recorded limits, and downstream handoff map to [EPIC-018](EPIC-018.md) after approved sole-consumer retirement of the temporary `EPIC-017` execution dossier.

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

## Canonical Outcomes

- **Accepted member and integration commits (`128532fc..b24aa04c`, 5/5 Tasks `done`)**:
  - [TASK-017-01](../tasks/EPIC-017/TASK-017-01.md) (`41baf5ad4c423fc9b92afd4a58ae72f0aa135753`): Chrome 159 pre-freeze feasibility probe, Master `W1 + N1` ratification & local-verified scope direction in [decisions.md](../decisions.md#owner-execution-direction-2026-12-16-epic-017-pre-freeze-probe-ratification-w1n1-and-local-verified-execution-scope), amended [ADR-006](../adr/ADR-006.md) & [ADR-010](../adr/ADR-010.md), six normative contracts, machine schema/contract extensions, and [single-port-contracts.md](../testing/single-port-contracts.md).
  - [TASK-017-02](../tasks/EPIC-017/TASK-017-02.md) (`9dce7cd35f57932323c4dff955ccbc02e92a9e8d`): Single-port opaque-sandbox renderer (`/r/{token}/`, `/rd/{token}/`, `/__haeryong/loader.js`), dual iframe + HTTP CSP isolation across HTML/SVG/XHTML/XML, `data-haeryong-session` + SHA-256 `session_proof` handshake binding, N1 nested iframe hydration (`stack-diagram`), trusted-parent logical new-tab opening, 5-case `RenderSessionLease`, frozen Companion `desktop/readerfacade` draft Close recovery, 4-environment Gul/Companion matrix, and [single-port-renderer.md](../testing/single-port-renderer.md).
  - [TASK-017-03](../tasks/EPIC-017/TASK-017-03.md) (`8391b18e51f9cf6f7240190cb4fc7f3520154ada`): Configurable `network.listener.port` + Tailscale ON/OFF `allowed_origins` auto-reconciliation, legacy profile migration without data loss, permanent historical renderer-origin reservation & `origin_ledger_binding` enforcement, LaunchAgent `--port` migration/rollback & stdout/stderr log wiring, RFC 6901 field-level `config plan` errors, 5-state `haeryong doctor --json`, exit-code-2 `haeryong auth sessions`, outermost `request_id` + single scrubbed 1:1 `RejectionLog`, and [single-port-lifecycle-diagnostics.md](../testing/single-port-lifecycle-diagnostics.md).
  - [TASK-017-04](../tasks/EPIC-017/TASK-017-04.md) (`b1d48a473c27664811cfe5e7c571637436cac9a3`): Composite `(operation, status, code, reason, retryable, lifecycle)` Reader/Draft delivery error classifier, observed-only `ApiError` diagnostics & secret scrubbing, mobile `390×844` overflow-free `<DeliveryErrorCard>`, standalone `401` `prepareReconnect()` (no bounce loop), `409` reconciliation `Lookup(K)` resume, Gul `routeBase` `NavigationContext` & pre-call remote Draft guard (`host-contract.d.ts` 0-byte diff preserved), and [reader-error-diagnostics.md](../testing/reader-error-diagnostics.md).
  - [TASK-017-05](../tasks/EPIC-017/TASK-017-05.md) (`f415341acd82fe7e2d2aa92e43bc189a7e5505ee`, cross-Task integration remediation `5f8273254ef1a41aef787b5f9331fd869c735e82`, and `F12SearchProbe` E2E timing fix `b24aa04c6cc6156e4109decff55de542eb1acd90`): assembled 4-stage `make test` (`exit 0`, `36/36` parallel `-n 4` E2E, `SC20` `n=127` concurrent reads), `661/661` frontend unit tests, reproducible `frontend/check_build.py` (`consumable 1.0.0`, `sha256:86132320...`), `desktop` `-race`+`vet` `3/3`, Chrome 159 harnesses (`check_cockpit_renderer.py`, `check_cockpit_screens.py`, `check_private_ingress.py --single-port-local`), 4-stage local/Tier-1 verification, whole-Epic Herdr Codex `VERDICT: APPROVE` & `EE.EPIC-017.continuous` evaluation, Master live Tailscale + physical mobile viewing confirmation on `https://karl-mbp-m5-pro.tailda92d7.ts.net:9270`, and [epic-017-single-port-tailscale-gate.md](../testing/epic-017-single-port-tailscale-gate.md).
- **Accepted boundaries, trade-offs, and recorded limits (Master overall acceptance 2026-12-17)**:
  - Accepted D-08 opaque-sandbox trade-offs: relative `./` URLs, unavailable in-iframe `localStorage`/`IndexedDB`, and `W1` (direct-URL `new Worker('./...')` and Module Workers disallowed; Classic `Blob` Worker + `importScripts` and `N1` nested `stack-diagram` iframe hydration work natively).
  - Preserved invariants: SQLite `SchemaRevision = 31` unchanged, `ai.enabled: false` default (zero provider calls in canonical tests), frozen `desktop/` Companion untouched for new features, `frontend/src/client/host-contract.d.ts` byte-identical, and zero `tailscale serve` host mutations by agents.
  - Honest recorded limits (`TASK-007-06` checkbox honesty preserved on `T-017-05-01`..`06`): Master verified live Tailscale + physical mobile content viewing directly on `https://karl-mbp-m5-pro.tailda92d7.ts.net:9270` after upgrading the local binary from `5f82732` (with live `schema_revision 29 -> 31` migration and `haeryong doctor --json` reporting `remote_verified: pass` / `serve_mapping_verified`); the scripted live-Tailscale `check_private_ingress.py` leg, full formal Tier-3/Tier-4 matrix (e.g., scripted port-change cutover/rollback and background lease-expiry over live Tailscale), live macOS `launchctl bootstrap` port-migration rehearsal, and Safari (`safaridriver`) remain honestly recorded as `not_run` / `unverified` in [epic-017-single-port-tailscale-gate.md](../testing/epic-017-single-port-tailscale-gate.md).
  - Sole-consumer execution dossier `docs/todo/TODO-EPIC-017-single-port-tailscale.md` (which carried observational Sorage Handoff provenance `a5972e6a-ea1b-418b-a62d-854be47c626b` and `93a6f78e-2139-41ad-8433-52966294109d`) is retired under this closeout, handing off cleanly to [EPIC-018](EPIC-018.md) (UI/UX redesign and unified Draft Reader).
