"""Offline black-box E2E test for Haeryong-owned Dolgorae daemon lifecycle (TASK-012-05).

Verifies real daemon child-process lifecycle using a local Python fake-dolgorae
executable (zero real provider calls, zero network egress):
- ai.enabled: false -> no Dolgorae child process or socket exists.
- ai.enabled: true + ai.dolgorae.binary_path -> starts exactly 1 child process
  with dedicated home and UDS socket inside the profile, scrubs API-key and
  tool-server credential environment variables, reconciles open sessions on
  start, and reports codex/claude/agy under transport_id: "dolgorae".
- stopping the daemon cleanly terminates the child process.
"""
from __future__ import annotations

import json
import os
import signal
import sys
import time
from pathlib import Path

import pytest

from .harness import Product, operation

pytestmark = [pytest.mark.e2e, pytest.mark.e2e_system]

FAKE_DOLGORAE_SCRIPT = r"""#!/usr/bin/env python3
import http.server
import json
import os
import signal
import socket
import socketserver
import sys
from pathlib import Path

args = sys.argv[1:]
if "--version" in args:
    print("dolgorae v0.2.0")
    raise SystemExit(0)

def flag(name):
    idx = args.index(name)
    return args[idx + 1]

home_dir = Path(flag("--home"))
sock_path = Path(flag("--socket"))
log_path = Path(os.environ["FAKE_DOLGORAE_LOG"])
home_dir.mkdir(parents=True, exist_ok=True)
sock_path.parent.mkdir(parents=True, exist_ok=True)
if sock_path.exists():
    sock_path.unlink()

record = {
    "event": "start",
    "pid": os.getpid(),
    "home": str(home_dir),
    "socket": str(sock_path),
    "env_keys": sorted(os.environ.keys()),
    "requests": [],
}
state_file = log_path
state_file.write_text(json.dumps(record), encoding="utf-8")

def log_req(method, path):
    data = json.loads(state_file.read_text(encoding="utf-8"))
    data["requests"].append(f"{method} {path}")
    state_file.write_text(json.dumps(data), encoding="utf-8")

class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, fmt, *a):
        return

    def _send(self, code, payload):
        body = json.dumps(payload).encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        log_req("GET", self.path)
        if self.path == "/v2/health":
            self._send(200, {"status": "ok", "version": "0.2.0", "api_version": "v2", "pid": os.getpid()})
        elif self.path == "/v2/capabilities":
            self._send(200, {
                "api_version": "v2",
                "drivers": [
                    {"driver_id": "codex-app", "cli_version": "0.179.0", "minimum_version": "0.179.0", "available": True, "models": [], "features": {}},
                    {"driver_id": "claude-wire", "cli_version": "2.1.356", "minimum_version": "2.1.356", "available": True, "models": [], "features": {}},
                    {"driver_id": "agy-acp", "cli_version": "1.6.2", "minimum_version": "1.6.2", "available": True, "models": [], "features": {}},
                ],
            })
        elif self.path.startswith("/v2/sessions"):
            self._send(200, {"sessions": [{"session_id": "sess-recovered", "driver": "codex-app", "workspace": "/workspace", "status": "active"}]})
        else:
            self._send(404, {"error": {"code": "NOT_FOUND", "message": self.path}})

class UnixHTTPServer(socketserver.ThreadingMixIn, socketserver.UnixStreamServer):
    daemon_threads = True

srv = UnixHTTPServer(str(sock_path), Handler)

def _stop(signum, frame):
    data = json.loads(state_file.read_text(encoding="utf-8"))
    data["stopped_by"] = signum
    state_file.write_text(json.dumps(data), encoding="utf-8")
    raise SystemExit(0)

signal.signal(signal.SIGTERM, _stop)
try:
    srv.serve_forever(poll_interval=0.05)
finally:
    srv.server_close()
    if sock_path.exists():
        sock_path.unlink()
"""


def _pid_alive(pid: int) -> bool:
    try:
        os.kill(pid, 0)
        return True
    except ProcessLookupError:
        return False
    except PermissionError:
        return True


