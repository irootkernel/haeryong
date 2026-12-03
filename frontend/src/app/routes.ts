// Canonical browser route registry (docs/contracts/schema-registry.md). The
// trusted shell serves exactly these content-free routes; unknown paths render
// a client-side unknown-route view. HistoryAPI navigation preserves
// Back/Forward including page/page_query/page_fragment/#region values.

export type ScreenId =
  | "home"
  | "connect"
  | "library"
  | "projects"
  | "project"
  | "sources"
  | "versions"
  | "reader"
  | "maintenance"
  | "job"
  | "trash"
  | "settings";

export interface ShellRoute {
  path: string;
  screen: ScreenId;
  section?: string;
}

export const UUID = "[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}";

const READER_TEMPLATE = "/documents/{document_id}/versions/{version_id}";
const DOCUMENT_TOKEN = "{document_id}";
const VERSION_TOKEN = "{version_id}";
const READ_IDS = new RegExp("^" + UUID + "$");
const readerPath = (documentId: string, versionId: string) =>
  READER_TEMPLATE.replace(DOCUMENT_TOKEN, documentId).replace(VERSION_TOKEN, versionId);

/** Translate between the shared registry and the host's URL space. */
export function hostRoutes(options: { shellOrigin: string; routeBase?: string; readerRoute?: string; readerPathAlias?: string }) {
  const origin = new URL(options.shellOrigin);
  if (origin.origin !== options.shellOrigin || !["http:", "https:"].includes(origin.protocol)) {
    throw new Error("shellOrigin must be an exact HTTP(S) origin");
  }
  const routeBase = options.routeBase ?? "/";
  const base = routeBase.replace(/\/+$/, "");
  const inBase = (path: string) => base === "" || path === base || path.startsWith(base + "/");
  const local = (value: string) => {
    const url = new URL(value, origin);
    if (!value.startsWith("/") || value.startsWith("//") || value.includes("\\") || url.origin !== origin.origin) {
      throw new Error("Expected a shell-relative path");
    }
    return url;
  };
  if (local(routeBase).pathname !== routeBase || (base && local(base).pathname !== base)) throw new Error("Invalid routeBase");
  const prefix = (path: string) => path === "/" && base ? base : base + path;
  const template = (value: string) => {
    const url = local(value);
    if (url.hash) throw new Error("Reader templates cannot contain fragments");
    const [path, query] = value.split("?", 2);
    return (base && inBase(path!) ? path : prefix(path!)) + (query === undefined ? "" : "?" + query);
  };
  const reader = template(options.readerRoute ?? READER_TEMPLATE);
  const queryReader = reader.includes("?");
  const alias = template(options.readerPathAlias ?? (queryReader ? READER_TEMPLATE : reader));
  const fill = (route: string, documentId: string, versionId: string) =>
    route.replace(DOCUMENT_TOKEN, documentId).replace(VERSION_TOKEN, versionId);
  const literal = (text: string) => text.replace(/[.*+?^$${}()|[\]\\]/g, "\\$&");
  const pathMatch = (value: string) => {
    if (value.includes("?") || value.split(DOCUMENT_TOKEN).length !== 2 ||
      value.split(VERSION_TOKEN).length !== 2 || local(fill(value, "doc", "ver")).pathname !== fill(value, "doc", "ver")) {
      throw new Error("Expected a Reader path with both ID placeholders");
    }
    const pattern = literal(value)
      .replace(literal(DOCUMENT_TOKEN), "(?<documentId>" + UUID + ")")
      .replace(literal(VERSION_TOKEN), "(?<versionId>" + UUID + ")");
    return new RegExp("^" + pattern + "$");
  };
  const aliasMatch = pathMatch(alias);
  const readerMatch = queryReader ? null : pathMatch(reader);
  const [queryPath, queryTemplate] = reader.split("?", 2);
  if (queryReader) {
    const params = new URLSearchParams(queryTemplate);
    if (params.size !== 2 || params.get("document_id") !== DOCUMENT_TOKEN || params.get("version_id") !== VERSION_TOKEN ||
      local(queryPath!).pathname !== queryPath) {
      throw new Error("Reader query template must contain document_id and version_id placeholders");
    }
  }
  const buildReader = (documentId: string, versionId: string, search = "", hash = "") => {
    const url = local(fill(reader, documentId, versionId));
    for (const [key, value] of new URLSearchParams(search)) {
      if (["page", "page_query", "page_fragment"].includes(key)) url.searchParams.set(key, value);
    }
    return url.pathname + url.search + hash;
  };
  const href = (value: string) => {
    const url = local(value);
    const canonical = DOCUMENT_VERSIONS.exec(url.pathname);
    return canonical?.[3]
      ? buildReader(canonical[1]!, canonical[3], url.search, url.hash)
      : prefix(url.pathname) + url.search + url.hash;
  };
  const read = (value: string) => {
    const url = local(value);
    if (!inBase(url.pathname)) return null;
    const path = url.pathname.slice(base.length) || "/";
    const canonical = DOCUMENT_VERSIONS.exec(path);
    const canonicalIds = canonical?.[3] ? { documentId: canonical[1], versionId: canonical[3] } : null;
    const pathIds = (readerMatch?.exec(url.pathname) ?? aliasMatch.exec(url.pathname))?.groups ?? canonicalIds;
    const queryIds = queryReader && url.pathname === queryPath
      ? { documentId: url.searchParams.get("document_id"), versionId: url.searchParams.get("version_id") } : null;
    const ids = pathIds ?? queryIds;
    if (ids?.documentId && ids.versionId && READ_IDS.test(ids.documentId) && READ_IDS.test(ids.versionId)) {
      return { route: parseRoute(readerPath(ids.documentId, ids.versionId)), url: buildReader(ids.documentId, ids.versionId, url.search, url.hash) };
    }
    const route = parseRoute(path);
    return { route: route?.screen === "connect" || (route?.screen === "settings" && route.section === "sessions") ? null : route,
      url: url.pathname + url.search + url.hash };
  };
  const logicalRoute = (documentId: string, versionId: string) => origin.origin + fill(alias, documentId, versionId);
  return { read, href, logicalRoute };
}

