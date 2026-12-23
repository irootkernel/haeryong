# EPIC-019 test optimization and verification-pipeline exit gate

**Epic:** `EPIC-019`
**Profile:** [`vp-8`](epic-019-verification-profile.md)
**Decision:** `pass` (independent Whole-Epic Validation v3 complete and explicit Master overall acceptance recorded on `2026-12-23`, with `M1` and `L1`–`L3` accepted as documented non-blocking residuals)
**Reviewed code/test revision:** `f16db03220a80393a0cbcea88cd7925d17becbf7` (frozen across all four consecutive `TASK-019-06` stability runs; Step A docs-only additions at `082d68635826f2179796522aac2923a98acc8c55`)
**Environment:** macOS ARM64 (`darwin/arm64`), Go `1.27.1` (`go.mod` pinned; host `PATH` had `go1.27.5`), Python `3.14.6` (`.venv`), headless Chrome via `playwright-cli`, `ai.enabled: false` (zero provider calls)
**Independent reviewer:** Whole-Epic Validation v3 (`22d0760..082d686`): `herdr-review(claude opus high)` returned `COMMENT` (`High 0`; architecture/security/production diff `APPROVE` with `0` findings); continuity `EE.EPIC-019.continuous` returned `verdict: "pass"` (`ready_for_epic_master_acceptance: true`)

## Member tasks and commits

Execution order followed explicit `depends_on` edges (`01 -> 05 -> 02 -> 03 -> 04 -> 06`):

| Order | Task | Commit | Evidence / Summary |
| --- | --- | --- | --- |
| 1 | `TASK-019-01` | `3f942451a1b89d82622db0bdf7ced7538332a96d` | [TASK-019-01](../tasks/EPIC-019/TASK-019-01.md) — Runner exit/tail preservation, `0700` E2E failure artifact retention, HMAC/UDS readiness probes, channel-synced Codex driver cancellation tests, bounded `query_timeout` `503` retry |
| 2 | `TASK-019-05` | `52ab0ddfca3e68382649b2a02edbfea9530cc8a4` | [TASK-019-05](../tasks/EPIC-019/TASK-019-05.md) — Two-pipeline `make test` (`!deploy`) / `make test-deploy` (`deploy`), zero `test-offline`, 4-OS/arch cross-builds in `prepare`, multi-label dry-run filtering, serial `deploy-e2e-system`, hard 5-report validation, `-race` `check_cockpit_renderer.py` |
| 3 | `TASK-019-02` | `be2cf840e8fe2de6830b432ab0eaa3c0366eb887` | [TASK-019-02](../tasks/EPIC-019/TASK-019-02.md) — Extracted `runDaemon` / `daemonDeps` (`os.Unsetenv(contextrefs.Env)` preserved in `execute()`), deduplicated both controlled UI launchers, isolated env/`GitVerifier`/spool/`Clock` seams with `FakeClock` unit tests |
| 4 | `TASK-019-03` | `a57e9af6a169890a72fc1077039666c7f7e2d40e` | [TASK-019-03](../tasks/EPIC-019/TASK-019-03.md) — Removed all 8 prose/table-scraping/raw-`.go`-hash patterns with behavioral/machine-contract replacements (`httpauth` `193` + `localcontrol` `10` = `203` ops, golden digests), refactored `docs/testing/test_validate_docs.py` to synthetic fixtures (`14` unit tests in `test-unit`) |
| 5 | `TASK-019-04` | `f16db03220a80393a0cbcea88cd7925d17becbf7` | [TASK-019-04](../tasks/EPIC-019/TASK-019-04.md) — File-level `1-B` `checklayers` (`Ban 2/3/5/6` 100% incl. `service.OpenWriter`/`OpenRecoveryWriter`), 4 `manual_provider_*` reclassifications + `prepare` guard, `internal/adapters/sqlite` `sqlmock` `393 -> 6` (`-98.5%`), populated `rev 1 -> 31` + `rev 15` rollback + 19-checkpoint `deploy-int` soak |
| 6 | `TASK-019-06` | `082d68635826f2179796522aac2923a98acc8c55` | [TASK-019-06](../tasks/EPIC-019/TASK-019-06.md) — `vp-8` profile, finalized `TESTING.md`, mandatory `make test-deploy` anti-erosion gates in `docs/templates/epic-gate.md` and `docs/operations/release-checklist.md`, 4 consecutive full-pipeline stability runs, this gate record |

