# Changelog

## v0.1.1 - Unreleased

### Breaking Changes

- **Headless-only Haeryong service; trusted web UI, Browser Connect pairing, Companion, and Haeryong-hosted Tailscale exposure retired (`EPIC-015`, `TASK-015-05`, `TASK-015-01`..`TASK-015-04`):**
  - **Retired surfaces:** Removed trusted web UI shell/asset serving from the management listener (all non-API/non-renderer paths now return typed JSON `404 NOT_FOUND` with `trusted_ui_retired`, never HTML), removed Browser Connect pairing (`/api/v1/auth/pairings*`, `/local/v1/pairings*`, and CLI `auth pairings|approve|reject|pair`), removed browser-only and `EPIC-017` Haeryong-hosted Tailscale management exposure settings (`network.remote_enabled`, `network.external_base_url`, `network.allowed_origins`, `security.remember_device_default`, `security.pairing_expiry_seconds`, plus Tailscale Serve `doctor`/`launchd` hooks), and removed `Haeryong Companion.app` (`desktop/`), its native reader facade, Companion origin allowances (`403` on `http://127.0.0.1:9271` / `Haeryong-Companion-Origin`), Haeryong's React web screen sources, and `frontend/consumable/` (zero screen-source handover under D53).
  - **Replacement interactive UI & authentication:** **Gul** (`v0.1.1` / `Aquarium interface set v1` Rev `1.7.0` / commit `5624be70` or later) is now the sole interactive UI and single external Tailscale gateway, registered against Haeryong via a root locator (`kind: root`, profile data dir + profile name, resolving the owner-only Cockpit Unix-domain socket `<data-dir>/cockpit/api.sock`) and single-port opaque-sandbox renderer (`/r/`, `/rd/`, `/__haeryong/loader.js` `haeryong-loader-v3`). Local CLI and owned-skill callers authenticate directly through HMAC-signed loopback `POST /local/v1/owner-sessions` via `haeryong auth connect [new]`.
  - **SQLite schema revision `36` migration & upgrade path:** Upgrading a populated pre-`EPIC-015` profile (verified from `v0.1.0` rev `29`, `EPIC-018` rev `31`, and `EPIC-012` rev `35`) writes a `0600` pre-migration `VACUUM INTO` snapshot (`storage/pre-migration-*.sqlite`), revokes all pre-migration paired browser/Companion device sessions (`401 SESSION_REVOKED`, `legacy_paired`, preserving session history rows), strips the five retired config keys while atomically preserving all library documents, versions, personal records (Review/history, Revisit, Notes/context), jobs, receipts, retained source snapshots, and confirmed retention policy (`auto_purge_enabled`), and records a visible `config_migration_notice` in `GET /api/v1/status` and `haeryong doctor --json`. Before upgrading, verify Gul `v0.1.1` (`Rev 1.7.0` / `5624be70`) parity and create a verified coherent backup; completed rev-29/31/35 backups enforce exact-schema restore rules (restoring a pre-upgrade backup over a rev-36 profile with a prior binary was not executed or verified in this gate).
  - **CLI/API-retained surfaces:** Under Master's `2026-12-26` disposition, `complete_directory_download`, `source_evidence`, `question`, `generation`, Settings (`sessions`, `sources`, `backup_status`, `ai_switch`), and document `archive`/`restore` lifecycle actions remain available via Haeryong CLI and HTTP API (alongside non-`E32-T2` CLI/API-retained `Reader Context`, local `NativeReplaceDraft`, and maintenance schedule/policy settings).

### Added

