import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { type LiveBrowser, type LiveLink, LiveRefusal, LiveVoice } from "./LiveVoice.tsx";
import type { LiveMessage, MicEnvironment } from "./liveVoice.ts";

const words = defaultCopy.liveVoice;

afterEach(() => cleanup());

/** A browser whose microphone, server and socket a test decides. */
function fakeBrowser(o: { env?: Partial<MicEnvironment>; status?: number; refuse?: LiveRefusal }) {
  const said: string[] = [];
  let send: ((m: LiveMessage) => void) | undefined;
  let lose: ((lost: boolean) => void) | undefined;
  const asked: string[] = [];
  const browser: LiveBrowser = {
    environment: async () => ({ secure: true, capable: true, ...o.env }),
    ask: async (session) => {
      asked.push(session);
      return o.status ?? 204;
    },
    open: async (_session, on) => {
      if (o.refuse) throw o.refuse;
      send = on.message;
      lose = on.closed;
      const link: LiveLink = {
        interrupt: () => said.push("interrupt"),
        end: () => said.push("end"),
        level: () => 0,
      };
      return link;
    },
  };
  return {
    browser,
    said,
    asked,
    server: (m: LiveMessage) => act(() => send?.(m)),
    lose: () => act(() => lose?.(true)),
  };
}

test("live voice off says why and offers the voice note instead", async () => {
  const calls: string[] = [];
  const f = fakeBrowser({});
  render(
    <LiveVoice
      session="s1"
      live={false}
      browser={f.browser}
      onFallback={() => calls.push("fallback")}
      onEnd={() => calls.push("end")}
    />,
  );
  await screen.findByText(words.unavailable.off?.[0] ?? "");
  assert.equal(f.asked.length, 0, "the server is not asked when live voice is off");
  fireEvent.click(screen.getByRole("button", { name: words.useMic }));
  assert.deepEqual(calls, ["end", "fallback"]);
});

test("a microphone the page may not use is said plainly, before anything is opened", async () => {
  for (const [env, reason] of [
    [{ secure: false }, "insecure"],
    [{ allowedHere: false }, "frame"],
    [{ permission: "denied" as const }, "blocked"],
  ] as const) {
    const f = fakeBrowser({ env });
    render(<LiveVoice session="s1" live browser={f.browser} onEnd={() => {}} />);
    await screen.findByText(words.unavailable[reason]?.[0] ?? "");
    assert.equal(f.asked.length, 0);
    cleanup();
  }
  // Refused when asked: blocked can be tried again.
  const f = fakeBrowser({ refuse: new LiveRefusal("blocked") });
  render(<LiveVoice session="s1" live browser={f.browser} onEnd={() => {}} />);
  await screen.findByText(words.unavailable.blocked?.[0] ?? "");
  fireEvent.click(screen.getByRole("button", { name: words.retry }));
  await waitFor(() => assert.equal(f.asked.length, 2));
});

test("the server's refusal is told: busy, spend, off", async () => {
  for (const [status, reason] of [
    [429, "busy"],
    [402, "spend"],
    [409, "off"],
  ] as const) {
    const f = fakeBrowser({ status });
    render(<LiveVoice session="s1" live browser={f.browser} onEnd={() => {}} />);
    await screen.findByText(words.unavailable[reason]?.[0] ?? "");
    cleanup();
  }
});

test("a conversation shows its state, captions both sides, and stops and ends", async () => {
  const ended: string[] = [];
  const f = fakeBrowser({});
  render(
    <LiveVoice
      session="s1"
      agent="helper"
      live
      browser={f.browser}
      onEnd={() => ended.push("end")}
    />,
  );
  await waitFor(() => assert.equal(f.asked.length, 1));
  await f.server({ type: "ready", max_seconds: 600, max_cost_micros: 1_000_000 });
  await f.server({ type: "state", state: "listening" });
  await screen.findAllByText(words.state.listening ?? "");
  await f.server({ type: "heard", text: "What is due today?", message: "m1" });
  await f.server({ type: "said", text: "Two reviews.", run: "r1" });
  await f.server({ type: "state", state: "speaking" });
  await f.server({ type: "usage", cost_micros: 65_600 });
  await screen.findAllByText(words.state.speaking ?? "");
  // While it speaks, the answering agent is drawn as its own mark, not a plain disc.
  assert.ok(document.querySelector('[data-live-mark="helper"]'), "the agent's mark is shown");
  assert.equal(document.querySelector("[data-live-disc]"), null);
  assert.ok(screen.getByText("What is due today?"));
  assert.ok(screen.getByText("Two reviews."));
  assert.ok(screen.getByText(/\$0\.07 spent/));

  fireEvent.click(screen.getByRole("button", { name: words.stop }));
  assert.deepEqual(f.said, ["interrupt"]);

  // Waiting on the person is still and says where to answer.
  await f.server({ type: "state", state: "waiting" });
  await screen.findByText(words.hint.waiting ?? "");
  assert.equal(
    document.querySelector("[data-phase]")?.getAttribute("style") ?? "",
    "",
    "nothing waiting on a person moves",
  );

  fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
  assert.deepEqual(f.said, ["interrupt", "end"]);
  assert.deepEqual(ended, ["end"]);
});

test("an end the person did not choose says why and can start again", async () => {
  const f = fakeBrowser({});
  render(<LiveVoice session="s1" live browser={f.browser} onEnd={() => {}} />);
  await waitFor(() => assert.equal(f.asked.length, 1));
  await f.server({ type: "ready", max_seconds: 600 });
  await f.server({ type: "ended", reason: "time_limit" });
  await screen.findByText(words.ended.time_limit ?? "");
  fireEvent.click(screen.getByRole("button", { name: words.retry }));
  await waitFor(() => assert.equal(f.asked.length, 2));
  // A lost connection says so.
  await f.lose();
  await screen.findByText(words.ended.lost ?? "");
});
