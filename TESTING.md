# Testing Haeryong's headless implementation

## Contract

Contract: aquarium-test-contract/v1

Profile: make

Enrollment covers the root Go implementation and its test/documentation tools.
The separately pinned `spikes/` modules and experiments retain their original
commands and historical evidence; they are not part of these common stages.
Frontend, native Wails, private-browser and real-provider acceptance remain with
their ordered implementing owners. Every current common stage has a subject.

The executable handlers are authoritative. Enrollment and static inspection do
not establish a passing gate: a complete authorized `make test` must finish on
the same candidate without unexpected mutations. An unexecuted required gate is
configured but unverified, never a successful skip.

## Canonical Commands

Prepare dependencies separately with the exact Go toolchain in `go.mod`, a
native C compiler and Python 3.11 or newer. From the repository root, run:

```sh
make test-deps
make test
```

`test-deps` creates a repository-local `.venv` when needed and installs
`requirements-test.txt` into it. It is an explicit setup command, outside the
aggregate and all common stages. `.venv/` is ignored by Git. Once prepared,
Make selects `.venv/bin/python` by default without shell activation; otherwise
it selects `python3`. An explicit `PYTHON` environment or Make variable takes
precedence, so an operator can select an existing prepared environment.

The Python requirements are minimum versions without an upper bound. Dependency
preparation may download public packages; test handlers never install
dependencies, upgrade Go or fetch modules. Go caches must already be prepared.
Each handler requires the exact `go.mod` version. It uses the PATH Go when exact;
otherwise it checks only the already extracted host-matching
`golang.org/toolchain` distribution in that Go's `GOMODCACHE`. Missing, mismatched
or incomplete distributions fail before checks; there is no download fallback.
The selected distribution's `bin` and `GOROOT` are applied only inside the
handler and inherited by all Go, gofmt and Python leaf children, including nested
builds. The parent shell and system configuration are unchanged. Each stage's
`environment.json` records the selected executable, version, distribution and
selection origin.

| Command | Handler |
| --- | --- |
| `make test-deps` | Explicit local virtual-environment/dependency preparation |
| `make test` | Recursive Make: `test-prepare` (with 4-OS/arch Go cross-build), `test-unit`, `test-int`, `test-e2e` (`test-e2e-system` -> `test-e2e-ui`), once in that order for routine `!deploy` checks |
| `make test-deploy` | `$(PYTHON) -B tests/run_checks.py deploy`: `deploy-prepare` -> `deploy-unit` -> `deploy-int` -> `deploy-e2e` (`deploy-e2e-system` -> `deploy-e2e-ui`) for mandatory heavy/soak/browser `deploy` checks (with `KEEP_GOING=1` looping `deploy-prepare deploy-unit deploy-int deploy-e2e`) |
| `make test-prepare` | `$(PYTHON) -B tests/run_checks.py prepare` |
| `make test-unit` | `$(PYTHON) -B tests/run_checks.py unit` (`unit && !deploy` Go specs, `tests/unit` + `docs/testing/test_validate_docs.py -m "not deploy"`) |
| `make test-int` (`make test-integration` alias) | `$(PYTHON) -B tests/run_checks.py int` (`integration && !deploy` Go specs, `tests/contracts -m "not deploy"`) |
| `make test-e2e` | `$(PYTHON) -B tests/run_checks.py e2e` (single `-race` binary shared across `e2e-system` -> `e2e-ui` for `!deploy` E2E) |
| `make test-e2e-system` | `$(PYTHON) -B tests/run_checks.py e2e-system` (`e2e_system and not deploy`) |
| `make test-e2e-ui` | `$(PYTHON) -B tests/run_checks.py e2e-ui` (`e2e_ui and not deploy`) |

There is no `test-offline` target. `make test` and `make test-deploy` use disjoint stage subdirectories under `HAERYONG_TEST_RUN_ROOT` (`prepare`, `unit`, `int`, `e2e`, `e2e-system`, `e2e-ui` vs. `deploy`, `deploy-prepare`, `deploy-unit`, `deploy-int`, `deploy-e2e`, `deploy-e2e-system`, `deploy-e2e-ui`), so consecutive runs sharing one run root never collide.

Set `PYTHON=<venv>/bin/python` to select another prepared environment. The
existing `bash tests/integration/foundation/check-headless.sh` is an offline
adapter to the same aggregate and exposes its private run root to manual CI.
The shell adapter uses the same Make-selected Python. `make -j test` preserves stage order. The aggregate has no stage prerequisites
that Make could run concurrently, and no ignored failures or reverse edges.

## Continuing independent checks

Default `make test` and `KEEP_GOING=0` remain fail-fast. Use
`make test KEEP_GOING=1` for the native completion selection that continues after
ordinary failures. The stages are prepare, unit, integration, then
E2E, serially once even with `-j`. Standalone `make test-e2e KEEP_GOING=1`
runs E2E only. Each leaf accepts the same Make option;
`tests/run_checks.py STAGE --keep-going` selects it directly.

In this mode Ginkgo adds `--keep-going`, pytest omits `-x`, and a Go failure
cannot suppress the independent Python selection. Prepare checks `gofmt -l`
without rewriting and retains failures while checking independent syntax inputs,
contract digests, docs, layers, modules, vet, dependency boundaries and all four
cross-builds. Default prepare still applies `gofmt -w`.

Each command retains its raw exit, signal and timeout in private `.status.json`
beside its log. Leaf control exits are separate: 0 success, 1 completed check
failure, 2 fatal setup, and 128+signal cancellation. The aggregate returns nonzero
if any check failed. Cancellation and unsafe global setup stop later scheduling;
owned command process groups are terminated and awaited. An ordinary timeout may
continue only after cleanup. No retries, relaxed collection, new skips or budget
changes are implied. Missing/failed reports remain failures; unexecuted required
scenario steps remain obligations, not passes.

The [EPIC-019 verification profile (vp-8)](docs/testing/epic-019-verification-profile.md)
selects this two-pipeline native contract (`make test` for routine `!deploy`
Task/commit verification and mandatory `make test-deploy` for Epic/Initiative
closeout and version Release gates), the zero-network `unit`/`int` rule, the
file-level `1-B` local-SQLite/TempDir `integration` boundary, opt-in
`manual_provider_live` / `manual_provider_replay` exclusions, and `0700`
failure-artifact retention. Historical
[EPIC-016 verification profile (vp-7)](docs/testing/epic-016-verification-profile.md)
remains preserved untouched for `EPIC-016`–`EPIC-018` records, and historical
[EPIC-005 verification profile (vp-6)](docs/testing/epic-harmony-verification-profile.md)
remains preserved untouched for `EPIC-005`–`EPIC-014` records. Historical
runtime adapters are not the post-change completion command.

## Console progress

Each child command prints `START` with its private log and existing timeout.
While waiting, the runner prints `WAIT` every 30 seconds with elapsed time and
how long that log has been unchanged. This confirms that the supervisor is
waiting, not that a silent child has made progress; it is not an ETA or a pass.

Python stages also show collection and each test's `START` and result, including
fixture teardown, with completed position/total and duration. A long test keeps
its last start visible while the periodic wait lines continue. These milestones
are streamed from `pytest-<layer>.progress.log`; test parameter values and
captured product output stay out of that metadata. Full output remains in the
existing private log, and native exit/signal/timeout and structured reports
remain authoritative. Progress changes neither deadlines nor test selection,
fail-fast/keep-going behavior or process cleanup.

## Stage Mapping

