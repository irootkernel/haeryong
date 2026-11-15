# Document purpose and producing-time project names

TASK-011-01 adds admission-time metadata and schema revision 26. The implementing
Task's original assertions remain in its [Task record](../tasks/EPIC-011/TASK-011-01.md);
[EPIC-011](../epics/EPIC-011.md) owns the later authoring and discovery composition.
A purpose is descriptive metadata, independent of personal Review, source evidence,
publication intent and Aquarium acceptance.

## Current behavior

Optional supplied metadata accepts `document.purpose`: `plan`, `result_report`,
`decision_request`, `investigation` or `explanation`. New imports without it are
unclassified. Ordinary revisions, including finding-bound Maintenance generation,
inherit the selected immutable base's purpose unless the request explicitly changes
it. An explicit malformed value is rejected without publication. The upload's
existing `purpose` retains its transport meaning.

`POST /generations` and the corresponding request-file/native request accept the
optional `document_purpose` field. It enters request identity and the normalized
provider invocation. Same-key replay keeps the first normalization; a changed
explicit purpose conflicts. The skill's purpose-specific writing workflow remains
with TASK-011-04.

The service reads the selected project's name in the first accepted import or
generation normalization transaction. It saves that `project_name_snapshot` beside
the existing project ID. Later rename, replay, saved-result continuation, draft
replacement and publication do not look up a replacement name. A separate operation
captures the then-current name. Supplied metadata cannot set the server's snapshot,
and a name never supplies project association, source access or write authority.

Generated manifests and service summaries carry `document.purpose` when classified
and `document.project_name_snapshot` when captured. Version and draft DTOs expose
optional `document_purpose` and `project_name_snapshot` fields across HTTP, CLI and
the shared native/desktop adapters. `features.document_purpose` advertises this
metadata support. [TASK-011-03 discovery](purpose-discovery.md) now adds the separate purpose-discovery capability, server filters and shared metadata controls; this metadata record retains its original evidence scope.

Migration 26 adds nullable version columns without changing earlier migration
bytes or classifying historical rows. Already admitted pre-extension jobs retain
missing snapshots; continuation does not invent a producing-time name from current
configuration. Original payload files and supplied metadata bytes are preserved.
Opt-in metadata exports include the generated manifest; raw directory exports
remain original files. Coherent backup/protected restore preserve version properties
and private admitted generation/draft state through the existing copy engine.

## Verification ownership

- `T011P01` covers all five purposes and absence through admission, rename/replay,
  ordinary revision, immutable reads, restart, metadata export and protected restore.
- `T011P02` covers malformed purposes, forged snapshot/project inputs and changed
  semantic input under the same import key without changing the prior version.
- `T011P03` uses authenticated HTTP generation admission and draft get/history
  DTO reads. Replacement and publication call the application service directly,
  with one labelled offline-provider Execute per generated tree.
- `T011P04` exercises purpose inheritance through an actual finding-bound Maintenance
  generation admission. `T011P05` retains absent metadata on a pre-extension job.
- `T011P06` covers identical explicit versions after a real configuration rename,
  historical inherited-purpose changes, explicit supplied-metadata conflicts,
  unchanged history/Review and stale-base refusal. `T011P07` publishes a consistent
  pre-extension saved import and proves its identical explicit-version convergence.
- `T011P08` positively overrides purpose through import revision, generation
  revision and operation-bound sealed replacement metadata. Historical Review and
  source basis remain separate; the new version is Unreviewed.
- `T011P09` covers a new absent-purpose generation, absent-purpose replacement and
  publication, plus classified direct publication and a classified ready draft.
  Both published versions and the saved ready draft/intent survive actual store
  reopen and coherent backup/protected restore. Both publications are exported
  with original selected payload bytes and generated manifests.
- `T011P10` rejects authenticated malformed/forged generation input and invalid
  operation-bound replacement metadata. Receipt/job/draft/version counts and the
  existing job, draft, publication, source basis and Review remain unchanged.
- `T011M01` covers original-schema25 upgrade, interrupted migration rollback,
  historical NULL properties, retained manifest recovery bytes and reopen.
  `T011M02` covers declaration refusal and malformed persisted classification.
- `T011ID01` checks semantic identity independently of private skill locations.
  The black-box public CLI/HTTP scenario is `tests/e2e/test_document_purpose.py`;
  it validates complete delivered manifest bytes against the machine contract and
  distinguishes an absent purpose key from JSON null.

These scenarios use real SQLite, immutable objects and the existing receipt,
job, draft and copy engines. Their controlled provider is not a real-provider or
purpose-writing-quality observation. Native shared DTO parity is separate from
physical-device, installed-client and actual-authoring proof. Those later Epic
obligations remain unverified until their implementing Tasks execute.
Populated CLI draft and native/desktop DTO parity remain source-derived; the
focused public draft readback here is HTTP.

