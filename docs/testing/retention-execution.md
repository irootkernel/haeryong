# Retention Execution Implementation and Verification (TASK-009-05)

**Scope:** Accepted bounded `TASK-009-05` member delivery implementing
explicitly enabled retention execution at SQLite schema revision 29 on base
`fc584790e668b3f7c69b24fa3e92df9e8f459426` (the verified completed
`TASK-009-04` completion commit), verified on exact C7 target
`sha256:21a1bf18f36ea1a8024c59fc2eff7d33e06cfecdf2adac9c83df6336b96d7a54`
(`1,450` matched inputs, empty Git index). Canonical `TASK-009-05` frontmatter
is `status: "done"` with all three observable assertions checked under
Coordinator delegated member acceptance after passing the full 5-stage C7
Canonical Common (`9,756,800` ms, `1,668` Go and `378` Python tests including
`117/117` E2E), strict current independent composition, and `6/6` original Task
Goal `achieved`. This post-acceptance factual record overlay receives separate
affected documentation checks without claiming a fresh backend common rerun.
This member is accepted under delegated authority and its local completion
commit and native handoff follow (neither is asserted as already performed);
`TASK-009-06`, Stage C exit, Master overall Epic acceptance, and release/
physical-device work keep their original ownership.

## Delivered behavior (C1 + C2 + C3 + C4 + C5 product; C6 + C7 test-only fixtures)

1. **Schema revision 29 and positive owner confirmation (`internal/adapters/sqlite/retention_schema.go`, `retention.go`, `retention_due.go`, `copies.go`, `internal/application/configuration/service.go`):**
   - Append-only migration 29 adds nullable `jobs.finished_at` and
     `events.created_at`, plus `retention_policy_confirmations`,
     `retention_state`, `retention_runs` (with unique partial index
     `retention_runs_single_active`), `retention_audit`, and four rev-29
     bounded-lookup indexes validated at startup by
     `validateRetentionDeclarations`:
     - `retention_audit_by_category_time(category, created_at DESC, audit_id DESC)`
     - `events_by_epoch_seq(stream_epoch, sequence)`
     - `object_pins_by_owner(owner_kind, owner_id, pin_id)` (covering index for
       positive and negative `owner_kind`/`owner_id` `EXISTS` checks and
       aligned with existing `ORDER BY pin_id ASC` keysets for
       `provider_attempt`, `provider_orphan`, `job_input`, and `job` pin
       cursors without temp sorting)
     - partial expression index
       `copy_sets_committed_retirement_due(json_extract(value,'$.Runtime'), json_extract(value,'$.LibraryID'), json_extract(value,'$.OwnerID'), <committedRetirementRetryKeyExpr>, set_id) WHERE kind='backup' AND stage IN ('expiring','retiring_custody')`,
       where `committedRetirementRetryKeyExpr` deterministically projects
       missing/blank retry stamps to `''`, valid canonical UTC RFC3339 /
       RFC3339Nano timestamps (verified via seconds-precision `strftime`
       calendar check with `'Z'` suffix preventing the `'now'` sentinel plus
       hour `<= 23` and 1..9 digit fraction checks) to fixed-width 9-digit
       nanosecond UTC (`YYYY-MM-DDTHH:MM:SS.NNNNNNNNNZ`), and unsupported,
       malformed, or impossible-calendar nonblank timestamps to `'~'` so they
       are excluded before `LIMIT`.
   - Legacy pre-29 rows retain `NULL` timestamps and are conservatively
     ineligible (`missing_timestamp`). Legacy confirmation backfill decodes
     authentic owner `operation_receipts` (`POST /api/v1/configuration/plans/<id>/commit`,
     `confirmed: true`) paired with existing `configuration_plans` and
     `config_revisions.actor == auth_owner.principal_id`. Out-of-band or
     unconfirmed revisions fail closed (`owner_confirmation_required`).
   - All direct terminal `jobs` writers (including `FinishJob`, `ConfirmStop`,
     `finishProviderStatusCarrier`, `scan.go`, and `search_work.go`) populate
     `jobs.finished_at` via the injected wall clock; `appendEvent` and
     `recoverLocalJobs` populate `events.created_at`.
   - The shared reverse-constructed prior-version teardown chain
     (`dropRetentionSchema` in `internal/adapters/sqlite/provider_migration_test.go`)
     explicitly drops all three rev-29 indexes attached to older retained tables
     (`copy_sets_committed_retirement_due`, `object_pins_by_owner`, and
     `events_by_epoch_seq`) before dropping rev-29 tables and columns so
     historical migration tests replay cleanly without weakening forward
     migration or startup DDL validation.
