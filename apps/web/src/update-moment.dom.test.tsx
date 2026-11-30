import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import type { Moment } from "./pwa.ts";
import { href, type Route } from "./route.ts";
import { ASK_AFTER_MS, holding, LOOK_EVERY_MS, NAV_WAIT_MS, watch } from "./updateMoment.ts";

// The safe moments for taking a new version, driven against a DOM with a
// fake clock and a fake worker: a hidden tab and a move to another page.
// A visible tab is never reloaded under the person. Anything a person could
// lose holds it.

let visibility: DocumentVisibilityState = "visible";
Object.defineProperty(document, "visibilityState", { configurable: true, get: () => visibility });

const undo: (() => void)[] = [];
afterEach(() => {
  for (const fn of undo.splice(0)) fn();
  document.body.innerHTML = "";
  visibility = "visible";
});

/** A tab with a version waiting, a clock and the timers the rules set. */
function tab(opts: { pending?: boolean; busy?: boolean } = {}) {
  let now = 1_000_000;
  let pending = opts.pending ?? true;
  let busy = opts.busy ?? false;
  const looks: (() => void)[] = [];
  const later: { fn: () => void; ms: number }[] = [];
  const takes: { safe: () => boolean; load?: () => void }[] = [];
  const opened: { to: string; replace: boolean }[] = [];
  let asks = 0;
  const moment: Moment = {
    pending: () => pending,
    take: (safe, load) => {
      takes.push({ safe, load });
    },
    ask: () => {
      asks++;
    },
  };
  const controller = new AbortController();
  undo.push(() => controller.abort());
  watch(moment, {
    win: window as unknown as Window,
    now: () => now,
    busy: () => busy,
    every: (fn, ms) => {
      assert.equal(ms, LOOK_EVERY_MS);
      looks.push(fn);
    },
    after: (fn, ms) => {
      later.push({ fn, ms });
    },
    open: (to, replace) => {
      opened.push({ to, replace });
    },
    signal: controller.signal,
  });
  return {
    takes,
    opened,
    later,
    asks: () => asks,
    /** Moves the clock on and looks again, as the timer would. */
    wait(ms: number) {
      now += ms;
      for (const fn of looks) fn();
    },
    setPending(v: boolean) {
      pending = v;
    },
    setBusy(v: boolean) {
      busy = v;
    },
  };
}

const hide = () => {
  visibility = "hidden";
  document.dispatchEvent(new Event("visibilitychange"));
};

const navigate = (to: Route) => {
  const event = new CustomEvent("humagen:before-navigate", {
    cancelable: true,
    detail: { from: { page: "new" }, to },
  });
  window.dispatchEvent(event);
  return event.defaultPrevented;
};

test("a hidden tab takes the version at once, unseen", () => {
  const t = tab();
  assert.equal(t.takes.length, 0, "a visible tab the person just used waits");
  hide();
  assert.equal(t.takes.length, 1);
  assert.equal(t.takes[0]?.safe(), true);
});

test("a tab already hidden when the version arrives takes it at once", () => {
  visibility = "hidden";
  const t = tab();
  assert.equal(t.takes.length, 1);
});

test("a visible tab is never reloaded under the person, however long it is quiet", () => {
  // A person reading a long or streaming answer sends no input: a reload would lose their place.
  const t = tab();
  t.wait(ASK_AFTER_MS - 1);
  assert.equal(t.takes.length, 0);
  assert.equal(t.asks(), 0);
  t.wait(1);
  assert.equal(t.asks(), 1, "the card asks after the long bound");
  assert.equal(t.takes.length, 0);
  hide();
  assert.equal(t.takes.length, 1, "it is taken once the tab is hidden");
  visibility = "visible";
  assert.equal(t.takes[0]?.safe(), false, "shown again while it took over: no reload");
});

test("text being composed with an input method holds the version", () => {
  const t = tab();
  window.dispatchEvent(new Event("compositionstart"));
  hide();
  assert.equal(t.takes.length, 0);
  window.dispatchEvent(new Event("compositionend"));
  t.wait(LOOK_EVERY_MS);
  assert.equal(t.takes.length, 1);
});

test("typed text holds the version in a hidden tab, and the card comes after the long bound", () => {
  const t = tab();
  const box = document.createElement("textarea");
  box.value = "half a question";
  document.body.append(box);
  hide();
  t.wait(LOOK_EVERY_MS);
  assert.equal(t.takes.length, 0);
  assert.equal(t.asks(), 0);
  t.wait(ASK_AFTER_MS);
  assert.equal(t.asks(), 1, "the person learns there is a new version");
  t.wait(LOOK_EVERY_MS);
  assert.equal(t.asks(), 1, "once");
  box.value = "";
  t.wait(LOOK_EVERY_MS);
  assert.equal(t.takes.length, 1, "sent or cleared, the draft no longer holds it");
});

