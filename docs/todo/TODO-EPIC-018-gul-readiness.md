# TODO-EPIC-018: Gul-Native UI and Single-Gateway Backend Readiness Execution Dossier

**Sole consumer:** [EPIC-018](../epics/EPIC-018.md) (temporary execution integration map; retire after `EPIC-018` Master overall acceptance and promotion to Canonical Outcomes).
**Planning authority:** [2026-12-17 Owner Amendment](../decisions.md#owner-amendment-2026-12-17-gul-single-ui-ownership-single-external-gateway-and-narrowed-epic-018-readiness) (narrowing the prior `2026-12-16` registration after `EPIC-017` closeout `ff385c134b8043204b7fc3328c55bf789717b000`).

## Provenance and Archived Reference Bounds

- **Original `aquarium` Sorage Handoffs (informational feedback only; preserve full IDs for post-`EPIC-018` closing summaries drafted strictly in conversation or `/Volumes/RootKernel/tmp/...` scratch, never in repo, Vault, or `.sorage/`):**
  - `8a60d75d-3a38-4074-a500-b46218ff222a` — `[UX/UI Feedback] Unpublished Draft Viewing Flow Needs Reader-Like Experience with Direct Publish/Reject Controls`
  - `a5972e6a-ea1b-418b-a62d-854be47c626b` — Tailscale single-port / remote-reading feedback
  - `93a6f78e-2139-41ad-8433-52966294109d` — Error diagnostics & host observability feedback
- **Cross-project `haeryong -> gul` Sorage Handoff (informational notification):**
  - `652e225f-5435-4638-a50d-e89d403bdc34` (`revision: 2`, `requestId: 7a150b29-c1eb-4296-9a78-0dde206fa972`) — transfers all UI redesign ownership (Home, Unified Library, Published Reader, Draft Reader, Settings, future `EPIC-012` Wiki Manager) and single-external-gateway proxy duties to Gul, including `POST /api/v1/drafts/{id}/reject`, promoted remote Draft Preview/Publish/Reject, and `Aquarium-Origin` single-header + `!op.Remote` enforcement.
- **Archived local stash `stash@{0}` (`wip/draft-ux-reference-for-epic-018`, base `f9a39aa`, pre-`EPIC-017`):**
  - Preserve untouched until `TASK-018-01` completes.
  - **Strict 6-target backend/contract reuse limit:** reuse selectively ONLY `internal/domain/draft_view.go`, `internal/application/import/draft_preparation.go`, `draft_view_unit_test.go`, `tests/contracts/schema.json` (`$defs.draft_view`), `tests/contracts/response-sensitivity.json` (`allow_fields` plus audit of other `DraftView`-embedding responses), and `tests/contracts/test_authoring_contracts.py`.
  - **Never apply wholesale:** exclude `frontend/*`, `internal/webassets/*`, `internal/adapters/http/auth/handler.go` (`/drafts/` SPA route), and `skills/use-haeryong/SKILL.md` from `stash@{0}`, and recompute all SHA-256 contract pins from `HEAD` (`ff385c1`).

## Cross-Task Technical Checklist

| Seam | Owning Task | Key Invariant |
| --- | --- | --- |
| `DraftView` projection & `default_page` helper | [TASK-018-01](../tasks/EPIC-018/TASK-018-01.md) | Optional `title` and `default_page` from `Draft.Metadata`; `ETag` computed **before** projection (zero SQLite migration, rev `31`, byte-identical `If-Match`/`draft-files` cursors); shared ordinary-HTML non-symlink helper enforces `valid author default_page` (replace) > root `index.html` > first alphabetical HTML > omitted across create/replace/generate; pure `EPIC-016` tests. |
| Remote Draft API & cockpit enforcement | [TASK-018-01](../tasks/EPIC-018/TASK-018-01.md) | New `POST /api/v1/drafts/{id}/reject` (`remote: true`, `owner or current draft.write scope + draft If-Match`, closed `{}`, `200 OK` `DraftView`); `PATCH /api/v1/drafts/{id}` stays `remote: false`; all 6 remote-draft denial sites removed (`cockpit.go:176,209-230`, `v1/drafts.go:98-101`, `render/drafts.go:54-56,131-133`, `render/service.go:385-387,655-657`); strict single-value `Aquarium-Origin` (`400 INVALID_REQUEST` on repeat/malformed); generic `!op.Remote` `403 FORBIDDEN` on `Aquarium-Origin: remote` (including `POST /api/v1/contexts`, `PATCH /drafts/{id}`, `uploads*`, `imports`, `configuration*`, `sessions*`, `providers`, `admin_config`, `render-principal-end`); updated `test_cockpit.py:282-288,340-353`, `test_cockpit_contract.py:252`, `authentication.md:298`, `cockpit-operation-contract.md`, and opt-in `check_cockpit_renderer.py`. |
| Owned skill `v1.4.1`, gates & Gul producer record | [TASK-018-02](../tasks/EPIC-018/TASK-018-02.md) | Neutralized `skills/use-haeryong/SKILL.md` (`63`, `109-110`) at `1.4.1`, all current tests (`cmd/haeryong/owned_skill_test.go:20`, `test_packaging_manifest.py`, `owned_guidance_test.go:102`) and current docs synced (zero historical `EPIC-014` or interface-set `1.4.0` edits; zero `~/.agents/skills/` mutation); `git diff --exit-code ff385c1 -- frontend internal/webassets desktop`; `frontend/check_build.py`; offline `cd desktop && go test ./readerfacade/...` (`M14` facade contribution only); 4-stage `make test`; `validate_docs.py`; `docs/testing/epic-018-gul-readiness-gate.md` with reproducible Gul Producer Contract Delivery Record. |

## Preserved Constraints

- Independent offline Haeryong execution (Master waived waiting on Gul shared-spec commits during Gul `INIT-06`).
- Zero SQLite schema migration (rev `31`); `ai.enabled: false` default (`features.drafts: true` independent); frozen `desktop/` Companion; `EPIC-016` six-component test bans; unchanged `frontend/src/client/host-contract.d.ts` ABI; zero `~/.agents/skills/` mutations; zero `gul` repository edits.
- Existing `EPIC-017` Tailscale switch and interim Haeryong web UI stay preserved until `EPIC-015` (`TASK-015-02`) retires them.
