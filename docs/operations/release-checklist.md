# Release acceptance checklist

**Selected release status:** Historical `EPIC-010` completed with passing independent Validation and Master approval for the initial `v0.1.0` macOS ARM64 local qualification ([epic-010-release-gate.md](../testing/epic-010-release-gate.md)). Under [EPIC-015](../epics/EPIC-015.md) (breaking headless cutover; [epic-015-headless-retirement-gate.md](../testing/epic-015-headless-retirement-gate.md)), Haeryong ships exclusively as the headless macOS ARM64 service/CLI/renderer archive (`haeryong-<version>-darwin-arm64.tar.gz`) with **Gul** (`v0.1.1` / `Aquarium interface set v1` Rev `1.7.0` / `5624be70`) as the sole interactive UI and single external Tailscale gateway; trusted web UI serving, Browser Connect pairing, `Haeryong Companion.app`, React web screens, and Haeryong-hosted Tailscale Serve are retired. Qualification limits (no `Gul.app` WKWebView window, manual AppKit picker, live host Tailscale Serve, live AI calls in the `EPIC-015` gate, physical second-device, mobile, sleep/wake, Linux/AMD64, or signing/notarization) remain explicitly recorded in [known-limitations.md](known-limitations.md) and [epic-015-headless-retirement-gate.md](../testing/epic-015-headless-retirement-gate.md). The checklist below preserves the broader historical procedures and applicability.

