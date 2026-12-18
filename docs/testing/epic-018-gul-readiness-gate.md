# EPIC-018 Gul-native UI and single-gateway backend readiness exit gate

**Epic:** [EPIC-018](../epics/EPIC-018.md)
**Final gate task:** [TASK-018-02](../tasks/EPIC-018/TASK-018-02.md)
**Decision:** `pass` *(accepted by Master on 2026-12-18 for bounded offline Haeryong producer verification with explicit limits in Section 4.2)*
**Reviewed revision/environment:** `TASK-018-01` committed at `7bcd9ffecfe6b1cd2b48d6a005754d0013d32051` + `TASK-018-02` committed at `d3c191daec41f12f58371b539be356393782bd80` + Whole-Epic Validation remediation committed at `330c696c633edf13491a909db5b36a194826b4d3` (embedded `skills/use-haeryong/SKILL.md` `v1.4.1`, `23951` bytes, `sha256:25370d6479f92503354f162246f2ca8338bc5103358bbfed0ba8c61e6ea0ab22`). Host: native macOS `27.0.1` (Build `26A434`, `darwin/arm64`), `go1.27.5 darwin/arm64`, `Python 3.14.6` (`.venv`, `pytest 9.1.1`), Google Chrome `159.0.8154.107` via `playwright-cli`. `ai.enabled: false`; zero live AI provider calls; zero `frontend/`, `internal/webassets/`, or `desktop/` changes since `EPIC-017` closeout (`ff385c1`); zero `~/.agents/skills/`, `~/.local/bin`, Sorage, or sibling `gul` repository mutations.
**Independent reviewer:** `TASK-018-01` (`7bcd9ff`), `TASK-018-02` (`d3c191d`), and Whole-Epic Validation (`597c166..330c696`, ordinal-2 `herdr-review` `codex / gpt-6.3-astra / high` **`APPROVE`**, 0 remaining findings; `EE.EPIC-018.continuous` **`pass`**); Master granted overall `EPIC-018` acceptance on 2026-12-18.

## 1. Required tasks

Exact `completion_requires` members copied from [EPIC-018](../epics/EPIC-018.md):

| Order | Task | Delivered scope | Evidence link | Required checks pass | Review decision |
| --- | --- | --- | --- | --- | --- |
| 1 | [TASK-018-01](../tasks/EPIC-018/TASK-018-01.md) | `DraftView` optional `title` & `default_page` projection with pre-projection `ETag` byte-identity (SQLite rev `31` unchanged), shared deterministic `default_page` validation/precedence across replace/create/generate, dedicated remote-eligible `POST /api/v1/drafts/{id}/reject` (`owner or current draft.write scope + draft If-Match`; `PATCH /api/v1/drafts/{id}` stays `remote: false`), strict single-value `Aquarium-Origin` (`400`) & generic `!op.Remote` (`403`) cockpit enforcement, synced normative docs/ADRs & machine contracts, and extended opt-in `check_cockpit_renderer.py` (`7bcd9ffecfe6b1cd2b48d6a005754d0013d32051`) | [Cockpit operation contract](cockpit-operation-contract.md) and this record | pass | Committed (`done`) |
| 2 | [TASK-018-02](../tasks/EPIC-018/TASK-018-02.md) | Neutralized `skills/use-haeryong/SKILL.md` (`1.4.1`, lines `63` & `109-110`, canonical IDs + configured UI surface + remote `preview`/`publish`/`reject` vs. Mac-local `replace`/`import`), synchronized current tests/docs/`CHANGELOG.md` (`Unreleased` only), unchanged `frontend/`/`internal/webassets/`/`desktop/` guard, offline `desktop/readerfacade` race test, canonical 4-stage `make test`, final-binary opt-in Chrome 159 `check_cockpit_renderer.py`, Gul Producer Contract Delivery Record, and conversation-only post-`EPIC-018` Sorage Handoff drafts (`d3c191daec41f12f58371b539be356393782bd80`) | This record | pass (bounded offline producer & fixture scope; explicit limits in Section 4) | Committed (`done`) |

