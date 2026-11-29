# Companion stack-diagram authoring evidence (EPIC-013)

**Epic:** [EPIC-013](../epics/EPIC-013.md)
**Source baseline:** `eaec0c7bbcde390353063cd2ec5c0fca7fe33cde`
**Environment/toolchain:** Darwin ARM64 (`darwin/arm64`), pinned Go `1.27.1` (`GOTOOLCHAIN=local`, `GOPROXY=off`, `GOSUMDB=off`), Python 3.14 (`.venv/bin/python`) with PyYAML and pytest.

This record tracks task-level implementation evidence for `TASK-013-01` and `TASK-013-02` under [EPIC-013](../epics/EPIC-013.md). The assembled Epic gate record belongs to `TASK-013-03`. Runtime tool paths, session IDs, provider or model names, and private transcripts remain local and are not cited as repository authority.

## TASK-013-01: Owned skill v1.3.0 and v1.3.0 documentation sync

- **Task:** [TASK-013-01](../tasks/EPIC-013/TASK-013-01.md)
- **Implementation status:** `done` (committed on `main` as `8a0b5568abbab24bf438089c9c8cb701b54fb786`)
- **Evidence status:** `pass` for Task01 focused Go, dependency, and documentation checks
- **Reviewed candidate tree:** `cc5b9596382f56e47224d59ad3b433e312a4a354` (pre-settlement static technical review); local settlement delta applied and re-verified on the final staged candidate
- **Implementer / independent reviewer:** Epic-handler coordinator / independent three-perspective static technical review plus continuous read-only Epic Evaluator
- **Owned skill identity:** `skills/use-haeryong/SKILL.md` version `1.3.0`, SHA-256 `c08e1f863415f1fe6041e4d2533b7d997cfc1cbb48662be81bb544388bd3437b` (updated from pre-settlement `a45d5d8ff9b45a236f616a152aa1994af5d56ecf3a59ea0ad8ad7b818838c476` after clarifying optional availability in the purpose table and `managed-generation` offline guidance)

### Actual outcome

Upgraded `skills/use-haeryong/SKILL.md` from `1.2.0` to `1.3.0` and added `metadata.companion_skills: "stack-diagram"`. Added authoring guidance for `plan` and `result_report` (and optional `explanation`/`investigation`) architecture diagrams using the externally installed `caru-ini/stack-diagram` skill when available in the authoring host environment, relative self-contained HTML placement (`diagrams/<name>.html`, link or relative `<iframe>`, excluding scratch and icon caches), local honesty labels (`proposed`, `observed`, `qualified inference`, `conceptual illustration`), non-mutation of `~/.agents/skills/` and `~/.claude/skills/`, `managed-generation` inline-SVG fallback guidance, and graceful fallback when `stack-diagram` is unavailable. Aligned `GSKILL01` and `T011SK01` to `"1.3.0"` while keeping `testdata/use-haeryong-1.0.0.txt` and historical `1.0.0` continuation intact. Synchronized all six active version-bearing canonical documents (`docs/contracts/ai-adapter.md`, `docs/examples/use-haeryong-skill.md`, `packaging/INSTALL.md`, `README.md`, `docs/user/operator-guide.md`, `docs/operations/known-limitations.md`), updated current-checkpoint state overlays in `docs/epics/EPIC-013.md`, `docs/todo/TODO-EPIC-013-stack-diagram-authoring.md`, `docs/requirements.md`, and `AGENTS.md`, and regenerated `docs/MANIFEST.md`.

Excluded scope preserved: no edits to `packaging/build_macos.py`, `docs/contracts/package.md`, `CHANGELOG.md`, `go.mod`/`go.sum`, `desktop/go.mod`/`desktop/go.sum`, daemon endpoints, SQLite schema, or external Aquarium files. Top-level `Planned` labels in `docs/roadmap.md` and `docs/README.md` remain for final Epic closeout.

### Case evidence

