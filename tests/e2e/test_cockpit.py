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
from .harness import Product, ensure_shared_artifact, operation, port, port_range
from .test_ai_off_viewer import AI_CAPABILITY_KEYS
from .test_copies import copy_cli
from .test_search import ready as wait_for_search_index

pytestmark = pytest.mark.e2e
DESCRIBE = "/aquarium/v1/describe"
OPERATIONS = "/aquarium/v1/operations"
PRINCIPAL_END = "/api/v1/render-delivery/principal-end"
CONFIGURATION = "/api/v1/configuration"
PLANS = CONFIGURATION + "/plans"
READER_ROUTE = "/cockpit/library/route/{document_id}/{version_id}"
SCHEMA_PIN = "d1123e440f7d380ed75114e5de1ed77ecc53314c0887bd4706f9498f900af03f"
MANIFEST_PIN = "cc9dfc8a3bbbeb0c784b2165828277b5689ad09e49fe97183bebbb92c9ba996c"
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


def test_socket_read_precondition_write_receipt_and_resumed_event_parity(renderer_product, tmp_path):
    product = renderer_product
    owner = product.owner()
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


def test_socket_ceiling_host_origin_and_passive_reads(renderer_product):
    product = renderer_product
    owner = product.owner()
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


def test_describe_exact_bytes_flags_and_no_ai(renderer_product):
    product = renderer_product
    owner = product.owner()
    pool = product.data("GET", CONFIGURATION, client=owner)["configuration"]["network"]["renderer_pool"]
    expected_local = sorted(f"http://127.0.0.1:{p}" for p in range(pool["base_port"], pool["base_port"] + pool["count"]))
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


def test_principal_end_rejects_loopback_tcp_bearer(renderer_product):
    product = renderer_product
    owner = product.owner()
    assert_refusal(product.request("POST", PRINCIPAL_END, client=owner, headers=I2), 403, "FORBIDDEN")
    for headers in ({}, {"Aquarium-Principal-Ref": "invalid"}):
        assert_refusal(call(product, "POST", PRINCIPAL_END, headers=headers), 400, "INVALID_REQUEST")
    conn = UnixHTTPConnection(cockpit_path(product))
    try:
        conn.putrequest("POST", PRINCIPAL_END)
        conn.putheader("Aquarium-Principal-Ref", I2["Aquarium-Principal-Ref"])
        conn.putheader("Aquarium-Principal-Ref", I2["Aquarium-Principal-Ref"])
        conn.endheaders()
        assert conn.getresponse().status == 400
    finally:
        conn.close()
    for _ in range(2):
        socket_end(product, I2["Aquarium-Principal-Ref"])