Apply the [personal-tool amendment](../changes/2026-10-10-personal-tool-revision.md) and [directory-results amendment](../changes/2026-10-10-directory-results-revision.md) and the [Opus reconciliation](../changes/2026-10-11-opus-review-reconciliation.md) throughout. Early G-VIEW evidence requires pinned Wails, the selected primary browser and an actual agent-operated Aside browser on private HTTPS through TASK-001-04 before G-CONTRACT under the [2026-10-15 owner amendment](../decisions.md#owner-amendment-2026-10-15-agent-operated-private-browser-gate); Android Chrome and Safari remain later declared release targets; an unavailable required target remains blocked. Other early evidence starts with the owner's primary setup and a private second device. The initial targets in decisions P-11 and the deployment tiers remain in scope; release claims need evidence for the functionality advertised on each. Superseded threat assumptions and combinations outside the declared targets are not hidden blockers. For EPIC-010's initial macOS ARM64 personal-tool release, also apply the [2026-11-24 release baseline amendment](../decisions.md#owner-amendment-2026-11-24-selected-macos-arm64-release-baseline-for-epic-010), which marks physical second-device, mobile-browser (iOS/iPadOS Safari, Android Chrome), Linux and AMD64 runtime sub-obligations `not_applicable` (`unverified`, non-blocking under `T-010-06-02`) and defines the `knowledge-quality` release-regression basis (inherited `EPIC-006`/`008`/`011` corpora + `TASK-010-04` offline retrieval regressions + `TASK-010-05` installed Codex smoke). The original budget was two. The [bounded 2026-11-25 amendment](../decisions.md#owner-amendment-2026-11-25-bounded-epic-010-installed-smoke-retest) permits the separately recorded retest.

## Selected 1-A disposition

| Section below | Current disposition and source |
| --- | --- |
| Entry | All six ordered Tasks have verified local commits and native handoffs. The [six-gate record](../testing/epic-010-release-gate.md#six-readiness-gates) records selected evidence. The assembled candidate passed separate independent Validation. |
| Product and UI | The [selected scenario matrix](../testing/epic-010-release-gate.md#inherited-scenario-evidence) records each selected pass and its scope. Physical second-device and mobile combinations are outside 1-A and remain unverified. |
| Data and operations | The [recovery](../testing/release-recovery-qualification.md) and [supplemental](../testing/epic-010-release-gate.md#supplemental-contract-evidence) records distinguish real protected recovery, bounded faults and unsupported cases. |
| Host access and AI | The [installed Reader](../testing/installed-reader-qualification.md) and [walkthrough](../testing/release-owner-walkthrough.md) carry exact case evidence, ordinary first-pair Wails limitation and the owner-amended four-attempt smoke. |
| Packaging and sign-off | The pass applies to the [matched artifact manifest and operator procedures](../testing/epic-010-release-gate.md#frozen-release-artifacts). The [accepted closeout](../epics/EPIC-010.md#canonical-outcomes) records the exact overall decision and Validation basis. |
| Release record | Overall `not_run` was the state at member review. The selected local qualification reached `pass` at the accepted closeout. Distribution remains a separate decision. |

The checkboxes below retain the general procedure vocabulary. The selected dispositions and their
evidence are recorded above and in the gate.

## Entry

- [ ] All preceding Epic gates and their completion_requires tasks pass with reviewed actual evidence.
- [ ] All six readiness gates, including G-VALUE, pass their current narrow practical procedures for the chosen implementation and required targets; unavailable required evidence is not a pass.
- [ ] Source-derived requirements, proposed decisions and any approved scope changes are reconciled.
- [ ] Release/version identifiers, toolchain and package/API/skill/config compatibility matrix are pinned.
- [ ] Actual epic-handler metadata has been checked where integration is intended.
- [ ] Before any breaking upgrade from pre-`EPIC-015` (`v0.1.0` rev `29`, `EPIC-018` rev `31`, or `EPIC-012` rev `35`) to headless `EPIC-015` (`rev 36`), the owner verifies **Gul** `v0.1.1` (`Rev 1.7.0` / `5624be70`) readiness, creates a verified coherent pre-upgrade backup (noting exact-schema restore rules and unverified downgrade rollback), confirms CLI `haeryong auth connect` + Gul `shell_origins` registration + Gul `kind: root` registration (`<data-dir>/cockpit/api.sock`) after migration, and reviews [known-limitations.md](known-limitations.md) for CLI/API-retained surfaces and unqualified limits.
- [ ] Under [EPIC-019 verification profile (vp-8)](../testing/epic-019-verification-profile.md), both `make test` (`!deploy`) and mandatory `make test-deploy` (`deploy`) pass with exit `0`, `-race` enabled, zero skips on required tests, and zero `-race` warnings on the frozen release candidate (historical `EPIC-010` 1-A disposition above retains its original pre-`vp-8` basis).
- [ ] The `make test-deploy` receipt verifies all five non-empty valid workload JSON reports inside `deploy-e2e-system`'s `work` directory: `f12.json`, `f12-http.json`, `sc20.json`, `rf07-f12.json`, and `sc16.json`.
- [ ] The `make test-deploy` receipt verifies `-race` `internal/adapters/http/auth/browser/check_cockpit_renderer.py` (`passed=true`) inside `deploy-e2e-ui` (the frozen Companion `desktop/readerfacade` was retired in `TASK-015-03`; the permanent single-port opaque-sandbox renderer and `haeryong-loader-v3` remain verified).

## Product and UI

For EPIC-010's selected release, the physical second-device and mobile portions of the preserved checks below receive their `1-A` applicability disposition. Record actual same-host Chrome and Wails behavior separately. Read the [operator limitations](known-limitations.md) before recording support.

- [ ] The current procedures for all 29 preserved inherited scenarios, X01–X20 and knowledge-quality checks pass with separate early bounded, first integrated feature and release-regression evidence; a review script's all-requirements-per-owner heuristic is not the coverage rule.
- [ ] Desktop and browser use the same library, versions, notes and personal review state.
- [ ] Core workflows work on a real private second device with Wails closed. Functional compatibility for the declared initial desktop/headless/browser targets is recorded before claiming support; extra combinations remain explicitly unverified.
- [ ] Source version, explanation version, personal review, freshness and lifecycle are visibly distinct.
- [ ] New directory versions do not inherit Reviewed; visiting any or every HTML page never completes the whole version automatically.
- [ ] Multiple HTML pages, nested relative modules/assets, optional landing choice or page/file list, query/fragment and Back/Forward work; exact version/page/optional region notes never collide across pages. The selected Wails and private-browser constructions preserve concurrent versions with distinct bytes at identical root-relative fetch/module/worker paths, including new tabs.
- [ ] No compulsory manifest/index/region/source metadata, type whitelist or arbitrary file-size/count/depth cap blocks intake. Missing source metadata is visible as unknown/unverified, while supported previews and downloads expose preserved files.
- [ ] Screen routes, keyboard/touch controls, non-color status cues and disconnected/unsaved behavior are checked.
- [ ] Links preserve exact targets through login/reload; no canonical localhost, delivery credential or silent latest-version substitution. Preferred default, last-opened pointer and per-page position actions have independent state/ETags.

- [ ] Citation resolution, semantic claim support, useful JavaScript/module interaction and Markdown comparison and held-out freshness/relation cases pass the [knowledge-quality method](../testing/knowledge-quality.md); sample statistics are not general guarantees.

## Data and operations

- [ ] Plain directory/ZIP/single-HTML import is atomic; actual corrupt archives/paths/bytes, duplicates and same-ID conflicts have tested behavior. Unknown attachments, absent metadata, retained link entries and normal executable-looking files remain valid content.
- [ ] X18/X20 demonstrate complete content beyond every former package/file-count/context threshold using streams/chunks/cursors/ranges and automatic context_ref. Actual disk/I/O/resource failure has progress, cancellation and resume/retry without partial publication, truncation or skipped files.
- [ ] Shared assets, canonical backlinks, denied/trash visibility and restore identities remain correct.
- [ ] Private local backup captures a coherent DB and referenced content/source inventory with validated checksums; read/staging/backup pins protect concurrent collection.
- [ ] Restore rotates runtime_generation/auth_epoch/stream_epoch, invalidates prior device tokens/cursors and preserves uncertain attempts. A normal owner review precedes resuming affected restored source/provider choices, schedules, purge or exposure.
- [ ] Migration failure, file flush/rename/DB commit faults and interrupted import have tested recovery on isolated profiles; process interruption alone is not claimed as a power-loss test.
- [ ] Config changes are validated, revisioned and visible; remembered source/provider/output settings and mid-run restriction are tested. config_revision and source/disclosure permissions_revision retain their separate roles.
- [ ] Explicit/remembered/new-document association, stable Unfiled fallback, same-operation normalization replay, wrong-target failure, draft replace/reject and monotonic cancel/resume have distinct contract fixtures.
- [ ] Upload discovery/status shows actual persisted staged bytes after reconnect/restart. Sealing/explicit abandonment and Save/Ask adoption races preserve acknowledged bytes and active/unknown/saved/recovery pins; cleanup cannot erase resumable context/result staging based on age, lost heartbeat, mobile suspension or expired delivery lease alone.
- [ ] Scheduled work is durable and bounded; missed runs are honest, not claimed as completed.
- [ ] Retention duration alone cannot enable purge; impact preview and execution-time eligibility are tested.

- [ ] Directory export preserves all selected file paths/types/bytes, subdirectories, empty directories and recorded links without flattening, forced manifest or arbitrary export caps; selected personal metadata keeps exact page anchors and reference states. Separately retained source snapshots are opt-in, while ordinary source files already in the imported directory remain included. Verification is separate from backup recovery and promises no general personal-state merge.
- [ ] No backup yet, a previous complete verified set/time/age, the latest incomplete/failed attempt and a real trial-restore outcome are distinct. Manual backup remains the normal default; checksum verification never claims an unrun restore succeeded.
- [ ] Incomplete or checksum-mismatched backups fail verification. Optional export encryption, when implemented and selected, has a verified round trip and clear missing/wrong-key failure; local backup does not depend on a new key-management platform.

## Host access and AI

The [installed smoke record](../testing/release-owner-walkthrough.md#live-smoke-outcome)
records two historical failures and the two separately authorized saved results.
Task06 and Validation evaluate this evidence with all four dispatches accounted for.

Use the pinned Codex binary from the package manifest. Record the zero-model status readback from the selected installed LaunchAgent before the capped Task05 smoke. The earlier accepted corpora and Task04 retrieval regression retain their exact source and scope in the assembled gate.

- [ ] html_js_v1 runs useful ordinary JavaScript, modules/frameworks, WASM/workers and browser-permitted network/CDNs. The generated frame cannot read host DOM/storage/tokens, invoke native Go bindings or use fabricated messages for management actions; local-byte integrity and broken-page recovery are checked. Authored Service Worker registration/replacement, safe origin reuse and same-site/cross-site storage after reload/restart/foreground follow the [G-VIEW proof](../contracts/viewer-protocol.md#focused-g-view-evidence); cross-version mixing fails.
- [ ] Owner authentication covers private JSON, source, content and events; revoked/expired owner sessions stop protected delivery. The normative [delivery-authority checks](../contracts/authentication.md#content-delivery-authority) pass: scoped Range/retry/resume, observed closure, automatic authorized lease/restart recovery, independent download lifetime, credential placement/exposure and secret redaction. Resumable uploads remain governed by their own adoption/abandonment and persisted pins.
- [ ] First local bootstrap, trusted-device approval, single-use pairing, safe returns and remembered bearer reload pass locally and remotely. Host-origin localStorage remembers access by default while browser storage is available; actual storage loss, explicit expiry, memory-only recovery and optional Home Screen use as a separate storage context are tested separately from normal restart, and normal owner impact confirmation handles management actions.
- [ ] Managed source/provider calls respect remembered owner choices, report actual permissions and cite same-byte exact revisions with truthful observed_input or posthoc_verified basis; provider-input proof is separate from semantic support, and pages without regions have nonvacuous freshness coverage; new scope uses normal owner confirmation. Existing external agents retain their normal environment, without a mandatory OS jail or blanket plugin/hook removal.
- [ ] A supported real provider path is verified for this distribution; no implicit API billing or account/provider fallback exists.
- [ ] Same-daemon attempt_generation, cancellation dispatch rechecks, orphan accounting and restored uncertainty prevent stale application or blind duplicate external work; local worker expiry does not imply a remote call stopped.
- [ ] Logs, exports, fixture data and diagnostic artifacts contain no secret/private-source leakage.

## Packaging and sign-off

Use the [owner walkthrough worksheet](../testing/release-owner-walkthrough.md) to capture actual hands-on UAT or the owner's explicit fallback review/signoff. The UAT decision belongs to Task05. The complete release candidate and Epic closeout receive their later assessment and overall decision separately.

- [ ] Headless installation and release archives (`haeryong-<version>-darwin-arm64.tar.gz`) require neither Wails, Companion, Node, Xcode, nor a GUI session or production development server (zero Companion application, zero native facade, zero `desktop/` or `wails` dependency).
- [ ] Desktop quit/crash cannot stop the daemon; explicit service control behaves separately.
- [ ] The same configurable application listener (default 127.0.0.1:9270) serves local access and the optional private HTTPS proxy. Explicit endpoint changes, port conflicts and local recovery work without a second library or a silently exposed API listener.
- [ ] Fresh install, upgrade, uninstall-with-data-retention choice and local recovery are exercised.
- [ ] Dependency/license inventory, software bill of materials where produced, build checksums and signing/notarization requirements are documented for the chosen distribution.
- [ ] Operator commands and UI documentation match implemented behavior; unsupported paths are labelled.
- [ ] A known-issues register names severity, impact, workaround and explicit release decision.
- [ ] Actual two-project reader/quality evaluation and required release decision are recorded with participant roles; a human owner walkthrough is never inferred from an agent-only run or this checklist.

## Release record

Record release commit, artifact hashes, `vp-8` `make test` and mandatory `make test-deploy` pass receipts (including `f12.json`, `f12-http.json`, `sc20.json`, `rf07-f12.json`, `sc16.json`, and `-race` `check_cockpit_renderer.py`; `desktop/readerfacade` retired in `TASK-015-03`), actual selected devices, provider integration mode, effective-default configuration, focused host/session evidence, full acceptance outcomes, restoration evidence, known issues and final approving actor. Store only sanitized artifacts. Public distribution, signing identities and commercial/provider eligibility remain explicit decisions; this bundle does not authorize or perform publication.