## Candidate checks

The first focused run failed in new test helpers: the job result's numeric status
was decoded as a string, and a replay assertion compared the request-specific HTTP
envelope rather than the saved result. The next run passed three scenarios but
stopped at the new export fixture's raw-directory path in metadata-bundle mode.
These fixture failures were corrected without relabelling the original runs.

The later purpose/publication cohort and existing draft regressions passed. The
historical-schema fixture then required original-column construction because the
current reader expects schema26 columns after upgrade. Its correction preserves
the old publication event and search work; the targeted schema upgrade,
rollback/restart and original reference-recovery checks passed. Frontend validation
and committed regeneration passed. The next focused purpose/migration/identity
selection passed all eight new Go specifications.

Earlier public CLI/HTTP runs reached all purpose imports, inherited revisions and
matching DTO reads, then stopped at assertions expecting a raw HTTP error code and
metadata pointer in the CLI envelope. The established CLI error is `INVALID_INPUT`
with message `PACKAGE_INVALID`; its field pointer remains outside that projection.
The corrected negative assertion and restart tail passed in the complete common's
public CLI/HTTP purpose scenario.

The first complete common ran prepare, unit, integration, persistence and E2E with
keep-going. Prepare passed. Go selected 1,511 passing scenarios, four failed and
two unexecuted ordered scenarios; six suite-hook records also passed. Python
reported 302 passed and one failed, including all 100 E2E cases passed. This is a
failed aggregate. Its failures exposed missing embedded metadata/query-version
schema mirrors, a historical search-migration comparison that included newly added
columns, a stale-base inheritance lookup that changed the established error, and
an independent fairness fixture sharing eligible work with earlier ordered cases.
Two later ordered reference scenarios were skipped after that fixture failure and
were not counted as passed.

The correction mirrors the exact selected definitions without reformatting other
schemas, compares every original version column while separately requiring NULL new
properties, and inherits only from the selected current target base. A stale base
still reaches the existing authority guard and version-conflict diagnosis. The
reference diagnostic found 65 new queued search jobs and 65 genuinely blocked
references alongside three eligible references retained by earlier scenarios.
Random job ordering could select that prior work. The failed original selected ID
cannot be recovered after transaction rollback and fixture cleanup. The corrected
fairness case uses its own store, asserts both 65-job preconditions, and retains the
same one-job search assertion. Production scheduling is unchanged.

The corrected focused race selection passed 17 specifications: selected schema
closure; original immutable equality, changed payload and stale base; ordinary and
Maintenance inheritance; all three historical search-schema cases; and the entire
ten-case ordered reference group, including both previously skipped scenarios.
Desktop module race tests and vet also passed. Two diagnostic attempts failed
before execution because of mistakes in temporary diagnostic formatting; a separate
standalone Python attempt selected a global interpreter without pytest and ran no
tests. Those failed attempts retain their actual outcomes. Temporary diagnostics
were removed from the shipped fairness test after retaining their private report.

The replacement complete common passed on the corrected product and test
candidate. All 1,517 selected Go scenarios passed (209 unit, 101 integration and
1,207 persistence), with each unique package/container/leaf/source-location tuple
selected exactly once. Six suite-hook records also passed; the raw Ginkgo
`SpecReports` therefore contain 1,523 passing records. All 303 Python tests passed
(124 unit, 79 integration and 100 E2E), with no Python skips. The complete contract
matrix, generated digests, root race/vet and four headless cross-builds passed.

The subsequent factual evidence and documentation-manifest update had separate
documentation integrity and whitespace checks. At that checkpoint, product, test
and frontend inputs were unchanged from the passing aggregate. That aggregate's
product/test tree was `d05f86b123bb2540eae35ba10309645c8e579ea1`; its reviewed
documentation overlay was `a00565bee34c6fe594bca3a6c14ebe84b7af9fac`.

## First-review local corrections

The first Herdr/Claude static assessment read the original candidate and returned
the main synthesis plus four role reports. It predates these local corrections;
no provider review of the changed bytes is claimed. The original findings,
severities, partial criterion rows and failed checks remain preserved. The finite
correction set restores existing requirements under the approved Task01 scope.

