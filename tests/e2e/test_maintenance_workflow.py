"""Task06 public process/recovery checks with owned, source-free inputs.

These tests never seed or inspect storage. The production pinned-binary guard
refuses the selected local executable before it can run. It cannot manufacture
semantic findings or ready candidates: positive bound Retry/replace/publish and
nonzero linked-report deltas require a separately supported public fixture.
"""
import hashlib
from datetime import datetime, timedelta, timezone
import http.client
import json
import shlex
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


@pytest.fixture
def public_receipts(tmp_path_factory):
    # This session-owned directory survives conftest's per-case cleanup, including
    # failed assertions. Only selected public replies enter it; never auth replies,
    # request credentials, proxy headers, provider logs or process stderr.
    root = tmp_path_factory.mktemp("maintenance-public-receipts")
    counter = 0

    def save(label, value):
        nonlocal counter
        counter += 1
        path = root / f"{counter:03d}-{label}.json"
        path.write_text(json.dumps(value, ensure_ascii=False, sort_keys=True, indent=2) + "\n")
        path.chmod(0o600)

    return save


def _call(app, owner, save, label, method, route, *, expected=200, **kwargs):
    status, body, headers = app.request(method, route, client=owner, **kwargs)
    save(label, {"status": status, "body": body,
                 "etag": next((v for k, v in headers.items() if k.lower() == "etag"), None)})
    assert status == expected, f"{method} {route.split('?')[0]} returned {status}, expected {expected}"
    return body.get("data") if isinstance(body, dict) and "data" in body else body


def _pages(app, owner, save, label, route):
    rows, pages, cursor, seen = [], [], None, set()
    while True:
        target = route + (("&" if "?" in route else "?") + urlencode({"cursor": cursor}) if cursor else "")
        page = _call(app, owner, save, f"{label}-{len(pages)}", "GET", target)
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


def test_maintenance_T00806_public_fixed_roster_report_pagination_and_restart(
        maintenance_product, public_receipts, tmp_path):
    app, save = maintenance_product, public_receipts
    owner = app.owner("offline Maintenance owner")
    app.enable_ai(owner)
    project = app.data("GET", "/api/v1/capabilities", client=owner)["unfiled_project_id"]
    # This is a structural/no-source report fixture. The normal default policy
    # proposes semantic relationship/topic/content work; explicitly disable
    # those categories through the public owner configuration operation.
    config = app.data("GET", "/api/v1/configuration", client=owner)
    changes = {"maintenance": {"auto_apply": {"related_explanation": "disabled",
                "topic_assignment": "disabled"}, "content_generation": "disabled"}}
    plan = app.data("POST", "/api/v1/configuration/plans", client=owner,
                    body={"scope": {"kind": "library"},
                          "expected_config_revision": config["config_revision"], "changes": changes},
                    headers={"Idempotency-Key": operation()})
    app.data("POST", f"/api/v1/configuration/plans/{plan['plan_id']}/commit", client=owner,
             body={"expected_config_revision": plan["base_config_revision"], "confirmed": True},
             headers={"Idempotency-Key": plan["plan_id"]})
    save("selected-offline-policy", changes)
    html = tmp_path / "html-result"
    plain = tmp_path / "plain-result"
    html.mkdir()
    plain.mkdir()
    html_bytes = b"<!doctype html><html><body><p>Owned offline page.</p></body></html>"
    plain_bytes = b"Owned complete non-HTML result.\n"
    (html / "page.html").write_bytes(html_bytes)
    (plain / "notes.txt").write_bytes(plain_bytes)
    imported = []
    # The public members endpoint has a fixed 50-row page, with no public limit
    # parameter. Fifty-one ordinary imports exercise a real second page.
    for index in range(51):
        _, _, value = app.import_tree(owner, plain if index == 50 else html,
                                     extra=("--project", project, "--new-document"))
        imported.append(value)
    save("imported-public-identities", [{key: row[key] for key in ("document_id", "version_id")}
                                        for row in imported])

    command = ["scan", "--project", project, "--depth", "full-scope", "--source-mode", "pinned"]
    with Proxy(app, drop=lambda method, path, status:
               method == "POST" and path == "/api/v1/scans" and status == 202) as proxy:
        caller = proxy.client(owner)
        lost = app.cli(command, client=caller, code=5)["data"]
        recovered = app.cli(command, client=caller)["data"]
        save("scan-lost-ack-recovery", {"original_operation_id": lost["operation_id"],
                                      "recovered": recovered,
                                      "post_count": sum(m == "POST" and p == "/api/v1/scans"
                                                        for m, p, *_ in proxy.requests)})
        assert recovered["operation_id"] == lost["operation_id"]
        assert sum(m == "POST" and p == "/api/v1/scans" for m, p, *_ in proxy.requests) == 1
    job_id = recovered["result"]["job_id"]
    # The retained 90s failures showed substantial item progress. This is a
    # finite readiness oracle, not a product latency SLO: retain all 51 inputs,
    # allow 300s overall, and fail separately after 60s without actual progress.
    deadline = time.monotonic() + 300
    last_progress = time.monotonic()
    last_work = None
    last = None
    while True:
        progress = app.data("GET", f"/api/v1/jobs/{job_id}", client=owner)
        observed = (progress["state"], progress.get("error"), progress.get("revision"))
        if observed != last:
            save("scan-public-progress", {key: progress.get(key) for key in
                  ("job_id", "state", "error", "revision", "provider_attempts", "result")})
            last = observed
        if progress["state"] not in {"queued", "running"}:
            # Report snapshots may change without incrementing Job.Revision.
            # Preserve this actual terminal poll independently of observed.
            save("scan-terminal-observation", progress)
            assert progress["state"] == "completed", "offline scan did not complete; latest public terminal response retained"
            break
        result = progress.get("result") or {}
        captured, structural = result.get("captured", {}), result.get("structural", {})
        work = tuple(captured.get(key, 0) for key in ("versions", "total_units")) + tuple(
            structural.get(key, 0) for key in ("checked", "skipped", "excluded", "blocked", "failed"))
        if last_work is not None:
            assert all(now >= before for now, before in zip(work, last_work)), "public work counters regressed"
        if work != last_work:
            last_progress, last_work = time.monotonic(), work
        if time.monotonic() >= deadline or time.monotonic() - last_progress >= 60:
            save("scan-deadline-observation", progress)
            raise AssertionError("offline scan exceeded 300s overall or 60s without actual progress; latest public poll retained")
        time.sleep(0.1)
    base = f"/api/v1/jobs/{job_id}"
    report = _call(app, owner, save, "report-terminal", "GET", base + "/maintenance-report")
    snapshot = report["run_snapshot"]
    assert report["job_id"] == job_id and report["snapshot_basis"]["kind"] == "terminal"
    assert report["snapshot_basis"]["as_of"] and report["snapshot_basis"]["run_revision"] > 0
    assert report["snapshot_basis"]["metric_known"] == {
        "drafts": True, "affected_reviewed_versions": True, "provider_attempts": True, "usage": False}
    expected = {"projects": 1, "documents": 51, "versions": 51, "pages": 50,
                "regions": 0, "entries": 51, "sources": 0, "indexes": 51,
                "excluded_documents": 0, "total_units": 254}
    assert snapshot["captured"] == expected
    assert snapshot["enumeration_complete"] is True
    for key in ("drafts", "provider_attempts", "affected_reviewed_versions"):
        assert type(snapshot[key]) is int and snapshot[key] == 0
        assert type(report["current"][key]) is int and report["current"][key] == 0
    assert report["current"]["basis"] == "current_authority" and report["current"]["as_of"]
    assert report["current"]["usage"] is None
    assert report["members_url"] == base + "/members" and report["items_url"] == base + "/items"

    members, member_pages = _pages(app, owner, save, "members", report["members_url"])
    items, item_pages = _pages(app, owner, save, "items", report["items_url"])
    assert len(member_pages) == 2 and len(item_pages) > 1
    assert len(members) == 51 and len(items) == expected["total_units"]
    assert {row["version_id"] for row in members} == {row["version_id"] for row in imported}
    assert sum(row["required_units"] for row in members) == expected["total_units"]
    assert all(row["materialized_units"] == row["required_units"] for row in members)
    assert all(row["availability"] == "available" and row["reviewed_impact"] == [] for row in members)
    assert any(row["reason"] == "no_source_declared" for row in items)
    for version in (imported[0]["version_id"], imported[-1]["version_id"]):
        member = next(row for row in members if row["version_id"] == version)
        coverage = member["coverage"]
        assert coverage and coverage["eligible"] == 1 and coverage["assessed"] == 0
        assert coverage["complete"] is False
        units = _call(app, owner, save, "fixed-coverage", "GET", coverage["units_url"])
        assert len(units["items"]) == 1 and units["next_cursor"] is None
        assert all(row["outcome"] != "assessed" for row in units["items"])

    for resource in ("maintenance-report", "members", "items"):
        for job in (job_id, operation()):
            status, _, _ = app.request("GET", f"/api/v1/jobs/{job}/{resource}")
            assert status == 401, "unauthenticated existence must remain undisclosed"
        status, body, headers = app.request("HEAD", base + "/" + resource, client=owner, raw=True)
        assert status == 200 and body == b"" and any(k.lower() == "etag" for k in headers)
    cursor = member_pages[0]["next_cursor"]
    _call(app, owner, save, "cursor-cross-resource", "GET",
          base + "/items?" + urlencode({"cursor": cursor}), expected=400)
    _call(app, owner, save, "cursor-cross-filter", "GET",
          base + "/members?" + urlencode({"cursor": cursor, "impact": "reviewed"}), expected=400)
    _call(app, owner, save, "closed-report-query", "GET", base + "/maintenance-report?limit=1", expected=400)
    cli_report = app.cli(["scan", "report", job_id], client=owner)["data"]
    save("cli-report", cli_report)
    assert cli_report["run_snapshot"] == snapshot
    assert _current_counts(cli_report) == _current_counts(report)
    cli_members = app.cli(["scan", "members", job_id, "--cursor", cursor], client=owner)["data"]
    assert cli_members["items"] == member_pages[1]["items"] and cli_members["next_cursor"] is None
    assert app.cli(["scan", "items", job_id], client=owner)["data"]["items"] == item_pages[0]["items"]

    app.stop()
    app.start(provider_binary=app.offline_peer)
    after = _call(app, owner, save, "report-after-restart", "GET", base + "/maintenance-report")
    after_members, _ = _pages(app, owner, save, "members-after-restart", base + "/members")
    after_items, _ = _pages(app, owner, save, "items-after-restart", base + "/items")
    assert after["run_snapshot"] == snapshot and after["snapshot_basis"] == report["snapshot_basis"]
    assert _current_counts(after) == _current_counts(report)
    assert after_members == members and after_items == items
    replay = app.cli([*command, "--operation-id", recovered["operation_id"]], client=owner)["data"]
    assert replay["result"]["job_id"] == job_id

    # Personally marking a source-less version Reviewed does not create a
    # discrepancy, admitted update, source capture or semantic assessment.
    review_route = f"/api/v1/versions/{imported[0]['version_id']}/review"
    _call(app, owner, save, "explicit-personal-review", "PUT", review_route,
          body={"action": "complete", "state": "reviewed"},
          headers={"Idempotency-Key": operation(), "If-None-Match": "*"})
    reviewed = _call(app, owner, save, "report-after-review", "GET", base + "/maintenance-report")
    assert reviewed["run_snapshot"] == snapshot and reviewed["current"]["affected_reviewed_versions"] == 0
    assert _call(app, owner, save, "reviewed-impact-empty", "GET", base + "/members?impact=reviewed")["items"] == []

    hidden = imported[-1]
    _transition(app, owner, hidden["document_id"], "trash")
    masked_report = _call(app, owner, save, "report-after-trash", "GET", base + "/maintenance-report")
    masked_members, _ = _pages(app, owner, save, "members-after-trash", base + "/members")
    masked_items, _ = _pages(app, owner, save, "items-after-trash", base + "/items")
    assert masked_report["run_snapshot"]["captured"] == expected
    assert len(masked_members) == 51 and len(masked_items) == expected["total_units"]
    unavailable = [row for row in masked_members if row["availability"] == "unavailable"]
    assert len(unavailable) == 1
    assert all(unavailable[0][key] is None for key in ("project_id", "document_id", "version_id", "coverage"))
    assert hidden["version_id"] not in json.dumps(masked_members + masked_items)
    _call(app, owner, save, "cursor-stale-visible-scope", "GET",
          base + "/members?" + urlencode({"cursor": cursor}), expected=400)
    assert not app.execution_marker.exists()


