import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { cssTime, useGlide } from "@humagen/web";
import { cleanup, render, screen } from "@testing-library/react";

// useGlide: a list whose rows move to their new places when it changes (DES-181).

const undo: (() => void)[] = [];
afterEach(() => {
  cleanup();
  for (const put of undo.splice(0).reverse()) put();
});

const ROW = 40;

/** Rows are 40px each, in order, and each `animate` is written down in place of running. */
function motion(reduced = false) {
  const moves: { row: string; from: Keyframe }[] = [];
  const rect = HTMLElement.prototype.getBoundingClientRect;
  const media = window.matchMedia;
  const proto = HTMLElement.prototype as unknown as { animate?: unknown };
  const animate = proto.animate;
  HTMLElement.prototype.getBoundingClientRect = function (this: HTMLElement) {
    const at = this.parentElement ? [...this.parentElement.children].indexOf(this) : 0;
    return new DOMRect(0, this.tagName === "LI" ? at * ROW : 0, 100, ROW);
  };
  proto.animate = function (this: HTMLElement, frames: Keyframe[]) {
    moves.push({ row: this.textContent ?? "", from: frames[0] as Keyframe });
    return { cancel() {} };
  };
  window.matchMedia = ((query: string) => ({
    matches: reduced && query.includes("reduced-motion"),
    addEventListener() {},
    removeEventListener() {},
  })) as unknown as typeof window.matchMedia;
  undo.push(() => {
    HTMLElement.prototype.getBoundingClientRect = rect;
    proto.animate = animate;
    window.matchMedia = media;
  });
  return moves;
}

function List({ rows }: { rows: string[] }) {
  const list = useGlide<HTMLUListElement>(rows);
  return (
    <ul ref={list}>
      {rows.map((r) => (
        <li key={r}>{r}</li>
      ))}
    </ul>
  );
}

test("a row that moves glides from where it stood, one that arrives fades in, and the first rows do neither", () => {
  const moves = motion();
  const view = render(<List rows={["a", "b", "c"]} />);
  assert.deepEqual(moves, [], "nothing moves as the list first shows");
  view.rerender(<List rows={["a", "b", "c"]} />);
  assert.deepEqual(moves, [], "nor when it is drawn again as it was");
  // b leaves: c closes up over it.
  view.rerender(<List rows={["a", "c"]} />);
  assert.deepEqual(moves.splice(0), [{ row: "c", from: { translate: "0 40px" } }]);
  // d arrives at the top.
  view.rerender(<List rows={["d", "a", "c"]} />);
  assert.deepEqual(moves, [
    { row: "d", from: { opacity: 0 } },
    { row: "a", from: { translate: "0 -40px" } },
    { row: "c", from: { translate: "0 -40px" } },
  ]);
  assert.equal(screen.getAllByRole("listitem").length, 3);
});

test("with reduced motion the rows are simply in their places", () => {
  const moves = motion(true);
  const view = render(<List rows={["a", "b"]} />);
  view.rerender(<List rows={["b"]} />);
  assert.deepEqual(moves, []);
});

test("a theme's time is read with its unit: a built stylesheet writes 180ms as .18s", () => {
  const root = document.documentElement;
  undo.push(() => root.style.removeProperty("--aui-dur-row"));
  for (const [said, ms] of [
    ["180ms", 180],
    [".18s", 180],
    ["0.2s", 200],
    ["", 90],
    ["180", 90],
  ] as const) {
    root.style.setProperty("--aui-dur-row", said);
    assert.equal(Math.round(cssTime("--aui-dur-row", 90)), ms, said || "none");
  }
});
