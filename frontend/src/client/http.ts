import { ApiHaeryongClient } from "./api-client.ts";
import type { ApiClientState } from "./api-client.ts";
import type { HostRequest } from "./host-contract.d.ts";
import type { HaeryongClient } from "./types.ts";

interface HttpClientState extends ApiClientState {
  credential: string;
}

// Trusted browser origin. The bearer is attached here and never stored in
// the shared API client. Cookies are omitted and redirects are errors.
export class HttpHaeryongClient extends ApiHaeryongClient {
  readonly #state: HttpClientState;
  #passiveView: HttpHaeryongClient | null = null;

  constructor(state = { credential: "", era: 0, eventCursor: null } as HttpClientState, passive = false) {
    super(state, passive);
    this.#state = state;
  }

  get publicOrigin(): string { return location.origin; }

  passive(): HaeryongClient {
    if (this.isPassive) return this;
    return this.#passiveView ??= new HttpHaeryongClient(this.#state, true);
  }

  setCredential(token: string): void {
    if (this.#state.credential !== token) this.#state.eventCursor = null;
    this.#state.credential = token;
  }

  invalidate(): void {
    this.#state.era++;
    this.#state.eventCursor = null;
  }

  protected requestWire({ path, method, headers, body, passive, signal }: HostRequest, implicitGet = false): Promise<Response> {
    if (this.#state.credential) headers.set("Authorization", "Bearer " + this.#state.credential);
    if (passive) headers.set("Haeryong-Passive-Read", "1");
    return fetch(path, { method: implicitGet ? undefined : method, credentials: "omit", redirect: "error", headers, body: body as BodyInit | undefined, signal });
  }

  protected async eventsWire(cursor: string | null, signal: AbortSignal): Promise<Response> {
    const headers = new Headers();
    if (this.#state.credential) headers.set("Authorization", "Bearer " + this.#state.credential);
    if (cursor) headers.set("Last-Event-ID", cursor);
    return fetch("/api/v1/events", { headers, credentials: "omit", redirect: "error", signal });
  }
}
