# Haeryong

Haeryong keeps complete, versioned explanation directories in a private library. Read their HTML and interactive pages in a browser or the companion app. Search Korean text, code symbols and exact page regions, then keep your own Review, Notes and Revisit state. Each version preserves its original files, links and optional source evidence.

## Install and connect

The selected initial distribution is macOS ARM64. Verify the outer archive checksum and the extracted package checksums before running the executable. Use matching headless and companion packages. The package manifest records the exact supported binaries and toolchain. For AI use, [select the pinned provider before installing](docs/user/operator-guide.md#configure-codex-before-ai-work).

```sh
./haeryong version --json
./haeryong init --profile default
./haeryong service install --profile default
./haeryong service start --profile default
./haeryong service status --profile default
```

Open `http://127.0.0.1:9270` or the matching `Haeryong Companion.app`. Verify the selected service and follow the [browser or Companion pairing steps](docs/user/operator-guide.md#connect-to-one-library). The selected profile's configured port can differ. Closing the companion leaves the service running. Use `service stop` to stop it, or `service uninstall` to unload and remove its LaunchAgent while preserving the library.

See the [package instructions](packaging/INSTALL.md) for verified upgrade and rollback steps and [deployment](docs/operations/deployment.md) for protected private access and recovery. This release scope covers macOS ARM64 and selected same-host private Chrome. Physical second-device and mobile-browser use, Linux and AMD64 runtime remain unverified. The distribution has no Developer ID signing or notarization.

## Use the library

- Import a complete result directory or ZIP when a page depends on other files. An individual file import reads only the selected file. Choose ZIP, native or CLI input when the directory has empty folders or stored links your browser picker does not represent.
- Open the exact explanation version in Reader. Use Files/Pages for its original contents, Review for version-level state and Notes for page or region anchors. Use Library purpose filters to find current or historical results.
- Use approved source and provider settings before Ask, Generation or semantic scans. Compare the answer's exact captured input and citations with later source verification. Choose a draft for review or explicitly request publication on the selected base version. A stale base leaves the result as a draft.
- Create a verified host-local backup for restore. Export selected explanation files separately for portability. Backups, restore and portable exports have different authority and content boundaries.

For private browser use, configure Tailscale Serve, pair its trusted HTTPS origin and provision a separate renderer mapping for each exact version you intend to open. See the [renderer setup](docs/operations/deployment.md#current-controlled-private-browser-setup-task-007-01). AI requires the exact separately installed Codex binary from the package compatibility manifest. Give the LaunchAgent the stable absolute binary path during install and verify the running service with `haeryong providers status` before submitting AI work.

[Operator guide](docs/user/operator-guide.md) · [CLI contract](docs/contracts/cli.md) · [Known limitations](docs/operations/known-limitations.md) · [Project documentation](docs/README.md)
