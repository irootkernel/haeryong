---
id: "EPIC-015"
type: "epic"
title: "Trusted web UI and Browser Connect pairing retirement"
status: "done"
depends_on: ["EPIC-014","EPIC-012"]
completion_requires: ["TASK-015-05","TASK-015-01","TASK-015-02","TASK-015-03","TASK-015-04"]
---

# EPIC-015: Trusted web UI and Browser Connect pairing retirement

## Goal

Make Haeryong a headless service whose only interactive frontend is Gul. Remove
the trusted web UI served on the management listener, Browser Connect pairing,
browser-only and `EPIC-017` external Tailscale management exposure configuration,
Haeryong's own web screen sources and consumable screen bundle, and the frozen
Companion once Gul reaches native UI parity (covering `EPIC-012` surfaces). The
service, the CLI, the owned skill, local control, the single-port opaque-sandbox
renderer/loader protocol, and every stored record stay.

This Epic is breaking. It changes the released primary path, which is the local
browser on the management listener. It first verifies the assembled cockpit
profile against a real Gul shell, and it removes nothing before Gul reaches
parity.

This Epic is **Completed** under actual Master overall acceptance (`2026-12-26`) across all five ordered member commits ([TASK-015-05](../tasks/EPIC-015/TASK-015-05.md) `777ff850`, [TASK-015-01](../tasks/EPIC-015/TASK-015-01.md) `894529a1`, [TASK-015-02](../tasks/EPIC-015/TASK-015-02.md) `30c3f669`, [TASK-015-03](../tasks/EPIC-015/TASK-015-03.md) `2ccda545`, [TASK-015-04](../tasks/EPIC-015/TASK-015-04.md) `07772043`), independent Whole-Epic Validation (`e15-ee`: `PASS_WITH_QUALIFICATIONS`), and the clean `git archive` headless binary `0.2.0-epic015` (`d3fa9887...`, SQLite schema rev `36`). See [epic-015-headless-retirement-gate.md](../testing/epic-015-headless-retirement-gate.md) and [Canonical Outcomes](#canonical-outcomes); sole-consumer dossier `docs/todo/TODO-EPIC-014-gul-cockpit.md` is retired into `EPIC-014` and `EPIC-015` Canonical Outcomes.

## Detailed SOT

Temporary execution dossier `docs/todo/TODO-EPIC-014-gul-cockpit.md` has been retired at `EPIC-015` closeout after promoting its durable integration, parity, contract, and disposition records into [EPIC-014 Canonical Outcomes](EPIC-014.md#canonical-outcomes), [Canonical Outcomes](#canonical-outcomes) below, [decisions.md](../decisions.md#closeout-disposition-2026-12-26-epic-015-overall-acceptance-and-final-closeout), and [epic-015-headless-retirement-gate.md](../testing/epic-015-headless-retirement-gate.md).

## Entry gate and execution order

Complete and review [EPIC-014](EPIC-014.md) and [EPIC-012](EPIC-012.md),
including their exit gates, before implementation. Recheck the actual
predecessors and source at execution entry.
Apply the [execution protocol](../execution-protocol.md), the
[2026-11-29 owner amendment](../decisions.md#owner-amendment-2026-11-29-gul-cockpit-service-profile-and-trusted-ui-retirement),
the [2026-12-17 Gul single-UI and single-gateway amendment](../decisions.md#owner-amendment-2026-12-17-gul-single-ui-ownership-single-external-gateway-and-narrowed-epic-018-readiness),
the [2026-12-22 test-optimization amendment](../decisions.md#owner-amendment-2026-12-22-testability-seams-behavioral-test-migration-and-two-tier-verification-pipeline),
and the [2026-12-25 INIT-08 Rev 1.7.0 pin](../decisions.md#owner-amendment-2026-12-25-init-08-adoption-of-aquarium-interface-set-v1-rev-170-for-epic-015).

The approved order places this Epic last, after [EPIC-012](EPIC-012.md), whose
owner-facing surfaces must exist in Gul before Haeryong's own screens are
removed. Both predecessors are explicit in frontmatter.

TASK-015-05 runs first. It is the assembled gate run against a real Gul shell,
and under D45 it uses the Gul release that Gul's E32-T3 produces and one
recorded run. Gul verifies the delivered EPIC-014 separately in its own E21.
Before starting it, perform a read-only preflight against that release and
record the result:

- The release states which interface set version it implements, and that version
  matches the `"Aquarium interface set v1"` revision `1.7.0` (`I6 v2`) pin
  adopted for this Epic in the
  [2026-12-25 INIT-08 owner amendment](../decisions.md#owner-amendment-2026-12-25-init-08-adoption-of-aquarium-interface-set-v1-rev-170-for-epic-015)
  (building on the [2026-12-17 amendment](../decisions.md#owner-amendment-2026-12-17-gul-single-ui-ownership-single-external-gateway-and-narrowed-epic-018-readiness)
  while preserving [EPIC-014](EPIC-014.md#shared-specification)'s historical
  revision `1.4.0` citation untouched).
- It names the Haeryong delivery it was built against: the post-[EPIC-018](EPIC-018.md)
  and post-[EPIC-012](EPIC-012.md) API, schema, and operation-manifest producer
  delivery, with Gul's native UI covering the `EPIC-012` surfaces (no Haeryong
  screen-source handover required under the `2026-12-17` amendment).
- It serves a shell at a fixed local origin and implements the viewer protocol
  that Haeryong's renderer requires.
- It provides what TASK-015-05 observes: socket reads and personal-state
  writes, event resync, single-gateway remote reading and Draft Preview
  (`/r/{token}/...`, `/rd/{token}/...`, `/__haeryong/loader.js`), remote Draft
  Publish and `POST /api/v1/drafts/{id}/reject` under the
  [2026-12-17 owner amendment](../decisions.md#owner-amendment-2026-12-17-gul-single-ui-ownership-single-external-gateway-and-narrowed-epic-018-readiness)
  (with Haeryong running local-only and `op.Remote == false` operations such as
  `PATCH /api/v1/drafts/{id}`, `POST /api/v1/contexts`, `uploads`, and
  `admin_config` refused `403 FORBIDDEN`), and the principal-ended call.
- Its version, binary path and digest are identified.

Classify that preflight as **Pass** when every condition is observed, **Fail**
when the shell, the viewer protocol or an observed surface is absent or the
release names another delivery, and **Indeterminate** when the implemented
interface version cannot be established. Only a pass starts TASK-015-05. A
fixture parent is not a substitute for the Gul shell.

The Epic's removal Tasks have a second external entry condition: Gul parity.
Gul's E32 supplies this preflight. Gate K8 in Gul's roadmap opens E32 when
EPIC-012 is complete; E32-T2 records the parity preflight that this Epic
requires and hands it to Haeryong, and E32-T3 produces the Gul release this
Epic runs against. This Epic's completion is Gul's gate K9. Before starting
TASK-015-01, confirm that the E32-T2 record applies to the E32-T3 release
selected for the cutover and record the result. Parity holds when that
release provides each of the following through the cockpit profile:

- Library, search, Reader with Files and Context, Versions, links and evidence.
- Review, Revisit, Notes and reading state, with conflict handling.
- Import and download of complete result directories on the local machine.
- Drafts, and the Maintenance, question and generation surfaces behind their
  capability flags.
- The wiki-manager surfaces that EPIC-012 delivered: provider list and status,
  the gate outcome and evidence for each attempt, the owner approvals in
  force, the provider and persona selected for a run, and proposal handling.
- Settings, including sessions, sources, retention, backup status and the AI
  switch, on the local origin.
- Lifecycle changes with the impact plan shown from Haeryong.

The TASK-015-05 record is a further input to this preflight. Neither it nor a
plan establishes parity by itself: each listed area is observed in the
selected release itself.

Classify the preflight result:

- **Pass** when every listed area is observed in the selected release.
- **Fail** when an area is absent. TASK-015-01 does not start. Removing a surface
  that Gul does not yet provide is not an accepted trade.
- **Indeterminate** when the release's coverage cannot be established. Stop
  rather than inferring parity.

A fail or indeterminate result needs the specific owner decision. The preflight
reads documents and version output only. It authorizes no installation or
service startup.

## Ordered tasks

| Order | Task | Outcome area | Dependency |
| --- | --- | --- | --- |
| 1 | [TASK-015-05](../tasks/EPIC-015/TASK-015-05.md) | Verify the assembled cockpit profile with a real Gul shell | EPIC-014, EPIC-012 |
| 2 | [TASK-015-01](../tasks/EPIC-015/TASK-015-01.md) | Move browser-driven verification off the trusted web UI | TASK-015-05 |
| 3 | [TASK-015-02](../tasks/EPIC-015/TASK-015-02.md) | Remove trusted UI serving, Browser Connect pairing and browser-only configuration | TASK-015-01 |
| 4 | [TASK-015-03](../tasks/EPIC-015/TASK-015-03.md) | Retire the Companion and Haeryong web screens after Gul native UI parity | TASK-015-02 |
| 5 | [TASK-015-04](../tasks/EPIC-015/TASK-015-04.md) | Qualify the headless release and close the gate | TASK-015-03 |

TASK-015-05 keeps its stable ID although it runs first: the dependency graph,
not the number, sets the order. It moved here from EPIC-014 under D39 in
Appendix A of the shared specification.

Task count follows coherent outcomes. The Tasks own their implementation and
observable assertions; this Epic owns the assembled retirement and exit.

## Retirement contract to implement

### What is removed

- Serving the content-free shell, its routes and its assets from the management
  listener, and the embedded compiled assets.
- Browser Connect pairing for browsers, the remembered browser bearer and the
  browser sessions screen.
- Configuration that exists only for the trusted browser origin and Haeryong's
  own external management exposure, including the private management proxy
  settings and the `EPIC-017` Haeryong-hosted Tailscale ON/OFF switch (retired
  in [TASK-015-02](../tasks/EPIC-015/TASK-015-02.md) once Gul is the sole
  external gateway).
- The Companion application, its native reader facade, its archive, and
  Haeryong's own web screen sources and `frontend/consumable` screen bundle
  (retired in [TASK-015-03](../tasks/EPIC-015/TASK-015-03.md) without screen
  source handover to Gul).

### What stays

- The daemon, the library, every stored version, personal record and job.
- The `/api/v1` operations, the loopback listener for the CLI and the owned
  skill, and the cockpit socket.
- Owner bootstrap and recovery through local control and the CLI.
- Workflow grants, local authoring, backup, export and restore.
- The single-port response-enforced opaque-sandbox renderer, permanent
  reservation enforcement for historically recorded renderer origins/ports in
  the origin ledger (amended by [EPIC-017](EPIC-017.md)), and the viewer
  module.

### Verification before removal

The canonical common gate drives the trusted web UI through browser drivers and
end-to-end cases. TASK-015-01 gives every such case a new home before anything is
removed: an API-level check, a cockpit-path check with a real Gul shell, or a
recorded retirement of a case whose subject no longer exists. No case is
dropped without that record, and the gate's required coverage is restated
before Task02 starts.

### Migration

A profile created before this Epic opens without data loss. Browser device
sessions end, and their records stay as history. Removed configuration keys are
migrated or ignored with a visible notice, never silently reinterpreted. An
older client that still requests a removed route receives a typed refusal, not
a fallback page.

### Canonical statements that change at delivery

The owner amendment supersedes these statements for this Epic's scope. Each
changes with the Task that delivers the matching removal, and until then the
current documents describe current behavior:

- Inherited direction D-02, for Wails desktop and Haeryong-served private remote
  web access.
- Decision 3, Scope 1, and Decision 4-A of the 2026-11-26 owner amendment, for
  the Haeryong web viewer and the local browser as the primary release path.
  The headless binary managed by a per-user LaunchAgent stays.
- Requirement R28, which is superseded, and R29 through R32 and the
  presentation duty in R35, which are amended.
- ADR-004, which ADR-010 supersedes, and the pairing parts of ADR-005.

D-08 does not change. Haeryong adds no elevation step of its own.

## Canonical interfaces and documentation handoff

The implementing Tasks update [requirements](../requirements.md),
[authentication](../contracts/authentication.md),
[HTTP](../contracts/http-api.md), [shared schemas](../contracts/schema-registry.md),
[configuration](../contracts/configuration.md), [CLI](../contracts/cli.md),
[architecture](../architecture.md), the [UI contract](../ui/README.md),
[deployment](../operations/deployment.md), [security](../operations/security.md),
the [release checklist](../operations/release-checklist.md), the
[operator guide](../user/operator-guide.md) and
[known limitations](../operations/known-limitations.md), only for the removal
actually delivered. Preserve the unchanged Revision 4 source, original
acceptance text and every historical evidence record with its original scope.

## Exit gate

All five members and their original assertions must be done and independently
reviewed. The assembled cockpit run against a real Gul shell must have passed
before any removal. A real Gul release must be the only interactive frontend of a profile
that was created under the previous release and migrated: the owner reads,
reviews, annotates, imports and manages the library through Gul, and no request
to the management listener returns a shell page. The CLI, the owned skill,
local control, backup and restore must pass their accepted checks. Required
faults, accepted regressions, and both restated canonical verification pipelines (`make test` and mandatory closeout/release `make test-deploy` across `unit -> int -> e2e` under `EPIC-019` `vp-8`) must pass with
exact evidence applicability.

Prepare the assembled original-goal assessment and product review, then obtain
actual Master overall acceptance before the matching normal closeout. Historical
failures and unknowns remain recorded. Planning registration passes no product
gate and starts no member.

## Acceptance contribution and handoff

The member frontmatter maps existing requirements and acceptance contributions.
The verification move, the removals, the migration and the Companion
disposition are the explicit original assertions of this Epic and its Tasks.
Contribution does not certify a full inherited scenario. Evidence recorded for
the trusted web UI and the Companion stays historical and is not rewritten. Use
the [Epic gate template](../templates/epic-gate.md) for actual evidence.

A release, an installation and any network or proxy change each need their own
scoped authorization at execution time. Gul's repository owns its
implementation and schedule. Physical second-device and mobile qualification
remain outside this Epic.

## Canonical Outcomes

- **Ordered member commits (`777ff850`..`07772043`)**:
  - [TASK-015-05](../tasks/EPIC-015/TASK-015-05.md) (`777ff850b56a3e167823edefba8559a1dd0ccdb2`): real-Gul `E32-T3` (`5624be70`, `c32a0c7a...`, `"Aquarium interface set v1"` Rev `1.7.0`) assembled cockpit verification before any removal ([cockpit-real-gul-gate.md](../testing/cockpit-real-gul-gate.md)).
  - [TASK-015-01](../tasks/EPIC-015/TASK-015-01.md) (`894529a1a043a7ba3306f1756efd5330391743b0`): `R2-04` parity-for-retirement record ([gul-parity-record.md](../testing/gul-parity-record.md)), exhaustive verification inventory, UI-free moved checks (`M-01`–`M-07`) with deliberate-break proofs (`DB-01`–`DB-10`), and restated [TESTING.md](../../TESTING.md) ([verification-migration.md](../testing/verification-migration.md)).
  - [TASK-015-02](../tasks/EPIC-015/TASK-015-02.md) (`30c3f6690fc7f4182ffec571b5d3084fcc164b71`): trusted web UI shell/asset serving retired (`404 trusted_ui_retired`), Browser Connect pairing retired, browser-only & `EPIC-017` Tailscale exposure config retired at SQLite schema revision `36` (`legacy_paired` revocation retaining history, retired key cleanup + `config_migration_notice`, rev-35 staged copy upgrade), and HMAC-signed loopback `POST /local/v1/owner-sessions` (`haeryong auth connect [new]`) added ([trusted-ui-retirement.md](../testing/trusted-ui-retirement.md)).
  - [TASK-015-03](../tasks/EPIC-015/TASK-015-03.md) (`2ccda54584bd772ab0688d99336094a5eda4332d`): frozen Wails Companion (`desktop/`), native reader facade, Companion origins/handoff (`403`, port `9271` permanently reserved), Haeryong web screens, `frontend/consumable/`, and 33 legacy browser drivers retired under D53 with zero React handover; headless-only `packaging/build_macos.py`, Node-free canonical gates, and reproducible `haeryong-loader-v3` (`/__haeryong/loader.js`) retained ([companion-screen-retirement.md](../testing/companion-screen-retirement.md)).
  - [TASK-015-04](../tasks/EPIC-015/TASK-015-04.md) (`077720435e8b6bbd68694443603d644e3a2c12d7`): triple-predecessor profile migration (`v0.1.0` rev `29`, `k10-haeryong-epic018` rev `31`, `haeryong-epic012` rev `35` -> rev `36`), real Gul `5624be70` walkthrough & open-page stop/restart/restore-invalidation faults, breaking release/operator docs (`README.md`, `CHANGELOG.md`, `packaging/INSTALL.md`, `operator-guide.md`, `deployment.md`, `known-limitations.md`, `release-checklist.md`, `cli.md`), and uninterrupted `make test` (`17m56s`, `0 DATA RACE`) + `make test-deploy` (`52m29s`, `0 DATA RACE`) ([epic-015-headless-retirement-gate.md](../testing/epic-015-headless-retirement-gate.md)).
- **Clean-archive headless candidate binary & contract pins**:
  - Clean `git archive` binary (`0.2.0-epic015`, `source_revision: 077720435e8b6bbd68694443603d644e3a2c12d7`, `darwin/arm64`, `go1.27.5`, SQLite schema rev `36`, `ZERO_WAILS_DESKTOP_DEPS`): `/Volumes/RootKernel/RootKernel/aquarium-tools/.producer-packets/init08-bins/haeryong-epic015/haeryong`, SHA-256 `d3fa9887ba419d8ba49bfc9bb07d060e7526e65c6a3f21a80bb2dc5902ad0adf`.
  - Option A frozen Gul `E32-T3` (`5624be70`) contract pins (byte-identical; three transitional deltas documented for post-cutover Gul `E33-T1` contract refresh): `tests/contracts/schema.json` (`7ed7e3a166e51951c48f0f2fc1baad0cf1d136a6343cb3525cfdf14df13cd573`), `tests/contracts/operation-manifest.json` (`5d165efd4e0d42688557bfbacdb6a25afd4443282b87c16e44978f2ff91c9c90`), `tests/contracts/response-sensitivity.json` (`0925edb704cc6ae680b008ddf93ba22c900173c50bfd1976194215d173abe288`).
  - Retained viewer loader & owned skill: `haeryong-loader-v3` (`internal/webassets/dist/renderer/loader.js`, SHA-256 `d310fd58b634eb69cff6bde91f21d364b18e3c0cd6932a8f304c9e0b2bc7f955`) and `skills/use-haeryong/SKILL.md` `v1.4.1` (`25370d6479f92503354f162246f2ca8338bc5103358bbfed0ba8c61e6ea0ab22`).
- **Accepted closeout dispositions & Gul `E33-T1` handoff (`2026-12-26`)**:
  - Six `E32-T2` items (`source_evidence`, `complete_directory_download`, `question`, `generation`, Settings `sessions`/`sources`/`backup_status`/`ai_switch`, Lifecycle `archive`/`restore`) AND three non-`E32-T2` items (`Reader Context`, local `NativeReplaceDraft`, maintenance schedule/policy UI) are confirmed to remain Haeryong CLI/API/MCP-only.
  - Headless `gul serve` AppKit-only directory import boundary (`T-015-04-02`) is accepted as a disclosed qualification limit for `EPIC-015`; `Gul.app` AppKit directory import & file download without Companion will be verified directly in Gul `E33-T1` Scenario 4 alongside post-cutover Option A contract refresh.
  - Retained unqualified limits (`Gul.app` WKWebView, AppKit picker clicks, real host Tailscale, live AI calls in this gate [`ai.enabled: false`], downgrade restore with prior binaries, physical second device/mobile, sleep/wake, Linux/AMD64 runtime, and public release signing/notarization) remain disclosed in [epic-015-headless-retirement-gate.md](../testing/epic-015-headless-retirement-gate.md) and [known-limitations.md](../operations/known-limitations.md).
  - Sole-consumer temporary dossier `docs/todo/TODO-EPIC-014-gul-cockpit.md` is retired; `EPIC-015` completion opens Gul Gate K9 (`E33`).