def test_maintenance_T00806_public_closed_admission_preparing_reject_and_restart(
        maintenance_product, public_receipts, tmp_path):
    app, save = maintenance_product, public_receipts
    owner = app.owner("offline draft owner")
    app.enable_ai(owner)
    tree = tmp_path / "original-result"
    tree.mkdir()
    content = b"<!doctype html><html><body>Original immutable directory.</body></html>"
    (tree / "page.html").write_bytes(content)
    _, _, original = app.import_tree(owner, tree)
    project = app.data("GET", f"/api/v1/documents/{original['document_id']}", client=owner)["project_id"]
    request = {"project_id": project, "document_id": original["document_id"],
               "base_version_id": original["version_id"], "intent": "draft", "provider_id": "codex",
               "prompt": "Keep an unpublished complete result directory; this owned fixture must not execute.",
               "source_selection": {"selections": []}}
    before_drafts = app.data("GET", "/api/v1/drafts", client=owner)
    missing_finding = "fnd-" + operation() + "-000001-1"
    invalid = [request | {"finding_id": missing_finding},
               request | {"expected_finding_revision": 1},
               request | {"finding_id": missing_finding, "expected_finding_revision": 0},
               request | {"finding_id": missing_finding, "expected_finding_revision": 1, "intent": "publish"},
               request | {"unexpected": True}]
    for index, body in enumerate(invalid):
        _call(app, owner, save, f"closed-generation-{index}", "POST", "/api/v1/generations", expected=400,
              body=body, headers={"Idempotency-Key": operation()})
    _call(app, owner, save, "opaque-missing-finding", "POST", "/api/v1/generations", expected=404,
          body=request | {"finding_id": missing_finding, "expected_finding_revision": 1},
          headers={"Idempotency-Key": operation()})
    assert app.data("GET", "/api/v1/drafts", client=owner) == before_drafts

    key = operation()
    accepted = _call(app, owner, save, "generation-admitted", "POST", "/api/v1/generations", expected=202,
                     body=request, headers={"Idempotency-Key": key})
    route = f"/api/v1/drafts/{accepted['draft_id']}"
    job_route = f"/api/v1/jobs/{accepted['job_id']}"
    deadline = time.monotonic() + 30
    while True:
        job = app.data("GET", job_route, client=owner)
        if job["state"] not in {"queued", "running"}:
            break
        assert time.monotonic() < deadline, "owned unsupported-binary job did not settle"
        time.sleep(0.05)
    save("provider-refused-before-execution", {key: job.get(key) for key in
                                              ("job_id", "state", "error", "provider_attempts")})
    assert job["state"] == "paused" and job["error"] == "unsupported_version"
    assert job["provider_attempts"]["unknown"] == 0
    assert job["provider_attempts"]["latest_state"] == "prepared"
    assert not app.execution_marker.exists()
    draft = _call(app, owner, save, "preparing-draft", "GET", route)
    assert draft["state"] == "preparing" and draft["base_version_id"] == original["version_id"]
    assert draft["published_version_id"] is None and "generation_link" not in draft
    assert _call(app, owner, save, "same-key-admission", "POST", "/api/v1/generations", expected=202,
                 body=request, headers={"Idempotency-Key": key}) == accepted
    _call(app, owner, save, "changed-key-body-conflict", "POST", "/api/v1/generations", expected=409,
          body=request | {"prompt": "Different intended request"}, headers={"Idempotency-Key": key})
    for label, headers, status in [
            ("missing-validator", {}, 428), ("weak-validator", {"If-Match": "W/" + draft["etag"]}, 400),
            ("stale-validator", {"If-Match": '"draft-' + "0" * 64 + '"'}, 412)]:
        _call(app, owner, save, label, "PATCH", route, expected=status,
              body={"action": "reject"}, headers={"Idempotency-Key": operation()} | headers)
    _call(app, owner, save, "publish-preparing-refused", "POST", route + "/publish", expected=409,
          body={}, headers={"Idempotency-Key": operation(), "If-Match": draft["etag"]})
    reject_key = operation()
    headers = {"Idempotency-Key": reject_key, "If-Match": draft["etag"]}
    with Proxy(app, drop=lambda method, path, status:
               method == "PATCH" and path == route and status == 200) as proxy:
        # The proxy creates a real committed lost ACK; recovery uses the public
        # operation receipt instead of changing a journal or dispatching again.
        connection = http.client.HTTPConnection("127.0.0.1", proxy.server.server_port, timeout=30)
        try:
            connection.request("PATCH", route, json.dumps({"action": "reject"}),
                               {"Authorization": "Bearer " + owner["token"], "Origin": app.endpoint,
                                "Content-Type": "application/json"} | headers)
            with pytest.raises((http.client.RemoteDisconnected, ConnectionResetError)):
                connection.getresponse()
        finally:
            connection.close()
        receipt = _call(app, owner, save, "reject-receipt-after-lost-ack", "GET",
                        "/api/v1/operations/" + reject_key)
        assert receipt["state"] == "completed" and receipt["original_status"] == 200
        assert sum(m == "PATCH" and p == route for m, p, *_ in proxy.requests) == 1
    rejected = _call(app, owner, save, "rejected-current", "GET", route)
    assert rejected["state"] == "rejected" and rejected["revision"] > draft["revision"]
    assert rejected["base_version_id"] == draft["base_version_id"] and rejected["payload_sha256"] is None
    assert _call(app, owner, save, "reject-exact-replay", "PATCH", route,
                 body={"action": "reject"}, headers=headers) == receipt["result_metadata"]
    history = _call(app, owner, save, "draft-history", "GET", route + "/history")
    assert [row["state"] for row in history["items"]] == ["preparing", "rejected"]
    _call(app, owner, save, "retry-requires-finding-pair", "POST", route + "/retry", expected=400,
          body=request, headers={"Idempotency-Key": operation(), "If-Match": rejected["etag"]})
    _call(app, owner, save, "publish-rejected-refused", "POST", route + "/publish", expected=409,
          body={}, headers={"Idempotency-Key": operation(), "If-Match": rejected["etag"]})
    app.stop()
    app.start(provider_binary=app.offline_peer)
    assert _call(app, owner, save, "rejected-after-restart", "GET", route) == rejected
    assert _call(app, owner, save, "history-after-restart", "GET", route + "/history") == history
    assert _call(app, owner, save, "reject-receipt-after-restart", "GET",
                 "/api/v1/operations/" + reject_key) == receipt
    assert app.data("GET", f"/api/v1/documents/{original['document_id']}", client=owner)["latest_version_id"] == original["version_id"]
    status, returned, _ = app.request("GET", f"/api/v1/versions/{original['version_id']}/file?path=page.html",
                                    client=owner, raw=True)
    save("original-bytes-preserved", {"status": status, "bytes_sha256": hashlib.sha256(returned).hexdigest()})
    assert status == 200 and returned == content
    assert app.data("GET", f"/api/v1/versions/{original['version_id']}/review", client=owner)["value"]["state"] == "unreviewed"
    assert not app.execution_marker.exists()


