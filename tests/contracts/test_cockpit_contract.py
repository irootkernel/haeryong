"""Contract vectors for the Haeryong service profile of Aquarium interface set v1."""

from collections import Counter
from copy import deepcopy
from hashlib import sha256
import json
import os
from pathlib import Path
import re
import subprocess

import pytest


pytestmark = pytest.mark.integration
CONTRACTS = Path(__file__).resolve().parent
ROOT = CONTRACTS.parents[1]
GUL_REVISION = "057ea9ca09c8bb7669deb51ec293d7725afe6006"
PINNED_FILES = (
    "operation-manifest.json", "response-sensitivity.json", "test_cockpit_contract.py",
)
CLASSES = frozenset("read read_with_effect action destructive admin_config local_only".split())
ACTIONS = frozenset(
    "empty retry refresh reconcile fix_request denied unavailable target_missing "
    "target_incompatible incompatible operator_repair".split()
)
IDEMPOTENCY = frozenset("none natural key-optional key-required key-replay-only".split())
EFFECTS = frozenset("first-fetch read-receipt active-probe network provider-network".split())
OP_FIELDS = frozenset(
    "id operation method path class remote actor effects blocking requires cost idempotency "
    "outcome_lookup body response request_headers response_headers principal_bound principal_end "
    "shape preconditions confirm".split()
)
ROUTE_ROW = re.compile(r"^\| `([A-Z/]+) (/(?:api|local)/v1/[^ `]+)` \|", re.M)
METHODS = frozenset("GET HEAD POST PUT PATCH DELETE".split())
STREAMS = {
    ("PUT", "/api/v1/uploads/{id}/entries"): ("upload-entry-put", "application/octet-stream"),
    ("POST", "/api/v1/contexts"): ("context-create", "application/json"),
}
AI_SPENDERS = {
    ("POST", "/api/v1" + path) for path in (
        "/generations", "/versions/{id}/questions", "/scans", "/jobs/{id}/resume", "/drafts/{id}/retry",
    )
}


def unique_object(pairs):
    obj = {}
    for key, value in pairs:
        if key in obj:
            raise ValueError(f"duplicate JSON key {key}")
        obj[key] = value
    return obj


def strict_json(raw):
    return json.loads(raw, object_pairs_hook=unique_object)


def vector(filename):
    return strict_json((CONTRACTS / filename).read_bytes())


def route(operation):
    return operation["method"], operation["path"]


def endpoint_catalog():
    source = (ROOT / "docs/contracts/http-api.md").read_text(encoding="utf-8")
    catalog = source.split("## Endpoint catalog\n", 1)[1].split("\n## ", 1)[0]
    tables = catalog.split("\n### Infrastructure outside the manifest", 1)[0]
    rows = ROUTE_ROW.findall(tables)
    assert len(rows) == sum(line.startswith("| `") for line in tables.splitlines())
    routes = [(method, path) for methods, path in rows for method in methods.split("/")]
    assert Counter(routes) == Counter(set(routes))
    return routes


def check_route_parity(catalog, operations):
    want, actual = Counter(catalog), Counter(map(route, operations))
    assert actual == want, f"missing {want - actual}, extra {actual - want}"


def closed_fields(obj, allowed):
    assert isinstance(obj, dict) and set(obj) <= set(allowed), f"unknown policy key in {obj}"


def valid_path(path):
    return path.startswith(("/api/v1/", "/local/v1/")) and not set(path) & set("?#\\\x00\r\n\t ")


