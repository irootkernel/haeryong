"""Public same-host CLI/control and protected restore; disposable offline profiles."""
import json
import os
from pathlib import Path
import subprocess
import sys

import pytest

from .harness import operation
from .test_copies import copy_cli

pytestmark = [pytest.mark.e2e, pytest.mark.e2e_system]


def author(product, owner, action, *args, key=None, code=0):
    return product.cli(
        ["authoring", action, "--data-dir", str(product.data_dir),
         "--operation-id", key or operation(), *args], client=owner, code=code
    )


def save_selection(tmp_path, selection, name):
    path = tmp_path / name
    path.write_text(json.dumps(selection))
    return str(path)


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
