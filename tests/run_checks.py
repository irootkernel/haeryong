#!/usr/bin/env python3
"""Leaf handlers for the root Make authority. No aggregate or dependency installation."""
import argparse
import ast
from contextlib import contextmanager
import errno
import hashlib
import importlib.metadata
import json
import os
from pathlib import Path
import platform
import re
import shutil
import signal
import stat
import subprocess
import sys
import tempfile
import threading
import time
import uuid

ROOT = Path(__file__).resolve().parents[1]
IDENTITY = ".haeryong-test-run.json"
PROGRESS_INTERVAL = 30
MAX_PARALLEL_WORKERS = 4
VALID_PORT_BAND_OFFSETS = (0, 4000, 8000)


def parallel_workers():
    return max(1, min(MAX_PARALLEL_WORKERS, os.cpu_count() or 1))


def port_band_offset(env=None):
    source = os.environ if env is None else env
    raw = source.get("HAERYONG_TEST_PORT_BAND_OFFSET", "")
    if raw == "":
        return 0
    if not isinstance(raw, str) or not re.fullmatch(r"[0-9]+", raw):
        raise RuntimeError(f"Invalid HAERYONG_TEST_PORT_BAND_OFFSET={raw!r}; expected one of {VALID_PORT_BAND_OFFSETS}")
    value = int(raw)
    if value not in VALID_PORT_BAND_OFFSETS:
        raise RuntimeError(f"Invalid HAERYONG_TEST_PORT_BAND_OFFSET={value}; expected one of {VALID_PORT_BAND_OFFSETS}")
    return value


def scratch_parent():
    volume = Path("/Volumes/RootKernel")
    if os.path.ismount(volume) and os.access(volume, os.W_OK):
        parent = volume / "tmp"
        parent.mkdir(mode=0o700, exist_ok=True)
        return parent
    return Path(tempfile.gettempdir())


def new_run():
    root = Path(tempfile.mkdtemp(prefix="haeryong-tests-", dir=scratch_parent()))
    value = {"kind": "haeryong-test-run/v1", "repository": str(ROOT), "uid": os.getuid(), "run_id": uuid.uuid4().hex}
    with (root / IDENTITY).open("x") as stream:
        os.chmod(root / IDENTITY, 0o600)
        json.dump(value, stream)
    return root


def run_root():
    selected = os.environ.get("HAERYONG_TEST_RUN_ROOT")
    if not selected:
        return new_run()
    root = Path(selected)
    if not root.is_absolute() or any(path.is_symlink() for path in [root, *root.parents]):
        raise RuntimeError("Test run root must be an absolute non-symlink path")
    info = root.stat()
    if not stat.S_ISDIR(info.st_mode) or info.st_uid != os.getuid() or info.st_mode & 0o077:
        raise RuntimeError("Test run root must be a private directory owned by this user")
    marker = root / IDENTITY
    if not marker.is_file() or marker.is_symlink():
        raise RuntimeError("Refusing unverified test run root")
    value = json.loads(marker.read_text())
    if value.get("kind") != "haeryong-test-run/v1" or value.get("repository") != str(ROOT) or value.get("uid") != os.getuid():
        raise RuntimeError("Test run identity does not match this repository/user")
    return root


def select_go_toolchain(required):
    """Select only an already prepared exact host toolchain; never download."""
    expected = "go" + required
    env = os.environ | {"GOTOOLCHAIN": "local", "GOPROXY": "off", "GOSUMDB": "off"}
    # Discover the executable's distribution, not an inherited other GOROOT.
    env.pop("GOROOT", None)
    found = shutil.which("go", path=env.get("PATH"))
    if not found:
        raise RuntimeError(f"Required Go toolchain: {required}; go is missing from PATH")

    def identity(executable):
        values = subprocess.check_output(
            [str(executable), "env", "GOVERSION", "GOHOSTOS", "GOHOSTARCH", "GOROOT"],
            env=env, text=True).splitlines()
        if len(values) != 4 or not all(values):
            raise RuntimeError(f"Invalid Go toolchain identity: {executable}")
        return values

    selected = Path(found).resolve()
    actual, host_os, host_arch, goroot = identity(selected)
    origin = "PATH"
    if actual != expected:
        cache = subprocess.check_output([str(selected), "env", "GOMODCACHE"], env=env, text=True).strip()
        candidate = Path(cache) / f"golang.org/toolchain@v0.0.1-{expected}.{host_os}-{host_arch}" / "bin/go"
        if not Path(cache).is_absolute() or not candidate.is_file() or not os.access(candidate, os.X_OK):
            raise RuntimeError(f"Required Go toolchain: {required}; PATH has {actual}; prepared toolchain unavailable: {candidate}")
        selected = candidate.resolve()
        version, selected_os, selected_arch, goroot = identity(selected)
        if (version, selected_os, selected_arch) != (expected, host_os, host_arch):
            raise RuntimeError(f"Required Go toolchain: {required}; prepared toolchain reports {version} {selected_os}/{selected_arch}")
        origin = "module-cache"
    root = Path(goroot).resolve()
    go, gofmt = root / "bin/go", root / "bin/gofmt"
    if any(not p.is_file() or not os.access(p, os.X_OK) for p in (go, gofmt)):
        raise RuntimeError(f"Required Go toolchain: {required}; incomplete prepared distribution: {root}")
    if go.resolve() != selected:
        if identity(go) != [expected, host_os, host_arch, str(root)]:
            raise RuntimeError(f"Required Go toolchain: {required}; GOROOT does not match selected executable")
    return {"go": str(go), "gofmt": str(gofmt), "version": expected,
            "goroot": str(root), "origin": origin, "PATH_go_version": actual}


def toolchain():
    if sys.version_info < (3, 11):
        raise RuntimeError("Python 3.11 or newer is required")
    required = re.search(r"^go (\S+)$", (ROOT / "go.mod").read_text(), re.M)[1]
    selected = select_go_toolchain(required)
    for package, minimum in [("pytest", (9, 1, 1)), ("PyYAML", (6, 0, 3)), ("pytest-xdist", (3, 6, 0)), ("filelock", (3, 16, 0))]:
        try:
            installed = importlib.metadata.version(package)
        except importlib.metadata.PackageNotFoundError:
            raise RuntimeError(f"{package} is missing from {sys.executable}. Run 'make test-deps', then 'make test', or select a prepared PYTHON.") from None
        match = re.match(r"^(\d+)\.(\d+)(?:\.(\d+))?", installed)
        if not match or tuple(int(n or 0) for n in match.groups()) < minimum:
            raise RuntimeError(f"Required {package}>={'.'.join(map(str, minimum))}")

    # Handler-local environment only; never changes its parent shell or profiles.
    os.environ["PATH"] = str(Path(selected["go"]).parent) + os.pathsep + os.environ.get("PATH", "")
    os.environ["GOROOT"] = selected["goroot"]
    return selected


class CheckFailure(RuntimeError):
    """A completed check failed; independent checks may still run."""


class FatalSetup(RuntimeError):
    """Safe execution cannot be established or owned cleanup is uncertain."""


class RunInterrupted(BaseException):
    def __init__(self, signum):
        self.signum = signum


def interrupt(signum, _frame):
    raise RunInterrupted(signum)


def owned_group_is_drained(pgid):
    # Only the current metadata snapshot is inspected: no argv, historical PID
    # signals or conclusion from the direct leader alone. Any unknown snapshot
    # is fatal, so keep-going cannot schedule more work after uncertain cleanup.
    if type(pgid) is not int or pgid <= 0 or pgid == os.getpgrp():
        raise FatalSetup("Invalid owned process group for cleanup observation")
    try:
        observed = subprocess.run(["ps", "-A", "-o", "pid=,pgid=,uid=,stat="],
                                  capture_output=True, encoding="ascii", timeout=5,
                                  env=os.environ | {"LC_ALL": "C"})
    except (OSError, subprocess.SubprocessError, UnicodeError) as error:
        raise FatalSetup("Cannot observe current owned process group") from error
    if observed.returncode != 0 or observed.stderr or not observed.stdout or not observed.stdout.endswith("\n"):
        raise FatalSetup("Incomplete current process metadata for cleanup")
    members, seen, caller = [], set(), False
    for line in observed.stdout.splitlines():
        fields = line.split()
        if len(fields) != 4:
            raise FatalSetup("Malformed current process metadata for cleanup (field count)")
        if (any(not re.fullmatch(r"[0-9]+", field) for field in fields[:2])
                or not re.fullmatch(r"-?[0-9]+", fields[2])):
            raise FatalSetup("Malformed current process metadata for cleanup (numeric identity)")
        try:
            pid, group, uid = map(int, fields[:3])
        except ValueError as error:
            raise FatalSetup("Invalid numeric process metadata for cleanup") from error
        # Native ps can render an unrelated effective UID as signed decimal.
        # It is never the current owner unless it equals the actual effective UID.
        state = fields[3]
        # State is relevant only to the owned group and this caller witness.
        # Unrelated states are opaque; all rows still require structural and
        # numeric integrity, and globally unique process identities.
        if (group == pgid or pid == os.getpid()) and not re.fullmatch(r"[RSDTtIWUXZ][<ANLSsl+EVXW>]*", state):
            raise FatalSetup("Malformed current process metadata for cleanup (relevant state)")
        if pid in seen:
            raise FatalSetup("Duplicate current process metadata for cleanup")
        seen.add(pid)
        if pid == os.getpid():
            caller = group == os.getpgrp() and uid == os.geteuid() and not state.startswith("Z")
        if group == pgid:
            members.append((uid, state))
    # ps -A must include this still-running caller. A successful exit alone
    # cannot turn empty, partial or unparseable output into proof of absence.
    if not caller:
        raise FatalSetup("Current process metadata lacks the cleanup caller")
    return all(uid == os.geteuid() and state.startswith("Z") for uid, state in members)


