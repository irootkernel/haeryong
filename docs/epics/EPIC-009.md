---
id: "EPIC-009"
type: "epic"
title: "Periodic operation and configurable retention"
status: "done"
depends_on: ["EPIC-011"]
completion_requires: ["TASK-009-01","TASK-009-02","TASK-009-03","TASK-009-04","TASK-009-05","TASK-009-06"]
---

# EPIC-009: Periodic operation and configurable retention

## Goal

Automate the already validated manual work path with persistent schedules, bounded attempts, current-policy enforcement and owner-confirmed retention.

## Entry gate

Complete and review EPIC-011, including its passing exit gate and normal handoff, before starting this Epic. EPIC-008's accepted manual-maintenance delivery remains the transitive foundation; EPIC-011 adds the owner-selected authoring/revision prerequisite without rewriting that accepted gate. Apply the [execution protocol](../execution-protocol.md) and current [personal-tool amendment](../changes/2026-10-10-personal-tool-revision.md) and [directory-results amendment](../changes/2026-10-10-directory-results-revision.md). No task depends on an unimplemented future Epic to meet its stated exit.

## Ordered tasks

| Order | Task | Outcome area | Dependency |
| --- | --- | --- | --- |
| 1 | [TASK-009-01](../tasks/EPIC-009/TASK-009-01.md) | Complete validated scheduling and policy controls | EPIC-011 |
| 2 | [TASK-009-02](../tasks/EPIC-009/TASK-009-02.md) | Implement durable schedules and missed-run coalescing | TASK-009-01 |
| 3 | [TASK-009-03](../tasks/EPIC-009/TASK-009-03.md) | Enforce per-run budgets and uncertain-outcome accounting | TASK-009-02 |
| 4 | [TASK-009-04](../tasks/EPIC-009/TASK-009-04.md) | Enforce current restrictions during running jobs | TASK-009-03 |
| 5 | [TASK-009-05](../tasks/EPIC-009/TASK-009-05.md) | Implement explicitly enabled retention execution | TASK-009-04 |
| 6 | [TASK-009-06](../tasks/EPIC-009/TASK-009-06.md) | Verify unattended operation and close Stage C gate | TASK-009-05 |

Task IDs remain stable; use the explicit order and dependencies. Task count follows coherent outcomes, not a fixed per-Epic quota.

## Exit gate

**Configured schedules, coalescing, budgets and retention run without desktop presence. Attempts remain accounted under cancellation/orphan uncertainty; current restrictions, source/read/backup pins and restore safety stay enforced.**

Every task listed in completion_requires must be done and reviewed under the shared definition of done. Record actual evidence with the canonical pass/fail/blocked/not_run status. Required failures or not-run checks prevent completion; a future Epic is not evidence for this exit.

## Acceptance contribution

C09, M04, M05, M06, M07, M09, M11, M12, M13, M20. See [traceability](../testing/traceability.md) and the task-specific supplemental cases. Contribution does not certify an unexercised full scenario. Knowledge-related gates use [knowledge quality](../testing/knowledge-quality.md).

## Handoff

Stage C operation/recovery evidence and complete effective policy/defaults ready for final distribution regression. Use the [Epic gate template](../templates/epic-gate.md) as an index to actual artifacts and identify the exact next task.

## Canonical Outcomes

This section promotes the sole-consumer execution dossier's durable Stage C
integration map and supersedes the pre-closeout member progress checkpoint.
All six ordered member Tasks (`TASK-009-01` through `TASK-009-06`) have
verified local completion commits and native handoffs closing all 18 original
Task assertions (`T-009-01-01` through `T-009-06-03`) through the verified
six-member assembled commit `af3b9e1b1ea0b53433c718dc8f197c665be34782`
(`sha256:8a7b11fd30d48848df01c530fbea0936d091e380f397db40dcea76f61bc44368`).
This exact closeout diff records Master's overall approval for bounded Stage C
completion; the [Stage C operation/recovery gate](../testing/unattended-operation.md)
indexes the assembled evidence, C1 Canonical Common (`2h 39m 09.458s` /
`9,549,458` ms, `1,668` Go and `379` Python including `118/118` E2E) exact
applicability, preserved historical negatives, and qualification limits.
Original requirements, assertions, and supplemental owners remain authoritative;
approved sole-consumer retirement of the temporary execution dossier removes no
requirement and creates no second acceptance engine.