| Case | Fixture or target | Expected observable | Command or procedure | Actual result | Evidence location |
| --- | --- | --- | --- | --- | --- |
| `T-013-01-01` | Embedded `skills/use-haeryong/SKILL.md` and `cmd/haeryong` CLI (`GSKILL01`) | `skills.Owned()` and `haeryong version --json` return flat `map[string]string` with `"skill": "1.3.0"` and exact `skill_sha256` without loading a provider | `GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off <go1.27.1> test -race -v ./cmd/haeryong -ginkgo.focus=GSKILL01` | `pass` on final bytes (1 passed, 0 failed; `skill_sha256` `c08e1f863415f1fe6041e4d2533b7d997cfc1cbb48662be81bb544388bd3437b`) | [owned_skill_test.go](../../cmd/haeryong/owned_skill_test.go) |
| `T-013-01-02` | `skills/use-haeryong/SKILL.md` | Declares `metadata.version: "1.3.0"` and `metadata.companion_skills: "stack-diagram"`; covers usage triggers, relative self-contained HTML placement without scratch leakage, `proposed`/`observed`/`qualified inference`/`conceptual illustration` labels, no `~/.agents/skills/` mutation, and graceful fallback | Direct inspection of `skills/use-haeryong/SKILL.md` and `skills.Owned()` parsing via `GSKILL01` | `pass` | [SKILL.md](../../skills/use-haeryong/SKILL.md) |
| `T-013-01-03` | `tests/integration/ai-workflows/owned_guidance_test.go` (`T011SK01`) with `testdata/use-haeryong-1.0.0.txt` (offline controlled protocol peer, no model) | `current.Version == "1.3.0"`; older admitted `1.0.0` job preserves original skill bytes/SHA/path across reopen and completes saved continuation with zero additional Execute | `TMPDIR=<physical-scratch> GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off <go1.27.1> test -race -v ./tests/integration/ai-workflows -ginkgo.focus=T011SK01` | `pass` on final bytes (1 passed, 0 failed; `old_skill_version: 1.0.0`, `new_skill_version: 1.3.0`, `new_skill_sha256: c08e1f863415f1fe6041e4d2533b7d997cfc1cbb48662be81bb544388bd3437b`, `continuation_execute_count: 0`, `new_admission_execute_count: 0`). An initial run without a physical `TMPDIR` failed macOS `/var` symlink verification in `skills.Materialize`; setting physical `TMPDIR` (matching `tests/run_checks.py`) passed. | [owned_guidance_test.go](../../tests/integration/ai-workflows/owned_guidance_test.go) |
| `T-013-01-04` | Root and `desktop/` module files and `./cmd/haeryong` dependency graph | Zero new Go, Node.js, Python, or Playwright dependencies; `go vet ./...` passes | Baseline `<go1.27.1> list -deps ./cmd/haeryong \| shasum -a 256` captured on clean base `eaec0c7bbcde390353063cd2ec5c0fca7fe33cde` before Task01 edits, compared post-edit alongside `git diff -- go.mod go.sum desktop/go.mod desktop/go.sum` and `<go1.27.1> vet ./...` | `pass` (empty module diff; dependency digest unchanged at `7e00bc0981c80bed66402c952db7a2a327ba19795f9f833e8e03af7bb97314dc`; `go vet ./...` exited 0) | [go.mod](../../go.mod), [desktop/go.mod](../../desktop/go.mod) |
| `T-013-01-05` | Six version-bearing docs and `docs/MANIFEST.md` | All six docs agree on `use-haeryong` v1.3.0; `validate_docs.py` exits 0 with zero issues and clean `git diff --check -- docs` | `.venv/bin/python -B docs/testing/validate_docs.py --manifest > docs/MANIFEST.md`, `validate_docs.py` (via Gaori `docs-integrity`), `git diff --check -- docs` | `pass` on final staged Task01 tree (0 issues, clean diff check) | [MANIFEST.md](../MANIFEST.md) |

### Contract, state and recovery effects

- Additive skill frontmatter key `metadata.companion_skills: "stack-diagram"` and `metadata.version: "1.3.0"`. `skills.Owned()` parses `name` and `metadata.version` without breaking; `haeryong version --json` retains its flat `map[string]string` envelope.
- Zero SQLite schema migrations (schema revision 29 unchanged), zero HTTP or local-control endpoint changes, zero AI enablement (`ai.enabled: false` preserved). Historical admitted `1.0.0` generation jobs continue using their originally admitted skill bytes/SHA without another Execute.

### Review and handoff

