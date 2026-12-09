import assert from "node:assert/strict";
import { test } from "node:test";
import { reduce, type Turn } from "@humagen/core";
import { doneTurn, streamingTurn, waitingTurn } from "@humagen/core/fixtures";
import { CHANNEL, FakeSlack, TEAM, USER } from "./harness.ts";
import { Presenter, STREAM_OPEN_MS } from "./present.tsx";

const THREAD = "1700000000.000100";
const target = {
  channel: CHANNEL,
  threadTs: THREAD,
  triggerTs: THREAD,
  recipientUser: USER,
  recipientTeam: TEAM,
};

/** A turn still working on one task with this title. */
const doing = (title: string): Turn => ({
  ...streamingTurn,
  tasks: [{ id: `t-${title}`, title, status: "in_progress" }],
});

/** A turn that has begun and has nothing to show yet. */
const begun: Turn = { ...streamingTurn, text: "", tasks: [], planTitle: undefined };

/** The same turn with more words. */
const saying = (text: string): Turn => ({ ...streamingTurn, text });

/** A presenter on a clock the test moves. */
function presenter(slack: FakeSlack, opts: ConstructorParameters<typeof Presenter>[2] = {}) {
  const clock = { at: 0 };
  const p = new Presenter(slack, target, { now: () => clock.at, ...opts });
  return { p, clock };
}

const stopsOf = (slack: FakeSlack) => slack.of("chat.stopStream");

test("no message opens before there is something to show: the session says the run has begun", async () => {
  const slack = new FakeSlack();
  const { p } = presenter(slack);
  await p.update(begun);
  assert.deepEqual(slack.of("chat.startStream"), [], "no empty message");
  assert.deepEqual(slack.statuses, ["processing"]);
  await p.update(doing("Checking recent deploys"));
  assert.equal(slack.of("chat.startStream").length, 1, "the first step opens the message");
  await p.finish(doneTurn);
  assert.deepEqual(slack.statuses, ["processing", "active"]);
});

test("one writer: every close says the session's status, and no status line is set", async () => {
  const slack = new FakeSlack();
  const { p } = presenter(slack);
  await p.update(doing("Checking recent deploys"));
  await p.finish(doneTurn);
  assert.deepEqual(
    stopsOf(slack).map((a) => a.session_status),
    ["active"],
  );
  assert.deepEqual(slack.of("assistant.threads.setStatus"), []);
  assert.equal(slack.sessionOf(CHANNEL, THREAD), "active");
});

test("a long answer goes on in a new message without the session leaving processing", async () => {
  const slack = new FakeSlack();
  const { p } = presenter(slack);
  const words = "The deploy changed the pool size of the payments service. ".repeat(400);
  await p.update(saying(words));
  assert.ok(slack.of("chat.startStream").length > 1, "the answer took more than one message");
  assert.ok(
    stopsOf(slack).every((a) => a.session_status === "processing"),
    "a page break keeps the session processing",
  );
  assert.deepEqual(slack.statuses, ["processing"], "Stop never went away mid-answer");
  await p.finish({ ...doneTurn, text: words });
  assert.deepEqual(slack.statuses, ["processing", "active"]);
});

test("a question suspends the session, and the close of its stream says so", async () => {
  const slack = new FakeSlack();
  const { p } = presenter(slack);
  await p.update(doing("Checking recent deploys"));
  await p.pause(waitingTurn);
  assert.equal(stopsOf(slack).at(-1)?.session_status, "suspended");
  assert.equal(slack.sessionOf(CHANNEL, THREAD), "suspended", "not left active by the close");
  assert.deepEqual(slack.statuses, ["processing", "suspended"]);
});

test("a question asked before anything was shown opens a message of its own, closed with its card", async () => {
  const slack = new FakeSlack();
  const { p } = presenter(slack);
  await p.update(begun);
  await p.pause({ ...waitingTurn, text: "", tasks: [], planTitle: undefined });
  assert.equal(slack.of("chat.startStream").length, 1);
  const closed = stopsOf(slack);
  assert.equal(closed.length, 1, "closed at once: no message stays empty");
  assert.match(JSON.stringify(closed[0]?.blocks), /"actions"/);
  assert.equal(slack.sessionOf(CHANNEL, THREAD), "suspended");
});

