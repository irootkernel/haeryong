"""Production cockpit socket and pinned Gul interoperability on disposable profiles."""
import base64
import hashlib
import http.client
import json
import os
from pathlib import Path
import socket
import subprocess
import time
import zipfile

import pytest

from tests.contracts.test_cockpit_contract import (
    CONTRACTS, GUL_REVISION, STREAMS, endpoint_catalog,
)
from .harness import Product, ensure_shared_artifact, operation, port, port_range
from .test_ai_off_viewer import AI_CAPABILITY_KEYS
from .test_copies import copy_cli

pytestmark = pytest.mark.e2e
DESCRIBE = "/aquarium/v1/describe"
OPERATIONS = "/aquarium/v1/operations"
PRINCIPAL_END = "/api/v1/render-delivery/principal-end"
CONFIGURATION = "/api/v1/configuration"
PLANS = CONFIGURATION + "/plans"
READER_ROUTE = "/cockpit/library/route/{document_id}/{version_id}"
SCHEMA_PIN = "ad0b1d769f2dbaa7bf6cb4ef92101a61f438ae9aef4d634b5ab824c7f9328b91"
MANIFEST_PIN = "55afde5ab36f3fce476fd06111689a3a90ee921bc9456aaf115bf0857c7bb6ff"
I2 = {
    "Aquarium-Client": "gul/1.4.0", "Aquarium-Actor": "user", "Aquarium-Actor-Via": "gul",
    "Aquarium-Principal-Ref": "gul:syntheticCockpit123",
    "Aquarium-Request-Id": "syntheticRequest123", "Aquarium-Origin": "remote",
    "Aquarium-Shell-Origin": "https://shell.invalid", "Aquarium-Auth-Strength": "step-up",
    "Aquarium-Step-Up-At": "2026-12-03T00:00:00Z", "Aquarium-Context": "aq:gul:doc:1",
}


class UnixHTTPConnection(http.client.HTTPConnection):
    def __init__(self, path):
        super().__init__("localhost", timeout=10)
        self.path = path

    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX)
        self.sock.settimeout(self.timeout)
        self.sock.connect(str(self.path))


def cockpit_path(product):
    return product.data_dir / "cockpit" / "api.sock"


def call(product, method, path, *, body=None, headers=None, raw=False):
    connection = UnixHTTPConnection(cockpit_path(product))
    fields = dict(headers or {})
    if body is not None and not isinstance(body, bytes):
        body = json.dumps(body).encode()
        fields["Content-Type"] = "application/json"
    try:
        connection.request(method, path, body=body, headers=fields)
        response = connection.getresponse()
        payload = response.read()
        server_id = response.getheader("Haeryong-Request-Id")
        assert server_id
        if not raw and payload:
            payload = json.loads(payload)
            assert payload["request_id"] == server_id
        return response.status, payload, dict(response.getheaders())
    finally:
        connection.close()


def event(product, cursor, *, owner=None, expected=None, resource=None):
    if owner is None:
        connection = UnixHTTPConnection(cockpit_path(product))
        headers = {"Aquarium-Passive-Read": "1"}
    else:
        connection = http.client.HTTPConnection("127.0.0.1", product.address, timeout=10)
        headers = {"Authorization": "Bearer " + owner["token"], "Haeryong-Passive-Read": "1"}
    headers["Last-Event-ID"] = cursor
    try:
        connection.request("GET", "/api/v1/events", headers=headers)
        response = connection.getresponse()
        assert response.status == 200
        if owner is None:
            assert response.getheader("Haeryong-Request-Id")
        for _ in range(200):
            line = response.readline()
            assert line, "event stream ended before the expected frame"
            if line.startswith(b"id: "):
                event_id = line[4:].strip().decode()
                kind = response.readline()[7:].strip().decode()
                value = json.loads(response.readline()[6:])
                if (expected is None or kind == expected) and (resource is None or value.get("resource") == resource):
                    return event_id, kind, value
        pytest.fail("expected event was missing from the replay")
    finally:
        connection.close()


def import_example(product, owner, tmp_path):
    path = tmp_path / "source"
    path.mkdir()
    (path / "first.html").write_text("<h1>First</h1>", encoding="utf-8")
    (path / "second.html").write_text("<h1>Second</h1>", encoding="utf-8")
    return product.import_tree(owner, path)[2]


