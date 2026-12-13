import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { act, cleanup, render, renderHook, waitFor } from "@testing-library/react";
import type { NativeNotification } from "../../../packages/client/src/generated/types.ts";
import { App } from "./App.tsx";
import { useBrowserNotifications } from "./browserReach.ts";
import { stubFetch } from "./dom.ts";
import {
  NOTIFICATIONS_FALLBACK_MS,
  NOTIFICATIONS_HIDDEN_MS,
  useNotifications,
} from "./notificationDelivery.ts";

// Deliveries are read when they may have changed: on arrival, when the
// workspace's stream says the inbox changed or it connected again (hidden or
// not), when the tab is shown again, and a minute after the last read while
// the tab is on view. A hidden tab reads on a timer only when browser
// notifications are on. The read is slow on the server, so nothing reads it
// every 5 seconds.

const delivered: NativeNotification = {
  id: "ntf-one",
  mode: "digest",
  at: "2026-10-26T12:00:00Z",
  items: [
    { inbox: "in-one", kind: "mention", subject: "Review the release", at: "2026-10-26T11:00:00Z" },
  ],
};

let net: ReturnType<typeof stubFetch> | undefined;
const undo: (() => void)[] = [];
afterEach(() => {
  cleanup();
  for (const restore of undo.splice(0).reverse()) restore();
  net?.restore();
  net = undefined;
});

const reads = () =>
  (net?.seen ?? []).filter((s) => s.method === "GET" && s.path === "/api/me/notifications").length;

/** A timer the test's clock holds in place of the real one. */
type Held = { at: number; every?: number; run: () => void };

/**
 * Holds every timer of 2 seconds or more, setTimeout's and setInterval's, on
 * a clock the test moves with `advance`. Shorter ones, React's and waitFor's,
 * run as they would.
 */
function longTimers() {
  const g = globalThis;
  const real = {
    setTimeout: g.setTimeout,
    clearTimeout: g.clearTimeout,
    setInterval: g.setInterval,
    clearInterval: g.clearInterval,
  };
  const held = new Map<object, Held>();
  let now = 0;
  const hold =
    (every: boolean) =>
    (run: (...args: unknown[]) => void, ms = 0, ...args: unknown[]) => {
      if (ms < 2000) return (every ? real.setInterval : real.setTimeout)(run, ms, ...args);
      const handle = {};
      held.set(handle, { at: now + ms, every: every ? ms : undefined, run: () => run(...args) });
      return handle;
    };
  const release = (clear: (id: never) => void) => (id: unknown) => {
    if (id && typeof id === "object" && held.has(id)) held.delete(id);
    else clear(id as never);
  };
  g.setTimeout = hold(false) as unknown as typeof setTimeout;
  g.setInterval = hold(true) as unknown as typeof setInterval;
  g.clearTimeout = release(real.clearTimeout) as typeof clearTimeout;
  g.clearInterval = release(real.clearInterval) as typeof clearInterval;
  undo.push(() => Object.assign(g, real));
  return {
    /** How many timers wait on the clock. */
    pending: () => held.size,
    /** Moves the clock on by `ms`, running each held timer that falls due, in order. */
    advance: async (ms: number) => {
      const until = now + ms;
      for (;;) {
        const due = [...held]
          .filter(([, t]) => t.at <= until)
          .sort(([, a], [, b]) => a.at - b.at)[0];
        if (!due) break;
        const [handle, t] = due;
        now = t.at;
        if (t.every) t.at += t.every;
        else held.delete(handle);
        await act(async () => t.run());
      }
      now = until;
    },
  };
}

/** Lets the test hide and show the tab. */
function tabVisibility() {
  let state: DocumentVisibilityState = "visible";
  const own = Object.getOwnPropertyDescriptor(document, "visibilityState");
  Object.defineProperty(document, "visibilityState", { configurable: true, get: () => state });
  undo.push(() => {
    if (own) Object.defineProperty(document, "visibilityState", own);
    else delete (document as { visibilityState?: unknown }).visibilityState;
  });
  return {
    set: (next: DocumentVisibilityState) =>
      act(async () => {
        state = next;
        document.dispatchEvent(new Event("visibilitychange"));
      }),
  };
}

/** Turns browser notifications on, as a person who allowed them has. Returns what was shown. */
function browserNotificationsOn(): { title: string; body?: string; tag?: string }[] {
  const g = globalThis as { Notification?: unknown };
  const real = g.Notification;
  const shown: { title: string; body?: string; tag?: string }[] = [];
  g.Notification = class {
    static permission = "granted";
    onclick: (() => void) | null = null;
    constructor(title: string, options: { body?: string; tag?: string } = {}) {
      shown.push({ title, ...options });
    }
    close() {}
  };
  localStorage.setItem("humagen:browser-notifications", "on");
  undo.push(() => {
    g.Notification = real;
    localStorage.removeItem("humagen:browser-notifications");
  });
  return shown;
}

