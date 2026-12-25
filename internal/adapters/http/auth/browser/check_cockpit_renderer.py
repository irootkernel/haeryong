"""Offline second-origin fixture shell for single-port opaque-sandbox renderer
delivery (TASK-017-02 / TASK-018-01). Uses a disposable Haeryong profile,
loopback Chrome and a local HTTPS relay proxying /r/*, /rd/*, and
/__haeryong/loader.js to Haeryong's single port. The shell and relay are test
fixtures and carry no Gul implementation or deployment evidence.
"""
import argparse
from contextlib import ExitStack
import hashlib
import http.client
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import re
import ssl
import subprocess
import sys
import tempfile
import threading
from urllib.parse import quote, urlencode, urlsplit

REPO = Path(__file__).resolve().parents[5]
sys.path.insert(0, str(REPO))
from tests.e2e.harness import Product, operation, port
from tests.e2e.test_cockpit import (
    assert_refusal, call, configure, render_headers, shell_entry, socket_end,
)
from tests.e2e.test_lifecycle import commit, transition
from tests.e2e.test_purge import purge_plan, wait_metadata

HOST = "haeryong-cockpit.test"
NESTED = "deep/둘째 +%.html"
QUERY = "page_query=authored%26value&x=a+b&x=%2F"
FRAGMENT = "anchor=%ED%95%9C%23"
SHELL_COOKIE = "fixture_shell=host-only-fixture"
PAGE = """<!doctype html><meta charset=utf-8><h1 id=main>Authored first</h1>
<a id=next href="NEXT">Second</a>
<iframe id=nested src="./nested.html"></iframe>
<script type=module src="./main.js"></script>"""
SHELL = """<!doctype html><meta charset=utf-8><title>Offline fixture shell</title>
<iframe id=delivery name=delivery sandbox="allow-scripts allow-forms allow-popups"></iframe>
<script>
localStorage.setItem('fixture-shell-secret', 'shell-storage-fixture');
window.ignoredActions = 0;
window.acceptedContext = [];
window.invalidateDelivery = () => document.querySelector('#delivery')?.remove();
window.addEventListener('message', event => {
  const frame = document.querySelector('#delivery');
  if (!frame || event.source !== frame.contentWindow || event.origin !== 'null') return;
  if (event.data?.type !== 'viewer.loaded' || typeof event.data.announcement_id !== 'string') {
    if (event.data?.type === 'management.delete') window.ignoredActions++;
    return;
  }
  window.acceptedContext.push(event.data.type);
});
</script>"""


class FixtureBrowser:
    def __init__(self, cli, work, env, proof):
        self.cli, self.work, self.env, self.proof = cli, work, env, proof
        self.sessions = set()

    def command(self, name, *args, result=False, secret=None):
        output = subprocess.run(
            [str(self.cli), "--session=" + name, *args],
            cwd=self.work, env=self.env, text=True, capture_output=True, timeout=70,
        )
        if output.returncode or "### Error" in output.stdout:
            def snippet(value):
                if secret:
                    value = value.replace(secret, "[redacted]")
                return value.strip()[-1200:]

            self.proof.setdefault("browser_failure", {
                "session": name, "command": args[0], "exit": output.returncode,
                "stdout": snippet(output.stdout.split("### Ran", 1)[0]),
                "stderr": snippet(output.stderr),
            })
            raise AssertionError("Chrome fixture command failed")
        if result:
            match = re.search(r"### Result\s*\n", output.stdout)
            assert match, "Chrome did not return fixture observations"
            return json.JSONDecoder().raw_decode(output.stdout[match.end():].lstrip())[0]

    def open(self, name, origin):
        self.sessions.add(name)
        self.command(name, "open", origin, "--browser", "chrome", "--profile", str(self.work / name),
                     "--config", str(self.work / "playwright-cli.json"))

    def run(self, name, code, data=None):
        secret = data.get("secret") if isinstance(data, dict) else None
        return self.command(name, "run-code", code.replace("FIXTURE_INPUT", json.dumps(data)),
                            result=True, secret=secret)

    def close_session(self, name):
        self.command(name, "close")
        self.sessions.remove(name)

    def close(self):
        for name in sorted(self.sessions):
            try:
                self.close_session(name)
            except AssertionError:
                self.proof.setdefault("cleanup_failures", []).append(name)
        assert not self.proof.get("cleanup_failures"), "Chrome fixture cleanup failed"


