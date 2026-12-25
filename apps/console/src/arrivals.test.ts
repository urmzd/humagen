import assert from "node:assert/strict";
import { test } from "node:test";
import {
  type ArrivalFacts,
  learn,
  lineOver,
  nextOf,
  unseen,
} from "../../../packages/web/src/arrivalState.ts";
import { glideStep, glideTo } from "../../../packages/web/src/scrollGlide.ts";

const said = (id: string, by = "Scout"): ArrivalFacts => ({ id, by, state: "said", kind: "said" });
const working = (id: string, by = "Scout"): ArrivalFacts => ({ id, by });
const asks = (id: string): ArrivalFacts => ({ id, by: "Humagen", state: "needs:q", kind: "needs" });
const ids = (turns: readonly { id: string }[]) => turns.map((t) => t.id);
const known = (turns: readonly ArrivalFacts[]) => new Set(ids(turns));

test("the page as it opened is not news, and an answer is new when it ends", () => {
  const opened = [said("m1"), working("r1")];
  const seen = learn(undefined, new Set(), opened);
  assert.deepEqual(unseen(opened, seen), []);
  const ended = [said("m1"), said("r1")];
  assert.deepEqual(ids(unseen(ended, learn(seen, known(opened), ended))), ["r1"]);
});

test("history a reader asks for comes in ahead of what is known and is not news", () => {
  const opened = [said("m5"), working("r5")];
  const seen = learn(undefined, new Set(), opened);
  const more = [said("m1"), said("r1"), ...opened, said("m6")];
  assert.deepEqual(ids(unseen(more, learn(seen, known(opened), more))), ["m6"]);
});

test("a turn is new again when what it holds changes", () => {
  const seen = learn(undefined, new Set(), [asks("r1")]);
  assert.deepEqual(unseen([asks("r1")], seen), []);
  assert.deepEqual(ids(unseen([said("r1")], seen)), ["r1"]);
});

test("a question that waits on the reader comes before anything else that is new", () => {
  assert.equal(nextOf([said("a"), asks("b"), said("c")])?.id, "b");
  assert.equal(nextOf([said("a"), said("c")])?.id, "a");
  assert.equal(nextOf([]), undefined);
});

test("the line promises only what is so: all that follows is new, or it names whose is", () => {
  const turns = [said("a"), said("b", "Reviewer"), working("w"), said("c")];
  assert.deepEqual(lineOver(turns, "b", new Set(["b", "c"])), { id: "b" });
  // One answer alone says whose it is.
  assert.deepEqual(lineOver(turns, "c", new Set(["c"])), { id: "c", by: "Scout" });
  // An agent asked first can end after others that were read: they are not new.
  assert.deepEqual(lineOver(turns, "a", new Set(["a"])), { id: "a", by: "Scout" });
  assert.equal(lineOver(turns, "gone", new Set()), undefined);
});

/** Runs the glide at a frame rate until it is there, and says how it went. */
function glide(fps: number, target: (seconds: number) => number) {
  let at = { x: 0, v: 0 };
  let seconds = 0;
  const steps: number[] = [];
  while (seconds < 3 && Math.abs(at.x - target(seconds)) >= 1) {
    seconds += 1 / fps;
    const next = glideStep(at, target(seconds), 1 / fps);
    steps.push(next.x - at.x);
    at = next;
  }
  return { seconds, steps, x: at.x };
}

test("the glide arrives without overshoot, in about the same time at any frame rate", () => {
  const fast = glide(120, () => 1500);
  const slow = glide(20, () => 1500);
  for (const run of [fast, slow]) {
    assert.ok(run.seconds < 1, `arrived in ${run.seconds}s`);
    assert.ok(
      run.steps.every((step) => step >= 0),
      "it never goes back",
    );
    assert.ok(run.x <= 1500.001);
  }
  assert.ok(Math.abs(fast.seconds - slow.seconds) < 0.12);
});

test("a place that moves on the way is reached with no leap", () => {
  // Three agents writing: the end moves down a line several times a second.
  const end = (seconds: number) => 1500 + 24 * Math.floor(seconds * 8);
  const run = glide(60, end);
  assert.ok(Math.max(...run.steps) < 1500 / 5, "no frame crosses a fifth of the way");
  assert.ok(end(run.seconds) - run.x < 48, "it stays within two lines of the end");
});

test("it ends even while words arrive faster than it closes in, and yields to the reader", () => {
  const g = globalThis as unknown as Record<string, unknown>;
  const was = { window: g.window, raf: g.requestAnimationFrame, caf: g.cancelAnimationFrame };
  const frames: ((now: number) => void)[] = [];
  g.window = { matchMedia: () => ({ matches: false }) };
  g.requestAnimationFrame = (f: (now: number) => void) => frames.push(f);
  g.cancelAnimationFrame = () => {};
  try {
    const list = () => {
      const on = new Map<string, () => void>();
      return {
        scrollTop: 0,
        scrollHeight: 2000,
        clientHeight: 500,
        on,
        addEventListener: (type: string, f: () => void) => on.set(type, f),
        removeEventListener: (type: string) => on.delete(type),
      };
    };
    const play = (el: ReturnType<typeof list>, ms: number, each: (now: number) => void) => {
      for (let now = 0; now < ms && frames.length; now += 16) {
        each(now);
        frames.shift()?.(now);
      }
    };
    const busy = list();
    let ended: boolean | undefined;
    glideTo(
      busy as unknown as HTMLElement,
      () => busy.scrollHeight,
      (arrived) => {
        ended = arrived;
      },
    );
    play(busy, 2000, (now) => {
      if (now % 64 === 0) busy.scrollHeight += 24;
    });
    assert.equal(ended, true);
    assert.equal(busy.on.size, 0, "it lets go of the list");

    frames.length = 0;
    const held = list();
    let taken: boolean | undefined;
    glideTo(
      held as unknown as HTMLElement,
      () => held.scrollHeight,
      (arrived) => {
        taken = arrived;
      },
    );
    play(held, 80, () => {});
    held.on.get("wheel")?.();
    const at = held.scrollTop;
    assert.equal(taken, false);
    play(held, 200, () => {});
    assert.equal(held.scrollTop, at, "the reader has it where it was");
  } finally {
    g.window = was.window;
    g.requestAnimationFrame = was.raf;
    g.cancelAnimationFrame = was.caf;
  }
});