2. **Dedicated daemon-owned lifecycle coordinator, bounded scheduled admission, clock rollback safety, and dispatcher responsiveness (`internal/application/retention/`, `internal/adapters/sqlite/retention_due.go`, `internal/application/work/dispatcher.go`):**
   - Dedicated `retention.Coordinator` runs on `work.Dispatcher` via one
     nonblocking dispatcher-owned retention turn (`ScheduleRetention`,
     `ScheduleCommittedRetirements`, `ScheduleRetentionPoll`, `StopRetention`)
     so long backup verification/custody phases and off-writer scheduled due
     checks never block independent queued imports/seals/copies and drain
     cleanly before shutdown. `work.Dispatcher` runs `ScheduleRetentionPoll`
     after `WorkJobs` so polling never starves queued `retention_sweep` jobs,
     while keeping direct synchronous `Process`, `PollRetention`, and
     `PollCommittedRetirements` available for component tests; strictly
     separate from AI findings and provider lanes.
   - Scheduled admission (`AdmitSweep("scheduled")`) no longer runs full
     `CountRetentionEligibility` under `Store.Write` and `PollRetention`
     evaluates clock continuity in the single admission transaction rather than
     acquiring a redundant write lock. Instead, `ProbeRetentionDueWork`
     performs strict physical-row-bounded (`<= 16` default, `<= 32` max, `<= 8`
     per category step) non-`OR` keyset index seeks with zero `DISTINCT` or
     `TEMP B-TREE`, physical-index paging before stage/state/JSON filtering,
     rotating `CategoryIndex` fairness across skipped pages, single zero-budget
     EOF wrap, O(1) unique-index `purge_intents` check for Trash, and covering
     `object_pins_by_owner` seek (`probeDetailHoldAndPinSQL`) for job-pin
     checks. Exact `CountRetentionEligibility` remains untouched for public
     `GET /api/v1/retention/eligibility`.
   - For scheduled Trash candidates, the short probe transaction releases
     `Store.mu` before `Store.TrashCandidateBlockedReadOnly` opens an
     independent SQLite WAL `mode=ro` connection (avoiding `Store.db`'s
     `MaxOpenConns(1)` writer pool) off the dispatcher inline tick, followed by
     a short second `Store.Write` admission fence re-verifying clock continuity,
     exact probed `ConfigRevision`, exact runtime generation, active slot, and
     indexed `LifecycleDocument` lifecycle/age eligibility via shared
     `createRetentionRunTx`. Exact atomic `TrashPurgeBlocked` remains enforced
     at mutation time (`StartTimedTrashPurge`).
   - Repeated zero-mutation sweeps at an unchanged confirmed policy revision
     apply a bounded 4-category (`[4]bool`) `30s` `noProgressCooldown` so
     alternating protected candidates cannot defeat backoff while confirmed
     policy changes reset backoff immediately and genuine due work in other
     categories still admits.
   - `domain.Clock` separates pure wall-clock UTC (`WallNow().UTC().Round(0)`)
     from process monotonic elapsed time (`MonoNow()`). Forward wall jumps
     exceeding `15m` in-process or `24h` across restart pause automatic
     retention (`clock_anomaly_paused = 1`) and pause active sweeps until the
     owner explicitly reconciles via `POST /api/v1/retention/reconcile-clock`
     with mandatory `Idempotency-Key` (`HTTP 428` when absent). Because Go's
     monotonic clock can exclude host suspend/sleep time, a host suspend/resume
     longer than `15m` conservatively pauses automatic retention until owner
     confirmation.
   - In-memory `(prevWall, prevMono)` baselines never advance on anomaly
     detection, rolled-back `Store.Write` (`BeforeCommit` / commit failure), or
     `ReconcileClock` receipt replay; fresh `ReconcileClock` publishes the
     exact paired `(wallNow, monoNow)` committed inside its transaction.
   - Every mutating transaction enforces live clock continuity, active job
     generation/cancellation, and live confirmed policy (`fenceTx`), propagates
     audit/state write errors, breaks outer pagination loops on
     `category_indefinite`, and routes resumed `stage == "complete"` runs
     directly to guarded terminal settlement.
   - Restored sweeps are paused during `ProtectRestoredDatabase`
     (`restored_paused`), cannot be revived via `ReviewRecovery`, and are
     disposed to `cancelled` with audit `skipped`/`restored_non_revival`.