## Authoritative stability verification receipts (`TASK-019-06` Step B)

All four runs executed consecutively on the exact frozen code/test tree (`f16db03220a80393a0cbcea88cd7925d17becbf7` + Step A docs). All elapsed wall-clock values are **informational only (non-gating)** per `TESTING.md` and `vp-8`.

| Run | Command | Exit | Elapsed (info) | Go unit | Py unit | Go int | Py int | E2E system | E2E UI | `DATA RACE` | `e2e*/failures/` |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | `make test` | `0` | `833.82s` (`13m 54s`) | `1,149` / `44` suites (`2m 7.48s`) | `266` (`65.73s`) | `459` / `23` suites (`59.65s`) | `136` (`0.46s`) | `29/29` (`499.79s`) | `4/4` (`12.48s`) | `0` | `0` |
| 2 | `make test` | `0` | `819.52s` (`13m 40s`) | `1,149` / `44` suites (`1m 57.50s`) | `266` (`53.39s`) | `459` / `23` suites (`54.54s`) | `136` (`0.38s`) | `29/29` (`519.87s`) | `4/4` (`15.77s`) | `0` | `0` |
| 3 | `make test KEEP_GOING=1` | `0` | `928.35s` (`15m 28s`) | `1,149` / `44` suites (`2m 10.21s`) | `266` (`73.86s`) | `459` / `23` suites (`1m 4.61s`) | `136` (`0.50s`) | `29/29` (`572.71s`) | `4/4` (`12.84s`) | `0` | `0` |
| 4 | `make test-deploy` | `0` | `2,502.46s` (`41m 42s`) | `0 enrolled` (Py `0 enrolled`) | — | `19/19` / `1` suite (`9.49s`; Py `0 enrolled`) | — | `3/3` (`2,360.60s`) | Py `0 enrolled` + `desktop/readerfacade -race` `ok` + `check_cockpit_renderer.py --race` | `0` | `0` |

Note on Run 1 wrapper check: `make test` Run 1 exited `0` with `0 DATA RACE` and `0` `e2e*/failures/` directories; the wrapper script's first path scan matched a synthetic unit-test fixture (`unit/pytest-tmp/test_e2e_failure_retention_0700/stage/failures`) and was corrected to skip `pytest-tmp` before running Runs 2–4.

**Evidence retention disclosure:** Transient `/Volumes/RootKernel/tmp/haeryong-tests-*` run roots were parsed and deleted after each passing run to avoid leaving large disposable profiles on disk (no raw `environment.json` or workload JSON artifacts are committed to Git). Individual per-file SHA-256 digests of the five deploy workload JSON reports (`f12.json`, `f12-http.json`, `sc20.json`, `rf07-f12.json`, `sc16.json`) and renderer output were not retained after transient run-root cleanup; byte counts/JSON validity and renderer outcome are captured in `task01906-stepb-receipt.json`. Compact parsed receipts and full stdout/stderr logs remain in conversation scratch:
- `task01906-stepb-receipt.json` (`sha256:56373e733e7d5a9722493c264d54d5d314339165c3d6ed37036e24eef682f0f6`)
- `make_test_1.log` (`sha256:aafd9a667372595f3efddf6a555a5c3a2e3509ae4836972bf312ec68a94586f2`)
- `make_test_2.log` (`sha256:521a86203ee998fb8bc5625304d8302dcb310dbb2d05b550807e709958c3ba2c`)
- `make_test_keep_going.log` (`sha256:abbae2a26b56890225b198c82c7a149ebf739032a175305b79bd59dca3d9e39d`)
- `make_test_deploy.log` (`sha256:e0ec4460af28a296fa99c5ff61179518fae58d41b52e4c8a77017219935d6735`)

### Required `make test-deploy` artifacts (Run 4)

| Artifact | Status | Observed details |
| --- | --- | --- |
| `f12.json` | Valid JSON | `122,477` bytes |
| `f12-http.json` | Valid JSON | `122,369` bytes |
| `sc20.json` | Valid JSON | `833` bytes (`two_character_full_body_fallback_ms: 26110.44`, `retryable_searches: 29`) |
| `rf07-f12.json` | Valid JSON | `432` bytes |
| `sc16.json` | Valid JSON | `540` bytes |
| `desktop/readerfacade -race` | Pass | `go test -race -count=1 ./readerfacade/...` exited `0` |
| `check_cockpit_renderer.py --race` | Pass | `passed: true`, `race_instrumented: true`, `provider_calls: 0` |
| `crossvolume.json` (`make test` Runs 1–3) | Valid JSON | `486` bytes each |

