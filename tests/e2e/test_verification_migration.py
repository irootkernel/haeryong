"""UI-free API, cockpit UDS, CLI, and single-port renderer checks moved off the trusted web UI (TASK-015-01).

Covers service behaviors previously observed only through trusted-web-UI browser drivers:
- M-01: Dropped-ack personal-state receipt recovery, idempotent replay, 409 conflict, and lost-201 render-session Open receipt recovery.
- M-02: Cockpit-UDS strict preconditions (428/400/412) and EPIC-012 wiki-manager surfaces under default ai.enabled: false.
- M-03: Live SSE/poll cursor bootstrap, incremental peer-write replay, resync.required, passive-read validation, and session-revocation SSE termination.
- M-04: Routine !deploy multi-chunk resumable HTTP upload (422 HASH_MISMATCH, offset mismatch, restart checkpoint), Range/If-Range/416 attachment delivery, and retained source_evidence verification.
- M-05: Routine !deploy single-port /r/, /rd/, /__haeryong/loader.js HTTP/UDS delivery protocol, dual CSP, top-level deflection, Close, and principal-end revocation.
"""
import hashlib
import http.client
import json
import sqlite3
import threading
import time
import urllib.parse

import pytest

from .harness import Proxy, digest, operation, port
from .test_cockpit import (
    I2,
    UnixHTTPConnection,
    assert_refusal,
    call,
    cockpit_path,
    cockpit_renderer_binary,
    configure,
    create_local_draft,
    event,
    render_headers,
    renderer_product,
    shell_entry,
    socket_end,
)

pytestmark = pytest.mark.e2e


def _import_pages(product, owner, tmp_path, name="pkg", pages=None, extra=()):
    root = tmp_path / name
    root.mkdir(parents=True, exist_ok=True)
    files = pages or {
        "first.html": "<!doctype html><h1 id='main'>First page</h1><a href='./second.html'>Next</a>",
        "second.html": "<!doctype html><h1 id='second'>Second page</h1>",
        "asset.txt": "0123456789abcdef-retained-payload",
    }
    for rel, body in files.items():
        dest = root / rel
        dest.parent.mkdir(parents=True, exist_ok=True)
        if isinstance(body, bytes):
            dest.write_bytes(body)
        else:
            dest.write_text(body, encoding="utf-8")
    return product.import_tree(owner, root, extra=extra)[2]


def _http_raw(product, method, path, *, headers=None, body=None, timeout=15):
    conn = http.client.HTTPConnection("127.0.0.1", product.address, timeout=timeout)
    try:
        conn.request(method, path, body=body, headers=headers or {})
        resp = conn.getresponse()
        raw = resp.read()
        return resp.status, {k.lower(): v for k, v in resp.getheaders()}, raw
    finally:
        conn.close()


