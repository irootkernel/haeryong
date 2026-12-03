"""Offline second-origin fixture shell for TASK-014-03. Uses a disposable
Haeryong profile, loopback Chrome and a local HTTPS relay. The shell and relay
are test fixtures and carry no Gul implementation or deployment evidence.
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
    assert_refusal, call, configure, render_headers, set_network, shell_entry, socket_end,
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
<iframe id=nested src="/nested.html"></iframe>
<script type=module src="/main.js"></script>"""
SHELL = """<!doctype html><meta charset=utf-8><title>Offline fixture shell</title>
<iframe id=delivery name=delivery></iframe>
<script>
localStorage.setItem('fixture-shell-secret', 'shell-storage-fixture');
window.ignoredActions = 0;
window.acceptedContext = [];
window.invalidateDelivery = () => document.querySelector('#delivery')?.remove();
window.addEventListener('message', event => {
  const frame = document.querySelector('#delivery');
  if (event.source !== frame.contentWindow || event.origin !== window.expectedRenderer) return;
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
        handoff = data.get("handoff", data) if isinstance(data, dict) else {}
        return self.command(name, "run-code", code.replace("FIXTURE_INPUT", json.dumps(data)),
                            result=True, secret=handoff.get("secret"))

    def close_session(self, name):
        self.command(name, "close")
        self.sessions.remove(name)

    def close(self):
        for name in sorted(self.sessions):
            # Also clean up a partially opened browser after a failed startup.
            try:
                self.close_session(name)
            except AssertionError:
                self.proof.setdefault("cleanup_failures", []).append(name)
        assert not self.proof.get("cleanup_failures"), "Chrome fixture cleanup failed"


def fixture_server(stack, handler, tls=None):
    server = ThreadingHTTPServer(("127.0.0.1", 0), handler)
    if tls:
        server.socket = tls.wrap_socket(server.socket, server_side=True)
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


def relay_handler(upstream, seen_cookie_only):
    class Relay(FixtureHandler):
        def forward(self):
            conn = http.client.HTTPConnection("127.0.0.1", upstream, timeout=15)
            fields = {k: v for k, v in self.headers.items() if k.lower() not in {"connection", "accept-encoding"}}
            cookies = self.headers.get("Cookie", "")
            shell_cookie_only = self.command == "GET" and SHELL_COOKIE in cookies and "hyr_ext_" not in cookies
            body = self.rfile.read(int(self.headers.get("Content-Length", "0")))
            try:
                conn.request(self.command, self.path, body=body, headers=fields)
                upstream_response = conn.getresponse()
                answer = upstream_response.read()
                if shell_cookie_only and upstream_response.status == 403:
                    seen_cookie_only.set()
                self.send_response(upstream_response.status)
                for key, value in upstream_response.getheaders():
                    if key.lower() not in {"connection", "transfer-encoding", "content-length", "server", "date"}:
                        self.send_header(key, value)
                self.send_header("Content-Length", str(len(answer)))
                self.end_headers()
                self.wfile.write(answer)
            finally:
                conn.close()

        do_GET = do_POST = forward

    return Relay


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
    return response["data"]


def handoff_data(delivery):
    offer = delivery["handoff"]
    return {"url": offer["url"] + "?page=%2Ffirst.html", "secret": offer["secret"],
            "origin": delivery["render_origin"]}


SUBMIT = """(data) => {
  window.expectedRenderer = data.origin;
  const form = document.createElement('form');
  form.method = 'POST'; form.target = 'delivery'; form.action = data.url;
  const input = document.createElement('input');
  input.name = 'secret'; input.value = data.secret; input.type = 'hidden';
  form.append(input); document.body.append(form); form.submit(); form.remove();
}"""


def handoff(browser, name, delivery, expected=200):
    outcome = browser.run(name, """async page => {
      const data = FIXTURE_INPUT;
      const response = page.waitForResponse(r => r.url() === data.url && r.request().method() === 'POST');
      await page.evaluate(""" + SUBMIT + """, data);
      const result = await response;
      return {status:result.status(), csp:await result.headerValue('content-security-policy')};
    }""", handoff_data(delivery))
    assert outcome["status"] == expected, outcome
    return outcome


def read_page(browser, name, management):
    return browser.run(name, """async page => {
      const management = FIXTURE_INPUT;
      const frame = page.frameLocator('#delivery');
      await frame.locator('#main').waitFor();
      await frame.frameLocator('#nested').locator('#inner').waitFor();
      const child = page.frames().find(f => f.url().endsWith('/first.html'));
      await child.waitForFunction(() => window.moduleReady === 'module' && window.workerReady === 'worker');
      await page.evaluate(() => { window.ignoredActions = 0; });
      const limits = await child.evaluate(async management => {
        let dom = false, storage = false;
        try { dom = Boolean(parent.document.body); } catch {}
        try { storage = Boolean(parent.localStorage.getItem('fixture-shell-secret')); } catch {}
        const managementRead = await fetch(management + '/api/v1/projects', {credentials:'include'})
          .then(response => response.ok).catch(() => false);
        const rendererAPI = await fetch('/api/v1/projects').then(response => response.ok).catch(() => false);
        parent.postMessage({type:'management.delete'}, '*');
        return {dom,storage,managementRead,rendererAPI,
                shellCookie:document.cookie.includes('fixture_shell'),
                native:!!(window.runtime || window.wails || window.haeryongNative || window.fixtureSocket)};
      }, management);
      if (Object.values(limits).some(Boolean)) throw Error('frame boundary');
      await page.waitForFunction(() => window.ignoredActions === 1 && window.acceptedContext.length > 0);
      if (await page.evaluate(() => window.acceptedContext.some(type => type !== 'viewer.loaded')))
        throw Error('stray trusted message');
      return {nested:true,module:true,worker:true,isolation:limits,forgedMessageIgnored:true};
    }""", management)


def frame_fetch(browser, name, path):
    return browser.run(name, """async page => {
      const child = page.frames().find(f => f.url().endsWith('/first.html'));
      return child.evaluate(async path => (await fetch(path,{cache:'no-store'})).status, FIXTURE_INPUT);
    }""", path)


def external_cookie_names(browser, name, delivery):
    return browser.run(name, """async page => {
      const input = FIXTURE_INPUT;
      const cookies = await page.context().cookies(input.origin);
      return cookies.filter(cookie => cookie.name.startsWith(input.prefix)).map(cookie => cookie.name).sort();
    }""", {"origin": delivery["render_origin"], "prefix": "hyr_ext_" + delivery["version_id"] + "_"})


def top_level(browser, name, url, expected=None):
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
    }""", {"url": url, "expected": expected})


