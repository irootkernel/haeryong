"""Stage C assembled unattended operation, older-backup protected restore, and no-repeat reconciliation.

Controlled offline synthetic peer only; zero native model calls and zero real host/network mutations.
"""
from datetime import datetime, timezone
import http.client
import json
import math
import os
from pathlib import Path
import sqlite3
import subprocess
import sys
import time
import urllib.parse

import pytest

from .harness import PrivateClient, Task09ControlledRunner, operation, port, port_range

pytestmark = pytest.mark.e2e


def _utc_now():
    return datetime.now(timezone.utc)


def _parse_utc(value):
    return datetime.fromisoformat(value.replace("Z", "+00:00")).astimezone(timezone.utc)


def _local_cli(app, owner, args, cwd, code=0):
    """Endpoint-free local CLI for authoring/backup/restore (cmd/haeryong rejects --endpoint)."""
    cmd = [
        app.binary,
        *args,
        "--profile", app.profile,
        "--data-dir", str(app.data_dir),
        "--client-dir", str(owner["caller"]),
        "--credential", str(owner["credential"]),
        "--json",
    ]
    res = subprocess.run(cmd, cwd=str(cwd), text=True, capture_output=True, timeout=60)
    wire = json.loads(res.stdout) if res.stdout.strip() else {}
    assert res.returncode == code, {
        "cmd": args[:3],
        "expected": code,
        "actual": res.returncode,
        "stderr": res.stderr[-600:],
        "wire": wire,
    }
    return wire


def _author(app, owner, action, cwd, *args, key=None, code=0):
    return _local_cli(
        app,
        owner,
        ["authoring", action, "--operation-id", key or operation(), *args],
        cwd=cwd,
        code=code,
    )


def _save_json(root, name, payload):
    path = Path(root) / name
    path.write_text(json.dumps(payload, indent=2), encoding="utf-8")
    return path


def _transition(app, owner, document_id, action):
    rev = app.data("GET", f"/api/v1/documents/{document_id}", client=owner)["revision"]
    plan = app.data(
        "POST",
        f"/api/v1/documents/{document_id}/lifecycle-plans",
        client=owner,
        body={"operation": action, "expected_revision": rev},
    )
    return app.data(
        "POST",
        f"/api/v1/lifecycle-plans/{plan['plan_id']}/commit",
        client=owner,
        headers={"Idempotency-Key": operation()},
        body={
            "plan_id": plan["plan_id"],
            "expected_revision": plan["expected_revision"],
            "confirmed": True,
        },
    )


def _commit_cfg(app, owner, scope, changes):
    rev = app.data("GET", "/api/v1/configuration", client=owner)["config_revision"]
    plan_key = operation()
    plan = app.data(
        "POST",
        "/api/v1/configuration/plans",
        client=owner,
        body={"scope": scope, "expected_config_revision": rev, "changes": changes},
        headers={"Idempotency-Key": plan_key},
    )
    committed = app.data(
        "POST",
        f"/api/v1/configuration/plans/{plan['plan_id']}/commit",
        client=owner,
        body={"expected_config_revision": plan["base_config_revision"], "confirmed": True},
        headers={"Idempotency-Key": plan["plan_id"]},
    )
    return committed, plan["plan_id"], committed["config_revision"]


def _pair_owner(app, work_dir, label, tag):
    pairing = app.data("POST", "/api/v1/auth/pairings", body={"device_label": label})
    decision = json.dumps({
        "code": pairing["code"],
        "origin": pairing["origin"],
        "etag": pairing["etag"],
        "operation_id": operation(),
    })
    res = subprocess.run(
        [app.binary, "auth", "approve", pairing["pairing_id"], "--profile", app.profile,
         "--data-dir", str(app.data_dir), "--json"],
        input=decision,
        text=True,
        capture_output=True,
        timeout=30,
    )
    assert res.returncode == 0, res.stderr or res.stdout
    polled = app.data(
        "POST",
        f"/api/v1/auth/pairings/{pairing['pairing_id']}/poll",
        body={"polling_secret": pairing["polling_secret"]},
    )
    caller = Path(work_dir) / f"caller-{tag}"
    caller.mkdir(mode=0o700, exist_ok=True)
    cred_path = caller / "credential.json"
    caps = app.data("GET", "/api/v1/capabilities", client={"token": polled["token"]})
    cred_path.write_text(
        json.dumps({
            "endpoint": app.endpoint,
            "profile": app.profile,
            "library_id": caps["library_id"],
            "token": polled["token"],
        }),
        encoding="utf-8",
    )
    os.chmod(cred_path, 0o600)
    return PrivateClient({
        "token": polled["token"],
        "session": polled["session"],
        "credential": cred_path,
        "caller": caller,
        "flags": [
            "--profile", app.profile,
            "--endpoint", app.endpoint,
            "--client-dir", str(caller),
            "--credential", str(cred_path),
            "--json",
        ],
    })


def _open_sse(endpoint, token, timeout=5.0, last_event_id=None):
    parsed = urllib.parse.urlsplit(endpoint)
    conn = http.client.HTTPConnection(parsed.hostname, parsed.port, timeout=timeout)
    headers = {
        "Authorization": f"Bearer {token}",
        "Accept": "text/event-stream",
    }
    if last_event_id:
        headers["Last-Event-ID"] = last_event_id
    conn.request("GET", "/api/v1/events", headers=headers)
    resp = conn.getresponse()
    assert resp.status == 200, f"expected 200 SSE stream, got {resp.status}"
    return conn, resp


def _wait_job(app, owner, job_id, states, timeout=45):
    deadline = time.monotonic() + timeout
    last = None
    while time.monotonic() < deadline:
        last = app.data("GET", f"/api/v1/jobs/{job_id}", client=owner)
        if last["state"] in states:
            return last
        time.sleep(0.1)
    raise AssertionError(f"job {job_id} stayed {last and last.get('state')} (error={last and last.get('error')}); wanted {states}")


def _collect_pages(app, owner, base_route):
    rows, cursor = [], None
    while True:
        sep = "&" if "?" in base_route else "?"
        route = f"{base_route}{sep}cursor={urllib.parse.quote(cursor)}" if cursor else base_route
        page = app.data("GET", route, client=owner)
        rows.extend(page["items"])
        cursor = page.get("next_cursor")
        if cursor is None:
            return rows


def _peer_counts(events):
    return {
        "execute_entry": sum(1 for e in events if e.get("phase") == "execute_entry"),
        "sent": sum(1 for e in events if e.get("phase") == "sent"),
        "entered": sum(1 for e in events if e.get("phase") == "entered"),
        "reconcile": sum(1 for e in events if e.get("phase") == "reconcile"),
    }


def _scan_child_ids(app, owner, scan_job_id):
    children = {scan_job_id}
    for j in app.data("GET", "/api/v1/jobs", client=owner)["items"]:
        if j.get("parent_job_id") == scan_job_id:
            children.add(j["job_id"])
    for d in _collect_pages(app, owner, f"/api/v1/drafts?scan_job_id={scan_job_id}"):
        if d.get("job_id"):
            children.add(d["job_id"])
    return children


def _ro_sqlite_query(db_path, sql, params=()):
    conn = sqlite3.connect(f"file:{db_path}?mode=ro", uri=True)
    try:
        return conn.execute(sql, params).fetchall()
    finally:
        conn.close()


