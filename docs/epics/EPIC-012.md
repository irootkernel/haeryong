---
id: "EPIC-012"
type: "epic"
title: "Provider-neutral wiki manager through Dolgorae"
status: "done"
depends_on: ["EPIC-019"]
completion_requires: ["TASK-012-01","TASK-012-02","TASK-012-03","TASK-012-04","TASK-012-05","TASK-012-06","TASK-012-07"]
---

# EPIC-012: Provider-neutral wiki manager through Dolgorae

## Goal

Add a wiki manager to Haeryong. The manager is an LLM session that maintains the
documents other agents stored: it links them forward and backward, groups them
by topic, corrects outdated content, connects related material, writes new
documents and surfaces insight across projects. Haeryong runs these sessions on
Codex, Claude and Agy through its own Dolgorae instance, and every change the
manager makes passes through Haeryong's existing proposal and policy path.

## Canonical Outcomes

- **Status:** `done` (Master overall acceptance `2026-12-25`, closeout follows commit `04bc3b0d06f2ee2e94d308385c540d77565c9ee0`).
- **Ordered member commits & remediation:**
  - `TASK-012-01` (`4ef5f2572761737b2ccfa58eab3f43eb40b5d6ce`): provider-neutral registry, rev-32 `provider_attempts.provider_id`, final-provider disclosure, status list.
  - `TASK-012-02` (`9c214baeb5eac5d15d9b4d867569c4b6058331dc`): zero-dependency stdio MCP server, cross-project non-Trash reads, proposal intake, draft builder, rev-33 tool-call audit.
  - `TASK-012-03` (`df9485f2f0e278d3563d5c2a6505a454574ad0e1`): revisioned owner personas, embedded fixed role contracts, rev-34 scoped `manager_notes`, HTTP/CLI/manifest routes under AI-OFF.
  - `TASK-012-04` (`15ebde1ed6f06fded8a7638b6737b26b34b1e6ef`): manual/scheduled manager runs, rev-35 `lifecycle_proposal` findings, policy categories (`propose` default, no auto-publish/auto-Trash), deferred settlement hard guards.
  - `TASK-012-05` (`3d8fa420b78057c8756ee08c70c7a77a1513a9ef`): owned Dolgorae supervisor, scrubbed env, `/v2` gated adapter, `minimum_version` floors, `2026-12-24` standing Agy approvals, `Pass` entry preflight.
  - `TASK-012-06` (`cce258688b8ff9aa773e3aa0bcd33caeea79eccf`): async `ManagerRunner`, loopback MCP daemon relay (`/local/v1/manager/mcp-tool`), mailbox notes, judgment/workspace-writing flows, web-search toggle, `223` operation-manifest routes.
  - `TASK-012-07` (`1e8b4ec5861e83c065087d341e8e02acebaf8b59`): real 3-provider v1 observations, independent quality grading, fault/recovery composition (incl. pending-proposal protected restore), `ExecuteManagerAttempt`, `make test` + `make test-deploy`.
  - Validation v3 `B1`/`B2` remediation (`0ea69aee731f230beb72a51df151f8945e8b908f`): active cancel forwarding to `drv.Cancel`, own-attempt `Unknown` accounting, `interrupted` restart recovery.
  - `2026-12-25` follow-up, live v2 & R4 remediation (`04bc3b0d06f2ee2e94d308385c540d77565c9ee0`): standing `codex.read_scope` approval (revocable via explicit `ai.gate_approvals.codex: []`), MCP `search` 0-hit bug fix (`complete`/`partial`), `6s` post-interrupt grace timer, closed **15-tool** MCP server (`list_proposals` + `evidence.items` schema + `decodeStrict` field diagnostics), DB-first `outcome_unknown` `kind="scan"` reconciliation (preserving `interrupted_unknown`/`unknown`) and `ErrReconciliation` pause, primary manager job `result.findings`/`overlays`/`JobFindings` aggregation, and macOS 104-byte Unix socket path fallback.