def create_local_draft(product, owner, tmp_path, files):
    project = product.data("GET", "/api/v1/projects", client=owner)["items"][0]["project_id"]
    opened = product.cli(
        ["authoring", "open", "--data-dir", str(product.data_dir),
         "--operation-id", operation(), "--project", project],
        client=owner,
    )["data"]
    root = Path(opened["absolute_path"])
    for rel, content in files.items():
        dest = root / rel
        dest.parent.mkdir(parents=True, exist_ok=True)
        dest.write_text(content, encoding="utf-8")
    lease = tmp_path / f"lease-{operation()}.json"
    lease.write_text(json.dumps(opened), encoding="utf-8")
    submitted = product.cli(
        ["authoring", "submit", "--data-dir", str(product.data_dir),
         "--operation-id", operation(), "--input", str(lease)],
        client=owner,
    )["data"]
    return submitted["draft"]


@pytest.mark.e2e_system
def test_socket_ceiling_host_origin_and_passive_reads(renderer_product):
    product = renderer_product
    owner = product.owner()
    assert product.request("GET", "/api/v1/projects", headers=I2)[0] == 401
    for method, path in (
        ("GET", "/local/v1/identity"),
        ("POST", "/local/v1/stop"),
        ("POST", "/api/v1/auth/pairings"),
        ("POST", "/api/v1/backup"),
        ("GET", "/api/v1/session"),
    ):
        status, payload, _ = call(product, method, path, headers=I2)
        assert status == 403 and payload["error"]["code"] == "FORBIDDEN"
    assert call(product, "GET", "/api/v1/projects", headers={"Host": "localhost:80"})[0] == 403
    before = product.data("GET", "/api/v1/session", client=owner)
    time.sleep(0.02)
    for headers in (
        {"Haeryong-Passive-Read": "1"},
        {"Aquarium-Passive-Read": "1"},
    ):
        assert call(product, "GET", "/api/v1/projects", headers=headers)[0] == 200
    assert product.data(
        "GET", "/api/v1/session", client=owner, headers={"Haeryong-Passive-Read": "1"},
    )["last_seen_at"] == before["last_seen_at"]


@pytest.mark.e2e_ui
def test_describe_exact_bytes_flags_and_no_ai(renderer_product):
    product = renderer_product
    expected_local = [product.endpoint]
    status, raw, _ = call(product, "GET", OPERATIONS, raw=True)
    assert status == 200
    assert raw == (CONTRACTS / "operation-manifest.json").read_bytes()
    assert hashlib.sha256(raw).hexdigest() == MANIFEST_PIN
    assert json.loads(raw)["errors"]

    advertised = call(product, "GET", DESCRIBE, raw=True)
    assert advertised[0] == 200
    describe = json.loads(advertised[1])
    active = call(product, "GET", "/api/v1/capabilities")[1]["data"]["features"]
    assert hashlib.sha256((CONTRACTS / "schema.json").read_bytes()).hexdigest() == SCHEMA_PIN
    assert active["context_refs"] is True
    assert describe == {
        "schema": "aquarium.describe/v1", "tool": "haeryong", "peer_check": "uid",
        "tool_version": product.cli(["version"])["data"]["binary"],
        "instance_id": product.identities[-1]["instance_id"], "manifest": OPERATIONS,
        "api": [{"base": "/api/v1", "contract": "json-schema-2020-12", "digest": "sha256:" + SCHEMA_PIN,
                 "envelope": "haeryong.v1"}],
        "events": [{"mode": "sse", "scope": "tool", "path": "/api/v1/events", "resync_event": "resync.required"}],
        "required_headers": [], "content_origins": expected_local,
        "native_ref_forms": [f"aq:haeryong:{kind}:<uuid>" for kind in ("document", "version", "job", "draft", "question")],
        "content_origin_bindings": {"local": expected_local, "upstream": [], "remote": []},
        "capabilities": sorted("features." + key for key, enabled in active.items() if enabled),
    }
    assert all("features." + key not in describe["capabilities"] for key in AI_CAPABILITY_KEYS)
    for path in ("/api/v1/providers", "/api/v1/generations", "/api/v1/scans"):
        method = "GET" if path.endswith("/providers") else "POST"
        status, failure, _ = call(product, method, path)
        assert status == 503 and failure["error"]["code"] == "FEATURE_NOT_READY"
        assert failure["error"]["details"]["reason"] == "ai_disabled"
    assert not (product.data_dir / "storage" / "owned-skills").exists()


