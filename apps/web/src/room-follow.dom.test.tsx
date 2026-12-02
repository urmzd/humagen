import assert from "node:assert/strict";
import { test } from "node:test";
import { followRoom } from "./roomFollow.ts";

type Frame = { data: string };

/** One event source that hands frames to whoever follows it. */
function source() {
  const original = globalThis.EventSource;
  const listeners = new Map<string, (event: Frame) => void>();
  let opened = 0;
  class Source {
    url: string;
    constructor(url: string) {
      this.url = url;
      opened++;
    }
    addEventListener(type: string, callback: (event: Frame) => void) {
      listeners.set(type, callback);
    }
    close() {}
  }
  globalThis.EventSource = Source as unknown as typeof EventSource;
  return {
    send: (type: string, session: unknown) =>
      listeners.get(type)?.({ data: JSON.stringify(session) }),
    opened: () => opened,
    restore: () => {
      globalThis.EventSource = original;
    },
  };
}

test("a session's room is handed each session its stream brings, and asks for no read", async () => {
  const stream = source();
  try {
    const got: string[] = [];
    let reads = 0;
    const stop = followRoom(
      "s_room",
      () => reads++,
      5,
      (session) => got.push(`${session.id}:${session.messages.length}`),
    );
    assert.equal(stream.opened(), 1);
    // The stream opens with the session as it stands, then sends it again as it changes.
    stream.send("session", { id: "s_room", messages: [] });
    stream.send("session", { id: "s_room", messages: [{}] });
    await new Promise((r) => setTimeout(r, 30));
    assert.deepEqual(got, ["s_room:0", "s_room:1"]);
    assert.equal(reads, 0, "what the stream brought is not read again");
    stop();
  } finally {
    stream.restore();
  }
});

test("without a taker, a session's frames still ask for one read, after a moment", async () => {
  const stream = source();
  try {
    let reads = 0;
    const stop = followRoom("s_plain", () => reads++, 5);
    stream.send("session", { id: "s_plain", messages: [] });
    stream.send("session", { id: "s_plain", messages: [] });
    await new Promise((r) => setTimeout(r, 40));
    assert.equal(reads, 1, "two frames close together are one read");
    stop();
  } finally {
    stream.restore();
  }
});
