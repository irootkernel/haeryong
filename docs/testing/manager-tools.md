# Manager Tool Server and Proposal Intake (TASK-012-02)

This record documents the offline implementation and verification of the
attempt-scoped stdio MCP manager tool server, private credential file contract,
closed tool set and result bounds (resolving the TASK-012-02 open design
decision; see [EPIC-012 Canonical Outcomes](../epics/EPIC-012.md#canonical-outcomes),
sole-consumer dossier retired on closeout), schema revision 33
audit storage, proposal intake through existing maintenance policy and owner
decisions, and exact text correction draft materialization through the
existing `local_authoring` draft engine.

No Dolgorae process, provider session, or AI call is exercised here;
`ai.enabled` remains `false` by default.

## Design Decisions

### 1. Closed MCP Tool Set (15 tools)

**Read tools (11):**

1. `search` — paginated text/region search across non-Trash projects (checks `search_indexes.state` in `"complete"` or `"partial"`).
2. `list_documents` — list non-Trash documents by project, topic, purpose, and lifecycle.
3. `list_versions` — list immutable versions of a non-Trash document.
4. `list_pages` — list indexed pages (with optional `include_regions`) or directory entries (`scope: "files"`).
5. `read_page_region` — read bounded text from a page or region (`offset_bytes`, `max_bytes`).
6. `read_file_lines` — stream exact stored bytes by 1-based inclusive line range with stable line numbers and preserved `eol` (`"\n"`, `"\r\n"`, or `""`) so `concat(text + eol)` matches stored bytes verbatim.
7. `list_relations_and_topics` — read accepted relation overlays and topic assignments across non-Trash documents.
8. `list_backlinks` — read canonical incoming references (`authored_edges`) excluding Trash sources.
9. `get_freshness` — read freshness assessments and reassessment triggers (metadata only; no source or AI I/O).
10. `read_source` — optional guarded source read enforcing per-source `provider_ids` against the attempt's final `provider_id` resolved via `ProviderRegistry.ResolveDisclosure`.
11. `list_proposals` — list existing non-Trash pending/decided manager proposals across projects (optional `project_id`, `document_id`, `kind`, `status`, `limit`, `cursor`) to prevent duplicate proposals across sessions.

**Proposal tools (4):**

12. `propose_relation` — records a `related_explanation` finding through `scan.RecordProposalFinding`.
13. `propose_topic` — records a `topic_assignment` finding through `scan.RecordProposalFinding` (pinned topics preserved via `owner_decision_conflict`).
14. `propose_text_correction` — records a `new_version_proposal` finding containing `{origin_unit, correction: {page_path, old_text, new_text}}` (always recorded with mode `propose`; never auto-applies or auto-publishes).
15. `propose_lifecycle` — records a `lifecycle_proposal` finding (`archive` or `trash`, `reason_class`) added in `TASK-012-04`.

*(All four `propose_*` tools publish the full `domain.FindingEvidence` `items` JSON schema with `additionalProperties: false` and `required: ["kind", "version_id"]`, and `decodeStrict` surfaces JSON decode error details on `INVALID_ARGUMENT`.)*

### 2. Result Bounds

| Bound | Default | Maximum |
| --- | --- | --- |
| List `limit` | `50` | `200` |
| Line range (`end_line - start_line + 1`) | `200` | `1000` |
| Text slice `max_bytes` | `65536` (64 KiB) | `262144` (256 KiB) |
| Credential TTL (`--ttl-seconds`) | `3600` | `86400` (min `1`) |
| MCP JSON-RPC message size | — | `4194304` (4 MiB) |

### 3. Private Credential File Contract

- Regular single-link file (`O_NOFOLLOW`, `Nlink == 1`), mode `0600`, owned by the current UID.
- JSON shape: `{"version":1,"credential_id":"...","attempt_id":"...","provider_id":"...","token":"<base64url-32-bytes>","expires_at":"<RFC3339Nano>"}`.
- Only the SHA-256 hex digest (`token_hash`) is stored in `manager_credentials`.
- Token bytes never appear in process arguments, logs, events, HTTP responses, or `manager_tool_calls`.
- Every `tools/call` and `tools/list` request re-validates file permissions, DB hash, matching `attempt_id` and `provider_id`, non-revocation, and expiry.

### 4. Schema Revision 33 DDL

Adds `manager_credentials` and `manager_tool_calls` (with `args_sha256` digest of canonicalized arguments JSON, never raw arguments or secrets). `SanitizeCopyDatabase` and `ProtectRestoredDatabase` revoke active credentials (`revoked=1, token_hash='revoked:'||credential_id`) while retaining durable `manager_tool_calls` audit history.

### 5. Exact Text Correction Draft Builder

`manager.Service.AcceptTextCorrection` (owner-only via `POST /api/v1/findings/{id}/correction-draft` or `haeryong manager apply-correction --finding ID --if-match ETAG`):

- Requires `base_version_id == document.latest_version_id` (otherwise refuses with `VERSION_CONFLICT`).
- Requires exact single-match `old_text` in the named regular file of `base_version_id` (0 matches -> `NO_MATCH`, >1 matches -> `AMBIGUOUS_MATCH`, zero partial candidate).
- Stores only the single modified file's bytes in the content store and stages a complete sealed content set reusing every unchanged file's immutable hash.
- Creates an unpublished draft candidate (`state = "ready"`) via the existing `local_authoring` draft engine (`authoring_works`, `jobs`, `drafts`, `local_draft_intents`).
- Never publishes automatically, never mutates prior object bytes, and transfers no personal Review or Notes. When the owner later publishes via `POST /api/v1/drafts/{id}/publish`, the same document gains a new immutable version (`sequence + 1`, `base_version_id = prior`).

## Qualification Limits

- Real Dolgorae daemon orchestration and provider sessions belong to `TASK-012-05` and `TASK-012-06`.
- Personas, fixed role contracts, and scoped notes belong to `TASK-012-03`.
- Lifecycle proposals (Archive/Trash) and manager run scheduling belong to `TASK-012-04`.
- `haeryong manager-mcp` opens the profile storage directly using the single-writer profile lock when running standalone (daemon-mediated IPC proxy belongs to `TASK-012-05/06`).

## Review Remediation Summary

- Preserves nested normalized version metadata (`document`, `version`, `content`) matching `import/publication.go:normalizedVersion` and preserves author-supplied metadata (regions, sources, evidence, references) with updated identity/digest fields during `AcceptTextCorrection`.
- Checks existing `authoring_works` compatibility (`Released`, matching `BaseVersionID`, no active `preparing`/`ready` draft) and sets `Runtime` on newly created rows.
- Transitions the synthetic manager proposal `scan_runs` job directly to `completed` so the daemon scan worker never triggers automatic AI generation on manager proposals.
- Walks `SearchSnapshotSlice("versions")` past 64 versions, breaks out of the outer search loop on `max_bytes`, and uses last-returned item cursors for `list_backlinks` and typed `{kind, after}` cursors for `list_relations_and_topics`.
- Enforces `CheckLocation` before Git `ReadBlob`, validates evidence version visibility on relation/topic reads, derives `evidence_basis` server-side as `explanation_text`, refuses `disabled` policy categories before storing findings, truncates oversized single lines on UTF-8 rune boundaries (rejecting invalid UTF-8), records proposal findings and their audit rows in a single transaction, allows `limit + 1` in `ListManagerToolCalls`, wires `POST /api/v1/findings/{id}/correction-draft` through `app.Replay`/`app.Execute` (with `428 PRECONDITION_REQUIRED` for missing headers), stores minimal non-path IDs in `applied_ref_json`, reports `reassessment_required` when active triggers exist, and detects overlapping `old_text` matches.
- Ordinal 2 local-verified follow-ups (`B1`–`B3`): streams candidate manifests via `importer.WriteCandidateManifest` (preserving `source_intent` and author-supplied `references`/metadata), returns the captured `app.Execute` response directly from `AcceptTextCorrectionIdempotent` for concurrent same-key retries, and recognizes `/correction-draft` (`draft.document_id`) receipts in `sqlite/purge.go`.

## Executed Verification Summary

- `make test-prepare` PASS, `make test-unit` PASS (`go-unit` + `266` pytest unit).
- Targeted `-race` Go tests after `B1`–`B3`: `internal/application/manager` PASS (`1.386s`), `internal/adapters/http/manager` PASS (`1.368s`), `tests/integration/manager` PASS (`8.776s`).
- `make test-int` PASS (`472` Go integration specs + `137` pytest contracts).
- `make test-e2e` PASS (`29/29 e2e-system` + `4/4 e2e-ui`).
- `python3 -B docs/testing/validate_docs.py` PASS (`0` issues) and `git diff --check` PASS.