@pytest.fixture(scope="session")
def cockpit_renderer_binary(binaries):
    root = Path(__file__).resolve().parents[2]
    env = os.environ | {"GOTOOLCHAIN": "local", "GOPROXY": "off", "GOSUMDB": "off"}

    def build_renderer(staging, _target):
        subprocess.run(
            ["go", "build", "-race", "-mod=readonly", "-tags", "haeryong_test_state",
             "-o", str(staging), "./cmd/haeryong"],
            cwd=root, env=env, check=True, timeout=120, capture_output=True,
        )

    return ensure_shared_artifact(binaries, "haeryong-cockpit-renderer", build_renderer)


@pytest.fixture
def renderer_product(cockpit_renderer_binary, tmp_path, monkeypatch):
    monkeypatch.setenv("HAERYONG_TEST_STATE_DIR", str(tmp_path / "app-state"))
    value = Product(cockpit_renderer_binary, tmp_path)
    try:
        value.initialize()
        value.start()
        yield value
    finally:
        value.close()


def shell_entry(origin, scope="local", route=READER_ROUTE):
    return {"origin": origin, "scope": scope, "reader_route_template": route}


def render_headers(shell, ref=I2["Aquarium-Principal-Ref"]):
    return {"Aquarium-Shell-Origin": shell["origin"], "Aquarium-Origin": shell["scope"],
            "Aquarium-Principal-Ref": ref}


def configuration_request(product, owner, changes):
    return {"scope": {"kind": "library"}, "changes": changes, "expected_config_revision":
            product.data("GET", CONFIGURATION, client=owner)["config_revision"]}


def commit_request(plan):
    return {"expected_config_revision": plan["base_config_revision"], "confirmed": True}


def configure(product, owner, changes):
    plan = product.data("POST", PLANS, client=owner, body=configuration_request(product, owner, changes),
                        headers={"Idempotency-Key": operation()})
    result = product.data("POST", f"{PLANS}/{plan['plan_id']}/commit", client=owner, body=commit_request(plan))
    return plan, result


def assert_refusal(response, status, code, reason=None):
    assert response[0] == status, (response[0], response[1].get("error", {}).get("code"))
    assert response[1]["error"]["code"] == code
    if reason:
        assert response[1]["error"]["details"]["reason"] == reason


def socket_end(product, ref):
    result = call(product, "POST", PRINCIPAL_END, headers={"Aquarium-Principal-Ref": ref}, raw=True)
    assert result[:2] == (204, b"")


def wait_for_restart(product, previous):
    deadline = time.monotonic() + 35
    while time.monotonic() < deadline:
        identity = product.probe_identity(timeout=2.0)
        if (
            identity is not None
            and identity.get("instance_id") not in (None, previous)
            and identity.get("storage", {}).get("ready") is True
        ):
            try:
                status, describe, _ = call(product, "GET", DESCRIBE)
            except (OSError, http.client.HTTPException, ValueError, KeyError, AssertionError):
                time.sleep(0.05)
                continue
            if status == 200 and describe.get("instance_id") == identity["instance_id"]:
                product.identities.append(identity)
                return
        time.sleep(0.05)
    pytest.fail("controlled configuration restart did not become ready")


def set_network(product, owner, tmp_path, changes):
    current = product.cli(["service", "status"])["data"]["instance_id"]
    path = tmp_path / (operation() + ".json")
    path.write_text(json.dumps(changes), encoding="utf-8")
    plan = product.cli(["config", "plan", str(path)], client=owner)["data"]["result"]
    product.cli(["config", "apply", plan["plan_id"], "--expected-config-revision",
                 str(plan["base_config_revision"]), "--confirmed"], client=owner)
    wait_for_restart(product, current)


