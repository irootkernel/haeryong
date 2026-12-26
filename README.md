# Haeryong

Haeryong keeps complete, versioned plan, result report, decision request, investigation and explanation directories in a private headless library service. Interactive reading, search, Review, Notes, Revisit, drafts, retention settings, wiki-manager inspection, and external Tailscale access are owned by **Gul** over Haeryong's owner-only Cockpit Unix-domain socket and single-port opaque-sandbox renderer (`/r/`, `/rd/`, `/__haeryong/loader.js`), while local CLI and owned-skill workflows connect directly on loopback via `haeryong auth connect`. Each version preserves its original files, links and optional source evidence. Internal AI features ship disabled by default (`ai.enabled: false`), so no Codex binary is required for Plan/Report authoring, drafting, reading, review or backup.

## Install and connect

The selected distribution is the macOS ARM64 headless `haeryong` binary managed by a per-user LaunchAgent on loopback (`127.0.0.1:9270` by default). Verify the outer archive checksum and the extracted package checksums before running the executable. The package compatibility manifest (`compatibility.json`) records the exact supported headless binary, toolchain, retained `haeryong-loader-v3` renderer loader, bundled portable skill (`skills/use-haeryong/SKILL.md` v1.4.1), and optional authoring-host companion skills (`companion_skills`, declaring `caru-ini/stack-diagram` with `bundled: false` and `installed_by_haeryong: false`). AI is off by default; to opt in later, [select the pinned provider and enable AI](docs/user/operator-guide.md#configure-codex-before-ai-work).

```sh
./haeryong version --json
./haeryong init --profile default
./haeryong service install --profile default
./haeryong service start --profile default
./haeryong service status --profile default
./haeryong auth connect --profile default
./haeryong status --profile default
```

Authenticate local CLI and owned-skill callers with `haeryong auth connect` (HMAC-signed loopback `POST /local/v1/owner-sessions`). For interactive browsing and remote Tailscale access, register Haeryong in **Gul** (`v0.1.1` / `Aquarium interface set v1` Rev `1.7.0` or later) using a root locator (`kind: root`, profile data dir + profile name, which resolves `<data-dir>/cockpit/api.sock`) and register Gul's exact shell origin(s) locally in Haeryong (`shell_origins`). Haeryong's trusted web UI shell, Browser Connect pairing, `Haeryong Companion.app`, and Haeryong-hosted Tailscale exposure switch have been retired in `EPIC-015` (requests to removed shell or pairing routes return typed JSON `404`). Use `service stop` to stop the daemon, or `service uninstall` to unload and remove its LaunchAgent while preserving the library.

See the [package instructions](packaging/INSTALL.md) for breaking-upgrade prerequisites, verified upgrade, rollback and portable skill (`skills/use-haeryong/SKILL.md`) verification steps, and [deployment](docs/operations/deployment.md) for Gul cockpit registration and recovery. Neither archive extraction nor CLI/daemon operations modify `~/.agents/skills/`. This release scope covers macOS ARM64 headless operation with real Gul (`5624be70`) via same-host Chrome. Native `Gul.app` WKWebView UI, physical second-device and mobile-browser use, sleep/wake recovery, Linux and AMD64 runtime remain unverified. The distribution has no Developer ID signing or notarization.

## Use the library

- Import a complete result directory or ZIP via `haeryong import` (or Gul's local directory import) when a page depends on other files, with an optional `document_purpose` (`plan`, `result_report`, `decision_request`, `investigation`, or `explanation`) via CLI `--metadata`. An individual file import reads only the selected file. Choose CLI or ZIP input when preserving empty folders or stored links.
- Use external local authoring (`authoring open`/`submit`/`release`) and Gul's Library Drafts view (or `haeryong drafts`) to preview (`/rd/`), replace (local CLI/API), reject, or explicitly publish complete drafts without enabling AI.
- Open the exact version in Gul Reader (opaque-sandbox `/r/` renderer). Use Files/Pages for original contents, Review for version-level state, Revisit for document flags, Notes for anchored annotations, and Gul Settings/CLI (`haeryong config`, `haeryong auth sessions`, `haeryong sources`, `haeryong backup`) for retention, sessions, sources, backup, and optional AI settings.
- Optional AI features (`Ask`, `Generation`, semantic scans, wiki-manager runs, and background scheduling) stay disabled and fail closed (`503 FEATURE_NOT_READY`) until you install the pinned Codex binary with `--provider-binary` (or configure Dolgorae for wiki manager) and opt in via confirmed `haeryong config plan`/`config apply`. Compare any AI answer's exact captured input and citations with later source verification; a stale base leaves a candidate as a draft.
- Create a verified host-local backup for restore (`haeryong backup create` / `backup verify`). Export selected explanation files separately for portability (`haeryong export create`). Backups, restore and portable exports have different authority and content boundaries.

For remote Tailscale access, configure Tailscale Serve on **Gul** (the sole external gateway) and register Gul's remote HTTPS shell origin in Haeryong's `shell_origins`; Haeryong remains loopback-only. When opting into AI, verify the separately installed Codex binary against `compatibility.json`, pass its stable absolute path to `service install --provider-binary`, enable `ai.enabled: true` via confirmed `config plan`/`config apply` (controlled restart) and check `haeryong providers status` before submitting AI work.

[Operator guide](docs/user/operator-guide.md) · [CLI contract](docs/contracts/cli.md) · [Known limitations](docs/operations/known-limitations.md) · [Project documentation](docs/README.md)
