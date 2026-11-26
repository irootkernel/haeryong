"""Black-box E2E tests for default AI-OFF Plan/Report viewer mode and AI opt-in roundtrip.

Uses only public CLI/HTTP boundaries and a canary --provider-binary spy script that logs
arguments and exits 9 if ever executed. Zero live Codex calls and zero direct SQLite
mutations from tests; exercises only public HTTP/CLI boundaries.
"""
import hashlib
import json
from pathlib import Path
import shlex
import subprocess
import time
import urllib.parse
import uuid

import pytest
import yaml

from .harness import Product, digest, operation

pytestmark = pytest.mark.e2e

AI_CAPABILITY_KEYS = (
    "ai",
    "provider",
    "generation",
    "questions",
    "scans",
    "scheduler",
    "management_overlays",
)

NON_AI_CAPABILITY_KEYS = (
    "drafts",
    "document_purpose",
    "purpose_discovery",
    "resumable_uploads",
    "atomic_import",
    "cursor_files",
    "streamed_files",
    "byte_ranges",
    "source_verification",
    "search",
    "references",
    "backlinks",
    "review",
    "annotations",
    "revisit",
    "lifecycle",
    "purge",
    "backup",
)


@pytest.fixture
def ai_off_product(binaries, tmp_path):
    """Fresh daemon started with default AI OFF and a canary provider spy."""
    # Structural guard for --provider-binary: codex.Driver.binary() rejects
    # non-pinned SHA-256 hashes before exec and the CLI exposes no SHA-override
    # flag, so this canary marker proves zero exec invocations while AI-OFF
    # gating discrimination is proven by owned-skills/provider-spool absence,
    # 503 FEATURE_NOT_READY (ai_disabled) responses, and S2AIOFF01..04
    # scheduler-row assertions.
    marker = tmp_path / "canary-provider-invoked.log"
    canary = tmp_path / "codex-canary"
    canary.write_text(
        "#!/bin/sh\nprintf 'invoked %s\\n' \"$*\" >> " + shlex.quote(str(marker)) + "\nexit 9\n",
        encoding="utf-8",
    )
    canary.chmod(0o700)
    app = Product(binaries / "haeryong", tmp_path)
    app.canary_binary = canary
    app.canary_marker = marker
    try:
        app.initialize()
        app.start(provider_binary=canary)
        yield app
    finally:
        app.close()
        assert not marker.exists(), "canary provider binary must never be executed"


def _assert_ai_503(product, owner, method, path, *, body=None, headers=None, head=False):
    status, payload, resp_headers = product.request(
        method, path, client=owner, body=body, headers=headers, raw=head
    )
    assert status == 503, f"{method} {path}: expected 503, got {status} ({payload!r})"
    header_names = {k.lower() for k in resp_headers}
    assert "retry-after" not in header_names, f"{method} {path} must not set Retry-After"
    if head:
        assert payload == b"", f"HEAD {path} must return an empty body"
        return
    assert isinstance(payload, dict), f"{method} {path}: expected JSON error envelope"
    err = payload["error"]
    assert err["code"] == "FEATURE_NOT_READY", f"{method} {path}: {err}"
    assert err["retryable"] is False, f"{method} {path}: {err}"
    assert err["details"].get("reason") == "ai_disabled", f"{method} {path}: {err}"


def _run_cli_expect_ai_disabled(product, owner, args, *, include_data_dir=False):
    cmd = [product.binary, *args]
    if include_data_dir:
        cmd.extend(["--data-dir", str(product.data_dir)])
    cmd.extend(owner["flags"])
    proc = subprocess.run(cmd, text=True, capture_output=True, timeout=30)
    assert proc.returncode != 0, f"expected non-zero CLI exit for {args[:2]}"
    combined = (proc.stdout or "") + "\n" + (proc.stderr or "")
    assert "FEATURE_NOT_READY" in combined or "ai_disabled" in combined, (
        f"CLI {args[:2]} did not report FEATURE_NOT_READY/ai_disabled: {combined[:600]}"
    )


def _copy_cli(product, owner, args, code=0):
    proc = subprocess.run(
        [product.binary, *args, "--data-dir", str(product.data_dir), *owner["flags"]],
        text=True,
        capture_output=True,
        timeout=60,
    )
    wire = json.loads(proc.stdout) if proc.stdout.strip() else {}
    assert proc.returncode == code, {
        "command": args[:2],
        "expected": code,
        "actual": proc.returncode,
        "error": wire.get("error"),
    }
    return wire


