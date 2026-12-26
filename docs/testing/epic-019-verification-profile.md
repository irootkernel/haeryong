# EPIC-019 verification profile — vp-8

Applies to the two-pipeline verification contract (`make test` and
`make test-deploy`) and file-level `1-B` local-SQLite `integration` boundary
delivered in [EPIC-019](../epics/EPIC-019.md) (`TASK-019-01`, `TASK-019-05`,
`TASK-019-02`, `TASK-019-03`, `TASK-019-04`, and `TASK-019-06`), governing
`EPIC-019` and downstream Epics ([EPIC-012](../epics/EPIC-012.md),
[EPIC-015](../epics/EPIC-015.md)) and future version Releases.
[TESTING.md](../../TESTING.md) remains the root command authority. Historical
[epic-harmony-verification-profile.md](epic-harmony-verification-profile.md)
(`vp-6`, preserved for `EPIC-005` through `EPIC-014` records) and
[epic-016-verification-profile.md](epic-016-verification-profile.md)
(`vp-7`, preserved for `EPIC-016` through `EPIC-018` records) remain untouched.
This profile defines verification selection, structural guard contracts, and
anti-erosion gate requirements; it is not a passing execution or acceptance
claim.

```yaml
verification_profile:
  revision: vp-8
  supersedes_for_new_work: vp-7
  historical_preserved:
    - docs/testing/epic-harmony-verification-profile.md
    - docs/testing/epic-016-verification-profile.md
  tests:
    prepare: make test-prepare KEEP_GOING=1
    unit: make test-unit KEEP_GOING=1
    integration: make test-int KEEP_GOING=1
    e2e: make test-e2e KEEP_GOING=1
    e2e_system: make test-e2e-system KEEP_GOING=1
    e2e_ui: make test-e2e-ui KEEP_GOING=1
    aggregate: make test KEEP_GOING=1
    deploy: make test-deploy KEEP_GOING=1
    forbidden_targets: [test-offline]
    frontend: .venv/bin/python -B frontend/check_build.py
    desktop: >-
      sh -c 'export GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off; go -C desktop test -race -count=1 ./...; t=$?; go -C desktop vet ./...; v=$?; echo "desktop test exit=$t vet exit=$v"; [ $t -eq 0 ] && [ $v -eq 0 ]'
    completion_suite_task: [aggregate]
    completion_suite_epic_and_release: [aggregate, deploy] # frontend & desktop remain separate non-headless suites outside vp-8
    document_checks: python3 -B docs/testing/validate_docs.py
    default_environment: >-
      Native Darwin ARM64 host (or Linux ARM64 where supported); exact go.mod
      toolchain (go1.27.1), GOTOOLCHAIN=local, GOPROXY=off, GOSUMDB=off,
      GOFLAGS=-mod=readonly. Prepared .venv Python (pytest>=9.1.1, PyYAML>=6.0.3,
      pytest-xdist>=3.6.0, filelock>=3.16.0). Root handlers set native
      GOOS/GOARCH, CGO_ENABLED=1, disable ambient pytest plugins
      (PYTEST_DISABLE_PLUGIN_AUTOLOAD=1), reject PYTEST_ADDOPTS and
      HAERYONG_E2E_BIN_DIR, isolate bounded parallel workers
      (max(1, min(4, cpu))) across disjoint port and 8-port renderer-pool bands
      (HAERYONG_TEST_PORT_BAND_OFFSET in {0, 4000, 8000}), and use private
      physical-path profiles/artifacts. No gate installs or downloads
      dependencies.
    keep_going: >-
      KEEP_GOING=1 runs the active pipeline's stages serially once even under
      make -j, without hiding failures: prepare -> unit -> int -> e2e for
      make test; deploy-prepare -> deploy-unit -> deploy-int -> deploy-e2e for
      make test-deploy. Leaf --keep-going omits pytest -x, adds Ginkgo
      --keep-going, attempts Python after a Go failure, and runs independent
      prepare checks after failure. Formatting checks gofmt -l without rewriting
      in keep-going mode; default fail-fast prepare still applies gofmt -w.
      Leaf control exits remain 0 success, 1 completed check failure, 2 fatal
      setup, and 128+signal cancellation; raw child outcomes remain in private
      .status.json, and non-zero child exits plus bounded output tails are
      never masked when .status.json writes fail.
  two_pipeline_cadence:
    axis: >-
      Fast essential !deploy verification (make test) vs. heavy, soak,
      multi-era migration, and full real-browser deploy verification
      (make test-deploy). offline/online is NOT the split axis, and there is
      zero test-offline target anywhere in Makefile, tests/run_checks.py,
      .gaori/tester.yaml, or documentation.
    routine_pipeline:
      command: make test
      cadence: Routine local development, pre-commit checks, and per-Task common gates.
      stages: [test-prepare, test-unit, test-int, test-e2e (test-e2e-system -> test-e2e-ui)]
      stage_dirs: [prepare, unit, int, e2e, e2e-system, e2e-ui]
      selection: >-
        test-prepare runs formatting, Python syntax, Guard 1/2/3 + checklayers
        self-tests, real docs/ validation (validate_docs.py), contract digests,
        go mod verify, go vet ./..., production domain/application import
        boundaries, and all four Darwin/Linux ARM64/AMD64 CGO_ENABLED=0 Go
        cross-builds. test-unit runs Ginkgo (unit && !deploy) and pytest
        (tests/unit + synthetic docs/testing/test_validate_docs.py -m "not
        deploy"). test-int runs Ginkgo (integration && !deploy, including 1-B
        local-SQLite/TempDir integration repositories) and pytest
        (tests/contracts -m "not deploy"). test-e2e builds -race haeryong and
        f12 once into e2e/bin (shared via HAERYONG_E2E_BIN_DIR with
        HAERYONG_REQUIRED_TEST_STAGE="e2e") and runs e2e-system
        ("e2e_system and not deploy", xdist) followed by e2e-ui
        ("e2e_ui and not deploy", xdist).
    deploy_pipeline:
      command: make test-deploy
      cadence: >-
        Mandatory blocking gate at every Epic/Initiative closeout
        ($aquarium:epic-validator, Epic Exit Gate) and every version Release
        ($aquarium:release-handler, $aquarium:release-qa).
      stages: [deploy-prepare, deploy-unit, deploy-int, deploy-e2e (deploy-e2e-system -> deploy-e2e-ui)]
      stage_dirs: [deploy, deploy-prepare, deploy-unit, deploy-int, deploy-e2e, deploy-e2e-system, deploy-e2e-ui]
      selection: >-
        Checks playwright-cli availability up front in default `make test-deploy`
        (under `KEEP_GOING=1`, checked inside `deploy-e2e`; fails fast if missing).
        Runs deploy-prepare (reusing the full
        prepare contract including 4-OS/arch Go cross-builds and Guard 1
        dry-run report), deploy-unit (unit && deploy; clean 0 enrolled status
        when empty), deploy-int (integration && deploy, including populated
        multi-era rev 1 -> rev 31 SQLite migration soak), and deploy-e2e
        building -race haeryong and f12 once into deploy-e2e/bin for serial
        deploy-e2e-system ("e2e_system and deploy", no xdist) followed by
        deploy-e2e-ui ("e2e_ui and deploy" with allow_empty=True, offline
        desktop/readerfacade -race, and -race check_cockpit_renderer.py).
      required_artifacts:
        - f12.json
        - f12-http.json
        - sc20.json
        - rf07-f12.json
        - sc16.json
        - desktop/readerfacade (-race)
        - internal/adapters/http/auth/browser/check_cockpit_renderer.py (--race, receipt passed=true)
      hard_report_check: >-
        tests/run_checks.py verify_deploy_system_reports hard-fails (exit 1)
        unless all five required deploy-e2e-system workload JSON files exist as
        non-symlink regular files containing non-empty valid JSON payloads
        inside deploy-e2e-system's work directory.
      disjointness: >-
        make test and make test-deploy use disjoint stage subdirectories under
        HAERYONG_TEST_RUN_ROOT so consecutive runs sharing one root never
        collide, and the union of !deploy and deploy selections covers 100% of
        automated enrolled tests (excluding opt-in manual_* specs) with empty
        intersection.
  structural_guards_in_prepare:
    legacy_test_ban: >-
      No legacy func Test entrypoints outside suite_test.go, preserving only
      cmd/haeryong/controlled_ui_launcher_test.go (//go:build
      haeryong_controlled_ui, exact TestTask06ControlledUILauncher and
      TestTask09BudgetControlledUILauncher) and
      tests/tools/checklayers/main_test.go.
    guard_1_dry_run_labels: >-
      Serial go tool ginkgo --dry-run --json-report across every test-bearing
      package in go list ./... (excluding tests/tools/checklayers). Every
      spec's combined leaf and container label set must contain exactly one
      primary label in {unit, integration, manual_references, manual_sc19,
      manual_provider_live, manual_provider_replay} plus at most one optional
      "deploy" modifier (forbidden on manual_* labels), with zero "persistence"
      labels and zero unlabeled or multi-primary specs. Go package selection
      must agree identically with dry-run resolved labels.
    provider_manual_label_guard: >-
      _validate_provider_build_tag_labels in tests/run_checks.py enforces
      build-tag-to-label pairing so all four build-tagged provider files
      (//go:build haeryong_provider_live -> Label("manual_provider_live");
      //go:build haeryong_provider_replay -> Label("manual_provider_replay"))
      carry literal manual_provider_* labels, zero unit/integration/deploy
      labels, and are excluded from automated make test and make test-deploy
      100%-execution accounting; checkAllGinkgoLabels in
      tests/tools/checklayers checks label validity on all *_test.go files
      without inspecting build tags.
    guard_2_ast_external_isolation: >-
      go/parser AST inspection (tests/tools/checklayers, self-tested in
      prepare via layers-ast-tests running go test -race -count=1
      ./tests/tools/checklayers) enforces six external-component bans across
      default-build *_test.go files in cmd/, internal/, and tests/ plus
      non-test helper files under internal/application/storage/storagetest and
      internal/testutil/{sqlmock,memfs,fakeexec,memnet} (with same-package
      tainted-helper propagation):
      Ban 1 (real-db): modernc.org/sqlite, blank sqlite/foundation imports,
      database/sql.Open, sqlite/foundation {Open,New,Initialize};
      Ban 2 (real-exec): os/exec, exec.{Command,CommandContext},
      os.StartProcess, syscall.{ForkExec,Exec}, testBinary, startDaemon,
      initProfile, cliTimeout;
      Ban 3 (real-signal-lock): syscall.{SIGKILL,SIGTERM,Kill,Flock},
      golang.org/x/sys/unix.{Kill,Flock}, os.FindProcess, and qualified or
      dot-imported service.{OpenWriter,OpenRecoveryWriter};
      Ban 4 (real-fs): io/ioutil, .TempDir(), os disk FS calls
      (MkdirTemp..Readlink), filepath.{Walk,WalkDir,Glob,EvalSymlinks};
      Ban 5 (real-net): net.{Listen*,Dial*,ListenConfig,Dialer},
      crypto/tls.{Listen,Dial*}, net/http.ListenAndServe*,
      httptest.{NewServer,NewTLSServer,NewUnstartedServer}, and
      internal/testutil/portband outside portband itself;
      Ban 6 (real-clock): time.Sleep and retention.NewRealClock.
      Ban 2, Ban 3, Ban 5, and Ban 6 apply with ZERO exceptions across 100% of
      default-build unit and integration files. File-level 1-B relief applies
      ONLY to Ban 1 (real-db) and Ban 4 (real-fs) in *_test.go files
      (excluding suite_test.go) that carry ZERO Label("unit") specs (checked
      both by AST literals and -dryrun Ginkgo cross-file unit-label discovery)
      within the closed 1-B package list: internal/adapters/sqlite,
      internal/adapters/foundation, internal/adapters/clientstate,
      internal/adapters/content/staging, and tests/integration/... .
      Shared-setup checks still forbid Ban 1/4 inside init(), BeforeSuite,
      AfterSuite, and BeforeEach/JustBeforeEach/AfterEach/JustAfterEach outside
      a Label("integration") container even inside 1-B files.
      Excludes only files strictly gated by the five approved opt-in build
      tags (haeryong_provider_live, haeryong_provider_replay,
      haeryong_controlled_ui, manual_references, manual_sc19),
      internal/adapters/http/auth/browser/cmd/fixture/*, and
      tests/tools/checklayers/*_test.go; repo-wide Ginkgo Label(...) checks
      still scan all *_test.go files including build-tagged files.
    guard_3_upper_layer_deps: >-
      go list -test -deps across ./internal/application/... and
      ./internal/adapters/http/... (excluding
      internal/adapters/http/auth/browser/cmd/fixture) must contain zero
      modernc.org/sqlite, internal/adapters/sqlite, or
      internal/adapters/foundation transitive dependencies and zero direct
      os/exec test imports (TestImports/XTestImports), in both default and
      haeryong_provider_live tag passes. Production dependency guard
      (go list -f across ./cmd/... and ./internal/... excluding
      ./internal/testutil/...) verifies zero non-test production packages
      import internal/testutil/..., kept strictly separate from prepare's
      production domain/application boundary (no database/sql, net/http,
      modernc.org/sqlite, internal/adapters/*, or github.com/wailsapp/*).
    docs_and_contracts: >-
      Real docs/ integrity is verified in test-prepare via
      python3 -B docs/testing/validate_docs.py alongside
      tests/contracts/manifest.json exact byte/SHA-256 checks.
      docs/testing/test_validate_docs.py runs in test-unit strictly against
      minimal synthetic Markdown fixtures.
  layer_policy: >-
    Zero-network, zero-subprocess, zero-signal-lock, zero-real-clock rule
    (Ban 2/3/5/6) across 100% of unit and integration (int). Pure in-memory
    isolation (Ban 1..6) for all unit specs and upper-layer int packages
    (internal/application/..., internal/adapters/http/..., cmd/haeryong, and
    non-storage adapters). File-level 1-B local-SQLite/TempDir allowance in
    Label("integration")-only files inside internal/adapters/sqlite,
    internal/adapters/foundation, internal/adapters/clientstate,
    internal/adapters/content/staging, and tests/integration/... . Python
    meta-tooling self-tests run in tests/unit and
    docs/testing/test_validate_docs.py (synthetic fixtures only). Real
    external components (TCP/UDS sockets, live daemon profiles, real binaries,
    OS signals, real git, real browser) belong exclusively to e2e and
    deploy-e2e. Race detection (--race / go build -race) stays mandatory across
    Go unit, Go integration, the E2E binaries, desktop/readerfacade (-race),
    and check_cockpit_renderer.py (--race).
  failure_artifacts: >-
    On E2E setup, call, or teardown failure, tests/e2e/conftest.py retains
    tmp_path (under case/), 0600-mode daemon logs (stdout size-capped; stderr
    unbounded append), and
    registered external profile directories (under profiles/), skipping Unix
    sockets, inside a 0700-permissioned directory at
    HAERYONG_TEST_STAGE_DIR/failures/<sanitized-node-hash> (falling back to
    UID-owned 0700 <tempdir>/haeryong-e2e-failures-<uid> when unset), printing
    only the retained path without dumping secrets. If copy or directory
    creation fails, 0700-protected original directories are preserved in place.
    Passing E2E tests delete their tmp_path and registered scratch directories.
    Retained failures/ directories may hold credential-bearing disposable
    profiles and are excluded from CI uploads.
  verification_authorities:
    - Makefile
    - tests/run_checks.py
    - tests/tools/checklayers/main.go
    - tests/tools/checklayers/main_test.go
    - tests/e2e/conftest.py
    - conftest.py
    - tests/unit/test_orchestration.py
    - docs/testing/test_validate_docs.py
    - .gaori/tester.yaml
    - .github/workflows/headless.yml
    - TESTING.md
    - pytest.ini
    - frontend/check_build.py
  shared_test_resources:
    worktree: One root stage or aggregate per checkout; concurrent runs across distinct checkouts must use disjoint HAERYONG_TEST_PORT_BAND_OFFSET values in {0, 4000, 8000}.
    artifacts: Private per-execution physical paths; disjoint !deploy and deploy stage directories under HAERYONG_TEST_RUN_ROOT. Preserve pre-existing roots and clean only owned scratch artifacts.
  normative_docs:
    - docs/decisions.md
    - docs/requirements.md
    - docs/architecture.md
    - docs/data-model.md
    - docs/execution-protocol.md
    - docs/contracts
    - docs/testing/contract-cases.md
    - docs/testing/acceptance-catalog.md
    - docs/testing/knowledge-quality.md
    - docs/testing/test-pyramid-audit.md
    - docs/templates/epic-gate.md
    - docs/operations/release-checklist.md
    - docs/epics
    - docs/tasks
    - docs/MANIFEST.md
    - TESTING.md
    - AGENTS.md
  timing_policy: >-
    Every Go, pytest, and Gaori timeout is a generous hang guard calibrated to
    roughly 3x the slowest observed passing duration under load. No
    quantitative latency assertion, max-seconds pass threshold, or percentage
    speedup gate exists in Makefile, run_checks.py, .gaori/tester.yaml, or Gate
    acceptance criteria (individual Go unit tests retain generous hang guards
    such as `< 20s` in internal/adapters/ai/codex/driver_test.go:355). Elapsed
    wall-clock time is recorded strictly as an informational engineering
    observation per TESTING.md and is never an acceptance criterion.
  known_limits:
    - physical devices and live AI providers are excluded from automated make test and make test-deploy (manual_provider_live / manual_provider_replay remain strictly opt-in)
    - legacy Wails Companion and trusted web UI browser drivers remain frozen/separate until EPIC-015 retires them (deploy-e2e-ui runs offline desktop/readerfacade -race and permanent opaque-sandbox check_cockpit_renderer.py --race)
    - AMD64 cross-builds in prepare/deploy-prepare are compile-only evidence
    - Linux ARM64 runtime verification requires a Linux ARM64 host
```