| Stage | Concrete ownership and isolation |
| --- | --- |
| prepare (`deploy-prepare`) | Apply `gofmt` to root `cmd/`, `internal/` and `tests/` Go source; parse Python syntax; run the permanent three-tier structural guard (Guard 1: serial `ginkgo --dry-run --json-report` across all `go list ./...` test-bearing packages excluding `tests/tools/checklayers`, enforcing zero `persistence` labels, exactly one primary layer in `unit`/`integration`/`manual_references`/`manual_sc19`/`manual_provider_live`/`manual_provider_replay`, at most one optional `"deploy"` modifier forbidden on `manual_*`, and `_validate_provider_build_tag_labels` forbidding `unit`/`integration`/`deploy` labels on all four `haeryong_provider_live`/`haeryong_provider_replay` files; Guard 2: `go/parser` AST 6-component external-isolation guard via `tests/tools/checklayers`, self-tested by `layers-ast-tests` running `go test -race -count=1 ./tests/tools/checklayers`, enforcing Ban 2 `real-exec`, Ban 3 `real-signal-lock` [including `service.{OpenWriter,OpenRecoveryWriter}`], Ban 5 `real-net`, and Ban 6 `real-clock` with zero exceptions across 100% of default-build `unit` and `integration` files, while allowing file-level `1-B` relief for Ban 1 `real-db` and Ban 4 `real-fs` solely in `Label("integration")`-only `*_test.go` files [zero `Label("unit")` specs, excluding `suite_test.go`, and still banning Ban 1/4 in shared `init`/`BeforeSuite`/`AfterSuite`/unscoped hooks] inside `internal/adapters/{sqlite,foundation,clientstate,content/staging}` and `tests/integration/...`, excluding only the 5 approved opt-in build tags and `tests/tools/checklayers/*_test.go`; Guard 3: `go list -test -deps` upper-layer DB and `os/exec` test bans across `internal/application/...` and `internal/adapters/http/...` in both default and `haeryong_provider_live` passes, plus a production dependency guard banning non-test packages in `cmd/...` and `internal/...` excluding `internal/testutil/...` from importing `internal/testutil/...`) alongside the legacy `func Test` / `controlled_ui_launcher_test.go` (`TestTask09BudgetControlledUILauncher` only; `TestTask06ControlledUILauncher` retired in `TASK-015-03`) / `checklayers/main_test.go` check; validate real `docs/` integrity (`python3 -B docs/testing/validate_docs.py`) and selected-contract digests; `go mod verify`; `go vet ./...`; production domain/application dependency direction; four Darwin/Linux ARM64/AMD64 headless builds (`CGO_ENABLED=0`). No database or service starts. |
| unit (`deploy-unit`) | Ginkgo specs labelled `unit && !deploy` (`unit && deploy` under `make test-deploy`, with per-package dry-run selection and clean `0 enrolled` status when empty): pure domain logic, codecs, schedulers, policy evaluators, configuration, inventory identity, client snapshots, and `internal/application/*` business rules/state machines driven by composable `storagetest` fakes (zero real SQLite, filesystem, `git`/subprocess, socket, signal/lock, or wall-clock sleep dependencies; `sqlmock` retained solely as a minimal driver-error stub in `internal/adapters/sqlite`, while `internal/adapters/foundation` retains its existing `154` `memfs`+`sqlmock` `Expect*` calls alongside `foundation_integration_test.go`). Pytest `tests/unit` and `docs/testing/test_validate_docs.py` (`-m "not deploy"` / `-m "deploy"`) verify actual serial/fail-fast Make behavior, permanent three-tier structural guards, multi-label/run-root/report orchestration, non-masking `.status.json` failure handling, owned process-group cleanup, run-root refusal, saved-corpus authority checks, `packaging/build_macos.py` `compatibility_manifest` (`companion_skills` ↔ `skills/use-haeryong/SKILL.md` alignment), and synthetic minimal Markdown validator rules (while real `docs/` is validated by `validate_docs.py` in `test-prepare`) without starting a product build, service, or database. |
| int (`integration` alias; `deploy-int`) | Ginkgo specs labelled `integration && !deploy` (`integration && deploy` under `make test-deploy`, with per-package dry-run selection and clean `0 enrolled` status when empty): zero network, zero subprocess, zero OS signal/lock, and zero real wall-clock sleep across 100% of `int` (`Ban 2/3/5/6`). Upper-layer `int` packages (`internal/application/...`, `internal/adapters/http/...`, `cmd/haeryong`, and non-storage adapters) remain 100% pure in-memory (`storagetest`/`memfs`/`fakeexec`/`memnet`/`FakeClock`). File-level `1-B` `Label("integration")`-only files (zero `Label("unit")` specs) in `internal/adapters/{sqlite,foundation,clientstate,content/staging}` and `tests/integration/...` exercise real in-process `modernc.org/sqlite` DDL, FTS5, foreign keys, transactions, rollbacks, populated `rev 1 -> rev 31` forward migration (`!deploy` + multi-era `deploy-int` soak), and isolated temporary directories. Native pytest assertions execute DB-free `tests/contracts` fixture/model cooperation (plus the opt-in cross-repo Gul parity test in `tests/contracts/test_cockpit_contract.py`, which returns early unless `HAERYONG_GUL_CONTRACT_SOURCE` is set). |
| E2E (`e2e-system` -> `e2e-ui`) | `e2e` builds the real `-race` `cmd/haeryong` and `tests/fixtures/f12` binaries once into `<run_root>/e2e/bin` (shared via `HAERYONG_E2E_BIN_DIR` while keeping `HAERYONG_REQUIRED_TEST_STAGE="e2e"` and setting `HAERYONG_TEST_SUBSTAGE`). `e2e-system` (`-m "e2e_system and not deploy"`) drives public CLI, HTTP and lifecycle boundaries for lean user happy paths, `crossvolume.json`, and black-box-only invariants unprovable in `unit`/`int`. `e2e-ui` (`-m "e2e_ui and not deploy"`) runs fast viewer/renderer/cockpit-preview contract E2Es (`test_ai_off_viewer.py` and `test_cockpit.py` describe/discovery cases). |
| deploy-E2E (`deploy-e2e-system` -> `deploy-e2e-ui`) | `deploy-e2e` builds the real `-race` `cmd/haeryong` and `tests/fixtures/f12` binaries once into `<run_root>/deploy-e2e/bin`. `deploy-e2e-system` (`-m "e2e_system and deploy"`, serial, no `xdist`) runs the 3 heavy scale/soak cases (`test_f12.py` 2 cases + `test_search.py::test_search_SC16_independent_large_unique_boundaries_and_terminal_tail`) and hard-asserts that all 5 non-empty valid JSON reports (`f12.json`, `f12-http.json`, `sc20.json`, `rf07-f12.json`, `sc16.json`) exist inside `deploy-e2e-system`'s `work` directory (`exit 1` otherwise). `deploy-e2e-ui` runs `-m "e2e_ui and deploy"` (with `0 enrolled` handling) and `-race` `internal/adapters/http/auth/browser/check_cockpit_renderer.py` (resolving `playwright-cli` from `HAERYONG_BROWSER_CLI` or `PATH`, failing fast with `exit 1` if missing; offline Companion `desktop/readerfacade` was retired in `TASK-015-03`). |