test("an answer that arrives whole still streams, and closes at once", async () => {
  const slack = new FakeSlack();
  const { p } = presenter(slack);
  await p.update(begun);
  await p.finish(doneTurn);
  assert.equal(slack.of("chat.startStream").length, 1);
  assert.match(slack.streamed, /14:52/);
  assert.deepEqual(slack.of("chat.postMessage"), []);
  assert.deepEqual(slack.statuses, ["processing", "active"]);
});

test("a message open nearly 10 minutes is closed before Slack's limit, and the turn goes on in a new one", async () => {
  const slack = new FakeSlack();
  const { p, clock } = presenter(slack);
  await p.update(doing("Checking recent deploys"));
  const [first] = slack.openStreams;
  assert.equal(p.due, false);
  clock.at = STREAM_OPEN_MS;
  assert.equal(p.due, true, "the host is asked to look now");
  await p.update({ ...doing("Checking recent deploys"), text: `${streamingTurn.text} at 14:50.` });
  const closed = stopsOf(slack)[0] ?? {};
  assert.equal(closed.ts, first);
  assert.equal(closed.session_status, "processing");
  const settled = slack
    .of("chat.appendStream")
    .flatMap((a) => a.chunks as { type: string; id?: string; status?: string }[])
    .find(
      (c) =>
        c.type === "task_update" && c.id === "t-Checking recent deploys" && c.status === "complete",
    );
  assert.ok(settled, "a running step is settled before its message closes");
  assert.equal(slack.of("chat.startStream").length, 2, "what is new opens the next message");
  assert.equal(p.due, false);
  await p.finish(doneTurn);
  assert.deepEqual(slack.statuses, ["processing", "active"]);
});

test("a quiet run's message is closed before Slack's limit even when nothing new arrives", async () => {
  const slack = new FakeSlack();
  const { p, clock } = presenter(slack);
  const turn = doing("Checking recent deploys");
  await p.update(turn);
  clock.at = STREAM_OPEN_MS + 1;
  await p.update(turn);
  assert.equal(stopsOf(slack).length, 1);
  assert.deepEqual(slack.openStreams, [], "no empty message waits for the next words");
  assert.equal(slack.sessionOf(CHANNEL, THREAD), "processing", "Stop stays available");
});

test("a message Slack closed on its own keeps what it shows, and the turn goes on without repeating it", async () => {
  const slack = new FakeSlack();
  const logged: string[] = [];
  const { p } = presenter(slack, { log: (l) => logged.push(l) });
  await p.update(saying("The error rate started climbing at 14:52"));
  const [first = ""] = slack.openStreams;
  slack.expire(first);
  assert.equal(slack.sessionOf(CHANNEL, THREAD), "active", "Slack let the session go");
  await p.update(saying("The error rate started climbing at 14:52, two minutes after a deploy."));
  assert.equal(slack.of("chat.startStream").length, 2);
  assert.equal(slack.sessionOf(CHANNEL, THREAD), "processing", "and the new message takes it back");
  await p.finish({
    ...doneTurn,
    text: "The error rate started climbing at 14:52, two minutes after a deploy.",
  });
  assert.deepEqual(slack.of("chat.postMessage"), [], "the answer is not posted again");
  assert.equal(slack.sessionOf(CHANNEL, THREAD), "active");
  assert.ok(logged.some((l) => l.includes("closed by Slack")));
});

test("after Stop, what was streamed stays as Slack closed it, and only the end follows", async () => {
  const slack = new FakeSlack();
  const { p } = presenter(slack);
  const said = "The error rate on payments-api started climbing at 14:52";
  await p.update(saying(said));
  p.stoppedInSlack(slack.pressStop(CHANNEL, THREAD));
  await p.update(saying(`${said}, two minutes after`));
  assert.equal(slack.of("chat.startStream").length, 1, "no new message opens after Stop");
  const appends = slack.of("chat.appendStream").length;
  const stopped = reduce(saying(`${said}, two minutes after`), { type: "turn.stopped" });
  await p.finish(stopped);
  assert.equal(
    slack.of("chat.appendStream").length,
    appends,
    "nothing is sent to the closed message",
  );
  const posted = slack.of("chat.postMessage");
  assert.equal(posted.length, 1, "the end is one message");
  assert.doesNotMatch(JSON.stringify(posted[0]?.blocks), /14:52/, "the answer is not posted again");
  assert.equal(slack.sessionOf(CHANNEL, THREAD), "active");
});

