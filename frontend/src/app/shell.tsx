import { useEffect } from "react";
import type { ShellController } from "../client/controller.ts";
import { ConnectScreen } from "./connect.tsx";
import { useShellRoute } from "./router.tsx";
import { connectionDestination } from "./routes.ts";
import { ShellScreens, useShellController } from "./shell-screens.tsx";
import "./theme.css";

export function App({ controller }: { controller: ShellController }) {
  const routeState = useShellRoute();
  const state = useShellController(controller);
  const { url } = routeState;
  useEffect(() => {
    const destination = connectionDestination(state.phase, url);
    if (destination !== null) {
      history.replaceState({ ...history.state, haeryongReaderContext: crypto.randomUUID() }, "", destination);
      window.dispatchEvent(new PopStateEvent("popstate"));
    }
  }, [state.phase, url]);
  return <ShellScreens controller={controller} state={state} routeState={routeState}
    connect={state => {
      // An initialized Companion can start without a daemon or an attached session.
      const nativeBootUnavailable = controller.nativeSessionAvailable && state.phase === "degraded"
        && state.session === null && state.capabilities === null;
      const explicit = routeState.route?.screen === "connect" && state.phase !== "incompatible";
      return explicit || state.phase === "unauthenticated" || state.phase === "checking" || nativeBootUnavailable
        ? <ConnectScreen controller={controller} state={state} /> : null;
    }}
  />;
}
