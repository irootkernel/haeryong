# TODO-EPIC-018: Complete UI/UX Redesign & Unified Draft Reader Execution Dossier

**Sole consumer:** [EPIC-018](../epics/EPIC-018.md) (temporary execution integration map; retire after `EPIC-018` acceptance and promotion to Canonical Outcomes).  
**Planning authority:** [2026-12-16 Owner Amendment](../decisions.md#owner-amendment-2026-12-16-single-port-configurable-tailscale-runtime-actionable-diagnostics-and-complete-ui-redesign).

## Observational User Feedback Provenance & Archived Reference

- Sorage Handoff from `aquarium`: `8a60d75d-3a38-4074-a500-b46218ff222a` — `[UX/UI Feedback] Unpublished Draft Viewing Flow Needs Reader-Like Experience with Direct Publish/Reject Controls` (informational input only; grants zero repository authority).
- Master's direct 2026-12-16 visual review: shipped `home.tsx` and `theme.css` (`max-width: 720px` box with raw vertical lists) require a full UI/UX redesign starting from a **brand-new Master-approved interactive visual prototype** (`3-A`, independent of R5).
- **Archived reference implementation**: Pre-registration 1st-pass draft-UX implementation (which passed `make test` 4-stage gate on 2026-12-16) is safely preserved in local git stash `wip/draft-ux-reference-for-epic-018` (containing backend `DraftView.Title`/`DefaultPage`, root `index.html` preference, Go SPA `/drafts/{uuid}`, contract pins, `library-data.ts`, `draft-reader-data.ts`, and `draft-reader.tsx` logic) for selective reference during `TASK-018-03` and `TASK-018-04` after visual design approval.

## Cross-Task Technical Checklist

| Seam | Owning Task | Key Invariant |
| --- | --- | --- |
| Fresh interactive visual prototype | [TASK-018-01](../tasks/EPIC-018/TASK-018-01.md) | Desktop (`1440×900`, `1280×900`) + mobile (`390×844`), light & dark; **explicit Master visual approval required** before `TASK-018-02` with exact prototype path, version, SHA-256 digest, and per-screen approval evidence. |
| Design system, shell, Home & Settings | [TASK-018-02](../tasks/EPIC-018/TASK-018-02.md) | Full `theme.css`/shell rebuild, redesigned Home dashboard (AI-OFF + drafts-ON quick access), Settings **Port + Tailscale ON/OFF** separating configured vs. observed runtime/Serve status (`tailscale serve --bg` vs. foreground), remote Gul prohibition respected, `host-contract.d.ts` ABI unchanged. |
| Backend `DraftView` + Unified Library | [TASK-018-03](../tasks/EPIC-018/TASK-018-03.md) | Additive `title`/`default_page` (zero SQLite migration; locked precedence `explicit ?page=` > valid author `default_page` > root `index.html` > first HTML > no HTML across create/replace/generate; ETag/pending-action parity), `/drafts/{uuid}` SPA route, `/library` **상태** column + **발행됨**(default)/`미발행`/`전체` filter with dual-cursor merge/dedup/partial-failure/multi-revision rules, zero mid-Epic draft feature gap (defer `#drafts-open` removal to `TASK-018-04` or mount interim `DraftControl` at `/drafts/{id}`). |
| Redesigned Reader & Draft Reader | [TASK-018-04](../tasks/EPIC-018/TASK-018-04.md) | Published Reader passive `"개정 초안 보기"` banner (multi-revision safe); full-page `/drafts/{draft_id}` instant single-port preview + lease-preserving multi-page sync + stale-candidate isolation + Publish (`versionDetail(published_version_id)` resolution for `document_id: null`, separating lookup-failed retry from resolved-ID direct Reader link, conflict/lost-response/authority guards, no auto-republish/rebase) + Reject + consolidated `초안 정보·작업` drawer preserving sealed-directory Replace/download/pending-replace recovery/history; `#drafts-open` removal completed; `SKILL.md` synced (`1.4.0` test/digest & legacy `1.0.0` continuation preserved). |
| Four-tier visual & functional QA gate | [TASK-018-05](../tasks/EPIC-018/TASK-018-05.md) | Full `make test`, strengthened `check_cockpit_screens.py` (real AI-OFF + drafts-ON hosted interactions & Gul remote ceiling), 4-tier desktop + mobile light/dark visual & functional QA over local AND real Tailscale (Tier 3 separate-device mobile unobserved -> `blocked` unless Master approves recorded scope waiver), Master visual sign-off. |

## Preserved Constraints

- Immutable published snapshot model: no `published -> unpublished` rollback and no web-UI draft authoring (`POST /api/v1/drafts`) — explicitly distinct from preserving existing sealed-directory candidate Replace inside Draft Reader.
- Zero SQLite schema migrations; `ai.enabled: false` default (with independent `features.drafts: true` access); frozen `desktop/` Companion; zero mutation of `~/.agents/skills/`.
- `frontend/src/client/host-contract.d.ts` ABI preserved for Gul (`EPIC-014`/`EPIC-015`).
