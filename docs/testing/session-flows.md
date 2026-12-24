# Manager, judgment, and workspace-writing sessions on three providers (TASK-012-06)

This record documents the offline implementation and verification boundaries for
running Haeryong's three session kinds (`manager`, `judgment`, and
`workspace_writing`) across `codex` (`codex-app`), `claude` (`claude-wire`), and
`agy` (`agy-acp`) through Haeryong's owned Dolgorae `/v2` adapter.

No real-provider call was executed during TASK-012-06. Real-provider sessions
and quality evaluation belong to TASK-012-07 under separate scoped authorization.

## Verified Dolgorae `/v2` wire alignment

All new wire shapes match the pinned local Dolgorae build read-only at commit
`da6c8a62611ebc54e81fd93601f9765982258c22` (`dolgorae v0.2.0`):

- Mailbox delivery: `POST /v2/sessions/{id}/mailbox` (`kind: "note"`,
  `subject`, `body`, non-nil `artifact_ids: []`), limits
  `256` messages per session and `1,048,576` UTF-8 bytes per message.
- Mailbox collection: `GET /v2/sessions/{id}/mailbox?page_token=&limit=100`
  filtering `sender_kind == "self"` and `kind == "note"`.
- Delivered IDs: `TurnRecord.delivered_mailbox_message_ids` persisted into
  `DolgoraeSessionAudit.delivered_mailbox_message_ids`.
- Tool activity: `GET /v2/sessions/{id}/timeline?page_token=&limit=100`
  inspecting `kind == "tool_activity"` payloads (`tool_name`, `query`, `urls`).
- Structured output: `TurnAssistantOutput.structured_output` (with
  `structured_output_omitted` tracked) for `changed_paths` / `removed_paths`.

## Session flows

1. **Manager (`manager`)**: `ManagerRunner` claims queued `run_kind == "manager"`
   jobs, resolves persona & `SelectNotesForSession`, composes fixed role contract
   plus persona as inline instructions (recording `instruction_name` and
   `instruction_sha256`), delivers scoped notes via Dolgorae mailbox BEFORE turn
   1 (never in turn text), attaches Haeryong's attempt-scoped stdio MCP server
   (`haeryong manager-mcp --daemon-endpoint <loopback>` relaying via
   `POST /local/v1/manager/mcp-tool` without colliding with `writer.lock`;
   private `0600` credential file revoked on exit), requests no native tools,
   collects self-authored mailbox notes (including on `Reconcile`) into
   `manager_notes` with parent-run scope and `origin_attempt_id`, propagates
   `CreateNote`/`GetNote`/`OnAttemptFacts` errors, feeds `has_final_output` /
   `web_search_recorded` / `ended_without_output` into `manager_attempt_facts` +
   `SettleAttemptFindings`, and purges the session via `AfterSave` (recomputing
   `phase.localClosed` afterward so automatic slots release cleanly).
2. **Judgment (`judgment`)**: routes saved Q&A (`inv.Question`) and bounded
   maintenance checks (`inv.Maintenance`) with zero tools
   (`allowed_mcp_servers: []`, `sandbox: "read-only"`). Whole-version Q&A and
   references send actual file bytes with the 8-key `citation_candidate` header;
   maintenance prompts include claim text, rules, and closed JSON output schemas.
   Input acknowledgements are recorded strictly after turn 1 is accepted,
   marking actually-sent inputs `observed_origin: "daemon_supplied"`.
   Saved-result reuse and `ProviderSemanticRequestSHA` identity remain intact.
3. **Workspace-writing (`workspace_writing`)**:
   - New document: empty private `<cwd>/result` directory.
   - Reorganization: populates `<cwd>/result` from exact base version files
     (preserving empty directories, refusing base symlinks) and refuses stale
     bases (`ErrManagerStaleBase`, recorded as allowed attempt reason
     `result_unavailable` with `workspace_capture_error: "stale_base_version"`).
   - Sends explicit `WorkspaceOutputSchema()`; `ParseWorkspaceOutput` fails
     closed on `structured_output_omitted: true` or invalid JSON, and
     `ValidateRemovedPathsAgainstBase` refuses unmatched `removed_paths`.
   - Hard guards: refuses capture without confirmed exit proof
     (`leader_exit` AND `pgid_empty == "empty"`), rejects symlinks and path
     escapes (`..`, absolute paths), archives ZIPs during `Reconcile` (never
     saving assistant text as `result_saved`), and builds unpublished `ready`
     draft candidates via `importer.WriteCandidateManifest`. Never publishes
     automatically.