def stop_children(process):
    # Each command owns a new process group, including descendants whose direct
    # parent already exited. Repeated cancellation must not interrupt draining.
    handlers = {sig: signal.signal(sig, signal.SIG_IGN) for sig in (signal.SIGINT, signal.SIGTERM)}
    try:
        for sig in (signal.SIGTERM, signal.SIGKILL):
            try:
                os.killpg(process.pid, sig)
            except ProcessLookupError:
                break
            except PermissionError as error:
                if sig != signal.SIGKILL or error.errno != errno.EPERM:
                    raise
                # The error itself proves no postcondition: kernels may deny
                # signals to zombie-only groups, or deny genuinely live work.
                # A successful zero-wait reaps/establishes the owned direct
                # leader's terminal state before any metadata-only fallback.
                process.wait(timeout=0)
                if process.returncode is None or not owned_group_is_drained(process.pid):
                    raise
                break
            if sig == signal.SIGTERM:
                try:
                    process.wait(timeout=1)
                except subprocess.TimeoutExpired:
                    pass
        process.wait(timeout=5)
    except (OSError, subprocess.SubprocessError) as error:
        raise FatalSetup("Cannot establish owned child cleanup") from error
    finally:
        for sig, handler in handlers.items():
            signal.signal(sig, handler)
    # Orphan zombies await OS reaping; SIGKILL prevents runnable survivors.


@contextmanager
def command_progress(output, timeout, progress):
    """Show observation only; the original child wait owns the deadline/result."""
    started = time.monotonic()
    stopped = threading.Event()
    offset, pending = 0, b""

    def milestones():
        nonlocal offset, pending
        if progress is None:
            return
        try:
            with progress.open("rb") as stream:
                stream.seek(offset)
                data = stream.read()
        except FileNotFoundError:
            return  # Pytest creates this metadata stream during configuration.
        offset += len(data)
        lines = (pending + data).split(b"\n")
        pending = lines.pop()
        for line in lines:
            print(line.decode("utf-8", errors="replace"), flush=True)

    def observe():
        next_report = started + PROGRESS_INTERVAL
        while True:
            finished = stopped.wait(min(1, PROGRESS_INTERVAL))
            try:
                milestones()
                now = time.monotonic()
                if not finished and now >= next_report:
                    info = output.stat()
                    quiet = max(0, time.time() - info.st_mtime)
                    print(f"WAIT {output.stem}: elapsed={now-started:.0f}s; "
                          f"timeout={timeout}s; log unchanged={quiet:.0f}s", flush=True)
                    next_report = now + PROGRESS_INTERVAL
            except OSError as error:
                # Progress observation must not replace the actual child result.
                print(f"Progress unavailable for {output.stem}: {type(error).__name__}", flush=True)
            if finished:
                return

    observer = threading.Thread(target=observe, name="test-progress", daemon=True)
    try:
        observer.start()
    except RuntimeError:
        # An unavailable observer must not leave a launched child unwaited.
        yield
        return
    try:
        yield
    finally:
        stopped.set()
        observer.join()


def _bounded_log_tail(path, max_bytes=4096):
    try:
        with path.open("rb") as stream:
            stream.seek(0, os.SEEK_END)
            size = stream.tell()
            stream.seek(max(0, size - max_bytes))
            raw = stream.read(max_bytes)
    except OSError:
        return ""
    return raw.decode("utf-8", errors="replace").strip()


def command(args, output, env, *, timeout=120, progress=None, cwd=None):
    result = {"argv": args, "exit_code": None, "signal": None, "timed_out": False}
    child = None
    status_error = None
    try:
        with output.open("xb") as stream:
            print(f"START {output.stem}: timeout={timeout}s; private log={output}", flush=True)
            try:
                child = subprocess.Popen(args, cwd=ROOT if cwd is None else cwd, env=env, stdout=stream,
                                         stderr=subprocess.STDOUT, start_new_session=True)
            except OSError as error:
                raise FatalSetup(f"Cannot start required tool: {args[0]}") from error
            try:
                with command_progress(output, timeout, progress):
                    result["exit_code"] = child.wait(timeout=timeout)
            except subprocess.TimeoutExpired:
                result["timed_out"] = True
                stop_children(child)
                result["exit_code"] = child.returncode
            except (RunInterrupted, KeyboardInterrupt):
                stop_children(child)
                result["exit_code"] = child.returncode
                raise
            if child.returncode is not None and child.returncode < 0:
                result["signal"] = -child.returncode
            if result["signal"] in (signal.SIGINT, signal.SIGTERM) and not result["timed_out"]:
                stop_children(child)
                raise RunInterrupted(result["signal"])
    finally:
        # Cleanup control may fail after the direct child has already reaped.
        # Preserve that known raw outcome independently; unknown stays unknown.
        if result["exit_code"] is None and child is not None and child.returncode is not None:
            result["exit_code"] = child.returncode
        if result["exit_code"] is not None and result["exit_code"] < 0:
            result["signal"] = -result["exit_code"]
        pending = sys.exc_info()[1]
        try:
            output.with_suffix(".status.json").write_text(json.dumps(result, indent=2)+"\n")
        except OSError as error:
            if isinstance(pending, (RunInterrupted, KeyboardInterrupt, FatalSetup)):
                print("Child status could not be recorded during stop", file=sys.stderr)
            elif result["exit_code"] or result["timed_out"]:
                status_error = error
                print(
                    f"Child status could not be recorded ({type(error).__name__}: {error}); "
                    f"preserving primary child failure (exit={result['exit_code']}, "
                    f"signal={result['signal']}, timeout={result['timed_out']})",
                    file=sys.stderr,
                    flush=True,
                )
            else:
                raise FatalSetup("Cannot retain required child evidence") from error
    print(f"{' '.join(args[:4])}: exit={result['exit_code']}; timeout={result['timed_out']}; private log={output}", flush=True)
    if result["exit_code"] or result["timed_out"]:
        message = f"Required command failed: {args[0]} (exit {result['exit_code']}, timeout {result['timed_out']})"
        if status_error is not None:
            message += f", signal {result['signal']}; status.json write failed: {type(status_error).__name__}: {status_error}"
            tail = _bounded_log_tail(output)
            if tail:
                message += f"\n--- captured output tail ---\n{tail}"
        raise CheckFailure(message)


class Checks:
    def __init__(self, work, keep_going):
        self.work, self.keep_going, self.failures = work, keep_going, []

    def run(self, name, check):
        try:
            check()
        except FatalSetup:
            raise
        except (RuntimeError, OSError, ValueError, SyntaxError, subprocess.SubprocessError) as error:
            failure = {"check": name, "error": str(error)}
            self.failures.append(failure)
            path = self.work / "failures.json"
            try:
                recorded = json.loads(path.read_text()) if path.exists() else []
                recorded.append(failure)
                path.write_text(json.dumps(recorded, indent=2)+"\n")
            except (OSError, ValueError) as error:
                raise FatalSetup("Cannot retain required failure evidence") from error
            print(f"Required check failed: {name}: {error}", file=sys.stderr, flush=True)
            if not self.keep_going:
                raise CheckFailure(str(error)) from error



def _parse_label_args(raw_args):
    parts = [part.strip() for part in raw_args.split(",") if part.strip()]
    if not parts:
        return None
    labels = []
    for part in parts:
        match = _LABEL_STR_RE.fullmatch(part)
        if not match:
            return None
        labels.append(match.group(1))
    return labels


