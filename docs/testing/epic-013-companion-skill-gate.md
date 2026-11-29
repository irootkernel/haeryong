# EPIC-013 companion stack-diagram exit gate and verification manifest

- **Epic:** [EPIC-013](../epics/EPIC-013.md)
- **Member:** [TASK-013-03](../tasks/EPIC-013/TASK-013-03.md)
- **Epic gate decision:** `not_run` (pending whole-Epic independent validation and actual Master overall acceptance before `EPIC-013` closeout)
- **Member `TASK-013-03` technical checks:** `pass` for `T-013-03-01`, `T-013-03-02`, `T-013-03-03`, and `T-013-03-05` (scoped non-LLM observations); `T-013-03-04` gate record assembled, original-goal assessment and actual Master overall acceptance `not_run` (pending)
- **Date:** 2026-11-30
- **Reviewed revision/environment:** Base commit `051f631dee7e12183afea2beb49cf78258bea58d` (`TASK-013-02`) plus hardened `internal/adapters/http/auth/browser/check_reader.py` (`driver_sha256` `d952a8b0e1ab77df370e90a86c6fea924ebc01471c40665047a8cef34324b6fa`) on Darwin ARM64 (`darwin/arm64`), pinned Go `1.27.1` (`GOTOOLCHAIN=local`, `GOPROXY=off`, `GOSUMDB=off`), Wails `v3.0.0-beta.28`, Node `v26.7.0` (packaging and external browser driver only), Xcode `27.2` (`27B52`), Python `3.14.6` (`.venv/bin/python`), HeadlessChrome `158.0.0.0`.
- **Implementer / independent reviewer:** Epic-handler coordinator / independent three-perspective static technical review (ordinal 1 completed with `REQUEST_CHANGES` on pre-hardening tree `f910b76301b4cd57f05c8795bcec38c2514ff65e`; ordinal-2 confirmation review completed with `APPROVE` on hardened tree `10e72d0ed34d3c344119d4f666a8a201c2001ccd`, with doc-only Low/Nit polish settled locally) plus continuous read-only Epic Evaluator.

This record assembles verification evidence for [EPIC-013](../epics/EPIC-013.md) across all three ordered member Tasks (`TASK-013-01`..`TASK-013-03`). Synthetic fixtures, real upstream `caru-ini/stack-diagram` script outputs, and non-LLM unavailable-skill fallback observations are classified separately. Runtime tool paths, session IDs, provider or model names, and private transcripts stay local and are not cited as repository authority.

## Required tasks

