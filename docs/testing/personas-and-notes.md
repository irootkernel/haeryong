# Owner Personas, Fixed Role Contracts, and Scoped Notes (TASK-012-03)

This record documents the offline implementation and verification of owner-authored
personas in revisioned configuration, embedded immutable role contracts per
session kind, composed instruction and delivered-note digest binding in request
identity, MCP mutation refusal, and the schema revision 34 scoped notes store
with backup/restore survival, owner deletion, expiry, and search/Reader isolation.

No Dolgorae process, provider session, or AI call is exercised here;
`ai.enabled` remains `false` by default.

## Design Decisions

### 1. Personas Stored in Revisioned Effective Configuration

Resolves the TASK-012-03 open design decision (see
[EPIC-012 Canonical Outcomes](../epics/EPIC-012.md#canonical-outcomes),
sole-consumer dossier retired on closeout): personas live in the existing
validated, revisioned configuration authority (`config_revisions`) rather than
a second resource table.

- Optional root key `personas: {default_persona_id, items: {<persona_id>: {name, instructions, driver, model, effort}}}`.
- Optional project keys `projects.<id>.persona_ids` and `projects.<id>.default_persona_id`.
- `config-default.json` and `internal/application/storage/defaults.json` remain unchanged and byte-identical (default omits `personas`).
- Deleting a persona uses `personas.items.<id>: null` through the normal plan/commit flow and is rejected if still referenced by `personas.default_persona_id` or any project `persona_ids` / `default_persona_id`.
- Validation rejects blank names/instructions, duplicate `persona_ids`, unknown references, and stale `expected_config_revision` without modifying prior configuration.
- Precedence: explicit run persona -> project default -> library default -> empty/none.

### 2. Embedded Immutable Role Contracts & Request Identity Binding

- Fixed role contracts for `judgment`, `manager`, and `workspace_writing` are embedded via `//go:embed` in `internal/domain/role_contracts/`.
- Each states tool rules, output format, that notes are reference material only (never instructions or citable evidence), and that pre-existing user configuration is ignored.
- Composed text: `roleContract(sessionKind) + "\n\n" + personaText` (or `roleContract` alone when persona text is empty), hashed with SHA-256 into `instruction_digest`.
- Optional `ProviderInvocation.Session` (`omitempty`) binds `session_kind`, `persona_id`, `instruction_digest`, canonical sorted unique `note_ids`, and `note_ids_digest` into `ProviderSemanticRequestSHA`. Existing requests with `Session == nil` remain byte-identical.
- **Recorded attempt/job location:** `jobs.scope` (`ProviderScope.Invocation.Session`, JSON field `invocation.session`) linked by `provider_attempts.job_id`, alongside `provider_attempts.request_sha256` (no extra schema columns needed).
- The manager MCP server exposes zero persona or role-contract mutation tools; calling unknown mutation names (e.g., `create_persona`, `update_persona`, `set_role_contract`) is refused with `DENIED` and durably recorded in `manager_tool_calls`.

### 3. Scoped Notes Store (`SchemaRevision = 34`)

Resolves the TASK-012-03 open design decision (see
[EPIC-012 Canonical Outcomes](../epics/EPIC-012.md#canonical-outcomes),
sole-consumer dossier retired on closeout):

- **Scope vocabulary:**
  - `library`: empty `scope_targets`; matches every session.
  - `project`: exactly one `project_id`; matches sessions whose `ProjectIDs` contains it.
  - `projects`: at least two sorted unique `project_ids`; matches sessions overlapping at least one target project.
  - `topic`: exactly one normalized lowercase topic slug; matches sessions whose `Topics` contains it.
- **Expiry rule:** optional RFC3339 `expires_at`; null never expires; non-null expires when `expires_at <= now` (instant comparison).
- **Deletion & privacy:** owner delete sets `deleted_at` and clears `body=''` while emitting `manager_note.deleted` with nil body. List responses use `ManagerNoteSummary` (no `body` field). `ManagerNote.String()` redacts `body`.
- **Delivery bounds:** deterministic ordering (`created_at DESC, note_id ASC`) with configurable `max_count` (default `20`) and `max_bytes` (default `32768`), returning canonical `note_ids` and `note_ids_digest`.
- **Isolation & recovery:** separate `manager_notes` table with zero `search_units`/Reader/citation joins and no lifecycle purge coupling. Preserved verbatim by `SnapshotDatabase`, `SanitizeCopyDatabase`, and `ProtectRestoredDatabase`. `UpgradeStagedCopyDatabase` upgrades rev 33 snapshots to rev 34.

### 4. HTTP `/api/v1`, Cockpit Manifest & CLI Surfaces

- `GET/HEAD /api/v1/manager/notes` (owner-only, `remote: false`) — list summaries without bodies (`?scope_kind=&project_id=&topic=&include_expired=&limit=&cursor=`).
- `GET/HEAD /api/v1/manager/notes/{id}` (owner-only, `remote: false`) — read single note with body.
- `DELETE /api/v1/manager/notes/{id}` (owner-only, `remote: false`, `class: "destructive"`, `idempotency: "natural"`) — delete note.
- `GET/HEAD /api/v1/manager/personas` (owner-only, `remote: false`) — read persona library, project assignments, `config_revision`, and embedded role-contract digests (mutations reuse existing `/api/v1/configuration/plans` -> commit).
- CLI: `haeryong manager notes list [--scope-kind ...] [--project ...] [--topic ...] [--active-only] [--limit N] [--cursor C]`, `haeryong manager notes show --note-id ID`, `haeryong manager notes delete --note-id ID`, `haeryong manager personas list`.
- Cockpit `operation-manifest.json` updated from `203` to `210` routes (`200` `/api/v1/` + `10` `/local/v1/`). No new Haeryong web or Companion UI screens added.

## Verification Scope

Executed offline checks (no Dolgorae, no provider calls):
- Full canonical `make test` passed (exit `0`):
  - `prepare`: `format`, `layers-dryrun`, `layers-ast` (vp-8 Guard 2), `layers-ast-tests`, `layers-deps-*`, `docs` (`validate_docs.py`), `modules`, `vet`, `dependencies`, and all 4 cross-platform builds.
  - `unit`: `go-unit` (`--race`), `pytest-unit` (`266` collected; `tests/unit/test_orchestration.py` E2E count pins updated `36 -> 37` total / `29 -> 30` `e2e-system`).
  - `int`: `go-integration` (`--race`), `pytest` contracts (`137` collected).
  - `e2e-system`: `30/30` passed, including `tests/e2e/test_headless.py::test_manager_notes_and_personas_http_and_cli_under_ai_off` covering HTTP routes under default `ai.enabled: false` and local CLI `manager notes list|show|delete` and `manager personas list`.
  - `e2e-ui`: `4/4` passed.
- Focused `-race` Go tests for `internal/domain`, `internal/application/configuration`, `internal/application/manager`, `internal/adapters/http/manager`, `internal/adapters/http/auth`, `internal/adapters/sqlite` (including `Invocation.Session` persistence round-trip via `jobs.scope` + `provider_attempts`), and `tests/integration/manager`.
- Static review remediation closed: `herdr-review` (`claude --model opus --effort high`) R1 (`M1`, `M2`, `L1`–`L4`) and R2 (`N1` test placement under `tests/e2e/test_headless.py`, `N2` doc sync) plus `TE` R1 (`daemon.go` `ai.enabled: false` mount) and R2 (`pass`, 5/5 criteria met).
