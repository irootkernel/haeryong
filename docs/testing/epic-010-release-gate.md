# EPIC-010 selected release gate and artifact manifest

- **Epic:** [EPIC-010](../epics/EPIC-010.md)
- **Member:** [TASK-010-06](../tasks/EPIC-010/TASK-010-06.md)
- **Overall decision:** `pass` for selected local qualification, with independent Podway Validation and Master's exact closeout acceptance recorded by [EPIC-010](../epics/EPIC-010.md#canonical-outcomes).
- **Member scope:** Delegated acceptance of the verified selected release evidence followed the selected technical review, documented local corrections and passing independent final member Goal.
- **Reviewed candidate:** `078c40d64820da13153ac3749d580a816dd7b309`, reviewed by the selected Herdr Claude Opus 5.5/high panel on 2026-11-26. The exact local corrections have their own verification.
- **Scope:** macOS ARM64, matching headless and Wails Companion, and same-host private Chrome through Tailscale Serve.
- **Source:** `aa635ff53bfac8f172f5312d81ddf74d071d6e8e`, product snapshot `d8f9ab48dc90f3e472a6026bb86a76c0dbd7082b`.

This is a local qualification handoff. The selected release does not include physical second-device or mobile-browser use,
Linux or AMD64 runtime, Developer ID signing or notarization. Physical, mobile and unselected OS/architecture
runtime observations remain `unverified` and `not_applicable` to this selected release under [owner 1-A](../decisions.md#owner-amendment-2026-11-24-selected-macos-arm64-release-baseline-for-epic-010).
The isolated Linux refusal test below establishes the unavailable managed-service operations. Ordinary first-device Wails pairing
remains unverified. Typed protected pairing, a remembered native attach and a real same-host browser pairing
have separate evidence. The Master accepted the exact installed agent walkthrough. Owner usability was unmeasured.
See the [walkthrough](release-owner-walkthrough.md#owner-uat-disposition) and [known limits](../operations/known-limitations.md).

## Required members

| Member | Exact completed commit or current checkpoint | Evidence |
| --- | --- | --- |
| TASK-010-01 | `aa635ff53bfac8f172f5312d81ddf74d071d6e8e` | [Packaging and upgrade history](macos-distribution.md) and [accepted final archive lineage](release-recovery-qualification.md#actual-outcome) |
| TASK-010-02 | `323abef6c87568eaa75083c39412d0daa0adff4f` | [Release recovery](release-recovery-qualification.md) |
| TASK-010-03 | `c5774718bd91fb14c02e87fa8e162853760ac614` | [Installed Reader](installed-reader-qualification.md) |
| TASK-010-04 | `4122e5571cf6793339a454203d8b07d7801c742b` | [Performance and retrieval](release-performance-qualification.md) |
| TASK-010-05 | `682a7bae919354bfcb7c4931a4c9256566f6cb77` | [Operator walkthrough](release-owner-walkthrough.md) |
| TASK-010-06 | `9abc727c0e8a96eea26fa8cf4cfa83f8081f05dd` | This gate record and the directly executed X05 matrix |

## Frozen release artifacts

The final Task01 member artifacts have version `0.1.0-rc.5`. Task02–05 changed only documents.
Both outer archive hashes and all listed file bytes were read and rechecked directly for this member.
The headless daemon inside the Companion matches the standalone binary byte for byte.
The direct archive check parsed each inner `SHA256SUMS`, verified every enumerated regular file against
the archive bytes and checked the expected member-source record. The outer checksum list, both SBOMs
and compatibility manifest were checked against the same pair. The earlier same-label builds at
`43af66f35a9b8790217822125073112797be5710` are historical. Their archive digests were
`057144e16e8a68084b5b33871ce936070bbd2e6dee75719b9c182532bb57e513` and
`5853f50e430db1434304ddd4efbe56781fc66b0c8ee70034b22be39b4e2ab0fa`. The original candidate
identity guard refused that pair before the direct Task06 run.

| Artifact | SHA-256 | Size or inventory |
| --- | --- | --- |
| `haeryong-0.1.0-rc.5-darwin-arm64.tar.gz` | `a7a532b2a741b5f662951d058d2bebe8cd12204db6f3431f4c4514bd5f915a0c` | 17,421,331 bytes and 30 checksummed files |
| `haeryong-companion-0.1.0-rc.5-darwin-arm64.tar.gz` | `cf7beb99306226bbc26576d6aa0549e421b03bc1eb6a07d686b6092500378d3e` | 28,516,341 bytes and 37 checksummed files |
| Standalone and bundled daemon | `c0a98f6c8a33d650c58e2f0d9eb462f1dc98c8c03ff92affef4011ec5a70fcd9` | Same executable |
| Native Companion executable | `86fc7d26ee1013870691584a4ad50884e4a32811845c628794c776802452eb47` | Exact archived app |
| Both `compatibility.json` files | `0117e8e65b12a2ccd961e9a94f107b4ed737ee87f2312c69aa617fec1d218d2d` | Identical |
| Headless `sbom.json` | `8b54000f1e7e2c8c542c43ccca69bf40cefe1d4cce3cf89f7b94f93c9246c630` | Headless package |
| Companion `sbom.json` | `47485309e9e0b34f6e45e945ffa76eb7d2cbb6cdf03e37b8b4b550a6ea8364db` | Companion package |

Build toolchain: Go 1.27.1, Wails v3.0.0-beta.28, Node v26.7.0 and Xcode 27.2 (27B52).
The compatibility record reports SQLite schema 29, product API 1.0, package 1.0, local-control-v1
and owned skill 1.1.0 (SHA-256 `c04880b07e540917ed9f52e658f4eb3b25876bdc7ef52f3fe3c6c03509911656`).
The separate, unbundled Codex pin is 0.164.0 Darwin ARM64, SHA-256
`d8990e3ee7acfbc26f91265b12a1a83f0fee40d0e0f8f1f40a37d4ec21f499cf`.
The selected daemon executed on macOS 27.0.1 (26A434). Task02 used the packaged daemon for
clean schema 29, populated 19/25/27/28→29 forward migration and selected portability checks.
The current-schema [protected restore trial](release-recovery-qualification.md#case-evidence)
used the source-equivalent race-enabled daemon. Its genuine older backup refusals remain explicit. Use the [package instructions](../../packaging/INSTALL.md),
[operator guide](../user/operator-guide.md) and [protected restore procedures](../operations/backup-recovery.md).

For rollback, stop the selected service and keep the current profile and verified backup. A previous
binary can replace the current binary only if it supports the existing profile binding and SQLite
schema. The four genuine older backup sets were refused by RC.5's current restore path. Use the
matching compatible recovery binary and original backup on an isolated profile when that rollback
is needed. Revalidate identity, and re-pair after a protected restore. An in-place schema downgrade
and this older-version rollback procedure were not executed by the release checks.

The passing Canonical Common ran 1,679 Go and 381 Python cases, including 120 E2E, at input tree
`548a8a067dbd1b654f922e0462f5f16e7186f6d5`. This member verified exact product, package and executable
test group equality across that input, the final package source and the accepted members. The Git
object comparison used the exact three candidates and confirmed an empty path difference for
`cmd`, `internal`, `frontend`, `desktop`, `packaging`, `skills`, `tests`, `.github`, module files,
`Makefile` and `TESTING.md`. Current documentation used the selected direct check. The pre-member RC.5
[legacy reinstall and conflicting overrides](macos-distribution.md#rc-5-reinstall-settlement)
used exact tree `4fe3b3410ebae02e1fcdce5d4e7a12f5aa2f0457`. Comparing that tree
to final packaged source tree `d8f9ab48dc90f3e472a6026bb86a76c0dbd7082b` found
only documents, including the generated manifest. The final member archives
independently ran clean installation and reinstall; the older candidate
supplies the selected legacy and conflict observations on equivalent inputs.

## Six readiness gates

| Gate | Selected disposition | Evidence basis |
| --- | --- | --- |
| G-STACK | `pass` | [Initial stack](stack-spike.md), selected packaged independent lifecycle and exact schema/migration/preservation [regression](release-recovery-qualification.md). |
| G-AUTH | `pass` | [Initial auth](auth-ingress-spike.md), [protected auth](authenticated-sessions.md), actual local and private browser approval/remembered/revoked cases and typed protected native enrollment with remembered attach in [installed Reader](installed-reader-qualification.md). Original [same-host browser process restart](auth-ingress-spike.md) and [production trusted-client restart](authenticated-sessions.md#actual-verification-and-qualifications) passed on their original sources. RC.5 separately verified remembered same-context reload. An RC.5 browser-process restart with retained profile storage and ordinary first-device Wails gestures remain unverified. |
| G-VIEW | `pass` | [Initial viewer](viewer-spike.md), archived Wails and private Chrome useful authored content, message/DOM separation and recovery. [Task04](release-performance-qualification.md) covers large and fault boundaries. |
| G-AI | `pass` | [Initial provider](provider-source-spike.md), accepted [production AI](epic-006-ai-gate.md), actual installed Task05 same-pin cited Ask and generation under the [bounded retest](../decisions.md#owner-amendment-2026-11-25-bounded-epic-010-installed-smoke-retest). The two original failures, citation availability and model catalog limits remain. |
| G-VALUE | `pass` | Bounded [original comparison](knowledge-value-spike.md), accepted [AI](epic-006-ai-gate.md), [maintenance](epic-008-maintenance-gate.md) and [authoring](epic-011-authoring-gate.md) corpora, [Task04](release-performance-qualification.md) offline retrieval and [actual Task05](release-owner-walkthrough.md) installed selected workflow. |
| G-CONTRACT | `pass` | [Contract freeze](contract-freeze.md), scoped same-input Common and exact selected release contract, fallback and restore checks. The [X05 results](#x05-capability-refusal-matrix) cover unavailable behavior, including the observed local CLI error-envelope distinction. |

Knowledge-quality reuse follows the selected release amendment. It retains the accepted EPIC-006, EPIC-008
and EPIC-011 material/Reader assessments, Task04 calibration40 and document-purpose selection, and
Task05's exact installed live attempts. The two original `gpt-6.2-sol` requests failed with `model_not_found`. The two separately authorized
`gpt-6.1-sol` / `high` calls used the same pinned binary and account and saved one cited answer and one complete
ready unpublished draft. Four total durable attempts settled with zero pending reconciliation or orphans. No production provider turn ran in this member. Source input availability,
source comparison and semantic support keep their individual meanings and evidence boundaries.

## Inherited scenario evidence

Each selected row combines its original feature proof with the applicable RC.5 regression and same-input
Common where relevant. The disposition is for this release scope. Earlier catalog states and qualified
physical or unsupported sub-obligations keep their historical meaning.

| Scenario | Original feature or assembled proof | Selected RC.5 observation and evidence | Disposition |
| --- | --- | --- | --- |
| C01 | [Feature 1](epic-006-ai-gate.md#gate-observables), [Feature 2](ai-workflows.md#distinct-matched-search-and-generation-pair) | The original matched Aquarium-managed and compatible standalone entrypoints used the same owned skill, produced complete directories and imported under the shared package contract. Both performed actual Reader actions in the [later shared-browser check](ai-workflows.md#actual-shared-browser-reader-and-saved-reading). The installed RC.5 regression exercised a separate owned-skill draft and saved read, with no new standalone execution. [Release 1](release-owner-walkthrough.md#live-smoke-outcome) | `pass` in selected scope |
| C02 | [Feature 1](epic-002-foundation-gate.md), [Feature 2](stage-a-gate.md#acceptance-and-quality-coverage) | actual original assets and forward recovery, invalid/no partial, F12 retry/restart. [Release 1](release-recovery-qualification.md#case-evidence), [Release 2](release-performance-qualification.md#directory-transfer-on-demand-reader-and-full-captured-context) | `pass` in selected scope |
| C03 | [Feature 1](reader-viewer.md), [Feature 2](stage-a-gate.md#acceptance-and-quality-coverage) | Actual sealed Wails counter/framework/recovery and private Chrome/WebKit authored controls. Physical touch and mobile combinations are outside 1-A and unverified. [Release 1](installed-reader-qualification.md#companion-and-cleanup), [Release 2](release-owner-walkthrough.md#installed-offline-work) | `pass` in selected scope |
| C04 | [Feature 1](saved-questions.md), [Feature 2](ai-workflows.md#actual-shared-browser-reader-and-saved-reading) | pinned saved result and citation, F14 full context, absent retained source disclosure. [Release 1](release-owner-walkthrough.md#live-smoke-outcome), [Release 2](release-performance-qualification.md#directory-transfer-on-demand-reader-and-full-captured-context) | `pass` in selected scope |
| C05 | [Feature 1](pinned-references.md), [Feature 2](deep-links-versions.md), [Feature 3](stage-a-gate.md#acceptance-and-quality-coverage) | exact G12/M11 round trip, recalled tuple and immutable target distinction. [Release 1](release-owner-walkthrough.md#installed-offline-work) | `pass` in selected scope |
| C06 | [Feature 1](backlinks.md), [Feature 2](two-project-knowledge.md#epic-004-evidence) | deterministic indexed edges/no-AI original proof, actual exact installed direction and backlink. [Release 1](release-owner-walkthrough.md#installed-offline-work) | `pass` in selected scope |
| C07 | [Feature 1](anchored-notes.md), [Feature 2](multi-device-reconciliation.md), [Feature 3](owner-records.md) | exact stored G12 Note, version/page-local data recovery, immutable original and current scope. [Release 1](release-owner-walkthrough.md#installed-offline-work), [Release 2](release-recovery-qualification.md#case-evidence) | `pass` in selected scope |
| C08 | [Feature 1](version-review.md), [Feature 2](owner-records.md) | explicit whole-version Review preserved and successor remains Unreviewed. [Release 1](release-owner-walkthrough.md#installed-offline-work) | `pass` in selected scope |
| C09 | [Feature 1](document-lifecycle.md), [Feature 2](manual-purge.md) | archive/trash/restore/purge composed with exact installed preserved version and pinned cleanup. [Release 1](release-owner-walkthrough.md#installed-offline-work), [Release 2](release-recovery-qualification.md#case-evidence) | `pass` in selected scope |
| M01 | [Feature 1](region-freshness.md), [Feature 2](epic-008-maintenance-gate.md#checks-quality-and-configuration-applicability) | real eligible source check and exact revision/retention, offline same-input semantics. [Release 1](installed-reader-qualification.md#sessions-sources-and-attempts), [Release 2](release-performance-qualification.md#authored-page-recovery-and-source-observation) | `pass` in selected scope |
| M02 | [Feature 1](scan-inventory.md), [Feature 2](epic-008-maintenance-gate.md#original-goal-and-exit-observables) | actual manual/scheduled supported structural output and same-code Common semantic coverage regressions. [Release 1](release-owner-walkthrough.md#installed-offline-work) | `pass` in selected scope |
| M03 | [Feature 1](management-overlays.md), [Feature 2](maintenance-generation.md), [Feature 3](epic-008-maintenance-gate.md#original-goal-and-exit-observables) | retained accepted semantics; same-code exact test suite applicability and owner-allowed draft observation. [Release 1](release-owner-walkthrough.md#live-smoke-outcome) | `pass` in selected scope |
| M04 | [Feature 1](finding-decisions.md), [Feature 2](epic-008-maintenance-gate.md#original-goal-and-exit-observables) | same-code offline control and saved Review/lifecycle boundaries; no fresh suggestion smoke. [Release 1](release-owner-walkthrough.md#installed-offline-work) | `pass` in selected scope |
| M05 | [Feature 1](provider-attempts.md), [Feature 2](finding-decisions.md), [Feature 3](running-job-restrictions.md) | exact restored generation safety, late-source and attempt selected offline checks. [Release 1](installed-reader-qualification.md#sessions-sources-and-attempts), [Release 2](release-recovery-qualification.md#case-evidence) | `pass` in selected scope |
| M06 | [Feature 1](ai-workflows.md), [Feature 2](unattended-operation.md#acceptance-and-quality-coverage) | exact released client/service lifecycle, uncertain external outcome and no blind redispatch. [Release 1](macos-distribution.md), [Release 2](release-recovery-qualification.md#case-evidence) | `pass` in selected scope |
| M07 | [Feature 1](scan-ai-budgets.md), [Feature 2](unattended-operation.md#acceptance-and-quality-coverage) | actual install schedule, finite same-code budget tests and typed model failure history under exact bounded scope. [Release 1](release-owner-walkthrough.md#installed-offline-work), [Release 2](release-performance-qualification.md#resource-failure-and-job-budgets) | `pass` in selected scope |
| M08 | [Feature 1](stage-a-gate.md#acceptance-and-quality-coverage), [Feature 2](managed-sources.md) | selected real native/Chrome host boundary and source authority. [Release 1](installed-reader-qualification.md#companion-and-cleanup) | `pass` in selected scope |
| M09 | [Feature 1](backup-recovery.md), [Feature 2](unattended-operation.md#acceptance-and-quality-coverage) | release prior schemas and backup/restore matrix actual. [Release 1](release-recovery-qualification.md#named-migration-and-backup-matrix) | `pass` in selected scope |
| M10 | [Feature 1](desktop-companion.md), [Feature 2](profile-lifecycle.md) | selected archived headless lifecycle with closed companion and actual attach. [Release 1](macos-distribution.md), [Release 2](installed-reader-qualification.md#companion-and-cleanup) | `pass` in selected scope |
| M11 | [Feature 1](scheduled-configuration.md), [Feature 2](unattended-operation.md#acceptance-and-quality-coverage) | installed manual and actual schedule, retention/policy and authorized source scope. [Release 1](release-owner-walkthrough.md#installed-offline-work) | `pass` in selected scope |
| M12 | [Feature 1](running-job-restrictions.md), [Feature 2](unattended-operation.md#acceptance-and-quality-coverage) | known accepted mid-run suite and unchanged candidate; scoped current-source fences and authorized source cleanup. [Release 1](installed-reader-qualification.md#sessions-sources-and-attempts), [Release 2](release-recovery-qualification.md#case-evidence) | `pass` in selected scope |
| M13 | [Feature 1](retention-execution.md), [Feature 2](unattended-operation.md#acceptance-and-quality-coverage) | actual interrupted backup/restore, protected eligible purge, retention remains conservative. [Release 1](release-recovery-qualification.md#case-evidence), [Release 2](release-owner-walkthrough.md#installed-offline-work) | `pass` in selected scope |
| M14 | [Feature 1](stage-a-gate.md#acceptance-and-quality-coverage), [Feature 2](desktop-companion.md) | exact archived app/daemon, typed branch guards and real native shell. [Release 1](installed-reader-qualification.md#companion-and-cleanup) | `pass` in selected scope |
| M15 | [Feature 1](stage-a-gate.md#acceptance-and-quality-coverage), [Feature 2](result-transfer.md) | Selected private Chrome and headless original payload, large lazy starts and ordinary Wails. Physical second-device and mobile-browser combinations are outside 1-A and unverified. [Release 1](installed-reader-qualification.md#exact-chrome-and-private-https-reader), [Release 2](release-performance-qualification.md#directory-transfer-on-demand-reader-and-full-captured-context) | `pass` in selected scope |
| M16 | [Feature 1](private-ingress.md), [Feature 2](stage-a-gate.md#acceptance-and-quality-coverage) | loopback/default, isolated selected route, collision/fallback and cleanup. [Release 1](macos-distribution.md), [Release 2](release-owner-walkthrough.md#installed-offline-work) | `pass` in selected scope |
| M17 | [Feature 1](private-device-sessions.md), [Feature 2](stage-a-gate.md#acceptance-and-quality-coverage) | actual same-host private pairing, reload, revocation and protected content refuse. [Release 1](installed-reader-qualification.md#sessions-sources-and-attempts) | `pass` in selected scope |
| M18 | [Feature 1](multi-device-reconciliation.md), [Feature 2](stage-a-gate.md#acceptance-and-quality-coverage) | Exact installed saved owner records, actual epoch/reconnect and earlier distinct same-host browser-context conflicts. Physical-device combinations are outside 1-A and unverified. [Release 1](release-owner-walkthrough.md#installed-offline-work), [Release 2](release-recovery-qualification.md#case-evidence) | `pass` in selected scope |
| M19 | [Feature 1](headless-source-boundaries.md), [Feature 2](stage-a-gate.md#acceptance-and-quality-coverage) | actual release source restrictions/readback and independently assessed scoped live provenance. [Release 1](installed-reader-qualification.md#sessions-sources-and-attempts), [Release 2](release-owner-walkthrough.md#live-smoke-outcome) | `pass` in selected scope |
| M20 | [Feature 1](stage-a-gate.md#acceptance-and-quality-coverage), [Feature 2](unattended-operation.md#acceptance-and-quality-coverage) | actual old-session denial on protected restore and installed private revocation/reconnect. [Release 1](release-recovery-qualification.md#case-evidence), [Release 2](installed-reader-qualification.md#sessions-sources-and-attempts) | `pass` in selected scope |

## Supplemental contract evidence

The [contract catalog](contract-cases.md) remains the procedure and ownership source. The rows below bind its original checks to the specific release regression or unchanged-input evidence.

| Case | Original proof | Selected release evidence | Disposition |
| --- | --- | --- | --- |
| X01 | [Feature 1](atomic-import.md), [Feature 2](storage-foundation.md) | Tampered manifest-prefix refusal, same-intent replay and exact recovered F12 inventory. [Release 1](release-recovery-qualification.md#case-evidence) | `pass` in selected scope |
| X02 | [Feature 1](reader-viewer.md), [Feature 2](mobile-reader-workflows.md) | exact normal page context and host/native binding. [Release 1](installed-reader-qualification.md#companion-and-cleanup) | `pass` in selected scope |
| X03 | [Feature 1](authenticated-sessions.md), [Feature 2](private-device-sessions.md) | Actual local/private single-use auth, scoped protected typed native enrollment and remembered attach. X03 tests single-use authority and races. The ordinary Wails first-device gesture obtained no pending request and remains unverified. [Release 1](installed-reader-qualification.md#sessions-sources-and-attempts) | `pass` in selected scope |
| X04 | [Feature 1](authenticated-sessions.md), [Feature 2](private-device-sessions.md) | actual remembered bearer, scoped revoke/restore and reader separation. [Release 1](installed-reader-qualification.md#sessions-sources-and-attempts) | `pass` in selected scope. Original browser restart and RC.5 reload scopes are identified in G-AUTH. |
| X05 | [Feature 1](query-cli-configuration.md), [Feature 2](result-transfer.md) | direct current selected refusal matrix and usable owners/receipts. [Release 1](epic-010-release-gate.md#x05-capability-refusal-matrix) | `pass` in selected scope |
| X06 | [Feature 1](backup-recovery.md), [Feature 2](provider-attempts.md), [Feature 3](unattended-operation.md) | older protected restore preserves uncertainty and no blind retry. [Release 1](release-recovery-qualification.md#case-evidence) | `pass` in selected scope |
| X07 | [Feature 1](viewer-spike.md), [Feature 2](reader-viewer.md) | archived authored behavior, typing boundary and separate fault evidence. [Release 1](installed-reader-qualification.md#companion-and-cleanup) | `pass` in selected scope |
| X08 | [Feature 1](finding-decisions.md), [Feature 2](epic-008-maintenance-gate.md) | restored overlay/review history and applicable actual offline races. [Release 1](release-recovery-qualification.md#contract-state-and-recovery-effects) | `pass` in selected scope |
| X09 | [Feature 1](text-region-search.md), [Feature 2](search-relevance-worksheet.md) | calibration40, retrieval, purpose and Korean/code selected repeat. [Release 1](release-performance-qualification.md#selected-metadata-and-koreancode-retrieval) | `pass` in selected scope |
| X10 | [Feature 1](manual-purge.md), [Feature 2](backup-recovery.md), [Feature 3](unattended-operation.md) | actual retained pins and verified backup/recovery across lifecycle. [Release 1](release-recovery-qualification.md#case-evidence) | `pass` in selected scope |
| X11 | [Feature 1](authenticated-sessions.md), [Feature 2](atomic-import.md), [Feature 3](multi-device-reconciliation.md) | exact replay and authority branches under release inputs. [Release 1](release-recovery-qualification.md#case-evidence), [Release 2](installed-reader-qualification.md#sessions-sources-and-attempts) | `pass` in selected scope |
| X12 | [Feature 1](provider-attempts.md), [Feature 2](running-job-restrictions.md), [Feature 3](unattended-operation.md) | exact current offline attempt/source guards and real Task05 drained records. [Release 1](installed-reader-qualification.md#sessions-sources-and-attempts), [Release 2](release-owner-walkthrough.md#live-smoke-outcome) | `pass` in selected scope |
| X13 | [Feature 1](backup-recovery.md), [Feature 2](stage-a-gate.md), [Feature 3](running-job-restrictions.md) | actual restored auth/runtime/stream epochs and explicit next-owner configuration review. [Release 1](release-recovery-qualification.md#case-evidence) | `pass` in selected scope |
| X14 | [Feature 1](storage-foundation.md), [Feature 2](manual-purge.md), [Feature 3](unattended-operation.md) | retained and active reads protected in migration/restore/GC evidence. [Release 1](release-recovery-qualification.md#case-evidence) | `pass` in selected scope |
| X15 | [Feature 1](source-observation.md), [Feature 2](region-freshness.md) | exact current source/readback and claim provenance limitations. [Release 1](installed-reader-qualification.md#sessions-sources-and-attempts), [Release 2](release-performance-qualification.md#authored-page-recovery-and-source-observation) | `pass` in selected scope |
| X16 | [Feature 1](reader-viewer.md), [Feature 2](stage-a-gate.md) | same-source renderer bytes, CSS/scripts, mapping and digest/no access leak. [Release 1](installed-reader-qualification.md#companion-and-cleanup) | `pass` in selected scope |
| X17 | [Feature 1](storage-foundation.md), [Feature 2](atomic-import.md), [Feature 3](foundation-recovery.md) | Schema 29 release recovery and the existing TestX17 file/SQLite barrier and known damage cases. Actual process interruption and OS I/O observations retain their separate scope. [Release 1](release-recovery-qualification.md#named-migration-and-backup-matrix), [Release 2](release-performance-qualification.md#resource-failure-and-job-budgets) | `pass` in selected scope |
| X18 | [Feature 1](result-transfer.md), [Feature 2](backup-recovery.md) | selected F12 complete original inventory, lazy reads and preserved export/reimport. [Release 1](release-performance-qualification.md#directory-transfer-on-demand-reader-and-full-captured-context), [Release 2](release-recovery-qualification.md#portable-output) | `pass` in selected scope |
| X19 | [Feature 1](reader-viewer.md), [Feature 2](anchored-notes.md), [Feature 3](stage-a-gate.md) | Current selected pinned page and local Note scope. Physical/mobile combinations are outside 1-A and unverified. [Release 1](installed-reader-qualification.md#exact-chrome-and-private-https-reader), [Release 2](release-owner-walkthrough.md#installed-offline-work) | `pass` in selected scope |
| X20 | [Feature 1](reader-viewer.md), [Feature 2](saved-questions.md) | Actual full 18,000,037-byte F14 context on a same-source controlled test-state build. This offline transfer made no provider call and does not reproduce a live provider input limit. [Release 1](release-performance-qualification.md#directory-transfer-on-demand-reader-and-full-captured-context) | `pass` in selected scope |

## X05 capability refusal matrix

The direct macOS check ran the exact archived RC.5 headless executable against an isolated synthetic
library with a protected owner credential. The remote case sent authorized requests with the selected
remote Host and Origin through the local listener. It did not add a Tailscale route or allocate a renderer
origin. The earlier unmapped production private-browser observation remains in the [operator walkthrough](release-owner-walkthrough.md#installed-offline-work).
The Linux refusal used a Go 1.27.1 ARM64 binary from the same implementation in a local network-disabled
container with an isolated profile. The binary SHA-256 was
`b47223987fd37c6620d90104d44296f526d8608478dd89aeca855812118bf7db`.
The test initialized that fixture then ran `haeryong service install`, `service start` and
`service uninstall` with the same profile and data directory. The testing wrapper exited zero.
The scope is the three refusals.

| Boundary | Actual result |
| --- | --- |
| Unmapped exact version over remote ingress | Render bootstrap kept authenticated attachment delivery. Open returned HTTP 503 `FEATURE_NOT_READY` with `renderer_remote_ingress`, non-retryable and no retry hint. |
| Encrypted export and key options | The CLI parser refused both options, exit 2, before dispatch. No output was created. |
| Scheduled backup | A schedule request returned exit 2 and `INVALID_INPUT`. Authenticated backup status remained manual. The [shared backup status record](backup-recovery.md) retains the manual-only UI behavior and no scheduled creation control. |
| `decisions` export | The CLI exited 2 with the `INVALID_INPUT` envelope and exact `FEATURE_NOT_READY` message. No output was created. The local CLI validates this selection before request dispatch, separately from the registry’s standard HTTP feature-not-ready mapping. See the [specific CLI limitation](../operations/known-limitations.md#observed-walkthrough-issues). |
| Non-Darwin managed services | Linux ARM64 returned exit 5 and `UNAVAILABLE` for `service install`, `service start` and `service uninstall`. |
| Supported control | Exact package import completed. Its recorded job, receipt and current-epoch event page remained readable. Provider-attempt count stayed zero throughout. |

Earlier attempts stopped at the archive identity guard, then at the test driver's handling of parser
output and owned-service restart. The archive guard selected the final Task01 bytes. The driver
preserved pre-JSON parser refusal and used the established owned restart fixture for the isolated
configuration transition. All affected processes were reaped. The completed matrix used the same
unchanged release executable and left zero live calls, new renderer origins or routes.

## Verification and decision boundary

The macOS and isolated Linux X05 commands passed. The two selected archives were checked against their
canonical outer checksums, all internal file digests, both SBOMs and the exact matching compatibility
record. The previously selected full Common applies only because implementation, executable test and package
inputs match. The document validator found zero issues across 231 manifest entries. All 13 selected
document cases passed. The exact traceability check found the 29 inherited, 20 supplemental and six
readiness rows; Git scope and whitespace matched.
The [acceptance catalog](acceptance-catalog.md), [traceability index](traceability.md) and
[release checklist](../operations/release-checklist.md) link the selected evidence without changing earlier
feature-owner observations.

Podway Validation owns the independent whole-Epic decision after all exact member commits. Master
overall acceptance follows that assessment. This member records no publication or environment change.

## Independent whole-Epic Validation

The independent full audit reconciled the six ordered exact commits, their
18 original assertions, the selected scenario and readiness matrix, the
package/installation/recovery scope, and unchanged applicable Common inputs.
It recorded zero new blocking, eligible Low, or confirmation-needed gaps.

An independent Herdr Claude Opus 5.5/high static review of the exact six-member range completed with four specialist reports. Subsequent verified documentation-only corrections clarified browser enrollment and restart limits, the local CLI refusal, and exact artifact and recovery evidence. [DF-11](../deferred-feedback/README.md#df-11-reader-evidence-smoke-checks-should-identify-warning-behavior) tracks an independent manual smoke-check improvement. The earlier advisory report precedes the local corrections.

The independent final assessment passed all six original Validation criteria
on exact committed `ee2f26fadbf348078fccce0e9eefc37096d5c5ae`. Master accepted the
exact documentation closeout separately. The local release handoff leaves
publishing and environment changes outside this result.