3. **Exact per-category execution and preservation:**
   - **`trash`:** Checks all 7 pre-admission blocker classes against
     `document_versions`, rechecks live confirmed policy, duration, and active
     run generation (`AttemptGeneration`), distinguishes ordinary
     `within_retention_window` from mid-sweep `duration_lengthened_ineligible`,
     uses a single-row CAS (`RowsAffected() == 1`), and shares
     `CommitLifecycle`'s job/scan fencing and `StartPurge`'s intent/job/
     permanent `purged_versions` reservation primitives.
   - **`backups`:** Removes opportunistic deletion from backup completion
     (`ProcessCopy`). `Coordinator` traverses owned backups via bounded 64-row
     set-ID pagination with per-item policy/clock fencing. `ExpireBackupSet`
     enforces Layer A private destination custody (rejecting symlinks,
     uncontrolled permissions, non-local FS, and Darwin `MNT_IGNORE_OWNERSHIP`),
     Tier 1→Tier 2→`Store.Write` lock ordering, 100% descriptor-anchored
     `openat`/`O_NOFOLLOW` fallback (newest-first discovery preserving at least
     one verified intact fallback `last_verified_backup`) and target
     verification (`verifyBackupAt`, also enforced in `VerifyBackup` and
     `admitRestoreInput` with fail-closed lock errors), post-verification clock
     re-sampling inside Step 3 `Store.Write`, atomic Step 3 audit attribution
     and typed `domain.BackupRetirementDecision` returning the exact deciding
     `ConfigRevision` and resampled wall time (`DecidedAt`) on guarded refusals
     and unauthorized halts (`finishHaltedAt`), no-replace atomic rename into
     `.<setID>.expiring` custody, `CustodyUnlinkStarted` checkpointing,
     partial-index-backed `DueCommittedBackupRetirements`
     (`dueCommittedBackupRetirementsSQL` / `dueCommittedBackupRetirementsEmptyNowSQL`
     seeking `copy_sets_committed_retirement_due` by exact authority prefix and
     nanosecond-precise chronological retry key before `LIMIT` with zero
     `TEMP B-TREE`, paired with parsed `time.Time` validation in
     `parseCanonicalUTCRetryAt` and fail-closed rejection of unsupported
     nonblank timestamps), cross-profile export/sidecar/cleanup overlap guards
     (`CheckCopyTargetOverlapPassive` with nonblocking
     `O_NONBLOCK`/`S_IFREG` FIFO protection + outside-SQLite
     `AcquireCopyTargetGuard`), Tier-1 `LOCK_EX` descriptor-anchored
     `AbandonCopy`, and same-runtime continuation (`ContinueBackupRetirement`)
     independent of sweep cancellation or later policy disablement.
   - **`completed_job_detail`:** Trims only producer-owned transient
     `stage_cursor` and `batch_trace` keys inside `retention_runs.cursor_json`
     of settled terminal sweeps, preserving unknown/preexisting keys and all
     unsettled/held/pinned jobs, receipts, and domain provenance.
   - **`diagnostic_data`:** Deletes only a contiguous zero-gap prefix of
     eligible non-null `events` (existing `Last-Event-ID` `trimmed_cursor`
     resync handles old cursors) and paginated eligible `retention_audit` rows
     (never starved by >128 protected rows) while retaining the newest entry
     per category and sharing `classifyRetentionAuditRow` with
     `CountRetentionEligibility`.
   - **Protected authoring and recovery trees (`indefinite_protected`):**
     `DiscoverProtectedTrees` inspects all four classes
     (`open_or_conflicted_authoring_roots`, `unresolved_install_journals`,
     `retained_displaced_trees`, `restore_prior_trees`) strictly outside
     `Store.mu` and never deletes them automatically.
