# Purpose-aware authoring workflow composition

TASK-011-05 composes the existing authoring, immutable publication, exact
reference, personal-record and recovery engines. This is an in-progress
implementation/evidence record, not Task completion or assembled Epic acceptance.
The [original Task](../tasks/EPIC-011/TASK-011-05.md) and
[Epic](../epics/EPIC-011.md) retain every original compound assertion.

## Existing authority and implementation boundary

The original approved full Epic plan includes Task04/05 artifact, Reader,
Notes/Review and fault verification. Its observed Plan review, explicit approval
and permitted execution-mode transition retain their original temporal
qualifications. The Task05 actual phase revalidated that current host, channel,
profile, tools and source boundary under the continuing approval. Continuing
unchanged scope does not require another invented approval or an in-Plan write. Current host/mode/tools, ready local channel,
selected profile and source boundary still need revalidation before each
actual artifact phase. Interactive-host version identity retains its originally
observed continuity qualification; current preflight did not remeasure that
version through a PATH CLI. Test Publish and personal Review remain separately
recorded disposable-profile effects; actual Master overall Epic acceptance
remains the final, once-only owner decision after internal Epic assessment.

Task04's normal completion/handoff supplies its five-purpose corpus, genuine
plan and explanation revisions, actual named Aquarium/standalone routes and two
managed attempts. The [guidance record](purpose-guidance.md) owns the complete
source/input/drain/review qualifications, first empty managed output and exhausted
allowance. Task05 adds no actual generation, Ask or standalone invocation.
A fixture or current source analysis cannot replace actual host/Reader/semantic
observations. Accepted [Maintenance evidence](maintenance-generation.md) and
[the EPIC-008 gate](epic-008-maintenance-gate.md) retain their original failed
common, corrected compositions, partial UI and cleanup unknowns.

No production runtime, migration, policy, API or frontend implementation changes
are introduced by this composition. The existing stable root/work/document,
lease/base/tree, draft/replacement/publication and restore engines remain the
authorities. A plan and result report are separate logical documents. A decision
request remains a question; later test publication does not fabricate an answer.

## Real-store and public composition

The persistence-labelled `T011WF01` and `T011WF02` in
`tests/integration/ai-workflows/purpose_authoring_test.go` reuse the existing
real-SQLite world and normal auth/import/query/configuration/copy services.
They do not insert personal/history/version rows or fabricate provider attempts.

- T011WF01 creates complete plan versions, then records actual P2 Notes/context
  and Review history **before** opening/writing P3. It separately creates R1,
  records its personal state **before** R2, and revises the same report binding.
  Nonempty exact canonical references/backlinks, all original bytes, current
  discovery versus historical search, independent new-version personal state
  and actual store close/reopen are checked.
- T011WF02 captures a coherent backup containing a complete ready report
  revision and nonempty old records/references. Protected restore rotates old
  identity, refuses the old credential/lease and explicitly reopens saved-only
  material. Unsaved bytes are excluded. The exact saved draft/history/purpose/
  project snapshot and original records survive; separate Publish/replay adds
  one immutable successor without a provider call.
- `tests/e2e/test_purpose_authoring.py` uses the normal production binary,
  signed local CLI and public HTTP. Its one composed case preserves actual
  pre-successor personal records and nonempty exact links through revisions and
  daemon restart. A proxy drops one **committed public Publish acknowledgement**;
  the original key/operation receipt recovers the same publication. Signed local
  authoring is never routed through that proxy or a remote-endpoint exception.

Plain Submit inherits purpose for an existing document; it does not inherit
supplied reference metadata. Needed declarations are explicitly preserved in
normal complete-tree DraftReplace metadata. Candidate changes invalidate the
old selection. The tests deliberately refresh their currently owned binding
before further Release. Publication itself advances work revision/base; normal
Show followed by explicit Reopen selects its actual current state. This is not
automatic latest-base rewriting, conflict rejection or another document.

The actual corpus owner may instead Release the returned Submit selection
**before** ordinary DraftReplace, inspect the changed candidate/current Show,
then separately Publish. Both sequences retain explicit effect ordering and
ordinary guards; their receipts must describe the sequence actually executed.

The first focused real-store run executed both new It cases and failed because
the new helper reused a pre-publication Release selection for Reopen. Normal
Show-to-current-selection corrected the test helper; both cases then passed
under race detection. The public composed case passed once. These are scoped
offline mechanics, not a fresh full common or actual provider/UI proof.
Existing AW/GDF/AIWF/T806 guards remain enrolled for stale base, finding/owner/
permission/lifecycle changes, replacement, cancellation, late results, saved
continuation and Maintenance. They are reused rather than copied into a second
engine or another full primitive matrix.

