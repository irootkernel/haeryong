# Scheduled configuration and policy controls

**Task:** [TASK-009-01](../tasks/EPIC-009/TASK-009-01.md)
**Implementation status:** done
**Evidence status:** pass (bounded Task01 focused, E2E, controlled headless Chrome `v10`, native Wails `v3` on `C1`–`C4` source, and corrected canonical `make test` common gate pass with `1,613/1,613` Go and `372/372` Python cases on the `fixture05` product/test source; all four current independent `TE`/`TO`/`EE` confirmations pass `15/15` scoped criteria with `0` gaps while preserving all 18 historical assessment reports and original `rework`/`inconclusive` states; Coordinator product review and delegated member acceptance recorded; normal completion commit and native finalization follow)
**Source revision:** candidate on base `bd2b9f930f9485c08138807567a233188123dbe4`
**Environment/toolchain:** macOS Darwin arm64, parent PATH Go 1.27.4 for direct `go test` and child driver builds (cached Go 1.27.1 `gofmt` via `tests/run_checks.py:select_go_toolchain("1.27.1")` with `GOTOOLCHAIN=local`, `GOPROXY=off`, `GOSUMDB=off`), `.venv/bin/python` (Python 3.14.6), Node 26 / TypeScript 7 / Vite 8, local headless Chrome (`playwright-cli`) and pinned Wails v3 native harness (`spikes/viewer/desktop`)
**Implementer / independent reviewer:** Task01 Writer / independent `TE`, two `TO` and `EE` reviewers (`15/15` scoped criteria met, `0` unknown; all 18 original/intermediate reports and `rework`/`inconclusive` first-view states preserved) and Coordinator product review + delegated member acceptance recorded

## Actual outcome

`TASK-009-01` completes validated scheduling, per-category action policy and
retention configuration through one revisioned configuration authority across
HTTP, CLI, shared browser and native Wails clients without a SQLite schema
migration (remaining at schema revision 27) and without starting background
scheduler execution (`TASK-009-02`) or automated trash/detail/diagnostic purge
workers (`TASK-009-05`):

1. **Schedule validation, mode-change merge and reset-to-inherit (`EEP-T01-01`):**
   - `internal/application/configuration/validator.go` (`Merge`, `mergeSchedule`,
     `mergeProjectMaintenance`, `mergeProjectEntry`) clears inherited
     opposite-mode fields (`interval_seconds` vs `cron`) when `schedule.mode`
     changes between `manual`, `interval` and `calendar` without requiring the
     caller to repeat `null` for the old mode's field, while preserving strict
     rejection (`400 INVALID_REQUEST`) when a single request supplies explicit
     conflicting schedule fields, `timezone: "Local"`, 6-field cron expressions,
     or `interval_seconds < 60`.
   - Submitting `projects.<id>.maintenance.schedule: null` in a project-scoped
     or library-scoped `POST /api/v1/configuration/plans` request is accepted
     as the explicit reset-to-inherit operation (`normalized_changes` retains
     `"schedule": null` for preview inspection) and deletes the `"schedule"` key
     from `projects.<id>.maintenance` during `Merge` so persisted configuration
     omits `projects.<id>.maintenance.schedule` and dynamically inherits library
     schedule changes while preserving sibling project overrides (`depth`,
     budgets, `auto_apply`, `content_generation`, `sources`). A no-op reset on a
     project without prior overrides does not create empty `maintenance` or
     `projects.<id>` maps (`Q2`), and root `/maintenance/schedule: null` is
     rejected with `400 INVALID_REQUEST`.
   - `internal/application/scan/policy.go` (`ResolveEffectivePolicy`) resolves
     effective library vs per-project schedule (`Schedule` and
     `ScheduleOverridden` on `domain.ScanPolicySnapshot`) while zeroing schedule
     fields inside `ComputeAuthorizedScopeHash` so manual scan scope hashes stay
     invariant.
2. **Registered project validation and honest impact/scheduler reporting:**
   - `internal/application/configuration/service.go` (`validateRegisteredProjects`)
     verifies at both `Plan()` and `Commit()` that every project ID referenced in
     `changes["projects"]`, `next["projects"]`, root `maintenance.project_ids`
     and `projects.<id>.maintenance.project_ids` is a registered project in
     storage, while keeping empty `selected_projects` (`project_ids: []`) valid
     so manual scans remain usable.
   - `Plan()` populates `impact.maintenance_schedule`
     (`effective_timing: "saved_inactive_until_scheduler_enabled"`,
     `scheduler_available: false`, `reason: "feature_not_ready"`),
     `impact.maintenance_policy` (`effective_timing: "next_job_or_phase_boundary"`),
     and `impact.retention` (`effective_timing: "next_eligible_lifecycle_check"`,
     `auto_purge_enabled`, `duration_reduced`, `purge_enablement_changed` and
     informational nullable `last_verified_backup_at` excluded from commit
     staleness).
3. **Retention duration vs `auto_purge_enabled` separation and `retainBackups` guard (`T-009-01-03`):**
   - `internal/adapters/foundation/copy_retention.go` (`retainBackups`) checks
     both `retention.backups` and `retention.auto_purge_enabled`, returning
     without deleting any completed backup set whenever `auto_purge_enabled` is
     `false`.
   - Zero/negative/unitless durations (`0`, `0s`, `0d`, `-5d`, `30`) are rejected
     across backend and frontend validators; `network.remote_enabled` remains
     independent; and package/supplied `--metadata` files containing
     configuration or retention keys are rejected with `PACKAGE_INVALID` (`422`
     / CLI exit `2` `INVALID_INPUT`) without altering active configuration.
