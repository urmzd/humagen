import assert from "node:assert/strict";
import { test } from "node:test";
import { defaultCopy } from "@humagen/components";
import {
  BOT,
  CHANNEL,
  DM,
  deleted,
  direct,
  edited,
  mappedWorld,
  mention,
  OTHER_USER,
  settle,
  tombstone,
  USER,
  type World,
} from "./harness.ts";
import { changeOf, memoryReplies, type Reply, repliesIn } from "./revisions.ts";

const TS = "1700000000.000100";
const LATER = "1700000000.000200";
const EDIT = "1700000001.000100";
const EDIT_2 = "1700000002.000100";

async function deliver(w: World, envelope: Parameters<World["app"]["handle"]>[0], app = w.app) {
  await app.handle(envelope);
  await settle();
}
async function emit(w: World, kind: string, payload?: unknown, run = w.humagen.last.id) {
  w.humagen.emit(run, kind, payload);
  await settle();
}
/** Wait for what the app does after a run asked to stop has ended. */
const wait = async (until: () => boolean, what: string) => {
  for (let i = 0; i < 200 && !until(); i++) await new Promise((r) => setTimeout(r, 5));
  assert.ok(until(), what);
  await settle();
};
const finish = async (w: World, text: string) => {
  await emit(w, "run.accepted.v1");
  await emit(w, "run.completed.v1", { text });
};
const answer = async (w: World, text: string) => {
  await finish(w, text);
  await w.app.idle();
};
/** Every message the app posted, and those of them it has not deleted. */
const posted = (w: World) => w.slack.calls.filter((c) => /startStream|postMessage$/.test(c.method));
const gone = (w: World) => w.slack.of("chat.delete").map((a) => String(a.ts));

test("Slack's events are read as a deletion or an edit only when a person made one", () => {
  const at = { type: "message", channel: CHANNEL };
  const person = { user: USER, ts: TS, text: "hi" };
  const of = (event: object) => changeOf({ ...at, ...event }, BOT)?.kind ?? null;
  assert.equal(
    of({ subtype: "message_deleted", deleted_ts: TS, previous_message: person }),
    "deleted",
  );
  const stone = { subtype: "tombstone", user: "USLACKBOT", ts: TS, thread_ts: TS };
  assert.equal(
    of({ subtype: "message_changed", message: stone, previous_message: person }),
    "deleted",
  );
  const words = { ...person, text: "hello", edited: { user: USER, ts: EDIT } };
  assert.equal(
    of({ subtype: "message_changed", message: words, previous_message: person }),
    "edited",
  );

  const nothing: [string, object][] = [
    ["a new message", person],
    [
      "the app's own message, deleted",
      {
        subtype: "message_deleted",
        deleted_ts: TS,
        previous_message: { user: BOT, bot_id: "B1", ts: TS },
      },
    ],
    [
      "the tombstone going with its last reply",
      { subtype: "message_deleted", deleted_ts: TS, previous_message: stone },
    ],
    [
      "a tombstone that changed",
      { subtype: "message_changed", message: stone, previous_message: stone },
    ],
    [
      "a link that unfurled",
      {
        subtype: "message_changed",
        message: { ...person, attachments: [{}] },
        previous_message: person,
      },
    ],
    [
      "a link that unfurled in a message edited before",
      { subtype: "message_changed", message: words, previous_message: words },
    ],
    [
      "the app's own update",
      { subtype: "message_changed", message: { ...words, user: BOT }, previous_message: person },
    ],
  ];
  for (const [what, event] of nothing) assert.equal(of(event), null, what);
});

test("deleting the message a thread began with removes the answer and archives the conversation", async () => {
  const w = mappedWorld();
  await deliver(w, mention("plan the lease renewal", TS));
  await answer(w, "Here is the plan.");
  const shown = posted(w).length;
  assert.ok(shown > 0);
  // Something else the app said in the thread, which no turn of this process posted.
  w.slack.replies.set(`${CHANNEL}/${TS}`, [
    { ts: TS, user: "USLACKBOT" },
    { ts: "1700000009.000100", user: BOT, text: "a reminder" },
    { ts: "1700000009.000200", user: OTHER_USER, text: "someone else's" },
  ]);
  await deliver(w, tombstone(TS));
  await w.app.idle();
  assert.deepEqual(w.humagen.retracted, [`${CHANNEL}/${TS}`]);
  assert.equal(gone(w).length, shown + 1, "each answer, and the reminder, are deleted");
  assert.ok(gone(w).includes("1700000009.000100"));
  assert.ok(!gone(w).includes("1700000009.000200") && !gone(w).includes(TS));
  // Slack sends the deletion twice, and the message late: nothing more happens.
  await deliver(w, deleted(TS));
  await deliver(w, mention("plan the lease renewal", TS));
  await w.app.idle();
  assert.equal(w.humagen.started.length, 1);
  assert.equal(gone(w).filter((ts) => ts !== "1700000009.000100").length, shown);
});

