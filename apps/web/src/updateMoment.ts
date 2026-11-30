/**
 * When this tab takes a waiting version (pwa.ts), read only once one is
 * waiting. A version is taken at a safe moment, with nothing a reload would
 * lose:
 *
 * - the tab is hidden: it reloads at once, unseen;
 * - the person moves to another page: that page's address is loaded on the
 *   new version instead of the client-side move;
 * - the person has not typed, pointed or scrolled for QUIET_MS.
 *
 * Text in a field, an open dialog or menu, a write in flight or an editor
 * that guards against unloading holds it. If no safe moment comes within
 * ASK_AFTER_MS, the card asks the person. Agents keep running on the server,
 * and the reloaded page reads the same address and reconnects its streams.
 */
import type { Moment } from "./pwa.ts";
import { href, type Route } from "./route.ts";

/** Quiet long enough to take the version: reading one screen rarely lasts this long without a touch. */
export const QUIET_MS = 2 * 60 * 1000;
/** After this long with no safe moment, the card asks: a draft left open still learns of the version. */
export const ASK_AFTER_MS = 30 * 60 * 1000;
export const LOOK_EVERY_MS = 5 * 1000;
/** A move to another page happens after this long even if the version never takes over. */
export const NAV_WAIT_MS = 3 * 1000;

const OPEN =
  '[role="dialog"],[role="alertdialog"],[role="menu"],[role="listbox"],dialog[open],[aria-modal="true"]';
const TYPED = new Set(["text", "search", "email", "url", "tel", "number", "password", "textarea"]);
const ACTIVE = ["keydown", "pointermove", "wheel", "touchstart", "input"];

/** Whether a reload now would lose something the person holds. */
export function holding(win: Window, busy: () => boolean): boolean {
  if (busy()) return true;
  const doc = win.document;
  if (doc.querySelector(OPEN)) return true;
  for (const field of doc.querySelectorAll<HTMLInputElement>("input,textarea"))
    if (TYPED.has(field.type) && !field.disabled && !field.readOnly && field.value.trim())
      return true;
  for (const block of doc.querySelectorAll('[contenteditable]:not([contenteditable="false"])'))
    if (block.textContent?.trim()) return true;
  // An editor with unsaved changes guards the page against unloading (MemoryFiles,
  // Scratchpads, WorkspaceFiles); asking that guard keeps it the one source of truth.
  const leaving = new Event("beforeunload", { cancelable: true });
  win.dispatchEvent(leaving);
  return leaving.defaultPrevented;
}

/** The page the rules watch, passed in so the tests drive the clock and the timers. */
export interface Page {
  win: Window;
  now(): number;
  busy(): boolean;
  every(fn: () => void, ms: number): void;
  after(fn: () => void, ms: number): void;
  open(to: string, replace: boolean): void;
  signal?: AbortSignal;
}

/** Takes the moment's version at the first safe moment, or asks after the long bound. */
export function watch(moment: Moment, page: Page): void {
  const { win } = page;
  const on = { capture: true, passive: true, signal: page.signal };
  const since = page.now();
  // Input from before the version arrived is unknown, so the quiet period starts now.
  let input = since;
  let pressed = false;
  let asked = false;
  const touch = () => {
    input = page.now();
  };
  for (const type of ACTIVE) win.addEventListener(type, touch, on);
  win.addEventListener("pointerdown", () => ((pressed = true), touch()), on);
  for (const type of ["pointerup", "pointercancel"])
    win.addEventListener(type, () => ((pressed = false), touch()), on);

  const hidden = () => win.document.visibilityState === "hidden";
  const quiet = () => !pressed && page.now() - input >= QUIET_MS;
  const safe = () => !holding(win, page.busy) && (hidden() || quiet());
  const look = () => {
    if (!moment.pending()) return;
    if (safe()) moment.take(safe);
    else if (!asked && page.now() - since >= ASK_AFTER_MS) {
      asked = true;
      moment.ask();
    }
  };
  win.document.addEventListener("visibilitychange", look, { signal: page.signal });
  win.addEventListener(
    "humagen:before-navigate",
    (event) => {
      const to = (event as CustomEvent<{ to?: Route }>).detail?.to;
      if (!to || event.defaultPrevented || !moment.pending() || holding(win, page.busy)) return;
      event.preventDefault();
      const target = href(to);
      // Back and Forward change the address before the event: that entry is replaced.
      const back = win.location.pathname + win.location.search === target;
      const load = () => page.open(target, back);
      // After the router has put the address back, so the load is not undone.
      page.after(() => moment.take(() => true, load), 0);
      page.after(load, NAV_WAIT_MS);
    },
    { signal: page.signal },
  );
  page.every(look, LOOK_EVERY_MS);
  look();
}

/** The rules in the browser. */
export function watchPage(moment: Moment, busy: () => boolean): void {
  watch(moment, {
    win: window,
    now: Date.now,
    busy,
    every: (fn, ms) => void window.setInterval(fn, ms),
    after: (fn, ms) => void window.setTimeout(fn, ms),
    open: (to, replace) => (replace ? window.location.replace(to) : window.location.assign(to)),
  });
}
