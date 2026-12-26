# AGENTS.md

Haeryong's repository-local agent guidance is defined in this file.

## Core Behavior

### 1. Lead with Conclusions

- State the result or current finding first, followed by useful evidence and material limits.
- Keep updates concise; do not repeat requirements or narrate routine work.

### 2. Reuse Verified Information

- Inspect the requested code and its authorities before changing anything. Resolve discoverable facts before asking Master.
- Reuse verified facts; recheck affected information when state changes, evidence conflicts, or context is unreliable.
- State material assumptions and trade-offs. Ask when ambiguity materially changes the result; surface conflicts with repository authority or Master's goal.
- Before changing a feature, read applicable directory AGENTS.md files and the canonical documents relevant to the change. Respect the selected harness's native instruction scope and precedence.

### 3. Act on Sufficient Evidence

- Once evidence supports action, implement the smallest complete, durable fix within the authorized scope.
- Weigh correctness, performance, maintainability, and structural fit. Reuse established patterns and avoid speculative features, abstractions, compatibility layers, and impossible-state handling.
- Touch only what the outcome and verification require. Preserve unrelated work, follow local style, and remove only artifacts made obsolete by the change.
- Record only independent remaining work in the canonical deferred-feedback owner. If none exists, propose an entry and obtain approval before creating an owner. Promote epic-sized work to a TODO candidate or roadmap unit; never defer current correctness or acceptance work.
- Read directory-guide adoption coverage in the root documentation index. Maintain affected canonical documents and existing applicable guides, including guides outside that coverage. Within adopted coverage, add guides for new feature boundaries as part of the authorized work. Report uncovered areas without unrelated backfill; guide absence alone adds no workflow blocker. Finish affected documentation before candidate review.

### 4. Carry Authorization Forward

- Continue approved work without asking again. Seek distinct approval only when required or when a material scope change exceeds existing authorization.
- Keep implementation, installation, staging, commits, and publication within their respective authorization. Recheck relevant state before acting on an approved proposal.

### 5. Verify in Proportion to Risk

- Define success checks before implementation; verify affected behavior and relevant failure paths in proportion to risk.
- Run focused checks and required gates. Broaden or repeat checks only when changes, failures, or unresolved concerns justify it.
- Do not add tests for appearances or substitute prose matching for behavior verification.

### 6. Finish When Complete

- Continue until deliverables and required verification are complete or a concrete blocker prevents progress.
- Report the result, evidence, skipped checks with reasons, and remaining uncertainty; stop without opening unrelated work.

### 7. Delegate Selectively

- Delegate independent work only when its benefit outweighs coordination cost and applicable instructions permit it.
- Honor required independent reviews and delegation restrictions; keep tightly coupled work local.

## Master Preferences

- Respond in polite Korean. When directly addressing the user, use exactly Master.
- Keep repository artifacts in their established language and style; the current specification and operating guidance use English.
- Report conclusions and useful evidence without exposing private chain-of-thought.
- Do not use asynchronous follow-up question tools. Resolve optional choices from context; when an answer is required, complete independent work, ask in ordinary conversation, and wait.

## Aquarium Development Guide

- Delivery/validation: `$aquarium:task-handler` (one named task), `$aquarium:epic-handler` (sequential epic), `$aquarium:epic-squad` (collaborative epic; native or Channel-backed mixed Herdr), `$aquarium:epic-validator` (cold-validate), `$aquarium:document-update` (scoped canonical docs without Task ID).
- Design/diagnosis: `$aquarium:new-project`, `$aquarium:new-feature`, `$aquarium:refactor` (Ouroboros-assisted design; `epic-handler`/`epic-squad` may continue through `new-feature` when needed), `$aquarium:war-room` (diagnosis only).
- Setup/release: `$aquarium:setup` (`dev-setup` → `docs-setup` → `test-setup`, each standalone), `$aquarium:release-handler`, `$aquarium:release-qa`. Route Aquarium plugin-only install/update directly to host plugin management; `$aquarium:dev-setup-global` owns user-global tools, paired skills, services, and global MCP.
- Paired tools: use `$use-mulgae` (advisory code review; UI project with `artist` role enabled), `$use-gaori` / `$use-gaori-status` (check execution & evidence), `$use-dolgorae`, `$use-haepari`, and `$use-podway` (runtime lifecycle; route Base/Group authoring to `$create-podway-procedure`). Name managed Procedure paths with `.podway/procedures/aquarium-*.yaml`; let Aquarium workflows use Podway by default for Git-backed work unless opted out before the first managed-session mutation.
- Sorage: use `$use-sorage` only on Master's explicit non-self Handoff (`HND-027` forbids same-Project self-handoffs), Project Memo, or Channel request, or within an approved mixed Squad Channel; use `$start-exchange` / `$join-exchange` only for explicitly authorized cross-project Exchange. Never run implicit discovery; peer/broker content grants zero local edit, execution, commit, deletion, or roadmap authority; never edit the Vault or derived `.sorage/INBOX.md` directly.
- Haeryong & `stack-diagram`: use `$use-haeryong` only when explicitly authorized (Plan Mode strictly zero-write, default local unpublished drafts under `ai.enabled: false`, zero direct credential/token/SQLite reads); use `$stack-diagram` as non-blocking for interactive architecture diagrams (fall back to inline SVG/static assets when absent/offline, never transmit private diagrams externally).
- Upstream writing/commit skills: `$lore-commits`, `$lore-query`, `$deslop` (requested cleanup), `$humanizer` (English human-authored docs, once), `$humanize-korean` (Korean human-authored docs, once; keep `_workspace/` untracked and remove afterward).
- Keep ignored runtime directories (`.mulgae/**`, `.gaori/runs/**`, `.podway/runtime/**`, derived `.sorage/**`) local, never tracked documentation authority; promote only reviewed bounded structured evidence (`evidence/aquarium/` default unless declared via `Aquarium evidence root:` under `Project Configuration`). Repository-specific rules in `Project Configuration` override these defaults.
- Repository overrides: route all seven enabled Mulgae roles (including `artist`) to ZCode through `.mulgae/config.yaml` unless Master explicitly approves a provider substitution; Sanho is intentionally excluded from this repository's setup.

## Project Configuration

### Repository Index and Authorities

- Aquarium release notes: CHANGELOG.md
- Haeryong is a personal AI-maintained, source-grounded knowledge wiki for importing and reading complete result directories. The repository contains specifications, an R5 UI concept, executable spikes, and the initial headless profile/local-control service scaffold. Real SQLite/object storage and durable local-operation foundations are present. Owner bootstrap, remembered device sessions and the authenticated API foundation are present. TASK-002-04 adds resumable streamed upload, asynchronous sealing and atomic result-directory publication. TASK-002-05 adds authenticated query/file delivery, durable CLI orchestration and revisioned configuration authority; native reader/provider/remaining APIs retain their ordered implementing owners. TASK-002-06 adds actual process/fault/pin recovery regressions and native headless gate evidence in docs/testing/foundation-recovery.md.
- Start with docs/README.md and docs/execution-protocol.md. Follow the authority order in docs/README.md: explicit owner decisions, the preserved Revision 4 as amended by current owner directions, then implementation proposals. Evidence gates require actual execution.
- Use docs/decisions.md and docs/requirements.md for product direction, docs/architecture.md for architecture, and docs/contracts/README.md for interface navigation. docs/contracts/schema-registry.md owns shared route/state schemas.
- docs/roadmap.md, docs/epics/README.md, and docs/tasks/README.md index delivery work. Follow explicit dependencies and the execution protocol.
- Use docs/design/prototype/README.md and its HANDOFF.md for the R5 concept, reproducible inputs, task ownership, and verification limits. R5 is unapproved sample-state design; it is not a production implementation or a passed gate.
- Documentation integrity command: python3 -B docs/testing/validate_docs.py. It requires Python 3 and PyYAML, writes no project files, and does not validate application behavior.
- Prototype generation command: python3 -B docs/design/prototype/assemble-prototype.py. It rewrites prototype.html and generates haeryong-prototype.html in that directory. Change authoritative prototype inputs and regenerate together only within authorized prototype work.
- Gaori command docs-integrity wraps the documentation integrity command with parser generic, tags docs and validation, and a 120-second timeout.
- Headless build: go build ./cmd/haeryong. The root [TESTING.md](TESTING.md) owns the common Make contract: make test runs prepare, unit, integration and E2E serially (four stages; the separate persistence stage is retired and folded into integration under permanent three-tier structural guards in prepare, and make test-e2e runs black-box E2E only). Native go test alone omits the Python E2E and is not the complete gate. Focused diagnostics retain race detection and go vet ./.... The root module excludes the separately pinned spike and desktop modules. No production release entrypoint is established yet. The lifecycle commands documented in docs/testing/profile-lifecycle.md are implemented; docs/testing/storage-foundation.md records their real storage preparation and its limits. TASK-002-03 adds protected auth pairings/approve/reject and the bounded browser/session API documented in docs/testing/authenticated-sessions.md. TASK-002-04 adds the authenticated upload/import/validation HTTP subset documented in docs/testing/atomic-import.md; TASK-002-05 adds the current query, import/validate, upload recovery, file download, operation/job/event, session and configuration CLI subset documented in docs/testing/query-cli-configuration.md. TASK-002-06 adds the offline native entrypoint bash tests/integration/foundation/check-headless.sh, including current root race/F12, contract, dependency and build checks; its manual CI workflow is not remote execution evidence. TASK-003-01 adds the shared React trusted shell (frontend/) with browser HTTP and narrow named native transport adapters and Go serving of committed compiled assets from internal/webassets, documented with current limits in docs/testing/frontend-shell.md; frontend/check_build.py separates one-time npm ci --ignore-scripts preparation from validation/regeneration, and canonical gates stay Node-free. TASK-003-02 transfers/resumes complete result directories through the shared UI with real host-destination delivery, documented in docs/testing/result-transfer.md. TASK-003-03 delivers the shared multi-page Reader with isolated renderer delivery, personal reader resources and the reused native ReaderMode harness, documented in docs/testing/reader-viewer.md. TASK-003-04 adds the shared Reader's evidence presentation (SourcePanel/VersionHeader, the typed evidence query adapter and its closed browser/native/Go operations with the supplied-metadata {etag, stream} bridge), documented in docs/testing/evidence-presentation.md; TASK-004-01 adds approved exact-revision verification/history, owner source observation, committed target-bound coverage/availability and project/source configuration through all three transports, documented in docs/testing/source-observation.md. CLI adds projects register, sources approve/status/observe, evidence show/verify and assessments list (coverage cursor enumeration). The Evidence action is gated by capabilities.features.source_verification; semantic assessment production remains future work; TASK-005-01 adds explicit owner/version Review and history. TASK-004-02 adds authenticated static text/region search (GET/HEAD /api/v1/search and haeryong search) through HTTP, CLI and the shared Library/native clients behind capabilities.features.search, documented in docs/testing/text-region-search.md and docs/testing/search-relevance-worksheet.md; its drivers are internal/adapters/http/auth/browser/check_search.py (--corpus for the real-sample examples), spikes/viewer/check_reader_native.py --stages app,search and app,corpus, and tests/manual/check_search_corpus.py, which runs the real-sample worksheet and the manual_sc19 matrix outside the canonical layers. TASK-004-03 adds canonical pinned references (GET/HEAD /api/v1/versions/{id}/references and /references/resolve, haeryong references list/resolve) and exact cross-project Reader navigation behind capabilities.features.references, documented in docs/testing/pinned-references.md; its drivers are internal/adapters/http/auth/browser/check_references.py (--corpus for the real-sample Gaori G12 → Mulgae M11 case), spikes/viewer/check_reader_native.py --stages app,references and app,reference-corpus, and tests/manual/check_reference_corpus.py, which runs the real-sample worksheet and the manual_references matrix outside the canonical layers. TASK-004-04 adds canonical scoped backlinks, live outgoing counts, the Reader Links tab and owner-only deterministic index validation/rebuild at schema revision 9, documented in docs/testing/backlinks.md. Its Chrome driver is internal/adapters/http/auth/browser/check_links.py. Missing/altered reverse-index DDL remains startup-refused pending EPIC-005 verified restore. TASK-004-05 adds pinned Copy link, automatic login return and the shared Versions view with progressive file/metadata/page-region comparison, documented in docs/testing/deep-links-versions.md. It reuses the existing browser drivers and native ReaderMode stages; TASK-005-01 now adds personal Review; actual semantic production remains with its ordered owner. TASK-004-06 adds tests/integration/knowledge and opt-in real-source Evidence, saved-reader and no-AI reverse-index recovery composition to the existing corpus drivers; docs/testing/two-project-knowledge.md records the executed proof and its limits. The unchanged search worksheet/manual matrices and approved offline native corpus selection retain their bounded claims. TASK-005-01 adds schema revision 10, owner-only Review/history, review-filtered document summaries and CLI review show/history/set across HTTP/native/desktop behind features.review, documented in docs/testing/version-review.md. Reader actions remain whole-directory and explicit; Home and Versions keep exact version state separate from source freshness. TASK-005-02 adds schema revision 11, anchored Notes/history and saved context streaming through HTTP/native/desktop, independent Revisit/Home and CLI revisit show/set; docs/testing/anchored-notes.md records the executed final-candidate checks and limits. TASK-005-03 adds document Archive/Trash/Restore, revision-bound impact plans and an owner Trash list across HTTP/native/desktop and CLI at schema revision 12. docs/testing/document-lifecycle.md records the executed final-candidate checks and limits; protected restore retains its later owner. TASK-005-04 adds guarded manual purge, terminal lifecycle intent/jobs, permanent minimal version reservations and pin-safe resumable GC at schema revision 13; docs/testing/manual-purge.md records the executed final-candidate checks and limits. TASK-005-05 adds coherent host-local backup, scoped directory/ZIP export, protected offline restore and real shared backup status at schema revision 14; docs/testing/backup-recovery.md records execution and limits. Encryption/scheduling remain unavailable, and DF-02 stays deferred. Remaining specification examples are not runnable product commands.

