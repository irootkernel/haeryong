"""Optional purpose fields; runtime admission and persistence have separate tests."""
import pytest
import contract as c

pytestmark = pytest.mark.integration


def test_document_purpose_optional_closed_and_distinct_from_service_snapshot():
    c.metadata({}, [])
    for purpose in ("plan", "result_report", "decision_request", "investigation", "explanation"):
        assert c.metadata({"document": {"purpose": purpose}}, [])["document"]["purpose"] == purpose
    for purpose in ("", "PLAN", "other", None, 1):
        with pytest.raises(c.ContractError):
            c.metadata({"document": {"purpose": purpose}}, [])
    with pytest.raises(c.ContractError):
        c.metadata({"document": {"project_name_snapshot": "forged"}}, [])


def test_generation_purpose_is_optional_but_closed_when_supplied():
    request = {"project_id": "11111111-1111-4111-8111-111111111111", "document_id": None,
               "intent": "draft", "prompt": "Explain the plan", "source_selection": {"selections": []}}
    c.validate("generation_request", request)
    for purpose in ("plan", "result_report", "decision_request", "investigation", "explanation"):
        c.validate("generation_request", {**request, "document_purpose": purpose})
    for purpose in (None, "", "other", 1):
        with pytest.raises(c.ContractError):
            c.validate("generation_request", {**request, "document_purpose": purpose})
    with pytest.raises(c.ContractError):
        c.validate("generation_request", {**request, "project_name_snapshot": "forged"})


def test_generated_manifest_and_receipt_optional_shapes_keep_closed_legacy_contracts():
    """Full runtime-shaped fixtures; actual emitted bytes have separate evidence."""
    from copy import deepcopy
    import json
    from pathlib import Path

    document = "11111111-1111-4111-8111-111111111111"
    project = "22222222-2222-4222-8222-222222222222"
    version = "33333333-3333-4333-8333-333333333333"
    created = "2026-11-14T01:00:00Z"
    manifest = {"schema_version": "1.0", "viewer_profile": "html_js_v1", "source_basis": "unverified",
                "document": {"id": document, "project_id": project, "title": "Complete plan"},
                "version": {"id": version, "base_version_id": None, "source_intent": None, "created_at": created},
                "content": {"default_page": "read.html", "inventory": f"/api/v1/versions/{version}/files",
                            "payload_sha256": "a" * 64}}
    normalization = {"document_id": document, "version_id": version, "base_version_id": None,
                     "created_at": created, "title_snapshot": "Complete plan", "omitted_fields": [],
                     "schema_version": "1.0", "normalizer_version": "1.0", "project_id": project}
    c.validate("generated_metadata", manifest)
    c.validate("normalization_context", normalization)
    values = ["plan", "result_report", "decision_request", "investigation", "explanation"]
    assert c.SCHEMA["shared_enums"]["document.purpose"] == values
    embedded = json.loads((Path(__file__).parents[2] / "internal/application/configuration/schema.json").read_text())
    assert embedded["shared_enums"]["document.purpose"] == values
    for name in ("generated_metadata", "normalization_context"):
        assert embedded["$defs"][name] == c.SCHEMA["$defs"][name]
    for purpose in [*values, None]:
        output = deepcopy(manifest)
        receipt = deepcopy(normalization)
        output["document"]["project_name_snapshot"] = "Producing project"
        receipt["project_name_snapshot"] = "Producing project"
        if purpose is not None:
            output["document"]["purpose"] = purpose
            receipt["document_purpose"] = purpose
        c.validate("generated_metadata", output)
        c.validate("normalization_context", receipt)
    for bad in (None, "", "PLAN", 3):
        output = deepcopy(manifest)
        output["document"]["purpose"] = bad
        with pytest.raises(c.ContractError):
            c.validate("generated_metadata", output)
        with pytest.raises(c.ContractError):
            c.validate("normalization_context", {**normalization, "document_purpose": bad})
    for name, value in (("generated_metadata", manifest), ("normalization_context", normalization)):
        with pytest.raises(c.ContractError):
            c.validate(name, {**value, "unexpected": True})
        missing = deepcopy(value)
        del missing["schema_version"]
        with pytest.raises(c.ContractError):
            c.validate(name, missing)

def test_purpose_discovery_selectors_are_not_stored_classifications():
    selectors = ["plan", "result_report", "decision_request", "investigation", "explanation", "unclassified"]
    for selector in selectors:
        c.validate("search_query", {"q": "needle", "document_purpose": selector})
        c.validate("search_filters", {"project_id": None, "lifecycle": "all", "versions": "all", "kind": None, "document_purpose": selector})
    for value in ["", None, 1, "other"]:
        with pytest.raises(c.ContractError):
            c.validate("search_query", {"document_purpose": value})
    with pytest.raises(c.ContractError):
        c.metadata({"document": {"purpose": "unclassified"}}, [])
    c.validate("search_error_details", {"reason": "invalid_document_purpose"})


