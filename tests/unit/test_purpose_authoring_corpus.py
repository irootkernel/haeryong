"""Finite saved-corpus input and authority boundaries; no browser/service startup."""
import copy
import io
import json

import pytest

from tests.manual.purpose_support import load_authoring_corpus, observe_authoring_corpus

pytestmark = pytest.mark.unit


def corpus_input():
    purposes = ["plan", "result_report", "decision_request", "investigation", "explanation", "unclassified"]
    branch = dict(case_id="explanation", page_path="guards.html", select_selector="#scenario",
                  value="lease", result_selector="#output", expected_text="Stale writer")
    return dict(schema="haeryong.purpose-authoring-reader/v1", endpoint="http://127.0.0.1:26723",
                library_id="fixture-library", runtime_generation="fixture-runtime",
                principal_id="fixture-owner", project_id="fixture-project",
                cases=[dict(id=purpose, purpose=purpose, document_id="doc-" + purpose,
                            version_id="version-" + purpose, page_path="page.html",
                            current=True, required_texts=["Controlled fixture"]) for purpose in purposes],
                personal_records=[dict(note_body="Existing before successor")],
                references=[dict(reference_id="exact-prior")],
                unavailable=[dict(reference_id="controlled-missing")],
                branch=branch, plan_branch=dict(branch, case_id="plan"),
                page_links=[dict(case_id="explanation", page_path="page.html",
                                 link_selector="a", target_page_path="guards.html", expected_text="Guard")])


def write_inputs(tmp_path, corpus=None, owner=None):
    corpus = corpus or corpus_input()
    owner = owner or dict(endpoint=corpus["endpoint"], library_id=corpus["library_id"],
                          profile="synthetic-only", token="ab" * 32)
    manifest, credential = tmp_path / "manifest.json", tmp_path / "synthetic-owner.json"
    manifest.write_text(json.dumps(corpus))
    credential.write_text(json.dumps(owner))
    credential.chmod(0o600)
    return manifest, credential


def test_saved_corpus_loads_only_explicit_matching_protected_owner_input(tmp_path):
    manifest, credential = write_inputs(tmp_path)
    before = credential.read_bytes()
    corpus, token = load_authoring_corpus(manifest, credential)
    assert corpus["library_id"] == "fixture-library" and token == "ab" * 32
    assert credential.read_bytes() == before
    assert {p.name for p in tmp_path.iterdir()} == {"manifest.json", "synthetic-owner.json"}


@pytest.mark.parametrize("mismatch", ["endpoint", "library", "permission", "symlink", "embedded_token"])
def test_saved_corpus_refuses_wrong_credential_or_secret_manifest_before_service_read(tmp_path, monkeypatch, mismatch):
    import urllib.request
    reads = []
    monkeypatch.setattr(urllib.request, "urlopen", lambda *args, **kwargs: reads.append(args))
    corpus = corpus_input()
    owner = dict(endpoint=corpus["endpoint"], library_id=corpus["library_id"],
                 profile="synthetic-only", token="ab" * 32)
    if mismatch == "endpoint":
        owner["endpoint"] = "http://127.0.0.1:26724"
    elif mismatch == "library":
        owner["library_id"] = "another-library"
    elif mismatch == "embedded_token":
        corpus["cases"][0]["token"] = "ab" * 32
    manifest, credential = write_inputs(tmp_path, corpus, owner)
    if mismatch == "permission":
        credential.chmod(0o644)
    elif mismatch == "symlink":
        link = tmp_path / "link.json"
        link.symlink_to(credential)
        credential = link
    with pytest.raises((AssertionError, OSError)):
        load_authoring_corpus(manifest, credential)
    assert reads == []


def test_saved_corpus_stops_at_current_library_mismatch_using_only_passive_get(monkeypatch):
    import urllib.request
    requests = []
    class Response(io.BytesIO):
        status = 200
    def read(request, timeout):
        requests.append((request.get_method(), request.full_url, request.get_header("Haeryong-passive-read")))
        return Response(json.dumps({"data": {"library_id": "different-current-library"}}).encode())
    monkeypatch.setattr(urllib.request, "urlopen", read)
    with pytest.raises(AssertionError, match="serving library changed"):
        observe_authoring_corpus(copy.deepcopy(corpus_input()), "ab" * 32)
    assert requests == [("GET", "http://127.0.0.1:26723/api/v1/capabilities", "1")]


