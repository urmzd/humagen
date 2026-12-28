import { defaultCopy } from "@humagen/components";
import { useEffect, useRef } from "react";
import type { NativeNotification } from "../../../packages/client/src/generated/types.ts";
import { api, type Preferences } from "./api.ts";
import type { PrefsRead } from "./preferences.ts";

/*
 * How the browser reaches a person (RFC 0019): its own notifications, which
 * they turn on in Notifications, kept on this device and pushed to it where
 * that is possible (pushDevice.ts), and their time zone,
 * saved once the first time they sign in.
 */

const KEY = "humagen:browser-notifications";
export const PUSH_KEY = "humagen:push-device";

/**
 * This device's ID at the server while it is sent push notifications
 * (pushDevice.ts). The page then shows none itself: each would come twice.
 */
export function pushDevice(): string | null {
  try {
    return localStorage.getItem(PUSH_KEY);
  } catch {
    return null;
  }
}

/** Whether this browser shows Humagen's notifications, may not, or cannot. */
export type BrowserNotifications = "on" | "off" | "blocked" | "unsupported";

export function browserNotifications(): BrowserNotifications {
  if (typeof Notification === "undefined") return "unsupported";
  if (Notification.permission === "denied") return "blocked";
  let chosen = false;
  try {
    chosen = localStorage.getItem(KEY) === "on";
  } catch {}
  return chosen && Notification.permission === "granted" ? "on" : "off";
}

/** Whether an open page is what shows them here: they are on, and no push brings them. */
export const shownByPage = (): boolean => browserNotifications() === "on" && !pushDevice();

/** Turn them on, asking the browser first, or off. Resolves to how they stand after. */
export async function setBrowserNotifications(on: boolean): Promise<BrowserNotifications> {
  try {
    if (!on) localStorage.removeItem(KEY);
    else if (
      Notification.permission === "granted" ||
      (await Notification.requestPermission()) === "granted"
    )
      localStorage.setItem(KEY, "on");
  } catch {}
  return browserNotifications();
}

/**
 * What a notification says of one update, as a pushed one does (pushText in
 * internal/platform/push_notifications.go): its kind alone unless the person
 * asked for details, since whoever is near reads the screen.
 */
function notificationText(item: NativeNotification["items"][number], details: boolean): string {
  if (details) return item.subject;
  const copy = defaultCopy.pushNotifications;
  const kinds: Record<string, string> = copy.kinds;
  // The workspace's own words may name the product, as the server's do.
  return (kinds[item.kind] ?? copy.other).replaceAll("{name}", defaultCopy.product);
}

/**
 * Shows each delivery that arrives while Humagen is in the background, when
 * the person turned browser notifications on and no push brings them: what kind of update it is,
 * its subject once they asked for details, or how many a digest holds. What was waiting when the console opened is not shown again.
 */
export function useBrowserNotifications(
  rows: NativeNotification[],
  loading: boolean,
  title: string,
  details: boolean,
  onOpen: (row: NativeNotification) => void,
): void {
  const seen = useRef<Set<string> | null>(null);
  const open = useRef(onOpen);
  open.current = onOpen;
  useEffect(() => {
    if (loading) return;
    const known = seen.current;
    seen.current = new Set(rows.map((row) => row.id));
    const fresh = known ? rows.filter((row) => !known.has(row.id)) : [];
    const away = document.visibilityState === "hidden" || !document.hasFocus();
    if (!fresh.length || !away || !shownByPage()) return;
    for (const row of fresh) {
      const one = row.items.length === 1 ? row.items[0] : undefined;
      try {
        const shown = new Notification(title, {
          body: one
            ? notificationText(one, details)
            : defaultCopy.personalPreferences.browserUpdates(row.items.length),
          tag: row.id,
        });
        shown.onclick = () => {
          window.focus();
          open.current(row);
          shown.close();
        };
      } catch {
        // A phone's browser shows them only from a service worker: by push, or not at all.
      }
    }
  }, [rows, loading, title, details]);
}

/** The zone this browser reports, such as America/Vancouver, or none. */
function browserZone(): string | undefined {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || undefined;
  } catch {
    return undefined;
  }
}

/**
 * Saves the browser's zone as the person's, once: while they have set none
 * (`timezone_set`), the first time their saved preferences are read. A zone
 * they chose is never replaced; the server keeps that rule too.
 */
export function useBrowserZone(
  prefs: Preferences,
  read: PrefsRead,
  onSaved: (next: Preferences) => void,
): void {
  // biome-ignore lint/correctness/useExhaustiveDependencies: once, when the saved preferences are in
  useEffect(() => {
    const zone = browserZone();
    if (read !== "read" || prefs.timezone_set || !zone) return;
    api
      .savePreferences({
        display_name: prefs.display_name,
        theme: prefs.theme,
        accent: prefs.accent,
        browser_timezone: zone,
      })
      .then(onSaved, () => {});
  }, [read]);
}
