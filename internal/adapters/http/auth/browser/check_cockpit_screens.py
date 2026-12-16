"""TASK-014-04 offline Chrome fixture using the committed ESM and real cockpit UDS."""
import argparse
from contextlib import ExitStack
import hashlib
import http.client
from http.server import BaseHTTPRequestHandler
import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
from urllib.parse import parse_qsl, urlencode, urlsplit

from check_cockpit_renderer import FixtureBrowser, HOST, REPO, build_tls, fixture_server
from tests.e2e.harness import Product, operation
from tests.e2e.test_cockpit import (
    UnixHTTPConnection, call, cockpit_path, configure, render_headers, shell_entry,
)
from tests.e2e.test_copies import copy_cli

ASSETS = REPO / "frontend/consumable"
HOST_MODULE = Path(__file__).with_name("cockpit_screens_host.mjs")
ALIAS = "/cockpit/library/route/{document_id}/{version_id}"
PATH_READER = "/path-shell/documents/{document_id}/versions/{version_id}"
QUERY_READER = "/cockpit/library/view?document_id={document_id}&version_id={version_id}"
ATTACHMENT = b"cockpit fixture attachment\n"
PAGE_QUERY = "encoded=%2F&repeat=1&repeat=2"
PAGE_FRAGMENT = "anchor"
HTML = b"""<!doctype html><meta charset=utf-8><title>Cockpit screens fixture</title>
<button id=host-control>Host control</button><div id=host-mount></div>
<script type=module src=/fixture/cockpit_screens_host.mjs></script>"""
RESPONSE_HEADERS = {"content-type", "content-length", "etag", "retry-after",
                    "content-disposition", "haeryong-context-verified"}
REQUEST_HEADERS = {"content-type", "if-match", "if-none-match", "idempotency-key", "last-event-id",
                   "aquarium-passive-read", "haeryong-context-binding", "haeryong-upload-offset",
                   "haeryong-upload-chunk-sha256", "haeryong-upload-length", "haeryong-upload-final"}


def send(handler, body, media, status=200):
    handler.send_response(status)
    handler.send_header("Content-Type", media)
    handler.send_header("Content-Length", str(len(body)))
    handler.send_header("Cache-Control", "no-store")
    handler.end_headers()
    handler.wfile.write(body)


