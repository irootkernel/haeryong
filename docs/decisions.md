# Decision register

**Classification:** `inherited` = Revision 4/owner direction; `proposed` = a candidate to implement and validate; `gate` = implementation evidence still required. The owner authorized documentation changes and then explicitly selected the personal-developer direction on 2026-10-10. D-08 supersedes stricter security proposals from bundle 1.1.0. D-09 establishes unrestricted directory results and multiple HTML pages, superseding fixed artifact limits and compulsory packaging in 1.2.0. Concrete runtime construction still needs evidence. The [1.5.0 follow-up reconciliation](changes/2026-10-11-opus-follow-up.md) completes the additional review corrections on top of the [1.4.0 reconciliation](changes/2026-10-11-opus-review-reconciliation.md), without changing D-01–D-09. The subsequent [1.6.0 Grok reconciliation](changes/2026-10-11-grok-reconciliation.md) records D-10, the owner's approval of additional tailnet-only HTTPS renderer ports, and the clarified import and gate contracts. See the [current directory amendment](changes/2026-10-10-directory-results-revision.md), [personal-tool amendment](changes/2026-10-10-personal-tool-revision.md) and [earlier review record](changes/2026-10-10-review-revision.md).

## Inherited baseline

| ID | Direction | Change rule |
| --- | --- | --- |
| D-01 | Go core, CLI, and independent per-user daemon; SQLite + immutable content files | Do not reopen through a local implementation preference. |
| D-02 | Wails v3 desktop and first-class private remote web access *(Amended by TASK-015-02 / TASK-015-03)* | **Amended:** Under the 2026-11-29 and 2026-12-17 owner amendments, `TASK-015-02` retired Haeryong-served trusted web UI and private remote management exposure, and `TASK-015-03` retired the Wails v3 Companion (`desktop/`), native reader facade, and Haeryong web screens/consumable bundle after Gul `5624be70` parity. Gul owns all interactive desktop/remote UIs and the single Tailscale gateway; Haeryong remains an independent headless daemon, CLI, owned skill, Cockpit UDS, and single-port opaque-sandbox renderer (`haeryong-loader-v3`). |
| D-03 | Haeryong owns generation/maintenance skill and package contracts | Aquarium integrates without owning or duplicating those rules. |
| D-04 | Exact source provenance, version/page/region links, canonical backlinks | No silent latest-version retargeting or historical rewriting. |
| D-05 | Version-specific Unreviewed/Reviewing/Reviewed, notes, lifecycle controls | Haeryong interfaces do not allow AI to complete personal review or revive deleted content. |
| D-06 | Configurable schedules, per-action automation, and retention | Numeric defaults do not override invariant boundaries. |
| D-07 | Markdown specifications and a preferred 9000-series service port | Runtime explanations remain HTML result directories. |
| D-08 | Personal developer speed and normal JavaScript execution for owner-selected AI output | No mandatory declarative runtime, JavaScript API allowlist, zero-egress viewer, repeated pairing or separate administrative elevation. Keep host/native credentials and explicit personal/lifecycle actions separate from page code. This owner amendment overrides conflicting earlier security assumptions. |
| D-09 | Manage each AI result as a directory containing any number of HTML pages and supporting files, with minimal input/output friction | No Haeryong-imposed HTML/package byte, file-count or depth cap; no required author manifest, entry HTML, file allowlist or flattening. Preserve selected paths/bytes, load on demand, and report actual resource failures without silent truncation. Optional source/region metadata enriches reading but does not gate raw import. |

| D-10 | Additional tailnet-only HTTPS ports may be used to experiment with distinct renderer origins on the existing private node name | Inspect actual ports, existing Serve/Funnel routes and affected services before any setup change. Preserve one daemon/library and the separate management endpoint. No public Internet exposure, custom domain, wildcard certificate, JavaScript restriction or single-version product limit is authorized. Port selection, count and safe reuse are implementation choices to validate; this documentation update changes no network settings. |

## Proposed execution choices

| ID | Proposal | Rationale and alternative | Resolution point |
| --- | --- | --- | --- |
| P-01 | React + TypeScript + Vite; CSS variables and small semantic components | Shared browser/Wails surface; Vue/Svelte remain viable but would require contract-neutral UI plan adjustment. | Initial selection in TASK-001-01; exact versions in TASK-001-02 |
| P-02 | Go `net/http`, HTTP JSON `/api/v1`, SSE with bounded polling fallback | No independent production JavaScript service or GraphQL server; keep domain independent of transport. | TASK-001-06 |
| P-03 | One local listener `127.0.0.1:9270`; optional private HTTPS proxy to the same listener, with Tailscale Serve as candidate | Configurable port, remote off by default, exact host/origin checks and explicit bearer auth. The management listener remains singular. D-10 permits additional private HTTPS renderer ports, with their upstream mapping chosen and tested in TASK-001-04. No exclusive cookie hostname or checked/registered port claim. | TASK-001-03 and deployment |
| P-04 | Pair once; remember a per-device bearer in the trusted browser origin for local and remote use; one owner authority, scoped agent credentials | Reload, new tabs and browser restart reuse the session. Memory-only is optional; proposed idle/absolute expiry defaults are null until logout/revoke. G-AUTH proves remembered use, revocation and the private route; G-VIEW proves its renderer/download transport. Ordinary management uses normal owner confirmation. | TASK-001-03 |
| P-05 | Reference-only source retention by default, selected snapshots by explicit project policy | Portability without automatically copying private repositories; missing source stays visible. | TASK-001-05 |
| P-06 | Generated UUID-form service IDs, version-local evidence/reference IDs, exact UTF-8 page paths, page-local region IDs, streaming SHA-256 inventory and UTC timestamps | A document identifies a directory result. Each version snapshots the complete tree; page and region keys include version_id and page_path. Optional author metadata is separate from the original files. Human labels are not stable identity. | TASK-001-06 |
| P-07 | One Go headless module and separate desktop module; shared frontend workspace | Headless builds must not pull Wails runtime; a workspace coordinates development. | TASK-001-02 |
| P-08 | `database/sql` storage adapter; select and pin a SQLite driver by a platform/FTS5/backup spike | TASK-001-02 selected `modernc.org/sqlite v1.60.1` (engine 3.53.4) from the [executed stack spike](testing/stack-spike.md). Production pool setup, migrations and complete ADR acceptance remain open. | TASK-001-02 |
| P-09 | Manual scans, proposed semantic overlays, manual purge; explicit indefinite retention | Limits and schedules remain configurable; avoid surprise AI usage or deletion. | TASK-001-06 |
| P-10 | Desktop reader with a result-level Files/Pages picker, explanation canvas and context panel; responsive mobile sheets | Result navigation stays inside the chosen directory version. Layout tables are proposals, not implemented visuals. | Initial selection in TASK-001-01; delivered UI verification in TASK-003-06 |
| P-11 | macOS ARM64 desktop; macOS/Linux AMD64/ARM64 headless; Safari desktop/iOS/iPadOS and Chrome desktop/Android | Exact OS/toolchain/browser versions recorded by gates. Linux desktop/Windows packaging are later candidates, not silently required. | TASK-001-02 |
| P-12 | One `html_js_v1` profile with path-preserving multi-page rendering, streamed file access and separate host/native authority | D-08 establishes JavaScript freedom and D-09 requires directory results without artificial size/count caps. G-VIEW checks navigation, real modules/workers and browser capabilities without requiring an all-inline envelope. | TASK-001-04 and TASK-001-07 |
| P-13 | Put durable local jobs, operation receipts, outbox/revision events and object pins in EPIC-002; add provider coordination in EPIC-006 | Earlier import/lifecycle/backup work cannot depend on infrastructure introduced later. EPIC-004 includes the minimal approved source reader needed for source-change observation. | TASK-001-06 |
| P-14 | One [schema registry](contracts/schema-registry.md) for shared wire vocabulary and state/identity authority; quality evidence before contract freeze | Individual contracts retain their operation semantics. The bundle version is distinct from runtime schema versions, and a written schema is not generated or tested code. | TASK-001-06 |

## Evidence gates

### Initial execution selections: 2026-10-13