## Explicit already-ready Reader consumers

The existing opt-in drivers now accept:

```text
internal/adapters/http/auth/browser/check_purpose.py
  --browser-cli EXISTING_CLI --receipt PRIVATE_RESULT
  --corpus-manifest PRIVATE_MANIFEST --owner-credential-file EXISTING_JSON

spikes/viewer/check_purpose_native.py
  --scratch-root PRIVATE_PHYSICAL_PARENT --receipt PRIVATE_RESULT
  --corpus-manifest PRIVATE_MANIFEST --owner-credential-file EXISTING_JSON
```

Saved mode branches before Product initialization, startup or seeding. It uses
only the explicit protected remembered-owner JSON; endpoint/library/profile
bindings and normal current-authority passive GET projections must match.
It neither searches profiles nor pairs, restarts, changes credentials, reads
the backing database or dispatches a provider. The unchanged synthetic mode
remains a separately labelled disposable fixture.

The finite manifest schema is `haeryong.purpose-authoring-reader/v1`:

| Field | Basis |
| --- | --- |
| endpoint, library_id, runtime_generation, principal_id, project_id | Explicit already-ready selected service and current owner |
| cases | Unique case id, purpose, exact document/version/page, current boolean, required_texts; the same version may have separate page cases |
| personal_records | Exact pre-existing version/annotation/revision, note_body, context_sha256 and note/Review history counts/state |
| references | Exact source version/page/reference and target document/version/page/query/fragment; click=true selects an actual marked link |
| unavailable | Explicit controlled unavailable reference, separately labelled from natural source absence/model abstention |
| branch and plan_branch | The E and Plan case/page, select selector/value and expected result selector/text |
| page_links | Case/source page, ordinary link selector, target page and expected rendered text |

The current five purposes and an explicit unclassified supplement are required;
historical versions remain exact cases. Actual default pages and intended
non-default Reader entries remain distinct. The driver does not invent an
index.html requirement. Browser observations retain complete iframe rendered
text projections in the private receipt, separately from immutable file bytes.
Ordinary navigation, illustrative branch changes, exact canonical click targets,
old Note/context/history, new-version Review, keyboard and emulated narrow touch
are scoped observables. Text/DOM success is not semantic support; proper
independent evaluation compares the original questions and source with the
actual rendered observations.

The installed browser CLI runs snippets in a VM exposing Page, not Node fs.
Saved-mode activation passes only the existing file path and non-secret expected
identity in argv. A supported Page file-input action reads that file into the
verified top-level trusted origin; File.text parses it in page memory, validates
endpoint/library and sets the normal owner-session key. The temporary input is
removed in finally. There is no credential upload, authored-frame access,
credential copy file or bearer literal in argv/history/source. An earlier
implementation that would have embedded the bearer was caught and replaced
before any actual credential/browser execution. Observation success and token
removal/browser close/owned-profile removal are recorded separately; cleanup
failure does not become a successful campaign or hide an earlier exception.

The native spike module cannot import the root's internal credential loader.
Its narrow `--reader-credential-file` input mirrors protected regular-file/
0600/current-user/SameFile JSON binding, rejects malformed input with constant
errors, keeps the bearer in Go memory and verifies library/current-owner through
normal facade attach before creating a window. Existing fixture input remains
unchanged when the flag is absent. No product desktop API or module name changes.
Native FrameReady/channel identity and trusted-host personal-record presentation
are distinct from Chrome's child-content interaction and keyboard/touch.
Programmatic native DOM activation is not physical input or a packaged install.

Controlled Page/VM activation, source syntax and finite manifest unit checks
passed after correcting one new unit stub's Request-method accessor. Native
harness build and seven credential/input/current-attach negative cases passed
without creating a native GUI or using the retained corpus. Foreign-UID file
creation was not executed; its current-user stat guard was source-inspected.
Actual saved-corpus Chrome/native observations were **not_run** at that initial
source/focused checkpoint. The following acquisition is separately bound to the
later corrected observer inputs and the same declared actual corpus.

## Actual authoring and retained records

The Coordinator recorded and fully read back P2 and R1 Notes, complete context,
Review and history through normal owner APIs **before either successor Reopen**.
P3 then revised the same Plan document/base P2 in its existing fixed root;
R2 separately revised the same Report document/base R1. Each used direct complete
directory writes, Submit, complete ready read, Release, ordinary complete-tree
metadata replacement, current Show and separate Publish. Normal metadata
replacement makes the final candidate origin `owner_replacement`; it is not
reported as final `local_authoring` provenance.

