"""M3 public durable work plus M4 safe reason/readback and restart query extensions."""
import time
import urllib.parse

import pytest

pytestmark = [pytest.mark.e2e, pytest.mark.e2e_system]


def derived_jobs(product, owner, version):
    rows = product.data("GET", "/api/v1/jobs", client=owner)["items"]
    return [row for row in rows if row["kind"] == "derived_index"
            and row.get("result", {}).get("version_id") == version
            and row.get("result", {}).get("work_kind") == "search"]


def assert_progress(value, version):
    assert set(value) == {"version_id", "work_kind", "stage", "files_done", "files_total",
                          "bytes_done", "bytes_total", "pages_done", "pages_total", "failed", "checkpoint"}
    assert value["version_id"] == version
    assert value["work_kind"] == "search"
    assert value["stage"] in {"inventory", "extract", "commit", "complete"}
    for key in ("files_done", "files_total", "bytes_done", "bytes_total", "pages_done", "pages_total", "failed"):
        assert value[key] is None or (isinstance(value[key], str) and value[key].isdecimal())
    assert len(value["checkpoint"]) == 64


def test_search_jobs_public_progress_restart_and_original_bytes(product, owner, tmp_path):
    source = tmp_path / "search-pages"
    source.mkdir()
    bodies = {}
    # Enough serial pages to stop real work between public checkpoints, without
    # timing the parser or adding a test-only production switch.
    for number in range(80):
        name = f"page-{number:03}.html"
        body = (f"<html><title>Page {number}</title><p id='retry'>readSource 한국어 "
                + "retained text " * 400 + f" unique-tail-{number}</p></html>").encode()
        (source / name).write_bytes(body)
        bodies[name] = body
    (source / "raw.bin").write_bytes(b"original attachment\x00")
    key, accepted, published = product.import_tree(owner, source, timeout=180)
    version = published["version_id"]
    deadline = time.monotonic() + 30
    running = None
    while time.monotonic() < deadline:
        rows = derived_jobs(product, owner, version)
        assert len(rows) == 1
        job = product.data("GET", "/api/v1/jobs/" + rows[0]["job_id"], client=owner)
        assert_progress(job["result"], version)
        if 0 < int(job["result"]["pages_done"]) < 80:
            running = job
            break
        assert job["state"] not in {"failed", "cancelled", "completed"}
        time.sleep(0.02)
    assert running is not None, "no public partial-page checkpoint observed"
    product.stop(kill=True)
    product.start()
    resumed = product.data("GET", "/api/v1/jobs/" + running["job_id"], client=owner)
    assert resumed["attempt_generation"] > running["attempt_generation"]
    assert int(resumed["result"]["pages_done"]) >= int(running["result"]["pages_done"])
    completed = None
    resume_deadline = time.monotonic() + 90
    while time.monotonic() < resume_deadline:
        probe = product.data("GET", "/api/v1/jobs/" + running["job_id"], client=owner)
        state = probe["state"]
        if state == "completed":
            completed = probe
            break
        if state in {"failed", "cancelled"}:
            raise AssertionError(f"resumed search job ended {state}: {probe}")
        assert state in {"interrupted", "queued", "running"}, (
            f"unexpected resumed search job state {state}: {probe}"
        )
        time.sleep(0.05)
    assert completed is not None, f"timed out waiting for resumed search job {running['job_id']} to complete"
    assert completed["job_id"] == running["job_id"]
    assert completed["state"] == "completed"
    final = completed["result"]
    assert_progress(final, version)
    assert final["pages_done"] == final["pages_total"] == "80"
    assert final["files_done"] == final["files_total"] == "81"
    assert final["failed"] == "0"
    assert final["stage"] == "complete"
    # M4: restarted persisted derived bodies are queried by their exact immutable version/page.
    hits = product.data("GET", "/api/v1/search?q=unique-tail-79&kind=page", client=owner)
    assert [(row["version_id"], row["page_path"]) for row in hits["items"]] == [(version, "page-079.html")]
    assert hits["index"]["state"] == "complete"

    # Replaying the completed CLI import retains both import and derived identity.
    replay = product.cli(["import", str(source), "--operation-id", key], client=owner, timeout=180)["data"]
    assert replay["result"]["job_id"] == accepted["result"]["job_id"]
    assert [row["job_id"] for row in derived_jobs(product, owner, version)] == [running["job_id"]]
    for name in ("page-000.html", "page-079.html", "raw.bin"):
        status, body, _ = product.request("GET", f"/api/v1/versions/{version}/file?"
                                          + urllib.parse.urlencode({"path": name}), client=owner, raw=True)
        assert status == 200
        assert body == bodies.get(name, b"original attachment\x00")
    features = product.data("GET", "/api/v1/capabilities", client=owner)["features"]
    assert features["search"] is True
