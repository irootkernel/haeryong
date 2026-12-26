"""Lean headless E2E happy paths and black-box-only process/crash/proxy invariants."""
import http.client
import json
import os
from pathlib import Path
import shutil
import signal
import socket
import sqlite3
import subprocess
import threading
import time
import urllib.parse

import pytest

from .harness import Proxy, operation, port

pytestmark = [pytest.mark.e2e, pytest.mark.e2e_system]


def tree(root):
    source = root / "result-tree"
    source.mkdir(mode=0o700)
    (source / "empty" / "nested").mkdir(parents=True)
    bodies = {"first.html": b"<html>first<script>ordinary()</script></html>",
              ".hidden": b"hidden bytes", "literal\\u2028.txt": b"exact backslash",
              "한글.htm": b"<p>Unicode</p>"}
    for name, body in bodies.items():
        (source / name).write_bytes(body)
    (source / "link").symlink_to("first.html")
    return source, bodies


def test_bootstrap_remembered_session_stop_restart_and_all_revoked_recovery(product, tmp_path, monkeypatch):
    monkeypatch.delenv("AQUARIUM_CONTEXT", raising=False)
    # Former trusted shell & asset routes return typed JSON 404 (trusted_ui_retired), never HTML.
    for retired_shell in ("/", "/connect", "/library", "/settings", "/assets/index.js"):
        shell_status, shell_body, shell_headers = product.request("GET", retired_shell, raw=True)
        assert shell_status == 404, retired_shell
        assert shell_headers.get("Content-Type") == "application/json; charset=utf-8"
        assert shell_headers.get("Content-Security-Policy") == "default-src 'none'; frame-ancestors 'none'"
        assert b"<html" not in shell_body.lower()
        parsed_shell = json.loads(shell_body)
        assert parsed_shell["error"]["code"] == "NOT_FOUND"
        assert parsed_shell["error"]["details"]["reason"] == "trusted_ui_retired"

    # Former Browser Connect pairing routes return typed JSON 404 (browser_pairing_retired).
    pair_status, pair_body, _ = product.request("POST", "/api/v1/auth/pairings", body={"device_label": "retired"})
    assert pair_status == 404
    assert pair_body["error"]["code"] == "NOT_FOUND"
    assert pair_body["error"]["details"]["reason"] == "browser_pairing_retired"

    for path in ["/api/v1/session", "/api/v1/sessions", "/api/v1/operations/unknown",
                 "/api/v1/jobs", "/api/v1/events", "/api/v1/versions/unknown/file"]:
        assert product.request("GET", path)[0] == 401
    # Retired local pairing route returns 404; local owner-sessions enforces loopback HMAC/Origin/Forwarded boundaries.
    assert product.request("GET", "/local/v1/pairings")[0] == 404
    assert product.request("POST", "/local/v1/owner-sessions", body={})[0] == 401
    assert product.request("POST", "/local/v1/owner-sessions", body={}, headers={"Origin": product.endpoint})[0] == 403
    assert product.request("POST", "/local/v1/owner-sessions", body={}, headers={"X-Forwarded-For": "127.0.0.1"})[0] == 403
    assert product.request("POST", "/local/v1/owner-sessions", body={}, headers={"Host": "evil.example:9270"})[0] == 403
    owner = product.owner("original owner")
    stream = http.client.HTTPConnection("127.0.0.1", product.address, timeout=5)
    stream.request("GET", "/api/v1/events", headers={"Authorization": "Bearer " + owner["token"]})
    response = stream.getresponse()
    assert response.status == 200
    closed = threading.Event()

    def read_to_close():
        try:
            response.read()
        except (OSError, http.client.HTTPException):
            pass
        finally:
            closed.set()

    reader = threading.Thread(target=read_to_close, daemon=True)
    reader.start()
    try:
        product.stop()
        assert closed.wait(2), "active stream outlived service stop"
        # Section 9.4 black-box ambient AQUARIUM_CONTEXT scrubbing: launch daemon
        # with AQUARIUM_CONTEXT set in subprocess env and a real git probe shim
        # on PATH, then trigger a daemon-spawned git child (sources capture on an
        # approved git repo) and prove every spawned child sees AQUARIUM_CONTEXT
        # absent and no persisted job/receipt/version inherits the ambient ref.
        real_git = shutil.which("git")
        assert real_git, "git binary required for Section 9.4 child-env probe"
        probe_repo = tmp_path / "ambient-probe-repo"
        probe_repo.mkdir(mode=0o700)
        git_env = {k: v for k, v in os.environ.items() if k not in ("GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE")} | {
            "GIT_CONFIG_GLOBAL": "/dev/null",
            "GIT_CONFIG_NOSYSTEM": "1",
            "GIT_AUTHOR_NAME": "probe",
            "GIT_AUTHOR_EMAIL": "probe@example.invalid",
            "GIT_COMMITTER_NAME": "probe",
            "GIT_COMMITTER_EMAIL": "probe@example.invalid",
        }
        subprocess.run([real_git, "init", "--initial-branch=main"], cwd=probe_repo, env=git_env, check=True, capture_output=True)
        (probe_repo / "note.txt").write_text("probe source body\n", encoding="utf-8")
        subprocess.run([real_git, "add", "-A"], cwd=probe_repo, env=git_env, check=True, capture_output=True)
        subprocess.run([real_git, "commit", "-m", "probe init"], cwd=probe_repo, env=git_env, check=True, capture_output=True)

        probe_log = tmp_path / "git-env-probe.log"
        shim_bin = tmp_path / "shim-bin"
        shim_bin.mkdir(mode=0o700)
        git_shim = shim_bin / "git"
        git_shim.write_text(
            "#!/bin/sh\n"
            f'if [ "${{AQUARIUM_CONTEXT+x}}" = "x" ]; then\n'
            f'  printf "PRESENT:%s\\n" "$AQUARIUM_CONTEXT" >> "{probe_log}"\n'
            f'else\n'
            f'  printf "ABSENT\\n" >> "{probe_log}"\n'
            f'fi\n'
            f'exec "{real_git}" "$@"\n',
            encoding="utf-8",
        )
        git_shim.chmod(0o700)

        ambient_marker = "aq:ambient:leak:daemon-env"
        ambient_env = os.environ | {
            "AQUARIUM_CONTEXT": json.dumps({"v": 1, "refs": [ambient_marker]}),
            "PATH": f"{shim_bin}:{os.environ.get('PATH', '')}",
        }
        product.start(env=ambient_env)
        remembered = product.data("GET", "/api/v1/session", client=owner)
        assert remembered["session_id"] == owner["session"]["session_id"]
        assert remembered["principal_id"] == owner["session"]["principal_id"]

        project_id = product.data("GET", "/api/v1/capabilities", client=owner)["unfiled_project_id"]
        probe_source_id = operation()
        product.cli(
            [
                "sources", "approve",
                "--project", project_id,
                "--source-id", probe_source_id,
                "--kind", "git",
                "--root-path", str(probe_repo),
                "--repo-id", operation(),
                "--retention-mode", "selected_snapshot",
                "--confirmed",
            ],
            client=owner,
        )
        capture_req = tmp_path / "ambient-capture.json"
        capture_req.write_text(
            json.dumps({"source_mode": "current", "selections": [{"source_id": probe_source_id, "paths": [{"path": "note.txt"}]}]}),
            encoding="utf-8",
        )
        captured = product.cli(["sources", "capture", "--project", project_id, "--input", str(capture_req)], client=owner)["data"]["result"]
        assert captured["complete"] is True
        assert probe_log.is_file(), "daemon did not execute git through probe shim"
        probe_lines = [line.strip() for line in probe_log.read_text(encoding="utf-8").splitlines() if line.strip()]
        assert len(probe_lines) >= 1, "expected at least one daemon-spawned git invocation"
        assert all(line == "ABSENT" for line in probe_lines), f"daemon leaked AQUARIUM_CONTEXT to child git process: {probe_lines}"
        assert ambient_marker not in probe_log.read_text(encoding="utf-8")

        scrub_dir = tmp_path / "ambient-scrub-pkg"
        scrub_dir.mkdir(mode=0o700)
        (scrub_dir / "index.html").write_text("<h1>ambient scrub check</h1>")
        import_key, accepted, published = product.import_tree(owner, scrub_dir)
        job = product.data("GET", f"/api/v1/jobs/{accepted['result']['job_id']}", client=owner)
        assert job.get("context_refs") in (None, [])
        all_jobs = product.data("GET", "/api/v1/jobs", client=owner)["items"]
        assert ambient_marker not in json.dumps(all_jobs)
        for j in all_jobs:
            assert j.get("context_refs") in (None, [])
        receipt = product.data("GET", f"/api/v1/operations/{import_key}", client=owner)
        assert ambient_marker not in json.dumps(receipt)
        version = product.data("GET", f"/api/v1/versions/{published['version_id']}", client=owner)
        assert ambient_marker not in json.dumps(version)

        assert product.request("DELETE", "/api/v1/session", client=owner)[0] == 204
        assert product.request("GET", "/api/v1/session", client=owner)[0] == 401
        recovery = product.owner("recovery owner")
        assert recovery["session"]["principal_id"] == owner["session"]["principal_id"]
    finally:
        stream.close()
        reader.join(timeout=5)


