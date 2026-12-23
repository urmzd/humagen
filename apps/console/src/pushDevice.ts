import { api } from "./api.ts";
import { browserNotifications, PUSH_KEY, pushDevice } from "./browserReach.ts";
import { within } from "./timeout.ts";
import { isIOS, type WindowLike } from "./viewport.ts";

/*
 * Push notifications on this device: what the browser subscribes to, and the
 * server keeping its address. Read on demand, by a person who turned
 * notifications on. What a push shows is the service worker's (swPush.ts).
 */

/** How long the worker may take to be ready, or to say what it can do. */
const WORKER_MS = 10_000;
const ANSWER_MS = 1_000;
/** How long signing out waits for this device to be forgotten. */
const LEAVE_MS = 3_000;

/** Remembers this device's ID at the server, or that it has none. */
function keepPush(id: string | null): void {
  try {
    if (id) localStorage.setItem(PUSH_KEY, id);
    else localStorage.removeItem(PUSH_KEY);
  } catch {}
}

/** Whether a page can show a notification by itself. A phone's browser leaves that to a service worker. */
export const pageShows = (): boolean =>
  !isIOS(window as unknown as WindowLike) && !/Android/.test(navigator.userAgent);

/** One change at a time: turning them off waits for turning them on. */
let turn: Promise<unknown> = Promise.resolve();
function inTurn<T>(work: () => Promise<T>): Promise<T> {
  const next = turn.then(work, work);
  turn = next.catch(() => {});
  return next;
}

/** The key as the browser takes it. */
export function keyBytes(key: string): Uint8Array<ArrayBuffer> {
  const text = atob(key.replaceAll("-", "+").replaceAll("_", "/"));
  const out = new Uint8Array(text.length);
  for (let i = 0; i < text.length; i++) out[i] = text.charCodeAt(i);
  return out;
}

/** Whether a subscription was made with a key. One that does not say is taken to be. */
function madeWith(sub: PushSubscription, key: Uint8Array): boolean {
  const own = sub.options?.applicationServerKey;
  if (!own) return true;
  const bytes = new Uint8Array(own);
  return bytes.length === key.length && bytes.every((b, i) => b === key[i]);
}

/** Whether a worker shows pushes: one from before they existed never answers. */
function shows(worker: ServiceWorker | null): Promise<boolean> {
  if (!worker) return Promise.resolve(false);
  return new Promise((resolve) => {
    const { port1, port2 } = new MessageChannel();
    const done = (answer: boolean) => {
      clearTimeout(timer);
      port1.close();
      resolve(answer);
    };
    const timer = setTimeout(() => done(false), ANSWER_MS);
    port1.onmessage = () => done(true);
    worker.postMessage({ type: "SHOWS_PUSH" }, [port2]);
  });
}

function reaches(worker: ServiceWorker, states: ServiceWorkerState[]): Promise<void> {
  return new Promise((resolve, reject) => {
    const look = () => {
      if (states.includes(worker.state)) resolve();
      else if (worker.state === "redundant") reject(new Error("the worker was replaced"));
      else return;
      worker.removeEventListener("statechange", look);
    };
    worker.addEventListener("statechange", look);
    look();
  });
}

/**
 * The registration, once the worker in control shows pushes. A console opened
 * right after an update still has the older one, and a push it shows nothing
 * for counts against the site; the new one takes over first, and the page
 * loads again at a safe moment as after any update (pwa.ts).
 */
async function workerThatShows(): Promise<ServiceWorkerRegistration> {
  const reg = await within(navigator.serviceWorker.ready, WORKER_MS);
  if (await shows(reg.active)) return reg;
  await reg.update().catch(() => {});
  const next = reg.waiting ?? reg.installing;
  if (next) {
    await within(reaches(next, ["installed", "activating", "activated"]), WORKER_MS);
    next.postMessage({ type: "SKIP_WAITING" });
    await within(reaches(next, ["activated"]), WORKER_MS);
    if (await shows(next)) return reg;
  }
  throw new Error("this browser's service worker shows no push notifications");
}

const supported = () => "serviceWorker" in navigator && "PushManager" in window;

async function subscription(): Promise<PushSubscription | null> {
  if (!supported()) return null;
  const reg = await navigator.serviceWorker.getRegistration();
  return (await reg?.pushManager.getSubscription()) ?? null;
}

/**
 * Has the server push to this device, when the person turned notifications on
 * here: subscribes the first time, and says it is still there on each later
 * load. Resolves to whether pushes reach it; false where the browser, the
 * deployment or the person's permissions give none, and the page then shows
 * notifications itself while it is open. Rejects when it should have worked.
 */
export const syncPush = (): Promise<boolean> =>
  inTurn(async () => {
    if (browserNotifications() !== "on") return false;
    if (!supported()) return false;
    const offer = await api.push();
    if (!offer.available || !offer.public_key) {
      keepPush(null);
      await (await subscription())?.unsubscribe();
      return false;
    }
    const key = keyBytes(offer.public_key);
    const reg = await workerThatShows();
    let sub = await reg.pushManager.getSubscription();
    if (sub && !madeWith(sub, key)) {
      await sub.unsubscribe();
      sub = null;
    }
    sub ??= await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key });
    const { endpoint, keys } = sub.toJSON();
    try {
      const device = await api.addPushDevice({
        endpoint: endpoint ?? sub.endpoint,
        keys: { p256dh: keys?.p256dh ?? "", auth: keys?.auth ?? "" },
      });
      keepPush(device.id);
      return true;
    } catch (failure) {
      keepPush(null);
      throw failure;
    }
  });

/**
 * Stops pushes to this device: the server forgets it and the browser drops
 * its address, either of which is enough. Rejects when neither worked.
 */
export const stopPush = (): Promise<void> =>
  inTurn(async () => {
    const device = pushDevice();
    keepPush(null);
    const ends = await Promise.allSettled([
      device ? api.removePushDevice(device) : Promise.reject(new Error("not registered")),
      subscription().then((sub) => sub?.unsubscribe()),
    ]);
    if (ends.every((end) => end.status === "rejected")) {
      keepPush(device);
      throw (ends[1] as PromiseRejectedResult).reason;
    }
  });

/** Stops pushes before the person signs out, for as long as that may take them. Never rejects. */
export const leavePush = (): Promise<void> => within(stopPush(), LEAVE_MS).catch(() => {});
