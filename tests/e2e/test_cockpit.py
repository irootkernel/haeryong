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
import urllib.parse
import zipfile

import pytest

from tests.contracts.test_cockpit_contract import (
    CONTRACTS, GUL_REVISION, STREAMS, endpoint_catalog,
)
from .harness import Product, operation
from .test_ai_off_viewer import AI_CAPABILITY_KEYS, ai_off_product
from .test_copies import copy_cli
from .test_search import ready as wait_for_search_index

pytestmark = pytest.mark.e2e
DESCRIBE = "/aquarium/v1/describe"
OPERATIONS = "/aquarium/v1/operations"
SCHEMA_PIN = "df72f0f7ed9583786f1c3105210d56642723c1ac5146173ed5a40200f4612fac"
MANIFEST_PIN = "7638e47e7ceeb171944ec3bb7be1f2456fe4306913251ed26600deddca84ae4c"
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


def test_socket_read_precondition_write_receipt_and_resumed_event_parity(product, owner, tmp_path):
    published = import_example(product, owner, tmp_path)
    version = published["version_id"]
    wait_for_search_index(product, owner, version)
    search_path = "/api/v1/search?q=first&kind=page"
    status, search, _ = call(product, "GET", search_path)
    assert status == 200
    assert search["data"] == product.data("GET", search_path, client=owner)
    assert [item["page_path"] for item in search["data"]["items"]] == ["first.html"]

    route = f"/api/v1/versions/{version}/review"
    before = product.data("GET", "/api/v1/capabilities", client=owner)
    poll = product.data("GET", "/api/v1/events?transport=poll", client=owner)
    cursor = poll["next_cursor"]
    assert cursor.startswith(before["stream_epoch"] + ":")

    assert call(product, "GET", route, headers={"Origin": "https://outside.invalid"})[1]["data"] == product.data("GET", route, client=owner)
    key = operation()
    body = {"action": "complete", "state": "reviewed"}
    controls = {"Idempotency-Key": key, "If-None-Match": "*"}
    status, saved, _ = call(product, "PUT", route, body=body, headers=controls)
    assert status == 200
    assert saved["data"] == product.data("PUT", route, client=owner, body=body, headers=controls)
    assert call(product, "GET", f"/api/v1/operations/{key}")[1]["data"] == product.data(
        "GET", f"/api/v1/operations/{key}", client=owner,
    )
    assert len(product.data("GET", route + "/history", client=owner)["items"]) == 1
    review_event = {"type": "review", "id": version}
    assert event(product, cursor, expected="resource.invalidated", resource=review_event) == event(
        product, cursor, owner=owner, expected="resource.invalidated", resource=review_event,
    )

    # Preserve the exact query-bearing fingerprint in both directions.
    context_route = "/api/v1/contexts?" + urllib.parse.urlencode(
        {"version_id": version, "page_path": "first.html", "input": "direct"},
    )
    for first_socket in (True, False):
        key = operation()
        controls = {"Idempotency-Key": key, "Content-Type": "text/plain"}
        content = b"exact same context bytes"
        def over_socket():
            return call(product, "POST", context_route, body=content, headers=controls)

        def over_tcp():
            return product.request("POST", context_route, client=owner, body=content, headers=controls)

        if first_socket:
            left, right = over_socket(), over_tcp()
        else:
            right, left = over_tcp(), over_socket()
        assert left[0] == right[0] == 201
        assert left[1]["data"] == right[1]["data"]
        assert call(product, "GET", f"/api/v1/operations/{key}")[1]["data"]["original_status"] == 201
        changed = context_route.replace("first.html", "second.html")
        status, failure, _ = call(product, "POST", changed, body=content, headers=controls)
        assert status == 409 and failure["error"]["code"] == "OPERATION_CONFLICT"


