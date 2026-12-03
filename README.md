# Haeryong

Haeryong keeps complete, versioned plan, result report, decision request, investigation and explanation directories in a private library. Read their HTML and interactive pages in your local browser or the bundled companion app. Search Korean text, code symbols and exact page regions, then keep your own Review, Notes and Revisit state. Each version preserves its original files, links and optional source evidence. Internal AI features ship disabled by default (`ai.enabled: false`), so no Codex binary is required for Plan/Report authoring, drafting, reading, review or backup.

## Install and connect

The selected initial distribution is macOS ARM64, with the headless `haeryong` binary, a per-user LaunchAgent and your local browser (`http://127.0.0.1:9270`) as the primary release path. Verify the outer archive checksum and the extracted package checksums before running the executable. The package compatibility manifest (`compatibility.json`) records the exact supported binaries, toolchain, bundled portable skill (`skills/use-haeryong/SKILL.md` v1.4.0), and optional authoring-host companion skills (`companion_skills`, declaring `caru-ini/stack-diagram` with `bundled: false` and `installed_by_haeryong: false`). AI is off by default; to opt in later, [select the pinned provider and enable AI](docs/user/operator-guide.md#configure-codex-before-ai-work).

```sh
./haeryong version --json
./haeryong init --profile default
./haeryong service install --profile default
./haeryong service start --profile default
./haeryong service status --profile default
```

Open `http://127.0.0.1:9270` in your local browser, verify the selected service and follow the [Browser Connect pairing steps](docs/user/operator-guide.md#connect-to-one-library). The selected profile's configured port can differ. `Haeryong Companion.app` is bundled in the companion archive, but initial first-device pairing through the Companion UI remains unverified—pair through Browser Connect first (closing the companion leaves the service running). Use `service stop` to stop the daemon, or `service uninstall` to unload and remove its LaunchAgent while preserving the library.

See the [package instructions](packaging/INSTALL.md) for verified upgrade, rollback and portable skill (`skills/use-haeryong/SKILL.md`) verification steps, and [deployment](docs/operations/deployment.md) for protected private access and recovery. Neither archive extraction nor CLI/daemon operations modify `~/.agents/skills/`. This release scope covers macOS ARM64 and selected same-host private Chrome. Physical second-device and mobile-browser use, Linux and AMD64 runtime remain unverified. The distribution has no Developer ID signing or notarization.

## Use the library

- Import a complete result directory or ZIP when a page depends on other files, with an optional `document_purpose` (`plan`, `result_report`, `decision_request`, `investigation`, or `explanation`) in web Import or CLI `--metadata`. An individual file import reads only the selected file. Choose ZIP, native or CLI input when the directory has empty folders or stored links your browser picker does not represent.
- Use external local authoring (`authoring open`/`submit`/`release`) and the Library **`초안`** screen (`features.drafts`) to preview, replace, reject or explicitly publish complete drafts without enabling AI.
- Open the exact version in Reader. Use Files/Pages for its original contents, Review for version-level state and Notes for page or region anchors. Use Library purpose filters to find current or historical results, and use `/settings` for sessions, sources, retention, backup and optional AI settings.
- Optional AI features (`Ask`, `Generation`, semantic scans and background scheduling) stay hidden and fail closed until you install the pinned Codex binary with `--provider-binary` and opt in via `/settings/ai` or confirmed `config plan`/`config apply`. Compare any AI answer's exact captured input and citations with later source verification; a stale base leaves a candidate as a draft.
- Create a verified host-local backup for restore. Export selected explanation files separately for portability. Backups, restore and portable exports have different authority and content boundaries.

For private browser use, configure Tailscale Serve, pair its trusted HTTPS origin and provision a separate renderer mapping for each exact version you intend to open. See the [renderer setup](docs/operations/deployment.md#current-controlled-private-browser-setup-task-007-01). When opting into AI, verify the separately installed Codex binary against `compatibility.json`, pass its stable absolute path to `service install --provider-binary`, enable `ai.enabled: true` (controlled restart) and check `haeryong providers status` before submitting AI work.

[Operator guide](docs/user/operator-guide.md) · [CLI contract](docs/contracts/cli.md) · [Known limitations](docs/operations/known-limitations.md) · [Project documentation](docs/README.md)