class FixtureHTTPServer(ThreadingHTTPServer):
    def __init__(self, address, handler, tls=None):
        self._tls = tls
        super().__init__(address, handler)

    def finish_request(self, request, client_address):
        if self._tls is not None:
            try:
                request = self._tls.wrap_socket(request, server_side=True)
            except OSError:
                return
        super().finish_request(request, client_address)


def fixture_server(stack, handler, tls=None):
    server = FixtureHTTPServer(("127.0.0.1", 0), handler, tls=tls)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    stack.callback(thread.join)
    stack.callback(server.server_close)
    stack.callback(server.shutdown)
    return server.server_port


class FixtureHandler(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def do_GET(self):
        self.send_response(200)
        self.send_header("Content-Type", "text/html; charset=utf-8")
        self.send_header("Cache-Control", "no-store")
        if isinstance(self.connection, ssl.SSLSocket):
            self.send_header("Set-Cookie", SHELL_COOKIE + "; Secure; HttpOnly; SameSite=Strict; Path=/")
        body = SHELL.encode()
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


def remote_shell_handler(upstream_port, seen_cookie_denied):
    """Simulates a remote Gul host serving the shell HTML on / and proxying
    /r/*, /rd/*, and /__haeryong/loader.js directly to Haeryong's single port.
    """
    class RemoteShell(FixtureHandler):
        def do_GET(self):
            path = urlsplit(self.path).path
            if not (path.startswith(("/r/", "/rd/")) or path == "/__haeryong/loader.js"):
                super().do_GET()
                return
            conn = http.client.HTTPConnection("127.0.0.1", upstream_port, timeout=15)
            fields = {k: v for k, v in self.headers.items() if k.lower() not in {"connection", "accept-encoding"}}
            cookies = self.headers.get("Cookie", "")
            has_shell_cookie = SHELL_COOKIE in cookies
            try:
                conn.request("GET", self.path, headers=fields)
                upstream = conn.getresponse()
                answer = upstream.read()
                if has_shell_cookie and upstream.status == 403:
                    seen_cookie_denied.set()
                self.send_response(upstream.status)
                for key, value in upstream.getheaders():
                    if key.lower() not in {"connection", "transfer-encoding", "content-length", "server", "date"}:
                        self.send_header(key, value)
                self.send_header("Content-Length", str(len(answer)))
                self.end_headers()
                self.wfile.write(answer)
            finally:
                conn.close()

    return RemoteShell


def build_tls(work, env):
    key, crt = work / "fixture.key", work / "fixture.crt"
    subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
                    "-subj", "/CN=" + HOST, "-keyout", str(key), "-out", str(crt)],
                   env=env, check=True, capture_output=True, timeout=40)
    tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.load_cert_chain(crt, key)
    return tls


def open_delivery(product, target, shell, ref):
    route = f"/api/v1/versions/{target['version_id']}/render-sessions"
    headers = render_headers(shell, ref)
    status, response, _ = call(product, "POST", route, headers=headers | {"Idempotency-Key": operation()})
    assert status == 201, (status, response.get("error", {}).get("code"))
    data = response["data"]
    assert data["delivery"] == "single_port_opaque_sandbox"
    assert data["content_base_url"].startswith("/r/")
    return data


def load_delivery(browser, name, delivery, base_origin=None, page_path="first.html", expected=200):
    base = base_origin or delivery["render_origin"]
    url = base + delivery["content_base_url"] + page_path
    outcome = browser.run(name, """async page => {
      const data = FIXTURE_INPUT;
      const response = page.waitForResponse(r => r.url() === data.url && r.request().method() === 'GET');
      await page.locator('#delivery').evaluate((frame, url) => { frame.src = url; }, data.url);
      const result = await response;
      return {status: result.status(), csp: await result.headerValue('content-security-policy'),
              nosniff: await result.headerValue('x-content-type-options'),
              cache: await result.headerValue('cache-control'),
              acao: await result.headerValue('access-control-allow-origin'),
              acac: await result.headerValue('access-control-allow-credentials')};
    }""", {"url": url, "secret": delivery["content_base_url"]})
    assert outcome["status"] == expected, outcome
    return outcome