test("deleting a reply removes its own answer and leaves the rest of the thread", async () => {
  const w = mappedWorld();
  await deliver(w, direct("first question", TS));
  await answer(w, "First answer.");
  const first = posted(w).length;
  await deliver(w, direct("second question", LATER, { thread_ts: TS }));
  await answer(w, "Second answer.");
  await deliver(w, deleted(LATER, { channel: DM, previous: { thread_ts: TS } }));
  await w.app.idle();
  assert.deepEqual(w.humagen.retracted, [`${DM}/${LATER}`]);
  assert.equal(gone(w).length, posted(w).length - first);
});

test("deleting a message being answered stops the run and leaves nothing it wrote", async () => {
  const w = mappedWorld();
  await deliver(w, direct("write a long report", TS));
  const run = w.humagen.last.id;
  await emit(w, "run.accepted.v1");
  await emit(w, "run.delta.text.v1", { text: "Part one. " });
  await deliver(w, direct("and the appendix", LATER, { thread_ts: TS }));
  await deliver(w, deleted(TS, { channel: DM }));
  await wait(() => w.humagen.started.length === 2, "what waited behind it is answered");
  assert.deepEqual(w.humagen.stops, [run]);
  assert.deepEqual(w.slack.openStreams, []);
  assert.equal(gone(w).length, 1);
  assert.doesNotMatch(JSON.stringify(posted(w)), new RegExp(defaultCopy.stopped));
  await answer(w, "The appendix.");
  assert.equal(w.slack.sessionOf(DM, TS), "active");
});

test("deleting a message that waits drops it before it is asked", async () => {
  const w = mappedWorld();
  await deliver(w, direct("first question", TS));
  await deliver(w, direct("never mind this one", LATER, { thread_ts: TS }));
  await deliver(w, deleted(LATER, { channel: DM, previous: { thread_ts: TS } }));
  await answer(w, "First answer.");
  assert.equal(w.humagen.started.length, 1);
  assert.doesNotMatch(JSON.stringify(w.humagen.posts), /never mind/);
});

test("a deletion Humagen could not take is passed on again", async () => {
  const w = mappedWorld();
  await deliver(w, direct("a question", TS));
  await answer(w, "An answer.");
  w.humagen.failRetractions = 2;
  await deliver(w, deleted(TS, { channel: DM }));
  assert.equal(gone(w).length, posted(w).length, "Slack does not wait for it");
  await w.app.idle();
  assert.deepEqual(w.humagen.retracted, [`${DM}/${TS}`]);
});

test("an answer posted by the process before is found and removed", async () => {
  const replies = memoryReplies();
  const w = mappedWorld({ replies });
  await deliver(w, direct("first question", TS));
  await answer(w, "First answer.");
  await deliver(w, direct("second question", LATER, { thread_ts: TS }));
  await answer(w, "Second answer.");
  const all = posted(w).length;
  const next = mappedWorld({ replies }, undefined, undefined, w);
  await deliver(next, deleted(LATER, { channel: DM, previous: { thread_ts: TS } }));
  await next.app.idle();
  assert.equal(gone(w).length, 1);
  await deliver(next, deleted(TS, { channel: DM }));
  await next.app.idle();
  assert.equal(gone(w).length, all);
  assert.deepEqual(replies.list(), []);
});

test("editing a message being answered stops that answer, removes it, and asks again", async () => {
  const w = mappedWorld();
  await deliver(w, direct("plan the lease renewal", TS));
  const old = w.humagen.last.id;
  await emit(w, "run.accepted.v1");
  await emit(w, "run.delta.text.v1", { text: "The lease " });
  await deliver(w, direct("and tell Dana", LATER, { thread_ts: TS }));
  await deliver(
    w,
    edited(TS, "plan the lease renewal", "plan the contract renewal", EDIT, { channel: DM }),
  );
  await wait(() => w.humagen.started.length === 2, "the edited message is asked");
  assert.deepEqual(w.humagen.stops, [old]);
  assert.equal(w.humagen.runs.get(old)?.status, "stopped", "the two never work at once");
  assert.equal(w.humagen.started[1]?.text, "plan the contract renewal");
  assert.equal(w.humagen.posts.at(-1)?.surface.edited, EDIT);
  assert.equal(gone(w).length, 1, "what the old answer had said is gone");
  await finish(w, "The contract.");
  await wait(() => w.humagen.started.length === 3, "what waited behind it is asked");
  assert.equal(w.humagen.started[2]?.text, "and tell Dana", "in its turn");
  await answer(w, "Told.");
  // The reaction follows one question through, without starting over.
  const eyes = w.slack.of("reactions.add").filter((a) => a.timestamp === TS && a.name === "eyes");
  assert.equal(eyes.length, 1);
});

