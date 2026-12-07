"""Maintenance workflow public E2E roundtrips (no multi-minute wall-clock sleeps).

Deterministic FakeClock scheduler coalescing, run-budget expiry, and timed
retention sweeps are owned by Go unit/integration tests
(`internal/application/scan/scheduler_test.go`,
`internal/application/retention/retention_test.go`,
`internal/adapters/sqlite/{scan_test,retention_test}.go`,
`internal/adapters/foundation/copy_retention_test.go`,
`tests/integration/foundation/retention_test.go`).
"""
import json
from pathlib import Path
import shlex
import subprocess
import time
from urllib.parse import urlencode

import pytest
import yaml

from .harness import Product, Proxy, Task09ControlledRunner, operation

pytestmark = pytest.mark.e2e


@pytest.fixture
def maintenance_product(binaries, tmp_path):
    """Use the existing public binary-selection seam without weakening its pin."""
    marker = tmp_path / "provider-must-not-execute"
    peer = tmp_path / "unsupported-offline-peer"
    peer.write_text(
        "#!/bin/sh\nprintf invoked > " + shlex.quote(str(marker)) + "\nexit 9\n",
        encoding="utf-8",
    )
    peer.chmod(0o700)
    app = Product(binaries / "haeryong", tmp_path)
    app.offline_peer = peer
    app.execution_marker = marker
    try:
        app.initialize()
        app.start(provider_binary=peer)
        yield app
    finally:
        app.close()
        assert not marker.exists(), "the pinned-binary refusal must precede execution"


def _call(app, owner, method, route, *, expected=200, **kwargs):
    status, body, _ = app.request(method, route, client=owner, **kwargs)
    assert status == expected, f"{method} {route.split('?')[0]} returned {status}, expected {expected}: {body}"
    return body.get("data") if isinstance(body, dict) and "data" in body else body


def _pages(app, owner, route):
    rows, pages, cursor, seen = [], [], None, set()
    while True:
        target = route + (("&" if "?" in route else "?") + urlencode({"cursor": cursor}) if cursor else "")
        page = _call(app, owner, "GET", target)
        assert isinstance(page["etag"], str) and page["etag"].startswith('"sha256-')
        pages.append(page)
        rows.extend(page["items"])
        cursor = page["next_cursor"]
        if cursor is None:
            break
        assert cursor and cursor not in seen, "public pagination repeated a cursor"
        seen.add(cursor)
    ordinals = [row["ordinal"] for row in rows]
    assert ordinals == sorted(set(ordinals)), "captured ordinals must not duplicate or regress"
    return rows, pages


def _current_counts(report):
    return {key: value for key, value in report["current"].items() if key != "as_of"}


def _transition(app, owner, document, action):
    revision = app.data("GET", f"/api/v1/documents/{document}", client=owner)["revision"]
    plan = app.data("POST", f"/api/v1/documents/{document}/lifecycle-plans", client=owner,
                    body={"operation": action, "expected_revision": revision})
    return app.data("POST", f"/api/v1/lifecycle-plans/{plan['plan_id']}/commit", client=owner,
                    headers={"Idempotency-Key": operation()},
                    body={"plan_id": plan["plan_id"], "expected_revision": plan["expected_revision"],
                          "confirmed": True})