def check_manifest(raw, catalog):
    """Always-run wire guard for the selected subset of the pinned Gul reader."""
    manifest = strict_json(raw)
    assert set(manifest) == {"schema", "tool", "api", "operations", "errors"}
    assert (manifest["schema"], manifest["tool"], manifest["api"]) == (
        "aquarium.operation-manifest/v1", "haeryong", "/api/v1",
    )
    ids = set()
    for op in manifest["operations"]:
        closed_fields(op, OP_FIELDS)
        assert op["id"] and op["id"] not in ids
        ids.add(op["id"])
        assert op["method"] in METHODS and valid_path(op["path"])
        assert type(op["remote"]) is bool and op["class"] in CLASSES
        assert op.get("actor", "user") in {"user", "project", "either"}
        assert op["class"] != "local_only" or op["remote"] is False
        assert op["class"] != "read_with_effect" or op.get("effects")
        assert all(effect in EFFECTS for effect in op.get("effects", []))
        for flag in ("blocking", "principal_bound", "principal_end"):
            if flag in op:
                assert type(op[flag]) is bool
        if "requires" in op:
            assert isinstance(op["requires"], str) and re.fullmatch(r"features\.[a-z_0-9]+", op["requires"])
        assert "cost" not in op or op["cost"] == "provider"
        if "idempotency" in op or op["class"] not in {"read", "local_only"}:
            assert op.get("idempotency") in IDEMPOTENCY
        for field in ("body", "response"):
            assert op[field] in {"none", "json", "stream"}
        for field in ("request_headers", "response_headers"):
            assert all(isinstance(name, str) and name for name in op.get(field, []))
        for pre in op.get("preconditions", []):
            closed_fields(pre, {"in", "name"})
            assert pre["in"] in {"body", "header", "query"} and pre["name"]
        if "confirm" in op:
            closed_fields(op["confirm"], {"plan", "impact_field"})
            assert op["confirm"]["plan"] and op["confirm"]["impact_field"]
        if "shape" in op:
            closed_fields(op["shape"], {"content_type", "variant"})
            operation, media = STREAMS[route(op)]
            assert op["operation"] == operation and op["shape"] == {"content_type": media}
        if "outcome_lookup" in op:
            assert isinstance(op["outcome_lookup"], str)
    check_route_parity(catalog, manifest["operations"])

    codes = set()
    for row in manifest["errors"]:
        assert set(row) == {"code", "http_status", "action_class", "retryable"}
        assert row["code"] and row["code"] not in codes
        codes.add(row["code"])
        assert type(row["http_status"]) is int and 100 <= row["http_status"] <= 599
        assert type(row["retryable"]) is bool and row["action_class"] in ACTIONS
    return manifest


def manifest_variants(raw):
    manifest = strict_json(raw)
    changed = deepcopy(manifest)
    entry = next(op for op in changed["operations"] if "confirm" in op)
    entry["confirm"]["unknown"] = "nested-policy"
    yield "nested-unknown", json.dumps(changed)
    yield "duplicate-key", raw.decode().replace('"tool": "haeryong"', '"tool": "haeryong", "tool": "haeryong"', 1)
    changed = deepcopy(manifest)
    entry = next(op for op in changed["operations"] if route(op) in AI_SPENDERS)
    entry["requires"] = ["features.ai"]
    yield "array-requires", json.dumps(changed)
    changed = deepcopy(manifest)
    entry = next(op for op in changed["operations"] if op["class"] == "action")
    del entry["idempotency"]
    yield "missing-idempotency", json.dumps(changed)
    changed = deepcopy(manifest)
    changed["operations"][0]["path"] += "?query=value"
    yield "query-in-path", json.dumps(changed)
    changed = deepcopy(manifest)
    changed["errors"].append(deepcopy(changed["errors"][0]))
    yield "duplicate-static-error", json.dumps(changed)


def test_gul_manifest_wire_compatibility():
    raw = (CONTRACTS / "operation-manifest.json").read_bytes()
    manifest = check_manifest(raw, endpoint_catalog())

    for op in manifest["operations"]:
        if op["method"] == "HEAD":
            assert op["response"] == "none"
        if op["path"].startswith(("/local/v1/", "/api/v1/auth/pairings")):
            assert (op["class"], op["remote"]) == ("local_only", False)
        if op["class"] == "admin_config":
            assert op["remote"] is False
        if op.get("outcome_lookup"):
            lookup = next(other for other in manifest["operations"] if other["id"] == op["outcome_lookup"])
            assert route(lookup) == ("GET", "/api/v1/operations/{operation_id}")

    for _, invalid in manifest_variants(raw):
        with pytest.raises((AssertionError, ValueError)):
            check_manifest(invalid, endpoint_catalog())


