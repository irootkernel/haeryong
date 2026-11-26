---
id: "EPIC-010"
type: "epic"
title: "Integrated verification and distribution"
status: "done"
depends_on: ["EPIC-009"]
completion_requires: ["TASK-010-01","TASK-010-02","TASK-010-03","TASK-010-04","TASK-010-05","TASK-010-06"]
---

# EPIC-010: Integrated verification and distribution

## Release authority and evidence
- [2026-11-24 selected macOS ARM64 release baseline](../decisions.md#owner-amendment-2026-11-24-selected-macos-arm64-release-baseline-for-epic-010)
- [Selected release gate and artifact manifest](../testing/epic-010-release-gate.md)

## Goal

Qualify the implemented personal-tool scope on the selected release setup and deliver installation/local-recovery evidence with honest limits.

## Entry gate

Complete and review EPIC-009, including its passing exit gate, before starting this Epic. Apply the [execution protocol](../execution-protocol.md) and current [personal-tool amendment](../changes/2026-10-10-personal-tool-revision.md) and [directory-results amendment](../changes/2026-10-10-directory-results-revision.md). No task depends on an unimplemented future Epic to meet its stated exit.

## Ordered tasks

| Order | Task | Outcome area | Dependency |
| --- | --- | --- | --- |
| 1 | [TASK-010-01](../tasks/EPIC-010/TASK-010-01.md) | Package reproducible service and desktop distributions | EPIC-009 |
| 2 | [TASK-010-02](../tasks/EPIC-010/TASK-010-02.md) | Run migration, backup and destructive recovery qualification | TASK-010-01 |
| 3 | [TASK-010-03](../tasks/EPIC-010/TASK-010-03.md) | Verify host boundaries and selected-device recovery | TASK-010-02 |
| 4 | [TASK-010-04](../tasks/EPIC-010/TASK-010-04.md) | Qualify performance, Korean retrieval and resource behavior | TASK-010-03 |
| 5 | [TASK-010-05](../tasks/EPIC-010/TASK-010-05.md) | Complete operator documentation and owner acceptance walkthrough | TASK-010-04 |
| 6 | [TASK-010-06](../tasks/EPIC-010/TASK-010-06.md) | Close integrated release gate and publish handoff evidence | TASK-010-05 |

Task IDs remain stable; use the explicit order and dependencies. Task count follows coherent outcomes, not a fixed per-Epic quota.

## Exit gate

**Inherited scenarios under current owner-amended applicability, supplemental cases and knowledge-quality gates pass for the selected release environment. Relevant earlier checks repeat as regression; required host/session, data-loss and quality failures block release without adding unselected-platform certification.**

Every task listed in completion_requires must be done and reviewed under the shared definition of done. Record actual evidence with the canonical pass/fail/blocked/not_run status. Required failures or not-run checks prevent completion; a future Epic is not evidence for this exit.

## Acceptance contribution

C01, C02, C03, C04, C05, C06, C07, C08, C09, M01, M02, M03, M04, M05, M06, M07, M08, M09, M10, M11, M12, M13, M14, M15, M16, M17, M18, M19, M20. See [traceability](../testing/traceability.md) and the task-specific supplemental cases. Contribution does not certify an unexercised full scenario. Knowledge-related gates use [knowledge quality](../testing/knowledge-quality.md).

## Handoff

Verified artifacts, exact versions/hashes, install/upgrade/recovery/export instructions, evaluated corpus and explicit distribution decision. No public publication or environment change is implied by this document. Use the [Epic gate template](../templates/epic-gate.md) as an index to actual artifacts and identify the exact next task.

## Canonical Outcomes

All six ordered members completed their 18 original assertions with verified
local commits and native handoffs. Independent internal Validation achieved the
selected release Goal on `ee2f26fadbf348078fccce0e9eefc37096d5c5ae`. The
[selected release gate](../testing/epic-010-release-gate.md) records the
direct audit, selected technical assessment, applicable checks, dispositions,
and Master's overall acceptance of this exact closeout.

| Member and verified commit | Original assertions | Delivered outcome |
| --- | --- | --- |
| [TASK-010-01](../tasks/EPIC-010/TASK-010-01.md), `aa635ff53bfac8f172f5312d81ddf74d071d6e8e` | `T-010-01-01`–`03` | Build identity and compatibility, separate headless and Wails archives, user LaunchAgent and same-profile upgrade, DF-04/06 closure. Archive hashes and dependencies are in the gate manifest. [Evidence](../testing/macos-distribution.md) |
| [TASK-010-02](../tasks/EPIC-010/TASK-010-02.md), `323abef6c87568eaa75083c39412d0daa0adff4f` | `T-010-02-01`–`03` | Schema 29 initialization, populated 19/25/27/28 forward migration, exact backup/restore and export, owner epoch rotation and protected authoring/retention custody. [Evidence](../testing/release-recovery-qualification.md) |
| [TASK-010-03](../tasks/EPIC-010/TASK-010-03.md), `c5774718bd91fb14c02e87fa8e162853760ac614` | `T-010-03-01`–`03` | Installed Service and Companion, ordinary useful authored behavior, host and native separation, remembered local/private session, revocation and mapped Reader return. [Evidence](../testing/installed-reader-qualification.md) |
| [TASK-010-04](../tasks/EPIC-010/TASK-010-04.md), `4122e5571cf6793339a454203d8b07d7801c742b` | `T-010-04-01`–`03` | Authenticated metadata p95 scope, calibration40 and purpose, F12 lazy delivery, F14 captured context, idle process and resource limits, disk and I/O recovery. [Evidence](../testing/release-performance-qualification.md) |
| [TASK-010-05](../tasks/EPIC-010/TASK-010-05.md), `682a7bae919354bfcb7c4931a4c9256566f6cb77` | `T-010-05-01`–`03` | Actual installed two-project fallback accepted by Master with owner usability unmeasured. Four historical provider outcomes, ordinary protected access, review/notes, maintenance and local backup/export. [Evidence](../testing/release-owner-walkthrough.md) |
| [TASK-010-06](../tasks/EPIC-010/TASK-010-06.md), `9abc727c0e8a96eea26fa8cf4cfa83f8081f05dd` | `T-010-06-01`–`03` | 29 inherited scenarios, X01–X20 and six readiness gates; direct X05 unavailable capability checks and positive generic import/job/receipt/event access. [Evidence](../testing/epic-010-release-gate.md) |

The selected `0.1.0-rc.5` deployment is macOS ARM64 with separate headless
and Wails packages under the [install guide](../../packaging/INSTALL.md).
Both archives, all 30 and 37 checksummed payload files, distinct SBOMs,
compatible manifests and embedded executables were verified. The original
complete Common passed 1,679 Go and 381 Python cases, including 120 E2E.
The release and integrated checks confirmed equivalence of product, package
and executable test inputs. Protected current-schema recovery and forward
migration have actual evidence. The recovery guide preserves the four older
backup refusals and the unexecuted older rollback and downgrade paths.

The selected private web observation used same-host Chrome over Tailscale
Serve. Ordinary Wails first-device pairing remains unverified. Physical second
devices, mobile browser and Linux/AMD64 runtime support are outside the selected
release, as are signing and notarization. Direct Linux refusal is recorded
separately. The installed owner fallback, source availability, partial model
telemetry, saved answers and semantic support retain their individual scopes.
The local decisions-export CLI refusal remains a documented automation
compatibility limit. See the [operator guide](../user/operator-guide.md) and
[known limitations](../operations/known-limitations.md).

The sole-consumer execution dossier's durable delivery and verification map
moves to the canonical owners above. This closeout ends the selected roadmap
delivery. Publishing, rollout and installation remain separate actions.
