#!/usr/bin/env python3
"""Build and inventory the matching macOS ARM64 headless and desktop packages."""
import argparse
import copy
import gzip
import hashlib
import json
import os
from pathlib import Path
import platform
import plistlib
import re
import shutil
import subprocess
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parent.parent
TARGET = "darwin-arm64"
BUILD_PATHS = ("go.mod", "go.sum", "cmd", "internal", "desktop", "frontend", "skills", "packaging")
COMPANION_SKILLS = (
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
    },
)


def compatibility_manifest(
    *,
    artifact_metadata,
    source_commit,
    source_is_review_candidate,
    wails_version,
    node_version,
    xcode_version,
    headless_sha256,
    companion_version,
    companion_sha256,
):
    return {
        "schema": "haeryong-macos-distribution/v1",
        "artifact_metadata": copy.deepcopy(artifact_metadata),
        "source_commit": source_commit,
        "source_is_review_candidate": bool(source_is_review_candidate),
        "wails": wails_version,
        "node": node_version,
        "xcode": list(xcode_version),
        "build_tool_observation": "Node and Xcode versions describe this build host",
        "supported_runtime": ["darwin/arm64"],
        "ai_default_enabled": False,
        "bundled_skill": {
            "path": "skills/use-haeryong/SKILL.md",
            "version": artifact_metadata["skill"],
            "sha256": artifact_metadata["skill_sha256"],
        },
        "companion_skills": copy.deepcopy(list(COMPANION_SKILLS)),
        "provider_limitations": [
            "AI features are disabled by default (ai.enabled: false); Codex is optional and only required after opt-in",
            "Codex support requires the recorded Darwin ARM64 version and binary SHA-256",
            "Unpinned upgrades and other host targets have no provider qualification",
        ],
        "provider_binary_bundled": False,
        "distribution_signing": "none",
        "notarization": "not_performed",
        "headless_sha256": headless_sha256,
        "companion": {
            "version": companion_version,
            "sha256": companion_sha256,
            "build_tags": ["production"],
        },
    }


def command(args, *, cwd=ROOT, env=None):
    return subprocess.check_output(args, cwd=cwd, env=env)


