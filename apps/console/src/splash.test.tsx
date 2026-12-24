import assert from "node:assert/strict";
import { test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { MarkIntro, markIntroRest } from "@humagen/web/MarkIntro";
import { renderToStaticMarkup } from "react-dom/server";
import { CARD_LIFT, CARD_MARK } from "./boot.ts";
import { bootMarkup } from "./bootPage.ts";
import { brandCopy, servedBranding } from "./branding.ts";
import { TitleIntro } from "./pages.ts";
import { SignedOut } from "./SignedOut.tsx";
import { Splash } from "./Splash.tsx";
import { signInProblemLine } from "./signInProblem.ts";
import { TitleCard } from "./TitleCard.tsx";

// The signed-out card plays its intro once the code is read, as the console reads it on Sign Out.
await TitleIntro.preload();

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
  renderToStaticMarkup(<Splash branding={servedBranding("Humagen")} onSignOut={noop} />);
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
  assert.doesNotMatch(text(html), /Signed in as/);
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

test("a person with no role or signed out meets the friendly intro; the unreachable card stays still", () => {
  // The owner's call on 2026-12-02: the cubes with eyes fly in, go round and land as the mark.
  for (const [name, html] of Object.entries({ splash: splash(), signedOut: signedOut() })) {
    assert.match(html, /class="mark-intro /, `${name} has no act`);
    assert.match(html, /splash-card/, `${name} does not settle after the act`);
    assert.doesNotMatch(html, /mark-intro-landing/, `${name} plays the landing alone`);
  }
  const still = unreachable();
  assert.doesNotMatch(
    still,
    /mark-intro|splash-card|splash-settle/,
    "unreachable replays the mark",
  );
  assert.match(
    still,
    /<svg class="hm-mark"[^>]*aria-hidden="true"/,
    "unreachable has no still mark",
  );
});

test("the way out or in is under the line from the first frame, outside what the act moves", () => {
  for (const html of [splash(), signedOut()]) {
    // Not inside the card the intro settles, and given no animation of its own.
    const card = html.slice(html.indexOf('class="splash-card'), html.indexOf("splash-way"));
    assert.doesNotMatch(card, /<a |<button /, "what to do moves with the act");
    assert.doesNotMatch(styles(html).join("\n"), /splash-way/);
    assert.doesNotMatch(classesOf(html, "splash-way"), /absolute|bottom-/);
    // Above the moving card, whose unseen name and line pass over it during the act.
    assert.match(classesOf(html, "splash-way"), /\brelative\b.*\bz-10\b/);
  }
  assert.match(text(signedOut()), /Sign In/);
});

test("the name arrives with the cubes and lands before the subtitle", () => {
  const html = splash();
  const css = styles(html).join("\n");
  assert.doesNotMatch(html, /splash-rule|splash-flip|splash-name-mask|splash-name-panels/);
  assert.match(
    html,
    /aria-hidden="true" class="splash-name-soft [^"]*hidden[^"]*motion-safe:block[^"]*"/,
  );
  const [, duration, start] = css.match(/splash-arrive (\d+)ms [^)]*\) (\d+)ms/) ?? [];
  const [, settleDuration, settleStart] = css.match(/splash-settle (\d+)ms [^)]*\) (\d+)ms/) ?? [];
  const subtitle = Number(css.match(/splash-rise \d+ms [^)]*\) (\d+)ms/)?.[1]);
  assert.equal(Number(start), markIntroRest);
  assert.equal(start, settleStart);
  assert.equal(duration, settleDuration);
  assert.ok(Number(start) + Number(duration) < subtitle);
});

test("nothing moves on the splash for someone who asked for less motion", () => {
  for (const html of [splash(), signedOut()]) {
    // The reveal's own stylesheet; the act's is MarkIntro's, checked with it (mark-acts.test.ts).
    const block = styles(html).find((b) => b.includes("splash-arrive")) ?? "";
    const query = "@media (prefers-reduced-motion: no-preference) {";
    const start = block.indexOf(query);
    assert.ok(start >= 0);
    const outside = block.slice(0, start) + block.slice(block.indexOf("@keyframes"));
    assert.doesNotMatch(outside, /animation\s*:/, "an animation is set outside the query");
    assert.equal(block.slice(0, start).trim(), "", "the reveal says something outside its query");
    assert.doesNotMatch(block, /infinite/, "the reveal plays once");
  }
});

test("a card that waits on a person after the intro moves nothing at all", () => {
  for (const [name, html] of Object.entries({
    // A sign-in that did not finish says why at once, with no act before it.
    problem: signedOut({ line: signInProblemLine("expired") }),
    unreachable: unreachable(),
    ownLogo: signedOut({ branding: acme }),
    markless: signedOut({ markless: true }),
  })) {
    assert.equal(styles(html).length, 0, `${name} carries a stylesheet`);
    assert.doesNotMatch(
      html,
      /class="(?:[^"]*\s)?splash-(?:card|name(?:-flight|-soft)?|soon)(?=[\s"])/,
      `${name} has a part that moves`,
    );
  }
});