def check_local(browser, proof, product, owner, target, shell_a, shell_b):
    ref_a = "gul:offlineFixturePrincipalA"
    ref_b = "gul:offlineFixturePrincipalB"
    a = open_delivery(product, target, shell_a, ref_a)
    b = open_delivery(product, target, shell_b, ref_b)
    assert a["render_origin"] == b["render_origin"]
    for wrong in (shell_b["origin"], product.endpoint, a["render_origin"], "null", ""):
        destination = urlsplit(a["handoff"]["url"])
        conn = http.client.HTTPConnection(destination.hostname, destination.port, timeout=10)
        fields = {"Content-Type": "application/x-www-form-urlencoded"}
        if wrong:
            fields["Origin"] = wrong
        try:
            conn.request("POST", destination.path, urlencode({"secret": a["handoff"]["secret"]}), fields)
            response = conn.getresponse()
            assert response.status == 403 and response.getheader("Set-Cookie") is None
            response.read()
        finally:
            conn.close()

    browser.open("s1", shell_a["origin"])
    assert handoff(browser, "s1", a)["csp"] == "frame-ancestors " + shell_a["origin"]
    proof["local_multi_page"] = read_page(browser, "s1", product.endpoint)
    csp = browser.run("s1", """async page => {
      const child = page.frames().find(f => f.url().endsWith('/first.html'));
      return child.evaluate(async () => (await fetch('/first.html')).headers.get('Content-Security-Policy'));
    }""")
    assert csp == "frame-ancestors 'self' " + shell_a["origin"]

    # Submit from A, but with B above it in the ancestor chain. The POST has
    # the authorized Origin and succeeds on the wire; Chrome must block its
    # response by inspecting the whole chain.
    blocked = open_delivery(product, target, shell_a, "gul:offlineFixtureBlocked")
    browser.open("s2", shell_b["origin"])
    observed = browser.run("s2", """async page => {
      const input = FIXTURE_INPUT;
      await page.locator('#delivery').evaluate((frame, origin) => frame.src = origin, input.parent);
      const inner = page.frameLocator('#delivery');
      await inner.locator('#delivery').waitFor();
      const parent = page.frames().find(f => f.url().startsWith(input.parent));
      const posted = page.waitForResponse(r => r.url() === input.handoff.url && r.request().method() === 'POST');
      const blocked = page.waitForEvent('console', {predicate:m => m.text().includes('frame-ancestors')});
      await parent.evaluate(""" + SUBMIT + """, input.handoff);
      const result = await posted;
      await blocked;
      return {status:result.status(), csp:await result.headerValue('content-security-policy'),
              authored:await inner.frameLocator('#delivery').locator('#main').count()};
    }""", {"parent": shell_a["origin"], "handoff": handoff_data(blocked)})
    assert observed == {"status": 200, "csp": "frame-ancestors " + shell_a["origin"], "authored": 0}
    browser.close_session("s2")

    # B in the same cookie jar cannot redeem or replace A. B in a separate
    # Chrome profile can redeem the same offer and render independently.
    browser.run("s1", "async page => {await page.goto(FIXTURE_INPUT); return true;}", shell_b["origin"])
    handoff(browser, "s1", b, 403)
    browser.open("s3", shell_b["origin"])
    handoff(browser, "s3", b)
    assert read_page(browser, "s3", product.endpoint)["nested"]
    browser.run("s1", "async page => {await page.goto(FIXTURE_INPUT); return true;}", shell_a["origin"])
    a = open_delivery(product, target, shell_a, ref_a)
    handoff(browser, "s1", a)
    assert browser.run("s1", """async page => {
      const frame = page.frameLocator('#delivery');
      await frame.locator('#next').click();
      await frame.locator('#second').waitFor();
      return true;
    }""")

    target_url = a["render_origin"] + "/" + quote(NESTED) + "?" + QUERY + "#" + FRAGMENT
    route = shell_a["reader_route_template"].format(**target)
    expected = shell_a["origin"] + route + "?" + urlencode(
        {"page": NESTED, "page_query": QUERY, "page_fragment": FRAGMENT},
    )
    assert top_level(browser, "s1", target_url, expected) == {"url": expected}
    socket_end(product, ref_a)
    denied = top_level(browser, "s1", target_url)
    assert denied["status"] == 403 and denied["media"].startswith("text/plain")
    assert "Authored" not in denied["text"]
    assert frame_fetch(browser, "s3", "/nested.html") == 200
    renew_b = f"/api/v1/versions/{target['version_id']}/render-sessions/{b['session_id']}/renew"
    assert call(product, "POST", renew_b, headers=render_headers(shell_b, ref_b))[0] == 200
    recovered = open_delivery(product, target, shell_a, "gul:offlineFixtureNewLogin")
    handoff(browser, "s1", recovered)
    assert read_page(browser, "s1", product.endpoint)["nested"]
    proof["local_parent_lifecycle"] = {"redirect_url": expected, "csp_blocked": True, "wrong_handoff_denied": True,
                                       "same_jar_refused": True, "separate_jar_survived": True,
                                       "ended_redirect": denied["status"], "new_login_recovered": True}

    configure(product, owner, {"shell_origins": [shell_a, shell_entry(shell_b["origin"], route="/reader/{version_id}")]})
    assert frame_fetch(browser, "s3", "/nested.html") == 401
    assert frame_fetch(browser, "s1", "/nested.html") == 200
    configure(product, owner, {"shell_origins": [shell_b]})
    configure(product, owner, {"shell_origins": [shell_a, shell_b]})
    invalidated = browser.run("s1", """async page => {
      const child = page.frames().find(f => f.url().endsWith('/first.html'));
      const status = await child.evaluate(async () => (await fetch('/nested.html', {cache:'no-store'})).status);
      if (status === 401) await page.evaluate(() => window.invalidateDelivery());
      return {status, frameRemoved:(await page.locator('#delivery').count()) === 0};
    }""")
    assert invalidated == {"status": 401, "frameRemoved": True}

    # Establish a valid slot, then restart with the same browser profile and
    # renderer origin. Its stale cookie must survive until the next handoff.
    browser.run("s1", "async page => {await page.goto(FIXTURE_INPUT); return true;}", shell_a["origin"])
    repeat_ref = "gul:offlineFixtureNewLogin"
    before_restart = open_delivery(product, target, shell_a, repeat_ref)
    handoff(browser, "s1", before_restart)
    assert read_page(browser, "s1", product.endpoint)["nested"]
    previous_cookies = external_cookie_names(browser, "s1", before_restart)
    assert len(previous_cookies) == 1 and previous_cookies[0].endswith(before_restart["session_id"])
    product.stop()
    product.start()
    after_restart = open_delivery(product, target, shell_a, repeat_ref)
    assert after_restart["render_origin"] == before_restart["render_origin"]
    assert external_cookie_names(browser, "s1", after_restart) == previous_cookies
    assert handoff(browser, "s1", after_restart)["status"] == 200
    assert read_page(browser, "s1", product.endpoint)["nested"]
    current_cookies = external_cookie_names(browser, "s1", after_restart)
    assert len(current_cookies) == 1 and current_cookies[0].endswith(after_restart["session_id"])
    assert current_cookies != previous_cookies
    proof["restart_handoff"] = {"status": 200, "sameProfile": True, "staleCookieEvicted": True, "rendered": True}

    b = open_delivery(product, target, shell_b, ref_b)
    handoff(browser, "s3", b)
    assert frame_fetch(browser, "s3", "/nested.html") == 200
    transition(product, owner, target["document_id"], "trash")
    assert frame_fetch(browser, "s3", "/nested.html") == 401
    outcome = commit(product, owner, purge_plan(product, owner, target["document_id"]))
    wait_metadata(product, owner, outcome["job_id"])
    assert frame_fetch(browser, "s3", "/nested.html") == 401
    proof["live_invalidation"] = {"route_policy": 401, "registry_removal_and_reregistration": invalidated,
                                  "trash": 401, "purge": 401}
    browser.close_session("s1")
    browser.close_session("s3")


