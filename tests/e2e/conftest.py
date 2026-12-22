from contextlib import nullcontext
import hashlib
import json
import os
import re
import shutil
import stat
from pathlib import Path
import subprocess
import sys
import tempfile

import pytest

from .harness import Product, begin_case_scratch_scope, end_case_scratch_scope, ensure_shared_artifact

_FAILURE_OUTCOMES_KEY = pytest.StashKey()
_CASE_STATE_KEY = pytest.StashKey()


@pytest.hookimpl(hookwrapper=True)
def pytest_runtest_makereport(item, call):
    outcome = yield
    report = outcome.get_result()
    outcomes = item.stash.setdefault(_FAILURE_OUTCOMES_KEY, {"failed": False, "phases": {}})
    outcomes["phases"][call.when] = report.outcome
    if report.failed:
        outcomes["failed"] = True


def _chmod_0700_best_effort(path):
    try:
        os.chmod(path, 0o700)
    except OSError:
        pass


def _emit_unblocked(config, message):
    capman = config.pluginmanager.getplugin("capturemanager")
    unblocked = capman.global_and_fixture_disabled() if capman is not None else nullcontext()
    with unblocked:
        sys.stderr.write(message)
        sys.stderr.flush()


@pytest.hookimpl(hookwrapper=True)
def pytest_runtest_teardown(item, nextitem):
    outcome = yield
    state = item.stash.get(_CASE_STATE_KEY, None)
    if state is None:
        return
    del item.stash[_CASE_STATE_KEY]
    tmp_path = state["tmp_path"]
    scratches = state["scratches"]
    end_case_scratch_scope(state["previous_scope"])
    outcomes = item.stash.get(_FAILURE_OUTCOMES_KEY, {"failed": False, "phases": {}})
    failed = bool(outcomes.get("failed")) or (outcome.excinfo is not None)
    if not failed:
        for scratch_path, finalizer in scratches:
            if finalizer is not None:
                finalizer.detach()
            if scratch_path.exists():
                shutil.rmtree(scratch_path, ignore_errors=False)
        if tmp_path.exists():
            shutil.rmtree(tmp_path)
        return

    incomplete = []
    failure_dir = None
    try:
        failure_dir = _node_failure_dir(item.nodeid)
    except OSError:
        for scratch_path, finalizer in scratches:
            if finalizer is not None:
                finalizer.detach()
            if scratch_path.exists():
                _chmod_0700_best_effort(scratch_path)
                incomplete.append(str(scratch_path))
        if tmp_path.exists():
            _chmod_0700_best_effort(tmp_path)
            incomplete.append(str(tmp_path))
        msg = "Retained E2E failure artifacts (failure dir creation failed; originals preserved): " + ", ".join(incomplete) + "\n"
        _emit_unblocked(item.config, msg)
        return

    if tmp_path.exists():
        try:
            _copy_tree_best_effort(tmp_path, failure_dir / "case")
            shutil.rmtree(tmp_path)
        except OSError:
            _chmod_0700_best_effort(tmp_path)
            incomplete.append(str(tmp_path))

    if scratches:
        profiles_dir = failure_dir / "profiles"
        profiles_ready = False
        try:
            profiles_dir.mkdir(mode=0o700, exist_ok=True)
            os.chmod(profiles_dir, 0o700)
            profiles_ready = True
        except OSError:
            profiles_ready = False
        for idx, (scratch_path, finalizer) in enumerate(scratches, 1):
            if finalizer is not None:
                finalizer.detach()
            if not scratch_path.exists():
                continue
            if not profiles_ready:
                _chmod_0700_best_effort(scratch_path)
                incomplete.append(str(scratch_path))
                continue
            dest = profiles_dir / f"{idx}-{scratch_path.name}"
            try:
                _copy_tree_best_effort(scratch_path, dest)
                shutil.rmtree(scratch_path, ignore_errors=False)
            except OSError:
                _chmod_0700_best_effort(scratch_path)
                incomplete.append(str(scratch_path))

    message = f"Retained E2E failure artifacts: {failure_dir}\n"
    if incomplete:
        message += "Incomplete failure artifact copy; originals preserved (0700): " + ", ".join(incomplete) + "\n"
    _emit_unblocked(item.config, message)


def _failures_root():
    configured = os.environ.get("HAERYONG_TEST_STAGE_DIR")
    if configured:
        root = Path(configured) / "failures"
    else:
        root = Path(tempfile.gettempdir()) / f"haeryong-e2e-failures-{os.getuid()}"
    if root.exists() and (root.is_symlink() or not root.is_dir() or root.stat().st_uid != os.getuid()):
        root = Path(tempfile.mkdtemp(prefix=f"haeryong-e2e-failures-{os.getuid()}-"))
    else:
        root.mkdir(mode=0o700, parents=True, exist_ok=True)
    os.chmod(root, 0o700)
    return root


