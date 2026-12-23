import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { browserNotifications, pushDevice, shownByPage } from "./browserReach.ts";
import { DeviceReach } from "./DeviceReach.tsx";
import { stubFetch } from "./dom.ts";
import { PersonalPreferences } from "./PersonalPreferences.tsx";
import { leavePush, stopPush, syncPush } from "./pushDevice.ts";
import type { Route } from "./route.ts";

const copy = defaultCopy.personalPreferences;
const CHOICE = "humagen:browser-notifications";
/** A P-256 public key's shape: 65 bytes from 4. */
const bytes = Uint8Array.from({ length: 65 }, (_, i) => (i === 0 ? 4 : i + 190));
const KEY = btoa(String.fromCharCode(...bytes))
  .replaceAll("+", "-")
  .replaceAll("/", "_")
  .replace(/=+$/, "");

let net: ReturnType<typeof stubFetch> | undefined;
const undo: (() => void)[] = [];
afterEach(() => {
  cleanup();
  net?.restore();
  net = undefined;
  for (const put of undo.splice(0)) put();
  localStorage.clear();
});

/** Puts `value` at `on[name]` until the test ends. */
function put(on: object, name: string, value: unknown) {
  const was = Object.getOwnPropertyDescriptor(on, name);
  Object.defineProperty(on, name, { configurable: true, writable: true, value });
  undo.push(() => {
    if (was) Object.defineProperty(on, name, was);
    else delete (on as Record<string, unknown>)[name];
  });
}

/** A worker that shows pushes, or one from before they existed, which never answers. */
class Worker extends EventTarget {
  state: string;
  shows: boolean;
  told: string[] = [];
  onSkip = () => {};
  constructor(shows: boolean, state = "activated") {
    super();
    this.shows = shows;
    this.state = state;
  }
  postMessage(message: { type: string }, ports: MessagePort[] = []) {
    this.told.push(message.type);
    if (message.type === "SHOWS_PUSH" && this.shows) ports[0]?.postMessage(true);
    if (message.type === "SKIP_WAITING") this.onSkip();
  }
  move(state: string) {
    this.state = state;
    this.dispatchEvent(new Event("statechange"));
  }
}

/** A browser that takes pushes: its permission, its worker and its one subscription. */
function browser(
  over: {
    permission?: NotificationPermission;
    answer?: NotificationPermission;
    active?: Worker;
    waiting?: Worker;
    userAgent?: string;
  } = {},
) {
  const did = { subscribed: 0, unsubscribed: 0, asked: 0 };
  type Sub = {
    endpoint: string;
    options: { applicationServerKey: ArrayBuffer };
    toJSON: () => unknown;
    unsubscribe: () => Promise<boolean>;
  };
  const held: { sub: Sub | null } = { sub: null };
  const subscribe = async (options: { applicationServerKey: Uint8Array<ArrayBuffer> }) => {
    did.subscribed++;
    const endpoint = `https://web.push.apple.com/device-${did.subscribed}`;
    held.sub = {
      endpoint,
      options: { applicationServerKey: options.applicationServerKey.slice().buffer },
      toJSON: () => ({ endpoint, expirationTime: null, keys: { p256dh: "p", auth: "a" } }),
      unsubscribe: async () => {
        did.unsubscribed++;
        held.sub = null;
        return true;
      },
    };
    return held.sub;
  };
  const registration = {
    active: over.active ?? new Worker(true),
    waiting: over.waiting ?? null,
    installing: null,
    update: async () => {},
    pushManager: { getSubscription: async () => held.sub, subscribe },
  };
  const container = Object.assign(new EventTarget(), {
    ready: Promise.resolve(registration),
    getRegistration: async () => registration,
  });
  put(navigator, "serviceWorker", container);
  put(window, "PushManager", class {});
  if (over.userAgent) put(navigator, "userAgent", over.userAgent);
  const permission = { is: over.permission ?? "default" };
  put(globalThis, "Notification", {
    get permission() {
      return permission.is;
    },
    requestPermission: async () => {
      did.asked++;
      permission.is = over.answer ?? "granted";
      return permission.is;
    },
  });
  return { did, held, registration, container };
}

