# Context refs evidence

**Task** TASK-014-05
**Candidate** C2 (post-review 8-item correction) on `4bab904f6b8634a73201867157b8a30308bc5b3f`
**Plan SHA-256** `51c21fe9df4f585096af192ab7e6476b2a26f62a3804dad8c583a26319b3cb93`
**Status** accepted_member_delivery (4/4 independent reviewers PASS on C2, 0 blockers; Epic integration validation and Master overall acceptance pending)

| Observable | Evidence |
| --- | --- |
| T-014-05-01, 02 | Import refs are ordered and retained across admission, same-key concurrency, restart and immutable-version dedup. The CLI gates request-file fields and frozen dispatches against `features.context_refs`. |
| T-014-05-03 | CLI fixtures exercise explicit request-file refusal and ambient handling. In-process `httptest` ingress in `cockpit_test.go` verifies audit before header rejection and the aggregate explicit count. Go persistence cases exercise retained attribution and replay. |
| T-014-05-04, 05 | Daemon entry clears ambient refs. Provider and Git environments exclude `AQUARIUM_CONTEXT`. Scoped tests exercise correlation metadata outside job scope, ETag/identity exclusion and import normalization. |
| T-014-05-06 | Two Aquarium vectors (`def1d916...`, `af0505fd...`), main and linked worktrees, symlink parent, Darwin firmlink, explicit Data-volume walk, external APFS volume path and stored case spelling compared with `/bin/realpath`. |
| T-014-05-07, 08 | Current list projections, exact-match `?context_ref=` / `--context-ref` filters (cursor-bound, post-permission/lifecycle), candidate history and publication, protected copy/backup/restore checks and populated revision 30 to 31 upgrade. |
| T-014-05-09 | [Epic gate record](epic-014-cockpit-gate.md) with CO unsandboxed real-socket, browser, Companion, Node-free common verification and Gul Gate K2 identifier readbacks. |

## Host and toolchain environment

- Host: macOS `27.0.1` (`arm64`), Go `1.27.4` (`make test-prepare` using pinned `go1.27.1`), Python `3.14.6` (`.venv`), Google Chrome `158.0.8127.107`.
- Read-only Gul interface reference: Aquarium Interface Set rev `1.4.0` at Gul commit `057ea9ca` (`HAERYONG_GUL_CONTRACT_SOURCE`).
- Node.js was absent from `PATH` during all canonical Node-free verification runs.

## Executed checks