def _validate_label_combo(labels):
    """Validate combined Ginkgo labels: exactly one primary layer plus optional 'deploy'."""
    if not labels:
        raise ValueError("empty label set")
    combined = set(labels)
    if "persistence" in combined:
        raise ValueError(f"forbidden persistence label {sorted(combined)}")
    unknown = combined - ALLOWED_GINKGO_LABELS
    if unknown:
        raise ValueError(f"unknown label(s) {sorted(unknown)}")
    primaries = combined & ALLOWED_GINKGO_PRIMARY_LABELS
    has_deploy = DEPLOY_GINKGO_LABEL in combined
    if len(primaries) != 1:
        raise ValueError(f"invalid or mixed layer labels {sorted(combined)}")
    primary = next(iter(primaries))
    if has_deploy and primary in MANUAL_GINKGO_LABELS:
        raise ValueError(f"forbidden deploy modifier on manual label {sorted(combined)}")
    return primary, has_deploy


def _spec_matches_filter(spec, layer, deploy):
    combined = set(spec.get("LeafNodeLabels") or [])
    for group in (spec.get("ContainerHierarchyLabels") or []):
        if group:
            combined.update(group)
    if layer not in combined:
        return False
    return (DEPLOY_GINKGO_LABEL in combined) == bool(deploy)


def _discover_go_packages(layer, root=None):
    target_root = ROOT if root is None else Path(root)
    packages = set()
    for base in ("cmd", "internal", "tests/integration"):
        base_dir = target_root / base
        if not base_dir.exists():
            continue
        for path in base_dir.rglob("*_test.go"):
            text = path.read_text()
            for match in _LABEL_CALL_RE.finditer(text):
                labels = _parse_label_args(match.group(1))
                if labels and layer in labels:
                    packages.add("./" + str(path.parent.relative_to(target_root)))
                    break
    return sorted(packages)


def go_packages(layer, root=None):
    packages = _discover_go_packages(layer, root=root)
    if not packages:
        raise RuntimeError(f"No meaningful Go suite selected for {layer}")
    return packages


def _select_packages_from_dryrun(reports, candidates, layer, deploy, root=None):
    target_root = ROOT if root is None else Path(root)
    by_identity = {str((target_root / pkg).resolve()): pkg for pkg in candidates}
    matched = set()
    for suite in reports:
        if not isinstance(suite, dict):
            raise CheckFailure("Malformed suite entry in Ginkgo dry-run report")
        suite_path = suite.get("SuitePath")
        if not isinstance(suite_path, str) or not suite_path:
            raise CheckFailure("Ginkgo dry-run suite report missing SuitePath")
        identity = str((target_root / suite_path).resolve())
        if identity not in by_identity:
            continue
        specs = suite.get("SpecReports") or []
        if not isinstance(specs, list):
            raise CheckFailure("Malformed SpecReports in Ginkgo dry-run report")
        for spec in specs:
            if not isinstance(spec, dict):
                continue
            if spec.get("LeafNodeType") not in {"It", "Specify"}:
                continue
            if _spec_matches_filter(spec, layer, deploy):
                matched.add(by_identity[identity])
                break
    return sorted(matched)


def dry_run_select_packages(layer, deploy, candidates, work, env, stem, root=None):
    target_root = ROOT if root is None else Path(root)
    report = work / f"go-{stem}-dryrun.json"
    args = [
        "go", "tool", "ginkgo", "--dry-run", "--no-color",
        f"--output-dir={work}", f"--json-report={report.name}", *candidates,
    ]
    command(args, work / f"go-{stem}-dryrun.log", env, timeout=300, cwd=target_root)
    try:
        reports = json.loads(report.read_text())
    except (OSError, ValueError) as error:
        raise CheckFailure(f"Required {stem} dry-run report unavailable or malformed") from error
    if not isinstance(reports, list) or not reports:
        raise CheckFailure(f"Required {stem} dry-run report must contain suites")
    return _select_packages_from_dryrun(reports, candidates, layer, deploy, root=target_root)


def go_suite(layer, work, env, keep_going=False, *, deploy=False, report_name=None, dryrun_report=None):
    stem = report_name or (("deploy-" if deploy else "") + layer)
    report = work / f"go-{stem}.json"
    # Ginkgo applies one deadline to compilation and all selected package suites.
    # TASK-019-04 recalibrated >=3x hang-guard budgets with 1-B local SQLite
    # integration enabled: unit 420s (~3.48x observed 120.62s across 1,149 specs
    # / 44 suites); integration 240s (~3.71x observed 64.62s across 459 specs /
    # 23 suites including local SQLite repositories and rev 1 -> rev 31 checks).
    budget = 240 if layer == "integration" else 420
    workers = parallel_workers()
    offset = port_band_offset(env)
    candidates = go_packages(layer)
    if dryrun_report is not None:
        try:
            dry_reports = json.loads(Path(dryrun_report).read_text())
        except (OSError, ValueError) as error:
            raise CheckFailure(f"Required {stem} dry-run report unavailable or malformed") from error
        if not isinstance(dry_reports, list) or not dry_reports:
            raise CheckFailure(f"Required {stem} dry-run report must contain suites")
        packages = _select_packages_from_dryrun(dry_reports, candidates, layer, deploy)
    else:
        packages = dry_run_select_packages(layer, deploy, candidates, work, env, stem)
    if not packages:
        if deploy:
            report.write_text(json.dumps({
                "layer": layer,
                "deploy": True,
                "enrolled": 0,
                "packages": [],
            }, indent=2) + "\n")
            print(f"{stem}: 0 enrolled (no matching specs); succeeded", flush=True)
            return
        raise CheckFailure(f"No meaningful Go suite selected for {layer} && !deploy")
    label_filter = f"{layer} && deploy" if deploy else f"{layer} && !deploy"
    args = ["go", "tool", "ginkgo", "--race", f"--procs={workers}", "--fail-on-empty", "--fail-on-pending", "--no-color",
            f"--timeout={budget}s", f"--label-filter={label_filter}", f"--output-dir={work}",
            f"--json-report={report.name}", *packages]
    if keep_going:
        args.insert(3, "--keep-going")
    failure = None
    try:
        command(args, work / f"go-{stem}.log",
                env | {"HAERYONG_TEST_LAYER": layer, "HAERYONG_TEST_PORT_BAND_OFFSET": str(offset)},
                timeout=budget + 500)
    except CheckFailure as error:
        failure = error
    try:
        reports = json.loads(report.read_text())
    except (OSError, ValueError) as error:
        raise CheckFailure(f"Required {stem} report unavailable or malformed; child failure={failure}") from error
    if not isinstance(reports, list) or not reports:
        raise CheckFailure("Required Go report must contain suites")
    expected = {str((ROOT / package).resolve()): package for package in packages}
    seen = set()
    suite_failures = []
    for suite in reports:
        if not isinstance(suite, dict):
            raise CheckFailure("Required Go suite report is malformed")
        path = suite.get("SuitePath")
        if not isinstance(path, str) or not path:
            raise CheckFailure("Required Go suite report has no valid SuitePath")
        identity = str((ROOT / path).resolve())
        if identity not in expected:
            suite_failures.append(f"Unexpected suite report: {path}")
        if identity in seen:
            suite_failures.append(f"Duplicate suite report: {path}")
        seen.add(identity)
        reasons = suite.get("SpecialSuiteFailureReasons") or []
        if not isinstance(reasons, list) or any(not isinstance(reason, str) for reason in reasons):
            raise CheckFailure("Required Go suite failure reasons are malformed")
        if reasons:
            suite_failures.append(f"{path}: {'; '.join(reasons)}")
        elif suite.get("SuiteSucceeded") is False:
            suite_failures.append(f"{path}: SuiteSucceeded=false")
        specs = suite.get("SpecReports")
        if specs is None and suite.get("SuiteSucceeded") is False and reasons:
            # Ginkgo emits null specs for a suite it could not start. It still fails.
            continue
        if not isinstance(specs, list):
            raise CheckFailure("Required Go suite report is malformed")
        for spec in specs:
            if not isinstance(spec, dict) or not isinstance(spec.get("State"), str):
                raise CheckFailure("Required Go spec report is malformed")
            labels, containers = spec.get("LeafNodeLabels") or [], spec.get("ContainerHierarchyLabels") or []
            if not isinstance(labels, list) or any(not isinstance(label, str) for label in labels):
                raise CheckFailure("Required Go spec labels are malformed")
            if not isinstance(containers, list) or any(group is not None and (not isinstance(group, list) or any(not isinstance(label, str) for label in group)) for group in containers):
                raise CheckFailure("Required Go container labels are malformed")
    missing = [package for identity, package in expected.items() if identity not in seen]
    if missing:
        suite_failures.insert(0, "Missing suite report: " + ", ".join(missing))
    if suite_failures:
        raise CheckFailure(f"Required {stem} suites failed or did not run: "
                           + " | ".join(suite_failures) + f"; child failure={failure}")
    selected = [spec for suite in reports for spec in suite["SpecReports"]
                if _spec_matches_filter(spec, layer, deploy)]
    if failure or not selected or any(spec["State"] != "passed" for spec in selected):
        raise CheckFailure(f"Required {stem} specs were absent, failed, pending or skipped; child failure={failure}")
    print(f"{stem}: {len(selected)} selected specs passed; filtered other layers are not required skips", flush=True)


