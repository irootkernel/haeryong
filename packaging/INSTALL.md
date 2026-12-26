# Haeryong for macOS ARM64

From the download directory, verify the archive against the outer checksum
sheet with `shasum -a 256 -c SHA256SUMS` before extracting. After extraction,
run the same command inside the extracted package directory to verify its
contents. The compatibility manifest (`compatibility.json`) identifies the
tested Go, package, embedded `haeryong-loader-v3` renderer loader, provider,
SQLite and API versions. This archive has no Developer ID signing or
notarization. Gatekeeper behavior on other machines is unverified.

This release ships only the headless `haeryong` binary, managed by a per-user
LaunchAgent on loopback (`127.0.0.1`). Interactive reading, search, review,
notes, drafts, retention settings, wiki-manager views, and external Tailscale
access are owned by **Gul** (which connects to Haeryong locally over the
owner-only Cockpit Unix-domain socket and renders result directories through
Haeryong's single-port opaque-sandbox renderer `/r/`, `/rd/`, and
`/__haeryong/loader.js`). `Haeryong Companion.app`, Haeryong's trusted web UI
shell, Browser Connect pairing, and Haeryong-hosted Tailscale Serve have been
retired; there is no Companion archive. Keep the headless executable at a
stable path owned by your user. Initialize a new library explicitly before
installing its service. Use the same profile and any explicit data directory on
every command.

```sh
# From the extracted headless archive.
HAERYONG_BIN=./haeryong
"$HAERYONG_BIN" version --json
"$HAERYONG_BIN" init --profile default
"$HAERYONG_BIN" service install --profile default
"$HAERYONG_BIN" service start --profile default
"$HAERYONG_BIN" service status --profile default
# Authenticate the local CLI and owned skill against the running daemon.
"$HAERYONG_BIN" auth connect --profile default
"$HAERYONG_BIN" status --profile default
```

An installation stores the selected profile ID in a per-user LaunchAgent.
Fresh installation writes the plist without a graphical login. Managed start
and active LaunchAgent management require the owner's graphical login domain.
Foreground `service status` and `service stop` authenticate over local
control in the owning account, independent of launchd. `RunAtLoad=true`
allows a launch at the next login. `KeepAlive=false` leaves the job stopped
after a stop or crash during the current login. The isolated package checks
used an existing graphical session and observed no crash relaunch over a
bounded interval. They did not exercise a separate no-GUI user session or
another login. If a required external volume was unavailable, make it
available and explicitly retry `service start` in the owning login session.

For CLI and owned-skill access on the daemon host, run `haeryong auth connect`
(or `haeryong auth connect new`) to mint a revocable owner bearer session
through the HMAC-signed loopback local-control endpoint
(`POST /local/v1/owner-sessions`) and verify the remembered binding with
`haeryong status`. Browser Connect pairing (`/api/v1/auth/pairings*`,
`haeryong auth pairings|approve|reject`) and Haeryong's trusted web UI shell
on `http://127.0.0.1:9270` are retired.

For interactive UI and remote Tailscale access, register Haeryong in **Gul**
using a root locator (`kind: root`, profile data dir + profile name, which
resolves `<data-dir>/cockpit/api.sock`) and register Gul's exact shell origin(s)
locally in Haeryong (`shell_origins`). Haeryong binds
loopback-only and does not host Tailscale Serve on its own port; Gul is the
sole external Tailscale gateway. Changing Haeryong's listening port requires
re-authenticating the CLI with `haeryong auth connect` on the new origin and
updating Gul's configured Haeryong endpoint if needed. AI features
(`ai.enabled: false`) and automatic purge are off by default, and maintenance
starts in manual mode. No Codex executable is required for Plan/Report viewing,
local drafting, review, notes, search, or backup.

If an older `Haeryong Companion.app` was previously installed on this Mac, it
cannot attach to a migrated Haeryong service (prior paired sessions were
revoked on migration, pairing routes return `404`, Companion origins return
`403`, and port `9271` remains permanently reserved). Haeryong deletes nothing
outside its own profile; see `docs/user/operator-guide.md` for manual removal
of the old app bundle and `~/Library/Application Support/Haeryong/desktop/`.

## Breaking upgrade from `v0.1.0` / pre-`EPIC-015` profiles (schema rev `29` / `31` / `35` -> `36`)