| Check | Exit | Observation |
| --- | ---: | --- |
| Writer sandboxed focused Go `-race` suites (CLI, socket handler, import decoder, SQLite, application, AW10, T011P01, T806GEN01, backup manifest mutation, GSKILL01, T-014-02-08) | 0 | Verified bounds, capability checks, daemon env scrub, replay, cursor-bound filter, rev 30→31 upgrade, hidden-target masking, managed materialization, backup/restore and Git path parity. Writer sandbox denied `/bin/ps` for `T011SK01`; covered unsandboxed below. |
| CO unsandboxed `check_cockpit_renderer.py` (live Chrome, real UDS, local + remote HTTPS fixture shell) | 0 | Multi-page rendering, cross-origin refusal, exact return, origin ledger and principal cleanup passed with live renderer receipt. |
| CO unsandboxed `.venv/bin/python -B -m pytest --strict-config --strict-markers tests/contracts tests/e2e/test_cockpit.py` (with `HAERYONG_GUL_CONTRACT_SOURCE` at `057ea9ca` + live renderer receipt) | 0 | C1 passed 142 (132 contract and 10 real-socket E2E tests), including `test_pinned_gul_reads_live_discovery`. `test_cockpit.py` checks the advertised refs capability and native forms, exact discovery bytes, read/write and receipt parity, resync, and renderer/ingress guards. |
| CO unsandboxed `check_cockpit_screens.py` (live Chrome, real UDS, reference host transport, consumable `1.0.0`) | 0 | Mounted screens, personal writes, recovery, resync and AI-off behavior passed. |
| CO unsandboxed legacy `check_reader.py --cockpit-compatibility-only` & frozen Companion `check_reader_native.py --stages cockpit-compatibility` | 0 | Both compatibility drivers passed (`complete: true`; Companion `selfcheck_rows: 0`). |
| CO unsandboxed Node-free full `make test KEEP_GOING=1` sweep (pre-fix C1) | 1 (3 pinpoint items) | `prepare` 100% PASS; `go-unit` 31/32 PASS (`cmd/haeryong` failed Darwin external-volume `F_GETPATH_NOFIRMLINK`); `pytest-unit` 137/137 PASS; `go-integration` 10/10 suites PASS (incl. `T011SK01`, `GSKILL01`); `pytest-integration` 145/145 PASS; `go-persistence` 19/20 suites PASS (incl. 410 SQLite specs; only `tests/integration/foundation/daemon_test.go:231` decoded `POST /api/v1/imports` into `map[string]string`); `pytest-e2e` 133/134 PASS (only `test_stage_c_unattended.py` failed teardown under `-W error` because shell `HTTP_PROXY` intercepted the dead-daemon loopback probe with an unclosed `HTTPError 400`). |
| Post-fix CO unsandboxed Node-free `make test-prepare KEEP_GOING=1` | 0 | Format, docs validation, `go mod verify`, `go vet ./...`, domain dependency boundary and all 4 Darwin/Linux `CGO_ENABLED=0` builds passed. |
| Post-fix CO unsandboxed Node-free `make test-unit KEEP_GOING=1` | 0 | All 32/32 Go unit suites (including `cmd/haeryong` on `/Volumes/RootKernel` APFS temp path) and 137/137 pytest unit tests passed. |
| Post-fix CO unsandboxed `go test -race -count=1 ./tests/integration/foundation` | 0 | All 11/11 foundation persistence specs (including `TestActualProductionDaemonRecoversAcceptedClientExitAndSurvivesSIGKILL`) passed in 49.5s. |
| Post-fix CO unsandboxed `T-014-05-06` (`cmd/haeryong`) on both `/private/tmp` and external APFS volume | 0 | Passed on both root-volume and external-volume paths against `/bin/realpath`. |
| Post-fix CO unsandboxed `.venv/bin/python -B -m pytest --strict-config --strict-markers -W error tests/e2e/test_stage_c_unattended.py tests/e2e/test_cockpit.py` (proxies unset, Gul `057ea9ca` + live renderer receipt) | 0 | All 11/11 passed (1 unattended + 10 cockpit E2E) cleanly under `-W error` with zero `ResourceWarning`. |

## C1 surgical post-sweep fix and reuse justification

Two files changed between the full Node-free `make test KEEP_GOING=1` sweep and the CO post-sweep C1 verification:

1. `cmd/haeryong/context_git_darwin.go`: restricted `unix.F_GETPATH_NOFIRMLINK` to paths explicitly rooted under `/System/Volumes/Data` instead of any non-`/` mount (fixing external APFS volumes such as `/Volumes/RootKernel` to match `/bin/realpath`).
2. `tests/integration/foundation/daemon_test.go`: changed the test-only `POST /api/v1/imports` replay decoder from `map[string]string` to `struct { JobID string }` so additive `"context_refs": []` decodes cleanly.

For that C1 comparison, the SQLite, domain, storage, HTTP, machine-contract, skill and asset bytes matched the full-sweep inputs. The CO used the following evidence:
- `prepare`, `unit` (32/32 Go + 137/137 pytest), `tests/integration/foundation` (11/11 persistence), `T-014-05-06` (both volume roots), `test_stage_c_unattended.py`, and `test_cockpit.py` were re-executed in full on the exact post-fix code.
- Unchanged `go-integration` (10/10 suites), `pytest-integration` (145/145), the 19/20 unchanged `go-persistence` suites (including all 410 SQLite specs), the 133/134 unchanged `pytest-e2e` tests, and the CO Phase 1 browser/Companion compatibility checks are reused with identical code, inputs, environment and coverage preserved.

## CO C2 affected verification and reuse justification