| Task | Commit or checkpoint | Evidence link | Required checks pass | Review decision |
| --- | --- | --- | --- | --- |
| `TASK-013-01` | `8a0b5568abbab24bf438089c9c8cb701b54fb786` | [Task01 evidence](companion-stack-diagram.md#task-013-01-owned-skill-v130-and-v130-documentation-sync) | `pass` | Local settlement verified after ordinal-1 review; delegated member closeout complete |
| `TASK-013-02` | `051f631dee7e12183afea2beb49cf78258bea58d` | [Task02 evidence](companion-stack-diagram.md#task-013-02-release-compatibility-manifest-unit-tests-and-intake-docs) | `pass` | Local settlement verified after ordinal-1 review; delegated member closeout complete |
| `TASK-013-03` | Current candidate (`in_review`) | This gate record | `4/5 pass` (`T-013-03-04` pending independent original-goal assessment and Master acceptance) | Ordinal-1 `REQUEST_CHANGES` remediated; ordinal-2 confirmation review passed (`APPROVE`) on `10e72d0ed34d3c344119d4f666a8a201c2001ccd`; doc-only Low/Nit polish settled locally |

## Original Goal and integration

Independent whole-Epic original-goal audit and validation (`aquarium-validation-v2`) across all three member Tasks, integration seams (`use-haeryong` v1.3.0 <-> `compatibility.json` `companion_skills` <-> isolated Reader rendering <-> Decision 5 non-mutation), and parent constraints are `not_run` (pending `TASK-013-03` member commit). This section will be populated with verified original-goal outcomes during whole-Epic validation before Master overall acceptance.

## Gate observables

### 1. Reproducible macOS ARM64 candidate packaging (`T-013-03-01`)

Command executed on the hardened `TASK-013-03` candidate (`--go` pinned to the pre-extracted Go `1.27.1` executable in `GOMODCACHE`, using a disposable scratch output directory outside the checkout, removed after verification):

```sh
python3 -B packaging/build_macos.py --candidate --version 0.1.1-rc.1 --go <pinned-go1.27.1> --output <disposable-scratch>
```

| Observable | Verified result |
| --- | --- |
| Candidate identity | `source_commit`: `051f631dee7e12183afea2beb49cf78258bea58d`; `source_revision`: `candidate:29c1574789624392c2ceb5685abacefd57f1cd9ad1a944915c6cf9e63b263ee2` (rebuilt on hardened `check_reader.py`; earlier pre-hardening build `candidate:c1ee65cbeba7b6b130787dd5c52824745518e8b156edc7bcbfabb0db363f4588` retained as historical) |
| Outer `SHA256SUMS` | `pass` (`outer_sha256sums_verified: true`): `haeryong-0.1.1-rc.1-darwin-arm64.tar.gz` (`77a9002bb970a5f008f3c58fb87d72502b3bad811019bb22c32605f08e18a5ff`), `haeryong-companion-0.1.1-rc.1-darwin-arm64.tar.gz` (`d141fc98667381aa769ef6caf2b84b72d000a83d90f5bb2e8b30b0435b2e1215`) |
| Inner `SHA256SUMS` | `pass` inside both extracted trees (`inner_headless_sha256sums_verified: true`, `inner_companion_sha256sums_verified: true`) |
| Executables | Headless `haeryong` SHA-256 `6511cbb995590a4da22ccf69abe6d00cc5948b5f3992843018d127dc8fabe6d8`; Companion binary SHA-256 `67e105a9b48d764cb212d4d49dd63f00a123eaf5c63c1b47ac7a405600ec0ed9` |
| Bundled skill parity | Both archives bundle byte-identical `skills/use-haeryong/SKILL.md` (`1.3.0`, SHA-256 `c08e1f863415f1fe6041e4d2533b7d997cfc1cbb48662be81bb544388bd3437b`), matching extracted `./haeryong version --json` (`version_json_verified_against_bundled_skill: true`) and repo `skills/use-haeryong/SKILL.md` |
| `compatibility.json` | Identical in both archives (`schema: "haeryong-macos-distribution/v1"`, `ai_default_enabled: false`, `bundled_skill` v1.3.0 + exact `companion_skills` entry for `stack-diagram` with `scope: "authoring_host"`, `used_by: "use-haeryong"`, `optional: true`, `purposes: ["plan", "result_report"]`, `optional_purposes: ["explanation", "investigation"]`, `bundled: false`, `installed_by_haeryong: false`) |
| External skill payload | `0` `stack-diagram` files bundled in either archive |

### 2. Isolated Reader rendering — synthetic fixture (`T-013-03-02`)

Added opt-in `--companion-diagram-only` (with strict CLI provenance guards for `--diagram-html` and `--fixture-label`, plus `--document-purpose` defaulting to `plan`) to [check_reader.py](../../internal/adapters/http/auth/browser/check_reader.py) (`driver_sha256` `d952a8b0e1ab77df370e90a86c6fea924ebc01471c40665047a8cef34324b6fa`). The driver runs outside `make test` and keeps `tests/e2e/` and all canonical stages Node/Playwright-free.

- **Evidence classification:** **Synthetic multi-page `plan` fixture** authored through the real local non-AI CLI (`authoring open` -> `authoring submit --document-purpose plan` -> `authoring release` -> `drafts publish`) against a default AI-OFF daemon (`features.ai == false`, `features.drafts == true`). All Haeryong CLI and daemon processes (through explicit `product.stop()` shutdown) ran under a throwaway `HOME` pre-seeded with `~/.agents/skills/sentinel/SKILL.md` (`d3f2da86f49c031252d3f4306be70335e6776f3dc40ab7368bcf6a6480cde682`) and `~/.claude/skills/sentinel/SKILL.md` (`70f59addd10cfe2b9042fcb82ca184c859d7a59d6fa51e8f80818c12746d9f26`); Chrome (`playwright-cli`) ran under host `HOME` with its isolated profile under scratch.
- **Fixture contents:** `index.html` (`proposed` label, relative link `<a id="diagram-link" href="diagrams/architecture.html">` and relative `<iframe id="diagram-embed" src="diagrams/architecture.html">`) plus self-contained `diagrams/architecture.html` (SHA-256 `dca3154a5d44046a2d37fe5df6f6a2d7fc08149b27e861960073212475b847d0`, placeholder 10-byte WOFF2 `@font-face` data URI exercising CSS presence while real `Geist.woff2`/`JetBrainsMono.woff2` decode is tested in §3 below, inline SVG brand-style tiles, light/dark CSS tokens, `proposed` label).
- **Verified observables (`pass`):**
  - Context-scoped Playwright blocked egress (`page.context().route('**/*', ...)` plus `routeWebSocket`): positive-control egress canary (`https://egress-canary.invalid/probe` from inside the nested diagram iframe) was aborted (`canaryBlockedCount == 1`), while `0` unexpected non-loopback HTTP(S) requests, `0` blocked external requests, `0` blocked WebSocket requests, `0` service-worker registrations, and `0` page errors occurred.
  - Isolated renderer origin (`http://127.0.0.1:9281`) distinct from the ephemeral loopback host origin (`hostOriginDistinctFromReader == true`) on the outer `index.html` frame, the nested `diagrams/architecture.html` `<iframe>` (`nestedParentMatchesOuter == true`, `nestedOrigin == readerOrigin`), and the direct relative-link navigation (`directLinkPageParam == "diagrams/architecture.html"`, `directOrigin == readerOrigin`).
  - Symmetric `probeDiagramDom` assertions passed on both the nested `<iframe>` and direct-link frames (`svgCount == 1`, `textLength == 289`, `hasFontFaceDataUri == true`, `hasDarkMedia == true`, `externalRefsCount == 0`).
  - G-VIEW isolation probes (`hostDOMDenied: true`, `hostStorageDenied: true`, `nativeAbsent: true`, `serviceWorkerRegistrations: 0`) passed on all three frames (outer, nested iframe, and direct link), and post-test `GET /api/v1/versions/{version}` confirmed that forged `management.delete` `postMessage` calls did not delete or alter the version (`forgedDeletePreservedVersion: true`).
  - Post-teardown `lstat`-based inventories (recording entry types, modes, symlink targets, and file SHA-256 digests after `product.stop()`) confirmed both throwaway-`HOME` and real-`HOME` `~/.agents/skills/` and `~/.claude/skills/` trees remained identical (`agents_skills_unchanged: true`, `claude_skills_unchanged: true`, `real_home_skills_unchanged: true`).

### 3. Scoped `caru-ini/stack-diagram` and unavailable-fallback observations (`T-013-03-05`)

Executed under Master's explicit Option A scoped authorization granted on 2026-11-29 (scoped to disposable scratch and throwaway `HOME` without mutating real `~/.agents/skills/` or `~/.claude/skills/` and without invoking live AI/LLM provider calls per `TASK-013-03.md` exclusions). Both runs used `check_reader.py --companion-diagram-only` (`driver_sha256` `d952a8b0e1ab77df370e90a86c6fea924ebc01471c40665047a8cef34324b6fa`), which directly asserts post-teardown `lstat` equality on both throwaway-`HOME` and real-`HOME` `~/.agents/skills/` and `~/.claude/skills/` directories (`real_home_skills_unchanged: true`).

- **Real `caru-ini/stack-diagram` script output (`pass`, non-LLM):**
  - Upstream source: `https://github.com/caru-ini/stack-diagram` at verified commit `1b375941783ff0b1503b91afa079cdf59a966523` (`2026-11-24T05:22:26Z`, `main`).
  - Tooling on authoring host: Python `3.14.6` (stdlib only for `scripts/fetch_icons.py` and `scripts/build.py`), HeadlessChrome `158.0.0.0`.
  - Execution: `fetch_icons.py` requested 4 icons (`go`, `sqlite`, `react`, `chrome`) yielding 6 SVG files (`chrome.svg`, `go.svg`, `go_dark.svg`, `react.svg`, `react_dark.svg`, `sqlite.svg`); `build.py` compiled a draft derived from `skills/stack-diagram/assets/template.html` with bundled `assets/fonts/` (`Geist.woff2`, `JetBrainsMono.woff2`) into a `111,130`-byte self-contained HTML diagram (`SHA-256 ef156e8b95534df52c0d75e4d15df49a822576c35e1a3ffc665cfb38e2ab4243`) carrying explicit `observed` evidence labels, published as `document_purpose: "result_report"` (matching `use-haeryong` v1.3.0's `observed` label rule for reports).
  - Isolated Reader check (`--fixture-label real-stack-diagram --document-purpose result_report --diagram-html <built-html>`, `pass`): `canaryBlockedCount == 1`, `0` unexpected non-loopback requests, `0` blocked external requests, `hasFontFaceDataUri: true` and `externalRefsCount: 0` on both nested `<iframe>` and direct-link frames, `forgedDeletePreservedVersion: true`, G-VIEW isolation passed on all three frames, and post-teardown throwaway-`HOME` and real-`HOME` skill inventories unchanged.
- **Unavailable-skill fallback observation (`pass`, deterministic non-LLM script):**
  - Executed under a dedicated throwaway `HOME` where absence of `~/.agents/skills/stack-diagram/SKILL.md` (`stack_diagram_present_in_agents: false`) and `~/.claude/skills/stack-diagram/SKILL.md` (`stack_diagram_present_in_claude: false`) was probed programmatically before reading `skills/use-haeryong/SKILL.md` v1.3.0 fallback guidance and taking the fallback branch (self-recorded in the retained run summary as `fallback_branch_taken: true`, `live_llm_invoked: false`; the disposable generator script itself was not retained as a tracked artifact) to generate a `1,639`-byte inline-SVG `proposed` fallback diagram HTML (`SHA-256 abcfd95e3b12e398fa268a39b8047e54b87948a2a9b6c83f8a03b53e9a87bbd2`) with explicit unavailable-skill disclosure.
  - Passed via `--fixture-label fallback-inline-svg --document-purpose plan --diagram-html <generated-html>` into `check_reader.py --companion-diagram-only`: published via local non-AI CLI as `document_purpose: "plan"`, rendered cleanly in isolated Chrome Reader with `canaryBlockedCount == 1`, `0` unexpected non-loopback requests, `forgedDeletePreservedVersion: true`, G-VIEW isolation on all three frames, and post-teardown throwaway-`HOME` and real-`HOME` skill inventories unchanged.
  - **Scope qualification:** Both Option A observations were deterministic non-LLM authoring-host executions (`live_llm_invoked: false`, self-recorded in the run summary; neither the disposable real-`stack-diagram` draft nor the fallback generator script was retained as a tracked file); no live external LLM turn was invoked, respecting `TASK-013-03.md`'s `No live AI provider calls` exclusion.

### 4. Canonical common test gate and documentation integrity (`T-013-03-03`)

- **Initial run (retained failed attempt):** `KEEP_GOING=1 gaori run test` (`make test KEEP_GOING=1`) passed `prepare`, `unit`, `integration`, and `persistence`, and failed 2 of 124 E2E cases (`tests/e2e/test_f12.py::test_canonical_f12_streamed_http_import_checkpoint_and_restart` and `tests/e2e/test_scans.py::test_scans_T00801_managed_files_captures_and_crash_restart_recovery`). Direct non-retained `-race` diagnostic reruns confirmed both cases pass cleanly without code or test edits (`110.0s` and `61.1s`) after external-volume I/O contention subsided.
- **Replacement passing canonical run (`pass`):** `KEEP_GOING=1 gaori run test` (`make test KEEP_GOING=1`, `exit 0`, `0` failures, `10,412.9s`) ran on the exact Go/product/packaging/e2e codebase (`051f631dee7e12183afea2beb49cf78258bea58d` plus pre-hardening `check_reader.py` SHA-256 `46e13a1bb1716ddb2d97e292d10cf6c5d6c3bbd0e7d5a6f588d878650f5334ce`, which canonical stages only syntax-check in `prepare`):
  - `prepare`: `pass` (`gofmt -l`, Python syntax, layer declarations, `validate_docs.py`, contract digests, `go mod verify`, `go vet ./...`, dependency direction, 4 cross-builds darwin/linux arm64/amd64).
  - `unit`: `pass` (Go Ginkgo `-race`: 25 suites; Pytest `tests/unit`: 137 passed, including `tests/unit/test_packaging_manifest.py` 2/2).
  - `integration`: `pass` (Go Ginkgo `-race`: 9 suites; Pytest `tests/contracts` + `docs/testing/test_validate_docs.py`: 126 passed).
  - `persistence`: `pass` (Go Ginkgo `-race`: 20 suites, including `T011SK01` historical `1.0.0` continuation and AI workflow composition).
  - `e2e`: `pass` (Pytest `tests/e2e` against `-race`-built `cmd/haeryong`: 124 passed, Node/Playwright-free, AI off by default).
- **Post-hardening affected checks (`pass`):** After hardening `internal/adapters/http/auth/browser/check_reader.py` (which is never executed by `unit`, `integration`, `persistence`, or `e2e`, only syntax-checked by `prepare`) and updating the documentation overlay, re-verified `gaori run test-prepare` (`make test-prepare`, covering Python syntax on hardened `check_reader.py`, `validate_docs.py`, `go vet ./...`, and all 4 cross-builds), `gaori run docs-integrity` (`0` issues, exact `docs/MANIFEST.md`), `pytest docs/testing/test_validate_docs.py` (`13/13` passed, directly observed), and `git diff --check -- docs` (clean).

## Acceptance and quality coverage

| Requirement / Acceptance | Owning Task(s) | Delivered proof and qualification boundary |
| --- | --- | --- |
| `R11`, `R18`, `C01` | `TASK-013-01`, `TASK-013-03` | `skills/use-haeryong/SKILL.md` v1.3.0 declares `metadata.companion_skills: "stack-diagram"` with usage, relative self-contained HTML placement, honesty labels (`proposed`/`observed`/`qualified inference`/`conceptual illustration`), non-mutation of `~/.agents/skills/` and `~/.claude/skills/`, and graceful fallback; `GSKILL01` and `T011SK01` preserve flat `haeryong version --json` and historical `1.0.0` continuation. |
| `R18`, `R39`, `M10` | `TASK-013-02`, `TASK-013-03` | `packaging/build_macos.py` (`compatibility_manifest`) emits strictly additive `companion_skills` under `haeryong-macos-distribution/v1`; `tests/unit/test_packaging_manifest.py` passes in `make test-unit`; `docs/contracts/package.md` freezes the canonical schema; candidate `0.1.1-rc.1` archives verify byte-identical `SKILL.md` v1.3.0 and `compatibility.json` with `0` bundled `stack-diagram` payload files. |
| `R40`, `C03` | `TASK-013-03` | Synthetic `plan` (`T-013-03-02`), real `caru-ini/stack-diagram` `result_report` (`T-013-03-05`), and non-LLM inline-SVG fallback `plan` (`T-013-03-05`) multi-page directories authored via default AI-OFF CLI render in Haeryong's isolated Chrome Reader with context-scoped egress blocking verified by positive canary (`canaryBlockedCount == 1`), `0` unexpected non-loopback requests, nested relative `<iframe>` + direct link symmetric DOM probes, G-VIEW isolation on all three frames, and post-teardown `lstat` non-mutation of throwaway-`HOME` and real-`HOME` skill directories. |

## Retained limits and external Aquarium handoff boundaries

- **Synthetic vs real vs non-LLM scope:** `T-013-03-02` uses a synthetic fixture with a 10-byte placeholder WOFF2 `@font-face` stub. `T-013-03-05` ran real upstream `caru-ini/stack-diagram` `fetch_icons.py` and `build.py` scripts at commit `1b375941783ff0b1503b91afa079cdf59a966523` (inlining full `Geist.woff2` and `JetBrainsMono.woff2`) and a deterministic non-LLM unavailable-skill fallback script probing absent `stack-diagram` under throwaway `HOME` (disposable draft/generator scripts were not retained; `fallback_branch_taken` and `live_llm_invoked: false` are self-recorded in the run summary alongside output HTML digests). No live external LLM turn was executed (`TASK-013-03.md` excludes live AI provider calls), and optional Playwright PNG export (`render_png.py`) was not exercised.
- **Playwright egress scope:** Blocked-egress enforcement covers Playwright context-visible HTTP(S) and WebSocket requests plus empty `serviceWorker` registrations; browser-internal DNS prefetch outside Playwright interception is not separately instrumented.
- **Authoring-host runtime separation:** Python 3.9+, icon-fetch network access, optional Playwright/Chromium, and `npx skills add caru-ini/stack-diagram` belong strictly to external authoring hosts; Haeryong binaries, daemon, `go.mod`/`desktop/go.mod`, `make test`, and `tests/e2e/` stay Node/Playwright-free and AI stays off by default (`ai.enabled: false`).
- **External Aquarium handoff:** Registering `haeryong v0.1.1` and `caru-ini/stack-diagram` (including selecting Aquarium's upstream commit pin) in Aquarium's `references/tool-catalog.md` and `dev-setup-global` belongs to the external Aquarium repository after `v0.1.1` release and is not mutated by `EPIC-013`.
- **Platform & release limits:** Candidate archives (`0.1.1-rc.1`) are unsigned and unnotarized macOS ARM64 builds; no `v0.1.1` release tag or publication is performed by `EPIC-013`.
- **Release notes:** `CHANGELOG.md` was updated under `## v0.1.1 - Unreleased` in `TASK-013-02`; `TASK-013-03` requires no additional release-note entry (`intentional no-note`).

## Decision

- **Epic gate verdict:** `not_run` (rationale: `T-013-03-01`, `T-013-03-02`, `T-013-03-03`, and `T-013-03-05` are `pass`, the `T-013-03-04` gate record is assembled, and `TASK-013-03` ordinal-2 confirmation review passed with `APPROVE`, while whole-Epic independent original-goal validation and actual Master overall acceptance remain `not_run` pending completion before `EPIC-013` closeout).
- **Independent reviewer:** Assigned (independent three-perspective static technical review — ordinal-2 `APPROVE` on `10e72d0ed34d3c344119d4f666a8a201c2001ccd` — plus continuous read-only Epic Evaluator).
- **Date:** 2026-11-30.
- **Next allowed Epic/task:** Commit `TASK-013-03`, complete whole-Epic validation (`aquarium-validation-v2`), obtain actual Master overall acceptance to close [EPIC-013](../epics/EPIC-013.md), and then proceed to [EPIC-014](../epics/EPIC-014.md) (per the 2026-11-29 owner order `EPIC-013 -> EPIC-014 -> EPIC-012 -> EPIC-015`).
