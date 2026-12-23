/**
 * What the service worker does with a push notification: shows it, counts it
 * on the app's icon, and opens what it is about. Pure but for the scope it is
 * given, so the tests drive it without a worker. Only sw.ts loads it: a file
 * the console shared would be built as a module the worker cannot import.
 */

/** What the server sends (internal/platform/push_notifications.go). */
export interface PushMessage {
  id: string;
  title: string;
  body: string;
  url: string;
  badge: number;
}

/** The part of a window client this file uses. */
export interface PageLike {
  url: string;
  focused: boolean;
  visibilityState: string;
  focus(): Promise<unknown>;
  postMessage(message: unknown): void;
}

/** The part of a push subscription this file uses. */
export interface SubscriptionLike {
  endpoint: string;
  options?: { userVisibleOnly?: boolean; applicationServerKey?: ArrayBuffer | null };
  toJSON(): unknown;
}

/** The part of the worker's scope this file uses. */
export interface PushScope {
  location: { origin: string; host: string };
  navigator: {
    setAppBadge?: (count: number) => Promise<void>;
    clearAppBadge?: () => Promise<void>;
  };
  clients: {
    matchAll(options: { type: "window"; includeUncontrolled: boolean }): Promise<PageLike[]>;
    openWindow(url: string): Promise<unknown>;
  };
  registration: {
    showNotification(title: string, options: NotificationOptions): Promise<void>;
    pushManager: {
      getSubscription(): Promise<SubscriptionLike | null>;
      subscribe(options: {
        userVisibleOnly: boolean;
        applicationServerKey: ArrayBuffer;
      }): Promise<SubscriptionLike>;
    };
  };
  fetch: typeof fetch;
}

/** A push's message. One that cannot be read still says something came: every push must show. */
export function readPush(text: string | undefined, host: string): PushMessage {
  let said: Partial<PushMessage> = {};
  try {
    const parsed: unknown = JSON.parse(text ?? "");
    if (parsed && typeof parsed === "object") said = parsed as Partial<PushMessage>;
  } catch {}
  return {
    id: typeof said.id === "string" ? said.id : "",
    title: typeof said.title === "string" && said.title ? said.title : host,
    body: typeof said.body === "string" ? said.body : "",
    url: typeof said.url === "string" ? said.url : "/",
    badge: typeof said.badge === "number" && said.badge >= 0 ? Math.floor(said.badge) : -1,
  };
}

/** Where a notification leads: a page of this console, whatever it says. */
export function inside(url: unknown, origin: string): string {
  try {
    const to = new URL(typeof url === "string" ? url : "/", origin);
    if (to.origin === origin) return `${to.pathname}${to.search}${to.hash}`;
  } catch {}
  return "/";
}

/** Safari ends a site's permission after a few pushes that showed nothing, a page in front or not. */
const alwaysShows = (endpoint: string | undefined): boolean => {
  try {
    return /(^|\.)push\.apple\.com$/.test(new URL(endpoint ?? "").hostname);
  } catch {
    return true;
  }
};

const pages = (scope: PushScope) =>
  scope.clients.matchAll({ type: "window", includeUncontrolled: true });

/**
 * Shows a push. A person looking at the console already sees the update
 * there, so nothing more is shown where the browser allows that.
 */
export async function showPush(scope: PushScope, text: string | undefined): Promise<void> {
  const message = readPush(text, scope.location.host);
  const count = async () => {
    try {
      if (message.badge > 0) await scope.navigator.setAppBadge?.(message.badge);
      else if (message.badge === 0) await scope.navigator.clearAppBadge?.();
    } catch {
      // An icon that takes no badge, such as a tab's.
    }
  };
  const show = async () => {
    // The one that says they are on is the proof they are, so it always shows.
    if (message.id !== "on") {
      const open = await pages(scope).catch(() => []);
      if (open.some((page) => page.focused && page.visibilityState === "visible")) {
        const held = await scope.registration.pushManager.getSubscription().catch(() => null);
        if (!alwaysShows(held?.endpoint)) return;
      }
    }
    await scope.registration.showNotification(message.title, {
      body: message.body,
      tag: message.id || undefined,
      icon: "/icon-192.png",
      data: { url: inside(message.url, scope.location.origin) },
    });
  };
  await Promise.all([show(), count()]);
}

/**
 * Opens what a notification is about. A console that is open is brought to
 * the front and goes there itself, which keeps what the person was writing.
 */
export async function openPush(scope: PushScope, data: unknown): Promise<void> {
  const url = inside((data as { url?: unknown } | null)?.url, scope.location.origin);
  const open = await pages(scope).catch(() => []);
  const page = open.find((p) => p.visibilityState === "visible") ?? open[0];
  if (page) {
    try {
      await page.focus();
      page.postMessage({ type: "OPEN", url });
      return;
    } catch {
      // It closed meanwhile, or may not be focused: a new one opens.
    }
  }
  await scope.clients.openWindow(url);
}

/**
 * The browser replaced this device's address: the server is told the new
 * one, as the console would the next time it opens (pushDevice.ts).
 */
export async function renewPush(
  scope: PushScope,
  change: { oldSubscription?: SubscriptionLike | null; newSubscription?: SubscriptionLike | null },
): Promise<void> {
  const key = change.oldSubscription?.options?.applicationServerKey;
  const next =
    change.newSubscription ??
    (await scope.registration.pushManager.getSubscription()) ??
    (key
      ? await scope.registration.pushManager.subscribe({
          userVisibleOnly: true,
          applicationServerKey: key,
        })
      : null);
  if (!next) return;
  const { endpoint, keys } = next.toJSON() as { endpoint: string; keys: unknown };
  await scope.fetch("/api/v1/me/push/devices", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ endpoint, keys }),
  });
}
