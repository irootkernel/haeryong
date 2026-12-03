/** Secret-free identity supplied by the application's authenticated host. */
export interface HostIdentity {
  principal_id: string;
  library_id: string;
  scope: { kind: string; actions?: string[]; project_ids?: string[] };
  /** Stable across mounts for this authority, independent of a device session. */
  journalScopeId: string;
}

export interface HostRequest {
  method: string;
  /** Origin-relative /api/v1 path, including any query. */
  path: string;
  headers: Headers;
  /** Serialized JSON or raw bytes. */
  body?: string | Uint8Array;
  passive: boolean;
  signal: AbortSignal;
}

export interface HostTransport {
  request(request: HostRequest): Promise<Response>;
  events(options: { cursor: string | null; signal: AbortSignal }): Promise<Response>;
  identity(options: { passive: boolean }): Promise<HostIdentity | null>;
}

export interface ScreensOptions {
  transport: HostTransport;
  /** Exact, registered HTTP(S) origin of the mounted shell. */
  shellOrigin: string;
  /** Absolute path prefix for the shared routes. Defaults to /. */
  routeBase?: string;
  /** Reader template relative to routeBase. Defaults to /documents/{document_id}/versions/{version_id}. */
  readerRoute?: string;
  /** Register this path under routeBase for popup and renderer return. Defaults to the canonical Reader path. */
  readerPathAlias?: string;
  pageTitle?: string;
}

export interface ViewerOptions extends ScreensOptions {
  documentId: string;
  versionId: string;
  page?: string;
  pageQuery?: string;
  pageFragment?: string;
}

export interface ScreensMount {
  /** Navigate to a canonical shared route within this mount. */
  navigate(to: string): void;
  unmount(): void;
}

export interface ViewerMount {
  unmount(): void;
}

export function mountHaeryongScreens(element: HTMLElement, options: ScreensOptions): ScreensMount;
export function mountHaeryongViewer(element: HTMLElement, options: ViewerOptions): ViewerMount;
