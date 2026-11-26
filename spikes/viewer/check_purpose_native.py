"""Actual pinned native purpose UI at desktop/narrow widths; synthetic corpus and host DOM activation, no provider."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import time

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--receipt", type=Path, required=True)
parser.add_argument("--scratch-root", type=Path, required=True)
parser.add_argument("--corpus-manifest", type=Path, help="Already-ready Task05 saved corpus; no Product init/seed/provider")
parser.add_argument("--owner-credential-file", type=Path, help="Existing protected remembered-owner JSON; no credential copy")
args = parser.parse_args()
if bool(args.corpus_manifest) != bool(args.owner_credential_file):
    parser.error("saved corpus and existing owner credential must be supplied together")
repo = Path(__file__).resolve().parents[2]
receipt = args.receipt.resolve()
assert receipt.parent.is_dir()
os.umask(0o077)
work = Path(tempfile.mkdtemp(prefix="purpose-native-", dir=args.scratch_root.resolve(strict=True))).resolve()
state = work / "state"
state.mkdir()
env = os.environ | {"TMPDIR": str(work), "HAERYONG_TEST_STATE_DIR": str(work / "app-state"), "PYTHONDONTWRITEBYTECODE": "1"}
os.environ["HAERYONG_TEST_STATE_DIR"] = env["HAERYONG_TEST_STATE_DIR"]
def load(name, path):
    spec = importlib.util.spec_from_file_location(name, repo / path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module
h = load("purpose_native_harness", "tests/e2e/harness.py")
support = load("purpose_native_support", "tests/manual/purpose_support.py")
proof = {"scope": __doc__, "complete": False, "runtime": str(work), "cases": [], "provider_calls": 0}
product = None
runs = []
def fingerprint():
    paths = [p for folder in ["cmd", "internal", "desktop", "frontend/src"] for p in (repo / folder).rglob("*") if p.is_file() and (folder == "frontend/src" or p.suffix == ".go" and not p.name.endswith("_test.go") or "internal/webassets/dist/" in str(p) or p == repo / "internal/application/configuration/schema.json")]
    paths += [repo / path for path in ["spikes/viewer/desktop/main.go", "spikes/viewer/desktop/reader_mode.go", "spikes/viewer/desktop/go.mod", "spikes/viewer/desktop/go.sum", "spikes/viewer/purpose_probe.js", "spikes/viewer/check_purpose_native.py", "tests/manual/purpose_support.py"]]
    paths += [repo / "tests/manual/purpose_support.py"]
    return {str(p.relative_to(repo)): hashlib.sha256(p.read_bytes()).hexdigest() for p in paths}
before = fingerprint()
try:
    if args.corpus_manifest:
        corpus, token = support.load_authoring_corpus(args.corpus_manifest, args.owner_credential_file)
        proof["scope"] = "Already-ready Task05 corpus: actual native host/FrameReady/owner-record presentation; Chrome owns child interactions, no Product init/seed/provider"
        proof["manifest_sha256"] = hashlib.sha256(args.corpus_manifest.read_bytes()).hexdigest()
        proof["readback"] = support.observe_authoring_corpus(corpus, token)
        endpoint, project = corpus["endpoint"], corpus["project_id"]
    else:
        subprocess.run(["go", "build", "-tags", "haeryong_test_state", "-o", str(work / "haeryong"), "./cmd/haeryong"], cwd=repo, env=env, capture_output=True, check=True, timeout=180)
    subprocess.run(["go", "-C", "spikes/viewer/desktop", "build", "-o", str(work / "native"), "."], cwd=repo, env=env, capture_output=True, check=True, timeout=240)
    subprocess.run([str(repo / "frontend/node_modules/.bin/vite"), "build", "--config", "vite.native.config.ts", "--outDir", str(work / "dist-native"), "--emptyOutDir"], cwd=repo / "frontend", env=env, capture_output=True, check=True, timeout=240)
    proof["native_binary_sha256"] = hashlib.sha256((work / "native").read_bytes()).hexdigest()
    proof["native_build_info"] = subprocess.run(["go", "version", "-m", str(work / "native")], cwd=repo, env=env, check=True, capture_output=True, text=True).stdout
    if not args.corpus_manifest:
        product = h.Product(work / "haeryong", work)
        product.initialize()
        nonexistent_provider = work / "nonexistent-provider"
        assert not nonexistent_provider.exists()
        product.start(provider_binary=nonexistent_provider)
        owner = product.owner("Purpose native")
        product.enable_ai(owner)
        corpus = support.seed(product, owner, work, draft=True)
        endpoint, project = product.endpoint, corpus["project"]
        credential = state / "native-session"
        credential.write_text(owner["token"] + "\n")
        credential.chmod(0o600)
    proof["credential_mode"] = "existing protected owner JSON, token RAM only" if args.corpus_manifest else "owned synthetic native-session fixture"
    limit = 600 if args.corpus_manifest else 180
    for width, height in [(1180, 880), (390, 844)]:
        probe = work / ("probe-" + str(width) + ".js")
        probe.write_text((repo / "spikes/viewer/purpose_probe.js").read_text().replace("PURPOSE_CORPUS", json.dumps(corpus)))
        log = (work / ("native-" + str(width) + ".log")).open("w")
        command = [str(work / "native"), "--reader", "--reader-port", "9271", "--reader-width", str(width), "--reader-height", str(height), "--reader-path", "/library?project_id=" + project, "--reader-probe", str(probe), "--reader-close-on-done", "--base", endpoint, "--state", str(state), "--reader-dist", str(work / "dist-native"), "--close-after", str(limit) + "s"]
        if args.corpus_manifest:
            command += ["--reader-credential-file", str(args.owner_credential_file.resolve(strict=True))]
        process = subprocess.Popen(command, cwd=work, env=env, stdout=log, stderr=log)
        runs.append((process, log))
        report = state / f"native-reader-selfcheck-{process.pid}.json"
        deadline = time.monotonic() + limit
        rows = None
        while time.monotonic() < deadline:
            if report.exists():
                candidate = json.loads(report.read_text())["rows"]
                if any(row["name"] == "page.done" and row["status"] == "pass" for row in candidate):
                    rows = candidate
                    break
            time.sleep(.25)
        assert rows is not None, "native final report absent"
        assert not [row for row in rows if row["status"] != "pass"], "native purpose observation failed"
        assert process.wait(timeout=30) == 0
        observed = json.loads((state / f"native-reader-receipts-{process.pid}.json").read_text())
        operations = [row["event"] for row in observed]
        calls = json.loads((state / f"native-call-observations-{process.pid}.json").read_text())
        named = [row["operation"] for row in calls]
        assert "attachSession" in operations
        if not args.corpus_manifest:
            assert {"draftList", "draftGet"}.issubset(named)
        assert "generationStart" not in named
        closes = [row["rows"] for row in observed if row["event"] == "windowClose"]
        assert len(closes) == 1 and all(row.get("status") == 204 for row in closes[0])
        proof["cases"].append({"requested_width": width, "requested_height": height, "rows": rows, "operations": operations, "selected_named_observations": calls, "unobserved_named_calls": ["listDocuments", "documentDetail", "versionDetail"], "window_close": closes[0], "input": "programmatic trusted-host DOM; browser campaign owns keyboard/touch"})
    if args.corpus_manifest:
        proof["after_readback"] = support.observe_authoring_corpus(corpus, token)
        assert not (state / "native-session").exists(), "saved-corpus mode copied a credential"
    else:
        product.stop()
    proof["complete"] = True
except BaseException as error:
    proof["error"] = str(error)[:1500]
    raise
finally:
    for process, log in runs:
        if process.poll() is None:
            process.terminate()
            process.wait(timeout=30)
        log.close()
    if product:
        product.close()
    credential = state / "native-session"
    if credential.exists():
        credential.unlink()
    proof["inputs_unchanged"] = before == fingerprint()
    proof["inputs"] = before
    proof["driver_sha256"] = hashlib.sha256(Path(__file__).read_bytes()).hexdigest()
    receipt.write_text(json.dumps(proof, ensure_ascii=False, indent=2) + "\n")
