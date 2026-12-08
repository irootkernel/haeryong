# EPIC-016 test-pyramid restructuring execution dossier

## Purpose and authority

This temporary execution SOT links the implementation contract, six-round
independent plan-review resolutions, and cross-task boundaries for the sole
consumer [EPIC-016](../epics/EPIC-016.md). It owns no product requirements,
identifiers, lifecycle state, or evidence verdicts. [The roadmap](../roadmap.md)
and canonical Epic/Task frontmatter remain authoritative. Follow the
[execution protocol](../execution-protocol.md) and the
[2026-12-05 owner amendment](../decisions.md#owner-amendment-2026-12-05-test-pyramid-restructuring-deduplication-and-race-safe-verification-gate).

EPIC-016 is `in_progress`, and all twelve ordered Tasks (`TASK-016-01` through `TASK-016-07`, `TASK-016-09` through `TASK-016-12`, and final gate `TASK-016-08`) have completed member delivery ([epic-016-test-pyramid-gate.md](../testing/epic-016-test-pyramid-gate.md)); whole-Epic independent validation and Master overall acceptance remain open, so this dossier stays preserved until actual Master overall acceptance. All
accepted `EPIC-001` through `EPIC-014` historical records retain their original
qualifications and remain unmodified. Execution rechecks committed `EPIC-014`
(`93391df` / closeout `1f612e7`) at entry.

## Scope origin and approved review resolutions

Master directed restructuring Haeryong's headless test suite after observing
`make test` durations of ~2.5–3 hours (`9,756,800 ms` recorded in
[TESTING.md](../../TESTING.md)) caused by an inverted `persistence`-heavy suite
(~52% of specs running `modernc.org/sqlite` + `-race` + `PRAGMA synchronous(FULL)`
serially), cross-layer duplication across `sqlite`/`application`/`http`/`cmd`/`e2e`,
four repeated canonical F12 imports, multi-minute E2E wall-clock sleeps, and a
100.6-second O(N²) marshaling loop in `internal/application/scan/nomination.go`.

Master approved sequencing `EPIC-016` directly after `EPIC-014` and ahead of
`EPIC-012`/`EPIC-015`, folding `persistence` into `integration`, keeping `-race`
across every Go layer and the E2E binary, retiring natural wall-clock E2E sleeps,
and permitting `pytest-xdist` + `filelock` in `requirements-test.txt`.

Six rounds of independent read-only plan review (`claude / Opus 5.5 / high` via
Herdr) reached `APPROVE` (0 BLOCKER, 0 HIGH, 0 MEDIUM) and settled the following
binding technical constraints:

| Decision / Finding | Binding rule applied in EPIC-016 |
| --- | --- |
| B1 / HIGH-1 / HIGH-B / HIGH-C / MEDIUM-1 / MEDIUM-2 | Replace regex-only layer checks with an additive three-tier guard: (1) serial `ginkgo --dry-run --json-report` across all `go list ./...` test-bearing packages (preserving `manual_references`/`manual_sc19` and legacy `func Test` / `controlled_ui_launcher_test.go` checks), (2) `go/parser` file-level `unit` DB isolation covering direct imports, same-package `*_test.go` DB-helper symbol references, DB-opening production entrypoints (`run`, `execute`, `service.OpenWriter`, unqualified `sqlite`/`foundation` `Open`/`New`/`Initialize`), and subprocess helpers (`cli`, `initProfile`, `testBinary`) with a closed 4-spec pre-DB allowlist (`context_refs_test.go:59/118/151`, `doctor_unit_test.go` [ex `doctor_test.go:110`]), and (3) `go list -test -deps` banning SQLite/foundation in `internal/application/...` and `internal/adapters/http/...` (excl. `http/auth/browser/cmd/fixture`). |
| B2 | No SQLite template DB cloning (`template_test_helper.go` rejected): cloning compromises `library_id`/`profile_id`/`owner_id`/`auth_epoch` uniqueness, `checkPrivate` `0600`/`Nlink==1`, and cross-profile guards. |
| B3 / M3 | `pytest-xdist` (`-p xdist -n N --dist worksteal`, keeping `PYTEST_DISABLE_PLUGIN_AUTOLOAD=1`, E2E only) with controller-side `conftest.py` hooks (`hasattr(config, "workerinput")`, `pytest_runtest_logstart`/`pytest_runtest_logreport`, `@pytest.hookimpl(optionalhook=True)` `pytest_xdist_node_collection_finished`), `PYTEST_XDIST_WORKER` env var (never `worker_id` fixture), shared builds in `tmp_path_factory.getbasetemp().parent` guarded by `filelock` + atomic rename + `.ready` sentinel covering `haeryong`, `f12`, `canonical_f12`, `cockpit_renderer_binary`, and controlled runner. |
| B4 / HIGH-2 | Relocated real-DB specs retain `Label("persistence")` through `TASK-016-05`; `TASK-016-03`/`04`/`05` each recalibrate `3×` Go and `.gaori/tester.yaml` budgets; `TASK-016-06` atomically folds `persistence` into `integration` alongside `Makefile`, `run_checks.py`, `test_orchestration.py`, `.gaori/tester.yaml`, `TESTING.md`, `pytest.ini`, `AGENTS.md`, and new `docs/testing/epic-016-verification-profile.md` (vp-7; vp-6 stays untouched). |
| B5 | Owner decision (option a): officially retire E2E natural wall-clock waits (`T00902` 122s+ sleep, `test_stage_c_unattended.py` deadline wait); deterministic `FakeClock` Go `unit`/`integration` tests own missed-run coalescing and deadline settlement; historical records (`scheduled-configuration.md`, `unattended-operation.md`) remain unmodified. |
| H1 / M-a | Consolidate four F12 imports into two parallel canonical F12 E2Es: (1) CLI resume + restart + search/references + export + `test_copies.py:214` replay parity + `populated()` owner records + `SIGKILL` interrupted backup + protected recovery equality (`HAERYONG_TASK005_WORKLOAD_REPORT`), and (2) streamed HTTP 3MiB checkpoint + restart preserving `"Canonical F12 through actual public HTTP"` (`HAERYONG_TASK004_WORKLOAD_REPORT`). |
| H2 / M-b / LOW-1 | Replace `record_testsuite_property` (`SC20`, `RF07-F12`, `SC16`) with controlled `write_json` (`O_EXCL`) reports (`HAERYONG_SC20_REPORT`, `HAERYONG_RF07_F12_REPORT`, `HAERYONG_SC16_REPORT`) wired in `tests/run_checks.py:559-564` and `TESTING.md:275-278`, avoiding xdist silent drops and xunit2 `-W error` failures. |
| H3 / HIGH-3 / HIGH-A / LOW-c..e | Disjoint per-worker port and 8-port renderer-pool bands below macOS ephemeral `49152` (Python `20000+offset+w*1000`, Go `34000+offset+(proc-1)*1000`, `HAERYONG_TEST_PORT_BAND_OFFSET` strictly in `{0, 4000, 8000}`, enforced `w < 4` & `GinkgoParallelProcess() <= 4`), covering all `port()`/`net.Listen(":0")` sites AND renderer pool configs/literals (`9281–9292`) across E2E (`test_cockpit.py`, `test_copies.py`, `test_stage_c_unattended.py`) and Go `--procs`, preserving unchanged production `--port` validation and restart port continuity. |
| H4 / M-e | Composable `app.Store`/`app.WriteTx` embedding fakes in `internal/application/storage/storagetest` (no monolithic 187-method fake DB). Relocate genuine real-DB/EXDEV/pin tests from `http/*` and `application/*` to `tests/integration/<domain>` (extracting private fixtures like `newHTTPFixture` without leaking production exports). Convert `cmd/haeryong/suite_test.go` to `SynchronizedBeforeSuite`/`SynchronizedAfterSuite`. |
| H5 | Restrict `nomination.go` optimization strictly to byte-for-byte output-identical per-card caching + additive envelope math, verified with a test-local copy of the original algorithm (`stored`, `projected`, `prompt`, `CardPayloadDigest` exact equality) after `go test -cpuprofile`. |
| M2 | Preserve `TESTING.md:169`: elapsed time is strictly informational and never an acceptance criterion. |
| 2026-12-08 owner amendment | Master banned all 6 external components (real SQLite DB, real `git` binaries, real OS subprocesses/binaries/signals, real disk FS/`TempDir`, real TCP/UDS sockets, real `time.Sleep`/`NewRealClock`) across BOTH `unit` and `integration` (mock/stub/fake only; `e2e` exclusively owns real external components), mandated pushing down to `unit` wherever possible, pushing down from `e2e` to `integration`/`unit` wherever possible, eliminating cross-layer purpose duplication, and enforcing all 6 bans permanently in `prepare` (`TASK-016-09`..`12`, followed by final gate `TASK-016-08`). |

## Ordered ownership and acceptance

The dependency chain is `EPIC-010 -> EPIC-013 -> EPIC-014 -> EPIC-016 -> EPIC-012 -> EPIC-015`.
Within `EPIC-016`, execute `Task01 -> Task02 -> Task03 -> Task04 -> Task05 -> Task06 -> Task07 -> Task09 -> Task10 -> Task11 -> Task12 -> Task08`.
Each linked Task owns its complete original observable assertion set; this map adds no second acceptance engine.

| Owner | Required outcome and canonical handoff | Original assertions |
| --- | --- | --- |
| [Task01](../tasks/EPIC-016/TASK-016-01.md) | Auto-generated baseline inventory (`ginkgo --dry-run` + `pytest --collect-only`), baseline stage/package timings, disposition audit ledger (`docs/testing/test-pyramid-audit.md`) covering every Go spec and Python E2E case, closed 4-spec pre-DB exception rationale, and `O_APPEND` / opt-in notes | T-016-01-01 through T-016-01-04 |
| [Task02](../tasks/EPIC-016/TASK-016-02.md) | `nomination.go` byte-identical optimization + reference equivalence spec; worker port and 8-port renderer-pool bands (`{0, 4000, 8000}`, `w < 4`); `cmd/haeryong` `SynchronizedBeforeSuite`/`SynchronizedAfterSuite`; `ginkgo --procs=N` + `pytest-xdist --dist worksteal` + controller `conftest.py` + `filelock` shared builds; `write_json` `SC20`/`RF07-F12`/`SC16` reports; `TESTING.md` & `test_orchestration.py` updates | T-016-02-01 through T-016-02-07 |
| [Task03](../tasks/EPIC-016/TASK-016-03.md) | Composable race-safe `internal/application/storage/storagetest` kit; migrate `internal/adapters/http/{auth,configuration,imports,renderer,source,v1}` to `integration`; split `http/auth/cockpit_test.go`; relocate real-DB/EXDEV HTTP specs (incl. `crossvolume_test.go` + `newHTTPFixture`) to `tests/integration/http/` retaining `Label("persistence")`; recalibrate `3×` `test-int` budget | T-016-03-01 through T-016-03-05 |
| [Task04](../tasks/EPIC-016/TASK-016-04.md) | Rebalance `cmd/haeryong`, `localcontrol`, and `client`; move in-process CLI/flag/journal/retry specs to loopback `httptest` `integration`; split all mixed allowlist files (`source_cli_receipts_test.go`, `launchd_darwin_test.go`, `doctor_test.go` + any dry-run matches); retain genuine process/lock specs with `Label("persistence")`; recalibrate `3×` `test-int` budget | T-016-04-01 through T-016-04-04 |
| [Task05](../tasks/EPIC-016/TASK-016-05.md) | Rebalance `internal/application/{auth,origins,import,query,source}` into Fake-backed `unit`; split the 5 mixed files (`questions`, `references`, `ledger`, `lifecycle`, `review`); relocate genuine SQLite/concurrency/crash/JSON-ledger specs to `internal/adapters/sqlite` or `tests/integration/{application,origins,...}` retaining `Label("persistence")`; label the `3` unlabeled `freshness_test.go:444/:582` entries; deduplicate `sqlite`/`foundation`/`tests/integration/*`; recalibrate `3×` `test-unit` budget | T-016-05-01 through T-016-05-05 |
| [Task06](../tasks/EPIC-016/TASK-016-06.md) | Atomic `persistence -> integration` fold across every leaf and `Describe`-level label; enable 3-tier structural guards preserving legacy `func Test`/`controlled_ui_launcher_test.go`; atomically update `Makefile`, `run_checks.py` (`3×` `integration` budget), `test_orchestration.py`, `.gaori/tester.yaml`, `TESTING.md`, `pytest.ini`, `AGENTS.md`, and add `docs/testing/epic-016-verification-profile.md` (vp-7, preserving vp-6) | T-016-06-01 through T-016-06-06 |
| [Task07](../tasks/EPIC-016/TASK-016-07.md) | Slim `tests/e2e` to ~28–35 user happy-path and black-box-only cases keeping `-race` binary (verifying all propagated Section 7.1 & Section 9.4 prerequisites before deletion); two parallel canonical F12 E2Es preserving `TASK004`/`TASK005`/`populated()`/replay parity; retire wall-clock sleeps per 2026-12-05 amendment; grep-clean active normative docs for deleted/renamed E2E references | T-016-07-01 through T-016-07-05 |
| [Task09](../tasks/EPIC-016/TASK-016-09.md) | Record 2026-12-08 amendment; build offline `internal/testutil/{sqlmock,memfs,fakeexec,memnet}` and thin zero-behavior-change DI seams across `sqlite`, `foundation`, `gitreader`, `ai/codex`, `cockpit`, `client`, `contentstore`, `content/staging` | T-016-09-01 through T-016-09-03 |
| [Task10](../tasks/EPIC-016/TASK-016-10.md) | Eliminate all 6 external components from `tests/integration/*`; push single-unit logic to `unit`, keep multi-component internal wiring as pure in-memory `integration`, remove cross-layer duplicates | T-016-10-01 through T-016-10-03 |
| [Task11](../tasks/EPIC-016/TASK-016-11.md) | Eliminate all 6 external components from `internal/adapters/*`, `internal/application/*`, and `cmd/haeryong` via `sqlmock`/`memfs`/`fakeexec`/`memnet`/`ResponseRecorder`/`FakeClock`, pushing single-unit logic to `unit` and removing duplicates | T-016-11-01 through T-016-11-03 |
| [Task12](../tasks/EPIC-016/TASK-016-12.md) | Re-audit `tests/e2e` for lower-layer pushdown & zero purpose duplication; upgrade `prepare` permanent guards (`checklayers` + `run_checks.py`) to enforce all 6 external-component bans across both `unit` and `integration` | T-016-12-01 through T-016-12-03 |
| [Task08](../tasks/EPIC-016/TASK-016-08.md) | Run full 4-stage race-enabled `make test` and `make test KEEP_GOING=1` (2× consecutive parallel stability); recalibrate final `3×` budgets in `run_checks.py` and `.gaori/tester.yaml`; publish `docs/testing/epic-016-test-pyramid-gate.md`; sync `TESTING.md`, `traceability.md`, `AGENTS.md`, `roadmap.md`, `EPIC-016.md`, `MANIFEST.md`; pass `validate_docs.py` and close `EPIC-016` | T-016-08-01 through T-016-08-05 |
| [Epic exit](../epics/EPIC-016.md#exit-gate) | All 12 Tasks `done`, independent assessment, actual Master overall acceptance before closeout | Epic assembled goal and exit |

## Baseline audit gaps propagated from TASK-016-01

Every concrete `HEAD` gap or structural defect identified in [test-pyramid-audit.md](../testing/test-pyramid-audit.md) (Sections 1, 6, 7.1, 9.4) is bound to an explicit pre-deletion owner below (`docs/execution-protocol.md`):

| Propagated audit item | Owning Task | Required resolution before downstream handoff / E2E deletion |
| --- | --- | --- |
| HTTP/cockpit/renderer Section 7.1 `HEAD` gaps | `TASK-016-03` | Cover shell CSP/`@vite`/JS `Content-Type` headers, `/health/live`, `POST /api/v1/render-delivery/principal-end` TCP bearer `403`/headers, cockpit `shell_origins` `403`, dual live `hyr_view_*` cookies `403`, bidirectional `socket-first`/`TCP-first` same-key `201` replay / `409 OPERATION_CONFLICT`, and raw `Aquarium-Shell-Origin` header `400` (`/evil` suffix & duplicate values) in Go `integration` |
| CLI & client-transfer Section 7.1 `HEAD` gaps | `TASK-016-04` | Cover `init`/`daemon run` preconditions, `!endpoint.json` after port collision & subsequent `haeryong status`, flags `args0`/`args3..7`, CLI `--port` parsing & warning, `auth pair`/`init --endpoint`, `service` preconditions, bare `auth grant`, `auth sessions`/`connect`, `import`/`scan`/`config plan` response loss, `retained_manifest_prefix` CLI exit `4`/journal/`404`, new `internal/application/transfer` `base_version_id` capture, `uploads --unadopted`, and `revisit show` |
| `origins` TempDir ledger relocation, `freshness_test.go` unlabeled rows, & scan gap | `TASK-016-05` | Relocate `internal/application/origins/ledger_test.go`'s `25` TempDir JSON-ledger specs to `tests/integration/origins/` (`Label("persistence")` through `TASK-016-05`); label the `3` unlabeled `DescribeTable` entries at `freshness_test.go:444` (`:582`) `Label("persistence")`; cover `test_scans.py:432` full-scope AI-enabled/absent-provider composition |
| Pre-deletion E2E case-by-case gate & `AQUARIUM_CONTEXT` env scrub | `TASK-016-07` | Verify every Section 7.1 `TASK-016-03..05` closure AND every non-Section-7.1 replacement case-by-case before deleting any E2E node; add black-box subprocess `AQUARIUM_CONTEXT` ambient scrubbing assertion (Section 9.4) |

## Cross-task entry and safety boundaries

1. **Zero silent coverage drops**: before any test is deleted or demoted in Tasks 03–07, its replacement spec or verified duplicate counterpart must already exist, run, and be cross-referenced in `docs/testing/test-pyramid-audit.md`.
2. **Intermediate green-gate invariant**: Tasks 03–05 keep relocated real-DB specs labeled `persistence` and recalibrate `3×` Go and Gaori budgets upon each Task's completion so `make test` remains green across every intermediate commit. Only Task06 folds `persistence` into `integration` atomically.
3. **Preservation of historical evidence**: do not rewrite historical task evidence docs (`docs/testing/*.md`, including `scheduled-configuration.md`, `unattended-operation.md`, and `epic-harmony-verification-profile.md` vp-6) to match post-`EPIC-016` layouts; add new records (`test-pyramid-audit.md`, `epic-016-verification-profile.md`, `epic-016-test-pyramid-gate.md`) and update only active normative docs (`TESTING.md`, `AGENTS.md`, `pytest.ini`, `traceability.md`).
4. **No production contract regression**: `EPIC-016` changes no HTTP route, CLI flag/exit code, SQLite schema revision, `CardPayloadDigest`, or `--port` validation (`1024–65535`). Under Master's approved bounded `EPIC-016` code/test/doc remediation envelope, two narrowly scoped production Go changes are permitted in `TASK-016-02`: (a) `internal/application/scan/nomination.go` internal caching/additive sizing gated by a strict byte-for-byte reference equivalence test (`T-016-02-01`), and (b) `internal/adapters/localcontrol/copies.go`'s `SetWriteDeadline(time.Time{})` call—clearing the 5-second server control-handshake write timeout (analogous to `authoring.go:74` and `control.go:157`, plus explicit `!errors.Is(err, http.ErrNotSupported)` tolerance for `httptest.ResponseRecorder` unit-test harnesses) so concurrent 4-worker E2E backup/copy submissions honor `CopyCall`'s 30-second client timeout and `r.Context()` cancellation, covered by `deadline_test.go`.
5. **Scoped authorization**: `make test-deps` (installing `pytest-xdist` and `filelock` into `.venv`), test runs, staging, commits, and pushes each retain their normal repository authorization. This registration grants none of them.

## Implementation choices left to owning Tasks

| Choice | Owner |
| --- | --- |
| Exact internal helper structure and sub-slice decomposition of `internal/application/storage/storagetest` | Task03 |
| Exact package layout of relocated real-DB suites under `tests/integration/{http,application,...}` | Task03 / Task05 |
| Exact placement of the shared Go worker-band port allocator helper (e.g. `internal/testutil/portband` or package-local) | Task02 |
| Whether Guard 2's `go/parser` AST check runs via a tiny Go tool under `tests/tools/` invoked by `run_checks.py` | Task06 |
| Exact final count (~28–35) and file consolidation inside `tests/e2e/` once every audit-ledger row is accounted for | Task07 |

## Verification and downstream handoff

- Every documentation change runs `python3 -B docs/testing/validate_docs.py --manifest > docs/MANIFEST.md` followed by `python3 -B docs/testing/validate_docs.py`.
- Downstream consumer [EPIC-012](../epics/EPIC-012.md) (`TASK-012-01`) and [EPIC-015](../epics/EPIC-015.md) inherit the restructured 4-stage gate (`prepare`, `unit`, `integration`, `e2e`) and three-tier structural guard after `EPIC-016` closes.

## Closeout lifecycle

Keep this dossier current during member delivery. At final `EPIC-016` closeout,
promote durable test-architecture ownership and handoff facts into
[EPIC-016](../epics/EPIC-016.md) (`Canonical Outcomes`) and [TESTING.md](../../TESTING.md),
inventory all canonical consumer references, and retire this dossier only after
actual Master overall acceptance. This registration does not retire the dossier.
