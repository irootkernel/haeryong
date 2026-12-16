#!/usr/bin/env python3
"""Shared frontend build validation and regeneration.

Preparation (once, explicit, never run by validation):

    cd frontend && npm ci --ignore-scripts

Validation (never installs dependencies; requires the prepared node_modules):

    python3 -B frontend/check_build.py            # verify committed dist
    python3 -B frontend/check_build.py --regenerate   # rebuild committed dist + manifest

Verification builds into a private scratch directory and compares byte-for-byte
with the committed internal/webassets/dist, including assets.manifest.json. The
manifest records a deterministic digest of the frontend inputs; the canonical
Go test in internal/webassets recomputes that digest without Node, so editing
frontend sources without regenerating dist fails `make test`.

Shared input-set rule (keep in sync with internal/webassets/webassets_test.go):
frontend/index.html, package.json, package-lock.json, tsconfig.json,
the Vite configs, screens-interface-lock.json and every file under frontend/src/.
"""
import argparse
import hashlib
import json
import os
import re
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

FRONTEND = Path(__file__).resolve().parent
ROOT = FRONTEND.parent
DIST = ROOT / "internal" / "webassets" / "dist"
MANIFEST_NAME = "assets.manifest.json"
CONSUMABLE = FRONTEND / "consumable"
SCREENS_FILES = {"index.mjs", "index.d.ts", "screens.css", "screens.json"}
INTERFACE_LOCK = "screens-interface-lock.json"
NATIVE_MARKER = "HAEYONG_NATIVE_TRANSPORT_BOUND"
FORBIDDEN_BROWSER_MARKERS = [
    "wails",
    "window.runtime",
    "@wailsapp",
    "NATIVE_TRANSPORT_NOT_IMPLEMENTED",
    NATIVE_MARKER,
    "haeryongNativeCall",
    "cockpit_screens_host",
    "HAERYONG_COCKPIT_SCREENS_FIXTURE",
]
FIXED_INPUTS = ["index.html", "native.html", "package.json", "package-lock.json", "tsconfig.json", "vite.config.ts", "vite.native.config.ts", "vite.loader.config.ts", "vite.screens.config.ts", INTERFACE_LOCK]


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
        # Keep Git-ignored .omc agent state out of application provenance.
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
            files[path.relative_to(root).as_posix()] = file_digest(root, path.relative_to(root).as_posix())
    return {
        "kind": "haeryong-webassets/v1",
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


def screens_interface():
    lock = json.loads((FRONTEND / INTERFACE_LOCK).read_bytes())
    version = lock["version"]
    interfaces = lock["interfaces"]
    if version not in interfaces or any(
        not re.fullmatch(r"\d+\.\d+\.\d+", key) or not re.fullmatch(r"sha256:[0-9a-f]{64}", digest)
        for key, digest in interfaces.items()
    ):
        raise SystemExit("invalid screens interface lock")
    prior = CONSUMABLE / "manifest.json"
    if prior.is_file():
        previous = json.loads(prior.read_bytes())
        if interfaces.get(previous["version"]) != previous["interface_sha256"]:
            raise SystemExit("screens interface lock must preserve the prior version and digest")
    digest = "sha256:" + file_digest(FRONTEND, "src/client/host-contract.d.ts")
    if interfaces[version] != digest:
        raise SystemExit(f"screens ABI drift at {version}; bump the version and append the declaration digest")
    return version, digest


def screens_manifest(root, interface):
    actual = {p.relative_to(root).as_posix() for p in root.rglob("*") if p.is_file()}
    if actual - {"manifest.json"} != SCREENS_FILES:
        raise SystemExit("unexpected consumable file inventory")
    if (root / "index.d.ts").read_bytes() != (FRONTEND / "src/client/host-contract.d.ts").read_bytes():
        raise SystemExit("consumable declaration differs from host-contract.d.ts")
    esm = (root / "index.mjs").read_text()
    if (re.search(r"(^|[;{}\n])\s*import(?:\s|['\"{*])|\bimport\s*\(|\bexport\s*(?:\{[^}]*\}|\*[^;\n]*)\s*from\s*['\"]", esm)
            or any(marker in esm for marker in [*FORBIDDEN_BROWSER_MARKERS, "NativeHaeryongClient"])):
        raise SystemExit("consumable contains an import or a native/fixture marker")
    # Vite emits the entry's public names in a trailing ESM export list.
    export_list = re.search(r"(?:^|\n)export\s*\{([^{}]*)\}\s*;?\s*\Z", esm)
    exports = {binding.split()[-1] for binding in export_list[1].split(",") if binding.strip()} if export_list else set()
    missing = {"mountHaeryongScreens", "mountHaeryongViewer"} - exports
    if missing:
        raise SystemExit("consumable missing exports: " + ", ".join(sorted(missing)))
    files = {name: file_digest(root, name) for name in sorted(SCREENS_FILES)}
    build = hashlib.sha256()
    for name, digest in files.items():
        build.update(f"{name}\0{digest}\n".encode())
    version, interface_digest = interface
    return {
        "kind": "haeryong-consumable/v1",
        "version": version,
        "interface_sha256": interface_digest,
        "build_sha256": "sha256:" + build.hexdigest(),
        "inputs_digest": inputs_digest(),
        "files": files,
    }


def build_screens(target, interface):
    run([str(FRONTEND / "node_modules" / ".bin" / "vite"), "build", "--config", "vite.screens.config.ts",
         "--outDir", str(target), "--emptyOutDir"], 300)
    manifest = screens_manifest(target, interface)
    (target / "manifest.json").write_text(json.dumps(manifest, indent=2, sort_keys=True) + "\n")
    return manifest


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--regenerate", action="store_true", help="rebuild internal/webassets/dist and its manifest")
    parser.add_argument("--prepared-output-dir", type=Path, help="retain verification browser/native/consumable bundles in a new absolute private directory")
    args = parser.parse_args()

    if args.prepared_output_dir and (args.regenerate or not args.prepared_output_dir.is_absolute() or args.prepared_output_dir.exists()):
        parser.error("--prepared-output-dir requires verification and a new absolute directory")

    interface = screens_interface()

    if not (FRONTEND / "node_modules" / ".bin" / "vite").exists():
        raise SystemExit(
            "frontend dependencies are not prepared; run once explicitly: cd frontend && npm ci --ignore-scripts "
            "(validation never installs dependencies)"
        )

    run([str(FRONTEND / "node_modules" / ".bin" / "tsc"), "--noEmit"], 300)
    run(["node", "--test", "src/app/screens/finding-actions-state.test.ts", "src/client/finding-actions.test.ts", "src/app/screens/maintenance-state.test.ts", "src/app/screens/management-links-row.test.ts", "src/app/screens/management-presentation.test.ts", "src/app/screens/action-policy-state.test.ts", "src/app/screens/retention-policy-state.test.ts", "src/app/screens/security-policy.test.ts", "src/client/questions-review.test.ts", "src/app/screens/backup-state.test.ts", "src/client/lifecycle.test.ts", "src/client/annotations.test.ts", "src/app/screens/notes-operations.test.ts", "src/app/screens/safe-markdown.test.ts", "src/client/review.test.ts", "src/app/screens/review-operations.test.ts", "src/app/screens/review-summary.test.ts", "src/app/screens/versions-data.test.ts", "src/app/screens/links-navigation.test.ts", "src/client/backlinks.test.ts", "src/client/references.test.ts", "src/client/generation-recovery.test.ts", "src/app/screens/reader-navigation.test.ts", "src/client/search.test.ts", "src/app/screens/search-state.test.ts", "src/client/controller.test.ts", "src/client/native.test.ts", "src/client/http.test.ts", "src/client/transfer.test.ts", "src/client/download.test.ts", "src/client/native-fs.test.ts", "src/app/reader-context.test.ts", "src/app/router.test.ts", "src/app/screens/library.test.ts", "src/viewer/snapshot.test.ts", "src/viewer/context-transfer.test.ts", "src/viewer/channel.test.ts", "src/viewer/loader.test.ts", "src/app/screens/personal-cas.test.ts", "src/app/screens/personal-operations.test.ts", "src/app/screens/evidence-view.test.ts", "src/app/screens/source-queries.test.ts", "src/app/screens/source-configuration.test.ts", "src/app/screens/source-presentation.test.ts", "src/viewer/render-session.test.ts", "src/viewer/delivery-errors.test.ts", "src/client/native-wire.test.ts", "src/app/screens/ai-off.test.ts", "src/client/host.test.ts", "src/app/host-routing.test.ts"], 180)

    keep_scratch = None
    try:
        if args.regenerate:
            run([str(FRONTEND / "node_modules" / ".bin" / "vite"), "build"], 300)
            run([str(FRONTEND / "node_modules" / ".bin" / "vite"), "build", "--config", "vite.loader.config.ts"], 300)
            manifest = dist_manifest(DIST)
            (DIST / MANIFEST_NAME).write_text(json.dumps(manifest, indent=2, sort_keys=True) + "\n")
            screens = build_screens(CONSUMABLE, interface)
            print(f"regenerated consumable {screens['version']} {screens['build_sha256']}")
            print(f"regenerated {DIST} ({len(manifest['files'])} files, inputs {manifest['inputs_digest'][:12]})")
            return 0
        if args.prepared_output_dir:
            args.prepared_output_dir.mkdir(mode=0o700)
            keep_scratch = args.prepared_output_dir
        else:
            keep_scratch = Path(tempfile.mkdtemp(prefix="haeryong-task01-build-", dir=scratch_root()))
        browser = keep_scratch / "dist"
        native = keep_scratch / "dist-native"
        run([str(FRONTEND / "node_modules" / ".bin" / "vite"), "build", "--outDir", str(browser), "--emptyOutDir"], 300)
        run([str(FRONTEND / "node_modules" / ".bin" / "vite"), "build", "--config", "vite.loader.config.ts", "--outDir", str(browser / "renderer"), "--emptyOutDir"], 300)
        run(
            [
                str(FRONTEND / "node_modules" / ".bin" / "vite"),
                "build",
                "--config",
                "vite.native.config.ts",
                "--outDir",
                str(native),
                "--emptyOutDir",
            ],
            300,
        )

        screens = build_screens(keep_scratch / "consumable", interface)
        if (screens != screens_manifest(CONSUMABLE, interface)
                or (keep_scratch / "consumable/manifest.json").read_bytes() != (CONSUMABLE / "manifest.json").read_bytes()):
            raise SystemExit("committed consumable drifted from a fresh build; regenerate with matching sources")
        print(f"verified consumable {screens['version']} {screens['build_sha256']}")

        for path in browser.rglob("*"):
            if path.is_file() and path.suffix in {".js", ".html", ".css"}:
                body = path.read_text(errors="replace")
                for marker in FORBIDDEN_BROWSER_MARKERS:
                    if marker in body:
                        raise SystemExit(f"browser bundle contains native-bridge marker {marker!r}: {path.name}")
        native_js = [path for path in native.rglob("*.js")]
        if not native_js or not any(NATIVE_MARKER in path.read_text(errors="replace") for path in native_js):
            raise SystemExit("native entrypoint build does not contain the native transport marker")
        # Positive entry-document verification: the native bundle must carry
        # its own mount document whose module script resolves to an existing
        # native JS asset carrying the native transport marker. The bundled
        # asset name is hashed, so the source basename is never required.
        native_entry = [path for path in native.rglob("*.html")]
        if not native_entry:
            raise SystemExit("native entry document missing from the native entrypoint build")
        mounted = False
        for path in native_entry:
            for reference in re.findall(r'src="([^"]+\.js)"', path.read_text(errors="replace")):
                target = (native / reference.lstrip("/")).resolve()
                if target.is_file() and NATIVE_MARKER in target.read_text(errors="replace"):
                    mounted = True
        if not mounted:
            raise SystemExit("native entry document does not mount a native JS asset carrying the native transport marker")

        manifest = dist_manifest(browser)
        (browser / MANIFEST_NAME).write_text(json.dumps(manifest, indent=2, sort_keys=True) + "\n")
        committed = dist_manifest(DIST) if DIST.is_dir() else None
        if committed is None:
            raise SystemExit("committed internal/webassets/dist is missing; run with --regenerate first")
        if not (DIST / MANIFEST_NAME).is_file():
            raise SystemExit("committed dist manifest is missing; run with --regenerate")
        committed_recorded = json.loads((DIST / MANIFEST_NAME).read_text())
        if committed_recorded != json.loads(json.dumps(manifest)):
            raise SystemExit("committed dist/manifest drifted from a fresh build of these sources; regenerate dist")
        for name in sorted(manifest["files"]):
            if manifest["files"][name] != committed["files"][name]:
                raise SystemExit(f"dist content drifted for {name}; regenerate dist with matching sources")
        print(f"verified {len(manifest['files'])} committed dist files; inputs digest {manifest['inputs_digest'][:12]}")
        if args.prepared_output_dir:
            print(f"retained browser/native preparation: {keep_scratch}")
        return 0
    finally:
        if keep_scratch is not None and keep_scratch.exists() and not args.prepared_output_dir:
            shutil.rmtree(keep_scratch, ignore_errors=True)


if __name__ == "__main__":
    raise SystemExit(main())