def test_shell_registry_local_authority_plan_commit_and_receipt_replays(renderer_product, tmp_path):
    product = renderer_product
    owner = product.owner()
    ordinary = configuration_request(product, owner, {"security": {"remember_device_default": False}})
    status, result, _ = call(product, "POST", PLANS, body=ordinary, headers={"Idempotency-Key": operation()})
    assert status == 200
    plan = result["data"]
    assert "shell_origins" not in plan["impact"]
    assert call(product, "POST", f"{PLANS}/{plan['plan_id']}/commit", body=commit_request(plan))[0] == 200

    shell = shell_entry(f"http://127.0.0.1:{port()}")
    changes = {"shell_origins": [shell], "security": {"remember_device_default": True}}
    before = product.data("GET", CONFIGURATION, client=owner)
    cursor = product.data("GET", "/api/v1/events?transport=poll", client=owner)["next_cursor"]
    mixed = configuration_request(product, owner, changes)
    key, alias = operation(), operation()
    headers = {"Idempotency-Key": key}
    assert_refusal(call(product, "POST", PLANS, body=mixed, headers=headers), 403, "FORBIDDEN")
    assert call(product, "GET", f"/api/v1/operations/{key}")[0] == 404
    assert product.data("GET", CONFIGURATION, client=owner) == before

    local_plan = product.data("POST", PLANS, client=owner, body=mixed, headers=headers)
    assert local_plan["impact"]["shell_origins"] == {"before": [], "after": [shell]}
    assert_refusal(call(product, "POST", PLANS, body=mixed, headers=headers), 403, "FORBIDDEN")
    route = f"{PLANS}/{local_plan['plan_id']}/commit"
    body = commit_request(local_plan)
    alias_header = {"Idempotency-Key": alias}
    assert_refusal(call(product, "POST", route, body=body, headers=alias_header), 403, "FORBIDDEN")
    assert product.request("GET", f"/api/v1/operations/{alias}", client=owner)[0] == 404
    assert product.request("GET", f"/api/v1/operations/{local_plan['plan_id']}", client=owner)[0] == 404
    assert product.data("GET", CONFIGURATION, client=owner) == before
    events = product.data("GET", "/api/v1/events?transport=poll", client=owner, headers={"Last-Event-ID": cursor})
    assert events["next_cursor"] == cursor

    applied = product.data("POST", route, client=owner, body=body, headers=alias_header)
    assert product.data("GET", CONFIGURATION, client=owner)["configuration"]["shell_origins"] == [shell]
    assert product.data("POST", route, client=owner, body=body) == applied
    for saved in ({}, alias_header):
        assert_refusal(call(product, "POST", route, body=body, headers=saved), 403, "FORBIDDEN")
    for receipt in (key, alias, local_plan["plan_id"]):
        assert_refusal(call(product, "GET", f"/api/v1/operations/{receipt}"), 403, "FORBIDDEN")

    # Apply the exact same registry delta via local CLI after returning to the
    # original registry through the same browser-facing local management API.
    configure(product, owner, {"shell_origins": []})
    changes_path = tmp_path / "registry.json"
    changes_path.write_text(json.dumps(changes), encoding="utf-8")
    cli_plan = product.cli(["config", "plan", str(changes_path)], client=owner)["data"]["result"]
    assert cli_plan["impact"]["shell_origins"] == {"before": [], "after": [shell]}
    product.cli(["config", "apply", cli_plan["plan_id"], "--expected-config-revision",
                 str(cli_plan["base_config_revision"]), "--confirmed"], client=owner)
    assert product.data("GET", CONFIGURATION, client=owner)["configuration"]["shell_origins"] == [shell]


