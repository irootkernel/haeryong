"""Public synthetic purpose corpus; no provider call or host qualification."""
import json
import time
import uuid
from pathlib import Path


def lifecycle(product, owner, document, action):
    revision = product.data("GET", "/api/v1/documents/" + document, client=owner)["revision"]
    plan = product.data("POST", f"/api/v1/documents/{document}/lifecycle-plans", client=owner,
                        body={"operation": action, "expected_revision": revision})
    product.data("POST", f"/api/v1/lifecycle-plans/{plan['plan_id']}/commit", client=owner,
                 body={"plan_id": plan["plan_id"], "expected_revision": revision, "confirmed": True})


def seed(product, owner, work, *, draft=False):
    work = Path(work)
    project = product.cli(["projects", "register", "--name", "Producing project"], client=owner)["data"]["result"]["project_id"]
    other = product.cli(["projects", "register", "--name", "Other project"], client=owner)["data"]["result"]["project_id"]
    source = work / "purpose-source"
    source.mkdir()
    (source / "overview.html").write_text("<meta charset=utf-8><h1>Purpose needle</h1><p id=detail>Complete authored text</p>")
    records = {}
    def publish(label, purpose=None, project_id=project, previous=None):
        extra = ["--project", project_id]
        if previous:
            extra += ["--document", previous["document_id"], "--base-version", previous["version_id"]]
        else:
            extra += ["--new-document"]
        if purpose:
            metadata = work / (label + "-metadata.json")
            metadata.write_text(json.dumps({"document": {"purpose": purpose, "title": label}}))
            extra += ["--metadata", str(metadata)]
        _, _, result = product.import_tree(owner, source, extra=extra)
        return result
    for purpose in ["plan", "result_report", "decision_request", "investigation", "explanation", None]:
        records[purpose or "unclassified"] = publish(purpose or "unclassified", purpose)
    records["historical_plan"] = publish("historical plan", "plan")
    records["revised_report"] = publish("revised report", "result_report", previous=records["historical_plan"])
    records["archived_plan"] = publish("archived plan", "plan")
    lifecycle(product, owner, records["archived_plan"]["document_id"], "archive")
    records["trashed_plan"] = publish("trashed plan", "plan")
    lifecycle(product, owner, records["trashed_plan"]["document_id"], "trash")
    records["other_plan"] = publish("other project plan", "plan", other)
    current = product.data("GET", "/api/v1/configuration", client=owner)
    plan = product.data("POST", "/api/v1/configuration/plans", client=owner,
                        body={"scope": {"kind": "project", "project_id": project},
                              "expected_config_revision": current["config_revision"], "changes": {"name": "Renamed project"}})
    product.data("POST", f"/api/v1/configuration/plans/{plan['plan_id']}/commit", client=owner,
                 body={"expected_config_revision": plan["base_config_revision"], "confirmed": True})
    if draft:
        opened = product.cli(["authoring", "open", "--data-dir", str(product.data_dir), "--project", project,
                               "--document", records["plan"]["document_id"], "--operation-id", str(uuid.uuid4())], client=owner)["data"]
        Path(opened["absolute_path"], "overview.html").write_text("<meta charset=utf-8><h1>Unpublished decision</h1>")
        selection = work / "purpose-lease.json"
        selection.write_text(json.dumps(opened))
        saved = product.cli(["authoring", "submit", "--data-dir", str(product.data_dir), "--input", str(selection),
                              "--document-purpose", "decision_request", "--operation-id", str(uuid.uuid4())], client=owner)["data"]
        records["draft"] = saved["draft"]
    deadline = time.monotonic() + 180
    while True:
        page = product.data("GET", "/api/v1/search?q=&versions=all&lifecycle=all", client=owner)
        if page["index"]["state"] == "complete":
            break
        assert time.monotonic() < deadline, "purpose corpus indexing incomplete"
        time.sleep(.2)
    return {"project": project, "other_project": other, "records": records}