4. **Shared Settings UI (`/settings/maintenance` and `/settings/retention`), `CORR-T01-RESULT-01` alignment and compiled assets:**
   - `frontend/src/app/screens/action-policy-state.ts`,
     `frontend/src/app/screens/action-policy.tsx`,
     `frontend/src/app/screens/retention-policy-state.ts`,
     `frontend/src/app/screens/retention-policy.tsx`,
     `frontend/src/client/source-write-intents.ts` and
     `frontend/src/app/shell.tsx` expose library and per-project schedule,
     inheritance reset (**서재 기본 일정 상속으로 복귀**), scope, depth, budgets,
     all four `auto_apply` categories (`disabled`, `propose`, `auto`),
     `content_generation` (`disabled`, `propose`, `draft`), honest scheduler
     status banner (`feature_not_ready`), and retention duration vs
     `auto_purge_enabled` controls.
   - **Per-project depth/budget override honesty (`C1`) and effective policy parity (`C2`):**
     `effectiveMaintenancePolicy` resolves per-project `depth` as an explicit
     override matching `internal/application/scan/policy.go:ResolveEffectivePolicy`
     without clamping by a library depth ceiling, while clamping per-project
     budgets and action categories by library ceilings. On
     `/settings/maintenance?project=<id>`, the UI renders effective schedule,
     library scheduled-scope membership (`project-effective-scope` /
     `project-in-library-scope`), effective depth (`project-effective-depth`)
     and effective work budgets (`project-effective-budgets`). Because the
     existing configuration merge contract omits non-nullable override deletion,
     `ActionPolicyDraft` tracks `baselineHadDepthOverride` and
     `baselineHadBudgetsOverride`: unsaved depth/budget override selections can
     be unchecked before commit, whereas already-persisted depth/budget overrides
     lock their override checkboxes (`disabled`) with an explicit explanation
     that persisted depth/budget overrides can be modified within bounds but not
     removed, and `actionPolicyChanges` rejects unchecking a persisted
     depth/budget override. Pre-existing EPIC-008 behavior where a project-scope
     UI save materializes all four `auto_apply` categories and
     `content_generation` is retained without expanding the configuration reset
     contract (`TE-R5`).
   - **Initial-read `S07` Retry, stale `409`/`412` plan invalidation, SPA remount receipt recovery (`C3`), and dirty-baseline / edit-intent / recovery-intent reconciliation (`D1` / `D2` / `D3`):**
     Both Settings screens hide editable defaults on initial load failure (`S07`)
     until an explicit Retry (`현재 구성 다시 읽기 (입력 유지)`) succeeds; disable
     the manual reload button while an uncertain write is `pending`; clear stale
     `plan` and `confirmed` on `409`/`412` commit or preview conflicts while
     preserving local `draft` input; and store/hydrate the draft across SPA
     screen remounts (`actionPolicyDraftFromPlan` and
     `retentionPolicyDraftFromPlan`) so clicking **동일 요청 결과 확인**
     (`recover()`) reconciles via `GET /api/v1/operations/{id}` with the exact
     original `operation_id` and produces one durable effect with zero repeat
     POST. (Controller-owned `SourceWriteIntents` are in-memory across SPA route
     remounts; a full browser document reload resets in-memory controller state,
     while the manual reload button re-fetches `/api/v1/configuration` while
     preserving dirty local input.) In `ActionPolicySettings`, both manual Reload
     (`load(false)`) and passive invalidation refresh (`useReviewInvalidation`)
     reconcile dirty project drafts against a newer `ConfigurationView` via
     `reconcileActionPolicyDraft` using explicit `scheduleEdited`, `depthEdited`
     and `budgetsEdited` flags as the single source of group-local edit intent
     (initialized to `false` on load, set to `true` by direct UI edits or
     explicit schedule reset, cleared to `false` when an unsaved override is
     unchecked, and preserved from `intent.draft` when `recover()` reconstructs
     a recovered preview via `actionPolicyDraftFromPlan(currentView, recoveredPlan, projectId, intent.draft)` while keeping normalized plan values unchanged and retaining key-based inference only as the absent-origin fallback since `preview()` always stores `intent.draft`): unedited groups (`!scheduleEdited`, `!depthEdited`,
     `!budgetsEdited`) follow the refreshed server baseline whether a remote
     peer newly added, modified or removed/reset an override (preventing
     unchecked+disabled traps, unrequested `schedule: null` generation and
     stale override re-submission under unrelated dirty edits or after preview
     receipt recovery + `409` + Reload), while locally edited groups and genuine
     explicit owner schedule resets are preserved.
     Pre-existing full-form local-input preservation for library-scope
     maintenance and retention drafts is retained (`TE-D1-N1`).
   - `internal/webassets/dist` is regenerated and verified via
     `python3 -B frontend/check_build.py` (inputs digest `d44206d91853`).

## Case evidence