def prepare(work, env, keep_going=False):
    checks = Checks(work, keep_going)
    sources = sorted(str(path.relative_to(ROOT)) for base in ("cmd", "internal", "tests")
                     for path in (ROOT / base).rglob("*.go"))
    def formatting():
        log = work / "format.log"
        command(["gofmt", "-l" if keep_going else "-w", *sources], log, env)
        if keep_going and log.stat().st_size:
            raise CheckFailure("Go sources need formatting (no source was rewritten)")
    checks.run("format", formatting)
    python = [ROOT / "conftest.py", *sorted((ROOT / "tests").rglob("*.py")),
              *sorted((ROOT / "docs/testing").rglob("*.py"))]
    for path in python:
        checks.run("syntax:"+str(path.relative_to(ROOT)), lambda path=path: ast.parse(path.read_text(), filename=str(path)))
    checks.run("layers", validate_layers)
    checks.run("layers-dryrun", lambda: validate_ginkgo_dry_run(work, env))
    checks.run("layers-ast", lambda: validate_unit_db_isolation(work, env))
    checks.run("layers-ast-tests", lambda: command(["go", "test", "-race", "-count=1", "./tests/tools/checklayers"], work / "layers-ast-tests.log", env, timeout=120))
    checks.run("layers-deps", lambda: validate_upper_layer_deps(work, env))
    checks.run("docs", lambda: command([sys.executable, "-B", "docs/testing/validate_docs.py"], work / "docs.log", env))
    manifest = []
    def read_manifest():
        value = json.loads((ROOT / "tests/contracts/manifest.json").read_text())
        if not isinstance(value, dict) or not isinstance(value.get("files"), list):
            raise CheckFailure("Selected contract manifest files must be an array")
        manifest.extend(value["files"])
    checks.run("contract-manifest", read_manifest)
    for index, row in enumerate(manifest):
        def digest(row=row):
            if (not isinstance(row, dict) or not isinstance(row.get("path"), str)
                    or type(row.get("bytes")) is not int or not isinstance(row.get("sha256"), str)):
                raise CheckFailure("Selected contract manifest row is malformed")
            data = (ROOT / row["path"]).read_bytes()
            if hashlib.sha256(data).hexdigest() != row["sha256"] or len(data) != row["bytes"]:
                raise CheckFailure("Selected contract digest differs: " + row["path"])
        name = row.get("path", str(index)) if isinstance(row, dict) else str(index)
        checks.run("digest:"+str(name), digest)
    checks.run("modules", lambda: command(["go", "mod", "verify"], work / "modules.log", env))
    checks.run("vet", lambda: command(["go", "vet", "./..."], work / "vet.log", env))
    def dependencies():
        log = work / "dependencies.log"
        command(["go", "list", "-deps", "./internal/domain", "./internal/application/..."], log, env)
        for name in log.read_text().splitlines():
            if name in {"database/sql", "net/http", "modernc.org/sqlite"} or name.startswith(("haeryong.local/haeryong/internal/adapters/", "github.com/wailsapp/")):
                raise CheckFailure("Domain/application dependency boundary violated: " + name)
    checks.run("dependencies", dependencies)
    for target_os in ("darwin", "linux"):
        for target_arch in ("arm64", "amd64"):
            name = f"haeryong-{target_os}-{target_arch}"
            checks.run(name, lambda name=name, target_os=target_os, target_arch=target_arch:
                       command(["go", "build", "-o", str(work / name), "./cmd/haeryong"], work / f"{name}.log",
                               env | {"CGO_ENABLED": "0", "GOOS": target_os, "GOARCH": target_arch}))
    if checks.failures:
        raise CheckFailure("Required prepare checks failed")


PRIMARY_GINKGO_LAYERS = frozenset({"unit", "integration"})
MANUAL_GINKGO_LABELS = frozenset({"manual_references", "manual_sc19", "manual_provider_live", "manual_provider_replay"})
ALLOWED_GINKGO_PRIMARY_LABELS = PRIMARY_GINKGO_LAYERS | MANUAL_GINKGO_LABELS
DEPLOY_GINKGO_LABEL = "deploy"
ALLOWED_GINKGO_LABELS = ALLOWED_GINKGO_PRIMARY_LABELS | frozenset({DEPLOY_GINKGO_LABEL})
_LABEL_CALL_RE = re.compile(r'\bLabel\s*\(([^)]*)\)', re.S)
_LABEL_STR_RE = re.compile(r'"([^"\\]*)"')
_VAR_IT_RE = re.compile(r'var\s+_\s*=\s*It\s*\(\s*"(?:[^"\\]|\\.)*"\s*,\s*Label\s*\(([^)]*)\)', re.S)
_PROVIDER_BUILD_TAG_RE = re.compile(r'(?<!!)\bhaeryong_provider_(live|replay)\b')
_PROVIDER_SPEC_CALL_RE = re.compile(r'var\s+_\s*=\s*(Describe|Context|When|It|Specify)\s*\(')

DEPLOY_SYSTEM_REQUIRED_REPORTS = (
    "f12.json",
    "f12-http.json",
    "sc20.json",
    "rf07-f12.json",
    "sc16.json",
)


def _go_module_path(root):
    go_mod = root / "go.mod"
    if go_mod.is_file():
        match = re.search(r"^module\s+(\S+)$", go_mod.read_text(), re.M)
        if match:
            return match.group(1).strip('"')
    return "haeryong.local/haeryong"


def _validate_provider_build_tag_labels(text, rel_path):
    """Forbid automated unit/integration/deploy labels on provider live/replay build-tagged files."""
    build_lines = re.findall(r"^//go:build.*$", text, re.M)
    if not build_lines:
        return
    tags = set()
    for line in build_lines:
        for match in _PROVIDER_BUILD_TAG_RE.finditer(line):
            tags.add(match.group(1))
    if not tags:
        return
    label_calls = list(_LABEL_CALL_RE.finditer(text))
    if _PROVIDER_SPEC_CALL_RE.search(text) and not label_calls:
        raise RuntimeError(
            f"Provider build-tagged file has unlabeled top-level Ginkgo spec/container: {rel_path}"
        )
    for match in label_calls:
        labels = _parse_label_args(match.group(1))
        if labels is None:
            raise RuntimeError(
                f"Provider build-tagged file needs literal manual_provider_* labels: {rel_path}"
            )
        label_set = set(labels)
        forbidden = sorted(label_set & (PRIMARY_GINKGO_LAYERS | {DEPLOY_GINKGO_LABEL}))
        if forbidden:
            raise RuntimeError(
                f"Provider build-tagged file cannot carry {forbidden} label(s): {rel_path}"
            )
        if tags == {"live"} and "manual_provider_live" not in label_set:
            raise RuntimeError(
                f"haeryong_provider_live file must use Label(\"manual_provider_live\"): {rel_path}"
            )
        if tags == {"replay"} and "manual_provider_replay" not in label_set:
            raise RuntimeError(
                f"haeryong_provider_replay file must use Label(\"manual_provider_replay\"): {rel_path}"
            )