## 2. Gul Producer Contract Delivery Record

Under the [2026-12-17 owner amendment](../decisions.md#owner-amendment-2026-12-17-gul-single-ui-ownership-single-external-gateway-and-narrowed-epic-018-readiness), Haeryong executed `EPIC-018` independently offline and publishes the following exact producer contract pins for Gul:

- **Committed backend & contract SHA (`TASK-018-01`):** `7bcd9ffecfe6b1cd2b48d6a005754d0013d32051`
- **Committed skill neutralization & gate SHA (`TASK-018-02`):** `d3c191daec41f12f58371b539be356393782bd80`
- **Committed Whole-Epic Validation remediation SHA (`WEV-01`/`WEV-02`):** `330c696c633edf13491a909db5b36a194826b4d3` (post-remediation verification on `330c696`: `make test-prepare` exit `0`, `make test-unit` `1,148` Go + `216` Py exit `0`, `make test-int` `418` Go + `150` Py exit `0`, `tests/e2e/test_cockpit.py` `4/4` pass, `validate_docs.py` exit `0`, zero diff vs `ff385c1` on `frontend/`/`internal/webassets/`/`desktop/`; full 36/36 E2E and Chrome 159 `binary_sha256: a5e75853...` executed on `d3c191d`, unaffected in renderer/contract/skill bytes by `WEV-01` read-transaction batching).
- **Unchanged `frontend/consumable` `1.0.0` & ABI:** `sha256:86132320b7c9c7fb275a7317124fe8276625ab8a1915fe12d928dd2d39dd2c0d` (inputs digest `f85f7660e8b5`; `frontend/src/client/host-contract.d.ts` byte-identical since `EPIC-017` closeout `ff385c1`).

| Artifact | Bytes | SHA-256 | Contract notes |
| --- | ---: | --- | --- |
| `tests/contracts/schema.json` | 288536 | `ad0b1d769f2dbaa7bf6cb4ef92101a61f438ae9aef4d634b5ab824c7f9328b91` | Includes `$defs.draft_view` optional `title` and `default_page` projection (`SQLite rev 31` unchanged; pre-projection `ETag` byte-identical) |
| `tests/contracts/operation-manifest.json` | 72595 | `55afde5ab36f3fce476fd06111689a3a90ee921bc9456aaf115bf0857c7bb6ff` | `203` operations (`193` `/api/v1` + `10` `/local/v1`): adds `post-drafts-id-reject` (`remote: true`), promotes remote draft render-sessions & `POST /api/v1/drafts/{id}/publish` (`remote: true`), keeps `PATCH /api/v1/drafts/{id}` and `POST /api/v1/contexts` Mac-local (`remote: false`) |
| `tests/contracts/response-sensitivity.json` | 34819 | `0925edb704cc6ae680b008ddf93ba22c900173c50bfd1976194215d173abe288` | Preserves `126` `read_projections` (`unlisted: deny`) and adds additive `action_projections` for `post-drafts-id-reject` (and `DraftView` `title`/`default_page` allowlist) |
| `skills/use-haeryong/SKILL.md` (`v1.4.1`) | 23951 | `25370d6479f92503354f162246f2ca8338bc5103358bbfed0ba8c61e6ea0ab22` | Surface-neutral UI handoff returning canonical IDs (`draft_id`, `document_id`, `version_id`, `document_purpose`) and separating remote-eligible `preview`/`publish`/`POST /api/v1/drafts/{id}/reject` from Mac-local-only `replace`/`import` |

## 3. Gate observables and execution evidence

All checks below ran on the updated `TASK-018-02` working tree (containing committed `TASK-018-01` `7bcd9ffecfe6b1cd2b48d6a005754d0013d32051` plus embedded `skills/use-haeryong/SKILL.md` `v1.4.1`) with `ai.enabled: false`, zero provider calls, and zero host/global mutations.

### 3.1 Canonical 4-stage `make test`, frontend ABI, frozen Companion, and docs integrity

| Check / Stage | Command | Exit | Observed pass counts | Skips | `WARNING: DATA RACE` | Elapsed *(informational)* | Notes |
| --- | --- | ---: | --- | ---: | ---: | ---: | --- |
| `prepare` (canonical `make test`) | `make test-prepare` (`tests/run_checks.py prepare`) | 0 | `gofmt`, 3-tier `EPIC-016` layer guards (`51` suites dry-run in `24.26s`, AST & dependency bans), `validate_docs.py` (`"issues": []`), `go mod verify`, `go vet ./...`, `./internal/domain` deps, 4 cross-OS builds (`darwin/arm64`, `darwin/amd64`, `linux/arm64`, `linux/amd64`) | 0 | — | ~35s | Zero warnings or drift |
| `unit` (canonical `make test`) | `make test-unit` (`tests/run_checks.py unit`) | 0 | **1,147** Go `-race` specs (`44` suites, `--procs=4`) + **216** Python unit tests (`pytest-unit.xml`) | 0 | 0 | `go-unit 1m57.21s` + `pytest-unit 33.10s` | Includes updated `test_packaging_manifest.py` (`1.4.1` & surface-neutrality checks) |
| `integration` (canonical `make test`) | `make test-int` (`tests/run_checks.py integration`) | 0 | **417** Go `-race` pure in-memory specs (`20` suites, `--procs=4`) + **150** Python contract/doc tests (`137` contracts [`contracts.json success=true`] + `13` doc-validator) | 0 | 0 | `go-integration 41.87s` + `pytest-integration 31.96s` | Includes updated `GSKILL01` (`cmd/haeryong/owned_skill_test.go`) & `T011SK01` (`owned_guidance_test.go`) |
| `e2e` (canonical `make test`, `-n 4`) | `make test-e2e` (`tests/run_checks.py e2e`) | 0 | **36/36** parallel `-n 4` black-box E2E passed (`sc20.json`: `small_file_reads n=129` [`p50 338.8ms`, `p95 813.5ms`], `metadata_reads n=129` [`p50 128.0ms`], `searches n=129` [`p50 1016.3ms`], `resumed_index_observation_seconds=474.74s`, `two_character_full_body_fallback_ms=9261.6ms`, `max_sampled_rss_bytes=108740608`) | 0 | 0 | `2,015.66s` (`33m 35s`; full `make test` `38m 1s`) | Includes updated `tests/e2e/test_cockpit.py` remote Draft preview/publish/reject & generic `!op.Remote` `403` assertions |
| Frontend/Companion zero-diff guard | `git diff --exit-code ff385c1 -- frontend internal/webassets desktop` | 0 | Zero byte diff since `EPIC-017` closeout (`ff385c1`) | 0 | — | <1s | Re-verified after gate docs and `MANIFEST.md` refresh |
| Frontend consumable & ABI parity | `.venv/bin/python -B frontend/check_build.py` | 0 | `verified consumable 1.0.0 sha256:86132320b7c9c7fb275a7317124fe8276625ab8a1915fe12d928dd2d39dd2c0d`; `verified 4 committed dist files; inputs digest f85f7660e8b5` | 0 | — | ~2s | `frontend/src/client/host-contract.d.ts` byte-identical |
| Offline frozen Companion facade | `cd desktop && go test -race -count=1 ./readerfacade/...` | 0 | `ok haeryong.local/haeryong/desktop/readerfacade` | 0 | 0 | `2.34s` | Confirms offline compatibility of frozen `desktop/readerfacade/draft_preview.go` (`M14` facade contribution only) |
| Final documentation integrity | `.venv/bin/python -B docs/testing/validate_docs.py` & `.venv/bin/python -B -m pytest docs/testing/test_validate_docs.py` | 0 | `"issues": []` (`297` manifest entries) + `13/13` doc-validator tests passed | 0 | — | `25.16s` | Run after authoring this gate doc, updating `EPIC-018.md`, and refreshing `docs/MANIFEST.md` |

### 3.2 Final-binary opt-in real-Chrome 159 cockpit renderer fixture (`check_cockpit_renderer.py`)

Executed outside canonical `make test` against the compiled final binary embedding `skills/use-haeryong/SKILL.md` `v1.4.1` using `--browser-cli /Users/draccoon/.nvm/versions/node/v26.7.0/bin/playwright-cli --scratch-root /Volumes/RootKernel/tmp/haeryong-epic018-t02 --receipt /Volumes/RootKernel/tmp/haeryong-epic018-t02/receipt.json` (`exit 0`, elapsed `1m 17s`; scratch directory `/Volumes/RootKernel/tmp/haeryong-epic018-t02` removed and confirmed absent afterward):

- **Final binary digest (`-tags haeryong_test_state`):** `sha256:a5e75853394caf47a0673a6af1e14becc1410bd8e6bf54797a58a17c0bbc6463`
- **Driver digest (`check_cockpit_renderer.py`):** `sha256:67f9b27e1e7d2a9c1c86b1ea49b8b1edc75d14c5d2bbab754447c9b87571d4d0`
- **Key verified observables:** `passed: true`, `provider_calls: 0`, opaque `"null"` origin, N1 nested iframe, ES module, Blob Worker, zero DOM/storage/API/cookie/native leak, forged message ignored, valid local `/r/` top-level navigation redirected to Reader (`local_parent_lifecycle.redirect_url`) and denied `403` after principal end (`ended_redirect: 403`), valid remote `/rd/` top-level navigation deflected with `403` (`remote_draft_rd_top_level_deflected: 403`; valid remote `/r/` top-level deflection is not separately probed and remains `unverified` in this receipt), `remote_enabled_false_independent: true`, `zero_renderer_mappings: true`, bogus-token `/r/` (`403`) and `/rd/` (`403`) probes plus `/__haeryong/loader.js` (`loader_cookie_and_auth_zero_authority: true`) confirming carried `Cookie` + `Authorization` grant zero authority, remote draft `/rd/` preview rendered (`true`), remote `PATCH /drafts/{id}` denied (`403`), remote `POST /drafts/{id}/publish` (`200`) with post-publish `/rd/` revocation (`403`), and remote `POST /drafts/{id}/reject` (`200`).

```json
{
  "scope": "Offline second-origin fixture shell for single-port opaque-sandbox renderer\ndelivery (TASK-017-02 / TASK-018-01). Uses a disposable Haeryong profile,\nloopback Chrome and a local HTTPS relay proxying /r/*, /rd/*, and\n/__haeryong/loader.js to Haeryong's single port. The shell and relay are test\nfixtures and carry no Gul implementation or deployment evidence.\n",
  "passed": true,
  "provider_calls": 0,
  "driver_sha256": "67f9b27e1e7d2a9c1c86b1ea49b8b1edc75d14c5d2bbab754447c9b87571d4d0",
  "binary_sha256": "a5e75853394caf47a0673a6af1e14becc1410bd8e6bf54797a58a17c0bbc6463",
  "local_multi_page": {
    "nested": true,
    "module": true,
    "worker": true,
    "opaqueOrigin": true,
    "isolation": {
      "originNotNull": false,
      "dom": false,
      "storage": false,
      "managementRead": false,
      "rendererAPI": false,
      "shellCookie": false,
      "native": false
    },
    "forgedMessageIgnored": true
  },
  "local_parent_lifecycle": {
    "redirect_url": "http://127.0.0.1:61665/cockpit/library/route/1125ee62-255e-417b-bc35-7d8df4b73abd/b458949d-4447-403c-b798-d8d0fe419d92?page=deep%2F%EB%91%98%EC%A7%B8+%2B%25.html&page_query=page_query%3Dauthored%2526value%26x%3Da%2Bb%26x%3D%252F&page_fragment=anchor%3D%25ED%2595%259C%2523",
    "csp_blocked": true,
    "separate_profile_survived": true,
    "ended_redirect": 403,
    "new_login_recovered": true
  },
  "restart_capability": {
    "prior_token_status": 403,
    "fresh_status": 200,
    "rendered": true
  },
  "live_invalidation": {
    "route_policy": 403,
    "registry_removal_and_reregistration": {
      "status": 403,
      "frameRemoved": true
    },
    "trash": 403,
    "purge": 403
  },
  "private_https_single_port": {
    "remote_enabled_false_independent": true,
    "zero_renderer_mappings": true,
    "unregistered_refused": true,
    "shell_cookie_only_denied": 403,
    "r_cookie_and_auth_denied": 403,
    "rd_cookie_and_auth_denied": 403,
    "loader_cookie_and_auth_zero_authority": true,
    "rendered": true,
    "remote_draft_rd_rendered": true,
    "remote_draft_rd_top_level_deflected": 403,
    "remote_draft_patch_denied": 403,
    "remote_draft_publish_status": 200,
    "remote_draft_post_publish_rd_revoked": 403,
    "remote_draft_reject_status": 200
  }
}
```

### 3.3 Per-assertion verification summary (`TASK-018-01` & `TASK-018-02`)

| Assertion | Observed state | Evidence |
| --- | --- | --- |
| `T-018-01-01`..`T-018-01-05` | `pass` (committed `done` in `7bcd9ff`, re-verified on assembled `TASK-018-02` candidate) | Full 4-stage `make test` (`1,147` Go unit + `216` Py unit + `417` Go int + `150` Py int + `36/36` E2E) & final-binary Chrome 159 `check_cockpit_renderer.py` |
| `T-018-02-01` | `pass` (candidate) | `skills/use-haeryong/SKILL.md` neutralized (lines `63`, `109-110`) at `1.4.1` (`23951` bytes, `sha256:25370d64...`), synced across `owned_skill_test.go`, `test_packaging_manifest.py`, `owned_guidance_test.go`, `README.md`, `docs/contracts/package.md`, `packaging/INSTALL.md`, `docs/contracts/ai-adapter.md`, `docs/examples/use-haeryong-skill.md`, `docs/operations/known-limitations.md`, `docs/user/operator-guide.md`, and `CHANGELOG.md` (`Unreleased` only); historical `EPIC-014` records, Aquarium interface set `1.4.0`, and `~/.agents/skills/` untouched |
| `T-018-02-02` | `pass` (candidate) | `git diff --exit-code ff385c1 -- frontend internal/webassets desktop` exit `0`, `frontend/check_build.py` exit `0` (`host-contract.d.ts` byte-identical), `cd desktop && go test -race -count=1 ./readerfacade/...` exit `0` (`2.34s`, `0` races) |
| `T-018-02-03` | `pass` (candidate) | Canonical 4-stage `make test` exit `0` (`0` skips, `0` data races), `validate_docs.py` exit `0` (`"issues": []`), `test_validate_docs.py` `13/13`, and final-binary opt-in `check_cockpit_renderer.py` receipt (`passed: true`, `provider_calls: 0`) |
| `T-018-02-04` | `pass` (candidate) | Reproducible Gul Producer Contract Delivery Record (Section 2) and explicit real-Gul (`TASK-015-05`), `M14` pinned Wails/OS/WebView matrix, and managed-host `~/.agents/skills/` version-sync qualification limits recorded here (Section 4) |
| `T-018-02-05` | `pass` (candidate, pre-acceptance) | Non-terminal `Canonical Outcomes` added to [EPIC-018](../epics/EPIC-018.md#canonical-outcomes) (keeping `status: "in_progress"`), `docs/MANIFEST.md` refreshed, and conversation-only post-`EPIC-018` Sorage Handoff drafts prepared with zero repo/Vault/`.sorage/` writes and zero sends |

## 4. Acceptance, quality coverage, and explicit qualification limits

### 4.1 Acceptance and quality coverage

- **`C01` / `C03` / `M08` / `M15` / `M16` / `M17` (bounded backend, contract, skill & offline compatibility contribution):** Verified via canonical 4-stage `make test` (`1,147` Go unit + `216` Py unit + `417` Go int + `150` Py int + `36/36` E2E), `frontend/check_build.py`, zero-diff `frontend/`/`internal/webassets/`/`desktop/` guard, and final-binary Chrome 159 `check_cockpit_renderer.py`.
- **`M14` (bounded offline Companion facade compatibility contribution only):** `cd desktop && go test -race -count=1 ./readerfacade/...` passed offline (`2.34s`, `0` races), confirming frozen `desktop/readerfacade/draft_preview.go` remains compatible with `DraftView` projection and remote-draft backend updates. The pinned Wails/OS/WebView matrix remains **`unverified`**.

### 4.2 Explicit qualification limits

1. **Real Gul binary observation belongs to [TASK-015-05](../tasks/EPIC-015/TASK-015-05.md):** `check_cockpit_renderer.py` uses an offline second-origin fixture shell and local HTTPS relay to prove Haeryong's own `/r/`, `/rd/`, and `/__haeryong/loader.js` boundary under `network.remote_enabled == false`. It carries no real Gul binary, proxy, or UI deployment observation.
2. **Frozen Companion Wails/OS/WebView matrix (`M14`) remains `unverified`:** Only offline Go unit tests for `desktop/readerfacade/...` executed; no live Wails WebView or packaged `Haeryong Companion.app` run was performed in `EPIC-018`.
3. **Managed-host `~/.agents/skills/` version-sync boundary:** Haeryong never mutates `~/.agents/skills/` or `~/.claude/skills/`. Managed hosts that already hold an earlier `~/.agents/skills/use-haeryong/SKILL.md` copy (such as `1.4.0`) require host-side sync to `1.4.1` (`sha256:25370d6479f92503354f162246f2ca8338bc5103358bbfed0ba8c61e6ea0ab22`) through Aquarium's `dev-setup-global` update bundle (or manual standalone verification/copy). Also recorded in [known-limitations.md](../operations/known-limitations.md).
4. **Preserved baselines and untouched boundaries:** SQLite schema revision `31` unchanged; `ai.enabled: false` default (`0` provider calls); `frontend/`, `internal/webassets/`, and `desktop/` untouched since `ff385c1`; existing `EPIC-017` Tailscale switch and interim trusted web UI preserved until [EPIC-015](../epics/EPIC-015.md) retires them; historical `EPIC-014` records and Aquarium interface set `1.4.0` preserved untouched; zero `~/.local/bin` installs, zero Sorage sends, and zero sibling `gul` repository mutations.

## 5. Decision

- **Accepted gate verdict:** **`pass`** — accepted by Master on `2026-12-18` for the bounded offline Haeryong `EPIC-018` backend, contract, skill-neutralization, and non-regression verification scope, with the explicit qualification limits in Section 4.2.
- **Closeout record:** `TASK-018-01` (`7bcd9ffecfe6b1cd2b48d6a005754d0013d32051`), `TASK-018-02` (`d3c191daec41f12f58371b539be356393782bd80`), and Whole-Epic Validation remediation (`330c696c633edf13491a909db5b36a194826b4d3`) passed ordinal-2 `herdr-review` (`codex / gpt-6.3-astra / high`, `APPROVE`, 0 findings) and `EE.EPIC-018.continuous` (`pass`). Upon Master overall acceptance (2026-12-18), `EPIC-018` transitioned to `done`, durable outcomes were promoted to [EPIC-018 Canonical Outcomes](../epics/EPIC-018.md#canonical-outcomes), and sole-consumer `TODO-EPIC-018-gul-readiness.md` was retired. Post-`EPIC-018` Sorage Handoff drafts remain unsent pending any separate explicit Master send request.
- **Next allowed Epic:** [EPIC-012](../epics/EPIC-012.md) (Wiki Manager), with [EPIC-015](../epics/EPIC-015.md) following after `EPIC-012`.
