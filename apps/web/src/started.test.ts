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

test("keeping a session lets go of those kept long ago, and forgetting lets go of all", (t) => {
  t.mock.timers.enable({ apis: ["Date"], now: 1_000_000 });
  keepStarted(page("s_old"));
  t.mock.timers.tick(STARTED_KEEP_MS + 1);
  keepStarted(page("s_new"));
  assert.ok(startedPage("s_new"));
  forgetStarted();
  assert.equal(startedPage("s_new"), undefined);
});
