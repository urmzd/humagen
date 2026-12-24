import assert from "node:assert/strict";
import { test } from "node:test";
import type { ThreadPage, ThreadTurn } from "./api.ts";
import { MAX_PAGES, mergeTurns, readFromStart, repliesOutOfPlace, saidTogether } from "./turns.ts";

const turn = (n: number, status = "completed"): ThreadTurn => ({
  kind: "run",
  run: { id: `r${n}`, status } as never,
});
const ids = (ts: ThreadTurn[]) => ts.map((t) => t.run?.id);

test("turns read at different times merge oldest first, each once, the later read winning", () => {
  const merged = mergeTurns([turn(1), turn(2), turn(3, "running")], [turn(3), turn(4)]);
  assert.deepEqual(ids(merged), ["r1", "r2", "r3", "r4"]);
  assert.equal(merged[2]?.run?.status, "completed");
});

test("an answer read before its message was deleted goes with it", () => {
  const message = (id: string, deleted_at?: string): ThreadTurn => ({
    kind: "message",
    message: { id, ...(deleted_at ? { deleted_at } : {}) } as never,
  });
  const answer = (n: number, to: string): ThreadTurn => ({
    kind: "run",
    run: { id: `r${n}`, status: "completed", message: to } as never,
  });
  const before = [message("m-1"), answer(1, "m-1"), message("m-2"), answer(2, "m-2")];
  const now = mergeTurns(before, [message("m-1", "2026-12-24T09:00:00Z"), message("m-2")]);
  assert.deepEqual(
    now.map((t) => t.message?.id ?? t.run?.id),
    ["r2", "m-1", "m-2"],
  );
});

test("a conversation is read from its start, and reading stops after MAX_PAGES", async () => {
  const pages =
    (count: number) =>
    (before?: string): Promise<ThreadPage> => {
      const n = before ? Number(before) : count - 1;
      return Promise.resolve({
        turns: [turn(n)],
        next: n > 0 ? String(n - 1) : null,
      } as ThreadPage);
    };
  const whole = await readFromStart(pages(3));
  assert.deepEqual(ids(whole.turns), ["r0", "r1", "r2"]);
  assert.equal(whole.next, null);
  let reads = 0;
  const long = await readFromStart((before) => {
    reads++;
    return pages(MAX_PAGES + 5)(before);
  });
  assert.equal(reads, MAX_PAGES);
  assert.equal(long.turns.length, MAX_PAGES);
  assert.equal(long.next, "4", "where reading stopped");
});

test("a thread's announcement is one turn whichever read it came in, and is never taken for a run", () => {
  const seed: ThreadTurn = {
    kind: "announcement",
    announcement: {
      id: "m-7",
      kind: "person",
      by: "dana",
      subject: "News",
      at: "2026-10-01T09:00:00Z",
    },
  };
  const withdrawn: ThreadTurn = {
    kind: "announcement",
    announcement: {
      id: "m-7",
      kind: "person",
      by: "dana",
      withdrawn: true,
      at: "2026-10-01T09:00:00Z",
    },
  };
  const runless: ThreadTurn = { kind: "run", run: { id: "" } as never };
  const merged = mergeTurns([seed, turn(1)], [withdrawn, turn(1), runless]);
  assert.equal(merged.length, 3);
  assert.equal(merged[0]?.announcement?.withdrawn, true, "the later read wins");
});

test("only an answer that is not under its own message names it", () => {
  const says = (id: string): ThreadTurn => ({ kind: "message", message: { id } as never });
  const answers = (id: string, message?: string): ThreadTurn => ({
    kind: "run",
    run: { id, message } as never,
  });
  const named = (...turns: ThreadTurn[]) =>
    [...repliesOutOfPlace(turns)].map(([run, m]) => `${run}>${m.id}`);
  assert.deepEqual(named(says("m1"), answers("r1", "m1"), says("m2"), answers("r2", "m2")), []);
  assert.deepEqual(named(says("m1"), answers("r1", "m1"), answers("r1b", "m1")), []);
  // Two people ask before either is answered.
  assert.deepEqual(named(says("m1"), says("m2"), answers("r1", "m1"), answers("r2", "m2")), [
    "r1>m1",
    "r2>m2",
  ]);
  // A run with no message, or one on a page not read, has nothing to name.
  assert.deepEqual(named(says("m2"), answers("r1", "m1"), answers("r0")), []);
});

test("two messages within a minute of each other are one time", () => {
  assert.equal(saidTogether("2026-12-02T12:02:45Z", "2026-12-02T12:03:25Z"), true);
  assert.equal(saidTogether("2026-12-02T12:02:45Z", "2026-12-02T12:03:45Z"), false);
  // Nothing above it, or a time that cannot be read: it says its own.
  assert.equal(saidTogether(undefined, "2026-12-02T12:03:25Z"), false);
  assert.equal(saidTogether("", "2026-12-02T12:03:25Z"), false);
  assert.equal(saidTogether("soon", "2026-12-02T12:03:25Z"), false);
});
