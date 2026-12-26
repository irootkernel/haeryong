---
id: "EPIC-014"
type: "epic"
title: "Cockpit service profile for Gul"
status: "done"
depends_on: ["EPIC-013"]
completion_requires: ["TASK-014-01","TASK-014-02","TASK-014-03","TASK-014-04","TASK-014-05"]
---

# EPIC-014: Cockpit service profile for Gul

## Goal

Let Gul, the planned single Aquarium frontend, use Haeryong as a headless
knowledge service. Gul reaches the service over a local Unix socket as the
owner's cockpit, reads and changes the library through the existing `/api/v1`
operations, and shows imported content inside Haeryong's isolated renderer with
Gul's shell as the parent. Haeryong keeps its data, its rules, its jobs and the
renderer.

This Epic is additive. The trusted web UI on the management listener, Browser
Connect pairing, the CLI, the owned skill and the Companion keep working
unchanged. [EPIC-015](EPIC-015.md) owns their later retirement.

TASK-014-01 through TASK-014-05 are complete (`7491800`, `ec4b233`, `6d302d2`,
`4bab904`, `93391df`), delivering the complete offline Gul cockpit service profile
(contracts, ADR-010, operation manifest, owner-only Unix socket listener,
cockpit principal, discovery routes, SQLite rev 30 client-context audit and
rev 31 `context_refs` storage, renderer shell-origin registry, `content_origins`
publication, principal-ended close, host client transport seam, reproducible
consumable screen/viewer build `1.0.0` at `frontend/consumable/`, pure-Go §7.3
Git/path ref derivation, exact-match context-ref filters, owned skill `1.4.0`,
and the assembled offline Epic gate and Gul Gate K2 producer delivery record).
This closeout is completed under actual Master overall acceptance on 2026-12-03; AI remains off
by default and the shared execution dossier `docs/todo/TODO-EPIC-014-gul-cockpit.md`
was retained for [EPIC-015](EPIC-015.md#canonical-outcomes) and retired upon its closeout.

## Detailed SOT

Historical execution dossier `docs/todo/TODO-EPIC-014-gul-cockpit.md` linked the
canonical owners, original Task assertions, open design decisions and the
external Gul dependency for this Epic and for EPIC-015; it was retired at
`EPIC-015` closeout into [Canonical Outcomes](#canonical-outcomes) and
[EPIC-015 Canonical Outcomes](EPIC-015.md#canonical-outcomes).

## Shared specification

The cross-tool interfaces are defined outside this repository:

- Repository: Gul (`irootkernel/gul`)
- Document: `docs/aquarium-interfaces/README.md`
- Version: "Aquarium interface set v1", revision 1.4.0
- Commit: `057ea9ca09c8bb7669deb51ec293d7725afe6006`

That document is normative for the shared shapes I1 through I7. This Epic owns
only what Haeryong implements and how its existing contracts map onto them.
TASK-014-01 records the mapping in Haeryong's own contracts. A later interface
version needs an owner decision before a Task adopts it.

## Entry gate and execution order

Complete and review [EPIC-013](EPIC-013.md) (after completed [EPIC-010](EPIC-010.md)),
including their applicable exit gates, before implementation.
[EPIC-010 Canonical Outcomes](EPIC-010.md#canonical-outcomes) and EPIC-013's
closeout outcomes are the preparation basis, and all original evidence and
qualification limits remain with their records. Recheck the actual predecessor and source at
execution entry. Apply the [execution protocol](../execution-protocol.md) and
the [2026-11-29 owner amendment](../decisions.md#owner-amendment-2026-11-29-gul-cockpit-service-profile-and-trusted-ui-retirement).

The approved order runs this Epic after EPIC-013 and before
[EPIC-012](EPIC-012.md), so the owner-facing surfaces that EPIC-012 adds are
built once against the cockpit profile.

All five Tasks change Haeryong alone and are verified offline without a Gul
process. The Epic closes on these deliverables and does not wait for Gul.

Gul builds its Library, its viewer and its remote reading against Haeryong's
delivered profile:

- TASK-014-05, the last member, records the producer delivery with the Epic
  gate record: the Haeryong revision, the machine contract digest, the
  manifest and error table, and the version and digest of the consumable screen
  and viewer build.
- Gate K2 in Gul's roadmap opens when this Epic is delivered, and Gul
  integrates and verifies that recorded delivery in its own E21 (D39). Gul's
  roadmap is the authority for those names. The fixture shell behind the
  record is not a Gul observation.
- The assembled run against a real Gul shell is not part of this Epic. Under
  D39 in Appendix A of the shared specification it is
  [TASK-015-05](../tasks/EPIC-015/TASK-015-05.md), the first Task of
  [EPIC-015](EPIC-015.md). Under D45 it runs inside EPIC-015 against the Gul
  release that Gul's E32-T3 produces; no Gul E21 Task pairs with it.
- [EPIC-012](EPIC-012.md) follows this Epic's exit gate and therefore does not
  wait for Gul.
- Gul parity for retirement is a separate, later gate that EPIC-015 owns.

## Ordered tasks

| Order | Task | Outcome area | Dependency |
| --- | --- | --- | --- |
| 1 | [TASK-014-01](../tasks/EPIC-014/TASK-014-01.md) | Amend the contracts and ADRs and publish the operation manifest | EPIC-013 |
| 2 | [TASK-014-02](../tasks/EPIC-014/TASK-014-02.md) | Add the socket listener, the cockpit principal and client-context audit | TASK-014-01 |
| 3 | [TASK-014-03](../tasks/EPIC-014/TASK-014-03.md) | Add the renderer shell-origin registry and principal-ended close | TASK-014-02 |
| 4 | [TASK-014-04](../tasks/EPIC-014/TASK-014-04.md) | Add a third client transport and a consumable screen build | TASK-014-03 |
| 5 | [TASK-014-05](../tasks/EPIC-014/TASK-014-05.md) | Record correlation context refs | TASK-014-04 |

Task count follows coherent outcomes. The Tasks own their implementation and
observable assertions; this Epic owns the assembled service profile and exit.

## Service profile to implement

### Transport and discovery

Haeryong adds a Unix domain socket listener inside the selected profile. The
socket and its directory are readable and writable by the owner only. The
server accepts a connection only when the peer's user ID equals its own. The
socket serves the same `/api/v1` handler stack as the loopback listener, plus
two discovery routes:

| Route | Content |
| --- | --- |
| `GET /aquarium/v1/describe` | Tool name and version, the peer check mode, the API base, the declared native envelope with the contract kind and digest, the manifest location, the event sources, capabilities and `content_origins` |
| `GET /aquarium/v1/operations` | The operation manifest and the static error table |

The loopback listener, its Host and Origin checks and the `/local/v1` local
control stay as they are. Local control is not served on the socket. A socket
request carries the literal Host `localhost`, and the loopback listener's
port-bound Host allowlist is not applied to the socket.

### Native envelope

Haeryong keeps its v1 envelope. Success is `{data, request_id}`, a list uses
`data.items` with a nullable `data.next_cursor`, and an error is
`{error: {code, message, retryable, details}, request_id}`. The describe
document declares this envelope and the digest of the machine contract, and Gul
maps it. No `/api/v2` is planned.

Content has no byte, count or depth cap. Uploads, downloads and context are
streamed, and range and upload headers pass through unchanged. Paging bounds
apply to JSON lists only.

### Operation classes

Every operation the socket serves has exactly one manifest entry.

| Class | Haeryong operations |
| --- | --- |
| `read` | Every `GET` and `HEAD` in the endpoint catalog, including events and operation receipts |
| `read` with a streamed response | File, package, context, draft file, answer and citation streams |
| `action` | Review, Revisit, reading and page positions, reader preference, note create and edit, contexts, render-session open, renew and close, source-evidence verification, uploads and imports, draft replace and publish, finding decisions, overlay undo, topic assignments, job cancel |
| `action` that spends AI subscription | Generation, question, scan, job resume and draft retry requests |
| `destructive` | Note delete, lifecycle plan commit for trash and purge, session revoke |
| `admin_config` | Configuration plans and commits, project registration, source observation, index rebuild, retention clock reconcile |
| `local_only` | Everything under `/local/v1`, and CLI commands that take a host path |

TASK-014-01 records these refinements to the original class table in the
[operation contract](../testing/cockpit-operation-contract.md):

- Gul §5.2 governs the Mac-local `GET/HEAD /api/v1/providers` exception.
  An authenticated active probe can use the provider network, so its class
  is `read_with_effect`.
- The cockpit principal ceiling keeps `/api/v1/auth/pairings` and its
  subroutes `local_only`.
- `PUT /api/v1/versions/{id}/reader-preference` belongs to the remote
  reading-positions actions. `POST /api/v1/documents/{id}/lifecycle-plans`
  creates the plan required to confirm a remote trash or purge commit.

Render-session open is an action. The first open of a version reserves its
renderer origin permanently, so a client must never prefetch it.

The manifest uses the entry fields of the shared specification. Per operation
it carries the idempotency mode (required key, natural identity, optional key
or none) with its outcome lookup, the named preconditions, the two-step
plan-and-commit link for lifecycle and configuration changes, the capability
flag the operation requires, the cost marker for operations that dispatch a
provider, the blocking marker for the event stream, the body and response
modes, the header allowlists, and the principal-bound and principal-end markers
for render sessions.

Remote eligibility is set for each operation separately. No operation inherits
it from its class, and [Remote scope](#remote-scope) lists the approved set.

The error table is static. It lists each registered code with its HTTP status,
an action class from the shared vocabulary and whether it is retryable, and
that flag agrees with the flag in the error body. Error responses keep their
current shape. [R3-10](../contracts/schema-registry.md#r3-10-error-branch-audit)
records literal equality for single-branch HTTP codes and conservative
static reconciliation for pre-existing retryable or HTTP-status variants.

### Cockpit principal

A connection accepted on the socket acts as the library's owner principal. It
uses the same `principal_id`, so Review, Notes, reading state and operation
receipts stay under the one owner. It is not a device session and holds no
bearer.

The cockpit principal has a class ceiling. It can invoke only operations the
manifest marks as routed. It cannot reach local control, approve a pairing,
issue a workflow grant, run backup, export or restore, or stop the service. It
also cannot create, commit or replay a configuration plan that changes the
shell-origin registry, as [the renderer section](#renderer-with-guls-shell-as-parent)
states.

An application-managed restore invalidates the cockpit's delivery sessions and
event cursors in the same way it invalidates device sessions today.

Until this Epic delivers, Gul's first read-only Library may use the interim
path that exists today: Gul pairs once as an owner device on the loopback
listener and holds a revocable owner bearer. That path needs no Haeryong change.
The bearer is a full owner credential, not a reduced one, and Haeryong cannot
cap it. Under the shared specification Gul uses it only for the registered
read-only Library operations on the one registered loopback endpoint, and the
cockpit principal on the socket replaces it for Gul. Pairing itself stays
available to other clients until EPIC-015.

### Client context

Gul sends client-context headers on each call. Haeryong treats the audit
headers as advisory: the client, the actor, the principal reference, the
request ID, the declared origin and the declared authentication strength. It
records them in its audit trail and takes no authorization decision from them.
A request without these headers is a local host request. Gul alone enforces
remote origin rules and step-up, and Haeryong keeps its own plan-and-confirm
flow for consequential changes.

Header values are bounded as the shared specification states. A value outside
its bound is not recorded, and no header value enters a log line unescaped.

Two headers carry function instead of audit. `Aquarium-Passive-Read: 1` is
accepted with the same validation and effect as `Haeryong-Passive-Read: 1`,
and both stay valid. `Aquarium-Shell-Origin` is checked against the
shell-origin registry described below.

### Renderer with Gul's shell as parent

Haeryong keeps the renderer and its isolation rules. Three things change.

- **Shell-origin registry.** The owner registers the exact origins of Gul's
  shell in Haeryong's configuration, through a local configuration plan. Gul
  cannot register itself. A plan that changes a shell origin or its route
  template is outside the cockpit ceiling: the socket refuses to create it,
  to commit it and to replay it, including a plan prepared through another
  transport. The owner makes that change through Haeryong's own local path,
  which is the CLI or Haeryong's own shell. Other configuration plans stay
  routable from the local origin.
- **Handoff and redirect.** A request names its shell with
  `Aquarium-Shell-Origin`. Haeryong accepts the value only when it is in the
  registry. The one-use handoff then accepts that origin as its parent, and a
  top-level navigation of a renderer page moves the tab to the registered
  shell's reader route.
- **Content origins.** The describe document lists the renderer origins a shell
  may frame: the local pool, mapping upstreams and remote mapping origins.
  Haeryong documents how a change to that set is signalled.

Remote reading stays per version. A version with a configured private mapping
renders in its mapped origin with Gul's shell as the parent. A version without
one keeps the existing inert fallback: metadata, search, personal state and
attachment download, with no page view. A Gul-published origin family is
deferred and needs its own owner decision.

A delivery session records the principal reference that opened it. When Gul
reports that a principal ended, Haeryong closes every delivery session that
principal opened. A delivery session also keeps its renewable lease, so a lost
end signal ends it without a call.

These invariants do not change:

- A renderer origin never equals a shell origin or the management origin.
- No owner bearer and no Gul credential enters a frame, a URL or a message.
- A renderer origin is never reassigned to another version.
- Host controls stay outside the frame.
- The only channel between a shell and a page is the existing sender-bound
  reader-context channel. No general-purpose bridge is added.

### Shared screens for Gul

Haeryong's screens depend on the `HaeryongClient` interface, which has an HTTP
and a native implementation. This Epic adds a seam for a third transport that a
host application supplies, and a consumable build of the screens and the viewer
pinned to a Haeryong release. Gul mounts the screens through its own transport.

Haeryong owns the screens until EPIC-015 closes. It keeps the viewer module and
the renderer loader permanently, because isolation belongs to the content
owner. The canonical gates stay Node-free.

### Correlation context refs

Haeryong records bounded `context_refs` on imports, versions and jobs and
returns them in JSON. The rules follow the shared specification:

- Native forms are `aq:haeryong:document:<uuid>`, `aq:haeryong:version:<uuid>`,
  `aq:haeryong:job:<uuid>`, `aq:haeryong:draft:<uuid>` and
  `aq:haeryong:question:<uuid>`. Page paths and region IDs are not refs.
- At most 16 refs per record, 256 bytes per ref and 4 KiB for the serialized
  ambient variable.
- Explicit refs come first, then ambient refs, de-duplicated. A malformed
  explicit ref, or more than 16 explicit refs, fails the command before any
  effect.
- An unparseable `AQUARIUM_CONTEXT`, or one whose `v` is not `1`, is ignored as
  a whole. Each invalid ambient ref is dropped individually, and so are ambient
  refs beyond the sixteenth slot. In every ambient case the command proceeds
  and reports exactly one diagnostic.
- A request field for refs is gated by a capability flag, because Haeryong's
  request bodies are closed.
- Only a short-lived CLI invocation reads `AQUARIUM_CONTEXT`. The daemon never
  reads it and removes it from the environment of every child it starts.
- A ref never enters an idempotency key, a deduplication digest, a content or
  source identity digest, or a model prompt. On replay the first recorded value
  wins.
- A project is named by `aq:git:repo:<sha256>` over the canonical absolute path
  of the Git common directory, computed exactly as the shared specification
  defines. A raw path is never a ref.

Refs are attribution hints. They grant no authority, and Haeryong validates a
foreign ref only against the grammar.

### Remote scope

The manifest marks which operations Gul may route from a remote browser:

- From the start: reads, Review, Revisit, Notes, reading positions, render
  sessions and job cancel.
- Later: imports and uploads, draft publish and finding decisions. The shared
  specification's first-release remote scope is a ceiling that a manifest
  cannot widen. Each enters only by Master's decision and a revision of that
  scope, followed by the matching manifest change.
- Operations that spend AI subscription: only while `ai.enabled` is true and
  Master allows it.
- Destructive operations: note delete and the lifecycle commits for trash and
  purge are remote-eligible, and Gul requires its step-up. Session revoke is
  not remote-eligible and stays on the local origin.
- `admin_config`: local origin only. A commit can restart the daemon or change
  exposure. Gul forwards a plan and its commit only after the user confirms
  with step-up on the Mac, and Haeryong carries the change out itself. Gul
  manages no Haeryong process.

### Gul E21 router handoff

- Gate remote lifecycle commit on the returned `plan_id` and its server-returned
  `operation`. Forward only trash or purge through that remote flow after Gul
  step-up. Display the actual `impact` and commit only the plan the user saw.
- Keep `admin_config` plan and commit Mac-local, using the corresponding
  manifest confirm link, server-returned impact and step-up. The implementing
  service retains the cockpit ceiling, including its shell-origin refusal.
- Enable remote provider spending only when the manifest marks the operation
  remote, `features.ai` is present and Master's Mac-local Settings permission is
  on. The setting defaults to `false`. The pinned router currently refuses
  `cost: "provider"` remotely. E21 owns this narrower, explicit opt-in.

### Reuse of accepted mechanisms

Reuse the existing handler stack, authorization checks, operation receipts,
preconditions, event stream, renderer delivery sessions, origin ledger and
configuration plan flow. Do not add a second API, a second receipt namespace, a
second configuration writer or a second renderer.

## Canonical interfaces and documentation handoff

The implementing Tasks update [authentication](../contracts/authentication.md),
[HTTP](../contracts/http-api.md), [shared schemas](../contracts/schema-registry.md),
[configuration](../contracts/configuration.md),
[viewer protocol](../contracts/viewer-protocol.md),
[jobs and events](../contracts/jobs-events.md), [CLI](../contracts/cli.md),
[architecture](../architecture.md), [data model](../data-model.md),
[security](../operations/security.md), [deployment](../operations/deployment.md),
the [operator guide](../user/operator-guide.md) and
[known limitations](../operations/known-limitations.md), only for the capability
actually delivered. TASK-014-01 writes ADR-010 and the amendments to ADR-001,
ADR-005 and ADR-006. This plan does not make those future routes, fields or
settings current. Statements the owner amendment supersedes change with the
delivering Task. Preserve the unchanged Revision 4 source and original
acceptance text.

## Exit gate

All five members and their original assertions must be done and independently
reviewed, and TASK-014-05 must record the producer delivery. The assembled profile must
pass offline over a real socket with the reference host transport and a
fixture shell labelled as a fixture: discovery, reads, personal-state writes
with receipts and preconditions, events with resync, and a rendered multi-page
version with the fixture shell as the parent on a local origin and on a
configured private mapping. The existing trusted web UI, pairing, CLI and
Companion paths must pass their accepted checks unchanged. Required faults,
accepted regressions and common checks must pass with exact evidence
applicability.

This gate makes no Gul observation. A fixture parent, a fake client or a direct
browser run against Haeryong's own shell is not a Gul observation, and the
actual Gul observation belongs to TASK-015-05.

Prepare the assembled original-goal assessment and product review, then obtain
actual Master overall acceptance before the matching normal closeout. Historical
failures and unknowns remain recorded. Planning registration passes no product
gate and starts no member.

## Acceptance contribution and handoff

The member frontmatter maps existing requirements and acceptance contributions.
The socket, principal, manifest, shell-origin, transport and context-ref
obligations are the explicit original assertions of this Epic and its Tasks.
Contribution does not certify a full inherited scenario or reopen accepted
predecessor gates. The accepted G-AUTH and G-VIEW evidence and the EPIC-003 and
EPIC-007 browser observations are bound to Haeryong's own shell and do not
transfer to Gul's shell. Use the [Epic gate template](../templates/epic-gate.md)
for actual evidence.

A Gul installation, service startup and any network or proxy change each need
their own scoped authorization at execution time. Gul's repository owns its
implementation, schedule and the shared specification; this Epic owns only what
Haeryong provides. Physical second-device and mobile qualification remain
outside this Epic.

## Canonical Outcomes

- **Member commits (`fd7823b..93391df`)**:
  - [TASK-014-01](../tasks/EPIC-014/TASK-014-01.md) (`74918007261869b7d07c3f8d1a468ba096298783`): contracts, ADR-010, operation manifest (`cost: "provider"`, `requires: "features.ai"`, static `errors[]`), and `response-sensitivity.json` (`unlisted: deny`).
  - [TASK-014-02](../tasks/EPIC-014/TASK-014-02.md) (`ec4b23361134305d4b819a00d88fdd50f9db8b91`): owner-only Unix socket listener, cockpit principal, `/aquarium/v1/describe` and `/aquarium/v1/operations`, joint receipt namespace, and SQLite rev 30 client-context audit.
  - [TASK-014-03](../tasks/EPIC-014/TASK-014-03.md) (`6d302d2fcede314998305dbbcfda9a28f430df4a`): renderer shell-origin registry, `content_origins` publication, origin ledger, and `principal-ended` close.
  - [TASK-014-04](../tasks/EPIC-014/TASK-014-04.md) (`4bab904f6b8634a73201867157b8a30308bc5b3f`): `HostHaeryongClient` seam and reproducible consumable screen/viewer build `1.0.0` at `frontend/consumable/`.
  - [TASK-014-05](../tasks/EPIC-014/TASK-014-05.md) (`93391dff79d65f6f696c8c6758d0d7abbe864d09`): SQLite rev 31 `context_refs`, bounded explicit/ambient merge, daemon/child env scrubbing, pure-Go §7.3 Git/path ref derivation, exact-match filters, owned skill `1.4.0`, and the assembled offline gate.
- **Gul Gate K2 producer delivery** (independently reproduced from `93391dff79d65f6f696c8c6758d0d7abbe864d09`, recorded in [epic-014-cockpit-gate.md](../testing/epic-014-cockpit-gate.md#gul-gate-k2-producer-delivery)):
  - Haeryong Git revision: `93391dff79d65f6f696c8c6758d0d7abbe864d09`
  - R1-19 machine contract digest (`tests/contracts/schema.json`): `sha256:d1123e440f7d380ed75114e5de1ed77ecc53314c0887bd4706f9498f900af03f`
  - Operation manifest & static error table digest (`tests/contracts/operation-manifest.json`): `sha256:cc9dfc8a3bbbeb0c784b2165828277b5689ad09e49fe97183bebbb92c9ba996c`
  - Consumable screen & viewer build: `frontend/consumable/`, version `1.0.0`, `build_sha256` `sha256:c299906fed2f448ed40a9fbd5bdfc72de2d1f58e35a22b815caf55327fca5a03`, `interface_sha256` `sha256:3290fd084e869ff19dfd7843b3ddbd830de1a249957c45783c6bab9ad676a736`
- **Retained boundaries**: Trusted web UI, Browser Connect pairing, CLI, owned skill `1.4.0` and frozen Companion remain additive and regression-free; AI remains off by default; Node-free canonical gates remain preserved; actual Gul observation remains outside `EPIC-014` under [TASK-015-05](../tasks/EPIC-015/TASK-015-05.md); and `docs/todo/TODO-EPIC-014-gul-cockpit.md` was retained for [EPIC-015](EPIC-015.md#canonical-outcomes) and retired at `EPIC-015` closeout.