| Task-local / inherited / supplemental case | Fixture or exact source target | Expected observable | Command or procedure | Actual result | Evidence location |
| --- | --- | --- | --- | --- | --- |
| `T-009-01-01` / `M11` / `EEP-T01-01` (unit validator & service) | `internal/application/configuration/validator_test.go`, `service_test.go`, `internal/application/scan/policy_test.go` | Mode-change schedule merge clears inherited opposite-mode fields; explicit conflicting fields and root `schedule: null` fail; project `schedule: null` deletes `schedule` key on merge and restores library inheritance; no-op reset creates no empty project/maintenance map; registered project IDs validated; retention impact computed | `go test -race ./internal/application/configuration/... ./internal/application/scan/... ./internal/application/import/... -ginkgo.focus="TestScheduleOverrideMergeResetAndRetentionActionValidation\|TestRetentionImpactAndRegisteredProjectValidation\|TestJSONYAMLShareStrictEffectiveValidator\|resolves effective library and per-project schedule"` | `pass` (3 suites, 4 focused specs, 0 failures) | `validator_test.go:139`, `service_test.go:11`, `policy_test.go:94` |
| `T-009-01-03` / `M13` (`retainBackups` persistence guard & `query` retention fixtures) | `internal/adapters/foundation/copy_correction_test.go`, `internal/application/query/copy_correction_test.go`, `internal/application/query/copies_test.go` | Aging a completed backup set past `retention.backups: "1s"` while `retention.auto_purge_enabled: false` and creating a second backup preserves the first backup directory and `complete` stage; explicit `auto_purge_enabled: true` in the three `query` backup-retention fixtures exercises `retention_verify` dispatcher drain (`CR1 G7`), restored-origin ownership refusal (`CR1 G6`) and verify-lock/default/expiry retention | `GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off go test -v -race ./internal/application/query/... -ginkgo.v -ginkgo.focus="CR1 G7 actual dispatcher advances real queued work throughout long phases and drains before exit\|CR1 G6 restored complete rows cannot delete origin backups\|Copies whole-set retention honors actual verify use and indefinite default before expiring an older set" && GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off go test -v -race ./internal/adapters/foundation/... -ginkgo.v -ginkgo.focus="T-009-01-03 retainBackups"` | `pass` (3/3 `query` specs in 30.712s, 1/1 `foundation` spec in 3.558s, `Label("persistence")`) | `internal/adapters/foundation/copy_correction_test.go:150`, `internal/application/query/copy_correction_test.go:207,366`, `internal/application/query/copies_test.go:545` |
| Desktop `readerfacade` parity (`T-009-01-01..03`, `EEP-T01-01`) | `desktop/readerfacade/reader_test.go` | `serviceStatus` reports `scheduler: {available: false, reason: "feature_not_ready"}`; project schedule override, `schedule: null` reset-to-inherit and retention impact work identically through `ReaderService` | `(cd desktop && go test -race -run TestReaderTask0901 ./readerfacade/...)` | `pass` (1.433s) | `desktop/readerfacade/reader_test.go:2184` |
| Frontend state & build verification (`T-009-01-01..03`, `EEP-T01-01`, `C1`–`C3`, `D1`–`D3`) | `frontend/src/app/screens/action-policy-state.test.ts`, `retention-policy-state.test.ts`, `internal/webassets/dist` | TypeScript `--noEmit`, 44 Node test files (including `T00901` schedule mode switch, `schedule: null` reset, unclamped explicit project depth parity, budget ceiling clamp, locked persisted vs cancellable unsaved depth/budget overrides, `D3` `actionPolicyDraftFromPlan` origin-intent preservation across `schedule`/`depth`/`budgets` vs absent-origin fallback, `D1`/`D2` `reconcileActionPolicyDraft` per-group edit-intent reconciliation and retention grammar/summary) and byte-for-byte browser/native bundle verification pass | `.venv/bin/python -B frontend/check_build.py --regenerate && .venv/bin/python -B frontend/check_build.py` | `pass` (4 committed dist files, inputs digest `d44206d91853`) | `frontend/check_build.py` |
| Public E2E (`T-009-01-01..03`, `EEP-T01-01`, `M11` YAML/JSON round-trip & CLI `schedule: null` reset `C4`) | `tests/e2e/test_maintenance_workflow.py` (`test_maintenance_T00901_schedule_policy_retention_reset_and_cli_roundtrip`) | 18 invalid patches, duplicate JSON key, `412` stale plan revision and `409 STALE_PLAN` uncommitted stale plan rejected leaving prior config intact; manual scan completes with scheduler off; HTTP JSON project override -> `schedule: null` reset -> `GET /api/v1/operations/{id}` receipt check -> unrelated edit non-freezing; `--metadata` with retention keys rejected (`exit 2 INVALID_INPUT / PACKAGE_INVALID`) while in-directory file without `--metadata` is ordinary content; exported YAML parsed with `yaml.safe_load` and compared against `GET /api/v1/configuration`; CLI YAML project-scope (`--project <id>`) `schedule: null` reset + `config apply` and CLI JSON library-scope (`projects.<id>.maintenance.schedule: null`) `config import` + `config apply` with operation receipt checks, persisted `"schedule"` key absence, daemon restart persistence and post-restart library schedule update followed by the reset project | `.venv/bin/python -B -m pytest -q tests/e2e/test_maintenance_workflow.py -k T00901` | `pass` (1 passed in 32.66s) | `tests/e2e/test_maintenance_workflow.py:385` |
| Settings Chrome browser driver (`T-009-01-01..03`, `EEP-T01-01`, `C1`–`C3`, `D1`–`D3`) | `internal/adapters/http/auth/browser/check_settings_policy.py` and `.js` | Controlled local headless Chrome exercises `/settings/maintenance`, `/settings/maintenance?project=<id>` and `/settings/retention`: `S07` initial `503` load failure hiding editable controls + explicit Retry recovery on both screens; honest scheduler banner; non-default-Enter guard; library schedule commit; uncertain preview write (`PendingSourceWriteError`) + reload button disabled + SPA route remount + `recover()` reconciling original receipt once (`maintPlanPostCount: 1`); project scope readout of `inLibraryScope`, effective unclamped depth and clamped budgets; unsaved depth override toggle/cancel; `D1` dirty draft reconciled across competing owner commits adding new depth/schedule/budgets via passive refresh and manual Reload; locked persisted depth/budget override checkboxes after commit; `D2` existing persisted overrides followed across remote modification (passive refresh) and remote schedule removal (manual Reload) under content-only dirty input without re-sending stale schedule/depth/budgets in preview; `D3` project uncertain preview -> SPA remount -> `recover()` (`projPlanPostCount: 1`) -> peer schedule removal & depth change -> exact scoped `409 STALE_PLAN` on commit -> manual Reload -> preview payload following peer changes without stale schedule (while recovered untouched budget reconciliation is proven at the Node state level in `action-policy-state.test.ts`); `schedule: null` reset preserved across competing commit + dirty reload; zero-duration rejection; keyboard focus/Space/Enter retention commit; competing commit (`200`) + scoped `412` stale preview and scoped `409` stale commit invalidating stale plan/confirmation while preserving draft; uncertain retention commit + SPA remount + `recover()` reconciling original receipt with one durable revision increment (`retCommitPostCount: 1`); and `hasTouch: true` (`390x844`) mobile touchscreen `.tap()` preview/cancel/navigation (`retentionTouchCount: 2`, `totalTouchCount: 5`) | `.venv/bin/python -B internal/adapters/http/auth/browser/check_settings_policy.py --receipt <private-receipt>` | `pass` (35/35 cases, `expected_negatives: 5`, `unexpected_http: 0`, `unexpected_errors: 0`, `daemon_closed: true`) | `internal/adapters/http/auth/browser/check_settings_policy.py` |
| Native Wails `app,settings` harness (`T-009-01-01..03`, `EEP-T01-01`, `C1`/`C2`/`C4`) | `spikes/viewer/check_reader_native.py --stages app,settings` | Real compiled Wails App + tagged daemon exercises Reader `app` smoke and `/settings/maintenance` -> `/settings/maintenance?project=<id>` -> `/settings/retention` over the native bridge with zero JS owner credentials in `localStorage`, effective scope/budgets/unclamped depth, locked persisted depth/budget overrides, `schedule: null` reset, retention commit, actual daemon `stop()`/`start()` restart, and a second native App verifying post-restart library schedule inheritance, subsequent library schedule update (`2700`s) followed by the reset project, and persisted retention values (qualified on the `C1`–`C4` first-correction source; Go backend/native-bridge/daemon inputs remained unchanged in `D1`–`D3` and `fixture05`, and the shared-frontend `D1`–`D3` dirty-refresh and preview-recovery-intent paths were not re-executed in a new native Wails run) | `.venv/bin/python -B spikes/viewer/check_reader_native.py --stages app,settings --receipt <private-receipt>` | `pass` (2/2 stage cases, 13 pre-restart + 5 post-restart settings probe rows, `daemon_restarted: true`, `daemon_closed: true`, `inputs_unchanged: true`) | `spikes/viewer/check_reader_native.py:887` |
| Canonical full common gate (`make test`, `T-009-01-01..03`, `EEP-T01-01`, `M11`–`M13` configuration slice) | Full repository on the frozen `fixture05`-corrected product/test snapshot (base `bd2b9f930f9485c08138807567a233188123dbe4`, all `1,421` tracked/candidate input rows verified identical before launch and after terminal completion with empty Git index; separate factual documentation overlay verified by `docs-integrity` and `git diff --check` under `TESTING.md` record-only policy) | All 15 canonical `prepare`, `unit`, `integration`, `persistence` and `e2e` commands exit `0` (`timed_out: false`, `signal: null`), including the three restored `internal/application/query` backup-retention specs (`CR1 G7`, `CR1 G6`, whole-set retention) and `T-009-01-03 retainBackups` | `make test` | `pass` (`9,056,796` ms; `15/15` commands exit `0`; `1,613/1,613` selected Go `It` specs passed across `53` suite reports with `6` suite hooks separate and `0` failed/skipped/unexecuted; `372/372` Python testcases passed: `134` unit in `14.653s`, `125` integration in `22.351s`, `113` E2E in `4321.105s`; `1` post-terminal run/root marker process snapshot matched `0` residual processes) | `TESTING.md`, `tests/run_checks.py` |

