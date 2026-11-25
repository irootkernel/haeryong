# TASK-010-01 macOS distribution candidate

[Task scope](../tasks/EPIC-010/TASK-010-01.md) ·
[Install and upgrade](../operations/deployment.md#macos-arm64-distribution) ·
[CLI contract](../contracts/cli.md#local-release-compatibility-and-service-lifecycle-task-010-01)

## Candidate and focused checks

The candidate has base commit `17c9eca471c2502d8342009d743410fa50492d69`.
The private `0.1.0-rc.1` packages came from product tree
`c3e184275b1a576d99c71c00cfa8533dc9011a43`. The packaging build-input digest is
`79a703aef3d320a83f22d24c3b8d42dcc23dddcd176e90fe2079d74462206ef8`.
Two invocations of the macOS packaging command with the same source, version
and host toolchain produced byte-identical archives:

| Archive | SHA-256 |
| --- | --- |
| `haeryong-0.1.0-rc.1-darwin-arm64.tar.gz` | `6dc91e7b5c203bf68178062dc6217f03373f64fc93c78780329004def84dec70` |
| `haeryong-companion-0.1.0-rc.1-darwin-arm64.tar.gz` | `0da7695351b9c0fd5f0f263c4db35c24478b90167cfd8405cafa0e3ec2365070` |

`python3 -B packaging/build_macos.py --candidate --version 0.1.0-rc.1 --go PINNED_GO --output NEW_PATH`
verified the committed browser assets and built the native assets. The selected
host was macOS ARM64 27.0.1 (26A434), Go 1.27.1, Wails v3.0.0-beta.28,
Node v26.7.0 and Xcode 27.2 (27B52). Both archive checksum lists verified after
extraction. The embedded headless executable matched the standalone one byte
for byte. Mach-O linkage and Go build settings confirmed a CGO-free headless
binary, no Wails/AppKit/WebKit/Node dependency in that binary and no selected
test, native-automation, live-provider or replay build tag in either binary.
Its version command ran with an OS-only PATH and reported SQLite revision 29,
runtime product API 1.0 and the owned skill and Codex pin. The headless
package does not contain the Codex binary. The exact 0.164.0 Darwin ARM64
binary digest was checked separately, with zero live product-provider calls.

- **T-010-01-01.** The extracted daemon ran directly from the user LaunchAgent
  without a development server. The actual untagged packaged Wails app showed
  its native connect shell and confirmed the selected scratch daemon. Quit from
  the app menu exited zero. Authenticated `service status` returned the same
  running daemon instance afterwards.
- **T-010-01-02.** The isolated fresh install kept the default 127.0.0.1:9270
  listener, disabled remote exposure and disabled automatic purge. An install
  from another executable path while running was refused and left the plist
  unchanged. Authenticated Stop withdrew discovery. Reinstall from the bundled
  executable preserved the selected profile, stored provider path and policy
  bytes. Start retained the library, imported version and remembered scratch
  owner session and acquired a new daemon instance.
- **T-010-01-03.** Uninstall drained the running instance, unloaded the exact
  profile-ID job and removed its plist. A real backup verified before and
  after, with matching file hashes. The selected SQLite library, unrelated
  initialized profile, other LaunchAgent path/inode/mtime records and Tailscale
  Serve readback were preserved. A network-disabled local Linux ARM64 container
  returned exit 5/`UNAVAILABLE` for install, start and uninstall.
- **Process binding correction.** A foreground daemon can acquire the profile
  writer after the managed start preflight or after a managed process exits.
  Managed start and uninstall require the protected discovery process ID
  to match the one observed for that LaunchAgent. The fixture replaced only
  the process ID in a disposable live record. Both managed commands refused
  it, and the ordinary authenticated status still reported the same live
  instance and the plist stayed present. Restoring the matching record
  allowed verified start and graceful uninstall. The focused race test covers
  present, mismatched and legacy PID-less discovery.
- **DF-04.** The current Go 1.27.1 runner's `go_suite` was exercised with its
  standard Ginkgo `--output-dir` and relative report argument on
  `cmd/haeryong` and `internal/webassets`. All 21 selected unit specs passed
  and neither suite acquired new package-local directories. The runner after
  `0103741` did not reproduce the reported residue in this selection.
- **DF-06.** Reader and Versions share the status-and-reason classifier.
  Reader's version header distinguishes absent metadata, an empty source
  declaration and an error. Chrome exercised a real `metadata_not_supplied`
  response in the scratch-origin build with the same embedded frontend,
  then independently supplied the unavailable-version and generic 404
  responses at that request. Both showed the error without an absence label.
  Reader keyboard interaction still worked.
- **Supplemental checks.** Frontend typecheck, Node tests and browser/native
  build verification passed through the package command. The pinned
  `go -C desktop test -race -count=1 ./...` and
  `go -C desktop vet ./...` passed. Xcode emitted duplicate ObjC-library and
  deployment-version linker warnings. Runtime acceptance here is for the
  observed macOS ARM64 host.

## Earlier attempts and remaining checks

The first application termination transport timed out after the compiled app
served the native UI. A second process-signal attempt terminated before a
normal app quit was established. The separate menu-driven acquisition above
established normal quit and independent daemon lifetime. Companion startup
created an initially absent credential directory. The fixture ran without
desktop pairing or credential adoption, removed that empty directory and
preserved its existing parent. An early backup invocation omitted the custom
fixture data directory and was refused with exit 5. The corrected acquisition
passed with the explicit directory and the same package bytes.

The first untagged Chrome fixture received the real 404 but did not establish
a usable scratch Reader renderer. Its retry also did not reach the renderer.
The existing per-user origin marker and ledger modification times predated
both attempts. The passing Reader check used the standard isolated test-state
tag on the same source and embedded assets. The release packages are untagged.

The earlier Canonical Common on tree
`02024e4517eb255a7fe07aa5baec77b4a1036c52` passed prepare. The Coordinator
cancelled the affected unit run after confirming the process-binding gap.
The leaf returned 143 and Make returned 2. The earlier tree earns no aggregate
pass. The first corrected fixture established menu quit and independently
running daemon. Its start-rejection assertion required one exact timeout
message. The CLI reported an unavailable status with a different diagnostic.
The follow-up checked the expected status and unchanged live custody.

## Replacement gate and supplemental proof

- `make test KEEP_GOING=1` exited zero on corrected tree
  `c3e184275b1a576d99c71c00cfa8533dc9011a43`. Prepare, unit, integration,
  persistence and E2E passed. Go passed 232 unit, 103 integration and
  1,333 persistence specs. Python passed 135 unit, 126 integration and
  118 E2E cases. This evidence section and its regenerated manifest were
  added after the run. The tested product and test inputs are identical.
- On the corrected source, the complete desktop module
  `go -C desktop test -race -count=1 ./...` and `go -C desktop vet ./...`
  exited zero using Go 1.27.1. Linker warnings retain the host scope above.
- An isolated clean checkout of the same tree exercised
  `packaging/build_macos.py` without `--candidate`. Both archives passed
  SHA-256 readback and recorded the checkout commit in the binary and
  compatibility manifest. The commit was generated in the disposable test
  checkout. Final release packages still require the actual release commit.
- A fresh isolated LaunchAgent started the exact corrected headless
  archive on an unused loopback port. A read-only SQLite query found initial
  config revision 1 with `maintenance.schedule.mode=manual`. Authenticated
  status matched the started instance. The job, plist and temporary profile
  were removed after the check.

Independent technical review and member acceptance are pending.
The artifacts are private review candidates. Developer ID signing and
notarization were unavailable on the selected host. The selected release's
later recovery, private web access, integrated readiness and user acceptance
retain their ordered owners. Final packages require the clean release commit
identity and the corresponding qualification record.

## First Herdr review and RC 2 correction

The first Herdr assessment reviewed staged tree
`3a8713bdf001bce0aa40607f49ddb8772684faf1` and requested revision.
Reconstruction from the original pre-stage inputs established the RC 1
artifact lineage. Staging had removed the deleted generated asset from the
digest enumeration. The missing-lineage finding was invalid. Candidate hashing
now uses only present build inputs. Recomputing the RC 2 digest with the
actual R1 index and a separate base index gave the same result.

Two private `0.1.0-rc.2` builds of product tree
`d28e102d1c43be20d4240abb2c2178f88bf20b98` on the selected host toolchain
produced byte-identical artifacts. The build-input digest was
`1e7a7b09ffd1d3a869d643145494cf91ea835ad0270dc71eff198b1d8c626722`.

| Archive | SHA-256 |
| --- | --- |
| `haeryong-0.1.0-rc.2-darwin-arm64.tar.gz` | `1a59677f8649fbeebe3fffb62a88d101398d8b18432c58ad2244dcc8b1d9d910` |
| `haeryong-companion-0.1.0-rc.2-darwin-arm64.tar.gz` | `72a6ee34cad3bc1cae36591b988d0a30a86fce2fbac2f2485e83589da0462aab` |

- The headless executable remained untagged, CGO-free, and byte-identical to the
  companion archive's sibling daemon. The companion build settings recorded
  Wails' `production` tag, with the debug, devtools, test and provider tags
  absent. Its executable, manifest and bundle's package field recorded the
  full prerelease identifier. The actual packaged app verified the local
  daemon from its connect screen. App menu Quit exited zero. Authenticated
  status still reported the same running daemon afterwards.
- A fresh launchd install and start used an isolated initialized profile.
  Before the first start, an owned loopback test listener occupied the
  configured port. The failed launch reported `not running`, last exit code
  4 and the foreground recovery command with an unavailable response.
  Releasing the fixture listener allowed managed start. The installed defaults
  included loopback, private exposure and purge disabled, and manual
  maintenance at config revision 1.
- A running executable-path replacement returned conflict and preserved the
  plist. After authenticated stop, reinstall from the companion's identical
  daemon preserved options, policy, profile, remembered scratch owner, and the
  imported version. A deliberately mismatched private process receipt made
  both managed start and uninstall return denied. The ordinary authenticated
  instance and installed plist were still present. Restoring the matching
  receipt allowed verified start and graceful uninstall, with the library,
  verified backup, unrelated scratch profile, LaunchAgents and Tailscale
  Serve records preserved.
- A strict ordinary CLI built from the initial base commit authenticated the
  current daemon through the unchanged `endpoint.json` shape. The current
  ordinary CLI in turn authenticated and stopped the earlier foreground
  daemon without the process receipt. Managed PID and instance binding remains
  required.
- Six focused Go race specifications and five targeted headless E2E cases
  passed. The integration test observed the explicitly absent GUI result
  through the injected launchctl seam and checked the real generated plist.
  Ambiguous domain errors refused the install without creating the directory.
  The native absent-domain diagnostic was separately observed from launchctl.
  There was no actual logout/login or separate no-GUI user session during
  the package lifecycle drill.

RC 1’s tagged Chrome DF-06 result applies to the unchanged Reader and embedded
browser inputs. The earlier full Canonical Common remains evidence for its
recorded tree. RC 2 Common passed prepare and unit, including 235 Go and 135
Python cases. The run was deliberately cancelled in integration after the
independent work assessment identified the startup defect below. The test
process returned 143 and Make returned 2. Six test executables left by that
cancellation were identified and removed after the runner stopped. DF-04
tracks package-local scratch directories separately.

## RC 3 startup recovery

An abruptly killed daemon can leave its endpoint and process records on disk.
The new launchd PID can become visible before its process publishes matching
discovery. Start now waits through an unauthenticated stale publication within
its existing deadline. It authenticates the current identity, rechecks the
launchd PID and requires the private process record to bind that identity to
the same PID. A live authenticated publication that still fails that binding
returns `DENIED`.

The focused Go race check exercised stale discovery on a port already reused
by a fresh instance. The old instance's challenge returned HTTP 401. Start
acknowledged the fresh discovery after publication and denied a live
wrong-process record in the same test.

Two actual macOS user launchd fixtures used the exact archived headless
binaries, separate scratch profiles and free nondefault loopback ports. Each
verified the old PID and signed instance, killed that owned process and checked
that both discovery files kept their old bytes. A scratch wrapper held the
replacement PID before executing the exact archived binary. RC 2 returned
`DENIED`, exit 3, while that PID was waiting. RC 3 waited through the same
state. After release it returned exit 0 with a new authenticated instance
bound to the observed launchd PID and the original library. The first native
acquisition missed its readiness deadline. Its isolated job and profile were
cleaned after authenticating the eventual replacement and the repeated
acquisition observed both variants.

In the RC 3 fixture, a live sidecar with the old PID made managed start and
uninstall return `DENIED`, exit 3. Ordinary status kept reporting the same
authenticated instance and the plist stayed unchanged. Restoring the sidecar
allowed verified start and graceful uninstall. Both fixture jobs and plists
were absent afterwards, their discovery files were gone and their ports no
longer accepted connections. Uninstall preserved each profile. The fixture
then removed its own scratch profiles.

Two private `0.1.0-rc.3` builds from the same inputs produced matching archive
checksums. Both used product tree `dd5e3d9ea508481c8620418c8244baaff4f8ccc3`
and build-input digest
`52c10a4fa2ab25fddbc49f6d9dce4e222ceaaa935432717e29072f2e28573b2b`.

| Archive | SHA-256 |
| --- | --- |
| `haeryong-0.1.0-rc.3-darwin-arm64.tar.gz` | `1e6a1820c9d016d0b6cc714106859f05f09747ff5ae6b449c487842859af4284` |
| `haeryong-companion-0.1.0-rc.3-darwin-arm64.tar.gz` | `0d3f89163dcee1d25197153a49e18ce7b23781e2158e702d2086f8ec4f3ca030` |

The production companion and Reader observations above retain their recorded
runtime scope. The RC 3 supplement exercised the native service manager and
built both archives.

### RC 3 complete checks

Both full executions used tree `dd5e3d9ea508481c8620418c8244baaff4f8ccc3`.
The first passed prepare, unit, integration and persistence. Pytest reached
its 90-minute E2E limit after 114 passes, one F12 streaming-import failure
and five cases without a terminal result. The timeout prevented a final
traceback and JUnit report. The precise cause of the F12 failure remains
unknown. A separate execution on the same source passed that F12 case
and all five incomplete cases, with the original per-case checks intact.

A complete `make test KEEP_GOING=1` retry on the same tree exited zero
with the original stage limits. All five stages passed. Go passed 235 unit,
106 integration and 1,333 persistence specs. Python passed 135 unit,
126 integration and 120 E2E cases, including the F12 case, the five
previously incomplete cases and the new platform/precondition coverage.
The staged second-review tree `3dc2d1dcaaa5ad67bc1a6a66cbf17e49fdb43353`
added the successful evidence record and its index and manifest. Its product
and test inputs match the tested RC 3 tree.

The DF-04 comparison found zero package-local `haeryong-tests-*`
directories before and after the completed Go stages and after the
successful whole-run retry. No untracked `.test` executable remained.
This applies to the observed runner and selections.

The RC 3 full desktop race suite and vet both exited zero under
Go 1.27.1. A disposable clean checkout of the same tree exercised the
packaging path without `--candidate`. The two archive checksums matched
their published local sums and both artifacts recorded that disposable
checkout's commit. The final release gate still requires the real
Haeryong release commit's artifacts.

## RC 4 isolated verification

- The TASK-010-01 Goal is in progress. The RC 4 Common result is recorded below.
- The product and test tree is `725a9198d180d90fb7eec355340327ceeafed465`.
- The build host ran macOS 27.0.1 ARM64, Go 1.27.1, Wails v3.0.0-beta.28, Node v26.7.0 and Xcode 27.2.
- Two Herdr reviews requested revision on the cited R1 and R2 trees. Current assessment is pending.

The second review identified that an unattended older agent could select a
replacement library initialized at the same name and data path. The new
LaunchAgent passes its stable profile ID. Managed startup checks that ID and
the exact protected descriptor under writer ownership before opening storage
or publishing discovery. Protected foreign-library restore may change the
library ID and rotate local-control material while retaining the profile ID.
The checked earlier plist format requires a stopped reinstall before RC 4
will start it. That reinstall carries forward its data, volume, port and
provider selections. Foreground startup and the ordinary local-control wire
stay available.

Start keeps the CLI observation deadline separate from job state. A last
observed running or scheduled job yields pending guidance and can be observed
again through the same managed start command. A last observed stopped job can
include launchd's last exit and foreground diagnostic guidance. That exit can
predate the current start command. A malformed or unsupported private plist
returns conflict. A foreign selection returns denied. Both preserve the file.

Two `python3 -B packaging/build_macos.py --candidate --version 0.1.0-rc.4`
builds with the pinned Go toolchain produced byte-identical packages. The
artifact build-input digest is
`b2cf5afd8b21e7b7dcc277cb41ee1e65beaf3648f6db3dcdd8b2ef8f018d78a7`.
Both outer and inner checksums and the SBOM inventories were read back.
The companion compiled the current native assets and used the Wails
`production` tag. Its bundled daemon matched the untagged, CGO-free
headless executable. The latter reported compatibility metadata on an
OS-only `PATH`. Its full prerelease identifier matched both manifests.

| Archive | SHA-256 |
| --- | --- |
| `haeryong-0.1.0-rc.4-darwin-arm64.tar.gz` | `1045f93291242e202a732df9a3fee54d4f4a1b0e6fe7044ce6eebc8f0b9a6f0c` |
| `haeryong-companion-0.1.0-rc.4-darwin-arm64.tar.gz` | `d8e841f80a5c132e0541b599204454eeb7c1cf4a01f3089f7b811b9ccf4f0778` |

### Case evidence

| Case | Exact fixture | Expected observable | Executed check | Actual result |
| --- | --- | --- | --- | --- |
| T-010-01-01, bounded M10 | RC 4 archives and earlier RC 2 native app | Independent headless startup and desktop quit custody | Read package linkage, start archived daemon through the user job, and retain the earlier production menu Quit observation | `pass` for RC 4 headless independence and the scoped RC 2 normal Quit. A new RC 4 app quit run was `not_run`. |
| T-010-01-02, bounded M16 | Isolated launchd jobs with explicit unused ports, earlier default and occupied-port fixtures | Preserve safe defaults and exact listener selection | Read RC 2 default policy and collision outcome, then start RC 4 on each explicitly installed loopback port | `pass` for the recorded defaults, no fallback and preserved override. Current private HTTPS and later operator setup were `not_run`. |
| T-010-01-03 | RC 3 to RC 4 upgrade of one initialized library | Keep library, policy, backup and unrelated jobs | Install distinct archived executables at their versioned paths. Stop RC 3, upgrade its recognized plist, start RC 4, and authenticate the followed session and version before uninstall | `pass`. The saved HTML bytes, remembered session, modified policy, exact options and verified backup hashes survived. The fixture exercised equivalent SQLite schema revisions. |
| Stable profile and typed preconditions | RC 4 RunAtLoad with original and replacement scratch profiles | Deny stale ownership before storage writes | Bootstrapped the exact owned agent after establishing a same-name/path replacement and compared the replacement tree | `pass`. The native process exited 3, replacement files stayed unchanged and discovery stayed absent. Malformed and foreign plists were preserved after exits 4 and 3 respectively. |
| Missing initialized profile | RC 4 CLI E2E, three Darwin service commands | Each command reports conflict. Only install can direct the owner to initialize after resolving prior custody | Selected the platform and profile precondition cases for install, start and uninstall | All three `pass`. Start and uninstall preserve the original-selection recovery guidance. |
| Foreign restore into the same profile | RC 4 installed initialized destination with verified RC 3 library backup | Keep installed ownership across legitimate library ID and key changes | Ran `restore plan`, confirmed `restore apply`, then started from the unchanged LaunchAgent and read the restored HTML | `pass`. The profile ID stayed fixed, the library ID and key changed, and the authenticated instance matched the restored library. |
| Foreground writer conflict | RC 4 stopped user job and live foreground daemon on the same profile | Leave the foreground process independent | Attempted managed start and read the ordinary authenticated discovery and current launchd job | `pass`. Managed start returned conflict 4. The foreground PID and identity and installed plist stayed unchanged. |
| Pending same-job retry | RC 4 real launchctl job held by a scratch executable gate | Retry the same process after CLI deadline | First managed start waited 15.03 seconds and returned pending. A second start waited on the same PID and native run count. Releasing the gate admitted the archived binary | `pass`. Retry exited 0 for the same native PID. The gate delayed execution before daemon startup. Database migration duration was `not_run`. |
| DF-06, bounded M14 and M15 | RC 4 shared Reader bundle in isolated tagged Chrome fixture | Distinguish absence, access-style error and generic 404. Use bounded error copy | Observed an actual `metadata_not_supplied`, injected the two negatives, tested keyboard interaction and retried to actual absence | `pass` within the tagged fixture. Production packaging excludes the isolation tag. Installed untagged/native and private-device Reader regression remains [TASK-010-03](../tasks/EPIC-010/TASK-010-03.md). |
| DF-04 | Earlier RC 3 full runner and RC 4 quiet pre-run inventory | No new package-local scratch directories | Compared pre-run, Go-terminal and full-run terminal inventories | `pass` on RC 3 and RC 4 within their recorded runner scopes. |
| F12 streamed HTTP import | First and repeated RC 3 Common, same tree | Preserve the full selected stream and restart proof | First E2E attempt failed this case and later timed out. Targeted exact-source rerun and complete retry passed it | Initial RC 3 `fail`, precise reason unknown. Same-source retry and RC 4 Common `pass`. Broader F12/resource qualification under [TASK-010-04](../tasks/EPIC-010/TASK-010-04.md) remains `not_run`. |

Eleven focused Go race specs passed across the CLI, service and embedded
assets. The tagged Chrome fixture, package verification and native drills made
zero product-provider calls. The owned launchd jobs, plists and scratch
profiles and browser state were removed. Pre-existing LaunchAgent records
were unchanged. This check used an existing macOS GUI domain. An actual
logout/login, separate headless account, signing and notarization were outside
its observed scope. Prior natively observed quit, untagged Reader acquisition
failures and upper-level acceptance limits remain separately recorded.

### RC 4 complete checks

The whole RC 4 tree `eaf39e41473e271f75b4c7999f960b3e93f45a42` ran
`make test KEEP_GOING=1` to exit 0 in 2 h 48 min 02 s at the standard
stage limits. Prepare, unit, integration, persistence and E2E passed.
Go passed 235 unit, 109 integration and 1,333 persistence specs. Python
passed 135 unit, 126 integration and all 120 E2E cases, including the
three F12 cases and the three Darwin service preconditions. The first
RC 3 failure and timeout remain separate observations.

The DF-04 comparison found zero package-local `haeryong-tests-*`
directories in `cmd`, `internal` and `tests/integration` before the run,
after the Go stages and after the aggregate ended. No untracked `.test`
executables remained. The observed runner and selection passed this check.

The desktop race suite and vet both exited 0 with Go 1.27.1. A fresh
disposable checkout at commit `2f803b5200b55bb533850808a3ef108a8b038a81`
resolved to the exact Common tree and built both production archives
without `--candidate`. The archived manifests and binary source metadata
recorded that disposable commit. Both outer checksums matched the sums
recorded by the build.

| Clean fixture archive | SHA-256 |
| --- | --- |
| `haeryong-0.1.0-rc.4-darwin-arm64.tar.gz` | `55bd5a5409528287d4525853507c0abcbbe06a8b61e363a66f61256ccfda8cb4` |
| `haeryong-companion-0.1.0-rc.4-darwin-arm64.tar.gz` | `7ae34fff2a9c94958c5f7dbe995e1a2e1c86e8c26255925e2abad39dbd34a744` |

The native link reported macOS SDK object versions newer than its recorded
link target. The results apply to the selected macOS ARM64 host. They confer
no minimum macOS version qualification. The verified documentation update
records these observations without changing product or test inputs.

### RC 4 review follow-up

The third Herdr review returned conditional technical PASS for the staged
`e2e8e84d34e1a048193967bc2bd12e6c674fb1ed` tree. That tree carries the same
product and test inputs as the tested RC 4 tree with a documentation overlay.
Documentation validation passed on the reviewed bytes. The original review
and independent disposition apply to that exact staged tree.

The retained RC 4 headless package ran an additional scratch fixture with
the genuine selected profile ID and all installed arguments except the port.
With the exact writer lock held, the call returned conflict (exit 4). After
release, it returned denied (exit 3) with the protected descriptor mismatch.
The initialized files and plist were unchanged, storage stayed empty and no
discovery or listener appeared. A normal configured start then authenticated
the exact launchd process. Authenticated stop withdrew both discovery files.

A separate run of the same owned job was killed after authenticating it and
verifying the exact launchd PID. Twenty-six native reads over 12.092 seconds
showed the job stopped and the run count unchanged. No restart command ran
during that interval. This bounded observation used the existing graphical
session. The no-GUI installation test used injected native domain output.
An actual no-GUI account and logout/login remain `not_run`.

## RC 5 reinstall settlement

The product and test tree is `4fe3b3410ebae02e1fcdce5d4e7a12f5aa2f0457`.
The RC 4 headless fixture reproduced a false successful reinstall when the
profile name was `--port`. It requested 65498, returned `installed` and kept
the stored 65497. RC 5 compares only the validated optional suffixes of the
installed and requested commands. It treats a profile name as a value and
preserves selections across the recognized stopped legacy upgrade.

| Case | Fixture and actual observation | Status |
| --- | --- | --- |
| Typed reinstall conflict | Exact RC 5 package with `--profile=--port` and `--profile=--provider-binary`. Each changed override returned exit 4 and left the plist and initialized profile unchanged. | `pass` |
| Recognized legacy reinstall | Exact RC 3 installed the earlier plist for both names. RC 5 rejected the conflicting override in each case. Reinstall with omitted overrides added the current binding and kept the prior port and provider selections. | `pass` |
| Unchanged and omitted controls | Equivalent explicit and omitted options succeeded across the four isolated fixtures. No job was loaded and no database, listener or discovery appeared. The owned plists and fixture data were removed afterwards. | `pass` |
| Focused race regressions | Ten macOS CLI race specs passed, including both flag-like profiles and their current and legacy controls. | `pass` |
| Whole current Common and DF-04 | The replacement Common exited 0. The pre-run, Go-terminal and aggregate-terminal package-local inventories were empty and no untracked test executables remained. | `pass` |

Two local Go 1.27.1 builds produced matching RC 5 archive bytes on the
recorded macOS ARM64 host. The build-input digest is
`db21a872d8698188ad634c01f9a370995b7835f191f1b090db34078dedb71d9c`.
Outer and internal checksums, matching headless executables, compatibility
metadata and both SBOMs passed readback. The headless executable was
untagged and CGO-free. The companion uses Wails `production` and the
verified native bundle. The archive manifests carry the unchanged
Codex 0.164.0 Darwin ARM64 pin
`d8990e3ee7acfbc26f91265b12a1a83f0fee40d0e0f8f1f40a37d4ec21f499cf`,
which matches the binary checked in the original Task01 preflight. Codex
is installed separately. This settlement made zero product-provider calls.

| RC 5 archive | SHA-256 |
| --- | --- |
| `haeryong-0.1.0-rc.5-darwin-arm64.tar.gz` | `bf91fa53880df2b4e1b93bbae806c65664faf6517454e105d2204f02e9f224bf` |
| `haeryong-companion-0.1.0-rc.5-darwin-arm64.tar.gz` | `409dc20aaf5c4b3ebff65fdf5e07bc8c20a5efa298d3045d3046a509734690bb` |

### RC 5 complete checks

The whole RC 5 tree `548a8a067dbd1b654f922e0462f5f16e7186f6d5` ran
`make test KEEP_GOING=1` to exit 0 in 2 h 46 min 23 s at the standard
stage limits. Prepare, unit, integration, persistence and E2E passed.
Go passed 235 unit, 111 integration and 1,333 persistence specs. Python
passed 135 unit, 126 integration and all 120 E2E cases, including all three
F12 cases. The two added scoped Go regressions ran in integration.

The DF-04 comparison found zero package-local `haeryong-tests-*`
directories in `cmd`, `internal` and `tests/integration` before the run,
after the Go stages and after the aggregate ended. No untracked `.test`
executables remained. The observed runner and selection passed the check.

A clean disposable checkout at commit `43af66f35a9b8790217822125073112797be5710`
resolved to the exact Common tree and built both production archives
without `--candidate`. The archived source metadata recorded that
disposable commit and both outer checksums matched.

| Clean fixture archive | SHA-256 |
| --- | --- |
| `haeryong-0.1.0-rc.5-darwin-arm64.tar.gz` | `057144e16e8a68084b5b33871ce936070bbd2e6dee75719b9c182532bb57e513` |
| `haeryong-companion-0.1.0-rc.5-darwin-arm64.tar.gz` | `5853f50e430db1434304ddd4efbe56781fc66b0c8ee70034b22be39b4e2ab0fa` |

The RC 4 desktop race and vet results remain applicable. The current
Go dependency and test input comparison found both changed Go files
in the headless CLI package outside the desktop dependency graph.
The Reader sources, generated browser assets and native frontend inputs
match RC 4. The new sibling daemon was checked separately in the current
package and reinstall fixtures. This evidence-only documentation update
leaves the Common product and test inputs identical.

### Review and handoff

The third Herdr assessment predates the local reinstall and documentation
correction. The original conditional result and its two evidence gaps remain
recorded on the reviewed tree. The exact locked-descriptor and docs checks
closed those gaps on that same tree. The current local correction was
verified with the focused regression, native reinstall fixtures, archive
readback, complete Common, DF-04 and documentation checks. The hosted
Headless foundation workflow is manual and was not run for this candidate.
The independent final assessment passed the bounded Task01 Goal on staged
tree `65e2d87447377b8ef59daeabfe4fcec513483d89`. The Coordinator accepted
the exact assessed delivery and its lifecycle record under Epic delegation.
This completion retires the active DF-04 and DF-06 entries. The original
review outcomes and qualified runtime evidence remain on their recorded
candidates.

After the actual Task01 member commit, freeze and verify both clean successor
packages with the commit, tree, toolchain, SBOM and checksums before Task02
consumes them. The disposable clean fixtures establish the build path. Task02
owns selected restore and schema migration qualification. Task03 owns the
installed Reader and private access regression. Task05 owns capped live
setup and operator UAT. Task06 owns the final assembled release lineage and
any packages rebuilt after later code changes.
