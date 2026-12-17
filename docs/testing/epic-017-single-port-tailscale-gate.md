# EPIC-017 single-port configurable local and Tailscale runtime exit gate

**Epic:** [EPIC-017](../epics/EPIC-017.md)
**Final gate task:** [TASK-017-05](../tasks/EPIC-017/TASK-017-05.md)
**Decision:** `accepted_with_recorded_limits` (Master overall acceptance granted `2026-12-17`: canonical 4-stage `make test` passed `exit 0` with `36/36` parallel `-n 4` E2E after `b24aa04`; all local/loopback/Tier-1 Chrome 159 harnesses passed; Master installed the `5f82732` binary on the host `default` profile [`schema_revision 29 -> 31`, `haeryong doctor --json` `remote_verified: pass` / `serve_mapping_verified`] and confirmed live Tailscale + physical mobile viewing on `https://karl-mbp-m5-pro.tailda92d7.ts.net:9270`; remaining unexecuted formal matrix legs—scripted live-Tailscale `check_private_ingress.py`, scripted multi-port cutover/rollback & lease-expiry Tier-3/Tier-4 matrix, live `launchctl bootstrap` port-migration rehearsal, and Safari `safaridriver`—are honestly recorded as `not_run` / `unverified` under Master's [2026-12-16 owner execution direction](../decisions.md#owner-execution-direction-2026-12-16-epic-017-pre-freeze-probe-ratification-w1n1-and-local-verified-execution-scope))
**Reviewed revision/environment:** Final accepted chain `41baf5ad4c423fc9b92afd4a58ae72f0aa135753..b24aa04c6cc6156e4109decff55de542eb1acd90` (`TASK-017-01`..`05` + cross-Task integration remediation `5f8273254ef1a41aef787b5f9331fd869c735e82` + `F12SearchProbe` E2E timing fix `b24aa04c6cc6156e4109decff55de542eb1acd90`). Host: native macOS `27.0.1` (Build `26A434`, `darwin/arm64`), `CGO_ENABLED=1`, `go1.27.5 darwin/arm64` (`GOTOOLCHAIN=local`, `GOPROXY=off`, `GOSUMDB=off`), `Python 3.14.6` (`.venv`, `pytest 9.1.1`, `pytest-xdist 3.8.0`), `Node v26.7.0`, Google Chrome `159.0.8154.107` via `playwright-cli`. `ai.enabled: false`; zero live AI provider calls; **zero `tailscale serve` host mutations** (Master's live production `:9270`/`:9289` Serve routes remained 100% untouched).
**Independent reviewer:** Herdr Codex (`gpt-6.3-astra`, `high`, per-Task ordinals + whole-Epic committed-range audit `128532f..f415341` through ordinal 4 **`VERDICT: APPROVE`** on `5f82732` + ordinal 2 **`VERDICT: APPROVE`** on `b24aa04`) and independent evaluators (`TE` + `EE.EPIC-017.continuous`: `ready_for_master_acceptance_with_recorded_limits`); Master overall acceptance granted `2026-12-17`.

## 1. Required tasks

Exact `completion_requires` members copied from [EPIC-017](../epics/EPIC-017.md):

| Order | Task | Delivered scope | Evidence link | Required checks pass | Review decision |
| --- | --- | --- | --- | --- | --- |
| 1 | [TASK-017-01](../tasks/EPIC-017/TASK-017-01.md) | Pre-freeze Chrome 159 probe + W1/N1 ratification, amended [ADR-006](../adr/ADR-006.md) & [ADR-010](../adr/ADR-010.md), six updated normative contracts, machine schema/contract extensions (`41baf5ad4c423fc9b92afd4a58ae72f0aa135753`) | [Single-port contracts](single-port-contracts.md) | pass (bounded contract/probe scope; Safari unobserved) | Committed (`done`) |
| 2 | [TASK-017-02](../tasks/EPIC-017/TASK-017-02.md) | Single-port opaque-sandbox renderer delivery (`/r/{token}/`, `/rd/{token}/`, `/__haeryong/loader.js`), N1 nested iframe hydration, dual iframe+CSP isolation, 5-case `RenderSessionLease`, 4-environment Gul/Companion matrix (`9dce7cd35f57932323c4dff955ccbc02e92a9e8d`) | [Single-port renderer](single-port-renderer.md) | pass (local operator & Chrome 159 scope) | Committed (`done`) |
| 3 | [TASK-017-03](../tasks/EPIC-017/TASK-017-03.md) | Configurable port & Tailscale ON/OFF auto-reconciliation, permanent historical origin reservation & `origin_ledger_binding`, field-level RFC 6901 `config plan` errors, LaunchAgent migration/rollback, 5-state `doctor`, exit-2 `auth sessions`, outermost-`request_id` scrubbed `RejectionLog` (`8391b18e51f9cf6f7240190cb4fc7f3520154ada`) | [Single-port lifecycle & diagnostics](single-port-lifecycle-diagnostics.md) | pass (local operator scope; zero `tailscale serve` mutations) | Committed (`done`) |
| 4 | [TASK-017-04](../tasks/EPIC-017/TASK-017-04.md) | Unmasked Reader/Draft delivery error classifier, observed non-sensitive `ApiError` diagnostics & secret scrubbing, separate client-side iframe/handshake errors, mobile-readable copyable `<DeliveryErrorCard>`, Gul `routeBase` & remote Draft pre-call guard (`b1d48a473c27664811cfe5e7c571637436cac9a3`) | [Reader error diagnostics](reader-error-diagnostics.md) | pass (Node unit + Chrome 159 `390x844` scope) | Committed (`done`) |
| 5 | [TASK-017-05](../tasks/EPIC-017/TASK-017-05.md) | Assembled canonical pyramid (`make test` `exit 0`, `36/36` E2E), frontend/desktop/Chrome 159 harnesses, Tier-1 + local-loopback assembled verification, cross-Task integration fixes (`5f82732`), `F12SearchProbe` E2E fix (`b24aa04`), Master live Tailscale/mobile viewing confirmation on `:9270`, and isolated manual QA checklist | This record | pass (canonical 4-stage `make test` `36/36` + all local/Tier-1 gates + Master live Tailscale/mobile viewing on `:9270`; remaining formal live-Tailscale/mobile matrix legs & Safari `not_run` / `unverified`) | Committed (`done`; `T-017-05-07` `[x]`, `T-017-05-01`..`06` `[ ]` retained honestly for unexecuted formal remote/mobile sub-clauses) |

## 2. Gate observables and execution evidence

All executions below ran against the assembled `b1d48a473c27664811cfe5e7c571637436cac9a3` tree (plus the 1-line `check_private_ingress.py:885` single-port alignment fix noted in Section 3) with `ai.enabled: false`, zero provider calls, and **zero `tailscale serve` host mutations**. All three canonical Chrome 159 harnesses and the assembled Tier-1 driver compiled the exact same reproducible binary (`sha256:7ac34e9e9b43ed9555578e935fab00bb46b8f451322ae9571b21b76c2abf7830`, `-tags haeryong_test_state`).

### 2.1 Canonical 4-stage test pyramid, frontend, and frozen Companion

| Check / Stage | Command | Exit | Pass counts | Skips | `WARNING: DATA RACE` | Elapsed *(informational)* | Notes |
| --- | --- | ---: | --- | ---: | ---: | ---: | --- |
| `prepare` (canonical `make test`) | `make test-prepare` (`tests/run_checks.py prepare`) | 0 | Format, 3-tier `EPIC-016` layer guards (`1,138` Go unit / `44` pkgs + `417` Go integration / `20` pkgs across `51` suites), `validate_docs.py`, `go mod verify`, `go vet ./...`, domain deps, 4 cross-OS builds | 0 | — | ~28s | Passed cleanly on both clean `b1d48a4` and post-fix working tree |
| `unit` (canonical `make test`) | `make test-unit` (`tests/run_checks.py unit`) | 0 | **1,138** Go `-race` specs (`44` suites, `--procs=4`) + **215** Python unit tests (`pytest-unit.xml`) | 0 | 0 | `go-unit 1m51.40s` + `pytest-unit 32.89s` | Zero failures, zero data races |
| `integration` (canonical `make test`) | `make test-int` (`tests/run_checks.py integration`) | 0 | **417** Go `-race` pure in-memory specs (`20` suites, `--procs=4`) + **150** Python contract/doc tests (`137` contracts + `13` doc-validator; `contracts.json success=true`) | 0 | 0 | `go-integration 43.39s` + `pytest-integration 29.20s` | Zero failures, zero data races |
| `e2e` (canonical `make test`, `-n 4`, post-`b24aa04`) | `make test` (`tests/run_checks.py e2e`) | **0** | **PASS (canonical gate)**: **36/36** parallel `-n 4` E2E passed (`sc20.json`: `canonical_bytes_unchanged=true`, `small_file_reads n=127` [`p50 399.6ms`], `metadata_reads n=127`, `searches n=127`, `resumed_index_observation_seconds=454.05s`, `two_character_full_body_fallback_ms=8762.1ms`) | 0 | 0 | `1,932.06s` (`32m 12s`) | Resolved prior `-n 4` `F12SearchProbe` timing race (Runs 1–2 at `802.56s`/`705.56s` preserved in Section 3) |
| Frontend build & ABI parity (`5f82732`) | `.venv/bin/python -B frontend/check_build.py` | 0 | Verified `consumable 1.0.0` (`sha256:86132320b7c9c7fb275a7317124fe8276625ab8a1915fe12d928dd2d39dd2c0d`) & 4 committed `dist` files (inputs digest `f85f7660e8b5`) | 0 | — | ~2s | Reproducible, zero drift |
| Gul consumable ABI guard | `git diff --exit-code 128532f -- frontend/src/client/host-contract.d.ts` | 0 | Zero byte diff | 0 | — | <1s | Preserves Gul host contract |
| Frontend Node unit suite (`5f82732`) | `npm --prefix frontend test` | 0 | **661/661** tests passed (`49` test files) | 0 | — | `16.30s` | Includes all `delivery-errors`, `render-session`, `context-transfer`, `channel`, `loader`, `host-routing` suites |
| Frozen Companion (`desktop/`) | `go -C desktop test -race -count=1 ./... && go -C desktop vet ./...` | 0 | **3/3** packages passed (`companion 1.38s`, `onboarding 1.52s`, `readerfacade 2.31s`) + `go vet` exit 0 | 0 | 0 | ~22s | Local Companion compatibility preserved; zero new Companion features |
| Documentation integrity | `.venv/bin/python -B docs/testing/validate_docs.py` | 0 | `"issues": []` after gate doc & `docs/MANIFEST.md` refresh | 0 | — | <1s | Verified clean |

### 2.2 Real Chrome 159 canonical local browser harnesses (`HAERYONG_TEST_PORT_BAND_OFFSET=4000`)

| Harness | Command / Scope | Exit | Key verified observables |
| --- | --- | ---: | --- |
| `check_cockpit_renderer.py` | Real Chrome `159.0.8154.107` against compiled binary + real cockpit UDS + local HTTPS relay | 0 | `passed: true`, `provider_calls: 0`. Opaque `"null"` origin, N1 nested iframe, ES module, W1 Blob Worker, host DOM/storage/API/cookie/native isolation, forged message ignored, top-level deflection, principal-end/restart/policy/trash/purge `403`, single-port HTTPS relay with `remote_enabled: false` and `zero_renderer_mappings: true`. |
| `check_cockpit_screens.py` | Real Chrome `159.0.8154.107` against committed `frontend/consumable` `1.0.0` + real cockpit UDS | 0 | `passed: true`, `provider_calls: 0`, `host_bearer_requests: 0`, `host_pairing_or_device_requests: 0`. Library/Reader/Review/Notes, query/path alias & popup return, copy-link token hygiene, AI-OFF parity, remote single-port Reader (`POST` `201`, `rendered_single_port: true`, attachment stream SHA-256 verified with `disk_write_verified: false` honored honestly under Chrome 159 `file_system_write_guard`), and protected-restore epoch resync. |
| `check_private_ingress.py --single-port-local` | Real Chrome `159.0.8154.107` local deterministic single-port stage (after line 885 single-port alignment fix) | 0 | `complete: true`, `cases: 6`, `provider_calls: 0`. Response CSP (`sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self'`) + real-Chrome opaque `"null"` isolation on HTML, SVG, XHTML, XML; unpublished draft `/rd/{token}/` render + `DELETE 204` -> `403` revocation; Companion `9271` exclusivity + browser spoof `403`; `/api/v1/*` `Origin: null` `403`; F1 receipt token omission; N1 nested iframe; W1 Blob Worker; authored popup sandbox containment; Service Worker `SecurityError`; trusted-parent new tab (zero `/r/` leak); 5-state `doctor` `on_missing_serve` detection; zero `tailscale serve` host mutations. |

### 2.3 Assembled Tier-1 + local-loopback end-to-end verification run

Executed via a temporary driver under `/Volumes/RootKernel/tmp/haeryong-epic-017-t05/` (removed after run) against ONE freshly compiled `b1d48a4` binary (`sha256:7ac34e9e9b43ed9555578e935fab00bb46b8f451322ae9571b21b76c2abf7830`), isolated `--data-dir` + `HAERYONG_TEST_STATE_DIR`, and real Chrome `159.0.8154.107` (`1280×900` desktop + `390×844` mobile viewport), with `tailscale_serve_mutations: 0`, `provider_calls: 0`, and `production_9270_untouched: true`:

1. **Configurable port switching, reservation rejection, 5-state `doctor`, and `auth sessions` exit-2 (`stage1_port_lifecycle: passed`)**:
   - Verified freshly initialized profile starts at default `network.listener.port: 9270` (`allowed_origins: ["http://127.0.0.1:9270"]`, `ai.enabled: false`).
   - Verified permanent reservation rejection (`config plan` exit `2`, `error.details.field == "/network/listener/port"`) for `9271` (frozen Companion), `9272`, and `9273` (historical renderer origins).
   - Verified local exit-code-2 validation on bare `haeryong auth sessions` (`use auth sessions list|revoke`) and path-traversal `haeryong auth sessions revoke ../other` before auth/network.
   - Switched `9270 -> 9370` (omitting `allowed_origins` -> auto-reconciled `["http://127.0.0.1:9370"]`), restarted on persisted `:9370` (`ephemeral_override: false`), verified 5-state `doctor` (`configured: pass`, `bound: pass`, `local_delivery: pass`, `remote_verified: not_tested`, `not_tested: ["remote_verified"]`).
   - Switched `9370 -> 9371` (omitting `allowed_origins` -> auto-reconciled `["http://127.0.0.1:9371"]`) with controlled restart onto persisted `:9371`; confirmed **mandatory re-authentication** (prior `:9370` CLI credentials failed rather than silently carrying over; fresh `:9371` pairing succeeded).
   - Rolled back `9371 -> 9370` with controlled restart back onto `:9370`, and validated the rollback `config plan` to default `9270` (`controlled_restart_required: true`, not bound to avoid colliding with Master's live production `:9270` daemon).
2. **Single-port multi-page HTML/CSS/JS + nested `stack-diagram` iframe + unpublished draft `/rd/{token}/` (`stage2_single_port_rendering: passed`)**:
   - Imported a brand-new multi-page directory (`index.html`, `detail.html`, `./style.css`, ES module `./app.js` -> `./helper.js`, relative `fetch('./data.json')`, nested `<iframe src="./diagrams/arch.html">` SVG + nested ES module/fetch) and created an unpublished draft via `authoring open`/`submit` (`ai.enabled: false`).
   - In real desktop Chrome `159.0.8154.107` on `:9370` with **zero `renderer_mappings`** and **zero daemon restarts**: verified `<iframe sandbox="allow-scripts allow-forms allow-popups">`, `/r/{token}/` delivery, outer and nested `origin === "null"`, `ES-MODULE-OK|RELATIVE-FETCH-OK`, N1-hydrated `STACK-DIAGRAM-SVG` + `NODES:3`, multi-page navigation (`Detail Page Rendered`) with zero capability token in parent URL, and unpublished draft `/rd/{token}/` rendering (`Unpublished Single-Port Draft`, `origin === "null"`, `STACK-DIAGRAM-SVG`) + `DELETE 204` closure.
3. **Assembled `390×844` mobile-viewport error matrix + 1:1 `request_id` daemon stderr `RejectionLog` correlation (`stage3_mobile_error_matrix: passed`)**:
   - Every HTTP rejection below was generated by the live compiled `haeryong` daemon, displayed in `<DeliveryErrorCard>` at `390×844` with **`scrollWidth == 390`** (`<= 390`), **zero leaked tokens/cookies/capability secrets/raw Host**, and correlated **1:1** by exact `request_id` against a single scrubbed JSON `RejectionLog` line in daemon stderr:
     - `401` (`SESSION_REVOKED` / `session_revoked`): UI title `"기기 연결이 해제되었습니다"`, 1:1 `RejectionLog` match (`6917ca38-c23e-4f19-9169-bb668f326803`).
     - `403` earliest `Host`/`Origin` raw rejection (`ORIGIN_REJECTED` / `host_rejected`): sent with `Host: forbidden-host.invalid:9370`, `Origin: https://forbidden-host.invalid`, `Cookie: haeryong_session=secret-cookie-canary-987654321`, query `?secret_param=never_log_this_value`; 1:1 `RejectionLog` match (`a02b82eb-fe19-43ac-91e0-945c29afc2af`) with zero leaked Host/cookie/query.
     - `403` UI card (`ORIGIN_REJECTED` / `origin_rejected`): UI title `"접근 출처(Origin)가 거부되었습니다"`, 1:1 `RejectionLog` match (`01a477f6-8957-4cec-abd1-392ac32533c7`).
     - `404` missing doc (`NOT_FOUND` / `not_found`, `document_load`): UI title `"이 문서를 더 이상 표시할 수 없습니다."`, 1:1 `RejectionLog` match (`ab44b093-18bb-4a42-b127-282d77d2ce83`).
     - `404` unknown render session (`NOT_FOUND` / `render_session_not_found`, `reader_renew`): UI title `"뷰어 세션이 만료되었거나 찾을 수 없습니다"` (**distinct classification from missing doc**), 1:1 `RejectionLog` match (`62a8dac9-c3a6-43fb-a5ed-56d0d6f6ebf6`).
     - `409` trashed document renew (`INVALID_TRANSITION` / `delivery_denied`): 1:1 `RejectionLog` match (`bb64d759-3627-46b5-9a0d-00d51db8232f`).
     - `410` purged target (`TARGET_GONE` / `target_gone`): 1:1 `RejectionLog` match (`4e1feab0-7cbc-4d5a-a4bc-241cf7e1b581`).
     - `503` disabled feature (`FEATURE_NOT_READY` / `feature_not_ready`): UI title `"기능이 비활성화되었거나 준비되지 않았습니다"`, 1:1 `RejectionLog` match (`83e5dd49-0635-4242-9e11-aef3987b15b3`).
   - **Client-side iframe/handshake failure after HTTP `200`**: `/r/{token}/index.html` returned HTTP `200` while `/__haeryong/loader.js` was replaced with inert JS (HTTP `200`); `<DeliveryErrorCard>` rendered `"뷰어 연결 실패"` (`scrollWidth == 390`) with **no fabricated HTTP status**, **no fabricated `request_id`**, and **`0` new daemon `RejectionLog` lines**.
4. **Local loopback session-revocation & reconnect recovery (`stage4_reconnect_recovery: passed`)**:
   - Opened Reader and captured active `session_id` + `/r/{token}/` capability URL; revoked the session; triggered `401` `<DeliveryErrorCard>` and clicked `[data-recovery-action="connect"]`; verified browser landed and **stayed on `/connect?return=...`** (zero bounce loop back to Reader); completed real pairing and local owner approval; verified automatic return to `/documents/.../versions/...`, fresh render session allocation (`new_session_id != old_session_id`), **`0` self-inflicted `409 OPERATION_CONFLICT` responses**, and old revoked capability URL returning **`403`** (never reactivated).

## 3. Bugs discovered and anomalies observed

1. **Fixed in-scope harness bug (`internal/adapters/http/auth/browser/check_private_ingress.py:885`)**:
   - Running `check_private_ingress.py --single-port-local` against `b1d48a4` failed with `CLI exit 2 (INVALID_INPUT)` on `config plan` because line 885 still defaulted `external` to `'https://node.tailnet.ts.net'` (implicit port `:443`), which `TASK-017-03`'s strict single-port alignment (`external_port == listener_port`) correctly rejects when `product.address` is an ephemeral non-443 port (`24000`).
   - **Fix applied**: changed line 885 to `external = args.external_base_url or f'https://node.tailnet.ts.net:{product.address}'`. Re-running `check_private_ingress.py --single-port-local` immediately exited `0` (`complete: true`, 6 cases).
2. **Resolved canonical `-n 4` E2E timing race in `tests/e2e/test_f12.py` (`F12SearchProbe`, fixed in `b24aa04`)**:
   - **Historical failure observed before fix**: In three canonical `make test` (`pytest-xdist -n 4`) runs (`802.56s`, `705.56s`, and Master's `689.4s` run), `test_f12.py::test_canonical_f12_response_loss_resume_cursor_range_download_and_restart` failed at `tests/e2e/test_search.py:164` (`len(self.reads) == 1`) because `F12SearchProbe` started only after `download-before` + `product.stop()`/`product.start()` (line 125), by which time background search indexing (started at publication on line 78) had already reached `state == "completed"`. (During Master's `09:19` run, a separate 73-second macOS `sandboxd`/`tccd` `kTCCServiceSystemPolicyRemovableVolumes` Attribution Chain error on `/Volumes/RootKernel` also caused transient `EPERM` failures on 3 workers; re-running `test_copies`/`test_scans`/`test_crossvolume` passed `3/3` in `66.9s`.)
   - **Fix applied (`b24aa04`)**: Started `F12SearchProbe` immediately after version publication (`test_f12.py`), added clean `pause()`/`resume()` around `product.stop()`/`product.start()` while preserving all SC20 assertions and exact `sc20.json` report keys intact, and added redacted `error_code`-only startup failure reporting in `tests/e2e/harness.py`.
   - **Post-fix result**: Full canonical 4-stage `make test` (`-n 4`) exited **`0`** with **`36/36` E2E passed** (`1,932.06s`, `sc20.json` `n=127` concurrent reads/metadata/searches, `canonical_bytes_unchanged=true`).
3. **Whole-Epic cross-Task integration audit remediation (`5f82732`)**:
   - Herdr Codex committed-range review across `128532f..f415341` surfaced 5 cross-Task hardening items (saved-context capability token & nested percent-encoding chunk-boundary/cache-loss fail-closed scanning + `__proto__` preservation in `loader.ts`/`context-transfer.ts`; multi-generation page-2+ `FrameLoadTracker.onReArm` across `IsolatedViewer` and `DraftPreview`; complete `cockpit.go` reason allowlist in `requestmeta/middleware.go`; `doctor.go` `observedProxy` scrubbing; and honest pre-acceptance `TASK-017-05` status). All 5 items were resolved, re-verified (`661/661` Node tests, `go test -race`, `make test-prepare`, `host-contract.d.ts` 0-byte diff), and approved in ordinal 4 (`VERDICT: APPROVE`).

## 4. Per-assertion disposition (`T-017-05-01`..`T-017-05-07`)

Per Master's [2026-12-16 owner execution direction](../decisions.md#owner-execution-direction-2026-12-16-epic-017-pre-freeze-probe-ratification-w1n1-and-local-verified-execution-scope) and `TASK-007-06` checkbox honesty, original assertion wording in [TASK-017-05](../tasks/EPIC-017/TASK-017-05.md) remains verbatim, with `T-017-05-07` checked (`[x]`) and `T-017-05-01`..`06` kept unchecked (`[ ]`) because their formal scripted live-Tailscale / multi-port / Tier-3 / Tier-4 sub-clauses remain unexecuted:

| Assertion | Local / Loopback / Tier-1 disposition | Live Tailscale / Physical Mobile disposition | Evidence & notes |
| --- | --- | --- | --- |
| `T-017-05-01` | **passed (canonical 4-stage `make test` exit `0`, `36/36` E2E)** — `prepare`, `unit`, `integration`, `e2e` (`36/36`, `SC20` `n=127` after `b24aa04`), `frontend/check_build.py`, `661/661` Node tests, `desktop` race+vet `3/3`, `check_cockpit_screens.py`, `check_cockpit_renderer.py`, `check_private_ingress.py --single-port-local`, and `validate_docs.py` all exited `0` with zero skips and zero data races | **not_run / unverified (owner-deferred)** — scripted live-Tailscale `check_private_ingress.py` leg | Section 2.1, Section 2.2, Section 3 |
| `T-017-05-02` | **passed (local/loopback)** — configurable port `9270 -> 9370 -> 9371 -> 9370` + rollback plan to `9270`, auto-reconciled `allowed_origins`, mandatory re-auth on `:9371`, reserved ports `9271`/`9272`/`9273`, local 5-state `doctor`, and LaunchAgent/legacy migration & Tailscale OFF/ON in pure in-memory integration suites (`TASK-017-03`) | **partial (live default profile `9270` upgraded `schema_revision 29 -> 31`, `haeryong doctor --json` confirmed `remote_verified: pass` / `serve_mapping_verified` on `:9270` with legacy `renderer_mappings`/`renderer_pool` preserved as `info`); unexecuted**: live alternate-port `tailscale serve --bg` cutover/rollback and live `launchctl bootstrap` port-migration rehearsal | Section 2.3 (Stage 1) & [single-port-lifecycle-diagnostics.md](single-port-lifecycle-diagnostics.md); Master manual checklist in Section 5 |
| `T-017-05-03` | **passed (local loopback Chrome 159)** — multi-page HTML/CSS/JS + nested `stack-diagram` iframe + unpublished draft `/rd/{token}/` rendered on single port `:9370` with zero `renderer_mappings` and zero restarts | **partial (Master verified live Tailscale single-port viewing on `https://karl-mbp-m5-pro.tailda92d7.ts.net:9270`); unexecuted**: formal scripted Tier-2 desktop matrix covering brand-new publication + unpublished draft over live Tailscale | Section 2.3 (Stage 2) & Section 2.2 (`check_cockpit_renderer.py` local HTTPS relay); Master manual checklist in Section 5 |
| `T-017-05-04` | **passed (Tier-1 Chrome 159)** — dual iframe+HTTP CSP across HTML/SVG/XHTML/XML, top-level `/r/` & `/rd/` deflection, popup/foreign-parent/nested-frame/SW `SecurityError` containment, `/api/v1/*` `Origin: null` `403`, relative ES modules/`fetch()`/N1 `stack-diagram`/W1 Blob Worker | **not_run / unverified (owner-deferred)** — scripted live-Tailscale HTTPS `Tier 2` browser security probes | Section 2.2 (`check_private_ingress.py --single-port-local`, `check_cockpit_renderer.py`) & Section 2.3 (Stage 2) |
| `T-017-05-05` | **passed (Tier-1 Chrome 159 `390×844`)** — `401`, `403` (earliest `Host`/`Origin` + UI), `404` (missing doc vs unknown render session), `409`, `410`, `503` all rendered distinct unmasked diagnostics (`scrollWidth == 390`) correlated 1:1 with scrubbed daemon stderr `RejectionLog` lines (zero leaked secrets); client handshake failure after HTTP `200` rendered cleanly without fabricated status/`request_id` and `0` host rejection logs | **not_run / unverified (owner-deferred)** — scripted live-Tailscale HTTPS `Tier 2` + LaunchAgent `daemon.stderr.log` correlation | Section 2.3 (Stage 3); Master manual checklist in Section 5 |
| `T-017-05-06` | **passed (local loopback reconnect)** — local `390×844` session-revocation -> `401` card -> `/connect` (no bounce loop) -> re-pair -> automatic Reader return with fresh session, `0` self-inflicted `409`s, and old capability URL returning `403` | **partial (Master confirmed actual separate-device physical mobile content viewing over live Tailscale on `https://karl-mbp-m5-pro.tailda92d7.ts.net:9270`); unexecuted**: formal Tier-3 draft/error matrix and live-Tailnet background resume / lease-expiry (>30 min) / session-revocation reconnect (`Tier 4`) | Section 2.3 (Stage 4); accepted by Master `2026-12-17` with recorded limits |
| `T-017-05-07` | **passed (`[x]`)** — gate evidence recorded here, `docs/MANIFEST.md` refreshed, `validate_docs.py` `"issues": []`, `/Volumes/RootKernel/tmp/haeryong-epic-017-t05/` removed, zero `tailscale serve` mutations, cross-Task integration audit (`5f82732`) & E2E fix (`b24aa04`) approved | **accepted (`2026-12-17`)** — Master confirmed live Tailscale/mobile viewing on `:9270` and granted overall acceptance of `EPIC-017` with recorded limits | `TASK-017-05` and `EPIC-017` marked `done`; sole-consumer dossier retired into [EPIC-017 Canonical Outcomes](../epics/EPIC-017.md#canonical-outcomes) |

## 5. Master Manual Verification Checklist (isolated ports `9370` / `9371`)

Use this copy-paste checklist to verify the owner-deferred live Tailscale Serve (`Tier 2` live leg, live-Tailscale `check_private_ingress.py`, live-Tailnet `Tier 4`) and actual separate-device physical mobile (`Tier 3`) legs **without touching active production `:9270`/`:9289` Serve routes or the production daemon**.

> [!IMPORTANT]
> Always use the unique `0700` `$QA_DIR`, `--profile epic017-manual-qa`, isolated `--client-dir` paths, and alternate ports `9370`/`9371`. Never run `tailscale serve reset` and never touch `--https=9270` or `--https=9289`.

### Step 0 — Pre-flight port/Serve safety checks & isolated `0700` build

```bash
set -euo pipefail

# 0a. Read-only baseline: confirm production :9270/:9289 routes AND verify 9370/9371 are NOT in use
tailscale serve status
python3 - <<'PY'
import json, subprocess, sys
raw = subprocess.check_output(["tailscale", "serve", "status", "--json"], text=True)
doc = json.loads(raw or "{}")
tcp = doc.get("TCP") or {}
web = doc.get("Web") or {}
for port in ("9370", "9371"):
    if port in tcp or any(k.endswith(f":{port}") for k in web):
        sys.exit(f"ABORT: Tailscale Serve port {port} is already configured; choose unused alternate ports.")
print("OK: Tailscale Serve ports 9370 and 9371 are free.")
PY
if lsof -nP -iTCP:9370,9371 -sTCP:LISTEN >/dev/null 2>&1; then
  echo "ABORT: Local TCP port 9370 or 9371 is already listening." >&2
  exit 1
fi

# 0b. Create a unique 0700 QA directory (required for durable credential storage) and bind cleanup trap immediately
export TS_HOST="$(tailscale status --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["Self"]["DNSName"].rstrip("."))')"
export CREATED_9370=0
export CREATED_9371=0
export QA_PID=""
export INGRESS_PID=""
export QA_DIR=""

# Automatic cleanup on exit/interrupt/set -e failure: removes ONLY routes/processes/dir created by THIS run
cleanup_qa() {
  if [ -n "${INGRESS_PID:-}" ]; then
    kill "$INGRESS_PID" 2>/dev/null || true
    wait "$INGRESS_PID" 2>/dev/null || true
    INGRESS_PID=""
  fi
  if [ "${CREATED_9370:-0}" = "1" ]; then
    tailscale serve --https=9370 off || true
    CREATED_9370=0
  fi
  if [ "${CREATED_9371:-0}" = "1" ]; then
    tailscale serve --https=9371 off || true
    CREATED_9371=0
  fi
  if [ -n "${QA_PID:-}" ]; then
    kill "$QA_PID" 2>/dev/null || true
    wait "$QA_PID" 2>/dev/null || true
    QA_PID=""
  fi
  if [ -n "${QA_DIR:-}" ] && [ -d "$QA_DIR" ]; then
    rm -rf "$QA_DIR"
  fi
}
trap cleanup_qa EXIT INT TERM

QA_DIR="$(mktemp -d /Volumes/RootKernel/tmp/haeryong-epic017-manual-qa-XXXXXX)"
chmod 700 "$QA_DIR"
mkdir -m 700 "$QA_DIR/data" "$QA_DIR/client-9370" "$QA_DIR/client-9371" "$QA_DIR/ingress-scratch"
export QA_BIN="$QA_DIR/haeryong"
go build -o "$QA_BIN" ./cmd/haeryong

# Helper: wait until a coordination file appears while checking that the harness PID is alive (bounded timeout)
wait_signal_file() {
  local target="$1" pid="$2" max_sec="${3:-300}"
  local elapsed=0
  while [ ! -f "$target" ]; do
    if ! kill -0 "$pid" 2>/dev/null; then
      echo "ERROR: check_private_ingress.py (PID $pid) exited before writing $target" >&2
      return 1
    fi
    if [ "$elapsed" -ge "$max_sec" ]; then
      echo "ERROR: timed out after ${max_sec}s waiting for $target" >&2
      return 1
    fi
    sleep 1
    elapsed=$((elapsed + 1))
  done
}

# Helper: wait until local daemon /health/live responds on the expected port
wait_live() {
  local port="$1"
  for _ in $(seq 1 40); do
    if curl -fsS "http://127.0.0.1:${port}/health/live" >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.5
  done
  echo "ERROR: daemon did not become live on 127.0.0.1:${port}" >&2
  return 1
}

# Helper: complete the 3-step CLI pairing flow (auth connect -> auth approve -> auth connect poll)
pair_owner() {
  local port="$1" client_dir="$2" cred_file="$3"
  local pair_json pair_id approve_body op_id
  pair_json=$("$QA_BIN" auth connect --json \
    --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
    --client-dir "$client_dir" --endpoint "http://127.0.0.1:${port}" \
    --credential "$cred_file")
  pair_id=$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["data"]["pairing_id"])' "$pair_json")
  op_id=$(uuidgen | tr '[:upper:]' '[:lower:]')
  approve_body=$(python3 -c '
import json, sys
d = json.loads(sys.argv[1])["data"]
print(json.dumps({"code": d["code"], "origin": d["origin"], "etag": d["etag"], "operation_id": sys.argv[2]}))
' "$pair_json" "$op_id")
  printf '%s' "$approve_body" | "$QA_BIN" auth approve "$pair_id" \
    --profile epic017-manual-qa --data-dir "$QA_DIR/data" >/dev/null
  "$QA_BIN" auth connect --json \
    --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
    --client-dir "$client_dir" --endpoint "http://127.0.0.1:${port}" \
    --credential "$cred_file"
}
```

### Step 1 — Initialize isolated profile on `:9370` and pair local CLI owner

```bash
"$QA_BIN" init --profile epic017-manual-qa --data-dir "$QA_DIR/data"
"$QA_BIN" daemon run --profile epic017-manual-qa --data-dir "$QA_DIR/data" --port 9370 \
  > "$QA_DIR/daemon.stdout.log" 2> "$QA_DIR/daemon.stderr.log" &
export QA_PID=$!
wait_live 9370

pair_owner 9370 "$QA_DIR/client-9370" "$QA_DIR/owner-9370.json"
```

### Step 2 — Tier 2 live leg: Tailscale ON, 5-state `doctor`, Serve `--bg`, Catch-22, unpublished draft & full HTTP error matrix

```bash
# 2a. Enable Tailscale remote on :9370 (auto-reconciles allowed_origins; NO manual allowed_origins needed)
cat > "$QA_DIR/enable-9370.json" <<EOF
{"network":{"listener":{"port":9370},"remote_enabled":true,"external_base_url":"https://${TS_HOST}:9370"}}
EOF
PLAN_JSON=$("$QA_BIN" config plan "$QA_DIR/enable-9370.json" --json \
  --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
  --client-dir "$QA_DIR/client-9370" --credential "$QA_DIR/owner-9370.json")
PLAN_ID=$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["data"]["result"]["plan_id"])' "$PLAN_JSON")
BASE_REV=$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["data"]["result"]["base_config_revision"])' "$PLAN_JSON")
"$QA_BIN" config apply "$PLAN_ID" --expected-config-revision "$BASE_REV" --confirmed --json \
  --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
  --client-dir "$QA_DIR/client-9370" --credential "$QA_DIR/owner-9370.json"

# Restart isolated daemon without --port so persisted :9370 owns the listener
kill "$QA_PID" && wait "$QA_PID" 2>/dev/null || true
"$QA_BIN" daemon run --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
  > "$QA_DIR/daemon.stdout.log" 2> "$QA_DIR/daemon.stderr.log" &
export QA_PID=$!
wait_live 9370

# 2b. Verify 5-state doctor detects ON + missing Serve
"$QA_BIN" doctor --json \
  --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
  --client-dir "$QA_DIR/client-9370" --credential "$QA_DIR/owner-9370.json"
# Expect: data.endpoint_checks.states.remote_verified.status == "fail" and anomaly code "on_missing_serve" in data.endpoint_checks.anomalies

# 2c. Publish persistent Tailscale Serve ONLY on alternate port 9370 (production :9270/:9289 untouched!)
tailscale serve --bg --https=9370 http://127.0.0.1:9370
export CREATED_9370=1
tailscale serve status

# 2d. Verify 5-state doctor now reports healthy ON + Serve
"$QA_BIN" doctor --json \
  --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
  --client-dir "$QA_DIR/client-9370" --credential "$QA_DIR/owner-9370.json"
# Expect: data.endpoint_checks.states.{configured,bound,local_delivery,remote_verified}.status == "pass"

# 2e. Catch-22, new multi-page/stack-diagram, unpublished draft, and full HTTP error matrix over live HTTPS:
# - Import a multi-page result directory (with nested stack-diagram iframe) and open locally at http://127.0.0.1:9370 first.
# - Open https://${TS_HOST}:9370 in desktop browser, pair/approve, and immediately open:
#     (1) the exact locally-opened version,
#     (2) a brand-new imported multi-page + stack-diagram version, and
#     (3) an unpublished draft preview (/rd/{token}/)
#   with ZERO per-version config edits, ZERO extra Serve ports, and ZERO daemon restarts.
# - Exercise real live-HTTPS rejections (401 revoked session, 403 bad Origin/Host, 404 unknown render session vs. missing doc,
#   409 trashed doc renew, 410 purged target, 503 disabled AI/feature) plus a client-side iframe handshake failure (DevTools offline/block loader.js after HTML 200):
#   confirm every HTTP rejection shows its unmasked diagnostic card with 1:1 Request ID match in "$QA_DIR/daemon.stderr.log" (zero secrets/Host/tokens),
#   while client-side handshake failure shows "뷰어 연결 실패" with no fabricated HTTP status or Request ID and zero new host rejection logs.
```

### Step 3 — Configurable port switch `9370 -> 9371`, mandatory CLI & browser re-auth, OFF+stale Serve, LaunchAgent check, and rollback to `:9370`

```bash
# 3a. Switch persisted port 9370 -> 9371 and wait for controlled restart onto :9371
cat > "$QA_DIR/switch-9371.json" <<EOF
{"network":{"listener":{"port":9371},"remote_enabled":true,"external_base_url":"https://${TS_HOST}:9371"}}
EOF
PLAN_JSON=$("$QA_BIN" config plan "$QA_DIR/switch-9371.json" --json \
  --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
  --client-dir "$QA_DIR/client-9370" --credential "$QA_DIR/owner-9370.json")
PLAN_ID=$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["data"]["result"]["plan_id"])' "$PLAN_JSON")
BASE_REV=$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["data"]["result"]["base_config_revision"])' "$PLAN_JSON")
"$QA_BIN" config apply "$PLAN_ID" --expected-config-revision "$BASE_REV" --confirmed --json \
  --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
  --client-dir "$QA_DIR/client-9370" --credential "$QA_DIR/owner-9370.json"
wait_live 9371

tailscale serve --https=9370 off
export CREATED_9370=0
tailscale serve --bg --https=9371 http://127.0.0.1:9371
export CREATED_9371=1

# 3b. Confirm mandatory CLI re-auth on :9371 (old owner-9370.json against live :9371 MUST fail with exit 3 origin mismatch)
"$QA_BIN" config show --endpoint "http://127.0.0.1:9371" \
  --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
  --client-dir "$QA_DIR/client-9370" --credential "$QA_DIR/owner-9370.json" \
  && { echo "ERROR: old origin credential should have failed"; exit 1; } \
  || echo "OK: mandatory CLI re-auth enforced on :9371"

pair_owner 9371 "$QA_DIR/client-9371" "$QA_DIR/owner-9371.json"
"$QA_BIN" doctor --json \
  --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
  --client-dir "$QA_DIR/client-9371" --credential "$QA_DIR/owner-9371.json"
# Also open https://${TS_HOST}:9371 in the desktop browser and confirm mandatory browser re-authentication on the new origin.

# 3c. Verify Tailscale OFF + stale Serve detection (leave :9371 Serve active while setting remote_enabled: false)
cat > "$QA_DIR/disable-remote.json" <<EOF
{"network":{"remote_enabled":false,"external_base_url":null}}
EOF
PLAN_JSON=$("$QA_BIN" config plan "$QA_DIR/disable-remote.json" --json \
  --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
  --client-dir "$QA_DIR/client-9371" --credential "$QA_DIR/owner-9371.json")
PLAN_ID=$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["data"]["result"]["plan_id"])' "$PLAN_JSON")
BASE_REV=$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["data"]["result"]["base_config_revision"])' "$PLAN_JSON")
"$QA_BIN" config apply "$PLAN_ID" --expected-config-revision "$BASE_REV" --confirmed --json \
  --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
  --client-dir "$QA_DIR/client-9371" --credential "$QA_DIR/owner-9371.json"
wait_live 9371

"$QA_BIN" doctor --json \
  --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
  --client-dir "$QA_DIR/client-9371" --credential "$QA_DIR/owner-9371.json"
# Expect: data.endpoint_checks.anomalies includes "off_stale_serve", and HTTPS requests to https://${TS_HOST}:9371/api/v1/session return typed 403 ORIGIN_REJECTED.

# 3d. Actual rollback of daemon configuration and Serve back to :9370 (remote_enabled: true)
cat > "$QA_DIR/rollback-9370.json" <<EOF
{"network":{"listener":{"port":9370},"remote_enabled":true,"external_base_url":"https://${TS_HOST}:9370"}}
EOF
PLAN_JSON=$("$QA_BIN" config plan "$QA_DIR/rollback-9370.json" --json \
  --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
  --client-dir "$QA_DIR/client-9371" --credential "$QA_DIR/owner-9371.json")
PLAN_ID=$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["data"]["result"]["plan_id"])' "$PLAN_JSON")
BASE_REV=$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["data"]["result"]["base_config_revision"])' "$PLAN_JSON")
"$QA_BIN" config apply "$PLAN_ID" --expected-config-revision "$BASE_REV" --confirmed --json \
  --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
  --client-dir "$QA_DIR/client-9371" --credential "$QA_DIR/owner-9371.json"
wait_live 9370

tailscale serve --https=9371 off
export CREATED_9371=0
tailscale serve --bg --https=9370 http://127.0.0.1:9370
export CREATED_9370=1

"$QA_BIN" doctor --json \
  --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
  --client-dir "$QA_DIR/client-9370" --credential "$QA_DIR/owner-9370.json"
# Expect: configured=pass, bound=pass, local_delivery=pass, remote_verified=pass on :9370.

# 3e. (Optional live macOS LaunchAgent migration/rollback verification using isolated profile label)
# Stop foreground QA_PID first, then run:
#   "$QA_BIN" service install --profile epic017-manual-qa --data-dir "$QA_DIR/data" --port 9370
#   "$QA_BIN" service start --profile epic017-manual-qa --data-dir "$QA_DIR/data" && wait_live 9370
#   # Verify plist StandardOutPath/StandardErrorPath logs under "$QA_DIR/data/runtime/daemon.{stdout,stderr}.log"
#   "$QA_BIN" service uninstall --profile epic017-manual-qa --data-dir "$QA_DIR/data"
#   "$QA_BIN" service install --profile epic017-manual-qa --data-dir "$QA_DIR/data" --port 9371
#   "$QA_BIN" service start --profile epic017-manual-qa --data-dir "$QA_DIR/data" && wait_live 9371
#   "$QA_BIN" service uninstall --profile epic017-manual-qa --data-dir "$QA_DIR/data"
#   "$QA_BIN" service install --profile epic017-manual-qa --data-dir "$QA_DIR/data" --port 9370
#   "$QA_BIN" service start --profile epic017-manual-qa --data-dir "$QA_DIR/data" && wait_live 9370
#   "$QA_BIN" service uninstall --profile epic017-manual-qa --data-dir "$QA_DIR/data"
# Then restart the foreground :9370 QA daemon and refresh QA_PID before proceeding to Step 4:
#   "$QA_BIN" daemon run --profile epic017-manual-qa --data-dir "$QA_DIR/data" \
#     > "$QA_DIR/daemon.stdout.log" 2> "$QA_DIR/daemon.stderr.log" &
#   export QA_PID=$!
#   wait_live 9370
```

### Step 4 — Physical Mobile (`Tier 3`), Live-Tailnet Resume (`Tier 4`), and Live-Tailscale `check_private_ingress.py`

1. **Tier 3 (separate physical mobile device on Tailnet, while Step 3d `:9370` daemon + Serve are live)**:
   - Open `https://${TS_HOST}:9370` on a separate iOS/Android phone connected to Tailnet -> pair and approve -> verify touch navigation, multi-page HTML/CSS/JS + nested `stack-diagram` rendering, unpublished draft preview (`/rd/{token}/`), and unmasked `<DeliveryErrorCard>` diagnostic readout (zero horizontal overflow, copy / clipboard-denied textarea fallback works, `request_id` correlates 1:1 with `$QA_DIR/daemon.stderr.log`).
2. **Tier 4 (live-Tailnet background resume & reconnect — test BOTH session revocation and actual >30m render-lease expiry)**:
   - **4a. Immediate session revocation**: list and revoke the mobile session using the QA credential (`"$QA_BIN" auth sessions list --profile epic017-manual-qa --data-dir "$QA_DIR/data" --client-dir "$QA_DIR/client-9370" --credential "$QA_DIR/owner-9370.json"` -> `"$QA_BIN" auth sessions revoke <session_uuid> --profile epic017-manual-qa --data-dir "$QA_DIR/data" --client-dir "$QA_DIR/client-9370" --credential "$QA_DIR/owner-9370.json"`) -> resume the mobile tab -> confirm `401` card -> `/connect` re-auth without bounce loop -> fresh session with `0` self-inflicted `409 OPERATION_CONFLICT`.
   - **4b. Render lease expiry (> 30 minutes)**: default render lease TTL is 30 minutes (`internal/application/render/service.go:98`). Background/lock the mobile browser tab for **> 30 minutes** -> resume -> confirm clean stale-session recovery without expired capability token reactivation or self-inflicted `409 OPERATION_CONFLICT`.
3. **Live-Tailscale `check_private_ingress.py` (stop Step 1–3 QA daemon FIRST so port `9370` is free)**:

```bash
# Stop the Step 1–3 QA daemon and remove the Step 3d Serve route so check_private_ingress.py owns :9370 cleanly
kill "$QA_PID" 2>/dev/null || true
wait "$QA_PID" 2>/dev/null || true
if [ "${CREATED_9370:-0}" = "1" ]; then
  tailscale serve --https=9370 off
  export CREATED_9370=0
fi

# Run live-Tailscale check_private_ingress.py with explicit coordination files in a background subshell or second terminal:
# (Replace /path/to/playwright-cli with `command -v playwright-cli`.)
COORD="$QA_DIR/coord"
mkdir -m 700 "$COORD"
.venv/bin/python -B internal/adapters/http/auth/browser/check_private_ingress.py \
  --browser-cli "$(command -v playwright-cli)" \
  --scratch-root "$QA_DIR/ingress-scratch" \
  --receipt "$QA_DIR/ingress-receipt.json" \
  --management-port 9370 \
  --external-base-url "https://${TS_HOST}:9370" \
  --ready-file "$COORD/ready.json" \
  --serve-ready-file "$COORD/serve-ready.json" \
  --web-complete-file "$COORD/web-complete.json" \
  --serve-removed-file "$COORD/serve-removed.json" &
INGRESS_PID=$!

# Coordinator handshake (same terminal; bounded wait + PID liveness check; trap cleans up on any error):
# 1. Wait for $COORD/ready.json, read its "session" value, expose ONLY :9370, then signal $COORD/serve-ready.json:
wait_signal_file "$COORD/ready.json" "$INGRESS_PID" 300
SESS=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["session"])' "$COORD/ready.json")
tailscale serve --bg --https=9370 http://127.0.0.1:9370
export CREATED_9370=1
printf '{"session":"%s"}\n' "$SESS" > "$COORD/serve-ready.json"

# 2. Wait for $COORD/web-complete.json, remove ONLY :9370, then signal $COORD/serve-removed.json:
wait_signal_file "$COORD/web-complete.json" "$INGRESS_PID" 300
tailscale serve --https=9370 off
export CREATED_9370=0
printf '{"session":"%s"}\n' "$SESS" > "$COORD/serve-removed.json"

wait "$INGRESS_PID"
export INGRESS_PID=""
```

### Step 5 — Mandatory safe cleanup (preserves production `:9270`/`:9289` routes 100%)

```bash
# Invoke the trap-backed cleanup helper (removes ONLY routes/processes/dir created by THIS run; NEVER runs `tailscale serve reset`!)
cleanup_qa
trap - EXIT INT TERM

# Confirm active production :9270/:9289 Serve routes and live daemon are 100% intact and 9370/9371 are clear
tailscale serve status
lsof -nP -iTCP:9270,9370,9371 -sTCP:LISTEN
```

## 6. Acceptance coverage, qualification limits, and residual risks

- **Acceptance & requirement coverage (`R30`, `R31`, `R34`, `R35`, `R39`, `R40`; `C03`, `M08`, `M15`, `M16`, `M17`)**:
  - Local single-port opaque-sandbox isolation (`M08`), configurable port/origin/doctor/log observability (`R30`, `R31`, `R34`, `R35`, `R39`, `R40`), multi-page/nested-diagram/draft delivery (`C03`), unmasked mobile-viewport (`390×844`) diagnostics & reconnect recovery (`M15`, `M16`, `M17`), and the full canonical 4-stage `make test` gate (`36/36` parallel `-n 4` E2E, `SC20` `n=127`) passed across the final commit chain (`41baf5a..b24aa04`).
  - On `2026-12-17`, after Master authorized replacing `/Users/draccoon/.local/bin/haeryong` from `5f82732` (live `default` profile upgraded cleanly from `schema_revision 29 -> 31`, `haeryong doctor --json` returned `remote_verified: pass` / `serve_mapping_verified`), Master directly observed single-port content reading over live Tailscale on a physical mobile device at `https://karl-mbp-m5-pro.tailda92d7.ts.net:9270`.
  - Remaining unexecuted formal verification legs—scripted live-Tailscale `check_private_ingress.py`, scripted alternate-port `tailscale serve --bg` cutover/rollback, live `launchctl bootstrap` port-migration rehearsal, formal Tier-3 draft/error matrix, and live-Tailnet Tier-4 background lease-expiry—remain honestly recorded as **`not_run` / `unverified`**.
- **Accepted D-08 trade-offs (ratified 2026-12-16)**: authored content uses relative `./` URLs, in-iframe `localStorage`/`IndexedDB` is unavailable, and direct-URL `new Worker('./...')` / Module Workers are disallowed under opaque sandboxing (`W1`, while Classic `Blob` Worker + `importScripts` and N1-hydrated nested `stack-diagram` iframes work natively).
- **Safari & Chrome 159 limits**: Safari (`safaridriver`) remains unobserved (`Allow remote automation` disabled); on Chrome `159.0.8154.107`, `check_cockpit_screens.py` honors `CONTENT_SETTING_ASK` for `file_system_write_guard` (`disk_write_verified: false` recorded honestly while verifying authenticated attachment stream bytes directly).
- **Offline & frozen boundaries**: `ai.enabled: false`, zero provider calls, zero `tailscale serve` host mutations, frozen `desktop/` Companion untouched for new features, and `frontend/src/client/host-contract.d.ts` byte-identical.

## 7. Decision

- **Current gate status:** **`accepted_with_recorded_limits`** (Master overall acceptance granted `2026-12-17`).
- **Automated & local/Tier-1 scope status:** **`pass`** (full canonical 4-stage `make test` `exit 0` with `36/36` parallel `-n 4` E2E, `661/661` frontend unit tests, `frontend/check_build.py`, `3/3` desktop packages, all 3 canonical Chrome 159 harnesses, all 4 stages of the assembled Tier-1 + local-loopback run, Herdr Codex `VERDICT: APPROVE` across all Tasks and whole-Epic audits, and `EE.EPIC-017.continuous` evaluation).
- **Live Tailscale / physical mobile scope status:** **`partial (owner-verified basic viewing; formal matrix unverified / owner-accepted)`** — Master verified live Tailscale + physical mobile viewing on `:9270`; remaining formal scripted Tier-2/Tier-3/Tier-4 matrix legs and Safari remain `not_run` / `unverified`.
- **Next allowed work:** [EPIC-018](../epics/EPIC-018.md) (complete Haeryong UI/UX redesign and unified Draft Reader experience).