Post-replacement Show describes the retained released binding and its original
candidate base revision two. It renews no lease and does not select draft revision
three; separate Publish uses the inspected current draft revision three.

P3's four files total 21,192 bytes. Its metadata explicitly adds one exact
P2 canonical edge; P2 had no supplied reference declarations. R2's
three files total 15,756 bytes; its three original declarations remain unchanged
and three explicit new declarations target P3, E2 and R1. Complete direct, ready,
metadata-enriched and published file bytes matched. Old P2/R1 immutable files
remained unchanged.
A preparation helper's missing absolute_path raised KeyError before any Replace
request. Recovery reused the root from the already successful trusted Reopen
response and the still-unused metadata operation key. It issued no second Reopen,
Submit or Release. Normal complete-tree metadata replacement then succeeded;
this private helper incident added no provider Execute and required no product fix.

The eight old Note/Review/history resource projections matched after the
successors. Final post-Reader comparison excludes only Review page_position_url,
which ordinary reading legitimately updates; full old context was also read in
both shared clients. New P3/R2 Notes are empty and Review is absent/unreviewed,
rather than inheriting old personal state. These are disposable verification
records, not Master personal Review or an answer to the historical decision.

A separate normal import supplies one 1,161-byte unclassified page with an
explicit controlled never-published exact-version reference. Its projection is
unavailable with target null. It demonstrates honest unavailable presentation,
not natural source absence or model abstention.

The authoring interval compared 1,412 selected nonignored source paths before
and after with no added, removed or changed end-state. This precedes the later
browser-driver and documentation edits; it is neither current whole-tree identity
nor proof of continuously zero writes or an OS jail. The selected main profile
retains the same exact two managed attempts after all Reader consumers; the new
local jobs have zero provider Execute and no Task05 Generation/Ask/standalone
call was added. Earlier Task04 input/drain/source and first-empty-output
qualifications remain unchanged. Inspection of every newly published P3/R2/U
file found no declared known private values; this is bounded inspection, not
universal secret forensics.

## Actual browser/native Reader acquisition

The successful Chrome campaign consumed the unchanged declared manifest:
15 page cases across ten immutable versions and six current documents, including
all five purposes, historical versions and the unclassified supplement. It
retains 34 observation rows and 42 complete rendered-text projections. Plan
ordinary navigation and branch, Explanation ordinary/nested-asset navigation
and branch, exact marked reference navigation, old Notes/context/history,
independent new-version Review and controlled unavailable status were exercised.
R2's actual default observations.html remains distinct from intended report.html;
I1's actual evidence.html default remains distinct from investigation.html.

Desktop keyboard opening and a 390-pixel Chrome CDP emulated touch observation
passed; narrow client and scroll widths were both 390. Token removal, browser
close, owned-profile/socket removal and unchanged existing credential bytes/
parent directory were observed. This proves the selected automated behavior,
not physical-device input, universal usability or semantic correctness.

The successful native campaign ran 1,180- and 390-pixel windows, each with all
42 selected observations passing, natural process exit zero and final render
close status 204. It observed current owner, exact FrameReady/channel identities,
old complete Note context/history, unavailable status and absence of a JavaScript
owner token. The listDocuments, documentDetail and versionDetail named facade
calls remained unobserved by that hook. Native child-content interaction and
physical input are not claimed; Chrome owns the retained child rendered text,
keyboard and emulated touch. The retained service stopped naturally with exit
zero and control-observed writer release after the final consumer.

The acquisition preserves three actual failed campaigns:

- First Chrome activation failed with its exact internal stage lost by the
  original constant catch. Installed source exposed the outside-workspace
  file-input restriction. The saved branch now starts the CLI in the supplied
  credential's exact parent and binds explicit private config/output, registry,
  sockets and profile to its own work. No broad workspace, unrestricted flag,
  policy bypass or credential copy was used.
- First native acquisition passed 13 exact-page frames across eight unique
  versions, then the ninth version's render admission failed with 409.
  Normal owner diagnostics confirmed renderer_pool_exhausted. Under the original
  disposable-test preparation authority, normal impact plan/apply and controlled
  restart changed only the selected test pool from eight to ten, configuration
  revision three, preserving endpoint/library/auth and exposure settings.
  Sticky reservations survive session close; pool capacity is not a content
  admission cap. Remaining old-record/unavailable/narrow work was unexecuted in
  this failed campaign, which is not relabelled a clean exit.