/** The platform's side: whether it pushes, and what it answers a device. */
function platform(over: Record<string, (body?: unknown) => unknown> = {}) {
  net = stubFetch({
    "GET /api/v1/me": () => ({
      principal: { kind: "user", subject: "ada", tenant: "acme", roles: ["member"] },
      permissions: ["runs:read"],
    }),
    "GET /api/v1/preferences": () => ({
      display_name: "Ada",
      theme: "system",
      accent: "purple",
      has_photo: false,
      photo_version: 0,
      pinned: [],
      muted: [],
      timezone_set: true,
    }),
    "GET /api/v1/me/push": () => ({ available: true, public_key: KEY }),
    "PUT /api/v1/me/push/devices": () => ({ id: "device-id" }),
    "DELETE /api/v1/me/push/devices/device-id": () => undefined,
    ...over,
  });
  return net;
}
const calls = (method: string) => (net?.seen ?? []).filter((r) => r.method === method);

async function toggle() {
  render(<PersonalPreferences section="notifications" />);
  return screen.findByRole("switch", { name: copy.browser });
}
const is = (el: HTMLElement, on: boolean) =>
  waitFor(() => {
    assert.equal(el.getAttribute("aria-checked"), String(on));
    assert.equal((el as HTMLButtonElement).disabled, false);
  });

test("turned on, the browser asks, the device is registered, and off again both forget it", async () => {
  const { did, held } = browser();
  platform();
  const button = await toggle();
  assert.ok(screen.getByText(copy.browserHint));
  fireEvent.click(button);
  await is(button, true);
  assert.equal(did.asked, 1);
  assert.deepEqual(calls("PUT")[0]?.body, {
    endpoint: "https://web.push.apple.com/device-1",
    keys: { p256dh: "p", auth: "a" },
  });
  assert.deepEqual(new Uint8Array(held.sub?.options.applicationServerKey ?? []), bytes);
  assert.ok(screen.getByText(copy.browserPushed));
  assert.equal(pushDevice(), "device-id");
  // The page shows none itself now: each would come twice.
  assert.equal(shownByPage(), false);
  fireEvent.click(button);
  await is(button, false);
  assert.equal(calls("DELETE").length, 1);
  assert.equal(held.sub, null);
  assert.equal(pushDevice(), null);
  assert.equal(browserNotifications(), "off");
});

test("where the platform sends none, a computer's open page shows them and a phone says it cannot", async () => {
  browser();
  platform({ "GET /api/v1/me/push": () => ({ available: false }) });
  const button = await toggle();
  fireEvent.click(button);
  await is(button, true);
  assert.ok(screen.getByText(copy.browserOpenOnly));
  assert.equal(shownByPage(), true);
  cleanup();
  localStorage.clear();

  browser({ userAgent: "Mozilla/5.0 (Linux; Android 16) Chrome/143 Mobile" });
  const phone = await toggle();
  fireEvent.click(phone);
  await waitFor(() => assert.ok(screen.getByText(copy.browserNotHere)));
  await is(phone, false);
  assert.equal(localStorage.getItem(CHOICE), null);
});

test("a phone its push service refuses is left off and says so", async () => {
  const { held } = browser({
    userAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 26_2 like Mac OS X) Safari/604.1",
  });
  platform({
    "PUT /api/v1/me/push/devices": () => {
      throw new Error("refused");
    },
  });
  const button = await toggle();
  fireEvent.click(button);
  await waitFor(() => assert.ok(screen.getByText(copy.browserFailed)));
  await is(button, false);
  assert.equal(pushDevice(), null);
  // The next try starts from the address the browser holds.
  assert.ok(held.sub);
});

test("a person who refuses the browser's question is asked nothing more", async () => {
  const { did } = browser({ answer: "denied" });
  platform();
  const button = await toggle();
  fireEvent.click(button);
  await waitFor(() => assert.ok(screen.getByText(copy.browserBlocked)));
  assert.equal(did.subscribed, 0);
  assert.equal(calls("PUT").length, 0);
});

test("Safari on an iPhone says to add the app to the Home Screen first", async () => {
  put(globalThis, "Notification", undefined);
  put(
    navigator,
    "userAgent",
    "Mozilla/5.0 (iPhone; CPU iPhone OS 26_2 like Mac OS X) Safari/604.1",
  );
  platform();
  const button = await toggle();
  assert.ok(screen.getByText(copy.browserHomeScreen));
  assert.equal((button as HTMLButtonElement).disabled, true);
});