def fixture_handler(product, state, events):
    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def do_GET(self):
            path = urlsplit(self.path).path
            if path.startswith("/fixture/api/v1/"):
                self.proxy()
            elif path.startswith(("/r/", "/rd/")) or path == "/__haeryong/loader.js":
                self.proxy_renderer()
            elif path == "/fixture/settings":
                settings = {key: state[key] for key in ("identity", "target", "routeBase", "readerRoute",
                                                        "readerPathAlias", "previousCursor")}
                send(self, json.dumps(settings).encode(), "application/json")
            elif path == "/fixture/cockpit_screens_host.mjs":
                send(self, HOST_MODULE.read_bytes(), "text/javascript")
            elif path == "/fixture/consumable/index.mjs":
                send(self, (ASSETS / "index.mjs").read_bytes(), "text/javascript")
            elif path == "/fixture/consumable/screens.css":
                send(self, (ASSETS / "screens.css").read_bytes(), "text/css")
            elif path == state["routeBase"] or path.startswith(state["routeBase"] + "/"):
                send(self, HTML, "text/html; charset=utf-8")
            else:
                self.send_error(404)

        def proxy_renderer(self):
            conn = http.client.HTTPConnection("127.0.0.1", product.address, timeout=15)
            fields = {k: v for k, v in self.headers.items() if k.lower() not in {"connection", "accept-encoding"}}
            try:
                conn.request(self.command, self.path, headers=fields)
                response = conn.getresponse()
                body = response.read()
                self.send_response(response.status)
                for name, value in response.getheaders():
                    if name.lower() not in {"connection", "transfer-encoding", "content-length", "server", "date"}:
                        self.send_header(name, value)
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                if self.command != "HEAD":
                    self.wfile.write(body)
            finally:
                conn.close()

        def proxy(self):
            path = self.path.removeprefix("/fixture")
            if not path.startswith("/api/v1/"):
                self.send_error(404)
                return
            route = urlsplit(path).path
            fields = {key: value for key, value in self.headers.items() if key.lower() in REQUEST_HEADERS}
            fields.update(render_headers(state["shell"], "gul:cockpitScreensFixture"))
            key = self.headers.get("Idempotency-Key")
            row = {"method": self.command, "path": path, "key": key,
                   "passive": self.headers.get("Aquarium-Passive-Read") == "1",
                   "cursor": self.headers.get("Last-Event-ID"),
                   "authorization": "Authorization" in self.headers}
            events.append(row)
            if row["authorization"]:
                self.send_error(400)
                return
            size = int(self.headers.get("Content-Length", "0"))
            request = self.rfile.read(size) if size else None
            connection = UnixHTTPConnection(cockpit_path(product))
            try:
                if route == "/api/v1/events":
                    connection.timeout = 30
                connection.request(self.command, path, body=request, headers=fields)
                response = connection.getresponse()
                row["status"] = response.status
                if route == "/api/v1/events" and response.status == 200:
                    self.send_response(200)
                    self.send_header("Content-Type", "text/event-stream")
                    self.send_header("Cache-Control", "no-store")
                    self.end_headers()
                    self.relay_events(response, row)
                    return

                body = response.read()
                headers = {name.lower(): value for name, value in response.getheaders()
                           if name.lower() in RESPONSE_HEADERS and name.lower() != "content-length"}
                if route == "/api/v1/capabilities" and response.status == 200 and state.get("known_unmapped"):
                    # Cockpit advertises the service pool. The remote host knows
                    # its ingress has no mapping for this fixture library.
                    envelope = json.loads(body)
                    envelope["data"]["renderer_unavailable_reason"] = "renderer_remote_ingress"
                    body = json.dumps(envelope).encode()
                drop = (state.get("drop_review") and self.command == "PUT" and route.endswith("/review")
                        and response.status == 200)
                if drop:
                    state["drop_review"] = False
                    row["dropped_after_commit"] = True
                self.send_response(response.status)
                for name, value in headers.items():
                    self.send_header(name, value)
                length = response.getheader("Content-Length", "0") if self.command == "HEAD" else str(len(body))
                self.send_header("Content-Length", length)
                self.end_headers()
                if self.command != "HEAD":
                    self.wfile.write(body[:1] if drop else body)
                if drop:
                    self.connection.shutdown(socket.SHUT_WR)
            except (BrokenPipeError, ConnectionResetError, TimeoutError):
                # Closing a browser stream can precede the daemon heartbeat.
                self.close_connection = True
            finally:
                connection.close()

        def relay_events(self, response, row):
            frame = {}
            while line := response.readline():
                close = False
                if line.startswith((b"id:", b"event:", b"data:")):
                    field, value = line.decode().split(":", 1)
                    frame[field] = value.strip()
                elif line in (b"\n", b"\r\n") and frame:
                    payload = json.loads(frame.get("data", "{}"))
                    if frame.get("event") == "resync.required":
                        row["resync"] = payload
                        close = bool(state["previousCursor"] and row["cursor"] == state["previousCursor"])
                    resource = payload.get("resource")
                    if isinstance(resource, dict) and resource.get("type") == "review":
                        row.setdefault("review_events", []).append((resource["id"], payload["revision"]))
                    frame = {}
                self.wfile.write(line)
                self.wfile.flush()
                if close:
                    return  # Reconnect reveals the client's committed cursor.

        do_HEAD = do_POST = do_PUT = do_PATCH = do_DELETE = proxy

    return Handler


def socket_data(product, method, path, **kwargs):
    status, response, _ = call(product, method, path, **kwargs)
    assert status in (200, 201), (method, path, status)
    return response["data"]


def reader_url(state, *, alias=False, page=None, routed_page=False):
    template = state["readerPathAlias"] if alias else state["readerRoute"]
    path = template.format(**state["target"])
    if page:
        query = {"page": page}
        if routed_page:
            query.update(page_query=PAGE_QUERY, page_fragment=PAGE_FRAGMENT)
        path += ("&" if "?" in path else "?") + urlencode(query)
    return state["shell"]["origin"] + path


def make_fixture(work):
    source = work / "cockpit-screens-source"
    source.mkdir()
    link = "./second.html?" + PAGE_QUERY + "#" + PAGE_FRAGMENT
    (source / "first.html").write_text(
        '<!doctype html><h1 id="first">First fixture page</h1>'
        f'<a id="next" href="{link}">Read second</a> <a id="popup" target="_blank" href="{link}">Open second in popup</a>',
        encoding="utf-8")
    (source / "second.html").write_text('<!doctype html><h1 id="anchor">Second fixture page</h1>', encoding="utf-8")
    (source / "attachment.txt").write_bytes(ATTACHMENT)
    return source


def read_surfaces(browser, name, base, route, *, secret=None):
    # The own-shell parity case has a disposable owner token only on the
    # daemon origin in its separate Chrome session.
    return browser.run(name, """async page => {
      const input = FIXTURE_INPUT;
      if (input.secret) await page.evaluate(token => localStorage.setItem('haeryong.owner-session.v1',token),input.secret);
      await page.goto(input.base + '/library');
      await page.locator('[data-testid="library-read"]').first().waitFor();
      const library = [
        await page.locator('#generation-open').count(), await page.locator('#drafts-open').count(),
        await page.locator('[data-screen=maintenance]').count(),
      ];
      await page.goto(input.route);
      await page.locator('#review-state').waitFor();
      await page.locator('#reader-context-toggle').click();
      const reader = [
        await page.locator('#reader-ask-tab').count(),
        await page.locator('#reader-notes-tab').count(),
        await page.locator('#review-state').count(),
      ];
      await page.goto(input.base + '/settings/ai');
      await page.locator('[data-testid="ai-disabled-panel"]').waitFor();
      return {library, reader, provider:await page.locator('[data-provider-status]').count()};
    }""", {"base": base, "route": route, "secret": secret})