The retired `persistence` stage was folded atomically into `integration` in
`TASK-016-06`. Under `EPIC-016` (`TASK-016-10`..`12`, historical `vp-7`), all
default-build `unit` and `integration` tests temporarily ran pure in-memory.
Under `EPIC-019` (`vp-8`, `TASK-019-04`), zero-network/zero-exec/zero-signal-lock/
zero-real-clock enforcement (`Ban 2/3/5/6`, including
`service.{OpenWriter,OpenRecoveryWriter}` under `Ban 3`) remains absolute across
100% of `unit` and `integration`, while file-level `1-B` relief permits isolated
in-process `modernc.org/sqlite` and private temporary directories exclusively in
`Label("integration")`-only files inside `internal/adapters/{sqlite,foundation,
clientstate,content/staging}` and `tests/integration/...`. All four build-tagged
provider files (`//go:build haeryong_provider_live` and
`//go:build haeryong_provider_replay`) carry opt-in `manual_provider_live` /
`manual_provider_replay` labels and are excluded from automated `make test` and
`make test-deploy` runs. Only `e2e` and `deploy-e2e` own real external
communication (sockets, live daemon profiles, OS signals, real `git`, real
headless browser). `make test` is required for routine Task/commit verification;
**both `make test` and `make test-deploy` are mandatory blocking gates** at every
Epic/Initiative closeout and version Release (see
[vp-8 anti-erosion gate policy](docs/testing/epic-019-verification-profile.md#anti-erosion-gate-policy)).
No GC API, provider, future grant issuer or alternate production coordinator is
introduced for setup.

`tests/integration/ai-workflows` is `integration`-labelled and selected by
`make test-int` using pure in-memory offline fixtures (`tests/integration/owner-records`
was deduplicated in `TASK-016-10` into `tests/e2e/test_owner_records.py` and
`internal/application/query`). Separate actual browser/Wails commands and current limits
remain in [the Task6 record](docs/testing/owner-records.md) and
[the AI workflow record](docs/testing/ai-workflows.md). Required final gates
retain complete registered layers.

Go leaf execution is `go tool ginkgo --race --procs=<N> --fail-on-empty
--fail-on-pending --no-color --timeout=<budget> --label-filter="<layer> && !deploy"`
(or `--label-filter="<layer> && deploy"` for `make test-deploy`)
`--output-dir=<work> --json-report=<private-report> <packages>` using only
packages containing `>= 1` dry-run spec matching that filter, where `N = max(1, min(4, os.cpu_count() or 1))`
is capped at `4` and recorded as `parallel_workers` alongside `port_band_offset`
in each stage's `environment.json`. Current `TASK-019-04` hang-guard budgets
calibrated to roughly three times the slowest observed passing duration with
file-level `1-B` local-SQLite `integration` enabled are `420s` for `unit`
(slowest observed `go-unit` `130.21s` across `1,149` specs / `44` suites;
`pytest-unit` `180s`; `.gaori/tester.yaml` `test-unit` `timeout_sec: 660`) and
`240s` for `integration` (slowest observed `go-integration` `64.62s` across
`459` specs / `23` suites including local SQLite repositories and `rev 1 -> rev 31`
checks; `pytest-integration` `180s`; `.gaori/tester.yaml` `test-int`
`timeout_sec: 480`). Prior `TASK-016-08` pure in-memory baselines (`117.60s`
across `1,124` `unit` specs / `43` suites and `43.79s` across `412`
`integration` specs / `20` suites) remain preserved in the historical
[EPIC-016 assembled gate record](docs/testing/epic-016-test-pyramid-gate.md). Ginkgo uses one deadline for
compilation and the complete selected package list, not that budget per package.
Ginkgo builds/runs its test executables without Go result caching. Required
selected specs must pass; other-layer filtered specs are not required skips.
A timed-out or unstarted suite remains failed. Its explicit Ginkgo failure reason
is retained even when Ginkgo emits a null `SpecReports` for a suite it could not
start; null reports without a terminal failure reason remain malformed.

The native command watchdog remains the selected Go budget plus 500 seconds.
Final `.gaori/tester.yaml` outer ceilings (`test-deploy` added in `TASK-019-05`; remaining ceilings calibrated in `TASK-016-08`) are
`10200s` for aggregate `test` (slowest observed `2,974.34s`), `600s` for
`test-prepare` (covering the `300s` Guard 1 dry-run watchdog plus AST,
dependency, and four cross-build checks; slowest observed `33.19s`), `660s` for
`test-unit`, `480s` for `test-int`, `8400s` for `test-e2e` (covering `e2e-system`
plus `e2e-ui`), and `10200s` for `test-deploy` (covering `deploy-prepare`,
`deploy-unit`, `deploy-int`, serial `deploy-e2e-system`, and `deploy-e2e-ui`).
These outer bounds cover expected combined stage durations plus margin
(while individual E2E leaf sub-stages reuse the `8100s` inner hang guard rather
than summing below `test-e2e`'s `8400s` or `test-e2e-ui`'s `1200s` outer
ceiling) without replacing or overriding inner Ginkgo guards (the `+500s`
Python subprocess grace watchdog for report flush remains inner-only). The canonical Make/helper entrypoint exposes
no ambient or per-invocation timeout override; changing a budget requires a
reviewed canonical change and separately bound execution.

Every finite test time limit, from the Go and pytest leaf bounds to scenario
waits such as F12's, is a hang guard for a shared and usually heavily loaded
host. A limit that a correct run can reach under load is raised to about three
times the slowest observed passing duration. Elapsed time is informational and
never an acceptance criterion.

Python leaf execution is `python3 -B -m pytest -x --strict-config --strict-markers
-W error --haeryong-progress <private-milestones> --basetemp <new-private-path>
--junitxml=<private-report> -m <marker-expr> <suite-paths>`, with `!deploy` E2E
sub-stages (`e2e-system` `29` cases, `e2e-ui` `4` cases) enabling bounded
work-stealing parallelism via `-p xdist -n <N> --dist worksteal`
(`N = max(1, min(4, os.cpu_count() or 1))`, keeping `PYTEST_DISABLE_PLUGIN_AUTOLOAD=1`;
`pytest-unit`, `pytest-integration`/`tests/contracts`, and `deploy-e2e-system`
`3` heavy scale/soak cases remain serial). Under
xdist, the root `conftest.py` controller aggregates progress milestones and
required-stage completion across all workers while workers never open
`--haeryong-progress`, and `tests/e2e/conftest.py` (with `harness.py`, `test_cockpit.py`) shares
single-compiled `-race` binaries (`haeryong`, `f12`, cockpit renderer binary),
the `go test -c` controlled runner binary, and `canonical_f12` under
`tmp_path_factory.getbasetemp().parent / "haeryong-shared"` when running under
xdist (`PYTEST_XDIST_WORKER` set; `getbasetemp() / "haeryong-shared"` for
standalone non-xdist runs) via lazy-imported `filelock` + atomic rename +
`.ready` sentinels without requiring the `worker_id` fixture (so standalone
non-xdist `pytest --junitxml=...` runs with zero warnings, and manual browser
drivers importing `tests/e2e/harness.py` without calling `ensure_shared_artifact`
need no `filelock` dependency).
Per-layer hang-guard budgets in `tests/run_checks.py` are `180s` for `pytest-unit`
and `pytest-integration` and `8100s` for `pytest-e2e` (recalibrated in
`TASK-016-08` to roughly `3×` the slowest observed passing runs across the
reconciled `36`-case `tests/e2e` suite; see
[the EPIC-016 gate record](docs/testing/epic-016-test-pyramid-gate.md)).
Ambient `PYTEST_ADDOPTS` must be unset; it cannot replace a required run with
collection-only or partial-selection behavior. The unit paths are `tests/unit` and `docs/testing/test_validate_docs.py` (minimal
synthetic Markdown fixtures, moved from `int` in `TASK-019-03`); integration
selects `tests/contracts`; E2E selects `tests/e2e`. Each selected
test has one layer marker. Empty collection, skips and xfail/xpass do not pass a
required stage. Selected contract rows/groups must each resolve to one actual
collected test, with source-bound JSON reports through the pytest contract hook.
The default AI-OFF baseline enrolls `internal/application/configuration/ai_toggle_test.go`
under `unit`, and `tests/e2e/test_ai_off_viewer.py` under `e2e`; all run
strictly offline with zero live Codex calls.

## Test Frameworks

| Language/layer | Framework and dependency authority | Runner |
| --- | --- | --- |
| Go unit/integration | Ginkgo v2.33.0 and Gomega v1.43.1 pinned in root `go.mod` and `go.sum`; the Ginkgo CLI is a module-managed Go tool. Native `testing.T` remains only for suite bootstrap and the existing subprocess fixture dispatcher, not a second scenario runner. The separately selected controlled UI launcher has the narrow exception below. | Ginkgo CLI above; native Gomega assertions and Ginkgo specs |
| Python unit/integration/E2E | `pytest>=9.1.1`, `PyYAML>=6.0.3`, `pytest-xdist>=3.6.0` and `filelock>=3.16.0` in `requirements-test.txt`; strict root `pytest.ini`; no Python lockfile or upper framework bound is introduced. | Native pytest collection, fixtures and assertions (`-p xdist` for `e2e` only) |

The layer inspector additionally permits only
`cmd/haeryong/controlled_ui_launcher_test.go` with the exact build constraint
`//go:build haeryong_controlled_ui` and the single exact entrypoint
`func TestTask09BudgetControlledUILauncher(t *testing.T)` (`TestTask06ControlledUILauncher`
was retired in `TASK-015-03`). This explicitly selected
controlled maintenance launcher is excluded from default Go test membership and the common
Ginkgo tuple inventory. The exception does not bypass scenario labels, apply to
other paths or tags, or admit another native test entrypoint. Canonical common
commands retain their default tags and existing layer enforcement.

Existing unittest scenario bodies are rewritten rather than merely collected by
pytest's unittest adapter. Go scenario bodies become Ginkgo specs; no wrapper
runs the old native test suite. The migration preserves selected contract IDs
and the unchanged F12 generator and file identities; the F12 CLI scenario keeps
an `1800s` transfer hang guard. Test budgets and chunk/cursor sizes are not
product content limits.

The structural inspector is conservative: it does not follow the Python leaf
dispatcher into `go tool ginkgo`, and its source scan can see excluded historical
unittest experiments under `spikes/`. Such findings require inspection of the
actual scoped commands/imports/reports; they do not authorize a waiver or prove
the common handlers noncanonical.

## Gaori Mapping

Gaori is optional and never changes the underlying command result.

| Gaori command | Wrapped command | Output family | Parser |
| --- | --- | --- | --- |
| docs-integrity | `python3 -B docs/testing/validate_docs.py` | Documentation validator text/summary | generic |
| test | `make test` | Make, stage and check summaries | generic |
| test-deploy | `make test-deploy` | Deploy pipeline, 5-report, browser and ReaderFacade summaries | generic |
| test-prepare | `make test-prepare` | Formatter/static/build summaries | generic |
| test-unit | `make test-unit` | Ginkgo and pytest stage summaries | generic |
| test-int | `make test-int` | Ginkgo, pytest and contract summaries | generic |
| test-e2e | `make test-e2e` | E2E system + UI summaries | generic |
| test-e2e-system | `make test-e2e-system` | E2E system summaries | generic |
| test-e2e-ui | `make test-e2e-ui` | E2E UI contract summaries | generic |

Native detailed reports remain private. A specialized parser is not selected
from the source language or from Ginkgo/pytest labels alone. Installed parser
availability does not establish extraction correctness or remote CI execution.

## E2E Environment

- Artifact: the unchanged production headless command built with race
  instrumentation, without test routes, environment-enabled production hooks or
  a replacement worker. A separate F12 setup executable only generates the
  established synthetic ZIP/manifest bytes; it cannot perform product actions.
- Identity: each case has a unique profile and private data directory beneath
  the current test-owned root, a loopback-only endpoint and run-owned processes.
  The handler refuses an unmarked, shared, foreign-owner or symlinked run root.
  Tests verify storage readiness and library/profile continuity across restart.
  Existing profiles, ambient endpoints and owner credentials are not accepted.
- Setup/seed: public `init`, normal migrations, public pairing creation and
  protected CLI approval create synthetic owner sessions. Public import/config
  commands create the scenario state. No production dataset is copied.
- Ports and network: worker-exclusive loopback port bands (`Python 20000 + offset + w*1000`
  for `0 <= w < 4`, `Go 34000 + offset + (proc-1)*1000` for `1 <= proc <= 4`),
  validated against `HAERYONG_TEST_PORT_BAND_OFFSET` in the closed set
  `{0, 4000, 8000}` (default `0`; invalid offsets or worker counts `> 4` fail
  immediately), covering single ports and contiguous 8-port renderer pool slices
  while preserving restart port continuity and unchanged production `--port`
  validation (`1024..65535`). Both worker bands (`20000..31999` and
  `34000..45999`) sit strictly below macOS ephemeral port `49152` (so disposable
  fault proxies and occupied-port fixtures holding `127.0.0.1:0` sockets are
  strictly disjoint from worker bands on macOS; on Linux, where the default
  ephemeral range begins at `32768`, worker allocators probe `net.Listen` /
  `socket.bind` before returning ports inside `[34000, 46000)`). No container,
  cloud resource, live provider or paid
  request. Network configuration tests affect only their own disposable product
  profile. Single-gate qualification remains one stage at a time; concurrent
  invocations must select distinct offsets from `{0, 4000, 8000}`.
- Credentials: no external credential environment variables are required.
  Synthetic session credentials are private test files and are redacted from
  fixture representations. Private raw logs/databases are not CI upload inputs.
- Observation/assertions: public job/operation/session/query endpoints,
  CLI results, signal exit status, complete inventory and byte hashes. Loopback
  proxies lose committed acknowledgements or interrupt delivery without granting
  authority. Test-owned caller snapshots may be damaged/restored as input setup;
  success/failure is still asserted through public commands.
- Evidence/teardown: bounded summaries, contract/F12 identities and native test
  reports remain in the unique run root. Every fixture terminates and awaits its
  own children and closes fake listeners; test profiles are deleted by temporary
  fixture cleanup. Only this run's reports/build artifacts remain for explicit
  retention or deletion. Cleanup never deletes shared paths or unrelated runs.

`HAERYONG_REQUIRED_TEST_STAGE` is set by the leaf handler to require an actual
completed call for every selected pytest item, rather than only collection.
`HAERYONG_TEST_RUN_ROOT` may select only a root created by
`$(PYTHON) -B tests/run_checks.py new-run` for this repository/user. Without it,
each leaf creates its own unique root. On hosts with a mounted writable
`/Volumes/RootKernel`, scratch uses that volume's `tmp`; otherwise it uses the
normal system temporary parent. `HAERYONG_TEST_STAGE_DIR` is exported by
`tests/run_checks.py` for the active stage work directory. On E2E failure
(setup, call, or teardown), `tests/e2e/conftest.py` retains `tmp_path`,
`0600`-mode bounded daemon stdout logs, `0600`-mode daemon stderr logs, and registered external profile
directories (skipping Unix sockets) inside a `0700`-permissioned directory under
`HAERYONG_TEST_STAGE_DIR/failures/<sanitized-node-hash>` (falling back to a
UID-owned `0700` `<tempdir>/haeryong-e2e-failures-<uid>` when unset), printing
only the retained path without dumping secrets; if copy or directory creation
fails, the `0700`-protected original directories are preserved in place. Because
retained `failures/` directories contain credential-bearing disposable profiles,
they are excluded from CI artifact uploads and require explicit manual cleanup.
Passing E2E tests delete their `tmp_path` and registered scratch directories.
`TMPDIR` and `HAERYONG_DOCS_TEST_TMP_ROOT` are
private test-owned scratch directories. Test-owned report artifacts (never
credential values) are configured via `HAERYONG_CONTRACT_REPORT` (`pytest`
`.open("x")` `O_EXCL` JSON) and Python E2E `write_json`
(`O_EXCL`, `0600`) reports `HAERYONG_TASK005_WORKLOAD_REPORT`,
`HAERYONG_TASK004_WORKLOAD_REPORT`, `HAERYONG_TASK004_CROSSVOLUME_REPORT`,
`HAERYONG_SC20_REPORT`, `HAERYONG_RF07_F12_REPORT`, and `HAERYONG_SC16_REPORT`
(all 6 E2E reports wired by `tests/run_checks.py` as of `TASK-016-12`, with
`deploy-e2e-system` hard-asserting `f12.json`, `f12-http.json`, `sc20.json`,
`rf07-f12.json`, and `sc16.json`; retired
Go `tests/integration` disk report env vars `HAERYONG_TASK006_CRASH_REPORT` and
`HAERYONG_TASK006_REAL_INPUT_REPORT` remain removed).
`HAERYONG_TEST_PORT_BAND_OFFSET` selects the closed-set port-band offset
(`0`, `4000`, or `8000`) for parallel worker isolation.

Required toolchain/cache/compiler/port/mount-input failures fail the gate.
Effectful database/process E2E checks need execution authorization separate from
approval of setup files.

## Language Diagnostics

Use the exact root Go version with `GOTOOLCHAIN=local`, `GOPROXY=off`,
`GOSUMDB=off` and readonly modules. Canonical Go suites execute via `go tool
ginkgo --race --procs=N` (assigning disjoint `GinkgoParallelProcess` indices
`1..N` capped at `4`, while unorchestrated `go test ./...` runs packages in
parallel at `proc=1` and should use `-p 1` or canonical `ginkgo` to avoid
cross-package portband probing overlap; `tests/run_checks.py` accepts `null`
unlabeled parent entries in Ginkgo `--procs` `ContainerHierarchyLabels`);
prepare uses vet and production dependency checks. Python uses strict config,
markers, warnings (`-W error`) and bounded child-process/readiness waits;
`PYTEST_DISABLE_PLUGIN_AUTOLOAD=1` stays enforced, with `pytest-xdist` enabled
explicitly via `-p xdist -n N --dist worksteal` only for `pytest-e2e`.

The current complete native headless gate targets macOS/Linux ARM64 with a C
compiler. Darwin/Linux AMD64 builds establish compilation only. A macOS pass
does not establish a Linux pass, remote CI execution, native Wails, a private
second device, provider behavior or a whole-product acceptance gate.

## Legacy Waivers

None. Canonical frameworks apply to the enrolled root layers. Excluded spikes
retain their separate historical identity; they are not newly enrolled layers.

## Task05 focused decision checks

The `integration`-labelled T00805 specs (folded from the retired `persistence`
stage in `TASK-016-06`) exercise owner decisions, all-linked Undo,
rollback, pin/classification conflicts, preparation policy races, origin-aware
coalescing and actual deterministic repair completion/restriction. Existing
RF06/SC10 selections include every schema24 table and meaningful historical
empty-table assertions. HTTP/CLI loopback and Go-native facade selections remain
separate from actual GUI proof. The two new frontend action specs are registered
in package.json and check_build.py. The opt-in maintenance_saved.py and
maintenance_task05_probe.js require exact CO-bound controlled cases, immutable
consumer binaries/prepared bundles and a separate runtime grant; ordinary
checks do not run them. See [finding decisions](docs/testing/finding-decisions.md).

E008INT01 adds three automatically selected `integration` members (folded from
the retired `persistence` stage in `TASK-016-06`) to the existing
SQLite freshness suite: actual same-key owner approval after saved preparation,
an unchanged already-approved positive revision, and a different page key on the
same version. It observes real delegated assessment/trigger writes, saved result
and Review/history, current public freshness and reopen; it does not seed owner
decisions or repeat Execute. The first affected selection's eleven positives and
the corrected primary's separate pass compose twelve distinct affected members;
they are not a fresh aggregate pass. Existing native label discovery enrolls all
three entries without changes to the runner or orchestration-test framework.

## Task06 focused composition checks

In `TASK-016-10` (per the 2026-12-08 owner amendment), `tests/integration/application/importer`
was converted to pure in-memory `integration` specs (`storagetest`/`memfs`/`memnet`/`FakeClock`)
covering `T806GEN01`, `T806EOJ01`, `T806PROMPT01`, `T806SCOPE01–05` (with in-memory
`render.Service` over `memfs` + `memnet.PipeListener`), `T806C01PUB01/02`,
`T806C01LIFE01` (with in-memory `render.Service` Trash->Restore preview fencing),
`T806C01BUDGET01`, `T806C01WORKFLOW01`, `T806C01RACE01` (admissions, Retry, and
PublishDraft serialization), and automatic policy/downshift checks (`T806H01`,
`T806H03`, `T00903 DOWN04/05`, with `DOWN03` in `internal/application/scan`).
`T806COVER01` (`internal/application/query/assessments_test.go`) and the main
`T06REPORT` assertions (`internal/application/scan`) remain enrolled as `unit`
specs, and in `TASK-016-11` all 28 `internal/adapters/*`, `internal/application/*`,
and `cmd/haeryong` suites were converted to pure in-memory mocks/stubs/fakes
(`sqlmock`, `memfs`, `fakeexec`, `memnet`, `storagetest`, `FakeClock`), while
real-DB `scan.Worker` orchestration (`T806LIVE51`, `T806GEN02`, `T806C01RESUME01`,
`T806H02`/`H04`, `T806SAT01–04`) and strictly real-external adapter invariants
are tracked in Sections 11.2 and 12.2 of
[test pyramid audit Section 11](docs/testing/test-pyramid-audit.md#11-post-2026-12-08-amendment-reconciliation-task-016-10-testsintegration)
alongside `internal/application/work/dispatcher_test.go` and
`tests/e2e/{test_maintenance_workflow,test_scans,test_stage_c_unattended}.py`.
These are labelled `integration` cases, not provider/UI gate evidence.
The common layer selector discovers these labelled specs;
the normal E2E collector discovers tests/e2e/test_maintenance_workflow.py.
The frontend's existing channel, render-session, generation, transport and
Maintenance test entries remain in package.json/check_build.py; no second test
runner is introduced.

The 51-member progress oracle keeps the complete workload and result assertions,
with a 300-second overall bound and a separate 60-second monotonic-progress
check. Earlier 90-second readiness failures remain negative historical evidence,
not a product latency requirement or proof of deadlock. Controlled native/browser
drivers stay opt-in and require their separate release. See
[Maintenance generation](docs/testing/maintenance-generation.md) for the original
FAILED common/current affected-check composition, actual consumer observations
and remaining gates. No-probe manual native observation uses the existing
ReaderMode CLI and separately released CUA; it emits filesystem/picker receipts,
but the probe-only full HTTP/native-call inventory is unavailable. Actual public
pre/postconditions are not a fabricated PATCH response capture, and a wrapper
exit alone is not feature acceptance.

## EPIC-011 purpose discovery regressions

TASK-011-03 adds the automatically discovered `integration`-labelled T011D01–03
(folded from the retired `persistence` stage in `TASK-016-06`)
for pre-pagination purpose/personal filters, exact readable-version metadata and
historical search corpus/count/cache/cursor semantics. Public
`tests/e2e/test_purpose_discovery.py` uses the production binary, real
configuration rename/lifecycle/personal writes and CLI/HTTP equality. The native
`desktop/readerfacade/purpose_test.go` remains in the separately pinned module;
it checks closed native payload presence and actual HTTP forwarding/refusal.

The opt-in `internal/adapters/http/auth/browser/check_purpose.py` and
`spikes/viewer/check_purpose_native.py` use disposable synthetic public corpora
and compiled clients. They require explicit receipt/scratch paths and no provider
call. Browser keyboard/emulated touch and native host DOM/width observations are
separate evidence. [Purpose discovery](docs/testing/purpose-discovery.md) records
the actual selected checks and failed cohorts. These are affected checks, not a
new full common or assembled Epic pass.

## EPIC-011 owned-guidance upgrade regression

T011SK01 in `tests/integration/ai-workflows/owned_guidance_test.go` is
automatically enrolled under `integration` (converted to pure in-memory
`storagetest`/`memfs`/`//go:embed` with a controlled offline driver in
`TASK-016-10`). It admits exact historical v1.0.0 guidance, saves complete
output before an injected preparation failure, reopens under current packaging,
verifies original admitted identity and same-key replay, then consumes the saved
directory with a nil driver and zero additional Execute. A distinct new
admission captures current guidance. Real on-disk `skills.Materialize` upgrade
and `codex.Driver` `AQUARIUM_CONTEXT` env stripping are tracked for `TASK-016-12`
E2E triage; [the guidance record](docs/testing/purpose-guidance.md) owns
historical qualification boundaries.

## EPIC-011 assembled authoring composition

The historical `tests/integration/ai-workflows/purpose_authoring_test.go`
real-SQLite specs (`T011WF01/02`) were deduplicated in `TASK-016-10` into their
active real-component owners `tests/e2e/test_purpose_authoring.py` (public
signed CLI/HTTP composition including a genuinely committed lost Publish
acknowledgement) and `tests/e2e/test_authoring.py` (backup/restore and old
directory handle fencing). The finite manifest unit tests are in
`tests/unit/test_purpose_authoring_corpus.py`. These controlled checks make no
actual provider call.

The existing purpose browser/native drivers additionally accept an explicit
already-ready corpus and existing protected owner JSON. They do not initialize,
seed or restart that service. Their actual campaigns require Root's separate
serial runtime window; ordinary common execution does not launch them.
The native spike's explicit reader-credential-file input preserves its old
fixture default and keeps the selected token in memory. See
[workflow evidence and remaining gates](docs/testing/purpose-authoring-workflows.md).
The actual same-manifest Chrome/native campaigns now have bounded completed
proof after the documented workspace/history driver corrections and normal
selected test-pool preparation. Earlier failed campaigns remain failed; controlled
fixtures and actual Reader observations retain separate scope. Native named-call
visibility and child-content/physical-input limits remain explicit in the workflow
record. Its independent work assessment met the original five Reader questions
and P3/R2 additions without granting overall Goal success.

The first Task05 canonical common completed and failed: 1,609 Go It passed once
(211 unit, 103 integration, 1,295 persistence; six suite hooks separate), and
Python had 327 passes and one failure across 328 cases, with no skips. The public
scan testcase stopped at query_document validation of project_name_snapshot,
before its remaining unknown-scope/Review assertions, which remain NOT_RUN in
that acquisition. The separate Task03 correction restores the already canonical
three optional document-summary fields to the closed machine/embedded schemas.

The required replacement common passed: 1,609 Go It tuples each passed once
(211 unit, 103 integration, 1,295 persistence), with no missing/duplicate mandatory
tuple, DryRun false and no programmatic focus. Six suite hooks passed separately;
the 53 suite reports overlap packages across layers. Python passed 371 unique
cases (134 unit, 125 integration, 112 E2E), with zero failure, error or skip.
The complete original scan testcase and the Task05 public authoring composition
each passed once. All fifteen direct native commands exited 0 without timeout
or signal; 47 nested fault-fixture statuses remain separate.

The source inputs stayed byte-identical during that common. Later factual docs
have separate affected checks and do not repeat the backend gate. Gaori's
26 warning signatures are START/PASSED test-name matches, not established native
warnings or failures; the raw metadata count is retained. The workflow record
preserves the original failed aggregate/work FAIL/REWORK and every earlier
qualification. Proper current work/technical/final Goal assessment and member/
Epic acceptance remain separately owned; common never launches the opt-in
Reader campaigns.

## EPIC-011 metadata regressions

TASK-011-01 enrolls pure in-memory `integration`-labelled `T011P01–10` in `tests/integration/application/importer/document_purpose_integration_test.go` (converted in `TASK-016-10`), pure `T011ID01` generation identity under `unit`, and public real-component `tests/e2e/test_document_purpose.py` (historical pre-amendment `T011M01`/`T011M02` SQLite migration/metadata specs were superseded in `TASK-016-11`/`TASK-016-08` by validator/targeted DDL checks in `internal/adapters/sqlite/search_migration_test.go`, live populated `rev 30 -> rev 31` schema upgrade + `pre-migration-*.sqlite` snapshot verification in `tests/e2e/test_headless.py`, and purpose metadata roundtrips in `tests/e2e/test_document_purpose.py`, with historical `rev 1 -> rev 29` populated data-transform replay later added as real-SQLite `integration` and `deploy-int` coverage in `TASK-019-04` (`internal/adapters/sqlite/migration_integration_test.go`)); there is no additional test runner. [The metadata record](docs/testing/document-purpose.md) maps original requirements and current execution qualifications.

## EPIC-009 scheduling and policy regressions

*(Historical `EPIC-009` task checkpoints below record the pre-`EPIC-016` five-stage suite and E2E names executed at each task's acceptance. In `TASK-016-06` and `TASK-016-07`, `persistence` folded into `integration`, the pre-`TASK-016-07` port-boundary/warning E2E matrix moved to `cmd/haeryong/cli_preconditions_integration_test.go:97-109`, and `tests/e2e/test_maintenance_workflow.py` consolidated the seven `T00806`/`T00901`–`T00905` cases into `test_maintenance_public_schedule_policy_retention_config_cli_and_fixed_roster_restart` and `test_maintenance_controlled_budget_restriction_and_retention_cli_guard_roundtrip` with the `due + 122 seconds` natural wall-clock sleep retired per the 2026-12-05 owner amendment; see [test pyramid audit](docs/testing/test-pyramid-audit.md#7-executed-disposition-map-for-all-25-python-testse2e-files-134-baseline---34-retained-nodes) and [FakeClock mapping](docs/testing/test-pyramid-audit.md#93-fakeclock-go-coverage-mapping-for-retired-e2e-natural-wall-clock-waits).)*

`TASK-009-01` (accepted and committed at `f4235b6725c8c09c52286dd05b37dc57d3bfcd3a`, schema revision 27) and `TASK-009-02` (accepted under delegated member authority on base `f4235b6725c8c09c52286dd05b37dc57d3bfcd3a`, schema revision 28, `status: "done"`) historically enrolled `T00902-U1..U4` (`internal/application/scan/scheduler_test.go`), `internal/application/configuration` and `internal/adapters/http/v1` specs under `unit`; `T-009-01-03 retainBackups` (`internal/adapters/foundation/copy_correction_test.go`), `T00902-P1`, `T00902-P2` (`internal/adapters/sqlite/scan_test.go`) and `RF06`/`SC10` schema 28 coverage under `persistence` (now `integration`); `tests/contracts` (`112` cases) under `integration`; and the pre-`TASK-016-07` `T00901`/`T00902` cases in `tests/e2e/test_maintenance_workflow.py` under `e2e` (where the historical `T00902` run waited across `due + 122 seconds` for `>= 3` missed boundaries without `sqlite3` writes and made zero live provider calls; superseded in `TASK-016-07` by the consolidated fast roundtrip plus `FakeClock` Go coverage).

The opt-in browser driver `internal/adapters/http/auth/browser/check_settings_policy.py` (`40` cases), native Wails stage `spikes/viewer/check_reader_native.py --stages app,settings`, `desktop/readerfacade` `TestReaderTask0901ConfigurationScheduleResetAndRetentionParity` (`desktop/readerfacade/reader_test.go:2184`), the legacy saved-cron profile replay (`5/15`, `*/61`), and the controlled real-daemon `all_allowed_projects` public registration replay remain outside `make test`. Their post-restart schedule, paused-coalesced UI and registration due checks use controlled SQLite schedule due shifts (`-190s`/`-130s` at `60s`, `-5500s`/`-3700s` at `1800s`, and post-refresh due seeding) and synthetic/seeded paused-coalesced records rather than natural elapsed wall-clock stop timing, while Phase 2 and stale empty-scope retry races on `pendingGap` are proven by deterministic unit test `T00902-U2` item 8. On the frozen `T02-RESULT-C03` candidate (`sha256:7820c218ec50ec1370ede1feca50a031611b63121c92b8a50d6023d2e00c2aaf`, with complete identical post-run source and empty Git index independently verified), the replacement canonical `make test KEEP_GOING=1` common gate passed in `8,240,822` ms across all `15/15` native commands (`prepare` `9/9`, `unit` `2/2` with `218` Go `It` cases + `134` Python cases, `integration` `2/2` with `103` Go `It` cases + `125` Python cases, `persistence` `1/1` with `1,298` Go `It` cases, `e2e` `1/1` with `114` Python cases including `T00902` in `193.7s`; `1,619` selected Go `It` cases and `6` separate suite hooks, `373` Python cases, `0` aggregate failures and `0` skips for required cases; `26` extractor warning-pattern hits from the pre-`TASK-016-07` port-boundary/warning E2E matrix now covered in `cmd/haeryong/cli_preconditions_integration_test.go:97-109`), while the two earlier killed (`exit 143`) common runs and all historical test/driver/review negatives remain preserved in [scheduled configuration evidence](docs/testing/scheduled-configuration.md#task-009-02-durable-schedules-and-missed-run-coalescing). Subsequent `T02-RESULT-C04` and post-acceptance factual documentation overlays leave all `1,422` non-factual-doc product/test inputs unchanged and receive separate `validate_docs.py` and `git diff --check` verification without repeating the backend common gate. Normal `TASK-009-02` completion commit at `e46dd6ae4a4df70e2bd5e2a568a5509a6b9eb42c` and native finalization preceded `TASK-009-03`. `TASK-009-03` (accepted under delegated member authority on base `e46dd6ae4a4df70e2bd5e2a568a5509a6b9eb42c` at schema revision 28, `status: "done"`, accepted `C08` `sha256:02029cbf…` over tested `C07` `sha256:9304b301…`) historically enrolled `T00903` `storage`/`scan`/`work` unit specs, `T00903_P1..P7` and `DOWN03..05` persistence (now `integration`) specs, and the pre-`TASK-016-07` `T00903` budget/quota E2E (`E1–E4`, now consolidated into `test_maintenance_controlled_budget_restriction_and_retention_cli_guard_roundtrip`) in `tests/e2e/test_maintenance_workflow.py` (with opt-in controlled `TestTask09BudgetControlledUILauncher`, headless Chrome `check_reader.py --maintenance-budget-controlled`, and native Wails `check_reader_native.py --stages maintenance-budget-controlled` outside `make test`). On `C07` (`sha256:9304b301…`), the canonical `make test KEEP_GOING=1` common gate passed all `5` stages and `15` commands in `8,593,486` ms (`1,637` Go cases including `1,308` mandatory persistence once and `375` Python cases including `T00903` in `72.464s`), alongside `C07` focused `-race` `6/6` (`sha256:e121a9a4…`), controlled Wails `15/15` (`sha256:d12153a7…`), and unchanged-source Chrome retry pass (`sha256:0c6400e2…`), while the first `C07` Chrome HTTP 409/Reader timeout (`sha256:5a1b3f81…`, cause/frequency unestablished) and earlier `C01`/`C02`/`C04`/`C06` common failures remain recorded in [scan AI budget evidence](docs/testing/scan-ai-budgets.md). `C08` documentation separately passed integrity validation (`1,424` non-overlay inputs identical to `C07`), four scoped affected assessments passed, and independent original Task Goal evaluation satisfied `6/6` criteria (`achieved`, with `TE`'s `O-C05-1` fenced-cancel part satisfied and current restrictions on the unfenced path owned by `TASK-009-04`). The verified local `TASK-009-03` completion commit and native handoff precede `TASK-009-04` (not asserted as executed now); `TASK-009-04`..`06`, Stage C, and Master's overall Epic acceptance remain future work.

`TASK-009-04` (accepted under Coordinator delegated member authority on base `cd2e3b31bb9ea6428d65490c2da9369f75be0d18` at SQLite schema revision 28, `status: "done"`, accepted bounded D2 `sha256:a172991598a7873b7866df2ef3b656424eab9f75dee731569ed466ea58c54bc1` over tested C11 `sha256:eff77aab57ccb7fc704f73d8256ad408f0df3eade8397932a923832f8521effe`) historically enrolled `T00904_P1..P6` and `T00904_C10_RESTART_TYPED_CLOCK` (`internal/adapters/sqlite/scan_test.go`) under `persistence` (now `integration`), updated `tests/contracts/schema.json` / `test_provider_contracts.py` (`$defs.scan_policy_audit`, `manifest.json` updated) under `integration`, and the pre-`TASK-016-07` `T00904` restrictions E2E (`E1–E4`, now consolidated into `test_maintenance_controlled_budget_restriction_and_retention_cli_guard_roundtrip`) in `tests/e2e/test_maintenance_workflow.py` under `e2e` (with opt-in controlled `TestTask09BudgetControlledUILauncher`, headless Chrome `check_reader.py --maintenance-budget-controlled`, and native Wails `check_reader_native.py --stages maintenance-budget-controlled` outside `make test`). On C11 (`1,428` matched source/input rows post-run), the full canonical `make test KEEP_GOING=1` common gate passed all `5` stages and `15` native commands exit `0` in `8,981,179` ms (`1,645` selected Go `It` cases + `6` suite hooks and `376` Python cases including `T00904` `E1–E4` in `143.094s`), alongside C11 focused SQLite persistence `-race` (`14/14` across `T00904_C10_RESTART_TYPED_CLOCK`, `T00904_P1..P6`, and `T00903_P1..P7`), C11 controlled Native Wails (`exit 0` in `18.955s`, `16/16` probe rows, `Execute 7 -> 7`, `sent 6 -> 6`, `output_allowed: false`, clean teardown), and C11 controlled Headless Chrome (`exit 0` in `16.745s`, `complete`/`browser_closed`/`daemon_closed` true, `Execute 7 -> 7`, `sent 6 -> 6`, `output_allowed: false` — both controlled clients make zero live product-provider calls and do not exercise physical devices). Historical C1 common failure (`exit 2`), C10 common pass (`sha256:2a7e94e...`, historical/scoped to C10 only), and the two pre-C11 isolated `T00904_C10_RESTART_TYPED_CLOCK` failures (fixture admission exit `1`, then unchanged C10 post-restart clock/selection exit `1`) remain recorded in [running-job restriction evidence](docs/testing/running-job-restrictions.md); independent original Task Goal evaluation satisfied `6/6` criteria (`achieved`), strict current independent composition (`17` report references / `180` exact original closures) and Coordinator product review passed, and Coordinator accepted exact bounded `TASK-009-04` under Master's retained `EPIC-009` delegation. This post-acceptance factual overlay receives separate affected documentation checks without claiming a fresh backend common rerun. Verified local `TASK-009-04` completion commit and native handoff precede `TASK-009-05` (neither is asserted as executed yet); `TASK-009-05`, `TASK-009-06`, Stage C, and Master's overall Epic acceptance remain future work.


## Retention execution regressions (TASK-009-05)

The preceding paragraph retains the historical `TASK-009-04` checkpoint
(`TASK-009-04` is committed at `fc584790e668b3f7c69b24fa3e92df9e8f459426`).
`TASK-009-05` (`status: "done"` under Coordinator delegated member acceptance
on base `fc584790e668b3f7c69b24fa3e92df9e8f459426`, SQLite schema revision 29,
accepted exact C7 target
`sha256:21a1bf18f36ea1a8024c59fc2eff7d33e06cfecdf2adac9c83df6336b96d7a54`)
historically enrolled `T00905` specs in `./internal/application/retention` and
`./internal/application/configuration` under `unit`; `T00905-P1..P5` and
`T00905-DUE-1..3` (`./internal/adapters/sqlite`), `T00905-P1..P5`
(`./internal/adapters/foundation`), `T00905-E8`
(`./internal/application/import`), and `T00905-DAEMON-1..2`
(`./tests/integration/foundation`) under `persistence` (folded into `integration` in `TASK-016-06`); updated contract schemas
(`113` cases in `tests/contracts`) under `integration`; and the pre-`TASK-016-07`
`T00905` retention E2E (`#87`, now consolidated into
`test_maintenance_controlled_budget_restriction_and_retention_cli_guard_roundtrip`
in `tests/e2e/test_maintenance_workflow.py`) plus fixed
restarted search `#115` in `tests/e2e/` under `e2e` (with opt-in desktop facade
parity `desktop/readerfacade`, controlled Chrome
`internal/adapters/http/auth/browser/check_settings_policy.py` `44` cases, and
offline native Wails `spikes/viewer/check_reader_native.py --stages settings`
`15+10` outside `make test`). On exact C7, the full 5-stage Canonical Common
(`make test KEEP_GOING=1`) passed exit `0` in `9,756,800` ms across all five
stages (`1,668` selected Go specs: `232` unit, `103` integration, `1,333`
persistence; `378` Python tests: `135` unit, `126` integration, `117/117` E2E),
alongside applicable C5 serial controlled Chrome and offline Wails receipts
(zero live product-provider calls and zero physical-device execution), strict
current independent composition, and independent original `6/6` Task Goal
`achieved`. All historical C1–C6 negatives and diagnostics remain preserved in
[retention execution evidence](docs/testing/retention-execution.md). This
post-acceptance factual record overlay receives separate affected documentation
checks without claiming a fresh backend common rerun. This member is accepted
under delegated authority and its local completion commit and native handoff
follow (neither is asserted as already performed); `TASK-009-06`, Stage C,
Master overall Epic acceptance, and release/physical work keep their original
ownership.

## EPIC-015 Restated Common Test Contract (TASK-015-01)

`TASK-015-01` moves every service-level invariant previously observed only via
trusted-web-UI browser drivers into UI-free Go and Python checks before any
surface is removed, and restates the canonical `make test` and `make test-deploy`
membership under [`vp-8`](docs/testing/epic-019-verification-profile.md). The
complete file-by-file inventory, single-classification table, deliberate-break
proofs (`DB-01`–`DB-10`), and composed old+new receipts live in
[docs/testing/verification-migration.md](docs/testing/verification-migration.md),
and the bound `R2-04` parity-for-retirement record lives in
[docs/testing/gul-parity-record.md](docs/testing/gul-parity-record.md).

### Required Common Gate Members and Post-TASK-015-01 Counts

*(Note: line 212 above historically cited `29` `e2e-system` cases from `EPIC-019`;
HEAD `777ff85` prior to `TASK-015-01` collected `32` `e2e-system` and `4` `e2e-ui`
cases after `EPIC-012` added 3 manager E2E cases.)*

| Pipeline / Stage | Required members | Count before `TASK-015-01` (HEAD `777ff85`) | Count after `TASK-015-01` | Notes |
| --- | --- | ---: | ---: | --- |
| `make test` -> `prepare` | `gofmt`, Python syntax, Guards 1–3 (`layers-dryrun`, `layers-ast`, `layers-ast-tests`, `layers-deps-*`), `docs/testing/validate_docs.py`, contract digests (`tests/contracts/manifest.json`), `go mod verify`, `go vet ./...`, domain/app import boundaries, 4 cross-builds (`darwin/linux` × `arm64/amd64`) | 16 checks | 16 checks | Unchanged; enforces zero external components across `unit` and `int` (outside `1-B` local-SQLite files) |
| `make test` -> `unit` (Go) | `go tool ginkgo --race --label-filter="unit && !deploy"` across all unit-bearing packages (incl. new `internal/application/auth/issuance_invariants_test.go` `C-05a` spec) | 1,188 specs | 1,189 specs (+1) | Adds `T-015-01-03` `C-05a` service-layer issuance invariants (binding, race, single-use, reject/expiry) |
| `make test` -> `unit` (Python) | `pytest tests/unit docs/testing/test_validate_docs.py -m "not deploy"` | 266 cases | 266 cases | Unchanged |
| `make test` -> `int` (Go) | `go tool ginkgo --race --label-filter="integration && !deploy"` across all integration-bearing packages (incl. new `internal/adapters/http/v1/preconditions_integration_test.go` `M-06` 2 specs) | 499 specs | 501 specs (+2) | Adds `T-015-01-03` non-pairing `401`/`428`/`400`/`412` preconditions, concurrent CAS, and replay/revocation specs |
| `make test` -> `int` (Python) | `pytest tests/contracts -m "not deploy"` | 137 cases | 137 cases | `test_pinned_gul_consumer_when_checkout_is_selected` remains opt-in (`HAERYONG_GUL_CONTRACT_SOURCE`) |
| `make test` -> `e2e-system` | `pytest tests/e2e -m "e2e_system and not deploy"` (xdist; incl. new `tests/e2e/test_verification_migration.py` `M-01`..`M-04`) | 32 cases | 36 cases (+4) | Adds UI-free dropped-ack/lost-`201` receipts (`M-01`), cockpit UDS preconditions & `EPIC-012` manager (`M-02`), SSE/poll/resync/revocation (`M-03`), resumable transfer `422 HASH_MISMATCH`/Range & `source_evidence` (`M-04`) |
| `make test` -> `e2e-ui` | `pytest tests/e2e -m "e2e_ui and not deploy"` (incl. new `tests/e2e/test_verification_migration.py` `M-05`) | 4 cases | 5 cases (+1) | Adds UI-free single-port `/r/`, `/rd/`, `/__haeryong/loader.js` dual CSP/deflection/`principal-end` (`M-05`); `test_pinned_gul_reads_live_discovery` remains opt-in (`HAERYONG_GUL_CONTRACT_SOURCE`) |
| `make test-deploy` -> `deploy-unit` | `unit && deploy` | 0 enrolled | 0 enrolled | Clean `0 enrolled` pass |
| `make test-deploy` -> `deploy-int` | `integration && deploy` (`internal/adapters/sqlite/migration_integration_test.go`) | 19 specs | 19 specs | Multi-era populated SQLite migration soak |
| `make test-deploy` -> `deploy-e2e-system` | `pytest tests/e2e -m "e2e_system and deploy"` (serial; `test_f12` × 2 + `test_search::SC16`) + 5 workload reports (`f12.json`, `f12-http.json`, `sc20.json`, `rf07-f12.json`, `sc16.json`) | 3 cases | 3 cases | Unchanged |
| `make test-deploy` -> `deploy-e2e-ui` | `e2e_ui and deploy` (0 enrolled), `internal/adapters/http/auth/browser/check_cockpit_renderer.py --race` (`desktop/readerfacade` retired in `TASK-015-03`) | 2 external runners | 1 external runner (`TASK-015-03`) | `check_cockpit_renderer.py --race` stays permanent; `desktop/readerfacade` retired in `TASK-015-03` |

### Cases Scheduled to Leave or Retarget in Downstream `EPIC-015` Tasks

Zero cases or product surfaces are removed in `TASK-015-01`; all enrolled
common-gate tests (`make test`, including `M-01`–`M-07`) and all five current
legacy/Companion/frontend checks (`check_cockpit_screens.py`,
`check_reader.py --cockpit-compatibility-only`, `check_cockpit_renderer.py --race`,
`desktop/readerfacade -race`, `frontend/check_build.py`) pass on the unchanged
product, while two historical pre-`EPIC-007`/pre-`EPIC-017` manual browser
drivers (`check_transfer.py`, `check_reader_recovery.py`) failed on legacy UI
locator/superseded `consumed-handoff` drift (honestly recorded in
[docs/testing/verification-migration.md](docs/testing/verification-migration.md#41-legacy-drivers-executed-alongside-moved-checks),
with their underlying service behaviors now covered UI-free by `M-01`, `M-04`,
and `M-05`). Downstream removals follow the exact record in
[docs/testing/verification-migration.md](docs/testing/verification-migration.md):

- **Leaving or retargeting at `TASK-015-02` (trusted web UI shell, Browser Connect pairing, browser-only & `EPIC-017` Tailscale exposure removal):**
  - *Retiring shell-serving assertions (subject removed):* `GET /` trusted-shell HTML blocks in `tests/e2e/test_ai_off_viewer.py:164-167`, `tests/e2e/test_headless.py:37-41,318-319` (replaced by typed refusal checks); `internal/adapters/http/auth/handler_test.go:321-379` (2 specs); `internal/adapters/http/auth/shell_assets_integration_test.go` (1 spec); shell portion of `internal/webassets/webassets_test.go` (retaining `renderer/loader.js` integrity check).
  - *Retiring browser-origin pairing & `EPIC-017` exposure assertions (subject removed):* browser-origin pairing UI/route tests (`test_contracts.py` `pairing_*` schemas, `operation-manifest.json` browser pairing routes, `internal/adapters/http/auth/handler_test.go` browser-pairing route cases while keeping service-layer `C-05a` invariants in `internal/application/auth/issuance_invariants_test.go`), `network.remote_enabled`/`external_base_url`/`allowed_origins`/`tailscale_guidance` segments in `tests/e2e/test_copies.py`, `tests/e2e/test_stage_c_unattended.py`, `cmd/haeryong/config_exposure_test.go`, `cmd/haeryong/doctor_*_test.go`, `cmd/haeryong/single_port_lifecycle_diagnostics_test.go`, `internal/application/configuration/{exposure,single_port_lifecycle,renderer_ingress,renderer_pool}_test.go`, and `remember_device_default`/`pairing_expiry_seconds` assertions (retaining permanent `origin-state/ledger.json` historical renderer-origin reservation tests and `shell_origins` tests).
  - *Retargeting credential-issuance fixtures (behavior retained):* `tests/e2e/harness.py:484-504 Product.owner()`, `tests/e2e/test_stage_c_unattended.py:115`, `cmd/haeryong/controlled_ui_launcher_test.go` (`TestTask09BudgetControlledUILauncher`, actively used by `tests/e2e/test_maintenance_workflow.py:277`), `tests/manual/check_real_gul_cockpit.py:714-726`, and the 38 Go pairing-mint helpers across 109 test files (`396` leaf specs) retarget to `TASK-015-02`'s pairing-free headless local-control CLI owner token issuance / `storagetest.AddOwnerSession`.
  - *Retiring opt-in trusted-shell browser drivers (subject removed / presentation owned by Gul):* 33 non-enrolled files under `internal/adapters/http/auth/browser/` (excluding retained permanent `check_cockpit_renderer.py`), with service-side coverage already preserved by `M-01`–`M-07` and presentation owned by Gul `5624be70` + `R2-04`.
- **Leaving at `TASK-015-03` (Companion & Haeryong web screen bundle retirement):**
  - `desktop/readerfacade` (`-race`, 122 tests) exits `make test-deploy`'s `deploy-e2e-ui` stage (`check_cockpit_renderer.py --race` remains permanently enrolled); `desktop/onboarding` (25 tests), `desktop/cmd/companion` (12 tests), `spikes/viewer/` native Wails drivers, `frontend/consumable` screen bundle and Haeryong web-screen `frontend/src/app` tests, `TestTask06ControlledUILauncher`, and `tests/contracts/test_repo_drift_contracts.py` screen-bundle assertions retire (splitting out retained `haeryong-loader-v3` / `/__haeryong/loader.js` integrity verification).