const PROJECT_DETAIL = new RegExp(`^/projects/(${UUID})(/sources)?$`);
const DOCUMENT_VERSIONS = new RegExp(`^/documents/(${UUID})/versions(/(${UUID}))?$`);
const MAINTENANCE_JOB = new RegExp(`^/maintenance/jobs/(${UUID})$`);
const SETTINGS_SECTION = /^\/settings\/(general|connection|sessions|projects|ai|maintenance|storage|retention|backup|about)$/;

export function parseRoute(pathname: string): ShellRoute | null {
  switch (pathname) {
    case "/":
      return { path: pathname, screen: "home" };
    case "/connect":
      return { path: pathname, screen: "connect" };
    case "/library":
      return { path: pathname, screen: "library" };
    case "/projects":
      return { path: pathname, screen: "projects" };
    case "/maintenance":
      return { path: pathname, screen: "maintenance" };
    case "/trash":
      return { path: pathname, screen: "trash" };
    case "/settings":
      return { path: pathname, screen: "settings" };
  }
  if (PROJECT_DETAIL.test(pathname)) {
    return { path: pathname, screen: pathname.endsWith("/sources") ? "sources" : "project" };
  }
  if (DOCUMENT_VERSIONS.test(pathname)) {
    return { path: pathname, screen: pathname.split("/").length === 4 ? "versions" : "reader" };
  }
  if (MAINTENANCE_JOB.test(pathname)) {
    return { path: pathname, screen: "job" };
  }
  const section = SETTINGS_SECTION.exec(pathname);
  if (section) {
    return { path: pathname, screen: "settings", section: section[1] };
  }
  return null;
}

/**
 * Containment validation for a once-decoded page_path (package contract):
 * / separators, no leading / or drive prefix, no empty, "." or ".." segment
 * and no NUL. Literal backslash, newline and tab are representable filename
 * characters and stay valid.
 */
function validDecodedPage(page: string): boolean {
  if (page.includes("\u0000") || page.startsWith("/")) return false;
  // Matches the production query path contract: any initial ASCII letter
  // followed by ":" is a drive-like prefix, separator or not.
  if (/^[a-zA-Z]:/.test(page)) return false;
  if (page === "") return false;
  for (const segment of page.split("/")) {
    if (segment === "" || segment === "." || segment === "..") return false;
  }
  return true;
}

