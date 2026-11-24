# EPIC-010 Execution Dossier: Integrated verification and distribution (Codex `epic-squad` & Podway Procedure v2)

**Consumer Epic:** [EPIC-010](../epics/EPIC-010.md) (`status: "planned"`, Release gate)

**Lifecycle and authority boundary:** This temporary execution dossier is the thin integration and Codex `epic-squad` orchestration map for [EPIC-010](../epics/EPIC-010.md) (`TASK-010-01` through `TASK-010-06`). It owns no roadmap identity, task order, dependency graph, lifecycle status or standalone product truth. The [sequential roadmap](../roadmap.md), [EPIC-010](../epics/EPIC-010.md), the six canonical Task files (`TASK-010-01`..`TASK-010-06`), [decisions](../decisions.md), [requirements](../requirements.md), [contracts](../contracts/README.md), [operations](../operations/release-checklist.md), [acceptance catalog](../testing/acceptance-catalog.md), [traceability](../testing/traceability.md) and [execution protocol](../execution-protocol.md) remain authoritative. All six Tasks and `EPIC-010` remain `planned`, and all release qualification gates for this Epic remain `not_run` until actual authorized execution and review. Authoring this dossier and its custom Podway Procedure v2 sources grants no session start, product mutation, live provider call, installation, commit or publication authority.

## 1. Goal, Release Baseline and Predecessor Foundation

### Goal

Deliver reproducible packaging, user-level macOS service lifecycle, integrated recovery/host/performance/retrieval qualification, truthful operator documentation, hybrid owner UAT and complete release-gate traceability for the full implemented Haeryong product (`EPIC-001` through `EPIC-009` and `EPIC-011`) on the owner-selected release target, executed under hardened role-aware Podway Procedure v2 state machines for Codex `$aquarium:epic-squad`.

### Owner-approved release baseline (2026-11-24)