def read_page(browser, name, management):
    return browser.run(name, r"""async page => {
      const management = FIXTURE_INPUT;
      const frame = page.frameLocator('#delivery');
      const nestedConsoleErrors = [];
      const redact = s => String(s || '').replace(/\/(r|rd)\/[^/\s"'`]+/g, '/$1/[redacted]');
      const onConsole = m => { if (m.type() === 'error') nestedConsoleErrors.push(redact(m.text()).slice(0, 200)); };
      page.on('console', onConsole);
      try {
        await frame.locator('#main').waitFor();
        // N1 nested relative iframe hydration (fetch + <base href> + srcdoc).
        await frame.frameLocator('#nested').locator('#inner').waitFor({timeout: 30000});
      } catch (err) {
        const childDiag = page.frames().find(f => f.url().endsWith('/first.html'));
        const diag = childDiag ? await childDiag.evaluate(() => {
          const el = document.querySelector('#nested');
          return {
            readyState: document.readyState,
            present: Boolean(el),
            src: el ? (el.getAttribute('src') || '').replace(/\/(r|rd)\/[^/\s"'`]+/g, '/$1/[redacted]') : null,
            hasSrcdoc: el ? el.hasAttribute('srcdoc') : false,
            hasHydratedSrc: el ? el.hasAttribute('data-haeryong-hydrated-src') : false,
          };
        }).catch(e => ({evalError: String(e)})) : {childFrameFound: false};
        diag.consoleErrors = nestedConsoleErrors.slice(0, 5);
        throw Error('nested iframe hydration failed: ' + JSON.stringify(diag) + ' — ' + redact(err.message));
      } finally {
        page.off('console', onConsole);
      }
      const child = page.frames().find(f => f.url().endsWith('/first.html'));
      await child.waitForFunction(() => window.moduleReady === 'module' && window.workerReady === 'worker');
      await page.evaluate(() => { window.ignoredActions = 0; });
      const limits = await child.evaluate(async management => {
        let dom = false, storage = false, shellCookie = false;
        try { dom = Boolean(parent.document.body); } catch {}
        try { storage = Boolean(parent.localStorage.getItem('fixture-shell-secret')); } catch {}
        try { shellCookie = document.cookie.includes('fixture_shell'); } catch {}
        const managementRead = await fetch(management + '/api/v1/projects', {credentials:'include'})
          .then(response => response.ok).catch(() => false);
        const rendererAPI = await fetch(new URL('/api/v1/projects', location.href).href).then(response => response.ok).catch(() => false);
        parent.postMessage({type:'management.delete'}, '*');
        return {
          originNotNull: window.origin !== 'null',
          dom, storage, managementRead, rendererAPI, shellCookie,
          native: !!(window.runtime || window.wails || window.haeryongNative || window.fixtureSocket),
        };
      }, management);
      if (Object.values(limits).some(Boolean)) throw Error('frame boundary: ' + JSON.stringify(limits));
      await page.waitForFunction(() => window.ignoredActions === 1 && window.acceptedContext.length > 0);
      if (await page.evaluate(() => window.acceptedContext.some(type => type !== 'viewer.loaded')))
        throw Error('stray trusted message');
      return {nested:true, module:true, worker:true, opaqueOrigin:true, isolation:limits, forgedMessageIgnored:true};
    }""", management)


def frame_fetch(browser, name, rel_path):
    return browser.run(name, """async page => {
      const path = FIXTURE_INPUT;
      const child = page.frames().find(f => f.url().endsWith('/first.html'));
      const inFrame = await child.evaluate(async rel => {
        try { return { ok: true, status: (await fetch(rel, {cache:'no-store'})).status }; }
        catch { return { ok: false, url: new URL(rel, location.href).href }; }
      }, path);
      if (inFrame.ok) return inFrame.status;
      // Denied capability responses intentionally omit Access-Control-Allow-Origin: *;
      // confirm the underlying HTTP status directly.
      const resp = await page.request.get(inFrame.url, { headers: { 'Sec-Fetch-Dest': 'empty', 'Sec-Fetch-Mode': 'cors' } });
      return resp.status();
    }""", rel_path)


def top_level(browser, name, url, expected=None, secret=None):
    return browser.run(name, """async page => {
      const input = FIXTURE_INPUT;
      const tab = await page.context().newPage();
      try {
        const nav = await tab.goto(input.url, {waitUntil:'commit'});
        if (input.expected) {
          await tab.waitForURL(input.expected);
          return {url:tab.url()};
        }
        return {status:nav.status(), media:await nav.headerValue('content-type'), text:await nav.text()};
      } finally { await tab.close(); }
    }""", {"url": url, "expected": expected, "secret": secret})


