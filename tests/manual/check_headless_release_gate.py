#!/usr/bin/env python3
"""Opt-in real-Gul + 3-predecessor headless release qualification driver (TASK-015-04).

Executes and records verifiable JSON receipts for all four TASK-015-04
qualification pillars against the headless Haeryong candidate binary and the
adopted real Gul E32-T3 release (`5624be70`):

  - T-015-04-01 (3-Predecessor Populated Profile Migration — v0.1.0 + Gate K10):
      Populates an isolated profile under ALL THREE predecessor binaries:
        1. Tagged `v0.1.0` (`4677c3e0`, schema rev 29 -> 36)
        2. `k10-haeryong-epic018` (`330c696c` / `431e5bab`, schema rev 31 -> 36)
        3. `haeryong-epic012` (`090b78e6`, schema rev 35 -> 36)
      Seeds multi-page multi-version documents (v1 + v2 with imported evidence),
      control document, Review + multi-step history, Revisit, anchored Note +
      edit history + captured context bytes, durable jobs + ALL operation
      receipts, approved project/source + retained source snapshot, confirmed
      finite retention policy (`auto_purge_enabled: true`), legacy browser-paired
      sessions, and a coherent host-local predecessor backup; upgrades each
      profile in-place on the headless candidate (schema rev 36) and performs a
      full record-by-record comparison across every document, every version,
      every file path+SHA-256, full Review & Note histories, Revisit, all
      seeded operation receipts, full job records, approved source metadata +
      retained snapshot bytes, and retention confirmation.
  - T-015-04-02 (Real Gul-Only Owner Walkthrough on Migrated `haeryong-epic012`):
      Attaches unmodified Gul `5624be70` (via root locator -> `<data-dir>/cockpit/api.sock`)
      to the migrated `haeryong-epic012` profile and drives real headless Chrome
      via `playwright-cli` while asserting ZERO Haeryong-served HTML shell pages:
      Library listing, opaque-sandbox multi-page Reader (ES module + Blob Worker
      + nested iframe + second-page navigation), Search (positive match + control
      exclusion), Review transition, Revisit toggle, anchored Note save,
      single-file attachment download (`/gul.v2.Cockpit/Download`), honest
      runtime+source proof of Gul `serve` non-AppKit import absence (plus CLI
      local import reflection), remote Draft Preview (`/rd/`), Publish, Reject,
      and `op.Remote == false` 403 refusal (0 upstream UDS calls), EPIC-012 Wiki
      Manager local visibility & remote block, Retention Settings visibility,
      and Lifecycle Trash with Haeryong impact plan + explicit Gul step-up.
  - T-015-04-03 (Service-Side Set + Backup, Export, Protected Restore with
      Invalidation & Gul Re-Access):
      Exercises `haeryong auth connect`, CLI query/search/review/revisit/sources
      status (field assertions)/evidence show/assessments list/retention/lifecycle
      (`archive` + `restore`), owned skill (`use-haeryong` v1.4.1 SHA-256 parity),
      scoped workflow grants, local authoring (`open`/`submit`/`drafts replace`/
      `publish`), coherent rev-36 backup + verify, portable directory & ZIP
      export + verify, and protected offline restore proving epoch rotation,
      active `/r/` & CLI bearer invalidation, UDS SSE `resync.required`, CLI
      recovery via `haeryong auth connect new`, and clean Gul re-access.
  - T-015-04-04 (Required Faults under Live Real Gul `5624be70`):
      (a) Stops Haeryong daemon while Gul's Library page is ALREADY OPEN (no
      navigation/reload) -> waits for Gul's 5s health poll to transition the
      already-open page to `unavailable` with `staleDocCount: 0` -> restarts
      Haeryong + mutates library via CLI -> recovers in Gul and proves exact
      set equality of ALL displayed document IDs and titles against a fresh
      Haeryong API read.
      (b) Old client requests removed routes: `/`, `/documents`, `/assets/index.js`
      -> typed JSON 404 (`trusted_ui_retired`, never HTML); `/api/v1/auth/pairings`
      -> typed JSON 404 (`browser_pairing_retired`); `/local/v1/pairings` ->
      typed JSON 404 (`NOT_FOUND`); former Companion origin (`http://127.0.0.1:9271`)
      and `Haeryong-Companion-Origin` header -> typed 403 (`ORIGIN_REJECTED` / `FORBIDDEN`).

Zero host-profile mutation, zero real Tailscale mutation, zero Gul repo edits,
zero secrets in subprocess argv or receipts, and verified 0/0/0 cleanup residue.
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
import subprocess
import sys
import tempfile
import threading
import time
import urllib.parse
import uuid
import zipfile

sys.dont_write_bytecode = True

REPO = Path(__file__).resolve().parents[2]
RESERVED_PORTS = frozenset({17423, 17425, 9270, 9271, 9272, 9273})
MINIMAL_PATH = "/usr/bin:/bin:/usr/sbin:/sbin"
TAILNET_HOST = "gul-e15-04.tail123.ts.net"
READER_ROUTE = "/cockpit/library/route/{document_id}/{version_id}"
SEARCH_TOKEN = "e15-qual-token-7c4d"

PINNED_SCHEMA_SHA = "7ed7e3a166e51951c48f0f2fc1baad0cf1d136a6343cb3525cfdf14df13cd573"
PINNED_MANIFEST_SHA = "5d165efd4e0d42688557bfbacdb6a25afd4443282b87c16e44978f2ff91c9c90"
PINNED_SENSITIVITY_SHA = "0925edb704cc6ae680b008ddf93ba22c900173c50bfd1976194215d173abe288"
PINNED_GUL_BINARY_SHA = "c32a0c7a23b9386f3629fb960082cdc106345b2da7aaf02dacaef7a54ba3d610"
PINNED_LOADER_SHA = "d310fd58b634eb69cff6bde91f21d364b18e3c0cd6932a8f304c9e0b2bc7f955"

RETIRED_NET_KEYS = ("remote_enabled", "external_base_url", "allowed_origins")
RETIRED_SEC_KEYS = ("remember_device_default", "pairing_expiry_seconds")


def sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def free_port(exclude: set[int]) -> int:
    for low, high in ((1025, 49000), (1025, 65535)):
        for _ in range(64):
            with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
                s.bind(("127.0.0.1", 0))
                port = int(s.getsockname()[1])
            if port not in RESERVED_PORTS and port not in exclude and low <= port <= high:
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
    """Transparent same-UID Unix domain socket HTTP/SSE forwarder."""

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
        self._stop.clear()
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


def http_json(
    port: int,
    method: str,
    path: str,
    *,
    token: str | None = None,
    origin: str | None = None,
    body: object | None = None,
    headers: dict[str, str] | None = None,
    raw: bool = False,
) -> tuple[int, object, dict[str, str]]:
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=20)
    hdrs: dict[str, str] = {}
    if token:
        hdrs["Authorization"] = "Bearer " + token
    if origin:
        hdrs["Origin"] = origin
    if headers:
        hdrs.update(headers)
    payload: bytes | None = None
    if body is not None:
        if isinstance(body, bytes):
            payload = body
        else:
            payload = json.dumps(body).encode("utf-8")
            hdrs.setdefault("Content-Type", "application/json")
        hdrs.setdefault("Idempotency-Key", str(uuid.uuid4()))
    try:
        conn.request(method, path, body=payload, headers=hdrs)
        resp = conn.getresponse()
        data = resp.read()
        rh = {k.lower(): v for k, v in resp.getheaders()}
        if raw or not data:
            return resp.status, data, rh
        try:
            return resp.status, json.loads(data.decode("utf-8")), rh
        except json.JSONDecodeError:
            return resp.status, data.decode("utf-8", errors="replace"), rh
    finally:
        conn.close()


class ProfileRunner:
    """Manages one isolated Haeryong profile across predecessor and candidate binaries."""

    def __init__(
        self,
        *,
        name: str,
        profile: str,
        data_dir: Path,
        client_dir: Path,
        work_dir: Path,
        port: int,
        env: dict[str, str],
        secrets_set: set[str],
    ):
        self.name = name
        self.profile = profile
        self.data_dir = data_dir
        self.client_dir = client_dir
        self.work_dir = work_dir
        self.port = port
        self.endpoint = f"http://127.0.0.1:{port}"
        self.env = env
        self.secrets_set = secrets_set
        self.sock = data_dir / "cockpit" / "api.sock"
        self.log_path = work_dir / f"{name}.log"
        self.proc: subprocess.Popen | None = None
        self.pids: list[int] = []

    def cli(
        self,
        bin_path: Path,
        args: list[str],
        *,
        cred_path: Path | None = None,
        stdin_text: str = "",
        expect_rc: int | None = 0,
        cwd_override: Path | None = None,
    ) -> dict:
        cmd = [
            str(bin_path), *args,
            "--profile", self.profile,
            "--data-dir", str(self.data_dir),
            "--json", "--no-input",
        ]
        if cred_path is not None:
            cmd.extend(["--client-dir", str(self.client_dir), "--credential", str(cred_path)])
        res = subprocess.run(
            cmd,
            cwd=cwd_override or self.work_dir,
            env=self.env,
            input=stdin_text,
            capture_output=True,
            text=True,
            timeout=90,
        )
        if expect_rc is not None and res.returncode != expect_rc:
            raise AssertionError(
                f"[{self.name}] {bin_path.name} {' '.join(args)} exited {res.returncode} (want {expect_rc}):\n"
                f"STDOUT: {redact_text(res.stdout, self.secrets_set)}\n"
                f"STDERR: {redact_text(res.stderr, self.secrets_set)}"
            )
        if not res.stdout.strip():
            return {"_rc": res.returncode, "_stderr": res.stderr}
        parsed = json.loads(res.stdout)
        parsed["_rc"] = res.returncode
        return parsed

    def start(self, bin_path: Path, *, expect_cockpit_sock: bool = True) -> subprocess.Popen:
        assert self.proc is None, f"[{self.name}] daemon already running"
        fh = self.log_path.open("ab")
        proc = subprocess.Popen(
            [
                str(bin_path), "daemon", "run",
                "--port", str(self.port),
                "--profile", self.profile,
                "--data-dir", str(self.data_dir),
                "--json", "--no-input",
            ],
            cwd=self.work_dir,
            env=self.env,
            stdout=fh,
            stderr=subprocess.STDOUT,
            start_new_session=True,
        )
        fh.close()
        self.proc = proc
        self.pids.append(proc.pid)
        deadline = time.monotonic() + 30.0
        while time.monotonic() < deadline:
            if proc.poll() is not None:
                tail = self.log_path.read_text(errors="replace")[-3000:]
                raise AssertionError(f"[{self.name}] {bin_path.name} exited early ({proc.returncode}):\n{tail}")
            try:
                st_live, _, _ = http_json(self.port, "GET", "/health/live", raw=True)
                if st_live == 200:
                    if not expect_cockpit_sock:
                        return proc
                    if self.sock.exists():
                        st, _, _ = uds_call(self.sock, "GET", "/aquarium/v1/describe")
                        if st == 200:
                            return proc
            except OSError:
                pass
            time.sleep(0.1)
        tail = self.log_path.read_text(errors="replace")[-3000:]
        raise AssertionError(f"[{self.name}] daemon not ready within 30s:\n{tail}")

    def stop(self) -> int | None:
        rc = terminate_pg(self.proc)
        self.proc = None
        return rc

    def pair_predecessor_session(self, bin_path: Path, label: str, cred_path: Path) -> dict[str, object]:
        st_p, p_body, _ = http_json(
            self.port,
            "POST",
            "/api/v1/auth/pairings",
            origin=self.endpoint,
            body={"device_label": label},
        )
        assert st_p == 201, (st_p, p_body)
        pairing = p_body["data"]
        self.cli(bin_path, ["auth", "pairings"])
        approve_in = json.dumps({
            "code": pairing["code"],
            "origin": pairing["origin"],
            "etag": pairing["etag"],
            "operation_id": str(uuid.uuid4()),
        })
        self.cli(bin_path, ["auth", "approve", pairing["pairing_id"]], stdin_text=approve_in)
        st_poll, poll_body, _ = http_json(
            self.port,
            "POST",
            f"/api/v1/auth/pairings/{pairing['pairing_id']}/poll",
            origin=self.endpoint,
            body={"polling_secret": pairing["polling_secret"]},
        )
        assert st_poll == 200, (st_poll, poll_body)
        poll = poll_body["data"]
        token = poll["token"]
        self.secrets_set.add(token)
        cred_obj = {
            "endpoint": self.endpoint,
            "profile": self.profile,
            "library_id": poll["session"]["library_id"],
            "token": token,
        }
        cred_path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        cred_path.write_text(json.dumps(cred_obj), encoding="utf-8")
        os.chmod(cred_path, 0o600)
        return {"cred": cred_obj, "session": poll["session"], "cred_path": cred_path}

    def connect_candidate_owner(self, candidate_bin: Path, cred_path: Path) -> dict[str, str]:
        if cred_path.exists():
            cred_path.unlink()
        self.cli(candidate_bin, ["auth", "connect", "new"], cred_path=cred_path)
        cred = json.loads(cred_path.read_text(encoding="utf-8"))
        self.secrets_set.add(cred["token"])
        return cred

    def wait_job(self, cred: dict[str, str], job_id: str, timeout: float = 45.0) -> dict:
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            st, body, _ = http_json(self.port, "GET", f"/api/v1/jobs/{job_id}", token=cred["token"], origin=cred["endpoint"])
            assert st == 200, (st, body)
            job = body["data"]
            if job["state"] == "completed":
                return job
            assert job["state"] not in ("failed", "cancelled"), job
            time.sleep(0.15)
        raise AssertionError(f"[{self.name}] job {job_id} did not complete within {timeout}s")


def populate_and_migrate_predecessor(
    *,
    label: str,
    pred_bin: Path,
    expected_pred_schema: int,
    expect_pred_cockpit_sock: bool,
    candidate_bin: Path,
    work: Path,
    used_ports: set[int],
    hr_env: dict[str, str],
    secrets_set: set[str],
    keep_running: bool,
) -> tuple[dict[str, object], ProfileRunner | None, dict[str, object]]:
    """Populate a rich multi-version profile under `pred_bin`, record exhaustive inventory, migrate to `candidate_bin`, and compare."""
    pdir = work / f"m-{label}"
    data_dir = pdir / "d"
    client_dir = pdir / "c"
    for d in (pdir, data_dir, client_dir):
        d.mkdir(mode=0o700, parents=True, exist_ok=True)
        os.chmod(d, 0o700)
    port = free_port(used_ports)
    runner = ProfileRunner(
        name=label,
        profile=f"p{label[:4]}",
        data_dir=data_dir,
        client_dir=client_dir,
        work_dir=pdir,
        port=port,
        env=hr_env,
        secrets_set=secrets_set,
    )
    assert len(str(runner.sock).encode("utf-8")) <= 103, f"socket path too long: {runner.sock}"

    pred_ver = json.loads(
        subprocess.check_output([str(pred_bin), "version", "--json"], env=hr_env, text=True)
    )["data"]
    assert int(pred_ver["sqlite_schema_revision"]) == expected_pred_schema, pred_ver

    try:
        # 1. Init and start predecessor daemon.
        runner.cli(pred_bin, ["init"])
        runner.start(pred_bin, expect_cockpit_sock=expect_pred_cockpit_sock)

        # 2. Pair two legacy browser sessions under predecessor (owner + dedicated browser session).
        legacy_owner = runner.pair_predecessor_session(pred_bin, f"Legacy Owner ({label})", pdir / "legacy-owner.json")
        legacy_browser = runner.pair_predecessor_session(pred_bin, f"Legacy Browser ({label})", pdir / "legacy-browser.json")
        pred_cred = legacy_owner["cred"]
        pred_cred_path = legacy_owner["cred_path"]
        legacy_session_ids = sorted([
            legacy_owner["session"]["session_id"],
            legacy_browser["session"]["session_id"],
        ])

        st_proj, proj_body, _ = http_json(port, "GET", "/api/v1/projects", token=pred_cred["token"], origin=pred_cred["endpoint"])
        assert st_proj == 200 and proj_body["data"]["items"]
        project_id = proj_body["data"]["items"][0]["project_id"]

        # Track EVERY seeded operation receipt ID for complete post-migration verification!
        seeded_op_ids: dict[str, str] = {}
        seeded_job_ids: list[str] = []

        # 3. Register a dedicated project + approved source + retained source snapshot
        #    (keep Unfiled clean for authoring; prove retained snapshot survives deleting original source root!).
        src_proj_op = str(uuid.uuid4())
        seeded_op_ids["src_project_register"] = src_proj_op
        src_proj = runner.cli(
            pred_bin,
            ["projects", "register", "--name", f"Qualification Source Project ({label})", "--operation-id", src_proj_op],
            cred_path=pred_cred_path,
        )["data"]
        src_project_id = src_proj.get("project_id") or (src_proj.get("result") or {}).get("project_id")
        assert src_project_id, src_proj

        source_id = str(uuid.uuid4())
        src_root = pdir / "approved-src"
        src_root.mkdir(mode=0o700)
        src_bytes = f"Exact approved source snapshot payload for {label}\n".encode("utf-8") * 64
        (src_root / "spec.txt").write_bytes(src_bytes)
        runner.cli(
            pred_bin,
            [
                "sources", "approve",
                "--project", src_project_id,
                "--source-id", source_id,
                "--kind", "files",
                "--root-path", str(src_root),
                "--retention-mode", "selected_snapshot",
                "--confirmed",
            ],
            cred_path=pred_cred_path,
        )
        cap_req_path = pdir / "capture-req.json"
        cap_req_path.write_text(json.dumps({
            "source_mode": "current",
            "selections": [{"source_id": source_id, "paths": [{"path": "spec.txt"}]}],
        }), encoding="utf-8")
        cap_op = str(uuid.uuid4())
        seeded_op_ids["source_capture"] = cap_op
        captured = runner.cli(
            pred_bin,
            ["sources", "capture", "--project", src_project_id, "--input", str(cap_req_path), "--operation-id", cap_op],
            cred_path=pred_cred_path,
        )["data"]["result"]
        assert captured["complete"] is True, captured
        cap_view = runner.cli(pred_bin, ["sources", "captured", "--capture", captured["capture_id"]], cred_path=pred_cred_path)["data"]
        assert len(cap_view["items"]) == 1
        source_read_id = cap_view["items"][0]["read_id"]
        assert cap_view["items"][0]["bytes_sha256"] == sha256_bytes(src_bytes)
        shutil.rmtree(src_root)

        # 4. Multi-page, MULTI-VERSION Document 1 (v1 + v2 with imported evidence) + Control Document 2.
        doc1_v1_files = {
            "index.html": (
                "<!doctype html><meta charset=utf-8><title>Migrated Multi-Page Explanation</title>"
                f"<h1 id=sec-1>Migrated Multi-Page Explanation v1 ({SEARCH_TOKEN})</h1>"
                "<p>Initial v1 body.</p>"
            ).encode("utf-8"),
            "detail.html": (
                "<!doctype html><meta charset=utf-8><title>Migrated Detail v1</title>"
                "<h1 id=detail-heading>Migrated Detail v1</h1>"
            ).encode("utf-8"),
        }
        doc1_v1_dir = pdir / "doc1-v1-tree"
        doc1_v1_dir.mkdir(mode=0o700)
        for rel, content in doc1_v1_files.items():
            (doc1_v1_dir / rel).write_bytes(content)

        doc1_v1_op = str(uuid.uuid4())
        seeded_op_ids["doc1_v1_import"] = doc1_v1_op
        imp1_v1 = runner.cli(
            pred_bin,
            ["import", str(doc1_v1_dir), "--project", project_id, "--operation-id", doc1_v1_op],
            cred_path=pred_cred_path,
        )["data"]
        doc1_v1_job_id = imp1_v1.get("job_id") or imp1_v1["result"]["job_id"]
        seeded_job_ids.append(doc1_v1_job_id)
        doc1_v1_job = runner.wait_job(pred_cred, doc1_v1_job_id)
        doc1_id = doc1_v1_job.get("document_id") or (doc1_v1_job.get("result") or {}).get("document_id")
        ver1_v1_id = doc1_v1_job.get("version_id") or (doc1_v1_job.get("result") or {}).get("version_id")
        assert doc1_id and ver1_v1_id, doc1_v1_job

        # Import v2 of Doc 1 with multi-page ES module + Blob Worker + nested iframe + attachment + imported evidence!
        doc1_v2_files = {
            "index.html": (
                "<!doctype html><meta charset=utf-8><title>Migrated Multi-Page Explanation</title>"
                f"<h1 id=sec-1>Migrated Multi-Page Explanation ({SEARCH_TOKEN})</h1>"
                "<p id=worker-proof>pending</p>"
                "<a id=go-detail href=\"./detail.html\">Open Detail Page</a>"
                "<iframe id=nested src=\"./nested.html\"></iframe>"
                "<script type=module src=\"./app.js\"></script>"
            ).encode("utf-8"),
            "detail.html": (
                "<!doctype html><meta charset=utf-8><title>Migrated Detail Page</title>"
                "<h1 id=detail-heading>Migrated Detail Page</h1>"
                "<p>Exact migrated multi-page v2 content.</p>"
            ).encode("utf-8"),
            "nested.html": (
                "<!doctype html><meta charset=utf-8><p id=nested-ok>Nested Hydrated OK</p>"
            ).encode("utf-8"),
            "app.js": (
                "const code = `self.onmessage = e => self.postMessage('module+worker-ok:' + e.data);`;\n"
                "const url = URL.createObjectURL(new Blob([code], {type: 'text/javascript'}));\n"
                "const w = new Worker(url);\n"
                "w.onmessage = ev => {\n"
                "  document.querySelector('#worker-proof').textContent = ev.data;\n"
                "  URL.revokeObjectURL(url);\n"
                "  w.terminate();\n"
                "};\n"
                "w.postMessage('go');\n"
            ).encode("utf-8"),
            "notes.txt": f"Exact migrated attachment bytes for {label} ({SEARCH_TOKEN})\n".encode("utf-8"),
            "snap/spec.txt": src_bytes,
        }
        doc1_v2_dir = pdir / "doc1-tree"
        doc1_v2_dir.mkdir(mode=0o700)
        for rel, content in doc1_v2_files.items():
            dest = doc1_v2_dir / rel
            dest.parent.mkdir(parents=True, exist_ok=True)
            dest.write_bytes(content)

        ev_meta_path = pdir / "doc1-v2-metadata.json"
        ev_meta_path.write_text(json.dumps({
            "schema_version": "1.0",
            "content": {"default_page": "index.html"},
            "sources": [{
                "id": "src-snap-1",
                "kind": "snapshot",
                "retention_mode": "selected_snapshot",
                "snapshot_sha256": sha256_bytes(src_bytes),
                "asset_path": "snap/spec.txt",
                "bytes_sha256": sha256_bytes(src_bytes),
            }],
            "evidence": [{
                "id": "ev-1",
                "source_id": "src-snap-1",
                "capture_status": "verified",
                "path": "snap/spec.txt",
                "line_start": 1,
                "line_end": 2,
                "bytes_sha256": sha256_bytes(src_bytes),
            }],
            "regions": [{
                "id": "sec-1",
                "page_path": "index.html",
                "label": "Migrated section",
                "evidence_ids": ["ev-1"],
            }],
        }), encoding="utf-8")

        doc1_v2_op = str(uuid.uuid4())
        seeded_op_ids["doc1_v2_import"] = doc1_v2_op
        imp1_v2 = runner.cli(
            pred_bin,
            [
                "import", str(doc1_v2_dir),
                "--document", doc1_id,
                "--base-version", ver1_v1_id,
                "--metadata", str(ev_meta_path),
                "--operation-id", doc1_v2_op,
            ],
            cred_path=pred_cred_path,
        )["data"]
        doc1_v2_job_id = imp1_v2.get("job_id") or imp1_v2["result"]["job_id"]
        seeded_job_ids.append(doc1_v2_job_id)
        doc1_v2_job = runner.wait_job(pred_cred, doc1_v2_job_id)
        ver1_id = doc1_v2_job.get("version_id") or (doc1_v2_job.get("result") or {}).get("version_id")
        assert ver1_id and ver1_id != ver1_v1_id, doc1_v2_job

        doc2_files = {
            "index.html": (
                "<!doctype html><meta charset=utf-8><title>Control Baseline Document</title>"
                "<h1 id=ctrl-h1>Control Baseline Document</h1>"
                "<p>Unmatched baseline document without the target search phrase.</p>"
            ).encode("utf-8"),
        }
        doc2_dir = pdir / "doc2-tree"
        doc2_dir.mkdir(mode=0o700)
        for rel, content in doc2_files.items():
            (doc2_dir / rel).write_bytes(content)
        doc2_import_op = str(uuid.uuid4())
        seeded_op_ids["doc2_import"] = doc2_import_op
        imp2 = runner.cli(
            pred_bin,
            ["import", str(doc2_dir), "--project", project_id, "--new-document", "--operation-id", doc2_import_op],
            cred_path=pred_cred_path,
        )["data"]
        doc2_job_id = imp2.get("job_id") or imp2["result"]["job_id"]
        seeded_job_ids.append(doc2_job_id)
        runner.wait_job(pred_cred, doc2_job_id)

        _, docs_pre_body, _ = http_json(port, "GET", "/api/v1/documents", token=pred_cred["token"], origin=pred_cred["endpoint"])
        docs_pre = docs_pre_body["data"]["items"]
        assert len(docs_pre) == 2, docs_pre
        doc1 = next(d for d in docs_pre if d["document_id"] == doc1_id)
        doc2 = next(d for d in docs_pre if d["document_id"] != doc1_id)
        doc2_id, ver2_id = doc2["document_id"], doc2["latest_version_id"]

        # 5. Personal records on Doc 1 latest version: Review (2-step history), Revisit (true),
        #    Anchored Note (2-step edit history + captured context).
        rev_op1 = str(uuid.uuid4())
        seeded_op_ids["review_start"] = rev_op1
        st_r1, r1_body, _ = http_json(
            port, "PUT", f"/api/v1/versions/{ver1_id}/review",
            token=pred_cred["token"], origin=pred_cred["endpoint"],
            body={"action": "start", "state": "reviewing"},
            headers={"If-None-Match": "*", "Idempotency-Key": rev_op1},
        )
        assert st_r1 == 200, (st_r1, r1_body)
        rev_op2 = str(uuid.uuid4())
        seeded_op_ids["review_complete"] = rev_op2
        st_r2, r2_body, _ = http_json(
            port, "PUT", f"/api/v1/versions/{ver1_id}/review",
            token=pred_cred["token"], origin=pred_cred["endpoint"],
            body={"action": "complete", "state": "reviewed"},
            headers={"If-Match": r1_body["data"]["etag"], "Idempotency-Key": rev_op2},
        )
        assert st_r2 == 200, (st_r2, r2_body)

        revisit_op = str(uuid.uuid4())
        seeded_op_ids["revisit_set"] = revisit_op
        st_rv, rv_body, _ = http_json(
            port, "PUT", f"/api/v1/documents/{doc1_id}/revisit",
            token=pred_cred["token"], origin=pred_cred["endpoint"],
            body={"flag": True},
            headers={"If-None-Match": "*", "Idempotency-Key": revisit_op},
        )
        assert st_rv == 200, (st_rv, rv_body)

        note_context = f"Pre-migration exact anchored context ({label}) 🌊"
        note_op = str(uuid.uuid4())
        seeded_op_ids["note_create"] = note_op
        st_n, n_body, _ = http_json(
            port, "POST", f"/api/v1/versions/{ver1_id}/annotations",
            token=pred_cred["token"], origin=pred_cred["endpoint"],
            body={
                "page_path": "index.html",
                "region_id": "sec-1",
                "page_query": "",
                "page_fragment": "sec-1",
                "body": f"Pre-migration anchored note v1 ({label})",
                "body_ref": None,
                "selected_text": "Migrated Multi-Page Explanation",
                "context": note_context,
                "context_ref": None,
            },
            headers={"Idempotency-Key": note_op},
        )
        assert st_n == 201, (st_n, n_body)
        note_id = n_body["data"]["annotation_id"]

        # Edit note once so Note history carries 2 distinct revisions with distinct bodies!
        note_patch_op = str(uuid.uuid4())
        seeded_op_ids["note_edit"] = note_patch_op
        st_np, np_body, _ = http_json(
            port, "PATCH", f"/api/v1/annotations/{note_id}",
            token=pred_cred["token"], origin=pred_cred["endpoint"],
            body={
                "action": "edit",
                "body": f"Pre-migration anchored note v2 edited ({label})",
                "body_ref": None,
                "selected_text": "Migrated Multi-Page Explanation",
                "context": note_context,
                "context_ref": None,
            },
            headers={"If-Match": n_body["data"]["etag"], "Idempotency-Key": note_patch_op},
        )
        assert st_np == 200, (st_np, np_body)

        # 6. Confirm finite retention policy (`auto_purge_enabled: true`) AND explicit legacy retired keys!
        _, cfg_pre0_body, _ = http_json(port, "GET", "/api/v1/configuration", token=pred_cred["token"], origin=pred_cred["endpoint"])
        cfg_pre0_rev = cfg_pre0_body["data"]["config_revision"]
        cfg_patch_path = pdir / "pred-config-patch.json"
        cfg_patch_path.write_text(json.dumps({
            "retention": {
                "trash": "14d",
                "backups": "30d",
                "completed_job_detail": "30d",
                "diagnostic_data": "14d",
                "auto_purge_enabled": True,
            },
            "security": {
                "remember_device_default": True,
                "pairing_expiry_seconds": 600,
            },
        }), encoding="utf-8")
        plan_pre_op = str(uuid.uuid4())
        plan_pre = runner.cli(
            pred_bin,
            ["config", "plan", str(cfg_patch_path), "--expected-config-revision", str(cfg_pre0_rev), "--operation-id", plan_pre_op],
            cred_path=pred_cred_path,
        )["data"]["result"]
        cfg_apply_op = str(uuid.uuid4())
        seeded_op_ids["config_apply"] = cfg_apply_op
        runner.cli(
            pred_bin,
            [
                "config", "apply", plan_pre["plan_id"],
                "--expected-config-revision", str(plan_pre["base_config_revision"]),
                "--confirmed",
                "--operation-id", cfg_apply_op,
            ],
            cred_path=pred_cred_path,
        )
        _, cfg_pre_body, _ = http_json(port, "GET", "/api/v1/configuration", token=pred_cred["token"], origin=pred_cred["endpoint"])
        cfg_pre = cfg_pre_body["data"]["configuration"]
        assert cfg_pre["retention"]["auto_purge_enabled"] is True
        assert cfg_pre["retention"]["trash"] == "14d" and cfg_pre["retention"]["backups"] == "30d"
        for k in RETIRED_NET_KEYS:
            assert k in cfg_pre["network"], (k, cfg_pre["network"])
        for k in RETIRED_SEC_KEYS:
            assert k in cfg_pre["security"], (k, cfg_pre["security"])

        # 7. Create and verify a coherent host-local backup under predecessor.
        pred_backup_root = pdir / "pred-backups"
        pred_backup_root.mkdir(mode=0o700)
        pred_backup_op = str(uuid.uuid4())
        seeded_op_ids["predecessor_backup"] = pred_backup_op
        pred_b_out = runner.cli(
            pred_bin,
            ["backup", "create", "--destination", str(pred_backup_root), "--operation-id", pred_backup_op],
            cred_path=pred_cred_path,
        )["data"]["result"]
        seeded_job_ids.append(pred_b_out["job_id"])
        runner.wait_job(pred_cred, pred_b_out["job_id"])
        pred_backup_set = pred_backup_root / pred_b_out["set_id"]
        pred_b_verify = runner.cli(pred_bin, ["backup", "verify", "--input", str(pred_backup_set)])["data"]
        assert pred_b_verify.get("valid") is True or pred_b_verify.get("verified") is True, pred_b_verify

        # 8. Capture EXHAUSTIVE pre-migration inventory across ALL record classes, ALL versions,
        #    ALL operation receipts, FULL histories, FULL job records, and approved source metadata.
        def snapshot_inventory(cred: dict[str, str], bin_for_cli: Path, cpath: Path) -> dict[str, object]:
            _, d_body, _ = http_json(port, "GET", "/api/v1/documents", token=cred["token"], origin=cred["endpoint"])
            docs_map = {}
            for d in sorted(d_body["data"]["items"], key=lambda x: x["document_id"]):
                did = d["document_id"]
                _, vers_body, _ = http_json(port, "GET", f"/api/v1/documents/{did}/versions", token=cred["token"], origin=cred["endpoint"])
                versions_map = {}
                for v in sorted(vers_body["data"]["items"], key=lambda x: x["sequence"]):
                    vid = v["version_id"]
                    _, f_body, _ = http_json(port, "GET", f"/api/v1/versions/{vid}/files", token=cred["token"], origin=cred["endpoint"])
                    files_sha = {}
                    for item in f_body["data"]["items"]:
                        if item.get("kind") == "file":
                            st_f, raw_f, _ = http_json(
                                port, "GET", f"/api/v1/versions/{vid}/file?path=" + urllib.parse.quote(item["path"]),
                                token=cred["token"], origin=cred["endpoint"], raw=True,
                            )
                            assert st_f == 200
                            files_sha[item["path"]] = sha256_bytes(raw_f)
                    versions_map[vid] = {
                        "sequence": v["sequence"],
                        "title_snapshot": v.get("title_snapshot"),
                        "files_sha256": files_sha,
                    }
                docs_map[did] = {
                    "title": d["title"],
                    "lifecycle": d["lifecycle"],
                    "latest_version_id": d["latest_version_id"],
                    "versions": versions_map,
                }
            _, rev_cur, _ = http_json(port, "GET", f"/api/v1/versions/{ver1_id}/review", token=cred["token"], origin=cred["endpoint"])
            _, rev_hist, _ = http_json(port, "GET", f"/api/v1/versions/{ver1_id}/review/history", token=cred["token"], origin=cred["endpoint"])
            _, rv_cur, _ = http_json(port, "GET", f"/api/v1/documents/{doc1_id}/revisit", token=cred["token"], origin=cred["endpoint"])
            _, note_cur, _ = http_json(port, "GET", f"/api/v1/annotations/{note_id}", token=cred["token"], origin=cred["endpoint"])
            _, note_hist, _ = http_json(port, "GET", f"/api/v1/annotations/{note_id}/history", token=cred["token"], origin=cred["endpoint"])
            st_ctx1, ctx1_raw, _ = http_json(port, "GET", f"/api/v1/annotations/{note_id}/context?revision=1", token=cred["token"], origin=cred["endpoint"], raw=True)
            st_ctx2, ctx2_raw, _ = http_json(port, "GET", f"/api/v1/annotations/{note_id}/context?revision=2", token=cred["token"], origin=cred["endpoint"], raw=True)
            assert st_ctx1 == 200 and st_ctx2 == 200
            jobs_snap = {}
            for jid in seeded_job_ids:
                _, jb, _ = http_json(port, "GET", f"/api/v1/jobs/{jid}", token=cred["token"], origin=cred["endpoint"])
                jd = jb["data"]
                jobs_snap[jid] = {
                    "job_id": jd.get("job_id"),
                    "state": jd.get("state"),
                    "kind": jd.get("kind"),
                    "result": jd.get("result"),
                    "document_id": jd.get("document_id"),
                    "version_id": jd.get("version_id"),
                }
            receipts_snap = {}
            for op_name, oid in sorted(seeded_op_ids.items()):
                _, rb, _ = http_json(port, "GET", f"/api/v1/operations/{oid}", token=cred["token"], origin=cred["endpoint"])
                rd = rb["data"]
                rm = dict(rd["result_metadata"]) if isinstance(rd.get("result_metadata"), dict) else rd.get("result_metadata")
                if isinstance(rm, dict) and rm.get("context_refs") == []:
                    rm.pop("context_refs")
                receipts_snap[op_name] = {
                    "operation_id": oid,
                    "state": rd["state"],
                    "original_status": rd["original_status"],
                    "result_metadata": rm,
                }
            read_dest = pdir / f"src-read-{uuid.uuid4().hex[:8]}.bin"
            runner.cli(bin_for_cli, ["sources", "read", "--read", source_read_id, "--output", str(read_dest)], cred_path=cpath)
            retained_src_sha = sha256_file(read_dest)
            read_dest.unlink()
            _, cfg_cur, _ = http_json(port, "GET", "/api/v1/configuration", token=cred["token"], origin=cred["endpoint"])
            proj_sources = (
                cfg_cur["data"]["configuration"]
                .get("projects", {})
                .get(src_project_id, {})
                .get("sources", [])
            )
            src_status = runner.cli(bin_for_cli, ["sources", "status", "--project", src_project_id], cred_path=cpath)["data"]
            ev_show = runner.cli(bin_for_cli, ["evidence", "show", "--version", ver1_id, "--evidence", "ev-1"], cred_path=cpath)["data"]
            return {
                "documents": docs_map,
                "review": {
                    "value": rev_cur["data"]["value"],
                    "revision": rev_cur["data"]["revision"],
                    "history": rev_hist["data"]["items"],
                },
                "revisit": rv_cur["data"]["value"],
                "note": {
                    "anchor": note_cur["data"]["anchor"],
                    "body": note_cur["data"]["body"],
                    "revision": note_cur["data"]["revision"],
                    "history": note_hist["data"]["items"],
                    "context_rev1_sha256": sha256_bytes(ctx1_raw),
                    "context_rev2_sha256": sha256_bytes(ctx2_raw),
                },
                "evidence_ev1": {
                    "evidence_id": ev_show.get("evidence_id") or (ev_show.get("authored") or {}).get("id"),
                    "authored": ev_show.get("authored"),
                },
                "jobs": jobs_snap,
                "receipts": receipts_snap,
                "approved_sources_config": proj_sources,
                "approved_sources_status": src_status,
                "retained_source_read_id": source_read_id,
                "retained_source_sha256": retained_src_sha,
                "retention": cfg_cur["data"]["configuration"]["retention"],
            }

        pre_inventory = snapshot_inventory(pred_cred, pred_bin, pred_cred_path)
        assert len(pre_inventory["documents"][doc1_id]["versions"]) == 2
        assert len(pre_inventory["review"]["history"]) == 2
        assert len(pre_inventory["note"]["history"]) == 2
        assert len(pre_inventory["receipts"]) == len(seeded_op_ids)
        assert pre_inventory["retained_source_sha256"] == sha256_bytes(src_bytes)
        assert pre_inventory["note"]["context_rev1_sha256"] == sha256_bytes(note_context.encode("utf-8"))

        # 9. Stop predecessor and start candidate binary on the EXACT SAME profile!
        runner.stop()
        runner.start(candidate_bin, expect_cockpit_sock=True)

        # 10. Inspect SQLite rev 36 + pre-migration 0600 snapshot + legacy session rows.
        storage_dir = data_dir / "storage"
        db_file = storage_dir / "library.sqlite"
        snapshots = sorted(storage_dir.glob("pre-migration-*.sqlite"))
        assert len(snapshots) == 1, f"expected 1 pre-migration snapshot, found {snapshots}"
        snap = snapshots[0]
        snap_mode = oct(snap.stat().st_mode & 0o777)
        assert snap.stat().st_mode & 0o777 == 0o600, f"snapshot mode {snap_mode} != 0o600"
        sconn = sqlite3.connect(f"file:{snap}?mode=ro", uri=True)
        try:
            assert sconn.execute("PRAGMA quick_check").fetchall() == [("ok",)]
            assert sconn.execute("PRAGMA foreign_key_check").fetchall() == []
            snap_schema_rev = sconn.execute("SELECT schema_revision FROM libraries").fetchone()[0]
            assert snap_schema_rev == expected_pred_schema, (snap_schema_rev, expected_pred_schema)
        finally:
            sconn.close()

        uconn = sqlite3.connect(f"file:{db_file}?mode=ro", uri=True)
        try:
            user_ver = uconn.execute("PRAGMA user_version").fetchone()[0]
            lib_schema_rev = uconn.execute("SELECT schema_revision FROM libraries").fetchone()[0]
            assert user_ver == 36 and lib_schema_rev == 36, (user_ver, lib_schema_rev)
            assert uconn.execute("PRAGMA integrity_check").fetchall() == [("ok",)]
            assert uconn.execute("PRAGMA foreign_key_check").fetchall() == []
            revoked_rows = uconn.execute(
                "SELECT session_id, revoked, session_kind, revocation_reason FROM device_sessions ORDER BY session_id"
            ).fetchall()
            assert len(revoked_rows) == 2, revoked_rows
            for sid, revoked, skind, rreason in revoked_rows:
                assert sid in legacy_session_ids
                assert (revoked, skind, rreason) == (1, "legacy_paired", "retired_legacy_paired_session_epic_015"), (sid, revoked, skind, rreason)
            notice_rows = uconn.execute(
                "SELECT resource_id FROM resource_revisions WHERE resource_kind = 'config_migration_notice'"
            ).fetchall()
            assert notice_rows, "config_migration_notice missing from resource_revisions"
        finally:
            uconn.close()

        # 11. Verify both legacy paired sessions return 401!
        legacy_owner_st, _, _ = http_json(port, "GET", "/api/v1/session", token=legacy_owner["cred"]["token"], origin=runner.endpoint)
        legacy_browser_st, _, _ = http_json(port, "GET", "/api/v1/session", token=legacy_browser["cred"]["token"], origin=runner.endpoint)
        assert legacy_owner_st == 401 and legacy_browser_st == 401, (legacy_owner_st, legacy_browser_st)

        # 12. Fresh CLI owner connect via HMAC loopback POST /local/v1/owner-sessions.
        cand_cred_path = pdir / "candidate-owner.json"
        cand_cred = runner.connect_candidate_owner(candidate_bin, cand_cred_path)

        # 13. Verify legacy session history preserved in GET /api/v1/sessions.
        _, sess_list_body, _ = http_json(port, "GET", "/api/v1/sessions", token=cand_cred["token"], origin=cand_cred["endpoint"])
        listed_sids = {s["session_id"]: s["state"] for s in sess_list_body["data"]["items"]}
        for sid in legacy_session_ids:
            assert listed_sids.get(sid) == "revoked", (sid, listed_sids)

        # 14. Verify retired keys stripped, migration notice visible in /api/v1/status & doctor, and retention preserved!
        _, cfg_post_body, _ = http_json(port, "GET", "/api/v1/configuration", token=cand_cred["token"], origin=cand_cred["endpoint"])
        cfg_post = cfg_post_body["data"]["configuration"]
        for k in RETIRED_NET_KEYS:
            assert k not in cfg_post["network"], (k, cfg_post["network"])
        for k in RETIRED_SEC_KEYS:
            assert k not in cfg_post["security"], (k, cfg_post["security"])
        _, st_post_body, _ = http_json(port, "GET", "/api/v1/status", token=cand_cred["token"], origin=cand_cred["endpoint"])
        migration_notices = st_post_body["data"]["listener"].get("migration_notices") or []
        assert migration_notices, st_post_body["data"]["listener"]
        doc_out = runner.cli(candidate_bin, ["doctor"], cred_path=cand_cred_path)["data"]
        ec = doc_out.get("endpoint_checks") or {}
        doctor_anomalies = ec.get("anomalies") or []
        doctor_notices = ec.get("migration_notices") or []
        doctor_has_notice = (
            any(a.get("code") == "retired_keys_migrated" for a in doctor_anomalies)
            and bool(doctor_notices)
        )
        assert doctor_has_notice, doc_out
        assert (doc_out.get("retention") or {}).get("owner_confirmed") is True, doc_out.get("retention")

        # 15. EXHAUSTIVE record-by-record post-migration comparison!
        post_inventory = snapshot_inventory(cand_cred, candidate_bin, cand_cred_path)
        # Note: config_apply receipt on predecessor references config_revision before migration;
        # every receipt's exact state, original_status, and result_metadata must remain verbatim.
        assert post_inventory == pre_inventory, (
            f"[{label}] post-migration inventory diverged!\n"
            f"PRE:  {json.dumps(pre_inventory, sort_keys=True)}\n"
            f"POST: {json.dumps(post_inventory, sort_keys=True)}"
        )

        pred_backup_note = {
            "predecessor_schema_revision": expected_pred_schema,
            "predecessor_backup_set_id": pred_b_out["set_id"],
            "predecessor_backup_verified_under_predecessor": True,
            "restore_schema_boundary": (
                f"Predecessor backup was captured at schema revision {expected_pred_schema}; "
                "completed-backup protected restore enforces exact schema revision match "
                "(not executed/verified across rev downgrade in this gate). "
                "Rev-36 backup/restore round-trip is proven in T-015-04-03."
            ),
        }

        total_versions = sum(len(d["versions"]) for d in post_inventory["documents"].values())
        total_files = sum(
            len(v["files_sha256"])
            for d in post_inventory["documents"].values()
            for v in d["versions"].values()
        )
        result = {
            "predecessor_label": label,
            "predecessor_binary": str(pred_bin),
            "predecessor_binary_sha256": sha256_file(pred_bin),
            "predecessor_version": pred_ver["binary"],
            "predecessor_source_revision": pred_ver["source_revision"],
            "predecessor_schema_revision": expected_pred_schema,
            "upgraded_schema_revision": 36,
            "premigration_snapshot": {
                "filename": snap.name,
                "mode": snap_mode,
                "snapshot_schema_revision": snap_schema_rev,
                "quick_check": "ok",
            },
            "legacy_sessions_revoked": {
                "count": len(legacy_session_ids),
                "owner_bearer_post_upgrade_status": legacy_owner_st,
                "browser_bearer_post_upgrade_status": legacy_browser_st,
                "session_kind": "legacy_paired",
                "revocation_reason": "retired_legacy_paired_session_epic_015",
                "history_rows_preserved": True,
            },
            "retired_config_keys_stripped": list(RETIRED_NET_KEYS + RETIRED_SEC_KEYS),
            "config_migration_notice_in_status": migration_notices,
            "doctor_reports_migration_notice": doctor_has_notice,
            "record_by_record_exact_match": True,
            "compared_scope": {
                "documents": len(post_inventory["documents"]),
                "versions_total": total_versions,
                "files_sha256_total": total_files,
                "review_history_entries_full": len(post_inventory["review"]["history"]),
                "revisit_flag": post_inventory["revisit"]["flag"],
                "note_history_entries_full": len(post_inventory["note"]["history"]),
                "evidence_items_verified": 1,
                "jobs_full": len(post_inventory["jobs"]),
                "operation_receipts_all": sorted(post_inventory["receipts"].keys()),
                "operation_receipts_count": len(post_inventory["receipts"]),
                "approved_sources_count": len(post_inventory["approved_sources_config"]),
                "retained_source_sha256": post_inventory["retained_source_sha256"],
                "retention_auto_purge_enabled": post_inventory["retention"]["auto_purge_enabled"],
                "retention_owner_confirmed": True,
                "retention_trash": post_inventory["retention"]["trash"],
                "retention_backups": post_inventory["retention"]["backups"],
            },
            "predecessor_backup": pred_backup_note,
        }
        state = {
            "project_id": project_id,
            "src_project_id": src_project_id,
            "doc1_id": doc1_id,
            "ver1_id": ver1_id,
            "ver1_v1_id": ver1_v1_id,
            "doc1_title": doc1["title"],
            "doc2_id": doc2_id,
            "ver2_id": ver2_id,
            "doc2_title": doc2["title"],
            "doc1_files": doc1_v2_files,
            "note_id": note_id,
            "source_id": source_id,
            "source_root_path": str(src_root),
            "source_read_id": source_read_id,
            "source_bytes_sha256": sha256_bytes(src_bytes),
            "cand_cred": cand_cred,
            "cand_cred_path": cand_cred_path,
        }
        if not keep_running:
            runner.stop()
            return result, None, state
        return result, runner, state
    except Exception:
        runner.stop()
        raise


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
    work = Path(tempfile.mkdtemp(prefix="q04-", dir=str(scratch_root)))
    os.chmod(work, 0o700)

    home_dir = work / "h"
    tmp_dir = work / "t"
    xdg_cfg = work / "xc"
    xdg_data = work / "xd"
    xdg_cache = work / "xk"
    px_dir = work / "px"
    gul_dir = work / "gul"
    mock_bin = work / "mb"
    caller_dir = work / "cal"
    for d in (home_dir, tmp_dir, xdg_cfg, xdg_data, xdg_cache, px_dir, gul_dir, mock_bin, caller_dir):
        d.mkdir(mode=0o700, parents=True, exist_ok=True)
        os.chmod(d, 0o700)

    hr_env = {
        "HOME": str(home_dir),
        "CFFIXED_USER_HOME": str(home_dir),
        "TMPDIR": str(tmp_dir),
        "XDG_CONFIG_HOME": str(xdg_cfg),
        "XDG_DATA_HOME": str(xdg_data),
        "XDG_CACHE_HOME": str(xdg_cache),
        "PATH": "/usr/bin:/bin",
    }
    gul_env = {
        "HOME": str(home_dir),
        "CFFIXED_USER_HOME": str(home_dir),
        "TMPDIR": str(tmp_dir),
        "PATH": f"{mock_bin}:{MINIMAL_PATH}",
    }

    secrets_set: set[str] = set()
    gul_password = "e15-04-qual-passphrase-2026"
    secrets_set.add(gul_password)

    candidate_bin = args.candidate_bin.resolve()
    gul_bin = args.gul_bin.resolve()
    v010_bin = args.predecessor_v010_bin.resolve()
    epic018_bin = args.predecessor_epic018_bin.resolve()
    epic012_bin = args.predecessor_epic012_bin.resolve()
    browser_cli = args.browser_cli.resolve()
    for p in (candidate_bin, gul_bin, v010_bin, epic018_bin, epic012_bin, browser_cli):
        assert p.is_file(), f"missing required binary: {p}"

    gul_sha = sha256_file(gul_bin)
    assert gul_sha == PINNED_GUL_BINARY_SHA, f"Gul SHA mismatch: {gul_sha} != {PINNED_GUL_BINARY_SHA}"
    cand_ver = json.loads(subprocess.check_output([str(candidate_bin), "version", "--json"], env=hr_env, text=True))["data"]
    assert int(cand_ver["sqlite_schema_revision"]) == 36, cand_ver

    used_ports: set[int] = set()
    gul_port = free_port(used_ports)
    gul_lib_port = free_port(used_ports)
    gul_local_origin = f"https://127.0.0.1:{gul_port}"
    gul_remote_origin = f"https://{TAILNET_HOST}:{gul_port}"
    px_sock = px_dir / "cockpit" / "api.sock"
    assert len(str(px_sock).encode("utf-8")) <= 103, f"proxy sun_path too long: {px_sock}"

    runner012: ProfileRunner | None = None
    gul_proc: subprocess.Popen | None = None
    uds_proxy: CountingUDSProxy | None = None
    local_browser: PlaywrightSession | None = None
    remote_browser: PlaywrightSession | None = None
    gul_log = work / "gul.log"
    gul_pid = 0
    all_pids: list[int] = []

    receipt: dict[str, object] = {
        "schema": "haeryong.task015-04.headless-release-gate/v2",
        "driver_path": "tests/manual/check_headless_release_gate.py",
        "driver_sha256": sha256_file(Path(__file__).resolve()),
        "candidate": {
            "binary_path": str(candidate_bin),
            "binary_sha256": sha256_file(candidate_bin),
            "version": cand_ver,
            "renderer_loader": {
                "version": "haeryong-loader-v3",
                "sha256": sha256_file(REPO / "internal/webassets/dist/renderer/loader.js"),
                "matches_pinned": sha256_file(REPO / "internal/webassets/dist/renderer/loader.js") == PINNED_LOADER_SHA,
            },
            "frozen_option_a_contracts": {
                "schema_json_sha256": sha256_file(REPO / "tests/contracts/schema.json"),
                "operation_manifest_json_sha256": sha256_file(REPO / "tests/contracts/operation-manifest.json"),
                "response_sensitivity_json_sha256": sha256_file(REPO / "tests/contracts/response-sensitivity.json"),
                "all_match_pins": (
                    sha256_file(REPO / "tests/contracts/schema.json") == PINNED_SCHEMA_SHA
                    and sha256_file(REPO / "tests/contracts/operation-manifest.json") == PINNED_MANIFEST_SHA
                    and sha256_file(REPO / "tests/contracts/response-sensitivity.json") == PINNED_SENSITIVITY_SHA
                ),
            },
        },
        "gul_release": {
            "binary_path": str(gul_bin),
            "binary_sha256": gul_sha,
            "commit": "5624be704d4825805fc2e13de70053041b1e7a0c",
            "version": "0.1.1",
            "interface_set": "Aquarium interface set v1 Rev 1.7.0 (I6 v2)",
            "registration_model": "root locator (kind: root, profile data dir + profile name -> resolves <data-dir>/cockpit/api.sock)",
        },
        "host": {
            "platform": platform.platform(),
            "machine": platform.machine(),
            "macos_product_version": subprocess.check_output(["sw_vers", "-productVersion"], text=True).strip(),
            "macos_build_version": subprocess.check_output(["sw_vers", "-buildVersion"], text=True).strip(),
        },
        "honest_disclosures": {
            "master_2026_12_26_cli_api_retained_6_items": [
                "complete_directory_download (haeryong files download, haeryong export create, GET /api/v1/versions/{id}/package)",
                "source_evidence (haeryong evidence show/verify, haeryong sources observe/captured/read)",
                "question (haeryong ask / POST /api/v1/versions/{id}/questions, AI-off fail-closed)",
                "generation (haeryong generate / POST /api/v1/generations, AI-off fail-closed)",
                "settings: sessions, sources, backup_status, ai_switch (CLI/API)",
                "lifecycle: archive and restore (haeryong lifecycle plan --action archive|restore + commit)",
            ],
            "non_e32_t2_cli_api_retained_3_items": [
                "Reader Context (POST /api/v1/contexts, GET /api/v1/contexts/{ref})",
                "local NativeReplaceDraft (haeryong drafts replace / PATCH /api/v1/drafts/{id})",
                "maintenance schedule/policy settings UI (haeryong config plan|apply / /api/v1/configuration/plans)",
            ],
            "gul_app_wkwebview_desktop_ui": "not_run (verified via real Chrome against unmodified Gul.app/Contents/MacOS/gul serve)",
            "gul_headless_serve_directory_import": (
                "not_executable_in_gul_serve (proven from Gul 5624be70 source & live 403 probes: "
                "gul serve wires zero non-AppKit import entrypoint — LibraryImportPicker is wired only in mode=='desktop' "
                "at gul/cmd/gul/main_darwin.go:230-236; NativeImport returns 403 at internal/delivery/api/library_native.go:114; "
                "post-uploads/post-imports are bound only in libraryPanelPolicies at internal/cockpit/router/library_panel.go:54-59 "
                "and absent from HaeryongLibraryPolicies at library_reads.go:30-50 and consoleRows at library_console.go:30-75. "
                "E32-T2 verified NativeImport in-process with a mock LibraryImportPicker at internal/host/cockpit_e32_preflight_live_test.go:619,863. "
                "Flagged explicitly for Master disposition alongside CLI import live reflection in Gul.)"
            ),
            "appkit_native_file_dialog_manual_click": "unverified (no native AppKit NSOpenPanel/NSSavePanel click; single-file download verified live via /gul.v2.Cockpit/Download)",
            "pre_upgrade_backup_rollback_execution": "not_run (pre-upgrade rev-29/31/35 backups were verified under their respective predecessors; restoring an older backup over a rev-36 profile with a prior binary was not executed in this gate)",
            "real_host_tailscale_serve": "simulated (child-only PATH read-only mock tailscale shim + Chrome --host-resolver-rules)",
            "live_ai_provider_calls": "not_run (ai.enabled: false default; live 3-provider EPIC-012 evidence remains d480e563)",
            "physical_second_device": "not_run",
            "mobile_handset": "not_run",
            "sleep_wake": "not_run",
            "public_release_signing_notarization": "not_run",
        },
        "passed": False,
    }

    try:
        # ==================================================================
        # PILLAR 1: T-015-04-01 — Populated Profile Migration (ALL 3 Predecessors)
        # ==================================================================
        mig_v010, _, _ = populate_and_migrate_predecessor(
            label="v010",
            pred_bin=v010_bin,
            expected_pred_schema=29,
            expect_pred_cockpit_sock=False,
            candidate_bin=candidate_bin,
            work=work,
            used_ports=used_ports,
            hr_env=hr_env,
            secrets_set=secrets_set,
            keep_running=False,
        )
        mig_018, _, _ = populate_and_migrate_predecessor(
            label="e018",
            pred_bin=epic018_bin,
            expected_pred_schema=31,
            expect_pred_cockpit_sock=True,
            candidate_bin=candidate_bin,
            work=work,
            used_ports=used_ports,
            hr_env=hr_env,
            secrets_set=secrets_set,
            keep_running=False,
        )
        mig_012, runner012, st012 = populate_and_migrate_predecessor(
            label="e012",
            pred_bin=epic012_bin,
            expected_pred_schema=35,
            expect_pred_cockpit_sock=True,
            candidate_bin=candidate_bin,
            work=work,
            used_ports=used_ports,
            hr_env=hr_env,
            secrets_set=secrets_set,
            keep_running=True,
        )
        assert runner012 is not None
        all_pids.extend(runner012.pids)
        receipt["T-015-04-01"] = {
            "passed": True,
            "v010_rev29_to_rev36": mig_v010,
            "epic018_rev31_to_rev36": mig_018,
            "epic012_rev35_to_rev36": mig_012,
        }

        hr_port = runner012.port
        hr_sock = runner012.sock
        owner_cred = st012["cand_cred"]
        cred_path = st012["cand_cred_path"]
        project_id = st012["project_id"]
        src_project_id = st012["src_project_id"]
        doc1_id = st012["doc1_id"]
        ver1_id = st012["ver1_id"]
        doc1_title = st012["doc1_title"]
        doc2_id = st012["doc2_id"]
        ver2_id = st012["ver2_id"]
        doc2_title = st012["doc2_title"]

        # ==================================================================
        # PILLAR 2: T-015-04-02 — Real Gul-Only Walkthrough on Migrated Profile
        # ==================================================================
        uds_proxy = CountingUDSProxy(px_sock, hr_sock)
        uds_proxy.start()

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

        # Wait for gul diagnose --json.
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
            hdrs["Host"] = host_override or f"127.0.0.1:{gul_port}"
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
        desktop_cred = boot["desktopCredential"]
        setup_cred = boot["setupCredential"]
        gul_lib_origin = boot["libraryOrigin"]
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
        gul_rpc("/gul.v2.AuthService/FirstRunSetup", {"password": pw_b64}, headers={**desktop_base_hdrs, "X-Gul-Setup": setup_cred})
        _, login_body, login_hdrs = gul_rpc("/gul.v2.AuthService/Login", {"password": pw_b64}, headers=desktop_base_hdrs)
        desktop_cookie = login_hdrs["set-cookie"].split(";", 1)[0]
        desktop_csrf = login_body["session"]["csrfToken"]
        secrets_set.update({desktop_cookie, desktop_csrf})
        desktop_auth_hdrs = {**desktop_base_hdrs, "Cookie": desktop_cookie, "X-Gul-CSRF": desktop_csrf}

        # Register Gul's local + remote shell origins through Haeryong CLI.
        so_path = work / "shell-origins.json"
        so_path.write_text(json.dumps({
            "shell_origins": [
                {"origin": gul_lib_origin, "scope": "local", "reader_route_template": READER_ROUTE},
                {"origin": gul_remote_origin, "scope": "remote", "reader_route_template": READER_ROUTE},
            ]
        }), encoding="utf-8")
        so_plan = runner012.cli(
            candidate_bin,
            ["config", "plan", str(so_path), "--operation-id", str(uuid.uuid4())],
            cred_path=cred_path,
        )["data"]["result"]
        runner012.cli(
            candidate_bin,
            [
                "config", "apply", so_plan["plan_id"],
                "--expected-config-revision", str(so_plan["base_config_revision"]),
                "--confirmed",
                "--operation-id", str(uuid.uuid4()),
            ],
            cred_path=cred_path,
        )

        # Register Haeryong tool in Gul via root locator (kind: root -> resolves <root>/cockpit/api.sock).
        _, tools_before, _ = gul_rpc("/gul.v2.SettingsService/ListTools", {}, headers=desktop_auth_hdrs)
        gul_rpc(
            "/gul.v2.SettingsService/SaveTool",
            {
                "expectedRevision": int(tools_before.get("revision", 1)),
                "registration": {
                    "toolId": "haeryong",
                    "enabled": True,
                    "remote": True,
                    "locator": {"kind": "root", "path": str(px_dir), "profile": runner012.profile},
                    "pin": {"kind": "digest", "value": "sha256:" + PINNED_SCHEMA_SHA},
                },
            },
            headers=desktop_auth_hdrs,
        )
        _, tools_after, _ = gul_rpc("/gul.v2.SettingsService/ListTools", {}, headers=desktop_auth_hdrs)
        hr_tool = next(t for t in tools_after.get("tools", []) if t.get("registration", {}).get("toolId") == "haeryong")
        assert hr_tool.get("health") == "compatible" or (
            isinstance(hr_tool.get("health"), dict) and hr_tool["health"].get("status") == "compatible"
        ), hr_tool

        # R3: Live runtime proof that headless `gul serve` exposes zero non-AppKit directory import entrypoint!
        # Space mutation probes >0.5s apart to stay inside Gul's 2-req/s desktop mutation token bucket.
        _, panel_bootstrap_caps, _ = gul_rpc("/gul.v2.LibraryPanel/GetBootstrap", {"workspace": ""}, headers=desktop_auth_hdrs)
        time.sleep(0.6)
        st_ni, ni_body, _ = gul_rpc(
            "/gul.v2.LibraryPanel/NativeImport",
            {"workspace": "", "project_id": project_id, "title": "Probe"},
            headers=desktop_auth_hdrs,
            expect_status=None,
        )
        time.sleep(0.6)
        st_inv_up, inv_up_body, _ = gul_rpc(
            "/gul.v2.Cockpit/Invoke",
            {"workspace": "", "tool": "haeryong", "operation": "post-uploads", "arguments": {"body": {}}},
            headers=desktop_auth_hdrs,
            expect_status=None,
        )
        time.sleep(0.6)
        st_con_up, con_up_body, _ = gul_rpc(
            "/gul.v2.Library/Console",
            {"workspace": "", "method": "POST", "path": "/api/v1/uploads", "headers": {"Content-Type": "application/json"}, "body": {}},
            headers=desktop_auth_hdrs,
            expect_status=None,
        )
        assert panel_bootstrap_caps.get("native_import") is False and panel_bootstrap_caps.get("native_picker_available") is False
        assert st_ni == 403 and st_inv_up == 403 and st_con_up in (400, 403), (st_ni, st_inv_up, st_con_up)
        gul_import_boundary_proof = {
            "gul_import_executed": False,
            "reason": "gul_serve_has_zero_non_appkit_import_entrypoint",
            "requires_master_disposition": True,
            "live_desktop_probes": {
                "panel_get_bootstrap": panel_bootstrap_caps,
                "panel_native_import_status": st_ni,
                "panel_native_import_code": (ni_body or {}).get("code") if isinstance(ni_body, dict) else None,
                "cockpit_invoke_post_uploads_status": st_inv_up,
                "cockpit_invoke_post_uploads_code": (inv_up_body or {}).get("code") if isinstance(inv_up_body, dict) else None,
                "library_console_post_uploads_status": st_con_up,
                "library_console_post_uploads_code": (con_up_body or {}).get("code") if isinstance(con_up_body, dict) else None,
            },
            "gul_5624be70_source_proof": [
                "gul/cmd/gul/main_darwin.go:230-236 (LibraryImportPicker/LibrarySavePicker wired ONLY when mode == 'desktop'; nil in 'serve')",
                "gul/internal/delivery/api/library_native.go:114,177 (NativeImport returns 403 when importPicker == nil)",
                "gul/internal/cockpit/router/library_panel.go:54-59,147 (post-uploads/post-imports bound only in libraryPanelPolicies; NativeImport=false when importPicker==false)",
                "gul/internal/cockpit/router/library_reads.go:30-50 & router.go:618 (post-uploads/post-imports absent from HaeryongLibraryPolicies -> Cockpit/Invoke 403)",
                "gul/internal/cockpit/router/library_console.go:30-75 (post-uploads/post-imports absent from consoleRows -> Library/Console refused)",
                "gul/internal/host/cockpit_e32_preflight_live_test.go:619,863 (E32-T2 verified NativeImport in-process with mock LibraryImportPicker)",
            ],
        }

        # Wait briefly for search indexing on migrated Doc 1.
        deadline = time.monotonic() + 20.0
        while time.monotonic() < deadline:
            sst, sbody, _ = http_json(
                hr_port, "GET", f"/api/v1/search?q={urllib.parse.quote(SEARCH_TOKEN)}",
                token=owner_cred["token"], origin=owner_cred["endpoint"],
            )
            if sst == 200 and sbody["data"].get("items"):
                break
            time.sleep(0.2)

        spki_pin = certificate_spki_pin(gul_dir / "localhost.pem")

        def make_pw_cfg(name: str) -> Path:
            udir = work / f"ch-{name}"
            udir.mkdir(mode=0o700, exist_ok=True)
            cfg_p = work / f"{name}.pw.json"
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
                "outputDir": str(work / f"pwo-{name}"),
            }), encoding="utf-8")
            return cfg_p

        local_browser = PlaywrightSession(browser_cli, f"q04loc{gul_port}", make_pw_cfg("loc"), work, secrets_set)
        local_browser.open(gul_local_origin + "/settings")
        chrome_version = local_browser.run("""
          const cdp = await page.context().newCDPSession(page);
          return (await cdp.send('Browser.getVersion')).product;
        """)
        receipt["host"]["chrome_version"] = chrome_version

        _, grant_body, _ = gul_rpc("/gul.v2.Library/Grant", {"workspace": ""}, headers=desktop_auth_hdrs)
        lib_grant = grant_body["grant"]
        secrets_set.add(lib_grant)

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
            window.__q04Events = {consoleEvents: 0, resyncCount: 0, last409: null};
            const origFetch = window.fetch;
            window.fetch = async function(inputArg, opts) {
              const url = typeof inputArg === 'string' ? inputArg : inputArg.url;
              const resp = await origFetch.call(this, inputArg, opts);
              if (resp.status === 409) {
                const txt = await resp.clone().text().catch(() => '');
                window.__q04Events.last409 = {url, reqBody: opts && typeof opts.body === 'string' ? opts.body.slice(0, 400) : null, respBody: txt.slice(0, 400)};
              }
              if (url.includes('/gul.v2.Library/ConsoleEvents')) {
                window.__q04Events.consoleEvents++;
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
                        if (frame.includes('resync.required') || frame.includes('epoch_changed')) {
                          window.__q04Events.resyncCount++;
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

        # Step 2a: Local Gul walkthrough
        gul_note_text = "Real Gul E15-04 migrated walkthrough note"
        t02_local = local_browser.run("""
          const hrShellHtmlHits = [];
          const hrOrigin = 'http://127.0.0.1:' + input.hrPort;
          const onResp = async r => {
            const u = r.url();
            if (u.startsWith(hrOrigin)) {
              const ct = (await r.headerValue('content-type')) || '';
              if (ct.includes('text/html') && !u.includes('/r/') && !u.includes('/rd/')) {
                hrShellHtmlHits.push({url: u, status: r.status(), ct});
              }
            }
          };
          page.context().on('response', onResp);
          try {
            // 1. Library listing shows both migrated documents
            await page.goto(input.origin + '/cockpit/library');
            await page.getByRole('heading', {name: '라이브러리', exact: true}).waitFor();
            await page.getByTestId('library-document').filter({hasText: input.doc1Title}).first().waitFor();
            await page.getByTestId('library-document').filter({hasText: input.doc2Title}).first().waitFor();
            const listedCount = await page.getByTestId('library-document').count();

            // 2. Search in Gul (positive match on migrated Doc 1, negative exclusion of Doc 2)
            const searchPanel = page.locator('section.library-panel').filter({
              has: page.getByRole('heading', {name: '라이브러리 검색', exact: true}),
            });
            const searchForm = searchPanel.getByRole('search');
            await searchForm.getByLabel('검색어').fill(input.token);
            const searchRespP = page.waitForResponse(r =>
              r.url().endsWith('/gul.v2.Library/Console') &&
              r.request().postDataJSON()?.method === 'GET' &&
              String(r.request().postDataJSON()?.path || '').startsWith('/api/v1/search')
            );
            await searchForm.getByRole('button', {name: '라이브러리 검색', exact: true}).click();
            const searchResp = await searchRespP;
            const searchBody = await searchResp.json();
            await searchPanel.getByRole('status').waitFor();
            const searchItems = Array.isArray(searchBody?.data?.items) ? searchBody.data.items : [];
            const searchDocIds = searchItems.map(i => i.document_id);
            const searchOk = (
              searchResp.status() === 200 &&
              searchDocIds.length >= 1 &&
              searchDocIds.every(id => id === input.doc1Id) &&
              !searchDocIds.includes(input.doc2Id)
            );

            // 3. Settings (Retention visible in Gul desktop panel)
            await page.getByRole('button', {name: 'Haeryong 설정', exact: true}).click();
            await page.getByRole('heading', {name: 'Haeryong 설정', exact: true}).waitFor();
            const retentionTrashVal = await page.getByLabel('휴지통 보관 기간').inputValue();
            const retentionBackupsVal = await page.getByLabel('백업 보관 기간').inputValue();
            const retentionAutoPurge = await page.getByLabel('자동 영구 삭제').isChecked();

            // 4. Multi-page opaque-sandbox Reader in Gul local library origin
            const viewerPage = await page.context().newPage();
            let readerObs;
            try {
              const viewUrl = input.libOrigin + '/cockpit/library/view?document_id=' + input.doc1Id + '&version_id=' + input.ver1Id + '&page=index.html';
              await viewerPage.goto(viewUrl);
              await viewerPage.locator('[data-library-ready]').waitFor();
              const frame = viewerPage.frameLocator('iframe.library-viewer-frame');
              await frame.locator('#sec-1').waitFor();
              await frame.locator('#worker-proof').filter({hasText: 'module+worker-ok:go'}).waitFor();
              await frame.frameLocator('#nested').locator('#nested-ok').filter({hasText: 'Nested Hydrated OK'}).waitFor();
              const firstProbe = await frame.locator('body').evaluate(() => ({
                opaqueOrigin: window.origin === 'null',
                workerText: document.querySelector('#worker-proof')?.textContent || '',
              }));
              await frame.locator('#go-detail').click();
              await frame.locator('#detail-heading').filter({hasText: 'Migrated Detail Page'}).waitFor();
              const secondHeading = await frame.locator('#detail-heading').textContent();
              const sandboxAttr = await viewerPage.locator('iframe.library-viewer-frame').getAttribute('sandbox');
              readerObs = {
                opaqueOrigin: firstProbe.opaqueOrigin,
                workerText: firstProbe.workerText,
                nestedHydrated: true,
                secondPageHeading: secondHeading,
                sandboxAttr,
              };
            } finally {
              await viewerPage.close();
            }

            // 5. Personal-state writes in Gul Reader on migrated Doc 1: Review transition, Revisit toggle, Note creation
            await page.goto(input.origin + '/cockpit/library/reader?document_id=' + input.doc1Id + '&version_id=' + input.ver1Id);
            await page.getByRole('button', {name: '검토', exact: true}).click();
            await page.getByText('검토 상태: reviewed', {exact: true}).waitFor();
            await page.waitForTimeout(550);
            const revRespP = page.waitForResponse(r =>
              r.url().endsWith('/gul.v2.Library/Console') &&
              r.request().postDataJSON()?.method === 'PUT' &&
              r.request().postDataJSON()?.path?.endsWith('/review')
            );
            await page.getByRole('button', {name: '다시 검토', exact: true}).click();
            const revStatus = (await revRespP).status();
            await page.getByText('검토 상태: reviewing', {exact: true}).waitFor();

            await page.waitForTimeout(550);
            await page.getByRole('button', {name: '다시 보기', exact: true}).click();
            await page.getByText('다시 볼 문서 표시: 켜짐', {exact: true}).waitFor();
            const rvRespP = page.waitForResponse(r =>
              r.url().endsWith('/gul.v2.Library/Console') &&
              r.request().postDataJSON()?.method === 'PUT' &&
              r.request().postDataJSON()?.path?.endsWith('/revisit')
            );
            await page.getByRole('button', {name: '다시 보기 해제', exact: true}).click();
            const rvStatus = (await rvRespP).status();
            await page.getByText('다시 볼 문서 표시: 꺼짐', {exact: true}).waitFor();

            await page.waitForTimeout(550);
            await page.getByRole('button', {name: '메모', exact: true}).click();
            const notesPanel = page.locator('.library-panel').filter({has: page.getByRole('heading', {name: '메모', exact: true})});
            await notesPanel.getByLabel('새 메모').fill(input.noteText);
            const noteRespP = page.waitForResponse(r =>
              r.url().endsWith('/gul.v2.Library/Console') &&
              r.request().postDataJSON()?.method === 'POST' &&
              r.request().postDataJSON()?.path?.endsWith('/annotations')
            );
            await notesPanel.getByRole('button', {name: '메모 저장', exact: true}).click();
            const noteStatus = (await noteRespP).status();
            await notesPanel.getByText(input.noteText, {exact: true}).waitFor();

            // 6. EPIC-012 Wiki Manager surface visibility in Gul (local)
            await page.goto(input.origin + '/cockpit/library/wiki');
            await page.locator('[data-wiki-manager-state="local"]').waitFor();
            const wmHeading = await page.getByRole('heading', {name: 'Wiki Manager (EPIC-012)', exact: true}).isVisible();
            await page.getByRole('tab', {name: '실행 및 게이트 감사'}).click();
            await page.waitForTimeout(300);
            await page.getByRole('tab', {name: '제안 및 승인'}).click();
            await page.waitForTimeout(300);
            await page.getByRole('tab', {name: '프로바이더'}).click();
            await page.waitForTimeout(300);
            const wmProviderCards = await page.locator('[data-provider-id]').count();

            // 7. Lifecycle change (Trash) on Doc 2 with Haeryong impact plan shown in Gul + explicit step-up tracking (no empty catch!)
            await page.goto(input.origin + '/cockpit/library/reader?document_id=' + input.doc2Id + '&version_id=' + input.ver2Id);
            await page.getByRole('button', {name: '관리', exact: true}).click();
            await page.waitForTimeout(550);
            await page.getByRole('button', {name: '휴지통으로 이동', exact: true}).click();

            const stepUpForm = page.locator('form[aria-label="비밀번호 확인"]');
            const impactText = page.getByText('active → trash', {exact: true});
            const firstOutcome = await Promise.race([
              stepUpForm.waitFor({state: 'visible', timeout: 10000}).then(() => 'step_up'),
              impactText.waitFor({state: 'visible', timeout: 10000}).then(() => 'impact'),
            ]);
            let stepUpPromptShown = false;
            let stepUpVerified = false;
            let previewButtonClicked = false;
            if (firstOutcome === 'step_up') {
              stepUpPromptShown = true;
              await stepUpForm.locator('input[type="password"]').fill(input.password);
              await stepUpForm.getByRole('button', {name: '비밀번호 확인', exact: true}).click();
              await stepUpForm.waitFor({state: 'hidden', timeout: 10000});
              stepUpVerified = true;
              const previewBtn = page.getByRole('button', {name: '휴지통 이동 영향 확인', exact: true});
              await previewBtn.waitFor({state: 'visible', timeout: 10000});
              await previewBtn.click();
              previewButtonClicked = true;
            }
            await impactText.waitFor({state: 'visible', timeout: 15000});
            const impactShown = await impactText.isVisible();
            await page.waitForTimeout(550);
            await page.getByRole('button', {name: '이 계획으로 휴지통 이동', exact: true}).click();
            await page.getByRole('heading', {name: '라이브러리', exact: true}).waitFor({timeout: 15000});
            await page.waitForTimeout(550);
            await page.getByRole('button', {name: '휴지통', exact: true}).click();
            await page.getByRole('heading', {name: '휴지통', exact: true}).waitFor();
            const doc2InTrash = await page.locator('section.library-panel').getByText(input.doc2Title).isVisible();

            return {
              hrShellHtmlHits,
              listedCount,
              searchOk,
              searchDocIds,
              retention: {
                trash: retentionTrashVal,
                backups: retentionBackupsVal,
                autoPurgeEnabled: retentionAutoPurge,
              },
              readerObs,
              personalWrites: {
                reviewStatus: revStatus,
                reviewState: 'reviewing',
                revisitStatus: rvStatus,
                revisitFlag: false,
                noteStatus,
              },
              wikiManager: {
                localState: 'local',
                headingVisible: wmHeading,
                providerCardCount: wmProviderCards,
              },
              lifecycleTrash: {
                stepUpPromptShown,
                stepUpVerified,
                previewButtonClicked,
                impactPlanShownInGul: impactShown,
                doc2InGulTrash: doc2InTrash,
              },
            };
          } finally {
            page.context().off('response', onResp);
          }
        """, {
            "origin": gul_local_origin,
            "libOrigin": gul_lib_origin,
            "hrPort": hr_port,
            "doc1Id": doc1_id,
            "ver1Id": ver1_id,
            "doc1Title": doc1_title,
            "doc2Id": doc2_id,
            "ver2Id": ver2_id,
            "doc2Title": doc2_title,
            "token": SEARCH_TOKEN,
            "noteText": gul_note_text,
            "password": gul_password,
        }, timeout=150)

        assert t02_local["hrShellHtmlHits"] == [], t02_local["hrShellHtmlHits"]
        assert t02_local["listedCount"] == 2, t02_local
        assert t02_local["searchOk"] is True, t02_local
        assert t02_local["retention"] == {"trash": "14d", "backups": "30d", "autoPurgeEnabled": True}, t02_local["retention"]
        assert t02_local["readerObs"]["opaqueOrigin"] is True
        assert t02_local["readerObs"]["workerText"] == "module+worker-ok:go"
        assert t02_local["readerObs"]["secondPageHeading"] == "Migrated Detail Page"
        assert t02_local["wikiManager"]["headingVisible"] is True
        assert t02_local["lifecycleTrash"]["stepUpPromptShown"] is True and t02_local["lifecycleTrash"]["stepUpVerified"] is True
        assert t02_local["lifecycleTrash"]["impactPlanShownInGul"] is True and t02_local["lifecycleTrash"]["doc2InGulTrash"] is True

        # Verify personal-state writes & Trash persisted on fresh Haeryong API/CLI reads!
        fresh_rev = runner012.cli(candidate_bin, ["review", "show", "--version", ver1_id], cred_path=cred_path)["data"]
        assert fresh_rev["value"]["state"] == "reviewing", fresh_rev
        fresh_rv = runner012.cli(candidate_bin, ["revisit", "show", "--document", doc1_id], cred_path=cred_path)["data"]
        assert fresh_rv["value"]["flag"] is False, fresh_rv
        _, fresh_notes_body, _ = http_json(hr_port, "GET", f"/api/v1/versions/{ver1_id}/annotations", token=owner_cred["token"], origin=owner_cred["endpoint"])
        assert any(n["body"] == gul_note_text for n in fresh_notes_body["data"]["items"]), fresh_notes_body
        _, trash_body, _ = http_json(hr_port, "GET", "/api/v1/trash", token=owner_cred["token"], origin=owner_cred["endpoint"])
        assert any(t["document_id"] == doc2_id for t in trash_body["data"]["items"]), trash_body

        # Step 2b: Local directory import via CLI -> verify reflected in Gul catalog!
        imp_cli_dir = work / "cli-imported-doc"
        imp_cli_dir.mkdir(mode=0o700)
        (imp_cli_dir / "index.html").write_text(
            "<!doctype html><meta charset=utf-8><title>CLI Imported Local Directory</title>"
            "<h1>CLI Imported Local Directory</h1>",
            encoding="utf-8",
        )
        imp_cli_out = runner012.cli(
            candidate_bin,
            ["import", str(imp_cli_dir), "--project", project_id, "--new-document", "--operation-id", str(uuid.uuid4())],
            cred_path=cred_path,
        )["data"]
        imp_cli_job = runner012.wait_job(owner_cred, imp_cli_out.get("job_id") or imp_cli_out["result"]["job_id"])
        imp_cli_doc_id = imp_cli_job.get("document_id") or (imp_cli_job.get("result") or {}).get("document_id")
        _, imp_cli_doc_body, _ = http_json(hr_port, "GET", f"/api/v1/documents/{imp_cli_doc_id}", token=owner_cred["token"], origin=owner_cred["endpoint"])
        imp_cli_title = imp_cli_doc_body["data"]["title"]
        cli_imp_visible_in_gul = local_browser.run("""
          await page.goto(input.origin + '/cockpit/library');
          await page.getByTestId('library-document').filter({hasText: input.title}).first().waitFor({timeout: 15000});
          return true;
        """, {"origin": gul_local_origin, "title": imp_cli_title})
        assert cli_imp_visible_in_gul is True

        # Step 2c: Remote Gul shell walkthrough
        def create_draft_cli(name: str, html: str) -> dict:
            opened = runner012.cli(
                candidate_bin,
                ["authoring", "open", "--project", project_id, "--operation-id", str(uuid.uuid4())],
                cred_path=cred_path,
                cwd_override=caller_dir,
            )["data"]
            droot = Path(opened["absolute_path"])
            (droot / "index.html").write_text(html, encoding="utf-8")
            lease = work / f"lease-{uuid.uuid4().hex[:8]}.json"
            lease.write_text(json.dumps(opened), encoding="utf-8")
            sub = runner012.cli(
                candidate_bin,
                ["authoring", "submit", "--input", str(lease), "--name", name, "--operation-id", str(uuid.uuid4())],
                cred_path=cred_path,
                cwd_override=caller_dir,
            )["data"]
            draft = sub["draft"]
            deadline = time.monotonic() + 20.0
            while time.monotonic() < deadline:
                dst, dbody, _ = http_json(hr_port, "GET", f"/api/v1/drafts/{draft['draft_id']}", token=owner_cred["token"], origin=owner_cred["endpoint"])
                if dst == 200 and dbody["data"].get("state") == "ready":
                    return dbody["data"]
                time.sleep(0.1)
            return draft

        draft_pub = create_draft_cli(
            "Qualification Remote Publish Draft",
            "<!doctype html><meta charset=utf-8><h1 id=dp-h1>Draft Publish Preview OK</h1>",
        )
        draft_rej = create_draft_cli(
            "Qualification Remote Reject Draft",
            "<!doctype html><meta charset=utf-8><h1 id=dr-h1>Draft Reject Preview OK</h1>",
        )

        remote_browser = PlaywrightSession(browser_cli, f"q04rem{gul_port}", make_pw_cfg("rem"), work, secrets_set)
        remote_browser.open(gul_remote_origin + "/settings")
        remote_browser.run("""
          await page.locator('#login-password').fill(input.password);
          await page.getByRole('button', {name: 'Gul에 로그인', exact: true}).click();
          await page.getByRole('button', {name: 'Gul에 로그인', exact: true}).waitFor({state: 'hidden'});
          return true;
        """, {"password": gul_password})

        t02_remote = remote_browser.run("""
          const hrShellHtmlHits = [];
          const hrOrigin = 'http://127.0.0.1:' + input.hrPort;
          const onResp = async r => {
            const u = r.url();
            if (u.startsWith(hrOrigin)) {
              const ct = (await r.headerValue('content-type')) || '';
              if (ct.includes('text/html') && !u.includes('/r/') && !u.includes('/rd/')) {
                hrShellHtmlHits.push({url: u, status: r.status(), ct});
              }
            }
          };
          page.context().on('response', onResp);
          try {
            // 1. Single-file attachment download through Gul Reader Files drawer + /gul.v2.Cockpit/Download
            await page.goto(input.origin + '/cockpit/library/reader?document_id=' + input.doc1Id + '&version_id=' + input.ver1Id + '&page=index.html');
            await page.locator('[data-library-ready]').waitFor({timeout: 20000});
            await page.getByRole('button', {name: '파일', exact: true}).click();
            await page.getByRole('button', {name: 'notes.txt', exact: true}).waitFor({timeout: 10000});
            const dlResp = await page.evaluate(async ({verId}) => {
              const base = {'Content-Type': 'application/json', 'X-Gul-Request': '1', 'Connect-Protocol-Version': '1'};
              const sess = await (await fetch('/gul.v2.AuthService/GetSession', {method: 'POST', headers: base, body: '{}'})).json();
              const r = await fetch('/gul.v2.Cockpit/Download', {
                method: 'POST',
                headers: {...base, 'X-Gul-CSRF': sess.session.csrfToken},
                body: JSON.stringify({
                  workspace: '',
                  tool: 'haeryong',
                  operation: 'library-file',
                  arguments: {params: {id: verId}, query: {path: 'notes.txt'}},
                }),
              });
              const txt = await r.text();
              return {
                status: r.status,
                disposition: r.headers.get('content-disposition'),
                nosniff: r.headers.get('x-content-type-options'),
                body: txt,
              };
            }, {verId: input.ver1Id});

            // 2. Remote Draft A Preview (/rd/) + Publish
            await page.goto(input.origin + '/cockpit/library/drafts/' + input.draftPubId);
            const pubIframe = page.locator('iframe.library-viewer-frame');
            await pubIframe.waitFor({timeout: 15000});
            const rdPubSrc = await pubIframe.getAttribute('src');
            await page.frameLocator('iframe.library-viewer-frame').locator('#dp-h1').waitFor({timeout: 10000});
            await page.locator('[data-library-ready]').waitFor({timeout: 12000});
            await page.waitForTimeout(550);
            await page.getByRole('button', {name: '발행', exact: true}).click();
            const pubDlg = page.getByRole('alertdialog', {name: '초안 발행 확인'});
            await pubDlg.waitFor();
            await pubDlg.getByRole('button', {name: '확인', exact: true}).click();
            await page.locator('[data-draft-state=published]').waitFor();
            const postPubRdStatus = await page.evaluate(async u => (await fetch(u)).status, rdPubSrc);

            // 3. Remote Draft B Preview (/rd/) + Reject
            await page.goto(input.origin + '/cockpit/library/drafts/' + input.draftRejId);
            const rejIframe = page.locator('iframe.library-viewer-frame');
            await rejIframe.waitFor({timeout: 15000});
            const rdRejSrc = await rejIframe.getAttribute('src');
            await page.frameLocator('iframe.library-viewer-frame').locator('#dr-h1').waitFor({timeout: 10000});
            await page.locator('[data-library-ready]').waitFor({timeout: 12000});
            await page.waitForTimeout(550);
            await page.getByRole('button', {name: '거부', exact: true}).click();
            const rejDlg = page.getByRole('alertdialog', {name: '초안 거부 확인'});
            await rejDlg.waitFor();
            await rejDlg.getByRole('button', {name: '확인', exact: true}).click();
            await page.locator('[data-draft-state=rejected]').waitFor();

            // 4. Remote Wiki Manager blocked cleanly
            await page.waitForTimeout(700);
            await page.goto(input.origin + '/cockpit/library/wiki');
            await page.locator('[data-wiki-manager-state]:not([data-wiki-manager-state="checking"])').waitFor({timeout: 15000});
            const wmRemoteState = await page.locator('[data-wiki-manager-state]').getAttribute('data-wiki-manager-state');
            const wmRemoteProvidersStatus = await page.evaluate(async () => {
              const base = {'Content-Type': 'application/json', 'X-Gul-Request': '1', 'Connect-Protocol-Version': '1'};
              const sess = await (await fetch('/gul.v2.AuthService/GetSession', {method: 'POST', headers: base, body: '{}'})).json();
              const r = await fetch('/gul.v2.LibraryManager/GetProviders', {
                method: 'POST',
                headers: {...base, 'X-Gul-CSRF': sess.session.csrfToken},
                body: JSON.stringify({workspace: ''}),
              });
              return r.status;
            });

            return {
              hrShellHtmlHits,
              attachmentDownload: dlResp,
              draftPubRdRendered: Boolean(rdPubSrc && rdPubSrc.includes('/rd/')),
              draftPubHandshakeReady: true,
              postPubRdStatus,
              draftRejRdRendered: Boolean(rdRejSrc && rdRejSrc.includes('/rd/')),
              draftRejHandshakeReady: true,
              remoteWikiManagerState: wmRemoteState,
              remoteWikiManagerProvidersStatus: wmRemoteProvidersStatus,
            };
          } finally {
            page.context().off('response', onResp);
          }
        """, {
            "origin": gul_remote_origin,
            "hrPort": hr_port,
            "doc1Id": doc1_id,
            "ver1Id": ver1_id,
            "draftPubId": draft_pub["draft_id"],
            "draftRejId": draft_rej["draft_id"],
        }, timeout=120)

        assert t02_remote["hrShellHtmlHits"] == []
        assert t02_remote["attachmentDownload"]["status"] == 200
        assert "attachment" in (t02_remote["attachmentDownload"]["disposition"] or "")
        assert t02_remote["attachmentDownload"]["nosniff"] == "nosniff"
        assert t02_remote["attachmentDownload"]["body"].encode("utf-8") == st012["doc1_files"]["notes.txt"]
        assert t02_remote["postPubRdStatus"] == 403
        assert t02_remote["remoteWikiManagerProvidersStatus"] == 403, t02_remote

        uds_before_deny = uds_proxy.count()
        gul_remote_denies = remote_browser.run("""
          return await page.evaluate(async ({draftId, verId, projId}) => {
            const base = {'Content-Type': 'application/json', 'X-Gul-Request': '1', 'Connect-Protocol-Version': '1'};
            const sess = await (await fetch('/gul.v2.AuthService/GetSession', {method: 'POST', headers: base, body: '{}'})).json();
            const hdrs = {...base, 'X-Gul-CSRF': sess.session.csrfToken};
            const consoleCall = async (method, path, body) => (await fetch('/gul.v2.Library/Console', {
              method: 'POST', headers: hdrs,
              body: JSON.stringify({workspace: '', method, path, headers: {'Content-Type': 'application/json', 'Idempotency-Key': crypto.randomUUID()}, body}),
            })).status;
            const panelCall = async (method, body) => (await fetch('/gul.v2.LibraryPanel/' + method, {
              method: 'POST', headers: hdrs, body: JSON.stringify(body),
            })).status;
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
            return out;
          }, input);
        """, {"draftId": draft_rej["draft_id"], "verId": ver1_id, "projId": project_id})
        uds_delta_deny = uds_proxy.count() - uds_before_deny
        assert all(v == 403 for v in gul_remote_denies.values()), gul_remote_denies
        assert uds_delta_deny == 0, f"expected 0 upstream UDS calls on remote 403, got {uds_delta_deny}"

        direct_uds_denies = {}
        for lbl, m, p, b, eh in (
            ("patch_draft", "PATCH", f"/api/v1/drafts/{draft_rej['draft_id']}", {"action": "reject"}, {}),
            ("post_contexts", "POST", f"/api/v1/contexts?version_id={ver1_id}&input=direct", b"denied", {"Content-Type": "text/plain"}),
            ("post_uploads", "POST", "/api/v1/uploads", {}, {}),
            ("admin_config_plans", "POST", "/api/v1/configuration/plans", {}, {}),
        ):
            st, body, _ = uds_call(hr_sock, m, p, body=b, headers={"Aquarium-Origin": "remote", "Idempotency-Key": str(uuid.uuid4()), **eh})
            assert st == 403 and body["error"]["code"] == "FORBIDDEN", (lbl, st, body)
            direct_uds_denies[lbl] = {"status": st, "code": body["error"]["code"]}

        receipt["T-015-04-02"] = {
            "passed": True,
            "zero_haeryong_served_html_shell_pages": True,
            "gul_diagnose": {
                "ok": diag_report.get("ok"),
                "bound_status": diag_report.get("bound", {}).get("status"),
                "local_delivery_status": diag_report.get("local_delivery", {}).get("status"),
            },
            "gul_import_boundary_proof": gul_import_boundary_proof,
            "local_walkthrough": {k: v for k, v in t02_local.items() if k != "hrShellHtmlHits"},
            "cli_local_import_reflected_in_gul": cli_imp_visible_in_gul,
            "remote_walkthrough": {
                "attachment_download_status": t02_remote["attachmentDownload"]["status"],
                "attachment_download_bytes_exact": True,
                "draft_pub_rd_handshake_ready": t02_remote["draftPubHandshakeReady"],
                "post_publish_rd_status": t02_remote["postPubRdStatus"],
                "draft_rej_rd_handshake_ready": t02_remote["draftRejHandshakeReady"],
                "remote_wiki_manager_state": t02_remote["remoteWikiManagerState"],
                "remote_wiki_manager_providers_status": t02_remote["remoteWikiManagerProvidersStatus"],
                "gul_remote_403_statuses": gul_remote_denies,
                "gul_remote_403_upstream_uds_calls": uds_delta_deny,
                "direct_uds_remote_403": direct_uds_denies,
            },
        }

        # ==================================================================
        # PILLAR 3: T-015-04-03 — Service-Side Set + Backup, Export, Protected
        #           Restore with Invalidation & Gul Re-Access
        # ==================================================================
        skill_path = REPO / "skills" / "use-haeryong" / "SKILL.md"
        skill_sha = sha256_file(skill_path)
        assert cand_ver["skill"] == "1.4.1" and cand_ver["skill_sha256"] == skill_sha

        cli_status = runner012.cli(candidate_bin, ["status"], cred_path=cred_path)["data"]
        cli_docs = runner012.cli(candidate_bin, ["documents", "list"], cred_path=cred_path)["data"]
        cli_search = runner012.cli(candidate_bin, ["search", "--query", SEARCH_TOKEN], cred_path=cred_path)["data"]
        assert cli_search["items"] and cli_search["items"][0]["document_id"] == doc1_id
        cli_rev_hist = runner012.cli(candidate_bin, ["review", "history", "--version", ver1_id], cred_path=cred_path)["data"]
        assert len(cli_rev_hist["items"]) >= 3

        # R5: Assert actual fields on `sources status`, run BOTH `evidence show` AND `assessments list`!
        cli_src_status = runner012.cli(candidate_bin, ["sources", "status", "--project", src_project_id], cred_path=cred_path)["data"]
        src_items = cli_src_status.get("sources") or cli_src_status.get("items") or []
        matched_src = next((s for s in src_items if s.get("source_id") == st012["source_id"]), None)
        assert matched_src is not None, cli_src_status
        assert matched_src.get("kind") == "files", matched_src
        assert matched_src.get("retention_mode") == "selected_snapshot", matched_src

        cli_ev_show = runner012.cli(
            candidate_bin, ["evidence", "show", "--version", ver1_id, "--evidence", "ev-1"], cred_path=cred_path
        )["data"]
        authored_ev = cli_ev_show.get("authored") or cli_ev_show
        assert authored_ev.get("id") == "ev-1" or cli_ev_show.get("evidence_id") == "ev-1", cli_ev_show
        assert authored_ev.get("path") == "snap/spec.txt" and authored_ev.get("capture_status") == "verified", cli_ev_show

        cli_assessments = runner012.cli(candidate_bin, ["assessments", "list", "--version", ver1_id], cred_path=cred_path)["data"]
        assert "items" in cli_assessments, cli_assessments

        cli_ret = runner012.cli(candidate_bin, ["retention", "status"], cred_path=cred_path)["data"]
        ret_auto = cli_ret.get("auto_purge_enabled")
        if ret_auto is None and isinstance(cli_ret.get("policy"), dict):
            ret_auto = cli_ret["policy"].get("auto_purge_enabled")
        assert ret_auto is True, cli_ret

        # CLI-retained archive -> restore lifecycle on Doc 1
        _, d1_now, _ = http_json(hr_port, "GET", f"/api/v1/documents/{doc1_id}", token=owner_cred["token"], origin=owner_cred["endpoint"])
        arch_raw = runner012.cli(
            candidate_bin,
            ["lifecycle", "plan", "--document", doc1_id, "--action", "archive", "--expected-revision", str(d1_now["data"]["revision"])],
            cred_path=cred_path,
        )["data"]
        arch_plan = arch_raw.get("result") or arch_raw
        arch_commit = runner012.cli(
            candidate_bin,
            ["lifecycle", "commit", arch_plan["plan_id"], "--expected-revision", str(arch_plan["expected_revision"]), "--confirm"],
            cred_path=cred_path,
        )["data"]["result"]
        assert arch_commit["lifecycle"] == "archived", arch_commit
        _, d1_arch, _ = http_json(hr_port, "GET", f"/api/v1/documents/{doc1_id}", token=owner_cred["token"], origin=owner_cred["endpoint"])
        unarch_raw = runner012.cli(
            candidate_bin,
            ["lifecycle", "plan", "--document", doc1_id, "--action", "restore", "--expected-revision", str(d1_arch["data"]["revision"])],
            cred_path=cred_path,
        )["data"]
        unarch_plan = unarch_raw.get("result") or unarch_raw
        unarch_commit = runner012.cli(
            candidate_bin,
            ["lifecycle", "commit", unarch_plan["plan_id"], "--expected-revision", str(unarch_plan["expected_revision"]), "--confirm"],
            cred_path=cred_path,
        )["data"]["result"]
        assert unarch_commit["lifecycle"] == "active", unarch_commit

        # Workflow grants
        wf_in = work / "workflow-grant.json"
        wf_in.write_text(json.dumps({
            "workflow": "generation",
            "project_id": project_id,
            "provider_id": "codex",
            "source_selection": {},
        }), encoding="utf-8")
        grant_res = runner012.cli(
            candidate_bin,
            ["auth", "grant", "create", "--input", str(wf_in), "--operation-id", str(uuid.uuid4())],
            cred_path=cred_path,
        )["data"]
        grant_cred = json.loads(Path(grant_res["credential_path"]).read_text(encoding="utf-8"))
        secrets_set.add(grant_cred["token"])
        st_wf_self, _, _ = http_json(hr_port, "GET", "/api/v1/session", token=grant_cred["token"], origin=grant_cred["endpoint"])
        st_wf_owner, _, _ = http_json(hr_port, "GET", "/api/v1/sessions", token=grant_cred["token"], origin=grant_cred["endpoint"])
        assert st_wf_self == 200 and st_wf_owner == 403, (st_wf_self, st_wf_owner)
        runner012.cli(candidate_bin, ["auth", "grant", "revoke", grant_res["workflow_binding_id"]], cred_path=cred_path)
        st_wf_revoked, _, _ = http_json(hr_port, "GET", "/api/v1/session", token=grant_cred["token"], origin=grant_cred["endpoint"])
        assert st_wf_revoked == 401, st_wf_revoked

        # Local authoring + CLI drafts replace + publish
        auth_draft = create_draft_cli(
            "CLI Local Authoring Draft",
            "<!doctype html><meta charset=utf-8><h1>Initial Local Draft</h1>",
        )
        rep_dir = work / "draft-replace-tree"
        rep_dir.mkdir(mode=0o700)
        (rep_dir / "index.html").write_text("<!doctype html><meta charset=utf-8><h1>Replaced Local Draft</h1>", encoding="utf-8")
        runner012.cli(
            candidate_bin,
            ["drafts", "replace", auth_draft["draft_id"], "--input", str(rep_dir), "--operation-id", str(uuid.uuid4())],
            cred_path=cred_path,
        )
        runner012.cli(
            candidate_bin,
            ["drafts", "publish", auth_draft["draft_id"], "--operation-id", str(uuid.uuid4())],
            cred_path=cred_path,
        )
        pub_draft_view = runner012.cli(candidate_bin, ["drafts", "show", auth_draft["draft_id"]], cred_path=cred_path)["data"]
        assert pub_draft_view["state"] == "published", pub_draft_view

        # Wait for any background derived_index jobs from recent publishes to reach terminal state
        # before taking the coherent rev-36 backup so restore doesn't inherit a paused mid-flight job.
        settle_deadline = time.monotonic() + 20.0
        while time.monotonic() < settle_deadline:
            _, jlist_body, _ = http_json(hr_port, "GET", "/api/v1/jobs?limit=50", token=owner_cred["token"], origin=owner_cred["endpoint"])
            active_jobs = [j for j in jlist_body["data"]["items"] if j.get("state") not in ("completed", "failed", "cancelled")]
            if not active_jobs:
                break
            time.sleep(0.2)

        # Coherent rev-36 host-local backup + verify AND portable directory + ZIP export + verify
        rev36_backup_root = work / "rev36-backups"
        rev36_backup_root.mkdir(mode=0o700)
        b36 = runner012.cli(
            candidate_bin,
            ["backup", "create", "--destination", str(rev36_backup_root), "--operation-id", str(uuid.uuid4())],
            cred_path=cred_path,
        )["data"]["result"]
        runner012.wait_job(owner_cred, b36["job_id"])
        rev36_backup_set = rev36_backup_root / b36["set_id"]
        b36_verify = runner012.cli(candidate_bin, ["backup", "verify", "--input", str(rev36_backup_set)])["data"]
        assert b36_verify.get("valid") is True or b36_verify.get("verified") is True, b36_verify

        exp_dir = work / "export-dir"
        exp_dir_out = runner012.cli(
            candidate_bin,
            ["export", "create", "--version", ver1_id, "--format", "directory", "--destination", str(exp_dir), "--records", "review,notes,references", "--operation-id", str(uuid.uuid4())],
            cred_path=cred_path,
        )["data"]["result"]
        runner012.wait_job(owner_cred, exp_dir_out["job_id"])
        exp_dir_verify = runner012.cli(candidate_bin, ["export", "verify", "--input", str(exp_dir)])["data"]
        assert exp_dir_verify.get("valid") is True, exp_dir_verify
        found_exported_notes = list(exp_dir.rglob("notes.txt"))
        assert found_exported_notes and found_exported_notes[0].read_bytes() == st012["doc1_files"]["notes.txt"]

        exp_zip = work / "export-v1.zip"
        exp_zip_out = runner012.cli(
            candidate_bin,
            ["export", "create", "--version", ver1_id, "--format", "zip", "--destination", str(exp_zip), "--records", "review,notes,references", "--operation-id", str(uuid.uuid4())],
            cred_path=cred_path,
        )["data"]["result"]
        runner012.wait_job(owner_cred, exp_zip_out["job_id"])
        exp_zip_verify = runner012.cli(candidate_bin, ["export", "verify", "--input", str(exp_zip)])["data"]
        assert exp_zip_verify.get("valid") is True, exp_zip_verify
        with zipfile.ZipFile(exp_zip, "r") as zf:
            notes_entry = next(n for n in zf.namelist() if n.endswith("notes.txt"))
            assert zf.read(notes_entry) == st012["doc1_files"]["notes.txt"]

        # Protected offline restore with invalidation & Gul re-access
        st_cap0, cap0, _ = uds_call(hr_sock, "GET", "/api/v1/capabilities")
        assert st_cap0 == 200
        old_stream_epoch = cap0["data"]["stream_epoch"]

        pre_restore_r_src = remote_browser.run("""
          await page.goto(input.origin + '/cockpit/library/reader?document_id=' + input.doc1Id + '&version_id=' + input.ver1Id + '&page=index.html');
          await page.locator('[data-library-ready]').waitFor({timeout: 20000});
          return await page.locator('iframe.library-viewer-frame').getAttribute('src');
        """, {"origin": gul_remote_origin, "doc1Id": doc1_id, "ver1Id": ver1_id})
        secrets_set.add(pre_restore_r_src)
        pre_restore_r_path = urllib.parse.urlsplit(pre_restore_r_src).path
        assert pre_restore_r_path.startswith("/r/")
        st_r_before, _, _ = http_json(hr_port, "GET", pre_restore_r_path, raw=True)
        assert st_r_before == 200, st_r_before

        trans_dir = work / "post-backup-transient"
        trans_dir.mkdir(mode=0o700)
        (trans_dir / "index.html").write_text(
            "<!doctype html><meta charset=utf-8><title>Transient Pre-Restore Doc</title><h1>Transient</h1>",
            encoding="utf-8",
        )
        trans_imp = runner012.cli(
            candidate_bin,
            ["import", str(trans_dir), "--project", project_id, "--new-document", "--operation-id", str(uuid.uuid4())],
            cred_path=cred_path,
        )["data"]
        trans_job = runner012.wait_job(owner_cred, trans_imp.get("job_id") or trans_imp["result"]["job_id"])
        trans_doc_id = trans_job.get("document_id") or (trans_job.get("result") or {}).get("document_id")
        _, trans_doc_body, _ = http_json(hr_port, "GET", f"/api/v1/documents/{trans_doc_id}", token=owner_cred["token"], origin=owner_cred["endpoint"])
        trans_title = trans_doc_body["data"]["title"]
        local_browser.run("""
          await page.goto(input.origin + '/cockpit/library');
          await page.getByTestId('library-document').filter({hasText: input.transTitle}).first().waitFor({timeout: 20000});
          await page.waitForFunction(() => window.__q04Events.consoleEvents > 0);
          return true;
        """, {"origin": gul_local_origin, "transTitle": trans_title})

        runner012.stop()
        r_plan = runner012.cli(candidate_bin, ["restore", "plan", "--input", str(rev36_backup_set)])["data"]
        runner012.cli(candidate_bin, ["restore", "apply", r_plan["plan_id"], "--confirm"])
        runner012.start(candidate_bin, expect_cockpit_sock=True)
        all_pids.extend(runner012.pids)

        st_cap1, cap1, _ = uds_call(hr_sock, "GET", "/api/v1/capabilities")
        assert st_cap1 == 200
        new_stream_epoch = cap1["data"]["stream_epoch"]
        assert new_stream_epoch != old_stream_epoch
        old_bearer_st, _, _ = http_json(hr_port, "GET", "/api/v1/configuration", token=owner_cred["token"], origin=owner_cred["endpoint"])
        assert old_bearer_st == 401, old_bearer_st
        post_restore_r_st, _, _ = http_json(hr_port, "GET", pre_restore_r_path, raw=True)
        assert post_restore_r_st in (401, 403, 404), post_restore_r_st

        owner_cred = runner012.connect_candidate_owner(candidate_bin, cred_path)

        # Because doc1 carries verified source evidence, protected restore activates RecoveryHold
        # (pending_review) and holds source-freshness document queries with 409 until owner review!
        st_hold, bd_hold, _ = uds_call(hr_sock, "GET", "/api/v1/documents")
        assert st_hold == 409 and (bd_hold.get("error") or {}).get("code") == "OPERATION_RECONCILIATION_REQUIRED", (st_hold, bd_hold)

        # Complete the documented owner recovery review (`haeryong restore review --choices ... --confirm`).
        _, cfg_post_restore, _ = http_json(hr_port, "GET", "/api/v1/configuration", token=owner_cred["token"], origin=owner_cred["endpoint"])
        review_choices = work / "restore-review-choices.json"
        review_choices.write_text(json.dumps({
            "configuration": cfg_post_restore["data"]["configuration"],
            "expected_config_revision": cfg_post_restore["data"]["config_revision"],
            "resume_cleanup_job_ids": [],
        }), encoding="utf-8")
        runner012.stop()
        rev_hold_out = runner012.cli(
            candidate_bin,
            ["restore", "review", "--choices", str(review_choices), "--confirm"],
            cred_path=cred_path,
        )["data"]
        assert rev_hold_out.get("state") == "reviewed", rev_hold_out
        runner012.start(candidate_bin, expect_cockpit_sock=True)
        all_pids.extend(runner012.pids)

        for probe_path in ("/api/v1/projects", "/api/v1/documents", "/api/v1/drafts"):
            st_pr, bd_pr, _ = uds_call(hr_sock, "GET", probe_path)
            if st_pr != 200:
                raise AssertionError(f"post-restore-review direct UDS GET {probe_path} returned {st_pr}: {bd_pr}")

        resync_obs = local_browser.run("""
          let recoveryMode = 'auto_resync';
          try {
            await page.waitForFunction(({doc1Title, transTitle}) => {
              const retry = Array.from(document.querySelectorAll('button')).find(b => (b.textContent || '').trim() === '다시 시도');
              if (retry && !retry.disabled) {
                window.__q04RetryClicked = true;
                retry.click();
              }
              const rows = Array.from(document.querySelectorAll('[data-testid="library-document"]'));
              const hasDoc1 = rows.some(el => (el.innerText || '').includes(doc1Title));
              const hasTrans = rows.some(el => (el.innerText || '').includes(transTitle));
              return hasDoc1 && !hasTrans;
            }, {doc1Title: input.doc1Title, transTitle: input.transTitle}, {timeout: 35000});
            const wasClicked = await page.evaluate(() => Boolean(window.__q04RetryClicked));
            if (wasClicked) recoveryMode = 'retry_after_offline_restore';
          } catch (e2) {
            // If Gul stayed on the 409 error card captured during pending_review before restore review completed,
            // refresh once after owner review completes and verify full convergence.
            recoveryMode = 'reload_after_restore_review';
            await page.reload();
            await page.waitForFunction(({doc1Title, transTitle}) => {
              const rows = Array.from(document.querySelectorAll('[data-testid="library-document"]'));
              const hasDoc1 = rows.some(el => (el.innerText || '').includes(doc1Title));
              const hasTrans = rows.some(el => (el.innerText || '').includes(transTitle));
              return hasDoc1 && !hasTrans;
            }, {doc1Title: input.doc1Title, transTitle: input.transTitle}, {timeout: 30000});
          }
          const count = await page.getByTestId('library-document').count();
          const transStillPresent = await page.getByTestId('library-document').filter({hasText: input.transTitle}).count();
          const evs = await page.evaluate(() => window.__q04Events || {consoleEvents: 0, resyncCount: 0});
          const vp = await page.context().newPage();
          let freshRenderOk = false;
          try {
            await vp.goto(input.libOrigin + '/cockpit/library/view?document_id=' + input.doc1Id + '&version_id=' + input.ver1Id + '&page=index.html');
            await vp.locator('[data-library-ready]').waitFor({timeout: 20000});
            freshRenderOk = await vp.frameLocator('iframe.library-viewer-frame').locator('body').evaluate(() => window.origin === 'null');
          } finally {
            await vp.close();
          }
          return {displayedDocCount: count, transStillPresent, resyncCount: evs.resyncCount, freshRenderOk, recoveryMode};
        """, {"doc1Title": doc1_title, "transTitle": trans_title, "libOrigin": gul_lib_origin, "doc1Id": doc1_id, "ver1Id": ver1_id}, timeout=60)
        assert resync_obs["transStillPresent"] == 0, resync_obs

        _, fresh_docs_restored, _ = http_json(hr_port, "GET", "/api/v1/documents", token=owner_cred["token"], origin=owner_cred["endpoint"])
        assert resync_obs["displayedDocCount"] == len(fresh_docs_restored["data"]["items"]), (resync_obs, fresh_docs_restored)
        assert resync_obs["freshRenderOk"] is True
        proxy_resyncs = uds_proxy.resync_snapshot()
        assert any(ev.get("reason") == "epoch_changed" and ev.get("stream_epoch") == new_stream_epoch for ev in proxy_resyncs), proxy_resyncs

        receipt["T-015-04-03"] = {
            "passed": True,
            "owned_skill": {"version": cand_ver["skill"], "sha256": skill_sha, "matches_disk": True},
            "cli_service_set": {
                "auth_connect_hmac": True,
                "status_ready": cli_status.get("control_ready", True),
                "documents_count": len(cli_docs["items"]),
                "search_matched_doc1": True,
                "review_history_entries": len(cli_rev_hist["items"]),
                "sources_status_verified": {
                    "source_id": matched_src["source_id"],
                    "kind": matched_src["kind"],
                    "retention_mode": matched_src["retention_mode"],
                },
                "evidence_show_verified": {
                    "evidence_id": "ev-1",
                    "path": authored_ev.get("path"),
                    "capture_status": authored_ev.get("capture_status"),
                },
                "assessments_list_checked": True,
                "retention_auto_purge_enabled": True,
                "cli_lifecycle_archive_restore_roundtrip": True,
            },
            "workflow_grants": {
                "scoped_session_status": st_wf_self,
                "owner_only_sessions_refused_status": st_wf_owner,
                "post_revoke_status": st_wf_revoked,
            },
            "local_authoring_replace_publish": {
                "draft_id": auth_draft["draft_id"],
                "final_state": pub_draft_view["state"],
            },
            "rev36_backup_and_export": {
                "backup_set_id": b36["set_id"],
                "backup_verified": True,
                "directory_export_exact": True,
                "zip_export_exact": True,
            },
            "protected_restore_invalidation_and_recovery": {
                "stream_epoch_rotated": True,
                "pre_restore_cli_bearer_status": old_bearer_st,
                "pre_restore_r_delivery_status": st_r_before,
                "post_restore_r_delivery_status": post_restore_r_st,
                "uds_epoch_changed_resync_observed": True,
                "cli_reauth_via_auth_connect_new": True,
                "recovery_hold_enforced_409": True,
                "restore_review_state": rev_hold_out["state"],
                "gul_reaccess": resync_obs,
                "fresh_haeryong_doc_count": len(fresh_docs_restored["data"]["items"]),
            },
        }

        # ==================================================================
        # PILLAR 4: T-015-04-04 — Required Faults under Live Real Gul `5624be70`
        # ==================================================================
        # 4a. R4: Live open-page service stop detection (WITHOUT page.goto/reload!)
        #     Wait for Gul's 5s useToolHealth poll to transition already-open page to unavailable!
        local_browser.run("""
          await page.goto(input.origin + '/cockpit/library');
          await page.getByTestId('library-document').filter({hasText: input.doc1Title}).first().waitFor({timeout: 15000});
          return true;
        """, {"origin": gul_local_origin, "doc1Title": doc1_title})

        stop_started = time.monotonic()
        runner012.stop()
        # Mirror Haeryong's own closed/unlinked cockpit/api.sock on the wire-tap proxy
        # so Gul's DialVerifiedUnix health probe observes the real stopped socket.
        uds_proxy.stop()

        stopped_obs = local_browser.run("""
          const t0 = Date.now();
          await page.locator('[data-library-state="unavailable"]').waitFor({state: 'visible', timeout: 25000});
          const elapsedMs = Date.now() - t0;
          const unavailableVisible = await page.locator('[data-library-state="unavailable"]').isVisible();
          const staleDocCount = await page.getByTestId('library-document').count();
          return {
            detected_without_navigation: true,
            unavailableVisible,
            staleDocCount,
            detectionElapsedMs: elapsedMs,
          };
        """, {}, timeout=45)
        stopped_obs["wall_seconds_after_stop"] = round(time.monotonic() - stop_started, 2)
        assert stopped_obs["detected_without_navigation"] is True
        assert stopped_obs["unavailableVisible"] is True and stopped_obs["staleDocCount"] == 0, stopped_obs

        # Restart Haeryong + mutate library via CLI -> verify exact set equality of ALL displayed doc IDs & titles!
        runner012.start(candidate_bin, expect_cockpit_sock=True)
        uds_proxy.start()
        all_pids.extend(runner012.pids)
        post_restart_dir = work / "post-restart-fresh-doc"
        post_restart_dir.mkdir(mode=0o700)
        (post_restart_dir / "index.html").write_text(
            "<!doctype html><meta charset=utf-8><title>Post-Restart Fresh Read Proof</title>"
            "<h1>Post-Restart Fresh Read Proof</h1>",
            encoding="utf-8",
        )
        pr_imp = runner012.cli(
            candidate_bin,
            ["import", str(post_restart_dir), "--project", project_id, "--new-document", "--operation-id", str(uuid.uuid4())],
            cred_path=cred_path,
        )["data"]
        pr_job = runner012.wait_job(owner_cred, pr_imp.get("job_id") or pr_imp["result"]["job_id"])
        pr_doc_id = pr_job.get("document_id") or (pr_job.get("result") or {}).get("document_id")
        _, pr_doc_body, _ = http_json(hr_port, "GET", f"/api/v1/documents/{pr_doc_id}", token=owner_cred["token"], origin=owner_cred["endpoint"])
        pr_title = pr_doc_body["data"]["title"]

        _, fresh_after_restart, _ = http_json(hr_port, "GET", "/api/v1/documents", token=owner_cred["token"], origin=owner_cred["endpoint"])
        fresh_items = fresh_after_restart["data"]["items"]
        expected_doc_ids = sorted(d["document_id"] for d in fresh_items)
        expected_doc_titles = sorted(d["title"] for d in fresh_items)

        recovered_obs = local_browser.run("""
          const retryBtn = page.getByRole('button', {name: '다시 시도', exact: true});
          if (await retryBtn.isVisible().catch(() => false)) {
            await retryBtn.click();
          } else {
            await page.reload();
          }
          await page.getByTestId('library-document').filter({hasText: input.prTitle}).first().waitFor({timeout: 25000});
          const unavailableLeft = await page.locator('[data-library-state="unavailable"]').count();
          const rows = await page.getByTestId('library-document').evaluateAll(els => els.map(el => {
            const hrefs = Array.from(el.querySelectorAll('a[href]')).map(a => a.getAttribute('href') || '');
            let docId = null;
            for (const h of hrefs) {
              const m1 = /document_id=([0-9a-f-]{36})/i.exec(h);
              const m2 = /\\/documents\\/([0-9a-f-]{36})/i.exec(h);
              if (m1) { docId = m1[1]; break; }
              if (m2) { docId = m2[1]; break; }
            }
            const titleEl = el.querySelector('a, strong, h2, h3');
            const title = (titleEl ? titleEl.textContent : el.innerText || '').trim();
            return {docId, title, text: (el.innerText || '').trim()};
          }));
          return {
            postRestartDocVisible: true,
            unavailableBannerGone: unavailableLeft === 0,
            rows,
          };
        """, {"prTitle": pr_title}, timeout=45)
        gul_doc_ids = sorted(r["docId"] for r in recovered_obs["rows"] if r.get("docId"))
        gul_doc_titles = sorted(
            next((t for t in expected_doc_titles if t in r["text"]), r["title"])
            for r in recovered_obs["rows"]
        )
        assert recovered_obs["postRestartDocVisible"] is True
        assert recovered_obs["unavailableBannerGone"] is True
        assert gul_doc_ids == expected_doc_ids, (gul_doc_ids, expected_doc_ids, recovered_obs["rows"])
        assert gul_doc_titles == expected_doc_titles, (gul_doc_titles, expected_doc_titles, recovered_obs["rows"])

        # 4b. Old client requesting removed routes -> typed JSON 404 / 403 refusals (never HTML)
        removed_routes: dict[str, dict[str, object]] = {}
        for label, path in (
            ("shell_root", "/"),
            ("shell_documents", "/documents"),
            ("shell_asset", "/assets/index.js"),
        ):
            st, body, hdrs = http_json(hr_port, "GET", path)
            ct = hdrs.get("content-type", "")
            assert st == 404, (label, st, body)
            assert "application/json" in ct and "text/html" not in ct, (label, ct)
            assert isinstance(body, dict) and body["error"]["code"] == "NOT_FOUND", (label, body)
            assert body["error"]["details"].get("reason") == "trusted_ui_retired", (label, body)
            removed_routes[label] = {"status": st, "content_type": ct, "code": body["error"]["code"], "reason": body["error"]["details"].get("reason")}

        for label, method, path, orig_arg, body_arg in (
            ("api_pairings_get", "GET", "/api/v1/auth/pairings", runner012.endpoint, None),
            ("api_pairings_post", "POST", "/api/v1/auth/pairings", runner012.endpoint, {"device_label": "Old Client"}),
            ("local_pairings_get", "GET", "/local/v1/pairings", None, None),
        ):
            st, body, hdrs = http_json(hr_port, method, path, origin=orig_arg, body=body_arg)
            ct = hdrs.get("content-type", "")
            assert st == 404 and "application/json" in ct, (label, st, ct, body)
            assert isinstance(body, dict) and body["error"]["code"] == "NOT_FOUND", (label, body)
            removed_routes[label] = {
                "status": st,
                "content_type": ct,
                "code": body["error"]["code"],
                "reason": (body["error"].get("details") or {}).get("reason"),
            }

        st_comp_orig, b_comp_orig, _ = http_json(
            hr_port, "GET", "/api/v1/projects",
            token=owner_cred["token"],
            origin="http://127.0.0.1:9271",
        )
        assert st_comp_orig == 403 and isinstance(b_comp_orig, dict) and b_comp_orig["error"]["code"] in ("FORBIDDEN", "ORIGIN_REJECTED"), (st_comp_orig, b_comp_orig)
        st_comp_hdr, b_comp_hdr, _ = http_json(
            hr_port, "POST", f"/api/v1/versions/{ver1_id}/render-sessions",
            token=owner_cred["token"],
            origin=owner_cred["endpoint"],
            body={},
            headers={"Haeryong-Companion-Origin": "http://127.0.0.1:9271"},
        )
        assert st_comp_hdr == 403 and isinstance(b_comp_hdr, dict) and b_comp_hdr["error"]["code"] in ("FORBIDDEN", "ORIGIN_REJECTED"), (st_comp_hdr, b_comp_hdr)
        removed_routes["companion_origin_header"] = {"status": st_comp_orig, "code": b_comp_orig["error"]["code"]}
        removed_routes["haeryong_companion_origin_header"] = {"status": st_comp_hdr, "code": b_comp_hdr["error"]["code"]}

        receipt["T-015-04-04"] = {
            "passed": True,
            "service_stop_under_open_gul": stopped_obs,
            "service_restart_and_fresh_read_recovery": {
                "postRestartDocVisible": recovered_obs["postRestartDocVisible"],
                "unavailableBannerGone": recovered_obs["unavailableBannerGone"],
                "displayedDocCount": len(gul_doc_ids),
                "expectedFreshDocCount": len(expected_doc_ids),
                "gul_doc_ids_exact_match": gul_doc_ids == expected_doc_ids,
                "gul_doc_titles_exact_match": gul_doc_titles == expected_doc_titles,
                "matched_doc_ids": gul_doc_ids,
                "matched_doc_titles": gul_doc_titles,
            },
            "removed_route_and_companion_refusals": removed_routes,
        }
        receipt["passed"] = True
    finally:
        if remote_browser is not None:
            remote_browser.close()
        if local_browser is not None:
            local_browser.close()
        gul_exit = terminate_pg(gul_proc)
        hr_exit = runner012.stop() if runner012 is not None else None
        if uds_proxy is not None:
            uds_proxy.stop()
        if work.exists():
            shutil.rmtree(work)

        live_procs = 0
        for pid in [*all_pids, gul_pid]:
            if pid > 1:
                try:
                    os.kill(pid, 0)
                    live_procs += 1
                except ProcessLookupError:
                    pass
                except PermissionError:
                    pass
        sockets_rem = sum(1 for p in (px_sock, runner012.sock if runner012 else px_sock) if p.exists())
        dirs_rem = 1 if work.exists() else 0
        ports_closed = all(check_port_closed(p) for p in used_ports)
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


def _env_path(name: str) -> Path | None:
    val = os.environ.get(name, "").strip()
    return Path(val) if val else None


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--candidate-bin", type=Path, default=_env_path("HAERYONG_CANDIDATE_BIN"), required=_env_path("HAERYONG_CANDIDATE_BIN") is None)
    parser.add_argument("--gul-bin", type=Path, default=_env_path("HAERYONG_GUL_BIN"), required=_env_path("HAERYONG_GUL_BIN") is None)
    parser.add_argument("--predecessor-v010-bin", type=Path, default=_env_path("HAERYONG_PREDECESSOR_V010_BIN"), required=_env_path("HAERYONG_PREDECESSOR_V010_BIN") is None)
    parser.add_argument("--predecessor-epic018-bin", type=Path, default=_env_path("HAERYONG_PREDECESSOR_EPIC018_BIN"), required=_env_path("HAERYONG_PREDECESSOR_EPIC018_BIN") is None)
    parser.add_argument("--predecessor-epic012-bin", type=Path, default=_env_path("HAERYONG_PREDECESSOR_EPIC012_BIN"), required=_env_path("HAERYONG_PREDECESSOR_EPIC012_BIN") is None)
    default_pw = shutil.which("playwright-cli")
    parser.add_argument("--browser-cli", type=Path, default=Path(default_pw) if default_pw else None, required=default_pw is None)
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