def check_remote(browser, proof, product, owner, mapped, unmapped, shell, cross_site, cookie_seen):
    ref = "gul:offlineFixturePrivate"
    route = f"/api/v1/versions/{unmapped['version_id']}"
    assert_refusal(call(product, "POST", route + "/render-sessions",
                        headers=render_headers(shell, ref) | {"Idempotency-Key": operation()}),
                   503, "FEATURE_NOT_READY", "renderer_remote_ingress")
    wrong_site = f"/api/v1/versions/{mapped['version_id']}/render-sessions"
    assert_refusal(call(product, "POST", wrong_site,
                        headers=render_headers(cross_site, ref) | {"Idempotency-Key": operation()}),
                   503, "FEATURE_NOT_READY", "renderer_remote_ingress")
    status, data, fields = product.request("GET", route + "/file?path=first.html", client=owner, raw=True)
    assert status == 200 and data.startswith(b"<!doctype html>")
    assert next(v for k, v in fields.items() if k.lower() == "content-disposition").startswith("attachment")
    delivery = open_delivery(product, mapped, shell, ref)
    browser.open("s4", shell["origin"])
    denied = top_level(browser, "s4", delivery["render_origin"] + "/first.html")
    assert denied["status"] == 403 and cookie_seen.wait(timeout=5)
    assert handoff(browser, "s4", delivery)["csp"] == "frame-ancestors " + shell["origin"]
    assert read_page(browser, "s4", product.endpoint)["nested"]
    proof["private_https"] = {"mapped": True, "unmapped_attachment": True, "cross_site_refused": True,
                              "same_host_shell_cookie_without_delivery": denied["status"]}



