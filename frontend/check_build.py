#!/usr/bin/env python3
"""Renderer loader (haeryong-loader-v3) build validation and regeneration.

Preparation (once, explicit, never run by validation or canonical make test):

    cd frontend && npm ci --ignore-scripts

Validation (opt-in; never installs dependencies; requires prepared node_modules):

    python3 -B frontend/check_build.py              # verify committed loader.js + manifest
    python3 -B frontend/check_build.py --regenerate # rebuild committed loader.js + manifest

Haeryong's trusted web screens and consumable React screen bundle were retired in
TASK-015-03 (EPIC-015) under the 2026-12-17 owner amendment (Gul single UI owner).
Only the unprivileged single-port opaque-sandbox renderer loader
(`haeryong-loader-v3`, served at `/__haeryong/loader.js`) remains in this workspace.

Shared input-set rule (keep in sync with tests/contracts/test_repo_drift_contracts.py):
frontend/package.json, package-lock.json, tsconfig.json, vite.loader.config.ts,
and every file under frontend/src/.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

FRONTEND = Path(__file__).resolve().parent
ROOT = FRONTEND.parent
DIST = ROOT / "internal" / "webassets" / "dist"
MANIFEST_NAME = "assets.manifest.json"
LOADER_REL = "renderer/loader.js"
LOADER_VERSION = "haeryong-loader-v3"
FORBIDDEN_LOADER_MARKERS = [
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
FIXED_INPUTS = [
    "package.json",
    "package-lock.json",
    "tsconfig.json",
    "vite.loader.config.ts",
]


def scratch_root():
    env_tmp = os.environ.get("TMPDIR", "").strip()
    if env_tmp:
        p = Path(env_tmp)
        if p.is_dir() and os.access(p, os.W_OK):
            return p
    volume = Path("/Volumes/RootKernel")
    if os.path.ismount(volume) and os.access(volume, os.W_OK):
        return volume / "tmp"
    return Path(tempfile.gettempdir())


def input_files():
    files = [FRONTEND / name for name in FIXED_INPUTS]
    for path in sorted((FRONTEND / "src").rglob("*")):
        # Keep Git-ignored .omc agent state out of build provenance.
        if path.is_file() and ".omc" not in path.relative_to(FRONTEND / "src").parts[:-1]:
            files.append(path)
    return sorted(files)


def inputs_digest():
    digest = hashlib.sha256()
    for path in input_files():
        relative = path.relative_to(FRONTEND).as_posix().encode()
        digest.update(relative)
        digest.update(b"\0")
        digest.update(path.read_bytes())
        digest.update(b"\0")
    return digest.hexdigest()


def file_digest(root, relative):
    return hashlib.sha256((root / relative).read_bytes()).hexdigest()


def dist_manifest(root):
    files = {}
    for path in sorted(root.rglob("*")):
        if path.is_file() and path.name != MANIFEST_NAME:
            rel = path.relative_to(root).as_posix()
            files[rel] = file_digest(root, rel)
    return {
        "kind": "haeryong-webassets/v1",
        "loader_version": LOADER_VERSION,
        "inputs_digest": inputs_digest(),
        "input_files": len(input_files()),
        "files": files,
    }


def run(command, timeout):
    result = subprocess.run(command, cwd=FRONTEND, capture_output=True, text=True, timeout=timeout)
    if result.returncode != 0:
        sys.stdout.write(result.stdout[-4000:])
        sys.stderr.write(result.stderr[-4000:])
        raise SystemExit(f"required command failed ({result.returncode}): {' '.join(command[:3])}")
    return result


def validate_loader_bundle(loader_path):
    if not loader_path.is_file():
        raise SystemExit(f"missing renderer loader bundle: {loader_path}")
    body = loader_path.read_text(encoding="utf-8", errors="replace")
    if "haeryong.viewer.session.v1:" not in body or "context.transfer.begin" not in body:
        raise SystemExit("renderer loader bundle missing required viewer protocol markers")
    for marker in FORBIDDEN_LOADER_MARKERS:
        if marker in body:
            raise SystemExit(f"renderer loader bundle contains forbidden marker {marker!r}")


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument(
        "--regenerate",
        action="store_true",
        help="rebuild committed internal/webassets/dist/renderer/loader.js and its manifest",
    )
    args = parser.parse_args()

    if not (FRONTEND / "node_modules" / ".bin" / "vite").exists():
        raise SystemExit(
            "frontend dependencies are not prepared; run once explicitly: cd frontend && npm ci --ignore-scripts "
            "(validation never installs dependencies)"
        )

    run([str(FRONTEND / "node_modules" / ".bin" / "tsc"), "--noEmit"], 300)
    run(["node", "--test", "src/viewer/snapshot.test.ts", "src/viewer/loader.test.ts"], 180)

    keep_scratch = None
    try:
        if args.regenerate:
            run([str(FRONTEND / "node_modules" / ".bin" / "vite"), "build", "--config", "vite.loader.config.ts"], 300)
            validate_loader_bundle(DIST / LOADER_REL)
            manifest = dist_manifest(DIST)
            if list(manifest["files"]) != [LOADER_REL]:
                raise SystemExit(f"unexpected dist inventory during regenerate: {sorted(manifest['files'])}")
            (DIST / MANIFEST_NAME).write_text(json.dumps(manifest, indent=2, sort_keys=True) + "\n")
            print(
                f"regenerated {LOADER_VERSION} {LOADER_REL} "
                f"(sha256 {manifest['files'][LOADER_REL][:12]}, inputs {manifest['inputs_digest'][:12]})"
            )
            return 0

        keep_scratch = Path(tempfile.mkdtemp(prefix="haeryong-loader-build-", dir=scratch_root()))
        out_root = keep_scratch / "dist"
        run(
            [
                str(FRONTEND / "node_modules" / ".bin" / "vite"),
                "build",
                "--config",
                "vite.loader.config.ts",
                "--outDir",
                str(out_root / "renderer"),
                "--emptyOutDir",
            ],
            300,
        )
        validate_loader_bundle(out_root / LOADER_REL)
        manifest = dist_manifest(out_root)
        if list(manifest["files"]) != [LOADER_REL]:
            raise SystemExit(f"unexpected fresh build inventory: {sorted(manifest['files'])}")

        if not DIST.is_dir() or not (DIST / MANIFEST_NAME).is_file():
            raise SystemExit("committed internal/webassets/dist or manifest is missing; run with --regenerate")
        committed_recorded = json.loads((DIST / MANIFEST_NAME).read_text(encoding="utf-8"))
        committed_actual = dist_manifest(DIST)
        if committed_recorded != manifest or committed_actual != manifest:
            raise SystemExit(
                "committed renderer loader or manifest drifted from a fresh build of these sources; "
                "run frontend/check_build.py --regenerate"
            )
        if (out_root / LOADER_REL).read_bytes() != (DIST / LOADER_REL).read_bytes():
            raise SystemExit(f"dist content drifted for {LOADER_REL}; regenerate with matching sources")

        print(
            f"verified {LOADER_VERSION} {LOADER_REL} "
            f"(sha256 {manifest['files'][LOADER_REL]}, inputs {manifest['inputs_digest'][:12]})"
        )
        return 0
    finally:
        if keep_scratch is not None and keep_scratch.exists():
            shutil.rmtree(keep_scratch, ignore_errors=True)


if __name__ == "__main__":
    raise SystemExit(main())
