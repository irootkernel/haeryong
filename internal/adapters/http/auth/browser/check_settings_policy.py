#!/usr/bin/env python3
"""Settings-specific Chrome browser driver for TASK-009-01 (/settings/maintenance and /settings/retention).

Exercises library and per-project maintenance schedule/scope/depth/budgets/action-policy
controls, explicit project schedule override and return-to-inherit (schedule: null),
honest scheduler unavailability banner (feature_not_ready), retention duration vs
auto_purge_enabled separation, non-default-Enter confirmation, 409/412 draft
preservation, keyboard navigation, and 390x844 mobile viewport usability.
"""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile

DEFAULT_PLAYWRIGHT_CLI = Path("/Users/draccoon/.nvm/versions/node/v26.7.0/bin/playwright-cli")

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument(
    "--browser-cli",
    type=Path,
    default=DEFAULT_PLAYWRIGHT_CLI if DEFAULT_PLAYWRIGHT_CLI.exists() else Path(shutil.which("playwright-cli") or "playwright-cli"),
)
parser.add_argument("--receipt", type=Path, help="Optional destination path for the JSON receipt")
args = parser.parse_args()

REPO = Path(__file__).resolve().parents[5]
SCRIPT_PATH = Path(__file__).resolve()
JS_PATH = SCRIPT_PATH.with_suffix(".js").resolve(strict=True)
os.umask(0o077)
scratch_base = Path("/Volumes/RootKernel/tmp") if Path("/Volumes/RootKernel/tmp").is_dir() else Path(tempfile.gettempdir()).resolve()
work = Path(tempfile.mkdtemp(prefix="haeryong-settings-policy-", dir=str(scratch_base))).resolve()
sockets = Path(tempfile.mkdtemp(prefix="h9s-", dir="/tmp")).resolve()
receipt_path = args.receipt.resolve() if args.receipt else (work / "receipt.json")
assert receipt_path.parent.is_dir()

env = os.environ | {
    "TMPDIR": str(work),
    "HAERYONG_TEST_STATE_DIR": str(work / "app-state"),
    "PYTHONDONTWRITEBYTECODE": "1",
    "PLAYWRIGHT_DAEMON_SOCKETS_DIR": str(sockets),
    "PWTEST_SOCKETS_DIR": str(sockets),
    "PLAYWRIGHT_DAEMON_SESSION_DIR": str(work / "registry"),
    "GOTOOLCHAIN": "local",
    "GOPROXY": "off",
    "GOSUMDB": "off",
}
os.environ["HAERYONG_TEST_STATE_DIR"] = env["HAERYONG_TEST_STATE_DIR"]

pw_config = json.dumps(
    {
        "browser": {
            "launchOptions": {"headless": True},
            "contextOptions": {"ignoreHTTPSErrors": False, "viewport": {"width": 1440, "height": 900}},
        }
    }
)
(work / "playwright-cli.json").write_text(pw_config)