Apply the [2026-11-24 release baseline amendment](../decisions.md#owner-amendment-2026-11-24-selected-macos-arm64-release-baseline-for-epic-010) together with D-08, D-09 and D-10:

1. **Declared runtime support target (`1-A`):** `macOS ARM64` — headless Go CLI/daemon (`haeryong`), pinned Wails v3 desktop companion (`Haeryong Companion.app`), and Tailscale private HTTPS web access on the primary browser. Existing cross-compilation checks for Linux ARM64 and macOS/Linux AMD64 stay build-only; physical second devices/mobile browsers (iOS/iPadOS Safari, Android Chrome), Linux runtimes and AMD64 runtimes are explicitly recorded as unverified and outside this release's runtime support claim.
2. **OS service installation (`2-A`):** Implement explicit user-level macOS `launchd` service management (`haeryong service install`, `service start`, `service uninstall`, alongside existing `service status` and `service stop`) in `TASK-010-01` with non-root user-agent semantics, independent daemon lifetime from desktop exit, and zero silent deletion of library data or unrelated services/routes on uninstall. Linux `systemd` stays explicitly unsupported (`exit 5`).
3. **Provider binary pinning (`3-A`):** Retain the pinned `darwin/arm64` Codex CLI `0.164.0` exact SHA-256 verification (`internal/adapters/ai/codex/driver.go`) and disclose non-`darwin/arm64` hosts and unpinned Codex updates in the compatibility manifest and Known Limitations Register. Run a read-only preflight before `TASK-010-01` to verify the host Codex binary still matches the pinned version and digest.
4. **Deferred feedback triage (`4-A`):** Adopt `DF-06` (Reader supplied-metadata 404 mapping alignment) and `DF-04` (canonical test runner empty scratch directory cleanup) from [deferred feedback](../deferred-feedback/README.md) into `TASK-010-01` so they ship inside the initial release candidate. Keep `DF-01`, `DF-02`, `DF-03`, `DF-05`, `DF-07`, `DF-08` and `DF-09` out of release code scope and carry all product-facing items (`DF-02`, `DF-03`, `DF-05`, `DF-07`, `DF-08`, `DF-09`) into the `TASK-010-05` Known Limitations Register.
5. **Hybrid owner UAT and capped live provider smoke (`5`):** Keep `TASK-010-01`..`04` strictly offline (zero live provider calls). In `TASK-010-05`, run an agent-operated full two-project walkthrough on the installed release distribution (`launchd` + Wails `.app` + Tailscale private web) with at most **two (2) capped live Codex calls** (after a zero-model `provider status` probe: one live cited Ask and one live owned-skill generation/revision or single-unit scan) to verify real installed-service `PATH`/environment/auth execution, followed by a focused 10–15 minute direct Master hands-on UAT pass (with an honest fallback to agent walkthrough + Master signoff and `owner usability: unmeasured` if hands-on time is unavailable). Inherit the broader semantic quality corpora from `EPIC-006`, `EPIC-008` and `EPIC-011`.

### Non-goals and exclusions

- **No unverified platform or signing claims:** Do not claim macOS notarization/code signing without real owner signing identity and platform verification ([TASK-010-01](../tasks/EPIC-010/TASK-010-01.md)), and do not claim runtime support for physical mobile devices, Linux hosts or AMD64 targets.
- **No automatic publication or host-environment takeover:** Do not publish releases publicly, enable Tailscale Funnel, overwrite unrelated Tailscale Serve routes or mutate unrelated system/launchd services ([TASK-010-01](../tasks/EPIC-010/TASK-010-01.md), [TASK-010-06](../tasks/EPIC-010/TASK-010-06.md)).
- **No weakening of invariants or silent scope waivers:** Never suppress failing required host/session, data-integrity, lifecycle, source-boundary or quality checks, and never introduce artificial HTML/package/file-count/depth/context admission caps to pass a benchmark ([TASK-010-04](../tasks/EPIC-010/TASK-010-04.md), [TASK-010-06](../tasks/EPIC-010/TASK-010-06.md)).

### Predecessor foundation (`EPIC-001`..`EPIC-009` and `EPIC-011`)

All ten predecessor Epics are `done` through commit `9579a46` (SQLite schema revision `29`, single owned skill `skills/use-haeryong/SKILL.md` v1.1.0, Go `1.27.1`, Wails `v3.0.0-beta.28`, `modernc.org/sqlite v1.60.1`, React `19.3.0` / Vite `8.3.4`):

- **Stage A foundation & selected-web gate (`EPIC-001`..`EPIC-007`):** Headless daemon/SQLite/objects, shared React shell + isolated multi-page Reader + thin Wails companion, search/references/backlinks/versions, Review/Notes/Archive/Trash/Purge/Backup/Export/Restore, production Codex adapter/generation/saved Ask, and controlled private HTTPS ingress ([EPIC-007 Canonical Outcomes](../epics/EPIC-007.md#canonical-outcomes), [stage-a-gate.md](../testing/stage-a-gate.md)).
- **Stage B manual maintenance (`EPIC-008`):** Structural inventory/repair, two-stage semantic candidate nomination, region-scoped freshness, management overlays, conflict-safe decisions/Undo and unpublished finding-bound drafts ([EPIC-008 Canonical Outcomes](../epics/EPIC-008.md#canonical-outcomes)).
- **Authoring extension (`EPIC-011`):** Optional per-version `purpose` (`plan`, `result_report`, `decision_request`, `investigation`, `explanation`) and admission-time `project_name` snapshots, fixed profile-local authoring workspaces (`storage/provider-spool/<project>/<work ID>/`) with cooperating leases/takeover, historical purpose discovery and single purpose-aware owned skill ([EPIC-011 Canonical Outcomes](../epics/EPIC-011.md#canonical-outcomes)).
- **Stage C unattended operation (`EPIC-009`):** Validated library/project schedules, `coalesce_one` missed-run recovery and unchecked-window reporting, three-lane AI budget isolation, action-time mid-run restriction enforcement, owner-confirmed retention across the four canonical categories (`trash`, `backups`, `completed_job_detail`, `diagnostic_data`) and `indefinite_protected` preservation of all four authoring/recovery tree classes ([EPIC-009 Canonical Outcomes](../epics/EPIC-009.md#canonical-outcomes)).

## 2. Codex `epic-squad` & Podway Procedure v2 Orchestration Architecture

### 2.1 Why custom Procedures are required and compatibility with installed Aquarium

Standard Aquarium `v0.1.23` `squad-goal` (34 nodes) and `squad-validation` (29 nodes) bundle investigation, staffing, Writer locking, coding, verification routing, heavy test runs, log interpretation, rendered UI review and delivery freezing inside one monolithic `deliver-work` Action. Under Codex execution, coarse single-action blobs allow silent shortcuts: Coordinator coding/debugging drift, unverified reuse of stale tests after code changes, skipping real Wails `.app` / Tailscale browser checks, faking a frozen candidate after build failure, exceeding offline/live provider limits, or declaring completion before post-commit hooks and scratch cleanup are verified.

Aquarium's newer role-aware Procedure v2 architecture (`common-epic-goal`, `common-epic-validation`, `conditional-ui`, pre-session `squad-planning` `P01..PBEGIN_TASK`, and Channel intake `C01..CEND`) solves those failure modes by splitting every shortcut into guarded Actions and Decisions. However, installed Codex currently runs **Aquarium `v0.1.23`** (where `epic-squad` requires `aquarium.squad.plan-composition/v2`, `aquarium.squad.current-composition/v2`, `squad_phases` and `support_assignments`, while `v0.1.24` `aquarium-epic-squad-goal` / Sorage Channel integration is still planned).

To get the full anti-shortcut hardening **without breaking installed `v0.1.23` `epic-squad` admission**, this repository provides two custom Podway Procedure v2 sources and sibling `aquarium.procedure-binding/v2` drafts under `.podway/procedures/` (without modifying the five managed `aquarium-*-v2.yaml` files):

| Procedure Asset | Role in `EPIC-010` | Topology | Podway v0.2.17 Digest | Source SHA-256 |
| --- | --- | --- | --- | --- |
| [haeryong-epic010-goal-v2.yaml](../../.podway/procedures/haeryong-epic010-goal-v2.yaml)<br>[haeryong-epic010-goal-v2.binding.json](../../.podway/procedures/haeryong-epic010-goal-v2.binding.json) | Member Task Goal (`TASK-010-01`..`06` & remediation) | **53 nodes** (32 actions, 21 decisions, 60 routes, 2 manual rework targets) | `sha256:37d6df65386c2303207fdbe76e5f59162e485fa1d12cbc4a661d065ae672342b` | `sha256:a19cbafd6bb5a1d353980a965d60bd00ad45c60a6c59690553d1baa7e332582b` |
| [haeryong-epic010-validation-v2.yaml](../../.podway/procedures/haeryong-epic010-validation-v2.yaml)<br>[haeryong-epic010-validation-v2.binding.json](../../.podway/procedures/haeryong-epic010-validation-v2.binding.json) | Assembled Release Validation & Final Closeout | **41 nodes** (26 actions, 15 decisions, 47 routes, 1 manual rework target) | `sha256:db87b846b985a0525d55696e09005a7f2bd27cca2671511bc42a5ffd9b012f8d` | `sha256:0d6908e5ceed3cf32666358945a6d77e5074a2a8ce71b42ad91a3c6f41029c3d` |

- **How installed `v0.1.23` `epic-squad` admits these sources:** Under the Master-approved definition-preparation grant, `CO` runs `prepare_adaptive_procedure.py` with `kind: "adapt"`, `base: {"path": ".podway/procedures/haeryong-epic010-goal-v2.yaml"}` (and `haeryong-epic010-validation-v2.yaml` for Validation), `document: <parsed YAML>`, `mapping: <sibling binding JSON without "procedure">`, `target.squad.support_assignments: {"verify-support": "heavy-mechanical-checks"}` (Goal) / `{"epic-check-support": "heavy-assembled-checks"}` (Validation), then obtains the required independent suitability assessment before native `podway start`.
- **Forward compatibility with Aquarium `v0.1.24` (`EPIC-044`):** If Codex is upgraded to Aquarium `v0.1.24` before execution, map the same per-Task node policies, guards and specialist duties onto the packaged `aquarium-epic-squad-goal` / `aquarium-epic-squad-validation` roots and one invocation Sorage Channel (`C01..CEND`) for any explicitly profiled Herdr roles. Do not silently mix v0.1.23 and v0.1.24 bindings inside one active session.

### 2.2 Pre-session Squad Planning Protocol (`P01..PBEGIN_TASK`) & Role Fence

Before opening `TASK-010-01`'s Podway session, Codex `CO` executes the pre-session Squad planning discipline (`P01 -> PS_PROFILE -> PS_ROLE_ROUTE -> [P02 | PS_CHANNEL -> PS_HERDR_EE] -> P02D -> P03 -> P04(EE) -> P04D -> P05 -> P06(Master) -> P07/P07D -> P08/P08D -> PBEGIN_TASK`):

1. **`P01` (Requirements & Read-Only Codex Pin Preflight):** Read `EPIC-010`, `TASK-010-01`..`06`, `docs/decisions.md` (2026-11-24 amendment) and this dossier. Execute a **read-only host preflight** verifying that the installed `codex` binary still matches pinned `0.164.0` and `darwin/arm64` SHA-256 `d8990e3ee7acfbc26f91265b12a1a83f0fee40d0e0f8f1f40a37d4ec21f499cf` (`internal/adapters/ai/codex/driver.go`). Record `verified-match` or `mismatch-escalate` (never silently loosen the pin).
2. **`PS_PROFILE` / `PS_ROLE_ROUTE` / `P02`:** Resolve native vs explicitly profiled Herdr roles. Omitted profiles stay native with zero Channel overhead; explicit Herdr profiles require verified Herdr/Channel readiness without silent provider fallback. Initialize the **single continuous Epic Evaluator (`EE`)** once and retain that same logical `EE` across `P04`, all six Tasks (`assess-epic-plan` + `assess-candidate` `epic-contribution`), assembled `assess-integration` and final closeout.
3. **`P03` -> `P04` (`EE` Independent Graph Review) -> `P05`:** `CO` drafts the full six-Task execution graph, risk tiers, check reuse policy and Procedure bindings from this dossier; `EE` independently reviews missing obligations, unnecessary reruns and routing flaws before Master approval.
4. **`P06` (Single Master Execution Envelope):** Request **one explicit Master execution envelope** covering:
   - Procedure adaptation & suitability preparation for `haeryong-epic010-goal-v2.yaml` and `haeryong-epic010-validation-v2.yaml`,
   - Sequential delivery & offline verification of `TASK-010-01`..`04`,
   - Delegated member Task acceptance and local `task-commit` grants (`aquarium:epic-squad`) for `TASK-010-01`..`06`,
   - Local macOS user-agent `launchd` install/start/stop/uninstall drills on an isolated profile/port without mutating unrelated LaunchAgents or Tailscale Serve routes,
   - Strictly bounded **at most two (2) live Codex calls** in `TASK-010-05` after a zero-model `provider status` check,
   - Assembled Validation (`haeryong-epic010-validation-v2.yaml`), audit-scoped correction-group commits if needed, and one conditional release closeout commit **after Master's final overall release acceptance** (zero `git push`, zero public release publication, zero Tailscale Funnel).
5. **`P07` -> `P08` -> `PBEGIN_TASK`:** Prepare and qualify the retained Squad bundles, verify clean worktree/no conflicting Podway session, and hand off to `TASK-010-01` `baseline`.
6. **Strict Role Separation (Anti-CO-Takeover Rule):**
   - **`CO` (Coordinator):** Owns Podway cursor, Decisions, staffing, Writer locking, composition verification, staging and `task-commit`. **`CO` MUST NEVER edit product/test code, diagnose stack traces or issue debugging micro-instructions.**
   - **`TO` (Task Operator):** Separate `TO-author` (holds sole Writer lock during `deliver-work` / corrections) and non-author `TO-reviewers` (read-only verification interpretation, rendered UI review and independent panel views). An author or repair designer can never evaluate their own output.
   - **`TE` (Task Evaluator):** Independent Task-level plan and result judge (`assess-task-plan`, `assess-candidate`, `assess-affected`).
   - **`EE` (Epic Evaluator):** Continuous Epic-level plan, contribution, integration and closeout judge (`assess-epic-plan`, `assess-candidate` `epic-contribution`, `assess-integration`, closeout `assess-affected`).
   - **`SO` (Support Operator):** Mapped via `target.squad.support_assignments` to `verify-support` (Goal) and `epic-check-support` (Validation). Executes long-running or load-sensitive checks (`make test KEEP_GOING=1`, packaging scripts, benchmarks, screenshot/log capture) mechanically with **zero write, verdict, finding-closure or progression authority**.

### 2.3 Member Task Goal Node Graph (`haeryong-epic010-goal`, 53 nodes)

```mermaid
flowchart TD
    baseline["baseline (CO): task-id, task-risk, preflight-codex-pin"] --> task_investigate["task-investigate (TO read-only)"]
    task_investigate --> task_team["task-team (CO): roster & live cap"]
    task_team --> task_team_decision{"task-team-decision"}
    task_team_decision -->|ready| prepare_plan["prepare-plan (TO)"]
    task_team_decision -->|blocked / pin mismatch| record_stop["record-stop (CO)"]

    prepare_plan --> assess_task_plan["assess-task-plan (TE + 1..2 TO)"]
    assess_task_plan --> task_plan_basis["task-plan-basis (CO plan-composition)"]
    task_plan_basis --> task_plan_gates{"task-plan evidence & readiness"}
    task_plan_gates -->|rework / unavailable| prepare_plan
    task_plan_gates -->|blocked| record_stop
    task_plan_gates -->|current| assess_epic_plan["assess-epic-plan (EE)"]
    assess_epic_plan --> epic_plan_basis["epic-plan-basis (CO plan-composition)"]
    epic_plan_basis --> epic_plan_gates{"epic-plan evidence & readiness"}
    epic_plan_gates -->|rework / unavailable| prepare_plan
    epic_plan_gates -->|blocked| record_stop

    epic_plan_gates -->|current| task_writer["task-writer (CO sole Writer lock)"]
    task_writer --> task_writer_decision{"task-writer-decision"}
    task_writer_decision -->|blocked| record_stop
    task_writer_decision -->|ready| deliver_work["deliver-work (TO Writer): candidate-state, code-changed, live-calls"]

    deliver_work --> candidate_gate{"candidate-gate: candidate & live<=2"}
    candidate_gate -->|blocked / no-candidate| record_stop
    candidate_gate -->|candidate| verification_basis["verification-basis (TO read-only)"]
    verification_basis --> verification_route{"verification-route"}
    verification_route -->|reuse: code-changed=no & exact digest| verification_interpret["verification-interpret (TO)"]
    verification_route -->|direct| verify_direct["verify-direct (TO)"] --> verification_interpret
    verification_route -->|support| verify_support["verify-support (SO factual-only)"] --> verification_interpret
    verification_route -->|blocked| record_stop

    verification_interpret --> ui_basis["ui-basis (TO read-only)"]
    ui_basis --> ui_route{"ui-route"}
    ui_route -->|review| ui_review["ui-review (independent TO)"] --> freeze_delivery["freeze-delivery (TO): digest & cleanup"]
    ui_route -->|deliver-with-basis| freeze_delivery
    ui_route -->|blocked| record_stop

    freeze_delivery --> assess_candidate["assess-candidate (TE + 1..2 TO + EE)"]
    assess_candidate --> classify_corrections["classify-corrections (CO)"]
    classify_corrections --> decide_corrections{"decide-corrections"}
    decide_corrections -->|ready| current_composition["current-composition (CO)"]
    decide_corrections -->|local| local_correction["local-correction (TO Writer)"] --> current_composition
    decide_corrections -->|affected| affected_correction["affected-correction (TO Writer)"] --> assess_affected["assess-affected (Panel)"] --> current_composition
    decide_corrections -->|evidence| recover_evidence["recover-evidence (CO)"] --> current_composition
    decide_corrections -->|plan rework| prepare_plan
    decide_corrections -->|blocked| record_stop

    current_composition --> comp_gates{"current-composition & criteria & pending"}
    comp_gates -->|rework| classify_corrections
    comp_gates -->|current| assess_goal{{"assess-goal (CO)"}}
    assess_goal -->|not-achieved| classify_corrections
    assess_goal -->|stopped / superseded| not_achieved_closeout["not-achieved-closeout (terminal)"]
    assess_goal -->|achieved| record_acceptance["record-acceptance (CO)"] --> approve_closeout{"approve-closeout"}
    approve_closeout -->|changes-requested| classify_corrections
    approve_closeout -->|approved / delegated| verify_postcommit["verify-postcommit-* (CO): commit SHA, trailers, hooks, cleanup"]
    verify_postcommit --> postcommit_decision{"postcommit-*-decision"}
    postcommit_decision -->|affected| classify_corrections
    postcommit_decision -->|blocked| record_stop
    postcommit_decision -->|clean| closeout["closeout / delegated-closeout (terminal)"]

    record_stop --> confirm_stop{"confirm-stop"} -->|continue| baseline
    confirm_stop -->|stopped| stopped_outcome{{"stopped-outcome"}} --> stopped_closeout["stopped-closeout (terminal)"]
```

#### Anti-Shortcut Node & Guard Enforcement Matrix (Goal Procedure)

| Failure Mode ("Dumb Codex" Shortcut) | Mechanical Guard in `haeryong-epic010-goal` |
| --- | --- |
| Ignoring host Codex `0.164.0` pin drift and debugging mid-implementation | `baseline.preflight-codex-pin` + `task-team-decision` guard (`preflight-codex-pin != mismatch-escalate`) forces stop before `prepare-plan`. |
| Coding before independent plan approval or with concurrent writers | `inspect_squad_plans()` + `task-writer` + `task-writer-decision` lock a single Writer only after both `task-plan-basis` and `epic-plan-basis` pass with zero unmet/unverified/pending counts. |
| Faking a candidate after build/implementation failure | `deliver-work.candidate-state` (`candidate`/`no-candidate`) + `candidate-gate` immediately stops (`record-stop`) on `no-candidate` without running checks or closing findings. |
| Exceeding offline (`0`) or live smoke (`<=2`) Codex budget | `deliver-work.live-provider-calls-used` (`candidate-gate` `<= 2`) + `verification-basis.live-budget-compliance` (`compliant` required on `reuse`, `direct` and `support`). |
| Falsely reusing stale `make test` after modifying code | `verification-route.reuse` requires **all four**: `deliver-work.code-changed == no`, `verification-route == reuse`, `canonical-common-reuse == applicable` and `live-budget-compliance == compliant`. |
| Treating raw exit `0` or SO execution as semantic acceptance | `verify-support` (SO) holds zero verdict authority; `verification-interpret` (TO) must map raw logs to every assertion `T-010-xx-01..03` and explicit `1-A` untested platform limits. |
| Substituting headless/unit tests for real Wails `.app` / Chrome / Tailscale UI | `ui-basis` -> `ui-route` -> `ui-review` forces independent non-author TO rendered observation on `TASK-010-01`, `03`, `04` and `05`. |
| Leaving temporary `/Volumes/RootKernel/tmp` or `haeryong-tests-*` residue or skipping post-hook commit checks | `freeze-delivery.cleanup-verified` precedes panel assessment; `verify-postcommit-*` + `postcommit-*-decision` blocks `closeout`/`delegated-closeout` until commit SHA, `git interpret-trailers --parse`, post-hook byte match and scratch cleanup are verified. |
| Bypassing plan gates via arbitrary manual rework | `manual_rework.allowed_targets` is restricted strictly to `["prepare-plan", "classify-corrections"]`. |

### 2.4 Assembled Release Validation & Closeout Node Graph (`haeryong-epic010-validation`, 41 nodes)

```mermaid
flowchart TD
    v_base["baseline (CO): validation-scope"] --> v_scope{"select-validation-scope"}
    v_scope -->|restored| restore_basis["restore-closeout-basis (CO)"]
    v_scope -->|integration| verify_rc["verify-rc-lineage (TO): 6 Task SHAs, RC match, zero test/live tags, X05"]
    verify_rc --> rc_dec{"rc-lineage-decision"}
    rc_dec -->|blocked / repackaging-due| v_stop["record-stop (CO)"]
    rc_dec -->|coherent| ec_plan["epic-check-plan (TO)"] --> ec_route{"epic-check-route"}
    ec_route -->|reuse| ec_interp["epic-check-interpret (TO)"]
    ec_route -->|direct| ec_direct["epic-check-direct (TO)"] --> ec_interp
    ec_route -->|support| ec_support["epic-check-support (SO)"] --> ec_interp
    ec_route -->|blocked| v_stop
    ec_interp --> eui_basis["epic-ui-basis (TO)"] --> eui_route{"epic-ui-route"}
    eui_route -->|review| eui_rev["epic-ui-review (independent TO)"] --> v_deliver["deliver-work (TO): freeze assembled bundle"]
    eui_route -->|deliver-with-basis| v_deliver
    eui_route -->|blocked| v_stop
    v_deliver --> assess_int["assess-integration (EE + >=2 fresh non-author TOs)"] --> restore_basis

    restore_basis --> v_classify["classify-corrections (CO)"] --> v_dec_corr{"decide-corrections"}
    v_dec_corr -->|ready| v_comp["current-composition (CO)"]
    v_dec_corr -->|local| v_lcorr["local-correction (TO)"] --> v_comp
    v_dec_corr -->|affected| v_acorr["affected-correction (TO)"] --> v_aass["assess-affected (EE/Panel)"] --> v_comp
    v_dec_corr -->|closeout| v_aass
    v_dec_corr -->|evidence| v_rec["recover-evidence (CO)"] --> v_comp
    v_dec_corr -->|plan| v_base
    v_dec_corr -->|blocked| v_stop

    v_comp --> v_gates{"composition & criteria & pending"}
    v_gates -->|rework| v_classify
    v_gates -->|current| v_goal{{"assess-goal (CO)"}}
    v_goal -->|not-achieved| v_classify
    v_goal -->|stopped / superseded| v_not_ach["not-achieved-closeout (terminal)"]
    v_goal -->|achieved| int_done["integration-complete (CO)"] --> prep_close{"prepare-final-closeout"}
    prep_close -->|ready rework| restore_basis
    prep_close -->|stop| v_stop
    v_goal -->|group-ready / closeout-ready| v_accept["record-acceptance (CO)"] --> v_approve{"approve-closeout"}
    v_approve -->|changes-requested| v_classify
    v_approve -->|approved-group / delegated| grp_commit["group-commit / delegated-closeout"] --> resume_int{"resume-integration"}
    resume_int -->|continue rework| v_comp
    resume_int -->|stop| v_stop
    v_approve -->|approved: Master overall release acceptance| ver_rec["verify-closeout-records (CO): EPIC-010 outcomes, roadmap, retire dossier, MANIFEST, validate_docs, closeout commit"]
    ver_rec --> rec_dec{"closeout-records-decision"}
    rec_dec -->|defect rework| v_classify
    rec_dec -->|blocked| v_stop
    rec_dec -->|verified| v_close["closeout (terminal)"]

    v_stop --> v_cstop{"confirm-stop"} -->|continue| v_base
    v_cstop -->|stopped| v_sout{{"stopped-outcome"}} --> v_sclose["stopped-closeout (terminal)"]
```

- **True Task Reopen vs Audit-Scoped Correction Group:** Keep minor seam/documentation fixes inside `haeryong-epic010-validation` via `affected-correction -> assess-affected -> group-commit -> resume-integration`. If validation uncovers a defect that invalidates a member Task's completion or requires RC code changes + re-packaging, settle Validation cleanly (`record-stop` / `stopped-closeout`), reopen the owning Task Goal (`haeryong-epic010-goal`, `pre-validation-remediation`), re-run `TASK-010-01` packaging if code changed, and return to Validation with fresh RC lineage proof.
- **Single Master Release Acceptance Gate:** `approve-closeout -> approved -> verify-closeout-records -> closeout` requires `acceptance-source == user` (Master's explicit overall release acceptance) after `EE`'s closeout assessment and `CO`'s product review. Only after Master accepts does `CO` apply the promoted record postimages, retire this dossier, verify `validate_docs.py` + `test_validate_docs.py`, execute the single conditional closeout commit and verify post-hook bytes before terminal `closeout`.

## 3. Ordered Six-Task Integration & Per-Task Squad Binding Matrix

The six member Tasks of [EPIC-010](../epics/EPIC-010.md) execute strictly in dependency order (`EPIC-009 -> TASK-010-01 -> TASK-010-02 -> TASK-010-03 -> TASK-010-04 -> TASK-010-05 -> TASK-010-06`). Task IDs, dependencies and all 18 original assertions (`T-010-01-01`..`T-010-06-03`) are unchanged.

### 3.1 Per-Task Podway Node & Anti-Shortcut Binding Matrix

| Task | `task-risk` & First Panel | Specialist Focus | `verification-route` & Reuse Policy | `ui-route` | Live Codex Cap | Hard Stop Traps (Must Reject / Never Fake) |
| --- | --- | --- | --- | --- | --- | --- |
| **1. [TASK-010-01](../tasks/EPIC-010/TASK-010-01.md)**<br>Packaging, `launchd`, `DF-06`/`DF-04` | `elevated`<br>(`TE` + 2 `TO` + `EE`) | Packaging / Darwin `launchd` / Frontend `DF-06` | `code-changed=yes`; `support` (`SO`) runs full Canonical Common (`make test KEEP_GOING=1`, `frontend/check_build.py`, `desktop` race/vet) + packaging checks (`canonical-common-reuse=due`) | `review` (`DF-06` Reader 404 distinction + packaged Wails `.app` smoke) | **0** | Any forbidden build tag (`haeryong_test_state`, `haeryong_native_automation`, `haeryong_provider_live`, `haeryong_provider_replay`) in RC binary; uninstall touching library data or unrelated LaunchAgents/Tailscale routes; `codex` pin mismatch ignored. |
| **2. [TASK-010-02](../tasks/EPIC-010/TASK-010-02.md)**<br>Migration, backup & recovery | `elevated`<br>(`TE` + 2 `TO` + `EE`) | SQLite schema `0->29` & `19/25/27/28->29` / Backup-restore / `EPIC-011` & `009` | If `code-changed=no`: reuse `RC1` Canonical Common by exact digest + `direct`/`support` runs named migration, fault-injection and rev-29 backup/restore/`X18` qualification suites. Any code fix sets `code-changed=yes` & invalidates reuse. | `not-applicable` (pure storage/migration/recovery, concrete basis required) | **0** | Skipping populated pre-rev-29 migration fixtures or failing-migration recovery; silently converting pre-rev-29 backups instead of refusing; losing `EPIC-011` `purpose`/`project_name` or `EPIC-009` `indefinite_protected` trees. |
| **3. [TASK-010-03](../tasks/EPIC-010/TASK-010-03.md)**<br>Host boundaries & selected-device recovery | `elevated`<br>(`TE` + 2 `TO` + `EE`) | Security / Wails WebKit / Chrome / Tailscale HTTPS | If `code-changed=no`: reuse `RC` Canonical Common + `direct`/`support` runs host/session/renderer isolation (`X02/03/04/07/12/16/19`) against **packaged RC artifacts** + `launchd`. | `review` (real packaged Wails `.app` + primary Chrome + Tailscale HTTPS with explicit `renderer_mappings`) | **0** | Testing `go run` dev binary instead of packaged RC `.app`/`haeryong`; leaking automation bindings beyond `Invoke`; relabelling unverified physical iOS/Android, Linux or AMD64 as `pass`; tokens in logs/exports. |
| **4. [TASK-010-04](../tasks/EPIC-010/TASK-010-04.md)**<br>Performance, Korean retrieval & resource faults | `elevated`<br>(`TE` + 2 `TO` + `EE`) | HTTP API p95 / FTS Korean / `F12`/`F14` / Disk-I/O & AI budget faults | If `code-changed=no`: reuse `RC` Canonical Common + `support` (`SO`, serialized!) runs 1k/5k/10k HTTP API p95 benchmark, `calibration40` + `document_purpose`, idle CPU/RAM, `F12`/`F14` and disk/budget fault drills. | `review` (`F12`/`F14` browser lazy-load & unresponsive page close/reload/reopen recovery) | **0** | Substituting SQL-only numbers for HTTP Metadata API p95 (`< 300ms` calibrated target); running load-sensitive benchmarks concurrently with heavy builds; adding artificial content/size/count/depth caps; hiding `DF-09` contention. |
| **5. [TASK-010-05](../tasks/EPIC-010/TASK-010-05.md)**<br>Operator docs, Known Limitations & hybrid UAT | `standard` or `elevated` (`elevated` recommended for live smoke + doc surface)<br>(`TE` + 2 `TO` + `EE`) | Operator docs accuracy / Known Limitations / Hybrid UAT & capped live smoke | If `code-changed=no`: reuse `RC` Canonical Common + `direct` runs `validate_docs.py`, `test_validate_docs.py`, doc-command parity checks, zero-model `provider status`, two-project installed walkthrough & `<=2` live Codex smoke. | `review` (full installed `launchd` + Wails `.app` + Tailscale two-project walkthrough incl. `EPIC-011` & `EPIC-009`) | **<= 2** (strictly after zero-model `provider status`) | Exceeding 2 live Codex calls; leaving stale rev-15/unimplemented claims in docs; omitting `DF-01/02/03/05/07/08/09`, `3-A` Codex pin or `1-A` platform limits; leaking private source/secrets/tokens; fabricating direct Master UAT if hands-on pass was skipped (must record `owner usability: unmeasured`). |
| **6. [TASK-010-06](../tasks/EPIC-010/TASK-010-06.md)**<br>Integrated release gate & handoff traceability | `elevated`<br>(`TE` + 2 `TO` + `EE`) | Release traceability / `X05` / RC re-packaging check / Gate readiness | If `02`..`05` touched any code: re-run `TASK-010-01` packaging + replacement Canonical Common **before** `TASK-010-06` delivery! Otherwise reuse exact-digest `RC` Canonical Common + `direct` runs `X05` refusal matrix and full docs/traceability validation. | `not-applicable` or `reuse` (only if zero UI/code changes since verified RC; else `review`) | **0** | Accepting stale RC hashes after a `02`..`05` code fix; leaving any required scenario `fail`/`blocked`/`not_run`; omitting explicit `X05` checks; mutating `EPIC-010` lifecycle `status` prematurely before Validation + Master release acceptance. |

### 3.2 Canonical Deliverables, Requirements and Original Assertions

| Order & Task | Dependency | Requirements, Acceptance & Supplemental Cases | Deliverables, Adopted Gaps & Original Assertions (`status: not_run`) | Canonical Contract & Operation Owners |
| --- | --- | --- | --- | --- |
| **1. [TASK-010-01](../tasks/EPIC-010/TASK-010-01.md)**<br>Package reproducible service and desktop distributions | [EPIC-009](../epics/EPIC-009.md) | **Req:** `R01`, `R28`, `R31`, `R39`<br>**Acc:** `M10`, `M14`, `M15`, `M16`<br>**Supp:** None | **Deliverables:** Reproducible RC1 build/packaging scripts (headless tarball + macOS Wails `.app` with `dist-native` & sibling `haeryong`), ldflags `haeryong version` (`product_api: "1.0"`), macOS `launchd` `service install/start/uninstall`, toolchain/frontend/skill/Codex compatibility manifest + SBOM + `SHA256SUMS`, installer/uninstaller docs, plus adopted `DF-06` and `DF-04` fixes.<br>**Assertions:**<br>- `T-010-01-01`: Headless package runs without GUI/Node development runtime.<br>- `T-010-01-02`: Clean install keeps default loopback/no-auto-purge policy.<br>- `T-010-01-03`: Uninstall does not silently delete library or unrelated services/routes. | [deployment.md](../operations/deployment.md), [release-checklist.md](../operations/release-checklist.md), [architecture.md](../architecture.md), [cli.md](../contracts/cli.md), [deferred-feedback](../deferred-feedback/README.md) |
| **2. [TASK-010-02](../tasks/EPIC-010/TASK-010-02.md)**<br>Run migration, backup and destructive recovery qualification | [TASK-010-01](../tasks/EPIC-010/TASK-010-01.md) | **Req:** `R02`, `R03`, `R16`, `R17`, `R22`, `R32`, `R39`<br>**Acc:** `C02`, `C09`, `M05`, `M09`, `M13`, `M20`<br>**Supp:** `X01`, `X06`, `X08`, `X10`, `X11`, `X13`, `X14`, `X17`, `X18` | **Deliverables:** Recovery qualification report, named schema upgrade fixtures (clean `0 -> 29` and populated pre-release milestones -> `29` + failing-migration recovery), fault-injection evidence, rev-29 backup/restore & `X18` directory/metadata round-trip covering `EPIC-011` (`purpose`, `project_name`, authoring lease invalidation/reopen) and `EPIC-009` (`indefinite_protected` trees, held schedules/retention/exposure).<br>**Assertions:**<br>- `T-010-02-01`: Every restored referenced object passes checksum and data relationships.<br>- `T-010-02-02`: No revived session, silent redispatch or source-root deletion.<br>- `T-010-02-03`: Failed migration preserves recoverable pre-upgrade state. | [backup-recovery.md](../operations/backup-recovery.md), [fixtures.md](../testing/fixtures.md), [data-model.md](../data-model.md), [local-authoring.md](../contracts/local-authoring.md) |
| **3. [TASK-010-03](../tasks/EPIC-010/TASK-010-03.md)**<br>Verify host boundaries and selected-device recovery | [TASK-010-02](../tasks/EPIC-010/TASK-010-02.md) | **Req:** `R08`, `R21`, `R29`, `R30`, `R32`, `R34`, `R38`, `R39`<br>**Acc:** `M08`, `M14`, `M15`, `M17`, `M19`, `M20`<br>**Supp:** `X02`, `X03`, `X04`, `X07`, `X12`, `X16`, `X19` | **Deliverables:** Focused host/session and recovery release record on the packaged `macOS ARM64` Wails `.app`, primary browser and Tailscale private HTTPS route (with explicit per-version `renderer_mappings`), actual tested OS/WebView/browser versions, explicit untested physical-mobile/other-OS limits, and token-free log/export audit.<br>**Assertions:**<br>- `T-010-03-01`: `X02`/`X07`/`X16` pass for `html_js_v1` host boundary, local-byte identity and script/module loading.<br>- `T-010-03-02`: `X03`/`X04` and lifecycle visibility pass; invalid/revoked clients and generated frames cannot use management authority.<br>- `T-010-03-03`: Real selected native/private-web results recorded distinctly from emulation/untested platforms. | [security.md](../operations/security.md), [viewer-protocol.md](../contracts/viewer-protocol.md), [test-strategy.md](../testing/test-strategy.md), [deployment.md](../operations/deployment.md) |
| **4. [TASK-010-04](../tasks/EPIC-010/TASK-010-04.md)**<br>Qualify performance, Korean retrieval and resource behavior | [TASK-010-03](../tasks/EPIC-010/TASK-010-03.md) | **Req:** `R09`, `R29`, `R35`, `R37`, `R39`<br>**Acc:** `C03`, `M07`, `M11`, `M15`<br>**Supp:** `X09`, `X15`, `X18`, `X20` | **Deliverables:** Performance/relevance report measuring HTTP Metadata API p95 (`< 300ms` calibrated target) on 1,000 docs / 5,000 versions / 10,000 edges + 3 simulated clients + 1 worker, `calibration40` (`>= 36/40`) + `document_purpose` filter retrieval regression, idle CPU/memory (zero idle provider process), `F12`/`F14` (`X18`/`X20`) streamed/lazy/context metrics, actual disk/I/O resource-failure recovery and configured AI budget pause captures.<br>**Assertions:**<br>- `T-010-04-01`: Latency/retrieval results include dataset, hardware, method and p95 vs `TASK-001-06` targets/disposition.<br>- `T-010-04-02`: `X18`/`X20` pass beyond former caps; real resource failures and budget pauses report precise recovery.<br>- `T-010-04-03`: Broken/unresponsive page has close/reload/reopen or documented app-restart fallback; no arbitrary admission cap. | [requirements.md](../requirements.md), [observability.md](../operations/observability.md), [fixtures.md](../testing/fixtures.md), [contract-freeze.md](../testing/contract-freeze.md), [search-relevance-worksheet.md](../testing/search-relevance-worksheet.md) |
| **5. [TASK-010-05](../tasks/EPIC-010/TASK-010-05.md)**<br>Complete operator documentation and owner acceptance walkthrough | [TASK-010-04](../tasks/EPIC-010/TASK-010-04.md) | **Req:** `R18`, `R28`, `R29`, `R30`, `R35`, `R38`, `R39`, `R40`<br>**Acc:** `C01`, `C03`, `C04`, `C05`, `C08`, `C09`, `M15`, `M18`, `M19`<br>**Supp:** None | **Deliverables:** Concise user/operator guides (including root `README.md`, install/upgrade/uninstall, Tailscale per-version `renderer_mappings` and `launchd` provider-path guidance), reconciled CLI/UI/backup docs (removing stale rev-15/unimplemented claims), Known Limitations Register (including `DF-01/02/03/05/07/08/09`, `3-A` Codex pin and `1-A` platform limits), hybrid owner UAT worksheet (agent full two-project walkthrough incl. `EPIC-011` authoring/revision & `EPIC-009` schedules/retention + `<= 2` capped live Codex smoke on installed `launchd` service + 10–15 min Master hands-on UAT or honest fallback), and `G-VALUE` comparison.<br>**Assertions:**<br>- `T-010-05-01`: Docs match actual commands, screenshots and compatibility versions.<br>- `T-010-05-02`: No private data/secrets in evidence or example exports.<br>- `T-010-05-03`: Remote/source/provider limitations are visible rather than hidden. | [README.md](../README.md), [ui/flows.md](../ui/flows.md), [release-checklist.md](../operations/release-checklist.md), [knowledge-quality.md](../testing/knowledge-quality.md), [cli.md](../contracts/cli.md), [backup-recovery.md](../operations/backup-recovery.md) |
| **6. [TASK-010-06](../tasks/EPIC-010/TASK-010-06.md)**<br>Close integrated release gate and publish handoff evidence | [TASK-010-05](../tasks/EPIC-010/TASK-010-05.md) | **Req:** `R01`, `R17`, `R19`, `R28`, `R30`, `R34`, `R39`, `R40`<br>**Acc:** `C01`–`C09`, `M01`–`M20`<br>**Supp:** `X05` | **Deliverables:** Final release gate decision record (using [Epic gate template](../templates/epic-gate.md)), completed [acceptance catalog](../testing/acceptance-catalog.md) and [traceability](../testing/traceability.md) status composition, explicit `X05` remaining-unimplemented verification, and final frozen release artifact manifest (re-packaged if `02`–`05` required any code fix).<br>**Assertions:**<br>- `T-010-06-01`: Inherited scenarios under current applicability, supplemental cases and quality gates pass for delivered scope.<br>- `T-010-06-02`: All Epic completion requirements and readiness gates satisfied with zero required `fail`/`blocked`/`not_run`.<br>- `T-010-06-03`: Artifact/toolchain/schema/contract versions match tested install, upgrade and local backup/restore path. | [traceability.md](../testing/traceability.md), [acceptance-catalog.md](../testing/acceptance-catalog.md), [release-checklist.md](../operations/release-checklist.md), [execution-protocol.md](../execution-protocol.md) |

## 4. Concrete Cross-Task Design Resolutions

### 4.1 Packaging, OS service and code-gap closure (`TASK-010-01`)

Before `TASK-010-01` implementation begins, `P01` and `baseline.preflight-codex-pin` confirm whether the host's installed `codex` binary still matches pinned `0.164.0` and `darwin/arm64` SHA-256 `d8990e3ee7acfbc26f91265b12a1a83f0fee40d0e0f8f1f40a37d4ec21f499cf` in `internal/adapters/ai/codex/driver.go`. If mismatched, `task-team-decision` routes to `record-stop` to escalate to Master rather than silently loosening the pin.

`TASK-010-01` closes all concrete pre-release packaging/code gaps in a single frozen release candidate (`RC1`) so `TASK-010-02`..`06` qualify one coherent build:

- **Version & compatibility metadata:** Replace hardcoded `"binary": "development"` and `"product_api": "query_cli_configuration_v1"` in `cmd/haeryong/main.go` with build-injected (`-ldflags`) release version, git commit, build target, `product_api: "1.0"`, SQLite schema revision (`29`), owned skill version/SHA-256 and pinned Codex version metadata.
- **macOS `launchd` user-agent commands (`2-A`):** Implement `haeryong service install`, `service start`, and `service uninstall` on Darwin targeting user-level `~/Library/LaunchAgents/` (non-root, per-profile label, explicit `--profile`/`--data-dir`/`--port`/`--provider-binary` wiring so `launchd`'s minimal `PATH` resolves the pinned host Codex binary cleanly when configured). Clean install preserves loopback `127.0.0.1:9270`, `remote_enabled: false`, `auto_purge_enabled: false` and `maintenance.schedule.mode: manual`. Uninstall unloads and removes only Haeryong's own agent plist without touching library data, backups, other profiles or Tailscale Serve routes. Non-Darwin targets return honest `exit 5` unavailability.
- **Reproducible headless & Wails `.app` packaging:** Add deterministic packaging scripts that produce:
  1. Headless `darwin/arm64` archive (`haeryong` untagged binary, compatibility manifest, Go/npm license & dependency SBOM, `SHA256SUMS`, `INSTALL.md`), verified free of `haeryong_test_state`, `haeryong_native_automation`, `haeryong_provider_live` and `haeryong_provider_replay` tags and free of Wails/AppKit/WebKit/Node dependencies.
  2. Separate matching macOS `Haeryong Companion.app` bundle containing the untagged `desktop/cmd/companion` binary, sibling `haeryong` daemon binary (for explicit start offer only), compiled `dist-native` assets (built reproducibly via `frontend/check_build.py`), `Info.plist`, compatibility manifest and `SHA256SUMS`. Keep fixed companion origin `127.0.0.1:9271` documented separately from Tailscale external HTTPS ports to avoid operator confusion.
- **Adopted deferred feedback (`4-A`):**
  - `DF-06`: Align `frontend/src/app/screens/reader.tsx` with the Versions view so only `metadata_not_supplied` 404 maps to absent metadata while access-loss or other 404s surface the Reader error state (regenerate `internal/webassets/dist` atomically).
  - `DF-04`: Fix Ginkgo `--json-report` / scratch directory handling in `tests/run_checks.py` so canonical `make test` runs no longer leave empty `haeryong-tests-*` directories inside Go package trees.
- **CI workflow alignment:** Update or supplement `.github/workflows/headless.yml` so build/verification workflow definitions reflect current canonical commands (`make test` / packaging checks) without falsely claiming unexecuted remote CI runs.

### 4.2 Schema rev 29 migration, backup/restore and `EPIC-011`/`EPIC-009` recovery (`TASK-010-02`)

- **Named migration matrix:** Explicitly declare the supported initial-release schema baseline (target revision `29`). Prove:
  1. Clean initialization (`0 -> 29`),
  2. Forward migrations from populated representative pre-release schema fixtures (covering Stage A `19 -> 29`, Stage B `25 -> 29`, Authoring `27 -> 29`, and Schedule `28 -> 29`), and
  3. Injected migration-commit failure preserving recoverable pre-migration snapshots (`pre-migration-*.sqlite`) with zero partial schema activation.
- **Strict rev-29 backup/restore boundary:** Exercise coherent backup, corrupt/incomplete refusal, concurrent GC/backup/purge pin protection (`X10`, `X14`), older-backup restore with uncertain provider attempts (`X06`), rotated `runtime_generation`/`auth_epoch`/`stream_epoch` and held exposure/schedules/retention (`X13`), overlay rollback conflict (`X08`), idempotency replay (`X11`), and file-durability barriers (`X17`). Explicitly verify that pre-rev-29 backups are refused before replacement rather than silently converted.
- **Included `EPIC-011` and `EPIC-009` round-trips (`X18`):** Verify `purpose` and admission-time `project_name` snapshots survive backup/restore and portable directory/ZIP export; verify protected restore invalidates active authoring leases, isolates retained prior storage trees and preserves all four `indefinite_protected` authoring/recovery tree classes (`open/conflicted roots`, `Installing/Displaced journals`, `storage/authoring-retained`, `restore prior trees`) while allowing explicit authorized `authoring reopen`.

### 4.3 Host boundaries and selected-device verification (`TASK-010-03`)

- Execute against the **actual packaged `RC` artifacts** (`haeryong` + `Haeryong Companion.app` + installed `launchd` user agent) on `macOS ARM64`, primary desktop browser and same-host Tailscale private HTTPS (`1-A`).
- Exercise `X02`, `X03`, `X04`, `X07`, `X12`, `X16`, `X19`: real multi-page `html_js_v1` JS/modules/workers, host DOM/token/native-bridge denial (verifying `Invoke`-only production surface with zero test/automation bindings), single-use pairing, remembered local/private-HTTPS reload, revocation during live SSE/receipt delivery, broken/stuck page recovery, exact `renderer_mappings` remote rendering and token-free logs/exports.
- Explicitly record tested macOS, WebKit/Wails, Chrome and Tailscale versions alongside `not_run` / outside-target boundaries for physical iOS/Android devices, Linux hosts and AMD64 runtimes.

### 4.4 Performance, Korean retrieval and resource qualification (`TASK-010-04`)

- **New HTTP Metadata API p95 benchmark:** Measure actual authenticated HTTP Metadata API p50/p95 on the declared 1,000-document / 5,000-version / 10,000-edge synthetic corpus with three simulated owner clients and one configured background worker, comparing against `TASK-001-06`'s calibrated `300 ms` p95 target (distinguishing API measurements from the earlier SQL-only baseline).
- **Korean/code & purpose retrieval (`X09`):** Repeat `calibration40` (`>= 36/40` topical top-5, zero denied/trash leakage) and real-sample queries (`Mulgae`/`Gaori`) plus `EPIC-011` `document_purpose` / unclassified historical filter accuracy and latency.
- **Large-directory, context, idle & fault qualification (`X15`, `X18`, `X20`):** Measure `F12` (`40 MiB` HTML + `12 MiB` attachment + 1,024 files) first-page lazy load without all-asset fetch, `F14` (`>= 2 MiB` serialized JSON context) `context_ref` round-trip, idle daemon CPU/memory with zero persistent model process, real disk-space/I/O failure recovery (no partial publication or silent truncation), and owner-configured AI run/attempt/deadline budget pauses. Record any observed `DF-09` writer contention factually without relaxing invariants.

### 4.5 Operator docs, Known Limitations, hybrid UAT and capped live AI smoke (`TASK-010-05`)

- **Documentation reconciliation:** Create concise user/operator documentation (including root `README.md` covering install, `service install/start/stop/uninstall`, Wails `.app`, Tailscale private setup with explicit per-version `renderer_mappings` workflow, backup/restore/export and `launchd` Codex binary configuration). Reconcile stale text in [backup-recovery.md](../operations/backup-recovery.md) (e.g. outdated rev-15 label), [cli.md](../contracts/cli.md), [deployment.md](../operations/deployment.md) and [release-checklist.md](../operations/release-checklist.md) so every documented command matches actual behavior and unsupported items (`systemd`, encrypted export, scheduled backup, `decisions` export) are clearly labelled.
- **Known Limitations Register:** Consolidate `1-A` platform boundaries, `3-A` single-SHA Codex pin, Tailscale manual per-version `renderer_mappings` + daemon restart requirement, non-forensic purge limits, OS/VM rollback limits and deferred items `DF-01`, `DF-02`, `DF-03`, `DF-05`, `DF-07`, `DF-08`, `DF-09`.
- **Hybrid walkthrough & capped live Codex smoke (`5`):**
  1. On the installed `launchd` release service + Wails `.app` + Tailscale private web, run a zero-model `provider status` check verifying `launchd` resolves the pinned Codex binary and subscription auth cleanly.
  2. Execute the complete two-project walkthrough (`Mulgae`/`Gaori`): generation/revision with `EPIC-011` purpose metadata and local authoring, exact cross-project references/backlinks, Review/Notes, manual + scheduled maintenance/retention (`EPIC-009`), remote reconnect and Trash/Restore/Export, using **at most two (2) live Codex calls** (one live cited Ask + one live owned-skill generation/revision or single-unit scan). Compare against `G-VALUE` and intermediate checkpoints without claiming unsupported time-saving percentages.
  3. Conduct a focused 10–15 minute direct Master hands-on UAT pass (or record explicit fallback to agent walkthrough + Master review/signoff with `owner usability: unmeasured`).

### 4.6 Integrated release gate, `X05` and RC re-packaging rule (`TASK-010-06`)

- **RC re-packaging rule:** If `TASK-010-02`..`05` uncover any required product defect and modify code/frontend/desktop inputs, re-run the `TASK-010-01` packaging pipeline before `TASK-010-06` so final artifact hashes, SBOM, compatibility manifest and affected verification receipts all bind to the exact final release commit (enforced again in Validation `verify-rc-lineage`).
- **Explicit `X05` verification targets:** Verify honest `FEATURE_NOT_READY` / unavailable behavior on all remaining non-delivered boundaries of this release: remote unmapped version renderer (`renderer_remote_ingress`), encrypted export flags, scheduled backup, `decisions` export record family and non-Darwin `service install/start/uninstall`.
- **Final acceptance & traceability closure:** Update [acceptance-catalog.md](../testing/acceptance-catalog.md) and [traceability.md](../testing/traceability.md) to compose each scenario's initial feature proof (`EPIC-002`..`009`/`011`) with its `EPIC-010` release-regression proof under the 2026-11-24 release baseline, distinguishing executed `macOS ARM64` scope from unverified platforms. Complete the [Epic gate template](../templates/epic-gate.md) and [release checklist](../operations/release-checklist.md) for Master's final release decision.

## 5. Verification, Equivalence Reuse and Procedure Authoring Evidence

- **Canonical common gate and exact-equivalence reuse ([TESTING.md](../../TESTING.md), [verification profile](../testing/epic-harmony-verification-profile.md)):**
  - `TASK-010-01` modifies Go/frontend/desktop/test-runner code (`code-changed=yes`) and executes the full canonical `make test KEEP_GOING=1`, `python3 -B frontend/check_build.py`, `go -C desktop test -race -count=1 ./...`, `go -C desktop vet ./...` and `python3 -B docs/testing/validate_docs.py` on the frozen `RC1` candidate via `verify-support` (`SO`) + `verification-interpret` (`TO`).
  - Because `make test KEEP_GOING=1` takes ~2h 40m (`1,668+` Go and `379+` Python tests), verification-only Tasks (`TASK-010-02`..`06`) with `code-changed=no` may reuse the passing `RC1` Canonical Common by explicit candidate-tree digest equivalence (`canonical-common-reuse=applicable`), while still running their own Task-specific qualification suites, browser/Wails/Tailscale/install drills and affected documentation checks through `verify-direct` or `verify-support`. Any code fix sets `code-changed=yes`, mechanically blocks `verification-route.reuse`, invalidates prior equivalence, and requires fresh affected checks plus a replacement Canonical Common and RC re-packaging before `TASK-010-06` / Validation `verify-rc-lineage`.
- **Live vs offline provider boundary:** `TASK-010-01`..`04` and all `make test` suites make zero live provider calls. Only `TASK-010-05` uses the pre-authorized `<= 2`-call live Codex smoke budget on the installed `launchd` release build with a private evidence directory (no secrets, tokens, private source or hidden reasoning in tracked files).
- **Evidence residency:** Keep runtime logs, review sessions and temporary scratch directories private; record durable Task records under `docs/testing/` and the final release gate index via [Epic gate template](../templates/epic-gate.md).
- **Custom Podway Procedure v2 authoring & structural verification evidence (2026-11-24, static authoring check only — no session started, no runtime execution or suitability claimed):**
  - **Tooling observed:** `podway` `v0.2.17` (`target: aarch64-apple-darwin`, `contract_manifest_schema: podway.contract-manifest/v2`, `contract_manifest_digest: sha256:f5e56e344a79022766fb69af7991c60d57e7793495b2599c1c3d3ef296309100`), Aquarium `v0.1.23` structural qualifier (`adaptive_qualification.qualify` + `adaptive_squad.validate_mappings`).
  - **[haeryong-epic010-goal-v2.yaml](../../.podway/procedures/haeryong-epic010-goal-v2.yaml):** `format --check`, `validate`, `vet`, `lint --warnings-as-errors`, `check --warnings-as-errors` and `--json procedure preview` all passed (`admissible: true`, `diagnostics_total: 0`, 53 nodes, digest `sha256:37d6df65386c2303207fdbe76e5f59162e485fa1d12cbc4a661d065ae672342b`); Aquarium `v0.1.23` structural dry-run passed (`status: compatible`, `issues: []`, 1,515 symbolic nodes for both `member-task` and `pre-validation-remediation`, `support_assignments: {"verify-support": ...}` valid).
  - **[haeryong-epic010-validation-v2.yaml](../../.podway/procedures/haeryong-epic010-validation-v2.yaml):** `format --check`, `validate`, `vet`, `lint --warnings-as-errors`, `check --warnings-as-errors` and `--json procedure preview` all passed (`admissible: true`, `diagnostics_total: 0`, 41 nodes, digest `sha256:db87b846b985a0525d55696e09005a7f2bd27cca2671511bc42a5ffd9b012f8d`); Aquarium `v0.1.23` structural dry-run passed (`status: compatible`, `issues: []`, 797 symbolic nodes, `support_assignments: {"epic-check-support": ...}` valid).
  - **Qualification limit:** Independent suitability assessment of semantic contracts, `prepare_adaptive_procedure.py` bundle retention and actual runtime progression remain due under Master's explicit `$aquarium:epic-squad` invocation.

## 6. Closeout, Promotion and Dossier Retirement

- Complete `TASK-010-01` through `TASK-010-06` sequentially, updating affected canonical docs and `docs/MANIFEST.md` in the implementing Tasks.
- `EPIC-010` is the sole consumer of `docs/todo/TODO-EPIC-010-execution.md` and the custom `.podway/procedures/haeryong-epic010-*-v2.*` authoring templates. Upon completion of all six Tasks, whole-Epic Validation (`haeryong-epic010-validation-v2.yaml`) and Master's overall release acceptance, promote the durable release outcomes to `## Canonical Outcomes` in [EPIC-010](../epics/EPIC-010.md), replace `## Detailed SOT`, retire this temporary dossier and its active entry in [docs/todo/README.md](README.md) (and remove or retain `.podway/procedures/haeryong-epic010-*-v2.*` per Master's closeout decision), and regenerate `docs/MANIFEST.md`.