| Finding | Original reported severity / admitted priority | Corrected portion and focused evidence |
| --- | --- | --- |
| S-1 | major / Medium | Optional generated-manifest and normalization-context properties, exact embedded mirrors, full runtime-shaped fixtures and actual emitted-shape validation |
| S-2 | major in main/verification, minor in code/UI / Medium | Remove only the two fresh default-derived admission comparisons; original document/payload/supplied-metadata identity and existing worker/base/authority/tombstone guards remain; P06/P07 and original explicit-equality regression |
| S-3 | minor / Medium | Positive explicit overrides in P08 |
| S-4 | minor / Medium | Representative post-extension absence and actual generation-origin saved/recovery composition in P09; no exhaustive combination claim |
| S-5 | minor / Medium | Correct HTTP/service labels and actual HTTP draft DTO get/history in P03; absent public draft property in P09 |
| S-6 | minor / Low | Rename helper uses the existing authenticated owner configuration Plan/Commit engine and its durable project update, including admission/replay cases; no Settings UI observation |
| S-7 | minor / Medium | P10 checks authenticated rejection and durable failure invariants |
| S-8 | minor / Medium | Exact command/environment and bounded contribution mapping below |
| S-10 | minor / Low | Register the fixed `document.purpose` enum in the existing prose and machine registries; keep transport upload purpose distinct |

S-9's reported missing-preflight concern was rejected after independent readback
of the original private entry evidence. The actual interactive host was Codex
0.169.0 from VS Code/codex-tui; the separate installed standalone executable was
0.167.2. The recorded post-approval Default execution permitted direct filesystem
writes to a canonical disposable profile outside the source checkout, and the
selected local service and remembered owner authentication were ready. This was
permission feasibility, with no Plan-mode write, provider Execute or completed
authoring workflow. Task04 revalidation and Task05 actual saved workflow remain
due. Private runtime paths, identities and credentials are retained locally.

The first local equality/rename race selection passed four scenarios. The next
combined selection failed at compilation because two new test calls supplied a
reader where the existing replacement API requires an object reference. It ran
no import scenarios. The tests now reuse the existing sealed, operation-bound
`draftMetadata` fixture; the API was unchanged. The corrected race selection
passed all 13 selected scenarios: P01–P10, original explicit-version equality,
embedded schema closure and M02. The full pure contract matrix passed 67 tests;
the focused black-box public purpose scenario passed once.

P01 records six full actual import normalization contexts and exported manifests;
P09 records two actual generation-origin exported manifests. A separately labelled
private offline observation feeds those unchanged native report values through
the existing contract validator: all six normalization contexts and eight complete
manifests passed. This is internal persistence evidence, distinct from the E2E's
validation of public delivered manifest bytes. The canonical contract fixtures
exercise full runtime-shaped objects, closed fields, legacy omission and malformed
values; they are fixtures rather than a claim of runtime execution by themselves.

These corrections change product/tests/contracts after the earlier common pass.
The current corrected-candidate complete common is recorded below; the earlier
pass alone does not verify this delta. Frontend inputs and compiled outputs are
unchanged by the local correction, retaining their earlier qualified validation.
Delegated acceptance, final original-Goal assessment, commits, actual authoring
quality and later Epic delivery remain separately owned.

## Current common and source-record candidate

The single configured current common passed on frozen tree
`4663d6735e110ea292e4f626ee1d3d1ae0bd8826`, based on
`c6b334e772fca1f4e7642131cef8c1ee5bf5d8fe`. Coordinator start/end readback
matched the exact staged tree, patch and 49-path candidate with no unstaged or
untracked changes. Gaori recorded `passed`, child exit 0, `no_match` and zero
failures, with duration 7,288,967 ms. Child raw logs remained closed. Pending
observation forwarded outer START/WAIT milestones and read the separate pytest
progress metadata; the aggregate raw log was not reopened after terminal pass.
Terminal native JSON, XML and command statuses supplied the result.

All **1,522 selected Go scenarios** passed: 209 unit, 101 integration and 1,212
persistence. Every selected package/container/leaf/source-location tuple occurred
once, with no selected failure, skip, missing or duplicate tuple. Six separate
suite-hook records passed; the raw passing record count is 1,528. Four unique
manual-labelled entries and three pre-existing unlabelled DescribeTable entries
were unselected, appearing in nine compiled-report occurrences. They supply no
passing coverage; the other filtered skips are likewise outside the selection.
All **304 Python tests** passed: 124 unit, 80 integration and 100 E2E, with no
Python failure, error or skip. All 15 native child command statuses were zero,
without timeout or signal. Prepare included the current formatting, documentation,
module, dependency, root vet and four headless cross-build checks.

The exact provenance is original reviewed `a00565bee34c6fe594bca3a6c14ebe84b7af9fac`
→ locally corrected/passing common `4663d6735e110ea292e4f626ee1d3d1ae0bd8826`
→ subsequent documentation/source-record candidate. The review predates the local
corrections and does not claim provider coverage of those changed bytes. The
later candidate prepares Task01's bounded closeout and Epic `in_progress`, keeps
Tasks02–05 planned and preserves every original assertion. It changes only
lifecycle/record documentation and its manifest; product, tests, contracts and
frontend inputs remain the passing common's bytes. Affected documentation and
whitespace checks cover this later overlay separately. Final independent
original-Goal assessment, delegated member acceptance, commit and native
finalization are still pending; no Master overall Epic acceptance is asserted.