def validate_layers(root=None):
    target_root = ROOT if root is None else Path(root)
    for base in ("cmd", "internal", "tests"):
        base_dir = target_root / base
        if not base_dir.exists():
            continue
        for path in base_dir.rglob("*_test.go"):
            text = path.read_text()
            rel_path = str(path.relative_to(target_root))
            _validate_provider_build_tag_labels(text, rel_path)
            registrations = list(_VAR_IT_RE.finditer(text))
            if text.count("var _ = It(") != len(registrations):
                raise RuntimeError("Every Go scenario needs one explicit layer: " + str(path.relative_to(target_root)))
            for match in registrations:
                labels = _parse_label_args(match.group(1))
                try:
                    _validate_label_combo(labels)
                except ValueError as error:
                    raise RuntimeError(
                        f"Every Go scenario needs one explicit layer ({error}): {path.relative_to(target_root)}"
                    ) from error
            controlled_launcher = (
                path.relative_to(target_root).as_posix() == "cmd/haeryong/controlled_ui_launcher_test.go"
                and text.startswith("//go:build haeryong_controlled_ui\n\n")
                and re.findall(r"^//go:build.*$", text, re.M) == ["//go:build haeryong_controlled_ui"]
                and re.findall(r"\bfunc\s+(Test\w*)\s*\(", text) == [
                    "TestTask06ControlledUILauncher",
                    "TestTask09BudgetControlledUILauncher",
                ]
                and "\nfunc TestTask06ControlledUILauncher(t *testing.T) {\n" in text
                and "\nfunc TestTask09BudgetControlledUILauncher(t *testing.T) {\n" in text
            )
            checklayers_tool_test = path.relative_to(target_root).as_posix() == "tests/tools/checklayers/main_test.go"
            if path.name != "suite_test.go" and "func Test" in text and not controlled_launcher and not checklayers_tool_test:
                raise RuntimeError("Legacy Go test entrypoint remains: " + str(path.relative_to(target_root)))


def validate_ginkgo_dry_run(work, env, root=None):
    """Guard 1: serial Ginkgo dry-run over all test-bearing packages from go list ./..."""
    target_root = ROOT if root is None else Path(root)
    list_log = work / "layers-dryrun-packages.log"
    command(
        ["go", "list", "-f",
         "{{if or (gt (len .TestGoFiles) 0) (gt (len .XTestGoFiles) 0)}}{{.Dir}}{{end}}",
         "./..."],
        list_log, env, timeout=120, cwd=target_root,
    )
    resolved_root = target_root.resolve()
    packages = []
    for line in list_log.read_text().splitlines():
        raw = line.strip()
        if not raw:
            continue
        rel = Path(raw).resolve().relative_to(resolved_root).as_posix()
        if rel == "tests/tools/checklayers":
            continue
        packages.append("." if rel == "." else "./" + rel)
    packages = sorted(set(packages))
    if not packages:
        raise CheckFailure("Guard 1: no test-bearing Go packages discovered from go list ./...")

    report = work / "layers-dryrun.json"
    command(
        ["go", "tool", "ginkgo", "--dry-run", "--no-color",
         f"--output-dir={work}", f"--json-report={report.name}", *packages],
        work / "layers-dryrun.log", env, timeout=300, cwd=target_root,
    )
    try:
        reports = json.loads(report.read_text())
    except (OSError, ValueError) as error:
        raise CheckFailure("Guard 1: Ginkgo dry-run report unavailable or malformed") from error
    if not isinstance(reports, list) or not reports:
        raise CheckFailure("Guard 1: Ginkgo dry-run report must contain suites")

    expected = {str((target_root / pkg).resolve()): pkg for pkg in packages}
    seen = set()
    observed_layer_pkgs = {"unit": set(), "integration": set()}
    violations = []
    spec_count = 0
    for suite in reports:
        if not isinstance(suite, dict):
            raise CheckFailure("Guard 1: malformed suite entry in dry-run report")
        suite_path = suite.get("SuitePath")
        if not isinstance(suite_path, str) or not suite_path:
            raise CheckFailure("Guard 1: suite report missing SuitePath")
        identity = str((target_root / suite_path).resolve())
        if identity not in expected:
            violations.append(f"Unexpected suite in dry-run report: {suite_path}")
        if identity in seen:
            violations.append(f"Duplicate suite in dry-run report: {suite_path}")
        seen.add(identity)
        reasons = suite.get("SpecialSuiteFailureReasons") or []
        if reasons:
            violations.append(f"{suite_path}: {'; '.join(map(str, reasons))}")
        if suite.get("SuiteSucceeded") is False:
            violations.append(f"{suite_path}: dry-run SuiteSucceeded=false")
        specs = suite.get("SpecReports")
        if not isinstance(specs, list):
            violations.append(f"{suite_path}: missing SpecReports in dry-run report")
            continue
        for spec in specs:
            if not isinstance(spec, dict):
                raise CheckFailure("Guard 1: malformed spec entry in dry-run report")
            if spec.get("LeafNodeType") not in {"It", "Specify"}:
                continue
            spec_count += 1
            leaf_labels = spec.get("LeafNodeLabels") or []
            container_groups = spec.get("ContainerHierarchyLabels") or []
            if not isinstance(leaf_labels, list) or any(not isinstance(x, str) for x in leaf_labels):
                raise CheckFailure("Guard 1: malformed LeafNodeLabels in dry-run report")
            if not isinstance(container_groups, list) or any(
                group is not None and (not isinstance(group, list) or any(not isinstance(x, str) for x in group))
                for group in container_groups
            ):
                raise CheckFailure("Guard 1: malformed ContainerHierarchyLabels in dry-run report")
            combined = set(leaf_labels)
            for group in container_groups:
                if group:
                    combined.update(group)
            full_text = spec.get("FullText") or spec.get("LeafNodeText") or "<unnamed>"
            if not combined:
                violations.append(f"{suite_path}: unlabeled spec: {full_text}")
            else:
                try:
                    primary, _has_deploy = _validate_label_combo(combined)
                except ValueError as error:
                    violations.append(f"{suite_path}: {error}: {full_text}")
                else:
                    if primary in observed_layer_pkgs and identity in expected:
                        observed_layer_pkgs[primary].add(expected[identity])
    missing = [pkg for identity, pkg in expected.items() if identity not in seen]
    if missing:
        violations.insert(0, "Missing suite(s) in dry-run report: " + ", ".join(missing))
    if spec_count == 0:
        violations.append("No It/Specify specs observed in Ginkgo dry-run report")
    # Verify go_packages(layer) execution selection agrees exactly with dry-run resolved labels
    # across the entire discovered package set (no build-tag exclusion mismatch).
    for layer in ("unit", "integration"):
        selected_pkgs = set(_discover_go_packages(layer, root=target_root))
        dry_pkgs = observed_layer_pkgs[layer]
        missed = sorted(dry_pkgs - selected_pkgs)
        extra = sorted(selected_pkgs - dry_pkgs)
        if missed:
            violations.append(f"go_packages({layer!r}) missed dry-run package(s): {', '.join(missed)}")
        if extra:
            violations.append(f"go_packages({layer!r}) selected package(s) with zero dry-run {layer} specs: {', '.join(extra)}")
    if violations:
        raise CheckFailure("Guard 1 (Ginkgo dry-run labels) failed: " + " | ".join(violations[:10]))


def validate_unit_db_isolation(work, env, root=None, dryrun_report=None):
    """Guard 2: go/parser AST 6-component external-isolation check across unit and integration."""
    target_root = ROOT if root is None else Path(root)
    tool_root = Path(__file__).resolve().parents[1]
    log = work / "layers-ast.log"
    if dryrun_report is None:
        candidate = work / "layers-dryrun.json"
        if candidate.is_file():
            dryrun_report = candidate
    cmd = ["go", "run", "./tests/tools/checklayers", "-root", str(target_root.resolve())]
    if dryrun_report is not None:
        cmd.extend(["-dryrun", str(Path(dryrun_report).resolve())])
    try:
        command(cmd, log, env, timeout=120, cwd=tool_root)
    except CheckFailure as error:
        details = log.read_text().strip() if log.is_file() else ""
        suffix = f": {details}" if details else ""
        raise CheckFailure(f"Guard 2 (AST 6-component external-isolation) failed{suffix}") from error