C2 applied 8 targeted fixes from the 4-agent independent review: CLI pre-validation before pending-ID write and exit code `2` (`cmd/haeryong/generation.go`, `cmd/haeryong/questions.go`), combined socket explicit-ref count before deduplication (`internal/contextrefs/refs.go`), import 200 dedup hidden-version `context_refs` authorization guard (`internal/application/import/publication.go`, `internal/application/auth/service.go`), rev 30 historical 200/202 import receipt replay projecting `"context_refs": []` while preserving stored receipt bytes, legacy rev 30 format-1 export verification and resume compatibility (`internal/adapters/foundation/copy_records.go`, `copy_export.go`, `internal/domain/copies.go`), Darwin `/System/Volumes/Data` mount + path parity (`cmd/haeryong/context_git_darwin.go`), `question_request` schema alignment + JSON Schema `not` validation (`tests/contracts/schema.json`, `contract.py`, `manifest.json`, `tests/e2e/test_cockpit.py`), and evidence documentation precision.

All CO unsandboxed Node-free (`node` absent from `PATH`), proxy-free (`HTTP_PROXY` unset) checks on C2 exited `0`:

| C2 CO Check | Exit | Observation |
| --- | ---: | --- |
| `make test-prepare KEEP_GOING=1` | 0 | Format, docs validation, `go mod verify`, `go vet ./...`, domain dependency boundary and all 4 Darwin/Linux `CGO_ENABLED=0` cross-builds passed. |
| `make test-unit KEEP_GOING=1` | 0 | All 32/32 Go unit suites and 137/137 pytest unit tests passed. |
| `make test-int KEEP_GOING=1` | 0 | All 10/10 Go integration suites (including `T011SK01` and `GSKILL01`) and 146/146 pytest integration tests (including 133 contract tests) passed. |
| `go test -race -count=1` on affected packages (`./internal/contextrefs`, `./internal/adapters/foundation`, `./internal/adapters/http/auth`, `./internal/application/auth`, `./internal/application/questions`, `./tests/integration/foundation`) | 0 | All affected unit, integration and persistence suites (including 11/11 `tests/integration/foundation` specs) passed. |
| `go test -race -count=1 ./internal/application/import -ginkgo.focus="context\|Context\|receipt\|Receipt\|replay\|Replay\|dedup\|Dedup\|T-014-05"` (with `0700` physical `TMPDIR`) | 0 | All 43/43 focused specs passed, including new scoped dedup authorization and rev 30 historical 200/202 receipt replay persistence specs. |
| `go test -race -count=1 ./cmd/haeryong -ginkgo.label-filter='unit\|\|integration'` and `T-014-05-06` on both `/private/tmp` and `/Volumes/RootKernel` | 0 | All CLI unit, loopback integration, pre-validation exit-2 and Darwin external/Data mount parity specs passed. |
| `.venv/bin/python -B -m pytest --strict-config --strict-markers -W error tests/contracts tests/e2e/test_cockpit.py` (Gul `057ea9ca` + live renderer receipt) | 0 | All 143/143 passed (133 contract + 10 real-socket E2E tests) verifying the updated `schema.json` digest (`sha256:d1123e44...`). |

Reuse boundary: `frontend/`, `internal/webassets/`, `skills/use-haeryong/SKILL.md`, `tests/contracts/operation-manifest.json`, and SQLite schema revision 30→31 DDL remained byte-identical between C1 and C2; therefore C1's passing live Chrome `check_cockpit_renderer.py`, live Chrome `check_cockpit_screens.py`, legacy `check_reader.py`, frozen Companion `check_reader_native.py`, unaffected SQLite persistence suites (410 specs), and unaffected `pytest-e2e` tests (including proxy-free `test_stage_c_unattended.py`) remain valid with identical code, inputs and environment.

The [K2 record](epic-014-cockpit-gate.md#gul-gate-k2-producer-delivery) records
the reproduced build and interface hashes for consumable `1.0.0`. Tracked and
untracked-byte checks confirmed `frontend/` and `internal/webassets/` match the
`TASK-014-04` base (`4bab904f6b8634a73201867157b8a30308bc5b3f`).
