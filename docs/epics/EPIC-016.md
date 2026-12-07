---
id: "EPIC-016"
type: "epic"
title: "Test pyramid restructuring, deduplication, and race-safe verification gate"
status: "in_progress"
depends_on: ["EPIC-014"]
completion_requires: ["TASK-016-01","TASK-016-02","TASK-016-03","TASK-016-04","TASK-016-05","TASK-016-06","TASK-016-07","TASK-016-08"]
---

# EPIC-016: Test pyramid restructuring, deduplication, and race-safe verification gate

## Goal

Restructure Haeryong's headless test suite from an inverted, serial `persistence`-heavy layout into a disciplined, race-enabled three-layer test architecture enforcing **lowest-sufficient-layer placement** (`unit` first when provable without real DB/filesystem/network/process boundaries, `integration` when adapter/wire/SQLite/filesystem/concurrency/crash contracts require it, and `e2e` only for user happy paths and black-box-only invariants, preserving dedicated `integration`-specific and `e2e`-specific verification tests per Master's 2026-12-07 clarification — raw spec-count `unit > integration > e2e` is not required) without losing behavioral coverage or runtime safety invariants. Remove redundant cross-layer test duplication, retire the separate `persistence` stage by folding genuine SQLite/filesystem adapter contracts into `integration` under permanent structural guards, preserve `-race` across every Go layer and the E2E binary, and introduce bounded parallel execution with deterministic port isolation so future Epics (`EPIC-012`, `EPIC-015`) verify cleanly and fast.

This is an adopted refactoring plan, not a delivered change. All member assertions remain unexecuted (`[ ]`). Registration changes no product runtime behavior, schema, API route, CLI contract, test runner or `TESTING.md` gate until the implementing Tasks deliver. AI remains off by default.

## Detailed SOT

[Test-pyramid execution dossier](../todo/TODO-EPIC-016-test-pyramid.md) links the canonical owners, six-round independent plan-review resolutions, cross-task safety boundaries, and open implementation choices for this Epic.

## Entry gate and execution order