@pytest.mark.e2e_system
def test_socket_restart_context_restore_events_delivery_and_status(renderer_product, tmp_path):
    product = renderer_product
    owner = product.owner()
    published = import_example(product, owner, tmp_path)
    version = published["version_id"]
    status = {"path": str(cockpit_path(product)), "state": "listening"}
    assert product.cli(["service", "status"])["data"]["cockpit"] == status
    assert product.cli(["status"], client=owner)["data"]["listener"]["cockpit"] == status
    assert cockpit_path(product).stat().st_mode & 0o777 == 0o600
    assert cockpit_path(product).parent.stat().st_mode & 0o777 == 0o700
    socket_path = cockpit_path(product)
    moved = socket_path.with_name("moved.sock")
    socket_path.rename(moved)
    try:
        unavailable = {"path": str(socket_path), "state": "unavailable"}
        assert product.cli(["service", "status"])["data"]["cockpit"] == unavailable
        assert product.cli(["status"], client=owner)["data"]["listener"]["cockpit"] == unavailable
    finally:
        moved.rename(socket_path)

    route = f"/api/v1/contexts?version_id={version}&input=direct"
    data = b"context survives restart"
    assert_refusal(
        call(product, "POST", route, body=data, headers={
            "Idempotency-Key": operation(), "Content-Type": "text/plain", **I2,
        }),
        403, "FORBIDDEN",
    )
    local_i2 = {**I2, "Aquarium-Origin": "local"}
    _, saved, _ = call(product, "POST", route, body=data, headers={
        "Idempotency-Key": operation(), "Content-Type": "text/plain", **local_i2,
    })
    context_url = "/api/v1/contexts/" + saved["data"]["context_ref"]
    binding = json.dumps(dict(version_id=version, page_path=None, render_instance_id=None)).encode()
    proof = {
        "Haeryong-Context-Binding": base64.urlsafe_b64encode(binding).decode().rstrip("="),
        "If-None-Match": '"sha256-' + hashlib.sha256(data).hexdigest() + '"',
    }
    assert call(product, "GET", context_url, headers=proof, raw=True)[0] == 304

    # Record an inline context receipt whose stored normalization must survive
    # a new daemon instance and replay from a different owner transport.
    annotation_url = f"/api/v1/versions/{version}/annotations"
    note = dict(page_path="first.html", region_id=None, page_query="", page_fragment="",
                selected_text="First", body="saved note", body_ref=None, context="inline context", context_ref=None)
    note_headers = {"Idempotency-Key": operation()}
    saved_note = call(product, "POST", annotation_url, body=note, headers=note_headers)
    assert saved_note[0] == 201

    product.stop(kill=True)
    assert cockpit_path(product).is_socket()
    product.start()
    assert call(product, "GET", context_url, headers=proof)[0] == 412
    assert call(product, "GET", context_url, raw=True)[1] == data
    assert product.data("POST", annotation_url, client=owner, body=note, headers=note_headers) == saved_note[1]["data"]

    old_epoch = call(product, "GET", "/api/v1/capabilities")[1]["data"]["stream_epoch"]
    render_route = f"/api/v1/versions/{version}/render-sessions"
    shell = shell_entry(f"http://127.0.0.1:{port(exclude=(product.address,))}")
    remote_shell = shell_entry("https://remote-gul.invalid:18443", scope="remote")
    configure(product, owner, {"shell_origins": [shell, remote_shell]})
    headers = render_headers(shell)
    open_key = operation()
    open_status, opened, _ = call(product, "POST", render_route, body={}, headers=headers | {"Idempotency-Key": open_key})
    assert open_status == 201
    assert opened["data"]["delivery"] == "single_port_opaque_sandbox"
    assert opened["data"]["content_base_url"].startswith("/r/")
    assert opened["data"]["render_origin"] == product.endpoint
    # F1: same-principal operation receipt returns non-secret metadata only (no raw capability token).
    op_status, op_payload, _ = call(product, "GET", f"/api/v1/operations/{open_key}", headers=headers)
    assert op_status == 200
    assert op_payload["data"]["result_metadata"]["session_id"] == opened["data"]["session_id"]
    assert "content_base_url" not in op_payload["data"]["result_metadata"]
    assert opened["data"]["content_base_url"] not in json.dumps(op_payload)
    # M2: Verify live cmd/haeryong/auth.go GuardRenderReceipt isolates receipts by principal.
    assert call(product, "GET", f"/api/v1/operations/{open_key}", headers=render_headers(shell, "gul:otherPrincipal999"))[0] == 403
    renew = render_route + "/" + opened["data"]["session_id"] + "/renew"
    assert call(product, "POST", renew, body={}, headers=headers)[0] == 200
    # 4-environment Gul single-gateway matrix (TASK-018-01): under network.remote_enabled == False,
    # Gul remote succeeds for published /r/ and draft /rd/ render sessions, POST /drafts/{id}/publish,
    # and POST /drafts/{id}/reject, while every remote:false operation is generically refused 403 FORBIDDEN.
    remote_headers = render_headers(remote_shell)
    remote_status, remote_opened, _ = call(product, "POST", render_route, body={}, headers=remote_headers | {"Idempotency-Key": operation()})
    assert remote_status == 201
    assert remote_opened["data"]["delivery"] == "single_port_opaque_sandbox"
    assert "render_origin" not in remote_opened["data"]

    # Non-AI draft creation -> DraftView metadata projection + remote /rd/ preview + renew + close + remote POST publish.
    draft_pub = create_local_draft(product, owner, tmp_path, {
        "a-guide.html": "<!doctype html><h1>Guide</h1>",
        "index.html": "<!doctype html><h1>Draft Index</h1>",
    })
    assert draft_pub["default_page"] == "index.html"
    assert draft_pub["title"]
    draft_render_route = f"/api/v1/drafts/{draft_pub['draft_id']}/render-sessions"
    d_open_status, d_opened, _ = call(
        product, "POST", draft_render_route,
        body={"page_path": "index.html"},
        headers=remote_headers | {"Idempotency-Key": operation(), "If-Match": draft_pub["etag"]},
    )
    assert d_open_status == 201
    assert d_opened["data"]["delivery"] == "single_port_opaque_sandbox"
    assert d_opened["data"]["content_base_url"].startswith("/rd/")
    assert "render_origin" not in d_opened["data"]
    d_sid = d_opened["data"]["session_id"]
    assert call(product, "POST", f"{draft_render_route}/{d_sid}/renew", body={}, headers=remote_headers)[0] == 200
    assert call(product, "DELETE", f"{draft_render_route}/{d_sid}", headers=remote_headers, raw=True)[0] == 204
    pub_status, pub_body, _ = call(
        product, "POST", f"/api/v1/drafts/{draft_pub['draft_id']}/publish",
        body={},
        headers={"Aquarium-Origin": "remote", "Idempotency-Key": operation(), "If-Match": draft_pub["etag"]},
    )
    assert pub_status == 200
    assert pub_body["data"]["state"] == "published"

    # Second non-AI draft -> remote POST /drafts/{id}/reject succeeds; cross-route PATCH reuse conflicts 409.
    draft_rej = create_local_draft(product, owner, tmp_path, {"alpha.html": "<!doctype html><h1>Reject me</h1>"})
    assert draft_rej["default_page"] == "alpha.html"
    rej_key = operation()
    rej_status, rej_body, _ = call(
        product, "POST", f"/api/v1/drafts/{draft_rej['draft_id']}/reject",
        body={},
        headers={"Aquarium-Origin": "remote", "Idempotency-Key": rej_key, "If-Match": draft_rej["etag"]},
    )
    assert rej_status == 200
    assert rej_body["data"]["state"] == "rejected"
    assert call(product, "GET", f"/api/v1/operations/{rej_key}", headers={"Aquarium-Origin": "remote"})[0] == 200
    assert_refusal(
        call(
            product, "PATCH", f"/api/v1/drafts/{draft_rej['draft_id']}",
            body={"action": "reject"},
            headers={"Aquarium-Origin": "local", "Idempotency-Key": rej_key, "If-Match": draft_rej["etag"]},
        ),
        409, "OPERATION_CONFLICT",
    )

    # Local-only PATCH /drafts/{id} receipt cannot be read over remote cockpit (F-02),
    # while local cockpit reads it cleanly.
    draft_local_patch = create_local_draft(product, owner, tmp_path, {"beta.html": "<!doctype html><h1>Patch me</h1>"})
    patch_key = operation()
    patch_status, patch_body, _ = call(
        product, "PATCH", f"/api/v1/drafts/{draft_local_patch['draft_id']}",
        body={"action": "reject"},
        headers={"Aquarium-Origin": "local", "Idempotency-Key": patch_key, "If-Match": draft_local_patch["etag"]},
    )
    assert patch_status == 200 and patch_body["data"]["state"] == "rejected"
    assert_refusal(
        call(product, "GET", f"/api/v1/operations/{patch_key}", headers={"Aquarium-Origin": "remote"}),
        403, "FORBIDDEN",
    )
    assert call(product, "GET", f"/api/v1/operations/{patch_key}", headers={"Aquarium-Origin": "local"})[0] == 200

    # Strict single-valued Aquarium-Origin validation (400 INVALID_REQUEST on malformed values).
    assert_refusal(call(product, "GET", "/api/v1/projects", headers={"Aquarium-Origin": "remote, local"}), 400, "INVALID_REQUEST")
    assert_refusal(call(product, "GET", "/api/v1/projects", headers={"Aquarium-Origin": "bogus"}), 400, "INVALID_REQUEST")

    # Generic !op.Remote refusal matrix under Aquarium-Origin: remote (403 FORBIDDEN before body/precondition parsing).
    sample_id = operation()
    for method, denied_path, denied_body in (
        ("PATCH", f"/api/v1/drafts/{sample_id}", {"action": "reject"}),
        ("POST", route, b"denied remote context"),
        ("POST", "/api/v1/uploads", {}),
        ("POST", "/api/v1/imports", {}),
        ("DELETE", f"/api/v1/sessions/{sample_id}", None),
        ("POST", PLANS, {}),
        ("POST", f"{PLANS}/{sample_id}/commit", {}),
        ("POST", PRINCIPAL_END, None),
    ):
        denied_headers = {"Aquarium-Origin": "remote"}
        if method in ("POST", "PATCH"):
            denied_headers["Idempotency-Key"] = operation()
        if isinstance(denied_body, bytes):
            denied_headers["Content-Type"] = "text/plain"
        assert_refusal(call(product, method, denied_path, body=denied_body, headers=denied_headers), 403, "FORBIDDEN")
    # F-09: Origin: null is rejected before cockpit routing on discovery and API paths.
    for null_path in (DESCRIBE, "/api/v1/documents"):
        assert_refusal(call(product, "GET", null_path, headers={"Origin": "null"}), 403, "ORIGIN_REJECTED")

    export = tmp_path / "scoped.zip"
    plan = copy_cli(product, owner, ["export", "plan", "--document", published["document_id"],
                                   "--versions", "all", "--records", "notes,review,references",
                                   "--format", "zip", "--destination", str(export)])["data"]["result"]
    outcome = copy_cli(product, owner, ["export", "create", plan["plan_id"]])["data"]["result"]
    product.job(owner, outcome["job_id"], timeout=90)
    with zipfile.ZipFile(export) as archive:
        assert all("audit" not in name and not name.endswith(".sqlite") for name in archive.namelist())
        for name in archive.namelist():
            assert I2["Aquarium-Principal-Ref"].encode() not in archive.read(name)

    destination = tmp_path / "backups"
    copied = copy_cli(product, owner, ["backup", "create", "--destination", str(destination)])["data"]["result"]
    product.job(owner, copied["job_id"], timeout=90)
    assert call(product, "GET", f'/api/v1/operations/{copied["operation_id"]}')[0] == 403

    product.stop()
    assert not cockpit_path(product).exists()
    plan = product.cli(["restore", "plan", "--input", str(destination / copied["set_id"])])["data"]
    product.cli(["restore", "apply", plan["plan_id"], "--confirm"])
    product.start()
    assert call(product, "POST", renew, body={}, headers=headers)[0] == 404
    resume, kind, frame = event(product, old_epoch + ":999999")
    assert kind == "resync.required" and frame["reason"] == "epoch_changed"
    assert frame["stream_epoch"] != old_epoch and frame["resume_cursor"] == resume