def _wait_derived_jobs(product, owner, version_id, work_kind, timeout=90):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        jobs = [
            row
            for row in product.data("GET", "/api/v1/jobs?limit=200", client=owner)["items"]
            if row["kind"] == "derived_index"
            and (row.get("result") or {}).get("version_id") == version_id
            and (row.get("result") or {}).get("work_kind") == work_kind
        ]
        if jobs:
            states = [product.data("GET", "/api/v1/jobs/" + j["job_id"], client=owner) for j in jobs]
            assert not any(s["state"] in {"failed", "cancelled"} for s in states), states
            if all(s["state"] == "completed" for s in states):
                return states
        time.sleep(0.05)
    raise AssertionError(f"derived_index ({work_kind}) for version {version_id} did not complete")


def test_ai_off_default_startup_capabilities_status_zero_spawn_and_fail_closed_routes(
    ai_off_product, tmp_path
):
    product = ai_off_product
    owner = product.owner("AI-OFF default owner")

    # Zero AI startup side effects.
    assert not (product.data_dir / "storage" / "owned-skills").exists()
    assert not (product.data_dir / "storage" / "provider-spool").exists()
    assert not product.canary_marker.exists()

    # Configuration defaults to ai.enabled = false.
    cfg = product.data("GET", "/api/v1/configuration", client=owner)
    assert cfg["configuration"]["ai"] == {"enabled": False}

    # Capabilities: all 7 AI flags False, all 18 non-AI flags True.
    caps = product.data("GET", "/api/v1/capabilities", client=owner)
    features = caps["features"]
    for key in AI_CAPABILITY_KEYS:
        assert features.get(key) is False, f"AI capability {key} must be False under default AI OFF"
    for key in NON_AI_CAPABILITY_KEYS:
        assert features.get(key) is True, f"Non-AI capability {key} must be True under default AI OFF"

    # /api/v1/status reports honest ai_disabled provider and scheduler status.
    status_view = product.data("GET", "/api/v1/status", client=owner)
    provider_status = status_view["provider"]
    assert provider_status["enabled"] is False
    assert provider_status["available"] is False
    assert provider_status["reason"] == "ai_disabled"
    assert provider_status["generation_available"] is False
    assert provider_status["question_available"] is False
    scheduler_status = status_view["scheduler"]
    assert scheduler_status["available"] is False
    assert scheduler_status["reason"] == "ai_disabled"

    # GET / returns 200 serving built SPA shell HTML.
    root_status, root_html, _ = product.request("GET", "/", raw=True)
    assert root_status == 200
    assert b"<html" in root_html.lower()

    # Every AI HTTP route returns 503 FEATURE_NOT_READY (reason: ai_disabled), no Retry-After.
    sample_id = str(uuid.uuid4())
    _assert_ai_503(product, owner, "GET", "/api/v1/providers")
    _assert_ai_503(product, owner, "HEAD", "/api/v1/providers", head=True)

    for method, route in (
        ("POST", "/api/v1/generations"),
        ("POST", f"/api/v1/drafts/{sample_id}/retry"),
        ("POST", f"/api/v1/versions/{sample_id}/questions"),
        ("POST", "/api/v1/scans"),
        ("POST", f"/api/v1/findings/{sample_id}/decisions"),
        ("POST", f"/api/v1/overlays/{sample_id}/undo"),
        ("PUT", f"/api/v1/topic-assignments/{sample_id}"),
    ):
        _assert_ai_503(
            product,
            owner,
            method,
            route,
            body={},
            headers={"Idempotency-Key": operation()},
        )

    for route in (
        f"/api/v1/versions/{sample_id}/questions",
        f"/api/v1/questions/{sample_id}",
        f"/api/v1/questions/{sample_id}/answers",
        f"/api/v1/questions/{sample_id}/text",
        f"/api/v1/questions/{sample_id}/context",
        f"/api/v1/answers/{sample_id}",
        f"/api/v1/answers/{sample_id}/body",
        f"/api/v1/answers/{sample_id}/citations/0/source",
        f"/api/v1/jobs/{sample_id}/findings",
        f"/api/v1/jobs/{sample_id}/maintenance-report",
        f"/api/v1/jobs/{sample_id}/members",
        f"/api/v1/jobs/{sample_id}/items",
        f"/api/v1/versions/{sample_id}/related",
        "/api/v1/topic-assignments",
    ):
        _assert_ai_503(product, owner, "GET", route)
        _assert_ai_503(product, owner, "HEAD", route, head=True)

    # AI CLI commands fail non-zero with FEATURE_NOT_READY / ai_disabled.
    _run_cli_expect_ai_disabled(product, owner, ["providers", "status"])
    _run_cli_expect_ai_disabled(product, owner, ["scan", "--document", sample_id])

    project_id = caps["unfiled_project_id"]
    opened = _copy_cli(
        product,
        owner,
        ["authoring", "open", "--project", project_id, "--operation-id", operation()],
    )["data"]
    open_file = tmp_path / "open.json"
    open_file.write_text(json.dumps(opened), encoding="utf-8")
    released = _copy_cli(
        product,
        owner,
        ["authoring", "release", "--input", str(open_file), "--operation-id", operation()],
    )["data"]
    release_file = tmp_path / "release.json"
    release_file.write_text(json.dumps(released), encoding="utf-8")
    gen_req_file = tmp_path / "gen-req.json"
    gen_req_file.write_text(
        json.dumps(
            {
                "project_id": project_id,
                "intent": "draft",
                "provider_id": "codex",
                "prompt": "Must fail closed under AI OFF",
                "source_selection": {"selections": []},
            }
        ),
        encoding="utf-8",
    )
    _run_cli_expect_ai_disabled(
        product,
        owner,
        ["authoring", "generate", "--input", str(release_file), "--request-file", str(gen_req_file)],
        include_data_dir=True,
    )

    assert not product.canary_marker.exists()
    assert not (product.data_dir / "storage" / "owned-skills").exists()


