/**
 * The installed app's service worker, from the page's side: registering it,
 * noticing a new version and taking it. A new version waits until a safe
 * moment (updateMoment.ts, read only once one is waiting), or until the
 * person accepts the card. The browser's objects come in as arguments, so
 * the tests drive every step without a real worker.
 */

/** The part of a ServiceWorker this file uses. */
export interface WorkerLike {
  state: string;
  postMessage(message: unknown): void;
  addEventListener(type: "statechange", fn: () => void): void;
}

/** The part of a ServiceWorkerRegistration this file uses. */
export interface RegistrationLike {
  waiting: WorkerLike | null;
  installing: WorkerLike | null;
  update(): Promise<unknown>;
  addEventListener(type: "updatefound", fn: () => void): void;
}

/** The part of navigator.serviceWorker this file uses. */
export interface ContainerLike {
  controller: unknown;
  register(url: string, options: RegistrationOptions): Promise<RegistrationLike>;
  addEventListener(type: "controllerchange", fn: () => void): void;
}

/** What the card shows: nothing, or a new version waiting to be accepted. */
export interface UpdateState {
  waiting: boolean;
}

/** A small store for the card, read with useSyncExternalStore. */
export interface Updates {
  subscribe(fn: () => void): () => void;
  get(): UpdateState;
  /** Take the waiting version and reload once it is in control. */
  accept(): void;
  /** Put the card away; a safe moment still takes the version. */
  dismiss(): void;
}

/** A version this page can take, handed to the rules that choose when. */
export interface Moment {
  pending(): boolean;
  /**
   * Hands control to the new version, then runs `load` (a reload) if `safe`
   * still says so. A version another tab already put in control loads at once.
   */
  take(safe: () => boolean, load?: () => void): void;
  /** Shows the card. */
  ask(): void;
}

/** How often an open console asks whether there is a new version: hourly. */
export const CHECK_EVERY_MS = 60 * 60 * 1000;

export interface StartOptions {
  container: ContainerLike;
  reload: () => void;
  /** Runs `fn` every `ms`; setInterval in the browser. */
  every?: (fn: () => void, ms: number) => void;
  /** Calls `fn` when the page is shown again, such as an app brought back to the front. */
  onShown?: (fn: () => void) => void;
  /** Gets the first version to take. Without it, every version shows the card. */
  onReady?: (moment: Moment) => void;
}

/**
 * Registers /sw.js and returns the card's store. A first install is not an
 * update: with no worker in control yet there is nothing to replace.
 */
export function startWorker(opts: StartOptions): Updates {
  const listeners = new Set<() => void>();
  let state: UpdateState = { waiting: false };
  let waiting: WorkerLike | null = null;
  // Another tab put the new version in control: this page only needs a load.
  let stale = false;
  let taking: { worker: WorkerLike; safe: () => boolean; load: () => void } | null = null;
  let controlled = !!opts.container.controller;
  let told = false;
  const set = (next: UpdateState) => {
    state = next;
    for (const fn of listeners) fn();
  };
  const ask = () => set({ waiting: true });
  const moment: Moment = {
    pending: () => stale || !!waiting,
    take(safe, load = opts.reload) {
      if (waiting) {
        if (taking) return;
        taking = { worker: waiting, safe, load };
        waiting.postMessage({ type: "SKIP_WAITING" });
      } else if (stale && safe()) load();
    },
    ask,
  };
  const ready = () => {
    if (!opts.onReady) ask();
    else if (!told) {
      told = true;
      opts.onReady(moment);
    }
  };
  const offer = (worker: WorkerLike) => {
    if (!opts.container.controller) return;
    waiting = worker;
    worker.addEventListener("statechange", () => {
      // It failed to take over, or a newer version replaced it.
      if (worker.state !== "redundant") return;
      if (taking?.worker === worker) taking = null;
      if (waiting !== worker) return;
      waiting = null;
      if (!stale) set({ waiting: false });
    });
    ready();
  };
  const watch = (worker: WorkerLike | null) => {
    worker?.addEventListener("statechange", () => {
      if (worker.state === "installed") offer(worker);
    });
  };

  opts.container.addEventListener("controllerchange", () => {
    if (!controlled) {
      controlled = true;
      return;
    }
    const took = taking;
    taking = null;
    if (waiting && (waiting === took?.worker || waiting.state !== "installed")) waiting = null;
    if (took?.safe()) return took.load();
    // Something to keep came up, or another tab took it: load at a later safe moment.
    stale = true;
    ready();
  });

  opts.container
    .register("/sw.js", { scope: "/", updateViaCache: "none" })
    .then((reg) => {
      if (reg.waiting) offer(reg.waiting);
      watch(reg.installing);
      reg.addEventListener("updatefound", () => watch(reg.installing));
      const check = () => {
        reg.update().catch(() => {});
      };
      opts.every?.(check, CHECK_EVERY_MS);
      opts.onShown?.(check);
    })
    .catch(() => {
      // No worker (a private window, an old browser): the console works without one.
    });

  return {
    subscribe(fn) {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
    get: () => state,
    accept: () => moment.take(() => true),
    dismiss() {
      set({ waiting: false });
    },
  };
}

/** Counts the writes `target.fetch` has in flight; a reload would cut them off. */
export function countWrites(target: { fetch: typeof fetch }): () => boolean {
  const send = target.fetch.bind(target);
  let open = 0;
  target.fetch = (input, init) => {
    const method = init?.method ?? (input instanceof Request ? input.method : "GET");
    if (/^(get|head)$/i.test(method)) return send(input, init);
    open++;
    return send(input, init).finally(() => open--);
  };
  return () => open > 0;
}

/** A store that never offers anything, for development and browsers without workers. */
const idle: UpdateState = { waiting: false };
export const noUpdates: Updates = {
  subscribe: () => () => {},
  get: () => idle,
  accept() {},
  dismiss() {},
};

/** Starts the worker in the browser, where there is one to start. */
export function browserUpdates(): Updates {
  if (typeof navigator === "undefined" || !("serviceWorker" in navigator)) return noUpdates;
  const writing = countWrites(window);
  return startWorker({
    container: navigator.serviceWorker as unknown as ContainerLike,
    reload: () => window.location.reload(),
    every: (fn, ms) => {
      window.setInterval(fn, ms);
    },
    onShown: (fn) =>
      document.addEventListener("visibilitychange", () => {
        if (document.visibilityState === "visible") fn();
      }),
    // Precached with the shell, so it is there after a deploy; failing, the card asks.
    onReady: (m) =>
      import("./updateMoment.ts").then(
        (rules) => rules.watchPage(m, writing),
        () => m.ask(),
      ),
  });
}