# TASK-011-05's finite saved-corpus consumer. Unlike seed(), this path reads an
# explicitly already-ready service and never initializes/authenticates a profile.
def load_authoring_corpus(manifest_path, credential_path):
    import os
    import stat
    from urllib.parse import urlsplit

    corpus = json.loads(Path(manifest_path).read_text())
    assert corpus.get("schema") == "haeryong.purpose-authoring-reader/v1", "saved corpus schema required"
    for name in ["endpoint", "library_id", "runtime_generation", "principal_id", "project_id"]:
        assert isinstance(corpus.get(name), str) and corpus[name], "saved corpus identity missing"
    url = urlsplit(corpus["endpoint"])
    assert (url.scheme == "http" and url.hostname in {"127.0.0.1", "localhost", "::1"}
            and url.port and not url.username and not url.password
            and url.path in {"", "/"} and not url.query and not url.fragment), "explicit loopback endpoint required"
    def no_auth_input(value):
        if isinstance(value, dict):
            return all(key not in {"token", "credential", "owner_credential_file", "credential_file"} and no_auth_input(item) for key, item in value.items())
        return not isinstance(value, list) or all(no_auth_input(item) for item in value)
    assert no_auth_input(corpus), "credentials are separate from corpus"
    cases = corpus.get("cases")
    assert isinstance(cases, list) and cases, "exact saved cases required"
    seen = set()
    for case in cases:
        assert isinstance(case.get("id"), str) and case["id"] not in seen, "unique case identity required"
        seen.add(case["id"])
        assert case.get("purpose") in {"plan", "result_report", "decision_request", "investigation", "explanation", "unclassified"}
        for name in ["document_id", "version_id", "page_path"]:
            assert isinstance(case.get(name), str) and case[name], "exact case target missing"
        assert isinstance(case.get("current"), bool), "current/historical basis required"
        assert isinstance(case.get("required_texts"), list) and all(isinstance(t, str) and t for t in case["required_texts"])
    assert {case["purpose"] for case in cases if case["current"]} >= {
        "plan", "result_report", "decision_request", "investigation", "explanation", "unclassified"
    }, "five current purposes and explicit unclassified supplement required"
    for name in ["personal_records", "references", "unavailable"]:
        assert isinstance(corpus.get(name), list) and corpus[name], "nonempty saved observation basis required"
    for branch in [corpus.get("branch"), corpus.get("plan_branch")]:
        assert isinstance(branch, dict) and branch.get("case_id") in seen, "actual E/Plan branch basis required"
        for name in ["page_path", "select_selector", "value", "result_selector", "expected_text"]:
            assert isinstance(branch.get(name), str) and branch[name], "actual branch observable missing"
    assert isinstance(corpus.get("page_links"), list) and corpus["page_links"], "ordinary page navigation basis required"
    for record in corpus["personal_records"]:
        assert isinstance(record.get("note_body"), str) and record["note_body"], "exact old note display basis required"
    # Read exactly the supplied remembered-owner file; no profile/client search,
    # fallback credential, new pairing or credential copy.
    fd = os.open(credential_path, os.O_RDONLY | os.O_NOFOLLOW)
    try:
        info = os.fstat(fd)
        assert stat.S_ISREG(info.st_mode) and info.st_uid == os.getuid() and stat.S_IMODE(info.st_mode) == 0o600, "private owner credential required"
        with os.fdopen(fd, "r", closefd=False) as stream:
            owner = json.load(stream)
    finally:
        os.close(fd)
    assert owner.get("endpoint", "").rstrip("/") == corpus["endpoint"].rstrip("/"), "credential endpoint mismatch"
    assert owner.get("library_id") == corpus["library_id"], "credential library mismatch"
    assert owner.get("profile"), "remembered profile identity required"
    assert isinstance(owner.get("token"), str) and owner["token"], "remembered owner token required"
    if "profile" in corpus:
        assert owner["profile"] == corpus["profile"], "credential profile mismatch"
    return corpus, owner["token"]


