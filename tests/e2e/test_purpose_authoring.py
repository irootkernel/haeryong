"""Purpose-aware same-document authoring through public CLI/HTTP; no provider."""
import hashlib
import http.client
import json
from pathlib import Path
import shutil
import time
from urllib.parse import urlencode

import pytest

from .harness import Proxy, operation
from .test_annotations import create
from .test_authoring import author, save_selection

pytestmark = [pytest.mark.e2e, pytest.mark.e2e_system]


def _tree(root, label, references):
    for path in root.iterdir():
        if path.is_dir():
            shutil.rmtree(path)
        else:
            path.unlink()
    files = {
        "read.html": ("<!doctype html><h1>purposecycle " + label + "</h1>"
                      '<a href="nested/details.html">Details</a>'
                      + "".join('<p><a data-haeryong-reference="' + ref["id"]
                                + '">Exact material</a></p>' for ref in references)
                      + '<script src="assets/app.js"></script>').encode(),
        "nested/details.html": ("<h1>" + label + '</h1><a href="../read.html">Back</a>').encode(),
        "assets/app.js": b"globalThis.purposecycle=true",
        "original.bin": bytes([0, 255, 128, 10]),
    }
    for name, body in files.items():
        path = root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(body)
    return files


def _reference(name, version):
    return dict(id=name, document_id=version["document_id"],
                version_id=version["version_id"], page_path="read.html", region_id=None,
                **{"from": dict(page_path="read.html", region_id=None)},
                relation="preserves exact history")


def _ready(product, owner, tmp_path, selection, purpose, label, references):
    root = Path(selection["absolute_path"])
    files = _tree(root, label, references)
    saved = author(product, owner, "submit", "--input",
                   save_selection(tmp_path, selection, label + "-open.json"),
                   "--document-purpose", purpose)["data"]
    draft = saved["draft"]
    assert saved["candidate_origin"] == draft["candidate_origin"] == "local_authoring"
    job = product.data("GET", "/api/v1/jobs/" + draft["job_id"], client=owner)
    assert job["kind"] == "local_authoring" and job["result"]["provider_execute_count"] == 0
    assert not job.get("provider_attempts")
    if references:
        metadata = tmp_path / (label + "-metadata.json")
        metadata.write_text(json.dumps(dict(document=dict(purpose=purpose),
                                           content=dict(default_page="read.html"),
                                           references=references)))
        product.cli(["drafts", "replace", draft["draft_id"], "--input", str(root),
                     "--metadata", str(metadata), "--if-match", draft["etag"],
                     "--operation-id", operation()], client=owner)
        draft = product.data("GET", "/api/v1/drafts/" + draft["draft_id"], client=owner)
        author(product, owner, "release", "--input",
               save_selection(tmp_path, saved["work"], label + "-stale.json"), code=4)
        current = author(product, owner, "takeover", "--work", selection["work_id"])["data"]
        assert current["absolute_path"] == str(root)
        assert {name: (root / name).read_bytes() for name in files} == files
    else:
        current = saved["work"]
    released = author(product, owner, "release", "--input",
                      save_selection(tmp_path, current, label + "-current.json"))["data"]
    assert draft["state"] == "ready" and draft["published_version_id"] is None
    assert draft["document_purpose"] == purpose
    return draft, released, files


def _reopen(product, owner, tmp_path, work, label):
    current = author(product, owner, "show", "--work", work)["data"]
    return author(product, owner, "reopen", "--work", work, "--input",
                  save_selection(tmp_path, current, label + "-current-publication.json"))["data"]


def _publish(product, owner, draft, *, lose_ack=False):
    key = operation()
    route = "/api/v1/drafts/" + draft["draft_id"] + "/publish"
    if lose_ack:
        with Proxy(product, drop=lambda method, path, status:
                   method == "POST" and path == route and status == 200) as proxy:
            connection = http.client.HTTPConnection("127.0.0.1", proxy.server.server_port, timeout=30)
            try:
                connection.request("POST", route, "{}",
                                   {"Authorization": "Bearer " + owner["token"],
                                    "Origin": product.endpoint, "Content-Type": "application/json",
                                    "Idempotency-Key": key, "If-Match": draft["etag"]})
                with pytest.raises((http.client.RemoteDisconnected, ConnectionResetError)):
                    connection.getresponse()
            finally:
                connection.close()
            receipt = product.data("GET", "/api/v1/operations/" + key, client=owner)
            assert receipt["state"] == "completed" and receipt["original_status"] == 200
            assert sum(method == "POST" and path == route
                       for method, path, *_ in proxy.requests) == 1
    result = product.cli(["drafts", "publish", draft["draft_id"], "--if-match", draft["etag"],
                          "--operation-id", key], client=owner)["data"]["result"]
    if lose_ack:
        assert result == receipt["result_metadata"]
    current = product.data("GET", "/api/v1/drafts/" + draft["draft_id"], client=owner)
    assert current["state"] == "published" and current["published_version_id"] == result["published_version_id"]
    return product.data("GET", "/api/v1/versions/" + result["published_version_id"], client=owner)


