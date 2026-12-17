---
id: "EPIC-018"
type: "epic"
title: "Gul-native UI and single-gateway backend readiness"
status: "in_progress"
depends_on: ["EPIC-017"]
completion_requires: ["TASK-018-01","TASK-018-02"]
---

# EPIC-018: Gul-native UI and single-gateway backend readiness

## Goal

Deliver the backend metadata projections, deterministic draft entry-page precedence, single-gateway remote Draft API and enforcement contract, and surface-neutral owned skill needed for Gul to own all Aquarium UIs natively behind a single external Tailscale port while Haeryong runs local-only (`network.remote_enabled: false`) and prepares to focus on [EPIC-012](EPIC-012.md) (Wiki Manager).

All standalone Haeryong UI redesign, visual prototype, SPA route, and multi-tier mobile visual QA work previously scoped here is retired from Haeryong and owned natively by Gul under the [2026-12-17 owner amendment](../decisions.md#owner-amendment-2026-12-17-gul-single-ui-ownership-single-external-gateway-and-narrowed-epic-018-readiness).

This Epic is in progress: [TASK-018-01](../tasks/EPIC-018/TASK-018-01.md) is `done` under delegated member acceptance, [TASK-018-02](../tasks/EPIC-018/TASK-018-02.md) remains next, and AI remains off by default.

## Detailed SOT

[EPIC-018 Gul backend and contract readiness dossier](../todo/TODO-EPIC-018-gul-readiness.md) links the cross-task contracts, `stash@{0}` backend-only reuse bounds, preserved `aquarium` Sorage Handoff provenance, and Gul producer contract delivery requirements for sole consumer `EPIC-018`.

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
