import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import {
  AgentInitials,
  FLAT_BELOW,
  faceShapeOf,
  faceShapes,
  type OrbState,
  PROP_FADE_MS,
  SETTLE_MS,
  type SettleTimers,
  useSettle,
} from "@humagen/web";
import { act, cleanup, render, waitFor } from "@testing-library/react";
import { useRef } from "react";

afterEach(cleanup);

const propOf = (el: ParentNode) => el.querySelector(".aui-prop");

test("a mark holds the prop that says what its agent is doing", () => {
  const cases: [OrbState, string][] = [
    ["searching", "microscope"],
    ["thinking", "thought"],
    ["calling", "wrench"],
    ["composing", "pencil"],
    ["delegating", "bubbles"],
    ["waiting", "hourglass"],
  ];
  for (const [state, prop] of cases) {
    const { container, unmount } = render(<AgentInitials name="lead" state={state} size={32} />);
    assert.equal(propOf(container)?.getAttribute("data-prop"), prop, state);
    assert.ok(!container.querySelector(".aui-orb"), `${state}: a mascot never carries the orb`);
    unmount();
  }
});

test("an idle or settled mark holds nothing, and a mascot never carries the orb", () => {
  for (const state of ["idle", "done", "error", "stopped"] as const) {
    const { container, unmount } = render(<AgentInitials name="lead" state={state} size={32} />);
    assert.ok(!propOf(container), state);
    unmount();
  }
  for (const size of [16, 20, 24, 32]) {
    const { container, unmount } = render(
      <AgentInitials name="lead" state="calling" size={size} />,
    );
    assert.ok(!container.querySelector(".aui-orb, .aui-orb-drawn"), `${size}px`);
    unmount();
  }
});

test("at the size of a line of text an agent is one flat shape: no prop, no canvas, and it moves only at work", () => {
  for (const size of [12, 16, 20, 24, 28]) {
    for (const state of ["idle", "waiting", "done", "error", "stopped"] as const) {
      const { container, unmount } = render(
        <AgentInitials name="lead" state={state} size={size} />,
      );
      const face = container.querySelector(".aui-face");
      assert.ok(face, `${state} at ${size}px`);
      assert.equal(face.getAttribute("data-live"), null, `${state} holds still`);
      assert.ok(!propOf(container) && !container.querySelector("canvas, .hm-mascot"));
      unmount();
    }
    const { container, unmount } = render(
      <AgentInitials name="lead" state="calling" size={size} />,
    );
    assert.equal(container.querySelector(".aui-face")?.getAttribute("data-live"), "true");
    assert.ok(!propOf(container), "nothing hangs off its side, over the name beside it");
    unmount();
  }
  const { container } = render(<AgentInitials name="lead" state="searching" size={FLAT_BELOW} />);
  assert.equal(propOf(container)?.getAttribute("data-prop"), "microscope");
});

test("an agent's silhouette is its handle's, and every silhouette is drawn", () => {
  assert.equal(faceShapeOf("humagen-writer"), faceShapeOf("humagen-writer"));
  const drawn = new Set(Array.from({ length: 60 }, (_, i) => faceShapeOf(`agent-${i}`)));
  assert.deepEqual([...drawn].sort(), [...faceShapes].sort());
});

test("the hourglass holds still, and the other props loop", () => {
  const waiting = render(<AgentInitials name="lead" state="waiting" size={32} />);
  assert.equal(propOf(waiting.container)?.getAttribute("data-motion"), "still");
  waiting.unmount();
  const searching = render(<AgentInitials name="lead" state="searching" size={32} />);
  assert.equal(propOf(searching.container)?.getAttribute("data-motion"), "loop");
});

test("a prop fades out when the work stops, then goes", async () => {
  const { container, rerender } = render(<AgentInitials name="lead" state="searching" size={32} />);
  assert.ok(!propOf(container)?.hasAttribute("data-leaving"));
  rerender(<AgentInitials name="lead" state="idle" size={32} />);
  assert.ok(propOf(container)?.hasAttribute("data-leaving"), "held for its fade");
  await waitFor(() => assert.ok(!propOf(container)), { timeout: PROP_FADE_MS * 10 });
});

/** Timers a test runs by hand: each pending one is fired in turn. */
function handTimers() {
  let next = 1;
  const pending = new Map<number, { fn: () => void; ms: number }>();
  const timers: SettleTimers = {
    set(fn, ms) {
      const id = next++;
      pending.set(id, { fn, ms });
      return id;
    },
    clear(id) {
      pending.delete(id as number);
    },
  };
  const fire = () => {
    const first = [...pending][0];
    assert.ok(first, "a timer is pending");
    const [id, t] = first;
    pending.delete(id);
    act(() => t.fn());
    return t.ms;
  };
  return { timers, pending, fire };
}

function Settle({ moving, timers }: { moving: boolean; timers: SettleTimers }) {
  const stirring = useSettle(moving, timers);
  return <span data-testid="settle" data-stirring={stirring ? "yes" : "no"} />;
}

test("a mark the pointer leaves finishes its move, then holds still", () => {
  const { timers, pending, fire } = handTimers();
  const { getByTestId, rerender, unmount } = render(<Settle moving={false} timers={timers} />);
  const stirring = () => getByTestId("settle").getAttribute("data-stirring");
  assert.equal(stirring(), "no", "a still mark stays still");
  assert.equal(pending.size, 0);

  rerender(<Settle moving timers={timers} />);
  assert.equal(stirring(), "yes");
  rerender(<Settle moving={false} timers={timers} />);
  assert.equal(stirring(), "yes", "it keeps moving after the pointer leaves");
  assert.equal(fire(), SETTLE_MS);
  assert.equal(stirring(), "no", "then it holds still");
  assert.equal(pending.size, 0);

  rerender(<Settle moving timers={timers} />);
  rerender(<Settle moving={false} timers={timers} />);
  rerender(<Settle moving timers={timers} />);
  assert.equal(stirring(), "yes", "a pointer that comes back keeps it moving");
  assert.equal(pending.size, 0, "and the pending stop is cleared");

  rerender(<Settle moving={false} timers={timers} />);
  assert.equal(pending.size, 1);
  unmount();
  assert.equal(pending.size, 0, "the timer is cleared when the mark goes");
});

test("under reduced motion a mark stops when the pointer leaves", () => {
  const match = window.matchMedia;
  window.matchMedia = ((query: string) => ({
    matches: query.includes("reduce"),
    media: query,
    addEventListener() {},
    removeEventListener() {},
  })) as unknown as typeof window.matchMedia;
  try {
    const { timers, pending } = handTimers();
    const { getByTestId, rerender } = render(<Settle moving timers={timers} />);
    rerender(<Settle moving={false} timers={timers} />);
    assert.equal(getByTestId("settle").getAttribute("data-stirring"), "no");
    assert.equal(pending.size, 0);
  } finally {
    window.matchMedia = match;
  }
});
