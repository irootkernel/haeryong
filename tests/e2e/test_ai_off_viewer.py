"""Black-box E2E tests for default AI-OFF Plan/Report viewer mode and AI opt-in roundtrip.

Uses only public CLI/HTTP boundaries and a canary --provider-binary spy script that logs
arguments and exits 9 if ever executed. Zero live Codex calls; includes pre-S1 legacy
SQLite config boot (S2AIOFF04) and mismatched --provider-binary SHA refusal (GCLI03).
"""
import json
import os
import shlex
import sqlite3
import subprocess
import uuid

import pytest

from .harness import Product, operation

pytestmark = [pytest.mark.e2e, pytest.mark.e2e_ui]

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
    # 503 FEATURE_NOT_READY (ai_disabled) responses, legacy SQLite boot checks
    # below, and pure unit/integration specs in internal/application/configuration
    # and internal/adapters/http/configuration.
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
    proc = subprocess.run(cmd, text=True, capture_output=True, timeout=90)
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
        timeout=90,
    )
    lines = [line for line in proc.stdout.splitlines() if line.strip()]
    wire = json.loads(lines[0]) if lines else {}
    assert proc.returncode == code, {
        "command": args[:2],
        "expected": code,
        "actual": proc.returncode,
        "error": wire.get("error"),
    }
    return wire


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

    # GET / returns typed JSON 404 (trusted_ui_retired), never HTML.
    root_status, root_body, root_headers = product.request("GET", "/", raw=True)
    assert root_status == 404
    assert root_headers.get("Content-Type") == "application/json; charset=utf-8"
    assert b"<html" not in root_body.lower()
    assert json.loads(root_body)["error"]["details"]["reason"] == "trusted_ui_retired"

    # Every AI HTTP route family fails closed with 503 FEATURE_NOT_READY (reason: ai_disabled), no Retry-After.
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
        f"/api/v1/questions/{sample_id}",
        f"/api/v1/jobs/{sample_id}/findings",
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


