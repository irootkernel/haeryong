"""Test-owned processes and public CLI/HTTP clients. No storage implementation access."""
from contextlib import contextmanager
import hashlib
import hmac
import http.client
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import queue
import re
import shutil
import signal
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.parse
import uuid
import weakref

VALID_PORT_BAND_OFFSETS = (0, 4000, 8000)
MAX_PARALLEL_WORKERS = 4
PYTHON_PORT_BAND_BASE = 20000
PORT_BAND_STRIDE = 1000
EPHEMERAL_FLOOR = 49152

MAX_DAEMON_STDOUT_BYTES = 4 * 1024 * 1024
_STDOUT_TRUNCATION_MARKER = f"\n... [daemon stdout truncated at {MAX_DAEMON_STDOUT_BYTES} bytes] ...\n".encode("ascii")

_port_lock = threading.Lock()
_port_cursors = {}
_case_scratch_lock = threading.Lock()
_active_case_scratches = None


def begin_case_scratch_scope():
    """Start tracking /tmp/hy-profile-* scratch directories for the active pytest case."""
    global _active_case_scratches
    scope = []
    with _case_scratch_lock:
        previous = _active_case_scratches
        _active_case_scratches = scope
    return previous, scope


def end_case_scratch_scope(previous):
    global _active_case_scratches
    with _case_scratch_lock:
        _active_case_scratches = previous


def register_case_scratch(path, finalizer=None):
    """Register an external temp directory for pass cleanup / failure retention under pytest."""
    with _case_scratch_lock:
        if _active_case_scratches is not None:
            _active_case_scratches.append((Path(path), finalizer))
            return True
    return False


def _register_case_scratch(path, finalizer):
    return register_case_scratch(path, finalizer)


