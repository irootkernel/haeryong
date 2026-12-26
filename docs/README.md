# Haeryong Execution Specification

**Bundle version:** 1.6.2

**Edition:** EPIC-001 execution baseline: initial frontend/layout selections, dated subscription and deployment limits, and faithful task metadata. Product scope, D-08/D-09/D-10 and unrestricted directory/JavaScript behavior are unchanged; G-STACK, bounded G-AUTH, G-VIEW and G-AI have executed; bounded G-VALUE has executed; selected G-CONTRACT has executed.

**Baseline:** Haeryong Concept Proposal, Revision 4, as amended by the owner's 2026-10-10 personal-tool and directory-result directions (D-08 and D-09), plus the 2026-10-11 approval of additional tailnet-only HTTPS renderer-port experiments (D-10).

**Prepared:** 2026-10-13

**Status:** EPIC-001 has completed internal validation; its [prepared closeout record](epics/EPIC-001.md#prepared-closeout-record) takes effect only when committed after actual Master overall acceptance. TASK-001-01 through TASK-001-05 and TASK-001-07 are complete; TASK-001-06 is complete after the verified Task07 commit; [G-CONTRACT](testing/contract-freeze.md) records bounded `pass` for the selected schema/fixture/calibration and reviewed evidence composition. Whole-Epic audit and final internal validation passed at the recorded revision; actual Master overall acceptance and the conditional closeout commit remain separate. Follow canonical Task states and explicit dependencies. [G-STACK](testing/stack-spike.md) and bounded [G-AUTH](testing/auth-ingress-spike.md) record `pass`; [G-VIEW](testing/viewer-spike.md) records `pass`; [G-AI](testing/provider-source-spike.md) records bounded `pass`; [G-VALUE](testing/knowledge-value-spike.md) records bounded `pass`; [G-CONTRACT](testing/contract-freeze.md) records bounded `pass`. The [2026-10-15 owner amendment](decisions.md#owner-amendment-2026-10-15-agent-operated-private-browser-gate) selects an agent-operated actual Aside browser on private HTTPS for the initial G-VIEW proof, with Android Chrome and Safari retained for later platform-support/release verification. The stack/auth/viewer spikes are executable experiments, not a production application. The closeout boundary and later implementing owners retain their actual-evidence obligations; no additional specification-only review round is a prerequisite.

Haeryong is a personal developer's AI-maintained, source-grounded knowledge wiki. The owner uses tools such as Codex, Claude or Grok to produce readable explanations of their work, then uses Haeryong to read, interact, ask questions and keep review history. One result is a directory that can contain many HTML pages, nested folders and any supporting files. Haeryong imports the selected tree, generates its inventory, preserves its paths and renders pages on demand. Normal HTML, CSS and JavaScript are the default, including libraries, modules and external resources under ordinary browser rules. There is no Haeryong-imposed HTML/package size, file-count or directory-depth ceiling, mandatory author manifest, required index.html or file-extension allowlist. This bundle turns that workflow into implementation contracts, a proposed product UI, sequential work packages, and focused delivery checks. The immediate reading workflow works for ordinary AI output without source enrichment. Exact source evidence, Q&A and maintenance add value when available without making the raw directory harder to import. Specification prose is Markdown. The read-only documentation validator is a development utility; embedded code, JSON and configuration blocks remain specification examples, not existing Haeryong commands or deployed services.

## Current implementation boundary

EPIC-002 has completed its verified headless foundation, beginning with [TASK-002-01](tasks/EPIC-002/TASK-002-01.md). The root Go module now supplies explicit profile initialization, a single-writer foreground daemon and authenticated local-control discovery/stop; [the implementation evidence](testing/profile-lifecycle.md) records executed checks and limits. [TASK-002-02](tasks/EPIC-002/TASK-002-02.md) now supplies real profile/bootstrap, SQLite and immutable-object/local-operation foundations; [its evidence](testing/storage-foundation.md) records actual checks and current review limits. The daemon reports storage readiness only after durable bootstrap and reference verification. [TASK-002-03](tasks/EPIC-002/TASK-002-03.md) adds the current owner bootstrap/session and trusted connect boundary; [its evidence](testing/authenticated-sessions.md) distinguishes real executed checks and remaining review/private-ingress/native limits. [TASK-002-04](tasks/EPIC-002/TASK-002-04.md) adds resumable streamed uploads, durable seal/import jobs and atomic directory publication; [its evidence](testing/atomic-import.md) records current backend checks and limits. [TASK-002-05](tasks/EPIC-002/TASK-002-05.md) adds authenticated queries/streamed files, durable import/validation/recovery CLI and revisioned configuration authority; [its evidence](testing/query-cli-configuration.md) records current execution and review limits. [TASK-002-06](tasks/EPIC-002/TASK-002-06.md) repeats actual process/fault/pin recovery and current macOS/Linux ARM64 regressions; [its evidence](testing/foundation-recovery.md) records the verified offline headless entrypoint, exact canonical F12 and four compilation targets. All six member Tasks, current native checks, independent whole technical review and Task/Epic Judge assessments have passed; the [EPIC-002 gate](testing/epic-002-foundation-gate.md) records pass for this headless scope. TASK-003-01 is complete for its shell/adapter scope: the shared React trusted shell, browser/native transport adapters and committed compiled assets are delivered on the existing listener, with [frontend shell evidence](testing/frontend-shell.md) recording current executed checks and remaining limits. TASK-003-02 delivers shared-UI result transfers with resumable streams and real host-destination delivery; [the transfer record](testing/result-transfer.md) owns its executed checks and limits. TASK-003-03 delivers the shared multi-page Reader with isolated renderer delivery, personal reader resources and the reused native ReaderMode harness; [the Reader record](testing/reader-viewer.md) owns its executed checks and limits. TASK-003-04 adds the shared Reader's evidence presentation — SourcePanel/VersionHeader, the typed evidence query adapter and its closed browser/native/Go operations with the supplied-metadata `{etag, stream}` bridge — with [its record](testing/evidence-presentation.md) stating the fixed contract, executed candidate checks and remaining review limits; TASK-004-01 adds approved exact-revision evidence verification/history, owner-triggered source observation, committed target-bound coverage and availability summaries, project registration/source configuration and CLI `sources observe` / `assessments list`. The shared three transports and Evidence action use `features.source_verification`; [the source-observation record](testing/source-observation.md) records the executed final-candidate checks and limits. TASK-004-02 delivers authenticated static text/region search through HTTP, CLI and the shared Library/native clients; [its evidence record](testing/text-region-search.md) records the approved A1 tie repair, the real-sample evidence and its limits. TASK-004-03 delivers canonical pinned references: immutable authored declarations with structural exact-version edges, read-time-eligible GET/HEAD list and resolve with the matching CLI, and capability-gated exact cross-project Reader navigation with host region selection and source return in the browser and native clients. [Its evidence record](testing/pinned-references.md) records the real-sample Gaori → Mulgae M11 case, the seeded matrix and their limits. Semantic assessment production remains with its ordered owner; TASK-005-01 supplies explicit personal Review as described below. Remote CI remains not_run, AMD64 is compilation only, and the assembled responsive/cross-client, provider and private-device gates remain with their ordered owners. The existing EPIC-001, spike and R5 qualifications remain unchanged.

The root [TESTING.md](../TESTING.md) owns common headless test commands, strict layer boundaries, canonical frameworks and isolated E2E setup. The active [EPIC-019 verification profile (vp-8)](testing/epic-019-verification-profile.md) selects the two-pipeline `-race` verification contract (`make test` for routine Task checks and mandatory `make test-deploy` at Epic/Initiative closeout and Release) with zero-network `unit`/`int`, file-level `1-B` local-SQLite `int`, and `0700` E2E failure-artifact retention. Historical [EPIC-016 verification profile (vp-7)](testing/epic-016-verification-profile.md) and [EPIC-005 verification profile (vp-6)](testing/epic-harmony-verification-profile.md) remain preserved for historical records.
The shared `make test` aggregate replaces the former monolithic runner without changing the historical EPIC-002 evidence or later product gates.

TASK-003-05 is complete: the thin Wails companion uses the shared native
facade, Go-held onboarding and credentials, and the shared import/download
engines. [Its implementation record](testing/desktop-companion.md) describes
the qualified packaged fixture, actual owner picker callbacks, independent
daemon lifetime, streamed transfers, native isolation and page/transfer
recovery on the available Darwin host. Whole-Task review and Main delegated acceptance establish this delivery
boundary; TASK-003-06 owns the assembled responsive/cross-client gate.

TASK-004-04 adds canonical scoped backlinks, separate Reader Links sections and owner-only deterministic index validation/rebuild without a schema migration or AI. [The backlink record](testing/backlinks.md) records its accepted delivery, executed checks and recovery limits.

TASK-004-05 adds pinned Copy link, automatic session-return navigation and the shared Versions view with progressive structural comparison. [Its record](testing/deep-links-versions.md) distinguishes executed browser/native checks, synthetic personal/assessment evidence and verification limits. TASK-005-01 now adds explicit version Review, history, Home summaries and the last-Reviewed comparison default; [its record](testing/version-review.md) records the executed final-candidate checks and limits.

TASK-004-06 adds the two-project knowledge gate composition over the existing source/search/link/Versions surfaces. [Its record](testing/two-project-knowledge.md) contains the relevance report, agent-only saved-reader worksheet and EPIC-004 evidence index.

TASK-005-02 adds exact anchored Notes, conflict-safe Save and explicit
reattachment/history, safe Markdown, saved-context recovery and independent
Revisit/Home with three-transport parity at SQLite revision 11. The
[Notes record](testing/anchored-notes.md) records the executed final-candidate
checks and limits.

TASK-005-03 adds document Archive/Trash/Restore, revision-bound impact plans and an
owner Trash list across HTTP/native/desktop and CLI at schema revision 12. The
[lifecycle record](testing/document-lifecycle.md) records the executed final-candidate
checks and limits; protected restore retains its later owner.

TASK-005-04 adds guarded manual purge, permanent minimal version reservations and
resumable pin-safe content GC at schema revision 13. The shared owner confirmation,
CLI and three transports retain exact plan/202 identity. The [purge record](testing/manual-purge.md)
records the executed final-candidate checks and limits.

TASK-005-05 implements coherent host-local backup, exact scoped directory/ZIP export
and exclusive protected restore at schema revision 14. Settings and purge read real
backup status. [The recovery record](testing/backup-recovery.md#review-and-acceptance)
records the final-candidate checks, delegated Task acceptance and remaining limits.
Encryption and scheduling are not delivered; DF-02 remains explicitly deferred.

TASK-005-06 completes the two-project owner-state composition: actual browser and
native Save/Review, exact anchors/history/context through restart and protected
recovery, lifecycle safety and complete original-directory export/reimport.
[The owner record](testing/owner-records.md) states the execution boundaries;
[the Epic handoff](testing/epic-005-owner-gate.md) separates Task delivery from
assembled Epic review and Master's overall acceptance.

`TASK-015-02` (`EPIC-015`, [trusted-ui-retirement.md](testing/trusted-ui-retirement.md))
retires trusted web UI serving on the management listener, Browser Connect pairing
(`/api/v1/auth/pairings*`, `/local/v1/pairings*`, CLI `auth pairings/approve/reject`),
browser-only configuration (`network.allowed_origins`, `security.remember_device_default`,
`security.pairing_expiry_seconds`), and Haeryong's `EPIC-017` Tailscale management
exposure switch (`network.remote_enabled`, `network.external_base_url`, Tailscale Serve
`doctor`/`launchd` hooks) at SQLite schema revision `36`, adding HMAC-signed loopback
CLI owner issuance (`POST /local/v1/owner-sessions` -> `haeryong auth connect [new]`),
revoking active legacy paired sessions with full history retention, carrying forward
active owner `retention_policy_confirmations` across the rev `35 -> 36` config strip,
and keeping `tests/contracts/{schema,operation-manifest,response-sensitivity}.json`
byte-identical under Option A for Gul `E32-T3` (`5624be70`) compatibility through
`TASK-015-04`. Companion and screen-source retirement belong to `TASK-015-03`.

## Start here

TASK-006-01, TASK-006-02 and TASK-006-03 are complete within their bounded
foundation/source/transport scopes. The [managed-source implementation record](testing/managed-sources.md)
covers capture, selected snapshots and remembered Sources defaults. The
[provider-attempt foundation](testing/provider-attempts.md) describes durable
attempt/input/result accounting, one-use fencing and recovery at revision 15;
[provider transport](testing/provider-adapter.md) adds the verified personal
subscription adapter and owner status at revision 17. Public generation/skill
publication, saved Q&A and the assembled Epic exit retain TASK-006-04/05/06
ownership; TASK-006-04 follows Task03's normal member closeout.

| Reader | Recommended path |
| --- | --- |
| Owner reviewing the proposal | [Review guide](REVIEW-GUIDE.md), [decision register](decisions.md), [UI overview](ui/README.md), [R5 prototype](design/prototype/README.md), [wireframes](ui/wireframes.md), [roadmap](roadmap.md) |
| Implementing agent | [Execution protocol](execution-protocol.md), [requirements](requirements.md), [architecture](architecture.md), [contract index](contracts/README.md), [UI handoff](design/prototype/HANDOFF.md), current Epic and Task |
| Reviewer or release owner | [Traceability](testing/traceability.md), [acceptance catalog](testing/acceptance-catalog.md), [test strategy](testing/test-strategy.md), [release checklist](operations/release-checklist.md), [release walkthrough](testing/release-owner-walkthrough.md), [known limitations](operations/known-limitations.md) |
| Operator | [Operator guide](user/operator-guide.md), [deployment](operations/deployment.md), [configuration](contracts/configuration.md), [backup and recovery](operations/backup-recovery.md), [known limitations](operations/known-limitations.md) |

## What is authoritative

1. The owner's explicit decisions, including D-10's additional private renderer ports and the directory-result direction: prioritize a personal developer's speed; accept their chosen AI-authored directory and normal JavaScript; avoid artificial input/output quotas, compulsory packaging work and repeated authentication/approval. Go, Wails v3, Markdown specs, desktop **and** private remote access, a preferred 9000-series port, configurable policies, a Haeryong-owned skill and version-specific review remain established.
2. Revision 4 requirements and invariants, preserved in [the unchanged source](sources/haeryong-concept-proposal-v4.md), with the explicit [personal-tool amendment](changes/2026-10-10-personal-tool-revision.md) and [directory-result amendment](changes/2026-10-10-directory-results-revision.md) taking precedence where older assumptions conflict.
3. Concrete implementation proposals in this bundle. They become the execution baseline when accepted. They must not be misrepresented as independently approved owner choices.
4. A passing implementation gate is evidence recorded during development, not a checked box in this specification.

The [decision register](decisions.md) distinguishes inherited direction, proposed choices, and evidence gates. The [source map](source-map.md) separates source-derived scope from new elaboration. External facts are confined to [references](references.md) and attributed notes; they do not replace the owner's specification.

### EPIC-001 execution source of truth

The owner explicitly waived creation of a separate execution dossier for EPIC-001 on 2026-10-13. The composite source of truth is the canonical set linked here: [roadmap](roadmap.md), [EPIC-001 and its ordered Tasks](epics/EPIC-001.md), [execution protocol](execution-protocol.md), decisions/requirements, architecture/data model/ADRs, contracts/schema registry, UI specifications/R5 handoff, testing/knowledge-quality, operations, references and source map. Each keeps its existing requirement ownership. The waiver omits only the separate dossier; it waives no product gate, source binding, account/device proof or D-10 exposure boundary. Final Epic acceptance remains an owner decision after all required work and gates pass.

### Execution dossiers

[TODO and execution dossiers](todo/README.md) holds future Epic-sized candidates and temporary execution dossiers for adopted Epics. A dossier links canonical owners without owning identity, order, dependency, status or product requirements. EPIC-007's durable integration map and outcomes are promoted to its [Canonical Outcomes](epics/EPIC-007.md#canonical-outcomes). Its temporary dossier is retired only by the recorded overall acceptance and conditional closeout grant.

## Delivery shape

- **15 sequential Epics, 86 task specifications.** Complete the current Epic's exit gate before starting the next one. Task count follows required outcomes, with no fixed six-task rule. EPIC-001 includes a cheap reader-task checkpoint and a real-project usefulness spike before contract freeze, followed by actual-use checkpoints as features arrive.
- **Stage A:** EPIC-001 through EPIC-007, connected reader including authenticated remote web access.
- **Stage B:** EPIC-008, manual AI maintenance.
- **Authoring extension before Stage C:** [EPIC-011](epics/EPIC-011.md), purpose-aware metadata/discovery, stable profile-local authoring and same-document revision. It reuses accepted EPIC-008 mechanisms. Task01 metadata and the Task02 local runtime are described in their current records; Task03's bounded purpose-discovery/UI delivery, settled local corrections and affected evidence are recorded in the [Task03 record](testing/purpose-discovery.md); Task04's owned-guidance and Task05's assembled actual-host deliveries are complete under delegated member acceptance. Their records retain independent judgments and original qualifications. The [assembled authoring gate](testing/epic-011-authoring-gate.md) and [Canonical Outcomes](epics/EPIC-011.md#canonical-outcomes) record the completed internal audit, actual Master overall acceptance and approved dossier retirement.
- **Stage C:** EPIC-009, periodic maintenance and explicitly enabled retention execution.
- **Release gate:** EPIC-010, integrated verification and distribution.
- **Companion stack-diagram authoring extension (`v0.1.1`, Completed):** [EPIC-013](epics/EPIC-013.md#canonical-outcomes), upgrading `use-haeryong` to v1.3.0 with `caru-ini/stack-diagram` authoring guidance and adding `companion_skills` metadata in `compatibility.json` for Aquarium `dev-setup-global` adoption while keeping Haeryong Node-free, AI off by default, and `~/.agents/skills/` untouched. The [assembled gate record](testing/epic-013-companion-skill-gate.md) and [Canonical Outcomes](epics/EPIC-013.md#canonical-outcomes) record the completed internal validation, actual Master overall acceptance, and approved sole-consumer dossier retirement.
- **Gul cockpit extension (`EPIC-014` completed; `EPIC-015` in progress):** [EPIC-014](epics/EPIC-014.md#canonical-outcomes), the completed additive service profile that lets Gul act as the owner's cockpit over an owner-only socket and parent the isolated renderer, and [EPIC-015](epics/EPIC-015.md), the breaking retirement of the trusted web UI, Browser Connect pairing, `EPIC-017` Tailscale switch, and the Companion once Gul reaches parity. The [execution dossier](todo/TODO-EPIC-014-gul-cockpit.md) stays retained for `EPIC-015`. [TASK-015-05](tasks/EPIC-015/TASK-015-05.md) completed real-Gul verification against rebuilt Gul E32-T3 (`5624be70`; see [cockpit-real-gul-gate.md](testing/cockpit-real-gul-gate.md)), and [TASK-015-01](tasks/EPIC-015/TASK-015-01.md) completed the `R2-04` parity-for-retirement record ([gul-parity-record.md](testing/gul-parity-record.md)), exhaustive verification migration inventory, UI-free moved checks, and restated common test contract ([verification-migration.md](testing/verification-migration.md)). No Haeryong surface has been removed yet: the current trusted web UI, pairing, `EPIC-017` Tailscale switch, and frozen Companion remain available until `TASK-015-02` and `TASK-015-03` deliver.
- **Wiki-manager extension (Completed):** [EPIC-012](epics/EPIC-012.md#canonical-outcomes), provider-neutral manager sessions on Codex, Claude and Agy through a Haeryong-owned Dolgorae instance, with owner personas, scoped notes, a closed 15-tool MCP server (`list_proposals` included), and proposals under the existing maintenance policy (schema revisions `32`–`35`, `223` operation-manifest routes). The [assembled gate record](testing/epic-012-wiki-manager-gate.md) and [Canonical Outcomes](epics/EPIC-012.md#canonical-outcomes) record Master overall acceptance (`2026-12-25`) and approved sole-consumer dossier retirement while leaving AI off by default.

G-VIEW and G-AI each close against the complete checklist of their owning TASK-001-04 and TASK-001-05; later production behaviors are not extra early prerequisites. D-10 selects the additional tailnet-only port experiment, not a passed renderer or permission for public exposure. No network setting is changed by this bundle.

Stage A requires the connected desktop and private remote reader, real source-grounded AI integration, and the shared quality corpus. A deterministic fixture or fake provider does not satisfy the real provider integration gate. Durable local work and retry/event foundations belong to EPIC-002, before lifecycle/backup consumers; later Epics extend them.


## Navigation

| Area | Documents |
| --- | --- |
| Product | [Requirements](requirements.md), [glossary](glossary.md), [decisions](decisions.md) |
| Design | [Architecture](architecture.md), [data model](data-model.md), [ADRs](adr/README.md) |
| Interfaces | [Schema registry](contracts/schema-registry.md), [Package](contracts/package.md), [Import workflow](contracts/import-workflow.md), [HTTP API](contracts/http-api.md), [authentication](contracts/authentication.md), [viewer protocol](contracts/viewer-protocol.md), [CLI](contracts/cli.md), [jobs/events](contracts/jobs-events.md), [AI adapter](contracts/ai-adapter.md), [source access](contracts/source-access.md), [configuration](contracts/configuration.md) |
| UI | [Design index](design/README.md), [R5 prototype](design/prototype/README.md), [implementation handoff](design/prototype/HANDOFF.md), [Information architecture](ui/information-architecture.md), [screen specifications](ui/screens.md), [wireframes](ui/wireframes.md), [flows](ui/flows.md), [design system](ui/design-system.md) |
| Work | [Roadmap](roadmap.md), [Epic index](epics/README.md), [task index](tasks/README.md), [execution protocol](execution-protocol.md), [deferred feedback](deferred-feedback/README.md), [TODO and execution dossiers](todo/README.md) |
| Quality | [Knowledge quality](testing/knowledge-quality.md), [acceptance](testing/acceptance-catalog.md), [fixtures](testing/fixtures.md), [traceability](testing/traceability.md), [strategy](testing/test-strategy.md), [stack experiment](testing/stack-spike.md), [auth/ingress experiment](testing/auth-ingress-spike.md), [provider/source experiment](testing/provider-source-spike.md), [understanding experiment](testing/knowledge-value-spike.md), [bundle validation](testing/bundle-validation.md) |
| Operations | [Security](operations/security.md), [deployment](operations/deployment.md), [recovery](operations/backup-recovery.md), [observability](operations/observability.md), [release](operations/release-checklist.md) |

Mermaid diagrams and layout tables are editable Markdown source, not generated application screenshots. Canonical Epic/Task frontmatter owns current planning states; [G-STACK](testing/stack-spike.md) records `pass` for the declared ARM64 combination; [G-AUTH](testing/auth-ingress-spike.md) records `pass` for the bounded one-owner/private-HTTPS experiment; [G-VIEW](testing/viewer-spike.md) records `pass`; [G-AI](testing/provider-source-spike.md) records bounded `pass`; [G-VALUE](testing/knowledge-value-spike.md) records bounded `pass`; [G-CONTRACT](testing/contract-freeze.md) records bounded `pass`. Historical documentation integrity checks for specification 1.6.2 are recorded in the [bundle validation report](testing/bundle-validation.md). The separate 2026-10-12 [R5 interactive concept](design/prototype/README.md) and [UI handoff](design/prototype/HANDOFF.md) provide UI baseline inputs with dated prototype review evidence. TASK-001-01 resolves initial layout choices; the complete R5 visual design remains unapproved.

## Current owner revision

[The Grok reconciliation](changes/2026-10-11-grok-reconciliation.md) records the D-10 approval, the 1.6.1 corrections and the [1.6.2 implementation handoff](changes/2026-10-11-grok-reconciliation.md#2026-10-12-implementation-handoff-162). The 2026-10-13 execution baseline records initial frontend/layout selections, subscription and deployment limits, the preliminary `not_available` reader comparison and handler metadata mapping. [EPIC-001 closeout](epics/EPIC-001.md#prepared-closeout-record) records completed internal validation and the conditional acceptance boundary; canonical Task frontmatter owns its sequential delivery state, and [G-STACK](testing/stack-spike.md) records `pass` for the tested combination; [G-AUTH](testing/auth-ingress-spike.md) records `pass` for the bounded auth experiment; [G-VIEW](testing/viewer-spike.md) records `pass`; [G-AI](testing/provider-source-spike.md) records bounded `pass`; [G-VALUE](testing/knowledge-value-spike.md) records bounded `pass`; [G-CONTRACT](testing/contract-freeze.md) records bounded `pass`. The earlier 1.6.2 handoff clarified future-consumer operation IDs, unified viewer-gate summaries and recorded absent historical review files without changing product scope or task order. [The additional Opus reconciliation](changes/2026-10-11-opus-follow-up.md) records the preceding 1.5.0 corrections. [The earlier Opus reconciliation](changes/2026-10-11-opus-review-reconciliation.md) records the 1.4.0 baseline. [The directory-result revision](changes/2026-10-10-directory-results-revision.md) establishes the product direction: import and export a complete result directory without artificial size/count restrictions, navigate multiple HTML pages, preserve page-specific links/notes, and transfer/load large content progressively. [The personal-tool revision](changes/2026-10-10-personal-tool-revision.md) establishes normal JavaScript, remembered owner sessions and focused host separation. The [earlier review revision](changes/2026-10-10-review-revision.md) records retained data/contract corrections and superseded proposals. The original concept and external reviews remain historical inputs. The bundle version does not change or claim compatibility for any implemented runtime schema.

## Integrity inventory

[MANIFEST.md](MANIFEST.md) lists all other Markdown files and the two Python documentation-check utilities with byte sizes and SHA-256 values. Run `python3 -B docs/testing/validate_docs.py` from the checkout; use `--root PATH` for another checkout. The validator requires Python 3 and PyYAML and writes no project files. `python3 -B docs/testing/test_validate_docs.py` exercises status admission and assertion ownership in disposable copies; it needs Git and cleans up its own fixtures. Its default scratch parent is the system temporary directory; `HAERYONG_DOCS_TEST_TMP_ROOT` optionally selects an existing operator-chosen parent. Agents set that variable to their verified task temporary directory under the applicable host guidance. These checks do not validate product behavior. [The historical validation report](testing/bundle-validation.md) distinguishes its snapshot from current execution.

## Provider transport implementation

TASK-006-03 adds the verified Codex 0.164.0 personal host-local stdio adapter,
revision 17 attempt audit and owner provider status in HTTP/CLI/Settings/native.
The [implementation record](testing/provider-adapter.md) documents the actual
historical and pre-correction E01 source fixtures, controlled auth/quota/interruption/cleanup cases and
browser/native interaction and completed common/final-assessment results. Final
independent assessment and delegated member acceptance establish this bounded
Task03 delivery; the normal completion commit and native finalization follow
under the same authority. Logical source/provider choices and normal reading/Review remain independent of AI
availability. Public generation, saved Q&A and assembled interruption/corpus
qualification retain TASK-006-04/05/06 ownership.


[Provider correction evidence](testing/provider-corrections.md) records R1's
corrected settlement, full-history and provenance boundaries, a separately
executed 1,454-byte real source fixture and shared Chrome/Wails feature checks.
Its later Stop-only error-retention delta has separate offline proof and does
not claim whole-core byte identity with those executions. The failed first
common round, completed prior-candidate common2/R2, Work4 recovery/ACK/refusal/
cleanup/General-navigation corrections and later local6 producer-fact/late-setup
proof remain explicit. R3 and R4 completed; R4 predates the local corrections.
The same-code full common4 passed 1,461 checks across 15 stages, including all
197 exact feature cases once. Subsequent factual documentation overlays change
no Go/UI/assets/tests and have separate docs-integrity/diff proof. The final
independent assessment passed all 24 current criteria and four native Goal
criteria, with no mandatory unmet/unverified row; the bounded Task Goal is
achieved. Final independent assessment and delegated member acceptance establish
this bounded Task03 delivery. The normal completion commit and native
finalization follow under the same authority; this record claims no commit or
Master overall Epic acceptance. Later Tasks remain separate. Historical
real success remains qualified by exact changed-path applicability, not
current-byte identity.

## Generation implementation

TASK-006-04 adds schema revision 18 typed generation intent, complete saved-tree
application, draft/history consumers, remembered owner-derived workflow grants,
`haeryong generate` and `drafts` commands, and shared Library controls. The one
[owned skill](../skills/use-haeryong/SKILL.md) is version 1.0.0.
[The workflow record](testing/generation-workflow.md) owns the executed evidence,
historical failures and source applicability. Actual managed/standalone use and
all four real explanations retain their scoped corpus and Reader assessments;
the fourth result's bounded assessment met all nine original criteria.

The first two independent technical rounds requested six and four corrections;
the completed third round requested three. The workflow record separates their
focused checks, Node 453 and controlled Browser 11 evidence from earlier common
and native results. A subsequent test-only relocation corrected the common
prepare layer boundary without changing test bodies or product inputs. The
affected current native cohort passed seven bounded observations with natural
owned cleanup. The replacement canonical common passed on the corrected source.
The factual documentation overlay has separate documentation and whitespace
checks. Independent final assessment passed the bounded Task04 outcome and
judged its original Goal achieved. The bounded delivery is complete; delegated
member acceptance, the normal completion commit and native finalization follow.
C01's matched-request procedure is unverified with TASK-006-06, and the existing
Task03 transport qualifications remain. TASK-006-05/06 retain saved Q&A and the
assembled Epic gate. This record claims no Master overall Epic acceptance or
physical-device proof.

## Saved questions delivery

TASK-006-05 adds typed read-only provider input and durable final/partial/error
question history at schema revision 19. Shared Ask freezes the exact location,
full context, provider and source selection before explicit Submit. Saved reads
use current owner authority and do not execute AI. HTTP, CLI and closed native
ports share the original receipt/recovery and lifetime guards. The
[saved-question record](testing/saved-questions.md) records offline and rendered
proof with its controlled zero-model/focus-timing qualifications, the strict
output-contract correction, the original three real-provider cases and one
additive actual source-absence case with bounded semantic passage. Complete saved
reads and zero-repeat evidence retain their executed scope. The pre-review
whole-candidate headless common passed, including all 309 mandatory members
exactly once. The first technical review identified four correction groups.
Their current source adds optional runtime regions, exact retained citation
inspection, durable failed-receipt refusal recovery and honest history states.
The same-key admission race was reproduced before its corrected regression
passed. Affected checks and canonical frontend verification passed. Replacement
common passed 1,333 Go and 247 Python cases and all 316 mandatory Go tuples exactly
once. Current controlled native proof covers strict trusted Submit and complete
partial-answer/context/source reads. Bounded browser evidence covers history,
terminal refusal recovery, final-answer and retained-source reads, authority-loss
late-response clearing and actual invalid-output error UI. The later acquisition
passed with its expected selected accounting/shutdown error; no pristine service
exit or result of three positive answers is inferred. One positive UI Submit corresponded to two
same-key backend 202 deliveries without duplicate Execute. Earlier failed cohorts
retain their outcomes. The second technical assessment completed with four fresh
roles and no unresolved valid findings. The proper final independent assessment
passed all 29 due obligations and judged the bounded original Goal achieved; the
native Goal is recorded achieved. The bounded Task05 delivery is complete.
Delegated member acceptance, the normal completion commit and native finalization
follow under existing authority; none is recorded as performed here. Q3's useful
abstention stays a partial answer. At that Task05 cutoff, Task04's whole-version
Generation seam remained OPEN before Task06; assembled Epic, C01, live/device and
Master overall acceptance obligations retain their owners.

## Whole-version Generation correction

The subsequent Task04-owned correction supplies the complete immutable directory
for a selected whole-version Generation reference, preserving exact manifest and
payload identities, current guards, failure cleanup and source-observation limits.
[The generation record](testing/generation-workflow.md#whole-version-reference-correction)
owns the correction evidence and its source applicability.
Actual regression checks and the complete common gate passed. The independent
final assessment supports this bounded correction and its original Goal.
The earlier Task04 and Task05 results and review budgets retain their original
scope. Exact delegated correction acceptance, the separate correction commit and
native handoff follow under existing authority; this record does not assert them as
already performed.
Task06, assembled Epic, C01, live/device and Master overall acceptance remain
separate obligations.

## AI workflow verification

TASK-006-06 adds real-DB offline Generation/Question workflow composition.
[Its record](testing/ai-workflows.md) separates retained real provider attempts,
scoped publication and source/Trash/restore observations, the later matched
pre-call search pair, and actual shared-browser Reader/saved-Q&A/page-fault
observations. The R35 Notes correction has canonical frontend, embedded-assets,
build and zero-model disconnect/reconnect proof. The complete common on the corrected product also passed 1,351 Go and 249
Python cases, including all 334 required tuples once. Earlier common successes
and failures retain their source qualifications. Current applicability and the
affected documentation checks are separate from that common. One fresh four-role
Codex review and the original-criterion independent final assessment passed the
bounded Task06 delivery, accepted under the delegated member envelope. Its
normal completion commit/native finalization follows. Whole-Epic internal
validation and Master overall acceptance remain separate.

## EPIC-006 assembled delivery

The earlier Task and correction checkpoints above retain their historical
status and evidence scope. All six members are now complete. The
[production AI exit gate](testing/epic-006-ai-gate.md) indexes the assembled delivery, accepted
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
[2026-11-05 owner direction](decisions.md#owner-amendment-2026-11-05-web-only-epic-007-execution)
selects actual Tailscale web verification for this run and excludes physical
mobile verification. Original second-device and Stage A assertions retain their
unverified scope; implementation is not blocked by the excluded device proof.
Maintenance, schedules and release retain their later Epic owners.

## Controlled private ingress delivery (TASK-007-01)

[Private ingress evidence](testing/private-ingress.md) owns the current one-daemon
HTTPS browser construction, exposure preview, endpoint doctor, sticky external
origin ownership, exact management/content boundary and executed web scope.
[Deployment](operations/deployment.md#current-controlled-private-browser-setup-task-007-01)
provides setup and owned-route removal guidance. Same-host Tailscale web evidence
is separate from physical-device, native UI and Stage A qualification. The
ordered remaining EPIC-007 members retain their own criteria and gates.

## Browser pairing and session management UX (TASK-007-02)

[Private device session evidence](testing/private-device-sessions.md) owns the
`/settings/sessions` and `/connect` pairing queue, exact code/origin/ETag
approve/reject, device inventory, `security`-scope configuration plan/commit,
passive-activity isolation (`AuthenticatePassive`), memory-only reload vs narrow
delivery cookie lifecycle, and post-commit `401` (`SESSION_EXPIRED` /
`SESSION_REVOKED`) `UNKNOWN` receipt reconciliation. Same-host Tailscale web
verification remains separate from physical second-device/mobile and Stage A
qualification.

## Responsive private-web workflows (TASK-007-03)

The bounded Reader/control changes and independent private-web checks are
recorded in [responsive workflow evidence](testing/mobile-reader-workflows.md). Files/Context
remain native dialogs; compact phone sticky actions, safe-area/control typography,
always-mounted Ask progress and reconnect-safe Provider presentation are current.
Actual import/download/context/Notes/Review and controlled Ask presentation retain
their stated scope. One separately approved real application Ask saved a useful
partial answer through the designated Aside account, with one attempt and exact
retained-source reads; its input/cleanup qualifications remain in the record.
Independent result composition and delegated member acceptance are complete;
the normal completion commit/native handoff precedes Task04. Physical mobile, Wails GUI and whole Stage A remain
unqualified under the current web-only owner direction.

## Multi-device reconciliation and conflict UI (TASK-007-04)

[Multi-device reconciliation evidence](testing/multi-device-reconciliation.md)
owns the bounded TASK-007-04 delivery: `Haeryong-Passive-Read: 1` and
native `passive: true` background activity isolation on touching `GET`/`HEAD`
routes, blank-line-framed SSE/native `Last-Event-ID` cursor continuity and
no-cursor native bootstrap, the single-flight `resync.required` barrier with
`readGeneration` fencing, receipt-first recovery (`GET /api/v1/operations/{id}`
followed by a fresh resource `GET` and queued-edit conflict preservation),
independent `reader-preference`/`reading-position`/`page-position` validators,
and local-vs-server conflict comparison UI across Review, Revisit, Notes and
personal reader state. Focused Go persistence, desktop `readerfacade` +
`cmd/companion`, focused Python E2E and frontend default verification passed;
Selected actual Tailscale private HTTPS stages passed, including personal
conflicts, receipt/job recovery, actual trimmed-cursor/passive-idle behavior and
the affected Provider direct-entry and Reader page-recovery paths. Original and
affected review negatives remain preserved. The corrected frozen product passed
its complete common (1,378 unique Go It specs, six suite setup/cleanup entries,
253 Python tests; all 15 native command statuses zero). Original-role current
confirmations and exact delegated member acceptance are complete. The factual
closeout and AST-identical EOF formatting carry separate affected verification;
normal commit/native finalization precede TASK-007-05. Physical/global Stage A
and Master overall acceptance remain separate.

## Headless source and provider boundaries (TASK-007-05)

[Headless source evidence](testing/headless-source-boundaries.md) records the normal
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

The [selected gate record](testing/stage-a-gate.md) records actual same-host Tailscale Reader,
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
complete. The [assembled gate record](testing/stage-a-gate.md) retains independent
whole-Epic conclusions, the current affected-check composition and actual Master
overall acceptance of this selected-web closeout. Original physical Stage A,
second-device/mobile, Wails GUI and sleep/wake remain unverified under the owner
web-only direction. The failed common and earlier failed observations retain
their original results. Canonical Outcomes own the promoted integration and
assertion map; the sole-consumer dossier is retired by that exact acceptance.
No maintenance/schedule/release or untested-platform qualification is claimed.

## Manual maintenance execution context

[EPIC-008 Canonical Outcomes](epics/EPIC-008.md#canonical-outcomes) retain the promoted manual-maintenance integration map after approved last-consumer dossier retirement. Original Task assertions, roadmap identity and canonical contracts retain their authority.

The [assembled manual-maintenance gate](testing/epic-008-maintenance-gate.md)
indexes all six completed members, actual technical/substantive closeout
assessments and Master overall acceptance of the exact qualified delivery.
EPIC-008 is complete. Original failures, source/quality/device qualifications and
private evidence retention remain intact; no general accuracy, physical-device,
public release or installation claim follows.


## Scan inventory and deterministic structure checks (TASK-008-01)

[TASK-008-01](tasks/EPIC-008/TASK-008-01.md) adds schema revision 20 scan
admission (`scan_runs`, `scan_captured_versions`, `job_items`, `findings`),
narrowed project numeric policy budgets, pre-dispatch source target resolution,
incremental 64-unit `job_items` enumeration (`document`, `version`, `page`,
`region`, `entry`, `source`, `index`), deterministic structure and
reference-index inspection across `file`/`directory`/`symlink` entries without
LLM calls, owned `derived_index` (`references`) repair child fencing, and closed
coverage/finding projections across HTTP (`POST /api/v1/scans`,
`GET/HEAD /api/v1/jobs/{id}/findings`), CLI (`haeryong scan`,
`haeryong findings list`), and shared browser/native/desktop clients
(`scanStart`, `jobFindingsList`) behind `features.scans`.
[Scan inventory and deterministic structure evidence](testing/scan-inventory.md)
records the executed unit, persistence, HTTP, public E2E (including normal
symlink/directory/binary import and 40-page/83-unit mid-scan `SIGKILL` and
restart recovery), populated schema 19 -> 20 migration, contract (`59/59`), and
`go vet` proof alongside retained earlier failures and qualification limits.
The corrected selected common passed 1,390 Go and 256 Python cases on the frozen
implementation/test candidate. The record preserves the initial failed common
and separately settled Coordinator bytecode guard qualification. Independent
Task/result and Epic-contribution assessments, current composition and CO
substantive review support delegated bounded member acceptance. The final
factual/lifecycle record overlay has separate affected documentation checks; the
normal commit and native finalization follow. `TASK-008-02` through `TASK-008-06`
retain semantic discovery, freshness assessment, overlays, approval/undo, and the
manual maintenance exit gate. Overall Epic acceptance remains with Master.

## Bounded relationship and topic discovery (TASK-008-02)

Schema revision 21 adds retained maintenance intents, bounded candidate retrieval,
accounted provider children and guarded relationship/topic/content-gap proposals.
The [quality record](testing/knowledge-quality.md) and
[scan record](testing/scan-inventory.md) retain actual evidence and limits.
The five affected focused scopes and the original-profile independent quality
component passed on the corrected product. The final cohort saved all 25
attempts and produced 290 independently inspected proposals; source-input,
cleanup, borderline-analogy and historical failure qualifications remain explicit.
The subsequent full common failed on two stale contract hash records and one
incorrect CLI test expectation; integration, persistence and all 95 E2E cases
passed. A bounded metadata/test correction passed current prepare and the CLI
race case without changing product code. The failed aggregate remains failed;
independent final original-Goal/scoped contribution judgments and explicit
settlement of all 21 original findings support the current composition and CO
product review. The bounded Task02 Goal is achieved and the exact member is
accepted under Master delegation. This factual/lifecycle overlay has separate
affected documentation checks; the normal commit and native finalization follow.
Tasks03–06 and overall Epic acceptance retain their ordered owners.

## Scoped freshness production (TASK-008-03)

The [freshness record](testing/region-freshness.md) records exact-target per-unit
assessment/history, full fixed coverage, independent Library/Evidence freshness
and original quality/presentation qualifications. The full common remains failed
on one stale E2E null expectation; identical product-input passes compose with
the corrected whole testcase and affected documentation checks. Current
independent judgments and criterion composition support the bounded delivery and
CO's exact delegated member acceptance. The normal completion commit and native
finalization precede Task04; Tasks04–06 and overall Epic acceptance retain their
ordered owners. No fresh aggregate pass or physical-device proof is claimed.


[Task04 management overlay evidence](testing/management-overlays.md) records the
current schema23/repository, guarded category application, closed management reads,
shared finding/enrichment consumers, focused proof and four completed selected
saved-record browser/native components with their controlled/partial and cleanup
qualifications. Four first source/result views produced the Result-C01 correction
batch: nonempty authored preservation execution, nondisclosing unavailable links
and canonical/legacy topic basis. Its bounded controlled browser/native correction
evidence and four delta source views are complete, with the browser aggregate
failure, late Close 404 and unknown pre-browser canonical baseline preserved.
The full canonical run retained 1,692 passes and one RF06 failure; an exact
test-only correction then passed the whole RF06 race/persistence container.
Current coverage is composed under Coordinator policy, never a relabelled
aggregate pass. Delegated Coordinator member acceptance establishes this
bounded Task04 delivery with those qualifications intact. Its normal completion
commit and native finalization follow; Task05 is not started by this record.
Task05/06 and overall Epic/Stage B acceptance retain their ordered owners.

TASK-008-05 implements guarded owner finding decisions, Topic PUT, all-linked
Undo memory and exact owner-only finding-bound reassessment at schema24.
[Finding decision evidence](testing/finding-decisions.md) records the corrected
source, passing current common with 1,464 mandatory Go tuples exactly once and
259 Python cases, and the separate affected documentation check. Controlled
browser/native, GET-only poststate, original negative and cleanup qualifications
remain distinct; the raw native aggregate remains failed. Final independent
criterion composition and Coordinator delegated member acceptance establish this
bounded Task05 delivery. No commit or native finalization is recorded here.
Task06 drafts/full report/assembled exit and overall Epic/Stage B acceptance
retain their ordered owners.

The TASK-008-06 implementation candidate is described in
[Maintenance generation](testing/maintenance-generation.md): selected-finding
draft lineage/Retry, automatic scan children, isolated candidate preview and
complete run reports. The record distinguishes the original FAILED common,
current affected-check composition, finite scheduler assessments, separately
released production/preview observations and actual native chooser/Replace.
Controlled partial browser reads, explicit publication, normal successor cleanup
and final independent criterion judgment retain their separate scope. This entry records no member,
Epic or whole Stage B acceptance.

## Profile-local authoring (TASK-011-02)

[The local authoring contract](contracts/local-authoring.md) describes stable direct payload roots, exact work/document/receipt selection, released cooperating leases, guarded snapshots/materialization and the trusted-local-launcher-only path exception. [Its evidence record](testing/local-authoring.md) separates actual offline DB/filesystem/public CLI and protected-restore checks from later interactive host, owned-skill and whole-Epic qualification. Saving a candidate executes no provider and never publishes.

## Purpose-aware owned guidance (TASK-011-04)

[The guidance record](testing/purpose-guidance.md) describes the single v1.1.0
owned skill, exact local new-document/revision contract and planning/execution
support matrix. The actual old-admitted guidance/native-copy and zero-repeat
saved-result regression uses real storage and an offline protocol peer.
Actual current Aquarium, separate standalone and bounded managed acquisitions,
including original failures and source/input/cleanup limits, are recorded
separately. Semantic assessment and member/Epic acceptance remain separate
checkpoints; this entry does not establish them.

## Assembled purpose-aware authoring (TASK-011-05)

[Workflow composition](testing/purpose-authoring-workflows.md) records real-store/
public regressions, actual same-document Plan/Report successors with pre-existing
personal records, and bounded shared Chrome/native Reader observations. It retains
failed campaigns, normal test-pool preparation and source/runtime qualifications.
The independent work assessment met the original five Reader questions and
P3/R2 additions at their bounded scope while retaining its overall FAIL/REWORK.
The first common failed on a Task03-owned closed machine-contract fixture
mismatch before the remaining Review assertions; no product Review defect was
established. That separate correction is complete. The replacement common
passed 1,609 Go It tuples exactly once and 371 unique Python cases, including
the full original scan testcase and Task05 public composition, without failure,
error or skip. Suite hooks, nested fixture statuses and the 26 Gaori extractor
warning-name matches retain their separate scopes. This factual documentation
overlay has its own affected checks. The current work/evidence assessments,
one clean selected technical operation and proper final independent assessment
support the original bounded Task05 Goal with zero mandatory current unmet or
unverified criteria. The Coordinator accepts the exact bounded member under the
continuing Epic delegation. Its normal completion commit/native handoff follow;
whole-Epic audit and actual Master overall acceptance remain unperformed.

## Document purpose metadata (TASK-011-01)

[The metadata record](testing/document-purpose.md) describes schema26 admission-time purpose and project-name snapshots, current optional HTTP/CLI/native DTOs, legacy compatibility and execution limits. Stable local authoring, purpose discovery/UI, the skill extension and actual host composition retain TASK-011-02 through TASK-011-05 ownership.


## EPIC-011 assembled authoring delivery

All five members have verified completion commits and native handoffs. The
[assembled gate](testing/epic-011-authoring-gate.md) records the proper independent
original-Goal assessment, current source-qualified check/review composition and
actual Master overall acceptance of this exact closeout. The
[Canonical Outcomes](epics/EPIC-011.md#canonical-outcomes) preserve the retired
temporary dossier's integration map and downstream recovery/cleanup exclusions.
Earlier member paragraphs retain their historical checkpoint timing and limits.
EPIC-009 follows normal completion/handoff and its own entry gate; scheduling,
retention, release, installation and physical-device expansion remain separately
owned.

## Scheduled configuration and policy controls (TASK-009-01 candidate)

[Scheduled configuration evidence](testing/scheduled-configuration.md) records the
`TASK-009-01` implementation candidate at schema revision 26: mode-clearing
schedule merge, explicit `projects.<id>.maintenance.schedule: null` reset-to-inherit
(`EEP-T01-01`), registered project validation at `Plan` and `Commit`, structured
schedule/policy/retention plan impact previews with honest
`scheduler: {available: false, reason: "feature_not_ready"}` status, the
`retainBackups` `auto_purge_enabled` guard, shared `/settings/maintenance` and
`/settings/retention` UI across browser and native Wails, and CLI YAML/JSON
round-trip persistence across restart. The candidate is `in_review` pending the
full common gate and independent review; `TASK-009-02` through `TASK-009-06`
retain scheduler, budget, mid-run restriction, retention execution and Stage C
gate ownership.

The preceding paragraph retains its historical candidate checkpoint.
[TASK-009-01](tasks/EPIC-009/TASK-009-01.md) is now accepted (`status: "done"`)
and committed at `f4235b6725c8c09c52286dd05b37dc57d3bfcd3a` (schema revision 27)
after passing its corrected canonical `make test` common gate (`1,613/1,613` Go
`It` specs and `372/372` Python testcases) and four-role independent confirmation
under Coordinator delegated member acceptance.

## Durable schedules and missed-run coalescing (TASK-009-02)

[TASK-009-02](tasks/EPIC-009/TASK-009-02.md) is accepted (`status: "done"`) under
Coordinator delegated member authority at SQLite schema revision 28 on base
`f4235b6725c8c09c52286dd05b37dc57d3bfcd3a` (accepted `T02-RESULT-C04` technical
baseline `sha256:46f53b51cf2467f43a34d5cbd346e7b32b75be22e565bf78ed05aa70fa712292`
and common-gate-verified `T02-RESULT-C03` candidate
`sha256:7820c218ec50ec1370ede1feca50a031611b63121c92b8a50d6023d2e00c2aaf`,
updating `T02-RESULT-C02` `sha256:303006fd6faa3f48829cd0f79bc6edcb63f1652bc3ffd024a4c5f321b2873012`,
`T02-RESULT-C01` `sha256:55a85e0a914f78c0b63aa8db1b616d238648881f2327e9cf68dd0f92c81bf50e`,
and earlier `sha256:0d1ab98ed7323912ea9eeb6a44532fe4a26b82c9cf8cf336fa5e983b47a9861a`
/ Native Wails Resume 3 snapshot `sha256:e745f522c3aabc89966c259ce3032fca896097165a28f877db03c0da1f04d65e`).
[Scheduled configuration evidence](testing/scheduled-configuration.md#task-009-02-durable-schedules-and-missed-run-coalescing)
records `maintenance_schedules` and `schedule_occurrences` persistence, shared
5-field cron (`domain.ParseCronFields` / `scan.ParseCronExpression`) + IANA
timezone evaluation (spring-forward skip, fall-back earliest-UTC single
execution via `resolveLocalMinuteEarliestUTC`, leap-year rollover, and
`TASK-009-01` `5/15`, `*/61`, overflow-safe step compatibility), interval basis
advancement, future-only `next_due_at` recomputation, startup `service_stopped`
and runtime `unobserved_poll_gap` / `scheduler_delayed` `coalesce_one`
coalescing, same-revision `SpecHash` active-roster reconciliation
(`EE-T02-C01-R01`), same-occurrence `pendingGap` retry preservation and
post-commit pruning, transactional non-job outcome race guards, active/paused
scope deduplication (`target_job_state`), and shared status/report surfaces
(including non-job `recent_coalesced` outcome rendering `EE-T02-R02`) across
HTTP, CLI, browser, public E2E and native Wails. The replacement canonical
`make test KEEP_GOING=1` common gate passed on the frozen `T02-RESULT-C03`
source (`15/15` native commands exit `0` in `8,240,822` ms; `1,619` selected Go
`It` cases and `6` separate suite hooks; `373` Python cases including `T00902`
E2E in `193.7s`; `0` aggregate failures and `0` skips for required cases;
complete identical post-run source and empty Git index independently verified,
distinct from the subsequent factual-only documentation overlay), while the two
earlier killed (`exit 143`) `make test` common runs and all historical
test/driver/review negatives (including the unreproduced/unexplained initial
native banner failure and the unknown Native Resume 2 non-`triggered` outcome)
remain preserved. Four-role independent confirmation, the `6/6` original Task
Goal `achieved` assessment and Coordinator product review establish the bounded
`TASK-009-02` delivery; the normal completion commit and native finalization
precede `TASK-009-03`, and `TASK-009-03` through `TASK-009-06` and overall
`EPIC-009` Stage C acceptance remain future work.

## Per-run AI budgets and uncertain-outcome accounting (TASK-009-03)

[TASK-009-03](tasks/EPIC-009/TASK-009-03.md) is accepted (`status: "done"`) under
Coordinator delegated member authority on base
`e46dd6ae4a4df70e2bd5e2a568a5509a6b9eb42c` at SQLite schema revision 28 (zero
DDL migration; accepted `C08` `sha256:02029cbf…` over common-gate-verified `C07`
`sha256:9304b301…`, with `C08` documentation integrity separately verified and
all `1,424` non-overlay product and test inputs identical to `C07`). It
implements three-lane `ProviderCoordinator` isolation (`Lane A` automatic scan
children, `Lane B` explicit owner requests, `Lane C`
reconciliation/cancellation, `X12`) under strict `Store.mu -> p.mu` lock order,
queued backpressure and `beforeSend` capacity deferral (`RequeueProviderJob`),
fail-closed undrained automatic slot retention (`LocalClosed = false`),
dispatched-only attempt accounting (`may_have_dispatched = 1` + unresolved
orphans via `ScanAttemptBudgetStatus`), overflow-safe `max_run_seconds`
deadline folding, bounded wrapping-cursor `PollScanDeadlines` and `<= 64`-unit
keyset-paginated Phase 1 child-cancellation / pin-release / pin-handoff slices
(`stepExhaustRunBudgetBounded`), narrowed `jobForRequestVisibility` `tx.JobRow`
metadata lookup on `POST /api/v1/jobs/{id}/cancel` for incomplete elapsed-fenced
scans with ordinary `tx.Job` preserved elsewhere, exhausted-scan coalescing
exclusion (`ActiveCoalescedScan`), exhausted-parent `reconcile_only` settlement
(`outputAllowed = false`, zero `Execute`,
`FinalizeExhaustedScanAfterReconcile`), and honest unknown-usage /
incomplete-semantic-coverage reporting across HTTP, CLI, shared browser and
native Wails clients (`internal/webassets/dist` inputs digest `faaddae0e4ec`).
[Scan AI budget evidence](testing/scan-ai-budgets.md) records the passing
authoritative `C07` full `make test KEEP_GOING=1` common gate (`5` stages and
`15` commands in `8,593,486` ms, `1,637` Go cases including `1,308` mandatory
persistence once and `375` Python cases including the historical `T00903`
budget/quota E2E in `72.464s`, now consolidated into
`test_maintenance_controlled_budget_restriction_and_retention_cli_guard_roundtrip`
in `TASK-016-07`), `C07`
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
acceptance remain future.

## Running-job restrictions and policy revision audit (TASK-009-04)

The preceding paragraph retains its historical `TASK-009-03` checkpoint (`TASK-009-03` is committed at `cd2e3b31bb9ea6428d65490c2da9369f75be0d18`). [TASK-009-04](tasks/EPIC-009/TASK-009-04.md) is accepted (`status: "done"`) under Coordinator delegated member authority on base `cd2e3b31bb9ea6428d65490c2da9369f75be0d18` at SQLite schema revision 28 (zero DDL migration; accepted bounded D2 `sha256:a172991598a7873b7866df2ef3b656424eab9f75dee731569ed466ea58c54bc1` over tested C11 `sha256:eff77aab57ccb7fc704f73d8256ad408f0df3eade8397932a923832f8521effe`), enforcing live action-time policy, source-permission, target-lifecycle, and stop-fence restrictions during running scheduled and manual scans: `GuardProvider` source/disclosure/lifecycle/base-version rechecks and pre-`Prepare` saved-continuation refusal (`authority_reconciliation_required` on the child job with separate child-item `permission_changed` observation, preserving the saved attempt and `:result` pins without pausing the parent scan as `outcome_unknown`), `ResolveCurrentScanPolicy` stricter-mode evaluation and `RecordScanPolicyAudit` (`ScanReport.PolicyAudit` with optional truthful `captured_policy`, `last_evaluated_config_revision`, `last_evaluated_permissions_revisions`, action-time `project_modes`, and bounded `observations`), `F-009-04-TP-04` cross-project vs same-project nomination guards, `FenceFindingAutoDraft` (`scan_finding_auto_draft_fence`) re-expansion fencing alongside eligible sibling `scan_policy` drafts and explicit owner `owner_selected` draft creation (`M12`), in-flight target document update/Trash races preserving rejected same-evidence suppression (`owner_decision_suppressed`), pinned topics, and Review (`M04`, `M05`), unfenced authority-loss and scheduled-scope explicit-cancel handoff via `PutScanStopIntent` (`scan_stop_intent`) with bidirectional first-cause preservation (`authority_revoked` vs `cancelled`), `ChildCleanupPending` bounded cleanup cursor re-entry, `ClaimJob` `started_at = NULL` clock preservation across real `Store` restart (`CO-T04-C10-RESTART-TYPED-CLOCK`), and `BudgetExhausted == false` across bounded `<= 64`-unit cleanup slices (`SC-T04-CAPTURED-CURRENT`, `SC-T04-HANDOFF`), and protected offline restore separating `restored_repair_cancelled` (`B10`) from `restored_verification_required` / `outcome_unknown` on `maintenance` and `scan_policy` `generation` children (`X13`), together with strict `tests/contracts/schema.json` `$defs.scan_policy_audit` definitions and shared `/maintenance/jobs/{id}` UI (`internal/webassets/dist` inputs digest `afba180c7579`). [Running-job restriction evidence](testing/running-job-restrictions.md) preserves the historical C1 common failure, C1/C2 reviews, C10 historical common pass (`sha256:2a7e94e...`, scoped to C10 only), and pre-C11 isolated `T00904_C10_RESTART_TYPED_CLOCK` failures alongside the passing C11 evidence (`1,428` matched input rows post-run): full canonical `make test KEEP_GOING=1` (`5` stages / `15` commands exit `0` in `8,981,179` ms, `1,645` selected Go `It` cases + `6` suite hooks and `376` Python cases including `T00904` `E1–E4` in `143.094s`), focused `14/14` SQLite persistence `-race`, and C11 controlled Native Wails (`18.955s`, `16/16` probe rows) and Headless Chrome (`16.745s`, clean teardown, zero live product-provider calls and no physical-device execution). Independent original Task Goal evaluation satisfied `6/6` criteria (`achieved`), strict current independent composition (`17` report references / `180` exact original closures) and Coordinator product review passed, and Coordinator accepted exact bounded `TASK-009-04` under Master's retained `EPIC-009` delegation. This post-acceptance factual overlay receives separate affected documentation checks without claiming a fresh backend common rerun. Verified local `TASK-009-04` completion commit and native handoff precede `TASK-009-05` (neither is asserted as executed yet); `TASK-009-05`, `TASK-009-06`, Stage C, and Master's overall Epic acceptance remain future work.


## Retention execution (TASK-009-05)

The preceding paragraph retains the historical `TASK-009-04` checkpoint
(`TASK-009-04` is committed at `fc584790e668b3f7c69b24fa3e92df9e8f459426`).
[TASK-009-05](tasks/EPIC-009/TASK-009-05.md) is accepted (`status: "done"`)
under Coordinator delegated member authority on base
`fc584790e668b3f7c69b24fa3e92df9e8f459426` at SQLite schema revision 29
(accepted exact C7 target
`sha256:21a1bf18f36ea1a8024c59fc2eff7d33e06cfecdf2adac9c83df6336b96d7a54`),
delivering explicitly enabled retention execution (positive owner confirmation
binding, dedicated daemon-owned lifecycle sweeps separate from AI with bounded
due-work detection and off-writer `mode=ro` Trash blocker checks, real/fake
clock safeguards and explicit receipt-backed owner clock reconciliation,
guarded descriptor-anchored backup retirement with exact post-verify deciding
revision attribution and cross-profile export overlap guards, four
`indefinite_protected` authoring/recovery tree classes, and
HTTP/CLI/desktop/`/settings/retention` surfaces).
[Retention execution evidence](testing/retention-execution.md) preserves all
C1–C6 negatives and diagnostics alongside the passing exact C7 5-stage
Canonical Common (`9,756,800` ms, exit `0`, `1,668` Go specs and `378` Python
tests including `117/117` E2E with retention E1 `#87` owner/scoped workflow
`job.read` visibility and fixed restarted search `#115`), applicable C5 serial
controlled Chrome (`44` cases) and offline Wails (`15+10`) receipts (zero live
product-provider calls and zero physical-device execution), strict current
independent composition, and independent original `6/6` Task Goal `achieved`.
This post-acceptance factual record overlay receives separate affected
documentation checks without claiming a fresh backend common rerun. This member
is accepted under delegated authority and its local completion commit and
native handoff follow (neither is asserted as already performed);
`TASK-009-06`, Stage C, Master overall Epic acceptance, and release/physical
work keep their original ownership.

## Unattended operation and Stage C handoff (TASK-009-06 — pre-acceptance candidate)

The preceding paragraph retains the historical `TASK-009-05` checkpoint
(`TASK-009-05` is committed at `891a718c7625012543e9b4df5c0084286cc722ac`).
[TASK-009-06](tasks/EPIC-009/TASK-009-06.md) remains `status: "planned"`
(assertions unchecked) and [EPIC-009](epics/EPIC-009.md) remains
`status: "in_progress"` at this pre-acceptance candidate stage (zero production
non-test Go/frontend/desktop changes at SQLite schema revision 29 and frontend
inputs digest `658999809b84`).
[Unattended operation evidence](testing/unattended-operation.md) contains both
the Stage C operation/recovery report and the `EPIC-009` handoff gate index
(`Decision: not_run`), recording the passing focused tagged launcher selfcheck,
assembled 4-phase Stage C E2E `r7` (with preserved `r1`–`r6` history and
scoped `provider_not_configured` proof-reason adjustment), serial offline Pair B
Chrome and Native Wails controlled maintenance-budget/Reader/Review proofs
(with preserved Chrome socket-length diagnostic), real offline-daemon Chrome
Notes (`--offline-notes-only`), and full-inventory Pair A Settings preservation
(`unknown_impact=false`), with zero live product-provider calls and zero
physical-device execution. Coordinator Canonical Common, independent
product-result and original-Goal assessment, delegated member acceptance,
whole-Epic audit, Master overall `EPIC-009` acceptance, and
temporary `EPIC-009` dossier retirement (later promoted to
[EPIC-009 Canonical Outcomes](epics/EPIC-009.md#canonical-outcomes)) remained
downstream at that pre-acceptance checkpoint.

## Periodic operation and configurable retention closeout (EPIC-009 completed)

The preceding section retains the historical pre-acceptance `TASK-009-06`
checkpoint. All six `EPIC-009` member Tasks (`TASK-009-01` through `TASK-009-06`)
and all 18 original assertions are verified `done` and committed through
`af3b9e1b1ea0b53433c718dc8f197c665be34782` (SQLite schema revision 29, frontend
inputs digest `658999809b84`, exact `2h 39m 09.458s` / `9,549,458` ms C1
Canonical Common equivalence across `1,668` Go and `379` Python including
`118/118` E2E). [EPIC-009 Canonical Outcomes](epics/EPIC-009.md#canonical-outcomes)
and the [Stage C gate](testing/unattended-operation.md) promote the durable
integration map and record Master overall approval under this exact closeout
diff, retiring only the temporary sole-consumer execution dossier while
retaining controlled host, offline controlled product provider, simulated peer,
browser/Wails, zero physical-device/Tailscale/release, and zero new public
endpoint qualifications. [EPIC-010](epics/EPIC-010.md) and
[TASK-010-01](tasks/EPIC-010/TASK-010-01.md) were `planned` and unactivated at
that checkpoint.

[TASK-010-01 candidate evidence](testing/macos-distribution.md) records the
macOS ARM64 archive pipeline, user LaunchAgent lifecycle and the adopted
Reader metadata and scratch-directory checks. The RC 1 tree passed Canonical
Common, the desktop supplement and the clean-checkout packaging fixture. The
first technical review required corrections. The RC 2 record contains the
affected package and service proofs. RC 3 adds actual launchd crash and restart
verification for stale discovery. Its exact-source Canonical Common retry,
desktop checks and disposable clean packaging passed. The evidence retains
the initial E2E failure and timeout. RC 4 adds stable LaunchAgent ownership,
same-job pending retry, distinct-version upgrade and bounded Reader 404
verification. The exact RC 4 Common, desktop checks, clean packaging fixture
and scratch-directory comparison passed. RC 5 corrects reinstall override
comparison after the third review. Four isolated package fixtures confirmed
the conflict and upgrade cases. Exact RC 5 Common, scratch-directory and
clean packaging checks passed. The independent final Goal assessment
passed, and the Coordinator accepted the bounded member delivery under Epic
delegation. At that Task01 checkpoint, EPIC-010 was in progress. Task02
subsequently used the verified clean packages from the Task01 member commit.

[TASK-010-02 recovery qualification](testing/release-recovery-qualification.md)
records clean schema 29 startup, four populated forward migrations, failure
recovery, historical backup refusal, current restore and portable output.
The exact Task01 product and test inputs support the unchanged Common
baseline. The current direct release-specific suites and independently
recorded fixture results cover the Task02 scope. The independent final
Goal assessment passed, and the Coordinator accepted the bounded member
under Epic delegation. At that Task02 checkpoint, EPIC-010 was in progress.
TASK-010-03 subsequently used the verified Task01 package pair for installed
native and private access qualification.

[Installed host and Reader qualification](testing/installed-reader-qualification.md)
records the selected RC.5 macOS ARM64 companion, local and private Chrome,
remembered browser reload, native remembered reopen, authored interaction,
exact page and Note readback, and protected asset refusal after revocation.
It identifies the separate controlled WebKit sender check and the stale
previous-page fault notice recorded in deferred feedback.
The independent final Goal assessment passed all six criteria after the scoped
review corrections. TASK-010-03 is complete under delegated member acceptance.

[Release performance qualification](testing/release-performance-qualification.md)
records the first-page metadata and search measurements, frozen Korean/code
relevance and purpose filters, canonical large-directory staging and exact
context transfer. The selected resource drills record actual recovery limits.
TASK-010-04 is complete under delegated member acceptance after the scoped
Herdr corrections and independent final Goal assessment. TASK-010-05 owns the
operator documentation and installed owner walkthrough.


## EPIC-010 selected release closeout

[EPIC-010 Canonical Outcomes](epics/EPIC-010.md#canonical-outcomes) preserve the
six completed member handoffs and the accepted selected macOS ARM64 release.
The [release gate and manifest](testing/epic-010-release-gate.md) index exact
RC.5 artifacts, operator walkthrough and recovery evidence, independent
Validation, and retained observed limits. The closeout records local
qualification and the overall Master decision.