@pytest.mark.e2e_system
def test_moved_receipt_recovery_and_conflict_without_trusted_ui(renderer_product, tmp_path):
    """M-01: Dropped-ack personal-state write recovery + lost-201 render-session Open recovery."""
    product = renderer_product
    owner = product.owner("m01 receipt owner")
    published = _import_pages(product, owner, tmp_path, "m01-src")
    version_id = published["version_id"]
    review_path = f"/api/v1/versions/{version_id}/review"

    review_key = operation()
    review_body = {"action": "complete", "state": "reviewed"}

    def drop_review(method, path, status):
        return method == "PUT" and path == review_path and status == 200

    with Proxy(product, drop=drop_review) as proxy:
        proxy_port = proxy.server.server_port
        conn = http.client.HTTPConnection("127.0.0.1", proxy_port, timeout=15)
        try:
            conn.request(
                "PUT",
                review_path,
                body=json.dumps(review_body).encode("utf-8"),
                headers={
                    "Authorization": "Bearer " + owner["token"],
                    "Origin": product.endpoint,
                    "Content-Type": "application/json",
                    "Idempotency-Key": review_key,
                    "If-None-Match": "*",
                },
            )
            with pytest.raises((OSError, http.client.HTTPException)):
                conn.getresponse().read()
        finally:
            conn.close()
        assert proxy.dropped is True

    # Reconcile via operation receipt on BOTH cockpit UDS and HTTP bearer.
    uds_status, uds_receipt, _ = call(product, "GET", f"/api/v1/operations/{review_key}")
    assert uds_status == 200
    assert uds_receipt["data"]["state"] == "completed"
    assert uds_receipt["data"]["original_status"] == 200
    receipt_etag = uds_receipt["data"]["result_metadata"]["etag"]
    assert receipt_etag

    http_receipt = product.data("GET", f"/api/v1/operations/{review_key}", client=owner)
    assert http_receipt["state"] == "completed"
    assert http_receipt["result_metadata"]["etag"] == receipt_etag

    # Identical same-key replay with original If-None-Match: * succeeds idempotently without duplicating history.
    replay_status, replay_body, _ = call(
        product,
        "PUT",
        review_path,
        body=review_body,
        headers={"Idempotency-Key": review_key, "If-None-Match": "*"},
    )
    assert replay_status == 200
    assert replay_body["data"]["etag"] == receipt_etag
    assert replay_body["data"]["value"]["state"] == "reviewed"
    history = call(product, "GET", review_path + "/history")[1]["data"]["items"]
    assert len(history) == 1 and history[0]["operation_id"] == review_key

    # Mutated-body same-key replay fails 409 OPERATION_CONFLICT and leaves stored Review unchanged.
    conflict_status, conflict_body, _ = call(
        product,
        "PUT",
        review_path,
        body={"action": "start", "state": "reviewing"},
        headers={"Idempotency-Key": review_key, "If-None-Match": "*"},
    )
    assert conflict_status == 409
    assert conflict_body["error"]["code"] == "OPERATION_CONFLICT"
    assert call(product, "GET", review_path)[1]["data"]["value"]["state"] == "reviewed"

    # Lost-201 render-session Open recovery on cockpit UDS (no raw capability token in receipt or replay).
    shell = shell_entry(f"http://127.0.0.1:{port(exclude=(product.address,))}")
    configure(product, owner, {"shell_origins": [shell]})
    r_headers = render_headers(shell, "gul:m01LostOpenPrincipal")
    render_route = f"/api/v1/versions/{version_id}/render-sessions"
    open_key = operation()

    open_status, opened, _ = call(
        product, "POST", render_route, body={}, headers=r_headers | {"Idempotency-Key": open_key}
    )
    assert open_status == 201
    sid = opened["data"]["session_id"]
    raw_base = opened["data"]["content_base_url"]
    assert raw_base.startswith("/r/")

    # Receipt exposes session_id only, never the raw capability URL/token.
    op_status, op_body, _ = call(product, "GET", f"/api/v1/operations/{open_key}", headers=r_headers)
    assert op_status == 200
    assert op_body["data"]["result_metadata"]["session_id"] == sid
    assert "content_base_url" not in op_body["data"]["result_metadata"]
    assert raw_base not in json.dumps(op_body)

    # Same-key replay never re-emits the raw capability token.
    rep_status, rep_body, _ = call(
        product, "POST", render_route, body={}, headers=r_headers | {"Idempotency-Key": open_key}
    )
    assert rep_status in (200, 201)
    assert rep_body["data"]["session_id"] == sid
    assert raw_base not in json.dumps(rep_body)

    # Retire unreachable session_id via Close (204), confirm original token is dead (403), then open fresh session.
    close_status, close_raw, _ = call(
        product, "POST", f"{render_route}/{sid}/close", body={}, headers=r_headers, raw=True
    )
    assert (close_status, close_raw) == (204, b"")
    dead_status, _, _ = _http_raw(product, "GET", raw_base + "first.html")
    assert dead_status == 403

    fresh_status, fresh_opened, _ = call(
        product, "POST", render_route, body={}, headers=r_headers | {"Idempotency-Key": operation()}
    )
    assert fresh_status == 201
    assert fresh_opened["data"]["content_base_url"] != raw_base
    live_status, _, live_body = _http_raw(product, "GET", fresh_opened["data"]["content_base_url"] + "first.html")
    assert live_status == 200 and b"First page" in live_body