def _node_failure_dir(nodeid):
    sanitized = re.sub(r"[^A-Za-z0-9._-]+", "_", nodeid).strip("_")[:80] or "case"
    digest = hashlib.sha256(nodeid.encode("utf-8", errors="replace")).hexdigest()[:12]
    parent = _failures_root()
    candidate = parent / f"{sanitized}-{digest}"
    try:
        candidate.mkdir(mode=0o700, exist_ok=False)
        target = candidate
    except FileExistsError:
        target = Path(tempfile.mkdtemp(prefix=f"{sanitized}-{digest}-", dir=parent))
    os.chmod(target, 0o700)
    return target


def _ignore_sockets(directory, names):
    ignored = set()
    for name in names:
        path = os.path.join(directory, name)
        try:
            if stat.S_ISSOCK(os.lstat(path).st_mode):
                ignored.add(name)
        except OSError:
            pass
    return ignored


def _copy_tree_best_effort(src, dst):
    shutil.copytree(src, dst, symlinks=True, ignore_dangling_symlinks=True, ignore=_ignore_sockets)


def pytest_collection_modifyitems(items):
    """Place the two canonical F12 cases at the heads of separate xdist
    --dist worksteal worker slices so they execute concurrently without
    forcing unrelated heavy tests into the exact same startup burst."""
    if len(items) < 4:
        return
    anchors = (
        "test_canonical_f12_response_loss_resume_cursor_range_download_and_restart",
        "test_canonical_f12_streamed_http_import_checkpoint_and_restart",
    )
    pinned = {}
    rest = []
    for item in items:
        if item.name in anchors and item.name not in pinned:
            pinned[item.name] = item
        else:
            rest.append(item)
    if len(pinned) < 2:
        return
    ordered_pins = [pinned[name] for name in anchors]
    n_total = len(items)
    slots = [0, n_total // 4]
    result = [None] * n_total
    for idx, pin in zip(slots, ordered_pins):
        result[idx] = pin
    it = iter(rest)
    for i in range(n_total):
        if result[i] is None:
            result[i] = next(it)
    items[:] = result


def shared_artifact_root(tmp_path_factory):
    """Return a run-scoped directory shared across xdist workers without using worker_id fixture."""
    base = tmp_path_factory.getbasetemp()
    if os.environ.get("PYTEST_XDIST_WORKER"):
        return base.parent / "haeryong-shared"
    return base / "haeryong-shared"


@pytest.fixture(autouse=True)
def cleanup_private_case(request, tmp_path):
    request.node.stash.setdefault(_FAILURE_OUTCOMES_KEY, {"failed": False, "phases": {}})
    previous_scope, scratches = begin_case_scratch_scope()
    request.node.stash[_CASE_STATE_KEY] = {
        "tmp_path": tmp_path,
        "scratches": scratches,
        "previous_scope": previous_scope,
    }
    yield


@pytest.fixture(scope="session")
def binaries(tmp_path_factory):
    prebuilt = os.environ.get("HAERYONG_E2E_BIN_DIR")
    if prebuilt:
        output = Path(prebuilt)
        if not (output / "haeryong").is_file() or not (output / "f12").is_file():
            raise RuntimeError(f"HAERYONG_E2E_BIN_DIR is missing haeryong or f12 binary: {output}")
        return output
    root = Path(__file__).resolve().parents[2]
    output = shared_artifact_root(tmp_path_factory) / "binaries"
    env = os.environ | {"GOTOOLCHAIN": "local", "GOPROXY": "off", "GOSUMDB": "off", "GOFLAGS": "-mod=readonly"}
    for name, package in [("haeryong", "./cmd/haeryong"), ("f12", "./tests/fixtures/f12")]:
        def build_binary(staging, _target, pkg=package):
            subprocess.run(["go", "build", "-race", "-o", str(staging), pkg],
                           cwd=root, env=env, check=True, timeout=120, capture_output=True)
        ensure_shared_artifact(output, name, build_binary)
    return output


@pytest.fixture
def product(binaries, tmp_path):
    value = Product(binaries / "haeryong", tmp_path)
    try:
        value.initialize()
        value.start()
        yield value
    finally:
        value.close()


@pytest.fixture
def owner(product):
    return product.owner()


@pytest.fixture(scope="session")
def canonical_f12(binaries, tmp_path_factory):
    shared = shared_artifact_root(tmp_path_factory)

    def generate_f12(staging, target):
        subprocess.run([str(binaries / "f12"), str(staging)], check=True, timeout=30, capture_output=True)
        manifest_path = staging / "manifest.json"
        data = json.loads(manifest_path.read_text(encoding="utf-8"))
        data["archive"] = str((target / "large-result.zip").resolve())
        manifest_path.write_text(json.dumps(data), encoding="utf-8")

    root = ensure_shared_artifact(shared, "canonical-f12", generate_f12)
    value = json.loads((root / "manifest.json").read_text(encoding="utf-8"))
    assert Path(value["archive"]).is_file()
    assert value["archive_bytes"] == 12_768_177
    assert value["expanded_bytes"] == 55_050_821
    assert len(value["files"]) == 1027
    return value
