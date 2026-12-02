import assert from "node:assert/strict";
import { test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { MarkIntro } from "@humagen/web/MarkIntro";
import { renderToStaticMarkup } from "react-dom/server";
import type { Me } from "./api.ts";
import { CARD_LIFT, CARD_MARK } from "./boot.ts";
import { bootMarkup } from "./bootPage.ts";
import { brandCopy, servedBranding } from "./branding.ts";
import { Splash } from "./Splash.tsx";
import { signInProblemLine } from "./signInProblem.ts";
import { SignedOut, TitleCard } from "./TitleCard.tsx";

const nell = {
  principal: { subject: "mock-nobody", tenant: "default", kind: "user", name: "Nell Nobody" },
  permissions: [],
  first_admin: false,
} as unknown as Me;
const noop = () => {};
/** Every stylesheet the page carries. */
const styles = (html: string) =>
  [...html.matchAll(/<style>([\s\S]*?)<\/style>/g)].map((m) => m[1] ?? "");
/** What the page says: its markup without its stylesheets and tags, as a reader gets it. */
const text = (s: string) =>
  s
    .replace(/<style>[\s\S]*?<\/style>/g, "")
    .replace(/<[^>]+>/g, " ")
    .replaceAll("&#x27;", "'");
/** The classes of the first element that carries cls, in a card's markup. */
const classesOf = (html: string, cls: string) =>
  html.match(new RegExp(`class="([^"]*\\b${cls}\\b[^"]*)"`))?.[1] ?? "";
const acme = { ...servedBranding("Acme"), logo: "/branding/logo", logo_alt: "Acme" };

const splash = () =>
  renderToStaticMarkup(<Splash me={nell} branding={servedBranding("Humagen")} onSignOut={noop} />);
const signedOut = (props: Partial<Parameters<typeof SignedOut>[0]> = {}) =>
  renderToStaticMarkup(
    <SignedOut branding={servedBranding("Humagen")} signIn="/auth/login" {...props} />,
  );
const unreachable = (branding = servedBranding("Humagen"), markless = false) =>
  renderToStaticMarkup(
    <TitleCard branding={branding} line={defaultCopy.splash.unreachable} markless={markless}>
      <button type="button">{defaultCopy.splash.tryAgain}</button>
    </TitleCard>,
  );

test("the splash names the product, says its one line, and offers the way out", () => {
  const html = splash();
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
    const html = splash();
    assert.ok(text(html).includes(line), "the workspace's line is not on the page");
    assert.ok(!text(html).includes(own), "the console's own line is still on the page");
  } finally {
    brandCopy(defaultCopy, { ...servedBranding("Humagen"), copy: { "splash.soon": own } });
  }
  assert.equal(defaultCopy.splash.soon, own);
});

test("every card continues from the first paint's landed mark and never plays it again", () => {
  for (const [name, html] of Object.entries({
    splash: splash(),
    signedOut: signedOut(),
    unreachable: unreachable(),
  })) {
    assert.doesNotMatch(
      html,
      /mark-intro|splash-card|splash-settle/,
      `${name} replays the landing`,
    );
    assert.match(html, /<svg class="hm-mark"[^>]*aria-hidden="true"/, `${name} has no still mark`);
  }
});

test("the name is revealed by a line that is drawn and then turns over", () => {
  const html = splash();
  const css = styles(html).join("\n");
  // The line is not read aloud, and is not on the page without the reveal's motion.
  assert.match(html, /<span aria-hidden="true" class="splash-rule [^"]*\bopacity-0\b[^"]*"/);
  // It is drawn first, and the name turns up as it turns over: both at one moment.
  const drawn = Number(css.match(/splash-rule 520ms [^)]*\) (\d+)ms/)?.[1]);
  const edge = Number(css.match(/splash-edge 620ms [^)]*\) (\d+)ms/)?.[1]);
  const flip = Number(css.match(/splash-flip 620ms [^)]*\) (\d+)ms/)?.[1]);
  assert.ok(drawn + 520 <= edge, `the line turns at ${edge}, before it is drawn at ${drawn + 520}`);
  assert.equal(edge, flip, "the line and the name turn at different moments");
});

test("nothing moves on the splash for someone who asked for less motion", () => {
  const blocks = styles(splash());
  assert.equal(blocks.length, 1, "the reveal is the one stylesheet");
  const block = blocks[0] ?? "";
  const query = "@media (prefers-reduced-motion: no-preference) {";
  const start = block.indexOf(query);
  assert.ok(start >= 0);
  const outside = block.slice(0, start) + block.slice(block.indexOf("@keyframes"));
  assert.doesNotMatch(outside, /animation\s*:/, "an animation is set outside the query");
  assert.equal(block.slice(0, start).trim(), "", "the reveal says something outside its query");
  assert.doesNotMatch(block, /infinite/, "the reveal plays once");
});

test("a card that waits on a person moves nothing at all", () => {
  for (const [name, html] of Object.entries({
    signedOut: signedOut(),
    problem: signedOut({ line: signInProblemLine("expired") }),
    unreachable: unreachable(),
  })) {
    assert.equal(styles(html).length, 0, `${name} carries a stylesheet`);
    assert.doesNotMatch(html, /splash-(rule|name|soon|foot)/, `${name} has a part that moves`);
  }
});

test("a workspace with its own logo shows that logo, still, and never Humagen's mark", () => {
  for (const [name, html] of Object.entries({
    splash: renderToStaticMarkup(<Splash me={nell} branding={acme} onSignOut={noop} />),
    signedOut: signedOut({ branding: acme }),
  })) {
    assert.match(html, /<img[^>]*src="\/branding\/logo"/, `${name} has no logo`);
    assert.doesNotMatch(
      html,
      /hm-mark|mark-intro|<style>/,
      `${name} draws Humagen's mark or moves`,
    );
    assert.match(html, /<h1[^>]*>Acme<\/h1>/);
  }
});

