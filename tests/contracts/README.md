# Selected executable contract baseline

This directory is the one machine field authority for the selected TASK-001-06
initial contract baseline, recorded in bounded G-CONTRACT `pass`. `schema.json` supplies closed typed shapes, shared enum
vocabulary and HTTP error mappings; `config-default.json` supplies the selected
configuration example. The semantic Markdown registry delegates these fields
here. `contract.py` validates those same definitions for package, request,
configuration and fixture-client/model representations. It intentionally rejects
unsupported JSON Schema keywords rather than silently weakening validation.
It is a small fixture interpreter, not a general JSON Schema implementation.

`cases.json` preserves all24 original C1–C5 expected results, five supplemental
groups, eleven authority/implementation owners and nineteen future UI actions.
`test_contracts.py` executes each declared row/group through actual data/state
assertions. `run.py` verifies coverage and retains a structured result and source
hashes at an explicitly supplied new private absolute report path:

```sh
python3 -B tests/contracts/run.py --report /absolute/private/new-contract-results.json
```

Python 3.11 or newer, pytest and PyYAML from root requirements-test.txt are required. Dependency preparation is separate from test execution.
The [readiness record](../../docs/testing/contract-freeze.md) gives actual results
and current acceptance state. These tests never start a listener or call AI.

## Concrete selected choices

- Requests/configuration and structural metadata use closed fields; extensible
  authored display/payload bytes remain ordinary content. Missing is distinct
  from explicit null. Integers reject booleans/fractions; byte sizes are canonical
  nonnegative decimal strings. Nullable objects use an explicit object-or-null
  union, never an empty-object sentinel. Unknown preview extensions remain files.
- An empty upload checkpoint is generation1, SHA256 of empty bytes, accepted
  bytes `"0"` and `complete_input:false`. Equality is all four typed fields;
  equal-checkpoint new seal keys link the one job. Checkpoint representation is a
  contract fixture, not a claim about a production transport's inventory storage.
- Principal-wide lowercase unquoted UUID operation keys identify a request;
  upload-create U, seal S and final I are distinct. Future consumer Q in an object
  target is semantic data, not U's receipt identity. Route plus validated semantic
  body are deterministically UTF8 JSON serialized with sorted keys, no whitespace,
  finite values and SHA256. Equal payload/metadata through another upload is
  equivalent; changed caller title, project, base, IDs or metadata conflicts.
- Import requires `document_id`; null creates a document. The first valid
  reservation captures project/document/version/base, generated time and title,
  schema/normalizer version and original omission markers once. A transport ID
  cannot replace semantic identity. Tests use a fixed explicit fixture clock;
  that clock is not a runtime timestamp policy. Explicit optional metadata
  document/project/version/base IDs must match the once-normalized request
  identities before reservation/adoption/publication; omitted IDs remain valid.
  Completed replay keeps its original result before stale defaults are reevaluated. Matching metadata references
  resolve exact sealed bytes and the bound final operation/action/target before
  adoption; inline and object inputs share the metadata shape.
- Current authorization precedes receipt replay. A completed identical receipt
  replays before stale base evaluation; different semantics conflicts. New work
  checks base before immutable publication. Wrong purpose/target or malformed
  fields fail before staging; existing explicit version with changed immutable
  bytes is `IMMUTABLE_VERSION_CONFLICT`, separate from base/fingerprint/hash
  conflicts. Natural configuration-plan IDs and aliases share that same
  principal-wide namespace; cross-family collisions fail with OPERATION_CONFLICT
  in both directions, including an alias-first commit. Error pointers identify the submitted field. Cross-field precedence
  and current authority checks are exercised, not inferred from prose matching.
- Seal cancel fences until confirmed worker stop, retaining accepted bytes.
  Abandon prevents writes/adoption/finalization while retaining active/recovery
  and adopted references. List excludes checkpoint/error/ranges; detail adds
  their exact nullable fields and cursor URLs. `pin_summary` contains nonnegative
  counts for staging, adopted, active_work and recovery, not a proof of real GC.
  Unavailable sealed context/body/metadata detail stays readable with truthful
  unavailability and a nullable sealed object reference; consumption/adoption
  still requires reusable bytes.
- Configuration validates strict JSON/YAML, duplicate keys and unsafe tags,
  anchors/aliases/merges; manual/interval/calendar fields, cron/timezone, exact
  origins and distinct renderer origins are checked together. Project overrides
  merge objects and replace arrays against inherited validated defaults.
  Configuration and source-permission revisions remain separate; impact plans
  require confirmation and stable replay. No global configuration is modified.