- Independent static technical review (ordinal 1) evaluated isolated staged tree `cc5b9596382f56e47224d59ad3b433e312a4a354` across Code/Tests, Requirements/Contracts, and Verification/Exclusions perspectives. It confirmed static satisfaction of `T-013-01-01`..`05` and clean exclusion boundaries, and reported one Medium documentation-consistency finding (`M1`: stale planned-only wording in `EPIC-013.md` and the execution dossier) plus Low findings (`L1` state overlays in `AGENTS.md`/`requirements.md`, `L2` evidence-record provenance and links, `L3` optional-availability wording in the `SKILL.md` table, `L4` `managed-generation` inline-SVG note, and informational `L5` noting `metadata.companion_skills` unit testing belongs to `TASK-013-02`).
- Local settlement resolved `M1` (`local-verified-fix`), `L1` and `L2` (`low-self-evident-fix`), and `L3` and `L4` (`low-bounded-fix`, re-verified with `-race` `GSKILL01`, `-race` `T011SK01`, `go vet ./...`, unchanged dependency digest, `validate_docs.py`, and `git diff --check -- docs`). `L5` stays with `TASK-013-02` (`T-013-02-01`). The static technical review predates the locally verified settlement delta.
- `CHANGELOG.md` is intentionally unchanged in `TASK-013-01` (`intentional no-note`) per Task01 exclusions; `TASK-013-02` adds the `v0.1.1 - Unreleased` entry alongside `compatibility.json` `companion_skills`.
- Limits: Task01 covers focused Go `-race` checks, `go vet ./...`, dependency invariance, and documentation integrity only. `make test`, `compatibility.json` `companion_skills`, macOS candidate packaging, isolated Reader rendering, and external `stack-diagram` checks belong to `TASK-013-02` and `TASK-013-03`.
- Next ordered member: [TASK-013-02](../tasks/EPIC-013/TASK-013-02.md).

## TASK-013-02: Release compatibility manifest, unit tests, and intake docs

- **Task:** [TASK-013-02](../tasks/EPIC-013/TASK-013-02.md)
- **Source baseline:** `8a0b5568abbab24bf438089c9c8cb701b54fb786`
- **Implementation status:** `done` (delegated member acceptance pending commit)
- **Evidence status:** `pass` for Task02 unit, upstream verification, and documentation checks
- **Reviewed candidate tree:** `b97ddba956592f23e795dc35c101fb4e512b9790` (pre-settlement static technical review); local settlement delta applied and re-verified on the final staged candidate
- **Implementer / independent reviewer:** Epic-handler coordinator / independent three-perspective static technical review plus continuous read-only Epic Evaluator
- **Verified upstream `caru-ini/stack-diagram` commit:** `1b375941783ff0b1503b91afa079cdf59a966523` (`2026-11-24T05:22:26Z`, `main`, read-only GitHub API inspection of `commits/main`, `skills/stack-diagram/SKILL.md`, and `README.md` confirming MIT license and SIL OFL 1.1 bundled fonts declared in `SKILL.md` frontmatter, repository `https://github.com/caru-ini/stack-diagram`, standalone install command `npx skills add caru-ini/stack-diagram` in `README.md`, stdlib Python 3.9+ scripts `fetch_icons.py`/`build.py` plus optional Playwright + Chromium for `render_png.py`, and self-contained HTML output with inlined fonts and logos from `assets/template.html`).

### Actual outcome

Refactored `packaging/build_macos.py` to extract the pure `COMPANION_SKILLS` tuple and `compatibility_manifest(...)` helper used by `build()`, emitting the strictly additive `companion_skills` array under `"schema": "haeryong-macos-distribution/v1"` (`stack-diagram`, `https://github.com/caru-ini/stack-diagram`, `skills/stack-diagram`, `authoring_host`, `use-haeryong`, `optional: true`, `purposes: ["plan", "result_report"]`, `optional_purposes: ["explanation", "investigation"]`, `bundled: false`, `installed_by_haeryong: false`) without bundling any external `stack-diagram` files or adding `packaging/__init__.py`. Added deterministic Python unit tests in `tests/unit/test_packaging_manifest.py` (`pytestmark = pytest.mark.unit`, loading `packaging/build_macos.py` via `importlib.util.spec_from_file_location`), enrolled in `make test-unit`. Added `## Release compatibility manifest` to `docs/contracts/package.md` cross-linked from `docs/contracts/ai-adapter.md`, and aligned `CHANGELOG.md` (`## v0.1.1 - Unreleased`), `TESTING.md`, `packaging/INSTALL.md`, `README.md`, `docs/user/operator-guide.md`, `docs/operations/known-limitations.md`, and `docs/MANIFEST.md`.

Excluded scope preserved: no full macOS archive build (`TASK-013-03`), no runtime skill installer, no changes to `haeryong version --json`, no edits to the external Aquarium repository, and no release tagging or publication.

### Case evidence