- Second Chrome authenticated but checked the mounted history container before
  asynchronous rows arrived and attempted absent More. Its thrown probe retained
  zero completed content cases; discarded local projections are not evidence of
  per-case success. The corrected probe waits for the first history row and a new
  row after each More, retaining exact expected count/context/Review assertions.

The workspace correction's first new controlled test failed because its AST
namespace omitted before; the test-only fix passed all ten unit cases.
Six controlled activation cases preserve constant file-select/file-read/binding/
session-store errors and cleanup. Four controlled asynchronous-history cases
reproduce the original race, pass delayed single/multiple pages and reject excess
history. Original failed real-store/unit-stub cohorts and all earlier source/
runtime negatives remain retained. No production implementation was changed.

## Independent work assessment and failed common

The retained independent work assessment supported all five original Reader
questions and the P3/R2 additions against twenty complete rendered variants and
seven fixed sources. That semantic subset is met at its assessed scope; it is
not pending again merely because this factual documentation changes. It adds
no physical/human input-comprehension or native child-content qualification.

The same assessment's overall result remains historical **FAIL / REWORK** with
two mandatory unmet and three unverified obligations and a null Goal outcome.
Its two Medium factual findings concern the newly added P3 edge and exact helper
recovery chronology; its one Low finding concerns direct/ready/enriched/published
file-byte terminology. The corrections above address that finite factual scope.
Their independent reassessment and the whole Goal disposition remain separate;
no overall pass is inferred from the met five-question semantic subset.

The first canonical `make test KEEP_GOING=1` completed and **failed**, with
Make/runner exit 2 after 7,803.357 seconds and partial extraction. It executed the
unchanged native selections and budgets once:

- All 1,609 selected Go It tuples passed exactly once: 211 unit, 103 integration
  and 1,295 persistence, with DryRun false. Six suite hooks passed separately;
  filtered other-layer cases are not required skips.
- Python executed 328 cases: 134 unit and 82 integration passed; E2E completed
  all 112 with 111 passing and one failing. There were no Python skips.
- All fifteen direct native command processes returned without signal or timeout;
  only the E2E child exited 1. Its failing leaf made the aggregate exit 2.
  Forty-seven nested unit fault-fixture statuses are separate evidence, not extra
  failing common commands. An initial read-only status walk mixed those scopes;
  its original analysis is retained beside the corrected direct-stage accounting.
- All 1,412 selected nonignored source paths had identical before/after end-state,
  with no added or missing paths. This later documentation-only overlay has its
  own affected checks; it does not rerun or relabel the failed common.

The sole E2E failure in that acquisition was
`test_scans_T00803_unknown_fixed_scope_remains_readable_and_independent_of_review`.
At tests/e2e/test_scans.py:472, `CONTRACT.validate("query_document", before)`
rejected `project_name_snapshot` as an unknown field. At that source, the
canonical HTTP document-summary contract and producer exposed the optional
document purpose, project-name snapshot and purpose-version basis, while the
closed machine fixture lacked them. The Coordinator's history adjudication
assigned that omission to TASK-011-03 and a separately routed correction Goal.
This was not a Task05 schema-fix grant or evidence of a product Review defect:
the remaining unknown-scope/Review assertions did not execute in that
acquisition and remain NOT_RUN there.

That documentation followup applied no schema/test/product correction or repeat
common. Its failed aggregate and the earlier work assessment remain unchanged.

## Task03 correction and replacement common

The separately owned Task03 correction completed at
`2c81448f2f75cbfbaaa48aca486b86e20a07f467`. It restores the three already canonical
optional `query_document` fields in the closed machine and embedded schemas,
preserving legacy omission, the nine required members, typed rejection and the
five stored purposes. The [Task03 record](purpose-discovery.md) owns its focused
checks, independent assessment and bounded correction handoff. No producer,
validator semantics, authoring engine, frontend or provider behavior changed.

The subsequent required `make test KEEP_GOING=1` completed once and **passed**
with Make/Gaori exit 0 after 7,724.571 seconds and extraction status `no_match`.
Its actual native reports establish:

- All 1,609 Go It tuples passed once with one attempt: 211 unit, 103 integration
  and 1,295 persistence. The mandatory tuple inventory has no missing or duplicate
  member, DryRun is false and programmatic focus is absent. The 53 suite reports
  overlap packages across layers; six passed suite hooks are separate. Filtered
  other-layer It cases are not required skips.
- All 371 Python cases passed and have unique identities across layers: 134 unit,
  125 integration and 112 E2E, with zero failures, errors or skips. Integration
  includes the complete 112-case selected contract matrix and its 43 new
  document-summary regressions.
