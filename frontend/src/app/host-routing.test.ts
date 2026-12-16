import assert from "node:assert/strict";
import { test } from "node:test";
import { hostRoutes, pinnedReaderURL } from "./routes.ts";
import { createHostNavigation, createViewerNavigation } from "./navigation.ts";
import { initialReaderBootstrap, readerRouteSelection } from "./screens/reader-navigation.ts";
import { HostHaeryongClient } from "../client/host.ts";

const shellOrigin = "https://shell.test";
const documentId = "12345678-1234-1234-1234-123456789abc";
const versionId = "87654321-4321-4321-4321-cba987654321";
const pinned = pinnedReaderURL(documentId, versionId, "folder/둘째 +%.html", "a=%2F&b=+", "anchor%23");
const routeBase = "/cockpit///";

test("a Gul Reader URL without a page honors the published default or the service listing", async () => {
  const routes = hostRoutes({ shellOrigin, routeBase,
    readerRoute: "/cockpit/library/view?document_id={document_id}&version_id={version_id}" });
  const requests: Array<string | null> = [];
  let defaultPage: string | null = "first.html";
  const client = new HostHaeryongClient({
    identity: async () => null,
    events: async () => new Response(),
    async request({ path }) {
      const url = new URL(path, shellOrigin);
      assert.equal(url.pathname, "/api/v1/versions/" + versionId + "/render-bootstrap");
      const requested = url.searchParams.get("page_path");
      requests.push(requested);
      return Response.json({ data: { default_page: defaultPage, selected_page: requested ?? defaultPage } });
    },
  }, shellOrigin);
  const select = async (page?: string, preferred: string | null = null) => {
    const route = routes.read(routes.href(pinnedReaderURL(documentId, versionId, page)));
    assert.equal(route?.route?.screen, "reader");
    const selection = readerRouteSelection(new URL(route!.url, shellOrigin));
    assert.equal(selection.page, page ?? null);
    return initialReaderBootstrap(client, versionId, selection.page, async () => preferred, () => {});
  };
  assert.equal((await select()).selected_page, "first.html");
  assert.equal((await select(undefined, "preferred.html")).selected_page, "preferred.html");
  assert.equal((await select("second.html", "preferred.html")).selected_page, "second.html");
  defaultPage = null;
  assert.equal((await select()).selected_page, null);
  assert.deepEqual(requests, [null, "preferred.html", "second.html", null]);
});

test("host Reader path and Gul query round-trip, including the path-only popup return", () => {
  for (const readerRoute of [undefined, "/cockpit/library/view?document_id={document_id}&version_id={version_id}"]) {
    const routes = hostRoutes({ shellOrigin, routeBase, readerRoute });
    const expected = routes.href(pinned);
    assert.equal(routes.read(expected)?.route?.path, pinned.split("?")[0]);
    assert.equal(routes.read(expected)?.url, expected);
    const alias = new URL(routes.logicalRoute(documentId, versionId));
    assert.equal(alias.origin, shellOrigin);
    assert.equal(alias.search, "");
    alias.search = new URL(pinned, shellOrigin).search;
    assert.equal(routes.read(alias.pathname + alias.search)?.url, expected);
    assert.equal(new URL(expected, shellOrigin).searchParams.get("page_query"), "a=%2F&b=+");
    assert.equal(new URL(expected, shellOrigin).searchParams.get("page_fragment"), "anchor%23");
    assert.equal(routes.read("/cockpit-other/library"), null);
    assert.equal(routes.read("/cockpit/connect")?.route, null);
    assert.equal(routes.read("/cockpit/settings/sessions")?.route, null);
    assert.throws(() => routes.href("//external.test/library"));
  }
  assert.throws(() => hostRoutes({ shellOrigin: shellOrigin + "/path" }));
  assert.throws(() => hostRoutes({ shellOrigin, readerRoute: "/bad/{version_id}" }));
});

