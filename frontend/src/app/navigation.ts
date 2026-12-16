import { readerContext } from "./reader-context.ts";
import { hostRoutes, parseRoute, safeReturn } from "./routes.ts";
import type { ShellRoute } from "./routes.ts";

export interface RouteState {
  url: string;
  route: ShellRoute | null;
}

export interface Navigation {
  href(to: string): string;
  navigate(to: string): void;
  push(url: string, state: Record<string, unknown>): void;
  replace(url: string, state: Record<string, unknown>, notify?: boolean): void;
  isReader(url: string): boolean;
  logicalRoute(documentId: string, versionId: string): string | undefined;
  portal: HTMLElement | null;
}

export function navigate(to: string): void {
  history.pushState({ haeryongReaderContext: crypto.randomUUID() }, "", to);
  notifyBrowser();
}

const notifyBrowser = () => window.dispatchEvent(new PopStateEvent("popstate"));
export const browserNavigation: Navigation = {
  href: to => to,
  navigate,
  push: (url, state) => { history.pushState(state, "", url); notifyBrowser(); },
  replace: (url, state, notify = true) => { history.replaceState(state, "", url); if (notify) notifyBrowser(); },
  isReader: url => safeReturn(url) === url && parseRoute(new URL(url, location.origin).pathname)?.screen === "reader",
  logicalRoute: () => undefined,
  portal: null,
};
/** Non-mutating host navigation for standalone mountHaeryongViewer honoring routeBase. */
export function createViewerNavigation(options: Parameters<typeof hostRoutes>[0], portal: HTMLElement | null = null): Navigation {
  const routes = hostRoutes(options);
  return {
    href: routes.href,
    navigate(to) {
      const target = routes.href(to);
      if (typeof location !== "undefined" && typeof location.assign === "function") location.assign(target);
      else if (typeof history !== "undefined") history.pushState({ haeryongReaderContext: crypto.randomUUID() }, "", target);
    },
    push: () => undefined,
    replace: () => undefined,
    isReader: url => routes.read(url)?.route?.screen === "reader",
    logicalRoute: routes.logicalRoute,
    portal,
  };
}
export function createHostNavigation(options: Parameters<typeof hostRoutes>[0], portal: HTMLElement) {
  const routes = hostRoutes(options);
  const listeners = new Set<() => void>();
  let state: RouteState = { route: null, url: "" };
  let documentURL = "";
  let context: string = crypto.randomUUID();
  let mounted = true;
  const update = () => {
    const current = location.pathname + location.search + location.hash;
    const next = routes.read(current);
    if (!next) return;
    const document = next.url.split("#", 1)[0]!;
    context = readerContext(documentURL, document, context, history.state?.haeryongReaderContext, () => crypto.randomUUID());
    if (next.url !== current || typeof history.state?.haeryongReaderContext !== "string") {
      history.replaceState({ ...history.state, haeryongReaderContext: context }, "", next.url);
    }
    documentURL = document;
    state = next;
    for (const listener of listeners) listener();
  };
  const write = (method: "pushState" | "replaceState", url: string, entry: Record<string, unknown>, notify = true) => {
    if (!mounted || (method === "replaceState" && routes.read(location.pathname) === null)) return;
    if (routes.read(url)?.route == null) throw new Error("Navigation is outside the shared screens");
    history[method](entry, "", url);
    if (notify) update();
  };
  const navigation: Navigation = {
    href: routes.href,
    navigate(to) {
      const canonical = routes.href(to);
      const destination = parseRoute(new URL(to, options.shellOrigin).pathname)
        ? canonical : routes.read(to)?.url ?? canonical;
      write("pushState", destination, { haeryongReaderContext: crypto.randomUUID() });
    },
    push: (url, entry) => write("pushState", url, entry),
    replace: (url, entry, notify) => write("replaceState", url, entry, notify),
    isReader: url => routes.read(url)?.route?.screen === "reader",
    logicalRoute: routes.logicalRoute,
    portal,
  };
  update();
  window.addEventListener("popstate", update);
  window.addEventListener("hashchange", update);
  return {
    navigation,
    snapshot: () => state,
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
    dispose() {
      mounted = false;
      window.removeEventListener("popstate", update);
      window.removeEventListener("hashchange", update);
      listeners.clear();
    },
  };
}