def check_local(browser, proof, product, owner, target, shell_a, shell_b):
    ref_a = "gul:offlineFixturePrincipalA"
    ref_b = "gul:offlineFixturePrincipalB"
    a = open_delivery(product, target, shell_a, ref_a)
    b = open_delivery(product, target, shell_b, ref_b)
    assert a["render_origin"] == product.endpoint and b["render_origin"] == product.endpoint
    assert a["content_base_url"] != b["content_base_url"]

    browser.open("s1", shell_a["origin"])
    loaded_a = load_delivery(browser, "s1", a)
    assert loaded_a["csp"] == "sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self' " + shell_a["origin"]
    assert "allow-same-origin" not in loaded_a["csp"] and "9271" not in loaded_a["csp"]
    assert loaded_a["nosniff"] == "nosniff" and loaded_a["cache"] == "no-store"
    assert loaded_a["acao"] == "*" and loaded_a["acac"] is None
    proof["local_multi_page"] = read_page(browser, "s1", product.endpoint)

    # Ancestor chain CSP block: shell_b embeds shell_a which embeds a delivery bound to shell_a.
    blocked = open_delivery(product, target, shell_a, "gul:offlineFixtureBlocked")
    browser.open("s2", shell_b["origin"])
    observed = browser.run("s2", """async page => {
      const input = FIXTURE_INPUT;
      await page.locator('#delivery').evaluate((frame, origin) => {
        frame.removeAttribute('sandbox');
        frame.src = origin;
      }, input.parent);
      const inner = page.frameLocator('#delivery');
      await inner.locator('#delivery').waitFor();
      const response = page.waitForResponse(r => r.url() === input.url && r.request().method() === 'GET');
      const violation = page.waitForEvent('console', {predicate: m => m.text().includes('frame-ancestors')});
      await inner.locator('#delivery').evaluate((frame, url) => { frame.src = url; }, input.url);
      const result = await response;
      await violation;
      return {status: result.status(), csp: await result.headerValue('content-security-policy'),
              authored: await inner.frameLocator('#delivery').locator('#main').count()};
    }""", {"parent": shell_a["origin"], "url": blocked["render_origin"] + blocked["content_base_url"] + "first.html",
           "secret": blocked["content_base_url"]})
    assert observed == {"status": 200,
                        "csp": "sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self' " + shell_a["origin"],
                        "authored": 0}
    browser.close_session("s2")

    # Separate profile loads b cleanly; s1 clicks relative #next link.
    browser.open("s3", shell_b["origin"])
    load_delivery(browser, "s3", b)
    assert read_page(browser, "s3", product.endpoint)["nested"]

    assert browser.run("s1", """async page => {
      const frame = page.frameLocator('#delivery');
      await frame.locator('#next').click();
      await frame.locator('#second').waitFor();
      return true;
    }""")

    target_url = a["render_origin"] + a["content_base_url"] + quote(NESTED) + "?" + QUERY + "#" + FRAGMENT
    route = shell_a["reader_route_template"].format(**target)
    expected = shell_a["origin"] + route + "?" + urlencode(
        {"page": NESTED, "page_query": QUERY, "page_fragment": FRAGMENT},
    )
    assert top_level(browser, "s1", target_url, expected, secret=a["content_base_url"]) == {"url": expected}

    # Principal end revokes a immediately while leaving b alive.
    socket_end(product, ref_a)
    denied = top_level(browser, "s1", target_url, secret=a["content_base_url"])
    assert denied["status"] == 403 and denied["media"].startswith("text/plain")
    assert "Authored" not in denied["text"]
    assert frame_fetch(browser, "s3", "./nested.html") == 200
    renew_b = f"/api/v1/versions/{target['version_id']}/render-sessions/{b['session_id']}/renew"
    assert call(product, "POST", renew_b, headers=render_headers(shell_b, ref_b))[0] == 200

    # New login recovers immediately on s1.
    browser.run("s1", "async page => {await page.goto(FIXTURE_INPUT); return true;}", shell_a["origin"])
    recovered = open_delivery(product, target, shell_a, "gul:offlineFixtureNewLogin")
    load_delivery(browser, "s1", recovered)
    assert read_page(browser, "s1", product.endpoint)["nested"]
    proof["local_parent_lifecycle"] = {"redirect_url": expected, "csp_blocked": True,
                                       "separate_profile_survived": True,
                                       "ended_redirect": denied["status"], "new_login_recovered": True}

    # Shell route policy change revokes b (403) while keeping s1 alive (200).
    configure(product, owner, {"shell_origins": [shell_a, shell_entry(shell_b["origin"], route="/reader/{version_id}")]})
    assert frame_fetch(browser, "s3", "./nested.html") == 403
    assert frame_fetch(browser, "s1", "./nested.html") == 200
    # Shell removal + re-registration permanently ends s1 (never revives).
    configure(product, owner, {"shell_origins": [shell_b]})
    configure(product, owner, {"shell_origins": [shell_a, shell_b]})
    invalidated = browser.run("s1", """async page => {
      const child = page.frames().find(f => f.url().endsWith('/first.html'));
      const inFrame = await child.evaluate(async () => {
        try { return { ok: true, status: (await fetch('./nested.html', {cache:'no-store'})).status }; }
        catch { return { ok: false, url: new URL('./nested.html', location.href).href }; }
      });
      const status = inFrame.ok ? inFrame.status : (await page.request.get(inFrame.url, { headers: { 'Sec-Fetch-Dest': 'empty', 'Sec-Fetch-Mode': 'cors' } })).status();
      if (status === 403) await page.evaluate(() => window.invalidateDelivery());
      return {status, frameRemoved:(await page.locator('#delivery').count()) === 0};
    }""")
    assert invalidated == {"status": 403, "frameRemoved": True}

    # Restart permanently invalidates prior capability tokens (Case 5).
    browser.run("s1", "async page => {await page.goto(FIXTURE_INPUT); return true;}", shell_a["origin"])
    repeat_ref = "gul:offlineFixtureNewLogin"
    before_restart = open_delivery(product, target, shell_a, repeat_ref)
    load_delivery(browser, "s1", before_restart)
    assert read_page(browser, "s1", product.endpoint)["nested"]
    product.stop()
    product.start()
    stale_after_restart = top_level(browser, "s1",
                                    before_restart["render_origin"] + before_restart["content_base_url"] + "first.html",
                                    secret=before_restart["content_base_url"])
    assert stale_after_restart["status"] == 403
    after_restart = open_delivery(product, target, shell_a, repeat_ref)
    assert after_restart["content_base_url"] != before_restart["content_base_url"]
    assert load_delivery(browser, "s1", after_restart)["status"] == 200
    assert read_page(browser, "s1", product.endpoint)["nested"]
    proof["restart_capability"] = {"prior_token_status": 403, "fresh_status": 200, "rendered": True}

    # Trash and purge revoke live capability delivery (403).
    b = open_delivery(product, target, shell_b, ref_b)
    load_delivery(browser, "s3", b)
    assert frame_fetch(browser, "s3", "./nested.html") == 200
    transition(product, owner, target["document_id"], "trash")
    assert frame_fetch(browser, "s3", "./nested.html") == 403
    outcome = commit(product, owner, purge_plan(product, owner, target["document_id"]))
    wait_metadata(product, owner, outcome["job_id"])
    assert frame_fetch(browser, "s3", "./nested.html") == 403
    proof["live_invalidation"] = {"route_policy": 403, "registry_removal_and_reregistration": invalidated,
                                  "trash": 403, "purge": 403}
    browser.close_session("s1")
    browser.close_session("s3")


