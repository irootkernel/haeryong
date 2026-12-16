import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { ShellController } from "../client/controller.ts";
import { StaleResponseError } from "../client/types.ts";
import type { ContextClient } from "../client/context-types.ts";
import type { PersonalTarget, PersonalOperations } from "../app/screens/personal-operations.ts";
import { BrowserContextJournal, ContextTransferHost, freshContextVerifier } from "./context-transfer.ts";
import { featureEnabled } from "../app/screens/library-data.ts";
import { draftPreviewPolicy } from "../app/screens/viewer-visibility.ts";
import type { ReaderPageContext, ReferenceActivation } from "../app/screens/reader-navigation.ts";
import { ViewerChannel, computeSessionProof, containsCapabilityToken, extractCapabilityToken, sanitizeLogicalParam } from "./channel.ts";
import { RenderSessionLease, draftSessionClient, draftCandidateIdentity } from "./render-session.ts";
import { classifyDeliveryError, classifyHostedDraftPreviewBlocked, createFrameLoadTracker, isFatalDraftChannelError, scrubDiagnosticText, ViewerConnectionError, type ClassifiedDeliveryError, type DeliveryOperation } from "./delivery-errors.ts";
import { DeliveryErrorCard } from "./delivery-error-card.tsx";
import { useReviewInvalidation } from "../app/screens/review-refresh.ts";
import { ReaderLocationTracker, type ReaderLocation } from "./reader-location.ts";
import { safeReturn, useNavigation } from "../app/router.tsx";

export type { ReaderLocation } from "./reader-location.ts";
export interface ViewerProps {
  controller: ShellController;
  owner: string;
  context: string;
  reload: number;
  logicalRoute?: string;
  initialRegion?: string;
  onChannelReady?(page: ReaderPageContext): void;
  onChannelClosed?(): void;
  /** Terminal connection failure, before a page channel may exist. */
  onConnectionFailure?(page: Pick<ReaderPageContext, "versionId" | "context" | "reload">): void;
  /** An attached delivery was refused, even if its document is readable again. */
  onDeliveryRevoked?(page: Pick<ReaderPageContext, "versionId" | "context" | "reload"> & { error: ClassifiedDeliveryError }): void;
  /** Optional timeout (ms) before an incomplete iframe/ViewerChannel handshake reports ViewerConnectionError. */
  handshakeTimeoutMs?: number;
  onReference?(event: ReferenceActivation): void;
  documentId: string;
  versionId: string;
  initial: ReaderLocation;
  restore?: { scroll_x?: unknown; scroll_y?: unknown };
  personal: PersonalOperations;
  onLocation(location: ReaderLocation): void;
  onNotice(message: string): void;
  /**
   * Host region-outline handle: set while a live page channel exists and
   * cleared with it. Sends one guarded region.focus for real in-frame focus;
   * returns false when the channel/authority is not currently usable.
   */
  focusHandle?: { current: ((regionId: string) => boolean) | null };
  /**
   * Typed page-local region selection carrying the channel's CAPTURED
   * version/page/host-context identity beside the region id; the host binds
   * the stored selection to that exact identity and never retags it.
   */
  onNoteContext?(selection: ReaderPageContext & {payload:Record<string,unknown>}):void;
  onRegion?(selection: ReaderPageContext & { regionId: string }): void;
  /**
   * Honest result of a host-initiated region.focus attempt, observed inside
   * the page, carrying the CAPTURED channel identity beside the values:
   * found reports a matching document element, focused reports it actually
   * receiving focus (a modal overlay or missing element reports false —
   * never a fake success from message delivery alone). The host rejects a
   * late ack whose captured tuple no longer matches the current selection.
   */
  onRegionFocus?(result: ReaderPageContext & { regionId: string; found: boolean; focused: boolean }): void;
}
const uuid = (value: unknown): value is string => typeof value === "string" && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(value);
const message = (cause: unknown) => scrubDiagnosticText(cause instanceof Error ? cause.message : String(cause));
const DEFAULT_HANDSHAKE_TIMEOUT_MS = 15_000;

interface ViewerFailureState {
  classified: ClassifiedDeliveryError;
  contextPrefix: string;
}