4. **Ordinary owner HTTP, CLI, desktop facade, and shared UI surfaces:**
   - HTTP: `GET`/`HEAD` `/api/v1/status` (`retention` summary),
     `/api/v1/retention/eligibility`, `/api/v1/retention/audit` (closed query
     validation, `Haeryong-Passive-Read: 1` supported), and receipt-backed
     `POST /api/v1/retention/reconcile-clock` (`428` missing `Idempotency-Key`,
     returning closed `retention_reconcile_clock_result` with `disposed_runs`),
     all owner-only with workflow tokens denied (`403`).
   - CLI: `haeryong retention status|eligibility|audit|reconcile-clock`.
   - Desktop Wails facade & shared React UI (`/settings/retention`, regenerated
     `internal/webassets/dist` inputs digest `658999809b84`): closed native
     operations `retentionEligibility`, `retentionAudit` (passive-allowed), and
     `retentionReconcileClock`, parity-verified by
     `TestReaderNativeOperationsParity`, with explicit eligibility/audit error
     surfacing, separate `clockGeneration` busy guard, and
     principal/library-scoped `PendingClockReconcile` receipt recovery.
   - Browser and native Wails test fixtures (`check_settings_policy.py`/`.js`
     and `check_reader_native.py`) seed production clock-jump reason codes
     (`suspected_forward_clock_jump` and
     `suspected_forward_clock_jump_across_restart`).
5. **Bounded `GCLI05` test-only fixture hardening (C6, zero production product changes):**
   - `cmd/haeryong/main_test.go` extracts `cliTimeout(t, timeout, expected, args...)`
     while keeping `cli(t, expected, args...)` at its unchanged 10-second
     default for every other test caller.
   - `cmd/haeryong/drafts_test.go` gives only the first `GCLI05`
     `drafts replace` invocation a bounded 25-second caller timeout
     (`cliTimeout(t, 25*time.Second, 0, ...)`) and adds `defer GinkgoRecover()`
     plus typed HTTP status/body/context diagnostics on the test-local HTTP
     hijack handler, preserving actual post-commit TCP loss, removed-input
     exact replay, original ETag/revision validators, and single controlled
     generation invocation without retries or weakened assertions.
6. **Bounded E2E restart polling and direct P4 workflow-job denial assertions (C7, zero production/shared-helper/client changes):**
   - `tests/e2e/test_search_jobs.py`
     (`test_search_jobs_public_progress_restart_and_original_bytes`) replaces
     only the post-restart generic `product.job(...)` call with the
     scenario-local public polling loop (matching `tests/e2e/test_scans.py`),
     keeping the exact 90-second deadline, accepting `interrupted`, `queued`,
     and `running` while waiting on the same job ID, failing immediately on
     `failed`, `cancelled`, unexpected states, or timeout, requiring `completed`
     on the same job ID, and preserving every original SIGKILL/restart,
     generation/checkpoint, search, replay, immutable byte, and capability
     assertion.
   - `tests/e2e/test_maintenance_workflow.py`
     (`test_maintenance_T00905_public_retention_status_eligibility_audit_cli_and_guards`)
     binds the exact daemon-owned lifecycle sweep `job_id` from the observed
     timed Trash purge audit row, verifies owner `GET /api/v1/jobs/{id}`
     returns HTTP `200` (`kind == "lifecycle"`), verifies the same existing
     issued generation workflow credential holds `job.read` yet receives typed
     HTTP `404` `NOT_FOUND` on direct `GET /api/v1/jobs/{id}`, and verifies its
     permitted `GET /api/v1/jobs` (`200`) control omits that `job_id` while
     keeping retention-route `403` assertions separate and unchanged.

## Executed candidate verification, preserved prior outcomes, and limits

### Preserved historical C1, C2, C3, C4, C5, and C6 outcomes and independent panel judgments

