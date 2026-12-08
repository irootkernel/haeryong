---
id: "EPIC-016"
type: "epic"
title: "Test pyramid restructuring, deduplication, and race-safe verification gate"
status: "in_progress"
depends_on: ["EPIC-014"]
completion_requires: ["TASK-016-01","TASK-016-02","TASK-016-03","TASK-016-04","TASK-016-05","TASK-016-06","TASK-016-07","TASK-016-09","TASK-016-10","TASK-016-11","TASK-016-12","TASK-016-08"]
---

# EPIC-016: Test pyramid restructuring, deduplication, and race-safe verification gate

## Goal

Restructure Haeryong's headless test suite from an inverted, serial `persistence`-heavy layout into a disciplined, race-enabled three-layer test architecture governed by the [2026-12-08 owner amendment](../decisions.md#owner-amendment-2026-12-08-zero-external-components-in-unit-and-integration-with-non-overlapping-layers): **all 6 external components (real SQLite DB, real `git` binaries, real OS subprocesses/binaries/signals, real disk filesystem I/O, real TCP/UDS sockets, and real wall-clock waits) are banned across both `unit` and `integration`** (replaced strictly with offline in-memory mocks, stubs, and fakes), **only `e2e` uses real external components**, every single-unit invariant is pushed down to `unit`, every `e2e` assertion provable without real external components is pushed down to `integration`/`unit`, and **no two layers duplicate test purpose**. Remove redundant cross-layer test duplication, retire the separate `persistence` stage under permanent 6-component structural guards, preserve `-race` across every Go layer and the E2E binary, and introduce bounded parallel execution with deterministic port isolation so future Epics (`EPIC-012`, `EPIC-015`) verify cleanly and fast.

All twelve ordered Tasks (`TASK-016-01` through `TASK-016-07`, `TASK-016-09` through `TASK-016-12`, and final gate `TASK-016-08`) have completed member delivery, verified in [epic-016-test-pyramid-gate.md](../testing/epic-016-test-pyramid-gate.md); `EPIC-016` remains `in_progress` pending whole-Epic independent validation and actual Master overall acceptance. AI remains off by default.

## Detailed SOT

[Test-pyramid execution dossier](../todo/TODO-EPIC-016-test-pyramid.md) links the canonical owners, six-round independent plan-review resolutions, cross-task safety boundaries, and open implementation choices for this Epic.

## Entry gate and execution order

