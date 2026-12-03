import {ActionPolicySettings} from "./screens/action-policy.tsx";
import {RetentionPolicySettings} from "./screens/retention-policy.tsx";
import {MaintenanceScreen} from "./screens/maintenance.tsx";
import { ProviderScreen } from "./screens/provider.tsx";
import { BackupScreen } from "./screens/backup.tsx";
import { SessionsScreen } from "./screens/sessions.tsx";
import {TrashScreen} from "./screens/trash.tsx";
import { VersionsScreen } from "./screens/versions.tsx";
import { readerRouteSelection } from "./screens/reader-navigation.ts";
// Trusted application shell: navigation, service indicator, route screens and
// the connection-state banner. Screens without an implementing owner render a
// truthful not-implemented placeholder; capability absence is never faked.
import { useEffect, useRef, useState } from "react";
import { NOTICE, ShellController } from "../client/controller.ts";
import type { ShellState } from "../client/controller.ts";
import { HomeScreen } from "./screens/home.tsx";
import { LibraryScreen } from "./screens/library.tsx";
import { ProjectsScreen, SourcesScreen, SourceSettings } from "./screens/sources.tsx";
import { StorageScreen } from "./screens/storage.tsx";
import { ReaderScreen } from "./screens/reader.tsx";
import { useNavigation } from "./router.tsx";
import type { RouteState, ScreenId } from "./router.tsx";
import { aiFeatureEnabled, primaryNavItems, settingsHubItems } from "./screens/viewer-visibility.ts";

const NAV_SECONDARY: { screen: ScreenId; path: string; label: string }[] = [
  { screen: "trash", path: "/trash", label: "휴지통" },
  { screen: "settings", path: "/settings", label: "설정" },
];

function NavLink({ screen, path, label, current }: { screen: ScreenId; path: string; label: string; current: boolean }) {
  const { href, navigate } = useNavigation();
  return (
    <a
      className="nav-link"
      href={href(path)}
      aria-current={current ? "page" : undefined}
      data-screen={screen}
      onClick={(event) => {
        event.preventDefault();
        navigate(path);
      }}
    >
      {label}
    </a>
  );
}

function Banner({ state, controller }: { state: ShellState; controller: ShellController }) {
  // Cleanup alerts render independently of the auth banner branches: a
  // surviving destination temp path must stay visible even while degraded
  // or incompatible, instead of being masked by the early returns.
  const cleanup = state.cleanupAlerts.length > 0 && (
    <div className="banner" data-tone="warning" role="alert" data-testid="cleanup-alerts">
      {state.cleanupAlerts.map((tempPath) => (
        <p key={tempPath} data-testid="cleanup-alert">
          {tempPath === ""
            ? "이전 내려받기 선택의 정리 여부를 확인할 수 없습니다. 임시 파일이 남아 있을 수 있으니 확인 후 직접 삭제할 수 있습니다."
            : `이전 내려받기 흐름이 화면을 벗어난 뒤 임시 파일 정리에 실패했습니다. 남아 있을 수 있는 경로: ${tempPath}`}
          {" "}창/연결을 닫으면 정리가 다시 시도됩니다.
          <button type="button" onClick={() => controller.dismissRuntimeCleanupAlert(tempPath)}>
            이 알림 닫기
          </button>
        </p>
      ))}
    </div>
  );
  let authBanner: React.ReactNode = null;
  if (state.phase === "degraded") {
    authBanner = (
      <div className="banner" data-tone="warning" role="alert">
        <p>{NOTICE.disconnected}</p>
        <button type="button" onClick={() => void controller.verify()}>
          다시 연결
        </button>
      </div>
    );
  } else if (state.phase === "incompatible") {
    authBanner = (
      <div className="banner" data-tone="danger" role="alert">
        <p>{state.notice}</p>
      </div>
    );
  }
  if (cleanup && authBanner) {
    return (
      <div>
        {cleanup}
        {authBanner}
      </div>
    );
  }
  return cleanup || authBanner;
}

