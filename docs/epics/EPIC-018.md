---
id: "EPIC-018"
type: "epic"
title: "Complete Haeryong UI/UX redesign and unified Draft Reader experience"
status: "planned"
depends_on: ["EPIC-017"]
completion_requires: ["TASK-018-01","TASK-018-02","TASK-018-03","TASK-018-04","TASK-018-05"]
---

# EPIC-018: Complete Haeryong UI/UX redesign and unified Draft Reader experience

## Goal

Replace Haeryong's minimal wireframe frontend (`home.tsx`, `library.tsx`, `reader.tsx`, `theme.css`) with a cohesive, polished, desktop-and-mobile-grade product interface built from a **brand-new Master-approved visual design prototype** (`3-A`, independent of R5), while unifying published and unpublished document discovery in `/library`, delivering a dedicated full-page **Draft Reader** (`/drafts/{draft_id}`) with one-click Publish-and-open, exposing **Port + Tailscale ON/OFF** controls cleanly in Settings, and maintaining `frontend/consumable` parity for [EPIC-014](EPIC-014.md)/[EPIC-015](EPIC-015.md) Gul integration.

This Epic is an adopted implementation plan, not a delivered capability. All member assertions are unexecuted. Registration changes no runtime behavior, React sources, compiled assets, or contracts; AI remains off by default (`ai.enabled: false`).

## Detailed SOT

[EPIC-018 execution dossier](../todo/TODO-EPIC-018-ui-redesign.md) links the Sorage feedback provenance (`aquarium` Handoff `8a60d75d-3a38-4074-a500-b46218ff222a`), visual-prototype-first gate criteria, Gul `frontend/consumable` ABI constraints, and the archived `wip/draft-ux-reference-for-epic-018` stash pointer for backend/frontend draft-reader logic reuse.

## Entry gate and execution order

