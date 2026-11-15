"""Actual CLI selector construction, same-owner bindings and journal recovery."""
import json
from pathlib import Path
import subprocess

import pytest

from .harness import operation
from .test_authoring import author, save_selection

pytestmark = pytest.mark.e2e


@pytest.mark.parametrize("action", ["release", "submit", "takeover"])
def test_authoring_explicit_work_cannot_be_discarded_by_saved_input(product, owner, tmp_path, action):
    project = product.data("GET", "/api/v1/projects", client=owner)["items"][0]["project_id"]
    first = author(product, owner, "open", "--project", project)["data"]
    second = author(product, owner, "open", "--project", project)["data"]
    assert first["work_id"] != second["work_id"]
    assert first["project_id"] == second["project_id"]
    assert first["document_id"] is None and second["document_id"] is None
    roots = [Path(first["absolute_path"]), Path(second["absolute_path"])]
    for index, root in enumerate(roots):
        (root / "payload.html").write_text(f"<h1>owned work {index}</h1>")
    selected = save_selection(tmp_path, second, "second-work.json")
    before = [author(product, owner, "show", "--work", view["work_id"])["data"]
              for view in (first, second)]
    payloads = [(root / "payload.html").read_bytes() for root in roots]
    mixed_key = operation()
    # Invoke the real executable without the harness's expected-exit assertion:
    # both public states must be observed even when the unfixed CLI succeeds.
    result = subprocess.run(
        [product.binary, "authoring", action, "--data-dir", str(product.data_dir),
         "--work", first["work_id"], "--input", selected, "--operation-id", mixed_key,
         *owner["flags"]], text=True, capture_output=True, timeout=30,
    )
    after = [author(product, owner, "show", "--work", view["work_id"])["data"]
             for view in (first, second)]
    observation = {
        "exit_code": result.returncode,
        "first_binding_changed": after[0] != before[0],
        "second_binding_changed": after[1] != before[1],
        "payloads_changed": [(root / "payload.html").read_bytes() for root in roots] != payloads,
    }
    # Diagnostics contain only status and change flags, never credential output.
    assert observation == {
        "exit_code": 2, "first_binding_changed": False,
        "second_binding_changed": False, "payloads_changed": False,
    }
    assert json.loads(result.stdout)["error"]["code"] == "INVALID_INPUT"
    assert [view["precondition"] for view in after] == [view["precondition"] for view in before]

    # The same explicit binding remains usable, and exact acknowledgement
    # recovery precedes rereading deleted input or a later edited working tree.
    matching_key = operation()
    matched = author(product, owner, action, "--work", second["work_id"],
                     "--input", selected, key=matching_key)["data"]
    assert author(product, owner, "show", "--work", first["work_id"])["data"] == before[0]
    if action == "submit":
        assert matched["draft"]["state"] == "ready"
        job = product.data("GET", "/api/v1/jobs/" + matched["draft"]["job_id"], client=owner)
        assert job["kind"] == "local_authoring" and job["result"]["provider_execute_count"] == 0
    Path(selected).unlink()
    (roots[1] / "later.txt").write_text("retain after original acknowledgement")
    assert author(product, owner, action, "--work", second["work_id"],
                  "--input", selected, key=matching_key)["data"] == matched
    author(product, owner, action, "--work", first["work_id"],
           "--input", selected, key=matching_key, code=4)
    assert (roots[1] / "later.txt").read_text() == "retain after original acknowledgement"


def test_authoring_open_saved_precondition_cannot_silently_allocate_new_work(product, owner, tmp_path):
    project = product.data("GET", "/api/v1/projects", client=owner)["items"][0]["project_id"]
    original = author(product, owner, "open", "--project", project)["data"]
    root = Path(original["absolute_path"])
    (root / "payload.html").write_text("<h1>retain exact original work</h1>")
    malformed = dict(original)
    del malformed["work_id"]
    selected = save_selection(tmp_path, malformed, "missing-top-level-work.json")
    before_roots = sorted(path.name for path in root.parent.iterdir())
    before = author(product, owner, "show", "--work", original["work_id"])["data"]
    failed_key = operation()
    result = subprocess.run(
        [product.binary, "authoring", "open", "--data-dir", str(product.data_dir),
         "--project", project, "--input", selected, "--operation-id", failed_key,
         *owner["flags"]], text=True, capture_output=True, timeout=30,
    )
    after_roots = sorted(path.name for path in root.parent.iterdir())
    after = author(product, owner, "show", "--work", original["work_id"])["data"]
    # Observe every effect before the first assertion, including the buggy
    # successful allocation. Diagnostics contain no credentials or response body.
    assert {
        "exit_code": result.returncode,
        "original_changed": after != before,
        "payload_changed": (root / "payload.html").read_text() != "<h1>retain exact original work</h1>",
        "roots_changed": after_roots != before_roots,
    } == {"exit_code": 4, "original_changed": False, "payload_changed": False,
          "roots_changed": False}
    assert json.loads(result.stdout)["error"]["code"] == "CONFLICT"
    assert (root / "payload.html").read_text() == "<h1>retain exact original work</h1>"
    assert after["precondition"] == before["precondition"]
    assert product.request("GET", "/api/v1/operations/" + failed_key, client=owner)[0] == 404

    # Missing saved selection is not an implicit allocation request. An explicit
    # fresh open without that precondition remains valid and receipt-replayable.
    fresh_key = operation()
    fresh = author(product, owner, "open", "--project", project, key=fresh_key)["data"]
    assert fresh["work_id"] != original["work_id"] and fresh["precondition"]["lease"]
    fresh_root = Path(fresh["absolute_path"])
    (fresh_root / "later.txt").write_text("after original acknowledgement")
    assert author(product, owner, "open", "--project", project, key=fresh_key)["data"] == fresh
    released = author(product, owner, "release", "--input",
                      save_selection(tmp_path, fresh, "fresh.json"))["data"]
    recovered = author(product, owner, "open", "--receipt", fresh_key, "--input",
                       save_selection(tmp_path, released, "released.json"))["data"]
    assert recovered["work_id"] == fresh["work_id"]
    assert sorted(path.name for path in root.parent.iterdir()) == sorted([root.name, fresh_root.name])
    assert author(product, owner, "show", "--work", original["work_id"])["data"] == before
