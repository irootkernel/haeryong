"""Public CLI argument, current-local permission and readiness observations."""
import os
from pathlib import Path
import platform
import stat
import shutil

import pytest

from .harness import Product, operation
from .test_authoring import author, save_selection

pytestmark = pytest.mark.e2e


def test_authoring_local_cli_permissions_and_invalid_intent_before_dispatch(product, owner, tmp_path, request):
    project = product.data("GET", "/api/v1/projects", client=owner)["items"][0]["project_id"]
    opened = author(product, owner, "open", "--project", project)["data"]
    root = Path(opened["absolute_path"])
    info = root.stat()
    assert stat.S_IMODE(info.st_mode) == 0o700
    assert info.st_uid == os.getuid()
    (root / "permission-proof.html").write_bytes(b"actual local owner write")
    assert (root / "permission-proof.html").read_bytes() == b"actual local owner write"
    request.node.user_properties.extend([
        ("observation_class", "offline actual local CLI and filesystem"),
        ("os", platform.system()), ("machine", platform.machine()),
        ("issued_root_mode", oct(stat.S_IMODE(info.st_mode))),
        ("issued_root_same_owner", str(info.st_uid == os.getuid())),
        ("real_provider_calls", "0"),
        ("interactive_host_and_native_drain", "not qualified"),
        ("os_jail", "not claimed"),
    ])
    before = author(product, owner, "show", "--work", opened["work_id"])["data"]
    client = Path(owner["caller"])
    def journals():
        return sorted(str(path.relative_to(client)) for folder in ("operations", "pending")
                      for path in (client / folder).glob("**/*") if path.is_file())
    before_journals = journals()
    cases = [
        ["open", "--project", project, "--name", "ignored"],
        ["open", "--project", project, "--document-purpose", "plan"],
        ["submit", "--input", "missing.json", "--draft", "ignored"],
        ["submit", "--input", "missing.json", "--expected-revision", "1"],
        ["unknown"],
        ["generate", "--input", "missing.json"],
        ["release"],
        ["materialize", "--input", "missing.json", "--draft", "ignored"],
    ]
    for args in cases:
        result = product.cli(["authoring", *args, "--operation-id", operation()],
                             client=owner, code=2)
        assert result["error"]["code"] == "INVALID_INPUT"
    assert journals() == before_journals
    assert author(product, owner, "show", "--work", opened["work_id"])["data"] == before
    assert (root / "permission-proof.html").read_bytes() == b"actual local owner write"

    # A supplied but unavailable file is invalid input on a fresh invocation.
    # Exact receipt replay still precedes mutable file reads in the existing tests.
    result = author(product, owner, "generate", "--input",
                    save_selection(tmp_path, opened, "open.json"),
                    "--request-file", str(tmp_path / "missing-request.json"), code=2)
    assert result["error"]["code"] == "INVALID_INPUT"
    assert author(product, owner, "show", "--work", opened["work_id"])["data"] == before


def test_authoring_existing_uninitialized_profile_remains_untouched(product, owner, tmp_path):
    project = product.data("GET", "/api/v1/projects", client=owner)["items"][0]["project_id"]
    existing = tmp_path / "existing-empty"
    existing.mkdir()
    result = product.cli(["authoring", "open", "--data-dir", str(existing),
                          "--project", project, "--operation-id", operation()],
                         client=owner, code=5)
    assert result["error"]["code"] == "UNAVAILABLE"
    assert list(existing.iterdir()) == []
    initialized_root = tmp_path / "initialized-not-ready"
    initialized_root.mkdir()
    initialized = Product(Path(product.binary), initialized_root)
    initialized.initialize()
    before = {str(path.relative_to(initialized.data_dir)): path.read_bytes()
              for path in initialized.data_dir.rglob("*") if path.is_file()}
    result = initialized.cli(["authoring", "open", "--project", project,
                              "--operation-id", operation()], code=2)
    assert result["error"]["code"] == "INVALID_INPUT"
    assert {str(path.relative_to(initialized.data_dir)): path.read_bytes()
            for path in initialized.data_dir.rglob("*") if path.is_file()} == before


def test_authoring_public_external_version_and_missing_root_have_exact_recovery_classes(product, owner, tmp_path):
    source = tmp_path / "source"
    source.mkdir()
    (source / "prior.html").write_text("exact prior")
    _, _, original = product.import_tree(owner, source)
    project = product.data("GET", "/api/v1/projects", client=owner)["items"][0]["project_id"]
    opened = author(product, owner, "open", "--project", project,
                    "--document", original["document_id"])["data"]
    root = Path(opened["absolute_path"])
    (root / "prior.html").write_text("retained stale candidate")
    saved = author(product, owner, "submit", "--input",
                   save_selection(tmp_path, opened, "open.json"))["data"]
    selected = save_selection(tmp_path, saved["work"], "saved.json")
    (source / "prior.html").write_text("independent published revision")
    _, _, external = product.import_tree(owner, source, extra=[
        "--document", original["document_id"], "--base-version", original["version_id"]])
    refusal = author(product, owner, "submit", "--input", selected, code=4)
    assert refusal["error"]["code"] == "CONFLICT"
    assert "VERSION_CONFLICT" in refusal["error"]["message"]
    released = author(product, owner, "release", "--input", selected)["data"]
    released_input = save_selection(tmp_path, released, "released.json")
    refusal = author(product, owner, "reopen", "--work", opened["work_id"],
                     "--input", released_input, code=4)
    assert "VERSION_CONFLICT" in refusal["error"]["message"]
    assert (root / "prior.html").read_text() == "retained stale candidate"
    product.cli(["drafts", "reject", saved["draft"]["draft_id"], "--if-match",
                 saved["draft"]["etag"], "--operation-id", operation()], client=owner)
    reopened = author(product, owner, "reopen", "--work", opened["work_id"],
                      "--input", released_input)["data"]
    assert reopened["document_id"] == original["document_id"]
    assert reopened["base_version_id"] == external["version_id"]
    assert (root / "prior.html").read_text() == "independent published revision"
    released = author(product, owner, "release", "--input",
                      save_selection(tmp_path, reopened, "reopened.json"))["data"]
    shutil.rmtree(root)
    for action in ("open", "takeover"):
        refusal = author(product, owner, action, "--work", opened["work_id"], code=6)
        assert refusal["error"]["code"] == "RECONCILIATION_REQUIRED"
        assert "OPERATION_RECONCILIATION_REQUIRED" in refusal["error"]["message"]
        assert not root.exists()
    restored = author(product, owner, "reopen", "--work", opened["work_id"])["data"]
    assert restored["work_id"] == opened["work_id"]
    assert (root / "prior.html").read_text() == "independent published revision"
    assert (source / "prior.html").read_text() == "independent published revision"
