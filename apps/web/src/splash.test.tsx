import assert from "node:assert/strict";
import { test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { MarkIntro } from "@humagen/web/MarkIntro";
import { renderToStaticMarkup } from "react-dom/server";
import type { Me } from "./api.ts";
import { bootMarkup } from "./boot.ts";
import { brandCopy, servedBranding } from "./branding.ts";
import { SignedOut, Splash } from "./Splash.tsx";
import { signInProblemLine } from "./signInProblem.ts";
import { TitleCard } from "./TitleCard.tsx";

const nell = {
  principal: { subject: "mock-nobody", tenant: "default", kind: "user", name: "Nell Nobody" },
  permissions: [],
  first_admin: false,
} as unknown as Me;
const noop = () => {};
/** Every stylesheet the page carries: the card's, then the mark's. */
const styles = (html: string) =>
  [...html.matchAll(/<style>([\s\S]*?)<\/style>/g)].map((m) => m[1] ?? "");
/** What the page says: its markup without its stylesheets and tags, as a reader gets it. */
const text = (s: string) =>
  s
    .replace(/<style>[\s\S]*?<\/style>/g, "")
    .replace(/<[^>]+>/g, " ")
    .replaceAll("&#x27;", "'");

test("the splash names the product, says its one line, and offers the way out", () => {
  const html = renderToStaticMarkup(
    <Splash me={nell} branding={servedBranding("Humagen")} onSignOut={noop} />,
  );
  assert.match(html, /<h1[^>]*>Humagen<\/h1>/);
  assert.equal((html.match(/<h1/g) ?? []).length, 1, "the name is one heading, not two");
  assert.ok(text(html).includes(defaultCopy.splash.soon), "the line is not on the page");
  assert.match(text(html), /Signed in as Nell Nobody\./);
  assert.match(html, /<button[^>]*>Sign Out<\/button>/);
});

test("a workspace says its own line in place of the console's", () => {
  const own = defaultCopy.splash.soon;
  const line = "You are early. Your team's agents arrive here soon.";
  try {
    brandCopy(defaultCopy, { ...servedBranding("Humagen"), copy: { "splash.soon": line } });
    const html = renderToStaticMarkup(
      <Splash me={nell} branding={servedBranding("Humagen")} onSignOut={noop} />,
    );
    assert.ok(text(html).includes(line), "the workspace's line is not on the page");
    assert.ok(!text(html).includes(own), "the console's own line is still on the page");
  } finally {
    brandCopy(defaultCopy, { ...servedBranding("Humagen"), copy: { "splash.soon": own } });
  }
  assert.equal(defaultCopy.splash.soon, own);
});

test("Humagen's own mark arrives as four cubes with eyes, hidden from a screen reader", () => {
  const html = renderToStaticMarkup(
    <Splash me={nell} branding={servedBranding("Humagen")} onSignOut={noop} />,
  );
  assert.equal((html.match(/class="mark-intro-cube /g) ?? []).length, 4);
  assert.match(html, /<div class="mark-intro-solid" aria-hidden="true"/);
  assert.equal((html.match(/class="mark-intro-eyes /g) ?? []).length, 4, "each block has its eyes");
});

test("the mark, the name and the line are one column, and the way out is apart from it", () => {
  const html = renderToStaticMarkup(
    <Splash me={nell} branding={servedBranding("Humagen")} onSignOut={noop} />,
  );
  const card = html.slice(html.indexOf('class="splash-card'), html.indexOf('class="splash-foot'));
  assert.match(card, /flex-col items-center/);
  assert.match(card, /<h1/);
  assert.ok(text(card).includes(defaultCopy.splash.soon), "the line is not in the card");
  assert.doesNotMatch(card, /<button/, "the card holds no control");
});

test("the cubes become the mark by landing on it, with no wipe and no light", () => {
  const html = renderToStaticMarkup(
    <Splash me={nell} branding={servedBranding("Humagen")} onSignOut={noop} />,
  );
  const css = styles(html).join("\n");
  assert.doesNotMatch(css, /clip-path/, "something wipes");
  assert.doesNotMatch(html, /<canvas|splash-flare|splash-line/);
  // The cubes go and the flat mark comes at one and the same moment.
  const gone = css.match(/mark-intro-gone 1ms linear (\d+)ms/)?.[1];
  const there = css.match(/mark-intro-there 1ms linear (\d+)ms/)?.[1];
  assert.ok(gone && gone === there, `the cubes go at ${gone} and the mark comes at ${there}`);
  // Each cube has turned right round by then, so its blank back is toward us.
  assert.match(css, /@keyframes mark-intro-turn-0\{[^\n]*rotateY\(180deg\) rotateZ\(0deg\)\}\}/);
  assert.match(css, /@keyframes mark-intro-turn-1\{[^\n]*rotateY\(-180deg\) rotateZ\(0deg\)\}\}/);
  // A landed cube has no shadow left, since a square of the mark has none.
  assert.match(css, /@keyframes mark-intro-shadow-0\{[^\n]*opacity:0\}\}/);
});

test("the name is revealed by a line that is drawn and then turns over", () => {
  const html = renderToStaticMarkup(
    <Splash me={nell} branding={servedBranding("Humagen")} onSignOut={noop} />,
  );
  const css = styles(html).join("\n");
  // The line is not read aloud, and is not on the page without the intro's motion.
  assert.match(html, /<span aria-hidden="true" class="splash-rule [^"]*\bopacity-0\b[^"]*"/);
  // It is drawn first, and the name turns up as it turns over: both at one moment.
  const drawn = Number(css.match(/splash-rule 520ms [^)]*\) (\d+)ms/)?.[1]);
  const edge = Number(css.match(/splash-edge 620ms [^)]*\) (\d+)ms/)?.[1]);
  const flip = Number(css.match(/splash-flip 620ms [^)]*\) (\d+)ms/)?.[1]);
  assert.ok(drawn + 520 <= edge, `the line turns at ${edge}, before it is drawn at ${drawn + 520}`);
  assert.equal(edge, flip, "the line and the name turn at different moments");
});