- Add the provider-neutral wiki manager through an owned Dolgorae instance (`EPIC-012`, `TASK-012-01`..`TASK-012-07`, `04bc3b0d`): provider-neutral attempt accounting and disclosure (SQLite schema revisions `32`–`35`), closed 15-tool zero-dependency stdio MCP server (`list_proposals`, `evidence.items` schema, `search` fix, `decodeStrict` diagnostics), revisioned owner personas and embedded fixed role contracts, scoped `manager_notes`, manual/scheduled manager runs with policy categories and `lifecycle_proposal` findings, gated `/v2` Dolgorae supervisor/adapter (`2026-12-24` standing Agy and `2026-12-25` standing `codex.read_scope` approvals, macOS 104-byte Unix socket fallback), DB-first `outcome_unknown` `kind="scan"` reconciliation and `ErrReconciliation` pause, primary job `result.findings`/`overlays`/`JobFindings` aggregation, and `223` operation-manifest routes while preserving `ai.enabled: false` by default.
- Add Gul-native UI and single-gateway backend readiness (`EPIC-018`, `TASK-018-01`): optional `title` and `default_page` projection on `DraftView` with pre-projection `ETag` byte-identity (SQLite schema revision `31` unchanged), shared deterministic `default_page` precedence across draft create/replace/generate, dedicated remote-eligible `POST /api/v1/drafts/{id}/reject` (`owner` or current `draft.write` scope + draft `If-Match`) while keeping `PATCH /api/v1/drafts/{id}` Mac-local-only (`remote: false`), strict single-value `Aquarium-Origin` validation (`400 INVALID_REQUEST`), and generic `!op.Remote` enforcement (`403 FORBIDDEN`) on `Aquarium-Origin: remote` while enabling remote Gul draft `/rd/` preview, publish, and reject under `network.remote_enabled: false`.
- Add the offline Gul cockpit service profile (EPIC-014): owner-only Unix domain socket listener, cockpit principal and discovery routes (`/aquarium/v1/describe`, `/aquarium/v1/operations`), classified operation manifest with static error table and `unlisted: deny` remote response-sensitivity rules, renderer shell-origin registry (`content_origins` and `principal-ended` close), host client transport seam with reproducible consumable screen/viewer build `1.0.0` (`frontend/consumable/`), and bounded correlation `context_refs` on imports, versions and jobs with exact document/job filters, local §7.3 Git refs and capability-gated admission while keeping the trusted web UI, Browser Connect pairing, CLI and frozen Companion intact.
- Declare the optional `stack-diagram` (`caru-ini/stack-diagram`, `skills/stack-diagram`) authoring-host companion skill in `compatibility.json` (`companion_skills` under `haeryong-macos-distribution/v1`) without bundling external skill files or modifying `~/.agents/skills/` or `~/.claude/skills/`.

### Changed

- Unmask Reader and Draft delivery errors with composite `(operation, status, code, reason, retryable, lifecycle)` classification, observed-only non-sensitive copyable diagnostics (`390×844` overflow-free, separated ARIA alert/status, Gul remote projection ceiling & `routeBase` link parity, zero `/connect` leak in hosted mode, pre-call remote Draft preview guard, and preserved `Close` retry obligation on terminal Renew revocation) (`TASK-017-04`).
- Deliver configurable single-port (`network.listener.port`) and Tailscale ON/OFF lifecycle with auto-reconciled `allowed_origins`, legacy profile migration, per-library `origin_ledger_binding` enforcement across startup/plan/commit/restore, macOS LaunchAgent `--port` migration/rollback and log wiring, RFC 6901 field-level `config plan` diagnostics, 5-state `haeryong doctor --json`, local exit-code-2 `haeryong auth sessions` validation, and outermost `request_id`-correlated scrubbed host HTTP rejection logs (`TASK-017-03`).
- Replace multi-port `renderer_pool` / per-version `renderer_mappings` delivery with single-port opaque-sandbox capability delivery (`/r/{session_token}/...` for published versions and `/rd/{session_token}/...` for unpublished drafts) enforced by both `<iframe sandbox>` and HTTP response CSP, with null-origin-safe `ViewerChannel` handshake proofs, trusted-parent logical new-tab opening, N1 nested iframe hydration, exact 5-case `RenderSessionLease` `Idempotency-Key` handling, and preserved permanent legacy renderer-origin reservations (`TASK-017-02`).
- Upgrade the bundled `use-haeryong` skill to v1.4.1 (`metadata.companion_skills: "stack-diagram"`) with surface-neutral UI handoff guidance (directing users to the configured UI surface such as the Gul cockpit or local Haeryong endpoint with canonical IDs and separating remote-eligible draft `preview`/`publish`/`reject` from Mac-local-only `replace`/`import`), context-ref guidance, and the existing self-contained architecture diagram workflow (`TASK-018-02`). Previously admitted jobs retain their pinned skill bytes.