- The full original T00803 testcase passed exactly once in 11.601 seconds,
  reaching the previously unexecuted unknown-scope/Review suffix. Task05's public
  authoring/record/lost-Publish-ACK composition passed once in 61.503 seconds;
  T011WF01/02 also passed within the persistence selection. These cases are
  included in the totals above, not additional counts.
- All fifteen direct native commands exited 0 without signal or timeout.
  Forty-seven nested fault-fixture statuses remain separate from those commands.
  The same 1,412 selected nonignored source paths had identical before/after
  bytes with no added or missing path.

Gaori retained 26 extractor warning signatures. Every derived signature is a
START/PASSED progress line whose test name contains
`test_port_boundaries_and_warnings`; those matches do not establish actual native
warnings or failures. The count remains 26, and no passing raw log was opened.

This replacement establishes the required headless common on its frozen
implementation/test/documentation inputs. It does not rewrite the failed first
common or repeat the actual host, provider, Chrome/native or physical observations.
The retained actual-corpus proof and all earlier source/runtime qualifications
remain separate. This later factual documentation overlay has its own affected
checks and current-source applicability; it is not a new common on unseen words.
At that factual acquisition cutoff, current work reassessment, technical review,
proper final Task05 Goal judgment, delegated member acceptance and the normal
commit/native handoff remained due.
The internal whole-Epic audit and final actual Master overall acceptance retain
their ordered once-only owners.

## Acquisition assertion contribution and remaining owners

| Original assertion | Current contribution | Still required |
| --- | --- | --- |
| T-011-05-01 | Real-store/public and actual same-document P3/R2, pre-existing P2/R1 records/history/links, complete bytes and scoped readbacks; the public composition and T011WF01/02 pass in the replacement common | Current independent work/technical/final whole-Goal judgment; retain assessed facts |
| T-011-05-02 | Actual browser/native acquisition; independent work assessment met all original five Reader questions and P3/R2 additions at its bounded scope | Proper final whole-Goal judgment; physical/human/native child-content limits unchanged |
| T-011-05-03 | Recovery/public lostACK composition, actual record preservation and applicable guards; the Task03-owned fixture correction and passing replacement common are separate from the original failed run | Proper independent applicability and whole-Goal judgment; earlier qualifications remain |
| T-011-05-04 | Continuing approved host/mode route, current channel/source revalidation, direct P3/R2 work, complete readbacks and exact unchanged selected provider accounting | Proper final whole-Goal judgment; original host-version continuity and no in-Plan write qualification remain |
| T-011-05-05 | Focused evidence and passing replacement common; original failed common and work FAIL/REWORK preserved | Current work/technical/proper final Goal assessment and prepared closeout; final Master acceptance and EPIC-009 handoff retain Epic temporal ownership |

At the factual acquisition cutoff, all literal original checkboxes remained unchanged. Runtime IDs, paths, raw logs,
credential data and private projections stay in the retained private evidence
index, not durable canonical claims. The source/focused freeze precedes actual
corpus acquisition. Later factual documentation overlays get their own affected
checks and source applicability. No Task completion, Goal outcome, delegated
acceptance, commit, native finalization or Master overall acceptance is asserted
by that factual acquisition record.

## Bounded member closeout

The retained independent Epic Evaluator accepted the corrected work evidence,
then the complete technical-evidence package and its current applicability.
One selected static technical work-unit assessment completed with a fresh main
and all four declared role reports. It reported no actionable findings or
confirmation need. Its original six met and two future-unverified global rows
remain the reviewer's historical result; none is relabelled by later assessment.
The informational duplicate support-path append established no behavior or
requirement defect and caused no change or deferred finding.

The proper final independent assessment read the complete original member Goal,
six Work items, two Deliverables, all five compound assertions and applicable
parent constraints against the unchanged reviewed source and original evidence.
It judged the bounded Task05 Goal achieved, with zero mandatory current unmet or
unverified criteria. The assertion-linked prepared closeout retains the full
literal temporal conditions. Current member checks, technical review and final
assessment are complete; actual whole-Epic validation, Master overall acceptance
and normal Epic completion/handoff remain unperformed ordered effects.

The Coordinator accepts this exact bounded member under the continuing approved
Epic delegation. The Task's first four observable checkboxes record their
completed member obligations. T-011-05-05 stays unchecked for its later global
temporal tail, without negating its independently passed current member
predicates. EPIC-009 has not started. The normal Task05 completion commit and
exact native handoff follow under its original one-commit member grant; this
record claims neither action already performed. All source/input, host-mode,
cleanup, Reader/device, original failure and evidence-applicability limits above
remain unchanged. The later lifecycle overlay has separate affected document
checks and does not require another product common or technical review.
