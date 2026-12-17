"""Additive local candidate provenance; no runtime or provider qualification."""
import json
from pathlib import Path

import pytest
import contract as c

pytestmark = pytest.mark.integration


def test_local_candidate_origin_is_optional_and_closed_without_generation_request_authority():
    from test_provider_contracts import maintenance_fixture
    draft = maintenance_fixture()["draft"]
    c.validate("draft_view", draft)
    for origin in ("local_authoring", "owner_replacement"):
        c.validate("draft_view", {**draft, "candidate_origin": origin})
    c.validate("draft_view", {**draft, "title": "My Plan", "default_page": "index.html"})
    c.validate("draft_view", {**draft, "default_page": None})
    for bad in ({"title": ""}, {"title": None}, {"title": 1}, {"default_page": ""}, {"default_page": 1}):
        with pytest.raises(c.ContractError):
            c.validate("draft_view", {**draft, **bad})
    for origin in ("provider_executed", "", None, 1):
        with pytest.raises(c.ContractError):
            c.validate("draft_view", {**draft, "candidate_origin": origin})
    embedded = json.loads((Path(__file__).parents[2] / "internal/application/configuration/schema.json").read_text())
    assert "local_authoring" in c.SCHEMA["shared_enums"]["job.kind"]
    assert embedded["shared_enums"]["job.kind"] == c.SCHEMA["shared_enums"]["job.kind"]
    request = {"project_id": draft["project_id"], "document_id": None, "intent": "draft",
               "prompt": "Complete controlled document", "source_selection": {"selections": []}}
    with pytest.raises(c.ContractError):
        c.validate("generation_request", {**request, "workspace_update": {"work_id": draft["draft_id"]}})
