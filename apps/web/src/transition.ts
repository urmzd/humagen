import { flushSync } from "react-dom";

/*
 * Changing screens without a jump.
 *
 * Every read the console makes goes through `track`, so it knows how many are
 * in flight. Going to another screen (`swap`) keeps the screen on view until
 * the next one has read what it starts reading, up to `HOLD_MS`, then
 * cross-fades the content area to it with the View Transitions API. The
 * sidebar and the page's title are named, so they stay put while only the
 * content moves. A load slower than the hold shows the next screen's
 * skeleton, which every page draws at the shape of what it is waiting for.
 * Where view transitions are not supported, the swap is instant, as it was.
 */

/** How long a screen may wait on its reads before it shows anyway, with its skeleton. */
export const HOLD_MS = 320;

/**
 * How long the console's first screen may wait on its reads, hidden, before
 * it shows with its skeletons. Short, as a change of screen is: a slow read
 * otherwise leaves the page blank for long enough to look broken.
 */
export const FIRST_HOLD_MS = 400;

/** The reads in flight, by the number each started as. */
const open = new Set<number>();
let started = 0;
/** How long each of the last few reads took, in milliseconds. */
const took: number[] = [];
const listeners = new Set<() => void>();

function changed() {
  for (const listener of listeners) listener();
}

/** Count a read while it is in flight. What it resolves to is unchanged. */
export function track<T>(read: Promise<T>): Promise<T> {
  const n = ++started;
  const began = performance.now();
  open.add(n);
  changed();
  const done = () => {
    open.delete(n);
    if (took.push(performance.now() - began) > 9) took.shift();
    changed();
  };
  read.then(done, done);
  return read;
}

/** How many reads are in flight. */
export function pending(): number {
  return open.size;
}

/** The last read started: `settled` can wait only on those after it. */
export function mark(): number {
  return started;
}

/**
 * Resolves once no read has been in flight for a moment (so a read that
 * starts another is waited for too, and React has drawn what arrived), or
 * after `maxMs`, whichever is first. With `since` (a `mark`), only reads
 * started after it count: a change of screen waits on its own reads.
 */
export function settled(maxMs: number, quietMs = 32, since = 0): Promise<void> {
  return new Promise((resolve) => {
    let quiet: ReturnType<typeof setTimeout> | undefined;
    const finish = () => {
      clearTimeout(quiet);
      clearTimeout(cap);
      listeners.delete(check);
      resolve();
    };
    const check = () => {
      clearTimeout(quiet);
      for (const n of open) if (n > since) return;
      quiet = setTimeout(finish, quietMs);
    };
    const cap = setTimeout(finish, maxMs);
    listeners.add(check);
    check();
  });
}

/**
 * How long a change of screen may hold the screen before. A hold bridges the
 * next screen's reads only where reads land well inside it. Where a read
 * takes half the hold or more, as on a slow connection, the screen's reads
 * outlast it and the hold is only a delay: then the next screen shows after
 * a moment, with its skeleton.
 */
export function holdFor(): number {
  const typical = [...took].sort((a, b) => a - b)[took.length >> 1] ?? 0;
  return typical * 2 >= HOLD_MS ? 64 : HOLD_MS;
}

type ViewTransitionDocument = Document & {
  startViewTransition?: (update: () => Promise<void> | void) => {
    ready: Promise<void>;
    finished: Promise<void>;
  };
};

/**
 * Told when a change of screen begins (`leave`), and how long it held the
 * screen before, from `swap` to the next screen's first frame (`report`).
 * vitals.ts sets both.
 */
export const swapped: { leave?: () => void; report?: (ms: number) => void } = {};

const TITLE = "humagen-title";

/** Name the title of the screen on view, so it holds its place while the content changes. */
function nameTitle(): HTMLElement | null {
  const title = document.querySelector<HTMLElement>("main header h1");
  if (title) title.style.viewTransitionName = TITLE;
  return title;
}

/**
 * Apply a change of screen. `update` sets the new route; it is drawn at once
 * where view transitions are not supported, and in a transition where they are.
 */
export function swap(update: () => void): void {
  const doc = document as ViewTransitionDocument;
  const began = performance.now();
  const shown = () => swapped.report?.(performance.now() - began);
  swapped.leave?.();
  if (typeof doc.startViewTransition !== "function" || document.visibilityState !== "visible") {
    update();
    shown();
    return;
  }
  const before = nameTitle();
  const root = document.documentElement;
  root.dataset.routeSwap = "";
  try {
    const transition = doc.startViewTransition(async () => {
      if (before) before.style.viewTransitionName = "";
      // A read already in flight is another screen's: it holds nothing.
      const since = mark();
      flushSync(update);
      await settled(holdFor(), undefined, since);
      nameTitle();
    });
    // Ready is the next screen's first frame. A transition that is skipped shows it at once.
    transition.ready?.then(shown, shown);
    transition.finished
      .finally(() => {
        delete root.dataset.routeSwap;
        for (const title of document.querySelectorAll<HTMLElement>("main header h1"))
          title.style.viewTransitionName = "";
      })
      .catch(() => {});
  } catch {
    delete root.dataset.routeSwap;
    if (before) before.style.viewTransitionName = "";
    update();
    shown();
  }
}

/** Fade an element in, once: the first screen, when its reads have landed. */
export function arrive(element: HTMLElement | null): void {
  if (!element || typeof element.animate !== "function") return;
  const reduced = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
  // The theme's tokens (theme.css), so this moves the way a change of screen does.
  const token = (name: string, fallback: string) =>
    getComputedStyle(document.documentElement).getPropertyValue(name).trim() || fallback;
  element.animate([{ opacity: 0 }, { opacity: 1 }], {
    duration: Number.parseFloat(token(reduced ? "--aui-dur-press" : "--aui-dur-route", "220")),
    easing: reduced ? "linear" : token("--aui-ease-arrive", "ease-out"),
  });
}
