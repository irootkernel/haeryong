import { useEffect, useState, useSyncExternalStore } from "react";
import { createRoot } from "react-dom/client";
import { ShellScreens, useShellController } from "./app/shell-screens.tsx";
import { createHostNavigation, createViewerNavigation } from "./app/navigation.ts";
import { NavigationContext, useNavigation } from "./app/router.tsx";
import { hostRoutes, UUID } from "./app/routes.ts";
import { DownloadPanel } from "./app/screens/download-panel.tsx";
import { readerPersonal } from "./app/screens/reader.tsx";
import { ShellController } from "./client/controller.ts";
import { HostHaeryongClient } from "./client/host.ts";
import { MemoryCredentialStore } from "./client/store.ts";
import { IsolatedViewer } from "./viewer/isolated-viewer.tsx";
import { classifyDeliveryError, type ClassifiedDeliveryError } from "./viewer/delivery-errors.ts";
import { DeliveryErrorCard } from "./viewer/delivery-error-card.tsx";
import type { ScreensMount, ScreensOptions, ViewerMount, ViewerOptions } from "./client/host-contract.d.ts";
import type { RenderBootstrapView } from "./client/types.ts";

function createMount(element: HTMLElement, options: ScreensOptions) {
  if (options.shellOrigin !== element.ownerDocument.location?.origin) {
    throw new Error("shellOrigin must match the mounted document");
  }
  const routes = hostRoutes(options);
  const client = new HostHaeryongClient(options.transport, options.shellOrigin);
  const controller = new ShellController(client, new MemoryCredentialStore());
  const document = element.ownerDocument;
  const container = document.createElement("div");
  container.dataset.haeryongMount = "";
  element.appendChild(container);
  const root = createRoot(container);
  const previousTitle = document.title;
  if (options.pageTitle !== undefined) document.title = options.pageTitle;
  let mounted = true;
  return {
    controller, container, root, routes,
    unmount(disposeTransport = false) {
      if (!mounted) return;
      mounted = false;
      if (disposeTransport) client.dispose();
      root.unmount();
      controller.stop();
      if (!disposeTransport) client.invalidate();
      container.remove();
      if (options.pageTitle !== undefined && document.title === options.pageTitle) document.title = previousTitle;
    },
  };
}

function MountedScreens({ mount, router }: {
  mount: ReturnType<typeof createMount>;
  router: ReturnType<typeof createHostNavigation>;
}) {
  const routeState = useSyncExternalStore(router.subscribe, router.snapshot);
  const state = useShellController(mount.controller);
  return <NavigationContext.Provider value={router.navigation}>
    <ShellScreens controller={mount.controller} state={state} routeState={routeState} />
  </NavigationContext.Provider>;
}

export function mountHaeryongScreens(element: HTMLElement, options: ScreensOptions): ScreensMount {
  const mount = createMount(element, options);
  const router = createHostNavigation(options, mount.container);
  mount.root.render(<MountedScreens mount={mount} router={router} />);
  return {
    navigate: router.navigation.navigate,
    unmount() { router.dispose(); mount.unmount(); },
  };
}

function ViewerSelection({ controller, options, logicalRoute }: {
  controller: ShellController; options: ViewerOptions; logicalRoute: string;
}) {
  const navigation = useNavigation();
  const { documentId, versionId, page, pageQuery = "", pageFragment = "" } = options;
  const [context] = useState(() => crypto.randomUUID());
  const [owner] = useState(() => JSON.stringify([controller.state.capabilities?.library_id, controller.state.session?.principal_id, controller.journalScopeId]));
  const [personal] = useState(() => readerPersonal(controller, owner));
  const [bootstrap, setBootstrap] = useState<RenderBootstrapView | null>(null);
  const [issue, setIssue] = useState<ClassifiedDeliveryError | null>(null);
  const [reload, setReload] = useState(0);
  const [notice, setNotice] = useState("");
  const [download, setDownload] = useState(false);

  useEffect(() => () => personal.dispose(), [personal]);

  useEffect(() => {
    let live = true;
    const authority = controller.captureDispatchAuthority();
    setIssue(null);
    const read = async () => {
      const detail = await controller.client.versionDetail(versionId);
      if (!live) return;
      controller.requireVerifiedDispatch(authority);
      if (detail.document_id !== documentId) throw new Error("문서와 버전이 일치하지 않습니다.");
      const result = await controller.client.renderBootstrap(versionId, page);
      if (!live) return;
      controller.requireVerifiedDispatch(authority);
      setBootstrap(result);
    };
    void read().catch(error => {
      if (live) setIssue(classifyDeliveryError(error, { operation: "reader_bootstrap", hosted: true }));
    });
    return () => { live = false; };
  }, [controller, documentId, versionId, page, reload]);

  if (!bootstrap) {
    return issue ? (
      <DeliveryErrorCard
        error={issue}
        contextPrefix="페이지를 열지 못했습니다"
        headingLevel={2}
        hosted={true}
        href={navigation.href}
        onNavigate={navigation.navigate}
        onRetry={() => setReload((n) => n + 1)}
        onReopen={() => setReload((n) => n + 1)}
        onReconnect={() => controller.prepareReconnect(issue.diagnostics.code)}
        onReload={() => location.reload()}
      />
    ) : <p role="status">결과를 확인하는 중…</p>;
  }
  const reason = controller.state.capabilities?.renderer_unavailable_reason ?? bootstrap.renderer_unavailable_reason;
  const file = bootstrap.selected_page ?? page;
  return <>
    {bootstrap.renderer_available && !reason && bootstrap.selected_page !== null
      ? <IsolatedViewer controller={controller} owner={owner} context={context} reload={0}
          documentId={documentId} versionId={versionId} logicalRoute={logicalRoute}
          initial={{ page: bootstrap.selected_page, query: pageQuery, fragment: pageFragment }}
          personal={personal} onLocation={() => undefined} onNotice={setNotice} />
      : <p role="status">{reason ? "렌더러를 사용할 수 없습니다: " + reason : "표시할 페이지가 없습니다."}</p>}
    {notice && <p role="status">{notice}</p>}
    {file && <button type="button" onClick={() => setDownload(true)}>원본 내려받기</button>}
    {file && download && <DownloadPanel controller={controller} versionId={versionId} filePath={file} />}
  </>;
}

function MountedViewer({ mount, options }: {
  mount: ReturnType<typeof createMount>; options: ViewerOptions;
}) {
  const { controller, routes } = mount;
  const state = useShellController(controller);
  if (state.phase !== "verified" || !state.session) return <p role="status">{state.notice}</p>;
  const { documentId, versionId } = options;
  return <ViewerSelection key={JSON.stringify([state.capabilities?.runtime_generation, state.session.principal_id, controller.authorityGeneration])}
    controller={controller} options={options} logicalRoute={routes.logicalRoute(documentId, versionId)} />;
}

export function mountHaeryongViewer(element: HTMLElement, options: ViewerOptions): ViewerMount {
  const id = new RegExp("^" + UUID + "$");
  if (!id.test(options.documentId) || !id.test(options.versionId)) throw new Error("Expected document and version IDs");
  const mount = createMount(element, options);
  const navigation = createViewerNavigation(options, mount.container);
  mount.root.render(
    <NavigationContext.Provider value={navigation}>
      <MountedViewer mount={mount} options={options} />
    </NavigationContext.Provider>,
  );
  return { unmount: () => mount.unmount(true) };
}