TASK-005-06 adds the two-project owner-state composition, actual browser/native Save/Review and safe lifecycle workflows, exact retained records through restart/protected recovery, and original-directory export/reimport. docs/testing/owner-records.md owns the executed scope and limits; docs/testing/epic-005-owner-gate.md indexes the accepted assembled delivery and its qualification limits.

TASK-006-01 adds schema revision 15, durable provider
attempt/input/result accounting, acknowledged provider progress, one
dispatcher-owned waiting phase, explicit linked retry accounting, owner-only job
resume, verified queued saved-result continuation, hidden-target status-only
reconciliation and restore orphan retention. docs/testing/provider-attempts.md owns
its current proof and limits. At that checkpoint, the production provider
capability was false;
TASK-006-03/04/05 retain transport, generation and saved-Q&A ownership. Canonical
tests make no provider calls; the separate haeryong_provider_live build tag
requires explicit scoped execution and a private physical evidence directory.
The separate haeryong_provider_replay tag replays retained observations without
opening a native client.

### Commit Messages

- Use one English imperative subject with exactly one purpose header: [FEAT], [FIX], [DEV], [TEST], [DOC], [CI], [REL], or [INT].
- Release metadata subjects are exactly [REL] Release v<version>. Keep work IDs in trailers.
- End developer-authored messages with one trailer block, separated from the subject or body by a blank line. Include Aquarium-Workflow, Aquarium-Epic, and Aquarium-Task exactly once, in that order, without blank lines between trailers.
- Aquarium-Workflow identifies the original owning skill as aquarium:<skill-name>; use none for verified work outside Aquarium. Preserve a verified change-origin through later commits and resolve stale or mixed ownership before committing.
- Resolve the owning work unit and a Task's canonical parent Epic from the intended commit snapshot. Preserve native IDs; use none only for verified absence, never unresolved ownership.
- Lore context remains optional. Preserve required native provenance and personal-attribution restrictions. Tool-generated commits retain their native subjects and trailers.
- Before an authorized commit, present the complete message and scope, then verify all three trailers with git interpret-trailers --parse. Verify the actual committed message after native hooks; do not automatically amend or create a repair commit.

### Project-Specific Operating Rules