def fixture_tree(work):
    source = work / "source"
    (source / "deep").mkdir(parents=True)
    (source / "first.html").write_text(PAGE.replace("NEXT", "/" + quote(NESTED) + "?" + QUERY + "#" + FRAGMENT))
    (source / NESTED).write_text("<h1 id=second>Authored second</h1>")
    (source / "nested.html").write_text("<h2 id=inner>Nested same-version frame</h2>")
    (source / "main.js").write_text(
        "import {value} from './module.js'; window.moduleReady=value;"
        "new Worker('/worker.js').onmessage = event => window.workerReady=event.data;"
    )
    (source / "module.js").write_text("export const value='module';")
    (source / "worker.js").write_text("postMessage('worker');")
    return source


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--browser-cli", type=Path, required=True)
    parser.add_argument("--scratch-root", type=Path, required=True)
    parser.add_argument("--receipt", type=Path, required=True)
    args = parser.parse_args()
    proof = {"scope": __doc__, "passed": False, "provider_calls": 0,
             "driver_sha256": hashlib.sha256(Path(__file__).read_bytes()).hexdigest()}
    os.umask(0o077)
    try:
        with ExitStack() as stack:
            scratch = args.scratch_root.resolve(strict=True)
            work = Path(stack.enter_context(tempfile.TemporaryDirectory(prefix="hr3-", dir=scratch))).resolve()
            # Playwright appends a workspace hash and session filename to
            # this path. Keep it short even under a deeply nested scratch root.
            sockets = Path(stack.enter_context(tempfile.TemporaryDirectory(prefix="hr3-", dir="/tmp"))).resolve()
            env = os.environ | {"TMPDIR": str(work), "PLAYWRIGHT_DAEMON_SOCKETS_DIR": str(sockets),
                                "PWTEST_SOCKETS_DIR": str(sockets), "PLAYWRIGHT_DAEMON_SESSION_DIR": str(work / "sessions"),
                                "GOPROXY": "off", "GOSUMDB": "off", "GOTOOLCHAIN": "local"}
            (work / "playwright-cli.json").write_text(json.dumps({"browser": {
                "launchOptions": {"headless": True, "args": ["--host-resolver-rules=MAP " + HOST + " 127.0.0.1", "--no-proxy-server"]},
                "contextOptions": {"ignoreHTTPSErrors": True}}}))
            browser = FixtureBrowser(args.browser_cli.resolve(strict=True), work, env, proof)
            stack.callback(browser.close)
            build = work / "haeryong"
            subprocess.run(["go", "build", "-tags", "haeryong_test_state", "-o", str(build), "./cmd/haeryong"],
                           cwd=REPO, env=env, check=True, capture_output=True, timeout=120)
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

            mapped = product.import_tree(owner, source, extra=("--new-document",))[2]
            unmapped = product.import_tree(owner, source, extra=("--new-document",))[2]
            tls = build_tls(work, env)
            shell = shell_entry(f"https://{HOST}:{fixture_server(stack, FixtureHandler, tls)}", "remote")
            other = shell_entry(f"https://different.test:{port()}", "remote")
            cookie_seen = threading.Event()
            upstream = port()
            remote_port = fixture_server(stack, relay_handler(upstream, cookie_seen), tls)
            mapping = {"version_id": mapped["version_id"], "origin": f"https://{HOST}:{remote_port}",
                       "upstream": f"http://127.0.0.1:{upstream}", "reassignable": False}
            # Network changes use a controlled restart. Apply through the
            # normal CLI so it can reconcile the acknowledgement if needed.
            set_network(product, owner, work, {"shell_origins": [shell, other],
                                               "network": {"renderer_mappings": [mapping]}})
            check_remote(browser, proof, product, owner, mapped, unmapped, shell, other, cookie_seen)
        proof["passed"] = True
    finally:
        with args.receipt.open("x", encoding="utf-8") as stream:
            json.dump(proof, stream, ensure_ascii=False, indent=2)
            stream.write("\n")


if __name__ == "__main__":
    main()