def test_maintenance_public_schedule_policy_retention_config_cli_and_fixed_roster_restart(
        maintenance_product, tmp_path):
    """Consolidated T00806/T00901/T00902 public schedule/policy/retention config, CLI, and fixed-roster restart."""
    app = maintenance_product
    owner = app.owner("maintenance config owner")
    app.enable_ai(owner)
    caps = app.data("GET", "/api/v1/capabilities", client=owner)
    assert caps["features"]["scheduler"] is True
    project = caps["unfiled_project_id"]

    status_view = _call(app, owner, "GET", "/api/v1/status")
    assert status_view["scheduler"]["available"] is True
    assert status_view["scheduler"]["paused"] is False
    assert status_view["scheduler"]["reason"] is None

    initial = _call(app, owner, "GET", "/api/v1/configuration")
    rev0 = initial["config_revision"]

    # Reject invalid schedule/policy/retention patches without mutating configuration.
    for patch in (
        {"maintenance": {"schedule": {"mode": "interval", "interval_seconds": 59}}},
        {"maintenance": {"content_generation": "auto"}},
        {"retention": {"trash": "0"}},
    ):
        _call(app, owner, "POST", "/api/v1/configuration/plans", expected=400,
              body={"scope": {"kind": "library"}, "expected_config_revision": rev0, "changes": patch},
              headers={"Idempotency-Key": operation()})
    assert _call(app, owner, "GET", "/api/v1/configuration") == initial

    # Commit library interval schedule (3600s -> no wall-clock sleep) + offline structural policy + retention.
    lib_changes = {
        "maintenance": {
            "schedule": {"mode": "interval", "interval_seconds": 3600, "timezone": "Asia/Seoul"},
            "scope": "selected_projects",
            "project_ids": [project],
            "depth": "full_scope",
            "missed_runs": "coalesce_one",
            "auto_apply": {
                "backlink_index_repair": "auto",
                "related_explanation": "disabled",
                "topic_assignment": "disabled",
                "freshness_assessment": "disabled",
            },
            "content_generation": "disabled",
        },
        "retention": {"backups": "14d", "trash": "7d", "auto_purge_enabled": False},
    }
    lib_plan = _call(
        app, owner, "POST", "/api/v1/configuration/plans",
        body={"scope": {"kind": "library"}, "expected_config_revision": rev0, "changes": lib_changes},
        headers={"Idempotency-Key": operation()},
    )
    assert lib_plan["impact"]["maintenance_schedule"] == {
        "effective_timing": "future_only_recompute",
        "scheduler_available": True,
        "reason": None,
    }
    assert lib_plan["impact"]["retention"]["duration_reduced"] is True
    lib_commit = _call(
        app, owner, "POST", f"/api/v1/configuration/plans/{lib_plan['plan_id']}/commit",
        body={"expected_config_revision": rev0, "confirmed": True},
        headers={"Idempotency-Key": lib_plan["plan_id"]},
    )
    rev1 = lib_commit["config_revision"]
    assert rev1 == rev0 + 1

    # Unrelated config plan preserves existing schedule basis; status reports next_due_at.
    noop_plan = _call(
        app, owner, "POST", "/api/v1/configuration/plans",
        body={"scope": {"kind": "library"}, "expected_config_revision": rev1,
              "changes": {"maintenance": {"max_run_seconds": 1200}}},
        headers={"Idempotency-Key": operation()},
    )
    assert noop_plan["impact"]["maintenance_schedule"] == {
        "effective_timing": "preserves_existing_basis",
        "scheduler_available": True,
        "reason": None,
    }
    sched_status = _call(app, owner, "GET", "/api/v1/status")["scheduler"]
    assert sched_status["available"] is True and sched_status["next_due_at"] is not None

    # CLI YAML project override + schedule: null inheritance reset + JSON import/apply + export roundtrip.
    proj_override_yaml = tmp_path / "proj-override.yaml"
    proj_override_yaml.write_text(
        "maintenance:\n  schedule:\n    mode: calendar\n    cron: '0 3 * * *'\n    timezone: UTC\n",
        encoding="utf-8",
    )
    ov_plan = app.cli(
        ["config", "plan", "--project", project, "--file", str(proj_override_yaml), "--expected-config-revision", str(rev1)],
        client=owner,
    )["data"]["result"]
    rev2 = app.cli(
        ["config", "apply", ov_plan["plan_id"], "--expected-config-revision", str(rev1), "--confirmed"],
        client=owner,
    )["data"]["result"]["config_revision"]
    assert app.data("GET", "/api/v1/configuration", client=owner)["configuration"]["projects"][project]["maintenance"]["schedule"]["cron"] == "0 3 * * *"

    reset_json = tmp_path / "proj-reset.json"
    reset_json.write_text(json.dumps({
        "retention": {"completed_job_detail": "60d"},
        "projects": {project: {"maintenance": {"schedule": None}}},
    }), encoding="utf-8")
    reset_plan = app.cli(
        ["config", "import", "--file", str(reset_json), "--expected-config-revision", str(rev2)],
        client=owner,
    )["data"]["result"]
    assert reset_plan["normalized_changes"]["projects"][project]["maintenance"]["schedule"] is None
    rev3 = app.cli(
        ["config", "apply", reset_plan["plan_id"], "--expected-config-revision", str(rev2), "--confirmed"],
        client=owner,
    )["data"]["result"]["config_revision"]
    assert rev3 == rev2 + 1
    cfg_before_restart = _call(app, owner, "GET", "/api/v1/configuration")
    assert "schedule" not in cfg_before_restart["configuration"]["projects"].get(project, {}).get("maintenance", {})

    exported_yaml = tmp_path / "exported.yaml"
    app.cli(["config", "export", "--output", str(exported_yaml)], client=owner)
    assert yaml.safe_load(exported_yaml.read_text(encoding="utf-8")) == cfg_before_restart["configuration"]

    # Fixed-roster scan (HTML + plain text) with lost-ACK CLI recovery, report/members/items, restart, Review, and Trash masking.
    html = tmp_path / "html-result"
    plain = tmp_path / "plain-result"
    html.mkdir()
    plain.mkdir()
    (html / "page.html").write_bytes(b"<!doctype html><html><body><p>Owned offline page.</p></body></html>")
    (plain / "notes.txt").write_bytes(b"Owned complete non-HTML result.\n")
    imported = [
        app.import_tree(owner, html, extra=("--project", project, "--new-document"))[2],
        app.import_tree(owner, html, extra=("--project", project, "--new-document"))[2],
        app.import_tree(owner, plain, extra=("--project", project, "--new-document"))[2],
    ]

    command = ["scan", "--project", project, "--depth", "full-scope", "--source-mode", "pinned"]
    with Proxy(app, drop=lambda method, path, status:
               method == "POST" and path == "/api/v1/scans" and status == 202) as proxy:
        caller = proxy.client(owner)
        lost = app.cli(command, client=caller, code=5)["data"]
        recovered = app.cli(command, client=caller)["data"]
        assert recovered["operation_id"] == lost["operation_id"]
        assert sum(m == "POST" and p == "/api/v1/scans" for m, p, *_ in proxy.requests) == 1
    job_id = recovered["result"]["job_id"]
    deadline = time.monotonic() + 60
    while True:
        progress = app.data("GET", f"/api/v1/jobs/{job_id}", client=owner)
        if progress["state"] not in {"queued", "running"}:
            assert progress["state"] == "completed", progress
            break
        assert time.monotonic() < deadline
        time.sleep(0.05)

    base = f"/api/v1/jobs/{job_id}"
    report = _call(app, owner, "GET", base + "/maintenance-report")
    snapshot = report["run_snapshot"]
    assert report["job_id"] == job_id and report["snapshot_basis"]["kind"] == "terminal"
    assert snapshot["captured"]["versions"] == 3 and snapshot["captured"]["pages"] == 2
    assert snapshot["enumeration_complete"] is True
    members, _ = _pages(app, owner, report["members_url"])
    items, _ = _pages(app, owner, report["items_url"])
    assert len(members) == 3 and len(items) == snapshot["captured"]["total_units"]
    assert {row["version_id"] for row in members} == {row["version_id"] for row in imported}

    for resource in ("maintenance-report", "members", "items"):
        assert app.request("GET", f"/api/v1/jobs/{job_id}/{resource}")[0] == 401
        st, raw, headers = app.request("HEAD", base + "/" + resource, client=owner, raw=True)
        assert st == 200 and raw == b"" and any(k.lower() == "etag" for k in headers)
    assert app.cli(["scan", "report", job_id], client=owner)["data"]["run_snapshot"] == snapshot
    assert app.cli(["scan", "members", job_id], client=owner)["data"]["items"] == members
    assert app.cli(["scan", "items", job_id], client=owner)["data"]["items"] == items

    # Restart preserves configuration, schedule: null inheritance, fixed-roster report, and operation replay.
    app.stop()
    app.start(provider_binary=app.offline_peer)
    after_cfg = _call(app, owner, "GET", "/api/v1/configuration")
    assert after_cfg["config_revision"] == rev3
    assert after_cfg["configuration"]["retention"]["completed_job_detail"] == "60d"
    assert "schedule" not in after_cfg["configuration"]["projects"].get(project, {}).get("maintenance", {})
    assert app.cli(["config", "show"], client=owner)["data"] == after_cfg

    after_report = _call(app, owner, "GET", base + "/maintenance-report")
    assert after_report["run_snapshot"] == snapshot
    assert _current_counts(after_report) == _current_counts(report)
    assert _pages(app, owner, base + "/members")[0] == members
    assert app.cli([*command, "--operation-id", recovered["operation_id"]], client=owner)["data"]["result"]["job_id"] == job_id

    # Personal Review leaves affected_reviewed_versions unaffected; Trash masks hidden member identity.
    _call(app, owner, "PUT", f"/api/v1/versions/{imported[0]['version_id']}/review",
          body={"action": "complete", "state": "reviewed"},
          headers={"Idempotency-Key": operation(), "If-None-Match": "*"})
    assert _call(app, owner, "GET", base + "/maintenance-report")["current"]["affected_reviewed_versions"] == 0
    hidden = imported[-1]
    _transition(app, owner, hidden["document_id"], "trash")
    masked_members, _ = _pages(app, owner, base + "/members")
    unavailable = [row for row in masked_members if row["availability"] == "unavailable"]
    assert len(unavailable) == 1
    assert hidden["version_id"] not in json.dumps(masked_members)
    assert not app.execution_marker.exists()