- **Exit gate (`Decision: pass`):** [epic-012-wiki-manager-gate.md](../testing/epic-012-wiki-manager-gate.md) records default-config 3-provider live v2 observations on binary SHA-256 `d480e563630b8e39a40a035f57c99126b2d1243d23dddc72992118e51a26303a` against pinned scratch `dolgorae v0.2.0` (`da6c8a62`, `3m8s`, zero temporary `gate_approvals`, all 3 providers `completed` + `result_saved` + `purge.confirmed: true`, `codex` cold `3/3` proposals + `job_result_findings: {total: 3, proposed: 3}`, `claude` & `agy` `0` duplicates via `list_proposals`), plus post-R5/R6 root-cause remediation (`ensureAttemptScanRun` direct parent binding, reverted `sqlite/scan.go` subqueries, insert-only `permissions_revisions` merge in `UpdateScanRun`, `Unit.ID` search dedup, retired doc citations, raw-string redacted `check_cockpit_renderer.py` diagnostics) verified by `make test` (`1188` Go unit + `266` pytest, `498` Go int + `137` pytest, `e2e-system` `32/32`, `e2e-ui` `4/4`, `0` `DATA RACE`) plus standalone `check_cockpit_renderer.py --race` (`passed: true`, combined `15m39s`), and `make test-deploy` (`40m27s`, `0` `DATA RACE`, 5 valid workload JSONs on post-R5 tree prior to R6 N1 insert-only `permissions_revisions` merge).
- **Whole-Epic Validation v3:** `EE.EPIC-012.continuous` returned `PASS_WITH_QUALIFICATIONS` (`0` genuine blockers) on R4 and R5; `herdr-rev-epic-012-r4` (`High 1`, `Low 4`, doc sync), `herdr-rev-epic-012-r5` (`Medium 1`, `Low 4`), and `herdr-rev-epic-012-r6` (`N1`–`N4`) findings are addressed in the remediation patch (confirming review tracked separately outside self-referential text).
- **Accepted non-blocking qualifications:** Sequential live v2 execution yielded `quality-grade-v2.json` `overall: "partial"` (`codex-default-live` cold `pass`; `claude` cold `pass` verified in v1; `claude`/`agy` verified deduplication in v2); Agy exits with `leader_exit_kind: "signal"` (`pgid_empty: "empty"`, `purge.confirmed: true`), reports `tool_count: 0` (`unverified`) despite 28–31 successful MCP calls, and runs under `2026-12-24` standing ACP approvals; Codex runs under `2026-12-25` standing `read_scope` approval with `config_isolation_group_2.isolated: false` (record-only); `ProviderCoordinator` linked-retry approval for `kind="scan"` remains outside scope; initial cancel/`SIGKILL` live fault drills ran with `0` active attempts (mid-turn cancel/restart verified offline).
- **Preserved invariants:** `ai.enabled: false` remains default (`config-default.json` and `defaults.json` unchanged); zero edits to sibling `dolgorae` repository; zero global `dolgorae` install; zero new Haeryong web UI or frozen Companion screens.
- **Downstream handoff:** [EPIC-015](EPIC-015.md) opens next (`EPIC-012 -> EPIC-015`).

## Detailed SOT