def test_signal_shutdown_crash_recovery_and_missing_storage_never_create_substitute(product):
    for selected in (signal.SIGTERM, signal.SIGINT):
        product.process.send_signal(selected)
        assert product.process.wait(timeout=10) == 0
        product.reader.join(timeout=5)
        product.process.stdout.close()
        product.process = None
        assert not (product.data_dir / "runtime" / "endpoint.json").exists()
        product.start()
    product.stop(kill=True)
    product.cli(["status"], code=5)
    product.start()
    product.stop()

    # Real OS TCP loopback EADDRINUSE bind refusal without advertising runtime/endpoint.json.
    occupied_port = port(exclude=(product.address,))
    blocker = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    try:
        blocker.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        blocker.bind(("127.0.0.1", occupied_port))
        blocker.listen(1)
        product.cli(["daemon", "run", "--port", str(occupied_port)], code=4)
        assert not (product.data_dir / "runtime" / "endpoint.json").exists()
    finally:
        blocker.close()

    # Real SQLite WAL journal_mode, FK/integrity check, and private 0600/0700 permissions.
    storage_dir = product.data_dir / "storage"
    db_path = storage_dir / "library.sqlite"
    assert storage_dir.stat().st_mode & 0o777 == 0o700
    assert db_path.stat().st_mode & 0o777 == 0o600
    conn = sqlite3.connect(f"file:{db_path}?mode=ro", uri=True)
    try:
        assert conn.execute("PRAGMA journal_mode").fetchone()[0].lower() == "wal"
        assert conn.execute("PRAGMA foreign_key_check").fetchall() == []
        assert conn.execute("PRAGMA integrity_check").fetchall() == [("ok",)]
    finally:
        conn.close()

    hidden = product.data_dir.with_name("library-offline")
    product.data_dir.rename(hidden)
    product.cli(["daemon", "run"], code=5)
    product.cli(["status"], code=5)
    assert not product.data_dir.exists()
    if os.uname().sysname == "Darwin":
        absent = Path("/Volumes") / ("haeryong-unavailable-" + operation())
        result = subprocess.run([product.binary, "init", "--data-dir", str(absent / "library"), "--json"],
                                capture_output=True, timeout=10)
        assert result.returncode == 5 and not absent.exists()
    product.cli(["init", "--volume-root", str(product.root)], code=5)
    assert not product.data_dir.exists()

    # Real SQLite zero-byte ready DB startup refusal.
    hidden.rename(product.data_dir)
    (product.data_dir / "storage" / "library.sqlite").write_bytes(b"")
    product.cli(["daemon", "run"], code=5)


