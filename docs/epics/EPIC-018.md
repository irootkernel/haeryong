---
id: "EPIC-018"
type: "epic"
title: "Gul-native UI and single-gateway backend readiness"
status: "done"
depends_on: ["EPIC-017"]
completion_requires: ["TASK-018-01","TASK-018-02"]
---

# EPIC-018: Gul-native UI and single-gateway backend readiness

## Goal

Deliver the backend metadata projections, deterministic draft entry-page precedence, single-gateway remote Draft API and enforcement contract, and surface-neutral owned skill needed for Gul to own all Aquarium UIs natively behind a single external Tailscale port while Haeryong runs local-only (`network.remote_enabled: false`) and prepares to focus on [EPIC-012](EPIC-012.md) (Wiki Manager).

All standalone Haeryong UI redesign, visual prototype, SPA route, and multi-tier mobile visual QA work previously scoped here is retired from Haeryong and owned natively by Gul under the [2026-12-17 owner amendment](../decisions.md#owner-amendment-2026-12-17-gul-single-ui-ownership-single-external-gateway-and-narrowed-epic-018-readiness).

This Epic is **Completed** after actual Master overall acceptance on 2026-12-18 across [TASK-018-01](../tasks/EPIC-018/TASK-018-01.md) (`7bcd9ffecfe6b1cd2b48d6a005754d0013d32051`), [TASK-018-02](../tasks/EPIC-018/TASK-018-02.md) (`d3c191daec41f12f58371b539be356393782bd80`), and Whole-Epic Validation remediation (`330c696c633edf13491a909db5b36a194826b4d3`). Its sole-consumer execution dossier (`TODO-EPIC-018-gul-readiness.md`) has been retired after promotion into [Canonical Outcomes](#canonical-outcomes); AI remains off by default.

## Detailed SOT

Durable cross-task contracts, Gul producer contract pins, verification limits, and downstream handoff ownership originally tracked in the retired sole-consumer dossier (`TODO-EPIC-018-gul-readiness.md`) are promoted into [Canonical Outcomes](#canonical-outcomes) and [epic-018-gul-readiness-gate.md](../testing/epic-018-gul-readiness-gate.md).

## Entry gate and execution order

This Epic runs immediately after completed [EPIC-017](EPIC-017.md#canonical-outcomes) (`ff385c134b8043204b7fc3328c55bf789717b000`) and immediately ahead of [EPIC-012](EPIC-012.md) and [EPIC-015](EPIC-015.md) (`EPIC-017 -> EPIC-018 -> EPIC-012 -> EPIC-015`).

Under the [2026-12-17 owner amendment](../decisions.md#owner-amendment-2026-12-17-gul-single-ui-ownership-single-external-gateway-and-narrowed-epic-018-readiness), Master explicitly waived waiting on a prior Gul shared-specification commit while Gul completes `INIT-06`: both Tasks execute independently offline inside Haeryong, and Haeryong delivers final post-`EPIC-018` contract digests to Gul at closeout.

## Ordered tasks

| Order | Task | Outcome area | Dependency |
| --- | --- | --- | --- |
| 1 | [TASK-018-01](../tasks/EPIC-018/TASK-018-01.md) | Add `DraftView` metadata projection, locked `default_page` precedence, `POST /api/v1/drafts/{id}/reject`, and Gul single-gateway remote enforcement | EPIC-017 |
| 2 | [TASK-018-02](../tasks/EPIC-018/TASK-018-02.md) | Neutralize owned skill to `v1.4.1`, verify headless/Companion/cockpit gates, and publish Gul producer contract record | TASK-018-01 |

## Scope and architectural contract

### 1. Backend `DraftView` metadata projection and deterministic `default_page` precedence (`TASK-018-01`)
- Project optional `title` (`json:"title,omitempty"`) and `default_page` (`json:"default_page,omitempty"`) onto `DraftView` from `Draft.Metadata` with **zero SQLite schema migration** (retaining schema revision `31`).
- Compute `DraftView.ETag` **prior to** populating `Title` and `DefaultPage` so existing `If-Match` validators and `draft-files` cursors remain byte-identical across upgrade.
- Enforce deterministic `default_page` precedence through a shared non-symlink ordinary-HTML validation helper matching `render/drafts.go:41-47`:
  - `drafts replace`: valid author-supplied `content.default_page` > root `index.html` > first alphabetical `.html`/`.htm` > omitted.
  - `authoring submit` (create) and `generation` (no author metadata supplied): root `index.html` > first alphabetical `.html`/`.htm` > omitted.

### 2. Dedicated remote-eligible reject endpoint, `Aquarium-Origin` hygiene, and generic `!op.Remote` enforcement (`TASK-018-01`)
- Add **`POST /api/v1/drafts/{id}/reject`** (`id: "post-drafts-id-reject"`, `class: "action"`, `remote: true`, `actor: "either"`, `requires: "features.drafts"`, `idempotency: "key-required"`, `outcome_lookup: "operation-outcome"`, `body: "json"` [closed `{}`], `response: "json"` [`200 OK` `DraftView`], `preconditions: [{"in": "header", "name": "If-Match"}]`, `request_headers: ["If-Match"]`), using the exact same `owner or current draft.write scope + draft If-Match` authorization as `PATCH /api/v1/drafts/{id}` (never `draft.publish`).
- Keep `PATCH /api/v1/drafts/{id}` strictly `remote: false` so `operation-manifest/v1` keeps its closed `OP_FIELDS` schema and single boolean `remote` flag.
- Promote remote Gul (`Aquarium-Origin: remote`, independent of `network.remote_enabled == false`) eligibility across:

| Remote Gul (`Aquarium-Origin: remote`) | Operations |
| --- | --- |
| **Allowed (`remote: true`)** | Existing remote reads/personal-state/published `/r/` render sessions + **Draft Preview** (`POST /api/v1/drafts/{id}/render-sessions`, `/renew`, `DELETE` serving `/rd/{token}/...`), **`POST /api/v1/drafts/{id}/publish`**, and **`POST /api/v1/drafts/{id}/reject`** |
| **Denied (`403 FORBIDDEN`, `remote: false`)** | Generically enforced for **every** `op.Remote == false` operation on the cockpit socket before body/precondition parsing: `PATCH /api/v1/drafts/{id}`, `POST /api/v1/contexts`, `uploads*`, `imports`, `configuration*`, `sessions*`, `providers`, `admin_config`, `shell_origins`, `render-principal-end`, etc. (Gul daemon-internal calls such as `render-principal-end` omit `Aquarium-Origin: remote` and run as local cockpit calls) |

- Reject duplicate or malformed `Aquarium-Origin` headers on all non-discovery cockpit routes with `400 INVALID_REQUEST`.
- Formalize Haeryong's single-port opaque-sandbox proxy contract for Gul's single external gateway (`/r/`, `/rd/`, `/__haeryong/loader.js`) in normative contracts and ADRs, and verify Haeryong's own boundary properties via opt-in `check_cockpit_renderer.py`.

### 3. Surface-neutral owned skill `v1.4.1`, Companion/web non-regression, and Gul producer delivery (`TASK-018-02`)
- Neutralize `skills/use-haeryong/SKILL.md` (lines `63` and `109-110`, clarifying remote `preview`/`publish`/`reject` vs. Mac-local `replace`/`import` and removing hardcoded Haeryong-only web URL coupling), bump to `1.4.1`, and sync all current tests and docs without altering historical `EPIC-014` evidence, Aquarium interface set `1.4.0`, or `~/.agents/skills/`.
- Keep `frontend/`, `internal/webassets/`, and frozen `desktop/` completely untouched (`git diff --exit-code ff385c1 -- frontend internal/webassets desktop`, byte-identical `host-contract.d.ts`), and verify frozen Companion draft-preview compatibility offline via `cd desktop && go test ./readerfacade/...` (`M14` facade-compatibility contribution only; pinned Wails/OS/WebView matrix remains `unverified`).

## Preserved invariants

- Zero SQLite schema migrations (stays at schema revision `31`).
- `ai.enabled: false` default (with `features.drafts: true` usable independently).
- Frozen `desktop/` Companion (zero new features).
- `EPIC-016` six-component bans across all Go `unit` and Go `integration` tests.
- Historical `EPIC-017` evidence and interim Haeryong web UI + `EPIC-017` Tailscale switch remain intact until `EPIC-015` retires them.
- Zero mutation of `~/.agents/skills/` and zero changes to the sibling `gul` repository.

## Exit gate

Both ordered Tasks (`TASK-018-01` and `TASK-018-02`) and all their observable assertions (`T-018-01-01..05`, `T-018-02-01..05`) pass and receive independent review:
1. Canonical 4-stage `make test` (`prepare` including `go vet ./...`, `unit`, `integration`, `e2e`) exits `0` with zero skips and zero data races.
2. `python3 -B frontend/check_build.py`, `git diff --exit-code ff385c1 -- frontend internal/webassets desktop`, `cd desktop && go test ./readerfacade/...`, and `python3 -B docs/testing/validate_docs.py` all exit `0`.
3. Separate opt-in real-Chrome fixture evidence from `check_cockpit_renderer.py` verifies Haeryong's single-port `/r/`, `/rd/`, and `/__haeryong/loader.js` boundary under `network.remote_enabled == false`.
4. Assembled gate evidence and reproducible Gul Producer Contract Delivery Record (`commit SHA`, `schema.json`, `operation-manifest.json`, `response-sensitivity.json`, and `use-haeryong` `1.4.1` SHA-256 digests) are recorded in `docs/testing/epic-018-gul-readiness-gate.md`, with explicit real-Gul (`TASK-015-05`), pinned Wails matrix (`M14`), and managed-host skill-copy sync limits stated honestly.
5. Master grants overall acceptance, Canonical Outcomes are promoted, the sole-consumer dossier is retired cleanly, and [EPIC-012](EPIC-012.md) opens next.

## Canonical Outcomes

*Accepted final record (`status: "done"` after Whole-Epic Validation `herdr-review` `APPROVE`, `EE.EPIC-018.continuous` `pass`, Master overall acceptance on 2026-12-18, and approved sole-consumer retirement of `TODO-EPIC-018-gul-readiness.md`).*

- **Delivered member work, validation remediation, and Gul Producer Contract Delivery Record ([epic-018-gul-readiness-gate.md](../testing/epic-018-gul-readiness-gate.md))**:
  - [TASK-018-01](../tasks/EPIC-018/TASK-018-01.md) (`7bcd9ffecfe6b1cd2b48d6a005754d0013d32051`, `done`): optional `title` and `default_page` projection on `DraftView` with pre-projection `ETag` byte-identity (`SQLite rev 31` unchanged), shared deterministic `default_page` validation/precedence across replace/create/generate, dedicated remote-eligible `POST /api/v1/drafts/{id}/reject` (`owner` or current `draft.write` scope + draft `If-Match`; `PATCH /api/v1/drafts/{id}` stays `remote: false`), strict single-value `Aquarium-Origin` (`400 INVALID_REQUEST`) and generic `!op.Remote` (`403 FORBIDDEN`) enforcement unlocking remote Gul draft `/rd/` preview, publish, and reject under `network.remote_enabled: false`, synced normative contracts/ADRs, and extended opt-in `check_cockpit_renderer.py`.
  - [TASK-018-02](../tasks/EPIC-018/TASK-018-02.md) (`d3c191daec41f12f58371b539be356393782bd80`, `done`): surface-neutralized `skills/use-haeryong/SKILL.md` (`v1.4.1`, `23951` bytes, `sha256:25370d6479f92503354f162246f2ca8338bc5103358bbfed0ba8c61e6ea0ab22`) returning canonical IDs and separating remote-eligible `preview`/`publish`/`POST /api/v1/drafts/{id}/reject` from Mac-local-only `replace`/`import`, synced current tests/docs/`CHANGELOG.md` (`Unreleased` only), canonical 4-stage `make test` (`exit 0`, `1,147` Go unit + `216` Py unit + `417` Go int + `150` Py int + `36/36` E2E, `0` skips, `0` data races), zero-diff `frontend/`/`internal/webassets/`/`desktop/` guard (`ff385c1`), byte-identical `frontend/check_build.py` (`consumable 1.0.0`, `sha256:86132320...`), offline `desktop/readerfacade` race test (`2.34s`, `0` races), final-binary Chrome 159 `check_cockpit_renderer.py` (`binary_sha256: a5e75853...`, `passed: true`, `provider_calls: 0`), and conversation-only post-`EPIC-018` Sorage Handoff drafts.
  - **Whole-Epic Validation remediation (`330c696c633edf13491a909db5b36a194826b4d3`)**: batched NFC `default_page` fallback scans across short `Store.Write` transactions (`WEV-01`, `1,148` Go unit specs), added pure in-memory `Label("integration")` `T-018-01-02` coverage (`WEV-02`, `418` Go integration specs), and aligned member records; confirmed `APPROVE` (0 findings) in ordinal-2 `herdr-review` (`codex / gpt-6.3-astra / high`) and `pass` in `EE.EPIC-018.continuous`.
- **Reproducible Gul producer contract pins (`7bcd9ff` / `d3c191d` / `330c696`)**:
  - `tests/contracts/schema.json` (`288536` bytes): `sha256:ad0b1d769f2dbaa7bf6cb4ef92101a61f438ae9aef4d634b5ab824c7f9328b91`
  - `tests/contracts/operation-manifest.json` (`72595` bytes): `sha256:55afde5ab36f3fce476fd06111689a3a90ee921bc9456aaf115bf0857c7bb6ff`
  - `tests/contracts/response-sensitivity.json` (`34819` bytes): `sha256:0925edb704cc6ae680b008ddf93ba22c900173c50bfd1976194215d173abe288` (includes additive `action_projections` for `post-drafts-id-reject` alongside `126` `read_projections`)
  - `skills/use-haeryong/SKILL.md` (`v1.4.1`, `23951` bytes): `sha256:25370d6479f92503354f162246f2ca8338bc5103358bbfed0ba8c61e6ea0ab22`
- **Explicitly retained qualification limits**:
  - Real Gul binary observation remains owned by [TASK-015-05](../tasks/EPIC-015/TASK-015-05.md).
  - `M14` receives offline `desktop/readerfacade` compatibility contribution only while the pinned Wails/OS/WebView matrix remains `unverified`.
  - Managed-host `~/.agents/skills/` copies require host-side sync to `1.4.1` because Haeryong never mutates `~/.agents/skills/` or `~/.claude/skills/`.
  - Existing `EPIC-017` Tailscale switch and interim trusted web UI remain preserved until [EPIC-015](../epics/EPIC-015.md) retires them; [EPIC-012](EPIC-012.md) opens next.