def test_maintenance_T00901_schedule_policy_retention_reset_and_cli_roundtrip(
        maintenance_product, public_receipts, tmp_path):
    app, save = maintenance_product, public_receipts
    owner = app.owner("T00901 configuration owner")
    app.enable_ai(owner)
    caps = app.data("GET", "/api/v1/capabilities", client=owner)
    assert caps["features"]["scheduler"] is True
    project = caps["unfiled_project_id"]

    # T-009-01-02 & T-009-02: Active closed scheduler status
    status_view = _call(app, owner, save, "t0901-status", "GET", "/api/v1/status")
    assert status_view["scheduler"]["available"] is True
    assert status_view["scheduler"]["paused"] is False
    assert status_view["scheduler"]["reason"] is None

    initial = _call(app, owner, save, "t0901-initial-config", "GET", "/api/v1/configuration")
    rev0 = initial["config_revision"]

    # T-009-01-01 & T-009-01-03: Invalid/unknown/conflicting/zero-duration/unregistered-project plans rejected
    unknown_project = "00000000-0000-4000-8000-000000000099"
    invalid_patches = [
        ("unknown-field", {" scope": {"kind": "library"}}, 400),
        ("unknown-maintenance-field", {"maintenance": {"unknown_knob": True}}, 400),
        ("root-schedule-null", {"maintenance": {"schedule": None}}, 400),
        ("manual-with-interval", {"maintenance": {"schedule": {"mode": "manual", "interval_seconds": 300}}}, 400),
        ("interval-with-cron", {"maintenance": {"schedule": {"mode": "interval", "interval_seconds": 300, "cron": "0 3 * * *"}}}, 400),
        ("calendar-six-field-cron", {"maintenance": {"schedule": {"mode": "calendar", "cron": "0 0 3 * * *", "timezone": "UTC"}}}, 400),
        ("calendar-local-timezone", {"maintenance": {"schedule": {"mode": "calendar", "cron": "0 3 * * *", "timezone": "Local"}}}, 400),
        ("interval-below-60s", {"maintenance": {"schedule": {"mode": "interval", "interval_seconds": 59}}}, 400),
        ("budget-zero", {"maintenance": {"max_concurrent_ai_jobs": 0}}, 400),
        ("content-generation-auto", {"maintenance": {"content_generation": "auto"}}, 400),
        ("freshness-invalid-mode", {"maintenance": {"auto_apply": {"freshness_assessment": "draft"}}}, 400),
        ("unregistered-root-project-id", {"maintenance": {"project_ids": [unknown_project]}}, 400),
        ("unregistered-project-override", {"projects": {unknown_project: {"maintenance": {"depth": "full_scope"}}}}, 400),
        ("retention-zero", {"retention": {"trash": "0"}}, 400),
        ("retention-zero-seconds", {"retention": {"backups": "0s"}}, 400),
        ("retention-zero-days", {"retention": {"completed_job_detail": "0d"}}, 400),
        ("retention-negative", {"retention": {"diagnostic_data": "-5d"}}, 400),
        ("retention-unitless", {"retention": {"trash": "30"}}, 400),
    ]
    for label, patch, expected_code in invalid_patches:
        body = (
            patch
            if " scope" in patch
            else {"scope": {"kind": "library"}, "expected_config_revision": rev0, "changes": patch}
        )
        _call(app, owner, save, f"t0901-reject-{label}", "POST", "/api/v1/configuration/plans",
              expected=expected_code, body=body, headers={"Idempotency-Key": operation()})

    # Duplicate JSON key rejection via raw body
    dup_raw = (
        '{"scope":{"kind":"library"},"expected_config_revision":'
        + str(rev0)
        + ',"changes":{"maintenance":{"depth":"full_scope","depth":"change_focused"}}}'
    ).encode("utf-8")
    dup_status, dup_body, _ = app.request(
        "POST", "/api/v1/configuration/plans", client=owner, body=dup_raw,
        headers={"Content-Type": "application/json", "Idempotency-Key": operation()},
    )
    save("t0901-reject-duplicate-json-key", {"status": dup_status, "body": dup_body})
    assert dup_status == 400

    # Stale expected_config_revision rejected with 412 STALE_REVISION
    _call(app, owner, save, "t0901-stale-plan-rev", "POST", "/api/v1/configuration/plans",
          expected=412,
          body={"scope": {"kind": "library"}, "expected_config_revision": rev0 + 99,
                "changes": {"maintenance": {"depth": "full_scope"}}},
          headers={"Idempotency-Key": operation()})

    # Prior configuration remains completely unchanged after all rejections
    after_rejects = _call(app, owner, save, "t0901-after-rejects", "GET", "/api/v1/configuration")
    assert after_rejects == initial

    # T-009-01-02: Library schedule interval with empty selected_projects is valid; manual scan stays usable
    lib_changes = {
        "maintenance": {
            "schedule": {"mode": "interval", "interval_seconds": 3600, "timezone": "Asia/Seoul"},
            "scope": "selected_projects",
            "project_ids": [],
            "depth": "full_scope",
            "auto_apply": {
                "backlink_index_repair": "auto",
                "related_explanation": "disabled",
                "topic_assignment": "disabled",
                "freshness_assessment": "auto",
            },
            "content_generation": "disabled",
        }
    }
    lib_plan_key = operation()
    lib_plan = _call(
        app, owner, save, "t0901-lib-schedule-plan", "POST", "/api/v1/configuration/plans",
        body={"scope": {"kind": "library"}, "expected_config_revision": rev0, "changes": lib_changes},
        headers={"Idempotency-Key": lib_plan_key},
    )
    assert lib_plan["impact"]["maintenance_schedule"] == {
        "effective_timing": "future_only_recompute",
        "scheduler_available": True,
        "reason": None,
    }
    assert lib_plan["impact"]["maintenance_policy"] == {
        "effective_timing": "next_job_or_phase_boundary",
    }
    # Exact replay of plan returns identical plan
    assert _call(
        app, owner, save, "t0901-lib-schedule-plan-replay", "POST", "/api/v1/configuration/plans",
        body={"scope": {"kind": "library"}, "expected_config_revision": rev0, "changes": lib_changes},
        headers={"Idempotency-Key": lib_plan_key},
    ) == lib_plan

    lib_commit = _call(
        app, owner, save, "t0901-lib-schedule-commit", "POST",
        f"/api/v1/configuration/plans/{lib_plan['plan_id']}/commit",
        body={"expected_config_revision": rev0, "confirmed": True},
        headers={"Idempotency-Key": lib_plan["plan_id"]},
    )
    rev1 = lib_commit["config_revision"]
    assert rev1 == rev0 + 1

    # Manual scan remains usable while scheduler is unavailable
    html_dir = tmp_path / "manual-scan-doc"
    html_dir.mkdir()
    (html_dir / "index.html").write_bytes(b"<!doctype html><html><body>Manual scan check</body></html>")
    app.import_tree(owner, html_dir, extra=("--project", project, "--new-document"))
    scan_res = app.cli(["scan", "--project", project, "--depth", "change-focused", "--source-mode", "pinned"], client=owner)["data"]
    scan_job_id = scan_res["result"]["job_id"]
    deadline = time.monotonic() + 60
    while True:
        job = app.data("GET", f"/api/v1/jobs/{scan_job_id}", client=owner)
        if job["state"] not in {"queued", "running"}:
            assert job["state"] == "completed"
            break
        assert time.monotonic() < deadline
        time.sleep(0.05)

    # EEP-T01-01: Per-project schedule override (calendar mode without repeating interval_seconds:null)
    proj_override_changes = {
        "maintenance": {
            "schedule": {"mode": "calendar", "cron": "0 3 * * *", "timezone": "UTC"},
            "depth": "deep_semantic",
            "auto_apply": {"freshness_assessment": "propose"},
            "content_generation": "draft",
        }
    }
    proj_plan = _call(
        app, owner, save, "t0901-proj-override-plan", "POST", "/api/v1/configuration/plans",
        body={"scope": {"kind": "project", "project_id": project},
              "expected_config_revision": rev1, "changes": proj_override_changes},
        headers={"Idempotency-Key": operation()},
    )
    proj_commit = _call(
        app, owner, save, "t0901-proj-override-commit", "POST",
        f"/api/v1/configuration/plans/{proj_plan['plan_id']}/commit",
        body={"expected_config_revision": rev1, "confirmed": True},
        headers={"Idempotency-Key": proj_plan["plan_id"]},
    )
    rev2 = proj_commit["config_revision"]
    proj_view = _call(app, owner, save, "t0901-proj-override-view", "GET", "/api/v1/configuration")
    proj_maint = proj_view["configuration"]["projects"][project]["maintenance"]
    assert proj_maint["schedule"] == {"mode": "calendar", "interval_seconds": None, "cron": "0 3 * * *", "timezone": "UTC"}
    assert proj_maint["depth"] == "deep_semantic"

    # Create an uncommitted plan at rev2 that will become stale once reset_plan commits
    stale_uncommitted_plan = _call(
        app, owner, save, "t0901-stale-uncommitted-plan", "POST", "/api/v1/configuration/plans",
        body={"scope": {"kind": "project", "project_id": project},
              "expected_config_revision": rev2,
              "changes": {"maintenance": {"depth": "change_focused"}}},
        headers={"Idempotency-Key": operation()},
    )

    # Reset explicit project schedule override to inheritance via schedule: null (EEP-T01-01)
    reset_plan = _call(
        app, owner, save, "t0901-proj-reset-plan", "POST", "/api/v1/configuration/plans",
        body={"scope": {"kind": "project", "project_id": project},
              "expected_config_revision": rev2,
              "changes": {"maintenance": {"schedule": None}}},
        headers={"Idempotency-Key": operation()},
    )
    assert reset_plan["normalized_changes"]["projects"][project]["maintenance"]["schedule"] is None
    reset_commit = _call(
        app, owner, save, "t0901-proj-reset-commit", "POST",
        f"/api/v1/configuration/plans/{reset_plan['plan_id']}/commit",
        body={"expected_config_revision": rev2, "confirmed": True},
        headers={"Idempotency-Key": reset_plan["plan_id"]},
    )
    rev3 = reset_commit["config_revision"]
    reset_view = _call(app, owner, save, "t0901-proj-reset-view", "GET", "/api/v1/configuration")
    proj_after_reset = reset_view["configuration"]["projects"][project]["maintenance"]
    assert "schedule" not in proj_after_reset
    assert proj_after_reset["depth"] == "deep_semantic"
    assert proj_after_reset["content_generation"] == "draft"
    # Commit replay with same Idempotency-Key returns same committed view; committing an uncommitted stale plan returns 409 STALE_PLAN
    assert _call(
        app, owner, save, "t0901-proj-reset-commit-replay", "POST",
        f"/api/v1/configuration/plans/{reset_plan['plan_id']}/commit",
        body={"expected_config_revision": rev2, "confirmed": True},
        headers={"Idempotency-Key": reset_plan["plan_id"]},
    ) == reset_commit
    reset_op_receipt = _call(
        app, owner, save, "t0901-proj-reset-commit-receipt", "GET",
        f"/api/v1/operations/{reset_plan['plan_id']}",
    )
    assert reset_op_receipt["operation_id"] == reset_plan["plan_id"]
    assert reset_op_receipt["state"] == "completed"
    assert reset_op_receipt["result_metadata"]["config_revision"] == rev3
    stale_status, stale_body, _ = app.request(
        "POST",
        f"/api/v1/configuration/plans/{stale_uncommitted_plan['plan_id']}/commit",
        client=owner,
        body={"expected_config_revision": rev2, "confirmed": True},
        headers={"Idempotency-Key": stale_uncommitted_plan["plan_id"]},
    )
    save("t0901-stale-plan-commit-409", {"status": stale_status, "body": stale_body})
    assert stale_status == 409 and stale_body["error"]["code"] == "STALE_PLAN"

    # Unrelated project edit while inheriting does not freeze library schedule onto project
    unrelated_plan = _call(
        app, owner, save, "t0901-proj-unrelated-plan", "POST", "/api/v1/configuration/plans",
        body={"scope": {"kind": "project", "project_id": project},
              "expected_config_revision": rev3,
              "changes": {"maintenance": {"content_generation": "propose"}}},
        headers={"Idempotency-Key": operation()},
    )
    unrelated_commit = _call(
        app, owner, save, "t0901-proj-unrelated-commit", "POST",
        f"/api/v1/configuration/plans/{unrelated_plan['plan_id']}/commit",
        body={"expected_config_revision": rev3, "confirmed": True},
        headers={"Idempotency-Key": unrelated_plan["plan_id"]},
    )
    rev4 = unrelated_commit["config_revision"]
    unrelated_view = _call(app, owner, save, "t0901-proj-unrelated-view", "GET", "/api/v1/configuration")
    assert "schedule" not in unrelated_view["configuration"]["projects"][project]["maintenance"]

    # T-009-01-03: Retention duration reduction with auto_purge_enabled=false & network independence
    ret_plan = _call(
        app, owner, save, "t0901-retention-plan", "POST", "/api/v1/configuration/plans",
        body={"scope": {"kind": "library"}, "expected_config_revision": rev4,
              "changes": {"retention": {"backups": "14d", "trash": "7d", "auto_purge_enabled": False}}},
        headers={"Idempotency-Key": operation()},
    )
    assert ret_plan["impact"]["requires_confirmation"] is True
    assert ret_plan["impact"]["retention"] == {
        "effective_timing": "next_eligible_lifecycle_check",
        "auto_purge_enabled": False,
        "duration_reduced": True,
        "purge_enablement_changed": False,
        "last_verified_backup_at": None,
    }
    ret_commit = _call(
        app, owner, save, "t0901-retention-commit", "POST",
        f"/api/v1/configuration/plans/{ret_plan['plan_id']}/commit",
        body={"expected_config_revision": rev4, "confirmed": True},
        headers={"Idempotency-Key": ret_plan["plan_id"]},
    )
    rev5 = ret_commit["config_revision"]
    ret_view = _call(app, owner, save, "t0901-retention-view", "GET", "/api/v1/configuration")
    assert ret_view["configuration"]["retention"]["backups"] == "14d"
    assert ret_view["configuration"]["retention"]["auto_purge_enabled"] is False
    assert ret_view["configuration"]["network"]["remote_enabled"] is False

    # T-009-01-03: Package files or supplied --metadata cannot inject configuration/retention/schedule
    bad_pkg = tmp_path / "bad-metadata-pkg"
    bad_pkg.mkdir()
    (bad_pkg / "index.html").write_bytes(b"<!doctype html><html><body>Pkg</body></html>")
    (bad_pkg / "haeryong-metadata.json").write_text(
        json.dumps({"retention": {"auto_purge_enabled": True}, "maintenance": {"depth": "deep_semantic"}}),
        encoding="utf-8",
    )
    # Without --metadata, haeryong-metadata.json inside the directory is ordinary content and never alters configuration
    app.import_tree(owner, bad_pkg, extra=("--project", project, "--new-document"))
    assert app.data("GET", "/api/v1/configuration", client=owner) == ret_view

    # With --metadata, configuration/retention keys are rejected pre-job with HTTP 422 PACKAGE_INVALID -> CLI exit 2 INVALID_INPUT
    bad_meta = tmp_path / "bad-supplied-metadata.json"
    bad_meta.write_text(
        json.dumps({"schema_version": "1.0", "retention": {"auto_purge_enabled": True}}),
        encoding="utf-8",
    )
    bad_res = app.cli(
        ["import", str(bad_pkg), "--metadata", str(bad_meta), "--project", project, "--new-document"],
        client=owner,
        code=2,
    )
    save("t0901-package-metadata-config-rejected", bad_res)
    assert bad_res["error"] == {"code": "INVALID_INPUT", "message": "PACKAGE_INVALID"}
    assert app.data("GET", "/api/v1/configuration", client=owner)["config_revision"] == rev5

    # M11: CLI config show/export/plan/import/apply YAML & JSON round-trip and restart persistence
    exported_yaml = tmp_path / "exported.yaml"
    app.cli(["config", "export", "--output", str(exported_yaml)], client=owner)
    parsed_export_1 = yaml.safe_load(exported_yaml.read_text(encoding="utf-8"))
    assert parsed_export_1 == ret_view["configuration"]

    # YAML config import creates a plan; verify exported YAML round-trips through config import
    yaml_roundtrip_plan = app.cli(
        ["config", "import", "--file", str(exported_yaml), "--expected-config-revision", str(rev5)],
        client=owner,
    )["data"]["result"]
    assert yaml_roundtrip_plan["base_config_revision"] == rev5

    # YAML config plan + apply
    patch_yaml = tmp_path / "schedule-update.yaml"
    patch_yaml.write_text(
        "maintenance:\n  schedule:\n    mode: interval\n    interval_seconds: 7200\n    timezone: UTC\n",
        encoding="utf-8",
    )
    cli_plan = app.cli(
        ["config", "plan", "--file", str(patch_yaml), "--expected-config-revision", str(rev5)],
        client=owner,
    )["data"]["result"]
    assert cli_plan["impact"]["maintenance_schedule"]["effective_timing"] == "future_only_recompute"
    cli_applied = app.cli(
        ["config", "apply", cli_plan["plan_id"], "--expected-config-revision", str(rev5), "--confirmed"],
        client=owner,
    )["data"]["result"]
    rev6 = cli_applied["config_revision"]
    assert rev6 == rev5 + 1

    # CLI YAML project-scope schedule override + schedule: null reset + apply
    proj_override_yaml = tmp_path / "proj-schedule-override.yaml"
    proj_override_yaml.write_text(
        "maintenance:\n  schedule:\n    mode: interval\n    interval_seconds: 900\n    timezone: UTC\n",
        encoding="utf-8",
    )
    cli_proj_override_plan = app.cli(
        ["config", "plan", "--project", project, "--file", str(proj_override_yaml), "--expected-config-revision", str(rev6)],
        client=owner,
    )["data"]["result"]
    cli_proj_override_applied = app.cli(
        ["config", "apply", cli_proj_override_plan["plan_id"], "--expected-config-revision", str(rev6), "--confirmed"],
        client=owner,
    )["data"]["result"]
    rev7 = cli_proj_override_applied["config_revision"]
    assert rev7 == rev6 + 1
    assert app.data("GET", "/api/v1/configuration", client=owner)["configuration"]["projects"][project]["maintenance"]["schedule"] == {
        "mode": "interval",
        "interval_seconds": 900,
        "cron": None,
        "timezone": "UTC",
    }

    proj_reset_yaml = tmp_path / "proj-schedule-reset.yaml"
    proj_reset_yaml.write_text("maintenance:\n  schedule: null\n", encoding="utf-8")
    cli_proj_reset_env = app.cli(
        ["config", "plan", "--project", project, "--file", str(proj_reset_yaml), "--expected-config-revision", str(rev7)],
        client=owner,
    )["data"]
    cli_proj_reset_plan = cli_proj_reset_env["result"]
    assert cli_proj_reset_plan["normalized_changes"]["projects"][project]["maintenance"]["schedule"] is None
    cli_proj_reset_apply_env = app.cli(
        ["config", "apply", cli_proj_reset_plan["plan_id"], "--expected-config-revision", str(rev7), "--confirmed"],
        client=owner,
    )["data"]
    rev8 = cli_proj_reset_apply_env["result"]["config_revision"]
    assert rev8 == rev7 + 1
    assert "schedule" not in app.data("GET", "/api/v1/configuration", client=owner)["configuration"]["projects"][project]["maintenance"]
    cli_proj_reset_op = app.data("GET", f"/api/v1/operations/{cli_proj_reset_apply_env['operation_id']}", client=owner)
    assert cli_proj_reset_op["operation_id"] == cli_proj_reset_apply_env["operation_id"]
    assert cli_proj_reset_op["state"] == "completed"

    # CLI JSON library-scope schedule override + schedule: null reset + apply
    proj_override_json = tmp_path / "proj-schedule-override.json"
    proj_override_json.write_text(
        json.dumps({
            "projects": {
                project: {
                    "maintenance": {
                        "schedule": {"mode": "calendar", "cron": "15 4 * * *", "timezone": "UTC"},
                    },
                },
            },
        }),
        encoding="utf-8",
    )
    json_override_plan = app.cli(
        ["config", "import", "--file", str(proj_override_json), "--expected-config-revision", str(rev8)],
        client=owner,
    )["data"]["result"]
    json_override_applied = app.cli(
        ["config", "apply", json_override_plan["plan_id"], "--expected-config-revision", str(rev8), "--confirmed"],
        client=owner,
    )["data"]["result"]
    rev9 = json_override_applied["config_revision"]
    assert rev9 == rev8 + 1
    assert app.data("GET", "/api/v1/configuration", client=owner)["configuration"]["projects"][project]["maintenance"]["schedule"]["cron"] == "15 4 * * *"

    patch_json = tmp_path / "schedule-update-and-reset.json"
    patch_json.write_text(
        json.dumps({
            "maintenance": {
                "schedule": {"mode": "calendar", "cron": "30 2 * * *", "timezone": "Asia/Seoul"},
            },
            "retention": {
                "completed_job_detail": "60d",
            },
            "projects": {
                project: {
                    "maintenance": {
                        "schedule": None,
                    },
                },
            },
        }),
        encoding="utf-8",
    )
    json_plan_env = app.cli(
        ["config", "import", "--file", str(patch_json), "--expected-config-revision", str(rev9)],
        client=owner,
    )["data"]
    json_plan = json_plan_env["result"]
    assert json_plan["impact"]["maintenance_schedule"]["effective_timing"] == "future_only_recompute"
    assert json_plan["normalized_changes"]["projects"][project]["maintenance"]["schedule"] is None
    json_applied_env = app.cli(
        ["config", "apply", json_plan["plan_id"], "--expected-config-revision", str(rev9), "--confirmed"],
        client=owner,
    )["data"]
    json_applied = json_applied_env["result"]
    rev10 = json_applied["config_revision"]
    assert rev10 == rev9 + 1
    save("t0901-cli-yaml-and-json-schedule-null-reset", {
        "yaml_reset_plan_id": cli_proj_reset_plan["plan_id"],
        "yaml_reset_rev": rev8,
        "json_reset_plan_id": json_plan["plan_id"],
        "json_reset_rev": rev10,
    })

    app.stop()
    app.start(provider_binary=app.offline_peer)
    after_restart = _call(app, owner, save, "t0901-after-restart", "GET", "/api/v1/configuration")
    assert after_restart["config_revision"] == rev10
    assert after_restart["configuration"]["maintenance"]["schedule"] == {
        "mode": "calendar",
        "interval_seconds": None,
        "cron": "30 2 * * *",
        "timezone": "Asia/Seoul",
    }
    assert after_restart["configuration"]["retention"]["completed_job_detail"] == "60d"
    assert "schedule" not in after_restart["configuration"]["projects"][project]["maintenance"]
    # Subsequent library schedule update after restart continues to be followed by the reset project
    post_restart_lib_yaml = tmp_path / "post-restart-lib-schedule.yaml"
    post_restart_lib_yaml.write_text(
        "maintenance:\n  schedule:\n    mode: interval\n    interval_seconds: 5400\n    timezone: Asia/Seoul\n",
        encoding="utf-8",
    )
    post_restart_plan = app.cli(
        ["config", "plan", "--file", str(post_restart_lib_yaml), "--expected-config-revision", str(rev10)],
        client=owner,
    )["data"]["result"]
    post_restart_applied = app.cli(
        ["config", "apply", post_restart_plan["plan_id"], "--expected-config-revision", str(rev10), "--confirmed"],
        client=owner,
    )["data"]["result"]
    rev11 = post_restart_applied["config_revision"]
    assert rev11 == rev10 + 1
    final_view = _call(app, owner, save, "t0901-final-after-restart-lib-update", "GET", "/api/v1/configuration")
    assert final_view["configuration"]["maintenance"]["schedule"] == {
        "mode": "interval",
        "interval_seconds": 5400,
        "cron": None,
        "timezone": "Asia/Seoul",
    }
    assert "schedule" not in final_view["configuration"]["projects"][project]["maintenance"]
    cli_show = app.cli(["config", "show"], client=owner)["data"]
    assert cli_show == final_view
    exported_yaml_after = tmp_path / "exported-after-restart.yaml"
    app.cli(["config", "export", "--output", str(exported_yaml_after)], client=owner)
    assert yaml.safe_load(exported_yaml_after.read_text(encoding="utf-8")) == final_view["configuration"]
    assert not app.execution_marker.exists()