## Baseline-to-final coverage disposition (zero unapproved loss)

| Layer | Pre-`EPIC-019` baseline | Final (`EPIC-019`) | Disposition |
| --- | --- | --- | --- |
| Go `unit` | `1,148` | `1,149` (`44` suites) | Ordered SQL-regex `sqlmock` specs in `internal/adapters/sqlite` migrated to real local-SQLite `integration` (`393 -> 6` unit driver-fault stubs; `internal/adapters/foundation` retains its existing `154` `memfs`+`sqlmock` `Expect*` calls alongside `foundation_integration_test.go`). Progression: `1,148` (`TASK-019-01`/`05`) -> `1,171` (`TASK-019-02` seam/`FakeClock` specs) -> `1,174` (`TASK-019-03` router parity & golden output digest specs) -> `1,149` (`TASK-019-04` moved sqlite repository specs to `integration`, accounting for `34` spec titles replaced by behavioral `integration` counterparts) (`+1` net) |
| Python `unit` | `216` | `266` | Retains all packaging/orchestration checks (prose `SKILL.md` replaced by frontmatter/SHA parity), adds `TASK-019-01`/`05`/`04` orchestration/guard tests, and enrolls `14` synthetic `docs/testing/test_validate_docs.py` tests moved from `int` (`+50` net) |
| Go `integration` | `418` | `459` (`!deploy`, `23` suites) + `19` (`deploy-int`, `1` suite) = `478` | Absorbs migrated real local-SQLite/TempDir behavioral specs across `sqlite`, `foundation`, `clientstate`, and `content/staging` plus populated `rev 1 -> 31` / `rev 15` rollback / 19-checkpoint soak specs; 4 build-tagged live/replay files reclassified cleanly to opt-in `manual_provider_live` / `manual_provider_replay` (`+60` total) |
| Python `integration` | `150` | `136` | `docs/testing/test_validate_docs.py` moved cleanly from `int` to `unit` (`150 - 13 = 137`; `test_repo_drift_contracts.py` raw `.go` hash check replaced by Go `unit` golden output digest tests in `search` and `references`, leaving `136` contract tests running in `0.38–0.50s`) |
| Python `e2e` | `36` | `29` (`e2e-system`) + `4` (`e2e-ui`) + `3` (`deploy-e2e-system`) = `36` | `100%` disjoint partition (`29 + 4 + 3 + 0 = 36/36`), zero removed scenarios, zero `test-offline` target |

## Informational before/after elapsed observations (non-gating)

- Routine `make test` (`!deploy`): **`819.52s–928.35s` (`13m 40s–15m 28s`)** across Runs 1–3 (compared to the initial `TASK-019-05` `!deploy` split baseline of `e2e-system` `906.63s` + `e2e-ui` `25.24s` + `unit`/`int` `~120s`, and the earlier single-tier `TASK-019-01` `make test` run including F12/SC16).
- `pytest-int` (`tests/contracts` only): **`0.38s–0.50s`** (compared to `57.47s` in `TASK-019-05` when `test_validate_docs.py` copied the full `docs/` tree 13 times).
- `go-int` (`459` specs / `23` suites incl. real local SQLite & `rev 1 -> 31` migrations): **`54.54s–64.61s`** (under `240s` hang guard).
- `deploy-int` (`19`-checkpoint populated migration soak): **`9.49s`** (under `240s` hang guard).
- `make test-deploy` (full serial heavy/soak + browser/Companion): **`2,502.46s` (`41m 42s`)**.

No quantitative latency or speedup pass/fail gate exists in `Makefile`, `tests/run_checks.py`, `.gaori/tester.yaml`, or Gate acceptance criteria (individual Go unit tests retain generous hang guards such as `< 20s` in `internal/adapters/ai/codex/driver_test.go:355`).

## Production, contract, and security-pin digests