Complete and review [EPIC-014](EPIC-014.md) (after [EPIC-013](EPIC-013.md) and completed [EPIC-010](EPIC-010.md)), including its accepted exit gate, before implementation. Recheck the committed `EPIC-014` baseline (`93391df` / closeout `1f612e7`) at execution entry. Apply the [execution protocol](../execution-protocol.md) and the [2026-12-05 owner amendment](../decisions.md#owner-amendment-2026-12-05-test-pyramid-restructuring-deduplication-and-race-safe-verification-gate).

This Epic runs after `EPIC-014` and before [EPIC-012](EPIC-012.md) and [EPIC-015](EPIC-015.md) (`EPIC-014 -> EPIC-016 -> EPIC-012 -> EPIC-015`) so subsequent Epics execute against the restructured 4-stage gate (`prepare`, `unit`, `integration`, `e2e`). All twelve Tasks are strictly offline, require no live AI provider, Dolgorae, Gul or physical device, and preserve green `make test` and `python3 -B docs/testing/validate_docs.py` at every Task boundary.

## Ordered tasks

| Order | Task | Outcome area | Dependency |
| --- | --- | --- | --- |
| 1 | [TASK-016-01](../tasks/EPIC-016/TASK-016-01.md) | Generate automated baseline coverage audit ledger and ratify disposition map | EPIC-014 |
| 2 | [TASK-016-02](../tasks/EPIC-016/TASK-016-02.md) | Optimize `nomination.go` byte-identically, isolate worker port/renderer bands, and enable race-safe parallel runners | TASK-016-01 |
| 3 | [TASK-016-03](../tasks/EPIC-016/TASK-016-03.md) | Build composable race-safe `storagetest` fakes and migrate `internal/adapters/http/*` tests out of `persistence` | TASK-016-02 |
| 4 | [TASK-016-04](../tasks/EPIC-016/TASK-016-04.md) | Rebalance `cmd/haeryong`, `localcontrol`, and `client` CLI/adapter tests and split mixed allowlist files | TASK-016-03 |
| 5 | [TASK-016-05](../tasks/EPIC-016/TASK-016-05.md) | Rebalance `internal/application/*` into `unit`, relocate real-DB specs to `tests/integration/<domain>`, and deduplicate `sqlite`/`foundation` | TASK-016-04 |
| 6 | [TASK-016-06](../tasks/EPIC-016/TASK-016-06.md) | Atomically fold `persistence` into `integration` with three-tier structural guards and updated budgets/docs | TASK-016-05 |
| 7 | [TASK-016-07](../tasks/EPIC-016/TASK-016-07.md) | Slim `tests/e2e` to happy paths and black-box-only scenarios with `-race` binary and parallel canonical F12 | TASK-016-06 |
| 8 | [TASK-016-09](../tasks/EPIC-016/TASK-016-09.md) | Establish zero-external-component test infrastructure (`sqlmock`, `memfs`, `fakeexec`, `memnet`) and thin adapter DI seams (2026-12-08 amendment) | TASK-016-07 |
| 9 | [TASK-016-10](../tasks/EPIC-016/TASK-016-10.md) | Eliminate all 6 external components from `tests/integration/*` and push down to `unit` or pure in-memory `integration` with zero duplication | TASK-016-09 |
| 10 | [TASK-016-11](../tasks/EPIC-016/TASK-016-11.md) | Eliminate all 6 external components from `internal/adapters/*`, `internal/application/*`, and `cmd/haeryong` with zero duplication | TASK-016-10 |
| 11 | [TASK-016-12](../tasks/EPIC-016/TASK-016-12.md) | Re-audit `tests/e2e` for lower-layer pushdown/deduplication and harden `prepare` guards to ban all 6 external components across `unit` and `integration` | TASK-016-11 |
| 12 | [TASK-016-08](../tasks/EPIC-016/TASK-016-08.md) | Verify full 4-stage race-enabled gate (2× parallel stability), recalibrate final `3×` budgets, sync docs, and close `EPIC-016` | TASK-016-12 |

## Target test architecture

### Layer pyramid and `-race` invariant

- **`unit` (Go `--race --procs=N` + Python `tests/unit`)**: primary layer for every isolated logical unit (domain rules, codecs, schedulers, policy evaluators, configuration, single-service business rules, adapter SQL/FS/command-runner contracts) driven strictly by offline in-memory mocks, stubs, and fakes (`storagetest`, `sqlmock`, `memfs`, `fakeexec`, `memnet`, `FakeClock`). Zero real SQLite, zero `git`/OS subprocesses, zero disk FS/`TempDir`, zero TCP/UDS sockets, zero wall-clock sleeps.
- **`integration` (Go `--race --procs=N` + Python `tests/contracts` & `docs/testing/test_validate_docs.py`)**: pure in-memory multi-component wiring and contract tests (HTTP handlers + services + fake ports via `httptest.ResponseRecorder`/`memnet.HandlerRoundTripper`, in-process CLI-to-HTTP wiring, cockpit protocol over `memnet.PipeListener`, machine schema/contract checks). **Zero real external components** — all 6 external components (real SQLite DB, real `git`, real OS subprocesses/signals, real disk FS/`TempDir`, real TCP/UDS sockets, real `time.Sleep`) are banned under the 2026-12-08 owner amendment.
- **`e2e` (Python `pytest-e2e` with `-p xdist -n N --dist worksteal`, `-race` compiled `cmd/haeryong` binary)**: lean top layer dedicated exclusively to end-to-end user happy paths and invariants that strictly require real external components (real SQLite engine DDL/FTS5/migrations/WAL, real OS filesystem `0600`/EXDEV/atomic rename, real `git` capture, real UDS/TCP sockets, real `haeryong` binary lifecycle & `SIGKILL` crash recovery, two parallel canonical F12 transfer/export/interruption scenarios) with zero purpose duplication against `unit`/`integration`.

### Permanent three-tier structural guard (`TASK-016-06`)

Retiring the separate `persistence` stage must never allow real external components to leak back into `unit` or `integration`. Alongside the existing legacy `func Test` ban and the exact `cmd/haeryong/controlled_ui_launcher_test.go` exception (`tests/run_checks.py`), `prepare` enforces three permanent tiers (expanded to all 6 external components across both `unit` and `integration` in `TASK-016-12`):

1. **Exhaustive Ginkgo label check (`go tool ginkgo --dry-run --json-report`)**: run serially across all test-bearing packages from `go list ./...`; every spec's combined leaf + container labels must be strictly `unit`, `integration`, or an approved manual label (`manual_references`, `manual_sc19`), with zero lingering `persistence` labels.
2. **File-level AST isolation (`tests/tools/checklayers`)**: bans all 6 external components across both `Label("unit")` and `Label("integration")` Go test files (real SQLite `modernc.org/sqlite`/real `Open`/`service.OpenWriter`, `os/exec`/`exec.Command`/`testBinary`/`startDaemon`, `syscall.SIGKILL`/`SIGTERM`/`Kill`/`Flock`, real disk FS `os.MkdirTemp`/`TempDir`/`os.WriteFile`/`os.Create`/`os.OpenFile`, real network sockets `net.Listen`/`net.Dial`/`httptest.NewServer`, and real wall-clock `time.Sleep`/`NewRealClock`).
3. **Package-level test dependency ban (`go list -test -deps`)**: enforces zero `modernc.org/sqlite` or unauthorized real external-component dependencies across `unit` and `integration` test dependency graphs (excluding `internal/adapters/http/auth/browser/cmd/fixture`), kept strictly separate from `prepare`'s production `net/http`/`database/sql` dependency boundary.

### Fake store, parallelism, F12, and wall-clock boundaries

- **No monolithic 187-method fake database**: `internal/application/storage/storagetest` uses the proven interface-embedding + `sync.Mutex` pattern, complemented by offline `internal/testutil/{sqlmock,memfs,fakeexec,memnet}` test doubles (`TASK-016-09`) so neither `unit` nor `integration` touches real SQLite, disk FS, `git`, OS processes, or OS sockets. Genuine real-SQLite-engine / OS-filesystem / `SIGKILL` invariants belong exclusively in non-overlapping `tests/e2e` scenarios.
- **No SQLite template DB cloning**: every real SQLite test initializes through production paths so `library_id`/`profile_id`/`owner_id`/`auth_epoch` uniqueness and cross-profile guards remain uncompromised.
- **Byte-identical `nomination.go` optimization**: `ProjectNominationBatchCards` retains exact output bytes and `CardPayloadDigest` via per-card encoding caches and additive envelope math, verified against a test-local reference copy of the original algorithm.
- **Disjoint per-worker port and renderer-pool bands**: workers (`w < 4`, `GinkgoParallelProcess() <= 4`) allocate daemon ports, contiguous 8-port renderer pools (`network.renderer_pool.base_port`), `upstream`, and `shell origin` ports from disjoint ranges below macOS ephemeral port `49152` (Python `20000+offset+w*1000`, Go `34000+offset+(proc-1)*1000`, `HAERYONG_TEST_PORT_BAND_OFFSET` strictly in `{0, 4000, 8000}`), preserving exact port continuity across restarts without modifying production `--port` validation.
- **Zero silent coverage drops**: no test is removed or narrowed until its replacement coverage is recorded and verified in `docs/testing/test-pyramid-audit.md`. Historical `docs/testing/*.md` evidence records (including `epic-harmony-verification-profile.md` vp-6) remain preserved untouched.

## Exit gate

`EPIC-016` closes only when all twelve member Tasks (`TASK-016-01` through `TASK-016-07`, `TASK-016-09` through `TASK-016-12`, and final gate `TASK-016-08`) are `done`, independent review passes, and actual Master overall acceptance is recorded over a clean final candidate that satisfies:

1. **Four-stage race-enabled canonical gate**: `make test` and `make test KEEP_GOING=1` (`prepare`, `unit`, `integration`, `e2e`) pass consecutively twice with exit `0`, zero skips, zero `-race` warnings, and zero port/renderer-pool collisions.
2. **Layer discipline & permanent 6-component guard compliance**: observed layer placement honors Master's 2026-12-08 amendment (all 6 external components — real SQLite DB, real `git`, real OS subprocesses/binaries/signals, real disk FS/`TempDir`, real TCP/UDS sockets, and real wall-clock sleeps — banned across both `unit` and `integration`; single-unit logic pushed down to `unit`; non-external `e2e` assertions pushed down to `integration`/`unit`; zero cross-layer purpose duplication; only `e2e` uses real external components); `ginkgo --dry-run` reports zero `persistence` labels; `tests/tools/checklayers` AST and `go list -test -deps` guards enforce all 6 external-component bans across both `unit` and `integration` with zero violations.
3. **Complete evidence & report parity**: `HAERYONG_TASK004_WORKLOAD_REPORT`, `HAERYONG_TASK005_WORKLOAD_REPORT`, `HAERYONG_TASK004_CROSSVOLUME_REPORT`, `HAERYONG_SC20_REPORT`, `HAERYONG_RF07_F12_REPORT`, and `HAERYONG_SC16_REPORT` are all produced and verified; every baseline row in `docs/testing/test-pyramid-audit.md` is accounted for with zero uncovered regressions.
4. **Documentation & elapsed-time honesty**: `python3 -B docs/testing/validate_docs.py` exits `0` with zero issues and updated `docs/MANIFEST.md`; observed before/after elapsed durations are recorded strictly as informational engineering metrics in `docs/testing/epic-016-test-pyramid-gate.md` per [TESTING.md](../../TESTING.md) (never as a pass/fail gate criterion).
