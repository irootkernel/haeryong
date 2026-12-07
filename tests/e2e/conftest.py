import json
import os
import shutil
from pathlib import Path
import subprocess

import pytest

from .harness import Product, ensure_shared_artifact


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
def cleanup_private_case(tmp_path):
    yield
    # Autouse setup precedes product fixtures, so their processes close first.
    shutil.rmtree(tmp_path)


@pytest.fixture(scope="session")
def binaries(tmp_path_factory):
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