@pytest.mark.e2e_ui
def test_pinned_gul_reads_live_discovery(tmp_path, request):
    source = os.environ.get("HAERYONG_GUL_CONTRACT_SOURCE")
    if not source:
        if os.environ.get("HAERYONG_REQUIRED_TEST_STAGE") == "e2e":
            return  # The separate pinned compatibility run selects the checkout.
        pytest.skip("set HAERYONG_GUL_CONTRACT_SOURCE for the pinned consumer probe")
    product = request.getfixturevalue("renderer_product")
    gul = Path(source).resolve(strict=True)
    revision = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=gul, text=True).strip()
    assert revision == GUL_REVISION
    subprocess.run(["git", "diff", "--quiet", "HEAD", "--", "go.mod", "go.sum", "internal", "api"],
                   cwd=gul, check=True)
    for route, name in ((DESCRIBE, "describe"), (OPERATIONS, "manifest"), ("/api/v1/documents", "documents")):
        status, raw, _ = call(product, "GET", route, raw=True)
        assert status == 200
        (tmp_path / (name + ".json")).write_bytes(raw)
    index = []
    for method, path in endpoint_catalog():
        item = {"Method": method, "Path": path}
        if (method, path) in STREAMS:
            operation_id, media = STREAMS[method, path]
            item.update(OperationID=operation_id, Requests={media: {"Schema": {"type": "string"}}})
        index.append(item)
    (tmp_path / "index.json").write_text(json.dumps(index), encoding="utf-8")
    probe = tmp_path / "golang-probe.txt"
    probe.write_text(GUL_SOCKET_PROBE, encoding="utf-8")
    overlay = tmp_path / "overlay.json"
    target = gul / "internal/cockpit/contracts/haeryong_socket_probe_test.go"
    assert not target.exists()
    overlay.write_text(json.dumps({"Replace": {str(target): str(probe)}}), encoding="utf-8")
    env = os.environ | {
        "GOPROXY": "off", "GOSUMDB": "off", "GOTOOLCHAIN": "local", "GOWORK": "off",
        "HAERYONG_COCKPIT_RESPONSES": str(tmp_path), "HAERYONG_COCKPIT_CONTRACTS": str(CONTRACTS),
    }
    result = subprocess.run(
        ["go", "test", "-mod=readonly", "-count=1", "-overlay", str(overlay),
         "-run", "^TestHaeryongLiveSocketContracts$", "./internal/cockpit/contracts"],
        cwd=gul, env=env, capture_output=True, text=True, timeout=180, check=False,
    )
    assert result.returncode == 0, result.stdout + result.stderr

    supplemental = {
        "internal/cockpit/serviceclient": GUL_PRINCIPAL_PROBE,
        "internal/host": GUL_REDIRECT_PROBE,
    }
    replacements = {}
    for pkg, code in supplemental.items():
        fixture = tmp_path / (Path(pkg).name + "-probe.txt")
        fixture.write_text(code, encoding="utf-8")
        virtual = gul / pkg / "haeryong_t03_probe_test.go"
        assert not virtual.exists()
        replacements[str(virtual)] = str(fixture)
    overlay.write_text(json.dumps({"Replace": replacements}), encoding="utf-8")
    env["HAERYONG_COCKPIT_SOCKET"] = str(cockpit_path(product))
    if receipt := os.environ.get("HAERYONG_COCKPIT_BROWSER_RECEIPT"):
        browser = json.loads(Path(receipt).read_bytes())
        assert browser["passed"] is True
        env["HAERYONG_COCKPIT_LOGICAL_URL"] = browser["local_parent_lifecycle"]["redirect_url"]
    result = subprocess.run(
        ["go", "test", "-mod=readonly", "-count=1", "-overlay", str(overlay),
         "-run", "^TestHaeryongT03", *("./" + pkg for pkg in supplemental)],
        cwd=gul, env=env, capture_output=True, text=True, timeout=180, check=False,
    )
    assert result.returncode == 0, result.stdout + result.stderr