@pytest.mark.e2e_system
def test_moved_preconditions_cas_and_epic012_manager_surfaces_via_cockpit_uds(renderer_product, tmp_path):
    """M-02: Cockpit-UDS 428/400/412 preconditions + EPIC-012 wiki-manager surfaces under ai.enabled: false."""
    product = renderer_product
    owner = product.owner("m02 preconditions owner")
    published = _import_pages(product, owner, tmp_path, "m02-src")
    doc_id = published["document_id"]
    version_id = published["version_id"]
    project_id = call(product, "GET", f"/api/v1/documents/{doc_id}")[1]["data"]["project_id"]

    # 1. Strict 428/400/412 precondition enforcement on Review, Notes, Revisit, and Drafts over cockpit UDS.
    review_route = f"/api/v1/versions/{version_id}/review"
    st, err, _ = call(product, "PUT", review_route, body={"action": "start", "state": "reviewing"}, headers={"If-None-Match": "*"})
    assert st == 428 and err["error"]["code"] == "PRECONDITION_REQUIRED" and err["error"]["details"].get("missing")

    st, err, _ = call(product, "PUT", review_route, body={"action": "start", "state": "reviewing"}, headers={"Idempotency-Key": operation()})
    assert st == 428 and err["error"]["code"] == "PRECONDITION_REQUIRED"

    st, err, _ = call(
        product, "PUT", review_route,
        body={"action": "start", "state": "reviewing"},
        headers={"Idempotency-Key": operation(), "If-Match": 'W/"1"'},
    )
    assert st == 400 and err["error"]["code"] == "INVALID_REQUEST"

    st, created_rev, _ = call(
        product, "PUT", review_route,
        body={"action": "start", "state": "reviewing"},
        headers={"Idempotency-Key": operation(), "If-None-Match": "*"},
    )
    assert st == 200
    rev_etag = created_rev["data"]["etag"]

    st, stale_rev, _ = call(
        product, "PUT", review_route,
        body={"action": "complete", "state": "reviewed"},
        headers={"Idempotency-Key": operation(), "If-Match": '"stale-review-etag"'},
    )
    assert st == 412 and stale_rev["error"]["code"] == "PRECONDITION_FAILED"
    assert stale_rev["error"]["details"]["etag"] == rev_etag
    assert stale_rev["error"]["details"]["revision"] == created_rev["data"]["revision"]
    assert call(product, "GET", review_route)[1]["data"]["value"]["state"] == "reviewing"

    # Notes CAS conflict preserves stored record.
    note_st, note_res, _ = call(
        product, "POST", f"/api/v1/versions/{version_id}/annotations",
        body={
            "page_path": "first.html", "region_id": None, "page_query": "", "page_fragment": "",
            "selected_text": "First", "body": "original note", "body_ref": None, "context": None, "context_ref": None,
        },
        headers={"Idempotency-Key": operation()},
    )
    assert note_st == 201
    note = note_res["data"]
    note_route = f"/api/v1/annotations/{note['annotation_id']}"
    st, err, _ = call(
        product, "PATCH", note_route,
        body={"action": "edit", "body": "mutated", "body_ref": None, "selected_text": None, "context": None, "context_ref": None},
        headers={"Idempotency-Key": operation(), "If-Match": '"wrong-note-etag"'},
    )
    assert st == 412 and err["error"]["code"] == "PRECONDITION_FAILED"
    assert err["error"]["details"]["etag"] == note["etag"]
    assert call(product, "GET", note_route)[1]["data"]["body"] == "original note"

    # Revisit CAS conflict.
    revisit_route = f"/api/v1/documents/{doc_id}/revisit"
    rv_st, rv_res, _ = call(
        product, "PUT", revisit_route, body={"flag": True},
        headers={"Idempotency-Key": operation(), "If-None-Match": "*"},
    )
    assert rv_st == 200
    st, err, _ = call(
        product, "PUT", revisit_route, body={"flag": False},
        headers={"Idempotency-Key": operation(), "If-Match": '"wrong-revisit-etag"'},
    )
    assert st == 412 and err["error"]["code"] == "PRECONDITION_FAILED"
    assert err["error"]["details"]["etag"] == rv_res["data"]["etag"]

    # Draft Publish stale If-Match -> 412.
    draft = create_local_draft(product, owner, tmp_path, {"index.html": "<h1>Draft CAS</h1>"})
    stale_draft_etag = '"draft-' + ("0" * 64) + '"'
    assert stale_draft_etag != draft["etag"]
    st, err, _ = call(
        product, "POST", f"/api/v1/drafts/{draft['draft_id']}/publish",
        body={}, headers={"Idempotency-Key": operation(), "If-Match": stale_draft_etag},
    )
    assert st == 412 and err["error"]["code"] == "PRECONDITION_FAILED"

    # 2. EPIC-012 Wiki Manager surfaces over cockpit UDS under default ai.enabled: false.
    st, err, _ = call(
        product, "POST", "/api/v1/manager/runs",
        body={"project_ids": [project_id]}, headers={"Idempotency-Key": operation()},
    )
    assert st == 503 and err["error"]["code"] == "FEATURE_NOT_READY"

    # Seed one manager note and one lifecycle_proposal finding directly in disposable SQLite.
    note_id = "m02-mgr-note-1"
    note_secret = "M02_NOTE_BODY_DO_NOT_LEAK_IN_LIST"
    finding_id = "m02-finding-archive-1"
    mgr_job_id = "m02-job-mgr-1"
    product.stop()
    conn = sqlite3.connect(str(product.data_dir / "storage" / "library.sqlite"))
    try:
        conn.execute(
            """
            INSERT INTO manager_notes(
                note_id, scope_kind, scope_targets_json, kind, body,
                origin_attempt_id, created_at, expires_at, deleted_at
            ) VALUES (?, 'library', '[]', 'handoff', ?, 'att-m02-1', '2026-12-26T00:00:00Z', NULL, NULL)
            """,
            (note_id, note_secret),
        )
        prop = json.dumps({
            "origin_unit": {"project_id": project_id, "document_id": doc_id, "version_id": version_id},
            "operation": "archive",
            "reason_class": "historical",
            "attempt_facts": {"attempt_id": "att-m02-1"},
        })
        ev = json.dumps([{"kind": "explanation", "version_id": version_id}])
        conn.execute(
            "INSERT INTO jobs(job_id,kind,state,attempt_generation,cancel_requested,scope,config_revision,permissions_revisions) VALUES(?,?,?,1,0,CAST(? AS BLOB),1,CAST('{}' AS BLOB))",
            (mgr_job_id, "scan", "queued", json.dumps({"origin": "manager_run", "run_kind": "manager", "attempt_id": "att-m02-1"})),
        )
        conn.execute(
            """
            INSERT INTO findings(
                finding_id,job_id,project_id,document_id,version_id,page_path,region_id,
                kind,origin,target_set_id,evidence_json,evidence_fingerprint,rationale,
                uncertainty,proposal_json,status,approval_required,reason,config_revision,
                permissions_revision,applied_ref_json,decided_by,decided_at,revision,created_at,updated_at
            ) VALUES(?,?,?,?,?,NULL,NULL,'lifecycle_proposal','ai',NULL,CAST(? AS BLOB),'fp-m02-1','Historical archive','low',CAST(? AS BLOB),'proposed',1,'',1,1,NULL,NULL,NULL,1,'2026-12-26T00:00:00Z','2026-12-26T00:00:00Z')
            """,
            (finding_id, mgr_job_id, project_id, doc_id, version_id, ev, prop),
        )
        conn.commit()
    finally:
        conn.close()
    product.start()

    st, personas, _ = call(product, "GET", "/api/v1/manager/personas")
    assert st == 200 and len(personas["data"]["role_contracts"]) == 3

    st, raw_notes, _ = call(product, "GET", "/api/v1/manager/notes", raw=True)
    assert st == 200 and note_id.encode() in raw_notes and note_secret.encode() not in raw_notes
    st, shown_note, _ = call(product, "GET", f"/api/v1/manager/notes/{note_id}")
    assert st == 200 and shown_note["data"]["body"] == note_secret

    st, proposals, _ = call(product, "GET", "/api/v1/manager/proposals?kind=lifecycle_proposal")
    assert st == 200 and [x["finding_id"] for x in proposals["data"]["items"]] == [finding_id]

    st, p_detail, _ = call(product, "GET", f"/api/v1/manager/proposals/{finding_id}")
    assert st == 200 and p_detail["data"]["lifecycle"]["operation"] == "archive"
    p_etag = p_detail["data"]["etag"]

    # Missing If-Match -> 428; stale If-Match -> 412; valid If-Match -> 200 archiving doc.
    st, err, _ = call(
        product, "POST", f"/api/v1/manager/proposals/{finding_id}/approve",
        headers={"Idempotency-Key": operation()},
    )
    assert st == 428 and err["error"]["code"] == "PRECONDITION_REQUIRED"

    st, err, _ = call(
        product, "POST", f"/api/v1/manager/proposals/{finding_id}/approve",
        headers={"Idempotency-Key": operation(), "If-Match": '"stale-proposal-etag"'},
    )
    assert st == 412 and err["error"]["code"] == "PRECONDITION_FAILED"

    st, approved, _ = call(
        product, "POST", f"/api/v1/manager/proposals/{finding_id}/approve",
        headers={"Idempotency-Key": operation(), "If-Match": p_etag},
    )
    assert st == 200 and approved["data"]["result"]["lifecycle"] == "archived"
    assert call(product, "GET", f"/api/v1/documents/{doc_id}")[1]["data"]["lifecycle"] == "archived"


