# Cockpit operation contract

[TASK-014-01](../tasks/EPIC-014/TASK-014-01.md) maps existing Haeryong
dispatch at `fd7823b521b3e685c5e8799fd82bf606595e51a0` to Gul's
[Aquarium interface set v1, revision 1.4.0](https://github.com/irootkernel/gul/blob/057ea9ca09c8bb7669deb51ec293d7725afe6006/docs/aquarium-interfaces/README.md)
at `057ea9ca09c8bb7669deb51ec293d7725afe6006`. This candidate changes
contract documents, machine vectors and test specs. Socket, renderer and
remote policy implementation follow under their implementing owners.

## Route audit

The [Endpoint catalog](../contracts/http-api.md#endpoint-catalog) records
the full paths and separate query names. The Writer transcribed the routed
method/path pairs directly from the concrete Go dispatch, checked both sides
of each conditional branch and compared the resulting multiset to
[operation-manifest.json](../../tests/contracts/operation-manifest.json).
Ginkgo specs audit response behavior. Pytest independently reads the
documentation tables and rejects missing, extra, duplicate and changed
method/path entries.

| Go dispatch source under `internal/adapters/` | Pairs | Branches audited |
| --- | ---: | --- |
| `http/auth/handler.go` | 16 | Pairings and decisions/poll, session reads/revocations, job list/detail/resume/cancel, receipt and events. Status delegates to configuration. |
| `http/configuration/handler.go` | 11 | Status, configuration, retention eligibility and audit each GET/HEAD. Configuration plan create/commit and clock reconciliation are POST. |
| `http/v1/handler.go` | 51 | Capabilities/providers/search; projects/sources; documents/versions; inventory/file/metadata/package/bootstrap; evidence and assessment views; personal position/preference reads and writes; version render sessions and `POST /api/v1/render-delivery/principal-end` (`render-principal-end`). Both evidence history forms are GET-only. |
| `http/v1/{references,backlinks,overlays}.go` | 13 | Reference list/resolve, backlinks, index validation, related and topics GET/HEAD. Index rebuild is POST. |
| `http/v1/{review,annotations,lifecycle}.go` | 27 | Review/history, Revisit, Notes/history/body/context, Trash and plan reads GET/HEAD. Exact state writes, note create/edit/delete and lifecycle plan create/commit. |
| `http/imports/handler.go` | 13 | Upload collection/detail and entry/range/pin reads GET-only. Upload staging, entry PUT, sealing/abandon, import/validation and context POST/GET. |
| `http/imports/generation.go`, `http/v1/drafts.go` | 18 | Generation admission, draft list/detail/history/files/file, PATCH replace/reject, POST publish/reject/retry, draft render open and renew POST, close DELETE. |
| `http/imports/questions.go` | 17 | POST admission. Version question list, question detail/answers/context/text and answer detail/body/citation source GET/HEAD. |
| `http/source/{handler,capture}.go` | 15 | Project registration, capture, source verification aliases and observation POST. Source capture detail/reads/diff and retained source reads GET/HEAD. |
| `http/scans/{handler,maintenance_report}.go` | 12 | Scan admission, finding decisions and overlay undo POST, topic assignment PUT, findings/report/members/items GET/HEAD. |
| `localcontrol/{control,bootstrap,workflow_grants,copies,authoring}.go` | 10 | Identity, stop, pairings/decisions, workflow grant create/exact read/revoke, copy request and authoring. Collection workflow-grants is POST only. |
| **Total** | **203** | **193 `/api/v1`, 10 `/local/v1`.** |

The audit uses the concrete handler behind the auth adapter's protected
chain and checks feature-conditional dispatch before its
`futureRoutes` fallback. Prefix claims without a success branch contribute
no operation. Root `GET /health/live`, browser `OPTIONS`, static/SPA
responses and the separate `/__haeryong/*` renderer remain infrastructure.
The audit reads checked-in Go and starts no product listener.

## Wire modes

- Ordinary JSON uses the [native envelope](../contracts/schema-registry.md#aquarium-native-envelope-and-digest).
  Capture reads can return `{data, error: null}` without `request_id`.
  Configuration failures include `data: null`. Liveness returns bare
  `{"live":true}`. HEAD, 204 and 304 carry no body.
- Gul's pinned `router/library.go` requires body `none`, empty preconditions
  and no confirm for the three version render-session operations. Version
  open and renew return JSON. Version close returns 204 with response mode
  `none`, which the close branch in `router/library.go:129-130` accepts.
  The remote-eligible draft open takes JSON `{page_path}` and requires `If-Match`.
  Draft renew returns JSON, and draft close returns 204 with response mode
  `none`. Both opens are principal-bound. `POST /api/v1/drafts/{id}/publish` and
  `POST /api/v1/drafts/{id}/reject` are remote-eligible (`remote: true`), while
  `PATCH /api/v1/drafts/{id}` stays Mac-only (`remote: false`). TASK-014-03 owns
  `principal_end` (`render-principal-end`, `remote: false`).
- `PUT /api/v1/uploads/{id}/entries` binds `operation: "upload-entry-put"`
  and the `application/octet-stream` shape. File chunk offset uses
  `Haeryong-Upload-Offset`; chunk digest, optional total length and final
  marker use the declared headers. Gul's local stream route selects
  `kind=file`. Native directory and symlink JSON cases remain available to
  existing clients on that same route.
- `POST /api/v1/contexts` binds `operation: "context-create"` and the
  `application/json` direct-stream shape. Gul's first-release manifest
  leaves it Mac-only. Native `text/plain` direct and `input=upload`
  reference-body forms retain their contract. Both stream entries have
  JSON replies, no confirm and no principal binding, as required by Gul
  `router/router.go` and `contracts/manifest.go`.
- Event follow is blocking GET/SSE. `transport=poll` selects the existing
  JSON cursor mode on the same route. Version file GET can return directory
  or link metadata as JSON; regular files are streams. Exact source and
  saved content may stream after the route's own authority check. A private
  fresh context proof yields 304 with the binding marker.
- Review, Revisit and personal state edits use either strong `If-Match`
  or create-only `If-None-Match: *`; both headers are allowlisted and the
  native handler requires exactly one. The manifest precondition list has
  conjunctive semantics.
- `GET/HEAD /api/v1/providers` uses `read_with_effect` under Gul §5.2.
  The query adapter invokes the installed Codex driver's explicit status
  preflight over stdio. The driver checks version, account and effective
  configuration, then requests account rate limits and the model catalog.
  The authenticated quota lookup can use provider credentials over the
  network, so the declaration includes `active-probe` and
  `provider-network`. It stays Mac-only, uses no idempotency key and
  carries no provider-spending marker. The audit made no live probe.

## Response sensitivity

[response-sensitivity.json](../../tests/contracts/response-sensitivity.json)
has one entry for each of the 126 remote-eligible GET/HEAD reads. Member
paths address projected data leaves, with `[]` denoting array members.
HEAD entries declare only selected response headers. Events declare the
SSE/poll record leaves, including resync, and expose no raw payload.
Named-content entries identify the exact authorized content resource and
carry only declared headers. Gul serves it through qualified isolated or
inert attachment delivery. If the endpoint also returns a JSON DTO, that
mode projects the DTO's separate leaf allowlist.

The Library operation identities and their selected DTOs follow Gul's
`internal/cockpit/contracts/haeryong_projection.go` for Status,
Capabilities, projects, documents, versions, files, search, annotations,
Review and Revisit. The remaining entries specify Haeryong's ceiling for
Gul E21. Gul §11 requires a registered per-operation server projection and
denies unknown fields, including nested fields. Strings such as title,
note text and snippets stay escaped and inert. Configuration host paths,
destinations and `external_base_url`, the status listener object, receipt
`result_metadata`, native `error.details.principal_id`, and raw source
metadata are explicitly Mac-only. The contract vectors return no native URLs,
credentials or raw passthrough objects to a browser. The E21 handoff owns
application of these allowlists outside Gul's already reviewed Library DTOs.

Maintenance report exposes `job_id`, `etag` and explicit
`snapshot_basis` leaves from `internal/domain/maintenance_workflow.go`.
Its metric flags use the four keys emitted by the legacy report and measured
snapshot writers. Configuration remains Mac-only. The path exclusions use
the native envelope's `data.configuration` root, `<project_id>` for a project
map key, and `[]` for actual arrays, including renderer mapping upstreams.

## R3-10 Go error audit

The [registry reconciliation](../contracts/schema-registry.md#r3-10-error-branch-audit)
keeps one row per code and canonical HTTP status. Literal equality holds
for each single-branch native HTTP error code. Multi-branch codes follow
the R3-10 conservative rule `retryable: false` plus a non-`retry` class.
The audit checks alternate HTTP statuses as well as alternate flags.
Some codes are declared for fixture, CLI, provider/job or future responses
and have no emitted product error-envelope tuple.

| Writer | Actual status and retry branches |
| --- | --- |
| `http/auth.failWithAI` | 401 auth-required/expired/revoked, 403 origin/forbidden, 400 invalid, 404 missing, 428 required, 412 stale validator, 409 conflict/transition/reconciliation and 503 feature disabled all false. 429 rate limit and default 503 service recovery true. AI-disabled and reference-timeout detail overrides preserve the code. |
| `http/imports.fail` | 401 auth variants, 403 origin/forbidden, 400 invalid target/request, 404 missing, 428 missing sentinel or typed header, 412 precondition, 409 conflict/transition/reconciliation/input/version/immutable-version and 422 hash/package false. 503 feature disabled false. 503 recovery/exhaustion/file-access/interruption true. Question admission refusal stays 403/false and carries authority-scoped detail. |
| `http/source.fail` | 401 auth variants, 400 invalid/location, 403 denied, 404 missing, 412 precondition, 409 source unavailable/conflict/transition/reconciliation and sentinel 428 false. Typed missing header can retain the default true flag at 428. Storage exhaustion, I/O, content verification, interruption and default recovery true at 503. `os.ErrNotExist` is 409 source unavailable here, 503 file access in v1. The saved-failure path preserves its original status/body. |
| `http/scans.fail` | 401 auth variants, 403 origin/denied, 400 invalid, 404 missing, 428 sentinel or typed missing header, 412 precondition, 409 conflict/transition/reconciliation and 503 feature unavailable false. 429 rate limit and default 503 recovery true. Typed finding branches produce 409 transition/operation/version conflict or 428 missing precondition, all false. |
| `http/configuration.ServeHTTP` failure closure | 400 invalid/retention shape, 401 auth variants, 403 denied, 404 missing, 428 retention key missing, 412 validator and 409 stale plan/conflict/reconciliation false. Default 503 recovery true. Configuration retains null data on error. |
| `http/v1.failure`, `failureCode`, file/draft delivery | 400 invalid request/enum, 401 auth variants, 403 denied, 404 missing/unknown render session, 409 conflict/reconciliation/transition/stale plan, 410 target gone, 412 precondition, 416 range rejection and 428 missing precondition false. 503 content integrity/exhaustion/file access/interruption/default recovery true. Renderer transient owner is 503 recovery true, renderer repair fallback is 503 recovery false, unsupported account/ingress is 503 feature unavailable false. Closed/stale/denied/exhausted/bind render transitions are 409 false. Search/reference/backlink 503 normalization emits recovery true. A failed `ServeContent` size seek takes the version/draft fallback to 500 invalid request false. |
| Protected local control | Bootstrap and workflow failures use a code without a retry flag. Workflow reports missing/expired/revoked as 401 auth required, and integrity/feature/recovery as 503. The copy switch's default 503 with an injected origin sentinel is exercised separately from its bare header/proof refusals. |
| `application/source/verify.go` and `observe.go` | Shared stored envelope always writes false. Verification can settle 400 invalid referenced text, 401 auth, 403 denied, 404 gone, 412 policy fence, 503 recovery or file access. Observation covers 400 invalid page, 409 unavailable source, 412 fence, 503 recovery or I/O. Managed capture adds committed 503 exhaustion false. |
| `application/scan/decisions.go` and `application/questions/service.go` | Saved finding refusal is 409 transition/conflict/version or 428 validator, false. Saved question admission refusal is 403 forbidden false. Private principal detail stays on the Mac. |
| `adapters/sqlite/source_capture_recovery.go` | Interrupted startup capture saves 503 recovery false. The unit audit inspects the inline Go writer and its `CompleteOperation` response literal. Existing database recovery checks retain their persistence layer. |

The C2 source unit invokes `failCapture` with `ENOSPC` and checks the
failed capture and exact non-retryable 503 `RESOURCE_EXHAUSTED` receipt
submitted to the storage port. The existing SCAP35 persistence spec covers
that error from an actual capture request with real SQLite. C2 selects the
unit spec.

The v1 unit exercises `http.ServeContent` with a failing seeker and
observes 500 in the real delivery writer. It passes `INVALID_REQUEST` to
`failureCode` to check serialization. The production version and draft
fallbacks select that code in `http/v1/handler.go` and `http/v1/drafts.go`.
That handler selection is a source-audit finding. The unit directly drives
the seeker, delivery writer and envelope helper.

Eleven registry codes have no direct production HTTP helper mapping:
`DESTINATION_CONFLICT`, `PROVIDER_OUTCOME_UNKNOWN`, `REVISION_UNAVAILABLE`,
`UNSAFE_PATH`, `INVALID_EVIDENCE`, `VIEWER_PROFILE_UNSUPPORTED`,
`BUDGET_EXHAUSTED`, `PROVIDER_QUOTA_EXHAUSTED`, `PROVIDER_UNAVAILABLE`,
`UNSUPPORTED_SCHEMA` and `INVALID_STATE_SCHEMA`. Their rows use the
registry defaults. This is a different set from the 11 codes absent from
the selected schema's `error_http`.

Gul's `ClassifyServiceError` resolves the code and status together.
`UNKNOWN_TOOL_ERROR` is the fail-closed outcome for an unregistered pair.
Positive retries require a `retry` action and a matching native bit, per
`contracts/errors.go`. The alternate status and retry-flag cases are
included in the pinned consumer probe.

## R1-19 digest and freeze scope

The [schema registry](../contracts/schema-registry.md#aquarium-native-envelope-and-digest)
declares a single `json-schema-2020-12` entrypoint under `tests/contracts`,
`schema.json`, with zero external references. Hash its exact bytes.
Current SHA-256 is
`df72f0f7ed9583786f1c3105210d56642723c1ac5146173ed5a40200f4612fac`.
The tests check the official two-byte `{}` vector and the existing
schema's selected registry overlap. The operation manifest has a separate
raw-byte digest. See [the selected file pins](../../tests/contracts/README.md#cockpit-operation-contract-task-014-01).
The [original contract freeze](contract-freeze.md) retains its selected
schema/fixture/calibration scope. The new vectors extend the selected
fixture set without modifying the existing schema or requalifying G-CONTRACT.

## Downstream handoff

- TASK-014-02 serves the checked-in operation manifest byte-for-byte at
  `GET /aquarium/v1/operations`. Describe declares `haeryong.v1`, the
  raw schema and manifest pins, and literal `features.<key>` capabilities.
  It implements the owner-only socket and shared principal namespace.
- TASK-014-03 handles render binding, origin delivery and principal end.
  Current native version and draft wire variants retain their current behavior.
- [Gul E21](../epics/EPIC-014.md#gul-e21-router-handoff) owns remote
  trash/purge-only commit validation against the exact server plan, Mac-local
  admin confirmation, projection enforcement and the default-off remote
  provider-spending toggle. The pinned Gul sources are read-only inputs.

## Candidate verification

The focused Go label audits HTTP and receipt writers. Canonical
`make test-int` runs with `HAERYONG_GUL_CONTRACT_SOURCE` unset and covers
the catalog/manifest, sensitivity, error inventory and envelope fixtures.
A separate opt-in pytest invocation selects the exact clean Gul checkout
through that variable. The probe exercises Gul's real `ReadManifest`,
operation, route and static-error validators, stream shape matching,
digest and fail-closed classification.

No full aggregate, persistence or E2E run was selected. Offline manifest
compatibility neither establishes Gul E21 routing nor qualifies a live
socket, renderer, provider or physical device.

### Executed C1 checks on 2026-12-03

Darwin ARM64, Go 1.27.1 and Python 3.14.6. The C1 operation manifest
SHA-256 is
`4245f357ef84b0acf5124b941ca5f90e8a45053f8a88bab12549c0881a89e24a`.

| Check | Exit code | Observed result |
| --- | ---: | --- |
| Focused Ginkgo command below | 0 | 230 unit specs across 11 suites passed with the race detector. |
| `make test-prepare KEEP_GOING=1` | 0 | Formatting, Python syntax and test layers, selected digests, docs, module verification, vet, dependency boundaries and all four cross-builds passed. |
| `make test-int` | 2 | Its Go leaf exited 1. In `cmd/haeryong`, 7 integration cases passed and 13 failed on denied loopback binds. The fail-fast runner did not execute the other 8 Go suites or the Python leaf. |
| CO's unsandboxed `make test-int` | 0 | On C1, 111 selected Go specs and all 144 Python cases passed. |
| Python integration leaf below | 0 | All 144 passed, including 131 contract tests, 18 cockpit tests, and the real pinned Gul parser and negative vectors. This does not make the Make integration stage pass. |

The first prepare attempt exited 2 because the new questions suite
entrypoint had the wrong filename. The first focused unit run passed the
same test code before that filename correction. An overlapping retry of the
unit and Go integration suites exited 1 on the shared scans package. The
serialized unit command passed on the final layout.

The focused Go command from the repository root was:

```sh
go tool ginkgo --race --label-filter=unit \
  ./internal/adapters/http/{auth,configuration,imports,scans,source,v1} \
  ./internal/adapters/{localcontrol,sqlite} ./internal/application/{questions,scan,source}
```

The independent Python leaf used the Make stage's environment and exact test
selection. `$run` was its private integration run directory and
`HAERYONG_GUL_CONTRACT_SOURCE` selected the read-only pinned Gul checkout.

```sh
.venv/bin/python -B -m pytest -x --strict-config --strict-markers -W error \
  --haeryong-progress "$run/pytest-integration.progress.log" \
  --basetemp "$run/pytest-tmp" --junitxml="$run/pytest-integration.xml" \
  tests/contracts docs/testing/test_validate_docs.py
```

The historical sandbox result records the original loopback restriction.
The later Coordinator run establishes C1 integration passage.

### C2 correction and pinned consumer probe

Correction `t01-corr-01` produces candidate `t01-c2`. Its selected contract
inputs have these exact byte identities.

| File | Bytes | SHA-256 |
| --- | ---: | --- |
| `operation-manifest.json` | 71396 | `7638e47e7ceeb171944ec3bb7be1f2456fe4306913251ed26600deddca84ae4c` |
| `response-sensitivity.json` | 34237 | `7f9af552220102cef914fb0c393eb5e7b09d0e454e10e517b68c7ab6ce357592` |
| `test_cockpit_contract.py` | 24951 | `82af3f4ba02f9fb79a0dd8cb5b06fa56823e420ad709218fe32fd0fbcedb2e2d` |

The Writer ran this opt-in probe with Go 1.27.1 and repository Python 3.14.6:

```sh
HAERYONG_GUL_CONTRACT_SOURCE=/Volumes/RootKernel/RootKernel/aquarium-tools/gul \
  python3 -B -m pytest tests/contracts
```

Exit 0, all 131 contract cases passed, including 18 cockpit cases and the
real parser probe against Gul `057ea9ca09c8bb7669deb51ec293d7725afe6006`.

| C2 check (2026-12-03) | Exit code | Observed result |
| --- | ---: | --- |
| Focused affected Go unit Ginkgo `--race` (`internal/application/source`, `internal/adapters/http/v1`) | 0 | 74 specs passed across the two modified Go audit packages. |
| Opt-in pinned Gul consumer probe (`HAERYONG_GUL_CONTRACT_SOURCE=... pytest tests/contracts`) | 0 | 131/131 contract cases passed against Gul `057ea9ca09c8bb7669deb51ec293d7725afe6006`. |
| `make test-prepare KEEP_GOING=1` | 0 | Formatting, Python syntax and layers, digests, docs, vet, dependency boundaries and four cross-builds passed. |
| Coordinator unsandboxed `make test-int` on frozen `t01-c2` | 0 | Go integration `--race` and Python integration leaf (144/144) passed (`Stage integration passed`). |
| `python3 -B docs/testing/validate_docs.py` (after closeout record overlay) | 0 | Document index, frontmatter, dependency order and assertion inventories valid. |

### Delegated acceptance

Independent affected assessments from the Task Evaluator, Reviewer TO #2 and
continuous Epic Evaluator passed on frozen `t01-c2`, with Coordinator product
review confirming all five assertions (`T-014-01-01` through `T-014-01-05`),
R3-10 reconciliation and zero production Go runtime edits. The factual closeout
record overlay edits only documentation status/evidence records while keeping
all contract vectors, Go test specs and schema bytes identical to verified
`t01-c2`. TASK-014-01 is `done` under delegated member acceptance; socket,
principal, renderer, transport and context-ref delivery remain with
TASK-014-02 through TASK-014-05.
