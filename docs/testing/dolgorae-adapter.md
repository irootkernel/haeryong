# Dolgorae owned instance and gated session adapter (TASK-012-05)

This record documents the verified external entry preflight, the direct Codex
transport decision, and the offline verification evidence for Haeryong's owned
Dolgorae instance and gated multi-provider session adapter (`internal/adapters/ai/dolgorae`).

No real-provider call was executed during TASK-012-05. Real manager and
workspace-writing sessions on live providers belong to TASK-012-06 and
TASK-012-07 under separate scoped authorization.

## Verified entry preflight (read-only)

Result: **Pass** (recorded against pinned local Dolgorae build, without global
host installation to `~/.local/bin` or `$PATH`).

- Source repository: `/Volumes/RootKernel/RootKernel/aquarium-tools/dolgorae` (read-only; zero edits)
- Pinned commit: `da6c8a62611ebc54e81fd93601f9765982258c22` (`dolgorae v0.2.0`)
- Scratch binary: `/Volumes/RootKernel/tmp/epic-012-dolgorae-da6c8a62/dolgorae`
- Binary SHA-256: `f44c0af30ad8af565f4b8c1822cdeb0abf388616f20334cc79778f372efb72f1`
- Published contract coverage: `N1`–`N17` over local UDS HTTP/1.1 JSON + SSE `/v2/*` API
  (`GET /v2/health`, `GET /v2/capabilities`, `GET/POST /v2/sessions`,
  `POST /v2/sessions/wait`, `GET/DELETE /v2/sessions/{id}`,
  `POST /v2/sessions/{id}/purge`, `GET/POST /v2/sessions/{id}/turns`,
  `GET /v2/sessions/{id}/turns/{turn_id}`,
  `GET /v2/sessions/{id}/turns/{turn_id}/result`,
  `POST /v2/sessions/{id}/turns/{turn_id}/interrupt`,
  `GET /v2/sessions/{id}/timeline`, `GET /v2/sessions/{id}/events`,
  `GET/POST /v2/sessions/{id}/mailbox`, `POST/DELETE /v2/workspaces/lease`).

### Verified drivers and `minimum_version` floors (`N15`)

| Final `provider_id` | Dolgorae `driver_id` | `minimum_version` | Notable verified properties |
| --- | --- | --- | --- |
| `codex` | `codex-app` | `0.179.0` | `workspace_file_deletion=true`; `read_scope` / non-empty `read_roots` unverified |
| `claude` | `claude-wire` | `2.1.356` | `read_roots=true`; `workspace_file_deletion=false` |
| `agy` | `agy-acp` | `1.6.2` | `workspace_file_deletion=false`; `web_search=true` unremovable; 5 unverified ACP gates (`network_access`, `write_scope`, `tool_surface`, `config_isolation` Group 1 [DF-V2-008], `caller_mcp_attach`) |

## Direct Codex transport decision

**Decision:** Retain `internal/adapters/ai/codex` (`transport_id: "codex-app-server"`)
strictly for legacy reconciliation and history compatibility on pre-existing
historical attempts.

- When `ai.dolgorae.binary_path` is configured and `ai.enabled` is `true`,
  `cmd/haeryong/daemon.go` registers `codex` (`codex-app`), `claude`
  (`claude-wire`), and `agy` (`agy-acp`) exclusively under
  `transport_id: "dolgorae"`. No new dispatch routes through direct
  `codex-app-server` once Dolgorae is configured.
- Existing `internal/adapters/ai/codex` unit and replay tests remain intact
  and green so historical attempts stay reconcilable and verifiable.

## Implemented components

- `internal/domain/dolgorae.go`: provider/driver/minimum-version constants,
  the 7 owner-approvable gate items, the 5 non-overridable gate items,
  `StandingAgyGateApprovals()`, `DolgoraeSessionAudit`, and `DolgoraeConfig`.
- `internal/domain/provider.go`: optional `Dolgorae *DolgoraeSessionAudit`
  field on `ProviderTransport` (zero SQLite schema revision bump; persisted in
  existing `provider_transport.value` JSON blob).
- `internal/adapters/sqlite/provider_transport.go`: `mergeDolgoraeAudit`
  keeps pre-turn gate verdicts, binary identities, and effective settings
  immutable while allowing monotonic post-session updates (`denial_follow_up`,
  `denial_no_output`, `native_error_code`, `exit_proof`, `purge`).
- `internal/adapters/ai/dolgorae/env.go`: `ScrubbedEnv` strips API-key,
  billing-override, and tool-server credential variables; `RedactSecrets`
  sanitizes error strings and logs.