def test_import_query_retry_exact_files_and_restart(product, owner, tmp_path):
    source, bodies = tree(tmp_path)
    key, accepted, published = product.import_tree(owner, source)
    assert len({key, accepted["upload_create_operation_id"], accepted["upload_complete_operation_id"]}) == 3
    version = published["version_id"]
    repeated = product.cli(["import", str(source), "--operation-id", key], client=owner)["data"]
    assert repeated["result"]["job_id"] == accepted["result"]["job_id"]
    listing = product.files(owner, version, limit=1)
    actual = {entry["path"]: entry for entry in listing}
    assert set(actual) == set(bodies) | {"empty", "empty/nested", "link"}
    for name, body in bodies.items():
        assert actual[name]["kind"] == "file"
        status, data, _ = product.request("GET", f"/api/v1/versions/{version}/file?" + urllib.parse.urlencode({"path": name}), client=owner, raw=True)
        assert status == 200 and data == body
    destination = tmp_path / "first-copy.html"
    product.cli(["files", "get", "--version", version, "--path", "first.html", "--output", str(destination)], client=owner)
    assert destination.read_bytes() == bodies["first.html"]
    copied = tmp_path / "download"
    product.cli(["files", "download", "--version", version, "--output", str(copied)], client=owner)
    assert {name: (copied / name).read_bytes() for name in bodies} == bodies
    assert (copied / "empty" / "nested").is_dir()
    assert (copied / "link").is_symlink() and os.readlink(copied / "link") == "first.html"
    before = [(entry["path"], entry["kind"]) for entry in listing]
    product.stop(kill=True)
    db_file = product.data_dir / "storage" / "library.sqlite"
    assert db_file.stat().st_mode & 0o777 == 0o600
    wal_file = product.data_dir / "storage" / "library.sqlite-wal"
    assert wal_file.exists() and wal_file.stat().st_mode & 0o777 == 0o600
    product.start()
    assert [(entry["path"], entry["kind"]) for entry in product.files(owner, version, 1)] == before
    product.cli(["documents", "show", published["document_id"], "--version", version], client=owner)


