import { useEffect } from "react";
import { setAppBadge, useAppBadge } from "./appBadge.ts";
import { browserNotifications } from "./browserReach.ts";
import { syncPush } from "./pushDevice.ts";
import { parse, type Route } from "./route.ts";

export interface DeviceReachProps {
  /** How many things wait for the person: the number beside Inbox. */
  waiting: number;
  go: (to: Route) => void;
}

/**
 * How this device reaches the person outside the console: the number on the
 * app's icon, push notifications, and where a pressed one leads. Draws
 * nothing, and is read once the first screen is there, so Home does not wait
 * for it.
 */
export function DeviceReach({ waiting, go }: DeviceReachProps) {
  useAppBadge(waiting);
  // Signed out, the icon says nothing about whoever was here.
  useEffect(() => () => setAppBadge(0), []);
  // The server is told this device is still there, or that it now takes
  // pushes where only an open page showed notifications before.
  useEffect(() => {
    if (browserNotifications() === "on") syncPush().catch(() => {});
  }, []);
  // A pressed notification brings this page to the front and says where to go.
  useEffect(() => {
    const workers = navigator.serviceWorker;
    if (!workers) return;
    const hear = (event: MessageEvent) => {
      const said = event.data as { type?: unknown; url?: unknown } | null;
      if (said?.type !== "OPEN" || typeof said.url !== "string") return;
      const to = new URL(said.url, window.location.origin);
      if (to.origin === window.location.origin) go(parse(to.pathname, to.search));
    };
    workers.addEventListener("message", hear);
    return () => workers.removeEventListener("message", hear);
  }, [go]);
  return null;
}