def sha(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def source_identity(candidate):
    revision = command(["git", "rev-parse", "--verify", "HEAD^{commit}"]).decode().strip()
    if not candidate:
        dirty = command(["git", "--no-optional-locks", "status", "--porcelain", "-z", "--untracked-files=all"])
        if dirty:
            raise ValueError("release packaging requires a clean checkout")
        return revision, revision

    digest = hashlib.sha256()
    paths = command(["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", *BUILD_PATHS]).split(b"\0")
    for name in sorted(set(paths) - {b""}):
        path = ROOT / os.fsdecode(name)
        if path.is_symlink():
            value = b"link:" + os.fsencode(path.readlink())
        elif path.is_file():
            mode = b"executable:" if path.stat().st_mode & 0o111 else b"file:"
            value = mode + bytes.fromhex(sha(path))
        elif not path.exists():
            # An unstaged deletion can still appear in the index. Only
            # present worktree inputs contribute to the candidate digest.
            continue
        else:
            raise ValueError(f"unsupported candidate input: {os.fsdecode(name)}")
        digest.update(name + b"\0" + value + b"\0")
    return revision, "candidate:" + digest.hexdigest()


def write_json(path, value):
    path.write_text(json.dumps(value, indent=2, sort_keys=True) + "\n", encoding="utf-8")


def go_inventory(go, cwd, target, env, tags=""):
    template = '{{with .Module}}{{.Path}}{{"\t"}}{{.Version}}{{"\t"}}{{.Dir}}{{end}}'
    lines = command([go, "list", "-mod=readonly", "-tags", tags, "-deps", "-f", template, target], cwd=cwd, env=env)
    modules = {}
    for line in lines.decode().splitlines():
        if not line:
            continue
        name, version, directory = line.split("\t")
        if name.startswith("haeryong.local/haeryong"):
            continue
        modules[name] = (version, Path(directory))
    return modules


def licenses(module_dir):
    return sorted(
        path for path in module_dir.iterdir()
        if path.is_file() and path.name.upper().startswith(("LICENSE", "COPYING", "NOTICE"))
    )


def inventory(package_dir, go_modules, go_root, go_version, frontend_lock):
    license_dir = package_dir / "licenses"
    license_dir.mkdir()
    lock = json.loads(frontend_lock.read_text(encoding="utf-8"))
    modules = []
    dependencies = [("Go standard library", go_version, go_root)]
    dependencies.extend((name, version, directory) for name, (version, directory) in sorted(go_modules.items()))
    for name, version, directory in dependencies:
        records = []
        for path in licenses(directory):
            dest = license_dir / (hashlib.sha256(name.encode()).hexdigest()[:16] + "-" + path.name)
            shutil.copyfile(path, dest)
            records.append({"path": dest.relative_to(package_dir).as_posix(), "sha256": sha(dest)})
        modules.append({"module": name, "version": version, "licenses": records})
    npm = []
    for name, item in sorted(lock["packages"].items()):
        if not name:
            continue
        records = []
        if not item.get("dev") and (ROOT / "frontend" / name).is_dir():
            for path in licenses(ROOT / "frontend" / name):
                dest = license_dir / (hashlib.sha256(name.encode()).hexdigest()[:16] + "-" + path.name)
                shutil.copyfile(path, dest)
                records.append({"path": dest.relative_to(package_dir).as_posix(), "sha256": sha(dest)})
        npm.append({
            "package_path": name, "version": item.get("version"),
            "integrity": item.get("integrity"), "license": item.get("license"),
            "build_only": item.get("dev", False), "license_files": records,
        })
    write_json(package_dir / "sbom.json", {
        "schema": "haeryong-build-inventory/v1", "go_modules": modules,
        "npm_lock_packages": npm, "npm_lock_sha256": sha(frontend_lock),
    })


def checksum_tree(package_dir):
    files = [p for p in sorted(package_dir.rglob("*")) if p.is_file()]
    (package_dir / "SHA256SUMS").write_text(
        "".join(f"{sha(path)}  {path.relative_to(package_dir).as_posix()}\n" for path in files), encoding="utf-8"
    )


def archive_tree(package_dir, output):
    with output.open("xb") as raw, gzip.GzipFile(filename="", mode="wb", fileobj=raw, mtime=0) as compressed:
        with tarfile.open(mode="w|", fileobj=compressed, format=tarfile.PAX_FORMAT) as archive:
            for path in [package_dir, *sorted(package_dir.rglob("*"))]:
                info = tarfile.TarInfo(path.relative_to(package_dir.parent).as_posix())
                if path.is_dir():
                    info.type = tarfile.DIRTYPE
                    info.mode = 0o755
                    archive.addfile(info)
                else:
                    info.mode = 0o755 if path.stat().st_mode & 0o111 else 0o644
                    info.size = path.stat().st_size
                    with path.open("rb") as stream:
                        archive.addfile(info, stream)
    return output


def build(args):
    if (platform.system(), platform.machine()) != ("Darwin", "arm64"):
        raise ValueError("release packaging requires macOS ARM64")
    revision, source = source_identity(args.candidate)
    go = str(Path(shutil.which(args.go) or args.go).resolve())
    env = {key: value for key, value in os.environ.items() if not key.startswith("CGO_")} | {
        "GOTOOLCHAIN": "local", "GOWORK": "off", "GOENV": "off", "GOFLAGS": "", "GOEXPERIMENT": "",
        "GOPROXY": "off", "GOSUMDB": "off", "GOOS": "darwin", "GOARCH": "arm64",
    }
    go_root, version = command([go, "env", "GOROOT", "GOVERSION"], env=env).decode().splitlines()
    pins = [(path / "go.mod").read_text(encoding="utf-8") for path in (ROOT, ROOT / "desktop")]
    if any(not re.search(rf"^go {re.escape(version.removeprefix('go'))}$", pin, re.MULTILINE) for pin in pins):
        raise ValueError(f"Go toolchain {version} does not match both module pins")

    output = args.output.resolve()
    if output.is_relative_to(ROOT):
        raise ValueError("package output must be outside the checkout")
    output.mkdir(mode=0o700)
    with tempfile.TemporaryDirectory(prefix="haeryong-package-", dir=output) as temp:
        work = Path(temp)
        built = work / "frontend"
        subprocess.run(["python3", "-B", "frontend/check_build.py", "--prepared-output-dir", str(built)], cwd=ROOT, env=env, check=True)
        headless = work / f"haeryong-{args.version}-{TARGET}"
        desktop = work / f"haeryong-companion-{args.version}-{TARGET}"
        app = desktop / "Haeryong Companion.app" / "Contents"
        headless.mkdir()
        (app / "MacOS").mkdir(parents=True)
        (app / "Resources").mkdir()
        shutil.copytree(built / "dist-native", app / "Resources" / "dist-native")
        link = f"-X main.binaryVersion={args.version} -X main.sourceRevision={source}"
        build_flags = ["build", "-mod=readonly", "-trimpath", "-buildvcs=false"]
        head_env = env | {"CGO_ENABLED": "0"}
        app_env = env | {"CGO_ENABLED": "1", "CC": "/usr/bin/clang"}
        companion = app / "MacOS" / "haeryong-companion"
        subprocess.run([go, *build_flags, "-tags", "", "-ldflags", link, "-o", str(headless / "haeryong"), "./cmd/haeryong"], cwd=ROOT, env=head_env, check=True)
        subprocess.run([go, *build_flags, "-tags", "production", "-ldflags", f"-X main.companionVersion={args.version}", "-o", str(companion), "./cmd/companion"], cwd=ROOT / "desktop", env=app_env, check=True)
        shutil.copy2(headless / "haeryong", app / "MacOS" / "haeryong")
        (app / "Info.plist").write_bytes(plistlib.dumps({
            "CFBundleDevelopmentRegion": "en",
            "CFBundleExecutable": "haeryong-companion",
            "CFBundleIdentifier": "local.haeryong.companion",
            "CFBundleName": "Haeryong Companion",
            "CFBundlePackageType": "APPL",
            "CFBundleShortVersionString": args.version.split("-", 1)[0],
            "CFBundleVersion": args.version.split("-", 1)[0],
            "HaeryongPackageVersion": args.version,
            "NSHighResolutionCapable": True,
        }))
        actual = json.loads(command([headless / "haeryong", "version", "--json"]))["data"]
        if actual["binary"] != args.version or actual["source_revision"] != source or actual["target"] != "darwin/arm64":
            raise ValueError("built artifact metadata does not match the requested source")
        skill_source = ROOT / "skills" / "use-haeryong" / "SKILL.md"
        if skill_source.is_symlink() or not skill_source.is_file():
            raise ValueError("portable skill source must be a regular file")
        if sha(skill_source) != actual["skill_sha256"]:
            raise ValueError("embedded skill SHA-256 does not match skills/use-haeryong/SKILL.md")
        if command([companion, "--version"]).decode().strip() != args.version:
            raise ValueError("companion version does not match the requested package")
        native_modules = go_inventory(go, ROOT / "desktop", "./cmd/companion", app_env, tags="production")
        head_modules = go_inventory(go, ROOT, "./cmd/haeryong", head_env)
        # The desktop package also ships the headless executable.
        if any(name in head_modules and head_modules[name][0] != value[0] for name, value in native_modules.items()):
            raise ValueError("desktop and headless packages have conflicting module pins")
        compatibility = compatibility_manifest(
            artifact_metadata=actual,
            source_commit=revision,
            source_is_review_candidate=args.candidate,
            wails_version=native_modules["github.com/wailsapp/wails/v3"][0],
            node_version=command(["node", "--version"]).decode().strip(),
            xcode_version=command(["/usr/bin/xcodebuild", "-version"]).decode().splitlines(),
            headless_sha256=sha(headless / "haeryong"),
            companion_version=args.version,
            companion_sha256=sha(companion),
        )
        if source_identity(args.candidate) != (revision, source):
            raise ValueError("source changed during packaging")
        artifacts = []
        for package, modules in ((headless, head_modules), (desktop, head_modules | native_modules)):
            write_json(package / "compatibility.json", compatibility)
            inventory(package, modules, Path(go_root), version, ROOT / "frontend" / "package-lock.json")
            shutil.copyfile(ROOT / "packaging" / "INSTALL.md", package / "INSTALL.md")
            bundled_skill = package / "skills" / "use-haeryong" / "SKILL.md"
            bundled_skill.parent.mkdir(parents=True)
            shutil.copyfile(skill_source, bundled_skill)
            if sha(bundled_skill) != actual["skill_sha256"]:
                raise ValueError("bundled skill digest mismatch")
            checksum_tree(package)
            artifacts.append(archive_tree(package, work / f"{package.name}.tar.gz"))
        if source_identity(args.candidate) != (revision, source):
            raise ValueError("source changed during packaging")
        for artifact in artifacts:
            artifact.rename(output / artifact.name)
        (output / "SHA256SUMS").write_text(
            "".join(f"{sha(output / artifact.name)}  {artifact.name}\n" for artifact in artifacts),
            encoding="utf-8",
        )
        print(f"{source}: {output}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--version", required=True)
    parser.add_argument("--output", type=Path, required=True, help="new absolute directory")
    parser.add_argument("--go", default="go", help="prepared exact Go executable")
    parser.add_argument("--candidate", action="store_true", help="qualify review inputs with a prerelease and build-input content digest")
    args = parser.parse_args()
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?", args.version):
        parser.error("--version must be a numeric triplet with an optional prerelease")
    if args.candidate and "-" not in args.version:
        parser.error("--candidate requires a prerelease version")
    if not args.output.is_absolute():
        parser.error("--output must be absolute")
    try:
        build(args)
    except (OSError, ValueError, subprocess.CalledProcessError) as exc:
        parser.exit(1, f"{exc}\n")


if __name__ == "__main__":
    main()