@pytest.mark.parametrize("boundary", ["final"])
def test_lost_acknowledgement_recovers_original_dispatch_once(product, owner, tmp_path, boundary):
    source, _ = tree(tmp_path)
    key = operation()
    metadata = tmp_path / "metadata.json"
    metadata.write_text('{"document":{"title":"Captured original title"}}')
    matched = 0

    def drop(method, path, status):
        nonlocal matched
        phase = boundary.removeprefix("metadata_")
        matches = method == "POST" and status in {200, 201, 202} and {
            "create": path == "/api/v1/uploads", "complete": path.endswith("/complete"),
            "final": path == "/api/v1/imports",
        }[phase]
        if matches:
            matched += 1
        return matches and matched == (2 if boundary.startswith("metadata_") else 1)

    with Proxy(product, drop=drop, block_after_drop=True) as proxy:
        caller = proxy.client(owner)
        args = ["import", str(source), "--metadata", str(metadata), "--operation-id", key]
        product.cli(args, client=caller, code=5)
        assert proxy.dropped
        journal_file = caller["caller"] / "journals" / (key + ".json")
        before = json.loads(journal_file.read_text())
        source.rename(tmp_path / "author-input-moved")
        metadata.unlink()
        proxy.release()
        accepted = product.cli(args, client=caller)["data"]
        published = product.job(owner, accepted["result"]["job_id"])
        assert accepted["operation_id"] == key
        after = json.loads(journal_file.read_text())
        assert after["operation_id"] == before["operation_id"]
        for field in ("snapshot", "create_operation_id", "complete_operation_id"):
            assert after["result"][field] == before["result"][field]
            assert after["metadata"][field] == before["metadata"][field]
        version = product.data("GET", "/api/v1/versions/" + published["version_id"], client=owner)
        assert "Captured original title" in json.dumps(version)
        versions = product.data("GET", f"/api/v1/documents/{published['document_id']}/versions", client=owner)
        assert len(versions["items"]) == 1


