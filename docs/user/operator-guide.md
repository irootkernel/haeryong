# Operator guide

The primary release path is the macOS ARM64 headless `haeryong` executable managed by a per-user LaunchAgent. Interactive reading, search, review, notes, drafts, retention settings, and wiki-manager inspection are owned by **Gul** (connected over Haeryong's owner-only Cockpit Unix-domain socket and single-port opaque-sandbox renderer `/r/`, `/rd/`, `/__haeryong/loader.js`), while CLI and owned-skill workflows connect locally via `haeryong auth connect`. Haeryong's trusted web UI shell, Browser Connect pairing (`TASK-015-02`), React web screens, and `Haeryong Companion.app` (`TASK-015-03`) have been retired. Start with the
[archive and LaunchAgent instructions](../../packaging/INSTALL.md). They cover checksum verification, stable
binary paths, install, startup, portable skill packaging, upgrades, rollback and uninstall. The [release limitations](../operations/known-limitations.md)
identify which other environments and features remain outside this release.

## Connect to one library

From the extracted headless package, run `./haeryong version --json` and compare the package compatibility
manifest (`compatibility.json`). Use the same `--profile` and any explicit `--data-dir` on every local service command. Internal AI features ship disabled by default (`ai.enabled: false`), so no `--provider-binary` is needed for normal Plan/Report viewing, drafting, review or backup; supply `--provider-binary` only if you plan to opt into AI features. Run `service install`,
`service start` and `service status` from `haeryong`. Read the configured endpoint from status or
authenticated `haeryong doctor`.

- **CLI and owned-skill authentication:** Run `haeryong auth connect` (or `haeryong auth connect new`) on the daemon host to mint a revocable local CLI owner session through the HMAC-signed loopback local-control endpoint (`POST /local/v1/owner-sessions`) and verify the remembered binding with `haeryong status`. Browser Connect pairing (`haeryong auth pairings`, `auth approve`, `auth reject`, `/api/v1/auth/pairings*`) is retired; see the [authentication contract](../contracts/authentication.md).
- **Interactive UI via Gul:** Register Gul's exact shell origin(s) locally in Haeryong (`shell_origins`) and connect Gul to the profile's Cockpit Unix-domain socket (`cockpit.sock`). Haeryong serves no HTML UI shell on `http://127.0.0.1:9270`; any non-API / non-renderer request to the management listener returns a typed JSON `404 NOT_FOUND` (`trusted_ui_retired`).

## Removing a previously installed `Haeryong Companion.app`

`Haeryong Companion.app` (`desktop/`, native reader facade, and fixed origin `http://127.0.0.1:9271`) was retired in `TASK-015-03` after Gul (`5624be70`) reached native UI parity. An old Companion binary installed on a machine **cannot attach** to a migrated Haeryong service:

1. All pre-migration paired device sessions (including Companion sessions) were revoked atomically during the schema revision `35 -> 36` upgrade (`401 SESSION_REVOKED`).
2. Browser/Companion pairing endpoints (`/api/v1/auth/pairings*` and `/local/v1/pairings*`) return typed `404 NOT_FOUND` (`browser_pairing_retired`).
3. The management listener and renderer unconditionally reject requests carrying the former Companion origin (`http://127.0.0.1:9271`, `wails://wails.localhost`, `http://wails.localhost`, or `Haeryong-Companion-Origin`) with `403`, and port `9271` remains permanently reserved against reuse in `network.listener.port` and `shell_origins`.

**Haeryong deletes nothing outside its own profile.** To remove an old Companion installation and its local credential/cache state manually on macOS:

1. Quit `Haeryong Companion.app` if it is running (`osascript -e 'quit app "Haeryong Companion"'` or Activity Monitor). Stopping or deleting the Companion does not stop the headless `haeryong` LaunchAgent or modify your library profile.
2. Remove the application bundle (wherever you placed it, for example `/Applications/Haeryong Companion.app` or `~/Applications/Haeryong Companion.app`).
3. Remove Companion-only credential and WebKit cache files if present — **do not** delete the rest of `~/Library/Application Support/Haeryong/` (which holds CLI credentials under `clients/` and service profile state):
   - Retired Companion credential file(s): `~/Library/Application Support/Haeryong/desktop/credential-<16hex>.json` (or the `~/Library/Application Support/Haeryong/desktop/` directory itself, which was used only by the retired Companion). Note that the retired Companion used **neither** macOS Keychain **nor** a `--client-dir` CLI flag (`clients/<name>/` belongs to the `haeryong` CLI, so do not delete `clients/companion/` or other `clients/` entries when cleaning up the Companion).
   - macOS WebKit cache/container for bundle identifier `local.haeryong.companion` (`~/Library/Caches/local.haeryong.companion` and `~/Library/WebKit/local.haeryong.companion`, if present).
4. Verify your headless library and CLI remain intact with `haeryong --profile default service status --json` and `haeryong --profile default status --json` (and confirm any revoked historical Companion session stays archived in `haeryong --profile default auth sessions list --json`).

Use `service stop` from the owning account to stop the daemon.
`service uninstall` unloads the selected LaunchAgent and preserves the library. For an upgrade, verify a new
versioned archive and a coherent backup, stop the old service and reinstall with the new executable. Preserve
the selected profile directory. LaunchAgent overrides remain in effect on reinstall. The package instructions
describe changing those overrides and what to do when the original service binding cannot be verified.

## Import, find and review an explanation

Register the project with `haeryong projects register --name NAME --json`. To inspect source evidence or (when AI is opted in) allow provider reads, select the project's `원본` page and use `출처 설정 편집`. Confirm the source identity and read scope,
approve the source, and—only when AI is opted in—explicitly allow the selected provider on it. A project default grants no
source access by itself. Use **Import** (`가져오기`) for a complete directory or ZIP, optionally selecting a `document_purpose` (`plan`, `result_report`, `decision_request`, `investigation`, or `explanation`) directly in the web Import control or via CLI `--metadata`. Pick an individual HTML file
when its other files are unneeded. A browser folder picker only sends the entries it represents. Native or CLI folder input and ZIP
can preserve represented empty directories and links. An original result can have several HTML files and no
`index.html` or manifest.

Use the Library purpose facet (`문서 목적`) and a Korean word, code symbol or exact path to find a result. For CLI access
from the ready remembered profile, substitute the actual project and version IDs in these examples.

```sh
haeryong --profile default package validate ./explanation --json
haeryong --profile default import ./explanation --project "$PROJECT_ID" --metadata ./explanation-metadata.json --json
haeryong --profile default search --project "$PROJECT_ID" --query 'selective retry' --document-purpose explanation --json
haeryong --profile default files list --version "$VERSION_ID" --json
haeryong --profile default references list --version "$VERSION_ID" --json
haeryong --profile default review show --version "$VERSION_ID" --json
```

Set `document.purpose` to `explanation` (or another canonical purpose value) in the import metadata for this purpose-filtered example. See the [metadata contract](../contracts/cli.md#document-purpose-metadata-task-011-01).

In Reader, use **Files/Pages** (`페이지 및 파일`) for exact pages and original assets. Review is a separate explicit operation on
the entire version. Notes can keep a particular page, region and captured context. Under default AI OFF (`features.ai == false`), AI-only controls—including the Reader `Ask` tab, AI freshness badges, and the `정비` navigation item—remain hidden; `근거 패널` displays the `Evidence`, `Notes`, and `Links` tabs (and adds `Ask` once AI is enabled). **Revisit** is a document-level
flag. Pinned references open the exact historical version and page. A revised directory gets its own immutable
version. For profile-local editing without enabling AI, use the [authoring commands](../contracts/local-authoring.md) (`authoring open`, direct writes, `authoring submit`, `authoring release`), then open Library → **`초안`** (`features.drafts`) to preview, replace, reject or explicitly publish the complete draft. The current purpose is visible in the resulting version and filters.

The headless release archive includes byte-identical `skills/use-haeryong/SKILL.md` (version `1.4.1`), matching `haeryong version --json` (`skill_sha256`) and `compatibility.json` (`bundled_skill`). `compatibility.json` also declares the optional authoring-host companion skill `stack-diagram` (`caru-ini/stack-diagram`, `skills/stack-diagram`) in `companion_skills` (`bundled: false`, `installed_by_haeryong: false`). Aquarium-managed hosts receive `use-haeryong` updates through their separate Aquarium update bundle (`dev-setup-global`); installing and updating `stack-diagram` on Aquarium-managed hosts also belongs to Aquarium's `dev-setup-global`, registered separately in the external Aquarium repository. Standalone users can manually inspect or copy the bundled `use-haeryong` file (verifying its SHA-256 against `skill_sha256`) and optionally install `stack-diagram` on their authoring host (`npx skills add caru-ini/stack-diagram`), where its Node.js/npm (`npx`), Python 3.9+, and optional Playwright prerequisites run outside Haeryong. Neither packaging nor CLI/daemon operations modify `~/.agents/skills/` or `~/.claude/skills/`.

## Connect privately with Tailscale

Inspect existing Serve routes. Preserve their ownership. Follow the [private browser setup](../operations/deployment.md#current-controlled-private-browser-setup-task-007-01)
for the trusted HTTPS origin and a separate `network.renderer_mappings` entry for each exact version that
needs rendering. The entry pairs that version with a private HTTPS origin and a local listener. For a fresh
version that should open remotely first, add its mapping and dedicated upstream before any local open.
An already-local version must use its existing sticky upstream, the local listener address permanently
assigned to the version. Preview the revisioned
config plan and confirm exposure. The daemon restarts on that configuration change. Check the same library's
ready status, then add the matching private HTTPS Serve routes. Use the same trusted HTTPS origin to pair and
remember each remote browser. A new version needs its own mapping. See the deployment guide for the
file fallback when the renderer reports `renderer_remote_ingress`, blocked port diagnostics and exact
owned-route removal.

## Configure Codex before AI work

Internal AI features are disabled by default (`ai.enabled: false`). While AI is off, `/settings/ai` displays the AI-OFF state without probing the host provider, and `haeryong providers status` fails closed with `503 FEATURE_NOT_READY` (`ai_disabled`). To opt into AI features, first install the exact supported Codex binary on the service host and register its path with the LaunchAgent.

The supported pin is Codex 0.164.0 Darwin ARM64 with SHA-256
`d8990e3ee7acfbc26f91265b12a1a83f0fee40d0e0f8f1f40a37d4ec21f499cf`. Verify `codex --version` and the
executable digest against `compatibility.json`. Use a stable preinstalled absolute executable path for the
owning user's LaunchAgent. For an initialized profile before the first installation:

```sh
haeryong service install --profile default --provider-binary /absolute/path/to/codex
haeryong service start --profile default
```

If a LaunchAgent is already installed without the intended provider path, stop and uninstall it from the
same profile, then install it again with the path and start it. An ordinary reinstall preserves the existing
override. Uninstall preserves the library. See [the service instructions](../../packaging/INSTALL.md).

Next, opt into `ai.enabled: true` through `/settings/ai` or via the revisioned CLI flow (`haeryong config plan` followed by `haeryong config apply --confirmed`), which performs a controlled daemon restart. Once the restarted daemon is ready with AI enabled, inspect host-local provider availability before submitting AI work:

```sh
haeryong providers status --profile default --json
```

Provider status uses the owner credential, verifies current host-local availability and can report unknown quota.
It does not start a model turn. Resolve pin, path and login concerns before submitting work. Use Sources to inspect
what the selected project can read. Reader Ask uses the selected exact version and captured source scope, and keeps
saved questions and citations. Generation offers `초안으로 보관` or an explicit publication request on the selected base version. A change to the base leaves the result as a draft. If an acknowledged job stops or the outcome
is unknown, recover its existing job and operation receipts before authorizing another attempt. See the
[CLI provider commands](../contracts/cli.md#provider-transport-selection-and-status-task-006-03) and
[saved Ask record](../testing/saved-questions.md).

A ready status and a catalog entry do not establish model access. In the release walkthrough the selected
ChatGPT account rejected `gpt-6.2-sol` with `model_not_found`. Both corrected requests succeeded with
explicit `"model": "gpt-6.1-sol"` and `"effort": "high"` fields in their CLI request JSON. Model and effort overrides are request fields on CLI/API. See the [actual live smoke](../testing/release-owner-walkthrough.md#live-smoke-outcome).

The [accepted agent walkthrough](../testing/release-owner-walkthrough.md#owner-uat-disposition) used the installed surfaces described there. Owner usability remains unmeasured.

## Maintain, copy and recover

AI semantic scans and the background maintenance scheduler require `ai.enabled: true`. Under default AI OFF, deterministic backlink/search index validation and rebuild (`indexes validate` / `indexes rebuild`), backup and verification, portable export, protected restore, Archive/Trash/Restore lifecycle controls, manual purge and retention execution all remain available without a provider.

Configure retention explicitly in Settings (`/settings/retention`) or through a revisioned `config plan` and
`config apply` regardless of AI mode; when AI is enabled, configure maintenance schedules and scan policy the same way.
Manual-only maintenance and indefinite retention are the defaults. Set an explicit current scope
before scanning. Follow schedule occurrence, actual coverage, and pause or retry through job status. The
[maintenance evidence](../testing/unattended-operation.md) records the selected behavior after restart and restore.

```sh
haeryong --profile default backup create --destination "$BACKUP_PARENT" --json
haeryong --profile default jobs show "$JOB_ID" --json
haeryong --profile default backup verify --input "$COMPLETED_SET" --json
haeryong --profile default export create --version "$VERSION_ID" --format zip --destination "$NEW_ZIP" --json
haeryong --profile default retention status --json
```

A queued backup or export may still be working. Wait for its terminal job and verify the actual resulting copy.
For a protected restore stop the destination service, confirm its profile and verify the set and restore plan before
applying. Re-pair the owner after restore invalidates the previous session and delivery identities and review held source access, exposure and automation before
resuming them. Restore accepts matching schema and migration history. The [recovery procedure](../operations/backup-recovery.md)
owns the exact protected commands and compatibility rules. Archive, Trash and Restore preserve their lifecycle
distinctions. Inspect the impact plan before confirmed permanent purge, and keep independent copies when needed.

## Wiki manager through Dolgorae (opt-in)

With `ai.enabled: false` (default), reading, search, Notes, Review, lifecycle
controls, manager note/persona/proposal inspection, and `GET /api/v1/manager/providers`
all work without starting Dolgorae or calling any provider. To opt in, set
`ai.enabled: true` and `ai.dolgorae.binary_path` (keeping
`<profile>/dolgorae/run/dolgorae.sock` under macOS's 104-byte path limit),
enable desired providers (`codex`, `claude`, `agy`), configure personas and
session-kind defaults via revisioned `config plan` / `config apply`, and
confirm the controlled restart. Maintenance policy categories
(`text_correction`, `archive_proposal`, `trash_proposal`) default to `propose`;
automatic publication and automatic Trash are rejected by configuration.
Inspect provider status, gate evidence, admitted runs, proposals, and attempt
audits through `/api/v1/manager/*` or `haeryong manager {providers,runs,proposals,notes,personas,audit}`.
See [Dolgorae adapter verification](../testing/dolgorae-adapter.md) and
[session flows](../testing/session-flows.md).