## Commands and environment

The recorded complete common used `KEEP_GOING=1` with the configured Gaori `test`
command, whose exact child argv is `make test` (equivalent Make selection:
`make test KEEP_GOING=1`). It ran on macOS arm64 with exact cached Go 1.27.1,
the prepared repository `.venv/bin/python` (Python 3.14.6), offline module lookup
(`GOTOOLCHAIN=local`, `GOPROXY=off`, `GOSUMDB=off`) and a native C toolchain.
The common handler selected the cached distribution, set its `GOROOT` and prepended
its `bin` for all children. `PYTEST_DISABLE_PLUGIN_AUTOLOAD=1` was set and
`PYTEST_ADDOPTS` was unset. `TMPDIR`, `HAERYONG_TEST_RUN_ROOT` and
`HAERYONG_DOCS_TEST_TMP_ROOT` selected owned canonical physical temporary roots.
No dependency installation or real provider call was part of verification.

The focused local commands used exact-repository Gaori CLI execution. In the
following reproducible command form, `$GO` names that exact cached Go executable,
`$CHECK_TMP` is an owned canonical physical temporary directory, and the same
offline environment applies:

```sh
FOCUS='T011P|T011M02|TestExplicitImmutableVersionEqualityKeepsNewBaseSeparate|TestSchemaClosureMatchesSelectedMachineAuthority'
gaori --json --repo "$PWD" --output-dir "$CHECK_TMP/gaori-focused-retry" run --parser go-test --tag go --tag persistence -- "$GO" tool ginkgo --race --fail-on-empty --fail-on-pending --no-color --focus="$FOCUS" --json-report="$CHECK_TMP/focused-retry.json" ./internal/application/import ./internal/application/configuration ./internal/adapters/sqlite
gaori --json --repo "$PWD" --output-dir "$CHECK_TMP/gaori-contracts" run --parser generic --tag python --tag contracts -- "$PWD/.venv/bin/python" -B -m pytest --strict-config --strict-markers tests/contracts --basetemp="$CHECK_TMP/contracts-tmp" --junitxml="$CHECK_TMP/contracts.xml"
gaori --json --repo "$PWD" --output-dir "$CHECK_TMP/gaori-public" run --parser generic --tag python --tag public -- "$PWD/.venv/bin/python" -B -m pytest --strict-config --strict-markers tests/e2e/test_document_purpose.py --basetemp="$CHECK_TMP/public-tmp" --junitxml="$CHECK_TMP/public.xml"
```

The public scenario's child builds inherited the exact Go distribution on PATH.
The separate emitted-shape observation used `.venv/bin/python -B` with the retained
private observer script and the native JSON report, not a production validator API.
The original and corrected command records, native reports and failures remain
available to the Coordinator with their source applicability.

## Bounded inherited contributions

These are contributions to the [requirements](../requirements.md) and
[acceptance catalog](acceptance-catalog.md), not complete inherited-scenario
acceptance or later-member delivery.

| Requirement / case | Implemented or verified Task01 portion | Remaining boundary |
| --- | --- | --- |
| R03 / C02 | Immutable properties, manifest/payload retention, explicit-version equality and changed-input refusal; P01/P06/P07/P08 and public import/reopen | Entire import/fault corpus retains its primary owners and existing common-gate scope |
| R04 | Stable project/document/version IDs remain identity; names are historical metadata, with exact current-base and immutable-version checks | No new link, binding or workspace semantics |
| R08 | Selected project ID remains admission authority; forged names/association input fail, and owner configuration rename cannot refresh historical snapshots | Full source/disclosure and cross-project scenarios retain existing owners |
| R09 | Version-specific purpose is available for later discovery consumption | Purpose filters, historical search/count/cursor semantics and UI remain Task03 |
| R14 / C08 | Explicit override and invalid requests preserve prior Review/evidence; a generated replacement publication is Unreviewed (P02/P08/P10) | No new Review UI or complete C08 reader/assessment scenario |
| R17 / M09 | Added properties, generation ready intent/draft and immutable objects survive reopen/coherent backup/protected restore; schema25 migration/rollback retains legacy absence (P01/P09/M01) | Existing exact-revision restore policy remains; no cross-revision backup support or full release/dev-profile scenario is claimed |
| R33 | First-normalization replay, same-key semantic conflict, current-base fencing, explicit-version convergence and saved continuation retain existing operation boundaries (P01–P08/P10, ID01) | No new lease/takeover/retry policy; Task02 owns stable authoring bindings |
| R40 | Original four Task assertions, focused native/public cases, exact commands and this bounded map are traceable | Whole-Epic review, assembled acceptance and Master overall acceptance remain later |
