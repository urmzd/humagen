import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { AgentInitials, Mascot, mascotPersonas, type OrbState } from "@humagen/web";
import { cleanup, fireEvent, render } from "@testing-library/react";

afterEach(cleanup);

const mascot = (el: ParentNode) => {
  const svg = el.querySelector("svg.hm-mascot");
  assert.ok(svg, "a mascot is drawn");
  return svg;
};
/** The drawing without the names its gradients are given, which differ on every page. */
const drawing = (el: ParentNode) => mascot(el).innerHTML.replace(/m[_\w]*?-(?=shade|hat)/g, "");

test("an agent is one character, drawn the same at every size", () => {
  const first = render(<AgentInitials name="humagen-writer" size={12} />);
  const small = drawing(first.container);
  assert.equal(mascot(first.container).getAttribute("data-persona"), "writer");
  first.unmount();
  for (const size of [16, 28, 40, 96]) {
    const { container, unmount } = render(<AgentInitials name="humagen-writer" size={size} />);
    assert.equal(mascot(container).getAttribute("data-persona"), "writer", `${size}px`);
    assert.equal(mascot(container).getAttribute("width"), String(size));
    assert.equal(
      drawing(container).replace(/_r_\w+_/g, ""),
      small.replace(/_r_\w+_/g, ""),
      `${size}px: the same drawing`,
    );
    unmount();
  }
});

test("every character is a drawing of its own, with no picture to wait for", () => {
  const drawn = new Set<string>();
  for (const persona of mascotPersonas) {
    const { container, unmount } = render(<Mascot persona={persona} size={28} />);
    const svg = mascot(container);
    assert.ok(!container.querySelector("canvas, image, filter"), `${persona}: nothing is baked`);
    assert.equal(svg.querySelectorAll(".m-blink").length, 1, `${persona} has its eyes`);
    drawn.add(svg.innerHTML.replace(/_r_\w+_/g, ""));
    unmount();
  }
  assert.equal(drawn.size, mascotPersonas.length);
});

test("a look's character is the one drawn", () => {
  const { container } = render(<AgentInitials name="billing" look={{ character: "spy" }} />);
  assert.equal(mascot(container).getAttribute("data-persona"), "spy");
});

test("a mascot moves only while its agent works, and never carries a tool or the orb", () => {
  const still: OrbState[] = ["idle", "waiting", "done", "error", "stopped"];
  const work: OrbState[] = ["searching", "thinking", "calling", "composing", "delegating"];
  for (const size of [16, 28, 96])
    for (const state of [...still, ...work]) {
      const { container, unmount } = render(
        <AgentInitials name="lead" state={state} size={size} />,
      );
      const live = work.includes(state) ? "true" : null;
      const at = `${state} at ${size}px`;
      assert.equal(container.querySelector(".aui-bot")?.getAttribute("data-live"), live, at);
      assert.equal(mascot(container).getAttribute("data-moving"), live, at);
      assert.equal(container.querySelectorAll("svg").length, 1, `${at}: only the mascot`);
      assert.ok(!container.querySelector(".aui-orb, .aui-orb-drawn"), at);
      unmount();
    }
});

test("when the work ends a mascot finishes its breath, then holds still", () => {
  const { container, rerender } = render(<AgentInitials name="lead" state="calling" />);
  rerender(<AgentInitials name="lead" state="done" />);
  assert.equal(container.querySelector(".aui-bot")?.getAttribute("data-live"), null);
  assert.equal(mascot(container).getAttribute("data-moving"), "true", "not cut off mid-breath");
  const eyes = container.querySelector(".m-blink") as Element;
  fireEvent.animationIteration(eyes);
  assert.equal(mascot(container).getAttribute("data-moving"), "true", "a blink is not a breath");
  fireEvent.animationIteration(container.querySelector(".m-body") as Element);
  assert.equal(mascot(container).getAttribute("data-moving"), null);
});
