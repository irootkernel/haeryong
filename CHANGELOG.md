# Changelog

## v0.1.2 - Unreleased

## v0.1.1 - 2026-12-28

### Added

- Add the owner-only Gul cockpit Unix-domain socket (`<data-dir>/cockpit/api.sock`), `/aquarium/v1/describe` and `/aquarium/v1/operations` discovery,
  a local-only `shell_origins` registry, and principal-ended render-session closure.
- Add bounded correlation `context_refs` across imports, versions, drafts, jobs, backups, and exports with exact document and job filters,
  plus `haeryong context refs` for local Git worktree correlation.
- Add Gul backend readiness with `DraftView` `title` and deterministic `default_page` projection, remote-eligible `POST /api/v1/drafts/{id}/reject`,
  strict single-value `Aquarium-Origin` validation (`400`), and generic `!op.Remote` refusal (`403`) while keeping `PATCH /api/v1/drafts/{id}` local-only.
- Add an opt-in provider-neutral wiki manager (`ai.enabled: false` by default) backed by a Haeryong-owned Dolgorae supervisor (`codex`, `claude`, `agy`),
  a closed 15-tool stdio MCP server, revisioned owner personas, scoped `manager_notes`, policy-governed manager runs with `lifecycle_proposal` findings, and DB-first scan reconciliation.
- Add HMAC-signed loopback local-control owner authentication (`POST /local/v1/owner-sessions`) through `haeryong auth connect [new]`
  for local CLI and owned-skill callers without browser pairing.
- Declare the optional `stack-diagram` (`caru-ini/stack-diagram`) authoring-host companion skill in `compatibility.json` (`companion_skills`)
  without bundling external skill files or modifying `~/.agents/skills/` or `~/.claude/skills/`.

### Changed

- **Breaking:** Transition Haeryong to a headless-only macOS ARM64 service and package where **Gul** (`v0.1.1` / `Aquarium interface set v1` Rev `1.7.0` or later,
  registered via a `kind: root` profile locator and local `shell_origins`) owns interactive UI and external Tailscale access.
- **Breaking:** Upgrade existing profiles atomically to SQLite schema revision `36` after writing a `0600` `storage/pre-migration-*.sqlite` snapshot, revoking legacy paired sessions (`401 SESSION_REVOKED`, history preserved),
  stripping retired browser/Tailscale config keys with a `config_migration_notice` in `GET /api/v1/status` and `haeryong doctor --json`, and preserving all library, personal, source, job, receipt, and confirmed retention records.
- **Breaking:** Verify **Gul** `v0.1.1` readiness and create a verified coherent backup before upgrading (exact-schema restore rules apply and downgrade restore is unverified), then reconnect CLI callers via `haeryong auth connect`
  while continuing to use Haeryong CLI and API for complete-directory downloads, source evidence, `ask`, `generate`, Settings (`sessions`, `sources`, `backup_status`, `ai_switch`), document `archive`/`restore`, `Reader Context`, local `drafts replace`, and maintenance policy.
- Replace multi-port `renderer_pool` and sticky `renderer_mappings` delivery with single-port opaque-sandbox capability routes (`/r/{session_token}/...`, `/rd/{session_token}/...`, and `/__haeryong/loader.js` `haeryong-loader-v3`),
  enforcing dual iframe/HTTP CSP, null-origin handshake proofs, logical new-tab opening, nested iframe hydration, and permanent legacy origin reservations (`9271`, `9272`–`9273`, and `origin-state/ledger.json`).
- Support configurable loopback listener ports (`network.listener.port`) with LaunchAgent `--port` precedence and log wiring, per-library `origin_ledger_binding` enforcement,
  RFC 6901 `config plan` diagnostics, structured `haeryong doctor --json` local checks (`configured`, `bound`, `local_delivery`), local `auth sessions` UUID validation, and outermost `request_id`-correlated scrubbed host HTTP rejection logs.
- Upgrade the bundled `use-haeryong` skill to v1.4.1 with headless CLI usage, Gul-oriented surface-neutral UI handoff guidance, context-ref usage,
  and optional `stack-diagram` authoring workflows while keeping previously admitted jobs pinned to their original skill bytes.

### Fixed

- Support `-h`, `--help`, and `help` across all headless CLI command groups, direct bare invocations to `haeryong --help`,
  and return actionable usage hints for incomplete `projects` and `documents` commands instead of generic `FEATURE_NOT_READY` errors.

### Removed

- **Breaking:** Remove trusted web UI shell and asset serving from the management listener (non-API/non-renderer paths now return typed JSON `404 NOT_FOUND` with `trusted_ui_retired`, never HTML)
  along with Browser Connect pairing routes (`/api/v1/auth/pairings*`, `/local/v1/pairings*`) and CLI commands (`auth pairings`, `auth approve`, `auth reject`, `auth pair`).
- **Breaking:** Remove `Haeryong Companion.app`, its native reader facade, Haeryong web screen sources, and Companion origin allowances
  (refusing `http://127.0.0.1:9271`, Wails origins, and `Haeryong-Companion-Origin` with `403` while keeping port `9271` permanently reserved).
- **Breaking:** Remove direct Haeryong-hosted private HTTPS exposure and the five retired browser/Tailscale configuration keys (`network.remote_enabled`, `network.external_base_url`, `network.allowed_origins`, `security.remember_device_default`, `security.pairing_expiry_seconds`, now rejected with `400 INVALID_REQUEST`)
  in favor of external Tailscale Serve exposure through Gul.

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