@pytest.mark.e2e_system
def test_moved_events_sse_poll_incremental_resync_and_revocation(renderer_product, tmp_path):
    """M-03: Live SSE/poll cursor bootstrap, incremental peer-write replay, resync.required, passive-read, and revocation termination."""
    product = renderer_product
    owner = product.owner("m03 events owner")
    peer = product.owner("m03 revoker")
    published = _import_pages(product, owner, tmp_path, "m03-src")
    version_id = published["version_id"]

    # 1. Poll cursor bootstrap on cockpit UDS.
    st, poll_data, _ = call(product, "GET", "/api/v1/events?transport=poll", headers={"Aquarium-Passive-Read": "1"})
    assert st == 200
    cursor0 = poll_data["data"]["next_cursor"]
    epoch, seq0_str = cursor0.split(":")
    seq0 = int(seq0_str)

    # 2. Mutate Review & Note via cockpit UDS, then verify incremental SSE replay from cursor0.
    rev = call(
        product, "PUT", f"/api/v1/versions/{version_id}/review",
        body={"action": "complete", "state": "reviewed"},
        headers={"Idempotency-Key": operation(), "If-None-Match": "*"},
    )
    assert rev[0] == 200
    ev1_id, ev1_kind, ev1_val = event(product, cursor0, resource={"type": "review", "id": version_id})
    ev1_epoch, ev1_seq = ev1_id.split(":")
    assert ev1_epoch == epoch and int(ev1_seq) > seq0
    assert ev1_val["revision"] == rev[1]["data"]["revision"]

    note = call(
        product, "POST", f"/api/v1/versions/{version_id}/annotations",
        body={
            "page_path": "first.html", "region_id": None, "page_query": "", "page_fragment": "",
            "selected_text": "First", "body": "sse incremental note", "body_ref": None, "context": None, "context_ref": None,
        },
        headers={"Idempotency-Key": operation()},
    )
    assert note[0] == 201
    ev2_id, ev2_kind, ev2_val = event(product, ev1_id)
    assert ev2_id.split(":")[0] == epoch and int(ev2_id.split(":")[1]) > int(ev1_seq)

    # 3. Malformed and future Last-Event-ID cursors emit resync.required with exact stream_epoch/head/resume_cursor.
    for bad_cursor in ("not-a-valid-cursor", f"{epoch}:999999"):
        resume_id, kind, frame = event(product, bad_cursor, expected="resync.required")
        assert kind == "resync.required"
        assert frame["stream_epoch"] == epoch
        assert frame["resume_cursor"] == resume_id
        assert int(frame["head"]) >= int(ev2_id.split(":")[1])

    # 4. Aquarium-Passive-Read validation on cockpit UDS (200 on read, 400 on write or invalid value).
    assert call(product, "GET", "/api/v1/projects", headers={"Aquarium-Passive-Read": "1"})[0] == 200
    assert_refusal(call(product, "GET", "/api/v1/projects", headers={"Aquarium-Passive-Read": "true"}), 400, "INVALID_REQUEST")
    assert_refusal(
        call(
            product, "PUT", f"/api/v1/versions/{version_id}/review",
            body={"action": "reopen", "state": "reviewing"},
            headers={"Idempotency-Key": operation(), "If-Match": rev[1]["data"]["etag"], "Aquarium-Passive-Read": "1"},
        ),
        400, "INVALID_REQUEST",
    )

    # 5. Live TCP HTTP bearer SSE stream terminates promptly upon session revocation without post-revocation events.
    cur_poll = product.data("GET", "/api/v1/events?transport=poll", client=owner)["next_cursor"]
    stream_conn = http.client.HTTPConnection("127.0.0.1", product.address, timeout=8)
    stream_conn.request(
        "GET", "/api/v1/events",
        headers={"Authorization": "Bearer " + owner["token"], "Origin": product.endpoint, "Last-Event-ID": cur_poll},
    )
    stream_resp = stream_conn.getresponse()
    assert stream_resp.status == 200

    received = []
    closed = threading.Event()

    def drain_sse():
        try:
            data = stream_resp.read()
            if data:
                received.append(data)
        except (OSError, http.client.HTTPException):
            pass
        finally:
            closed.set()

    reader = threading.Thread(target=drain_sse, daemon=True)
    reader.start()
    try:
        # Revoke owner's session via peer, then emit a new event to prove revoked stream gets zero post-revocation data.
        product.data("DELETE", f"/api/v1/sessions/{owner['session']['session_id']}", client=peer)
        post_note = call(
            product, "POST", f"/api/v1/versions/{version_id}/annotations",
            body={
                "page_path": "first.html", "region_id": None, "page_query": "", "page_fragment": "",
                "selected_text": "First", "body": "POST_REVOKE_SECRET_MARKER", "body_ref": None, "context": None, "context_ref": None,
            },
            headers={"Idempotency-Key": operation()},
        )
        assert post_note[0] == 201
        assert closed.wait(timeout=6), "live HTTP SSE stream did not terminate after session revocation"
        joined = b"".join(received)
        assert post_note[1]["data"]["annotation_id"].encode() not in joined
        assert b"POST_REVOKE_SECRET_MARKER" not in joined
    finally:
        stream_conn.close()
        reader.join(timeout=5)