def _personal_snapshot(product, owner, version, note):
    route = "/api/v1/annotations/" + note
    current = product.data("GET", route, client=owner)
    status, context, _ = product.request("GET", route + "/context?revision=" + str(current["revision"]),
                                         client=owner, raw=True)
    assert status == 200 and context == b"Context genuinely recorded before successor"
    return dict(note=current, context_sha256=hashlib.sha256(context).hexdigest(),
                note_history=product.data("GET", route + "/history", client=owner),
                review=product.data("GET", "/api/v1/versions/" + version + "/review", client=owner),
                review_history=product.data("GET", "/api/v1/versions/" + version + "/review/history", client=owner))


def _record_before_successor(product, owner, version):
    note = create(product, owner, version, "read.html",
                  text="Personal record before successor", context="Context genuinely recorded before successor")
    reviewed = product.cli(["review", "set", "--version", version, "--action", "complete",
                            "--if-none-match", "*", "--operation-id", operation()], client=owner)["data"]["result"]
    assert reviewed["value"]["state"] == "reviewed"
    snapshot = _personal_snapshot(product, owner, version, note["annotation_id"])
    assert snapshot["note"]["anchor"]["version_id"] == version
    assert snapshot["note_history"]["items"] and snapshot["review_history"]["items"]
    return note["annotation_id"], snapshot


def _references(product, owner, version):
    route = "/api/v1/versions/" + version + "/references"
    deadline = time.monotonic() + 60
    while True:
        first = product.data("GET", route + "?limit=1", client=owner)
        if first["materialization"]["state"] == "ready":
            break
        assert time.monotonic() < deadline, "reference work did not reach ready"
        assert first["materialization"]["state"] != "failed"
        time.sleep(.05)
    rows, page = [], first
    while True:
        rows.extend(page["items"])
        if not page["next_cursor"]:
            return rows
        page = product.data("GET", route + "?" + urlencode(dict(limit=1, cursor=page["next_cursor"])), client=owner)


def _assert_edges(product, owner, version, references):
    rows = _references(product, owner, version)
    assert {row["id"] for row in rows} == {ref["id"] for ref in references}
    for row in rows:
        expected = next(ref for ref in references if ref["id"] == row["id"])
        assert row["resolution"] == "resolved"
        assert row["target"]["version_id"] == expected["version_id"]
        assert row["target"]["document_id"] == expected["document_id"]
        resolved = product.data("GET", "/api/v1/versions/" + version + "/references/resolve?"
                                + urlencode(dict(reference_id=row["id"])), client=owner)
        assert resolved == row
        route = "/api/v1/versions/" + expected["version_id"] + "/backlinks"
        backlinks, cursor = [], None
        while True:
            params = dict(limit=1, **({"cursor": cursor} if cursor else {}))
            page = product.data("GET", route + "?" + urlencode(params), client=owner)
            backlinks.extend(page["items"])
            cursor = page["next_cursor"]
            if not cursor:
                break
        assert any(edge["from"]["version_id"] == version and edge["reference_id"] == row["id"]
                   for edge in backlinks)


def _assert_files(product, owner, version, files):
    actual = product.files(owner, version)
    assert {row["path"] for row in actual if row["kind"] == "file"} == set(files)
    for name, expected in files.items():
        status, body, _ = product.request("GET", "/api/v1/versions/" + version + "/file?"
                                         + urlencode(dict(path=name)), client=owner, raw=True)
        assert status == 200 and body == expected