function SettingsHubScreen({ controller }: { controller: ShellController }) {
  const { href, navigate } = useNavigation();
  const items = settingsHubItems(controller.state.capabilities?.features, controller.hostMode);
  return (
    <section className="panel" data-settings-hub aria-label="설정">
      <h1>설정</h1>
      <p className="hint">서재 백업, 저장 공간, 프로젝트 및 소스, 세션·보관 정책 및 AI 기능을 관리합니다.</p>
      <ul className="document-list">
        {items.map((item) => (
          <li key={item.path}>
            <div className="form-row settings-hub-row">
              <a
                className="action-link"
                href={href(item.path)}
                onClick={(event) => {
                  if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
                  event.preventDefault();
                  navigate(item.path);
                }}
              >
                {item.label}
              </a>
              {item.status !== undefined ? (
                <span className="hint" data-testid={item.path === "/settings/ai" ? "settings-ai-state" : undefined}>
                  현재 상태: {item.status}
                </span>
              ) : null}
            </div>
            <p className="hint">{item.description}</p>
          </li>
        ))}
      </ul>
      <div className="form-row">
        <button type="button" className="primary" onClick={() => navigate("/")}>홈으로</button>
      </div>
    </section>
  );
}

function MaintenanceDisabledScreen({ aiEnabled }: { aiEnabled: boolean }) {
  const { href, navigate } = useNavigation();
  return (
    <section className="panel" data-testid="maintenance-disabled" aria-label="정비 비활성화">
      <h1>정비</h1>
      <p>
        {aiEnabled
          ? "정비 스캔 기능을 사용할 수 없습니다."
          : "AI 기능이 꺼져 있어 정비 화면을 사용할 수 없습니다. AI 기능 설정에서 켜고 적용하면 데몬이 자동으로 제어 재시작됩니다."}
      </p>
      <div className="form-row">
        {!aiEnabled ? (
          <a
            className="action-link"
            href={href("/settings/ai")}
            onClick={(event) => {
              if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
              event.preventDefault();
              navigate("/settings/ai");
            }}
          >
            AI 기능 설정
          </a>
        ) : null}
        <button type="button" onClick={() => navigate("/")}>홈으로</button>
      </div>
    </section>
  );
}

/** Reader route binding: decodes the once-encoded page/query/fragment. */
function ReaderRoute({ controller, path, url }: { controller: ShellController; path: string; url: string }) {
  const parts = path.split("/");
  const documentId = parts[2] ?? "";
  const versionId = parts[4] ?? "";
  return (
    <ReaderScreen
      controller={controller}
      documentId={documentId}
      versionId={versionId}
      {...readerRouteSelection(new URL(url, location.origin))}
    />
  );
}

export function useShellController(controller: ShellController): ShellState {
  const [state, setState] = useState(controller.state);
  useEffect(() => controller.subscribe(setState), [controller]);
  useEffect(() => {
    controller.start();
    return () => controller.stop();
  }, [controller]);
  useEffect(() => {
    const onVisibility = () => {
      if (!document.hidden) void controller.recheck(true);
    };
    document.addEventListener("visibilitychange", onVisibility);
    return () => document.removeEventListener("visibilitychange", onVisibility);
  }, [controller]);

  return state;
}

