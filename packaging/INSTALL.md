# Haeryong for macOS ARM64

From the download directory, verify the archives against the outer checksum
sheet with `shasum -a 256 -c SHA256SUMS` before extracting. After extraction,
run the same command inside the selected package directory to verify its
contents. The compatibility manifest identifies the tested Go, Wails, package,
provider, SQLite and API versions. These archives have no Developer ID signing
or notarization. Gatekeeper behavior on other machines is unverified.

The primary release path is the headless `haeryong` binary managed by a per-user
LaunchAgent and accessed from your local browser at `http://127.0.0.1:9270`.
Keep the headless executable at a stable path owned by your user. Initialize a
new library explicitly before installing its service. Use the same profile and
any explicit data directory on every command.

```sh
# Primary path: from the extracted headless archive.
HAERYONG_BIN=./haeryong
# In the companion archive, use this path instead.
# HAERYONG_BIN='./Haeryong Companion.app/Contents/MacOS/haeryong'
"$HAERYONG_BIN" version --json
"$HAERYONG_BIN" init --profile default
"$HAERYONG_BIN" service install --profile default
"$HAERYONG_BIN" service start --profile default
"$HAERYONG_BIN" service status --profile default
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

Open `http://127.0.0.1:9270` in your local browser (or the configured listener
port) and complete first-device pairing on the browser's Connect screen against
the verified daemon, confirming the library identity before remembering the
device. A configured Tailscale connection uses single-port HTTPS on the same
configured port (`https://<host>.ts.net:<port>`) enabled through
`network.remote_enabled: true` and `network.external_base_url` (which
auto-reconciles `network.allowed_origins` before impact preview and commit),
paired with persistent `tailscale serve --bg --https=<port> http://127.0.0.1:<port>`
(unlike foreground `tailscale serve`, `--bg` survives terminal exit; never
enable Funnel and preserve unrelated Serve routes). Changing the listening port
or Tailscale origin requires explicit browser and CLI re-authentication on the
new origin. AI features (`ai.enabled: false`), automatic purge, and private
exposure are off by default, and maintenance starts in manual mode. No Codex
executable is required for Plan/Report viewing, local drafting, review, notes,
search, or backup.

`Haeryong Companion.app` is bundled alongside the headless executable in the
companion archive and connects from its fixed app origin,
`http://127.0.0.1:9271`. Initial first-device pairing through the Companion UI
is unverified; pair first through Browser Connect at `http://127.0.0.1:9270`
and protected local approval (the typed native approval flow and remembered
Companion attach were exercised). Quitting the companion leaves the service
running.

The companion's explicit Start action runs its detached sibling `haeryong`
with `daemon run` outside launchd management. It uses the companion's selected
options and does not read the LaunchAgent's port or provider override. To
switch that profile to installed management, verify the current instance,
stop it with `service stop`, then use `service start` with the same selection.

The companion's `Contents/MacOS/haeryong-companion --version` and the
compatibility manifest report the full package identifier, including
prereleases. macOS bundle version fields use the numeric part.

## Portable agent skill (`skills/use-haeryong/SKILL.md`)

Both the headless and companion archives include byte-identical
`skills/use-haeryong/SKILL.md` (version `1.4.0`), covered by `SHA256SUMS` and
matching `haeryong version --json` (`skill` and `skill_sha256`) and
`compatibility.json` (`bundled_skill`). `compatibility.json` also declares the
optional authoring-host companion skill `stack-diagram`
(`https://github.com/caru-ini/stack-diagram`, `skills/stack-diagram`) in its
additive `companion_skills` array (`bundled: false`, `installed_by_haeryong:
false`). Aquarium-managed environments receive `use-haeryong` updates through the separate
Aquarium update bundle (`dev-setup-global`); installing and updating
`stack-diagram` on Aquarium-managed hosts also belongs to Aquarium's
`dev-setup-global`, registered separately in the external Aquarium repository.
Standalone users can manually inspect or copy the bundled
`skills/use-haeryong/SKILL.md` (checking its digest against `haeryong version
--json` `skill_sha256`) and, optionally, install `stack-diagram` on their
authoring host with `npx skills add caru-ini/stack-diagram` (its Node.js/npm for
`npx`, Python 3.9+, icon-fetch network, and optional Playwright/Chromium
prerequisites run only on the authoring host, never inside Haeryong). Neither archive extraction nor
`init`, `service install`, or `service start` ever modifies `~/.agents/skills/`
or `~/.claude/skills/`.

## Optional AI features (off by default)

AI features are disabled by default (`ai.enabled: false`). To opt in, install
the exact supported Darwin ARM64 Codex executable separately at a stable
absolute path readable by the owner. Check `codex --version` and
`shasum -a 256 /absolute/path/to/codex` against `compatibility.json`. Pass that
absolute path at installation with `service install --provider-binary
/absolute/path/to/codex` (if a LaunchAgent is already installed without it,
stop and uninstall it first, then install again with `--provider-binary` and
start it). Then enable `ai.enabled: true` through `/settings/ai` or
`haeryong config plan` followed by `haeryong config apply --confirmed`, which
performs a controlled daemon restart. The installed service checks the provider
pin on use only after AI is enabled.

Leave `--port` off the install command to use the profile's current
configured listener (`network.listener.port`). Precedence is:
foreground `haeryong daemon run --port` > LaunchAgent install-time `--port`
override > persisted `network.listener.port`. Reserved ports (`9271` frozen
Companion, `9272..9273` legacy fixtures, and prior `origin-state/ledger.json`
entries) are permanently rejected. For a durable port change or to migrate off
a LaunchAgent plist that pinned `--port`, update `network.listener.port` via
`config plan` / `config apply --confirmed`, stop the verified service, run
`service uninstall`, run `service install` without `--port`, start the service,
re-authenticate on the new origin, and cut over Tailscale Serve with
`tailscale serve --bg --https=<port> http://127.0.0.1:<port>`. To roll back,
restore the previous `network.listener.port` (or reinstall the prior `--port`
override) and point `tailscale serve --bg` back to the restored port. Default
LaunchAgent plists preserve scrubbed diagnostic logs under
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
