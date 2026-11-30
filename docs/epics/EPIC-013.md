---
id: "EPIC-013"
type: "epic"
title: "Companion stack-diagram authoring guidance and release metadata"
status: "done"
depends_on: ["EPIC-010"]
completion_requires: ["TASK-013-01","TASK-013-02","TASK-013-03"]
---

# EPIC-013: Companion stack-diagram authoring guidance and release metadata

## Goal

Enable external authoring agents using Haeryong's owned `use-haeryong` skill to
produce self-contained HTML architecture and system-topology diagrams via the
externally installed [`caru-ini/stack-diagram`](https://github.com/caru-ini/stack-diagram)
skill when authoring `plan` and `result_report` (and other architecture-heavy)
result directories, and publish machine-readable `companion_skills` release
metadata so Aquarium (`dev-setup-global`) and standalone operators reliably
discover and provision `stack-diagram` when adopting `haeryong v0.1.1`.

At initial registration this was an adopted implementation plan with all member assertions unexecuted, `use-haeryong` at `1.2.0`, and packaging manifest, configuration schema, and personal Review unchanged. AI remains off by default. Decision 5's no-global-edit and byte-identical bundling invariants remain unchanged.

**Completed delivery:** [TASK-013-01](../tasks/EPIC-013/TASK-013-01.md) (`8a0b5568abbab24bf438089c9c8cb701b54fb786`, refined in `496b649310cdd132abd5958b41bbdd100b38deb1` per owner direction to add interactive `$aquarium:dev-setup-global` / `npx skills add caru-ini/stack-diagram` install guidance and non-blocking inline SVG / locally pre-rendered Mermaid·PlantUML fallbacks) upgraded `skills/use-haeryong/SKILL.md` to `1.3.0` (`117f6ccf...`) and synchronized the six active version-bearing docs. [TASK-013-02](../tasks/EPIC-013/TASK-013-02.md) (`051f631dee7e12183afea2beb49cf78258bea58d`) added the pure `compatibility_manifest(...)` helper with strictly additive `companion_skills` in `packaging/build_macos.py`, unit tests in `tests/unit/test_packaging_manifest.py`, the canonical manifest schema in [docs/contracts/package.md](../contracts/package.md#release-compatibility-manifest), and synchronized `CHANGELOG.md`, `TESTING.md`, and operator/packaging docs ([Task01–02 evidence](../testing/companion-stack-diagram.md)). [TASK-013-03](../tasks/EPIC-013/TASK-013-03.md) (`fd6b67da5362973b757c1b0b9019cacf378ffa49`, followed by whole-Epic validation remediation `256e7aa386ac2075a03b1c45caececbcaf4018eb` and post-refinement verification `496b649310cdd132abd5958b41bbdd100b38deb1`) added the opt-in `--companion-diagram-only` mode in `internal/adapters/http/auth/browser/check_reader.py`, verified candidate `0.1.1-rc.1` macOS ARM64 packaging, synthetic and scoped non-LLM real `caru-ini/stack-diagram` (`1b375941783ff0b1503b91afa079cdf59a966523`) + fallback isolated Reader rendering, and the complete canonical `make test` gate ([assembled gate record](../testing/epic-013-companion-skill-gate.md)). Whole-Epic validation (`aquarium-validation-v2`) passed all integration seams and invariants; this closeout records actual Master overall acceptance and approved retirement of the sole-consumer execution dossier.

## Canonical Outcomes

This section promotes the retired sole-consumer execution dossier's durable integration map, cross-task safety boundaries, and external Aquarium handoff precedence. Canonical requirements and original Task assertions below remain authoritative; dossier retirement creates no second acceptance engine.

| Owner and original assertions | Commit(s) | Durable contract and evidence |
| --- | --- | --- |
| [TASK-013-01](../tasks/EPIC-013/TASK-013-01.md), `T-013-01-01` through `T-013-01-05` | `8a0b5568abbab24bf438089c9c8cb701b54fb786`, `496b649310cdd132abd5958b41bbdd100b38deb1` | `skills/use-haeryong/SKILL.md` v1.3.0 (`117f6ccf...`, `metadata.companion_skills: "stack-diagram"`, interactive `$aquarium:dev-setup-global` / `npx skills add` install guidance, non-blocking inline SVG / locally pre-rendered Mermaid·PlantUML fallbacks, relative self-contained `diagrams/*.html` placement, honesty labels `proposed`/`observed`/`qualified inference`/`conceptual illustration`); `GSKILL01` & `T011SK01` parity; 6 v1.3.0 docs synced; [Task01–02 evidence](../testing/companion-stack-diagram.md) |
| [TASK-013-02](../tasks/EPIC-013/TASK-013-02.md), `T-013-02-01` through `T-013-02-04` | `051f631dee7e12183afea2beb49cf78258bea58d` | Upstream `caru-ini/stack-diagram` `1b375941783ff0b1503b91afa079cdf59a966523` verification; `packaging/build_macos.py` (`COMPANION_SKILLS`, pure `compatibility_manifest(...)`); `tests/unit/test_packaging_manifest.py` in `make test-unit`; [package contract](../contracts/package.md#release-compatibility-manifest); `CHANGELOG.md` (`v0.1.1 - Unreleased`) and intake docs; [Task01–02 evidence](../testing/companion-stack-diagram.md) |
| [TASK-013-03](../tasks/EPIC-013/TASK-013-03.md), `T-013-03-01` through `T-013-03-05` | `fd6b67da5362973b757c1b0b9019cacf378ffa49`, `256e7aa386ac2075a03b1c45caececbcaf4018eb`, `496b649310cdd132abd5958b41bbdd100b38deb1` | Candidate `0.1.1-rc.1` macOS ARM64 packaging (`candidate:22793f63...`, `0` bundled `stack-diagram` files); opt-in `check_reader.py --companion-diagram-only` (outside Node-free `make test`); synthetic, real `stack-diagram`, and non-LLM fallback isolated Chrome Reader observations; full canonical `make test` (`exit 0`, AI off) and post-refinement `test-prepare`/`test-unit`/`test-int`/`T011SK01`; [assembled gate record](../testing/epic-013-companion-skill-gate.md) |

**Preserved cross-task invariants:** Haeryong neither installs nor executes `stack-diagram`, never modifies `~/.agents/skills/` or `~/.claude/skills/` (Decision 5), adds zero Go/Node.js/Python/Playwright runtime dependencies to Haeryong binaries or canonical test gates, keeps `haeryong version --json` flat (`map[string]string`), keeps schema rev 29 and Companion frozen, preserves historical `1.0.0` continuation without repeating Execute, and keeps AI off by default (`ai.enabled: false`). Per [viewer-protocol.md](../contracts/viewer-protocol.md#one-normal-web-content-profile), self-contained diagram HTML is an authoring reliability choice rather than a Reader network ban.

**External Aquarium `v0.1.1` intake authority precedence:** (1) Canonical machine-readable `compatibility.json` (`companion_skills` under `haeryong-macos-distribution/v1`, schema owned by [package contract](../contracts/package.md#release-compatibility-manifest)); (2) derived `skills/use-haeryong/SKILL.md` frontmatter (`metadata.companion_skills: "stack-diagram"`, mechanically cross-checked by `tests/unit/test_packaging_manifest.py`); (3) derived `CHANGELOG.md` (`## v0.1.1 - Unreleased`); (4) derived operator/contract docs (`packaging/INSTALL.md`, `README.md`, `docs/contracts/ai-adapter.md`, `docs/user/operator-guide.md`, `docs/operations/known-limitations.md`). Registering `haeryong v0.1.1` and selecting Aquarium's `caru-ini/stack-diagram` commit pin in Aquarium's `references/tool-catalog.md` and `dev-setup-global` remain external Aquarium work downstream of `v0.1.1` release.

## Entry gate and execution order

Complete and review [EPIC-010](EPIC-010.md), including its applicable exit gate,
before implementation. Its [Canonical Outcomes](EPIC-010.md#canonical-outcomes)
are the preparation basis, and all original evidence and qualification limits
remain with their records. Recheck the actual predecessor and source at
execution entry. Apply the [execution protocol](../execution-protocol.md),
[Decision 5](../decisions.md#owner-amendment-2026-11-26-release-first-planreport-viewer-baseline-and-default-ai-off)
and the [2026-11-29 owner amendment](../decisions.md#owner-amendment-2026-11-29-companion-stack-diagram-authoring-guidance-and-release-metadata).

This Epic runs after `EPIC-010` and before `EPIC-014` and the Dolgorae-dependent
[EPIC-012](EPIC-012.md) (`EPIC-010 -> EPIC-013 -> EPIC-014 -> EPIC-012 -> EPIC-015`,
where `EPIC-014` depends on `EPIC-013` and `EPIC-012` depends on `EPIC-014`) so
`v0.1.1` can ship `use-haeryong` v1.3.0 and `companion_skills` metadata without
waiting on Gul cockpit or Dolgorae driver verification.

## Ordered tasks

| Order | Task | Outcome area | Dependency |
| --- | --- | --- | --- |
| 1 | [TASK-013-01](../tasks/EPIC-013/TASK-013-01.md) | Extend `use-haeryong` skill to v1.3.0 with `stack-diagram` authoring guidance and sync v1.3.0 docs | EPIC-010 |
| 2 | [TASK-013-02](../tasks/EPIC-013/TASK-013-02.md) | Add `companion_skills` metadata to release packaging, package contract, unit tests and intake docs | TASK-013-01 |
| 3 | [TASK-013-03](../tasks/EPIC-013/TASK-013-03.md) | Verify companion-skill packaging, isolated Reader rendering and close the Epic gate | TASK-013-02 |

Task count follows coherent outcomes. The Tasks own their implementation and
observable assertions; this Epic owns the assembled authoring/packaging boundary
and exit gate.

## Companion-skill and release metadata contract to implement

### Separation of concerns

| Layer | Owner | Responsibility |
| --- | --- | --- |
| Global skill installation | Aquarium (`dev-setup-global`, external repository) or standalone author | Installs and updates `stack-diagram` (`caru-ini/stack-diagram`, `skills/stack-diagram`) in `~/.agents/skills/` and agent-specific skill directories (such as `~/.claude/skills/`) alongside `use-haeryong`. |
| Diagram generation and artifact authoring | External authoring LLM host (Claude Code, Codex, Antigravity, etc.) | Reads `use-haeryong` v1.3.0, invokes the installed `stack-diagram` skill using the authoring host's own runtime (Python, network icon sources, Playwright/Chromium or Node/`npx` as needed), places the self-contained diagram HTML (and optional PNGs) inside the result directory, and saves/publishes through the Haeryong CLI. |
| Storage, packaging and isolated rendering | Haeryong (`haeryong` CLI, daemon, Reader and release archives) | Bundles `skills/use-haeryong/SKILL.md` v1.3.0 and declares `companion_skills` in `compatibility.json`; stores and serves complete multi-page HTML/CSS/JS result directories in isolated Reader origins; never installs or invokes `stack-diagram`, never touches `~/.agents/skills/` or `~/.claude/skills/` and adds no Node.js/Python/Playwright runtime dependency. |

### Upstream planning-time observation

At planning time (2026-11-29), read-only GitHub API inspection of
`caru-ini/stack-diagram` `main` at commit
`1b375941783ff0b1503b91afa079cdf59a966523` (`2026-11-24T05:22:26Z`) observed
MIT-licensed `skills/stack-diagram/` (`SKILL.md`, bundled SIL OFL 1.1 fonts,
`assets/template.html`, stdlib Python 3.9+ scripts `fetch_icons.py` and
`build.py`, optional Playwright/Chromium `render_png.py`, and README install
guidance `npx skills add caru-ini/stack-diagram`). `TASK-013-02` rechecks these
upstream facts against a recorded commit SHA before finalizing normative
packaging/install metadata.

### Owned skill guidance (`skills/use-haeryong/SKILL.md` v1.3.0)

- Upgrade `metadata.version` from `"1.2.0"` to `"1.3.0"` and add string-valued
  `metadata.companion_skills: "stack-diagram"` (comma-separated trimmed skill
  names if multiple companions are ever listed), staying compatible with
  `skills/owned.go` and standard Agent Skills frontmatter parsers.
- Guide authoring agents to use the installed `stack-diagram` skill
  (`caru-ini/stack-diagram`) when authoring `plan` and `result_report` (and
  optionally `explanation` or `investigation`) documents where architecture,
  component boundaries, service topologies or data/control flows clarify the
  material; skip it when a document has no meaningful structural topology.
- Place generated self-contained diagram HTML files (inlining fonts and logos
  for rendering reliability without external CDN dependence, consistent with
  [viewer-protocol.md](../contracts/viewer-protocol.md#one-normal-web-content-profile))
  as ordinary relative pages or assets inside the result directory (for example
  `diagrams/<name>.html`, linked or embedded via a relative `<iframe>` from the
  main page, optionally alongside rendered PNGs), excluding temporary icon-fetch
  caches and scratch directories from the submitted tree.
- Preserve Haeryong's source-grounded honesty taxonomy (`directly supported
  observation`, `qualified inference` and `conceptual illustration` in
  `skills/use-haeryong/SKILL.md`), refining diagram labels locally with
  `proposed` (in a `plan`), `observed` (directly supported by inspected
  files/runs in a `result_report`), `qualified inference` or `conceptual
  illustration`, without fabricating unverified runtime dependencies.
- Preserve graceful fallback: never auto-install skills or mutate
  `~/.agents/skills/` or host skill directories from artifact authority. When
  `stack-diagram` or its authoring-host runtime prerequisites are unavailable
  (including offline hosts or network-disabled `managed-generation` sandboxes),
  fall back cleanly to ordinary HTML, inline SVG or structured prose and
  disclose the limitation without blocking delivery.
- Preserve historical admitted-job continuation: upgrading the embedded skill to
  `1.3.0` keeps previously admitted `1.0.0` jobs bound to their original skill
  bytes/version/SHA without repeating Execute.

### Release manifest and Aquarium intake contract (`compatibility.json`)

- `compatibility.json` retains `"schema": "haeryong-macos-distribution/v1"`.
  Adding top-level `companion_skills` is a **strictly additive** change:
  existing consumers ignoring unknown keys stay compatible, and an absent
  `companion_skills` key means no companion skills are declared.
- [docs/contracts/package.md](../contracts/package.md) (`## Release compatibility
  manifest`, added by `TASK-013-02` and cross-linked from
  [docs/contracts/ai-adapter.md](../contracts/ai-adapter.md)) owns the canonical
  schema of `compatibility.json` (`bundled_skill` and `companion_skills`).
- `compatibility.json` is the **machine-readable canonical surface** for
  `companion_skills`; `skills/use-haeryong/SKILL.md` frontmatter, `CHANGELOG.md`
  and operator/package docs are derived surfaces verified for consistency.
- Upstream commit/version pinning of `stack-diagram` belongs to Aquarium's
  `tool-catalog.md`, so `compatibility.json` intentionally omits a mutable pin
  field rather than shipping a stale pin inside immutable release archives.

| Field | Type | Required | Allowed value / meaning |
| --- | --- | --- | --- |
| `name` | string | Yes | Canonical Agent Skill identifier (`"stack-diagram"`), matching `SKILL.md` `metadata.companion_skills`. |
| `repository` | string (HTTPS URL) | Yes | Official upstream repository (`"https://github.com/caru-ini/stack-diagram"`). |
| `skill_path` | relative POSIX path | Yes | Subtree path containing `SKILL.md` inside the upstream repository (`"skills/stack-diagram"`). |
| `scope` | string enum | Yes | `"authoring_host"` (executed only by external authoring hosts, never by Haeryong). |
| `used_by` | string | Yes | Owning Haeryong skill that references this companion (`"use-haeryong"`). |
| `optional` | boolean | Yes | `true` (absence triggers graceful fallback rather than blocking authoring or Haeryong startup). |
| `purposes` | string[] | Yes | Primary `document_purpose` values where the companion is recommended (`["plan", "result_report"]`). |
| `optional_purposes` | string[] | No | Additional `document_purpose` values where the companion may be used (`["explanation", "investigation"]`). |
| `bundled` | boolean | Yes | `false` (files are not bundled inside Haeryong release archives). |
| `installed_by_haeryong` | boolean | Yes | `false` (Haeryong packaging, CLI and daemon never install it or mutate `~/.agents/skills/`). |

```json
{
  "companion_skills": [
    {
      "name": "stack-diagram",
      "repository": "https://github.com/caru-ini/stack-diagram",
      "skill_path": "skills/stack-diagram",
      "scope": "authoring_host",
      "used_by": "use-haeryong",
      "optional": true,
      "purposes": ["plan", "result_report"],
      "optional_purposes": ["explanation", "investigation"],
      "bundled": false,
      "installed_by_haeryong": false
    }
  ]
}
```

- Keep `haeryong version --json` backward-compatible as a flat
  `map[string]string` (`skill` = `"1.3.0"`, updated `skill_sha256`).

### Reuse of accepted mechanisms

Reuse the existing embedded skill packaging (`skills/owned.go`), `haeryong
version --json`, local authoring CLI (`authoring open`/`submit`/`release`,
`drafts replace`, `import --metadata`), isolated Reader origin serving, and
reproducible macOS ARM64 archive packaging (`packaging/build_macos.py`). Add no
runtime installer, skill-directory mutator, Node.js dependency or new daemon
endpoint.

## Canonical interfaces and documentation handoff

`TASK-013-01` updates [the owned skill](../../skills/use-haeryong/SKILL.md),
[AI adapter contract](../contracts/ai-adapter.md),
[use-haeryong examples](../examples/use-haeryong-skill.md),
[package instructions](../../packaging/INSTALL.md), [README](../../README.md),
[operator guide](../user/operator-guide.md),
[known limitations](../operations/known-limitations.md) and
[MANIFEST](../MANIFEST.md) for the `1.2.0 -> 1.3.0` version and guidance update
so no canonical document remains stale at `1.2.0` after `TASK-013-01`.
`TASK-013-02` updates [macOS packaging](../../packaging/build_macos.py), adds
`## Release compatibility manifest` to [package contract](../contracts/package.md),
updates [CHANGELOG](../../CHANGELOG.md) and adds the `companion_skills`
descriptions across `INSTALL.md`, `README.md`, `ai-adapter.md`,
`operator-guide.md`, `known-limitations.md` and `MANIFEST.md`. At initial registration neither `use-haeryong` v1.3.0 nor `companion_skills` was current; after `TASK-013-01` (`8a0b5568abbab24bf438089c9c8cb701b54fb786`), `TASK-013-02` (`051f631dee7e12183afea2beb49cf78258bea58d`), `TASK-013-03` (`fd6b67da5362973b757c1b0b9019cacf378ffa49`), whole-Epic validation (`256e7aa386ac2075a03b1c45caececbcaf4018eb`), and owner-directed `SKILL.md` refinement (`496b649310cdd132abd5958b41bbdd100b38deb1`), all three members, candidate packaging, isolated Reader rendering, canonical `make test`, and Master overall acceptance close `EPIC-013`. Preserve the unchanged Revision 4 source and original acceptance text.

## Exit gate

All three members and their original assertions must be done and independently
reviewed. The canonical common test contract (`make test`, including the new
`packaging/build_macos.py` manifest unit test), documentation integrity
(`validate_docs.py` and `test_validate_docs.py`) and a reproducible macOS ARM64
candidate packaging check must pass with exact evidence applicability.

Reader verification must exercise an opt-in flag on
`internal/adapters/http/auth/browser/check_reader.py` (run separately outside
Node/Playwright-free `make test` and recorded in Task03 evidence) on a
realistic, explicitly labelled synthetic multi-page `plan`/`result_report`
directory containing a self-contained `diagrams/*.html` page linked and
embedded via relative `<iframe>`, verifying zero external (non-loopback)
network requests when external egress is blocked, iframe DOM load, existing
G-VIEW host-DOM/token isolation, and unchanged `~/.agents/skills/` and
`~/.claude/skills/` digests under a throwaway `HOME`. Actual authoring-host
`stack-diagram` invocation and unavailable-fallback checks run under Master's
separate scoped authorization (or, if Master explicitly declines external
network/host execution, remain recorded as `not_run` with the declination and
residual unestablished authoring-host limit preserved in the Epic gate, never
reported as `pass`).

Prepare the assembled original-goal assessment and product review, then obtain
actual Master overall acceptance before normal closeout. Planning registration
passes no product gate and starts no member.

## Acceptance contribution and handoff

Member frontmatter maps existing requirement and acceptance contributions
(`R11`, `R18`, `R39`, `R40`; `C01`, `C03`, `M10`). The `use-haeryong` v1.3.0
guidance, `companion_skills` release manifest and isolated Reader rendering
checks are the explicit original assertions of this Epic and its Tasks.
Contribution does not reopen accepted predecessor gates. Use
[knowledge quality](../testing/knowledge-quality.md) and the
[Epic gate template](../templates/epic-gate.md) for actual evidence.

Registering `haeryong` and `caru-ini/stack-diagram` in Aquarium's
`tool-catalog.md` and `dev-setup-global` belongs to the external Aquarium
repository and is handoff work after `v0.1.1` release, not an in-repo mutation
of this Epic.
