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
