# EPIC-014 cockpit exit gate

**Epic** [EPIC-014](../epics/EPIC-014.md)
**Decision** pending_epic_validation
**Reviewed revision and environment** Candidate C2 (post-review 8-item correction) on `4bab904f6b8634a73201867157b8a30308bc5b3f`. Host macOS `27.0.1` (`arm64`), Go `1.27.4` (`make test-prepare` pinned `go1.27.1`), Python `3.14.6` (`.venv`), Google Chrome `158.0.8127.107`, Node-free canonical `PATH`, read-only Gul reference rev `1.4.0` at commit `057ea9ca`, isolated private temporary profiles (`HAERYONG_TEST_STATE_DIR`).
**Independent reviewer** `TASK-014-05` C2 passed unanimous 4-agent independent review (TE, EE, Rev1, Rev2: 0 blockers). Assembled Epic integration validation (`squad-validation.yaml` v5) and Master's overall acceptance pending.

## Required tasks

| Task | Original assertions and evidence | Required checks and review |
| --- | --- | --- |
| [TASK-014-01](../tasks/EPIC-014/TASK-014-01.md) | T-014-01-01 through 05. Route parity, classes, AI `cost: "provider"` / `requires: "features.ai"`, static errors and envelope. [Contract record](cockpit-operation-contract.md) | Delivered & committed at `74918007261869b7d07c3f8d1a468ba096298783`. Re-checked by assembled contract/E2E suite. |
| [TASK-014-02](../tasks/EPIC-014/TASK-014-02.md) | T-014-02-01 through 08. Peer ceiling, socket and loopback parity, receipts, Describe, audit, passive reads, resync and migration. [Socket record](cockpit-socket-principal.md) | Delivered & committed at `ec4b23361134305d4b819a00d88fdd50f9db8b91`. Re-checked by assembled socket E2E and full persistence suites. |
| [TASK-014-03](../tasks/EPIC-014/TASK-014-03.md) | T-014-03-01 through 09. Local/private mapped rendering, cross-origin refusal, exact return, origin ledger, principal cleanup and existing client/registry guards. [Renderer record](cockpit-renderer.md) | Delivered & committed at `6d302d2fcede314998305dbbcfda9a28f430df4a`. Re-checked by live Chrome `check_cockpit_renderer.py` and socket E2E. |
| [TASK-014-04](../tasks/EPIC-014/TASK-014-04.md) | T-014-04-01 through 06. Existing adapters, reference host reads and personal writes, recovery and resync, AI-off parity, reproducibility and Node-free gate. [Consumable record](consumable-screens.md) | Delivered & committed at `4bab904f6b8634a73201867157b8a30308bc5b3f`. Byte-unchanged in `TASK-014-05`; re-checked by live Chrome `check_cockpit_screens.py` and Node-free `webassets_test.go`. |
| [TASK-014-05](../tasks/EPIC-014/TASK-014-05.md) | T-014-05-01 through 09. [Context refs and executed evidence](context-refs.md), assembled offline profile and producer handoff. | Delivered under delegated member acceptance (4/4 independent reviewers PASS on C2, 0 blockers). Assembled Epic integration validation and Master overall acceptance pending. |

## Gate observables

