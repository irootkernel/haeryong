# Sequential roadmap

The explicit nineteen-Epic order preserves existing IDs. The owner-adopted authoring extension runs EPIC-008 -> EPIC-011 -> EPIC-009 -> EPIC-010, the completed companion stack-diagram authoring extension EPIC-013 follows EPIC-010 for the `v0.1.1` cycle, the completed offline cockpit service profile EPIC-014 follows EPIC-013, the completed test-pyramid restructuring EPIC-016 follows EPIC-014, the completed single-port configurable Tailscale runtime and diagnostics extension EPIC-017 follows EPIC-016, the completed Gul-native UI and single-gateway backend readiness extension EPIC-018 follows EPIC-017, the completed production testability seams, behavioral test migration, and two-tier verification pipeline EPIC-019 follows EPIC-018, the completed wiki-manager extension EPIC-012 follows EPIC-019, and the in-progress trusted UI retirement EPIC-015 follows EPIC-012; numbering is not execution order. The [D-08 personal-tool amendment](changes/2026-10-10-personal-tool-revision.md) and [D-09 directory-results amendment](changes/2026-10-10-directory-results-revision.md) govern gate applicability: multi-page result directories, ordinary html_js_v1 JavaScript, no arbitrary artifact-size/file-count cap, convenient remembered owner access and focused data/host checks are the baseline. [EPIC-001](epics/EPIC-001.md#prepared-closeout-record) is **Completed** after actual Master overall acceptance and closeout commit `167559cb401d0841349be611db38359c1e6d45c3`; its canonical Epic status is `done`; [G-STACK](testing/stack-spike.md) records `pass` for the declared macOS/Linux ARM64 combination; [G-AUTH](testing/auth-ingress-spike.md) records `pass` for the bounded one-owner/private-HTTPS experiment; [G-VIEW](testing/viewer-spike.md) records `pass`; [G-AI](testing/provider-source-spike.md) records bounded `pass`; [G-VALUE](testing/knowledge-value-spike.md) records bounded `pass`; [G-CONTRACT](testing/contract-freeze.md) records bounded `pass`, and macOS/Linux AMD64 release workflows remain untested. The [1.6.0 Grok reconciliation](changes/2026-10-11-grok-reconciliation.md) includes D-10's approved extra tailnet-only renderer-port experiment. Durations are not inferred from task counts: measure the initial experiments and actual delivery before publishing schedule forecasts.

## Execution order

| Order | Epic | Stage | Exit result |
| --- | --- | --- | --- |
| 1 | [EPIC-001: Value, contracts and critical-risk validation](epics/EPIC-001.md) — **Completed** | A | G-STACK, G-AUTH, G-VIEW, G-AI, G-VALUE and G-CONTRACT all pass for the selected personal-tool implementation and recorded available environment, using the current owner-amended applicability. Evidence collection alone, a recorded failure, a blocked test or a fixture substituted for required real proof cannot close this Epic. |
| 2 | [EPIC-002: Go service and storage foundation](epics/EPIC-002.md) — **Completed** | A | A selected directory with multiple HTML pages imports without compulsory metadata or arbitrary size/count caps and reopens with all file paths/bytes intact. Principal-scoped receipts, streamed/resumable transport, local jobs, revisioned events, object pins and auth/config recovery are real; crash/flush faults cannot publish incomplete data, duplicate mutations or expose unauthorized results. |
| 3 | [EPIC-003: Shared reader and Wails client](epics/EPIC-003.md) — **Completed** | A | The shared UI navigates every page of an exact directory version and runs useful html_js_v1 JavaScript/modules in browser and Wails. Nested relative links, page-local context and on-demand files work without a whole-directory render envelope. Generated frames have no host DOM/token/native authority; browser-permitted networking works and broken pages have a recovery path. |
| 4 | [EPIC-004: Connected wiki and search](epics/EPIC-004.md) — **Completed** | A | Two-project real-sample search and exact-region reuse work; canonical backlinks and metadata obey access/lifecycle policy. The approved exact-revision reader checks imported evidence without AI, preserves original evidence plus separate verification/history, and sets scoped reassessment_required for direct changes with indirect/missing-source limits. |
| 5 | [EPIC-005: Personal review, annotations and lifecycle](epics/EPIC-005.md) — **Completed** | A | Original page-exact notes, whole-version Review and pinned links survive new versions, restart and protected recovery. Purge preserves active/shared/source/read-pinned objects; complete directory export preserves every selected path/file byte and exact anchors. Restored device tokens remain invalid and restored exposure, source/provider and automation preferences receive normal owner review before affected work resumes. |
| 6 | [EPIC-006: Haeryong skill, durable AI work and Q&A](epics/EPIC-006.md#prepared-closeout-record) — **Completed** | A | One supported real subscription provider generates/imports explanations and answers with exact evidence through the knowledge-quality workflow. Cancellation, same-daemon attempt fencing, orphan/unknown outcomes, remembered source/provider choices and explicit personal-state boundaries pass; external-agent permissions are described honestly. |
| 7 | [EPIC-007: Private remote web and multi-device operation](epics/EPIC-007.md) | A | C01–C09, M08, M10, M14 and M15–M20 pass under current owner-amended applicability for the selected Stage A environment and real knowledge-quality corpus. Actual private second-device reading/notes/review/Q&A, useful JavaScript, host/native separation, headless lifetime and reconnect consistency are demonstrated. |
| 8 | [EPIC-008: Manual AI wiki maintenance](epics/EPIC-008.md) | B | Manual scans report actual captured structural/semantic coverage and pass the labeled knowledge-quality corpus. Only policy-authorized overlays apply; pinned/rejected decisions and old review/provenance remain intact, and content drafts are unpublished until explicitly authorized. |
| 9 | [EPIC-011: Purpose-aware authoring and revision workflows](epics/EPIC-011.md#canonical-outcomes) — **Completed** | Before C | Purpose/project metadata and discovery, fixed profile-local authoring, same-document revision and one purpose-aware skill pass their actual host/reader/recovery checks without project writes or loss of accepted Maintenance guards. |
| 10 | [EPIC-009: Periodic operation and configurable retention](epics/EPIC-009.md#canonical-outcomes) — **Completed** | C | Configured schedules, coalescing, budgets and retention run without desktop presence. Attempts remain accounted under cancellation/orphan uncertainty; current restrictions, source/read/backup pins and restore safety stay enforced. |
| 11 | [EPIC-010: Integrated verification and distribution](epics/EPIC-010.md#canonical-outcomes) — **Completed** | Release | Inherited scenarios under current owner-amended applicability, supplemental cases and knowledge-quality gates pass for the selected release environment. Relevant earlier checks repeat as regression; required host/session, data-loss and quality failures block release without adding unselected-platform certification. |
| 12 | [EPIC-013: Companion stack-diagram authoring guidance and release metadata](epics/EPIC-013.md#canonical-outcomes) — **Completed** | Post-release (`v0.1.1`) | `use-haeryong` v1.3.0 guides external authoring agents to use externally installed `caru-ini/stack-diagram` for `plan`/`result_report` architecture diagrams with graceful fallback; `compatibility.json` declares strictly additive `companion_skills` for Aquarium `dev-setup-global` adoption; self-contained diagram HTML renders reliably in isolated Reader origins with zero non-loopback egress when blocked, zero `~/.agents/skills/` or `~/.claude/skills/` mutation and zero Node.js/Python runtime coupling. |
| 13 | [EPIC-014: Cockpit service profile for Gul](epics/EPIC-014.md#canonical-outcomes) — **Completed** | Post-release (`v0.1.1`) | Gul reaches Haeryong over an owner-only socket as the owner's cockpit, discovers a classified operation manifest and uses the existing operations with receipts, preconditions and events. A registered shell is the parent of the isolated renderer on local and privately mapped origins without weakening isolation, verified offline with a labelled fixture shell, and every existing Haeryong surface keeps passing its accepted checks. The Epic closes on Haeryong's own deliverables (`93391df`, Gul Gate K2 producer record published); the real Gul observation is EPIC-015's first Task. |
| 14 | [EPIC-016: Test pyramid restructuring, deduplication, and race-safe verification gate](epics/EPIC-016.md#canonical-outcomes) — **Completed** | Post-release | Headless verification follows a race-enabled three-layer architecture across four stages (`prepare`, `unit`, `integration`, `e2e`) with `persistence` retired, all 6 external components (real SQLite DB, real `git`, real OS subprocesses/signals, real disk FS, real TCP/UDS sockets, real wall-clock sleeps) banned across both Go `unit` and Go `integration` via offline mocks/stubs/fakes under permanent `prepare` guards (with Master's narrow 2026-12-08 Python meta-tooling self-test exemption), real external components reserved exclusively for deduplicated `e2e`, bounded parallel execution with disjoint worker port/renderer-pool bands, and two consecutive passing runs of `make test` and `make test KEEP_GOING=1`. |
| 15 | [EPIC-017: Single-port configurable local and Tailscale runtime, isolated delivery, and actionable diagnostics](epics/EPIC-017.md#canonical-outcomes) — **Completed** | Post-release | Local and Tailscale access share one configurable port (`network.listener.port`, default `9270`) controlled by a Tailscale ON/OFF switch, delivering published versions and unpublished drafts via opaque-sandbox capability routes (`/r/{session_token}/...`, `/rd/{session_token}/...`) without per-version `renderer_mappings` or `ledger.json` Catch-22 deadlocks; Reader/Draft errors surface unmasked mobile diagnostics correlated with scrubbed host rejection logs; canonical 4-stage `make test` (`36/36` E2E) and local/Tier-1 Chrome 159 gates passed, Master verified live Tailscale/mobile viewing on `:9270`, and Master accepted `EPIC-017` on `2026-12-17` with recorded limits. |
| 16 | [EPIC-018: Gul-native UI and single-gateway backend readiness](epics/EPIC-018.md#canonical-outcomes) — **Completed** | Post-release | `DraftView` projects optional `title` and `default_page` with pre-projection `ETag` byte-identity and zero SQLite migration; a shared ordinary-HTML helper locks `default_page` precedence across create/replace/generate; `POST /api/v1/drafts/{id}/reject` (`remote: true`, `draft.write`) pairs with promoted remote Gul Draft Preview (`/rd/{token}/`) and Publish while `PATCH /api/v1/drafts/{id}` stays `remote: false`; non-discovery cockpit routes enforce single-value `Aquarium-Origin` (`400`) and generic `!op.Remote` refusal (`403`); `use-haeryong` `1.4.1` is surface-neutral; and canonical `make test`, offline Companion `desktop/readerfacade`, opt-in Chrome fixture verification, and the Gul Producer Contract Delivery Record pass without touching `frontend/` or `desktop/`. |
| 17 | [EPIC-019: Production testability seams, behavioral test migration, and two-tier verification pipeline](epics/EPIC-019.md#canonical-outcomes) — **Completed** | Post-release | Internal `runDaemon` (`main.go:268-527`, keeping `os.Unsetenv` in `run()`'s `daemon run` branch) deduplicates `controlled_ui_launcher_test.go` via concrete `*foundation.Store` and scan hooks without a monolithic `Store` interface or weakened production security pins, paired with host-environment, `GitVerifier`, spool, and core worker/transport `Clock` seams; brittle prose/table-scraping/raw-source-hash and ordered SQL-regex `sqlmock` tests are replaced by behavioral contracts and file-level `1-B` local-SQLite `int` checks (keeping 100% zero network/subprocess/signal/real-clock enforcement across all `unit` and `int`, reclassifying 4 build-tagged live/replay files to `manual_provider_*`, and proving populated `rev 1 -> rev 31` forward/rollback migrations); `0700`-protected E2E failure logs/profiles are retained without `.status.json` child-error masking; and routine `make test` (`test-prepare` [with 4-OS/arch cross-build] `-> test-unit -> test-int -> test-e2e` [`test-e2e-system -> test-e2e-ui`]) and mandatory closeout/release `make test-deploy` (`test-prepare -> deploy-unit -> deploy-int -> deploy-e2e` with 5 workload reports and `-race` `check_cockpit_renderer.py`, zero `test-offline` target) both pass cleanly under `-race`, accepted by Master on `2026-12-23`. |
| 18 | [EPIC-012: Provider-neutral wiki manager through Dolgorae](epics/EPIC-012.md#canonical-outcomes) — **Completed** | Post-release | A manager session on Codex, Claude and Agy through the owned Dolgorae instance explores the wiki with Haeryong's tools and proposes links, topics, corrections and lifecycle changes under the current policy. Each provider runs under its gates or is refused with recorded evidence; exact versions, references and owner decisions survive every edit path, and the predeclared knowledge-quality criteria are met on a real corpus. |
| 19 | [EPIC-015: Trusted web UI and Browser Connect pairing retirement](epics/EPIC-015.md) — **In progress** | Post-release, after Gul parity | All five ordered member Tasks are delivered pending independent Whole-Epic Validation and Master closeout approval: real-Gul verification against Gul E32-T3 `5624be70` ([TASK-015-05](tasks/EPIC-015/TASK-015-05.md), [cockpit-real-gul-gate.md](testing/cockpit-real-gul-gate.md)), parity record and restated common test contract ([TASK-015-01](tasks/EPIC-015/TASK-015-01.md)), trusted UI/pairing/Tailscale-switch retirement at schema revision `36` ([TASK-015-02](tasks/EPIC-015/TASK-015-02.md), [trusted-ui-retirement.md](testing/trusted-ui-retirement.md)), Companion (`desktop/`)/web-screen/`frontend/consumable` retirement with headless-only packaging and retained `haeryong-loader-v3` ([TASK-015-03](tasks/EPIC-015/TASK-015-03.md), [companion-screen-retirement.md](testing/companion-screen-retirement.md)), and migration qualification across all three predecessors (`v0.1.0` rev `29` rebuilt from tag `4677c3e0`, `k10-haeryong-epic018` rev `31`, and `haeryong-epic012` rev `35` -> rev `36`), real Gul `5624be70` walkthrough, protected restore, fault checks, release/operator docs, and sequential `make test` + `make test-deploy` ([TASK-015-04](tasks/EPIC-015/TASK-015-04.md), [epic-015-headless-retirement-gate.md](testing/epic-015-headless-retirement-gate.md)). |

## Companion stack-diagram authoring extension

[EPIC-013](epics/EPIC-013.md#canonical-outcomes) is **Completed** after actual Master overall acceptance of its verified closeout (`EPIC-010 -> EPIC-013 -> EPIC-014 -> EPIC-016 -> EPIC-012 -> EPIC-015`). All three members (`8a0b5568abbab24bf438089c9c8cb701b54fb786`, `051f631dee7e12183afea2beb49cf78258bea58d`, `fd6b67da5362973b757c1b0b9019cacf378ffa49`), whole-Epic validation remediation (`256e7aa386ac2075a03b1c45caececbcaf4018eb`), and owner-directed `SKILL.md` refinement (`496b649310cdd132abd5958b41bbdd100b38deb1`) upgraded `skills/use-haeryong/SKILL.md` to v1.3.0 with `caru-ini/stack-diagram` authoring guidance, declared strictly additive `companion_skills` metadata in `compatibility.json` (schema owned by `docs/contracts/package.md`) and derived intake docs, and verified candidate `0.1.1-rc.1` packaging, isolated Reader rendering of self-contained diagram HTML, and the canonical `make test` gate ([assembled gate record](testing/epic-013-companion-skill-gate.md)). Haeryong neither installs nor executes `stack-diagram`, preserves Decision 5's no-global-edit and byte-identical bundling invariants, adds no Node.js/Python runtime dependency, and keeps AI off by default. [Canonical Outcomes](epics/EPIC-013.md#canonical-outcomes) promote the durable integration and Aquarium handoff map prior to approved sole-consumer dossier retirement.

## Gul cockpit service profile extension

[EPIC-014](epics/EPIC-014.md#canonical-outcomes) is **Completed** after actual Master overall acceptance of its verified closeout across all five offline members (`7491800`, `ec4b233`, `6d302d2`, `4bab904`, `93391df`), leaving the trusted web UI, Browser Connect pairing, the CLI, owned skill `1.4.0` and the frozen Companion regression-free and keeping AI off by default. Its [assembled cockpit gate](testing/epic-014-cockpit-gate.md) records the Gul Gate K2 producer delivery (`93391dff79d65f6f696c8c6758d0d7abbe864d09`, R1-19 `schema.json` `sha256:d1123e44...`, `operation-manifest.json` `sha256:cc9dfc8a...`, and `frontend/consumable/` `1.0.0` `build_sha256` `sha256:c299906f...` / `interface_sha256` `sha256:3290fd08...`) and retained qualification limits, opening Gul Gate K2 (E21) and [EPIC-012](epics/EPIC-012.md). Under D39 and D45 the assembled run against a real Gul shell remains [TASK-015-05](tasks/EPIC-015/TASK-015-05.md) inside [EPIC-015](epics/EPIC-015.md) (which retains the shared [execution dossier](todo/TODO-EPIC-014-gul-cockpit.md) and starts removal only after verified Gul parity covering EPIC-012 surfaces as well).

## Test-pyramid restructuring (`EPIC-016` completed)

[EPIC-016](epics/EPIC-016.md#canonical-outcomes) is **Completed** after actual Master overall acceptance on 2026-12-08 across all twelve ordered members (`5176c17`, `6fae826`, `8ee9c0a`, `b35a391`, `cb59253`, `1c0ab9a`, `824ccbe`, `3f09ee4`, `150b748`, `0857100`, `0b4a7cf`, `e2abc85`) under the [2026-12-05](decisions.md#owner-amendment-2026-12-05-test-pyramid-restructuring-deduplication-and-race-safe-verification-gate) and [2026-12-08](decisions.md#owner-amendment-2026-12-08-zero-external-components-in-unit-and-integration-with-non-overlapping-layers) owner amendments (`EPIC-014 -> EPIC-016 -> EPIC-012 -> EPIC-015`). Its [assembled gate record](testing/epic-016-test-pyramid-gate.md) records the retired `persistence` stage, permanent zero-allowlist 6-component `prepare` guards across Go `unit` (`1,124` specs) and pure in-memory Go `integration` (`412` specs) plus production `internal/testutil` isolation, Master's narrow Python meta-tooling self-test exemption (`test_orchestration.py`, `test_purpose_authoring_corpus.py` [`tmp_path` disk I/O only], `test_validate_docs.py`, opt-in `test_cockpit_contract.py` Gul probe), deduplicated parallel `-race` `e2e` (`36` cases), final `3×` hang-guard budgets, two consecutive passing full 4-stage runs (`make test` and `make test KEEP_GOING=1`, `0` skips, `0` data races, `7/7` structured reports), and accepted bounded residuals. [Canonical Outcomes](epics/EPIC-016.md#canonical-outcomes) promote the durable test-architecture ownership prior to approved sole-consumer dossier retirement; AI remains off by default. Under the subsequent [2026-12-16](decisions.md#owner-amendment-2026-12-16-single-port-configurable-tailscale-runtime-actionable-diagnostics-and-complete-ui-redesign) and [2026-12-17](decisions.md#owner-amendment-2026-12-17-gul-single-ui-ownership-single-external-gateway-and-narrowed-epic-018-readiness) owner amendments, [EPIC-017](epics/EPIC-017.md) and narrowed [EPIC-018](epics/EPIC-018.md) execute immediately after `EPIC-016` and ahead of [EPIC-012](epics/EPIC-012.md) (`EPIC-016 -> EPIC-017 -> EPIC-018 -> EPIC-012 -> EPIC-015`).

## Single-port Tailscale runtime (`EPIC-017` completed) and narrowed Gul backend readiness (`EPIC-018` completed)

[EPIC-017](epics/EPIC-017.md#canonical-outcomes) is **Completed** after actual Master overall acceptance on `2026-12-17` across all five ordered members (`41baf5a`, `9dce7cd`, `8391b18`, `b1d48a4`, `f415341`), whole-Epic cross-Task integration remediation (`5f82732`), and the parallel E2E `F12SearchProbe` timing fix (`b24aa04`) under the [2026-12-16 owner amendment](decisions.md#owner-amendment-2026-12-16-single-port-configurable-tailscale-runtime-actionable-diagnostics-and-complete-ui-redesign) and [W1/N1 pre-freeze ratification](decisions.md#owner-execution-direction-2026-12-16-epic-017-pre-freeze-probe-ratification-w1n1-and-local-verified-execution-scope). Its [assembled exit gate](testing/epic-017-single-port-tailscale-gate.md) records single-port opaque-sandbox `/r/{token}/` & `/rd/{token}/` delivery with N1 nested `stack-diagram` hydration, configurable `network.listener.port` + Tailscale ON/OFF auto-reconciliation, permanent historical renderer-origin reservation, LaunchAgent migration/rollback, 5-state `haeryong doctor --json`, exit-2 `auth sessions`, outermost `request_id` scrubbed `RejectionLog`, unmasked mobile `<DeliveryErrorCard>` diagnostics, full passing canonical 4-stage `make test` (`exit 0`, `36/36` E2E, `SC20` `n=127`), `661/661` frontend unit tests, byte-identical `host-contract.d.ts`, frozen Companion parity, Master's live Tailscale + physical mobile viewing confirmation on `https://karl-mbp-m5-pro.tailda92d7.ts.net:9270`, and honestly recorded remaining unexecuted remote/Safari matrix legs. [Canonical Outcomes](epics/EPIC-017.md#canonical-outcomes) promote the durable contract prior to approved sole-consumer dossier retirement; AI remains off by default.

[EPIC-018](epics/EPIC-018.md#canonical-outcomes) is **Completed** after actual Master overall acceptance on 2026-12-18 across its two ordered offline Tasks ([TASK-018-01](tasks/EPIC-018/TASK-018-01.md) `7bcd9ffecfe6b1cd2b48d6a005754d0013d32051` and [TASK-018-02](tasks/EPIC-018/TASK-018-02.md) `d3c191daec41f12f58371b539be356393782bd80`) and Whole-Epic Validation remediation (`330c696c633edf13491a909db5b36a194826b4d3`) under the [2026-12-17 owner amendment](decisions.md#owner-amendment-2026-12-17-gul-single-ui-ownership-single-external-gateway-and-narrowed-epic-018-readiness). Its [assembled gate record](testing/epic-018-gul-readiness-gate.md) publishes the reproducible Gul Producer Contract Delivery Record (`schema.json`, `operation-manifest.json`, `response-sensitivity.json`, and surface-neutral `use-haeryong` `v1.4.1` SHA-256 digests), full 4-stage `make test` (`0` skips, `0` data races) + post-remediation `1,148` Go unit / `418` Go integration checks, unchanged `frontend/`/`internal/webassets/`/`desktop/` guard (`ff385c1`), offline Companion `desktop/readerfacade` compatibility, final-binary Chrome 159 `check_cockpit_renderer.py`, and explicit qualification limits (`TASK-015-05` real Gul observation, `M14` Wails matrix `unverified`, `~/.agents/skills/` host sync). [Canonical Outcomes](epics/EPIC-018.md#canonical-outcomes) promote the durable delivery record prior to approved sole-consumer retirement of `TODO-EPIC-018-gul-readiness.md`; AI remains off by default, and [EPIC-019](epics/EPIC-019.md) opens next (`EPIC-017 -> EPIC-018 -> EPIC-019 -> EPIC-012 -> EPIC-015`).

## Completed testability seams, behavioral test migration, and two-tier verification pipeline (`EPIC-019`)

[EPIC-019](epics/EPIC-019.md#canonical-outcomes) is **Completed** after independent Whole-Epic Validation v3 (`EE.EPIC-019.continuous`: `pass`; `herdr-review(claude opus high)`: `COMMENT`, `High 0`) and explicit Master overall acceptance on `2026-12-23` across all six ordered members ([TASK-019-01](tasks/EPIC-019/TASK-019-01.md) `3f942451`, [TASK-019-05](tasks/EPIC-019/TASK-019-05.md) `52ab0ddf`, [TASK-019-02](tasks/EPIC-019/TASK-019-02.md) `be2cf840`, [TASK-019-03](tasks/EPIC-019/TASK-019-03.md) `a57e9af6`, [TASK-019-04](tasks/EPIC-019/TASK-019-04.md) `f16db032`, [TASK-019-06](tasks/EPIC-019/TASK-019-06.md) `082d6863`) under the [2026-12-22 owner amendment](decisions.md#owner-amendment-2026-12-22-testability-seams-behavioral-test-migration-and-two-tier-verification-pipeline). Its [assembled gate record](testing/epic-019-test-optimization-gate.md) (`Decision: pass`) and active [`vp-8` verification profile](testing/epic-019-verification-profile.md) record four consecutive passing `-race` stability runs on frozen code/test tree `f16db03220a80393a0cbcea88cd7925d17becbf7` (`make test` × 2, `make test KEEP_GOING=1`, and `make test-deploy` with `deploy-int 19/19`, `deploy-e2e-system 3/3`, 5 valid JSON reports, `desktop/readerfacade -race ok`, and `check_cockpit_renderer.py --race` pass), `M1` (`foundation` `154` `sqlmock` `Expect*` calls) and `L1`–`L3` accepted non-blocking residuals, and untouched `SchemaRevision = 31` / wire / skill / security pins. [Canonical Outcomes](epics/EPIC-019.md#canonical-outcomes) promote the durable delivery record prior to approved sole-consumer retirement of `TODO-EPIC-019-test-optimization.md`; AI remains off by default, and [EPIC-012](epics/EPIC-012.md) opens next (`EPIC-017 -> EPIC-018 -> EPIC-019 -> EPIC-012 -> EPIC-015`).

## Completed wiki-manager extension (`EPIC-012`)

[EPIC-012](epics/EPIC-012.md#canonical-outcomes) is **Completed** after independent Whole-Epic Validation v3 (`EE.EPIC-012.continuous`: `PASS_WITH_QUALIFICATIONS`, `0` blockers; `herdr-rev-epic-012-r4` through `r6` findings addressed in follow-up remediation) and explicit Master overall acceptance on `2026-12-25` across all seven ordered members (`4ef5f257`, `9c214bae`, `df9485f2`, `15ebde1e`, `3d8fa420`, `cce25868`, `1e8b4ec5`), Validation v3 `B1`/`B2` remediation (`0ea69aee`), and the `2026-12-25` follow-up (`04bc3b0d`). Its [assembled exit gate](testing/epic-012-wiki-manager-gate.md) (`Decision: pass`) records schema revisions `32`–`35`, the closed 15-tool MCP server (`list_proposals`, `evidence.items` schema, `search` dedup fix), `223` operation-manifest routes, default-config 3-provider live v2 observations (`codex`, `claude`, `agy` all `completed` + `result_saved` + `purge.confirmed: true`; `codex` cold `3/3` proposals), post-R6 `make test` + standalone `check_cockpit_renderer.py --race` (`15m39s` combined, `498` Go int, `0` `DATA RACE`) and post-R5 `make test-deploy` (`40m27s`, `0` `DATA RACE`, 5 valid workload JSONs), and accepted non-blocking qualifications. [Canonical Outcomes](epics/EPIC-012.md#canonical-outcomes) promote the durable delivery record prior to approved sole-consumer retirement of `TODO-EPIC-012-wiki-manager.md`; AI remains off by default, and [EPIC-015](epics/EPIC-015.md) opens next (`EPIC-012 -> EPIC-015`).

## Trusted UI retirement progress (`EPIC-015` in progress)

[EPIC-015](epics/EPIC-015.md) is **In progress** (all five member Tasks delivered; Epic closeout awaits Whole-Epic Validation and Master acceptance) under the [2026-12-25 INIT-08 Rev 1.7.0 owner amendment](decisions.md#owner-amendment-2026-12-25-init-08-adoption-of-aquarium-interface-set-v1-rev-170-for-epic-015) and the [2026-12-26 Gul parity disposition amendment](decisions.md#owner-amendment-2026-12-26-gul-e32-t2-parity-disposition-and-adopted-e32-t3-release-for-epic-015-cutover). [TASK-015-05](tasks/EPIC-015/TASK-015-05.md) completed real-Gul verification against cleanly rebuilt Gul E32-T3 (`5624be70`, `c32a0c7a...`; see [cockpit-real-gul-gate.md](testing/cockpit-real-gul-gate.md)). [TASK-015-01](tasks/EPIC-015/TASK-015-01.md) completed the bound `R2-04` parity-for-retirement record ([gul-parity-record.md](testing/gul-parity-record.md)), the exhaustive single-classification verification inventory, UI-free moved checks (`M-01`–`M-07`) with individual deliberate-break proofs (`DB-01`–`DB-10`), the restated common test contract in [TESTING.md](../TESTING.md#epic-015-restated-common-test-contract-task-015-01), and the composed old+new run on the unchanged product ([verification-migration.md](testing/verification-migration.md)). [TASK-015-02](tasks/EPIC-015/TASK-015-02.md) retired trusted web UI serving, Browser Connect pairing, browser-only configuration, and Haeryong's `EPIC-017` Tailscale management exposure switch at SQLite schema revision `36` while adding HMAC-signed loopback local-control CLI issuance (`POST /local/v1/owner-sessions` -> `haeryong auth connect [new]`) and keeping Option A frozen Gul `E32-T3` contract pins ([trusted-ui-retirement.md](testing/trusted-ui-retirement.md)). [TASK-015-03](tasks/EPIC-015/TASK-015-03.md) retired the Companion (`desktop/`), native reader facade, Companion origin/handoff allowances, unconfigured-shell `/r/` redirects, Haeryong web screen sources, `frontend/consumable/`, and 33 legacy browser drivers under D53 (zero screen-source handover to Gul), leaving headless-only macOS packaging and retained `haeryong-loader-v3` (`/__haeryong/loader.js`) verified against real Gul `5624be70` ([companion-screen-retirement.md](testing/companion-screen-retirement.md)). [TASK-015-04](tasks/EPIC-015/TASK-015-04.md) completed migrated-profile qualification across all three predecessors (`v0.1.0` rev `29` rebuilt from tag `4677c3e0`, `k10-haeryong-epic018` rev `31`, and `haeryong-epic012` rev `35` -> rev `36`), real Gul `5624be70` owner walkthrough, service-side + protected-restore + fault sets, release/operator/limitation documentation, and full sequential `make test` + `make test-deploy` verification ([epic-015-headless-retirement-gate.md](testing/epic-015-headless-retirement-gate.md)).

## Purpose-aware authoring extension

[EPIC-011](epics/EPIC-011.md#canonical-outcomes) is **Completed** after actual
Master overall acceptance of its exact qualified closeout. All five members have
verified completion commits/native handoffs. The [assembled authoring gate](testing/epic-011-authoring-gate.md)
indexes the complete original assertion/integration map, applicable common,
qualified technical review, proper independent final assessment and retained
host/provider/semantic/Reader limits. [Canonical Outcomes](epics/EPIC-011.md#canonical-outcomes)
promote the durable sole-consumer dossier map before its approved retirement.
Purpose snapshots, stable local authoring, historical discovery and the single
owned skill reuse the accepted import/generation/draft/Maintenance engines.
Plan review and explicit artifact approval precede permitted execution-mode
writes and exact saved readback; strict Plan Mode remains a separate permission
observation. EPIC-009 receives the binding/recovery and open/conflicted-workspace
cleanup exclusions after normal completion/handoff, then applies its own entry
gate. This closeout starts no scheduling, retention, release or device expansion.

## Early evidence within sequential execution

EPIC-001 begins official provider/deployment eligibility checks in TASK-001-01. That task predeclares a concrete question and comparison. Its [initial worksheet](testing/knowledge-quality.md#initial-reader-comparison) records not_available because the selected final-report revisions and existing explanations are unbound; expected implementation facts and current friction remain unmeasured. This is preliminary evidence, not G-VALUE or an added product milestone. Stack, remembered private auth, useful JavaScript with separate host authority and a real exact-source provider question establish the narrow prerequisites. TASK-001-07 completed the bounded real two-project understanding workflow after TASK-001-05; TASK-001-06 completed after the verified Task07 commit; [contract readiness](testing/contract-freeze.md) records bounded G-CONTRACT `pass`, the selected initial contract freeze and retained implementation limits. The [Epic closeout record](epics/EPIC-001.md#prepared-closeout-record) indexes the completed whole-Epic audit, internal validation and accepted closeout. It is an isolated prototype inside the current Epic, not unrecorded parallel production work.

The [knowledge-quality method](testing/knowledge-quality.md) starts with a proposed 3–5 explanations and 20–30 material claims, including a Markdown/ADR comparison. The current owner-selected [TASK-001-07 experiment](testing/knowledge-value-spike.md) uses released Mulgae v0.1.24 and Gaori v0.1.18 at exact approved Git objects, with source/disclosure scope and captured bytes bound before actual native generation. The earlier Mulgae/Haepari final-report candidates remain historical in TASK-001-01's unavailable-input worksheet; they are superseded for this experiment and establish no unreleased-tool behavior. The bounded G-VALUE record reports `pass` after the required paired reader outcomes, all six normative conditions, three fresh independent static reviews and the Judge EVIDENCE checkpoint. Task07 closing authority follows the execution protocol; the [Epic closeout record](epics/EPIC-001.md#prepared-closeout-record) owns the completed internal validation and separate actual Master acceptance boundary. Citation resolution, semantic support, reader outcomes and observed effort remain separate. No percentage or sample count implies universal accuracy.

Reuse the real corpus at reader, links/search, notes/recovery, production AI, private remote and maintenance gates. TASK-003-06 checks import/open/interaction/reopen and original-directory download in browser/Wails; TASK-004-06 checks finding and reusing an existing explanation; TASK-005-06 checks real notes/Review and recovery; TASK-006-06 checks saved, cited production Q&A; TASK-007-06 repeats the complete workflow on a real private second device with Wails closed. Each checkpoint consumes only already delivered features. Record concrete failures and the next bounded repair; use the knowledge-quality reconsideration rule when that repair does not restore the expected reader outcome. TASK-010-05 is final acceptance regression, not the first opportunity to learn whether explanations are useful.

## Foundation ownership and dependencies

| Boundary | First owner | Later extension |
| --- | --- | --- |
| Operation receipts, resource revisions/outbox/events, minimal durable local jobs and content/read pins | EPIC-002 | EPIC-005 uses them for backup/export/lifecycle; EPIC-006 adds provider attempts and reconciliation |
| Approved source registry, exact-revision reads, imported-evidence verification and cheap direct-change observation | TASK-004-01; TASK-003-04 first presents evidence with later actions capability-disabled | EPIC-006 adds managed-AI source integration, with an optional broker; EPIC-008 adds semantic freshness |
| Pairing, remembered device bearer and private data authentication | EPIC-001 proof and EPIC-002 production middleware | EPIC-007 completes actual remote/device UX and deployment |
| Useful html_js_v1 and host DOM/token/native separation | EPIC-001 proof and EPIC-003 production reader | EPIC-007/010 repeat on the actual selected remote/release setup |
| Browser/Wails result import and original-directory download UI | TASK-003-02 shared UI on EPIC-002 transport; TASK-003-05 native chooser/stream handoff | TASK-003-06 cross-client proof and TASK-007-03 private mobile/browser regression; selected personal-record portability remains TASK-005-05 local CLI |
| Backup/export/restore correctness | EPIC-005 | EPIC-006 adds real external-attempt ambiguity; EPIC-010 repeats recovery/export regression |

Independent bounded experiments follow the [execution protocol](execution-protocol.md#status-and-gate-semantics) without making dependent later Tasks ready or done. EPIC-001 closure and EPIC-002 production still require all six passing gates. Within EPIC-002, first prove streaming plus minimum pins/adoption and atomic publication, then resume/abandon and upload discovery, then other upload purposes; see its [internal implementation slices](epics/EPIC-002.md#internal-implementation-slices). An actual deployment, billing or scope change follows the owner-decision rule.

An ETag or operation receipt is not deferred until AI jobs. A backup does not wait for provider orchestration. Unchanged directly cited source is not a semantic-current result. Supplemental cases name both initial implementation owners and later regression owners.

## Delivery boundaries

Stage A includes the connected reader, Haeryong-owned skill, supported real subscription AI, Wails and private authenticated second-device browsing. EPIC-007 closes it only after C01–C09, M08, M10, M14 and M15–M20 pass under their current owner-amended applicability on the selected environment and the knowledge-quality workflow passes. A desktop-only demonstration, static fallback, anonymous export or fake provider cannot satisfy the complete milestone.

Stage B adds manual semantic maintenance and configurable per-category disabled/propose/auto overlays with evidence, audit and safe undo. Meaning-changing publication and personal Review remain explicit. Stage C schedules that same validated work and adds owner-confirmed retention. These capabilities remain product commitments; narrower prototypes are not substitutes for them.

M08, M14 and M20 have their primary Stage A proof by TASK-007-06, drawing on the already delivered viewer/source/session/restore features. EPIC-010 references are release regression, not a prerequisite for closing EPIC-007.

EPIC-010 qualifies the complete release and selected distribution. Signing/public distribution steps depend on the actual release channel; install, data integrity, privacy and recovery evidence remain necessary for any relied-on installation.

## Planning and change rules

Use the [task index](tasks/README.md) and [execution protocol](execution-protocol.md). Task count is not fixed. G-STACK, G-AUTH, G-VIEW, G-AI, G-VALUE and G-CONTRACT must all pass for the chosen baseline; recording a failed gate is not passing it.

Freeze only evidence-backed current contract details and durable identities/provenance, with later surfaces explicitly provisional. Resolve a failing candidate through a bounded, recorded design correction. Preserve current owner requirements, billing choices, host/session separation and data integrity. Applying the already authorized D-08/D-09 directions does not reopen owner approval or add superseded security, single-page or artifact-quota gates. Update dependent examples, fixtures and task owners together.

## Production AI handoff

EPIC-006 is **Completed** after actual Master overall acceptance of its prepared
closeout. The [production AI gate](testing/epic-006-ai-gate.md) indexes the six
completed members, accepted shared-client correction, independent final
assessment and bounded evidence. The complete Stage A/private second-device
gate remains EPIC-007. [TASK-007-01](tasks/EPIC-007/TASK-007-01.md) has completed
its bounded member delivery under the
[web-only execution direction](decisions.md#owner-amendment-2026-11-05-web-only-epic-007-execution);
The following paragraph records the accepted Task06 member checkpoint:

[TASK-007-02](tasks/EPIC-007/TASK-007-02.md) has completed its bounded web member delivery with actual private proof and qualified current check composition. [TASK-007-03](tasks/EPIC-007/TASK-007-03.md) has completed its bounded responsive web member under the same execution scope. [TASK-007-04](tasks/EPIC-007/TASK-007-04.md) has completed its bounded reconciliation member after corrected common, qualified private-web proof and independent confirmation. [TASK-007-05](tasks/EPIC-007/TASK-007-05.md) has completed its bounded headless/source/provider member with qualified actual private-web proof and independent confirmation. [TASK-007-06](tasks/EPIC-007/TASK-007-06.md) has completed its bounded selected-web member with actual integration observations, protected restore/context/failed-seal corrections, current qualified checks and independent confirmation. Its [selected private-web record](testing/stage-a-gate.md) preserves the failed common, passing affected checks and original first/affected judgments. Delegated exact member acceptance is complete; normal commit/native handoff precede the separate assembled Epic audit. Original physical Stage A and Master overall acceptance remain unclaimed.
Original actual second-device and physical Stage A evidence remain unverified.
The owner-amended selected-web Epic delivery is terminal only under the recorded
overall acceptance. Its [Canonical Outcomes](epics/EPIC-007.md#canonical-outcomes)
own the promoted integration/assertion map; this roadmap and canonical
frontmatter retain identity, order, dependencies and status.

## Manual maintenance execution sources

EPIC-008 is **Completed** after actual Master overall acceptance of this exact qualified closeout. Its [Canonical Outcomes](epics/EPIC-008.md#canonical-outcomes) and [assembled manual-maintenance gate](testing/epic-008-maintenance-gate.md) retain all six member/assertion mappings, current technical/substantive assessment and original evidence limits. Approved last-consumer retirement removed the temporary dossier without changing normative owners or implying physical-device, scheduling or release qualification.

[TASK-008-06](tasks/EPIC-008/TASK-008-06.md) is done under delegated bounded
member acceptance. Its [maintenance generation record](testing/maintenance-generation.md)
preserves original failures and source-qualified check, UI and quality scopes.
That member checkpoint preceded assembled integration and overall acceptance;
its bounded proof is not enlarged by this terminal record or made physical-device
evidence. The current Epic disposition is recorded above.

## Periodic operation and configurable retention (EPIC-009 completed)

[EPIC-009](epics/EPIC-009.md#canonical-outcomes) is **Completed** under this exact closeout diff recording Master overall approval over verified six-member assembled commit `af3b9e1b1ea0b53433c718dc8f197c665be34782`. All six member Tasks (`TASK-009-01` through `TASK-009-06`) have verified local completion commits and native handoffs; [Canonical Outcomes](epics/EPIC-009.md#canonical-outcomes) and the [Stage C gate](testing/unattended-operation.md) retain the promoted durable map, exact C1 Canonical Common (`2h 39m 09.458s` / `9,549,458` ms, `1,668` Go and `379` Python including `118/118` E2E) applicability, historical negatives, and controlled-host / offline-provider / browser-Wails / no physical-device or release qualifications. Approved sole-consumer retirement removes only the temporary execution dossier without activating [EPIC-010](epics/EPIC-010.md) or [TASK-010-01](tasks/EPIC-010/TASK-010-01.md) (`planned`). The member checkpoints below remain preserved verbatim as historical progression records.

[EPIC-009](epics/EPIC-009.md) was `in_progress` during member delivery. [TASK-009-01](tasks/EPIC-009/TASK-009-01.md)
is `done` under delegated member acceptance and committed at
`f4235b6725c8c09c52286dd05b37dc57d3bfcd3a`. [TASK-009-02](tasks/EPIC-009/TASK-009-02.md)
is `done` under delegated member acceptance (on base
`f4235b6725c8c09c52286dd05b37dc57d3bfcd3a` at SQLite schema revision 28);
[scheduled configuration evidence](testing/scheduled-configuration.md#task-009-02-durable-schedules-and-missed-run-coalescing)
records both the accepted `TASK-009-01` delivery and the accepted `TASK-009-02`
durable schedule/occurrence storage, shared 5-field cron + IANA timezone/DST
evaluation, interval basis advancement, `coalesce_one` missed-run coalescing,
same-revision `SpecHash` active-roster reconciliation, same-occurrence
`pendingGap` retry preservation, transactional non-job outcome race guards,
active/paused scope deduplication, HTTP/CLI/browser/native status and report
surfaces, focused/client/common-gate checks (`15/15` native commands exit `0`,
`1,619` selected Go `It` cases + `6` suite hooks, `373` Python cases including
`T00902` E2E in `193.7s` on the frozen `T02-RESULT-C03` source, distinct from
the subsequent factual-only documentation overlay), four-role independent
confirmation, `6/6` original Task Goal `achieved` assessment and preserved
historical failures/limits. The normal `TASK-009-02` completion commit at
`e46dd6ae4a4df70e2bd5e2a568a5509a6b9eb42c` and native finalization preceded
`TASK-009-03`. [TASK-009-03](tasks/EPIC-009/TASK-009-03.md) is `done` under
delegated member acceptance on base `e46dd6ae4a4df70e2bd5e2a568a5509a6b9eb42c`
at SQLite schema revision 28 (zero DDL migration; accepted `C08`
`sha256:02029cbf…` over tested `C07` `sha256:9304b301…`, with `C08`
documentation integrity separately verified and all `1,424` non-overlay product
and test inputs identical to `C07`); [scan AI budget evidence](testing/scan-ai-budgets.md)
records three-lane `ProviderCoordinator` isolation (`X12`), dispatched-only
attempt accounting, bounded `<= 64`-unit elapsed-deadline child-cancellation and
pin-handoff slices, narrowed elapsed-fenced cancel `tx.JobRow` visibility,
exhausted-parent `reconcile_only` settlement, honest unknown-usage and
incomplete-coverage reporting, the passing `C07` 5-stage/15-command canonical
common gate (`1,637` Go cases including `1,308` mandatory persistence once and
`375` Python cases including `T00903` in `72.464s`), `C07` focused `-race`
`6/6`, controlled native Wails `15/15`, and unchanged-source Chrome retry pass
(with the first `C07` Chrome HTTP 409/Reader timeout and earlier common failures
preserved, Chrome cause/frequency unestablished), four passed scoped affected
assessments, and independent original Task Goal `6/6` `achieved` (`TE`'s
`O-C05-1` fenced-cancel part satisfied; current restrictions on the unfenced
path belong to `TASK-009-04`). The verified local `TASK-009-03` completion
commit and native handoff precede `TASK-009-04` (neither is asserted as executed
now); `TASK-009-04` through `TASK-009-06`, the Stage C exit gate, and Master's
overall Epic acceptance remain future.

The preceding sentences retain the historical `TASK-009-03` checkpoint (`TASK-009-03`
is committed at `cd2e3b31bb9ea6428d65490c2da9369f75be0d18`). [TASK-009-04](tasks/EPIC-009/TASK-009-04.md)
is `done` under delegated member acceptance on base `cd2e3b31bb9ea6428d65490c2da9369f75be0d18`
at SQLite schema revision 28 (zero DDL migration; accepted bounded D2
`sha256:a172991598a7873b7866df2ef3b656424eab9f75dee731569ed466ea58c54bc1` over tested
C11 `sha256:eff77aab57ccb7fc704f73d8256ad408f0df3eade8397932a923832f8521effe`, with
all `1,428` source/input rows matched post-run); [running-job restriction evidence](testing/running-job-restrictions.md)
records live action-time policy, source-permission, lifecycle, and stop-fence
enforcement (`T-009-04-01..03`, `M04`, `M05`, `M12`, `X12`, `X13`), the passing C11
5-stage/15-command canonical common gate (`8,981,179` ms, `1,645` Go `It` cases + `6`
suite hooks, `376` Python cases including `T00904` `E1–E4` in `143.094s`), focused
`14/14` SQLite persistence `-race`, controlled Native Wails (`18.955s`, `16/16`
probes) and Headless Chrome (`16.745s`, zero live product-provider calls and no
physical-device execution), preserved historical C1–C10 negatives and limits,
independent original Task Goal `6/6` `achieved`, strict current composition (`17`
report references / `180` exact original closures), and Coordinator product review
and delegated member acceptance. This factual acceptance overlay receives separate
affected documentation checks without claiming a fresh backend common rerun. Verified
local `TASK-009-04` completion commit and native handoff precede `TASK-009-05`
(neither is asserted as executed yet); `TASK-009-05`, `TASK-009-06`, the Stage C exit
gate, and Master's overall Epic acceptance remain future.

The preceding sentences retain the historical `TASK-009-04` checkpoint (`TASK-009-04`
is committed at `fc584790e668b3f7c69b24fa3e92df9e8f459426`). [TASK-009-05](tasks/EPIC-009/TASK-009-05.md)
is `done` under Coordinator delegated member acceptance on base
`fc584790e668b3f7c69b24fa3e92df9e8f459426` at SQLite schema revision 29
(accepted exact C7 target
`sha256:21a1bf18f36ea1a8024c59fc2eff7d33e06cfecdf2adac9c83df6336b96d7a54`);
[retention execution evidence](testing/retention-execution.md) records
owner-confirmed finite retention execution (`T-009-05-01..03`, `C09`, `M09`,
`M13`, `X10`, `X13`, `X14`), the passing exact C7 5-stage Canonical Common
(`9,756,800` ms, exit `0`, `1,668` selected Go specs = `232` unit + `103`
integration + `1,333` persistence, and `378` Python tests = `135` unit + `126`
integration + `117/117` E2E including retention E1 `#87` with owner/scoped
workflow `job.read` visibility and fixed restarted search `#115`), applicable
C5 serial controlled Chrome (`44` cases) and offline native Wails (`15+10`)
receipts (zero live product-provider calls and zero physical-device execution),
preserved historical C1–C6 negatives and diagnostics, strict current
independent composition, and independent original `6/6` Task Goal `achieved`.
This post-acceptance factual record overlay receives separate affected
documentation checks without claiming a fresh backend common rerun. This member
is accepted under delegated authority and its local completion commit and
native handoff follow (neither is asserted as already performed);
`TASK-009-06`, the Stage C exit gate, Master's overall Epic acceptance, and
release/physical work keep their original ownership.

The preceding sentences retain the historical `TASK-009-05` checkpoint (`TASK-009-05`
is committed at `891a718c7625012543e9b4df5c0084286cc722ac`). [TASK-009-06](tasks/EPIC-009/TASK-009-06.md)
is `done` under Coordinator delegated member acceptance on base
`891a718c7625012543e9b4df5c0084286cc722ac` at SQLite schema revision 29 and
frontend inputs digest `658999809b84` (accepted exact C2 target
`sha256:143a62cdaa4b1b6491203108fa2119fb68afda3f79b61b5081046f8567e05400`, zero
production non-test edits and `1,449` non-record behavior/input rows
byte-identical to C1 Common target `sha256:fded0ba25ba63fdb5a31e76d7218ed2f73ba8e37917479dc7f0f92bd513c8ac5`);
[unattended operation evidence](testing/unattended-operation.md) records the
assembled 4-phase Stage C unattended operation and genuinely older-backup
recovery proof (`T-009-06-01..03`, `M06`, `M07`, `M09`, `M11`, `M12`, `M13`,
`M20`, `X06`, `X10`, `X12`, `X13`, `X14`), the passing C1 5-stage Canonical
Common (`9,549,458` ms = `2h 39m 09.458s`, exit `0`, `1,668` Go = `232` unit +
`103` integration + `1,333` persistence including `freshness_test.go:906-1045`,
and `379` Python = `135` unit + `126` integration + `118/118` E2E including
`#110` no-provider coverage and `#118` Stage C E2E), the separate off-product
scratch-only HTTP `200` freshness coverage probe, serial offline Chrome/Wails
Pair B + Chrome `--offline-notes-only` + carried Pair A Settings
(`unknown_impact: false`), preserved historical prerequisite pre-Common `exit 2`,
`r1`–`r6` failed/interrupted runs, Chrome socket `EINVAL` diagnostic, original
first `TE` `TE-R1-01` finding (with `TE-R1-02` plan-drift disclosure) and
same-author affected `TE` closure, strict current independent C2 composition
(`ready`), and `5/5` original Task Goal `achieved` (controlled host,
browser/Wails, zero live product-provider calls, zero physical-device execution,
zero new public endpoints). This post-acceptance factual record overlay receives
Coordinator affected `docs-integrity` without repeating Canonical Common.
`TASK-009-06`'s local completion commit and native handoff follow without
claiming either already performed; `EPIC-009` remains `in_progress`, and Stage C
whole-Epic integration/audit, Master overall `EPIC-009` acceptance, closeout and
dossier retirement, and `EPIC-010` release/physical work remain separate and
downstream.

The preceding paragraph retains the historical `TASK-009-06` member checkpoint
(`TASK-009-06` was committed at `af3b9e1b1ea0b53433c718dc8f197c665be34782`).
Current terminal disposition for [EPIC-009](epics/EPIC-009.md#canonical-outcomes)
is recorded at the top of this section; [EPIC-010](epics/EPIC-010.md) and
[TASK-010-01](tasks/EPIC-010/TASK-010-01.md) remain `planned` and unactivated.
