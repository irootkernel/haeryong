// JSON-only native boundary. This reconstructs local JS stream/subscription
// handles; Go receives only closed operation names and JSON values.
import { NATIVE_OPERATIONS } from "./native.ts";
import type { NativePort } from "./native.ts";
import { ApiError, NetworkError, UncertainResponseError } from "./types.ts";
import type { EventStreamResync, EventSubscription, PackageStream } from "./types.ts";
type Operation = typeof NATIVE_OPERATIONS[number];
export type NativeWireOperation = Operation | "streamRead" | "streamCancel" | "eventsPoll" | "eventsClose";
export interface NativeWire {
  invoke(operation: NativeWireOperation, payload: unknown): Promise<unknown>;
}
const record = (value: unknown): value is Record<string, unknown> => !!value && typeof value === "object" && !Array.isArray(value);
const invalid = () => new UncertainResponseError(new Error("Invalid native transport response"));
const NATIVE_LOGICAL_OPERATIONS: Partial<Record<NativeWireOperation, string>> = {
  renderSessionOpen: "reader_open",
  renderSessionRenew: "reader_renew",
  renderSessionClose: "reader_close",
  renderBootstrap: "reader_bootstrap",
  versionDetail: "document_load",
  documentDetail: "document_load",
  versionFiles: "version_files",
  draftRenderSessionCreate: "draft_open",
  draftRenderSessionRenew: "draft_renew",
  draftRenderSessionClose: "draft_close",
  draftGet: "draft_load",
  draftFiles: "draft_files",
  operation: "operation_lookup",
};

export function encodeBytes(bytes: Uint8Array): string {
  let binary = "";
  for (let i = 0; i < bytes.length; i += 0x8000) binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(binary);
}
export function decodeBytes(value: string): Uint8Array {
  const binary = atob(value);
  if (btoa(binary) !== value) throw invalid();
  return Uint8Array.from(binary, (char) => char.charCodeAt(0));
}