export function ShellScreens({ controller, state, routeState, connect }: {
  controller: ShellController;
  routeState: RouteState;
  state: ShellState;
  connect?: (state: ShellState) => React.ReactNode;
}) {
  const { navigate } = useNavigation();
  // Initial identity can be absent during an outage. Its later verification
  // replaces the keyed screen, so keep the no-reconnect-probe policy here.
  const providerWasDisconnected = useRef(false);
  useEffect(() => {
    if (state.phase === "degraded") providerWasDisconnected.current = true;
  }, [state.phase]);
  const { route, url } = routeState;

  const connection = connect?.(state);
  if (connection != null) return <main className="shell-content">{connection}</main>;
  if (controller.hostMode && state.session === null && state.phase !== "incompatible") {
    return <main className="shell-content">
      <p role="status">{state.phase === "checking" ? NOTICE.checking : state.notice}</p>
      {state.phase !== "checking" && <button type="button" onClick={() => void controller.verify()}>다시 연결</button>}
    </main>;
  }

  const stateLabel =
    state.phase === "verified" ? "연결됨" : state.phase === "degraded" ? "연결 끊김" : "호환 불가";
  const screen = route?.screen ?? "home";
  const query = new URL(url || "/", location.origin).searchParams;
  const navPrimary = primaryNavItems(state.capabilities?.features);
  const scansEnabled = state.capabilities?.features.scans === true;
  const aiEnabled = aiFeatureEnabled(state.capabilities?.features);
  return (
    <div className="shell">
      <nav className="shell-sidebar" aria-label="주요 탐색">
        {navPrimary.map((item) => (
          <NavLink key={item.path} {...item} current={screen === item.screen} />
        ))}
        <p className="nav-group-label">보조</p>
        {NAV_SECONDARY.map((item) => (
          <NavLink key={item.path} {...item} current={screen === item.screen} />
        ))}
      </nav>
      <div className="shell-main">
        <header className="shell-header">
          <p className="shell-brand">Haeryong</p>
          <p className="service-indicator">
            <span className="muted-code">{location.origin}</span>
            <span className="service-state" data-state={state.phase}>
              {stateLabel}
            </span>
            {state.capabilities && (
              <span>
                서재 <span className="muted-code">{state.capabilities.library_id.slice(0, 8)}</span>
              </span>
            )}
          </p>
        </header>
        <Banner state={state} controller={controller} />
        <main className="shell-content" key={`${state.capabilities?.library_id ?? ""}:${state.session?.principal_id ?? ""}:${state.capabilities?.runtime_generation ?? ""}${controller.hostMode ? ":" + controller.authorityGeneration : ""}`}>
          {state.phase === "incompatible" ? (
            <section className="panel"><h1>연결 확인 필요</h1><p>{state.notice}</p></section>
          ) : route === null ? (
            <section className="panel">
              <h1>열 수 없는 주소</h1>
              <p className="placeholder-note">이 주소의 화면은 사용할 수 없습니다.</p>
              <div className="form-row">
                <button type="button" className="primary" onClick={() => navigate("/")}>
                  홈으로
                </button>
              </div>
            </section>
          ) : screen === "home" ? (
            <HomeScreen controller={controller} />
          ) : screen === "library" ? (
            <LibraryScreen controller={controller} url={url} />
          ) : screen === "trash" ? (<TrashScreen controller={controller}/>) : screen === "versions" ? (
            <VersionsScreen key={route.path + ":" + history.state?.haeryongReaderContext} controller={controller} documentId={route.path.split("/")[2]!} />
          ) : screen === "reader" && route.path ? (
            <ReaderRoute controller={controller} path={route.path} url={url} />
          ) : screen === "maintenance" || screen === "job" ? (
            scansEnabled ? (
              <MaintenanceScreen controller={controller} jobId={screen === "job" ? route.path.split("/")[3] : undefined} />
            ) : (
              <MaintenanceDisabledScreen aiEnabled={aiEnabled} />
            )
          ) : screen === "projects" || screen === "project" || (screen === "settings" && route.section === "projects" && !query.has("project")) ? (
            <ProjectsScreen controller={controller} />
          ) : screen === "sources" ? (
            <SourcesScreen key={route.path.split("/")[2]} controller={controller} projectId={route.path.split("/")[2]!} />
          ) : screen === "settings" && (!route.section || route.section === "general" || route.section === "connection" || route.section === "about") ? (
            <SettingsHubScreen controller={controller} />
          ) : screen === "settings" && route.section === "projects" ? (
            <SourceSettings key={query.get("project")} controller={controller} projectId={query.get("project")!} />
          ) : screen === "settings" && route.section === "maintenance" ? (<ActionPolicySettings key={query.get("project")??"library"} controller={controller} projectId={query.get("project")??undefined}/>
          ) : screen === "settings" && route.section === "retention" ? (<RetentionPolicySettings controller={controller}/>
          ) : screen === "settings" && route.section === "ai" ? (<ProviderScreen controller={controller} initialProbeAllowed={!providerWasDisconnected.current} />
          ) : screen === "settings" && route.section === "sessions" ? (
            <SessionsScreen controller={controller} />
          ) : screen === "settings" && route.section === "backup" ? (<BackupScreen controller={controller} />
) : screen === "settings" && route.section === "storage" ? (
            <StorageScreen controller={controller} />
          ) : (
            <SettingsHubScreen controller={controller} />
          )}
        </main>
      </div>
    </div>
  );
}