test("a message edited twice while its answer stops is asked once, as it reads last", async () => {
  const w = mappedWorld();
  await deliver(w, direct("book a room", TS));
  await emit(w, "run.accepted.v1");
  await deliver(w, edited(TS, "book a room", "book a big room", EDIT, { channel: DM }));
  await deliver(w, edited(TS, "book a big room", "book two rooms", EDIT_2, { channel: DM }));
  await wait(() => w.humagen.started.length === 2, "it is asked again");
  await answer(w, "Booked.");
  assert.deepEqual(
    w.humagen.started.map((r) => r.text),
    ["book a room", "book two rooms"],
  );
  // Deleted while it stops for an edit, it is not asked at all.
  const x = mappedWorld();
  await deliver(x, direct("book a room", TS));
  await emit(x, "run.accepted.v1");
  await deliver(x, edited(TS, "book a room", "book a big room", EDIT, { channel: DM }));
  await deliver(x, deleted(TS, { channel: DM }));
  await x.app.idle();
  assert.equal(x.humagen.started.length, 1);
  assert.deepEqual(x.humagen.retracted, [`${DM}/${TS}`]);
});

test("editing a message that waits changes what will be asked, and starts nothing", async () => {
  const w = mappedWorld();
  await deliver(w, direct("first question", TS));
  await deliver(w, direct("what about Tuesday?", LATER, { thread_ts: TS }));
  await deliver(
    w,
    edited(LATER, "what about Tuesday?", "what about Friday?", EDIT, {
      channel: DM,
      thread_ts: TS,
    }),
  );
  await finish(w, "First answer.");
  await wait(() => w.humagen.started.length === 2, "it is asked");
  await answer(w, "Friday works.");
  assert.deepEqual(
    w.humagen.started.map((r) => r.text),
    ["first question", "what about Friday?"],
  );
  assert.deepEqual(w.humagen.stops, []);
});

test("editing an answered message keeps the answer and gives Humagen the new words", async () => {
  const w = mappedWorld();
  await deliver(w, mention("the budget is 10", TS));
  await answer(w, "Noted.");
  await deliver(w, edited(TS, `<@${BOT}> the budget is 10`, `<@${BOT}> the budget is 20`, EDIT));
  await w.app.idle();
  assert.equal(w.humagen.started.length, 1);
  assert.deepEqual(gone(w), []);
  const kept = w.humagen.posts.at(-1);
  assert.equal(kept?.text, "the budget is 20");
  assert.equal(kept?.post_only, true);
  assert.equal(kept?.surface.edited, EDIT);
});

test("an edit that adds the app's mention asks it, once however Slack tells it", async () => {
  const w = mappedWorld();
  const words = `<@${BOT}> what broke the build?`;
  await deliver(w, edited(TS, "what broke the build?", words, EDIT));
  // Slack may deliver the mention of an edited message as its own event too.
  await deliver(w, mention("what broke the build?", TS));
  await answer(w, "The migration.");
  assert.deepEqual(
    w.humagen.started.map((r) => r.text),
    ["what broke the build?"],
  );
  assert.equal(
    w.humagen.posts.at(-1)?.surface.edited,
    undefined,
    "Humagen never had it: it is new",
  );
});

test("an edit of a channel message that never mentioned the app is not read", async () => {
  const w = mappedWorld();
  await deliver(w, edited(TS, "lunch at noon", "lunch at one", EDIT));
  await w.app.idle();
  assert.deepEqual(w.humagen.posts, []);
  // Nor is one by someone the client maps to nobody.
  await deliver(w, edited(TS, "hi", `<@${BOT}> hi`, EDIT, { user: "U09NOBODY" }));
  await w.app.idle();
  assert.deepEqual(w.humagen.posts, []);
});

test("a quiet run is stopped too when its message is edited or deleted, and its end is not posted", async () => {
  for (const what of ["edited", "deleted"] as const) {
    const w = mappedWorld({ stallMs: 30, slowPollMs: 40 });
    await deliver(w, direct("a very long job", TS));
    const run = w.humagen.last.id;
    await emit(w, "run.accepted.v1");
    await wait(() => w.logs.some((l) => /quiet for/.test(l)), "it went quiet");
    await deliver(
      w,
      what === "edited"
        ? edited(TS, "a very long job", "a short job", EDIT, { channel: DM })
        : deleted(TS, { channel: DM }),
    );
    if (what === "edited") {
      await wait(() => w.humagen.started.length === 2, "the new words are asked");
      assert.equal(w.humagen.started[1]?.text, "a short job");
      await answer(w, "Done.");
    }
    await w.app.idle();
    assert.doesNotMatch(JSON.stringify(posted(w)), new RegExp(defaultCopy.stopped), what);
    if (what === "edited") assert.deepEqual(w.humagen.stops, [run]);
    else assert.equal(w.humagen.started.length, 1);
    assert.equal(w.slack.sessionOf(DM, TS), "active", what);
  }
});

test("answers are remembered up to a number, the oldest message's forgotten first", () => {
  const kept = new Map<string, Reply>();
  const replies = repliesIn(kept, 2);
  for (const ts of ["3.0", "1.0", "2.0"])
    replies.set({ key: ts, channel: CHANNEL, threadTs: ts, ts, messages: [] });
  assert.deepEqual([...kept.keys()], ["3.0", "2.0"]);
});