def _schedule_entry(app, owner, key="library"):
    sched = app.data("GET", "/api/v1/status", client=owner)["scheduler"]
    for row in sched.get("schedules", []):
        if row.get("schedule_key") == key:
            return row, sched
    raise AssertionError(f"schedule {key!r} missing from status: {sched}")


def _make_html_dir(parent, name, title, body):
    d = Path(parent) / name
    d.mkdir(parents=True, exist_ok=True)
    (d / "page.html").write_text(
        f"<!doctype html><html><head><title>{title}</title></head>"
        f"<body><section id='s1'><h1>{title}</h1><p>{body}</p></section></body></html>",
        encoding="utf-8",
    )
    return d


def test_stage_c_unattended_operation_and_older_backup_recovery(
        binaries, tmp_path):
    from tests.contracts import contract as c

    receipts_dir = tmp_path / "public-receipts"
    receipts_dir.mkdir(mode=0o700)
    local_cwd = tmp_path / "cli-cwd"
    local_cwd.mkdir(mode=0o700)

    def save(name, payload):
        (receipts_dir / f"{name}.json").write_text(
            json.dumps(payload, indent=2, sort_keys=True) + "\n", encoding="utf-8",
        )
        return payload

    runner = Task09ControlledRunner(binaries / "haeryong", tmp_path / "stage-c-controlled")
    held_fd = None
    old_process = None
    sse_conn = None
    drop_conn = None
    try:
        # =====================================================================
        # PHASE 1: Pre-backup 5-project baseline, synthetic private exposure,
        #          held authoring dir_fd/cwd, pre-trashed witness, peer pairing,
        #          and verified older backup B_old (zero pre-backup runs).
        # =====================================================================
        runner.set_control(default_phase="release", output="topic_and_gap")
        info = runner.start(mode="fresh")
        app, owner = runner.product, runner.owner
        project_a, doc_a, ver_a = info["project_id"], info["document_id"], info["version_id"]
        project_b, doc_b, ver_b = info["second_project_id"], info["second_document_id"], info["second_version_id"]

        project_skip = app.data(
            "POST", "/api/v1/projects", client=owner,
            body={"name": "Stage C Skip Project"}, headers={"Idempotency-Key": operation()},
        )["project_id"]
        project_c = app.data(
            "POST", "/api/v1/projects", client=owner,
            body={"name": "Stage C Fence Project C"}, headers={"Idempotency-Key": operation()},
        )["project_id"]
        project_d = app.data(
            "POST", "/api/v1/projects", client=owner,
            body={"name": "Stage C Override Project D"}, headers={"Idempotency-Key": operation()},
        )["project_id"]

        _, _, imp_skip = app.import_tree(
            owner, _make_html_dir(tmp_path, "doc-skip", "Skip Doc", "All semantic modes disabled."),
            extra=("--project", project_skip, "--new-document"),
        )
        _, _, imp_c = app.import_tree(
            owner, _make_html_dir(tmp_path, "doc-c", "Fence Doc C", "Added mid-run to prove expansion fence."),
            extra=("--project", project_c, "--new-document"),
        )
        _, _, imp_d = app.import_tree(
            owner, _make_html_dir(tmp_path, "doc-d", "Override Doc D", "Isolated 3600s project schedule override."),
            extra=("--project", project_d, "--new-document"),
        )
        _, _, imp_trash = app.import_tree(
            owner, _make_html_dir(tmp_path, "doc-trash", "Trash Witness", "Trashed before B_old; purged in Ph2."),
            extra=("--project", project_b, "--new-document"),
        )
        doc_trash = imp_trash["document_id"]
        doc_skip = imp_skip["document_id"]

        # Configure synthetic same-host private exposure (test_copies.py:42-71) +
        # long 3600s library schedule + owner-confirmed retention (trash=75s) BEFORE B_old.
        ext_host = "node.private.ts.net:9443"
        ext_origin = "https://" + ext_host
        render_origin = "https://node.private.ts.net:9444"
        pool_base = port_range(8, exclude=(app.address,))
        upstream_port = port(exclude=(app.address, *range(pool_base, pool_base + 8)))
        mapping = {
            "version_id": ver_a,
            "origin": render_origin,
            "upstream": f"http://127.0.0.1:{upstream_port}",
            "reassignable": False,
        }
        doctor_mapping = {
            "version_id": ver_a,
            "origin": render_origin,
            "upstream": f"http://127.0.0.1:{upstream_port}",
        }
        _commit_cfg(app, owner, {"kind": "library"}, {
            "network": {
                "listener": {"bind": "127.0.0.1", "port": app.address},
                "remote_enabled": True,
                "external_base_url": ext_origin,
                "allowed_origins": [app.endpoint, ext_origin],
                "renderer_pool": {"base_port": pool_base, "count": 4},
                "renderer_mappings": [mapping],
            },
            "maintenance": {
                "schedule": {"mode": "interval", "interval_seconds": 3600, "timezone": "UTC"},
                "scope": "selected_projects",
                "project_ids": [project_a, project_b, project_skip, project_d],
                "depth": "deep_semantic",
                "missed_runs": "coalesce_one",
                "max_concurrent_ai_jobs": 1,
                "max_provider_attempts_per_run": 16,
                "max_run_seconds": 1800,
                "auto_apply": {
                    "backlink_index_repair": "auto",
                    "related_explanation": "propose",
                    "topic_assignment": "auto",
                    "freshness_assessment": "propose",
                },
                "content_generation": "draft",
            },
            "retention": {
                "auto_purge_enabled": True,
                "trash": "75s",
            },
        })
        # Omit provider_id on project_skip so the library run ceiling stays intact for
        # project_a/project_b (service.go:699 / scan_budget.go:426-458) while project_skip
        # deterministically skips Stage-2 at candidates.go:2529 (provider_not_configured).
        _commit_cfg(app, owner, {"kind": "project", "project_id": project_skip}, {
            "source_mode_default": "pinned",
        })
        _commit_cfg(app, owner, {"kind": "project", "project_id": project_c}, {
            "provider_id": "codex",
            "source_mode_default": "pinned",
        })
        _commit_cfg(app, owner, {"kind": "project", "project_id": project_d}, {
            "provider_id": "codex",
            "source_mode_default": "pinned",
            "maintenance": {
                "schedule": {"mode": "interval", "interval_seconds": 3600, "timezone": "UTC"},
            },
        })

        # Restart runner so configured private exposure becomes active on the bound endpoint.
        pre_restart_drain = runner.stop(kill=False)
        assert pre_restart_drain["active"] == 0 and pre_restart_drain["native_model_calls"] == 0
        runner.start(mode="restart")
        app, owner = runner.product, runner.owner

        pre_doctor = app.cli(["doctor"], client=owner)["data"]["endpoint_checks"]
        save("ph1-pre-restore-doctor", pre_doctor)
        assert pre_doctor["configured_local_endpoint"] == app.endpoint
        assert pre_doctor["runtime_local_endpoint"] == app.endpoint
        assert pre_doctor["ephemeral_override"] is True
        assert pre_doctor["remote_enabled"] is True
        assert pre_doctor["external_base_url"] == ext_origin
        assert pre_doctor["renderer_mappings"] == [{**doctor_mapping, "configured": True, "supported": True, "reason": None}]
        pre_ext_status, _, _ = app.request(
            "GET", "/api/v1/session", client=owner,
            headers={"Host": ext_host, "Origin": ext_origin},
        )
        assert pre_ext_status == 200, f"expected active pre-restore private exposure 200, got {pre_ext_status}"

        # Pair second device peer_owner BEFORE B_old so its session exists inside B_old.
        peer_owner = _pair_owner(app, tmp_path, "Stage C Peer Device", "peer")
        peer_session_id = peer_owner["session"]["session_id"]
        assert app.data("GET", "/api/v1/session", client=peer_owner)["session_id"] == peer_session_id

        # Held local authoring tree (test_authoring.py:90-104) BEFORE B_old.
        opened = _author(app, owner, "open", local_cwd, "--project", project_a)["data"]
        author_root = Path(opened["absolute_path"])
        (author_root / "overview.html").write_text("<h1>saved candidate</h1>", encoding="utf-8")
        lease_file = _save_json(tmp_path, "author-lease.json", opened)
        submitted = _author(app, owner, "submit", local_cwd, "--input", str(lease_file))["data"]
        saved_work = submitted["work"]
        saved_draft = submitted["draft"]
        assert saved_work["unsaved_bytes_backed_up"] is False
        (author_root / "unsaved.txt").write_text("only in prior mutable tree", encoding="utf-8")
        held_fd = os.open(author_root, os.O_RDONLY | os.O_DIRECTORY)
        old_process = subprocess.Popen(
            [
                sys.executable, "-B", "-c",
                "import sys; sys.stdin.readline(); open('old-cwd.txt','w').write('still on prior cwd'); print('done')",
            ],
            cwd=str(author_root),
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL,
            text=True,
        )

        # Move doc_trash to Trash via actual lifecycle plan/commit BEFORE B_old.
        _transition(app, owner, doc_trash, "trash")
        assert any(row["document_id"] == doc_trash for row in app.data("GET", "/api/v1/trash", client=owner)["items"])

        before_caps = app.data("GET", "/api/v1/capabilities", client=owner)
        save("ph1-caps-before-backup", before_caps)

        # Create and verify older backup B_old via endpoint-free local CLI.
        backups_dir = tmp_path / "backups"
        backups_dir.mkdir(mode=0o700)
        b_create = _local_cli(app, owner, ["backup", "create", "--destination", str(backups_dir)], cwd=tmp_path)["data"]["result"]
        _wait_job(app, owner, b_create["job_id"], {"completed"}, timeout=90)
        b_old_dir = backups_dir / b_create["set_id"]
        b_verify = _local_cli(app, owner, ["backup", "verify", "--input", str(b_old_dir)], cwd=tmp_path)["data"]
        assert b_verify["valid"] is True

        # Non-vacuous pre-backup assertions: B_old captured doc_trash in Trash & zero scheduled runs fired.
        st_b_old = app.data("GET", "/api/v1/status", client=owner)
        save("ph1-status-after-b-old", st_b_old)
        assert st_b_old["backup"]["last_complete_verified"]["set_id"] == b_create["set_id"]
        assert any(row["document_id"] == doc_trash for row in app.data("GET", "/api/v1/trash", client=owner)["items"])
        lib_sched_b_old, _ = _schedule_entry(app, owner, "library")
        proj_d_sched_b_old, _ = _schedule_entry(app, owner, f"project:{project_d}")
        assert lib_sched_b_old.get("last_job_id") is None
        assert proj_d_sched_b_old.get("last_job_id") is None
        pre_backup_counts = _peer_counts(runner.peer_events())
        assert pre_backup_counts["execute_entry"] == 0 and pre_backup_counts["sent"] == 0 and pre_backup_counts["entered"] == 0

        # =====================================================================
        # PHASE 2: Live-daemon M20 active-SSE revocation, natural sched_scan_1
        #          (mid-run narrowing + expansion fence + Stage-2 skipped/assessed
        #          vs top-level freshness aggregate), and pre-restore Trash purge.
        # =====================================================================
        ev_pre_sse = app.data("GET", "/api/v1/events?transport=poll", client=owner)
        pre_sse_head = int(ev_pre_sse["head"])
        pre_sse_cursor = f"{ev_pre_sse['stream_epoch']}:{pre_sse_head}"
        sse_conn, sse_resp = _open_sse(app.endpoint, peer_owner["token"], timeout=6.0, last_event_id=pre_sse_cursor)
        # Emit one real config change and drain its exact complete policy.changed SSE frame BEFORE revocation.
        _, post_b_old_op_id, pre_revoke_cfg_rev = _commit_cfg(app, owner, {"kind": "library"}, {
            "security": {"pairing_expiry_seconds": 240},
        })
        pre_revoke_seq = None
        cur_event = None
        cur_id_seq = None
        cur_data = None
        seen_pre_policy = False
        deadline_pre_sse = time.monotonic() + 6.0
        while time.monotonic() < deadline_pre_sse:
            line = sse_resp.readline()
            if not line:
                break
            text = line.decode("utf-8", errors="replace").strip()
            if text.startswith("id:") and ":" in text[3:]:
                cur_id_seq = int(text.split(":")[-1])
            elif text.startswith("event:"):
                cur_event = text[len("event:"):].strip()
            elif text.startswith("data:"):
                cur_data = text[len("data:"):].strip()
            elif text == "":
                if cur_event == "policy.changed" and cur_id_seq is not None and cur_id_seq > pre_sse_head and cur_data:
                    payload = json.loads(cur_data)
                    if payload.get("revision") == pre_revoke_cfg_rev:
                        pre_revoke_seq = cur_id_seq
                        seen_pre_policy = True
                        break
                cur_event, cur_id_seq, cur_data = None, None, None
        assert seen_pre_policy and pre_revoke_seq is not None, (
            f"expected live policy.changed (rev={pre_revoke_cfg_rev}, seq>{pre_sse_head}) before revocation"
        )

        # Revoke peer_owner via DELETE /api/v1/sessions/{id}; active stream must close promptly.
        rev_status, _, _ = app.request("DELETE", f"/api/v1/sessions/{peer_session_id}", client=owner)
        assert rev_status in {200, 204}, f"expected 200/204 on session revoke, got {rev_status}"
        # Trigger a new event after revocation (seq > pre_revoke_seq) and require bounded EOF with zero delivery.
        _commit_cfg(app, owner, {"kind": "library"}, {"security": {"pairing_expiry_seconds": 300}})
        eof_observed = False
        deadline_sse = time.monotonic() + 5.0
        while time.monotonic() < deadline_sse:
            chunk = sse_resp.readline()
            if not chunk:
                eof_observed = True
                break
            line_txt = chunk.decode("utf-8", errors="replace").strip()
            if line_txt.startswith("id:") and ":" in line_txt[3:]:
                seq = int(line_txt.split(":")[-1])
                if seq > pre_revoke_seq:
                    raise AssertionError(f"revoked peer SSE received post-revocation event seq={seq} > {pre_revoke_seq}")
        assert eof_observed, "revoked peer SSE did not reach bounded EOF after session revocation"
        sse_conn.close()
        sse_conn = None
        assert app.request("GET", "/api/v1/session", client=peer_owner)[0] == 401

        # Arm hold and switch library schedule to 60s (project_d stays at 3600s).
        entered_before_s1 = _peer_counts(runner.peer_events())["entered"]
        runner.set_control(default_phase="hold", output="topic_and_gap")
        _commit_cfg(app, owner, {"kind": "library"}, {
            "maintenance": {
                "schedule": {"mode": "interval", "interval_seconds": 60, "timezone": "UTC"},
            },
        })

        sched_scan_1 = None
        deadline = time.monotonic() + 75
        while time.monotonic() < deadline:
            row, _ = _schedule_entry(app, owner, "library")
            if row.get("last_job_id"):
                sched_scan_1 = row["last_job_id"]
                break
            time.sleep(0.2)
        assert sched_scan_1 is not None, "library schedule did not admit sched_scan_1 within 75s"

        def _diag_scan_wait(scan_id):
            job = app.data("GET", f"/api/v1/jobs/{scan_id}", client=owner)
            res = job.get("result") if isinstance(job.get("result"), dict) else {}
            rep_status, rep_body, _ = app.request("GET", f"/api/v1/jobs/{scan_id}/maintenance-report", client=owner)
            rep_data = rep_body.get("data") if isinstance(rep_body, dict) and isinstance(rep_body.get("data"), dict) else rep_body
            st = app.data("GET", "/api/v1/status", client=owner)
            all_jobs = app.data("GET", "/api/v1/jobs", client=owner).get("items", [])
            children = [
                {
                    "job_id": j.get("job_id") or j.get("id"),
                    "kind": j.get("kind"),
                    "state": j.get("state"),
                    "reason": j.get("reason"),
                    "error": j.get("error"),
                }
                for j in all_jobs
                if (j.get("scope") or {}).get("scan_job_id") == scan_id
                or j.get("parent_job_id") == scan_id
                or j.get("kind") in {"maintenance_semantic", "generation", "scan"}
            ]
            pub_items = [
                {
                    "ordinal": it.get("ordinal"),
                    "version_id": it.get("version_id"),
                    "state": it.get("state"),
                    "reason": it.get("reason"),
                }
                for it in _collect_pages(app, owner, f"/api/v1/jobs/{scan_id}/items")
            ]
            ro_items = [
                {
                    "ordinal": r[0],
                    "project_id": r[1],
                    "version_id": r[2],
                    "state": r[3],
                    "reason": r[4],
                    "stage": r[5],
                    "semantic_state": r[6],
                    "semantic_reason": r[7],
                }
                for r in _ro_sqlite_query(
                    app.data_dir / "storage" / "library.sqlite",
                    "SELECT ordinal, project_id, version_id, state, reason, stage, "
                    "json_extract(detail, '$.semantic_state'), "
                    "json_extract(detail, '$.semantic_reason') "
                    "FROM job_items WHERE job_id = ? ORDER BY ordinal",
                    (scan_id,),
                )
            ]
            diag = {
                "scan_id": scan_id,
                "job": {
                    "state": job.get("state"),
                    "reason": job.get("reason"),
                    "error": job.get("error"),
                    "semantic": res.get("semantic"),
                    "requested_scope": res.get("requested_scope"),
                    "schedule_trigger": res.get("schedule_trigger"),
                    "counts": res.get("counts"),
                },
                "maintenance_report_status": rep_status,
                "maintenance_report": rep_data,
                "children": children,
                "items_public": pub_items,
                "items_ro_sqlite": ro_items,
                "status": {
                    "provider": st.get("provider"),
                    "scheduler": st.get("scheduler"),
                },
                "peer_counts": _peer_counts(runner.peer_events()),
            }
            save("ph2-sched-scan-1-zero-entered-diag", diag)
            return json.dumps(diag, indent=2, sort_keys=True)

        deadline = time.monotonic() + 25
        poll_tick = 0
        while time.monotonic() < deadline:
            if _peer_counts(runner.peer_events())["entered"] > entered_before_s1:
                break
            if poll_tick % 10 == 0:
                cur_s1 = app.data("GET", f"/api/v1/jobs/{sched_scan_1}", client=owner)
                if cur_s1.get("state") in {"completed", "failed", "cancelled", "paused"}:
                    if _peer_counts(runner.peer_events())["entered"] <= entered_before_s1:
                        raise AssertionError(
                            f"sched_scan_1 reached terminal state {cur_s1.get('state')!r} with zero new entered:\n"
                            + _diag_scan_wait(sched_scan_1)
                        )
                    break
            poll_tick += 1
            time.sleep(0.05)
        if _peer_counts(runner.peer_events())["entered"] <= entered_before_s1:
            raise AssertionError(
                f"sched_scan_1 did not emit entered > {entered_before_s1} within 25s:\n"
                + _diag_scan_wait(sched_scan_1)
            )

        # Mid-run narrowing on project_a + expansion fence adding project_c to maintenance.project_ids.
        _commit_cfg(app, owner, {"kind": "library"}, {
            "maintenance": {
                "project_ids": [project_a, project_b, project_skip, project_d, project_c],
            },
        })
        _commit_cfg(app, owner, {"kind": "project", "project_id": project_a}, {
            "maintenance": {
                "auto_apply": {"topic_assignment": "propose"},
                "content_generation": "propose",
            },
        })

        runner.set_control(default_phase="release", output="topic_and_gap")
        done_s1 = _wait_job(app, owner, sched_scan_1, {"completed", "failed", "paused"}, timeout=45)
        assert done_s1["state"] == "completed", done_s1

        c.validate("scan_report", done_s1["result"])
        rep_s1 = app.data("GET", f"/api/v1/jobs/{sched_scan_1}/maintenance-report", client=owner)
        c.validate("maintenance_report", rep_s1)
        save("ph2-sched-scan-1-report", rep_s1)

        assert done_s1["result"]["schedule_trigger"]["schedule_key"] == "library"
        assert done_s1["result"]["schedule_trigger"]["outcome"] == "triggered"
        assert rep_s1["run_snapshot"]["schedule_trigger"]["schedule_key"] == "library"
        assert set(done_s1["result"]["requested_scope"]["project_ids"]) == {project_a, project_b, project_skip}

        # Public /jobs/{id}/items projection (ScanItemView: ordinal/version/state/reason) +
        # test-owned read-only SQLite job_items.detail correlation (candidates.go:2496-2540, 5425).
        items_s1 = _collect_pages(app, owner, f"/api/v1/jobs/{sched_scan_1}/items")
        save("ph2-sched-scan-1-items-public", items_s1)
        public_by_ordinal = {it["ordinal"]: it for it in items_s1}
        assert len(public_by_ordinal) == len(items_s1) and len(items_s1) >= 3
        db_item_rows = _ro_sqlite_query(
            app.data_dir / "storage" / "library.sqlite",
            "SELECT ordinal, project_id, version_id, "
            "json_extract(detail, '$.semantic_state'), "
            "json_extract(detail, '$.semantic_reason') "
            "FROM job_items WHERE job_id = ? ORDER BY ordinal",
            (sched_scan_1,),
        )
        save("ph2-sched-scan-1-items-ro-sqlite-detail", [
            {
                "ordinal": r[0], "project_id": r[1], "version_id": r[2],
                "semantic_state": r[3], "semantic_reason": r[4],
            }
            for r in db_item_rows
        ])
        skip_rows = [
            r for r in db_item_rows
            if r[1] == project_skip and r[2] == imp_skip["version_id"]
            and r[3] == "skipped" and r[4] == "provider_not_configured"
            and r[0] in public_by_ordinal
            and public_by_ordinal[r[0]].get("version_id") == imp_skip["version_id"]
            and public_by_ordinal[r[0]].get("state") == "completed"
            and public_by_ordinal[r[0]].get("reason") == "ok"
        ]
        assessed_rows = [
            r for r in db_item_rows
            if r[1] == project_b and r[2] == ver_b
            and r[3] == "assessed"
            and r[0] in public_by_ordinal
            and public_by_ordinal[r[0]].get("version_id") == ver_b
            and public_by_ordinal[r[0]].get("state") == "completed"
            and public_by_ordinal[r[0]].get("reason") == "ok"
        ]
        assert skip_rows, f"expected provider_not_configured skipped row for project_skip tied to public item: {db_item_rows}"
        assert assessed_rows, f"expected assessed Stage-2 row for project_b tied to public item: {db_item_rows}"

        # Top-level freshness aggregate (assessments.go:294-447; controlledPeer emits partial, never assessed).
        sem_s1 = rep_s1["run_snapshot"]["semantic"]
        assert sem_s1["eligible"] >= 3
        assert sem_s1["skipped"] >= 1
        assert sem_s1["assessed"] == 0
        assert sem_s1["complete"] is False

        # Policy audit & findings correlation (project_a narrowed vs project_b auto/draft).
        audit_s1 = done_s1["result"]["policy_audit"]
        assert audit_s1["captured_config_revision"] < audit_s1["last_evaluated_config_revision"]
        assert audit_s1["project_modes"][project_a]["content_generation"] == "propose"
        assert audit_s1["project_modes"][project_a]["auto_apply"]["topic_assignment"] == "propose"
        assert audit_s1["project_modes"][project_b]["content_generation"] == "draft"
        assert audit_s1["project_modes"][project_b]["auto_apply"]["topic_assignment"] == "auto"
        assert len(audit_s1.get("observations", [])) >= 1

        findings_s1 = []
        cursor = None
        while True:
            route = f"/api/v1/jobs/{sched_scan_1}/findings" + (f"?cursor={urllib.parse.quote(cursor)}" if cursor else "")
            page = app.data("GET", route, client=owner)
            c.validate("finding_page", page)
            findings_s1.extend(page["items"])
            cursor = page["next_cursor"]
            if cursor is None:
                break
        f_a_topics = [f for f in findings_s1 if f["project_id"] == project_a and f["kind"] == "topic_assignment"]
        f_a_gaps = [f for f in findings_s1 if f["project_id"] == project_a and f["kind"] == "new_version_proposal"]
        f_b_topics = [f for f in findings_s1 if f["project_id"] == project_b and f["kind"] == "topic_assignment"]
        assert f_a_topics and all(f["status"] == "proposed" for f in f_a_topics)
        assert f_a_gaps and all(f["status"] == "proposed" for f in f_a_gaps)
        assert f_b_topics and all(f["status"] == "applied" for f in f_b_topics)

        drafts_s1 = _collect_pages(app, owner, f"/api/v1/drafts?scan_job_id={sched_scan_1}")
        assert any(d["project_id"] == project_b and d["generation_link"]["admission_kind"] == "scan_policy" for d in drafts_s1)
        assert not any(d["project_id"] == project_a for d in drafts_s1)

        # Re-expanding project_a leaves sched_scan_1's pending proposed findings unchanged.
        _commit_cfg(app, owner, {"kind": "project", "project_id": project_a}, {
            "maintenance": {
                "auto_apply": {"topic_assignment": "auto"},
                "content_generation": "draft",
            },
        })
        f_a_recheck = _collect_pages(app, owner, f"/api/v1/jobs/{sched_scan_1}/findings")
        for orig in f_a_gaps:
            cur = next(f for f in f_a_recheck if f["finding_id"] == orig["finding_id"])
            assert cur["status"] == "proposed" and cur["revision"] == orig["revision"]

        # Wait past 75s trash cutoff for live daemon retention sweep to purge doc_trash.
        sweep_job_id = None
        deadline = time.monotonic() + 95
        while time.monotonic() < deadline:
            trash_now = app.data("GET", "/api/v1/trash", client=owner)["items"]
            if not any(row["document_id"] == doc_trash for row in trash_now):
                audit_page = app.data("GET", "/api/v1/retention/audit?limit=100", client=owner)
                c.validate("retention_audit_page", audit_page)
                matches = [
                    row for row in audit_page["items"]
                    if row["category"] == "trash" and row["target_id"] == doc_trash and row["outcome"] == "purged"
                ]
                if matches:
                    sweep_job_id = matches[0]["job_id"]
                    save("ph2-retention-audit-purged", audit_page)
                    break
            time.sleep(0.5)
        assert sweep_job_id, "live daemon retention sweep did not purge expired doc_trash"
        assert app.request("GET", f"/api/v1/documents/{doc_trash}", client=owner)[0] == 404
        sweep_job = app.data("GET", f"/api/v1/jobs/{sweep_job_id}", client=owner)
        assert sweep_job["kind"] == "lifecycle"

        # Capture pre-loss event cursor for Phase 4 stale-cursor resync check.
        ev_before = app.data("GET", "/api/v1/events?transport=poll", client=owner)
        old_cursor = f"{ev_before['stream_epoch']}:{ev_before['head']}"

        # =====================================================================
        # PHASE 3: Occurrence-pinned sched_scan_2 under hold_unknown, distinct
        #          client drop, tightened open deadline + pre-kill assertions,
        #          real SIGKILL, offline refusal, stored next_due_at missed-run
        #          restart, all-lineage Execute/sent accounting, and sched_scan_3 drain.
        # =====================================================================
        armed_at_utc = _utc_now()
        runner.set_control(default_phase="hold_unknown", reconcile_state="outcome_unknown")

        # Pin sched_scan_2 to the FIRST library occurrence whose scheduled_due_at > armed_at_utc.
        sched_scan_2 = None
        intermediate_scans = set()
        deadline = time.monotonic() + 85
        while time.monotonic() < deadline:
            row, _ = _schedule_entry(app, owner, "library")
            cand = row.get("last_job_id")
            if cand and cand != sched_scan_1 and cand not in intermediate_scans:
                j_cand = app.data("GET", f"/api/v1/jobs/{cand}", client=owner)
                trig = (j_cand.get("result") or {}).get("schedule_trigger") or {}
                due_raw = trig.get("scheduled_due_at")
                if due_raw and _parse_utc(due_raw) > armed_at_utc:
                    sched_scan_2 = cand
                    break
                intermediate_scans.add(cand)
            time.sleep(0.2)
        assert sched_scan_2 is not None, "no library occurrence admitted with scheduled_due_at > armed_at_utc"

        # Wait until sched_scan_2 spawns a held child attempt with acknowledged 'entered'.
        uncertain_child_id = None
        pre_kill_event = None
        deadline = time.monotonic() + 30
        while time.monotonic() < deadline:
            s2_children = _scan_child_ids(app, owner, sched_scan_2) - {sched_scan_2}
            events_now = runner.peer_events()
            for ev in events_now:
                if ev.get("phase") == "entered" and ev.get("job_id") in s2_children:
                    uncertain_child_id = ev["job_id"]
                    pre_kill_event = ev
                    break
            if uncertain_child_id is not None:
                break
            time.sleep(0.05)
        assert uncertain_child_id is not None and pre_kill_event is not None, "sched_scan_2 child did not enter hold_unknown"

        pre_child = app.data("GET", f"/api/v1/jobs/{uncertain_child_id}", client=owner)
        pre_parent = app.data("GET", f"/api/v1/jobs/{sched_scan_2}", client=owner)
        assert set(pre_parent["result"]["requested_scope"]["project_ids"]) == {project_a, project_b, project_skip, project_c}
        assert pre_child["state"] == "running"
        assert (pre_child.get("provider_attempts") or {}).get("latest_state") == "running"

        attempt_id = pre_kill_event["attempt_id"]
        pre_attempt_gen = pre_child["attempt_generation"]
        pre_child_etag = pre_child.get("etag")
        # Test-owned read-only SQLite observation for exact request_sha256 (X06) and
        # scan_runs.started_at (authoritative scan deadline clock; domain.Job omits created_at).
        att_rows = _ro_sqlite_query(
            app.data_dir / "storage" / "library.sqlite",
            "SELECT request_sha256 FROM provider_attempts WHERE attempt_id=?",
            (attempt_id,),
        )
        assert att_rows and att_rows[0][0], f"missing provider_attempts row for {attempt_id}"
        pre_request_sha256 = att_rows[0][0]
        run_rows = _ro_sqlite_query(
            app.data_dir / "storage" / "library.sqlite",
            "SELECT started_at FROM scan_runs WHERE job_id=?",
            (sched_scan_2,),
        )
        assert run_rows and isinstance(run_rows[0][0], str) and run_rows[0][0].strip(), (
            f"missing non-empty scan_runs.started_at for {sched_scan_2}: {run_rows}"
        )
        scan_started_dt = _parse_utc(run_rows[0][0])

        lib_row_pre_kill, _ = _schedule_entry(app, owner, "library")
        next_due_before = lib_row_pre_kill["next_due_at"]
        assert next_due_before, f"expected persisted next_due_at before kill: {lib_row_pre_kill}"
        next_due_dt = _parse_utc(next_due_before)

        # Client suspension/loss distinct from daemon kill: open & abruptly drop owner SSE stream.
        drop_conn, drop_resp = _open_sse(app.endpoint, owner["token"], timeout=5.0)
        drop_conn.close()
        drop_conn = None

        # Tighten max_run_seconds strictly above observed elapsed age with margin (TE-P3-F1),
        # re-read open-deadline pre-kill assertions (T00903 E4), capture exact total counts, then SIGKILL.
        observed_elapsed = max(0.0, (_utc_now() - scan_started_dt).total_seconds())
        tightened_max_run_seconds = max(8, math.ceil(observed_elapsed) + 6)
        _commit_cfg(app, owner, {"kind": "library"}, {
            "maintenance": {"max_run_seconds": tightened_max_run_seconds},
        })

        # Immediate pre-kill confirmation that deadline is still open (test_maintenance_workflow.py:1296-1307;
        # ScanReport.BudgetExhausted uses bool omitempty at domain/scan.go:268).
        pre_child_check = app.data("GET", f"/api/v1/jobs/{uncertain_child_id}", client=owner)
        pre_parent_check = app.data("GET", f"/api/v1/jobs/{sched_scan_2}", client=owner)
        assert pre_child_check["state"] == "running"
        assert pre_child_check.get("cancel_requested") is False
        assert pre_parent_check["state"] == "running"
        assert (pre_parent_check.get("result") or {}).get("budget_exhausted", False) is False

        pre_kill_events = runner.peer_events()
        pre_kill_totals = _peer_counts(pre_kill_events)
        assert any(
            e.get("phase") == "sent" and e.get("job_id") == uncertain_child_id and e.get("attempt_id") == attempt_id
            for e in pre_kill_events
        ), "missing durable pre-ack 'sent' event for held uncertain_child_id"
        pre_kill_event_len = len(pre_kill_events)

        runner.stop(kill=True)

        # Offline-daemon refusal while daemon is dead.
        cli_offline = subprocess.run(
            [app.binary, "status", *owner["flags"]],
            text=True, capture_output=True, timeout=15,
        )
        assert cli_offline.returncode != 0, "CLI status must refuse while daemon is killed"
        parsed_offline = urllib.parse.urlsplit(app.endpoint)
        offline_conn = http.client.HTTPConnection(parsed_offline.hostname, parsed_offline.port, timeout=3)
        try:
            with pytest.raises((http.client.HTTPException, OSError)):
                offline_conn.request("GET", "/api/v1/status")
                offline_conn.getresponse()
        finally:
            offline_conn.close()

        # Wait across BOTH tightened_max_run_seconds and persisted next_due_before while daemon is dead.
        deadline_target_dt = datetime.fromtimestamp(
            max(
                scan_started_dt.timestamp() + tightened_max_run_seconds + 2.0,
                next_due_dt.timestamp() + 3.0,
            ),
            tz=timezone.utc,
        )
        sleep_needed = (deadline_target_dt - _utc_now()).total_seconds()
        if sleep_needed > 0:
            time.sleep(sleep_needed)

        # Pre-restart control scoping: hold_unknown stays pinned to sched_scan_2/uncertain_child_id,
        # while default_phase=release allows legitimately admitted sched_scan_3 to settle cleanly.
        runner.set_control(
            default_phase="release",
            output="topic_and_gap",
            jobs={
                sched_scan_2: {"phase": "hold_unknown"},
                uncertain_child_id: {"phase": "hold_unknown"},
            },
            reconcile_state="outcome_unknown",
        )
        runner.start(mode="restart")
        app, owner = runner.product, runner.owner

        # Verify unknown child & parent settlement on restart (TO1-TP2-01, TO1-TP3-01).
        post_child = _wait_job(app, owner, uncertain_child_id, {"paused"}, timeout=25)
        post_parent = _wait_job(app, owner, sched_scan_2, {"paused"}, timeout=25)
        assert post_child["error"] == "outcome_unknown"
        assert post_child["provider_attempts"]["unknown"] == 1
        assert post_child["provider_attempts"]["latest_state"] == "outcome_unknown"
        assert post_child["attempt_generation"] > pre_attempt_gen
        assert post_child.get("etag") != pre_child_etag
        assert post_parent["error"] == "outcome_unknown"
        assert post_parent["result"]["budget_exhausted"] is True

        # Wait for startup missed-run successor sched_scan_3 to be admitted on the library schedule.
        sched_scan_3 = None
        deadline = time.monotonic() + 35
        while time.monotonic() < deadline:
            lib_row_after, sched_after = _schedule_entry(app, owner, "library")
            cand = lib_row_after.get("last_job_id")
            if cand and cand not in ({sched_scan_1, sched_scan_2} | intermediate_scans):
                sched_scan_3 = cand
                break
            time.sleep(0.1)
        assert sched_scan_3 is not None, "restart did not admit missed-boundary sched_scan_3"

        # Immediately disarm library schedule to manual & raise max_run_seconds so no further scan admits.
        _commit_cfg(app, owner, {"kind": "library"}, {
            "maintenance": {
                "schedule": {"mode": "manual", "interval_seconds": None, "cron": None, "timezone": "UTC"},
                "max_run_seconds": 1800,
            },
        })
        done_s3 = _wait_job(app, owner, sched_scan_3, {"completed", "failed", "paused"}, timeout=45)
        save("ph3-sched-scan-3", done_s3)

        # Single-boundary service_stopped missed-run correlation (TO1-TP2-02, sqlite/scan.go:4534).
        st_after_restart = app.data("GET", "/api/v1/status", client=owner)
        sched_after = st_after_restart["scheduler"]
        save("ph3-status-after-restart", st_after_restart)
        startup_windows = [
            w for w in sched_after.get("unchecked_windows", [])
            if w["schedule_key"] == "library"
            and w["reason"] == "service_stopped"
            and w["first_missed_due_at"] == next_due_before
        ]
        assert len(startup_windows) == 1, f"expected 1 service_stopped unchecked_window: {sched_after}"
        s3_trig = done_s3["result"]["schedule_trigger"]
        rep_s3 = app.data("GET", f"/api/v1/jobs/{sched_scan_3}/maintenance-report", client=owner)
        assert s3_trig["schedule_key"] == "library"
        assert s3_trig["outcome"] == "triggered"
        assert s3_trig["unchecked_window"]["reason"] == "service_stopped"
        assert rep_s3["run_snapshot"]["schedule_trigger"]["unchecked_window"]["reason"] == "service_stopped"
        triggered_dt = _parse_utc(s3_trig["triggered_at"])
        expected_missed = int((triggered_dt - next_due_dt).total_seconds() // 60) + 1
        observed_missed = s3_trig["missed_due_count"]
        assert observed_missed >= 1 and observed_missed == expected_missed
        assert s3_trig["coalesced_missed_count"] == observed_missed - 1
        assert startup_windows[0]["missed_due_count"] == observed_missed
        assert startup_windows[0]["coalesced_missed_count"] == observed_missed - 1
        if s3_trig["coalesced_missed_count"] > 0:
            assert any(
                e["occurrence_id"] == s3_trig["occurrence_id"]
                for e in sched_after.get("recent_coalesced", [])
            )

        # All-lineage post-restart Execute/sent attribution (EEP-T06-01, TO1-TP3-01):
        # 100% of added execute_entry/sent events must belong strictly to sched_scan_3's lineage;
        # zero new execute_entry/sent/entered and zero auto-reconcile for sched_scan_2/uncertain_child_id.
        s3_lineage = _scan_child_ids(app, owner, sched_scan_3)
        post_restart_events = runner.peer_events()[pre_kill_event_len:]
        for ev in post_restart_events:
            phase = ev.get("phase")
            jid = ev.get("job_id")
            if jid in {sched_scan_2, uncertain_child_id}:
                assert phase not in {"execute_entry", "sent", "entered", "reconcile"}, (
                    f"forbidden post-restart event on old unknown job: {ev}"
                )
            if phase in {"execute_entry", "sent"}:
                assert jid in s3_lineage, f"unattributed post-restart {phase} outside sched_scan_3 lineage: {ev}"

        # Graceful stop before Phase 4 offline restore; corroborate drain.json sent_calls and freeze totals.
        drain_before_restore = runner.stop(kill=False)
        assert drain_before_restore["active"] == 0 and drain_before_restore["native_model_calls"] == 0
        post_restart_sent = sum(1 for e in post_restart_events if e.get("phase") == "sent")
        assert drain_before_restore["sent_calls"] == post_restart_sent
        totals_before_restore = _peer_counts(runner.peer_events())
        total_exec_before_restore = totals_before_restore["execute_entry"]
        total_sent_before_restore = totals_before_restore["sent"]

        # =====================================================================
        # PHASE 4: Protected offline restore of older B_old, OS dir_fd/cwd
        #          isolation, X06 non-secret orphans, fresh epochs + resync,
        #          held exposure/retention/automation, stale lease refusal +
        #          reopen, offline restore review --choices --confirm, and safe
        #          local draft publish with ID-independent zero Execute/sent.
        # =====================================================================
        r_plan = _local_cli(app, owner, ["restore", "plan", "--input", str(b_old_dir)], cwd=tmp_path)["data"]
        r_apply = _local_cli(app, owner, ["restore", "apply", r_plan["plan_id"], "--confirm"], cwd=tmp_path)["data"]
        assert r_apply["library_id"] == before_caps["library_id"]

        # Real OS dir_fd and old_process CWD isolation (test_authoring.py:114-120).
        with os.fdopen(os.open("old-handle.txt", os.O_CREAT | os.O_WRONLY, 0o600, dir_fd=held_fd), "w") as handle_out:
            handle_out.write("still in retained rollback")
        assert not author_root.exists()
        stdout_old, _ = old_process.communicate("\n", timeout=10)
        assert old_process.returncode == 0 and stdout_old.strip() == "done"
        assert os.stat("old-cwd.txt", dir_fd=held_fd).st_size > 0

        # X06 local non-secret orphan accounting (copy_restore.go:313-361, provider_restore.go:20).
        outstanding_path = app.data_dir / "runtime" / f"restore-outstanding-{r_plan['plan_id']}.jsonl"
        assert outstanding_path.is_file(), f"missing X06 outstanding inventory {outstanding_path}"
        outstanding_rows = [json.loads(line) for line in outstanding_path.read_text(encoding="utf-8").splitlines() if line.strip()]
        matched_out = [
            row for row in outstanding_rows
            if row.get("attempt_id") == attempt_id
            and row.get("job_id") == uncertain_child_id
            and row.get("request_sha256") == pre_request_sha256
            and row.get("state") == "outcome_unknown"
        ]
        assert matched_out, f"uncertain_child_id missing from {outstanding_path}: {outstanding_rows}"
        orphan_rows = _ro_sqlite_query(
            app.data_dir / "storage" / "library.sqlite",
            "SELECT state, request_sha256, CAST(value AS TEXT) FROM provider_orphans WHERE attempt_id=?",
            (attempt_id,),
        )
        assert orphan_rows, f"missing provider_orphans row for {attempt_id}"
        orphan_row = orphan_rows[0]
        assert orphan_row[0] == "outcome_unknown" and orphan_row[1] == pre_request_sha256
        orphan_json = json.loads(orphan_row[2])
        assert orphan_json["job_id"] == uncertain_child_id

        # Independent restart onto restored B_old.
        runner.start(mode="restart")
        app = runner.product

        # Pre-restore owner AND pre-backup revoked peer_owner MUST BOTH return 401.
        assert app.request("GET", "/api/v1/capabilities", client=owner)[0] == 401
        assert app.request("GET", "/api/v1/capabilities", client=peer_owner)[0] == 401

        fresh = _pair_owner(app, tmp_path, "Stage C Restored Owner", "post-restore")
        after_caps = app.data("GET", "/api/v1/capabilities", client=fresh)
        save("ph4-caps-after-restore", after_caps)
        assert after_caps["runtime_generation"] != before_caps["runtime_generation"]
        assert after_caps["stream_epoch"] != before_caps["stream_epoch"]

        # Stale pre-restore cursor resync (auth/handler.go:1019-1022).
        stale_poll = app.data(
            "GET", "/api/v1/events?transport=poll", client=fresh,
            headers={"Last-Event-ID": old_cursor},
        )
        assert stale_poll["items"] == []
        resync = stale_poll["resync"]
        assert resync["type"] == "resync.required"
        assert resync["stream_epoch"] == after_caps["stream_epoch"]
        assert resync["resume_cursor"] == f"{resync['stream_epoch']}:{resync['head']}"

        # Negative post-B_old jobs AND post-B_old operation receipt -> 404.
        for post_jid in (sched_scan_1, sched_scan_2, uncertain_child_id, sched_scan_3, sweep_job_id):
            assert app.request("GET", f"/api/v1/jobs/{post_jid}", client=fresh)[0] == 404
        assert app.request("GET", f"/api/v1/operations/{post_b_old_op_id}", client=fresh)[0] == 404

        # Held private exposure & doctor (test_copies.py:121-138).
        cfg_restored = app.data("GET", "/api/v1/configuration", client=fresh)
        net_cfg = cfg_restored["configuration"]["network"]
        assert net_cfg["remote_enabled"] is False
        assert net_cfg["external_base_url"] is None
        assert net_cfg["allowed_origins"] == [app.endpoint]
        assert net_cfg["renderer_mappings"] == [mapping]
        post_doctor = app.cli(["doctor"], client=fresh)["data"]["endpoint_checks"]
        save("ph4-doctor-held", post_doctor)
        assert post_doctor["remote_enabled"] is False
        assert post_doctor["external_base_url"] is None
        assert post_doctor["renderer_mappings"] == [{
            **doctor_mapping, "configured": True, "supported": False, "reason": "renderer_remote_ingress",
        }]
        assert app.request("GET", "/api/v1/session", client=fresh, headers={"Host": ext_host, "Origin": ext_origin})[0] == 403
        assert app.request(
            "POST", f"/api/v1/versions/{ver_a}/render-sessions", client=fresh,
            headers={"Host": ext_host, "Origin": ext_origin, "Idempotency-Key": operation()},
            body={},
        )[0] == 403
        assert render_origin not in app.request("GET", "/", raw=True)[2]["Content-Security-Policy"]

        # Non-vacuous held retention & automation (doc_trash is back in Trash PAST its 75s cutoff!).
        st_held = app.data("GET", "/api/v1/status", client=fresh)
        c.validate("status_retention", st_held["retention"])
        save("ph4-status-held", st_held)
        assert st_held["scheduler"]["paused"] is True
        assert st_held["scheduler"]["reason"] == "recovery_hold_pending_review"
        assert st_held["retention"]["auto_purge_enabled"] is False
        assert st_held["retention"]["paused"] is True
        assert st_held["retention"]["pause_reason"] == "recovery_hold_pending_review"
        elig_held = app.data("GET", "/api/v1/retention/eligibility", client=fresh)
        trash_elig = next(row for row in elig_held["categories"] if row["category"] == "trash")
        assert trash_elig["authorized"] is False and trash_elig.get("blocked_reason")
        prior_tree_cls = next(
            row for row in elig_held["protected_trees"]["classes"]
            if row["class"] == "restore_prior_trees"
        )
        assert prior_tree_cls["count"] >= 1
        assert any(row["document_id"] == doc_trash for row in app.data("GET", "/api/v1/trash", client=fresh)["items"])
        time.sleep(2.3)
        assert any(row["document_id"] == doc_trash for row in app.data("GET", "/api/v1/trash", client=fresh)["items"])
        held_counts = _peer_counts(runner.peer_events())
        assert held_counts["execute_entry"] == total_exec_before_restore
        assert held_counts["sent"] == total_sent_before_restore

        # Stale authoring lease refusal & explicit fresh-lease reopen (test_authoring.py:123-135).
        stale_show = _author(app, fresh, "show", local_cwd, "--work", opened["work_id"])["data"]
        assert "absolute_path" not in stale_show
        old_sel = _save_json(tmp_path, "old-author-selection.json", {**saved_work, "absolute_path": str(author_root)})
        _author(app, fresh, "submit", local_cwd, "--input", str(old_sel), code=2)
        reopened = _author(app, fresh, "reopen", local_cwd, "--work", opened["work_id"])["data"]
        assert reopened["precondition"]["profile_generation"] != opened["precondition"]["profile_generation"]
        assert Path(reopened["absolute_path"]) == author_root
        assert (author_root / "overview.html").read_text(encoding="utf-8") == "<h1>saved candidate</h1>"
        assert not (author_root / "unsaved.txt").exists()
        assert not (author_root / "old-handle.txt").exists()
        assert not (author_root / "old-cwd.txt").exists()
        assert os.stat("unsaved.txt", dir_fd=held_fd).st_size > 0
        reopen_counts = _peer_counts(runner.peer_events())
        assert reopen_counts["execute_entry"] == total_exec_before_restore
        assert reopen_counts["sent"] == total_sent_before_restore

        # Offline restore review --choices <file> --confirm (T00904 E4, test_copies.py:139-151).
        choices_file = _save_json(tmp_path, "restore-review-choices.json", {
            "configuration": cfg_restored["configuration"],
            "expected_config_revision": cfg_restored["config_revision"],
            "resume_cleanup_job_ids": [],
        })
        drain_post_restore_held = runner.stop(kill=False)
        assert drain_post_restore_held["active"] == 0
        assert drain_post_restore_held["execute_calls"] == 0 and drain_post_restore_held["sent_calls"] == 0

        preview = _local_cli(app, fresh, ["restore", "review"], cwd=tmp_path)["data"]
        save("ph4-restore-review-preview", preview)
        assert preview["state"] == "pending_review"
        assert preview["original_configuration"]["network"]["remote_enabled"] is True
        assert preview["original_configuration"]["network"]["external_base_url"] == ext_origin
        assert preview["original_configuration"]["network"]["renderer_mappings"] == [mapping]

        reviewed = _local_cli(
            app, fresh, ["restore", "review", "--choices", str(choices_file), "--confirm"], cwd=tmp_path,
        )["data"]
        save("ph4-restore-review-confirmed", reviewed)
        assert reviewed["state"] == "reviewed"
        assert reviewed["external_outcomes"] == "reconciliation_still_required"
        assert reviewed["resumed_cleanup_job_ids"] == []

        # Restart same profile after review; verify holds cleared cleanly with restrictive choices kept.
        runner.start(mode="restart")
        app = runner.product
        st_reviewed = app.data("GET", "/api/v1/status", client=fresh)
        save("ph4-status-reviewed", st_reviewed)
        assert st_reviewed["scheduler"]["paused"] is False
        assert st_reviewed["scheduler"]["reason"] is None
        assert st_reviewed["retention"]["auto_purge_enabled"] is False
        time.sleep(2.3)
        assert any(row["document_id"] == doc_trash for row in app.data("GET", "/api/v1/trash", client=fresh)["items"])
        assert app.request("GET", "/api/v1/capabilities", client=peer_owner)[0] == 401
        rev_doctor = app.cli(["doctor"], client=fresh)["data"]["endpoint_checks"]
        assert rev_doctor["remote_enabled"] is False
        assert app.request("GET", "/api/v1/session", client=fresh, headers={"Host": ext_host, "Origin": ext_origin})[0] == 403

        # Safe post-review action: explicit local draft publication (zero provider Execute/sent across ALL IDs).
        draft_after = app.data("GET", f"/api/v1/drafts/{saved_draft['draft_id']}", client=fresh)
        assert draft_after["state"] == "ready" and draft_after["payload_sha256"] == saved_draft["payload_sha256"]
        published = app.cli(
            ["drafts", "publish", draft_after["draft_id"], "--if-match", draft_after["etag"],
             "--operation-id", operation()],
            client=fresh,
        )["data"]["result"]
        assert published["published_version_id"]

        final_counts = _peer_counts(runner.peer_events())
        assert final_counts["execute_entry"] == total_exec_before_restore
        assert final_counts["sent"] == total_sent_before_restore

        final_drain = runner.stop(kill=False)
        assert final_drain["active"] == 0 and final_drain["native_model_calls"] == 0
        assert final_drain["execute_calls"] == 0 and final_drain["sent_calls"] == 0
    finally:
        if sse_conn is not None:
            sse_conn.close()
        if drop_conn is not None:
            drop_conn.close()
        if old_process is not None and old_process.poll() is None:
            old_process.kill()
            old_process.communicate(timeout=10)
        if held_fd is not None:
            os.close(held_fd)
        runner.close()
