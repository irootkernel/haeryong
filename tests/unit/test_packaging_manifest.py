"""Unit checks for macOS release compatibility manifest and owned skill metadata."""
import hashlib
import importlib.util
from pathlib import Path

import pytest
import yaml

pytestmark = pytest.mark.unit

ROOT = Path(__file__).resolve().parents[2]
BUILD_SCRIPT = ROOT / "packaging" / "build_macos.py"
OWNED_SKILL = ROOT / "skills" / "use-haeryong" / "SKILL.md"


def load_build_macos():
    assert not (ROOT / "packaging" / "__init__.py").exists(), (
        "packaging/__init__.py must not exist because .venv installs PyPI packaging"
    )
    spec = importlib.util.spec_from_file_location("haeryong_packaging_build_macos", BUILD_SCRIPT)
    assert spec is not None and spec.loader is not None
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def parse_skill_frontmatter(path):
    raw = path.read_bytes()
    text = raw.decode("utf-8")
    lines = text.splitlines()
    assert lines and lines[0] == "---"
    end = lines.index("---", 1)
    frontmatter = yaml.safe_load("\n".join(lines[1:end]))
    assert isinstance(frontmatter, dict)
    return frontmatter, hashlib.sha256(raw).hexdigest()


def synthetic_artifact_metadata(skill_version="1.4.1", skill_sha256=None):
    return {
        "binary": "0.1.1-rc.1",
        "source_revision": "candidate:" + ("b" * 64),
        "target": "darwin/arm64",
        "go": "go1.27.1",
        "local_control_api": "v1",
        "product_api": "v1",
        "package": "1.0",
        "sqlite_schema_revision": "34",
        "skill": skill_version,
        "skill_sha256": skill_sha256 or ("a" * 64),
        "codex_version": "0.164.0",
        "codex_darwin_arm64_sha256": "f" * 64,
    }


def test_owned_skill_frontmatter_matches_companion_skills_declaration():
    module = load_build_macos()
    frontmatter, skill_sha = parse_skill_frontmatter(OWNED_SKILL)
    metadata = frontmatter.get("metadata")
    assert isinstance(metadata, dict)
    assert frontmatter.get("name") == "use-haeryong"
    assert metadata.get("version") == "1.4.1"

    raw_companions = metadata.get("companion_skills", "")
    assert isinstance(raw_companions, str)
    declared_names = [name.strip() for name in raw_companions.split(",") if name.strip()]
    assert declared_names == ["stack-diagram"]

    manifest = module.compatibility_manifest(
        artifact_metadata=synthetic_artifact_metadata(
            skill_version=metadata["version"],
            skill_sha256=skill_sha,
        ),
        source_commit="c" * 40,
        source_is_review_candidate=True,
        wails_version="v3.0.0-alpha.0",
        node_version="v26.7.0",
        xcode_version=["Xcode 16.0", "Build version 16A242d"],
        headless_sha256="d" * 64,
        companion_version="0.1.1-rc.1",
        companion_sha256="e" * 64,
    )
    assert [entry["name"] for entry in manifest["companion_skills"]] == declared_names


def test_compatibility_manifest_emits_additive_companion_skills_and_preserves_bundled_skill():
    module = load_build_macos()
    artifact = synthetic_artifact_metadata(
        skill_version="1.4.1",
        skill_sha256="0123456789abcdef" * 4,
    )
    manifest = module.compatibility_manifest(
        artifact_metadata=artifact,
        source_commit="1" * 40,
        source_is_review_candidate=False,
        wails_version="v3.0.0-alpha.0",
        node_version="v26.7.0",
        xcode_version=["Xcode 16.0", "Build version 16A242d"],
        headless_sha256="2" * 64,
        companion_version="0.1.1",
        companion_sha256="3" * 64,
    )

    assert manifest == {
        "schema": "haeryong-macos-distribution/v1",
        "artifact_metadata": artifact,
        "source_commit": "1" * 40,
        "source_is_review_candidate": False,
        "wails": "v3.0.0-alpha.0",
        "node": "v26.7.0",
        "xcode": ["Xcode 16.0", "Build version 16A242d"],
        "build_tool_observation": "Node and Xcode versions describe this build host",
        "supported_runtime": ["darwin/arm64"],
        "ai_default_enabled": False,
        "bundled_skill": {
            "path": "skills/use-haeryong/SKILL.md",
            "version": artifact["skill"],
            "sha256": artifact["skill_sha256"],
        },
        "companion_skills": [
            {
                "name": "stack-diagram",
                "repository": "https://github.com/caru-ini/stack-diagram",
                "skill_path": "skills/stack-diagram",
                "scope": "authoring_host",
                "used_by": "use-haeryong",
                "optional": True,
                "purposes": ["plan", "result_report"],
                "optional_purposes": ["explanation", "investigation"],
                "bundled": False,
                "installed_by_haeryong": False,
            }
        ],
        "provider_limitations": [
            "AI features are disabled by default (ai.enabled: false); Codex is optional and only required after opt-in",
            "Codex support requires the recorded Darwin ARM64 version and binary SHA-256",
            "Unpinned upgrades and other host targets have no provider qualification",
        ],
        "provider_binary_bundled": False,
        "distribution_signing": "none",
        "notarization": "not_performed",
        "headless_sha256": "2" * 64,
        "companion": {
            "version": "0.1.1",
            "sha256": "3" * 64,
            "build_tags": ["production"],
        },
    }

    # Mutating returned structures must not leak into subsequent calls or inputs.
    manifest["companion_skills"][0]["purposes"].append("mutated")
    manifest["artifact_metadata"]["skill"] = "9.9.9"
    assert artifact["skill"] == "1.4.1"
    second = module.compatibility_manifest(
        artifact_metadata=artifact,
        source_commit="1" * 40,
        source_is_review_candidate=False,
        wails_version="v3.0.0-alpha.0",
        node_version="v26.7.0",
        xcode_version=["Xcode 16.0", "Build version 16A242d"],
        headless_sha256="2" * 64,
        companion_version="0.1.1",
        companion_sha256="3" * 64,
    )
    assert second["companion_skills"][0]["purposes"] == ["plan", "result_report"]


def test_owned_skill_frontmatter_metadata_and_bundled_sha256_parity():
    import re
    module = load_build_macos()
    frontmatter, skill_sha = parse_skill_frontmatter(OWNED_SKILL)
    assert frontmatter.get("name") == "use-haeryong"
    assert isinstance(frontmatter.get("description"), str) and frontmatter["description"].strip()
    metadata = frontmatter.get("metadata")
    assert isinstance(metadata, dict)
    version = metadata.get("version")
    assert isinstance(version, str) and re.fullmatch(r"\d+\.\d+\.\d+", version)
    assert re.fullmatch(r"[0-9a-f]{64}", skill_sha)
    artifact = synthetic_artifact_metadata(skill_version=version, skill_sha256=skill_sha)
    manifest = module.compatibility_manifest(
        artifact_metadata=artifact,
        source_commit="c" * 40,
        source_is_review_candidate=True,
        wails_version="v3.0.0-alpha.0",
        node_version="v26.7.0",
        xcode_version=["Xcode 16.0", "Build version 16A242d"],
        headless_sha256="d" * 64,
        companion_version="0.1.1-rc.1",
        companion_sha256="e" * 64,
    )
    assert manifest["bundled_skill"] == {
        "path": "skills/use-haeryong/SKILL.md",
        "version": version,
        "sha256": skill_sha,
    }