QUERY_DOCUMENT_REQUIRED = (
    "document_id", "project_id", "title", "lifecycle", "latest_version_id",
    "revision", "updated_at", "versions_url", "etag",
)
PURPOSE_BASIS = "33333333-3333-4333-8333-333333333333"
PROJECT_SNAPSHOT = "Producing project"


@pytest.fixture
def query_document():
    document = "22222222-2222-4222-8222-222222222222"
    return {"document_id": document,
            "project_id": "11111111-1111-4111-8111-111111111111",
            "title": "Ordinary result", "lifecycle": "active",
            "latest_version_id": PURPOSE_BASIS, "revision": 1,
            "updated_at": "2026-11-14T01:00:00Z",
            "versions_url": f"/api/v1/documents/{document}/versions",
            "etag": '"opaque-document"'}


@pytest.mark.parametrize("metadata", [
    pytest.param({}, id="legacy-absent"),
    pytest.param({"project_name_snapshot": PROJECT_SNAPSHOT, "purpose_version_id": PURPOSE_BASIS},
                 id="unclassified-readable-basis"),
    *[pytest.param({"document_purpose": purpose, "project_name_snapshot": PROJECT_SNAPSHOT,
                    "purpose_version_id": PURPOSE_BASIS}, id=purpose)
      for purpose in ("plan", "result_report", "decision_request", "investigation", "explanation")],
    pytest.param({"document_purpose": "plan", "purpose_version_id": PURPOSE_BASIS},
                 id="snapshot-omitted"),
    pytest.param({"document_purpose": "plan", "project_name_snapshot": PROJECT_SNAPSHOT},
                 id="basis-omitted"),
    pytest.param({"document_purpose": "plan"}, id="purpose-only"),
    pytest.param({"project_name_snapshot": PROJECT_SNAPSHOT}, id="snapshot-only"),
    pytest.param({"purpose_version_id": PURPOSE_BASIS}, id="basis-only"),
])
def test_query_document_optional_metadata_preserves_legacy_and_current_shapes(query_document, metadata):
    from copy import deepcopy

    value = {**query_document, **metadata}
    original = deepcopy(value)
    c.validate("query_document", value)
    c.validate("query_document_list", {"items": [value], "next_cursor": None})
    assert value == original


@pytest.mark.parametrize("field,value", [
    *[pytest.param("document_purpose", value, id="purpose-" + name)
      for name, value in (("null", None), ("empty", ""), ("uppercase", "PLAN"),
                          ("unknown", "other"), ("selector-only", "unclassified"),
                          ("integer", 1), ("boolean", True), ("array", []), ("object", {}))],
    *[pytest.param("project_name_snapshot", value, id="snapshot-" + name)
      for name, value in (("null", None), ("integer", 1), ("boolean", True),
                          ("array", []), ("object", {}))],
    *[pytest.param("purpose_version_id", value, id="basis-" + name)
      for name, value in (("null", None), ("malformed", "not-an-id"), ("integer", 1),
                          ("boolean", True), ("array", []), ("object", {}))],
])
def test_query_document_supplied_metadata_stays_typed_and_closed(query_document, field, value):
    with pytest.raises(c.ContractError) as rejected:
        c.validate("query_document", {**query_document, field: value})
    expected_code = "INVALID_ENUM" if field == "document_purpose" and isinstance(value, str) else "INVALID_REQUEST"
    assert rejected.value.code == expected_code
    assert rejected.value.field == "/" + field


@pytest.mark.parametrize("field", QUERY_DOCUMENT_REQUIRED)
def test_query_document_existing_required_members_stay_required(query_document, field):
    assert set(c.SCHEMA["$defs"]["query_document"]["required"]) == set(QUERY_DOCUMENT_REQUIRED)
    value = {**query_document, "document_purpose": "plan",
             "project_name_snapshot": PROJECT_SNAPSHOT, "purpose_version_id": PURPOSE_BASIS}
    del value[field]
    with pytest.raises(c.ContractError) as rejected:
        c.validate("query_document", value)
    assert rejected.value.field == "/" + field


def test_query_document_metadata_does_not_open_unknown_members(query_document):
    with pytest.raises(c.ContractError) as rejected:
        c.validate("query_document", {**query_document, "unexpected_metadata": True})
    assert rejected.value.field == "/unexpected_metadata"
    assert c.SCHEMA["$defs"]["query_document"]["additionalProperties"] is False


def test_query_document_embedded_definition_matches_machine_authority():
    import json
    from pathlib import Path

    embedded = json.loads((Path(__file__).parents[2] / "internal/application/configuration/schema.json").read_text())
    assert embedded["$defs"]["query_document"] == c.SCHEMA["$defs"]["query_document"]