@pytest.mark.parametrize("drift", [
    "missing", "extra", "method", "liveness", "head-pairings", "head-session", "head-sessions",
    "head-events", "head-uploads", "head-verification-query", "head-verification-path",
])
def test_endpoint_catalog_rejects_one_sided_drift(drift):
    catalog = endpoint_catalog()
    operations = vector("operation-manifest.json")["operations"]
    if drift == "missing":
        operations.pop()
    elif drift == "method":
        operations[0]["method"] = "POST"
    elif drift == "extra":
        operations.append({"method": "GET", "path": "/api/v1/unregistered"})
    elif drift == "liveness":
        operations.append({"method": "GET", "path": "/api/v1/health/live"})
    else:
        forbidden = {
            "pairings": "/auth/pairings", "session": "/session", "sessions": "/sessions",
            "events": "/events", "uploads": "/uploads/{id}/entries",
            "verification-query": "/versions/{id}/source-evidence-verifications",
            "verification-path": "/versions/{id}/source-evidence/{evidence_id}/verifications",
        }
        operations.append({"method": "HEAD", "path": "/api/v1" + forbidden[drift.removeprefix("head-")]})
    with pytest.raises(AssertionError, match="missing .*extra"):
        check_route_parity(catalog, operations)


def test_cockpit_classification_and_confirmation():
    ops = {route(op): op for op in vector("operation-manifest.json")["operations"]}
    assert {pair for pair, op in ops.items() if op.get("cost") == "provider"} == AI_SPENDERS
    for pair in AI_SPENDERS:
        op = ops[pair]
        assert (op["class"], op["requires"], op["remote"]) == ("action", "features.ai", True)
    commits = {
        "/api/v1/lifecycle-plans/{id}/commit": ("/api/v1/documents/{id}/lifecycle-plans", "destructive", True),
        "/api/v1/configuration/plans/{id}/commit": ("/api/v1/configuration/plans", "admin_config", False),
    }
    assert {path for (_, path), op in ops.items() if "confirm" in op} == set(commits)
    for commit_path, (create_path, cls, remote) in commits.items():
        entry = ops["POST", commit_path]
        plan = ops["POST", create_path]
        assert (entry["class"], entry["remote"]) == (cls, remote)
        assert plan["remote"] is remote and plan["class"] == ("action" if remote else cls)
        assert entry["confirm"] == {"plan": plan["id"], "impact_field": "impact"}
    assert {pair for pair, op in ops.items() if op["class"] == "destructive" and op["remote"]} == {
        ("DELETE", "/api/v1/annotations/{id}"), ("POST", "/api/v1/lifecycle-plans/{id}/commit"),
    }

    renders = {pair: op for pair, op in ops.items() if "/render-sessions" in pair[1]}
    assert len(renders) == 6
    cleanup = [op for op in ops.values() if op.get("principal_end", False)]
    assert len(cleanup) == 1
    assert cleanup[0] == {
        "id": "render-principal-end", "method": "POST", "path": "/api/v1/render-delivery/principal-end",
        "class": "action", "actor": "user", "remote": False, "body": "none", "response": "none",
        "idempotency": "natural", "preconditions": [], "request_headers": ["Aquarium-Principal-Ref"],
        "principal_end": True,
    }
    for (method, path), op in renders.items():
        version = path.startswith("/api/v1/versions/")
        opens = path.endswith("/render-sessions")
        closes = path.endswith("/close") or path.endswith("/render-sessions/{session_id}")
        assert method == ("DELETE" if closes and not version else "POST")
        assert (op["class"], op["remote"]) == ("action", True)
        assert op["response"] == ("none" if closes else "json")
        assert op.get("principal_bound", False) == opens and "confirm" not in op
        if opens and not version:
            assert op["body"] == "json"
            assert op["preconditions"] == [{"in": "header", "name": "If-Match"}]
            assert op["request_headers"] == ["If-Match"]
        else:
            assert op["body"] == "none" and not op.get("preconditions")
    for pair, (operation, media) in STREAMS.items():
        op = ops[pair]
        assert (op["body"], op["response"], op["remote"]) == ("stream", "json", False)
        assert op["operation"] == operation and op["shape"] == {"content_type": media}
        assert not op.get("confirm") and not op.get("principal_bound")
    assert "Haeryong-Upload-Offset" in ops["PUT", "/api/v1/uploads/{id}/entries"]["request_headers"]

    providers = {pair for pair, op in ops.items() if op["class"] == "read_with_effect"}
    assert providers == {(method, "/api/v1/providers") for method in ("GET", "HEAD")}
    for pair in providers:
        op = ops[pair]
        assert op["effects"] == ["active-probe", "provider-network"]
        assert op["idempotency"] == "none" and op["remote"] is False
    assert {pair for pair, op in ops.items() if op.get("blocking")} == {("GET", "/api/v1/events")}
    assert ops["GET", "/api/v1/events"]["remote"] is True
    assert ("HEAD", "/api/v1/capabilities") in ops
    assert ("PATCH", "/api/v1/drafts/{id}") in ops
    assert ops["PATCH", "/api/v1/drafts/{id}"]["remote"] is False
    assert ops["POST", "/api/v1/drafts/{id}/publish"]["remote"] is True
    assert ops["POST", "/api/v1/drafts/{id}/reject"] == {
        "id": "post-drafts-id-reject", "method": "POST", "path": "/api/v1/drafts/{id}/reject",
        "class": "action", "remote": True, "actor": "either", "requires": "features.drafts",
        "idempotency": "key-required", "outcome_lookup": "operation-outcome",
        "body": "json", "response": "json",
        "preconditions": [{"in": "header", "name": "If-Match"}],
        "request_headers": ["If-Match"],
    }
    assert ("POST", "/local/v1/authoring") in ops
    assert {method for method, path in ops if path == "/local/v1/workflow-grants"} == {"POST"}


