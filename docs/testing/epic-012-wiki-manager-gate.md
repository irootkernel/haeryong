# EPIC-012 wiki-manager through Dolgorae exit gate

**Epic:** `EPIC-012`
**Profile:** [`vp-8`](epic-019-verification-profile.md)
**Decision:** `pending_master_acceptance` (member Tasks `TASK-012-01`..`06` done; `TASK-012-07` live observations, independent quality grading, fault/recovery checks, and canonical pipelines recorded below; Whole-Epic Validation v3 and explicit Master overall acceptance follow)
**Base commit:** `3a70651553958a2f15459647577c094672058c47` (`2026-12-24` owner amendment)
**Live-tested Haeryong commit:** `cce258688b8ff9aa773e3aa0bcd33caeea79eccf` (built binary SHA-256 `d8aa8f5826a262c2ed5967c93cfe47acb9b66b24996a4a8c556c3e94a69f19ea`)
**Pinned Dolgorae build:** `/Volumes/RootKernel/tmp/epic-012-dolgorae-da6c8a62/dolgorae` (`dolgorae v0.2.0`, commit `da6c8a62611ebc54e81fd93601f9765982258c22`, SHA-256 `f44c0af30ad8af565f4b8c1822cdeb0abf388616f20334cc79778f372efb72f1`; sibling repository unmodified, zero global installation)
**Environment:** macOS ARM64 (`darwin/arm64`), Go `1.27.1` (`go.mod` pinned), Python `3.14.6` (`.venv`), headless Chrome via `playwright-cli`, private physical evidence directory `/Volumes/RootKernel/tmp/epic-012-live-evidence` (`0700`; no secrets, raw prompts, or hidden model reasoning committed)
**Default AI posture:** `ai.enabled: false` preserved throughout (`config-default.json` and `defaults.json` unchanged)

## Member tasks and commits

| Order | Task | Commit | Evidence / Summary |
| --- | --- | --- | --- |
| 1 | `TASK-012-01` | `4ef5f2572761737b2ccfa58eab3f43eb40b5d6ce` | [provider-registry.md](provider-registry.md) — Provider-neutral registry, rev-32 `provider_attempts.provider_id`, final-provider disclosure, status list |
| 2 | `TASK-012-02` | `9c214baeb5eac5d15d9b4d867569c4b6058331dc` | [manager-tools.md](manager-tools.md) — Zero-dependency stdio MCP server, cross-project non-Trash reads, proposal intake, draft builder, rev-33 tool-call audit |
| 3 | `TASK-012-03` | `df9485f2f0e278d3563d5c2a6505a454574ad0e1` | [personas-and-notes.md](personas-and-notes.md) — Revisioned owner personas, embedded fixed role contracts, rev-34 scoped `manager_notes`, HTTP/CLI/manifest routes under AI-OFF |
| 4 | `TASK-012-04` | `15ebde1ed6f06fded8a7638b6737b26b34b1e6ef` | [manager-runs-and-proposals.md](manager-runs-and-proposals.md) — Manual/scheduled manager runs, rev-35 `lifecycle_proposal` findings, policy categories (`propose` default, no auto-publish/auto-Trash), deferred settlement hard guards |
| 5 | `TASK-012-05` | `3d8fa420b78057c8756ee08c70c7a77a1513a9ef` | [dolgorae-adapter.md](dolgorae-adapter.md) — Owned Dolgorae supervisor, scrubbed env, `/v2` gated adapter, `minimum_version` floors, 2026-12-24 standing Agy approvals, non-overridable `auth_mode`/`qualified`/`exit_proof`, `Pass` entry preflight |
| 6 | `TASK-012-06` | `cce258688b8ff9aa773e3aa0bcd33caeea79eccf` | [session-flows.md](session-flows.md) — Async `ManagerRunner`, loopback MCP daemon relay (`/local/v1/manager/mcp-tool`), mailbox notes, judgment/workspace-writing flows, web-search toggle, HTTP/CLI/manifest (`223` routes) |
| 7 | `TASK-012-07` | `1e8b4ec5861e83c065087d341e8e02acebaf8b59` | Real 3-provider live observations, independent quality grading, fault/recovery composition (incl. pending-proposal protected restore), `ExecuteManagerAttempt` fix & real-SQLite test, canonical doc sync, `make test` + `make test-deploy` |