- **C1 whole Common (exit `2`) and closeout observations:**
  - Prepare layer failed (`Legacy Go test entrypoint remains: internal/application/retention/retention_test.go` instead of `suite_test.go`).
  - Unflattened persistence layer was interrupted and recorded two query
    failures (`internal/application/query/copies_test.go:572` and
    `internal/application/query/copy_correction_test.go:245`, `CR1 G7`).
  - E2E recorded `116 passed / 1 failed`: `test_maintenance_T00905` failed at
    original line `1957` on a missing durable Trash purged-audit row.
  - Earlier C1 focused diagnostics also surfaced SQLite schema-8 fixture
    construction (`T00902-P1`), Foundation `T00905-P1`/`T00905-P3` failing
    under `noowners` `TMPDIR=/Volumes/RootKernel/tmp`, and Coordinator
    reproduction of C1 idle-sweep flooding and omitted `retention_audit`
    eligibility counts.
- **C2 exact terminal Common pass and independent C2 findings:**
  - C2's historical Canonical Common on its separate immutable isolated
    checkout **passed all five stages** (`prepare`, `unit`, `integration`,
    `persistence`, `e2e`; exit `0`; `1,659` selected Go specs = `232` unit +
    `103` integration + `1,324` persistence; `378` Python tests = `135` unit +
    `126` integration + `117` e2e including `T00905` E1 at item `87` in
    `39.1s`).
  - C2 selected positive evidence remained distinct by source state: C2
    selected E1 (`39.79s`), Coordinator current C2 Chrome (`44` cases,
    post-dispatcher-ownership adjustment, `507` / `1,008` source input hashes
    bound to C2), and Coordinator current C2 Wails (`15+10`,
    post-dispatcher-ownership adjustment, bound to C2), distinct from earlier
    pre-adjustment Writer Chrome/Wails receipts and C2 intermediate fixture
    failures.
  - Independent C2 product/evidence findings remained real despite the C2
    Common pass (`TE-T05-C2-E8`, `EE-T05-C2-R01`, `EE-T05-C2-R02`,
    `EEP-T05-02`, `EEP-T05-03`, nonblocking `N1`/`N2`; `TO1` closed `F-01..F-03`
    and targeted `F-04` and `TO2` closed `TO2-C1-F1..F5` while C2 Common had
    been pending).
- **C3 actual Common negatives, client acquisitions, and independent C3 panel verdicts:**
  - C3's official Canonical Common on its separate independently frozen clone
    finished its SQLite package with **`398` passed, `8` failed, `5` skipped by
    layer** among `406` selected specs: seven reverse-constructed migration
    specs (`T00804`, `T5QSQL01`, `C03R`, `GGEN01`,
    `TestReadySchemaTwoRecoveryIncludesExactImmutableCopies`,
    `TestConfigurationSchemaFourUpgradePreservesReferencesSessionsAndRecovery`,
    and `SC10 schema8 recovery and postings`) failed directly on
    `SQL logic error: index events_by_epoch_seq already exists (1)`, and `C15`
    (`populated schema-6 upgrade to schema 7`) failed because the expected
    failure-injection error did not occur due to that same leftover index.
  - Separate disposable C3-preimage test-only probes passed `12/12` and the
    disjoint later `4/4` failures (including `C15` reaching its original
    interruption check); both remained distinct from snapshot negatives and
    were not a repaired whole gate.
  - C3 client acquisitions: first parallel C3 Chrome (`D2`) and native Wails
    (`scheduler-banner`) attempts failed; separate serial exact current C3
    Chrome (`44` cases) and Wails (`15+10`) admissions both passed (preserved
    distinctly from the initial parallel failures).
  - C3 selected E1 passed (`1 passed, 6 deselected` in `46.59s`), alongside
    preserved C3 intermediate Writer failures. Independent C3 panel returned
    `rework` (`12 unmet / 12 unverified`: `TE` `TE-T05-C3-F1` unmet; `TO1`
    `F-04`/`F-05` unmet; `TO2` `TO2-C3-F1` unmet and `TO2-C3-N1` informational;
    `EE` `EE-T05-C1-R04`, `EE-T05-C2-R01`, `EE-T05-C3-R01`, `EE-T05-C3-R02`
    unmet while `EEP-T05-01..04`, `EE-T05-C2-R02`, and `TE-T05-C2-E8` were met
    within their assessed slices).