export function createNativePort(wire: NativeWire): NativePort {
  const invoke = async (operation: NativeWireOperation, payload: unknown): Promise<unknown> => {
    let reply: unknown;
    try { reply = await wire.invoke(operation, payload); }
    catch { throw new NetworkError(); }
    if (!record(reply) || typeof reply.ok !== "boolean") throw invalid();
    if (reply.ok) return reply.value;
    if (!record(reply.error)) throw invalid();
    const error = reply.error;
    if (error.code === "NETWORK_ERROR") throw new NetworkError();
    // A committed server write whose body Go could not read keeps the
    // original K identity recoverable, exactly like the browser transport.
    if (error.code === "UNCERTAIN_RESPONSE") throw new UncertainResponseError(new Error("unreadable native success body"));
    if (!Number.isInteger(error.status) || typeof error.code !== "string" || typeof error.retryable !== "boolean") throw invalid();
    const requestId = typeof error.request_id === "string" && error.request_id.trim() !== "" ? error.request_id.trim() : null;
    // Local Companion facade errors (NATIVE_* or local RENDER_SESSION_NOT_FOUND
    // synthesized without an HTTP daemon round-trip) must never display a fabricated HTTP status.
    const localSynthesized = error.code.startsWith("NATIVE_") || (error.code === "RENDER_SESSION_NOT_FOUND" && requestId === null);
    throw new ApiError(
      error.status as number,
      error.code,
      error.retryable,
      typeof error.retry_after === "number" ? error.retry_after : 0,
      record(error.details) ? error.details : {},
      {
        requestId,
        operation: NATIVE_LOGICAL_OPERATIONS[operation] ?? operation,
        statusObserved: !localSynthesized,
      },
    );
  };
  const stream = (value: unknown): PackageStream => {
    if (!record(value) || typeof value.stream_id !== "string" || !value.stream_id) throw invalid();
    const id = value.stream_id;
    let active = true, remoteClosed = false;
    let output: ReadableStreamDefaultController<Uint8Array> | null = null;
    const closeRemote = async () => {
      if (remoteClosed) return;
      remoteClosed = true;
      await invoke("streamCancel", { stream_id: id }).catch(() => undefined);
    };
    const body = new ReadableStream<Uint8Array>({
      start(controller) { output = controller; },
      async pull(controller) {
        if (!active) return;
        try {
          const part = await invoke("streamRead", { stream_id: id, max_bytes: 65536 });
          if (!active) return;
          if (!record(part) || typeof part.eof !== "boolean" || !(part.data_b64 === null || typeof part.data_b64 === "string")) throw invalid();
          const bytes = part.data_b64 === null ? new Uint8Array() : decodeBytes(part.data_b64);
          if (bytes.length > 65536 || (!bytes.length && !part.eof)) throw invalid();
          // Go's final Read may return (n>0, io.EOF). Deliver n bytes BEFORE
          // acknowledging the clean EOF; JSON must never turn them into text.
          if (bytes.length) controller.enqueue(bytes);
          if (part.eof) { active = false; controller.close(); await closeRemote(); }
        } catch (error) {
          if (active) { active = false; controller.error(error); }
          await closeRemote();
        }
      },
      async cancel() { active = false; await closeRemote(); },
    });
    return { body, cancel() {
      if (active) { active = false; output?.error(new DOMException("Transfer cancelled", "AbortError")); }
      void closeRemote();
    } };
  };
  const parseWireResync = (raw: unknown): EventStreamResync | null => {
    if (!record(raw)) return null;
    const reason = typeof raw.reason === "string" ? raw.reason : "";
    const streamEpoch = typeof raw.stream_epoch === "string" ? raw.stream_epoch : "";
    const head = typeof raw.head === "string" ? raw.head : "";
    const resumeCursor = typeof raw.resume_cursor === "string" ? raw.resume_cursor : "";
    if (!reason && !streamEpoch && !head && !resumeCursor) return null;
    return {
      reason: reason || "resync.required",
      stream_epoch: streamEpoch,
      head,
      resume_cursor: resumeCursor,
    };
  };
  const subscription = (value: unknown): EventSubscription => {
    if (!record(value) || typeof value.subscription_id !== "string" || !value.subscription_id) throw invalid();
    const id = value.subscription_id;
    const initialResync = parseWireResync(value.resync);
    const initialInvalidated = value.invalidated === true;
    const initialCursor = typeof value.cursor === "string" && value.cursor ? value.cursor : (initialResync?.resume_cursor || "");
    const listeners = new Set<() => unknown>();
    const resyncListeners = new Set<(resync: EventStreamResync) => unknown>();
    const cursorListeners = new Set<(cursor: string) => void>();
    let active = true, finish!: () => void;
    let resolveReady!: () => void;
    let readyScheduled = false;
    const listenerReady = new Promise<void>((resolve) => {
      resolveReady = resolve;
    });
    const fallbackTimer = setTimeout(() => {
      resolveReady();
    }, 20);
    const signalListenerReady = () => {
      if (readyScheduled) return;
      readyScheduled = true;
      void Promise.resolve().then(() => {
        clearTimeout(fallbackTimer);
        resolveReady();
      });
    };
    const closed = new Promise<void>((resolve) => { finish = resolve; });
    const close = () => {
      if (!active) return;
      active = false;
      clearTimeout(fallbackTimer);
      resolveReady();
      listeners.clear();
      resyncListeners.clear();
      cursorListeners.clear();
      finish();
      void invoke("eventsClose", { subscription_id: id }).catch(() => undefined);
    };
    const notifyResync = async (resync: EventStreamResync) => {
      for (const listener of [...resyncListeners]) {
        if (!active) return;
        await Promise.resolve(listener(resync));
      }
    };
    const notifyInvalidation = async () => {
      for (const listener of [...listeners]) {
        if (!active) return;
        await Promise.resolve(listener());
      }
    };
    const notifyCursor = (cursor: string) => {
      if (!active || !cursor) return;
      for (const listener of [...cursorListeners]) {
        if (!active) return;
        listener(cursor);
      }
    };
    void (async () => {
      try {
        if (initialResync || initialInvalidated || initialCursor) {
          await listenerReady;
          if (active && initialResync) {
            await notifyResync(initialResync);
          }
          if (active && initialInvalidated) {
            await notifyInvalidation();
          }
          if (active && initialCursor) {
            notifyCursor(initialCursor);
          }
        }
        while (active) {
          const next = await invoke("eventsPoll", { subscription_id: id });
          if (!record(next) || typeof next.closed !== "boolean") throw invalid();
          if (next.closed) break;
          const pollResync = parseWireResync(next.resync);
          const nextCursor = typeof next.cursor === "string" && next.cursor ? next.cursor : (pollResync?.resume_cursor || "");
          if (active && pollResync) {
            await notifyResync(pollResync);
          }
          if (active && next.invalidated === true) {
            await notifyInvalidation();
          }
          if (active && nextCursor) {
            notifyCursor(nextCursor);
          }
          // Content-free hints require authenticated re-read; no body is exposed.
          if (active) await new Promise((resolve) => setTimeout(resolve, 1000));
        }
      } finally { close(); }
    })().catch(() => undefined);
    return {
      closed,
      close,
      onInvalidation: (listener) => {
        listeners.add(listener);
        signalListenerReady();
        return () => {
          listeners.delete(listener);
        };
      },
      onResync: (listener) => {
        resyncListeners.add(listener);
        signalListenerReady();
        return () => {
          resyncListeners.delete(listener);
        };
      },
      onCursor: (listener) => {
        cursorListeners.add(listener);
        return () => {
          cursorListeners.delete(listener);
        };
      },
    };
  };
  const call = async (operation: Operation, payload: Record<string, unknown>): Promise<unknown> => {
    if (!(NATIVE_OPERATIONS as readonly string[]).includes(operation)) throw new Error("Undeclared native operation");
    let wirePayload = payload;
    if (operation === "putUploadEntry") {
      if (!record(payload.chunk) || !(payload.chunk.bytes instanceof Uint8Array)) throw new Error("Invalid native upload bytes");
      const { bytes, ...chunk } = payload.chunk;
      wirePayload = { ...payload, chunk: { ...chunk, bytes_b64: encodeBytes(bytes) } };
    }
    const value = await invoke(operation, wirePayload);
    if (operation === "packageStream") return stream(value);
    if (operation === "fileStream" || operation === "draftFile") {
      // The delivered file representation may carry its own strong validator
      // beside the stream handle. A malformed validator is dropped rather
      // than half-trusted: the download adapter then fails typed
      // (NATIVE_VALIDATOR_MISSING) instead of saving unverified bytes.
      let validator: { sha256: string; byte_size: number } | undefined;
      if (record(value)) {
        const candidate: unknown = value.validator;
        if (
          record(candidate) &&
          typeof candidate.sha256 === "string" && /^[0-9a-f]{64}$/.test(candidate.sha256) &&
          typeof candidate.byte_size === "number" && Number.isSafeInteger(candidate.byte_size) && candidate.byte_size >= 0
        ) {
          validator = { sha256: candidate.sha256, byte_size: candidate.byte_size };
        }
      }
      const reified = stream(value);
      return validator ? { body: reified.body, cancel: reified.cancel, validator } : reified;
    }
    if(operation === "annotationBodyStream" || operation === "annotationContextStream" || operation === "questionTextStream" || operation === "questionContextStream" || operation === "answerBodyStream" || operation === "answerCitationStream") {
      if(!record(value)||typeof value.etag!=="string"||!/^"sha256-[0-9a-f]{64}"$/.test(value.etag)||typeof value.byte_size!=="string"||!/^\d+$/.test(value.byte_size)||typeof value.media_type!=="string")throw invalid();
      return {...stream(value),etag:value.etag,bytes_sha256:value.etag.slice(8,-1),byte_size:value.byte_size,media_type:value.media_type};
    }
    if (operation === "versionSuppliedMetadata") {
      // The closed metadata open carries the immutable object's strong
      // validator beside the stream handle; both are reified together.
      if (!record(value) || (value.etag !== null && typeof value.etag !== "string")) throw invalid();
      const reified = stream(value);
      return { body: reified.body, cancel: reified.cancel, etag: value.etag };
    }
    if (operation === "subscribeEvents") return subscription(value);
    return value;
  };
  return { call } as NativePort;
}