`EPIC-015` is a **breaking change** that retires Haeryong's trusted web UI on
`127.0.0.1:9270`, Browser Connect pairing, `Haeryong Companion.app`, and
Haeryong-hosted Tailscale Serve. (`v0.1.0` uses SQLite schema rev `29`;
`EPIC-018` uses rev `31`; `EPIC-012` uses rev `35`; the headless `EPIC-015`
candidate upgrades in-place to rev `36`.) Before upgrading an existing profile:

1. **Verify Gul prerequisite first:** Install and verify **Gul** `v0.1.1`
   (`Aquarium interface set v1` Rev `1.7.0`, commit `5624be70` or later;
   `gul diagnose --json` reports `ok: true`, `bound`, `local_delivery: verified`)
   and confirm you are comfortable with the CLI/API-retained surfaces documented
   in `docs/operations/known-limitations.md`.
2. **Create a verified coherent backup under the old binary:** Run
   `haeryong backup create` and `haeryong backup verify` on your existing
   pre-`EPIC-015` binary, then stop the old service (`haeryong service stop`).
3. **Install and start the headless candidate:** Extract the verified headless
   archive to a new versioned directory, run `service install` and
   `service start` with the same `--profile` and `--data-dir`. On first startup,
   Haeryong creates a `0600` pre-migration snapshot (`storage/pre-migration-*.sqlite`),
   upgrades SQLite atomically to schema revision `36`, revokes all prior paired
   browser/Companion sessions (preserving their rows as revoked history), strips
   the five retired browser/Tailscale config keys with a visible
   `config_migration_notice` (preserving confirmed retention policy and all
   library/personal/job/receipt/source records verbatim).
4. **Reconnect CLI and register Gul:** Run `haeryong auth connect --profile <PROFILE>`,
   register Gul's exact local/remote `shell_origins` via `haeryong config plan` /
   `config apply --confirmed`, register this profile in Gul via a root locator
   (`kind: root`, profile data dir + profile name -> `<data-dir>/cockpit/api.sock`),
   and create a fresh schema-rev-36 backup once healthy.
5. **Rollback boundary (unverified downgrade):** Completed backups enforce exact
   schema-revision matching on restore. Haeryong writes a `0600` pre-migration
   snapshot (`storage/pre-migration-*.sqlite`) before upgrading to rev `36`, and
   pre-upgrade backups remain matched to their original schema revision (`29`,
   `31`, or `35`), but **restoring an older pre-upgrade backup over a rev-36
   profile with a prior `haeryong` binary (or manually recovering from
   `storage/pre-migration-*.sqlite` with a prior binary) was not executed or
   verified in this gate**. Keep your verified pre-upgrade backup and remove any
   retired `Haeryong Companion.app` bundle only after confirming your Gul
   cutover.

**Qualification limits of this headless release:** Verified on macOS ARM64 with
real Gul `5624be70` (`gul serve` + Chrome `159`), migrated `v0.1.0` (`rev 29`),
`EPIC-018` (`rev 31`), and `EPIC-012` (`rev 35`) profiles, and offline
`ai.enabled: false` canonical `make test` + `make test-deploy`. Native `Gul.app`
WKWebView UI, AppKit manual file dialogs (including Gul directory import;
headless `gul serve` exposes zero non-AppKit import entrypoint), rollback
downgrade restore with a prior binary, real host Tailscale Serve transport
(simulated via mock shim), live AI provider calls in this gate (historical
`EPIC-012` `d480e563` stands), physical second-device/mobile/sleep-wake
recovery, Linux/AMD64 runtime, and Apple Developer ID signing/notarization
remain unqualified.

## Portable agent skill (`skills/use-haeryong/SKILL.md`)

