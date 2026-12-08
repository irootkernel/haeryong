# EPIC-016 verification profile — vp-7

Applies to the restructured four-stage headless verification contract delivered
in [TASK-016-06](../tasks/EPIC-016/TASK-016-06.md) ([EPIC-016](../epics/EPIC-016.md))
and downstream Epics (`EPIC-012`, `EPIC-015`). [TESTING.md](../../TESTING.md)
remains the root command authority. Historical
[epic-harmony-verification-profile.md](epic-harmony-verification-profile.md)
(`vp-6`) stays preserved untouched for historical `EPIC-005` through `EPIC-014`
evidence records. This profile defines verification selection and structural
guard contracts, not a passing execution or acceptance claim.

```yaml
verification_profile:
  revision: vp-7
  supersedes_for_new_work: vp-6
  historical_preserved: docs/testing/epic-harmony-verification-profile.md
  tests:
    prepare: make test-prepare KEEP_GOING=1
    unit: make test-unit KEEP_GOING=1
    integration: make test-int KEEP_GOING=1
    e2e: make test-e2e KEEP_GOING=1
    aggregate: make test KEEP_GOING=1
    frontend: .venv/bin/python -B frontend/check_build.py
    desktop: >-
      sh -c 'export GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off; go -C desktop test -race -count=1 ./...; t=$?; go -C desktop vet ./...; v=$?; echo "desktop test exit=$t vet exit=$v"; [ $t -eq 0 ] && [ $v -eq 0 ]'
    completion_suite: [aggregate, frontend, desktop]
    document_checks: python3 -B docs/testing/validate_docs.py
    default_environment: >-
      Native Darwin ARM64 host (or Linux ARM64 where supported); exact go.mod
      toolchain (go1.27.1), GOTOOLCHAIN=local, GOPROXY=off, GOSUMDB=off,
      GOFLAGS=-mod=readonly. Prepared .venv Python (pytest>=9.1.1, PyYAML>=6.0.3,
      pytest-xdist>=3.6.0, filelock>=3.16.0). Root handlers set native
      GOOS/GOARCH, CGO_ENABLED=1, disable ambient pytest plugins
      (PYTEST_DISABLE_PLUGIN_AUTOLOAD=1), reject PYTEST_ADDOPTS, isolate
      bounded parallel workers (max(1, min(4, cpu))) across disjoint port and
      8-port renderer-pool bands (HAERYONG_TEST_PORT_BAND_OFFSET in
      {0, 4000, 8000}), and use private physical-path profiles/artifacts. No
      gate installs or downloads dependencies.
    keep_going: >-
      KEEP_GOING=1 runs the four canonical root stages (prepare, unit,
      integration, e2e) serially once even under make -j, without hiding
      failures. Leaf --keep-going omits pytest -x, adds Ginkgo --keep-going,
      attempts Python after a Go failure, and runs independent prepare checks
      after failure. Formatting checks gofmt -l without rewriting in keep-going
      mode; default fail-fast prepare still applies gofmt -w. Leaf control exits
      remain 0 success, 1 completed check failure, 2 fatal setup, and
      128+signal cancellation; raw child outcomes remain in private status JSON.
    structural_guards_in_prepare:
      legacy_test_ban: >-
        No legacy func Test entrypoints outside suite_test.go, preserving only
        the exact cmd/haeryong/controlled_ui_launcher_test.go
        (//go:build haeryong_controlled_ui) two-entrypoint exception.
      guard_1_dry_run_labels: >-
        Serial go tool ginkgo --dry-run --json-report across every test-bearing
        package in go list ./...; every spec's combined leaf and container
        label set must be strictly one of {unit}, {integration},
        {manual_references}, or {manual_sc19}, with zero persistence labels and
        zero unlabeled or multi-layer specs.
      guard_2_ast_unit_isolation: >-
        go/parser AST inspection (tests/tools/checklayers) permanently enforcing
        all six external-component bans across EVERY default-build *_test.go
        file in cmd/, internal/, and tests/ (both Label("unit") and
        Label("integration"), plus non-test helper files under
        internal/application/storage/storagetest and
        internal/testutil/{sqlmock,memfs,fakeexec,memnet} and same-package test
        helpers, with zero allowlisted real-DB/FS/exec/socket/sleep leaks;
        obsolete 4-spec pre-DB allowlist removed): (1) real SQLite DB
        (modernc.org/sqlite import, blank sqlite/foundation imports,
        database/sql.Open, sqlite.{Open,New,Initialize} and
        foundation.{Open,New,Initialize} or unqualified same-package
        Open/New/Initialize, and qualified/dot-imported
        service.{OpenWriter,OpenRecoveryWriter}),
        (2) real git/OS subprocesses (os/exec import, exec.Command/CommandContext,
        os.StartProcess, syscall.{ForkExec,Exec}, testBinary, startDaemon,
        initProfile, cliTimeout),
        (3) real OS signals/file locks (syscall.{SIGKILL,SIGTERM,Kill,Flock},
        golang.org/x/sys/unix.{Kill,Flock}, os.FindProcess), (4) real OS disk
        filesystem (io/ioutil import, .TempDir(), os disk FS calls
        MkdirTemp..Readlink, filepath.{Walk,WalkDir,Glob,EvalSymlinks}),
        (5) real OS network sockets (net.{Listen*,Dial*,ListenConfig,Dialer},
        crypto/tls.{Listen,Dial*}, net/http.ListenAndServe*,
        httptest.{NewServer,NewTLSServer,NewUnstartedServer}, and default-build
        imports of internal/testutil/portband outside portband itself),
        and (6) real wall-clock waits (time.Sleep, retention.NewRealClock or
        unqualified NewRealClock in package retention), plus cross-file
        same-package tainted-helper propagation. Excludes only files strictly
        gated by the five approved opt-in build tags (evaluating darwin, linux,
        arm64, amd64, unix, cgo, race, gc, osusergo, and go1.N truthfully so
        tags like haeryong_provider_live || race or || go1.21 are never exempt),
        internal/adapters/http/auth/browser/cmd/fixture/*, and
        tests/tools/checklayers/*_test.go; repo-wide Ginkgo Label(...) literal
        and allowed-set validation still runs on ALL *_test.go files including
        build-tagged files.
      guard_3_upper_layer_deps: >-
        go list -test -deps across ./internal/application/... and
        ./internal/adapters/http/... (excluding
        internal/adapters/http/auth/browser/cmd/fixture) must contain zero
        modernc.org/sqlite, internal/adapters/sqlite, or
        internal/adapters/foundation transitive dependencies and zero direct
        os/exec test imports (TestImports/XTestImports), plus a production
        dependency guard (go list -f across ./cmd/... and ./internal/...
        excluding ./internal/testutil/...) verifying zero non-test production
        packages import internal/testutil/..., kept strictly separate from
        prepare's production net/http and database/sql dependency boundary.
    layer_policy: >-
      Lowest-sufficient-layer placement per Master's 2026-12-07 clarification
      and 2026-12-08 amendment: all default-build Go unit and integration tests
      run 100% pure in-memory (storagetest/sqlmock/memfs/fakeexec/memnet/FakeClock,
      zero real external components enforced permanently by prepare Guards 2 and
      3), with unit covering single-component/domain/application invariants and
      integration covering multi-component internal wiring and adapter/SQL/wire
      contracts; four repository meta-tooling Python self-test files
      (tests/unit/test_orchestration.py, tests/unit/test_purpose_authoring_corpus.py
      [tmp_path disk I/O only, zero subprocess/socket/DB],
      docs/testing/test_validate_docs.py, and the opt-in cross-repo Gul parity
      check in tests/contracts/test_cockpit_contract.py) hold Master's narrow
      2026-12-08 tooling self-test exemption; e2e exclusively owns real external
      components
      for product tests (real SQLite DB, real git/OS subprocesses/signals, real
      disk FS, real loopback sockets, and real wall-clock operations) for
      end-to-end user happy paths and black-box-only invariants unprovable in
      lower layers. Separate persistence stage is retired; race detection
      (--race / go build -race) stays mandatory across Go unit, Go integration,
      and the E2E binary.
    delta_gate:
      always: [root formatting check without rewrite, Python syntax, three-tier structural guards + legacy func Test check, docs validation, contract digests, go mod verify, go vet ./..., production domain/application boundary, four headless cross-builds]
      changed_code: >-
        Identify every changed file's direct and transitive consumers from
        imports, wire operations, shared fixtures, and layer/driver selections.
        Run affected unit/integration/e2e suites plus required completion gates
        on the frozen candidate before closeout.
  verification_authorities: [Makefile, tests/run_checks.py, tests/tools/checklayers/main.go, conftest.py, tests/unit/test_orchestration.py, .gaori/tester.yaml, TESTING.md, pytest.ini, frontend/check_build.py]
  shared_test_resources:
    worktree: One root stage or aggregate per checkout; concurrent runs across distinct checkouts must use disjoint HAERYONG_TEST_PORT_BAND_OFFSET values in {0, 4000, 8000}.
    artifacts: Private per-execution physical paths; preserve pre-existing roots and clean only owned scratch artifacts.
  normative_docs: [docs/decisions.md, docs/requirements.md, docs/architecture.md, docs/data-model.md, docs/execution-protocol.md, docs/contracts, docs/testing/contract-cases.md, docs/testing/acceptance-catalog.md, docs/testing/knowledge-quality.md, docs/testing/test-pyramid-audit.md, docs/epics, docs/tasks, docs/MANIFEST.md, TESTING.md, AGENTS.md]
  timing_policy: >-
    Every Go, pytest, and Gaori timeout is a hang guard calibrated to roughly
    3x the slowest observed passing duration under load. Elapsed wall-clock
    time is recorded strictly as an informational engineering metric per
    TESTING.md and is never an acceptance criterion.
  known_limits: [physical devices and live AI providers are excluded from headless make test, native Wails and browser campaigns keep separate explicit drivers, AMD64 cross-builds are compile-only evidence]
```