@pytest.mark.parametrize("outcome", ["success", "file-select", "close-failure"])
def test_saved_browser_uses_exact_credential_workspace_and_owned_outputs(tmp_path, outcome):
    import ast
    import hashlib
    from pathlib import Path
    import re
    import shutil
    import sys
    from types import SimpleNamespace

    credential_dir = tmp_path / "existing-owner"
    credential_dir.mkdir()
    manifest, credential = write_inputs(credential_dir)
    original = {p.name: p.read_bytes() for p in credential_dir.iterdir()}
    work = tmp_path / "observer"
    work.mkdir()
    sockets = tmp_path / "sockets"
    sockets.mkdir()
    receipt = tmp_path / "receipt.json"
    driver = Path(__file__).resolve().parents[2] / "internal/adapters/http/auth/browser/check_purpose.py"
    module = ast.parse(driver.read_text(), filename=str(driver))
    selected = []
    for node in module.body:
        if isinstance(node, ast.Assign) and any(
                isinstance(target, ast.Name) and target.id == "browser_cwd" for target in node.targets):
            selected.append(node)
        elif isinstance(node, ast.FunctionDef) and node.name in {"browser", "js"}:
            selected.append(node)
        elif isinstance(node, ast.If) and isinstance(node.test, ast.Attribute) and node.test.attr == "corpus_manifest":
            selected.append(node)
    assert len(selected) == 4
    calls = []

    def run(argv, **options):
        assert options["cwd"] == credential_dir.resolve()
        assert credential.read_bytes() == original[credential.name]
        assert "ab" * 32 not in json.dumps(argv)
        calls.append((argv, options))
        command = argv[2]
        if command == "open":
            config = Path(argv[argv.index("--config") + 1])
            output = work / "browser-output"
            assert config.parent == work
            assert json.loads(config.read_text()) == {"outputDir": str(output)}
            assert options["env"]["PLAYWRIGHT_MCP_CONFIG"] == str(config)
            assert options["env"]["PLAYWRIGHT_MCP_OUTPUT_DIR"] == str(output)
            assert options["env"]["PLAYWRIGHT_DAEMON_SESSION_DIR"] == str(work / "registry")
            assert options["env"]["PLAYWRIGHT_DAEMON_SOCKETS_DIR"] == str(sockets)
            assert options["env"]["TMPDIR"] == str(work)
            assert argv[argv.index("--profile") + 1] == str(work / "profile")
            (work / "profile").mkdir()
        if command == "close" and outcome == "close-failure":
            return SimpleNamespace(returncode=1, stdout="### Error\ncontrolled close failure", stderr="")
        if command == "run-code" and "setInputFiles" in argv[3]:
            assert str(credential.resolve()) in argv[3]
            if outcome == "file-select":
                return SimpleNamespace(returncode=0, stdout="### Error\nremembered owner activation failed:file-select", stderr="")
        return SimpleNamespace(returncode=0, stdout="### Result\ntrue", stderr="")

    env = {"TMPDIR": str(work), "PLAYWRIGHT_DAEMON_SESSION_DIR": str(work / "registry"),
           "PLAYWRIGHT_DAEMON_SOCKETS_DIR": str(sockets)}
    namespace = dict(__file__=str(driver), args=SimpleNamespace(
        corpus_manifest=manifest, owner_credential_file=credential, browser_cli=tmp_path / "unused-cli"),
        work=work, sockets=sockets, receipt=receipt, env=env, session="controlled",
        support=SimpleNamespace(load_authoring_corpus=load_authoring_corpus,
                                observe_authoring_corpus=lambda *args: {"controlled": True}),
        proof={"complete": False, "cases": []}, opened=False, before={}, fingerprint=lambda: {},
        subprocess=SimpleNamespace(run=run), Path=Path, hashlib=hashlib, json=json,
        re=re, shutil=shutil, sys=sys)
    code = compile(ast.Module(body=selected, type_ignores=[]), str(driver), "exec")
    if outcome == "success":
        with pytest.raises(SystemExit) as stopped:
            exec(code, namespace)
        assert stopped.value.code == 0
    else:
        with pytest.raises(AssertionError, match=(
                "browser operation failed" if outcome == "file-select" else "owned cleanup incomplete")):
            exec(code, namespace)
    proof = json.loads(receipt.read_text())
    assert proof["browser_workspace"]["cwd"] == str(credential_dir.resolve())
    assert proof["complete"] is (outcome == "success")
    assert proof.get("observations_complete", False) is (outcome != "file-select")
    assert proof["cleanup"]["token_removed"] is True
    assert proof["cleanup"]["browser_close_returned"] is (outcome != "close-failure")
    assert proof["cleanup"]["owned_profile_removed"] is (outcome != "close-failure")
    assert proof["cleanup"]["owned_sockets_removed"] is True
    assert len(calls) == (4 if outcome == "file-select" else 5)
    assert {p.name: p.read_bytes() for p in credential_dir.iterdir()} == original
    assert "ab" * 32 not in receipt.read_text()