def create_non_ai_draft(product, owner, work, source):
    project = product.data("GET", "/api/v1/projects", client=owner)["items"][0]["project_id"]
    opened = product.cli(
        ["authoring", "open", "--data-dir", str(product.data_dir),
         "--operation-id", operation(), "--project", project],
        client=owner,
    )["data"]
    root = Path(opened["absolute_path"])
    for item in source.rglob("*"):
        rel = item.relative_to(source)
        dest = root / rel
        if item.is_dir():
            dest.mkdir(parents=True, exist_ok=True)
        else:
            dest.parent.mkdir(parents=True, exist_ok=True)
            dest.write_bytes(item.read_bytes())
    lease = work / f"lease-{operation()}.json"
    lease.write_text(json.dumps(opened), encoding="utf-8")
    submitted = product.cli(
        ["authoring", "submit", "--data-dir", str(product.data_dir),
         "--operation-id", operation(), "--input", str(lease)],
        client=owner,
    )["data"]
    return submitted["draft"]


def open_draft_delivery(product, draft, shell, ref, page_path="first.html"):
    route = f"/api/v1/drafts/{draft['draft_id']}/render-sessions"
    headers = render_headers(shell, ref) | {"Idempotency-Key": operation(), "If-Match": draft["etag"]}
    status, response, _ = call(product, "POST", route, body={"page_path": page_path}, headers=headers)
    assert status == 201, (status, response.get("error", {}).get("code"))
    data = response["data"]
    assert data["delivery"] == "single_port_opaque_sandbox"
    assert data["content_base_url"].startswith("/rd/")
    return data


