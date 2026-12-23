import { useEffect } from "react";

/*
 * The number on the installed app's icon: what waits for the person, the
 * same count as beside Inbox. A push sets it while the app is closed
 * (swPush.ts); the open app sets it here.
 */

interface BadgeNavigator {
  setAppBadge?: (count: number) => Promise<void>;
  clearAppBadge?: () => Promise<void>;
}

/** Sets the icon's number, or clears it at 0. Does nothing where icons take none. */
export function setAppBadge(count: number): void {
  const nav = navigator as BadgeNavigator;
  const set = count > 0 ? nav.setAppBadge?.(count) : nav.clearAppBadge?.();
  set?.catch(() => {});
}

/**
 * Keeps the icon's number at `count`, once it is known. It is written again
 * when the app is shown or put away, since a push may have changed it since.
 */
export function useAppBadge(count: number | undefined): void {
  useEffect(() => {
    if (count === undefined) return;
    const put = () => setAppBadge(count);
    put();
    document.addEventListener("visibilitychange", put);
    return () => document.removeEventListener("visibilitychange", put);
  }, [count]);
}
