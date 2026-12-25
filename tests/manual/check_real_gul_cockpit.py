#!/usr/bin/env python3
"""Opt-in real-Gul + real-Chrome verification driver for TASK-015-05.

Exercises Haeryong's assembled cockpit profile (built with -tags haeryong_test_state
and isolated HAERYONG_TEST_STATE_DIR) against the unmodified pinned E32-T3
Gul.app/Contents/MacOS/gul release binary and real headless Google Chrome via
playwright-cli.

Covers:
  - Step 2: Registering Gul's local + remote shell origins through Haeryong's
    own local CLI (`config plan` / `config apply`), never through Gul, plus
    negative proof that socket-side `shell_origins` mutation is refused (403).
  - T-015-05-01: Local Gul shell Library list, search, isolated multi-page
    renderer (ES module + Blob Worker + nested relative iframe + second page),
    Review + Note save through Gul UI, and persistence after page reload.
  - T-015-05-02: Public CLI backup + restore forced `stream_epoch` rotation ->
    `resync.required` reaching Gul and displayed state matching a fresh read
    (with post-restore CLI owner re-auth), plus stale `If-Match` 412 refusal
    leaving stored Review unchanged.
  - T-015-05-03: Simulated remote Gul shell origin (child-only PATH read-only
    mock `tailscale` shim + Chrome `--host-resolver-rules`) with Haeryong
    local-only (`network.remote_enabled: false`, zero `renderer_mappings`):
    `/r/` published render, `/rd/` draft preview, remote `POST /drafts/{id}/publish`
    and `POST /drafts/{id}/reject`, and `403 FORBIDDEN` on all four
    `op.Remote == false` classes (`PATCH /drafts/{id}`, `POST /contexts`,
    `POST /uploads`, `POST /configuration/plans`) at both Gul (0 upstream UDS
    calls) and direct Haeryong UDS (`Aquarium-Origin: remote`).
  - T-015-05-04: Security boundary checks under Gul's shell (no credentials in
    frame checked strictly outside the frame in Python, real in-frame
    management API fetch probe + direct server-side Origin: null 403 proof,
    I6 v2 foreign-origin handoff substitutes, and principal-ended close via
    RevokeDeviceSession stopping `/r/` delivery).
  - T-015-05-05: `cockpit_request_audit` verification for Gul local/remote
    client context and above-ceiling UDS route refusal (403 FORBIDDEN).

Zero host-profile mutation, zero real Tailscale mutation, zero Gul repo edits,
and measured 0/0/0 scratch cleanup residue.
"""
from __future__ import annotations

import argparse
import base64
import hashlib
import http.client
import json
import os
from pathlib import Path
import platform
import re
import secrets
import shutil
import signal
import socket
import sqlite3
import ssl
import stat
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid

sys.dont_write_bytecode = True

REPO = Path(__file__).resolve().parents[2]
RESERVED_PORTS = frozenset({17423, 17425, 9270, 9271})
MINIMAL_PATH = "/usr/bin:/bin:/usr/sbin:/sbin"
TAILNET_HOST = "gul-e15.tail123.ts.net"
READER_ROUTE = "/cockpit/library/route/{document_id}/{version_id}"
SEARCH_TOKEN = "e15-real-gul-token-9b7a"
PINNED_SCHEMA_SHA = "7ed7e3a166e51951c48f0f2fc1baad0cf1d136a6343cb3525cfdf14df13cd573"
PINNED_MANIFEST_SHA = "5d165efd4e0d42688557bfbacdb6a25afd4443282b87c16e44978f2ff91c9c90"
PINNED_SENSITIVITY_SHA = "0925edb704cc6ae680b008ddf93ba22c900173c50bfd1976194215d173abe288"
PINNED_GUL_BINARY_SHA = "c32a0c7a23b9386f3629fb960082cdc106345b2da7aaf02dacaef7a54ba3d610"
DEFAULT_GUL_BINARY = Path(
    "/Volumes/RootKernel/RootKernel/aquarium-tools/.producer-packets/"
    "init08-bins/gul-e32-release/Gul.app/Contents/MacOS/gul"
)
DEFAULT_PLAYWRIGHT_CLI = Path("/Users/draccoon/.nvm/versions/node/v26.7.0/bin/playwright-cli")
PINNED_GO_BIN = Path.home() / "go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.1.darwin-arm64/bin/go"


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def free_port(exclude: set[int]) -> int:
    for _ in range(64):
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
            s.bind(("127.0.0.1", 0))
            port = int(s.getsockname()[1])
        if port not in RESERVED_PORTS and port not in exclude and 1024 < port < 49000:
            exclude.add(port)
            return port
    # Fall back to any ephemeral non-reserved port if macOS assigns >= 49152.
    for _ in range(64):
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
            s.bind(("127.0.0.1", 0))
            port = int(s.getsockname()[1])
        if port not in RESERVED_PORTS and port not in exclude:
            exclude.add(port)
            return port
    raise RuntimeError("unable to allocate free loopback port")


def check_port_closed(port: int) -> bool:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.settimeout(0.5)
        return s.connect_ex(("127.0.0.1", port)) != 0


def certificate_spki_pin(pem_path: Path) -> str:
    cert_bytes = pem_path.read_bytes()
    pub = subprocess.run(
        ["openssl", "x509", "-pubkey", "-noout"],
        input=cert_bytes,
        capture_output=True,
        check=True,
    ).stdout
    der = subprocess.run(
        ["openssl", "pkey", "-pubin", "-outform", "DER"],
        input=pub,
        capture_output=True,
        check=True,
    ).stdout
    return base64.b64encode(hashlib.sha256(der).digest()).decode("ascii")


def redact_text(value: str, secrets_set: set[str]) -> str:
    out = value
    for s in sorted(secrets_set, key=len, reverse=True):
        if s and len(s) >= 8:
            out = out.replace(s, "[redacted]")
    out = re.sub(r"/(r|rd)/[^/\s\"'`]+", r"/\1/[redacted]", out)
    out = re.sub(r"(?i)(Bearer\s+)[A-Za-z0-9._~+/-]{12,}", r"\1[redacted]", out)
    return out


class UnixHTTPConnection(http.client.HTTPConnection):
    def __init__(self, sock_path: Path, timeout: float = 15.0):
        super().__init__("localhost", timeout=timeout)
        self.sock_path = str(sock_path)

    def connect(self) -> None:
        self.sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        self.sock.settimeout(self.timeout)
        self.sock.connect(self.sock_path)


def uds_call(
    sock_path: Path,
    method: str,
    path: str,
    *,
    body: object | None = None,
    headers: dict[str, str] | None = None,
    raw: bool = False,
) -> tuple[int, object, dict[str, str]]:
    conn = UnixHTTPConnection(sock_path)
    hdrs = dict(headers or {})
    payload_bytes: bytes | None = None
    if body is not None:
        if isinstance(body, bytes):
            payload_bytes = body
        else:
            payload_bytes = json.dumps(body).encode("utf-8")
            hdrs.setdefault("Content-Type", "application/json")
    try:
        conn.request(method, path, body=payload_bytes, headers=hdrs)
        resp = conn.getresponse()
        data = resp.read()
        resp_headers = {k.lower(): v for k, v in resp.getheaders()}
        if raw or not data:
            return resp.status, data, resp_headers
        return resp.status, json.loads(data.decode("utf-8")), resp_headers
    finally:
        conn.close()


class CountingUDSProxy:
    """Transparent same-UID Unix domain socket HTTP/SSE forwarder.

    Records method, path, status, and SSE `resync.required` frames observed
    between Gul and Haeryong without altering request/response bytes.
    """

    def __init__(self, proxy_sock: Path, target_sock: Path):
        self.proxy_sock = proxy_sock
        self.target_sock = target_sock
        self.lock = threading.Lock()
        self.calls: list[dict[str, object]] = []
        self.resync_events: list[dict[str, object]] = []
        self._stop = threading.Event()
        self._server: socket.socket | None = None
        self._thread: threading.Thread | None = None
        self._active: list[socket.socket] = []

    def start(self) -> None:
        self.proxy_sock.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        os.chmod(self.proxy_sock.parent, 0o700)
        if self.proxy_sock.exists():
            self.proxy_sock.unlink()
        srv = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        srv.bind(str(self.proxy_sock))
        os.chmod(self.proxy_sock, 0o600)
        srv.listen(64)
        srv.settimeout(0.2)
        self._server = srv
        self._thread = threading.Thread(target=self._accept_loop, daemon=True)
        self._thread.start()

    def count(self) -> int:
        with self.lock:
            return len(self.calls)

    def snapshot(self) -> list[dict[str, object]]:
        with self.lock:
            return list(self.calls)

    def resync_snapshot(self) -> list[dict[str, object]]:
        with self.lock:
            return list(self.resync_events)

    def _accept_loop(self) -> None:
        assert self._server is not None
        while not self._stop.is_set():
            try:
                client, _ = self._server.accept()
            except socket.timeout:
                continue
            except OSError:
                break
            with self.lock:
                self._active.append(client)
            t = threading.Thread(target=self._handle_conn, args=(client,), daemon=True)
            t.start()

    def _handle_conn(self, client: socket.socket) -> None:
        upstream: socket.socket | None = None
        try:
            upstream = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
            upstream.connect(str(self.target_sock))
            with self.lock:
                self._active.append(upstream)
            req_buf = bytearray()
            resp_buf = bytearray()
            state = {"is_events": False}

            def c2u() -> None:
                nonlocal req_buf
                try:
                    while not self._stop.is_set():
                        chunk = client.recv(65536)
                        if not chunk:
                            break
                        upstream.sendall(chunk)
                        req_buf.extend(chunk)
                        while b"\r\n\r\n" in req_buf:
                            idx = req_buf.index(b"\r\n\r\n")
                            head = bytes(req_buf[:idx]).decode("latin-1", errors="replace")
                            del req_buf[: idx + 4]
                            first = head.split("\r\n", 1)[0]
                            parts = first.split(" ")
                            if len(parts) >= 2 and parts[0] in {
                                "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS",
                            }:
                                m, p = parts[0], parts[1]
                                clean_p = p.split("?", 1)[0]
                                if clean_p == "/api/v1/events":
                                    state["is_events"] = True
                                with self.lock:
                                    self.calls.append({"method": m, "path": clean_p, "ts": time.time()})
                except OSError:
                    pass
                finally:
                    try:
                        upstream.shutdown(socket.SHUT_WR)
                    except OSError:
                        pass

            def u2c() -> None:
                nonlocal resp_buf
                try:
                    while not self._stop.is_set():
                        chunk = upstream.recv(65536)
                        if not chunk:
                            break
                        client.sendall(chunk)
                        if state["is_events"]:
                            resp_buf.extend(chunk)
                            if len(resp_buf) > 262144:
                                del resp_buf[: len(resp_buf) - 131072]
                            text = resp_buf.decode("utf-8", errors="ignore")
                            if "resync.required" in text:
                                for raw_json in re.findall(
                                    r"event:\s*resync\.required[^\n]*\n(?:[^\n]*\n){0,2}?data:\s*(\{[^\r\n]+\})",
                                    text,
                                ):
                                    try:
                                        payload = json.loads(raw_json)
                                        with self.lock:
                                            if payload not in self.resync_events:
                                                self.resync_events.append(payload)
                                    except json.JSONDecodeError:
                                        pass
                except OSError:
                    pass
                finally:
                    try:
                        client.shutdown(socket.SHUT_WR)
                    except OSError:
                        pass

            t1 = threading.Thread(target=c2u, daemon=True)
            t2 = threading.Thread(target=u2c, daemon=True)
            t1.start()
            t2.start()
            t1.join()
            t2.join()
        except OSError:
            pass
        finally:
            for s in (client, upstream):
                if s is not None:
                    try:
                        s.close()
                    except OSError:
                        pass

    def stop(self) -> None:
        self._stop.set()
        if self._server is not None:
            try:
                self._server.close()
            except OSError:
                pass
        with self.lock:
            sockets = list(self._active)
            self._active.clear()
        for s in sockets:
            try:
                s.close()
            except OSError:
                pass
        if self._thread is not None:
            self._thread.join(timeout=5)
        if self.proxy_sock.exists():
            self.proxy_sock.unlink()


def write_mock_tailscale(mock_bin: Path, gul_port: int) -> Path:
    mock_bin.mkdir(mode=0o700, parents=True, exist_ok=True)
    script = mock_bin / "tailscale"
    host_port = f"{TAILNET_HOST}:{gul_port}"
    version_json = json.dumps({
        "majorMinorPatch": "1.102.4",
        "gitCommit": "3caf7d9e7dcaba589cfc58beda596929733e4fea",
        "long": "1.102.4-t3caf7d9e7-g084ee3b64",
        "daemonLong": "1.102.4-t3caf7d9e7-g084ee3b64",
    }, separators=(",", ":"))
    status_json = json.dumps({
        "BackendState": "Running",
        "Self": {
            "Online": True,
            "DNSName": f"{TAILNET_HOST}.",
            "TailscaleIPs": ["100.64.0.1", "fd7a:115c:a1e0::1"],
        },
    }, separators=(",", ":"))
    serve_json = json.dumps({
        "TCP": {str(gul_port): {"HTTPS": True}},
        "Web": {
            host_port: {
                "Handlers": {
                    "/": {"Proxy": f"https+insecure://127.0.0.1:{gul_port}"},
                },
            },
        },
        "AllowFunnel": {host_port: False},
    }, separators=(",", ":"))
    script.write_text(
        "#!/bin/sh\n"
        'case "$*" in\n'
        f'  "version --daemon --json") printf \'%s\\n\' \'{version_json}\' ;;\n'
        f'  "status --json") printf \'%s\\n\' \'{status_json}\' ;;\n'
        f'  "serve status --json") printf \'%s\\n\' \'{serve_json}\' ;;\n'
        '  *) echo "unexpected tailscale args: $*" >&2; exit 2 ;;\n'
        "esac\n",
        encoding="utf-8",
    )
    os.chmod(script, 0o755)
    return script