@pytest.mark.e2e_system
def test_moved_resumable_transfer_checksum_range_and_evidence_verification(product, owner, tmp_path):
    """M-04: Routine !deploy multi-chunk upload (422 HASH_MISMATCH, offset, restart), Range/If-Range/416, and source_evidence verification."""
    caps = product.data("GET", "/api/v1/capabilities", client=owner)
    project_id = caps["unfiled_project_id"]

    # 1. Multi-chunk resumable HTTP upload with 422 HASH_MISMATCH, wrong offset, and restart checkpoint persistence.
    part1 = b"<!doctype html><h1>Chunked Transfer Part 1</h1>" + (b"A" * 2048)
    part2 = b"<p>Chunked Transfer Part 2 End</p>" + (b"B" * 2048)
    full_body = part1 + part2
    total_len = len(full_body)

    upload = product.data(
        "POST", "/api/v1/uploads", client=owner,
        headers={"Idempotency-Key": operation()},
        body={
            "purpose": "result",
            "input_mode": "file",
            "selection_name": "chunked.html",
            "target": {"project_id": project_id, "document_id": None},
        },
    )["upload_id"]

    # Wrong chunk SHA-256 -> 422 HASH_MISMATCH.
    bad_hash_status, bad_hash_body, _ = product.request(
        "PUT", f"/api/v1/uploads/{upload}/entries?path=_input&kind=file",
        client=owner, body=part1,
        headers={
            "Content-Type": "application/octet-stream",
            "Haeryong-Upload-Offset": "0",
            "Haeryong-Upload-Length": str(total_len),
            "Haeryong-Upload-Chunk-SHA256": "0" * 64,
        },
    )
    assert bad_hash_status == 422
    assert bad_hash_body["error"]["code"] == "HASH_MISMATCH"

    # Valid chunk 1 -> 200 with accepted_bytes == len(part1).
    st1, ack1, _ = product.request(
        "PUT", f"/api/v1/uploads/{upload}/entries?path=_input&kind=file",
        client=owner, body=part1,
        headers={
            "Content-Type": "application/octet-stream",
            "Haeryong-Upload-Offset": "0",
            "Haeryong-Upload-Length": str(total_len),
            "Haeryong-Upload-Chunk-SHA256": digest(part1),
        },
    )
    assert st1 == 200
    cp1 = ack1["data"]["checkpoint"]
    assert cp1["accepted_bytes"] == str(len(part1))

    # Wrong offset for chunk 2 -> 409 INPUT_CHANGED / 400 INVALID_REQUEST (non-2xx).
    bad_off_status, _, _ = product.request(
        "PUT", f"/api/v1/uploads/{upload}/entries?path=_input&kind=file",
        client=owner, body=part2,
        headers={
            "Content-Type": "application/octet-stream",
            "Haeryong-Upload-Offset": str(len(part1) + 128),
            "Haeryong-Upload-Length": str(total_len),
            "Haeryong-Upload-Chunk-SHA256": digest(part2),
            "Haeryong-Upload-Final": "true",
        },
    )
    assert bad_off_status in (400, 409)

    # Daemon restart preserves exact checkpoint before resuming chunk 2.
    product.stop()
    product.start()
    reopened = product.data("GET", f"/api/v1/uploads/{upload}", client=owner)
    assert reopened["checkpoint"] == cp1

    st2, ack2, _ = product.request(
        "PUT", f"/api/v1/uploads/{upload}/entries?path=_input&kind=file",
        client=owner, body=part2,
        headers={
            "Content-Type": "application/octet-stream",
            "Haeryong-Upload-Offset": str(len(part1)),
            "Haeryong-Upload-Length": str(total_len),
            "Haeryong-Upload-Chunk-SHA256": digest(part2),
            "Haeryong-Upload-Final": "true",
        },
    )
    assert st2 == 200
    cp2 = ack2["data"]["checkpoint"]
    assert cp2["accepted_bytes"] == str(total_len)

    seal_job = product.data(
        "POST", f"/api/v1/uploads/{upload}/complete", client=owner,
        headers={"Idempotency-Key": operation()},
        body={"checkpoint": cp2 | {"generation": cp2["generation"] + 1, "complete_input": True}},
    )["job_id"]
    product.job(owner, seal_job)

    import_job = product.data(
        "POST", "/api/v1/imports", client=owner,
        headers={"Idempotency-Key": operation()},
        body={"upload_id": upload, "project_id": project_id, "document_id": None, "base_version_id": None},
    )["job_id"]
    published = product.job(owner, import_job)
    vid = published["version_id"]

    # 2. HTTP GET/HEAD file attachment headers, Range 206, If-Range match/mismatch, and 416.
    file_url = f"/api/v1/versions/{vid}/file?path=chunked.html"
    h_st, h_body, h_hdrs = product.request("HEAD", file_url, client=owner, raw=True)
    h_low = {k.lower(): v for k, v in h_hdrs.items()}
    assert h_st == 200 and h_body == b""
    assert h_low["content-disposition"].lower().startswith("attachment")
    file_etag = h_low["etag"]

    r_st, r_body, _ = product.request(
        "GET", file_url, client=owner, raw=True,
        headers={"Range": "bytes=0-31", "If-Range": file_etag},
    )
    assert r_st == 206 and r_body == full_body[:32]

    # Stale If-Range falls back to 200 full body.
    stale_st, stale_body, _ = product.request(
        "GET", file_url, client=owner, raw=True,
        headers={"Range": "bytes=0-31", "If-Range": '"stale-etag"'},
    )
    assert stale_st == 200 and stale_body == full_body

    # Unsatisfiable Range -> 416 RANGE_NOT_SATISFIABLE.
    unsat_st, unsat_body, _ = product.request(
        "GET", file_url, client=owner,
        headers={"Range": f"bytes={total_len + 100}-"},
    )
    assert unsat_st == 416 and unsat_body["error"]["code"] == "RANGE_NOT_SATISFIABLE"

    # 3. Retained CLI/API source_evidence verification (Master 2026-12-26 disposition).
    snap_source_id = operation()
    snap_root = tmp_path / "snap-source"
    snap_root.mkdir()
    retained_bytes = b"# Retained Source Spec\nLine 2 exact content.\n"
    retained_sha256 = digest(retained_bytes)
    (snap_root / "spec.md").write_bytes(retained_bytes)

    product.cli(
        [
            "sources", "approve",
            "--project", project_id,
            "--source-id", snap_source_id,
            "--kind", "files",
            "--root-path", str(snap_root),
            "--retention-mode", "selected_snapshot",
            "--confirmed",
        ],
        client=owner,
    )

    ev_pkg = tmp_path / "ev-pkg"
    (ev_pkg / "snap").mkdir(parents=True)
    (ev_pkg / "first.html").write_text("<!doctype html><section id='sec'>Evidence backed</section>", encoding="utf-8")
    (ev_pkg / "snap" / "spec.md").write_bytes(retained_bytes)
    ev_meta = tmp_path / "ev-meta.json"
    ev_meta.write_text(
        json.dumps({
            "schema_version": "1.0",
            "content": {"default_page": "first.html"},
            "sources": [{
                "id": snap_source_id,
                "kind": "snapshot",
                "retention_mode": "selected_snapshot",
                "snapshot_sha256": retained_sha256,
                "asset_path": "snap/spec.md",
                "bytes_sha256": retained_sha256,
            }],
            "evidence": [{
                "id": "ev-retained-1",
                "source_id": snap_source_id,
                "capture_status": "verified",
                "path": "snap/spec.md",
                "line_start": 1,
                "line_end": 2,
                "bytes_sha256": retained_sha256,
            }],
            "regions": [{
                "id": "sec",
                "page_path": "first.html",
                "label": "Evidence section",
                "evidence_ids": ["ev-retained-1"],
            }],
        }),
        encoding="utf-8",
    )
    _, _, ev_pub = product.import_tree(
        owner, ev_pkg, extra=("--project", project_id, "--new-document", "--metadata", str(ev_meta))
    )
    ev_vid = ev_pub["version_id"]

    # HTTP GET source-evidence + POST verification + GET verification history + GET assessments.
    shown_ev = product.data(
        "GET", f"/api/v1/versions/{ev_vid}/source-evidence?evidence_id=ev-retained-1", client=owner
    )
    assert shown_ev["evidence_id"] == "ev-retained-1"
    assert shown_ev["availability"] == "available"
    assert shown_ev["bytes_origin"] == "retained_snapshot"

    v_status, v_resp, _ = product.request(
        "POST",
        f"/api/v1/versions/{ev_vid}/source-evidence/ev-retained-1/verifications",
        client=owner,
        body={"expected_bytes_sha256": retained_sha256},
        headers={"Idempotency-Key": operation()},
    )
    assert v_status in (200, 201), v_resp
    assert v_resp["data"]["outcome"] == "matched"
    assert v_resp["data"]["bytes_origin"] == "retained_snapshot"
    assert v_resp["data"]["bytes_sha256"] == retained_sha256

    v_hist = product.data(
        "GET", f"/api/v1/versions/{ev_vid}/source-evidence-verifications?evidence_id=ev-retained-1", client=owner
    )
    assert len(v_hist["items"]) == 1 and v_hist["items"][0]["outcome"] == "matched"

    assessments = product.data("GET", f"/api/v1/versions/{ev_vid}/assessments", client=owner)
    assert "applicable" in assessments

    # CLI evidence show & verify parity.
    cli_shown = product.cli(
        ["evidence", "show", "--version", ev_vid, "--evidence", "ev-retained-1"], client=owner
    )["data"]
    assert cli_shown["availability"] == "available"
    assert cli_shown["bytes_origin"] == "retained_snapshot"

    cli_verified = product.cli(
        ["evidence", "verify", "--version", ev_vid, "--evidence", "ev-retained-1", "--expected-sha256", retained_sha256],
        client=owner,
    )["data"]["result"]
    assert cli_verified["outcome"] == "matched"
    assert cli_verified["bytes_sha256"] == retained_sha256