## Historical failures, instrumentation repairs and qualifications

1. **Desktop test envelope unwrapping (`desktop/readerfacade/reader_test.go:2250`):**
   An initial assertion read `planRes["plan_id"]` directly instead of unwrapping
   `DecisionResult.Body` (`planRes["body"].(map[string]any)["plan_id"]`). Fixed
   in the test and verified passing (`1.433s`).
2. **Go layer label in `internal/adapters/foundation/copy_correction_test.go:150`:**
   Initially labelled `Label("unit")` in a package that uses real SQLite
   (`sqlite.New`); updated to `Label("persistence")` to satisfy
   `tests/run_checks.py:validate_layers()`.
3. **E2E protocol alignment (`tests/e2e/test_maintenance_workflow.py`):**
   Initial E2E iterations adjusted test-side protocol expectations to match
   existing product contracts (`body=dup_raw` in `Product.request`, HTTP `412`
   on stale plan `expected_config_revision`, HTTP `409 STALE_PLAN` on committing
   an uncommitted stale plan, `GET /api/v1/configuration` after `CommitView`,
   `normalized_changes` holding `"schedule": null` before merge, and
   `--metadata` pre-upload validation returning CLI exit `2` `INVALID_INPUT` /
   `PACKAGE_INVALID`). Per Coordinator/EE disposition, the test was also
   extended to parse exported YAML with `yaml.safe_load`, compare canonical
   values before and after restart, and exercise both YAML `config import` and
   JSON `config import` + `config apply`.