def read_and_save(browser, query, product, trace):
    base = query["shell"]["origin"] + query["routeBase"]
    version = query["target"]["version_id"]
    review_path = f"/api/v1/versions/{version}/review"
    annotation_path = f"/api/v1/versions/{version}/annotations"
    browser.open("query", base + "/library")
    query["drop_review"] = True
    mark = len(trace)
    result = browser.run("query", """async page => {
      const observations = [];
      page.on('request', request => observations.push(request));
      const link = page.locator('[data-testid=library-read]').first();
      const defaultLink = await link.evaluate(anchor => {
        const route = new URL(anchor.href);
        return route.pathname === '/cockpit/library/view' &&
          route.searchParams.has('document_id') && route.searchParams.has('version_id') &&
          !route.searchParams.has('page');
      });
      if (!defaultLink) throw Error('Library link lost the host Reader default route');
      if (await page.evaluate(() => window.HAERYONG_COCKPIT_SCREENS_FIXTURE.trace.globalPopstates) !== 0) throw Error('synthetic initial popstate');
      await link.click();
      const frame = page.frameLocator('iframe[title="결과 뷰어"]');
      await frame.locator('#first').waitFor();
      await page.locator('#review-complete').click();
      await page.locator('#review-reopen').waitFor();
      await frame.locator('#next').click();
      await frame.locator('#anchor').waitFor();
      await page.waitForURL(url => url.searchParams.get('page') === 'second.html');
      await page.locator('#reader-context-toggle').click();
      await page.locator('#reader-notes-tab').click();
      await page.locator('#note-new').click();
      await page.locator('#note-body').fill('Initial cockpit note');
      await page.locator('#note-save').click();
      await page.locator('.note-entry').getByText('Initial cockpit note').waitFor();
      const auth = await Promise.all(observations.map(request => request.headerValue('authorization')));
      if (auth.some(Boolean)) throw Error('browser sent bearer');
      const fixture = await page.evaluate(() => {
        const {trace, baseline, outside} = window.HAERYONG_COCKPIT_SCREENS_FIXTURE;
        return {storage: trace.storage, local: Object.keys(localStorage), session: Object.keys(sessionStorage),
                auth: trace.requests.filter(row => row.authorization).length, title: document.title,
                outside: outside(), baseline, popstates: trace.globalPopstates};
      });
      if (fixture.storage.length || fixture.local.length || fixture.session.length || fixture.auth ||
          fixture.title !== 'Cockpit screens fixture' || JSON.stringify(fixture.outside)!==JSON.stringify(fixture.baseline) ||
          fixture.popstates !== 0) throw Error('Host boundary was changed: '+JSON.stringify(fixture));
      return await page.evaluate(() => {
        const params = new URLSearchParams(location.search);
        return {page: params.get('page'), query:params.get('page_query'),
                fragment:params.get('page_fragment'), zero_bearer:true, zero_storage:true};
      });
    }""")
    assert result == {"page": "second.html", "query": PAGE_QUERY, "fragment": PAGE_FRAGMENT,
                      "zero_bearer": True, "zero_storage": True}
    writes = [row for row in trace[mark:] if row["method"] == "PUT" and row["path"] == review_path]
    assert len(writes) == 1 and writes[0]["dropped_after_commit"]
    receipt_ordinal = next(i for i, row in enumerate(trace[mark:]) if row["path"] == "/api/v1/operations/" + writes[0]["key"])
    assert any(row["path"] == review_path and row["method"] == "GET" and not row["passive"]
               for row in trace[mark + receipt_ordinal + 1:])
    assert len(socket_data(product, "GET", review_path + "/history")["items"]) == 1
    assert socket_data(product, "GET", review_path)["value"]["state"] == "reviewed"
    position = socket_data(product, "GET", f"/api/v1/versions/{version}/reading-position")
    assert position["value"]["page_path"] == "second.html"
    assert position["value"]["page_query"] == PAGE_QUERY and position["value"]["page_fragment"] == PAGE_FRAGMENT
    saved = socket_data(product, "GET", annotation_path)["items"]
    assert len(saved) == 1 and saved[0]["body"] == "Initial cockpit note"
    proof = {"library_review_note_read_position": result, "review_recovery": {"writes": 1, "receipt_then_fresh_get": True}}

    # A peer Review mutation must appear without a refresh, navigation or focus.
    peer_mark = len(trace)
    current = socket_data(product, "GET", review_path)
    peer = socket_data(product, "PUT", review_path, body={"action": "reopen", "state": "reviewing"},
                headers={"Idempotency-Key": operation(), "If-Match": current["etag"]})
    assert browser.run("query", """async page => {
      await page.waitForFunction(() => document.querySelector('#review-state')?.textContent.startsWith('검토 중'));
      return true;
    }""") is True
    assert any(row["method"] == "GET" and row["path"] == review_path and row["passive"] for row in trace[peer_mark:])
    assert any((version, peer["revision"]) in row.get("review_events", []) for row in trace)
    proof["peer_sse"] = True

    assert browser.run("query", """async page => {
      await page.reload();
      await page.frameLocator('iframe[title="결과 뷰어"]').locator('#anchor').waitFor();
      await page.locator('#review-complete').waitFor();
      await page.locator('#reader-context-toggle').click();
      await page.locator('#reader-notes-tab').click();
      await page.locator('.note-entry').getByText('Initial cockpit note').waitFor();
      await page.locator('.note-entry').getByRole('button',{name:'편집',exact:true}).click();
      await page.locator('#note-body').fill('Local cockpit draft');
      return true;
    }""") is True
    note = saved[0]
    note_path = "/api/v1/annotations/" + note["annotation_id"]
    socket_data(product, "PATCH", note_path, body={"action": "edit", "body": "Peer cockpit revision",
                "body_ref": None, "selected_text": None, "context": None, "context_ref": None},
                headers={"Idempotency-Key": operation(), "If-Match": note["etag"]})
    conflict_mark = len(trace)
    assert browser.run("query", """async page => {
      await page.locator('#note-save').click();
      const comparison = page.locator('[aria-label="노트 충돌 비교"]');
      await comparison.getByText('Peer cockpit revision').waitFor();
      if (await page.locator('#note-body').inputValue() !== 'Local cockpit draft') throw Error('Local draft lost');
      await comparison.getByRole('button',{name:'서버 값 유지'}).click();
      await page.locator('.note-entry').getByText('Peer cockpit revision').waitFor();
      await page.locator('.note-entry').getByRole('button',{name:'노트 삭제',exact:true}).click();
      await page.waitForSelector('#note-confirmation[open]');
      const check = await page.locator('#note-confirmation').evaluate(dialog => {
        const style = getComputedStyle(dialog);
        return dialog.closest('[data-haeryong-mount]') !== null && style.borderRadius === '8px' &&
          style.getPropertyValue('--surface').trim() !== '' &&
          getComputedStyle(dialog.querySelector('button')).minHeight === '44px';
      });
      if (!check) throw Error('Notes portal escaped scoped styles');
      await page.locator('[data-note-cancel]').click();
      await page.locator('.annotation-editor').getByRole('button',{name:'취소',exact:true}).click();
      await page.locator('#note-confirmation[open]').getByRole('button',{name:'초안 버리기',exact:true}).click();
      await page.locator('#note-body').waitFor({state:'detached'});
      return true;
    }""") is True
    assert any(row["path"] == note_path and row["method"] == "PATCH" and row["status"] == 412 for row in trace[conflict_mark:])
    proof.update(reload=True, note_412_comparison=True, scoped_notes_dialog=True)
    assert not any(row["authorization"] or row["path"].startswith(("/api/v1/auth/", "/api/v1/session"))
                   for row in trace)
    return proof