def validate_upper_layer_deps(work, env, root=None):
    """Guard 3: upper-layer DB/os-exec test dep bans and production internal/testutil ban."""
    target_root = ROOT if root is None else Path(root)
    module_path = _go_module_path(target_root)
    banned_db = {
        "modernc.org/sqlite",
        "haeryong.local/haeryong/internal/adapters/sqlite",
        "haeryong.local/haeryong/internal/adapters/foundation",
        f"{module_path}/internal/adapters/sqlite",
        f"{module_path}/internal/adapters/foundation",
    }
    banned_test_imports = {"os/exec"}
    fixture_pkg = f"{module_path}/internal/adapters/http/auth/browser/cmd/fixture"
    fixture_exact = {
        fixture_pkg,
        f"{fixture_pkg}.test",
        f"{fixture_pkg} [{fixture_pkg}.test]",
        f"{fixture_pkg}_test [{fixture_pkg}.test]",
    }
    patterns = ["./internal/application/...", "./internal/adapters/http/..."]
    if root is not None:
        patterns = [p for p in patterns if (target_root / p.removeprefix("./").removesuffix("/...")).exists()]
        if not patterns:
            raise CheckFailure("Guard 3: no upper-layer directories exist in target root")

    violations = []
    for tag_name, extra in (("default", []), ("provider-live", ["-tags", "haeryong_provider_live"])):
        log = work / f"layers-deps-{tag_name}.log"
        command(
            ["go", "list", "-test", *extra, "-f",
             '{{.ImportPath}}\t{{join .Deps " "}}\t{{join .TestImports " "}} {{join .XTestImports " "}}',
             *patterns],
            log, env, timeout=120, cwd=target_root,
        )
        for line in log.read_text().splitlines():
            if not line.strip():
                continue
            pkg, _, rest = line.partition("\t")
            deps_text, _, test_imports_text = rest.partition("\t")
            if pkg in fixture_exact:
                continue
            bad_db = sorted(set(deps_text.split()) & banned_db)
            if bad_db:
                violations.append(f"{pkg} ({tag_name}) depends on {', '.join(bad_db)}")
            bad_exec = sorted(set(test_imports_text.split()) & banned_test_imports)
            if bad_exec:
                violations.append(f"{pkg} ({tag_name} test imports) depends on {', '.join(bad_exec)}")

    # Production dependency guard: ZERO non-test production packages (excluding internal/testutil/...)
    # may import internal/testutil/... directly or transitively.
    prod_patterns = ["./cmd/...", "./internal/..."]
    if root is not None:
        prod_patterns = [p for p in prod_patterns if (target_root / p.removeprefix("./").removesuffix("/...")).exists()]
    if prod_patterns:
        testutil_prefixes = tuple(sorted({
            "haeryong.local/haeryong/internal/testutil",
            f"{module_path}/internal/testutil",
        }))
        def is_testutil(pkg_path):
            return any(pkg_path == pref or pkg_path.startswith(pref + "/") for pref in testutil_prefixes)

        prod_log = work / "layers-deps-prod-testutil.log"
        command(
            ["go", "list", "-f", '{{.ImportPath}}\t{{join .Deps " "}}', *prod_patterns],
            prod_log, env, timeout=120, cwd=target_root,
        )
        for line in prod_log.read_text().splitlines():
            if not line.strip():
                continue
            pkg, _, deps_text = line.partition("\t")
            if is_testutil(pkg):
                continue
            bad_testutil = sorted(dep for dep in set(deps_text.split()) if is_testutil(dep))
            if bad_testutil:
                violations.append(f"{pkg} (production) depends on {', '.join(bad_testutil)}")

    if violations:
        raise CheckFailure("Guard 3 (upper-layer test & production dependency bans) failed: " + " | ".join(violations[:10]))


def _pytest_collect_count(paths, marker_expr, work, env, label):
    args = [
        sys.executable, "-B", "-m", "pytest", "--collect-only", "-q",
        "--strict-config", "--strict-markers", "-W", "error",
        "-m", marker_expr, *paths,
    ]
    collect_env = dict(env)
    # Strip required-stage/contract-report hooks so --collect-only returns 0 or 5 cleanly.
    collect_env.pop("HAERYONG_REQUIRED_TEST_STAGE", None)
    collect_env.pop("HAERYONG_CONTRACT_REPORT", None)
    log = work / f"pytest-{label}-collect.log"
    completed = subprocess.run(args, cwd=ROOT, env=collect_env, capture_output=True, text=True, timeout=120)
    stdout = completed.stdout or ""
    stderr = completed.stderr or ""
    log.write_text(stdout + stderr, encoding="utf-8")
    if completed.returncode == 5:
        return 0
    if (
        completed.returncode == 4
        and "no tests collected" in stdout
        and "ERROR: Selected contract suite collected no tests" in stderr
    ):
        return 0
    if completed.returncode != 0:
        raise CheckFailure(
            f"Required pytest collection failed for {label} (exit {completed.returncode}); private log={log}"
        )
    return 1


def pytest_suite(layer, paths, work, env, keep_going=False, *, marker_expr=None, is_e2e=None, allow_empty=False, use_xdist=None):
    e2e_mode = (layer == "e2e") if is_e2e is None else bool(is_e2e)
    xdist_enabled = e2e_mode if use_xdist is None else bool(use_xdist)
    offset = port_band_offset(env)
    if allow_empty and marker_expr:
        found = _pytest_collect_count(paths, marker_expr, work, env, layer)
        if found == 0:
            (work / f"pytest-{layer}.enrolled.json").write_text(
                json.dumps({"layer": layer, "marker": marker_expr, "enrolled": 0}, indent=2) + "\n"
            )
            print(f"pytest-{layer}: 0 enrolled for -m {marker_expr!r}; succeeded", flush=True)
            return
    progress = work / f"pytest-{layer}.progress.log"
    args = [sys.executable, "-B", "-m", "pytest", "--strict-config", "--strict-markers", "-W", "error",
            "--haeryong-progress", str(progress),
            "--basetemp", str(work / "pytest-tmp"), f"--junitxml={work / ('pytest-'+layer+'.xml')}"]
    if marker_expr:
        args.extend(["-m", marker_expr])
    args.extend(paths)
    if xdist_enabled:
        args[4:4] = ["-p", "xdist", "-n", str(parallel_workers()), "--dist", "worksteal", "--max-worker-restart=0"]
    if not keep_going:
        args.insert(4, "-x")
    command(args, work / f"pytest-{layer}.log",
            env | {"HAERYONG_TEST_PORT_BAND_OFFSET": str(offset)},
            timeout=8100 if e2e_mode else 180,
            progress=progress)


def build_e2e_binaries(bin_dir, env):
    bin_dir.mkdir(mode=0o700, parents=True, exist_ok=True)
    for name, package in (("haeryong", "./cmd/haeryong"), ("f12", "./tests/fixtures/f12")):
        command(
            ["go", "build", "-race", "-o", str(bin_dir / name), package],
            bin_dir / f"build-{name}.log",
            env,
            timeout=120,
        )
    return bin_dir


def resolve_browser_cli(env):
    configured = env.get("HAERYONG_BROWSER_CLI", "").strip()
    if configured:
        candidate = Path(configured)
        if not candidate.is_file() or not os.access(candidate, os.X_OK):
            raise CheckFailure(f"HAERYONG_BROWSER_CLI is not executable: {candidate}")
        return str(candidate.resolve())
    found = shutil.which("playwright-cli", path=env.get("PATH"))
    if not found:
        raise CheckFailure(
            "playwright-cli not found on PATH; set HAERYONG_BROWSER_CLI or install playwright-cli"
        )
    return str(Path(found).resolve())


def verify_deploy_system_reports(work):
    problems = []
    for name in DEPLOY_SYSTEM_REQUIRED_REPORTS:
        path = work / name
        if not path.is_file() or path.is_symlink():
            problems.append(f"{name}: missing")
            continue
        raw = path.read_bytes()
        if not raw.strip():
            problems.append(f"{name}: empty")
            continue
        try:
            parsed = json.loads(raw)
        except ValueError as error:
            problems.append(f"{name}: invalid JSON ({error})")
            continue
        if not isinstance(parsed, (dict, list)) or not parsed:
            problems.append(f"{name}: empty JSON payload")
    if problems:
        raise CheckFailure(
            "deploy-e2e-system required workload reports missing or invalid: " + "; ".join(problems)
        )


def _check_e2e_prerequisites():
    host = (platform.system(), platform.machine())
    if host not in {("Darwin", "arm64"), ("Linux", "aarch64"), ("Linux", "arm64")}:
        raise RuntimeError("Required E2E native runtime: macOS or Linux ARM64")
    compiler = subprocess.check_output(["go", "env", "CC"], text=True).strip()
    if not shutil.which(compiler):
        raise RuntimeError("Native C compiler is required for race instrumentation")


def _make_stage_work(root, subdir):
    work = root / subdir
    work.mkdir(mode=0o700)
    (work / "tmp").mkdir(mode=0o700)
    return work


def _stage_env(base_env, work, required_stage, substage, *, e2e_bin_dir=None):
    env = dict(base_env)
    # Reports and normal scratch keep the run root. Daemon fixtures allocate
    # their socket-bearing profiles separately when the physical path is long.
    env["TMPDIR"] = str(work / "tmp")
    env["HAERYONG_TEST_STAGE_DIR"] = str(work)
    env["HAERYONG_DOCS_TEST_TMP_ROOT"] = str(work / "tmp")
    env["HAERYONG_REQUIRED_TEST_STAGE"] = required_stage
    env["HAERYONG_TEST_SUBSTAGE"] = substage
    env["HAERYONG_CONTRACT_REPORT"] = str(work / "contracts.json")
    env["HAERYONG_TASK005_WORKLOAD_REPORT"] = str(work / "f12.json")
    env["HAERYONG_TASK004_WORKLOAD_REPORT"] = str(work / "f12-http.json")
    env["HAERYONG_TASK004_CROSSVOLUME_REPORT"] = str(work / "crossvolume.json")
    env["HAERYONG_SC20_REPORT"] = str(work / "sc20.json")
    env["HAERYONG_RF07_F12_REPORT"] = str(work / "rf07-f12.json")
    env["HAERYONG_SC16_REPORT"] = str(work / "sc16.json")
    if e2e_bin_dir is not None:
        env["HAERYONG_E2E_BIN_DIR"] = str(e2e_bin_dir)
    return env