test("holding: what a reload would lose", () => {
  const w = window as unknown as Window;
  assert.equal(
    holding(w, () => false),
    false,
    "an empty page holds nothing",
  );
  assert.equal(
    holding(w, () => true),
    true,
    "a write in flight",
  );

  const field = document.createElement("input");
  field.value = "draft";
  document.body.append(field);
  assert.equal(
    holding(w, () => false),
    true,
    "text in a field",
  );
  field.readOnly = true;
  assert.equal(
    holding(w, () => false),
    false,
    "a read-only field holds nothing to lose",
  );
  field.remove();

  const box = document.createElement("input");
  box.type = "checkbox";
  box.value = "on";
  document.body.append(box);
  assert.equal(
    holding(w, () => false),
    false,
    "a checkbox's value is not typed text",
  );
  box.remove();

  const note = document.createElement("div");
  note.setAttribute("contenteditable", "true");
  note.textContent = "a note";
  document.body.append(note);
  assert.equal(
    holding(w, () => false),
    true,
    "text in an editable block",
  );
  note.remove();

  const picked = document.createElement("input");
  picked.type = "file";
  document.body.append(picked);
  assert.equal(
    holding(w, () => false),
    false,
    "a file field with nothing chosen",
  );
  Object.defineProperty(picked, "files", { configurable: true, value: [new File(["x"], "x.txt")] });
  assert.equal(
    holding(w, () => false),
    true,
    "a file chosen and not yet sent",
  );
  picked.remove();

  const composer = document.createElement("form");
  composer.setAttribute("data-unsent", "true");
  document.body.append(composer);
  assert.equal(
    holding(w, () => false),
    true,
    "a part that marks unsent work it keeps itself",
  );
  composer.remove();

  for (const role of ["dialog", "alertdialog", "menu", "listbox"]) {
    const open = document.createElement("div");
    open.setAttribute("role", role);
    document.body.append(open);
    assert.equal(
      holding(w, () => false),
      true,
      `an open ${role}`,
    );
    open.remove();
  }

  // A file editor with changes guards the page against unloading; that guard holds it too.
  const guard = (event: Event) => event.preventDefault();
  window.addEventListener("beforeunload", guard);
  assert.equal(
    holding(w, () => false),
    true,
    "an editor's unsaved changes",
  );
  window.removeEventListener("beforeunload", guard);
  assert.equal(
    holding(w, () => false),
    false,
  );
});

test("a move to another page loads that page's address on the new version", () => {
  const t = tab();
  const to: Route = { page: "inbox" };
  assert.equal(navigate(to), true, "the client-side move is replaced by a load");
  const take = t.later.find((x) => x.ms === 0);
  take?.fn();
  assert.equal(t.takes.length, 1);
  assert.equal(t.takes[0]?.safe(), true, "the person asked to leave");
  t.takes[0]?.load?.();
  assert.deepEqual(t.opened, [{ to: href(to), replace: false }]);
  const backup = t.later.find((x) => x.ms === NAV_WAIT_MS);
  assert.ok(backup, "the move happens even if the version never takes over");
  backup.fn();
  assert.equal(t.opened.length, 1, "the address is loaded once");
});

test("Back or Forward, whose address already changed, replaces that entry instead of adding one", () => {
  const t = tab();
  const to = href({ page: "inbox" });
  window.history.pushState(null, "", to);
  undo.push(() => window.history.pushState(null, "", "/conversations/t-1"));
  assert.equal(navigate({ page: "inbox" }), true);
  for (const x of t.later.filter((x) => x.ms === 0)) x.fn();
  t.takes[0]?.load?.();
  assert.deepEqual(t.opened, [{ to, replace: true }]);
});

test("a move with something held, or with nothing to take, stays a client-side move", () => {
  const t = tab();
  const box = document.createElement("textarea");
  box.value = "draft";
  document.body.append(box);
  assert.equal(navigate({ page: "inbox" }), false);
  box.remove();
  t.setBusy(true);
  assert.equal(navigate({ page: "inbox" }), false, "a write in flight would be cut off");
  t.setBusy(false);
  t.setPending(false);
  assert.equal(navigate({ page: "inbox" }), false);
  assert.equal(t.takes.length, 0);
});

test("a move another guard already stopped is left alone", () => {
  // An editor's guard asked, and the person chose to stay.
  const stop = (event: Event) => event.preventDefault();
  window.addEventListener("humagen:before-navigate", stop);
  undo.push(() => window.removeEventListener("humagen:before-navigate", stop));
  const t = tab();
  assert.equal(navigate({ page: "inbox" }), true);
  assert.equal(t.later.length, 0, "the person stays where they chose to stay");
});

test("with nothing to take, the rules do nothing and never ask", () => {
  const t = tab({ pending: false });
  hide();
  t.wait(ASK_AFTER_MS * 2);
  assert.equal(t.takes.length, 0);
  assert.equal(t.asks(), 0);
});
