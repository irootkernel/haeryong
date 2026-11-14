"""Purpose metadata through real authenticated CLI/HTTP and whole-tree import."""
import json
import hashlib

import pytest
from tests.contracts import contract as c

pytestmark = pytest.mark.e2e


def test_document_purpose_public_cli_import_revision_restart_and_invalid_input(product, owner, tmp_path):
    source = tmp_path / "authored"
    source.mkdir()
    original = b"<html><script>globalThis.normal=true</script>complete plan</html>"
    (source / "overview.html").write_bytes(original)
    project = product.data("GET", "/api/v1/projects", client=owner)["items"][0]
    retained = []
    capabilities = product.data("GET", "/api/v1/capabilities", client=owner)
    assert capabilities["features"]["document_purpose"] is True
    for purpose in ("plan", "result_report", "decision_request", "investigation", "explanation", None):
        extra = ["--new-document"]
        if purpose is not None:
            metadata = tmp_path / (purpose + ".json")
            metadata.write_text(json.dumps({"document": {"purpose": purpose}}))
            extra.extend(["--metadata", str(metadata)])
        _, _, result = product.import_tree(owner, source, extra=extra)
        version = product.data("GET", "/api/v1/versions/" + result["version_id"], client=owner)
        assert version.get("document_purpose") == purpose
        assert ("document_purpose" in version) is (purpose is not None)
        assert version["project_name_snapshot"] == project["name"]
        status, manifest_bytes, _ = product.request("GET", version["manifest_url"], client=owner, raw=True)
        assert status == 200
        assert hashlib.sha256(manifest_bytes).hexdigest() == version["manifest_sha256"]
        manifest = json.loads(manifest_bytes)
        c.validate("generated_metadata", manifest)
        assert manifest["document"]["project_name_snapshot"] == project["name"]
        assert manifest["document"].get("purpose") == purpose
        assert ("purpose" in manifest["document"]) is (purpose is not None)
        cli = product.cli(["documents", "show", result["document_id"], "--version", result["version_id"]], client=owner)["data"]
        assert cli == version
        _, _, revised = product.import_tree(owner, source, extra=["--document", result["document_id"], "--base-version", result["version_id"]])
        next_version = product.data("GET", "/api/v1/versions/" + revised["version_id"], client=owner)
        assert next_version.get("document_purpose") == purpose
        assert ("document_purpose" in next_version) is (purpose is not None)
        assert next_version["document_id"] == result["document_id"]
        assert next_version["payload_sha256"] == version["payload_sha256"]
        retained.extend((version, next_version))
    malformed = tmp_path / "bad-purpose.json"
    malformed.write_text('{"document":{"purpose":"not_a_purpose"}}')
    failure = product.cli(["import", str(source), "--new-document", "--metadata", str(malformed)], client=owner, code=2)
    assert failure["error"]["code"] == "INVALID_INPUT"
    assert failure["error"]["message"] == "PACKAGE_INVALID"
    assert (source / "overview.html").read_bytes() == original
    product.stop()
    product.start()
    for version in retained:
        assert product.data("GET", "/api/v1/versions/" + version["version_id"], client=owner) == version