function withBrowserHistory(start: string, run: (window: EventTarget, readLocation: () => URL, visit: (path: string) => void, readEntry: () => object | null) => void) {
  const window = new EventTarget();
  let location = new URL(start, shellOrigin);
  let entry: object | null = { host: true };
  const history = {
    get state() { return entry; },
    replaceState(state: object, _title: string, url: string) { entry = state; location = new URL(url, location); },
    pushState(state: object, title: string, url: string) { this.replaceState(state, title, url); },
  };
  const descriptors = Object.fromEntries(["window", "history", "location"].map(key => [key, Object.getOwnPropertyDescriptor(globalThis, key)]));
  Object.defineProperties(globalThis, {
    window: { value: window, configurable: true },
    history: { value: history, configurable: true },
    location: { get: () => location, configurable: true },
  });
  try {
    run(window, () => location, path => { location = new URL(path, shellOrigin); }, () => entry);
  } finally {
    for (const [key, desc] of Object.entries(descriptors)) {
      if (desc) Object.defineProperty(globalThis, key, desc);
      else Reflect.deleteProperty(globalThis, key);
    }
  }
}

test("host navigation initializes and notifies only its mount, ignoring out-of-base events", () => {
  withBrowserHistory("/cockpit" + pinned, (window, readLocation, visit, readEntry) => {
    let globalNotifications = 0;
    window.addEventListener("popstate", () => globalNotifications++);
    const router = createHostNavigation({ shellOrigin, routeBase }, {} as HTMLElement);
    try {
      assert.equal(router.snapshot().route?.screen, "reader");
      assert.equal(globalNotifications, 0);
      assert.equal((readEntry() as { host?: boolean })?.host, true);
      let localNotifications = 0;
      router.subscribe(() => localNotifications++);
      visit("/cockpit-other/library#test");
      window.dispatchEvent(new Event("popstate"));
      window.dispatchEvent(new Event("hashchange"));
      assert.equal(localNotifications, 0);
      assert.equal(router.snapshot().route?.screen, "reader");
      router.navigation.navigate("/library");
      assert.equal(readLocation().pathname, "/cockpit/library");
      assert.equal(localNotifications, 1);
      assert.equal(globalNotifications, 1);
      assert.throws(() => router.navigation.navigate("/connect"));
      router.dispose();
      window.dispatchEvent(new Event("hashchange"));
      router.navigation.navigate("/");
      assert.equal(localNotifications, 1);
      assert.equal(readLocation().pathname, "/cockpit/library");
    } finally { router.dispose(); }
  });
});

test("a route base named /library cannot shadow canonical Library navigation", () => {
  withBrowserHistory("/library", (_window, readLocation) => {
    const router = createHostNavigation({ shellOrigin, routeBase: "/library" }, {} as HTMLElement);
    try {
      router.navigation.navigate("/library");
      assert.equal(readLocation().pathname, "/library/library");
      assert.equal(router.snapshot().route?.screen, "library");
      router.navigation.navigate("/");
      assert.equal(readLocation().pathname, "/library");
      assert.equal(router.snapshot().route?.screen, "home");
    } finally { router.dispose(); }
  });
});

test("F11: createViewerNavigation translates /trash and /library under routeBase without mutating host history", () => {
  withBrowserHistory("/gul/wiki/reader", (_window, readLocation, _visit, readEntry) => {
    const nav = createViewerNavigation(
      { shellOrigin, routeBase: "/gul/wiki" },
      {} as HTMLElement,
    );
    assert.equal(nav.href("/trash"), "/gul/wiki/trash");
    assert.equal(nav.href("/library"), "/gul/wiki/library");
    assert.equal(nav.logicalRoute(documentId, versionId), `${shellOrigin}/gul/wiki/documents/${documentId}/versions/${versionId}`);
    assert.equal(readLocation().pathname, "/gul/wiki/reader");
    assert.equal((readEntry() as { host?: boolean })?.host, true);
    nav.navigate("/trash");
    assert.equal(readLocation().pathname, "/gul/wiki/trash");
  });
});
