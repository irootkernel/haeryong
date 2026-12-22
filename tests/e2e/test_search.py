"""M4 public search/CLI, complete-body and unchanged-F12 responsiveness evidence."""
import hashlib
import importlib.util
import json
import math
import os
from pathlib import Path
import subprocess
import time
import threading
import urllib.parse

import pytest

from .harness import digest, write_json
from .test_search_jobs import derived_jobs

pytestmark = [pytest.mark.e2e, pytest.mark.e2e_system]


def lookup(product, owner, text="", **filters):
    return product.data("GET", "/api/v1/search?" + urllib.parse.urlencode({"q": text, **filters}), client=owner)


def ready(product, owner, version, timeout=120, probe=None):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        rows = derived_jobs(product, owner, version)
        assert len(rows) == 1
        job = product.data("GET", "/api/v1/jobs/" + rows[0]["job_id"], client=owner)
        if probe:
            probe(job)
        if job["state"] == "completed":
            return job
        assert job["state"] not in {"failed", "cancelled"}, "search indexing failed"
        time.sleep(0.1)
    pytest.fail("search did not complete within the test workload budget")


def test_search_SC08_public_cli_errors_head_literals_and_pagination(product, owner, tmp_path):
    source = tmp_path / "input"
    source.mkdir()
    (source / "z.html").write_text("<p>readSource 검토 승인</p>")
    (source / "a.html").write_text("<p>resourceful 승인 검토</p>")
    (source / "unknown.attachment").write_bytes(b"preserved")
    _, _, published = product.import_tree(owner, source)
    version = published["version_id"]
    ready(product, owner, version)
    page = lookup(product, owner, "source", kind="page", limit=1)
    assert [row["page_path"] for row in page["items"]] == ["z.html"]
    assert page["total_matches"] == "2" and page["next_cursor"]
    assert page["index"]["reasons"] == [{"code": "unsupported_body", "version_count": "1"}]
    cli = product.cli(["search", "--query", "source", "--kind", "page", "--limit", "1"], client=owner)["data"]
    assert cli == page
    product.stop()
    product.start()
    next_page = lookup(product, owner, "source", kind="page", limit=1, cursor=page["next_cursor"])
    assert [row["page_path"] for row in next_page["items"]] == ["a.html"]
    for text in ("", " \t\n "):
        empty = lookup(product, owner, text)
        assert empty["items"] == [] and empty["total_matches"] == "0" and empty["next_cursor"] is None
        assert empty["index"]["state"] == "complete"
        assert product.cli(["search", "--query", text], client=owner)["data"] == empty
    assert [row["page_path"] for row in lookup(product, owner, '"검토 승인"', kind="page")["items"]] == ["z.html"]
    for text in ("OR", "NEAR", "*", "-", "body:source", '"read source"'):
        assert lookup(product, owner, text, kind="page")["items"] == []
    status, body, fields = product.request("HEAD", "/api/v1/search?q=source", client=owner, raw=True)
    assert status == 200 and body == b"" and fields["Cache-Control"] == "no-store"
    assert int(fields["Content-Length"]) > 0
    assert product.data("GET", "/api/v1/capabilities", client=owner)["features"]["search"] is True


@pytest.mark.deploy
def test_search_SC16_independent_large_unique_boundaries_and_terminal_tail(product, owner, tmp_path):
    generator = Path(__file__).parents[1] / "fixtures" / "search-large" / "generate.py"
    spec = importlib.util.spec_from_file_location("search_large", generator)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    source = tmp_path / "large-body"
    identity = module.generate(source)
    # Freeze actual bytes, offsets and exact literals before import/query execution.
    (tmp_path / "large-oracle.json").write_text(json.dumps(identity, sort_keys=True))
    started = time.monotonic()
    _, _, published = product.import_tree(owner, source, timeout=120)
    version = published["version_id"]
    ready(product, owner, version, timeout=1500)
    for row in identity["markers"]:
        result = lookup(product, owner, '"' + row["literal"] + '"', kind="page")
        assert [(hit["version_id"], hit["page_path"]) for hit in result["items"]] == [(version, "large.html")], row["literal"]
        assert result["index"]["html_complete"] == result["index"]["html_total"] == "1"
        assert result["index"]["state"] == "complete"
    status, payload, _ = product.request("GET", f"/api/v1/versions/{version}/file?path=large.html", client=owner, raw=True)
    assert status == 200 and hashlib.sha256(payload).hexdigest() == identity["sha256"]
    sc16_report = identity | {"index_and_import_seconds": time.monotonic() - started}
    if path := os.environ.get("HAERYONG_SC16_REPORT"):
        write_json(path, sc16_report)


def percentiles(values):
    values = sorted(values)
    return {"n": len(values), "p50_ms": values[math.ceil(len(values) * .50) - 1],
            "p95_ms": values[math.ceil(len(values) * .95) - 1], "max_ms": values[-1]}