def load(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


h = load("h", REPO / "tests/e2e/harness.py")
proof = {
    "scope": "TASK-009-01 Settings policy browser proof (/settings/maintenance and /settings/retention)",
    "complete": False,
    "runtime": str(work),
    "driver_py_sha256": hashlib.sha256(SCRIPT_PATH.read_bytes()).hexdigest(),
    "driver_js_sha256": hashlib.sha256(JS_PATH.read_bytes()).hexdigest(),
    "cases": [],
}
product = None
opened = False


def fingerprints():
    paths = [p for folder in ["cmd", "internal"] for p in (REPO / folder).rglob("*.go") if not p.name.endswith("_test.go")]
    paths += [p for p in (REPO / "frontend/src").rglob("*") if p.is_file() and not p.name.endswith(".test.ts")]
    paths += [p for p in (REPO / "internal/webassets/dist").rglob("*") if p.is_file()]
    paths += [SCRIPT_PATH, JS_PATH, REPO / "go.mod", REPO / "go.sum"]
    return {str(p.relative_to(REPO)): hashlib.sha256(p.read_bytes()).hexdigest() for p in sorted(paths)}


def call(arguments, result=False):
    cli_bin = str(args.browser_cli.resolve(strict=True))
    run = subprocess.run(
        [cli_bin, "--session=" + work.name, *arguments],
        cwd=work,
        env=env,
        capture_output=True,
        text=True,
        timeout=300,
    )
    if run.returncode or "### Error" in run.stdout:
        diagnostic = run.stdout.split("### Error", 1)[-1] if "### Error" in run.stdout else run.stderr
        if owner and "token" in owner:
            diagnostic = diagnostic.replace(owner["token"], "[redacted]")
        proof["browser_error"] = diagnostic[:4000]
        raise AssertionError("browser operation failed: " + diagnostic[:600])
    if result:
        match = re.search(r"### Result\s*\n", run.stdout)
        assert match, "Browser result missing"
        return json.JSONDecoder().raw_decode(run.stdout[match.end():].lstrip())[0]


owner = None
before = fingerprints()
try:
    subprocess.run(
        ["go", "build", "-tags", "haeryong_test_state", "-o", str(work / "haeryong"), "./cmd/haeryong"],
        cwd=REPO,
        env=env,
        capture_output=True,
        check=True,
        timeout=180,
    )
    assert fingerprints() == before, "inputs changed during build"
    product = h.Product(work / "haeryong", work)
    product.initialize()
    product.start()
    owner = product.owner("Settings policy browser owner")
    caps = product.data("GET", "/api/v1/capabilities", client=owner)
    project_id = caps["unfiled_project_id"]

    call(["open", product.endpoint + "/health/live", "--browser", "chrome", "--profile", str(work / "profile")])
    opened = True
    constants = {
        "base": product.endpoint,
        "token": owner["token"],
        "project": project_id,
        "sessionId": owner["session"]["session_id"],
        "principalId": owner["session"]["principal_id"],
        "libraryId": caps["library_id"],
    }
    script = JS_PATH.read_text().replace("SETTINGS_POLICY_CONSTANTS", json.dumps(constants, ensure_ascii=False))
    observed = call(["run-code", script], True)
    if isinstance(observed, dict):
        if owner and "token" in owner:
            observed = json.loads(json.dumps(observed).replace(owner["token"], "[redacted]"))
        proof.update(observed)
    assert fingerprints() == before, "inputs changed during observations"
    proof["inputs_unchanged"] = True
    proof["input_sha256"] = hashlib.sha256(json.dumps(before, sort_keys=True).encode()).hexdigest()
    proof["binary_sha256"] = hashlib.sha256((work / "haeryong").read_bytes()).hexdigest()
    proof["complete"] = (
        bool(proof.get("cases"))
        and all(c.get("ok") for c in proof["cases"])
        and proof.get("failed_stage") is None
        and proof.get("error") is None
        and len(proof.get("expected_negatives", [])) == 5
        and len(proof.get("unexpected_http", [])) == 0
        and len(proof.get("unexpected_errors", [])) == 0
    )
    assert proof["complete"], (
        f"Browser check failed at stage={proof.get('failed_stage')}: {proof.get('error')}"
    )
finally:
    if opened:
        try:
            call(["close"])
        except Exception:
            pass
    if product:
        product.close()
    proof["daemon_closed"] = product is None or product.process is None
    if args.receipt:
        receipt_path.write_text(json.dumps(proof, ensure_ascii=False, indent=2) + "\n")
        receipt_path.chmod(0o600)
    shutil.rmtree(sockets, ignore_errors=True)
    shutil.rmtree(work, ignore_errors=True)

print(
    json.dumps(
        {
            "complete": proof["complete"],
            "cases": len(proof["cases"]),
            "expected_negatives": len(proof.get("expected_negatives", [])),
            "unexpected_http": len(proof.get("unexpected_http", [])),
            "driver_py_sha256": proof["driver_py_sha256"],
            "driver_js_sha256": proof["driver_js_sha256"],
            "scope": proof["scope"],
        }
    )
)