def test_authoring_purpose_revisions_preserve_prior_records_and_reconcile_publish_ack(product, owner, tmp_path):
    project = product.data("GET", "/api/v1/projects", client=owner)["items"][0]["project_id"]
    plan_open = author(product, owner, "open", "--project", project)["data"]
    plan_root, plan_work = plan_open["absolute_path"], plan_open["work_id"]
    draft, selected, p1_files = _ready(product, owner, tmp_path, plan_open, "plan", "P1", [])
    p1 = _publish(product, owner, draft)
    plan_open = _reopen(product, owner, tmp_path, plan_work, "P1")
    p2_refs = [_reference("original-plan", p1)]
    draft, selected, p2_files = _ready(product, owner, tmp_path, plan_open, "plan", "P2", p2_refs)
    p2 = _publish(product, owner, draft)
    p2_note, p2_personal = _record_before_successor(product, owner, p2["version_id"])
    p2_edges = _references(product, owner, p2["version_id"])
    # Both the record and its old-state snapshot exist before P3 is opened/written.
    plan_open = _reopen(product, owner, tmp_path, plan_work, "P2")
    assert plan_open["absolute_path"] == plan_root and plan_open["document_id"] == p2["document_id"]
    assert plan_open["base_version_id"] == p2["version_id"]
    p3_refs = p2_refs + [_reference("prior-plan", p2)]
    draft, _, p3_files = _ready(product, owner, tmp_path, plan_open, "plan", "P3", p3_refs)
    assert product.data("GET", "/api/v1/documents/" + p2["document_id"], client=owner)["latest_version_id"] == p2["version_id"]
    p3 = _publish(product, owner, draft, lose_ack=True)
    assert p3["document_id"] == p2["document_id"] and p3["sequence"] == p2["sequence"] + 1

    report_open = author(product, owner, "open", "--project", project)["data"]
    report_root, report_work = report_open["absolute_path"], report_open["work_id"]
    r1_refs = [_reference("original-plan", p1), _reference("revised-plan", p2)]
    draft, selected, r1_files = _ready(product, owner, tmp_path, report_open, "result_report", "R1", r1_refs)
    r1 = _publish(product, owner, draft)
    assert r1["document_id"] != p2["document_id"] and report_work != plan_work
    r1_note, r1_personal = _record_before_successor(product, owner, r1["version_id"])
    r1_edges = _references(product, owner, r1["version_id"])
    # A later R1 mutation could not satisfy this actual pre-R2 setup/readback.
    report_open = _reopen(product, owner, tmp_path, report_work, "R1")
    assert report_open["absolute_path"] == report_root and report_open["base_version_id"] == r1["version_id"]
    r2_refs = r1_refs + [_reference("executed-plan", p3)]
    draft, _, r2_files = _ready(product, owner, tmp_path, report_open, "result_report", "R2", r2_refs)
    r2 = _publish(product, owner, draft)
    assert r2["document_id"] == r1["document_id"] and r2["base_version_id"] == r1["version_id"]
    product.stop()
    product.start()
    assert _personal_snapshot(product, owner, p2["version_id"], p2_note) == p2_personal
    assert _personal_snapshot(product, owner, r1["version_id"], r1_note) == r1_personal
    assert _references(product, owner, p2["version_id"]) == p2_edges
    assert _references(product, owner, r1["version_id"]) == r1_edges
    for version, files in [(p1, p1_files), (p2, p2_files), (p3, p3_files), (r1, r1_files), (r2, r2_files)]:
        _assert_files(product, owner, version["version_id"], files)
    for version, references in [(p2, p2_refs), (p3, p3_refs), (r1, r1_refs), (r2, r2_refs)]:
        _assert_edges(product, owner, version["version_id"], references)
    for version in [p3, r2]:
        assert product.data("GET", "/api/v1/versions/" + version["version_id"] + "/annotations", client=owner)["items"] == []
        assert product.data("GET", "/api/v1/versions/" + version["version_id"] + "/review", client=owner)["exists"] is False
        rows = product.data("GET", "/api/v1/documents?" + urlencode(dict(project_id=project,
                            document_purpose=version["document_purpose"])), client=owner)
        assert [row["purpose_version_id"] for row in rows["items"]] == [version["version_id"]]
    assert len(product.data("GET", "/api/v1/documents/" + p3["document_id"] + "/versions", client=owner)["items"]) == 3
    assert len(product.data("GET", "/api/v1/documents/" + r2["document_id"] + "/versions", client=owner)["items"]) == 2