def test_ai_off_full_plan_report_viewer_authoring_knowledge_and_backup_flow(
    ai_off_product, tmp_path
):
    product = ai_off_product
    owner = product.owner("AI-OFF workflow owner")

    # 1. Register a project.
    project_id = product.cli(
        ["projects", "register", "--name", "Viewer Plan Project"], client=owner
    )["data"]["result"]["project_id"]

    # 2. CLI import --metadata with purpose="plan" and a declared region.
    plan_dir = tmp_path / "plan-result"
    plan_dir.mkdir()
    (plan_dir / "plan.html").write_text(
        '<!doctype html><html><body><section id="plan-overview">'
        "<h1>Release Plan</h1><p>Unique planvieweralpha searchable milestone.</p>"
        "</section></body></html>",
        encoding="utf-8",
    )
    plan_meta = tmp_path / "plan-meta.json"
    plan_meta.write_text(
        json.dumps(
            {
                "document": {"title": "Release Plan", "purpose": "plan"},
                "regions": [
                    {
                        "id": "plan-overview",
                        "page_path": "plan.html",
                        "label": "Plan Overview",
                    }
                ],
            }
        ),
        encoding="utf-8",
    )
    _, _, plan_imported = product.import_tree(
        owner,
        plan_dir,
        extra=("--new-document", "--project", project_id, "--metadata", str(plan_meta)),
    )
    plan_doc_id = plan_imported["document_id"]
    plan_ver_id = plan_imported["version_id"]
    assert product.data("GET", f"/api/v1/documents/{plan_doc_id}", client=owner)["document_purpose"] == "plan"
    assert product.data("GET", f"/api/v1/versions/{plan_ver_id}", client=owner)["document_purpose"] == "plan"

    # 3. Direct HTTP upload -> PUT entries -> GET checkpoint -> POST /complete -> POST /api/v1/imports
    #    with inline metadata purpose="result_report".
    report_bytes = b"<!doctype html><html><body><h1>Execution Report</h1><p>Unique reportviewerbeta summary.</p></body></html>"
    upload_id = product.data(
        "POST",
        "/api/v1/uploads",
        client=owner,
        headers={"Idempotency-Key": operation()},
        body={
            "purpose": "result",
            "input_mode": "directory",
            "target": {"project_id": project_id, "document_id": None},
        },
    )["upload_id"]
    put_status, _, _ = product.request(
        "PUT",
        f"/api/v1/uploads/{upload_id}/entries?path=report.html&kind=file",
        client=owner,
        body=report_bytes,
        headers={
            "Content-Type": "application/octet-stream",
            "Haeryong-Upload-Offset": "0",
            "Haeryong-Upload-Length": str(len(report_bytes)),
            "Haeryong-Upload-Chunk-SHA256": digest(report_bytes),
            "Haeryong-Upload-Final": "true",
        },
    )
    assert put_status == 200
    checkpoint = product.data("GET", f"/api/v1/uploads/{upload_id}", client=owner)["checkpoint"]
    complete_cp = checkpoint | {
        "generation": checkpoint["generation"] + 1,
        "complete_input": True,
    }
    seal_accepted = product.data(
        "POST",
        f"/api/v1/uploads/{upload_id}/complete",
        client=owner,
        headers={"Idempotency-Key": operation()},
        body={"checkpoint": complete_cp},
    )
    product.job(owner, seal_accepted["job_id"], timeout=60)
    assert product.data("GET", f"/api/v1/uploads/{upload_id}", client=owner)["state"] == "sealed"

    import_accepted = product.data(
        "POST",
        "/api/v1/imports",
        client=owner,
        headers={"Idempotency-Key": operation()},
        body={
            "upload_id": upload_id,
            "project_id": project_id,
            "document_id": None,
            "base_version_id": None,
            "metadata": {"document": {"title": "Execution Report", "purpose": "result_report"}},
        },
    )
    report_imported = product.job(owner, import_accepted["job_id"], timeout=60)
    report_doc_id = report_imported["document_id"]
    report_ver_id = report_imported["version_id"]
    assert product.data("GET", f"/api/v1/documents/{report_doc_id}", client=owner)["document_purpose"] == "result_report"
    assert product.data("GET", f"/api/v1/versions/{report_ver_id}", client=owner)["document_purpose"] == "result_report"

    # 4. Non-AI local authoring + drafts + replace + publish + release with canonical purpose="decision_request".
    opened = _copy_cli(
        product,
        owner,
        ["authoring", "open", "--project", project_id, "--operation-id", operation()],
    )["data"]
    work_root = Path(opened["absolute_path"])
    (work_root / "decision.html").write_text(
        "<!doctype html><html><body><h1>Decision Request v1</h1></body></html>",
        encoding="utf-8",
    )
    open_file = tmp_path / "author-open.json"
    open_file.write_text(json.dumps(opened), encoding="utf-8")
    submitted = _copy_cli(
        product,
        owner,
        [
            "authoring",
            "submit",
            "--input",
            str(open_file),
            "--name",
            "Decision Request",
            "--document-purpose",
            "decision_request",
            "--operation-id",
            operation(),
        ],
    )["data"]
    draft = submitted["draft"]
    draft_id = draft["draft_id"]
    assert draft["document_purpose"] == "decision_request"
    assert any(row["draft_id"] == draft_id for row in product.data("GET", "/api/v1/drafts", client=owner)["items"])
    draft_detail = product.data("GET", f"/api/v1/drafts/{draft_id}", client=owner)
    assert draft_detail["draft_id"] == draft_id and draft_detail["state"] == "ready"
    draft_files = product.data(
        "GET", f"/api/v1/drafts/{draft_id}/files?revision={draft_detail['revision']}", client=owner
    )
    assert any(entry["path"] == "decision.html" for entry in draft_files["items"])

    submit_work_file = tmp_path / "author-submit-work.json"
    submit_work_file.write_text(json.dumps(submitted["work"]), encoding="utf-8")
    _copy_cli(
        product,
        owner,
        ["authoring", "release", "--input", str(submit_work_file), "--operation-id", operation()],
    )

    replace_dir = tmp_path / "decision-v2"
    replace_dir.mkdir()
    replaced_html = b"<!doctype html><html><body><h1>Decision Request v2</h1></body></html>"
    (replace_dir / "decision.html").write_bytes(replaced_html)
    product.cli(
        ["drafts", "replace", draft_id, "--input", str(replace_dir), "--operation-id", operation()],
        client=owner,
    )
    published_draft = product.cli(
        ["drafts", "publish", draft_id, "--operation-id", operation()], client=owner
    )["data"]["result"]
    published_ver_id = published_draft["published_version_id"]
    assert product.data("GET", f"/api/v1/versions/{published_ver_id}", client=owner)["document_purpose"] == "decision_request"

    file_status, file_bytes, _ = product.request(
        "GET", f"/api/v1/versions/{published_ver_id}/file?path=decision.html", client=owner, raw=True
    )
    assert file_status == 200 and file_bytes == replaced_html

    # 5. Search readiness + purpose-filtered document listing and search.
    for ver in (plan_ver_id, report_ver_id, published_ver_id):
        _wait_derived_jobs(product, owner, ver, "search")
    search_deadline = time.monotonic() + 30
    while True:
        all_search = product.data("GET", "/api/v1/search?q=&versions=all", client=owner)
        if all_search["index"]["state"] == "complete":
            break
        assert time.monotonic() < search_deadline, "search index did not reach complete state"
        time.sleep(0.05)

    plan_docs = product.data(
        "GET",
        "/api/v1/documents?" + urllib.parse.urlencode({"project_id": project_id, "document_purpose": "plan"}),
        client=owner,
    )["items"]
    report_docs = product.data(
        "GET",
        "/api/v1/documents?" + urllib.parse.urlencode({"project_id": project_id, "document_purpose": "result_report"}),
        client=owner,
    )["items"]
    assert {d["document_id"] for d in plan_docs} == {plan_doc_id}
    assert {d["document_id"] for d in report_docs} == {report_doc_id}

    plan_hits = product.data(
        "GET",
        "/api/v1/search?" + urllib.parse.urlencode({"q": "planvieweralpha", "document_purpose": "plan"}),
        client=owner,
    )["items"]
    assert any(hit["version_id"] == plan_ver_id for hit in plan_hits)
    report_hits = product.data(
        "GET",
        "/api/v1/search?" + urllib.parse.urlencode({"q": "planvieweralpha", "document_purpose": "result_report"}),
        client=owner,
    )["items"]
    assert report_hits == []

    # 6. References, backlinks, and non-AI index validate/rebuild.
    _wait_derived_jobs(product, owner, plan_ver_id, "references")
    ref_dir = tmp_path / "referrer-result"
    ref_dir.mkdir()
    (ref_dir / "summary.html").write_text(
        '<!doctype html><html><body><p id="summary-link">'
        '<a data-haeryong-reference="ref-plan">Links to plan overview</a>'
        "</p></body></html>",
        encoding="utf-8",
    )
    ref_meta = tmp_path / "ref-meta.json"
    ref_meta.write_text(
        json.dumps(
            {
                "document": {"title": "Summary Referrer", "purpose": "investigation"},
                "references": [
                    {
                        "id": "ref-plan",
                        "document_id": plan_doc_id,
                        "version_id": plan_ver_id,
                        "page_path": "plan.html",
                        "region_id": "plan-overview",
                        "from": {"page_path": "summary.html", "region_id": "summary-link"},
                        "label": "Plan link",
                    }
                ],
            }
        ),
        encoding="utf-8",
    )
    _, _, ref_imported = product.import_tree(
        owner,
        ref_dir,
        extra=("--new-document", "--project", project_id, "--metadata", str(ref_meta)),
    )
    ref_ver_id = ref_imported["version_id"]
    _wait_derived_jobs(product, owner, ref_ver_id, "references")

    outgoing = product.data("GET", f"/api/v1/versions/{ref_ver_id}/references", client=owner)
    assert outgoing["counts"]["edge_count"] == "1"
    resolved = product.data(
        "GET",
        f"/api/v1/versions/{ref_ver_id}/references/resolve?"
        + urllib.parse.urlencode({"reference_id": "ref-plan", "page_path": "summary.html", "region_id": "summary-link"}),
        client=owner,
    )
    assert resolved["resolution"] == "resolved"
    assert resolved["target"]["version_id"] == plan_ver_id
    assert resolved["target"]["region_id"] == "plan-overview"

    backlinks = product.data("GET", f"/api/v1/versions/{plan_ver_id}/backlinks", client=owner)
    assert backlinks["counts"]["edge_count"] == "1"
    assert backlinks["items"][0]["from"]["version_id"] == ref_ver_id

    validated = product.data(
        "GET", f"/api/v1/versions/{plan_ver_id}/indexes/validate?kind=references", client=owner
    )
    assert validated["state"] == "consistent"
    rebuilt = product.data(
        "POST",
        f"/api/v1/versions/{plan_ver_id}/indexes/rebuild",
        client=owner,
        body={"kind": "references"},
        headers={"Idempotency-Key": operation()},
    )
    assert len(rebuilt["job_ids"]) >= 1
    for job_id in rebuilt["job_ids"]:
        product.job(owner, job_id, timeout=60)

    # 7. Personal Review, anchored Notes (+ context stream), and Revisit.
    review_view = product.data(
        "PUT",
        f"/api/v1/versions/{plan_ver_id}/review",
        client=owner,
        body={"action": "complete", "state": "reviewed"},
        headers={"Idempotency-Key": operation(), "If-None-Match": "*"},
    )
    assert review_view["value"]["state"] == "reviewed"
    review_history = product.data("GET", f"/api/v1/versions/{plan_ver_id}/review/history", client=owner)
    assert len(review_history["items"]) == 1

    note_context_text = "Anchored AI-OFF context snapshot"
    note = product.data(
        "POST",
        f"/api/v1/versions/{plan_ver_id}/annotations",
        client=owner,
        headers={"Idempotency-Key": operation()},
        body={
            "page_path": "plan.html",
            "region_id": "plan-overview",
            "page_query": "",
            "page_fragment": "",
            "body": "Review milestone timeline",
            "body_ref": None,
            "selected_text": "Release Plan",
            "context": note_context_text,
            "context_ref": None,
        },
    )
    ctx_status, ctx_bytes, ctx_headers = product.request(
        "GET", f"/api/v1/annotations/{note['annotation_id']}/context?revision=1", client=owner, raw=True
    )
    assert ctx_status == 200 and ctx_bytes == note_context_text.encode("utf-8")
    ctx_etag = next(v for k, v in ctx_headers.items() if k.lower() == "etag")
    assert ctx_etag == '"sha256-' + hashlib.sha256(ctx_bytes).hexdigest() + '"'

    revisit = product.data(
        "PUT",
        f"/api/v1/documents/{plan_doc_id}/revisit",
        client=owner,
        body={"flag": True},
        headers={"Idempotency-Key": operation(), "If-None-Match": "*"},
    )
    assert revisit["exists"] is True and revisit["value"]["flag"] is True
    assert product.data("GET", f"/api/v1/documents/{plan_doc_id}/revisit", client=owner)["value"]["flag"] is True

    # 8. Host-local backup create + verify + status, and export create + verify.
    backup_dest = tmp_path / "backups"
    backup_accepted = _copy_cli(
        product,
        owner,
        ["backup", "create", "--destination", str(backup_dest), "--operation-id", operation()],
    )["data"]["result"]
    product.job(owner, backup_accepted["job_id"], timeout=90)
    backup_path = backup_dest / backup_accepted["set_id"]
    assert product.cli(["backup", "verify", "--input", str(backup_path)])["data"]["valid"] is True
    backup_status = product.data("GET", "/api/v1/status", client=owner)["backup"]
    assert backup_status["last_complete_verified"]["set_id"] == backup_accepted["set_id"]

    export_dest = tmp_path / "export-plan"
    export_plan = _copy_cli(
        product,
        owner,
        [
            "export",
            "plan",
            "--document",
            plan_doc_id,
            "--versions",
            "all",
            "--records",
            "notes,review,references",
            "--format",
            "directory",
            "--destination",
            str(export_dest),
        ],
    )["data"]["result"]
    export_accepted = _copy_cli(
        product,
        owner,
        ["export", "create", export_plan["plan_id"]],
    )["data"]["result"]
    product.job(owner, export_accepted["job_id"], timeout=90)
    assert product.cli(["export", "verify", "--input", str(export_dest)])["data"]["valid"] is True

    # Zero provider spawns and no owned-skills directory throughout.
    assert not product.canary_marker.exists()
    assert not (product.data_dir / "storage" / "owned-skills").exists()