| Case | Fixture or target | Expected observable | Command or procedure | Actual result | Evidence location |
| --- | --- | --- | --- | --- | --- |
| `T-013-02-01` | `tests/unit/test_packaging_manifest.py`, `packaging/build_macos.py`, `skills/use-haeryong/SKILL.md` | Unit test passes under `make test-unit` without `packaging/__init__.py`; asserts literal `metadata.version == "1.3.0"`, `metadata.companion_skills` matching `companion_skills[].name`, `"schema": "haeryong-macos-distribution/v1"`, faithful `bundled_skill` copy, and exact `companion_skills` fields | `make test-unit` (via Gaori `test-unit`) | `pass` (verified under full `make test-unit`) | [test_packaging_manifest.py](../../tests/unit/test_packaging_manifest.py), [build_macos.py](../../packaging/build_macos.py) |
| `T-013-02-02` | Upstream `caru-ini/stack-diagram`, `docs/contracts/package.md`, and derived intake/test docs | Upstream commit `1b375941783ff0b1503b91afa079cdf59a966523` verified; `docs/contracts/package.md` owns canonical schema and precedence; `CHANGELOG.md`, `TESTING.md`, `packaging/INSTALL.md`, `README.md`, `docs/contracts/ai-adapter.md`, `docs/user/operator-guide.md`, and `docs/operations/known-limitations.md` agree with it and with Decision 5 | Read-only GitHub API check of `caru-ini/stack-diagram` `main`, `skills/stack-diagram/SKILL.md`, and `README.md`, plus direct cross-document inspection | `pass` | [package.md](../contracts/package.md#release-compatibility-manifest), [CHANGELOG.md](../../CHANGELOG.md) |
| `T-013-02-03` | All canonical docs and `docs/MANIFEST.md` | `validate_docs.py` exits `0` with zero issues, exact `docs/MANIFEST.md` coverage, and clean `git diff --check -- docs` | `.venv/bin/python -B docs/testing/validate_docs.py --manifest > docs/MANIFEST.md`, `validate_docs.py` (via Gaori `docs-integrity`), `git diff --check -- docs` | `pass` | [MANIFEST.md](../MANIFEST.md) |
| `T-013-02-04` | `docs/testing/test_validate_docs.py` | Documentation validator test suite passes with zero regressions | `HAERYONG_DOCS_TEST_TMP_ROOT=<scratch> .venv/bin/python -B -m pytest docs/testing/test_validate_docs.py` | `pass` | [test_validate_docs.py](test_validate_docs.py) |

### Contract, state and recovery effects

- Strictly additive `companion_skills` array in `compatibility.json` under `"schema": "haeryong-macos-distribution/v1"`. Existing consumers ignoring unknown keys stay compatible; `haeryong version --json` retains its flat `map[string]string` envelope.
- Zero SQLite schema, Go binary, daemon endpoint, or AI default-off changes. No `packaging/__init__.py` created.
- Release notes: `CHANGELOG.md` updated under `## v0.1.1 - Unreleased` (`entry`).

### Review and handoff

- Independent static technical review (ordinal 1) evaluated isolated staged tree `b97ddba956592f23e795dc35c101fb4e512b9790` across Code/Tests, Requirements/Contracts, and Verification/Exclusions perspectives. It confirmed static satisfaction of `T-013-02-01`, `T-013-02-03`, historical `T-013-02-04`, and all exclusion boundaries, and reported one Medium documentation-accuracy finding (`M1`: operator docs phrased Aquarium delivery of `stack-diagram` as current delivery rather than external Aquarium `dev-setup-global` ownership) plus five Low findings (`L1` `CHANGELOG.md` omitting `~/.claude/skills/`, `L2` unmarked partial JSON excerpt in `docs/contracts/package.md`, `L3` missing `bundled_skill` field table in `docs/contracts/package.md`, `L4` unit test not locking the full 17-key manifest set, and `L5` missing `Implementer / independent reviewer` metadata line in this record).
- Local settlement resolved `M1` (`local-verified-fix`), `L1`, `L2`, `L3`, and `L5` (`low-self-evident-fix`), and `L4` (`low-bounded-fix`, locking the full 17-key `compatibility_manifest` dict and aligning synthetic `artifact_metadata` keys with `cmd/haeryong/version.go`), then re-verified `tests/unit/test_packaging_manifest.py`, full `make test-unit` (via Gaori `test-unit`), `validate_docs.py` (via Gaori `docs-integrity`), `pytest docs/testing/test_validate_docs.py`, and `git diff --check -- docs` on the final staged candidate. The static technical review predates the locally verified settlement delta.
- Limits: Task02 covers deterministic unit checks (`make test-unit`), upstream metadata verification, and documentation integrity only. Full macOS ARM64 candidate packaging, isolated Reader rendering, real `stack-diagram` authoring observation, and complete canonical `make test` belong to `TASK-013-03`.
- Next ordered member: [TASK-013-03](../tasks/EPIC-013/TASK-013-03.md).
