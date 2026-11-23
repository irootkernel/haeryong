---
id: "EPIC-009"
type: "epic"
title: "Periodic operation and configurable retention"
status: "in_progress"
depends_on: ["EPIC-011"]
completion_requires: ["TASK-009-01","TASK-009-02","TASK-009-03","TASK-009-04","TASK-009-05","TASK-009-06"]
---

# EPIC-009: Periodic operation and configurable retention

## Detailed SOT

- [EPIC-009 execution dossier](../todo/TODO-EPIC-009-execution.md)

## Goal

Automate the already validated manual work path with persistent schedules, bounded attempts, current-policy enforcement and owner-confirmed retention.

## Entry gate

Complete and review EPIC-011, including its passing exit gate and normal handoff, before starting this Epic. EPIC-008's accepted manual-maintenance delivery remains the transitive foundation; EPIC-011 adds the owner-selected authoring/revision prerequisite without rewriting that accepted gate. Apply the [execution protocol](../execution-protocol.md) and current [personal-tool amendment](../changes/2026-10-10-personal-tool-revision.md) and [directory-results amendment](../changes/2026-10-10-directory-results-revision.md). No task depends on an unimplemented future Epic to meet its stated exit.

## Ordered tasks

| Order | Task | Outcome area | Dependency |
| --- | --- | --- | --- |
| 1 | [TASK-009-01](../tasks/EPIC-009/TASK-009-01.md) | Complete validated scheduling and policy controls | EPIC-011 |
| 2 | [TASK-009-02](../tasks/EPIC-009/TASK-009-02.md) | Implement durable schedules and missed-run coalescing | TASK-009-01 |
| 3 | [TASK-009-03](../tasks/EPIC-009/TASK-009-03.md) | Enforce per-run budgets and uncertain-outcome accounting | TASK-009-02 |
| 4 | [TASK-009-04](../tasks/EPIC-009/TASK-009-04.md) | Enforce current restrictions during running jobs | TASK-009-03 |
| 5 | [TASK-009-05](../tasks/EPIC-009/TASK-009-05.md) | Implement explicitly enabled retention execution | TASK-009-04 |
| 6 | [TASK-009-06](../tasks/EPIC-009/TASK-009-06.md) | Verify unattended operation and close Stage C gate | TASK-009-05 |

Task IDs remain stable; use the explicit order and dependencies. Task count follows coherent outcomes, not a fixed per-Epic quota.

## Exit gate

**Configured schedules, coalescing, budgets and retention run without desktop presence. Attempts remain accounted under cancellation/orphan uncertainty; current restrictions, source/read/backup pins and restore safety stay enforced.**

Every task listed in completion_requires must be done and reviewed under the shared definition of done. Record actual evidence with the canonical pass/fail/blocked/not_run status. Required failures or not-run checks prevent completion; a future Epic is not evidence for this exit.

## Acceptance contribution

C09, M04, M05, M06, M07, M09, M11, M12, M13, M20. See [traceability](../testing/traceability.md) and the task-specific supplemental cases. Contribution does not certify an unexercised full scenario. Knowledge-related gates use [knowledge quality](../testing/knowledge-quality.md).

## Handoff

Stage C operation/recovery evidence and complete effective policy/defaults ready for final distribution regression. Use the [Epic gate template](../templates/epic-gate.md) as an index to actual artifacts and identify the exact next task.

## Member progress checkpoint

All six ordered member Tasks (`TASK-009-01` through `TASK-009-06`) now hold delegated member acceptance (`status: "done"`): `TASK-009-01` through `TASK-009-05` are committed through `891a718c7625012543e9b4df5c0084286cc722ac`, and [TASK-009-06](../tasks/EPIC-009/TASK-009-06.md) is accepted on exact C2 target `sha256:143a62cdaa4b1b6491203108fa2119fb68afda3f79b61b5081046f8567e05400` (`1,449` non-record behavior/input rows byte-identical to C1 Common target `sha256:fded0ba2…`, passing 5-stage Canonical Common in `9,549,458` ms with `1,668` Go and `379` Python tests including `118/118` E2E, strict current composition `ready`, and `5/5` original Task Goal `achieved`, with controlled host, browser/Wails, zero live provider, zero physical-device, and zero new endpoint qualifications; see [unattended operation evidence](../testing/unattended-operation.md)). `TASK-009-06`'s local completion commit and native handoff follow without being asserted as already performed. `EPIC-009` remains `in_progress`; Stage C whole-Epic integration/audit, Master overall `EPIC-009` acceptance, closeout and temporary dossier retirement, and `EPIC-010` release/physical work remain separate and downstream.