- **C4 exact negative Common, diagnostic probes, and independent C4 panel verdicts:**
  - C4's official Canonical Common on its separate independently frozen clone
    completed its SQLite persistence suite at **`406` passed, `1` failed, `5`
    skipped by layer** among `407` selected specs:
    `TestScanAISevereHistoryBoundedChildCancelAndPinRelease_T00903_P7`
    (`scan_test.go:9088`) failed because SQLite chose the two-column
    `object_pins_by_owner(owner_kind, owner_id)` index for two existing
    `ORDER BY pin_id ASC` release queries and materialized
    `USE TEMP B-TREE FOR ORDER BY`.
  - Read-only diagnostics established: (a) extending `object_pins_by_owner` to
    `(owner_kind, owner_id, pin_id)` passed `3/3` (`T00903_P7`, `T00905-DUE-1`,
    `T00905-DUE-3`) on a diagnostic overlay, and (b) synthetic SQLite
    evaluation of C4's variable-width RFC3339Nano lexical comparison returned a
    later `+1ns` retry at whole-second `now` and excluded `.1Z` at later
    `.100001Z`.
  - Earlier C4 intermediate Writer negative (`T00905-DUE-3` literal `<expr><=?`
    vs measured Go-driver `<expr><?)` in the 38-spec run where `37/38` passed)
    remains preserved.
  - Independent C4 affected-assessment panel returned `rework` (`13 unmet` /
    `11 unverified` across scoped criteria): `TE` (`3 unmet, 12 unverified`,
    `TE-T05-C4-F1` unmet); `TO1` (`5 unmet, 19 unverified`, `F-01..F-03` &
    `F-05` met, `F-04` & `F-06` unmet); `TO2` (`11 unmet, 7 unverified`,
    `TO2-C4-F1` unmet, `TO2-C4-N1` informational refreshed in C5,
    `TO2-C3-F1`/`N1` and `TO2-C1-F1..F5` informational); `EE` (`10 unmet, 1
    unverified`, `EE-T05-C1-R04`, `EE-T05-C4-R01`, and `EE-T05-C4-R02` unmet,
    while `EE-T05-C1-R01..R03`, `EE-T05-C1-R05`, `EE-T05-C2-R01..R02`,
    `EE-T05-C3-R01..R02`, `EEP-T05-01..04`, and `TE-T05-C2-E8` were met within
    their assessed slices).
- **C5 actual CLI negative, diagnostics, and independent C5 panel verdicts:**
  - C5's official Canonical Common on its separate frozen clone ran the CLI
    persistence group (`57` cases selected): `GCLI05` first draft replacement
    failed with CLI exit `-1` and HTTP recorder status `503` (handler `503`
    assertion occurred `2.196ms` after the CLI assertion; the captured original
    record did not retain the typed HTTP response body or request-context
    reason, and its spontaneous cause remains unproven).
  - Kept strictly distinct from official C5 persistence, separate focused and
    same-seed (`1795425988`) diagnostics on unchanged C5 product completed
    `GCLI05` with initial draft `ready`/revision `2` and first `PATCH 200`;
    the same-seed diagnostic's three independent failures
    (`TestActualCLISourcesApproveLostCommitResponseResumes` and two `AWR01`
    signed-generation checks) occurred on a symlinked default macOS temporary
    path, and all four selected cases passed with canonical physical `TMPDIR`
    (those three cases also passed in official C5).
  - A controlled 11-second test-only first `PATCH` hold A/B diagnostic on
    frozen C5 reproduced the observed mechanism: the original 10-second CLI
    harness limit produced `context deadline exceeded`, child status `-1`,
    canceled request context, and `503` (`SERVICE_RECOVERING`), whereas a
    scoped 25-second limit on only the first replace caller completed
    `HTTP 200`, physical post-commit TCP loss, exact removed-input replay,
    original ETag/revision checks, and one generation invocation (proving the
    failure mechanism and test-only resilience without proving the original
    spontaneous slowdown).
  - Earlier C5 intermediate diagnostic (`2026-02-31` invalid-calendar `LIMIT 8`
    slot consumption and SQLite `'now'` sentinel resolved by `strftime` with
    trailing `'Z'`) and C5 focused passes (`3/3` `T00903_P7`/`DUE-1`/`DUE-3`
    in `13.313s`, `33/33` SQLite migrations/persistence in `109.157s`,
    `T00905-P3` in `15.065s`, `T00905-DAEMON-1` in `9.277s`) remain preserved
    with exact C5 production bytes unchanged in C6.
  - Independent C5 affected-assessment panel returned `rework` (`3 unmet` /
    `21 unverified` across scoped criteria): `TE` (`2 unmet, 13 unverified`,
    `TE-T05-C5-G1` unmet); `TO1` (`0 unmet, 24 unverified`, `F-01..F-03`,
    `F-05`, `F-06` met and `F-04`/`F-07` unmet); `TO2` (`0 unmet, 14
    unverified`, `TO2-C5-N1` informational); `EE` (`3 unmet, 1 unverified`,
    marking `EE-T05-C1-R01..R05`, `EE-T05-C2-R01..R02`, `EE-T05-C3-R01..R02`,
    `EE-T05-C4-R01..R02`, `EEP-T05-01..04`, and `TE-T05-C2-E8` all met while
    `F-04` and `EE-T05-C5-R01` remained unmet).
