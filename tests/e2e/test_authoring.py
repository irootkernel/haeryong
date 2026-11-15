"""Public same-host CLI/control and protected restore; disposable offline profiles."""
import json
import os
from pathlib import Path
import subprocess
import sys

import pytest

from .harness import operation
from .test_copies import copy_cli

pytestmark = pytest.mark.e2e


def author(product, owner, action, *args, key=None, code=0):
    return product.cli(
        ["authoring", action, "--data-dir", str(product.data_dir),
         "--operation-id", key or operation(), *args], client=owner, code=code
    )


def save_selection(tmp_path, selection, name):
    path = tmp_path / name
    path.write_text(json.dumps(selection))
    return str(path)


def test_authoring_public_creation_replay_path_boundary_and_same_document(product, owner, tmp_path):
    project = product.data("GET", "/api/v1/projects", client=owner)["items"][0]["project_id"]
    opening = operation()
    opened = author(product, owner, "open", "--project", project, key=opening)["data"]
    assert opened["document_id"] is None and opened["base_version_id"] is None
    root = Path(opened["absolute_path"])
    assert root == product.data_dir / "storage" / "provider-spool" / project / opened["work_id"]
    assert author(product, owner, "open", "--project", project, key=opening)["data"] == opened
    receipt = product.data("GET", "/api/v1/operations/" + opening, client=owner)
    assert "absolute_path" not in json.dumps(receipt)
    assert str(root) not in json.dumps(receipt)
    (root / "overview.html").write_text("<h1>first complete plan</h1>")
    (root / "assets").mkdir()
    (root / "assets" / "script.js").write_text("globalThis.ready=true")
    (root / "remove.txt").write_text("removed in next version")
    selection = save_selection(tmp_path, opened, "opened.json")
    submission_key = operation()
    submitted = author(product, owner, "submit", "--input", selection, "--document-purpose", "plan", key=submission_key)["data"]
    # Same key recovers the exact saved request before mutable files or input are read.
    (root / "overview.html").write_text("<h1>later unsaved edit</h1>")
    Path(selection).unlink()
    assert author(product, owner, "submit", "--input", selection, "--document-purpose", "plan", key=submission_key)["data"] == submitted
    draft = submitted["draft"]
    assert draft["document_id"] is None and draft["base_version_id"] is None
    assert submitted["candidate_origin"] == "local_authoring"
    assert draft["document_purpose"] == "plan"
    assert draft["candidate_origin"] == "local_authoring"
    job = product.data("GET", "/api/v1/jobs/" + draft["job_id"], client=owner)
    assert job["kind"] == "local_authoring" and job["state"] == "completed"
    assert job["result"]["provider_execute_count"] == 0
    assert "provider_attempts" not in job or job["provider_attempts"] is None
    # Generated-page/browser and proxy callers cannot use the local exception.
    for headers in ({"Origin": product.endpoint}, {"X-Forwarded-For": "127.0.0.1"}, {}):
        status, body, _ = product.request("POST", "/local/v1/authoring", client=owner,
                                          headers=headers, body={"request": {"action": "show"}})
        assert status in {401, 403}
        assert str(root).encode() not in (body if isinstance(body, bytes) else json.dumps(body).encode())
    published = product.cli(["drafts", "publish", draft["draft_id"], "--if-match", draft["etag"],
                              "--operation-id", operation()], client=owner)["data"]["result"]
    version_id = published["published_version_id"]
    version = product.data("GET", "/api/v1/versions/" + version_id, client=owner)
    document_id = version["document_id"]
    discovered = author(product, owner, "show", "--receipt", submitted["operation_id"])["data"]
    assert discovered["document_id"] == document_id
    fresh = author(product, owner, "takeover", "--work", opened["work_id"])["data"]
    assert fresh["absolute_path"] == str(root)
    (root / "overview.html").write_text("<h1>second complete plan</h1>")
    (root / "remove.txt").unlink()
    selected = save_selection(tmp_path, fresh, "revision.json")
    second = author(product, owner, "submit", "--input", selected)["data"]["draft"]
    assert second["document_id"] == document_id and second["base_version_id"] == version_id
    product.cli(["drafts", "publish", second["draft_id"], "--if-match", second["etag"],
                 "--operation-id", operation()], client=owner)
    latest = product.data("GET", "/api/v1/documents/" + document_id, client=owner)
    assert latest["latest_version_id"] != version_id
    paths = {entry["path"] for entry in product.files(owner, latest["latest_version_id"])}
    assert paths == {"overview.html", "assets", "assets/script.js"}
    assert product.request("GET", "/api/v1/versions/" + version_id + "/file?path=remove.txt",
                           client=owner, raw=True)[1] == b"removed in next version"


