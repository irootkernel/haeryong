# Purpose discovery and historical authoring metadata

**Task:** [TASK-011-03](../tasks/EPIC-011/TASK-011-03.md), EPIC-011

The member-delivery headings and D1–D12 below record the original Task03
checkpoint. The later machine-fixture correction has its own result and pending
handoff in [Pre-validation schema correction](#pre-validation-schema-correction).
**Implementation status:** bounded member delivery complete under the approved Epic delegation; normal completion commit and native exact-commit finalization follow
**Evidence status:** selected affected checks and local UI correction observations pass within their recorded scopes; original failed and timed-out acquisitions remain unchanged
**Source revision:** reviewed tree `167b8616bbee8c05874b6b80e61e6c9cfcd40857`, then settled corrected tree `60d303836747ad9b95689d8355e1e0e7cf376172`, over Task02 `6af4fb3859c781b63b2e3628cd921f99d11aa338`; the subsequent factual closure overlay is checked separately. Exact before/after inputs remain in private handoffs; no completion-commit identity is invented.
**Environment/toolchain:** macOS arm64; selected Go toolchain 1.27.1 and Node 26.7.0; prepared Python 3.14.6/pytest 9.1.1 and pinned root/desktop/frontend dependencies. These are not uniform per-child version attestations.
**Implementer / independent reviewer:** Task Operator; one completed Herdr/agy/gemini-4-argon-high technical operation predates the settled local correction. The retained independent Epic Evaluator assessed the complete original Task03 Goal on corrected tree `60d303836747ad9b95689d8355e1e0e7cf376172` as pass/achieved, with zero mandatory unmet or unverified criteria..

Retained original headless/native binaries identify Go 1.27.1 and the native
binary includes Wails v3.0.0-beta.28. The final bare formatter's exact executable
and version, actual Playwright package and Chrome engine versions, and independent
Python version stamps for every helper were not retained. The system-Python
PyYAML failure and successful explicit-venv documentation invocation stay distinct.

## Actual outcome

Authenticated document listing and static search accept the five purposes and an
Unclassified selector. Eligibility precedes list LIMIT/cursors and search corpus,
counts, coverage, snippets and cache reuse. Ordinary, Review and Revisit paths
compose project/lifecycle and purpose. Search uses each returned immutable
version's purpose; an unpublished candidate never reclassifies a document list.

A summary's optional `purpose_version_id` names the greatest-sequence published
version readable by the current owner or exact version grant. Classification,
project-name snapshot and the Library Read/Files/download actions use that basis;
the existing `latest_version_id` remains the document publication pointer.
Project-only summaries disclose no unreadable version metadata and cannot pass a
purpose selector by masquerading as unclassified. A grant to an older published
version still permits its own purpose. Personal Review/Revisit remain owner-only.
Freshness reads use the same authorized version basis. A mounted Reader now
reconfirms the relevant current project through paginated passive reads; an
unconfirmed name is not retained as current after refresh failure. The immutable
snapshot, exact version/page, Reader and personal state keep their identities.

The shared Library/search and exact Reader show localized purpose, the immutable
producing-time project name and current project association separately.
`purpose_discovery` is a new absent-disabled feature: an older service's
`document_purpose:true` metadata support cannot imply filter/list-hit support.
Exact Reader, draft list/detail/history and saved accepted-draft purpose/snapshot
projections require `document_purpose === true`, independently of discovery.
Unsupported metadata is not presented as known unclassified metadata. Supported
legacy omissions still show unclassified/no stored snapshot, and durable client
request intent remains separate from server metadata. Ordinary Reader/source/
Review and draft actions remain available.
Ordinary Generation reads the selected prior publication before initializing
purpose. An omitted existing-document purpose inherits; there is no clear-by-
omission promise. Saved requests read accepted draft snapshots under current
authority. Both saved-request and selected-prior metadata clear immediately on
read invalidation, revalidate through the existing passive refresh/barrier, and
reject retired or late responses. Explicit purpose choices and the captured
publication basis survive that refresh without automatic retargeting.
Draft/history classification, candidate/publication state, source
evidence, personal Review and actual workflow acceptance remain independent.

The [personal-tool](../changes/2026-10-10-personal-tool-revision.md) and
[directory-result](../changes/2026-10-10-directory-results-revision.md) directions
remain intact. Discovery adds no required metadata, content cap, source read,
provider call, new management category or second publication engine.

## Case evidence

| Proof | Original assertion / actual subject | Executed result and qualification |
| --- | --- | --- |
| D1 | T-011-03-01/02: `T011D01–03` in `internal/adapters/sqlite/purpose_query_test.go` | Three race persistence specs pass: all six selections before ordinary/Review/Revisit pagination, unpublished candidate exclusion, owner/project-only/older-version authority, historical search corpus/coverage/count/cache/cursor and Trash exclusion. Direct SQL fixture setup is persistence evidence. |
| D2 | T-011-03-01/02/04: `tests/e2e/test_document_purpose.py`, `test_purpose_discovery.py`, public `purpose_support.py` | Two production CLI/HTTP E2E cases pass: six selectors, one changed historical purpose, every selected page/count, other project and archived/Trash exclusions, actual project rename, unchanged snapshot, local-authoring unpublished draft, invalid empty/unknown/duplicate selections and restart. No native provider is invoked. |
| D3 | T-011-03-04: desktop `readerfacade` race suite | Entire package passes, including closed supplied-null/non-string/unknown native requests and preserving supplied empty selections for HTTP refusal; browser/native client request, URL and stale-response tests are also registered in canonical frontend validation. |
| D4 | Original implementation checkpoint, T-011-03-02/03/04: `frontend/check_build.py --regenerate` | TypeScript and 615 registered Node cases pass after the saved/prior invalidation correction; committed browser/loader assets are regenerated. The final normal validation also passes all 615 cases, native/browser bundle separation and byte-matching drift checks on the corrected source. Canonical frontend checks include purpose URL/login-return/filter-refresh and replaced-response/access-loss behavior. This does not establish an actual GUI or physical device. |
| D5 | Selected contract suite and `go vet ./...` | All 69 selected pytest contract cases pass. Machine search schemas, embedded runtime schema and selected digests agree. Vet passes; no schema migration is introduced. |
| D6 | Actual Chrome `internal/adapters/http/auth/browser/check_purpose.py` | Five actual Chrome groups pass: desktop filters/history/reload, keyboard focus/Enter Reader open, generation prior-purpose/edit and real local-authoring draft, 390px emulated touch/geometry, and controlled older-metadata-only capability refusal. No generation is submitted. A broad input fingerprint records four concurrent Ginkgo executables disappearing; no consumed product source changed. The original false flag and exact exclusions remain retained. |
| D7 | Current local-correction pinned Wails `spikes/viewer/check_purpose_native.py` | Both actual 1180px and 390px native windows pass 24 assertions plus two completion rows. Library, generation, actual saved draft and Reader metadata/geometry use the compiled facade; both renderer sessions have actual normal 204 window closes. Exact selected product inputs remain unchanged. Host DOM activation remains distinct from OS keyboard/touch and physical-device proof. |
| D9 | Earlier implementation-bundle controlled Chrome metadata observation | Two behavioral groups pass at 1280px/390px: same dispatch nonce with read-generation advancement, immediate saved metadata clearing, unavailable successor and actually settled late-response rejection; original durable request is unchanged. Prior metadata clears on unavailable reads while explicit purpose and captured base survive a changed latest pointer. The client recovery-journal fixture points at a real local-authoring draft; unavailable/late responses and SSE notices are labelled controls. Zero generation POSTs/provider calls occur. |
| D8 | Existing actual Chrome `check_search.py` | Eight actual Chrome groups pass, including CLI/HTTP equality, exact old-page opening, more/history/filters, 55-row invalidation clearing, three authenticated login returns, labelled late-response/access-loss faults, 390px emulated touch and disabled-capability behavior. Seeded faults remain separate from actual production visibility mutations. |
| D10 | Final source-bound affected query selection | Eighteen distinct `It` cases pass once: nine unit and nine persistence, `DryRun=false`, 242 filtered cases and no selected suite hooks. This is neither the complete 260-case query suite nor the common gate. |
| D11 | Current narrow Chrome Reader/metadata correction selection | Two mounted-Reader groups and four compatible-response cases pass at 1280px/390px. Actual configuration plan/commit and production invalidation update a same-ID name without navigation or a manual rescue trigger. A held old project JSON response settles without reverting the newer name; controlled lookup 500 shows unknown/error and recovers while Reader/iframe/URL/dispatch/Review identity stays. Absent/false metadata, metadata true with discovery false, actual unclassified version and labelled legacy optional-field omission cover Reader/draft list/detail/history/saved projections. A held saved metadata read is retired across feature disable/re-enable. Actual draft file/Preview reads and enabled Publish/Reject controls remain; no publication/rejection is executed. Client recovery-journal intent remains unchanged, with zero generation POSTs/provider calls. |
| D12 | Current canonical frontend and embedded assets | Regeneration and normal validation pass TypeScript, the unchanged registered Node selection, browser/native separation and compiled asset drift. The embedded-assets race package and a headless build also pass. Browser-only observer refinements after these checks are not compiled product inputs. |

List totals remain labelled as loaded until cursor exhaustion. Public E2E proves
the affected backend against its built binary before later frontend-only
regeneration; those scopes are not a fresh full-candidate common pass.
Formatting-only source changes, the subsequent generic CLI personal-filter parser correction and documentation overlays have explicitly separated applicability; the UI observations do not exercise that later CLI-only parser delta. Exact current UI builds and their own captured inputs are separate. The earlier saved/prior invalidation correction retains its own D9 source scope. Current D7/D11/D12 cover the local presentation correction; earlier broad Library/search observations remain applicable to their unchanged behavior, not a fresh observation of every current bundle path.

## Historical failures and corrections

The private handoff retains every original failure and command status. An
accidentally unfiltered query diagnostic selected all 260 specs and hit the outer
600-second timeout; it has no final per-spec report and remains timed out, not a
query-suite pass. The unchanged native guard was 1,000 seconds. A later
collection-only run selected 27 names without executing behavior. The first
focused expression omitted Ginkgo's suite-name prefix and selected zero,
failing the empty-selection guard. The corrected expression preserved the same
independently selected 18 names and used a 1,500-second outer supervision budget,
without changing the native guard or canonical budgets. The original failures
and unknown broad-suite behavior remain; the final selected success is D10. During the
saved/prior correction, Node rejected a TypeScript constructor syntax unsupported
by strip-only execution and TypeScript rejected one test narrowing; both were
corrected before the 615-case regeneration passed. The first new controlled
browser probe failed unavailable sandbox timers; its next attempt incorrectly
expected an ordinary SSE notice alone to advance read generation. The corrected
probe separately exercises the real controller read-generation invalidation and
actual content-free SSE path, and passes.
An initial PATH launch returned 127 before starting a check. TypeScript found an
unused import; the first new persistence compile found the wrong nullable fixture
helper. A frontend run passed 609 of 611 cases and failed two test expectations
(the fixture's hit count and an absent native field); both were corrected and the
replacement canonical frontend passed. A partial selected-contract invocation
was rejected at collection by the existing complete-matrix membership guard and
ran no tests; the complete selected suite subsequently passed. A later affected Go run retained 27 SQLite and three HTTP positives; the downstream query suite did not run after the CLI package failed the newly added personal-filter case: the generic parser lacked the consumed review/revisit flags. The two parser entries were corrected and the exact CLI unit selection and production public-personal E2E both pass after correction; the original aggregate remains failed.

Initial browser observations failed in the driver's sandbox URL construction,
native-select keyboard assumptions and URL-glob expectation. Initial native
observations retained actual partial desktop positives but failed invalid dialog,
receipt-observation and iframe-src assumptions. These are failed cohorts, never
whole GUI passes. One broad native fingerprint also recorded an unrelated
browser-driver-only delta as `inputs_unchanged:false`; its original value and
exact path/hash reconciliation are retained. Replacements preserve the actual
input, client and cleanup scope rather than relabelling those runs.

The original execution inventory contains 50 Gaori cohorts: 25 passed, 24 failed
and one timed out, with PATH 127 before a Gaori child outside those 50. This is
factual accounting, not an aggregate pass. Local correction acquisitions are
separate. Three initial local browser attempts built the untagged executable,
which ignores the test-state environment override; one recorded render-session
409 without its exact response reason. They did not reach the production rename.
Prior or transient shared per-user origin-ledger effects remain unknown. The
Executor performed no shared-ledger inspection, reset or remedy. Separately,
the Coordinator's read-only, no-follow metadata observation filtered to exactly
the three owned library/version identities found zero current retained records,
with the file stable during observation. It proves neither historical/transient
write absence nor marker/lock effects, the exact 409 cause or old E3 effects.
No shared mutation or remedy was performed. The original browser driver has the
same historical untagged limitation; its evidence is not retroactively isolated.

The browser driver now uses the existing path-only `haeryong_test_state` build,
already used by the search/native harnesses, with real auth/storage/render guards
and disposable renderer state. A subsequent isolated acquisition completed the
mounted-Reader checks but failed a journal assertion: the fixture's init script
also reseeded its journal in the new Preview frame. Restricting fixture seeding
to the top window corrected that observer defect. The replacement acquisition
passes D11; every failed receipt and partial scope remains retained. No product
or native-input change followed the successful native acquisition.

## Contract, state and recovery effects

This is additive APIv1/schema1.0 discovery. No database migration or historical
metadata rewrite occurs. `unclassified` is a query selector, never a sixth stored
classification. Closed HTTP, CLI and named browser/native request handling
preserves absence versus explicit invalid values. Purpose binds list/search
cursors and search cache selection; existing visibility stamps safely
over-invalidate without purpose-specific stamp machinery.

URL state includes `document_purpose`; Search Clear preserves its project and
lifecycle context. Filter/authority replacement retires protected results and
their cursors. Historical references, exact pages, owner state and Maintenance
navigation retain their original identities and owners.

## Review and handoff

The first selected technical operation's original PASS advice and Low/Minor
observations remain historical. Source adjudication and the adverse independent
checkpoint established UI01/UI02 and V1; their current priorities were two
Medium and one Low. The original reported priorities and earlier one-plus-two
classification error remain preserved. The adverse checkpoint's fail/rework,
two unmet assertions and one unverified delivery criterion remain its historical
result.

The Coordinator's actual finite local settlement admits the verified UI01/UI02
corrections and factual V1 overlay on corrected tree
`60d303836747ad9b95689d8355e1e0e7cf376172`, with zero pending corrections,
current blockers or unmet/unverified local rows. This is source/evidence
settlement, not independent final Goal achievement. The qualified technical
review predates the local delta; no provider review of corrected bytes is claimed.
D10–D12 and the existing source/runtime/isolation qualifications remain unchanged.

The retained independent Epic Evaluator assessed the complete original Task03 Goal on corrected tree `60d303836747ad9b95689d8355e1e0e7cf376172` as pass/achieved, with zero mandatory unmet or unverified criteria..
The Coordinator accepted this exact bounded member under the continuing approved Epic delegation..
The normal completion commit and native exact-commit finalization follow.
Task04 starts only after their verified handoff. This bounded member establishes
no Master overall Epic acceptance; later Task04/05 and whole-parent obligations
remain with their ordered owners. Original requirement captures and assertion
bodies remain preserved; only the separately authorized lifecycle overlay changes
Task03 completion markers.

No new full common was run under the approved affected-check selection; Task02
common evidence remains historical and is not a Task03 common pass.
TASK-011-04/05 retain owned-guidance, actual-host and assembled authoring/semantic
qualification. Physical-device, provider, host-policy, service installation,
publication and subsequent Epic obligations remain outside this delivery.

## Pre-validation schema correction

The original bounded Task03 subsequently completed its normal commit
`674245f1da4efe556671e6edeafade40772d4df7` and native handoff. A later Task05
common failed at `tests/e2e/test_scans.py` when the closed `query_document`
machine fixture rejected the already-produced `project_name_snapshot`.
Its later unknown-freshness and personal Review assertions did not run in that
failed acquisition; this failure did not demonstrate a product Review defect.
That common remains failed: Go reported 1,609 passing It cases, and Python reported
327 passed and one failed, with zero skipped. The original command exit was 2.

The separate Task03-owned correction adds only the three existing optional
summary members to the canonical and embedded `query_document` definitions:
`document_purpose` uses the five stored purposes, `project_name_snapshot` is a
string, and `purpose_version_id` reuses the existing UUID definition. The nine
required members and closed unknown-member rejection stay unchanged. Legacy
omission remains valid; `unclassified` remains a selector rather than a stored
purpose. No producer, validator semantics, database schema or authority policy
changes. The selected fixture manifest retains its domain and APIv1/schema1.0
identity; its two affected digests and explicit README revision are synchronized.

The complete selected contract matrix passes 112 cases, including 43 new rows:
12 legacy/current/individual-omission positives, 20 invalid supplied values,
nine unchanged required-member checks, one unknown-member check and one embedded
definition comparison. The first attempt retained 65 passes and one failure,
with the remaining cases not run: the new test had expected the wrong existing
error code for an invalid purpose string. Correcting only that expectation
preserves `INVALID_ENUM` for enum strings and `INVALID_REQUEST` for invalid
types or UUIDs, including exact field pointers. All 27 selected manifest entries
match their current bytes and hashes.

The configuration package's unit race selection passes 18 distinct `It` cases,
with `DryRun=false`, zero filtered cases and no selected suite hooks.
`go vet ./...` passes. The entire original public testcase
`test_scans_T00803_unknown_fixed_scope_remains_readable_and_independent_of_review`
passes once, with zero skipped cases. It reaches the formerly unexecuted suffix:
unknown fixed-scope freshness, empty assessment history, personal Review
independence, and the ordinary non-HTML whole-version case. Its retained race
binary identifies Go 1.27.1/darwin-arm64; selected inputs stayed unchanged.
These are focused results, not a replacement common gate.

Master approved preserving the prior Task05 session before this separate
correction. Its archive is inactive with disposition `superseded` pointing to
the correction session; the native archive's internal lifecycle label is
`cancelled`, without a standalone cancel command. Its original Goal, counters,
criteria values, trace and evidence remain unchanged. The native Goal criteria
remain unassessed. All other Task05 candidate files remain byte-identical. The shared documentation manifest
is the sole derived exception and preserves the Task05 rows.

The original Task03 Herdr/agy/gemini-4-argon-high work-unit operation remains
completed ordinal one. The logical Task03 count remains one: this correction
adds zero provider operations or ordinals, leaving two work-unit assessments and
one restricted confirmation. The selected review predates this local correction;
no provider review of the corrected fixture bytes is claimed.

The Coordinator formally settled the one Medium schema omission as a
local-verified-fix on the exact bounded candidate, with verification and
settlement complete, zero pending local corrections, current blocking or
unresolved valid findings, and no confirmation required. The proper work and
evidence assessments passed their respective checkpoints; each retained its
global evidence-needed result, zero unmet and one unverified criterion, and null
Goal outcome. That local settlement and those checkpoint results remain
separate from the later final assessment and delegated acceptance.

The proper final independent assessment passed the complete original bounded
correction Goal: all five original criteria are met, with zero mandatory unmet
or unverified criteria, and the Goal outcome is achieved.

The Coordinator accepted that exact assessed base candidate under the separate
delegated correction grant. This subsequent factual record overlay was absent
from both that assessment and base acceptance. Separate readback, affected
documentation checks, current-source applicability assessment and final
exact-candidate acceptance remain required before the correction commit.

The normal correction commit and native finalization remain separate follow-on
effects. No Master overall Epic acceptance is claimed.
A new Task05 retains its full original criteria and the required replacement
common, historical failures, exhausted two-attempt provider allowance and
remaining review/commit budgets. No additional provider call, real retained
profile mutation, GUI observation or full common was made for this correction.
