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
        go/parser AST inspection (tests/tools/checklayers) banning direct
        modernc.org/sqlite, internal/adapters/sqlite, and
        internal/adapters/foundation imports and sqlite.New/foundation.New calls
        in every Label("unit") *_test.go file; banning same-package *_test.go
        DB-helper symbol references (excluding production non-test files such as
        main.go:parse()) and unauthorized DB-opening/subprocess entrypoints
        (run, execute, service.OpenWriter, cli, cliTimeout, initProfile,
        startDaemon, testBinary, same-package subprocess wrappers, and
        unqualified sqlite/foundation Open/New/Initialize) in allowlist packages
        (cmd/haeryong, internal/adapters/sqlite, internal/adapters/foundation,
        internal/adapters/localcontrol), permitting only one registration per
        title in the closed 4-spec pre-DB allowlist in
        cmd/haeryong/context_refs_test.go (3 specs) and
        cmd/haeryong/doctor_unit_test.go (1 spec).
      guard_3_upper_layer_deps: >-
        go list -test -deps across ./internal/application/... and
        ./internal/adapters/http/... (excluding
        internal/adapters/http/auth/browser/cmd/fixture) must contain zero
        modernc.org/sqlite, internal/adapters/sqlite, or
        internal/adapters/foundation dependencies, kept strictly separate from
        prepare's production net/http and database/sql dependency boundary.
    layer_policy: >-
      Lowest-sufficient-layer placement per Master's 2026-12-07 owner
      clarification: cover invariants in unit whenever provable without real
      DB/filesystem/network/process boundaries, in integration for adapter/wire
      contracts and genuine SQLite/filesystem/crash-recovery contracts in
      allowlisted directories (internal/adapters/sqlite,
      internal/adapters/foundation, tests/integration/..., and genuine
      spawned-binary/daemon-lock files in cmd/haeryong), and in e2e only for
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
