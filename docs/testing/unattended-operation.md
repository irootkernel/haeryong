# Unattended Operation, Older-Backup Recovery, and Stage C Handoff (TASK-009-06)

**Scope:** Accepted `TASK-009-06` member delivery (committed at
`af3b9e1b1ea0b53433c718dc8f197c665be34782`,
`sha256:8a7b11fd30d48848df01c530fbea0936d091e380f397db40dcea76f61bc44368` over
base `891a718c7625012543e9b4df5c0084286cc722ac`, SQLite schema revision 29,
committed frontend inputs digest `658999809b84`, zero production non-test
Go/frontend/desktop edits, and `1,443` assembly rows identical in content and mode to C1 Common target
`sha256:fded0ba25ba63fdb5a31e76d7218ed2f73ba8e37917479dc7f0f92bd513c8ac5`,
`unknown_impact: false`) and settled `EPIC-009` Stage C gate index. C1 full
Canonical Common (`make test KEEP_GOING=1`) passed on the identical product and
executable test bytes (`2h 39m 09.458s` / `9,549,458` ms, `1,668` Go cases,
`379` Python cases including `118/118` E2E, terminal `exit 0`). The original
first Task Evaluator (`TE`) failure on `TE-R1-01` (with optional `TE-R1-02`
plan-drift disclosure) was resolved by the C2 evidence-only correction and
closed by same-author affected `TE` confirmation (`pass`), establishing strict
current independent C2 composition (`ready`), `5/5` original Task Goal
`achieved`, and Coordinator delegated member acceptance (`status: "done"` with
all three assertions checked). All six ordered `EPIC-009` members (`TASK-009-01`
through `TASK-009-06`, all 18 original assertions) are verified committed
through `af3b9e1b1ea0b53433c718dc8f197c665be34782`. The verified assembly
commit carries the full original independent whole-Epic product audit; this
exact record-only closeout diff records Master's overall approval upon actual
approval, receives separate affected Epic Evaluator review without repeating
Canonical Common, promotes the durable sole-consumer integration map to
[EPIC-009 Canonical Outcomes](../epics/EPIC-009.md#canonical-outcomes) with
approved retirement of the temporary execution dossier, and retains controlled
host, offline product provider, simulated peer, browser/Wails, zero physical-device,
zero Tailscale, zero new public endpoints, and separate `EPIC-010` release
qualifications.

---

# Epic exit gate template (EPIC-009 Stage C Handoff Index)

**Epic:** EPIC-009
**Decision:** pass
**Reviewed revision/environment:** Verified six-member assembled commit `af3b9e1b1ea0b53433c718dc8f197c665be34782` (`sha256:8a7b11fd30d48848df01c530fbea0936d091e380f397db40dcea76f61bc44368`, exact `2h 39m 09.458s` C1 Canonical Common executable equivalence across C2/C3 and this record-only closeout; the final preview retains `1,436` C1-identical content/mode rows; SQLite schema rev 29, frontend inputs digest `658999809b84`, zero production changes, zero new public endpoints; Darwin controlled host, offline local Go toolchain, offline controlled product provider / simulated peer, HeadlessChrome 157.0.0.0, reused pinned Wails v3 beta28 harness; zero live product-provider calls and zero Tailscale/physical-device/release execution)
**Independent reviewer:** Six member reviews complete (`TASK-009-01`..`06`, including `TE` C2 affected pass and `5/5` Task06 original Goal `achieved`); original whole-Epic integration panel reviewed assembled commit `af3b9e1b1ea0b53433c718dc8f197c665be34782`, followed by focused independent review of the factual correction and affected Epic Evaluator review of this exact closeout

## Required tasks

Exact IDs copied from [EPIC-009](../epics/EPIC-009.md) `completion_requires`:

| Task | Evidence link | Required checks pass | Review decision |
| --- | --- | --- | --- |
| [TASK-009-01](../tasks/EPIC-009/TASK-009-01.md) | [scheduled-configuration.md](scheduled-configuration.md) | pass | pass |
| [TASK-009-02](../tasks/EPIC-009/TASK-009-02.md) | [scheduled-configuration.md#task-009-02-durable-schedules-and-missed-run-coalescing](scheduled-configuration.md#task-009-02-durable-schedules-and-missed-run-coalescing) | pass | pass |
| [TASK-009-03](../tasks/EPIC-009/TASK-009-03.md) | [scan-ai-budgets.md](scan-ai-budgets.md) | pass | pass |
| [TASK-009-04](../tasks/EPIC-009/TASK-009-04.md) | [running-job-restrictions.md](running-job-restrictions.md) | pass | pass |
| [TASK-009-05](../tasks/EPIC-009/TASK-009-05.md) | [retention-execution.md](retention-execution.md) | pass | pass |
| [TASK-009-06](../tasks/EPIC-009/TASK-009-06.md) | [unattended-operation.md](unattended-operation.md) | pass | pass |

All six ordered member Tasks (`TASK-009-01` through `TASK-009-06`) and all 18
original Task assertions are verified `done` and committed locally through
`af3b9e1b1ea0b53433c718dc8f197c665be34782` (`f4235b6725c8c09c52286dd05b37dc57d3bfcd3a`,
`e46dd6ae4a4df70e2bd5e2a568a5509a6b9eb42c`, `cd2e3b31bb9ea6428d65490c2da9369f75be0d18`,
`fc584790e668b3f7c69b24fa3e92df9e8f459426`, `891a718c7625012543e9b4df5c0084286cc722ac`,
`af3b9e1b1ea0b53433c718dc8f197c665be34782`). This exact closeout diff records
Master overall approval for bounded Stage C completion and promotes the durable
integration map to [EPIC-009 Canonical Outcomes](../epics/EPIC-009.md#canonical-outcomes).

## Gate observables

### 1. Bounded Test and Harness Inventory (Zero Production Edits)

Only three test/driver files were added or modified over base
`891a718c7625012543e9b4df5c0084286cc722ac`; all non-test Go, `frontend/**`,
`desktop/**`, `tests/e2e/harness.py`, and existing E2E suites remain
byte-identical, and all three test/driver files remain byte-identical to the
C1 Common-tested candidate:

| Tracked file | Role | SHA-256 |
| --- | --- | --- |
| `tests/e2e/test_stage_c_unattended.py` | New assembled 4-phase Stage C unattended operation and genuinely older-backup recovery E2E (`test_stage_c_unattended_operation_and_older_backup_recovery`) | `304206132071e38a4fb7c7b4776eda88a3c613f05e000816fe736230e9b9bc5a` |
| `cmd/haeryong/controlled_ui_launcher_test.go` | Minimal controlled test-only launcher repair mirroring `cmd/haeryong/main.go` retention/authoring/external-origin wiring plus durable pre-`ack` `p.event(a, "sent")` directly after `p.sent.Add(1)` (preserving separate post-`ack` `p.event(a, "entered")`) | `32e4be49e34f61f87ef90d56041171562e4f8fce719275451a6bed91fedecb1e` |
| `internal/adapters/http/auth/browser/check_reader.py` | Standalone `--offline-notes-only` real daemon stop/restart Chrome Notes disconnected/unsaved driver (extending the three socket-dir/fixture guards without altering existing modes) | `cc67dfa90ad6c39986d8b80b2860382588be317639f581b20244f809ef6e4c08` |

**Controlled launcher qualifications (`cmd/haeryong/controlled_ui_launcher_test.go`):**
- Mirrors `cmd/haeryong/main.go` wiring for `retention.NewRealClock()`,
  `a.store.SetClock(realClock)`, `retention.New(...)` with the four exact
  configuration callbacks (`RetentionStatus`, `RetentionEligibility`,
  `RetentionAudit`, `RetentionReconcileClock`), `dispatch.Retention`,
  `work.Purger.Now`, `localcontrol.HTTP.Authoring`, and
  `configuredExternalOrigin(cfg.Value)` (preserving `cfgCore.ListenerOverride = true`).
- Intentionally omits `AuthoringGenerate` (the Stage C authoring path exercises
  `open`/`submit`/`show`/`reopen` only), `configurationCore.Restart`,
  `ListenerPort`, and `providerDriver.RecoverSpool`.
- All provider executions in the controlled launcher are explicitly labelled
  `controlled_synthetic_peer` (`native_model_calls == 0`); this suite makes zero
  live product-provider calls.

### 2. Assembled 4-Phase Stage C E2E Observables (`tests/e2e/test_stage_c_unattended.py`)

1. **Phase 1 — Pre-backup 5-project baseline, synthetic same-host private exposure, held authoring `dir_fd`/`cwd`, pre-trashed witness, peer pairing, and verified `B_old`:**
   - Seeds 5 projects (`project_a`, `project_b`, `project_skip`, `project_c`,
     `project_d`) with `doc_a`/`ver_a`, `doc_b`/`ver_b`, `doc_skip`, `doc_c`,
     `doc_d`, and `doc_trash`.
   - Configures synthetic same-host private exposure (`remote_enabled: true`,
     `external_base_url: https://node.private.ts.net:9443`, `renderer_mappings`),
     `3600s` library schedule, isolated `3600s` per-project override on
     `project_d`, and owner-confirmed retention (`auto_purge_enabled: true`,
     `trash: "75s"`), then restarts and confirms `haeryong doctor`
     `endpoint_checks` (`ephemeral_override: true`, `remote_enabled: true`,
     `renderer_mappings` supported) and `GET /api/v1/session` with
     `Host`/`Origin` returning `200`.
   - Pairs `peer_owner` before `B_old`, opens/submits an authoring work on
     `project_a` (`unsaved_bytes_backed_up: false`), holds an OS `O_DIRECTORY`
     `dir_fd` and child process `cwd` on the mutable tree with `unsaved.txt`,
     moves `doc_trash` to Trash via lifecycle plan/commit, and creates/verifies
     `B_old` via endpoint-free local CLI (`valid: true`, zero pre-backup runs,
     zero `execute_entry`/`sent`/`entered`).
2. **Phase 2 — Live-daemon M20 active-SSE revocation, natural `sched_scan_1`, mid-run policy narrowing/expansion fence, strict Stage-2 vs public freshness scope separation, and live Trash purge:**
   - Opens protected SSE (`GET /api/v1/events`, `Last-Event-ID`) as `peer_owner`,
     drains the exact live `policy.changed` frame for a real configuration
     revision, revokes `peer_owner` via `DELETE /api/v1/sessions/{id}`, commits
     a subsequent configuration change, and proves bounded EOF with zero
     post-revocation protected event delivery and `401` on reuse.
   - Lowers library schedule to `60s` while keeping `project_d` at `3600s`;
     admits natural `sched_scan_1` (`schedule_key == "library"`,
     `requested_scope.project_ids == {project_a, project_b, project_skip}`).
     While held at `entered > 0`, adds `project_c` to `maintenance.project_ids`
     (expansion fence) and narrows `project_a` to `topic_assignment: propose`
     and `content_generation: propose` while `project_b` retains `auto`/`draft`.
   - **Scoped proof-reason adjustment (`project_skip`, `TE-R1-02` plan drift 1 of 2):**
     Because `ResolveEffectiveScanPolicy`
     (`internal/application/storage/scan_budget.go:426-458`, unit-tested at
     `internal/application/scan/policy_test.go:79-87`) intentionally intersects
     every captured project's policy into a single run-wide admission ceiling,
     pre-disabling `project_skip` would clamp `project_a` and `project_b` to
     `disabled` as well (observed factually in diagnostic `r5`). Leaving
     `project_skip` without `provider_id: "codex"` preserves the permissive
     library ceiling for `project_a`/`project_b` while `project_skip`
     deterministically skips Stage 2 at
     `internal/application/scan/candidates.go:2529` with
     `semantic_state == "skipped"` and `semantic_reason == "provider_not_configured"`,
     and `project_a`/`project_b` produce `semantic_state == "assessed"`
     (corroborated publicly on `project_b` by `applied` `topic_assignment`
     findings and a saved `scan_policy` draft alongside `project_a`'s narrowed
     `proposed` findings, unchanged after re-expansion).
   - **Strict attribution boundary between closed public `/jobs/{id}/items` and internal test-owned SQLite Stage-2 rows (`TE-R1-01`):**
     - In the timed `sched_scan_1` run (`tests/e2e/test_stage_c_unattended.py`),
       **test-owned read-only SQLite** inspection of `job_items.detail`
       (`internal/application/scan/candidates.go:2496-2540,5425`) observed
       exactly **4 assessed** Stage-2 candidate rows (`project_a` and
       `project_b`) and **1 skipped** Stage-2 candidate row (`project_skip`,
       `semantic_reason: "provider_not_configured"`).
     - The closed public endpoint `GET /api/v1/jobs/{sched_scan_1}/items`
       (`ScanItemView`, `internal/application/scan/maintenance_report.go:447-477`)
       matches candidate row identity (`ordinal`, `version_id`), **but exposes
       both the assessed and skipped Stage-2 candidate rows as
       `state: "completed"`, `reason: "ok"`** (alongside non-candidate
       structural `no_source_declared` and `document_trashed` skipped rows).
     - **Do not credit public `/jobs/{id}/items` with internal Stage-2
       `semantic_state`/`semantic_reason` visibility**, and do not attribute an
       assembled positive Stage-2 item HTTP field to either public or query
       scope. Stage-2 candidate `assessed` vs `skipped`/`provider_not_configured`
       is strictly an internal test-owned SQLite detail correlation; no new
       endpoint, public wire field, or production scope is introduced.
   - **Actual measured top-level freshness aggregate and optional plan drift (`TE-R1-02` plan drift 2 of 2):**
     - On the exact same timed `sched_scan_1` run, the public top-level
       freshness aggregate (`run_snapshot.semantic`,
       `internal/adapters/sqlite/assessments.go:294-447`) measured:
       `eligible: 5`, `assessed: 0` (zero fully assessed), `skipped: 3`,
       `unresolved: 2`, `complete: false`, `status: "unable_to_verify"`, and
       `reason: "structural_or_source_blocked"`.
     - **Explicit plan-drift disclosure:** The pre-execution plan expected
       `reason: "incomplete_semantic_coverage"` for `run_snapshot.semantic`.
       Actual execution produced `status: "unable_to_verify"` and
       `reason: "structural_or_source_blocked"` (`skipped: 3`, `unresolved: 2`),
       which differed from the planned reason and was not asserted by
       `test_stage_c_unattended.py`. Public freshness discrimination of
       `assessed` vs `not_checked` units is therefore bound to the dedicated
       existing public/authenticated freshness evidence in §3 below, not
       inferred from `sched_scan_1`'s Stage-2 SQLite rows.
   - Waits past `doc_trash`'s `75s` cutoff and confirms the live daemon
     retention sweep purges `doc_trash` (`404` on `/api/v1/documents/{id}` and
     `retention_audit_page` entry with `category == "trash"`,
     `outcome == "purged"`, `kind == "lifecycle"`).
3. **Phase 3 — Occurrence-pinned `sched_scan_2`, distinct client loss, tightened open deadline, real `SIGKILL`, offline refusal, stored `next_due_at` missed-run restart, and all-lineage accounting:**
   - Arms `hold_unknown`/`outcome_unknown` at `armed_at_utc`, pins `sched_scan_2`
     to the first library occurrence with `scheduled_due_at > armed_at_utc`
     (now capturing `project_c`), waits for acknowledged `entered` on
     `uncertain_child_id`, and drops a separate `owner` SSE stream prior to
     daemon kill.
   - Reads authoritative `scan_runs.started_at`, tightens `max_run_seconds`
     above observed elapsed age (`>= 8s`), confirms pre-kill open deadline
     (`state == "running"`, `cancel_requested is False`,
     `budget_exhausted` false/omitted) and durable pre-`ack` `sent` event, then
     kills the daemon with `SIGKILL`.
   - Proves offline-daemon refusal (CLI `status` non-zero, HTTP connection
     refused) across both `tightened_max_run_seconds` and stored
     `next_due_before`, then restarts with per-job `hold_unknown` scoped to
     `sched_scan_2`/`uncertain_child_id`.
   - Confirms `uncertain_child_id` settles to `paused`/`outcome_unknown`
     (`provider_attempts.unknown == 1`, incremented `attempt_generation`,
     changed ETag), `sched_scan_2` settles to `paused`/`outcome_unknown` with
     `budget_exhausted is True`, and startup missed-run successor `sched_scan_3`
     records `service_stopped` `unchecked_windows` matching `next_due_before`
     and exact `missed_due_count`/`coalesced_missed_count`.
   - Attributes 100% of post-restart `execute_entry` and durable `sent` events
     strictly to `sched_scan_3`'s observed lineage (zero new
     `execute_entry`/`sent`/`entered`/`reconcile` for `sched_scan_2` or
     `uncertain_child_id`), disarms the schedule, drains gracefully, and
     corroborates `drain.json` `sent_calls` against process `sent` events before
     freezing `total_exec_before_restore` / `total_sent_before_restore`.
4. **Phase 4 — Protected offline restore of genuinely older `B_old`, OS `dir_fd`/`cwd` isolation, X06 non-secret orphans, held exposure/retention/automation, offline `restore review --choices --confirm`, and safe local draft publish:**
   - Executes offline `haeryong restore plan` and `restore apply --confirm` on
     `B_old`; proves real OS `dir_fd` and `old_process` `cwd` remain isolated on
     the retained prior tree while `author_root` is gone.
   - Verifies X06 local non-secret orphan accounting in
     `<data_dir>/runtime/restore-outstanding-<plan_id>.jsonl` and restored
     SQLite `provider_orphans` (`attempt_id`, `job_id`, `request_sha256`,
     `state == "outcome_unknown"`). **Explicit public-surface limit:** no
     standalone public HTTP endpoint enumerates post-backup-only
     `provider_orphans`; post-`B_old` job IDs and `post_b_old_op_id` return
     `404` on HTTP while in-backup orphan folding on `jobs show` is covered by
     existing `PA64` (`cmd/haeryong/provider_status_integration_test.go:107-119`).
   - Restarts onto restored `B_old`: pre-restore `owner` and pre-backup
     revoked `peer_owner` both return `401`; fresh `owner_post_restore` pairing
     proves rotated `runtime_generation`/`stream_epoch` and stale-cursor
     `resync.required`; private exposure is held (`remote_enabled: false`,
     `doctor` `renderer_remote_ingress`, `403` on `Host`/`Origin`, absent from
     `/` CSP); scheduler and retention are held (`recovery_hold_pending_review`,
     `restore_prior_trees >= 1`), and `doc_trash` reappears in `/api/v1/trash`
     past its `75s` cutoff without being re-purged.
   - Proves stale authoring lease refusal (exit `2`) and explicit fresh-lease
     `reopen` restoring exact `overview.html` without prior `unsaved.txt` /
     `old-handle.txt` / `old-cwd.txt`.
   - Stops daemon gracefully (`drain.json` `execute_calls == 0`,
     `sent_calls == 0`), runs offline `haeryong restore review` and
     `restore review --choices <file> --confirm` (`state == "reviewed"`,
     `external_outcomes == "reconciliation_still_required"`,
     `resumed_cleanup_job_ids == []`), restarts, confirms holds clear while
     restrictive choices stay active (`doc_trash` unpurged, `peer_owner` `401`,
     exposure `403`), and performs safe local `haeryong drafts publish` on the
     restored ready draft while total `execute_entry` and `sent` across **all**
     IDs remain strictly equal to `total_exec_before_restore` /
     `total_sent_before_restore` (`drain.json` `execute_calls == 0`,
     `sent_calls == 0`).

### 3. Public and Authenticated Freshness Coverage Evidence (`TE-R1-01` Resolution)

Because `GET /api/v1/jobs/{id}/items` does not expose internal Stage-2
`semantic_state`/`semantic_reason`, public and authenticated discrimination of
`assessed` versus `not_checked` units is grounded strictly in the existing
closed version-coverage contract ([HTTP API](../contracts/http-api.md), lines
87, 201, 383; [Schema registry](../contracts/schema-registry.md), lines
186–190) across three distinct verified scopes:

1. **Canonical E2E `#110` (`tests/e2e/test_scans.py:416-500`, `test_scans_T00803_unknown_fixed_scope_remains_readable_and_independent_of_review` — passed in C1 Canonical Common):**
   - Exercises the exact authenticated public HTTP version-coverage route on the
     no-provider negative path, proving every missed unit displays publicly as
     `not_checked` / `provider_unavailable` without fabricated assessment or
     C/A target while service and version reading remain structurally complete.
2. **Canonical Persistence Suite (`internal/adapters/sqlite/freshness_test.go:906-1045`, `"T-008-03 actually commits the first page then interrupts before the next admission, preserving the full denominator and separate target history"` — passed in C1 Canonical Common):**
   - Runs a real active scan against a pinned captured Git source and full
     captured denominator over real SQLite storage, passing authenticated
     `query.AssessmentCoverage` with **1 `assessed` unit** and **1 `not_checked`
     unit** carrying exact reason `scan_cancelled_before_unit_assessment` (`1`
     of `2`). A subsequent independent completed scan reports
     `semantic.assessed == 2` and `complete: true` without backfilling the older
     capture.
3. **Separate Passing One-Case Race-Probe over the Exact Production HTTP Coverage Handler (Off-Product Scratch-Only Assertion Overlay, Outside Canonical Common):**
   - Exercised the exact existing production authenticated HTTP version-coverage
     handler (`docs/contracts/http-api.md:87,201,383`,
     `docs/contracts/schema-registry.md:186-190`) directly over that same real
     SQLite-backed fixture (`internal/adapters/sqlite/freshness_test.go:906-1045`,
     pinned captured Git source, controlled provider, zero live model calls).
   - Observed `selected: 1`, `actual_outcome: passed`, **HTTP `200`**, and
     authenticated version-coverage units containing **1 `assessed`** and **1
     `not_checked`** with exact reason `scan_cancelled_before_unit_assessment`.
   - **Explicit boundary qualification:** Executed via a scratch-only Go test
     assertion overlay outside the canonical Common aggregate, with no tracked
     source change, no live model, and no listener or HTTP server transport
     qualification.

### 4. Executed Verification, Canonical Common, and Review History

All checks below ran offline with zero live product-provider calls and zero
physical-device execution. Every historical diagnostic failure, interrupted run,
prerequisite-only pre-Common failure, and first TE review failure is preserved:

| Check / Gate | Outcome | Duration | Factual scope and preserved diagnostics |
| --- | --- | --- | --- |
| Tagged launcher selfcheck (`go test -race -v -tags=haeryong_controlled_ui,haeryong_test_state -run '^TestTask09BudgetControlledUILauncher$' ./cmd/haeryong -args -controlled-selfcheck`) | `pass` | `23.27s` (`18.20s` Go test) | Explicit `PASS: TestTask09BudgetControlledUILauncher` verifying repaired `controlled_ui_launcher_test.go` (`sha256:32e4be49…`) |
| Stage C E2E `r1` (`pytest -vv tests/e2e/test_stage_c_unattended.py`) | `fail` | `6.1s` | Historical diagnostic: test passed unsupported `expected=201` kwarg to `Product.request()` |
| Stage C E2E `r2` | `fail` | `13.4s` | Historical diagnostic: authoring locality guard (`FORBIDDEN` exit 3) when CLI `cwd` was an ancestor of `profile.DataDir`; fixed with disjoint sibling `cli-cwd` |
| Stage C E2E `r3` | `fail` | `18.2s` | Historical diagnostic: pre-revocation SSE listener waited for `resource.invalidated` instead of `policy.changed` (`auth/handler.go:840-849`) |
| Stage C E2E `r4` | `fail` | `103.7s` | Historical diagnostic: `sched_scan_1` admitted with `entered == 0`; bare assertion lacked diagnostic payload before private profile cleanup |
| Stage C E2E `r5` | `fail` | `79.7s` | Historical diagnostic: narrow redacted diagnostics confirmed all 5 candidates across all 3 projects skipped with `policy_disabled` due to `ResolveEffectiveScanPolicy` run-wide ceiling intersection when `project_skip` pre-disabled semantic modes; also fixed `app.request` tuple unpacking in `_diag_scan_wait` |
| Stage C E2E `r6` | `blocked` (interrupted) | — | Canceled mid-run before terminal verdict after observing Phase 1/SSE and Phase 2 `4` assessed + `1` `provider_not_configured` skipped candidate rows; preserved as interrupted, not a pass |
| Stage C E2E `r7` (`pytest -vv tests/e2e/test_stage_c_unattended.py`) | `pass` | `228.47s` (`228.28s` pytest) | `1 passed` across all 4 phases on exact `test_stage_c_unattended.py` (`sha256:30420613…`); measured Stage-2 SQLite `4` assessed / `1` `provider_not_configured` skipped and public top-level freshness `eligible: 5`, `assessed: 0`, `skipped: 3`, `unresolved: 2`, `complete: false`, `status: "unable_to_verify"`, `reason: "structural_or_source_blocked"` |
| Frontend native asset prep (`python3 -B frontend/check_build.py --prepared-output-dir ...`) | `pass` | `17.17s` | Prepared isolated `dist-native` matching committed frontend inputs (`658999809b84`) |
| Chrome Pair B attempt 1 (`check_reader.py --maintenance-budget-controlled`) | `fail` | `9.38s` | Historical transport diagnostic: macOS 104-byte UNIX domain socket path limit (`EINVAL`) from deep scratch parent; driver untouched |
| Chrome Pair B `r2` (`check_reader.py --maintenance-budget-controlled`) | `pass` | `16.67s` | `complete: true`, `unexpectedErrors: 0`, `providerState: quota_unavailable`, `providerReason: quota_unknown`, `reviewDuringPaused: reviewing`, `reviewDuringIncomplete: reviewed`, `peer_execute_entries_before_ui == after_ui == 7`, `peer_entered_before_ui == after_ui == 6`, `reconcile_events` `output_allowed: false` (`cancelled`), clean browser/daemon close |
| Native Wails Pair B (`check_reader_native.py --stages maintenance-budget-controlled --prepared-native-dist ...`) | `pass` | `17.65s` | `complete: true`, `16/16` probe rows, `peer_execute_entries_before_ui == after_ui == 7`, `peer_entered_before_ui == after_ui == 6`, `reconcile_events` `output_allowed: false` (`cancelled`), `daemon_alive_after_runs: true`; pre/post `controlled_ui_launcher_test.go` SHA-256 verified identical (`32e4be49…`) |
| Chrome real offline-daemon Notes (`check_reader.py --offline-notes-only`) | `pass` | `15.59s` | `complete: true`; real `product.stop()` -> `연결 끊김` (`degraded`), draft preserved, `#note-save` disabled, `저장하지 않은 초안 · v1 · first.html`, `pending_is_null: true`, `annotation_posts_offline: 0`; real `product.start()` -> `verified`, `server_notes_count: 0`, `annotation_posts_reconnected: 0`, draft preserved, `#note-save` re-enabled |
| Pre-Common prerequisite attempt | `fail` | — | Preserved historical prerequisite-only pre-Common `exit 2` diagnostic (no product or test code defect) |
| C1 Full Canonical Common (`make test KEEP_GOING=1` on exact candidate `sha256:fded0ba2…`) | `pass` | `2h 39m 09.458s` (`9,549,458` ms) | Terminal `exit 0`; all 5 stages (`prepare`, `unit`, `integration`, `persistence`, `e2e`) passed: `1,668` Go (`232` unit, `103` integration, `1,333` persistence including `freshness_test.go:906-1045`) and `379` Python (`135` unit, `126` integration, `118/118` E2E every index once including `#110` no-provider version coverage and `#118` Stage C E2E); all product and executable test bytes unchanged across this docs-only correction |
| Separate one-case HTTP coverage race-probe (`internal/adapters/sqlite/freshness_test.go:906-1045` scratch-only overlay) | `pass` | — | Off-product scratch-only Go test overlay outside Canonical Common (`selected: 1`, HTTP `200`, `assessed` + `not_checked`/`scan_cancelled_before_unit_assessment`, zero live model calls, no listener/HTTP transport qualification) |
| C1 Independent Technical Review Round 1 (`TE`, `TO1`, `TO2`, `EE` on `sha256:fded0ba2…`) | `fail` (`TE`), `pass` (`TO1`, `TO2`), `evidence-needed` (`EE`) | — | Preserved original verdicts: `TE` failed (`rework`) on `TE-R1-01` (material reporting evidence attribution) with optional `TE-R1-02` plan-drift note; `TO1`/`TO2` passed; `EE` scoped evidence-needed resolved via the C2 evidence-only report correction |
| C2 Same-Author Affected `TE` Confirmation & Docs Integrity (`sha256:143a62cd…`) | `pass` | — | Closed `TE-R1-01` and confirmed `TE-R1-02` disclosure on exact C2 evidence-only delta (`1,449` non-record behavior/input rows byte-identical to C1 Common, `unknown_impact: false`, no Common rerun) |
| C2 Strict Current Independent Composition & Original Task Goal Assessment (`sha256:143a62cd…`) | `pass` (`ready` / `achieved`) | — | Strict current composition `ready` (`0` unmet, `0` unverified, `0` blockers); original independent Task Evaluator found `5/5` native `TASK-009-06` Goal criteria `satisfied` (`truthful-unattended-operation`, `older-protected-restore`, `exact-no-repeat-reconciliation`, `scheduled-client-evidence`, `stage-c-evidence-and-handoff`) -> `achieved` |
| Coordinator Delegated Member Acceptance (`TASK-009-06` on `sha256:143a62cd…`) | `pass` (`approved`) | — | Accepted bounded `TASK-009-06` member outcome under Master's retained `EPIC-009` delegation; committed locally at `af3b9e1b1ea0b53433c718dc8f197c665be34782` (`sha256:8a7b11fd…`) with native handoff verified and named C3 `docs-integrity` passed without repeating Common |
| Whole-Epic Six-Member Assembly Audit (`af3b9e1b1ea0b53433c718dc8f197c665be34782`) | `pass` (current integration after focused correction) | — | Verified all six local member commits, 18 original Task assertions, and exact C1 Canonical Common executable applicability. Original Epic Evaluator and one Task Operator passed. The other Task Operator reported rework on two findings. Go 1.27.4 source and a wall-gap probe established that the existing `UTC()` calls already strip monotonic readings, and the original reviewer withdrew that finding. The current record reconciles the three testing catalogs with the completed Common runs and member status and clarifies the owner-confirmed backup expiry summary. Affected review confirms the exact record-only delta. Historical results and unexecuted whole-scenario statuses are retained. |

### 5. Pair A Settings Preservation Proof (`unknown_impact=false`, Not Rerun)

The existing `TASK-009-05` C5/C7 Settings receipts are preserved without rerun
based on exact full-inventory verification against the current delivery tree:
- **Chrome Settings (`check_settings_policy.py`, `44` observations):** `508`
  governed source-input rows (`digest: d26059e3f2bdbc0ece4e6690ac073d16e8afa1f29ca586cdcfa8a5663879e225`),
  **0** governed source mismatches.
- **Native Wails Settings (`check_reader_native.py --stages settings`, `15` settings + `10` restart observations):** `1,011` source-input rows, with **exactly 4**
  inventory mismatches — confined solely to the Wails Settings inventory — each
  outside the executed Settings build and probe boundary:
  1. `cmd/haeryong/drafts_test.go` (historical Task05 test-only; excluded by `go build`)
  2. `cmd/haeryong/main_test.go` (historical Task05 test-only; excluded by `go build`)
  3. `cmd/haeryong/controlled_ui_launcher_test.go` (Task06 test-only; excluded by `go build`)
  4. `internal/adapters/http/auth/browser/check_reader.py` (Task06 Chrome Reader driver; bypassed by native Settings built-in probe)
- One Git-ignored local `.omc` runtime tool-state file is independently excluded
  from both governed inventories without modification. All selected Settings
  drivers (`check_settings_policy.py`, `check_settings_policy.js`,
  `check_reader_native.py`, `owner_records_support.py`, `frontend/check_build.py`),
  non-test Go, `frontend/**`, `desktop/**`, and compiled assets are unchanged
  (`active_execution_inputs_changed: false`, `unknown_impact: false`).
- **Scope qualification:** Historical Pair A Settings runs seeded controlled
  scheduler timestamps; natural elapsed wall-clock schedule/retention proof is
  supplied separately by `tests/e2e/test_stage_c_unattended.py`.
- **Stage A historical downgrade:** [Private device sessions](private-device-sessions.md)
  (schema 19, earlier frontend build) is explicitly treated as **historical
  Stage A web evidence only**, not byte-identical carry for Stage C; current
  schema-29 / frontend-`658999809b84` M20 evidence is supplied by Phase 2/4 of
  `test_stage_c_unattended.py`, Chrome `--offline-notes-only`, and existing Go
  `internal/adapters/http/auth/handler_test.go` (passed in C1 Canonical Common).

## Acceptance and quality coverage

- **Direct `TASK-009-06` candidate assertions (`T-009-06-01`..`T-009-06-03`) and `R23` binding:**
  - `T-009-06-01` and `R23` (unattended report categories — missed, skipped,
    assessed, unknown, narrowed/fenced — bound strictly to each actual read/report
    scope without conflating internal Stage-2 SQLite details with public HTTP
    item fields):
    1. **Timed Stage C E2E (`tests/e2e/test_stage_c_unattended.py`, E2E `#118` passed in C1 Common):**
       proves public missed-run reporting (`service_stopped` `unchecked_windows`,
       `schedules`, `schedule_trigger`), `outcome_unknown` child/parent
       accounting (`provider_attempts.unknown == 1`, incremented
       `attempt_generation`, changed ETag, parent `budget_exhausted is True`),
       mid-run policy narrowing (`policy_audit`) and expansion-fenced
       `requested_scope.project_ids`, public top-level freshness
       `run_snapshot.semantic` (`eligible: 5`, `assessed: 0`, `skipped: 3`,
       `unresolved: 2`, `complete: false`, `status: "unable_to_verify"`,
       `reason: "structural_or_source_blocked"`), and internal test-owned
       read-only SQLite `job_items.detail` Stage-2 correlation (`4` assessed,
       `1` skipped `provider_not_configured`, with public `/jobs/{id}/items`
       matching row identity as `completed`/`ok` only);
    2. **Canonical E2E `#110` (`tests/e2e/test_scans.py:416-500`, passed in C1 Common):**
       proves the exact public authenticated HTTP version-coverage route reports
       every no-provider missed unit as `not_checked` / `provider_unavailable`
       without fabricating assessments;
    3. **Canonical Persistence (`internal/adapters/sqlite/freshness_test.go:906-1045`, passed in C1 Common) + Separate One-Case HTTP Coverage Race-Probe (off-product scratch-only overlay, outside Common):**
       proves mixed `1` `assessed` and `1` `not_checked`
       (`scan_cancelled_before_unit_assessment`) over the real active scan,
       pinned captured Git source, and full captured denominator via
       authenticated `query.AssessmentCoverage` (canonical persistence) and
       HTTP `200` over the exact production HTTP version-coverage handler
       (scratch-only race-probe, zero live model calls, no listener/transport
       qualification);
    4. **Carried `T00902`/`T00903`/`T00904`/`T00905` suites (all passed in C1 Common):**
       supplement multi-boundary coalescing (`T00902` `#84`), in-run
       re-expansion fencing (`T00904_P2`), budget/quota/reconcile_only
       accounting (`T00903`), and retention execution (`T00905`).
  - `T-009-06-02` (no silent revival, genuinely older protected restore, and
    scheduled maintenance / offline UI): Phase 4 of `test_stage_c_unattended.py`,
    carried Pair A Chrome/Wails Settings (`unknown_impact=false`), newly run
    Pair B Chrome/Wails controlled maintenance budget + Reader/Review, and newly
    run Chrome `--offline-notes-only`.
  - `T-009-06-03` (zero external/metadata/purge repeats before reconciliation
    and safe post-review action): Phase 3–4 of `test_stage_c_unattended.py`
    (100% all-lineage attribution of post-restart `execute_entry` and durable
    pre-`ack` `sent` events to authorized `sched_scan_3`, followed by
    ID-independent unchanged total `execute_entry` and `sent` counts corroborated
    by `drain.json` `sent_calls` across older `B_old` restore, restart, reopen,
    offline `restore review --choices --confirm`, post-review restart, and safe
    local `haeryong drafts publish`, plus non-secret X06 orphan inventory/table
    and retained unpurged `doc_trash` past cutoff) supplemented by carried
    `T00904_P6` and `PA64` (passed in C1 Common).
- **Inherited acceptance & supplemental contract coverage (Stage C candidate scope):**
  Contributes assembled Stage C candidate evidence for `M06`, `M07`, `M09`,
  `M11`, `M12`, `M13`, `M20` and `X06`, `X10`, `X12`, `X13`, `X14` alongside
  the existing `TASK-009-01`..`05` unit/persistence/integration/E2E suites
  passed in C1 Common. Full scenario closure and `EPIC-010` release/physical-device
  regression remain with their canonical owners.

## Decision

**Status:** `pass` (bounded Stage C delivery; this exact closeout diff records Master overall approval)

- **Rationale:** All six ordered `EPIC-009` member Tasks (`TASK-009-01` through
  `TASK-009-06`) and all 18 original assertions are verified `done` and
  committed through `af3b9e1b1ea0b53433c718dc8f197c665be34782`
  (`sha256:8a7b11fd30d48848df01c530fbea0936d091e380f397db40dcea76f61bc44368`).
  C1 full Canonical Common (`make test KEEP_GOING=1`, terminal `exit 0`,
  `2h 39m 09.458s` / `9,549,458` ms, `1,668` Go and `379` Python including
  `118/118` E2E) applies with exact non-record executable byte equivalence
  across C2, C3, the verified assembly commit, and this record-only closeout.
  All focused Stage C E2E (`r7`), tagged launcher selfcheck, serial offline
  Pair B (Chrome + Native Wails), real offline-daemon Chrome Notes
  (`--offline-notes-only`), full-inventory Pair A Settings applicability
  (`unknown_impact: false`), and the separate off-product scratch-only one-case
  HTTP `200` version-coverage race-probe passed; original first `TE` finding
  `TE-R1-01` was closed by same-author affected `TE` confirmation on exact C2
  with `TE-R1-02` plan-drift disclosed, strict current composition is `ready`,
  and all `5/5` `TASK-009-06` original Goal criteria are `achieved`. All
  historical negatives (`r1`–`r6`, Chrome socket `EINVAL`, pre-Common `exit 2`,
  first `TE` `rework`) and original qualifications remain explicit: controlled
  Darwin host, offline controlled product provider and simulated peer,
  controlled headless Chrome and pinned Wails v3 beta28 harness, synthetic
  same-host exposure, zero live product-provider calls, zero Tailscale, zero
  physical-device, zero installer/release qualification, and zero new public
  endpoints. The original independent assembly reviews and affected factual-record
  correction establish the current Stage C result. The completed successor added
  zero post-restart external executions or sends in this run. This establishes
  no repeat across the observed recovery, with no positive successor dispatch
  exercised. This record-only closeout diff promotes the durable sole-consumer
  integration map to [EPIC-009 Canonical Outcomes](../epics/EPIC-009.md#canonical-outcomes),
  retires the temporary execution dossier, and receives separate affected Epic
  Evaluator review and `docs-integrity` without repeating Canonical Common.
- **Next allowed work:** [EPIC-010: Integrated verification and distribution](../epics/EPIC-010.md),
  starting at [TASK-010-01](../tasks/EPIC-010/TASK-010-01.md) through its own
  entry gate; this closeout does not activate `EPIC-010` or `TASK-010-01`.