4. **Browser driver instrumentation history (`check_settings_policy.py` / `.js`):**
   - **Attempt 1 (preserved):** Failed with `TimeoutError: page.waitForFunction: Timeout 25000ms exceeded` (`complete: false`, `cases: []`, `daemon_closed: true`). Because the original JS bytes were not retained and `cases` was emitted only on completion, the exact failing stage/cause and prior passed step count are unknown from that receipt alone.
   - **Attempt 2 (preserved):** Failed the final `browser.zero-console-and-page-errors` check with `"Failed to load resource: the server responded with a status of 412 (Precondition Failed)"` (`complete: false`, `cases: []`, `daemon_closed: true`). Because earlier JS bytes and partial `cases` were not retained on failure, the exact prior passed steps and which request emitted the `412` are not established by that receipt alone.
   - **Declined intermediate edit:** A draft edit that blanket-ignored all `412` console errors across all routes/stages was declined before execution so an unrelated `412` could never be masked.
   - **Attempt 3 (`v2` receipt, executed):** Failed immediately in `playwright-cli run-code` with `ReferenceError: URL is not defined` (`complete: false`, `cases: []`, `daemon_closed: true`) because `new URL(...)` was invoked in the Node VM callback scope outside `page.evaluate`.
   - **Attempt 4 (`v3` receipt, executed):** Replaced VM-scope `new URL(...)` with pure string origin/path matching, verified HTTP `200` on all three background competing requests (`GET /api/v1/configuration`, `POST /api/v1/configuration/plans`, `POST /api/v1/configuration/plans/{id}/commit`), scoped the expected `412` strictly to `{stage: "retention.stale", method: "POST", path: "/api/v1/configuration/plans", status: 412}`, preserved partial `cases`/`failed_stage`/`error`/`page_url`/`http_log` on failure, and passed 17/17 cases (`expected_negatives: 1`, `unexpected_http: 0`, `daemon_closed: true`), with stage 10 exercising a `390x844` viewport resize + click only.
   - **Attempt 5 (`v4` receipt, executed, first-pass final):** `driver_py_sha256: b3487d25f3b277f1208a325c1aa4cdda9120ffd7debc8c6c2787567a1338310b`, `driver_js_sha256: 47d7ff00c6231cee1c1d2b86562d34028528f3ae92af5a52a474705715f66c2b`. Added a dedicated `hasTouch: true, isMobile: true, viewport: {width: 390, height: 844}` context (`touch.mobile-390x844-tap-preview-cancel-and-nav`) exercising `.tap()` on `/settings/retention` preview/cancel, cross-settings navigation and `/settings/maintenance` preview/cancel with verified trusted `touchstart` events (`retentionTouchCount: 2`, `totalTouchCount: 5`), alongside keyboard focus and `Enter`/`Space` activation on `/settings/retention` and non-default-Enter guard on `/settings/maintenance`. Passed 18/18 cases (`expected_negatives: 1`, `unexpected_http: 0`, `unexpected_errors: 0`, `daemon_closed: true`).
   - **Attempt 6 (`v5` receipt, executed during `CORR-T01-RESULT-01`, preserved):** `driver_py_sha256: b3487d25f3b277f1208a325c1aa4cdda9120ffd7debc8c6c2787567a1338310b`, `driver_js_sha256: 24690f71b5a870036175bf9e5eeba011f4a6e772fa9ebc48cca37f289db4dd5f`. Passed the first 8 cases (`maintenance.s07-initial-read-failure-hides-controls`, `maintenance.s07-retry-recovers-form`, `maintenance.honest-scheduler-banner`, `maintenance.non-default-enter-no-commit`, `maintenance.library-preview-impact`, `maintenance.commit-disabled-before-confirm`, `maintenance.library-schedule-committed`, `maintenance.pending-disables-reload-button`) and timed out at `maintenance.uncertain-preview-recover` (`daemon_closed: true`) because the test used `page.goto(...)` (a full browser document reload that resets the in-memory `ShellController` and `SourceWriteIntents`) instead of an SPA route link click to remount the screen.
   - **Attempt 7 (`v6` receipt, executed during `CORR-T01-RESULT-01`, preserved):** `driver_py_sha256: b3487d25f3b277f1208a325c1aa4cdda9120ffd7debc8c6c2787567a1338310b`, `driver_js_sha256: b95d847153fbd1cf742acb67a6e2fd84f9ba7700ed5baeba9267686cd7eef20e`. Replaced `page.goto(...)` with SPA `<a href="/settings/ai">` -> `<a href="/settings/maintenance">` and `<a href="/settings/retention">` route navigation; all 30/30 browser cases passed (`ok: true`, `failed_stage: null`, `error: null`, `unexpected_http: []`, `unexpected_errors: []`, `daemon_closed: true`), while `check_settings_policy.py:160` still asserted `len(expected_negatives) == 1` instead of `4` for the 4 scoped expected negatives (`503`×2, `412`×1, `409`×1).
   - **Attempt 8 (`v7` receipt, executed during `CORR-T01-RESULT-01`, preserved):** `driver_py_sha256: 1e30f732fae87a31bd9438f44cbb944f7e0685fefce3ce8584044c130301af63`, `driver_js_sha256: b95d847153fbd1cf742acb67a6e2fd84f9ba7700ed5baeba9267686cd7eef20e`, `input_sha256: c658913b7f85788b645de81fe0109610a374ae7b3d49a8b99ec094aac2b2948d`, `binary_sha256: b2c6a8db7347f49d5b0dd16ed2041cc9f3040870675316516a9f0032bf6b021c`. Updated `check_settings_policy.py:160` to `len(expected_negatives) == 4` and passed 30/30 cases (`complete: true`, `expected_negatives: 4`, `unexpected_http: 0`, `unexpected_errors: 0`, `daemon_closed: true`).
   - **Attempt 9 (`v8` receipt, executed during `CORR-T01-DIRTY-BASELINE-02`, preserved):** `driver_py_sha256: 1e30f732fae87a31bd9438f44cbb944f7e0685fefce3ce8584044c130301af63`, `driver_js_sha256: 71f0d8a73a82f56347d7c76daba179633ecb0fb60c9cc01542ad87c0d99777c9`, `input_sha256: 7be1418dd8faa389da925828f7edfb318fbb3bd1d522748f822d4c2cf69e8341`, `binary_sha256: fa52b105ed13c538dba79b108066a9b08a77af540a47f94161448d94d3c6b788`. Added `D1` dirty-baseline reconciliation cases (`maintenance.project-dirty-passive-refresh-reconciles-new-depth-and-schedule-overrides` and `maintenance.project-dirty-manual-reload-reconciles-budgets-and-previews-without-schedule-null`) plus explicit owner reset preservation across competing commit + dirty reload in `maintenance.project-reset-plan-emits-null`. Passed 32/32 cases (`complete: true`, `expected_negatives: 4`, `unexpected_http: 0`, `unexpected_errors: 0`, `daemon_closed: true`).
   - **Attempt 10 (`v9` receipt, executed during `CORR-T01-EDIT-INTENT-03`, preserved):** `driver_py_sha256: 1e30f732fae87a31bd9438f44cbb944f7e0685fefce3ce8584044c130301af63`, `driver_js_sha256: 6af691eac99f1dac97a0eafdb3032eeb8020f2a4ddd6c59afcc9f7844ebfa5c7`, `input_sha256: 0e743a2e42ce06cbbe32340d76e583f2eaf2bcccab1364dc032e9cecea62d4bf`, `binary_sha256: 10a9db74e104ca611a9b0294c53b08b32913192a1ac7f5b59062ae23dbc6b5a9`. Added `D2` (`TE-D1-R1`) cases (`maintenance.project-dirty-passive-refresh-follows-remote-modification-of-existing-overrides` and `maintenance.project-dirty-manual-reload-follows-remote-schedule-removal-and-avoids-stale-preview`) verifying that already-persisted project overrides loaded with `*Edited === false` follow remote modifications and remote schedule removal under content-only dirty input across passive refresh and manual Reload without re-sending stale schedule/depth/budgets in the preview plan. Passed 34/34 cases (`complete: true`, `expected_negatives: 4`, `unexpected_http: 0`, `unexpected_errors: 0`, `daemon_closed: true`).
   - **Attempt 11 (`v10` receipt, executed during `CORR-T01-RECOVERY-INTENT-04`, final):** `driver_py_sha256: 18bbbd8d59341f347943cda42d3e7eca0c6c92cd2ba689953895209a8c38fdd2`, `driver_js_sha256: 103f1129f490470c310f4cc3e4e1c122bc7f516b45be0fe91c74b0e9fe4c3922`, `input_sha256: bed0399adac81ebd5f2308bae8711d4f7edd0b52b57cb8472b4d845ac087275f`, `binary_sha256: 4a47071c63b7f181a344bd3b1bd485ea3088ea8dde4367f77125508e47551cff`. Added `D3` (`TE-D2-R1`) case `maintenance.project-uncertain-preview-recover-preserves-untouched-flags-after-409-and-reload` verifying project uncertain preview -> SPA remount -> `recover()` (`projPlanPostCount: 1`, original `operation_id` receipt) -> peer schedule removal and depth change -> exact scoped `409 STALE_PLAN` on commit -> manual Reload -> preview payload following peer changes without stale schedule (`expected_negatives: 5`, while recovered untouched budget reconciliation is proven in `action-policy-state.test.ts`). Passed 35/35 cases (`complete: true`, `expected_negatives: 5`, `unexpected_http: 0`, `unexpected_errors: 0`, `daemon_closed: true`), qualified as controlled headless Chrome with Playwright `hasTouch` emulation rather than physical mobile hardware.