def test_configuration_runtime_restart_and_protected_connect(product, owner, tmp_path):
    # Persist the test-selected listener through the public API, then remove the
    # ephemeral CLI override so a later committed listener change can restart it.
    initial = product.data("GET", "/api/v1/configuration", client=owner)
    selected_plan = product.data("POST", "/api/v1/configuration/plans", client=owner, body={
        "scope": {"kind": "library"}, "expected_config_revision": initial["config_revision"],
        "changes": {"network": {"listener": {"port": product.address}}},
    })
    product.data("POST", "/api/v1/configuration/plans/" + selected_plan["plan_id"] + "/commit", client=owner,
                 body={"expected_config_revision": selected_plan["base_config_revision"], "confirmed": True})
    product.stop(kill=True)
    product.start(configured=True)
    policy = tmp_path / "security.yaml"
    policy.write_text("security:\n  session_idle_seconds: 30\n")
    plan = product.cli(["config", "plan", str(policy)], client=owner)["data"]["result"]
    product.cli(["config", "apply", plan["plan_id"], "--expected-config-revision", str(plan["base_config_revision"]), "--confirmed"], client=owner)
    status, root_body, _ = product.request("GET", "/", raw=True)
    assert status == 404 and b"trusted_ui_retired" in root_body
    current = product.data("GET", "/api/v1/configuration", client=owner)
    old_address, old_endpoint = product.address, product.endpoint
    selected = port()
    while selected == old_address:
        selected = port()
    endpoint = f"http://127.0.0.1:{selected}"
    network = product.data("POST", "/api/v1/configuration/plans", client=owner, body={
        "scope": {"kind": "library"}, "expected_config_revision": current["config_revision"],
        "changes": {"network": {"listener": {"port": selected}}},
    })
    try:
        product.request("POST", "/api/v1/configuration/plans/" + network["plan_id"] + "/commit", client=owner,
                        body={"expected_config_revision": network["base_config_revision"], "confirmed": True})
    except (OSError, http.client.HTTPException):
        pass  # Committed response loss is reconciled by the original public receipt.
    product.address, product.endpoint = selected, endpoint
    deadline = time.monotonic() + 15
    while True:
        try:
            status, _, _ = product.request("GET", "/health/live", raw=True)
            if status == 200:
                break
        except (OSError, http.client.HTTPException):
            pass
        assert time.monotonic() < deadline, "configured listener did not become ready"
        time.sleep(0.05)
    actual = product.cli(["service", "status"])["data"]
    assert actual["library_id"] == product.identities[-1]["library_id"]
    assert actual["profile_id"] == product.identities[-1]["profile_id"]
    assert actual["instance_id"] != product.identities[-1]["instance_id"]
    with socket.socket() as probe:
        assert probe.connect_ex(("127.0.0.1", old_address)) != 0
    receipt = product.data("GET", "/api/v1/operations/" + network["plan_id"], client=owner)
    assert receipt["original_status"] == 200
    assert receipt["result_metadata"]["config_revision"] == network["base_config_revision"] + 1
    assert product.request("GET", "/api/v1/session", client=owner)[0] == 200
    product.cli(["auth", "sessions", "list", "--endpoint", endpoint], client=owner, code=3)
    product.stop()
    product.address, product.endpoint = old_address, old_endpoint
    product.start()
    status = product.data("GET", "/api/v1/status", client=owner)
    assert status["listener"]["ephemeral_override"] is True


