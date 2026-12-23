# EPIC-012 wiki-manager execution dossier

## Purpose and authority

This temporary execution SOT links the requirements for the sole consumer
[EPIC-012](../epics/EPIC-012.md). It owns no product requirements, identifiers,
lifecycle state or evidence verdicts. [The roadmap](../roadmap.md) and Epic/Task
frontmatter remain authoritative. Follow the [execution protocol](../execution-protocol.md),
the [2026-11-28](../decisions.md#owner-amendment-2026-11-28-provider-neutral-wiki-manager-through-dolgorae) and [2026-12-24](../decisions.md#owner-amendment-2026-12-24-epic-012-pinned-local-dolgorae-revision-binding-expanded-standing-agy-gate-approvals-and-minimum-version-qualification) owner directions
and the [requirements](../requirements.md#planned-provider-neutral-wiki-manager).

The Epic and all seven members remain planned; this dossier is no delivery or
passed gate. [EPIC-010 Canonical Outcomes](../epics/EPIC-010.md#canonical-outcomes)
retain their original qualifications. Execution rechecks EPIC-019, EPIC-018, EPIC-017,
EPIC-016 and its EPIC-014, EPIC-013, and EPIC-010 basis at their committed revisions.

## Ordered ownership and acceptance

The dependency chain is EPIC-010 -> EPIC-013 -> EPIC-014 -> EPIC-016 -> EPIC-017 -> EPIC-018 -> EPIC-019 -> EPIC-012. Within EPIC-012, execute
Task01 -> Task02 -> Task03 -> Task04 -> Task05 -> Task06 -> Task07. Each linked
Task owns its complete original observable assertion set; this map adds no
second acceptance engine.

| Owner | Required outcome and canonical handoff | Original assertions |
| --- | --- | --- |
| [Task01](../tasks/EPIC-012/TASK-012-01.md) | Provider registry, generalized attempt audit and request identity, provider status list, final-provider disclosure identity; [AI adapter](../contracts/ai-adapter.md), [schemas](../contracts/schema-registry.md), [source access](../contracts/source-access.md), [data model](../data-model.md) | T-012-01-01 through T-012-01-05 |
| [Task02](../tasks/EPIC-012/TASK-012-02.md) | Attempt-scoped tool server, cross-project document reads, proposal intake and building accepted corrections into unpublished draft candidates; [HTTP](../contracts/http-api.md), [CLI](../contracts/cli.md), [source access](../contracts/source-access.md), [architecture](../architecture.md) | T-012-02-01 through T-012-02-06 |
| [Task03](../tasks/EPIC-012/TASK-012-03.md) | Owner personas, fixed role contracts, scoped notes with backup, owner deletion and expiry; [configuration](../contracts/configuration.md), [schemas](../contracts/schema-registry.md), [data model](../data-model.md), [HTTP](../contracts/http-api.md), [CLI](../contracts/cli.md) | T-012-03-01 through T-012-03-05 |
| [Task04](../tasks/EPIC-012/TASK-012-04.md) | Manager run admission, correction and lifecycle policy categories, Archive and Trash proposals, no-auto rules; [configuration](../contracts/configuration.md), [jobs and events](../contracts/jobs-events.md), [HTTP](../contracts/http-api.md), [CLI](../contracts/cli.md) | T-012-04-01 through T-012-04-07 |
| [Task05](../tasks/EPIC-012/TASK-012-05.md) | Owned Dolgorae instance, gated session adapter, owner approvals, provider selection, direct-transport decision; [AI adapter](../contracts/ai-adapter.md), [configuration](../contracts/configuration.md), [architecture](../architecture.md) | T-012-05-01 through T-012-05-08 |
| [Task06](../tasks/EPIC-012/TASK-012-06.md) | Judgment, manager and workspace-writing sessions through the adapter, web search option, API/manifest/CLI provider and gate presentation (Gul owns native UI); [AI adapter](../contracts/ai-adapter.md), [local authoring](../contracts/local-authoring.md), [HTTP](../contracts/http-api.md), [CLI](../contracts/cli.md), [cockpit operation contract](../testing/cockpit-operation-contract.md) | T-012-06-01 through T-012-06-06 |
| [Task07](../tasks/EPIC-012/TASK-012-07.md) | Real three-provider observation, graded quality, fault and recovery composition, document truth; [knowledge quality](../testing/knowledge-quality.md), [testing profile](../testing/epic-harmony-verification-profile.md), [common test contract](../../TESTING.md) | T-012-07-01 through T-012-07-05 |
| [Epic exit](../epics/EPIC-012.md#exit-gate) | Complete member assertions and integration seams, independent original-goal assessment, actual Master overall acceptance before closeout | Epic assembled goal and exit |

## Cross-task entry and safety boundaries

Tasks 01 through 04 change Haeryong alone. They start no Dolgorae process and
make no provider call, and each is verified offline. Apart from the provider
status list, Task01 must leave every existing provider behavior and record
unchanged, because the later Tasks build
on a neutral core and not on a second code path.

Task05 starts only after the Epic's external entry preflight passes against the
selected Dolgorae build (including a `dolgorae` binary built from a pinned local
`dolgorae` repository commit revision configured via explicit binary path, with
zero global host installation). The preflight reads Dolgorae's published
contract (`minimum_version` floors and `N1`–`N17`) and version/digest output; it
installs and starts nothing. Dolgorae's interface shape is its own decision, so
Task05 maps the content listed in the
[Epic](../epics/EPIC-012.md#interface-required-from-dolgorae) onto the actual
contract and records each mapping. A missing item is a failed preflight, not a
reason to weaken a gate.

Gates are evaluated before the first turn and a refusal sends no turn. Owner
approval overrides an observed value only for the two owner-approvable items,
and may approve per-provider unobservable (`unverified`) gates (with standing
Agy approval covering both observed-value items and Agy's five unverified ACP
driver gates under the 2026-12-24 amendment). Exit proof is not such a gate: it
is read after the session ends, and an unknown exit proof prevents capture
whatever the owner approved.
A provider that cannot meet a gate through its driver is refused until the owner
decides otherwise; do not route around the driver with a direct provider run.

A session never writes to Haeryong's store. Every change is a recorded finding
under the current policy and owner decisions. Findings from an attempt that used
web search, or that ended without a final output, are never applied
automatically. No mode publishes a correction or moves a document to Trash
without an owner decision. Purge applies only to eligible Trash under the
confirmed retention settings.

Keep provider credentials, API-key variables, the tool server credential and
note bodies out of logs, events, snapshots and committed evidence. Real-provider
calls, a Dolgorae installation and service startup each need their own scoped
authorization. This dossier grants none of them, and it grants no product
implementation, staging, commit or publication.

## External dependency and open design decisions

Dolgorae's repository owns its drivers, contract and schedule. Haeryong's
interface needs are fixed in the Epic; a change to them needs an owner decision
and a matching update there.

These decisions are deliberately left to the owning Task, with the reason
recorded when made:

| Decision | Owner |
| --- | --- |
| Whether the existing direct Codex transport stays beside the Dolgorae path | Task05 |
| The provider identifier scheme that names the final model provider | Task01 |
| The exact tool list and result bounds of the manager tool server | Task02 |
| Whether personas live in effective configuration or in a dedicated resource | Task03 |
| The scope vocabulary and expiry rule of notes | Task03 |
| The names of the new policy categories and their plan impact wording | Task04 |
| The settings shape for provider selection and owner approvals | Task05 |
| Whether workspace-writing sessions reuse the profile-local authoring workspace | Task06 |

Not established at registration:

- Whether each provider's web tool only searches or also fetches arbitrary
  addresses, and whether its queries and addresses can be recorded.
- What Agy reports as its authentication mode under API-key authentication.
- The status Dolgorae gives a turn ended by a denied request.
- Any Haeryong-side verification of the provider observations listed in the
  Epic. They were reported by Dolgorae from direct provider runs.

## Verification and downstream handoff

Map every original assertion to production behavior, focused checks and
canonical documents. Required common checks use the current common contract.
Fake-daemon checks, real-provider observations and shared-client observations
keep their separate scope, and none substitutes for another. No runtime schema,
setting, route or provider support is advertised before its implementing
delivery.

No later Epic is registered. Release, installation and physical-device
qualification of this capability are not part of EPIC-012 and need their own
adopted owner.

## Closeout lifecycle

Keep this dossier current during member delivery. At final Epic closeout,
promote durable integration and handoff information to its canonical owners and
replace this Epic's Detailed SOT link with Canonical Outcomes. Inventory all
canonical consumer references before deletion. Retain the dossier while another
consumer remains non-terminal or still references it; last-consumer deletion and
TODO-index removal require the approved closeout deletion envelope and actual
Master overall acceptance. This design delivery does not retire the dossier.
