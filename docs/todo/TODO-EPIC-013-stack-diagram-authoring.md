# EPIC-013 companion stack-diagram authoring execution dossier

## Purpose and authority

This temporary execution SOT links the requirements for the sole consumer
[EPIC-013](../epics/EPIC-013.md). It owns no product requirements, identifiers,
lifecycle state or evidence verdicts. [The roadmap](../roadmap.md) and Epic/Task
frontmatter remain authoritative. Follow the [execution protocol](../execution-protocol.md),
the [owner direction](../decisions.md#owner-amendment-2026-11-29-companion-stack-diagram-authoring-guidance-and-release-metadata)
and the [requirements](../requirements.md#planned-companion-stack-diagram-authoring).

At initial registration the Epic and all three members were planned with no passed gate. Currently `EPIC-013` is `in_progress`: `TASK-013-01` (`8a0b5568abbab24bf438089c9c8cb701b54fb786`) delivered `use-haeryong` v1.3.0 and v1.3.0 doc synchronization, `TASK-013-02` (`051f631dee7e12183afea2beb49cf78258bea58d`) delivered `compatibility.json` `companion_skills`, unit tests, canonical schema documentation, and `CHANGELOG.md` / intake doc alignment ([Task01–02 evidence](../testing/companion-stack-diagram.md)), and `TASK-013-03` (`fd6b67da5362973b757c1b0b9019cacf378ffa49`) verified candidate `0.1.1-rc.1` packaging, synthetic and real `stack-diagram` + fallback isolated Reader rendering, and the complete canonical `make test` gate ([assembled gate record](../testing/epic-013-companion-skill-gate.md)); whole-Epic validation confirmation and Master overall acceptance remain required before closeout. [EPIC-010 Canonical Outcomes](../epics/EPIC-010.md#canonical-outcomes)
retain their original qualifications. Execution rechecks that predecessor at its
committed revision.

## Ordered ownership and acceptance

The dependency chain is `EPIC-010 -> EPIC-013 -> EPIC-014 -> EPIC-012 -> EPIC-015` (`EPIC-014` depends on `EPIC-013`, and `EPIC-012` depends on `EPIC-014`). Within EPIC-013, execute Task01 -> Task02
-> Task03. Each linked Task owns its complete original observable assertion set;
this map adds no second acceptance engine.

| Owner | Required outcome and canonical handoff | Original assertions |
| --- | --- | --- |
| [Task01](../tasks/EPIC-013/TASK-013-01.md) | `skills/use-haeryong/SKILL.md` v1.3.0 (`metadata.companion_skills: "stack-diagram"`, `plan`/`result_report` diagram guidance, relative self-contained HTML placement, evidence labels including `qualified inference`, graceful fallback), `GSKILL01` and `T011SK01` alignment, zero Go/Node/Python dependency changes, and v1.3.0 doc sync (`ai-adapter.md`, `use-haeryong-skill.md`, `INSTALL.md`, `README.md`, `operator-guide.md`, `known-limitations.md`, `MANIFEST.md`) | T-013-01-01 through T-013-01-05 |
| [Task02](../tasks/EPIC-013/TASK-013-02.md) | Upstream `caru-ini/stack-diagram` commit-pinned verification, pure `compatibility_manifest(...)` helper in `packaging/build_macos.py` emitting additive `companion_skills`, deterministic `tests/unit/` test (`pytest.mark.unit`, file-path loaded via `importlib.util.spec_from_file_location`, run by `make test-unit`) cross-checking `SKILL.md` frontmatter ↔ `compatibility.json`, canonical schema in [package contract](../contracts/package.md), and synchronized `CHANGELOG.md` / `TESTING.md` / `INSTALL.md` / `README.md` / `ai-adapter.md` / `operator-guide.md` / `known-limitations.md` / `MANIFEST.md` | T-013-02-01 through T-013-02-04 |
| [Task03](../tasks/EPIC-013/TASK-013-03.md) | Reproducible macOS ARM64 candidate packaging check, opt-in `internal/adapters/http/auth/browser/check_reader.py` verification (outside `make test`) on a labelled synthetic multi-page `diagrams/*.html` fixture (0 non-loopback requests under blocked egress, nested relative `<iframe>` load, G-VIEW isolation, throwaway-`HOME` skill-dir non-mutation), canonical `make test`, docs integrity, assembled Epic gate record (`T-013-03-04`), and conditional scoped real `stack-diagram` + fallback observation (`T-013-03-05`); [common test contract](../../TESTING.md), [knowledge quality](../testing/knowledge-quality.md) | T-013-03-01 through T-013-03-05 |
| [Epic exit](../epics/EPIC-013.md#exit-gate) | Complete member assertions and integration seams, independent original-goal assessment, actual Master overall acceptance before closeout | Epic assembled goal and exit |

## Cross-task entry and safety boundaries

Haeryong neither installs nor executes `stack-diagram`, and never modifies
`~/.agents/skills/` or agent-specific skill directories such as
`~/.claude/skills/` (Decision 5's no-global-edit and byte-identical bundling
invariants remain unchanged; only the bundled skill version advances from
`1.2.0` to `1.3.0` when `TASK-013-01` delivers). All runtime tooling required by
`stack-diagram` (Python 3.9+, icon network access, Playwright/Chromium or
Node/`npx`) belongs strictly to the external authoring LLM host. Haeryong's Go
binary, daemon and canonical test gates stay Node-free, and AI remains off by
default (`ai.enabled: false`).

`haeryong version --json` keeps its flat `map[string]string` envelope (`skill`
and `skill_sha256`) so existing CLI consumers do not break; structured,
strictly additive `companion_skills` metadata lives in `compatibility.json`
beside `bundled_skill` under `"schema": "haeryong-macos-distribution/v1"`.
Historical admitted `1.0.0` generation jobs stay pinned to their original skill
bytes/version/SHA across the `1.3.0` upgrade without repeating Execute.

No artificial privacy restriction is added to `stack-diagram` usage in
`use-haeryong`: diagram generation runs locally in the authoring host with the
same LLM that is already authoring the document. Diagrams preserve
`skills/use-haeryong/SKILL.md`'s existing source-grounded honesty taxonomy
(`directly supported observation`, `qualified inference`, `conceptual
illustration`), refined for diagrams with `proposed` (in a `plan`) and
`observed` (in a `result_report`), and exclude temporary scratch/icon-cache
folders from the submitted result directory. Per
[viewer-protocol.md](../contracts/viewer-protocol.md#one-normal-web-content-profile),
self-contained diagram HTML is an authoring reliability choice rather than a
Reader ban on network/CDN access.

This registration grants planning-document changes only. Product implementation,
packaging runs, Aquarium repository changes, staging, commit and release
publication each require their own explicit authorization.

## External Aquarium handoff and open design decisions

Aquarium (`dev-setup-global`, external repository) owns installing and updating
`stack-diagram` (`caru-ini/stack-diagram`, `skills/stack-diagram`) as a global
user tool across `~/.agents/skills/` and agent-specific directories when
adopting `haeryong v0.1.1`. Planning-time GitHub API inspection on 2026-11-29
observed upstream `main` at commit `1b375941783ff0b1503b91afa079cdf59a966523`;
`TASK-013-02` re-verifies upstream facts against a recorded commit SHA.

Authority precedence across Haeryong's four `v0.1.1` intake surfaces:

1. **Canonical machine-readable surface:** `compatibility.json`
   (`companion_skills` array in both macOS ARM64 archives, covered by
   `SHA256SUMS`, schema owned by `docs/contracts/package.md`).
2. **Derived skill frontmatter:** `skills/use-haeryong/SKILL.md`
   (`metadata.companion_skills: "stack-diagram"`, mechanically cross-checked
   against `compatibility.json` by `TASK-013-02`'s unit test and inspected by
   Aquarium's upstream skill inventory).
3. **Derived release notes:** `CHANGELOG.md` (`## v0.1.1 - Unreleased`).
4. **Derived operator and contract docs:** `packaging/INSTALL.md`, `README.md`,
   `docs/contracts/ai-adapter.md`, `docs/user/operator-guide.md` and
   `docs/operations/known-limitations.md`.

These minor implementation details are deliberately left to the owning Task,
with the choice recorded when made:

| Decision | Owner |
| --- | --- |
| Exact `SKILL.md` wording and concise table edits for `plan`/`result_report` diagram triggers | Task01 |
| Exact pure helper name and `tests/unit/` test module path for `packaging/build_macos.py` manifest validation | Task02 |
| Exact opt-in CLI flag name on `internal/adapters/http/auth/browser/check_reader.py` for `T-013-03-02` | Task03 |

Not established at registration:

- The exact upstream commit/tag pin Aquarium's `references/tool-catalog.md` will
  select for `caru-ini/stack-diagram` when adopting `haeryong v0.1.1`
  (intentionally left to Aquarium rather than frozen in `compatibility.json`).
- Whether Aquarium's global inspector models `stack-diagram` as a standalone
  global component or as a direct prerequisite paired with `haeryong` (both read
  the same `companion_skills` contract in `compatibility.json`).
- Runtime behavior of nested relative `<iframe>` diagram embedding inside
  Haeryong's isolated renderer origin (verified by `TASK-013-03`).

## Verification and downstream handoff

Map every original assertion to actual behavior, focused checks and canonical
documents. Required common checks use the current [common test contract](../../TESTING.md).
No `use-haeryong` v1.3.0 version or `companion_skills` manifest field is
advertised as delivered before its implementing Task completes.

`EPIC-013` executes after completed `EPIC-010` and before
[EPIC-014](../epics/EPIC-014.md) and [EPIC-012](../epics/EPIC-012.md)
(`EPIC-010 -> EPIC-013 -> EPIC-014 -> EPIC-012 -> EPIC-015`). Release
tagging/publication of `v0.1.1` and Aquarium's `tool-catalog.md` /
`dev-setup-global` enrollment remain downstream of `EPIC-013` closeout.

## Closeout lifecycle

Keep this dossier current during member delivery. At final Epic closeout,
promote durable integration and handoff information to its canonical owners and
replace this Epic's Detailed SOT link with Canonical Outcomes. Inventory all
canonical consumer references before deletion. Retain the dossier while another
consumer remains non-terminal or still references it; last-consumer deletion and
TODO-index removal require the approved closeout deletion envelope and actual
Master overall acceptance. This registration does not retire the dossier.