// The parent keys this component only for deliberate host navigation. Child
// observations can rerender the surrounding Reader without replacing its frame.
export function IsolatedViewer(props: ViewerProps) {
  const navigation = useNavigation();
  const [initial] = useState(props.initial);
  const frame = useRef<HTMLIFrameElement>(null);
  const callbacks = useRef(props);
  callbacks.current = props;
  const referenceConfig = useRef<(() => void) | null>(null);
  const referencesEnabled = featureEnabled(props.controller.state.capabilities?.features, "references");
  useLayoutEffect(() => { referenceConfig.current?.(); }, [referencesEnabled]);
  const [failure, setFailure] = useState<ViewerFailureState | null>(null);
  const retireDelivery = useRef<((error: unknown) => void) | null>(null);
  const onFrameError = useRef<(() => void) | null>(null);
  const onFrameLoad = useRef<(() => void) | null>(null);
  const [loaded, setLoaded] = useState(false);
  const [retry, setRetry] = useState(0);
  const reopening = useRef(false);
  const [closing, setClosing] = useState(false);
  const [waiting, setWaiting] = useState<string | null>(null);
  const [frameName] = useState(() => "haeryong-reader-" + crypto.randomUUID());

  useEffect(() => {
    // Report every committed failure state, including lease/open and local
    // handoff failures, with this viewer's captured navigation identity.
    if (failure !== null) callbacks.current.onConnectionFailure?.({ versionId: props.versionId, context: props.context, reload: props.reload });
  }, [failure, props.versionId, props.context, props.reload]);

  const lease = useMemo(() => {
    const captured = props.controller.captureDispatchAuthority();
    return new RenderSessionLease({
      client: props.controller.client, owner: props.owner, version: props.versionId, context: props.context, storage: props.controller.journalStorage,
      scope: "reader",
      guard: () => props.controller.requireVerifiedDispatch(captured),
      failure: (error) => retireDelivery.current?.(error),
      notice: (notice) => setWaiting(notice.message),
    });
  }, [props.controller, props.owner, props.versionId, props.context, retry]);

  useReviewInvalidation(props.controller, true, () =>
    lease.revalidate().catch(() => { /* Lease failure disposes its captured viewer. */ }),
  );

  const reconnect = () => {
    props.controller.prepareReconnect(failure?.classified.diagnostics.code);
    if (!props.controller.hostMode) {
      const returnTo = safeReturn(location.pathname + location.search + location.hash);
      navigation.navigate("/connect?" + new URLSearchParams({ return: returnTo }));
    }
  };

  const reopen = async () => {
    if (reopening.current) return;
    reopening.current = true; setClosing(true);
    try {
      // A known S may be replayed by the same K. Confirm its old close
      // before a new lease can recover/reuse that receipt.
      await lease.stop();
      setFailure(null); setRetry((value) => value + 1);
    } catch (error) {
      const classified = classifyDeliveryError(error, {
        operation: "reader_close",
        hosted: props.controller.hostMode,
      });
      setFailure({ classified, contextPrefix: "이전 페이지 연결의 종료를 확인하지 못했습니다" });
    }
    finally { reopening.current = false; setClosing(false); }
  };

  useEffect(() => {
    const controller = props.controller, client = controller.client;
    const captured = controller.captureDispatchAuthority();
    let active = true, activeSessionId: string | null = null, activeContentBaseUrl: string | null = null, activeCapabilityToken: string | null = null, activeSessionProof: string | null = null, channel: ViewerChannel | null = null;
    let generation = 0;
    const frameLoadTracker = createFrameLoadTracker();
    const claimedAnnouncements = new Set<string>();
    const seenAnnouncements = new Set<string>();
    let poll: ReturnType<typeof setInterval> | null = null;
    let handshakeTimer: ReturnType<typeof setTimeout> | null = null;
    let handshakeDone = false;
    let positionRequest: string | null = null, applyRequest: string | null = null;
    let referenceGeneration = 0;
    let pendingReference: { correlation: string; id: string; generation: number } | null = null;
    const locationTracker = new ReaderLocationTracker(initial);
    let current = initial, observed: string | null = null;
    let lastPosition: string | null = null;
    const handshakeTimeoutMs = props.handshakeTimeoutMs ?? DEFAULT_HANDSHAKE_TIMEOUT_MS;
    const clearHandshakeTimer = () => {
      if (handshakeTimer !== null) { clearTimeout(handshakeTimer); handshakeTimer = null; }
    };
    const armHandshakeTimer = () => {
      clearHandshakeTimer();
      handshakeDone = false;
      handshakeTimer = setTimeout(() => {
        if (!active || handshakeDone) return;
        fail(
          new ViewerConnectionError(
            "handshake_timeout",
            "VIEWER_HANDSHAKE_TIMEOUT",
            "뷰어 프레임 핸드셰이크가 시간 내에 완료되지 않았습니다.",
            "handshake_timeout",
          ),
          "viewer_handshake",
        );
      }, handshakeTimeoutMs);
    };
    const guard = () => { if (!active) throw new Error("이전 페이지 연결입니다."); controller.requireVerifiedDispatch(captured); };
    const notify = (error: unknown) => { if (active) callbacks.current.onNotice(message(error)); };
    const target = (kind: PersonalTarget["kind"], page: string | null = null): PersonalTarget => ({ version: props.versionId, kind, page });
    const observe = (report: Record<string, unknown>) => {
      if (typeof report.page_path !== "string" || typeof report.page_query !== "string" || typeof report.page_fragment !== "string") return;
      if (containsCapabilityToken(report.page_path, activeCapabilityToken)) return;
      const safeQuery = sanitizeLogicalParam(report.page_query, activeCapabilityToken);
      const safeFragment = sanitizeLogicalParam(report.page_fragment, activeCapabilityToken);
      current = locationTracker.observe({ page: report.page_path, query: safeQuery, fragment: safeFragment });
      callbacks.current.onLocation(current);
      const next = JSON.stringify(current);
      if (next === observed) return;
      observed = next;
      void props.personal.save(target("reading-position"), { page_path: current.page, page_query: current.query, page_fragment: current.fragment, opened: true }).catch(notify);
    };
    const onMessage = (event: MessageEvent) => {
      const data: unknown = event.data;
      if (!active || activeSessionId === null || event.source !== frame.current?.contentWindow || event.origin !== "null" || !data || typeof data !== "object") return;
      const loaded = data as Record<string, unknown>;
      if (loaded.type !== "viewer.loaded" || loaded.document_id !== props.documentId || loaded.version_id !== props.versionId || typeof loaded.page_path !== "string" || !uuid(loaded.render_instance_id) || !uuid(loaded.announcement_id)) return;
      if (loaded.session_id !== activeSessionId) return;
      if (activeSessionProof === null || loaded.session_proof !== activeSessionProof) return;
      if (claimedAnnouncements.has(loaded.announcement_id) || seenAnnouncements.has(loaded.announcement_id)) return;
      claimedAnnouncements.add(loaded.announcement_id);
      const own = ++generation;
      frameLoadTracker.onAnnouncement(own, loaded.document_loaded === true);
      channel?.dispose(); channel = null; referenceConfig.current = null;
      referenceGeneration++; pendingReference = null;
      if (props.focusHandle) props.focusHandle.current = null;
      callbacks.current.onChannelClosed?.();
      if (poll) clearInterval(poll);
      positionRequest = null; applyRequest = null; lastPosition = null;
      setLoaded(false);
      armHandshakeTimer();
      // New documents independently establish their canonical stored page.
      // Author history aliases never select a different source-byte binding.
      void client.renderBootstrap(props.versionId, loaded.page_path).then((boot) => {
        guard(); if (own !== generation) return;
        if (boot.selected_page !== loaded.page_path) {
          fail(
            new ViewerConnectionError(
              "channel_error",
              "VIEWER_PAGE_MISMATCH",
              "열린 페이지와 서버 부트스트랩 대상이 일치하지 않습니다.",
              "viewer_page_mismatch",
            ),
            "viewer_handshake",
          );
          return;
        }
        const page = loaded.page_path as string;
        const pageGuard = () => { guard(); if (own !== generation) throw new Error("이전 페이지 연결입니다."); };
        const capturedPage: ReaderPageContext = { versionId: props.versionId, pagePath: page, context: props.context, reload: props.reload, renderGeneration: loaded.render_instance_id as string };
        const contextClient = client as unknown as ContextClient;
        const identity = { libraryId: controller.state.capabilities!.library_id, principalId: controller.state.session!.principal_id, sessionId: controller.journalScopeId! };
        let restoreRegion = props.restore && page === initial.page ? props.initialRegion ?? null : null;
        const beginSnapshots = () => {
          if (poll) clearInterval(poll);
          poll = setInterval(() => {
            try { pageGuard(); if (!positionRequest) { positionRequest = crypto.randomUUID(); next.requestSnapshot(positionRequest); } }
            catch (error) { notify(error); }
          }, 750);
        };
        const applyRestore = () => {
          applyRequest = crypto.randomUUID();
          next.applyPosition({ correlation_id: applyRequest, position: props.restore! });
        };
        const next = new ViewerChannel({
          frame: frame.current!.contentWindow!,
          origin: "null",
          targetOrigin: "*",
          parentOrigin: location.origin,
          sessionId: activeSessionId!,
          contentBaseUrl: activeContentBaseUrl ?? undefined,
          capabilityToken: activeCapabilityToken,
          requireSessionProof: true,
          seenAnnouncements,
          page: { document_id: props.documentId, version_id: props.versionId, page_path: page },
          guard: pageGuard,
          contexts: (binding, boundGuard) => new ContextTransferHost(contextClient, new BrowserContextJournal(controller.journalStorage), identity, binding, boundGuard, freshContextVerifier(contextClient), undefined, activeCapabilityToken),
          openTab(tabTarget) {
            pageGuard();
            if (containsCapabilityToken(tabTarget.page_path, activeCapabilityToken)) return;
            const safeQuery = sanitizeLogicalParam(tabTarget.page_query, activeCapabilityToken);
            const safeFragment = sanitizeLogicalParam(tabTarget.page_fragment, activeCapabilityToken);
            const base = props.logicalRoute
              ?? (client.publicOrigin
                ? new URL(`/documents/${props.documentId}/versions/${props.versionId}`, client.publicOrigin).href
                : new URL(`/documents/${props.documentId}/versions/${props.versionId}`, location.origin).href);
            const url = new URL(base, location.origin);
            url.searchParams.set("page", tabTarget.page_path);
            if (safeQuery) url.searchParams.set("page_query", safeQuery);
            else url.searchParams.delete("page_query");
            if (safeFragment) url.searchParams.set("page_fragment", safeFragment);
            else url.searchParams.delete("page_fragment");
            window.open(url.href, "_blank", "noopener");
          },
          ready(payload) {
            pageGuard(); handshakeDone = true; clearHandshakeTimer(); setLoaded(true); observe({ ...payload, page_path: page });
            if (Number.isFinite(payload.scroll_x) && Number.isFinite(payload.scroll_y)) lastPosition = JSON.stringify([payload.scroll_x, payload.scroll_y, current.query, current.fragment]);
            referenceConfig.current = () => {
              pageGuard(); referenceGeneration++;
              const enabled = featureEnabled(controller.state.capabilities?.features, "references") && !!callbacks.current.onReference;
              if (!enabled) pendingReference = null;
              next.referenceNavigation(enabled ? (id) => {
                pageGuard();
                if (!featureEnabled(controller.state.capabilities?.features, "references")) return;
                const correlation = crypto.randomUUID();
                pendingReference = { correlation, id, generation: referenceGeneration };
                next.requestSnapshot(correlation);
              } : undefined);
            };
            referenceConfig.current();
            callbacks.current.onChannelReady?.(capturedPage);
            const publicOrigin = client.publicOrigin;
            if (props.logicalRoute) next.route(props.logicalRoute);
            else if (publicOrigin) next.route(new URL(`/documents/${props.documentId}/versions/${props.versionId}`, publicOrigin).href);
            if (props.restore && page === initial.page) {
              // A return entry retains both its selected region and exact scroll.
              // Focus the initial region first, then restore the saved position.
              if (restoreRegion === null) applyRestore();
            } else beginSnapshots();
          },
          positionApplied(correlation, result) {
            if (correlation !== applyRequest || !["fragment", "scroll", "none"].includes(String(result.applied))) return;
            applyRequest = null;
            if (result.applied === "scroll" && props.restore) lastPosition = JSON.stringify([props.restore.scroll_x ?? 0, props.restore.scroll_y ?? 0, current.query, current.fragment]);
            if (poll) clearInterval(poll);
            poll = setInterval(() => {
              try { pageGuard(); if (!positionRequest) { positionRequest = crypto.randomUUID(); next.requestSnapshot(positionRequest); } } catch (error) { notify(error); }
            }, 750);
          },
          position(correlation, position) {
            if (pendingReference?.correlation === correlation && Number.isFinite(position.scroll_x) && Number.isFinite(position.scroll_y)) {
              const pending = pendingReference; pendingReference = null;
              const referenceGuard = () => {
                pageGuard();
                if (pending.generation !== referenceGeneration || !featureEnabled(controller.state.capabilities?.features, "references")) throw new Error("이전 참조 요청입니다.");
              };
              referenceGuard();
              callbacks.current.onReference?.({ ...capturedPage, referenceId: pending.id, position: { scroll_x: position.scroll_x as number, scroll_y: position.scroll_y as number }, guard: referenceGuard });
              return;
            }
            if (correlation !== positionRequest || !Number.isFinite(position.scroll_x) || !Number.isFinite(position.scroll_y)) return;
            positionRequest = null;
            const stamp = JSON.stringify([position.scroll_x, position.scroll_y, current.query, current.fragment]);
            if (lastPosition === null) { lastPosition = stamp; return; }
            if (stamp === lastPosition) return;
            lastPosition = stamp;
            void props.personal.save(target("page-position", page), { page_query: current.query, page_fragment: current.fragment, position: { scroll_x: position.scroll_x, scroll_y: position.scroll_y } }).catch(notify);
          },
          location: observe,
          display(type, payload) {
            if(type==="state.changed"||type==="region.selected")callbacks.current.onNoteContext?.({...capturedPage,payload});
            // The captured channel identity (this channel's exact page and
            // the mount's version) travels with the region id; the host
            // matches the tuple before assigning a selection, so late or
            // cross-page events never rely on commit ordering.
            if (type === "region.selected") {
              callbacks.current.onRegion?.({ ...capturedPage, regionId: String(payload.region_id) });
              callbacks.current.onNotice(`선택한 영역: ${String(payload.region_id)}`);
            } else if (type === "region.focused") {
              if (restoreRegion !== null && payload.region_id === restoreRegion) {
                const expected = restoreRegion; restoreRegion = null;
                if (callbacks.current.initialRegion === expected) applyRestore();
                else beginSnapshots();
              }
              // The ack travels with its OWN captured channel identity (the
              // effect closure's version/page/context), never the latest
              // parent props, so a late A-page ack cannot retag page B.
              callbacks.current.onRegionFocus?.({ ...capturedPage, regionId: String(payload.region_id), found: payload.found === true, focused: payload.focused === true });
            } else {
              callbacks.current.onNotice("페이지 context를 확인했습니다.");
            }
          },
          error: (code, detail) => {
            if (code === "PAGE_CHANNEL_ERROR") {
              fail(new ViewerConnectionError("channel_error", code, detail, "page_channel_error"), "viewer_handshake");
              return;
            }
            callbacks.current.onNotice(`페이지 오류(${scrubDiagnosticText(code, activeCapabilityToken)}): ${scrubDiagnosticText(detail, activeCapabilityToken)}`);
          },
        });
        // T06 focus-C2 (r4): both region entrypoints — the #region hash on
        // ready and the host outline handle — share ONE channel-creation-time
        // captured iframe element. The captured pageGuard runs BEFORE any DOM
        // focus, so a stale handle can never focus a newer frame; the real
        // host frame focus precedes the existing guarded dispatch, and the
        // child's honest region.focused acknowledgment stays the only
        // success authority (WebKit does not elevate frame focus itself).
        const capturedFrame = frame.current;
        const focusRegion = (regionId: string): void => {
          pageGuard();
          if (restoreRegion !== null && regionId !== restoreRegion) { restoreRegion = null; beginSnapshots(); }
          capturedFrame?.focus({ preventScroll: true });
          next.focus(regionId);
        };
        channel = next;
        next.accept(event);
        // Host outline → guarded in-frame region focus, alive exactly as long
        // as this channel generation; cleared with the same effect.
        if (props.focusHandle) props.focusHandle.current = (regionId: string) => {
          try { focusRegion(regionId); return true; } catch { return false; }
        };
      }).catch((error) => {
        if (!active || own !== generation || error instanceof StaleResponseError) return;
        fail(error, "reader_bootstrap");
      });
    };
    const dispose = () => {
      if (!active) return;
      active = false; generation++; referenceGeneration++; pendingReference = null;
      referenceConfig.current = null;
      clearHandshakeTimer();
      callbacks.current.onChannelClosed?.();
      window.removeEventListener("message", onMessage);
      if (poll) clearInterval(poll);
      channel?.dispose(); channel = null;
      if (props.focusHandle) props.focusHandle.current = null;
      void lease.stop().catch(() => { /* Captured delivery still expires if Close is uncertain. */ });
    };
    const fail = (error: unknown, fallbackOperation: DeliveryOperation) => {
      if (!active) return;
      const tokenForScrub = activeCapabilityToken;
      dispose();
      const classified = classifyDeliveryError(error, {
        operation: fallbackOperation,
        hosted: controller.hostMode,
        activeCapabilityToken: tokenForScrub,
      });
      setLoaded(false);
      setFailure({ classified, contextPrefix: "페이지 연결을 확인하지 못했습니다" });
      if (classified.revokeProtectedReader) {
        callbacks.current.onDeliveryRevoked?.({ versionId: props.versionId, context: props.context, reload: props.reload, error: classified });
      }
    };
    retireDelivery.current = error => fail(error, "reader_renew");
    onFrameError.current = () => {
      if (!active || activeSessionId === null) return;
      fail(
        new ViewerConnectionError("iframe_load", "IFRAME_LOAD_FAILED", "뷰어 프레임을 불러오지 못했습니다.", "iframe_load_error"),
        "viewer_load",
      );
    };
    onFrameLoad.current = () => {
      if (!active || activeSessionId === null) return;
      if (frameLoadTracker.onFrameLoad(generation)) {
        // Subsequent in-iframe navigation completed without a new viewer.loaded announcement.
        generation++;
        frameLoadTracker.onReArm(generation);
        channel?.dispose(); channel = null; referenceConfig.current = null;
        referenceGeneration++; pendingReference = null;
        if (props.focusHandle) props.focusHandle.current = null;
        callbacks.current.onChannelClosed?.();
        if (poll) { clearInterval(poll); poll = null; }
        positionRequest = null; applyRequest = null; lastPosition = null;
        setLoaded(false);
        armHandshakeTimer();
      }
    };
    window.addEventListener("message", onMessage);
    setFailure(null); setLoaded(false); setWaiting(null);
    void lease.start().then((session) => {
      if (!active) return;
      setWaiting(null);
      guard();
      if (!session.content_base_url) throw new ViewerConnectionError("iframe_load", "VIEWER_URL_MISSING", "페이지 연결 주소를 확인하지 못했습니다.", "missing_content_base_url");
      const extractedToken = extractCapabilityToken(session.content_base_url);
      if (!extractedToken) throw new ViewerConnectionError("iframe_load", "VIEWER_TOKEN_INVALID", "페이지 연결 토큰 형식을 확인하지 못했습니다.", "invalid_capability_token");
      activeSessionId = session.session_id;
      activeContentBaseUrl = session.content_base_url;
      activeCapabilityToken = extractedToken;
      activeSessionProof = computeSessionProof(extractedToken);
      const baseOrigin = session.render_origin || client.publicOrigin || location.origin;
      const encodedPage = initial.page.split("/").map(encodeURIComponent).join("/");
      const frameUrl = new URL(encodedPage, new URL(session.content_base_url, baseOrigin));
      if (initial.query) frameUrl.search = "?" + initial.query;
      if (initial.fragment) frameUrl.hash = "#" + initial.fragment;
      if (!frame.current) throw new ViewerConnectionError("iframe_load", "VIEWER_FRAME_UNAVAILABLE", "페이지 열기 준비를 완료하지 못했습니다.", "frame_unavailable");
      frame.current.dataset.renderDelivery = session.delivery;
      frame.current.dataset.renderSession = session.session_id;
      frameLoadTracker.reset();
      armHandshakeTimer();
      frame.current.src = frameUrl.href;
    }).catch((error) => fail(error, "reader_open"));
    return () => { dispose(); retireDelivery.current = null; onFrameError.current = null; onFrameLoad.current = null; };
  }, [props.controller, props.owner, props.context, props.documentId, props.versionId, props.reload, props.personal, props.logicalRoute, props.handshakeTimeoutMs, initial, retry, lease]);

  return <section className="reader-content" aria-label="결과 뷰어">
    {failure && (
      <DeliveryErrorCard
        error={failure.classified}
        contextPrefix={failure.contextPrefix}
        headingLevel={3}
        hosted={props.controller.hostMode}
        href={navigation.href}
        onNavigate={navigation.navigate}
        busy={closing}
        busyLabel="이전 연결을 닫는 중…"
        onReopen={() => void reopen()}
        onRetry={() => void reopen()}
        onReconnect={reconnect}
        onReload={() => location.reload()}
      />
    )}
    {!failure && !loaded && <p role="status">{waiting ?? "페이지를 여는 중…"}</p>}
    {!failure && (!loaded || closing) && <button type="button" onClick={() => location.reload()}>화면 전체 새로고침</button>}
    {failure === null && <iframe key={retry} ref={frame} name={frameName} title="결과 뷰어" className="reader-frame" src="about:blank" sandbox="allow-scripts allow-forms allow-popups" onLoad={() => onFrameLoad.current?.()} onError={() => onFrameError.current?.()} />}
  </section>;
}