- `internal/adapters/ai/dolgorae/supervisor.go`: owns at most one Dolgorae
  child process (`--home <profile>/dolgorae/home --socket <profile>/dolgorae/run/dolgorae.sock serve`),
  records binary path/SHA-256/version, waits for `/v2/health`, reconciles open
  sessions via `/v2/sessions` before admitting new work, and stops cleanly on
  daemon shutdown. Injectable `Launcher`, `FileSystem`, and `Clock` seams.
- `internal/adapters/ai/dolgorae/client.go`: `/v2` HTTP + SSE + mailbox client
  over injectable `http.RoundTripper` preserving Dolgorae canonical and native
  error codes (`N14`).
- `internal/adapters/ai/dolgorae/gates.go`: session-kind constraint builder
  (`required: false` and `require_mcp_attach_verification: false` only for
  approved items), pre-turn gate evaluator (hard refusal on `usage_billed`,
  unqualified `driver_binary`, non-overridable observed violations, and
  unapproved `unverified` items including `config_isolation` Group 1), and
  post-session `exit_proof` capture evaluator (requiring both leader exit and
  `pgid_empty == "empty"`).
- `internal/adapters/ai/dolgorae/adapter.go` and `registry.go`:
  `work.ProviderDriver` implementation covering Aquarium I5 caller correlation
  references (`aq:haeryong:attempt:<attempt_id>`), private per-attempt
  workspace directories, canonical sandbox strings (`read-only` /
  `workspace-write`), `result_saved` settlement (including chunked
  `GET /v2/artifacts/{artifact_id}` retrieval for `>256 KiB` outputs),
  leaving sessions open on `outcome_unknown`, status-only reconciliation
  (`GET /v2/sessions/{id}/turns` only when `outputAllowed == false`, following
  `completed_after_denial` to the subsequent turn without reading `/result` for
  turn 1), single follow-up turn after `completed_after_denial` with ack,
  bounded post-interrupt wait, confirmed/unconfirmed purge reporting, and
  registration of `codex`, `claude`, and `agy` with `transport_id: "dolgorae"`.
  Auth mode reports `"unknown"` when `/v2/capabilities` omits it, and CLI
  versions are checked against `minimum_version` using strict SemVer.
- `internal/application/configuration/dolgorae.go`, `validator.go`,
  `service.go`, and closed `ai` schemas in both
  `internal/application/configuration/schema.json` and `tests/contracts/schema.json`.
- `cmd/haeryong/daemon.go`: starts owned Dolgorae supervisor only when
  `ai.enabled == true` and `ai.dolgorae.binary_path` is set; leaves AI-OFF
  completely process-free and socket-free; keeps Reader/Notes/Settings usable
  when `binary_path` fails to start; wires `OnReconcile` for status-only
  cleanup of open sessions on restart; routes pre-existing `codex-app-server`
  attempts to legacy `internal/adapters/ai/codex` via
  `ProviderCoordinator.ReconcileDriver`.

## Verification boundaries and limits

- Go unit and integration suites (`internal/adapters/ai/dolgorae`,
  `internal/application/configuration`, `internal/adapters/sqlite`) run 100%
  in-memory with zero OS sockets, zero `os/exec`, and zero `time.Sleep`
  (Guard 2 compliant).
- Offline black-box E2E (`tests/e2e/test_dolgorae_offline.py`) spawns a local
  Python fake-dolgorae executable to verify real daemon child-process lifecycle,
  dedicated home/UDS socket, scrubbed environment, session reconciliation on
  start, and clean termination on shutdown.
- Full canonical `make test` passed (exit `0`, offline, no real Dolgorae daemon or provider calls):
  - `prepare`: `format`, `layers-dryrun`, `layers-ast` (vp-8 Guard 2), `layers-ast-tests`, `layers-deps-*`, `docs` (`validate_docs.py`), `modules`, `vet`, `dependencies`, and all 4 cross-platform builds.
  - `unit`: `go-unit` (`--race`), `pytest-unit` (`266` collected; `tests/unit/test_orchestration.py` E2E count pins updated `38 -> 39` total / `31 -> 32` `e2e-system`).
  - `int`: `go-integration` (`--race`, including `tests/integration/manager/dolgorae_coordinator_integration_test.go` against strict in-memory Dolgorae fake + real SQLite + `work.ProviderCoordinator`), `pytest` contracts (`137` collected).
  - `e2e-system`: `32/32` passed, including `tests/e2e/test_dolgorae_offline.py`.
  - `e2e-ui`: `4/4` passed.
- Static review remediation closed: `herdr-review` (`claude --model opus --effort high`) R1 (`F1`–`F16`) and R2 (`N1`–`N7` resolved before `make test`) plus `TE` R1 and R2 (`pass`, `8/8` criteria met).
- Live Dolgorae daemon startup and real provider sessions (`codex`, `claude`,
  `agy`) are excluded from TASK-012-05 and belong to TASK-012-06 / TASK-012-07.
