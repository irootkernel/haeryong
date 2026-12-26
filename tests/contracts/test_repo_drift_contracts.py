"""Static repository drift contracts (Node-free; Go unit/int stay 100% disk-free).

Covers:
1. config-default.json <-> internal/application/storage/defaults.json exact byte parity.
2. frontend/ loader sources <-> internal/webassets/dist/assets.manifest.json and
   internal/webassets/dist/renderer/loader.js drift gate (haeryong-loader-v3).
3. Enforcement that retired Companion (desktop/), web screen sources, and
   frontend/consumable/ remain absent (TASK-015-03 / D53).
"""

from __future__ import annotations

import hashlib
import json
from pathlib import Path

import pytest

pytestmark = pytest.mark.integration

ROOT = Path(__file__).resolve().parents[2]

LOADER_REL = "renderer/loader.js"
LOADER_VERSION = "haeryong-loader-v3"

BUNDLE_FORBIDDEN = [
    "wails",
    "window.runtime",
    "@wailsapp",
    "NATIVE_TRANSPORT_NOT_IMPLEMENTED",
    "HAEYONG_NATIVE_TRANSPORT_BOUND",
    "haeryongNativeCall",
    "cockpit_screens_host",
    "HAERYONG_COCKPIT_SCREENS_FIXTURE",
    "haeryong-session-defaults",
    "mountHaeryongScreens",
    "mountHaeryongViewer",
]


def test_config_default_contract_matches_embedded_storage_defaults() -> None:
    contract_bytes = (ROOT / "tests/contracts/config-default.json").read_bytes()
    storage_bytes = (ROOT / "internal/application/storage/defaults.json").read_bytes()
    assert contract_bytes == storage_bytes, (
        "tests/contracts/config-default.json drifted from internal/application/storage/defaults.json"
    )
    decoded = json.loads(contract_bytes.decode("utf-8"))
    assert decoded["ai"]["enabled"] is False


def _loader_inputs_digest() -> tuple[str, int]:
    frontend = ROOT / "frontend"
    fixed = [
        "package.json",
        "package-lock.json",
        "tsconfig.json",
        "vite.loader.config.ts",
    ]
    files = [frontend / name for name in fixed]
    src_dir = frontend / "src"
    for p in src_dir.rglob("*"):
        if ".omc" in p.parts:
            continue
        if p.is_file():
            files.append(p)
    files.sort(key=lambda p: str(p))
    h = hashlib.sha256()
    for p in files:
        rel = p.relative_to(frontend).as_posix()
        h.update(rel.encode("utf-8"))
        h.update(b"\x00")
        h.update(p.read_bytes())
        h.update(b"\x00")
    return h.hexdigest(), len(files)


def test_committed_renderer_loader_matches_frontend_inputs_and_retires_screens_and_companion() -> None:
    dist = ROOT / "internal/webassets/dist"
    manifest = json.loads((dist / "assets.manifest.json").read_text(encoding="utf-8"))
    assert manifest["kind"] == "haeryong-webassets/v1"
    assert manifest["loader_version"] == LOADER_VERSION

    digest, count = _loader_inputs_digest()
    assert count == manifest["input_files"]
    assert digest == manifest["inputs_digest"], (
        "frontend loader sources drifted from committed dist; run frontend/check_build.py --regenerate"
    )

    loader_path = dist / LOADER_REL
    assert loader_path.is_file()
    raw = loader_path.read_bytes()
    loader_sha = hashlib.sha256(raw).hexdigest()
    assert manifest["files"] == {LOADER_REL: loader_sha}

    actual_dist = sorted(
        p.relative_to(dist).as_posix()
        for p in dist.rglob("*")
        if p.is_file()
    )
    assert actual_dist == ["assets.manifest.json", LOADER_REL]

    text = raw.decode("utf-8")
    assert "haeryong.viewer.session.v1:" in text
    assert "context.transfer.begin" in text
    for marker in BUNDLE_FORBIDDEN:
        assert marker not in text, f"forbidden marker {marker} in renderer loader"

    # Retired surfaces (TASK-015-03 / D53): Companion, consumable screens, and shell assets stay absent.
    for retired in (
        "desktop",
        "frontend/consumable",
        "frontend/screens-interface-lock.json",
        "frontend/index.html",
        "frontend/native.html",
        "frontend/harness.html",
        "frontend/vite.config.ts",
        "frontend/vite.native.config.ts",
        "frontend/vite.harness.config.ts",
        "frontend/vite.screens.config.ts",
        "frontend/src/app",
        "frontend/src/client",
        "internal/webassets/dist/index.html",
        "internal/webassets/dist/assets",
    ):
        assert not (ROOT / retired).exists(), f"retired path must remain absent: {retired}"