Complete and review [EPIC-014](EPIC-014.md) (after [EPIC-013](EPIC-013.md) and completed [EPIC-010](EPIC-010.md)), including its accepted exit gate, before implementation. Recheck the committed `EPIC-014` baseline (`93391df` / closeout `1f612e7`) at execution entry. Apply the [execution protocol](../execution-protocol.md) and the [2026-12-05 owner amendment](../decisions.md#owner-amendment-2026-12-05-test-pyramid-restructuring-deduplication-and-race-safe-verification-gate).

This Epic runs after `EPIC-014` and before [EPIC-012](EPIC-012.md) and [EPIC-015](EPIC-015.md) (`EPIC-014 -> EPIC-016 -> EPIC-012 -> EPIC-015`) so subsequent Epics execute against the restructured 4-stage gate (`prepare`, `unit`, `integration`, `e2e`). All eight Tasks are strictly offline, require no live AI provider, Dolgorae, Gul or physical device, and preserve green `make test` and `python3 -B docs/testing/validate_docs.py` at every Task boundary.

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
| 8 | [TASK-016-08](../tasks/EPIC-016/TASK-016-08.md) | Verify full 4-stage race-enabled gate (2× parallel stability), recalibrate final `3×` budgets, sync docs, and close `EPIC-016` | TASK-016-07 |

## Target test architecture

### Layer pyramid and `-race` invariant

- **`unit` (Go `--race --procs=N` + Python `tests/unit`)**: primary layer for all logic provable without real DB/filesystem/network/process boundaries. Pure domain logic, codecs, schedulers, policy evaluators, and `internal/application/*` business rules/state machines/concurrency driven by composable `sync.Mutex`-protected Fake ports (`internal/application/storage/storagetest`). Zero real SQLite or filesystem store fixtures.
- **`integration` (Go `--race --procs=N` + Python `tests/contracts` & `docs/testing/test_validate_docs.py`)**: dedicated layer for adapter/wire/protocol boundaries (`internal/adapters/http/*`, `cmd/haeryong` loopback CLI, `internal/adapters/ai/codex`, `internal/adapters/gitreader`), machine schema/contract checks, and genuine SQLite/filesystem/crash-recovery contracts restricted strictly to allowlisted directories (`internal/adapters/sqlite`, `internal/adapters/foundation`, `tests/integration/...`, and genuine spawned-binary/daemon-lock files in `cmd/haeryong`).
- **`e2e` (Python `pytest-e2e` with `-p xdist -n N --dist worksteal`, `-race` compiled `cmd/haeryong` binary)**: lean top layer (`~28–35` focused scenarios) dedicated to end-to-end user happy paths and black-box-only invariants unprovable in `unit`/`integration` (`SIGKILL` crash recovery, representative fault-proxy lost-acknowledgement resume, two parallel canonical F12 transfer/export/interruption scenarios, UDS socket peer ceiling and external renderer isolation, ambient environment scrubbing).

### Permanent three-tier structural guard (`TASK-016-06`)

Retiring the separate `persistence` stage must never allow the inverted pyramid to return. Alongside the existing legacy `func Test` ban and the exact `cmd/haeryong/controlled_ui_launcher_test.go` exception (`tests/run_checks.py:499-511`), `prepare` adds three permanent guards:

1. **Exhaustive Ginkgo label check (`go tool ginkgo --dry-run --json-report`)**: run serially across all test-bearing packages from `go list ./...`; every spec's combined leaf + container labels must be strictly `unit`, `integration`, or an approved manual label (`manual_references`, `manual_sc19`), with zero lingering `persistence` labels.
2. **File-level `unit` DB isolation (`go/parser` AST)**:
   - No `Label("unit")`-bearing `*_test.go` file may directly import `modernc.org/sqlite`, `internal/adapters/sqlite`, or `internal/adapters/foundation`, or call `sqlite.New(` / `foundation.New(`.
   - Within allowlist packages (`cmd/haeryong`, `internal/adapters/sqlite`, `internal/adapters/foundation`, `internal/adapters/localcontrol`), `Label("unit")` files may not reference package-level symbols declared in same-package `*_test.go` helper files that import `sqlite`/`foundation` (production files such as `main.go` are excluded from the helper-symbol set to avoid false positives on `parse()`).
   - Within allowlist packages, `Label("unit")` files may not call DB-opening production entrypoints (`cmd/haeryong`: `run`, `execute`, `service.OpenWriter`; `package sqlite`/`package foundation`: unqualified `Open`, `New`, `Initialize`) or real-binary subprocess helpers (`cmd/haeryong`: `cli`, `initProfile`, `testBinary`), except for the closed four-spec pre-DB allowlist verified in `docs/testing/test-pyramid-audit.md` (`cmd/haeryong/context_refs_test.go:59`, `:118`, `:151`, and split `cmd/haeryong/doctor_unit_test.go` [currently `doctor_test.go:110`]).
3. **Package-level upper-layer DB ban (`go list -test -deps`)**: `internal/application/...` and `internal/adapters/http/...` (excluding `internal/adapters/http/auth/browser/cmd/fixture`) must have zero `modernc.org/sqlite`, `internal/adapters/sqlite`, or `internal/adapters/foundation` in their test dependency graph, kept strictly separate from `prepare`'s production `net/http`/`database/sql` dependency boundary (`tests/run_checks.py:476-479`).

### Fake store, parallelism, F12, and wall-clock boundaries

- **No monolithic 187-method fake database**: `internal/application/storage/storagetest` uses the proven interface-embedding + `sync.Mutex` pattern from `internal/adapters/http/scans/handler_test.go` and `internal/application/scan/scheduler_test.go`. Genuine multi-table FK, FTS5, `object_pins`/GC, migration, WAL, and crash-recovery semantics stay on real SQLite in `internal/adapters/sqlite` or `tests/integration/<domain>`.
- **No SQLite template DB cloning**: every real SQLite test initializes through production paths so `library_id`/`profile_id`/`owner_id`/`auth_epoch` uniqueness and cross-profile guards remain uncompromised.
- **Byte-identical `nomination.go` optimization**: `ProjectNominationBatchCards` retains exact output bytes and `CardPayloadDigest` via per-card encoding caches and additive envelope math, verified against a test-local reference copy of the original algorithm.
- **Disjoint per-worker port and renderer-pool bands**: workers (`w < 4`, `GinkgoParallelProcess() <= 4`) allocate daemon ports, contiguous 8-port renderer pools (`network.renderer_pool.base_port`), `upstream`, and `shell origin` ports from disjoint ranges below macOS ephemeral port `49152` (Python `20000+offset+w*1000`, Go `34000+offset+(proc-1)*1000`, `HAERYONG_TEST_PORT_BAND_OFFSET` strictly in `{0, 4000, 8000}`), preserving exact port continuity across restarts without modifying production `--port` validation.
- **Zero silent coverage drops**: no test is removed or narrowed until its replacement coverage is recorded and verified in `docs/testing/test-pyramid-audit.md`. Historical `docs/testing/*.md` evidence records (including `epic-harmony-verification-profile.md` vp-6) remain preserved untouched.

## Exit gate

`EPIC-016` closes only when all eight member Tasks (`TASK-016-01` through `TASK-016-08`) are `done`, independent review passes, and actual Master overall acceptance is recorded over a clean final candidate that satisfies:

1. **Four-stage race-enabled canonical gate**: `make test` and `make test KEEP_GOING=1` (`prepare`, `unit`, `integration`, `e2e`) pass consecutively twice with exit `0`, zero skips, zero `-race` warnings, and zero port/renderer-pool collisions.
2. **Layer discipline & three-tier guard compliance**: observed layer placement honors Master's 2026-12-07 lowest-sufficient-layer rule (every invariant covered at `unit` when provable without real DB/filesystem/network/process boundaries, at `integration` for genuine adapter/wire/DB/filesystem/crash contracts, and at `e2e` strictly for lean happy paths and black-box-only invariants, with raw spec-count `unit > integration > e2e` not required); `ginkgo --dry-run` reports zero `persistence` labels; file-level AST guard reports zero unexempted DB/subprocess violations; `go list -test -deps` reports zero SQLite/foundation dependencies in `internal/application/...` and `internal/adapters/http/...`.
3. **Complete evidence & report parity**: `HAERYONG_TASK004_WORKLOAD_REPORT`, `HAERYONG_TASK005_WORKLOAD_REPORT`, `HAERYONG_TASK004_CROSSVOLUME_REPORT`, `HAERYONG_SC20_REPORT`, `HAERYONG_RF07_F12_REPORT`, and `HAERYONG_SC16_REPORT` are all produced and verified; every baseline row in `docs/testing/test-pyramid-audit.md` is accounted for with zero uncovered regressions.
4. **Documentation & elapsed-time honesty**: `python3 -B docs/testing/validate_docs.py` exits `0` with zero issues and updated `docs/MANIFEST.md`; observed before/after elapsed durations are recorded strictly as informational engineering metrics in `docs/testing/epic-016-test-pyramid-gate.md` per [TESTING.md](../../TESTING.md) (never as a pass/fail gate criterion).
