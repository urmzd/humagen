import assert from "node:assert/strict";
import { test } from "node:test";
import { MarkIntro, markIntroLandingRest, markIntroRest } from "@humagen/web/MarkIntro";
import { renderToStaticMarkup } from "react-dom/server";

const cssOf = (html: string) => html.match(/<style>([\s\S]*?)<\/style>/)?.[1] ?? "";
/** One @keyframes rule's frames, first and last. */
const ends = (css: string, name: string) => {
  const rule = css.match(new RegExp(`@keyframes ${name}\\{(.*)\\}`))?.[1] ?? "";
  const frames = [...rule.matchAll(/([\d.]+)%\{([^}]*)\}/g)].map((m) => m[2] ?? "");
  return { first: frames[0] ?? "", last: frames.at(-1) ?? "" };
};

test("the landing alone is the end of the whole act, and a little over a second long", () => {
  const whole = cssOf(renderToStaticMarkup(<MarkIntro />));
  const landing = cssOf(renderToStaticMarkup(<MarkIntro landing />));
  assert.ok(
    markIntroLandingRest >= 1000 && markIntroLandingRest <= 1400,
    `${markIntroLandingRest}`,
  );
  assert.ok(markIntroLandingRest < markIntroRest);
  for (const part of ["arm-0", "turn-0", "turn-1", "eyes-2", "shadow-3"]) {
    const a = ends(whole, `mark-intro-${part}`);
    const b = ends(landing, `mark-intro-landing-${part}`);
    assert.ok(b.last.length > 0, `mark-intro-landing-${part} has keyframes`);
    assert.equal(b.last, a.last, `${part} ends somewhere else`);
    assert.notEqual(b.first, a.first, `${part} starts where the whole act starts`);
  }
});

test("the landing starts with every cube in its place, in front of the page, in focus", () => {
  const html = renderToStaticMarkup(<MarkIntro landing />);
  const css = cssOf(html);
  assert.match(html, /^<div class="mark-intro mark-intro-landing"/);
  for (const i of [0, 1, 2, 3]) {
    // Not off to a side (no vmin offset left), not apart, and at its hover.
    const { first } = ends(css, `mark-intro-landing-arm-${i}`);
    assert.match(first, /^transform:translate3d\(calc\(0vmin \+ var\(--u\)\*0\),/, first);
    assert.match(first, /calc\(var\(--m\)\*0\.8\d*\)\)$/, first);
  }
  assert.doesNotMatch(css, /mark-intro-focus|blur\(12px\)/, "the landing comes into focus");
  // The cubes go and the flat mark comes at one moment: the landing's end.
  assert.match(css, new RegExp(`mark-intro-gone 1ms linear ${markIntroLandingRest}ms forwards`));
  assert.match(css, new RegExp(`mark-intro-there 1ms linear ${markIntroLandingRest}ms backwards`));
  // Hidden from the first moment of going, so a browser that stops the 1ms
  // a hair short of its end does not leave the cubes drawn round the mark.
  assert.match(css, /@keyframes mark-intro-gone \{ from, to \{ visibility: hidden; \} \}/);
});

test("the landing moves nothing for someone who asked for less motion, and is far lighter", () => {
  const whole = cssOf(renderToStaticMarkup(<MarkIntro />));
  const css = cssOf(renderToStaticMarkup(<MarkIntro landing />));
  const start = css.indexOf("@media (prefers-reduced-motion: no-preference) {");
  assert.ok(start >= 0);
  const outside = css.slice(0, start) + css.slice(css.indexOf("@keyframes"));
  assert.doesNotMatch(outside, /animation\s*:/, "an animation is set outside the query");
  assert.match(css, /\.mark-intro-solid\{display:none;/);
  assert.doesNotMatch(css, /infinite/, "the landing plays once");
  // Every rule that moves a part is said for the landing's own root.
  const inside = css.slice(start, css.indexOf("@keyframes"));
  for (const line of inside.split("\n").filter((l) => /\{/.test(l) && !l.startsWith("@media"))) {
    assert.match(line, /^\s*\.mark-intro-landing \./, line);
  }
  assert.ok(css.length < whole.length / 2, `${css.length} of ${whole.length} bytes`);
});