def test_sensitivity_covers_remote_reads_and_drops_mac_only_fields():
    ops = {op["id"]: op for op in vector("operation-manifest.json")["operations"]
           if op["remote"] and op["class"] in {"read", "read_with_effect"}}
    document = vector("response-sensitivity.json")
    assert document["schema"] == "haeryong.response-sensitivity/v1"
    assert document["unlisted"] == "deny"
    assert document["remote_error_fields"] == ["code", "class", "retryable"]
    assert Counter(row["id"] for row in document["read_projections"]) == Counter(ops.keys())
    exclusions = {row["path"]: set(row["fields"]) for row in document["mac_only"]}
    configuration = exclusions["/api/v1/configuration"]
    assert {
        "data.configuration",
        "data.configuration.sources[].root_path",
        "data.configuration.network.external_base_url",
        "data.configuration.backup.destination",
        "data.configuration.projects.<project_id>.output_destination",
        "data.configuration.projects.<project_id>.sources[].root_path",
        "data.configuration.network.renderer_mappings[].upstream",
    } <= configuration
    assert not any(".projects[]" in path for path in configuration)
    assert "listener" in exclusions["/api/v1/status"]
    assert "result_metadata" in exclusions["/api/v1/operations/{operation_id}"]
    assert "error.details.principal_id" in exclusions["*"]
    for path in ("/api/v1/versions/{id}/source-evidence", "/api/v1/versions/{id}/source-evidence/{evidence_id}"):
        assert "source" in exclusions[path]
    for row in document["read_projections"]:
        allowed = row["allow_fields"]
        assert len(set(allowed)) == len(allowed)
        if row["id"] == "get-jobs-id-maintenance-report":
            assert set(allowed) == {
                "job_id", "etag",
                "snapshot_basis.kind", "snapshot_basis.as_of", "snapshot_basis.run_revision",
                "snapshot_basis.metric_known.drafts", "snapshot_basis.metric_known.affected_reviewed_versions",
                "snapshot_basis.metric_known.provider_attempts", "snapshot_basis.metric_known.usage",
            }
        for leaf in allowed:
            assert re.fullmatch(r"[a-z_0-9]+(?:\[\])?(?:\.[a-z_0-9]+(?:\[\])?)*", leaf)
            deny = exclusions.get(ops[row["id"]]["path"], set()) | exclusions["*"]
            assert not any(
                leaf == field or leaf.startswith(field + ".")
                for field in (name.removeprefix("data.") for name in deny)
            )
        if row["mode"] == "headers-only":
            assert ops[row["id"]]["method"] == "HEAD" and not allowed
        elif row["mode"] in {"projected-json", "projected-events"}:
            assert allowed and "named_content" not in row
        else:
            assert row["mode"] in {"named-content", "named-content-or-projected-json"}
            assert row["named_content"] and ops[row["id"]]["response"] == "stream"
        assert all(h.lower() not in {"set-cookie", "location", "authorization"} for h in row["allow_headers"])
    all_ops = {op["id"]: op for op in vector("operation-manifest.json")["operations"]}
    read_by_id = {row["id"]: row for row in document["read_projections"]}
    action_projections = {row["id"]: row for row in document["action_projections"]}
    assert len(action_projections) == len(document["action_projections"])
    assert "post-drafts-id-reject" in action_projections
    for row in document["action_projections"]:
        op = all_ops[row["id"]]
        assert op["remote"] is True and op["class"] == "action"
        assert row["mode"] == "projected-json"
        allowed = row["allow_fields"]
        assert allowed and len(set(allowed)) == len(allowed)
        for leaf in allowed:
            assert re.fullmatch(r"[a-z_0-9]+(?:\[\])?(?:\.[a-z_0-9]+(?:\[\])?)*", leaf)
            deny = exclusions.get(op["path"], set()) | exclusions["*"]
            assert not any(
                leaf == field or leaf.startswith(field + ".")
                for field in (name.removeprefix("data.") for name in deny)
            )
        assert all(h.lower() not in {"set-cookie", "location", "authorization"} for h in row["allow_headers"])
    reject_proj = action_projections["post-drafts-id-reject"]
    assert reject_proj["allow_fields"] == read_by_id["get-drafts-id"]["allow_fields"]
    assert reject_proj["allow_headers"] == ["ETag"]