- **C6 actual Common result, diagnostic probes, and independent C6 panel verdicts:**
  - C6's official Canonical Common on its separate frozen clone passed
    `prepare`, `unit` (`232` Go + `135` Python), `integration` (`103` Go +
    `126` Python), and `persistence` (`1,333` Go, including `GCLI05`,
    `T00903_P7`, and `DUE-1..3`), and completed `e2e` at **`116` passed and `1`
    failed** (exit `2`; `T00905` E1 passed).
  - The sole failure was inherited E2E `#115`
    (`tests/e2e/test_search_jobs.py::test_search_jobs_public_progress_restart_and_original_bytes`,
    `33.9s`): after actual `SIGKILL`, distinct startup, increased
    `attempt_generation`, and nondecreasing `pages_done`, the next public read
    inside the generic `Product.job` helper observed legitimate startup
    recovery state `interrupted` and aborted with
    `AssertionError: job ended interrupted` before observing continuation.
  - Kept strictly distinct from official C6 Common, a separate C6 live-daemon
    probe changing only post-restart scenario polling observed `interrupted` at
    generation `3` (page `1`), then `running`, then `completed` at generation
    `4` (page `80`), with all original search, replay, and immutable byte
    assertions passing; an unchanged focused run also passed without promoting
    official C6 Common.
  - Kept strictly distinct from official C6 E1, a separate exact-C6 scratch
    observation bound the real timed Trash purge audit `job_id` and verified
    owner `GET /api/v1/jobs/{id}` `200` (`lifecycle`), generation workflow
    credential (`job.read`) `GET /api/v1/jobs/{id}` typed `404` `NOT_FOUND`,
    and permitted `GET /api/v1/jobs` (`200`) omitting that `job_id`.
  - Earlier C6 focused checks (`go vet ./cmd/haeryong`, `9/9` `GCLI05` +
    `T4R3CLI*` in `38.541s`) remain preserved, and C6's test-only/doc changes
    preserved the applicable C5 Chrome (`44`) and Wails (`15+10`) product and
    driver inputs.
  - Independent C6 affected-assessment panel returned `rework` (`7 unmet`,
    `8 unverified`, `9 met` across scoped criteria): `TE` (`2 unmet, 8
    unverified`, `TE-T05-C6-G1` & `F-04` unmet); `TO1` (`4 unmet, 9 unverified`,
    `F-08` & `F-04` unmet); `TO2` (`7 unmet, 2 unverified`, `TO2-C6-F1`,
    `TO2-C6-F2`, `TO2-C1-F5`, `TE-T05-C1-E5`, and `F-04` unmet); `EE`
    (`3 unmet, 1 unverified`, `EE-T05-C6-R01`, `TE-T05-C1-E5`, and `F-04`
    unmet while all earlier `EE-T05-C1..C5` and `EEP-T05-01..04` findings
    remained met).