class _BoundedLogSink:
    """Thread-safe 0600 log file sink capped at max_bytes while letting callers drain pipes."""

    def __init__(self, path, max_bytes=MAX_DAEMON_STDOUT_BYTES):
        self.path = Path(path)
        self.max_bytes = max_bytes
        self._written = 0
        self._truncated = False
        self._lock = threading.Lock()
        fd = os.open(str(self.path), os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
        try:
            os.chmod(fd, 0o600)
            self._file = os.fdopen(fd, "wb")
        except BaseException:
            os.close(fd)
            raise

    def write_text(self, text):
        if not text:
            return
        data = text.encode("utf-8", errors="replace")
        with self._lock:
            if self._file is None or self._truncated:
                return
            remaining = self.max_bytes - self._written
            if remaining <= 0:
                self._truncated = True
                try:
                    self._file.write(_STDOUT_TRUNCATION_MARKER)
                    self._file.flush()
                except OSError:
                    pass
                return
            chunk = data[:remaining]
            try:
                self._file.write(chunk)
                self._written += len(chunk)
                if len(data) > remaining:
                    self._truncated = True
                    self._file.write(_STDOUT_TRUNCATION_MARKER)
                self._file.flush()
            except OSError:
                pass

    def close(self):
        with self._lock:
            if self._file is not None:
                try:
                    self._file.close()
                finally:
                    self._file = None


def operation():
    return str(uuid.uuid4())


def port_band_offset(raw=None):
    if raw is None:
        raw = os.environ.get("HAERYONG_TEST_PORT_BAND_OFFSET", "")
    if raw == "":
        return 0
    if not isinstance(raw, str) or not re.fullmatch(r"[0-9]+", raw):
        raise ValueError(f"Invalid HAERYONG_TEST_PORT_BAND_OFFSET={raw!r}; expected one of {VALID_PORT_BAND_OFFSETS}")
    value = int(raw)
    if value not in VALID_PORT_BAND_OFFSETS:
        raise ValueError(f"Invalid HAERYONG_TEST_PORT_BAND_OFFSET={value}; expected one of {VALID_PORT_BAND_OFFSETS}")
    return value


def worker_index(raw=None, count_raw=None):
    if count_raw is None:
        count_raw = os.environ.get("PYTEST_XDIST_WORKER_COUNT", "")
    if count_raw != "":
        if not isinstance(count_raw, str) or not re.fullmatch(r"[0-9]+", count_raw):
            raise ValueError(f"Invalid PYTEST_XDIST_WORKER_COUNT={count_raw!r}")
        count = int(count_raw)
        if count < 1 or count > MAX_PARALLEL_WORKERS:
            raise ValueError(f"PYTEST_XDIST_WORKER_COUNT={count} exceeds max parallel workers {MAX_PARALLEL_WORKERS}")
    if raw is None:
        raw = os.environ.get("PYTEST_XDIST_WORKER", "")
    if raw in ("", "master"):
        return 0
    match = re.fullmatch(r"gw([0-9]+)", raw) if isinstance(raw, str) else None
    if not match:
        raise ValueError(f"Invalid PYTEST_XDIST_WORKER={raw!r}")
    idx = int(match.group(1))
    if idx >= MAX_PARALLEL_WORKERS:
        raise ValueError(f"Worker index {idx} ({raw}) exceeds max parallel workers {MAX_PARALLEL_WORKERS}")
    return idx


def worker_port_band(offset=None, worker=None, worker_count=None):
    off = port_band_offset() if offset is None else port_band_offset(str(offset))
    w = worker_index() if (worker is None and worker_count is None) else worker_index(
        "" if worker is None else worker,
        "" if worker_count is None else str(worker_count),
    )
    start = PYTHON_PORT_BAND_BASE + off + w * PORT_BAND_STRIDE
    end = start + PORT_BAND_STRIDE
    if end > EPHEMERAL_FLOOR:
        raise ValueError(f"Worker port band [{start}, {end}) reaches ephemeral floor {EPHEMERAL_FLOOR}")
    return start, end


def _probe_contiguous(base, count, excluded):
    sockets = []
    try:
        for i in range(count):
            candidate = base + i
            if candidate in excluded:
                return False
            sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
            try:
                sock.bind(("127.0.0.1", candidate))
            except OSError:
                sock.close()
                return False
            sockets.append(sock)
        return True
    finally:
        for sock in sockets:
            sock.close()


def port_range(count=8, *, exclude=()):
    if type(count) is not int or count < 1 or count > PORT_BAND_STRIDE:
        raise ValueError(f"Invalid port_range count={count!r}; expected 1..{PORT_BAND_STRIDE}")
    start, end = worker_port_band()
    excluded = set(exclude)
    max_slots = PORT_BAND_STRIDE - count + 1
    key = (start, end)
    with _port_lock:
        cursor = _port_cursors.get(key, 0) % max_slots
        for attempt in range(max_slots):
            slot = (cursor + attempt) % max_slots
            candidate = start + slot
            if _probe_contiguous(candidate, count, excluded):
                _port_cursors[key] = (slot + count) % PORT_BAND_STRIDE
                return candidate
    raise RuntimeError(f"No bindable contiguous {count}-port slice available in worker band [{start}, {end})")


def port(*, exclude=()):
    return port_range(1, exclude=exclude)


def ensure_shared_artifact(shared_dir, name, builder):
    """Build a shared test artifact once across xdist workers via FileLock + atomic rename + .ready."""
    shared_dir = Path(shared_dir)
    shared_dir.mkdir(parents=True, exist_ok=True)
    target = shared_dir / name
    ready = shared_dir / f"{name}.ready"
    if ready.is_file() and target.exists():
        return target
    lock_path = shared_dir / f"{name}.lock"
    from filelock import FileLock

    with FileLock(str(lock_path)):
        if ready.is_file() and target.exists():
            return target
        staging = shared_dir / f".{name}.tmp.{os.getpid()}.{uuid.uuid4().hex}"
        try:
            builder(staging, target)
            if target.exists():
                if target.is_dir() and not target.is_symlink():
                    shutil.rmtree(target)
                else:
                    target.unlink()
            os.replace(staging, target)
            ready_tmp = shared_dir / f".{name}.ready.tmp.{os.getpid()}.{uuid.uuid4().hex}"
            ready_tmp.write_text("ready\n", encoding="utf-8")
            os.replace(ready_tmp, ready)
        except BaseException:
            if staging.is_dir() and not staging.is_symlink():
                shutil.rmtree(staging, ignore_errors=True)
            elif staging.exists():
                staging.unlink(missing_ok=True)
            raise
    return target


def write_json(path, value):
    with Path(path).open("x", encoding="utf-8") as stream:
        os.chmod(path, 0o600)
        json.dump(value, stream)


def digest(data):
    return hashlib.sha256(data).hexdigest()


class PrivateClient(dict):
    def __repr__(self):
        return "<test-owned client; credential fields redacted>"


def check_socket_path(data_dir):
    path = Path(data_dir).resolve() / "cockpit" / "api.sock"
    limit = 103 if sys.platform == "darwin" else 107
    if len(os.fsencode(path)) > limit:
        raise ValueError(f"cockpit socket path exceeds {limit} bytes: {path}")


def socket_safe_root(root, profile_name):
    try:
        check_socket_path(root / profile_name)
    except ValueError:
        scratch = Path(tempfile.mkdtemp(prefix="hy-profile-", dir="/tmp")).resolve()
        return scratch, scratch
    return root, None


class Product:
    def __init__(self, binary, root, *, data_dir=None):
        self.binary = str(binary)
        self.root = Path(root).resolve()
        assert self.root.is_dir() and not self.root.is_symlink()
        self.profile = "e2e-" + uuid.uuid4().hex
        self._profile_scratch = None
        self._profile_scratch_managed = False
        if data_dir is None:
            parent, scratch = socket_safe_root(self.root, "library")
            if scratch is not None:
                self._profile_scratch = weakref.finalize(self, shutil.rmtree, scratch)
                self._profile_scratch_managed = _register_case_scratch(scratch, self._profile_scratch)
            data_dir = parent / "library"
        self.data_dir = data_dir
        self.address = port()
        self.endpoint = f"http://127.0.0.1:{self.address}"
        self.process = None
        self._stderr_path = self.root / "daemon-stderr.log"
        self._stderr_file = None
        self._stdout_sink = None
        self._stdout_paths = []
        self._start_count = 0
        self.identities = []
        self.clients = []

    @property
    def local_flags(self):
        return ["--profile", self.profile, "--data-dir", str(self.data_dir), "--json"]

    def cli(self, args, *, client=None, code=0, stdin=None, timeout=90, ndjson=False):
        if args[:2] == ["daemon", "run"]:
            check_socket_path(self.data_dir)
        flags = client["flags"] if client else self.local_flags
        result = subprocess.run(
            [self.binary, *args, *flags],
            input=None if stdin is None else json.dumps(stdin),
            text=True, capture_output=True, timeout=timeout,
        )
        assert "DATA RACE" not in (result.stderr or ""), (
            f"Go race detector triggered during CLI {args[:2]}:\n{(result.stderr or '')[-2000:]}"
        )
        # Credential-bearing diagnostics remain in process memory, never assertion text.
        failure_code = None
        if result.returncode != code:
            try:
                failure_code = json.loads(result.stdout).get("error", {}).get("code")
            except (ValueError, AttributeError):
                pass
        assert result.returncode == code, f"CLI exit {result.returncode}; expected {code}; error_code={failure_code}; command={args[:2]}"
        if not result.stdout.strip():
            return None
        if ndjson:
            return [json.loads(line) for line in result.stdout.splitlines() if line.strip()]
        return json.loads(result.stdout)

    def initialize(self):
        value = self.cli(["init"])["data"]
        self.initial = value
        return value

    def _check_stderr_for_data_race(self):
        if self._stderr_file is not None:
            try:
                self._stderr_file.close()
            finally:
                self._stderr_file = None
        if self._stderr_path.exists():
            text = self._stderr_path.read_text(encoding="utf-8", errors="replace")
            assert "DATA RACE" not in text, f"Go race detector triggered in daemon stderr:\n{text[-4000:]}"
        diag = getattr(self, "diagnostic_stderr", None)
        diag_name = getattr(diag, "name", None)
        if isinstance(diag_name, (str, os.PathLike)):
            if hasattr(diag, "flush") and not getattr(diag, "closed", False):
                try:
                    diag.flush()
                except OSError:
                    pass
            diag_path = Path(diag_name)
            if diag_path.is_file() and diag_path != self._stderr_path:
                text = diag_path.read_text(encoding="utf-8", errors="replace")
                assert "DATA RACE" not in text, f"Go race detector triggered in diagnostic daemon stderr ({diag_path.name}):\n{text[-4000:]}"

    def start(self, *, configured=False, provider_binary=None, env=None):
        assert self.process is None
        self._check_stderr_for_data_race()
        check_socket_path(self.data_dir)
        assert not self.data_dir.is_symlink()
        diag_stderr = getattr(self, "diagnostic_stderr", None)
        if diag_stderr is None:
            fd = os.open(str(self._stderr_path), os.O_WRONLY | os.O_CREAT | os.O_APPEND, 0o600)
            try:
                os.fchmod(fd, 0o600)
                self._stderr_file = os.fdopen(fd, "ab")
            except BaseException:
                os.close(fd)
                raise
            stderr_target = self._stderr_file
        else:
            stderr_target = diag_stderr
        self._start_count += 1
        stdout_path = self.root / f"daemon-stdout-{self._start_count}.log"
        sink = _BoundedLogSink(stdout_path)
        self._stdout_sink = sink
        self._stdout_paths.append(stdout_path)
        self.process = subprocess.Popen(
            [self.binary, "daemon", "run", *([] if configured else ["--port", str(self.address)]), *(["--provider-binary", str(provider_binary)] if provider_binary else []), *self.local_flags],
            stdout=subprocess.PIPE, stderr=stderr_target, text=True, env=env,
        )
        process = self.process
        ready = queue.Queue()

        def drain():
            try:
                first = process.stdout.readline()
                ready.put(first)
                sink.write_text(first)
                for line in process.stdout:
                    sink.write_text(line)
            finally:
                sink.close()

        self.reader = threading.Thread(target=drain, daemon=True)
        self.reader.start()
        try:
            row = json.loads(ready.get(timeout=15))
            identity = row["data"]
            error_code = (row.get("error") or {}).get("code") if isinstance(row.get("error"), dict) else None
            assert isinstance(identity, dict), f"daemon run failed to start: error_code={error_code}"
            assert identity["storage"]["ready"] is True
            assert identity["endpoint"] == self.endpoint
            if self.identities:
                assert identity["library_id"] == self.identities[0]["library_id"]
                assert identity["profile_id"] == self.identities[0]["profile_id"]
                assert identity["instance_id"] != self.identities[-1]["instance_id"]
            self.identities.append(identity)
        except BaseException:
            self.close()
            raise
        return identity

    def stop(self, *, kill=False):
        process = self.process
        assert process is not None
        if kill:
            process.kill()
        else:
            self.cli(["service", "stop"])
        result = process.wait(timeout=10)
        assert result == (-signal.SIGKILL if kill else 0)
        self.reader.join(timeout=5)
        process.stdout.close()
        if self._stdout_sink is not None:
            self._stdout_sink.close()
            self._stdout_sink = None
        self.process = None
        self._check_stderr_for_data_race()

    def close(self):
        try:
            if self.process is not None:
                if self.process.poll() is None:
                    self.process.kill()
                self.process.wait(timeout=10)
                self.reader.join(timeout=5)
                self.process.stdout.close()
                self.process = None
            self._check_stderr_for_data_race()
        finally:
            if self._stdout_sink is not None:
                self._stdout_sink.close()
                self._stdout_sink = None
            if self._stderr_file is not None:
                self._stderr_file.close()
                self._stderr_file = None
            if self._profile_scratch is not None and not self._profile_scratch_managed:
                self._profile_scratch()

    def request(self, method, path, *, client=None, body=None, headers=None, raw=False, timeout=90):
        connection = http.client.HTTPConnection("127.0.0.1", self.address, timeout=timeout)
        fields = {} if (path.startswith("/local/v1/") or path == "/health/live") else {"Origin": self.endpoint}
        if client:
            fields["Authorization"] = "Bearer " + client["token"]
        if body is not None and not isinstance(body, bytes):
            body = json.dumps(body).encode()
            fields["Content-Type"] = "application/json"
        fields.update(headers or {})
        try:
            connection.request(method, path, body=body, headers=fields)
            response = connection.getresponse()
            payload = response.read()
            status, returned = response.status, dict(response.getheaders())
        finally:
            connection.close()
        if raw or not payload:
            return status, payload, returned
        return status, json.loads(payload), returned

    def data(self, method, path, **kwargs):
        status, value, _ = self.request(method, path, **kwargs)
        assert status in {200, 201, 202, 204}, f"HTTP {status}: {method} {path.split('?')[0]}"
        return value.get("data") if isinstance(value, dict) else value

    def owner(self, label="test owner"):
        pairing = self.data("POST", "/api/v1/auth/pairings", body={"device_label": label})
        self.cli(["auth", "pairings"])
        self.cli(["auth", "approve", pairing["pairing_id"]], stdin={
            "code": pairing["code"], "origin": pairing["origin"],
            "etag": pairing["etag"], "operation_id": operation(),
        })
        poll = self.data("POST", f"/api/v1/auth/pairings/{pairing['pairing_id']}/poll",
                         body={"polling_secret": pairing["polling_secret"]})
        assert poll["token"] and poll["session"]["session_id"]
        caller = self.root / ("caller-" + uuid.uuid4().hex)
        caller.mkdir(mode=0o700)
        credential = caller / "credential.json"
        write_json(credential, {"endpoint": self.endpoint, "profile": self.profile,
                               "library_id": poll["session"]["library_id"], "token": poll["token"]})
        client = PrivateClient({"token": poll["token"], "session": poll["session"],
                  "caller": caller, "credential": credential,
                  "flags": ["--profile", self.profile, "--client-dir", str(caller),
                            "--credential", str(credential), "--json"]})
        self.clients.append(client)
        return client

    def probe_identity(self, *, timeout: float = 2.0):
        """Verify live daemon identity via loopback HMAC /local/v1/identity without spawning a CLI subprocess."""
        try:
            expected = json.loads((self.data_dir / "runtime" / "endpoint.json").read_text(encoding="utf-8"))
            profile = json.loads((self.data_dir / "profile.json").read_text(encoding="utf-8"))
        except (OSError, ValueError):
            return None
        if not isinstance(expected, dict) or not isinstance(profile, dict):
            return None
        endpoint = expected.get("endpoint")
        instance_id = expected.get("instance_id")
        control_key = profile.get("control_key")
        if not (isinstance(endpoint, str) and isinstance(instance_id, str) and isinstance(control_key, str)):
            return None
        parsed = urllib.parse.urlsplit(endpoint)
        if parsed.scheme != "http" or parsed.hostname != "127.0.0.1" or not parsed.port:
            return None
        try:
            key_bytes = bytes.fromhex(control_key)
        except ValueError:
            return None
        nonce = os.urandom(32).hex()
        path = "/local/v1/identity"
        req_mac = hmac.new(
            key_bytes,
            b"request\x00" + nonce.encode("ascii") + b"\x00" + f"GET\n{path}\n{instance_id}".encode("utf-8"),
            hashlib.sha256,
        ).hexdigest()
        connection = http.client.HTTPConnection("127.0.0.1", parsed.port, timeout=timeout)
        try:
            connection.request("GET", path, headers={"X-Haeryong-Nonce": nonce, "X-Haeryong-Proof": req_mac})
            response = connection.getresponse()
            body = response.read(16385)
            proof = response.getheader("X-Haeryong-Proof") or ""
            if response.status != 200 or len(body) > 16384:
                return None
        except (OSError, http.client.HTTPException):
            return None
        finally:
            connection.close()
        resp_mac = hmac.new(
            key_bytes,
            b"response\x00" + nonce.encode("ascii") + b"\x00" + body,
            hashlib.sha256,
        ).hexdigest()
        if not hmac.compare_digest(proof, resp_mac):
            return None
        try:
            actual = json.loads(body)
        except ValueError:
            return None
        if not isinstance(actual, dict):
            return None
        if (
            actual != expected
            or actual.get("library_id") != profile.get("library_id")
            or actual.get("profile_id") != profile.get("profile_id")
            or actual.get("control_ready") is not True
        ):
            return None
        return actual

    def set_ai_enabled(self, owner, enabled: bool, *, timeout: float = 20.0):
        target = bool(enabled)
        cfg = self.data("GET", "/api/v1/configuration", client=owner)
        caps = self.data("GET", "/api/v1/capabilities", client=owner)
        if bool((cfg["configuration"].get("ai") or {}).get("enabled")) is target and caps["features"].get("ai") is target:
            current = self.identities[-1] if self.identities else (self.probe_identity() or self.cli(["service", "status"])["data"])
            return current, caps
        prev_status = self.identities[-1] if self.identities else (self.probe_identity() or self.cli(["service", "status"])["data"])
        prev_instance_id = prev_status["instance_id"]
        prev_identity = self.identities[-1] if self.identities else prev_status
        plan = self.data(
            "POST",
            "/api/v1/configuration/plans",
            client=owner,
            body={
                "scope": {"kind": "library"},
                "expected_config_revision": cfg["config_revision"],
                "changes": {"ai": {"enabled": target}},
            },
            headers={"Idempotency-Key": operation()},
        )
        assert plan["impact"]["controlled_restart_required"] is True
        assert plan["impact"]["ai"]["enabled"] is target
        try:
            status, payload, _ = self.request(
                "POST",
                f"/api/v1/configuration/plans/{plan['plan_id']}/commit",
                client=owner,
                body={
                    "expected_config_revision": plan["base_config_revision"],
                    "confirmed": True,
                },
                headers={"Idempotency-Key": plan["plan_id"]},
            )
            assert status == 200, f"HTTP {status} committing ai.enabled={target}: {payload}"
        except (OSError, http.client.HTTPException):
            pass
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            if self.process is not None and self.process.poll() is not None:
                raise AssertionError(
                    f"daemon exited ({self.process.returncode}) during controlled restart for ai.enabled={target}"
                )
            identity = self.probe_identity(timeout=2.0)
            if identity is None or not (
                identity.get("storage", {}).get("ready") is True and identity.get("instance_id") != prev_instance_id
            ):
                time.sleep(0.05)
                continue
            try:
                cap_timeout = max(0.5, min(5.0, deadline - time.monotonic()))
                cap_status, cap_payload, _ = self.request("GET", "/api/v1/capabilities", client=owner, timeout=cap_timeout)
            except (OSError, http.client.HTTPException, ValueError):
                time.sleep(0.05)
                continue
            if cap_status == 200 and isinstance(cap_payload, dict):
                new_caps = cap_payload.get("data")
                if isinstance(new_caps, dict) and (new_caps.get("features") or {}).get("ai") is target:
                    assert identity["library_id"] == prev_identity["library_id"]
                    assert identity["profile_id"] == prev_identity["profile_id"]
                    self.identities.append(identity)
                    return identity, new_caps
            time.sleep(0.05)
        raise AssertionError(f"controlled restart deadline waiting for ai.enabled={target}")

    def enable_ai(self, owner, *, timeout: float = 20.0):
        return self.set_ai_enabled(owner, True, timeout=timeout)

    def job(self, client, job_id, *, timeout=90):
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            value = self.data("GET", "/api/v1/jobs/" + job_id, client=client)
            if value["state"] in {"completed", "failed", "cancelled", "interrupted"}:
                assert value["state"] == "completed", f"job ended {value['state']}"
                return value.get("result")
            time.sleep(0.1)
        raise AssertionError("job readiness deadline")

    def import_tree(self, client, source, *, operation_id=None, timeout=90, extra=()):
        key = operation_id or operation()
        accepted = self.cli(["import", str(source), "--operation-id", key, *extra],
                            client=client, timeout=timeout)["data"]
        assert accepted["operation_id"] == key
        result = self.job(client, accepted["result"]["job_id"], timeout=timeout)
        return key, accepted, result

    def files(self, client, version, limit=17):
        items, cursor = [], None
        while True:
            params = {"limit": str(limit)}
            if cursor:
                params["cursor"] = cursor
            page = self.data("GET", f"/api/v1/versions/{version}/files?" + urllib.parse.urlencode(params), client=client)
            items.extend(page["items"])
            next_cursor = page.get("next_cursor")
            if not next_cursor:
                return items
            assert next_cursor != cursor
            cursor = next_cursor


class Proxy:
    """A test-owned loopback transport for lost acknowledgements and interrupted bodies."""
    def __init__(self, product, *, drop=None, interrupt_download=False, block_after_drop=False, before=None, after=None):
        self.product = product
        self.drop = drop
        self.interrupt_download = interrupt_download
        self.dropped = False
        self.block_uploads = False
        self.block_after_drop = block_after_drop
        self.blocked_path = None
        self.before = before
        self.after = after
        self.requests = []
        self.transport_errors = []
        owner = self

        class Handler(BaseHTTPRequestHandler):
            protocol_version = "HTTP/1.1"

            def log_message(self, *_):
                pass

            def do_GET(self):
                self.forward()

            do_POST = do_PUT = do_PATCH = do_DELETE = do_HEAD = do_GET

            def forward(self):
                size = int(self.headers.get("Content-Length", "0"))
                if self.headers.get("Transfer-Encoding", "").lower() == "chunked":
                    chunks = []
                    while True:
                        size = int(self.rfile.readline().split(b";", 1)[0], 16)
                        if size == 0:
                            while self.rfile.readline() not in {b"\r\n", b"\n", b""}:
                                pass
                            break
                        segment = self.rfile.read(size)
                        if len(segment) != size or self.rfile.read(2) != b"\r\n":
                            raise ValueError("Incomplete test-proxy chunked request")
                        chunks.append(segment)
                    body = b"".join(chunks)
                else:
                    body = self.rfile.read(size)
                headers = {name: value for name, value in self.headers.items()
                           if name.lower() not in {"transfer-encoding", "content-length", "expect"}}
                headers["Content-Length"] = str(len(body))
                headers["Host"] = urllib.parse.urlsplit(product.endpoint).netloc
                headers["Origin"] = product.endpoint
                headers["Connection"] = "close"
                owner.requests.append((self.command, self.path, dict(self.headers), body))
                if owner.before:
                    owner.before(self.command, self.path, headers, body)
                if (owner.block_uploads and self.command == "PUT") or owner.blocked_path == (self.command, self.path):
                    if owner.after:
                        owner.after(self.command, self.path, headers, body, 503, b"", False)
                    self.send_response(503)
                    self.send_header("Content-Length", "0")
                    self.send_header("Connection", "close")
                    self.end_headers()
                    self.close_connection = True
                    return
                connection = http.client.HTTPConnection("127.0.0.1", product.address, timeout=120)
                try:
                    connection.request(self.command, self.path, body, headers)
                    upstream = connection.getresponse()
                    payload = upstream.read()
                    fields = upstream.getheaders()
                    if owner.after:
                        owner.after(self.command, self.path, headers, body, upstream.status, payload)
                    matched = owner.drop and owner.drop(self.command, self.path, upstream.status)
                    if matched and not owner.dropped:
                        owner.dropped = True
                        owner.block_uploads = owner.block_after_drop
                        if owner.block_after_drop:
                            owner.blocked_path = (self.command, self.path)
                        self.close_connection = True
                        self.connection.shutdown(socket.SHUT_RDWR)
                        return
                    self.send_response(upstream.status)
                    for name, value in fields:
                        if name.lower() not in {"connection", "transfer-encoding", "server", "date"}:
                            self.send_header(name, value)
                    self.send_header("Connection", "close")
                    self.end_headers()
                    if owner.interrupt_download and not owner.dropped and upstream.status == 200 and "/file?" in self.path:
                        owner.dropped = True
                        self.wfile.write(payload[:1 << 20])
                        self.wfile.flush()
                        self.connection.shutdown(socket.SHUT_RDWR)
                    elif self.command != "HEAD":
                        self.wfile.write(payload)
                except (OSError, http.client.HTTPException) as error:
                    owner.transport_errors.append((self.command, self.path.split("?", 1)[0], type(error).__name__))
                    self.send_error(502)
                finally:
                    connection.close()
                    self.close_connection = True

        class ForwardingServer(ThreadingHTTPServer):
            # The real shared App opens parallel reads. Python's default five
            # pending connects caused observed ECONNRESET at this test listener
            # on Darwin; use the platform listen queue, without retrying calls.
            request_queue_size = socket.SOMAXCONN

        self.server = ForwardingServer(("127.0.0.1", 0), Handler)
        self.server.daemon_threads = True
        self.endpoint = f"http://127.0.0.1:{self.server.server_port}"
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)

    def client(self, original):
        caller = self.product.root / ("proxy-caller-" + uuid.uuid4().hex)
        caller.mkdir(mode=0o700)
        credential = caller / "credential.json"
        value = json.loads(original["credential"].read_text())
        value["endpoint"] = self.endpoint
        write_json(credential, value)
        return PrivateClient(original | {"caller": caller, "credential": credential,
                           "flags": ["--profile", self.product.profile, "--client-dir", str(caller),
                                     "--credential", str(credential), "--json"]})

    def release(self):
        self.block_uploads = False
        self.blocked_path = None

    def __enter__(self):
        self.thread.start()
        return self

    def __exit__(self, exc_type, exception, traceback):
        if exception and self.transport_errors:
            exception.add_note(f"Test-proxy transport failures: {self.transport_errors[-5:]}")
        self.server.shutdown()
        self.server.server_close()
        self.thread.join(timeout=5)


