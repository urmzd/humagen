import assert from "node:assert/strict";
import { test } from "node:test";
import { HOLD_MS, holdFor, mark, pending, settled, swap, track } from "./transition.ts";

test("a change of screen waits for the reads in flight, and no longer than it may", async () => {
  let finish = () => {};
  const read = track(new Promise<void>((resolve) => (finish = resolve)));
  assert.equal(pending(), 1);
  let done = false;
  const waiting = settled(1000).then(() => (done = true));
  await new Promise((r) => setTimeout(r, 20));
  assert.equal(done, false, "still waiting on the read");
  finish();
  await read;
  await waiting;
  assert.equal(pending(), 0);
  // A read that never lands holds the screen only up to the cap.
  track(new Promise(() => {}));
  const started = Date.now();
  await settled(60);
  assert.ok(Date.now() - started < 500);
});

test("a read that fails is counted out too", async () => {
  const before = pending();
  await track(Promise.reject(new Error("no"))).catch(() => {});
  assert.equal(pending(), before);
});

test("without view transitions a change of screen is applied at once", () => {
  const was = globalThis.document;
  globalThis.document = { visibilityState: "visible" } as Document;
  try {
    let applied = false;
    swap(() => {
      applied = true;
    });
    assert.equal(applied, true);
  } finally {
    globalThis.document = was;
  }
});

test("a change of screen waits on the reads it starts, not on one already in flight", async () => {
  // A poll, or a list that was being read before the press: it never lands here.
  const before = pending();
  void track(new Promise(() => {}));
  const since = mark();
  // The next screen reads nothing: it shows after the quiet moment, not at the cap.
  let started = Date.now();
  await settled(1000, 32, since);
  assert.ok(
    Date.now() - started < 300,
    `held ${Date.now() - started} ms by a read that was not its own`,
  );
  // The next screen starts a read: that one is waited for.
  let finish = () => {};
  const own = track(new Promise<void>((resolve) => (finish = resolve)));
  let done = false;
  started = Date.now();
  const waiting = settled(1000, 32, since).then(() => (done = true));
  await new Promise((r) => setTimeout(r, 80));
  assert.equal(done, false, "still waiting on its own read");
  finish();
  await own;
  await waiting;
  assert.ok(Date.now() - started < 600);
  assert.equal(pending(), before + 1, "the earlier read is still in flight, and held nothing");
});

test("a read its own read starts is waited for too", async () => {
  const since = mark();
  let second = () => {};
  const first = track(Promise.resolve()).then(() =>
    track(new Promise<void>((resolve) => (second = resolve))),
  );
  let done = false;
  const waiting = settled(1000, 32, since).then(() => (done = true));
  await new Promise((r) => setTimeout(r, 90));
  assert.equal(done, false, "the read that followed is in flight");
  second();
  await first;
  await waiting;
});

test("a hold is kept where reads are fast and dropped where they outlast it", async () => {
  const read = (ms: number) => track(new Promise<void>((resolve) => setTimeout(resolve, ms)));
  // Nine fast reads: the hold can bridge a screen's reads, so it stays.
  await Promise.all(Array.from({ length: 9 }, () => read(5)));
  assert.equal(holdFor(), HOLD_MS);
  // Reads that take half the hold or more, as over a slow connection: the
  // hold would end before they land, so the next screen shows after a moment.
  await Promise.all(Array.from({ length: 9 }, () => read(HOLD_MS / 2 + 20)));
  assert.ok(holdFor() < 100, `held ${holdFor()} ms for reads the hold cannot bridge`);
  // One slow read among fast ones does not drop the hold.
  await Promise.all(Array.from({ length: 8 }, () => read(5)));
  await read(HOLD_MS);
  assert.equal(holdFor(), HOLD_MS);
});