- Directory/ZIP/single-file fixtures preserve complete paths/bytes, implied and
  represented empty directories, symlink text, Unicode/case and hidden/unknown
  files. Canonical inventory is exact-path UTF8 order with compact JSONL arrays,
  decimal byte sizes and file hashes. Exact lookup wins; unique NFC-equivalent
  fallback is allowed, ambiguity fails. Symlink resolution stays within snapshot.
  No manifest, index, extension allowlist or content count/size/depth cap is added.
- Citation observed_input must match an actual producing-attempt observation;
  posthoc checks have their own successful exact target record. Partial/zero or
  unavailable coverage never becomes aligned. Exact prior-result references are
  explanation only, not evidence that the new source was checked. The shared
  validator also enforces their existing cross-field identity rule: a non-null
  region requires an exact page; null/null permits a whole-version reference. Unknown
  required state/authority fails safely; only optional nonauthority response
  additions are directionally ignorable. Disabled capabilities report
  `FEATURE_NOT_READY`.

Selected UTC timestamps follow [RFC3339 calendar/clock semantics](https://datatracker.ietf.org/doc/html/rfc3339#section-5.7)
and validate Gregorian dates and clock bounds with ASCII
four-digit years, including year0000, and preserve arbitrary fractional digits
without conversion or truncation. The existing uppercase T/Z representation is
retained. Announced positive leap seconds are accepted at23:59:60 only on the27
[IERS leap days](https://hpiers.obspm.fr/iers/bul/bulc/Leap_Second.dat) known
through Bulletin72 (July2026); the shared validator includes
these factual dates rather than a runtime network dependency. Existing parser
owners TASK-002-04/05 must incorporate later announcements and repeat their
regressions; no prediction or new product policy is introduced.

## Calibration and digest scope

`calibration-plan.json` is the unchanged pre-run declaration: real selected
SQLite driver/engine, synthetic workload, all40 queries, metrics and threshold
miss dispositions. `spikes/stack/calibration_test.go` executes it only when a new
private output directory and observed hardware JSON are explicitly configured.
The ordinary stack suite skips this opt-in test; its actual separate execution
is recorded in readiness. The fixture uses temporary databases and no daemon.

TASK-011-03 adds optional immutable-purpose/project-name fields to search hits
and the closed six-value `document_purpose` discovery selector. Unclassified is
valid only as a filter; omitted metadata stays absent. The embedded runtime
schema and selected schema agree, and the purpose/search contract tests preserve
legacy shapes while checking invalid supplied values. The selected manifest
records the changed machine-schema and purpose-test identities. This additive
fixture revision passes no runtime or UI gate.

The subsequent Task03-owned document-summary parity correction explicitly selects
optional `query_document.document_purpose`, `project_name_snapshot` and
`purpose_version_id`, already produced under the canonical HTTP contract. The
stored-purpose enum stays five values; an unclassified readable version omits
purpose while its snapshot/basis may be present. All three members are optional,
existing required members stay required, null/non-string/invalid supplied values
and unknown members remain rejected. Canonical and embedded definitions change
together. The registered purpose-contract matrix exercises legacy/current shapes,
individual omissions, all five purposes, each invalid field, unchanged required
members and embedded equality. This is an explicit selected-fixture revision:
`manifest.json` refreshes only the selected schema and purpose-test identities,
with the same digest domain, contract/runtime schema1.0 and APIv1. It neither
changes response meaning nor passes a runtime/Reader/provider gate; the complete
public scan regression is separate evidence in the purpose-discovery record.

`manifest.json` covers exact selected machine definitions, defaults, tests,
model/interpreter, coverage matrix, predeclared calibration plan, calibration
implementation and pinned module files. It excludes itself, status documents,
this README and derived docs/MANIFEST, avoiding self-hashes and status cycles.
Its version names this fixture contract, not a product release or deployed
runtime compatibility. Digest changes require an explicit recorded contract
revision; later implementation owners repeat their actual feature checks.

Pure in-memory models, copied recovery snapshots and synthetic caller journals
are contract assertions. They are not a durable receipt ledger, crash/power-loss
proof, streamed importer, provider attempt budget enforcement, real owner UI or
production recovery. SQLite CAS/rollback is actual temporary-database evidence;
production storage/restore belongs to TASK-002-02/04/05 and EPIC-005. Real
private/browser/native/provider proof remains in the original owning gate
records and is not replaced by these fixtures.

## Whole-Epic IR1 authority correction

The first whole-Epic static review found an omitted C1-03 consumer branch after
the original29-method pass. Body `evidence_verification` creation already used
`source.read`; adoption now uses that same existing action scope, rather than
requiring owner authority. Schema1.0/APIv1 and the11-entry digest domain remain
unchanged. This is a recorded selected-model correction, not a new product
authorization policy or release.

The original C1-03 method now executes create, write, complete, settle and adopt
with the declared source/version-read authority at creation and adoption. The
existing seal model has no authority argument and remains a pure contract
abstraction. Missing source-read authority is forbidden; mismatched operation,
action, version or evidence targets produce the existing typed binding error
when the caller otherwise has that action's authority. Every rejected branch
compares the complete model state, including bytes and pins. The successful
consumer adds exactly one adopted pin and retains the exact target and bytes.
All29 current methods pass; the original passing methods and later failing
baseline are separate evidence. Only model/test digest entries changed. No
calibration, source-generation or provider execution was repeated.

## TASK-002-05 selected response extension

The existing request/config/author-metadata shapes and schema1.0/APIv1 remain unchanged. Additive current query/list/bootstrap/config-view/staging-summary definitions now select previously provisional read fields, including per-item validators and nullable cursors. The current additional pure fixture validates those shapes and rejects direct-array lists/missing validators/numeric byte sizes. Actual authenticated SQLite/HTTP and CLI query/transfer/configuration regressions live in the production test packages and are recorded in [Task05 evidence](../../docs/testing/query-cli-configuration.md); they are not replaced by this pure fixture. The existing manifest digest domain remains unchanged and its schema/test digests reflect this recorded extension.

## Common-contract framework migration

The root common test setup migrates this selected suite from unittest to native
pytest fixtures and assertions. Existing case/group IDs, model behavior,
runtime schema1.0 and APIv1 remain unchanged. The pytest coverage/report hook is
added to the selected manifest digest domain, and the runner/test/hook digests
are refreshed as an explicit test-harness revision. Earlier executed results
remain historical evidence for their original snapshots; a fresh common gate
must execute the migrated candidate. The root TESTING.md owns the current runner
and dependency commands. No provider, browser, calibration or product acceptance
is established by this framework migration.

## TASK-004-01 additive source contract selection

The source extension keeps contract/runtime schema 1.0 and the original C1–C5
matrix intact. Catalogued verification/history/coverage/status delivery, result
bytes_origin, missing-detail keys and event bodies are additive; the new
source-observation route and selected project-source projection are additive
provisional contracts. The exact migration-7 storage/selection semantics remain
in the Markdown registry/data model and production Go persistence specs.

Selected definitions add project registration/sources, verification request/result
and history, stable pending result, observation request/five-field recorded scope,
source rows/result, applicable/coverage pages and attempt query, source status,
event bodies and 404 detail fields. The frozen applicable.scope stays three
fields. Five fixture-client groups exercise positive and rejecting representations;
they do not simulate Git, durable receipts, permission filtering or A/C selection.
The schemas fix structural fields, not every cross-field/runtime constraint:
UTF-8 byte bounds, nonblank names, unique/effective source selection, committed
capture/attempt ownership, source ordering and cursor binding are also checked by
the production source/query/HTTP specs. Typed query fixtures use integer limit;
the actual HTTP query encodes it as decimal text. The generic assessment history
row remains selected for future producers; this Task returns empty history.

`manifest.json` records the changed schema/test byte counts and digests. Its
existing domain/exclusions are unchanged. Run with the already prepared virtual
environment (`.venv/bin/python -B tests/contracts/run.py --report ...`) when the
system Python lacks pytest; this performs no dependency installation. The
[source evidence record](../../docs/testing/source-observation.md) separates
these synthetic contracts from browser/native and final Supervisor gates.

TASK-004-01 Part B correction adds the omitted evidence_item_view and optional
evidence_view_excerpt definitions, with a fixture group for inline data,
digest-only excerpts and no excerpt. data_base64 is optional, never nullable;
the bytes hash remains required. Runtime retained-byte authority and the 64 KiB
inline decision stay covered by the production query specs. The manifest digest
revision remains additive within runtime schema 1.0.


## Static search foundation selection

TASK-004-02 M1 adds provisional closed search shapes and required safe
`index.reasons`, plus additive `derived_index` job.kind. The feature-named
`test_search_contracts.py` is selected by `run.py` with the existing contract
suite; cases/report and manifest cover it. SC08 exercises omitted/extra/null fields,
unsafe reasons, numeric/nonpositive counts and query controls; SC11 preserves the
existing workflow.scope. Runtime schema 1.0, author metadata and the historical
calibration plan remain unchanged. The fixed [worksheet](../../docs/testing/search-relevance-worksheet.md)
is declared before tuning; no production search results are asserted here.

M4 implements the already selected search shapes in authenticated HTTP and CLI;
no schema, author metadata, scope action or historical calibration-plan field
changes. The worksheet now records bounded X09/calibration observations separately
from its unchanged predeclared oracle, so its selected digest is refreshed.
Production service/SQLite/HTTP/CLI and public-import evidence remains outside this
pure fixture suite, in the static-search implementation record. This is an
additive implementation/evidence update within schema 1.0, not a product gate pass.

## Private ingress extension (TASK-007-01)

The additive bootstrap delivery enum `private_renderer_origin` and construction
`private_https_renderer_origin` select the
same version/session handoff shape for supported private browsers. Configuration
fixtures now normalize browser-equivalent HTTPS origins, keep external HTTPS
port bounds separate from local nonprivileged listeners and reject duplicate
version/upstream/origin ownership and ambiguous Host authorities. Existing
schema1.0/APIv1 identities and the manifest digest domain remain unchanged.
Updated machine/model/test digests record this explicit extension; pure fixtures
do not prove proxy reachability, real browser rendering or device qualification.
The production and web proof belongs to
[private ingress evidence](../../docs/testing/private-ingress.md).

## Scoped freshness selection (TASK-008-03)

This additive selected-contract revision permits all four produced coverage
outcomes, immutable semantic history fields and an optional nullable document
`freshness` projection. Review remains independent. The existing source fixture
group checks exact contribution identity fields, unknown outcome/field rejection,
published origin and document projection/null shapes. The four affected embedded
configuration definitions are byte-for-byte equivalent as parsed JSON to the
machine authority. Runtime schema 1.0/APIv1 and the manifest digest domain are
unchanged; the selected schema/test digests record this explicit revision.
Production capture, fixed membership, continuation and application policy are
tested separately; these pure shapes do not establish real-provider or UI proof.


TASK-008-04 adds selected closed management anchor/effect/page definitions and
extends the existing registered scan contract test with approval-actor/origin and
invalid-state checks. The closed available/unavailable union rejects hidden
identity/payload fields on unavailable rows; topic new/legacy basis remains
explicit. These are schema checks, not lifecycle privacy or semantic proof.
APIv1/package1.0 and the original semantic producer remain
unchanged. The selected manifest records the exact changed schema/test bytes;
pure fixture success does not establish application or corpus quality passage.

## Task06 maintenance and linked draft shapes

The existing closed schema includes optional measured/legacy ScanReport snapshot
basis, current-authority report counts and masked member/item pages, immutable
draft lineage and full finding-bound Generation/Retry requests. The selected
maintenance fixture and supplemental semantic cases distinguish unknown legacy
measurements, current versus frozen totals, closed controls and explicit nullable
new-document bases. They are pure contract assertions, not provider or failed-
draft production evidence.

## Profile-local authoring provenance (TASK-011-02)

This additive revision selects the twelfth `job.kind`, `local_authoring`, and
optional closed draft `candidate_origin` values `local_authoring` and
`owner_replacement`. Historical omitted origins retain their original meaning.
The added integration fixture checks closed provenance, embedded enum parity
and rejection of internal workspace intent on the public generation request.
It does not simulate writer leases, provider drain or publication authorization.
Runtime schema1.0/APIv1 and the original C1–C5 cases remain unchanged. The selected
manifest adds this test and refreshes the schema/closed-enum-test exact digests;
actual service/process/recovery proof remains in the Task02 verification record.

## Durable schedule trigger, status and plan-impact selection (TASK-009-02)

This additive selected-fixture revision adds closed `schedule_unchecked_window`,
`schedule_trigger_report`, `maintenance_schedule_state`, `status_scheduler` and
`maintenance_schedule_impact` definitions, plus optional `schedule_trigger` and
`coalesced_triggers` on `scan_report`. Singleton `enum` constraints (`[true]` and
`["recovery_hold_pending_review"]`) preserve the exact literal values within the
fixture interpreter's closed keyword vocabulary while keeping `#/$defs/time` UTC
RFC3339 timestamps and nullable `anyOf` unions strict. Contract/runtime schema1.0,
APIv1 and the manifest digest domain remain unchanged, and `manifest.json`
refreshes only the changed `schema.json` and `test_provider_contracts.py` byte
counts and SHA256 digests. The 112 executed pure contract cases remain separate
from runtime SQLite/dispatcher, E2E, browser and native Wails verification.

## Cockpit operation and renderer contract (TASK-014-01 and TASK-014-03)

The R1-19 schema pin covers the raw single-file schema. The operation
manifest pin covers its exact bytes including `errors[]` and the one
`render-principal-end` action. See the
[historical TASK-014-01 evidence](../../docs/testing/cockpit-operation-contract.md)
and [current renderer check scope](../../docs/testing/cockpit-renderer.md).

| File | Bytes | SHA-256 |
| --- | ---: | --- |
| [`config-default.json`](config-default.json) | 1406 | `87f45319addad7a83fa634d6a0150a1b8f60448d167896ed5b0a70ee0022f58b` |
| [`schema.json`](schema.json) | 293041 | `716ae01b913a9287689a2b1f41bd33d65516119da24bfc17f47bd394cb19f7bc` |
| [`operation-manifest.json`](operation-manifest.json) | 74277 | `9caa9814bae7470a2fb66a1f304a0a8095215ca9c381e7f86906e921809d13f6` |
| [`test_cockpit_contract.py`](test_cockpit_contract.py) | 28674 | `51f9c84664d6e33b439089bb581f2a05232bc8d33be0b01cba26a8e3eea03537` |
| [`response-sensitivity.json`](response-sensitivity.json) | 34819 | `0925edb704cc6ae680b008ddf93ba22c900173c50bfd1976194215d173abe288` |

## Single-port opaque-sandbox contract revision (TASK-017-01)

This additive revision adds `"single_port_opaque_sandbox"` to
`$defs.render_bootstrap.properties.delivery.enum` in both `schema.json` and
embedded `internal/application/configuration/schema.json`, while preserving
exact byte parity between `config-default.json` and
`internal/application/storage/defaults.json` (`ai.enabled: false`), Gul's
unchanged `operation-manifest.json` remote permission ceiling, and
`response-sensitivity.json`'s `remote_error_fields` projection ceiling.
`contract.py` and `test_contracts.py` enforce permanent frozen Companion
(`9271`) and historical renderer-origin reservation (`9272..9273` and prior
`origin-state/ledger.json` loopback/HTTPS entries, including commit-time
revalidation in `Model.commit_config`), automatic `allowed_origins`
reconciliation in `merge_configuration`, strict hostname validation and origin
normalization, single-port Tailscale port alignment (with explicit legacy
`:443` + `:9270` and `renderer_mappings` admission), legacy profile
compatibility (`renderer_mappings`, `renderer_pool`, `:443` + `:9270`,
stale/restored profiles), and field-level validation error pointers for
invalid/conflicting/reserved ports and malformed Tailscale endpoints.
`manifest.json` refreshes `schema.json`, `contract.py`, and
`test_contracts.py` exact bytes and SHA-256 digests. Pure fixtures remain
distinct from runtime delivery and browser/Tailscale verification; see
[single-port contract evidence](../../docs/testing/single-port-contracts.md).

## Gul single-gateway readiness contract revision (TASK-018-01)

This additive revision adds optional `title` and `default_page` to
`$defs.draft_view` in `schema.json` (preserving pre-projection `DraftView.ETag`
byte-identity and unchanged `internal/application/configuration/schema.json` /
SQLite rev `31`), adds `post-drafts-id-reject` (`POST /api/v1/drafts/{id}/reject`,
`remote: true`, `idempotency: "key-required"`, `outcome_lookup: "operation-outcome"`)
to `operation-manifest.json`, promotes draft render sessions and
`post-drafts-id-publish` to `remote: true` while keeping `patch-drafts-id`
strictly `remote: false`, and allows `title` and `default_page` on
`get-drafts`, `get-drafts-id`, and `get-drafts-id-history` in
`response-sensitivity.json` (plus `action_projections` allowlist for
`post-drafts-id-reject` returning `200 OK` `DraftView` + `ETag`). `manifest.json`
refreshes the exact bytes and
SHA-256 digests of `schema.json`, `operation-manifest.json`,
`response-sensitivity.json`, `test_authoring_contracts.py`,
`test_cockpit_contract.py`, and `test_contracts.py`.