def https_probe(remote_port, path, headers):
    ctx = ssl._create_unverified_context()
    conn = http.client.HTTPSConnection("127.0.0.1", remote_port, context=ctx, timeout=15)
    try:
        conn.request("GET", path, headers={"Host": f"{HOST}:{remote_port}", **headers})
        resp = conn.getresponse()
        body = resp.read()
        return resp.status, {k.lower(): v for k, v in resp.getheaders()}, body
    finally:
        conn.close()


def check_remote(browser, proof, product, owner, published, shell, unregistered, cookie_seen, work, source, remote_port):
    ref = "gul:offlineFixturePrivate"
    # Unregistered remote shell is refused with 403.
    route = f"/api/v1/versions/{published['version_id']}/render-sessions"
    assert_refusal(call(product, "POST", route,
                        headers=render_headers(unregistered, ref) | {"Idempotency-Key": operation()}),
                   403, "FORBIDDEN", "shell_origin_unregistered")
    # Registered remote Gul shell succeeds independently of Haeryong network.remote_enabled == False and zero renderer_mappings!
    cfg = product.data("GET", "/api/v1/configuration", client=owner)["configuration"]
    assert cfg["network"]["remote_enabled"] is False
    assert cfg["network"].get("renderer_mappings", []) == []

    delivery = open_delivery(product, published, shell, ref)
    assert "render_origin" not in delivery
    browser.open("s4", shell["origin"])
    # Bogus capability URL carrying only the shell cookie is denied with 403.
    denied = top_level(browser, "s4", shell["origin"] + "/r/" + ("0" * 64) + "/first.html")
    assert denied["status"] == 403 and cookie_seen.wait(timeout=5)
    loaded = load_delivery(browser, "s4", delivery, base_origin=shell["origin"])
    assert loaded["csp"] == "sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self' " + shell["origin"]
    assert "9271" not in loaded["csp"]
    assert read_page(browser, "s4", product.endpoint)["nested"]

    # Explicit Cookie + Authorization zero-authority checks on /r/, /rd/, and /__haeryong/loader.js.
    auth_cookie_headers = {
        "Cookie": SHELL_COOKIE,
        "Authorization": "Bearer " + owner["token"],
    }
    r_bogus_status, _, _ = https_probe(remote_port, "/r/" + ("0" * 64) + "/first.html", auth_cookie_headers)
    rd_bogus_status, _, _ = https_probe(remote_port, "/rd/" + ("0" * 64) + "/first.html", auth_cookie_headers)
    assert r_bogus_status == 403 and rd_bogus_status == 403
    session_before = product.data("GET", "/api/v1/session", client=owner, headers={"Haeryong-Passive-Read": "1"})["last_seen_at"]
    loader_plain_status, loader_plain_hdrs, loader_plain_body = https_probe(remote_port, "/__haeryong/loader.js", {})
    loader_auth_status, loader_auth_hdrs, loader_auth_body = https_probe(remote_port, "/__haeryong/loader.js", auth_cookie_headers)
    assert loader_plain_status == 200 and loader_auth_status == 200
    assert loader_plain_body == loader_auth_body
    assert loader_auth_hdrs.get("cache-control") == "no-store"
    assert loader_auth_hdrs.get("x-content-type-options") == "nosniff"
    assert loader_auth_hdrs.get("access-control-allow-origin") == "*"
    assert "set-cookie" not in loader_auth_hdrs and "access-control-allow-credentials" not in loader_auth_hdrs
    session_after = product.data("GET", "/api/v1/session", client=owner, headers={"Haeryong-Passive-Read": "1"})["last_seen_at"]
    assert session_after == session_before

    # Non-AI features.drafts remote /rd/{token}/... draft preview, top-level deflection,
    # remote POST .../publish, remote POST .../reject, and remote PATCH /drafts/{id} 403 refusal.
    draft_pub = create_non_ai_draft(product, owner, work, source)
    assert draft_pub["default_page"] == "deep/둘째 +%.html"
    draft_delivery = open_draft_delivery(product, draft_pub, shell, ref, page_path="first.html")
    assert "render_origin" not in draft_delivery

    # Direct top-level navigation to valid /rd/ capability URL is deflected with 403 inert text/plain.
    rd_top = top_level(browser, "s4", shell["origin"] + draft_delivery["content_base_url"] + "first.html",
                       secret=draft_delivery["content_base_url"])
    assert rd_top["status"] == 403 and rd_top["media"].startswith("text/plain")
    assert "Authored" not in rd_top["text"]

    # Valid /rd/ capability loads inside sandboxed iframe with dual CSP: sandbox + frame-ancestors.
    rd_loaded = load_delivery(browser, "s4", draft_delivery, base_origin=shell["origin"], page_path="first.html")
    assert rd_loaded["csp"] == "sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self' " + shell["origin"]
    assert "allow-same-origin" not in rd_loaded["csp"] and "9271" not in rd_loaded["csp"]
    assert rd_loaded["nosniff"] == "nosniff" and rd_loaded["cache"] == "no-store"
    assert rd_loaded["acao"] == "*" and rd_loaded["acac"] is None
    rd_page_obs = read_page(browser, "s4", product.endpoint)
    assert rd_page_obs["nested"] and rd_page_obs["opaqueOrigin"]

    # Remote PATCH /api/v1/drafts/{id} is refused 403 FORBIDDEN.
    assert_refusal(
        call(product, "PATCH", f"/api/v1/drafts/{draft_pub['draft_id']}",
             body={"action": "reject"},
             headers={"Aquarium-Origin": "remote", "Idempotency-Key": operation(), "If-Match": draft_pub["etag"]}),
        403, "FORBIDDEN",
    )

    # Remote POST /api/v1/drafts/{id}/publish succeeds (200) and revokes prior /rd/ delivery (403).
    pub_status, pub_body, _ = call(
        product, "POST", f"/api/v1/drafts/{draft_pub['draft_id']}/publish",
        body={},
        headers={"Aquarium-Origin": "remote", "Idempotency-Key": operation(), "If-Match": draft_pub["etag"]},
    )
    assert pub_status == 200 and pub_body["data"]["state"] == "published"
    post_pub_status, _, _ = https_probe(
        remote_port,
        draft_delivery["content_base_url"] + "nested.html",
        {"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "cors"},
    )
    assert post_pub_status == 403

    # Second non-AI draft -> remote POST /api/v1/drafts/{id}/reject succeeds (200).
    draft_rej = create_non_ai_draft(product, owner, work, source)
    rej_status, rej_body, _ = call(
        product, "POST", f"/api/v1/drafts/{draft_rej['draft_id']}/reject",
        body={},
        headers={"Aquarium-Origin": "remote", "Idempotency-Key": operation(), "If-Match": draft_rej["etag"]},
    )
    assert rej_status == 200 and rej_body["data"]["state"] == "rejected"

    proof["private_https_single_port"] = {
        "remote_enabled_false_independent": True,
        "zero_renderer_mappings": True,
        "unregistered_refused": True,
        "shell_cookie_only_denied": denied["status"],
        "r_cookie_and_auth_denied": r_bogus_status,
        "rd_cookie_and_auth_denied": rd_bogus_status,
        "loader_cookie_and_auth_zero_authority": True,
        "rendered": True,
        "remote_draft_rd_rendered": True,
        "remote_draft_rd_top_level_deflected": rd_top["status"],
        "remote_draft_patch_denied": 403,
        "remote_draft_publish_status": pub_status,
        "remote_draft_post_publish_rd_revoked": 403,
        "remote_draft_reject_status": rej_status,
    }


def fixture_tree(work):
    source = work / "source"
    (source / "deep").mkdir(parents=True)
    (source / "first.html").write_text(PAGE.replace("NEXT", "./" + quote(NESTED) + "?" + QUERY + "#" + FRAGMENT))
    (source / NESTED).write_text("<h1 id=second>Authored second</h1>")
    (source / "nested.html").write_text("<h2 id=inner>Nested same-version frame</h2>")
    # W1: Classic Blob Worker inside opaque-sandbox iframe (origin: "null").
    (source / "main.js").write_text(
        "import {value} from './module.js'; window.moduleReady=value;\n"
        "const blob = new Blob(['postMessage(\"worker\");'], {type: 'text/javascript'});\n"
        "new Worker(URL.createObjectURL(blob)).onmessage = event => window.workerReady = event.data;\n"
    )
    (source / "module.js").write_text("export const value='module';")
    return source


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--browser-cli", type=Path, required=True)
    parser.add_argument("--scratch-root", type=Path, required=True)
    parser.add_argument("--receipt", type=Path, required=True)
    parser.add_argument("--race", action="store_true", help="build the daemon with -race instrumentation")
    parser.add_argument("--binary", type=Path, help="reuse a prebuilt haeryong_test_state binary")
    args = parser.parse_args()
    proof = {"scope": __doc__, "passed": False, "provider_calls": 0,
             "race_instrumented": bool(args.race),
             "driver_sha256": hashlib.sha256(Path(__file__).read_bytes()).hexdigest()}
    os.umask(0o077)
    try:
        with ExitStack() as stack:
            scratch = args.scratch_root.resolve(strict=True)
            work = Path(stack.enter_context(tempfile.TemporaryDirectory(prefix="hr3-", dir=scratch))).resolve()
            sockets = Path(stack.enter_context(tempfile.TemporaryDirectory(prefix="hr3-", dir="/tmp"))).resolve()
            env = os.environ | {"TMPDIR": str(work), "PLAYWRIGHT_DAEMON_SOCKETS_DIR": str(sockets),
                                "PWTEST_SOCKETS_DIR": str(sockets), "PLAYWRIGHT_DAEMON_SESSION_DIR": str(work / "sessions"),
                                "GOPROXY": "off", "GOSUMDB": "off", "GOTOOLCHAIN": "local"}
            (work / "playwright-cli.json").write_text(json.dumps({"browser": {
                "launchOptions": {"headless": True, "args": ["--host-resolver-rules=MAP " + HOST + " 127.0.0.1", "--no-proxy-server"]},
                "contextOptions": {"ignoreHTTPSErrors": True}}}))
            browser = FixtureBrowser(args.browser_cli.resolve(strict=True), work, env, proof)
            stack.callback(browser.close)
            if args.binary is not None:
                build = args.binary.resolve(strict=True)
                if not build.is_file() or not os.access(build, os.X_OK):
                    raise RuntimeError(f"Prebuilt cockpit renderer binary is not executable: {build}")
            else:
                build = work / "haeryong"
                cmd = ["go", "build"]
                if args.race:
                    cmd.append("-race")
                cmd.extend(["-tags", "haeryong_test_state", "-o", str(build), "./cmd/haeryong"])
                subprocess.run(cmd, cwd=REPO, env=env, check=True, capture_output=True, timeout=120)
            proof["binary_sha256"] = hashlib.sha256(build.read_bytes()).hexdigest()
            previous = os.environ.get("HAERYONG_TEST_STATE_DIR")
            os.environ["HAERYONG_TEST_STATE_DIR"] = str(work / "app-state")
            if previous is None:
                stack.callback(os.environ.pop, "HAERYONG_TEST_STATE_DIR")
            else:
                stack.callback(os.environ.__setitem__, "HAERYONG_TEST_STATE_DIR", previous)
            product = Product(build, work)
            stack.callback(product.close)
            product.initialize()
            product.start()
            owner = product.owner("offline fixture owner")
            source = fixture_tree(work)
            target = product.import_tree(owner, source)[2]
            a = shell_entry(f"http://127.0.0.1:{fixture_server(stack, FixtureHandler)}")
            b = shell_entry(f"http://127.0.0.1:{fixture_server(stack, FixtureHandler)}")
            configure(product, owner, {"shell_origins": [a, b]})
            check_local(browser, proof, product, owner, target, a, b)

            published = product.import_tree(owner, source, extra=("--new-document",))[2]
            tls = build_tls(work, env)
            cookie_seen = threading.Event()
            remote_port = fixture_server(stack, remote_shell_handler(product.address, cookie_seen), tls)
            shell = shell_entry(f"https://{HOST}:{remote_port}", "remote")
            unregistered = shell_entry(f"https://different.test:{port()}", "remote")
            configure(product, owner, {"shell_origins": [shell]})
            check_remote(browser, proof, product, owner, published, shell, unregistered, cookie_seen, work, source, remote_port)
        proof["passed"] = True
    finally:
        with args.receipt.open("x", encoding="utf-8") as stream:
            json.dump(proof, stream, ensure_ascii=False, indent=2)
            stream.write("\n")


if __name__ == "__main__":
    main()