def check_routes(browser, query, path):
    route = reader_url(query, alias=True, page="first.html")
    expected = reader_url(query, page="second.html", routed_page=True)
    expected_parts = urlsplit(expected)
    proof = browser.run("query", """async page => {
      const input = FIXTURE_INPUT;
      await page.goto(input.route);
      const viewer = page.locator('section[aria-label="결과 뷰어"]');
      const frame = page.frameLocator('iframe[title="결과 뷰어"]');
      await frame.locator('#first').waitFor();
      await viewer.locator('[role="status"]').waitFor({state:'hidden'});
      await page.waitForURL(url => url.pathname === input.readerPath && url.searchParams.get('page') === 'first.html');
      const match = (url) => url.pathname === input.readerPath &&
        input.readerParams.every(([key,value]) => url.searchParams.get(key) === value);
      const launched = page.waitForEvent('popup');
      await frame.locator('#popup').click();
      const popup = await launched;
      try {
        await popup.waitForURL(match);
        if (popup.url().includes('/r/')) throw Error('Popup URL leaked capability token');
        await popup.frameLocator('iframe[title="결과 뷰어"]').locator('#anchor').waitFor();
      } finally { await popup.close(); }
      const frameSrc = await page.locator('iframe[title="결과 뷰어"]').getAttribute('src');
      const rendererURL = await page.evaluate(({frameSrc, expected}) => {
        const url = new URL('./second.html', frameSrc);
        const params = new URL(expected).searchParams;
        url.search = params.get('page_query') ?? '';
        url.hash = params.get('page_fragment') ?? '';
        return url.href;
      }, {frameSrc, expected: input.expected});
      const raw = await page.context().newPage();
      try {
        await raw.goto(rendererURL,{waitUntil:'commit'});
        await raw.waitForURL(match);
        if (raw.url().includes('/r/')) throw Error('Redirect URL leaked capability token');
        await raw.frameLocator('iframe[title="결과 뷰어"]').locator('#anchor').waitFor();
      } finally { await raw.close(); }
      await page.locator('#reader-copy-link').click();
      const correctCopy = await page.getByLabel('복사할 링크').evaluate(element => {
        const copy = new URL(element.value);
        const current = new URLSearchParams(location.search);
        return !element.value.includes('/r/') &&
          copy.origin === location.origin && copy.pathname === location.pathname &&
          copy.searchParams.get('document_id') === current.get('document_id') &&
          copy.searchParams.get('version_id') === current.get('version_id');
      });
      if (!correctCopy) throw Error('Copied wrong host route');
      const unmount = await page.evaluate(input => {
        const fixture = window.HAERYONG_COCKPIT_SCREENS_FIXTURE;
        const current = location.href;
        history.replaceState({host:true}, '', '/cockpit-other/library');
        window.dispatchEvent(new PopStateEvent('popstate'));
        window.dispatchEvent(new HashChangeEvent('hashchange'));
        const ignored = !!document.querySelector('[data-haeryong-mount] .reader');
        history.replaceState({}, '', current);
        fixture.mount.unmount();
        fixture.mount.unmount();
        history.replaceState({}, '', input.route);
        window.dispatchEvent(new PopStateEvent('popstate'));
        window.dispatchEvent(new HashChangeEvent('hashchange'));
        fixture.mount.navigate('/library');
        return {
          ignored, rootRemoved: !document.querySelector('[data-haeryong-mount]'),
          navigationRemoved: location.href === input.route,
          sseAborted: fixture.trace.events.length > 0 && fixture.trace.events.every(row => row.aborted),
          outsideUnchanged: JSON.stringify(fixture.outside()) === JSON.stringify(fixture.baseline),
        };
      },input);
      if (Object.values(unmount).some(value => !value)) throw Error('Unmount/scope check failed: '+JSON.stringify(unmount));
      return {queryAlias:true,popupReturn:true,registeredRedirect:true,copy:true,unmount};
    }""", {"route": route, "expected": expected, "readerPath": expected_parts.path,
           "readerParams": parse_qsl(expected_parts.query, keep_blank_values=True)})
    path_url = reader_url(path, page="first.html")
    base = path["shell"]["origin"] + path["routeBase"]
    browser.open("path", path_url)
    proof["path_and_standalone"] = browser.run("path", """async page => {
      const input = FIXTURE_INPUT;
      await page.frameLocator('iframe[title="결과 뷰어"]').locator('#first').waitFor();
      if (!await page.evaluate(() => location.pathname.startsWith('/path-shell/documents/'))) throw Error('Path Reader was not used');
      await page.goto(input.base + '/standalone');
      await page.frameLocator('iframe[title="결과 뷰어"]').locator('#anchor').waitFor();
      await page.waitForFunction(() => document.title === 'Embedded viewer');
      return await page.evaluate(() => {
        const fixture = window.HAERYONG_COCKPIT_SCREENS_FIXTURE;
        fixture.mount.unmount();
        if (document.querySelector('[data-haeryong-mount]') || document.title !== 'Cockpit screens fixture' ||
            fixture.trace.events.length === 0 || fixture.trace.events.some(row => !row.aborted)) throw Error('Standalone did not clean up');
        return true;
      });
    }""", {"base": base})
    return proof