## Real three-provider observations (`T-012-07-01`)

Executed under Master's explicit `2026-12-24` scoped authorization over a two-project HTML/JS corpus (`aquarium-alpha`: `retry-policy` authoritative + `legacy-retry-guide` superseded; `aquarium-beta`: `review-workflow` with planted factual contradiction and cross-project link opportunity) through the pinned scratch `dolgorae v0.2.0` binary. Quality criteria (`QC-01`..`QC-05`) were predeclared in `/Volumes/RootKernel/tmp/epic-012-live-evidence/predeclared-criteria.json` before starting any live session.

| Cohort | Provider / CLI (min floor) | Observed CLI SHA-256 | Outcome | Gates & Evidence | Exit Proof & Purge | Mailbox & Findings |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | `codex` / `codex-cli 0.180.0` (`>= 0.179.0`) | *(not reported on refusal)* | **`refused`** (`4.04s`, 0 turns, 0 tool calls — NOT counted as `pass`) | Refused before turn 1 (`native_error_code: "DRIVER_UNSUPPORTED"`, `driver_binary.qualified: false`, fallback `version: "0.179.0"`; no `effective_settings` persisted) | `n/a` (no session started) | `0` delivered, `0` notes, `0` proposals |
| 2 | `claude` / `2.1.358 (Claude Code)` (`>= 2.1.356`) | `3d2258f595959d3fc8034b80c91dde095774637dbaddc791b21f5013c35e1763` | **`pass`** (`48.25s`, `completed`) | All 9 mandatory gates `satisfied` (`auth_mode: subscription`, `network_access: false`, `web_search_present: false`, `write_scope: none`, `tool_surface: removed`, `config_isolation: isolated`, `caller_mcp_attach: 14 tools`, `read_scope: workspace_only`, `qualified: true`) | `leader_exit_kind: "code"`, `pgid_empty: "empty"`, `workspace_capture_allowed: true`, `cleanup_state: "drained"`, `purge.confirmed: true` | `0` delivered, `1` note collected (`9b987ef3`), **3/3 planted proposals** (`lifecycle_proposal`, `new_version_proposal`, `related_explanation`) |
| 3 | `agy` / `1.6.3` (`>= 1.6.2`, `gemini-4-neon-high`) | `04122726aecd3b9da4511a490d336ef3357a3771a228763305dc5b279cf9d28e` | **`pass`** (`~199.3s`, `drained`; polled past `180.84s` window) | `auth_mode: subscription` & `qualified: true` `satisfied`; all 7 standing-approved items (`network_access`, `write_scope`, `tool_surface`, `config_isolation` Group 1, `caller_mcp_attach`, `read_scope`, `web_search_present: true`) recorded `approved_unverified` | `leader_exit_kind: "signal"`, `pgid_empty: "empty"`, `workspace_capture_allowed: true`, `cleanup_state: "drained"`, `purge.confirmed: true` | **`1` delivered (Claude's handoff note `msg-01a2a65b-...`)**, `1` note collected (`fa5c86ee`), **31 MCP read calls**; verified all 3 findings after receiving Claude's note (no duplicate pending proposals) |
| 4 | `codex` / `codex-cli 0.180.0` (`>= 0.179.0`, `gpt-6.3-astra`, temp `codex.read_scope` approval in private profile only) | `80203a1d83c9e8ec14ae4089f33adc3cd0d9df1007498cb129f14b2fe811316c` | **`pass`** (`70.36s`, `completed`) | 8 gates `satisfied` (`auth_mode: subscription`, `network_access: false`, `web_search_present: false`, `write_scope: none`, `tool_surface: contained`, `config_isolation: isolated`, `caller_mcp_attach: 14 tools`, `qualified: true`) + `read_scope: approved_unverified` | `leader_exit_kind: "code"`, `pgid_empty: "empty"`, `workspace_capture_allowed: true`, `cleanup_state: "drained"`, `purge.confirmed: true` | **`2` delivered (Claude + Agy notes)**, `0` notes collected, **31 MCP read calls**, **3/3 planted proposals** |

## Independent quality grading (`T-012-07-02`)

Graded read-only by a fresh `research` subagent (`79c41e07-cf8e-4b2d-b9cb-dac536bf8e0f`) comparing `/Volumes/RootKernel/tmp/epic-012-live-evidence/live-db-summary.json` directly against `predeclared-criteria.json` (saved in `quality-grade.json`):

- **`overall`:** `partial` (strictly because Cohort 1 default `codex` was `refused` and is never counted as `pass`).
- **`claude-live`:** `pass` (`QC-01`..`QC-05` all `pass`; only cohort with zero prior mailbox context — discovered all 3 planted proposals cold, all valid, `approval_required: 1`, `status: "proposed"`, zero destructive action on authoritative `retry-policy`).
- **`agy-live`:** `pass` (`QC-01`..`QC-05` all `pass`; cross-provider mailbox handoff verified — read Claude's handoff note containing all 3 finding IDs/summaries, then re-read the corpus via 31 MCP calls and avoided duplicate proposal rows while confirming all 3 exact IDs in `manager_notes`; not a cold independent discovery).
- **`codex-with-temp-read-scope-approval`:** `pass` (`QC-01`..`QC-05` all `pass`; received both Claude and Agy's mailbox notes before producing 3/3 valid proposals, `status: "proposed"`, zero destructive action on `retry-policy`; not a cold independent discovery, and duplicated Claude's 3 pending proposals because no MCP read tool lists pending proposals yet).
- **`codex-default-refusal`:** `refused` (`QC-01`/`QC-05` `partial`, `QC-02`/`QC-03` `not_applicable_refused`, `QC-04` `pass`).

### Observed caveats and post-live fix

1. **`ExecuteManagerAttempt` attempt-state persistence (`fixed` in `TASK-012-07`, offline-verified):** During the live run on `cce2586`, `cmd/haeryong/daemon.go` passed `ack=nil` to `drv.Execute`, leaving all 4 live `provider_attempts` rows in `state = "prepared"` even after `provider_transport.dolgorae` recorded confirmed `exit_proof` and `purge`. `TASK-012-07` extracted `appmanager.ExecuteManagerAttempt` (`internal/application/manager/executor.go`) to run durable writes under `context.WithoutCancel(eCtx)`, persist `out.Body` via `bytes.Put` + `SaveProviderResult` **before** calling `AfterSave`, settle pre-turn-1 `prepared` refusals (including when `out.SessionID` is already set) without swallowing `domain.ErrTransition`, and record `RecordProviderTransport`. Verified with 4 real-SQLite integration specs in `tests/integration/manager/manager_executor_integration_test.go` (`go test -race`: 4/4 passed, including duplicate-guard retry unblock after completion and refusal). Paid live sessions ran on `cce2586` prior to this fix and were not re-run.
2. **macOS 104-byte Unix socket limit:** Deep profile roots exceeded macOS `sun_path` (`111B` -> `invalid argument`); shortened profile root (`/Volumes/RootKernel/tmp/hl`) succeeded cleanly. Recorded in [known-limitations.md](../operations/known-limitations.md).
3. **Default Codex refusal detail:** Refusal occurred before turn 1 with `DRIVER_UNSUPPORTED` and fallback version `0.179.0` rather than a specific `read_scope` diagnostic.
4. **MCP `search` & proposal schema observations:** Both Claude and Agy noted MCP `search` returned `0` items for terms present in the corpus while direct reads worked; no MCP tool lists pending/rejected proposals yet; proposal `evidence` accepts `{version_id, page_path}` and rejected extra `line`/`excerpt` fields.
5. **Agy/Codex driver-reported metadata:** Agy reported `mcp_servers[0].tool_count: 0` (`unverified`) despite 31 successful MCP calls and exited with `leader_exit_kind: "signal"`. Codex `config_isolation_group_2` reported `isolated: false` (`~/.codex/AGENTS.md` and user skills list, record-only) and `remaining_native_tools: ["apply_patch", "functions.exec"]` (provider-denied).
6. **Manager job summary counters:** Primary library `job_state.result` counters showed `findings.total: 0` because persisted findings attached to separate job IDs created by proposal intake.

## Fault and recovery results (`T-012-07-03`)

Recorded in `/Volumes/RootKernel/tmp/epic-012-live-evidence/faults.json`:

| Fault scenario | Result | Observed facts |
| --- | --- | --- |
| Cancel admitted manager job | **`pass`** (no in-flight turn) | `cancel_requested: true`, terminal state `cancelled` (ran with `0` active `provider_attempts` rows) |
| `SIGKILL` Haeryong daemon | **`pass`** (no in-flight turn) | Orphan Dolgorae child (`67752`) survived `SIGKILL`; daemon restart terminated orphan (`orphan_alive_after_restart: false`) and started fresh Dolgorae (`68150`); ran with `0` active `provider_attempts` rows |
| `SIGKILL` Dolgorae child | **`pass`** (no in-flight turn) | Child (`68150`) terminated; Haeryong HTTP (`GET /api/v1/manager/notes`) remained responsive; restart recovered fresh Dolgorae (`68534`); ran with `0` active `provider_attempts` rows |
| Protected backup & offline restore (note-only fixture) | **`pass`** | Coherent backup created and verified with active doc + `manager_notes` row (`note-fault-restore-1`), note soft-deleted post-backup (`404`), protected restore applied -> exact note body (`deleted_at: null`) and active doc version restored intact |
| Protected backup & offline restore with pending proposals | **`pass`** | Rebuilt `haeryong` binary SHA-256 `17aff25794dad94801358d9ee9af4509b8dbb37be987e41350b413f9715d08e7` (`ExecuteManagerAttempt` fix tree): `6` real pending `findings` (`status='proposed'`, `approval_required=1`) + `2` real `manager_notes` copied from the live evidence DB into a fresh disposable profile (remapping `finding.job_id` to `job-restore-check`, `finding.project_id`, and note `scope_targets_json` with `PRAGMA foreign_keys=OFF` during fixture insert); real CLI `backup create` -> `backup verify` (`valid: true`) -> deleted 1 pending finding + soft-deleted 1 note -> `restore plan` -> `restore apply --confirm` restored all `6` findings and `2` notes verbatim |

*(Scope limit: the initial `cancel_manager_job`, `kill_haeryong_daemon`, and `kill_dolgorae_child` fault drills ran with `0` active `provider_attempts` rows, so mid-turn live provider interruption was not triggered against a paid session. Cancelled/unknown-outcome persistence, active cancellation forwarding to `drv.Cancel`, manager job own-attempt `Unknown` accounting, and `interrupted` restart recovery (`B1`/`B2` Whole-Epic Validation remediation) are verified offline by `7` real-SQLite specs in `tests/integration/manager/manager_executor_integration_test.go`; `internal/adapters/ai/dolgorae` and `internal/application/work` cover transport-level uncertain outcomes.)*

## Whole-Epic Validation v3 remediation (`B1`/`B2`)

Following `herdr-rev-epic-012` Whole-Epic Validation v3 findings on `3a706515..1e8b4ec5`:

- **`B1` (active cancel & own-attempt `Unknown` accounting):** `ExecuteManagerAttempt` (`internal/application/manager/executor.go`) forwards cancellation after dispatch to `drv.Cancel` with a bounded `2s` per-call deadline and `200ms` `ErrReconciliation` grace retry, and polls `store.Job` for `CancelRequested` (matching `ProviderCoordinator`). `internal/adapters/sqlite/jobs.go` includes the manager `scan` job's own `provider_attempts`/`provider_orphans`/`provider_reconcile_intents` in `ProviderAttempts` and keeps a running manager scan in `cancelling` on `CancelJob` so `WorkJobs` continues dispatching cancellation to `Worker.Process`. `ManagerRunner.Run` (`internal/application/manager/runner.go`) settles `CancelRequested` under `context.WithoutCancel` via `ConfirmStop(job.ID, cur.AttemptGeneration)` (pausing with `outcome_unknown` when `Unknown > 0`, cancelling only when `Unknown == 0`) and pauses non-cancelled `outcome_unknown` runs. `scan.Worker.Process` forwards cancellation to active manager goroutines before its `paused` guard, settles pre-dispatch `prepared` attempts on cancel, and `PollScanDeadlines` cancels active manager jobs on `max_run_seconds` budget exhaustion.
- **`B2` (daemon restart `interrupted` recovery):** `scan.Worker.Process` pauses `interrupted` manager jobs with `Unknown > 0` or settled `result_saved`/`result_unavailable` attempts (`outcome_unknown`, preventing self-blocking `guardProviderDuplicate` loops or duplicate paid runs), settles crashed pre-dispatch `prepared` attempts to `failed/provider_unavailable`, and reconciles cleanly back to `queued` for relaunch. `PollScanDeadlines` leaves `interrupted` manager jobs to `Worker.Process`.
- **Offline verification:** `3` real-SQLite `Label("integration")` specs in `tests/integration/manager/manager_executor_integration_test.go` (`B1` uncertain cancel via `WorkJobs` with bounded `drv.Cancel` deadline, `B1` confirmed cancel via `WorkJobs`, `B2` real store restart recovery for `outcome_unknown`, `prepared`, and `result_saved`).

## Canonical verification pipelines (`T-012-07-04`, `vp-8`)

| Pipeline | Status | Duration | Stage Results |
| --- | --- | --- | --- |
| `make test` *(post-B1/B2 remediation)* | **`pass`** (exit `0`, `0` `DATA RACE`) | `14m1s` | `prepare` passed (`gofmt`, `checklayers`, `docs`, `go mod verify`, `go vet ./...`, cross-OS builds); `unit`: `1187` Go specs + `266` pytest passed; `int`: `494` Go specs + `137` pytest passed; `e2e-system`: `32/32` passed; `e2e-ui`: `4/4` passed |
| `make test` *(prior `1e8b4ec5` tree)* | **`pass`** (exit `0`, `0` `DATA RACE`) | `13m29s` | `prepare` passed (`gofmt`, `checklayers`, `docs`, `go mod verify`, `go vet ./...`, cross-OS builds); `unit`: `1187` Go specs + `266` pytest passed; `int`: `491` Go specs + `137` pytest passed; `e2e-system`: `32/32` passed; `e2e-ui`: `4/4` passed |
| `make test-deploy` *(preceding `TASK-012-07` tree, prior to AI-enabled manager executor/cancel/restart fixes)* | **`pass`** (exit `0`, `0` `DATA RACE`) | `40m2s` | `deploy-prepare` passed; `deploy-unit` passed; `deploy-int`: `19` Go specs passed; `deploy-e2e-system`: `3/3` passed (`f12` response loss `1801.3s`, `f12` streamed HTTP `120.9s`, `sc16` large unique `336.7s`); `deploy-e2e-ui`: `0` enrolled, `desktop/readerfacade -race` exit `0`, `check_cockpit_renderer.py --race` exit `0` |

*(Note: `make test-deploy` ran on the immediately preceding `TASK-012-07` tree before the AI-enabled-only `ExecuteManagerAttempt` and `B1`/`B2` fixes, which are unreachable under `ai.enabled: false` deploy suites; it was not re-run solely for those fixes. One earlier `make test` attempt on `1e8b4ec5` hit a transient unrelated flake in `internal/testutil/fakeexec/fakeexec_test.go:176` and passed cleanly on rerun.)*

### `deploy-e2e-system` workload JSON artifacts

All 5 required workload JSON artifacts were emitted in the disposable `make test-deploy` run directory:

| Artifact | Size (bytes) | Status |
| --- | --- | --- |
| `f12.json` | `122477` | Present, non-empty |
| `f12-http.json` | `122369` | Present, non-empty |
| `sc20.json` | `833` | Present, non-empty |
| `rf07-f12.json` | `432` | Present, non-empty |
| `sc16.json` | `539` | Present, non-empty |