def registry_error_status():
    registry = (ROOT / "docs/contracts/schema-registry.md").read_text(encoding="utf-8")
    section = registry.split("## Error registry\n", 1)[1].split("\n##", 1)[0]
    errors = {}
    for group, values in re.findall(r"^\| ([A-Z_ /,]+) \| ([0-9 /]+) \|", section, re.M):
        codes = re.findall(r"[A-Z_]+", group)
        status = [int(value) for value in re.findall(r"\d+", values)]
        assert len(status) in {1, len(codes)} and not errors.keys() & set(codes)
        errors.update(zip(codes, status * len(codes) if len(status) == 1 else status, strict=True))
    return errors


def test_static_errors_and_selected_schema_overlap():
    rows = vector("operation-manifest.json")["errors"]
    merged = {row["code"]: row["http_status"] for row in rows}
    assert len(rows) == len(merged) == 40
    assert merged == registry_error_status()
    schema = vector("schema.json")["error_http"]
    assert len(schema) == 29
    assert schema == {code: merged[code] for code in schema}
    assert merged.keys() - schema.keys() == {
        "DESTINATION_CONFLICT", "PROVIDER_OUTCOME_UNKNOWN", "REVISION_UNAVAILABLE", "TARGET_GONE",
        "RANGE_NOT_SATISFIABLE", "VIEWER_PROFILE_UNSUPPORTED", "BUDGET_EXHAUSTED",
        "PROVIDER_QUOTA_EXHAUSTED", "PROVIDER_UNAVAILABLE", "RESOURCE_EXHAUSTED", "TRANSFER_INTERRUPTED",
    }
    conservative = {"SERVICE_RECOVERING", "FILE_ACCESS_ERROR", "RESOURCE_EXHAUSTED",
                    "PRECONDITION_REQUIRED", "INVALID_REQUEST", "ORIGIN_REJECTED"}
    for row in rows:
        if row["code"] in conservative:
            assert row["retryable"] is False and row["action_class"] != "retry"


def refs(node):
    if isinstance(node, dict):
        if "$ref" in node:
            yield node["$ref"]
        for value in node.values():
            yield from refs(value)
    elif isinstance(node, list):
        for value in node:
            yield from refs(value)


def test_cockpit_digest_pins_use_original_single_file_bytes():
    schema = vector("schema.json")
    references = tuple(refs(schema))
    assert references and all(isinstance(ref, str) and ref.startswith("#") for ref in references)
    assert sha256(b"{}").hexdigest() == "44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"
    files = vector("manifest.json")["files"]
    assert len(files) == len({row["path"] for row in files})
    pins = {row["path"]: row for row in files}
    for name in (*PINNED_FILES, "schema.json"):
        raw = (CONTRACTS / name).read_bytes()
        pin = pins[f"tests/contracts/{name}"]
        assert (pin["bytes"], pin["sha256"]) == (len(raw), sha256(raw).hexdigest())
    registry = (ROOT / "docs/contracts/schema-registry.md").read_text(encoding="utf-8")
    assert "json-schema-2020-12" in registry
    assert "sha256:" + pins["tests/contracts/schema.json"]["sha256"] in registry