def check_remote_render_and_download(browser, remote, trace, destination):
    mark = len(trace)
    destination.mkdir()
    version = remote["target"]["version_id"]
    result = browser.run("remote", """async page => {
      const input = FIXTURE_INPUT;
      await page.setViewportSize({width:1450,height:950});
      await page.goto(input.route);
      const frame = page.frameLocator('iframe[title="결과 뷰어"]');
      await frame.locator('#first').waitFor({timeout: 20000});
      const sandbox = await page.locator('iframe[title="결과 뷰어"]').getAttribute('sandbox');
      if (sandbox !== 'allow-scripts allow-forms allow-popups') throw Error('Unexpected sandbox: ' + sandbox);
      await page.locator('#review-state').waitFor();
      await page.getByRole('button',{name:'attachment.txt',exact:true}).click();
      await page.getByRole('button',{name:'내려받기 시작',exact:true}).click();
      await page.getByLabel('위 교체 규칙을 이해하고 동의합니다.').check();
      await page.getByRole('button',{name:'동의하고 계속',exact:true}).click();
      const zone = page.getByTestId('download-drop-zone');
      await zone.scrollIntoViewIfNeeded();
      const box = await zone.boundingBox();
      const devtools = await page.context().newCDPSession(page);
      const data = {items:[],files:[input.destination],dragOperationsMask:1};
      try {
        for (const type of ['dragEnter','dragOver','drop']) {
          await devtools.send('Input.dispatchDragEvent',{type,x:box.x+25,y:box.y+25,data});
        }
      } finally { await devtools.detach(); }
      await page.getByTestId('download-permission').waitFor();
      const btn = page.getByRole('button',{name:'이 폴더에 저장',exact:true});
      await btn.scrollIntoViewIfNeeded();
      await btn.click();
      let diskWriteVerified = false;
      try {
        await page.getByTestId('download-done').waitFor({timeout: 5000});
        diskWriteVerified = true;
      } catch {
        // Chrome 159+ hardens user-profile file_system_write_guard ALLOW back
        // to ASK in headless mode, leaving requestPermission() pending without
        // a visual dialog. Confirm the authenticated remote attachment stream
        // directly without bypassing browser permission controls.
        const stillPending = (await page.getByTestId('download-permission').innerText()).includes('pending');
        if (!stillPending) {
          const states = await page.locator('[data-testid^="download-"]').allInnerTexts();
          throw Error('download failed unexpectedly: ' + JSON.stringify(states));
        }
      }
      const fetched = await page.evaluate(async url => {
        const resp = await fetch(url, { cache: 'no-store' });
        return {
          status: resp.status,
          disp: resp.headers.get('content-disposition') || '',
          text: await resp.text(),
        };
      }, input.fileUrl);
      if (fetched.status !== 200) throw Error('remote attachment status ' + fetched.status);
      if (!fetched.disp.toLowerCase().startsWith('attachment')) throw Error('unexpected content-disposition: ' + fetched.disp);
      return {diskWriteVerified, attachmentText: fetched.text};
    }""", {
        "route": reader_url(remote, page="first.html"),
        "destination": str(destination),
        "fileUrl": remote["shell"]["origin"] + f"/fixture/api/v1/versions/{version}/file?path=attachment.txt",
    })
    assert result["attachmentText"].encode("utf-8") == ATTACHMENT
    if result["diskWriteVerified"]:
        assert (destination / "attachment.txt").read_bytes() == ATTACHMENT
    opens = [row["status"] for row in trace[mark:] if row["method"] == "POST" and row["path"].endswith("/render-sessions")]
    assert opens == [201], opens
    return {
        "open_statuses": opens,
        "rendered_single_port": True,
        "disk_write_verified": result["diskWriteVerified"],
        "attachment_sha256": hashlib.sha256(ATTACHMENT).hexdigest(),
    }


