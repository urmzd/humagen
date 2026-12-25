import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { type Arrival, type NewLine, Thread } from "@humagen/web";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { ThreadTurn } from "./api.ts";
import { arrivalsOf } from "./arrivals.tsx";
import "./dom.ts";

// A list 400px high whose turns are 300px each, laid out by hand: happy-dom
// lays nothing out. Motion is reduced, so a jump is one step.
const TURN = 300;
const VIEW = 400;
let top = 0;
let count = 0;
const undo: (() => void)[] = [];

function define(name: string, get: (this: HTMLElement) => unknown, set?: (v: number) => void) {
  const proto = HTMLElement.prototype;
  const was = Object.getOwnPropertyDescriptor(proto, name);
  Object.defineProperty(proto, name, { configurable: true, get, ...(set ? { set } : {}) });
  undo.push(() =>
    was
      ? Object.defineProperty(proto, name, was)
      : delete (proto as unknown as Record<string, unknown>)[name],
  );
}

/**
 * Lays the list out for one test and puts everything back after it. Every DOM
 * test runs in one process, so a hook of this file's would be all of theirs.
 */
async function laidOut(check: () => void | Promise<void>) {
  top = 0;
  count = 0;
  const max = () => Math.max(0, count * TURN - VIEW);
  const move = (next: number) => {
    top = Math.max(0, Math.min(next, max()));
  };
  define("scrollTop", () => top, move);
  define("scrollHeight", () => count * TURN);
  define("clientHeight", () => VIEW);
  const proto = HTMLElement.prototype as unknown as Record<string, unknown>;
  const rect = proto.getBoundingClientRect;
  proto.getBoundingClientRect = function (this: HTMLElement) {
    const id = this.dataset.turnId;
    if (id === undefined) return { top: 0, bottom: VIEW, height: VIEW } as DOMRect;
    const y = Number(id.slice(1)) * TURN - top;
    return { top: y, bottom: y + TURN, height: TURN } as DOMRect;
  };
  undo.push(() => {
    proto.getBoundingClientRect = rect;
  });
  const scrollTo = proto.scrollTo;
  proto.scrollTo = (to: ScrollToOptions) => move(to.top ?? 0);
  undo.push(() => {
    proto.scrollTo = scrollTo;
  });
  const match = window.matchMedia;
  window.matchMedia = ((query: string) => ({
    matches: query.includes("reduce"),
    addEventListener() {},
    removeEventListener() {},
  })) as unknown as typeof window.matchMedia;
  undo.push(() => {
    window.matchMedia = match;
  });
  try {
    await check();
  } finally {
    cleanup();
    for (const put of undo.splice(0).reverse()) put();
  }
}
afterEach(cleanup);

const words = defaultCopy.latest;
const turn = (i: number, over: Partial<Arrival> = {}): Arrival => ({
  id: `t${i}`,
  by: "Scout",
  ...over,
});
const said = (i: number, by = "Scout") => turn(i, { by, state: "said", kind: "said" });

function List({ turns, onLine }: { turns: Arrival[]; onLine?: (line?: NewLine) => void }) {
  count = turns.length;
  return (
    <Thread arrivals={turns} onNewLine={onLine} busy={turns.some((t) => !t.state)}>
      {turns.map((t) => (
        <article key={t.id} data-turn-id={t.id} />
      ))}
    </Thread>
  );
}
const scroll = (to: number) => {
  top = to;
  fireEvent.scroll(screen.getByRole("log"));
};
const pill = () => document.querySelector<HTMLElement>('[data-layer="thread-news"]');

test("news while reading older messages is named and counted, and the reader is not moved", () =>
  laidOut(() => {
    const read = [said(0), said(1), said(2)];
    const view = render(<List turns={read} />);
    scroll(0);
    assert.equal(pill(), null);
    view.rerender(<List turns={[...read, said(3)]} />);
    assert.equal(pill()?.textContent, words.from("Scout"));
    assert.equal(top, 0);
    // Another agent still at work does not hide what has been said.
    view.rerender(<List turns={[...read, said(3), said(4, "Reviewer"), turn(5)]} />);
    assert.equal(pill()?.textContent, words.many(2, 0));
    assert.ok(
      screen.getByRole("button", { name: words.working }),
      "the way to the end says who works",
    );
    assert.equal(top, 0);
  }));