def test_external_open_admission_receipts_and_principal_fence(renderer_product, tmp_path):
    product = renderer_product
    owner = product.owner()
    published = import_example(product, owner, tmp_path)
    version = published["version_id"]
    pool_base = port_range(8, exclude=(product.address,))
    set_network(product, owner, tmp_path, {"network": {"renderer_pool": {"base_port": pool_base, "count": 8}}})
    shell = shell_entry(f"http://127.0.0.1:{port(exclude=(product.address, *range(pool_base, pool_base + 8)))}")
    configure(product, owner, {"shell_origins": [shell]})
    route = f"/api/v1/versions/{version}/render-sessions"
    ledger = tmp_path / "app-state" / "origin-state" / "ledger.json"
    assert not ledger.exists()
    key = operation()
    headers = render_headers(shell) | {"Idempotency-Key": key}
    for fields, status, code, reason in (
        ({}, 400, "INVALID_REQUEST", None),
        (headers | {"Aquarium-Shell-Origin": shell["origin"] + "/evil"}, 400, "INVALID_REQUEST", None),
        (headers | {"Aquarium-Shell-Origin": shell["origin"] + ", " + shell["origin"]}, 400, "INVALID_REQUEST", None),
        (headers | {"Aquarium-Shell-Origin": "http://127.0.0.1:17300"}, 403, "FORBIDDEN", "shell_origin_unregistered"),
        (headers | {"Aquarium-Origin": "remote"}, 403, "FORBIDDEN", "shell_origin_scope_mismatch"),
    ):
        assert_refusal(call(product, "POST", route, headers=fields | {"Idempotency-Key": key}), status, code, reason)
        assert not ledger.exists()
        assert call(product, "GET", f"/api/v1/operations/{key}")[0] == 404
    conn = UnixHTTPConnection(cockpit_path(product))
    try:
        conn.putrequest("POST", route)
        for name, value in headers.items():
            conn.putheader(name, value)
        conn.putheader("Aquarium-Shell-Origin", shell["origin"])
        conn.endheaders()
        invalid = conn.getresponse()
        assert invalid.status == 400
        assert json.loads(invalid.read())["error"]["code"] == "INVALID_REQUEST"
    finally:
        conn.close()
    assert not ledger.exists()
    ref = headers["Aquarium-Principal-Ref"]
    disconnected = render_headers(shell, "gul:fixtureDisconnected123")
    socket_end(product, disconnected["Aquarium-Principal-Ref"])
    assert_refusal(call(product, "POST", route, headers=disconnected | {"Idempotency-Key": key}),
                   403, "FORBIDDEN", "render_principal_ended")
    assert not ledger.exists()

    status, result, _ = call(product, "POST", route, headers=headers)
    assert status == 201
    selected = result["data"]
    rendered = ledger.read_bytes()
    renew = route + "/" + selected["session_id"] + "/renew"
    wrong = render_headers(shell, "gul:fixtureOtherPrincipal123")
    assert_refusal(call(product, "POST", renew, headers=headers | {"Aquarium-Origin": "remote"}),
                   403, "FORBIDDEN", "shell_origin_scope_mismatch")
    unregistered = shell_entry("http://127.0.0.1:17300")
    assert_refusal(call(product, "POST", renew, headers=render_headers(unregistered)),
                   403, "FORBIDDEN", "shell_origin_unregistered")
    assert call(product, "POST", renew, headers=wrong)[0] == 404
    assert call(product, "POST", renew, headers=headers)[0] == 200
    assert call(product, "GET", f"/api/v1/operations/{key}", headers=wrong)[0] == 403
    assert call(product, "GET", f"/api/v1/operations/{key}", headers=headers)[1]["data"]["result_metadata"] == selected
    assert call(product, "POST", route, headers=headers)[1]["data"] == selected
    socket_end(product, ref)
    socket_end(product, ref)
    assert ledger.read_bytes() == rendered
    assert_refusal(call(product, "POST", route, headers=headers), 403, "FORBIDDEN", "render_principal_ended")
    assert call(product, "POST", renew, headers=headers)[0] == 409
    assert_refusal(call(product, "GET", f"/api/v1/operations/{key}", headers=headers),
                   409, "INVALID_TRANSITION", "render_session_closed")
    status, replacement, _ = call(product, "POST", route, headers=wrong | {"Idempotency-Key": operation()})
    assert status == 201
    replacement_renew = route + "/" + replacement["data"]["session_id"] + "/renew"
    configure(product, owner, {"shell_origins": []})
    assert_refusal(call(product, "POST", replacement_renew, headers=wrong),
                   403, "FORBIDDEN", "shell_origin_unregistered")


def wait_for_restart(product, previous):
    deadline = time.monotonic() + 35
    while time.monotonic() < deadline:
        try:
            status = product.cli(["service", "status"])["data"]
        except (AssertionError, KeyError, TypeError):
            time.sleep(0.1)
            continue
        if status.get("instance_id") not in (None, previous) and status.get("storage", {}).get("ready"):
            product.identities.append(status)
            return
        time.sleep(0.1)
    pytest.fail("controlled configuration restart did not become ready")


def set_network(product, owner, tmp_path, changes):
    current = product.cli(["service", "status"])["data"]["instance_id"]
    path = tmp_path / (operation() + ".json")
    path.write_text(json.dumps(changes), encoding="utf-8")
    plan = product.cli(["config", "plan", str(path)], client=owner)["data"]["result"]
    product.cli(["config", "apply", plan["plan_id"], "--expected-config-revision",
                 str(plan["base_config_revision"]), "--confirmed"], client=owner)
    wait_for_restart(product, current)