## Anti-erosion gate policy

`make test-deploy` is a blocking verification requirement, never an optional
suite:

1. **Epic exit gates (`docs/templates/epic-gate.md`, `EPIC-012`, `EPIC-015`):**
   Every Epic closeout and `$aquarium:epic-validator` assessment must record
   both a passing `make test` receipt and a passing `make test-deploy` receipt,
   citing all five verified deploy workload JSON reports (`f12.json`,
   `f12-http.json`, `sc20.json`, `rf07-f12.json`, `sc16.json`), offline
   `desktop/readerfacade` (`-race`, until `EPIC-015` retires Companion), and
   `-race` `check_cockpit_renderer.py` (permanent opaque-sandbox renderer).
2. **Release qualification (`docs/operations/release-checklist.md`):** Every
   version Release requires passing receipts for both `make test` and
   `make test-deploy` with those same verified deploy artifacts before sign-off.
3. **Hard runner enforcement (`tests/run_checks.py` and `.gaori/tester.yaml`):**
   `test-deploy` is registered as a first-class Gaori runner command, fails
   fast if `playwright-cli` is unavailable, and hard-exits `1` if any of the
   five required deploy workload JSON reports is missing, empty, or invalid.
4. **Historical preservation:** Earlier verification profiles (`vp-6` and
   `vp-7`) and all `EPIC-001` through `EPIC-018` gate records remain unmodified
   historical authorities for the revisions they qualified.
5. **`EPIC-015` migration contract (`TASK-015-01`):** Before any trusted web UI,
   Browser Connect pairing, `EPIC-017` exposure, or Companion surface is removed
   in `TASK-015-02`/`03`, the restated common test contract in
   [TESTING.md](../../TESTING.md#epic-015-restated-common-test-contract-task-015-01),
   the exhaustive inventory and deliberate-break proofs in
   [verification-migration.md](verification-migration.md), and the bound `R2-04`
   parity-for-retirement record in [gul-parity-record.md](gul-parity-record.md)
   govern which checks move, stay permanent (`check_cockpit_renderer.py --race`),
   or retire with a record.
