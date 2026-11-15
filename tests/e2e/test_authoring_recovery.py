"""Local readiness/profile refusals and actual process restart; no provider."""
import json
from pathlib import Path

import pytest

from .harness import Product, operation
from .test_authoring import author, save_selection

pytestmark = pytest.mark.e2e


def test_authoring_offline_restart_and_remote_wrong_profile_refusal(product, owner, tmp_path):
    project = product.data("GET", "/api/v1/projects", client=owner)["items"][0]["project_id"]
    opening = author(product, owner, "open", "--project", project)["data"]
    root = Path(opening["absolute_path"])
    old_input = save_selection(tmp_path, opening, "old-open.json")
    (root / "overview.html").write_text("saved nowhere yet")
    product.cli(["authoring", "open", "--endpoint", product.endpoint, "--project", project,
                 "--operation-id", operation()], client=owner, code=2)
    missing = tmp_path / "uninitialized"
    product.cli(["authoring", "open", "--data-dir", str(missing), "--project", project,
                 "--operation-id", operation()], client=owner, code=5)
    assert not missing.exists()
    other_root = tmp_path / "other-ready"
    other_root.mkdir()
    other = Product(Path(product.binary), other_root)
    other.initialize()
    other.start()
    try:
        # Both profiles are live/ready, but the first profile credential must
        # never be reinterpreted as authority for the second physical profile.
        other.cli(["authoring", "open", "--project", project,
                   "--credential", str(owner["credential"]),
                   "--client-dir", str(owner["caller"]), "--operation-id", operation()], code=2)
    finally:
        other.stop()
    product.stop()
    (root / "offline.txt").write_text("unsaved offline edits survive")
    author(product, owner, "show", "--work", opening["work_id"], code=5)
    assert (root / "offline.txt").read_text() == "unsaved offline edits survive"
    product.start()
    # Daemon restart does not pretend that the old cooperating writer stopped.
    author(product, owner, "open", "--work", opening["work_id"], code=4)
    current = author(product, owner, "takeover", "--work", opening["work_id"])["data"]
    assert current["absolute_path"] == str(root)
    author(product, owner, "submit", "--input", old_input, code=4)
    fresh = save_selection(tmp_path, current, "current-open.json")
    saved = author(product, owner, "submit", "--input", fresh)["data"]
    assert saved["draft"]["state"] == "ready" and saved["candidate_origin"] == "local_authoring"
    assert (root / "offline.txt").read_text() == "unsaved offline edits survive"
    assert product.data("GET", "/api/v1/documents?project_id=" + project, client=owner)["items"] == []
