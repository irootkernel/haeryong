# TODO-EPIC-017: Single-Port Configurable Tailscale Runtime & Diagnostics Execution Dossier

**Sole consumer:** [EPIC-017](../epics/EPIC-017.md) (temporary execution integration map; retire after `EPIC-017` acceptance and promotion to Canonical Outcomes).  
**Planning authority:** [2026-12-16 Owner Amendment](../decisions.md#owner-amendment-2026-12-16-single-port-configurable-tailscale-runtime-actionable-diagnostics-and-complete-ui-redesign).

## Observational User Feedback Provenance

Sorage Handoffs from `aquarium` observed during real `v0.1.0` macOS + Tailscale mobile usage (informational inputs only; grant zero repository authority):

- `a5972e6a-ea1b-418b-a62d-854be47c626b` — `[UX/Architecture Feedback] Tailscale Remote Reading Blocked by Per-Version Sticky Renderer Mappings`
- `93a6f78e-2139-41ad-8433-52966294109d` — `[Bug & UX Feedback] Mobile/Tailscale Reader Masks 401/403/409 Errors Behind Generic "Document Unavailable" Screen`

## Verified Root Causes to Eliminate

1. **Per-version sticky mapping & Catch-22 deadlock**: Opening a version locally reserves a `renderer_pool` (`9281..9288`) port in `origin-state/ledger.json`. `config plan` forbids `renderer_mappings[].upstream` from overlapping `renderer_pool`, while `origins.MappingAvailable` rejects any mapping whose port differs from the version's existing ledger port. Meanwhile `haeryong doctor` and `query.RemoteVersionRendererSupported` check static syntax without consulting `ledger.json`, causing false `supported: true` before failing at `render-sessions`.
2. **Error masking & leaked `Idempotency-Key`**: `renderDeliveryRefused` (`frontend/src/viewer/render-session.ts`) and `ReaderScreen` (`frontend/src/app/screens/reader.tsx`) collapse HTTP `401/403/404/409/410` into `"이 문서를 더 이상 표시할 수 없습니다."` and discard `status`, `error.code`, `details.reason`, and `request_id`. Failed `renderSessionOpen` calls leave their staged `Idempotency-Key` in `localStorage`, risking self-inflicted `409 OPERATION_CONFLICT` on retry.
3. **Host diagnostic blind spots**: `config plan` returns bare `INVALID_REQUEST` without JSON pointer/conflicting-port details; bare `haeryong auth sessions` falls through to `FEATURE_NOT_READY` instead of usage guidance for `list|revoke`; default macOS LaunchAgent lacks structured non-sensitive HTTP rejection logs.

## Cross-Task Technical Checklist

| Seam | Owning Task | Key Invariant |
| --- | --- | --- |
| Schema, ADRs, browser probe & Gul policy matrix | [TASK-017-01](../tasks/EPIC-017/TASK-017-01.md) | Pre-freeze real-browser probe (ES module, dynamic import, `fetch`, Classic/Module `Worker`, nested `stack-diagram`, concurrent versions/drafts); response-level CSP `sandbox` + `frame-ancestors` (omitting `allow-same-origin` & `allow-popups-to-escape-sandbox`, allowing local Companion `http://127.0.0.1:9271` strictly for local Companion sessions); parent-delegated new-tab logical Reader links; permanent historical renderer-origin reservation (`ledger.json` + `9272..9273`); 4-environment Gul/Haeryong policy matrix; `docs/contracts/authentication.md` & token receipt/replay/restore rules; `config-default.json` == `defaults.json`. |
| Single-port response-sandbox delivery & harnesses | [TASK-017-02](../tasks/EPIC-017/TASK-017-02.md) | `/r/{session_token}/...` & `/rd/{session_token}/...` with response CSP `sandbox` (including local Companion `http://127.0.0.1:9271` session scope) + top-level deflection; `loader.js` & physical-vs-logical path separation + trusted-parent new-tab logical Reader open; `origin === "null"` `MessageChannel` binding; strict failed-open `Idempotency-Key` discard table; Gul & Companion local-only parity; migrate `check_cockpit_screens.py`, `check_cockpit_renderer.py`, `check_private_ingress.py` (local), `test_cockpit.py`. |
| Port/Tailscale lifecycle, LaunchAgent & host logs | [TASK-017-03](../tasks/EPIC-017/TASK-017-03.md) | Auto-reconciled `allowed_origins` (pre-preview & commit), legacy `:443`+`:9270` & open-plan migration, LaunchAgent fixed `--port` migration + precedence + re-auth + rollback, persistent `--bg` vs foreground `tailscale serve` guidance, field-level HTTP/CLI `config plan` errors, 5-state `doctor`, pre-auth bare `auth sessions` usage, outermost `request_id` + scrubbed host logs (`401`/`403`/`404`/`409`/`410`/`503`); migrate `test_copies.py` & `test_stage_c_unattended.py` for legacy `renderer_mappings` removal and pre/post-restore 5-state `doctor` expectations. |
| Frontend composite error classification | [TASK-017-04](../tasks/EPIC-017/TASK-017-04.md) | `(operation, status, code, reason, retryable, lifecycle)` table; distinguish client-side iframe handshake failure (no fabricated status or host rejection log expected) from server-confirmed API rejections; never fabricate status/`request_id`; preserve `401` diagnostics at shell level; Gul `403` host recovery (no `/connect`). |
| Four-tier real Tailscale + mobile gate | [TASK-017-05](../tasks/EPIC-017/TASK-017-05.md) | Separate (1) local `390×844` viewport, (2) real Tailscale desktop HTTPS, (3) separate-device Tailnet mobile browser (`blocked` if unobserved unless Master approves recorded scope waiver), (4) background resume/reconnect; include negative top-level/popup/foreign-parent/SW security probes, LaunchAgent port switch + rollback, and real-Tailscale `check_private_ingress.py`. |

## Preserved Constraints

- `ai.enabled: false` default; zero provider calls in canonical tests.
- Frozen `desktop/` Companion (compatibility fixes only, no new Companion features).
- Strict `EPIC-016` 6-component bans in Go `unit` and `integration`.
- No public Internet or Tailscale Funnel exposure.