def test_dolgorae_offline_daemon_lifecycle_and_env_scrub(binaries, tmp_path, monkeypatch):
    log_file = tmp_path / "fake-dolgorae.json"
    fake_bin = tmp_path / "fake-dolgorae"
    fake_bin.write_text(FAKE_DOLGORAE_SCRIPT, encoding="utf-8")
    fake_bin.chmod(0o755)

    # Inject sensitive provider/tool credentials into parent env to prove scrubbing.
    for key, val in {
        "FAKE_DOLGORAE_LOG": str(log_file),
        "OPENAI_API_KEY": "sk-openai-forbidden",
        "ANTHROPIC_API_KEY": "sk-ant-forbidden",
        "GEMINI_API_KEY": "gem-forbidden",
        "GOOGLE_API_KEY": "goog-forbidden",
        "GOOGLE_GENAI_USE_VERTEXAI": "true",
        "CODEX_API_KEY": "codex-forbidden",
        "CLAUDE_API_KEY": "claude-forbidden",
        "DOLGORAE_ACTOR_TOKEN": "actor-forbidden",
        "HAERYONG_TOOL_TOKEN": "tool-forbidden",
    }.items():
        monkeypatch.setenv(key, val)

    app = Product(binaries / "haeryong", tmp_path)
    child_pid = None
    try:
        app.initialize()
        app.start()

        # Under default ai.enabled: false, zero Dolgorae process or socket exists.
        assert not log_file.exists(), "Dolgorae must not start while ai.enabled is false"
        assert not (app.data_dir / "dolgorae" / "run" / "dolgorae.sock").exists()

        owner = app.owner()
        cfg = app.data("GET", "/api/v1/configuration", client=owner)
        plan = app.data(
            "POST",
            "/api/v1/configuration/plans",
            client=owner,
            body={
                "scope": {"kind": "library"},
                "expected_config_revision": cfg["config_revision"],
                "changes": {
                    "ai": {
                        "enabled": True,
                        "dolgorae": {"binary_path": str(fake_bin)},
                    }
                },
            },
            headers={"Idempotency-Key": operation()},
        )
        assert plan["impact"]["controlled_restart_required"] is True
        assert plan["impact"]["dolgorae"]["binary_path_changed"] is True
        app.data(
            "POST",
            f"/api/v1/configuration/plans/{plan['plan_id']}/commit",
            client=owner,
            body={"expected_config_revision": cfg["config_revision"], "confirmed": True},
            headers={"Idempotency-Key": plan["plan_id"]},
        )

        # Wait for controlled restart to launch fake Dolgorae and reconcile /v2/sessions.
        deadline = time.monotonic() + 15.0
        while time.monotonic() < deadline:
            if log_file.exists():
                rec = json.loads(log_file.read_text(encoding="utf-8"))
                if "GET /v2/sessions" in rec.get("requests", []):
                    break
            time.sleep(0.1)

        assert log_file.exists(), "Dolgorae did not start after enabling AI with binary_path"
        rec = json.loads(log_file.read_text(encoding="utf-8"))
        child_pid = rec["pid"]
        assert "GET /v2/health" in rec["requests"]
        assert "GET /v2/sessions" in rec["requests"]

        # Verify dedicated home & socket inside selected profile.
        assert rec["home"].startswith(str(app.data_dir))
        assert rec["socket"].startswith(str(app.data_dir))

        # Verify sensitive env vars were stripped from child environment.
        env_keys = set(rec["env_keys"])
        for forbidden in (
            "OPENAI_API_KEY",
            "ANTHROPIC_API_KEY",
            "GEMINI_API_KEY",
            "GOOGLE_API_KEY",
            "GOOGLE_GENAI_USE_VERTEXAI",
            "CODEX_API_KEY",
            "CLAUDE_API_KEY",
            "DOLGORAE_ACTOR_TOKEN",
            "HAERYONG_TOOL_TOKEN",
        ):
            assert forbidden not in env_keys, f"{forbidden} leaked to Dolgorae child env"

        # Wait for Haeryong HTTP listener to come back after restart and verify 3 ready providers.
        providers = None
        while time.monotonic() < deadline:
            try:
                providers = app.data("GET", "/api/v1/providers", client=owner)
                break
            except Exception:
                time.sleep(0.1)
        assert providers is not None
        items = {item["provider_id"]: item for item in providers["items"]}
        assert set(items.keys()) == {"codex", "claude", "agy"}
        for pid, item in items.items():
            assert item["transport_id"] == "dolgorae", pid
            assert item["state"] == "ready", item
    finally:
        if app.process is not None and app.process.poll() is None:
            app.process.terminate()
            app.process.wait(timeout=10)
        app.close()

    if child_pid is not None:
        deadline = time.monotonic() + 5.0
        while time.monotonic() < deadline and _pid_alive(child_pid):
            time.sleep(0.05)
        try:
            assert not _pid_alive(child_pid), f"Dolgorae child pid {child_pid} survived daemon shutdown"
        finally:
            if _pid_alive(child_pid):
                os.kill(child_pid, signal.SIGKILL)
