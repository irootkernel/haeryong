"""Purpose discovery through real public HTTP/CLI, lifecycle and immutable history."""
import json
import uuid
from urllib.parse import urlencode

import pytest

from tests.manual.purpose_support import seed

pytestmark = pytest.mark.e2e


def test_purpose_discovery_public_composition_history_and_transport_parity(product, owner, tmp_path):
    corpus = seed(product, owner, tmp_path, draft=True)
    project, records = corpus["project"], corpus["records"]
    features = product.data("GET", "/api/v1/capabilities", client=owner)["features"]
    assert features["document_purpose"] and features["purpose_discovery"]
    for route, body in [
        ("/api/v1/versions/" + records["plan"]["version_id"] + "/review", {"action": "start", "state": "reviewing"}),
        ("/api/v1/documents/" + records["plan"]["document_id"] + "/revisit", {"flag": True}),
    ]:
        product.data("PUT", route, client=owner, body=body,
                     headers={"Idempotency-Key": str(uuid.uuid4()), "If-None-Match": "*"})
    personal = product.data("GET", "/api/v1/documents?" + urlencode({"project_id": project, "review": "reviewing", "revisit": "true", "document_purpose": "plan"}), client=owner)
    assert [row["document_id"] for row in personal["items"]] == [records["plan"]["document_id"]]
    assert product.cli(["documents", "list", "--project", project, "--review", "reviewing", "--revisit", "true", "--document-purpose", "plan"], client=owner)["data"] == personal
    for purpose in ["plan", "result_report", "decision_request", "investigation", "explanation", "unclassified"]:
        params = {"project_id": project, "lifecycle": "active", "document_purpose": purpose, "limit": 1}
        found = []
        cursor = None
        while True:
            current = dict(params, **({"cursor": cursor} if cursor else {}))
            page = product.data("GET", "/api/v1/documents?" + urlencode(current), client=owner)
            args = ["documents", "list", "--project", project, "--lifecycle", "active", "--document-purpose", purpose, "--limit", "1"]
            if cursor:
                args += ["--cursor", cursor]
            assert product.cli(args, client=owner)["data"] == page
            assert len(page["items"]) == 1
            found += page["items"]
            cursor = page["next_cursor"]
            if not cursor:
                break
        expected = [records[purpose]["document_id"]]
        if purpose == "result_report":
            expected += [records["revised_report"]["document_id"]]
        assert {row["document_id"] for row in found} == set(expected)
        assert all(row["project_name_snapshot"] == "Producing project" for row in found)
        for row in found:
            exact = product.data("GET", "/api/v1/versions/" + row["purpose_version_id"], client=owner)
            assert exact.get("document_purpose") == row.get("document_purpose")
        params = dict(q="needle", project_id=project, lifecycle="all", versions="all", kind="page", document_purpose=purpose, limit=1)
        pages, cursor, versions = [], None, []
        while True:
            current = dict(params, **({"cursor": cursor} if cursor else {}))
            page = product.data("GET", "/api/v1/search?" + urlencode(current), client=owner)
            args = ["search", "--query", "needle", "--project", project, "--lifecycle", "all", "--versions", "all", "--kind", "page", "--document-purpose", purpose, "--limit", "1"]
            if cursor:
                args += ["--cursor", cursor]
            assert product.cli(args, client=owner)["data"] == page
            pages.append(page)
            versions += [row["version_id"] for row in page["items"]]
            cursor = page["next_cursor"]
            if not cursor:
                break
        expected_versions = [records[purpose]["version_id"]]
        if purpose == "plan":
            expected_versions += [records["historical_plan"]["version_id"], records["archived_plan"]["version_id"]]
        if purpose == "result_report":
            expected_versions += [records["revised_report"]["version_id"]]
        assert set(versions) == set(expected_versions)
        assert all(page["total_matches"] == str(len(expected_versions)) and page["index"]["versions_total"] == str(len(expected_versions)) for page in pages)
        assert records["trashed_plan"]["version_id"] not in json.dumps(pages)
        assert records["other_plan"]["version_id"] not in json.dumps(pages)
    assert product.data("GET", "/api/v1/documents?" + urlencode({"project_id": project, "lifecycle": "archived", "document_purpose": "plan"}), client=owner)["items"][0]["document_id"] == records["archived_plan"]["document_id"]
    assert records["draft"]["document_purpose"] == "decision_request"
    for path in ["/api/v1/documents", "/api/v1/search?q=needle"]:
        separator = "&" if "?" in path else "?"
        for value in ["", "unknown", "PLAN", "null"]:
            status, error, _ = product.request("GET", path + separator + urlencode({"document_purpose": value}), client=owner)
            assert status == 400 and error["error"]["code"] == "INVALID_REQUEST"
        status, _, _ = product.request("GET", path + separator + "document_purpose=plan&document_purpose=explanation", client=owner)
        assert status == 400
    product.cli(["documents", "list", "--document-purpose", ""], client=owner, code=2)
    product.cli(["search", "--query", "needle", "--document-purpose", ""], client=owner, code=2)
    product.stop()
    product.start()
    exact = product.data("GET", "/api/v1/versions/" + records["historical_plan"]["version_id"], client=owner)
    assert exact["document_purpose"] == "plan" and exact["project_name_snapshot"] == "Producing project"