/** Unpublished preview reuses only the display handshake, without personal/context/native operations. */
export function DraftPreview({controller,draft,pagePath,onClose,onNotice,closeHandle,handshakeTimeoutMs}:{controller:ShellController;draft:import("../client/types.ts").DraftView;pagePath:string;onClose():void;onNotice(message:string):void;closeHandle?:{current:(()=>Promise<void>)|null};handshakeTimeoutMs?:number}) {
 const navigation = useNavigation();
 const frame=useRef<HTMLIFrameElement>(null);
 const [name]=useState(()=>"haeryong-draft-"+crypto.randomUUID()),[failure,setFailure]=useState<ViewerFailureState|null>(null),[loaded,setLoaded]=useState(false),[closing,setClosing]=useState(false),[retired,setRetired]=useState(false),[retry,setRetry]=useState(0);
 const reopening = useRef(false);
 const callbacks=useRef({onClose,onNotice});callbacks.current={onClose,onNotice};
 const retire=useRef<()=>void>(()=>{}),onFrameError=useRef<(() => void) | null>(null),onFrameLoad=useRef<(() => void) | null>(null),activeTokenRef=useRef<string|null>(null),identity=draftCandidateIdentity(draft);
 const lease=useMemo(()=>{
  const authority=controller.captureDispatchAuthority();
  return new RenderSessionLease({client:draftSessionClient(controller.client,draft,pagePath),version:identity,owner:JSON.stringify([controller.state.capabilities?.library_id,controller.state.session?.principal_id,controller.journalScopeId]),context:"draft:"+pagePath,storage:controller.journalStorage,scope:"draft",guard:()=>controller.requireVerifiedDispatch(authority),failure:error=>{const tokenForScrub=activeTokenRef.current;retire.current();setFailure({classified:classifyDeliveryError(error,{operation:"draft_renew",hosted:controller.hostMode,draft:true,activeCapabilityToken:tokenForScrub}),contextPrefix:"미리보기 연결을 확인하지 못했습니다"});void lease.stop().catch(close=>callbacks.current.onNotice("미리보기 종료 미확인: "+message(close)));},closed:status=>callbacks.current.onNotice(status==="confirmed-closed"?"미리보기 종료 응답 204 확인 · capability 종료 완료":"미리보기 종료 시 사용 불가 응답 확인 · 실제 frame/process 부재와 별도"),notice:notice=>callbacks.current.onNotice(notice.message)});
 },[controller,identity,pagePath,retry]);
 useReviewInvalidation(controller,true,()=>lease.revalidate());
 const reconnect = () => {
  controller.prepareReconnect(failure?.classified.diagnostics.code);
  if (!controller.hostMode) {
   const returnTo = safeReturn(location.pathname + location.search + location.hash);
   navigation.navigate("/connect?" + new URLSearchParams({ return: returnTo }));
  }
 };
 const reopen = async () => {
  if (reopening.current) return;
  reopening.current = true; setClosing(true);
  try {
   await lease.stop();
   setFailure(null); setRetired(false); setRetry((value) => value + 1);
  } catch (error) {
   setFailure({
    classified: classifyDeliveryError(error, { operation: "draft_close", hosted: controller.hostMode, draft: true }),
    contextPrefix: "이전 미리보기 연결의 종료를 확인하지 못했습니다",
   });
  } finally { reopening.current = false; setClosing(false); }
 };
 useEffect(()=>{
  let active=true,activeSessionId:string|null=null,activeContentBaseUrl:string|null=null,activeCapabilityToken:string|null=null,activeSessionProof:string|null=null,channel:string|null=null,display:ViewerChannel|null=null,generation=0;const frameLoadTracker=createFrameLoadTracker(),claimedAnnouncements=new Set<string>(),seenAnnouncements=new Set<string>();const authority=controller.captureDispatchAuthority();
  let handshakeTimer: ReturnType<typeof setTimeout> | null = null;
  let handshakeDone = false;
  const timeoutMs = handshakeTimeoutMs ?? DEFAULT_HANDSHAKE_TIMEOUT_MS;
  const clearHandshakeTimer = () => { if (handshakeTimer !== null) { clearTimeout(handshakeTimer); handshakeTimer = null; } };
  const clear=()=>{if(!active)return;active=false;generation++;clearHandshakeTimer();display?.dispose();display=null;activeTokenRef.current=null;window.removeEventListener("message",receive);setLoaded(false);setRetired(true);if(frame.current)frame.current.src="about:blank";};
  const failDraft=(error:unknown,operation:DeliveryOperation)=>{
   if(!active)return;
   const tokenForScrub=activeCapabilityToken;
   clear();
   setFailure({
    classified:classifyDeliveryError(error,{operation,hosted:controller.hostMode,draft:true,activeCapabilityToken:tokenForScrub}),
    contextPrefix:"미리보기 연결을 확인하지 못했습니다",
   });
   void lease.stop().catch(close=>callbacks.current.onNotice("미리보기 종료 미확인: "+message(close)));
  };
  const armHandshakeTimer = () => {
   clearHandshakeTimer();
   handshakeDone = false;
   handshakeTimer = setTimeout(() => {
    if (!active || handshakeDone) return;
    failDraft(new ViewerConnectionError("handshake_timeout", "VIEWER_HANDSHAKE_TIMEOUT", "미리보기 핸드셰이크가 시간 내에 완료되지 않았습니다.", "handshake_timeout"), "viewer_handshake");
   }, timeoutMs);
  };
  retire.current=clear;
  onFrameError.current=()=>{
   if(!active||activeSessionId===null)return;
   failDraft(new ViewerConnectionError("iframe_load","IFRAME_LOAD_FAILED","미리보기 프레임을 불러오지 못했습니다.","iframe_load_error"),"viewer_load");
  };
  onFrameLoad.current=()=>{
   if(!active||activeSessionId===null)return;
   if(frameLoadTracker.onFrameLoad(generation)){
    generation++;
    frameLoadTracker.onReArm(generation);
    display?.dispose();display=null;
    setLoaded(false);
    armHandshakeTimer();
   }
  };
  const stop=()=>{clear();return lease.stop();};if(closeHandle)closeHandle.current=stop;
  const receive=(event:MessageEvent)=>{
   if(!active||activeSessionId===null||!controller.isCurrentDispatchAuthority(authority)||event.source!==frame.current?.contentWindow||event.origin!=="null")return;
   const data=event.data as Record<string,unknown>|null;
   if(data?.type!=="viewer.loaded"||data.document_id!==draft.draft_id||data.version_id!==channel||typeof data.page_path!=="string"||!uuid(data.render_instance_id)||!uuid(data.announcement_id))return;
   if(data.session_id!==activeSessionId)return;
   if(activeSessionProof===null||data.session_proof!==activeSessionProof)return;
   if(claimedAnnouncements.has(data.announcement_id)||seenAnnouncements.has(data.announcement_id))return;
   claimedAnnouncements.add(data.announcement_id);
   const own=++generation;frameLoadTracker.onAnnouncement(own,data.document_loaded===true);display?.dispose();setLoaded(false);armHandshakeTimer();
   const guard=()=>{if(!active||own!==generation)throw new Error("이전 미리보기 연결입니다.");controller.requireVerifiedDispatch(authority);};
   const next=new ViewerChannel({frame:frame.current!.contentWindow!,origin:"null",targetOrigin:"*",parentOrigin:location.origin,sessionId:activeSessionId!,contentBaseUrl:activeContentBaseUrl??undefined,capabilityToken:activeCapabilityToken,requireSessionProof:true,seenAnnouncements,page:{document_id:draft.draft_id,version_id:channel!,page_path:data.page_path},guard,
    ready(){guard();handshakeDone=true;clearHandshakeTimer();next.referenceNavigation();setLoaded(true);},display(){},
    error(code,text){
     guard();
     if(isFatalDraftChannelError(code,handshakeDone)){
      failDraft(new ViewerConnectionError("channel_error",code,text,code==="PAGE_CHANNEL_ERROR"?"page_channel_error":null),"viewer_handshake");
      return;
     }
     callbacks.current.onNotice(`미리보기 페이지 오류(${scrubDiagnosticText(code,activeCapabilityToken)}): ${scrubDiagnosticText(text,activeCapabilityToken)}`);
    }
   });
   display=next;next.accept(event);
  };
  const previewPolicy = draftPreviewPolicy(controller.hostMode, controller.client.publicOrigin, controller.state.capabilities);
  if (!previewPolicy.allowed) {
   clear();
   setFailure({
    classified: classifyHostedDraftPreviewBlocked(previewPolicy.reason),
    contextPrefix: "미리보기 연결을 확인하지 못했습니다",
   });
   return () => { clear(); onFrameError.current = null; if (closeHandle?.current === stop) closeHandle.current = null; };
  }
  window.addEventListener("message",receive);
  setFailure(null);setRetired(false);setLoaded(false);
  const off=controller.subscribe(()=>{if(!controller.isCurrentDispatchAuthority(authority)){clear();void lease.stop().catch(error=>callbacks.current.onNotice("미리보기 종료 미확인: "+message(error)));}});
  void lease.start().then(session=>{
   if(!active)return;controller.requireVerifiedDispatch(authority);
   if(!session.content_base_url)throw new ViewerConnectionError("iframe_load","VIEWER_URL_MISSING","미리보기 연결 주소를 확인하지 못했습니다.","missing_content_base_url");
   const extractedToken=extractCapabilityToken(session.content_base_url);
   if(!extractedToken)throw new ViewerConnectionError("iframe_load","VIEWER_TOKEN_INVALID","미리보기 연결 토큰 형식을 확인하지 못했습니다.","invalid_capability_token");
   activeSessionId=session.session_id;activeContentBaseUrl=session.content_base_url;activeCapabilityToken=extractedToken;activeTokenRef.current=extractedToken;activeSessionProof=computeSessionProof(extractedToken);channel=session.version_id;
   const baseOrigin=session.render_origin||controller.client.publicOrigin||location.origin;
   const encodedPage=pagePath.split("/").map(encodeURIComponent).join("/");
   const frameUrl=new URL(encodedPage,new URL(session.content_base_url,baseOrigin));
   if(!frame.current)throw new ViewerConnectionError("iframe_load","VIEWER_FRAME_UNAVAILABLE","미리보기 준비를 완료하지 못했습니다.","frame_unavailable");
   frame.current.dataset.renderDelivery=session.delivery;
   frame.current.dataset.renderSession=session.session_id;
   frameLoadTracker.reset();
   armHandshakeTimer();
   frame.current.src=frameUrl.href;
  }).catch(error=>{failDraft(error,"draft_open");});
  return()=>{clear();off();onFrameError.current=null;onFrameLoad.current=null;if(closeHandle?.current===stop)closeHandle.current=null;void lease.stop().catch(error=>callbacks.current.onNotice("미리보기 종료 미확인: "+message(error)));};
 },[controller,identity,pagePath,lease,handshakeTimeoutMs,retry]);
 const close=async()=>{retire.current();setClosing(true);try{await lease.stop();callbacks.current.onClose();}catch(error){setFailure({classified:classifyDeliveryError(error,{operation:"draft_close",hosted:controller.hostMode,draft:true}),contextPrefix:"종료 미확인"});}finally{setClosing(false);}};
 return <section className="draft-preview" onKeyDown={event=>{if(event.key==="Escape"){event.stopPropagation();void close();}}} aria-label="미게시 초안 격리 미리보기"><h4>{pagePath} · revision {draft.revision}</h4><p>후보 페이지의 스크립트·상대 자산을 격리된 sandbox에서 표시합니다. 발행·개인 Review는 별도입니다.</p>{failure?<DeliveryErrorCard error={failure.classified} contextPrefix={failure.contextPrefix} headingLevel={3} hosted={controller.hostMode} href={navigation.href} onNavigate={navigation.navigate} busy={closing} busyLabel="종료 확인 중…" onReopen={()=>void reopen()} onRetry={()=>void reopen()} onReconnect={reconnect} onReload={()=>location.reload()} onClosePreview={()=>void close()}/>:!loaded&&!retired?<p role="status">미리보기 연결 중…</p>:null}{!failure&&<button type="button" disabled={closing} onClick={()=>void close()}>{closing?"종료 확인 중…":"미리보기 닫기"}</button>}{!retired&&!failure?<iframe key={retry} ref={frame} name={name} title="미게시 초안" className="reader-frame" src="about:blank" sandbox="allow-scripts allow-forms allow-popups" onLoad={()=>onFrameLoad.current?.()} onError={()=>onFrameError.current?.()}/>:null}</section>;
}