def test_ai_off_to_on_to_off_controlled_restart_roundtrip(ai_off_product):
    product = ai_off_product
    owner = product.owner("AI roundtrip owner")
    initial_instance = product.cli(["service", "status"])["data"]["instance_id"]

    # (a) Before enabling AI: canary absent, owned-skills absent, /api/v1/providers -> 503 ai_disabled.
    assert not product.canary_marker.exists()
    assert not (product.data_dir / "storage" / "owned-skills").exists()
    _assert_ai_503(product, owner, "GET", "/api/v1/providers")

    # (b) Toggle false -> true via controlled restart.
    id_on, caps_on = product.set_ai_enabled(owner, True)
    assert id_on["instance_id"] != initial_instance
    for key in AI_CAPABILITY_KEYS:
        assert caps_on["features"].get(key) is True, f"AI capability {key} must be True after opt-in"
    st_on = product.data("GET", "/api/v1/status", client=owner)
    assert st_on["provider"]["enabled"] is True
    assert st_on["scheduler"]["available"] is True

    # Handler is live and pinned-SHA refusal precedes exec (0 canary invocations).
    prov_status, prov_body, _ = product.request("GET", "/api/v1/providers", client=owner)
    assert prov_status == 200
    assert prov_body["data"]["state"] == "unsupported_version"
    assert product.request("GET", "/api/v1/topic-assignments", client=owner)[0] == 200
    assert (product.data_dir / "storage" / "owned-skills").is_dir()
    assert not product.canary_marker.exists()

    # (c) Persisted ai.enabled: true survives clean stop/start.
    product.stop()
    restarted_id = product.start(provider_binary=product.canary_binary)
    assert product.data("GET", "/api/v1/configuration", client=owner)["configuration"]["ai"] == {"enabled": True}
    assert product.data("GET", "/api/v1/capabilities", client=owner)["features"]["ai"] is True
    assert not product.canary_marker.exists()

    # (d) Toggle true -> false via controlled restart.
    id_off, caps_off = product.set_ai_enabled(owner, False)
    assert id_off["instance_id"] != restarted_id["instance_id"]
    for key in AI_CAPABILITY_KEYS:
        assert caps_off["features"].get(key) is False, f"AI capability {key} must be False after opt-out"
    assert caps_off["features"].get("drafts") is True

    _assert_ai_503(product, owner, "GET", "/api/v1/providers")
    _assert_ai_503(product, owner, "GET", "/api/v1/topic-assignments")
    _assert_ai_503(
        product,
        owner,
        "POST",
        "/api/v1/scans",
        body={},
        headers={"Idempotency-Key": operation()},
    )
    assert not product.canary_marker.exists()


