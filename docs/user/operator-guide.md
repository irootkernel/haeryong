# Operator guide

Use equivalent build versions of the macOS ARM64 executable and `Haeryong Companion.app`. Start with the
[archive and LaunchAgent instructions](../../packaging/INSTALL.md). They cover checksum verification, stable
binary paths, install, startup, upgrades, rollback and uninstall. The [release limitations](../operations/known-limitations.md)
identify which other environments and features remain outside this release.

## Connect to one library

From the extracted headless package, run `./haeryong version --json` and compare the package compatibility
manifest. Use the same `--profile` and any explicit `--data-dir` on every local service command. With that
profile initialized, choose the provider path before install if AI is required. Run `service install`,
`service start` and `service status` from `haeryong`. Read the configured endpoint from status or
authenticated `haeryong doctor`. Open the configured loopback address or select the same ready
service in the matching Companion. Look for the expected
library. Browser Connect (`Haeryong 연결`) shows `이 장치 기억` before `연결 코드 요청`. In the
Companion, select the ready local service and request the code once the connection check finishes.
The Companion adopts the approved local credential without a remember checkbox. Ordinary first-device
pairing through that native UI remains [unverified](../operations/known-limitations.md#observed-walkthrough-issues);
the protected typed flow and remembered attach were exercised. An already connected owner client can
approve a matching request. For the first device, run
`haeryong auth pairings --profile default` on the daemon host, then run
`haeryong auth approve PAIRING_ID --profile default` with the exact `code`, `origin`, `etag` and unique
`operation_id` JSON on standard input. Verify the displayed code and origin before approval. See the
[protected pairing contract](../contracts/authentication.md). CLI users can start with `haeryong auth connect`
and verify the remembered binding with authenticated `haeryong status`.

If the Companion produces no code and the local pairing queue has no matching request, open
the same ready library in Chrome and enroll from Browser Connect. On a private route, use
that route's configured trusted management origin. Approve the browser's exact request,
then continue in that browser. Browser enrollment grants that browser its own session.
Companion enrollment still requires a visible native pairing request or an existing valid
Companion credential. The typed native test established the native approval and adoption path.

Use `service stop` from the owning account to stop the daemon. Closing the Companion leaves it running.
`service uninstall` unloads the selected LaunchAgent and preserves the library. For an upgrade, verify a new
versioned archive and a coherent backup, stop the old service and reinstall with the new executable. Preserve
the selected profile directory. LaunchAgent overrides remain in effect on reinstall. The package instructions
describe changing those overrides and what to do when the original service binding cannot be verified.

## Import, find and review an explanation

Register the project with `haeryong projects register --name NAME --json`. To use project files with
Ask or Generation, select its `원본` page and use `출처 설정 편집`. Confirm the source identity and read scope,
approve the source, and explicitly allow the selected provider on it. A project default grants no
source access by itself. Use **Import** (`가져오기`) for a complete directory or ZIP. Pick an individual HTML file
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

Set `document.purpose` to `explanation` in the import metadata for this purpose-filtered example. See the [metadata contract](../contracts/cli.md#document-purpose-metadata-task-011-01).

In Reader, use **Files/Pages** (`페이지 및 파일`) for exact pages and original assets. Review is a separate explicit operation on
the entire version. Notes can keep a particular page, region and captured context. Open `근거 패널` to find the Notes, Ask and Links tabs. **Revisit** is a document-level
flag. Pinned references open the exact historical version and page. A revised directory gets its own immutable
version. For profile-local editing, use the [authoring commands](../contracts/local-authoring.md), then review and
publish the complete draft explicitly. The current purpose is visible in the resulting version and filters.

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

The supported pin is Codex 0.164.0 Darwin ARM64 with SHA-256
`d8990e3ee7acfbc26f91265b12a1a83f0fee40d0e0f8f1f40a37d4ec21f499cf`. Verify `codex --version` and the
executable digest against `compatibility.json`. Use a stable preinstalled absolute executable path for the
owning user's LaunchAgent. For an initialized profile before the first installation:

```sh
haeryong service install --profile default --provider-binary /absolute/path/to/codex
haeryong service start --profile default
haeryong providers status --profile default --json
```

If a LaunchAgent is already installed without the intended provider path, stop and uninstall it from the
same profile, then install it again with the path and start it. An ordinary reinstall preserves the existing
override. Uninstall preserves the library. See [the service instructions](../../packaging/INSTALL.md).

Provider status uses the owner credential, verifies current host-local availability and can report unknown quota.
It does not start a model turn. Resolve pin, path and login concerns before submitting work. Use Sources to inspect
what the selected project can read. Reader Ask uses the selected exact version and captured source scope, and keeps
saved questions and citations. Generation offers `초안으로 보관` or an explicit publication request on the selected base version. A change to the base leaves the result as a draft. If an acknowledged job stops or the outcome
is unknown, recover its existing job and operation receipts before authorizing another attempt. See the
[CLI provider commands](../contracts/cli.md#provider-transport-selection-and-status-task-006-03) and
[saved Ask record](../testing/saved-questions.md).

A ready status and a catalog entry do not establish model access. In the release walkthrough the selected
ChatGPT account rejected `gpt-6.2-sol` with `model_not_found`. Both corrected requests succeeded with
explicit `"model": "gpt-6.1-sol"` and `"effort": "high"` fields in their CLI request JSON. Model and effort overrides are request fields on CLI/API. The browser and Companion controls select the provider. See the [actual live smoke](../testing/release-owner-walkthrough.md#live-smoke-outcome).

The [accepted agent walkthrough](../testing/release-owner-walkthrough.md#owner-uat-disposition) used the installed surfaces described there. Owner usability remains unmeasured.

## Maintain, copy and recover

Configure schedules, policy and retention explicitly in Settings or through a revisioned `config plan` and
`config apply`. Manual-only maintenance and indefinite retention are the defaults. Set an explicit current scope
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