def observe_authoring_corpus(corpus, token):
    """Normal passive GET projections only; no direct DB or authoring action."""
    import hashlib
    from urllib.error import HTTPError
    from urllib.parse import urlencode
    from urllib.request import Request, urlopen

    reads = []
    def get(path, *, raw=False):
        assert path.startswith("/api/v1/") and not path.startswith("//"), "product read path required"
        request = Request(corpus["endpoint"].rstrip("/") + path,
                          headers={"Authorization": "Bearer " + token, "Haeryong-Passive-Read": "1"})
        try:
            with urlopen(request, timeout=30) as response:
                body = response.read()
                reads.append({"method": "GET", "path": path, "status": response.status})
        except HTTPError as error:
            raise AssertionError("saved product read refused: HTTP " + str(error.code)) from None
        return body if raw else json.loads(body)["data"]

    def pages(path, params=None):
        rows, cursor = [], None
        while True:
            query = dict(params or {}, **({"cursor": cursor} if cursor else {}))
            page = get(path + ("?" + urlencode(query) if query else ""))
            rows.extend(page["items"])
            cursor = page["next_cursor"]
            if not cursor:
                return rows

    capabilities = get("/api/v1/capabilities")
    assert capabilities["library_id"] == corpus["library_id"], "serving library changed"
    assert capabilities["runtime_generation"] == corpus["runtime_generation"], "serving runtime changed"
    assert capabilities["features"].get("document_purpose") is True and capabilities["features"].get("purpose_discovery") is True
    session = get("/api/v1/session")
    assert session["principal_id"] == corpus["principal_id"] and session["scope"]["kind"] == "owner", "current owner required"
    observed = []
    for case in corpus["cases"]:
        version = get("/api/v1/versions/" + case["version_id"])
        assert version["document_id"] == case["document_id"]
        assert version.get("document_purpose", "unclassified") == case["purpose"]
        if case["current"]:
            rows = pages("/api/v1/documents", {"project_id": corpus["project_id"], "document_purpose": case["purpose"], "limit": 1})
            assert any(row["document_id"] == case["document_id"] and row["purpose_version_id"] == case["version_id"] for row in rows), "published discovery basis mismatch"
        observed.append({"case_id": case["id"], "version_id": version["version_id"],
                         "document_purpose": version.get("document_purpose"),
                         "project_name_snapshot": version.get("project_name_snapshot"),
                         "default_page": version.get("default_page")})
    for record in corpus["personal_records"]:
        route = "/api/v1/annotations/" + record["annotation_id"]
        note = get(route)
        assert note["anchor"]["version_id"] == record["version_id"] and note["revision"] == record["revision"]
        context = get(route + "/context?" + urlencode({"revision": record["revision"]}), raw=True)
        assert hashlib.sha256(context).hexdigest() == record["context_sha256"]
        assert len(pages(route + "/history")) == record["note_history_count"]
        base = "/api/v1/versions/" + record["version_id"]
        assert get(base + "/review")["value"]["state"] == record["review_state"]
        assert len(pages(base + "/review/history")) == record["review_history_count"]
    for expected in corpus["references"]:
        source = "/api/v1/versions/" + expected["source_version_id"]
        row = get(source + "/references/resolve?" + urlencode({"reference_id": expected["reference_id"]}))
        assert row["resolution"] == "resolved"
        assert row["target"]["version_id"] == expected["target_version_id"]
        assert row["target"]["document_id"] == expected["target_document_id"]
        assert row["target"]["page_path"] == expected["target_page_path"]
        assert row["target"]["page_query"] == expected.get("page_query", "")
        assert row["target"]["page_fragment"] == expected.get("page_fragment", "")
        edges = pages("/api/v1/versions/" + expected["target_version_id"] + "/backlinks", {"limit": 1})
        assert any(edge["from"]["version_id"] == expected["source_version_id"] and edge["reference_id"] == expected["reference_id"] for edge in edges)
    for expected in corpus["unavailable"]:
        rows = pages("/api/v1/versions/" + expected["source_version_id"] + "/references", {"limit": 1})
        row = next(row for row in rows if row["id"] == expected["reference_id"])
        assert row["resolution"] == "unavailable" and row["target"] is None
        if "reason" in expected:
            assert row["reason"] == expected["reason"]
    return {"reads": reads, "cases": observed, "provider_calls": 0,
            "scope": "normal current-authority passive GET projections; distinct from actual rendered content and semantic support"}