def _write_env_json(work, stage, substage, selected_go, workers, offset):
    if substage in ("deploy", "deploy-e2e", "deploy-e2e-ui"):
        scope = "Local deploy verification including real headless Chrome fixture and offline Companion readerfacade; no provider, remote CI or AMD64 runtime claim"
    else:
        scope = "Headless local tests only; no browser, provider, remote CI or AMD64 runtime claim"
    (work / "environment.json").write_text(json.dumps({
        "platform": platform.platform(),
        "python": platform.python_version(),
        "stage": stage,
        "substage": substage,
        "go_toolchain": selected_go,
        "parallel_workers": workers,
        "port_band_offset": offset,
        "scope": scope,
    }, indent=2) + "\n")


def _run_cockpit_renderer_check(work, env):
    browser_cli = resolve_browser_cli(env)
    scratch_root = work / "cockpit-renderer-scratch"
    scratch_root.mkdir(mode=0o700, exist_ok=True)
    receipt = work / "cockpit-renderer.json"
    command(
        [
            sys.executable, "-B",
            "internal/adapters/http/auth/browser/check_cockpit_renderer.py",
            "--race",
            "--browser-cli", browser_cli,
            "--scratch-root", str(scratch_root),
            "--receipt", str(receipt),
        ],
        work / "cockpit-renderer.log",
        env,
        timeout=300,
    )
    try:
        payload = json.loads(receipt.read_text(encoding="utf-8"))
    except (OSError, ValueError) as error:
        raise CheckFailure("cockpit-renderer receipt unavailable or malformed") from error
    if not isinstance(payload, dict) or payload.get("passed") is not True:
        raise CheckFailure("cockpit-renderer receipt did not report passed=true")


def _run_e2e_pair(root, base_env, selected_go, workers, offset, keep_going, *, deploy=False, parent_work=None, prebuilt_bin_dir=None):
    _check_e2e_prerequisites()
    prefix = "deploy-e2e" if deploy else "e2e"
    e2e_work = parent_work if parent_work is not None else _make_stage_work(root, prefix)
    _write_env_json(e2e_work, "e2e", prefix, selected_go, workers, offset)
    bin_env = _stage_env(base_env, e2e_work, "e2e", prefix)
    checks = Checks(e2e_work, keep_going)
    if deploy:
        checks.run(f"{prefix}-browser-cli", lambda: resolve_browser_cli(base_env))
        if checks.failures and not keep_going:
            return checks.failures
    if prebuilt_bin_dir is not None:
        bin_dir = Path(prebuilt_bin_dir)
    else:
        bin_dir = e2e_work / "bin"
        checks.run(f"{prefix}-build", lambda: build_e2e_binaries(bin_dir, bin_env))
        if checks.failures and not keep_going:
            return checks.failures
    missing = [name for name in ("haeryong", "f12") if not (bin_dir / name).is_file()]
    if missing:
        def _fail_missing():
            raise CheckFailure(f"Required E2E binaries missing in {bin_dir}: {', '.join(missing)}")
        checks.run(f"{prefix}-binaries", _fail_missing)
        return checks.failures

    sys_name = f"{prefix}-system"
    ui_name = f"{prefix}-ui"
    sys_work = _make_stage_work(root, sys_name)
    _write_env_json(sys_work, "e2e", sys_name, selected_go, workers, offset)
    sys_env = _stage_env(base_env, sys_work, "e2e", sys_name, e2e_bin_dir=bin_dir)
    sys_marker = "e2e_system and deploy" if deploy else "e2e_system and not deploy"
    sys_checks = Checks(sys_work, keep_going)
    print(f"Stage {sys_name}; private artifacts={sys_work}", flush=True)
    sys_checks.run(
        f"pytest-{sys_name}",
        lambda: pytest_suite(sys_name, ["tests/e2e"], sys_work, sys_env, keep_going,
                             marker_expr=sys_marker, is_e2e=True, use_xdist=not deploy),
    )
    if deploy:
        sys_checks.run(f"{sys_name}-reports", lambda: verify_deploy_system_reports(sys_work))
    if sys_checks.failures:
        checks.failures.extend(sys_checks.failures)
        if not keep_going:
            return checks.failures
    else:
        print(f"Stage {sys_name} passed", flush=True)

    ui_work = _make_stage_work(root, ui_name)
    _write_env_json(ui_work, "e2e", ui_name, selected_go, workers, offset)
    ui_env = _stage_env(base_env, ui_work, "e2e", ui_name, e2e_bin_dir=bin_dir)
    ui_marker = "e2e_ui and deploy" if deploy else "e2e_ui and not deploy"
    ui_checks = Checks(ui_work, keep_going)
    print(f"Stage {ui_name}; private artifacts={ui_work}", flush=True)
    ui_checks.run(
        f"pytest-{ui_name}",
        lambda: pytest_suite(ui_name, ["tests/e2e"], ui_work, ui_env, keep_going,
                             marker_expr=ui_marker, is_e2e=True, allow_empty=deploy),
    )
    if deploy:
        ui_checks.run(
            "desktop-readerfacade",
            lambda: command(
                ["go", "test", "-race", "-count=1", "./readerfacade/..."],
                ui_work / "desktop-readerfacade.log",
                ui_env,
                timeout=300,
                cwd=ROOT / "desktop",
            ),
        )
        ui_checks.run(
            "cockpit-renderer",
            lambda: _run_cockpit_renderer_check(ui_work, ui_env),
        )
    if ui_checks.failures:
        checks.failures.extend(ui_checks.failures)
    else:
        print(f"Stage {ui_name} passed", flush=True)
    return checks.failures


