# Task execution index

**This revision contains 111 task specifications across nineteen sequential Epics.** This is an inventory, not a required task count. Canonical Task frontmatter owns current planning state. Split/merge tasks by coherent outcomes while updating dependencies and traceability. [TASK-001-01](EPIC-001/TASK-001-01.md#inspected-handler-metadata-mapping) records the inspected epic-handler mapping.

The [R5 interactive concept](../design/prototype/README.md) and [UI handoff](../design/prototype/HANDOFF.md) supply UI baseline inputs. [TASK-001-01](EPIC-001/TASK-001-01.md) records the initial execution choices; prototype review records describe sample behavior and do not establish Task completion or product-gate results. Dependencies and completion requirements remain with the canonical Tasks.

All task checks use the [D-08 personal-tool baseline](../changes/2026-10-10-personal-tool-revision.md), [D-09 directory-results baseline](../changes/2026-10-10-directory-results-revision.md) and [1.6.0 Grok reconciliation](../changes/2026-10-11-grok-reconciliation.md), including useful html_js_v1 JavaScript, unrestricted directory input/output, remembered one-owner access and D-10's approved extra private renderer-port experiment. The complete TASK-001-04 and TASK-001-05 checklists govern G-VIEW/G-AI; later product features do not become additional early closing conditions.

TASK-001-07 deliberately executes between TASK-001-05 and TASK-001-06 so real value evidence precedes contract freeze. Numeric IDs do not override the graph. TASK-015-05 likewise executes first in EPIC-015, before TASK-015-01. EPIC-011's five Tasks execute after EPIC-008 and before EPIC-009. TASK-011-01 completes its bounded metadata delivery, recorded in [document-purpose evidence](../testing/document-purpose.md). TASK-011-02 completes its bounded authoring/update/recovery delivery, recorded in [local-authoring evidence](../testing/local-authoring.md). TASK-011-03 completes bounded purpose discovery and shared metadata presentation; [purpose-discovery evidence](../testing/purpose-discovery.md) retains its affected checks, settled local corrections, original failures and source/runtime limits. The bounded TASK-011-04 delivery is complete under delegated member acceptance. [Owned-guidance evidence](../testing/purpose-guidance.md) retains the actual host/corpus and explanation-revision proof, independent assessment and original negative/source/review qualifications. Task05's bounded assembled member delivery is complete under delegated acceptance; [workflow composition evidence](../testing/purpose-authoring-workflows.md) preserves the proper final original-Goal judgment, required checks and all historical qualifications. Its normal completion commit/native exact-commit handoff precedes whole-Epic audit and actual Master overall acceptance. Initial registration was not Task readiness, execution or completion. EPIC-013's three Tasks (`TASK-013-01` through `TASK-013-03`, completed and Master-accepted with evidence in [epic-013-companion-skill-gate.md](../testing/epic-013-companion-skill-gate.md)) follow EPIC-010 for the `v0.1.1` companion-skill authoring release; EPIC-014's five completed Tasks follow EPIC-013 and are verified offline without Gul; EPIC-016's twelve completed Tasks (`TASK-016-01`..`07`, `09`..`12`, `08`) follow EPIC-014 and restructure the headless test suite into a race-enabled three-layer architecture banning all 6 external components in Go `unit` and Go `integration` (2026-12-08 amendment, with Master's narrow Python meta-tooling self-test exemption); EPIC-017's five completed Tasks (`TASK-017-01`..`05`) follow EPIC-016 under the 2026-12-16 owner amendment for single-port configurable local + Tailscale runtime delivery and diagnostics; EPIC-018's two completed Tasks (`TASK-018-01`..`02`) follow EPIC-017 under the 2026-12-17 owner amendment for Gul-native UI and single-gateway backend/contract/skill readiness; EPIC-019's six planned Tasks (`TASK-019-01`, `TASK-019-05`, `TASK-019-02`..`04`, `TASK-019-06`, with `TASK-019-05` running second so the split `make test` / `make test-deploy` pipeline accelerates subsequent Tasks) follow EPIC-018 under the 2026-12-22 owner amendment for production testability seams, behavioral test migration, and two-tier verification; EPIC-012's seven planned Tasks follow EPIC-019 (delivering backend API/CLI/schema/manifest surfaces while Gul owns native UI), and TASK-012-05 has the external Dolgorae entry preflight recorded in its Epic; EPIC-015's five planned Tasks follow EPIC-012, TASK-015-05 runs first, and each starts only after the Gul preflight recorded in their Epic. Baseline review is the first row's human-readable entry condition, not a missing dependency ID; TASK-001-01 has an empty depends_on list. Its preliminary reader worksheet does not pass the later G-VALUE gate.

