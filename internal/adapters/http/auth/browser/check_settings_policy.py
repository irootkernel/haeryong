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
import sqlite3
import subprocess
import tempfile
import time

DEFAULT_PLAYWRIGHT_CLI = Path("/Users/draccoon/.nvm/versions/node/v26.7.0/bin/playwright-cli")

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument(
    "--browser-cli",
    type=Path,
    default=DEFAULT_PLAYWRIGHT_CLI if DEFAULT_PLAYWRIGHT_CLI.exists() else Path(shutil.which("playwright-cli") or "playwright-cli"),
)
parser.add_argument(
    "--scratch-root",
    type=Path,
    default=Path("/Volumes/RootKernel/tmp") if Path("/Volumes/RootKernel/tmp").is_dir() else Path(tempfile.gettempdir()).resolve(),
)
parser.add_argument("--receipt", type=Path, help="Optional destination path for the JSON receipt")
args = parser.parse_args()

REPO = Path(__file__).resolve().parents[5]
SCRIPT_PATH = Path(__file__).resolve()
JS_PATH = SCRIPT_PATH.with_suffix(".js").resolve(strict=True)
os.umask(0o077)
scratch_base = args.scratch_root.resolve(strict=True)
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
    "scope": "TASK-009-01/02 Settings & Maintenance browser proof (/settings/maintenance, /settings/retention, /maintenance; controlled-seeded schedule timestamps for startup reconciliation, not natural elapsed wall-clock stop duration)",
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
    nonexistent_provider = work / "nonexistent-provider"
    assert not nonexistent_provider.exists()
    product.start(provider_binary=nonexistent_provider)
    owner = product.owner("Settings policy browser owner")
    product.enable_ai(owner)
    caps = product.data("GET", "/api/v1/capabilities", client=owner)
    project_id = caps["unfiled_project_id"]

    # Seed a 1-page document and run one real daemon stop -> advance 3 due boundaries -> restart cycle
    # so startup reconciliation admits a real coalesced scheduled scan job before browser observations.
    doc_dir = work / "seed-scheduled-doc"
    doc_dir.mkdir(mode=0o700)
    (doc_dir / "index.html").write_bytes(
        b"<!doctype html><html><head><title>Settings Browser Doc</title></head>"
        b"<body><section id='s1'><h2>Browser Scheduled Section</h2><p>Scheduled scan content.</p></section></body></html>"
    )
    product.import_tree(owner, doc_dir, extra=("--project", project_id, "--new-document"))

    rev_init = product.data("GET", "/api/v1/configuration", client=owner)["config_revision"]
    seed_plan = product.data(
        "POST",
        "/api/v1/configuration/plans",
        client=owner,
        body={
            "scope": {"kind": "library"},
            "expected_config_revision": rev_init,
            "changes": {
                "maintenance": {
                    "schedule": {"mode": "interval", "interval_seconds": 60, "timezone": "UTC"},
                    "scope": "selected_projects",
                    "project_ids": [project_id],
                }
            },
        },
        headers={"Idempotency-Key": "00000000-0000-4000-8000-000000000901"},
    )
    seed_commit = product.data(
        "POST",
        f"/api/v1/configuration/plans/{seed_plan['plan_id']}/commit",
        client=owner,
        body={"expected_config_revision": rev_init, "confirmed": True},
        headers={"Idempotency-Key": seed_plan["plan_id"]},
    )
    rev_seeded = seed_commit["config_revision"]

    product.stop()
    # Seed one real restore-prior protected tree directory so live retention eligibility reports non-zero protected trees.
    prior_tree = product.data_dir / ".restore-browser-seed.prior"
    prior_tree.mkdir(mode=0o700, exist_ok=True)
    (prior_tree / "marker").write_text("protected restore prior marker\n", encoding="utf-8")
    db_path = product.data_dir / "storage" / "library.sqlite"
    with sqlite3.connect(db_path) as conn:
        conn.execute(
            """
            UPDATE maintenance_schedules
               SET basis_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now', '-190 seconds'),
                   last_checked_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now', '-190 seconds'),
                   next_due_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now', '-130 seconds')
             WHERE schedule_key = 'library'
            """
        )
        # Controlled-seeded genuine backend-held retention clock pause, paused retention run,
        # retirement_unavailable copy_set, and audit row so Chrome reads real daemon state with zero GET mocks.
        lib_row = conn.execute("SELECT library_id, runtime_generation FROM libraries WHERE singleton = 1").fetchone()
        owner_row = conn.execute("SELECT principal_id FROM auth_owner LIMIT 1").fetchone()
        assert lib_row is not None and owner_row is not None
        lib_id, rt_gen = lib_row[0], lib_row[1]
        owner_id = owner_row[0]
        paused_ret_job_id = "00000000-0000-4000-8000-000000000905"
        unavail_set_id = "00000000-0000-4000-8000-00000000b001"
        unavail_job_id = "00000000-0000-4000-8000-00000000b002"
        conn.execute(
            """
            INSERT INTO retention_state(
                singleton,last_observed_wall_at,clock_anomaly_paused,clock_anomaly_reason,
                clock_anomaly_from_at,clock_anomaly_to_at,clock_anomaly_detected_at,
                clock_reconciled_at,clock_reconciled_by,last_evaluated_at,last_run_job_id,
                last_config_revision,updated_at
            )
            VALUES(1,'',1,'suspected_forward_clock_jump','2026-11-20T10:00:00Z','2026-11-20T12:00:00Z','2026-11-20T12:00:00Z','','','',?,?,'2026-11-20T12:00:00Z')
            ON CONFLICT(singleton) DO UPDATE SET
                clock_anomaly_paused = excluded.clock_anomaly_paused,
                clock_anomaly_reason = excluded.clock_anomaly_reason,
                clock_anomaly_from_at = excluded.clock_anomaly_from_at,
                clock_anomaly_to_at = excluded.clock_anomaly_to_at,
                clock_anomaly_detected_at = excluded.clock_anomaly_detected_at,
                last_run_job_id = excluded.last_run_job_id,
                last_config_revision = excluded.last_config_revision,
                updated_at = excluded.updated_at
            """,
            (paused_ret_job_id, rev_seeded),
        )
        paused_ret_scope = json.dumps(
            {
                "lifecycle_kind": "retention_sweep",
                "owner_id": owner_id,
                "trigger_kind": "scheduled",
                "config_revision": rev_seeded,
            }
        ).encode("utf-8")
        conn.execute(
            """
            INSERT INTO jobs(job_id,kind,state,parent_id,upload_id,scope,config_revision,permissions_revisions,attempt_generation,cancel_requested,error,result,revision)
            VALUES(?,'lifecycle','paused',NULL,NULL,?,?,?,1,0,'clock_anomaly_paused',?,1)
            """,
            (paused_ret_job_id, paused_ret_scope, rev_seeded, b'{}', b'{}'),
        )
        conn.execute(
            """
            INSERT INTO retention_runs(job_id,runtime_generation,config_revision,owner_id,trigger_kind,stage,active_slot,pause_reason,cursor_json,summary_json,started_at,updated_at,finished_at)
            VALUES(?,?,?,?,'scheduled','trash',1,'clock_anomaly_paused',?,?,'2026-11-20T11:55:00Z','2026-11-20T12:00:00Z',NULL)
            """,
            (paused_ret_job_id, rt_gen, rev_seeded, owner_id, b'{}', b'{}'),
        )
        unavail_job_scope = json.dumps(
            {
                "principal_id": owner_id,
                "copy_set_id": unavail_set_id,
            }
        ).encode("utf-8")
        conn.execute(
            """
            INSERT INTO jobs(job_id,kind,state,parent_id,upload_id,scope,config_revision,permissions_revisions,attempt_generation,cancel_requested,error,result,revision,finished_at)
            VALUES(?,'backup','completed',NULL,NULL,?,?,?,1,0,'',?,1,'2026-11-20T11:01:00Z')
            """,
            (unavail_job_id, unavail_job_scope, rev_seeded, b'{}', b'{}'),
        )
        unavail_val = json.dumps(
            {
                "ID": unavail_set_id,
                "Kind": "backup",
                "Stage": "retirement_unavailable",
                "JobID": unavail_job_id,
                "LibraryID": lib_id,
                "OwnerID": owner_id,
                "Runtime": rt_gen,
                "CreatedAt": "2026-11-20T11:00:00Z",
                "CompletedAt": "2026-11-20T11:01:00Z",
                "retirement_last_error": "target_identity_mismatch",
            }
        ).encode("utf-8")
        conn.execute(
            "INSERT INTO copy_sets(set_id,kind,stage,job_id,value) VALUES(?,'backup','retirement_unavailable',?,?)",
            (unavail_set_id, unavail_job_id, unavail_val),
        )
        conn.execute(
            """
            INSERT INTO retention_audit(audit_id,job_id,run_config_revision,category,target_kind,target_id,outcome,reason,detail_json,created_at)
            VALUES('00000000-0000-4000-8000-00000000a001',?,?, 'clock','retention_state','clock','paused','suspected_forward_clock_jump',?,'2026-11-20T12:00:00Z')
            """,
            (paused_ret_job_id, rev_seeded, b'{}'),
        )
        conn.commit()
    conn.close()
    product.start(provider_binary=nonexistent_provider)
    assert not nonexistent_provider.exists()

    scheduled_job_id = None
    deadline = time.monotonic() + 60
    while time.monotonic() < deadline:
        st_code, st_body, _ = product.request("GET", "/api/v1/status", client=owner)
        if st_code != 200:
            diag = {
                "status": (st_code, st_body),
                "config": product.request("GET", "/api/v1/configuration", client=owner)[:2],
                "eligibility": product.request("GET", "/api/v1/retention/eligibility", client=owner)[:2],
                "audit": product.request("GET", "/api/v1/retention/audit", client=owner)[:2],
            }
            raise AssertionError(f"GET /api/v1/status failed: {diag}")
        st = st_body["data"]["scheduler"]
        if st.get("recent_coalesced"):
            scheduled_job_id = st["recent_coalesced"][0]["job_id"]
            job = product.data("GET", f"/api/v1/jobs/{scheduled_job_id}", client=owner)
            if job["state"] == "completed":
                break
        time.sleep(0.05)
    assert scheduled_job_id, "Real post-restart coalesced scheduled scan job was not admitted"

    # Return root schedule to manual baseline so the browser form starts in manual mode while preserving
    # the real post-restart scheduled_job_id and schedule_occurrences history in SQLite.
    reset_plan = product.data(
        "POST",
        "/api/v1/configuration/plans",
        client=owner,
        body={
            "scope": {"kind": "library"},
            "expected_config_revision": rev_seeded,
            "changes": {
                "maintenance": {
                    "schedule": {"mode": "manual", "timezone": "Asia/Seoul"},
                    "scope": "selected_projects",
                    "project_ids": [],
                }
            },
        },
        headers={"Idempotency-Key": "00000000-0000-4000-8000-000000000902"},
    )
    product.data(
        "POST",
        f"/api/v1/configuration/plans/{reset_plan['plan_id']}/commit",
        client=owner,
        body={"expected_config_revision": rev_seeded, "confirmed": True},
        headers={"Idempotency-Key": reset_plan["plan_id"]},
    )

    call(["open", product.endpoint + "/health/live", "--browser", "chrome", "--profile", str(work / "profile")])
    opened = True
    constants = {
        "base": product.endpoint,
        "token": owner["token"],
        "project": project_id,
        "scheduledJobId": scheduled_job_id,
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
    post_ret_status = product.data("GET", "/api/v1/status", client=owner).get("retention") or {}
    assert post_ret_status.get("clock", {}).get("paused") is False, (
        f"Real backend retention clock pause was not reconciled: {post_ret_status}"
    )
    proof["inputs_unchanged"] = True
    proof["input_sha256"] = hashlib.sha256(json.dumps(before, sort_keys=True).encode()).hexdigest()
    proof["binary_sha256"] = hashlib.sha256((work / "haeryong").read_bytes()).hexdigest()
    proof["complete"] = (
        bool(proof.get("cases"))
        and all(c.get("ok") for c in proof["cases"])
        and proof.get("failed_stage") is None
        and proof.get("error") is None
        and len(proof.get("expected_negatives", [])) == 7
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