| Member, commit and original assertions | Delivered handoff and canonical evidence |
| --- | --- |
| [TASK-009-01](../tasks/EPIC-009/TASK-009-01.md) (`f4235b6725c8c09c52286dd05b37dc57d3bfcd3a`), `T-009-01-01`–`03` | Validated library/project schedule, override reset-to-inherit (`schedule: null`), action-category, budget and retention controls, YAML/JSON CLI round-trips, `retainBackups` `auto_purge_enabled` guard: [configuration](../contracts/configuration.md), [HTTP API](../contracts/http-api.md), [CLI](../contracts/cli.md), [schema registry](../contracts/schema-registry.md), [screens](../ui/screens.md), [flows](../ui/flows.md), [scheduled configuration evidence](../testing/scheduled-configuration.md) |
| [TASK-009-02](../tasks/EPIC-009/TASK-009-02.md) (`e46dd6ae4a4df70e2bd5e2a568a5509a6b9eb42c`), `T-009-02-01`–`03` | Durable `maintenance_schedules` and `schedule_occurrences` persistence (schema rev 28), 5-field cron + IANA timezone/DST evaluation, interval basis advancement, `coalesce_one` missed-run coalescing, equivalent active-scope deduplication, unchecked-window reporting, manual continuation: [jobs/events](../contracts/jobs-events.md), [data model](../data-model.md), [observability](../operations/observability.md), [scheduled configuration evidence](../testing/scheduled-configuration.md#task-009-02-durable-schedules-and-missed-run-coalescing) |
| [TASK-009-03](../tasks/EPIC-009/TASK-009-03.md) (`cd2e3b31bb9ea6428d65490c2da9369f75be0d18`), `T-009-03-01`–`03` | Three-lane `ProviderCoordinator` isolation (`X12`), library-wide dispatcher ceiling vs stricter run/project caps (`max_concurrent_ai_jobs`, `max_provider_attempts_per_run`, `max_run_seconds`), pre-dispatch budget reservations and separate accounting for dispatched attempts and retained orphans and independent orphan accounting, honest unknown quota and incomplete semantic coverage without billing/provider fallback, `reconcile_only` settlement: [AI adapter](../contracts/ai-adapter.md), [contract cases](../testing/contract-cases.md), [scan AI budget evidence](../testing/scan-ai-budgets.md) |
| [TASK-009-04](../tasks/EPIC-009/TASK-009-04.md) (`fc584790e668b3f7c69b24fa3e92df9e8f459426`), `T-009-04-01`–`03` | Stable single-owner principal and action-time current-policy/source/lifecycle rechecks (`GuardProvider`, `ResolveCurrentScanPolicy`, `RecordScanPolicyAudit`), no retroactive expansion or auto-applying prior proposals (`FenceFindingAutoDraft`), unfenced stop-intent handoff (`authority_revoked` vs `cancelled`), stale target/lease rejection and protected-restore job classification (`X12`, `X13`): [source access](../contracts/source-access.md), [security](../operations/security.md), [running-job restriction evidence](../testing/running-job-restrictions.md) |
| [TASK-009-05](../tasks/EPIC-009/TASK-009-05.md) (`891a718c7625012543e9b4df5c0084286cc722ac`), `T-009-05-01`–`03` | Explicitly enabled, owner-confirmed retention execution across `trash`, `backups`, `completed_job_detail`, and `diagnostic_data` (schema rev 29), dedicated daemon-owned `retention.Coordinator` separate from AI, clock-anomaly pause and receipt-backed reconciliation, descriptor-anchored guarded backup retirement custody, and explicit conservative guarded retention protecting all four `indefinite_protected` authoring/recovery tree classes (`X10`, `X13`, `X14`): [backup and recovery](../operations/backup-recovery.md), [local authoring](../contracts/local-authoring.md), [retention execution evidence](../testing/retention-execution.md) |
| [TASK-009-06](../tasks/EPIC-009/TASK-009-06.md) (`af3b9e1b1ea0b53433c718dc8f197c665be34782`), `T-009-06-01`–`03` | Assembled 4-phase Stage C unattended operation and genuinely older-backup protected restore E2E, active-SSE revocation, natural `60s` schedule + `SIGKILL` + `service_stopped` restart, all-lineage `execute_entry`/`sent` accounting, OS `dir_fd`/`cwd` isolation, X06 non-secret local orphan inventory/table, offline `restore review --choices --confirm`, safe post-review local draft publish, serial offline Chrome/Wails Pair B + real offline-daemon Chrome Notes + carried Pair A Settings (`unknown_impact: false`), and public/authenticated freshness coverage attribution (`X06`, `X10`, `X12`, `X13`, `X14`): [acceptance catalog](../testing/acceptance-catalog.md), [traceability](../testing/traceability.md), [unattended operation evidence](../testing/unattended-operation.md) |

### Promoted cross-task semantic and evidence boundaries

- **Schedules, overrides, DST and coalescing ([configuration](../contracts/configuration.md), [jobs/events](../contracts/jobs-events.md)):** Each project has one effective schedule inheriting library defaults when unset and overriding when explicitly configured (`schedule: null` resets to inherit) within library maintenance scope. Calendar schedules evaluate in the configured IANA timezone, skip nonexistent spring-forward local times, and never duplicate repeated fall-back wall times. Interval schedules advance from persisted `next_due_at`, coalesce stopped/sleeping gaps under `coalesce_one`, deduplicate equivalent active scopes, report unchecked windows, keep manual runs operational, and never keep idle provider processes running solely for schedule timers.
- **Budgets, isolation and mid-run restrictions ([AI adapter](../contracts/ai-adapter.md), [source access](../contracts/source-access.md), [security](../operations/security.md)):** Library-wide automatic dispatcher ceilings and stricter run/project limits isolate automatic maintenance from explicit owner `Ask`/`Create`/`Retry` actions. External provider attempts reserve counts transactionally before dispatch; orphan/unknown outcomes remain accounted independently of active worker slots and fenced by `attempt_generation` without billing/provider fallback. Action-time rechecks apply narrowed source/policy/lifecycle restrictions immediately and never retroactively widen captured scope or auto-apply prior proposals.
- **Explicit retention, clock safeguards and conservative authoring/recovery tree protection ([backup and recovery](../operations/backup-recovery.md), [local authoring](../contracts/local-authoring.md)):** Automatic retention applies only to the four canonical keys (`trash`, `backups`, `completed_job_detail`, `diagnostic_data`) under both a finite duration and owner-confirmed `auto_purge_enabled: true` (including backup-set retirement, superseding earlier opportunistic expiration prose), with forward clock-jump pause, backward-clock non-acceleration, and future-timestamp ineligibility. All four authoring/recovery tree classes — open/conflicted profile-local authoring roots, unresolved `Installing`/`Displaced` journal trees, private retained displaced trees, and physical prior storage trees retained across protected restore — remain `indefinite_protected` across every cleanup, GC, backup-expiry, and recovery path, with no generic authoring-root deletion.
- **Verification and qualification boundaries ([TESTING.md](../../TESTING.md), [verification profile](../testing/epic-harmony-verification-profile.md)):** The verified six-member assembly commit `af3b9e1b1ea0b53433c718dc8f197c665be34782` carries the full product audit and exact C1 Canonical Common (`2h 39m 09.458s` / `9,549,458` ms, `1,668` Go and `379` Python including `118/118` E2E) executable equivalence. All Stage C evidence retains its original qualifications: controlled Darwin host, offline controlled product provider and simulated peer, controlled headless Chrome and pinned Wails v3 beta28 harness, synthetic same-host exposure, zero live product-provider calls, zero Tailscale/physical-device/installer/release claims, and zero new public endpoints. Whole inherited acceptance scenarios earn only their separately recorded status.

### Next Epic handoff and dossier retirement

- **Next ordered work:** [EPIC-010: Integrated verification and distribution](EPIC-010.md) (`status: "planned"`), beginning with [TASK-010-01](../tasks/EPIC-010/TASK-010-01.md) through its own entry gate. This closeout activates neither `EPIC-010` nor `TASK-010-01`.
- **Approved sole-consumer retirement:** `EPIC-009` was the sole consumer of the temporary execution dossier (`docs/todo/TODO-EPIC-009-execution.md`). Its durable integration map is promoted here and to the canonical contract and testing owners above; only that temporary dossier and its active entry in [docs/todo/README.md](../todo/README.md) are retired under this closeout, leaving historical member records and private evidence in their existing custody.
