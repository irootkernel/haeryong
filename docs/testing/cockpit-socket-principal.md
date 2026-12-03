# Cockpit socket and principal candidate evidence

[TASK-014-02](../tasks/EPIC-014/TASK-014-02.md) is complete under delegated member acceptance. The candidate
builds on Haeryong `74918007261869b7d07c3f8d1a468ba096298783` with the approved
R3 amendments. The socket serves the existing product stack through a verified
same-UID listener. The checked-in schema, operation manifest, response
sensitivity contract and Python contract verifier retain their original bytes.

## Acceptance coverage

| Assertion | Candidate check and boundary |
| --- | --- |
| T-014-02-01 | `tests/e2e/test_cockpit.py` compares a socket and owner TCP read, exact precondition write outcome, receipt and resumed SSE. |
| T-014-02-02 | Cockpit listener specs cover byte limits, permissions and symlinks, two peer denial branches, exclusive lock collision, live inode refusal, stale recovery and replacement inode preservation. The local-control spec covers TCP-only recovery and binding cleanup. |
| T-014-02-03 | Ingress and E2E specs cover the manifest ceiling, local control, pairing, workflow grant, host-local copies and service stop. Both device-specific `/api/v1/session` methods return `403 FORBIDDEN`. TCP Aquarium headers grant no authority. |
| T-014-02-04 | E2E checks bidirectional query-bearing context replay and changed-query conflict. Application auth unit specs cover accepted/reconciling non-routed receipts and the writer/filter ceiling. |
| T-014-02-05 | Real socket E2E checks both raw pins, the describe fields, error table and AI OFF responses with a no-exec canary. An opt-in Go overlay uses the pinned Gul parsers with responses collected from the actual socket. |
| T-014-02-06 | Adapter unit specs check bounded advisory values, request correlation and insertion failure before dispatch. SQLite specs cover persistence, no event disclosure, due work, eligibility and bounded deletion. |
| T-014-02-07 | E2E checks the passive header pair, idle-window preservation, saved/expired context bindings, inline receipt replay, protected-restore delivery expiry and old-epoch SSE resync. The renderer scenario uses a path-only test build with disposable app state. |
| T-014-02-08 | Affected Go package layers include Browser Connect, device/CLI, migration and protected restore checks. A populated live revision 29 profile fixture covers rollback, snapshot and retry. Backup/restore reads the protected audit row; scoped export supplies a separate negative check. |

Direct, controlled and restarted daemon fixtures enforce the physical socket
path limit. Long Python `--basetemp` and Go `TMPDIR` paths retain their normal
report and artifact locations. Socket-bearing profiles use a short, private
temporary directory when needed, preserving the same path across restart.

## Execution record

### Writer sandbox checks (C1, 2026-12-03)

- `make test-prepare KEEP_GOING=1` passed in the Writer sandbox with Go
  1.27.1 (dependency direction, vet, formatting, selected contract pins and
  Darwin/Linux ARM64/AMD64 builds).
- Non-socket Ginkgo unit selection passed 217 specs with `--race`; CLI RF08
  hit sandbox TCP bind refusal (`operation not permitted`) and was deferred
  to the unsandboxed Coordinator run.
- Pure Python contract tests (131) and `validate_docs.py` passed; direct byte
  comparison against `74918007` confirmed all four frozen contract files
  (`schema.json`, `operation-manifest.json`, `response-sensitivity.json`,
  `test_cockpit_contract.py`) unchanged.

### Coordinator unsandboxed verification (C1 -> C2 correction, 2026-12-03)

Executed on Darwin ARM64 with Go 1.27.1, Python 3.14.6 and a physical `0700`
`TMPDIR` (required by `GGR05`/`GGR07` physical-skill-directory checks; an
initial `localcontrol` run with macOS's symlinked default `/var/folders`
`TMPDIR` failed those two specs and passed `22/22` once run with a physical
`TMPDIR`):

- **C1 affected Go `--race` (`unit || integration || persistence`, 16 packages)**:
  `cockpit` 4/4, `application/auth` 18/18, `http/auth` 67/67, `http/v1` 82/82,
  `http/configuration` 17/17, `http/imports` 54/54, `http/scans` 23/23,
  `http/source` 50/50, `localcontrol` 22/22, `foundation` 61/61, `render`
  12/12, `retention` 4/4, `service` 7/7, `cmd/haeryong` 104/104 (including
  RF08), and `tests/integration/foundation` 11/11 all passed. `sqlite` passed
  408/410 on initial C1 with two test-only `PriorRows` snapshot helper failures
  (`RF06` and `SC10` missing `cockpit_request_audit`); updating those two test
  helpers passed `RF06|SC10` 10/10 under `--race`.