GUL_PRINCIPAL_PROBE = """
package serviceclient

import (
    "context"
    "encoding/json"
    "io"
    "net/http"
    "os"
    "path/filepath"
    "testing"

    "github.com/google/uuid"
    "github.com/rootkernel/gul/internal/cockpit/contracts"
    "github.com/rootkernel/gul/internal/domain"
)

func TestHaeryongT03VerifiedPrincipalCleanup(t *testing.T) {
    read := func(dir, file string) []byte {
        t.Helper()
        raw, err := os.ReadFile(filepath.Join(os.Getenv(dir), file))
        if err != nil { t.Fatal(err) }
        return raw
    }
    var operations []contracts.ContractOperation
    if err := json.Unmarshal(read("HAERYONG_COCKPIT_RESPONSES", "index.json"), &operations); err != nil { t.Fatal(err) }
    index := contracts.ManifestContract{
        Tool: domain.ToolHaeryong, Base: "/api/v1", Kind: "json-schema-2020-12", Operations: operations,
        Document: read("HAERYONG_COCKPIT_CONTRACTS", "schema.json"),
    }
    manifest, err := contracts.ReadManifest(read("HAERYONG_COCKPIT_RESPONSES", "manifest.json"), index)
    if err != nil { t.Fatal(err) }
    client, err := clientForEndpoint(domain.ToolHaeryong, Endpoint{Transport: UDS, SocketPath: os.Getenv("HAERYONG_COCKPIT_SOCKET")})
    if err != nil { t.Fatal(err) }
    defer client.CloseIdleConnections()
    client.operations = map[string]contracts.Operation{}
    client.errorProfile, client.operationErrors = contracts.ProfileHaeryong, manifest.Errors
    for _, op := range manifest.Operations { client.operations[op.ID] = op }
    id, err := client.PrincipalEndOperation()
    if err != nil || id != "render-principal-end" || !client.AllowsPrincipalCleanup(id, "") {
        t.Fatalf("principal end %q: %v", id, err)
    }
    const ref = "gul:offlinePinnedConsumer123"
    ctx := context.Background()
    terminal, err := client.CleanupPrincipal(ctx, id, ref, "", "", uuid.Nil)
    if err != nil || terminal != "" { t.Fatalf("cleanup %q: %v", terminal, err) }
    res, err := client.Do(ctx, id, Request{TrustedHeader: http.Header{PrincipalRefHeader: []string{ref}}})
    if err != nil { t.Fatal(err) }
    defer res.Body.Close()
    raw, err := io.ReadAll(res.Body)
    if err != nil || res.StatusCode != 204 || len(raw) != 0 { t.Fatal("duplicate cleanup must be empty 204") }
}
"""