class Task09ControlledRunner:
    """Test-only attachment for TestTask09BudgetControlledUILauncher (haeryong_controlled_ui)."""

    def __init__(self, cli_binary, root, repo_root=None):
        self.cli_binary = str(cli_binary)
        self.root = Path(root).resolve()
        self.root.mkdir(parents=True, exist_ok=True)
        os.chmod(self.root, 0o700)
        self.repo_root = Path(repo_root).resolve() if repo_root else Path(__file__).resolve().parents[2]
        self.shared_bin_dir = Path(cli_binary).resolve().parent
        self.runner_binary = self.shared_bin_dir / "haeryong-task09-controlled.test"
        self.run_dir, scratch = socket_safe_root(self.root / "controlled-run", "profile")
        self._run_scratch = weakref.finalize(self, shutil.rmtree, scratch) if scratch is not None else None
        self._run_scratch_managed = (
            _register_case_scratch(scratch, self._run_scratch) if self._run_scratch is not None else False
        )
        self.process = None
        self._output_path = self.root / "controlled-runner.log"
        self._output_file = None
        self.ready = None
        self.product = None
        self.owner = None
        self.instances = []

    def build(self):
        env = os.environ | {"GOTOOLCHAIN": "local", "GOPROXY": "off", "GOSUMDB": "off", "GOFLAGS": "-mod=readonly"}

        def compile_runner(staging, _target):
            subprocess.run(
                ["go", "test", "-c", "-race", "-tags", "haeryong_controlled_ui,haeryong_test_state", "-o", str(staging), "./cmd/haeryong"],
                cwd=str(self.repo_root),
                env=env,
                check=True,
                capture_output=True,
                text=True,
                timeout=120,
            )

        self.runner_binary = ensure_shared_artifact(self.shared_bin_dir, "haeryong-task09-controlled.test", compile_runner)
        return self.runner_binary

    def _read_and_check_output(self):
        if self._output_file is not None:
            try:
                self._output_file.close()
            finally:
                self._output_file = None
        if self._output_path.exists():
            text = self._output_path.read_text(encoding="utf-8", errors="replace")
            assert "DATA RACE" not in text, f"Go race detector triggered in Task09ControlledRunner:\n{text[-4000:]}"
            return text
        return ""

    def start(self, mode="fresh", timeout=30):
        assert self.process is None
        self._read_and_check_output()
        self.build()
        check_socket_path(self.run_dir / "profile")
        ready_path = self.run_dir / "ready.json"
        run_env = os.environ | {"HAERYONG_TEST_STATE_DIR": os.environ.get("HAERYONG_TEST_STATE_DIR") or str(self.root / "app-state")}
        self._output_file = self._output_path.open("ab")
        self.process = subprocess.Popen(
            [
                str(self.runner_binary),
                "-test.run", "^TestTask09BudgetControlledUILauncher$",
                "-controlled-root", str(self.run_dir),
                "-task09-mode", mode,
            ],
            cwd=str(self.repo_root),
            env=run_env,
            stdout=self._output_file,
            stderr=subprocess.STDOUT,
            text=True,
        )
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            if self.process.poll() is not None:
                rc = self.process.returncode
                self.process = None
                out = self._read_and_check_output()
                raise RuntimeError(f"Task09ControlledRunner exited early ({rc}): {out[-1000:]}")
            if ready_path.exists():
                try:
                    info = json.loads(ready_path.read_text(encoding="utf-8"))
                except ValueError:
                    time.sleep(0.05)
                    continue
                if info.get("pid") == self.process.pid and info.get("schema") == "haeryong.controlled_ui.task09.v1":
                    self._bind(info, mode)
                    return info
            time.sleep(0.05)
        self.close()
        raise TimeoutError(f"Timed out waiting for Task09ControlledRunner ready.json ({mode})")

    def _bind(self, info, mode):
        parsed = urllib.parse.urlsplit(info["endpoint"])
        assert parsed.scheme == "http" and parsed.hostname == "127.0.0.1" and parsed.port > 0
        cred_path = Path(info["credential_file"]).resolve()
        assert cred_path.is_file() and cred_path.is_relative_to(self.run_dir)
        cred = json.loads(cred_path.read_text(encoding="utf-8"))
        assert cred["endpoint"] == info["endpoint"] and cred["library_id"] == info["library_id"]
        if self.instances:
            prev = self.instances[-1]
            assert info["endpoint"] == prev["endpoint"]
            assert info["profile_id"] == prev["profile_id"]
            assert info["library_id"] == prev["library_id"]
            assert info["instance_id"] != prev["instance_id"]
        self.instances.append(info)
        self.ready = info
        app = Product(self.cli_binary, self.root, data_dir=Path(info["profile_dir"]))
        app.profile = info["profile"]
        app.address = parsed.port
        app.endpoint = info["endpoint"]
        caller = self.root / f"caller-{len(self.instances)}"
        caller.mkdir(mode=0o700, exist_ok=True)
        owner = PrivateClient({
            "token": cred["token"],
            "credential": cred_path,
            "caller": caller,
            "flags": [
                "--profile", info["profile"],
                "--endpoint", info["endpoint"],
                "--client-dir", str(caller),
                "--credential", str(cred_path),
                "--json",
            ],
        })
        app.clients.append(owner)
        self.product = app
        self.owner = owner

    def set_control(self, *, default_phase="release", output="generated", delay_ms=0, jobs=None, kinds=None, status_state="", reconcile_state=""):
        self.run_dir.mkdir(parents=True, exist_ok=True)
        os.chmod(self.run_dir, 0o700)
        payload = {
            "default": {"phase": default_phase, "output": output, "delay_ms": delay_ms},
            "jobs": jobs or {},
            "kinds": kinds or {},
            "status_state": status_state,
            "reconcile_state": reconcile_state,
        }
        control_path = self.run_dir / "control.json"
        tmp = self.run_dir / "control.json.next"
        tmp.write_text(json.dumps(payload, indent=2) + "\n", encoding="utf-8")
        os.chmod(tmp, 0o600)
        tmp.replace(control_path)

    def peer_events(self):
        events_path = self.run_dir / "peer-events.jsonl"
        if not events_path.exists():
            return []
        out = []
        for line in events_path.read_text(encoding="utf-8").splitlines():
            if line.strip():
                out.append(json.loads(line))
        return out

    def stop(self, *, kill=False, timeout=20):
        proc = self.process
        if proc is None:
            return None
        if kill:
            proc.kill()
            rc = proc.wait(timeout=timeout)
            self.process = None
            self._read_and_check_output()
            assert rc == -signal.SIGKILL
            return None
        stop_path = Path(self.ready["stop_file"])
        stop_path.write_text("stop requested\n", encoding="utf-8")
        rc = proc.wait(timeout=timeout)
        self.process = None
        out = self._read_and_check_output()
        assert rc == 0, f"Task09ControlledRunner graceful stop failed ({rc}): {out[-1000:]}"
        drain_path = self.run_dir / "drain.json"
        assert drain_path.exists(), "Task09ControlledRunner missing drain.json after graceful stop"
        drain = json.loads(drain_path.read_text(encoding="utf-8"))
        assert drain.get("runner_done_observed") is True and drain.get("active") == 0 and drain.get("native_model_calls") == 0
        return drain

    def close(self):
        try:
            if self.process is not None:
                try:
                    if self.process.poll() is None and self.ready and not Path(self.ready["stop_file"]).exists():
                        self.stop(kill=False, timeout=10)
                except BaseException:
                    pass
                if self.process is not None:
                    if self.process.poll() is None:
                        self.process.kill()
                    self.process.wait(timeout=10)
                    self.process = None
            self._read_and_check_output()
        finally:
            if self._output_file is not None:
                self._output_file.close()
                self._output_file = None
            if self._run_scratch is not None and not self._run_scratch_managed:
                self._run_scratch()
