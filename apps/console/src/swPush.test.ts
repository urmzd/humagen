import assert from "node:assert/strict";
import { test } from "node:test";
import {
  inside,
  openPush,
  type PageLike,
  type PushScope,
  readPush,
  renewPush,
  type SubscriptionLike,
  showPush,
} from "./swPush.ts";

const APPLE = "https://web.push.apple.com/abc";
const GOOGLE = "https://fcm.googleapis.com/fcm/send/abc";
const origin = "https://humagen.example.test";

/** A worker's scope over open pages and a subscription, which keeps what was done. */
function worker(over: { pages?: Partial<PageLike>[]; endpoint?: string; badge?: false } = {}) {
  const did = {
    shown: [] as { title: string; options: NotificationOptions }[],
    badges: [] as number[],
    opened: [] as string[],
    told: [] as unknown[],
    focused: 0,
    subscribed: [] as unknown[],
    sent: [] as { url: string; init?: RequestInit }[],
  };
  const sub = (endpoint: string): SubscriptionLike => ({
    endpoint,
    toJSON: () => ({ endpoint, expirationTime: null, keys: { p256dh: "p", auth: "a" } }),
  });
  const scope: PushScope = {
    location: { origin, host: "humagen.example.test" },
    navigator:
      over.badge === false
        ? {}
        : {
            setAppBadge: async (n) => void did.badges.push(n),
            clearAppBadge: async () => void did.badges.push(0),
          },
    clients: {
      matchAll: async () =>
        (over.pages ?? []).map((page) => ({
          url: `${origin}/`,
          focused: false,
          visibilityState: "hidden",
          focus: async () => void did.focused++,
          postMessage: (m) => void did.told.push(m),
          ...page,
        })),
      openWindow: async (url) => void did.opened.push(url),
    },
    registration: {
      showNotification: async (title, options) => void did.shown.push({ title, options }),
      pushManager: {
        getSubscription: async () => (over.endpoint ? sub(over.endpoint) : null),
        subscribe: async (options) => {
          did.subscribed.push(options);
          return sub(GOOGLE);
        },
      },
    },
    fetch: async (url, init) => {
      did.sent.push({ url: String(url), init });
      return new Response("{}");
    },
  };
  return { scope, did };
}

const message = (over = {}) =>
  JSON.stringify({
    id: "ntf-1",
    title: "Humagen",
    body: "The nightly report failed",
    url: "/alerts/updates?message=m1",
    badge: 3,
    ...over,
  });

test("a push is shown, counted on the icon, and replaces itself when it comes twice", async () => {
  const { scope, did } = worker({ endpoint: APPLE });
  await showPush(scope, message());
  assert.equal(did.shown.length, 1);
  assert.equal(did.shown[0]?.title, "Humagen");
  assert.equal(did.shown[0]?.options.body, "The nightly report failed");
  assert.equal(did.shown[0]?.options.tag, "ntf-1");
  assert.deepEqual(did.shown[0]?.options.data, { url: "/alerts/updates?message=m1" });
  assert.deepEqual(did.badges, [3]);
});

test("nothing waiting clears the icon, and a message that says no number leaves it", async () => {
  const { scope, did } = worker();
  await showPush(scope, message({ badge: 0 }));
  await showPush(scope, message({ badge: undefined }));
  assert.deepEqual(did.badges, [0]);
  const plain = worker({ badge: false });
  await showPush(plain.scope, message());
  assert.equal(plain.did.shown.length, 1);
});

test("a push nobody can read still shows something", async () => {
  for (const text of [undefined, "", "not json", "null", "[]", '{"title":7}']) {
    const { scope, did } = worker({ endpoint: APPLE });
    await showPush(scope, text);
    assert.equal(did.shown.length, 1, String(text));
    assert.equal(did.shown[0]?.title, "humagen.example.test");
  }
  assert.equal(readPush('{"badge":-4}', "h").badge, -1);
});

test("someone looking at the console is not told twice, except where every push must show", async () => {
  const looking = [{ focused: true, visibilityState: "visible" }];
  const google = worker({ pages: looking, endpoint: GOOGLE });
  await showPush(google.scope, message());
  assert.equal(google.did.shown.length, 0);
  assert.deepEqual(google.did.badges, [3], "the icon is still counted");
  // Safari ends the permission after pushes that show nothing.
  const apple = worker({ pages: looking, endpoint: APPLE });
  await showPush(apple.scope, message());
  assert.equal(apple.did.shown.length, 1);
  // So does an address that cannot be read.
  const unknown = worker({ pages: looking });
  await showPush(unknown.scope, message());
  assert.equal(unknown.did.shown.length, 1);
  // A page behind another window is not being looked at.
  const behind = worker({ pages: [{ visibilityState: "visible" }], endpoint: GOOGLE });
  await showPush(behind.scope, message());
  assert.equal(behind.did.shown.length, 1);
  // The one that says they are on answers a press on the page.
  const first = worker({ pages: looking, endpoint: GOOGLE });
  await showPush(first.scope, message({ id: "on" }));
  assert.equal(first.did.shown.length, 1);
});

test("a press brings the open console to the front and says where to go", async () => {
  const { scope, did } = worker({ pages: [{}, { visibilityState: "visible" }] });
  await openPush(scope, { url: "/alerts/updates?message=m1" });
  assert.equal(did.focused, 1);
  assert.deepEqual(did.told, [{ type: "OPEN", url: "/alerts/updates?message=m1" }]);
  assert.deepEqual(did.opened, []);
});

test("a press opens the console when none is open, or the open one went away", async () => {
  const none = worker();
  await openPush(none.scope, { url: "/alerts/updates" });
  assert.deepEqual(none.did.opened, ["/alerts/updates"]);
  const gone = worker({ pages: [{ focus: () => Promise.reject(new Error("closed")) }] });
  await openPush(gone.scope, { url: "/alerts/updates" });
  assert.deepEqual(gone.did.opened, ["/alerts/updates"]);
});

test("a press never leaves the console", async () => {
  for (const url of [
    "https://elsewhere.example.test/x",
    "//elsewhere.example.test",
    "javascript:alert(1)",
    7,
    undefined,
  ])
    assert.equal(inside(url, origin), "/", String(url));
  assert.equal(inside("/a?b=c#d", origin), "/a?b=c#d");
  const { scope, did } = worker();
  await openPush(scope, null);
  assert.deepEqual(did.opened, ["/"]);
});

test("a device whose address the browser replaced is registered again", async () => {
  const { scope, did } = worker();
  const applicationServerKey = new Uint8Array([4, 1]).buffer;
  await renewPush(scope, {
    oldSubscription: { endpoint: APPLE, options: { applicationServerKey }, toJSON: () => ({}) },
  });
  assert.deepEqual(did.subscribed, [{ userVisibleOnly: true, applicationServerKey }]);
  assert.equal(did.sent[0]?.url, "/api/v1/me/push/devices");
  assert.equal(did.sent[0]?.init?.method, "PUT");
  assert.deepEqual(JSON.parse(String(did.sent[0]?.init?.body)), {
    endpoint: GOOGLE,
    keys: { p256dh: "p", auth: "a" },
  });
  // Turned off: there is nothing to register.
  const off = worker();
  await renewPush(off.scope, {});
  assert.equal(off.did.sent.length, 0);
});
