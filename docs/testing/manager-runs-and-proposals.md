# Manager Runs, Lifecycle Proposals, and Policy Categories (TASK-012-04)

## Scope

TASK-012-04 implements manual and scheduled manager run admission, policy
categories for text corrections, Archive proposals, and Trash proposals, the
`propose_lifecycle` MCP tool and `lifecycle_proposal` finding kind, hard safety
guards for web search and attempts without a final output, action-time policy
narrowing, and owner HTTP/CLI/manifest surfaces.

Default `ai.enabled: false` stays preserved, and retention defaults remain
unchanged. No Dolgorae instance, real provider session, automatic publication,
automatic Trash, or Haeryong web/Companion UI screen is added.

## Key behaviors

- **Manager run admission (`T-012-04-01`):** `AdmitManagerRun` and
  `AdmitScheduledManagerRun` (wired into `scan.Service.OnManagerScheduleDue`)
  pre-validate all target scopes, personas (via `domain.ResolvePersona`), and
  effective policies atomically before creating any job. Selected projects
  admit one session job each, and an explicitly selected library-wide job spans
  all active projects (never narrowed by `project_ids`). Empty scheduled
  `selected_projects` targets record `skipped_empty_scope`. Equivalent active
  runs coalesce through `ActiveCoalescedScan`, excess jobs queue cleanly as
  `state='queued'` (bounding concurrency at dispatch time per `TASK-009-03`),
  owner cancel engages the stop fence, and the legacy scan worker skips
  `run_kind='manager'` jobs.
- **Policy categories (`T-012-04-02`, `T-012-04-07`):** Optional
  `maintenance.text_correction` (`disabled` | `propose` | `draft`),
  `maintenance.auto_apply.archive_proposal` (`disabled` | `propose` | `auto`),
  and `maintenance.auto_apply.trash_proposal` (`disabled` | `propose`) default
  to `propose`. Schema validation rejects automatic publication and automatic
  Trash modes. `config-default.json` and `defaults.json` remain unchanged.
- **Lifecycle proposals and retention (`T-012-04-02`, `T-012-04-03`):** The
  closed manager MCP tool set grows from 13 to 14 tools with `propose_lifecycle`.
  Owner approval commits through `lifecycle_plans` and `CommitLifecycle`,
  exposing affected references and preserving exact restore behavior. Timed
  deletion remains strictly Trash-only under confirmed retention and purge
  enablement.
- **Hard guards, deferred settlement, and mid-run narrowing (`T-012-04-04`, `T-012-04-05`):**
  Proposal intake always records findings as `proposed` (or `blocked` if
  `ended_without_output` is already recorded) and never auto-applies overlays,
  Archive, or drafts mid-attempt. `SettleAttemptFindings` applies automatic
  policies only once sticky server-observed `manager_attempt_facts` confirm
  `has_final_output && !web_search_recorded && !ended_without_output`,
  re-evaluating live `ResolveCurrentScanPolicy`, stop fences, and owner-decision
  suppression (`attempt_facts` excluded from `FindingDecisionIdentity`).
  Findings from web-search attempts stay `proposed` (`web_search_recorded`),
  and findings from no-final-output attempts are held `blocked`
  (`attempt_no_final_output`); explicit owner approve/reject remains available
  for held `attempt_no_final_output` findings.
- **Correction & lifecycle approval (`T-012-04-02`, `T-012-04-06`, `T-012-04-07`):**
  Owner views expose `before_text`, `after_text`, `target_version_id`, and
  `base_is_current` for corrections, and `expected_revision`, `impact_digest`,
  `impact`, and `affected_references` for lifecycle proposals. Approving a
  stale base fails with `409 VERSION_CONFLICT`; mismatched lifecycle
  `impact_digest` fails with `412 PRECONDITION_FAILED`. Under `draft`, eligible
  corrections build unpublished draft candidates only.
  `approve-manager-proposal` is declared `class: "destructive"` with required
  `If-Match` precondition in `operation-manifest.json`.
- **Transports:** `POST /api/v1/manager/runs` fails closed with
  `503 FEATURE_NOT_READY` under `ai.enabled: false`; proposal list/show/approve
  routes and CLI commands remain available under default `ai.enabled: false`.

## Schema and contract pins

- SQLite schema revision: `35` (rebuilds `findings` and its FK children for
  `lifecycle_proposal`).
- `tests/contracts/operation-manifest.json`: `216` total routes (`206` `/api/v1/`
  + `10` `/local/v1/`).
- Full canonical `make test` passed (exit `0`, offline, no Dolgorae or provider calls):
  - `prepare`: `format`, `layers-dryrun`, `layers-ast` (vp-8 Guard 2), `layers-ast-tests`, `layers-deps-*`, `docs` (`validate_docs.py`), `modules`, `vet`, `dependencies`, and all 4 cross-platform builds.
  - `unit`: `go-unit` (`--race`), `pytest-unit` (`266` collected; `tests/unit/test_orchestration.py` E2E count pins updated `37 -> 38` total / `30 -> 31` `e2e-system`).
  - `int`: `go-integration` (`--race`), `pytest` contracts (`137` collected).
  - `e2e-system`: `31/31` passed, including `tests/e2e/test_headless.py::test_manager_runs_fail_closed_and_proposals_http_and_cli_under_ai_off` and rev `33 -> 35` upgrade coverage.
  - `e2e-ui`: `4/4` passed.
- Static review remediation closed: `herdr-review` (`claude --model opus --effort high`) R1 (`H1`–`H4`, `M1`–`M4`, `L2`–`L3`) and R2 (`COMMENT`, zero Highs; `N1`–`N4` resolved before `make test`) plus `TE` R1 and R2 (`pass`, `7/7` criteria met).