def test_describe_projects_active_mapping_and_sticky_ledger_without_allowlisting_renderer(renderer_product, tmp_path):
    product = renderer_product
    owner = product.owner()
    published = import_example(product, owner, tmp_path)
    version = published["version_id"]
    pool_base = port_range(8, exclude=(product.address,))
    set_network(product, owner, tmp_path, {"network": {"renderer_pool": {"base_port": pool_base, "count": 8}}})
    shell = shell_entry(f"http://127.0.0.1:{port(exclude=(product.address, *range(pool_base, pool_base + 8)))}")
    remote_shell = shell_entry("https://fixture-renderer.test", "remote")
    configure(product, owner, {"shell_origins": [shell, remote_shell]})
    cursor = product.data("GET", "/api/v1/events?transport=poll", client=owner)["next_cursor"]
    route = f"/api/v1/versions/{version}/render-sessions"
    status, opened, _ = call(product, "POST", route, headers=render_headers(shell) | {"Idempotency-Key": operation()})
    assert status == 201
    sticky = opened["data"]["render_origin"]
    sticky_port = urllib.parse.urlsplit(sticky).port
    ledger_event = {"type": "renderer_origin_binding", "id": version}
    event(product, cursor, expected="resource.invalidated", resource=ledger_event)
    shell_port = urllib.parse.urlsplit(shell["origin"]).port
    new_port = port()
    while new_port in (sticky_port, shell_port, product.address):
        new_port = port()
    mapped_origin = "https://fixture-renderer.test:17427"
    mapping = {"version_id": version, "origin": mapped_origin, "upstream": sticky, "reassignable": False}
    wrong_port = port()
    while wrong_port in (sticky_port, shell_port, new_port, product.address):
        wrong_port = port()
    local = sorted([sticky, f"http://127.0.0.1:{new_port}"])
    bindings = {"local": local, "upstream": [{"version_id": version, "origin": sticky}],
                "remote": [{"version_id": version, "origin": mapped_origin}]}
    def assert_describe(origins, by_kind):
        status, raw, _ = call(product, "GET", DESCRIBE, raw=True)
        assert status == 200
        data = json.loads(raw)
        assert data["content_origins"] == sorted(origins)
        assert data["content_origin_bindings"] == by_kind

    mismatched = mapping | {"upstream": f"http://127.0.0.1:{wrong_port}"}
    set_network(product, owner, tmp_path, {"network": {"renderer_pool": {"base_port": new_port, "count": 1},
                                                       "renderer_mappings": [mismatched]}})
    assert_describe(local, {"local": local, "upstream": [], "remote": []})
    key = operation()
    assert_refusal(call(product, "POST", route, headers=render_headers(remote_shell) | {"Idempotency-Key": key}),
                   503, "FEATURE_NOT_READY", "renderer_remote_ingress")
    assert call(product, "GET", f"/api/v1/operations/{key}")[0] == 404
    download = f"/api/v1/versions/{version}/file?path=first.html"
    status, payload, headers = product.request("GET", download, client=owner, raw=True)
    assert status == 200 and b"<h1>First</h1>" in payload
    assert next(value for name, value in headers.items() if name.lower() == "content-disposition").startswith("attachment")
    set_network(product, owner, tmp_path, {"network": {"renderer_mappings": [mapping]}})
    assert_describe(local + [mapped_origin], bindings)
    cursor = product.data("GET", "/api/v1/events?transport=poll", client=owner)["next_cursor"]
    assert call(product, "POST", route, headers=render_headers(remote_shell) | {"Idempotency-Key": operation()})[0] == 201
    event(product, cursor, expected="resource.invalidated", resource=ledger_event)
    assert_describe(local + [mapped_origin], bindings)
    set_network(product, owner, tmp_path, {"network": {"renderer_mappings": []}})
    assert_describe(local, {"local": local, "upstream": [], "remote": []})
    cursor = product.data("GET", "/api/v1/events?transport=poll", client=owner)["next_cursor"]
    configure(product, owner, {"shell_origins": [shell]})
    event(product, cursor, expected="policy.changed", resource={"type": "configuration", "id": "library"})
    for origin in local + [mapped_origin]:
        host = urllib.parse.urlsplit(origin).netloc
        for method, path, headers in (
            ("GET", "/api/v1/projects", {"Host": host}),
            ("GET", "/api/v1/projects", {"Origin": origin}),
            ("OPTIONS", "/api/v1/projects", {"Origin": origin, "Access-Control-Request-Method": "GET"}),
            ("POST", "/api/v1/auth/pairings", {"Origin": origin}),
        ):
            status, _, fields = product.request(method, path, client=owner, headers=headers, raw=True)
            assert status == 403
            assert not any(k.lower() == "access-control-allow-origin" for k in fields)
    invalid_registry = configuration_request(product, owner, {"shell_origins": [shell_entry(mapped_origin, "remote")]})
    assert_refusal(product.request("POST", PLANS, client=owner, body=invalid_registry), 400, "INVALID_REQUEST")