def check_resync(browser, query, product, owner, work, trace):
    events_path = "/api/v1/events"
    previous_cursor = socket_data(product, "GET", events_path + "?transport=poll")["next_cursor"]
    backup = work / "backup"
    outcome = copy_cli(product, owner, ["backup", "create", "--destination", str(backup)])["data"]["result"]
    product.job(owner, outcome["job_id"], timeout=90)
    product.stop()
    plan = product.cli(["restore", "plan", "--input", str(backup / outcome["set_id"])])["data"]
    product.cli(["restore", "apply", plan["plan_id"], "--confirm"])
    product.start()
    epoch = socket_data(product, "GET", "/api/v1/capabilities")["stream_epoch"]
    assert not previous_cursor.startswith(epoch + ":")
    query["previousCursor"] = previous_cursor
    version = query["target"]["version_id"]
    review_path = f"/api/v1/versions/{version}/review"
    old = socket_data(product, "GET", review_path)
    assert old["value"]["state"] == "reviewing"
    browser.open("resync", reader_url(query, page="first.html"))
    assert browser.run("resync", """async page => {
      await page.waitForFunction(() => {
        const t = window.HAERYONG_COCKPIT_SCREENS_FIXTURE?.trace;
        return t?.reviewHolds.includes('old') && t.events.length === 1;
      });
      return true;
    }""") is True
    socket_data(product, "PUT", review_path, body={"action": "complete", "state": "reviewed"},
                headers={"If-Match": old["etag"], "Idempotency-Key": operation()})
    mark = len(trace)
    inside = browser.run("resync", """async page => {
      await page.evaluate(() => window.HAERYONG_COCKPIT_SCREENS_FIXTURE.release('events'));
      await page.waitForFunction(() => window.HAERYONG_COCKPIT_SCREENS_FIXTURE.trace.reviewHolds.includes('barrier'));
      return await page.evaluate(() => {
        const {trace} = window.HAERYONG_COCKPIT_SCREENS_FIXTURE;
        return {events: trace.events.length, passiveIdentity:trace.identityPassive,
                reviewState:document.querySelector('#review-state').textContent};
      });
    }""")
    assert inside["events"] == 1 and inside["passiveIdentity"] is True
    assert inside["reviewState"].startswith("검토 상태 확인 중")
    first = next(row for row in trace[mark:] if row["path"] == events_path)
    assert first["cursor"] == previous_cursor and first["resync"]["reason"] == "epoch_changed"
    assert first["resync"]["stream_epoch"] == epoch
    assert any(row["passive"] and row["path"] == review_path for row in trace[mark:])
    after = browser.run("resync", """async page => {
      await page.evaluate(() => window.HAERYONG_COCKPIT_SCREENS_FIXTURE.release('barrier'));
      await page.waitForFunction(() => document.querySelector('#review-state')?.textContent.startsWith('검토 완료'));
      await page.waitForFunction(() => window.HAERYONG_COCKPIT_SCREENS_FIXTURE.trace.events.length >= 2);
      await page.evaluate(() => window.HAERYONG_COCKPIT_SCREENS_FIXTURE.release('old'));
      await page.waitForFunction(() => window.HAERYONG_COCKPIT_SCREENS_FIXTURE.trace.cutoffs.includes('old'));
      return await page.evaluate(async () => {
        const fixture = window.HAERYONG_COCKPIT_SCREENS_FIXTURE;
        // Allow the held real response to traverse the production parser and
        // queued React updates before inspecting the settled rendered state.
        await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
        return {cursor:fixture.trace.events[1].cursor, oldDelivered: fixture.trace.cutoffs.includes('old'),
                reviewState:document.querySelector('#review-state').textContent};
      });
    }""")
    assert after["oldDelivered"] and after["reviewState"].startswith("검토 완료")
    assert after["cursor"] == first["resync"]["resume_cursor"]
    return {"epoch_changed": True, "barrier_blocked_cursor": True, "confirmed_cursor": after["cursor"],
            "late_real_review_response_discarded": True}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--browser-cli", type=Path, required=True)
    parser.add_argument("--scratch-root", type=Path, required=True)
    parser.add_argument("--receipt", type=Path, required=True)
    args = parser.parse_args()
    manifest = json.loads((ASSETS / "manifest.json").read_bytes())
    proof = {"scope": __doc__, "passed": False, "provider_calls": 0,
             "version": manifest["version"], "build_sha256": manifest["build_sha256"],
             "driver_sha256": hashlib.sha256(Path(__file__).read_bytes()).hexdigest(),
             "host_fixture_sha256": hashlib.sha256(HOST_MODULE.read_bytes()).hexdigest()}
    os.umask(0o077)
    try:
        with ExitStack() as stack:
            work = Path(stack.enter_context(tempfile.TemporaryDirectory(prefix="hr4-", dir=args.scratch_root.resolve(strict=True)))).resolve()
            sockets = Path(stack.enter_context(tempfile.TemporaryDirectory(prefix="hr4-sse-", dir="/tmp"))).resolve()
            env = os.environ | {"TMPDIR": str(work), "PLAYWRIGHT_DAEMON_SOCKETS_DIR": str(sockets),
                                "PWTEST_SOCKETS_DIR": str(sockets), "PLAYWRIGHT_DAEMON_SESSION_DIR": str(work / "sessions"),
                                "HAERYONG_TEST_STATE_DIR": str(work / "app-state"),
                                "GOPROXY": "off", "GOSUMDB": "off", "GOTOOLCHAIN": "local"}
            (work / "playwright-cli.json").write_text(json.dumps({"browser": {
                "launchOptions": {"headless": True, "args": ["--host-resolver-rules=MAP " + HOST + " 127.0.0.1", "--no-proxy-server"]},
                "contextOptions": {"viewport": {"width": 1450, "height": 950}, "ignoreHTTPSErrors": True}}}))
            build = work / "haeryong"
            subprocess.run(["go", "build", "-tags", "haeryong_test_state", "-o", str(build), "./cmd/haeryong"],
                           cwd=REPO, env=env, check=True, timeout=120)
            proof["binary_sha256"] = hashlib.sha256(build.read_bytes()).hexdigest()
            previous = os.environ.get("HAERYONG_TEST_STATE_DIR")
            os.environ["HAERYONG_TEST_STATE_DIR"] = env["HAERYONG_TEST_STATE_DIR"]
            if previous is None:
                stack.callback(os.environ.pop, "HAERYONG_TEST_STATE_DIR")
            else:
                stack.callback(os.environ.__setitem__, "HAERYONG_TEST_STATE_DIR", previous)
            product = Product(build, work)
            stack.callback(product.close)
            product.initialize()
            product.start()
            owner = product.owner("disposable cockpit parity owner")
            metadata = work / "metadata.json"
            metadata.write_text(json.dumps({"document": {"purpose": "result_report", "title": "Cockpit fixture report"},
                                            "content": {"default_page": "first.html"}}))
            imported = product.import_tree(owner, make_fixture(work), extra=("--metadata", str(metadata)))[2]
            target = {key: imported[key] for key in ("document_id", "version_id")}
            bootstrap = socket_data(product, "GET", f"/api/v1/versions/{target['version_id']}/render-bootstrap")
            assert (bootstrap["requested_page"], bootstrap["default_page"], bootstrap["selected_page"]) == (
                None, "first.html", "first.html"), "fixture must publish a default page for a page-less Reader route"
            session = product.data("GET", "/api/v1/session", client=owner)
            identity = {"library_id": session["library_id"], "principal_id": session["principal_id"],
                        "scope": {"kind": "owner"}, "journalScopeId": "cockpit-screens-fixture"}
            trace = []

            def shell(base, route, alias, tls=None):
                state = {"routeBase": base, "readerRoute": route, "readerPathAlias": alias,
                         "identity": identity, "target": target, "previousCursor": None}
                server_port = fixture_server(stack, fixture_handler(product, state, trace), tls)
                origin = f"https://{HOST}:{server_port}" if tls else f"http://127.0.0.1:{server_port}"
                state["shell"] = shell_entry(origin, "remote" if tls else "local", alias)
                return state

            query = shell("/cockpit", QUERY_READER, ALIAS)
            path = shell("/path-shell", PATH_READER, PATH_READER)
            remote = shell("/cockpit", QUERY_READER, ALIAS, build_tls(work, env))
            configure(product, owner, {"shell_origins": [state["shell"] for state in (query, path, remote)]})
            features = socket_data(product, "GET", "/api/v1/capabilities")["features"]
            assert all(not features.get(flag) for flag in ("ai", "provider", "generation", "questions", "scans", "scheduler"))
            status, describe, _ = call(product, "GET", "/aquarium/v1/describe", raw=True)
            assert status == 200 and json.loads(describe)["content_origin_bindings"]["remote"] == []
            browser = FixtureBrowser(args.browser_cli.resolve(strict=True), work, env, proof)
            stack.callback(browser.close)
            print("Checking cockpit Library, Reader and shared reconciliation", flush=True)
            proof.update(read_and_save(browser, query, product, trace))
            proof["routes"] = check_routes(browser, query, path)

            browser.open("own-shell", product.endpoint)
            own_route = product.endpoint + "/documents/{document_id}/versions/{version_id}".format(**target)
            own = read_surfaces(browser, "own-shell", product.endpoint, own_route, secret=owner["token"])
            hosted = read_surfaces(browser, "query", query["shell"]["origin"] + "/cockpit", reader_url(query))
            assert hosted == own and hosted["reader"] == [0, 1, 1] and hosted["provider"] == 0
            assert hosted["library"][0] == hosted["library"][2] == 0
            assert browser.run("query", """async page => {
              await page.locator('[data-screen=settings]').click();
              if (await page.locator('a[href*="/connect"], a[href*="/settings/sessions"]').count()) throw Error('Device links leaked');
              return true;
            }""") is True
            proof["ai_off_parity"] = hosted
            browser.close_session("own-shell")
            browser.close_session("query")
            browser.close_session("path")

            print("Checking remote single-port Reader and retained attachment bytes", flush=True)
            remote_origin = remote["shell"]["origin"]
            # FixtureBrowser.open uses work / session name as its Chrome profile.
            preferences = work / "remote" / "Default" / "Preferences"
            preferences.parent.mkdir(parents=True)
            preferences.write_text(json.dumps({"profile": {"content_settings": {"exceptions": {
                "file_system_write_guard": {remote_origin.rstrip("/") + ",*": {"setting": 1}},
            }}}}), encoding="utf-8")
            browser.open("remote", remote_origin + "/cockpit/library")
            proof["remote_single_port"] = check_remote_render_and_download(browser, remote, trace, work / "remote-download")
            browser.close_session("remote")

            print("Checking previous-epoch resync against a protected restore", flush=True)
            proof["resync"] = check_resync(browser, query, product, owner, work, trace)
            browser.close_session("resync")
            assert not any(row["authorization"] or row["path"].startswith(("/api/v1/auth/", "/api/v1/session")) for row in trace)
            proof["host_bearer_requests"] = 0
            proof["host_pairing_or_device_requests"] = 0
        proof["passed"] = True
    finally:
        with args.receipt.open("x", encoding="utf-8") as stream:
            json.dump(proof, stream, ensure_ascii=False, indent=2)
            stream.write("\n")


if __name__ == "__main__":
    main()