The headless archive includes `skills/use-haeryong/SKILL.md` (version `1.4.1`),
covered by `SHA256SUMS` and matching `haeryong version --json` (`skill` and
`skill_sha256`) and `compatibility.json` (`bundled_skill`).
`compatibility.json` also declares the optional authoring-host companion skill
`stack-diagram` (`https://github.com/caru-ini/stack-diagram`,
`skills/stack-diagram`) in its additive `companion_skills` array (`bundled:
false`, `installed_by_haeryong: false`). Aquarium-managed environments receive
`use-haeryong` updates through the separate Aquarium update bundle
(`dev-setup-global`); installing and updating `stack-diagram` on
Aquarium-managed hosts also belongs to Aquarium's `dev-setup-global`,
registered separately in the external Aquarium repository. Standalone users can
manually inspect or copy the bundled `skills/use-haeryong/SKILL.md` (checking
its digest against `haeryong version --json` `skill_sha256`) and, optionally,
install `stack-diagram` on their authoring host with `npx skills add
caru-ini/stack-diagram` (its Node.js/npm for `npx`, Python 3.9+, icon-fetch
network, and optional Playwright/Chromium prerequisites run only on the
authoring host, never inside Haeryong). Neither archive extraction nor `init`,
`service install`, or `service start` ever modifies `~/.agents/skills/` or
`~/.claude/skills/`.

## Optional AI features (off by default)

AI features are disabled by default (`ai.enabled: false`). To opt in, install
the exact supported Darwin ARM64 Codex executable separately at a stable
absolute path readable by the owner. Check `codex --version` and
`shasum -a 256 /absolute/path/to/codex` against `compatibility.json`. Pass that
absolute path at installation with `service install --provider-binary
/absolute/path/to/codex` (if a LaunchAgent is already installed without it,
stop and uninstall it first, then install again with `--provider-binary` and
start it). Then enable `ai.enabled: true` through `haeryong config plan`
followed by `haeryong config apply --confirmed`, which performs a controlled
daemon restart. The installed service checks the provider pin on use only after
AI is enabled.

Leave `--port` off the install command to use the profile's current
configured listener (`network.listener.port`). Precedence is:
foreground `haeryong daemon run --port` > LaunchAgent install-time `--port`
override > persisted `network.listener.port`. Reserved ports (`9271` retired
Companion, `9272..9273` legacy fixtures, and prior `origin-state/ledger.json`
entries) are permanently rejected. For a durable port change or to migrate off
a LaunchAgent plist that pinned `--port`, update `network.listener.port` via
`config plan` / `config apply --confirmed`, stop the verified service, run
`service uninstall`, run `service install` without `--port`, start the service,
and re-authenticate the CLI with `haeryong auth connect` on the new origin. To
roll back, restore the previous `network.listener.port` (or reinstall the prior
`--port` override) and reconnect on the restored port. Default LaunchAgent
plists preserve scrubbed diagnostic logs under
`<data-dir>/runtime/daemon.stdout.log` and `<data-dir>/runtime/daemon.stderr.log`.

Extract a new package to its own versioned directory and verify its checksums.
Make a verified backup and stop the service using the old package. Run
`service install` from the new executable and then run `service start` with
the same profile and data/volume selection. Reinstall upgrades a recognized
earlier Haeryong plist for that profile. It preserves the profile, data path,
port override and provider path. If the new executable fails, use a previous
package that supports the installed binding and SQLite schema, or follow the
documented recovery path with the verified backup. Earlier unbound packages
need their own verified reinstall procedure before they can start a rollback.

Use `service stop` to stop the daemon explicitly. Use `service uninstall` to
unload the selected LaunchAgent and remove its plist. The library, backups and
separately installed executables remain available after uninstall. Linux
systemd installation is outside this distribution.

Uninstall before intentionally deleting or replacing a profile. A newer
bound LaunchAgent cannot start a different profile created with the same name
and data path. Protected restore into that same profile may legitimately change
the library ID. A missing profile returns conflict, even when there was never
an installation. Initialize a new profile only after verifying the intended
selection has no earlier installation. If an earlier profile or its plist is
unavailable, preserve the current data and the agent. Management derives its
target from the selected profile ID. Recover the verified original selection
before retrying removal. Seek owner recovery help when that identity cannot be
verified, and leave unrelated agents alone.

Unavailable readiness returns exit 5. If the last observation was pending,
retry `service start` with the same selection to check the existing running
or scheduled job. If launchd last reported a stopped job with a nonzero exit,
confirm the job is stopped before running diagnostics. Its last exit can
predate your current command. For diagnostics or headless operation, run
`haeryong daemon run` with the same `--profile`, `--data-dir`, `--volume-root`
and any intended `--port` and `--provider-binary` overrides in a private
terminal. An already active foreground writer makes managed start return
conflict, exit 4. Stop that verified foreground daemon before retrying.