test("an agent that ends above a reader at the end is news, and it is up", () =>
  laidOut(() => {
    const lines: (NewLine | undefined)[] = [];
    const at = (first: Arrival) => [first, said(1), said(2), said(3)];
    const view = render(<List turns={at(turn(0))} onLine={(line) => lines.push(line)} />);
    scroll(4 * TURN - VIEW);
    view.rerender(<List turns={at(said(0))} onLine={(line) => lines.push(line)} />);
    const button = screen.getByRole("button", { name: `${words.from("Scout")}. ${words.above}` });
    assert.equal(top, 4 * TURN - VIEW, "it stays where the reader is");
    // What follows it was read, so the line does not say all of it is new.
    assert.deepEqual(lines.at(-1), { id: "t0", by: "Scout" });
    act(() => fireEvent.click(button));
    assert.equal(top, 0);
  }));

test("a burst of words does not read as the reader leaving the end, and a small move up does", () =>
  laidOut(() => {
    const view = render(<List turns={[said(0), said(1), said(2)]} />);
    scroll(3 * TURN - VIEW);
    // The scroll before is told only now, after 300px more came in under it.
    view.rerender(<List turns={[said(0), said(1), said(2), turn(3)]} />);
    fireEvent.scroll(screen.getByRole("log"));
    assert.equal(document.querySelector('[data-layer="thread-jump"]'), null, "it still follows");
    scroll(4 * TURN - VIEW);
    scroll(4 * TURN - VIEW - 60);
    assert.ok(document.querySelector('[data-layer="thread-jump"]'), "the reader has let go");
  }));

test("the way back to the end counts everything passed as read", () =>
  laidOut(() => {
    const view = render(<List turns={[said(0), said(1), said(2)]} />);
    scroll(0);
    view.rerender(<List turns={[0, 1, 2, 3, 4, 5].map((i) => said(i))} />);
    assert.equal(pill()?.textContent, words.many(3, 0));
    act(() => fireEvent.click(screen.getByRole("button", { name: words.jump })));
    scroll(top);
    assert.equal(top, 6 * TURN - VIEW);
    assert.equal(pill(), null);
  }));

const run = (id: string, agent: string, status: string) =>
  ({ kind: "run", run: { id, agent, status } }) as unknown as ThreadTurn;
const message = (id: string, by: string, over = {}) =>
  ({
    kind: "message",
    message: { id, by, name: by, text: "", mentions: [], ...over },
  }) as unknown as ThreadTurn;
const facts = (turns: ThreadTurn[], waiting: unknown[] = [], hidden: string[] = []) =>
  arrivalsOf({
    turns,
    hidden: new Set(hidden),
    mine: (by) => by === "ana",
    waiting: waiting as Parameters<typeof arrivalsOf>[0]["waiting"],
  }).map(({ id, by, kind }) => [id, by, kind]);

test("news is another's message, an answer that ended, and a question of any agent under it", () => {
  assert.deepEqual(
    facts(
      [
        message("m1", "ana"),
        message("m2", "dana"),
        message("m3", "ana", { from_session: { agent: "scribe", session: "s_1" } }),
        run("r1", "scout", "running"),
        run("r2", "scout", "completed"),
        run("r3", "reviewer", "failed"),
        run("r4", "scout", "stopped"),
        run("r5", "scout", "failed"),
      ],
      [],
      ["r5"],
    ),
    [
      ["m1", "ana", undefined],
      ["m2", "dana", "said"],
      ["m3", "Scribe", "said"],
      ["r1", "Scout", undefined],
      ["r2", "Scout", "said"],
      ["r3", "Reviewer", "failed"],
      ["r4", "Scout", undefined],
    ],
  );
  // The answer is the coordinator's; the one who asks is the agent it called.
  assert.deepEqual(
    facts(
      [run("r1", "humagen", "parked")],
      [{ id: "child", root: "r1", agent: "scout", status: "approval", task: "" }],
    ),
    [["r1", "Scout", "needs"]],
  );
});