def test_declared_haeryong_v1_envelope_and_single_auth_exception():
    registry = (ROOT / "docs/contracts/schema-registry.md").read_text(encoding="utf-8")
    assert 'envelope: "haeryong.v1"' in registry
    assert "No `/api/v2` is planned" in registry
    defs = vector("schema.json")["$defs"]
    native_responses = (
        "search_response", "reference_response", "reference_resolution_response", "backlink_response",
        "index_validation_response", "index_rebuild_response", "review_response", "review_history_response",
    )
    for name in native_responses:
        shape = defs[name]
        assert {"data", "request_id"} <= set(shape["required"])
        assert "schema" not in shape["properties"]
    assert set(defs["error"]["required"]) == {"code", "message", "retryable", "details"}
    assert defs["error"]["properties"]["retryable"] == {"type": "boolean"}
    auth = (ROOT / "docs/contracts/authentication.md").read_text(encoding="utf-8")
    assert auth.count("The single exception to the local-peer rule") == 1
    assert "a verified same-UID peer" in auth and "literal `Host: localhost`" in auth
    assert "A loopback address, missing Origin or proxy-looking header does not create an owner session." in auth
    normalized = " ".join(auth.split())
    assert "A loopback TCP address, missing Origin, forwarded headers and advisory `Aquarium-*` headers grant no identity or scope." in normalized


def test_pinned_gul_consumer_when_checkout_is_selected(tmp_path):
    """Use the real Gul parser when its pinned, read-only checkout is supplied."""
    selected = os.environ.get("HAERYONG_GUL_CONTRACT_SOURCE")
    if not selected:
        return
    gul = Path(selected).resolve(strict=True)
    revision = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=gul, text=True).strip()
    assert revision == GUL_REVISION
    subprocess.run(["git", "diff", "--quiet", "HEAD", "--", "go.mod", "go.sum", "internal", "api"],
                   cwd=gul, check=True)

    index = []
    for method, path in endpoint_catalog():
        item = {"Method": method, "Path": path}
        if (method, path) in STREAMS:
            operation, content_type = STREAMS[method, path]
            item.update(OperationID=operation, Requests={content_type: {"Schema": {"type": "string"}}})
        index.append(item)
    (tmp_path / "index.json").write_text(json.dumps(index), encoding="utf-8")
    raw = (CONTRACTS / "operation-manifest.json").read_bytes()
    for name, invalid in manifest_variants(raw):
        (tmp_path / f"{name}.json").write_text(invalid, encoding="utf-8")

    # Go overlays associate this scratch text with a virtual test file. The
    # checkout remains read-only and the ordinary fixture run needs no Gul tree.
    probe = tmp_path / "gul-probe.txt"
    probe.write_text(GUL_PROBE, encoding="utf-8")
    overlay = tmp_path / "overlay.json"
    target = gul / "internal/cockpit/contracts/haeryong_cockpit_probe_test.go"
    assert not target.exists()
    overlay.write_text(json.dumps({"Replace": {str(target): str(probe)}}), encoding="utf-8")
    env = os.environ | {
        "GOPROXY": "off", "GOSUMDB": "off", "GOTOOLCHAIN": "local", "GOWORK": "off",
        "HAERYONG_COCKPIT_VECTORS": str(tmp_path), "HAERYONG_COCKPIT_CONTRACTS": str(CONTRACTS),
    }
    result = subprocess.run(
        ["go", "test", "-mod=readonly", "-count=1", "-overlay", str(overlay),
         "-run", "^TestHaeryongCockpitVectors$", "./internal/cockpit/contracts"],
        cwd=gul, env=env, capture_output=True, text=True, timeout=180, check=False,
    )
    assert result.returncode == 0, result.stdout + result.stderr