5. **Native Wails `settings` stage observation boundary and post-restart inheritance (`spikes/viewer/check_reader_native.py:887`):**
   - **Attempt 1 (`v1` receipt, preserved):** Failed at `check_reader_native.py:971` (`AssertionError: actual policy settings facade calls missing`) when `serviceStatus` was included in the required observed facade set (`complete: false`, `daemon_closed: true`, `cleanup_errors: []`, native process exit `0`). By source-order inference in `check_reader_native.py:964-974`, execution reached line 971 only after `final_report(app.pid, 140)` returned non-`None`, `assert not failed` at line 967 passed and `app.wait(timeout=180) == 0` at line 968 succeeded, though the `v1` receipt did not retain the `probe_rows` list because `proof['cases'].append(...)` was at line 974 after line 971.
   - **Instrumentation boundary explanation:** In `spikes/viewer/desktop/reader_mode.go:299`, the native harness records `native-call-observations-<pid>.json` only for its fixed `switch invoked.Operation` allowlist (`"providerStatus", ..., "configurationView", "configurationPlan", "configurationPlanCommit"`), which does not include `serviceStatus`.
   - **Attempt 2 (`v2` receipt, executed, first-pass final):** `driver_sha256: 338392bdf6f655dbcecca3756fa118755c18073f4a7b87038f9dbe6f0a45ed5b`, `input_sha256: 24e50756f45bf118d14daa0800f608701a61ecfaafda4ce620a1e86c71347413`. Aligned line 971 with the `sources` stage at line 876 (`assert {'configurationView','configurationPlan','configurationPlanCommit'}<=operations`) and passed (`complete: true`, 2 stage cases, 11 settings probe rows, `daemon_closed: true`, `inputs_unchanged: true`).
   - **Attempt 3 (`v3` receipt, executed during `CORR-T01-RESULT-01`, retained across `D1`–`D3` and `fixture05`):** `driver_sha256: 7f848356674834c91f4bd092b4c5286257971788c14ec3d27a6d02c0111029ce`, `input_sha256: 5368d41bc3fd081e566f942036f1a74fd0905dcd5c3646d979c9093a74403087`, `binary_sha256: ec0db52ca554b5ced4b80ba273c2a200699da16ecb178ee5ece8f32ddcd29cb9`. Retained `settings_probe_rows` and `settings_restart_probe_rows` in `proof` before assertions, verified `C1`/`C2` (effective scope/budgets/unclamped depth and locked persisted depth/budget override checkboxes), stopped and restarted the actual daemon (`product.stop(); product.start()`), and launched a second native App process on `/settings/maintenance?project=<id>` confirming post-restart library schedule inheritance, subsequent library schedule update (`2700`s) followed by the reset project, and persisted retention values (`complete: true`, 2 stage cases, 13 pre-restart + 5 post-restart settings probe rows, 3 native processes exit `0`, `daemon_closed: true`, `cleanup_errors: []`, `inputs_unchanged: true`). Qualified on the `C1`–`C4` first-correction source; the finite `D1`–`D3` deltas touch only shared frontend dirty-baseline / edit-intent / recovery-intent reconciliation (`action-policy-state.ts`, `action-policy.tsx`, `action-policy-state.test.ts` and compiled `internal/webassets/dist`) and are directly verified by Node state tests and controlled Chrome `v8`–`v10` without a fresh native Wails rerun.