GUL_REDIRECT_PROBE = """
package host

import (
    "net/http/httptest"
    "net/url"
    "os"
    "strings"
    "testing"
)

func TestHaeryongT03LogicalRedirect(t *testing.T) {
    const page = "deep/둘째 +%.html"
    const query = "page_query=authored%26value&x=a+b&x=%2F"
    const fragment = "anchor=%ED%95%9C%23"
    input := os.Getenv("HAERYONG_COCKPIT_LOGICAL_URL")
    if input == "" {
        q := url.Values{"page": {page}, "page_query": {query}, "page_fragment": {fragment}}
        input = "http://127.0.0.1:17425/cockpit/library/route/fixture_doc/fixture_version?" + q.Encode()
    }
    req := httptest.NewRequest("GET", input, nil)
    parts := strings.Split(strings.TrimPrefix(req.URL.Path, "/cockpit/library/route/"), "/")
    if len(parts) != 2 { t.Fatalf("not a logical Reader route: %s", req.URL.Path) }
    response := httptest.NewRecorder()
    libraryLogicalRedirect(response, req)
    destination, err := url.Parse(response.Header().Get("Location"))
    if err != nil || response.Code != 303 || destination.Path != "/cockpit/library/view" {
        t.Fatalf("logical redirect %d: %v", response.Code, err)
    }
    values := destination.Query()
    want := map[string]string{
        "document_id": parts[0], "version_id": parts[1], "page": page,
        "page_query": query, "page_fragment": fragment,
    }
    if len(values) != len(want) { t.Fatalf("unexpected selection fields: %v", values) }
    for key, value := range want {
        if len(values[key]) != 1 || values.Get(key) != value {
            t.Fatalf("selection %s: %q, expected %q", key, values[key], value)
        }
    }
}
"""