See [Canonical Outcomes](#canonical-outcomes) and [epic-012-wiki-manager-gate.md](../testing/epic-012-wiki-manager-gate.md) (sole-consumer execution dossier retired on closeout).

## Entry gate and execution order

Complete and review [EPIC-019](EPIC-019.md) (after completed [EPIC-018](EPIC-018.md#canonical-outcomes), [EPIC-017](EPIC-017.md#canonical-outcomes), [EPIC-016](EPIC-016.md#canonical-outcomes), [EPIC-014](EPIC-014.md#canonical-outcomes),
[EPIC-013](EPIC-013.md#canonical-outcomes), and [EPIC-010](EPIC-010.md#canonical-outcomes)), including their applicable exit gates,
before implementation.
[EPIC-010 Canonical Outcomes](EPIC-010.md#canonical-outcomes) and the closeout
outcomes of EPIC-013, EPIC-014, EPIC-016, EPIC-017, EPIC-018, and EPIC-019 are the preparation basis, and all original evidence and
qualification limits remain with their records. Recheck the actual predecessor
and source at execution entry. Apply the [execution protocol](../execution-protocol.md),
the [2026-11-28 owner amendment](../decisions.md#owner-amendment-2026-11-28-provider-neutral-wiki-manager-through-dolgorae),
the [2026-11-29 owner amendment](../decisions.md#owner-amendment-2026-11-29-companion-stack-diagram-authoring-guidance-and-release-metadata),
the [2026-11-29 cockpit amendment](../decisions.md#owner-amendment-2026-11-29-gul-cockpit-service-profile-and-trusted-ui-retirement),
the [2026-12-05 test-pyramid amendment](../decisions.md#owner-amendment-2026-12-05-test-pyramid-restructuring-deduplication-and-race-safe-verification-gate),
the [2026-12-16 single-port Tailscale amendment](../decisions.md#owner-amendment-2026-12-16-single-port-configurable-tailscale-runtime-actionable-diagnostics-and-complete-ui-redesign),
the [2026-12-17 Gul single-UI and narrowed EPIC-018 amendment](../decisions.md#owner-amendment-2026-12-17-gul-single-ui-ownership-single-external-gateway-and-narrowed-epic-018-readiness) (under which `EPIC-012` delivers backend HTTP `/api/v1`, CLI, configuration, schema, and `operation-manifest.json` surfaces while Gul owns all native UI screens),
the [2026-12-22 test-optimization amendment](../decisions.md#owner-amendment-2026-12-22-testability-seams-behavioral-test-migration-and-two-tier-verification-pipeline),
and the [2026-12-24 EPIC-012 deadlock-resolution amendment](../decisions.md#owner-amendment-2026-12-24-epic-012-pinned-local-dolgorae-revision-binding-expanded-standing-agy-gate-approvals-and-minimum-version-qualification).

Tasks 01 through 04 need no Dolgorae and no provider. They change Haeryong
alone and are verified offline.

Task05 has an external entry condition that frontmatter cannot express. Before
starting it, perform a read-only preflight against the selected Dolgorae build
(either an Aquarium-adopted Dolgorae release or a `dolgorae` binary built from a
pinned local `dolgorae` repository commit revision configured via explicit
binary path, without global host installation) and record the result:

- Dolgorae states that Codex, Claude and Agy are each verified through its
  drivers, with the session settings applied by the driver and reported back.
  A direct provider run outside the driver does not count.
- Its published contract provides every interface in
  [Interface required from Dolgorae](#interface-required-from-dolgorae) and
  reports each gate value with an evidence level.
- The Dolgorae version output, pinned source commit revision (when bound to a
  local repository build), binary path and SHA-256 digest are identified, and
  each driver's published minimum qualified version floor (`minimum_version`) is
  listed.

Classify the preflight result:

- **Pass** when all three conditions are observed.
- **Fail** when a required interface is absent or a driver is unverified. Task05
  does not start. A partial integration against one provider is not a
  substitute.
- **Indeterminate** when the contract or a driver's status cannot be
  established. Stop rather than inferring support.

A fail or indeterminate result needs the specific owner decision. The preflight
reads documents and version output only. It authorizes no installation, service
startup or provider call.

## Ordered tasks

| Order | Task | Outcome area | Dependency |
| --- | --- | --- | --- |
| 1 | [TASK-012-01](../tasks/EPIC-012/TASK-012-01.md) | Make provider identity and attempt audit provider-neutral | EPIC-019 |
| 2 | [TASK-012-02](../tasks/EPIC-012/TASK-012-02.md) | Add the manager tool server and proposal intake | TASK-012-01 |
| 3 | [TASK-012-03](../tasks/EPIC-012/TASK-012-03.md) | Add owner personas, the fixed role contract and scoped notes | TASK-012-02 |
| 4 | [TASK-012-04](../tasks/EPIC-012/TASK-012-04.md) | Add manager runs, lifecycle proposals and policy categories | TASK-012-03 |
| 5 | [TASK-012-05](../tasks/EPIC-012/TASK-012-05.md) | Own a Dolgorae instance and implement the gated session adapter | TASK-012-04 |
| 6 | [TASK-012-06](../tasks/EPIC-012/TASK-012-06.md) | Deliver manager and workspace-writing sessions on three providers | TASK-012-05 |
| 7 | [TASK-012-07](../tasks/EPIC-012/TASK-012-07.md) | Verify the assembled wiki-manager workflow and close the gate | TASK-012-06 |

Task count follows coherent outcomes. The Tasks own their implementation and
observable assertions; this Epic owns the assembled session contract and exit.

## Session contract to implement

### Ownership and channel

Haeryong starts one Dolgorae instance of its own, with a dedicated home and
socket inside the selected profile, and only while AI is enabled. Haeryong
controls it over Dolgorae's local HTTP and event-stream API. The stdio MCP
entry of Dolgorae is a proxy to the same daemon and is not the control channel.

Haeryong owns and stores instructions, notes and data. Dolgorae carries them
into a session and returns results. A session is short-lived, may take a few
turns, is never resumed and is purged at the end. All durable state lives in
Haeryong.

### Session inputs

| Input | Author | Channel |
| --- | --- | --- |
| Instructions | Haeryong's fixed role contract plus a persona the owner selected | Inline instruction text with a recorded digest |
| Notes | Earlier sessions, stored by Haeryong with a scope label | Dolgorae mailbox, delivered with the first turn |
| Brief | Haeryong | Turn text |
| Tools | Haeryong | A Haeryong MCP tool server that Dolgorae attaches to the session |

### Session kinds

| Kind | Use | Tools | Workspace writes |
| --- | --- | --- | --- |
| Judgment | Existing saved Q&A and bounded maintenance checks | None | None |
| Manager | Explore the wiki and propose links, topics, corrections and lifecycle changes | Haeryong tools only | None |
| Workspace-writing | Write a new document or reorganize an existing one | Haeryong tools and workspace file edits | Workspace only |

### Gate rule

Haeryong evaluates each gate from the values Dolgorae reports for the session,
before the first turn.

- **Observed and satisfied.** Proceed (`provider_reported` or `dolgorae_enforced` value meets the gate).
- **Observed and violated.** Refuse. Owner approval cannot override this.
- **Not observable (`unverified`).** Refuse by default. The owner may approve
  that provider for that item; when approved, Haeryong requests that constraint
  as `required: false` (and `require_mcp_attach_verification: false` when
  unverified caller MCP attach is approved) so Dolgorae creates the session and
  reports `effective_settings`, evaluates every gate before the first turn
  (treating `config_isolation` Group 1 with `evidence: "unverified"` as not
  observable rather than an observed violation), and proceeds while recording
  the value and `unverified` evidence.

Usage-billed API-key authentication and an unqualified provider CLI version
(`driver_binary.qualified == false`) are violations and are never
owner-approvable. Two observed values are refused by default but are
owner-approvable per provider: native tools that read outside the workspace
without approval, and a provider web search tool that cannot be removed. Under
the [2026-12-24 owner amendment](../decisions.md#owner-amendment-2026-12-24-epic-012-pinned-local-dolgorae-revision-binding-expanded-standing-agy-gate-approvals-and-minimum-version-qualification),
the owner's standing Agy approval covers both of those observed-value items and
Agy's five unverified ACP driver gates (`network_access`, `write_scope`,
`tool_surface`, `config_isolation` Group 1 under `evidence: "unverified"`, and
`caller MCP server attached` via `require_mcp_attach_verification: false`).
Under the [2026-12-25 owner amendment](../decisions.md#owner-amendment-2026-12-25-standing-codex-read_scope-gate-approval),
the owner's standing Codex approval covers `read_scope` only (revocable via
explicit `ai.gate_approvals.codex: []`), while all other 8 gates remain strictly
enforced on Codex.

Each reported value carries one of three evidence levels: the provider reported
it, Dolgorae enforces it without a provider report, or neither (`unverified`).
Haeryong stores the value and its level with the attempt.

### Gates by session kind

"Gate" follows the gate rule. "Record" means Haeryong stores the observed value
and proceeds. "Owner approval" marks the two owner-approvable items: the session
proceeds when the stated condition holds, and when it does not hold the session
is refused unless the owner approved that provider for that item. "Capture
condition" is explained below the table.

| Requirement | Judgment | Manager | Workspace-writing |
| --- | --- | --- | --- |
| Subscription authentication | Gate | Gate | Gate |
| Network off, apart from the provider's own web search tool | Gate | Gate | Gate |
| Provider web search tool absent unless the session requested it | Owner approval | Owner approval | Owner approval |
| Write scope | Gate: none | Gate: none | Gate: workspace only, no temporary directories |
| Tool surface, removed or contained | Gate: none | Gate: Haeryong tools only | Gate: Haeryong tools and workspace files |
| User hooks, plugin and connector tools and user-level MCP servers removed | Gate | Gate | Gate |
| Caller MCP server attached | Not used | Gate | Gate when used |
| Qualified provider version | Gate | Gate | Gate |
| Exit proof | Record | Record | Capture condition |
| Reads confined to the workspace | Owner approval | Owner approval | Owner approval |
| User instruction text and skill lists | Record | Record | Record |
| Read scope | Record | Record | Record |
| Non-persistent provider history | Record | Record | Record |

The tool surface gate is judged by effect. It is satisfied when native tools
outside the requested surface are removed, or when they remain but cannot write
outside the write scope, cannot run commands and cannot use the network. A
provider web search tool is judged by its own row and not by this one. The
provider shell stays off in every session kind.

Exit proof is observed only after a session ends, so it is not evaluated before
the first turn and the gate rule does not apply to it. It is a capture
condition: Haeryong captures the files of a workspace-writing session only after
the leader's exit and an empty process group are both confirmed. An unknown
exit proof means no capture, and owner approval cannot override that.

### Interface required from Dolgorae

Dolgorae chooses the wire shape. Haeryong needs the following content.

| Item | What Haeryong needs |
| --- | --- |
| N1 Effective settings | The values actually applied: working directory, write scope, read scope, network access, model, effort, authentication mode, tool surface, approval behavior with a count of denied requests, configuration isolation and binary identity, each with its evidence level |
| N2 Constraints at creation | Network off, a write scope of nothing or the workspace only without temporary directories, a restricted tool surface, and a per-session web search option that is off by default; each constraint marked required or optional |
| N3 Authentication mode | Subscription, usage-billed, login required or unknown; API-key variables removed from the provider environment |
| N4 Exit proof | Leader exit and an empty process group reported separately, with unknown for escaped descendants and for sessions recovered after a daemon restart |
| N5 Turn status | Status without the output body, for one turn and as a list; a distinct status for a turn ended by a denied request |
| N6 Purge | Removal of the session's stored prompt and output, with a confirmation |
| N7 Inline instructions | Instruction text passed by the caller with a name, and its digest returned |
| N8 Notes through the mailbox | Guaranteed delivery with the first turn, a message kind, the delivered message IDs on the turn record, opt-in mailbox tools for session output, sender attribution, and count and size limits |
| N9 Caller MCP servers | A caller-declared stdio server attached to the session, calls to it allowed without interaction, secret environment values kept out of arguments, events, logs and snapshots, and the attached servers reported |
| N10 Tool surface control | A session-level native and MCP allow list, reported as removed or contained with the remaining native tools |
| N11 Tool activity record | A durable event per tool call tied to its turn: server, tool, outcome and time; paths for native file tools; query and addresses for web search; the request for a denied call |
| N12 Workspace editing | Create and modify files inside the workspace without an approval round trip, and nothing outside it; a structured final output |
| N13 Read-only roots | Extra directories attached read-only, with the effective read scope reported; lower priority |
| N14 Error codes | Normalized codes with the native code kept |
| N15 Binary identity | Per driver, a minimum qualified version floor (`minimum_version`), and per session the observed version, path, digest and whether it satisfies the floor (`qualified`) |
| N16 Feature list | Per driver capabilities, including whether workspace files can be deleted |
| N17 Configuration isolation | User hooks, plugin and connector tools and user-level MCP servers removed, the subscription login kept, and any remaining user instruction text or skill list reported |

### Manager tools and read scope

A manager session decides what to read. Haeryong does not pre-select data for
it. Its tools return search results and exact text by region or line range, not
whole documents by default.

A manager session may read documents from every project, so it can merge and
connect knowledge across them. Trash stays excluded. Source code keeps its
per-source provider allow list, checked against the session's final model
provider.

The session never writes to Haeryong's store. Every change is a proposal that
Haeryong records as a finding and handles under the current maintenance policy
and owner decisions. The default policy is `propose`.

The existing rules stay in force: no maintenance mode publishes automatically,
and an AI finding never authorizes deletion or re-publication. A relation or
topic overlay and an Archive proposal may be applied automatically when the
owner enables that category. A text correction is at most built into an
unpublished draft candidate, and a Trash proposal is applied only by an owner
decision.

### Editing paths

- **Small corrections.** The session names the document, the page and the exact
  text to replace. Haeryong builds a draft candidate from the base version, and it
  becomes a new immutable version of the same document when the owner publishes
  it. The session writes no files.
- **New documents and large reorganizations.** A workspace-writing session
  produces a complete result directory. For a reorganization, Haeryong fills
  the workspace with the existing version, and the session changes only the
  files it needs to with the provider's file edit tool. File contents come
  through Haeryong's tools, so a provider without a native read tool can still
  edit. The session lists the paths to remove in its structured final output,
  and Haeryong leaves them out of the new version. Deletion by the provider is
  not required.

Both paths produce a draft candidate through the existing draft engine. Neither
publishes automatically, edits final object bytes or transfers personal Review.

### Outdated documents

| Situation | Manager action |
| --- | --- |
| Part of the content is outdated | Propose a correction, which becomes a new version when the owner publishes it |
| The content was true when written but is no longer current guidance | Propose Archive and link the current document |
| The content is wrong, duplicated or fully replaced | Propose Trash |

Lifecycle proposals use the existing Archive, Trash and restore path with its
impact plan. Timed deletion uses the existing retention period and purge
enablement. Purge applies only to eligible Trash and never to active content
because a model called it outdated.

### Personas, role contract and notes

The role contract is fixed per session kind and released with Haeryong. It
states the tool rules, the output format, that notes are reference material and
that pre-existing user configuration is to be ignored. The owner may author
several personas and assign more than one to a project; a run names the persona
or uses the project default. A persona may select driver, model and effort. No
tool lets a session create or change a persona or a role contract.

Haeryong stores notes with a scope label: one project, several projects, the
whole library or a topic. A note is a handoff or temporary reference for a
later session. It is not an instruction, not citable evidence and not part of
search or the Reader. Delivered notes are bound into the request identity.

### Web search

A provider's own web search tool is off by default and is enabled per session
when the run or persona asks for it. Queries and accessed addresses are
recorded. Changes from a session that used web search stay proposals and are
never applied automatically. Where the tool cannot be removed, it is recorded
as present and the provider needs the owner approval described in the gate
rule.

### Turns without output

A provider may end a turn without a final answer after a request was denied.
Haeryong treats that as a turn without output and sends one follow-up turn. If
the follow-up also produces no output, the attempt is recorded as failed without
output. Proposals such an attempt already recorded are held and never applied
automatically.

### Provider observations at planning time

Dolgorae reported these observations from direct provider runs on 2026-11-28
with Codex CLI 0.172.0, Claude Code 2.1.332 and Agy 1.5.19. Haeryong has not
verified them, and the drivers did not yet apply these settings. They are
planning inputs that Task05 and Task07 recheck.

- Codex keeps the user's global instruction file and skill list after isolation.
  It has no native read tool once the shell is removed, and its patch tool
  creates, modifies and deletes workspace files.
- Claude isolates completely, limits native tools to an exact list and allows a
  named MCP tool without a prompt.
- Agy isolates with a separate configuration directory. Its web search cannot be
  removed. A denied request ends its turn without a final answer while the
  session stays usable.
- A caller-declared MCP server runs outside the provider sandbox on all three.

### Reuse of accepted mechanisms

Reuse the provider attempt accounting and reconciliation, the maintenance
findings, owner decisions, relation and topic overlays, the draft engine and
guarded publication, schedules, budgets and stop fences, lifecycle impact
plans, retention execution and source capture. Do not add a second proposal
engine, a second policy evaluator or a second job runner.

## Canonical interfaces and documentation handoff

The implementing Tasks update the [AI adapter](../contracts/ai-adapter.md),
[configuration](../contracts/configuration.md),
[shared schemas](../contracts/schema-registry.md),
[HTTP](../contracts/http-api.md), [CLI](../contracts/cli.md),
[source access](../contracts/source-access.md),
[jobs and events](../contracts/jobs-events.md),
[architecture](../architecture.md), [data model](../data-model.md),
the cockpit operation manifest (`tests/contracts/operation-manifest.json` and [cockpit operation contract](../testing/cockpit-operation-contract.md) for Gul-native UI consumption without adding new Haeryong web or Companion UI screens), and the
[operator guide](../user/operator-guide.md) and
[known limitations](../operations/known-limitations.md), only for the
capability actually delivered. This plan does not make those future fields,
routes or settings current. Statements the owner amendment supersedes change
with the delivering Task. Preserve the unchanged Revision 4 source and original
acceptance text.

## Exit gate

All seven members and their original assertions must be done and independently
reviewed. The assembled workflow must run a real manager session on each of
Codex, Claude and Agy through Dolgorae, or record that provider's refusal with
the exact gate evidence. A refusal is a recorded outcome, not a pass for that
provider. Proposals must respect the current policy and owner decisions, exact
historical versions and references must survive every edit path, and the
predeclared knowledge-quality criteria must be met on a real corpus. Required
faults, accepted regressions, and both canonical verification pipelines (`make test` and mandatory closeout `make test-deploy` across `unit -> int -> e2e` with all required workload JSON artifacts under `EPIC-019` `vp-8`) must pass with exact evidence
applicability. No fake daemon, fixture or direct provider run substitutes for
the actual driver observation.

Prepare the assembled original-goal assessment and product review, then obtain
actual Master overall acceptance before the matching normal closeout. Historical
failures and unknowns remain recorded. Planning registration passes no product
gate and starts no member.

## Acceptance contribution and handoff

The member frontmatter maps existing requirements and acceptance contributions.
The provider-neutral, session, gate, persona, note and manager obligations are
the explicit original assertions of this Epic and its Tasks. Contribution does
not certify a full inherited scenario or reopen accepted predecessor gates. Use
[knowledge quality](../testing/knowledge-quality.md) and the
[Epic gate template](../templates/epic-gate.md) for actual evidence.

Real-provider calls, a Dolgorae installation and service startup each need their
own scoped authorization at execution time. Dolgorae's repository owns its
implementation, schedule and driver verification; this Epic owns only what
Haeryong requires and builds.