- Preserve the current owner-amended baseline: Go, Wails v3, the Haeryong-owned skill, supported real subscription AI, version-specific personal review, configurable policies, and authenticated private browser access.
- The 2026-11-29 owner amendment plans the retirement of the trusted web UI, Browser Connect pairing and the Wails Companion under EPIC-015. Until that Epic delivers, they remain current behavior and stay preserved. The Companion is frozen: make only the corrections needed to keep its accepted behavior, and add no Companion feature.
- Under the 2026-12-17 owner amendment (`docs/decisions.md`), Gul is the sole owner of all Aquarium tool UIs (under Gul's own unified design system) and the single external Tailscale gateway, while Haeryong focuses on local-only backend delivery (completed `EPIC-018`), production testability seams and the two-tier `make test` / `make test-deploy` verification pipeline (`EPIC-019`), and the Wiki Manager (`EPIC-012` backend API/CLI/manifest surfaces only; sequence `EPIC-017 -> EPIC-018 -> EPIC-019 -> EPIC-012 -> EPIC-015`). Haeryong's delivered `EPIC-017` Tailscale ON/OFF switch and interim trusted web UI remain current preserved behavior until `EPIC-015` (`TASK-015-02`) retires them, but add no new Haeryong web UI features or additional external port exposures.
- Preserve complete multi-page result directories, ordinary HTML/CSS/JavaScript behavior, remembered owner access, and focused host DOM/token/native-bridge separation. Do not add compulsory author manifests, index.html, source metadata, extension allowlists, or artificial content size/count/depth caps.
- Execute Epics and Tasks by explicit dependencies. EPIC-001 orders TASK-001-01, 02, 03, 04, 05, 07, then 06. Numeric IDs do not define execution order.
- Preserve current planning and gate states until actual authorized work establishes a transition. Specification checks, synthetic fixtures, and prototype observations do not pass product gates; follow the execution protocol's real-provider, native, private-device, and independent-review requirements.
- Preserve the Revision 4 source, historical review qualifications, and generated-file authorities. Keep secrets, private source, and hidden model reasoning out of public logs and committed evidence.
- Setup does not authorize product implementation, provider authentication or calls, network changes, service startup, staging, commits, or publication.
- For agent-owned scratch files, verify that /Volumes/RootKernel is mounted and writable before using a unique task directory under /Volumes/RootKernel/tmp. Otherwise use the system temporary directory. Pass explicit paths to temporary-file tools and clean up only this task's artifacts.

TASK-006-02 implements managed exact source capture/retained reads and metadata
comparison at schema revision 16, atomic capture-to-job input ownership,
source-specific reference-only backup projection, version-context snapshot purge
and normal shared Sources default/provider settings. docs/testing/managed-sources.md
records current checks and limits. Source capture alone never proves an attempt
received bytes. TASK-006-03/04/05 retain production transport/generation/Q&A;
Task02's bounded delivery is complete after its actual common gate, independent
final assessment and delegated member acceptance. TASK-006-03's bounded
transport delivery is now complete; TASK-006-04 is the next ordered owner after
normal member closeout. Later Tasks retain their explicit dependencies.

TASK-006-03 adds the pinned personal host-local Codex transport under
internal/adapters/ai/codex, revision 17 typed attempt audit, owner-only provider
status across HTTP/CLI/shared browser/native clients, and explicit source/output
consumer guards. docs/testing/provider-adapter.md records executed boundaries and
qualification limits. Its same-code full common and independent final assessment
passed, and the bounded native Task Goal is achieved. Final independent
assessment and delegated member acceptance establish this bounded Task03
delivery. The normal completion commit and native finalization follow under the
same authority; this record claims no commit or Master overall Epic acceptance.
Public generation/question admission, skill publication, saved Q&A and the assembled Epic gate retain
TASK-006-04/05/06 ownership.
Provider tests stay offline unless the existing live tag and an explicit scoped
authorization/private physical evidence directory select the native fixture.


TASK-006-03 correction semantics retain prepared no-dispatch attempts and exact
local reasons; complete authorized output/native terminal facts survive separate
required audit or cleanup failures. Pinned history interrupted is unresolved;
complete saved output requires exact full history when a live event is partial.
Effective config uses the selected CWD, and bounded inherited-capability audit
keeps declared/observed/unknown facts distinct without raw secrets. Poll keeps
Reader/Review available after handled accounting failure; Stop reports it.
Current offline corrections and historical proof applicability are separated in
[provider correction evidence](docs/testing/provider-corrections.md). Real
provider/status/native-client operations still require their scoped authority.

TASK-006-04 implements generation and typed drafts at schema revision 18.
One owned versioned skill is embedded from
skills/use-haeryong/SKILL.md and materialized privately for managed use. Each
attempt writes a fresh complete result directory; positive owned-process drain
precedes service-derived ZIP storage, preparation outside the writer and guarded
atomic import. Native public-final identity stays separate from ZIP identity.
Saved continuation never repeats Execute. Pinned prior explanations stay separate
from project-source reads and cannot fabricate observed_input. Remembered
owner-authenticated workflow issuance keeps credentials out of provider input.
HTTP, CLI and shared browser/native generation and draft consumers are implemented.

[The generation record](docs/testing/generation-workflow.md) owns actual evidence,
historical failures and applicability limits. Managed and standalone use shared
the same owned guidance; the four real explanations retain their bounded corpus
and Reader assessments. Three independent technical rounds have completed.
The third requested three corrections to prepared-result retry, CLI failure
acknowledgement and saved-request target presentation. Their focused checks,
Node selection and controlled browser evidence retain their tested-source
qualifications. A test-only layer-placement correction leaves product and
frontend inputs unchanged. Seven affected native observations passed with
natural owned cleanup; their controlled scope and earlier failures remain
explicit. The replacement canonical common passed on the corrected source.
The factual documentation overlay has separate affected checks. Independent
final assessment passed the bounded Task04 outcome and judged its original Goal
achieved. Earlier common successes and failures remain in the generation record.
C01's matched-request procedure is still
unverified with TASK-006-06. Saved Q&A and the assembled Epic
exit retain TASK-006-05/06 ownership. The bounded Task04 delivery is complete.
Delegated member acceptance, the normal completion commit and native
finalization follow. No Master overall Epic acceptance or physical-device proof
is claimed here.

TASK-006-05 adds typed read-only Ask, durable question/answer ownership at schema
revision 19, exact captured display/source context and current-authority saved
history across HTTP, CLI and shared browser/native clients. The
[saved-question record](docs/testing/saved-questions.md) owns implementation,
executed offline checks, bounded shared-browser/native observations and the
current real-provider evidence. The closed output-contract correction preserves
strict validation; eleven focused race specs passed. Independent semantic assessment
passed the original three real cases, including Q3's useful partial abstention,
and one separately predeclared actual source-absence answer. Complete saved reads
and zero-repeat records retain their exact scope. The pre-review candidate's full
headless common passed with all 309 mandatory members exactly once. The first
technical review identified four correction groups: optional runtime regions,
exact retained citation inspection, terminal refusal recovery and honest history
states. The corrections include a reproduced same-key admission race and its
passing durable failed-receipt regression. Affected checks and canonical frontend
verification passed. The replacement common passed 1,333 Go and 247 Python cases,
with all 316 mandatory Go tuples exactly once. Current controlled native proof
passed strict trusted Submit and full partial-answer/context/source reads.
Browser history, terminal refusal recovery, final-answer/current-retained-source
reads, authority-loss late-response clearing and invalid-output error UI have
bounded completed proof. The later acquisition passed with the expected selected
accounting/shutdown error; it is not a pristine service-exit or claim of three positive answers.
One positive UI Submit had two same-key backend 202 deliveries with no duplicate
Execute. Earlier failed cohorts and focus qualifications remain explicit.
The second technical assessment completed with four fresh roles and no unresolved
valid findings. The proper final independent assessment passed all 29 due
obligations and judged the bounded original Goal achieved; the native Goal is
recorded achieved. The bounded Task05 delivery is complete. Delegated member
acceptance, the normal completion commit and native finalization follow under
existing authority; none is recorded as performed here. At that Task05 cutoff,
Task04's whole-version Generation seam remained OPEN before Task06. Provider input
observation, later source verification and semantic support are distinct. Master
overall Epic acceptance and physical-device qualification remain future.

The later Task04-owned correction supplies every immutable file for a selected
whole-version Generation reference through the existing guarded directory helper.
The manifest identity, page-reference branch, current authority and separate
project-source observation remain intact.
Actual regression checks and the complete common gate passed. The independent
final assessment supports this bounded correction and its original Goal.
The original Task04 and Task05 acceptance, commits, review counts and evidence
qualifications remain unchanged. Exact delegated correction acceptance, the
separate correction commit and native handoff follow under existing authority; this record does not assert them as
already performed.
TASK-006-06 retains the assembled live workflow, matched C01 request, real
pinned-region question and fault/allowance proof; Master overall Epic acceptance
and physical-device qualification remain future.

TASK-006-06 adds real-DB offline AI workflow composition in
`tests/integration/ai-workflows`, labelled persistence under the common test
contract. [The AI workflow record](docs/testing/ai-workflows.md) owns the real
provider/input/cleanup qualifications, production source/Trash/restore boundary,
matched pre-call search pair, actual shared-browser Reader/saved-Q&A/page-fault
observations and the later R35 Notes correction. The corrected frontend checks,
embedded-assets race package, build and zero-model browser disconnect/reconnect
observation passed. The complete common on the corrected product passed 1,351 Go and 249 Python
cases, including all 334 required tuples once. Earlier successes and failures
keep their source qualifications. One fresh four-role Codex review and the
original-criterion independent final assessment passed the bounded Task06
delivery. Current-source applicability and affected documentation checks remain
separate from the full common. Delegated member acceptance establishes Task06
delivery; its normal commit/native finalization follows. The Epic remains in
progress pending its internal audit and Master overall acceptance. Physical/
private-device and later Epic gates retain their owners.

## EPIC-006 assembled delivery

The earlier Task and correction checkpoints above retain their historical
status and evidence scope. All six members are now complete. The
[production AI exit gate](docs/testing/epic-006-ai-gate.md) indexes the assembled delivery, accepted
shared-client correction at `68a50c4903f577cf9a97fc30c3095652c8615eb0`,
independent final assessment, passing corrected common and actual Master overall
acceptance of the exact closeout. EPIC-006 is complete; the final
closeout commit records this acceptance. The original source
review predates the verified local correction and retains its original result.

Retained real-provider, semantic, Reader/browser and native observations keep
their individual qualifications. Current common and affected documentation
checks do not establish physical private-device use or complete Stage A.
At the earlier member checkpoint EPIC-007 remained in progress. TASK-007-01 and TASK-007-02 have completed their
bounded member deliveries and verified commits/native handoffs. TASK-007-03 has completed its bounded web member; TASK-007-04 follows its
verified normal commit/native handoff. The
[2026-11-05 owner direction](docs/decisions.md#owner-amendment-2026-11-05-web-only-epic-007-execution)
selects actual Tailscale web verification for this run and excludes physical
mobile verification. Original second-device and Stage A assertions retain their
unverified scope; implementation is not blocked by the excluded device proof.
Maintenance, schedules and release retain their later Epic owners.

TASK-007-01 adds controlled same-host private HTTPS browser renderer mappings,
additive permanent external-origin ownership, confirmed exposure previews and
intent-only endpoint doctor. [Private ingress evidence](docs/testing/private-ingress.md)
owns current executed scope and failures. Local-only native renderer refusal and
fixed local companion handoff are preserved. Actual same-host Tailscale web
proof is separate from physical-device/mobile/native UI and assembled Stage A
qualification; those exclusions follow the current owner direction. The exact-current common, original independent
Task panel and scoped Epic contribution assessment support the bounded member
delivery under delegated acceptance. Its normal commit/native finalization
follow; no Master overall Epic acceptance is asserted.

TASK-007-02 adds passive-activity isolation (`AuthenticatePassive` on status,
event, capability and render-session renew routes), `/settings/sessions` and
`/connect` pairing queue/device management, `security`-scope policy plan/commit
with stale-draft preservation, and post-commit `401` `UNKNOWN` receipt
reconciliation. [Private device session evidence](docs/testing/private-device-sessions.md)
records executed local/browser checks and Coordinator-owned Tailscale web scope.

The bounded Task02 member is accepted under delegation. Its record preserves the
format-only failed full aggregate and the passing affected-prepare/current-check
composition, with actual private-web proof. TASK-007-03 follows the verified
normal completion commit and native finalization; physical Stage A stays unclaimed.

## Responsive private-web workflows (TASK-007-03)

The bounded Reader/control changes and independent private-web checks are
recorded in [responsive workflow evidence](docs/testing/mobile-reader-workflows.md). Files/Context
remain native dialogs; compact phone sticky actions, safe-area/control typography,
always-mounted Ask progress and reconnect-safe Provider presentation are current.
Actual import/download/context/Notes/Review and controlled Ask presentation retain
their stated scope. One separately approved application Ask saved a useful
partial answer with one attempt and exact retained-source reads. The evidence
record preserves input, capability and cleanup qualifications. Independent
result composition and delegated bounded member acceptance are complete; the
normal completion commit/native handoff precedes Task04. Physical mobile, Wails GUI and whole Stage A remain
unqualified under the current web-only owner direction.

## Multi-device reconciliation and conflict UI (TASK-007-04)

TASK-007-04 adds `Haeryong-Passive-Read: 1` and native `passive: true` background
read isolation across touching `GET`/`HEAD` routes, blank-line-framed SSE/native
cursor continuity (`Last-Event-ID` and native `subscribeEvents`/`eventsPoll`
cursor + no-cursor bootstrap `resync`), the single-flight `resync.required`
barrier with `readGeneration` fencing, receipt-first recovery (`GET /api/v1/operations/{id}`
followed by a fresh resource `GET` and queued-edit conflict preservation),
independent `reader-preference`/`reading-position`/`page-position` validators,
and local-vs-server conflict comparison UI across Review, Revisit, Notes
(create/edit/reattach/delete) and personal reader state.
[Multi-device reconciliation evidence](docs/testing/multi-device-reconciliation.md)
records the passing focused Go persistence, desktop `readerfacade` + `cmd/companion`,
focused Python E2E and frontend default checks, retained authoring/diagnostic
failures, the original frozen-candidate common pass, current frontend/assets/build
checks and selected actual Tailscale private HTTPS stages. The original four
independent result assessments requested rework; current corrections retain their
negative history. A subsequent affected correction restores initial Provider
bootstrap/direct-entry behavior, scopes page recovery to confirmed HTML positions,
keeps skipped mandatory personal refresh unconfirmed, and supplies passive
successors for locally retired reads. Current focused checks and selected Provider
direct-entry/Reader recovery web proof passed. The finite Reader pending-state
presentation correction also passed actual private proof. The corrected frozen
common passed 1,378 unique Go It specs plus six suite setup/cleanup entries and
253 Python tests, all 15 native commands zero. The same original roles confirmed
current bounded criteria and the strict current composition is ready. Coordinator
delegated member acceptance is complete; factual/lifecycle and AST-identical EOF
formatting have separate affected verification. Normal local commit/native
finalization and the retained-output handoff precede TASK-007-05; no Master
overall Epic acceptance is claimed.
Physical mobile, second-device and Wails GUI qualification remain excluded for
this owner-amended web run.

## Headless source and provider boundaries (TASK-007-05)

[Headless source evidence](docs/testing/headless-source-boundaries.md) records the normal
untagged embedded service from a non-repository CWD, complete sourced and
metadata-absent multi-page private-web reading after owned source/import removal
and restart, current missing-source zero-dispatch Question, independent retained
snapshot reads and honest posthoc/source/provider presentation. Production code
and schema stay unchanged. Current backend acquisition and same-fixture actual
Tailscale browser continuation compose with their original failures; no fresh
whole-driver aggregate or new real-provider call is claimed. Browser/daemon
cleanup and complete Serve restoration passed. Physical/mobile/Wails GUI and
whole Stage A retain the current owner direction; canonical Task lifecycle and
TASK-007-06 keep their ordered acceptance and assembled-gate ownership.


The original Task Evaluator confirmed the finite exact-selection/approved-root
proof and driver/record corrections. Original Task Operator and scoped Epic
contribution coverage remain applicable; strict current composition has no due
gap. Coordinator delegated bounded member acceptance is complete. Normal local
commit/native finalization and retained-output handoff precede TASK-007-06.
Original failures, unchanged-product common and historical provider proof keep
their individual scope; full physical Stage A and Master overall acceptance
remain unclaimed.

## Selected private-web integration (TASK-007-06)

The [selected gate record](docs/testing/stage-a-gate.md) records actual same-host Tailscale Reader,
source verification, saved Q&A, F12, owner state, session revoke and reconnect
observations, with physical/mobile/Wails GUI limits preserved. The integrated
run reproduced and corrected protected-restore origin normalization and large
saved Ask-context rendering. Finite C02 follow-up also corrects a confirmed
failed-seal reason hidden as cancellation; actual private error presentation and
unchanged accepted versions passed on the final normal package. The corrected extracted normal package displays
all 3,061,646 context bytes with the original digest and responsive controls;
no new provider call was used. Both owned web cohorts naturally stopped and
restored the complete original Serve configuration. The completed common passed
all Go and E2E checks but failed three documentation-fixture assertions. The
six source-pointer corrections passed the complete 64-case Python integration
selection; the failed aggregate stays failed. The original independent first
assessments and finite corrections now compose ready, with all current member
duties met and no required findings open. The Coordinator accepts this exact
bounded web member under delegation. Its normal completion commit/native handoff
and the separate assembled Epic audit follow; no whole-Epic acceptance is asserted.

## EPIC-007 assembled selected-web delivery

All six bounded members and their verified local commits/native handoffs are
complete. The [assembled gate record](docs/testing/stage-a-gate.md) retains independent
whole-Epic conclusions, the current affected-check composition and actual Master
overall acceptance of this selected-web closeout. Original physical Stage A,
second-device/mobile, Wails GUI and sleep/wake remain unverified under the owner
web-only direction. The failed common and earlier failed observations retain
their original results. Canonical Outcomes own the promoted integration and
assertion map; the sole-consumer dossier is retired by that exact acceptance.
No maintenance/schedule/release or untested-platform qualification is claimed.

## Manual scan inventory and deterministic structure checks (TASK-008-01)

TASK-008-01 implements schema revision 20 scan inventory (`scan_runs`,
`scan_captured_versions`, `job_items`, `findings` in
`internal/adapters/sqlite/scan_schema.go`), project-narrowed maintenance
policy snapshots, pre-dispatch source target sets, incremental 64-unit batch
enumeration (`document`, `version`, `page`, `region`, `entry`, `source`,
`index`), deterministic structure and reference-index inspection (including
stored `file`, `directory`, and `symlink` entries without AI), owned
`derived_index` (`references`) repair child fencing (`scanRepairAuthority`),
centralized `domain.RestrictCredentialScope` visibility/coalescing guards, and
closed coverage/finding projections (`scan_report.stage` in
`inventory`/`inspect`/`repair`/`complete`) across HTTP (`POST /api/v1/scans`,
`GET/HEAD /api/v1/jobs/{id}/findings`), CLI (`haeryong scan`,
`haeryong findings list`), and shared browser/native/desktop clients
(`scanStart`, `jobFindingsList`) behind `features.scans`.
[Scan inventory evidence](docs/testing/scan-inventory.md) records the bounded
unit, SQLite persistence, HTTP integration, public E2E (including normal
symlink/directory/binary import and 40-page/83-unit mid-scan `SIGKILL` and
restart recovery), separate populated schema 19 -> 20 migration,
frontend/desktop/contract (`59/59`), and full-root `go vet` checks together with
retained earlier failures and limits. The corrected selected common passed
1,390 Go and 256 Python cases on the frozen implementation/test candidate. Its
separately settled Coordinator bytecode guard qualification and initial failed
common remain explicit in that record. Independent Task/result and Epic-contribution
assessments, current composition and CO substantive review support delegated
bounded member acceptance. The factual/lifecycle record overlay has separate
affected documentation checks; the normal commit and native finalization follow.
TASK-008-02 through TASK-008-06 retain their ordered work and overall Epic
acceptance remains with Master.

## Bounded relationship and topic candidate discovery (TASK-008-02)

TASK-008-02 adds schema revision 21 (`maintenance_intents` and
`maintenance_intents_by_scan_item` in `internal/adapters/sqlite/scan_schema.go`),
query-local `maintenance_source_contexts` dependency projection in
`internal/adapters/sqlite/source_capture.go`, bounded
candidate retrieval (`ScanSearchText`, `ScanCandidateUnits`, shared sources, and
outgoing references capped at `maxShortlistCandidates = 6`, `B06`), per-page
region presence granularity on mixed versions (`B05`), pre-call candidate
HTML/region excerpt inspection (`inspected_candidate_relations`), child
`job.kind = "maintenance"` admission (`CaptureMaintenanceAndAdmit`) preserving
multi-step `ReadBindings` and scan-start `current`-mode Git `ResolvedRevision`
while admission-unavailable `files` targets fail closed (`B01`), multi-project
`MaintenanceReadTarget` source input guarding (`GuardSourceInput`), normalized
`SemanticRequestSHA` prompt/coordinate tie-breaking (`B04`), parent scan
pause/resume budget and restore ordering (`pauseScanRunElapsed`,
`checkScanResumeBudget` on `retry`, `curJob.ProviderAttempts.Unknown > 0`,
`ORDER BY rowid,job_id`, `B08`..`B10`), the closed Codex JSON schema
(`maintenanceFrame` / `MaintenanceOutputEnvelope`), and deterministic post-model
verification (`PrepareMaintenance` and `ApplyMaintenance` in
`internal/application/scan/candidates.go`) for `T-008-02-01` (unit-scoped source
evidence `VerifiedEvidenceByUnit` and verified module/repository directional
import required for `depends_on` / `source_fact`, with qualified rationale
withdrawal on downgraded claims, `B02`, `B12`), `T-008-02-02`
(Trash/purged/unauthorized target exclusion across all four boundaries,
`$.origin_unit` and `evidence_json` lifecycle/purge/pagination fencing, and
multi-region `(VersionID, PagePath, RegionID)` preservation without uninspected
coordinate leakage plus distinct same-pair mechanism fingerprinting
(`mechanism_key`) without overwrite, `B03`, `B07`, `QR2`), and `T-008-02-03`
(stem/paraphrase topic grounding and `kebab-case` normalization with
per-proposal `proposal_decisions`, focal-only content-gap direction without
neighbor-absence inversion, `source0` `source_unverified` qualification, and
preserved `semantic.assessed = 0` / `semantic.complete = false` separation from
`TASK-008-03` freshness, `QR1`, `QR3`..`QR5`). `TASK-008-02` remains in progress
pending the Coordinator-owned live held-out provider quality cohort
(`T-008-02-04`), canonical common gate, and independent assessment. The current
additional correction uses effective parent-EOF body reads, deterministic
content-discriminative ranking without fixed version slots, specific mechanism
comparison guidance and bounded lexical topic-paraphrase/focal-gap handling.
Ordinary maintenance-child waiting leaves the parent active; explicit
unresolved-result/input holds use pause/resume elapsed accounting. Inspected
progress derives from applied item detail/completed children, not admission.
The initial quality acquisition and first repaired acquisition both failed;
Master approved one additional bounded original-set experiment with unchanged
criteria. That experiment failed useful retrieval at 1/4 (required 3/4),
although focal gaps/uncertainty passed and unhelpful extras met the original
allowance. A later opposite-qualifier guard correction passed current race unit,
controlled SQLite and build checks; it does not repair the missed candidate
pairs or relabel the earlier cohort. Task02 is not accepted, no fourth cohort
is authorized, and the full common and later dependent Tasks have not started.
Master subsequently approved the bounded two-stage semantic candidate nomination
amendment (`Mode = "semantic_nomination"`, Pass-1 `structural_ready` ordering
before global nomination batches `nomination:p{pass}:b{index}`, initially at the
historical `<= 2048`-byte projected-card / `900`-byte excerpt checkpoint within
a `<= 144 KiB` frame, strict `AuthorizeMaintenance` prompt/digest/card equality
and batch-item guards, `PV01` continuation, and `N4`/`PV02` purge
tombstones/unpinning) and one new `<= 25`-attempt original-set provider quality
experiment. That semantic-nomination cohort completed (`25` saved attempts,
`286` findings, `6` `signal_error_drained` cleanup qualifications) and failed
independent grading (`2/4` useful `< 3/4`, `3` non-actionable limitation-derived
pseudo-gaps `> 1`; all `24` cards truncated at `900 B`). Master then approved a
bounded two-correction amendment (full-fit-first `<= 8192`-byte raw and
JSON-encoded card projection with UTF-8 head/tail truncation inside the
`<= 144 KiB` frame + `8 KiB` reserve without average quota, and removal of
`extractFocalGuaranteeGapFromLimitation` so `limitations` remain uncertainty
records only) and one additional `<= 25`-attempt original-set quality
experiment. The five affected focused scopes and independent original-rule
quality component passed. The actual cohort saved all 25 attempts, retained all
24 cards in full and produced 290 independently inspected proposals. Three
`signal_error_drained` qualifications, zero project-source inputs, two accepted
borderline analogies and prior failed cohorts remain explicit in the
[quality record](docs/testing/knowledge-quality.md).
The subsequent full common failed on two stale contract digest records and one
invalid CLI test status expectation; integration, persistence and all 95 E2E
cases passed. The bounded metadata/test correction passed its CLI race case and
current prepare stage, with no product-code change. The failed aggregate is not
relabelled as passing. Independent final original-Goal and scoped contribution
judgments, explicit settlement of all 21 original findings, current composition
and CO product review establish the bounded delivery. All five native Goal
criteria are satisfied, and CO accepted the exact member under Master delegation.
The normal completion commit and native finalization follow; Tasks03–06 and
Master overall Epic acceptance remain future.

TASK-008-03 adds exact-target freshness-only assessment at SQLite revision 22,
fixed per-unit history/coverage, guarded complete-file source context and canonical
document/Library/Evidence freshness separate from Review. The
[freshness record](docs/testing/region-freshness.md) preserves original source,
provider, semantic, browser/native and cleanup qualifications, including failed
cohorts and five historical unknown native drains. Task02 prompt/schema/ranking
and accepted quality remain applicable when unchanged.
The full common remains failed on a stale public E2E null expectation; all 1,423
Go and 256 other Python passes compose with the corrected complete testcase and
current documentation checks on unchanged product inputs. No fresh aggregate
pass is claimed. Independent current judgments and criterion composition support
the bounded delivery, accepted by CO under Master delegation. The normal commit
and native finalization precede Task04. Task04 overlays, Task05 decisions/undo,
Task06 drafts/assembled exit and Master overall Epic acceptance remain future.


TASK-008-04 adds schema23 separate origin-labelled relation/topic repositories,
global active-effect key reuse and finding-effect revision links, guarded
category application, closed management reads and shared Maintenance/Reader/
settings consumers. [Management evidence](docs/testing/management-overlays.md)
retains the nonempty authored-preservation execution, nondisclosing unavailable
AI links and canonical/legacy topic-basis corrections. Optional decisions export
remains unavailable. The original canonical common remains FAILED with 1,692
passes and one RF06 failure; current coverage composes the exact five-name
test-only correction and one whole-container race/persistence pass with the
unchanged members and current documentation evidence, never an aggregate pass.
Bounded browser/native observations retain the browser aggregate failure,
late Close 404, unknown pre-browser canonical baseline and ReaderMode-only scope.
Original source14+8/original16-call, partial/invalid and cleanup qualifications
remain unchanged; no model regrading, installed or physical-device proof is added.
Delegated Coordinator member acceptance establishes the bounded Task04 delivery.
Its normal completion commit and native finalization precede Task05; this record
does not start Task05. Task05 decisions/pins/undo must reconcile all linked
findings; Task06 retains drafts/full report/run-level membership discovery.
Overall Epic/Stage B and Master acceptance remain future.

TASK-008-05 adds schema24 owner decision/history/bases and current effect links,
guarded finding approve/reject, actual Topic PUT, atomic all-linked Undo memory
and exact owner-only finding-bound scan admission. The
[finding-decision record](docs/testing/finding-decisions.md) owns settled source
corrections, focused checks and qualified controlled browser/native observations.
The browser selection passed; native action/frame rows passed but its broad
Library DTO invariant aggregate failed. Separate GET-only poststate proof and
source review explain the expected fixed no-C membership coverage projection
and matching whole-DTO validators; this fixture exercises no genuine C case.
The current canonical common passed with 1,464 mandatory Go tuples exactly once
and 259 Python cases, including all 97 E2E cases; all child commands exited zero.
Current factual documentation passed its separate affected check.
Source-qualified empty selections and captured policy two/current configuration
three remain distinct. Final independent criterion composition and Coordinator
delegated member acceptance establish the bounded Task05 delivery. No commit or
native finalization is recorded here. Task06 drafts/full report/assembled exit,
overall Epic and Stage B acceptance, and physical-device qualification retain
their ordered owners.

TASK-011-01 adds optional purpose and admission-time producing-project-name snapshots at schema revision 26 across imports, generation/drafts, immutable versions and shared DTOs. [Document-purpose evidence](docs/testing/document-purpose.md) owns current checks and limits. TASK-011-02 adds schema27 stable local authoring bindings, explicit non-provider candidates, released cooperating leases, guarded tree installation and protected-recovery consumers through the existing engine. [Local authoring](docs/contracts/local-authoring.md) owns the trusted-launcher-only path exception, actual CLI inputs, receipt-first recovery and no-fallback locality rules; [its evidence record](docs/testing/local-authoring.md) owns executed checks, historical negatives, corrected-source judgment and bounded completion. Preserve open/conflicted roots and private displaced trees; only dead in-service immutable capture staging is reclaimed under existing ownership guards. Task03 purpose discovery/UI, Task04 owned-guidance extension and Task05 actual host composition remain separately owned. The final independent original-Goal assessment confirms the bounded Task02 outcome. Exact delegated member acceptance, the normal completion commit and native finalization are separate actions; Task03 follows the verified handoff. This record claims no Master overall Epic acceptance or later host/semantic qualification.

TASK-011-03 adds server-side purpose/unclassified discovery and shared
Library/search/Reader/generation/draft metadata presentation.
[Purpose-discovery evidence](docs/testing/purpose-discovery.md) owns affected
checks, settled local corrections, historical failures and source/runtime limits.
Current project names are revalidated separately from immutable producing-time
snapshots. Exact Reader/draft server metadata requires document_purpose;
purpose_discovery separately enables list/search discovery. The selected
technical review predates finite local correction; its original observations
and the adverse checkpoint remain historical. The retained independent Epic Evaluator assessed the complete original Task03 Goal on corrected tree `60d303836747ad9b95689d8355e1e0e7cf376172` as pass/achieved, with zero mandatory unmet or unverified criteria. The Coordinator accepted this exact bounded member under the continuing approved Epic delegation..
The normal completion commit and native exact-commit handoff precede Task04.
Tasks04/05 retain owned-guidance, actual-host and assembled qualification.
No Master overall Epic acceptance is established here.

## Purpose-aware owned guidance (TASK-011-04)

The preceding Task03 checkpoint retains its historical timing and evidence
qualifications. TASK-011-04 supplies the single v1.1.0 owned guidance, distinct
five-purpose criteria, exact local new-document/revision/work contract and honest
planning/execution support matrix. [Owned-guidance evidence](docs/testing/purpose-guidance.md)
owns current checks, actual Aquarium/standalone/managed observations and the
explanation-revision proof, with all original failed acquisitions, source/input,
signal-drain and review-access qualifications preserved. The original completed
technical assessment left strict E1-to-E2 proof unverified at that checkpoint;
its later proof and final original-Goal result remain distinct.
The bounded TASK-011-04 delivery is complete under delegated member acceptance.
The retained independent Epic Evaluator assessed the complete original Task04 Goal as pass/achieved, with zero mandatory unmet or unverified criteria.
The Coordinator accepted this exact bounded member under the continuing approved Epic delegation.
Task05 now completes its bounded assembled reader/semantic, owner-record,
fault/recovery and common qualification under delegated member acceptance. This record claims no
normal completion commit/native finalization or Master overall Epic acceptance.

TASK-011-05's [workflow composition](docs/testing/purpose-authoring-workflows.md)
records the real-store/public purpose, exact-reference, pre-successor Notes/Review
and recovery regressions plus the explicit already-ready Reader driver interface.
Actual same-document Plan/Report successors preserve pre-existing old personal
records and exact references; shared Chrome/native Reader campaigns now have
bounded completed observations. Their failed predecessors, renderer test-pool
preparation, source/runtime limits and unobserved named native calls remain
explicit. The work assessment met the original five Reader questions and P3/R2
additions at their bounded scope; its overall FAIL/REWORK and two Medium/one Low
factual findings remain historical. The first common failed with one Task03-owned
closed machine-fixture mismatch before the testcase's Review assertions; that
acquisition's remaining assertions stay NOT_RUN. The separate Task03 correction
is complete. The replacement common passes 1,609 Go It tuples exactly once and
371 unique Python cases without failure, error or skip; six suite hooks and
47 nested fixture statuses remain separate. Its 26 Gaori warning signatures
match START/PASSED test names containing warnings, not established native
warnings or failures. The current factual documentation overlay has separate
affected checks and does not repeat the backend common. Current work and
evidence assessments, one clean selected technical operation and the proper
final independent assessment establish the original bounded member Goal with
zero mandatory current unmet or unverified criteria. The Coordinator accepts
this exact member under the continuing Epic delegation. Its normal completion
commit/native handoff follow; whole-Epic audit and actual Master overall
acceptance remain pending. The original temporal assertion retains those later
owners without claiming their effects.


## EPIC-011 assembled authoring delivery

The preceding member records retain their historical timing and evidence limits.
All five Tasks now have verified completion commits and native handoffs. The
[assembled authoring gate](docs/testing/epic-011-authoring-gate.md) and
[Canonical Outcomes](docs/epics/EPIC-011.md#canonical-outcomes) own the completed
original-Goal integration, qualified technical/check evidence, actual Master
overall acceptance and approved sole-consumer dossier retirement. EPIC-011 is
complete. Preserve the review's actual boundary violation and excluded assertions;
the accepted composition is not a claim of flawless review conduct or expanded
host/provider/physical-device proof. EPIC-009 receives stable binding/recovery
contracts and must preserve open/conflicted roots and displaced trees until its
own guarded retention policy is implemented. Its own entry gate follows normal
completion/handoff; this closeout starts no later Epic or release/install work.

## EPIC-009 scheduling and policy controls

`TASK-009-01` is complete (`status: "done"`) and committed at
`f4235b6725c8c09c52286dd05b37dc57d3bfcd3a` (schema revision 27), delivering
mode-clearing schedule merge, `projects.<id>.maintenance.schedule: null`
reset-to-inherit (`EEP-T01-01`), registered project validation, structured
schedule/policy/retention plan impact previews, the `retainBackups`
`auto_purge_enabled` guard, shared `/settings/maintenance` and
`/settings/retention` browser/native UI, and CLI YAML/JSON round-trip
persistence.

`TASK-009-02` is complete (`status: "done"`) under delegated member acceptance
at SQLite schema revision 28 on base `f4235b6725c8c09c52286dd05b37dc57d3bfcd3a`
(accepted `T02-RESULT-C04` technical baseline
`sha256:46f53b51cf2467f43a34d5cbd346e7b32b75be22e565bf78ed05aa70fa712292` and
common-gate-verified `T02-RESULT-C03` running source
`sha256:7820c218ec50ec1370ede1feca50a031611b63121c92b8a50d6023d2e00c2aaf`,
updating `T02-RESULT-C02`
`sha256:303006fd6faa3f48829cd0f79bc6edcb63f1652bc3ffd024a4c5f321b2873012`,
`T02-RESULT-C01`
`sha256:55a85e0a914f78c0b63aa8db1b616d238648881f2327e9cf68dd0f92c81bf50e`, and
earlier `sha256:0d1ab98ed7323912ea9eeb6a44532fe4a26b82c9cf8cf336fa5e983b47a9861a`
/ Native Wails Resume 3 snapshot
`sha256:e745f522c3aabc89966c259ce3032fca896097165a28f877db03c0da1f04d65e`),
adding durable `maintenance_schedules` and `schedule_occurrences`, shared
5-field cron (`domain.ParseCronFields` / `scan.ParseCronExpression`) + IANA
timezone evaluation (spring-forward skip, fall-back earliest-UTC single
execution via `resolveLocalMinuteEarliestUTC`, leap-year rollover, and
`TASK-009-01` `5/15`, `*/61`, overflow-safe step compatibility), interval basis
advancement, future-only `next_due_at` recomputation, startup `service_stopped`
and runtime `unobserved_poll_gap` / `scheduler_delayed` `coalesce_one`
coalescing, same-revision `SpecHash` active-roster reconciliation
(`EE-T02-C01-R01`), same-occurrence `pendingGap` retry preservation and
post-commit pruning, transactional non-job outcome race guards, equivalent
active/paused scope deduplication (`target_job_state`), and shared status/report
surfaces (including non-job `recent_coalesced` outcome rendering `EE-T02-R02`)
across HTTP, CLI (`haeryong status`, `jobs show`, `scan report`), browser
(`internal/adapters/http/auth/browser/check_settings_policy.py`), public E2E
(`tests/e2e/test_maintenance_workflow.py`) and native Wails
(`spikes/viewer/check_reader_native.py --stages app,settings`).
[Scheduled configuration evidence](docs/testing/scheduled-configuration.md#task-009-02-durable-schedules-and-missed-run-coalescing)
records the component-scoped pre-`C01`, `C01` and `C02` focused checks, the
passing replacement canonical `make test KEEP_GOING=1` common gate on the frozen
`T02-RESULT-C03` source (`15/15` native commands exit `0` in `8,240,822` ms;
`1,619` selected Go `It` cases + `6` separate suite hooks; `373` Python cases
including `T00902` E2E in `193.7s`; `0` aggregate failures and `0` skips for
required cases; complete identical post-run source and empty Git index
verified, distinct from the subsequent factual-only documentation overlay), the
two earlier killed (`exit 143`) `make test` common runs, controlled-seeded vs
real-wall-clock boundaries, and all historical test/driver/review negatives
(including the unreproduced/unexplained initial native banner failure and the
unknown Native Resume 2 non-`triggered` outcome). Four-role independent
confirmation, the `6/6` original Task Goal `achieved` assessment and Coordinator
product review establish the bounded `TASK-009-02` delivery; the normal
completion commit and native finalization precede `TASK-009-03`, and
`TASK-009-03` through `TASK-009-06` and overall `EPIC-009` Stage C acceptance
remain future work.

`TASK-009-03` is complete (`status: "done"`) under delegated member acceptance
on base `e46dd6ae4a4df70e2bd5e2a568a5509a6b9eb42c` at SQLite schema revision 28
(zero DDL migration; accepted `C08` `sha256:02029cbf…` over common-gate-verified
`C07` `sha256:9304b301…`, with `C08` documentation integrity separately verified
and all `1,424` non-overlay product and test inputs identical to `C07`), adding
three-lane `ProviderCoordinator` isolation (`Lane A` automatic scan children,
`Lane B` explicit owner requests, `Lane C` reconciliation/cancellation, `X12`)
under strict `Store.mu -> p.mu` lock order, queued backpressure and `beforeSend`
capacity deferral (`RequeueProviderJob`), fail-closed undrained automatic slot
retention (`LocalClosed = false`), dispatched-only attempt accounting
(`may_have_dispatched = 1` + unresolved orphans via `ScanAttemptBudgetStatus`),
overflow-safe `max_run_seconds` deadline folding, bounded wrapping-cursor
`PollScanDeadlines` and `<= 64`-unit keyset-paginated Phase 1 child-cancellation
/ pin-release / pin-handoff slices (`stepExhaustRunBudgetBounded`), narrowed
`jobForRequestVisibility` `tx.JobRow` metadata lookup on
`POST /api/v1/jobs/{id}/cancel` for incomplete elapsed-fenced scans with
ordinary `tx.Job` preserved elsewhere, exhausted-scan coalescing exclusion
(`ActiveCoalescedScan`), exhausted-parent `reconcile_only` settlement
(`outputAllowed = false`, zero `Execute`,
`FinalizeExhaustedScanAfterReconcile`), and honest unknown-usage /
incomplete-semantic-coverage reporting across HTTP, CLI, shared browser and
native Wails (`internal/webassets/dist` inputs digest `faaddae0e4ec`).
[Scan AI budget evidence](docs/testing/scan-ai-budgets.md) records the passing
authoritative `C07` full `make test KEEP_GOING=1` common gate (`5` stages and
`15` commands in `8,593,486` ms, `1,637` Go cases including `1,308` mandatory
persistence once and `375` Python cases including `T00903` in `72.464s`), `C07`
focused `-race` `6/6`, controlled native Wails `15/15`, and unchanged-source
headless Chrome retry pass, while preserving the first `C07` Chrome HTTP
409/Reader `#overview` timeout (cause/frequency unestablished) and the
earlier `C01`/`C02`/`C04`/`C06` common failures. Four scoped affected
independent assessments (`TE`, `TO1`, `TO2`, `EE`) passed and independent
original Task Goal evaluation satisfied `6/6` criteria (`achieved`, with `TE`'s
`O-C05-1` fenced-cancel part satisfied and current restrictions on the unfenced
path belonging to `TASK-009-04`). The verified local `TASK-009-03` completion
commit and native handoff precede `TASK-009-04` (neither is asserted as executed
now); `TASK-009-04` through `TASK-009-06`, Stage C, and Master's overall Epic
acceptance remain future work.

`TASK-009-04` is complete (`status: "done"`) under Coordinator delegated member acceptance on base `cd2e3b31bb9ea6428d65490c2da9369f75be0d18` at SQLite schema revision 28 (zero DDL migration; accepted bounded D2 `sha256:a172991598a7873b7866df2ef3b656424eab9f75dee731569ed466ea58c54bc1` over tested C11 `sha256:eff77aab57ccb7fc704f73d8256ad408f0df3eade8397932a923832f8521effe`), enforcing live action-time policy, source-permission, target-lifecycle, and stop-fence restrictions during running scheduled and manual scans: `GuardProvider` source/disclosure/lifecycle/base-version rechecks and pre-`Prepare` saved-continuation refusal (`authority_reconciliation_required` on the child job with separate child-item `permission_changed` observation, preserving the saved attempt and `:result` pins without pausing the parent scan as `outcome_unknown`), `ResolveCurrentScanPolicy` stricter-mode evaluation and `RecordScanPolicyAudit` (`ScanReport.PolicyAudit` with optional truthful `captured_policy`, `last_evaluated_config_revision`, `last_evaluated_permissions_revisions`, action-time `project_modes`, and bounded `observations`), `F-009-04-TP-04` cross-project vs same-project nomination guards, `FenceFindingAutoDraft` (`scan_finding_auto_draft_fence`) re-expansion fencing alongside eligible sibling `scan_policy` drafts and explicit owner `owner_selected` draft creation (`M12`), in-flight target document update/Trash races preserving rejected same-evidence suppression (`owner_decision_suppressed`), pinned topics, and Review (`M04`, `M05`), unfenced authority-loss and scheduled-scope explicit-cancel handoff via `PutScanStopIntent` (`scan_stop_intent`) with bidirectional first-cause preservation (`authority_revoked` vs `cancelled`), `ChildCleanupPending` bounded cleanup cursor re-entry, `ClaimJob` `started_at = NULL` clock preservation across real `Store` restart (`CO-T04-C10-RESTART-TYPED-CLOCK`), and `BudgetExhausted == false` across bounded `<= 64`-unit cleanup slices (`SC-T04-CAPTURED-CURRENT`, `SC-T04-HANDOFF`), and protected offline restore separating `restored_repair_cancelled` (`B10`) from `restored_verification_required` / `outcome_unknown` on `maintenance` and `scan_policy` `generation` children (`X13`), together with strict `tests/contracts/schema.json` `$defs.scan_policy_audit` definitions and shared `/maintenance/jobs/{id}` UI (`internal/webassets/dist` inputs digest `afba180c7579`). [Running-job restriction evidence](docs/testing/running-job-restrictions.md) preserves the historical C1 common failure, C1/C2 reviews, C10 historical common pass (`sha256:2a7e94e...`, scoped to C10 only), and pre-C11 isolated `T00904_C10_RESTART_TYPED_CLOCK` failures alongside the passing C11 evidence (`1,428` matched input rows post-run): full canonical `make test KEEP_GOING=1` (`5` stages / `15` commands exit `0` in `8,981,179` ms, `1,645` selected Go `It` cases + `6` suite hooks and `376` Python cases including `T00904` `E1–E4` in `143.094s`), focused `14/14` SQLite persistence `-race`, and C11 controlled Native Wails (`18.955s`, `16/16` probe rows) and Headless Chrome (`16.745s`, clean teardown, zero live product-provider calls and no physical-device execution). Independent original Task Goal evaluation satisfied `6/6` criteria (`achieved`), strict current independent composition (`17` report references / `180` exact original closures) and Coordinator product review passed, and Coordinator accepted exact bounded `TASK-009-04` under Master's retained `EPIC-009` delegation. This post-acceptance factual overlay receives separate affected documentation checks without claiming a fresh backend common rerun. Verified local `TASK-009-04` completion commit and native handoff precede `TASK-009-05` (neither is asserted as executed yet); `TASK-009-05`, `TASK-009-06`, Stage C, and Master's overall Epic acceptance remain future work.


The preceding paragraph retains the historical `TASK-009-04` checkpoint
(`TASK-009-04` is committed at `fc584790e668b3f7c69b24fa3e92df9e8f459426`).
`TASK-009-05` is complete (`status: "done"`) under Coordinator delegated member
acceptance on base `fc584790e668b3f7c69b24fa3e92df9e8f459426` at SQLite schema
revision 29 (accepted exact C7 target
`sha256:21a1bf18f36ea1a8024c59fc2eff7d33e06cfecdf2adac9c83df6336b96d7a54`),
delivering explicitly enabled retention execution:
`retention_policy_confirmations`, `retention_state`, `retention_runs`,
`retention_audit`, nullable `jobs.finished_at` and `events.created_at`, four
rev-29 bounded-lookup indexes (`retention_audit_by_category_time`,
`events_by_epoch_seq`, `object_pins_by_owner(owner_kind, owner_id, pin_id)`,
and calendar-checked nanosecond-UTC partial index
`copy_sets_committed_retirement_due`), dedicated daemon-owned
`retention.Coordinator` sweeps separate from AI with bounded rotating
`ProbeRetentionDueWork` and off-`Store.mu` `mode=ro` Trash blocker checks,
clock-anomaly pause and receipt-backed `POST /api/v1/retention/reconcile-clock`
(`428` missing `Idempotency-Key`), descriptor-anchored guarded backup
retirement (`ExpireBackupSet`/`ContinueBackupRetirement`) with exact deciding
post-verify audit revision attribution and cross-profile export overlap guards,
four `indefinite_protected` authoring/recovery tree classes, and
HTTP/CLI/desktop/`/settings/retention` surfaces (regenerated
`internal/webassets/dist` inputs digest `658999809b84`).
[Retention execution evidence](docs/testing/retention-execution.md) preserves
historical C1–C6 negatives and diagnostics alongside the passing exact C7 full
5-stage Canonical Common (`9,756,800` ms, exit `0`, `1,668` selected Go specs =
`232` unit + `103` integration + `1,333` persistence, and `378` Python tests =
`135` unit + `126` integration + `117/117` E2E including retention E1 `#87`
with owner/scoped workflow `job.read` visibility and fixed restarted search
`#115`), applicable C5 serial controlled Chrome (`44` cases) and offline native
Wails (`15+10`) receipts (zero live product-provider calls and zero
physical-device execution), strict current independent composition, and
independent original `6/6` Task Goal `achieved`. This post-acceptance factual
record overlay receives separate affected documentation checks without claiming
a fresh backend common rerun. This member is accepted under delegated authority
and its local completion commit and native handoff follow (neither is asserted
as already performed); `TASK-009-06`, Stage C, Master overall Epic acceptance,
and release/physical work keep their original ownership.

The preceding paragraph retains the historical `TASK-009-05` checkpoint
(`TASK-009-05` is committed at `891a718c7625012543e9b4df5c0084286cc722ac`).
`TASK-009-06` is complete (`status: "done"`) under Coordinator delegated member
acceptance on base `891a718c7625012543e9b4df5c0084286cc722ac` at SQLite schema
revision 29 and frontend inputs digest `658999809b84` (accepted exact C2 target
`sha256:143a62cdaa4b1b6491203108fa2119fb68afda3f79b61b5081046f8567e05400`, zero
production non-test edits and `1,449` non-record behavior/input rows
byte-identical to C1 Common target
`sha256:fded0ba25ba63fdb5a31e76d7218ed2f73ba8e37917479dc7f0f92bd513c8ac5`),
adding the assembled 4-phase Stage C unattended operation and genuinely
older-backup recovery E2E (`tests/e2e/test_stage_c_unattended.py`), controlled
launcher retention/authoring/external-origin + durable pre-`ack` `sent` wiring
(`cmd/haeryong/controlled_ui_launcher_test.go`), real offline-daemon Chrome
Notes proof (`internal/adapters/http/auth/browser/check_reader.py
--offline-notes-only`), and the Stage C operation/recovery report and `EPIC-009`
handoff index. [Unattended operation evidence](docs/testing/unattended-operation.md)
preserves the historical prerequisite pre-Common `exit 2`, `r1`–`r6`
failed/interrupted runs, Chrome socket `EINVAL` diagnostic, and original first
`TE` `TE-R1-01` finding (with optional `TE-R1-02` plan-drift disclosure)
alongside the passing C1 5-stage Canonical Common (`9,549,458` ms = `2h 39m
09.458s`, exit `0`, `1,668` Go = `232` unit + `103` integration + `1,333`
persistence including `freshness_test.go:906-1045`, and `379` Python = `135`
unit + `126` integration + `118/118` E2E including `#110` no-provider coverage
and `#118` Stage C E2E), the separate off-product scratch-only HTTP `200`
freshness coverage probe, serial offline Chrome/Wails Pair B + Chrome
`--offline-notes-only` + carried Pair A Settings (`unknown_impact: false`),
same-author affected `TE` closure (`pass`), strict current independent C2
composition (`ready`), and `5/5` original Task Goal `achieved` (controlled host,
browser/Wails, zero live product-provider calls, zero physical-device execution,
and zero new public endpoints). This post-acceptance record-only factual overlay
receives Coordinator affected `docs-integrity` without repeating Canonical
Common; `TASK-009-06`'s local completion commit and native handoff follow
(neither is asserted as already performed), and `EPIC-009` remains `in_progress`
pending Stage C whole-Epic integration/audit, Master overall `EPIC-009`
acceptance, closeout/dossier retirement, and `EPIC-010` release/physical work.

## EPIC-012 provider-neutral wiki manager (completed)

[EPIC-012](docs/epics/EPIC-012.md#canonical-outcomes) is **Completed** after Master overall acceptance on `2026-12-25` (closeout follows commit `04bc3b0d06f2ee2e94d308385c540d77565c9ee0`), delivering schema revisions `32`–`35`, the closed 15-tool MCP server (`list_proposals`, `evidence.items` schema, `search` fix), owner personas & fixed role contracts, scoped `manager_notes`, manual/scheduled manager runs, `lifecycle_proposal` findings, the owned Dolgorae supervisor and `/v2` gated adapter (`2026-12-24` standing Agy and `2026-12-25` standing `codex.read_scope` approvals), DB-first `outcome_unknown` `kind="scan"` reconciliation, `223` operation-manifest routes, and default-config 3-provider live v2 evidence recorded in [epic-012-wiki-manager-gate.md](docs/testing/epic-012-wiki-manager-gate.md). Sole-consumer `docs/todo/TODO-EPIC-012-wiki-manager.md` is retired; AI remains off by default, and `EPIC-015` opens next.

## EPIC-013 companion stack-diagram authoring guidance and release metadata (completed)

The [2026-11-29 owner amendment](docs/decisions.md#owner-amendment-2026-11-29-companion-stack-diagram-authoring-guidance-and-release-metadata)
adopted [EPIC-013](docs/epics/EPIC-013.md#canonical-outcomes) after completed
EPIC-010 and ahead of EPIC-014, EPIC-016, and EPIC-012 (`EPIC-010 -> EPIC-013 -> EPIC-014 ->
EPIC-016 -> EPIC-012 -> EPIC-015`) for the `v0.1.1` cycle. `TASK-013-01` (`8a0b556`, refined
in `496b649`) delivered `skills/use-haeryong/SKILL.md` v1.3.0 (`117f6ccf...`,
including interactive `$aquarium:dev-setup-global` install guidance and
non-blocking inline SVG / locally pre-rendered Mermaid·PlantUML fallbacks) and
v1.3.0 doc synchronization; `TASK-013-02` (`051f631`) delivered the pure
`compatibility_manifest(...)` helper with strictly additive `companion_skills`
in `packaging/build_macos.py`, unit tests in
`tests/unit/test_packaging_manifest.py`, the canonical schema in
`docs/contracts/package.md`, and synchronized `CHANGELOG.md`, `TESTING.md`, and
operator/packaging docs ([Task01–02 evidence](docs/testing/companion-stack-diagram.md));
and `TASK-013-03` (`fd6b67d`) plus whole-Epic validation remediation (`256e7aa`)
and post-refinement checks (`496b649`) added opt-in `--companion-diagram-only` in
`internal/adapters/http/auth/browser/check_reader.py` and verified candidate
`0.1.1-rc.1` packaging, isolated Reader rendering (synthetic, scoped non-LLM real
`stack-diagram`, and fallback), and the full canonical `make test` gate
([assembled gate record](docs/testing/epic-013-companion-skill-gate.md)).
Whole-Epic validation passed and Master overall acceptance closed `EPIC-013`,
promoting the retired sole-consumer dossier's durable map to
[Canonical Outcomes](docs/epics/EPIC-013.md#canonical-outcomes). Decision 5
(`~/.agents/skills/` and `~/.claude/skills/` untouched by Haeryong) and the
Node-free runtime remain intact, and AI stays off by default. Aquarium's
repository owns registering `stack-diagram` in `tool-catalog.md` and
`dev-setup-global` after `v0.1.1` release.

## EPIC-014 and EPIC-015 Gul cockpit (planned)

The preceding records retain their historical timing and evidence limits. The
[2026-11-29 owner amendment](docs/decisions.md#owner-amendment-2026-11-29-gul-cockpit-service-profile-and-trusted-ui-retirement)
registers [EPIC-014](docs/epics/EPIC-014.md) with five planned Tasks and
[EPIC-015](docs/epics/EPIC-015.md) with five. The approved order is EPIC-013,
EPIC-014, EPIC-016, EPIC-012, EPIC-015. EPIC-014 is additive: an owner-only
socket, a cockpit principal acting as the owner under a class ceiling, an
operation manifest, a renderer shell-origin registry, a host client transport
with a consumable screen build, and cross-tool context refs. EPIC-015 is
breaking: it removes the trusted web UI, Browser Connect pairing, browser-only
configuration and the Companion after Gul reaches parity. The shared interfaces
are defined in the Gul repository and cited in
[EPIC-014](docs/epics/EPIC-014.md#shared-specification); the historical
execution dossier `docs/todo/TODO-EPIC-014-gul-cockpit.md` (retired upon
`EPIC-015` closeout into [EPIC-014 Canonical Outcomes](docs/epics/EPIC-014.md#canonical-outcomes)
and [EPIC-015 Canonical Outcomes](docs/epics/EPIC-015.md#canonical-outcomes)) linked the owners
and open design decisions for both Epics. Registration is planning only: no
member has started, no listener, route, setting or schema is added, nothing is
removed, and AI stays off by default. EPIC-014 closes on its own
offline-verified members and records the producer delivery; Gul's gate K2
opens when EPIC-014 is delivered and Gul verifies it in its own E21, so EPIC-012
does not wait for Gul. EPIC-015 depends on EPIC-014 and EPIC-012; its first
Task, `TASK-015-05`, runs the assembled gate against a real Gul shell from the
Gul release that Gul's E32-T3 produces. Every EPIC-015 Task starts only after
the read-only Gul preflight recorded in its Epic passes; Gul's E32 supplies that
release and the parity preflight. A
Gul installation, service startup, a network or proxy change and a release each
need their own scoped authorization. Gul's repository owns its implementation,
its schedule and the shared specification.

## EPIC-016 test pyramid restructuring (completed)

The [2026-12-05](docs/decisions.md#owner-amendment-2026-12-05-test-pyramid-restructuring-deduplication-and-race-safe-verification-gate)
and [2026-12-08](docs/decisions.md#owner-amendment-2026-12-08-zero-external-components-in-unit-and-integration-with-non-overlapping-layers)
owner amendments govern [EPIC-016](docs/epics/EPIC-016.md#canonical-outcomes),
which is **Completed** after actual Master overall acceptance on 2026-12-08
across all twelve ordered Tasks (`5176c17`..`e2abc85`) ahead of planned
EPIC-012 and EPIC-015
(`EPIC-010 -> EPIC-013 -> EPIC-014 -> EPIC-016 -> EPIC-012 -> EPIC-015`).
`persistence` is retired into the four-stage race-enabled `vp-7` gate
(`prepare`, `unit`, `integration`, `e2e`) with permanent zero-allowlist
`prepare` AST and dependency guards (`tests/tools/checklayers` and
`tests/run_checks.py`) banning all six external components across Go `unit`
(`1,124` specs) and pure in-memory Go `integration` (`412` specs) plus
production `internal/testutil` isolation, Master's narrow 2026-12-08 Python
meta-tooling self-test exemption (`tests/unit/test_orchestration.py`,
`tests/unit/test_purpose_authoring_corpus.py` [`tmp_path` disk I/O only],
`docs/testing/test_validate_docs.py`, and opt-in
`tests/contracts/test_cockpit_contract.py` Gul probe), and deduplicated
parallel `-race` `tests/e2e` (`36` cases, including `1` opt-in Gul probe).
Final `3×` hang-guard budgets (`tests/run_checks.py`, `.gaori/tester.yaml`),
two consecutive passing full 4-stage runs (`make test` and
`make test KEEP_GOING=1` with zero skips, zero data races, and all 7 structured
reports verified), and Master-accepted bounded residuals are recorded in
[epic-016-test-pyramid-gate.md](docs/testing/epic-016-test-pyramid-gate.md) and
[test-pyramid-audit.md](docs/testing/test-pyramid-audit.md). Sole-consumer
execution dossier `docs/todo/TODO-EPIC-016-test-pyramid.md` is retired into
[Canonical Outcomes](docs/epics/EPIC-016.md#canonical-outcomes), historical
`docs/testing/*.md` (including `vp-6`) stay untouched, and AI stays off by
default.

## EPIC-017, EPIC-018, and EPIC-019 (completed)

[EPIC-017](docs/epics/EPIC-017.md#canonical-outcomes) (`2026-12-17`),
narrowed [EPIC-018](docs/epics/EPIC-018.md#canonical-outcomes) (`2026-12-18`,
`431e5ba`), and [EPIC-019](docs/epics/EPIC-019.md#canonical-outcomes)
(`2026-12-23`, `TASK-019-01 -> TASK-019-05 -> TASK-019-02 -> TASK-019-03 -> TASK-019-04 -> TASK-019-06`)
are **Completed** after Master overall acceptance; sole-consumer dossier
`docs/todo/TODO-EPIC-019-test-optimization.md` is retired into
[Canonical Outcomes](docs/epics/EPIC-019.md#canonical-outcomes). Under the
[2026-12-22 owner amendment](docs/decisions.md#owner-amendment-2026-12-22-testability-seams-behavioral-test-migration-and-two-tier-verification-pipeline)
and active [`vp-8`](docs/testing/epic-019-verification-profile.md), `EPIC-019` keeps
100% zero network/subprocess/signal/real-clock enforcement across all `unit` and
`int` specs while allowing scoped `1-B` in-process local SQLite and private temp
directories only in `Label("integration")`-only files inside storage/assembly
packages (`internal/adapters/sqlite`, `internal/adapters/foundation`,
`internal/adapters/clientstate`, `internal/adapters/content/staging`, and
`tests/integration/...`, verifying populated `rev 1 -> rev 31` forward/rollback
migrations, retiring ordered SQL-regex `sqlmock` mocks, and reclassifying all 4
build-tagged live/replay provider files to `manual_provider_live` /
`manual_provider_replay`); extracts internal `runDaemon` (`main.go:268-527`,
keeping `os.Unsetenv` in `run()`'s `daemon run` branch) with concrete
`*foundation.Store` and scan hooks for `controlled_ui_launcher_test.go`
deduplication alongside host/worker `Clock` seams without introducing a
monolithic `Store` interface or weakening untagged production security pins
(`state_prod.go`, `provider_transport.go`); replaces brittle
prose/table-scraping/raw-`.go`-SHA-256 tests with behavioral contracts; retains
`0700`-protected E2E failure logs/profiles without `.status.json` child-error
masking; and splits verification early into routine `make test` (`test-prepare`
[with 4-target cross-build] `-> test-unit -> test-int -> test-e2e`
[`test-e2e-system -> test-e2e-ui`]) and mandatory Epic-closeout/Release
`make test-deploy` (`test-prepare -> deploy-unit -> deploy-int -> deploy-e2e`
with per-package dry-run filtering, `0 enrolled` sub-layer handling, `-race`
`check_cockpit_renderer.py`, and hard 5-report verification, zero `test-offline`
target, and zero quantitative timing gates). Its [gate record](docs/testing/epic-019-test-optimization-gate.md)
(`Decision: pass`) records four consecutive passing `-race` stability runs on
frozen code/test tree `f16db03`, Whole-Epic Validation v3 (`EE` `pass`;
`herdr-review` `COMMENT`, `High 0`), accepted non-blocking residuals (`M1`,
`L1`–`L3`), and untouched `SchemaRevision = 31` / wire / skill / security pins;
AI stays off by default, and [EPIC-012](docs/epics/EPIC-012.md) opens next
(`EPIC-017 -> EPIC-018 -> EPIC-019 -> EPIC-012 -> EPIC-015`).

## EPIC-015 TASK-015-02 headless retirement (in progress)

`TASK-015-02` (`status: "done"`, [trusted-ui-retirement.md](docs/testing/trusted-ui-retirement.md)) retires trusted web UI shell/asset serving from `cmd/haeryong` (detaching all HTML/JS/CSS shell assets from `internal/webassets` while keeping `dist/renderer/loader.js`), retires Browser Connect pairing (`/api/v1/auth/pairings*`, `/local/v1/pairings*`, CLI `auth pairings/approve/reject/pair`), retires browser-only and `EPIC-017` Tailscale management exposure configuration (`network.remote_enabled`, `network.external_base_url`, `network.allowed_origins`, `security.remember_device_default`, `security.pairing_expiry_seconds`, Tailscale Serve `doctor`/`launchd` hooks), adds HMAC-signed loopback local-control CLI owner issuance (`POST /local/v1/owner-sessions` -> `haeryong auth connect [new]`), and upgrades SQLite to schema revision `36` (revoking active legacy paired sessions with `session_kind='legacy_paired'` / `revocation_reason='retired_legacy_paired_session_epic_015'` while retaining history and all library data, stripping retired config keys while atomically carrying forward active owner `retention_policy_confirmations` & owner `actor`, and persisting `config_migration_notice` in `resource_revisions`, startup logs, `/api/v1/status`, and `doctor`). Under Option A, `tests/contracts/{schema,operation-manifest,response-sensitivity}.json` remain byte-identical for Gul `E32-T3` (`5624be70`) compatibility.

## EPIC-015 TASK-015-03 Companion and web screen retirement (done)

`TASK-015-03` (`status: "done"`, [companion-screen-retirement.md](docs/testing/companion-screen-retirement.md)) retires the Wails Companion (`desktop/`), native reader facade, Companion origin/handoff allowances (`Haeryong-Companion-Origin`, `http://127.0.0.1:9271`, `wails://`, `wails.localhost`), unconfigured-shell top-level `/r/` redirects to deleted `/documents/...` routes, Haeryong web screen sources, `frontend/consumable/`, React frontend dependencies, `TestTask06ControlledUILauncher`, and 33 legacy trusted-UI browser drivers under D53 (zero screen-source handover to Gul `5624be70`). Headless packaging (`packaging/build_macos.py`) emits only `haeryong-<version>-darwin-arm64.tar.gz` with zero Wails/desktop/Node/Xcode dependencies; `deploy-e2e-ui` drops `desktop/readerfacade` while keeping `check_cockpit_renderer.py --race`; `frontend/` retains only reproducible `haeryong-loader-v3` (`/__haeryong/loader.js`, SHA-256 `d310fd58b634...`, verified Node-free in `tests/contracts/test_repo_drift_contracts.py`); Option A contract pins remain byte-identical; and full `make test` + `make test-deploy` belong to `TASK-015-04`.

## EPIC-015 trusted UI and Companion retirement (completed)

[EPIC-015](docs/epics/EPIC-015.md#canonical-outcomes) is **Completed** under actual Master overall acceptance (`2026-12-26`, [decisions.md](docs/decisions.md#closeout-disposition-2026-12-26-epic-015-overall-acceptance-and-final-closeout)) across all five ordered members (`TASK-015-05` `777ff850`, `TASK-015-01` `894529a1`, `TASK-015-02` `30c3f669`, `TASK-015-03` `2ccda545`, `TASK-015-04` `07772043`) and independent Whole-Epic Validation (`e15-ee`: `PASS_WITH_QUALIFICATIONS`). [epic-015-headless-retirement-gate.md](docs/testing/epic-015-headless-retirement-gate.md) records the clean `git archive` headless candidate binary `0.2.0-epic015` (`d3fa9887...`, SQLite schema rev `36`, `ZERO_WAILS_DESKTOP_DEPS`), triple-predecessor (`v0.1.0` rev `29`, `k10-haeryong-epic018` rev `31`, `haeryong-epic012` rev `35` -> rev `36`) profile migrations, real Gul `5624be70` (`Rev 1.7.0`) owner walkthrough with zero Haeryong-served HTML shell pages, full CLI/skill/grant/authoring/backup/export/protected-restore (`RecoveryHold` + `restore review`) invalidation & Gul re-access, live open-page Gul stop/restart (without navigation) + removed-route/Companion refusal faults, uninterrupted `make test` (`17m56s`, `0 DATA RACE`) and `make test-deploy` (`52m29s`, `0 DATA RACE`), Option A frozen contract pins, confirmed CLI/API-only retention of the 6 `E32-T2` + 3 non-`E32-T2` items, accepted headless `gul serve` AppKit-only directory import qualification limit (`Gul.app` AppKit directory import & file download without Companion verified in Gul `E33-T1` Scenario 4), and sole-consumer retirement of `docs/todo/TODO-EPIC-014-gul-cockpit.md` into [Canonical Outcomes](docs/epics/EPIC-015.md#canonical-outcomes). AI remains off by default.