Under the approved EPIC-001 execution envelope, TASK-001-01 selects P-01 (React + TypeScript + Vite) and P-10 (shared reader layout) as the initial implementation baseline. [The design system](ui/design-system.md#initial-execution-baseline) resolves the R5/proposal differences; implementation verification remains with their named tasks. D-01–D-10 remain inherited authority, and the complete R5 design remains unapproved.

The owner selected ChatGPT subscription use, Mulgae/Haepari source snapshots at final reporting after approved validation, and confirmed iPhone/Android tailnet access. [The dated preflight](references.md#subscription-eligibility-preflight-2026-10-13) and [TASK-001-01 prerequisites](tasks/EPIC-001/TASK-001-01.md#environment-prerequisites-and-owners) distinguish those directions from unobserved account, exact-source and device proof. That TASK-001-01 checkpoint left all six gates `not_run`. [The subsequent TASK-001-02 stack experiment](testing/stack-spike.md) records G-STACK `pass` for its declared combination; the subsequent [TASK-001-03 auth experiment](testing/auth-ingress-spike.md) records G-AUTH `pass` for its bounded closing list; the completed [TASK-001-04 viewer experiment](testing/viewer-spike.md) records G-VIEW `pass`; [The completed TASK-001-05 provider/source experiment](testing/provider-source-spike.md) records bounded G-AI `pass`; [The completed TASK-001-07 experiment](testing/knowledge-value-spike.md) records bounded G-VALUE `pass`; [The completed TASK-001-06 record](testing/contract-freeze.md) adds bounded G-CONTRACT `pass`; [the prepared Epic closeout](epics/EPIC-001.md#prepared-closeout-record) records completed whole-Epic internal validation and its separate actual Master acceptance boundary.

### Owner amendment: 2026-10-15 mobile gate

**Historical selection, superseded for early G-VIEW by the subsequent amendment below.**

For the resumed EPIC-001 work, the owner explicitly selected Android Chrome as the initial physical G-VIEW environment through Tailscale/private HTTPS and approved the execution plan carrying that selection. This replaces the earlier required iOS/iPadOS Safari environment in TASK-001-04; its other required environments and all five closing assertions remain unchanged. Safari remains in P-11's later platform-support/release verification, including applicable storage and optional Home Screen checks. This amendment records a device selection, not executed physical-device evidence: TASK-001-04 remains `planned` and G-VIEW remains `not_run` until its complete checklist passes. The implementer should automate the available device workflow and result collection to minimize owner intervention without inferring unobserved results.

### Owner amendment: 2026-10-15 agent-operated private browser gate

The owner subsequently directed: “android chrome에서 검증하지 말고 그냥 네가 aside로 검증해. 지금 이를 물리적으로 검증할 수 있는 여력이 안 되네”. This supersedes the initial physical Android prerequisite above only for EPIC-001/G-VIEW. Its required constructions are now the pinned Wails build, the selected primary browser and an actual agent-operated Aside browser on the private HTTPS route. Record the actual browser engine/version and transitions; a desktop browser is not Android emulation or physical-device evidence. The original five behavioral assertions and their delivery, context and recovery obligations remain unchanged. Android Chrome and Safari remain later P-11 platform-support/release obligations, and Stage A's actual private second-device workflow remains assigned to its later Task.

At the TASK-001-04 completion checkpoint, it recorded `done` and G-VIEW `pass` for the bounded required construction after completed evidence and independent confirmation. At that point EPIC-001 remained in_progress and G-AI, G-VALUE and G-CONTRACT remained not_run. The current [TASK-001-05 record](testing/provider-source-spike.md) adds bounded G-AI `pass`; the current [TASK-001-07 experiment](testing/knowledge-value-spike.md) adds bounded G-VALUE `pass`; [The completed TASK-001-06 record](testing/contract-freeze.md) adds bounded G-CONTRACT `pass`; [the prepared Epic closeout](epics/EPIC-001.md#prepared-closeout-record) records completed internal validation and the separate actual Master acceptance boundary. No actual Android visit or result was collected. The mobile-only automatic daemon-restart helper is withdrawn; its original partial observations and failed reopen checks remain historical evidence, not a passing replacement. The prior mobile amendment records the earlier selection and status at that point.

### Required product proof

| Gate | Required evidence | Blocking effect |
| --- | --- | --- |
| G-STACK | Exact Go, Wails, frontend, SQLite and OS versions; headless build and desktop attach/exit proof | EPIC-002 or EPIC-003 must not assume an unverified release combination. |
| G-AUTH | One-time pairing, remembered reload/new-tab/restart, revocation, private HTTPS and requests without a valid bearer rejected | Fix a failed auth flow before using it for private data or remote access; no independent identity/elevation platform is required. |
| G-VIEW | The complete [TASK-001-04 closing checklist](tasks/EPIC-001/TASK-001-04.md#observable-completion-and-tests) is authoritative: pinned Wails, the selected primary browser and an agent-operated actual Aside browser through private HTTPS under the [subsequent 2026-10-15 owner amendment](#owner-amendment-2026-10-15-agent-operated-private-browser-gate); concurrent-version paths, delivery, navigation and focused host separation. D-10 authorizes the additional-private-port candidate. | Select and record the tested construction and wire/configuration before G-CONTRACT. Missing required proof blocks this gate. Production personal-state features and the remaining release matrix are later checks, not extra early closing lists. |
| G-AI | The complete [TASK-001-05 closing checklist](tasks/EPIC-001/TASK-001-05.md#observable-completion-and-tests) is authoritative: supported real subscription/authentication path, one real cited question, actual source and permission behavior, and honest adapter error/cancel/uncertainty handling. | Eligibility starts at TASK-001-01. Real generation/value belongs to TASK-001-07, and durable production provider recovery to EPIC-006. Neither substitutes for the real cited-question proof; no worker-jail platform is added. |
| G-VALUE | Two approved real projects, a small explanation/claim corpus, a Markdown/ADR comparison, useful interactive scenarios and honest source-change outcomes under [knowledge-quality evaluation](testing/knowledge-quality.md) | Complete TASK-001-07 before freezing contracts. Explainability/citation failures require correction and rerun; deterministic resolvability alone cannot pass semantic quality. |
| G-CONTRACT | Package/API/config/ID/error schemas and fixtures frozen; route/state/idempotency/authorization contradictions resolved; evidence from all preceding gates incorporated | EPIC-001 closes only when all six gates pass for the selected baseline. |

All gates begin `not_run`; the [execution protocol](execution-protocol.md#status-and-gate-semantics) owns the canonical evidence statuses `not_run`, `pass`, `fail`, and `blocked`. Recording evidence is separate from passing. A failed or blocked gate prevents EPIC-001 completion and EPIC-002 production. Preparatory bounded experiments for a later Task follow the [execution protocol](execution-protocol.md#status-and-gate-semantics); they do not make that dependent Task ready or done, or close its gate before its owning checklist passes. Executed evidence from the ready owning Task may close that Task's bounded gate. Correct the candidate inside EPIC-001, record the next bounded repair and a reconsideration trigger, and rerun affected checks before closing. Never silently replace Wails, switch billing/provider/account, remove private web scope, transfer owner/native authority to page code, or reintroduce restrictive JavaScript profiles to close a gate. Checks are scoped to D-08, D-09 and the stated product outcomes; expand them only to resolve a concrete failure.

## Choices deliberately deferred to evidence, not to the owner by default

Exact toolchain patch versions, the measured minimum OS matrix, SQLite driver, frontend accessibility primitives, and external AI adapter protocol version are implementation selections. Implementers choose and record them in the relevant ADR and compatibility evidence. Routine contract corrections, task sizing and additional evidence work do not require repeated owner approval.

## Owner decisions and when they are needed

The owner has resolved JavaScript freedom through D-08 and directory/multi-page input/output freedom through D-09. No new owner decision blocks this documentation revision. Implementers choose stream chunking, indexes, caches and measured resource handling without adding a product content ceiling. Keep existing Go/Wails, Stage A remote access, subscription-first integration, provenance and personal-review scope.

| Trigger | Decision to bring to the owner | Work that proceeds first |
| --- | --- | --- |
| G-AI cannot establish a supported subscription route for the actual host/distribution | Decide whether to change deployment, accept an explicit billing change, or pause the dependent capability through an explicit baseline change; a pause alone is not a passing gate | Check official eligibility and demonstrate supported alternatives with exact conditions. Continue independent bounded work inside the current Epic; EPIC-002 still waits for all six gates under the selected baseline. Do not silently substitute API billing |
| G-VALUE or an intermediate reader checkpoint still fails its predeclared reader outcome after the bounded repair, or the next attempt needs a product-scope change | Decide whether to continue a specific alternative, revise the affected product direction or stop that experiment | Present the actual question, expected and observed answers, comparison, failure cause and attempted repair. Routine corrections proceed first; no universal commercial advantage or fixed experiment duration is required |
| Real source or provider access is needed for an implementation spike | Select the actual project revisions and confirm the source/disclosure scope or supply an already authorized account environment | Prepare nonsensitive deterministic fixtures and the evaluation worksheet; candidate projects are not authorization to read or submit their code |
| A required renderer path cannot satisfy concurrent versions and ordinary scripts with the available host/private ingress | Choose between demonstrated deployment alternatives or an explicit product-scope revision, only if the working alternatives require it | First test the actual Wails/private-browser paths. Additional tailnet-only renderer HTTPS ports are approved by D-10 and are the first candidate to test. A custom domain, wildcard certificate, public exposure or single-version product restriction is not approved; escalate only if a demonstrated alternative needs such a change. A failed candidate is not proof that the product is impossible. |
| Deployment/distribution requires personal authority | Select the always-on host, network enrollment, signing identity and distribution/license policy | Build and validate isolated development artifacts and document the concrete deployment steps |

These are conditional environment or product decisions, not unanswered implementation details. Escalate only when the relevant evidence or authority is actually needed.

No additional owner decision blocks the [1.6.2 implementation handoff](changes/2026-10-11-grok-reconciliation.md#2026-10-12-implementation-handoff-162). Continue from the earliest non-terminal Task and follow the existing dependencies; no additional specification-only review round is required before starting. D-10 settles permission to test additional private renderer ports, not the outcome of the experiment. Keep document project membership unchanged in v1 rather than silently adding document moves. Unfiled remains a normal configurable project, not a permanent loss of source functionality. Project moves can be proposed later with their effects on historical metadata, grants and in-flight jobs. Keep coalesced position saves under the existing conflict rules rather than silently adopting cross-device last-writer-wins. Renderer mechanisms, non-content transport timings and provider-version selection are implementation work; preserve original files, ordinary JavaScript and the existing Stage A scope.

## Owner amendment 2026-11-05: Web-only EPIC-007 execution

Master directed implementation to continue through the approved EPIC-007 dossier
and selected actual web-browser verification through the current Mac's Tailscale
private HTTPS route. Physical mobile-device verification is excluded from this
run. Same-host HTTPS browsers prove the web route and their exercised workflows;
they do not establish a second physical device or actual Wails/WebKit behavior.

Complete the six members in their existing dependency order. For this run, the
Coordinator may accept each exact bounded web-only member or correction after its
due implementation, current checks and independent assessments pass, and may
create its separately authorized local commit. An excluded actual-device check
does not stop that bounded delivery or the next ordered implementation. Preserve
the original assertion text and record actual-device evidence as `not_run` or
`blocked`, with the web evidence and this exception separately identified. No
synthetic fixture, viewport emulation, compilation or browser-origin test becomes
physical-device or native UI proof. In particular, T-007-01-02 retains its actual
second-device qualification even when its separate private-web and unrelated-route
observations pass.

The original whole Stage A/device assertions remain unverified. Final overall
Epic acceptance remains with Master, and the conditional closeout commit and
dossier retirement require that actual acceptance of the presented closeout.
The Coordinator decides helper permissions within the already approved work;
routine scratch reports, scoped code changes and required checks need no repeated
owner approval. This direction grants no public/Funnel exposure, tailnet
enrollment, new domain, service installation, unscoped provider call, push or
release. Preserve the verified Ouroboros relative-link corrections.

## Owner acceptance: EPIC-007 selected-web closeout

Master accepted the complete EPIC-007 delivery under the existing web-only run
scope and the exact prepared closeout, authorizing its terminal lifecycle record,
canonical promotion, sole-consumer dossier retirement and one conditional local
closeout commit. This acceptance selects the delivered web-only scope as the completion basis
for this EPIC-007 run; excluded physical qualification does not prevent its
terminal delivery record. It does not pass the original complete Stage A gate.
This records qualified selected-web acceptance; original
physical second-device/mobile, Wails GUI, sleep/wake and complete physical Stage A
remain unverified. Original assertions and historical negative evidence are
preserved. No new provider call, public exposure, installation, push, release,
maintenance or schedule execution is authorized by this closeout.

For EPIC-008 entry, this owner-accepted web-only EPIC-007 closeout satisfies the
predecessor completion, review and applicable exit requirement. The original
physical Stage A remains unverified; EPIC-008 does not inherit an obligation to
fabricate or silently qualify that excluded evidence.

## Owner amendment 2026-11-13: purpose-aware authoring before periodic operation

Master approved registering [EPIC-011](epics/EPIC-011.md) and five ordered Tasks
after completed EPIC-008 and before EPIC-009; EPIC-010 keeps its existing ID and
release ownership. This grants planning-document and validator changes only,
not product implementation, a new workflow session, provider calls, staging,
commit, installation or publication.

The adopted outcome extends the original final-approval report use case to
plans, result reports, decision requests, investigations and explanations with
purpose filters and producing-time project names. Same-material revisions update
one logical document while retaining immutable historical versions and exact
references. Existing metadata-free imports and version-specific personal state
remain valid.

Generated authoring files belong under the selected profile's existing
`storage/provider-spool/<project>/<work ID>/`, directly at that payload root.
Use no new `data/` root or public attempt-ID/`result/` depth. Keep the final
hash-addressed object store and internal attempt isolation; do not write the
source project or edit final object bytes. The Epic and Tasks own precise
bindings, recovery, retained scope and actual observables.

Planning-mode persistence requires a supported actual host permission path.
Neither this owner direction nor directory placement or `readOnlyHint` overrides
a stricter host instruction. Unsupported actual-host behavior remains unmet
until resolved by a permitted implementation or an explicit owner scope decision.
Aquarium/host consumer changes retain their separate authority.


## Owner amendment 2026-11-14: Plan approval before artifact execution

The approved EPIC-011 preliminary design changes the timing of artifact writes:
review the artifact plan in Plan Mode, obtain explicit approval, then write and
submit in a host mode that permits execution. This supersedes the mandatory
in-Plan persistence requirement in the 2026-11-13 authoring direction and original
Epic/Task04/Task05 assertions. That earlier direction remains historical; its
strict-mode permission refusal is not relabelled as successful persistence or
an executed product-write failure.

The actual-host preflight must establish the permitted execution route before
Task01; Task04 revalidates it and Task05 demonstrates the approved transition,
local issue/open/lease, direct payload files, complete durable candidate
submission and exact receipt/content readback. Source-project nonmutation applies
to artifact authoring. It does not prohibit later separately authorized feature
implementation. Candidate inspection and explicit Publish remain separate.

All other purpose, stable-binding, immutable-version/reference, current-authority,
lease/conflict/takeover, backup/restore and finding-bound guards remain due.
Neither approval nor file placement overrides host policy or grants service
startup, authentication bootstrap, source implementation or publication. This
amendment and its execution dossier implement no product capability, pass no
runtime gate and change no Task status. Runtime contracts and the owned skill
change only through their implementing owners.

## Owner amendment 2026-11-24: Selected macOS ARM64 release baseline for EPIC-010

Master resolved the five open release-scope and packaging design decisions for
[EPIC-010](epics/EPIC-010.md) before activation, together with explicit
release-gate applicability rules (following the [2026-11-05 web-only applicability
precedent](epics/EPIC-007.md#canonical-outcomes)):

1. **Selected release runtime target (1-A) and release-gate applicability:**
   Declare `macOS ARM64` (headless Go CLI/daemon, pinned Wails v3 desktop
   companion, and Tailscale private HTTPS web access on the primary browser) as
   the supported runtime target for this initial personal-tool release.
   Existing cross-compilation checks for Linux ARM64 and macOS/Linux AMD64
   remain build-only evidence. Physical second devices, mobile browsers
   (iOS/iPadOS Safari, Android Chrome), Linux runtime hosts and AMD64 runtimes
   are outside this release's declared runtime support claim: the physical
   second-device, mobile-browser and other-OS sub-obligations in `M15`, `R30`,
   `X19`, `T-010-03-03` and [release-checklist.md](operations/release-checklist.md)
   are explicitly **`not_applicable`** for this `1-A` release target, must be
   recorded honestly as `unverified` / outside declared support rather than
   relabelled as passed, and are **not release blockers** under `T-010-06-02`.
   All original inherited scenario wordings and P-11 target definitions remain
   preserved verbatim.
2. **User-level OS service lifecycle (2-A):** Implement explicit macOS
   `launchd` user-agent installation, in-place upgrade, startup and removal
   (`haeryong service install`, `service start`, `service uninstall`, alongside
   existing `service status` and `service stop`) in `TASK-010-01` without root
   privileges, without desktop-owned daemon lifetime, and without silently
   deleting library data or unrelated services/routes on upgrade or uninstall. `TASK-010-01` defines the
   explicit `launchd` `KeepAlive`/`RunAtLoad` policy, reconciles local-control
   `haeryong service stop` behavior with `launchd` (`cmd/haeryong/main.go`), and
   adds `service uninstall` to [cli.md](contracts/cli.md). Linux `systemd`
   service installation stays outside the declared runtime target and continues
   to report honest unavailability (`exit 5`).
3. **Provider binary pinning (3-A):** Retain the current `darwin/arm64` Codex
   CLI `0.164.0` exact SHA-256 verification pin for this release and record
   non-`darwin/arm64` hosts and unpinned Codex CLI upgrades as explicit
   limitations in the compatibility manifest and Known Limitations Register.
   Verify the installed host binary matches the pin in a read-only preflight
   before `TASK-010-01` implementation and again before `TASK-010-05` live smoke.
4. **Deferred feedback triage (4-A):** Adopt `DF-06` (Reader supplied-metadata
   404 error mapping alignment) and `DF-04` (canonical test runner empty
   scratch directory cleanup — first verifying reproduction on the current
   runner after commit `0103741`'s `--output-dir` change in `tests/run_checks.py`
   and closing either with a fix or non-reproduction evidence) into
   [TASK-010-01](tasks/EPIC-010/TASK-010-01.md) so both resolve in the initial
   release candidate prior to `TASK-010-02`..`06` qualification. Keep `DF-01`
   (development test-driver diagnostic, non-product-facing), `DF-02`, `DF-03`,
   `DF-05`, `DF-07`, `DF-08` and `DF-09` out of code scope for this release,
   and carry all product-facing deferred items (`DF-02`, `DF-03`, `DF-05`,
   `DF-07`, `DF-08`, `DF-09`) into the `TASK-010-05` Known Limitations Register.
5. **Hybrid owner UAT, capped live provider smoke and knowledge-quality applicability (5):**
   In `TASK-010-05`, run a full agent-operated two-project walkthrough on the
   installed release distribution (including `EPIC-011` purpose-aware
   authoring/revision and `EPIC-009` scheduled/retention behavior), followed by
   a focused 10–15 minute direct Master hands-on UAT pass covering core reading,
   review/notes, purpose-filtered search and Ask; if direct hands-on time is
   unavailable, fall back explicitly to agent walkthrough plus Master
   review/signoff while retaining `owner usability: unmeasured`. Keep
   `TASK-010-01`..`04`, `TASK-010-06` and Validation strictly offline (zero
   live provider calls) and authorize at most two (2) cumulative live Codex
   calls in `TASK-010-05` on the actually installed `launchd` release service
   (strictly after a zero-model `haeryong providers status` check): one live
   cited Ask and one live owned-skill generation/revision or single-unit scan.
   Under this owner decision, the `knowledge-quality` release-regression
   obligations in [release-checklist.md](operations/release-checklist.md) and
   `T-010-06-01` are satisfied by inheriting the accepted `EPIC-006`, `EPIC-008`
   and `EPIC-011` semantic quality corpora together with the `TASK-010-04`
   offline retrieval regressions (`calibration40` and `document_purpose`) and the
   `TASK-010-05` `<= 2`-call live Codex smoke on the installed `launchd`
   release build.

This amendment and the then-current execution dossier defined planning and
qualification boundaries only. At adoption, product implementation, activation,
provider calls, installation, commits and publication retained their separate
authority. The [EPIC-010 Canonical Outcomes](epics/EPIC-010.md#canonical-outcomes)
preserve the adopted dossier's durable outcome map.

## Owner amendment 2026-11-25: Bounded EPIC-010 installed smoke retest

After the two authorized installed-service requests failed with
`model_not_found`, Master approved one additional cited Ask and one
owned-skill generation on the same pinned Codex 0.164.0 Darwin ARM64
binary and ChatGPT account. The approved retest selected
`gpt-6.1-sol` / `high`. Across both rounds the ceiling was four
dispatches. This bounded authorization supersedes the two-dispatch ceiling in the 2026-11-24 amendment for these exact Task05 requests. The initial failures remain in the accounting. The approval
also covered one permanent renderer origin for each of the two exact
immutable Mulgae and Gaori fixture versions. The [installed walkthrough](testing/release-owner-walkthrough.md#live-smoke-outcome)
records the observed dispositions and cleanup. The approval applies only
to TASK-010-05; TASK-010-06 and Validation remain offline.

## Owner amendment 2026-11-26: Release-first Plan/Report viewer baseline and default AI OFF

Master approved shifting Haeryong's initial release baseline to a release-first
Plan/Report viewer with internal AI features disabled by default, while keeping
SQLite schema revision `29`, existing AI tables/records, and the full AI
codebase preserved behind explicit owner opt-in. Inherited directions
`D-01`–`D-10` remain unchanged.

1. **Optional `ai.enabled` configuration, default `false` (Decision 1-A):**
   Add optional top-level `ai: {enabled: boolean}` to schema-v1 effective
   configuration, defaulting to `false`. Existing profiles omitting the `ai`
   key remain valid and resolve to `false` without any SQLite schema migration
   (schema revision `29` is preserved). Toggling `ai.enabled` is library-scoped,
   requires owner confirmation (`requires_confirmation: true`), and triggers a
   controlled daemon restart (`controlled_restart_required: true`) only when
   the effective boolean changes (committing explicit `false` onto a legacy
   omitted configuration is a no-op with no restart).
2. **Fail-closed AI-OFF runtime with decoupled non-AI drafts (Decision 2-A):**
   Under `ai.enabled: false`, all seven AI capability flags (`ai`, `provider`,
   `generation`, `questions`, `scans`, `scheduler`, `management_overlays`) report
   `false`. The daemon instantiates no provider adapter or scheduler, performs
   zero Codex process spawns and zero SQLite scheduler queries/writes, skips
   owned-skill materialization, and fails closed with `503 FEATURE_NOT_READY`
   (`details.reason: "ai_disabled"`, `retryable: false`, no `Retry-After`) on
   all `/api/v1` AI routes (and `503 FEATURE_NOT_READY` on local-control
   `POST /local/v1/authoring` `action: "generate"`). Non-AI `features.drafts`
   (`true`), local `authoring open/submit/release`, draft preview/replace/reject/publish,
   `import --metadata`, search, pinned references/backlinks, deterministic index
   validate/rebuild, Review, Notes, Revisit, lifecycle, purge, backup/export/restore,
   and retention remain active. Existing queued or interrupted `scan` jobs
   settle to `paused` with `ai_disabled` (and `cancelling` scans settle to
   `cancelled`, or to `paused` with `ai_disabled` while staged cleanup
   remains), while queued or interrupted provider jobs and saved continuations
   settle to `paused` with their typed unavailability/reconciliation reasons
   (`provider_unavailable`, `reconciliation_required`,
   `saved_result_unavailable`, `source_capture_unavailable`) while preserving
   pre-existing `scan_paused` records—all with zero data loss and
   `POST /api/v1/jobs/{id}/resume` blocked with `503 FEATURE_NOT_READY`
   (`ai_disabled`) until AI is re-enabled.
3. **Clean Plan/Report web viewer UX under AI OFF (Decision 3-Scope 1):**
   Hide disabled AI navigation and controls when `features.ai == false`
   (`정비` navigation, `설명 생성`, Reader `Ask` tab, AI freshness badges,
   overlay sections, and AI scheduling/policy surfaces). Replace the placeholder Settings
   route with a real `/settings` hub (`SettingsHubScreen`), remove Home
   placeholder copy, expose a Library **`초안`** entry for non-AI drafts
   (`features.drafts`), add optional `document_purpose` selection to web
   `ImportControl`, and keep `/settings/ai` strictly zero-probe while AI is off
   (providing opt-in through the normal confirmed configuration plan/commit flow).
4. **Headless + LaunchAgent + local browser primary release path (Decision 4-A; local-browser path superseded by TASK-015-02):**
   Declare the macOS ARM64 headless `haeryong` binary managed by a per-user
   LaunchAgent as the primary release path. *(Amended in `TASK-015-02`: the
   Haeryong-served local browser UI at `http://127.0.0.1:9270` and Browser
   Connect pairing are retired; Gul owns interactive UI access via the Cockpit
   Unix-domain socket, while CLI callers connect via HMAC loopback
   `haeryong auth connect [new]`. Frozen `Haeryong Companion.app` retirement
   remains owned by `TASK-015-03`.)*
5. **Portable bundled `use-haeryong` v1.2.0 skill without global edits (Decision 5):**
   Upgrade `skills/use-haeryong/SKILL.md` to version `1.2.0`, prioritizing
   default AI-OFF local drafting (`features.drafts`, `authoring`) and direct
   `import --metadata` workflows with concrete Master handoff details, and
   bundle byte-identical `skills/use-haeryong/SKILL.md` into both macOS ARM64
   release archives (verified against `haeryong version --json` `skill_sha256`
   and `SHA256SUMS`). Neither packaging, extraction, nor CLI/daemon operations
   ever modify `~/.agents/skills/`; Aquarium-managed hosts distribute skill
   updates separately through their own update bundle (`dev-setup-global`).

## Owner amendment 2026-11-28: provider-neutral wiki manager through Dolgorae

Master approved registering [EPIC-012](epics/EPIC-012.md) and seven ordered
Tasks after completed EPIC-010. This grants planning-document changes only,
not product implementation, provider authentication or calls, a Dolgorae
installation, service startup, a new workflow session, staging, commit or
publication. Inherited directions `D-01`–`D-10` remain unchanged except where
this amendment says otherwise.

1. **Purpose.** Haeryong's base function stays the same: store, search and
   display documents that other agents produce through the owned skill. The new
   function is a wiki manager. It links documents forward and backward, groups
   them by topic, corrects outdated content, connects related material, writes
   new documents and surfaces insight across projects.
2. **Provider-neutral backend.** Haeryong uses Codex, Claude and Agy through
   Dolgorae as its LLM backend. This supersedes "one verified provider first",
   the Haeryong-owned Codex version pin, the closed `ai: {enabled}` settings
   shape and the "broad provider support" exclusion for this Epic's scope. The
   implementing Tasks change those canonical statements when they deliver the
   capability; until then the current documents describe current behavior.
3. **Ownership.** Haeryong starts its own Dolgorae instance with a dedicated
   home and socket and controls it over the local HTTP and event-stream API.
   Haeryong owns and stores instructions, notes and data. Dolgorae carries them
   into a session and returns results, and keeps nothing after purge.
4. **One integration.** Haeryong integrates once, after Dolgorae has verified
   all three drivers. Provider-specific Epics are not created. Tasks 01 through
   04 change Haeryong alone, and work that depends on Dolgorae begins with
   Task05.
5. **Gate rule.** An observed and satisfied gate proceeds. An observed violation
   is refused and owner approval cannot override it. An unobservable gate is
   refused by default, and Master may approve that provider for that item.
   Usage-billed API-key authentication is a violation. Two observed values are
   owner-approvable per provider: native reads outside the workspace, and a
   provider web search tool that cannot be removed.
6. **Standing Agy approval.** Master approved Agy for both owner-approvable
   items. Haeryong applies this approval without asking again.
7. **Web search.** A provider's own web search tool may be enabled for a session
   that needs it. It is off by default. Queries and accessed addresses are
   recorded, and changes from a session that used web search stay proposals.
8. **Instructions and personas.** Session instructions are a fixed role contract
   plus a persona Master selected. Master may author several personas and assign
   more than one to a project. A model cannot write a persona. The role contract
   tells the session to ignore pre-existing user configuration.
9. **Notes.** Haeryong stores handoff notes with a scope label: one project,
   several projects, the whole library or a topic. Notes are reference material,
   not instructions and not citable evidence. Dolgorae's mailbox delivers them
   with the first turn of a session.
10. **Read scope.** A manager session may read documents from every project.
    Source code keeps its per-source provider allow list.
11. **Writes.** Changes are proposals under the existing maintenance policy.
    The default is `propose`, and Master enables automatic application per
    category where the existing rules allow it. Those rules stay: no
    maintenance mode publishes automatically, and an AI finding never authorizes
    deletion or re-publication. A text correction is at most built into an
    unpublished draft, a Trash proposal is applied only by an owner decision,
    and an Archive proposal may be applied automatically.
12. **Editing.** Small corrections go through a Haeryong edit tool, and Haeryong
    builds the draft that becomes the new immutable version when Master
    publishes it. New documents and large reorganizations
    use a workspace-writing session. The provider shell stays off, file contents
    reach the session through Haeryong's tools, and the session lists the paths
    to remove in its final output.
13. **Outdated documents.** Partly outdated content gets a new version. Content
    that was true when written but is no longer current guidance gets an Archive
    proposal. Wrong, duplicate or fully replaced content gets a Trash proposal.
    Timed deletion uses the existing retention settings and never purges active
    content because a model called it outdated.
14. **Provider configuration.** User hooks, plugin and connector tools and
    user-level MCP servers must be removed from a session. Remaining user
    instruction text and skill lists are recorded, and Codex's partial isolation
    is accepted on that basis.
15. **Turns without output.** A turn that a provider ends without a final answer
    after a denied request is treated as a turn without output. Haeryong sends
    one follow-up turn and records a failure if that also produces no output.
16. **Exit proof.** The existing rule stays: results are not collected without
    confirmed process exit. Exit proof is read after a session ends. Haeryong
    captures the files of a workspace-writing session only when the leader's
    exit and an empty process group are both confirmed, and owner approval
    cannot override an unknown exit proof.

[EPIC-012](epics/EPIC-012.md) owns the session contract and the interface
Haeryong needs from Dolgorae. Dolgorae's own repository owns its implementation
and schedule.

## Owner amendment 2026-11-29: companion stack-diagram authoring guidance and release metadata

Master approved registering [EPIC-013](epics/EPIC-013.md) and three ordered
Tasks after completed EPIC-010 and before EPIC-012 (`EPIC-010 -> EPIC-013 ->
EPIC-012`) for the `v0.1.1` release cycle. This grants planning-document
changes only, not product implementation, packaging runs, Aquarium repository
edits, staging, commit or publication. Inherited directions `D-01`–`D-10` remain
unchanged; [Decision 5](#owner-amendment-2026-11-26-release-first-planreport-viewer-baseline-and-default-ai-off)'s
no-global-edit and byte-identical archive-bundling invariants remain unchanged,
while the bundled skill version advances from `1.2.0` to `1.3.0` when
`TASK-013-01` delivers.

1. **Authoring-host responsibility boundary.** External authoring LLM hosts
   (Claude Code, Codex, Antigravity, etc.) invoke
   [`caru-ini/stack-diagram`](https://github.com/caru-ini/stack-diagram) using
   their own host runtime (Python, icon network sources, Playwright/Chromium or
   Node/`npx` as needed) to produce self-contained HTML architecture diagrams
   inside Haeryong `plan` and `result_report` result directories, then register
   the resulting directory through the Haeryong CLI.
2. **External global installation through Aquarium.** Global installation and
   updates of `stack-diagram` (across `~/.agents/skills/` and agent-specific
   skill directories such as `~/.claude/skills/`) belong to Aquarium's
   `dev-setup-global` tool catalog (or standalone author setup outside
   Aquarium). Haeryong neither installs nor executes `stack-diagram`, never
   modifies `~/.agents/skills/` or `~/.claude/skills/` and adds no
   Node.js/Python/Playwright runtime dependency.
3. **Owned skill v1.3.0 guidance.** `skills/use-haeryong/SKILL.md` advances to
   version `1.3.0` with `metadata.companion_skills: "stack-diagram"` and clear
   guidance on using `stack-diagram` when architecture/topology/flow diagrams
   improve `plan` and `result_report` (or optional `explanation`/`investigation`)
   artifacts, placing self-contained diagram HTML files as relative pages/assets
   for rendering reliability without scratch leakage, preserving source-grounded
   `proposed`/`observed`/`qualified inference`/`conceptual illustration`
   labeling, and falling back gracefully when unavailable—without adding
   artificial privacy restrictions on using `stack-diagram`.
4. **Machine-readable Aquarium intake metadata.** `packaging/build_macos.py`
   declares a strictly additive `companion_skills` array beside `bundled_skill`
   in `compatibility.json` under `"schema": "haeryong-macos-distribution/v1"`
   (`name: "stack-diagram"`,
   `repository: "https://github.com/caru-ini/stack-diagram"`,
   `skill_path: "skills/stack-diagram"`, `scope: "authoring_host"`,
   `used_by: "use-haeryong"`, `optional: true`,
   `purposes: ["plan", "result_report"]`,
   `optional_purposes: ["explanation", "investigation"]`,
   `bundled: false`, `installed_by_haeryong: false`), owned normatively by
   `docs/contracts/package.md` and aligned with `skills/use-haeryong/SKILL.md`,
   `CHANGELOG.md` (`v0.1.1 - Unreleased`), `packaging/INSTALL.md`, `README.md`
   and `docs/contracts/ai-adapter.md` so Aquarium reliably adopts
   `stack-diagram` alongside `haeryong v0.1.1`. `haeryong version --json`
   retains its backward-compatible `map[string]string` envelope.

[EPIC-013](epics/EPIC-013.md) owns this companion-skill authoring and release
metadata plan; the implementing Tasks update `skills/use-haeryong/SKILL.md`,
`packaging/build_macos.py`, tests and canonical docs when delivered. Aquarium's
repository owns its `tool-catalog.md` and `dev-setup-global` registration.

## Owner amendment 2026-11-29: Gul cockpit service profile and trusted UI retirement

Master approved registering [EPIC-014](epics/EPIC-014.md) with five ordered
Tasks and [EPIC-015](epics/EPIC-015.md) with five ordered Tasks. This grants
planning-document changes and one registration commit only, not product
implementation, a Gul installation, service startup, a network or proxy change,
a push or a release. Inherited directions `D-01`–`D-10` remain unchanged except
where this amendment says otherwise.

1. **Direction.** Gul becomes the single Aquarium frontend. It authenticates
   the owner, routes owner actions to the tool that owns them and shows each
   tool's state. Haeryong keeps its data, its rules, its jobs, its domain
   authorization and the renderer, and becomes a headless knowledge service.
2. **Shared specification.** The cross-tool interfaces are defined in the Gul
   repository (`irootkernel/gul`), `docs/aquarium-interfaces/README.md`,
   "Aquarium interface set v1", commit
   `a53dd0f35e14e687559f7a7f0cc8e32e719ea712`. Haeryong cites that path,
   version and commit and owns only its own mapping. Appendix A of that
   document is the cross-tool decision record this amendment follows.
3. **Two Epics.** EPIC-014 adds the cockpit service profile and changes no
   existing surface, and closes on Haeryong's own deliverables. EPIC-015 first
   verifies the assembled profile against a real Gul shell, then retires the
   trusted web UI, Browser Connect pairing and the Companion, and removes
   nothing before Gul reaches parity.
4. **Order.** The approved order is EPIC-013, EPIC-014, EPIC-012, EPIC-015.
   [EPIC-013](epics/EPIC-013.md) has its own 2026-11-29 amendment. EPIC-014
   follows it, and EPIC-012 now follows EPIC-014. EPIC-015 depends on both
   EPIC-014 and EPIC-012.
5. **Authority.** Gul reaches Haeryong over an owner-only Unix socket. A
   same-user peer on that socket acts as the owner principal under a class
   ceiling that excludes local control. This is the single exception to the
   rule that a local peer is not a principal. Until EPIC-014 delivers, Gul may
   pair once as an owner device and use a revocable owner bearer for the
   registered read-only Library operations only; the cockpit principal on the
   socket replaces it.
6. **Client context and step-up.** Gul's client-context headers are advisory.
   Haeryong records them for audit and takes no authorization decision from
   them. Gul alone enforces remote origin rules and step-up. `D-08` stays: Haeryong adds
   no elevation step, and keeps its plan-and-confirm flow.
7. **Envelope.** Haeryong keeps its v1 response envelope and declares it. Error
   metadata for Gul is a static per-code table. No `/api/v2` is planned.
8. **Renderer.** Haeryong keeps the renderer and its isolation rules. The owner
   registers Gul's shell origins in Haeryong through Haeryong's own local path,
   and Gul cannot register itself. A registered shell may be the
   renderer's parent. Remote reading stays per version through the existing
   private mappings; an unmapped version keeps the inert fallback. A
   Gul-published origin family is deferred.
9. **Companion.** The Companion is frozen from this amendment onward: it
   receives the corrections needed to keep accepted behavior and no new
   feature. EPIC-015 retires it.
10. **Screens.** Haeryong publishes its screens as a build that Gul mounts
    through its own transport. Ownership of the screens moves to Gul when
    EPIC-015 closes. Haeryong keeps the viewer module and the renderer loader.
11. **Remote scope.** Reads, Review, Revisit, Notes, reading positions, render
    sessions and job cancel are remote-eligible first. Imports, draft publish
    and finding decisions follow later, each by Master's decision and a
    revision of the shared specification's remote scope, which is a ceiling
    that a manifest cannot widen. Operations that spend AI
    subscription are remote-eligible only while AI is enabled and Master allows
    it. Trash, purge and note delete are remote-eligible with Gul's step-up.
    Session revoke and configuration changes stay on the local origin.
12. **Context refs.** Haeryong records bounded cross-tool context refs as
    attribution hints under the shared rules. A ref never enters an identity,
    a digest, an idempotency key or a model prompt, and the daemon never reads
    the ambient variable.
13. **Superseded for EPIC-015's scope.** Inherited direction `D-02` for the
    Wails desktop and Haeryong-served private remote web access; Decision 3,
    Scope 1, and the local-browser path of Decision 4-A in the
    [2026-11-26 amendment](#owner-amendment-2026-11-26-release-first-planreport-viewer-baseline-and-default-ai-off);
    requirement R28, with R29 through R32 amended; and ADR-004. The headless
    binary managed by a per-user LaunchAgent stays. The implementing Tasks
    change those canonical statements when they deliver the removal; until then
    the current documents describe current behavior.
14. **ADR.** ADR-010 is reserved for this direction. TASK-014-01 writes it.
15. **Review of the registration.** Master decided to apply the independent
    review of the cockpit registrations by amending each registration (D31 in
    Appendix A of the shared specification). The corrections are in the Epics
    and Tasks, and the items left to first Tasks were listed in the execution
    dossier `docs/todo/TODO-EPIC-014-gul-cockpit.md` (retired upon `EPIC-015`
    closeout into [EPIC-014 Canonical Outcomes](epics/EPIC-014.md#canonical-outcomes)
    and [EPIC-015 Canonical Outcomes](epics/EPIC-015.md#canonical-outcomes)).
    D33 narrows Gul's lifecycle rule to process management: Gul never spawns,
    signals, kills or supervises a Haeryong process, and it may forward a
    user-confirmed, stepped-up configuration plan and commit from the Mac that
    Haeryong carries out itself. D39 moves the assembled run against a real Gul
    shell out of EPIC-014 into EPIC-015 as its first Task, TASK-015-05. Under
    D45 it runs inside EPIC-015 against the Gul release that Gul's E32-T3
    produces, and Gul verifies the delivered EPIC-014 in its own E21. EPIC-014 closes on
    its own five members, so EPIC-012 does not wait for Gul.

[EPIC-014](epics/EPIC-014.md) owns the service profile and
[EPIC-015](epics/EPIC-015.md) owns the retirement. Gul's own repository owns
its implementation, its schedule and the shared specification.

## Owner amendment 2026-12-03: Gul interface revision and cockpit policy

Master adopted Aquarium interface set v1, revision 1.4.0, at Gul commit
`057ea9ca09c8bb7669deb51ec293d7725afe6006` for EPIC-014. The
[shared specification](epics/EPIC-014.md#shared-specification) governs the
service profile and [ADR-010](adr/ADR-010.md) records Haeryong's proposal.

- **Spec item 5.** Gul's Mac-local shell is `http://127.0.0.1:17425`.
  Gul-dev uses port `17426`. Remote shell access uses Tailnet Serve HTTPS.
- **Spec item 10 (R1-01).** Master accepts the residual cookie-scope risk of
  the same Tailnet hostname on separate ports. A host-only shell cookie can
  still accompany a renderer-port request. Gul enforces its exact Origin and
  Sec-Fetch checks, and the renderer serves content without treating the Gul
  cookie as authority. TASK-014-03 and Gul E20-T2 own the delivery checks.
- **Spec item 13 (R2-07).** The five provider-spending entries carry
  `cost: "provider"`, `requires: "features.ai"` and per-operation remote
  eligibility. Gul's separate Mac-local Settings permission defaults to
  `false` and is required for a remote dispatch. Haeryong's `ai.enabled`
  selects service capability. Gul E21 owns the remote spending enforcement.

## Owner amendment 2026-12-05: Test pyramid restructuring, deduplication, and race-safe verification gate

Master adopted [EPIC-016](epics/EPIC-016.md) after completed
[EPIC-014](epics/EPIC-014.md) and ahead of planned [EPIC-012](epics/EPIC-012.md)
and [EPIC-015](epics/EPIC-015.md) (`EPIC-010 -> EPIC-013 -> EPIC-014 -> EPIC-016 -> EPIC-012 -> EPIC-015`)
to restructure Haeryong's headless test suite from an inverted `persistence`-heavy
layout into a disciplined three-layer test pyramid (`unit > integration > e2e`)
without losing behavioral coverage or runtime safety invariants. Its promoted
[EPIC-016 Canonical Outcomes](epics/EPIC-016.md#canonical-outcomes) and
[EPIC-016](epics/EPIC-016.md) preserve the durable test-architecture rules and
ordered Task map after approved sole-consumer dossier retirement (the original
six-round plan-review resolution table remains preserved in git history).

1. **Three-layer pyramid and `persistence` fold.** The separate `persistence`
   stage is retired once upper-layer migrations complete (`TASK-016-06`).
   Canonical `make test` runs four stages (`prepare`, `unit`, `integration`,
   `e2e`), and `make test-e2e` runs pure black-box E2E only. Genuine SQLite,
   filesystem, migration, and crash-recovery adapter tests move into Go
   `integration` under explicit allowlisted paths (`internal/adapters/sqlite`,
   `internal/adapters/foundation`, `tests/integration/...`, and genuine
   spawned-binary/daemon-lock files in `cmd/haeryong`). Python `integration`
   remains DB-free (`tests/contracts` and `docs/testing/test_validate_docs.py`).
2. **Permanent three-tier structural guard.** Alongside existing legacy
   `func Test` and `controlled_ui_launcher_test.go` checks, `prepare` enforces
   (a) serial `ginkgo --dry-run --json-report` across all `go list ./...`
   test-bearing packages (zero `persistence` labels; only `unit`, `integration`,
   or approved `manual_references`/`manual_sc19`), (b) `go/parser` AST file-level
   `unit` DB isolation covering direct imports, same-package `*_test.go`
   DB-helper symbol references, DB-opening production entrypoints, and
   subprocess helpers (with a closed 4-spec pre-DB allowlist recorded in the
   audit ledger), and (c) `go list -test -deps` banning `modernc.org/sqlite`,
   `internal/adapters/sqlite`, and `internal/adapters/foundation` in
   `internal/application/...` and `internal/adapters/http/...` (excluding
   `internal/adapters/http/auth/browser/cmd/fixture`).
3. **Race detection preserved across all layers.** Go `unit` and `integration`
   keep `--race` enabled by default, and `tests/e2e` and `cmd/haeryong` keep
   `go build -race` enabled by default.
4. **Bounded parallel execution and deterministic port isolation.** Go Ginkgo
   runs with `--procs=min(4, cpu)` and Python `pytest-e2e` runs with
   `pytest-xdist` (`-p xdist -n N --dist worksteal`, keeping
   `PYTEST_DISABLE_PLUGIN_AUTOLOAD=1`, plus `filelock` in
   `requirements-test.txt`). Disjoint per-worker port and 8-port renderer-pool
   bands below macOS ephemeral port `49152` (`HAERYONG_TEST_PORT_BAND_OFFSET`
   strictly in `{0, 4000, 8000}`, enforced `w < 4` and
   `GinkgoParallelProcess() <= 4`) eliminate parallel port/renderer-pool TOCTOU
   without altering production `--port` validation.
5. **E2E natural wall-clock wait retirement (option a).** Multi-minute natural
   wall-clock sleeps in E2E (`T00902` 122+ second stop wait in
   `test_maintenance_workflow.py` and long deadline wait in
   `test_stage_c_unattended.py`) are formally retired once deterministic
   `FakeClock` Go `unit`/`integration` coverage is confirmed in the audit ledger.
   Historical evidence documents (`scheduled-configuration.md`,
   `unattended-operation.md`, `epic-harmony-verification-profile.md` vp-6) stay
   preserved untouched as historical records.
6. **Canonical F12 consolidation and controlled `write_json` reports.** Four
   separate F12 imports consolidate into two parallel canonical F12 E2E cases
   preserving CLI resume, streamed HTTP 3MiB checkpoint (`HAERYONG_TASK004_WORKLOAD_REPORT`
   and `HAERYONG_TASK005_WORKLOAD_REPORT`), full export + receipt replay
   equality, and `populated()` owner-record protected recovery across `SIGKILL`
   backup interruption. `SC20`, `RF07-F12`, and `SC16` transition from
   `record_testsuite_property` to controlled `write_json` (`O_EXCL`) reports
   (`HAERYONG_SC20_REPORT`, `HAERYONG_RF07_F12_REPORT`, `HAERYONG_SC16_REPORT`).
7. **Byte-identical `nomination.go` optimization and informational timing.**
   `ProjectNominationBatchCards` optimization is strictly limited to
   byte-for-byte output-identical caching (`CardPayloadDigest` unchanged), and
   no SQLite template DB cloning is permitted. Elapsed wall-clock time remains
   strictly informational and never an acceptance criterion per
   [TESTING.md](../TESTING.md).
8. **2026-12-07 owner clarification — lowest-sufficient-layer placement over raw spec-count inequality.**
   Following completion of `TASK-016-05` (when fixed non-application adapter/HTTP/CLI/contract `integration` specs alone totaled `1,062` against `786` `unit` specs alongside `424` relocated real-DB/ZIP/Git/filesystem application specs), Master explicitly removed the raw spec-count inequality `unit > integration > e2e` as an exit requirement. Instead, Haeryong enforces the **lowest-sufficient-layer** rule: cover each invariant in `unit` whenever provable without real DB/filesystem/network/process boundaries, in `integration` when adapter/wire/SQLite/filesystem/concurrency/crash contracts require it, and in `e2e` only for end-to-end user happy paths and black-box-only invariants unprovable in lower layers—preserving dedicated `integration`-specific and `e2e`-specific verification tests, permanent three-tier structural guards, `H4` (no monolithic fake DB), `B2` (no template DB cloning), and zero silent coverage drops.

Registration is planning only: no member has started, no test, runner,
dependency, or `TESTING.md` stage changes until the implementing Tasks deliver,
and AI remains off by default.

### Owner amendment (2026-12-08): zero external components in `unit` and `integration` with non-overlapping layers

Amends items 1, 2, and 8 of the 2026-12-05 owner amendment for `EPIC-016` (`TASK-016-09` through `TASK-016-12`, followed by final gate `TASK-016-08`):

1. **All 6 external components banned in both `unit` and `integration` (mock/stub/fake only; `e2e` exclusively owns real external components).** Neither `unit` nor `integration` may spin up or depend on any component outside Haeryong's in-process Go code: (1) real SQLite DB (`modernc.org/sqlite`, real `sqlite.Open`, `service.OpenWriter`), (2) real `git` binaries (`exec.Command("git", ...)`), (3) real OS subprocesses, compiled binaries, or OS process signals/locks (`exec.Command`, `startDaemon`, `testBinary`, `SIGKILL`/`SIGTERM`/`flock`), (4) real OS disk filesystem I/O (`TempDir`, `os.MkdirTemp`, real disk `foundation`/`contentstore`/`staging`), (5) real OS network sockets (`net.Listen("tcp"|"unix")`, `httptest.NewServer`), or (6) real wall-clock waits (`time.Sleep`, `NewRealClock`). Both `unit` and `integration` must substitute these strictly with offline in-memory mocks, stubs, and fakes (`internal/testutil/{sqlmock,memfs,fakeexec,memnet}`, `storagetest`, `httptest.ResponseRecorder`, `FakeClock`) through thin zero-behavior-change adapter DI seams. The prior 2026-12-05 real-DB/filesystem allowlist inside `integration` is superseded and revoked.
2. **Lowest-sufficient-layer pushdown in both directions.** Push every single-unit invariant down into `unit`, and push every `e2e` assertion provable without real external components down into `integration` or `unit`.
3. **Zero cross-layer purpose duplication.** Each test purpose belongs to exactly one layer (`unit` for isolated logical units, `integration` for pure in-memory multi-component wiring and contracts, `e2e` exclusively for real external-component invariants and lean user happy paths).
4. **Permanent 6-component guard enforcement in `prepare`.** `tests/tools/checklayers` and `tests/run_checks.py` permanently enforce all 6 external-component bans across both Go `unit` and Go `integration` (`TASK-016-12`).
5. **Narrow Python meta-tooling self-test exemption (2026-12-08 Master acceptance).** All 6 external-component bans apply strictly with zero allowlist across all default-build Go `unit` and `integration` product tests. Four repository meta-tooling Python self-test files retain a narrow, explicit exemption because faking host OS orchestration/process-group/validator/corpus-permission checks would negate their self-test purpose: `tests/unit/test_orchestration.py` (verifying `Makefile`, `tests/run_checks.py`, `checklayers`, Go toolchain guards, and `SIGTERM`/`SIGKILL` owned-group cleanup), `tests/unit/test_purpose_authoring_corpus.py` (`tmp_path` disk I/O only—`write_text`, `chmod(0o600/0o644)`, `symlink_to`, `mkdir`—with zero real subprocess, socket, or SQLite DB), `docs/testing/test_validate_docs.py` (verifying `docs/testing/validate_docs.py` against disposable `git init` repository fixtures), and the opt-in cross-repo Gul parity check in `tests/contracts/test_cockpit_contract.py` (which returns early unless `HAERYONG_GUL_CONTRACT_SOURCE` is explicitly set).

## Owner amendment 2026-12-16: Single-port configurable Tailscale runtime, actionable diagnostics, and complete UI redesign

Master adopted [EPIC-017](epics/EPIC-017.md) and [EPIC-018](epics/EPIC-018.md) after completed [EPIC-016](epics/EPIC-016.md) and ahead of planned [EPIC-012](epics/EPIC-012.md) and [EPIC-015](epics/EPIC-015.md) (`EPIC-016 -> EPIC-017 -> EPIC-018 -> EPIC-012 -> EPIC-015`) to resolve real-world Tailscale remote reading failures, error-masking/observability gaps, unpublished-draft viewing friction, and substandard shipped UI quality. Observational user feedback from three `aquarium` Sorage Handoffs (`8a60d75d-3a38-4074-a500-b46218ff222a`, `a5972e6a-ea1b-418b-a62d-854be47c626b`, `93a6f78e-2139-41ad-8433-52966294109d`) informed this decision; Sorage messages grant zero implementation authority, and this owner amendment is the sole planning authority.

1. **Single configurable port shared by local and Tailscale (`network.listener.port`, default `9270`).** Local access (`http://127.0.0.1:<port>`) and Tailscale remote access (`https://<host>.ts.net:<port>`) share one configurable listening port for management UI/API, published result directories, and unpublished draft previews. Controlled by a clean Tailscale ON/OFF configuration setting exposed in both CLI and Settings UI, with `allowed_origins` automatically reconciled before impact preview and revalidated at commit rather than requiring manual duplicate edits. Supersedes D-10's per-version sticky `network.renderer_mappings` path for Haeryong's primary remote delivery, eliminating multi-port `tailscale serve` administration, daemon restarts per version, and the local-versus-remote `origin-state/ledger.json` Catch-22 deadlock. Existing profiles carrying legacy `renderer_mappings`, `renderer_pool`, or external `:443` + `:9270` configurations migrate or ignore retired delivery keys safely without startup failure or data loss; however, **permanent reservation protection for historically used renderer origins/ports** (`9272..9273` and prior `origin-state/ledger.json` loopback/HTTPS entries) remains strictly enforced so no management endpoint (`network.listener.port`, `--port`, LaunchAgent, or restored profile) can inherit legacy authored storage or Service Worker trust boundaries.
2. **Single-port response-enforced opaque-sandbox isolation (`1-A`).** Authored result directories and unpublished drafts render on the single configured port via short-lived unguessable per-session capability path tokens (`/r/{session_token}/...` for published versions and `/rd/{session_token}/...` for drafts) under **both** `<iframe sandbox="allow-scripts allow-forms allow-popups">` (**omitting `allow-same-origin` and `allow-popups-to-escape-sandbox`**) **and** HTTP response-level `Content-Security-Policy: sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self' <registered-gul-origins>` (plus the frozen local Companion fixed origin `http://127.0.0.1:9271` exclusively for local Companion-bound render sessions, never remote or non-Companion sessions) across HTML and all other executable document formats (SVG, XHTML, XML, etc.), with direct top-level navigation safely deflected (non-executable response or credential-free logical Reader route). Host-to-frame messaging uses a session/page/generation-bound `MessageChannel` handshake with separated outbound target vs. `event.origin === "null"` inbound verification; physical capability URLs stay strictly separated from logical result-directory paths (`loader.js`, Copy link, history, positions, context, logs); and new-tab logical Reader links (`target="_blank"` / `Ctrl/Cmd+Click`) are opened by the **trusted parent shell** upon validated `ViewerChannel` intent rather than iframe-side `window.open()` so new Reader tabs run unsandboxed with normal authentication while authored popups never escape sandbox. Master explicitly accepts the two D-08 personal-tool trade-offs of opaque sandboxing: authored documents use relative URLs (`./`, already required by `use-haeryong`) rather than root-relative `/assets/...`, and in-iframe `localStorage`/`IndexedDB` is unavailable. Before `TASK-017-01` freezes the contract, a real-browser feasibility probe independently verifies relative ES modules, dynamic `import()`, relative `fetch()`, Classic/Module `Worker`, nested `stack-diagram` iframes, and concurrent version/draft isolation; if `Worker` cannot run natively under opaque sandboxing, `TASK-017-01` escalates impact and alternatives for explicit owner decision before `TASK-017-02` begins.
3. **Actionable error transparency, Gul boundary preservation, and host diagnostics.** The frontend classifies Reader/Draft failures by `(operation, status, code, reason, retryable, lifecycle)` instead of bare HTTP status, stopping the collapse of `401`, `403`, `404`, `409`, `410`, and `503` into `"이 문서를 더 이상 표시할 수 없습니다."`, separating iframe handshake failures from server-confirmed API errors without fabricating unobserved status/request IDs, and displaying non-sensitive `status`, `error.code`, `details.reason`, and `request_id` directly on screen. `RenderSessionLease` discards a stored `Idempotency-Key` only on confirmed server Open non-acceptance (retaining keys for uncertain disconnects/reconciliation and existing Close retirement after initial Renew failure). Gul's existing remote permission ceiling (published render sessions allowed remotely; draft render sessions, draft publish, and config plan/commit disallowed; remote `error.details` projection ceiling; Gul external renderer usable independently of Haeryong's own Tailscale management toggle) and frozen Companion local-only delivery stay intact. Outermost middleware allocates one `request_id` for 1:1 UI-to-host log correlation across scrubbed non-sensitive HTTP rejection logs; `config plan` surfaces field-level pointers/reasons through both HTTP and CLI; `doctor` separates `configured`/`bound`/`local_delivery`/`remote_verified`/`not_tested` states; bare/invalid `haeryong auth sessions` subcommands fail locally with usage guidance before auth/network; and existing macOS LaunchAgent `--port` overrides have an explicit migration and rollback path.
4. **Complete UI/UX redesign with visual-prototype approval gate (`EPIC-018`).** Because the shipped shell (`home.tsx`, `theme.css`) remained minimal wireframe scaffolding rather than a finished product interface, `EPIC-018` executes a full UI/UX redesign from scratch (independent of R5). `TASK-018-01` builds a standalone interactive desktop (`1440×900`, `1280×900`) and mobile (`390×844`) light/dark HTML visual prototype and requires **explicit Master visual approval** (recording approved prototype path, version, SHA-256 digest, and per-screen approval evidence) before React implementation starts. The redesign covers the Home dashboard, Unified Library (`발행됨` default / `미발행` / `전체` filter + explicit `상태` column, removing `#drafts-open` only once Draft Reader is live in `TASK-018-04` so AI-OFF draft management never breaks mid-Epic), redesigned Published Reader (with passive pending-revision draft banner), dedicated full-page Draft Reader (`/drafts/{draft_id}` with instant preview, multi-page sync, Publish auto-navigation resolved via `versionDetail(published_version_id)`, Reject, preserved sealed-directory Replace/download/recovery controls inside the collapsible info drawer), Settings (configurable Port + Tailscale ON/OFF with persistent `--bg` Serve guidance), and `frontend/consumable` Gul screen parity.
5. **Preserved invariants and honest multi-tier verification.** `ai.enabled: false` default, frozen `desktop/` Companion, immutable published snapshots (no `published -> unpublished` rollback, no web-UI draft authoring `POST /api/v1/drafts`, distinct from existing sealed-directory candidate Replace), `EPIC-016` three-layer test guards, and `EPIC-015` Gul retirement dependency ordering remain unchanged. Both `EPIC-017` and `EPIC-018` separate responsive desktop mobile-viewport (`390×844`) evidence from actual separate-device Tailnet mobile browser observation (including background resume/lease recovery), never certifying real mobile behavior from a desktop viewport alone; under `docs/execution-protocol.md`, missing separate-device mobile observation leaves the Task05/Epic gate `blocked` unless Master explicitly approves a recorded scope reduction/waiver marking Tier 3 `unverified`.

Registration is planning only: no member has started, no runtime/frontend/contract code changes in this registration pass, and AI remains off by default. Temporary execution dossiers were recorded at [EPIC-017 Canonical Outcomes](epics/EPIC-017.md#canonical-outcomes) (retired sole-consumer dossier after `2026-12-17` Master acceptance) and the former `EPIC-018` UI-redesign dossier (superseded `2026-12-17`; see [2026-12-17 owner amendment](#owner-amendment-2026-12-17-gul-single-ui-ownership-single-external-gateway-and-narrowed-epic-018-readiness) and [EPIC-018](epics/EPIC-018.md)).

### Owner execution direction (2026-12-16): EPIC-017 pre-freeze probe ratification (W1/N1) and local-verified execution scope

Following the `TASK-017-01` pre-freeze real-browser feasibility probe executed on macOS ARM64 HeadlessChrome `159.0.0.0` against single-port `/r/{token}/` and `/rd/{token}/` capability routes (`<iframe sandbox="allow-scripts allow-forms allow-popups">` + HTTP `Content-Security-Policy: sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self'`, `Access-Control-Allow-Origin: *`, `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`), Master ratified the following freeze decisions and execution scope on 2026-12-16:

1. **Pre-freeze probe basis and Safari observation limit:** Chrome 159 empirically confirmed PASS for opaque isolation (`window.origin === "null"`, blocked `parent.document`/`localStorage`/`document.cookie`, `/api/v1/*` `Origin: null` blocked), relative ES modules (`<script type="module" src="./mod.js">` importing `./helper.js`), dynamic `import('./dyn.js')`, relative `fetch('./data.json')`, concurrent `/r/{token}/` + `/rd/{token}/` frames with `MessageChannel` handshake (`event.origin === "null"` + `event.source === iframe.contentWindow`), Classic `Blob` Worker (`fetch` -> `Blob` URL + `importScripts(absUrl)`), and nested `stack-diagram` `<iframe src="./diagrams/arch.html">` via N1 hydration (`origin === "null"`, SVG rendered, nested relative ES module and relative `fetch` both PASS). Standard W3C HTML/CSP3 failures were empirically confirmed for direct-URL `new Worker('./...')` (Classic and Module), `Blob` Module Workers, and direct `<iframe src="./...">` under HTTP `frame-ancestors 'self'` from an opaque `null`-origin outer frame. Safari (`safaridriver`) was unobserved because macOS Safari `Allow remote automation` was disabled (`safaridriver` HTTP 500 `session not created`); standard W3C HTML/CSP3 behavior applies equivalently, and Master accepted Chrome 159 empirical results with Safari recorded honestly as unobserved (see [single-port contract evidence](testing/single-port-contracts.md)).
2. **W1 ratification (accepted D-08 `Worker` trade-off):** Keep single-port `1-A` opaque sandboxing and explicitly add direct-URL `new Worker('./...')` and Module Workers to the accepted D-08 opaque-sandbox trade-offs (alongside relative `./` URLs and unavailable in-iframe `localStorage`/`IndexedDB`), noting that Classic `Blob` Worker + `importScripts` continues to work natively.
3. **N1 ratification (strict HTTP `frame-ancestors` + transparent nested iframe hydration):** Keep strict HTTP `Content-Security-Policy: sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self' <registered-gul-origins>` (plus frozen local Companion fixed origin `http://127.0.0.1:9271` exclusively for local Companion-bound render sessions, never remote or non-Companion sessions) on 100% of `/r/` and `/rd/` responses, and have `derivative.go` / `/__haeryong/loader.js` transparently hydrate same-document relative nested `<iframe src="./...">` (such as `stack-diagram`) via `fetch` + `<base href="...">` + `srcdoc`.
4. **Local-verified + Master manual Tailscale/mobile execution scope:** Following the [2026-11-05 web-only EPIC-007 precedent](#owner-amendment-2026-11-05-web-only-epic-007-execution), Master explicitly deferred live Tailscale Serve (`Tier 2` live leg, live-Tailscale `check_private_ingress.py`, live-Tailnet `Tier 4`) and actual separate-device physical mobile (`Tier 3`) verification to Master manual verification. Agents perform zero `tailscale serve` host mutations, deliver 100% of `TASK-017-01` through `TASK-017-04` implementation and local/loopback/Tier-1 automated and browser gates, and apply `TASK-007-06` checkbox honesty on `T-017-05-01`..`06` — preserving all original assertion wording verbatim and recording deferred live Tailscale and physical mobile legs as `not_run` / `unverified` rather than relabelling local or viewport-emulated checks as live Tailscale or physical mobile proof.

## Owner amendment 2026-12-17: Gul single-UI ownership, single external gateway, and narrowed EPIC-018 readiness

Following Master's overall acceptance and closeout of [EPIC-017](epics/EPIC-017.md#canonical-outcomes) (`ff385c134b8043204b7fc3328c55bf789717b000`), Master amended the [2026-11-29 Gul cockpit amendment](#owner-amendment-2026-11-29-gul-cockpit-service-profile-and-trusted-ui-retirement) and the [2026-12-16 single-port Tailscale and UI redesign amendment](#owner-amendment-2026-12-16-single-port-configurable-tailscale-runtime-actionable-diagnostics-and-complete-ui-redesign) to consolidate all Aquarium UI ownership and external port exposure in Gul, narrow [EPIC-018](epics/EPIC-018.md) to backend/contract/skill readiness for Gul, align [EPIC-012](epics/EPIC-012.md) as backend API/CLI/manifest delivery, and align [EPIC-015](epics/EPIC-015.md) retirement accordingly:

1. **Supersedes `2026-11-29` Decision 10 — Single UI Owner (Gul).** Gul owns its own unified design system and all Aquarium tool UIs natively, including Haeryong Library, Published Reader, Draft Reader, Settings, and upcoming [EPIC-012](epics/EPIC-012.md) Wiki Manager views. The prior `frontend/consumable` screen-source handover obligation in `EPIC-015` / `TASK-015-03` is retired. Once Gul achieves native UI parity, Haeryong retires its web UI, Browser Connect pairing, `frontend/consumable` screen bundle, and frozen Companion, retaining only its headless `/api/v1` and UDS cockpit service, CLI, owned skill, and single-port opaque-sandbox renderer and loader protocol (`haeryong-loader-v3`, `/__haeryong/loader.js`).
2. **Amends `2026-12-16` Decision 1 — Single External Gateway (Gul ONLY) and transitional lifetime.** All Aquarium tools run locally on the same Mac host. In steady-state Gul operation, **only Gul exposes an external port** (e.g., Tailscale Serve); Haeryong runs local-only (`network.remote_enabled: false`) behind Gul's UDS control connection and streaming reverse proxy for `/r/{token}/...`, `/rd/{token}/...`, and `/__haeryong/loader.js`. Haeryong's delivered `EPIC-017` Tailscale ON/OFF switch and interim trusted web UI remain current preserved behavior until [TASK-015-02](tasks/EPIC-015/TASK-015-02.md) retires them; no new Haeryong web UI features or additional external port exposures may be added.
3. **Amends `2026-11-29` Decision 11 and `EPIC-014 #remote-scope` — Remote Gul Draft promotion, dedicated reject endpoint, and server-side enforcement.** Because Haeryong exposes no external port under the single-gateway architecture and `EPIC-017` already delivers draft previews via identical single-port opaque-sandbox `/rd/{token}/...` isolation:
   - `EPIC-018` promotes remote Gul (`Aquarium-Origin: remote`) eligibility (`remote: true`) for Draft Preview (`POST /api/v1/drafts/{id}/render-sessions`, `/renew`, `DELETE`), Draft Publish (`POST /api/v1/drafts/{id}/publish`), and a dedicated **`POST /api/v1/drafts/{id}/reject`** endpoint (`class: "action"`, `remote: true`, `owner or current draft.write scope + draft If-Match`, `Idempotency-Key`, closed `{}` JSON body, `200 OK` `DraftView` response).
   - Existing `PATCH /api/v1/drafts/{id}` remains `remote: false` (preserving closed `operation-manifest/v1` `OP_FIELDS`, single boolean `remote`, and local backward compatibility).
   - **Explicit waiver of Gul shared-specification pre-gate:** Because Gul is executing `INIT-06`, Master explicitly waives waiting on a prior commit in Gul's shared specification before `TASK-018-01` begins. Haeryong executes `EPIC-018` independently offline and supplies updated interface terms and final contract digests to Gul via Sorage Handoff; Gul updates `docs/aquarium-interfaces/README.md` and its remote router on its own post-`INIT-06` schedule.
   - **Cockpit socket header hygiene and generic `!op.Remote` denial:** All non-discovery cockpit routes reject duplicate or malformed `Aquarium-Origin` headers with `400 INVALID_REQUEST`, and generically deny every operation with `op.Remote == false` under validated `Aquarium-Origin: remote` with `403 FORBIDDEN` before body or precondition parsing (`PATCH /api/v1/drafts/{id}`, `POST /api/v1/contexts`, `uploads*`, `imports`, `configuration*`, `sessions*`, `providers`, `admin_config`, `render-principal-end`, etc.). Gul must strip client-supplied `Aquarium-*` headers from external requests and emit `Aquarium-Origin` (`local` or `remote`) exactly once; Gul daemon-internal calls such as `POST /api/v1/render-delivery/principal-end` omit `Aquarium-Origin: remote`.
4. **Narrowed `EPIC-018` (2 Tasks) and `EPIC-012` backend-only alignment.** [EPIC-018](epics/EPIC-018.md) narrows from five standalone UI redesign Tasks (`TASK-018-01..05`) to two offline backend/contract/skill readiness Tasks ([TASK-018-01](tasks/EPIC-018/TASK-018-01.md), [TASK-018-02](tasks/EPIC-018/TASK-018-02.md)), deleting obsolete `TASK-018-03..05` and replacing the temporary dossier with `TODO-EPIC-018-gul-readiness.md` (since promoted to [EPIC-018 Canonical Outcomes](epics/EPIC-018.md#canonical-outcomes) and retired upon `EPIC-018` closeout). Execution order stays `EPIC-017 -> EPIC-018 -> EPIC-012 -> EPIC-015`. [EPIC-012](epics/EPIC-012.md) delivers backend HTTP `/api/v1`, CLI, configuration, schema, and `operation-manifest.json` surfaces without adding new Haeryong web or Companion UI screens.
5. **Preserved invariants and informational Sorage reference.** SQLite schema revision `31` (zero migration for `DraftView.title`/`default_page`, with `ETag` computed prior to projection for byte-identical compatibility), `ai.enabled: false` default, frozen `desktop/` Companion, `EPIC-016` six-component test guards, unchanged `frontend/src/client/host-contract.d.ts` ABI, zero `~/.agents/skills/` mutation, and historical `EPIC-017` evidence remain intact. Informational cross-project notification was sent to `gul` via Sorage Handoff `652e225f-5435-4638-a50d-e89d403bdc34` (`revision: 2`, `requestId: 7a150b29-c1eb-4296-9a78-0dde206fa972`); Sorage messages grant zero repository authority.

This planning amendment changes no Go/TypeScript runtime, contract, or skill files; implementation remains with `TASK-018-01` and `TASK-018-02`, and AI remains off by default.

## Owner amendment 2026-12-22: Testability seams, behavioral test migration, and two-tier verification pipeline

Following Master's overall acceptance and closeout of [EPIC-018](epics/EPIC-018.md#canonical-outcomes) (`431e5ba`), Master adopted [EPIC-019](epics/EPIC-019.md) (`TASK-019-01` -> `TASK-019-05` -> `TASK-019-02` -> `TASK-019-03` -> `TASK-019-04` -> `TASK-019-06`) ahead of planned [EPIC-012](epics/EPIC-012.md) and [EPIC-015](epics/EPIC-015.md) (`EPIC-017 -> EPIC-018 -> EPIC-019 -> EPIC-012 -> EPIC-015`), amending the [2026-12-08 six-component test-layer decision](#owner-amendment-2026-12-08-zero-external-components-in-unit-and-integration-with-non-overlapping-layers) and the canonical verification pipeline as follows:

1. **Zero network/external communication across `unit` and `int`, with scoped `1-B` local-SQLite allowance in `int` only.** Neither `unit` nor `integration` (`int`) may ever touch the network or communicate externally: `tests/tools/checklayers` permanently enforces Ban 5 (`real-net` — all TCP/UDS OS sockets, `net.Listen*`, `net.Dial*`, `httptest.NewServer*`, `crypto/tls`), Ban 2 (`real-exec` — `os/exec`, `git`, external binaries), Ban 3 (`real-signal-lock`), and Ban 6 (`real-clock`/`time.Sleep`) across 100% of `Label("unit")` and `Label("integration")` specs. All `unit` specs and upper-layer packages (`internal/application/...`, `internal/adapters/http/...`, `cmd/haeryong`) remain 100% pure in-memory using consumer-owned deterministic Fakes (`storagetest`, `memfs`, `memnet`, `FakeClock`, `fakeexec`) and minimal fault-injection Stubs (`prepare` Guard 3 preserved). Amending the 2026-12-08 zero-SQLite `integration` rule strictly for storage/assembly layers (`1-B`), only `Label("integration")`-only files (carrying zero `Label("unit")` specs) inside `internal/adapters/sqlite`, `internal/adapters/foundation`, `internal/adapters/clientstate`, `internal/adapters/content/staging`, and `tests/integration/...` may open isolated in-process `modernc.org/sqlite` databases and private temporary directories — replacing `230+` brittle ordered SQL-regex `sqlmock` expectations (retaining `sqlmock` solely for driver-error Stubs in separate `unit` files) and adding populated `rev 1 -> rev 31` forward-migration and mid-migration rollback verification. `e2e` (`test-e2e`: `test-e2e-system` -> `test-e2e-ui`) remains the sole automated tier permitted to use real network sockets, live on-disk daemon test DBs, or real binaries/browsers; misplaced `Label("integration")` tags on all three `//go:build haeryong_provider_live` files (`native_live_test.go`, `provider_live_test.go`, `codex_live_test.go`) and `//go:build haeryong_provider_replay` (`provider_replay_test.go`) move to `Label("manual_provider_live")` / `Label("manual_provider_replay")` opt-in classifications.
2. **Pragmatic internal production testability seams (`2-A`) without monolithic fake interfaces or weakened security pins.** Extract the `daemon run` restart loop (`cmd/haeryong/main.go:268-527`) into an internal `runDaemon(ctx, opt, daemonDeps, emit)` composition-root seam — keeping `os.Unsetenv(contextrefs.Env)` inside `run()`'s `case "daemon run":` branch immediately before calling `runDaemon` (so normal CLI `AQUARIUM_CONTEXT` reads and `T-014-05-04` stay intact while `runDaemon` performs zero global env mutation) — and expose concrete `*foundation.Store` and scan-wrapper hooks on `daemonDeps` so `cmd/haeryong/controlled_ui_launcher_test.go` (`2,055` lines) delegates directly to `runDaemon` without creating a monolithic fake `Store` God-interface; isolate remaining host env/temp-dir/git/spool reads behind internal defaults and ports (`GitVerifier`, `InspectPageWithSpool`); and add zero-fallback `Clock`/`PollInterval` seams to core background-worker, transfer, lock-retry, and AI-transport loops — while keeping untagged production security boundaries (`cmd/haeryong/state_prod.go` ignoring `HAERYONG_TEST_STATE_DIR`, `internal/adapters/sqlite/provider_transport.go` Codex `0.164.0` SHA-256 pin) 100% intact.
3. **Behavioral test migration and `0700`-protected failure-artifact diagnostics.** Delete all 8 categories of brittle Markdown prose substring, Markdown table-scraping, and raw `.go` source-file SHA-256 hash-pinning tests across Python and Go in favor of executable behavioral and machine-contract assertions (verifying `operation-manifest.json` acceptance on the Go router, Go error status/`retryable` vs. manifest, and the 29 `schema.json["error_http"]` statuses vs. manifest without porting Markdown API table scrapers into `validate_docs.py`); migrate `docs/testing/test_validate_docs.py` from 13× full-`docs/` `git` copies in `test-int` to fast synthetic fixtures in `test-unit`; fix `tests/run_checks.py` `.status.json` error masking; retain `0700`-permissioned E2E daemon stdout/stderr logs and profiles on test failure; and replace `-race` CLI subprocess polling loops and short driver timing races with HTTP/UDS readiness and channel probes while preserving the 5 intentional negative-invariant and deadline-expiry E2E sleeps.
4. **Two-pipeline cadence (`make test` vs. `make test-deploy`) and complete absence of `test-offline`.** `offline/online` is not the axis separating `make test` and `make test-deploy`, and **no `test-offline` target exists**. `make test` executes `test-prepare` (keeping fast 4-OS/arch Go cross-compilation) -> `test-unit` -> `test-int` (`test-integration` alias) -> `test-e2e` (`test-e2e-system` -> `test-e2e-ui`, sharing one `-race` binary built inside `e2e` and preserving `HAERYONG_REQUIRED_TEST_STAGE="e2e"`) sequentially once for all fast, essential `!deploy` checks during routine development and Task verification. `make test-deploy` executes `test-prepare` followed sequentially by **`deploy-unit` (`unit && deploy`) -> `deploy-int` (`integration && deploy`) -> `deploy-e2e` (`deploy-e2e-system` -> `deploy-e2e-ui`)** — using per-package dry-run filtering and clean `0 enrolled` sub-layer handling while executing multi-era populated SQLite migration soak (`deploy-int`), heavy scale/soak E2E workloads (`test_f12` 2 cases + `test_search::SC16`, generating `f12.json`, `f12-http.json`, `sc20.json`, `rf07-f12.json`, and `sc16.json`), `-race` permanent single-port opaque-sandbox real-browser verification (`check_cockpit_renderer.py`), and `-race` offline Companion `desktop/readerfacade` regression — with zero overlap against `make test`. Running **both `make test` and `make test-deploy`** is mandatory at Epic/Initiative closeout (`$aquarium:epic-validator`, Epic Exit Gate) and version Release (`$aquarium:release-handler`, `$aquarium:release-qa`), enforced by `vp-8`, Epic/release gate templates, `.gaori/tester.yaml`, and a hard `exit 1` missing-report assertion in `tests/run_checks.py`.
5. **Zero quantitative timing gates and preserved product invariants.** Per `TESTING.md`, no `p95`/`p50`, hard-seconds threshold, or percentage speedup target is used as a pass/fail gate; timeouts remain hang guards only (recalibrated from measured local-SQLite runs where needed), and elapsed durations are recorded solely as informational observations. SQLite schema revision `31`, `/api/v1` and `operation-manifest.json` wire contracts, `use-haeryong` `v1.4.1`, frozen legacy `frontend/` and `desktop/` (retained until `EPIC-015`), permanent single-port opaque-sandbox renderer delivery, historical `docs/testing/*.md` records (`vp-6`, `vp-7`), and `ai.enabled: false` default remain unchanged.

Registration is planning only: no member has started, no runtime/test/build file changes in this registration pass, and AI remains off by default.

## Owner amendment 2026-12-24: EPIC-012 pinned local Dolgorae revision binding, expanded standing Agy gate approvals, and minimum-version qualification

To resolve the release-and-installation dependency cycle between [EPIC-012](epics/EPIC-012.md) (Gul `INIT-08` Gate K8), Aquarium's host installation rule (sibling tools install globally only when a released tool version is adopted by Aquarium and shipped in an Aquarium release), and post-`INIT-08` `dolgorae v0.2.1+` release scheduling, Master amended the [2026-11-28 EPIC-012 owner amendment](#owner-amendment-2026-11-28-provider-neutral-wiki-manager-through-dolgorae) as follows:

1. **Pinned local Dolgorae revision binding without premature release or global host installation.** `EPIC-012` neither installs Dolgorae onto `$PATH` / `~/.local/bin` nor requires an interim Dolgorae or Aquarium release before `TASK-012-05` begins. Instead, Haeryong's owned Dolgorae instance accepts an explicit configured binary path pointing to a `dolgorae` executable built from a pinned `dolgorae` repository commit revision. The `TASK-012-05` read-only entry preflight verifies and records: (a) the Dolgorae version output, binary path, SHA-256 digest, and pinned `dolgorae` git commit revision (or adopted release tag once Aquarium installs Dolgorae globally); (b) Dolgorae's published contract for `N1`–`N17`; and (c) Codex, Claude, and Agy driver verification together with each driver's published `minimum_version` floor.
2. **Expanded standing Agy gate approvals for real wiki-manager execution (amending `2026-11-28` Decisions 5 and 6).** Live `driver-agy-acp` protocol verification established that Agy's ACP v1 surface reports `evidence: "unverified"` for five driver gates: `network_access` (`false`), `write_scope` (`none` and `workspace_only`), `tool_surface` (contained via Dolgorae ACP permission callbacks), `config_isolation` Group 1 (`--gemini-dir` leaves workspace `.agents/hooks.json` active with `isolated: false, evidence: "unverified"` or falls back unisolated on file-backed OAuth `-32000 Auth` with `evidence: "unverified"`), and `caller MCP server attached` (launch-time forwarding via `require_mcp_attach_verification: false` with `evidence: "unverified"`). Under the Gate Rule (unobservable / `unverified` items are refused by default unless Master approves that provider for that item), Master expands the standing Agy approval to cover those five unverified driver gates in addition to the two previously approved observed-value items (`reads confined to the workspace` / `read_scope` and non-removable `provider web search tool`). When creating a session for a provider with an active owner approval on an unverified gate, Haeryong passes `required: false` for that constraint (and `require_mcp_attach_verification: false` when unverified caller MCP attach is approved) so Dolgorae creates the session and reports `effective_settings` rather than rejecting creation with `501 DRIVER_UNSUPPORTED`; Haeryong then evaluates every gate before the first turn (`config_isolation` Group 1 with `evidence: "unverified"` is evaluated as unobservable rather than an enforced/reported violation) and records each effective value and `"unverified"` evidence in the attempt audit. Non-overridable gates remain strictly enforced across Codex, Claude, and Agy: subscription authentication (`usage_billed` is always refused), qualified provider CLI version (`driver_binary.qualified == true`), observed violations (`provider_reported` or `dolgorae_enforced` values violating a gate), and post-session `exit_proof` (leader exit and empty process group required before workspace capture; never owner-approvable).
3. **Minimum-version qualification (`N15` alignment).** `N15 Binary identity` aligns with Dolgorae's `DriverCapabilities.minimum_version` (`MAJOR.MINOR.PATCH` floor; currently `codex-app` `"0.179.0"`, `claude-wire` `"2.1.356"`, `agy-acp` `"1.6.2"`) and per-session `driver_binary.{path, sha256, version, qualified}` (`version >= minimum_version`, rejecting pre-release and build suffixes) in place of historical multi-version lists.

Registration is planning only: no member has started, no runtime/test/build file changes in this amendment pass, and AI remains off by default.

## Owner amendment 2026-12-25: Standing Codex `read_scope` gate approval

During `EPIC-012` Master acceptance review, Master explicitly granted standing approval for `codex`'s `read_scope` gate (`gate_approvals.codex: ["read_scope"]`, `2026-12-25`):

1. **Rationale:** Dolgorae's `codex-app` driver reports `read_scope` as `{ value: null, evidence: "unverified" }` because Codex's `read-only` sandbox does not attest workspace-only read confinement, while `codex-app` natively satisfies all other 8 mandatory gates (subscription auth, network off, web search off, write scope none, tool surface contained/`auto_deny`, Group 1 config isolation, MCP attach verification — 14 tools at `TASK-012-07`, 15 tools post-`list_proposals` — and qualified CLI version).
2. **Default & revocation:** `ExtractDolgoraeConfig` (and the adapter default config fallback) applies `StandingCodexGateApprovals()` (`["read_scope"]`) when `ai.gate_approvals.codex` is omitted, matching the pattern established for Agy's standing approval. Owners can still revoke it per profile with explicit `ai.gate_approvals.codex: []`.
3. **Preserved non-overridable gates:** Subscription authentication (`usage_billed` always refused), qualified provider CLI version, observed violations on other gates, and post-session `exit_proof` remain strictly enforced. `ai.enabled: false` remains the default.

## Owner amendment 2026-12-25: INIT-08 adoption of Aquarium interface set v1 Rev 1.7.0 for EPIC-015

Following Master's overall acceptance and closeout of [EPIC-012](epics/EPIC-012.md#canonical-outcomes), Master authorized [EPIC-015](epics/EPIC-015.md) execution beginning with [TASK-015-05](tasks/EPIC-015/TASK-015-05.md) against the initial Gul E32-T3 local release (`v0.1.1`, commit `4294d861546ea61672fe288a2790779fab28c7a3`, `Gul.app/Contents/MacOS/gul` SHA-256 `79f818bdfd1d6302e8894ccc3a896da31d2b28a81ed4a5e7966fd08650d56b41`):

1. **Interface set pin for `EPIC-015` / `TASK-015-05`:** Adopts `"Aquarium interface set v1"`, revision `1.7.0` (incorporating Gul Rev `1.6.0` D53–D55 / I6 v2 single-gateway opaque-sandbox delivery `/r/`, `/rd/`, `/__haeryong/loader.js`, remote Draft Publish/Reject, and `!op.Remote` `403` under the [2026-12-17 owner amendment](#owner-amendment-2026-12-17-gul-single-ui-ownership-single-external-gateway-and-narrowed-epic-018-readiness), plus Gul Rev `1.7.0` D56 correlation rules) for `EPIC-015` execution and preflight verification.
2. **Scoped isolated execution authorization:** Explicitly authorizes running the pinned E32-T3 `Gul.app/Contents/MacOS/gul` release alongside an isolated Haeryong service instance strictly within private temporary scratch directories for `TASK-015-05`, with zero real host-profile mutation, zero real Tailscale/network mutation, zero Gul repository modification, and zero Haeryong surface removal.
3. **Subsequent Initiative CO remediation rebuild (`5624be70`):** During `TASK-015-05`, the initial `4294d861` release failed the `/rd/` Draft Preview `LibraryViewerChannel` handshake (`gul/frontend/src/library-viewer-shell.tsx:721`). Initiative CO subsequently approved remediation and cleanly rebuilt E32-T3 at commit `5624be704d4825805fc2e13de70053041b1e7a0c` (`Gul.app/Contents/MacOS/gul` SHA-256 `c32a0c7a23b9386f3629fb960082cdc106345b2da7aaf02dacaef7a54ba3d610`, `package-manifest.json` SHA-256 `4545849511a5d1f39b6e27642d6fb713d8c4d0c78eb341f0c9de1b7a6d9f0092`, same `"Aquarium interface set v1"` Rev `1.7.0` pin). `TASK-015-05` passed against `5624be70` (see [cockpit-real-gul-gate.md](testing/cockpit-real-gul-gate.md)); Gul-side doc sync (`gul/docs/todo/GUL-COCKPIT.md:907` still cites `4294d861`/`79f818bd...`) and Master confirmation of the `5624be70` rebuild remain tracked for `INIT-08` disposition.
4. **Preserved historical records and cross-project reference:** Historical [EPIC-014](epics/EPIC-014.md#shared-specification) and the [2026-12-03 owner amendment](#owner-amendment-2026-12-03-gul-interface-revision-and-cockpit-policy) retain their original `"Aquarium interface set v1"`, revision `1.4.0` (`057ea9ca`) citations untouched. Cross-project `INIT-08` Initiative CO Handoff `45b59a17` is recorded strictly as a non-authoritative cross-project reference; authority rests solely with Master's `2026-12-25` decision.

## Owner amendment 2026-12-26: Gul E32-T2 parity disposition and adopted E32-T3 release for EPIC-015 cutover

Following completion of [TASK-015-05](tasks/EPIC-015/TASK-015-05.md) against cleanly rebuilt Gul E32-T3 (`5624be70`) and review of Gul's `E32-T2` parity preflight, Master issued the official `EPIC-015` parity-for-retirement disposition authorizing [TASK-015-01](tasks/EPIC-015/TASK-015-01.md) through [TASK-015-04](tasks/EPIC-015/TASK-015-04.md):

1. **Official adoption of rebuilt Gul E32-T3 (`5624be70`) for `EPIC-015` cutover:** Adopts the cleanly rebuilt Gul E32-T3 release at commit `5624be704d4825805fc2e13de70053041b1e7a0c` (`Gul.app/Contents/MacOS/gul` SHA-256 `c32a0c7a23b9386f3629fb960082cdc106345b2da7aaf02dacaef7a54ba3d610`, `package-manifest.json` SHA-256 `4545849511a5d1f39b6e27642d6fb713d8c4d0c78eb341f0c9de1b7a6d9f0092`, `"Aquarium interface set v1"` Rev `1.7.0` / `I6 v2`), superseding the initial `4294d861` (`79f818bd...`) build that failed the `/rd/` Draft Preview handshake. Gul-side documentation sync (`gul/docs/todo/GUL-COCKPIT.md:907` referencing `4294d861`) remains Gul-side housekeeping and does not block `EPIC-015`.
2. **Accepted CLI/MCP/API-retained ownership for six sub-items not duplicated in Gul UI:** Master accepts that the following six sub-items remain owned by Haeryong's retained `/api/v1` HTTP/UDS endpoints, CLI, and MCP surfaces without requiring duplicate Gul UI controls as a prerequisite for trusted-web-UI retirement:
   - **`source_evidence`:** Haeryong CLI (`haeryong evidence show`, `haeryong evidence verify`, `haeryong sources observe`) and `/api/v1/versions/{id}/source-evidence*`.
   - **`complete_directory_download`:** Gul provides single-file attachment download; Haeryong retains complete result-directory download and export via CLI (`haeryong files download`, `haeryong export create`) and `GET /api/v1/versions/{id}/package`.
   - **`question`:** Haeryong CLI (`haeryong ask`) and `/api/v1/versions/{id}/questions`.
   - **`generation`:** Haeryong CLI (`haeryong generate`) and `/api/v1/generations`.
   - **Settings (`sessions`, `sources`, `backup_status`, `ai_switch`):** Gul provides retention settings; Haeryong retains sessions (`haeryong auth sessions`), approved sources (`haeryong sources approve|status|observe`), backup status and creation (`haeryong status`, `GET /api/v1/status`, `haeryong backup create|verify`), and the `ai.enabled` switch (`haeryong config plan|apply`, `/api/v1/configuration/plans`).
   - **Lifecycle (`restore`, `archive`):** Gul provides trash/purge impact plans; Haeryong retains document archive and restore via CLI (`haeryong lifecycle plan --action archive|restore` and `haeryong lifecycle commit` — distinct from `haeryong restore`, which is offline backup restore) and `/api/v1/documents/{id}/lifecycle-plans` / `/api/v1/lifecycle-plans/{id}/commit`.
3. **Satisfaction of `live_ai_populated_manager_records`:** Gul's offline AI-OFF `E32-T2` preflight recorded `live_ai_populated_manager_records` as `Indeterminate`; Master accepts that live AI wiki-manager execution and populated record semantics are satisfied by Haeryong's completed [EPIC-012](epics/EPIC-012.md#canonical-outcomes) (`d480e563` / `04bc3b0d`) 3-provider live LLM gate (`codex`, `claude`, and `agy` all `completed` + `result_saved` + `purge.confirmed: true`; `codex` cold `3/3` proposals; see [epic-012-wiki-manager-gate.md](testing/epic-012-wiki-manager-gate.md)).
4. **Unmentioned E32-T2 disclosures kept explicitly unexercised / pending confirmation:** Master's `2026-12-26` six-item `E32-T2` disposition list did not separately rule on three unexercised/absent items from Gul's `E32-T2` preflight (Reader Context stage, local `NativeReplaceDraft`, and maintenance schedule/policy settings UI), nor on `E32-T2`'s `working_tree_dirty: true` execution state. All remain honestly disclosed as unexercised / pending confirmation in the canonical [R2-04 Gul parity-for-retirement record](testing/gul-parity-record.md) rather than relabelled as verified or pre-waived. Haeryong's corresponding API/CLI surfaces (`POST /api/v1/contexts`, `PATCH /api/v1/drafts/{id}` with `action: "replace"` / `haeryong drafts replace`, and `haeryong config plan/apply` / `/api/v1/configuration/plans`) remain available, and Master's `2026-12-26` `INIT-08` execution authorization directed proceeding sequentially with `TASK-015-01..04` under the adopted Gul `5624be70` release.
5. **Scope boundary:** `TASK-015-01` removes zero product surfaces and leaves `ai.enabled: false`, schema revision `35`, the trusted web UI, Browser Connect pairing, `EPIC-017` Tailscale switch, and the frozen Companion untouched. Surface removals proceed only in ordered downstream `TASK-015-02` and `TASK-015-03`.

## Implementation checkpoint 2026-12-26: TASK-015-02 headless retirement and Option A contract pin

`TASK-015-02` (`status: "done"`, [trusted-ui-retirement.md](testing/trusted-ui-retirement.md)) retires trusted web UI serving, Browser Connect pairing, browser-only configuration keys (`network.allowed_origins`, `security.remember_device_default`, `security.pairing_expiry_seconds`), and Haeryong's `EPIC-017` Tailscale management exposure switch (`network.remote_enabled`, `network.external_base_url`, Tailscale Serve `doctor`/`launchd` hooks) at SQLite schema revision `36`, replacing browser pairing with HMAC-signed loopback local-control CLI issuance (`POST /local/v1/owner-sessions` -> `haeryong auth connect [new]`). Under Coordinator Option A, `tests/contracts/{schema,operation-manifest,response-sensitivity}.json` remain byte-identical through `TASK-015-04` to preserve Gul `E32-T3` (`5624be70`) digest pins, with three explicit transitional deltas until post-cutover Gul `E33-T1` refreshes the contract pin:

1. **Eight retired pairing operations** (`5` under `/api/v1/auth/pairings*` and `3` under `/local/v1/pairings*`) remain listed in frozen `tests/contracts/operation-manifest.json` while returning typed `404 NOT_FOUND` (TCP) / `403 FORBIDDEN` (Cockpit UDS) at runtime.
2. **New `POST /local/v1/owner-sessions`** is absent from frozen `tests/contracts/operation-manifest.json` until post-cutover refresh.
3. **Retired configuration keys** (`network.remote_enabled`, `network.external_base_url`, `network.allowed_origins`, `security.remember_device_default`, `security.pairing_expiry_seconds`) are omitted from headless configuration responses and rejected by runtime validation (`internal/application/configuration/schema.json`) while remaining listed as `required` in frozen public `tests/contracts/schema.json`.

## Implementation checkpoint 2026-12-26: TASK-015-03 Companion and web screen retirement

`TASK-015-03` (`status: "done"`, [companion-screen-retirement.md](testing/companion-screen-retirement.md)) retires the Wails Companion (`desktop/`), native reader facade, Companion origin/handoff allowances (`Haeryong-Companion-Origin`, `http://127.0.0.1:9271`, `wails://`, `wails.localhost`), unconfigured-shell top-level `/r/` redirects to retired `/documents/...` routes, Haeryong's React web screen sources, `frontend/consumable/`, and 33 legacy trusted-UI browser drivers after Gul `E32-T3` (`5624be70`) native UI parity (zero React screen-source handover under D53). Headless macOS packaging (`packaging/build_macos.py`) emits only `haeryong-<version>-darwin-arm64.tar.gz` with zero Wails/desktop/Node/Xcode dependencies, `deploy-e2e-ui` retains `check_cockpit_renderer.py --race` without `desktop/readerfacade`, port `9271` stays permanently reserved against listener/shell reuse, Option A contract pins remain byte-identical, and Haeryong retains only the single-port opaque-sandbox renderer and reproducible `haeryong-loader-v3` (`/__haeryong/loader.js`, SHA-256 `d310fd58b634eb69cff6bde91f21d364b18e3c0cd6932a8f304c9e0b2bc7f955`) verified under Node-free canonical gates and real Gul `5624be70`.

## Closeout disposition 2026-12-26: EPIC-015 overall acceptance and final closeout

Following local commits for all five ordered members of [EPIC-015](epics/EPIC-015.md#canonical-outcomes) (`777ff850`, `894529a1`, `30c3f669`, `2ccda545`, `07772043`), clean `git archive` binary build `0.2.0-epic015` (`d3fa9887ba419d8ba49bfc9bb07d060e7526e65c6a3f21a80bb2dc5902ad0adf`, SQLite schema rev `36`, `ZERO_WAILS_DESKTOP_DEPS`), uninterrupted `make test` (`17m56s`, `0 DATA RACE`) and `make test-deploy` (`52m29s`, `0 DATA RACE`), and independent Whole-Epic Validation (`e15-ee`: `PASS_WITH_QUALIFICATIONS`), Master approved `EPIC-015` closeout with three explicit dispositions:

1. **Three non-`E32-T2` surfaces confirmed CLI/API-only:** `Reader Context` (`POST /api/v1/contexts`, `GET /api/v1/contexts/{ref}`), local `NativeReplaceDraft` (`haeryong drafts replace` / `PATCH /api/v1/drafts/{id}`), and maintenance schedule/policy UI (`haeryong config plan|apply` / `/api/v1/configuration/plans`) remain Haeryong CLI/API-only alongside the six `E32-T2` CLI/API-retained items under the `2026-12-26` Owner Disposition.
2. **Headless `gul serve` AppKit-only directory import boundary accepted as disclosed limit (`T-015-04-02`):** Accepted for `EPIC-015` closeout (proved from Gul `5624be70` source + live `403` probes alongside CLI import reflection in Gul and Gul `E32-T2` injected-picker `NativeImport`); `Gul.app` AppKit directory import & file download without Companion will be verified directly in Gul `E33-T1` Scenario 4 alongside post-cutover Option A contract pin refresh.
3. **Overall `EPIC-015` closeout & sole-consumer dossier retirement:** `EPIC-015` transitions to `done`, durable outcomes promote into [EPIC-015 Canonical Outcomes](epics/EPIC-015.md#canonical-outcomes), sole-consumer `docs/todo/TODO-EPIC-014-gul-cockpit.md` is retired, `ai.enabled: false` stays default, and `git push`, Git tagging, GitHub Release publication, and global host installation remain excluded and separately authorized.
