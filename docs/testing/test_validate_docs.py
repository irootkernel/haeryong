"""Exercise documentation-validator admission against minimal synthetic fixtures."""
from pathlib import Path
import hashlib
import itertools
import json
import re
import shutil
import subprocess

import pytest

pytestmark = pytest.mark.unit

REPO_ROOT = Path(__file__).resolve().parents[2]
VALIDATOR = REPO_ROOT / "docs/testing/validate_docs.py"
SOURCE_DOC = REPO_ROOT / "docs/sources/haeryong-concept-proposal-v4.md"


def _sha256(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def _write(path: Path, text: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text, encoding="utf-8")


def _build_synthetic_repo(root: Path) -> None:
    """Create the smallest valid Haeryong docs tree accepted by validate_docs.py."""
    source_text = SOURCE_DOC.read_text(encoding="utf-8")
    source_dest = root / "docs/sources/haeryong-concept-proposal-v4.md"
    source_dest.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(SOURCE_DOC, source_dest)

    # Extract the 29 C/M acceptance rows required to match SOURCE_HASH exactly.
    cm_rows = []
    for line in source_text.splitlines():
        if not line.startswith("|"):
            continue
        parts = [p.strip().replace("\\|", "|") for p in re.split(r"(?<!\\)\|", line.strip())[1:-1]]
        if len(parts) == 2 and re.match(r"^[CM]\d\d\.", parts[0]):
            cm_rows.append((parts[0][:3], parts[1]))

    all_r = [f"R{i:02d}" for i in range(1, 41)]
    all_a = [cid for cid, _ in cm_rows]

    catalog_lines = ["# Acceptance catalog\n"]
    for cid, text in cm_rows:
        catalog_lines.append(f"## {cid}. Fixture\n\n**Original acceptance requirement:** {text}\n")
    _write(root / "docs/testing/acceptance-catalog.md", "\n".join(catalog_lines))

    trace_lines = ["# Traceability\n", "| ID | Kind | Primary | Secondary | Notes |", "| --- | --- | --- | --- | --- |"]
    for rid in all_r:
        trace_lines.append(f"| {rid} | req | TASK-007-01 | - | fixture |")
    for cid in all_a:
        trace_lines.append(f"| {cid} | acc | TASK-007-01 | - | fixture |")
    _write(root / "docs/testing/traceability.md", "\n".join(trace_lines) + "\n")
    _write(root / "docs/testing/contract-cases.md", "# Contract cases\n")

    _write(root / "docs/README.md", "# Synthetic docs\n\n**Bundle version:** 1.0.0\n\n**Prepared:** 2026-01-01\n")
    _write(root / "docs/REVIEW-GUIDE.md", "# Review guide\n\n**1.0.0 personal directory-reader execution specification**\n")

    # Roadmap places EPIC-011 before EPIC-009 to test dependency-driven non-numeric ordering.
    _write(
        root / "docs/roadmap.md",
        "# Roadmap\n\n"
        "| Order | Epic |\n| --- | --- |\n"
        "| 1 | [EPIC-007: Foundation](epics/EPIC-007.md) |\n"
        "| 2 | [EPIC-011: Middle](epics/EPIC-011.md) |\n"
        "| 3 | [EPIC-009: Followup](epics/EPIC-009.md) |\n",
    )
    _write(
        root / "docs/tasks/README.md",
        "# Tasks\n\n"
        "| Order | Task |\n| --- | --- |\n"
        "| 1 | [TASK-007-01](EPIC-007/TASK-007-01.md) |\n"
        "| 2 | [TASK-011-01](EPIC-011/TASK-011-01.md) |\n"
        "| 3 | [TASK-011-02](EPIC-011/TASK-011-02.md) |\n"
        "| 4 | [TASK-009-01](EPIC-009/TASK-009-01.md) |\n",
    )

    _write(
        root / "docs/epics/EPIC-007.md",
        '---\nid: "EPIC-007"\ntype: "epic"\nstatus: "planned"\ndepends_on: []\ncompletion_requires: ["TASK-007-01"]\n---\n# EPIC-007\n',
    )
    _write(
        root / "docs/epics/EPIC-011.md",
        '---\nid: "EPIC-011"\ntype: "epic"\nstatus: "planned"\ndepends_on: ["EPIC-007"]\ncompletion_requires: ["TASK-011-01", "TASK-011-02"]\n---\n# EPIC-011\n',
    )
    _write(
        root / "docs/epics/EPIC-009.md",
        '---\nid: "EPIC-009"\ntype: "epic"\nstatus: "planned"\ndepends_on: ["EPIC-011"]\ncompletion_requires: ["TASK-009-01"]\n---\n# EPIC-009\n',
    )

    _write(
        root / "docs/tasks/EPIC-007/TASK-007-01.md",
        "---\n"
        'id: "TASK-007-01"\n'
        'type: "task"\n'
        'status: "planned"\n'
        'epic: "EPIC-007"\n'
        "depends_on: []\n"
        f"requirements: {json.dumps(all_r)}\n"
        f"acceptance: {json.dumps(all_a)}\n"
        "---\n# TASK-007-01\n\n"
        "- [ ] T-007-01-01: First synthetic assertion.\n"
        "- [ ] T-007-01-02: Second synthetic assertion.\n"
        "- [ ] T-007-01-03: Third synthetic assertion.\n",
    )
    _write(
        root / "docs/tasks/EPIC-011/TASK-011-01.md",
        '---\nid: "TASK-011-01"\ntype: "task"\nstatus: "planned"\nepic: "EPIC-011"\ndepends_on: ["EPIC-007"]\nrequirements: []\nacceptance: []\n---\n# TASK-011-01\n\n- [ ] T-011-01-01: Assertion.\n',
    )
    _write(
        root / "docs/tasks/EPIC-011/TASK-011-02.md",
        '---\nid: "TASK-011-02"\ntype: "task"\nstatus: "planned"\nepic: "EPIC-011"\ndepends_on: ["TASK-011-01"]\nrequirements: []\nacceptance: []\n---\n# TASK-011-02\n\n- [ ] T-011-02-01: Assertion.\n',
    )
    _write(
        root / "docs/tasks/EPIC-009/TASK-009-01.md",
        '---\nid: "TASK-009-01"\ntype: "task"\nstatus: "planned"\nepic: "EPIC-009"\ndepends_on: ["EPIC-011"]\nrequirements: []\nacceptance: []\n---\n# TASK-009-01\n\n- [ ] T-009-01-01: Assertion.\n',
    )

    # Minimal valid package-example.md with exact digests verified by validate_docs.py.
    page = "<!doctype html><html><body><p>ok</p></body></html>\n"
    page_bytes = page.encode("utf-8")
    inv_row = ["index.html", "file", str(len(page_bytes)), _sha256(page_bytes)]
    inv_jsonl = json.dumps(inv_row, ensure_ascii=False, separators=(",", ":")) + "\n"
    submitted = '{"schema_version":"1.0"}\n'
    generated = '{"schema_version":"1.0","viewer_profile":"html_js_v1"}\n'
    _write(
        root / "docs/examples/package-example.md",
        "# Example\n\n"
        "## Payload file: `index.html`\n\n```html\n" + page + "```\n\n"
        "## Optional submitted metadata\n\n```json\n" + submitted + "```\n\n"
        "## Generated service metadata\n\n```json\n" + generated + "```\n\n"
        "## Inventory\n\n```jsonl\n" + inv_jsonl + "```\n\n"
        f"- payload_sha256: `{_sha256(inv_jsonl.encode('utf-8'))}`\n"
        f"- supplied_metadata_sha256: `{_sha256(submitted.encode('utf-8'))}`\n"
        f"- manifest_sha256: `{_sha256(generated.encode('utf-8'))}`\n",
    )
    subprocess.run(["git", "init", "--quiet", str(root)], check=True)


@pytest.fixture(scope="module")
def synthetic_template(tmp_path_factory):
    root = tmp_path_factory.mktemp("docs-synthetic-template")
    _build_synthetic_repo(root)
    return root


class TestValidatorAdmission:

    @pytest.fixture(autouse=True)
    def _documents(self, synthetic_template, tmp_path):
        self.root = tmp_path / "repo"
        shutil.copytree(synthetic_template, self.root)
        self.task = self.root / "docs/tasks/EPIC-007/TASK-007-01.md"
        self.original = self.task.read_text(encoding="utf-8")

    def run_fixture(self, status, *, missing=False, markers=None, extra_assertion=None):
        text = re.sub("^status:.*$", "" if missing else "status: " + json.dumps(status), self.original, count=1, flags=re.M)
        if markers is not None:
            pattern = r"^- \[[^\]]*\](?= T-007-01-)"
            count = len(re.findall(pattern, text, flags=re.M))
            assert count > 0, "Fixture must contain Task assertions"
            values = itertools.cycle(markers)
            text, rewritten = re.subn(pattern, lambda _: "- [" + next(values) + "]", text, flags=re.M)
            assert rewritten == count
            expected = list(itertools.islice(itertools.cycle(markers), count))
            assert re.findall(r"^- \[([^\]]*)\](?= T-007-01-)", text, re.M) == expected
        if extra_assertion is not None:
            text += "\n" + extra_assertion + "\n"
        self.task.write_text(text, encoding="utf-8")
        assert self.task.read_text(encoding="utf-8") == text
        return self.validate()

    def validate(self):
        process = subprocess.run(
            ["python3", "-B", str(VALIDATOR), "--root", str(self.root), "--skip-manifest"],
            capture_output=True,
            text=True,
        )
        assert process.stdout, process.stderr
        return (process.returncode, json.loads(process.stdout))

    def test_each_protocol_planning_state_is_admitted(self):
        for status in ("planned", "ready", "in_progress", "blocked", "in_review", "done"):
            code, report = self.run_fixture(status)
            assert code == 0, report["issues"]

    def test_foreign_missing_and_nonscalar_statuses_are_reported(self):
        for status in ("complete", "pass", "fail", "not_run", "", None, [], {"bad": "value"}):
            code, report = self.run_fixture(status)
            assert code != 0
            assert "planning_status" in {issue["kind"] for issue in report["issues"]}
        code, report = self.run_fixture(None, missing=True)
        assert code != 0
        assert "planning_status" in {issue["kind"] for issue in report["issues"]}

    def test_mixed_checked_assertions_keep_the_same_inventory(self):
        _, baseline = self.run_fixture("in_review", markers=[" "])
        for markers in (["x", "X", " "], ["X"]):
            code, report = self.run_fixture("in_review", markers=markers)
            assert code == 0, report["issues"]
            assert report["counts"]["task_assertions"] == baseline["counts"]["task_assertions"]

    def test_invalid_markers_do_not_satisfy_assertion_presence(self):
        code, report = self.run_fixture("in_review", markers=["y", "*"])
        assert code != 0
        kinds = {issue["kind"] for issue in report["issues"]}
        assert "missing_assertions" in kinds
        assert "invalid_assertion_marker" in kinds

    def test_invalid_markers_cannot_hide_beside_valid_assertions(self):
        code, baseline = self.run_fixture("in_review", markers=[" "])
        assert code == 0, baseline["issues"]
        for markers in (["y", "x", " "], ["X", "*", "x"]):
            code, report = self.run_fixture("in_review", markers=markers)
            assert code != 0
            kinds = {issue["kind"] for issue in report["issues"]}
            assert "invalid_assertion_marker" in kinds
            assert "missing_assertions" not in kinds
            assert report["counts"]["task_assertions"] == baseline["counts"]["task_assertions"]
        for ident, issue in (("T-007-02-01", "assertion_owner"), ("T-007-01-01", "duplicate_assertions")):
            code, report = self.run_fixture("in_review", extra_assertion=f"- [y] {ident}: Fixture.")
            assert code != 0
            kinds = {item["kind"] for item in report["issues"]}
            assert "invalid_assertion_marker" in kinds
            assert issue in kinds

    def test_checked_foreign_and_duplicate_ids_are_rejected(self):
        cases = [("T-007-02-01", "assertion_owner"), ("T-007-01-01", "duplicate_assertions")]
        for ident, issue in cases:
            code, report = self.run_fixture("in_review", extra_assertion=f"- [x] {ident}: Fixture.")
            assert code != 0
            assert issue in {item["kind"] for item in report["issues"]}

    def test_higher_numbered_epic_can_precede_lower_numbered_successor(self):
        code, report = self.validate()
        assert code == 0, report["issues"]
        order = report["counts"]["execution_order"]
        assert order.index("EPIC-007") < order.index("EPIC-011") < order.index("EPIC-009")

    def test_roadmap_order_conflicting_with_dependencies_is_rejected(self):
        path = self.root / "docs/roadmap.md"
        text = path.read_text(encoding="utf-8")
        rows = text.splitlines()
        first = next(row for row in rows if re.match(r"^\| \d+ \| \[EPIC-011:", row))
        second = next(row for row in rows if re.match(r"^\| \d+ \| \[EPIC-009:", row))
        path.write_text(text.replace(first, "__ORDER_SWAP__").replace(second, first).replace("__ORDER_SWAP__", second), encoding="utf-8")
        code, report = self.validate()
        assert code != 0
        assert "future_epic" in {item["kind"] for item in report["issues"]}

    def test_missing_dependency_is_reported_without_numeric_id_parsing(self):
        path = self.root / "docs/tasks/EPIC-011/TASK-011-01.md"
        text = path.read_text(encoding="utf-8")
        assert 'depends_on: ["EPIC-007"]' in text
        path.write_text(text.replace('depends_on: ["EPIC-007"]', 'depends_on: ["EPIC-999"]'), encoding="utf-8")
        code, report = self.validate()
        assert code != 0
        assert "missing_dependency" in {item["kind"] for item in report["issues"]}

    def test_same_epic_dependency_cycle_is_rejected(self):
        path = self.root / "docs/tasks/EPIC-011/TASK-011-01.md"
        text = path.read_text(encoding="utf-8")
        path.write_text(text.replace('depends_on: ["EPIC-007"]', 'depends_on: ["TASK-011-02"]'), encoding="utf-8")
        code, report = self.validate()
        assert code != 0
        assert "dependency_cycle" in {item["kind"] for item in report["issues"]}

    def test_missing_task_index_entry_is_rejected(self):
        path = self.root / "docs/tasks/README.md"
        text = path.read_text(encoding="utf-8")
        row = next(row for row in text.splitlines() if re.match(r"^\| \d+ \| \[TASK-011-02\]", row))
        path.write_text(text.replace(row + "\n", ""), encoding="utf-8")
        code, report = self.validate()
        assert code != 0
        assert "execution_inventory" in {item["kind"] for item in report["issues"]}

    def test_task_index_order_conflicting_with_dependencies_is_rejected(self):
        path = self.root / "docs/tasks/README.md"
        text = path.read_text(encoding="utf-8")
        rows = text.splitlines()
        first = next(row for row in rows if re.match(r"^\| \d+ \| \[TASK-011-01\]", row))
        second = next(row for row in rows if re.match(r"^\| \d+ \| \[TASK-011-02\]", row))
        path.write_text(text.replace(first, "__ORDER_SWAP__").replace(second, first).replace("__ORDER_SWAP__", second), encoding="utf-8")
        code, report = self.validate()
        assert code != 0
        assert "task_order" in {item["kind"] for item in report["issues"]}

    def test_task_cannot_precede_a_required_epics_last_member(self):
        path = self.root / "docs/tasks/README.md"
        text = path.read_text(encoding="utf-8")
        rows = text.splitlines()
        prerequisite = next(row for row in rows if re.match(r"^\| \d+ \| \[TASK-011-02\]", row))
        dependent = next(row for row in rows if re.match(r"^\| \d+ \| \[TASK-009-01\]", row))
        rows.remove(dependent)
        rows.insert(rows.index(prerequisite), dependent)
        path.write_text("\n".join(rows) + "\n", encoding="utf-8")
        code, report = self.validate()
        assert code != 0
        assert "task_order" in {item["kind"] for item in report["issues"]}

    def test_git_diff_check_reports_trailing_whitespace(self):
        readme = self.root / "docs/README.md"
        subprocess.run(["git", "add", "docs/README.md"], cwd=self.root, check=True)
        readme.write_text(readme.read_text(encoding="utf-8") + "trailing   \n", encoding="utf-8")
        code, report = self.validate()
        assert code != 0
        assert "git_diff_check" in {item["kind"] for item in report["issues"]}


if __name__ == "__main__":
    raise SystemExit(pytest.main([__file__]))