test("a logo fills the mark's place: an SVG at its size, a raster no larger than its pixels", () => {
  const img = (html: string) => html.match(/<img[^>]*class="([^"]*)"/)?.[1] ?? "";
  for (const vector of [true, false]) {
    const b = { ...acme, logo_vector: vector };
    for (const html of [
      signedOut({ branding: b }),
      unreachable(b),
      renderToStaticMarkup(<Splash me={nell} branding={b} onSignOut={noop} />),
    ]) {
      // In the mark's own place, centred, in its own proportions.
      assert.match(
        html,
        /<span class="grid size-\[var\(--splash-mark\)\] place-items-center[^"]*"><img/,
      );
      const cls = img(html).split(/\s+/);
      for (const want of ["max-h-full", "max-w-full", "object-contain"]) {
        assert.ok(cls.includes(want), `${want} missing: ${cls.join(" ")}`);
      }
      // Never the sidebar's 36px.
      assert.ok(!cls.includes("h-9"), `drawn at 36px: ${cls.join(" ")}`);
      assert.equal(
        cls.includes("size-full"),
        vector,
        vector ? "an SVG does not fill" : "a raster is enlarged",
      );
    }
  }
});

test("each logo is sized by its own type: an SVG light logo never enlarges a raster dark one", () => {
  const imgs = (html: string) =>
    [...html.matchAll(/<img[^>]*class="([^"]*)"/g)].map((m) => (m[1] ?? "").split(/\s+/));
  const mixed = {
    ...acme,
    logo_dark: "/branding/logo/dark",
    logo_vector: true,
    logo_dark_vector: false,
  };
  const [light, dark] = imgs(signedOut({ branding: mixed }));
  assert.ok(light?.includes("size-full"), "the SVG light logo does not fill");
  assert.ok(light?.includes("dark:hidden"));
  assert.ok(dark?.includes("dark:block"));
  assert.ok(!dark?.includes("size-full"), "the raster dark logo is enlarged");
  const [, svgDark] = imgs(
    signedOut({ branding: { ...mixed, logo_vector: false, logo_dark_vector: true } }),
  );
  assert.ok(svgDark?.includes("size-full"), "the SVG dark logo does not fill");
});

test("a logo that cannot be drawn leaves its place empty, never Humagen's mark", () => {
  for (const html of [signedOut({ markless: true }), unreachable(acme, true)]) {
    assert.doesNotMatch(html, /hm-mark|<img/);
    // The place is kept, so the name stands where it always does.
    assert.match(html, /<span class="grid size-\[var\(--splash-mark\)\][^"]*"><\/span>/);
  }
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

test("signed out, the card says so and the way back in is there from the start", () => {
  const html = signedOut({ signIn: "/auth/login?return_to=%2F" });
  assert.match(html, /<h1[^>]*>Humagen<\/h1>/);
  assert.ok(text(html).includes(defaultCopy.splash.signedOut));
  assert.match(html, /<a [^>]*href="\/auth\/login\?return_to=%2F"[^>]*>Sign In<\/a>/);
});

test("a sign-in that did not finish says why on the same card", () => {
  const line = signInProblemLine("expired");
  assert.equal(line, defaultCopy.splash.problems.expired);
  assert.equal(signInProblemLine("<script>"), defaultCopy.splash.problems.unknown);
  assert.equal(signInProblemLine("toString"), defaultCopy.splash.problems.unknown);
  const html = signedOut({ line });
  assert.ok(text(html).includes(line));
  assert.ok(!text(html).includes(defaultCopy.splash.signedOut));
});

test("every title card stands on one centre line, at one size and one spacing", () => {
  const shape = (html: string) => ({
    page: html.match(/<main class="([^"]*)" style="([^"]*)"/)?.slice(1),
    mark: html.match(/<span class="(grid size-\[var\(--splash-mark\)\][^"]*)"/)?.[1],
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
  const want = shape(splash());
  assert.ok(want.page && want.mark && want.name && want.line && want.foot, JSON.stringify(want));
  for (const [name, html] of Object.entries({
    signedOut: signedOut(),
    unreachable: unreachable(),
  })) {
    assert.deepEqual(shape(html), want, `${name} is laid out unlike the splash`);
  }
  // The card's mark is where the first paint's mark landed: one size, one lift.
  assert.ok(want.page?.[1]?.includes(`--splash-mark:${CARD_MARK}`));
  assert.ok(want.page?.[1]?.includes(`--splash-lift:${CARD_LIFT}`));
});

test("the first paint is the landing mark where the cards' mark stands, said as loading", () => {
  const mark = renderToStaticMarkup(<MarkIntro landing />);
  const html = bootMarkup(mark, "Loading <now>");
  assert.match(html, /^<div id="boot" role="status"><style>/);
  assert.ok(html.includes(`--splash-mark:${CARD_MARK}`), "not the cards' mark size");
  assert.ok(html.includes(`translate:0 calc(-1 * ${CARD_LIFT})`), "not lifted to the cards' mark");
  assert.match(html, /<span class="boot-said">Loading &lt;now&gt;<\/span>/);
  assert.ok(html.includes(mark));
  assert.doesNotMatch(html, /<script/i, "the console allows no inline script");
  // A person who asked for less motion sees the overlay go at once.
  assert.match(html, /@media \(prefers-reduced-motion: reduce\)\{#boot\{transition:none\}\}/);
});
