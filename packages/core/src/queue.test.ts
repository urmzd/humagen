import { describe, expect, it } from "vitest";
import {
  emptyQueue,
  type QueueAction,
  type QueueEffect,
  type QueueState,
  queueReduce,
  restoredQueue,
} from "./queue";

const msg = (id: string) => ({ id, text: id, queuedAt: id });

function run(actions: QueueAction[], start: QueueState = emptyQueue()) {
  const effects: QueueEffect[] = [];
  const state = actions.reduce((s, a) => {
    const [next, effect] = queueReduce(s, a);
    effects.push(effect);
    return next;
  }, start);
  return { state, effects };
}

describe("queue", () => {
  it("retains uploaded bytes with the edited message through a rejected send and retry", () => {
    const upload = { name: "capture.png", data: "AAECAw==" };
    const queued = { ...msg("photo"), uploads: [upload] };
    const { state, effects } = run([
      { type: "send", message: msg("running") },
      { type: "send", message: queued },
      { type: "edit", id: "photo", text: "inspect the image" },
      { type: "turnEnded", outcome: "done" },
      { type: "rejected" },
      { type: "resume" },
    ]);
    expect(state.current?.uploads).toEqual([upload]);
    expect(state.current?.text).toBe("inspect the image");
    const last = effects.at(-1);
    expect(last?.type).toBe("start");
    if (last?.type === "start") expect(last.message.uploads).toEqual([upload]);
  });

  it("keeps distinct picks for identical messages through editing and retry", () => {
    const first = { ...msg("a"), text: "same", pick: { agent: "writer", fresh: true } };
    const second = { ...msg("b"), text: "same", pick: { agent: "analyst" } };
    const { state, effects } = run([
      { type: "send", message: msg("running") },
      { type: "send", message: first },
      { type: "send", message: second },
      { type: "edit", id: "a", text: "edited" },
      { type: "turnEnded", outcome: "done" },
      { type: "rejected" },
      { type: "resume" },
      { type: "turnEnded", outcome: "done" },
    ]);
    expect(effects[4]).toEqual({ type: "start", message: { ...first, text: "edited" } });
    expect(effects[6]).toEqual(effects[4]);
    expect(effects[7]).toEqual({ type: "start", message: second });
    expect(state.current).toEqual(second);
  });
  it("keeps a rejected post editable ahead of later messages without retrying", () => {
    const { state, effects } = run([
      { type: "send", message: msg("a") },
      { type: "send", message: msg("b") },
      { type: "rejected" },
    ]);
    expect(state).toMatchObject({
      status: "held",
      current: null,
      heldReason: "failed",
      pending: [msg("a"), msg("b")],
    });
    expect(effects[2]).toEqual({ type: "none" });
    const edited = queueReduce(state, { type: "edit", id: "a", text: "corrected" })[0];
    expect(queueReduce(edited, { type: "resume" })[1]).toEqual({
      type: "start",
      message: { ...msg("a"), text: "corrected" },
    });
    expect(queueReduce(state, { type: "rejected" })[0]).toEqual(state);
  });
  it("starts immediately when idle and queues while running", () => {
    const { state, effects } = run([
      { type: "send", message: msg("a") },
      { type: "send", message: msg("b") },
    ]);
    expect(effects[0]).toEqual({ type: "start", message: msg("a") });
    expect(effects[1]).toEqual({ type: "none" });
    expect(state.pending.map((m) => m.id)).toEqual(["b"]);
  });

  it("auto mode releases the next message when a turn completes", () => {
    const { state, effects } = run([
      { type: "send", message: msg("a") },
      { type: "send", message: msg("b") },
      { type: "turnEnded", outcome: "done" },
    ]);
    expect(effects[2]).toEqual({ type: "start", message: msg("b") });
    expect(state.status).toBe("running");
  });

  it("manual mode holds until resume", () => {
    const { state } = run(
      [
        { type: "send", message: msg("a") },
        { type: "send", message: msg("b") },
        { type: "turnEnded", outcome: "done" },
      ],
      emptyQueue("manual"),
    );
    expect(state).toMatchObject({ status: "held", heldReason: "manual" });
    expect(queueReduce(state, { type: "resume" })[1]).toEqual({ type: "start", message: msg("b") });
  });

  it("never runs queued work after a failure or a plain stop", () => {
    const failed = run([
      { type: "send", message: msg("a") },
      { type: "send", message: msg("b") },
      { type: "turnEnded", outcome: "failed" },
    ]);
    expect(failed.state).toMatchObject({ status: "held", heldReason: "failed" });
    const stopped = run([
      { type: "send", message: msg("a") },
      { type: "send", message: msg("b") },
      { type: "stop" },
      { type: "turnEnded", outcome: "stopped" },
    ]);
    expect(stopped.state).toMatchObject({ status: "held", heldReason: "stopped" });
  });

  it("send now interrupts, then runs the new message ahead of the queue", () => {
    const { state, effects } = run([
      { type: "send", message: msg("a") },
      { type: "send", message: msg("b") },
      { type: "sendNow", message: msg("c") },
      { type: "turnEnded", outcome: "stopped" },
    ]);
    expect(effects[2]).toEqual({ type: "interrupt" });
    expect(effects[3]).toEqual({ type: "start", message: msg("c") });
    expect(state.pending.map((m) => m.id)).toEqual(["b"]);
  });

  it("promotes, edits, moves and removes queued messages", () => {
    const { state, effects } = run([
      { type: "send", message: msg("a") },
      { type: "send", message: msg("b") },
      { type: "send", message: msg("c") },
      { type: "move", id: "c", to: 0 },
      { type: "edit", id: "b", text: "b2" },
      { type: "promote", id: "b" },
    ]);
    expect(effects[5]).toEqual({ type: "interrupt" });
    expect(state.pending.map((m) => [m.id, m.text])).toEqual([
      ["b", "b2"],
      ["c", "c"],
    ]);
  });
});