type Source = {
  url: string;
  onopen: (() => void) | null;
  /** Delivers a named event, such as `inbox`, as the platform's stream does. */
  emit: (name: string) => void;
};

/** An EventSource the test opens and delivers named events to by hand. */
function handSources(): Source[] {
  const g = globalThis as { EventSource?: unknown };
  const real = g.EventSource;
  const open: Source[] = [];
  g.EventSource = class {
    url: string;
    onopen: (() => void) | null = null;
    onerror: (() => void) | null = null;
    onmessage: ((m: { data: string }) => void) | null = null;
    listeners = new Map<string, ((m: { data: string }) => void)[]>();
    constructor(url: string) {
      this.url = url;
      open.push(this);
    }
    addEventListener(name: string, listener: (m: { data: string }) => void) {
      this.listeners.set(name, [...(this.listeners.get(name) ?? []), listener]);
    }
    emit(name: string) {
      for (const listener of this.listeners.get(name) ?? []) listener({ data: "{}" });
    }
    close() {
      const at = open.indexOf(this);
      if (at >= 0) open.splice(at, 1);
    }
  };
  undo.push(() => {
    g.EventSource = real;
  });
  return open;
}

test("deliveries are not read every 5 seconds, but a minute after the last read", async () => {
  const clock = longTimers();
  const sources = handSources();
  net = stubFetch({ "GET /api/me/notifications": () => ({ notifications: [delivered] }) });
  const { result } = renderHook(() => useNotifications(true, "ada"));
  await waitFor(() => assert.equal(result.current.rows.length, 1));
  assert.equal(reads(), 1);
  for (let second = 5; second < 60; second += 5) {
    await clock.advance(5000);
    assert.equal(reads(), 1, `no read at ${second} s`);
  }
  await clock.advance(5000);
  await waitFor(() => assert.equal(reads(), 2));
  await waitFor(() => assert.equal(clock.pending(), 1));
  await clock.advance(NOTIFICATIONS_FALLBACK_MS);
  await waitFor(() => assert.equal(reads(), 3));
  assert.equal(sources.length, 0, "the hook opens no event stream of its own");
});

test("a hidden tab makes no timed reads, still reads on an inbox change, and reads once when shown", async () => {
  const clock = longTimers();
  const tab = tabVisibility();
  net = stubFetch({ "GET /api/me/notifications": () => ({ notifications: [] }) });
  const { result, rerender } = renderHook(
    ({ inbox }) => useNotifications(true, "ada", { inbox, resumed: 0 }),
    { initialProps: { inbox: 0 } },
  );
  await waitFor(() => assert.equal(result.current.loading, false));
  assert.equal(clock.pending(), 1);
  await tab.set("hidden");
  assert.equal(clock.pending(), 0, "hiding the tab stops the timer");
  await clock.advance(NOTIFICATIONS_FALLBACK_MS * 5);
  assert.equal(reads(), 1);
  // The stream's word is heard whether the tab is on view or not.
  rerender({ inbox: 1 });
  await waitFor(() => assert.equal(reads(), 2));
  await act(async () => {});
  assert.equal(clock.pending(), 0, "a read while hidden starts no timer");
  await tab.set("visible");
  await waitFor(() => assert.equal(reads(), 3));
  await waitFor(() => assert.equal(clock.pending(), 1));
  await clock.advance(NOTIFICATIONS_FALLBACK_MS - 1);
  assert.equal(reads(), 3, "the timer starts over from the read made on showing");
  await clock.advance(1);
  await waitFor(() => assert.equal(reads(), 4));
});

test("with browser notifications on, a hidden tab shows a delivery an inbox change brings", async () => {
  const shown = browserNotificationsOn();
  const tab = tabVisibility();
  let read = 0;
  net = stubFetch({
    "GET /api/me/notifications": () => ({ notifications: ++read === 1 ? [] : [delivered] }),
  });
  const { result, rerender } = renderHook(
    ({ inbox }) => {
      const delivery = useNotifications(true, "ada", { inbox, resumed: 0 });
      useBrowserNotifications(delivery.rows, delivery.loading, "Humagen", () => {});
      return delivery;
    },
    { initialProps: { inbox: 0 } },
  );
  await waitFor(() => assert.equal(result.current.loading, false));
  await tab.set("hidden");
  rerender({ inbox: 1 });
  await waitFor(() => assert.equal(result.current.rows.length, 1));
  assert.equal(reads(), 2, "one read for the one change");
  assert.deepEqual(shown, [{ title: "Humagen", body: "Review the release", tag: "ntf-one" }]);
});