| Evidence command or selection | Executed scope | Exit code |
| --- | --- | ---: |
| `.venv/bin/python -B -m pytest --strict-config --strict-markers -W error tests/contracts tests/e2e/test_cockpit.py` (with `HAERYONG_GUL_CONTRACT_SOURCE` at `057ea9ca` + live Chrome renderer receipt, proxies unset) | C2 verified 143/143 (133 contract + 10 real-socket E2E tests): discovery, capability and native form advertisement, exact updated `schema.json` digest, query, joint receipt namespace, preconditions, SSE resync, route refusals and live Gul contract parity | 0 |
| `internal/adapters/http/auth/browser/check_cockpit_renderer.py` (live Chrome, real UDS) | Labelled fixture shell, local loopback and configured private HTTPS mapping, multi-page content, cross-origin refusal, origin ledger and principal cleanup (reused from C1; renderer/shell/frontend unchanged in C2) | 0 |
| `internal/adapters/http/auth/browser/check_cockpit_screens.py` (live Chrome, real UDS) | Real reference host transport, mounted consumable `1.0.0` screens and standalone viewer, personal writes, recovery, resync and AI-off behavior (reused from C1; `frontend/` and `internal/webassets/` 0-byte unchanged) | 0 |
| Existing own-shell (`check_reader.py --cockpit-compatibility-only`), frozen Companion (`check_reader_native.py --stages cockpit-compatibility`), CLI/owned skill (`GSKILL01`, `T011SK01`), pairing and backup/restore suites | Accepted-path additive compatibility regressions: legacy shell `complete: true`, Companion `complete: true` (`selfcheck_rows: 0`), owned skill `1.4.0` (verified in C2 `make test-int`), rev 30→31 migration, legacy format-1 export compatibility and rev 31 backup/export/restore all passed | 0 |
| CO pre-fix C1 Node-free `make test KEEP_GOING=1` | Full 5-stage sweep stopped short of a pass on three items: Darwin external APFS `F_GETPATH_NOFIRMLINK`, `tests/integration/foundation/daemon_test.go:231` `map[string]string` replay decoder, and inherited shell `HTTP_PROXY` causing an unclosed `HTTPError 400` in `test_stage_c_unattended.py` under `-W error`. | 1 |
| CO post-fix C1 Node-free re-verification (`make test-prepare`, `make test-unit`, `tests/integration/foundation`, proxy-free `-W error` `test_stage_c_unattended.py` + `test_cockpit.py`) | Resolved all 3 pre-fix sweep items: prepare 100%, Go unit 32/32, pytest unit 137/137, foundation persistence 11/11, selected E2E 11/11. | 0 |
| CO C2 Node-free affected verification (`make test-prepare`, `make test-unit`, `make test-int`, affected Go `-race` packages `contextrefs`/`foundation`/`http/auth`/`application/auth`/`questions`/`tests/integration/foundation`/`import` 43/43/`cmd/haeryong` unit+integration + both APFS roots, and `-W error` `tests/contracts` + `tests/e2e/test_cockpit.py` 143/143) | Verified all 8 C2 review fixes on the final code: prepare + 4 cross-builds PASS, Go unit 32/32, pytest unit 137/137, Go integration 10/10, pytest integration 146/146, affected persistence & CLI loopback specs PASS, contract + socket E2E 143/143 PASS. Unaffected SQLite persistence suites (410 specs), unaffected `pytest-e2e` tests (incl. proxy-free `test_stage_c_unattended.py`) and unchanged browser/Companion compatibility runs are reused from C1 with exact delta preservation in [context-refs.md](context-refs.md#co-c2-affected-verification-and-reuse-justification). | 0 |

## Acceptance and quality coverage

- **C01 (additive offline compatibility)**: Legacy trusted web shell (`check_reader.py --cockpit-compatibility-only`), Browser Connect pairing/session tests, CLI/daemon lifecycle, embedded owned skill `1.4.0` (`GSKILL01`, `T011SK01`), and frozen Wails Companion (`check_reader_native.py --stages cockpit-compatibility`) all passed without regression.
- **C02 (socket, renderer, consumable & context-ref contract parity)**: All 143 contract + real-socket E2E tests passed against pinned Aquarium Interface Set rev `1.4.0` (`057ea9ca`), together with live Chrome `check_cockpit_renderer.py`, live Chrome `check_cockpit_screens.py`, and reproducible consumable build `1.0.0` verified Node-free via `internal/webassets/webassets_test.go`.
- **M06 (durability, recovery & Node-free canonical gate)**: Populated SQLite schema revision 30→31 upgrade, backup/export/protected-restore retention of ordered `context_refs`, daemon restart/SIGKILL replay (`tests/integration/foundation` 11/11), unattended recovery (`test_stage_c_unattended.py`), and Node-free canonical verification all passed.
- **Explicit boundary**: This gate covers the Haeryong offline service profile and labelled fixture shell only (D39). Actual Gul process execution and cross-repository live observation remain outside `EPIC-014` and belong to [TASK-015-05](../tasks/EPIC-015/TASK-015-05.md).

## Gul Gate K2 producer delivery

| Identifier | Candidate readback | Reproduction from the verified producer |
| --- | --- | --- |
| Haeryong Git revision | Pending `TASK-014-05` producer commit and assembled Epic closeout pin | `git rev-parse HEAD` |
| R1-19 machine contract digest (`schema.json`) | `sha256:d1123e440f7d380ed75114e5de1ed77ecc53314c0887bd4706f9498f900af03f` | `shasum -a 256 tests/contracts/schema.json` and compare with socket Describe `api[0].digest`. |
| Operation manifest & static error table digest (`operation-manifest.json`) | `sha256:cc9dfc8a3bbbeb0c784b2165828277b5689ad09e49fe97183bebbb92c9ba996c` | `shasum -a 256 tests/contracts/operation-manifest.json` and confirm byte equality with `GET /aquarium/v1/operations`. |
| Gul E21 consumable screen & viewer build | Path `frontend/consumable/`, version `1.0.0`, `build_sha256` `sha256:c299906fed2f448ed40a9fbd5bdfc72de2d1f58e35a22b815caf55327fca5a03`, `interface_sha256` `sha256:3290fd084e869ff19dfd7843b3ddbd830de1a249957c45783c6bab9ad676a736` | Hash each manifest-listed file, hash sorted UTF-8 records `name + NUL + file_sha256 + LF` for `build_sha256`, hash `frontend/src/client/host-contract.d.ts` for `interface_sha256`, and compare with `frontend/consumable/manifest.json`. |

## Decision

`pending_epic_validation`. `TASK-014-05` C2 passed CO offline gate execution,
Node-free canonical affected verification and unanimous 4-agent independent
review under delegated member acceptance. Assembled Epic integration validation
(`squad-validation.yaml` v5) and Master's overall acceptance decision remain
required before K2 publication and closeout.