| Order | Task | Title | Depends on |
| --- | --- | --- | --- |
| 1 | [TASK-001-01](EPIC-001/TASK-001-01.md) | Ratify baseline, UI brief and execution conventions | Baseline review |
| 2 | [TASK-001-02](EPIC-001/TASK-001-02.md) | Prove headless stack and native companion | TASK-001-01 |
| 3 | [TASK-001-03](EPIC-001/TASK-001-03.md) | Validate pairing and private ingress design | TASK-001-02 |
| 4 | [TASK-001-04](EPIC-001/TASK-001-04.md) | Prove useful JavaScript and host separation | TASK-001-03 |
| 5 | [TASK-001-05](EPIC-001/TASK-001-05.md) | Validate subscription adapter and exact source reads | TASK-001-04 |
| 6 | [TASK-001-07](EPIC-001/TASK-001-07.md) | Validate the two-project understanding workflow | TASK-001-05 |
| 7 | [TASK-001-06](EPIC-001/TASK-001-06.md) | Freeze contracts and close readiness gate | TASK-001-07 |
| 8 | [TASK-002-01](EPIC-002/TASK-002-01.md) | Implement profile identity and daemon lifecycle | EPIC-001 |
| 9 | [TASK-002-02](EPIC-002/TASK-002-02.md) | Implement SQLite repositories and immutable object storage | TASK-002-01 |
| 10 | [TASK-002-03](EPIC-002/TASK-002-03.md) | Implement local bootstrap and authenticated API sessions | TASK-002-02 |
| 11 | [TASK-002-04](EPIC-002/TASK-002-04.md) | Implement atomic directory import and publication | TASK-002-03 |
| 12 | [TASK-002-05](EPIC-002/TASK-002-05.md) | Implement query API, CLI and configuration authority | TASK-002-04 |
| 13 | [TASK-002-06](EPIC-002/TASK-002-06.md) | Verify service crash boundaries and foundation gate | TASK-002-05 |
| 14 | [TASK-003-01](EPIC-003/TASK-003-01.md) | Build shared frontend shell and transport adapters | EPIC-002 |
| 15 | [TASK-003-02](EPIC-003/TASK-003-02.md) | Implement Home, Library and result transfer UI | TASK-003-01 |
| 16 | [TASK-003-03](EPIC-003/TASK-003-03.md) | Implement the multi-page interactive Reader | TASK-003-02 |
| 17 | [TASK-003-04](EPIC-003/TASK-003-04.md) | Implement exact version and evidence context | TASK-003-03 |
| 18 | [TASK-003-05](EPIC-003/TASK-003-05.md) | Implement the thin Wails desktop companion | TASK-003-04 |
| 19 | [TASK-003-06](EPIC-003/TASK-003-06.md) | Verify responsive reader and cross-client gate | TASK-003-05 |
| 20 | [TASK-004-01](EPIC-004/TASK-004-01.md) | Implement project scopes and bounded source observation | EPIC-003 |
| 21 | [TASK-004-02](EPIC-004/TASK-004-02.md) | Implement text and region search | TASK-004-01 |
| 22 | [TASK-004-03](EPIC-004/TASK-004-03.md) | Implement canonical pinned references | TASK-004-02 |
| 23 | [TASK-004-04](EPIC-004/TASK-004-04.md) | Implement backlinks and separate related panels | TASK-004-03 |
| 24 | [TASK-004-05](EPIC-004/TASK-004-05.md) | Implement browser deep links and version navigation | TASK-004-04 |
| 25 | [TASK-004-06](EPIC-004/TASK-004-06.md) | Verify two-project knowledge navigation | TASK-004-05 |
| 26 | [TASK-005-01](EPIC-005/TASK-005-01.md) | Implement explicit version-specific review | EPIC-004 |
| 27 | [TASK-005-02](EPIC-005/TASK-005-02.md) | Implement anchored notes and conflict handling | TASK-005-01 |
| 28 | [TASK-005-03](EPIC-005/TASK-005-03.md) | Implement archive, trash and restore | TASK-005-02 |
| 29 | [TASK-005-04](EPIC-005/TASK-005-04.md) | Implement guarded manual purge and content GC | TASK-005-03 |
| 30 | [TASK-005-05](EPIC-005/TASK-005-05.md) | Implement coherent backup, portability export and protected restore | TASK-005-04 |
| 31 | [TASK-005-06](EPIC-005/TASK-005-06.md) | Verify personal/lifecycle workflows and recovery gate | TASK-005-05 |
| 32 | [TASK-006-01](EPIC-006/TASK-006-01.md) | Extend local jobs with provider attempts and reconciliation | EPIC-005 |
| 33 | [TASK-006-02](EPIC-006/TASK-006-02.md) | Implement configured source integration and selected snapshots | TASK-006-01 |
| 34 | [TASK-006-03](EPIC-006/TASK-006-03.md) | Implement the verified provider adapter | TASK-006-02 |
| 35 | [TASK-006-04](EPIC-006/TASK-006-04.md) | Implement Haeryong-owned generation skill | TASK-006-03 |
| 36 | [TASK-006-05](EPIC-006/TASK-006-05.md) | Implement region-aware source-grounded questions | TASK-006-04 |
| 37 | [TASK-006-06](EPIC-006/TASK-006-06.md) | Verify AI workflow, interruption and allowance boundaries | TASK-006-05 |
| 38 | [TASK-007-01](EPIC-007/TASK-007-01.md) | Implement controlled private ingress and endpoint setup | EPIC-006 |
| 39 | [TASK-007-02](EPIC-007/TASK-007-02.md) | Complete browser pairing and session management UX | TASK-007-01 |
| 40 | [TASK-007-03](EPIC-007/TASK-007-03.md) | Complete mobile/tablet workflow parity | TASK-007-02 |
| 41 | [TASK-007-04](EPIC-007/TASK-007-04.md) | Implement multi-device reconciliation and conflict UI | TASK-007-03 |
| 42 | [TASK-007-05](EPIC-007/TASK-007-05.md) | Verify headless-host source and provider boundaries | TASK-007-04 |
| 43 | [TASK-007-06](EPIC-007/TASK-007-06.md) | Close Stage A remote connected-reader gate | TASK-007-05 |
| 44 | [TASK-008-01](EPIC-008/TASK-008-01.md) | Implement scan inventory and deterministic structure checks | EPIC-007 |
| 45 | [TASK-008-02](EPIC-008/TASK-008-02.md) | Implement bounded relationship/topic candidate discovery | TASK-008-01 |
| 46 | [TASK-008-03](EPIC-008/TASK-008-03.md) | Implement region-scoped freshness assessment | TASK-008-02 |
| 47 | [TASK-008-04](EPIC-008/TASK-008-04.md) | Implement management overlays and proposal presentation | TASK-008-03 |
| 48 | [TASK-008-05](EPIC-008/TASK-008-05.md) | Implement conflict-safe approval, rejection and undo | TASK-008-04 |
| 49 | [TASK-008-06](EPIC-008/TASK-008-06.md) | Implement content drafts, full report and manual-maintenance gate | TASK-008-05 |
| 50 | [TASK-011-01](EPIC-011/TASK-011-01.md) | Implement document purpose and project-name metadata | EPIC-008 |
| 51 | [TASK-011-02](EPIC-011/TASK-011-02.md) | Implement fixed profile-local authoring and document updates | TASK-011-01 |
| 52 | [TASK-011-03](EPIC-011/TASK-011-03.md) | Add purpose filters and authoring metadata presentation | TASK-011-02 |
| 53 | [TASK-011-04](EPIC-011/TASK-011-04.md) | Extend the owned skill and Aquarium authoring contract | TASK-011-03 |
| 54 | [TASK-011-05](EPIC-011/TASK-011-05.md) | Verify purpose-aware authoring and revision workflows | TASK-011-04 |
| 55 | [TASK-009-01](EPIC-009/TASK-009-01.md) | Complete validated scheduling and policy controls | EPIC-011 |
| 56 | [TASK-009-02](EPIC-009/TASK-009-02.md) | Implement durable schedules and missed-run coalescing | TASK-009-01 |
| 57 | [TASK-009-03](EPIC-009/TASK-009-03.md) | Enforce per-run budgets and uncertain-outcome accounting | TASK-009-02 |
| 58 | [TASK-009-04](EPIC-009/TASK-009-04.md) | Enforce current restrictions during running jobs | TASK-009-03 |
| 59 | [TASK-009-05](EPIC-009/TASK-009-05.md) | Implement explicitly enabled retention execution | TASK-009-04 |
| 60 | [TASK-009-06](EPIC-009/TASK-009-06.md) | Verify unattended operation and close Stage C gate | TASK-009-05 |
| 61 | [TASK-010-01](EPIC-010/TASK-010-01.md) | Package reproducible service and desktop distributions | EPIC-009 |
| 62 | [TASK-010-02](EPIC-010/TASK-010-02.md) | Run migration, backup and destructive recovery qualification | TASK-010-01 |
| 63 | [TASK-010-03](EPIC-010/TASK-010-03.md) | Verify host boundaries and selected-device recovery | TASK-010-02 |
| 64 | [TASK-010-04](EPIC-010/TASK-010-04.md) | Qualify performance, Korean retrieval and resource behavior | TASK-010-03 |
| 65 | [TASK-010-05](EPIC-010/TASK-010-05.md) | Complete operator documentation and owner acceptance walkthrough | TASK-010-04 |
| 66 | [TASK-010-06](EPIC-010/TASK-010-06.md) | Close integrated release gate and publish handoff evidence | TASK-010-05 |
| 67 | [TASK-013-01](EPIC-013/TASK-013-01.md) | Extend use-haeryong skill to v1.3.0 with stack-diagram authoring guidance and sync v1.3.0 docs | EPIC-010 |
| 68 | [TASK-013-02](EPIC-013/TASK-013-02.md) | Add companion_skills metadata to release packaging, package contract, unit tests and intake docs | TASK-013-01 |
| 69 | [TASK-013-03](EPIC-013/TASK-013-03.md) | Verify companion-skill packaging, isolated Reader rendering and close the Epic gate | TASK-013-02 |
| 70 | [TASK-014-01](EPIC-014/TASK-014-01.md) | Amend the contracts and ADRs and publish the operation manifest | EPIC-013 |
| 71 | [TASK-014-02](EPIC-014/TASK-014-02.md) | Add the socket listener, the cockpit principal and client-context audit | TASK-014-01 |
| 72 | [TASK-014-03](EPIC-014/TASK-014-03.md) | Add the renderer shell-origin registry and principal-ended close | TASK-014-02 |
| 73 | [TASK-014-04](EPIC-014/TASK-014-04.md) | Add a third client transport and a consumable screen build | TASK-014-03 |
| 74 | [TASK-014-05](EPIC-014/TASK-014-05.md) | Record correlation context refs | TASK-014-04 |
| 75 | [TASK-016-01](EPIC-016/TASK-016-01.md) | Generate automated baseline coverage audit ledger and ratify disposition map | EPIC-014 |
| 76 | [TASK-016-02](EPIC-016/TASK-016-02.md) | Optimize nomination.go byte-identically, isolate worker port/renderer bands, and enable race-safe parallel runners | TASK-016-01 |
| 77 | [TASK-016-03](EPIC-016/TASK-016-03.md) | Build composable race-safe storagetest fakes and migrate internal/adapters/http/* tests out of persistence | TASK-016-02 |
| 78 | [TASK-016-04](EPIC-016/TASK-016-04.md) | Rebalance cmd/haeryong, localcontrol, and client CLI/adapter tests and split mixed allowlist files | TASK-016-03 |
| 79 | [TASK-016-05](EPIC-016/TASK-016-05.md) | Rebalance internal/application/* into unit, relocate real-DB specs to tests/integration/<domain>, and deduplicate sqlite/foundation | TASK-016-04 |
| 80 | [TASK-016-06](EPIC-016/TASK-016-06.md) | Atomically fold persistence into integration with three-tier structural guards and updated budgets/docs | TASK-016-05 |
| 81 | [TASK-016-07](EPIC-016/TASK-016-07.md) | Slim tests/e2e to happy paths and black-box-only scenarios with -race binary and parallel canonical F12 | TASK-016-06 |
| 82 | [TASK-016-09](EPIC-016/TASK-016-09.md) | Establish zero-external-component test infrastructure and adapter DI seams for unit and integration | TASK-016-07 |
| 83 | [TASK-016-10](EPIC-016/TASK-016-10.md) | Eliminate all real DB, FS, exec, socket, and sleep usage from tests/integration and push down to unit or pure in-memory integration | TASK-016-09 |
| 84 | [TASK-016-11](EPIC-016/TASK-016-11.md) | Eliminate all real DB, FS, exec, socket, and sleep usage from internal/adapters, internal/application, and cmd/haeryong | TASK-016-10 |
| 85 | [TASK-016-12](EPIC-016/TASK-016-12.md) | Re-audit tests/e2e for lower-layer pushdown and deduplication, and harden prepare guards to ban all 6 external components across unit and integration | TASK-016-11 |
| 86 | [TASK-016-08](EPIC-016/TASK-016-08.md) | Verify full 4-stage race-enabled gate (2x parallel stability), recalibrate final 3x budgets, sync docs, and close EPIC-016 | TASK-016-12 |
| 87 | [TASK-017-01](EPIC-017/TASK-017-01.md) | Amend contracts, ADRs, and configuration schema for configurable single-port Tailscale delivery | EPIC-016 |
| 88 | [TASK-017-02](EPIC-017/TASK-017-02.md) | Implement single-port opaque-sandbox renderer delivery for versions and drafts | TASK-017-01 |
| 89 | [TASK-017-03](EPIC-017/TASK-017-03.md) | Deliver configurable port and Tailscale ON/OFF lifecycle, accurate doctor, and host HTTP diagnostics | TASK-017-02 |
| 90 | [TASK-017-04](EPIC-017/TASK-017-04.md) | Unmask Reader and Draft delivery errors with mobile-readable diagnostics and recovery actions | TASK-017-03 |
| 91 | [TASK-017-05](EPIC-017/TASK-017-05.md) | Execute real Tailscale, configurable-port, and mobile/desktop verification gate and close EPIC-017 | TASK-017-04 |
| 92 | [TASK-018-01](EPIC-018/TASK-018-01.md) | Add DraftView metadata projection, locked default_page precedence, POST draft reject, and Gul single-gateway remote enforcement | EPIC-017 |
| 93 | [TASK-018-02](EPIC-018/TASK-018-02.md) | Neutralize owned skill to v1.4.1, verify headless/Companion/cockpit gates, and publish Gul producer contract record | TASK-018-01 |
| 94 | [TASK-019-01](EPIC-019/TASK-019-01.md) | Harden orchestrator status reporting, E2E failure-artifact retention, and deterministic HTTP/UDS readiness probes | EPIC-018 |
| 95 | [TASK-019-05](EPIC-019/TASK-019-05.md) | Restructure Makefile, run_checks.py, checklayers, TESTING.md, and .gaori/tester.yaml into make test and make test-deploy | TASK-019-01 |
| 96 | [TASK-019-02](EPIC-019/TASK-019-02.md) | Extract runDaemon (main.go:268-527) for controlled_ui_launcher_test.go deduplication and isolate host env, GitVerifier, spool, and core worker Clock seams | TASK-019-05 |
| 97 | [TASK-019-03](EPIC-019/TASK-019-03.md) | Remove prose, Markdown-table scraping, and raw source-hash tests in favor of behavioral contracts and synthetic validator fixtures | TASK-019-02 |
| 98 | [TASK-019-04](EPIC-019/TASK-019-04.md) | Scope checklayers for 1-B local SQLite int, retire ordered SQL-regex mocks, clean up 4 live/replay manual labels, and verify rev 1 -> rev 31 populated migrations | TASK-019-03 |
| 99 | [TASK-019-06](EPIC-019/TASK-019-06.md) | Author vp-8 verification profile, wire mandatory test-deploy Epic/release anti-erosion gates, verify both pipelines, and close EPIC-019 | TASK-019-04 |
| 100 | [TASK-012-01](EPIC-012/TASK-012-01.md) | Make provider identity and attempt audit provider-neutral | EPIC-019 |
| 101 | [TASK-012-02](EPIC-012/TASK-012-02.md) | Add the manager tool server and proposal intake | TASK-012-01 |
| 102 | [TASK-012-03](EPIC-012/TASK-012-03.md) | Add owner personas, the fixed role contract and scoped notes | TASK-012-02 |
| 103 | [TASK-012-04](EPIC-012/TASK-012-04.md) | Add manager runs, lifecycle proposals and policy categories | TASK-012-03 |
| 104 | [TASK-012-05](EPIC-012/TASK-012-05.md) | Own a Dolgorae instance and implement the gated session adapter | TASK-012-04 |
| 105 | [TASK-012-06](EPIC-012/TASK-012-06.md) | Deliver manager and workspace-writing sessions on three providers | TASK-012-05 |
| 106 | [TASK-012-07](EPIC-012/TASK-012-07.md) | Verify the assembled wiki-manager workflow and close the gate | TASK-012-06 |
| 107 | [TASK-015-05](EPIC-015/TASK-015-05.md) | Verify the assembled cockpit profile with a real Gul shell | EPIC-014, EPIC-012 |
| 108 | [TASK-015-01](EPIC-015/TASK-015-01.md) | Move browser-driven verification off the trusted web UI | TASK-015-05 |
| 109 | [TASK-015-02](EPIC-015/TASK-015-02.md) | Remove trusted UI serving, Browser Connect pairing and browser-only configuration | TASK-015-01 |
| 110 | [TASK-015-03](EPIC-015/TASK-015-03.md) | Retire the Companion and Haeryong web screens after Gul native UI parity | TASK-015-02 |
| 111 | [TASK-015-04](EPIC-015/TASK-015-04.md) | Qualify the headless release and close the gate | TASK-015-03 |

[TASK-008-06](EPIC-008/TASK-008-06.md) is done under delegated bounded member
acceptance, with its evidence and limits in the
[maintenance generation record](../testing/maintenance-generation.md).
The separate [assembled gate](../testing/epic-008-maintenance-gate.md) records
EPIC-008 completion after actual overall acceptance. Member proof keeps its
original scope and establishes no physical-device qualification.

[TASK-009-01](EPIC-009/TASK-009-01.md) is `done` under delegated member acceptance
and committed at `f4235b6725c8c09c52286dd05b37dc57d3bfcd3a`.
[TASK-009-02](EPIC-009/TASK-009-02.md) is `done` under delegated member
acceptance at SQLite schema revision 28 (on base
`f4235b6725c8c09c52286dd05b37dc57d3bfcd3a`); its focused Go/contract/browser/E2E/native
checks, controlled real-daemon registration replay, passing canonical
`make test KEEP_GOING=1` common gate (`15` commands, `1,619` selected Go `It`
cases + `6` suite hooks, `373` Python cases including `T00902` E2E in `193.7s`
on the frozen `T02-RESULT-C03` source, distinct from the subsequent factual-only
documentation overlay), four-role independent confirmation, `6/6` original Task
Goal `achieved` assessment and preserved historical failures/limits are recorded
in [scheduled configuration evidence](../testing/scheduled-configuration.md#task-009-02-durable-schedules-and-missed-run-coalescing).
Its normal completion commit at `e46dd6ae4a4df70e2bd5e2a568a5509a6b9eb42c` and
native finalization preceded `TASK-009-03`.
[TASK-009-03](EPIC-009/TASK-009-03.md) is `done` under delegated member
acceptance on base `e46dd6ae4a4df70e2bd5e2a568a5509a6b9eb42c` at SQLite schema
revision 28 (zero DDL migration; accepted `C08` `sha256:02029cbf…` over tested
`C07` `sha256:9304b301…`, with `C08` documentation integrity separately verified
and all `1,424` non-overlay product and test inputs identical to `C07`).
[Scan AI budget evidence](../testing/scan-ai-budgets.md) records the passing
authoritative `C07` 5-stage/15-command canonical `make test KEEP_GOING=1` common
gate (`1,637` Go cases including `1,308` mandatory persistence once and `375`
Python cases including `T00903` in `72.464s`), `C07` focused `-race` `6/6`,
controlled native Wails `15/15`, and unchanged-source headless Chrome retry pass
(with the first `C07` Chrome HTTP 409/Reader timeout and earlier common failures
preserved, Chrome cause/frequency unestablished), four passed scoped affected
assessments, and independent original Task Goal `6/6` `achieved` (`TE`'s
`O-C05-1` fenced-cancel part satisfied; current restrictions on the unfenced
path belong to `TASK-009-04`). The verified local `TASK-009-03` completion
commit and native handoff precede `TASK-009-04` (neither is asserted as executed
now); `TASK-009-04` through `TASK-009-06`, Stage C, and Master's overall Epic
acceptance remain future.

The preceding sentences retain the historical `TASK-009-03` checkpoint (`TASK-009-03`
is committed at `cd2e3b31bb9ea6428d65490c2da9369f75be0d18`). [TASK-009-04](EPIC-009/TASK-009-04.md)
is `done` under delegated member acceptance on base `cd2e3b31bb9ea6428d65490c2da9369f75be0d18`
at SQLite schema revision 28 (zero DDL migration; accepted bounded D2
`sha256:a172991598a7873b7866df2ef3b656424eab9f75dee731569ed466ea58c54bc1` over tested
C11 `sha256:eff77aab57ccb7fc704f73d8256ad408f0df3eade8397932a923832f8521effe`).
[Running-job restriction evidence](../testing/running-job-restrictions.md) records
the passing C11 5-stage/15-command canonical `make test KEEP_GOING=1` common gate
(`8,981,179` ms, `1,645` Go `It` cases + `6` suite hooks, `376` Python cases
including `T00904` `E1–E4` in `143.094s`), focused `14/14` SQLite persistence
`-race`, controlled Native Wails (`18.955s`, `16/16` probes) and Headless Chrome
(`16.745s`, zero live product-provider calls and no physical-device execution),
preserved historical C1–C10 negatives and limits, independent original Task Goal
`6/6` `achieved`, strict current composition (`17` report references / `180` exact
original closures), and Coordinator product review and delegated member acceptance.
Verified local `TASK-009-04` completion commit and native handoff precede
`TASK-009-05` (neither is asserted as executed yet); `TASK-009-05`, `TASK-009-06`,
Stage C, and Master's overall Epic acceptance remain future.

The preceding sentences retain the historical `TASK-009-04` checkpoint (`TASK-009-04`
is committed at `fc584790e668b3f7c69b24fa3e92df9e8f459426`). [TASK-009-05](EPIC-009/TASK-009-05.md)
is `done` under Coordinator delegated member acceptance on base
`fc584790e668b3f7c69b24fa3e92df9e8f459426` at SQLite schema revision 29
(accepted exact C7 target
`sha256:21a1bf18f36ea1a8024c59fc2eff7d33e06cfecdf2adac9c83df6336b96d7a54`).
[Retention execution evidence](../testing/retention-execution.md) records the
passing exact C7 5-stage Canonical Common (`9,756,800` ms, exit `0`, `1,668` Go
specs = `232` unit + `103` integration + `1,333` persistence, and `378` Python
tests = `135` unit + `126` integration + `117/117` E2E including retention E1
`#87` with owner/scoped workflow `job.read` visibility and fixed restarted
search `#115`), applicable C5 serial controlled Chrome (`44` cases) and offline
native Wails (`15+10`) receipts (zero live product-provider calls and zero
physical-device execution), preserved historical C1–C6 negatives and
diagnostics, strict current independent composition, and independent original
`6/6` Task Goal `achieved`. This post-acceptance factual record overlay
receives separate affected documentation checks without claiming a fresh
backend common rerun. This member is accepted under delegated authority and its
local completion commit and native handoff follow (neither is asserted as
already performed); `TASK-009-06`, Stage C, Master's overall Epic acceptance,
and release/physical work keep their original ownership.

The preceding sentences retain the historical `TASK-009-05` checkpoint (`TASK-009-05`
is committed at `891a718c7625012543e9b4df5c0084286cc722ac`). [TASK-009-06](EPIC-009/TASK-009-06.md)
is `done` under Coordinator delegated member acceptance on base
`891a718c7625012543e9b4df5c0084286cc722ac` at SQLite schema revision 29 and
frontend inputs digest `658999809b84` (accepted exact C2 target
`sha256:143a62cdaa4b1b6491203108fa2119fb68afda3f79b61b5081046f8567e05400`, zero
production non-test edits and `1,449` non-record behavior/input rows
byte-identical to C1 Common target `sha256:fded0ba25ba63fdb5a31e76d7218ed2f73ba8e37917479dc7f0f92bd513c8ac5`).
[Unattended operation evidence](../testing/unattended-operation.md) records the
passing C1 5-stage Canonical Common (`9,549,458` ms, exit `0`, `1,668` Go =
`232` unit + `103` integration + `1,333` persistence including `freshness_test.go:906-1045`,
and `379` Python = `135` unit + `126` integration + `118/118` E2E including `#110`
no-provider coverage and `#118` Stage C E2E), the separate off-product scratch-only
HTTP `200` version-coverage probe, serial offline Chrome/Wails Pair B + Chrome
`--offline-notes-only` + carried Pair A Settings (`unknown_impact: false`),
preserved historical prerequisite pre-Common `exit 2`, `r1`–`r6` failed/interrupted
runs, Chrome socket `EINVAL` diagnostic, original first `TE` `TE-R1-01` finding
(with `TE-R1-02` plan-drift disclosure) and same-author affected `TE` closure,
strict current independent C2 composition (`ready`), and `5/5` original Task Goal
`achieved` (controlled host, browser/Wails, zero live product-provider calls,
zero physical-device execution, zero new public endpoints). This post-acceptance
factual record overlay receives Coordinator affected `docs-integrity` without
repeating Canonical Common; `TASK-009-06`'s local completion commit and native
handoff follow without claiming either already performed, and `EPIC-009` remains
`in_progress` pending Stage C whole-Epic integration/audit, Master overall
acceptance, closeout/dossier retirement, and `EPIC-010` release work.

The [execution protocol](../execution-protocol.md) owns the shared definition of done and evidence semantics. Each task contains its unique checks; acceptance IDs indicate contribution until the complete owning-stage scenario passes.