test("nothing moves for someone who asked for less motion", () => {
  const html = renderToStaticMarkup(
    <Splash me={nell} branding={servedBranding("Humagen")} onSignOut={noop} />,
  );
  const css = styles(html).join("\n");
  const blocks = styles(html);
  assert.equal(blocks.length, 2, "the card and the mark each carry their own motion");
  const query = "@media (prefers-reduced-motion: no-preference) {";
  for (const block of blocks) {
    const start = block.indexOf(query);
    assert.ok(start >= 0);
    // The query's block ends where the first @keyframes rule begins.
    const end = block.indexOf("@keyframes");
    const outside = block.slice(0, start) + block.slice(end);
    assert.doesNotMatch(outside, /animation\s*:/, "an animation is set outside the query");
  }
  // The card says nothing at all outside its query.
  assert.equal((blocks[0] ?? "").slice(0, (blocks[0] ?? "").indexOf(query)).trim(), "");
  // A cube starts behind the viewer and needs no fade. A fade on it, or on
  // anything that holds it, would flatten it to a tile.
  for (const part of ["orbit", "arm-0", "upright-0", "turn-0"]) {
    const rule = css.match(new RegExp(`@keyframes mark-intro-${part}\\{.*`))?.[0] ?? "";
    assert.ok(rule.length > 0, `mark-intro-${part} has keyframes`);
    assert.doesNotMatch(rule, /opacity/, `mark-intro-${part} fades`);
  }
  // The cubes are not drawn at all without the query, and nothing hides the
  // flat mark: it is the page.
  assert.match(css, /\.mark-intro-solid\{display:none;/);
  assert.doesNotMatch(
    css.slice(0, css.indexOf(query)),
    /mark-intro-flat\{[^}]*(visibility|opacity)/,
  );
  assert.doesNotMatch(css, /infinite/, "the intro plays once");
});

test("a workspace with its own logo shows that logo, and no intro", () => {
  const acme = { ...servedBranding("Acme"), logo: "/branding/logo.svg", logo_alt: "Acme" };
  const html = renderToStaticMarkup(<Splash me={nell} branding={acme} onSignOut={noop} />);
  assert.match(html, /<img[^>]*src="\/branding\/logo\.svg"/);
  assert.doesNotMatch(
    html,
    /splash-cube|<style>|splash-stage|splash-light|<canvas|splash-card|splash-foot/,
  );
  assert.match(html, /<h1[^>]*>Acme<\/h1>/);
});

test("a person with no name is named by their address, then by their subject", () => {
  const by = (principal: object) =>
    text(
      renderToStaticMarkup(
        <Splash
          me={{ ...nell, principal: { ...nell.principal, name: undefined, ...principal } } as Me}
          branding={servedBranding("Humagen")}
          onSignOut={noop}
        />,
      ),
    );
  assert.match(by({ email: "nell@example.test" }), /Signed in as nell@example\.test\./);
  assert.match(by({}), /Signed in as mock-nobody\./);
});

/** The classes of the first element that carries cls, in a card's markup. */
const classesOf = (html: string, cls: string) =>
  html.match(new RegExp(`class="([^"]*\\b${cls}\\b[^"]*)"`))?.[1] ?? "";

test("signed out, the card says so and the way back in is there from the start", () => {
  const html = renderToStaticMarkup(
    <SignedOut branding={servedBranding("Humagen")} signIn="/auth/login?return_to=%2F" />,
  );
  assert.match(html, /<h1[^>]*>Humagen<\/h1>/);
  assert.ok(text(html).includes(defaultCopy.splash.signedOut));
  assert.match(html, /<a [^>]*href="\/auth\/login\?return_to=%2F"[^>]*>Sign In<\/a>/);
  // The mark lands alone, and the foot does not wait for the card to settle.
  assert.match(html, /class="mark-intro mark-intro-landing /);
  assert.doesNotMatch(classesOf(html, "bottom-8"), /splash-foot/);
});

test("a sign-in that did not finish says why on the same card", () => {
  const line = signInProblemLine("expired");
  assert.equal(line, defaultCopy.splash.problems.expired);
  assert.equal(signInProblemLine("<script>"), defaultCopy.splash.problems.unknown);
  assert.equal(signInProblemLine("toString"), defaultCopy.splash.problems.unknown);
  const html = renderToStaticMarkup(
    <SignedOut branding={servedBranding("Humagen")} signIn="/auth/login" line={line} />,
  );
  assert.ok(text(html).includes(line));
  assert.ok(!text(html).includes(defaultCopy.splash.signedOut));
});

test("every title card stands on one centre line, at one size and one spacing", () => {
  const cards = {
    splash: renderToStaticMarkup(
      <Splash me={nell} branding={servedBranding("Humagen")} onSignOut={noop} />,
    ),
    signedOut: renderToStaticMarkup(
      <SignedOut branding={servedBranding("Humagen")} signIn="/auth/login" />,
    ),
    unreachable: renderToStaticMarkup(
      <TitleCard branding={servedBranding("Humagen")} line={defaultCopy.splash.unreachable}>
        <button type="button">{defaultCopy.splash.tryAgain}</button>
      </TitleCard>,
    ),
  };
  const shape = (html: string) => ({
    page: html.match(/<main class="([^"]*)" style="([^"]*)"/)?.slice(1),
    name: classesOf(html, "text-\\[calc")
      .replace(/\bsplash-name\b/, "")
      .trim(),
    line: html
      .match(/<p class="([^"]*)"/)?.[1]
      ?.replace(/\bsplash-soon\b/, "")
      .trim(),
    foot: classesOf(html, "bottom-8")
      .replace(/\bsplash-foot\b/, "")
      .trim(),
  });
  const want = shape(cards.splash);
  assert.ok(want.page && want.name && want.line && want.foot, JSON.stringify(want));
  for (const [name, html] of Object.entries(cards)) {
    assert.deepEqual(shape(html), want, `${name} is laid out unlike the splash`);
  }
  // Still, the mark is drawn at the size the intro lands at.
  assert.match(cards.unreachable, /size-\[var\(--splash-mark\)\][^"]*\[&amp;&gt;svg\]:size-full/);
  assert.doesNotMatch(cards.unreachable, /<style>/, "the still card carries motion");
});

test("the first paint is the landing mark at the splash's size, said as loading", () => {
  const mark = renderToStaticMarkup(<MarkIntro landing />);
  const html = bootMarkup(mark, "Loading <now>");
  assert.match(html, /^<div id="boot" role="status"><style>/);
  assert.match(html, /--mark-intro-size:clamp\(6rem, 4rem \+ 6vw, 8\.5rem\)/);
  assert.match(html, /<span class="boot-said">Loading &lt;now&gt;<\/span>/);
  assert.ok(html.includes(mark));
  assert.doesNotMatch(html, /<script/i, "the console allows no inline script");
  // A person who asked for less motion sees the overlay go at once.
  assert.match(html, /@media \(prefers-reduced-motion: reduce\)\{#boot\{transition:none\}\}/);
});