test("a workspace with its own logo shows that logo, still, and never Humagen's mark", () => {
  for (const [name, html] of Object.entries({
    splash: renderToStaticMarkup(<Splash branding={acme} onSignOut={noop} />),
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
      renderToStaticMarkup(<Splash branding={b} onSignOut={noop} />),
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

test("signed out, the card is the name and the way back in, with no line to read", () => {
  const html = signedOut({ signIn: "/auth/login?return_to=%2F" });
  assert.match(html, /<h1[^>]*>Humagen<\/h1>/);
  assert.doesNotMatch(html, /<p /, "the card says what Sign In already says");
  assert.match(html, /<a [^>]*href="\/auth\/login\?return_to=%2F"[^>]*>Sign In<\/a>/);
  // The line's room is kept under Sign In, so the mark stands where it does on every card.
  assert.match(classesOf(html, "splash-way"), /\bmb-16\b/);
});

test("a card after Sign Out says so from the first frame, and the mark stands where it was", () => {
  const html = signedOut({ out: true });
  // Under what to do and not in the card the intro moves, so nobody waits for it.
  assert.match(html, /mark-intro/);
  assert.match(html, /<p role="status"[^>]*>You’re signed out\./);
  assert.ok(html.indexOf('role="status"') > html.indexOf(">Sign In<"));
  assert.doesNotMatch(html, /<p class="[^"]*splash-soon/);
  assert.equal(classesOf(html, "splash-way"), classesOf(signedOut(), "splash-way"));
  // What went wrong is said in its stead, at once and on the still card.
  const kept = signedOut({ out: true, line: defaultCopy.splash.sessionKept });
  assert.doesNotMatch(kept, /mark-intro|role="status"/);
  assert.match(text(kept), /could not end the session/);
});

test("several ways to sign in are each a link, the server's own first, with the mark where it was", () => {
  const providers = [
    { id: "sso", name: "Okta" },
    { id: "google", name: "Google" },
    { id: "github", name: "GitHub" },
    { id: "slack", name: "Slack" },
    { id: "email", name: "Email" },
  ];
  for (const props of [{}, { line: signInProblemLine("outsider") }]) {
    const html = signedOut({ signIn: "/auth/login?return_to=%2Fruns", providers, ...props });
    const links = [...html.matchAll(/<a class="([^"]*)" href="([^"]*)">(.*?)<\/a>/g)];
    assert.deepEqual(
      links.map((l) => [l[2]?.replaceAll("&amp;", "&"), text(l[3] ?? "").trim()]),
      [
        ["/auth/login?return_to=%2Fruns&provider=sso", "Continue with Okta"],
        ["/auth/login?return_to=%2Fruns&provider=google", "Continue with Google"],
        ["/auth/login?return_to=%2Fruns&provider=github", "Continue with GitHub"],
        ["/auth/login?return_to=%2Fruns&provider=slack", "Continue with Slack"],
        ["/auth/login?return_to=%2Fruns&provider=email", "Continue with Email"],
      ],
    );
    // On a phone held sideways the card is taller than the page, and scrolls to the last.
    assert.match(html, /<main class="[^"]*\boverflow-y-auto\b/);
    // Each but the server's own, whose mark the console does not know, has one.
    assert.deepEqual(
      links.map((l) => l[3]?.includes("<svg")),
      [false, true, true, true, true],
    );
    assert.doesNotMatch(text(html), /Sign In/);
    // The first is the one that stands out, and only it.
    assert.notEqual(links[0]?.[1], links[1]?.[1]);
    assert.equal(links[1]?.[1], links[2]?.[1]);
    // The row keeps the height it has with one button, so the mark does not move.
    assert.equal(
      classesOf(html, "splash-way").trim(),
      classesOf(signedOut(props), "splash-way").trim(),
    );
  }
  assert.match(
    signedOut({ signIn: "/auth/login", providers }),
    /href="\/auth\/login\?provider=sso"/,
  );
});

test("a sign-in that did not finish says why on the same card", () => {
  const line = signInProblemLine("expired");
  assert.equal(line, defaultCopy.splash.problems.expired);
  assert.equal(signInProblemLine("<script>"), defaultCopy.splash.problems.unknown);
  assert.equal(signInProblemLine("toString"), defaultCopy.splash.problems.unknown);
  const html = signedOut({ line });
  assert.ok(text(html).includes(line));
  assert.doesNotMatch(
    classesOf(html, "splash-way"),
    /\bmb-16\b/,
    "a card with a line keeps its room twice",
  );
});

test("every title card stands on one centre line, at one size and one spacing", () => {
  const shape = (html: string) => ({
    page: html.match(/<main class="([^"]*)" style="([^"]*)"/)?.slice(1),
    mark: html.match(/<span class="(grid size-\[var\(--splash-mark\)\][^"]*)"/)?.[1],
    name: classesOf(html, "text-\\[calc")
      .replace(/^splash-name\s+/, "")
      .trim(),
    line: html
      .match(/<p class="([^"]*)"/)?.[1]
      ?.replace(/\bsplash-soon\b/, "")
      .trim(),
    way: classesOf(html, "splash-way").trim(),
  });
  const want = shape(splash());
  assert.ok(want.page && want.mark && want.name && want.line && want.way, JSON.stringify(want));
  for (const [name, html] of Object.entries({
    signedOut: signedOut({ line: signInProblemLine("expired") }),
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