6. **Common gate history and `CORR-T01-RETENTION-FIXTURES-05` restoration:**
   - **First intermediate common run (cancelled):** An intermediate Coordinator-initiated common gate run on the `C1`–`C4` first-correction source (before `D1` dirty-baseline reconciliation) was cancelled by the Coordinator when `EE-T01-AF1` / `D1` was identified (`status: killed`, exit `130`, never counted as `pass`; its ten temporary `.test` binaries were verified untracked and removed).
   - **Second common run on the `D3` candidate (completed, `failed`, exit `2`):** A full `make test` common run on the frozen `D3` source completed all 15 layer commands with `prepare` (`9/9` exits `0`), `unit` (`214/214` Go + `134/134` Python passed), `integration` (`103/103` Go + `125/125` Python passed), and `e2e` (`113/113` Python E2E passed in `4413.67s`), and failed in `persistence` (Go exit `1`; overall `1,611` passed and `2` failed out of `1,613` selected Go specs across `53` suite reports, `372/372` Python testcases passed, `0` selected skipped/unexecuted). The only two failures were in `internal/application/query`: `CR1 G7 actual dispatcher advances real queued work throughout long phases and drains before exit` (`copy_correction_test.go:244`, `retention_verify` channel `5.001s` timeout) and `Copies whole-set retention honors actual verify use and indefinite default before expiring an older set` (`copies_test.go:571`, `Expected bool true, observed false`), while `CR1 G6 restored complete rows cannot delete origin backups` (`copy_correction_test.go:324`) passed vacuously before reaching `ownedBackup` because those three pre-`TASK-009-01` fixtures configured `retention.backups = "1s"` without `auto_purge_enabled = true`. That failed common run remains a historical failure and is never counted as `pass`.
   - **`CORR-T01-RETENTION-FIXTURES-05` (`fixture05`) local restoration and EOF format settlement:** Restored the three explicit `auto_purge_enabled = true` assignments next to `backups = "1s"` in `internal/application/query/copy_correction_test.go` (`lines 207, 366`) and `internal/application/query/copies_test.go` (`line 545`) without changing product code, assertions, phase lists or timeouts. Focused `-race` verification passed all `3/3` complete `query` specs (`CR1 G6` in `7.399s`, `CR1 G7` all 5 phases in `16.153s`, whole-set retention in `7.149s`; suite `30.712s`) and the `1/1` `internal/adapters/foundation` `T-009-01-03 retainBackups` disabled-purge negative guard (`3.555s`). After an initial inline Python metadata wrapper exited `1` because its unscoped `git diff --check` flagged an extra trailing LF at `tests/e2e/test_maintenance_workflow.py:851` (`exit 2`, while `validate_docs.py` `219` entries `issues: []` and `run_checks.validate_layers()` `OK` passed), that single extra trailing LF was removed (`47,226` -> `47,225` bytes, `sha256:26fecda2ef6b4ecdcadfb12b0b58b429c5b5a8b26be2ce552b6ecabf5ea86b83` -> `sha256:e08d527d00666617354e53ef6e1af6ebbe240941b02c49d319342e5adc619e78`, preserving identical Python AST digest `ca63b10811bb81d552bf2874fbd9dca93fbd9af716a92c371232cddcf9a7029f`) and global `git diff --check` passed (`exit 0`).
   - **Third common run on the frozen `fixture05`-corrected source (completed, `passed`, exit `0`):** The replacement canonical `make test` common run on the frozen `fixture05` product/test source (with all `1,421` input rows verified identical at launch and post-terminal readback on base `bd2b9f930f9485c08138807567a233188123dbe4` and an empty Git index) completed in `9,056,796` ms (`~2h31m`) with all `15/15` layer commands exiting `0` (`signal: null`, `timed_out: false`): `prepare` (`9/9` exits `0`), `unit` (`214/214` Go `It` specs across `24` suite reports + `134/134` Python testcases in `14.653s`), `integration` (`103/103` Go `It` specs across `9` suite reports + `125/125` Python testcases in `22.351s`), `persistence` (`1,296/1,296` Go `It` specs across `20` suite reports, including `CR1 G7`, `CR1 G6` and `Copies whole-set retention...`), and `e2e` (`113/113` Python E2E testcases in `4321.105s`), totaling `1,613/1,613` selected Go `It` specs (`6` suite hooks passed separately, `0` failed, `0` selected skipped/unexecuted/duplicate; `26` extractor warning-pattern hits were all `START`/`PASSED` test-name matches for `test_port_boundaries_and_warnings`) and `372/372` registered Python testcases (`0` failed/error/skipped/unexecuted). A single post-terminal process snapshot matched `0` residual owned run/root markers (endpoint source comparison and marker-only process observation; no continuous byte monitor or global unmarked-process claim). The subsequent factual documentation overlay (`TASK-009-01.md`, `scheduled-configuration.md`, `acceptance-catalog.md`, `EPIC-009.md`, `TODO-EPIC-009-execution.md`, `MANIFEST.md`) leaves all product, test, runner and normative specification inputs unchanged and is verified separately by `python3 -B docs/testing/validate_docs.py` and global `git diff --check` under `TESTING.md` rather than relabelled as a newly executed full common run on the post-overlay documentation snapshot.