/** Validate a login-return route against the registry; anything else falls back to home. */
export function safeReturn(value: string | null): string {
  // Raw-level shell guards stay: external/protocol-relative targets, literal
  // raw backslash and raw control characters never reach URL parsing.
  if (!value || !value.startsWith("/") || value.startsWith("//") || /[\\\u0000-\u001f\u007f]/.test(value)) {
    return "/";
  }
  try {
    const url = new URL(value, location.origin);
    if (url.origin !== location.origin || url.username || url.password) return "/";
    const path = url.pathname;
    if (path !== value.split(/[?#]/)[0] || !validEscapes(url.search) || !validEscapes(url.hash)) return "/";
    const screen = parseRoute(path)?.screen;
    if (url.hash && (screen !== "reader" || regionFromHash(url.hash) === null)) return "/";
    const known =
      ["/", "/connect", "/library", "/projects", "/maintenance", "/trash", "/settings"].includes(path) ||
      new RegExp(`^/projects/${UUID}(/sources)?$`).test(path) ||
      new RegExp(`^/documents/${UUID}/versions(/${UUID})?$`).test(path) ||
      new RegExp(`^/maintenance/jobs/${UUID}$`).test(path) ||
      /^\/settings\/(general|connection|sessions|projects|ai|maintenance|storage|retention|backup|about)$/.test(path);
    const queryKeys = new Set([
      "q",
      "versions",
      "kind",
      "project_id",
      "topic_id",
      "lifecycle",
      "source_basis",
      "document_purpose",
      "page",
      "page_query",
      "page_fragment",
      "context_ref",
    ]);
    for (const [key, entry] of url.searchParams) {
      if (key === "project") {
        if (!["/settings/projects", "/settings/maintenance"].includes(path) || !new RegExp(`^${UUID}$`).test(entry) || url.searchParams.getAll(key).length !== 1) return "/";
        continue;
      }
      if (key === "from_version" || key === "to_version") {
        if (screen !== "versions" || !new RegExp(`^${UUID}$`).test(entry) || url.searchParams.getAll(key).length !== 1) return "/";
        continue;
      }
      if (!queryKeys.has(key) || url.searchParams.getAll(key).length !== 1) return "/";
      if (key === "page") {
        // Decoded exactly once by URLSearchParams; no trim, replace or second
        // decode. Containment rules per package contract; the blanket control
        // filter does not apply to valid filename characters.
        if (!validDecodedPage(entry)) return "/";
        continue;
      }
      // Search grammar accepts TAB/LF/CR as whitespace; preserve their once-
      // encoded query values through login without relaxing any other key.
      const controls = key === "q" ? /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/ : /[\u0000-\u001f\u007f]/;
      if (controls.test(entry)) return "/";
    }
    return known ? path + url.search + url.hash : "/";
  } catch {
    return "/";
  }
}


/** Validate escaping without treating the decoded data as another URL. */
function validEscapes(raw: string): boolean {
  try { decodeURIComponent(raw); return true; } catch { return false; }
}
export function regionFromHash(hash: string): string | null {
  if (!hash || /[\u0000-\u001f\u007f]/.test(hash) || !validEscapes(hash)) return null;
  const params = new URLSearchParams(hash.replace(/^#/, ""));
  const entries = [...params];
  return entries.length === 1 && entries[0]![0] === "region" && entries[0]![1] !== "" ? entries[0]![1] : null;
}
export function pinnedReaderURL(documentId: string, versionId: string, page: string | null = null, query = "", fragment = "", region: string | null = null): string {
  const params = new URLSearchParams();
  if (page !== null) params.set("page", page);
  if (query) params.set("page_query", query);
  if (fragment) params.set("page_fragment", fragment);
  return `/documents/${documentId}/versions/${versionId}${params.size ? "?" + params : ""}${region === null ? "" : "#" + new URLSearchParams({ region })}`;
}
/** A transition per Connect entry, so a second login in this App works too. */
export function connectionDestination(phase: string, current: string): string | null {
  const url = new URL(current, location.origin);
  if (phase === "unauthenticated" && url.pathname !== "/connect") return "/connect?" + new URLSearchParams({ return: safeReturn(current) });
  if (phase === "verified" && url.pathname === "/connect" && url.searchParams.has("return")) {
    const target = safeReturn(url.searchParams.get("return"));
    return new URL(target, location.origin).pathname === "/connect" ? "/" : target;
  }
  return null;
}