def test_populated_prior_schema_revision_upgrades_with_premigration_snapshot_and_preserves_data(product, owner, tmp_path):
    """Real SQLite populated rev-35 -> rev-36 upgrade exercises pre-migration snapshot, legacy session revocation, config strip, and lossless preservation."""
    source, bodies = tree(tmp_path)
    key = operation()
    accepted = product.cli(["import", str(source), "--operation-id", key], client=owner)["data"]
    published = product.job(owner, accepted["result"]["job_id"])
    doc_id = published["document_id"]
    version_id = published["version_id"]
    receipt_before = product.data("GET", f"/api/v1/operations/{key}", client=owner)
    library_id = product.identities[-1]["library_id"]
    product.stop()

    storage_dir = product.data_dir / "storage"
    db_file = storage_dir / "library.sqlite"
    assert list(storage_dir.glob("pre-migration-*.sqlite")) == []

    # Roll the populated database back from rev 36 to rev 35 (pre-headless retirement),
    # seeding legacy retired config keys so the real binary executes store.go's
    # pre-migration VACUUM INTO snapshot and live rev 35 -> 36 migration.
    conn = sqlite3.connect(str(db_file))
    try:
        assert conn.execute("PRAGMA user_version").fetchone()[0] == 36
        assert conn.execute("SELECT schema_revision FROM libraries").fetchone()[0] == 36
        latest_rev, latest_cfg_raw = conn.execute(
            "SELECT config_revision, validated_json FROM config_revisions ORDER BY config_revision DESC LIMIT 1"
        ).fetchone()
        legacy_cfg = json.loads(latest_cfg_raw)
        legacy_cfg["network"]["remote_enabled"] = True
        legacy_cfg["network"]["external_base_url"] = "https://legacy.private.ts.net:9270"
        legacy_cfg["network"]["allowed_origins"] = ["http://127.0.0.1:9270", "https://legacy.private.ts.net:9270"]
        legacy_cfg["security"]["remember_device_default"] = True
        legacy_cfg["security"]["pairing_expiry_seconds"] = 300
        conn.execute(
            "UPDATE config_revisions SET validated_json = ? WHERE config_revision = ?",
            (json.dumps(legacy_cfg), latest_rev),
        )
        conn.executescript(
            """
            PRAGMA foreign_keys = OFF;
            CREATE TABLE rb_device_sessions(session_id TEXT PRIMARY KEY,principal_id TEXT NOT NULL REFERENCES auth_owner(principal_id),library_id TEXT NOT NULL,auth_epoch TEXT NOT NULL,token_hash TEXT NOT NULL UNIQUE,device_label TEXT NOT NULL,origin TEXT NOT NULL,created_at INTEGER NOT NULL,last_seen_at INTEGER NOT NULL,revoked INTEGER NOT NULL CHECK(revoked IN (0,1)),revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>=1));
            INSERT INTO rb_device_sessions SELECT session_id,principal_id,library_id,auth_epoch,token_hash,device_label,origin,created_at,last_seen_at,revoked,revision FROM device_sessions;
            DROP TABLE device_sessions;
            ALTER TABLE rb_device_sessions RENAME TO device_sessions;
            DELETE FROM resource_revisions WHERE resource_kind = 'config_migration_notice';
            DELETE FROM schema_migrations WHERE revision >= 36;
            UPDATE libraries SET schema_revision = 35;
            PRAGMA user_version = 35;
            PRAGMA foreign_keys = ON;
            PRAGMA wal_checkpoint(TRUNCATE);
            """
        )
    finally:
        conn.close()

    product.start()
    snapshots = sorted(storage_dir.glob("pre-migration-*.sqlite"))
    assert len(snapshots) == 1
    snap = snapshots[0]
    assert snap.stat().st_mode & 0o777 == 0o600
    sconn = sqlite3.connect(f"file:{snap}?mode=ro", uri=True)
    try:
        assert sconn.execute("PRAGMA quick_check").fetchall() == [("ok",)]
        assert sconn.execute("PRAGMA foreign_key_check").fetchall() == []
        assert sconn.execute("SELECT library_id, schema_revision FROM libraries").fetchone() == (library_id, 35)
        assert sconn.execute("SELECT document_id FROM document_versions WHERE version_id = ?", (version_id,)).fetchone() == (doc_id,)
    finally:
        sconn.close()

    uconn = sqlite3.connect(f"file:{db_file}?mode=ro", uri=True)
    try:
        assert uconn.execute("PRAGMA user_version").fetchone()[0] == 36
        assert uconn.execute("SELECT schema_revision FROM libraries").fetchone()[0] == 36
        assert uconn.execute("PRAGMA integrity_check").fetchall() == [("ok",)]
        assert uconn.execute("PRAGMA foreign_key_check").fetchall() == []
        tables = {row[0] for row in uconn.execute("SELECT name FROM sqlite_master WHERE type='table'").fetchall()}
        assert {"manager_credentials", "manager_tool_calls", "manager_notes"} <= tables
        revoked_row = uconn.execute(
            "SELECT revoked, session_kind, revocation_reason FROM device_sessions WHERE session_id = ?",
            (owner["session"]["session_id"],),
        ).fetchone()
        assert revoked_row == (1, "legacy_paired", "retired_legacy_paired_session_epic_015")
    finally:
        uconn.close()

    # Pre-upgrade legacy session is revoked (401); fresh CLI connect succeeds and sees all retained data + migration notice.
    assert product.request("GET", "/api/v1/session", client=owner)[0] == 401
    fresh_owner = product.owner("post-upgrade owner")
    upgraded_cfg = product.data("GET", "/api/v1/configuration", client=fresh_owner)["configuration"]
    for retired_net in ("remote_enabled", "external_base_url", "allowed_origins"):
        assert retired_net not in upgraded_cfg["network"]
    for retired_sec in ("remember_device_default", "pairing_expiry_seconds"):
        assert retired_sec not in upgraded_cfg["security"]
    upgraded_status = product.data("GET", "/api/v1/status", client=fresh_owner)
    assert upgraded_status["listener"].get("migration_notices")

    receipt_after = product.data("GET", f"/api/v1/operations/{key}", client=fresh_owner)
    assert receipt_after["original_status"] == receipt_before["original_status"]
    assert receipt_after["result_metadata"] == receipt_before["result_metadata"]
    shown = product.cli(["documents", "show", doc_id, "--version", version_id], client=fresh_owner)["data"]
    assert shown == product.data("GET", f"/api/v1/versions/{version_id}", client=fresh_owner)
    assert shown["document_id"] == doc_id and shown["version_id"] == version_id
    for name, expected_body in bodies.items():
        status, actual_body, _ = product.request(
            "GET", f"/api/v1/versions/{version_id}/file?" + urllib.parse.urlencode({"path": name}), client=fresh_owner, raw=True
        )
        assert status == 200 and actual_body == expected_body

    # Second restart at latest revision must be idempotent and create no extra pre-migration snapshot.
    product.stop()
    product.start()
    assert sorted(storage_dir.glob("pre-migration-*.sqlite")) == snapshots


