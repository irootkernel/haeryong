---
id: "EPIC-008"
type: "epic"
title: "Manual AI wiki maintenance"
status: "done"
depends_on: ["EPIC-007"]
completion_requires: ["TASK-008-01","TASK-008-02","TASK-008-03","TASK-008-04","TASK-008-05","TASK-008-06"]
---

# EPIC-008: Manual AI wiki maintenance

## Goal

Provide full-scope manual structural/semantic maintenance with evaluated useful relations, scoped freshness and configurable reversible overlays/proposals.

## Entry gate

Complete and review EPIC-007, including its passing exit gate, before starting this Epic. Apply the [execution protocol](../execution-protocol.md) and current [personal-tool amendment](../changes/2026-10-10-personal-tool-revision.md) and [directory-results amendment](../changes/2026-10-10-directory-results-revision.md). No task depends on an unimplemented future Epic to meet its stated exit.

## Ordered tasks

| Order | Task | Outcome area | Dependency |
| --- | --- | --- | --- |
| 1 | [TASK-008-01](../tasks/EPIC-008/TASK-008-01.md) | Implement scan inventory and deterministic structure checks | EPIC-007 |
| 2 | [TASK-008-02](../tasks/EPIC-008/TASK-008-02.md) | Implement bounded relationship/topic candidate discovery | TASK-008-01 |
| 3 | [TASK-008-03](../tasks/EPIC-008/TASK-008-03.md) | Implement region-scoped freshness assessment | TASK-008-02 |
| 4 | [TASK-008-04](../tasks/EPIC-008/TASK-008-04.md) | Implement management overlays and proposal presentation | TASK-008-03 |
| 5 | [TASK-008-05](../tasks/EPIC-008/TASK-008-05.md) | Implement conflict-safe approval, rejection and undo | TASK-008-04 |
| 6 | [TASK-008-06](../tasks/EPIC-008/TASK-008-06.md) | Implement content drafts, full report and manual-maintenance gate | TASK-008-05 |

Task IDs remain stable; use the explicit order and dependencies. Task count follows coherent outcomes, not a fixed per-Epic quota.

## Exit gate

**Manual scans report actual captured structural/semantic coverage and pass the labeled knowledge-quality corpus. Only policy-authorized overlays apply; pinned/rejected decisions and old review/provenance remain intact, and content drafts are unpublished until explicitly authorized.**

Every task listed in completion_requires must be done and reviewed under the shared definition of done. Record actual evidence with the canonical pass/fail/blocked/not_run status. Required failures or not-run checks prevent completion; a future Epic is not evidence for this exit.

## Acceptance contribution

C06, M01, M02, M03, M04, M05, M11, M12, M19. See [traceability](../testing/traceability.md) and the task-specific supplemental cases. Contribution does not certify an unexercised full scenario. Knowledge-related gates use [knowledge quality](../testing/knowledge-quality.md).

## Handoff

Validated manual pipeline, held-out relationship/freshness evaluation, current-policy application/undo tests and coverage/usage limits ready for scheduling. Use the [Epic gate template](../templates/epic-gate.md) as an index to actual artifacts and identify the exact next task.

## Canonical Outcomes

All six completed members and their original assertions form the bounded manual
maintenance delivery accepted by Master for this exact closeout. Technical
integration passed on the accepted Task05 correction at
`aaef320f018f8f5d5dfdc08cb04a648de4699fd4`; the substantive closeout assessment
and actual overall acceptance are indexed by the
[assembled manual-maintenance gate](../testing/epic-008-maintenance-gate.md).
Original evidence, negative results and qualification limits remain unchanged.
The temporary dossier's durable map is promoted here and to the existing
canonical owners; its approved last-consumer retirement removes no requirement.

| Member and original assertions | Delivered handoff and canonical evidence |
| --- | --- |
| [TASK-008-01](../tasks/EPIC-008/TASK-008-01.md), T-008-01-01–03 | Captured inventory, deterministic inspection/repair and fixed coverage: [scan inventory](../testing/scan-inventory.md) |
| [TASK-008-02](../tasks/EPIC-008/TASK-008-02.md), T-008-02-01–04 | Bounded content-grounded relationship/theme discovery and original held-out rule: [knowledge quality](../testing/knowledge-quality.md) |
| [TASK-008-03](../tasks/EPIC-008/TASK-008-03.md), T-008-03-01–04 | Exact-target scoped contributions, honest incomplete coverage and history: [freshness](../testing/region-freshness.md) |
| [TASK-008-04](../tasks/EPIC-008/TASK-008-04.md), T-008-04-01–03 | Origin-labelled separate management records and original-byte/reference/Review preservation: [overlays](../testing/management-overlays.md) |
| [TASK-008-05](../tasks/EPIC-008/TASK-008-05.md), T-008-05-01–03 | Current owner/policy guards, rejection/pins, Undo/reassessment and accepted exact-key freshness fence: [decisions](../testing/finding-decisions.md) |
| [TASK-008-06](../tasks/EPIC-008/TASK-008-06.md), T-008-06-01–04 | Unpublished finding-bound drafts, complete reports, guarded preview/Reject/Retry/Replace and separate Publish: [maintenance generation](../testing/maintenance-generation.md) |

Original Goal/Exit, Task frontmatter, assertion texts and supplemental owners
remain authoritative. [Jobs/events](../contracts/jobs-events.md),
[schema registry](../contracts/schema-registry.md), [configuration](../contracts/configuration.md),
[source access](../contracts/source-access.md), [AI adapter](../contracts/ai-adapter.md)
and [HTTP/CLI contracts](../contracts/README.md) retain runtime semantics;
[screens](../ui/screens.md) and [flows](../ui/flows.md) own user actions. The
[execution protocol](../execution-protocol.md) and [quality rules](../testing/knowledge-quality.md)
own evidence/acceptance distinctions. This map replaces no requirement and
introduces no separate policy, scheduler or deferred owner.

The gate preserves failed aggregates, controlled/genuine source classes,
unknown cleanup and physical-device limits. Future scheduling/retention and
release/install obligations remain with EPIC-009/010; preparation does not start
TASK-009-01. The approved terminal last-consumer inventory exhausted the temporary dossier;
only that dossier and its active TODO entry were retired. Historical snapshots
and the original private evidence remain in their retention custody.