GUL_SOCKET_PROBE = """
package contracts

import (
    "encoding/json"
    "os"
    "path/filepath"
    "testing"

    "github.com/rootkernel/gul/internal/domain"
)

func TestHaeryongLiveSocketContracts(t *testing.T) {
    read := func(dir, file string) []byte {
        t.Helper()
        body, err := os.ReadFile(filepath.Join(os.Getenv(dir), file))
        if err != nil { t.Fatal(err) }
        return body
    }
    const responses = "HAERYONG_COCKPIT_RESPONSES"
    describe, err := ReadDescribe(read(responses, "describe.json"), domain.ToolHaeryong)
    if err != nil { t.Fatal(err) }
    api := describe.API[0]
    if api.Envelope != string(ProfileHaeryong) || describe.PeerCheck != "uid" {
        t.Fatal("unexpected describe transport or envelope")
    }
    var index []ContractOperation
    if err := json.Unmarshal(read(responses, "index.json"), &index); err != nil { t.Fatal(err) }
    manifest, err := ReadManifest(read(responses, "manifest.json"), ManifestContract{
        Tool: domain.ToolHaeryong, Base: api.Base, Kind: api.Contract, Operations: index,
        Document: read("HAERYONG_COCKPIT_CONTRACTS", "schema.json"),
    })
    if err != nil { t.Fatal(err) }
    if len(manifest.Operations) == 0 || len(manifest.Errors) == 0 { t.Fatal("missing operations or errors") }
    result, err := DecodeRead(ReadRegistration{
        Tool: domain.ToolHaeryong, ID: "library-documents", Profile: ProfileHaeryong,
        Schemas: []string{HaeryongLibrarySchema},
    }, ReadInput{HTTPStatus: 200, Body: read(responses, "documents.json")})
    if err != nil { t.Fatal(err) }
    projected, err := ProjectHaeryongLibrary(result)
    if err != nil || string(projected) != `{"items":[],"next_cursor":null}` {
        t.Fatalf("unexpected Library projection %s: %v", projected, err)
    }
}
"""