STAGE_CHOICES = [
    "new-run",
    "prepare",
    "unit",
    "int",
    "integration",
    "e2e-system",
    "e2e-ui",
    "e2e",
    "deploy-prepare",
    "deploy-unit",
    "deploy-int",
    "deploy-e2e-system",
    "deploy-e2e-ui",
    "deploy-e2e",
    "deploy",
]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("stage", choices=STAGE_CHOICES)
    parser.add_argument("--keep-going", action="store_true", help="continue independent checks; retain every failure")
    args = parser.parse_args()
    if args.stage == "new-run":
        print(new_run())
        return 0
    if os.environ.get("PYTEST_ADDOPTS"):
        raise RuntimeError("PYTEST_ADDOPTS must be unset for the canonical required stages")
    if os.environ.get("HAERYONG_E2E_BIN_DIR"):
        raise RuntimeError("HAERYONG_E2E_BIN_DIR must be unset for the canonical required stages")
    offset = port_band_offset(os.environ)
    workers = parallel_workers()
    os.umask(0o077)
    base_env = os.environ | {"GOTOOLCHAIN": "local", "GOPROXY": "off", "GOSUMDB": "off", "GOFLAGS": "-mod=readonly",
                             "PYTEST_DISABLE_PLUGIN_AUTOLOAD": "1", "PYTHONDONTWRITEBYTECODE": "1",
                             "HAERYONG_TEST_PORT_BAND_OFFSET": str(offset)}
    os.environ.update({key: base_env[key] for key in ("GOTOOLCHAIN", "GOPROXY", "GOSUMDB", "GOFLAGS")})
    selected_go = toolchain()
    base_env.update({key: os.environ[key] for key in ("PATH", "GOROOT") if key in os.environ})
    host_os, host_arch = subprocess.check_output(["go", "env", "GOHOSTOS", "GOHOSTARCH"], env=base_env, text=True).splitlines()
    base_env.update({"GOOS": host_os, "GOARCH": host_arch, "CGO_ENABLED": "1"})
    root = run_root()

    requested = args.stage
    subdir = "int" if requested == "integration" else requested
    if requested == "deploy":
        deploy_work = _make_stage_work(root, "deploy")
        _write_env_json(deploy_work, "deploy", "deploy", selected_go, workers, offset)
        print(f"Stage deploy; private artifacts={deploy_work}", flush=True)
        failures = []
        browser_checks = Checks(deploy_work, args.keep_going)
        browser_checks.run("deploy-browser-cli", lambda: resolve_browser_cli(base_env))
        if browser_checks.failures:
            failures.extend(browser_checks.failures)
            if not args.keep_going:
                return 1

        prep_work = _make_stage_work(root, "deploy-prepare")
        _write_env_json(prep_work, "prepare", "deploy-prepare", selected_go, workers, offset)
        prep_env = _stage_env(base_env, prep_work, "prepare", "deploy-prepare")
        prep_checks = Checks(prep_work, args.keep_going)
        print(f"Stage deploy-prepare; private artifacts={prep_work}", flush=True)
        prep_checks.run("deploy-prepare", lambda: prepare(prep_work, prep_env, args.keep_going))
        if prep_checks.failures:
            failures.extend(prep_checks.failures)
            if not args.keep_going:
                return 1
        else:
            print("Stage deploy-prepare passed", flush=True)

        dryrun_path = prep_work / "layers-dryrun.json"
        dryrun_arg = dryrun_path if dryrun_path.is_file() else None

        unit_work = _make_stage_work(root, "deploy-unit")
        _write_env_json(unit_work, "unit", "deploy-unit", selected_go, workers, offset)
        unit_env = _stage_env(base_env, unit_work, "unit", "deploy-unit")
        unit_checks = Checks(unit_work, args.keep_going)
        print(f"Stage deploy-unit; private artifacts={unit_work}", flush=True)
        unit_checks.run("go-deploy-unit", lambda: go_suite("unit", unit_work, unit_env, args.keep_going,
                                                           deploy=True, report_name="deploy-unit",
                                                           dryrun_report=dryrun_arg))
        unit_checks.run("pytest-deploy-unit", lambda: pytest_suite("deploy-unit", ["tests/unit", "docs/testing/test_validate_docs.py"], unit_work, unit_env,
                                                                   args.keep_going, marker_expr="deploy",
                                                                   allow_empty=True))
        if unit_checks.failures:
            failures.extend(unit_checks.failures)
            if not args.keep_going:
                return 1
        else:
            print("Stage deploy-unit passed", flush=True)

        int_work = _make_stage_work(root, "deploy-int")
        _write_env_json(int_work, "integration", "deploy-int", selected_go, workers, offset)
        int_env = _stage_env(base_env, int_work, "integration", "deploy-int")
        int_checks = Checks(int_work, args.keep_going)
        print(f"Stage deploy-int; private artifacts={int_work}", flush=True)
        int_checks.run("go-deploy-int", lambda: go_suite("integration", int_work, int_env, args.keep_going,
                                                         deploy=True, report_name="deploy-int",
                                                         dryrun_report=dryrun_arg))
        int_checks.run("pytest-deploy-int", lambda: pytest_suite(
            "deploy-int", ["tests/contracts"],
            int_work, int_env, args.keep_going, marker_expr="deploy", allow_empty=True,
        ))
        if int_checks.failures:
            failures.extend(int_checks.failures)
            if not args.keep_going:
                return 1
        else:
            print("Stage deploy-int passed", flush=True)

        e2e_failures = _run_e2e_pair(root, base_env, selected_go, workers, offset, args.keep_going, deploy=True)
        failures.extend(e2e_failures)
        if failures:
            return 1
        print("Stage deploy passed", flush=True)
        return 0

    if requested in ("e2e", "deploy-e2e"):
        e2e_work = _make_stage_work(root, subdir)
        print(f"Stage {requested}; private artifacts={e2e_work}", flush=True)
        failures = _run_e2e_pair(
            root, base_env, selected_go, workers, offset, args.keep_going,
            deploy=(requested == "deploy-e2e"), parent_work=e2e_work,
        )
        if failures:
            return 1
        print(f"Stage {requested} passed", flush=True)
        return 0

    work = _make_stage_work(root, subdir)
    if requested in ("prepare", "deploy-prepare"):
        req_stage = "prepare"
    elif requested in ("unit", "deploy-unit"):
        req_stage = "unit"
    elif requested in ("int", "integration", "deploy-int"):
        req_stage = "integration"
    else:
        req_stage = "e2e"
    _write_env_json(work, req_stage, subdir, selected_go, workers, offset)
    env = _stage_env(base_env, work, req_stage, subdir)
    print(f"Stage {requested}; private artifacts={work}", flush=True)
    checks = Checks(work, args.keep_going)
    if requested in ("prepare", "deploy-prepare"):
        checks.run(requested, lambda: prepare(work, env, args.keep_going))
    elif requested == "unit":
        checks.run("go-unit", lambda: go_suite("unit", work, env, args.keep_going, deploy=False))
        checks.run("pytest-unit", lambda: pytest_suite("unit", ["tests/unit", "docs/testing/test_validate_docs.py"], work, env, args.keep_going,
                                                       marker_expr="not deploy"))
    elif requested == "deploy-unit":
        checks.run("go-deploy-unit", lambda: go_suite("unit", work, env, args.keep_going,
                                                      deploy=True, report_name="deploy-unit"))
        checks.run("pytest-deploy-unit", lambda: pytest_suite("deploy-unit", ["tests/unit", "docs/testing/test_validate_docs.py"], work, env,
                                                              args.keep_going, marker_expr="deploy",
                                                              allow_empty=True))
    elif requested in ("int", "integration"):
        checks.run("go-integration", lambda: go_suite("integration", work, env, args.keep_going, deploy=False))
        checks.run("pytest-integration", lambda: pytest_suite(
            "integration", ["tests/contracts"],
            work, env, args.keep_going, marker_expr="not deploy",
        ))
    elif requested == "deploy-int":
        checks.run("go-deploy-int", lambda: go_suite("integration", work, env, args.keep_going,
                                                     deploy=True, report_name="deploy-int"))
        checks.run("pytest-deploy-int", lambda: pytest_suite(
            "deploy-int", ["tests/contracts"],
            work, env, args.keep_going, marker_expr="deploy", allow_empty=True,
        ))
    elif requested in ("e2e-system", "e2e-ui", "deploy-e2e-system", "deploy-e2e-ui"):
        _check_e2e_prerequisites()
        is_deploy = requested.startswith("deploy-")
        is_ui = requested.endswith("-ui")
        if is_deploy and is_ui:
            checks.run(f"{requested}-browser-cli", lambda: resolve_browser_cli(env))
            if checks.failures and not args.keep_going:
                return 1
        bin_dir = work / "bin"
        checks.run(f"{requested}-build", lambda: build_e2e_binaries(bin_dir, env))
        if checks.failures and not args.keep_going:
            return 1
        missing = [name for name in ("haeryong", "f12") if not (bin_dir / name).is_file()]
        if missing:
            def _fail_missing():
                raise CheckFailure(f"Required E2E binaries missing in {bin_dir}: {', '.join(missing)}")
            checks.run(f"{requested}-binaries", _fail_missing)
        else:
            env["HAERYONG_E2E_BIN_DIR"] = str(bin_dir)
            marker = f"{'e2e_ui' if is_ui else 'e2e_system'} and {'deploy' if is_deploy else 'not deploy'}"
            checks.run(
                f"pytest-{requested}",
                lambda: pytest_suite(requested, ["tests/e2e"], work, env, args.keep_going,
                                     marker_expr=marker, is_e2e=True, allow_empty=(is_deploy and is_ui),
                                     use_xdist=not (is_deploy and not is_ui)),
            )
            if is_deploy and not is_ui:
                checks.run(f"{requested}-reports", lambda: verify_deploy_system_reports(work))
            if is_deploy and is_ui:
                checks.run(
                    "desktop-readerfacade",
                    lambda: command(
                        ["go", "test", "-race", "-count=1", "./readerfacade/..."],
                        work / "desktop-readerfacade.log",
                        env,
                        timeout=300,
                        cwd=ROOT / "desktop",
                    ),
                )
                checks.run(
                    "cockpit-renderer",
                    lambda: _run_cockpit_renderer_check(work, env),
                )
    if checks.failures:
        return 1
    print(f"Stage {requested} passed", flush=True)
    return 0


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, interrupt)
    signal.signal(signal.SIGINT, interrupt)
    try:
        raise SystemExit(main())
    except RunInterrupted as error:
        raise SystemExit(128 + error.signum)
    except CheckFailure as error:
        print(f"Required check failed: {error}", file=sys.stderr)
        raise SystemExit(1)
    except (RuntimeError, OSError, subprocess.SubprocessError, importlib.metadata.PackageNotFoundError) as error:
        print(f"Required test prerequisite/check failed: {error}", file=sys.stderr)
        raise SystemExit(2 if "--keep-going" in sys.argv else 1)