def test_two_live_external_cookies_make_top_level_inert(renderer_product, tmp_path):
    product = renderer_product
    owner = product.owner()
    target = import_example(product, owner, tmp_path)
    pool_base = port_range(8, exclude=(product.address,))
    set_network(product, owner, tmp_path, {"network": {"renderer_pool": {"base_port": pool_base, "count": 8}}})
    excluded = (product.address, *range(pool_base, pool_base + 8))
    shell_p1 = port(exclude=excluded)
    shell_p2 = port(exclude=(*excluded, shell_p1))
    shells = [shell_entry(f"http://127.0.0.1:{p}") for p in (shell_p1, shell_p2)]
    configure(product, owner, {"shell_origins": shells})
    route = f"/api/v1/versions/{target['version_id']}/render-sessions"
    cookies = []
    for index, shell in enumerate(shells):
        headers = render_headers(shell, f"gul:fixtureCookieRace{index:04d}")
        status, response, _ = call(product, "POST", route, headers=headers | {"Idempotency-Key": operation()})
        assert status == 201
        opened = response["data"]
        renderer = urllib.parse.urlsplit(opened["render_origin"])
        conn = http.client.HTTPConnection(renderer.hostname, renderer.port, timeout=10)
        try:
            conn.request("POST", "/__haeryong/handoff?page=%2Ffirst.html",
                         urllib.parse.urlencode({"secret": opened["handoff"]["secret"]}),
                         {"Origin": shell["origin"], "Content-Type": "application/x-www-form-urlencoded"})
            redeemed = conn.getresponse()
            assert redeemed.status == 200
            cookies.append(redeemed.getheader("Set-Cookie").split(";", 1)[0])
            redeemed.read()
        finally:
            conn.close()

    # Two simultaneous successful handoffs before the browser includes
    # either cookie can produce this ambiguous jar.
    conn = http.client.HTTPConnection(renderer.hostname, renderer.port, timeout=10)
    try:
        conn.request("GET", "/first.html?authored=1", headers={"Cookie": "; ".join(cookies),
                     "Sec-Fetch-Site": "none", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"})
        denied = conn.getresponse()
        assert denied.status == 403 and denied.getheader("Content-Type").startswith("text/plain")
        assert denied.read() == b"delivery denied\n"
    finally:
        conn.close()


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

    pool_base = port_range(8, exclude=(product.address,))
    set_network(product, owner, tmp_path, {"network": {"renderer_pool": {"base_port": pool_base, "count": 8}}})
    old_epoch = call(product, "GET", "/api/v1/capabilities")[1]["data"]["stream_epoch"]
    render_route = f"/api/v1/versions/{version}/render-sessions"
    shell = shell_entry(f"http://127.0.0.1:{port(exclude=(product.address, *range(pool_base, pool_base + 8)))}")
    configure(product, owner, {"shell_origins": [shell]})
    headers = render_headers(shell)
    open_status, opened, _ = call(product, "POST", render_route, body={}, headers=headers | {"Idempotency-Key": operation()})
    assert open_status == 201
    renew = render_route + "/" + opened["data"]["session_id"] + "/renew"
    assert call(product, "POST", renew, body={}, headers=headers)[0] == 200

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