def test_authoring_backup_restore_old_directory_handle_and_explicit_reopen(product, owner, tmp_path):
    project = product.data("GET", "/api/v1/projects", client=owner)["items"][0]["project_id"]
    opened = author(product, owner, "open", "--project", project)["data"]
    root = Path(opened["absolute_path"])
    (root / "overview.html").write_text("<h1>saved candidate</h1>")
    submitted = author(product, owner, "submit", "--input",
                       save_selection(tmp_path, opened, "lease.json"))["data"]
    saved = submitted["work"]
    assert saved["unsaved_bytes_backed_up"] is False
    (root / "unsaved.txt").write_text("only in prior mutable tree")
    fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY)
    old_process = subprocess.Popen([sys.executable, "-B", "-c",
        "import sys; sys.stdin.readline(); open(\u0027old-cwd.txt\u0027,\u0027w\u0027).write(\u0027still on prior cwd\u0027); print(\u0027done\u0027)"],
        cwd=root, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
    try:
        destination = tmp_path / "backups"
        accepted = copy_cli(product, owner, ["backup", "create", "--destination", str(destination),
                                           "--operation-id", operation()])["data"]["result"]
        product.job(owner, accepted["job_id"], timeout=90)
        backup = destination / accepted["set_id"]
        assert product.cli(["backup", "verify", "--input", str(backup)])["data"]["valid"]
        product.stop()
        plan = product.cli(["restore", "plan", "--input", str(backup)])["data"]
        product.cli(["restore", "apply", plan["plan_id"], "--confirm"])
        # Real storage swap leaves the pre-restore OS directory handle on prior.
        with os.fdopen(os.open("old-handle.txt", os.O_CREAT | os.O_WRONLY, 0o600, dir_fd=fd), "w") as stream:
            stream.write("still in retained rollback")
        assert not root.exists()
        stdout, _ = old_process.communicate("\\n", timeout=10)
        assert old_process.returncode == 0 and stdout.strip() == "done"
        assert os.stat("old-cwd.txt", dir_fd=fd).st_size > 0
        product.start()
        fresh = product.owner("restored authoring owner")
        stale = author(product, fresh, "show", "--work", opened["work_id"])["data"]
        assert "absolute_path" not in stale
        old = save_selection(tmp_path, {**saved, "absolute_path": str(root)}, "old-selection.json")
        author(product, fresh, "submit", "--input", old, code=2)
        reopened = author(product, fresh, "reopen", "--work", opened["work_id"])["data"]
        assert reopened["precondition"]["profile_generation"] != opened["precondition"]["profile_generation"]
        assert Path(reopened["absolute_path"]) == root
        assert (root / "overview.html").read_text() == "<h1>saved candidate</h1>"
        assert not (root / "unsaved.txt").exists() and not (root / "old-handle.txt").exists()
        assert not (root / "old-cwd.txt").exists()
        assert os.stat("unsaved.txt", dir_fd=fd).st_size > 0
        draft = product.data("GET", "/api/v1/drafts/" + submitted["draft"]["draft_id"], client=fresh)
        assert draft["state"] == "ready" and draft["payload_sha256"] == submitted["draft"]["payload_sha256"]
        # Existing saved candidate still uses normal separate Publish after restore.
        product.cli(["drafts", "publish", draft["draft_id"], "--if-match", draft["etag"],
                     "--operation-id", operation()], client=fresh)
    finally:
        if old_process.poll() is None:
            old_process.kill()
            old_process.communicate(timeout=10)
        os.close(fd)