test("each load says the device is still there, and subscribes again when the server's key changed", async () => {
  const { did, held } = browser({ permission: "granted" });
  platform();
  assert.equal(await syncPush(), false, "nothing is done for a person who did not turn them on");
  assert.equal(net?.seen.length, 0);
  localStorage.setItem(CHOICE, "on");
  assert.equal(await syncPush(), true);
  assert.equal(await syncPush(), true);
  assert.equal(did.subscribed, 1);
  assert.equal(calls("PUT").length, 2);
  // Another key: the old address takes nothing signed with it.
  net?.restore();
  const other = bytes.slice();
  other[64] = 1;
  platform({
    "GET /api/v1/me/push": () => ({
      available: true,
      public_key: btoa(String.fromCharCode(...other)),
    }),
  });
  assert.equal(await syncPush(), true);
  assert.equal(did.unsubscribed, 1);
  assert.equal(did.subscribed, 2);
  // No longer for them: the browser's address goes too.
  net?.restore();
  platform({ "GET /api/v1/me/push": () => ({ available: false }) });
  assert.equal(await syncPush(), false);
  assert.equal(held.sub, null);
  assert.equal(pushDevice(), null);
});

test("an older worker, which would show nothing, gives way to the new one before the device is registered", async () => {
  const waiting = new Worker(true, "installed");
  waiting.onSkip = () => {
    waiting.move("activating");
    waiting.move("activated");
  };
  const active = new Worker(false);
  browser({ permission: "granted", active, waiting });
  platform();
  localStorage.setItem(CHOICE, "on");
  assert.equal(await syncPush(), true);
  assert.deepEqual(active.told, ["SHOWS_PUSH"]);
  assert.deepEqual(waiting.told, ["SKIP_WAITING", "SHOWS_PUSH"]);
  cleanup();
  // With no newer one, nothing is registered: a push would show nothing.
  const old = browser({ permission: "granted", active: new Worker(false) });
  net?.seen.splice(0);
  await assert.rejects(syncPush());
  assert.equal(old.did.subscribed, 0);
  assert.equal(calls("PUT").length, 0);
});

test("turning off holds when either side forgets the device, and signing out never waits on it", async () => {
  const { held } = browser({ permission: "granted" });
  platform({
    "DELETE /api/v1/me/push/devices/device-id": () => {
      throw new Error("offline");
    },
  });
  localStorage.setItem(CHOICE, "on");
  await syncPush();
  await stopPush();
  assert.equal(held.sub, null);
  await syncPush();
  const sub = held.sub as { unsubscribe: () => Promise<boolean> } | null;
  assert.ok(sub);
  sub.unsubscribe = () => Promise.reject(new Error("no"));
  await assert.rejects(stopPush());
  assert.equal(pushDevice(), "device-id", "still on, and it says so");
  await leavePush();
});

test("the icon carries what waits, again when the app is shown, and nothing once signed out", async () => {
  browser();
  const put1: number[] = [];
  put(navigator, "setAppBadge", async (n: number) => void put1.push(n));
  put(navigator, "clearAppBadge", async () => void put1.push(0));
  const { rerender, unmount } = render(<DeviceReach waiting={3} go={() => {}} />);
  rerender(<DeviceReach waiting={0} go={() => {}} />);
  rerender(<DeviceReach waiting={2} go={() => {}} />);
  // A push counted 4 while the app was away; what waits now is what it shows.
  document.dispatchEvent(new Event("visibilitychange"));
  assert.deepEqual(put1, [3, 0, 2, 2]);
  unmount();
  assert.equal(put1.at(-1), 0);
});

test("a pressed notification goes to its page inside the open console, and nowhere else", async () => {
  const { container } = browser();
  const went: Route[] = [];
  render(<DeviceReach waiting={0} go={(to) => went.push(to)} />);
  const say = (data: unknown) =>
    act(() => {
      container.dispatchEvent(new MessageEvent("message", { data }));
    });
  say({ type: "OPEN", url: "/alerts/updates?message=m1" });
  say({ type: "OPEN", url: "https://elsewhere.example.test/x" });
  say({ type: "OTHER", url: "/library" });
  say(null);
  assert.deepEqual(went, [{ page: "alerts", tab: "updates", message: "m1" }]);
});
