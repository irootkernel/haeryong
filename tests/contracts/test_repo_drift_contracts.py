"""Static repository drift contracts (moved from Go unit tests so Go unit/int stay 100% disk-free).

Covers:
1. config-default.json <-> internal/application/storage/defaults.json exact byte parity.
2. RF07-REV 7-file SHA-256 coupling pin against domain.ReferenceRevision / SearchExtractorRevision.
3. frontend/ sources <-> internal/webassets/dist/assets.manifest.json and frontend/consumable/ drift gate.
"""

from __future__ import annotations

import hashlib
import json
import re
from pathlib import Path

import pytest

pytestmark = pytest.mark.integration

ROOT = Path(__file__).resolve().parents[2]

BUNDLE_FORBIDDEN = [
    "wails",
    "window.runtime",
    "@wailsapp",
    "NATIVE_TRANSPORT_NOT_IMPLEMENTED",
    "HAEYONG_NATIVE_TRANSPORT_BOUND",
    "haeryongNativeCall",
    "cockpit_screens_host",
    "HAERYONG_COCKPIT_SCREENS_FIXTURE",
]


def test_config_default_contract_matches_embedded_storage_defaults() -> None:
    contract_bytes = (ROOT / "tests/contracts/config-default.json").read_bytes()
    storage_bytes = (ROOT / "internal/application/storage/defaults.json").read_bytes()
    assert contract_bytes == storage_bytes, (
        "tests/contracts/config-default.json drifted from internal/application/storage/defaults.json"
    )
    decoded = json.loads(contract_bytes.decode("utf-8"))
    assert decoded["ai"]["enabled"] is False


def test_rf07_rev_7_file_source_hash_matches_reference_revision_pin() -> None:
    approved = {
        1: (2, "fb4cfbe4c18ee2b158692ccf843ee354e4c00ff019262c59b49d7892c372c767"),
        2: (2, "85b7011db1b11bd0add1c440a7c6e3a5e9ba3e6e3121ab1f938ba4a36984fcb2"),
        3: (2, "8aef2bb9d031ec681fe76d09c6b4fab4869ea9a725a849aff5095cae7e9d50cb"),
    }
    domain_files = sorted((ROOT / "internal/domain").glob("*.go"))
    ref_rev = None
    search_rev = None
    for path in domain_files:
        text = path.read_text(encoding="utf-8")
        m_ref = re.search(r"\bReferenceRevision\s*(?:int64\s*)?=\s*(\d+)", text)
        if m_ref:
            ref_rev = int(m_ref.group(1))
        m_search = re.search(r"\bSearchExtractorRevision\s*(?:int64\s*)?=\s*(\d+)", text)
        if m_search:
            search_rev = int(m_search.group(1))
    assert ref_rev in approved, f"Unreviewed domain.ReferenceRevision={ref_rev!r}"
    want_search, want_digest = approved[ref_rev]
    assert search_rev == want_search, (
        f"advance ReferenceRevision with SearchExtractorRevision={search_rev}"
    )

    h = hashlib.sha256()
    for rel in [
        "internal/application/search/extract.go",
        "internal/application/search/element_stack.go",
        "internal/application/search/normalize.go",
        "internal/application/referencecodec/decoder.go",
        "internal/application/references/manifest.go",
        "internal/application/jsonstream/json.go",
        "internal/domain/html.go",
    ]:
        raw = (ROOT / rel).read_bytes()
        h.update((rel + "\x00").encode("utf-8"))
        h.update(raw)
    assert h.hexdigest() == want_digest, "advance ReferenceRevision with anchor/parser changes"


def _frontend_inputs_digest() -> tuple[str, int]:
    frontend = ROOT / "frontend"
    fixed = [
        "index.html",
        "native.html",
        "package.json",
        "package-lock.json",
        "tsconfig.json",
        "vite.config.ts",
        "vite.native.config.ts",
        "vite.loader.config.ts",
        "vite.screens.config.ts",
        "screens-interface-lock.json",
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


def test_committed_webassets_and_consumable_match_frontend_inputs() -> None:
    manifest = json.loads(
        (ROOT / "internal/webassets/dist/assets.manifest.json").read_text(encoding="utf-8")
    )
    assert manifest["kind"] == "haeryong-webassets/v1"
    digest, count = _frontend_inputs_digest()
    assert count == manifest["input_files"]
    assert digest == manifest["inputs_digest"], (
        "frontend sources drifted from committed dist; run frontend/check_build.py --regenerate"
    )

    frontend = ROOT / "frontend"
    output = frontend / "consumable"
    c_manifest = json.loads((output / "manifest.json").read_text(encoding="utf-8"))
    assert c_manifest["kind"] == "haeryong-consumable/v1"
    assert c_manifest["inputs_digest"] == digest

    lock = json.loads((frontend / "screens-interface-lock.json").read_text(encoding="utf-8"))
    assert lock["version"] == c_manifest["version"]
    assert lock["version"] in lock["interfaces"]
    for ver, dig in lock["interfaces"].items():
        assert re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", ver)
        assert re.fullmatch(r"sha256:[0-9a-f]{64}", dig)

    decl = (frontend / "src/client/host-contract.d.ts").read_bytes()
    emitted = (output / "index.d.ts").read_bytes()
    assert emitted == decl
    iface_hash = "sha256:" + hashlib.sha256(decl).hexdigest()
    assert lock["interfaces"][lock["version"]] == iface_hash
    assert c_manifest["interface_sha256"] == iface_hash

    names = ["index.d.ts", "index.mjs", "screens.css", "screens.json"]
    inventory = sorted(p.name for p in output.iterdir() if p.is_file())
    assert inventory == ["index.d.ts", "index.mjs", "manifest.json", "screens.css", "screens.json"]
    assert len(c_manifest["files"]) == len(names)

    build_h = hashlib.sha256()
    for name in names:
        raw = (output / name).read_bytes()
        dig = hashlib.sha256(raw).hexdigest()
        assert c_manifest["files"][name] == dig, name
        build_h.update(f"{name}\x00{dig}\n".encode("utf-8"))
        if name == "index.mjs":
            text = raw.decode("utf-8")
            for marker in [*BUNDLE_FORBIDDEN, "NativeHaeryongClient"]:
                assert marker not in text, f"forbidden marker {marker}"
            assert not re.search(
                r"""(^|[;{}\n])\s*import(\s|['"{*])|\bimport\s*\(|\bexport\s*(\{[^}]*\}|\*[^;\n]*)\s*from\s*['"]""",
                text,
            ), "consumable ESM imports external code"
            m = re.search(r"(?m)^export\s*\{([^{}]*)\}\s*;?\s*\Z", text)
            assert m is not None, "consumable ESM has no export list"
            exported = {
                part.split()[-1]
                for part in m.group(1).split(",")
                if part.strip()
            }
            assert "mountHaeryongScreens" in exported
            assert "mountHaeryongViewer" in exported

    assert c_manifest["build_sha256"] == "sha256:" + build_h.hexdigest()