describe("adopt", () => {
  it("takes a reply already in flight as the running turn without starting anything", () => {
    const { state, effects } = run([
      { type: "adopt", message: msg("a") },
      { type: "send", message: msg("b") },
    ]);
    expect(state.status).toBe("running");
    expect(state.current?.id).toBe("a");
    expect(state.pending.map((m) => m.id)).toEqual(["b"]);
    expect(effects.map((e) => e.type)).toEqual(["none", "none"]);
  });

  it("is ignored while a turn already runs", () => {
    const { state } = run([
      { type: "send", message: msg("a") },
      { type: "adopt", message: msg("b") },
    ]);
    expect(state.current?.id).toBe("a");
  });

  it("can be stopped, and releases the queue when it ends", () => {
    const { state, effects } = run([
      { type: "adopt", message: msg("a") },
      { type: "send", message: msg("b") },
      { type: "turnEnded", outcome: "done" },
    ]);
    expect(state.current?.id).toBe("b");
    expect(effects.at(-1)?.type).toBe("start");
    expect(
      queueReduce(run([{ type: "adopt", message: msg("a") }]).state, { type: "stop" })[1].type,
    ).toBe("interrupt");
  });

  it("a message sent past held ones leaves them held when it ends", () => {
    let state = emptyQueue("auto");
    const a = msg("a");
    const b = msg("b");
    const c = msg("c");
    [state] = queueReduce(state, { type: "send", message: a });
    [state] = queueReduce(state, { type: "send", message: b });
    [state] = queueReduce(state, { type: "turnEnded", outcome: "failed" });
    expect(state).toMatchObject({ status: "held", heldReason: "failed" });
    [state] = queueReduce(state, { type: "sendNow", message: c });
    expect(state).toMatchObject({ status: "running", current: c });
    const [after, effect] = queueReduce(state, { type: "turnEnded", outcome: "done" });
    expect(after).toMatchObject({ status: "held", heldReason: "failed" });
    expect(after.pending.map((m) => m.id)).toEqual(["b"]);
    expect(effect).toEqual({ type: "none" });
  });

  it("messages kept over a reload wait for the person, also past a reply in flight", () => {
    expect(restoredQueue([])).toEqual(emptyQueue());
    let state = restoredQueue([msg("a"), msg("b")]);
    expect(state).toMatchObject({ status: "held", heldReason: "reloaded" });
    let effect: unknown;
    [state, effect] = queueReduce(state, { type: "adopt", message: msg("live") });
    expect(state.status).toBe("running");
    expect(effect).toEqual({ type: "none" });
    [state, effect] = queueReduce(state, { type: "turnEnded", outcome: "done" });
    expect(state).toMatchObject({ status: "held", heldReason: "reloaded" });
    expect(effect).toEqual({ type: "none" });
    [state, effect] = queueReduce(state, { type: "resume" });
    expect(effect).toEqual({ type: "start", message: msg("a") });
    expect(state.pending).toEqual([msg("b")]);
  });

  it("a rejected send past held messages, once resumed, runs the rest as usual", () => {
    let state = emptyQueue("auto");
    [state] = queueReduce(state, { type: "send", message: msg("a") });
    [state] = queueReduce(state, { type: "send", message: msg("b") });
    [state] = queueReduce(state, { type: "turnEnded", outcome: "failed" });
    [state] = queueReduce(state, { type: "sendNow", message: msg("c") });
    [state] = queueReduce(state, { type: "rejected" });
    expect(state).toMatchObject({ status: "held", heldReason: "failed" });
    [state] = queueReduce(state, { type: "resume" });
    expect(state).toMatchObject({ status: "running", current: msg("c") });
    const [after, effect] = queueReduce(state, { type: "turnEnded", outcome: "done" });
    expect(after.status).toBe("running");
    expect(effect).toEqual({ type: "start", message: msg("b") });
  });
});