def test_ai_off_to_on_to_off_controlled_restart_roundtrip(ai_off_product, tmp_path):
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
    prov_items = prov_body["data"]["items"]
    assert len(prov_items) == 1
    assert prov_items[0]["provider_id"] == "codex"
    assert prov_items[0]["state"] == "unsupported_version"
    assert product.request("GET", "/api/v1/topic-assignments", client=owner)[0] == 200
    assert (product.data_dir / "storage" / "owned-skills").is_dir()
    assert not product.canary_marker.exists()

    # (b2) GCLI03: mismatched --provider-binary SHA-256 refusal precedes native exec
    # and retains the paused original implicit CLI generation request across replay.
    gen_input = tmp_path / "gcli03-request.json"
    gen_input.write_text(
        json.dumps(
            {
                "project_id": caps_on["unfiled_project_id"],
                "document_id": None,
                "intent": "draft",
                "provider_id": "codex",
                "prompt": "GCLI03 pinned SHA refusal check",
                "source_selection": {"selections": []},
            }
        ),
        encoding="utf-8",
    )
    gen_first = _copy_cli(product, owner, ["generate", "--request-file", str(gen_input)], code=5)["data"]
    paused_job = gen_first["job_outcome"]
    assert paused_job["state"] == "paused"
    assert paused_job["error"] == "unsupported_version"
    assert paused_job["provider_attempts"]["unknown"] == 0
    assert paused_job["provider_attempts"]["latest_state"] == "prepared"
    assert paused_job["provider_attempts"]["count"] == 1
    gen_input.unlink()
    gen_replay = _copy_cli(product, owner, ["generate", "--request-file", str(gen_input)], code=5)["data"]
    assert gen_replay["operation_id"] == gen_first["operation_id"]
    assert gen_replay["job_outcome"]["job_id"] == paused_job["job_id"]
    assert gen_replay["job_outcome"]["provider_attempts"]["count"] == 1
    assert not product.canary_marker.exists()

    # (c) Persisted ai.enabled: true survives clean stop/start.
    product.stop()
    restarted_id = product.start(provider_binary=product.canary_binary)
    assert product.data("GET", "/api/v1/configuration", client=owner)["configuration"]["ai"] == {"enabled": True}
    assert product.data("GET", "/api/v1/capabilities", client=owner)["features"]["ai"] is True
    assert not product.canary_marker.exists()

    # (d) Toggle true -> false via controlled restart; saved paused AI job stays readable
    # and cannot be resumed under AI OFF (S2AIOFF02).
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
    retained_paused = product.data("GET", f"/api/v1/jobs/{paused_job['job_id']}", client=owner)
    assert retained_paused["state"] == "paused"
    assert not product.canary_marker.exists()

    # (e) S2AIOFF04: legacy pre-S1 SQLite configuration missing top-level "ai" key
    # boots safely into AI OFF with zero spawns and no-op explicit ai.enabled=false commit.
    product.stop()
    db_path = product.data_dir / "storage" / "library.sqlite"
    conn = sqlite3.connect(str(db_path))
    try:
        row = conn.execute(
            "SELECT config_revision, validated_json FROM config_revisions ORDER BY config_revision DESC LIMIT 1"
        ).fetchone()
        assert row is not None
        rev_num, raw_cfg = row
        cfg_doc = json.loads(raw_cfg)
        cfg_doc.pop("ai", None)
        conn.execute(
            "UPDATE config_revisions SET validated_json = ? WHERE config_revision = ?",
            (json.dumps(cfg_doc), rev_num),
        )
        conn.commit()
        check_doc = json.loads(
            conn.execute(
                "SELECT validated_json FROM config_revisions WHERE config_revision = ?",
                (rev_num,),
            ).fetchone()[0]
        )
        assert "ai" not in check_doc
    finally:
        conn.close()
    os.chmod(db_path, 0o600)

    legacy_id = product.start(provider_binary=product.canary_binary)
    legacy_caps = product.data("GET", "/api/v1/capabilities", client=owner)
    for key in AI_CAPABILITY_KEYS:
        assert legacy_caps["features"].get(key) is False, f"legacy boot AI capability {key} must be False"
    assert legacy_caps["features"].get("drafts") is True
    legacy_status = product.data("GET", "/api/v1/status", client=owner)
    assert legacy_status["provider"]["enabled"] is False
    assert legacy_status["provider"]["reason"] == "ai_disabled"
    assert legacy_status["scheduler"]["available"] is False
    assert legacy_status["scheduler"]["reason"] == "ai_disabled"
    _assert_ai_503(product, owner, "GET", "/api/v1/providers")

    legacy_cfg = product.data("GET", "/api/v1/configuration", client=owner)
    assert bool((legacy_cfg["configuration"].get("ai") or {}).get("enabled")) is False
    noop_plan = product.data(
        "POST",
        "/api/v1/configuration/plans",
        client=owner,
        body={
            "scope": {"kind": "library"},
            "expected_config_revision": legacy_cfg["config_revision"],
            "changes": {"ai": {"enabled": False}},
        },
        headers={"Idempotency-Key": operation()},
    )
    assert noop_plan["impact"]["controlled_restart_required"] is False
    assert noop_plan["impact"]["requires_confirmation"] is False
    assert noop_plan["impact"]["ai"] == {"enabled": False, "changed": False}
    noop_commit = product.data(
        "POST",
        f"/api/v1/configuration/plans/{noop_plan['plan_id']}/commit",
        client=owner,
        body={"expected_config_revision": legacy_cfg["config_revision"], "confirmed": True},
        headers={"Idempotency-Key": noop_plan["plan_id"]},
    )
    assert noop_commit["config_revision"] == legacy_cfg["config_revision"] + 1
    assert product.cli(["service", "status"])["data"]["instance_id"] == legacy_id["instance_id"]
    assert not product.canary_marker.exists()
