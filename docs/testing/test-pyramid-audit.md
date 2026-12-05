# Baseline test pyramid coverage audit ledger

**Task:** [TASK-016-01](../tasks/EPIC-016/TASK-016-01.md) ([EPIC-016](../epics/EPIC-016.md))
**Audited baseline revision:** `fb6ac20725582b86a70f05fa0967b54e007061b6` (root Go module `haeryong.local/haeryong`, post-`EPIC-014` baseline)
**Go toolchain & host:** `GOOS=darwin`, `GOARCH=arm64`, `CGO_ENABLED=1`, pinned `go1.27.1` (`origin=module-cache`, resolved by `tests/run_checks.py:toolchain()` matching `go.mod` `go 1.27.1` per [TESTING.md](../../TESTING.md#language-diagnostics), while host `PATH` has `go1.27.4`; `GOTOOLCHAIN=local`, `GOPROXY=off`, `GOSUMDB=off`, `GOFLAGS=-mod=readonly`)
**Python collection environment:** `Python 3.14.6` (`.venv`), `PYTEST_DISABLE_PLUGIN_AUTOLOAD=1`, `PYTHONDONTWRITEBYTECODE=1`, `--strict-config --strict-markers --collect-only -q`
**Authority & scope:** Machine-generated baseline coverage audit and proposed disposition map prepared before any test migration, refactoring, or removal in `TASK-016-02` through `TASK-016-08` (subject to `TASK-016-01` completion review and downstream execution gates). No Go source, Python test, `Makefile`, `tests/run_checks.py`, `requirements-test.txt`, `.gaori/tester.yaml`, or historical `docs/testing/*.md` evidence record is modified by this Task. Follow [EPIC-016](../epics/EPIC-016.md), [TODO-EPIC-016-test-pyramid.md](../todo/TODO-EPIC-016-test-pyramid.md), the [2026-12-05 owner amendment](../decisions.md#owner-amendment-2026-12-05-test-pyramid-restructuring-deduplication-and-race-safe-verification-gate), [TESTING.md](../../TESTING.md), and [traceability.md](traceability.md). Elapsed durations are recorded strictly as informational engineering metrics per [TESTING.md](../../TESTING.md), never as acceptance criteria.

## Execution evidence

**Task:** TASK-016-01
**Implementation status:** accepted_member_delivery (Herdr ordinal 4 `remediation-confirmation` `APPROVE`, `0` Blocker/Critical/High/Medium; delegated `acceptance-source=epic-delegation`)
**Evidence status:** pass
**Source revision:** `fb6ac20725582b86a70f05fa0967b54e007061b6` + staged `TASK-016-01` documentation delta (`docs/MANIFEST.md`, `docs/epics/EPIC-016.md`, `docs/tasks/EPIC-016/TASK-016-{01,03,04,05,07}.md`, `docs/testing/test-pyramid-audit.md`, `docs/todo/TODO-EPIC-016-test-pyramid.md`)
**Environment/toolchain:** macOS (`darwin/arm64`), `CGO_ENABLED=1`, `tests/run_checks.py:toolchain()` `go1.27.1` (`origin=module-cache`, matching `go.mod` `go 1.27.1` with `GOTOOLCHAIN=local`; host `PATH` `go1.27.4`), `Python 3.14.6` (`.venv`)
**Implementer / independent reviewer:** Coordinator + `to-01` (`so-01` `HEAD` Go mapping lookup); agent-only evaluators (`swarm:te-01` & `swarm:ee`; `docs/execution-protocol.md`) + Herdr `claude-opus-5-5` `--effort high` (agent completion reviewer)

### Actual outcome

Produced the machine-generated baseline audit ledger and per-group disposition map in `docs/testing/test-pyramid-audit.md` without altering any Go code, Python test, runner script, dependency list, Gaori config, or historical `docs/testing/*.md` evidence file. Propagated every identified `HEAD` gap (`origins` TempDir relocation, `freshness_test.go:444/:582` unlabeled `Entry` rows, and Section 7.1 / 9.4 gaps) explicitly into `docs/todo/TODO-EPIC-016-test-pyramid.md` and `docs/tasks/EPIC-016/TASK-016-{03,04,05,07}.md` ahead of execution (`EPIC-016` preserves current [personal-tool](../changes/2026-10-10-personal-tool-revision.md) and [directory-results](../changes/2026-10-10-directory-results-revision.md) applicability without changing product behavior; audit and internal evaluation were agent-only).

### Case evidence

| Case | Fixture or exact source target | Expected observable | Command or procedure | Actual result | Evidence location |
| --- | --- | --- | --- | --- | --- |
| `T-016-01-01` | All 40 test-bearing pkgs in `go list ./...` (`GOOS=darwin`, `GOARCH=arm64`, `CGO_ENABLED=1`, `go1.27.1`) + all 41 Python files in `tests/{unit,contracts,e2e}`, `docs/testing/test_validate_docs.py` | 100% of Go `It`/`Entry` specs (leaf + container labels, incl. `manual_references`/`manual_sc19`) and 100% of pytest node IDs collected without hand estimates | Serial `go tool ginkgo --dry-run --json-report` (`1928` specs + `1` `BeforeSuite`); `.venv/bin/python -B -m pytest --strict-config --strict-markers --collect-only -q` (`417` nodes) | `pass` (`1928` Go specs across `40` test-bearing pkgs; `417` pytest nodes; post-edit `go1.27.1` spot checks in Executed check log) | Executed check log & Sections 1–2, 10 |
| `T-016-01-02` | All `20` Go `persistence` packages, all `25` `tests/e2e/*.py` files, `49` `C`/`M`/`X` IDs, `9` `HAERYONG_*_REPORT` env vars, plus `20` non-`persistence` Go pkgs & `16` non-E2E Python files (`keep`) | Explicit per-group disposition, `HEAD` Go replacement `file:line` + `It` pointers for E2E `remove-duplicate` cases, explicit `HEAD` gaps, and propagated Task owners | Cross-referenced `HEAD` Go tests and `tests/e2e/*.py`; documented `localcontrol` 9-spec split, `origins` split (`unit` math vs `tests/integration/origins/`), Section 7.1 per-case map, and propagated audit gap table | `pass` (`20/20` `persistence` pkgs, `25/25` E2E files, `49/49` IDs, `9/9` reports mapped; `HEAD` gaps propagated into `TODO` and `TASK-016-{03,04,05,07}.md`) | Sections 6, 7, 7.1, 8, 9 |
| `T-016-01-03` | Closed 4-spec `unit` allowlist, non-DB `unit` files (`sqlite`, `foundation`, `localcontrol`), `19` mixed-label files, conditional Gul probe, `crash-boundaries.jsonl`, ambient `AQUARIUM_CONTEXT` | Direct production call-path proofs, non-DB proofs, complete mixed-label list, operational notes | Static inspection of `cmd/haeryong`, `internal/adapters/{sqlite,foundation,localcontrol}`, `tests/e2e/test_cockpit.py:695-700`, `tests/integration/foundation/crash_test.go:264-274`, and `tests/e2e/*.py` grep | `pass` (`4/4` closed allowlist proofs, `3` allowlist non-DB `unit` files, `19/19` mixed files, `test_pinned_gul_reads_live_discovery`, `O_APPEND` regular-file semantics, `AQUARIUM_CONTEXT` E2E gap recorded) | Sections 4, 5, 9.1–9.4 |
| `T-016-01-04` | Working tree vs `fb6ac20725582b86a70f05fa0967b54e007061b6` + doc validation | Zero edits to Go code, Python tests, runners, or historical `docs/testing/*.md`; `validate_docs.py` exits `0` | `git status --short`, `python3 -B docs/testing/validate_docs.py --manifest > docs/MANIFEST.md && python3 -B docs/testing/validate_docs.py`, `git diff --check` | `pass` (only the 9 planned doc/manifest files changed; historical docs untouched; `validate_docs.py` exits `0`) | Executed check log |

*(Note: `1928` Go specs on `GOOS=darwin`, `GOARCH=arm64`, `CGO_ENABLED=1` include `11` `_darwin_test.go` specs (`cmd/haeryong/context_git_darwin_test.go`: `1`; `cmd/haeryong/launchd_darwin_test.go`: `10`); non-Darwin hosts collect `99` specs in `./cmd/haeryong` instead of `110`.)*

### Contract, state and recovery effects

No production schema, HTTP route, CLI flag, config field, runtime state, or recovery path is changed by `TASK-016-01`. This deliverable records baseline coverage facts and gap-closure assignments (`TASK-016-03` through `TASK-016-07`) across the planned documentation set only.

### Executed check log

| Date | Check | Scope & exact command | Outcome |
| --- | --- | --- | --- |
| `2026-12-05` | Full Go dry-run inventory (`go1.27.1` `module-cache`) | Serial per-package loop using `GO_PIN=$(.venv/bin/python -B -c 'import tests.run_checks as rc; print(rc.toolchain()["go"])')` writing unique per-package `--json-report` files across all `40` test-bearing packages (`GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOFLAGS=-mod=readonly`), then aggregating spec rows/labels/counts into Sections 1, 2.1, 5, and 10.1 (`go1.27.1` post-edit parity verified on 4 spot packages on `2026-12-06`; full raw 40-file scratch JSONs discarded after `TASK-016-01` Attempt 1 handoff) | Exit `0` (`1928` specs + `1` `BeforeSuite`; `55.989s` column sum, `56.016s` serial loop wall-clock) |
| `2026-12-06` | Post-edit Go dry-run spot checks (`go1.27.1` `module-cache`) | `mkdir -p /Volumes/RootKernel/tmp/haeryong-epic-016-01 && GO_PIN=$(.venv/bin/python -B -c 'import tests.run_checks as rc; print(rc.toolchain()["go"])') && i=0 && for p in ./cmd/haeryong ./internal/adapters/sqlite ./internal/application/origins ./internal/adapters/localcontrol; do i=$((i+1)); GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOFLAGS=-mod=readonly "$GO_PIN" tool ginkgo --dry-run --json-report="/Volumes/RootKernel/tmp/haeryong-epic-016-01/spot-${i}.json" "$p"; done && .venv/bin/python -B -c 'import json; print([(i, len([s for s in json.load(open(f"/Volumes/RootKernel/tmp/haeryong-epic-016-01/spot-{i}.json"))[0]["SpecReports"] if s.get("LeafNodeType") in ("It","Specify")]), len([s for s in json.load(open(f"/Volumes/RootKernel/tmp/haeryong-epic-016-01/spot-{i}.json"))[0]["SpecReports"] if s.get("LeafNodeType")=="BeforeSuite"])) for i in range(1,5)])' && rm -f /Volumes/RootKernel/tmp/haeryong-epic-016-01/spot-*.json` | Exit `0` (`cmd/haeryong`: `110` + `1` `BeforeSuite`; `sqlite`: `418`; `origins`: `35`; `localcontrol`: `22`) |
| `2026-12-06` | Post-edit pytest collection parity | `PYTEST_DISABLE_PLUGIN_AUTOLOAD=1 PYTHONDONTWRITEBYTECODE=1 .venv/bin/python -B -m pytest --strict-config --strict-markers --collect-only -q tests/unit tests/contracts docs/testing/test_validate_docs.py tests/e2e` | Exit `0` (`417` collected node IDs across `41` files matching Section 10.2) |
| `2026-12-06` | Sections 4–9 path verification | `.venv/bin/python -B -c 'import glob,os,re; txt=open("docs/testing/test-pyramid-audit.md").read().split("## 4.",1)[1].split("## 10.",1)[0]; toks=set(re.findall(r"\x60([a-zA-Z0-9_./*{},-]+/[a-zA-Z0-9_./*{},-]+)\x60",txt)); skip_pfx=("api/","aquarium/","health/","http","assets/","snapshots/","origin-state/","runtime/"); planned={"tests/integration/http/","tests/integration/application/","tests/integration/origins/","cmd/haeryong/doctor_unit_test.go","internal/application/origins/ledger_unit_test.go"}; bad=[t for t in sorted(toks) if not t.startswith(skip_pfx) and "/" in t and not any(c in t for c in (" ",)) and t not in planned and t not in ("http/*","application/*","internal/adapters/http/","internal/adapters/http/...","internal/application/...","haeryong.local/haeryong","application/query","application/import","application/auth","application/query/copy_*","sqlite/retention_test.go","docs/testing/*.md","unit/integration","remove-duplicate/consolidate","file/line","../../../tests/contracts/operation-manifest.json","6/8","T011WF01/02","T806C01PUB01/02","T806GEN01/02","encoding/json","generation_admission/body/context","go/ast","go/parser","go/parser.ParseFile","go/token","modernc.org/sqlite","net/http/httptest","path/filepath","principal/end") and not (os.path.exists(re.sub(r":[0-9,-]+$","",t)) or glob.glob(re.sub(r":[0-9,-]+$","",t)))]; assert not bad, bad; print("OK 0 unmatched")'` | Exit `0` (`OK 0 unmatched`) |
| `2026-12-06` | Documentation manifest & validation | `python3 -B docs/testing/validate_docs.py --manifest > docs/MANIFEST.md && python3 -B docs/testing/validate_docs.py && git diff --cached --check && git status --short` | Exit `0` (`issues: []`, `manifest_entries: 276`, `0` whitespace errors, only the 9 planned doc/manifest files staged) |

### Review and handoff

- **Required-case status (`TASK-016-01`):** `T-016-01-01` `pass`, `T-016-01-02` `pass`, `T-016-01-03` `pass`, `T-016-01-04` `pass`.
- **Chronological review history (`claude-opus-5-5 --effort high` via Herdr + internal `swarm:ee`/`swarm:te-01`):**
  1. **Herdr Round 1 (`2026-12-05`, ordinal `1`, `work-unit`):** `REQUEST CHANGES` (`0` Blocker/Critical/High, `5` Medium `M1`–`M5`, `10` Low `L1`–`L10`).
  2. **Herdr Round 2 (`2026-12-06`, ordinal `2`, `work-unit`):** `REQUEST CHANGES` (`0` Blocker/Critical/High, `3` Medium `R2-M1`–`R2-M3`, `7` valid Low `L1`–`L3`, `L5`–`L8`; `L4` verified false positive against `HEAD` `tests/e2e/test_cockpit.py:697-700`). Internal swarm Round 4 caught `D1`/`D2`/`P1` -> fixed -> internal Round 5 `pass`.
  3. **Herdr Round 3 (`2026-12-06`, ordinal `3`, `work-unit`):** `REQUEST CHANGES` (`0` Blocker/Critical/High; `T-016-01-01`, `03`, `04` `met`; `1` Medium `M1` on cockpit Section 7.1 rows; `6` Low `L1`–`L6`). Internal swarm Round 6 `pass`.
  4. **Herdr Round 4 (`2026-12-06`, ordinal `4`, `remediation-confirmation`):** **`APPROVE`** (`0` Blocker, `0` Critical, `0` High, `0` Medium; all Round 3 `M1` & `L1`–`L6` confirmed closed; `T-016-01-01`..`04` all `met`; `backend-check-result=not-provided`).
- **Residual low-severity notes:** Non-blocking notes `N1` (`:376` metadata clarification), `N2` (`:353` `test_headless.py:41-54` line span), and the `:42` `mkdir -p` nit from Round 4 are applied cleanly in this closeout delta; `N4` (`docs/roadmap.md:22,36` and `docs/tasks/README.md:9` `"Planned"` prose) stays deferred to `TASK-016-08` Epic closeout per `docs/execution-protocol.md:29`.
- **Handoff:** Next ordered task is [`TASK-016-02`](../tasks/EPIC-016/TASK-016-02.md).

## 1. Machine-generated baseline summary

All counts below are extracted directly from serial `go tool ginkgo --dry-run --json-report` runs across all test-bearing packages returned by `go list ./...` (`40` of `54` root packages) and `pytest --collect-only -q` across all four enrolled Python paths (`41` files). Zero counts are hand-estimated.

| Layer / Category | Go `It` specs | Go packages | Python nodes | Python files | Combined total | Share of enrolled total |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `unit` | 454 | 33 | 137 | 3 | 591 | 25.2% |
| `integration` (`tests/contracts` + `test_validate_docs.py` for Python) | 115 | 10 | 146 | 13 | 261 | 11.1% |
| `persistence` (additional internal storage gate) | 1352 | 20 | 0 | 0 | 1352 | 57.7% |
| `e2e` (`tests/e2e`) | 0 | 0 | 134 | 25 | 134 | 5.7% |
| Approved manual labels (`manual_references`: 2, `manual_sc19`: 2) | 4 | 2 | 0 | 0 | 4 | 0.2% |
| Unlabeled defect (`<unlabeled>`, discovered by dry-run) | 3 | 1 | 0 | 0 | 3 | 0.1% |
| **Total enrolled** (unique `It` specs + pytest nodes) | **1928** | **40 test-bearing** (54 `go list ./...`) | **417** | **41** | **2345** | **100.0%** |

Key automated structural findings on the committed baseline:

1. **Inverted pyramid**: `persistence` accounts for **1352 / 1928 (70.1%)** of all Go specs and **1352 / 2345 (57.7%)** of all enrolled Go+Python tests, dwarfing `unit` (591, 25.2%) and `integration` (261, 11.1%).
2. **Container-level label reliance**: **928 / 1928 (48.1%)** Go specs inherit their layer label from a `Describe`/`Context`/`Ordered`/`DescribeTable` container rather than a leaf `It(..., Label(...))` call, confirming why `TASK-016-06` Guard 1 must inspect combined leaf + container labels via `ginkgo --dry-run --json-report`.
3. **Three unlabeled `DescribeTable` entries discovered**: `internal/adapters/sqlite/freshness_test.go:444` (`DescribeTable("T-008-03 explicit completed capture context stays exact and implicit selection stays cited-file bounded", ...)` with three `Entry(...)` specs at `:582`: `explicit full context`, `implicit cited files only despite ambient completed capture`, `current provider authority removed`) carries neither a leaf nor a container label. The legacy regex check (`tests/run_checks.py:496`, matching only `var _ = It(`) missed them, and `--label-filter=persistence` silently excluded them from `make test-persistence`. They are assigned in Section 6 to receive `Label("persistence")` in `TASK-016-05` and fold to `Label("integration")` in `TASK-016-06`.
4. **Suite hooks & duplicate `file:line` coordinates**: `1` Go suite hook exists across the 40 test-bearing packages: `BeforeSuite` at `cmd/haeryong/suite_test.go:13` (compiles the `-race` `haeryong` binary; converted to `SynchronizedBeforeSuite`/`SynchronizedAfterSuite` in `TASK-016-02`). Across the `1928` specs reported with `Type=It` in Ginkgo's JSON report (`Section 10.1`), there are `1,656` unique `file:line` coordinates and `70` repeated `(file, line)` coordinates spanning `342` rows (arising from both `DescribeTable` `Entry` expansions and loop-generated `It` calls such as `metadata_whitespace_test.go:97`), while all `1,928` `(package, file:line, description)` 3-tuples are unique. Downstream parity checks in `TASK-016-03` through `TASK-016-07` **must** therefore key Go specs on `(package, file:line, description)` rather than `(file:line)` alone.
5. **Guard 3 baseline (`go list -test -deps`) SQLite/foundation footprint**:
   - Under `./internal/application/...` (`20` packages): **4 packages** currently pull `modernc.org/sqlite`, `internal/adapters/sqlite`, and `internal/adapters/foundation` into their test dependency graph (`auth`, `import`, `query`, `source`; `34` directly importing `*_test.go` files). `internal/application/origins` has `25` `persistence`-labelled filesystem JSON-ledger specs (`ledger_test.go`) with **zero** SQLite/foundation test dependencies.
   - Under `./internal/adapters/http/...` (`8` non-excluded packages, `9` total when counting excluded `internal/adapters/http/auth/browser/cmd/fixture`): **6 packages** currently pull SQLite/foundation into their test dependency graph (`auth`, `configuration`, `imports`, `renderer`, `source`, `v1`; `7` directly importing `*_test.go` files).
6. **Build-tagged `*_test.go` files excluded from default `GOOS=darwin` `GOARCH=arm64` `CGO_ENABLED=1` `go list ./...` (`6` files; plus platform-conditional Darwin files noted in scope)**:
   - `cmd/haeryong/controlled_ui_launcher_test.go` (`//go:build haeryong_controlled_ui` — preserved explicit exception in `tests/run_checks.py:499-511`).
   - `internal/adapters/ai/codex/native_live_test.go` (`//go:build haeryong_provider_live` — opt-in live provider fixture).
   - `internal/adapters/sqlite/provider_live_test.go` (`//go:build haeryong_provider_live` — opt-in live provider fixture).
   - `internal/adapters/sqlite/provider_replay_test.go` (`//go:build haeryong_provider_replay` — opt-in retained replay fixture).
   - `internal/application/origins/account_unsupported_test.go` (`//go:build (darwin && osusergo) || (linux && (!cgo || osusergo)) || (!darwin && !linux)` — fallback unit test skipped on default cgo `darwin/arm64` builds).
   - `internal/application/source/codex_live_test.go` (`//go:build haeryong_provider_live` — opt-in live provider fixture).

## 2. Baseline package-by-layer and file-by-layer summary tables

### 2.1 Go test-bearing packages (40 packages from `go list ./...`)

| Go package | Total `It` | `unit` | `integration` | `persistence` | Manual | Unlabeled | Container-labeled | Hooks | Dry-run (s) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `./cmd/haeryong` | 110 | 29 | 20 | 61 | 0 | 0 | 13 | 1 | 4.380 |
| `./internal/adapters/ai/codex` | 56 | 15 | 41 | 0 | 0 | 0 | 0 | 0 | 1.263 |
| `./internal/adapters/client` | 5 | 0 | 4 | 1 | 0 | 0 | 0 | 0 | 1.020 |
| `./internal/adapters/clientstate` | 5 | 4 | 1 | 0 | 0 | 0 | 0 | 0 | 0.862 |
| `./internal/adapters/cockpit` | 4 | 1 | 3 | 0 | 0 | 0 | 0 | 0 | 0.964 |
| `./internal/adapters/content/staging` | 10 | 10 | 0 | 0 | 0 | 0 | 0 | 0 | 0.930 |
| `./internal/adapters/contentstore` | 8 | 8 | 0 | 0 | 0 | 0 | 0 | 0 | 0.988 |
| `./internal/adapters/foundation` | 62 | 1 | 0 | 61 | 0 | 0 | 41 | 0 | 1.302 |
| `./internal/adapters/gitreader` | 28 | 0 | 28 | 0 | 0 | 0 | 28 | 0 | 0.899 |
| `./internal/adapters/http/auth` | 74 | 26 | 0 | 48 | 0 | 0 | 38 | 0 | 1.530 |
| `./internal/adapters/http/configuration` | 17 | 14 | 0 | 3 | 0 | 0 | 15 | 0 | 1.074 |
| `./internal/adapters/http/imports` | 55 | 35 | 0 | 20 | 0 | 0 | 30 | 0 | 1.225 |
| `./internal/adapters/http/renderer` | 25 | 6 | 0 | 19 | 0 | 0 | 0 | 0 | 1.166 |
| `./internal/adapters/http/scans` | 23 | 21 | 2 | 0 | 0 | 0 | 20 | 0 | 1.048 |
| `./internal/adapters/http/source` | 50 | 30 | 0 | 20 | 0 | 0 | 41 | 0 | 1.677 |
| `./internal/adapters/http/v1` | 82 | 50 | 1 | 31 | 0 | 0 | 48 | 0 | 1.744 |
| `./internal/adapters/localcontrol` | 22 | 5 | 8 | 9 | 0 | 0 | 4 | 0 | 1.441 |
| `./internal/adapters/source` | 3 | 3 | 0 | 0 | 0 | 0 | 0 | 0 | 0.867 |
| `./internal/adapters/sqlite` | 418 | 1 | 0 | 412 | 2 | 3 | 209 | 0 | 4.173 |
| `./internal/application/auth` | 18 | 9 | 0 | 9 | 0 | 0 | 9 | 0 | 2.104 |
| `./internal/application/configuration` | 27 | 27 | 0 | 0 | 0 | 0 | 10 | 0 | 1.116 |
| `./internal/application/import` | 223 | 16 | 0 | 205 | 2 | 0 | 95 | 0 | 2.445 |
| `./internal/application/origins` | 35 | 10 | 0 | 25 | 0 | 0 | 35 | 0 | 0.886 |
| `./internal/application/query` | 260 | 16 | 0 | 244 | 0 | 0 | 164 | 0 | 2.545 |
| `./internal/application/questions` | 1 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 1.145 |
| `./internal/application/recovery` | 3 | 3 | 0 | 0 | 0 | 0 | 0 | 0 | 0.943 |
| `./internal/application/references` | 3 | 3 | 0 | 0 | 0 | 0 | 0 | 0 | 0.819 |
| `./internal/application/render` | 19 | 19 | 0 | 0 | 0 | 0 | 0 | 0 | 1.054 |
| `./internal/application/retention` | 4 | 4 | 0 | 0 | 0 | 0 | 4 | 0 | 1.100 |
| `./internal/application/scan` | 34 | 34 | 0 | 0 | 0 | 0 | 4 | 0 | 1.482 |
| `./internal/application/search` | 13 | 13 | 0 | 0 | 0 | 0 | 12 | 0 | 0.851 |
| `./internal/application/service` | 7 | 0 | 7 | 0 | 0 | 0 | 0 | 0 | 0.849 |
| `./internal/application/source` | 173 | 24 | 0 | 149 | 0 | 0 | 103 | 0 | 2.466 |
| `./internal/application/storage` | 5 | 5 | 0 | 0 | 0 | 0 | 0 | 0 | 0.958 |
| `./internal/application/work` | 10 | 10 | 0 | 0 | 0 | 0 | 0 | 0 | 1.438 |
| `./internal/webassets` | 1 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0.915 |
| `./tests/integration/ai-workflows` | 18 | 0 | 0 | 18 | 0 | 0 | 0 | 0 | 1.166 |
| `./tests/integration/foundation` | 11 | 0 | 0 | 11 | 0 | 0 | 2 | 0 | 1.133 |
| `./tests/integration/knowledge` | 3 | 0 | 0 | 3 | 0 | 0 | 3 | 0 | 0.969 |
| `./tests/integration/owner-records` | 3 | 0 | 0 | 3 | 0 | 0 | 0 | 0 | 1.052 |
| **Total (40 packages; wall-clock loop `56.016s`, sum of rounded rows `55.989s`)** | **1928** | **454** | **115** | **1352** | **4** | **3** | **928** | **1** | **55.989** |

Sub-selection parity check against `tests/run_checks.py:go_packages(layer)`: `unit` (`33` packages), `integration` (`10` packages), and `persistence` (`20` packages) match identically between substring discovery and `ginkgo --dry-run` package membership (the 3 unlabeled specs live inside `./internal/adapters/sqlite`, which is already selected by its 412 `persistence` specs).

### 2.2 Python enrolled suites (41 files, 417 collected node IDs)

| Stage | Python file | Collected nodes |
| --- | --- | ---: |
| unit (`tests/unit`) | `tests/unit/test_orchestration.py` | 125 |
| unit (`tests/unit`) | `tests/unit/test_packaging_manifest.py` | 2 |
| unit (`tests/unit`) | `tests/unit/test_purpose_authoring_corpus.py` | 10 |
| integration (`tests/contracts`) | `tests/contracts/test_annotation_contracts.py` | 3 |
| integration (`tests/contracts`) | `tests/contracts/test_authoring_contracts.py` | 1 |
| integration (`tests/contracts`) | `tests/contracts/test_backlink_contracts.py` | 2 |
| integration (`tests/contracts`) | `tests/contracts/test_cockpit_contract.py` | 20 |
| integration (`tests/contracts`) | `tests/contracts/test_contracts.py` | 40 |
| integration (`tests/contracts`) | `tests/contracts/test_copy_contracts.py` | 2 |
| integration (`tests/contracts`) | `tests/contracts/test_document_purpose_contracts.py` | 47 |
| integration (`tests/contracts`) | `tests/contracts/test_lifecycle_contracts.py` | 2 |
| integration (`tests/contracts`) | `tests/contracts/test_provider_contracts.py` | 9 |
| integration (`tests/contracts`) | `tests/contracts/test_reference_contracts.py` | 3 |
| integration (`tests/contracts`) | `tests/contracts/test_review_contracts.py` | 2 |
| integration (`tests/contracts`) | `tests/contracts/test_search_contracts.py` | 2 |
| integration (`docs/testing`) | `docs/testing/test_validate_docs.py` | 13 |
| e2e (`tests/e2e`) | `tests/e2e/test_ai_off_viewer.py` | 4 |
| e2e (`tests/e2e`) | `tests/e2e/test_annotations.py` | 11 |
| e2e (`tests/e2e`) | `tests/e2e/test_authoring.py` | 2 |
| e2e (`tests/e2e`) | `tests/e2e/test_authoring_boundaries.py` | 3 |
| e2e (`tests/e2e`) | `tests/e2e/test_authoring_recovery.py` | 1 |
| e2e (`tests/e2e`) | `tests/e2e/test_authoring_selection.py` | 4 |
| e2e (`tests/e2e`) | `tests/e2e/test_backlinks.py` | 1 |
| e2e (`tests/e2e`) | `tests/e2e/test_cockpit.py` | 10 |
| e2e (`tests/e2e`) | `tests/e2e/test_copies.py` | 5 |
| e2e (`tests/e2e`) | `tests/e2e/test_document_purpose.py` | 1 |
| e2e (`tests/e2e`) | `tests/e2e/test_f12.py` | 2 |
| e2e (`tests/e2e`) | `tests/e2e/test_headless.py` | 48 |
| e2e (`tests/e2e`) | `tests/e2e/test_lifecycle.py` | 4 |
| e2e (`tests/e2e`) | `tests/e2e/test_maintenance_workflow.py` | 7 |
| e2e (`tests/e2e`) | `tests/e2e/test_managed_sources.py` | 1 |
| e2e (`tests/e2e`) | `tests/e2e/test_owner_records.py` | 8 |
| e2e (`tests/e2e`) | `tests/e2e/test_purge.py` | 4 |
| e2e (`tests/e2e`) | `tests/e2e/test_purpose_authoring.py` | 1 |
| e2e (`tests/e2e`) | `tests/e2e/test_purpose_discovery.py` | 1 |
| e2e (`tests/e2e`) | `tests/e2e/test_references.py` | 2 |
| e2e (`tests/e2e`) | `tests/e2e/test_review.py` | 3 |
| e2e (`tests/e2e`) | `tests/e2e/test_scans.py` | 4 |
| e2e (`tests/e2e`) | `tests/e2e/test_search.py` | 3 |
| e2e (`tests/e2e`) | `tests/e2e/test_search_jobs.py` | 3 |
| e2e (`tests/e2e`) | `tests/e2e/test_stage_c_unattended.py` | 1 |
| **Total (41 files)** | **All 4 enrolled pytest paths** | **417** |

## 3. Baseline stage and package timing observations (informational)

Per [TESTING.md](../../TESTING.md), every finite test timeout is a hang guard sized at roughly `3×` the slowest observed passing duration on a loaded host, and elapsed wall-clock time is strictly informational (never a pass/fail acceptance criterion).

### 3.1 Recorded historical canonical execution durations

| Recorded check / scope | Recorded duration | Enrolled scope at time of run | Authority record |
| --- | --- | --- | --- |
| Full 5-stage `make test KEEP_GOING=1` (`TASK-009-02` C03) | `8,240,822 ms` (`~2h 17m`) | `1,619` Go `It` (`218` unit, `103` int, `1,298` pers) + `373` Python (`114` E2E; `T00902` alone `193.7s`) | [TESTING.md](../../TESTING.md) / [scheduled-configuration.md](scheduled-configuration.md) |
| Full 5-stage `make test KEEP_GOING=1` (`TASK-009-03` C07) | `8,593,486 ms` (`~2h 23m`) | `1,637` Go `It` (`226` unit, `103` int, `1,308` pers) + `375` Python (`115` E2E; `T00903` alone `72.464s`) | [TESTING.md](../../TESTING.md) / [scan-ai-budgets.md](scan-ai-budgets.md) |
| Full 5-stage `make test KEEP_GOING=1` (`TASK-009-04` C11) | `8,981,179 ms` (`~2h 30m`) | `1,645` Go `It` + `376` Python (`T00904` E1–E4 alone `143.094s`) | [TESTING.md](../../TESTING.md) / [running-job-restrictions.md](running-job-restrictions.md) |
| Full 5-stage `make test KEEP_GOING=1` (`TASK-009-05` C7) | `9,756,800 ms` (`~2h 43m`) | `1,668` Go `It` (`232` unit, `103` int, `1,333` pers) + `378` Python (`117` E2E) | [TESTING.md](../../TESTING.md) / [retention-execution.md](retention-execution.md) |
| Full 5-stage `KEEP_GOING=1 gaori run test` (`EPIC-013` replacement pass) | `10,412.9s` (`~2h 54m`) | `25` Go unit, `9` Go int, `20` Go pers suites + `137` py-unit, `126` py-int, `124` E2E | [epic-013-companion-skill-gate.md](epic-013-companion-skill-gate.md) |
| Post-refinement `gaori run test-prepare` (`EPIC-013`) | `11.1s` | Formatting, syntax, layers, docs, digests, mod verify, vet, deps, 4 cross-builds | [epic-013-companion-skill-gate.md](epic-013-companion-skill-gate.md) |
| Post-refinement `gaori run test-unit` (`EPIC-013`) | `180.6s` (incl. `~100.6s` O(N²) `nomination.go` hotspot) | `25` Go `-race` unit suites + `137` pytest unit | [epic-013-companion-skill-gate.md](epic-013-companion-skill-gate.md) / [TODO-EPIC-016-test-pyramid.md](../todo/TODO-EPIC-016-test-pyramid.md) |
| Post-refinement `gaori run test-int` (`EPIC-013`) | `135.9s` | `9` Go `-race` integration suites + `126` pytest integration | [epic-013-companion-skill-gate.md](epic-013-companion-skill-gate.md) |
| Slowest retained complete `go-persistence` calibration interval | `~2,754s` (`~46m`) | Pre-AI-workflow 19 persistence suites (basis for `8400s` Ginkgo budget) | [TESTING.md](../../TESTING.md) |
| Focused `go test -race -count=1 ./tests/integration/foundation` (`TASK-014-05` C1) | `49.5s` | `11/11` foundation persistence/crash/SIGKILL specs | [context-refs.md](context-refs.md) |
| Focused F12 HTTP & `test_scans` diagnostic reruns (`EPIC-013`) | `110.0s` (`test_f12` HTTP) / `61.1s` (`test_scans` T00801) | Single `-race` E2E cases without external-volume I/O contention | [epic-013-companion-skill-gate.md](epic-013-companion-skill-gate.md) |

### 3.2 Baseline hang-guard budgets (`tests/run_checks.py` and `.gaori/tester.yaml`)

| Stage / command | `tests/run_checks.py` leaf budget | Native watchdog | `.gaori/tester.yaml` `timeout_sec` |
| --- | --- | --- | ---: |
| `prepare` (`test-prepare`) | `120s` per sub-command | `120s` | `600` |
| `unit` (`test-unit`) | `go-unit`: `1000s`; `pytest-unit`: `1800s` | `1500s` (Go) / `1800s` (Py) | `300` |
| `integration` (`test-int`) | `go-integration`: `1000s`; `pytest-integration`: `1800s` | `1500s` (Go) / `1800s` (Py) | `300` |
| `persistence` (`test-persistence`) | `go-persistence`: `8400s` | `8900s` (`budget + 500s`) | `9000` |
| `e2e` (`test-e2e` includes `persistence`) | `pytest-e2e`: `10800s` | `10800s` | `18900` |
| Aggregate `make test` (`test`) | Serial `prepare -> unit -> integration -> persistence -> e2e` | Per-leaf | `18900` |

### 3.3 Observed dry-run and collection timings during this audit

These timings measure **test binary compilation + spec discovery only** (zero test bodies executed; no `-race` execution):

- Serial `go tool ginkgo --dry-run --json-report` across all `40` test-bearing packages: **56.016s** serial loop wall-clock elapsed (**55.989s** sum of rounded per-package timings above; slowest packages to compile/discover: `./cmd/haeryong` `4.380s`, `./internal/adapters/sqlite` `4.173s`, `./internal/application/query` `2.545s`, `./internal/application/source` `2.466s`, `./internal/application/import` `2.445s`). Relevant to `TASK-016-06` Guard 1 sizing inside `prepare` (`~55–65s` overhead on warm build cache).
- `pytest --collect-only -q` across all 4 suites: **1.305s** total (`tests/unit`: `0.247s`, `tests/contracts`: `0.273s`, `docs/testing/test_validate_docs.py`: `0.156s`, `tests/e2e`: `0.629s`).

## 4. Pre-DB proof for the closed 4-spec `unit` allowlist and non-DB proof for allowlist-package `unit` files

`TASK-016-06` Guard 2 (`go/parser` AST file-level `unit` DB isolation) prohibits `Label("unit")` files inside allowlist packages (`cmd/haeryong`, `internal/adapters/sqlite`, `internal/adapters/foundation`, `internal/adapters/localcontrol`) from calling DB-opening production entrypoints (`run`, `execute`, `service.OpenWriter`, unqualified `Open`/`New`/`Initialize`) or real-binary subprocess helpers (`cli`, `initProfile`, `testBinary`), except for the **closed 4-spec pre-DB allowlist** verified directly from production call paths below.

### 4.1 Closed 4-spec pre-DB `unit` allowlist proof

| # | Baseline spec (`file:line`) | Post-`TASK-016-04` file | Guarded call site | Verified pre-DB short-circuit proof (exact production call path) |
| ---: | --- | --- | --- | --- |
| 1 | `cmd/haeryong/context_refs_test.go:59` (`T-014-05-03 bounds ambient values and emits one diagnostic per invocation`) | `cmd/haeryong/context_refs_test.go` | `run(context.Background(), []string{"--json", "import", "fixture", "--context-ref", "bad"}, &out, &diagnostic)` at `:81` | `run()` (`cmd/haeryong/main.go:573`) calls `parse(args)` (`:579`), then `execute(ctx, opt, emit)` (`:600`). At `main.go:160-162`, `if opt.contextRefs.Validate() != nil { return invalid("invalid --context-ref") }` returns `commandError{code: 2}` immediately before any command routing, credential load, `service.Load`, `foundation.New`, `sqlite.New`, or listener bind. |
| 2 | `cmd/haeryong/context_refs_test.go:118` (`T-014-05-04 daemon entry clears context without inheriting attribution in a helper`) | `cmd/haeryong/context_refs_test.go` | `run(context.Background(), []string{"daemon", "run", "--data-dir", path}, &out, &diagnostic)` at `:130` where `path` is a 0-byte regular file (`:128-129`) | `execute()` enters `case "daemon run"` (`cmd/haeryong/main.go:252`), clears `AQUARIUM_CONTEXT` via `os.Unsetenv(contextrefs.Env)` (`:253`), allocates an unopened struct handle via `foundation.New(nil)` (`:260` -> `internal/adapters/foundation/foundation.go:27` -> `internal/adapters/sqlite/store.go:102`, `return &Store{fault: fault}` with zero `sql.Open` and zero filesystem I/O), and calls `service.Load(opt.selection)` (`main.go:277`). Because `--data-dir` is a regular file, `service.Load` fails immediately and `main.go:282` returns before `runner.Run` (`:477`), `store.Open`, SQLite, or network bind is ever reached. |
| 3 | `cmd/haeryong/context_refs_test.go:151` (`T-014-05-03 C2 invalid request-file refs exit 2 before creating pending or lock files`) | `cmd/haeryong/context_refs_test.go` | `run(context.Background(), args, &out, &diagnostic)` at `:173` for `generate`, `drafts retry <id>`, and `ask --version <id>` with swapped `http.DefaultTransport = requestFileIdentityTransport{}` (`:153`) | Dispatches via `main.go:207` (`draftCommand` -> `cmd/haeryong/drafts.go:27` `generationCommand`), `main.go:213` (`questionCommand`), or `main.go:219` (`generationCommand`) into `prepareRequestFileLaunch` (`cmd/haeryong/context_refs.go:61`). That helper opens `clientstate.OpenReadOnly(root)` (`:71`), checks `/api/v1/capabilities` and `/api/v1/session` against the in-memory `RoundTrip` transport (`:79`), calls `validate` (`readGenerationRequest` / `readQuestionRequest` at `:100`), and returns `INVALID_INPUT` (`exit 2`) before `clientstate.New(root)` (`:103`), lock/pending writes (asserted absent via `os.IsNotExist(os.Stat(state))` at `:175-176`), or any DB open. |
| 4 | `cmd/haeryong/doctor_test.go:110` (`TestProductHandlerHostSeparationExplicit443AndLocalDoctorGuidance`) | `cmd/haeryong/doctor_unit_test.go` (split in `TASK-016-04`) | `cli(t, 3, "doctor", "--profile", "missing-cred", "--client-dir", root, "--json")` at `:166` (alongside pure `productHandler(appauth.New(nil), ...)` at `:132,160` and pure `endpointChecks(...)` at `:168`) | In the spawned `haeryong doctor` invocation, `main.go:221` calls `isProductCommand(opt)` (`cmd/haeryong/product.go:24`), which returns `true` at `product.go:31-34` because `--client-dir` is non-empty. `productCommand` (`product.go:126`) -> `selectedClient` (`:54`) -> `credentialClient` (`:73-80`) calls `client.LoadCredential(filepath.Join(root, "credential.json"))` against the empty `TempDir`, which fails immediately with `commandError{3, e}` (`exit 3`) before `api.Identity(ctx)` (`:67`), any network dial, `service.Load`, or SQLite open. |

### 4.2 Non-DB proof for allowlist-package `unit` files (zero Guard 2 exception required)

| File (`package`) | Spec (`file:line`) | Non-DB proof |
| --- | --- | --- |
| `internal/adapters/sqlite/cockpit_error_audit_test.go` (`package sqlite`) | `audits the inline SQLite capture-recovery receipt` (`:17`) | Imports only standard library (`encoding/json`, `go/ast`, `go/parser`, `go/token`, `os`, `strconv`) and Ginkgo/Gomega. Statically parses `source_capture_recovery.go` (`recoverSourceCaptures`) via `go/parser.ParseFile` (`:18`) and checks literal `503` / `SERVICE_RECOVERING` / `false` against `../../../tests/contracts/operation-manifest.json` (`:72`). Zero DB handles, zero `Open`/`New`/`Initialize` calls, zero same-package test-helper symbol references. |
| `internal/adapters/foundation/copy_context_refs_test.go` (`package foundation`) | `T-014-05-07 verifies a rev 30 format-1 export and rejects explicit null refs` (`:14`) | Imports only standard library (`context`, `fmt`, `os`, `path/filepath`), Ginkgo/Gomega, and `internal/application/storage`. Writes a synthetic empty `inventory.jsonl` and `export-index.json` into `GinkgoT().TempDir()` and calls `VerifyExport(ctx, payload, index)` (`internal/adapters/foundation/copy_verify.go:175`), a pure filesystem/ZIP/JSON/SHA-256 verifier that opens zero SQLite databases, calls zero `Open`/`New`/`Initialize` entrypoints, and references zero same-package DB helper symbols. |
| `internal/adapters/localcontrol/cockpit_error_audit_test.go` (`package localcontrol`) | `audits the alternate ORIGIN_REJECTED status on the protected copy route` (`:27`) + 4 `DescribeTable("Cockpit audit of the protected workflow error shape", ...)` `Entry` specs (`:74,84-87`) | Imports only standard library (`bytes`, `context`, `encoding/json`, `net/http/httptest`, `os`, `strings`), Ginkgo/Gomega, `auth`, `recovery`, `service`, `storage`, `domain`, and `session`. Uses an inline `cockpitCopyError` `storage.Store` fake (`:21-25`) and `httptest.NewRecorder()`/`workflowFailure(...)` against `../../../tests/contracts/operation-manifest.json`; opens zero SQLite DBs, calls zero `Open`/`New`/`Initialize`, and references zero same-package DB helper symbols. |

## 5. Full mixed-label Go file inventory

Every Go `*_test.go` file across all 40 test-bearing packages whose specs carry more than one effective label is enumerated below from `ginkgo --dry-run` (`19` files total: `9` files mixing `unit` with `integration`/`persistence` in allowlist, `http/*`, or `application/*` packages that **must** split; plus `10` other mixed-label files tracked for completeness, including `internal/adapters/sqlite/freshness_test.go` which mixes `persistence` with `3` unlabeled `DescribeTable` entries).

### 5.1 Required splits: `unit` combined with `integration` or `persistence` in allowlist, `http/*`, and `application/*` packages (9 files)

| Group | File | Package | Label breakdown | Owning Task | Required action |
| --- | --- | --- | --- | --- | --- |
| Allowlist (`cmd/haeryong`) | `cmd/haeryong/doctor_test.go` | `./cmd/haeryong` | `integration`: 1, `unit`: 1 | `TASK-016-04` | Split into `doctor_unit_test.go` (closed allowlist spec `:110`) and `doctor_integration_test.go` (`:21`). |
| Allowlist (`cmd/haeryong`) | `cmd/haeryong/launchd_darwin_test.go` | `./cmd/haeryong` | `integration`: 7, `unit`: 3 | `TASK-016-04` | Split `3` `unit` specs (`:76`, `:161`, `:310`) into `launchd_darwin_unit_test.go` and `7` `integration` specs into `launchd_darwin_integration_test.go`. |
| Allowlist (`cmd/haeryong`) | `cmd/haeryong/source_cli_receipts_test.go` | `./cmd/haeryong` | `persistence`: 10, `unit`: 1 | `TASK-016-04` | Split `1` `unit` spec (`:290` `TestActualCLIExpectationSealWaitEndsOnlyOnOutcome`) into `source_cli_receipts_unit_test.go` and migrate/split the `10` `persistence` CLI receipt specs onto loopback `httptest` `integration`. |
| `internal/adapters/http/*` | `internal/adapters/http/auth/cockpit_test.go` | `./internal/adapters/http/auth` | `persistence`: 1, `unit`: 6 | `TASK-016-03` | Split `6` `unit` specs into `cockpit_unit_test.go` and migrate/relocate `1` `persistence` real-socket `OPTIONS *` spec (`:114`) out of `http/auth` (`tests/integration/http/`). |
| `internal/application/*` | `internal/application/import/questions_test.go` | `./internal/application/import` | `persistence`: 5, `unit`: 1 | `TASK-016-05` | Split `1` `unit` spec from `5` `persistence` specs; migrate Fake-testable question rules to `unit` and relocate real-DB specs to `tests/integration/application/` *(planned `TASK-016-05` target, not yet present on `HEAD`)* or `internal/adapters/sqlite`. |
| `internal/application/*` | `internal/application/import/references_test.go` | `./internal/application/import` | `persistence`: 1, `unit`: 3 | `TASK-016-05` | Split `3` `unit` specs from `1` `persistence` spec; migrate or relocate real-DB reference spec so `application/import` has zero SQLite deps. |
| `internal/application/*` | `internal/application/origins/ledger_test.go` | `./internal/application/origins` | `persistence`: 25, `unit`: 5 | `TASK-016-05` | Split into pure `unit` specs in `internal/application/origins/ledger_unit_test.go` *(planned `TASK-016-05` split of `ledger_test.go:51-115`; note `:68-72` currently calls `scratchBase()` + `NewManager(untouched, Faults{})` to assert bad inputs fail before creating `untouched`, so `TASK-016-05` ensures zero filesystem store fixtures remain in `unit` per `EPIC-016.md:46` and `decisions.md:617-621`)* and `25` `relocate-real-db` TempDir JSON origin-ledger specs (`ledger_test.go:117-649`) moved to `tests/integration/origins/` *(planned `TASK-016-05` allowlist target, retaining `Label("persistence")` through `TASK-016-05`)* before folding to `Label("integration")` in `TASK-016-06`. |
| `internal/application/*` | `internal/application/query/lifecycle_test.go` | `./internal/application/query` | `persistence`: 4, `unit`: 1 | `TASK-016-05` | Split `1` `unit` spec (`:40`) from `4` `persistence` specs; convert pure transition/precondition rules to `storagetest` `unit` and relocate real-DB atomic rollback/concurrency to `tests/integration/` or `sqlite`. |
| `internal/application/*` | `internal/application/query/review_test.go` | `./internal/application/query` | `persistence`: 4, `unit`: 1 | `TASK-016-05` | Split `1` `unit` spec (`:16`) from `4` `persistence` specs; convert pure transition/replay rules to `storagetest` `unit` and relocate real-DB rollback/concurrency to `tests/integration/` or `sqlite`. |

*(Verified zero mixed-label files containing `unit` in `internal/adapters/sqlite`, `internal/adapters/foundation`, or `internal/adapters/localcontrol`: each has only single-label `unit` files.)*

### 5.2 Other mixed-label Go files tracked for completeness (10 files)

| File | Package | Label breakdown | Owning Task | Disposition note |
| --- | --- | --- | --- | --- |
| `cmd/haeryong/drafts_test.go` | `./cmd/haeryong` | `integration`: 6, `persistence`: 2 | `TASK-016-04` | No `unit` specs (`integration` + `persistence`); migrate loopback-testable CLI draft specs (`:23`, `:189`) to `integration` (or fold remaining real-daemon spec in `TASK-016-06`). |
| `internal/adapters/ai/codex/driver_test.go` | `./internal/adapters/ai/codex` | `integration`: 26, `unit`: 4 | `none (keep)` | DB-free adapter (`unit` + `integration`, zero SQLite/foundation imports); passes Guard 2 and Guard 3 cleanly without requiring a split. |
| `internal/adapters/ai/codex/generation_test.go` | `./internal/adapters/ai/codex` | `integration`: 6, `unit`: 1 | `none (keep)` | DB-free adapter (`unit` + `integration`, zero SQLite/foundation imports); passes Guard 2 and Guard 3 cleanly. |
| `internal/adapters/ai/codex/question_test.go` | `./internal/adapters/ai/codex` | `integration`: 1, `unit`: 5 | `none (keep)` | DB-free adapter (`unit` + `integration`, zero SQLite/foundation imports); passes Guard 2 and Guard 3 cleanly. |
| `internal/adapters/ai/codex/recovery_test.go` | `./internal/adapters/ai/codex` | `integration`: 8, `unit`: 3 | `none (keep)` | DB-free adapter (`unit` + `integration`, zero SQLite/foundation imports); passes Guard 2 and Guard 3 cleanly. |
| `internal/adapters/clientstate/state_test.go` | `./internal/adapters/clientstate` | `integration`: 1, `unit`: 3 | `none (keep)` | DB-free caller state adapter (`unit` + `integration`, zero SQLite/foundation imports); passes Guard 2 and Guard 3 cleanly. |
| `internal/adapters/cockpit/listener_test.go` | `./internal/adapters/cockpit` | `integration`: 3, `unit`: 1 | `none (keep)` | DB-free UDS listener adapter (`unit` + `integration`, zero SQLite/foundation imports); passes Guard 2 and Guard 3 cleanly. |
| `internal/adapters/sqlite/freshness_test.go` | `./internal/adapters/sqlite` | `<unlabeled>`: 3, `persistence`: 21 | `TASK-016-05 / TASK-016-06` | Combines `persistence` specs with `3` accidentally `<unlabeled>` `Entry` rows inside `DescribeTable` at `:444` (`Entry` lines `:582`). Assign `Label("persistence")` in `TASK-016-05` and fold to `Label("integration")` in `TASK-016-06`. |
| `internal/adapters/sqlite/reference_events_test.go` | `./internal/adapters/sqlite` | `manual_references`: 1, `persistence`: 6 | `TASK-016-06` | Combines `6` `persistence` specs with `1` approved `manual_references` spec (`:443`). Fold `persistence -> integration` in `TASK-016-06`; retain `manual_references` intact. |
| `internal/application/import/search_corpus_test.go` | `./internal/application/import` | `manual_sc19`: 2, `persistence`: 2 | `TASK-016-05` | Combines `2` `persistence` specs with `2` approved `manual_sc19` specs (`:175`, `:190`). Relocate real-DB corpus specs out of `internal/application/import` into `tests/integration/knowledge` (or `sqlite`) so Guard 3 passes with zero SQLite deps in `application/import`, preserving `manual_sc19`. |

## 6. Proposed disposition map for all 20 Go `persistence` packages

Allowed disposition values: `keep`, `demote-to-unit`, `demote-to-integration`, `relocate-real-db`, `fold-to-integration`, `consolidate`, `remove-duplicate`.

**Intermediate green-gate rule (`TASK-016-03` through `TASK-016-05`):** Every `relocate-real-db` spec retains `Label("persistence")` in its new allowlisted location (`tests/integration/<domain>` or `internal/adapters/sqlite`) until `TASK-016-06` atomically folds all remaining `Label("persistence")` specs (both leaf and `Describe`-level containers) into `Label("integration")`.

| # | Go package | Baseline `persistence` specs (total) | Owning Task(s) | Primary disposition(s) | Concrete file/group plan & replacement-coverage pointers |
| ---: | --- | ---: | --- | --- | --- |
| 1 | `./cmd/haeryong` | 61 (110) | `TASK-016-04 / TASK-016-06` | `demote-to-integration` + `fold-to-integration` + `remove-duplicate` | `demote-to-integration`: move in-process/loopback CLI flag, journal, retry, receipt, and output-formatting specs (`drafts_test.go` `:23,189`, `source_cli_receipts_test.go` 10 specs, `source_cli_integration_test.go` 4, `source_cli_assessments_test.go` 1, `source_cli_observe_test.go` 1, `source_cli_workflow_test.go` 4, `search_authority_test.go` 1, `search_cli_integration_test.go` 1, `events_integration_test.go` 2, `generation_test.go` 7, `questions_test.go` 3, `receipt_recovery_test.go` 1, `workflow_grants_test.go` 2, `provider_status_integration_test.go` 8, `command_boundaries_integration_test.go` 4, `config_exposure_test.go` 3) onto loopback `httptest.Server` + fault-proxy `integration` (`--race`). `fold-to-integration` (retain `persistence` until `TASK-016-06`): genuine spawned-binary/daemon/lock/AI-OFF specs (`ai_off_daemon_test.go` 4 `S2AIOFF01..04`, `authoring_identity_test.go` 2, `listener_recovery_test.go` 1). `remove-duplicate`: only proven redundant copies after verifying exact counterparts in `internal/adapters/http/*` or `tests/e2e/test_headless.py`. Split mixed files (`doctor_test.go`, `launchd_darwin_test.go`, `source_cli_receipts_test.go`). |
| 2 | `./internal/adapters/client` | 1 (5) | `TASK-016-04` | `demote-to-integration` | `internal/adapters/client/events_test.go` (1 spec) currently imports `internal/adapters/foundation` only to serve an SSE stream; replace with loopback `httptest.Server` emitting SSE frames/resync cursors under `Label("integration")` (`--race`). Full real-daemon SSE resync remains covered by `tests/e2e/test_cockpit.py`. |
| 3 | `./internal/adapters/foundation` | 61 (62) | `TASK-016-05 / TASK-016-06` | `fold-to-integration` + `remove-duplicate` | Allowlist package owning filesystem/atomic-move/FIFO/permission/protected-copy/restore contracts (`copy_correction_test.go` 3, `copy_cr2_test.go` 15, `copy_cr3_test.go` 24, `copy_restore_fault_test.go` 2, `copy_retention_test.go` 5, `foundation_test.go` 8, `read_ownership_test.go` 2, `uploads_test.go` 2). Keep 100% of atomic-move, `0600`/`Nlink==1`, FIFO passive check, cross-profile overlap, `copy_retention_test.go` `T00905-P1, P3 (x2), P4, P5` backup retirement, and protected-restore switch-boundary specs; `remove-duplicate` only for verified identical overlap with `internal/adapters/sqlite/copy_*` or `application/query/copy_*`; `fold-to-integration` in `TASK-016-06`. `copy_context_refs_test.go` (1 `unit`) stays `unit`. |
| 4 | `./internal/adapters/http/auth` | 48 (74) | `TASK-016-03 / TASK-016-06` | `demote-to-integration` + `relocate-real-db` | Migrate `handler_test.go` (39 specs) and `provider_jobs_test.go` (8 specs) from `foundation.New`/`sqlite.New` to `storagetest` (`AuthMemory`) + `MemoryBytes` under `Label("integration")` (`--race`). Split `cockpit_test.go` (6 `unit` -> `cockpit_unit_test.go`; 1 `persistence` real-socket `OPTIONS *` audit spec `:114` -> `relocate-real-db` to `tests/integration/http/`). Zero SQLite/foundation deps remain in `http/auth`. |
| 5 | `./internal/adapters/http/configuration` | 3 (17) | `TASK-016-03` | `demote-to-integration` | Migrate `status_test.go` (3 specs, incl. `T5QSTATUS01`) from `foundation.New` to `storagetest` (`ConfigMemory`) under `Label("integration")` (`--race`), covering AI-disabled, fail-closed, and enabled status projections without SQLite. Real-DB config persistence remains covered in `internal/adapters/sqlite`. |
| 6 | `./internal/adapters/http/imports` | 20 (55) | `TASK-016-03 / TASK-016-06` | `demote-to-integration` + `relocate-real-db` | Migrate `boundary_test.go` (5), `drafts_decoupling_test.go` (1), `handler_test.go` (4), `io_fault_test.go` (2), `metadata_test.go` (4), `purposes_test.go` (2), and `replay_test.go` (1) onto `storagetest` (`ImportMemory`) + `MemoryBytes` under `Label("integration")` (`--race`). `relocate-real-db`: move `crossvolume_test.go` (1 spec emitting `HAERYONG_TASK004_CROSSVOLUME_REPORT` with `/Volumes/RootKernel` EXDEV layout, extracting test-only `newHTTPFixture` without exporting production symbols) to `tests/integration/http/` retaining `Label("persistence")` until `TASK-016-06`. |
| 7 | `./internal/adapters/http/renderer` | 19 (25) | `TASK-016-03 / TASK-016-06` | `demote-to-integration` + `relocate-real-db` | Migrate HTTP routing, `Origin`/CORS, Range/206, cookie isolation, and `private_ingress_regressions_test.go` (2 specs) + non-SQL specs in `handler_test.go` onto `storagetest` + `MemoryBytes` under `Label("integration")` (`--race`). `relocate-real-db`: move direct SQL `object_pins` assertions (`handler_test.go:523-526` and real-DB render-session pin lifetime specs) to `tests/integration/http/` retaining `Label("persistence")` until `TASK-016-06`. |
| 8 | `./internal/adapters/http/source` | 20 (50) | `TASK-016-03` | `demote-to-integration` | Migrate `capture_rework_http_test.go` (1), `capture_test.go` (5), `handler_test.go` (12), and `verification_request_test.go` (2) onto `storagetest` (`SourceMemory`) + `MemoryBytes` under `Label("integration")` (`--race`). Real SQLite capture durability and source-observation persistence remain covered in `internal/adapters/sqlite` and `tests/integration/application/` *(planned `TASK-016-05` target)*. |
| 9 | `./internal/adapters/http/v1` | 31 (82) | `TASK-016-03` | `demote-to-integration` | Migrate `annotations_test.go` (1), `boundary_test.go` (9), `handler_test.go` (7), `integrity_test.go` (1), `lifecycle_test.go` (1), `package_test.go` (6), `provider_test.go` (4), `review_test.go` (1), and `source_history_test.go` (1) onto `storagetest` (`QueryMemory`/`ReviewMemory`/`LifecycleMemory`) + `MemoryBytes` under `Label("integration")` (`--race`). Real SQLite query/FTS5/backlink persistence stays in `internal/adapters/sqlite`. |
| 10 | `./internal/adapters/localcontrol` | 9 (22) | `TASK-016-04 / TASK-016-06` | `demote-to-integration` + `relocate-real-db` | Exact 9-spec split: `demote-to-integration` (3 specs onto `storagetest` / loopback `httptest` under `Label("integration")`, `--race`): `authoring_guard_test.go:21` (`S2AuthoringGuard`), `bootstrap_test.go:20` (`TestBootstrapHMACBindsExactDecisionIntent`), and `workflow_grants_test.go:494` (`GGR09`). `relocate-real-db` (6 real-DB specs relocated to `tests/integration/foundation` retaining `Label("persistence")` until `TASK-016-06`): `workflow_grants_test.go:120` (`GGR05`), `:194` (`GGR06`), `:239` (`GGR07`), `:312` (`GGR01`), `:378` (`GGR02`), and `:438` (`GGR08`). Keep `cockpit_error_audit_test.go` (`5` `unit`) isolated. |
| 11 | `./internal/adapters/sqlite` | 412 (418) | `TASK-016-05 / TASK-016-06` | `fold-to-integration` + `remove-duplicate` (plus label fix for 3 unlabeled specs) | Primary SQLite allowlist owner (`412` `persistence` + `2` `manual_references` + `1` `unit` + **`3` unlabeled `Entry` rows inside `DescribeTable` at `:444`, lines `:582` in `freshness_test.go`**). Assign `Label("persistence")` to those `3` unlabeled entries in `TASK-016-05` -> `Label("integration")` in `TASK-016-06`. Preserve 100% of schema rev 1→31 migrations (`RF06`/`SC10`), WAL/crash boundaries, `object_pins`/GC races, FTS5/backlinks reverse-index contracts, `T00902-P1..P2`, `T00903_P1..P7`, `T00904_P1..P6`/`C10`, `T00905-P1..P5`, `E008INT01`, and `copy_stop_test.go` durability guards. `remove-duplicate` only for verified redundant duplicates across `sqlite` files; `fold-to-integration` all remaining `persistence` specs (including `Describe`-level containers) in `TASK-016-06`. Preserve `manual_references` (`reference_events_test.go:443`, `reference_matrix_test.go:205`) and `cockpit_error_audit_test.go` (`1` `unit`). |
| 12 | `./internal/application/auth` | 9 (18) | `TASK-016-05 / TASK-016-06` | `demote-to-unit` + `relocate-real-db` | Migrate `review_events_test.go` (2), `scope_routes_test.go` (5), `search_events_test.go` (1), and `source_events_test.go` (1) off `foundation.New` onto `storagetest` (`AuthMemory`) under `Label("unit")` (`--race`), relocating any spec asserting SQLite transaction/FK/event-epoch durability to `internal/adapters/sqlite` (`auth_test.go`). Zero SQLite/foundation deps remain in `application/auth`. |
| 13 | `./internal/application/import` | 205 (223) | `TASK-016-05 / TASK-016-06` | `demote-to-unit` + `relocate-real-db` | Split mixed files `questions_test.go` (5 pers / 1 unit) and `references_test.go` (1 pers / 3 unit). `demote-to-unit`: migrate pure business-rule, manifest/whitespace/purpose validation, draft/generation/question policy, receipt/idempotency, and authoring-state specs (`authoring_*`, `configuration_server_boundaries`, `context_refs`, `document_purpose`, `draft_preview_scope`, `drafts`, `generation_*`, `import_test` pure rules, `maintenance_*` policy, `metadata_whitespace`, `questions_*`, `scoped_*`, `upload_stats`) onto `storagetest` + `MemoryBytes` under `Label("unit")` (`--race`). `relocate-real-db`: move genuinely SQLite/concurrency/pin/crash specs (`lifecycle_race_test.go` 5, `contexts_test.go` 4 direct SQL `object_pins`, `authoring_faults_test.go` 4, `authoring_retention_test.go` 1, `questions_refusal_race_test.go` 1, `questions_retention_test.go` 3, `T806GEN01/02`/`T806LIVE51`/`T806C01PUB01/02`/`RACE01`/`SAT01..04` real-store composition, and `search_corpus_test.go` 2 pers + 2 `manual_sc19`) to `tests/integration/application/` *(planned `TASK-016-05` target)* / `tests/integration/knowledge` / `internal/adapters/sqlite` retaining `Label("persistence")` until `TASK-016-06` and preserving `manual_sc19`. |
| 14 | `./internal/application/origins` | 25 (35) | `TASK-016-05 / TASK-016-06` | `relocate-real-db` + `fold-to-integration` (`5` `unit` retained) | Honor `EPIC-016.md:46`, `decisions.md:617-621`, and `TASK-016-05.md:48` (real filesystem store contracts belong strictly to allowlisted packages): keep only pure `unit` specs in `internal/application/origins/ledger_unit_test.go` *(planned `TASK-016-05` split of `ledger_test.go:51-115`; note `:68-72` currently calls `scratchBase()` + `NewManager(untouched, Faults{})` to check rejection before filesystem creation, so `TASK-016-05` removes/refactors filesystem store fixtures from `unit`)*, and `relocate-real-db` all `25` TempDir JSON origin-ledger specs (`ledger_test.go:117-649`) into `tests/integration/origins/` *(planned `TASK-016-05` target, extracting any unexported test-helper dependency cleanly and retaining `Label("persistence")` through `TASK-016-05` until `TASK-016-06` folds `persistence -> integration`)*. |
| 15 | `./internal/application/query` | 244 (260) | `TASK-016-05 / TASK-016-06` | `demote-to-unit` + `relocate-real-db` + `remove-duplicate` | Split mixed files `lifecycle_test.go` (4 pers / 1 unit) and `review_test.go` (4 pers / 1 unit). `demote-to-unit`: migrate pure query projections, cursor pagination, evidence/assessment/review/annotation/lifecycle/purge/copy policy rules onto `storagetest` (`QueryMemory`/`ReviewMemory`/`LifecycleMemory`) under `Label("unit")` (`--race`). `relocate-real-db`: move genuinely SQLite/reopen/SQL-inspection specs (`provider_restore_availability_test.go` 9, `personal_test.go` 3 importing `modernc.org/sqlite`, `provider_lifecycle_test.go` 3, real SQLite rollback/concurrency assertions in `lifecycle_test.go`/`review_test.go`, and genuine real-DB copy/backup integration specs in `copies_test.go`/`copy_cr2_test.go`/`copy_cr3_test.go`/`copy_cr4_test.go`/`copy_export_test.go`) to `tests/integration/application/` *(planned `TASK-016-05` target)* or `internal/adapters/sqlite`. `remove-duplicate`: eliminate overlapping copy/backup specs only after confirming identical coverage in `internal/adapters/foundation/copy_cr2_test.go`, `internal/adapters/foundation/copy_cr3_test.go`, and `internal/adapters/sqlite/copy_*_test.go`. |
| 16 | `./internal/application/source` | 149 (173) | `TASK-016-05 / TASK-016-06` | `demote-to-unit` + `relocate-real-db` | `demote-to-unit`: migrate pure source-observation protocol, attribution, verification settlement, generation admission/body/context, and provider-transport policy specs (`observation_*`, `verification*`, `verify_more`, `generation_admission/body/context`, `provider_transport`, `purge_correction`, `capture_rework`/`capture_context_rework` policy) onto `storagetest` (`SourceMemory`) + fake GitReader + `MemoryBytes` under `Label("unit")` (`--race`). `relocate-real-db`: move genuine SQLite crash/reopen/sweep specs (`capture_crash_test.go` 1, `capture_lifetime_test.go` 1, `restart_sweep_test.go` 11, `provider_recovery_test.go` 1, `generation_pipeline_test.go` 4, and real-DB capture/observation SQLite specs in `capture_test.go`/`capture_extended_test.go`) to `tests/integration/application/` *(planned `TASK-016-05` target)* or `internal/adapters/sqlite` retaining `Label("persistence")` until `TASK-016-06`. |
| 17 | `./tests/integration/ai-workflows` | 18 (18) | `TASK-016-05 / TASK-016-06` | `fold-to-integration` + `remove-duplicate` | Allowlist real-SQLite composition suite (`ai_workflows_test.go` 15, `owned_guidance_test.go` 1 `T011SK01`, `purpose_authoring_test.go` 2 `T011WF01/02`). Keep `T011SK01`, `T011WF01/02`, and unique end-to-end saved-result continuation / cancellation / protected-restore workflows; `remove-duplicate` only verified overlaps with `internal/adapters/sqlite`; `fold-to-integration` in `TASK-016-06`. |
| 18 | `./tests/integration/foundation` | 11 (11) | `TASK-016-05 / TASK-016-06` | `fold-to-integration` | Allowlist real-SQLite/process-barrier suite (`crash_test.go` 4 emitting `HAERYONG_TASK006_CRASH_REPORT`, `daemon_test.go` 1 SIGKILL recovery, `pin_lifecycle_test.go` 3, `real_inputs_test.go` 1 emitting `HAERYONG_TASK006_REAL_INPUT_REPORT`, `retention_test.go` 2 `T00905-DAEMON-1..2`). Keep all 11 specs intact; `fold-to-integration` in `TASK-016-06`. |
| 19 | `./tests/integration/knowledge` | 3 (3) | `TASK-016-05 / TASK-016-06` | `fold-to-integration` | Allowlist two-project knowledge/evidence/reverse-index recovery composition suite (`knowledge_test.go` 3 specs). Keep intact (and co-locate relocated `manual_sc19` real-DB corpus specs if routed here in `TASK-016-05`); `fold-to-integration` in `TASK-016-06`. |
| 20 | `./tests/integration/owner-records` | 3 (3) | `TASK-016-05 / TASK-016-06` | `fold-to-integration` | Allowlist two-project owner-state/review/notes/lifecycle/export-reimport composition suite (`owner_records_test.go` 3 specs). Keep intact; `fold-to-integration` in `TASK-016-06`. |

*(Remaining `20` test-bearing Go packages from Section 2.1 carry zero `persistence` specs and have disposition **`keep`** in their current `Label("unit")` / `Label("integration")` layers, subject only to `TASK-016-06` three-tier structural guard checks.)*

## 7. Proposed disposition map for all 25 Python `tests/e2e` files (134 collected nodes)

Target post-`TASK-016-07` E2E layer: **~28–35 focused black-box happy-path and black-box-only cases** running against the `-race`-compiled `cmd/haeryong` binary under `-p xdist -n N --dist worksteal`, with two parallel canonical F12 cases and zero multi-minute natural wall-clock sleeps.

| # | E2E file | Baseline nodes | Target retained | Owning Task(s) | Disposition | Per-group disposition & explicit replacement-coverage pointers |
| ---: | --- | ---: | ---: | --- | --- | --- |
| 1 | `tests/e2e/test_ai_off_viewer.py` | 4 | 2 | `TASK-016-07` | `keep` (2) + `remove-duplicate` (2) | `keep`: `test_ai_off_default_startup_capabilities_status_zero_spawn_and_fail_closed_routes` (black-box default AI-OFF zero-spawn & fail-closed routes) and `test_ai_off_to_on_to_off_controlled_restart_roundtrip` (controlled `ai.enabled` restart toggle). `remove-duplicate` / `consolidate`: fold legacy-config compatibility and non-AI viewer flow into existing `cmd/haeryong/ai_off_daemon_test.go` (`S2AIOFF01..04`), `internal/application/configuration/ai_toggle_test.go` (`unit`), and retained reader/backup happy paths. |
| 2 | `tests/e2e/test_annotations.py` | 11 | 1 | `TASK-016-07` | `keep` (1) + `remove-duplicate` (10) | `keep`: `test_exact_notes_restart_new_versions_explicit_reattach_history_and_context_recovery` (core `C07`/`X19` E2E happy path across restart). `remove-duplicate`: all 10 non-retained nodes across 5 functions are mapped individually with exact `HEAD` Go specs in Section 7.1 (`internal/application/query/annotations_test.go`, `internal/adapters/http/v1/annotations_test.go`, `cmd/haeryong/revisit_cli_test.go`, plus `tests/contracts/test_annotation_contracts.py`; `TASK-016-04` adds `revisit show` CLI coverage). |
| 3 | `tests/e2e/test_authoring.py` | 2 | 1 | `TASK-016-07` | `keep` (1) + `consolidate` (1) | `keep`: `test_authoring_backup_restore_old_directory_handle_and_explicit_reopen` (black-box held `dir_fd`/cwd + SIGKILL/restore handle continuity + public authoring creation happy path). `consolidate`: replay/path-boundary/same-document authoring assertions covered by Go `internal/application/import/authoring_*_test.go`, `cmd/haeryong/authoring_identity_test.go`, and `tests/integration/ai-workflows/purpose_authoring_test.go`. |
| 4 | `tests/e2e/test_authoring_boundaries.py` | 3 | 0 | `TASK-016-07` | `remove-duplicate` (3) | Local CLI permissions/invalid intent, uninitialized profile non-mutation, and external-version/missing-root recovery classes are covered in Go `cmd/haeryong/authoring_test.go`, `cmd/haeryong/authoring_identity_test.go`, `internal/adapters/localcontrol/authoring_guard_test.go`, and `internal/application/import/authoring_errors_test.go` / `authoring_locality_test.go` / `authoring_reopen_test.go`. |
| 5 | `tests/e2e/test_authoring_recovery.py` | 1 | 0 | `TASK-016-07` | `remove-duplicate` (1) | Offline restart and remote wrong-profile refusal are covered by Go `internal/application/import/authoring_reopen_test.go` / `authoring_reconciliation_test.go` and `cmd/haeryong/authoring_identity_test.go` + `test_authoring.py` happy path. |
| 6 | `tests/e2e/test_authoring_selection.py` | 4 | 0 | `TASK-016-07` | `remove-duplicate` (4) | Parametrized `[release]`/`[submit]`/`[takeover]` explicit-work guards and open saved-precondition guard are covered by Go `internal/application/import/authoring_binding_test.go` (9 specs) and `authoring_observables_test.go` (9 specs) plus `tests/contracts/test_authoring_contracts.py`. |
| 7 | `tests/e2e/test_backlinks.py` | 1 | 1 | `TASK-016-07` | `keep` (1) | `keep`: `test_backlinks_BL_public_counts_HEAD_CLI_and_owner_rebuild` (single lean `C06` happy path, also used as standalone non-xdist `--junitxml` smoke target in `TASK-016-02`/`TASK-016-07`). |
| 8 | `tests/e2e/test_cockpit.py` | 10 | 4 | `TASK-016-02 / TASK-016-07` | `keep` (4 incl. opt-in Gul probe) + `consolidate` / `remove-duplicate` (6) | In `TASK-016-02`, migrate all renderer-pool/upstream/shell-origin ports (`9281–9292`) onto disjoint worker bands while keeping `:229-230` read-only Describe check on default config. In `TASK-016-07`: `keep` 4 cases: (1) `test_socket_ceiling_host_origin_and_passive_reads`, (2) `test_describe_exact_bytes_flags_and_no_ai`, (3) `test_socket_restart_context_restore_events_delivery_and_status`, and (4) `test_pinned_gul_reads_live_discovery` (opt-in live Gul consumer probe; Section 9.1). The 6 non-retained cases (`:113`, `:326`, `:345`, `:399`, `:497`, `:570`) are mapped case-by-case in Section 7.1 (`HEAD` HTTP/socket gaps on `principal/end`, socket `shell_origins` refusal, and dual live `hyr_view_*` cookies must be closed in Go under `TASK-016-03` before `TASK-016-07` removal). |
| 9 | `tests/e2e/test_copies.py` | 5 | 1 | `TASK-016-02 / TASK-016-07` | `keep` (1) + `consolidate` (1 F12) + `remove-duplicate` (3) | In `TASK-016-02`, migrate `:45-46` renderer-pool/upstream ports to worker band. In `TASK-016-07`: `keep` `test_local_backup_status_replay_corruption_and_protected_restore` (black-box backup/corruption/protected-restore `M09`/`M13`/`M20` happy path); `consolidate` `test_canonical_f12_export_streams_complete_inventory_without_old_limits` (incl. `:214` receipt-replay equality) into `test_f12.py` F12 Case 1 (eliminating 3rd standalone F12 import); `remove-duplicate` the remaining 3 export/receipt/plan-freeze cases covered by Go `internal/adapters/foundation/copy_cr2_test.go` (15), `copy_cr3_test.go` (24), `copy_correction_test.go` (3), and `internal/application/query/copy_export_test.go` (6) + `tests/contracts/test_copy_contracts.py`. |
| 10 | `tests/e2e/test_document_purpose.py` | 1 | 1 | `TASK-016-07` | `keep` (1) | `keep`: `test_document_purpose_public_cli_import_revision_restart_and_invalid_input` (single lean purpose metadata import/revision/restart E2E happy path; contract/edge matrix covered in `tests/contracts/test_document_purpose_contracts.py` 47 cases and `internal/application/import/document_purpose_test.go`). |
| 11 | `tests/e2e/test_f12.py` | 2 | 2 | `TASK-016-02 / TASK-016-07` | `keep` + `consolidate` (2 parallel canonical F12 cases) | In `TASK-016-02`, switch `SC20` (`:135`) and `RF07-F12` (`:138`) from `record_testsuite_property` to controlled `write_json` (`O_EXCL`) reports (`HAERYONG_SC20_REPORT`, `HAERYONG_RF07_F12_REPORT`). In `TASK-016-07`: **F12 Case 1** (`test_canonical_f12_response_loss_resume_cursor_range_download_and_restart`) absorbs `test_copies.py:214` export + receipt-replay parity AND `test_owner_records.py:144-181` `populated()` + `SIGKILL` interrupted backup + protected recovery equality on the same imported F12 version, emitting `HAERYONG_TASK005_WORKLOAD_REPORT`, `HAERYONG_SC20_REPORT`, `HAERYONG_RF07_F12_REPORT`; **F12 Case 2** (`test_canonical_f12_streamed_http_import_checkpoint_and_restart`) runs in parallel on a separate xdist worker preserving `"Canonical F12 through actual public HTTP"` and `HAERYONG_TASK004_WORKLOAD_REPORT`. |
| 12 | `tests/e2e/test_headless.py` | 48 | 5 | `TASK-016-07` | `keep` (5) + `remove-duplicate` (43) | `keep` 5 black-box/happy-path cases: (1) `test_bootstrap_remembered_session_stop_restart_and_all_revoked_recovery` (`M10`/`M17`/`X03`/`X04`, plus shell-asset & `AQUARIUM_CONTEXT` scrubbing absorption in `TASK-016-07` per Section 9.4), (2) `test_signal_shutdown_crash_recovery_and_missing_storage_never_create_substitute`, (3) `test_import_query_retry_exact_files_and_restart`, (4) `test_lost_acknowledgement_recovers_original_dispatch_once[final]`, and (5) `test_configuration_runtime_restart_and_protected_connect`. All 43 non-retained nodes across 17 functions are mapped node-by-node in Section 7.1 (`HEAD` CLI/HTTP gaps on flag/port/auth-pair/auth-connect/grant/service/config-loss checks must be covered in Go under `TASK-016-03`/`04` before `TASK-016-07` removal). |
| 13 | `tests/e2e/test_lifecycle.py` | 4 | 1 | `TASK-016-07` | `keep` (1) + `remove-duplicate` (3) | `keep`: `test_lifecycle_real_archive_trash_restore_preserves_exact_records_links_assets_and_restart` (`C09` happy path across restart). `remove-duplicate` 3 confirmation/impact-pagination/note-preservation matrix cases covered by Go `internal/application/query/lifecycle_test.go` (real-DB subset relocated in `TASK-016-05` to `tests/integration/application/` *(planned target)* or `internal/adapters/sqlite`), `internal/adapters/http/v1/lifecycle_test.go`, `internal/adapters/sqlite/lifecycle_migration_test.go`, and `tests/contracts/test_lifecycle_contracts.py`. |
| 14 | `tests/e2e/test_maintenance_workflow.py` | 7 | 2 | `TASK-016-07` | `keep` (2 fast public roundtrips) + `consolidate` / `remove-duplicate` (5, retiring `T00902` 122s+ wall-clock sleep) | Per 2026-12-05 owner amendment (option a), retire the `due + 122s` wall-clock sleep (`193.7s`) in `test_maintenance_T00902_scheduler_daemon_restart_coalesce_and_cli` (`FakeClock` Go coverage inventoried in Section 9.3, to be re-verified in `TASK-016-07`). `keep` 2 lean public E2E roundtrips: (1) consolidated `T00806`/`T00901`/`T00902` public schedule/policy/retention config + CLI roundtrip + fixed-roster restart (zero multi-minute sleep), and (2) consolidated `T00903`/`T00904`/`T00905` controlled-runner budget/restriction/retention status & CLI guard roundtrip. Deep scheduler, quota, restriction, and retention matrices remain covered by Go `internal/application/scan/*`, `internal/application/retention/*`, `internal/adapters/sqlite/{scan_test.go,retention_test.go}`, `internal/adapters/foundation/copy_retention_test.go`, and `tests/integration/foundation/retention_test.go`. |
| 15 | `tests/e2e/test_managed_sources.py` | 1 | 1 | `TASK-016-07` | `keep` (1) | `keep`: `test_managed_sources_SCAP19_remembered_capture_cli_exact_offline_scope_and_partial_history` (single lean `R05`/`R21`/`M19`/`X14`/`X15` managed-source CLI + offline capture happy path). |
| 16 | `tests/e2e/test_owner_records.py` | 8 | 2 | `TASK-016-07` | `keep` (2) + `consolidate` (1 F12) + `remove-duplicate` (5) | `keep`: (1) `test_owner_records_two_projects_successors_restart_recovery_and_portable_metadata` (two-project owner-state happy path across restart/export) and (2) `test_owner_records_multi_device_reconciliation_passive_idle_and_receipt_separation` (`M18` multi-device reconciliation). `consolidate`: fold `test_owner_records_actual_interrupted_backup_retains_same_acceptance_and_records` (`populated()` + `SIGKILL` interrupted backup + protected recovery equality, eliminating 4th standalone F12 import) into `test_f12.py` F12 Case 1. `remove-duplicate`: 2 parametrized note-loss (`[before]`/`[after]`) and 3 parametrized lifecycle-winner (`[restore]`/`[purge]`/`[competing]`) cases covered by Go `tests/integration/owner-records/owner_records_test.go`, `internal/adapters/sqlite/{annotation_migration,lifecycle_migration,purge_migration,purge_finding_decisions}_test.go`, and `internal/application/query/{annotations,lifecycle,purge}_test.go` (real-DB behavioral subset relocated in `TASK-016-05` to `tests/integration/application/` *(planned target)* or `internal/adapters/sqlite`). |
| 17 | `tests/e2e/test_purge.py` | 4 | 1 | `TASK-016-07` | `keep` (1) + `remove-duplicate` (3) | `keep`: `test_purge_minimal_history_shared_bytes_source_identity_and_restart` (`C09`/`M13`/`X10` manual purge + shared bytes + restart happy path). `remove-duplicate`: restore-race, live-I/O retry, and abandon-before-cleanup edge cases covered by Go `internal/adapters/sqlite/{purge_migration,purge_finding_decisions}_test.go`, `internal/application/query/{purge,purge_correction}_test.go` (real-DB subset relocated in `TASK-016-05`), and `tests/integration/foundation/pin_lifecycle_test.go`. |
| 18 | `tests/e2e/test_purpose_authoring.py` | 1 | 1 | `TASK-016-07` | `keep` (1) | `keep`: `test_authoring_purpose_revisions_preserve_prior_records_and_reconcile_publish_ack` (single lean `EPIC-011` public signed CLI/HTTP authoring + lost Publish ack E2E happy path). |
| 19 | `tests/e2e/test_purpose_discovery.py` | 1 | 1 | `TASK-016-07` | `keep` (1) | `keep`: `test_purpose_discovery_public_composition_history_and_transport_parity` (single lean `EPIC-011` CLI/HTTP purpose discovery & rename parity E2E happy path). |
| 20 | `tests/e2e/test_references.py` | 2 | 1 | `TASK-016-07` | `keep` (1) + `remove-duplicate` (1) | `keep`: `test_references_RF02_RF06_public_import_restart_and_stable_derived_identity` (`C05` pinned references happy path across restart). `remove-duplicate`: `test_T5_seeded_personal_rows_survive_successor_import_and_exact_old_navigation` covered by `tests/integration/owner-records`, `tests/integration/knowledge`, `internal/adapters/sqlite/references_test.go`, and `test_owner_records.py`. |
| 21 | `tests/e2e/test_review.py` | 3 | 1 | `TASK-016-07` | `keep` (1) + `remove-duplicate` (2) | `keep`: `test_review_directory_versions_history_CLI_and_stale_concurrent_state` (`C08` personal review happy path + CLI + stale precondition). `remove-duplicate`: `X11` replay/lost-ack and `C1` individual preconditions covered by Go `internal/application/query/review_test.go`, `internal/adapters/http/v1/review_test.go`, `cmd/haeryong/review_cli_recovery_test.go`, and `tests/contracts/test_review_contracts.py`. |
| 22 | `tests/e2e/test_scans.py` | 4 | 1 | `TASK-016-07` | `keep` (1) + `remove-duplicate` (3) | `keep`: `test_scans_T00801_managed_files_captures_and_crash_restart_recovery` (`M01`/`M02`/`M06` black-box scan + SIGKILL/crash restart recovery). The 3 non-retained nodes (`:43`, `:432`, `:525`) are mapped individually in Section 7.1 (with `TASK-016-04`/`05` closing minor CLI response-loss and full-scope AI-enabled-no-provider Go gaps before `TASK-016-07` removal). |
| 23 | `tests/e2e/test_search.py` | 3 | 2 | `TASK-016-02 / TASK-016-07` | `keep` (2 incl. `SC16` report) + `remove-duplicate` (1) | In `TASK-016-02`, switch `SC16` (`:143`) from `record_testsuite_property` to controlled `write_json` (`O_EXCL`) report `HAERYONG_SC16_REPORT`. In `TASK-016-07`: `keep` `test_search_SC08_public_cli_errors_head_literals_and_pagination` (`C03`/`X09` Korean/code public search happy path) and `test_search_SC16_independent_large_unique_boundaries_and_terminal_tail` (retaining `HAERYONG_SC16_REPORT`). `remove-duplicate`: `SC02` max expanded boundary covered by Go `internal/adapters/sqlite/search_*_test.go`, `internal/application/search/*_test.go`, and `internal/adapters/http/v1/search_test.go`. |
| 24 | `tests/e2e/test_search_jobs.py` | 3 | 1 | `TASK-016-07` | `keep` (1) + `remove-duplicate` (2) | `keep`: `test_search_jobs_public_progress_restart_and_original_bytes` (black-box background indexing progress + restart + original byte preservation). `remove-duplicate`: spool-failure and stop-during-indexing edge cases covered by Go `internal/adapters/sqlite/{search_worker,search_admission,search_generation,jobs_uploads}_test.go` and `tests/integration/foundation/crash_test.go`. |
| 25 | `tests/e2e/test_stage_c_unattended.py` | 1 | 1 | `TASK-016-02 / TASK-016-07` | `consolidate` (1 fast Stage C recovery roundtrip without multi-minute wall-clock sleeps) | In `TASK-016-02`, migrate `:319-320` renderer-pool/upstream ports to worker band. In `TASK-016-07`, per 2026-12-05 owner amendment (option a), retire the natural wall-clock `interval_seconds: 60` + `trash: "75s"` + dead-daemon `tightened_max_run_seconds` sleeps (`:526-908`, covered deterministically by Go `FakeClock` specs in Section 9.3), retaining a fast black-box Stage C unattended older-backup protected-restore + `SIGKILL` recovery + no-repeat reconciliation roundtrip (`M06`/`M09`/`M12`/`M20`/`X06`/`X13`). Historical `docs/testing/unattended-operation.md` stays untouched. |
| **Total (25 files)** | **All `tests/e2e/*.py`** | **134** | **34** | **`TASK-016-02` / `TASK-016-07`** | **~34 target retained (within 28–35 target band)** | **134 baseline nodes mapped to target dispositions; semantic equivalence and ambient `AQUARIUM_CONTEXT` E2E coverage (Section 9.4) must be verified case-by-case before `TASK-016-07` deletion** |

*(Remaining `16` non-E2E Python files from Section 2.2 — `tests/unit/*.py` (`3` files, `137` nodes), `tests/contracts/*.py` (`12` files, `133` nodes), and `docs/testing/test_validate_docs.py` (`1` file, `13` nodes; `283` total non-E2E Python nodes) — carry disposition **`keep`**, subject only to `TASK-016-02`/`TASK-016-06` orchestration-test updates (`test_orchestration.py`). For the `38` non-Section-7.1 E2E removals/consolidations (`134` baseline − `34` retained − `62` mapped in Section 7.1), `TASK-016-07` verifies case-by-case replacement before deleting any E2E node.)*

### 7.1 Exact per-case `remove-duplicate` / `consolidate` replacement map (`test_headless.py`, `test_cockpit.py`, `test_annotations.py`, `test_scans.py`)

Every non-retained node below was inspected directly on baseline `HEAD`. Where `HEAD` Go suites cover only part of a scheduled `remove-duplicate` E2E node, every missing CLI, transfer, HTTP, or scan edge check is explicitly flagged as a closure prerequisite propagated into `TASK-016-03.md`–`TASK-016-05.md` and gated in `TASK-016-07.md` before `TASK-016-07` may delete that E2E node.

#### `tests/e2e/test_headless.py` (43 non-retained nodes across 17 functions)

| E2E test (`file:line`) | Nodes | Verified Go `HEAD` coverage (`file:line` & spec string) | Exact scope / `HEAD` gap prerequisite |
| --- | ---: | --- | --- |
| `test_daemon_serves_committed_shell_assets_without_dev_server` (`tests/e2e/test_headless.py:36`) | 1 | `internal/adapters/http/auth/handler_test.go:321` (`It("TestTrustedShellContainsNoPrivateAuthority", ...)`); `internal/adapters/http/auth/handler_test.go:348` (`It("TestShellServesCompiledAppOnRegistryRoutesWithDefaultsInjection", ...)`); `internal/webassets/webassets_test.go:163` (`It("TestCommittedWebAssetsMatchManifestAndFrontendInputs", ...)`) | Go covers `/`, `/assets/*`, `no-store`, `id="root"`, `haeryong-session-defaults`, `404` traversal, `bundleForbidden`, and frontend drift. `HEAD` HTTP gap (`TASK-016-03`): literal `script-src 'self'` / `style-src 'self'` CSP header check, absence of `@vite` / `localhost:5173`, and JS asset `Content-Type` header (`test_headless.py:41-54`). |
| `test_init_is_explicit_alias_excludes_writer_and_stop_releases_it` (`tests/e2e/test_headless.py:101`) | 1 | `internal/application/service/lifecycle_test.go:65` (`It("TestStorageReadinessAndShutdownOwnership", ...)`); `internal/application/service/lifecycle_test.go:135` (`It("TestStorageFailureDoesNotAdvertiseOrRetainLock", ...)`); `internal/application/service/lifecycle_test.go:153` (`It("validates process ownership under the writer lock before any startup writes", ...)`) | Go covers `ErrLocked`, `runtime/endpoint.json` ordering, and stop release. `HEAD` CLI gap (`TASK-016-04`): CLI `daemon run` on uninitialized profile (`exit 5`, non-creation), CLI `init` on already-initialized profile (`exit 5`), and CLI `daemon run --data-dir <symlink-alias>` (`exit 4`). |
| `test_listener_collision_and_public_health_do_not_publish_private_metadata` (`tests/e2e/test_headless.py:124`) | 1 | `cmd/haeryong/listener_recovery_test.go:14` (`It("TestOccupiedListenerProvidesExplicitRecoveryWithoutTakingOver", ...)`) | Go covers `daemon run --port <occupied>` `exit 4` `CONFLICT`. `HEAD` CLI/HTTP gap (`TASK-016-03`/`04`): `!endpoint.json` after collision, `GET /health/live` -> `200 {"live":true}\n`, and subsequent `haeryong status`. |
| `test_command_flags_cannot_silently_change_or_ignore_intent` (`tests/e2e/test_headless.py:168-179`, `args0..7`) | 8 | Partial (`args1`, `args2` only): `cmd/haeryong/reference_cli_test.go:17` (`It("RF08 admits only exact feature flags and encodes reference IDs once", ...)`, covering `references list --operation-id` and `references resolve --region` at `:31`) | `HEAD` CLI gap for `6/8` rows (`args0`, `args3`–`args7`, `TASK-016-04`): `events --metadata`, `files download --directory`, `auth sessions list --project`, `package validate --base-version`, `config show --expected-config-revision`, and `config plan --scope library --project`. |
| `test_port_boundaries_and_warnings` (`tests/e2e/test_headless.py:182-193`) | 13 | Partial (port bounds only): `internal/application/service/lifecycle_test.go:236` (`It("TestRunnerPortBoundaries", ...)`); `internal/adapters/localcontrol/control_test.go:90` (`It("TestLocalEndpointPortBoundaries", ...)`) | `HEAD` CLI gap (`TASK-016-04`): CLI `--port` flag parsing (`0`, `-1`, `random`, `1..65536`) and `"outside preferred range 9000..9999"` stderr warning from `cmd/haeryong/main.go:598`. |
| `test_unsupported_capabilities_fail_honestly` (`tests/e2e/test_headless.py:196-201`) | 2 | *(none on `HEAD`)* | `HEAD` CLI gap (`TASK-016-04`): `haeryong auth pair` (`exit 5`) and `haeryong init --endpoint ...` (`exit 2`). |
| `test_os_service_commands_use_platform_and_profile_preconditions` (`tests/e2e/test_headless.py:204-221`) | 3 | Partial (mocked `launchdProfile` only): `cmd/haeryong/launchd_darwin_test.go:29` (`It("installs a fresh private plist when the GUI domain is explicitly absent", ...)`); `:76` (`It("reports a missing installation as a conflict in a present GUI domain", ...)`); `:97` (`DescribeTable("checks only the optional reinstall overrides for flag-like profile names", ...)`) | `HEAD` CLI gap (`TASK-016-04`): `haeryong service install/start/uninstall` on uninitialized profile (`exit 4`) and non-Darwin fallback (`exit 5` `"OS service management is unavailable"`). |
| `test_workflow_grant_missing_action_fails_with_invalid_input` (`tests/e2e/test_headless.py:224-226`) | 1 | *(none on `HEAD`; `cmd/haeryong/workflow_grants_test.go:21,101` invoke `auth grant create` / `revoke`)* | `HEAD` CLI gap (`TASK-016-04`): bare `haeryong auth grant` (`exit 2` `INVALID_INPUT`). |
| `test_sessions_natural_revocation_and_custom_selected_credential` (`tests/e2e/test_headless.py:258-269`) | 1 | `internal/adapters/http/auth/handler_test.go:1161` (`It("TestSessionValidatorsTrackTouchRevocationAndDerivedExpiry", ...)`); `internal/adapters/http/auth/handler_test.go:209` (`It("TestProductionPairingDecisionCASAndAuthFirstReplay", ...)`) | Go HTTP covers `/api/v1/sessions` and `DELETE /api/v1/sessions/{id}` -> `204`/`401`. `HEAD` CLI gap (`TASK-016-04`): CLI `auth sessions list`, `auth sessions revoke`, and `auth connect --endpoint ... --no-input` credential preservation. |
| `test_protected_cli_connect_requires_approval_and_reuses_its_selected_credential` (`tests/e2e/test_headless.py:272-289`) | 1 | `internal/adapters/http/auth/handler_test.go:209` (`It("TestProductionPairingDecisionCASAndAuthFirstReplay", ...)`); `:276` (`It("TestProductionSingleUsePollAndRevokedActiveStream", ...)`); `internal/adapters/localcontrol/bootstrap_test.go:20` (`It("TestBootstrapHMACBindsExactDecisionIntent", ...)`) | `HEAD` CLI gap (`TASK-016-04`): direct spec for CLI `auth connect` (`pending`/`approved`/`--no-input`/zero raw-token leak; `cmd/haeryong/auth_integration_test.go:43` only runs `auth pairings` + `auth approve` in helper). |
| `test_lost_acknowledgement_recovers_original_dispatch_once` (`tests/e2e/test_headless.py:292-332`, 4 non-retained phases: `create`, `complete`, `metadata_create`, `metadata_complete`) | 4 | `tests/integration/foundation/crash_test.go:326` (`It("TestProcessKillReceiptReservationAndCommittedAcceptanceReplay", ...)`); `internal/adapters/http/imports/replay_test.go:13` (`It("TestActualHTTPResponseLossReplaysOriginalImportWithoutDuplicatePublication", ...)`); `internal/adapters/http/imports/metadata_test.go:24` (`It("TestActualHTTPMetadataReferenceAndInlineBytesShareReplayIdentity", ...)`); `internal/adapters/sqlite/jobs_uploads_test.go:193` (`It("TestUploadCheckpointCoalescingCancellationAbandonment", ...)`); `cmd/haeryong/source_cli_integration_test.go:479` (`It("TestActualCLIExpectationInterruptedAfterCreateResumesSameUpload", ...)`); `:514` (`It("TestActualCLIExpectationInterruptedBeforeFinalPostReplaysConsumerKey", ...)`) | Covers HTTP `imports` response loss, `Complete` kill recovery, and CLI upload create/complete/final-POST recovery on `evidence verify` only. `HEAD` CLI gap (`TASK-016-04`): `haeryong import` HTTP response drop on `POST /api/v1/uploads` and `POST /api/v1/uploads/{id}/complete` for result and metadata uploads (plus kept `[final]` phase in E2E). |
| `test_retained_manifest_prefix_cannot_publish_and_original_snapshot_recovers` (`tests/e2e/test_headless.py:335-361`) | 1 | Partial (store layer only): `internal/adapters/clientstate/state_test.go:17` (`It("TestSnapshotManifestRejectsCompleteRecordPrefix", ...)`) | `clientstate/state_test.go:17` covers truncating `snapshots/<id>/entries.jsonl` to a complete prefix, `importer.ErrInputChanged`, restoring bytes, and recovering `Store.Entries`. `HEAD` CLI gap (`TASK-016-04`, `test_headless.py:352-361`): CLI `haeryong import` `exit 4`, journal `dispatch_phase`, server `GET /api/v1/operations/{key}` `404`, and retry reusing same `create`/`complete_operation_id`. |
| `test_pretransfer_base_survives_competing_publication_and_retry` (`tests/e2e/test_headless.py:364-409`) | 1 | Partial (server import service only): `internal/application/import/import_test.go:1112` (`It("TestActualCompetingPublicationAndOnceCapturedBasePreserveReplay", ...)`) | `import_test.go:1112` covers server-side competing publication rejecting explicit stale base (`ErrVersionConflict`) and preserving omitted captured `base_version_id`; `internal/application/transfer/` currently has `0` `*_test.go` files on `HEAD`. `HEAD` CLI/transfer gap (`TASK-016-04`, `test_headless.py:402-403`): client-side journal `base_version_id` capture and retry without re-capturing competing version. |
| `test_small_archive_response_loss_restart_and_captured_resume` (`tests/e2e/test_headless.py:412-440`) | 1 | `internal/adapters/http/imports/handler_test.go:480` (`It("TestActualUploadChunkIdentityResumeAndPolicy", ...)`); `:514` (`It("TestActualZIPAndSingleFileTypedEntries", ...)`); `internal/adapters/foundation/uploads_test.go:22` (`It("TestDurableRangeLedgerInterruptionResumeAndNaturalIdentity", ...)`); `tests/integration/foundation/crash_test.go:277` (`It("TestProcessKillFileBoundariesNeverAcknowledgeNondurableInput", ...)`) | Covers ZIP entry preservation, range ledger durability, and chunk resume (plus kept E2E `[final]` upload resume and `test_f12.py`). |
| `test_configuration_plan_keeps_original_file_and_revision_after_response_loss` (`tests/e2e/test_headless.py:505-529`, `False`/`True`) | 2 | `internal/application/import/configuration_server_boundaries_test.go:31` (`It("TestConfigurationPlanCannotUseFutureRevisionToApproveStaleSnapshot", ...)`); `cmd/haeryong/receipt_recovery_test.go:36` (`It("TestActualCLIRecoveryDistinguishesPendingReconcilingAndCommitted", ...)`); `cmd/haeryong/command_boundaries_integration_test.go:103` (`It("TestActualCLIConfigurationPostcommitExpiryRetainsPendingUntilOriginalOutcome", ...)`) | Covers snapshot revision check and pending CLI receipt recovery after lost output / unlinking input (`receipt_recovery_test.go:111`); `TASK-016-04` should add loopback `config plan` HTTP response-loss coverage (`explicit=false/true`). |
| `test_configuration_natural_commit_replays_lost_acknowledgement` (`tests/e2e/test_headless.py:532-544`) | 1 | `internal/application/import/configuration_test.go:18` (`It("TestActualConfigurationPlanNaturalReplayAliasAndRollback", ...)`); `cmd/haeryong/config_exposure_test.go:148` (`It("TestConfigurationExposureLegacyCompletedNaturalAndAliasReceiptsReplayExactly", ...)`); `internal/adapters/http/configuration/status_test.go:264` (`It("T1S1AICTRL01 configuration plan commit restart replay legacy and HTTP ai toggle", ...)`); `internal/adapters/http/v1/handler_test.go:746` (`It("TestPolicyCommitDurableBeforePostCommitGuard503And401ReconcileViaOperationReceipt", ...)`) | Covers natural/alias commit replay returning the stored `200` receipt without re-applying (`config_revision == base + 1`). |
| `test_other_owner_discovers_and_resumes_arbitrary_confirmed_ranges` (`tests/e2e/test_headless.py:547-585`) | 1 | `internal/adapters/http/imports/boundary_test.go:96` (`It("TestOwnerDiscoversAndAbandonsAfterOriginatingSessionRevocation", ...)`); `internal/adapters/http/imports/handler_test.go:480` (`It("TestActualUploadChunkIdentityResumeAndPolicy", ...)`); `internal/adapters/foundation/uploads_test.go:22` (`It("TestDurableRangeLedgerInterruptionResumeAndNaturalIdentity", ...)`) | Covers second-owner `?unadopted=true` discovery after originating session revocation and range checkpoint resume; `TASK-016-04` adds CLI `uploads list --unadopted` / `uploads show` / `uploads resume` non-contiguous offset + pre-`PUT` conflict check if not retained in E2E. |

#### `tests/e2e/test_cockpit.py` (6 non-retained nodes)

| E2E test (`file:line`) | Verified Go `HEAD` coverage (`file:line` & spec string) | Exact scope / `HEAD` gap prerequisite |
| --- | --- | --- |
| `test_socket_read_precondition_write_receipt_and_resumed_event_parity` (`tests/e2e/test_cockpit.py:113`) | Partial (handler/package layer only): `internal/adapters/http/auth/cockpit_test.go:51` (`It("T-014-02-03 and -06 audit by server request ID before dispatch and isolate I2 authority", ...)`); `:176` (`It("T-014-02-07 reports the old epoch even when the sequence exceeds the restored head", ...)`); `internal/application/auth/cockpit_test.go:41` (`It("T-014-02-04 denies accepted and reconciling receipts before considering the stored response", ...)`); `internal/application/query/review_test.go:46` (`It("Review T-005-01-01..03 and X11 atomic personal history", ...)`); `internal/application/import/contexts_test.go:73` (`It("TestContextsDirectUploadReplayScopeAndLifecycle", ...)`); `:229` (`It("TestContextsHTTPAdapterQueryDiscipline", ...)`) | Covers cockpit ceiling/auth, Review CAS/receipts, and direct context query fingerprint + `409`; retained `test_cockpit.py:609-693` covers only single inline annotation restart replay. `HEAD` HTTP/cockpit gap (`TASK-016-03`, `test_cockpit.py:151-170`, absent from both Go tests and `tests/contracts/`): cross-transport bidirectional `socket-first`/`TCP-first` same-key `201` replay and `/api/v1/operations/{key}` `original_status == 201` / `409 OPERATION_CONFLICT`. |
| `test_principal_end_rejects_loopback_tcp_bearer` (`tests/e2e/test_cockpit.py:326`) | `internal/application/render/cockpit_test.go:19` (`It("fences earlier and later principal opens for a full 35-minute window", ...)`) | Unit covers `endPrincipal`/`ReasonPrincipalEnded` (`render_principal_ended`). `HEAD` HTTP/cockpit gap (`TASK-016-03`): HTTP handler test hitting `POST /aquarium/v1/render/principal/end` over TCP bearer (`403`) and missing/invalid/duplicate `Aquarium-Principal-Ref` headers (`400`) (`tests/contracts/test_cockpit_contract.py:244` asserts manifest `request_headers` metadata only, not HTTP `400` handler behavior). |
| `test_shell_registry_local_authority_plan_commit_and_receipt_replays` (`tests/e2e/test_cockpit.py:345`) | `internal/application/configuration/shell_origins_test.go:13` (`It("keeps unreadable renderer ownership out of default startup and unrelated configuration changes", ...)`); `:42` (`It("validates closed shell-origin registration in both collision directions", ...)`); `:99` (`It("retains explicit default local port when normalizing shell registration", ...)`); `internal/application/auth/cockpit_test.go:41` (`It("T-014-02-04 denies accepted and reconciling receipts before considering the stored response", ...)`) | Unit covers `shell_origins` validation/normalization and cockpit receipt denial. `HEAD` HTTP/cockpit gap (`TASK-016-03`): `POST /api/v1/configuration/plans` + `commit` containing `shell_origins` over cockpit handler (`403` local-only refusal, zero receipt/event leak) vs TCP owner bearer (`200`). |
| `test_external_open_admission_receipts_and_principal_fence` (`tests/e2e/test_cockpit.py:399`) | Partial (application & renderer layers): `internal/application/render/cockpit_test.go:232` (`It("checks the current socket shell before ownership and preserves remote route refusal on Renew", ...)`); `:19` (`It("fences earlier and later principal opens for a full 35-minute window", ...)`); `internal/adapters/http/renderer/handler_test.go:552` (`It("rejects hidden delivery renewal without logging out its valid owner and keeps closed sessions terminal", ...)`); `:625` (`It("validates empty render control and operation key before constructing a renderer or creating state", ...)`); `:830` (`It("supports mapped private HTTPS renderer lifecycle, normalized browser origins, receipt preconditions and revocation", ...)`) | Covers `shell_origin_unregistered`, `shell_origin_scope_mismatch`, `render_principal_ended`, `render_session_closed`, and renewal/close lifecycle. `HEAD` HTTP/cockpit gap (`TASK-016-03`, `test_cockpit.py:413-414`, absent from both Go tests and `tests/contracts/`): raw `Aquarium-Shell-Origin` header `400` rejection (`/evil` path suffix and duplicate header values). |
| `test_describe_projects_active_mapping_and_sticky_ledger_without_allowlisting_renderer` (`tests/e2e/test_cockpit.py:497`) | `internal/application/render/cockpit_test.go:264` (`It("omits a mismatched sticky upstream from Describe and refuses it before remote reservation", ...)`); `internal/application/configuration/renderer_pool_test.go:27-144`; `internal/application/configuration/renderer_ingress_test.go:8,29,40`; `internal/application/origins/ledger_test.go:542` (`It("reserves outside-pool preferred ports, records canonical external origin history and refuses cross-tuple or sticky-port conflicts", ...)`); `internal/adapters/http/renderer/handler_test.go:830`; `internal/adapters/http/auth/handler_test.go:1344` (`It("TestPrivateIngressRendererOriginsCSPNormalizedHostOriginAndExplicit443Policy", ...)`) | Covers `ContentOrigins` / `content_origin_bindings` omitting mismatched upstream mappings, `renderer_remote_ingress` `503` `FEATURE_NOT_READY`, `renderer_pool` + `renderer_mappings` validation, sticky ledger reservation, and renderer CORS/host isolation (`403`). |
| `test_two_live_external_cookies_make_top_level_inert` (`tests/e2e/test_cockpit.py:570`) | `internal/application/render/cockpit_test.go:45` (`It("replaces stale or same-owner cookie slots and fences a live different owner", ...)`); `internal/adapters/http/renderer/handler_test.go:1081` (`It("keeps legacy Reader payload and top-level navigation usable with a stale external cookie", ...)`) | `HEAD` HTTP gap (`TASK-016-03`): HTTP handler test in `internal/adapters/http/renderer/handler_test.go` sending two simultaneous valid `hyr_view_*` cookies in one top-level `GET` request to verify `403` `"delivery denied\n"` (`handler.go:350-352`). |

#### `tests/e2e/test_annotations.py` (10 non-retained nodes across 5 functions)

| E2E test (`file:line`) | Nodes | Verified Go `HEAD` coverage (`file:line` & spec string) | Exact scope / `HEAD` gap prerequisite |
| --- | ---: | --- | --- |
| `test_note_concurrency_receipt_replay_preconditions_and_revisit_CLI` (`tests/e2e/test_annotations.py:78`) | 1 | `internal/application/query/annotations_test.go:84` (`It("Annotations T-005-02-02 concurrent CAS replay and rollback of history pins events receipts", ...)`); `:141` (`It("Revisit absent stored false filtering and Review independence", ...)`); `cmd/haeryong/revisit_cli_test.go:16` (`It("Revisit CLI retains the original automatic key and condition after an uncertain server outcome", ...)`) | Covers concurrent CAS, `412` `{revision, etag}`, replay, `409` on key reuse, revisit filtering/`Review` independence, and `revisit set` CLI (`428`/`400` header preconditions in `tests/contracts/test_annotation_contracts.py`; `TASK-016-04` adds `revisit show` CLI spec if missing). |
| `test_annotation_body_upload_exact_target_stream_and_prior_revision` (`tests/e2e/test_annotations.py:104`) | 1 | `internal/application/import/import_test.go:548` (`It("TestTypedDraftAndAnnotationCurrentTargetScope", ...)`); `internal/application/query/annotations_test.go:319` (`It("Annotations RR1-F3 receipt identity retains body operation target and context binding on create and edit", ...)`); `internal/adapters/http/v1/annotations_test.go:18` (`It("Annotations B-1 current-context stream stops on owner revocation", ...)`) | Direct coverage of sealed `purpose="body"` upload with `action="annotation_create"`, `409` on mismatched `Idempotency-Key`, and `body_ref` SHA-256 + `body_ref.content_url` streaming. |
| `test_note_receipt_binding_equivalent_handles_replay_and_changed_binding_conflicts` (`tests/e2e/test_annotations.py:142`, `[create]`, `[edit]`) | 2 | `internal/application/query/annotations_test.go:319` (`It("Annotations RR1-F3 receipt identity retains body operation target and context binding on create and edit", ...)`) | 1:1 coverage for both `create` and `edit`: equivalent `body_ref` handles, inline `body`, equivalent `context_ref`, and `ErrConflict` (`409`) without mutating history/revision. |
| `test_inline_saved_context_equivalence_captured_binding_and_changed_intent` (`tests/e2e/test_annotations.py:180`, `[create]`, `[edit]`) | 2 | `internal/application/query/annotations_test.go:404` (`It("Annotations RR2-A-1 inline and saved context representations share stored binding on create and edit", ...)`); `:514` (`It("Annotations RR2-A-1 concurrent inline sessions replay the first committed implicit binding", ...)`) | 1:1 coverage for both `create` and `edit`: inline `context` vs `context_ref`, reattach before replay, replay from second owner session, and `ErrConflict` (`409`). |
| `test_personal_write_lifecycle_contract_and_nondisclosure` (`tests/e2e/test_annotations.py:223`, `[active]`, `[archived]`, `[trash]`, `[purged]`) | 4 | `internal/application/query/annotations_test.go:599` (`It("Annotations Revisit EE1-1 active archived writes and exact blocked lifecycle with no durable mutation", ...)`) | 1:1 coverage across `active`, `archived`, `trash`, `purged` states: `INVALID_TRANSITION`, DB snapshot invariance (`annotationWriteSnapshot`), and nondisclosing `ErrNotFound` (`404`). |

#### `tests/e2e/test_scans.py` (3 non-retained nodes)

| E2E test (`file:line`) | Nodes | Verified Go `HEAD` coverage (`file:line` & spec string) | Exact scope / `HEAD` gap prerequisite |
| --- | ---: | --- | --- |
| `test_scans_T00801_public_api_cli_lost_response_and_findings_flow` (`tests/e2e/test_scans.py:43`) | 1 | `internal/adapters/http/scans/handler_test.go:595` (`It("handles POST /api/v1/scans receipts, coalescing, unknown-field rejection, and invalid incomplete finding reassessment", ...)`); `:693` (`It("allows derived workflow scan.request on POST /api/v1/scans while keeping GET /api/v1/jobs/{id}/findings owner-only", ...)`); `internal/adapters/sqlite/scan_test.go:1313` (`It("T-008-01-03 never rediscovers or restores trashed, purged or denied items across scan, repair, restart and checkpoint resumption", ...)` at `:1399-1475`); `cmd/haeryong/scan_test.go:8` (`It("SCLI01 scan and findings CLI flag validation and request construction", ...)`) | Covers partial finding reassessment `400`, `ETag`/`304`, exact `TotalUnits: 8` / `Checked: 7` / `Skipped: 1` fixture, trash hiding (`404`), and CLI request construction. Minor `TASK-016-04` CLI gap: `haeryong scan` HTTP `202` response-loss drop + `/api/v1/operations/{id}` recovery. |
| `test_scans_T00803_unknown_fixed_scope_remains_readable_and_independent_of_review` (`tests/e2e/test_scans.py:432`) | 1 | `internal/adapters/sqlite/freshness_test.go:49` (`DescribeTable("T-008-03 persists every captured version before freshness admission gates", ...)`); `:233` (`DescribeTable("T-008-03 preserves observation composition across unattempted freshness membership", ...)`); `internal/application/query/assessments_test.go:170` (`It("composes the no-capture applicable for a never-observed version", ...)`); `:372` (`It("T806COVER01 isolates scan contributions and binds coverage cursors to their selectors and filters", ...)`); `internal/application/query/freshness_test.go:12` (`It("T-008-03 composes fixed pages, partial and late scoped history, exact trigger resolution and latest availability exception", ...)`); `internal/adapters/http/v1/handler_test.go:515` (`It("TestAssessmentsRoutesServeCompositionAndCoverageValidation", ...)`); `internal/application/query/review_test.go:46` (`It("Review T-005-01-01..03 and X11 atomic personal history", ...)`) | Covers `not_assessed` status, `provider_unavailable` `not_checked` cursor pagination (`limit=1`), `assessments` routes, and Review independence. Minor `TASK-016-05` composition check: `full_scope` scan on regionless 2-HTML+`.bin` / plain-text-only package with AI enabled + absent provider binary (`provider_attempts == 0`) while confirming `Review` leaves `document.freshness` unchanged. |
| `test_scans_T00804_public_management_modes_regionless_and_unpublished_boundaries` (`tests/e2e/test_scans.py:525`) | 1 | `internal/adapters/http/v1/overlays_test.go:10` (`It("T00804 management reads reject unknown, duplicate and empty query fields before query dispatch", ...)`); `cmd/haeryong/management_cli_test.go:9` (`It("T00804 CLI exact management reads reject widening and preserve opaque scopes", ...)`); `internal/application/configuration/validator_test.go:140` (`It("TestScheduleOverrideMergeResetAndRetentionActionValidation", ...)` at `:267`); `internal/adapters/sqlite/overlays_pipeline_test.go:31` (`DescribeTable("T00804 guarded production maintenance pipeline applies only effective category modes and never publishes content", ...)`); `internal/adapters/sqlite/overlays_test.go:162` (`It("T00804 AI origin survives controlled owner approval and public HTTP projection while originals/Review remain immutable and hidden evidence is masked", ...)`) | Covers category mode validation (`content_generation="auto"` rejected), HTTP `/related` & `/topic-assignments` `400` validation, `related list`/`topics list` CLI construction, and non-publication/immutability of version bytes/metadata/references. |

## 8. Zero-drop parity matrix: acceptance (`C01–C09`, `M01–M20`), supplemental (`X01–X20`), and required reports

### 8.1 Inherited acceptance scenarios (`C01–C09`, `M01–M20`)

*(Real-browser, native Wails, physical-device, and live-provider gates remain owned by their separate external drivers outside headless `make test`; the table below maps planned headless coverage owners across all 29 inherited IDs, with semantic equivalence verified during Tasks 03–07.)*

| ID | Scenario | Post-`EPIC-016` headless Go `unit`/`integration` owners | Post-`EPIC-016` Python `contracts`/`e2e` owners |
| --- | --- | --- | --- |
| `C01` | Skill ownership | `cmd/haeryong/owned_skill_test.go` (`GSKILL01`), `tests/integration/ai-workflows/owned_guidance_test.go` (`T011SK01`), `internal/application/import/generation_*_test.go`, `internal/application/source/generation_*_test.go`, `internal/adapters/ai/codex/generation_test.go`, `internal/adapters/sqlite/generation*_test.go` | `tests/unit/test_packaging_manifest.py`, `tests/e2e/test_ai_off_viewer.py` |
| `C02` | Import and persistence | `internal/application/import/*`, `internal/adapters/http/imports/*`, `internal/adapters/sqlite/{jobs_uploads,metadata,operations,authoring}_test.go`, `tests/integration/foundation/crash_test.go` | `tests/contracts/test_contracts.py`, `tests/e2e/test_headless.py`, `tests/e2e/test_f12.py` (Cases 1 & 2) |
| `C03` | Interactive reading | `internal/application/render/*`, `internal/adapters/http/renderer/*`, `internal/adapters/http/v1/*`, `internal/adapters/sqlite/search_*_test.go` | `tests/e2e/test_headless.py`, `tests/e2e/test_search.py`, `tests/e2e/test_cockpit.py` |
| `C04` | Evidence-grounded questions | `internal/application/questions/*`, `internal/application/source/*`, `internal/adapters/ai/codex/question_test.go`, `tests/integration/ai-workflows/ai_workflows_test.go` | `tests/contracts/test_provider_contracts.py`, `tests/e2e/test_managed_sources.py` |
| `C05` | Pinned knowledge links | `internal/application/references/*`, `internal/adapters/http/v1/references_test.go`, `internal/adapters/sqlite/references_test.go`, `tests/integration/knowledge` | `tests/contracts/test_reference_contracts.py`, `tests/e2e/test_references.py`, `tests/e2e/test_f12.py` (`RF07-F12`) |
| `C06` | Backlink consistency | `internal/adapters/sqlite/backlinks*_test.go`, `tests/integration/knowledge/knowledge_test.go` | `tests/contracts/test_backlink_contracts.py`, `tests/e2e/test_backlinks.py` |
| `C07` | Stable annotations | `internal/application/query/annotations_test.go` (real-DB subset relocated in `TASK-016-05` to `tests/integration/application/` *(planned `TASK-016-05` target)* or `internal/adapters/sqlite`), `internal/adapters/http/v1/annotations_test.go`, `internal/adapters/sqlite/annotation_migration_test.go`, `tests/integration/owner-records` | `tests/contracts/test_annotation_contracts.py`, `tests/e2e/test_annotations.py`, `tests/e2e/test_owner_records.py` |
| `C08` | Personal review | `internal/application/query/review_test.go` (real-DB subset relocated in `TASK-016-05`), `internal/adapters/http/v1/review_test.go`, `internal/adapters/sqlite/review_migration_test.go`, `cmd/haeryong/review_cli*_test.go` | `tests/contracts/test_review_contracts.py`, `tests/e2e/test_review.py`, `tests/e2e/test_owner_records.py` |
| `C09` | Lifecycle and references | `internal/application/query/{lifecycle,purge}_test.go` (real-DB subset relocated in `TASK-016-05`), `internal/adapters/sqlite/{lifecycle_migration,purge_migration,purge_finding_decisions}_test.go`, `tests/integration/foundation/pin_lifecycle_test.go` | `tests/contracts/test_lifecycle_contracts.py`, `tests/e2e/test_lifecycle.py`, `tests/e2e/test_purge.py` |
| `M01` | Scoped freshness | `internal/adapters/sqlite/freshness_test.go` (incl. 3 newly labeled entries at `:582`), `internal/application/source/*`, `internal/application/query/freshness_test.go` | `tests/e2e/test_scans.py`, `tests/e2e/test_managed_sources.py` |
| `M02` | Honest scan coverage | `internal/application/scan/*`, `internal/adapters/http/scans/handler_test.go`, `internal/adapters/sqlite/scan_test.go` (`T-008-01-01..03`), `internal/application/query/assessments_test.go:372` (`T806COVER01`) | `tests/e2e/test_scans.py`, `tests/e2e/test_maintenance_workflow.py` |
| `M03` | Useful enrichment | `internal/application/scan/nomination.go` (`candidates_test.go` + `TASK-016-02` ref equivalence), `internal/adapters/sqlite/scan_test.go` (`QR1..QR5`) | `tests/e2e/test_maintenance_workflow.py` |
| `M04` | Respect user decisions | `internal/adapters/sqlite/finding_{decisions,decision_guards,C01,repair}_test.go`, `cmd/haeryong/finding_decisions_cli_test.go` | `tests/e2e/test_maintenance_workflow.py` |
| `M05` | Safe application | `internal/application/import/maintenance_c01_test.go`, `tests/integration/foundation/crash_test.go`, `internal/adapters/sqlite/finding_*` | `tests/e2e/test_maintenance_workflow.py`, `tests/e2e/test_f12.py` |
| `M06` | Durable work | `internal/application/work/*`, `tests/integration/foundation/{crash,daemon,retention}_test.go`, `tests/integration/ai-workflows/*`, `internal/adapters/sqlite/scan_test.go` | `tests/e2e/test_scans.py`, `tests/e2e/test_stage_c_unattended.py`, `tests/e2e/test_headless.py` |
| `M07` | Schedule and allowance | `internal/application/scan/scheduler_test.go` (`T00902-U1..U4`), `internal/adapters/sqlite/scan_test.go` (`T00902-P1..P2`, `T00903_P1..P7`), `internal/adapters/ai/codex/*` | `tests/e2e/test_maintenance_workflow.py` |
| `M08` | Isolation | `internal/adapters/http/renderer/*`, `internal/adapters/http/auth/*`, `internal/application/origins/*` + `tests/integration/origins/` *(planned `TASK-016-05` target)*, `internal/application/source/*` | `tests/e2e/test_cockpit.py`, `tests/e2e/test_managed_sources.py` |
| `M09` | Restore and migration | `internal/adapters/sqlite/*migration*_test.go` (rev 1→31), `internal/adapters/foundation/copy_*_test.go`, `tests/integration/owner-records` | `tests/contracts/test_copy_contracts.py`, `tests/e2e/test_copies.py`, `tests/e2e/test_f12.py` (Case 1), `tests/e2e/test_stage_c_unattended.py` |
| `M10` | Headless core and desktop lifecycle | `internal/application/service/*`, `internal/adapters/localcontrol/*`, `cmd/haeryong/{launchd_darwin*,ai_off_daemon,listener_recovery}_test.go` | `tests/unit/test_packaging_manifest.py`, `tests/e2e/test_headless.py`, `tests/e2e/test_ai_off_viewer.py` |
| `M11` | Configurable operations | `internal/application/configuration/*` (27 specs), `internal/adapters/http/configuration/*` | `tests/contracts/test_contracts.py`, `tests/e2e/test_headless.py`, `tests/e2e/test_maintenance_workflow.py` |
| `M12` | Mid-run policy change | `internal/adapters/sqlite/scan_test.go` (`T00904_P1..P6`, `T00904_C10_RESTART_TYPED_CLOCK`) | `tests/contracts/test_provider_contracts.py`, `tests/e2e/test_maintenance_workflow.py`, `tests/e2e/test_stage_c_unattended.py` |
| `M13` | Retention and restore safety | `internal/application/retention/*` (`T00905-U1..U4`), `internal/adapters/sqlite/retention_test.go` (`T00905-P1..P5`), `internal/adapters/foundation/copy_retention_test.go` (`T00905-P1, P3 (x2), P4, P5`), `tests/integration/foundation/retention_test.go` | `tests/e2e/test_purge.py`, `tests/e2e/test_copies.py`, `tests/e2e/test_maintenance_workflow.py` |
| `M14` | Wails bridge and compatibility | `internal/webassets/webassets_test.go`, `internal/adapters/http/renderer/*` (separate native Wails checks in `desktop/readerfacade` & `spikes/viewer`) | `tests/e2e/test_cockpit.py`, `tests/e2e/test_headless.py` |
| `M15` | Browser and headless delivery | `internal/adapters/http/{auth,v1,renderer}/*`, `internal/webassets/webassets_test.go`, `cmd/haeryong/*` | `tests/e2e/test_headless.py`, `tests/e2e/test_cockpit.py`, `tests/e2e/test_ai_off_viewer.py` |
| `M16` | Port and exposure configuration | `cmd/haeryong/{doctor*,config_exposure,listener_recovery}_test.go`, `internal/adapters/http/renderer/private_ingress_regressions_test.go` | `tests/e2e/test_headless.py`, `tests/e2e/test_cockpit.py` |
| `M17` | Remote authentication | `internal/adapters/http/auth/*`, `internal/application/auth/*`, `internal/adapters/sqlite/auth_test.go` | `tests/e2e/test_headless.py`, `tests/e2e/test_cockpit.py` |
| `M18` | Multi-device consistency | `internal/adapters/sqlite/{auth,annotation_migration,review_migration,lifecycle_migration}_test.go`, `internal/application/query/{annotations,review,lifecycle}_test.go` (real-DB subset relocated in `TASK-016-05`), `tests/integration/owner-records` | `tests/e2e/test_owner_records.py` (multi-device reconciliation retained) |
| `M19` | Remote source boundaries | `internal/adapters/gitreader/*`, `internal/adapters/source/*`, `internal/application/source/*`, `internal/adapters/http/source/*` | `tests/e2e/test_managed_sources.py` |
| `M20` | Remote session and restore safety | `internal/adapters/sqlite/{auth,copy_stop}_test.go`, `internal/adapters/foundation/copy_restore_fault_test.go`, `internal/adapters/sqlite/scan_test.go` (`T00904_P6`) | `tests/e2e/test_copies.py`, `tests/e2e/test_f12.py` (Case 1), `tests/e2e/test_stage_c_unattended.py` |

### 8.2 Supplemental contract cases (`X01–X20`)

| Case | Title | Post-`EPIC-016` planned headless coverage owners |
| --- | --- | --- |
| `X01` | Deterministic inventory identity | `internal/adapters/content/staging/*`, `internal/adapters/contentstore/*`, `internal/application/import/*`, `tests/e2e/test_headless.py`, `tests/e2e/test_f12.py` |
| `X02` | Validated host context and explicit personal actions | `internal/application/import/contextbinding_test.go`, `internal/application/import/contextbytes_test.go`, `internal/adapters/http/renderer/*`, `tests/e2e/test_annotations.py` |
| `X03` | Single-use trusted-owner device pairing | `internal/adapters/http/auth/*`, `internal/adapters/sqlite/auth_test.go`, `tests/e2e/test_headless.py` |
| `X04` | Remembered bearer access and revocation | `internal/adapters/http/auth/*`, `internal/application/auth/*`, `tests/e2e/test_headless.py`, `tests/e2e/test_cockpit.py` |
| `X05` | No false capability success | `internal/adapters/http/configuration/status_test.go`, `cmd/haeryong/ai_off_daemon_test.go`, `tests/e2e/test_ai_off_viewer.py`, `tests/e2e/test_cockpit.py` |
| `X06` | Restored receipt and external-outcome ambiguity | `internal/adapters/sqlite/copy_stop_test.go`, `internal/adapters/sqlite/provider_corrections_test.go`, `tests/integration/ai-workflows/*`, `tests/e2e/test_stage_c_unattended.py` |
| `X07` | Useful JavaScript and host/native separation | `internal/application/render/*`, `internal/adapters/http/renderer/*`, `tests/e2e/test_cockpit.py` (plus separate browser/Wails drivers) |
| `X08` | Overlay rollback and user-decision conflict | `internal/adapters/sqlite/finding_{decisions,decision_guards,repair}_test.go`, `tests/e2e/test_maintenance_workflow.py` |
| `X09` | Korean and code retrieval | `internal/application/search/*`, `internal/adapters/sqlite/search_*_test.go`, `tests/contracts/test_search_contracts.py`, `tests/e2e/test_search.py` (`SC08`, `SC16`), `tests/e2e/test_f12.py` (`SC20`) |
| `X10` | Backup/GC pin correctness | `tests/integration/foundation/pin_lifecycle_test.go`, `internal/adapters/sqlite/{purge_migration,purge_finding_decisions,retention}_test.go`, `internal/application/query/{purge,purge_correction}_test.go` (real-DB subset relocated in `TASK-016-05`), `internal/adapters/foundation/copy_retention_test.go`, `tests/e2e/test_purge.py`, `tests/e2e/test_f12.py` (Case 1) |
| `X11` | Operation identity, preconditions and replay | `cmd/haeryong/{drafts,review_cli_recovery,source_cli_receipts}_test.go`, `internal/application/query/{review,lifecycle}_test.go`, `tests/integration/foundation/crash_test.go`, `tests/e2e/test_review.py`, `tests/e2e/test_headless.py` |
| `X12` | Attempt fencing, cancellation and orphan accounting | `internal/application/work/*`, `internal/adapters/sqlite/scan_test.go` (`T00903_P1..P7`, `T00904_P1..P6`), `internal/adapters/sqlite/provider_*`, `tests/integration/ai-workflows/*` |
| `X13` | Restore epochs and remembered operating choices | `internal/adapters/sqlite/{copy_stop,retention,scan}_test.go`, `internal/adapters/foundation/copy_restore_fault_test.go`, `tests/e2e/test_copies.py`, `tests/e2e/test_stage_c_unattended.py` |
| `X14` | Source and active read-set object lifetime | `internal/application/source/*`, `tests/integration/foundation/pin_lifecycle_test.go`, `internal/adapters/sqlite/source_*`, `tests/e2e/test_managed_sources.py` |
| `X15` | Direct source observation versus semantic verdict | `internal/application/source/verification*_test.go`, `internal/adapters/sqlite/freshness_test.go`, `tests/e2e/test_managed_sources.py` |
| `X16` | Render wrapper and local input-byte integrity | `internal/application/render/*`, `internal/adapters/http/renderer/*`, `tests/integration/http/` *(planned `TASK-016-03` target, not yet present on `HEAD`)*, `tests/e2e/test_headless.py` |
| `X17` | File durability and commit ordering | `tests/integration/foundation/crash_test.go` (`HAERYONG_TASK006_CRASH_REPORT`), `internal/adapters/foundation/{foundation,uploads}_test.go`, `tests/integration/http/` *(planned `TASK-016-03` target, not yet present on `HEAD`; EXDEV `HAERYONG_TASK004_CROSSVOLUME_REPORT`)* |
| `X18` | Complete directory transfer and export without arbitrary caps | `tests/e2e/test_f12.py` (Cases 1 & 2: `HAERYONG_TASK005_WORKLOAD_REPORT`, `HAERYONG_TASK004_WORKLOAD_REPORT`, plus consolidated `test_copies.py:214` export replay), `internal/adapters/foundation/copy_cr2_test.go`, `internal/adapters/foundation/copy_cr3_test.go` |
| `X19` | Multi-page navigation and exact page-local anchors | `internal/application/references/*`, `internal/adapters/sqlite/{references,annotation_migration}_test.go`, `internal/application/query/annotations_test.go` (real-DB subset relocated in `TASK-016-05`), `tests/e2e/test_annotations.py`, `tests/e2e/test_references.py` |
| `X20` | Large captured context without author-side quotas | `internal/application/import/contextbytes_test.go`, `internal/application/import/contexts_test.go` (relocated pin check), `tests/e2e/test_annotations.py` |

### 8.3 Required structured evidence reports (`HAERYONG_*_REPORT`)

| Environment variable / report | Baseline producer | Post-`EPIC-016` producer & stage | Write mode / concurrency note |
| --- | --- | --- | --- |
| `HAERYONG_CONTRACT_REPORT` | `tests/contracts/conftest.py:18` | Unchanged (`pytest-integration`, serial) | Single-process JSON report; `tests/contracts` remains serial (`-p xdist` is E2E-only). |
| `HAERYONG_TASK006_CRASH_REPORT` | `tests/integration/foundation/crash_test.go:264` (`persistence`) | Unchanged file (`go-integration` after `TASK-016-06`) | `os.O_CREATE\|os.O_APPEND\|os.O_WRONLY` (`0600`) JSONL — see Section 9.2 for `--procs` parallel behavior. |
| `HAERYONG_TASK006_REAL_INPUT_REPORT` | `tests/integration/foundation/real_inputs_test.go:138` (`persistence`) | Unchanged file (`go-integration` after `TASK-016-06`) | Single spec produces one JSON file; safe under `--procs`. |
| `HAERYONG_TASK004_CROSSVOLUME_REPORT` | `internal/adapters/http/imports/crossvolume_test.go:72` (`persistence`) | Relocated to `tests/integration/http/` in `TASK-016-03` (`persistence` -> `go-integration` in `TASK-016-06`) | Single spec produces one JSON file; must preserve `/Volumes/RootKernel` EXDEV proof and report path. |
| `HAERYONG_TASK005_WORKLOAD_REPORT` | `tests/e2e/test_f12.py:145` (F12 Case 1) | `tests/e2e/test_f12.py` F12 Case 1 (`pytest-e2e` xdist worker) | Controlled `write_json` (`O_EXCL`), single unique producer. |
| `HAERYONG_TASK004_WORKLOAD_REPORT` | `tests/e2e/test_f12.py:196` (F12 Case 2) | `tests/e2e/test_f12.py` F12 Case 2 (`pytest-e2e` parallel xdist worker) | Controlled `write_json` (`O_EXCL`), single unique producer; preserves `"Canonical F12 through actual public HTTP"`. |
| `HAERYONG_SC20_REPORT` *(replaces `record_testsuite_property("SC20")`)* | `tests/e2e/test_f12.py:135` | `tests/e2e/test_f12.py` F12 Case 1 (wired in `TASK-016-02`) | Replaces `record_testsuite_property` with `write_json` (`O_EXCL`) to prevent xdist drops and xunit2 `-W error` failures. |
| `HAERYONG_RF07_F12_REPORT` *(replaces `record_testsuite_property("RF07-F12")`)* | `tests/e2e/test_f12.py:138` | `tests/e2e/test_f12.py` F12 Case 1 (wired in `TASK-016-02`) | Replaces `record_testsuite_property` with `write_json` (`O_EXCL`). |
| `HAERYONG_SC16_REPORT` *(replaces `record_testsuite_property("SC16")`)* | `tests/e2e/test_search.py:143` | `tests/e2e/test_search.py` `SC16` case (wired in `TASK-016-02`) | Replaces `record_testsuite_property` with `write_json` (`O_EXCL`). |

## 9. Special operational notes

### 9.1 Conditional opt-in E2E test: `test_pinned_gul_reads_live_discovery`

- **Location:** `tests/e2e/test_cockpit.py:695-759`.
- **Behavior when `HAERYONG_GUL_CONTRACT_SOURCE` is unset:** Under canonical `make test-e2e` (`HAERYONG_REQUIRED_TEST_STAGE == "e2e"`), lines `697-699` execute an explicit **early `return`** (avoiding a skip failure under the zero-skip required-stage rule while running zero Gul overlay probes). Outside `HAERYONG_REQUIRED_TEST_STAGE == "e2e"`, line `700` calls `pytest.skip("set HAERYONG_GUL_CONTRACT_SOURCE for the pinned consumer probe")`.
- **Behavior when `HAERYONG_GUL_CONTRACT_SOURCE` is set:** Verifies the pinned Gul checkout revision (`GUL_REVISION = 057ea9ca...`), exports live `/aquarium/v1/describe`, `/aquarium/v1/operations`, and `/api/v1/documents` responses, and runs Go `-overlay` probes (`TestHaeryongLiveSocketContracts`, `TestHaeryongT03*`) inside the Gul checkout.
- **Audit rule:** Canonical `make test-e2e` passes this node via early return without claiming live Gul execution. `TASK-016-07` keeps this test clearly identified as opt-in for pinned Gul compatibility campaigns.

### 9.2 Parallel `O_APPEND` report behavior: `HAERYONG_TASK006_CRASH_REPORT`

- **Location:** `tests/integration/foundation/crash_test.go:264-274` (invoked by `killAtBoundary` across the 4 specs in `crash_test.go`: `:277`, `:326`, `:369`, `:462`).
- **Write semantics:** Opens `HAERYONG_TASK006_CRASH_REPORT` (`crash-boundaries.jsonl`) with `os.O_CREATE|os.O_APPEND|os.O_WRONLY` (`0600`) and encodes one compact JSON object line (~160 bytes) via `json.NewEncoder(file).Encode(...)`.
- **Parallel execution implications (`ginkgo --procs=N`, `TASK-016-02`):** Multiple specs inside `tests/integration/foundation` may run concurrently across up to `N <= 4` Ginkgo worker processes and append simultaneously to the same `crash-boundaries.jsonl` file. Because it writes to a **regular file** opened with `O_APPEND` and each compact ~160-byte line is emitted in a single `json.Encoder.Encode` `write(2)` call, kernel regular-file `O_APPEND` atomically seeks to EOF per `write(2)` syscall and avoids overwriting sibling workers' records (unlike `O_EXCL` single-file JSON reports), **provided** consumers treat `crash-boundaries.jsonl` as an unordered JSONL multiset (line order is non-deterministic under `--procs=N`) and each single JSONL record stays small enough for one `write(2)` syscall.

### 9.3 `FakeClock` Go coverage mapping for retired E2E natural wall-clock waits

Per the [2026-12-05 owner amendment](../decisions.md#owner-amendment-2026-12-05-test-pyramid-restructuring-deduplication-and-race-safe-verification-gate) (option a), multi-minute natural wall-clock waits in E2E are retired in `TASK-016-07` **because** deterministic Go `unit` and real-SQLite `integration` (currently `persistence`) coverage exists on `HEAD` as inventoried below (behavior equivalence to be re-verified under `TASK-016-07` cleanup). Historical records (`docs/testing/scheduled-configuration.md`, `docs/testing/unattended-operation.md`) remain unmodified.

| Retired E2E wall-clock wait | Deterministic Go `unit` coverage | Deterministic Go real-SQLite (`persistence` -> `integration`) coverage | Retained fast E2E smoke (`TASK-016-07`) |
| --- | --- | --- | --- |
| `tests/e2e/test_maintenance_workflow.py::test_maintenance_T00902_scheduler_daemon_restart_coalesce_and_cli` (`interval_seconds: 60`, stopped across `due + 122s`, `193.7s` observed) | `internal/application/scan/scheduler_test.go:370` (`T00902-U1` cron/DST/3000-day/>4096 missed counts), `:521` (`T00902-U2` interval basis preservation, library scope ceiling/shrink, RFC3339 bound), `:1009` (`T00902-U3` `scheduledOwnerAuthority`, `service_stopped`, `unobserved_poll_gap`, `scheduler_delayed`, on-time ticks), `:1108` (`T00902-U4` single-flight `PollSchedules <= 1` & `StopSchedules` drain) | `internal/adapters/sqlite/scan_test.go:6265` (`T00902-P1` rev 27→28 upgrade, schedule DDL, atomic Phase 3 admission, zero orphans), `:6525` (`T00902-P2` library scope ceiling on project overrides, `ProtectRestoredDatabase` hold safety, durable missed-run coalescing across restart) | Fast public schedule/policy config + CLI roundtrip + daemon restart without multi-minute wall-clock sleep. |
| `tests/e2e/test_stage_c_unattended.py::test_stage_c_unattended_operation_and_older_backup_recovery` (`interval_seconds: 60`, `trash: "75s"`, dead-daemon `tightened_max_run_seconds` sleeps at `:526-908`) | `internal/application/retention/retention_test.go:12,27,50,70` (`T00905-U1..U4`, `FakeClock` synchronized advance vs isolated wall jumps, audit cursor, paused slot status); `internal/application/configuration/retention_test.go:11` (`T00905-U1`); `internal/application/scan/*` & `internal/application/work/*` `T00903` budget/coordinator units | `internal/adapters/sqlite/scan_test.go:7006` (`T00903_P2` `elapsed_ms` folding across pause/resume & `PollScanDeadlines` fencing), `:7446` (`T00903_P5` `run_budget_exhausted` vs structural fault), `:8027` (`T00903_P6` >64 parent deadline cursor wrap), `:8613` (`T00903_P7` bounded child cancel/pin release), `:12571` (`T00904_P3`), `:14372` (`T00904_P4`), `:15424` (`T00904_P6` protected restore scan recovery), `:15857` (`T00904_C10_RESTART_TYPED_CLOCK` nil fence clock & `PollScanDeadlines` resume across Store restart); `internal/adapters/sqlite/retention_test.go:107,223,484,689,963` (`T00905-P1..P5` `FakeClock` timed Trash purge, clock anomaly pause, >24h jump, cutpoints); `internal/adapters/foundation/copy_retention_test.go:176,264,553,783,904` (`T00905-P1, P3 (x2), P4, P5` backup retirement & post-verification clock re-sample; `P2` is sqlite-only at `sqlite/retention_test.go:223`); `tests/integration/foundation/retention_test.go:136,284` (`T00905-DAEMON-1..2`) | Fast Stage C unattended older-backup protected-restore + `SIGKILL` recovery + no-repeat reconciliation roundtrip without multi-minute natural wall-clock sleeps. |

### 9.4 Ambient `AQUARIUM_CONTEXT` scrubbing gap in `tests/e2e`

- **Invariant (`EPIC-016.md:47`, `TASK-016-07.md:40`):** `tests/e2e` must retain black-box subprocess verification for daemon `AQUARIUM_CONTEXT` ambient environment scrubbing alongside Go unit coverage (`cmd/haeryong/context_refs_test.go:118` and adapter `WithoutEnv` specs).
- **Baseline `HEAD` status:** Direct inspection of `tests/e2e/*.py` shows **zero** ambient `AQUARIUM_CONTEXT` environment-variable scrubbing assertions on baseline `HEAD` (`tests/e2e` only exercises HTTP/CLI `context_ref` body/query fields).
- **`TASK-016-07` requirement:** When consolidating `tests/e2e/test_headless.py`, add an explicit ambient `AQUARIUM_CONTEXT` scrubbing assertion inside the retained `test_bootstrap_remembered_session_stop_restart_and_all_revoked_recovery` (or dedicated black-box daemon env check) so this invariant is black-box verified on the compiled binary.

## 10. Complete machine-generated baseline inventory

### 10.1 Complete Go Ginkgo spec inventory (40 packages, 1,928 `It` specs + 1 `BeforeSuite` hook)

#### `./cmd/haeryong` (110 `It` specs, 1 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `cmd/haeryong/suite_test.go:13` | `BeforeSuite` | *(none)* | *(none)* | *(none)* | BeforeSuite |
| `cmd/haeryong/ai_off_daemon_test.go:141` | `It` | `persistence` | *(none)* | `persistence` | S2AIOFF01 clean AI-OFF daemon spawns zero provider processes, leaves scheduler tables untouched, fails all AI routes closed, and runs full non-AI viewer/draft/authoring workflows |
| `cmd/haeryong/ai_off_daemon_test.go:443` | `It` | `persistence` | *(none)* | `persistence` | S2AIOFF02 pending AI and scan jobs settle safely under AI OFF with zero data loss, blocked resume, empty scheduler tables, and clean shutdown |
| `cmd/haeryong/ai_off_daemon_test.go:827` | `It` | `persistence` | *(none)* | `persistence` | S2AIOFF03 toggling ai.enabled false -> true -> false via controlled restart updates capabilities, status, routes, and owned-skills without invoking live Codex |
| `cmd/haeryong/ai_off_daemon_test.go:1028` | `It` | `persistence` | *(none)* | `persistence` | S2AIOFF04 pre-S1 SQLite configuration missing the ai key boots safely into AI OFF with zero spawns and no-op explicit false commit |
| `cmd/haeryong/authoring_identity_test.go:29` | `It` | `persistence` | *(none)* | `persistence` | AWCLI03 omitted authoring key survives lost output and recovers before deleted mutable input without duplicate saves |
| `cmd/haeryong/authoring_identity_test.go:146` | `It` | `persistence` | *(none)* | `persistence` | AWCLI04 saved Reopen integrity is unavailable with its protected owning ID and exact retry |
| `cmd/haeryong/authoring_test.go:14` | `It` | *(none)* | `unit` | `unit` | Task01102 launcher validation :: AWCLI01 rejects ignored authoring flags and unknown verbs before profile or journal access |
| `cmd/haeryong/authoring_test.go:30` | `It` | *(none)* | `unit` | `unit` | Task01102 launcher validation :: AWCLI02 distinguishes physical standalone and Git roots from fatal discovery without parsing stderr |
| `cmd/haeryong/command_boundaries_integration_test.go:103` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIConfigurationPostcommitExpiryRetainsPendingUntilOriginalOutcome |
| `cmd/haeryong/command_boundaries_integration_test.go:164` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIQueuedSealCancelRetainsInputUntilExplicitAbandon |
| `cmd/haeryong/command_boundaries_integration_test.go:245` | `It` | `persistence` | *(none)* | `persistence` | TestActualHTTPConfigurationAndStatusScopedDenialUsesCanonicalCode |
| `cmd/haeryong/command_boundaries_integration_test.go:292` | `It` | `persistence` | *(none)* | `persistence` | TestProductHandlerRefusesExternalHostCollisionWithActualEndpoint |
| `cmd/haeryong/config_exposure_test.go:30` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIPrivateIngressExposurePreviewRequiresConfirmation |
| `cmd/haeryong/config_exposure_test.go:122` | `It` | `persistence` | *(none)* | `persistence` | TestConfigurationExposureLegacyFreshPlansRequireNewExposurePreview |
| `cmd/haeryong/config_exposure_test.go:148` | `It` | `persistence` | *(none)* | `persistence` | TestConfigurationExposureLegacyCompletedNaturalAndAliasReceiptsReplayExactly |
| `cmd/haeryong/context_git_darwin_test.go:14` | `It` | `unit` | *(none)* | `unit` | T-014-05-06 Darwin canonical paths match realpath across APFS casing, firmlink and symlink parents |
| `cmd/haeryong/context_refs_test.go:20` | `It` | `unit` | *(none)* | `unit` | T-014-05-06 computes the official vectors and shares only the repo ref across linked worktrees |
| `cmd/haeryong/context_refs_test.go:59` | `It` | `unit` | *(none)* | `unit` | T-014-05-03 bounds ambient values and emits one diagnostic per invocation |
| `cmd/haeryong/context_refs_test.go:101` | `It` | `unit` | *(none)* | `unit` | T-014-05-02 capability-gates request files and frozen explicit or ambient bodies |
| `cmd/haeryong/context_refs_test.go:118` | `It` | `unit` | *(none)* | `unit` | T-014-05-04 daemon entry clears context without inheriting attribution in a helper |
| `cmd/haeryong/context_refs_test.go:151` | `It` | `unit` | *(none)* | `unit` | T-014-05-03 C2 invalid request-file refs exit 2 before creating pending or lock files |
| `cmd/haeryong/doctor_test.go:21` | `It` | `integration` | *(none)* | `integration` | TestActualCLIPrivateIngressDoctorUsesCapturedOriginAndHonestSnapshot |
| `cmd/haeryong/doctor_test.go:110` | `It` | `unit` | *(none)* | `unit` | TestProductHandlerHostSeparationExplicit443AndLocalDoctorGuidance |
| `cmd/haeryong/drafts_test.go:23` | `It` | `persistence` | *(none)* | `persistence` | GCLI05 draft CLI retains whole replacement, exact validators and physical lost-response replay without reopening removed input or reexecuting generation |
| `cmd/haeryong/drafts_test.go:132` | `It` | `integration` | *(none)* | `integration` | T4R3CLI04 each frozen draft action acknowledges definitive412 only after both outputs and preserves exact K body ETag |
| `cmd/haeryong/drafts_test.go:151` | `It` | `integration` | *(none)* | `integration` | T4R3CLI05 draft early failed receipt acknowledges without new write while uncertain runtime and explicit operations retain identity |
| `cmd/haeryong/drafts_test.go:189` | `It` | `persistence` | *(none)* | `persistence` | T4R3CLI06 normal concurrent draft mutation refuses the frozen CLI validator then a new automatic command captures current state |
| `cmd/haeryong/drafts_test.go:257` | `It` | `integration` | *(none)* | `integration` | T4R3CLI01 frozen generation definitive refusals acknowledge only after both outputs and retain original journal |
| `cmd/haeryong/drafts_test.go:282` | `It` | `integration` | *(none)* | `integration` | T4R3CLI02 frozen generation terminal receipt acknowledges while auth uncertain runtime and explicit identities remain pending |
| `cmd/haeryong/drafts_test.go:322` | `It` | `integration` | *(none)* | `integration` | T4R3CLI07 generation and draft failed-receipt persistence refusal cannot acknowledge an automatic index |
| `cmd/haeryong/drafts_test.go:347` | `It` | `integration` | *(none)* | `integration` | T4R3CLI08 composite saved-result and fresh-validator reconciliation use exit6 without acknowledgement or new writes |
| `cmd/haeryong/events_integration_test.go:83` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIEventsResyncFreshStateReplayPreservesPendingIntent |
| `cmd/haeryong/events_integration_test.go:308` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIAndSSEInteriorEventGapRequiresResyncBeforeDomainDelivery |
| `cmd/haeryong/finding_decisions_cli_test.go:8` | `It` | `unit` | *(none)* | `unit` | T00805 CLI preserves opaque finding identity, exact PUT/undo conditions and explicit reassessment scope |
| `cmd/haeryong/generation_test.go:182` | `It` | `persistence` | *(none)* | `persistence` | GCLI01 actual local CLI automatically reuses scoped workflow issuance and stages large prompt with frozen final principal and K before the existing managed generation dispatcher and consumers |
| `cmd/haeryong/generation_test.go:229` | `It` | `persistence` | *(none)* | `persistence` | GCLI02 unknown managed outcome keeps the implicit pending K and exact replay after request file removal never dispatches another controlled dispatch |
| `cmd/haeryong/generation_test.go:304` | `It` | `persistence` | *(none)* | `persistence` | GCLI03 actual production executable keeps binary SHA refusal before native execution and retains its paused original implicit request |
| `cmd/haeryong/generation_test.go:354` | `It` | `persistence` | *(none)* | `persistence` | GCLI04 explicit owner endpoint submission stays on its frozen original principal and never changes to local issuance during replay |
| `cmd/haeryong/generation_test.go:532` | `It` | `persistence` | *(none)* | `persistence` | T4R3CLI03 actual automatic launcher to workflow refusal releases only the launcher pending index after output |
| `cmd/haeryong/generation_test.go:632` | `It` | *(none)* | `persistence` | `persistence` | Task01102 signed generation acknowledgement :: AWR01 document exact signed admission replay retains semantic and current-authority guards with zero Execute |
| `cmd/haeryong/generation_test.go:632` | `It` | *(none)* | `persistence` | `persistence` | Task01102 signed generation acknowledgement :: AWR01 pending exact signed admission replay retains semantic and current-authority guards with zero Execute |
| `cmd/haeryong/launchd_darwin_test.go:29` | `It` | `integration` | *(none)* | `integration` | macOS user service decisions :: installs a fresh private plist when the GUI domain is explicitly absent |
| `cmd/haeryong/launchd_darwin_test.go:52` | `It` | `integration` | *(none)* | `integration` | macOS user service decisions :: preserves paths when domain failure does not prove the selected GUI domain absent |
| `cmd/haeryong/launchd_darwin_test.go:76` | `It` | `unit` | *(none)* | `unit` | macOS user service decisions :: reports a missing installation as a conflict in a present GUI domain |
| `cmd/haeryong/launchd_darwin_test.go:157` | `It` | *(none)* | `integration` | `integration` | macOS user service decisions > checks only the optional reinstall overrides for flag-like profile names :: port-like profile |
| `cmd/haeryong/launchd_darwin_test.go:158` | `It` | *(none)* | `integration` | `integration` | macOS user service decisions > checks only the optional reinstall overrides for flag-like profile names :: provider-like profile |
| `cmd/haeryong/launchd_darwin_test.go:161` | `It` | `unit` | *(none)* | `unit` | macOS user service decisions :: reports bounded startup diagnostics without propagating launchctl private fields |
| `cmd/haeryong/launchd_darwin_test.go:177` | `It` | `integration` | *(none)* | `integration` | macOS user service decisions :: waits for the same pending job without a kickstart or foreground suggestion |
| `cmd/haeryong/launchd_darwin_test.go:199` | `It` | `integration` | *(none)* | `integration` | macOS user service decisions :: protects malformed and foreign plists with typed errors |
| `cmd/haeryong/launchd_darwin_test.go:244` | `It` | `integration` | *(none)* | `integration` | macOS user service decisions :: waits through a stale publication and denies a live wrong-process publication |
| `cmd/haeryong/launchd_darwin_test.go:310` | `It` | `unit` | *(none)* | `unit` | macOS user service decisions :: refuses to unload a replacement process |
| `cmd/haeryong/listener_recovery_test.go:14` | `It` | `persistence` | *(none)* | `persistence` | TestOccupiedListenerProvidesExplicitRecoveryWithoutTakingOver |
| `cmd/haeryong/maintenance_report_cli_test.go:8` | `It` | `unit` | *(none)* | `unit` | T06REPORT CLI builds closed read routes without operations or generation selectors |
| `cmd/haeryong/management_cli_test.go:9` | `It` | `unit` | *(none)* | `unit` | T00804 CLI exact management reads reject widening and preserve opaque scopes |
| `cmd/haeryong/owned_skill_test.go:13` | `It` | `integration` | *(none)* | `integration` | GSKILL01 actual CLI version binds the same single embedded portable skill bytes without loading a provider |
| `cmd/haeryong/provider_jobs_test.go:8` | `It` | `unit` | *(none)* | `unit` | PA13 CLI resume preserves exact expected generation and requires an explicit decision and validator |
| `cmd/haeryong/provider_jobs_test.go:28` | `It` | `unit` | *(none)* | `unit` | C03CLI provider status is read-only and the binary selection belongs only to local daemon startup |
| `cmd/haeryong/provider_status_integration_test.go:28` | `It` | `persistence` | *(none)* | `persistence` | PA46 actual CLI provider resume journals a lost HTTP response and replays the original operation with its captured If-Match |
| `cmd/haeryong/provider_status_integration_test.go:82` | `It` | `persistence` | *(none)* | `persistence` | PA31 actual CLI job detail retains scoped unknown accounting for a terminal local job without native identifiers |
| `cmd/haeryong/provider_status_integration_test.go:122` | `It` | `persistence` | *(none)* | `persistence` | PA65 actual CLI reports permanent saved-result supersession as exit4 and releases its automatic journal |
| `cmd/haeryong/provider_status_integration_test.go:231` | `It` | `persistence` | *(none)* | `persistence` | PA82 actual CLI cancel normalizes reopened work and orphan-only saved continuation has permanent exit4 with a converged journal |
| `cmd/haeryong/provider_status_integration_test.go:316` | `It` | `persistence` | *(none)* | `persistence` | C03PROJECTION private invocation stays out of job views and persisted cancel/resume receipts with coherent ETags |
| `cmd/haeryong/provider_status_integration_test.go:383` | `It` | `persistence` | *(none)* | `persistence` | C03CLI actual provider status emits nullable safe data and canonical authentication errors |
| `cmd/haeryong/provider_status_integration_test.go:519` | `It` | `persistence` | *(none)* | `persistence` | C03W5 controlled daemon restart accepts only collected safely drained diagnostics and retains the first until terminal stop |
| `cmd/haeryong/provider_status_integration_test.go:546` | `It` | `persistence` | *(none)* | `persistence` | C03W5 unsafe cleanup and joined current endpoint storage output failures block the actual daemon restart decision |
| `cmd/haeryong/questions_test.go:177` | `It` | `persistence` | *(none)* | `persistence` | T5QCLI01 real owner CLI stages complete question/context independently and exact saved replay/read executes zero |
| `cmd/haeryong/questions_test.go:253` | `It` | `persistence` | *(none)* | `persistence` | T5QCLI02 uncertain controlled question keeps automatic original K and saved inputs after request removal with no fresh Execute |
| `cmd/haeryong/questions_test.go:295` | `It` | `persistence` | *(none)* | `persistence` | T5QCLI03 successful saved answer cannot acknowledge automatic pending identity until caller output succeeds |
| `cmd/haeryong/receipt_recovery_test.go:36` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIRecoveryDistinguishesPendingReconcilingAndCommitted |
| `cmd/haeryong/reference_cli_test.go:17` | `It` | *(none)* | `unit` | `unit` | reference CLI :: RF08 admits only exact feature flags and encodes reference IDs once |
| `cmd/haeryong/reference_cli_test.go:41` | `It` | *(none)* | `unit` | `unit` | reference CLI :: RF08 issues one feature GET without retry and maps auth/gone/unavailable exits |
| `cmd/haeryong/review_cli_recovery_test.go:138` | `It` | `integration` | *(none)* | `integration` | C2 Review CLI retains the original automatic request through uncertain outcomes |
| `cmd/haeryong/review_cli_recovery_test.go:204` | `It` | `integration` | *(none)* | `integration` | C2 Review CLI releases ordinary 4xx only after emission |
| `cmd/haeryong/review_cli_recovery_test.go:226` | `It` | `integration` | *(none)* | `integration` | C2 Review CLI releases a recorded terminal 503 failure after emission |
| `cmd/haeryong/review_cli_recovery_test.go:244` | `It` | `integration` | *(none)* | `integration` | C2 shared mutation keeps non Review project registration recovery unchanged |
| `cmd/haeryong/review_cli_test.go:10` | `It` | `unit` | *(none)* | `unit` | Review CLI maps actions and rejects missing conflicting or unsupported controls |
| `cmd/haeryong/review_cli_test.go:33` | `It` | `unit` | *(none)* | `unit` | C1 Review CLI classifies reconciling receipts as exit six |
| `cmd/haeryong/revisit_cli_test.go:16` | `It` | `integration` | *(none)* | `integration` | Revisit CLI retains the original automatic key and condition after an uncertain server outcome |
| `cmd/haeryong/scan_test.go:8` | `It` | `unit` | *(none)* | `unit` | SCLI01 scan and findings CLI flag validation and request construction |
| `cmd/haeryong/search_authority_test.go:45` | `It` | `persistence` | *(none)* | `persistence` | I3 actual CLI exits 3 when revocation expiry or version.read removal occurs between search slices |
| `cmd/haeryong/search_cli_integration_test.go:20` | `It` | `persistence` | *(none)* | `persistence` | SC14 seeded scoped and owner CLI preserve required safe reasons from real authenticated HTTP |
| `cmd/haeryong/search_cli_test.go:8` | `It` | `unit` | *(none)* | `unit` | SC08 search admits only consumed query flags including explicit empty query |
| `cmd/haeryong/source_cli_assessments_test.go:21` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIAssessmentsCoverageFollowsTheCursor |
| `cmd/haeryong/source_cli_integration_test.go:104` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIProjectsRegisterReplayAndInvalid |
| `cmd/haeryong/source_cli_integration_test.go:138` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIEvidenceVerifyLargeExpectationStagesAndRecovers |
| `cmd/haeryong/source_cli_integration_test.go:479` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIExpectationInterruptedAfterCreateResumesSameUpload |
| `cmd/haeryong/source_cli_integration_test.go:514` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIExpectationInterruptedBeforeFinalPostReplaysConsumerKey |
| `cmd/haeryong/source_cli_observe_test.go:22` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLISourcesObserveRunsReplaysAndRecovers |
| `cmd/haeryong/source_cli_receipts_test.go:25` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIVerifyDefinitiveFailureReleasesPendingKey |
| `cmd/haeryong/source_cli_receipts_test.go:41` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIVerifyLostResponseKeepsPendingKey |
| `cmd/haeryong/source_cli_receipts_test.go:74` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIVerifyServerErrorKeepsPendingKey |
| `cmd/haeryong/source_cli_receipts_test.go:99` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIChangedLargeExpectationFileRejected |
| `cmd/haeryong/source_cli_receipts_test.go:116` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIChangedExpectationAfterInterruptedStagingRejected |
| `cmd/haeryong/source_cli_receipts_test.go:139` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLISourcesApproveLostCommitResponseResumes |
| `cmd/haeryong/source_cli_receipts_test.go:180` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLISourcesApproveDefinitiveCommitFailureReleasesPlan |
| `cmd/haeryong/source_cli_receipts_test.go:210` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLISourcesApproveExplicitKeyReplaysAfterCompletion |
| `cmd/haeryong/source_cli_receipts_test.go:238` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLISourcesApprovePreviewPlanIdAndApprovalsInARow |
| `cmd/haeryong/source_cli_receipts_test.go:274` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLISourcesApproveRejectsInvalidRetentionMode |
| `cmd/haeryong/source_cli_receipts_test.go:290` | `It` | `unit` | *(none)* | `unit` | TestActualCLIExpectationSealWaitEndsOnlyOnOutcome |
| `cmd/haeryong/source_cli_test.go:19` | `It` | *(none)* | `unit` | `unit` | source CLI flag validation :: accepts projects register with its flags |
| `cmd/haeryong/source_cli_test.go:26` | `It` | *(none)* | `unit` | `unit` | source CLI flag validation :: accepts sources status and approve with their flag sets |
| `cmd/haeryong/source_cli_test.go:37` | `It` | *(none)* | `unit` | `unit` | source CLI flag validation :: accepts evidence show and verify with their flags |
| `cmd/haeryong/source_cli_test.go:46` | `It` | *(none)* | `unit` | `unit` | source CLI flag validation :: rejects foreign flags on the new commands |
| `cmd/haeryong/source_cli_test.go:55` | `It` | *(none)* | `unit` | `unit` | source CLI flag validation :: rejects unknown flags in the global parser |
| `cmd/haeryong/source_cli_workflow_test.go:20` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLISourcesApproveMergesAndKeepsSources |
| `cmd/haeryong/source_cli_workflow_test.go:129` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIEvidenceVerifyOmittedKeyRecoversAfterInterrupt |
| `cmd/haeryong/source_cli_workflow_test.go:167` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIEvidenceVerifyChangedRequestSameKeyRejected |
| `cmd/haeryong/source_cli_workflow_test.go:184` | `It` | `persistence` | *(none)* | `persistence` | TestActualCLIScopedExpectationStagingWithoutJobRead |
| `cmd/haeryong/workflow_grants_test.go:21` | `It` | `persistence` | *(none)* | `persistence` | GGR03 actual CLI remembers one scoped credential and frozen secret key journal without owner fallback after revocation |
| `cmd/haeryong/workflow_grants_test.go:101` | `It` | `persistence` | *(none)* | `persistence` | GGR04 actual scoped import CLI completes and recovers the same job and published bytes without widening authority |

#### `./internal/adapters/ai/codex` (56 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/ai/codex/document_purpose_test.go:10` | `It` | `unit` | *(none)* | `unit` | T011ID01 semantic generation identity includes purpose and excludes runtime skill path |
| `internal/adapters/ai/codex/driver_test.go:225` | `It` | `integration` | *(none)* | `integration` | C03 accepts exact delivered input only after ACK and retains only explicit public final output |
| `internal/adapters/ai/codex/driver_test.go:255` | `It` | `integration` | *(none)* | `integration` | C03 refuses API-key, ambiguous auth and disallowed usage before dispatch; unknown quota stays unknown |
| `internal/adapters/ai/codex/driver_test.go:274` | `It` | `integration` | *(none)* | `integration` | C03 EOF after fenced send is unknown and completed unknown-phase output is unavailable |
| `internal/adapters/ai/codex/driver_test.go:291` | `It` | `integration` | *(none)* | `integration` | C03 interrupt ACK alone never confirms cessation; exact backend interrupted does |
| `internal/adapters/ai/codex/driver_test.go:320` | `It` | `unit` | *(none)* | `unit` | C03 semantic identity ignores local read/capture IDs but changes exact bytes and prompt |
| `internal/adapters/ai/codex/driver_test.go:340` | `It` | `integration` | *(none)* | `integration` | C03 status-only reconciliation never loads bodies; policy is rechecked before full history and consumption |
| `internal/adapters/ai/codex/driver_test.go:376` | `It` | `integration` | *(none)* | `integration` | C03 backend auth expiry and quota exhaustion retain normalized failure without fallback |
| `internal/adapters/ai/codex/driver_test.go:391` | `It` | `integration` | *(none)* | `integration` | C03 real owned group ignores TERM, then KILL drains leader/descendant/readers with no false backend completion |
| `internal/adapters/ai/codex/driver_test.go:400` | `It` | `integration` | *(none)* | `integration` | C03 denied KILL and a live owned leader return bounded cleanup uncertainty |
| `internal/adapters/ai/codex/driver_test.go:423` | `It` | `unit` | *(none)* | `unit` | C03 two-input reorder preserves the identical canonical wire order and semantic request |
| `internal/adapters/ai/codex/driver_test.go:468` | `It` | `integration` | *(none)* | `integration` | C03 unsupported text format refuses the affected attempt before dispatch without omitting input |
| `internal/adapters/ai/codex/driver_test.go:481` | `It` | `unit` | *(none)* | `unit` | C03 keeps provider rate/session/context limits distinct from actual exhausted allowance |
| `internal/adapters/ai/codex/driver_test.go:489` | `It` | `integration` | *(none)* | `integration` | C03 cancellation racing accepted-ID registration is rechecked against the owned exact turn |
| `internal/adapters/ai/codex/driver_test.go:507` | `It` | `integration` | *(none)* | `integration` | C03 corrected preflight reports precise refusals and accepts both ordinary documented URLs |
| `internal/adapters/ai/codex/driver_test.go:536` | `It` | `integration` | *(none)* | `integration` | C03 full exact history recovers all final messages and rejects a nonfull response even with a final |
| `internal/adapters/ai/codex/driver_test.go:563` | `It` | `integration` | *(none)* | `integration` | C03 persisted interrupted remains unresolved and never proves cessation |
| `internal/adapters/ai/codex/driver_test.go:576` | `It` | `integration` | *(none)* | `integration` | C03 binary hash and version are refused before app-server startup |
| `internal/adapters/ai/codex/driver_test.go:595` | `It` | `integration` | *(none)* | `integration` | C03 inherited capabilities are bounded declarations and observed connected counts only |
| `internal/adapters/ai/codex/driver_test.go:610` | `It` | `integration` | *(none)* | `integration` | C03 actual unsolicited native request is denied without executing its capability |
| `internal/adapters/ai/codex/driver_test.go:619` | `It` | `integration` | *(none)* | `integration` | C03 completed spool survives caller cancellation but still obeys current payload revocation |
| `internal/adapters/ai/codex/driver_test.go:636` | `It` | `integration` | *(none)* | `integration` | C03 strips only child credential overrides and leaves the parent's test environment intact |
| `internal/adapters/ai/codex/driver_test.go:649` | `It` | `integration` | *(none)* | `integration` | C03 returned permission/CWD/model/effort mismatches refuse the affected request before dispatch |
| `internal/adapters/ai/codex/driver_test.go:668` | `It` | `integration` | *(none)* | `integration` | C03 stalled preflight ends on caller cancellation with no dispatch |
| `internal/adapters/ai/codex/driver_test.go:678` | `It` | `integration` | *(none)* | `integration` | C03 interrupt reservation is once-only and its deadline closes an actually stalled pipe writer |
| `internal/adapters/ai/codex/driver_test.go:713` | `It` | `integration` | *(none)* | `integration` | C03 stalled capability observation cannot fence, while prompt unknown telemetry remains supported |
| `internal/adapters/ai/codex/driver_test.go:730` | `It` | `integration` | *(none)* | `integration` | C03 cancellation before accepted-ID registration unblocks an actual stalled turn frame writer |
| `internal/adapters/ai/codex/driver_test.go:746` | `It` | `integration` | *(none)* | `integration` | C03 exact-ID multipage history excludes poison and missing full output preserves completed metadata |
| `internal/adapters/ai/codex/driver_test.go:780` | `It` | `integration` | *(none)* | `integration` | C03 omitted connected-tool catalog remains unknown rather than zero initialized tools |
| `internal/adapters/ai/codex/driver_test.go:790` | `It` | `integration` | *(none)* | `integration` | C03 malformed terminal envelope cannot complete an owned request |
| `internal/adapters/ai/codex/driver_test.go:819` | `It` | `unit` | *(none)* | `unit` | builds Stage-1 semantic nomination frame with near-limit adaptive cards (>2KiB, <=8KiB) and 64-card batches without duplicating cards or reading explanation objects and enforces <=144KiB cap (TASK-008-02) |
| `internal/adapters/ai/codex/freshness_test.go:48` | `It` | `unit` | *(none)* | `unit` | T-008-03 actual frame supplies the closed source candidate and imported support files without other HTML units |
| `internal/adapters/ai/codex/generation_test.go:217` | `It` | `integration` | *(none)* | `integration` | C04DIR1 controlled native generation discovers one owned skill and captures full ordinary directory only after owned process drain |
| `internal/adapters/ai/codex/generation_test.go:299` | `It` | `integration` | *(none)* | `integration` | C04DIR2 missing disabled altered guidance and unsupported setup refuse dispatch while corrupt completed output never becomes a saved directory |
| `internal/adapters/ai/codex/generation_test.go:318` | `It` | `integration` | *(none)* | `integration` | C04DIR3 exact history reconciliation captures retained owned directory without a second turn and status-only lookup never retrieves it |
| `internal/adapters/ai/codex/generation_test.go:368` | `It` | `integration` | *(none)* | `integration` | C04DIR4 explicit new attempt never mixes old partial tree and produced archive byte corruption fails before consumption |
| `internal/adapters/ai/codex/generation_test.go:416` | `It` | `integration` | *(none)* | `integration` | C04DIR5 controlled actual native frame receives the complete retained large prompt and separately pinned explanation context before matching ACK |
| `internal/adapters/ai/codex/generation_test.go:542` | `It` | `integration` | *(none)* | `integration` | C04DIR6 whole-version generation delivers every immutable directory entry before matching native ACK without source observations |
| `internal/adapters/ai/codex/generation_test.go:612` | `It` | `unit` | *(none)* | `unit` | C04FRAME1 whole-version generation refuses revoked or corrupt immutable context before dispatch and removes its incomplete frame |
| `internal/adapters/ai/codex/question_test.go:161` | `It` | `unit` | *(none)* | `unit` | T5QFRAME01 whole-version question supplies all directory files beyond a cursor page and preserves exact binary encoding |
| `internal/adapters/ai/codex/question_test.go:202` | `It` | `unit` | *(none)* | `unit` | T5QFRAME02 page-region question supplies its exact page and region metadata without unrelated directory files |
| `internal/adapters/ai/codex/question_test.go:285` | `It` | `unit` | *(none)* | `unit` | T5QFRAME03 question frame stops before dispatch when current authority is revoked during complete context delivery |
| `internal/adapters/ai/codex/question_test.go:298` | `It` | `unit` | *(none)* | `unit` | T5QFRAME04 question semantic identity ignores staging IDs but preserves exact anchor context and payload without mutating invocation |
| `internal/adapters/ai/codex/question_test.go:332` | `It` | `integration` | *(none)* | `integration` | T5QDRIVER01 typed question uses actual read-only native permission and complete-frame ACK without generation output or a skill invocation |
| `internal/adapters/ai/codex/question_test.go:368` | `It` | `unit` | *(none)* | `unit` | T5QFRAME05 runtime region without declared metadata supplies exact page and complete context with honest optional enrichment |
| `internal/adapters/ai/codex/recovery_test.go:19` | `It` | `integration` | *(none)* | `integration` | C03W4 completed full-history RPC and spool failures preserve recoverable exact identity |
| `internal/adapters/ai/codex/recovery_test.go:50` | `It` | `unit` | *(none)* | `unit` | C03W4 complete-write ACK fallback retains buffered identity and rejects absent malformed or error responses |
| `internal/adapters/ai/codex/recovery_test.go:80` | `It` | `unit` | *(none)* | `unit` | C03W4 submit accepts ACK only after the entire frame and keeps buffered EOF/cancel responses |
| `internal/adapters/ai/codex/recovery_test.go:121` | `It` | `integration` | *(none)* | `integration` | C03W4 every early preflight and fence exit closes owned transport without fabricating audit identity |
| `internal/adapters/ai/codex/recovery_test.go:139` | `It` | `integration` | *(none)* | `integration` | C03W4 initialization disclosure audit and frame failures retain truthful available cleanup only |
| `internal/adapters/ai/codex/recovery_test.go:199` | `It` | `unit` | *(none)* | `unit` | C03W4 caller stop after known completion stays pending but actual payload refusal stays unavailable |
| `internal/adapters/ai/codex/recovery_test.go:224` | `It` | `integration` | *(none)* | `integration` | C03W4 conflicting reliable full-history terminal is explicit without erasing the known completed metadata |
| `internal/adapters/ai/codex/recovery_test.go:237` | `It` | `integration` | *(none)* | `integration` | C03W5 internal setup deadline stays local while caller cancellation keeps its own authority |
| `internal/adapters/ai/codex/recovery_test.go:295` | `It` | `integration` | *(none)* | `integration` | C03L6 actual late inspect thread and MCP internal deadlines preserve live caller reason and drain without sending |
| `internal/adapters/ai/codex/recovery_test.go:318` | `It` | `integration` | *(none)* | `integration` | C03L6 actual late MCP caller cancel and caller deadline do not become an internal setup timeout |
| `internal/adapters/ai/codex/recovery_test.go:353` | `It` | `integration` | *(none)* | `integration` | C03L6 pre-audit refusal and no-observation reconciliation report actual local closure without complete native identity |

#### `./internal/adapters/client` (5 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/client/client_test.go:22` | `It` | `integration` | *(none)* | `integration` | TestPendingKResponsePollsOnlyLocalIdentityAndKeepsOther202Kinds |
| `internal/adapters/client/client_test.go:98` | `It` | `integration` | *(none)* | `integration` | TestCredentialOriginProfileBindingAndRedirectNeverForward |
| `internal/adapters/client/client_test.go:165` | `It` | `integration` | *(none)* | `integration` | TestVerifiedDownloadResumesExactRangeAfterInterruptedBody |
| `internal/adapters/client/download_collision_test.go:20` | `It` | `integration` | *(none)* | `integration` | TestCompletePartialRecoversRenameCollisionAfterCurrentHead |
| `internal/adapters/client/events_test.go:22` | `It` | `persistence` | *(none)* | `persistence` | TestPollEventsTraversesActualAuthenticatedBatchesWithNumericSequence |

#### `./internal/adapters/clientstate` (5 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/clientstate/state_test.go:17` | `It` | `unit` | *(none)* | `unit` | TestSnapshotManifestRejectsCompleteRecordPrefix |
| `internal/adapters/clientstate/state_test.go:80` | `It` | `unit` | *(none)* | `unit` | TestSelectedDirectorySwapNeverCapturesOutsideBytes |
| `internal/adapters/clientstate/state_test.go:184` | `It` | `unit` | *(none)* | `unit` | TestSelectedDirectoryOpeningSwapRejectsDifferentInitialIdentity |
| `internal/adapters/clientstate/state_test.go:261` | `It` | `integration` | *(none)* | `integration` | Copies pending command actions survive reload and finishing one never clears another |
| `internal/adapters/clientstate/workflow_test.go:20` | `It` | `unit` | *(none)* | `unit` | GGR04 private pre-dispatch journal preserves one secret and refuses changed library owner request or unsafe file replacement |

#### `./internal/adapters/cockpit` (4 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/cockpit/listener_test.go:27` | `It` | `unit` | *(none)* | `unit` | T-014-02-02 measures the physical socket path in bytes |
| `internal/adapters/cockpit/listener_test.go:32` | `It` | `integration` | *(none)* | `integration` | T-014-02-02 rejects inaccessible directories and foreign socket paths |
| `internal/adapters/cockpit/listener_test.go:52` | `It` | `integration` | *(none)* | `integration` | T-014-02-02 closes mismatched and unknown peers before accepting the verified connection |
| `internal/adapters/cockpit/listener_test.go:91` | `It` | `integration` | *(none)* | `integration` | T-014-02-02 recovers only a recorded and kernel-refused inode under the exclusive lock |

#### `./internal/adapters/content/staging` (10 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/content/staging/directory_test.go:18` | `It` | `unit` | *(none)* | `unit` | GDIR01 captures a complete ordinary output tree through the real ZIP consumer |
| `internal/adapters/content/staging/directory_test.go:64` | `It` | `unit` | *(none)* | `unit` | GDIR02 does not finalize an output archive after current authority or cancellation is lost |
| `internal/adapters/content/staging/directory_test.go:83` | `It` | `unit` | *(none)* | `unit` | GDIR03 detects a changed file and rejects a substituted symlink root without following it |
| `internal/adapters/content/staging/zip_test.go:47` | `It` | `unit` | *(none)* | `unit` | TestZIPPreservesTypedEntriesAndExactNames |
| `internal/adapters/content/staging/zip_test.go:84` | `It` | `unit` | *(none)* | `unit` | TestZIPEncodingUsesFlagsAndUnicodeExtra |
| `internal/adapters/content/staging/zip_test.go:118` | `It` | `unit` | *(none)* | `unit` | TestZIPRejectsPathsCorruptionAndIncompleteConsumption |
| `internal/adapters/content/staging/zip_test.go:162` | `It` | `unit` | *(none)* | `unit` | TestZIPCountAboveClassicLimitAndPrefixedArchive |
| `internal/adapters/content/staging/zip_test.go:202` | `It` | `unit` | *(none)* | `unit` | TestZIPHonorsCancellationAndInvalidUTF8Flag |
| `internal/adapters/content/staging/zip_test.go:220` | `It` | `unit` | *(none)* | `unit` | TestZIPClassicCount65535WithoutZIP64 |
| `internal/adapters/content/staging/zip_test.go:251` | `It` | `unit` | *(none)* | `unit` | TestZIPUnixLiteralBackslashWithStdlibPathGuardEnabled |

#### `./internal/adapters/contentstore` (8 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/contentstore/store_test.go:89` | `It` | `unit` | *(none)* | `unit` | TestStreamDurabilityOrderingAndDuplicateVerification |
| `internal/adapters/contentstore/store_test.go:140` | `It` | `unit` | *(none)* | `unit` | TestPublicationFaultsLeaveRecoverableUnpublishedBytes |
| `internal/adapters/contentstore/store_test.go:210` | `It` | `unit` | *(none)* | `unit` | TestPartialWriteAndInputFailureRetainRecoveryFile |
| `internal/adapters/contentstore/store_test.go:239` | `It` | `unit` | *(none)* | `unit` | TestVerifiedReadDeliversSnapshotAndRejectsDamageBeforeConsumer |
| `internal/adapters/contentstore/store_test.go:273` | `It` | `unit` | *(none)* | `unit` | TestRejectSymlinkHardlinkAndStagingSubstitution |
| `internal/adapters/contentstore/store_test.go:328` | `It` | `unit` | *(none)* | `unit` | TestCancelInputAndDeliveryErrorsNeverSucceed |
| `internal/adapters/contentstore/store_test.go:372` | `It` | `unit` | *(none)* | `unit` | TestPublicationRequiresExactlyOneSuccessfulClosure |
| `internal/adapters/contentstore/store_test.go:402` | `It` | `unit` | *(none)* | `unit` | TestDeleteSyncFailureRetainsRetryableGCBoundary |

#### `./internal/adapters/foundation` (62 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/foundation/copy_context_refs_test.go:14` | `It` | `unit` | *(none)* | `unit` | T-014-05-07 verifies a rev 30 format-1 export and rejects explicit null refs |
| `internal/adapters/foundation/copy_correction_test.go:52` | `It` | `persistence` | *(none)* | `persistence` | CR1 G1 rollback direction survives every actual interrupted move and profile boundary |
| `internal/adapters/foundation/copy_correction_test.go:117` | `It` | `persistence` | *(none)* | `persistence` | CR1 G2 completion-record failure retries without rollback or another rotation |
| `internal/adapters/foundation/copy_correction_test.go:150` | `It` | `persistence` | *(none)* | `persistence` | T-009-01-03 retainBackups never deletes completed backup sets when auto_purge_enabled is false |
| `internal/adapters/foundation/copy_cr2_test.go:81` | `It` | *(none)* | `persistence` | `persistence` | CR2 G2 natural alias receipt namespace :: completed natural |
| `internal/adapters/foundation/copy_cr2_test.go:81` | `It` | *(none)* | `persistence` | `persistence` | CR2 G2 natural alias receipt namespace :: current owner unrelated receipt |
| `internal/adapters/foundation/copy_cr2_test.go:81` | `It` | *(none)* | `persistence` | `persistence` | CR2 G2 natural alias receipt namespace :: unexecuted natural |
| `internal/adapters/foundation/copy_cr2_test.go:110` | `It` | *(none)* | `persistence` | `persistence` | CR2 G8 visible older record adoption must repeat failed parent sync :: alias |
| `internal/adapters/foundation/copy_cr2_test.go:110` | `It` | *(none)* | `persistence` | `persistence` | CR2 G8 visible older record adoption must repeat failed parent sync :: terminal |
| `internal/adapters/foundation/copy_cr2_test.go:112` | `It` | `persistence` | *(none)* | `persistence` | CR2 G1 damaged prior health rollback terminalizes actual failure and admits a later healthy restore |
| `internal/adapters/foundation/copy_cr2_test.go:177` | `It` | `persistence` | *(none)* | `persistence` | CR2 G2 all namespace bindings are preflighted and natural admission cannot follow a foreign alias |
| `internal/adapters/foundation/copy_cr2_test.go:229` | `It` | *(none)* | `persistence` | `persistence` | CR2 G8 every private restore record adoption sync failure refuses acknowledgement :: active journal |
| `internal/adapters/foundation/copy_cr2_test.go:229` | `It` | *(none)* | `persistence` | `persistence` | CR2 G8 every private restore record adoption sync failure refuses acknowledgement :: plan |
| `internal/adapters/foundation/copy_cr2_test.go:275` | `It` | *(none)* | `persistence` | `persistence` | CR2 G1 compound rollback preserves truthful failure across trial and terminal IO faults :: actual trial write boundary |
| `internal/adapters/foundation/copy_cr2_test.go:275` | `It` | *(none)* | `persistence` | `persistence` | CR2 G1 compound rollback preserves truthful failure across trial and terminal IO faults :: external terminal visible unsynced |
| `internal/adapters/foundation/copy_cr2_test.go:275` | `It` | *(none)* | `persistence` | `persistence` | CR2 G1 compound rollback preserves truthful failure across trial and terminal IO faults :: external terminal write boundary |
| `internal/adapters/foundation/copy_cr2_test.go:310` | `It` | `persistence` | *(none)* | `persistence` | CR2 G2 current receipt uncertainty is not negative knowledge and other principals retain their namespaces |
| `internal/adapters/foundation/copy_cr2_test.go:405` | `It` | *(none)* | `persistence` | `persistence` | CR2 G2 incoming owner receipts refuse conflicting aliases before any switch or alias publication :: new application |
| `internal/adapters/foundation/copy_cr2_test.go:405` | `It` | *(none)* | `persistence` | `persistence` | CR2 G2 incoming owner receipts refuse conflicting aliases before any switch or alias publication :: owned staged incoming after interruption |
| `internal/adapters/foundation/copy_cr3_test.go:102` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 every owned physical side fences new aliases :: before moves |
| `internal/adapters/foundation/copy_cr3_test.go:102` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 every owned physical side fences new aliases :: committing |
| `internal/adapters/foundation/copy_cr3_test.go:102` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 every owned physical side fences new aliases :: incoming active |
| `internal/adapters/foundation/copy_cr3_test.go:102` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 every owned physical side fences new aliases :: latest completed alias |
| `internal/adapters/foundation/copy_cr3_test.go:102` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 every owned physical side fences new aliases :: old moved |
| `internal/adapters/foundation/copy_cr3_test.go:102` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 every owned physical side fences new aliases :: profile bound |
| `internal/adapters/foundation/copy_cr3_test.go:102` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 every owned physical side fences new aliases :: rollback incoming active |
| `internal/adapters/foundation/copy_cr3_test.go:102` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 every owned physical side fences new aliases :: rollback incoming saved |
| `internal/adapters/foundation/copy_cr3_test.go:102` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 every owned physical side fences new aliases :: rollback prior absent |
| `internal/adapters/foundation/copy_cr3_test.go:102` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 every owned physical side fences new aliases :: rollback prior active |
| `internal/adapters/foundation/copy_cr3_test.go:102` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 every owned physical side fences new aliases :: rollback profile |
| `internal/adapters/foundation/copy_cr3_test.go:166` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 terminal replay ignores later dataset collisions :: rolled-back failure |
| `internal/adapters/foundation/copy_cr3_test.go:166` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 terminal replay ignores later dataset collisions :: success |
| `internal/adapters/foundation/copy_cr3_test.go:214` | `It` | *(none)* | `persistence` | `persistence` | CR3 G1 admitted staging survives preview TTL with original guards :: changed destination |
| `internal/adapters/foundation/copy_cr3_test.go:214` | `It` | *(none)* | `persistence` | `persistence` | CR3 G1 admitted staging survives preview TTL with original guards :: changed input |
| `internal/adapters/foundation/copy_cr3_test.go:214` | `It` | *(none)* | `persistence` | `persistence` | CR3 G1 admitted staging survives preview TTL with original guards :: foreign staging journal |
| `internal/adapters/foundation/copy_cr3_test.go:214` | `It` | *(none)* | `persistence` | `persistence` | CR3 G1 admitted staging survives preview TTL with original guards :: protected database after expiry |
| `internal/adapters/foundation/copy_cr3_test.go:214` | `It` | *(none)* | `persistence` | `persistence` | CR3 G1 admitted staging survives preview TTL with original guards :: staged bytes after expiry |
| `internal/adapters/foundation/copy_cr3_test.go:246` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 rollback incoming namespace remains owned at failed path :: incoming saved |
| `internal/adapters/foundation/copy_cr3_test.go:246` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 rollback incoming namespace remains owned at failed path :: prior restored |
| `internal/adapters/foundation/copy_cr3_test.go:246` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 rollback incoming namespace remains owned at failed path :: profile restored |
| `internal/adapters/foundation/copy_cr3_test.go:286` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 owned role and profile identity refuse foreign adoption :: incoming identity |
| `internal/adapters/foundation/copy_cr3_test.go:286` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 owned role and profile identity refuse foreign adoption :: prior identity |
| `internal/adapters/foundation/copy_cr3_test.go:286` | `It` | *(none)* | `persistence` | `persistence` | CR3 G2 owned role and profile identity refuse foreign adoption :: profile identity |
| `internal/adapters/foundation/copy_restore_fault_test.go:24` | `It` | `persistence` | *(none)* | `persistence` | T-014-02-08 Copies protected restore resumes each durable switch boundary with protected cockpit audit rows |
| `internal/adapters/foundation/copy_restore_fault_test.go:171` | `It` | `persistence` | *(none)* | `persistence` | Copies restore expired unexecuted plans fail while completed replay ignores expired changed or unavailable input and aliases cannot retarget |
| `internal/adapters/foundation/copy_retention_test.go:176` | `It` | *(none)* | `persistence` | `persistence` | T00905 Foundation Guarded Backup Retirement, Export Overlap, Recovery & Protected Trees :: T00905-P1 backup completion is never opportunistic, refuses checksum-coherent wrong-owned fallback, keeps last verified fallback, and retires older verified backup safely |
| `internal/adapters/foundation/copy_retention_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | T00905 Foundation Guarded Backup Retirement, Export Overlap, Recovery & Protected Trees :: T00905-P3 refuses uncontrolled permissions, FIFO nonblocking passive check, byte-identical replacement, cross-profile export/sidecar overlap, and AbandonCopy Tier-1 lock while allowing sibling export |
| `internal/adapters/foundation/copy_retention_test.go:553` | `It` | *(none)* | `persistence` | `persistence` | T00905 Foundation Guarded Backup Retirement, Export Overlap, Recovery & Protected Trees :: T00905-P3 fault recovery handles pre-custody missing, partial custody deletion, post-unlink reconciliation, 9th due row progress past 8 skipped rows, genuine reopen restart continuation, and post-verification clock re-sample |
| `internal/adapters/foundation/copy_retention_test.go:783` | `It` | *(none)* | `persistence` | `persistence` | T00905 Foundation Guarded Backup Retirement, Export Overlap, Recovery & Protected Trees :: T00905-P4 discovers all four protected authoring and recovery tree classes as indefinite_protected and preserves every byte across enabled retention sweep and GC |
| `internal/adapters/foundation/copy_retention_test.go:904` | `It` | *(none)* | `persistence` | `persistence` | T00905 Foundation Guarded Backup Retirement, Export Overlap, Recovery & Protected Trees :: T00905-P5 attributes post-verify backup policy refusals to exact deciding config revision (EE-T05-C2-R02) and blocks previously admitted overlapping peer exports at resumed staging and publication (EEP-T05-02) |
| `internal/adapters/foundation/foundation_test.go:180` | `It` | `persistence` | *(none)* | `persistence` | TestX14VerifiedReadPinProtectsDeliveryAndCleanup |
| `internal/adapters/foundation/foundation_test.go:250` | `It` | `persistence` | *(none)* | `persistence` | TestX14DurablePinKindsSurviveRestartAndPreventGC |
| `internal/adapters/foundation/foundation_test.go:287` | `It` | `persistence` | *(none)* | `persistence` | TestX14AdoptionReferenceAndConsumerPinCommitBeforeStagingRelease |
| `internal/adapters/foundation/foundation_test.go:382` | `It` | `persistence` | *(none)* | `persistence` | TestX14GCFirstFencesAdoptionUntilFreshDurablePublication |
| `internal/adapters/foundation/foundation_test.go:481` | `It` | `persistence` | *(none)* | `persistence` | TestX17FilesystemAndSQLiteCommitFaultsNeverPublishReadyMetadata |
| `internal/adapters/foundation/foundation_test.go:565` | `It` | `persistence` | *(none)* | `persistence` | TestX17ReopenRejectsDamagedReferencedBytes |
| `internal/adapters/foundation/foundation_test.go:591` | `It` | `persistence` | *(none)* | `persistence` | TestX14GCExecutorDoesNotReuseInflightReservation |
| `internal/adapters/foundation/foundation_test.go:669` | `It` | `persistence` | *(none)* | `persistence` | TestX14GCExecutorReleasesAfterDeleteFailureAndCancellation |
| `internal/adapters/foundation/read_ownership_test.go:15` | `It` | `persistence` | *(none)* | `persistence` | TestReadNeverReleasesPreexistingOwnerPin |
| `internal/adapters/foundation/read_ownership_test.go:42` | `It` | `persistence` | *(none)* | `persistence` | TestOverlappingReadsWithSameDescriptorRemainIndependentlyPinned |
| `internal/adapters/foundation/uploads_test.go:22` | `It` | `persistence` | *(none)* | `persistence` | TestDurableRangeLedgerInterruptionResumeAndNaturalIdentity |
| `internal/adapters/foundation/uploads_test.go:151` | `It` | `persistence` | *(none)* | `persistence` | TestAbandonedRangeHistoryDoesNotRetainOrReviveObjects |

#### `./internal/adapters/gitreader` (28 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/gitreader/changed_paths_test.go:18` | `It` | *(none)* | `integration` | `integration` | changed path listing :: reports changed paths exactly, without C-quoting |
| `internal/adapters/gitreader/changed_paths_test.go:35` | `It` | *(none)* | `integration` | `integration` | changed path listing :: ignores a mode-only change |
| `internal/adapters/gitreader/command_errors_test.go:21` | `It` | *(none)* | `integration` | `integration` | git command termination :: keeps signal termination distinct from missing targets |
| `internal/adapters/gitreader/command_errors_test.go:52` | `It` | *(none)* | `integration` | `integration` | git command termination > classifies the blob process when closing its stream :: a signal is infrastructure failure |
| `internal/adapters/gitreader/command_errors_test.go:53` | `It` | *(none)* | `integration` | `integration` | git command termination > classifies the blob process when closing its stream :: a normal failure remains an early-ended stream |
| `internal/adapters/gitreader/command_errors_test.go:54` | `It` | *(none)* | `integration` | `integration` | git command termination > classifies the blob process when closing its stream :: cancellation takes precedence over the process outcome |
| `internal/adapters/gitreader/command_errors_test.go:57` | `It` | *(none)* | `integration` | `integration` | git command termination :: preserves cancellation for target resolution and the blob pre-check |
| `internal/adapters/gitreader/reader_test.go:65` | `It` | *(none)* | `integration` | `integration` | system git reader :: verifies a pinned commit exists and rejects unknown revisions |
| `internal/adapters/gitreader/reader_test.go:73` | `It` | *(none)* | `integration` | `integration` | system git reader :: streams exact blob bytes at the pinned revision |
| `internal/adapters/gitreader/reader_test.go:85` | `It` | *(none)* | `integration` | `integration` | system git reader :: keeps reading identical bytes while the working tree and branch move |
| `internal/adapters/gitreader/reader_test.go:104` | `It` | *(none)* | `integration` | `integration` | system git reader :: reports missing paths as object-missing facts |
| `internal/adapters/gitreader/reader_test.go:111` | `It` | *(none)* | `integration` | `integration` | system git reader :: rejects unclean repository-relative locations |
| `internal/adapters/gitreader/reader_test.go:130` | `It` | *(none)* | `integration` | `integration` | system git reader > reports a missing HEAD commit as ErrObjectMissing :: unborn HEAD |
| `internal/adapters/gitreader/reader_test.go:131` | `It` | *(none)* | `integration` | `integration` | system git reader > reports a missing HEAD commit as ErrObjectMissing :: missing HEAD object |
| `internal/adapters/gitreader/reader_test.go:134` | `It` | *(none)* | `integration` | `integration` | system git reader :: keeps HEAD execution failures distinct from missing objects |
| `internal/adapters/gitreader/reader_test.go:143` | `It` | *(none)* | `integration` | `integration` | system git reader :: resolves the branch head once and diffs cited paths only |
| `internal/adapters/gitreader/reader_test.go:170` | `It` | *(none)* | `integration` | `integration` | hardened reader environment :: ignores replace refs that would change exact-revision bytes |
| `internal/adapters/gitreader/reader_test.go:185` | `It` | *(none)* | `integration` | `integration` | hardened reader environment :: treats cited paths as literal pathspecs, never magic |
| `internal/adapters/gitreader/reader_test.go:201` | `It` | *(none)* | `integration` | `integration` | infrastructure failures are never source facts :: classifies a missing binary as ErrGitUnavailable (C12) |
| `internal/adapters/gitreader/reader_test.go:230` | `It` | *(none)* | `integration` | `integration` | ceiling and invalid repositories (S10) :: never discovers a parent repository above the approved root |
| `internal/adapters/gitreader/reader_test.go:243` | `It` | *(none)* | `integration` | `integration` | ceiling and invalid repositories (S10) :: supports gitfile checkouts (.git file naming a gitdir) |
| `internal/adapters/gitreader/reader_test.go:266` | `It` | *(none)* | `integration` | `integration` | repository detection and the discovery ceiling :: never discovers the parent repository through an empty .git directory |
| `internal/adapters/gitreader/reader_test.go:278` | `It` | *(none)* | `integration` | `integration` | repository detection and the discovery ceiling :: never discovers the parent repository through a stray HEAD file |
| `internal/adapters/gitreader/reader_test.go:291` | `It` | *(none)* | `integration` | `integration` | repository detection and the discovery ceiling :: rejects a half-built .git directory that git itself would not accept |
| `internal/adapters/gitreader/reader_test.go:302` | `It` | *(none)* | `integration` | `integration` | repository detection and the discovery ceiling :: stops discovery at the resolved parent of a symlinked root |
| `internal/adapters/gitreader/reader_test.go:319` | `It` | *(none)* | `integration` | `integration` | repository detection and the discovery ceiling :: resolves a linked worktree through its common dir |
| `internal/adapters/gitreader/reader_test.go:332` | `It` | *(none)* | `integration` | `integration` | repository detection and the discovery ceiling :: accepts a bare repository root |
| `internal/adapters/gitreader/root_errors_test.go:28` | `It` | *(none)* | `integration` | `integration` | checkout read failures :: propagates an unreadable checkout instead of calling it missing |

#### `./internal/adapters/http/auth` (74 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:75` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: missing authentication |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:76` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: expired session |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:77` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: revoked session |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:79` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: invalid request |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:80` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: scope denied |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:81` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: target absent |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:82` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: stale validator |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:83` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: operation conflict |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:84` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: operation needs reconciliation |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:85` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: infrastructure unavailable |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:86` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: missing input precondition |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:88` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: origin rejected |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:89` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: rate limited |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:90` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: transition rejected |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:91` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: render receipt session closed |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:92` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: render receipt delivery revoked |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:93` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: render receipt session absent |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:94` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: capability fallback |
| `internal/adapters/http/auth/cockpit_error_audit_test.go:95` | `It` | *(none)* | `unit` | `unit` | Cockpit auth error mapping :: AI disabled |
| `internal/adapters/http/auth/cockpit_test.go:51` | `It` | `unit` | *(none)* | `unit` | T-014-02-03 and -06 audit by server request ID before dispatch and isolate I2 authority |
| `internal/adapters/http/auth/cockpit_test.go:114` | `It` | `persistence` | *(none)* | `persistence` | T-014-02 refuses and persists a request ID for OPTIONS * on the real cockpit socket |
| `internal/adapters/http/auth/cockpit_test.go:159` | `It` | `unit` | *(none)* | `unit` | T-014-02-06 drops invalid fields independently and bounds exact I2 syntax |
| `internal/adapters/http/auth/cockpit_test.go:176` | `It` | `unit` | *(none)* | `unit` | T-014-02-07 reports the old epoch even when the sequence exceeds the restored head |
| `internal/adapters/http/auth/cockpit_test.go:186` | `It` | `unit` | *(none)* | `unit` | T-014-05-03 audits invalid context headers before rejecting and passes a bounded valid carrier |
| `internal/adapters/http/auth/cockpit_test.go:223` | `It` | `unit` | *(none)* | `unit` | T-014-05-03 accepts a 4096-byte context header independently of its longer JSON representation |
| `internal/adapters/http/auth/cockpit_test.go:241` | `It` | `unit` | *(none)* | `unit` | T-014-05-03 rejects a seventeenth explicit ref even when the socket header repeats a body ref |
| `internal/adapters/http/auth/handler_test.go:176` | `It` | `persistence` | *(none)* | `persistence` | TestProductionHostOriginAndHeaderBearerBoundary |
| `internal/adapters/http/auth/handler_test.go:209` | `It` | `persistence` | *(none)* | `persistence` | TestProductionPairingDecisionCASAndAuthFirstReplay |
| `internal/adapters/http/auth/handler_test.go:255` | `It` | `persistence` | *(none)* | `persistence` | TestProductionApproveRejectRaceOneWinner |
| `internal/adapters/http/auth/handler_test.go:276` | `It` | `persistence` | *(none)* | `persistence` | TestProductionSingleUsePollAndRevokedActiveStream |
| `internal/adapters/http/auth/handler_test.go:321` | `It` | `persistence` | *(none)* | `persistence` | TestTrustedShellContainsNoPrivateAuthority |
| `internal/adapters/http/auth/handler_test.go:348` | `It` | `persistence` | *(none)* | `persistence` | TestShellServesCompiledAppOnRegistryRoutesWithDefaultsInjection |
| `internal/adapters/http/auth/handler_test.go:380` | `It` | `persistence` | *(none)* | `persistence` | TestStrictAuthenticationControlObjectsAndMutationHeaders |
| `internal/adapters/http/auth/handler_test.go:445` | `It` | `persistence` | *(none)* | `persistence` | TestProductionReceiptReplayRechecksCurrentVisibility |
| `internal/adapters/http/auth/handler_test.go:496` | `It` | `persistence` | *(none)* | `persistence` | TestProductionEventReplayWireAndResync |
| `internal/adapters/http/auth/handler_test.go:693` | `It` | *(none)* | `persistence` | `persistence` | Restored event replay and resync :: cursorless current history |
| `internal/adapters/http/auth/handler_test.go:694` | `It` | *(none)* | `persistence` | `persistence` | Restored event replay and resync :: valid current resume |
| `internal/adapters/http/auth/handler_test.go:695` | `It` | *(none)* | `persistence` | `persistence` | Restored event replay and resync :: prior namespace's adjacent sequence |
| `internal/adapters/http/auth/handler_test.go:696` | `It` | *(none)* | `persistence` | `persistence` | Restored event replay and resync :: old epoch |
| `internal/adapters/http/auth/handler_test.go:697` | `It` | *(none)* | `persistence` | `persistence` | Restored event replay and resync :: expired current cursor |
| `internal/adapters/http/auth/handler_test.go:698` | `It` | *(none)* | `persistence` | `persistence` | Restored event replay and resync :: true interior gap |
| `internal/adapters/http/auth/handler_test.go:699` | `It` | *(none)* | `persistence` | `persistence` | Restored event replay and resync :: empty current epoch with retained history |
| `internal/adapters/http/auth/handler_test.go:700` | `It` | *(none)* | `persistence` | `persistence` | Restored event replay and resync :: empty explicit header zero |
| `internal/adapters/http/auth/handler_test.go:701` | `It` | *(none)* | `persistence` | `persistence` | Restored event replay and resync :: empty explicit query zero |
| `internal/adapters/http/auth/handler_test.go:702` | `It` | *(none)* | `persistence` | `persistence` | Restored event replay and resync :: unavailable prefix after issued header zero |
| `internal/adapters/http/auth/handler_test.go:703` | `It` | *(none)* | `persistence` | `persistence` | Restored event replay and resync :: unavailable prefix after issued query zero |
| `internal/adapters/http/auth/handler_test.go:704` | `It` | *(none)* | `persistence` | `persistence` | Restored event replay and resync :: uncertain restored history after header zero |
| `internal/adapters/http/auth/handler_test.go:705` | `It` | *(none)* | `persistence` | `persistence` | Restored event replay and resync :: uncertain restored history after query zero |
| `internal/adapters/http/auth/handler_test.go:706` | `It` | *(none)* | `persistence` | `persistence` | Restored event replay and resync :: future cursor |
| `internal/adapters/http/auth/handler_test.go:707` | `It` | *(none)* | `persistence` | `persistence` | Restored event replay and resync :: malformed cursor |
| `internal/adapters/http/auth/handler_test.go:798` | `It` | *(none)* | `persistence` | `persistence` | Zero-position live event continuity :: new sequence one is delivered |
| `internal/adapters/http/auth/handler_test.go:799` | `It` | *(none)* | `persistence` | `persistence` | Zero-position live event continuity :: new sequence prefix loss requires resync |
| `internal/adapters/http/auth/handler_test.go:800` | `It` | *(none)* | `persistence` | `persistence` | Zero-position live event continuity :: restored sequence origin is uncertain |
| `internal/adapters/http/auth/handler_test.go:801` | `It` | *(none)* | `persistence` | `persistence` | Zero-position live event continuity :: restored sequence prefix loss requires resync |
| `internal/adapters/http/auth/handler_test.go:803` | `It` | `persistence` | *(none)* | `persistence` | TestPassiveEventStreamHonorsConfiguredIdleExpiry |
| `internal/adapters/http/auth/handler_test.go:879` | `It` | `persistence` | *(none)* | `persistence` | TestFutureCapabilitiesAndUnknownRoutesHaveDistinctErrors |
| `internal/adapters/http/auth/handler_test.go:965` | `It` | `persistence` | *(none)* | `persistence` | TestEventDeliveryRechecksLaterBatchTargetAfterDelayedWrite |
| `internal/adapters/http/auth/handler_test.go:1077` | `It` | `persistence` | *(none)* | `persistence` | TestCommonListEnvelopesPreserveItemsAndValidators |
| `internal/adapters/http/auth/handler_test.go:1161` | `It` | `persistence` | *(none)* | `persistence` | TestSessionValidatorsTrackTouchRevocationAndDerivedExpiry |
| `internal/adapters/http/auth/handler_test.go:1253` | `It` | `persistence` | *(none)* | `persistence` | TestJobListSingleAndCancelValidatorsUseDurableRevision |
| `internal/adapters/http/auth/handler_test.go:1315` | `It` | `persistence` | *(none)* | `persistence` | TestCORSRequestBindingAllowedResponseVerifiedExposedForFreshProof |
| `internal/adapters/http/auth/handler_test.go:1344` | `It` | `persistence` | *(none)* | `persistence` | TestPrivateIngressRendererOriginsCSPNormalizedHostOriginAndExplicit443Policy |
| `internal/adapters/http/auth/handler_test.go:1440` | `It` | `persistence` | *(none)* | `persistence` | TestPassiveReadHeaderPreservesIdleActivityAndRejectsInvalidUsage |
| `internal/adapters/http/auth/handler_test.go:1493` | `It` | `persistence` | *(none)* | `persistence` | TestFutureRoutesDisabledAIReadParityAndGetOnlyVerificationHead |
| `internal/adapters/http/auth/handler_test.go:1596` | `It` | `persistence` | *(none)* | `persistence` | TestAIDisabledFallbackReasonAndResumeJobGuard |
| `internal/adapters/http/auth/provider_jobs_test.go:38` | `It` | `persistence` | *(none)* | `persistence` | PA44 actual HTTP provider resume survives requesting-client exit and session revocation with authorized event replay and protected projection |
| `internal/adapters/http/auth/provider_jobs_test.go:115` | `It` | `persistence` | *(none)* | `persistence` | PA45 HTTP provider cancel preserves unknown outcome and every cancelled resume decision or nonowner admission uses the required error boundary |
| `internal/adapters/http/auth/provider_jobs_test.go:194` | `It` | `persistence` | *(none)* | `persistence` | PA11 owner resume uses exact generation and validator, preserves receipt replay and denies unauthenticated access |
| `internal/adapters/http/auth/provider_jobs_test.go:233` | `It` | `persistence` | *(none)* | `persistence` | PA16 C03HTTP hidden provider targets retain minimal owner status and reconcile-only receipts without payload access |
| `internal/adapters/http/auth/provider_jobs_test.go:324` | `It` | `persistence` | *(none)* | `persistence` | PA29 terminal provider status accounts older uncertainty and keeps validators consistent for explicit reconciliation and replay |
| `internal/adapters/http/auth/provider_jobs_test.go:420` | `It` | `persistence` | *(none)* | `persistence` | PA64 HTTP stale saved continuation is a permanent invalid transition after precondition and authentication checks |
| `internal/adapters/http/auth/provider_jobs_test.go:490` | `It` | `persistence` | *(none)* | `persistence` | PA80 actual HTTP cancel after Store reopen commits normalization and cancellation once with receipt replay |
| `internal/adapters/http/auth/provider_jobs_test.go:576` | `It` | `persistence` | *(none)* | `persistence` | PA81 HTTP orphan-only deduplicated saved results return permanent409 without retry advice and preserve refusal precedence |
| `internal/adapters/http/auth/references_test.go:29` | `It` | `unit` | *(none)* | `unit` | RF08 starts the reference deadline before the outer auth Guard and suppresses HEAD errors |

#### `./internal/adapters/http/configuration` (17 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/http/configuration/cockpit_error_audit_test.go:95` | `It` | *(none)* | `unit` | `unit` | Cockpit configuration error mapping :: missing authentication |
| `internal/adapters/http/configuration/cockpit_error_audit_test.go:96` | `It` | *(none)* | `unit` | `unit` | Cockpit configuration error mapping :: expired session |
| `internal/adapters/http/configuration/cockpit_error_audit_test.go:97` | `It` | *(none)* | `unit` | `unit` | Cockpit configuration error mapping :: revoked session |
| `internal/adapters/http/configuration/cockpit_error_audit_test.go:99` | `It` | *(none)* | `unit` | `unit` | Cockpit configuration error mapping :: invalid request |
| `internal/adapters/http/configuration/cockpit_error_audit_test.go:100` | `It` | *(none)* | `unit` | `unit` | Cockpit configuration error mapping :: scope denied |
| `internal/adapters/http/configuration/cockpit_error_audit_test.go:101` | `It` | *(none)* | `unit` | `unit` | Cockpit configuration error mapping :: target absent |
| `internal/adapters/http/configuration/cockpit_error_audit_test.go:102` | `It` | *(none)* | `unit` | `unit` | Cockpit configuration error mapping :: stale validator |
| `internal/adapters/http/configuration/cockpit_error_audit_test.go:103` | `It` | *(none)* | `unit` | `unit` | Cockpit configuration error mapping :: operation conflict |
| `internal/adapters/http/configuration/cockpit_error_audit_test.go:104` | `It` | *(none)* | `unit` | `unit` | Cockpit configuration error mapping :: operation needs reconciliation |
| `internal/adapters/http/configuration/cockpit_error_audit_test.go:105` | `It` | *(none)* | `unit` | `unit` | Cockpit configuration error mapping :: infrastructure unavailable |
| `internal/adapters/http/configuration/cockpit_error_audit_test.go:106` | `It` | *(none)* | `unit` | `unit` | Cockpit configuration error mapping :: missing input precondition |
| `internal/adapters/http/configuration/cockpit_error_audit_test.go:108` | `It` | *(none)* | `unit` | `unit` | Cockpit configuration error mapping :: configuration plan stale |
| `internal/adapters/http/configuration/cockpit_error_audit_test.go:109` | `It` | *(none)* | `unit` | `unit` | Cockpit configuration error mapping :: invalid configuration value |
| `internal/adapters/http/configuration/cockpit_error_audit_test.go:110` | `It` | *(none)* | `unit` | `unit` | Cockpit configuration error mapping :: invalid retention policy |
| `internal/adapters/http/configuration/status_test.go:91` | `It` | *(none)* | `persistence` | `persistence` | status source section :: fails the status request on a source-summary storage error |
| `internal/adapters/http/configuration/status_test.go:111` | `It` | `persistence` | *(none)* | `persistence` | T5QSTATUS01 status reports honest AI-disabled, fail-closed, and enabled provider and scheduler states |
| `internal/adapters/http/configuration/status_test.go:264` | `It` | `persistence` | *(none)* | `persistence` | T1S1AICTRL01 configuration plan commit restart replay legacy and HTTP ai toggle |

#### `./internal/adapters/http/imports` (55 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/http/imports/boundary_test.go:20` | `It` | `persistence` | *(none)* | `persistence` | TestHTTPUploadStrictKeysControlHeadersAndDigest |
| `internal/adapters/http/imports/boundary_test.go:96` | `It` | `persistence` | *(none)* | `persistence` | TestOwnerDiscoversAndAbandonsAfterOriginatingSessionRevocation |
| `internal/adapters/http/imports/boundary_test.go:147` | `It` | `persistence` | *(none)* | `persistence` | TestUploadCompleteRequiresEveryFinalRangeAndCorruptZIPStaysUnpublished |
| `internal/adapters/http/imports/boundary_test.go:198` | `It` | `persistence` | *(none)* | `persistence` | TestHTTPControlUnicodeNeverSilentlyReplacesNames |
| `internal/adapters/http/imports/boundary_test.go:222` | `It` | `persistence` | *(none)* | `persistence` | TestHTTPUploadSelectionNamePresenceAndNullableSummary |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:79` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: missing authentication |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:80` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: expired session |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:81` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: revoked session |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:83` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: invalid request |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:84` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: scope denied |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:85` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: target absent |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:86` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: stale validator |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:87` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: operation conflict |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:88` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: operation needs reconciliation |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:89` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: infrastructure unavailable |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:90` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: missing input precondition |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:92` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: no space |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:93` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: disk quota |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:94` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: memory exhausted |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:95` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: file permission |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:96` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: file I/O |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:97` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: read-only filesystem |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:98` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: interrupted body |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:99` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: request canceled |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:100` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: request deadline |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:102` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: origin rejected |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:103` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: missing header |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:104` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: transition rejected |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:105` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: changed input |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:106` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: digest mismatch |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:107` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: invalid package |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:108` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: version conflict |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:109` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: explicit immutable version conflict |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:110` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: feature unavailable |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:111` | `It` | *(none)* | `unit` | `unit` | Cockpit import error mapping :: cross-device I/O |
| `internal/adapters/http/imports/cockpit_error_audit_test.go:114` | `It` | `unit` | *(none)* | `unit` | keeps the question-refusal receipt envelope and its private principal detail |
| `internal/adapters/http/imports/crossvolume_test.go:19` | `It` | `persistence` | *(none)* | `persistence` | TestActualHTTPInputFromDifferentMountedFilesystem |
| `internal/adapters/http/imports/drafts_decoupling_test.go:119` | `It` | `persistence` | *(none)* | `persistence` | TestImportsDraftsDecouplingAndFailClosedAIGuards |
| `internal/adapters/http/imports/handler_test.go:438` | `It` | `persistence` | *(none)* | `persistence` | TestActualAuthorizedResultDirectoryHTTPPublicationAndRestart |
| `internal/adapters/http/imports/handler_test.go:480` | `It` | `persistence` | *(none)* | `persistence` | TestActualUploadChunkIdentityResumeAndPolicy |
| `internal/adapters/http/imports/handler_test.go:514` | `It` | `persistence` | *(none)* | `persistence` | TestActualZIPAndSingleFileTypedEntries |
| `internal/adapters/http/imports/handler_test.go:573` | `It` | `persistence` | *(none)* | `persistence` | TestImportsPassiveReadHeaderPreservesIdleAndRejectsInvalidUsage |
| `internal/adapters/http/imports/io_fault_test.go:23` | `It` | `persistence` | *(none)* | `persistence` | TestActualHTTPResourceFaultNeverAcknowledgesUndurableRange |
| `internal/adapters/http/imports/io_fault_test.go:80` | `It` | `persistence` | *(none)* | `persistence` | TestActualHandlerInterruptedBodyReportsRecoverableTransfer |
| `internal/adapters/http/imports/json_test.go:23` | `It` | `unit` | *(none)* | `unit` | TestInlineMetadataStreamsExactBytesAboveFormerEnvelope |
| `internal/adapters/http/imports/json_test.go:71` | `It` | `unit` | *(none)* | `unit` | TestImportControlParsingRejectsAmbiguityAndCleansSpool |
| `internal/adapters/http/imports/json_test.go:96` | `It` | `unit` | *(none)* | `unit` | TestValidationClosedInputAndImportOmissionMarkers |
| `internal/adapters/http/imports/json_test.go:112` | `It` | `unit` | *(none)* | `unit` | T-014-05-03 import correlation array is bounded and rejects null and duplicate decoded keys |
| `internal/adapters/http/imports/metadata_test.go:24` | `It` | `persistence` | *(none)* | `persistence` | TestActualHTTPMetadataReferenceAndInlineBytesShareReplayIdentity |
| `internal/adapters/http/imports/metadata_test.go:91` | `It` | `persistence` | *(none)* | `persistence` | TestActualHTTPMalformedMetadataHasFieldDiagnosticAndRetainsSealedPayload |
| `internal/adapters/http/imports/metadata_test.go:127` | `It` | `persistence` | *(none)* | `persistence` | TestActualHTTPMetadataSemanticNegativesPreserveReusablePayload |
| `internal/adapters/http/imports/metadata_test.go:216` | `It` | `persistence` | *(none)* | `persistence` | TestActualHTTPFailedImportMetadataReferenceReplayAfterAbandonAndGC |
| `internal/adapters/http/imports/purposes_test.go:16` | `It` | `persistence` | *(none)* | `persistence` | TestActualHTTPOpaquePurposeTransportAndSealedValidation |
| `internal/adapters/http/imports/purposes_test.go:74` | `It` | `persistence` | *(none)* | `persistence` | TestHTTPListsUseSummaryAndCanonicalRangePinEnvelopes |
| `internal/adapters/http/imports/replay_test.go:13` | `It` | `persistence` | *(none)* | `persistence` | TestActualHTTPResponseLossReplaysOriginalImportWithoutDuplicatePublication |

#### `./internal/adapters/http/renderer` (25 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/http/renderer/handler_test.go:274` | `It` | `persistence` | *(none)* | `persistence` | round-trips an adjacent-CRLF page identity through the real socket and parser |
| `internal/adapters/http/renderer/handler_test.go:305` | `It` | `persistence` | *(none)* | `persistence` | delivers actual verified pages, ranges and authored API-like filenames only under the narrow origin cookie |
| `internal/adapters/http/renderer/handler_test.go:350` | `It` | `persistence` | *(none)* | `persistence` | preserves a transient handoff and active progress but expires idle delivery |
| `internal/adapters/http/renderer/handler_test.go:381` | `It` | `persistence` | *(none)* | `persistence` | allows terminal close after trash and rebinds the sticky origin after shutdown without reviving old delivery |
| `internal/adapters/http/renderer/handler_test.go:424` | `It` | `persistence` | *(none)* | `persistence` | keeps one progressing HTTP response alive beyond its initial lease |
| `internal/adapters/http/renderer/handler_test.go:439` | `It` | `persistence` | *(none)* | `persistence` | redeems a handoff at most once under concurrent requests and permits the reserved consumer to complete |
| `internal/adapters/http/renderer/handler_test.go:494` | `It` | `persistence` | *(none)* | `persistence` | drains an active verified read and releases its durable pin before renderer shutdown returns |
| `internal/adapters/http/renderer/handler_test.go:535` | `It` | `persistence` | *(none)* | `persistence` | rejects corrupted HTML before delivering authored bytes or a success validator |
| `internal/adapters/http/renderer/handler_test.go:552` | `It` | `persistence` | *(none)* | `persistence` | rejects hidden delivery renewal without logging out its valid owner and keeps closed sessions terminal |
| `internal/adapters/http/renderer/handler_test.go:589` | `It` | `persistence` | *(none)* | `persistence` | keeps known owned session close usable from remote ingress while denying renewal there |
| `internal/adapters/http/renderer/handler_test.go:625` | `It` | `persistence` | *(none)* | `persistence` | validates empty render control and operation key before constructing a renderer or creating state |
| `internal/adapters/http/renderer/handler_test.go:646` | `It` | `persistence` | *(none)* | `persistence` | joins concurrent shutdown callers until the active handler and its pin have actually drained |
| `internal/adapters/http/renderer/handler_test.go:691` | `It` | `persistence` | *(none)* | `persistence` | round-trips exact page identity headers over a real socket for CR/LF/Unicode/reserved filenames |
| `internal/adapters/http/renderer/handler_test.go:743` | `It` | `persistence` | *(none)* | `persistence` | keeps authored CSS/classic script encoding rules and original bytes over real HTTP |
| `internal/adapters/http/renderer/handler_test.go:779` | `It` | `persistence` | *(none)* | `persistence` | redirects proven top-level navigations to the public Reader route |
| `internal/adapters/http/renderer/handler_test.go:830` | `It` | `persistence` | *(none)* | `persistence` | supports mapped private HTTPS renderer lifecycle, normalized browser origins, receipt preconditions and revocation |
| `internal/adapters/http/renderer/handler_test.go:1081` | `It` | `persistence` | *(none)* | `persistence` | keeps legacy Reader payload and top-level navigation usable with a stale external cookie |
| `internal/adapters/http/renderer/private_ingress_regressions_test.go:48` | `It` | `persistence` | *(none)* | `persistence` | refuses cold unmapped private controls without a constructor, origin files or receipts |
| `internal/adapters/http/renderer/private_ingress_regressions_test.go:117` | `It` | `persistence` | *(none)* | `persistence` | stops private byte streaming at the next guarded write after route removal or disablement |
| `internal/adapters/http/renderer/writer_test.go:58` | `It` | `unit` | *(none)* | `unit` | releases blocked delivery writes at the lease deadline or cancellation :: lease |
| `internal/adapters/http/renderer/writer_test.go:59` | `It` | `unit` | *(none)* | `unit` | releases blocked delivery writes at the lease deadline or cancellation :: principal end |
| `internal/adapters/http/renderer/writer_test.go:76` | `It` | `unit` | *(none)* | `unit` | fences bounded renderer responses before publishing headers or bytes :: loader, metadata or external redirect GET |
| `internal/adapters/http/renderer/writer_test.go:77` | `It` | `unit` | *(none)* | `unit` | fences bounded renderer responses before publishing headers or bytes :: loader HEAD |
| `internal/adapters/http/renderer/writer_test.go:78` | `It` | `unit` | *(none)* | `unit` | fences bounded renderer responses before publishing headers or bytes :: loader 304 |
| `internal/adapters/http/renderer/writer_test.go:81` | `It` | `unit` | *(none)* | `unit` | interrupts a bounded renderer response already blocked in a write |

#### `./internal/adapters/http/scans` (23 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:74` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: missing authentication |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:75` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: expired session |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:76` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: revoked session |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:78` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: invalid request |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:79` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: scope denied |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:80` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: target absent |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:81` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: stale validator |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:82` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: operation conflict |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:83` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: operation needs reconciliation |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:84` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: infrastructure unavailable |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:85` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: missing input precondition |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:87` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: origin rejected |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:88` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: rate limited |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:89` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: missing header |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:90` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: unavailable scan feature |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:91` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: transition rejected |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:92` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: typed finding transition |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:93` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: typed finding conflict |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:94` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: typed finding version conflict |
| `internal/adapters/http/scans/cockpit_error_audit_test.go:95` | `It` | *(none)* | `unit` | `unit` | Cockpit scan error mapping :: typed finding precondition |
| `internal/adapters/http/scans/handler_test.go:595` | `It` | `integration` | *(none)* | `integration` | handles POST /api/v1/scans receipts, coalescing, unknown-field rejection, and invalid incomplete finding reassessment |
| `internal/adapters/http/scans/handler_test.go:693` | `It` | `integration` | *(none)* | `integration` | allows derived workflow scan.request on POST /api/v1/scans while keeping GET /api/v1/jobs/{id}/findings owner-only |
| `internal/adapters/http/scans/maintenance_report_test.go:11` | `It` | `unit` | *(none)* | `unit` | T06REPORT HTTP registers only read methods and rejects unknown duplicate empty or misplaced controls before store access |

#### `./internal/adapters/http/source` (50 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/http/source/capture_rework_http_test.go:93` | `It` | `persistence` | *(none)* | `persistence` | R1HTTP2 metadata GET HEAD and both diff sides preserve retained reference incomplete and current-policy facts without new reads |
| `internal/adapters/http/source/capture_test.go:24` | `It` | `persistence` | *(none)* | `persistence` | SCAP16 public exact source capture/status/read/HEAD/diff keep hostile HTML inert and enforce current scope before bytes or counts |
| `internal/adapters/http/source/capture_test.go:124` | `It` | `persistence` | *(none)* | `persistence` | SCAP24 changed/missing exact source and corrupt stored bytes return canonical unavailable/integrity errors without payload |
| `internal/adapters/http/source/capture_test.go:199` | `It` | `persistence` | *(none)* | `persistence` | SCAP41 public omitted modes use actual remembered defaults and explicit pinned keeps the old exact bytes |
| `internal/adapters/http/source/capture_test.go:276` | `It` | `persistence` | *(none)* | `persistence` | T4R1F5HTTP pinned files chooser enumerates existing capture metadata and submits exact retained path/read identity through strict HTTP |
| `internal/adapters/http/source/capture_test.go:378` | `It` | `persistence` | *(none)* | `persistence` | T4R1F5PAGE retained chooser keyset pages are complete and source/permission-bound without rereading files |
| `internal/adapters/http/source/cockpit_error_audit_test.go:78` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: missing authentication |
| `internal/adapters/http/source/cockpit_error_audit_test.go:79` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: expired session |
| `internal/adapters/http/source/cockpit_error_audit_test.go:80` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: revoked session |
| `internal/adapters/http/source/cockpit_error_audit_test.go:82` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: invalid request |
| `internal/adapters/http/source/cockpit_error_audit_test.go:83` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: scope denied |
| `internal/adapters/http/source/cockpit_error_audit_test.go:84` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: target absent |
| `internal/adapters/http/source/cockpit_error_audit_test.go:85` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: stale validator |
| `internal/adapters/http/source/cockpit_error_audit_test.go:86` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: operation conflict |
| `internal/adapters/http/source/cockpit_error_audit_test.go:87` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: operation needs reconciliation |
| `internal/adapters/http/source/cockpit_error_audit_test.go:88` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: infrastructure unavailable |
| `internal/adapters/http/source/cockpit_error_audit_test.go:89` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: missing input precondition |
| `internal/adapters/http/source/cockpit_error_audit_test.go:91` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: no space |
| `internal/adapters/http/source/cockpit_error_audit_test.go:92` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: disk quota |
| `internal/adapters/http/source/cockpit_error_audit_test.go:93` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: memory exhausted |
| `internal/adapters/http/source/cockpit_error_audit_test.go:94` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: file permission |
| `internal/adapters/http/source/cockpit_error_audit_test.go:95` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: file I/O |
| `internal/adapters/http/source/cockpit_error_audit_test.go:96` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: read-only filesystem |
| `internal/adapters/http/source/cockpit_error_audit_test.go:97` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: interrupted body |
| `internal/adapters/http/source/cockpit_error_audit_test.go:98` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: request canceled |
| `internal/adapters/http/source/cockpit_error_audit_test.go:99` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: request deadline |
| `internal/adapters/http/source/cockpit_error_audit_test.go:101` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: missing key typed override |
| `internal/adapters/http/source/cockpit_error_audit_test.go:102` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: invalid source location |
| `internal/adapters/http/source/cockpit_error_audit_test.go:103` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: source denied |
| `internal/adapters/http/source/cockpit_error_audit_test.go:104` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: source object missing |
| `internal/adapters/http/source/cockpit_error_audit_test.go:105` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: source root unavailable |
| `internal/adapters/http/source/cockpit_error_audit_test.go:106` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: file missing |
| `internal/adapters/http/source/cockpit_error_audit_test.go:107` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: source changed |
| `internal/adapters/http/source/cockpit_error_audit_test.go:108` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: stored content failed verification |
| `internal/adapters/http/source/cockpit_error_audit_test.go:109` | `It` | *(none)* | `unit` | `unit` | Cockpit source error mapping :: transition rejected |
| `internal/adapters/http/source/cockpit_test.go:12` | `It` | `unit` | *(none)* | `unit` | T-014-02-06 preserves every stored source failure byte and reports the current audit ID in the header |
| `internal/adapters/http/source/handler_test.go:184` | `It` | *(none)* | `persistence` | `persistence` | source HTTP adapter :: registers projects over HTTP with replay and invalid-name rejection (C1) |
| `internal/adapters/http/source/handler_test.go:201` | `It` | *(none)* | `persistence` | `persistence` | source HTTP adapter :: dispatches both POST forms and preserves opaque evidence IDs through the query form (C2) |
| `internal/adapters/http/source/handler_test.go:220` | `It` | *(none)* | `persistence` | `persistence` | source HTTP adapter :: rejects unknown query parameters like the GET alias (C2) |
| `internal/adapters/http/source/handler_test.go:229` | `It` | *(none)* | `persistence` | `persistence` | source HTTP adapter :: answers 428 with details.missing for a missing Idempotency-Key (C11) |
| `internal/adapters/http/source/handler_test.go:239` | `It` | *(none)* | `persistence` | `persistence` | source HTTP adapter :: serves settled failures and their replays as the top-level error envelope (C11) |
| `internal/adapters/http/source/handler_test.go:260` | `It` | *(none)* | `persistence` | `persistence` | source HTTP adapter :: enforces the scoped verification rule over HTTP (C2) |
| `internal/adapters/http/source/handler_test.go:344` | `It` | *(none)* | `persistence` | `persistence` | source HTTP adapter (W2c) :: rejects an empty-named query parameter on POST /projects (E4) |
| `internal/adapters/http/source/handler_test.go:350` | `It` | *(none)* | `persistence` | `persistence` | source HTTP adapter (W2c) :: rejects null expectation fields with 400 (S28) |
| `internal/adapters/http/source/handler_test.go:358` | `It` | *(none)* | `persistence` | `persistence` | source HTTP adapter (W2c) :: hides a foreign upload with 404 before any other check (S22) |
| `internal/adapters/http/source/handler_test.go:387` | `It` | *(none)* | `persistence` | `persistence` | verification history paging across both forms (G12) :: pages through the query alias and the path form with cursor and limit |
| `internal/adapters/http/source/handler_test.go:425` | `It` | *(none)* | `persistence` | `persistence` | observation HTTP adapter :: runs the owner-only observation POST with a durable receipt (M3) |
| `internal/adapters/http/source/handler_test.go:450` | `It` | *(none)* | `persistence` | `persistence` | observation HTTP adapter :: rejects malformed bodies and unknown query parameters (M3) |
| `internal/adapters/http/source/verification_request_test.go:40` | `It` | `persistence` | *(none)* | `persistence` | rejects non-object verification requests before reservation |
| `internal/adapters/http/source/verification_request_test.go:44` | `It` | `persistence` | *(none)* | `persistence` | rejects non-closed verification expectation references before reservation |

#### `./internal/adapters/http/v1` (82 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/http/v1/annotations_test.go:18` | `It` | `persistence` | *(none)* | `persistence` | Annotations B-1 current-context stream stops on owner revocation |
| `internal/adapters/http/v1/boundary_test.go:28` | `It` | `persistence` | *(none)* | `persistence` | TestActualHTTPCapabilitiesDistinguishTransfersFromUnimplementedRenderer |
| `internal/adapters/http/v1/boundary_test.go:80` | `It` | `persistence` | *(none)* | `persistence` | reports only the wired renderer without initializing it and retains attachment fallback after a construction failure |
| `internal/adapters/http/v1/boundary_test.go:122` | `It` | `persistence` | *(none)* | `persistence` | TestRendererIngressClassificationHonestAvailabilityAndDenial |
| `internal/adapters/http/v1/boundary_test.go:237` | `It` | `persistence` | *(none)* | `persistence` | TestActualHTTPExactUnicodeLinksAndRangeValidators |
| `internal/adapters/http/v1/boundary_test.go:372` | `It` | `persistence` | *(none)* | `persistence` | TestActualHTTPTrustedOriginRangePreflight |
| `internal/adapters/http/v1/boundary_test.go:411` | `It` | `persistence` | *(none)* | `persistence` | preserves opaque authored evidence IDs across query and legacy reads |
| `internal/adapters/http/v1/boundary_test.go:478` | `It` | `persistence` | *(none)* | `persistence` | TestActualHTTPFullManifestMetadataAndItemValidators |
| `internal/adapters/http/v1/boundary_test.go:579` | `It` | `persistence` | *(none)* | `persistence` | TestActualHTTPScopedQueriesFilterBeforePaginationAndBindCursor |
| `internal/adapters/http/v1/boundary_test.go:716` | `It` | `persistence` | *(none)* | `persistence` | TestActualHTTPRevocationDuringPinnedVerifiedFileDelivery |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:81` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: missing authentication |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:82` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: expired session |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:83` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: revoked session |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:85` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: invalid request |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:86` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: scope denied |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:87` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: target absent |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:88` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: stale validator |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:89` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: operation conflict |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:90` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: operation needs reconciliation |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:91` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: infrastructure unavailable |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:92` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: missing input precondition |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:94` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: no space |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:95` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: disk quota |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:96` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: memory exhausted |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:97` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: file permission |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:98` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: file I/O |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:99` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: read-only filesystem |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:100` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: request canceled |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:101` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: request deadline |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:103` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: bad query |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:104` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: bad reference |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:105` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: historical target gone |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:106` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: stored content failed verification |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:107` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: missing file |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:108` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: review invalid enum |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:109` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: review invalid request |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:110` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: review invalid transition |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:111` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: review stale validator |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:112` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: configured feature disabled |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:113` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: render session absent |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:114` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: render session closed |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:115` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: render session stale |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:116` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: render delivery revoked |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:117` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: renderer exhausted |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:118` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: renderer bind conflict |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:119` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: renderer transient failure |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:120` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: renderer requires repair |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:121` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: renderer account unsupported |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:122` | `It` | *(none)* | `unit` | `unit` | Cockpit query and renderer error mapping :: renderer ingress unsupported |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:133` | `It` | *(none)* | `unit` | `unit` | Cockpit query 503 normalization :: search timeout |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:134` | `It` | *(none)* | `unit` | `unit` | Cockpit query 503 normalization :: references unavailable |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:135` | `It` | *(none)* | `unit` | `unit` | Cockpit query 503 normalization :: backlink content failed verification |
| `internal/adapters/http/v1/cockpit_error_audit_test.go:144` | `It` | `unit` | *(none)* | `unit` | checks ServeContent seek status and the delivery error envelope helper |
| `internal/adapters/http/v1/handler_test.go:315` | `It` | `persistence` | *(none)* | `persistence` | TestActualExistingDirectoryQueryCursorRangeAndRestart |
| `internal/adapters/http/v1/handler_test.go:431` | `It` | `persistence` | *(none)* | `persistence` | TestPersonalAbsentHTTPWireDefaultsAndPointerLink |
| `internal/adapters/http/v1/handler_test.go:489` | `It` | `persistence` | *(none)* | `persistence` | TestSourceEvidenceVerificationHistoryServesPathFormAlias |
| `internal/adapters/http/v1/handler_test.go:515` | `It` | `persistence` | *(none)* | `persistence` | TestAssessmentsRoutesServeCompositionAndCoverageValidation |
| `internal/adapters/http/v1/handler_test.go:590` | `It` | `persistence` | *(none)* | `persistence` | TestPassiveCapabilitiesAndRenderSessionRenewHonorIdleExpiryWhileOwnerReadsTouch |
| `internal/adapters/http/v1/handler_test.go:746` | `It` | `persistence` | *(none)* | `persistence` | TestPolicyCommitDurableBeforePostCommitGuard503And401ReconcileViaOperationReceipt |
| `internal/adapters/http/v1/handler_test.go:929` | `It` | `persistence` | *(none)* | `persistence` | TestV1PassiveReadHeaderPreservesIdleAndRejectsInvalidUsage |
| `internal/adapters/http/v1/integrity_test.go:17` | `It` | `persistence` | *(none)* | `persistence` | TestActualHTTPStoredCorruptionWithholdsFileAndMetadataAndReleasesPins |
| `internal/adapters/http/v1/lifecycle_test.go:18` | `It` | `persistence` | *(none)* | `persistence` | Lifecycle real trash interrupts an active saved context stream without deleting adoption |
| `internal/adapters/http/v1/overlays_test.go:10` | `It` | `integration` | *(none)* | `integration` | T00804 management reads reject unknown, duplicate and empty query fields before query dispatch |
| `internal/adapters/http/v1/package_test.go:87` | `It` | `persistence` | *(none)* | `persistence` | TestActualPackageArchivePreservesExactTreeBytesAndOrder |
| `internal/adapters/http/v1/package_test.go:146` | `It` | `persistence` | *(none)* | `persistence` | TestActualPackageExportScopeAllowsExportOnlyAndDeniesReadonly |
| `internal/adapters/http/v1/package_test.go:194` | `It` | `persistence` | *(none)* | `persistence` | TestActualPackageMidStreamFailureAbortsConnectionNeverCleanEOF |
| `internal/adapters/http/v1/package_test.go:236` | `It` | `persistence` | *(none)* | `persistence` | TestActualZeroByteEOFFinalAfterRetainedRangesPreservesOriginalBytes |
| `internal/adapters/http/v1/package_test.go:278` | `It` | `persistence` | *(none)* | `persistence` | TestPackageFirstWriteAndFlushErrorsAbortInsteadOfAppendingJSON |
| `internal/adapters/http/v1/package_test.go:317` | `It` | `persistence` | *(none)* | `persistence` | TestActualPackageStreamStopsWhenItsOwnerSessionIsRevoked |
| `internal/adapters/http/v1/provider_test.go:18` | `It` | `persistence` | *(none)* | `persistence` | C03HTTP owner auth/quota status leaves stored files and explicit personal Review usable |
| `internal/adapters/http/v1/provider_test.go:57` | `It` | `persistence` | *(none)* | `persistence` | C03HTTP rejects unauthorized/unsupported provider probes and revocation during the native-independent probe |
| `internal/adapters/http/v1/provider_test.go:98` | `It` | `persistence` | *(none)* | `persistence` | C03HTTP AI disabled rejects GET and HEAD provider status with 503 FEATURE_NOT_READY without probing provider status |
| `internal/adapters/http/v1/provider_test.go:196` | `It` | `persistence` | *(none)* | `persistence` | C03HTTP completed output remains durable and Dispatcher/Reader/Review stay available after audit or cleanup errors |
| `internal/adapters/http/v1/references_test.go:17` | `It` | *(none)* | `unit` | `unit` | reference HTTP contract :: RF08 routes additive reads and rejects closed parameters before dispatch |
| `internal/adapters/http/v1/references_test.go:39` | `It` | *(none)* | `unit` | `unit` | reference HTTP contract :: RF08 keeps every HEAD failure bodyless and nondisclosing |
| `internal/adapters/http/v1/references_test.go:59` | `It` | *(none)* | `unit` | `unit` | reference HTTP contract :: RF08 starts the reference deadline before first product authentication |
| `internal/adapters/http/v1/review_test.go:13` | `It` | `persistence` | *(none)* | `persistence` | C1 Review HTTP preserves a reconciling receipt and returns its public error |
| `internal/adapters/http/v1/search_test.go:16` | `It` | *(none)* | `unit` | `unit` | search HTTP contract :: SC08 validates search-only empty q and closed parameters |
| `internal/adapters/http/v1/search_test.go:28` | `It` | *(none)* | `unit` | `unit` | search HTTP contract :: SC08 HEAD success and failure guards suppress every response byte |
| `internal/adapters/http/v1/search_test.go:48` | `It` | *(none)* | `unit` | `unit` | search HTTP contract :: SC08 search timeout and storage failures are 503 with Retry-After and bodyless HEAD |
| `internal/adapters/http/v1/search_test.go:90` | `It` | `unit` | *(none)* | `unit` | H2 applies the search deadline before the first authentication |
| `internal/adapters/http/v1/source_history_test.go:11` | `It` | `persistence` | *(none)* | `persistence` | keeps both source verification history aliases GET-only without changing other HEAD reads |

#### `./internal/adapters/localcontrol` (22 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/localcontrol/authoring_guard_test.go:21` | `It` | `persistence` | *(none)* | `persistence` | S2AuthoringGuard returns 503 FEATURE_NOT_READY on generate when AuthoringGenerate is nil while non-AI authoring works |
| `internal/adapters/localcontrol/authoring_test.go:23` | `It` | `integration` | *(none)* | `integration` | Task01102 AWC01 verified authoring transport permits progress beyond five seconds and still obeys caller cancellation |
| `internal/adapters/localcontrol/authoring_test.go:66` | `It` | `integration` | *(none)* | `integration` | Task01102 AWC02 verified authoring client accepts queued generation only and rejects other status or invalid proof |
| `internal/adapters/localcontrol/bootstrap_test.go:20` | `It` | `persistence` | *(none)* | `persistence` | TestBootstrapHMACBindsExactDecisionIntent |
| `internal/adapters/localcontrol/cockpit_error_audit_test.go:27` | `It` | `unit` | *(none)* | `unit` | audits the alternate ORIGIN_REJECTED status on the protected copy route |
| `internal/adapters/localcontrol/cockpit_error_audit_test.go:84` | `It` | *(none)* | `unit` | `unit` | Cockpit audit of the protected workflow error shape :: integrity error |
| `internal/adapters/localcontrol/cockpit_error_audit_test.go:85` | `It` | *(none)* | `unit` | `unit` | Cockpit audit of the protected workflow error shape :: capability unavailable |
| `internal/adapters/localcontrol/cockpit_error_audit_test.go:86` | `It` | *(none)* | `unit` | `unit` | Cockpit audit of the protected workflow error shape :: missing precondition |
| `internal/adapters/localcontrol/cockpit_error_audit_test.go:87` | `It` | *(none)* | `unit` | `unit` | Cockpit audit of the protected workflow error shape :: service recovery |
| `internal/adapters/localcontrol/cockpit_test.go:18` | `It` | `integration` | *(none)* | `integration` | T-014-02-02 keeps storage recovery TCP-only and releases TCP if cockpit startup fails |
| `internal/adapters/localcontrol/control_test.go:16` | `It` | `integration` | *(none)* | `integration` | TestReplayAndIdentityMismatchRejected |
| `internal/adapters/localcontrol/control_test.go:65` | `It` | `integration` | *(none)* | `integration` | TestEndpointValidationDoesNotFollowRedirectOrProxy |
| `internal/adapters/localcontrol/control_test.go:90` | `It` | `integration` | *(none)* | `integration` | TestLocalEndpointPortBoundaries |
| `internal/adapters/localcontrol/copy_proof_test.go:12` | `It` | `integration` | *(none)* | `integration` | Copies local proof binds exact body bearer operation profile and instance and refuses unauthenticated peer input |
| `internal/adapters/localcontrol/deadline_test.go:17` | `It` | `integration` | *(none)* | `integration` | TestProductResponseSurvivesControlDeadlineAndStillHonorsCancellation |
| `internal/adapters/localcontrol/workflow_grants_test.go:120` | `It` | `persistence` | *(none)* | `persistence` | GGR05 protected issuer keeps prior project readable but refuses fresh generation body source capture and import effects there |
| `internal/adapters/localcontrol/workflow_grants_test.go:194` | `It` | `persistence` | *(none)* | `persistence` | GGR06 protected selection change does not expand an older import credential or invalidate its accepted import and receipt |
| `internal/adapters/localcontrol/workflow_grants_test.go:239` | `It` | `persistence` | *(none)* | `persistence` | GGR07 protected re-selection preserves original generation replay and accepted scope but fresh output requires both captured and current project |
| `internal/adapters/localcontrol/workflow_grants_test.go:312` | `It` | `persistence` | *(none)* | `persistence` | GGR01 real protected local owner grant replay rotation expiry and revocation preserve stable binding without retaining bearer in receipts |
| `internal/adapters/localcontrol/workflow_grants_test.go:378` | `It` | `persistence` | *(none)* | `persistence` | GGR02 grant proof binds current owner body instance profile library and operation and refuses substitution before mutation |
| `internal/adapters/localcontrol/workflow_grants_test.go:438` | `It` | `persistence` | *(none)* | `persistence` | GGR08 protected workflow inventory above16KiB roundtrips exactly with signed replay and body tamper refusal |
| `internal/adapters/localcontrol/workflow_grants_test.go:494` | `It` | `persistence` | *(none)* | `persistence` | GGR09 workflow preauthentication preserves transient store503 versus session401 and nonowner403 without consuming content |

#### `./internal/adapters/source` (3 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/source/reader_test.go:15` | `It` | `unit` | *(none)* | `unit` | SCAP01 actual opened files keep arbitrary binary bytes and reject outside symlinks and known live paths |
| `internal/adapters/source/reader_test.go:48` | `It` | `unit` | *(none)* | `unit` | SCAP25 protected directory identities fence Git preflight aliases and actual opened case aliases |
| `internal/adapters/source/reader_test.go:77` | `It` | `unit` | *(none)* | `unit` | SCAP26 actual managed factory excludes the native default client bearer store without filename heuristics |

#### `./internal/adapters/sqlite` (418 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/adapters/sqlite/annotation_migration_test.go:11` | `It` | `persistence` | *(none)* | `persistence` | Annotations revision ten upgrade rollback snapshot and declaration refusal |
| `internal/adapters/sqlite/auth_test.go:73` | `It` | `persistence` | *(none)* | `persistence` | TestOwnerSingleUseHashedPersistenceAndRecovery |
| `internal/adapters/sqlite/auth_test.go:162` | `It` | `persistence` | *(none)* | `persistence` | TestPairingDecisionCASReplayAndRedemptionRace |
| `internal/adapters/sqlite/auth_test.go:266` | `It` | `persistence` | *(none)* | `persistence` | TestSessionExpiryPrecommitRollbackAndCurrentReplayVisibility |
| `internal/adapters/sqlite/auth_test.go:357` | `It` | `persistence` | *(none)* | `persistence` | TestReadySchemaTwoRecoveryIncludesExactImmutableCopies |
| `internal/adapters/sqlite/auth_test.go:466` | `It` | `persistence` | *(none)* | `persistence` | TestCurrentSessionRecheckedAfterRealWriterWaitBeforeReceipt |
| `internal/adapters/sqlite/auth_test.go:534` | `It` | `persistence` | *(none)* | `persistence` | TestSchemaTwoForeignKeyDamageCannotProduceCompleteRecoveryOrMigrate |
| `internal/adapters/sqlite/auth_test.go:657` | `It` | `persistence` | *(none)* | `persistence` | TestDurableJobSessionRevisionsAndAtomicCurrentEvents |
| `internal/adapters/sqlite/auth_test.go:823` | `It` | `persistence` | *(none)* | `persistence` | TestStartupRecoveryCommitFailureRollsBackAndRetryAppliesOnce |
| `internal/adapters/sqlite/authoring_test.go:10` | `It` | `persistence` | *(none)* | `persistence` | Task01102 AWM01 populated schema26 upgrade preserves immutable versions and rolls back all new authoring tables together |
| `internal/adapters/sqlite/backlinks_rework_test.go:66` | `It` | *(none)* | `persistence` | `persistence` | BL RR1 deterministic corrections :: F1 rejoins returned references after a target changes between row validation and counts |
| `internal/adapters/sqlite/backlinks_rework_test.go:99` | `It` | *(none)* | `persistence` | `persistence` | BL RR1 deterministic corrections :: F1 refreshes unavailable rows when a target becomes active before counts without rebinding cursors |
| `internal/adapters/sqlite/backlinks_rework_test.go:142` | `It` | *(none)* | `persistence` | `persistence` | BL RR1 deterministic corrections :: F2 compares required inventory/chunks/anchors, keeps empty results and visits selected prefixes only |
| `internal/adapters/sqlite/backlinks_rework_test.go:204` | `It` | *(none)* | `persistence` | `persistence` | BL RR1 deterministic corrections :: F3 reports pending anchor prerequisites as incomplete and missing/ambiguous anchors as complete observations |
| `internal/adapters/sqlite/backlinks_rework_test.go:239` | `It` | *(none)* | `persistence` | `persistence` | BL RR1 deterministic corrections :: F4 rejects same-source covering-key collisions by the NOT INDEXED rowid base and repairs them |
| `internal/adapters/sqlite/backlinks_test.go:116` | `It` | *(none)* | `persistence` | `persistence` | BL C06 intact-definition reverse index :: refuses startup with a reordered reverse-index definition |
| `internal/adapters/sqlite/backlinks_test.go:128` | `It` | *(none)* | `persistence` | `persistence` | BL C06 intact-definition reverse index :: detects real SQL-only content divergence while normal preparation succeeds |
| `internal/adapters/sqlite/backlinks_test.go:224` | `It` | *(none)* | `persistence` | `persistence` | BL selected-scope projections and recovery :: reconciles edges/documents, masks hidden sources and re-enters terminal work with receipts |
| `internal/adapters/sqlite/backlinks_test.go:379` | `It` | *(none)* | `persistence` | `persistence` | BL physical edge slices :: advances across NULL anchors in 64-raw-row slices and seeks exact target scopes |
| `internal/adapters/sqlite/bootstrap_test.go:72` | `It` | `persistence` | *(none)* | `persistence` | TestBootstrapReopenIdentityAndSettings |
| `internal/adapters/sqlite/bootstrap_test.go:92` | `It` | `persistence` | *(none)* | `persistence` | TestBootstrapFaultsReuseOrRollback |
| `internal/adapters/sqlite/bootstrap_test.go:143` | `It` | `persistence` | *(none)* | `persistence` | TestReadyStorageLossNeverCreatesSubstitute |
| `internal/adapters/sqlite/bootstrap_test.go:238` | `It` | `persistence` | *(none)* | `persistence` | TestReadyMarkerFaultAndLegacyUpgrade |
| `internal/adapters/sqlite/bootstrap_test.go:313` | `It` | `persistence` | *(none)* | `persistence` | TestMigrationRecoverySnapshotRetainedOnFailure |
| `internal/adapters/sqlite/bootstrap_test.go:403` | `It` | `persistence` | *(none)* | `persistence` | TestPendingUnknownStorageFailsWithoutNewDatabase |
| `internal/adapters/sqlite/cockpit_audit_test.go:17` | `It` | `persistence` | *(none)* | `persistence` | T-014-02-08 upgrades a populated revision 29 profile losslessly after a fault and retains the pre-migration snapshot |
| `internal/adapters/sqlite/cockpit_audit_test.go:73` | `It` | `persistence` | *(none)* | `persistence` | T-014-02-06 retains protected audit rows across restart without events and ages them through diagnostic data |
| `internal/adapters/sqlite/cockpit_error_audit_test.go:17` | `It` | `unit` | *(none)* | `unit` | audits the inline SQLite capture-recovery receipt |
| `internal/adapters/sqlite/configuration_migration_test.go:43` | `It` | `persistence` | *(none)* | `persistence` | TestConfigurationSchemaFourUpgradePreservesReferencesSessionsAndRecovery |
| `internal/adapters/sqlite/context_refs_migration_test.go:19` | `It` | `persistence` | *(none)* | `persistence` | T-014-05-08 populated revision 30 migrates exact version hashes and receipts and resumes a frozen rev 30 snapshot |
| `internal/adapters/sqlite/context_refs_visibility_test.go:14` | `It` | `persistence` | *(none)* | `persistence` | T-014-05-05 masks refs from hidden-target jobs on direct read, filter and receipt replay |
| `internal/adapters/sqlite/copy_migration_test.go:11` | `It` | `persistence` | *(none)* | `persistence` | Copies revision thirteen migration rollback preserves recovery objects and exact fourteen declarations |
| `internal/adapters/sqlite/copy_snapshot_test.go:23` | `It` | `persistence` | *(none)* | `persistence` | Copy snapshot dedicated VACUUM permits a live store write and keeps one snapshot |
| `internal/adapters/sqlite/copy_snapshot_test.go:72` | `It` | `persistence` | *(none)* | `persistence` | Copies snapshot owner closure deduplicates and crosses every 64 item cursor boundary without omitting missing owners |
| `internal/adapters/sqlite/copy_stop_test.go:154` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop unowned generic ledger retains cancellation recovery and exact noops :: backup queued captured |
| `internal/adapters/sqlite/copy_stop_test.go:154` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop unowned generic ledger retains cancellation recovery and exact noops :: backup queued default |
| `internal/adapters/sqlite/copy_stop_test.go:154` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop unowned generic ledger retains cancellation recovery and exact noops :: backup reopen captured |
| `internal/adapters/sqlite/copy_stop_test.go:154` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop unowned generic ledger retains cancellation recovery and exact noops :: backup reopen default |
| `internal/adapters/sqlite/copy_stop_test.go:154` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop unowned generic ledger retains cancellation recovery and exact noops :: backup running captured |
| `internal/adapters/sqlite/copy_stop_test.go:154` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop unowned generic ledger retains cancellation recovery and exact noops :: backup running default |
| `internal/adapters/sqlite/copy_stop_test.go:154` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop unowned generic ledger retains cancellation recovery and exact noops :: export queued captured |
| `internal/adapters/sqlite/copy_stop_test.go:154` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop unowned generic ledger retains cancellation recovery and exact noops :: export queued default |
| `internal/adapters/sqlite/copy_stop_test.go:154` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop unowned generic ledger retains cancellation recovery and exact noops :: export reopen captured |
| `internal/adapters/sqlite/copy_stop_test.go:154` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop unowned generic ledger retains cancellation recovery and exact noops :: export reopen default |
| `internal/adapters/sqlite/copy_stop_test.go:154` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop unowned generic ledger retains cancellation recovery and exact noops :: export running captured |
| `internal/adapters/sqlite/copy_stop_test.go:154` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop unowned generic ledger retains cancellation recovery and exact noops :: export running default |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: backup abandoned |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: backup capturing |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: backup complete |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: backup copying |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: backup expired |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: backup failed |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: backup interrupted |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: backup publishing |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: backup queued |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: backup restored_paused |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: export abandoned |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: export capturing |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: export complete |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: export copying |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: export expired |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: export failed |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: export interrupted |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: export publishing |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: export queued |
| `internal/adapters/sqlite/copy_stop_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop owned copy preserves checkpoints pins barriers and repeated stop is atomic noop :: export restored_paused |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup array scope |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup array scope unowned |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup dangling |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup duplicate reverse |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup empty |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup empty unowned |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup foreign binding |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup foreign kind |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup indexed binding |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup malformed |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup malformed unowned |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup missing |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup null identity |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup null identity unowned |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup null scope |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup null scope unowned |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup number identity |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup number identity unowned |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup value binding |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: backup value identity |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export array scope |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export array scope unowned |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export dangling |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export duplicate reverse |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export empty |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export empty unowned |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export foreign binding |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export foreign kind |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export indexed binding |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export malformed |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export malformed unowned |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export missing |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export null identity |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export null identity unowned |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export null scope |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export null scope unowned |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export number identity |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export number identity unowned |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export value binding |
| `internal/adapters/sqlite/copy_stop_test.go:264` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop malformed declared or reverse ownership rolls back all effects :: export value identity |
| `internal/adapters/sqlite/copy_stop_test.go:295` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop stale attempts and old linked jobs cannot mutate current copy :: backup |
| `internal/adapters/sqlite/copy_stop_test.go:295` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop stale attempts and old linked jobs cannot mutate current copy :: export |
| `internal/adapters/sqlite/copy_stop_test.go:328` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop commit rollback and reopen retain ownership until durable confirmation :: backup |
| `internal/adapters/sqlite/copy_stop_test.go:328` | `It` | *(none)* | `persistence` | `persistence` | CR5 stop commit rollback and reopen retain ownership until durable confirmation :: export |
| `internal/adapters/sqlite/copy_stop_test.go:360` | `It` | *(none)* | `persistence` | `persistence` | CR5 definite failure and stale finish keep precise copy failure without cancellation :: backup |
| `internal/adapters/sqlite/copy_stop_test.go:360` | `It` | *(none)* | `persistence` | `persistence` | CR5 definite failure and stale finish keep precise copy failure without cancellation :: export |
| `internal/adapters/sqlite/copy_stop_test.go:394` | `It` | *(none)* | `persistence` | `persistence` | CR5 generic finish and linked retry retain kernel revisions without copy ownership :: backup |
| `internal/adapters/sqlite/copy_stop_test.go:394` | `It` | *(none)* | `persistence` | `persistence` | CR5 generic finish and linked retry retain kernel revisions without copy ownership :: export |
| `internal/adapters/sqlite/document_purpose_test.go:11` | `It` | `persistence` | *(none)* | `persistence` | T011M01 schema25 upgrade and interrupted migration retain historical unclassified versions and exact manifest bytes |
| `internal/adapters/sqlite/document_purpose_test.go:68` | `It` | `persistence` | *(none)* | `persistence` | T011M02 startup refuses a missing project-name snapshot column and SQL rejects a malformed persisted classification |
| `internal/adapters/sqlite/finding_C01_test.go:40` | `It` | `persistence` | *(none)* | `persistence` | T00805 C01 independent pre-existing sibling topics and relation remain actionable |
| `internal/adapters/sqlite/finding_C01_test.go:86` | `It` | *(none)* | `persistence` | `persistence` | T00805 C01 rejected Topic reactivation honors current policy and permissions :: permissions |
| `internal/adapters/sqlite/finding_C01_test.go:86` | `It` | *(none)* | `persistence` | `persistence` | T00805 C01 rejected Topic reactivation honors current policy and permissions :: policy |
| `internal/adapters/sqlite/finding_C01_test.go:87` | `It` | `persistence` | *(none)* | `persistence` | T00805 C01 owner-linked approval invalidates stale Undo and Topic PUT |
| `internal/adapters/sqlite/finding_C01_test.go:130` | `It` | `persistence` | *(none)* | `persistence` | T00805 C01 manual new application retains capture and final config with owner reason and replay |
| `internal/adapters/sqlite/finding_C01_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | T00805 C01 current linked material survives owner Undo or rejection :: Topic rejection |
| `internal/adapters/sqlite/finding_C01_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | T00805 C01 current linked material survives owner Undo or rejection :: Undo |
| `internal/adapters/sqlite/finding_C01_test.go:194` | `It` | `persistence` | *(none)* | `persistence` | T00805 C01 nonfocal project permission change during retained verification blocks approval |
| `internal/adapters/sqlite/finding_decision_fixture_test.go:18` | `It` | `persistence` | *(none)* | `persistence` | T00805 two owner-approved links retain exact controlled consumer fixture |
| `internal/adapters/sqlite/finding_decision_guards_test.go:54` | `It` | `persistence` | *(none)* | `persistence` | T00805 rollback includes every linked finding effect memory and receipt |
| `internal/adapters/sqlite/finding_decision_guards_test.go:113` | `It` | `persistence` | *(none)* | `persistence` | T00805 current pin and Topic rejection preserve legal linked history and obsolete classifications |
| `internal/adapters/sqlite/finding_decision_guards_test.go:174` | `It` | `persistence` | *(none)* | `persistence` | T00805 policy changes during pinned retained-byte verification commit blocked failure without effect |
| `internal/adapters/sqlite/finding_decision_guards_test.go:221` | `It` | `persistence` | *(none)* | `persistence` | T00805 exact finding origin and revision survive coalescing replay and stale admission |
| `internal/adapters/sqlite/finding_decision_http_test.go:14` | `It` | `persistence` | *(none)* | `persistence` | T00805 HTTP adapter uses real persisted owner mutations validators and exact replay |
| `internal/adapters/sqlite/finding_decisions_test.go:250` | `It` | *(none)* | `persistence` | `persistence` | T00805 owner approval Undo memory and all-linked revisions :: relation |
| `internal/adapters/sqlite/finding_decisions_test.go:250` | `It` | *(none)* | `persistence` | `persistence` | T00805 owner approval Undo memory and all-linked revisions :: topic/F4 |
| `internal/adapters/sqlite/finding_decisions_test.go:252` | `It` | `persistence` | *(none)* | `persistence` | T00805 propose-only reject persists cross-run stable material identity and stale individual writes cannot overwrite it |
| `internal/adapters/sqlite/finding_repair_test.go:63` | `It` | *(none)* | `persistence` | `persistence` | T00805 owner repair is pending until actual guarded deterministic completion :: current restriction |
| `internal/adapters/sqlite/finding_repair_test.go:63` | `It` | *(none)* | `persistence` | `persistence` | T00805 owner repair is pending until actual guarded deterministic completion :: verified rebuild |
| `internal/adapters/sqlite/freshness_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | T-008-03 persists every captured version before freshness admission gates :: attempt budget with no earlier observation |
| `internal/adapters/sqlite/freshness_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | T-008-03 persists every captured version before freshness admission gates :: later version lifecycle fence with prior capture |
| `internal/adapters/sqlite/freshness_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | T-008-03 persists every captured version before freshness admission gates :: provider removed after one unit, prior observation retained |
| `internal/adapters/sqlite/freshness_test.go:382` | `It` | *(none)* | `persistence` | `persistence` | T-008-03 preserves observation composition across unattempted freshness membership :: an older scan cannot replace a newer observation |
| `internal/adapters/sqlite/freshness_test.go:382` | `It` | *(none)* | `persistence` | `persistence` | T-008-03 preserves observation composition across unattempted freshness membership :: keeps genuine no-observation membership discoverable |
| `internal/adapters/sqlite/freshness_test.go:382` | `It` | *(none)* | `persistence` | `persistence` | T-008-03 preserves observation composition across unattempted freshness membership :: preserves an existing current observation |
| `internal/adapters/sqlite/freshness_test.go:382` | `It` | *(none)* | `persistence` | `persistence` | T-008-03 preserves observation composition across unattempted freshness membership :: retains the latest blocked attempt and earlier C locator |
| `internal/adapters/sqlite/freshness_test.go:384` | `It` | `persistence` | *(none)* | `persistence` | T-008-03 orders published contributions and trigger cutoffs by the full timestamp instant |
| `internal/adapters/sqlite/freshness_test.go:582` | `It` | *(none)* | *(none)* | `<unlabeled>` | T-008-03 explicit completed capture context stays exact and implicit selection stays cited-file bounded :: current provider authority removed |
| `internal/adapters/sqlite/freshness_test.go:582` | `It` | *(none)* | *(none)* | `<unlabeled>` | T-008-03 explicit completed capture context stays exact and implicit selection stays cited-file bounded :: explicit full context |
| `internal/adapters/sqlite/freshness_test.go:582` | `It` | *(none)* | *(none)* | `<unlabeled>` | T-008-03 explicit completed capture context stays exact and implicit selection stays cited-file bounded :: implicit cited files only despite ambient completed capture |
| `internal/adapters/sqlite/freshness_test.go:584` | `It` | `persistence` | *(none)* | `persistence` | T-008-03 freshness-only guarded capture, complete-file provenance, auto history and propose nonapplication |
| `internal/adapters/sqlite/freshness_test.go:737` | `It` | `persistence` | *(none)* | `persistence` | T-008-03 fixed tuple contributions do not sum regions or let older results replace newer page scope |
| `internal/adapters/sqlite/freshness_test.go:773` | `It` | `persistence` | *(none)* | `persistence` | T-008-03 retains every required tuple beyond storage batching and refuses a truncated contribution |
| `internal/adapters/sqlite/freshness_test.go:808` | `It` | `persistence` | *(none)* | `persistence` | T-008-03 offline indirect configuration context is derived from the exact committed observation dependency scope |
| `internal/adapters/sqlite/freshness_test.go:906` | `It` | `persistence` | *(none)* | `persistence` | T-008-03 actually commits the first page then interrupts before the next admission, preserving the full denominator and separate target history |
| `internal/adapters/sqlite/freshness_test.go:1225` | `It` | *(none)* | `persistence` | `persistence` | T-008-03 saved freshness continuation obeys current policy and never repeats Execute :: foreign unit output remains rejected on repeated Continue |
| `internal/adapters/sqlite/freshness_test.go:1225` | `It` | *(none)* | `persistence` | `persistence` | T-008-03 saved freshness continuation obeys current policy and never repeats Execute :: validated saved result resumes without another dispatch |
| `internal/adapters/sqlite/freshness_test.go:1321` | `It` | *(none)* | `persistence` | `persistence` | T-008-03 actual missing or denied source retains unavailable full coverage without dispatch :: approved checkout permission denied |
| `internal/adapters/sqlite/freshness_test.go:1321` | `It` | *(none)* | `persistence` | `persistence` | T-008-03 actual missing or denied source retains unavailable full coverage without dispatch :: missing approved root |
| `internal/adapters/sqlite/freshness_test.go:1323` | `It` | `persistence` | *(none)* | `persistence` | T-008-03 reuses an exact complete retained pinned snapshot after the live files disappear |
| `internal/adapters/sqlite/freshness_test.go:1741` | `It` | *(none)* | `persistence` | `persistence` | E008INT01 exact-key owner decision fences saved freshness apply :: same-key approve after admission |
| `internal/adapters/sqlite/freshness_test.go:1741` | `It` | *(none)* | `persistence` | `persistence` | E008INT01 exact-key owner decision fences saved freshness apply :: unchanged approved key |
| `internal/adapters/sqlite/freshness_test.go:1741` | `It` | *(none)* | `persistence` | `persistence` | E008INT01 exact-key owner decision fences saved freshness apply :: unrelated page-key approve |
| `internal/adapters/sqlite/generation_lifetime_test.go:31` | `It` | `persistence` | *(none)* | `persistence` | GGEN18 typed prompt/context execution pins release only after terminal settled jobs and remain through paused or unknown work |
| `internal/adapters/sqlite/generation_lifetime_test.go:85` | `It` | `persistence` | *(none)* | `persistence` | GGEN19 restored typed prompt/context orphan pins retain unknown and conflict facts and release only after the matching real job settles |
| `internal/adapters/sqlite/generation_test.go:56` | `It` | `persistence` | *(none)* | `persistence` | GGEN01 revision18 migration rolls back atomically and enforces its exact declarations |
| `internal/adapters/sqlite/generation_test.go:96` | `It` | `persistence` | *(none)* | `persistence` | GGEN02 replacement preserves both candidates and rejection prevents late ready mutation |
| `internal/adapters/sqlite/generation_test.go:141` | `It` | `persistence` | *(none)* | `persistence` | GGEN03 failed candidate commit preserves its prior revision history and base |
| `internal/adapters/sqlite/jobs_uploads_test.go:14` | `It` | `persistence` | *(none)* | `persistence` | TestLocalJobReopenGenerationCancelAndLinkedRetry |
| `internal/adapters/sqlite/jobs_uploads_test.go:193` | `It` | `persistence` | *(none)* | `persistence` | TestUploadCheckpointCoalescingCancellationAbandonment |
| `internal/adapters/sqlite/jobs_uploads_test.go:326` | `It` | `persistence` | *(none)* | `persistence` | TestSealedIdenticalCheckpointAndTargetBoundAdoption |
| `internal/adapters/sqlite/jobs_uploads_test.go:388` | `It` | `persistence` | *(none)* | `persistence` | TestUploadPurposeModesEmptyCheckpointAndCancelRecoveryStates |
| `internal/adapters/sqlite/lifecycle_migration_test.go:11` | `It` | `persistence` | *(none)* | `persistence` | Lifecycle revision eleven upgrade rollback snapshot and declaration refusal |
| `internal/adapters/sqlite/lifecycle_migration_test.go:67` | `It` | `persistence` | *(none)* | `persistence` | Lifecycle startup refuses added and changed constraints on every revision twelve column |
| `internal/adapters/sqlite/maintenance_report_test.go:12` | `It` | `persistence` | *(none)* | `persistence` | T06REPORT SQL attributes distinct actual attempts through lineage and excludes proven no-dispatch cancellation |
| `internal/adapters/sqlite/maintenance_report_test.go:51` | `It` | `persistence` | *(none)* | `persistence` | T06REPORT SQL reads only the exact scan published tuples across same-named regions and targets |
| `internal/adapters/sqlite/maintenance_snapshot_batch_test.go:11` | `It` | `persistence` | *(none)* | `persistence` | T06REPORT SQL batches only the captured scan contributions without duplicating members or collapsing target page region provenance |
| `internal/adapters/sqlite/metadata_test.go:17` | `It` | `persistence` | *(none)* | `persistence` | TestCurrentMetadataExactAnchorsInventoryAndPublication |
| `internal/adapters/sqlite/operations_test.go:92` | `It` | *(none)* | `persistence` | `persistence` | Event replay excludes retained prior epochs :: Store.Events |
| `internal/adapters/sqlite/operations_test.go:92` | `It` | *(none)* | `persistence` | `persistence` | Event replay excludes retained prior epochs :: writeTx.Events |
| `internal/adapters/sqlite/operations_test.go:121` | `It` | `persistence` | *(none)* | `persistence` | TestOperationAtomicContentionReplayAndOmissions |
| `internal/adapters/sqlite/operations_test.go:232` | `It` | `persistence` | *(none)* | `persistence` | TestOperationCommitFaultRollsBackAllAndPrincipalNamespace |
| `internal/adapters/sqlite/operations_test.go:292` | `It` | `persistence` | *(none)* | `persistence` | TestReceiptReservationDefinitiveFailureAndCompleted202 |
| `internal/adapters/sqlite/operations_test.go:368` | `It` | `persistence` | *(none)* | `persistence` | TestAuthorityDenialPreventsObjectAdoption |
| `internal/adapters/sqlite/operations_test.go:415` | `It` | `persistence` | *(none)* | `persistence` | TestAuthorityRechecksWriterWaitAndRollsBackPrecommitRevocation |
| `internal/adapters/sqlite/overlays_correction_test.go:14` | `It` | `persistence` | *(none)* | `persistence` | T00804 C01 unavailable AI links redact target and evidence across scope Trash purge backup and focal loss |
| `internal/adapters/sqlite/overlays_correction_test.go:175` | `It` | `persistence` | *(none)* | `persistence` | T00804 C01 topic new records require canonical basis and legacy reads never rewrite missing audit history |
| `internal/adapters/sqlite/overlays_pipeline_test.go:597` | `It` | *(none)* | `persistence` | `persistence` | T00804 guarded production maintenance pipeline applies only effective category modes and never publishes content :: auto with two real guarded offline scan runs |
| `internal/adapters/sqlite/overlays_pipeline_test.go:597` | `It` | *(none)* | `persistence` | `persistence` | T00804 guarded production maintenance pipeline applies only effective category modes and never publishes content :: current restriction prevents captured auto |
| `internal/adapters/sqlite/overlays_pipeline_test.go:597` | `It` | *(none)* | `persistence` | `persistence` | T00804 guarded production maintenance pipeline applies only effective category modes and never publishes content :: disabled stores no category proposals |
| `internal/adapters/sqlite/overlays_pipeline_test.go:597` | `It` | *(none)* | `persistence` | `persistence` | T00804 guarded production maintenance pipeline applies only effective category modes and never publishes content :: propose stores candidates only |
| `internal/adapters/sqlite/overlays_test.go:68` | `It` | `persistence` | *(none)* | `persistence` | T00804 global active semantic key reuses two-run and concurrent-child effects without changing original actor/revision/decision |
| `internal/adapters/sqlite/overlays_test.go:162` | `It` | `persistence` | *(none)* | `persistence` | T00804 AI origin survives controlled owner approval and public HTTP projection while originals/Review remain immutable and hidden evidence is masked |
| `internal/adapters/sqlite/overlays_test.go:275` | `It` | `persistence` | *(none)* | `persistence` | T00804 transaction rollback, coherent backup, protected restore and purge scrub new effect history/linkage without exporting decisions |
| `internal/adapters/sqlite/overlays_test.go:324` | `It` | `persistence` | *(none)* | `persistence` | T00804 populated schema22 upgrades additively and missing active-key DDL refuses startup |
| `internal/adapters/sqlite/provider_coordinator_test.go:92` | `It` | `persistence` | *(none)* | `persistence` | PA14 cancelled uncertain work performs explicit reconciliation without new execution |
| `internal/adapters/sqlite/provider_coordinator_test.go:133` | `It` | `persistence` | *(none)* | `persistence` | PA06 cancel or policy restriction during native startup prevents the external send |
| `internal/adapters/sqlite/provider_coordinator_test.go:159` | `It` | `persistence` | *(none)* | `persistence` | PA07 successful and interrupted outcomes persist actual identities and input observations separately |
| `internal/adapters/sqlite/provider_corrections_test.go:77` | `It` | `persistence` | *(none)* | `persistence` | PA42 real process death during claimed status lookup reclaims pending work including terminal jobs without overlapping live admission |
| `internal/adapters/sqlite/provider_corrections_test.go:261` | `It` | `persistence` | *(none)* | `persistence` | PA39 result persistence barriers isolate cancellation reassignment and current authority before application |
| `internal/adapters/sqlite/provider_corrections_test.go:340` | `It` | `persistence` | *(none)* | `persistence` | PA40 identical and unrelated configuration commits preserve captured work while current project restrictions still fence saved results |
| `internal/adapters/sqlite/provider_corrections_test.go:385` | `It` | `persistence` | *(none)* | `persistence` | PA41 durable missing input pauses without monopolizing the provider slot and nil transport never dispatches |
| `internal/adapters/sqlite/provider_corrections_test.go:419` | `It` | `persistence` | *(none)* | `persistence` | PA43 restored terminal lookups wait for global owner review and explicit job release then the dispatcher collects status-only reconciliation |
| `internal/adapters/sqlite/provider_corrections_test.go:496` | `It` | `persistence` | *(none)* | `persistence` | PA36 protected restore before the original job preserves orphan-only barriers and permits explicit finite status and retry admission |
| `internal/adapters/sqlite/provider_corrections_test.go:554` | `It` | `persistence` | *(none)* | `persistence` | PA37 cancel after a prepared snapshot restore cannot erase same-ID dispatch uncertainty or its identifiers on another restore |
| `internal/adapters/sqlite/provider_corrections_test.go:607` | `It` | `persistence` | *(none)* | `persistence` | PA38 orphan merge preserves independent cancellation terminal identity conflicts and every available result owner |
| `internal/adapters/sqlite/provider_corrections_test.go:635` | `It` | `persistence` | *(none)* | `persistence` | PA47 already settled or settled before lookup status-only carriers never become dispatchable on repeated dispatcher turns |
| `internal/adapters/sqlite/provider_corrections_test.go:691` | `It` | `persistence` | *(none)* | `persistence` | PA49 same-ID live continuation keeps input ownership until its own explicit terminal transition |
| `internal/adapters/sqlite/provider_corrections_test.go:736` | `It` | `persistence` | *(none)* | `persistence` | PA50 local prepared failures cannot settle dispatched uncertainty while a correlated backend failure can |
| `internal/adapters/sqlite/provider_corrections_test.go:839` | `It` | `persistence` | *(none)* | `persistence` | PA51 status admission rejects existing semantic attempts results and retry authority while a fresh carrier commits atomically |
| `internal/adapters/sqlite/provider_corrections_test.go:909` | `It` | `persistence` | *(none)* | `persistence` | PA20 acknowledged acceptance identifiers survive loss of the entire Execute result |
| `internal/adapters/sqlite/provider_corrections_test.go:966` | `It` | `persistence` | *(none)* | `persistence` | PA21 output persistence failure retains accepted identities and pauses without implicit retry |
| `internal/adapters/sqlite/provider_corrections_test.go:992` | `It` | `persistence` | *(none)* | `persistence` | PA22 terminal retry output cannot release inputs while an earlier attempt remains uncertain |
| `internal/adapters/sqlite/provider_corrections_test.go:1110` | `It` | `persistence` | *(none)* | `persistence` | PA25 hidden-target reconciliation requests status only and closes an unexpected output without reading |
| `internal/adapters/sqlite/provider_corrections_test.go:1240` | `It` | `persistence` | *(none)* | `persistence` | PA26 one dispatcher advances local work during a slow provider and drains its owned phase with honest unknown accounting |
| `internal/adapters/sqlite/provider_corrections_test.go:1286` | `It` | `persistence` | *(none)* | `persistence` | PA27 output EOF without explicit backend completion cannot save or apply a result |
| `internal/adapters/sqlite/provider_corrections_test.go:1325` | `It` | `persistence` | *(none)* | `persistence` | PA52 output obtained by explicit reconciliation after actual Store close and reopen remains reusable without redispatch |
| `internal/adapters/sqlite/provider_corrections_test.go:1373` | `It` | `persistence` | *(none)* | `persistence` | PA53 explicit no-call restore facts settle raw prepared ledgers through retention and re-export |
| `internal/adapters/sqlite/provider_corrections_test.go:1416` | `It` | `persistence` | *(none)* | `persistence` | PA54 both retained unknown conflict chains survive union and identical replay without fact growth |
| `internal/adapters/sqlite/provider_corrections_test.go:1458` | `It` | `persistence` | *(none)* | `persistence` | PA55 repeated owner retry reuses exactly one unconsumed generation grant |
| `internal/adapters/sqlite/provider_corrections_test.go:1486` | `It` | `persistence` | *(none)* | `persistence` | PA56 recovered pending lookup commits interrupted to reconciling before external status work |
| `internal/adapters/sqlite/provider_corrections_test.go:1561` | `It` | `persistence` | *(none)* | `persistence` | PA57 unconsumed continuation survives rolled-back claim and honors both last owner-choice directions |
| `internal/adapters/sqlite/provider_corrections_test.go:1607` | `It` | `persistence` | *(none)* | `persistence` | PA59 literal prepared and no-call inventory orders converge and both conflict chains survive ledger-first re-export |
| `internal/adapters/sqlite/provider_corrections_test.go:1692` | `It` | `persistence` | *(none)* | `persistence` | PA60 a restored terminal intent that becomes definite can clear its finite hold without any external operation |
| `internal/adapters/sqlite/provider_corrections_test.go:1753` | `It` | `persistence` | *(none)* | `persistence` | PA61 durable cancellation while Execute is blocked invokes Cancel before late output and never applies it |
| `internal/adapters/sqlite/provider_corrections_test.go:1791` | `It` | `persistence` | *(none)* | `persistence` | PA62 fresh carrier admission isolates captured parent finite-grant predicates and rolls back partial finite admission |
| `internal/adapters/sqlite/provider_corrections_test.go:1897` | `It` | `persistence` | *(none)* | `persistence` | PA63 a real preparation rollback pauses outside WorkJobs while the dispatcher advances eligible provider and local jobs |
| `internal/adapters/sqlite/provider_corrections_test.go:1951` | `It` | `persistence` | *(none)* | `persistence` | PA67 queued continuation restart is reusable but protected restore keeps the old runtime ineligible |
| `internal/adapters/sqlite/provider_corrections_test.go:2011` | `It` | `persistence` | *(none)* | `persistence` | PA68 cancelled and status-carrier restart branches preserve interrupted reconciliation before resolution |
| `internal/adapters/sqlite/provider_corrections_test.go:2084` | `It` | `persistence` | *(none)* | `persistence` | PA70 actual Poll preserves a successful recovered normalization instead of inserting a paused state |
| `internal/adapters/sqlite/provider_corrections_test.go:2109` | `It` | `persistence` | *(none)* | `persistence` | PA71 public cancel normalizes recovered work atomically and preserves an existing cancel generation |
| `internal/adapters/sqlite/provider_corrections_test.go:2184` | `It` | `persistence` | *(none)* | `persistence` | PA72 failed normalization commit leaves interrupted work reconstructible without a direct paused cleanup |
| `internal/adapters/sqlite/provider_corrections_test.go:2246` | `It` | `persistence` | *(none)* | `persistence` | PA73 orphan-only saved results with independently ready bytes refuse continuation as a permanent transition |
| `internal/adapters/sqlite/provider_corrections_test.go:2280` | `It` | `persistence` | *(none)* | `persistence` | PA74 cached Apply rollback reports its local failure rather than unavailable saved bytes |
| `internal/adapters/sqlite/provider_corrections_test.go:2320` | `It` | `persistence` | *(none)* | `persistence` | PA77 actual Dispatcher keeps finite restarted status work reconciling between lookups and never admits retry |
| `internal/adapters/sqlite/provider_corrections_test.go:2400` | `It` | `persistence` | *(none)* | `persistence` | PA78 a single incoming terminal inventory record cannot erase an already retained conflict or grow it on identical replay |
| `internal/adapters/sqlite/provider_migration_test.go:21` | `It` | `persistence` | *(none)* | `persistence` | PA12 revision14 migration fails atomically and upgrades to exact provider declarations |
| `internal/adapters/sqlite/provider_observation_test.go:15` | `It` | `persistence` | *(none)* | `persistence` | PA33 actual first input observation is timed once while capture-only and rejected evidence stay null |
| `internal/adapters/sqlite/provider_observation_test.go:80` | `It` | `persistence` | *(none)* | `persistence` | PA34 final-only actual input evidence receives its first receipt time without accepting a backdated driver stamp |
| `internal/adapters/sqlite/provider_observation_test.go:118` | `It` | `persistence` | *(none)* | `persistence` | PA35 repeated older orphan inventories preserve first observation pairs chronologically without timing legacy evidence |
| `internal/adapters/sqlite/provider_policy_test.go:16` | `It` | `persistence` | *(none)* | `persistence` | PA17 terminal settled attempts release only temporary inputs and retain metadata and result ownership through GC |
| `internal/adapters/sqlite/provider_policy_test.go:101` | `It` | `persistence` | *(none)* | `persistence` | PA18 older prepared snapshots retain newer unknown orphan inputs independently of cancelled temporary pins |
| `internal/adapters/sqlite/provider_policy_test.go:238` | `It` | `persistence` | *(none)* | `persistence` | PA19 fresh IDs cannot bypass equivalent uncertainty but deliberate linked predecessor sets and changed requests can proceed |
| `internal/adapters/sqlite/provider_policy_test.go:273` | `It` | `persistence` | *(none)* | `persistence` | PA24 protected same-ID restore composes review and linked retry without reviving cancellation |
| `internal/adapters/sqlite/provider_recovery_test.go:34` | `It` | `persistence` | *(none)* | `persistence` | C03W4 completed-pending primary facts survive selective audit failure and cold reopen lookup/continue never Execute |
| `internal/adapters/sqlite/provider_recovery_test.go:137` | `It` | `persistence` | *(none)* | `persistence` | C03W4 real cancel and epoch refusal during copy/apply are ordinary while disk failures remain visible |
| `internal/adapters/sqlite/provider_recovery_test.go:243` | `It` | `persistence` | *(none)* | `persistence` | C03W4 pre-dispatch cleanup failure retains prepared refusal and only complete truthful audit |
| `internal/adapters/sqlite/provider_recovery_test.go:278` | `It` | `persistence` | *(none)* | `persistence` | C03W4 restore merges completed-pending monotonically and retains conflicting native terminal facts |
| `internal/adapters/sqlite/provider_recovery_test.go:338` | `It` | `persistence` | *(none)* | `persistence` | C03W4 completed primary survives inconclusive observations but conflicting reliable terminals are refused |
| `internal/adapters/sqlite/provider_recovery_test.go:368` | `It` | `persistence` | *(none)* | `persistence` | C03W4 no-send required audit failure remains diagnostic without replacing its primary refusal |
| `internal/adapters/sqlite/provider_recovery_test.go:389` | `It` | `persistence` | *(none)* | `persistence` | C03W4 ordinary no-send transport or fence failure is handled while required storage failure is retained |
| `internal/adapters/sqlite/provider_recovery_test.go:410` | `It` | `persistence` | *(none)* | `persistence` | C03W5 collected drained accounting diagnostics stay distinct from current and later unsafe phase errors |
| `internal/adapters/sqlite/provider_recovery_test.go:459` | `It` | `persistence` | *(none)* | `persistence` | C03W5 missing drain evidence cannot promote a durable no-send accounting error to restart-safe |
| `internal/adapters/sqlite/provider_recovery_test.go:483` | `It` | `persistence` | *(none)* | `persistence` | C03W5 durable no-send settlement distinguishes internal setup timeout caller cancellation and owner fence |
| `internal/adapters/sqlite/provider_recovery_test.go:519` | `It` | `persistence` | *(none)* | `persistence` | C03W5 positive signal-error drain remains historical-safe while unknown drain reasons refuse restart |
| `internal/adapters/sqlite/provider_recovery_test.go:557` | `It` | `persistence` | *(none)* | `persistence` | C03W5 actual fallback writer failure remains unsafe despite positive drain and preserves saved output |
| `internal/adapters/sqlite/provider_recovery_test.go:573` | `It` | `persistence` | *(none)* | `persistence` | C03W5 Stop preserves an independent preparation I/O leaf joined with each previously benign cancellation or refusal |
| `internal/adapters/sqlite/provider_recovery_test.go:599` | `It` | `persistence` | *(none)* | `persistence` | C03L6 independent actual local facts permit durable collected history while default unknown failed and invalid-reason cleanup remain unsafe |
| `internal/adapters/sqlite/provider_settlement_test.go:153` | `It` | `persistence` | *(none)* | `persistence` | C03R primary saved/failed/live-interrupted facts survive selective final audit failure and Stop reports it |
| `internal/adapters/sqlite/provider_settlement_test.go:201` | `It` | `persistence` | *(none)* | `persistence` | C03R cleanup uncertainty preserves a saved result and handled accounting errors do not end Dispatcher |
| `internal/adapters/sqlite/provider_settlement_test.go:263` | `It` | `persistence` | *(none)* | `persistence` | C03R history-interrupted lookup refines monotonically and reliable terminal conflicts remain retained |
| `internal/adapters/sqlite/provider_settlement_test.go:279` | `It` | `persistence` | *(none)* | `persistence` | C03R real SQLite executing intent authorizes payload while missing/pending/stale/cancelled/terminal states do not |
| `internal/adapters/sqlite/provider_settlement_test.go:358` | `It` | `persistence` | *(none)* | `persistence` | C03R failed lookup audit abandons its finite campaign while committed native failure survives |
| `internal/adapters/sqlite/provider_settlement_test.go:395` | `It` | `persistence` | *(none)* | `persistence` | C03R protected restore merges transport observations in both directions without losing newer lookup or empty-core progress |
| `internal/adapters/sqlite/provider_settlement_test.go:475` | `It` | `persistence` | *(none)* | `persistence` | C03R ACK observation failure recovers accepted inputs or preserves known native terminal independently |
| `internal/adapters/sqlite/provider_settlement_test.go:519` | `It` | `persistence` | *(none)* | `persistence` | C03R Abandon is exact-owner bounded, removes same finite pending siblings and never fabricates carrier completion |
| `internal/adapters/sqlite/provider_settlement_test.go:562` | `It` | `persistence` | *(none)* | `persistence` | C03R explicit current-epoch finite status authority survives ordinary reopen without restoring payload authority |
| `internal/adapters/sqlite/provider_settlement_test.go:606` | `It` | `persistence` | *(none)* | `persistence` | C03R uncertain Put response never demotes an independently committed saved result |
| `internal/adapters/sqlite/provider_settlement_test.go:635` | `It` | `persistence` | *(none)* | `persistence` | C03R post-audit saved-result pause failure uses the current reconciliation generation and retains saved output |
| `internal/adapters/sqlite/provider_settlement_test.go:663` | `It` | `persistence` | *(none)* | `persistence` | C03R Stop retains a collected accounting error while a later healthy phase remains active |
| `internal/adapters/sqlite/provider_test.go:61` | `It` | `persistence` | *(none)* | `persistence` | PA01 cancellation before dispatch makes the call ineligible and never invents input observation |
| `internal/adapters/sqlite/provider_test.go:80` | `It` | `persistence` | *(none)* | `persistence` | PA02 old results reconcile their own attempt after same-daemon cancellation without applying |
| `internal/adapters/sqlite/provider_test.go:123` | `It` | `persistence` | *(none)* | `persistence` | PA03 explicit retry retains uncertain old attempts and fences reassigned results |
| `internal/adapters/sqlite/provider_test.go:190` | `It` | `persistence` | *(none)* | `persistence` | PA04 identical configuration permits dispatch and an uncaptured read observation is refused |
| `internal/adapters/sqlite/provider_test.go:203` | `It` | `persistence` | *(none)* | `persistence` | PA05 retained orphan metadata composes with an existing same-request prepared barrier |
| `internal/adapters/sqlite/provider_test.go:238` | `It` | `persistence` | *(none)* | `persistence` | PA08 repeated older restore retains newer definite orphan evidence and identities |
| `internal/adapters/sqlite/provider_test.go:252` | `It` | `persistence` | *(none)* | `persistence` | PA09 explicit continued saved output after normal restart rebinds application without another dispatch |
| `internal/adapters/sqlite/provider_transport_test.go:14` | `It` | `persistence` | *(none)* | `persistence` | C03R migration17 transport audit survives inventory/restore and cannot rewrite accepted identity |
| `internal/adapters/sqlite/provider_transport_test.go:83` | `It` | `persistence` | *(none)* | `persistence` | C03R migration17 rejects altered or absent transport declarations |
| `internal/adapters/sqlite/provider_transport_test.go:93` | `It` | `persistence` | *(none)* | `persistence` | C03R revision16 migration preserves old attempt facts without inventing transport or input observations |
| `internal/adapters/sqlite/purge_finding_decisions_test.go:81` | `It` | `persistence` | *(none)* | `persistence` | T00805 C01F finding-bound normal purge removes origin through restart and protected copy |
| `internal/adapters/sqlite/purge_finding_decisions_test.go:117` | `It` | `persistence` | *(none)* | `persistence` | T00805 C01F pending and failed decision receipts bind canonical ownership before purge redaction |
| `internal/adapters/sqlite/purge_finding_decisions_test.go:261` | `It` | *(none)* | `persistence` | `persistence` | T00805 C01F normal purge minimizes real nested decision receipts and preserves replay through protected recovery :: approve source |
| `internal/adapters/sqlite/purge_finding_decisions_test.go:261` | `It` | *(none)* | `persistence` | `persistence` | T00805 C01F normal purge minimizes real nested decision receipts and preserves replay through protected recovery :: approve target |
| `internal/adapters/sqlite/purge_finding_decisions_test.go:262` | `It` | *(none)* | `persistence` | `persistence` | T00805 C01F normal purge minimizes real nested decision receipts and preserves replay through protected recovery :: reject source |
| `internal/adapters/sqlite/purge_finding_decisions_test.go:262` | `It` | *(none)* | `persistence` | `persistence` | T00805 C01F normal purge minimizes real nested decision receipts and preserves replay through protected recovery :: reject target |
| `internal/adapters/sqlite/purge_finding_decisions_test.go:263` | `It` | *(none)* | `persistence` | `persistence` | T00805 C01F normal purge minimizes real nested decision receipts and preserves replay through protected recovery :: Topic PUT |
| `internal/adapters/sqlite/purge_finding_decisions_test.go:263` | `It` | *(none)* | `persistence` | `persistence` | T00805 C01F normal purge minimizes real nested decision receipts and preserves replay through protected recovery :: Undo source |
| `internal/adapters/sqlite/purge_finding_decisions_test.go:263` | `It` | *(none)* | `persistence` | `persistence` | T00805 C01F normal purge minimizes real nested decision receipts and preserves replay through protected recovery :: Undo target |
| `internal/adapters/sqlite/purge_migration_test.go:11` | `It` | `persistence` | *(none)* | `persistence` | Purge authentic twelve to thirteen rollback recovery and every declaration remains reachable |
| `internal/adapters/sqlite/purpose_query_test.go:22` | `It` | *(none)* | `persistence` | `persistence` | purpose discovery :: T011D01 all six selectors precede ordinary Review Revisit pagination and ignore an unpublished candidate |
| `internal/adapters/sqlite/purpose_query_test.go:104` | `It` | *(none)* | `persistence` | `persistence` | purpose discovery :: T011D02 latest readable published purpose respects project-only and older-version grants |
| `internal/adapters/sqlite/purpose_query_test.go:142` | `It` | *(none)* | `persistence` | `persistence` | purpose discovery :: T011D03 historical search corpus coverage counts caches and cursors use each immutable purpose |
| `internal/adapters/sqlite/query_test.go:14` | `It` | `persistence` | *(none)* | `persistence` | TestQueryLifecycleFilteringAndCursorRuntimeBinding |
| `internal/adapters/sqlite/questions_test.go:10` | `It` | `persistence` | *(none)* | `persistence` | T5QSQL01 revision19 Q&A migration rolls back atomically preserves all prior checksums and refuses altered declarations |
| `internal/adapters/sqlite/reference_events_test.go:81` | `It` | *(none)* | `persistence` | `persistence` | RF03 ordered reference projections :: RF02-READONLY RF03 RF05 projects pending/ready/denied without writes and binds source DOM |
| `internal/adapters/sqlite/reference_events_test.go:153` | `It` | *(none)* | `persistence` | `persistence` | RF03 ordered reference projections :: RF03-C preserves cursor bytes/membership under incoming resolution (RV-CURSOR/RV-READFILTER) |
| `internal/adapters/sqlite/reference_events_test.go:194` | `It` | *(none)* | `persistence` | `persistence` | RF03 ordered reference projections :: RF02-READONLY RF03 seeded archive/trash/history requires four D4 conditions with no prior GET (RV-READHISTORY) |
| `internal/adapters/sqlite/reference_events_test.go:253` | `It` | *(none)* | `persistence` | `persistence` | RF03 ordered reference projections :: RF03-E pairs complete live/replay objects for hidden T versus unknown T plus control work |
| `internal/adapters/sqlite/reference_events_test.go:377` | `It` | *(none)* | `persistence` | `persistence` | RF03 ordered reference projections :: RF05 source placement shares implied-end/scope rules before target projection (RV-SCOPE) |
| `internal/adapters/sqlite/reference_events_test.go:432` | `It` | *(none)* | `persistence` | `persistence` | RF03 ordered reference projections :: RF08 cancels a request waiting for the SQLite gate |
| `internal/adapters/sqlite/reference_events_test.go:443` | `It` | *(none)* | `manual_references` | `manual_references` | RF03 manual reference variants :: RF03 manual_references rejects malformed query IDs, stale permissions and hidden anchors |
| `internal/adapters/sqlite/reference_matrix_test.go:205` | `It` | *(none)* | `manual_references` | `manual_references` | RF12 exhaustive reference authority surfaces :: evaluates only the predeclared remainder of the canonical authority/lifecycle surface matrix |
| `internal/adapters/sqlite/reference_migration_test.go:215` | `It` | *(none)* | `persistence` | `persistence` | RF06 authentic schema8 upgrade :: preserves all prior rows and reference-bearing manifest recovery bytes through rollback, upgrade and restart (RV-RECOVERY) |
| `internal/adapters/sqlite/reference_worker_test.go:215` | `It` | *(none)* | `persistence` | `persistence` | RF07 ordered reference work :: RF02-AUTHFREE publishes before materialization and enqueues atomically without publisher credentials (RV-STAGE/RV-ACTOR) |
| `internal/adapters/sqlite/reference_worker_test.go:273` | `It` | *(none)* | `persistence` | `persistence` | RF07 ordered reference work :: RF07-O1 commits before each outgoing attempt and resolves late target anchors after restart (RV-INCOMING/RV-COMMITFIRST) |
| `internal/adapters/sqlite/reference_worker_test.go:340` | `It` | *(none)* | `persistence` | `persistence` | RF07 ordered reference work :: RF07-O2 recovers the first committed outgoing row behind a completed incoming cursor (RV-OUTGOING) |
| `internal/adapters/sqlite/reference_worker_test.go:378` | `It` | *(none)* | `persistence` | `persistence` | RF07 ordered reference work :: RF07-R2 and RF04 gate delayed explicit source anchors in selection and direct router calls (RV-SOURCEGATE/RV-ROUTERGATE) |
| `internal/adapters/sqlite/reference_worker_test.go:449` | `It` | *(none)* | `persistence` | `persistence` | RF07 ordered reference work :: RF04-PAGE resolves page-only target and from before failed/cancelled search EOF (RV-PAGE) |
| `internal/adapters/sqlite/reference_worker_test.go:493` | `It` | *(none)* | `persistence` | `persistence` | RF07 ordered reference work :: RF04-ALIAS canonicalizes HTML endpoints and rejects metadata-only non-HTML pages (RV-ALIAS/RV-HTML) |
| `internal/adapters/sqlite/reference_worker_test.go:588` | `It` | *(none)* | `persistence` | `persistence` | RF07 ordered reference work :: RF07-TERMINAL/FAIR admits only search terminality and preserves cancelled/failed keys (RV-GATESTATES/RV-REOPEN) |
| `internal/adapters/sqlite/reference_worker_test.go:631` | `It` | *(none)* | `persistence` | `persistence` | RF07 ordered reference work :: RF07-FAIR filters 65 blocked references before ranking/LIMIT and acknowledges cancel while gated (RV-LIMITFIRST) |
| `internal/adapters/sqlite/reference_worker_test.go:685` | `It` | *(none)* | `persistence` | `persistence` | RF07 ordered reference work :: RF06/RF07 fences cancel, stale callbacks, source restrictions and malformed manifest failures (RV-FENCE/RV-CANCEL) |
| `internal/adapters/sqlite/reference_worker_test.go:740` | `It` | *(none)* | `persistence` | `persistence` | RF07 ordered reference work :: RF07-REV sweeps every historical version search-first and preserves stable edges (RV-SWEEP) |
| `internal/adapters/sqlite/references_test.go:89` | `It` | *(none)* | `persistence` | `persistence` | RF06 reference persistence :: round-trips immutable declarations and stable edges with bounded outgoing/incoming cursors (RV-PIN: immutable conflict guard) |
| `internal/adapters/sqlite/references_test.go:183` | `It` | *(none)* | `persistence` | `persistence` | RF06 reference persistence :: rejects typed state/shape/identity corruption while SQL admits future nonempty enums (RV-ADMISSION, RV-ENUM, RV-FK) |
| `internal/adapters/sqlite/references_test.go:238` | `It` | *(none)* | `persistence` | `persistence` | RF06 reference persistence :: prepares large declarations without holding the store lock and reads typed columns without decoding JSON (RV-PREPARE-LOCK) |
| `internal/adapters/sqlite/references_test.go:305` | `It` | *(none)* | `persistence` | `persistence` | RF06 reference persistence :: admits exactly the complete reference tables/indexes and uses the incoming target index (RV-TARGETINDEX) |
| `internal/adapters/sqlite/retention_due_test.go:78` | `It` | *(none)* | `persistence` | `persistence` | T00905 Bounded Scheduled Due-Work Probe & Populated No-Work Fairness :: T00905-DUE-1 proves exact SQLite index-seek plans, bounds physical rows on populated no-work histories, rotates past skipped/expired/trimmed pages, preserves independent writer progress, and keeps exact public reporting |
| `internal/adapters/sqlite/retention_due_test.go:584` | `It` | *(none)* | `persistence` | `persistence` | T00905 Bounded Scheduled Due-Work Probe & Populated No-Work Fairness :: T00905-DUE-2 runs Trash blocker checks on a cancellable read-only snapshot off Store.mu and off the dispatcher inline tick so aged blocked Trash never stalls independent writers or dispatcher progress or causes empty sweeps |
| `internal/adapters/sqlite/retention_due_test.go:727` | `It` | *(none)* | `persistence` | `persistence` | T00905 Bounded Scheduled Due-Work Probe & Populated No-Work Fairness :: T00905-DUE-3 bounds committed backup due selection and negative/positive job-pin lookup on populated histories with strict index seeks, quiet no-due dispatch, empty-now semantics, ninth-row progression, and strict rev-29 declaration validation |
| `internal/adapters/sqlite/retention_test.go:107` | `It` | *(none)* | `persistence` | `persistence` | T00905 SQLite Retention Persistence, Migration, Trimming & Clock Safeguards :: T00905-P1 revision 28->29 upgrade backfills legacy confirmed receipt and blocks unconfirmed out-of-band edits |
| `internal/adapters/sqlite/retention_test.go:223` | `It` | *(none)* | `persistence` | `persistence` | T00905 SQLite Retention Persistence, Migration, Trimming & Clock Safeguards :: T00905-P2 timed Trash purge honors blockers, CAS, live duration lengthening, detail trim preserving unknown keys, and zero-gap event prefix trim |
| `internal/adapters/sqlite/retention_test.go:484` | `It` | *(none)* | `persistence` | `persistence` | T00905 SQLite Retention Persistence, Migration, Trimming & Clock Safeguards :: T00905-P3 clock anomaly pauses active sweep, requires explicit owner reconciliation with Idempotency-Key, and restored sweeps cannot be revived |
| `internal/adapters/sqlite/retention_test.go:689` | `It` | *(none)* | `persistence` | `persistence` | T00905 SQLite Retention Persistence, Migration, Trimming & Clock Safeguards :: T00905-P4 enforces idle boundedness, BeforeCommit clock rollback, cross-restart >24h jump, action-time cancel/clock/policy cutpoints, outer pagination break, and complete-stage settlement |
| `internal/adapters/sqlite/retention_test.go:963` | `It` | *(none)* | `persistence` | `persistence` | T00905 SQLite Retention Persistence, Migration, Trimming & Clock Safeguards :: T00905-P5 verifies real-producer detail/diagnostic eligibility & trimming with provenance survival, protected-row non-starvation, concurrent Trash-vs-restore CAS, and active object_pins survival |
| `internal/adapters/sqlite/review_migration_test.go:11` | `It` | `persistence` | *(none)* | `persistence` | Review revision nine upgrade rollback snapshot and declaration refusal |
| `internal/adapters/sqlite/scan_test.go:554` | `It` | `persistence` | *(none)* | `persistence` | T-008-01-01 freezes captured scan denominator across post-capture version publish, metadata edit, Git commit, permissions change, trash and purge |
| `internal/adapters/sqlite/scan_test.go:927` | `It` | `persistence` | *(none)* | `persistence` | T-008-01-02 repairs or proposes deterministic reference divergence by policy with zero provider attempts |
| `internal/adapters/sqlite/scan_test.go:1313` | `It` | `persistence` | *(none)* | `persistence` | T-008-01-03 never rediscovers or restores trashed, purged or denied items across scan, repair, restart and checkpoint resumption |
| `internal/adapters/sqlite/scan_test.go:1838` | `It` | `persistence` | *(none)* | `persistence` | SCAN-GUARDS-01 enforces revision 20 scan schema declarations, early cancel materialization, child repair fencing, active-child protected restore and duration budget |
| `internal/adapters/sqlite/scan_test.go:2197` | `It` | `persistence` | *(none)* | `persistence` | SCAN-GUARDS-01 resolves EE-P01 source precedence, multi-source selectors, managed files capture/mutation coalescing and >256 batch pagination |
| `internal/adapters/sqlite/scan_test.go:2967` | `It` | `persistence` | *(none)* | `persistence` | evaluates bounded relationship, topic, and content-gap candidates with four-boundary target fences, >256KiB source dependency verification, and parent/child settlement (TASK-008-02) |
| `internal/adapters/sqlite/scan_test.go:3761` | `It` | `persistence` | *(none)* | `persistence` | enforces B01..B12 batch-1 invariants across git drift, region-scoped source evidence, origin_unit lifecycle/pagination, mixed-page granularity, K<=6 candidate cap, budget/retry guards, and restore ordering (TASK-008-02) |
| `internal/adapters/sqlite/scan_test.go:4211` | `It` | `persistence` | *(none)* | `persistence` | enforces B08 worker budget/revocation settlement after completed child vs unknown protection and B10 restored-scan ordering with zero or unknown maintenance children (TASK-008-02-B08-B10) |
| `internal/adapters/sqlite/scan_test.go:4611` | `It` | `persistence` | *(none)* | `persistence` | verifies TASK-008-02 quality repair QR1..QR5: 24-region acquisition across 4 pages with source0 qualification, distinct same-pair mechanisms without overwrite, paraphrase topic grounding, focal-only gap direction, and semantic.assessed==0 |
| `internal/adapters/sqlite/scan_test.go:5103` | `It` | `persistence` | *(none)* | `persistence` | enforces two-stage semantic nomination prephase worker order (B), AuthorizeMaintenance strict Prompt/card guards (A/N1), PV01 malformed-JSON no-repeat hold, N4/PV02 secondary-card purge tombstone and result pin reclamation, and (C) child cancellation error propagation (TASK-008-02) |
| `internal/adapters/sqlite/scan_test.go:6265` | `It` | `persistence` | *(none)* | `persistence` | T00902-P1 upgrades SchemaRevision 27 to 28, validates schedule DDL, and enforces atomic Phase 3 admission, zero orphan target_sets on coalesced_active, ActiveCoalescedScan states, and non-equivalent admission |
| `internal/adapters/sqlite/scan_test.go:6525` | `It` | `persistence` | *(none)* | `persistence` | T00902-P2 enforces library scope ceiling on project overrides, non-job outcomes, ProtectRestoredDatabase hold safety, durable unchecked windows, and non-blocking Dispatcher Phase 2 |
| `internal/adapters/sqlite/scan_test.go:6793` | `It` | `persistence` | *(none)* | `persistence` | TestScanAIProviderAttempts_T00903_P1 enforces dispatched-only attempt counting, reservation vs exhaustion separation, no-send retry allowance, and scan_policy generation resume guards |
| `internal/adapters/sqlite/scan_test.go:7006` | `It` | `persistence` | *(none)* | `persistence` | TestScanAIRunBudget_T00903_P2 folds active elapsed_ms across pause/resume, fences running and interrupted scans via PollScanDeadlines, and finalizes exhausted scans after reconcile_only |
| `internal/adapters/sqlite/scan_test.go:7208` | `It` | `persistence` | *(none)* | `persistence` | TestScanAIProviderStopReasons_T00903_P3 preserves completed work and exact semantic reasons on quota/allowance stops, pauses on auth/rate-limit, and excludes exhausted scans from ActiveCoalescedScan |
| `internal/adapters/sqlite/scan_test.go:7301` | `It` | `persistence` | *(none)* | `persistence` | TestScanAIConcurrencyAndOwnerIsolation_T00903_P4 resolves multi-project stricter bounds across captured project sets without paging when RequestedScope.ProjectIDs is present |
| `internal/adapters/sqlite/scan_test.go:7446` | `It` | `persistence` | *(none)* | `persistence` | TestScanAIElapsedStructuralAndAuditSeparation_T00903_P5 preserves run_budget_exhausted and structural fault counts when a scan with earlier structural failures crosses max_run_seconds while keeping prepared audit counts separate from dispatched metrics |
| `internal/adapters/sqlite/scan_test.go:8027` | `It` | `persistence` | *(none)* | `persistence` | TestScanAIBoundedExpiryCursorWrapAndRecovery_T00903_P6 wraps >64 active parent scans without skipping adjacent IDs, drains multi-page parent expiry in <=64-unit slices across restart with StartedAt==nil, and preserves owner Ask and status-only Reconcile(outputAllowed=false) |
| `internal/adapters/sqlite/scan_test.go:8613` | `It` | `persistence` | *(none)* | `persistence` | TestScanAISevereHistoryBoundedChildCancelAndPinRelease_T00903_P7 bounds child cancel evidence inspection and pin release across >64 attempts, linked/standalone orphans, and >64 pins without intermediate false outcome_unknown or full orphan/pin table scans |
| `internal/adapters/sqlite/scan_test.go:10432` | `It` | `persistence` | *(none)* | `persistence` | TestScanRevokedSourcePermissionInFlightChildren_T00904_P1 stops new affected reads/sends, cancels active scheduled children with cancel_confirmed and outcome_unknown, blocks saved-result Prepare before opening bytes, leaves manual children untouched by scheduled poll, and completes sibling project B |
| `internal/adapters/sqlite/scan_test.go:11165` | `It` | `persistence` | *(none)* | `persistence` | TestScanMidRunPolicyNarrowingAndNoRetroactiveExpansion_T00904_P2 enforces F-009-04-TP-04 same-project vs cross-project nomination guards, leaves narrowed proposals pending, fences previously evaluated pending auto-draft proposals against later re-expansion, admits eligible sibling drafts, and preserves owner decisions |
| `internal/adapters/sqlite/scan_test.go:12571` | `It` | `persistence` | *(none)* | `persistence` | TestScanPreElapsedAuthorityLossBoundedStop_T00904_P3 keeps deterministic no-provider revocation on its one-turn path and bounds pre-elapsed authority loss on scheduled scans with active provider children across >64 pins and items with BudgetExhausted=false and first-cause preservation |
| `internal/adapters/sqlite/scan_test.go:14372` | `It` | `persistence` | *(none)* | `persistence` | TestScanUnfencedScheduledCancelAndFirstCausePreservation_T00904_P4 commits O(1) CancelJob on active unfenced scheduled scan with active provider child, serves replay and saved Operation receipt with zero full parent reads, preserves cancelled first cause when authority is revoked later, and keeps manual/queued cancel paths unchanged |
| `internal/adapters/sqlite/scan_test.go:14718` | `It` | `persistence` | *(none)* | `persistence` | TestScanUpdatedTrashedTargetAndOwnerDecisionSurvival_T00904_P5 rejects obsolete results on updated or trashed documents under restart and lease races without opening unauthorized saved bytes in Prepare, completes valid sibling work, and preserves rejected same-evidence suppression, pinned topics, and Review |
| `internal/adapters/sqlite/scan_test.go:15424` | `It` | `persistence` | *(none)* | `persistence` | TestScanProtectedRestoreRecovery_T00904_P6 separates deterministic repair cancellation from semantic maintenance and scan_policy generation children across ProtectRestoredDatabase and ReviewRecovery |
| `internal/adapters/sqlite/scan_test.go:15857` | `It` | `persistence` | *(none)* | `persistence` | T00904_C10_RESTART_TYPED_CLOCK preserves nil fence clock and WorkJobs raw parent selection and child suppression across Store restart and PollScanDeadlines resume on a non-cancelled typed authority_revoked scheduled scan |
| `internal/adapters/sqlite/search_admission_test.go:12` | `It` | *(none)* | `persistence` | `persistence` | SC11 derived storage admission :: admits derived_index and search records, preserves immutable supplied regions (reversal: CreateJob derived_index/typed admission) |
| `internal/adapters/sqlite/search_admission_test.go:71` | `It` | *(none)* | `persistence` | `persistence` | SC11 derived storage admission :: rejects every current enum and anchor-shape violation before SQL (reversal: validateSearchUnit/Index/Work/Chunk/Anchor allowlists) |
| `internal/adapters/sqlite/search_admission_test.go:120` | `It` | *(none)* | `persistence` | `persistence` | SC11 derived storage admission :: allows nonempty future SQL enums but fails unknown readback and enforces structural constraints (reversal: schema8 nonempty checks/Go read validation) |
| `internal/adapters/sqlite/search_anchor_test.go:11` | `It` | *(none)* | `persistence` | `persistence` | SC09 exact page-local anchor storage :: keeps retry on NFC/NFD paths separate without changing supplied region labels (reversal: page_anchors composite key/PutPageAnchor conflict target) |
| `internal/adapters/sqlite/search_generation_test.go:38` | `It` | *(none)* | `persistence` | `persistence` | search visibility generations :: J1 ignores real owner HTTP touches, job progress, hidden index batches and staged body writes between slices |
| `internal/adapters/sqlite/search_generation_test.go:108` | `It` | *(none)* | `persistence` | `persistence` | search visibility generations :: J1 accepts an HTTP idle-expiry extension without masking real expiry |
| `internal/adapters/sqlite/search_generation_test.go:137` | `It` | *(none)* | `persistence` | `persistence` | search visibility generations :: J1 still restarts on a visible commit and preserves real HTTP revocation |
| `internal/adapters/sqlite/search_generation_test.go:166` | `It` | *(none)* | `persistence` | `persistence` | search visibility generations :: J2 cannot reuse a cached corpus when physical connection counters collide after a visible commit |
| `internal/adapters/sqlite/search_generation_test.go:195` | `It` | *(none)* | `persistence` | `persistence` | search visibility generations :: J2 publishes no generations for rollback and retains invalidation after removal and reopening |
| `internal/adapters/sqlite/search_migration_test.go:205` | `It` | *(none)* | `persistence` | `persistence` | SC10 schema8 recovery and postings :: preserves every populated schema7 row in two projects and verified objects through sync/commit rollback, retry and restart (SC10 E4; reversal: seedSearchSecondProject/recoverySnapshot/transaction rollback) |
| `internal/adapters/sqlite/search_migration_test.go:353` | `It` | *(none)* | `persistence` | `persistence` | SC10 schema8 recovery and postings :: maintains both external-content postings on insert/update/delete and reopens populated FTS (reversal: search_chunks triggers) |
| `internal/adapters/sqlite/search_migration_test.go:397` | `It` | *(none)* | `persistence` | `persistence` | SC10 schema8 recovery and postings :: rejects unknown/missing/forged FTS inventory and declarations (reversal: validateTables exact shadow/type/declaration checks) |
| `internal/adapters/sqlite/search_order_test.go:31` | `It` | *(none)* | `persistence` | `persistence` | A1 scoped page diversification :: A1 traverses alternating regions at several page sizes without duplication or omission (reversal A1-ordinal-key) |
| `internal/adapters/sqlite/search_order_test.go:65` | `It` | *(none)* | `persistence` | `persistence` | A1 scoped page diversification :: A1 hidden same-path version cannot shift scoped tuples counts cursor or binding (reversal A1-preeligible-path-group) |
| `internal/adapters/sqlite/search_query_test.go:140` | `It` | *(none)* | `persistence` | `persistence` | authenticated static search :: SC01 component_precedes_substring retains both candidates in fixed z,a order |
| `internal/adapters/sqlite/search_query_test.go:148` | `It` | *(none)* | `persistence` | `persistence` | authenticated static search :: SC02 literal expansion boundary survives exact overlap and rejects alias-only phrases |
| `internal/adapters/sqlite/search_query_test.go:173` | `It` | *(none)* | `persistence` | `persistence` | authenticated static search :: SC04 Check-equivalent owner and scoped GET/HEAD matrix uses version.read alone |
| `internal/adapters/sqlite/search_query_test.go:238` | `It` | *(none)* | `persistence` | `persistence` | authenticated static search :: SC05 SC15 filters FTS fallback coverage snippets and cursors before LIMIT and restores exact identities |
| `internal/adapters/sqlite/search_query_test.go:284` | `It` | *(none)* | `persistence` | `persistence` | authenticated static search :: SC06 hidden same-document publication preserves all cursor while visible completion invalidates |
| `internal/adapters/sqlite/search_query_test.go:346` | `It` | *(none)* | `persistence` | `persistence` | authenticated static search :: SC09 SC10 SC13 preserves exact Unicode page-local regions attachment paths and ranked restart |
| `internal/adapters/sqlite/search_query_test.go:377` | `It` | *(none)* | `persistence` | `persistence` | authenticated static search :: SC14 search_reasons_visible_only counts distinct eligible versions and hides diagnostic jobs |
| `internal/adapters/sqlite/search_query_test.go:443` | `It` | *(none)* | `persistence` | `persistence` | search frozen relevance worksheets :: SC01 SC03 runs every frozen X09 row through the real service and records R/L outcomes |
| `internal/adapters/sqlite/search_query_test.go:489` | `It` | *(none)* | `persistence` | `persistence` | search frozen relevance worksheets :: SC03 calibration40 uses all 1000 documents 5000 versions and rejects the 35/40 negative control |
| `internal/adapters/sqlite/search_query_test.go:690` | `It` | *(none)* | `persistence` | `persistence` | search completeness and lock probes :: SC16 a read failure before real EOF keeps large body unsearchable and coverage incomplete |
| `internal/adapters/sqlite/search_query_test.go:732` | `It` | *(none)* | `persistence` | `persistence` | search completeness and lock probes :: SC20 records prepared write durations and permits search while verified object consumption runs |
| `internal/adapters/sqlite/search_query_test.go:788` | `It` | `persistence` | *(none)* | `persistence` | SC13 query hides staged body candidates until the verified EOF commit and keeps metadata visible |
| `internal/adapters/sqlite/search_query_test.go:806` | `It` | `persistence` | *(none)* | `persistence` | SC01 field tiers keep exact source IDs above title phrases and region/source labels in their own fields |
| `internal/adapters/sqlite/search_query_test.go:828` | `It` | `persistence` | *(none)* | `persistence` | SC06 ready metadata content invalidates a cursor before the next inventory checkpoint |
| `internal/adapters/sqlite/search_query_test.go:853` | `It` | `persistence` | *(none)* | `persistence` | SC01 overlapping windows never turn a suffix of resource into a source component |
| `internal/adapters/sqlite/search_query_test.go:862` | `It` | `persistence` | *(none)* | `persistence` | SC08 closed derived admission rejects visible future enums while hidden future rows preserve cursors |
| `internal/adapters/sqlite/search_query_test.go:905` | `It` | `persistence` | *(none)* | `persistence` | SC08 body snippets retain authored text after a long casefold-expanding prefix |
| `internal/adapters/sqlite/search_slicing_test.go:55` | `It` | *(none)* | `persistence` | `persistence` | W3b bounded search and derived repair :: H1 slices misses and matches before filtering and releases the store between slices |
| `internal/adapters/sqlite/search_slicing_test.go:81` | `It` | *(none)* | `persistence` | `persistence` | W3b bounded search and derived repair :: H1 rechecks visible state, restarts once, and never returns a mixed snapshot |
| `internal/adapters/sqlite/search_slicing_test.go:108` | `It` | *(none)* | `persistence` | `persistence` | W3b bounded search and derived repair :: H1 hidden-only changes between slices preserve the visible snapshot |
| `internal/adapters/sqlite/search_slicing_test.go:129` | `It` | *(none)* | `persistence` | `persistence` | W3b bounded search and derived repair :: H2 cancellation and deadlines return while the first authentication is queued behind a real lock barrier |
| `internal/adapters/sqlite/search_slicing_test.go:167` | `It` | *(none)* | `persistence` | `persistence` | W3b bounded search and derived repair :: H3 EOF activation updates one row regardless of region count and preserves staged visibility |
| `internal/adapters/sqlite/search_slicing_test.go:198` | `It` | *(none)* | `persistence` | `persistence` | W3b bounded search and derived repair :: H5 normalized metadata windows recall a contracting NFD phrase across the former authored boundary |
| `internal/adapters/sqlite/search_snapshot_test.go:24` | `It` | `persistence` | *(none)* | `persistence` | T-014-02 fences cockpit search with current owner authority without a device session |
| `internal/adapters/sqlite/search_snapshot_test.go:151` | `It` | *(none)* | `persistence` | `persistence` | bounded snapshot and authority continuity :: I1 yields while an empty-query large metadata snapshot is computed and fences a change between pages |
| `internal/adapters/sqlite/search_snapshot_test.go:184` | `It` | *(none)* | `persistence` | `persistence` | bounded snapshot and authority continuity :: I4 returns retryable query_timeout when cancellation arrives immediately after the final snapshot |
| `internal/adapters/sqlite/search_snapshot_test.go:211` | `It` | *(none)* | `persistence` | `persistence` | bounded snapshot and authority continuity :: I5 checks authority generations per bounded slice but fully decodes a workflow grant only at start and end |
| `internal/adapters/sqlite/search_snapshot_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | bounded snapshot and authority continuity :: I3 preserves GET and HEAD auth, permission and explicit project classes when authority changes between candidate slices |
| `internal/adapters/sqlite/search_snapshot_test.go:340` | `It` | `persistence` | *(none)* | `persistence` | I2 replays every derived region metadata window after interruption and preserves supplied provenance |
| `internal/adapters/sqlite/search_visibility_test.go:64` | `It` | *(none)* | `persistence` | `persistence` | selection-specific search projection commits :: K1 hidden same-document publications between snapshot slices preserve the scoped all-version projection |
| `internal/adapters/sqlite/search_visibility_test.go:103` | `It` | *(none)* | `persistence` | `persistence` | selection-specific search projection commits :: K1 pending-page derived units and long-label metadata windows between slices do not restart a search |
| `internal/adapters/sqlite/search_visibility_test.go:132` | `It` | *(none)* | `persistence` | `persistence` | selection-specific search projection commits :: K1 EOF activation invalidates the snapshot and publishes staged region metadata |
| `internal/adapters/sqlite/search_visibility_test.go:164` | `It` | *(none)* | `persistence` | `persistence` | selection-specific search projection commits :: L1 quarantined cleanup commits preserve snapshots and leaving quarantine invalidates |
| `internal/adapters/sqlite/search_worker_test.go:139` | `It` | *(none)* | `persistence` | `persistence` | durable search work SC12–SC15 :: SC12 atomically enqueues once, reports decimal checkpoints and completes every page without following attachments |
| `internal/adapters/sqlite/search_worker_test.go:172` | `It` | *(none)* | `persistence` | `persistence` | durable search work SC12–SC15 :: SC13 keeps staged bodies hidden, resumes only the unfinished page and rejects the pre-restart generation |
| `internal/adapters/sqlite/search_worker_test.go:202` | `It` | *(none)* | `persistence` | `persistence` | durable search work SC12–SC15 :: SC14 persists ENOSPC without restart retry; a new extractor revision quarantines then replaces the index |
| `internal/adapters/sqlite/search_worker_test.go:243` | `It` | *(none)* | `persistence` | `persistence` | durable search work SC12–SC15 :: SC15 fences cancellation and live trash, and typed cleanup removes both FTS postings while retaining jobs |
| `internal/adapters/sqlite/search_worker_test.go:300` | `It` | `persistence` | *(none)* | `persistence` | SC12 inventories region tuples without separator collisions or path normalization |
| `internal/adapters/sqlite/search_worker_test.go:336` | `It` | `persistence` | *(none)* | `persistence` | SC14 classifies read failure safely and startup backfills an upgraded publication without work |
| `internal/adapters/sqlite/search_worker_test.go:369` | `It` | `persistence` | *(none)* | `persistence` | SC12 selects all three kinds fairly even when derived continuations fill the batch |
| `internal/adapters/sqlite/search_worker_test.go:412` | `It` | `persistence` | *(none)* | `persistence` | G1 revalidates unrelated settings and pauses narrower authority without losing resumable checkpoints (reversal: searchAuthority/SuspendSearch/ResumeSearch) |
| `internal/adapters/sqlite/search_worker_test.go:477` | `It` | `persistence` | *(none)* | `persistence` | G2 indexes exact page-local DOM regions without supplied metadata and excludes ambiguous anchors (reversal: derived region creation) |
| `internal/adapters/sqlite/search_worker_test.go:519` | `It` | `persistence` | *(none)* | `persistence` | G3 indexes undeclared UTF-8 Korean text and anchor ids after the 1024-byte prescan (reversal: shared Reader decoding) |
| `internal/adapters/sqlite/search_worker_test.go:533` | `It` | `persistence` | *(none)* | `persistence` | G4 classifies wrapped EDQUOT as resource_exhausted in job and index (reversal: EDQUOT admission) |
| `internal/adapters/sqlite/source_capture_test.go:16` | `It` | `persistence` | *(none)* | `persistence` | SCAP12 exact revision15 through current migration is atomic and legacy captured hashes gain no invented objects, bindings or observations |
| `internal/adapters/sqlite/source_capture_test.go:67` | `It` | `persistence` | *(none)* | `persistence` | SCAP13 source omission follows orphan-only retention provenance through restore/re-export and preserves result/independent/unclassified ownership |
| `internal/adapters/sqlite/source_capture_test.go:119` | `It` | `persistence` | *(none)* | `persistence` | T4R2SNAPSHOT01 orphan merge and re-export retain multiple source owners independently of chosen observation history |
| `internal/adapters/sqlite/source_migration_test.go:21` | `It` | *(none)* | `persistence` | `persistence` | schema7 source records :: migrates to revision 7 and validates the new tables |
| `internal/adapters/sqlite/source_migration_test.go:43` | `It` | *(none)* | `persistence` | `persistence` | schema7 source records :: persists captures, reads and verifications across restart including null unavailable fields |
| `internal/adapters/sqlite/source_migration_test.go:105` | `It` | *(none)* | `persistence` | `persistence` | schema7 source records :: enforces the sentinel denominator on required units |
| `internal/adapters/sqlite/source_migration_test.go:137` | `It` | *(none)* | `persistence` | `persistence` | schema7 source records :: persists observation runs, all-unavailable sets and null target units |
| `internal/adapters/sqlite/source_migration_test.go:169` | `It` | *(none)* | `persistence` | `persistence` | schema7 source records :: rejects coverage sets without a target outside the observation origin |
| `internal/adapters/sqlite/source_migration_test.go:185` | `It` | *(none)* | `persistence` | `persistence` | schema7 source records :: sweeps open check intents and releases intent-owned pins |
| `internal/adapters/sqlite/source_migration_test.go:220` | `It` | *(none)* | `persistence` | `persistence` | schema7 source records :: keeps one check intent per principal and operation (S16) |
| `internal/adapters/sqlite/source_migration_test.go:242` | `It` | *(none)* | `persistence` | `persistence` | populated schema-6 upgrade to schema 7 :: preserves populated rows through the upgrade, restart and recovery snapshot (C15) |

#### `./internal/application/auth` (18 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/application/auth/cockpit_test.go:41` | `It` | `unit` | *(none)* | `unit` | T-014-02-04 denies accepted and reconciling receipts before considering the stored response |
| `internal/application/auth/cockpit_test.go:63` | `It` | `unit` | *(none)* | `unit` | T-014-02-07 binds delivery and context authority to the owner, library, auth epoch and daemon instance |
| `internal/application/auth/personal_write_routes_test.go:8` | `It` | `unit` | *(none)* | `unit` | Personal write lifecycle exceptions are limited to exact mutation routes |
| `internal/application/auth/question_events_test.go:29` | `It` | `unit` | *(none)* | `unit` | T5QAUTH01 question event projection masks foreign ownership missing records and current denied context without suppressing storage failures |
| `internal/application/auth/review_events_test.go:19` | `It` | `persistence` | *(none)* | `persistence` | C1 Review mixed event batches equal individual filtering for owner and scoped readers |
| `internal/application/auth/review_events_test.go:128` | `It` | `persistence` | *(none)* | `persistence` | TestPassiveAuthenticateAndEventHeadDoNotTouchLastSeenAt |
| `internal/application/auth/scope_import_unit_test.go:25` | `It` | `unit` | *(none)* | `unit` | GGR05 import job reads retain principal purpose target and captured-scope boundaries |
| `internal/application/auth/scope_routes_test.go:105` | `It` | *(none)* | `persistence` | `persistence` | scoped route authorization for source operations :: allows an in-scope verification on both route forms and denies missing actions (C3) |
| `internal/application/auth/scope_routes_test.go:115` | `It` | *(none)* | `persistence` | `persistence` | scoped route authorization for source operations :: answers nondisclosing 404 for out-of-scope versions (C3) |
| `internal/application/auth/scope_routes_test.go:122` | `It` | *(none)* | `persistence` | `persistence` | scoped route authorization for source operations :: keeps project registration and source observations owner-only (C3) |
| `internal/application/auth/scope_routes_test.go:128` | `It` | *(none)* | `persistence` | `persistence` | scoped route authorization for source operations :: allows project sources reads for project.read with the anchor (C3) |
| `internal/application/auth/scope_routes_test.go:135` | `It` | *(none)* | `persistence` | `persistence` | scoped route authorization for source operations :: lets the owner bypass the scoped route rules |
| `internal/application/auth/scope_source_test.go:22` | `It` | *(none)* | `unit` | `unit` | scoped source authority :: allows the evidence_verification body action with both required actions and anchors |
| `internal/application/auth/scope_source_test.go:28` | `It` | *(none)* | `unit` | `unit` | scoped source authority :: denies the action without source.read or version.read |
| `internal/application/auth/scope_source_test.go:37` | `It` | *(none)* | `unit` | `unit` | scoped source authority :: denies the action outside the exact version anchor |
| `internal/application/auth/scope_source_test.go:43` | `It` | *(none)* | `unit` | `unit` | scoped source authority :: keeps other body actions generation-bound |
| `internal/application/auth/search_events_test.go:22` | `It` | `persistence` | *(none)* | `persistence` | SC07 masks replay/live search events exactly like Check and keeps maintenance jobs owner-only |
| `internal/application/auth/source_events_test.go:24` | `It` | `persistence` | *(none)* | `persistence` | delivers project source scope events after a committed plan while masking hidden targets |

#### `./internal/application/configuration` (27 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/application/configuration/ai_toggle_test.go:14` | `It` | `unit` | *(none)* | `unit` | TestDefaultsAIEnabledAndContractParity |
| `internal/application/configuration/ai_toggle_test.go:28` | `It` | `unit` | *(none)* | `unit` | TestAIEnabledHelperAndLegacyCompatibility |
| `internal/application/configuration/ai_toggle_test.go:93` | `It` | `unit` | *(none)* | `unit` | TestAIValidationRejectsInvalidValuesAndProjectScope |
| `internal/application/configuration/exposure_test.go:23` | `It` | `unit` | *(none)* | `unit` | TestConfigurationExposureCapturesEnableDisableMappingsAndForwarding |
| `internal/application/configuration/exposure_test.go:67` | `It` | `unit` | *(none)* | `unit` | TestConfigurationExposureIgnoresUnrelatedPolicyAndMappingOrder |
| `internal/application/configuration/renderer_ingress_test.go:8` | `It` | `unit` | *(none)* | `unit` | TestPrivateIngressConfiguredSupportKeepsSameHostAndWireSeparation |
| `internal/application/configuration/renderer_ingress_test.go:29` | `It` | `unit` | *(none)* | `unit` | TestPrivateIngressRejectsMappingCollisionWithRuntimeOverride |
| `internal/application/configuration/renderer_ingress_test.go:40` | `It` | `unit` | *(none)* | `unit` | TestPrivateIngressRejectsAmbiguousMappingsAndInvalidUpstreams |
| `internal/application/configuration/renderer_ingress_test.go:105` | `It` | `unit` | *(none)* | `unit` | TestCanonicalOriginNormalizesBrowserOrigins |
| `internal/application/configuration/renderer_pool_test.go:27` | `It` | *(none)* | `unit` | `unit` | Renderer pool configuration :: ships the default pool in defaults.json for new libraries |
| `internal/application/configuration/renderer_pool_test.go:35` | `It` | *(none)* | `unit` | `unit` | Renderer pool configuration :: resolves the code default for stored profiles lacking the key |
| `internal/application/configuration/renderer_pool_test.go:44` | `It` | *(none)* | `unit` | `unit` | Renderer pool configuration :: accepts an explicitly configured pool inside the port space |
| `internal/application/configuration/renderer_pool_test.go:53` | `It` | *(none)* | `unit` | `unit` | Renderer pool configuration :: rejects a range intersecting the frozen legacy fixture origins |
| `internal/application/configuration/renderer_pool_test.go:63` | `It` | *(none)* | `unit` | `unit` | Renderer pool configuration :: rejects a range covering the management listener or a mapping upstream |
| `internal/application/configuration/renderer_pool_test.go:84` | `It` | *(none)* | `unit` | `unit` | Renderer pool configuration :: rejects a range exceeding the port space and unknown fields |
| `internal/application/configuration/renderer_pool_test.go:111` | `It` | *(none)* | `unit` | `unit` | External endpoint collision :: statically rejects an external host equal to the configured listener host |
| `internal/application/configuration/renderer_pool_test.go:121` | `It` | *(none)* | `unit` | `unit` | External endpoint collision :: checks the candidate restart endpoint without a listener override |
| `internal/application/configuration/renderer_pool_test.go:133` | `It` | *(none)* | `unit` | `unit` | External endpoint collision :: uses the trusted runtime endpoint under a CLI listener override |
| `internal/application/configuration/retention_test.go:11` | `It` | *(none)* | `unit` | `unit` | T00905 Configuration Retention Policy Validation & Impact Semantics :: T00905-U1 retention impact distinguishes enablement flip, duration reduction, indefinite preservation, and zero rejection |
| `internal/application/configuration/service_test.go:11` | `It` | `unit` | *(none)* | `unit` | TestRetentionImpactAndRegisteredProjectValidation |
| `internal/application/configuration/shell_origins_test.go:13` | `It` | `unit` | *(none)* | `unit` | keeps unreadable renderer ownership out of default startup and unrelated configuration changes |
| `internal/application/configuration/shell_origins_test.go:42` | `It` | `unit` | *(none)* | `unit` | validates closed shell-origin registration in both collision directions |
| `internal/application/configuration/shell_origins_test.go:99` | `It` | `unit` | *(none)* | `unit` | retains explicit default local port when normalizing shell registration |
| `internal/application/configuration/validator_test.go:18` | `It` | `unit` | *(none)* | `unit` | TestSchemaClosureMatchesSelectedMachineAuthority |
| `internal/application/configuration/validator_test.go:36` | `It` | `unit` | *(none)* | `unit` | TestJSONYAMLShareStrictEffectiveValidator |
| `internal/application/configuration/validator_test.go:84` | `It` | `unit` | *(none)* | `unit` | TestIntegerLexemesAndExplicitIANATimezones |
| `internal/application/configuration/validator_test.go:140` | `It` | `unit` | *(none)* | `unit` | TestScheduleOverrideMergeResetAndRetentionActionValidation |

#### `./internal/application/import` (223 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/application/import/authoring_active_retention_test.go:61` | `It` | *(none)* | `persistence` | `persistence` | TASK-009-05 Dossier 3.6 item 5 live authoring lifecycles during enabled retention :: T00905-E8-1 preserves open authoring root across superseded lease takeover, RecoverSpool, and active retention sweep completing eligible trash purge |
| `internal/application/import/authoring_active_retention_test.go:131` | `It` | *(none)* | `persistence` | `persistence` | TASK-009-05 Dossier 3.6 item 5 live authoring lifecycles during enabled retention :: T00905-E8-2 preserves interrupted install journal and displaced tree across physical store reopen, RecoverSpool, and enabled retention sweep completing eligible cleanup |
| `internal/application/import/authoring_active_retention_test.go:228` | `It` | *(none)* | `persistence` | `persistence` | TASK-009-05 Dossier 3.6 item 5 live authoring lifecycles during enabled retention :: T00905-E8-3 preserves concurrent local Save and draft adoption with exact operation receipt while an active enabled retention sweep completes eligible cleanup |
| `internal/application/import/authoring_binding_test.go:94` | `It` | *(none)* | `persistence` | `persistence` | Task01102 exact binding boundary :: AW25 direct open cannot allocate a new binding using an existing work precondition alone |
| `internal/application/import/authoring_binding_test.go:94` | `It` | *(none)* | `persistence` | `persistence` | Task01102 exact binding boundary :: AW25 signed open cannot allocate a new binding using an existing work precondition alone |
| `internal/application/import/authoring_binding_test.go:163` | `It` | *(none)* | `persistence` | `persistence` | Task01102 exact binding boundary :: AW20 signed receipt selection cannot release another pending work precondition |
| `internal/application/import/authoring_binding_test.go:163` | `It` | *(none)* | `persistence` | `persistence` | Task01102 exact binding boundary :: AW20 signed work selection cannot release another pending work precondition |
| `internal/application/import/authoring_binding_test.go:182` | `It` | *(none)* | `persistence` | `persistence` | Task01102 exact binding boundary :: AW21 signed receipt selection cannot install another pending work saved candidate |
| `internal/application/import/authoring_binding_test.go:182` | `It` | *(none)* | `persistence` | `persistence` | Task01102 exact binding boundary :: AW21 signed work selection cannot install another pending work saved candidate |
| `internal/application/import/authoring_binding_test.go:229` | `It` | *(none)* | `persistence` | `persistence` | Task01102 exact binding boundary :: AW24 signed document selection cannot release a different pending binding |
| `internal/application/import/authoring_binding_test.go:245` | `It` | *(none)* | `persistence` | `persistence` | Task01102 exact binding boundary :: AW22 direct trusted submit refuses conflicting supplied binding selectors before saving a candidate |
| `internal/application/import/authoring_binding_test.go:262` | `It` | *(none)* | `persistence` | `persistence` | Task01102 exact binding boundary :: AW23 signed generation refuses conflicting selection before invoking the trusted generation callback |
| `internal/application/import/authoring_errors_test.go:40` | `It` | *(none)* | `persistence` | `persistence` | Task01102 saved material error propagation :: AW46 signed saved materialize context preserves diagnosis, exact material and safe retry |
| `internal/application/import/authoring_errors_test.go:40` | `It` | *(none)* | `persistence` | `persistence` | Task01102 saved material error propagation :: AW46 signed saved materialize destination preserves diagnosis, exact material and safe retry |
| `internal/application/import/authoring_errors_test.go:40` | `It` | *(none)* | `persistence` | `persistence` | Task01102 saved material error propagation :: AW46 signed saved materialize integrity preserves diagnosis, exact material and safe retry |
| `internal/application/import/authoring_errors_test.go:40` | `It` | *(none)* | `persistence` | `persistence` | Task01102 saved material error propagation :: AW46 signed saved materialize unavailable preserves diagnosis, exact material and safe retry |
| `internal/application/import/authoring_errors_test.go:40` | `It` | *(none)* | `persistence` | `persistence` | Task01102 saved material error propagation :: AW46 signed saved reopen context preserves diagnosis, exact material and safe retry |
| `internal/application/import/authoring_errors_test.go:40` | `It` | *(none)* | `persistence` | `persistence` | Task01102 saved material error propagation :: AW46 signed saved reopen destination preserves diagnosis, exact material and safe retry |
| `internal/application/import/authoring_errors_test.go:40` | `It` | *(none)* | `persistence` | `persistence` | Task01102 saved material error propagation :: AW46 signed saved reopen integrity preserves diagnosis, exact material and safe retry |
| `internal/application/import/authoring_errors_test.go:40` | `It` | *(none)* | `persistence` | `persistence` | Task01102 saved material error propagation :: AW46 signed saved reopen unavailable preserves diagnosis, exact material and safe retry |
| `internal/application/import/authoring_errors_test.go:132` | `It` | *(none)* | `persistence` | `persistence` | Task01102 canonical authoring failures :: AW35 signed integrity preserves canonical recovery code and no work mutation |
| `internal/application/import/authoring_errors_test.go:132` | `It` | *(none)* | `persistence` | `persistence` | Task01102 canonical authoring failures :: AW35 signed journal preserves canonical recovery code and no work mutation |
| `internal/application/import/authoring_errors_test.go:132` | `It` | *(none)* | `persistence` | `persistence` | Task01102 canonical authoring failures :: AW35 signed package preserves canonical recovery code and no work mutation |
| `internal/application/import/authoring_errors_test.go:132` | `It` | *(none)* | `persistence` | `persistence` | Task01102 canonical authoring failures :: AW35 signed unavailable preserves canonical recovery code and no work mutation |
| `internal/application/import/authoring_errors_test.go:132` | `It` | *(none)* | `persistence` | `persistence` | Task01102 canonical authoring failures :: AW35 signed version preserves canonical recovery code and no work mutation |
| `internal/application/import/authoring_faults_test.go:55` | `It` | *(none)* | `persistence` | `persistence` | Task01102 authoring faults :: AW06 opening receipt has no absolute path and exact unknown acknowledgement cannot allocate another binding |
| `internal/application/import/authoring_faults_test.go:76` | `It` | *(none)* | `persistence` | `persistence` | Task01102 authoring faults :: AW07 actual edits during capture preserve the tree and reject the exact submitted snapshot |
| `internal/application/import/authoring_faults_test.go:93` | `It` | *(none)* | `persistence` | `persistence` | Task01102 authoring faults :: AW08 simultaneous saves and cancelled capture cannot publish partial state or allocate duplicate candidates |
| `internal/application/import/authoring_faults_test.go:124` | `It` | *(none)* | `persistence` | `persistence` | Task01102 authoring faults :: AW09 save transaction failure and first Publish failure retain one original pending work and exact ready candidate across retry |
| `internal/application/import/authoring_finding_test.go:18` | `It` | *(none)* | `persistence` | `persistence` | Task01102 current finding and locality :: AW16 local complete replacement preserves finding lineage and rechecks owner authority before and during capture |
| `internal/application/import/authoring_finding_test.go:77` | `It` | *(none)* | `persistence` | `persistence` | Task01102 current finding and locality :: AW17 config/locality change during managed tree preparation refuses installation and retains the exact saved candidate |
| `internal/application/import/authoring_install_faults_test.go:99` | `It` | *(none)* | `persistence` | `persistence` | Task01102 interrupted install :: AW11 explicit reopen recovers commit without losing the retained displaced tree or requiring Execute |
| `internal/application/import/authoring_install_faults_test.go:99` | `It` | *(none)* | `persistence` | `persistence` | Task01102 interrupted install :: AW11 explicit reopen recovers missing-prepared without losing the retained displaced tree or requiring Execute |
| `internal/application/import/authoring_locality_test.go:26` | `It` | *(none)* | `persistence` | `persistence` | Task01102 physical locality observations :: AW37 empty-caller refuses before allocation and preserves physical profile and source state |
| `internal/application/import/authoring_locality_test.go:26` | `It` | *(none)* | `persistence` | `persistence` | Task01102 physical locality observations :: AW37 missing-caller refuses before allocation and preserves physical profile and source state |
| `internal/application/import/authoring_locality_test.go:26` | `It` | *(none)* | `persistence` | `persistence` | Task01102 physical locality observations :: AW37 missing-source refuses before allocation and preserves physical profile and source state |
| `internal/application/import/authoring_locality_test.go:26` | `It` | *(none)* | `persistence` | `persistence` | Task01102 physical locality observations :: AW37 project-alias refuses before allocation and preserves physical profile and source state |
| `internal/application/import/authoring_locality_test.go:26` | `It` | *(none)* | `persistence` | `persistence` | Task01102 physical locality observations :: AW37 relative-caller refuses before allocation and preserves physical profile and source state |
| `internal/application/import/authoring_locality_test.go:26` | `It` | *(none)* | `persistence` | `persistence` | Task01102 physical locality observations :: AW37 spool-alias refuses before allocation and preserves physical profile and source state |
| `internal/application/import/authoring_locality_test.go:88` | `It` | *(none)* | `persistence` | `persistence` | Task01102 physical locality observations :: AW38 records case-alias applicability and refuses an observed physical caller alias before allocation |
| `internal/application/import/authoring_managed_test.go:72` | `It` | *(none)* | `persistence` | `persistence` | Task01102 managed authoring :: AW10 release then real admission captures binding revision and drains controlled saved output before guarded complete-tree install |
| `internal/application/import/authoring_metadata_test.go:11` | `It` | `persistence` | *(none)* | `persistence` | Task01102 AW18 complete ready replacement inherits the current candidate purpose and title rather than its original admission defaults |
| `internal/application/import/authoring_observables_test.go:67` | `It` | *(none)* | `persistence` | `persistence` | Task01102 required observable boundaries :: AW45 base advances after complete install but before final lease commit and cannot issue stale authority |
| `internal/application/import/authoring_observables_test.go:67` | `It` | *(none)* | `persistence` | `persistence` | Task01102 required observable boundaries :: AW45 permissions advances after complete install but before final lease commit and cannot issue stale authority |
| `internal/application/import/authoring_observables_test.go:67` | `It` | *(none)* | `persistence` | `persistence` | Task01102 required observable boundaries :: AW45 runtime advances after complete install but before final lease commit and cannot issue stale authority |
| `internal/application/import/authoring_observables_test.go:109` | `It` | *(none)* | `persistence` | `persistence` | Task01102 required observable boundaries :: AW43 takeover records supersession and rejects every old writer action without changing the exact saved candidate |
| `internal/application/import/authoring_observables_test.go:131` | `It` | *(none)* | `persistence` | `persistence` | Task01102 required observable boundaries :: AW44 pending saved work is absent from Library Trash and canonical document/version/reference targets |
| `internal/application/import/authoring_observables_test.go:153` | `It` | *(none)* | `persistence` | `persistence` | Task01102 required observable boundaries :: AW40 legacy document-ID discovery rejects replaces and publishes complete edited bytes without changing prior material |
| `internal/application/import/authoring_observables_test.go:200` | `It` | *(none)* | `persistence` | `persistence` | Task01102 required observable boundaries :: AW41 cancellation after first durable capture pin reclaims staging and retains the exact original work and edited tree |
| `internal/application/import/authoring_observables_test.go:227` | `It` | *(none)* | `persistence` | `persistence` | Task01102 required observable boundaries :: AW42 base changes during saved preparation refuse before install or lease commit |
| `internal/application/import/authoring_observables_test.go:227` | `It` | *(none)* | `persistence` | `persistence` | Task01102 required observable boundaries :: AW42 permissions changes during saved preparation refuse before install or lease commit |
| `internal/application/import/authoring_preview_test.go:12` | `It` | `persistence` | *(none)* | `persistence` | Task01102 AW19 local ready candidate uses real isolated Preview and public Replace while stale candidate bases cannot silently rebase or allocate after Publish |
| `internal/application/import/authoring_reconciliation_test.go:29` | `It` | *(none)* | `persistence` | `persistence` | Task01102 explicit reconciliation :: AW39 independent finding-bound publication preserves exact stale local candidate until explicit resolution on the same document |
| `internal/application/import/authoring_reconciliation_test.go:76` | `It` | *(none)* | `persistence` | `persistence` | Task01102 explicit reconciliation :: AW31 published-held external publication retains old candidate and recovers the same binding explicitly |
| `internal/application/import/authoring_reconciliation_test.go:76` | `It` | *(none)* | `persistence` | `persistence` | Task01102 explicit reconciliation :: AW31 published-released external publication retains old candidate and recovers the same binding explicitly |
| `internal/application/import/authoring_reconciliation_test.go:76` | `It` | *(none)* | `persistence` | `persistence` | Task01102 explicit reconciliation :: AW31 ready-held external publication retains old candidate and recovers the same binding explicitly |
| `internal/application/import/authoring_reconciliation_test.go:76` | `It` | *(none)* | `persistence` | `persistence` | Task01102 explicit reconciliation :: AW31 ready-released external publication retains old candidate and recovers the same binding explicitly |
| `internal/application/import/authoring_reconciliation_test.go:154` | `It` | *(none)* | `persistence` | `persistence` | Task01102 explicit reconciliation :: AW33 missing issued root refuses open and takeover then explicit released reopen restores exact saved candidate |
| `internal/application/import/authoring_reconciliation_test.go:180` | `It` | *(none)* | `persistence` | `persistence` | Task01102 explicit reconciliation :: AW34 exact binding survives removal of historical caller while current caller remains verified |
| `internal/application/import/authoring_reopen_test.go:22` | `It` | *(none)* | `persistence` | `persistence` | Task01102 reopen guards :: AW13 legacy exact material is lazily bound and Trash during reopen preparation preserves all original edits |
| `internal/application/import/authoring_reopen_test.go:48` | `It` | *(none)* | `persistence` | `persistence` | Task01102 reopen guards :: AW14 configured source-root physical aliases refuse issuance before any source write |
| `internal/application/import/authoring_reopen_test.go:79` | `It` | *(none)* | `persistence` | `persistence` | Task01102 reopen guards :: AW15 released reopen recovers commit journal with retained exact prior material |
| `internal/application/import/authoring_reopen_test.go:79` | `It` | *(none)* | `persistence` | `persistence` | Task01102 reopen guards :: AW15 released reopen recovers missing-prepared journal with retained exact prior material |
| `internal/application/import/authoring_reopen_test.go:155` | `It` | *(none)* | `persistence` | `persistence` | Task01102 initial prior recovery :: AW26 cancel after initial prior read failure never issues an empty legacy workspace |
| `internal/application/import/authoring_reopen_test.go:155` | `It` | *(none)* | `persistence` | `persistence` | Task01102 initial prior recovery :: AW26 edited after initial prior read failure never issues an empty legacy workspace |
| `internal/application/import/authoring_reopen_test.go:155` | `It` | *(none)* | `persistence` | `persistence` | Task01102 initial prior recovery :: AW26 restart after initial prior read failure never issues an empty legacy workspace |
| `internal/application/import/authoring_reopen_test.go:155` | `It` | *(none)* | `persistence` | `persistence` | Task01102 initial prior recovery :: AW26 retry after initial prior read failure never issues an empty legacy workspace |
| `internal/application/import/authoring_reopen_test.go:251` | `It` | `persistence` | *(none)* | `persistence` | AW27 initial lease commit retry reuses exact installed prior while unissued owner edits remain guarded |
| `internal/application/import/authoring_retention_test.go:30` | `It` | `persistence` | *(none)* | `persistence` | Task01102 AW12 capture cleanup releases failed/saved pins and exclusive restart reclaims interrupted empty/nonempty staging without deleting work |
| `internal/application/import/authoring_runtime_test.go:17` | `It` | `persistence` | *(none)* | `persistence` | Task01102 AW36 signed old-runtime actions under a freshly authenticated owner are fenced before mutation and saved reopen keeps old handles separate |
| `internal/application/import/authoring_test.go:84` | `It` | *(none)* | `persistence` | `persistence` | Task01102 local authoring :: AW01 saves direct complete pending material with zero attempts and receipt-bound first publication then same-document revision |
| `internal/application/import/authoring_test.go:151` | `It` | *(none)* | `persistence` | `persistence` | Task01102 local authoring :: AW02 intentionally edited submission differs from opening baseline while stale lease and changed submitted tree are refused |
| `internal/application/import/authoring_test.go:171` | `It` | *(none)* | `persistence` | `persistence` | Task01102 local authoring :: AW03 exact same-key acknowledgement recovery returns one candidate and Replace preserves origin and history through Reject |
| `internal/application/import/authoring_test.go:206` | `It` | *(none)* | `persistence` | `persistence` | Task01102 local authoring :: AW04 refuses checkout-contained and aliased targets before creating payload directories |
| `internal/application/import/authoring_test.go:226` | `It` | *(none)* | `persistence` | `persistence` | Task01102 local authoring :: AW05 a released writer cannot submit and managed admission requires its exact released complete baseline |
| `internal/application/import/configuration_server_boundaries_test.go:31` | `It` | `persistence` | *(none)* | `persistence` | TestConfigurationPlanCannotUseFutureRevisionToApproveStaleSnapshot |
| `internal/application/import/configuration_server_boundaries_test.go:102` | `It` | `persistence` | *(none)* | `persistence` | TestActualHTTPConfigurationEmptyOptionalKeyIsInvalidAndAbsentWorks |
| `internal/application/import/configuration_server_boundaries_test.go:170` | `It` | `persistence` | *(none)* | `persistence` | TestConfigurationExpiryAppliesAfterDurableCommitAndKeepsOriginalReceipt |
| `internal/application/import/configuration_server_boundaries_test.go:231` | `It` | `persistence` | *(none)* | `persistence` | TestConfigurationEffectiveEndpointCollisionFailsPlanAndCommit |
| `internal/application/import/configuration_test.go:18` | `It` | `persistence` | *(none)* | `persistence` | TestActualConfigurationPlanNaturalReplayAliasAndRollback |
| `internal/application/import/context_refs_test.go:18` | `It` | `persistence` | *(none)* | `persistence` | T-014-05-01/02/07 import refs survive same-key concurrency, restart and explicit-version dedup with exact current filters |
| `internal/application/import/context_refs_test.go:110` | `It` | `persistence` | *(none)* | `persistence` | T-014-05-05 deduplicated import receipts hide refs from a workflow without exact version read |
| `internal/application/import/contextbinding_test.go:21` | `It` | *(none)* | `unit` | `unit` | Context binding header parsing :: accepts the closed three-key form with explicit null members |
| `internal/application/import/contextbinding_test.go:30` | `It` | *(none)* | `unit` | `unit` | Context binding header parsing :: decodes escaped Unicode once with no re-normalization |
| `internal/application/import/contextbinding_test.go:40` | `It` | *(none)* | `unit` | `unit` | Context binding header parsing :: keeps the literal string null distinct from JSON null |
| `internal/application/import/contextbinding_test.go:47` | `It` | *(none)* | `unit` | `unit` | Context binding header parsing :: rejects omitted, unknown, duplicate and mistyped members |
| `internal/application/import/contextbinding_test.go:69` | `It` | *(none)* | `unit` | `unit` | Context binding header parsing :: rejects non-UTF-8, malformed and padded base64url |
| `internal/application/import/contextbinding_test.go:81` | `It` | *(none)* | `unit` | `unit` | Context binding header parsing :: rejects embedded CR/LF that the decoder would otherwise skip |
| `internal/application/import/contextbinding_test.go:93` | `It` | *(none)* | `unit` | `unit` | Context binding header parsing :: rejects non-canonical trailing bits in an otherwise valid binding |
| `internal/application/import/contextbytes_test.go:138` | `It` | `unit` | *(none)* | `unit` | TestContextJSONScannerMatchesJSONValidAcrossSplits |
| `internal/application/import/contextbytes_test.go:179` | `It` | `unit` | *(none)* | `unit` | TestContextJSONScannerEOFMatrix |
| `internal/application/import/contextbytes_test.go:189` | `It` | `unit` | *(none)* | `unit` | TestContextJSONScannerDeepNestingWithoutAuthorQuota |
| `internal/application/import/contextbytes_test.go:196` | `It` | `unit` | *(none)* | `unit` | TestContextJSONScannerLargeInput |
| `internal/application/import/contexts_test.go:73` | `It` | `persistence` | *(none)* | `persistence` | TestContextsDirectUploadReplayScopeAndLifecycle |
| `internal/application/import/contexts_test.go:229` | `It` | `persistence` | *(none)* | `persistence` | TestContextsHTTPAdapterQueryDiscipline |
| `internal/application/import/contexts_test.go:253` | `It` | `persistence` | *(none)* | `persistence` | TestContextsHTTPFreshBindingProofMode |
| `internal/application/import/contexts_test.go:378` | `It` | `persistence` | *(none)* | `persistence` | TestContextsDeclaredJSONFailurePublishesNothingAndTextPreserved |
| `internal/application/import/document_purpose_test.go:65` | `It` | `persistence` | *(none)* | `persistence` | T011P01 import admission freezes every purpose and project name through rename replay revision restart export and protected recovery |
| `internal/application/import/document_purpose_test.go:208` | `It` | `persistence` | *(none)* | `persistence` | T011P02 optional purpose rejects malformed values and forged names without changing immutable content evidence or Review |
| `internal/application/import/document_purpose_test.go:241` | `It` | `persistence` | *(none)* | `persistence` | T011P03 authenticated HTTP generation admission and service draft replacement publication retain purpose and admission project label without a second Execute |
| `internal/application/import/document_purpose_test.go:326` | `It` | `persistence` | *(none)* | `persistence` | T011P04 finding-bound maintenance revision inherits the selected plan purpose without manufacturing result-report classification |
| `internal/application/import/document_purpose_test.go:345` | `It` | `persistence` | *(none)* | `persistence` | T011P05 a pre-extension saved generation remains unclassified without inventing a producing-time project name |
| `internal/application/import/document_purpose_test.go:369` | `It` | `persistence` | *(none)* | `persistence` | T011P06 identical explicit versions converge after rename and changed inherited defaults without rewriting history or Review |
| `internal/application/import/document_purpose_test.go:427` | `It` | `persistence` | *(none)* | `persistence` | T011P07 a consistently pre-extension import publishes an absent snapshot and permits identical explicit reimport |
| `internal/application/import/document_purpose_test.go:494` | `It` | `persistence` | *(none)* | `persistence` | T011P08 explicit revision generation and replacement purposes override inheritance while retaining snapshot and independent version state |
| `internal/application/import/document_purpose_test.go:552` | `It` | `persistence` | *(none)* | `persistence` | T011P09 post-extension absent and classified generation preserve ready intent draft and published exports through restart and protected recovery |
| `internal/application/import/document_purpose_test.go:683` | `It` | `persistence` | *(none)* | `persistence` | T011P10 authenticated malformed and forged generation and invalid replacement preserve receipts jobs drafts publication evidence and Review |
| `internal/application/import/draft_preview_scope_test.go:144` | `It` | `persistence` | *(none)* | `persistence` | T806SCOPE01 owner and existing exact draft-write/publish grants read sealed files and recover isolated preview receipts without published-version authority |
| `internal/application/import/draft_preview_scope_test.go:187` | `It` | `persistence` | *(none)* | `persistence` | T806SCOPE02 version-read alone and wrong draft/project grants cannot disclose candidate inventory or open it; stale exact revision stays refused |
| `internal/application/import/draft_preview_scope_test.go:245` | `It` | `persistence` | *(none)* | `persistence` | T806SCOPE03 revocation expiry and current binding restriction fence file chunks renderer assets renewal and saved receipt reads |
| `internal/application/import/draft_preview_scope_test.go:299` | `It` | `persistence` | *(none)* | `persistence` | T806SCOPE04 current candidate lifecycle fences exact grants and receipts but known owned session close remains available after Trash |
| `internal/application/import/draft_preview_scope_test.go:322` | `It` | `persistence` | *(none)* | `persistence` | T806SCOPE05 shared current-credential checks preserve published owner and workflow delivery and still end revoked delivery |
| `internal/application/import/drafts_test.go:34` | `It` | `persistence` | *(none)* | `persistence` | GDF01 reject a preparing typed draft durably fences its queued generation and exact replay retains its original validator |
| `internal/application/import/drafts_test.go:70` | `It` | `persistence` | *(none)* | `persistence` | GDF02 ready draft publishes the saved whole candidate atomically and a stale captured base remains ready without new Execute |
| `internal/application/import/drafts_test.go:128` | `It` | `persistence` | *(none)* | `persistence` | GDF03 draft list/read/history and publish use current exact scoped draft authority with no owner fallback |
| `internal/application/import/drafts_test.go:196` | `It` | `persistence` | *(none)* | `persistence` | GDF04 typed ready draft replacement uses exact sealed target, preserves history and publishes only the new whole candidate |
| `internal/application/import/drafts_test.go:252` | `It` | `persistence` | *(none)* | `persistence` | GDF05 replacing a stale-base ready candidate fences original saved-job continuation and never changes its base |
| `internal/application/import/drafts_test.go:294` | `It` | `persistence` | *(none)* | `persistence` | GDF06 actual draft rejection during outside-writer preparation prevents late ready application and keeps the complete saved result |
| `internal/application/import/drafts_test.go:336` | `It` | `persistence` | *(none)* | `persistence` | GDF07 draft publication commit failure rolls back candidate state and version together and exact retry does not Execute |
| `internal/application/import/drafts_test.go:383` | `It` | `persistence` | *(none)* | `persistence` | GDF08 exact draft_replace metadata remains optional, validates consuming operation and survives actual store reopen with its indexed publication |
| `internal/application/import/generation_http_test.go:49` | `It` | `persistence` | *(none)* | `persistence` | GHTTPGEN01 authenticated public generation/draft routes retain explicit-null intent and reject closed-shape and conditional-write violations |
| `internal/application/import/generation_http_test.go:105` | `It` | `persistence` | *(none)* | `persistence` | GHTTPGEN02 public draft replacement and explicit publication consume only the current saved whole candidate |
| `internal/application/import/generation_http_test.go:132` | `It` | `persistence` | *(none)* | `persistence` | GHTTPGEN03 actual multi-page draft cursor is bound to project and resource while authorized results enumerate beyond one internal batch |
| `internal/application/import/generation_http_test.go:165` | `It` | `persistence` | *(none)* | `persistence` | GHTTPGEN04 owner unfiltered draft cursor binds actual current permissions of every visible project and refuses reuse after a permission change |
| `internal/application/import/generation_http_test.go:192` | `It` | `persistence` | *(none)* | `persistence` | GHTTPGEN05 owner-derived generation workflow can follow and cancel only its own current authorized job without gaining draft publication authority |
| `internal/application/import/generation_http_test.go:240` | `It` | `persistence` | *(none)* | `persistence` | GHTTPGEN06 draft HEAD carries the GET representation media type and malformed non-single strong If-Match is invalid rather than stale |
| `internal/application/import/generation_test.go:112` | `It` | `persistence` | *(none)* | `persistence` | GGEN05 complete saved directory is prepared outside the writer and atomically published without requiring an index page |
| `internal/application/import/generation_test.go:146` | `It` | `persistence` | *(none)* | `persistence` | GGEN06 stale publication keeps a complete ready draft and exact saved continuation performs no Execute |
| `internal/application/import/generation_test.go:199` | `It` | `persistence` | *(none)* | `persistence` | GGEN07 phase collection retains preparation and independent cleanup diagnostics while Reader Review and subsequent work remain available |
| `internal/application/import/generation_test.go:271` | `It` | `persistence` | *(none)* | `persistence` | GGEN08 phase Stop cancels new heavy preparation while the complete saved directory can continue without Execute |
| `internal/application/import/generation_test.go:309` | `It` | `persistence` | *(none)* | `persistence` | GGEN09 explicit owner cancellation during preparation stays terminal and cannot apply its retained complete result |
| `internal/application/import/generation_test.go:348` | `It` | `persistence` | *(none)* | `persistence` | GGEN21 generated publication and saved continuation retain a UUID whole set through draft history and real renderer delivery |
| `internal/application/import/identity_test.go:12` | `It` | `unit` | *(none)* | `unit` | TestCanonicalInventoryPreservesLiteralEscapesAndUnicodeSeparators |
| `internal/application/import/import_test.go:188` | `It` | `persistence` | *(none)* | `persistence` | TestImportAdmissionAbandonAndCompletedReplayOrdering |
| `internal/application/import/import_test.go:246` | `It` | `persistence` | *(none)* | `persistence` | TestExplicitImmutableVersionEqualityKeepsNewBaseSeparate |
| `internal/application/import/import_test.go:281` | `It` | `persistence` | *(none)* | `persistence` | TestUploadReceiptAndOperationRecheckCurrentSavedTarget |
| `internal/application/import/import_test.go:331` | `It` | `persistence` | *(none)* | `persistence` | TestSealFilesystemFaultsRetainUnpublishedRetryableInput |
| `internal/application/import/import_test.go:377` | `It` | `persistence` | *(none)* | `persistence` | TestPublicationDatabaseCommitFaultRollsBackVersionEventAndJobResult |
| `internal/application/import/import_test.go:450` | `It` | `persistence` | *(none)* | `persistence` | TestSealCancelAbandonFencesAndCheckpointKeys |
| `internal/application/import/import_test.go:548` | `It` | `persistence` | *(none)* | `persistence` | TestTypedDraftAndAnnotationCurrentTargetScope |
| `internal/application/import/import_test.go:700` | `It` | `persistence` | *(none)* | `persistence` | TestLargeOptionalMetadataStreamsAndRemainsImmutable |
| `internal/application/import/import_test.go:753` | `It` | `persistence` | *(none)* | `persistence` | TestImportDefaultSelectionNameIsSemanticOnlyWhenUsed |
| `internal/application/import/import_test.go:867` | `It` | `persistence` | *(none)* | `persistence` | TestInlineMetadataPinCleanupSurvivesRevocationAfterDurablePut |
| `internal/application/import/import_test.go:889` | `It` | `persistence` | *(none)* | `persistence` | TestQueuedImportCancellationReleasesOnlyStoppedJobPins |
| `internal/application/import/import_test.go:950` | `It` | `persistence` | *(none)* | `persistence` | TestUploadDiscoveryPropagatesOperationalAuthorityFailure |
| `internal/application/import/import_test.go:968` | `It` | `persistence` | *(none)* | `persistence` | TestMetadataSemanticValidationIsSharedByPreviewAndAdmission |
| `internal/application/import/import_test.go:1015` | `It` | `persistence` | *(none)* | `persistence` | TestMetadataPreparationRestartReclaimsOnlyDeadCallOwnership |
| `internal/application/import/import_test.go:1070` | `It` | `persistence` | *(none)* | `persistence` | TestInterruptedImportCancelRecoveryReleasesOwnedIndexAndPins |
| `internal/application/import/import_test.go:1112` | `It` | `persistence` | *(none)* | `persistence` | TestActualCompetingPublicationAndOnceCapturedBasePreserveReplay |
| `internal/application/import/import_test.go:1213` | `It` | `persistence` | *(none)* | `persistence` | TestInterruptedSealCancellationReclaimsOnlyStoppedPartialOwnership |
| `internal/application/import/lifecycle_race_test.go:92` | `It` | `persistence` | *(none)* | `persistence` | Lifecycle accepted import cannot publish after real trash restore wins its final publication race |
| `internal/application/import/lifecycle_race_test.go:132` | `It` | `persistence` | *(none)* | `persistence` | Lifecycle in progress derived worker cannot apply after real trash restore fences its attempt |
| `internal/application/import/lifecycle_race_test.go:201` | `It` | `persistence` | *(none)* | `persistence` | Purge accepted import cannot publish after real trash purge wins its final publication race |
| `internal/application/import/lifecycle_race_test.go:241` | `It` | `persistence` | *(none)* | `persistence` | Purge in progress derived worker cannot apply after real trash purge fences its attempt |
| `internal/application/import/lifecycle_race_test.go:284` | `It` | `persistence` | *(none)* | `persistence` | Purge PR1-F2 accepted real import cannot reuse an ID purged before final publication |
| `internal/application/import/maintenance_c01_test.go:85` | `It` | `persistence` | *(none)* | `persistence` | T806C01PUB01 settled automatic and explicit ready publication keeps exact base history and separate replay |
| `internal/application/import/maintenance_c01_test.go:168` | `It` | `persistence` | *(none)* | `persistence` | T806C01PUB02 origin Trash purge permission and owner material fence linked publication before and during metadata preparation |
| `internal/application/import/maintenance_c01_test.go:217` | `It` | `persistence` | *(none)* | `persistence` | T806C01LIFE01 unobserved output or origin Trash Restore permanently ends old preview and file streams while fresh authorization succeeds |
| `internal/application/import/maintenance_c01_test.go:252` | `It` | `persistence` | *(none)* | `persistence` | T806C01BUDGET01 automatic attempt refusal preserves explicit owner Create without a second automatic allowance |
| `internal/application/import/maintenance_c01_test.go:298` | `It` | `persistence` | *(none)* | `persistence` | T806C01WORKFLOW01 exact captured workflow mutation and generation authority admits automatic output while absent or current narrowed action refuses |
| `internal/application/import/maintenance_c01_test.go:346` | `It` | `persistence` | *(none)* | `persistence` | T806C01RESUME01 real saved automatic child resumes atomically with queued parent across reopen without Execute and current policy narrowing rolls back |
| `internal/application/import/maintenance_c01_test.go:404` | `It` | `persistence` | *(none)* | `persistence` | T806C01RACE01 same and different-key selected admissions and successor publication serialize without duplicate lineage |
| `internal/application/import/maintenance_c01_test.go:603` | `It` | `persistence` | *(none)* | `persistence` | T806H01 automatic elapsed admission honors captured ceiling and current stricter project seconds without creating a child |
| `internal/application/import/maintenance_c01_test.go:696` | `It` | `persistence` | *(none)* | `persistence` | T806H02 queued generation and maintenance reservations saturate automatic capacity then release under a current narrower concurrency ceiling |
| `internal/application/import/maintenance_c01_test.go:790` | `It` | `persistence` | *(none)* | `persistence` | T806SAT01 draft saturation yields to unavailable maintenance settlement and preserves active-child progress and captured membership |
| `internal/application/import/maintenance_c01_test.go:974` | `It` | `persistence` | *(none)* | `persistence` | T806SAT02 saturated proposed draft yields to actual unknown maintenance and pauses the parent without admission or budget exhaustion |
| `internal/application/import/maintenance_c01_test.go:1075` | `It` | `persistence` | *(none)* | `persistence` | T806SAT03 one normal shared coordinator serializes automatic generation and queued maintenance through collection |
| `internal/application/import/maintenance_c01_test.go:1142` | `It` | `persistence` | *(none)* | `persistence` | T806H03 admitted automatic children recheck content output and elapsed authority at send and saved-result application boundaries |
| `internal/application/import/maintenance_c01_test.go:1254` | `It` | `persistence` | *(none)* | `persistence` | T806H04 normal parent Cancel drains definite saved work and preserves actual unknown automatic child pins without repeat or late application |
| `internal/application/import/maintenance_c01_test.go:1391` | `It` | `persistence` | *(none)* | `persistence` | T806SAT04 normal dispatcher defers same-scan inspection behind a saturated queued automatic generation without spurious owner resume |
| `internal/application/import/maintenance_c01_test.go:1507` | `It` | `persistence` | *(none)* | `persistence` | T00903 DOWN03 scheduled generation reservations send once after a durable two-to-one attempt downshift |
| `internal/application/import/maintenance_c01_test.go:1604` | `It` | `persistence` | *(none)* | `persistence` | T00903 DOWN04 completes one already-prepared durable send after the attempt cap drops |
| `internal/application/import/maintenance_c01_test.go:1698` | `It` | `persistence` | *(none)* | `persistence` | T00903 DOWN05 a sibling project's current stricter policy fences an already-prepared single-project automatic child |
| `internal/application/import/maintenance_generation_test.go:133` | `It` | `persistence` | *(none)* | `persistence` | T806GEN01 explicit owner admission and new-linked rejected retry retain exact CAS/base/root and durable replay without the completed scan clock |
| `internal/application/import/maintenance_generation_test.go:210` | `It` | `persistence` | *(none)* | `persistence` | T806GEN02 draft policy admits through the existing dispatcher and parent waits for the actual automatic child; propose never dispatches |
| `internal/application/import/maintenance_generation_test.go:272` | `It` | `persistence` | *(none)* | `persistence` | T806PREVIEW01 unpublished multi-page candidate uses isolated permanent origin and exact close; reject invalidates reads without publishing |
| `internal/application/import/maintenance_generation_test.go:376` | `It` | `persistence` | *(none)* | `persistence` | T806EOJ01 owner rejects a finding-linked preparing draft after cancelled saved output and retries a new exact-base successor across restart |
| `internal/application/import/maintenance_progress_test.go:14` | `It` | `persistence` | *(none)* | `persistence` | T806LIVE51 fixed 51-version source-less scan makes terminal progress through the real worker and existing derived dispatcher |
| `internal/application/import/maintenance_prompt_test.go:42` | `It` | `persistence` | *(none)* | `persistence` | T806PROMPT01 automatic draft dispatch supplies actual retained prompt bytes with real field newlines to the controlled provider |
| `internal/application/import/metadata_whitespace_test.go:97` | `It` | *(none)* | `persistence` | `persistence` | Metadata JSON whitespace :: validates and publishes identical parsed and indexed values with CRLF via inline |
| `internal/application/import/metadata_whitespace_test.go:97` | `It` | *(none)* | `persistence` | `persistence` | Metadata JSON whitespace :: validates and publishes identical parsed and indexed values with CRLF via sealed object |
| `internal/application/import/metadata_whitespace_test.go:97` | `It` | *(none)* | `persistence` | `persistence` | Metadata JSON whitespace :: validates and publishes identical parsed and indexed values with compact via inline |
| `internal/application/import/metadata_whitespace_test.go:97` | `It` | *(none)* | `persistence` | `persistence` | Metadata JSON whitespace :: validates and publishes identical parsed and indexed values with compact via sealed object |
| `internal/application/import/metadata_whitespace_test.go:97` | `It` | *(none)* | `persistence` | `persistence` | Metadata JSON whitespace :: validates and publishes identical parsed and indexed values with tabs via inline |
| `internal/application/import/metadata_whitespace_test.go:97` | `It` | *(none)* | `persistence` | `persistence` | Metadata JSON whitespace :: validates and publishes identical parsed and indexed values with tabs via sealed object |
| `internal/application/import/metadata_whitespace_test.go:97` | `It` | *(none)* | `persistence` | `persistence` | Metadata JSON whitespace :: validates and publishes identical parsed and indexed values with token spaces via inline |
| `internal/application/import/metadata_whitespace_test.go:97` | `It` | *(none)* | `persistence` | `persistence` | Metadata JSON whitespace :: validates and publishes identical parsed and indexed values with token spaces via sealed object |
| `internal/application/import/metadata_whitespace_test.go:97` | `It` | *(none)* | `persistence` | `persistence` | Metadata JSON whitespace :: validates and publishes identical parsed and indexed values with two spaces via inline |
| `internal/application/import/metadata_whitespace_test.go:97` | `It` | *(none)* | `persistence` | `persistence` | Metadata JSON whitespace :: validates and publishes identical parsed and indexed values with two spaces via sealed object |
| `internal/application/import/metadata_whitespace_test.go:184` | `It` | *(none)* | `persistence` | `persistence` | Metadata JSON whitespace :: retains closed-schema and byte-validity rejection in preview and admission |
| `internal/application/import/questions_http_test.go:23` | `It` | `persistence` | *(none)* | `persistence` | T5QA07 real authenticated HTTP exposes captured question scope and saved answer streams without dispatch on reopen |
| `internal/application/import/questions_http_test.go:122` | `It` | `persistence` | *(none)* | `persistence` | T5QA19 authenticated citation streams preserve exact retained bytes and current source denial without changing observation basis |
| `internal/application/import/questions_http_test.go:191` | `It` | `persistence` | *(none)* | `persistence` | T5QA20 HTTP admission refusal carries exact original key runtime and owner only for new source-policy normalization |
| `internal/application/import/questions_http_test.go:255` | `It` | `persistence` | *(none)* | `persistence` | T5QA21 reference-only citation remains honestly not retained and source inspection refuses without re-collection |
| `internal/application/import/questions_refusal_race_test.go:45` | `It` | `persistence` | *(none)* | `persistence` | T5QA22 terminal source refusal fences a surviving same-key preparation after disclosure restores and only new explicit intent admits |
| `internal/application/import/questions_retention_test.go:52` | `It` | `persistence` | *(none)* | `persistence` | T5QA12 saved question bodies obey normal Trash restore and permanent purge without replaying provider work |
| `internal/application/import/questions_retention_test.go:151` | `It` | `persistence` | *(none)* | `persistence` | T5QA13 explicit question export and coherent backup protected restore retain complete owned bytes without source or provider fabrication |
| `internal/application/import/questions_retention_test.go:303` | `It` | `persistence` | *(none)* | `persistence` | T5QA14 real question outbox replay and final event redelivery obey current owner and Trash visibility |
| `internal/application/import/questions_review_test.go:21` | `It` | `persistence` | *(none)* | `persistence` | T5QA17 normal metadata-free import accepts exact runtime regions on separate pages and retains full context through ongoing authority |
| `internal/application/import/questions_review_test.go:109` | `It` | `persistence` | *(none)* | `persistence` | T5QA18 source-policy refusal commits a terminal failed receipt without a Question or job and preserves accepted keys |
| `internal/application/import/questions_source_test.go:128` | `It` | `persistence` | *(none)* | `persistence` | T5QA08 project citation requires actual producing-attempt observation and exposes the exact captured target |
| `internal/application/import/questions_source_test.go:183` | `It` | `persistence` | *(none)* | `persistence` | T5QA09 current source denial pauses a prepared question and explicit saved continuation after permission recovery executes zero |
| `internal/application/import/questions_source_test.go:258` | `It` | `persistence` | *(none)* | `persistence` | T5QA10 normal imported Git verification corroborates only the exact accepted unobserved source identity |
| `internal/application/import/questions_source_test.go:402` | `It` | `persistence` | *(none)* | `persistence` | T5QA11 imported immutable historical intent overrides remembered current only when no explicit source mode was selected |
| `internal/application/import/questions_source_test.go:449` | `It` | `persistence` | *(none)* | `persistence` | T5QA15 producing-attempt observations cannot make a citation with an omitted required nullable union member valid |
| `internal/application/import/questions_source_test.go:476` | `It` | `persistence` | *(none)* | `persistence` | T5QA16 default question selection captures canonical imported Git evidence in pinned and current modes without explicit sources |
| `internal/application/import/questions_test.go:44` | `It` | `persistence` | *(none)* | `persistence` | T5QA01 accepted question freezes complete text and anchor while same-key replay never creates another job |
| `internal/application/import/questions_test.go:76` | `It` | `persistence` | *(none)* | `persistence` | T5QA02 complete and partial answers retain producing attempt and saved body while read and restart execute no provider |
| `internal/application/import/questions_test.go:108` | `It` | `persistence` | *(none)* | `persistence` | T5QA03 prepared question refuses retry without mutation and saved continue applies the same answer with Execute zero |
| `internal/application/import/questions_test.go:162` | `It` | `persistence` | *(none)* | `persistence` | T5QA04 malformed final or fabricated observed citation saves error history without completing the question |
| `internal/application/import/questions_test.go:256` | `It` | `persistence` | *(none)* | `persistence` | T5QA05 unprepared question retry remains explicit and creates a distinct producing attempt |
| `internal/application/import/questions_test.go:290` | `It` | `unit` | *(none)* | `unit` | T5QA06 request decoder rejects nested duplicate fields and retains complete uncapped question and display state |
| `internal/application/import/references_test.go:17` | `It` | *(none)* | `unit` | `unit` | RF01 reference decoder and identity :: preserves legacy and enriched declarations without a page/region inventory (RV-FIELDS: optional schema fields/DecodeReference normalization) |
| `internal/application/import/references_test.go:52` | `It` | *(none)* | `unit` | `unit` | RF01 reference decoder and identity :: rejects closed/null/duplicate/malformed supplied fields with field pointers (RV-CLOSED: referenceShape closed and null checks) |
| `internal/application/import/references_test.go:75` | `It` | *(none)* | `unit` | `unit` | RF01 reference decoder and identity :: derives a stable namespace UUIDv5 over length-prefixed UTF-8 identities (RV-UUID: namespace/length encoding/version bits) |
| `internal/application/import/references_test.go:92` | `It` | `persistence` | *(none)* | `persistence` | RF01 full Validate and Import preserve nonfirst reference diagnostic indexes (RV-REFERENCE-POINTER) |
| `internal/application/import/scoped_current_test.go:22` | `It` | `persistence` | *(none)* | `persistence` | TestAcceptedScopedSealUsesCapturedAndCurrentAuthority |
| `internal/application/import/scoped_test.go:24` | `It` | `persistence` | *(none)* | `persistence` | TestProductionScopedCredentialDraftWriteAndAcceptedWork |
| `internal/application/import/search_corpus_test.go:175` | `It` | *(none)* | `manual_sc19` | `manual_sc19` | SC19 real sample exhaustive variants :: SC19 deterministic checkpoint interruption reports partial separately from zero then completes both sample trees |
| `internal/application/import/search_corpus_test.go:175` | `It` | *(none)* | `persistence` | `persistence` | SC19 real sample seeded variants :: SC19 deterministic checkpoint interruption reports partial separately from zero then completes both sample trees |
| `internal/application/import/search_corpus_test.go:190` | `It` | *(none)* | `manual_sc19` | `manual_sc19` | SC19 real sample exhaustive variants :: SC19 named-project owner-default scoped and denied variants exclude F10 and trash sample canaries including cursor and events |
| `internal/application/import/search_corpus_test.go:192` | `It` | *(none)* | `persistence` | `persistence` | SC19 real sample seeded variants :: SC19 lean actual sample preserves scoped cursor and masks F10 trash bytes counts snippets and events |
| `internal/application/import/upload_stats_test.go:14` | `It` | `persistence` | *(none)* | `persistence` | TestUploadStatsMatchesAllCursorPinsAndDeduplicatesSharedBytes |

#### `./internal/application/origins` (35 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/application/origins/account_supported_test.go:19` | `It` | *(none)* | `unit` | `unit` | Production account resolver :: resolves the account home independently of HOME and XDG inputs |
| `internal/application/origins/ledger_test.go:52` | `It` | *(none)* | `unit` | `unit` | Pool and origin math :: canonicalizes origins to exact loopback strings |
| `internal/application/origins/ledger_test.go:55` | `It` | *(none)* | `unit` | `unit` | Pool and origin math :: bounds the pool |
| `internal/application/origins/ledger_test.go:62` | `It` | *(none)* | `unit` | `unit` | Pool and origin math :: refuses exactly the frozen legacy fixture ports |
| `internal/application/origins/ledger_test.go:68` | `It` | *(none)* | `unit` | `unit` | Pool and origin math :: rejects non-canonical reservation inputs before touching state |
| `internal/application/origins/ledger_test.go:96` | `It` | *(none)* | `unit` | `unit` | Pool and origin math :: canonicalizes external HTTPS origins and rejects non-origin forms |
| `internal/application/origins/ledger_test.go:123` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: initializes first use with a ready marker and a durable filled ledger |
| `internal/application/origins/ledger_test.go:143` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: creates the managed base under realistic 0755 user parents without modifying them |
| `internal/application/origins/ledger_test.go:167` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: reuses the exact tuple without rewriting the ledger |
| `internal/application/origins/ledger_test.go:178` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: returns a sticky record unchanged even when an exclusion now covers its port |
| `internal/application/origins/ledger_test.go:189` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: rejects an immutable identity conflict before publishing anything |
| `internal/application/origins/ledger_test.go:199` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: allocates distinct ports for concurrent reservations through one manager |
| `internal/application/origins/ledger_test.go:226` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: converges concurrent first use from separate managers onto one ledger |
| `internal/application/origins/ledger_test.go:275` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: never allocates legacy or excluded ports and reports exhaustion |
| `internal/application/origins/ledger_test.go:290` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: refuses a loaded record claiming a frozen legacy port |
| `internal/application/origins/ledger_test.go:304` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: cleans crashed owned publication temp files under the lock |
| `internal/application/origins/ledger_test.go:317` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: leaves no reservation when the fault strikes before the rename |
| `internal/application/origins/ledger_test.go:328` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: keeps a post-rename reservation unknown for the process and resolves it via the ledger after restart |
| `internal/application/origins/ledger_test.go:351` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: finalizes an interrupted initialization idempotently |
| `internal/application/origins/ledger_test.go:373` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: restarts initialization with a fresh ledger when nothing was published |
| `internal/application/origins/ledger_test.go:391` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: fails closed on a lost ledger under a ready marker |
| `internal/application/origins/ledger_test.go:400` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: fails closed on a foreign ledger without any marker |
| `internal/application/origins/ledger_test.go:410` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: fails closed on corrupt bytes, unknown shapes and structural conflicts |
| `internal/application/origins/ledger_test.go:433` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: fails closed on null records without reassigning a reserved origin |
| `internal/application/origins/ledger_test.go:456` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: fails closed on an unknown marker shape |
| `internal/application/origins/ledger_test.go:465` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: never reuses a tombstoned identity or port |
| `internal/application/origins/ledger_test.go:483` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: validates per-library binding markers against the opened ledger under the shared lock |
| `internal/application/origins/ledger_test.go:511` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: fails closed on permissive or substituted state files |
| `internal/application/origins/ledger_test.go:527` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: fails closed on a group-writable or symlinked ancestor above the managed base |
| `internal/application/origins/ledger_test.go:542` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: reserves outside-pool preferred ports, records canonical external origin history and refuses cross-tuple or sticky-port conflicts |
| `internal/application/origins/ledger_test.go:599` | `It` | *(none)* | `persistence` | `persistence` | Ledger reservations :: preserves fault semantics when appending an external origin alias and refuses tombstoned or corrupt external_origins |
| `internal/application/origins/platform_test.go:12` | `It` | *(none)* | `unit` | `unit` | Per-user base layout :: derives the darwin base from the account home |
| `internal/application/origins/platform_test.go:17` | `It` | *(none)* | `unit` | `unit` | Per-user base layout :: derives the linux base from the account home |
| `internal/application/origins/platform_test.go:22` | `It` | *(none)* | `unit` | `unit` | Per-user base layout :: rejects unsupported platforms and non-absolute homes |
| `internal/application/origins/platform_test.go:30` | `It` | *(none)* | `unit` | `unit` | Per-user base layout :: fails closed when the injected resolver cannot produce an account home |

#### `./internal/application/query` (260 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/application/query/annotations_test.go:35` | `It` | `persistence` | *(none)* | `persistence` | Annotations T-005-02-01 X19 C07 exact page anchors and original history |
| `internal/application/query/annotations_test.go:84` | `It` | `persistence` | *(none)* | `persistence` | Annotations T-005-02-02 concurrent CAS replay and rollback of history pins events receipts |
| `internal/application/query/annotations_test.go:141` | `It` | `persistence` | *(none)* | `persistence` | Revisit absent stored false filtering and Review independence |
| `internal/application/query/annotations_test.go:183` | `It` | `persistence` | *(none)* | `persistence` | Annotations Save context lifetime wins a concurrent collection reservation |
| `internal/application/query/annotations_test.go:210` | `It` | `persistence` | *(none)* | `persistence` | Annotations and Revisit owner-only views receipts and batched event visibility |
| `internal/application/query/annotations_test.go:319` | `It` | `persistence` | *(none)* | `persistence` | Annotations RR1-F3 receipt identity retains body operation target and context binding on create and edit |
| `internal/application/query/annotations_test.go:404` | `It` | `persistence` | *(none)* | `persistence` | Annotations RR2-A-1 inline and saved context representations share stored binding on create and edit |
| `internal/application/query/annotations_test.go:514` | `It` | `persistence` | *(none)* | `persistence` | Annotations RR2-A-1 concurrent inline sessions replay the first committed implicit binding |
| `internal/application/query/annotations_test.go:599` | `It` | `persistence` | *(none)* | `persistence` | Annotations Revisit EE1-1 active archived writes and exact blocked lifecycle with no durable mutation |
| `internal/application/query/assessments_test.go:170` | `It` | *(none)* | `persistence` | `persistence` | assessments selection :: composes the no-capture applicable for a never-observed version |
| `internal/application/query/assessments_test.go:188` | `It` | *(none)* | `persistence` | `persistence` | assessments selection :: selects a verification-created first capture for the pinned family |
| `internal/application/query/assessments_test.go:214` | `It` | *(none)* | `persistence` | `persistence` | assessments selection :: answers 404 for foreign targets and null for unprojectable scopes |
| `internal/application/query/assessments_test.go:236` | `It` | *(none)* | `persistence` | `persistence` | assessments selection :: serves exactly the stored units of one coverage set |
| `internal/application/query/assessments_test.go:257` | `It` | *(none)* | `persistence` | `persistence` | assessments selection :: composes the status source section with the reason precedence |
| `internal/application/query/assessments_test.go:313` | `It` | *(none)* | `persistence` | `persistence` | assessments selection :: hides the assessments surface from out-of-scope principals |
| `internal/application/query/assessments_test.go:372` | `It` | *(none)* | `persistence` | `persistence` | assessments validation :: T806COVER01 isolates scan contributions and binds coverage cursors to their selectors and filters |
| `internal/application/query/assessments_test.go:524` | `It` | *(none)* | `persistence` | `persistence` | assessments validation :: carries next_cursor and validates the cursor like the other lists |
| `internal/application/query/assessments_test.go:549` | `It` | *(none)* | `persistence` | `persistence` | assessments validation :: selects the latest capture of exactly the version's pinned selection |
| `internal/application/query/assessments_test.go:563` | `It` | *(none)* | `persistence` | `persistence` | assessments validation :: answers 404 for real attempts, targets and coverage sets of another version or selection |
| `internal/application/query/assessments_test.go:586` | `It` | *(none)* | `persistence` | `persistence` | assessments validation :: lets the latest row decide a source's reason even when it is weaker |
| `internal/application/query/assessments_test.go:601` | `It` | *(none)* | `persistence` | `persistence` | assessments validation :: discloses nothing of the version to a principal of another project |
| `internal/application/query/copies_test.go:62` | `It` | `persistence` | *(none)* | `persistence` | Copies backup production snapshot protects objects during actual purge and verifies full bytes |
| `internal/application/query/copies_test.go:101` | `It` | `persistence` | *(none)* | `persistence` | Copies protected restore invalidates old tokens rotates once and retains fresh sessions on normal reopen |
| `internal/application/query/copies_test.go:333` | `It` | `persistence` | *(none)* | `persistence` | Copies checkpoint failures preserve the prior complete set and resume the exact set without new publication |
| `internal/application/query/copies_test.go:380` | `It` | `persistence` | *(none)* | `persistence` | Copies cancelled capture stays protected until explicit abandon and equivalent replay cannot recapture |
| `internal/application/query/copies_test.go:414` | `It` | `persistence` | *(none)* | `persistence` | Copies protected running-daemon route replays one acceptance and rejects wrong session discovery origin host and forwarding |
| `internal/application/query/copies_test.go:459` | `It` | `persistence` | *(none)* | `persistence` | Copies actual capture barrier permits library writes while purge cannot collect the unpinned snapshot |
| `internal/application/query/copies_test.go:577` | `It` | `persistence` | *(none)* | `persistence` | Copies whole-set retention honors actual verify use and indefinite default before expiring an older set |
| `internal/application/query/copies_test.go:657` | `It` | `persistence` | *(none)* | `persistence` | Copies detached capture and publication reject changed authority cancellation and generations |
| `internal/application/query/copies_test.go:719` | `It` | `persistence` | *(none)* | `persistence` | Copies backup manifest tree and inventory mutation classes reject incomplete or mismatched sets |
| `internal/application/query/copies_test.go:780` | `It` | `persistence` | *(none)* | `persistence` | Copies signed local grammar corpus starts from successful owner input and rejects each invalid class without effects |
| `internal/application/query/copies_test.go:845` | `It` | `persistence` | *(none)* | `persistence` | Copies every persisted snapshot owner branch requires its object metadata including non-version ownership |
| `internal/application/query/copies_test.go:893` | `It` | `persistence` | *(none)* | `persistence` | Copies unavailable destination before capture records failed attempt rather than a running job |
| `internal/application/query/copies_test.go:909` | `It` | `persistence` | *(none)* | `persistence` | Copies zero and MiB object checkpoints validate prefixes and truncate only unsynced suffixes |
| `internal/application/query/copy_correction_test.go:42` | `It` | `persistence` | *(none)* | `persistence` | CR1 G3 refuses a foreign valid recovered export |
| `internal/application/query/copy_correction_test.go:74` | `It` | `persistence` | *(none)* | `persistence` | CR1 G4 exports full annotation history after cross-version reattachment |
| `internal/application/query/copy_correction_test.go:102` | `It` | `persistence` | *(none)* | `persistence` | CR1 G5 rejects checksum-consistent nested and inner identity mutations |
| `internal/application/query/copy_correction_test.go:144` | `It` | `persistence` | *(none)* | `persistence` | CR1 G8 failed destination ancestor sync prevents completion |
| `internal/application/query/copy_correction_test.go:195` | `It` | `persistence` | *(none)* | `persistence` | CR1 G7 actual dispatcher advances real queued work throughout long phases and drains before exit |
| `internal/application/query/copy_correction_test.go:336` | `It` | `persistence` | *(none)* | `persistence` | CR1 G6 restored complete rows cannot delete origin backups |
| `internal/application/query/copy_correction_test.go:405` | `It` | `persistence` | *(none)* | `persistence` | CR1 G3 frozen output binding covers directory ZIP plain and separate two-output recovery |
| `internal/application/query/copy_correction_test.go:516` | `It` | `persistence` | *(none)* | `persistence` | CR1 G4 complete retained A B C identity closure preserves object bytes deletion and outside payload anchors |
| `internal/application/query/copy_correction_test.go:630` | `It` | `persistence` | *(none)* | `persistence` | CR1 G7 cancellation fences immediately but confirms stop and permits abandon only after drain |
| `internal/application/query/copy_correction_test.go:678` | `It` | `persistence` | *(none)* | `persistence` | CR1 G5 every emitted family rejects checksum-consistent semantic mutations |
| `internal/application/query/copy_correction_test.go:761` | `It` | `persistence` | *(none)* | `persistence` | CR1 G7 queued cancellation retains resumable identity and a linked retry claims its actual generation |
| `internal/application/query/copy_correction_test.go:803` | `It` | `persistence` | *(none)* | `persistence` | CR1 G7 terminal failed job still owns its phase until the dispatcher collects it |
| `internal/application/query/copy_correction_test.go:832` | `It` | `persistence` | *(none)* | `persistence` | CR1 G3 partial sidecar recovery and missing expected bindings refuse completion |
| `internal/application/query/copy_correction_test.go:882` | `It` | `persistence` | *(none)* | `persistence` | CR1 G3 recovery refuses extra output bytes outside the index-bound payload roots |
| `internal/application/query/copy_correction_test.go:914` | `It` | `persistence` | *(none)* | `persistence` | CR1 G8 every export tree directory sync failure retains exact ownership until a clean retry |
| `internal/application/query/copy_cr2_test.go:109` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 Review declared semantic corpus :: action enum |
| `internal/application/query/copy_cr2_test.go:109` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 Review declared semantic corpus :: effective transition |
| `internal/application/query/copy_cr2_test.go:109` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 Review declared semantic corpus :: new enum |
| `internal/application/query/copy_cr2_test.go:109` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 Review declared semantic corpus :: no no-op event |
| `internal/application/query/copy_cr2_test.go:109` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 Review declared semantic corpus :: old enum |
| `internal/application/query/copy_cr2_test.go:109` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 Review declared semantic corpus :: other state stamp |
| `internal/application/query/copy_cr2_test.go:109` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 Review declared semantic corpus :: reviewed stamp |
| `internal/application/query/copy_cr2_test.go:111` | `It` | `persistence` | *(none)* | `persistence` | CR2 G5 selected Note anchors cannot select another document with matching context |
| `internal/application/query/copy_cr2_test.go:209` | `It` | *(none)* | `persistence` | `persistence` | CR2 G7 stale cancelled selection cannot mutate retry or abandoned set :: backup abandon |
| `internal/application/query/copy_cr2_test.go:209` | `It` | *(none)* | `persistence` | `persistence` | CR2 G7 stale cancelled selection cannot mutate retry or abandoned set :: backup retry |
| `internal/application/query/copy_cr2_test.go:209` | `It` | *(none)* | `persistence` | `persistence` | CR2 G7 stale cancelled selection cannot mutate retry or abandoned set :: export abandon |
| `internal/application/query/copy_cr2_test.go:209` | `It` | *(none)* | `persistence` | `persistence` | CR2 G7 stale cancelled selection cannot mutate retry or abandoned set :: export retry |
| `internal/application/query/copy_cr2_test.go:211` | `It` | `persistence` | *(none)* | `persistence` | CR2 G7 actual access configuration change drains held export into durable failure retaining pins |
| `internal/application/query/copy_cr2_test.go:277` | `It` | `persistence` | *(none)* | `persistence` | CR2 G5 declared dependency membership and document relationships use the entire index |
| `internal/application/query/copy_cr2_test.go:306` | `It` | `persistence` | *(none)* | `persistence` | CR2 G5 legitimate Review effective transitions and all current states verify without weakening history |
| `internal/application/query/copy_cr2_test.go:354` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 source dependency preserves its declared local identity and payload state :: declared kind |
| `internal/application/query/copy_cr2_test.go:354` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 source dependency preserves its declared local identity and payload state :: inner local identity |
| `internal/application/query/copy_cr2_test.go:354` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 source dependency preserves its declared local identity and payload state :: reference only state |
| `internal/application/query/copy_cr2_test.go:354` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 source dependency preserves its declared local identity and payload state :: uppercase Git revision |
| `internal/application/query/copy_cr2_test.go:354` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 source dependency preserves its declared local identity and payload state :: uppercase snapshot hash |
| `internal/application/query/copy_cr2_test.go:430` | `It` | *(none)* | `persistence` | `persistence` | CR2 G7 revoked authority stops both admission and worker-first paths with cancellation precedence :: cancel intent wins over failure |
| `internal/application/query/copy_cr2_test.go:430` | `It` | *(none)* | `persistence` | `persistence` | CR2 G7 revoked authority stops both admission and worker-first paths with cancellation precedence :: preclaim admission |
| `internal/application/query/copy_cr2_test.go:430` | `It` | *(none)* | `persistence` | `persistence` | CR2 G7 revoked authority stops both admission and worker-first paths with cancellation precedence :: worker sees denial before polling |
| `internal/application/query/copy_cr2_test.go:496` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 whole-version navigation and deleted Note null coupling :: declared action |
| `internal/application/query/copy_cr2_test.go:496` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 whole-version navigation and deleted Note null coupling :: declared actor identity |
| `internal/application/query/copy_cr2_test.go:496` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 whole-version navigation and deleted Note null coupling :: declared operation identity |
| `internal/application/query/copy_cr2_test.go:496` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 whole-version navigation and deleted Note null coupling :: delete action is tombstone |
| `internal/application/query/copy_cr2_test.go:496` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 whole-version navigation and deleted Note null coupling :: live body required |
| `internal/application/query/copy_cr2_test.go:496` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 whole-version navigation and deleted Note null coupling :: tombstone body |
| `internal/application/query/copy_cr2_test.go:496` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 whole-version navigation and deleted Note null coupling :: tombstone body object |
| `internal/application/query/copy_cr2_test.go:496` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 whole-version navigation and deleted Note null coupling :: tombstone saved context |
| `internal/application/query/copy_cr2_test.go:496` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 whole-version navigation and deleted Note null coupling :: tombstone selected text |
| `internal/application/query/copy_cr2_test.go:496` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 whole-version navigation and deleted Note null coupling :: whole current query |
| `internal/application/query/copy_cr2_test.go:496` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 whole-version navigation and deleted Note null coupling :: whole original fragment |
| `internal/application/query/copy_cr2_test.go:556` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 valid source descriptor variants retain distinct dependency meanings :: included Git |
| `internal/application/query/copy_cr2_test.go:556` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 valid source descriptor variants retain distinct dependency meanings :: included snapshot |
| `internal/application/query/copy_cr2_test.go:556` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 valid source descriptor variants retain distinct dependency meanings :: missing selected snapshot asset refuses import |
| `internal/application/query/copy_cr2_test.go:556` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 valid source descriptor variants retain distinct dependency meanings :: reference Git |
| `internal/application/query/copy_cr2_test.go:556` | `It` | *(none)* | `persistence` | `persistence` | CR2 G5 valid source descriptor variants retain distinct dependency meanings :: reference snapshot |
| `internal/application/query/copy_cr3_test.go:55` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 effective selected source digest binds verified payload :: explicit mismatch |
| `internal/application/query/copy_cr3_test.go:55` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 effective selected source digest binds verified payload :: explicit precedence positive |
| `internal/application/query/copy_cr3_test.go:55` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 effective selected source digest binds verified payload :: fallback mismatch |
| `internal/application/query/copy_cr3_test.go:91` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 selected Note pages join exact payload authority :: current missing |
| `internal/application/query/copy_cr3_test.go:91` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 selected Note pages join exact payload authority :: directory |
| `internal/application/query/copy_cr3_test.go:91` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 selected Note pages join exact payload authority :: noncanonical symlink |
| `internal/application/query/copy_cr3_test.go:91` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 selected Note pages join exact payload authority :: ordinary non HTML |
| `internal/application/query/copy_cr3_test.go:91` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 selected Note pages join exact payload authority :: original missing |
| `internal/application/query/copy_cr3_test.go:91` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 selected Note pages join exact payload authority :: retained history missing |
| `internal/application/query/copy_cr3_test.go:117` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 stored reader pages remain canonical HTML :: non HTML file |
| `internal/application/query/copy_cr3_test.go:117` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 stored reader pages remain canonical HTML :: symlink |
| `internal/application/query/copy_cr3_test.go:188` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 authored wrong-document reference remains exact and unavailable :: exact excluded tuple |
| `internal/application/query/copy_cr3_test.go:188` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 authored wrong-document reference remains exact and unavailable :: exact purged tuple |
| `internal/application/query/copy_cr3_test.go:188` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 authored wrong-document reference remains exact and unavailable :: exact selected unresolved page |
| `internal/application/query/copy_cr3_test.go:188` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 authored wrong-document reference remains exact and unavailable :: unknown tuple |
| `internal/application/query/copy_cr3_test.go:188` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 authored wrong-document reference remains exact and unavailable :: wrong excluded tuple |
| `internal/application/query/copy_cr3_test.go:188` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 authored wrong-document reference remains exact and unavailable :: wrong purged tuple |
| `internal/application/query/copy_cr3_test.go:188` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 authored wrong-document reference remains exact and unavailable :: wrong selected ZIP |
| `internal/application/query/copy_cr3_test.go:188` | `It` | *(none)* | `persistence` | `persistence` | CR3 G5 authored wrong-document reference remains exact and unavailable :: wrong selected directory |
| `internal/application/query/copy_cr3_test.go:261` | `It` | `persistence` | *(none)* | `persistence` | CR3 G5 forward selected Note pages use their target version root |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: notes REAL/page.html directory |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: notes REAL/page.html zip |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: notes alias/page.html directory |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: notes alias/page.html zip |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: page_position REAL/page.html directory |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: page_position REAL/page.html zip |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: page_position alias/page.html directory |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: page_position alias/page.html zip |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: reader_preference REAL/page.html directory |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: reader_preference REAL/page.html zip |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: reader_preference alias/page.html directory |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: reader_preference alias/page.html zip |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: reading_position REAL/page.html directory |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: reading_position REAL/page.html zip |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: reading_position alias/page.html directory |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: reading_position alias/page.html zip |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: source REAL/page.html directory |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: source REAL/page.html zip |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: source alias/page.html directory |
| `internal/application/query/copy_cr4_test.go:231` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 metadata claims require exact canonical inventory facts :: source alias/page.html zip |
| `internal/application/query/copy_cr4_test.go:255` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected retained sources cannot waive a required asset :: alias included directory |
| `internal/application/query/copy_cr4_test.go:255` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected retained sources cannot waive a required asset :: alias included zip |
| `internal/application/query/copy_cr4_test.go:255` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected retained sources cannot waive a required asset :: alias unavailable directory |
| `internal/application/query/copy_cr4_test.go:255` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected retained sources cannot waive a required asset :: alias unavailable zip |
| `internal/application/query/copy_cr4_test.go:255` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected retained sources cannot waive a required asset :: alias/page.html included directory |
| `internal/application/query/copy_cr4_test.go:255` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected retained sources cannot waive a required asset :: alias/page.html included zip |
| `internal/application/query/copy_cr4_test.go:255` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected retained sources cannot waive a required asset :: alias/page.html unavailable directory |
| `internal/application/query/copy_cr4_test.go:255` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected retained sources cannot waive a required asset :: alias/page.html unavailable zip |
| `internal/application/query/copy_cr4_test.go:255` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected retained sources cannot waive a required asset :: missing.html included directory |
| `internal/application/query/copy_cr4_test.go:255` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected retained sources cannot waive a required asset :: missing.html included zip |
| `internal/application/query/copy_cr4_test.go:255` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected retained sources cannot waive a required asset :: missing.html unavailable directory |
| `internal/application/query/copy_cr4_test.go:255` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected retained sources cannot waive a required asset :: missing.html unavailable zip |
| `internal/application/query/copy_cr4_test.go:255` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected retained sources cannot waive a required asset :: real included directory |
| `internal/application/query/copy_cr4_test.go:255` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected retained sources cannot waive a required asset :: real included zip |
| `internal/application/query/copy_cr4_test.go:255` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected retained sources cannot waive a required asset :: real unavailable directory |
| `internal/application/query/copy_cr4_test.go:255` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected retained sources cannot waive a required asset :: real unavailable zip |
| `internal/application/query/copy_cr4_test.go:285` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 serialized inventory must equal actual namespace :: ancestor alias ZIP |
| `internal/application/query/copy_cr4_test.go:285` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 serialized inventory must equal actual namespace :: ancestor alias directory |
| `internal/application/query/copy_cr4_test.go:285` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 serialized inventory must equal actual namespace :: case alias ZIP |
| `internal/application/query/copy_cr4_test.go:285` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 serialized inventory must equal actual namespace :: case alias directory |
| `internal/application/query/copy_cr4_test.go:300` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 reference-only source does not assert retained bytes :: ZIP |
| `internal/application/query/copy_cr4_test.go:300` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 reference-only source does not assert retained bytes :: directory |
| `internal/application/query/copy_cr4_test.go:342` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 forward Note claims use the exact selected target inventory :: ZIP |
| `internal/application/query/copy_cr4_test.go:342` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 forward Note claims use the exact selected target inventory :: directory |
| `internal/application/query/copy_cr4_test.go:416` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 empty inventory still describes a directory root :: ZIP explicit directory |
| `internal/application/query/copy_cr4_test.go:416` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 empty inventory still describes a directory root :: ZIP explicit file |
| `internal/application/query/copy_cr4_test.go:416` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 empty inventory still describes a directory root :: ZIP explicit link |
| `internal/application/query/copy_cr4_test.go:416` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 empty inventory still describes a directory root :: ZIP implicit root |
| `internal/application/query/copy_cr4_test.go:416` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 empty inventory still describes a directory root :: directory file root |
| `internal/application/query/copy_cr4_test.go:416` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 empty inventory still describes a directory root :: directory link root |
| `internal/application/query/copy_cr4_test.go:416` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 empty inventory still describes a directory root :: empty directory |
| `internal/application/query/copy_cr4_test.go:507` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 ZIP typed parent cannot contradict its prefix children :: file parent |
| `internal/application/query/copy_cr4_test.go:507` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 ZIP typed parent cannot contradict its prefix children :: link parent |
| `internal/application/query/copy_cr4_test.go:507` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 ZIP typed parent cannot contradict its prefix children :: outer versions file |
| `internal/application/query/copy_cr4_test.go:507` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 ZIP typed parent cannot contradict its prefix children :: outer versions link |
| `internal/application/query/copy_cr4_test.go:507` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 ZIP typed parent cannot contradict its prefix children :: selected root file |
| `internal/application/query/copy_cr4_test.go:507` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 ZIP typed parent cannot contradict its prefix children :: selected root link |
| `internal/application/query/copy_cr4_test.go:509` | `It` | `persistence` | *(none)* | `persistence` | CR4 G5 ZIP implied directory needs no redundant header |
| `internal/application/query/copy_cr4_test.go:559` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 plain payload with separate metadata shares exact facts :: Note ZIP |
| `internal/application/query/copy_cr4_test.go:559` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 plain payload with separate metadata shares exact facts :: Note directory |
| `internal/application/query/copy_cr4_test.go:559` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 plain payload with separate metadata shares exact facts :: reader ZIP |
| `internal/application/query/copy_cr4_test.go:559` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 plain payload with separate metadata shares exact facts :: reader directory |
| `internal/application/query/copy_cr4_test.go:559` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 plain payload with separate metadata shares exact facts :: source ZIP |
| `internal/application/query/copy_cr4_test.go:559` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 plain payload with separate metadata shares exact facts :: source directory |
| `internal/application/query/copy_cr4_test.go:614` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected ZIP roots require exact membership rather than count :: extra roots cannot compensate |
| `internal/application/query/copy_cr4_test.go:614` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 selected ZIP roots require exact membership rather than count :: implicit selected empty roots |
| `internal/application/query/copy_cr4_test.go:645` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 verified inventory uses original canonical JSONL grammar :: extra blank LF |
| `internal/application/query/copy_cr4_test.go:645` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 verified inventory uses original canonical JSONL grammar :: final LF required |
| `internal/application/query/copy_cr4_test.go:645` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 verified inventory uses original canonical JSONL grammar :: size spelling |
| `internal/application/query/copy_cr4_test.go:645` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 verified inventory uses original canonical JSONL grammar :: whitespace |
| `internal/application/query/copy_cr4_test.go:699` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 one selected versions-layout root rejects a sibling :: ZIP exact root |
| `internal/application/query/copy_cr4_test.go:699` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 one selected versions-layout root rejects a sibling :: ZIP extra sibling |
| `internal/application/query/copy_cr4_test.go:699` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 one selected versions-layout root rejects a sibling :: directory exact root |
| `internal/application/query/copy_cr4_test.go:699` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 one selected versions-layout root rejects a sibling :: directory extra sibling |
| `internal/application/query/copy_cr4_test.go:725` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 empty indexed ZIP root keeps its parent a directory :: file parent |
| `internal/application/query/copy_cr4_test.go:725` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 empty indexed ZIP root keeps its parent a directory :: implicit directory parent |
| `internal/application/query/copy_cr4_test.go:725` | `It` | *(none)* | `persistence` | `persistence` | CR4 G5 empty indexed ZIP root keeps its parent a directory :: link parent |
| `internal/application/query/copy_export_test.go:21` | `It` | `persistence` | *(none)* | `persistence` | Copies scoped export plan and directory ZIP inventories preserve distinct version roots |
| `internal/application/query/copy_export_test.go:45` | `It` | `persistence` | *(none)* | `persistence` | Copies scoped export finalization failures retry the same frozen plan and explicit abandon releases only its output |
| `internal/application/query/copy_export_test.go:91` | `It` | `persistence` | *(none)* | `persistence` | Copies retained verification expectation objects are opt-in while ordinary payload source bytes stay unconditional |
| `internal/application/query/copy_export_test.go:139` | `It` | `persistence` | *(none)* | `persistence` | Copies recovered publication sync failures keep exact ownership for backup and separate-metadata directory ZIP exports |
| `internal/application/query/copy_export_test.go:221` | `It` | `persistence` | *(none)* | `persistence` | Copies export index and anchored record mutation corpus rejects structural and identity drift |
| `internal/application/query/copy_export_test.go:276` | `It` | `persistence` | *(none)* | `persistence` | Copies selector lifecycle and paged frozen membership classes keep exact version identities |
| `internal/application/query/evidence_availability_test.go:34` | `It` | *(none)* | `persistence` | `persistence` | evidence view read errors (G3/W2d) :: propagates a general read error instead of a false source fact |
| `internal/application/query/evidence_availability_test.go:44` | `It` | *(none)* | `persistence` | `persistence` | evidence view read errors (G3/W2d) :: keeps the session recheck ahead of a retained read error |
| `internal/application/query/evidence_availability_test.go:62` | `It` | *(none)* | `persistence` | `persistence` | evidence view read errors (G3/W2d) :: keeps a mid-read loss of source.read as state-1 denied over a read error |
| `internal/application/query/evidence_availability_test.go:102` | `It` | *(none)* | `persistence` | `persistence` | project sources pagination (G11) :: sorts unsorted configuration input and pages deterministically |
| `internal/application/query/evidence_view_test.go:78` | `It` | *(none)* | `persistence` | `persistence` | evidence view states :: serves the retained excerpt for snapshot-kind evidence (state 2) |
| `internal/application/query/evidence_view_test.go:87` | `It` | *(none)* | `persistence` | `persistence` | evidence view states :: reports missing_retained_bytes when the asset entry is absent (state 3a, snapshot kind) |
| `internal/application/query/evidence_view_test.go:96` | `It` | *(none)* | `persistence` | `persistence` | evidence view states :: reports missing_retained_bytes when the asset entry is absent (state 3a, git selected_snapshot) |
| `internal/application/query/evidence_view_test.go:104` | `It` | *(none)* | `persistence` | `persistence` | evidence view states :: withholds the excerpt when a permission generation advances mid-read (D9) |
| `internal/application/query/evidence_view_test.go:144` | `It` | *(none)* | `persistence` | `persistence` | evidence view states (W2c) :: returns state 1 denied for a scoped reader without source.read |
| `internal/application/query/evidence_view_test.go:153` | `It` | *(none)* | `persistence` | `persistence` | evidence view states (W2c) :: serves a scoped reader with version.read and source.read |
| `internal/application/query/evidence_view_test.go:162` | `It` | *(none)* | `persistence` | `persistence` | evidence view states (W2c) :: answers 404 for an unknown evidence id in a visible version (S29) |
| `internal/application/query/evidence_view_test.go:168` | `It` | *(none)* | `persistence` | `persistence` | evidence view states (W2c) :: rejects a foreign cursor binding on the history read (S26) |
| `internal/application/query/evidence_view_test.go:183` | `It` | *(none)* | `persistence` | `persistence` | evidence view states (W2c) :: reports line_range_out_of_bounds when the retained excerpt range is past EOF (S12) |
| `internal/application/query/freshness_test.go:12` | `It` | `unit` | *(none)* | `unit` | T-008-03 composes fixed pages, partial and late scoped history, exact trigger resolution and latest availability exception |
| `internal/application/query/generation_lifetime_test.go:80` | `It` | `persistence` | *(none)* | `persistence` | GGEN04 real upload abandon and batched document purge preserve current and replaced draft inventory through restart |
| `internal/application/query/lifecycle_test.go:40` | `It` | `unit` | *(none)* | `unit` | Lifecycle document transitions reject resurrection and preserve previous state |
| `internal/application/query/lifecycle_test.go:51` | `It` | `persistence` | *(none)* | `persistence` | Lifecycle real archive trash restore preserves Review Revisit Notes and eligible-input authority T-005-03 |
| `internal/application/query/lifecycle_test.go:97` | `It` | `persistence` | *(none)* | `persistence` | Lifecycle confirmation replay expiry alias and impact freshness |
| `internal/application/query/lifecycle_test.go:146` | `It` | `persistence` | *(none)* | `persistence` | Lifecycle atomic rollback alias collision concurrent replay and late synthetic maintenance |
| `internal/application/query/lifecycle_test.go:208` | `It` | `persistence` | *(none)* | `persistence` | Lifecycle owner-only plans list and current event masking |
| `internal/application/query/package_test.go:17` | `It` | `unit` | *(none)* | `unit` | TestPackageWriterCrossesZip64EntryBoundaryWithoutCaps |
| `internal/application/query/personal_test.go:151` | `It` | `persistence` | *(none)* | `persistence` | TestPersonalResourcesIndependentValidatorsAndCanonicalPages |
| `internal/application/query/personal_test.go:247` | `It` | `persistence` | *(none)* | `persistence` | TestPersonalAbsentWireDefaultsAndPointerLink |
| `internal/application/query/personal_test.go:285` | `It` | `persistence` | *(none)* | `persistence` | TestPersonalStoredDefaultsRoundTripWithRealValidators |
| `internal/application/query/provider_lifecycle_test.go:15` | `It` | `persistence` | *(none)* | `persistence` | PA15 Trash fences provider results and purge waits for actual unresolved external work |
| `internal/application/query/provider_lifecycle_test.go:180` | `It` | *(none)* | `persistence` | `persistence` | PA28 terminal local jobs and restored orphan uncertainty retain target applicability until external resolution :: restored orphan |
| `internal/application/query/provider_lifecycle_test.go:180` | `It` | *(none)* | `persistence` | `persistence` | PA28 terminal local jobs and restored orphan uncertainty retain target applicability until external resolution :: terminal job |
| `internal/application/query/provider_restore_availability_test.go:47` | `It` | `persistence` | *(none)* | `persistence` | PA48 terminal orphan-only resolution releases only execution inputs through actual GC restart and repeated older restores |
| `internal/application/query/provider_restore_availability_test.go:179` | `It` | `persistence` | *(none)* | `persistence` | PA32 actual protected restore retains only verified copied orphan bytes despite unowned ready metadata |
| `internal/application/query/provider_restore_availability_test.go:293` | `It` | `persistence` | *(none)* | `persistence` | PA58 last continue never dispatches when real saved bytes or inputs vanish and stale read callbacks cannot change a newer owner |
| `internal/application/query/provider_restore_availability_test.go:444` | `It` | `persistence` | *(none)* | `persistence` | PA66 settled never-dispatched orphan carriers release only execution pins through real GC and older snapshot retention |
| `internal/application/query/provider_restore_availability_test.go:544` | `It` | `persistence` | *(none)* | `persistence` | PA69 actual SIGKILL during verified continuation Read reclaims only dead reader pins at exclusive reopen |
| `internal/application/query/provider_restore_availability_test.go:732` | `It` | `persistence` | *(none)* | `persistence` | PA75 real Foundation continuation verifies exact bytes then atomically claims applies and releases every reader pin |
| `internal/application/query/provider_restore_availability_test.go:787` | `It` | `persistence` | *(none)* | `persistence` | PA76 normal preclaim context stop preserves the queued reservation and actual Foundation read-pin cleanup |
| `internal/application/query/provider_restore_availability_test.go:854` | `It` | `persistence` | *(none)* | `persistence` | PA79 actual prepared backup plus explicit no-call retention releases execution inputs only after normal owner terminalization |
| `internal/application/query/provider_restore_availability_test.go:1061` | `It` | `persistence` | *(none)* | `persistence` | PA83 real protected older restore retains a later orphan-only result whose identical bytes already have an independent owner |
| `internal/application/query/purge_correction_test.go:20` | `It` | `persistence` | *(none)* | `persistence` | Purge C1 F1 exact reader ownership preserves another version path containing the target UUID |
| `internal/application/query/purge_correction_test.go:53` | `It` | `persistence` | *(none)* | `persistence` | Purge C1 F2 abandon before purge collects unique payload with and without supplied metadata |
| `internal/application/query/purge_correction_test.go:79` | `It` | `persistence` | *(none)* | `persistence` | Purge C1 F6 nonterminal checkpoint reopens and fences the stale continuation |
| `internal/application/query/purge_test.go:47` | `It` | `persistence` | *(none)* | `persistence` | Purge T-005-04-01 exact irreversible winner replay and parallel confirmation |
| `internal/application/query/purge_test.go:124` | `It` | `persistence` | *(none)* | `persistence` | Purge PR1-F1 live IO recovery pin release and terminal immutability X10 X14 |
| `internal/application/query/purge_test.go:205` | `It` | `persistence` | *(none)* | `persistence` | Purge history ownership title minimization fresh reader rows and permanent version IDs |
| `internal/application/query/purge_test.go:245` | `It` | `persistence` | *(none)* | `persistence` | Purge freshness includes late reader rows rather than the preserving lifecycle exclusion |
| `internal/application/query/purge_test.go:262` | `It` | `persistence` | *(none)* | `persistence` | Purge all interleaved note history revision pins cross the bounded deletion batch |
| `internal/application/query/purge_test.go:293` | `It` | `persistence` | *(none)* | `persistence` | Purge minimizes uncertain note receipts without forgetting fingerprint or dispatching equivalence |
| `internal/application/query/purge_test.go:328` | `It` | `persistence` | *(none)* | `persistence` | Purge queue selects due waits without starving later paused cleanup |
| `internal/application/query/purge_test.go:364` | `It` | `persistence` | *(none)* | `persistence` | Purge minimizes past keyed preview paths while preserving receipt plan status and fingerprint |
| `internal/application/query/references_test.go:12` | `It` | *(none)* | `unit` | `unit` | reference projections :: RF08 exposes pending/failed honestly and requires the current manifest/revision |
| `internal/application/query/references_test.go:32` | `It` | *(none)* | `unit` | `unit` | reference projections :: RF05 exact Reader URLs encode artifact navigation once and keep fallback region-free |
| `internal/application/query/review_test.go:16` | `It` | `unit` | *(none)* | `unit` | Review explicit transition table |
| `internal/application/query/review_test.go:46` | `It` | `persistence` | *(none)* | `persistence` | Review T-005-01-01..03 and X11 atomic personal history |
| `internal/application/query/review_test.go:99` | `It` | `persistence` | *(none)* | `persistence` | Review X11 concurrent duplicate is one transition and competing edit stays stale |
| `internal/application/query/review_test.go:117` | `It` | `persistence` | *(none)* | `persistence` | Review rolls back state history audit and receipt at each failed storage boundary |
| `internal/application/query/review_test.go:154` | `It` | `persistence` | *(none)* | `persistence` | Review owner scope summaries event redaction and lifecycle replay visibility |
| `internal/application/query/search_body_test.go:11` | `It` | `unit` | *(none)* | `unit` | K2 classifies long literal words and authored components without treating chunk boundaries as word boundaries |
| `internal/application/query/search_capability_test.go:9` | `It` | *(none)* | `persistence` | `persistence` | SC08 search foundation capability :: enables search with backend, CLI, three transports and Library UI delivery (reversal: Capabilities search flag) |
| `internal/application/query/search_coverage_test.go:12` | `It` | `unit` | *(none)* | `unit` | SC14 coverage derives safe distinct sorted reasons without serializing raw diagnostics |
| `internal/application/query/search_coverage_test.go:46` | `It` | `unit` | *(none)* | `unit` | SC08 lexical matching handles large repeated substrings without prefix copies |
| `internal/application/query/search_coverage_test.go:54` | `It` | `unit` | *(none)* | `unit` | SC01 metadata field origins retain long labels without counting title fragments as topics |
| `internal/application/query/search_coverage_test.go:78` | `It` | `unit` | *(none)* | `unit` | SC08 authored snippets map expanded normalization offsets without rewriting display text |
| `internal/application/query/search_order_test.go:25` | `It` | *(none)* | `unit` | `unit` | A1 search ordering :: A1 alternates tied pages before existing tuple keys (reversal A1-ordinal-key) |
| `internal/application/query/search_order_test.go:30` | `It` | *(none)* | `unit` | `unit` | A1 search ordering :: A1 strength precedes ordinal and counters reset for every tier-score block (reversals A1-strength-first and A1-block-reset) |
| `internal/application/query/search_order_test.go:47` | `It` | *(none)* | `unit` | `unit` | A1 search ordering :: A1 exact version separates identical page paths (reversal A1-version-group) |
| `internal/application/query/search_order_test.go:57` | `It` | *(none)* | `unit` | `unit` | A1 search ordering :: A1 rejects pre-A1 binding and missing-zero-negative ordinal (reversals A1-order-revision and A1-cursor-ordinal) |
| `internal/application/query/search_validation_test.go:24` | `It` | `unit` | *(none)* | `unit` | SC02 SC08 rejects excessive normalized expansion before executing SQL |
| `internal/application/query/source_copy_test.go:33` | `It` | `persistence` | *(none)* | `persistence` | SCAP15 production coherent backup/protected restore and opt-in export preserve selected source bytes while reference-only stays uncopied |
| `internal/application/query/source_purge_test.go:74` | `It` | `persistence` | *(none)* | `persistence` | SCAP20 version snapshot purge preserves active reads/project snapshots and project-target job uncertainty before actual eligible GC |
| `internal/application/query/source_purge_test.go:211` | `It` | `persistence` | *(none)* | `persistence` | SCAP21 version purge waits for an in-flight capture to refuse stale publication and release its own temporary bytes |
| `internal/application/query/source_purge_test.go:270` | `It` | `persistence` | *(none)* | `persistence` | SCAP40 purge impact counts actual version snapshot owners rather than reference-only digest history |

#### `./internal/application/questions` (1 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/application/questions/suite_test.go:68` | `It` | `unit` | *(none)* | `unit` | keeps saved question admission refusal under FORBIDDEN |

#### `./internal/application/recovery` (3 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/application/recovery/phases_test.go:41` | `It` | `unit` | *(none)* | `unit` | CR1 G7 owned-slot polling fences generation and cancellation without WorkJobs selection and retains terminal drain ownership |
| `internal/application/recovery/phases_test.go:94` | `It` | `unit` | *(none)* | `unit` | CR2 G7 drained completion retains ownership until durable failure acknowledgement |
| `internal/application/recovery/selection_test.go:10` | `It` | `unit` | *(none)* | `unit` | Copies closed action selector option and record equivalence classes |

#### `./internal/application/references` (3 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/application/references/manifest_test.go:15` | `It` | `unit` | *(none)* | `unit` | RF06 resumes manifest declaration slices at exact byte offsets without consuming generated metadata |
| `internal/application/references/manifest_test.go:60` | `It` | `unit` | *(none)* | `unit` | RF06-PRESCAN streams large question and pages with bounded allocation and member checkpoints (RV-TOKENS/RV-DEADLINE) |
| `internal/application/references/revision_test.go:13` | `It` | `unit` | *(none)* | `unit` | RF07-REV pins the search/anchor/parser mapping to referenceRevision (RV-COUPLING) |

#### `./internal/application/render` (19 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/application/render/cockpit_test.go:19` | `It` | `unit` | *(none)* | `unit` | fences earlier and later principal opens for a full 35-minute window |
| `internal/application/render/cockpit_test.go:45` | `It` | `unit` | *(none)* | `unit` | replaces stale or same-owner cookie slots and fences a live different owner |
| `internal/application/render/cockpit_test.go:174` | `It` | `unit` | *(none)* | `unit` | redeems an authorized handoff with cookies left by a previous daemon |
| `internal/application/render/cockpit_test.go:189` | `It` | `unit` | *(none)* | `unit` | replaces a stale external slot for a removed shell before its old lease expires |
| `internal/application/render/cockpit_test.go:209` | `It` | `unit` | *(none)* | `unit` | fences only changed shell registrations and never revives a re-registered delivery |
| `internal/application/render/cockpit_test.go:232` | `It` | `unit` | *(none)* | `unit` | checks the current socket shell before ownership and preserves remote route refusal on Renew |
| `internal/application/render/cockpit_test.go:264` | `It` | `unit` | *(none)* | `unit` | omits a mismatched sticky upstream from Describe and refuses it before remote reservation |
| `internal/application/render/derivative_test.go:38` | `It` | `unit` | *(none)* | `unit` | serves a tail range from an already verified large HTML handle without copying the whole page |
| `internal/application/render/derivative_test.go:53` | `It` | `unit` | *(none)* | `unit` | preserves authored head attributes and exact ranges across the loader splice |
| `internal/application/render/derivative_test.go:86` | `It` | `unit` | *(none)* | `unit` | TestLoaderPageIdentityRoundTripsThroughRealHTMLParser |
| `internal/application/render/derivative_test.go:127` | `It` | `unit` | *(none)* | `unit` | TestUTF16TruncatedPrefixAndOddTailNeverPanic |
| `internal/application/render/derivative_test.go:165` | `It` | `unit` | *(none)* | `unit` | TestEncodingProvenanceMatrix |
| `internal/application/render/derivative_test.go:215` | `It` | `unit` | *(none)* | `unit` | TestUTF16BothEndiannessesDoctypeLoaderAndRanges |
| `internal/application/render/derivative_test.go:271` | `It` | `unit` | *(none)* | `unit` | TestISO2022IntegrationMatrix |
| `internal/application/render/derivative_test.go:318` | `It` | `unit` | *(none)* | `unit` | preserves distinct C1, Unicode and literal URI identities through the actual HTML parser |
| `internal/application/render/derivative_test.go:368` | `It` | `unit` | *(none)* | `unit` | propagates descriptor read and fallback-seek failures instead of disguising them as malformed content |
| `internal/application/render/derivative_test.go:385` | `It` | `unit` | *(none)* | `unit` | TestCharsetAttributePresenceBeatsPragmaInBothOrders |
| `internal/application/render/lazy_test.go:10` | `It` | `unit` | *(none)* | `unit` | closes an unused renderer without initializing account state or invoking its factory |
| `internal/application/render/lazy_test.go:20` | `It` | `unit` | *(none)* | `unit` | reports missing or failed renderer construction without initiating account state |

#### `./internal/application/retention` (4 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/application/retention/retention_test.go:12` | `It` | *(none)* | `unit` | `unit` | T00905 Retention Policy, Clock & Status Units :: T00905-U1 duration parsing keeps indefinite distinct and rejects zero or malformed values |
| `internal/application/retention/retention_test.go:27` | `It` | *(none)* | `unit` | `unit` | T00905 Retention Policy, Clock & Status Units :: T00905-U2 FakeClock separates synchronized advance from isolated wall-clock forward and backward jumps |
| `internal/application/retention/retention_test.go:50` | `It` | *(none)* | `unit` | `unit` | T00905 Retention Policy, Clock & Status Units :: T00905-U3 audit cursor roundtrip rejects malformed inputs and ResetClockBaseline updates monotonic anchor |
| `internal/application/retention/retention_test.go:70` | `It` | *(none)* | `unit` | `unit` | T00905 Retention Policy, Clock & Status Units :: T00905-U4 buildStatusSummary keeps clock-paused active slot visible even after auto_purge_enabled is disabled |

#### `./internal/application/scan` (34 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/application/scan/candidates_test.go:16` | `It` | `unit` | *(none)* | `unit` | verifies directional code dependencies with module/repository binding and rejects keyword, comment, string, and cross-module coincidences (T-008-02-01) |
| `internal/application/scan/candidates_test.go:220` | `It` | `unit` | *(none)* | `unit` | strictly validates maintenance output envelopes and rejects unknown fields, missing arrays, trailing tokens, and invalid enums |
| `internal/application/scan/candidates_test.go:291` | `It` | `unit` | *(none)* | `unit` | normalizes maintenance SemanticRequestSHA across runtime scan/item/target_set IDs and keeps region-scoped dependency verification isolated across same-version sibling regions (B02, B04) |
| `internal/application/scan/candidates_test.go:389` | `It` | `unit` | *(none)* | `unit` | evaluates QR1..QR3 content-gap direction, distinct same-pair mechanism signatures vs true-equivalent deduplication, and stem/paraphrase topic normalization |
| `internal/application/scan/candidates_test.go:651` | `It` | `unit` | *(none)* | `unit` | enforces <=8192B full-fit-first adaptive nomination cards without average quota, UTF-8 head/tail truncation with tiny-budget and unspliced iterative bounds, <=144KiB batch prompt budget, two-pass >64 batch planning, and strict closed-schema nomination decoding (TASK-008-02) |
| `internal/application/scan/cockpit_error_audit_test.go:69` | `It` | *(none)* | `unit` | `unit` | Cockpit committed finding decision errors :: stale or rejected transition |
| `internal/application/scan/cockpit_error_audit_test.go:70` | `It` | *(none)* | `unit` | `unit` | Cockpit committed finding decision errors :: related operation conflict |
| `internal/application/scan/cockpit_error_audit_test.go:71` | `It` | *(none)* | `unit` | `unit` | Cockpit committed finding decision errors :: version changed |
| `internal/application/scan/cockpit_error_audit_test.go:72` | `It` | *(none)* | `unit` | `unit` | Cockpit committed finding decision errors :: missing individual precondition |
| `internal/application/scan/cockpit_error_audit_test.go:75` | `It` | `unit` | *(none)* | `unit` | keeps the finding prepare refusal code and status |
| `internal/application/scan/freshness_test.go:10` | `It` | `unit` | *(none)* | `unit` | T-008-03 records discrepancies in partial scopes without aligning zero or blocked coverage |
| `internal/application/scan/freshness_test.go:18` | `It` | `unit` | *(none)* | `unit` | T-008-03 decodes only the complete closed freshness envelope |
| `internal/application/scan/maintenance_report_test.go:207` | `It` | `unit` | *(none)* | `unit` | T06REPORT preserves every source-less excluded hidden and unattempted ordinal beyond one batch |
| `internal/application/scan/maintenance_report_test.go:268` | `It` | `unit` | *(none)* | `unit` | T06REPORT rejects cross-resource filter permission runtime and library cursor reuse |
| `internal/application/scan/maintenance_report_test.go:290` | `It` | `unit` | *(none)* | `unit` | T06REPORT counts distinct linked retries actual attempts and exact Reviewed impact provenance without transfer |
| `internal/application/scan/maintenance_report_test.go:346` | `It` | `unit` | *(none)* | `unit` | T06REPORT keeps legacy unknown and freezes all measured terminal totals across later owner state |
| `internal/application/scan/maintenance_report_test.go:376` | `It` | `unit` | *(none)* | `unit` | T06REPORT coverage matches full target kind page region tuples and never borrows another target |
| `internal/application/scan/maintenance_report_test.go:392` | `It` | `unit` | *(none)* | `unit` | T06REPORT denies absent credentials before disclosing job existence |
| `internal/application/scan/maintenance_report_test.go:399` | `It` | `unit` | *(none)* | `unit` | T06REPORT snapshot counts actual overlay identities once while retaining every finding row |
| `internal/application/scan/maintenance_report_test.go:412` | `It` | `unit` | *(none)* | `unit` | T06REPORT automatic admission refusal keeps an otherwise current owner update in Reviewed impact without changing the blocked finding |
| `internal/application/scan/maintenance_report_test.go:468` | `It` | `unit` | *(none)* | `unit` | T00903 EP02 keeps cap-1 queued-to-sent-to-settled non-exhausted while in flight and marks exhausted only after settlement |
| `internal/application/scan/maintenance_report_test.go:511` | `It` | `unit` | *(none)* | `unit` | T06REPORT current actionable impact refuses moved bases cancelled scans changed permission or rejected owner basis |
| `internal/application/scan/maintenance_report_test.go:564` | `It` | `unit` | *(none)* | `unit` | T00903 DOWN02 a child project's occupancy selection cannot narrow its parent's current numeric policy |
| `internal/application/scan/maintenance_report_test.go:582` | `It` | `unit` | *(none)* | `unit` | T00903 DOWN03 two admitted automatic reservations at cap two leave one legal send after the cap becomes one |
| `internal/application/scan/maintenance_snapshot_batch_test.go:13` | `It` | `unit` | *(none)* | `unit` | T06REPORT batches measured progress without reopening an empty 321-member roster and preserves exact Reviewed terminal/current provenance |
| `internal/application/scan/policy_test.go:12` | `It` | `unit` | *(none)* | `unit` | normalizes CLI hyphenated and canonical scan depths and rejects unsupported values |
| `internal/application/scan/policy_test.go:25` | `It` | `unit` | *(none)* | `unit` | enforces the auto-apply strictness lattice and resolves multi-project policy snapshots |
| `internal/application/scan/policy_test.go:94` | `It` | `unit` | *(none)* | `unit` | resolves effective library and per-project schedule overrides and post-reset inheritance |
| `internal/application/scan/policy_test.go:164` | `It` | `unit` | *(none)* | `unit` | resolves four-tier source-selection precedence (EE-P01) deterministically |
| `internal/application/scan/policy_test.go:228` | `It` | `unit` | *(none)* | `unit` | computes canonical scope_hash and evidence_fingerprint across equivalent and distinct source bindings |
| `internal/application/scan/scheduler_test.go:370` | `It` | `unit` | *(none)* | `unit` | T00902-U1 evaluates 5-field cron in IANA timezones with 1h/30m DST transitions, 3000-day horizon, and exact >4096 missed counts |
| `internal/application/scan/scheduler_test.go:521` | `It` | `unit` | *(none)* | `unit` | T00902-U2 preserves interval basis across unrelated config_revision changes, enforces library scope ceiling and Phase 2-to-Phase 3 scope shrink, and respects the representable RFC3339 timestamp boundary |
| `internal/application/scan/scheduler_test.go:1009` | `It` | `unit` | *(none)* | `unit` | T00902-U3 confines scheduledOwnerAuthority and classifies unchecked windows across service_stopped, unobserved_poll_gap (elapsedSteps=1 and >=2), scheduler_delayed, and on-time ticks |
| `internal/application/scan/scheduler_test.go:1108` | `It` | `unit` | *(none)* | `unit` | T00902-U4 enforces single-flight PollSchedules concurrency <= 1 and settles cleanly on StopSchedules when Phase 2 is blocked on a barrier |

#### `./internal/application/search` (13 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/application/search/cancellation_test.go:30` | `It` | `unit` | *(none)* | `unit` | G6 observes cancellation inside one unlimited HTML token, before Next returns (reversal: cancellableInput context check) |
| `internal/application/search/chunks_test.go:13` | `It` | *(none)* | `unit` | `unit` | SC02 normalized chunk diagnostic :: retains both expanding maximal phrases at the exact overlap boundary (reversal: ChunkOverlap=4094 or final emit) |
| `internal/application/search/chunks_test.go:26` | `It` | *(none)* | `unit` | `unit` | SC02 normalized chunk diagnostic :: normalizes across reader buffers, omits no tail and propagates sink/cancellation failures (reversal: Chunks reader/error/final window) |
| `internal/application/search/extract_test.go:44` | `It` | *(none)* | `unit` | `unit` | SC09 static extraction :: keeps exact aliases, page-local Unicode anchors, ambiguity and EOF status (reversal: Extract per-element dedup/AnchorState complete guard) |
| `internal/application/search/extract_test.go:81` | `It` | *(none)* | `unit` | `unit` | SC09 static extraction :: SC09 E1 ends template suppression at its matching tag despite implied inner endings (reversal: matching template suppression) |
| `internal/application/search/extract_test.go:100` | `It` | *(none)* | `unit` | `unit` | SC09 static extraction :: SC09 E2/E5 bounds fragments and digests at implied siblings and EOF after body/html ends (reversal: implied starts/body-html stack preservation) |
| `internal/application/search/extract_test.go:153` | `It` | *(none)* | `unit` | `unit` | SC09 static extraction :: SC09 E3 tokenizes noscript fallback markup, inline phrase and nested anchor (reversal: NextIsNotRawText) |
| `internal/application/search/extract_test.go:164` | `It` | *(none)* | `unit` | `unit` | SC09 static extraction :: includes tail and nested descendants and never completes on read/spool/sink errors (reversal: Extract EOF/error guards) |
| `internal/application/search/extract_test.go:189` | `It` | *(none)* | `unit` | `unit` | SC09 static extraction :: handles an omitted head end and preserves adjacent inline text (reversal: Extract implicit head closure/block separators) |
| `internal/application/search/extract_test.go:203` | `It` | *(none)* | `unit` | `unit` | SC09 static extraction :: retains unsupported inventory paths and logical metadata without source roots (reversal: InventoryUnit/MetadataText allowlist) |
| `internal/application/search/grammar_test.go:11` | `It` | *(none)* | `unit` | `unit` | SC08 literal grammar :: preserves literal punctuation and doubled quotes (reversal: ParseQuery quote/state branches) |
| `internal/application/search/grammar_test.go:21` | `It` | *(none)* | `unit` | `unit` | SC08 literal grammar :: rejects syntax, controls and both length domains without truncation (reversal: ParseQuery normalized/raw/control guards) |
| `internal/application/search/normalize_test.go:9` | `It` | *(none)* | `unit` | `unit` | SC01 identifier aliases :: asserts exact component output before folding (reversal: GenerateIdentifierAliases boundary/emission) |

#### `./internal/application/service` (7 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/application/service/lifecycle_test.go:65` | `It` | `integration` | *(none)* | `integration` | TestStorageReadinessAndShutdownOwnership |
| `internal/application/service/lifecycle_test.go:135` | `It` | `integration` | *(none)* | `integration` | TestStorageFailureDoesNotAdvertiseOrRetainLock |
| `internal/application/service/lifecycle_test.go:153` | `It` | `integration` | *(none)* | `integration` | validates process ownership under the writer lock before any startup writes |
| `internal/application/service/lifecycle_test.go:180` | `It` | `integration` | *(none)* | `integration` | drains dependent listeners before storage even when startup fails after preparation |
| `internal/application/service/lifecycle_test.go:193` | `It` | `integration` | *(none)* | `integration` | TestProfilePrivateRecordsAndIdentityBinding |
| `internal/application/service/lifecycle_test.go:236` | `It` | `integration` | *(none)* | `integration` | TestRunnerPortBoundaries |
| `internal/application/service/lifecycle_test.go:259` | `It` | `integration` | *(none)* | `integration` | Copies restore profile switch and rollback retain file rename directory-sync ordering and propagate sync failures |

#### `./internal/application/source` (173 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/application/source/bytes_test.go:23` | `It` | *(none)* | `unit` | `unit` | exact bounded bytes rule :: hashes the whole file when no line numbers are supplied |
| `internal/application/source/bytes_test.go:31` | `It` | *(none)* | `unit` | `unit` | exact bounded bytes rule :: selects inclusive bounds including each terminator |
| `internal/application/source/bytes_test.go:38` | `It` | *(none)* | `unit` | `unit` | exact bounded bytes rule :: includes the terminator of a single selected line |
| `internal/application/source/bytes_test.go:43` | `It` | *(none)* | `unit` | `unit` | exact bounded bytes rule :: preserves a missing final terminator as absent |
| `internal/application/source/bytes_test.go:50` | `It` | *(none)* | `unit` | `unit` | exact bounded bytes rule :: treats CR as content, never a terminator |
| `internal/application/source/bytes_test.go:57` | `It` | *(none)* | `unit` | `unit` | exact bounded bytes rule :: selects an empty line as exactly its terminator |
| `internal/application/source/bytes_test.go:63` | `It` | *(none)* | `unit` | `unit` | exact bounded bytes rule :: rejects out-of-range bounds as a typed target fact |
| `internal/application/source/bytes_test.go:71` | `It` | *(none)* | `unit` | `unit` | exact bounded bytes rule :: distinguishes a range ending at EOF with and without a terminator |
| `internal/application/source/bytes_test.go:78` | `It` | *(none)* | `unit` | `unit` | exact bounded bytes rule :: compares digest and excerpt expectations exactly |
| `internal/application/source/bytes_test.go:89` | `It` | *(none)* | `unit` | `unit` | exact bounded bytes rule :: never matches an empty expectation against non-empty bounded bytes |
| `internal/application/source/bytes_test.go:97` | `It` | *(none)* | `unit` | `unit` | exact bounded bytes rule :: hashes a large stream with constant line bookkeeping |
| `internal/application/source/capture_context_rework_test.go:66` | `It` | `persistence` | *(none)* | `persistence` | T4R2SOURCE01 Trash before retained generation cannot launder a version snapshot into a new project-only input |
| `internal/application/source/capture_context_rework_test.go:87` | `It` | `persistence` | *(none)* | `persistence` | T4R2SOURCE12 current principal scope cannot widen an accepted credential missing the original snapshot version |
| `internal/application/source/capture_context_rework_test.go:143` | `It` | `persistence` | *(none)* | `persistence` | T4R2SOURCE10 selected retained-source export checks inherited visibility at snapshot and publication without changing ordinary payload export |
| `internal/application/source/capture_context_rework_test.go:224` | `It` | `persistence` | *(none)* | `persistence` | T4R2SOURCE11 Trash after actual controlled delivery retains its observation but fences result application |
| `internal/application/source/capture_context_rework_test.go:261` | `It` | `persistence` | *(none)* | `persistence` | T4R2SOURCE02 Trash and restore before capture admission cannot resurrect accepted source preparation |
| `internal/application/source/capture_context_rework_test.go:319` | `It` | `persistence` | *(none)* | `persistence` | T4R2SOURCE03 Trash during retained-byte copy fences the next read and prevents admission and Execute |
| `internal/application/source/capture_context_rework_test.go:341` | `It` | `persistence` | *(none)* | `persistence` | T4R2SOURCE04 copied ancestry remains version-owned through subsequent reads and queued dispatch |
| `internal/application/source/capture_context_rework_test.go:371` | `It` | `persistence` | *(none)* | `persistence` | T4R2SOURCE05 accepted scoped snapshot uses captured and current version scope without requiring the original bearer lifetime |
| `internal/application/source/capture_context_rework_test.go:414` | `It` | `persistence` | *(none)* | `persistence` | T4R2SOURCE06 copied owner metadata stays scrubbed and inspectable after source revocation while bytes and provider use are denied |
| `internal/application/source/capture_context_rework_test.go:455` | `It` | `persistence` | *(none)* | `persistence` | T4R2SOURCE07 active public pinned copy blocks dependent purge before its first Put and independent snapshots remain owned |
| `internal/application/source/capture_context_rework_test.go:495` | `It` | `persistence` | *(none)* | `persistence` | T4R2SOURCE08 ignored current and pinned Git read IDs create no inherited cancellation or purge dependency |
| `internal/application/source/capture_context_rework_test.go:541` | `It` | `persistence` | *(none)* | `persistence` | T4R2SOURCE09 a real multi-context copy preserves every version owner in provider audit without changing immediate-context meaning |
| `internal/application/source/capture_crash_test.go:146` | `It` | `persistence` | *(none)* | `persistence` | SCAP10 actual process kill/reap and exclusive reopen settle interrupted capture ownership and reclaim only dead capture reader pins |
| `internal/application/source/capture_extended_test.go:42` | `It` | `persistence` | *(none)* | `persistence` | SCAP05 actual Git current resolves once to full immutable revision while pinned and metadata diff remain exact after branch motion/offline |
| `internal/application/source/capture_extended_test.go:98` | `It` | `persistence` | *(none)* | `persistence` | SCAP06 reference-only rereads exact approved bytes without incidental retention and revocation fences the actual consumer |
| `internal/application/source/capture_extended_test.go:132` | `It` | `persistence` | *(none)* | `persistence` | SCAP08 scoped capture views/reads/diffs and saved receipts hide foreign project/version and revoked source existence |
| `internal/application/source/capture_extended_test.go:168` | `It` | `persistence` | *(none)* | `persistence` | SCAP09 coherent source-specific backup omits only reference-only temporary bytes while independent snapshot ownership and exact history survive |
| `internal/application/source/capture_extended_test.go:218` | `It` | `persistence` | *(none)* | `persistence` | SCAP14 branch movement between actual selected Git reads cannot retarget one capture and historical intent never forces current |
| `internal/application/source/capture_extended_test.go:307` | `It` | `persistence` | *(none)* | `persistence` | SCAP17 policy revocation during detached first read prevents later managed reads and preserves the original unconsumed denominator |
| `internal/application/source/capture_extended_test.go:342` | `It` | `persistence` | *(none)* | `persistence` | SCAP18 a later matched posthoc check never reconstructs unobserved attempt inputs or authorizes legacy hash-only managed submission |
| `internal/application/source/capture_extended_test.go:425` | `It` | `persistence` | *(none)* | `persistence` | SCAP22 captured read and exact-byte diff inventories paginate without rereading offline sources or losing selected units |
| `internal/application/source/capture_extended_test.go:481` | `It` | `persistence` | *(none)* | `persistence` | SCAP23 a pinned retained read cannot cross projects under a reused source ID/path and a broader provider disclosure choice |
| `internal/application/source/capture_lifetime_test.go:27` | `It` | `persistence` | *(none)* | `persistence` | SCAP42 real Runner protected stop and committed controlled restart settle cooperative accepted capture before writer release |
| `internal/application/source/capture_rework_test.go:55` | `It` | `persistence` | *(none)* | `persistence` | SCAP32 omitted modes consume remembered defaults while explicit and historical pinned preserve different exact bytes |
| `internal/application/source/capture_rework_test.go:98` | `It` | `persistence` | *(none)* | `persistence` | SCAP33 explicit capture bounds settle terminally without converting a lost caller into cancellation |
| `internal/application/source/capture_rework_test.go:131` | `It` | `persistence` | *(none)* | `persistence` | SCAP34 actual mid-read session revocation settles401 before another selected read and records no supplied observation |
| `internal/application/source/capture_rework_test.go:170` | `It` | `persistence` | *(none)* | `persistence` | SCAP35 typed selected-source failures preserve each original reason without claiming complete capture |
| `internal/application/source/capture_rework_test.go:200` | `It` | `persistence` | *(none)* | `persistence` | SCAP36 current source policy independently fences managed dispatch including normal revocation and version trash |
| `internal/application/source/capture_rework_test.go:290` | `It` | `persistence` | *(none)* | `persistence` | SCAP37 managed input admission rejects wrong bindings atomically and requires actual capture or snapshot ownership |
| `internal/application/source/capture_rework_test.go:416` | `It` | `persistence` | *(none)* | `persistence` | SCAP38 real managed factory fences capture Git and working-copy stores and exact Git reference rereads never change source |
| `internal/application/source/capture_rework_test.go:525` | `It` | `persistence` | *(none)* | `persistence` | SCAP39 actual malformed outside special and unreadable files retain typed reasons and never deliver their bytes |
| `internal/application/source/capture_test.go:50` | `It` | `persistence` | *(none)* | `persistence` | SCAP02 selected snapshots preserve exact streamed bytes offline without producing any input observation |
| `internal/application/source/capture_test.go:88` | `It` | `persistence` | *(none)* | `persistence` | SCAP03 detached policy change fails atomic publication and preserves the full selected denominator |
| `internal/application/source/capture_test.go:209` | `It` | `persistence` | *(none)* | `persistence` | SCAP04 actual capture-to-job transfer blocks GC without a gap and exact attempt observations remain distinct |
| `internal/application/source/capture_test.go:296` | `It` | `persistence` | *(none)* | `persistence` | SCAP07 incomplete selection preserves every path and reason and inspection/replay performs no new source reads |
| `internal/application/source/capture_test.go:336` | `It` | `persistence` | *(none)* | `persistence` | SCAP27 an accepted unconfigured capture has no aggregate deadline and survives lost caller context |
| `internal/application/source/capture_test.go:362` | `It` | `persistence` | *(none)* | `persistence` | SCAP28 an incomplete capture view never labels unowned bytes as a retained snapshot |
| `internal/application/source/capture_test.go:379` | `It` | `persistence` | *(none)* | `persistence` | SCAP29 metadata diffs use the same reference-only availability projection without source rereads |
| `internal/application/source/capture_test.go:402` | `It` | `persistence` | *(none)* | `persistence` | SCAP30 a settled post-reservation capture fault is nonretryable and replays the same terminal response |
| `internal/application/source/capture_test.go:425` | `It` | `persistence` | *(none)* | `persistence` | SCAP31 capture and replay do not emit an unsupported source observation event |
| `internal/application/source/cockpit_error_audit_test.go:77` | `It` | *(none)* | `unit` | `unit` | Cockpit source verification terminal authority receipts :: missing authentication |
| `internal/application/source/cockpit_error_audit_test.go:78` | `It` | *(none)* | `unit` | `unit` | Cockpit source verification terminal authority receipts :: expired session |
| `internal/application/source/cockpit_error_audit_test.go:79` | `It` | *(none)* | `unit` | `unit` | Cockpit source verification terminal authority receipts :: revoked session |
| `internal/application/source/cockpit_error_audit_test.go:81` | `It` | *(none)* | `unit` | `unit` | Cockpit source verification terminal authority receipts :: target no longer visible |
| `internal/application/source/cockpit_error_audit_test.go:82` | `It` | *(none)* | `unit` | `unit` | Cockpit source verification terminal authority receipts :: scope lost |
| `internal/application/source/cockpit_error_audit_test.go:90` | `It` | *(none)* | `unit` | `unit` | Cockpit settled source error writers :: saved verification invalid referenced text |
| `internal/application/source/cockpit_error_audit_test.go:91` | `It` | *(none)* | `unit` | `unit` | Cockpit settled source error writers :: saved verification recoverable service error |
| `internal/application/source/cockpit_error_audit_test.go:92` | `It` | *(none)* | `unit` | `unit` | Cockpit settled source error writers :: saved verification read failure |
| `internal/application/source/cockpit_error_audit_test.go:93` | `It` | *(none)* | `unit` | `unit` | Cockpit settled source error writers :: saved observation missing page |
| `internal/application/source/cockpit_error_audit_test.go:129` | `It` | `unit` | *(none)* | `unit` | maps capture ENOSPC to a terminal RESOURCE_EXHAUSTED receipt |
| `internal/application/source/cockpit_error_audit_test.go:143` | `It` | `unit` | *(none)* | `unit` | maps settled observation I/O to a non-retryable FILE_ACCESS_ERROR |
| `internal/application/source/cockpit_error_audit_test.go:149` | `It` | `unit` | *(none)* | `unit` | preserves the saved source policy fence |
| `internal/application/source/generation_admission_test.go:94` | `It` | `persistence` | *(none)* | `persistence` | GGEN10 authenticated generation admission atomically hands exact captured source to the existing dispatcher and replays one job |
| `internal/application/source/generation_admission_test.go:202` | `It` | `persistence` | *(none)* | `persistence` | GGEN11 accepted project-scoped workflow survives bearer expiry but binding or captured source-action revocation prevents dispatcher admission |
| `internal/application/source/generation_admission_test.go:243` | `It` | `persistence` | *(none)* | `persistence` | GGEN12 incomplete selected source retains the full failed capture and one paused non-dispatchable generation job |
| `internal/application/source/generation_admission_test.go:282` | `It` | `persistence` | *(none)* | `persistence` | GGEN13 source-free admission stays unverified and runtime skill paths and operation IDs cannot change semantic provider identity |
| `internal/application/source/generation_body_test.go:45` | `It` | `persistence` | *(none)* | `persistence` | GGEN14 large generation prompt is a retained exact object and inline/body_ref normalize to one original receipt without raw author body in control state |
| `internal/application/source/generation_body_test.go:95` | `It` | `persistence` | *(none)* | `persistence` | GGEN15 fresh body_ref requires matching target, sealed UTF-8 bytes and exact descriptor and rejects changed-body replay |
| `internal/application/source/generation_context_test.go:53` | `It` | `persistence` | *(none)* | `persistence` | GGEN16 selected immutable explanation context is actually delivered and acknowledged separately from source inputs through production adapter and SQLite |
| `internal/application/source/generation_context_test.go:164` | `It` | `persistence` | *(none)* | `persistence` | GGEN17 prior-context authority uses captured and current exact version scope independently of source.read and accepted bearer expiry |
| `internal/application/source/generation_context_test.go:205` | `It` | `persistence` | *(none)* | `persistence` | GGEN20 cancelled queued or failed-capture admission releases temporary request pins without creating source input facts |
| `internal/application/source/generation_pipeline_test.go:149` | `It` | `persistence` | *(none)* | `persistence` | C04COMPOSE1 real admitted production adapter and SQLite preserve saved whole tree across selective audit failure storage reopen and no-Execute publication |
| `internal/application/source/generation_pipeline_test.go:225` | `It` | `persistence` | *(none)* | `persistence` | C04COMPOSE2 actual accepted and completed generation audit snapshots merge monotonically in real SQLite restore with conflicting native final facts retained |
| `internal/application/source/generation_pipeline_test.go:295` | `It` | `persistence` | *(none)* | `persistence` | T4R3PREP01 typed prepared generation retry refuses before assignment while exact saved continuation and a new linked request remain usable |
| `internal/application/source/generation_pipeline_test.go:425` | `It` | `persistence` | *(none)* | `persistence` | T4R3PREP02 a typed generation without prepared candidate can explicitly retry and apply its fresh result |
| `internal/application/source/observation_attribution_test.go:121` | `It` | *(none)* | `persistence` | `persistence` | observation identifiers and selection :: issues canonical identifiers and binds captured units to the target |
| `internal/application/source/observation_attribution_test.go:145` | `It` | *(none)* | `persistence` | `persistence` | observation identifiers and selection :: selects the run of a version that also declares an uncited mapped source |
| `internal/application/source/observation_attribution_test.go:159` | `It` | *(none)* | `persistence` | `persistence` | observation identifiers and selection :: never selects a one-identity verification capture for a two-identity version |
| `internal/application/source/observation_attribution_test.go:172` | `It` | *(none)* | `persistence` | `persistence` | observation identifiers and selection :: breaks a created_at tie by run identity |
| `internal/application/source/observation_attribution_test.go:186` | `It` | *(none)* | `persistence` | `persistence` | observation identifiers and selection :: reads the declared source intent from a manifest larger than 4 MiB |
| `internal/application/source/observation_attribution_test.go:198` | `It` | *(none)* | `persistence` | `persistence` | observation identifiers and selection :: answers 404 for a capture and an attempt that never committed |
| `internal/application/source/observation_attribution_test.go:218` | `It` | *(none)* | `persistence` | `persistence` | observation identifiers and selection :: applies one status rule to the default and the explicit composition |
| `internal/application/source/observation_attribution_test.go:235` | `It` | *(none)* | `persistence` | `persistence` | observation attribution :: compares every evidence item against its own declared base |
| `internal/application/source/observation_attribution_test.go:261` | `It` | *(none)* | `persistence` | `persistence` | observation attribution :: derives each unit's reason from its own cited evidence |
| `internal/application/source/observation_attribution_test.go:280` | `It` | *(none)* | `persistence` | `persistence` | observation attribution :: keeps the reason precedence and no_cited_evidence per unit |
| `internal/application/source/observation_attribution_test.go:302` | `It` | *(none)* | `persistence` | `persistence` | observation attribution :: overlays the attempt's reasons on a whole-version unit through recorded links |
| `internal/application/source/observation_attribution_test.go:326` | `It` | *(none)* | `persistence` | `persistence` | observation attribution :: records triggers and region_not_declared for an undeclared region scope |
| `internal/application/source/observation_attribution_test.go:349` | `It` | *(none)* | `persistence` | `persistence` | observation attribution :: matches cited paths with Hangul and spaces and records an absent base |
| `internal/application/source/observation_attribution_test.go:379` | `It` | *(none)* | `persistence` | `persistence` | observation records :: records per-source target entries and keeps the last captured revision |
| `internal/application/source/observation_attribution_test.go:398` | `It` | *(none)* | `persistence` | `persistence` | observation records :: scopes version-anchored triggers and isolates partial-source runs |
| `internal/application/source/observation_attribution_test.go:419` | `It` | *(none)* | `persistence` | `persistence` | observation records :: captures the resolution-time HEAD once |
| `internal/application/source/observation_attribution_test.go:446` | `It` | *(none)* | `persistence` | `persistence` | observation source facts and event masking :: never records an unreadable checkout or a mode-only change as a source fact |
| `internal/application/source/observation_attribution_test.go:477` | `It` | *(none)* | `persistence` | `persistence` | observation source facts and event masking :: masks source events once their version leaves visibility |
| `internal/application/source/observation_attribution_test.go:517` | `It` | *(none)* | `persistence` | `persistence` | verification read failures :: settles a verification against an unreadable checkout without a recorded outcome |
| `internal/application/source/observation_protocol_test.go:217` | `It` | *(none)* | `persistence` | `persistence` | observation receipts and planning :: replays an identical completed key after its mappings were removed |
| `internal/application/source/observation_protocol_test.go:258` | `It` | *(none)* | `persistence` | `persistence` | observation receipts and planning :: fails closed on an ambiguous mapping and keeps stored records readable |
| `internal/application/source/observation_protocol_test.go:283` | `It` | *(none)* | `persistence` | `persistence` | observation receipts and planning :: rejects a scope whose page is not part of the version before any receipt |
| `internal/application/source/observation_protocol_test.go:309` | `It` | *(none)* | `persistence` | `persistence` | observation settlements :: settles a stage-2 storage failure as a durable 503 |
| `internal/application/source/observation_protocol_test.go:344` | `It` | *(none)* | `persistence` | `persistence` | observation settlements :: settles 412 when configuration or permissions advance mid-check |
| `internal/application/source/observation_protocol_test.go:379` | `It` | *(none)* | `persistence` | `persistence` | observation settlements :: settles 401 and 404 when authority is lost mid-check |
| `internal/application/source/observation_protocol_test.go:414` | `It` | *(none)* | `persistence` | `persistence` | observation settlements :: settles injected faults at every staged boundary |
| `internal/application/source/observation_protocol_test.go:441` | `It` | *(none)* | `persistence` | `persistence` | observation settlements :: settles a genuine git failure without recording a source fact |
| `internal/application/source/observation_protocol_test.go:472` | `It` | *(none)* | `persistence` | `persistence` | observation storage errors :: propagates a page lookup failure before and after reservation |
| `internal/application/source/observation_protocol_test.go:503` | `It` | *(none)* | `persistence` | `persistence` | observation storage errors :: propagates a configuration failure while planning |
| `internal/application/source/observation_protocol_test.go:519` | `It` | *(none)* | `persistence` | `persistence` | observation storage errors :: returns storage errors from the assessments reads |
| `internal/application/source/observation_recovery_test.go:73` | `It` | *(none)* | `persistence` | `persistence` | observation recovery :: recomposes an accepted receipt with committed rows in the commit's shape |
| `internal/application/source/observation_recovery_test.go:121` | `It` | *(none)* | `persistence` | `persistence` | observation recovery > names the intent for a contradictory observation recovery state :: a completed receipt without rows |
| `internal/application/source/observation_recovery_test.go:122` | `It` | *(none)* | `persistence` | `persistence` | observation recovery > names the intent for a contradictory observation recovery state :: a failed receipt with rows |
| `internal/application/source/observation_recovery_test.go:123` | `It` | *(none)* | `persistence` | `persistence` | observation recovery > names the intent for a contradictory observation recovery state :: a reconciling receipt |
| `internal/application/source/observation_recovery_test.go:124` | `It` | *(none)* | `persistence` | `persistence` | observation recovery > names the intent for a contradictory observation recovery state :: no receipt at all |
| `internal/application/source/observation_test.go:343` | `It` | *(none)* | `persistence` | `persistence` | observation runs :: sets target-scoped reassessment for a direct change and isolates families |
| `internal/application/source/observation_test.go:389` | `It` | *(none)* | `persistence` | `persistence` | observation runs :: discloses an unexamined dependency scope without ever claiming outdated |
| `internal/application/source/observation_test.go:428` | `It` | *(none)* | `persistence` | `persistence` | observation runs :: records an all-unavailable first run without fabricating a target |
| `internal/application/source/observation_test.go:511` | `It` | *(none)* | `persistence` | `persistence` | observation runs > records missing HEAD commits with per-source coverage and receipts :: unborn HEAD |
| `internal/application/source/observation_test.go:512` | `It` | *(none)* | `persistence` | `persistence` | observation runs > records missing HEAD commits with per-source coverage and receipts :: missing HEAD object with the declared base still present |
| `internal/application/source/observation_test.go:515` | `It` | *(none)* | `persistence` | `persistence` | observation runs :: settles an actual HEAD execution failure without recording source facts |
| `internal/application/source/observation_test.go:533` | `It` | *(none)* | `persistence` | `persistence` | observation runs :: settles signalled git as infrastructure failure without recording a run or source state |
| `internal/application/source/observation_test.go:559` | `It` | *(none)* | `persistence` | `persistence` | observation runs :: attributes unit reasons per source on a partial run |
| `internal/application/source/observation_test.go:593` | `It` | *(none)* | `persistence` | `persistence` | observation runs :: composes the latest attempt with the latest valid capture (R1 then R2) |
| `internal/application/source/observation_test.go:637` | `It` | *(none)* | `persistence` | `persistence` | observation runs :: supersedes selection with an unchanged capture while the old target keeps its triggers |
| `internal/application/source/observation_test.go:687` | `It` | *(none)* | `persistence` | `persistence` | observation runs :: keeps overlapping all-unavailable runs attributable per run |
| `internal/application/source/observation_test.go:744` | `It` | *(none)* | `persistence` | `persistence` | observation runs :: keeps captures and triggers stable across restart |
| `internal/application/source/observation_test.go:775` | `It` | *(none)* | `persistence` | `persistence` | observation runs :: replays receipts and answers concurrent identical requests with 202 |
| `internal/application/source/observation_test.go:813` | `It` | *(none)* | `persistence` | `persistence` | observation runs :: rejects scoped principals on the observation POST |
| `internal/application/source/observation_test.go:822` | `It` | *(none)* | `persistence` | `persistence` | observation runs :: captures page and region scopes without fabricating anchors |
| `internal/application/source/observation_test.go:858` | `It` | *(none)* | `persistence` | `persistence` | observation runs :: emits masked outbox events for changes and availability flips |
| `internal/application/source/observation_test.go:1001` | `It` | *(none)* | `persistence` | `persistence` | observation restart sweeps :: settles a crash after reservation with no run row |
| `internal/application/source/observation_test.go:1027` | `It` | *(none)* | `persistence` | `persistence` | observation restart sweeps :: excludes a dangling stage-2 capture from selection after a crash |
| `internal/application/source/observation_test.go:1066` | `It` | *(none)* | `persistence` | `persistence` | observation restart sweeps :: completes a committed observation from its rows after restart |
| `internal/application/source/provider_recovery_test.go:21` | `It` | `persistence` | *(none)* | `persistence` | C03W4COMPOSE actual completed Summary survives failed full RPC and cold restart recovers exact output without another turn |
| `internal/application/source/provider_transport_test.go:78` | `It` | `persistence` | *(none)* | `persistence` | C03COMPOSE actual production driver EOF pauses durable work and exact-ID metadata reconciliation never resends |
| `internal/application/source/provider_transport_test.go:304` | `It` | `persistence` | *(none)* | `persistence` | C03L6 actual pre-audit production cleanup permits only durably handled collected restart diagnostics without invented native audit |
| `internal/application/source/provider_transport_test.go:362` | `It` | `persistence` | *(none)* | `persistence` | C03L6 public production setup and late caller stop persist exact no-send facts through trusted admission and real Foundation |
| `internal/application/source/provider_transport_test.go:430` | `It` | `persistence` | *(none)* | `persistence` | C03L6 real no-observation reconciliation carries local drain through failed required accounting without resending |
| `internal/application/source/purge_correction_test.go:59` | `It` | `persistence` | *(none)* | `persistence` | Purge C1 F3 real referenced verification releases exclusive excerpts and preserves shared and independent pins |
| `internal/application/source/purge_correction_test.go:115` | `It` | `persistence` | *(none)* | `persistence` | Purge C1 F4 real observation reservation and intermediate capture cannot revive a terminal target |
| `internal/application/source/restart_sweep_test.go:94` | `It` | *(none)* | `persistence` | `persistence` | restart sweeps resolve crashed staged checks (S11) :: settles a real crash after reservation: the reservation pin and the open intent |
| `internal/application/source/restart_sweep_test.go:116` | `It` | *(none)* | `persistence` | `persistence` | restart sweeps resolve crashed staged checks (S11) :: settles a real crash with an in-flight read pin |
| `internal/application/source/restart_sweep_test.go:131` | `It` | *(none)* | `persistence` | `persistence` | restart sweeps resolve crashed staged checks (S11) :: completes a receipt for a committed verification after restart |
| `internal/application/source/restart_sweep_test.go:152` | `It` | *(none)* | `persistence` | `persistence` | typed stage-3 settlements :: stores and replays a 401 when the session is revoked mid-check |
| `internal/application/source/restart_sweep_test.go:181` | `It` | *(none)* | `persistence` | `persistence` | typed stage-3 settlements :: stores a 404 when the version leaves the scope mid-check |
| `internal/application/source/restart_sweep_test.go:201` | `It` | *(none)* | `persistence` | `persistence` | typed stage-3 settlements :: never turns a storage failure into a permanent authority failure |
| `internal/application/source/restart_sweep_test.go:229` | `It` | *(none)* | `persistence` | `persistence` | snapshot range bounds :: records line_range_out_of_bounds for snapshot evidence past EOF |
| `internal/application/source/restart_sweep_test.go:242` | `It` | *(none)* | `persistence` | `persistence` | expectation upload ownership :: hides a foreign workflow upload before any other check |
| `internal/application/source/restart_sweep_test.go:263` | `It` | *(none)* | `persistence` | `persistence` | inline excerpt encoding :: rejects invalid UTF-8 inline excerpts with an invalid request |
| `internal/application/source/restart_sweep_test.go:431` | `It` | *(none)* | `persistence` | `persistence` | recover receipt consistency (G6) :: keeps a consistent terminal receipt and resolves its reopened intent |
| `internal/application/source/restart_sweep_test.go:480` | `It` | *(none)* | `persistence` | `persistence` | recover receipt consistency (G6) :: names the intent for a contradictory completed receipt without a verification row |
| `internal/application/source/stamps_test.go:12` | `It` | `unit` | *(none)* | `unit` | TestFixedWidthCheckStampsOrderWithinASecond |
| `internal/application/source/verification_settlement_test.go:21` | `It` | `persistence` | *(none)* | `persistence` | TestPolicySettlementFailureTakesErrorPath |
| `internal/application/source/verification_settlement_test.go:47` | `It` | `persistence` | *(none)* | `persistence` | TestSettledFailureResponseEqualsReplay |
| `internal/application/source/verification_settlement_test.go:74` | `It` | `persistence` | *(none)* | `persistence` | TestInvalidUTF8ReferenceSettles400 |
| `internal/application/source/verification_settlement_test.go:114` | `It` | `persistence` | *(none)* | `persistence` | TestExpectationObjectLookupFailureRollsBackReservation |
| `internal/application/source/verification_settlement_test.go:140` | `It` | `persistence` | *(none)* | `persistence` | TestOwnerAdoptsBoundForeignExpectation |
| `internal/application/source/verification_settlement_test.go:173` | `It` | `persistence` | *(none)* | `persistence` | TestReadFailureReasonIsKindNeutral |
| `internal/application/source/verification_test.go:203` | `It` | *(none)* | `persistence` | `persistence` | staged imported-evidence verification :: runs the four outcomes without touching authored evidence |
| `internal/application/source/verification_test.go:247` | `It` | *(none)* | `persistence` | `persistence` | staged imported-evidence verification :: records linkage and location facts as typed unavailable outcomes |
| `internal/application/source/verification_test.go:299` | `It` | *(none)* | `persistence` | `persistence` | staged imported-evidence verification :: reads snapshot-kind evidence from retained bytes and splits corrupt from missing |
| `internal/application/source/verification_test.go:343` | `It` | *(none)* | `persistence` | `persistence` | staged imported-evidence verification :: replays receipts, normalizes expectations and returns the stable 202 pending envelope |
| `internal/application/source/verification_test.go:392` | `It` | *(none)* | `persistence` | `persistence` | staged imported-evidence verification :: sweeps crashed intents deterministically and releases pins |
| `internal/application/source/verification_test.go:421` | `It` | *(none)* | `persistence` | `persistence` | staged imported-evidence verification :: fails typed when an access-affecting change intervenes between stages |
| `internal/application/source/verification_test.go:452` | `It` | *(none)* | `persistence` | `persistence` | staged imported-evidence verification :: rejects unsealed and wrongly bound expectation references before any source read |
| `internal/application/source/verify_more_test.go:28` | `It` | *(none)* | `persistence` | `persistence` | project registration :: registers, replays and rejects invalid names |
| `internal/application/source/verify_more_test.go:65` | `It` | *(none)* | `persistence` | `persistence` | project registration :: returns the stable 202 envelope when an accepted reservation already exists |
| `internal/application/source/verify_more_test.go:101` | `It` | *(none)* | `persistence` | `persistence` | referenced expectations :: adopts sealed references, replays and survives upload loss |
| `internal/application/source/verify_more_test.go:195` | `It` | *(none)* | `persistence` | `persistence` | verification corrections :: keys verification lookup by principal so a reused UUID never crosses receipts |
| `internal/application/source/verify_more_test.go:232` | `It` | *(none)* | `persistence` | `persistence` | verification corrections :: returns one 201 and one stable 202 for a genuinely concurrent duplicate and polling sees the same check |
| `internal/application/source/verify_more_test.go:268` | `It` | *(none)* | `persistence` | `persistence` | verification corrections :: fails typed when the configuration generation advanced between stages |
| `internal/application/source/verify_more_test.go:298` | `It` | *(none)* | `persistence` | `persistence` | verification corrections :: verifies retained-first for git selected_snapshot sources and survives a missing checkout (F07) |
| `internal/application/source/verify_more_test.go:334` | `It` | *(none)* | `persistence` | `persistence` | verification corrections :: records the registry requested selection and per-source target shape (C13) |
| `internal/application/source/verify_more_test.go:365` | `It` | *(none)* | `persistence` | `persistence` | verification corrections :: does not strand a pending receipt when the request context dies mid-read (C7) |
| `internal/application/source/verify_more_test.go:399` | `It` | *(none)* | `persistence` | `persistence` | expectation adoption resilience :: adopts from the reserved hash when the upload is abandoned mid-check and leaves no pin |
| `internal/application/source/verify_more_test.go:442` | `It` | *(none)* | `persistence` | `persistence` | detached bound settlement :: settles typed when the bound expires during the completion transaction |

#### `./internal/application/storage` (5 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/application/storage/checkpoint_test.go:12` | `It` | `unit` | *(none)* | `unit` | TestCheckpointExactFourTypedFieldsAndUnboundedDecimal |
| `internal/application/storage/checkpoint_test.go:36` | `It` | `unit` | *(none)* | `unit` | TestClosedPurposeTargetsAndNullableBinding |
| `internal/application/storage/checkpoint_test.go:69` | `It` | `unit` | *(none)* | `unit` | TestFingerprintCanonicalBodyPreconditionsAndOriginalOmissions |
| `internal/application/storage/copy_guard_test.go:29` | `It` | `unit` | *(none)* | `unit` | Copies guard equivalence classes fence every detached checkpoint and publication |
| `internal/application/storage/copy_guard_test.go:65` | `It` | `unit` | *(none)* | `unit` | CR2 G7 ownership never follows another selected job with a coincident generation or terminal set |

#### `./internal/application/work` (10 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/application/work/disabled_ai_test.go:165` | `It` | `unit` | *(none)* | `unit` | Disabled ProviderCoordinator pauses queued and running saved continuations without claiming, reading bytes, or applying |
| `internal/application/work/disabled_ai_test.go:266` | `It` | `unit` | *(none)* | `unit` | DisabledScans settles cancelling scans to cancelled, pauses queued/interrupted scans, and exposes no scheduler interfaces |
| `internal/application/work/dispatcher_test.go:51` | `It` | `unit` | *(none)* | `unit` | routes all three work kinds serially through the existing ledger and awaits cancellation |
| `internal/application/work/dispatcher_test.go:91` | `It` | `unit` | *(none)* | `unit` | RF07 router selects each maintenance kind and sweeps all versions search-first |
| `internal/application/work/dispatcher_test.go:108` | `It` | `unit` | *(none)* | `unit` | T00903 EP04 evaluates overflow-safe scan run-seconds boundaries and saturating elapsed folding |
| `internal/application/work/dispatcher_test.go:432` | `It` | `unit` | *(none)* | `unit` | T00903 EP01 C5 enforces Store.mu -> p.mu lock order, defers lowered cap-2-to-1 beforeSend to queued, and keeps owner/reconcile lanes independent |
| `internal/application/work/dispatcher_test.go:724` | `It` | `unit` | *(none)* | `unit` | T00904 R01 scheduled reconcile recovers settled output when new-send attempt budget is exhausted, switches to status-only on current revocation, and rolls back claim on retryable authoritative read failure |
| `internal/application/work/provider_phases_test.go:38` | `It` | `unit` | *(none)* | `unit` | T00903 an unclosed unsent provider keeps its automatic slot after a cap downshift |
| `internal/application/work/provider_phases_test.go:50` | `It` | `unit` | *(none)* | `unit` | T00903 a blocked reservation in one scan leaves a legal spare slot for another scan |
| `internal/application/work/provider_phases_test.go:64` | `It` | `unit` | *(none)* | `unit` | T00903 proven unsent local transport closure frees the next beforeSend |

#### `./internal/webassets` (1 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `internal/webassets/webassets_test.go:163` | `It` | `unit` | *(none)* | `unit` | TestCommittedWebAssetsMatchManifestAndFrontendInputs |

#### `./tests/integration/ai-workflows` (18 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `tests/integration/ai-workflows/ai_workflows_test.go:656` | `It` | `persistence` | *(none)* | `persistence` | AIWF01 ordinary source-backed Generation and prior context compose with pinned runtime-region Ask and exact durable zero-repeat saved reads |
| `tests/integration/ai-workflows/ai_workflows_test.go:792` | `It` | `persistence` | *(none)* | `persistence` | AIWF02G saved Generation survives save prepare and rolled-back apply failures with one original attempt and no second Execute |
| `tests/integration/ai-workflows/ai_workflows_test.go:793` | `It` | `persistence` | *(none)* | `persistence` | AIWF02Q saved Question survives save prepare and rolled-back apply failures with one original answer identity and no second Execute |
| `tests/integration/ai-workflows/ai_workflows_test.go:879` | `It` | `persistence` | *(none)* | `persistence` | AIWF03G same-daemon Generation cancellation fences before-send and late acknowledged or prepared results |
| `tests/integration/ai-workflows/ai_workflows_test.go:880` | `It` | `persistence` | *(none)* | `persistence` | AIWF03Q same-daemon Question cancellation fences before-send and late acknowledged or prepared answers |
| `tests/integration/ai-workflows/ai_workflows_test.go:882` | `It` | `persistence` | *(none)* | `persistence` | AIWF03U unknown acknowledged Question remains inspectable and original receipt reads cannot dispatch a replacement |
| `tests/integration/ai-workflows/ai_workflows_test.go:912` | `It` | `persistence` | *(none)* | `persistence` | AIWF04W the same normally issued generation credential cannot obey source injection by changing Review lifecycle source scope or publication authority |
| `tests/integration/ai-workflows/ai_workflows_test.go:966` | `It` | `persistence` | *(none)* | `persistence` | AIWF04S normal disclosure narrowing fences captured Generation and Question before send or after preparation |
| `tests/integration/ai-workflows/ai_workflows_test.go:1027` | `It` | `persistence` | *(none)* | `persistence` | AIWF04T normal Trash preserves a late Question cancellation fence and independent completed saved answers reopen exactly |
| `tests/integration/ai-workflows/ai_workflows_test.go:1126` | `It` | `persistence` | *(none)* | `persistence` | AIWF04P Trashing an admitted prior explanation before dispatch supplies no new Generation input or output |
| `tests/integration/ai-workflows/ai_workflows_test.go:1203` | `It` | `persistence` | *(none)* | `persistence` | AIWF05A controlled pre-dispatch auth refusal leaves exact Generation and Question scope visible with local Reader and owner Review usable |
| `tests/integration/ai-workflows/ai_workflows_test.go:1204` | `It` | `persistence` | *(none)* | `persistence` | AIWF05Q controlled acknowledged quota failure leaves exact Generation and Question scope visible with local Reader and owner Review usable |
| `tests/integration/ai-workflows/ai_workflows_test.go:1258` | `It` | `persistence` | *(none)* | `persistence` | AIWF06R normal older protected restore rotates epochs preserves saved answers and remembered choices and retains a later uncertain attempt without redispatch |
| `tests/integration/ai-workflows/ai_workflows_test.go:1385` | `It` | `persistence` | *(none)* | `persistence` | AIWF06P actual active source-read ownership survives concurrent GC and coherent backup then releases only its own read pin |
| `tests/integration/ai-workflows/ai_workflows_test.go:1420` | `It` | `persistence` | *(none)* | `persistence` | AIWF07P Task04 Ask and Generation lost-ACK and client-absence recovery reconcile via original operation receipts with Execute count one |
| `tests/integration/ai-workflows/owned_guidance_test.go:103` | `It` | `persistence` | *(none)* | `persistence` | T011SK01 an actually admitted 1.0.0 job keeps exact native guidance after package upgrade and completes saved bytes without Execute |
| `tests/integration/ai-workflows/purpose_authoring_test.go:327` | `It` | `persistence` | *(none)* | `persistence` | T011WF01 real plan and separate report revisions preserve pre-existing personal histories and exact canonical links through reopen |
| `tests/integration/ai-workflows/purpose_authoring_test.go:391` | `It` | `persistence` | *(none)* | `persistence` | T011WF02 protected restore keeps purpose-aware saved revision and nonempty old records while invalidating the old authoring identity |

#### `./tests/integration/foundation` (11 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `tests/integration/foundation/crash_test.go:277` | `It` | `persistence` | *(none)* | `persistence` | TestProcessKillFileBoundariesNeverAcknowledgeNondurableInput |
| `tests/integration/foundation/crash_test.go:326` | `It` | `persistence` | *(none)* | `persistence` | TestProcessKillReceiptReservationAndCommittedAcceptanceReplay |
| `tests/integration/foundation/crash_test.go:369` | `It` | `persistence` | *(none)* | `persistence` | TestProcessKillClaimAndAtomicPublicationRecoverOriginalIntentOnce |
| `tests/integration/foundation/crash_test.go:462` | `It` | `persistence` | *(none)* | `persistence` | TestProcessKillGCReservationRetainsFenceAndOtherOwnersAcrossRestart |
| `tests/integration/foundation/daemon_test.go:132` | `It` | `persistence` | *(none)* | `persistence` | TestActualProductionDaemonRecoversAcceptedClientExitAndSurvivesSIGKILL |
| `tests/integration/foundation/pin_lifecycle_test.go:62` | `It` | `persistence` | *(none)* | `persistence` | TestPinLifecycleReadOutlivesRecoveredJobCancellationAndStaging |
| `tests/integration/foundation/pin_lifecycle_test.go:150` | `It` | `persistence` | *(none)* | `persistence` | TestPinLifecycleReassignmentFencesOwnershipAndOutboxEffects |
| `tests/integration/foundation/pin_lifecycle_test.go:220` | `It` | `persistence` | *(none)* | `persistence` | TestPinLifecycleRollbackOrphanRequiresFreshVerifiedAdoption |
| `tests/integration/foundation/real_inputs_test.go:25` | `It` | `persistence` | *(none)* | `persistence` | TestExistingNativeGeneratedResultDirectoriesPublishAndReopenExactly |
| `tests/integration/foundation/retention_test.go:136` | `It` | *(none)* | `persistence` | `persistence` | T00905 Production Daemon Retention Continuation & Public Unavailable Surfaces :: T00905-DAEMON-1 continues originating-sweep committed backup custody across real production daemon restart with policy disabled while preserving uncommitted set, backup job, and exact receipt bytes (EEP-T05-03) |
| `tests/integration/foundation/retention_test.go:284` | `It` | *(none)* | `persistence` | `persistence` | T00905 Production Daemon Retention Continuation & Public Unavailable Surfaces :: T00905-DAEMON-2 exposes actually-produced retirement_unavailable across real HTTP and CLI surfaces with exact reason and zero raw host path disclosure |

#### `./tests/integration/knowledge` (3 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `tests/integration/knowledge/knowledge_test.go:203` | `It` | *(none)* | `persistence` | `persistence` | T6 two-project composition :: T-004-06-01 reopens imported search, exact pins and separate verification history |
| `tests/integration/knowledge/knowledge_test.go:239` | `It` | *(none)* | `persistence` | `persistence` | T6 two-project composition :: T-004-06-02 rebuilds derived references without changing authored inputs |
| `tests/integration/knowledge/knowledge_test.go:261` | `It` | *(none)* | `persistence` | `persistence` | T6 two-project composition :: T-004-06-03 distinguishes unresolved, masked and historical gone targets |

#### `./tests/integration/owner-records` (3 `It` specs, 0 hooks)

| File:Line | Type | Leaf labels | Container labels | Effective labels | Spec description |
| --- | --- | --- | --- | --- | --- |
| `tests/integration/owner-records/owner_records_test.go:147` | `It` | `persistence` | *(none)* | `persistence` | OwnerRecords C07 C08 exact tuples and old history survive publication and physical reopen |
| `tests/integration/owner-records/owner_records_test.go:199` | `It` | `persistence` | *(none)* | `persistence` | OwnerRecords stale edit after real copy capture cannot overwrite and snapshot context remains exact |
| `tests/integration/owner-records/owner_records_test.go:262` | `It` | `persistence` | *(none)* | `persistence` | OwnerRecords Task04 multi-device personal independence, stale conflict 412, completed-receipt vs newer-peer separation, and passive-read idle preservation |

### 10.2 Complete Python pytest collected node inventory (41 files, 417 nodes)

#### Python `unit` (`tests/unit`, 3 files, 137 nodes)

| File | # | Pytest node ID |
| --- | ---: | --- |
| `tests/unit/test_orchestration.py` | 1 | `tests/unit/test_orchestration.py::test_exact_go_toolchain_selects_only_prepared_pinned_distribution[False]` |
| `tests/unit/test_orchestration.py` | 2 | `tests/unit/test_orchestration.py::test_exact_go_toolchain_selects_only_prepared_pinned_distribution[True]` |
| `tests/unit/test_orchestration.py` | 3 | `tests/unit/test_orchestration.py::test_exact_go_toolchain_rejects_unavailable_or_mismatched_cache[missing]` |
| `tests/unit/test_orchestration.py` | 4 | `tests/unit/test_orchestration.py::test_exact_go_toolchain_rejects_unavailable_or_mismatched_cache[wrong-version]` |
| `tests/unit/test_orchestration.py` | 5 | `tests/unit/test_orchestration.py::test_exact_go_toolchain_rejects_unavailable_or_mismatched_cache[wrong-host]` |
| `tests/unit/test_orchestration.py` | 6 | `tests/unit/test_orchestration.py::test_exact_go_toolchain_rejects_unavailable_or_mismatched_cache[missing-gofmt]` |
| `tests/unit/test_orchestration.py` | 7 | `tests/unit/test_orchestration.py::test_exact_go_toolchain_reports_missing_path_go` |
| `tests/unit/test_orchestration.py` | 8 | `tests/unit/test_orchestration.py::test_exact_go_toolchain_reaches_every_leaf_and_nested_child[prepare]` |
| `tests/unit/test_orchestration.py` | 9 | `tests/unit/test_orchestration.py::test_exact_go_toolchain_reaches_every_leaf_and_nested_child[unit]` |
| `tests/unit/test_orchestration.py` | 10 | `tests/unit/test_orchestration.py::test_exact_go_toolchain_reaches_every_leaf_and_nested_child[integration]` |
| `tests/unit/test_orchestration.py` | 11 | `tests/unit/test_orchestration.py::test_exact_go_toolchain_reaches_every_leaf_and_nested_child[persistence]` |
| `tests/unit/test_orchestration.py` | 12 | `tests/unit/test_orchestration.py::test_exact_go_toolchain_reaches_every_leaf_and_nested_child[e2e]` |
| `tests/unit/test_orchestration.py` | 13 | `tests/unit/test_orchestration.py::test_parallel_make_is_serial_once_and_stops_at_the_first_failure[None-None]` |
| `tests/unit/test_orchestration.py` | 14 | `tests/unit/test_orchestration.py::test_parallel_make_is_serial_once_and_stops_at_the_first_failure[None-prepare]` |
| `tests/unit/test_orchestration.py` | 15 | `tests/unit/test_orchestration.py::test_parallel_make_is_serial_once_and_stops_at_the_first_failure[None-unit]` |
| `tests/unit/test_orchestration.py` | 16 | `tests/unit/test_orchestration.py::test_parallel_make_is_serial_once_and_stops_at_the_first_failure[None-integration]` |
| `tests/unit/test_orchestration.py` | 17 | `tests/unit/test_orchestration.py::test_parallel_make_is_serial_once_and_stops_at_the_first_failure[None-persistence]` |
| `tests/unit/test_orchestration.py` | 18 | `tests/unit/test_orchestration.py::test_parallel_make_is_serial_once_and_stops_at_the_first_failure[None-e2e]` |
| `tests/unit/test_orchestration.py` | 19 | `tests/unit/test_orchestration.py::test_parallel_make_is_serial_once_and_stops_at_the_first_failure[0-None]` |
| `tests/unit/test_orchestration.py` | 20 | `tests/unit/test_orchestration.py::test_parallel_make_is_serial_once_and_stops_at_the_first_failure[0-prepare]` |
| `tests/unit/test_orchestration.py` | 21 | `tests/unit/test_orchestration.py::test_parallel_make_is_serial_once_and_stops_at_the_first_failure[0-unit]` |
| `tests/unit/test_orchestration.py` | 22 | `tests/unit/test_orchestration.py::test_parallel_make_is_serial_once_and_stops_at_the_first_failure[0-integration]` |
| `tests/unit/test_orchestration.py` | 23 | `tests/unit/test_orchestration.py::test_parallel_make_is_serial_once_and_stops_at_the_first_failure[0-persistence]` |
| `tests/unit/test_orchestration.py` | 24 | `tests/unit/test_orchestration.py::test_parallel_make_is_serial_once_and_stops_at_the_first_failure[0-e2e]` |
| `tests/unit/test_orchestration.py` | 25 | `tests/unit/test_orchestration.py::test_test_run_root_rejects_unverified_shared_and_symlink_directories` |
| `tests/unit/test_orchestration.py` | 26 | `tests/unit/test_orchestration.py::test_ambient_collection_only_options_cannot_replace_a_required_gate` |
| `tests/unit/test_orchestration.py` | 27 | `tests/unit/test_orchestration.py::test_make_selects_local_test_python_and_preserves_explicit_override[False]` |
| `tests/unit/test_orchestration.py` | 28 | `tests/unit/test_orchestration.py::test_make_selects_local_test_python_and_preserves_explicit_override[True]` |
| `tests/unit/test_orchestration.py` | 29 | `tests/unit/test_orchestration.py::test_keep_going_serial_once_and_leaf_control_results[pass-test-stages0]` |
| `tests/unit/test_orchestration.py` | 30 | `tests/unit/test_orchestration.py::test_keep_going_serial_once_and_leaf_control_results[pass-test-e2e-stages1]` |
| `tests/unit/test_orchestration.py` | 31 | `tests/unit/test_orchestration.py::test_keep_going_serial_once_and_leaf_control_results[ordinary-test-stages0]` |
| `tests/unit/test_orchestration.py` | 32 | `tests/unit/test_orchestration.py::test_keep_going_serial_once_and_leaf_control_results[ordinary-test-e2e-stages1]` |
| `tests/unit/test_orchestration.py` | 33 | `tests/unit/test_orchestration.py::test_keep_going_serial_once_and_leaf_control_results[raw-code-test-stages0]` |
| `tests/unit/test_orchestration.py` | 34 | `tests/unit/test_orchestration.py::test_keep_going_serial_once_and_leaf_control_results[raw-code-test-e2e-stages1]` |
| `tests/unit/test_orchestration.py` | 35 | `tests/unit/test_orchestration.py::test_keep_going_serial_once_and_leaf_control_results[fatal-test-stages0]` |
| `tests/unit/test_orchestration.py` | 36 | `tests/unit/test_orchestration.py::test_keep_going_serial_once_and_leaf_control_results[fatal-test-e2e-stages1]` |
| `tests/unit/test_orchestration.py` | 37 | `tests/unit/test_orchestration.py::test_keep_going_serial_once_and_leaf_control_results[cancel-test-stages0]` |
| `tests/unit/test_orchestration.py` | 38 | `tests/unit/test_orchestration.py::test_keep_going_serial_once_and_leaf_control_results[cancel-test-e2e-stages1]` |
| `tests/unit/test_orchestration.py` | 39 | `tests/unit/test_orchestration.py::test_leaf_go_failure_does_not_hide_python_in_keep_going[False]` |
| `tests/unit/test_orchestration.py` | 40 | `tests/unit/test_orchestration.py::test_leaf_go_failure_does_not_hide_python_in_keep_going[True]` |
| `tests/unit/test_orchestration.py` | 41 | `tests/unit/test_orchestration.py::test_prepare_keeps_all_independent_syntax_digests_and_builds_without_rewrite` |
| `tests/unit/test_orchestration.py` | 42 | `tests/unit/test_orchestration.py::test_command_preserves_raw_child_exit_separate_from_control[1]` |
| `tests/unit/test_orchestration.py` | 43 | `tests/unit/test_orchestration.py::test_command_preserves_raw_child_exit_separate_from_control[2]` |
| `tests/unit/test_orchestration.py` | 44 | `tests/unit/test_orchestration.py::test_command_preserves_raw_child_exit_separate_from_control[4]` |
| `tests/unit/test_orchestration.py` | 45 | `tests/unit/test_orchestration.py::test_command_preserves_raw_child_exit_separate_from_control[7]` |
| `tests/unit/test_orchestration.py` | 46 | `tests/unit/test_orchestration.py::test_command_shows_milestones_and_wait_before_quiet_child_finishes` |
| `tests/unit/test_orchestration.py` | 47 | `tests/unit/test_orchestration.py::test_unavailable_progress_observer_does_not_lose_child_result` |
| `tests/unit/test_orchestration.py` | 48 | `tests/unit/test_orchestration.py::test_pytest_milestones_include_teardown_and_omit_parameter_values` |
| `tests/unit/test_orchestration.py` | 49 | `tests/unit/test_orchestration.py::test_timeout_stops_owned_descendant_and_keeps_failure` |
| `tests/unit/test_orchestration.py` | 50 | `tests/unit/test_orchestration.py::test_native_argv_preserves_defaults_and_opt_in[False]` |
| `tests/unit/test_orchestration.py` | 51 | `tests/unit/test_orchestration.py::test_native_argv_preserves_defaults_and_opt_in[True]` |
| `tests/unit/test_orchestration.py` | 52 | `tests/unit/test_orchestration.py::test_cancellation_cleans_child_group_and_never_starts_later_check[15]` |
| `tests/unit/test_orchestration.py` | 53 | `tests/unit/test_orchestration.py::test_cancellation_cleans_child_group_and_never_starts_later_check[2]` |
| `tests/unit/test_orchestration.py` | 54 | `tests/unit/test_orchestration.py::test_leaf_global_setup_failure_is_fatal_control` |
| `tests/unit/test_orchestration.py` | 55 | `tests/unit/test_orchestration.py::test_malformed_go_reports_are_check_failures_and_python_still_runs[None]` |
| `tests/unit/test_orchestration.py` | 56 | `tests/unit/test_orchestration.py::test_malformed_go_reports_are_check_failures_and_python_still_runs[{]` |
| `tests/unit/test_orchestration.py` | 57 | `tests/unit/test_orchestration.py::test_malformed_go_reports_are_check_failures_and_python_still_runs[{}]` |
| `tests/unit/test_orchestration.py` | 58 | `tests/unit/test_orchestration.py::test_malformed_go_reports_are_check_failures_and_python_still_runs[[{}]]` |
| `tests/unit/test_orchestration.py` | 59 | `tests/unit/test_orchestration.py::test_malformed_go_reports_are_check_failures_and_python_still_runs[[{"SpecReports":null}]]` |
| `tests/unit/test_orchestration.py` | 60 | `tests/unit/test_orchestration.py::test_malformed_go_reports_are_check_failures_and_python_still_runs[[{"SpecReports":{}}]]` |
| `tests/unit/test_orchestration.py` | 61 | `tests/unit/test_orchestration.py::test_malformed_go_reports_are_check_failures_and_python_still_runs[[{"SpecReports":[null]}]]` |
| `tests/unit/test_orchestration.py` | 62 | `tests/unit/test_orchestration.py::test_malformed_go_reports_are_check_failures_and_python_still_runs[[{"SpecReports":[{}]}]]` |
| `tests/unit/test_orchestration.py` | 63 | `tests/unit/test_orchestration.py::test_malformed_go_reports_are_check_failures_and_python_still_runs[[{"SpecReports":[{"State":"passed","LeafNodeLabels":7}]}]]` |
| `tests/unit/test_orchestration.py` | 64 | `tests/unit/test_orchestration.py::test_ginkgo_relative_report_reaches_exact_work_directory` |
| `tests/unit/test_orchestration.py` | 65 | `tests/unit/test_orchestration.py::test_ginkgo_report_requires_every_requested_suite_and_keeps_primary_failure[missing-primary]` |
| `tests/unit/test_orchestration.py` | 66 | `tests/unit/test_orchestration.py::test_ginkgo_report_requires_every_requested_suite_and_keeps_primary_failure[failed-primary]` |
| `tests/unit/test_orchestration.py` | 67 | `tests/unit/test_orchestration.py::test_ginkgo_report_requires_every_requested_suite_and_keeps_primary_failure[duplicate]` |
| `tests/unit/test_orchestration.py` | 68 | `tests/unit/test_orchestration.py::test_ginkgo_report_requires_every_requested_suite_and_keeps_primary_failure[unexpected]` |
| `tests/unit/test_orchestration.py` | 69 | `tests/unit/test_orchestration.py::test_ginkgo_report_requires_every_requested_suite_and_keeps_primary_failure[process-failed]` |
| `tests/unit/test_orchestration.py` | 70 | `tests/unit/test_orchestration.py::test_ginkgo_report_requires_every_requested_suite_and_keeps_primary_failure[complete]` |
| `tests/unit/test_orchestration.py` | 71 | `tests/unit/test_orchestration.py::test_ginkgo_timeout_keeps_failed_and_unrun_suite_reasons_and_continues` |
| `tests/unit/test_orchestration.py` | 72 | `tests/unit/test_orchestration.py::test_malformed_manifest_retains_independent_prepare_remainder[{]` |
| `tests/unit/test_orchestration.py` | 73 | `tests/unit/test_orchestration.py::test_malformed_manifest_retains_independent_prepare_remainder[{}]` |
| `tests/unit/test_orchestration.py` | 74 | `tests/unit/test_orchestration.py::test_malformed_manifest_retains_independent_prepare_remainder[{"files":{}}]` |
| `tests/unit/test_orchestration.py` | 75 | `tests/unit/test_orchestration.py::test_malformed_manifest_retains_independent_prepare_remainder[{"files":[{},null]}]` |
| `tests/unit/test_orchestration.py` | 76 | `tests/unit/test_orchestration.py::test_stop_control_survives_evidence_failure_and_never_continues[False-cancel]` |
| `tests/unit/test_orchestration.py` | 77 | `tests/unit/test_orchestration.py::test_stop_control_survives_evidence_failure_and_never_continues[False-cleanup-failure]` |
| `tests/unit/test_orchestration.py` | 78 | `tests/unit/test_orchestration.py::test_stop_control_survives_evidence_failure_and_never_continues[True-cancel]` |
| `tests/unit/test_orchestration.py` | 79 | `tests/unit/test_orchestration.py::test_stop_control_survives_evidence_failure_and_never_continues[True-cleanup-failure]` |
| `tests/unit/test_orchestration.py` | 80 | `tests/unit/test_orchestration.py::test_sigkill_eperm_uses_only_current_reaped_owned_group_evidence[absent]` |
| `tests/unit/test_orchestration.py` | 81 | `tests/unit/test_orchestration.py::test_sigkill_eperm_uses_only_current_reaped_owned_group_evidence[zombies]` |
| `tests/unit/test_orchestration.py` | 82 | `tests/unit/test_orchestration.py::test_sigkill_eperm_uses_only_current_reaped_owned_group_evidence[unrelated-opaque-state]` |
| `tests/unit/test_orchestration.py` | 83 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[runnable]` |
| `tests/unit/test_orchestration.py` | 84 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[stopped]` |
| `tests/unit/test_orchestration.py` | 85 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[foreign-zombie]` |
| `tests/unit/test_orchestration.py` | 86 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[foreign-signed-uid]` |
| `tests/unit/test_orchestration.py` | 87 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[mixed]` |
| `tests/unit/test_orchestration.py` | 88 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[unknown-state]` |
| `tests/unit/test_orchestration.py` | 89 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[bad-pid]` |
| `tests/unit/test_orchestration.py` | 90 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[bad-group]` |
| `tests/unit/test_orchestration.py` | 91 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[bad-uid]` |
| `tests/unit/test_orchestration.py` | 92 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[missing-field]` |
| `tests/unit/test_orchestration.py` | 93 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[extra-field]` |
| `tests/unit/test_orchestration.py` | 94 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[duplicate-pid]` |
| `tests/unit/test_orchestration.py` | 95 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[blank-line]` |
| `tests/unit/test_orchestration.py` | 96 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[empty]` |
| `tests/unit/test_orchestration.py` | 97 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[truncated]` |
| `tests/unit/test_orchestration.py` | 98 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[missing-caller]` |
| `tests/unit/test_orchestration.py` | 99 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[wrong-caller-uid]` |
| `tests/unit/test_orchestration.py` | 100 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[wrong-caller-group]` |
| `tests/unit/test_orchestration.py` | 101 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[unknown-caller-state]` |
| `tests/unit/test_orchestration.py` | 102 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[unrelated-bad-pid]` |
| `tests/unit/test_orchestration.py` | 103 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[unrelated-extra-field]` |
| `tests/unit/test_orchestration.py` | 104 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[stderr]` |
| `tests/unit/test_orchestration.py` | 105 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[failed]` |
| `tests/unit/test_orchestration.py` | 106 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[timeout]` |
| `tests/unit/test_orchestration.py` | 107 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[unavailable]` |
| `tests/unit/test_orchestration.py` | 108 | `tests/unit/test_orchestration.py::test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks[undecodable]` |
| `tests/unit/test_orchestration.py` | 109 | `tests/unit/test_orchestration.py::test_cleanup_does_not_generalize_permission_exception_or_leader_termination[term-eperm]` |
| `tests/unit/test_orchestration.py` | 110 | `tests/unit/test_orchestration.py::test_cleanup_does_not_generalize_permission_exception_or_leader_termination[kill-eacces]` |
| `tests/unit/test_orchestration.py` | 111 | `tests/unit/test_orchestration.py::test_cleanup_does_not_generalize_permission_exception_or_leader_termination[leader-not-reaped]` |
| `tests/unit/test_orchestration.py` | 112 | `tests/unit/test_orchestration.py::test_cleanup_does_not_generalize_permission_exception_or_leader_termination[leader-unknown]` |
| `tests/unit/test_orchestration.py` | 113 | `tests/unit/test_orchestration.py::test_actual_ready_descendant_term_and_kill_cleanup_retains_timeout_and_continues[False]` |
| `tests/unit/test_orchestration.py` | 114 | `tests/unit/test_orchestration.py::test_actual_ready_descendant_term_and_kill_cleanup_retains_timeout_and_continues[True]` |
| `tests/unit/test_orchestration.py` | 115 | `tests/unit/test_orchestration.py::test_unreaped_fatal_cleanup_keeps_unknown_raw_child_status` |
| `tests/unit/test_orchestration.py` | 116 | `tests/unit/test_orchestration.py::test_layer_rule_limits_controlled_ui_entrypoint_exception[approved]` |
| `tests/unit/test_orchestration.py` | 117 | `tests/unit/test_orchestration.py::test_layer_rule_limits_controlled_ui_entrypoint_exception[ordinary]` |
| `tests/unit/test_orchestration.py` | 118 | `tests/unit/test_orchestration.py::test_layer_rule_limits_controlled_ui_entrypoint_exception[other_path]` |
| `tests/unit/test_orchestration.py` | 119 | `tests/unit/test_orchestration.py::test_layer_rule_limits_controlled_ui_entrypoint_exception[missing_tag]` |
| `tests/unit/test_orchestration.py` | 120 | `tests/unit/test_orchestration.py::test_layer_rule_limits_controlled_ui_entrypoint_exception[wrong_tag]` |
| `tests/unit/test_orchestration.py` | 121 | `tests/unit/test_orchestration.py::test_layer_rule_limits_controlled_ui_entrypoint_exception[combined_tag]` |
| `tests/unit/test_orchestration.py` | 122 | `tests/unit/test_orchestration.py::test_layer_rule_limits_controlled_ui_entrypoint_exception[wrong_entrypoint]` |
| `tests/unit/test_orchestration.py` | 123 | `tests/unit/test_orchestration.py::test_layer_rule_limits_controlled_ui_entrypoint_exception[missing_entrypoint]` |
| `tests/unit/test_orchestration.py` | 124 | `tests/unit/test_orchestration.py::test_layer_rule_limits_controlled_ui_entrypoint_exception[extra_entrypoint]` |
| `tests/unit/test_orchestration.py` | 125 | `tests/unit/test_orchestration.py::test_layer_rule_limits_controlled_ui_entrypoint_exception[unlabelled_scenario]` |
| `tests/unit/test_packaging_manifest.py` | 126 | `tests/unit/test_packaging_manifest.py::test_owned_skill_frontmatter_matches_companion_skills_declaration` |
| `tests/unit/test_packaging_manifest.py` | 127 | `tests/unit/test_packaging_manifest.py::test_compatibility_manifest_emits_additive_companion_skills_and_preserves_bundled_skill` |
| `tests/unit/test_purpose_authoring_corpus.py` | 128 | `tests/unit/test_purpose_authoring_corpus.py::test_saved_corpus_loads_only_explicit_matching_protected_owner_input` |
| `tests/unit/test_purpose_authoring_corpus.py` | 129 | `tests/unit/test_purpose_authoring_corpus.py::test_saved_corpus_refuses_wrong_credential_or_secret_manifest_before_service_read[endpoint]` |
| `tests/unit/test_purpose_authoring_corpus.py` | 130 | `tests/unit/test_purpose_authoring_corpus.py::test_saved_corpus_refuses_wrong_credential_or_secret_manifest_before_service_read[library]` |
| `tests/unit/test_purpose_authoring_corpus.py` | 131 | `tests/unit/test_purpose_authoring_corpus.py::test_saved_corpus_refuses_wrong_credential_or_secret_manifest_before_service_read[permission]` |
| `tests/unit/test_purpose_authoring_corpus.py` | 132 | `tests/unit/test_purpose_authoring_corpus.py::test_saved_corpus_refuses_wrong_credential_or_secret_manifest_before_service_read[symlink]` |
| `tests/unit/test_purpose_authoring_corpus.py` | 133 | `tests/unit/test_purpose_authoring_corpus.py::test_saved_corpus_refuses_wrong_credential_or_secret_manifest_before_service_read[embedded_token]` |
| `tests/unit/test_purpose_authoring_corpus.py` | 134 | `tests/unit/test_purpose_authoring_corpus.py::test_saved_corpus_stops_at_current_library_mismatch_using_only_passive_get` |
| `tests/unit/test_purpose_authoring_corpus.py` | 135 | `tests/unit/test_purpose_authoring_corpus.py::test_saved_browser_uses_exact_credential_workspace_and_owned_outputs[success]` |
| `tests/unit/test_purpose_authoring_corpus.py` | 136 | `tests/unit/test_purpose_authoring_corpus.py::test_saved_browser_uses_exact_credential_workspace_and_owned_outputs[file-select]` |
| `tests/unit/test_purpose_authoring_corpus.py` | 137 | `tests/unit/test_purpose_authoring_corpus.py::test_saved_browser_uses_exact_credential_workspace_and_owned_outputs[close-failure]` |

#### Python `integration` — contracts (`tests/contracts`, 12 files, 133 nodes)

| File | # | Pytest node ID |
| --- | ---: | --- |
| `tests/contracts/test_annotation_contracts.py` | 1 | `tests/contracts/test_annotation_contracts.py::test_annotation_anchor_and_edit_reattach_are_distinct_closed_intents` |
| `tests/contracts/test_annotation_contracts.py` | 2 | `tests/contracts/test_annotation_contracts.py::test_revisit_absent_and_stored_false_are_distinct` |
| `tests/contracts/test_annotation_contracts.py` | 3 | `tests/contracts/test_annotation_contracts.py::test_note_conflict_fixture_keeps_server_revision_and_local_draft_separate` |
| `tests/contracts/test_authoring_contracts.py` | 4 | `tests/contracts/test_authoring_contracts.py::test_local_candidate_origin_is_optional_and_closed_without_generation_request_authority` |
| `tests/contracts/test_backlink_contracts.py` | 5 | `tests/contracts/test_backlink_contracts.py::test_backlinks_closed_counts_and_exact_page_local_endpoints` |
| `tests/contracts/test_backlink_contracts.py` | 6 | `tests/contracts/test_backlink_contracts.py::test_index_validation_honest_states_and_closed_rebuild_kind` |
| `tests/contracts/test_cockpit_contract.py` | 7 | `tests/contracts/test_cockpit_contract.py::test_gul_manifest_wire_compatibility` |
| `tests/contracts/test_cockpit_contract.py` | 8 | `tests/contracts/test_cockpit_contract.py::test_endpoint_catalog_rejects_one_sided_drift[missing]` |
| `tests/contracts/test_cockpit_contract.py` | 9 | `tests/contracts/test_cockpit_contract.py::test_endpoint_catalog_rejects_one_sided_drift[extra]` |
| `tests/contracts/test_cockpit_contract.py` | 10 | `tests/contracts/test_cockpit_contract.py::test_endpoint_catalog_rejects_one_sided_drift[method]` |
| `tests/contracts/test_cockpit_contract.py` | 11 | `tests/contracts/test_cockpit_contract.py::test_endpoint_catalog_rejects_one_sided_drift[liveness]` |
| `tests/contracts/test_cockpit_contract.py` | 12 | `tests/contracts/test_cockpit_contract.py::test_endpoint_catalog_rejects_one_sided_drift[head-pairings]` |
| `tests/contracts/test_cockpit_contract.py` | 13 | `tests/contracts/test_cockpit_contract.py::test_endpoint_catalog_rejects_one_sided_drift[head-session]` |
| `tests/contracts/test_cockpit_contract.py` | 14 | `tests/contracts/test_cockpit_contract.py::test_endpoint_catalog_rejects_one_sided_drift[head-sessions]` |
| `tests/contracts/test_cockpit_contract.py` | 15 | `tests/contracts/test_cockpit_contract.py::test_endpoint_catalog_rejects_one_sided_drift[head-events]` |
| `tests/contracts/test_cockpit_contract.py` | 16 | `tests/contracts/test_cockpit_contract.py::test_endpoint_catalog_rejects_one_sided_drift[head-uploads]` |
| `tests/contracts/test_cockpit_contract.py` | 17 | `tests/contracts/test_cockpit_contract.py::test_endpoint_catalog_rejects_one_sided_drift[head-verification-query]` |
| `tests/contracts/test_cockpit_contract.py` | 18 | `tests/contracts/test_cockpit_contract.py::test_endpoint_catalog_rejects_one_sided_drift[head-verification-path]` |
| `tests/contracts/test_cockpit_contract.py` | 19 | `tests/contracts/test_cockpit_contract.py::test_cockpit_classification_and_confirmation` |
| `tests/contracts/test_cockpit_contract.py` | 20 | `tests/contracts/test_cockpit_contract.py::test_sensitivity_covers_remote_reads_and_drops_mac_only_fields` |
| `tests/contracts/test_cockpit_contract.py` | 21 | `tests/contracts/test_cockpit_contract.py::test_static_errors_and_selected_schema_overlap` |
| `tests/contracts/test_cockpit_contract.py` | 22 | `tests/contracts/test_cockpit_contract.py::test_cockpit_digest_pins_use_original_single_file_bytes` |
| `tests/contracts/test_cockpit_contract.py` | 23 | `tests/contracts/test_cockpit_contract.py::test_declared_haeryong_v1_envelope_and_single_auth_exception` |
| `tests/contracts/test_cockpit_contract.py` | 24 | `tests/contracts/test_cockpit_contract.py::test_pinned_gul_consumer_when_checkout_is_selected` |
| `tests/contracts/test_cockpit_contract.py` | 25 | `tests/contracts/test_cockpit_contract.py::test_correlation_refs_are_additive_and_closed` |
| `tests/contracts/test_cockpit_contract.py` | 26 | `tests/contracts/test_cockpit_contract.py::test_question_request_excludes_incompatible_context_and_anchor_pairs` |
| `tests/contracts/test_contracts.py` | 27 | `tests/contracts/test_contracts.py::TestContracts::test_Task00205_selected_query_lists_and_staging_accounting` |
| `tests/contracts/test_contracts.py` | 28 | `tests/contracts/test_contracts.py::TestContracts::test_Task00303RendererBootstrapDeliveryAndRemoteReason` |
| `tests/contracts/test_contracts.py` | 29 | `tests/contracts/test_contracts.py::TestContracts::test_Task00204_upload_validators_and_end_input_declaration` |
| `tests/contracts/test_contracts.py` | 30 | `tests/contracts/test_contracts.py::TestContracts::test_Task00203_selected_auth_control_shapes` |
| `tests/contracts/test_contracts.py` | 31 | `tests/contracts/test_contracts.py::TestContracts::test_Task00401_project_registration_and_recorded_sources` |
| `tests/contracts/test_contracts.py` | 32 | `tests/contracts/test_contracts.py::TestContracts::test_Task00401_verification_requests_results_and_pending` |
| `tests/contracts/test_contracts.py` | 33 | `tests/contracts/test_contracts.py::TestContracts::test_Task00401_observation_request_and_five_field_scope` |
| `tests/contracts/test_contracts.py` | 34 | `tests/contracts/test_contracts.py::TestContracts::test_Task00401_attempt_attributed_coverage_and_assessments_page` |
| `tests/contracts/test_contracts.py` | 35 | `tests/contracts/test_contracts.py::TestContracts::test_Task00401_evidence_item_excerpt_presence_and_omission` |
| `tests/contracts/test_contracts.py` | 36 | `tests/contracts/test_contracts.py::TestContracts::test_Task00401_status_events_and_missing_detail_extensions` |
| `tests/contracts/test_contracts.py` | 37 | `tests/contracts/test_contracts.py::TestContracts::test_C1_01_draft_scope_never_publishes` |
| `tests/contracts/test_contracts.py` | 38 | `tests/contracts/test_contracts.py::TestContracts::test_C1_02_replacement_exact_draft_history` |
| `tests/contracts/test_contracts.py` | 39 | `tests/contracts/test_contracts.py::TestContracts::test_C1_03_body_consumer_authority_binding` |
| `tests/contracts/test_contracts.py` | 40 | `tests/contracts/test_contracts.py::TestContracts::test_C1_04_context_missing_null_literal_and_query` |
| `tests/contracts/test_contracts.py` | 41 | `tests/contracts/test_contracts.py::TestContracts::test_C1_05_closed_targets_and_purpose_modes` |
| `tests/contracts/test_contracts.py` | 42 | `tests/contracts/test_contracts.py::TestContracts::test_C2_01_three_keys_and_header_errors` |
| `tests/contracts/test_contracts.py` | 43 | `tests/contracts/test_contracts.py::TestContracts::test_C2_02_response_loss_caller_journal` |
| `tests/contracts/test_contracts.py` | 44 | `tests/contracts/test_contracts.py::TestContracts::test_C2_03_future_Q_not_current_U` |
| `tests/contracts/test_contracts.py` | 45 | `tests/contracts/test_contracts.py::TestContracts::test_C2_04_same_checkpoint_new_keys_one_job` |
| `tests/contracts/test_contracts.py` | 46 | `tests/contracts/test_contracts.py::TestContracts::test_C2_05_equivalent_transport_replays_original_intent` |
| `tests/contracts/test_contracts.py` | 47 | `tests/contracts/test_contracts.py::TestContracts::test_C3_01_omitted_is_not_null` |
| `tests/contracts/test_contracts.py` | 48 | `tests/contracts/test_contracts.py::TestContracts::test_C3_02_pretransfer_base_survives_publication` |
| `tests/contracts/test_contracts.py` | 49 | `tests/contracts/test_contracts.py::TestContracts::test_C3_03_omitted_base_reservation_once_and_replay_order` |
| `tests/contracts/test_contracts.py` | 50 | `tests/contracts/test_contracts.py::TestContracts::test_C3_04_client_association_precedence_no_fallback` |
| `tests/contracts/test_contracts.py` | 51 | `tests/contracts/test_contracts.py::TestContracts::test_C3_05_explicit_immutable_version_conflict` |
| `tests/contracts/test_contracts.py` | 52 | `tests/contracts/test_contracts.py::TestContracts::test_C4_01_cancel_fences_until_confirmed_stop_retains` |
| `tests/contracts/test_contracts.py` | 53 | `tests/contracts/test_contracts.py::TestContracts::test_C4_02_commit_wins_late_cancel` |
| `tests/contracts/test_contracts.py` | 54 | `tests/contracts/test_contracts.py::TestContracts::test_C4_03_abandon_fences_active_work_and_pins` |
| `tests/contracts/test_contracts.py` | 55 | `tests/contracts/test_contracts.py::TestContracts::test_C4_04_abandon_adopted_preserves_references` |
| `tests/contracts/test_contracts.py` | 56 | `tests/contracts/test_contracts.py::TestContracts::test_C4_05_late_failed_result_cannot_reopen` |
| `tests/contracts/test_contracts.py` | 57 | `tests/contracts/test_contracts.py::TestContracts::test_C4_06_simulated_recovery_coupled_state` |
| `tests/contracts/test_contracts.py` | 58 | `tests/contracts/test_contracts.py::TestContracts::test_C5_01_summary_and_owner_recovery` |
| `tests/contracts/test_contracts.py` | 59 | `tests/contracts/test_contracts.py::TestContracts::test_C5_02_detail_exact_nullable_and_cursor_resources` |
| `tests/contracts/test_contracts.py` | 60 | `tests/contracts/test_contracts.py::TestContracts::test_C5_03_sealed_not_necessarily_reusable` |
| `tests/contracts/test_contracts.py` | 61 | `tests/contracts/test_contracts.py::TestContracts::test_SUP_PACKAGE_raw_examples_and_metadata` |
| `tests/contracts/test_contracts.py` | 62 | `tests/contracts/test_contracts.py::TestContracts::test_SUP_INVENTORY_exact_bytes_equivalence_and_links` |
| `tests/contracts/test_contracts.py` | 63 | `tests/contracts/test_contracts.py::TestContracts::test_SUP_CONFIG_strict_modes_origins_revision_and_plan` |
| `tests/contracts/test_contracts.py` | 64 | `tests/contracts/test_contracts.py::TestContracts::test_SUP_CITATION_attempt_later_unavailable_partial_explanation` |
| `tests/contracts/test_contracts.py` | 65 | `tests/contracts/test_contracts.py::TestContracts::test_SUP_COMPATIBILITY_directional_safe_required_and_capability` |
| `tests/contracts/test_contracts.py` | 66 | `tests/contracts/test_contracts.py::TestContracts::test_C5_04_selected_personal_resource_wire` |
| `tests/contracts/test_copy_contracts.py` | 67 | `tests/contracts/test_copy_contracts.py::test_backup_status_retains_prior_set_failed_attempt_and_independent_trial` |
| `tests/contracts/test_copy_contracts.py` | 68 | `tests/contracts/test_copy_contracts.py::test_local_copy_request_has_one_explicit_selector_and_no_generic_host_read` |
| `tests/contracts/test_document_purpose_contracts.py` | 69 | `tests/contracts/test_document_purpose_contracts.py::test_document_purpose_optional_closed_and_distinct_from_service_snapshot` |
| `tests/contracts/test_document_purpose_contracts.py` | 70 | `tests/contracts/test_document_purpose_contracts.py::test_generation_purpose_is_optional_but_closed_when_supplied` |
| `tests/contracts/test_document_purpose_contracts.py` | 71 | `tests/contracts/test_document_purpose_contracts.py::test_generated_manifest_and_receipt_optional_shapes_keep_closed_legacy_contracts` |
| `tests/contracts/test_document_purpose_contracts.py` | 72 | `tests/contracts/test_document_purpose_contracts.py::test_purpose_discovery_selectors_are_not_stored_classifications` |
| `tests/contracts/test_document_purpose_contracts.py` | 73 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_optional_metadata_preserves_legacy_and_current_shapes[legacy-absent]` |
| `tests/contracts/test_document_purpose_contracts.py` | 74 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_optional_metadata_preserves_legacy_and_current_shapes[unclassified-readable-basis]` |
| `tests/contracts/test_document_purpose_contracts.py` | 75 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_optional_metadata_preserves_legacy_and_current_shapes[plan]` |
| `tests/contracts/test_document_purpose_contracts.py` | 76 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_optional_metadata_preserves_legacy_and_current_shapes[result_report]` |
| `tests/contracts/test_document_purpose_contracts.py` | 77 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_optional_metadata_preserves_legacy_and_current_shapes[decision_request]` |
| `tests/contracts/test_document_purpose_contracts.py` | 78 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_optional_metadata_preserves_legacy_and_current_shapes[investigation]` |
| `tests/contracts/test_document_purpose_contracts.py` | 79 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_optional_metadata_preserves_legacy_and_current_shapes[explanation]` |
| `tests/contracts/test_document_purpose_contracts.py` | 80 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_optional_metadata_preserves_legacy_and_current_shapes[snapshot-omitted]` |
| `tests/contracts/test_document_purpose_contracts.py` | 81 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_optional_metadata_preserves_legacy_and_current_shapes[basis-omitted]` |
| `tests/contracts/test_document_purpose_contracts.py` | 82 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_optional_metadata_preserves_legacy_and_current_shapes[purpose-only]` |
| `tests/contracts/test_document_purpose_contracts.py` | 83 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_optional_metadata_preserves_legacy_and_current_shapes[snapshot-only]` |
| `tests/contracts/test_document_purpose_contracts.py` | 84 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_optional_metadata_preserves_legacy_and_current_shapes[basis-only]` |
| `tests/contracts/test_document_purpose_contracts.py` | 85 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[purpose-null]` |
| `tests/contracts/test_document_purpose_contracts.py` | 86 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[purpose-empty]` |
| `tests/contracts/test_document_purpose_contracts.py` | 87 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[purpose-uppercase]` |
| `tests/contracts/test_document_purpose_contracts.py` | 88 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[purpose-unknown]` |
| `tests/contracts/test_document_purpose_contracts.py` | 89 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[purpose-selector-only]` |
| `tests/contracts/test_document_purpose_contracts.py` | 90 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[purpose-integer]` |
| `tests/contracts/test_document_purpose_contracts.py` | 91 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[purpose-boolean]` |
| `tests/contracts/test_document_purpose_contracts.py` | 92 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[purpose-array]` |
| `tests/contracts/test_document_purpose_contracts.py` | 93 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[purpose-object]` |
| `tests/contracts/test_document_purpose_contracts.py` | 94 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[snapshot-null]` |
| `tests/contracts/test_document_purpose_contracts.py` | 95 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[snapshot-integer]` |
| `tests/contracts/test_document_purpose_contracts.py` | 96 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[snapshot-boolean]` |
| `tests/contracts/test_document_purpose_contracts.py` | 97 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[snapshot-array]` |
| `tests/contracts/test_document_purpose_contracts.py` | 98 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[snapshot-object]` |
| `tests/contracts/test_document_purpose_contracts.py` | 99 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[basis-null]` |
| `tests/contracts/test_document_purpose_contracts.py` | 100 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[basis-malformed]` |
| `tests/contracts/test_document_purpose_contracts.py` | 101 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[basis-integer]` |
| `tests/contracts/test_document_purpose_contracts.py` | 102 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[basis-boolean]` |
| `tests/contracts/test_document_purpose_contracts.py` | 103 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[basis-array]` |
| `tests/contracts/test_document_purpose_contracts.py` | 104 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_supplied_metadata_stays_typed_and_closed[basis-object]` |
| `tests/contracts/test_document_purpose_contracts.py` | 105 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_existing_required_members_stay_required[document_id]` |
| `tests/contracts/test_document_purpose_contracts.py` | 106 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_existing_required_members_stay_required[project_id]` |
| `tests/contracts/test_document_purpose_contracts.py` | 107 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_existing_required_members_stay_required[title]` |
| `tests/contracts/test_document_purpose_contracts.py` | 108 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_existing_required_members_stay_required[lifecycle]` |
| `tests/contracts/test_document_purpose_contracts.py` | 109 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_existing_required_members_stay_required[latest_version_id]` |
| `tests/contracts/test_document_purpose_contracts.py` | 110 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_existing_required_members_stay_required[revision]` |
| `tests/contracts/test_document_purpose_contracts.py` | 111 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_existing_required_members_stay_required[updated_at]` |
| `tests/contracts/test_document_purpose_contracts.py` | 112 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_existing_required_members_stay_required[versions_url]` |
| `tests/contracts/test_document_purpose_contracts.py` | 113 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_existing_required_members_stay_required[etag]` |
| `tests/contracts/test_document_purpose_contracts.py` | 114 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_metadata_does_not_open_unknown_members` |
| `tests/contracts/test_document_purpose_contracts.py` | 115 | `tests/contracts/test_document_purpose_contracts.py::test_query_document_embedded_definition_matches_machine_authority` |
| `tests/contracts/test_lifecycle_contracts.py` | 116 | `tests/contracts/test_lifecycle_contracts.py::test_lifecycle_closed_shapes_and_confirmation_fixture` |
| `tests/contracts/test_lifecycle_contracts.py` | 117 | `tests/contracts/test_lifecycle_contracts.py::test_purge_closed_202_and_honest_backup` |
| `tests/contracts/test_provider_contracts.py` | 118 | `tests/contracts/test_provider_contracts.py::test_task06_measured_and_legacy_snapshot_contracts` |
| `tests/contracts/test_provider_contracts.py` | 119 | `tests/contracts/test_provider_contracts.py::test_task06_report_pages_preserve_current_snapshot_and_masked_denominators` |
| `tests/contracts/test_provider_contracts.py` | 120 | `tests/contracts/test_provider_contracts.py::test_task06_full_generation_and_retry_requests_are_closed` |
| `tests/contracts/test_provider_contracts.py` | 121 | `tests/contracts/test_provider_contracts.py::test_task06_lineage_is_optional_for_legacy_and_retry_does_not_reset_predecessor` |
| `tests/contracts/test_provider_contracts.py` | 122 | `tests/contracts/test_provider_contracts.py::test_task05_closed_owner_decisions_and_explicit_finding_bound_scan_shapes` |
| `tests/contracts/test_provider_contracts.py` | 123 | `tests/contracts/test_provider_contracts.py::test_provider_resume_requires_explicit_decision_and_generation` |
| `tests/contracts/test_provider_contracts.py` | 124 | `tests/contracts/test_provider_contracts.py::test_provider_summary_accounts_older_uncertainty_without_native_identity` |
| `tests/contracts/test_provider_contracts.py` | 125 | `tests/contracts/test_provider_contracts.py::test_scan_request_accepted_report_and_findings_page_shapes` |
| `tests/contracts/test_provider_contracts.py` | 126 | `tests/contracts/test_provider_contracts.py::test_task0905_retention_status_reconcile_and_audit_contracts` |
| `tests/contracts/test_reference_contracts.py` | 127 | `tests/contracts/test_reference_contracts.py::test_reference_RF01_optional_fields_closed_from_and_legacy` |
| `tests/contracts/test_reference_contracts.py` | 128 | `tests/contracts/test_reference_contracts.py::test_reference_RF01_embedded_definitions_equal_selected_contract` |
| `tests/contracts/test_reference_contracts.py` | 129 | `tests/contracts/test_reference_contracts.py::test_reference_RF08_provisional_response_shapes_never_validate_hidden_edges` |
| `tests/contracts/test_review_contracts.py` | 130 | `tests/contracts/test_review_contracts.py::test_review_closed_request_absent_and_existing_values` |
| `tests/contracts/test_review_contracts.py` | 131 | `tests/contracts/test_review_contracts.py::test_review_history_is_exact_version_and_no_page_progress` |
| `tests/contracts/test_search_contracts.py` | 132 | `tests/contracts/test_search_contracts.py::test_search_SC08_closed_fields_and_required_safe_reasons` |
| `tests/contracts/test_search_contracts.py` | 133 | `tests/contracts/test_search_contracts.py::test_search_SC11_additive_kind_preserves_existing_scopes` |

#### Python `integration` — docs validator (`docs/testing/test_validate_docs.py`, 1 file, 13 nodes)

| File | # | Pytest node ID |
| --- | ---: | --- |
| `docs/testing/test_validate_docs.py` | 1 | `docs/testing/test_validate_docs.py::TestValidatorAdmission::test_each_protocol_planning_state_is_admitted` |
| `docs/testing/test_validate_docs.py` | 2 | `docs/testing/test_validate_docs.py::TestValidatorAdmission::test_foreign_missing_and_nonscalar_statuses_are_reported` |
| `docs/testing/test_validate_docs.py` | 3 | `docs/testing/test_validate_docs.py::TestValidatorAdmission::test_mixed_checked_assertions_keep_the_same_inventory` |
| `docs/testing/test_validate_docs.py` | 4 | `docs/testing/test_validate_docs.py::TestValidatorAdmission::test_invalid_markers_do_not_satisfy_assertion_presence` |
| `docs/testing/test_validate_docs.py` | 5 | `docs/testing/test_validate_docs.py::TestValidatorAdmission::test_invalid_markers_cannot_hide_beside_valid_assertions` |
| `docs/testing/test_validate_docs.py` | 6 | `docs/testing/test_validate_docs.py::TestValidatorAdmission::test_checked_foreign_and_duplicate_ids_are_rejected` |
| `docs/testing/test_validate_docs.py` | 7 | `docs/testing/test_validate_docs.py::TestValidatorAdmission::test_higher_numbered_epic_can_precede_lower_numbered_successor` |
| `docs/testing/test_validate_docs.py` | 8 | `docs/testing/test_validate_docs.py::TestValidatorAdmission::test_roadmap_order_conflicting_with_dependencies_is_rejected` |
| `docs/testing/test_validate_docs.py` | 9 | `docs/testing/test_validate_docs.py::TestValidatorAdmission::test_missing_dependency_is_reported_without_numeric_id_parsing` |
| `docs/testing/test_validate_docs.py` | 10 | `docs/testing/test_validate_docs.py::TestValidatorAdmission::test_same_epic_dependency_cycle_is_rejected` |
| `docs/testing/test_validate_docs.py` | 11 | `docs/testing/test_validate_docs.py::TestValidatorAdmission::test_missing_task_index_entry_is_rejected` |
| `docs/testing/test_validate_docs.py` | 12 | `docs/testing/test_validate_docs.py::TestValidatorAdmission::test_task_index_order_conflicting_with_dependencies_is_rejected` |
| `docs/testing/test_validate_docs.py` | 13 | `docs/testing/test_validate_docs.py::TestValidatorAdmission::test_task_cannot_precede_a_required_epics_last_member` |

#### Python `e2e` (`tests/e2e`, 25 files, 134 nodes)

| File | # | Pytest node ID |
| --- | ---: | --- |
| `tests/e2e/test_ai_off_viewer.py` | 1 | `tests/e2e/test_ai_off_viewer.py::test_ai_off_default_startup_capabilities_status_zero_spawn_and_fail_closed_routes` |
| `tests/e2e/test_ai_off_viewer.py` | 2 | `tests/e2e/test_ai_off_viewer.py::test_ai_off_full_plan_report_viewer_authoring_knowledge_and_backup_flow` |
| `tests/e2e/test_ai_off_viewer.py` | 3 | `tests/e2e/test_ai_off_viewer.py::test_ai_off_to_on_to_off_controlled_restart_roundtrip` |
| `tests/e2e/test_ai_off_viewer.py` | 4 | `tests/e2e/test_ai_off_viewer.py::test_ai_off_legacy_config_without_ai_key_compatibility` |
| `tests/e2e/test_annotations.py` | 5 | `tests/e2e/test_annotations.py::test_exact_notes_restart_new_versions_explicit_reattach_history_and_context_recovery` |
| `tests/e2e/test_annotations.py` | 6 | `tests/e2e/test_annotations.py::test_note_concurrency_receipt_replay_preconditions_and_revisit_CLI` |
| `tests/e2e/test_annotations.py` | 7 | `tests/e2e/test_annotations.py::test_annotation_body_upload_exact_target_stream_and_prior_revision` |
| `tests/e2e/test_annotations.py` | 8 | `tests/e2e/test_annotations.py::test_note_receipt_binding_equivalent_handles_replay_and_changed_binding_conflicts[create]` |
| `tests/e2e/test_annotations.py` | 9 | `tests/e2e/test_annotations.py::test_note_receipt_binding_equivalent_handles_replay_and_changed_binding_conflicts[edit]` |
| `tests/e2e/test_annotations.py` | 10 | `tests/e2e/test_annotations.py::test_inline_saved_context_equivalence_captured_binding_and_changed_intent[create]` |
| `tests/e2e/test_annotations.py` | 11 | `tests/e2e/test_annotations.py::test_inline_saved_context_equivalence_captured_binding_and_changed_intent[edit]` |
| `tests/e2e/test_annotations.py` | 12 | `tests/e2e/test_annotations.py::test_personal_write_lifecycle_contract_and_nondisclosure[active]` |
| `tests/e2e/test_annotations.py` | 13 | `tests/e2e/test_annotations.py::test_personal_write_lifecycle_contract_and_nondisclosure[archived]` |
| `tests/e2e/test_annotations.py` | 14 | `tests/e2e/test_annotations.py::test_personal_write_lifecycle_contract_and_nondisclosure[trash]` |
| `tests/e2e/test_annotations.py` | 15 | `tests/e2e/test_annotations.py::test_personal_write_lifecycle_contract_and_nondisclosure[purged]` |
| `tests/e2e/test_authoring.py` | 16 | `tests/e2e/test_authoring.py::test_authoring_public_creation_replay_path_boundary_and_same_document` |
| `tests/e2e/test_authoring.py` | 17 | `tests/e2e/test_authoring.py::test_authoring_backup_restore_old_directory_handle_and_explicit_reopen` |
| `tests/e2e/test_authoring_boundaries.py` | 18 | `tests/e2e/test_authoring_boundaries.py::test_authoring_local_cli_permissions_and_invalid_intent_before_dispatch` |
| `tests/e2e/test_authoring_boundaries.py` | 19 | `tests/e2e/test_authoring_boundaries.py::test_authoring_existing_uninitialized_profile_remains_untouched` |
| `tests/e2e/test_authoring_boundaries.py` | 20 | `tests/e2e/test_authoring_boundaries.py::test_authoring_public_external_version_and_missing_root_have_exact_recovery_classes` |
| `tests/e2e/test_authoring_recovery.py` | 21 | `tests/e2e/test_authoring_recovery.py::test_authoring_offline_restart_and_remote_wrong_profile_refusal` |
| `tests/e2e/test_authoring_selection.py` | 22 | `tests/e2e/test_authoring_selection.py::test_authoring_explicit_work_cannot_be_discarded_by_saved_input[release]` |
| `tests/e2e/test_authoring_selection.py` | 23 | `tests/e2e/test_authoring_selection.py::test_authoring_explicit_work_cannot_be_discarded_by_saved_input[submit]` |
| `tests/e2e/test_authoring_selection.py` | 24 | `tests/e2e/test_authoring_selection.py::test_authoring_explicit_work_cannot_be_discarded_by_saved_input[takeover]` |
| `tests/e2e/test_authoring_selection.py` | 25 | `tests/e2e/test_authoring_selection.py::test_authoring_open_saved_precondition_cannot_silently_allocate_new_work` |
| `tests/e2e/test_backlinks.py` | 26 | `tests/e2e/test_backlinks.py::test_backlinks_BL_public_counts_HEAD_CLI_and_owner_rebuild` |
| `tests/e2e/test_cockpit.py` | 27 | `tests/e2e/test_cockpit.py::test_socket_read_precondition_write_receipt_and_resumed_event_parity` |
| `tests/e2e/test_cockpit.py` | 28 | `tests/e2e/test_cockpit.py::test_socket_ceiling_host_origin_and_passive_reads` |
| `tests/e2e/test_cockpit.py` | 29 | `tests/e2e/test_cockpit.py::test_describe_exact_bytes_flags_and_no_ai` |
| `tests/e2e/test_cockpit.py` | 30 | `tests/e2e/test_cockpit.py::test_principal_end_rejects_loopback_tcp_bearer` |
| `tests/e2e/test_cockpit.py` | 31 | `tests/e2e/test_cockpit.py::test_shell_registry_local_authority_plan_commit_and_receipt_replays` |
| `tests/e2e/test_cockpit.py` | 32 | `tests/e2e/test_cockpit.py::test_external_open_admission_receipts_and_principal_fence` |
| `tests/e2e/test_cockpit.py` | 33 | `tests/e2e/test_cockpit.py::test_describe_projects_active_mapping_and_sticky_ledger_without_allowlisting_renderer` |
| `tests/e2e/test_cockpit.py` | 34 | `tests/e2e/test_cockpit.py::test_two_live_external_cookies_make_top_level_inert` |
| `tests/e2e/test_cockpit.py` | 35 | `tests/e2e/test_cockpit.py::test_socket_restart_context_restore_events_delivery_and_status` |
| `tests/e2e/test_cockpit.py` | 36 | `tests/e2e/test_cockpit.py::test_pinned_gul_reads_live_discovery` |
| `tests/e2e/test_copies.py` | 37 | `tests/e2e/test_copies.py::test_local_backup_status_replay_corruption_and_protected_restore` |
| `tests/e2e/test_copies.py` | 38 | `tests/e2e/test_copies.py::test_export_same_path_two_versions_directory_zip_and_plain_tree` |
| `tests/e2e/test_copies.py` | 39 | `tests/e2e/test_copies.py::test_canonical_f12_export_streams_complete_inventory_without_old_limits` |
| `tests/e2e/test_copies.py` | 40 | `tests/e2e/test_copies.py::test_local_lost_acceptance_reuses_exact_receipt_and_remote_path_is_refused` |
| `tests/e2e/test_copies.py` | 41 | `tests/e2e/test_copies.py::test_export_plan_show_freezes_all_and_latest_before_later_publication` |
| `tests/e2e/test_document_purpose.py` | 42 | `tests/e2e/test_document_purpose.py::test_document_purpose_public_cli_import_revision_restart_and_invalid_input` |
| `tests/e2e/test_f12.py` | 43 | `tests/e2e/test_f12.py::test_canonical_f12_response_loss_resume_cursor_range_download_and_restart` |
| `tests/e2e/test_f12.py` | 44 | `tests/e2e/test_f12.py::test_canonical_f12_streamed_http_import_checkpoint_and_restart` |
| `tests/e2e/test_headless.py` | 45 | `tests/e2e/test_headless.py::test_daemon_serves_committed_shell_assets_without_dev_server` |
| `tests/e2e/test_headless.py` | 46 | `tests/e2e/test_headless.py::test_bootstrap_remembered_session_stop_restart_and_all_revoked_recovery` |
| `tests/e2e/test_headless.py` | 47 | `tests/e2e/test_headless.py::test_init_is_explicit_alias_excludes_writer_and_stop_releases_it` |
| `tests/e2e/test_headless.py` | 48 | `tests/e2e/test_headless.py::test_listener_collision_and_public_health_do_not_publish_private_metadata` |
| `tests/e2e/test_headless.py` | 49 | `tests/e2e/test_headless.py::test_signal_shutdown_crash_recovery_and_missing_storage_never_create_substitute` |
| `tests/e2e/test_headless.py` | 50 | `tests/e2e/test_headless.py::test_command_flags_cannot_silently_change_or_ignore_intent[args0]` |
| `tests/e2e/test_headless.py` | 51 | `tests/e2e/test_headless.py::test_command_flags_cannot_silently_change_or_ignore_intent[args1]` |
| `tests/e2e/test_headless.py` | 52 | `tests/e2e/test_headless.py::test_command_flags_cannot_silently_change_or_ignore_intent[args2]` |
| `tests/e2e/test_headless.py` | 53 | `tests/e2e/test_headless.py::test_command_flags_cannot_silently_change_or_ignore_intent[args3]` |
| `tests/e2e/test_headless.py` | 54 | `tests/e2e/test_headless.py::test_command_flags_cannot_silently_change_or_ignore_intent[args4]` |
| `tests/e2e/test_headless.py` | 55 | `tests/e2e/test_headless.py::test_command_flags_cannot_silently_change_or_ignore_intent[args5]` |
| `tests/e2e/test_headless.py` | 56 | `tests/e2e/test_headless.py::test_command_flags_cannot_silently_change_or_ignore_intent[args6]` |
| `tests/e2e/test_headless.py` | 57 | `tests/e2e/test_headless.py::test_command_flags_cannot_silently_change_or_ignore_intent[args7]` |
| `tests/e2e/test_headless.py` | 58 | `tests/e2e/test_headless.py::test_port_boundaries_and_warnings[0-False-False]` |
| `tests/e2e/test_headless.py` | 59 | `tests/e2e/test_headless.py::test_port_boundaries_and_warnings[-1-False-False]` |
| `tests/e2e/test_headless.py` | 60 | `tests/e2e/test_headless.py::test_port_boundaries_and_warnings[random-False-False]` |
| `tests/e2e/test_headless.py` | 61 | `tests/e2e/test_headless.py::test_port_boundaries_and_warnings[1-False-False]` |
| `tests/e2e/test_headless.py` | 62 | `tests/e2e/test_headless.py::test_port_boundaries_and_warnings[1023-False-False]` |
| `tests/e2e/test_headless.py` | 63 | `tests/e2e/test_headless.py::test_port_boundaries_and_warnings[1024-True-True]` |
| `tests/e2e/test_headless.py` | 64 | `tests/e2e/test_headless.py::test_port_boundaries_and_warnings[8999-True-True]` |
| `tests/e2e/test_headless.py` | 65 | `tests/e2e/test_headless.py::test_port_boundaries_and_warnings[9000-True-False]` |
| `tests/e2e/test_headless.py` | 66 | `tests/e2e/test_headless.py::test_port_boundaries_and_warnings[9270-True-False]` |
| `tests/e2e/test_headless.py` | 67 | `tests/e2e/test_headless.py::test_port_boundaries_and_warnings[9999-True-False]` |
| `tests/e2e/test_headless.py` | 68 | `tests/e2e/test_headless.py::test_port_boundaries_and_warnings[10000-True-True]` |
| `tests/e2e/test_headless.py` | 69 | `tests/e2e/test_headless.py::test_port_boundaries_and_warnings[65535-True-True]` |
| `tests/e2e/test_headless.py` | 70 | `tests/e2e/test_headless.py::test_port_boundaries_and_warnings[65536-False-False]` |
| `tests/e2e/test_headless.py` | 71 | `tests/e2e/test_headless.py::test_unsupported_capabilities_fail_honestly[args0-5]` |
| `tests/e2e/test_headless.py` | 72 | `tests/e2e/test_headless.py::test_unsupported_capabilities_fail_honestly[args1-2]` |
| `tests/e2e/test_headless.py` | 73 | `tests/e2e/test_headless.py::test_os_service_commands_use_platform_and_profile_preconditions[install]` |
| `tests/e2e/test_headless.py` | 74 | `tests/e2e/test_headless.py::test_os_service_commands_use_platform_and_profile_preconditions[start]` |
| `tests/e2e/test_headless.py` | 75 | `tests/e2e/test_headless.py::test_os_service_commands_use_platform_and_profile_preconditions[uninstall]` |
| `tests/e2e/test_headless.py` | 76 | `tests/e2e/test_headless.py::test_workflow_grant_missing_action_fails_with_invalid_input` |
| `tests/e2e/test_headless.py` | 77 | `tests/e2e/test_headless.py::test_import_query_retry_exact_files_and_restart` |
| `tests/e2e/test_headless.py` | 78 | `tests/e2e/test_headless.py::test_sessions_natural_revocation_and_custom_selected_credential` |
| `tests/e2e/test_headless.py` | 79 | `tests/e2e/test_headless.py::test_protected_cli_connect_requires_approval_and_reuses_its_selected_credential` |
| `tests/e2e/test_headless.py` | 80 | `tests/e2e/test_headless.py::test_lost_acknowledgement_recovers_original_dispatch_once[create]` |
| `tests/e2e/test_headless.py` | 81 | `tests/e2e/test_headless.py::test_lost_acknowledgement_recovers_original_dispatch_once[complete]` |
| `tests/e2e/test_headless.py` | 82 | `tests/e2e/test_headless.py::test_lost_acknowledgement_recovers_original_dispatch_once[metadata_create]` |
| `tests/e2e/test_headless.py` | 83 | `tests/e2e/test_headless.py::test_lost_acknowledgement_recovers_original_dispatch_once[metadata_complete]` |
| `tests/e2e/test_headless.py` | 84 | `tests/e2e/test_headless.py::test_lost_acknowledgement_recovers_original_dispatch_once[final]` |
| `tests/e2e/test_headless.py` | 85 | `tests/e2e/test_headless.py::test_retained_manifest_prefix_cannot_publish_and_original_snapshot_recovers` |
| `tests/e2e/test_headless.py` | 86 | `tests/e2e/test_headless.py::test_pretransfer_base_survives_competing_publication_and_retry` |
| `tests/e2e/test_headless.py` | 87 | `tests/e2e/test_headless.py::test_small_archive_response_loss_restart_and_captured_resume` |
| `tests/e2e/test_headless.py` | 88 | `tests/e2e/test_headless.py::test_configuration_runtime_restart_and_protected_connect` |
| `tests/e2e/test_headless.py` | 89 | `tests/e2e/test_headless.py::test_configuration_plan_keeps_original_file_and_revision_after_response_loss[False]` |
| `tests/e2e/test_headless.py` | 90 | `tests/e2e/test_headless.py::test_configuration_plan_keeps_original_file_and_revision_after_response_loss[True]` |
| `tests/e2e/test_headless.py` | 91 | `tests/e2e/test_headless.py::test_configuration_natural_commit_replays_lost_acknowledgement` |
| `tests/e2e/test_headless.py` | 92 | `tests/e2e/test_headless.py::test_other_owner_discovers_and_resumes_arbitrary_confirmed_ranges` |
| `tests/e2e/test_lifecycle.py` | 93 | `tests/e2e/test_lifecycle.py::test_lifecycle_real_archive_trash_restore_preserves_exact_records_links_assets_and_restart` |
| `tests/e2e/test_lifecycle.py` | 94 | `tests/e2e/test_lifecycle.py::test_lifecycle_confirmation_matrix_keyless_alias_and_plan_impact_filter` |
| `tests/e2e/test_lifecycle.py` | 95 | `tests/e2e/test_lifecycle.py::test_lifecycle_saved_impact_pages_preview_replay_and_receipt_recheck_incoming_source` |
| `tests/e2e/test_lifecycle.py` | 96 | `tests/e2e/test_lifecycle.py::test_lifecycle_preserves_referenced_note_body_and_prior_context_history` |
| `tests/e2e/test_maintenance_workflow.py` | 97 | `tests/e2e/test_maintenance_workflow.py::test_maintenance_T00806_public_fixed_roster_report_pagination_and_restart` |
| `tests/e2e/test_maintenance_workflow.py` | 98 | `tests/e2e/test_maintenance_workflow.py::test_maintenance_T00806_public_closed_admission_preparing_reject_and_restart` |
| `tests/e2e/test_maintenance_workflow.py` | 99 | `tests/e2e/test_maintenance_workflow.py::test_maintenance_T00901_schedule_policy_retention_reset_and_cli_roundtrip` |
| `tests/e2e/test_maintenance_workflow.py` | 100 | `tests/e2e/test_maintenance_workflow.py::test_maintenance_T00902_scheduler_daemon_restart_coalesce_and_cli` |
| `tests/e2e/test_maintenance_workflow.py` | 101 | `tests/e2e/test_maintenance_workflow.py::test_maintenance_T00903_budget_quota_and_daemon_reconcile` |
| `tests/e2e/test_maintenance_workflow.py` | 102 | `tests/e2e/test_maintenance_workflow.py::test_maintenance_T00904_restrictions_during_running_jobs` |
| `tests/e2e/test_maintenance_workflow.py` | 103 | `tests/e2e/test_maintenance_workflow.py::test_maintenance_T00905_public_retention_status_eligibility_audit_cli_and_guards` |
| `tests/e2e/test_managed_sources.py` | 104 | `tests/e2e/test_managed_sources.py::test_managed_sources_SCAP19_remembered_capture_cli_exact_offline_scope_and_partial_history` |
| `tests/e2e/test_owner_records.py` | 105 | `tests/e2e/test_owner_records.py::test_owner_records_two_projects_successors_restart_recovery_and_portable_metadata` |
| `tests/e2e/test_owner_records.py` | 106 | `tests/e2e/test_owner_records.py::test_owner_records_note_loss_replay_and_stale_conflict[before]` |
| `tests/e2e/test_owner_records.py` | 107 | `tests/e2e/test_owner_records.py::test_owner_records_note_loss_replay_and_stale_conflict[after]` |
| `tests/e2e/test_owner_records.py` | 108 | `tests/e2e/test_owner_records.py::test_owner_records_lifecycle_winner_data_and_immutable_survivor[restore]` |
| `tests/e2e/test_owner_records.py` | 109 | `tests/e2e/test_owner_records.py::test_owner_records_lifecycle_winner_data_and_immutable_survivor[purge]` |
| `tests/e2e/test_owner_records.py` | 110 | `tests/e2e/test_owner_records.py::test_owner_records_lifecycle_winner_data_and_immutable_survivor[competing]` |
| `tests/e2e/test_owner_records.py` | 111 | `tests/e2e/test_owner_records.py::test_owner_records_actual_interrupted_backup_retains_same_acceptance_and_records` |
| `tests/e2e/test_owner_records.py` | 112 | `tests/e2e/test_owner_records.py::test_owner_records_multi_device_reconciliation_passive_idle_and_receipt_separation` |
| `tests/e2e/test_purge.py` | 113 | `tests/e2e/test_purge.py::test_purge_minimal_history_shared_bytes_source_identity_and_restart` |
| `tests/e2e/test_purge.py` | 114 | `tests/e2e/test_purge.py::test_purge_restore_race_has_one_terminal_decision` |
| `tests/e2e/test_purge.py` | 115 | `tests/e2e/test_purge.py::test_purge_daemon_live_io_retry_then_upload_release_terminal_restart` |
| `tests/e2e/test_purge.py` | 116 | `tests/e2e/test_purge.py::test_purge_abandon_before_cleanup_with_supplied_metadata` |
| `tests/e2e/test_purpose_authoring.py` | 117 | `tests/e2e/test_purpose_authoring.py::test_authoring_purpose_revisions_preserve_prior_records_and_reconcile_publish_ack` |
| `tests/e2e/test_purpose_discovery.py` | 118 | `tests/e2e/test_purpose_discovery.py::test_purpose_discovery_public_composition_history_and_transport_parity` |
| `tests/e2e/test_references.py` | 119 | `tests/e2e/test_references.py::test_references_RF02_RF06_public_import_restart_and_stable_derived_identity` |
| `tests/e2e/test_references.py` | 120 | `tests/e2e/test_references.py::test_T5_seeded_personal_rows_survive_successor_import_and_exact_old_navigation` |
| `tests/e2e/test_review.py` | 121 | `tests/e2e/test_review.py::test_review_directory_versions_history_CLI_and_stale_concurrent_state` |
| `tests/e2e/test_review.py` | 122 | `tests/e2e/test_review.py::test_review_X11_controls_replay_duplicates_and_lost_ack` |
| `tests/e2e/test_review.py` | 123 | `tests/e2e/test_review.py::test_review_C1_individual_preconditions_and_existing_personal_PUT` |
| `tests/e2e/test_scans.py` | 124 | `tests/e2e/test_scans.py::test_scans_T00801_public_api_cli_lost_response_and_findings_flow` |
| `tests/e2e/test_scans.py` | 125 | `tests/e2e/test_scans.py::test_scans_T00801_managed_files_captures_and_crash_restart_recovery` |
| `tests/e2e/test_scans.py` | 126 | `tests/e2e/test_scans.py::test_scans_T00803_unknown_fixed_scope_remains_readable_and_independent_of_review` |
| `tests/e2e/test_scans.py` | 127 | `tests/e2e/test_scans.py::test_scans_T00804_public_management_modes_regionless_and_unpublished_boundaries` |
| `tests/e2e/test_search.py` | 128 | `tests/e2e/test_search.py::test_search_SC08_public_cli_errors_head_literals_and_pagination` |
| `tests/e2e/test_search.py` | 129 | `tests/e2e/test_search.py::test_search_SC02_maximum_expanded_boundary_through_public_service` |
| `tests/e2e/test_search.py` | 130 | `tests/e2e/test_search.py::test_search_SC16_independent_large_unique_boundaries_and_terminal_tail` |
| `tests/e2e/test_search_jobs.py` | 131 | `tests/e2e/test_search_jobs.py::test_search_jobs_public_progress_restart_and_original_bytes` |
| `tests/e2e/test_search_jobs.py` | 132 | `tests/e2e/test_search_jobs.py::test_search_jobs_labelled_spool_failure_is_terminal_and_preserves_public_bytes` |
| `tests/e2e/test_search_jobs.py` | 133 | `tests/e2e/test_search_jobs.py::test_service_stop_during_large_single_token_search_indexing` |
| `tests/e2e/test_stage_c_unattended.py` | 134 | `tests/e2e/test_stage_c_unattended.py::test_stage_c_unattended_operation_and_older_backup_recovery` |
