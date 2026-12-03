import { ApiHaeryongClient } from "./api-client.ts";
import type { ApiClientState } from "./api-client.ts";
import type { HostIdentity, HostRequest, HostTransport } from "./host-contract.d.ts";
import { ApiError, HostMountClosedError, NetworkError, StaleResponseError } from "./types.ts";
import type { HaeryongClient, SessionInfo } from "./types.ts";

interface HostState extends ApiClientState {
  abort: AbortController;
  disposed: boolean;
}

export class HostHaeryongClient extends ApiHaeryongClient {
  #passiveView: HostHaeryongClient | null = null;
  readonly transport: HostTransport;
  readonly publicOrigin: string;
  readonly #state: HostState;

  constructor(
    transport: HostTransport,
    publicOrigin: string,
    state: HostState = { era: 0, eventCursor: null, abort: new AbortController(), disposed: false },
    passive = false,
  ) {
    super(state, passive);
    this.transport = transport;
    this.publicOrigin = publicOrigin;
    this.#state = state;
  }

  passive(): HaeryongClient {
    if (this.isPassive) return this;
    return this.#passiveView ??= new HostHaeryongClient(this.transport, this.publicOrigin, this.#state, true);
  }

  setCredential(): void { /* The application host owns authentication. */ }

  invalidate(): void {
    this.#state.era++;
    this.#state.eventCursor = null;
    this.#state.abort.abort();
    this.#state.abort = new AbortController();
  }

  dispose(): void {
    if (this.#state.disposed) return;
    this.#state.disposed = true;
    this.invalidate();
  }

  #requireMount(): void {
    if (this.#state.disposed) throw new HostMountClosedError();
  }

  // Keep device APIs closed even if a caller invokes one outside the screens.
  override currentSession(): Promise<SessionInfo> {
    return Promise.reject(new ApiError(403, "FORBIDDEN", false));
  }

  async hostIdentity(): Promise<HostIdentity> {
    this.#requireMount();
    const era = this.#state.era;
    let identity: HostIdentity | null;
    try {
      identity = await this.transport.identity({ passive: this.isPassive });
    } catch {
      if (era !== this.#state.era) throw new StaleResponseError();
      throw new NetworkError();
    }
    if (era !== this.#state.era) throw new StaleResponseError();
    if (!identity || !identity.library_id || !identity.principal_id || !identity.journalScopeId || !identity.scope?.kind) {
      throw new ApiError(401, "UNAUTHENTICATED", false);
    }
    const { library_id, principal_id, scope, journalScopeId } = identity;
    return {
      library_id, principal_id, journalScopeId,
      scope: { kind: scope.kind, ...(scope.actions && { actions: [...scope.actions] }),
        ...(scope.project_ids && { project_ids: [...scope.project_ids] }) },
    };
  }

  protected requestWire(request: HostRequest): Promise<Response> {
    this.#requireMount();
    const path = request.path.split("?", 1)[0];
    if (/^\/api\/v1\/(?:auth|sessions?)(?:\/|$)/.test(path)) {
      return Promise.resolve(new Response(JSON.stringify({ error: { code: "FORBIDDEN", retryable: false } }), { status: 403 }));
    }
    return this.transport.request({ ...request, signal: AbortSignal.any([request.signal, this.#state.abort.signal]) });
  }

  protected async eventsWire(cursor: string | null, signal: AbortSignal): Promise<Response> {
    this.#requireMount();
    return this.transport.events({ cursor, signal: AbortSignal.any([signal, this.#state.abort.signal]) });
  }
}