def test_manager_notes_and_personas_http_and_cli_under_ai_off(product, owner):
    """Under default ai.enabled: false, manager notes/personas HTTP routes and local CLI commands work end-to-end."""
    http_note_id = "e2e-note-http-1"
    http_marker = "E2E_HTTP_NOTE_BODY_8812"
    cli_note_id = "e2e-note-cli-1"
    cli_marker = "E2E_CLI_NOTE_BODY_4419"

    product.stop()
    db_file = product.data_dir / "storage" / "library.sqlite"
    conn = sqlite3.connect(str(db_file))
    try:
        conn.executemany(
            """
            INSERT INTO manager_notes(
                note_id, scope_kind, scope_targets_json, kind, body,
                origin_attempt_id, created_at, expires_at, deleted_at
            ) VALUES (?, 'library', '[]', 'handoff', ?, 'attempt-e2e-1', ?, NULL, NULL)
            """,
            [
                (http_note_id, http_marker, "2026-12-24T12:00:00Z"),
                (cli_note_id, cli_marker, "2026-12-24T12:01:00Z"),
            ],
        )
        conn.commit()
    finally:
        conn.close()

    # Local CLI smoke while daemon is stopped (single-writer profile lock).
    cli_list = product.cli(["manager", "notes", "list"])
    assert cli_marker not in json.dumps(cli_list)
    assert http_marker not in json.dumps(cli_list)
    ids = [item["note_id"] for item in cli_list["data"]["items"]]
    assert {http_note_id, cli_note_id} <= set(ids)

    cli_shown = product.cli(["manager", "notes", "show", "--note-id", cli_note_id])["data"]
    assert cli_shown["body"] == cli_marker

    cli_personas = product.cli(["manager", "personas", "list"])["data"]
    assert cli_personas["config_revision"] == 1
    assert len(cli_personas["role_contracts"]) == 3

    cli_del = product.cli(["manager", "notes", "delete", "--note-id", cli_note_id])["data"]
    assert cli_del == {"note_id": cli_note_id, "deleted": True}
    product.cli(["manager", "notes", "show", "--note-id", cli_note_id], code=4)

    # Restart daemon under default ai.enabled: false and verify HTTP routes.
    product.start()
    status, raw, _ = product.request("GET", "/api/v1/manager/notes", client=owner, raw=True)
    assert status == 200
    text = raw.decode("utf-8")
    assert http_note_id in text
    assert http_marker not in text

    shown = product.data("GET", f"/api/v1/manager/notes/{http_note_id}", client=owner)
    assert shown["body"] == http_marker

    personas = product.data("GET", "/api/v1/manager/personas", client=owner)
    assert personas["config_revision"] == 1
    assert len(personas["role_contracts"]) == 3

    del_status, _, _ = product.request("DELETE", f"/api/v1/manager/notes/{http_note_id}", client=owner)
    assert del_status == 200

    miss_status, _, _ = product.request("GET", f"/api/v1/manager/notes/{http_note_id}", client=owner)
    assert miss_status == 404