test("with browser notifications on, a hidden tab reads every 10 seconds; shown, every minute", async () => {
  browserNotificationsOn();
  const clock = longTimers();
  const tab = tabVisibility();
  net = stubFetch({ "GET /api/me/notifications": () => ({ notifications: [] }) });
  const { result } = renderHook(() => useNotifications(true, "ada"));
  await waitFor(() => assert.equal(result.current.loading, false));
  await tab.set("hidden");
  assert.equal(NOTIFICATIONS_HIDDEN_MS, 10_000);
  await clock.advance(NOTIFICATIONS_HIDDEN_MS - 1);
  assert.equal(reads(), 1);
  await clock.advance(1);
  await waitFor(() => assert.equal(reads(), 2));
  await waitFor(() => assert.equal(clock.pending(), 1));
  await clock.advance(NOTIFICATIONS_HIDDEN_MS);
  await waitFor(() => assert.equal(reads(), 3));
  await tab.set("visible");
  await waitFor(() => assert.equal(reads(), 4));
  await waitFor(() => assert.equal(clock.pending(), 1));
  await clock.advance(NOTIFICATIONS_FALLBACK_MS - 1);
  assert.equal(reads(), 4, "on view, the tab keeps the minute fallback");
});

test("an inbox change heard during a read reads once more after it; a reconnect does not", async () => {
  const answers: ((value: { notifications: NativeNotification[] }) => void)[] = [];
  net = stubFetch({
    "GET /api/me/notifications": () => new Promise((resolve) => answers.push(resolve)),
  });
  const { result, rerender } = renderHook(
    ({ inbox, resumed }) => useNotifications(true, "ada", { inbox, resumed }),
    { initialProps: { inbox: 0, resumed: 0 } },
  );
  await waitFor(() => assert.equal(answers.length, 1));
  // A reconnect while a read is in flight: that read covers it.
  rerender({ inbox: 0, resumed: 1 });
  await act(async () => answers[0]?.({ notifications: [] }));
  await waitFor(() => assert.equal(result.current.loading, false));
  assert.equal(answers.length, 1);
  // A reconnect with nothing in flight reads again.
  rerender({ inbox: 0, resumed: 2 });
  await waitFor(() => assert.equal(answers.length, 2));
  // Two inbox changes during that read: the read may predate them, so one more follows.
  rerender({ inbox: 1, resumed: 2 });
  rerender({ inbox: 2, resumed: 2 });
  assert.equal(answers.length, 2);
  await act(async () => answers[1]?.({ notifications: [] }));
  await waitFor(() => assert.equal(answers.length, 3));
  await act(async () => answers[2]?.({ notifications: [delivered] }));
  await waitFor(() => assert.equal(result.current.rows.length, 1));
  assert.equal(answers.length, 3);
});

test("the console's workspace stream reads deliveries again on an inbox event and on a reconnect", async () => {
  window.history.replaceState(null, "", "/");
  const sources = handSources();
  net = stubFetch({
    "GET /api/me": () => ({
      principal: { subject: "ada", tenant: "acme", kind: "user", name: "Ada", roles: ["member"] },
      permissions: ["runs:read", "runs:write"],
    }),
    "GET /api/branding": () => ({ name: "Humagen", title: "Humagen" }),
    "GET /api/runs": () => ({ runs: [] }),
    "GET /api/me/notifications": () => ({ notifications: [] }),
  });
  render(<App />);
  const workspace = () =>
    sources.find((s) => s.url.includes("run.accepted.v1") && !s.url.includes("thread="));
  await waitFor(() => assert.equal(reads(), 1));
  await waitFor(() => assert.ok(workspace()));
  const stream = workspace() as Source;
  const streams = sources.length;
  // The first connection follows the read made on arrival and missed nothing.
  await act(async () => stream.onopen?.());
  await act(() => new Promise<void>((done) => setTimeout(done, 100)));
  assert.equal(reads(), 1);
  await act(async () => stream.emit("inbox"));
  await waitFor(() => assert.equal(reads(), 2));
  // The source reconnected by itself: what was sent meanwhile was missed.
  await act(async () => stream.onopen?.());
  await waitFor(() => assert.equal(reads(), 3));
  assert.equal(sources.length, streams, "deliveries open no stream beside the console's");
});