def test_ai_off_legacy_config_without_ai_key_compatibility(ai_off_product, tmp_path):
    product = ai_off_product
    owner = product.owner("Legacy YAML owner")
    cfg0 = product.data("GET", "/api/v1/configuration", client=owner)
    rev0 = cfg0["config_revision"]

    exported_yaml = tmp_path / "exported.yaml"
    product.cli(["config", "export", "--output", str(exported_yaml)], client=owner)
    parsed = yaml.safe_load(exported_yaml.read_text(encoding="utf-8"))
    assert "ai" in parsed
    parsed.pop("ai")
    parsed["security"]["pairing_expiry_seconds"] = 180

    legacy_yaml = tmp_path / "legacy-no-ai.yaml"
    legacy_yaml.write_text(yaml.safe_dump(parsed, sort_keys=False), encoding="utf-8")

    plan = product.cli(
        ["config", "plan", "--file", str(legacy_yaml), "--expected-config-revision", str(rev0)],
        client=owner,
    )["data"]["result"]
    assert plan["impact"]["controlled_restart_required"] is False
    assert plan["impact"]["ai"] == {"enabled": False, "changed": False}

    applied = product.cli(
        [
            "config",
            "apply",
            plan["plan_id"],
            "--expected-config-revision",
            str(plan["base_config_revision"]),
            "--confirmed",
        ],
        client=owner,
    )["data"]["result"]
    assert applied["config_revision"] == rev0 + 1

    product.stop()
    product.start(provider_binary=product.canary_binary)

    caps = product.data("GET", "/api/v1/capabilities", client=owner)
    assert caps["features"]["ai"] is False
    cfg_after = product.data("GET", "/api/v1/configuration", client=owner)
    assert cfg_after["configuration"]["security"]["pairing_expiry_seconds"] == 180
    assert cfg_after["configuration"]["ai"] == {"enabled": False}
    _assert_ai_503(product, owner, "GET", "/api/v1/providers")
    assert not product.canary_marker.exists()
    assert not (product.data_dir / "storage" / "owned-skills").exists()