@pytest.mark.e2e_ui
def test_moved_single_port_renderer_delivery_protocol_without_trusted_ui(renderer_product, tmp_path):
    """M-05: Routine !deploy HTTP/UDS single-port /r/, /rd/, /__haeryong/loader.js protocol, dual CSP, deflection, Close, and principal-end."""
    product = renderer_product
    owner = product.owner("m05 renderer owner")
    meta = tmp_path / "m05-meta.json"
    meta.write_text(json.dumps({"content": {"default_page": "first.html"}}), encoding="utf-8")
    published = _import_pages(product, owner, tmp_path, "m05-src", extra=("--metadata", str(meta)))
    version_id = published["version_id"]

    # 1. render-bootstrap over cockpit UDS resolves default page & explicit page.
    boot_default = call(product, "GET", f"/api/v1/versions/{version_id}/render-bootstrap")[1]["data"]
    assert boot_default["default_page"] == "first.html"
    assert boot_default["selected_page"] == "first.html"
    boot_second = call(
        product, "GET", f"/api/v1/versions/{version_id}/render-bootstrap?page_path=second.html"
    )[1]["data"]
    assert boot_second["selected_page"] == "second.html"

    # 2. Register local & remote Gul shell origins under the headless local-only network config.
    local_shell = shell_entry(f"http://127.0.0.1:{port(exclude=(product.address,))}")
    remote_shell = shell_entry("https://gul-m05.invalid:18443", scope="remote")
    configure(product, owner, {"shell_origins": [local_shell, remote_shell]})
    cfg = product.data("GET", "/api/v1/configuration", client=owner)["configuration"]
    assert "remote_enabled" not in cfg["network"]

    # 3. Open published /r/{token}/... via cockpit UDS, verify HTTP delivery headers, dual CSP, Range, loader, and top-level deflection.
    ref_a = "gul:m05PrincipalAlpha01"
    hdr_a = render_headers(local_shell, ref_a)
    render_route = f"/api/v1/versions/{version_id}/render-sessions"
    st, opened_a, _ = call(product, "POST", render_route, body={}, headers=hdr_a | {"Idempotency-Key": operation()})
    assert st == 201
    base_a = opened_a["data"]["content_base_url"]
    assert base_a.startswith("/r/")

    r_st, r_hdrs, r_body = _http_raw(product, "GET", base_a + "first.html")
    assert r_st == 200 and b"First page" in r_body
    expected_csp = f"sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self' {local_shell['origin']}"
    assert r_hdrs["content-security-policy"] == expected_csp
    assert "allow-same-origin" not in r_hdrs["content-security-policy"]
    assert "9271" not in r_hdrs["content-security-policy"]
    assert r_hdrs["x-content-type-options"] == "nosniff"
    assert r_hdrs["cache-control"] == "no-store"
    assert r_hdrs["access-control-allow-origin"] == "*"
    assert "access-control-allow-credentials" not in r_hdrs

    # Range 206 on asset inside /r/{token}/.
    rg_st, _, rg_body = _http_raw(product, "GET", base_a + "asset.txt", headers={"Range": "bytes=0-9"})
    assert rg_st == 206 and rg_body == b"0123456789"

    # Shared /__haeryong/loader.js returns 200 with strict inert CSP and ACAO *.
    ld_st, ld_hdrs, ld_body = _http_raw(product, "GET", "/__haeryong/loader.js")
    assert ld_st == 200 and len(ld_body) > 100
    assert ld_hdrs["x-content-type-options"] == "nosniff"
    assert ld_hdrs["cache-control"] == "no-store"
    assert ld_hdrs["access-control-allow-origin"] == "*"

    # Direct top-level navigation to /r/{token}/first.html is deflected to daemon-owned sandboxed redirect to registered shell.
    nav_st, nav_hdrs, nav_body = _http_raw(
        product, "GET", base_a + "first.html",
        headers={"Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"},
    )
    assert nav_st == 200
    assert nav_hdrs["content-security-policy"] == "sandbox allow-scripts allow-top-navigation; frame-ancestors 'none'"
    assert local_shell["origin"].encode() in nav_body
    assert b"First page" not in nav_body
    assert base_a.encode() not in nav_body

    # Explicit Close immediately revokes /r/{token}/.
    assert call(product, "POST", f"{render_route}/{opened_a['data']['session_id']}/close", body={}, headers=hdr_a, raw=True)[:2] == (204, b"")
    assert _http_raw(product, "GET", base_a + "first.html")[0] == 403

    # Fresh session revoked immediately by UDS principal-end (204) while a different principal survives.
    ref_b = "gul:m05PrincipalBravo02"
    hdr_b = render_headers(local_shell, ref_b)
    base_a2 = call(product, "POST", render_route, body={}, headers=hdr_a | {"Idempotency-Key": operation()})[1]["data"]["content_base_url"]
    base_b = call(product, "POST", render_route, body={}, headers=hdr_b | {"Idempotency-Key": operation()})[1]["data"]["content_base_url"]
    assert _http_raw(product, "GET", base_a2 + "first.html")[0] == 200
    assert _http_raw(product, "GET", base_b + "first.html")[0] == 200
    socket_end(product, ref_a)
    assert _http_raw(product, "GET", base_a2 + "first.html")[0] == 403
    assert _http_raw(product, "GET", base_b + "first.html")[0] == 200

    # 4. Remote Draft Preview /rd/{token}/... (with network.remote_enabled: false), dual CSP, inert top-level 403, and post-Publish revocation.
    draft = create_local_draft(product, owner, tmp_path, {"index.html": "<!doctype html><h1>Draft Body</h1>"})
    rem_hdr = render_headers(remote_shell, "gul:m05RemotePrincipal")
    d_st, d_opened, _ = call(
        product, "POST", f"/api/v1/drafts/{draft['draft_id']}/render-sessions",
        body={"page_path": "index.html"},
        headers=rem_hdr | {"Idempotency-Key": operation(), "If-Match": draft["etag"]},
    )
    assert d_st == 201
    rd_base = d_opened["data"]["content_base_url"]
    assert rd_base.startswith("/rd/")
    assert "render_origin" not in d_opened["data"]

    rd_st, rd_hdrs, rd_body = _http_raw(product, "GET", rd_base + "index.html")
    assert rd_st == 200 and b"Draft Body" in rd_body
    expected_rd_csp = f"sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self' {remote_shell['origin']}"
    assert rd_hdrs["content-security-policy"] == expected_rd_csp
    assert "allow-same-origin" not in rd_hdrs["content-security-policy"]

    # Direct top-level navigation to /rd/{token}/index.html receives inert 403 text/plain with zero authored bytes.
    rd_nav_st, rd_nav_hdrs, rd_nav_body = _http_raw(
        product, "GET", rd_base + "index.html",
        headers={"Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"},
    )
    assert rd_nav_st == 403
    assert rd_nav_hdrs["content-type"].startswith("text/plain")
    assert b"Draft Body" not in rd_nav_body

    # Publish revokes /rd/{token}/ immediately.
    pub_st, pub_body, _ = call(
        product, "POST", f"/api/v1/drafts/{draft['draft_id']}/publish",
        body={}, headers={"Aquarium-Origin": "remote", "Idempotency-Key": operation(), "If-Match": draft["etag"]},
    )
    assert pub_st == 200 and pub_body["data"]["state"] == "published"
    assert _http_raw(product, "GET", rd_base + "index.html")[0] == 403

    # 5. Opaque Origin: null and retired Companion origins on /api/v1/* are unconditionally rejected.
    null_st, null_body, _ = product.request("GET", "/api/v1/projects", client=owner, headers={"Origin": "null"})
    assert null_st == 403 and null_body["error"]["code"] == "ORIGIN_REJECTED"

    # T-015-03-01 / T-015-03-04: Retired Companion cannot attach via pairing, cannot pass Companion origin, and cannot open a Companion render handoff.
    for retired_origin in ("http://127.0.0.1:9271", "wails://wails.localhost", "http://wails.localhost"):
        orig_st, orig_body, _ = product.request("GET", "/api/v1/capabilities", client=owner, headers={"Origin": retired_origin})
        assert orig_st == 403 and orig_body["error"]["code"] == "ORIGIN_REJECTED", retired_origin
    comp_st, comp_body, _ = product.request(
        "POST", render_route, client=owner, body={},
        headers={"Idempotency-Key": operation(), "Haeryong-Companion-Origin": "http://127.0.0.1:9271"},
    )
    assert comp_st == 403 and comp_body["error"]["code"] == "FORBIDDEN"
    pair_st, pair_body, _ = product.request(
        "POST", "/api/v1/auth/pairings", body={"device_label": "Old Companion", "origin": "http://127.0.0.1:9271"},
        headers={"Idempotency-Key": operation()},
    )
    assert pair_st == 404 and pair_body["error"]["details"]["reason"] == "browser_pairing_retired"

    # Unconfigured-shell top-level navigation to /r/{token}/first.html returns inert 403 (never redirecting to deleted /documents/... routes).
    ns_st, ns_body, _ = product.request(
        "POST", render_route, client=owner, body={}, headers={"Idempotency-Key": operation()},
    )
    assert ns_st == 201
    ns_base = ns_body["data"]["content_base_url"]
    ns_nav_st, ns_nav_hdrs, ns_nav_body = _http_raw(
        product, "GET", ns_base + "first.html",
        headers={"Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"},
    )
    assert ns_nav_st == 403
    assert ns_nav_hdrs["content-type"].startswith("text/plain")
    assert ns_nav_hdrs["content-security-policy"] == "sandbox; default-src 'none'; frame-ancestors 'none'"
    assert b"/documents/" not in ns_nav_body and b"First page" not in ns_nav_body