## v0.1.0 - 2026-11-28

### Added

- Deliver the macOS ARM64 headless `haeryong` CLI and per-user LaunchAgent daemon (non-macOS service commands report unavailable)
  with isolated profile initialization, SQLite and immutable object storage, revisioned configuration plans, and local browser access at `http://127.0.0.1:9270`.
- Support atomic, resumable import and streamed download of complete multi-page HTML/CSS/JavaScript result directories, ZIP archives,
  and single files without compulsory author manifests, file allowlists, or artificial size or count limits.
- Protect library access with single-owner device pairing, remembered revocable bearer sessions, session and security-policy controls,
  and scoped workflow credentials that keep owner tokens out of external agents.
- Serve an embedded React web interface with a `/settings` hub and a responsive, keyboard-accessible multi-page Reader that runs
  authored JavaScript in isolated origins while keeping host DOM, tokens, and native bindings separate.
- Package unsigned, unnotarized macOS ARM64 headless and Wails v3 `Haeryong Companion.app` archives with SHA-256 checksums, SBOMs,
  and compatibility manifests, leaving Companion first-device UI pairing, physical second-device or mobile browsers, and Linux or AMD64 runtimes outside declared support.
- Provide project registration, owner-approved Git and filesystem source scopes, exact-revision citation verification,
  and non-AI source observation with optional selected-snapshot retention.
- Add authenticated static search across Korean text, code symbols, file paths, and exact page regions with project, lifecycle,
  version, and document-purpose filters.
- Add canonical pinned cross-project references, scoped backlinks with owner-triggered deterministic index validation and rebuild,
  login-preserving pinned deep links, and progressive version comparison.
- Support explicit whole-version personal Review with transition history, page- and region-anchored Notes with captured context,
  and independent document-level Revisit flags.
- Add document Archive, Trash, and Restore workflows alongside revision-bound impact plans, confirmed manual purge,
  permanent minimal tombstones, and pin-safe resumable garbage collection.
- Provide manual host-local coherent backup and checksum verification, scoped directory or ZIP portable export (without encryption or `decisions` records),
  and protected offline restore that rotates epochs, invalidates prior sessions, and pauses automation for owner review.
- Support optional `document_purpose` classification (`plan`, `result_report`, `decision_request`, `investigation`, `explanation`),
  guarded profile-local authoring workspaces, and non-AI draft preview, replace, reject, and publish workflows.
- Ship internal AI features disabled by default (`ai.enabled: false`) with fail-closed routes and zero provider spawning,
  supporting explicit opt-in via `/settings/ai` or confirmed configuration with a separately installed, pinned Darwin ARM64 Codex `0.164.0` binary for cited Ask and managed generation.
- Enable optional private HTTPS browser access over Tailscale Serve with manual per-version sticky renderer mappings,
  confirmed exposure previews, intent-only `doctor` checks, SSE cursor resync, and personal-state conflict resolution.
- Include opt-in manual and cron/interval scheduled maintenance scans with missed-run coalescing, structural and freshness checks,
  origin-labelled overlays with approval and undo, scan AI budgets, and action-time restriction enforcement during running jobs.
- Add owner-confirmed finite retention sweeps running independently of AI with clock-anomaly pause and reconciliation,
  guarded backup retirement, and indefinite protection for active authoring and recovery trees.
- Bundle the portable `use-haeryong` v1.2.0 agent skill byte-identically in both macOS ARM64 archives with digest verification
  against `haeryong version --json` and without modifying `~/.agents/skills/`.