def write_gul_config(gul_dir: Path, gul_port: int) -> Path:
    gul_dir.mkdir(mode=0o700, parents=True, exist_ok=True)
    os.chmod(gul_dir, 0o700)
    cfg = {
        "schema": "gul.config/v1",
        "revision": 1,
        "port": gul_port,
        "tailnet_host": f"{TAILNET_HOST}:{gul_port}",
        "dolgorae_executable": "",
        "dolgorae_enabled": False,
        "dolgorae_auto_start": False,
        "workspace_roots": [],
        "policies": [],
        "defaults": {
            "profile": "",
            "model": "",
            "effort": "",
            "role": "",
            "policy": "",
            "enter_to_send": True,
        },
        "setup_complete": False,
    }
    cfg_path = gul_dir / "config.json"
    cfg_path.write_text(json.dumps(cfg, indent=2) + "\n", encoding="utf-8")
    os.chmod(cfg_path, 0o600)
    return cfg_path


def terminate_pg(proc: subprocess.Popen | None) -> int | None:
    if proc is None:
        return None
    if proc.poll() is None:
        try:
            os.killpg(proc.pid, signal.SIGTERM)
        except ProcessLookupError:
            pass
        try:
            proc.wait(timeout=15)
        except subprocess.TimeoutExpired:
            try:
                os.killpg(proc.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            proc.wait(timeout=5)
    return proc.returncode


class PlaywrightSession:
    def __init__(self, cli_path: Path, session: str, cfg_path: Path, work_dir: Path, secrets_set: set[str]):
        self.cli_path = cli_path
        self.session = session
        self.cfg_path = cfg_path
        self.work_dir = work_dir
        self.secrets_set = secrets_set
        self.opened = False

    def cli(self, *args: str, timeout: int = 90) -> str:
        env = {k: v for k, v in os.environ.items() if k not in {
            "GUL_TEST_HEADED", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY",
            "http_proxy", "https_proxy", "all_proxy",
        }}
        env["TMPDIR"] = str(self.work_dir)
        res = subprocess.run(
            [str(self.cli_path), "--config", str(self.cfg_path), f"-s={self.session}", *args],
            cwd=self.work_dir,
            env=env,
            capture_output=True,
            text=True,
            timeout=timeout,
        )
        if (
            res.returncode != 0
            or "### Error" in res.stdout
            or (args[0] != "close" and res.stdout.strip() == "Session closed")
        ):
            msg = redact_text(res.stdout + "\n" + res.stderr, self.secrets_set)
            raise AssertionError(f"playwright-cli {self.session} {args[0]} failed (rc={res.returncode}):\n{msg[:2500]}")
        return res.stdout

    def open(self, url: str) -> None:
        self.opened = True
        self.cli("open", url)
        self.cli("resize", "1280", "860")

    def run(self, js_body: str, data: object = None, timeout: int = 90) -> object:
        # Pass structured inputs via a 0600 file inside the run-owned dir rather
        # than subprocess argv so credentials/tokens never appear in ps/argv.
        input_path: Path | None = None
        if data is not None:
            fd, raw_path = tempfile.mkstemp(prefix="pw-in-", suffix=".js", dir=str(self.work_dir))
            input_path = Path(raw_path)
            try:
                os.chmod(input_path, 0o600)
                with os.fdopen(fd, "w", encoding="utf-8") as fh:
                    fh.write("window.__pwIn = " + json.dumps(data) + ";\n")
            except Exception:
                try:
                    input_path.unlink(missing_ok=True)
                except OSError:
                    pass
                raise
            load_stmt = (
                f"  const _inPage = await page.context().newPage();\n"
                f"  let input;\n"
                f"  try {{\n"
                f"    await _inPage.addInitScript({{path: {json.dumps(str(input_path))}}});\n"
                f"    await _inPage.goto('about:blank');\n"
                f"    input = await _inPage.evaluate(() => window.__pwIn);\n"
                f"  }} finally {{\n"
                f"    await _inPage.close();\n"
                f"  }}\n"
            )
        else:
            load_stmt = "  const input = null;\n"
        code = (
            "async page => {\n"
            "  page.setDefaultTimeout(20000);\n"
            + load_stmt
            + js_body
            + "\n}"
        )
        try:
            out = self.cli("run-code", code, timeout=timeout)
        finally:
            if input_path is not None:
                try:
                    input_path.unlink(missing_ok=True)
                except OSError:
                    pass
        marker = "### Result\n"
        idx = out.find(marker)
        if idx < 0:
            raise AssertionError("playwright-cli missing ### Result:\n" + redact_text(out[:1500], self.secrets_set))
        tail = out[idx + len(marker) :]
        end = tail.find("\n### ")
        if end >= 0:
            tail = tail[:end]
        return json.loads(tail.strip())

    def close(self) -> None:
        if self.opened:
            self.opened = False
            try:
                self.cli("close", timeout=30)
            except Exception:
                pass


def build_haeryong_test_state_binary(bin_path: Path, tmp_dir: Path) -> str:
    go_bin = str(PINNED_GO_BIN) if PINNED_GO_BIN.is_file() else "go"
    bin_path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    env = dict(os.environ)
    env.update({
        "GOTOOLCHAIN": "local",
        "GOPROXY": "off",
        "GOSUMDB": "off",
        "GOWORK": "off",
        "TMPDIR": str(tmp_dir),
    })
    subprocess.run(
        [go_bin, "build", "-race", "-mod=readonly", "-tags", "haeryong_test_state",
         "-o", str(bin_path), "./cmd/haeryong"],
        cwd=REPO,
        env=env,
        check=True,
        capture_output=True,
        text=True,
        timeout=180,
    )
    return sha256_file(bin_path)


def run_campaign(args: argparse.Namespace) -> dict[str, object]:
    raw_scratch_root = args.scratch_root
    if os.path.islink(str(raw_scratch_root)):
        raise ValueError(f"refusing symlink --scratch-root: {raw_scratch_root}")
    for ancestor in raw_scratch_root.parents:
        if os.path.islink(str(ancestor)):
            raise ValueError(f"refusing symlink ancestor in --scratch-root: {ancestor}")
    if raw_scratch_root.exists() and not raw_scratch_root.is_dir():
        raise ValueError(f"--scratch-root is not a directory: {raw_scratch_root}")
    raw_scratch_root.mkdir(mode=0o700, parents=True, exist_ok=True)
    scratch_root = raw_scratch_root.resolve()
    work = Path(tempfile.mkdtemp(prefix="e15gul-", dir=str(scratch_root)))
    os.chmod(work, 0o700)

    home_dir = work / "home"
    tmp_dir = work / "tmp"
    xdg_cfg = work / "xdg/config"
    xdg_data = work / "xdg/data"
    xdg_cache = work / "xdg/cache"
    app_state = work / "app-state"
    hr_dir = work / "hr"
    px_dir = work / "px"
    client_dir = work / "client"
    gul_dir = work / "gul"
    mock_bin = work / "mockbin"
    caller_dir = work / "caller"
    for d in (home_dir, tmp_dir, xdg_cfg, xdg_data, xdg_cache, app_state, hr_dir, px_dir, client_dir, gul_dir, mock_bin, caller_dir):
        d.mkdir(mode=0o700, parents=True, exist_ok=True)
        os.chmod(d, 0o700)

    hr_sock = hr_dir / "cockpit" / "api.sock"
    px_sock = px_dir / "cockpit" / "api.sock"
    assert len(str(hr_sock).encode("utf-8")) <= 103, f"Haeryong sun_path too long: {hr_sock}"
    assert len(str(px_sock).encode("utf-8")) <= 103, f"Proxy sun_path too long: {px_sock}"

    used_ports: set[int] = set()
    hr_port = free_port(used_ports)
    gul_port = free_port(used_ports)
    gul_lib_port = free_port(used_ports)
    gul_local_origin = f"https://127.0.0.1:{gul_port}"
    gul_remote_origin = f"https://{TAILNET_HOST}:{gul_port}"

    hr_env = {
        "HOME": str(home_dir),
        "CFFIXED_USER_HOME": str(home_dir),
        "TMPDIR": str(tmp_dir),
        "XDG_CONFIG_HOME": str(xdg_cfg),
        "XDG_DATA_HOME": str(xdg_data),
        "XDG_CACHE_HOME": str(xdg_cache),
        "PATH": "/usr/bin:/bin",
        "HAERYONG_TEST_STATE_DIR": str(app_state),
    }
    gul_env = {
        "HOME": str(home_dir),
        "CFFIXED_USER_HOME": str(home_dir),
        "TMPDIR": str(tmp_dir),
        "PATH": f"{mock_bin}:{MINIMAL_PATH}",
    }

    secrets_set: set[str] = set()
    gul_password = "e15-real-gul-test-passphrase-2026"
    secrets_set.add(gul_password)

    hr_bin = work / "bin" / "haeryong"
    hr_bin_sha = build_haeryong_test_state_binary(hr_bin, tmp_dir)
    gul_bin = args.gul_binary.resolve()
    gul_bin_sha = sha256_file(gul_bin)
    assert gul_bin_sha == args.expected_gul_sha256, f"Gul binary SHA mismatch: {gul_bin_sha} != {args.expected_gul_sha256}"

    hr_proc: subprocess.Popen | None = None
    gul_proc: subprocess.Popen | None = None
    uds_proxy: CountingUDSProxy | None = None
    local_browser: PlaywrightSession | None = None
    remote_browser: PlaywrightSession | None = None
    hr_log = work / "haeryong.log"
    gul_log = work / "gul.log"
    hr_pid = 0
    gul_pid = 0

    def hr_cli(
        cli_args: list[str],
        *,
        stdin_text: str = "",
        cred_path: Path | None = None,
        expect_ok: bool = True,
        cwd_override: Path | None = None,
    ) -> dict:
        cmd = [str(hr_bin), *cli_args, "--profile", "e15", "--data-dir", str(hr_dir), "--json", "--no-input"]
        if cred_path is not None:
            cmd.extend(["--client-dir", str(client_dir), "--credential", str(cred_path)])
        res = subprocess.run(
            cmd,
            cwd=cwd_override or work,
            env=hr_env,
            input=stdin_text,
            capture_output=True,
            text=True,
            timeout=60,
        )
        if expect_ok and res.returncode != 0:
            raise AssertionError(
                f"haeryong {' '.join(cli_args)} failed (rc={res.returncode}):\n"
                f"STDOUT: {redact_text(res.stdout, secrets_set)}\nSTDERR: {redact_text(res.stderr, secrets_set)}"
            )
        if not res.stdout.strip():
            return {"_rc": res.returncode, "_stderr": res.stderr}
        parsed = json.loads(res.stdout)
        parsed["_rc"] = res.returncode
        return parsed

    def start_haeryong() -> subprocess.Popen:
        nonlocal hr_pid
        fh = hr_log.open("ab")
        proc = subprocess.Popen(
            [str(hr_bin), "daemon", "run", "--port", str(hr_port),
             "--profile", "e15", "--data-dir", str(hr_dir), "--json", "--no-input"],
            cwd=work,
            env=hr_env,
            stdout=fh,
            stderr=subprocess.STDOUT,
            start_new_session=True,
        )
        fh.close()
        hr_pid = proc.pid
        deadline = time.monotonic() + 25.0
        while time.monotonic() < deadline:
            if proc.poll() is not None:
                raise AssertionError(f"haeryong exited early ({proc.returncode}): {hr_log.read_text(errors='replace')[-2000:]}")
            if hr_sock.exists():
                try:
                    st, _, _ = uds_call(hr_sock, "GET", "/aquarium/v1/describe")
                    if st == 200:
                        return proc
                except OSError:
                    pass
            time.sleep(0.1)
        raise AssertionError(f"haeryong socket not ready within 25s: {hr_log.read_text(errors='replace')[-2000:]}")

    def pair_owner(cred_path: Path) -> dict[str, str]:
        if cred_path.exists():
            cred_path.unlink()
        pair = hr_cli(["auth", "connect", "new"], cred_path=cred_path)["data"]
        approve_body = json.dumps({
            "code": pair["code"],
            "origin": pair["origin"],
            "etag": pair["etag"],
            "operation_id": str(uuid.uuid4()),
        })
        hr_cli(["auth", "approve", pair["pairing_id"]], stdin_text=approve_body)
        hr_cli(["auth", "connect"], cred_path=cred_path)
        cred = json.loads(cred_path.read_text(encoding="utf-8"))
        secrets_set.add(cred["token"])
        return cred

    def hr_owner_http(cred: dict[str, str], method: str, path: str, body: object | None = None, headers: dict[str, str] | None = None) -> tuple[int, dict, dict[str, str]]:
        conn = http.client.HTTPConnection("127.0.0.1", hr_port, timeout=15)
        hdrs = {
            "Authorization": "Bearer " + cred["token"],
            "Origin": cred["endpoint"],
        }
        if headers:
            hdrs.update(headers)
        raw_body: bytes | None = None
        if body is not None:
            raw_body = json.dumps(body).encode("utf-8")
            hdrs.setdefault("Content-Type", "application/json")
            hdrs.setdefault("Idempotency-Key", str(uuid.uuid4()))
        try:
            conn.request(method, path, body=raw_body, headers=hdrs)
            resp = conn.getresponse()
            data = resp.read()
            rh = {k.lower(): v for k, v in resp.getheaders()}
            parsed = json.loads(data.decode("utf-8")) if data else {}
            return resp.status, parsed, rh
        finally:
            conn.close()

    receipt: dict[str, object] = {
        "schema": "haeryong.task015-05.real-gul-receipt/v1",
        "driver_path": "tests/manual/check_real_gul_cockpit.py",
        "driver_sha256": sha256_file(Path(__file__).resolve()),
        "haeryong_build_label": "haeryong_test_state test build (-race -tags haeryong_test_state)",
        "haeryong_test_state_binary_sha256": hr_bin_sha,
        "gul_binary_path": str(gul_bin),
        "gul_binary_sha256": gul_bin_sha,
        "host": {
            "platform": platform.platform(),
            "machine": platform.machine(),
            "macos_product_version": subprocess.check_output(["sw_vers", "-productVersion"], text=True).strip(),
            "macos_build_version": subprocess.check_output(["sw_vers", "-buildVersion"], text=True).strip(),
        },
        "honest_disclosures": {
            "gul_app_wkwebview_desktop_ui": "not_run",
            "real_host_tailscale_serve": "simulated (child-only PATH read-only mock tailscale shim + Chrome --host-resolver-rules)",
            "physical_second_device": "not_run",
            "mobile_handset": "not_run",
            "sleep_wake": "not_run",
        },
        "passed": False,
    }

    try:
        # 1. Start isolated Haeryong (`haeryong_test_state` test build + HAERYONG_TEST_STATE_DIR).
        hr_cli(["init"])
        hr_proc = start_haeryong()
        cred_path = work / "hrcred.json"
        owner_cred = pair_owner(cred_path)

        # Verify zero live 9270 contact & verify default local-only config.
        st_cfg, cfg_body, _ = hr_owner_http(owner_cred, "GET", "/api/v1/configuration")
        assert st_cfg == 200
        cfg_obj = cfg_body["data"]["configuration"]
        assert cfg_obj["network"]["remote_enabled"] is False, cfg_obj["network"]
        assert cfg_obj["ai"]["enabled"] is False, cfg_obj["ai"]
        assert not cfg_obj.get("renderer_mappings"), cfg_obj.get("renderer_mappings")

        # Start transparent same-UID counting UDS proxy for Gul -> Haeryong.
        uds_proxy = CountingUDSProxy(px_sock, hr_sock)
        uds_proxy.start()

        # 2. Start unmodified E32-T3 Gul.app/Contents/MacOS/gul serve with child-only mock tailscale shim.
        write_mock_tailscale(mock_bin, gul_port)
        write_gul_config(gul_dir, gul_port)
        gul_common_args = [
            "--data-directory", str(gul_dir),
            "--port", str(gul_port),
            "--library-port", str(gul_lib_port),
            "--tailnet-host", f"{TAILNET_HOST}:{gul_port}",
        ]
        gfh = gul_log.open("wb")
        gul_proc = subprocess.Popen(
            [str(gul_bin), "serve", *gul_common_args],
            cwd=work,
            env=gul_env,
            stdout=gfh,
            stderr=subprocess.STDOUT,
            start_new_session=True,
        )
        gfh.close()
        gul_pid = gul_proc.pid

        # Wait for `gul diagnose --json` using the SAME isolated env + child-only mock tailscale shim!
        diag_report = None
        deadline = time.monotonic() + 25.0
        last_diag = ""
        while time.monotonic() < deadline:
            if gul_proc.poll() is not None:
                raise AssertionError(f"gul serve exited early ({gul_proc.returncode}): {gul_log.read_text(errors='replace')[-2000:]}")
            diag = subprocess.run(
                [str(gul_bin), "diagnose", "--json", *gul_common_args],
                cwd=work,
                env=gul_env,
                capture_output=True,
                text=True,
                timeout=15,
            )
            if diag.returncode == 0:
                cand = json.loads(diag.stdout)
                if (
                    cand.get("schema") == "gul.diagnose/v1"
                    and cand.get("ok") is True
                    and cand.get("bound", {}).get("status") == "bound"
                    and cand.get("local_delivery", {}).get("status") == "verified"
                ):
                    diag_report = cand
                    break
            last_diag = diag.stdout + "\n" + diag.stderr
            time.sleep(0.2)
        assert diag_report is not None, f"gul diagnose did not verify:\n{last_diag}"
        receipt["gul_diagnose"] = {
            "ok": diag_report.get("ok"),
            "bound_status": diag_report.get("bound", {}).get("status"),
            "local_delivery_status": diag_report.get("local_delivery", {}).get("status"),
            "remote_status": diag_report.get("remote", {}).get("status"),
        }

        # Bootstrap Gul owner via /_gul/native-bootstrap + FirstRunSetup + Login + SaveTool(haeryong).
        core_json = json.loads((gul_dir / "core.json").read_text(encoding="utf-8"))
        secrets_set.add(core_json["capability"])
        gul_tls = ssl.create_default_context(cafile=str(gul_dir / "localhost.pem"))

        def gul_rpc(
            path: str,
            body: object,
            *,
            headers: dict[str, str],
            host_override: str | None = None,
            expect_status: int | None = 200,
        ) -> tuple[int, dict, dict[str, str]]:
            conn = http.client.HTTPSConnection("127.0.0.1", gul_port, context=gul_tls, timeout=15)
            hdrs = dict(headers)
            if host_override:
                hdrs["Host"] = host_override
            else:
                hdrs.setdefault("Host", f"127.0.0.1:{gul_port}")
            hdrs.setdefault("Content-Type", "application/json")
            try:
                conn.request("POST", path, body=json.dumps(body).encode("utf-8"), headers=hdrs)
                resp = conn.getresponse()
                raw = resp.read()
                rh = {k.lower(): v for k, v in resp.getheaders()}
                if expect_status is not None and resp.status != expect_status:
                    raise AssertionError(
                        f"Gul {path} returned HTTP {resp.status} (want {expect_status}): "
                        f"{redact_text(raw.decode('utf-8', errors='replace')[:1000], secrets_set)}"
                    )
                parsed = {}
                if raw:
                    try:
                        parsed = json.loads(raw.decode("utf-8"))
                    except json.JSONDecodeError:
                        parsed = {"_raw": raw.decode("utf-8", errors="replace")}
                return resp.status, parsed, rh
            finally:
                conn.close()

        challenge = secrets.token_urlsafe(32)
        _, boot, _ = gul_rpc(
            "/_gul/native-bootstrap",
            {"challenge": challenge},
            headers={"X-Gul-Native-Host": core_json["capability"]},
        )
        assert boot.get("challenge") == challenge
        desktop_cred = boot["desktopCredential"]
        setup_cred = boot["setupCredential"]
        gul_lib_origin = boot["libraryOrigin"]
        assert gul_lib_origin == f"http://127.0.0.1:{gul_lib_port}", f"unexpected libraryOrigin: {gul_lib_origin!r}"
        secrets_set.update({desktop_cred, setup_cred})

        desktop_base_hdrs = {
            "Origin": gul_local_origin,
            "X-Gul-Request": "1",
            "Connect-Protocol-Version": "1",
            "Sec-Fetch-Site": "same-origin",
            "Sec-Fetch-Mode": "cors",
            "Sec-Fetch-Dest": "empty",
            "X-Gul-Desktop": desktop_cred,
        }
        pw_b64 = base64.b64encode(gul_password.encode("utf-8")).decode("ascii")
        gul_rpc(
            "/gul.v2.AuthService/FirstRunSetup",
            {"password": pw_b64},
            headers={**desktop_base_hdrs, "X-Gul-Setup": setup_cred},
        )
        _, login_body, login_hdrs = gul_rpc(
            "/gul.v2.AuthService/Login",
            {"password": pw_b64},
            headers=desktop_base_hdrs,
        )
        desktop_cookie = login_hdrs["set-cookie"].split(";", 1)[0]
        desktop_csrf = login_body["session"]["csrfToken"]
        secrets_set.update({desktop_cookie, desktop_csrf})
        desktop_auth_hdrs = {**desktop_base_hdrs, "Cookie": desktop_cookie, "X-Gul-CSRF": desktop_csrf}

        # Step 2: Register Gul's local + remote shell origins strictly through Haeryong's own local CLI.
        changes_path = work / "shell-origins.json"
        shell_origins_changes = {
            "shell_origins": [
                {"origin": gul_lib_origin, "scope": "local", "reader_route_template": READER_ROUTE},
                {"origin": gul_remote_origin, "scope": "remote", "reader_route_template": READER_ROUTE},
            ]
        }
        changes_path.write_text(json.dumps(shell_origins_changes), encoding="utf-8")
        plan_res = hr_cli(
            ["config", "plan", str(changes_path), "--operation-id", str(uuid.uuid4())],
            cred_path=cred_path,
        )["data"]["result"]
        apply_res = hr_cli(
            [
                "config", "apply", plan_res["plan_id"],
                "--expected-config-revision", str(plan_res["base_config_revision"]),
                "--confirmed",
                "--operation-id", str(uuid.uuid4()),
            ],
            cred_path=cred_path,
        )["data"]["result"]
        applied_rev = apply_res.get("config_revision") or apply_res.get("applied_config_revision")
        assert applied_rev and applied_rev > plan_res["base_config_revision"], apply_res
        # Negative check: socket-side shell_origins mutation plan must be refused 403 FORBIDDEN.
        mutated_shell_origins = {
            "shell_origins": [
                {"origin": "https://socket-attempt.invalid", "scope": "remote", "reader_route_template": READER_ROUTE},
            ]
        }
        sock_plan_st, sock_plan_body, _ = uds_call(
            hr_sock,
            "POST",
            "/api/v1/configuration/plans",
            body={
                "scope": {"kind": "library"},
                "expected_config_revision": applied_rev,
                "changes": mutated_shell_origins,
            },
            headers={"Idempotency-Key": str(uuid.uuid4()), "Aquarium-Origin": "local"},
        )
        assert sock_plan_st == 403 and sock_plan_body["error"]["code"] == "FORBIDDEN", (sock_plan_st, sock_plan_body)
        receipt["step2_shell_origin_registration"] = {
            "plan_id": plan_res["plan_id"],
            "base_config_revision": plan_res["base_config_revision"],
            "applied_config_revision": applied_rev,
            "impact": plan_res.get("impact"),
            "registered_scopes": ["local", "remote"],
            "network_remote_enabled": False,
            "renderer_mappings_count": 0,
            "socket_shell_origin_mutation_status": sock_plan_st,
            "socket_shell_origin_mutation_code": sock_plan_body["error"]["code"],
        }

        # Register Haeryong in Gul (desktop authority) pointing to counting UDS proxy root <work>/px.
        _, tools_before, _ = gul_rpc("/gul.v2.SettingsService/ListTools", {}, headers=desktop_auth_hdrs)
        expected_rev = int(tools_before.get("revision", 1))
        gul_rpc(
            "/gul.v2.SettingsService/SaveTool",
            {
                "expectedRevision": expected_rev,
                "registration": {
                    "toolId": "haeryong",
                    "enabled": True,
                    "remote": True,
                    "locator": {"kind": "root", "path": str(px_dir), "profile": "e15"},
                    "pin": {"kind": "digest", "value": "sha256:" + PINNED_SCHEMA_SHA},
                },
            },
            headers=desktop_auth_hdrs,
        )
        _, tools_after, _ = gul_rpc("/gul.v2.SettingsService/ListTools", {}, headers=desktop_auth_hdrs)
        hr_tool = next(t for t in tools_after.get("tools", []) if t.get("registration", {}).get("toolId") == "haeryong")
        health_val = hr_tool.get("health")
        assert health_val == "compatible" or (isinstance(health_val, dict) and health_val.get("status") == "compatible"), hr_tool
        receipt["gul_tool_registration"] = {
            "tool_id": "haeryong",
            "health": hr_tool.get("health"),
        }

        # Seed a multi-page result directory via Haeryong CLI with ES module, Blob Worker, nested iframe, and second page.
        corpus_dir = work / "corpus"
        corpus_dir.mkdir(mode=0o700)
        (corpus_dir / "index.html").write_text(
            "<!doctype html><meta charset=utf-8><title>Real Gul E15 Multi-Page</title>"
            f"<h1 id=page-title>Real Gul E15 Multi-Page ({SEARCH_TOKEN})</h1>"
            "<p id=worker-proof>pending</p>"
            "<a id=go-second href=\"./second.html\">Open Second Page</a>"
            "<iframe id=nested src=\"./nested.html\"></iframe>"
            "<script type=module src=\"./main.js\"></script>",
            encoding="utf-8",
        )
        (corpus_dir / "second.html").write_text(
            "<!doctype html><meta charset=utf-8><title>Second Page</title>"
            "<h1 id=second-heading>Second Page Reached</h1>",
            encoding="utf-8",
        )
        (corpus_dir / "nested.html").write_text(
            "<!doctype html><meta charset=utf-8><p id=nested-proof>Nested Hydrated OK</p>",
            encoding="utf-8",
        )
        (corpus_dir / "main.js").write_text(
            "const code = `self.onmessage = e => self.postMessage('module+worker-ok:' + e.data);`;\n"
            "const url = URL.createObjectURL(new Blob([code], {type: 'text/javascript'}));\n"
            "const w = new Worker(url);\n"
            "w.onmessage = ev => {\n"
            "  document.querySelector('#worker-proof').textContent = ev.data;\n"
            "  URL.revokeObjectURL(url);\n"
            "  w.terminate();\n"
            "};\n"
            "w.postMessage('go');\n",
            encoding="utf-8",
        )
        st_proj, proj_body, _ = hr_owner_http(owner_cred, "GET", "/api/v1/projects")
        assert st_proj == 200
        project_id = proj_body["data"]["items"][0]["project_id"]

        imp_out = hr_cli(
            [
                "import", str(corpus_dir),
                "--project", project_id,
                "--operation-id", str(uuid.uuid4()),
            ],
            cred_path=cred_path,
        )["data"]
        job_id = imp_out.get("job_id") or imp_out.get("result", {}).get("job_id")
        if job_id:
            deadline = time.monotonic() + 30.0
            while time.monotonic() < deadline:
                jst, jbody, _ = hr_owner_http(owner_cred, "GET", f"/api/v1/jobs/{job_id}")
                assert jst == 200
                if jbody["data"]["state"] == "completed":
                    break
                assert jbody["data"]["state"] not in ("failed", "cancelled"), jbody
                time.sleep(0.15)
        st_docs, docs_body, _ = hr_owner_http(owner_cred, "GET", "/api/v1/documents")
        assert st_docs == 200 and docs_body["data"]["items"]
        doc = docs_body["data"]["items"][0]
        doc_id = doc["document_id"]
        ver_id = doc["latest_version_id"]
        doc_title = doc.get("title") or "corpus"

        # Seed a second control document WITHOUT SEARCH_TOKEN so T-015-05-01 search
        # proves positive matching AND negative exclusion of non-matching documents.
        ctrl_dir = work / "corpus-control"
        ctrl_dir.mkdir(mode=0o700)
        (ctrl_dir / "index.html").write_text(
            "<!doctype html><meta charset=utf-8><title>Control Unmatched Baseline</title>"
            "<h1 id=ctrl-title>Control Unmatched Baseline</h1>"
            "<p>This document intentionally omits the target lookup phrase.</p>",
            encoding="utf-8",
        )
        ctrl_imp = hr_cli(
            [
                "import", str(ctrl_dir),
                "--project", project_id,
                "--operation-id", str(uuid.uuid4()),
            ],
            cred_path=cred_path,
        )["data"]
        ctrl_job = ctrl_imp.get("job_id") or ctrl_imp.get("result", {}).get("job_id")
        if ctrl_job:
            deadline = time.monotonic() + 30.0
            while time.monotonic() < deadline:
                jst, jbody, _ = hr_owner_http(owner_cred, "GET", f"/api/v1/jobs/{ctrl_job}")
                assert jst == 200
                if jbody["data"]["state"] == "completed":
                    break
                assert jbody["data"]["state"] not in ("failed", "cancelled"), jbody
                time.sleep(0.15)
        st_docs_both, docs_both_body, _ = hr_owner_http(owner_cred, "GET", "/api/v1/documents")
        assert st_docs_both == 200 and len(docs_both_body["data"]["items"]) == 2
        ctrl_doc = next(d for d in docs_both_body["data"]["items"] if d["document_id"] != doc_id)
        ctrl_doc_id = ctrl_doc["document_id"]
        ctrl_doc_title = ctrl_doc.get("title") or "corpus-control"

        # Wait briefly for search indexing to complete so Library search in Gul finds SEARCH_TOKEN.
        deadline = time.monotonic() + 20.0
        while time.monotonic() < deadline:
            sst, sbody, _ = hr_owner_http(owner_cred, "GET", f"/api/v1/search?q={urllib.parse.quote(SEARCH_TOKEN)}")
            if sst == 200 and sbody["data"].get("items"):
                break
            time.sleep(0.2)

        # Prepare Playwright config (SPKI pin for Gul TLS + Tailnet host mapping to 127.0.0.1).
        spki_pin = certificate_spki_pin(gul_dir / "localhost.pem")

        def make_pw_cfg(name: str) -> Path:
            udir = work / f"chrome-{name}"
            udir.mkdir(mode=0o700, exist_ok=True)
            cfg_p = work / f"{name}.playwright.json"
            cfg_p.write_text(json.dumps({
                "browser": {
                    "browserName": "chromium",
                    "isolated": False,
                    "userDataDir": str(udir),
                    "contextOptions": {"serviceWorkers": "allow", "acceptDownloads": True},
                    "launchOptions": {
                        "channel": "chrome",
                        "headless": True,
                        "args": [
                            f"--ignore-certificate-errors-spki-list={spki_pin}",
                            "--no-proxy-server",
                            f"--host-resolver-rules=MAP {TAILNET_HOST} 127.0.0.1, EXCLUDE 127.0.0.1, MAP * ~NOTFOUND",
                            "--disable-background-networking",
                            "--disable-sync",
                        ],
                    },
                },
                "outputDir": str(work / f"pw-out-{name}"),
            }), encoding="utf-8")
            return cfg_p

        local_browser = PlaywrightSession(args.browser_cli, f"e15loc{gul_port}", make_pw_cfg("local"), work, secrets_set)
        local_browser.open(gul_local_origin + "/settings")

        chrome_version = local_browser.run("""
          const cdp = await page.context().newCDPSession(page);
          return (await cdp.send('Browser.getVersion')).product;
        """)
        receipt["host"]["chrome_version"] = chrome_version

        # Obtain a desktop Library grant for http://127.0.0.1:<GUL_LIB_PORT>.
        _, grant_body, _ = gul_rpc("/gul.v2.Library/Grant", {"workspace": ""}, headers=desktop_auth_hdrs)
        lib_grant = grant_body["grant"]
        assert grant_body["origin"] == gul_lib_origin
        secrets_set.add(lib_grant)

        # Configure local browser desktop bootstrap, library grant routing, and SSE event watcher.
        local_browser.run("""
          await page.context().addInitScript(({origin, desktop, libOrigin, grant}) => {
            if (location.origin === origin) {
              Object.defineProperty(window, '__GUL_NATIVE_BOOTSTRAP__', {
                value: {desktopCredential: desktop}, configurable: true
              });
              window.webkit = {
                messageHandlers: {
                  gulLibraryOpen: { postMessage: v => { window.__lastLibraryOpen = v; } }
                }
              };
            }
            if (window === window.top && location.origin === libOrigin && location.pathname === '/cockpit/library/view') {
              Object.defineProperty(window, '__GUL_LIBRARY_BOOTSTRAP__', {value: grant, configurable: true});
            }
            window.__e15Events = {consoleEvents: 0, frames: [], resyncCount: 0};
            const origFetch = window.fetch;
            window.fetch = async function(inputArg, opts) {
              const url = typeof inputArg === 'string' ? inputArg : inputArg.url;
              const resp = await origFetch.call(this, inputArg, opts);
              if (url.includes('/gul.v2.Library/ConsoleEvents')) {
                window.__e15Events.consoleEvents++;
                const body = resp.clone().body;
                if (body) void (async () => {
                  const r = body.getReader(), dec = new TextDecoder();
                  let buf = '';
                  try {
                    for (;;) {
                      const {done, value} = await r.read();
                      if (done) break;
                      buf += dec.decode(value, {stream: true});
                      let idx;
                      while ((idx = buf.indexOf('\\n\\n')) >= 0) {
                        const frame = buf.slice(0, idx);
                        buf = buf.slice(idx + 2);
                        window.__e15Events.frames.push(frame.slice(0, 120));
                        if (frame.includes('resync.required') || frame.includes('epoch_changed')) {
                          window.__e15Events.resyncCount++;
                        }
                      }
                    }
                  } catch {} finally { void r.cancel().catch(() => {}); }
                })();
              }
              return resp;
            };
          }, input);
          await page.context().route(input.libOrigin + '/cockpit/library/**', async route => {
            const req = route.request();
            const url = req.url().split(/[?#]/, 1)[0];
            if (req.resourceType() === 'document' && req.frame().parentFrame() === null &&
                (url === input.libOrigin + '/cockpit/library/view' || url.startsWith(input.libOrigin + '/cockpit/library/route/'))) {
              await route.continue({headers: {...req.headers(), 'x-gul-library-grant': input.grant}});
              return;
            }
            await route.continue();
          });
          await page.goto(input.origin + '/settings');
          await page.locator('#login-password').fill(input.password);
          await page.getByRole('button', {name: 'Gul에 로그인', exact: true}).click();
          await page.getByRole('button', {name: 'Gul에 로그인', exact: true}).waitFor({state: 'hidden'});
          return true;
        """, {
            "origin": gul_local_origin,
            "desktop": desktop_cred,
            "libOrigin": gul_lib_origin,
            "grant": lib_grant,
            "password": gul_password,
        })

        # ------------------------------------------------------------------
        # T-015-05-01: Local Gul shell list, search, isolated multi-page
        # renderer (ES module + Blob Worker + nested iframe + 2nd page),
        # Review + Note save through Gul UI, and persistence after reload.
        # ------------------------------------------------------------------
        note_text = "Real Gul E15 saved note verification"
        t01_obs = local_browser.run("""
          // 1. Library list in Gul (confirm both matching doc and control doc are listed)
          await page.goto(input.origin + '/cockpit/library');
          await page.getByRole('heading', {name: '라이브러리', exact: true}).waitFor();
          const docRow = page.getByTestId('library-document').filter({hasText: input.title}).first();
          const ctrlRow = page.getByTestId('library-document').filter({hasText: input.ctrlTitle}).first();
          await docRow.waitFor();
          await ctrlRow.waitFor();
          const listed = (await docRow.isVisible()) && (await ctrlRow.isVisible());

          // 2. Real Search in Gul: inspect BOTH /gul.v2.Library/Console /api/v1/search HTTP 200
          //    payload AND the dedicated search-results UI panel (matching doc only, excluding control).
          const searchPanel = page.locator('section.library-panel').filter({
            has: page.getByRole('heading', {name: '라이브러리 검색', exact: true}),
          });
          const searchForm = searchPanel.getByRole('search');
          await searchForm.getByLabel('검색어').fill(input.token);
          const searchRespPromise = page.waitForResponse(r =>
            r.url().endsWith('/gul.v2.Library/Console') &&
            r.request().postDataJSON()?.method === 'GET' &&
            String(r.request().postDataJSON()?.path || '').startsWith('/api/v1/search')
          );
          await searchForm.getByRole('button', {name: '라이브러리 검색', exact: true}).click();
          const searchResp = await searchRespPromise;
          const searchStatus = searchResp.status();
          const searchBody = await searchResp.json().catch(() => ({}));
          await searchPanel.getByRole('status').waitFor();
          const searchStatusText = ((await searchPanel.getByRole('status').textContent()) || '').trim();
          const searchHits = await searchPanel.locator('ul li').evaluateAll(els => els.map(el => ({
            href: el.querySelector('a')?.getAttribute('href') || '',
            text: (el.innerText || '').trim(),
          })));
          const apiItems = Array.isArray(searchBody?.data?.items) ? searchBody.data.items : [];
          const apiDocIds = apiItems.map(item => item.document_id);
          const apiMatchedOnlyTarget = (
            searchStatus === 200 &&
            apiDocIds.length >= 1 &&
            apiDocIds.every(id => id === input.docId) &&
            !apiDocIds.includes(input.ctrlDocId)
          );
          const uiMatchedOnlyTarget = (
            searchHits.length === apiDocIds.length &&
            searchHits.every(h => h.href.includes('/documents/' + input.docId + '/versions/' + input.verId)) &&
            !searchHits.some(h => h.href.includes(input.ctrlDocId) || h.text.includes(input.ctrlTitle)) &&
            searchHits.some(h => h.text.includes(input.token) || h.text.includes(input.title))
          );
          const searched = apiMatchedOnlyTarget && uiMatchedOnlyTarget;

          // 3. Open Reader in Gul, save Review and Note, verify reload persistence
          await page.goto(input.origin + '/cockpit/library/reader?document_id=' + input.docId + '&version_id=' + input.verId);
          await page.getByRole('button', {name: '검토', exact: true}).click();
          await page.waitForTimeout(600);
          const revResp = page.waitForResponse(r => r.url().endsWith('/gul.v2.Library/Console') &&
            r.request().postDataJSON()?.method === 'PUT' && r.request().postDataJSON()?.path?.endsWith('/review'));
          await page.getByRole('button', {name: '검토 시작', exact: true}).click();
          const revStatus = (await revResp).status();
          if (revStatus !== 200) throw Error('Review save failed: ' + revStatus);
          await page.getByText('검토 상태: reviewing', {exact: true}).waitFor();

          await page.waitForTimeout(600);
          await page.getByRole('button', {name: '메모', exact: true}).click();
          const notes = page.locator('.library-panel').filter({has: page.getByRole('heading', {name: '메모', exact: true})});
          await notes.getByLabel('새 메모').fill(input.noteText);
          const noteResp = page.waitForResponse(r => r.url().endsWith('/gul.v2.Library/Console') &&
            r.request().postDataJSON()?.method === 'POST' && r.request().postDataJSON()?.path?.endsWith('/annotations'));
          await notes.getByRole('button', {name: '메모 저장', exact: true}).click();
          const noteStatus = (await noteResp).status();
          if (noteStatus !== 201 && noteStatus !== 200) throw Error('Note save failed: ' + noteStatus);
          await notes.getByText(input.noteText, {exact: true}).waitFor();

          // Reload and verify Review + Note persist in Gul UI
          await page.reload();
          await page.getByRole('button', {name: '검토', exact: true}).click();
          await page.getByText('검토 상태: reviewing', {exact: true}).waitFor();
          const revPersisted = await page.getByText('검토 상태: reviewing', {exact: true}).isVisible();
          await page.getByRole('button', {name: '메모', exact: true}).click();
          await page.locator('.library-panel').getByText(input.noteText, {exact: true}).waitFor();
          const notePersisted = await page.locator('.library-panel').getByText(input.noteText, {exact: true}).isVisible();

          // 4. Open multi-page version in Gul's local Library isolated viewer (http://127.0.0.1:<lib_port>)
          const viewerPage = await page.context().newPage();
          try {
            const viewUrl = input.libOrigin + '/cockpit/library/view?document_id=' + input.docId + '&version_id=' + input.verId + '&page=index.html';
            await viewerPage.goto(viewUrl);
            await viewerPage.locator('[data-library-ready]').waitFor();
            const frame = viewerPage.frameLocator('iframe.library-viewer-frame');
            await frame.locator('#page-title').waitFor();
            await frame.locator('#worker-proof').filter({hasText: 'module+worker-ok:go'}).waitFor();
            await frame.frameLocator('#nested').locator('#nested-proof').filter({hasText: 'Nested Hydrated OK'}).waitFor();
            const firstProbe = await frame.locator('body').evaluate(() => ({
              opaqueOrigin: window.origin === 'null',
              workerText: document.querySelector('#worker-proof')?.textContent || '',
            }));
            // Multi-page navigation inside isolated renderer
            await frame.locator('#go-second').click();
            await frame.locator('#second-heading').filter({hasText: 'Second Page Reached'}).waitFor();
            const secondHeading = await frame.locator('#second-heading').textContent();
            const sandboxAttr = await viewerPage.locator('iframe.library-viewer-frame').getAttribute('sandbox');

            // Local frame boundary observables (secret comparison happens strictly in Python outside the frame!)
            const boundary = await frame.locator('body').evaluate(() => {
              let parentDenied = false, cookieDenied = false, lsDenied = false, ssDenied = false;
              try { void parent.document.body; } catch { parentDenied = true; }
              try { void document.cookie; } catch { cookieDenied = true; }
              try { void localStorage.length; } catch { lsDenied = true; }
              try { void sessionStorage.length; } catch { ssDenied = true; }
              return {
                opaqueOrigin: window.origin === 'null',
                parentDenied, cookieDenied, lsDenied, ssDenied,
                bootstrap: window.__GUL_LIBRARY_BOOTSTRAP__ ?? null,
                nativeBootstrap: window.__GUL_NATIVE_BOOTSTRAP__ ?? null,
                nativeBridge: Boolean(window.webkit?.messageHandlers),
                hasFormSecretInput: Boolean(document.querySelector('form input[name=secret]')),
                sensitiveWindowKeys: Object.keys(window).filter(k => k !== 'sessionStorage' && /gul|haeryong|grant|token|auth|secret|csrf|session/i.test(k)),
                href: location.href,
                title: document.title,
                outerHTML: document.documentElement.outerHTML,
              };
            });

            // Real in-frame management HTTP API probe from local HTTP viewer frame (no mixed-content block).
            const hrMgmtUrl = 'http://127.0.0.1:' + input.hrPort + '/api/v1/projects';
            const localMgmtRespPromise = viewerPage.waitForResponse(r => r.url() === hrMgmtUrl, {timeout: 4000})
              .then(r => r.status())
              .catch(() => 'blocked_by_browser');
            const localMgmtFetch = await frame.locator('body').evaluate(async (_el, url) => {
              try {
                const r = await fetch(url);
                return {attemptedUrl: url, blocked: !r.ok, ok: r.ok, status: r.status, error: null};
              } catch (err) {
                return {attemptedUrl: url, blocked: true, ok: false, status: null, error: String(err?.name || err)};
              }
            }, hrMgmtUrl);
            const localMgmtHttpStatus = await localMgmtRespPromise;

            return {
              listed,
              searched,
              searchStatus,
              searchApiMatchCount: apiDocIds.length,
              searchApiMatchedDocIds: apiDocIds,
              searchPanelStatusText: searchStatusText,
              searchPanelHitCount: searchHits.length,
              searchExcludedControlDoc: !apiDocIds.includes(input.ctrlDocId) && !searchHits.some(h => h.href.includes(input.ctrlDocId) || h.text.includes(input.ctrlTitle)),
              reviewStatus: revStatus,
              noteStatus: noteStatus,
              persistedAfterReload: revPersisted && notePersisted,
              opaqueOrigin: firstProbe.opaqueOrigin,
              workerText: firstProbe.workerText,
              nestedHydrated: true,
              secondPageHeading: secondHeading,
              sandboxAttr,
              localBoundaryRaw: boundary,
              localMgmtProbe: {
                attemptedUrlMatched: localMgmtFetch.attemptedUrl === hrMgmtUrl,
                blocked: localMgmtFetch.blocked,
                ok: localMgmtFetch.ok,
                httpStatus: localMgmtHttpStatus,
                error: localMgmtFetch.error,
              },
            };
          } finally {
            await viewerPage.close();
          }
        """, {
            "origin": gul_local_origin,
            "libOrigin": gul_lib_origin,
            "title": doc_title,
            "ctrlTitle": ctrl_doc_title,
            "token": SEARCH_TOKEN,
            "docId": doc_id,
            "ctrlDocId": ctrl_doc_id,
            "verId": ver_id,
            "hrPort": hr_port,
            "noteText": note_text,
        }, timeout=120)
        assert t01_obs["listed"] is True, t01_obs
        assert t01_obs["searched"] is True, t01_obs
        assert t01_obs["searchExcludedControlDoc"] is True, t01_obs
        assert t01_obs["persistedAfterReload"] is True, t01_obs
        assert t01_obs["opaqueOrigin"] is True
        assert t01_obs["workerText"] == "module+worker-ok:go"
        assert t01_obs["secondPageHeading"] == "Second Page Reached"
        assert t01_obs["sandboxAttr"] == "allow-scripts allow-forms allow-popups"
        assert t01_obs["localMgmtProbe"]["attemptedUrlMatched"] is True, t01_obs["localMgmtProbe"]
        assert t01_obs["localMgmtProbe"]["blocked"] is True and t01_obs["localMgmtProbe"]["ok"] is False, t01_obs["localMgmtProbe"]
        assert t01_obs["localMgmtProbe"]["httpStatus"] in (401, 403, "blocked_by_browser"), t01_obs["localMgmtProbe"]

        # Compare local frame observables against ALL real secrets strictly in Python outside the frame.
        def evaluate_frame_boundary(raw_obs: dict[str, object], secret_needles: list[str]) -> dict[str, object]:
            haystack = (
                str(raw_obs.get("outerHTML", "")) + "\n"
                + str(raw_obs.get("href", "")) + "\n"
                + str(raw_obs.get("title", "")) + "\n"
                + json.dumps(raw_obs.get("sensitiveWindowKeys", []))
            ).lower()
            leaked = any(n.lower() in haystack for n in secret_needles if n)
            return {
                "opaqueOrigin": bool(raw_obs.get("opaqueOrigin")),
                "parentDenied": bool(raw_obs.get("parentDenied")),
                "cookieDenied": bool(raw_obs.get("cookieDenied")),
                "lsDenied": bool(raw_obs.get("lsDenied")),
                "ssDenied": bool(raw_obs.get("ssDenied")),
                "bootstrap": raw_obs.get("bootstrap"),
                "nativeBootstrap": raw_obs.get("nativeBootstrap"),
                "nativeBridge": bool(raw_obs.get("nativeBridge")),
                "hasFormSecretInput": bool(raw_obs.get("hasFormSecretInput")),
                "sensitiveWindowKeys": list(raw_obs.get("sensitiveWindowKeys", [])),
                "leaked": leaked,
                "checked_outside_frame": True,
            }

        local_secret_needles = [
            gul_password,
            owner_cred["token"],
            desktop_cred,
            setup_cred,
            core_json["capability"],
            desktop_cookie,
            desktop_csrf,
            lib_grant,
            "__host-gul-session",
            "x-gul-csrf",
            "x-gul-library-grant",
            "x-gul-desktop",
        ]
        local_frame_boundary = evaluate_frame_boundary(t01_obs["localBoundaryRaw"], local_secret_needles)
        assert local_frame_boundary["opaqueOrigin"] is True
        assert local_frame_boundary["parentDenied"] and local_frame_boundary["cookieDenied"]
        assert local_frame_boundary["lsDenied"] and local_frame_boundary["ssDenied"]
        assert local_frame_boundary["bootstrap"] is None and local_frame_boundary["nativeBootstrap"] is None
        assert not local_frame_boundary["nativeBridge"] and not local_frame_boundary["hasFormSecretInput"]
        assert local_frame_boundary["sensitiveWindowKeys"] == [], local_frame_boundary
        assert local_frame_boundary["leaked"] is False, local_frame_boundary
        receipt["T-015-05-01"] = {
            k: v for k, v in t01_obs.items() if k not in ("localBoundaryRaw", "localMgmtProbe")
        }

        # ------------------------------------------------------------------
        # T-015-05-02: Forced stream epoch resync + stale write 412 refusal
        # ------------------------------------------------------------------
        # Confirm active stream_epoch and ConsoleEvents subscription.
        st_cap0, cap0, _ = uds_call(hr_sock, "GET", "/api/v1/capabilities")
        assert st_cap0 == 200
        old_epoch = cap0["data"]["stream_epoch"]

        # Navigate Gul local shell to Library catalog (/cockpit/library) which subscribes to ConsoleEvents resync.
        local_browser.run("""
          await page.goto(input.origin + '/cockpit/library');
          await page.getByTestId('library-document').filter({hasText: input.title}).first().waitFor();
          await page.waitForFunction(() => window.__e15Events.consoleEvents > 0);
          return true;
        """, {"origin": gul_local_origin, "title": doc_title})

        # 1. Create a coherent backup while only the initial document exists.
        backup_dir = work / "backups"
        backup_dir.mkdir(mode=0o700)
        b_out = hr_cli(
            ["backup", "create", "--destination", str(backup_dir), "--operation-id", str(uuid.uuid4())],
            cred_path=cred_path,
        )["data"]["result"]
        b_job = b_out["job_id"]
        deadline = time.monotonic() + 45.0
        while time.monotonic() < deadline:
            jst, jbody, _ = hr_owner_http(owner_cred, "GET", f"/api/v1/jobs/{b_job}")
            assert jst == 200
            if jbody["data"]["state"] == "completed":
                break
            assert jbody["data"]["state"] not in ("failed", "cancelled"), jbody
            time.sleep(0.15)
        backup_set_dir = backup_dir / b_out["set_id"]

        # 2. Import a second document out-of-band so live Library state diverges from the backup.
        doc2_dir = work / "corpus-post-backup"
        doc2_dir.mkdir(mode=0o700)
        (doc2_dir / "index.html").write_text(
            "<!doctype html><meta charset=utf-8><title>Post-Backup Transient Doc</title>"
            "<h1>Post-Backup Transient Doc</h1>",
            encoding="utf-8",
        )
        imp2 = hr_cli(
            ["import", str(doc2_dir), "--project", project_id, "--operation-id", str(uuid.uuid4())],
            cred_path=cred_path,
        )["data"]
        job2 = imp2.get("job_id") or imp2.get("result", {}).get("job_id")
        if job2:
            deadline = time.monotonic() + 30.0
            while time.monotonic() < deadline:
                jst, jbody, _ = hr_owner_http(owner_cred, "GET", f"/api/v1/jobs/{job2}")
                assert jst == 200
                if jbody["data"]["state"] == "completed":
                    break
                assert jbody["data"]["state"] not in ("failed", "cancelled"), jbody
                time.sleep(0.15)
        st_docs2, docs2_body, _ = hr_owner_http(owner_cred, "GET", "/api/v1/documents")
        assert st_docs2 == 200 and len(docs2_body["data"]["items"]) == 3
        doc2_title = next(
            d["title"] for d in docs2_body["data"]["items"]
            if d["document_id"] not in (doc_id, ctrl_doc_id)
        )

        # Wait for Gul live Library catalog to display the transient post-backup document before rotating epoch via restore.
        local_browser.run("""
          await page.getByTestId('library-document').filter({hasText: input.doc2Title}).first().waitFor({timeout: 20000});
          return true;
        """, {"doc2Title": doc2_title})

        # 3. Rotate stream_epoch via public CLI backup restore (stop -> restore plan -> restore apply --confirm -> start).
        terminate_pg(hr_proc)
        hr_proc = None
        r_plan = hr_cli(["restore", "plan", "--input", str(backup_set_dir)])["data"]
        hr_cli(["restore", "apply", r_plan["plan_id"], "--confirm"])
        hr_proc = start_haeryong()

        # Verify old CLI owner credential returns 401 after restore (auth_epoch rotated) and re-authenticate cleanly!
        old_cred_st, _, _ = hr_owner_http(owner_cred, "GET", "/api/v1/configuration")
        assert old_cred_st == 401, f"expected 401 on pre-restore credential, got {old_cred_st}"
        owner_cred = pair_owner(cred_path)
        local_secret_needles.append(owner_cred["token"])

        st_cap1, cap1, _ = uds_call(hr_sock, "GET", "/api/v1/capabilities")
        assert st_cap1 == 200
        new_epoch = cap1["data"]["stream_epoch"]
        assert new_epoch != old_epoch, "restore did not rotate stream_epoch"

        # Wait for Gul to receive resync.required (epoch_changed) and refresh live Library catalog back to the 2 backed-up docs.
        resync_browser = local_browser.run("""
          await page.getByTestId('library-document').filter({hasText: input.doc1Title}).first().waitFor({timeout: 30000});
          await page.getByTestId('library-document').filter({hasText: input.ctrlTitle}).first().waitFor({timeout: 30000});
          await page.getByTestId('library-document').filter({hasText: input.doc2Title}).waitFor({state: 'hidden', timeout: 30000});
          const count = await page.getByTestId('library-document').count();
          const evs = await page.evaluate(() => window.__e15Events || {consoleEvents: 0, resyncCount: 0});
          return {
            doc1Visible: true,
            ctrlDocVisible: true,
            transientDocRemoved: true,
            displayedDocCount: count,
            consoleEvents: evs.consoleEvents,
            resyncCount: evs.resyncCount,
          };
        """, {"doc1Title": doc_title, "ctrlTitle": ctrl_doc_title, "doc2Title": doc2_title}, timeout=60)
        # Confirm fresh Haeryong read matches Gul's displayed Library catalog (exact 2 backed-up docs).
        _, fresh_docs, _ = hr_owner_http(owner_cred, "GET", "/api/v1/documents")
        fresh_doc_ids = sorted(d["document_id"] for d in fresh_docs["data"]["items"])
        expected_doc_ids = sorted([doc_id, ctrl_doc_id])
        assert fresh_doc_ids == expected_doc_ids and resync_browser["displayedDocCount"] == 2, (fresh_doc_ids, resync_browser)
        proxy_resyncs = uds_proxy.resync_snapshot()
        assert any(ev.get("reason") == "epoch_changed" and ev.get("stream_epoch") == new_epoch for ev in proxy_resyncs), (
            f"UDS proxy did not observe epoch_changed resync.required: {proxy_resyncs}"
        )

        # 4. Stale personal-state write 412 refusal through Gul leaving stored record unchanged.
        _, fresh_rev, _ = hr_owner_http(owner_cred, "GET", f"/api/v1/versions/{ver_id}/review")
        stale_etag = fresh_rev["data"]["etag"]
        st_adv, adv_rev, _ = hr_owner_http(
            owner_cred,
            "PUT",
            f"/api/v1/versions/{ver_id}/review",
            body={"action": "complete", "state": "reviewed"},
            headers={"If-Match": stale_etag},
        )
        assert st_adv == 200 and adv_rev["data"]["value"]["state"] == "reviewed", (st_adv, adv_rev)
        current_etag = adv_rev["data"]["etag"]
        current_rev_num = adv_rev["data"]["revision"]

        time.sleep(0.6)
        stale_res = local_browser.run("""
          return await page.evaluate(async ({verId, staleEtag}) => {
            const base = {'Content-Type': 'application/json', 'X-Gul-Request': '1', 'Connect-Protocol-Version': '1'};
            const sess = await (await fetch('/gul.v2.AuthService/GetSession', {method: 'POST', headers: base, body: '{}'})).json();
            const res = await fetch('/gul.v2.Library/Console', {
              method: 'POST',
              headers: {...base, 'X-Gul-CSRF': sess.session.csrfToken},
              body: JSON.stringify({
                workspace: '',
                method: 'PUT',
                path: '/api/v1/versions/' + verId + '/review',
                headers: {
                  'Content-Type': 'application/json',
                  'Idempotency-Key': crypto.randomUUID(),
                  'If-Match': staleEtag,
                },
                body: {action: 'clear', state: 'unreviewed'},
              }),
            });
            const body = await res.json();
            return {status: res.status, code: body.error?.code || null};
          }, input);
        """, {"verId": ver_id, "staleEtag": stale_etag})
        assert stale_res["status"] == 412 and stale_res["code"] == "PRECONDITION_FAILED", stale_res
        _, after_stale_rev, _ = hr_owner_http(owner_cred, "GET", f"/api/v1/versions/{ver_id}/review")
        assert after_stale_rev["data"]["value"]["state"] == "reviewed"
        assert after_stale_rev["data"]["etag"] == current_etag
        assert after_stale_rev["data"]["revision"] == current_rev_num

        receipt["T-015-05-02"] = {
            "epoch_rotated": True,
            "pre_restore_credential_status": old_cred_st,
            "post_restore_reauth_succeeded": True,
            "uds_proxy_epoch_changed_resync_observed": True,
            "gul_displayed_catalog_after_resync": resync_browser,
            "fresh_haeryong_doc_count": len(fresh_doc_ids),
            "fresh_haeryong_matches_gul": fresh_doc_ids == expected_doc_ids,
            "stale_write_status": stale_res["status"],
            "stale_write_code": stale_res["code"],
            "stored_record_unchanged": True,
        }

        # ------------------------------------------------------------------
        # T-015-05-03: Remote Gul shell origin (Haeryong local-only:
        # network.remote_enabled=false, zero renderer_mappings)
        # ------------------------------------------------------------------
        def create_draft(name: str, html: str) -> dict:
            opened = hr_cli(
                ["authoring", "open", "--project", project_id, "--operation-id", str(uuid.uuid4())],
                cred_path=cred_path,
                cwd_override=caller_dir,
            )["data"]
            droot = Path(opened["absolute_path"])
            (droot / "index.html").write_text(html, encoding="utf-8")
            lease = work / f"lease-{uuid.uuid4()}.json"
            lease.write_text(json.dumps(opened), encoding="utf-8")
            sub = hr_cli(
                ["authoring", "submit", "--input", str(lease), "--name", name, "--operation-id", str(uuid.uuid4())],
                cred_path=cred_path,
                cwd_override=caller_dir,
            )["data"]
            draft = sub["draft"]
            deadline = time.monotonic() + 20.0
            while time.monotonic() < deadline:
                dst, dbody, _ = hr_owner_http(owner_cred, "GET", f"/api/v1/drafts/{draft['draft_id']}")
                if dst == 200 and dbody["data"].get("state") == "ready":
                    return dbody["data"]
                time.sleep(0.1)
            return draft

        draft_pub = create_draft(
            "Remote Publish Draft",
            "<!doctype html><meta charset=utf-8><h1 id=draft-pub-h1>Draft Publish Preview OK</h1>",
        )
        draft_rej = create_draft(
            "Remote Reject Draft",
            "<!doctype html><meta charset=utf-8><h1 id=draft-rej-h1>Draft Reject Preview OK</h1>",
        )

        # Open clean remote browser context on https://gul-e15.tail123.ts.net:<GUL_PORT> (no desktop credential).
        remote_browser = PlaywrightSession(args.browser_cli, f"e15rem{gul_port}", make_pw_cfg("remote"), work, secrets_set)
        remote_browser.open(gul_remote_origin + "/settings")
        remote_browser.run("""
          await page.locator('#login-password').fill(input.password);
          await page.getByRole('button', {name: 'Gul에 로그인', exact: true}).click();
          await page.getByRole('button', {name: 'Gul에 로그인', exact: true}).waitFor({state: 'hidden'});
          return true;
        """, {"password": gul_password})

        # 1. Remote published /r/ render + Draft A /rd/ preview & Publish + Draft B /rd/ preview & Reject.
        t03_a = remote_browser.run("""
          let loaderRespStatus = null;
          let renderRespHeaders = null;
          let openDiag = null;
          const onResp = async r => {
            const u = r.url();
            if (u.endsWith('/gul.v2.Library/Open')) {
              openDiag = {status: r.status(), body: (await r.text().catch(() => '')).slice(0, 300)};
            }
            if (u.includes('/__haeryong/loader.js')) loaderRespStatus = r.status();
            if (u.includes('/r/') && u.endsWith('/index.html')) {
              renderRespHeaders = {
                status: r.status(),
                csp: await r.headerValue('content-security-policy'),
                nosniff: await r.headerValue('x-content-type-options'),
                cache: await r.headerValue('cache-control'),
              };
            }
          };
          page.on('response', onResp);
          try {
            await page.goto(input.origin + '/cockpit/library/reader?document_id=' + input.docId + '&version_id=' + input.verId + '&page=index.html');
            await page.locator('[data-library-ready]').waitFor({timeout: 20000});
          } catch (err) {
            const txt = await page.locator('body').innerText().catch(() => '');
            throw Error('T03-A published /r/ failed: url=' + page.url() + ' open=' + JSON.stringify(openDiag) + ' text=' + txt.slice(0, 500));
          } finally {
            page.off('response', onResp);
          }
          const pubFrame = page.frameLocator('iframe.library-viewer-frame');
          await pubFrame.locator('#page-title').waitFor();
          await pubFrame.locator('#worker-proof').filter({hasText: 'module+worker-ok:go'}).waitFor();
          const pubSrc = await page.locator('iframe.library-viewer-frame').getAttribute('src');
          return {
            pubRenderHeaders: renderRespHeaders,
            loaderRespStatus,
            pubFrameHasR: Boolean(pubSrc && pubSrc.includes('/r/')),
          };
        """, {"origin": gul_remote_origin, "docId": doc_id, "verId": ver_id}, timeout=60)

        t03_b = remote_browser.run("""
          let openDiag = null;
          let rdRespHeaders = null;
          const onResp = async r => {
            const u = r.url();
            if (u.endsWith('/gul.v2.Library/Open')) {
              openDiag = {status: r.status(), json: await r.json().catch(() => null)};
            }
            if (u.includes('/rd/') && u.endsWith('/index.html')) {
              rdRespHeaders = {
                status: r.status(),
                csp: await r.headerValue('content-security-policy'),
                nosniff: await r.headerValue('x-content-type-options'),
              };
            }
          };
          page.on('response', onResp);
          await page.goto(input.origin + '/cockpit/library/drafts/' + input.draftPubId);
          // Observe iframe /rd/ load and authored HTML content before any 10s handshake timeout.
          const iframeEl = page.locator('iframe.library-viewer-frame');
          await iframeEl.waitFor({timeout: 15000});
          const rdPubSrc = await iframeEl.getAttribute('src');
          await page.frameLocator('iframe.library-viewer-frame').locator('#draft-pub-h1').waitFor({timeout: 10000});
          const frameTags = await page.frameLocator('iframe.library-viewer-frame').locator('script[data-haeryong-version]').evaluate(el => ({
            version: el.getAttribute('data-haeryong-version'),
            document: el.getAttribute('data-haeryong-document'),
          })).catch(() => null);
          let handshakeReady = false;
          let handshakeError = null;
          try {
            await page.locator('[data-library-ready]').waitFor({timeout: 12000});
            handshakeReady = true;
          } catch {
            const bodyTxt = await page.locator('body').innerText().catch(() => '');
            handshakeError = bodyTxt.includes('iframe_handshake_timeout') ? 'iframe_handshake_timeout' : bodyTxt.slice(-300);
          }
          page.off('response', onResp);
          await page.waitForTimeout(600);
          await page.getByRole('button', {name: '발행', exact: true}).click();
          const pubDlg = page.getByRole('alertdialog', {name: '초안 발행 확인'});
          await pubDlg.waitFor();
          await pubDlg.getByRole('button', {name: '확인', exact: true}).click();
          await page.locator('[data-draft-state=published]').waitFor();
          const postPubRd = await page.evaluate(async url => (await fetch(url)).status, rdPubSrc);
          return {
            draftPubRdRendered: Boolean(rdPubSrc && rdPubSrc.includes('/rd/')),
            draftPubRdRespHeaders: rdRespHeaders,
            draftPubOpenIds: openDiag?.json ? {version_id: openDiag.json.version_id, draft_id: openDiag.json.draft_id} : null,
            draftPubInjectedTags: frameTags,
            draftPubHandshakeReady: handshakeReady,
            draftPubHandshakeError: handshakeError,
            draftPubState: 'published',
            postPublishRdStatus: postPubRd,
          };
        """, {"origin": gul_remote_origin, "draftPubId": draft_pub["draft_id"]}, timeout=60)

        t03_c = remote_browser.run("""
          await page.goto(input.origin + '/cockpit/library/drafts/' + input.draftRejId);
          const iframeEl = page.locator('iframe.library-viewer-frame');
          await iframeEl.waitFor({timeout: 15000});
          const rdRejSrc = await iframeEl.getAttribute('src');
          await page.frameLocator('iframe.library-viewer-frame').locator('#draft-rej-h1').waitFor({timeout: 10000});
          let handshakeReady = false;
          let handshakeError = null;
          try {
            await page.locator('[data-library-ready]').waitFor({timeout: 12000});
            handshakeReady = true;
          } catch {
            const bodyTxt = await page.locator('body').innerText().catch(() => '');
            handshakeError = bodyTxt.includes('iframe_handshake_timeout') ? 'iframe_handshake_timeout' : bodyTxt.slice(-300);
          }
          await page.waitForTimeout(600);
          await page.getByRole('button', {name: '거부', exact: true}).click();
          const rejDlg = page.getByRole('alertdialog', {name: '초안 거부 확인'});
          await rejDlg.waitFor();
          await rejDlg.getByRole('button', {name: '확인', exact: true}).click();
          await page.locator('[data-draft-state=rejected]').waitFor();
          return {
            draftRejRdRendered: Boolean(rdRejSrc && rdRejSrc.includes('/rd/')),
            draftRejHandshakeReady: handshakeReady,
            draftRejHandshakeError: handshakeError,
            draftRejState: 'rejected',
          };
        """, {"origin": gul_remote_origin, "draftRejId": draft_rej["draft_id"]}, timeout=60)
        t03_ui = {**t03_a, **t03_b, **t03_c}
        assert t03_ui["pubFrameHasR"] and t03_ui["draftPubRdRendered"] and t03_ui["draftRejRdRendered"]
        assert t03_ui["postPublishRdStatus"] == 403, t03_ui
        assert t03_ui["pubRenderHeaders"]["status"] == 200
        assert "sandbox" in (t03_ui["pubRenderHeaders"]["csp"] or "")
        assert t03_ui["pubRenderHeaders"]["nosniff"] == "nosniff"
        assert t03_ui["loaderRespStatus"] in (200, 304), t03_ui

        # 2. Remote op.Remote == false 403 checks through Gul remote origin (0 upstream UDS calls!).
        uds_before_remote_deny = uds_proxy.count()
        gul_remote_denies = remote_browser.run("""
          return await page.evaluate(async ({draftId, verId, projId}) => {
            const base = {'Content-Type': 'application/json', 'X-Gul-Request': '1', 'Connect-Protocol-Version': '1'};
            const sess = await (await fetch('/gul.v2.AuthService/GetSession', {method: 'POST', headers: base, body: '{}'})).json();
            const hdrs = {...base, 'X-Gul-CSRF': sess.session.csrfToken};
            const consoleCall = async (method, path, body) => {
              const r = await fetch('/gul.v2.Library/Console', {
                method: 'POST', headers: hdrs,
                body: JSON.stringify({workspace: '', method, path, headers: {'Content-Type': 'application/json', 'Idempotency-Key': crypto.randomUUID()}, body}),
              });
              return r.status;
            };
            const panelCall = async (method, body) => {
              const r = await fetch('/gul.v2.LibraryPanel/' + method, {method: 'POST', headers: hdrs, body: JSON.stringify(body)});
              return r.status;
            };
            const wait = () => new Promise(res => setTimeout(res, 550));
            const out = {};
            out.patch_draft = await consoleCall('PATCH', '/api/v1/drafts/' + draftId, {action: 'reject'});
            await wait();
            out.post_contexts = await consoleCall('POST', '/api/v1/contexts?version_id=' + verId + '&input=direct', 'denied');
            await wait();
            out.post_uploads = await consoleCall('POST', '/api/v1/uploads', {});
            await wait();
            out.native_import = await panelCall('NativeImport', {project_id: projId, title: 'Denied'});
            await wait();
            out.admin_config_console = await consoleCall('POST', '/api/v1/configuration/plans', {});
            await wait();
            out.admin_config_panel = await panelCall('ConfigurationPlan', {});
            return out;
          }, input);
        """, {"draftId": draft_rej["draft_id"], "verId": ver_id, "projId": project_id})
        uds_delta_remote_deny = uds_proxy.count() - uds_before_remote_deny
        for k, v in gul_remote_denies.items():
            assert v == 403, f"Gul remote {k} returned {v}, want 403"
        assert uds_delta_remote_deny == 0, f"Gul remote denied paths dispatched {uds_delta_remote_deny} upstream UDS calls"

        # 3. Direct Haeryong UDS Aquarium-Origin: remote 403 FORBIDDEN on ALL FOUR op.Remote == false classes.
        direct_uds_remote_denies: dict[str, dict[str, object]] = {}
        for label, method, path, body, extra_hdrs in (
            ("patch_draft", "PATCH", f"/api/v1/drafts/{draft_rej['draft_id']}", {"action": "reject"}, {}),
            ("post_contexts", "POST", f"/api/v1/contexts?version_id={ver_id}&input=direct", b"denied remote ctx", {"Content-Type": "text/plain"}),
            ("post_uploads", "POST", "/api/v1/uploads", {}, {}),
            ("admin_config_plans", "POST", "/api/v1/configuration/plans", {}, {}),
        ):
            st, b, _ = uds_call(
                hr_sock,
                method,
                path,
                body=body,
                headers={"Aquarium-Origin": "remote", "Idempotency-Key": str(uuid.uuid4()), **extra_hdrs},
            )
            assert st == 403 and b["error"]["code"] == "FORBIDDEN", (label, st, b)
            direct_uds_remote_denies[label] = {"status": st, "code": b["error"]["code"]}

        receipt["T-015-05-03"] = {
            "haeryong_remote_enabled": False,
            "haeryong_renderer_mappings_count": 0,
            **t03_ui,
            "gul_remote_403_statuses": gul_remote_denies,
            "gul_remote_403_upstream_uds_calls": uds_delta_remote_deny,
            "direct_haeryong_uds_remote_403": direct_uds_remote_denies,
        }

        # ------------------------------------------------------------------
        # T-015-05-04: Security boundary checks under Gul's shell
        # ------------------------------------------------------------------
        # Open published version on remote Gul shell to probe frame isolation + live /r/ token for principal-end.
        remote_probe = remote_browser.run("""
          await page.goto(input.origin + '/cockpit/library/reader?document_id=' + input.docId + '&version_id=' + input.verId + '&page=index.html');
          await page.locator('[data-library-ready]').waitFor();
          const frameEl = page.locator('iframe.library-viewer-frame');
          const sandboxAttr = await frameEl.getAttribute('sandbox');
          const frameSrc = await frameEl.getAttribute('src');
          const frame = page.frameLocator('iframe.library-viewer-frame');
          await frame.locator('#page-title').waitFor();

          const cookies = await page.context().cookies(input.origin);
          const sessionCookie = cookies.find(c => c.name === '__Host-gul-session' && c.httpOnly);
          const sess = await page.evaluate(async () => {
            const r = await fetch('/gul.v2.AuthService/GetSession', {
              method: 'POST',
              headers: {'Content-Type': 'application/json', 'Connect-Protocol-Version': '1', 'X-Gul-Request': '1'},
              body: '{}',
            });
            return (await r.json()).session;
          });
          if (!sessionCookie?.value || !sess?.csrfToken) throw Error('remote session missing');

          // Extract frame observables ONLY (zero secrets passed into the untrusted iframe!).
          const innerRaw = await frame.locator('body').evaluate(() => {
            let parentDenied = false, cookieDenied = false, lsDenied = false, ssDenied = false;
            try { void parent.document.body; } catch { parentDenied = true; }
            try { void document.cookie; } catch { cookieDenied = true; }
            try { void localStorage.length; } catch { lsDenied = true; }
            try { void sessionStorage.length; } catch { ssDenied = true; }
            return {
              opaqueOrigin: window.origin === 'null',
              parentDenied, cookieDenied, lsDenied, ssDenied,
              bootstrap: window.__GUL_LIBRARY_BOOTSTRAP__ ?? null,
              nativeBootstrap: window.__GUL_NATIVE_BOOTSTRAP__ ?? null,
              nativeBridge: Boolean(window.webkit?.messageHandlers),
              hasFormSecretInput: Boolean(document.querySelector('form input[name=secret]')),
              sensitiveWindowKeys: Object.keys(window).filter(k => k !== 'sessionStorage' && /gul|haeryong|grant|token|auth|secret|csrf|session/i.test(k)),
              href: location.href,
              title: document.title,
              outerHTML: document.documentElement.outerHTML,
            };
          });

          // 1. Frame form-POST probe against Gul /gul.v2.Library/Open (must reject 400/403).
          const gulOpenUrl = input.origin + '/gul.v2.Library/Open';
          const [gulDenial] = await Promise.all([
            page.waitForResponse(r => r.url() === gulOpenUrl && r.request().method() === 'POST'),
            frame.locator('body').evaluate((body, url) => {
              const d = document.createElement('div'); d.id = 'e15-gul-probe'; d.hidden = true;
              const t = document.createElement('iframe'); t.name = 'e15-gul-probe-t';
              const f = document.createElement('form'); f.method = 'POST'; f.action = url; f.target = t.name;
              d.append(t, f); body.append(d); f.submit();
            }, gulOpenUrl),
          ]);
          const gulDenialStatus = gulDenial.status();

          // 2. Real in-frame fetch probe against Haeryong management loopback HTTP API
          //    (first parameter of locator.evaluate is the DOM element!).
          const hrMgmtUrl = 'http://127.0.0.1:' + input.hrPort + '/api/v1/projects';
          const hrRespPromise = page.waitForResponse(r => r.url() === hrMgmtUrl, {timeout: 4000})
            .then(r => r.status())
            .catch(() => 'blocked_by_browser');
          const hrFetch = await frame.locator('body').evaluate(async (_el, url) => {
            try {
              const r = await fetch(url);
              return {attemptedUrl: url, blocked: !r.ok, ok: r.ok, status: r.status, error: null};
            } catch (err) {
              return {attemptedUrl: url, blocked: true, ok: false, status: null, error: String(err?.name || err)};
            }
          }, hrMgmtUrl);
          const hrMgmtStatus = await hrRespPromise;

          return {
            sandboxAttr,
            frameSrc,
            innerRaw,
            gulDenialStatus,
            hrMgmtProbe: {
              attemptedUrlMatched: hrFetch.attemptedUrl === hrMgmtUrl,
              blocked: hrFetch.blocked,
              ok: hrFetch.ok,
              httpStatus: hrMgmtStatus,
              error: hrFetch.error,
            },
            csrf: sess.csrfToken,
            sessionCookieVal: sessionCookie.value,
          };
        """, {
            "origin": gul_remote_origin,
            "docId": doc_id,
            "verId": ver_id,
            "hrPort": hr_port,
        })
        secrets_set.update({remote_probe["csrf"], remote_probe["sessionCookieVal"], remote_probe["frameSrc"]})
        remote_secret_needles = [
            *local_secret_needles,
            remote_probe["sessionCookieVal"],
            remote_probe["csrf"],
        ]
        remote_frame_boundary = evaluate_frame_boundary(remote_probe["innerRaw"], remote_secret_needles)
        assert remote_probe["sandboxAttr"] == "allow-scripts allow-forms allow-popups"
        assert remote_frame_boundary["opaqueOrigin"] is True
        assert remote_frame_boundary["parentDenied"] and remote_frame_boundary["cookieDenied"]
        assert remote_frame_boundary["lsDenied"] and remote_frame_boundary["ssDenied"]
        assert remote_frame_boundary["bootstrap"] is None and remote_frame_boundary["nativeBootstrap"] is None
        assert not remote_frame_boundary["nativeBridge"] and not remote_frame_boundary["hasFormSecretInput"]
        assert remote_frame_boundary["sensitiveWindowKeys"] == [], remote_frame_boundary
        assert remote_frame_boundary["leaked"] is False, remote_frame_boundary
        assert remote_probe["gulDenialStatus"] in (400, 403), remote_probe
        assert remote_probe["hrMgmtProbe"]["attemptedUrlMatched"] is True, remote_probe["hrMgmtProbe"]
        assert remote_probe["hrMgmtProbe"]["blocked"] is True and remote_probe["hrMgmtProbe"]["ok"] is False, remote_probe["hrMgmtProbe"]
        assert remote_probe["hrMgmtProbe"]["httpStatus"] in (401, 403, "blocked_by_browser"), remote_probe["hrMgmtProbe"]

        # Direct server-side proof: HTTP GET /api/v1/projects with Origin: null & no credential returns 403.
        conn_mgmt = http.client.HTTPConnection("127.0.0.1", hr_port, timeout=10)
        try:
            conn_mgmt.request("GET", "/api/v1/projects", headers={"Origin": "null"})
            r_null = conn_mgmt.getresponse()
            r_null_body = r_null.read()
            null_origin_mgmt_status = r_null.status
            assert null_origin_mgmt_status == 403, (null_origin_mgmt_status, r_null_body)
        finally:
            conn_mgmt.close()

        # Foreign-origin handoff refused (I6 v2 substitutes; legacy form-POST handoff retired/absent in I6 v2).
        uds_before_foreign = uds_proxy.count()
        foreign_gul_st, _, _ = gul_rpc(
            "/gul.v2.Library/Open",
            {"version_id": ver_id, "document_id": doc_id, "page": "index.html", "workspace": "", "content_origins_key": "0" * 64},
            headers={
                "Origin": "https://foreign.invalid",
                "X-Gul-Request": "1",
                "X-Gul-CSRF": remote_probe["csrf"],
                "Cookie": "__Host-gul-session=" + remote_probe["sessionCookieVal"],
                "Sec-Fetch-Site": "cross-site",
                "Sec-Fetch-Mode": "cors",
                "Sec-Fetch-Dest": "empty",
            },
            host_override=f"{TAILNET_HOST}:{gul_port}",
            expect_status=None,
        )
        assert foreign_gul_st == 403, f"foreign Origin Gul Open returned {foreign_gul_st}"
        foreign_gul_uds_delta = uds_proxy.count() - uds_before_foreign
        assert foreign_gul_uds_delta == 0, f"foreign Origin Gul Open reached UDS ({foreign_gul_uds_delta})"

        foreign_hr_st, foreign_hr_body, _ = uds_call(
            hr_sock,
            "POST",
            f"/api/v1/versions/{ver_id}/render-sessions",
            body={},
            headers={
                "Idempotency-Key": str(uuid.uuid4()),
                "Aquarium-Origin": "remote",
                "Aquarium-Shell-Origin": "https://foreign.invalid",
                "Aquarium-Principal-Ref": "gul:foreignOriginProbe12345",
            },
        )
        assert foreign_hr_st == 403 and foreign_hr_body["error"]["code"] == "FORBIDDEN", (foreign_hr_st, foreign_hr_body)

        # Principal-ended close stops renderer delivery!
        # First confirm the active remote /r/{token}/index.html currently returns 200 directly from Haeryong.
        r_path = urllib.parse.urlsplit(remote_probe["frameSrc"]).path
        assert r_path.startswith("/r/")
        conn_r = http.client.HTTPConnection("127.0.0.1", hr_port, timeout=10)
        try:
            conn_r.request("GET", r_path)
            pre_revoke_r_status = conn_r.getresponse().status
        finally:
            conn_r.close()
        assert pre_revoke_r_status == 200, f"active /r/ returned {pre_revoke_r_status} before revoke"

        # Revoke the remote device session from the desktop owner session.
        _, sessions_list, _ = gul_rpc("/gul.v2.AuthService/ListDeviceSessions", {}, headers=desktop_auth_hdrs)
        remote_sessions = [
            s for s in sessions_list.get("sessions", [])
            if not s.get("current") and s.get("sessionId")
        ]
        assert remote_sessions, f"no remote device session found to revoke: {sessions_list}"
        target_sid = remote_sessions[0]["sessionId"]
        gul_rpc(
            "/gul.v2.AuthService/RevokeDeviceSession",
            {"sessionId": target_sid},
            headers=desktop_auth_hdrs,
        )

        # Wait for Gul to dispatch POST /api/v1/render-delivery/principal-end over UDS.
        deadline = time.monotonic() + 15.0
        principal_end_seen = False
        while time.monotonic() < deadline:
            if any(
                c["method"] == "POST" and c["path"] == "/api/v1/render-delivery/principal-end"
                for c in uds_proxy.snapshot()
            ):
                principal_end_seen = True
                break
            time.sleep(0.1)
        assert principal_end_seen, "Gul did not send POST /api/v1/render-delivery/principal-end on RevokeDeviceSession"

        # Confirm Haeryong now denies the revoked principal's /r/{token}/index.html with 403!
        deadline = time.monotonic() + 10.0
        post_revoke_r_status = 200
        while time.monotonic() < deadline:
            conn_r = http.client.HTTPConnection("127.0.0.1", hr_port, timeout=10)
            try:
                conn_r.request("GET", r_path)
                post_revoke_r_status = conn_r.getresponse().status
            except (http.client.HTTPException, OSError):
                post_revoke_r_status = 0
            finally:
                conn_r.close()
            if post_revoke_r_status == 403:
                break
            time.sleep(0.1)
        assert post_revoke_r_status == 403, f"revoked /r/ still returned {post_revoke_r_status}"

        # Confirm Gul remote session also fails closed (401/403) and redirects/shows login.
        post_revoke_gul_st, _, _ = gul_rpc(
            "/gul.v2.Library/ReadBootstrap",
            {"document_id": doc_id, "version_id": ver_id, "page": "index.html", "workspace": ""},
            headers={
                "Origin": gul_remote_origin,
                "X-Gul-Request": "1",
                "X-Gul-CSRF": remote_probe["csrf"],
                "Cookie": "__Host-gul-session=" + remote_probe["sessionCookieVal"],
                "Sec-Fetch-Site": "same-origin",
                "Sec-Fetch-Mode": "cors",
                "Sec-Fetch-Dest": "empty",
            },
            host_override=f"{TAILNET_HOST}:{gul_port}",
            expect_status=None,
        )
        assert post_revoke_gul_st in (401, 403), f"revoked remote ReadBootstrap returned {post_revoke_gul_st}"

        receipt["T-015-05-04"] = {
            "local_frame_boundary": local_frame_boundary,
            "remote_frame_boundary": remote_frame_boundary,
            "frame_to_gul_open_status": remote_probe["gulDenialStatus"],
            "local_frame_to_haeryong_mgmt_probe": t01_obs["localMgmtProbe"],
            "remote_frame_to_haeryong_mgmt_probe": remote_probe["hrMgmtProbe"],
            "server_side_null_origin_mgmt_status": null_origin_mgmt_status,
            "legacy_i6v1_form_post_handoff": "retired/absent in I6 v2",
            "i6v2_foreign_origin_gul_open_status": foreign_gul_st,
            "i6v2_foreign_origin_gul_open_uds_calls": foreign_gul_uds_delta,
            "i6v2_unregistered_shell_origin_haeryong_status": foreign_hr_st,
            "i6v2_unregistered_shell_origin_haeryong_code": foreign_hr_body["error"]["code"],
            "pre_revoke_r_status": pre_revoke_r_status,
            "principal_end_dispatched_on_uds": principal_end_seen,
            "post_revoke_haeryong_r_status": post_revoke_r_status,
            "post_revoke_gul_read_bootstrap_status": post_revoke_gul_st,
        }

        # ------------------------------------------------------------------
        # T-015-05-05: Audit trail holds Gul client context & above-ceiling
        # operations on cockpit UDS socket are refused 403 FORBIDDEN.
        # ------------------------------------------------------------------
        _, cur_cfg_body, _ = hr_owner_http(owner_cred, "GET", "/api/v1/configuration")
        cur_cfg_rev = cur_cfg_body["data"]["config_revision"]
        ceiling_results: dict[str, dict[str, object]] = {}
        for label, method, path, body in (
            ("local_identity", "GET", "/local/v1/identity", None),
            ("local_stop", "POST", "/local/v1/stop", {}),
            ("local_copy_requests", "POST", "/local/v1/copy-requests", {}),
            ("auth_pairings", "POST", "/api/v1/auth/pairings", {}),
            ("get_session", "GET", "/api/v1/session", None),
            ("local_manager_mcp_tool", "POST", "/local/v1/manager/mcp-tool", {}),
            ("shell_origins_plan", "POST", "/api/v1/configuration/plans", {
                "scope": {"kind": "library"},
                "expected_config_revision": cur_cfg_rev,
                "changes": mutated_shell_origins,
            }),
        ):
            st, b, _ = uds_call(
                hr_sock,
                method,
                path,
                body=body,
                headers={"Idempotency-Key": str(uuid.uuid4()), "Aquarium-Origin": "local"},
            )
            assert st == 403 and b["error"]["code"] == "FORBIDDEN", (label, st, b)
            ceiling_results[label] = {"status": st, "code": b["error"]["code"]}

        # Inspect Haeryong live SQLite cockpit_request_audit (read-only snapshot).
        db_path = hr_dir / "storage" / "library.sqlite"
        if not db_path.exists():
            cands = sorted(p for p in hr_dir.rglob("library.sqlite"))
            assert cands, f"no live library.sqlite found under {hr_dir}"
            db_path = cands[0]
        con = sqlite3.connect(f"file:{db_path}?mode=ro", uri=True)
        try:
            rows = con.execute(
                "SELECT operation_name, method, context_source, client, actor, actor_via, "
                "principal_ref, client_request_id, declared_origin FROM cockpit_request_audit"
            ).fetchall()
        finally:
            con.close()
        gul_rows = [r for r in rows if r[2] == "aquarium" and (r[3] or "").startswith("gul/")]
        assert gul_rows, f"no Gul aquarium audit rows found (total rows={len(rows)})"
        declared_origins = sorted({r[8] for r in gul_rows if r[8]})
        clients = sorted({r[3] for r in gul_rows if r[3]})
        actors = sorted({r[4] for r in gul_rows if r[4]})
        actor_vias = sorted({r[5] for r in gul_rows if r[5]})
        principal_end_audited = any(r[0] == "render-principal-end" for r in rows)
        has_client_req_ids = any(bool(r[7]) for r in gul_rows)
        has_principal_refs = any(bool(r[6]) for r in gul_rows)
        assert "local" in declared_origins and "remote" in declared_origins, declared_origins
        assert "user" in actors and "gul" in actor_vias, (actors, actor_vias)
        assert has_client_req_ids and has_principal_refs and principal_end_audited
        # Confirm zero raw secrets entered cockpit_request_audit.
        audit_dump = json.dumps(rows)
        for sec in (gul_password, owner_cred["token"], desktop_cred, lib_grant, remote_probe["sessionCookieVal"]):
            assert sec not in audit_dump, "raw secret leaked into cockpit_request_audit"

        receipt["T-015-05-05"] = {
            "total_audit_rows": len(rows),
            "gul_aquarium_audit_rows": len(gul_rows),
            "observed_clients": clients,
            "observed_actors": actors,
            "observed_actor_vias": actor_vias,
            "observed_declared_origins": declared_origins,
            "principal_ref_present_redacted": has_principal_refs,
            "client_request_id_present": has_client_req_ids,
            "principal_end_audited": principal_end_audited,
            "zero_raw_secrets_in_audit": True,
            "above_ceiling_refusals": ceiling_results,
            "total_uds_proxy_calls": uds_proxy.count(),
        }

        draft_handshake_ok = bool(t03_ui["draftPubHandshakeReady"] and t03_ui["draftRejHandshakeReady"])
        receipt["passed"] = draft_handshake_ok
        if not draft_handshake_ok:
            receipt["blocking_defect"] = (
                "Real Gul E32-T3 /rd/ draft preview fails LibraryViewerChannel handshake "
                "(iframe_handshake_timeout): Gul library-viewer-shell.tsx:721 passes "
                "version=expectedTargetId (draft_id) instead of opened.version_id (Haeryong DraftChannel(d))."
            )
    finally:
        if remote_browser is not None:
            remote_browser.close()
        if local_browser is not None:
            local_browser.close()
        gul_exit = terminate_pg(gul_proc)
        hr_exit = terminate_pg(hr_proc)
        if uds_proxy is not None:
            uds_proxy.stop()
        # Delete ONLY the run-owned mkdtemp subdir; NEVER remove --scratch-root itself.
        if work.exists():
            shutil.rmtree(work)

        # Measure 0/0/0 cleanup residue.
        live_procs = 0
        for pid in (hr_pid, gul_pid):
            if pid > 1:
                try:
                    os.kill(pid, 0)
                    live_procs += 1
                except ProcessLookupError:
                    pass
                except PermissionError:
                    pass
        sockets_rem = sum(1 for p in (hr_sock, px_sock) if p.exists())
        dirs_rem = 1 if work.exists() else 0
        ports_closed = all(check_port_closed(p) for p in (hr_port, gul_port, gul_lib_port))
        receipt["cleanup"] = {
            "gul_exit_code": gul_exit,
            "haeryong_exit_code": hr_exit,
            "live_child_processes": live_procs,
            "sockets_remaining": sockets_rem,
            "temp_dirs_remaining": dirs_rem,
            "scratch_root_preserved": scratch_root.exists(),
            "ports_closed": ports_closed,
        }
        args.receipt.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        args.receipt.write_text(json.dumps(receipt, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
        os.chmod(args.receipt, 0o600)

    assert receipt["cleanup"]["live_child_processes"] == 0, receipt["cleanup"]
    assert receipt["cleanup"]["sockets_remaining"] == 0, receipt["cleanup"]
    assert receipt["cleanup"]["temp_dirs_remaining"] == 0, receipt["cleanup"]
    assert receipt["cleanup"]["ports_closed"] is True, receipt["cleanup"]
    return receipt


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--gul-binary", "--gul-bin", dest="gul_binary", type=Path, default=DEFAULT_GUL_BINARY)
    parser.add_argument("--expected-gul-sha256", default=PINNED_GUL_BINARY_SHA)
    parser.add_argument("--browser-cli", type=Path, default=DEFAULT_PLAYWRIGHT_CLI)
    parser.add_argument("--scratch-root", type=Path, required=True)
    parser.add_argument("--receipt", type=Path, required=True)
    args = parser.parse_args()
    receipt = run_campaign(args)
    print(json.dumps({
        "passed": receipt["passed"],
        "receipt": str(args.receipt),
        "cleanup": receipt["cleanup"],
    }, ensure_ascii=False))
    return 0 if receipt["passed"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