def test_maintenance_controlled_budget_restriction_and_retention_cli_guard_roundtrip(
        binaries, tmp_path):
    """Consolidated T00903/T00904/T00905 controlled-runner budget, restriction, and retention CLI guard roundtrip."""
    from tests.contracts import contract as c

    runner = Task09ControlledRunner(binaries / "haeryong", tmp_path / "t0903-04-05-controlled")
    try:
        runner.set_control(default_phase="hold", output="topic_and_gap", kinds={"question": {"phase": "release"}})
        info = runner.start(mode="fresh")
        app, owner = runner.product, runner.owner
        project_a, doc_a, ver_a = info["project_id"], info["document_id"], info["version_id"]
        project_b, doc_b, ver_b = info["second_project_id"], info["second_document_id"], info["second_version_id"]

        def commit_cfg(scope, changes):
            rev = app.data("GET", "/api/v1/configuration", client=owner)["config_revision"]
            plan = _call(
                app, owner, "POST", "/api/v1/configuration/plans",
                body={"scope": scope, "expected_config_revision": rev, "changes": changes},
                headers={"Idempotency-Key": operation()},
            )
            return _call(
                app, owner, "POST", f"/api/v1/configuration/plans/{plan['plan_id']}/commit",
                body={"expected_config_revision": rev, "confirmed": True},
                headers={"Idempotency-Key": plan["plan_id"]},
            )

        def wait_job(job_id, states, timeout=45):
            deadline = time.monotonic() + timeout
            while time.monotonic() < deadline:
                j = app.data("GET", f"/api/v1/jobs/{job_id}", client=owner)
                if j["state"] in states:
                    return j
                time.sleep(0.05)
            raise AssertionError(f"job {job_id} did not reach {states}")

        proj_c = _call(
            app, owner, "POST", "/api/v1/projects", expected=201,
            body={"name": "Maintenance Fence Project C"}, headers={"Idempotency-Key": operation()},
        )["project_id"]

        commit_cfg({"kind": "library"}, {
            "maintenance": {
                "scope": "selected_projects",
                "project_ids": [project_a, project_b],
                "depth": "deep_semantic",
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
            }
        })

        # 1. Start multi-project scan under hold -> exercises max_concurrent_ai_jobs=1 backpressure + independent owner Ask (T00903).
        scan_1 = _call(
            app, owner, "POST", "/api/v1/scans", expected=202,
            body={"depth": "deep_semantic"}, headers={"Idempotency-Key": operation()},
        )["job_id"]
        deadline = time.monotonic() + 25
        while time.monotonic() < deadline:
            if any(e["phase"] == "entered" for e in runner.peer_events()):
                break
            time.sleep(0.05)
        assert sum(1 for e in runner.peer_events() if e["phase"] == "entered") == 1

        # Second manual scan queues behind the single automatic AI slot while independent owner Ask completes immediately.
        scan_2 = _call(
            app, owner, "POST", "/api/v1/scans", expected=202,
            body={"project_id": project_b, "document_id": doc_b, "version_id": ver_b, "depth": "deep_semantic"},
            headers={"Idempotency-Key": operation()},
        )["job_id"]
        # M8: Wait for scan_2 to enumerate its queued child job(s), then prove those child IDs
        # do not enter the provider while scan_1 holds max_concurrent_ai_jobs=1 (even across Ask).
        scan_2_children = set()
        child_deadline = time.monotonic() + 20
        while time.monotonic() < child_deadline:
            jobs_now = app.data("GET", "/api/v1/jobs?limit=100", client=owner)["items"]
            scan_2_children = {j["job_id"] for j in jobs_now if j.get("parent_job_id") == scan_2}
            if scan_2_children:
                break
            time.sleep(0.05)
        assert scan_2_children, f"scan_2 ({scan_2}) did not enumerate queued child jobs while scan_1 held slot"
        assert sum(1 for e in runner.peer_events() if e["phase"] == "entered") == 1, (
            "scan_2 child must stay queued behind max_concurrent_ai_jobs=1 while scan_1 is held"
        )
        ask_resp = _call(
            app, owner, "POST", f"/api/v1/versions/{ver_a}/questions", expected=202,
            body={
                "question": "Independent owner question while automatic scan slot is held.",
                "page_path": "index.html",
                "region_id": None,
                "source_selection": {"selections": []},
            },
            headers={"Idempotency-Key": operation()},
        )
        ask_done = wait_job(ask_resp["job_id"], {"completed", "failed", "paused"}, timeout=30)
        assert ask_done["state"] == "completed", ask_done
        assert not any(e.get("job_id") in scan_2_children for e in runner.peer_events()), (
            f"scan_2 children {scan_2_children} must remain queued until scan_1 releases the automatic AI slot"
        )

        # 2. Mid-run narrowing on Project A + expansion fence adding Project C (T00904).
        commit_cfg({"kind": "library"}, {"maintenance": {"project_ids": [project_a, project_b, proj_c]}})
        commit_cfg({"kind": "project", "project_id": project_a}, {
            "maintenance": {"auto_apply": {"topic_assignment": "propose"}, "content_generation": "propose"},
        })
        runner.set_control(default_phase="release", output="topic_and_gap")
        done_1 = wait_job(scan_1, {"completed", "failed", "paused"}, timeout=45)
        assert done_1["state"] == "completed", done_1
        done_2 = wait_job(scan_2, {"completed", "failed", "paused"}, timeout=45)
        assert done_2["state"] == "completed", done_2
        assert any(e.get("job_id") in scan_2_children and e.get("phase") == "entered" for e in runner.peer_events()), (
            f"scan_2 children {scan_2_children} must execute after scan_1 releases slot"
        )

        c.validate("scan_report", done_1["result"])
        rep_1 = _call(app, owner, "GET", f"/api/v1/jobs/{scan_1}/maintenance-report")
        c.validate("maintenance_report", rep_1)
        assert set(done_1["result"]["requested_scope"]["project_ids"]) == {project_a, project_b}
        audit_1 = done_1["result"]["policy_audit"]
        assert audit_1["captured_config_revision"] < audit_1["last_evaluated_config_revision"]
        assert audit_1["project_modes"][project_a]["content_generation"] == "propose"
        assert audit_1["project_modes"][project_b]["content_generation"] == "draft"

        findings_page = _call(app, owner, "GET", f"/api/v1/jobs/{scan_1}/findings")
        c.validate("finding_page", findings_page)
        findings = findings_page["items"]
        f_a_gaps = [f for f in findings if f["project_id"] == project_a and f["kind"] == "new_version_proposal"]
        f_b_topics = [f for f in findings if f["project_id"] == project_b and f["kind"] == "topic_assignment"]
        assert f_a_gaps and all(f["status"] == "proposed" for f in f_a_gaps)
        assert f_b_topics and all(f["status"] == "applied" for f in f_b_topics)

        # Explicit owner draft admission on fenced pending proposal succeeds after re-expansion.
        commit_cfg({"kind": "project", "project_id": project_a}, {
            "maintenance": {"auto_apply": {"topic_assignment": "auto"}, "content_generation": "draft"},
        })
        owner_gen = _call(
            app, owner, "POST", "/api/v1/generations", expected=202,
            body={
                "project_id": project_a, "document_id": doc_a, "base_version_id": ver_a,
                "intent": "draft", "prompt": "Explicit owner draft creation on fenced pending proposal.",
                "source_selection": {"selections": []},
                "finding_id": f_a_gaps[0]["finding_id"],
                "expected_finding_revision": f_a_gaps[0]["revision"],
            },
            headers={"Idempotency-Key": operation()},
        )
        assert wait_job(owner_gen["job_id"], {"completed", "failed", "paused"}, timeout=45)["state"] == "completed"

        # 2b. H1: Scan auth_required pause -> retry resume AND quota_exhausted incomplete halt (T00903 E2/E3).
        runner.set_control(default_phase="fail_before_send_auth")
        prov_auth = _call(app, owner, "GET", "/api/v1/providers")
        assert prov_auth["state"] == "auth_required" and prov_auth["reason"] == "login_required"
        auth_scan_id = _call(
            app, owner, "POST", "/api/v1/scans", expected=202,
            body={"project_id": project_a, "document_id": doc_a, "version_id": ver_a, "depth": "deep_semantic"},
            headers={"Idempotency-Key": operation()},
        )["job_id"]
        paused_auth = wait_job(auth_scan_id, {"paused", "completed", "failed"}, timeout=30)
        assert paused_auth["state"] == "paused" and paused_auth["error"] == "auth_required"
        rep_auth = _call(app, owner, "GET", f"/api/v1/jobs/{auth_scan_id}/maintenance-report")
        assert rep_auth["current"]["provider_attempts"] == 0

        runner.set_control(default_phase="release")
        _call(
            app, owner, "POST", f"/api/v1/jobs/{auth_scan_id}/resume",
            body={"decision": "retry", "expected_attempt_generation": paused_auth["attempt_generation"]},
            headers={"Idempotency-Key": operation(), "If-Match": paused_auth["etag"]},
        )
        resumed_auth = wait_job(auth_scan_id, {"completed", "failed", "paused"}, timeout=45)
        assert resumed_auth["state"] == "completed", resumed_auth

        runner.set_control(default_phase="fail_after_send_quota")
        quota_scan_id = _call(
            app, owner, "POST", "/api/v1/scans", expected=202,
            body={"project_id": project_b, "document_id": doc_b, "version_id": ver_b, "depth": "deep_semantic"},
            headers={"Idempotency-Key": operation()},
        )["job_id"]
        quota_done = wait_job(quota_scan_id, {"completed", "failed", "paused"}, timeout=45)
        assert quota_done["state"] == "completed", quota_done
        assert quota_done["result"]["semantic"]["complete"] is False
        assert quota_done["result"]["semantic"]["reason"] == "quota_exhausted"
        runner.set_control(default_phase="release")

        # 3. Retention HTTP/CLI status, eligibility, audit, workflow 403, passive read, and reconcile-clock guards (T00905).
        st = _call(app, owner, "GET", "/api/v1/status")
        c.validate("status_retention", st["retention"])
        assert st["retention"]["available"] is True and st["retention"]["auto_purge_enabled"] is False
        for route in ("/api/v1/status", "/api/v1/retention/eligibility", "/api/v1/retention/audit"):
            assert app.request("HEAD", route, client=owner)[0] == 200
        for method, route in (
            ("GET", "/api/v1/retention/eligibility"),
            ("GET", "/api/v1/retention/audit"),
            ("POST", "/api/v1/retention/reconcile-clock"),
        ):
            assert app.request(method, route)[0] == 401

        wf_input = tmp_path / "wf-grant.json"
        wf_input.write_text(json.dumps({
            "workflow": "generation", "project_id": project_a, "provider_id": "codex", "source_selection": {},
        }), encoding="utf-8")
        wf_proc = subprocess.run(
            [
                app.binary, "auth", "grant", "create", "--input", str(wf_input),
                "--operation-id", operation(),
                "--profile", app.profile, "--data-dir", str(app.data_dir),
                "--client-dir", str(owner["caller"]), "--credential", str(owner["credential"]), "--json",
            ],
            text=True, capture_output=True, timeout=30,
        )
        assert wf_proc.returncode == 0, wf_proc.stderr or wf_proc.stdout
        wf_created = json.loads(wf_proc.stdout)["data"]
        wf_client = {"token": json.loads(Path(wf_created["credential_path"]).read_text(encoding="utf-8"))["token"]}
        assert app.request("GET", "/api/v1/retention/eligibility", client=wf_client)[0] == 403
        assert app.request("GET", "/api/v1/retention/audit", client=wf_client)[0] == 403
        assert app.request(
            "POST", "/api/v1/retention/reconcile-clock", client=wf_client,
            headers={"Idempotency-Key": operation()}, body={"expected_config_revision": 1, "confirmed": True},
        )[0] == 403

        assert app.request("GET", "/api/v1/retention/eligibility?extra=1", client=owner)[0] == 400
        assert app.request("GET", "/api/v1/retention/audit?limit=0", client=owner)[0] == 400

        elig = _call(app, owner, "GET", "/api/v1/retention/eligibility")
        assert [row["category"] for row in elig["categories"]] == [
            "trash", "backups", "completed_job_detail", "diagnostic_data",
        ]
        assert elig["protected_trees"]["policy"] == "indefinite_protected"
        audit_page = _call(app, owner, "GET", "/api/v1/retention/audit?limit=10")
        c.validate("retention_audit_page", audit_page)

        assert app.cli(["retention", "status"], client=owner)["data"]["available"] is True
        assert [row["category"] for row in app.cli(["retention", "eligibility"], client=owner)["data"]["categories"]] == [
            "trash", "backups", "completed_job_detail", "diagnostic_data",
        ]
        c.validate("retention_audit_page", app.cli(["retention", "audit", "--limit", "10"], client=owner)["data"])

        rev = app.data("GET", "/api/v1/configuration", client=owner)["config_revision"]
        assert app.request("POST", "/api/v1/retention/reconcile-clock", client=owner,
                           body={"expected_config_revision": rev, "confirmed": True})[0] == 428
        assert app.request("POST", "/api/v1/retention/reconcile-clock", client=owner,
                           headers={"Idempotency-Key": operation()},
                           body={"expected_config_revision": rev, "confirmed": False})[0] == 400
        assert app.request("POST", "/api/v1/retention/reconcile-clock", client=owner,
                           headers={"Idempotency-Key": operation()},
                           body={"expected_config_revision": rev + 99, "confirmed": True})[0] == 412
        rec_key = operation()
        rec1 = _call(app, owner, "POST", "/api/v1/retention/reconcile-clock",
                     headers={"Idempotency-Key": rec_key},
                     body={"expected_config_revision": rev, "confirmed": True})
        c.validate("retention_reconcile_clock_result", rec1)
        rec2 = _call(app, owner, "POST", "/api/v1/retention/reconcile-clock",
                     headers={"Idempotency-Key": rec_key},
                     body={"expected_config_revision": rev, "confirmed": True})
        assert rec1 == rec2 and rec1["reconciled"] is True

        drain = runner.stop(kill=False)
        assert drain["active"] == 0 and drain["native_model_calls"] == 0
    finally:
        runner.close()