def test_socket_ceiling_host_origin_and_passive_reads(product, owner):
    assert product.request("GET", "/api/v1/projects", headers=I2)[0] == 401
    for headers in ({}, I2):
        for method, path in (
            ("GET", "/local/v1/identity"),
            ("GET", "/api/v1/auth/pairings"),
            ("POST", "/api/v1/auth/pairings"),
            ("POST", "/api/v1/auth/pairings/unissued/approve"),
            ("POST", "/local/v1/workflow-grants"),
            ("POST", "/local/v1/copy-requests"),
            ("POST", "/api/v1/backup"),
            ("POST", "/api/v1/export"),
            ("POST", "/api/v1/restore"),
            ("POST", "/local/v1/stop"),
            ("GET", "/api/v1/session"),
            ("DELETE", "/api/v1/session"),
        ):
            status, payload, _ = call(product, method, path, headers=headers)
            assert status == 403 and payload["error"]["code"] == "FORBIDDEN"
    assert call(product, "GET", "/api/v1/projects", headers={"Host": "localhost:80"})[0] == 403
    before = product.data("GET", "/api/v1/session", client=owner)
    time.sleep(0.02)
    for headers in (
        {"Haeryong-Passive-Read": "1"},
        {"Aquarium-Passive-Read": "1"},
        {"Haeryong-Passive-Read": "1", "Aquarium-Passive-Read": "1"},
    ):
        assert call(product, "GET", "/api/v1/projects", headers=headers)[0] == 200
    for method, path, headers in (
        ("GET", "/api/v1/projects", {"Aquarium-Passive-Read": "0"}),
        ("GET", "/api/v1/projects", {"Aquarium-Passive-Read": "1, 1"}),
        ("GET", "/api/v1/projects", {"Haeryong-Passive-Read": "0", "Aquarium-Passive-Read": "1"}),
        ("POST", "/api/v1/projects", {"Aquarium-Passive-Read": "1"}),
        ("GET", "/api/v1/providers", {"Aquarium-Passive-Read": "1"}),
    ):
        status, failure, _ = call(product, method, path, headers=headers)
        assert status == 400 and failure["error"]["code"] == "INVALID_REQUEST"
    conn = UnixHTTPConnection(cockpit_path(product))
    try:
        conn.putrequest("GET", "/api/v1/projects")
        conn.putheader("Aquarium-Passive-Read", "1")
        conn.putheader("Aquarium-Passive-Read", "1")
        conn.endheaders()
        assert conn.getresponse().status == 400
    finally:
        conn.close()
    assert product.data(
        "GET", "/api/v1/session", client=owner, headers={"Haeryong-Passive-Read": "1"},
    )["last_seen_at"] == before["last_seen_at"]


def test_describe_exact_bytes_flags_and_no_ai(ai_off_product):
    product = ai_off_product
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
    assert describe == {
        "schema": "aquarium.describe/v1", "tool": "haeryong", "peer_check": "uid",
        "tool_version": product.cli(["version"])["data"]["binary"],
        "instance_id": product.identities[-1]["instance_id"], "manifest": OPERATIONS,
        "api": [{"base": "/api/v1", "contract": "json-schema-2020-12", "digest": "sha256:" + SCHEMA_PIN,
                 "envelope": "haeryong.v1"}],
        "events": [{"mode": "sse", "scope": "tool", "path": "/api/v1/events", "resync_event": "resync.required"}],
        "required_headers": [], "content_origins": [],
        "capabilities": sorted("features." + key for key, enabled in active.items() if enabled),
    }
    assert all("features." + key not in describe["capabilities"] for key in AI_CAPABILITY_KEYS)
    for path in ("/api/v1/providers", "/api/v1/generations", "/api/v1/scans"):
        method = "GET" if path.endswith("/providers") else "POST"
        status, failure, _ = call(product, method, path)
        assert status == 503 and failure["error"]["code"] == "FEATURE_NOT_READY"
        assert failure["error"]["details"]["reason"] == "ai_disabled"
    assert not product.canary_marker.exists()
    assert not (product.data_dir / "storage" / "owned-skills").exists()


@pytest.fixture(scope="session")
def cockpit_renderer_binary(binaries):
    binary = binaries / "haeryong-cockpit-renderer"
    root = Path(__file__).resolve().parents[2]
    env = os.environ | {"GOTOOLCHAIN": "local", "GOPROXY": "off", "GOSUMDB": "off"}
    subprocess.run(
        ["go", "build", "-race", "-mod=readonly", "-tags", "haeryong_test_state",
         "-o", str(binary), "./cmd/haeryong"],
        cwd=root, env=env, check=True, timeout=120, capture_output=True,
    )
    return binary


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
    _, saved, _ = call(product, "POST", route, body=data, headers={
        "Idempotency-Key": operation(), "Content-Type": "text/plain", **I2,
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
    open_status, opened, _ = call(product, "POST", render_route, body={}, headers={"Idempotency-Key": operation()})
    assert open_status == 201
    renew = render_route + "/" + opened["data"]["session_id"] + "/renew"
    assert call(product, "POST", renew, body={})[0] == 200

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
    assert call(product, "POST", renew, body={})[0] == 404
    resume, kind, frame = event(product, old_epoch + ":999999")
    assert kind == "resync.required" and frame["reason"] == "epoch_changed"
    assert frame["stream_epoch"] != old_epoch and frame["resume_cursor"] == resume


def test_pinned_gul_reads_live_discovery(tmp_path, request):
    source = os.environ.get("HAERYONG_GUL_CONTRACT_SOURCE")
    if not source:
        if os.environ.get("HAERYONG_REQUIRED_TEST_STAGE") == "e2e":
            return  # The separate pinned compatibility run selects the checkout.
        pytest.skip("set HAERYONG_GUL_CONTRACT_SOURCE for the pinned consumer probe")
    product = request.getfixturevalue("product")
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
