import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import type { ThreadPage } from "./api.ts";
import { forgetStarted, keepStarted, STARTED_KEEP_MS, startedPage } from "./started.ts";

const page = (id: string) =>
  ({
    thread: { id },
    turns: [],
    next: null,
    answers: { agent: "lead", from: "session" },
  }) as unknown as ThreadPage;

afterEach(() => forgetStarted());

test("a started session opens its conversation for a moment, then is let go", (t) => {
  t.mock.timers.enable({ apis: ["Date"], now: 1_000_000 });
  const started = page("s_a");
  keepStarted(started);
  assert.equal(startedPage("s_a"), started);
  assert.equal(startedPage("s_a"), started, "looking does not take it: a second draw finds it too");
  assert.equal(startedPage("s_b"), undefined);
  t.mock.timers.tick(STARTED_KEEP_MS + 1);
  assert.equal(startedPage("s_a"), undefined, "a conversation opened later reads afresh");
});

test("a newer session replaces the one kept, and forgetting lets it go", (t) => {
  t.mock.timers.enable({ apis: ["Date"], now: 1_000_000 });
  keepStarted(page("s_old"));
  keepStarted(page("s_new"));
  assert.equal(startedPage("s_old"), undefined);
  assert.ok(startedPage("s_new"));
  forgetStarted("s_old");
  assert.ok(startedPage("s_new"), "forgetting another session keeps this one");
  forgetStarted("s_new");
  assert.equal(startedPage("s_new"), undefined);
});
