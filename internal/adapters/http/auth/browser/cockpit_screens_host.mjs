// Test-only loopback browser transport for check_cockpit_screens.py.
import { mountHaeryongScreens, mountHaeryongViewer } from "/fixture/consumable/index.mjs";

const mountElement = document.querySelector("#host-mount");
const outside = () => {
  const body = getComputedStyle(document.body);
  const button = getComputedStyle(document.querySelector("#host-control"));
  return [body.margin, body.backgroundColor, body.fontFamily, button.minHeight, button.borderRadius];
};
const baseline = outside();
const css = document.createElement("link");
css.rel = "stylesheet";
css.href = "/fixture/consumable/screens.css";
await new Promise((resolve, reject) => {
  css.onload = resolve;
  css.onerror = reject;
  document.head.append(css);
});

const config = await fetch("/fixture/settings", { credentials: "omit" }).then(response => response.json());
const trace = { requests: [], events: [], storage: [], globalPopstates: 0, cutoffs: [], reviewHolds: [] };
const gates = new Map();
const gate = (name, signal) => {
  if (signal.aborted) return Promise.reject(signal.reason);
  return new Promise((resolve, reject) => {
    const abort = () => { gates.delete(name); reject(signal.reason); };
    signal.addEventListener("abort", abort, { once: true });
    gates.set(name, () => { signal.removeEventListener("abort", abort); resolve(); });
  });
};
window.addEventListener("popstate", () => { trace.globalPopstates++; });
for (const name of ["getItem", "setItem", "removeItem", "key", "clear"]) {
  const original = Storage.prototype[name];
  Storage.prototype[name] = function (...args) { trace.storage.push(name); return original.apply(this, args); };
}

const reviewPath = "/api/v1/versions/" + config.target.version_id + "/review";
const transport = {
  async identity({ passive }) {
    trace.identityPassive = passive;
    return config.identity;
  },
  async request({ method, path, body, headers, passive, signal }) {
    const row = { method, path, passive, authorization: headers.has("Authorization") };
    trace.requests.push(row);
    if (passive) headers.set("Aquarium-Passive-Read", "1");
    const response = await fetch("/fixture" + path, {
      method, headers, body, signal, credentials: "omit", redirect: "error",
    });
    row.status = response.status;
    if (config.previousCursor && path === reviewPath && method === "GET" &&
        (passive ? trace.events.length === 1 && trace.events[0].sentCursor === config.previousCursor : !trace.reviewHolds.includes("old"))) {
      const name = passive ? "barrier" : "old";
      if (!trace.reviewHolds.includes(name)) {
        // Buffer the exact real response so it can be delivered out of order.
        const bytes = await response.arrayBuffer();
        trace.reviewHolds.push(name);
        await gate(name, signal);
        const held = new Response(bytes, { status: response.status, headers: response.headers });
        const parse = held.json.bind(held);
        held.json = async () => {
          const value = await parse();
          trace.cutoffs.push(name);
          return value;
        };
        return held;
      }
    }
    return response;
  },
  async events({ cursor, signal }) {
    const row = { cursor, sentCursor: cursor, aborted: false };
    trace.events.push(row);
    signal.addEventListener("abort", () => { row.aborted = true; }, { once: true });
    if (config.previousCursor && trace.events.length === 1) {
      await gate("events", signal);
      row.sentCursor = config.previousCursor;
    }
    const headers = new Headers({ "Aquarium-Passive-Read": "1" });
    if (row.sentCursor !== null) headers.set("Last-Event-ID", row.sentCursor);
    return fetch("/fixture/api/v1/events", { headers, signal, credentials: "omit", redirect: "error" });
  },
};
const options = {
  transport, shellOrigin: location.origin, routeBase: config.routeBase + "/",
  readerRoute: config.readerRoute, readerPathAlias: config.readerPathAlias,
};
const viewerOnly = location.pathname.endsWith("/standalone");
const mount = viewerOnly
  ? mountHaeryongViewer(mountElement, {
      ...options, pageTitle: "Embedded viewer", documentId: config.target.document_id,
      versionId: config.target.version_id, page: "second.html", pageQuery: "from=standalone", pageFragment: "anchor",
    })
  : mountHaeryongScreens(mountElement, options);
window.HAERYONG_COCKPIT_SCREENS_FIXTURE = {
  trace, mount, baseline, outside,
  release(name) {
    const open = gates.get(name);
    if (!open) throw Error("Missing fixture gate " + name);
    gates.delete(name);
    open();
  },
};