class F12SearchProbe:
    """SC20 observer from F12 publication across canonical transfer restart; no second F12 import."""
    def __init__(self, product, owner, canonical, version):
        self.product, self.owner, self.canonical, self.version = product, owner, canonical, version
        self.started = time.monotonic()
        self.stopped = threading.Event()
        self._wake = threading.Event()
        self.reads, self.metadata, self.searches, self.rss = [], [], [], []
        self.stages, self.errors = set(), []
        self.completed = None
        self.retryable_searches = 0
        self.thread = threading.Thread(target=self.observe, daemon=True)
        self.thread.start()

    def pause(self):
        self._wake.set()
        self.thread.join(31)
        assert not self.thread.is_alive(), "SC20 observer did not pause"

    def resume(self):
        assert not self.stopped.is_set()
        self._wake.clear()
        self.thread = threading.Thread(target=self.observe, daemon=True)
        self.thread.start()

    def observe(self):
        try:
            while not self.stopped.is_set() and not self._wake.is_set():
                rows = derived_jobs(self.product, self.owner, self.version)
                assert len(rows) == 1
                job = self.product.data("GET", "/api/v1/jobs/" + rows[0]["job_id"], client=self.owner)
                result = job.get("result") or {}
                if stage := result.get("stage"):
                    self.stages.add(stage)
                before = time.monotonic()
                status, payload, _ = self.product.request(
                    "GET", f"/api/v1/versions/{self.version}/file?path=first.html", client=self.owner, raw=True)
                self.reads.append((time.monotonic() - before) * 1000)
                assert status == 200 and digest(payload) == self.canonical["files"]["first.html"]["sha256"]
                before = time.monotonic()
                files = self.product.data("GET", f"/api/v1/versions/{self.version}/files?limit=1", client=self.owner)
                self.metadata.append((time.monotonic() - before) * 1000)
                assert len(files["items"]) == 1
                before = time.monotonic()
                status, response, _ = self.product.request("GET", "/api/v1/search?q=first.html&kind=page", client=self.owner)
                self.searches.append((time.monotonic() - before) * 1000)
                if status == 503:
                    assert response["error"]["code"] == "SERVICE_RECOVERING" and response["error"]["retryable"] is True
                    assert response["error"]["details"]["reason"] == "query_timeout"
                    self.retryable_searches += 1
                else:
                    assert status == 200
                    search_result = response["data"]
                    assert int(search_result["index"]["html_complete"]) <= int(search_result["index"]["html_total"])
                usage = subprocess.check_output(["ps", "-o", "rss=", "-p", str(self.product.process.pid)], text=True)
                self.rss.append(int(usage.strip()) * 1024)
                assert job["state"] not in {"failed", "cancelled"}
                if job["state"] == "completed":
                    assert result.get("files_done") == result.get("files_total") == "1031"
                    if self.completed is None:
                        self.completed = time.monotonic()
                    return
                self._wake.wait(2)
        except BaseException as error:
            self.errors.append(error)

    def close(self):
        self.stopped.set()
        self._wake.set()
        self.thread.join(31)
        assert not self.thread.is_alive(), "SC20 observer did not stop"

    def finish(self, timeout):
        self.thread.join(timeout)
        assert not self.thread.is_alive(), "SC20 resumed index observation exceeded its separate hang guard"
        assert not self.errors, f"SC20 public read/progress observation failed: {self.errors!r}"
        assert self.completed is not None and len(self.reads) > 1 and "extract" in self.stages
        for term, kind, path in [("first.html", "page", "first.html"),
                                 ("deep/nested/large.html", "page", "deep/nested/large.html"),
                                 ("unknown.attachment", "attachment", "unknown.attachment")]:
            result = lookup(self.product, self.owner, term, kind=kind)
            assert path in {hit["page_path"] for hit in result["items"]}
            assert result["index"]["state"] == "complete"
            assert result["index"]["files_total"] == result["index"]["files_discovered"] == "1031"
        short = None
        for attempt in range(5):
            before = time.monotonic()
            status, response, _ = self.product.request("GET", "/api/v1/search?q=aa&kind=page", client=self.owner)
            if (
                status == 503
                and isinstance(response, dict)
                and (response.get("error") or {}).get("code") == "SERVICE_RECOVERING"
                and (response.get("error") or {}).get("retryable") is True
                and ((response.get("error") or {}).get("details") or {}).get("reason") == "query_timeout"
                and attempt < 4
            ):
                self.retryable_searches += 1
                continue
            assert status == 200, f"HTTP {status}: GET /api/v1/search"
            short = response["data"]
            break
        assert short is not None
        short_ms = (time.monotonic() - before) * 1000
        assert [(hit["version_id"], hit["page_path"]) for hit in short["items"]] == [(self.version, "deep/nested/large.html")]
        assert short["total_matches"] == "1"
        sizes = {suffix or "db": (self.product.data_dir / "storage" / ("library.sqlite" + suffix)).stat().st_size
                 for suffix in ("", "-wal")}
        return {"two_character_full_body_fallback_ms": short_ms, "resumed_index_observation_seconds": self.completed - self.started,
                "small_file_reads": percentiles(self.reads), "metadata_reads": percentiles(self.metadata),
                "searches": percentiles(self.searches), "max_sampled_rss_bytes": max(self.rss), "sizes": sizes,
                "transaction_timing": "separate instrumented persistence spec", "sampling_interval_seconds": 2, "retryable_searches": self.retryable_searches,
                "observation_scope": "extraction from publication across canonical transfer restart; overlaps pre- and post-restart downloads",
                "canonical_bytes_unchanged": True}