| File / constant | Value / size | File SHA-256 | Status vs `22d0760` |
| --- | --- | --- | --- |
| `internal/adapters/sqlite/store.go` | `const SchemaRevision = 31` | — | Constant untouched |
| `skills/use-haeryong/SKILL.md` | `metadata.version: "1.4.1"`, `23,951` bytes | `25370d6479f92503354f162246f2ca8338bc5103358bbfed0ba8c61e6ea0ab22` | File untouched |
| `tests/contracts/operation-manifest.json` | `72,595` bytes | `55afde5ab36f3fce476fd06111689a3a90ee921bc9456aaf115bf0857c7bb6ff` | File untouched |
| `tests/contracts/schema.json` | `288,536` bytes | `ad0b1d769f2dbaa7bf6cb4ef92101a61f438ae9aef4d634b5ab824c7f9328b91` | File untouched |
| `cmd/haeryong/state_prod.go` | `499` bytes | `fcc4a584e1c14b3f2c3019aaac74b30110aaf6c8b1066eb8058b3e62aa75b927` | File untouched |
| `internal/adapters/sqlite/provider_transport.go` | `8,526` bytes (`codex`, `0.164.0`, 64-char `BinarySHA`) | `45576d18e44f5c3f0ef5041ad570074eec4db93825ba862342be811c718e17d8` | File untouched |
| `internal/adapters/ai/codex/driver.go` | `Version = "0.164.0"` (`:24`), `DarwinARM64SHA = d8990e3e…f499cf` (`:25`) | `10fa6396dee6efefc8e1ddbe8ce6bcb8d0c6ecee81fdb3d572ba6a872da2f213` | `Clock`/`CancelGrace`/`awaitTurnTerminal` added in `TASK-019-02`; lines 24–25 pin constants untouched |

Historical `docs/testing/epic-harmony-verification-profile.md` (`vp-6`), `docs/testing/epic-016-verification-profile.md` (`vp-7`), and all `EPIC-001`..`EPIC-018` gate records remain untouched.

## Anti-erosion gate wiring

- [`docs/templates/epic-gate.md`](../templates/epic-gate.md) and [`docs/operations/release-checklist.md`](../operations/release-checklist.md) now require both a passing `make test` receipt and a passing `make test-deploy` receipt (with all 5 deploy workload JSON reports, `desktop/readerfacade -race` until `EPIC-015` retires Companion, and `-race` `check_cockpit_renderer.py` for the permanent opaque-sandbox renderer).
- `docs/testing/validate_docs.py` runs in `test-prepare` against the full real `docs/` tree while `docs/testing/test_validate_docs.py` exercises synthetic minimal fixtures in `test-unit`.

## Decision and remaining boundaries

- **Status:** `EPIC-019` passed Whole-Epic Validation v3 (`EE.EPIC-019.continuous`: `pass`; `herdr-review(claude opus high)`: `COMMENT`, `High 0`) and received explicit Master overall acceptance on `2026-12-23`. All four consecutive runs completed with zero `DATA RACE`, zero required-test skips, and zero `e2e*/failures/` directories.
- **Accepted non-blocking residuals (Master `2026-12-23`):**
  - `M1`: `internal/adapters/foundation` retains `154` existing `memfs`+`sqlmock` `Expect*` calls alongside `foundation_integration_test.go`.
  - `L1`–`L3`: `single_port_lifecycle_diagnostics_test.go:189-192,210` exact `details.reason` strings; `behavioral_contracts_integration_test.go:150-156` inactive retention guard order; `launchd_darwin_integration_test.go:43,155` `HaveOccurred()`.
- **Unverified / out-of-scope boundaries:** Real provider calls (`manual_provider_live` / `manual_provider_replay`), physical second-device/mobile browsers, Linux/AMD64 runtime execution, and Gul frontend integration remain outside `EPIC-019`. `TestTask06ControlledUILauncher -controlled-selfcheck` retained its pre-existing `blocked_required_branches` exit documented in `TASK-019-02`. In `e2e-ui`, `tests/e2e/test_cockpit.py:498-503` (`test_pinned_gul_reads_live_discovery`) is an opt-in Gul probe that returns early under `HAERYONG_REQUIRED_TEST_STAGE=e2e` unless `HAERYONG_GUL_CONTRACT_SOURCE` is set.
- **Next step:** `EPIC-019` closes with sole-consumer retirement of `docs/todo/TODO-EPIC-019-test-optimization.md` into [`EPIC-019` Canonical Outcomes](../epics/EPIC-019.md#canonical-outcomes); [`EPIC-012`](../epics/EPIC-012.md) opens next under [`vp-8`](epic-019-verification-profile.md).
