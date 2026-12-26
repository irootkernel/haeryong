# Gul Parity-for-Retirement Record (R2-04)

**Owning Task:** [TASK-015-01](../tasks/EPIC-015/TASK-015-01.md)
**Epic:** [EPIC-015](../epics/EPIC-015.md#entry-gate-and-execution-order)
**Resolves review item:** `R2-04` in historical `docs/todo/TODO-EPIC-014-gul-cockpit.md#review-items-for-first-tasks` (retired at `EPIC-015` closeout; as amended `2026-12-17` to bind the verified Gul-native UI release and post-`EPIC-018`/`EPIC-012` Haeryong API/manifest digests rather than a Haeryong screen build digest)
**Owner authority:** [2026-12-26 Owner amendment](../decisions.md#owner-amendment-2026-12-26-gul-e32-t2-parity-disposition-and-adopted-e32-t3-release-for-epic-015-cutover)
**Verdict:** `Pass (with Master 2026-12-26 Owner Disposition and preserved unexercised/Indeterminate disclosures)`

## Purpose

This document is the single canonical parity-for-retirement record (`R2-04`) required before `EPIC-015` removes any Haeryong user-facing surface (`TASK-015-02` and `TASK-015-03`). Gul's `E32-T2` parity preflight, Haeryong's [TASK-015-05 real-Gul gate](cockpit-real-gul-gate.md), Haeryong's [EPIC-012 wiki-manager gate](epic-012-wiki-manager-gate.md), and Master's `2026-12-26` disposition are inputs to this record. No unexercised or `Indeterminate` observation is relabelled as verified; every area names its exact observed revision, source artifact, or explicit CLI/API owner disposition.

## Bound Release and Contract Digests

### Selected Gul E32-T3 release (officially adopted `2026-12-26`)

| Field | Exact value |
| --- | --- |
| Gul git commit | `5624be704d4825805fc2e13de70053041b1e7a0c` (`v0.1.1`, `channel: production`, `source.dirty: false`) |
| Adopted binary path | `/Volumes/RootKernel/RootKernel/aquarium-tools/.producer-packets/init08-bins/gul-e32-release/Gul.app/Contents/MacOS/gul` |
| `Gul.app/Contents/MacOS/gul` SHA-256 | `c32a0c7a23b9386f3629fb960082cdc106345b2da7aaf02dacaef7a54ba3d610` |
| `package-manifest.json` SHA-256 | `4545849511a5d1f39b6e27642d6fb713d8c4d0c78eb341f0c9de1b7a6d9f0092` |
| `Gul.app/Contents/Info.plist` SHA-256 | `76bf9acee91d53a79862d3d7d88e58f5d7f2e9be74fa46c211bd2918bec21f11` |
| `frontend_manifest_sha256` | `119de0b27b0db58728f28683ff0f68061b4b7a684ca9afee6218247bf608ea48` |
| Interface set version | `"Aquarium interface set v1"`, revision `1.7.0` (`I6 v2`, D53–D56) |
| Superseded initial E32-T3 artifact | `4294d861546ea61672fe288a2790779fab28c7a3` (`Gul.app/Contents/MacOS/gul` `79f818bd...`; failed `/rd/` Draft Preview `LibraryViewerChannel` handshake in `TASK-015-05` Run 1) |

### Bound Haeryong producer contract digests (base `777ff850b56a3e167823edefba8559a1dd0ccdb2`, identical to `090b78e`)

| Artifact | Exact value |
| --- | --- |
| `tests/contracts/schema.json` SHA-256 | `7ed7e3a166e51951c48f0f2fc1baad0cf1d136a6343cb3525cfdf14df13cd573` |
| `tests/contracts/operation-manifest.json` SHA-256 | `5d165efd4e0d42688557bfbacdb6a25afd4443282b87c16e44978f2ff91c9c90` (`223` operations, `40` static errors) |
| `tests/contracts/response-sensitivity.json` SHA-256 | `0925edb704cc6ae680b008ddf93ba22c900173c50bfd1976194215d173abe288` (`unlisted: deny`) |
| Owned skill (`skills/use-haeryong/SKILL.md`) | `v1.4.1` (surface-neutral) |
| SQLite schema revision & default AI state | Schema revision `35`; `ai.enabled: false` |
| Historical `frontend/consumable` digest (not handed over per `2026-12-17` amendment) | `1.0.0` `sha256:4ed6f37ba15dd71916364ac9817f90be3fcb0d3d1e800297383c0417da40e518` (retired in `TASK-015-03`) |

## Gul Commit Lineage and Applicability of E32-T2 (`efee198..5624be70`)

Read-only inspection of `git -C /Volumes/RootKernel/RootKernel/aquarium-tools/gul log --oneline efee198..5624be70` confirms exactly four commits between the `E32-T2` preflight execution commit (`efee198`) and the adopted `E32-T3` release (`5624be70`):

| Order | Gul commit | Subject | Changed surface & impact on E32-T2 applicability |
| --- | --- | --- | --- |
| 1 | `6ec333c` | `[FEAT] Add non-contiguous Release scope SOT validation and E32-T2 parity preflights` | Promoted `evidence/aquarium/E32-T2/haeryong-parity-preflight.{json,md}` and fixed `lifecyclePanelView` 3-part document/version ID parsing |
| 2 | `4294d86` | `[REL] Release v0.1.1` | Release metadata/version bump for initial E32-T3 build (`79f818bd...`) |
| 3 | `6126ea1` | `[DOC] Mark Epic E32 completed after Whole-Epic Validation and local v0.1.1 release` | Documentation closeout only |
| 4 | `5624be7` | `[FIX] Bind Draft preview viewer channel to opened.version_id and draftId` | Narrow frontend-only fix touching `frontend/src/library-viewer-shell.tsx`, `frontend/src/library-viewer.ts`, `frontend/src/library-native.test.tsx`, `internal/delivery/web/dist/assets/gul.js{,.gz}`, and `bundle-manifest.json`; zero backend, router, socket, or Settings/Manager panel regressions |

**Applicability statement:** `E32-T2` (`evidence/aquarium/E32-T2/haeryong-parity-preflight.{json,md}`, observed on `efee198` with **`working_tree_dirty: true`** and promoted at `6ec333c`) was not re-run in full after `5624be70`. Its applicability to `5624be70` rests on clean-tree lineage inspection (`4294d86` and `6126ea1` are release/doc commits, `5624be70` was built with `source.dirty: false` and changes only the Draft Preview `LibraryViewerChannel` binding), paired with [TASK-015-05](cockpit-real-gul-gate.md)'s live re-verification on rebuilt `5624be70` (`real-gul-cockpit-receipt-5624be70-r3.json`: both Draft Publish and Draft Reject `/rd/` handshakes `ready: true`, plus full local/remote Reader, Search, Review, Notes, Restore resync, and `principal-end`). The `working_tree_dirty: true` provenance of `E32-T2` remains explicitly disclosed here rather than masked. Gul-side doc sync (`gul/docs/todo/GUL-COCKPIT.md:907` still citing `4294d861`) is tracked as Gul-side housekeeping.

## Per-Area Parity Matrix (EPIC-015 Entry-Gate Areas)

| # | EPIC-015 entry-gate area | Sub-surface | Status / Owner disposition | Exact observed revision & evidence source |
| --- | --- | --- | --- | --- |
| 1 | Library, search, Reader with Files and Context, Versions, links and evidence | Library listing & Search (`/api/v1/search` + dedicated Search UI) | Verified in Gul | Gul `5624be70` (`TASK-015-05` `real-gul-cockpit-receipt-5624be70-r3.json`: `listed: true`, `searchApiMatchCount: 2`, `searchPanelHitCount: 2`, `searchExcludedControlDoc: true`) + Gul `E32-T2` (`efee198`/`6ec333c`) |
| 1 | Library, search, Reader with Files and Context, Versions, links and evidence | Multi-page isolated Reader (`/r/{token}/...`, nested `stack-diagram`, `MessageChannel`, Files, Versions, Links/Backlinks) | Verified in Gul | Gul `5624be70` (`TASK-015-05` `5624be70-r3`: `opaqueOrigin: true`, `workerText: "module+worker-ok:go"`, `nestedHydrated: true`, `secondPageHeading`) + Gul `E32-T2` (`efee198`/`6ec333c`) |
| 1 | Library, search, Reader with Files and Context, Versions, links and evidence | Reader Context stage (`DesktopLibrary Context/ContextStage`) | **Unexercised in E32-T2 / pending confirmation** (not separately ruled on in Master `2026-12-26` disposition; Haeryong API intact) | Disclosed unexercised in Gul `E32-T2` (`efee198`, `working_tree_dirty: true`); Haeryong `POST /api/v1/contexts` & `GET /api/v1/contexts/{ref}` retained and verified in `tests/e2e/test_cockpit.py` |
| 1 | Library, search, Reader with Files and Context, Versions, links and evidence | `source_evidence` verification | **CLI/API-retained (Master `2026-12-26` disposition)** | Haeryong CLI (`haeryong evidence show`, `haeryong evidence verify`, `haeryong sources observe`) and `/api/v1/versions/{id}/source-evidence*`, covered by UI-free `M-04` (`tests/e2e/test_verification_migration.py`) |
| 2 | Review, Revisit, Notes and reading state, with conflict handling | Review, Notes, Revisit, reading state, `412 PRECONDITION_FAILED` conflict handling, restore SSE `resync.required` | Verified in Gul | Gul `5624be70` (`TASK-015-05` `5624be70-r3`: `reviewStatus: 200`, `noteStatus: 201`, `persistedAfterReload: true`, `412` stale conflict `stored_record_unchanged: true`, restore `resyncCount: 3`) + Gul `E32-T2` (`efee198`/`6ec333c`) |
| 3 | Import and download of complete result directories on the local machine | Local import and single-file attachment download via Gul cockpit | Verified in Gul (`E32-T2` headless / IPC; AppKit file dialog manual click unverified) | Gul `E32-T2` (`efee198`/`6ec333c`) single-file attachment download; AppKit manual click honestly disclosed unverified below. Haeryong resumable multi-chunk upload + `Range`/`If-Range` download independently verified UI-free by `M-04` |
| 3 | Import and download of complete result directories on the local machine | `complete_directory_download` (complete result-directory download/export) | **CLI/API-retained (`E32-T2: Fail`, approved by Master `2026-12-26` disposition)** | Gul `E32-T2` recorded `Fail` (Gul provides single-file attachment download only); Haeryong retains `haeryong files download`, `haeryong export create`, and `GET /api/v1/versions/{id}/package` |
| 4 | Drafts, Maintenance, question and generation surfaces behind capability flags | Drafts (`/rd/{token}/...` Preview, Publish, Reject on local & remote Gul) | Verified in Gul | Gul `5624be70` (`TASK-015-05` `5624be70-r3`: `draftPubHandshakeReady: true`, `draftPubState: "published"`, post-publish `/rd/` `403`, `draftRejHandshakeReady: true`, `draftRejState: "rejected"`) |
| 4 | Drafts, Maintenance, question and generation surfaces behind capability flags | Local `NativeReplaceDraft` | **Unexercised in E32-T2 / pending confirmation** (not separately ruled on in Master `2026-12-26` disposition; Haeryong CLI/API intact) | Disclosed unexercised in Gul `E32-T2` (`efee198`, `working_tree_dirty: true`); Haeryong `haeryong drafts replace` and `PATCH /api/v1/drafts/{id}` (`action: "replace"`) retained |
| 4 | Drafts, Maintenance, question and generation surfaces behind capability flags | `question` and `generation` surfaces | **CLI/API-retained (Master `2026-12-26` disposition)** | Haeryong CLI (`haeryong ask`, `haeryong generate`) and `/api/v1/versions/{id}/questions`, `/api/v1/generations` retained behind `features.questions` / `features.generation` (`ai.enabled: false` fail-closed `503 FEATURE_NOT_READY`) |
| 5 | `EPIC-012` wiki-manager surfaces | Provider list/status, gate outcome & evidence, owner approvals, provider/persona selection, proposals | Gul UI wired (`E32-T2` AI-OFF); **live AI populated records satisfied by Haeryong `EPIC-012` `d480e563` (Master `2026-12-26` disposition)** | Gul `E32-T2` (`efee198`/`6ec333c`, `live_ai_populated_manager_records: Indeterminate` under offline AI-OFF) + Haeryong [EPIC-012 gate](epic-012-wiki-manager-gate.md) (`d480e563` / `04bc3b0d`, 3-provider live LLM `codex`/`claude`/`agy` pass) + UI-free `M-02` cockpit UDS check |
| 6 | Settings (sessions, sources, retention, backup status, AI switch) on local origin | Retention settings in Gul | Verified in Gul | Gul `E32-T2` (`efee198`/`6ec333c`) retention settings panel |
| 6 | Settings (sessions, sources, retention, backup status, AI switch) on local origin | Settings `sessions`, `sources`, `backup_status`, and `ai_switch` | **CLI/API-retained (Master `2026-12-26` disposition)** (browser sessions UI retires in `TASK-015-02`) | Haeryong CLI & API: `haeryong auth sessions`, `haeryong sources approve\|status\|observe`, `haeryong status` / `GET /api/v1/status` / `haeryong backup create\|verify`, `haeryong config plan\|apply` / `/api/v1/configuration/plans` |
| 6 | Settings (sessions, sources, retention, backup status, AI switch) on local origin | Maintenance schedule / policy settings UI | **Unexercised / not in Gul retention-only Settings panel (pending confirmation; not separately ruled on in Master `2026-12-26` disposition)** | Haeryong CLI (`haeryong config plan` / `haeryong config apply`) and `/api/v1/configuration/plans` retained and tested in `tests/e2e/test_maintenance_workflow.py` and `tests/e2e/test_stage_c_unattended.py` |
| 7 | Lifecycle changes with impact plan shown from Haeryong | Trash / Purge impact plan in Gul | Verified in Gul (`6ec333c` 3-part ID fix) | Gul `E32-T2` (`efee198`, promoted at `6ec333c` with `lifecyclePanelView` fix) |
| 7 | Lifecycle changes with impact plan shown from Haeryong | Document `archive` / `restore` lifecycle actions | **CLI/API-retained (Master `2026-12-26` disposition)** | Haeryong CLI (`haeryong lifecycle plan --action archive\|restore` and `haeryong lifecycle commit` — NOT `haeryong restore`, which is backup restore) and `POST /api/v1/documents/{id}/lifecycle-plans` / `POST /api/v1/lifecycle-plans/{id}/commit` |

## Preserved Unexercised, Pending-Confirmation, and Indeterminate Disclosures

Per `docs/execution-protocol.md`, the following items from Gul's `E32-T2` preflight and Haeryong's `TASK-015-05` gate remain explicitly disclosed rather than relabelled as verified or pre-waived (items not named in Master's `2026-12-26` disposition are explicitly marked **pending confirmation**):

| Item | Observed status | Source | Retained Haeryong equivalent / qualification |
| --- | --- | --- | --- |
| `E32-T2` execution working tree | `working_tree_dirty: true` | Gul `E32-T2` (`efee198`) | Clean-tree `5624be70` (`source.dirty: false`) was verified live in `TASK-015-05` (`5624be70-r3`), while `E32-T2` itself was not re-run on `5624be70` |
| Reader Context (`DesktopLibrary Context/ContextStage`) | `unexercised` / **pending confirmation** | Gul `E32-T2` (`efee198`) | Not separately ruled on in Master's `2026-12-26` disposition; Haeryong `POST /api/v1/contexts` & `GET /api/v1/contexts/{ref}` remain intact and tested over cockpit UDS in `tests/e2e/test_cockpit.py` |
| Local `NativeReplaceDraft` | `unexercised` / **pending confirmation** | Gul `E32-T2` (`efee198`) | Not separately ruled on in Master's `2026-12-26` disposition; Haeryong `haeryong drafts replace` and `PATCH /api/v1/drafts/{id}` (`action: "replace"`) remain intact |
| Maintenance schedule / policy settings UI | `not_in_gul` / **pending confirmation** (Gul Settings is retention-only) | Gul `E32-T2` (`efee198`) | Not separately ruled on in Master's `2026-12-26` disposition; Haeryong `haeryong config plan/apply` and `/api/v1/configuration/plans` remain intact |
| `complete_directory_download` | `Fail` in Gul `E32-T2` (Gul provides single-file attachment download only) | Gul `E32-T2` (`efee198`) | Approved CLI/API-retained under Master's `2026-12-26` disposition (`haeryong files download`, `haeryong export create`, `GET /api/v1/versions/{id}/package`) |
| `live_ai_populated_manager_records` | `Indeterminate` in Gul offline AI-OFF preflight | Gul `E32-T2` (`efee198`) | Satisfied by Haeryong `EPIC-012` (`d480e563` / `04bc3b0d`) 3-provider live LLM gate under Master's `2026-12-26` disposition |
| `appkit_native_file_dialog_manual_click` | `unverified` | Gul `E32-T2` (`efee198`) | Native AppKit OS picker manual click was not executed automatically |
| `Gul.app` WKWebView desktop window UI | `not_run` | `TASK-015-05` (`5624be70-r3`) | Verified via Chrome `159.0.8154.113` against unmodified `Gul.app/Contents/MacOS/gul serve` |
| Real host Tailscale Serve / live Tailnet transport | `simulated` | `TASK-015-05` (`5624be70-r3`) | Child-only read-only mock `tailscale` shim + Chrome `--host-resolver-rules`; zero host Tailscale mutation |
| `physical_handset` / physical second device / mobile / sleep-wake | `unverified` / `not_run` | Gul `E32-T2` & `TASK-015-05` | Explicitly outside `EPIC-015` scope per [EPIC-015](../epics/EPIC-015.md#acceptance-contribution-and-handoff) |
