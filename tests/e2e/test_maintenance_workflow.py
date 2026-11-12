"""Task06 public process/recovery checks with owned, source-free inputs.

These tests never seed or inspect storage. The production pinned-binary guard
refuses the selected local executable before it can run. It cannot manufacture
semantic findings or ready candidates: positive bound Retry/replace/publish and
nonzero linked-report deltas require a separately supported public fixture.
"""
import hashlib
import http.client
import json
import shlex
import time
from urllib.parse import urlencode

import pytest

from .harness import Product, Proxy, operation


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