test("a Stop that closed none of this turn's messages changes nothing here", async () => {
  const slack = new FakeSlack();
  const { p } = presenter(slack);
  await p.update(doing("Checking recent deploys"));
  p.stoppedInSlack(["1111111111.000100"]);
  await p.finish(doneTurn);
  assert.equal(stopsOf(slack).length, 1);
  assert.deepEqual(slack.of("chat.postMessage"), []);
});

test("a bridged outcome sets no session status and opens no stream", async () => {
  const slack = new FakeSlack();
  const p = new Presenter(slack, target, { outcomesOnly: true });
  await p.update(doing("Checking recent deploys"));
  await p.finish(doneTurn);
  assert.deepEqual(slack.statuses, []);
  assert.deepEqual(slack.of("chat.startStream"), []);
});

const barbara = (agent: string) =>
  agent === streamingTurn.agent.name
    ? {
        username: "Barbara",
        icon_url: `https://humagen.example/agent-marks/acme/${"a".repeat(32)}.png`,
      }
    : undefined;

test("an agent with a look answers as itself: its name and picture on the stream and the Working indicator", async () => {
  const slack = new FakeSlack();
  const p = new Presenter(slack, target, { now: () => 0, authorOf: barbara });
  await p.update(doing("Reading the reports"));
  await p.finish(doneTurn);
  const working = slack.of("agents.sessions.setStatus")[0] ?? {};
  assert.equal(working.username, "Barbara", "Stop says whose work it stops");
  assert.match(String(working.icon_url), /agent-marks/);
  const opened = slack.of("chat.startStream")[0] ?? slack.of("chat.postMessage")[0] ?? {};
  assert.equal(opened.username, "Barbara");
  assert.match(String(opened.icon_url), /agent-marks/);
});

test("an agent nobody styled answers as the app", async () => {
  const slack = new FakeSlack();
  const p = new Presenter(slack, target, { now: () => 0, authorOf: () => undefined });
  await p.update(doing("Reading the reports"));
  await p.finish(doneTurn);
  for (const c of slack.calls) assert.equal(c.args.username, undefined, c.method);
});

test("an install without chat:write.customize posts as the app, and the answer still arrives", async () => {
  const slack = new FakeSlack();
  slack.failing["chat.startStream"] = (args) => (args.username ? "missing_scope" : undefined);
  slack.failing["agents.sessions.setStatus"] = (args) =>
    args.username ? "missing_scope" : undefined;
  const logged: string[] = [];
  const p = new Presenter(slack, target, {
    now: () => 0,
    authorOf: barbara,
    log: (l) => logged.push(l),
  });
  await p.update(doing("Reading the reports"));
  await p.finish(doneTurn);
  const streams = slack.of("chat.startStream");
  assert.ok(streams.length > 0 || slack.of("chat.postMessage").length > 0, "the answer was posted");
  assert.ok(logged.some((l) => l.includes("posting as the app")));
  const last = slack.calls.at(-1);
  assert.equal(last?.args.username, undefined, "once refused, the rest are the app's");
});

test("a session that refuses the agent's name shows the app's, and the messages stay the agent's", async () => {
  const slack = new FakeSlack();
  slack.failing["agents.sessions.setStatus"] = (args) =>
    args.username ? "invalid_arguments" : undefined;
  const logged: string[] = [];
  const p = new Presenter(slack, target, {
    now: () => 0,
    authorOf: barbara,
    log: (l) => logged.push(l),
  });
  await p.update(doing("Reading the reports"));
  await p.finish(doneTurn);
  assert.deepEqual(slack.statuses, ["processing", "active"]);
  assert.equal(slack.of("chat.startStream")[0]?.username, "Barbara");
  assert.ok(logged.some((l) => l.includes("showing the session as the app")));
});