- **C1 focused pytest + pinned Gul probe**: `tests/contracts` (131),
  `tests/e2e/test_cockpit.py` (5), and `tests/e2e/test_headless.py` (48) with
  `HAERYONG_GUL_CONTRACT_SOURCE` pinned to Gul `057ea9ca09c8bb7669deb51ec293d7725afe6006`
  passed `184/184`.
- **C2 affected correction (`t02-corr-01`)**: Fixed four code findings from
  independent C1 review: (1) `SearchAuthorityStamp` in
  `internal/adapters/sqlite/search_snapshot.go` constructs cockpit owner stamps
  without querying `device_sessions` (fixing UDS `GET /api/v1/search` 404, with
  UDS/TCP parity E2E coverage); (2) `contextRefPattern` in
  `internal/adapters/http/auth/client_context.go` permits hyphenated `<kind>`
  segments (`[a-z][a-z0-9-]{0,31}`) per Gul I5 §7.1; (3)
  `DisableGeneralOptionsHandler: true` on `internal/adapters/cockpit/endpoint.go`
  routes `OPTIONS *` through Host/ceiling/audit refusal; (4)
  `internal/adapters/http/auth/cockpit.go` enforces non-routed ceiling `403`
  before passive-read class validation and matches routes via `EscapedPath()`.
- **C2 Coordinator unsandboxed verification (exit 0 across all checks)**:
  - Affected Go `--race` (`unit || integration || persistence`): `cockpit` 4/4,
    `http/auth` 68/68, `application/auth` 18/18 passed.
  - Focused `sqlite` `--race` (`--focus="RF06|SC10|T-014-02|cockpit|SearchAuthorityStamp|search"`):
    48/48 passed (preserving the remaining unchanged C1 Go receipts).
  - Focused pytest with `HAERYONG_GUL_CONTRACT_SOURCE` pinned to Gul
    `057ea9ca09c8bb7669deb51ec293d7725afe6006`: `tests/contracts` (131) +
    `tests/e2e/test_cockpit.py` (5, including UDS search parity and `OPTIONS *`)
    + `tests/e2e/test_copies.py` (5) + `tests/e2e/test_ai_off_viewer.py` (4)
    passed `145/145`.
  - `make test-prepare KEEP_GOING=1` (formatting, docs, modules, vet,
    dependency boundaries, Darwin/Linux ARM64/AMD64 cross-builds),
    `python3 -B docs/testing/validate_docs.py` (`issues: []`), `git diff --check`,
    and byte-identity of all four frozen contract files passed.

### Qualification limits

- **Platform scope**: Live Unix socket and kernel peer UID verification ran on
  Darwin ARM64 (`LOCAL_PEERCRED`). Linux `SO_PEERCRED` (`peer_linux.go`) is
  verified by source inspection and `haeryong-linux-{arm64,amd64}` cross-build
  compilation only; no Linux runtime host was executed in this offline Darwin
  session.
- **Aggregate gate scope**: Full canonical `make test KEEP_GOING=1` is not run
  on `TASK-014-02` under the approved Execution Envelope and remains owned by
  `TASK-014-05`.
- **Behavioral notes**: Audit rows accumulate under `diagnostic_data` retention
  (bounded batch deletion when retention is enabled). TCP SSE requests with
  both epoch mismatch and future cursor report `epoch_changed` first. `Runner.Run`
  refuses symlinked selected profile paths.

### Delegated acceptance

Independent affected assessments from the Task Evaluator, Reviewer TO #1,
Reviewer TO #2 and continuous Epic Evaluator unanimously passed on frozen
`t02-c2`, with Coordinator product review confirming all eight assertions
(`T-014-02-01` through `T-014-02-08`), zero modifications to the four frozen
`TASK-014-01` contract files, and explicit Darwin/Linux and aggregate-gate
qualification limits. The factual closeout record overlay edits only
documentation status/evidence records while keeping all Go, Python and schema
bytes identical to verified `t02-c2`. `TASK-014-02` is `done` under delegated
member acceptance; renderer shell-origin registry, client transport and
correlation `context_refs` remain with `TASK-014-03` through `TASK-014-05`.