Complete and review [EPIC-017](EPIC-017.md), including its real-Tailscale single-port exit gate, before implementation. Apply the [execution protocol](../execution-protocol.md) and the [2026-12-16 owner amendment](../decisions.md#owner-amendment-2026-12-16-single-port-configurable-tailscale-runtime-actionable-diagnostics-and-complete-ui-redesign).

This Epic runs after `EPIC-017` and precedes [EPIC-012](EPIC-012.md) and [EPIC-015](EPIC-015.md) (`EPIC-016 -> EPIC-017 -> EPIC-018 -> EPIC-012 -> EPIC-015`).

## Ordered tasks

| Order | Task | Outcome area | Dependency |
| --- | --- | --- | --- |
| 1 | [TASK-018-01](../tasks/EPIC-018/TASK-018-01.md) | Create fresh interactive desktop and mobile UI design prototype and obtain Master approval | EPIC-017 |
| 2 | [TASK-018-02](../tasks/EPIC-018/TASK-018-02.md) | Implement redesigned design system, responsive shell, Home dashboard, and Port/Tailscale Settings UI | TASK-018-01 |
| 3 | [TASK-018-03](../tasks/EPIC-018/TASK-018-03.md) | Add DraftView title/default_page projection, `/drafts/{id}` SPA route, and redesigned Unified Library view | TASK-018-02 |
| 4 | [TASK-018-04](../tasks/EPIC-018/TASK-018-04.md) | Implement redesigned Reader, full-page Draft Reader (`/drafts/{draft_id}`), and skill/consumable sync | TASK-018-03 |
| 5 | [TASK-018-05](../tasks/EPIC-018/TASK-018-05.md) | Execute desktop and mobile visual/functional QA over local and Tailscale and close EPIC-018 | TASK-018-04 |

## Redesign and Draft Reader contract to implement

### 1. Visual prototype approval gate (`TASK-018-01`)

- Design a fresh, modern editorial/knowledge-wiki aesthetic from scratch (not reusing the unapproved R5 wireframe tokens) as a standalone interactive HTML/CSS/JS prototype viewable directly in Chrome/Safari (desktop `1440×900`, `1280×900` and mobile `390×844`, light and dark themes).
- **Hard gate**: `TASK-018-02` cannot start until Master inspects the interactive prototype and explicitly approves its visual hierarchy, typography, spacing, navigation, Home dashboard, Unified Library, Reader/Draft Reader, Settings, and mobile ergonomics — recording the approved prototype's exact path, version, SHA-256 digest, and per-screen approval evidence.

### 2. Home dashboard and Settings (Port + Tailscale ON/OFF) (`TASK-018-02`)

- **Home**: Replace the barren vertical list stack with a clear, high-hierarchy dashboard featuring review/revisit queues, pending unpublished draft quick-access (independently of `ai.enabled`), recent library navigation, and concise connection status (without raw UUID clutter).
- **Settings**: Provide intuitive controls for configurable **Port** (`network.listener.port`) and **Tailscale ON/OFF** backed by Haeryong's plan/confirm configuration flow, clearly separating configured values from observed active runtime/Serve status, displaying LaunchAgent/restart requirements and persistent (`tailscale serve --bg`) vs. foreground setup guidance, and keeping Gul remote-prohibited configuration controls disabled/hidden on remote Gul shells.

### 3. Unified Library and DraftView metadata projection (`TASK-018-03`)

- Add strictly additive optional `title` and `default_page` fields to backend `DraftView` (projected from existing `Draft.Metadata` with zero SQLite schema migration), locking exact entry-page precedence (`explicit ?page=` > valid author-supplied `default_page` > root `index.html` > first HTML > no HTML) across create/replace/generate paths and verifying `DraftView` ETag and pending-action compatibility; register Go SPA `/drafts/{uuid}` and synchronize contract schemas/pins.
- Redesign `/library` as a unified list/table view displaying an explicit **상태(Status)** column (`발행됨`/`미발행`) with top 3-mode segmented filter buttons (**발행됨** default, **미발행**, **전체**) synced with `?status=unpublished|all`, explicit filter-applicability rules, dual-cursor merge/dedup/partial-failure/unexhausted handling (including late-page active drafts and multiple revision drafts per document), and responsive mobile cards.
- **No mid-Epic feature gap**: keep existing draft management reachable during `TASK-018-03` (mounting interim `DraftControl` at `/drafts/{draft_id}` or retaining `#drafts-open` until `TASK-018-04` replaces it) so `ai.enabled: false` + `features.drafts: true` never loses draft actions between Tasks.

### 4. Redesigned Reader and full-page Draft Reader (`/drafts/{draft_id}`) (`TASK-018-04`)

- **Published Reader** (`/documents/{doc}/versions/{ver}`): Upgraded reading chrome, clean file/context drawers, mobile-friendly controls, unmasked error states from `EPIC-017`, and a passive non-blocking **"개정 초안 보기"** banner whenever one or more active (`ready`/`preparing`) revision drafts exist for the same `document_id`.
- **Full-page Draft Reader** (`/drafts/{draft_id}` with optional `?page=...`):
  - Auto-loads candidate files and opens the entry HTML page immediately inside the full-width single-port opaque-sandbox preview with zero manual "check files" clicks (honoring `ready`-candidate checks and explicit screens for `preparing`, `rejected`, `failed`, `published`, and no-HTML states).
  - Synchronizes multi-page relative navigation between the iframe, left file list, `?page=`, and Back/Forward without tearing down/recreating the session lease; discards stale channels/late responses on candidate replacement or authority loss so prior candidate revision bytes never leak into a newer candidate.
  - Consolidates all draft-only controls in one coherent surface (completing `#drafts-open` modal removal from `/library`): top-bar **발행(Publish)** — resolving exact `(document_id, version_id)` via `versionDetail(published_version_id)` under current authority after Publish succeeds (covering new-document drafts where `draft.document_id` is `null`), strictly distinguishing post-Publish `versionDetail` failure before `document_id` is known (showing `"발행 완료됨"` + lookup retry + `/library` fallback with no broken Reader link) from Reader-open failure after `(document_id, published_version_id)` is resolved (showing `"발행 완료됨"` + direct Reader link), and handling `409 VERSION_CONFLICT`, `412 PRECONDITION_FAILED`, lost responses, restarts, and authority changes without auto-republish, auto-rebase, or late navigation — & **거부(Reject)** (with confirmation), inline pending/refusal recovery banner, and a collapsible **`초안 정보·작업`** drawer preserving existing **sealed-directory whole-candidate Replace**, **candidate file download**, **pending-replace recovery**, metadata, linked job check, and revision history.
- Update `skills/use-haeryong/SKILL.md` to guide users to open unpublished drafts directly in `/drafts/{draft_id}` (verifying skill version/digest/`1.4.0` test alignment and legacy `1.0.0` admitted-job guidance preservation), and regenerate `internal/webassets/dist` and `frontend/consumable` while keeping `frontend/src/client/host-contract.d.ts` ABI unchanged for Gul.

## Preserved invariants

- Immutable published snapshot model: **no `published -> unpublished` rollback** and **no new web-UI draft authoring (`POST /api/v1/drafts`)** (distinct from preserving existing sealed-directory candidate Replace inside Draft Reader).
- Default `ai.enabled: false`, frozen `desktop/` Companion, zero SQLite schema migrations, `EPIC-016` three-layer guards, and `EPIC-015` Gul retirement dependency ordering.

## Exit gate

All five member Tasks and their original assertions (`T-018-01-01` through `T-018-05-06`) must be `done` and independently reviewed. Full 4-stage `make test`, `frontend/check_build.py`, strengthened `check_cockpit_screens.py` (testing real `ai.enabled: false` + `features.drafts: true` hosted interactions, allowed vs. prohibited remote Gul actions), `validate_docs.py`, and **four-tier desktop + mobile visual & functional QA** (`TASK-018-05`, separating desktop mobile-viewport `390×844` from actual separate-device Tailnet mobile browser observation) must pass with Master visual sign-off recorded via the [Epic gate template](../templates/epic-gate.md). Per [execution-protocol.md](../execution-protocol.md), if Tier 3 separate-device mobile hardware is not observed, `TASK-018-05` and this Epic gate remain **`blocked`** unless Master explicitly approves a recorded scope reduction/waiver marking Tier 3 `unverified`.