## Web search and provider normalization

- Per-run (`web_search`) and per-persona (`personas.items.<id>.web_search`)
  toggles default to `false`.
- Status probes map Dolgorae's actual `web_tool_mode` enum (`search_only`,
  `search_and_fetch`, `none`, `unknown`); unremovable providers (`agy`) report
  `web_search_present: true` on status and attempt audit even when unused.
- Real tool-activity detection matches web search/fetch tool names per driver
  (including Agy titles such as `"Searching the web"`) without misclassifying
  local code search tools such as Claude `Grep`, and fails closed
  (`web_search_recorded: true`, `note: "none reported"`) if timeline fetch
  fails or hits the pagination cap (`>2000` items).
- `web_search_recorded: true` keeps the attempt's findings as proposals even
  under `auto` policy.
- `completed_after_denial` sends one follow-up turn while keeping turn 1's ID as
  the durable `RequestID`. If the follow-up still yields no output,
  `denial_no_output: true` and `ended_without_output: true` hold all proposals
  from that attempt with reason `attempt_no_final_output`.

## HTTP, Cockpit manifest, and CLI surfaces

No new Haeryong web or Companion UI screens were added.

- `GET/HEAD /api/v1/manager/providers` (available under both `ai.enabled: false`
  and `ai.enabled: true`): per-provider status, `driver_id`, `minimum_version`,
  `enabled`, active owner approvals, `standing_agy_applied`,
  `web_search_present`, `workspace_file_deletion`, and session-kind defaults.
- `GET/HEAD /api/v1/manager/runs`: admitted manager runs with selected
  `provider_id`, `persona_id`, `web_search`, state, latest gate verdict, and
  cursor pagination (`?cursor=` / `?limit=`, `next_cursor`).
- `GET/HEAD /api/v1/manager/attempts/{id}/audit`: gate outcomes, evidence
  levels, refusal reasons, active approvals, mailbox delivery, web search
  activity, exit proof, and purge confirmation.
- `POST /local/v1/manager/mcp-tool`: loopback-only relay route (`remote: false`)
  authenticated by the attempt-scoped credential file.
- `POST /api/v1/manager/runs` now includes `provider_id` alongside `persona_id`.
- `GET /api/v1/providers` (when `ai.enabled: true`) adds optional Dolgorae
  fields (`driver_id`, `minimum_version`, `enabled`, `approvals`,
  `web_search_present`, `workspace_file_deletion`), synced in
  `tests/contracts/schema.json` `$defs.provider_status`.
- CLI additions: `haeryong manager providers [status]` (tagged
  `"source": "offline_config_only"`), `haeryong manager runs list`, and
  `haeryong manager audit --attempt-id <id>`.

## Verification scope and limits

- `tests/integration/manager/session_flows_integration_test.go` verifies all six
  criteria (`T-012-06-01`..`T-012-06-06`) offline against a strict in-memory
  Dolgorae fake and real SQLite (`vp-8` Guard 2 clean).
- Full canonical `make test` passed (exit `0`, offline, no real Dolgorae daemon or provider calls):
  - `prepare`: `format`, `layers-dryrun`, `layers-ast` (vp-8 Guard 2), `layers-ast-tests`, `layers-deps-*`, `docs` (`validate_docs.py`), `modules`, `vet`, `dependencies`, and all 4 cross-platform builds.
  - `unit`: `go-unit` (`--race`), `pytest-unit` (`266` collected).
  - `int`: `go-integration` (`--race`, including `tests/integration/manager/session_flows_integration_test.go` covering `T-012-06-01`..`06`, `ManagerRunner`, `Reconcile` pre-ack generation & note-failure leave-open), `pytest` contracts (`137` collected).
  - `e2e-system`: `32/32` passed, including `tests/e2e/test_dolgorae_offline.py`.
  - `e2e-ui`: `4/4` passed.
- Static review remediation closed: `herdr-review` (`claude --model opus --effort high`) R1 (`H1`–`H7`, `M1`–`M9`, `L1`) and R2 (`N1`–`N7` resolved before `make test`) plus `TE` R1 and R2 (`5/6` met prior to `N1`, resolved with real-SQLite `ManagerRunner` test).
- Zero real-provider calls or quality claims are made here; live provider
  execution and corpus quality evaluation belong to TASK-012-07.