GUL_PROBE = '''
package contracts

import (
    "encoding/json"
    "os"
    "path/filepath"
    "testing"

    "github.com/rootkernel/gul/internal/domain"
)

func TestHaeryongCockpitVectors(t *testing.T) {
    read := func(root, name string) []byte {
        t.Helper()
        raw, err := os.ReadFile(filepath.Join(root, name))
        if err != nil { t.Fatal(err) }
        return raw
    }
    vectors := os.Getenv("HAERYONG_COCKPIT_VECTORS")
    root := os.Getenv("HAERYONG_COCKPIT_CONTRACTS")
    schema := read(root, "schema.json")
    contract := ManifestContract{Tool: domain.ToolHaeryong, Base: "/api/v1",
        Kind: "json-schema-2020-12", Document: schema}
    if err := json.Unmarshal(read(vectors, "index.json"), &contract.Operations); err != nil { t.Fatal(err) }
    manifest, err := ReadManifest(read(root, "operation-manifest.json"), contract)
    if err != nil { t.Fatal(err) }
    if len(manifest.Operations) != len(contract.Operations) || len(manifest.Errors) != 40 {
        t.Fatal("incomplete manifest")
    }
    for _, operation := range manifest.Operations {
        if operation.Body == "stream" &&
            !MatchRequestShape(contract, operation, operation.Shape.ContentType, nil) {
            t.Fatalf("stream is unbound: %s", operation.ID)
        }
    }
    for _, name := range []string{"nested-unknown", "duplicate-key", "array-requires",
        "missing-idempotency", "query-in-path", "duplicate-static-error"} {
        t.Run(name, func(t *testing.T) {
            if _, err := ReadManifest(read(vectors, name+".json"), contract); err == nil {
                t.Fatal("accepted an invalid manifest")
            }
        })
    }
    digest, err := ContractDigest(ContractFiles{Format: ContractSingle, Entrypoint: "schema.json",
        Files: []ContractFile{{Path: "schema.json", Bytes: schema}}})
    if err != nil || digest != RawDigest(schema) { t.Fatalf("schema digest %s: %v", digest, err) }
    const failed = `{"error":{"code":"INVALID_REQUEST","retryable":false}}`
    classified, ok := ClassifyServiceError(ProfileHaeryong, manifest.Errors, 500, []byte(failed))
    if !ok || classified.Code != "UNKNOWN_TOOL_ERROR" || classified.Retryable {
        t.Fatalf("failed open on alternate status: %#v", classified)
    }
    const recovery = `{"error":{"code":"SERVICE_RECOVERING","retryable":true}}`
    classified, ok = ClassifyServiceError(ProfileHaeryong, manifest.Errors, 503, []byte(recovery))
    if !ok || classified.Code != "SERVICE_RECOVERING" || classified.Retryable {
        t.Fatalf("failed open on alternate retry flag: %#v", classified)
    }
}
'''


def test_correlation_refs_are_additive_and_closed():
    import contract as c

    schema = vector("schema.json")["$defs"]
    paths = {
        "/api/v1/imports", "/api/v1/generations", "/api/v1/drafts/{id}/retry",
        "/api/v1/versions/{id}/questions", "/api/v1/scans",
    }
    ops = vector("operation-manifest.json")["operations"]
    assert {o["path"] for o in ops if "Aquarium-Context" in o.get("request_headers", [])} == paths
    assert next(o for o in ops if o["path"] == "/api/v1/imports")["remote"] is False
    for shape in ("import_request", "generation_request", "scan_request", "question_request",
                  "query_document", "query_version", "copy_version", "job_context_projection",
                  "import_accepted", "import_deduplicated"):
        assert schema[shape]["properties"]["context_refs"] == {"$ref": "#/$defs/context_refs"}
    assert "context_refs" not in schema["context_target"]["properties"]
    assert "context_ref" in schema["question_request"]["properties"]
    ref = "aq:gul:session:proof"
    c.validate("context_refs", [ref, ref])
    c.validate("context_ref_filter", ref)
    for bad in (None, [None], [1], ["aq:GUL:session:proof"], [ref] * 17):
        with pytest.raises(c.ContractError):
            c.validate("context_refs", bad)


def test_question_request_excludes_incompatible_context_and_anchor_pairs():
    import contract as c

    version = "00000000-0000-0000-0000-000000000001"
    whole = {"question": "Explain the observed record", "page_path": None, "region_id": None,
             "source_selection": {"version_id": version, "selections": []}}
    c.validate("question_request", whole)
    c.validate("question_request", {**whole, "page_path": "page.html", "region_id": "summary"})
    c.validate("question_request", {**whole, "display_state": {"selection": "an excerpt"}})
    for incompatible in (
        {"region_id": "summary"},
        {"context_ref": version, "display_state": {}},
        {"display_state": None},
        {"context_refs": None},
        {"extra": True},
    ):
        with pytest.raises(c.ContractError):
            c.validate("question_request", {**whole, **incompatible})