### C7 passing focused, full Canonical Common, independent composition, and acceptance verification

All checks below ran offline with zero live AI product-provider calls and zero
physical-device execution:

| Check | Command / Scope | Observed Result |
| --- | --- | --- |
| Selected E2E search-restart and `T00905` retention P4 cases (focused run, unique physical `/tmp`) | `pytest -x -vv --strict-config --strict-markers -W error tests/e2e/test_search_jobs.py::test_search_jobs_public_progress_restart_and_original_bytes tests/e2e/test_maintenance_workflow.py::test_maintenance_T00905_public_retention_status_eligibility_audit_cli_and_guards` | Exit `0` (`2 passed` in `87.48s`: search restart polls through legitimate recovery states to `completed` on the same job ID with all 80 pages/81 files/search/replay/byte checks passing; `T00905` E1 verifies owner `200` `lifecycle` job, generation workflow credential with `job.read` receiving typed `404` `NOT_FOUND` on direct lookup, permitted `200` jobs list omitting that ID, and separate retention-route `403`s plus all original E1 assertions) |
| Full 5-stage Canonical Common (`make test KEEP_GOING=1` on exact frozen C7 `sha256:21a1bf18f36ea1a8024c59fc2eff7d33e06cfecdf2adac9c83df6336b96d7a54`) | Complete `prepare`, `unit`, `integration`, `persistence`, and `e2e` stages on frozen C7 (`1,450` matched inputs, empty index) | **Exit `0`** (`passed` in `9,756,800` ms across all five stages: **`1,668` selected Go specs** = `232` unit + `103` integration + `1,333` persistence; **`378` Python tests** = `135` unit + `126` integration + **`117/117` E2E**, including retention E1 `#87` with actual owner/scoped workflow `job.read` visibility and fixed restarted search `#115`) |
| Applicable controlled UI clients (unchanged product and driver inputs carried from C5 serial acquisitions) | Controlled Headless Chrome (`check_settings_policy.py`, `44` cases) and offline Native Wails (`check_reader_native.py --stages settings`, `15+10`) | Passed (serial exact C5 receipts; C6/C7 touched only CLI/E2E tests and docs, leaving product and controlled client inputs byte-identical) |
| Independent affected assessments, current composition & original Goal | Four C7 affected reports (`TE`, `TO1`, `TO2`, `EE`), strict current independent composition, independent 6-criterion original Task Goal evaluation, and Coordinator delegated member acceptance | Zero due unmet/unverified items, strict current composition ready, original `6/6` Task Goal **`achieved`**, and bounded `TASK-009-05` member accepted under delegated authority |
| Post-acceptance factual record overlay & manifest | Record-only edits (`AGENTS.md`, `TESTING.md`, `docs/README.md`, `docs/roadmap.md`, `docs/tasks/README.md`, `docs/tasks/EPIC-009/TASK-009-05.md`, `docs/testing/retention-execution.md`, regenerated `docs/MANIFEST.md` with `222` entries) | Manifest regenerated from the record checkout; Coordinator runs affected docs-integrity validation and candidate readback on this overlay without repeating the already-passed C7 backend Common |

### Qualification limits and remaining ownership

- **Delegated acceptance vs commit and handoff:** This member is accepted under
  Coordinator delegated `EPIC-009` authority (`status: "done"` with
  `T-009-05-01..03` checked), and its local completion commit and native
  handoff follow (neither is asserted as already performed in this record).
- **Retained separate owners:** `TASK-009-06`, Stage C exit, Master overall
  `EPIC-009` acceptance, and release/physical-device work keep their original
  ownership.
- **Controlled execution boundaries:** `T00905-DAEMON-1` and `T00905-DAEMON-2`
  execute the originating sweep and fault setup on the real in-process
  `Store`/coordinator fixture and execute continuation via unmodified
  `cmd/haeryong` startup on the same persisted runtime; explicit production
  daemon stop/restart observations remain separate where executed. Earlier
  C1–C6 negative Common runs and diagnostics remain preserved on their own
  frozen sources and are not overwritten by the passing C7 gate.
- No live product AI provider calls, no remote CI execution, and no physical
  Android/iOS/remote-device tests were run.
