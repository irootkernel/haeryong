"""Required tests cannot become a passing gate through skips or collection-only runs."""
import os
from pathlib import Path
import time

import pytest


def pytest_addoption(parser):
    parser.addoption("--haeryong-progress", type=Path,
                     help="Write test milestones for the canonical Make console")


class _HaeryongTracker:
    """Controller-side (and single-process) progress and required-stage enforcement."""

    def __init__(self, config):
        self.config = config
        self.collected_ids = []
        self.collection_logged = False
        self.executed = set()
        self.bad_outcomes = set()
        self.active = {}
        self.started_count = 0
        self.stream = None
        path = config.getoption("haeryong_progress")
        if path is not None:
            self.stream = path.open("x", encoding="utf-8")
            config.add_cleanup(self.stream.close)

    def _is_xdist_controller(self):
        return self.config.pluginmanager.hasplugin("dsession")

    def progress(self, message):
        if self.stream is not None:
            self.stream.write(message + "\n")
            self.stream.flush()

    def pytest_collection_finish(self, session):
        if not self._is_xdist_controller():
            self.collected_ids = [item.nodeid for item in session.items]
            self.collection_logged = True
            self.progress(f"PYTEST collected {len(self.collected_ids)} tests")

    @pytest.hookimpl(optionalhook=True)
    def pytest_xdist_node_collection_finished(self, node, ids):
        if not self.collection_logged:
            self.collected_ids = list(ids)
            self.collection_logged = True
            self.progress(f"PYTEST collected {len(self.collected_ids)} tests")

    def pytest_runtest_logstart(self, nodeid, location):
        self.started_count += 1
        total = len(self.collected_ids)
        position = f"{self.started_count}/{total}"
        # Omit parameter values and all captured product output from console metadata.
        name = f"{location[0]}::{location[2].split('[', 1)[0]}"
        self.active[nodeid] = {
            "position": position,
            "name": name,
            "started": time.monotonic(),
            "result": "not-run",
        }
        self.progress(f"PYTEST [{position}] START {name}")

    def pytest_runtest_logreport(self, report):
        if report.when == "call" and report.passed and not hasattr(report, "wasxfail"):
            self.executed.add(report.nodeid)
        if report.failed or report.skipped or hasattr(report, "wasxfail"):
            self.bad_outcomes.add(report.nodeid)
        entry = self.active.get(report.nodeid)
        if entry is not None:
            if report.failed:
                entry["result"] = "failed"
            elif entry["result"] != "failed":
                if hasattr(report, "wasxfail"):
                    entry["result"] = "xpassed" if report.passed else "xfailed"
                elif report.skipped:
                    entry["result"] = "skipped"
                elif report.when == "call":
                    entry["result"] = "passed"

    def pytest_runtest_logfinish(self, nodeid, location):
        entry = self.active.pop(nodeid, None)
        if entry is not None:
            # Log after teardown so a passed call with failed teardown is never reported PASSED.
            self.progress(
                f"PYTEST [{entry['position']}] {entry['result'].upper()} "
                f"{entry['name']}; elapsed={time.monotonic() - entry['started']:.1f}s"
            )

    def pytest_sessionfinish(self, session, exitstatus):
        reporter = self.config.pluginmanager.get_plugin("terminalreporter")
        if self.bad_outcomes or (
            reporter and (reporter.stats.get("skipped") or reporter.stats.get("xfailed") or reporter.stats.get("xpassed"))
        ):
            session.exitstatus = pytest.ExitCode.TESTS_FAILED
        if os.environ.get("HAERYONG_REQUIRED_TEST_STAGE"):
            expected = set(self.collected_ids)
            if self.config.option.collectonly or not expected or self.executed != expected or self.bad_outcomes:
                session.exitstatus = pytest.ExitCode.TESTS_FAILED


def pytest_configure(config):
    # Under pytest-xdist, workers never open --haeryong-progress or enforce
    # session-wide completion; the controller aggregates all worker reports.
    if hasattr(config, "workerinput"):
        return
    tracker = _HaeryongTracker(config)
    config._haeryong_tracker = tracker
    config.pluginmanager.register(tracker, name="haeryong-tracker")


def pytest_collection_modifyitems(items):
    for item in items:
        marks = [name for name in ("unit", "integration", "e2e") if item.get_closest_marker(name)]
        if len(marks) != 1:
            raise pytest.UsageError(f"Exactly one test layer is required: {item.nodeid}")
        submarks = [name for name in ("e2e_system", "e2e_ui") if item.get_closest_marker(name)]
        if len(submarks) > 1:
            raise pytest.UsageError(f"Conflicting E2E sub-stage markers on {item.nodeid}: {submarks}")
        if submarks and marks[0] != "e2e":
            raise pytest.UsageError(f"E2E sub-stage marker requires pytest.mark.e2e: {item.nodeid}")
