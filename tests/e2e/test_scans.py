"""Black-box E2E scan managed capture binding and crash-restart recovery."""
import importlib.util
import json
from pathlib import Path
import time
import uuid

import pytest

from .harness import Product, operation

pytestmark = [pytest.mark.e2e, pytest.mark.e2e_system]


@pytest.fixture
def product(binaries, tmp_path):
    """Start isolated scan daemon with a nonexistent provider binary so host PATH codex is never discovered."""
    nonexistent_provider = tmp_path / "nonexistent-provider"
    assert not nonexistent_provider.exists()
    app = Product(binaries / "haeryong", tmp_path)
    app.nonexistent_provider = nonexistent_provider
    try:
        app.initialize()
        app.start(provider_binary=nonexistent_provider)
        yield app
    finally:
        app.close()
        assert not nonexistent_provider.exists()


def _load_contract_validator():
    spec = importlib.util.spec_from_file_location(
        "haeryong_contract", Path(__file__).resolve().parents[1] / "contracts" / "contract.py"
    )
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


CONTRACT = _load_contract_validator()


def test_scans_T00801_managed_files_captures_and_crash_restart_recovery(product, owner, tmp_path):
    product.enable_ai(owner)
    project = product.data("GET", "/api/v1/capabilities", client=owner)["unfiled_project_id"]
    source_id = str(uuid.uuid4())
    src_root = tmp_path / "managed-src"
    src_root.mkdir()
    alpha_bytes = b"alpha v1 content\n"
    beta_bytes_v1 = b"beta v1 content\n"
    beta_bytes_v2 = b"beta v2 mutated content\n"
    (src_root / "alpha.txt").write_bytes(alpha_bytes)
    (src_root / "beta.txt").write_bytes(beta_bytes_v1)

    product.cli(
        [
            "sources",
            "approve",
            "--project",
            project,
            "--source-id",
            source_id,
            "--kind",
            "files",
            "--root-path",
            str(src_root),
            "--retention-mode",
            "selected_snapshot",
            "--confirmed",
        ],
        client=owner,
    )

    pkg_dir = tmp_path / "pkg-src"
    pkg_dir.mkdir()
    (pkg_dir / "index.html").write_text("<html><body>Source-backed page</body></html>", encoding="utf-8")
    _, _, imported = product.import_tree(owner, pkg_dir, extra=["--project", project])
    version_id = imported["version_id"]

    # 1. Implicit current mode on files source without target_set_id -> source_capture_required
    implicit_job = product.cli(
        ["scan", "--version", version_id, "--source-mode", "current", "--depth", "full-scope"],
        client=owner,
    )["data"]["result"]["job_id"]
    implicit_report = product.job(owner, implicit_job)
    assert implicit_report["enumeration_complete"] is True
    assert implicit_report["structural"]["blocked"] >= 1
    assert any(t.get("reason") == "source_capture_required" for t in implicit_report.get("source_targets", []))

    # 2. Capture A (alpha.txt + beta.txt), then mutate beta.txt, then Capture B -> distinct scans
    cap_req = {
        "source_mode": "current",
        "selections": [
            {
                "source_id": source_id,
                "paths": [{"path": "alpha.txt"}, {"path": "beta.txt"}],
            }
        ],
    }
    cap_file = tmp_path / "capture-req.json"
    cap_file.write_text(json.dumps(cap_req), encoding="utf-8")
    cap_a = product.cli(
        ["sources", "capture", "--project", project, "--input", str(cap_file)], client=owner
    )["data"]["result"]
    assert cap_a["complete"] is True and cap_a["target_set_id"]

    (src_root / "beta.txt").write_bytes(beta_bytes_v2)
    cap_b = product.cli(
        ["sources", "capture", "--project", project, "--input", str(cap_file)], client=owner
    )["data"]["result"]
    assert cap_b["complete"] is True and cap_b["target_set_id"]
    assert cap_b["target_set_id"] != cap_a["target_set_id"]

    job_a = product.cli(
        [
            "scan",
            "--version",
            version_id,
            "--source-mode",
            "current",
            "--capture",
            cap_a["target_set_id"],
        ],
        client=owner,
    )["data"]["result"]["job_id"]
    job_b = product.cli(
        [
            "scan",
            "--version",
            version_id,
            "--source-mode",
            "current",
            "--capture",
            cap_b["target_set_id"],
        ],
        client=owner,
    )["data"]["result"]["job_id"]
    assert job_a != job_b
    rep_a = product.job(owner, job_a)
    rep_b = product.job(owner, job_b)
    assert rep_a["target_set_id"] == cap_a["target_set_id"]
    assert rep_b["target_set_id"] == cap_b["target_set_id"]
    assert rep_a["structural"]["blocked"] == 0
    assert rep_b["structural"]["blocked"] == 0
    assert rep_a["source_targets"][0]["snapshot_sha256"] != rep_b["source_targets"][0]["snapshot_sha256"]

    # 3. Real mid-scan daemon crash (SIGKILL while scan has positive durable structural progress below total) and restart recovery
    many_dir = tmp_path / "pkg-mid-scan-restart"
    many_dir.mkdir()
    page_count = 40
    for idx in range(page_count):
        (many_dir / f"page-{idx:03d}.html").write_text(
            f'<!doctype html><html><body><section id="s-{idx}">Page {idx}</section></body></html>',
            encoding="utf-8",
        )
    _, _, mid_imported = product.import_tree(owner, many_dir, extra=["--project", project])
    mid_version_id = mid_imported["version_id"]
    mid_doc_id = mid_imported["document_id"]

    mid_status, mid_accepted, _ = product.request(
        "POST",
        "/api/v1/scans",
        client=owner,
        headers={"Idempotency-Key": operation()},
        body={
            "document_ids": [mid_doc_id],
            "version_id": mid_version_id,
            "depth": "full_scope",
        },
    )
    assert mid_status == 202, f"Expected 202 Accepted for mid-scan job, got {mid_status}: {mid_accepted}"
    mid_job_id = mid_accepted["data"]["job_id"]

    # 1 version + 40 pages + 40 entries + 1 source placeholder (no_source_declared) + 1 index = 83 units (> 64 batch limit)
    expected_total_units = 1 + page_count + page_count + 1 + 1
    expected_checked_units = expected_total_units - 1

    mid_before = None
    deadline = time.monotonic() + 30.0
    while time.monotonic() < deadline:
        probe = product.data("GET", f"/api/v1/jobs/{mid_job_id}", client=owner)
        checked_now = probe.get("result", {}).get("structural", {}).get("checked", 0)
        if probe["state"] == "running" and 0 < checked_now < expected_checked_units:
            mid_before = probe
            break
        if probe["state"] not in {"queued", "running"}:
            mid_before = probe
            break

    assert mid_before is not None, "Timed out waiting for mid-scan running progress"
    CONTRACT.validate("scan_report", mid_before["result"])
    assert mid_before["result"]["stage"] in {"inventory", "inspect", "repair"}
    checked_before = mid_before["result"]["structural"]["checked"]
    assert mid_before["state"] == "running", f"Expected running mid-scan state before kill, got {mid_before}"
    assert 0 < checked_before < expected_checked_units, (
        f"Expected positive mid-scan progress below {expected_checked_units}, got checked={checked_before}"
    )
    denom_before = mid_before["result"]["captured"]
    scope_before = mid_before["scope"]
    assert denom_before["total_units"] == expected_total_units

    product.stop(kill=True)
    product.start(provider_binary=product.nonexistent_provider)

    mid_after = None
    last_probe = None
    resume_deadline = time.monotonic() + 120.0
    while time.monotonic() < resume_deadline:
        probe = product.data("GET", f"/api/v1/jobs/{mid_job_id}", client=owner)
        last_probe = probe
        if probe["state"] in {"completed", "failed", "cancelled"}:
            mid_after = probe
            break
        time.sleep(0.05)
    assert mid_after is not None, f"Timed out waiting for resumed mid-scan job to complete; last_probe={last_probe}"
    assert mid_after["state"] == "completed", f"Resumed scan ended in {mid_after['state']}: {mid_after}"
    assert mid_after["attempt_generation"] > mid_before["attempt_generation"]
    mid_report = mid_after["result"]
    CONTRACT.validate("scan_report", mid_report)
    assert mid_after["scope"] == scope_before
    assert mid_report["stage"] == "complete"
    assert mid_report["enumeration_complete"] is True
    assert mid_report["captured"] == denom_before
    assert mid_report["captured"]["versions"] == 1
    assert mid_report["captured"]["pages"] == page_count
    assert mid_report["structural"]["checked"] == expected_checked_units
    assert mid_report["structural"]["checked"] > checked_before
    assert mid_report["structural"]["skipped"] == 1
    assert mid_report["structural"]["failed"] == 0
    assert mid_report["structural"]["blocked"] == 0
    assert (
        mid_report["structural"]["checked"]
        + mid_report["structural"]["skipped"]
        + mid_report["structural"]["failed"]
        + mid_report["structural"]["blocked"]
    ) == expected_total_units
    # Task03 counts the fixed full-version page units, rather than Task01's
    # earlier one-version placeholder for unimplemented semantic work.
    assert mid_report["semantic"]["eligible"] == page_count
    assert mid_report["semantic"]["skipped"] == page_count

    assert product.data("GET", f"/api/v1/jobs/{job_a}", client=owner)["state"] == "completed"
    assert product.data("GET", f"/api/v1/jobs/{job_b}", client=owner)["state"] == "completed"
    assert isinstance(
        product.data("GET", f"/api/v1/jobs/{job_a}/findings", client=owner)["items"], list
    )

    # Real SQLite T-008-03 freshness read-through and coverage cursor persistence across SIGKILL restart.
    mid_assessments = product.data("GET", f"/api/v1/versions/{mid_version_id}/assessments", client=owner)
    mid_freshness = mid_assessments["applicable"]
    assert mid_freshness["status"] == "not_assessed"
    assert mid_freshness["scope"] == {"kind": "version", "page_path": None, "region_id": None}
    mid_cov = mid_freshness["coverage"]
    assert mid_cov["eligible"] == page_count and mid_cov["assessed"] == 0 and mid_cov["complete"] is False
    units_url = mid_cov["units_url"]
    sep = "&" if "?" in units_url else "?"
    first_units = product.data("GET", f"{units_url}{sep}limit=10", client=owner)
    assert len(first_units["items"]) == 10 and first_units["next_cursor"]
    assert all(u["outcome"] == "not_checked" for u in first_units["items"])
    # Freshness stays independent of personal Review mutations.
    product.data(
        "PUT",
        f"/api/v1/versions/{mid_version_id}/review",
        client=owner,
        headers={"Idempotency-Key": operation(), "If-None-Match": "*"},
        body={"action": "complete", "state": "reviewed"},
    )
    assert product.data("GET", f"/api/v1/versions/{mid_version_id}/assessments", client=owner) == mid_assessments
    assert not product.nonexistent_provider.exists()