def test_maintenance_T00902_scheduler_daemon_restart_coalesce_and_cli(
        maintenance_product, public_receipts, tmp_path):
    app, save = maintenance_product, public_receipts
    owner = app.owner("T00902 scheduler owner")
    app.enable_ai(owner)
    caps = app.data("GET", "/api/v1/capabilities", client=owner)
    assert caps["features"]["scheduler"] is True
    project = caps["unfiled_project_id"]

    doc_dir = tmp_path / "scheduled-scan-doc"
    doc_dir.mkdir()
    (doc_dir / "index.html").write_bytes(
        b"<!doctype html><html><head><title>Scheduled Scan Doc</title></head>"
        b"<body><section id='s1'><h2>Scheduled Section</h2><p>Scheduled scan body.</p></section></body></html>"
    )
    app.import_tree(owner, doc_dir, extra=("--project", project, "--new-document"))

    rev0 = app.data("GET", "/api/v1/configuration", client=owner)["config_revision"]
    sched_changes = {
        "maintenance": {
            "schedule": {"mode": "interval", "interval_seconds": 60, "timezone": "UTC"},
            "scope": "selected_projects",
            "project_ids": [project],
            "depth": "change_focused",
            "missed_runs": "coalesce_one",
            "auto_apply": {
                "backlink_index_repair": "auto",
                "related_explanation": "disabled",
                "topic_assignment": "disabled",
                "freshness_assessment": "disabled",
            },
            "content_generation": "disabled",
        }
    }
    plan = _call(
        app, owner, save, "t0902-schedule-plan", "POST", "/api/v1/configuration/plans",
        body={"scope": {"kind": "library"}, "expected_config_revision": rev0, "changes": sched_changes},
        headers={"Idempotency-Key": operation()},
    )
    assert plan["impact"]["maintenance_schedule"] == {
        "effective_timing": "future_only_recompute",
        "scheduler_available": True,
        "reason": None,
    }
    commit = _call(
        app, owner, save, "t0902-schedule-commit", "POST",
        f"/api/v1/configuration/plans/{plan['plan_id']}/commit",
        body={"expected_config_revision": rev0, "confirmed": True},
        headers={"Idempotency-Key": plan["plan_id"]},
    )
    assert commit["config_revision"] == rev0 + 1

    # Unrelated config plan preserves existing basis
    noop_plan = _call(
        app, owner, save, "t0902-preserve-basis-plan", "POST", "/api/v1/configuration/plans",
        body={"scope": {"kind": "library"}, "expected_config_revision": commit["config_revision"],
              "changes": {"maintenance": {"max_run_seconds": 1200}}},
        headers={"Idempotency-Key": operation()},
    )
    assert noop_plan["impact"]["maintenance_schedule"] == {
        "effective_timing": "preserves_existing_basis",
        "scheduler_available": True,
        "reason": None,
    }

    status_before = _call(app, owner, save, "t0902-status-before-stop", "GET", "/api/v1/status")
    assert status_before["scheduler"]["available"] is True
    assert status_before["scheduler"]["paused"] is False
    assert status_before["scheduler"]["reason"] is None
    next_due_before = status_before["scheduler"]["next_due_at"]
    assert next_due_before is not None
    next_due_dt = datetime.fromisoformat(next_due_before.replace("Z", "+00:00")).astimezone(timezone.utc)
    occ_raw = f"haeryong:schedule_occurrence:v1|library|{commit['config_revision']}|{next_due_before}".encode("utf-8")
    occ_bytes = bytearray(hashlib.sha256(occ_raw).digest()[:16])
    occ_bytes[6] = (occ_bytes[6] & 0x0F) | 0x40
    occ_bytes[8] = (occ_bytes[8] & 0x3F) | 0x80
    expected_occ_id = (
        f"{occ_bytes[0:4].hex()}-{occ_bytes[4:6].hex()}-{occ_bytes[6:8].hex()}-"
        f"{occ_bytes[8:10].hex()}-{occ_bytes[10:16].hex()}"
    )

    # Stop daemon, await actual wall-clock >= next_due_at + 2*60s + 2s margin (at least 3 due boundaries while stopped), and restart.
    app.stop()
    target_resume_dt = next_due_dt + timedelta(seconds=122)
    last_milestone = 0.0
    while True:
        now_utc = datetime.now(timezone.utc)
        rem = (target_resume_dt - now_utc).total_seconds()
        if rem <= 0:
            break
        mono_now = time.monotonic()
        if mono_now - last_milestone >= 15.0:
            print(f"[T00902] waiting for stopped window past 3 due boundaries (remaining={rem:.1f}s)", flush=True)
            last_milestone = mono_now
        time.sleep(min(1.0, max(0.05, rem)))
    app.start(provider_binary=app.offline_peer)

    # Wait for startup reconciliation to admit and complete the single coalesced scheduled scan job.
    deadline = time.monotonic() + 60
    scheduled_job_id = None
    scheduled_job_completed = False
    while time.monotonic() < deadline:
        st = app.data("GET", "/api/v1/status", client=owner)["scheduler"]
        matched = [
            e for e in st["recent_coalesced"]
            if e["occurrence_id"] == expected_occ_id or e["scheduled_due_at"] == next_due_before
        ]
        if matched:
            scheduled_job_id = matched[0]["job_id"]
            job = app.data("GET", f"/api/v1/jobs/{scheduled_job_id}", client=owner)
            if job["state"] == "completed":
                scheduled_job_completed = True
                break
        time.sleep(0.05)
    restart_observed_dt = datetime.now(timezone.utc)
    assert scheduled_job_id is not None and scheduled_job_completed is True

    status_after = _call(app, owner, save, "t0902-status-after-restart", "GET", "/api/v1/status")
    sched_after = status_after["scheduler"]
    assert sched_after["available"] is True
    assert sched_after["paused"] is False
    assert sched_after["reason"] is None
    startup_entries = [
        e for e in sched_after["recent_coalesced"]
        if e["occurrence_id"] == expected_occ_id
        or e["scheduled_due_at"] == next_due_before
        or (e.get("unchecked_window") and e["unchecked_window"].get("reason") == "service_stopped")
    ]
    assert len(startup_entries) == 1
    coal_entry = startup_entries[0]
    assert coal_entry["occurrence_id"] == expected_occ_id
    assert coal_entry["schedule_key"] == "library"
    assert coal_entry["outcome"] == "triggered"
    assert coal_entry["scheduled_due_at"] == next_due_before
    triggered_dt = datetime.fromisoformat(coal_entry["triggered_at"].replace("Z", "+00:00")).astimezone(timezone.utc)
    expected_missed_from_trigger = int((triggered_dt - next_due_dt).total_seconds() // 60) + 1
    max_possible_missed = int((restart_observed_dt - next_due_dt).total_seconds() // 60) + 1
    observed_missed = coal_entry["missed_due_count"]
    assert 3 <= observed_missed <= max_possible_missed
    assert observed_missed == expected_missed_from_trigger
    assert coal_entry["coalesced_missed_count"] == observed_missed - 1
    assert coal_entry["unchecked_window"]["reason"] == "service_stopped"
    assert coal_entry["unchecked_window"]["first_missed_due_at"] == next_due_before
    assert coal_entry["unchecked_window"]["missed_due_count"] == observed_missed
    assert coal_entry["unchecked_window"]["coalesced_missed_count"] == observed_missed - 1
    startup_windows = [
        w for w in sched_after["unchecked_windows"]
        if w["schedule_key"] == "library"
        and w["reason"] == "service_stopped"
        and w["first_missed_due_at"] == next_due_before
    ]
    assert len(startup_windows) == 1
    assert startup_windows[0]["missed_due_count"] == observed_missed
    assert startup_windows[0]["coalesced_missed_count"] == observed_missed - 1

    sched_job = _call(app, owner, save, "t0902-scheduled-job", "GET", f"/api/v1/jobs/{scheduled_job_id}")
    assert sched_job["result"]["schedule_trigger"]["occurrence_id"] == expected_occ_id
    assert sched_job["result"]["schedule_trigger"]["outcome"] == "triggered"
    assert sched_job["result"]["schedule_trigger"]["scheduled_due_at"] == next_due_before
    assert sched_job["result"]["schedule_trigger"]["missed_due_count"] == observed_missed
    assert sched_job["result"]["schedule_trigger"]["coalesced_missed_count"] == observed_missed - 1
    assert sched_job["result"]["schedule_trigger"]["unchecked_window"]["reason"] == "service_stopped"

    sched_report = _call(app, owner, save, "t0902-scheduled-report", "GET", f"/api/v1/jobs/{scheduled_job_id}/maintenance-report")
    assert sched_report["run_snapshot"]["schedule_trigger"]["occurrence_id"] == expected_occ_id
    assert sched_report["run_snapshot"]["schedule_trigger"]["unchecked_window"]["reason"] == "service_stopped"

    # CLI haeryong status & haeryong scan <job_id> & manual haeryong scan alongside active schedule
    cli_status = app.cli(["status"], client=owner)["data"]
    assert cli_status["scheduler"]["available"] is True
    cli_startup_entries = [
        e for e in cli_status["scheduler"]["recent_coalesced"]
        if e["occurrence_id"] == expected_occ_id
    ]
    assert len(cli_startup_entries) == 1
    assert cli_startup_entries[0]["job_id"] == scheduled_job_id

    cli_sched_job = app.cli(["jobs", "show", scheduled_job_id], client=owner)["data"]
    assert cli_sched_job["result"]["schedule_trigger"]["occurrence_id"] == coal_entry["occurrence_id"]
    cli_sched_report = app.cli(["scan", "report", scheduled_job_id], client=owner)["data"]
    assert cli_sched_report["run_snapshot"]["schedule_trigger"]["unchecked_window"]["reason"] == "service_stopped"

    manual_cli_scan = app.cli(["scan", "--project", project, "--depth", "change-focused", "--source-mode", "pinned"], client=owner)["data"]
    manual_job_id = manual_cli_scan["result"]["job_id"]
    assert manual_job_id != scheduled_job_id
    deadline = time.monotonic() + 60
    while True:
        m_job = app.data("GET", f"/api/v1/jobs/{manual_job_id}", client=owner)
        if m_job["state"] not in {"queued", "running"}:
            assert m_job["state"] == "completed"
            assert "schedule_trigger" not in m_job["result"]
            break
        assert time.monotonic() < deadline
        time.sleep(0.05)
    assert not app.execution_marker.exists()


def test_maintenance_T00903_budget_quota_and_daemon_reconcile(
        binaries, public_receipts, tmp_path):
    save = public_receipts
    runner = Task09ControlledRunner(binaries / "haeryong", tmp_path / "t0903-controlled")
    try:
        runner.set_control(default_phase="hold", kinds={"question": {"phase": "release"}})
        info = runner.start(mode="fresh")
        app, owner = runner.product, runner.owner
        project_a = info["project_id"]
        doc_a = info["document_id"]
        ver_a = info["version_id"]
        project_b = info["second_project_id"]
        doc_b = info["second_document_id"]
        ver_b = info["second_version_id"]

        def commit_maint_config(changes):
            rev = app.data("GET", "/api/v1/configuration", client=owner)["config_revision"]
            plan = _call(
                app, owner, save, "t0903-cfg-plan", "POST", "/api/v1/configuration/plans",
                body={"scope": {"kind": "library"}, "expected_config_revision": rev, "changes": {"maintenance": changes}},
                headers={"Idempotency-Key": operation()},
            )
            return _call(
                app, owner, save, "t0903-cfg-commit", "POST",
                f"/api/v1/configuration/plans/{plan['plan_id']}/commit",
                body={"expected_config_revision": rev, "confirmed": True},
                headers={"Idempotency-Key": plan["plan_id"]},
            )

        def wait_job(job_id, states, timeout=30):
            deadline = time.monotonic() + timeout
            while time.monotonic() < deadline:
                j = app.data("GET", f"/api/v1/jobs/{job_id}", client=owner)
                if j["state"] in states:
                    return j
                time.sleep(0.05)
            raise AssertionError(f"job {job_id} did not reach {states}")

        # --- Case E1: Scheduled + Manual Overlap, Concurrency/Attempt Cap & Independent Owner Ask ---
        commit_maint_config({
            "schedule": {"mode": "interval", "interval_seconds": 60, "timezone": "UTC"},
            "scope": "selected_projects",
            "project_ids": [project_a],
            "depth": "deep_semantic",
            "missed_runs": "coalesce_one",
            "max_concurrent_ai_jobs": 1,
            "max_provider_attempts_per_run": 1,
            "max_run_seconds": 1800,
        })
        st_sched = _call(app, owner, save, "t0903-e1-status", "GET", "/api/v1/status")["scheduler"]
        assert st_sched["available"] is True and st_sched["next_due_at"] is not None

        # Wait for the real scheduler to generate a persisted occurrence and genuine scheduled scan job.
        sched_job_id = None
        deadline = time.monotonic() + 75
        while time.monotonic() < deadline:
            cur_st = app.data("GET", "/api/v1/status", client=owner)["scheduler"]
            for s_entry in cur_st.get("schedules", []):
                if s_entry.get("schedule_key") == "library" and s_entry.get("last_job_id"):
                    sched_job_id = s_entry["last_job_id"]
                    break
            if sched_job_id:
                break
            time.sleep(0.2)
        assert sched_job_id is not None, "scheduler did not trigger scheduled scan job within window"
        sched_job_init = _call(app, owner, save, "t0903-e1-sched-job", "GET", f"/api/v1/jobs/{sched_job_id}")
        assert sched_job_init["result"]["schedule_trigger"]["outcome"] == "triggered"
        assert sched_job_init["result"]["schedule_trigger"]["occurrence_id"]

        # Wait for the scheduled scan's first child attempt to enter Execute and hold the single automatic slot.
        deadline = time.monotonic() + 20
        while time.monotonic() < deadline:
            entered = [e for e in runner.peer_events() if e["phase"] == "entered"]
            if len(entered) >= 1:
                break
            time.sleep(0.05)
        assert len([e for e in runner.peer_events() if e["phase"] == "entered"]) == 1

        # Start a non-equivalent manual scan on project_b while the automatic slot is held by sched_job_id.
        manual_admitted = _call(
            app, owner, save, "t0903-e1-manual-scan", "POST", "/api/v1/scans",
            expected=202,
            body={"project_id": project_b, "document_id": doc_b, "version_id": ver_b, "depth": "deep_semantic"},
            headers={"Idempotency-Key": operation()},
        )
        manual_job_id = manual_admitted["job_id"]
        assert manual_job_id != sched_job_id

        # Disable future schedule ticks now that E1's scheduled scan is active.
        commit_maint_config({"schedule": {"mode": "manual", "interval_seconds": None, "cron": None, "timezone": "UTC"}})

        # Wait until manual_job_id finishes enumeration; verify no second automatic child entered Execute (queued backpressure).
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline:
            mj = app.data("GET", f"/api/v1/jobs/{manual_job_id}", client=owner)
            if mj.get("result", {}).get("enumeration_complete") is True:
                break
            time.sleep(0.05)
        time.sleep(0.2)
        assert len([e for e in runner.peer_events() if e["phase"] == "execute_entry"]) == 1
        assert len([e for e in runner.peer_events() if e["phase"] == "entered"]) == 1

        # Verify explicit owner Ask succeeds in Lane B while Lane A is completely full.
        ask_accepted = _call(
            app, owner, save, "t0903-e1-owner-ask", "POST", f"/api/v1/versions/{ver_a}/questions",
            expected=202,
            body={
                "question": "Does owner Ask complete in Lane B while automatic scan slot is full?",
                "page_path": "index.html",
                "region_id": None,
                "source_selection": {"selections": []},
            },
            headers={"Idempotency-Key": operation()},
        )
        ask_job = wait_job(ask_accepted["job_id"], {"completed", "failed", "paused"})
        assert ask_job["state"] == "completed"

        # Release automatic children; both scans must complete and enforce max_provider_attempts_per_run=1.
        runner.set_control(default_phase="release", kinds={"question": {"phase": "release"}})
        sched_done = wait_job(sched_job_id, {"completed", "failed", "paused"})
        manual_done = wait_job(manual_job_id, {"completed", "failed", "paused"})
        assert sched_done["state"] == "completed"
        assert manual_done["state"] == "completed"
        assert sched_done["result"]["provider_attempts"] == 1
        assert sched_done["result"]["budget_exhausted"] is True
        assert sched_done["result"]["semantic"]["complete"] is False
        assert sched_done["result"]["semantic"]["reason"] == "provider_attempt_budget_exhausted"
        assert manual_done["result"]["provider_attempts"] == 1
        assert manual_done["result"]["budget_exhausted"] is True
        assert manual_done["result"]["semantic"]["complete"] is False
        assert manual_done["result"]["semantic"]["reason"] == "provider_attempt_budget_exhausted"

        # --- Case E2: Expired Login Pause, Positive Reader/Review Usability & Resume ---
        commit_maint_config({"max_provider_attempts_per_run": 4, "max_run_seconds": 1800})
        runner.set_control(default_phase="fail_before_send_auth")
        prov_auth = _call(app, owner, save, "t0903-e2-providers-auth", "GET", "/api/v1/providers")
        assert prov_auth["state"] == "auth_required" and prov_auth["reason"] == "login_required"

        auth_scan = _call(
            app, owner, save, "t0903-e2-auth-scan", "POST", "/api/v1/scans",
            expected=202,
            body={"project_id": project_a, "document_id": doc_a, "version_id": ver_a, "depth": "deep_semantic"},
            headers={"Idempotency-Key": operation()},
        )
        auth_scan_id = auth_scan["job_id"]
        paused_auth = wait_job(auth_scan_id, {"paused", "completed", "failed"})
        assert paused_auth["state"] == "paused" and paused_auth["error"] == "auth_required"
        rep_auth_paused = _call(app, owner, save, "t0903-e2-auth-report", "GET", f"/api/v1/jobs/{auth_scan_id}/maintenance-report")
        assert rep_auth_paused["current"]["provider_attempts"] == 0

        # Positive Reader, Library & Review usability over HTTP and CLI while scan is paused for auth_required.
        docs_http = _call(app, owner, save, "t0903-e2-docs", "GET", "/api/v1/documents")
        assert len(docs_http["items"]) >= 2
        ver_http = _call(app, owner, save, "t0903-e2-ver", "GET", f"/api/v1/versions/{ver_a}")
        assert ver_http["version_id"] == ver_a
        docs_cli = app.cli(["documents", "list"], client=owner)["data"]
        assert len(docs_cli["items"]) >= 2

        rev_put = _call(
            app, owner, save, "t0903-e2-review-put", "PUT", f"/api/v1/versions/{ver_a}/review",
            body={"action": "complete", "state": "reviewed"},
            headers={"Idempotency-Key": operation(), "If-None-Match": "*"},
        )
        assert rev_put["value"]["state"] == "reviewed"
        rev_get = _call(app, owner, save, "t0903-e2-review-get", "GET", f"/api/v1/versions/{ver_a}/review")
        assert rev_get["value"]["state"] == "reviewed"
        rev_cli = app.cli(["review", "show", "--version", ver_a], client=owner)["data"]
        assert rev_cli["value"]["state"] == "reviewed"

        # Switch control to release and resume via retry.
        runner.set_control(default_phase="release")
        _call(
            app, owner, save, "t0903-e2-resume", "POST", f"/api/v1/jobs/{auth_scan_id}/resume",
            body={"decision": "retry", "expected_attempt_generation": paused_auth["attempt_generation"]},
            headers={"Idempotency-Key": operation(), "If-Match": paused_auth["etag"]},
        )
        resumed_done = wait_job(auth_scan_id, {"completed", "failed", "paused"})
        assert resumed_done["state"] == "completed"

        # --- Case E3: Unknown Usage, Quota Exhaustion & Deadline cancel_confirmed Incomplete Coverage ---
        prov_unk = _call(app, owner, save, "t0903-e3-providers-quota", "GET", "/api/v1/providers")
        assert prov_unk["state"] == "quota_unavailable"
        assert prov_unk["reason"] == "quota_unknown"
        assert prov_unk["ordinary_usage_allowed"] is None
        rep_done = _call(app, owner, save, "t0903-e3-report-usage", "GET", f"/api/v1/jobs/{auth_scan_id}/maintenance-report")
        assert rep_done["current"]["usage"] is None
        assert rep_done["snapshot_basis"]["metric_known"]["usage"] is False

        runner.set_control(default_phase="fail_after_send_quota")
        quota_scan = _call(
            app, owner, save, "t0903-e3-quota-scan", "POST", "/api/v1/scans",
            expected=202,
            body={"project_id": project_b, "document_id": doc_b, "version_id": ver_b, "depth": "deep_semantic"},
            headers={"Idempotency-Key": operation()},
        )
        quota_done = wait_job(quota_scan["job_id"], {"completed", "failed", "paused"})
        assert quota_done["state"] == "completed"
        assert quota_done["result"]["semantic"]["complete"] is False
        assert quota_done["result"]["semantic"]["reason"] == "quota_exhausted"

        commit_maint_config({"max_provider_attempts_per_run": 10, "max_run_seconds": 1})
        runner.set_control(default_phase="hold_cancel_confirmed")
        dl_scan = _call(
            app, owner, save, "t0903-e3-deadline-scan", "POST", "/api/v1/scans",
            expected=202,
            body={"project_id": project_a, "document_id": doc_a, "version_id": ver_a, "depth": "deep_semantic"},
            headers={"Idempotency-Key": operation()},
        )
        dl_done = wait_job(dl_scan["job_id"], {"completed", "failed"}, timeout=20)
        assert dl_done["state"] == "completed"
        assert dl_done["result"]["budget_exhausted"] is True
        assert dl_done["result"]["semantic"]["complete"] is False
        assert dl_done["result"]["semantic"]["reason"] == "run_budget_exhausted"

        rev_b = _call(
            app, owner, save, "t0903-e3-review-b", "PUT", f"/api/v1/versions/{ver_b}/review",
            body={"action": "complete", "state": "reviewed"},
            headers={"Idempotency-Key": operation(), "If-None-Match": "*"},
        )
        assert rev_b["value"]["state"] == "reviewed"

        # --- Case E4: Real Runner SIGKILL Restart & Public reconcile_only Without Execute ---
        commit_maint_config({"max_provider_attempts_per_run": 10, "max_run_seconds": 1800})
        runner.set_control(default_phase="hold_unknown", reconcile_state="outcome_unknown")
        events_before_e4 = len(runner.peer_events())
        kill_scan = _call(
            app, owner, save, "t0903-e4-kill-scan", "POST", "/api/v1/scans",
            expected=202,
            body={"project_id": project_b, "document_id": doc_b, "version_id": ver_b, "depth": "deep_semantic"},
            headers={"Idempotency-Key": operation()},
        )
        kill_scan_id = kill_scan["job_id"]
        active_child_id = None
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline:
            new_entered = [e for e in runner.peer_events()[events_before_e4:] if e["phase"] == "entered"]
            if len(new_entered) >= 1:
                active_child_id = new_entered[0]["job_id"]
                break
            time.sleep(0.02)
        assert active_child_id is not None
        commit_maint_config({"max_provider_attempts_per_run": 10, "max_run_seconds": 2})

        # (a) Assert the sent child is still actively running and parent report is unexhausted immediately before SIGKILL.
        child_before_kill = _call(app, owner, save, "t0903-e4-child-before-kill", "GET", f"/api/v1/jobs/{active_child_id}")
        scan_before_kill = _call(app, owner, save, "t0903-e4-scan-before-kill", "GET", f"/api/v1/jobs/{kill_scan_id}")
        rep_before_kill = _call(app, owner, save, "t0903-e4-report-before-kill", "GET", f"/api/v1/jobs/{kill_scan_id}/maintenance-report")
        assert child_before_kill["state"] == "running"
        assert child_before_kill["cancel_requested"] is False
        assert child_before_kill["attempt_generation"] >= 1
        assert child_before_kill["provider_attempts"]["latest_state"] == "running"
        assert scan_before_kill["state"] == "running"
        assert scan_before_kill["result"].get("budget_exhausted", False) is False
        assert rep_before_kill["current"]["provider_attempts"] >= 1
        assert rep_before_kill["run_snapshot"].get("budget_exhausted", False) is False

        exec_entries_before_kill = sum(1 for e in runner.peer_events() if e["phase"] == "execute_entry")
        entered_before_kill = sum(1 for e in runner.peer_events() if e["phase"] == "entered")
        prior_ready_pid = info["pid"]
        assert (runner.run_dir / "ready.json").exists()

        # Kill the runner in-flight while active_child_id is still running.
        runner.stop(kill=True)
        # Keep ready.json in place so the restarted launcher verifies prior_ready_pid is dead.
        assert json.loads((runner.run_dir / "ready.json").read_text(encoding="utf-8"))["pid"] == prior_ready_pid
        # Cross the 2s max_run_seconds boundary while the daemon is dead before restart.
        time.sleep(2.2)

        restarted_info = runner.start(mode="restart")
        assert restarted_info["pid"] != prior_ready_pid
        assert restarted_info["endpoint"] == info["endpoint"]
        assert restarted_info["profile_id"] == info["profile_id"]
        assert restarted_info["library_id"] == info["library_id"]
        assert restarted_info["instance_id"] != info["instance_id"]
        app, owner = runner.product, runner.owner

        paused_kill = wait_job(kill_scan_id, {"paused"}, timeout=20)
        assert paused_kill["state"] == "paused"
        assert paused_kill["error"] == "outcome_unknown"
        assert paused_kill["result"]["budget_exhausted"] is True

        child_after_restart = _call(app, owner, save, "t0903-e4-child-after-restart", "GET", f"/api/v1/jobs/{active_child_id}")
        assert child_after_restart["state"] == "paused"
        assert child_after_restart["error"] == "outcome_unknown"
        assert child_after_restart["attempt_generation"] > child_before_kill["attempt_generation"]
        assert child_after_restart["provider_attempts"]["unknown"] == 1
        assert child_after_restart["provider_attempts"]["latest_state"] == "outcome_unknown"
        assert sum(1 for e in runner.peer_events() if e["phase"] == "execute_entry") == exec_entries_before_kill
        assert sum(1 for e in runner.peer_events() if e["phase"] == "entered") == entered_before_kill

        # Switch reconcile_state to cancelled and invoke public reconcile_only.
        runner.set_control(default_phase="hold_unknown", reconcile_state="cancelled")
        reconcile_events_before = len([e for e in runner.peer_events() if e["phase"] == "reconcile"])
        _call(
            app, owner, save, "t0903-e4-reconcile-only", "POST", f"/api/v1/jobs/{kill_scan_id}/resume",
            body={"decision": "reconcile_only", "expected_attempt_generation": paused_kill["attempt_generation"]},
            headers={"Idempotency-Key": operation(), "If-Match": paused_kill["etag"]},
        )
        settled_kill = wait_job(kill_scan_id, {"completed", "failed"}, timeout=20)
        assert settled_kill["state"] == "completed"
        assert settled_kill["result"]["budget_exhausted"] is True
        assert settled_kill["result"]["semantic"]["complete"] is False
        assert settled_kill["result"]["semantic"]["reason"] == "run_budget_exhausted"
        child_reconciled = _call(app, owner, save, "t0903-e4-child-reconciled", "GET", f"/api/v1/jobs/{active_child_id}")
        assert child_reconciled["state"] == "cancelled"
        assert child_reconciled["attempt_generation"] == child_after_restart["attempt_generation"]
        assert child_reconciled["provider_attempts"]["unknown"] == 0
        assert child_reconciled["provider_attempts"]["latest_state"] == "cancelled"
        assert sum(1 for e in runner.peer_events() if e["phase"] == "execute_entry") == exec_entries_before_kill
        assert sum(1 for e in runner.peer_events() if e["phase"] == "entered") == entered_before_kill

        reconcile_events = [e for e in runner.peer_events() if e["phase"] == "reconcile"]
        assert len(reconcile_events) > reconcile_events_before
        for rev_ev in reconcile_events[reconcile_events_before:]:
            assert rev_ev.get("output_allowed") is False, f"expected output_allowed=False on exhausted scan reconcile, got {rev_ev}"

        drain = runner.stop(kill=False)
        assert drain["native_model_calls"] == 0 and drain["active"] == 0
    finally:
        runner.close()


def test_maintenance_T00904_restrictions_during_running_jobs(
        binaries, public_receipts, tmp_path):
    from tests.contracts import contract as c

    save = public_receipts
    runner = Task09ControlledRunner(binaries / "haeryong", tmp_path / "t0904-controlled")
    restored_app = None
    try:
        runner.set_control(default_phase="release", output="topic_and_gap")
        info = runner.start(mode="fresh")
        app, owner = runner.product, runner.owner
        project_a = info["project_id"]
        doc_a = info["document_id"]
        ver_a = info["version_id"]
        project_b = info["second_project_id"]
        doc_b = info["second_document_id"]
        ver_b = info["second_version_id"]

        def commit_library_maint(changes):
            rev = app.data("GET", "/api/v1/configuration", client=owner)["config_revision"]
            plan = _call(
                app, owner, save, "t0904-lib-cfg-plan", "POST", "/api/v1/configuration/plans",
                body={"scope": {"kind": "library"}, "expected_config_revision": rev, "changes": {"maintenance": changes}},
                headers={"Idempotency-Key": operation()},
            )
            return _call(
                app, owner, save, "t0904-lib-cfg-commit", "POST",
                f"/api/v1/configuration/plans/{plan['plan_id']}/commit",
                body={"expected_config_revision": rev, "confirmed": True},
                headers={"Idempotency-Key": plan["plan_id"]},
            )

        def commit_project_maint(proj_id, maint_changes):
            rev = app.data("GET", "/api/v1/configuration", client=owner)["config_revision"]
            plan = _call(
                app, owner, save, "t0904-proj-cfg-plan", "POST", "/api/v1/configuration/plans",
                body={
                    "scope": {"kind": "project", "project_id": proj_id},
                    "expected_config_revision": rev,
                    "changes": {"maintenance": maint_changes},
                },
                headers={"Idempotency-Key": operation()},
            )
            return _call(
                app, owner, save, "t0904-proj-cfg-commit", "POST",
                f"/api/v1/configuration/plans/{plan['plan_id']}/commit",
                body={"expected_config_revision": rev, "confirmed": True},
                headers={"Idempotency-Key": plan["plan_id"]},
            )

        def wait_job(job_id, states, timeout=35):
            deadline = time.monotonic() + timeout
            while time.monotonic() < deadline:
                j = app.data("GET", f"/api/v1/jobs/{job_id}", client=owner)
                if j["state"] in states:
                    return j
                time.sleep(0.05)
            raise AssertionError(f"job {job_id} did not reach {states}")

        def collect_findings(job_id, label):
            rows, cursor, page_idx = [], None, 0
            while True:
                route = f"/api/v1/jobs/{job_id}/findings" + (f"?{urlencode({'cursor': cursor})}" if cursor else "")
                page = _call(app, owner, save, f"{label}-{page_idx}", "GET", route)
                c.validate("finding_page", page)
                rows.extend(page["items"])
                cursor = page["next_cursor"]
                page_idx += 1
                if cursor is None:
                    break
            return rows

        # --- Case E1: Scheduled Multi-Project Scan In-Flight Policy Narrowing (auto->propose, draft->propose), Re-Expansion Fence, Explicit Owner Admission & Contract Schema Validation ---
        proj_c = _call(
            app, owner, save, "t0904-e1-register-proj-c", "POST", "/api/v1/projects",
            expected=201,
            body={"name": "Task 09-04 Third Project"},
            headers={"Idempotency-Key": operation()},
        )["project_id"]

        entered_before_e1 = sum(1 for e in runner.peer_events() if e["phase"] == "entered")
        runner.set_control(default_phase="hold", output="topic_and_gap")
        commit_library_maint({
            "schedule": {"mode": "interval", "interval_seconds": 60, "timezone": "UTC"},
            "scope": "selected_projects",
            "project_ids": [project_a, project_b],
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
        })
        scan_e1_id = None
        deadline = time.monotonic() + 75
        while time.monotonic() < deadline:
            cur_st = app.data("GET", "/api/v1/status", client=owner)["scheduler"]
            for s_entry in cur_st.get("schedules", []):
                if s_entry.get("schedule_key") == "library" and s_entry.get("last_job_id"):
                    scan_e1_id = s_entry["last_job_id"]
                    break
            if scan_e1_id:
                break
            time.sleep(0.2)
        assert scan_e1_id is not None, "scheduler did not trigger E1 scheduled scan job within window"
        deadline = time.monotonic() + 20
        while time.monotonic() < deadline:
            if sum(1 for e in runner.peer_events() if e["phase"] == "entered") > entered_before_e1:
                break
            time.sleep(0.05)
        assert sum(1 for e in runner.peer_events() if e["phase"] == "entered") > entered_before_e1

        # Disable future schedule ticks while E1's scheduled scan is active, narrow Project A to topic_assignment=propose and content_generation=propose
        # while keeping Project B at auto/draft, and add project_c to library maintenance.project_ids (captured roster must stay [project_a, project_b]).
        commit_library_maint({
            "schedule": {"mode": "manual", "interval_seconds": None, "cron": None, "timezone": "UTC"},
            "project_ids": [project_a, project_b, proj_c],
        })
        commit_project_maint(project_a, {
            "auto_apply": {"topic_assignment": "propose"},
            "content_generation": "propose",
        })

        runner.set_control(default_phase="release", output="topic_and_gap")
        done_e1 = wait_job(scan_e1_id, {"completed", "failed", "paused"}, timeout=45)
        assert done_e1["state"] == "completed"

        # Validate wire shapes against tests/contracts/schema.json!
        c.validate("scan_report", done_e1["result"])
        rep_e1 = _call(app, owner, save, "t0904-e1-maint-report", "GET", f"/api/v1/jobs/{scan_e1_id}/maintenance-report")
        c.validate("maintenance_report", rep_e1)
        assert set(done_e1["result"]["requested_scope"]["project_ids"]) == {project_a, project_b}
        audit_e1 = done_e1["result"].get("policy_audit")
        assert audit_e1 is not None
        assert audit_e1["captured_config_revision"] < audit_e1["last_evaluated_config_revision"]
        assert audit_e1["project_modes"][project_a]["content_generation"] == "propose"
        assert audit_e1["project_modes"][project_a]["auto_apply"]["topic_assignment"] == "propose"
        assert audit_e1["project_modes"][project_b]["content_generation"] == "draft"
        assert audit_e1["project_modes"][project_b]["auto_apply"]["topic_assignment"] == "auto"
        assert len(audit_e1.get("observations", [])) >= 1

        findings_e1 = collect_findings(scan_e1_id, "t0904-e1-findings")
        f_a_topics = [f for f in findings_e1 if f["project_id"] == project_a and f["kind"] == "topic_assignment"]
        f_a_gaps = [f for f in findings_e1 if f["project_id"] == project_a and f["kind"] == "new_version_proposal"]
        f_b_topics = [f for f in findings_e1 if f["project_id"] == project_b and f["kind"] == "topic_assignment"]
        f_b_gaps = [f for f in findings_e1 if f["project_id"] == project_b and f["kind"] == "new_version_proposal"]
        assert f_a_topics and all(f["status"] == "proposed" for f in f_a_topics)
        assert f_a_gaps and all(f["status"] == "proposed" for f in f_a_gaps)
        assert f_b_topics and all(f["status"] == "applied" for f in f_b_topics)
        assert f_b_gaps and any(f["status"] == "applied" for f in f_b_gaps)

        drafts_e1_before = _call(app, owner, save, "t0904-e1-drafts-before-reexpand", "GET", f"/api/v1/drafts?scan_job_id={scan_e1_id}")["items"]
        assert any(d["project_id"] == project_b and d["generation_link"]["admission_kind"] == "scan_policy" for d in drafts_e1_before)
        assert not any(d["project_id"] == project_a for d in drafts_e1_before)

        # Re-expand Project A back to topic_assignment=auto and content_generation=draft:
        # previously evaluated pending proposals on Project A must stay proposed (fenced against automatic admission),
        # while explicit owner draft creation on f_a_gaps[0] succeeds!
        commit_project_maint(project_a, {
            "auto_apply": {"topic_assignment": "auto"},
            "content_generation": "draft",
        })
        findings_after_reexpand = collect_findings(scan_e1_id, "t0904-e1-findings-after-reexpand")
        f_a_gap0 = next(f for f in findings_after_reexpand if f["finding_id"] == f_a_gaps[0]["finding_id"])
        assert f_a_gap0["status"] == "proposed" and f_a_gap0["revision"] == 1
        owner_gen = _call(
            app, owner, save, "t0904-e1-owner-admit-draft", "POST", "/api/v1/generations",
            expected=202,
            body={
                "project_id": project_a,
                "document_id": doc_a,
                "base_version_id": ver_a,
                "intent": "draft",
                "prompt": "Explicit owner draft creation on fenced pending proposal.",
                "source_selection": {"selections": []},
                "finding_id": f_a_gap0["finding_id"],
                "expected_finding_revision": f_a_gap0["revision"],
            },
            headers={"Idempotency-Key": operation()},
        )
        wait_job(owner_gen["job_id"], {"completed", "failed", "paused"}, timeout=30)
        drafts_e1_after = _call(app, owner, save, "t0904-e1-drafts-after-owner", "GET", f"/api/v1/drafts?scan_job_id={scan_e1_id}")["items"]
        assert any(d["project_id"] == project_a and d["generation_link"]["admission_kind"] == "owner_selected" for d in drafts_e1_after)

        # --- Case E2: Owner Review & Rejected Same-Evidence Suppression (M04) + Target Document Trash & Process Restart (T-009-04-03 / M05) ---
        rev_a_put = _call(
            app, owner, save, "t0904-e2-review-a", "PUT", f"/api/v1/versions/{ver_a}/review",
            body={"action": "complete", "state": "reviewed"},
            headers={"Idempotency-Key": operation(), "If-None-Match": "*"},
        )
        assert rev_a_put["value"]["state"] == "reviewed"

        f_a_top0 = next(f for f in findings_after_reexpand if f["finding_id"] == f_a_topics[0]["finding_id"])
        rej_res = _call(
            app, owner, save, "t0904-e2-reject-topic", "POST", f"/api/v1/findings/{f_a_top0['finding_id']}/decisions",
            body={"decision": "reject"},
            headers={"Idempotency-Key": operation(), "If-Match": f_a_top0["etag"]},
        )
        assert rej_res["finding"]["status"] == "rejected"
        assert rej_res["finding"]["owner_decision"]["action"] == "reject"

        # Start a new scan on [project_a, project_b] while holding provider execution, then move doc_b to Trash in-flight!
        commit_project_maint(project_a, {
            "auto_apply": {"topic_assignment": "auto"},
            "content_generation": "propose",
        })
        commit_project_maint(project_b, {
            "auto_apply": {"topic_assignment": "auto"},
            "content_generation": "propose",
        })
        entered_before_e2 = sum(1 for e in runner.peer_events() if e["phase"] == "entered")
        runner.set_control(default_phase="hold", output="topic_and_gap")
        scan_e2 = _call(
            app, owner, save, "t0904-e2-start-scan", "POST", "/api/v1/scans",
            expected=202,
            body={"scope": "selected_projects", "project_ids": [project_a, project_b], "depth": "deep_semantic"},
            headers={"Idempotency-Key": operation()},
        )
        scan_e2_id = scan_e2["job_id"]
        deadline = time.monotonic() + 20
        while time.monotonic() < deadline:
            if sum(1 for e in runner.peer_events() if e["phase"] == "entered") > entered_before_e2:
                break
            time.sleep(0.05)
        assert sum(1 for e in runner.peer_events() if e["phase"] == "entered") > entered_before_e2

        # Move doc_b to Trash while scan_e2 is actively running, then release and wait for scan_e2 to complete!
        _transition(app, owner, doc_b, "trash")
        runner.set_control(default_phase="release", output="topic_and_gap")
        done_e2 = wait_job(scan_e2_id, {"completed", "failed", "paused"}, timeout=40)
        assert done_e2["state"] == "completed"

        # Verify doc_b stayed in Trash (not revived!), no active overlays were applied on trashed doc_b,
        # the rejected same-evidence topic on ver_a stayed suppressed (not auto-applied!), and owner Review on ver_a survived!
        _call(app, owner, save, "t0904-e2-doc-b-hidden", "GET", f"/api/v1/documents/{doc_b}", expected=404)
        trash_list = _call(app, owner, save, "t0904-e2-trash-list", "GET", "/api/v1/trash")
        assert any(r["document_id"] == doc_b for r in trash_list["items"])
        findings_e2 = collect_findings(scan_e2_id, "t0904-e2-findings")
        assert not any(f.get("document_id") == doc_b for f in findings_e2), "trashed target must be excluded from visible scan findings"
        f_a_topics_e2 = [f for f in findings_e2 if f["project_id"] == project_a and f["kind"] == "topic_assignment"]
        rejected_key = (
            f_a_top0["version_id"],
            f_a_top0["page_path"],
            f_a_top0["region_id"],
            f_a_top0["evidence_fingerprint"],
        )
        rejected_e2 = [
            f for f in f_a_topics_e2
            if (f["version_id"], f["page_path"], f["region_id"], f["evidence_fingerprint"]) == rejected_key
        ]
        unrejected_e2 = [
            f for f in f_a_topics_e2
            if (f["version_id"], f["page_path"], f["region_id"], f["evidence_fingerprint"]) != rejected_key
        ]
        assert len(rejected_e2) == 1
        assert rejected_e2[0]["status"] == "rejected"
        assert rejected_e2[0]["reason"] == "owner_decision_suppressed"
        assert rejected_e2[0]["owner_decision"] == {"action": "reject", "revision": 1}
        assert unrejected_e2 and all(f["status"] == "applied" for f in unrejected_e2)
        rev_a_check = _call(app, owner, save, "t0904-e2-review-a-check", "GET", f"/api/v1/versions/{ver_a}/review")
        assert rev_a_check["value"]["state"] == "reviewed"

        # --- Case E3: Active Unfenced Scheduled Scan Cancellation, Replay, Restart & Status-Only Reconciliation (SC-T04-HANDOFF) ---
        entered_before_e3 = sum(1 for e in runner.peer_events() if e["phase"] == "entered")
        runner.set_control(default_phase="hold_unknown", output="topic_and_gap", reconcile_state="cancelled")
        commit_library_maint({
            "schedule": {"mode": "interval", "interval_seconds": 60, "timezone": "UTC"},
            "scope": "selected_projects",
            "project_ids": [project_a],
            "depth": "deep_semantic",
            "max_concurrent_ai_jobs": 1,
            "max_provider_attempts_per_run": 10,
            "max_run_seconds": 1800,
        })
        sched_e3_id = None
        deadline = time.monotonic() + 75
        while time.monotonic() < deadline:
            cur_st = app.data("GET", "/api/v1/status", client=owner)["scheduler"]
            for s_entry in cur_st.get("schedules", []):
                if s_entry.get("schedule_key") == "library" and s_entry.get("last_job_id"):
                    cand_id = s_entry["last_job_id"]
                    if cand_id not in {scan_e1_id, scan_e2_id}:
                        sched_e3_id = cand_id
                        break
            if sched_e3_id:
                break
            time.sleep(0.2)
        assert sched_e3_id is not None
        commit_library_maint({"schedule": {"mode": "manual", "interval_seconds": None, "cron": None, "timezone": "UTC"}})

        deadline = time.monotonic() + 20
        while time.monotonic() < deadline:
            if sum(1 for e in runner.peer_events() if e["phase"] == "entered") > entered_before_e3:
                break
            time.sleep(0.05)
        assert sum(1 for e in runner.peer_events() if e["phase"] == "entered") > entered_before_e3

        op_cancel_e3 = operation()
        cancel_resp = _call(
            app, owner, save, "t0904-e3-cancel", "POST", f"/api/v1/jobs/{sched_e3_id}/cancel",
            body={},
            headers={"Idempotency-Key": op_cancel_e3},
        )
        replay_resp = _call(
            app, owner, save, "t0904-e3-cancel-replay", "POST", f"/api/v1/jobs/{sched_e3_id}/cancel",
            body={},
            headers={"Idempotency-Key": op_cancel_e3},
        )
        assert replay_resp["job_id"] == cancel_resp["job_id"]
        op_readback = _call(app, owner, save, "t0904-e3-cancel-op", "GET", f"/api/v1/operations/{op_cancel_e3}")
        assert op_readback["operation_id"] == op_cancel_e3

        paused_e3 = wait_job(sched_e3_id, {"paused"}, timeout=25)
        assert paused_e3["state"] == "paused" and paused_e3["error"] == "outcome_unknown"
        assert paused_e3["result"].get("budget_exhausted", False) is False
        assert paused_e3["result"]["semantic"]["reason"] == "cancelled"

        # Restart daemon while stop-fenced scheduled scan is paused on outcome_unknown, then settle via reconcile_only!
        runner.stop(kill=False)
        runner.start(mode="restart")
        app, owner = runner.product, runner.owner
        wait_job(sched_e3_id, {"paused"}, timeout=25)
        paused_after_restart = _call(app, owner, save, "t0904-e3-after-restart", "GET", f"/api/v1/jobs/{sched_e3_id}")
        assert paused_after_restart["state"] == "paused" and paused_after_restart["error"] == "outcome_unknown"
        _call(
            app, owner, save, "t0904-e3-reconcile-only", "POST", f"/api/v1/jobs/{sched_e3_id}/resume",
            body={"decision": "reconcile_only", "expected_attempt_generation": paused_after_restart["attempt_generation"]},
            headers={"Idempotency-Key": operation(), "If-Match": paused_after_restart["etag"]},
        )
        done_e3 = wait_job(sched_e3_id, {"cancelled", "completed", "failed"}, timeout=25)
        assert done_e3["state"] == "cancelled"
        assert done_e3["result"].get("budget_exhausted", False) is False
        assert done_e3["result"]["semantic"]["reason"] == "cancelled"
        c.validate("scan_report", done_e3["result"])

        # --- Case E4: Host-Local Backup, Protected Offline Restore & Recovery Review (X13) ---
        from .test_copies import copy_cli

        before_caps = _call(app, owner, save, "t0904-e4-caps-before", "GET", "/api/v1/capabilities")
        backup_dest = tmp_path / "t0904-backups"
        backup_op = operation()
        backup_args = ["backup", "create", "--destination", str(backup_dest), "--operation-id", backup_op]
        backup_accepted = copy_cli(app, owner, backup_args)["data"]["result"]
        backup_job = wait_job(backup_accepted["job_id"], {"completed", "failed"}, timeout=60)
        assert backup_job["state"] == "completed"
        assert copy_cli(app, owner, backup_args)["data"]["result"] == backup_accepted
        backup_set_dir = backup_dest / backup_accepted["set_id"]
        assert backup_set_dir.is_dir()
        assert app.cli(["backup", "verify", "--input", str(backup_set_dir)])["data"]["valid"]

        drain = runner.stop(kill=False)
        assert drain["native_model_calls"] == 0 and drain["active"] == 0

        r_plan = app.cli(["restore", "plan", "--input", str(backup_set_dir)])["data"]
        r_result = app.cli(["restore", "apply", r_plan["plan_id"], "--confirm"])["data"]
        assert app.cli(["restore", "apply", r_plan["plan_id"], "--confirm"])["data"] == r_result
        assert r_result["library_id"] == before_caps["library_id"]

        runner.start(mode="restart")
        app = runner.product
        assert app.request("GET", "/api/v1/capabilities", client=owner)[0] == 401
        fresh = app.owner("restored owner session")

        after_caps = _call(app, fresh, save, "t0904-e4-caps-after-restore", "GET", "/api/v1/capabilities")
        assert after_caps["runtime_generation"] != before_caps["runtime_generation"]
        assert after_caps["stream_epoch"] != before_caps["stream_epoch"]
        rev_after_restore = _call(app, fresh, save, "t0904-e4-review-after-restore", "GET", f"/api/v1/versions/{ver_a}/review")
        assert rev_after_restore["value"]["state"] == "reviewed"

        st_held = _call(app, fresh, save, "t0904-e4-status-held", "GET", "/api/v1/status")
        assert st_held["scheduler"]["paused"] is True
        assert st_held["scheduler"]["reason"] == "recovery_hold_pending_review"

        configuration = _call(app, fresh, save, "t0904-e4-config-held", "GET", "/api/v1/configuration")
        choices = tmp_path / "t0904-review.json"
        choices.write_text(
            json.dumps({
                "configuration": configuration["configuration"],
                "expected_config_revision": configuration["config_revision"],
                "resume_cleanup_job_ids": [],
            }),
            encoding="utf-8",
        )
        runner.stop(kill=False)
        preview = copy_cli(app, fresh, ["restore", "review"])["data"]
        save("t0904-e4-restore-review-preview", preview)
        assert preview["state"] == "pending_review"
        reviewed = copy_cli(app, fresh, ["restore", "review", "--choices", str(choices), "--confirm"])["data"]
        save("t0904-e4-restore-review-confirmed", reviewed)
        assert reviewed["state"] == "reviewed"

        runner.start(mode="restart")
        app = runner.product
        caps_reviewed = _call(app, fresh, save, "t0904-e4-caps-after-review", "GET", "/api/v1/capabilities")
        assert caps_reviewed["runtime_generation"] == after_caps["runtime_generation"]
        st_reviewed = _call(app, fresh, save, "t0904-e4-status-reviewed", "GET", "/api/v1/status")
        assert st_reviewed["scheduler"]["paused"] is False
        assert st_reviewed["scheduler"]["reason"] is None
        rev_restored = _call(app, fresh, save, "t0904-e4-review-restored", "GET", f"/api/v1/versions/{ver_a}/review")
        assert rev_restored["value"]["state"] == "reviewed"
        final_drain = runner.stop(kill=False)
        assert final_drain["native_model_calls"] == 0 and final_drain["active"] == 0
    finally:
        if restored_app is not None:
            restored_app.close()
        runner.close()


def test_maintenance_T00905_public_retention_status_eligibility_audit_cli_and_guards(
        maintenance_product, public_receipts, tmp_path):
    """TASK-009-05 public HTTP & CLI retention contract proof.

    Verifies owner-only GET/HEAD status/eligibility/audit, workflow-token 403
    denial and Haeryong-Passive-Read: 1 non-touch on /api/v1/retention/*,
    mandatory Idempotency-Key (HTTP 428) and canonical response contract on
    POST /api/v1/retention/reconcile-clock, closed query rejection, CLI
    retention subcommands, finite-disabled zero-sweep guard, positive timed
    Trash purge, positive two-backup retirement on an ownership-enforcing local
    directory while preserving the sole verified fallback backup, real produced
    completed_job_detail and diagnostic_data trimming with retained receipts,
    idle enabled zero-sweep boundedness, protected-tree indefinite_protected
    reporting, and protected post-restore hold truth.
    """
    from pathlib import Path
    import shutil
    import tempfile
    from tests.contracts import contract as c
    from .test_copies import copy_cli

    app, save = maintenance_product, public_receipts
    owner = app.owner("T00905 retention owner")
    caps = _call(app, owner, save, "t0905-caps", "GET", "/api/v1/capabilities")
    project = caps["unfiled_project_id"]

    # Choose an ownership-enforcing local scratch directory for positive backup
    # custody checks even when pytest tmp_path sits on a noowners external volume.
    priv_root = None
    if Path("/private/tmp").is_dir():
        priv_root = Path(tempfile.mkdtemp(prefix="haeryong-t05-e2e-priv-", dir="/private/tmp"))
        priv_root.chmod(0o700)
        backup_dest = priv_root / "t0905-backups"
    else:
        backup_dest = tmp_path / "t0905-backups"
    backup_dest.mkdir(mode=0o700, exist_ok=True)

    try:
        # 1. Status exposes retention section + HEAD supported on status/eligibility/audit
        st = _call(app, owner, save, "t0905-status-initial", "GET", "/api/v1/status")
        assert "retention" in st
        c.validate("status_retention", st["retention"])
        assert st["retention"]["available"] is True
        assert st["retention"]["auto_purge_enabled"] is False
        assert st["retention"]["paused"] is False
        for route in ("/api/v1/status", "/api/v1/retention/eligibility", "/api/v1/retention/audit"):
            head_status, _, _ = app.request("HEAD", route, client=owner)
            assert head_status == 200, f"HEAD {route} returned {head_status}"

        # Unauthenticated calls return 401 on all /api/v1/retention/* endpoints
        for method, route in (
            ("GET", "/api/v1/retention/eligibility"),
            ("GET", "/api/v1/retention/audit"),
            ("POST", "/api/v1/retention/reconcile-clock"),
        ):
            assert app.request(method, route)[0] == 401

        # Workflow-token denial (HTTP 403) on all /api/v1/retention/* routes via public auth grant CLI
        wf_input = tmp_path / "t0905-workflow-grant.json"
        wf_input.write_text(
            json.dumps({
                "workflow": "generation",
                "project_id": project,
                "provider_id": "codex",
                "source_selection": {},
            }),
            encoding="utf-8",
        )
        wf_created = copy_cli(
            app,
            owner,
            ["auth", "grant", "create", "--input", str(wf_input), "--operation-id", operation()],
        )["data"]
        wf_cred = json.loads(Path(wf_created["credential_path"]).read_text(encoding="utf-8"))
        wf_client = {"token": wf_cred["token"]}
        assert app.request("GET", "/api/v1/retention/eligibility", client=wf_client)[0] == 403
        assert app.request("GET", "/api/v1/retention/audit", client=wf_client)[0] == 403
        assert app.request(
            "POST",
            "/api/v1/retention/reconcile-clock",
            client=wf_client,
            headers={"Idempotency-Key": operation()},
            body={"expected_config_revision": 1, "confirmed": True},
        )[0] == 403

        # Haeryong-Passive-Read: 1 on retention GET endpoints does not touch session last_seen_at
        sess_before = _call(app, owner, save, "t0905-session-before-passive", "GET", "/api/v1/session")
        time.sleep(1.1)
        p_elig_st, _, _ = app.request(
            "GET", "/api/v1/retention/eligibility", client=owner, headers={"Haeryong-Passive-Read": "1"}
        )
        p_audit_st, _, _ = app.request(
            "GET", "/api/v1/retention/audit", client=owner, headers={"Haeryong-Passive-Read": "1"}
        )
        assert p_elig_st == 200 and p_audit_st == 200
        sess_after_passive = _call(
            app, owner, save, "t0905-session-after-passive", "GET", "/api/v1/session",
            headers={"Haeryong-Passive-Read": "1"},
        )
        assert sess_after_passive["last_seen_at"] == sess_before["last_seen_at"]

        # Closed query rejection on eligibility and audit
        assert app.request("GET", "/api/v1/retention/eligibility?extra=1", client=owner)[0] == 400
        assert app.request("GET", "/api/v1/retention/audit?unknown=1", client=owner)[0] == 400
        assert app.request("GET", "/api/v1/retention/audit?limit=0", client=owner)[0] == 400

        # 2. Eligibility exposes all 4 categories + all 4 protected tree classes as indefinite_protected
        elig = _call(app, owner, save, "t0905-eligibility-initial", "GET", "/api/v1/retention/eligibility")
        cat_names = [row["category"] for row in elig["categories"]]
        assert cat_names == ["trash", "backups", "completed_job_detail", "diagnostic_data"]
        assert all(row["authorized"] is False for row in elig["categories"])
        assert elig["protected_trees"]["policy"] == "indefinite_protected"
        tree_classes = [cls["class"] for cls in elig["protected_trees"]["classes"]]
        assert tree_classes == [
            "open_or_conflicted_authoring_roots",
            "unresolved_install_journals",
            "retained_displaced_trees",
            "restore_prior_trees",
        ]

        # 3. Audit endpoint validates schema and CLI retention status/eligibility/audit work
        audit = _call(app, owner, save, "t0905-audit-initial", "GET", "/api/v1/retention/audit?limit=10")
        c.validate("retention_audit_page", audit)

        cli_status = app.cli(["retention", "status"], client=owner)["data"]
        assert cli_status["available"] is True and cli_status["auto_purge_enabled"] is False
        cli_elig = app.cli(["retention", "eligibility"], client=owner)["data"]
        assert [row["category"] for row in cli_elig["categories"]] == cat_names
        cli_audit = app.cli(["retention", "audit", "--limit", "10"], client=owner)["data"]
        c.validate("retention_audit_page", cli_audit)

        # 4. POST /api/v1/retention/reconcile-clock requires Idempotency-Key (HTTP 428) and exact revision + confirmed:true
        cfg = _call(app, owner, save, "t0905-config-initial", "GET", "/api/v1/configuration")
        rev = cfg["config_revision"]
        no_key_status, _, _ = app.request(
            "POST",
            "/api/v1/retention/reconcile-clock",
            client=owner,
            body={"expected_config_revision": rev, "confirmed": True},
        )
        assert no_key_status == 428

        unconfirmed_status, _, _ = app.request(
            "POST",
            "/api/v1/retention/reconcile-clock",
            client=owner,
            headers={"Idempotency-Key": operation()},
            body={"expected_config_revision": rev, "confirmed": False},
        )
        assert unconfirmed_status == 400

        stale_status, _, _ = app.request(
            "POST",
            "/api/v1/retention/reconcile-clock",
            client=owner,
            headers={"Idempotency-Key": operation()},
            body={"expected_config_revision": rev + 99, "confirmed": True},
        )
        assert stale_status == 412

        reconcile_key = operation()
        rec1 = _call(
            app, owner, save, "t0905-reconcile-1", "POST", "/api/v1/retention/reconcile-clock",
            headers={"Idempotency-Key": reconcile_key},
            body={"expected_config_revision": rev, "confirmed": True},
        )
        c.validate("retention_reconcile_clock_result", rec1)
        rec2 = _call(
            app, owner, save, "t0905-reconcile-replay", "POST", "/api/v1/retention/reconcile-clock",
            headers={"Idempotency-Key": reconcile_key},
            body={"expected_config_revision": rev, "confirmed": True},
        )
        assert rec1 == rec2 and rec1["reconciled"] is True and isinstance(rec1["disposed_runs"], int)

        def commit_retention_changes(expected_rev, retention_changes, label):
            pl = _call(
                app, owner, save, f"{label}-plan", "POST", "/api/v1/configuration/plans",
                headers={"Idempotency-Key": operation()},
                body={
                    "scope": {"kind": "library"},
                    "expected_config_revision": expected_rev,
                    "changes": {"retention": retention_changes},
                },
            )
            cm = _call(
                app, owner, save, f"{label}-commit", "POST", f"/api/v1/configuration/plans/{pl['plan_id']}/commit",
                headers={"Idempotency-Key": pl["plan_id"]},
                body={"expected_config_revision": expected_rev, "confirmed": True},
            )
            assert cm["config_revision"] == expected_rev + 1
            return cm["config_revision"]

        def create_verified_backup():
            accepted = copy_cli(
                app, owner, ["backup", "create", "--destination", str(backup_dest), "--operation-id", operation()]
            )["data"]["result"]
            deadline = time.monotonic() + 60
            bj = None
            while time.monotonic() < deadline:
                bj = app.data("GET", f"/api/v1/jobs/{accepted['job_id']}", client=owner)
                if bj["state"] == "completed":
                    break
                time.sleep(0.05)
            assert bj and bj["state"] == "completed"
            bdir = backup_dest / accepted["set_id"]
            assert bdir.is_dir()
            return accepted, bdir

        # 5. Finite durations with auto_purge_enabled: false -> elapsed poll MUST run 0 sweeps and mutate nothing
        rev = commit_retention_changes(
            rev,
            {
                "auto_purge_enabled": False,
                "trash": "1s",
                "backups": "1s",
                "completed_job_detail": "1s",
                "diagnostic_data": "1s",
            },
            "t0905-finite-disabled",
        )
        doc_dir = tmp_path / "t0905-doc"
        doc_dir.mkdir(mode=0o700)
        (doc_dir / "index.html").write_bytes(b"<!doctype html><html><body><p>T00905 Retention Doc</p></body></html>")
        _, _, imported = app.import_tree(owner, doc_dir, extra=("--project", project, "--new-document"))
        doc_id = imported["document_id"]

        b1_accepted, b1_dir = create_verified_backup()
        _transition(app, owner, doc_id, "trash")

        # Wait past 1s finite window while auto_purge_enabled is still False
        time.sleep(2.2)
        st_disabled = _call(app, owner, save, "t0905-status-disabled-elapsed", "GET", "/api/v1/status")["retention"]
        assert st_disabled["auto_purge_enabled"] is False
        assert st_disabled.get("last_run_job_id") is None
        trash_disabled = _call(app, owner, save, "t0905-trash-disabled", "GET", "/api/v1/trash")
        assert any(item["document_id"] == doc_id for item in trash_disabled["items"])
        assert b1_dir.is_dir()

        # 6. Create second verified backup (b2) so b1 is retireable while b2 is preserved as last_verified_backup,
        # then explicitly enable auto_purge_enabled: true.
        b2_accepted, b2_dir = create_verified_backup()
        time.sleep(1.2)
        events_before = _call(app, owner, save, "t0905-events-before", "GET", "/api/v1/events?transport=poll")
        early_event_seq = int(events_before["head"])
        assert early_event_seq > 0, f"expected initial events before diagnostic trimming: {events_before}"
        early_event_cursor = f"{events_before['stream_epoch']}:{early_event_seq}"

        # 6a. Enable timed Trash purge and Backup retirement first with 30d diagnostic retention
        # so diagnostic_data=1s cannot legally prune the one-time backups/expired audit row
        # (via aged_retention_audit_trimmed on a subsequent sweep) before we verify it.
        rev = commit_retention_changes(
            rev,
            {
                "auto_purge_enabled": True,
                "trash": "1s",
                "backups": "1s",
                "completed_job_detail": "30d",
                "diagnostic_data": "30d",
            },
            "t0905-enable",
        )

        # Wait for daemon-owned retention sweep to purge trashed doc AND retire exactly one due backup
        # (iterated by bounded set_id pagination) while preserving the surviving verified fallback backup!
        purged = False
        retired_pair = None
        survivor_pair = None
        deadline = time.monotonic() + 35
        while time.monotonic() < deadline:
            if not purged:
                trash_now = app.data("GET", "/api/v1/trash", client=owner)
                if not any(item["document_id"] == doc_id for item in trash_now["items"]):
                    purged = True
            if retired_pair is None:
                b1_exists = b1_dir.exists()
                b2_exists = b2_dir.exists()
                if (not b1_exists) and b2_exists:
                    retired_pair, survivor_pair = (b1_accepted, b1_dir), (b2_accepted, b2_dir)
                elif (not b2_exists) and b1_exists:
                    retired_pair, survivor_pair = (b2_accepted, b2_dir), (b1_accepted, b1_dir)
                elif (not b1_exists) and (not b2_exists):
                    raise AssertionError("Both backups were deleted; last_verified_backup fallback violated")
            if purged and retired_pair is not None:
                break
            time.sleep(0.2)
        assert purged, "Daemon-owned retention sweep did not purge expired trashed document"
        assert retired_pair is not None and survivor_pair is not None, (
            "Daemon-owned retention sweep did not retire exactly one eligible backup while keeping its fallback"
        )
        retired_accepted, retired_dir = retired_pair
        survivor_accepted, survivor_dir = survivor_pair
        assert not retired_dir.exists()

        # Sole surviving backup MUST stay intact and verifiable (last_verified_backup protection)!
        assert survivor_dir.is_dir()
        assert app.cli(["backup", "verify", "--input", str(survivor_dir)])["data"]["valid"]

        # Wait for timed trash purge, retired backup expiry, and survivor last_verified_backup audit entries to commit!
        trash_purged_audits = []
        backup_expired = False
        backup_protected = False
        audit_retire = None
        deadline = time.monotonic() + 25
        while time.monotonic() < deadline:
            audit_retire = app.data("GET", "/api/v1/retention/audit?limit=100", client=owner)
            items = audit_retire["items"]
            trash_purged_audits = [
                e for e in items
                if e["category"] == "trash" and e["target_id"] == doc_id and e["outcome"] == "purged"
            ]
            backup_expired = any(
                e["category"] == "backups" and e["target_id"] == retired_accepted["set_id"] and e["outcome"] == "expired"
                for e in items
            )
            backup_protected = any(
                e["category"] == "backups"
                and e["target_id"] == survivor_accepted["set_id"]
                and e["outcome"] == "protected"
                and e.get("reason") == "last_verified_backup"
                for e in items
            )
            if trash_purged_audits and backup_expired and backup_protected:
                break
            time.sleep(0.3)
        save("t0905-audit-retire", audit_retire)
        c.validate("retention_audit_page", audit_retire)
        assert trash_purged_audits
        assert any(
            e["category"] == "backups" and e["target_id"] == retired_accepted["set_id"] and e["outcome"] == "expired"
            for e in audit_retire["items"]
        )
        assert any(
            e["category"] == "backups" and e["target_id"] == survivor_accepted["set_id"] and e["outcome"] == "protected" and e["reason"] == "last_verified_backup"
            for e in audit_retire["items"]
        )

        # P4 / TE-T05-C1-E5: direct workflow job.read visibility on the actual daemon-owned lifecycle sweep job
        sweep_job_id = trash_purged_audits[0].get("job_id")
        assert isinstance(sweep_job_id, str) and sweep_job_id
        assert "job.read" in wf_created["scope"]["actions"]
        owner_sweep_job = _call(app, owner, save, "t0905-owner-sweep-job", "GET", f"/api/v1/jobs/{sweep_job_id}")
        assert owner_sweep_job["job_id"] == sweep_job_id
        assert owner_sweep_job["kind"] == "lifecycle"
        wf_job_status, wf_job_body, _ = app.request("GET", f"/api/v1/jobs/{sweep_job_id}", client=wf_client)
        assert wf_job_status == 404
        assert wf_job_body["error"]["code"] == "NOT_FOUND"
        wf_list_status, wf_list_body, _ = app.request("GET", "/api/v1/jobs", client=wf_client)
        assert wf_list_status == 200
        wf_list_items = wf_list_body["data"]["items"]
        assert isinstance(wf_list_items, list)
        assert sweep_job_id not in [row["job_id"] for row in wf_list_items]

        # 6b. Now tighten completed_job_detail and diagnostic_data to 1s and verify real trimming
        # with intact receipts, surviving backup job, and trimmed-cursor resync continuity!
        rev = commit_retention_changes(
            rev,
            {
                "auto_purge_enabled": True,
                "trash": "1s",
                "backups": "1s",
                "completed_job_detail": "1s",
                "diagnostic_data": "1s",
            },
            "t0905-enable-trim",
        )
        detail_trimmed = False
        diag_trimmed = False
        audit_after = None
        deadline = time.monotonic() + 25
        while time.monotonic() < deadline:
            audit_after = app.data("GET", "/api/v1/retention/audit?limit=100", client=owner)
            items = audit_after["items"]
            detail_trimmed = any(e["category"] == "completed_job_detail" and e["outcome"] == "trimmed" for e in items)
            diag_trimmed = any(e["category"] == "diagnostic_data" and e["outcome"] == "trimmed" for e in items)
            if detail_trimmed and diag_trimmed:
                break
            time.sleep(0.3)
        save("t0905-audit-after", audit_after)
        c.validate("retention_audit_page", audit_after)
        assert detail_trimmed, "Real produced completed_job_detail trim audit entry missing"
        assert diag_trimmed, "Real produced diagnostic_data trim audit entry missing"

        # Verify original operation receipt and original backup terminal job survive trimming intact!
        rec_receipt = _call(app, owner, save, "t0905-receipt-survived", "GET", f"/api/v1/operations/{reconcile_key}")
        assert rec_receipt["operation_id"] == reconcile_key
        survivor_job = _call(app, owner, save, "t0905-survivor-job-survived", "GET", f"/api/v1/jobs/{survivor_accepted['job_id']}")
        assert survivor_job["state"] == "completed"
        events_after = _call(app, owner, save, "t0905-events-after-trim", "GET", "/api/v1/events?transport=poll")
        assert int(events_after["head"]) > early_event_seq
        # Verify trimmed cursor continuity via poll with the trimmed early cursor!
        trimmed_poll = _call(
            app, owner, save, "t0905-events-trimmed-cursor", "GET",
            "/api/v1/events?transport=poll",
            headers={"Last-Event-ID": early_event_cursor},
        )
        assert trimmed_poll.get("items") == []
        resync_obj = trimmed_poll.get("resync")
        assert isinstance(resync_obj, dict)
        assert resync_obj["type"] == "resync.required"
        assert resync_obj["reason"] == "trimmed_cursor"
        assert resync_obj["stream_epoch"] == events_after["stream_epoch"]
        assert resync_obj["resume_cursor"] == f"{resync_obj['stream_epoch']}:{resync_obj['head']}"

        # 7. Idle enabled finite zero-sweep boundedness: lengthen detail/diagnostic to 30d while keeping trash/backups 1s
        rev = commit_retention_changes(
            rev,
            {
                "auto_purge_enabled": True,
                "trash": "1s",
                "backups": "1s",
                "completed_job_detail": "30d",
                "diagnostic_data": "30d",
            },
            "t0905-idle-window",
        )
        # Wait briefly for any in-flight sweep to settle, then snapshot last_run_job_id and verify 0 idle sweeps over 2.5s
        time.sleep(1.2)
        st_idle_before = _call(app, owner, save, "t0905-idle-before", "GET", "/api/v1/status")["retention"]
        time.sleep(2.5)
        st_idle_after = _call(app, owner, save, "t0905-idle-after", "GET", "/api/v1/status")["retention"]
        assert st_idle_after.get("last_run_job_id") == st_idle_before.get("last_run_job_id"), (
            f"Idle enabled finite policy admitted spurious sweep: {st_idle_before} -> {st_idle_after}"
        )

        # CLI retention reconcile-clock also works cleanly (durable CLI wraps reply in {"operation_id", "result"})
        cli_rec = app.cli(
            ["retention", "reconcile-clock", "--expected-config-revision", str(rev), "--confirm"], client=owner
        )["data"]
        c.validate("retention_reconcile_clock_result", cli_rec["result"])
        assert cli_rec["result"]["reconciled"] is True

        # 8. Protected post-restore truth: restore surviving verified backup offline -> restart -> retention paused under hold
        app.stop()
        r_plan = app.cli(["restore", "plan", "--input", str(survivor_dir)])["data"]
        app.cli(["restore", "apply", r_plan["plan_id"], "--confirm"])
        app.start()
        restored_owner = app.owner("T00905 post-restore owner")
        st_restored = _call(app, restored_owner, save, "t0905-status-restored", "GET", "/api/v1/status")["retention"]
        c.validate("status_retention", st_restored)
        assert st_restored["auto_purge_enabled"] is False
        assert st_restored["paused"] is True
        assert st_restored["pause_reason"] == "recovery_hold_pending_review"
        elig_restored = _call(
            app, restored_owner, save, "t0905-eligibility-restored", "GET", "/api/v1/retention/eligibility"
        )
        assert all(row["authorized"] is False for row in elig_restored["categories"])
    finally:
        if priv_root is not None:
            shutil.rmtree(priv_root, ignore_errors=True)