## Contract, state and recovery effects

- **SQLite schema revision:** Unchanged at revision 27 (no migration added; `internal/adapters/sqlite/store.go:29`).
- **Configuration contract (`docs/contracts/configuration.md`):** Reconciles
  nested merge and nullable clearing with object-only persisted
  `schedule_override` by defining `projects.<id>.maintenance.schedule: null` in
  `POST /api/v1/configuration/plans` as the explicit reset-to-inherit patch
  operation that deletes `"schedule"` from `projects.<id>.maintenance` on merge.
  Documents `impact.maintenance_schedule`, `impact.maintenance_policy` and
  `impact.retention`.
- **Bounded inherited contributions:**
  - `R25` / `R26` / `R27` / `R36` / `R37` and `M11`: Complete validated
    library/project schedule, action-category, budget and retention
    configuration across HTTP, CLI (including YAML export/parse and YAML/JSON
    `config import`/`plan`/`apply` round-trips), browser and native Wails, with
    persist-across-restart proof.
  - `M12`: `TASK-009-01` contributes policy-change impact previews
    (`next_job_or_phase_boundary`) and effective policy resolution; live mid-run
    enforcement during active scheduled jobs remains with `TASK-009-04`.
  - `M13`: `TASK-009-01` contributes strict duration vs `auto_purge_enabled`
    separation, confirmation on duration reduction or purge enablement, and the
    `retainBackups` guard preventing backup deletion while `auto_purge_enabled`
    is `false`; full scheduled retention execution and pin/restore races remain
    with `TASK-009-05`.

## Review and handoff

All four independent reviewers (`TE`, two `TO`, `EE`) confirmed `15/15` scoped
criteria met (`0` unknown) on the verified candidate while retaining all 18
historical assessment reports, original first-candidate `rework` /
`inconclusive` verdicts, prior negatives (`C1`–`C4`, `D1`–`D3`, `fixture05`,
`TE-D1-N1`, `TE-R5`), historical cancelled (`130`) and failed (`exit 2`) common
runs, and client/source qualifications (Node-only recovered untouched budget
proof and native Wails `v3` qualified on the `C1`–`C4` source). The replacement
canonical `make test` common gate passed (`1,613/1,613` selected Go `It` specs
and `372/372` Python testcases) on the frozen `fixture05` product/test source,
all five original native Goal criteria are satisfied, and Coordinator product
review and delegated member acceptance establish the bounded `TASK-009-01`
delivery (`status: "done"`). The normal scoped completion commit and native
finalization follow under the Coordinator's authority; `TASK-009-02` (next
ordered task) through `TASK-009-06`, whole-scenario `M11`/`M12`/`M13`, and
overall `EPIC-009` Stage C acceptance remain `planned` / `not_run` /
`in_progress`.