def test_manager_runs_fail_closed_and_proposals_http_and_cli_under_ai_off(product, owner, tmp_path):
    """Under default ai.enabled: false, manager run admission fails closed while proposal list/show/approve work end-to-end."""
    import uuid
    # AI-gated HTTP manager run admission fails closed with 503 FEATURE_NOT_READY.
    run_status, run_body, _ = product.request(
        "POST",
        "/api/v1/manager/runs",
        body={"project_ids": ["any"]},
        client=owner,
        headers={"Idempotency-Key": str(uuid.uuid4())},
    )
    assert run_status == 503
    assert run_body["error"]["code"] == "FEATURE_NOT_READY"

    # Seed one document via real import and one lifecycle_proposal finding in SQLite.
    source, _ = tree(tmp_path)
    key = operation()
    accepted = product.cli(["import", str(source), "--operation-id", key], client=owner)["data"]
    published = product.job(owner, accepted["result"]["job_id"])
    doc_id = published["document_id"]
    ver_id = published["version_id"]
    project = product.data("GET", f"/api/v1/documents/{doc_id}", client=owner)["project_id"]
    finding_id = "e2e-finding-lc-1"
    job_id = "e2e-job-mgr-1"

    product.stop()
    # AI-gated CLI manager run admission fails closed with exit code 5.
    cli_fail = product.cli(["manager", "runs", "start", "--project", project], code=5)
    assert "FEATURE_NOT_READY" in json.dumps(cli_fail)

    db_file = product.data_dir / "storage" / "library.sqlite"
    conn = sqlite3.connect(str(db_file))
    try:
        prop = json.dumps({
            "origin_unit": {"project_id": project, "document_id": doc_id, "version_id": ver_id},
            "operation": "archive",
            "reason_class": "historical",
            "attempt_facts": {"attempt_id": "att-e2e-lc-1"},
        })
        ev = json.dumps([{"kind": "explanation", "version_id": ver_id}])
        conn.execute(
            "INSERT INTO jobs(job_id,kind,state,attempt_generation,cancel_requested,scope,config_revision,permissions_revisions) VALUES(?,?,?,1,0,CAST(? AS BLOB),1,CAST('{}' AS BLOB))",
            (job_id, "scan", "queued", json.dumps({"origin": "manager_run", "run_kind": "manager", "attempt_id": "att-e2e-lc-1"})),
        )
        conn.execute(
            """
            INSERT INTO findings(
                finding_id,job_id,project_id,document_id,version_id,page_path,region_id,
                kind,origin,target_set_id,evidence_json,evidence_fingerprint,rationale,
                uncertainty,proposal_json,status,approval_required,reason,config_revision,
                permissions_revision,applied_ref_json,decided_by,decided_at,revision,created_at,updated_at
            ) VALUES(?,?,?,?,?,NULL,NULL,'lifecycle_proposal','ai',NULL,CAST(? AS BLOB),'fp-e2e-lc-1','Superseded by newer doc','low',CAST(? AS BLOB),'proposed',1,'',1,1,NULL,NULL,NULL,1,'2026-12-24T12:00:00Z','2026-12-24T12:00:00Z')
            """,
            (finding_id, job_id, project, doc_id, ver_id, ev, prop),
        )
        conn.commit()
    finally:
        conn.close()

    # Non-AI-gated CLI list/show work while stopped.
    cli_list = product.cli(["manager", "proposals", "list", "--kind", "lifecycle_proposal"])["data"]
    assert [x["finding_id"] for x in cli_list["items"]] == [finding_id]
    cli_show = product.cli(["manager", "proposals", "show", "--finding", finding_id])["data"]
    assert cli_show["lifecycle"]["operation"] == "archive"
    assert cli_show["lifecycle"]["reason_class"] == "historical"

    # Restart daemon and verify HTTP list/show/approve work under default ai.enabled: false.
    product.start()
    listed = product.data("GET", "/api/v1/manager/proposals?kind=lifecycle_proposal", client=owner)
    assert [x["finding_id"] for x in listed["items"]] == [finding_id]

    show_status, show_body, show_headers = product.request("GET", f"/api/v1/manager/proposals/{finding_id}", client=owner)
    assert show_status == 200
    assert show_body["data"]["lifecycle"]["operation"] == "archive"
    assert show_body["data"]["lifecycle"]["impact"]["version"] == 1
    etag = show_body["data"]["etag"]
    assert {k.lower(): v for k, v in show_headers.items()}["etag"] == etag

    app_status, app_body, _ = product.request(
        "POST",
        f"/api/v1/manager/proposals/{finding_id}/approve",
        client=owner,
        headers={"Idempotency-Key": str(uuid.uuid4()), "If-Match": etag},
    )
    assert app_status == 200
    assert app_body["data"]["result"]["lifecycle"] == "archived"

    doc_after = product.data("GET", f"/api/v1/documents/{doc_id}", client=owner)
    assert doc_after["lifecycle"] == "archived"
