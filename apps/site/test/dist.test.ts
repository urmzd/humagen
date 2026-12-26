// Checks the built site (run `pnpm build` first): every page carries its
// social preview and structured data, and each preview image exists at the
// size its tags declare.
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";
import {
  asks,
  change,
  demo,
  deployment,
  film,
  hero,
  install,
  pages,
  reasons,
  record,
  site,
  steps,
} from "../src/content/site.ts";
import { terms, termsDate } from "../src/content/terms.ts";

const dist = new URL("../dist", import.meta.url).pathname;
const built = [
  { file: "index.html", page: pages.home, ld: "SoftwareApplication" },
  { file: "terms/index.html", page: pages.terms },
  { file: "404.html" },
];

const meta = (html: string, key: string): string | undefined =>
  html.match(new RegExp(`<meta (?:property|name)="${key}" content="([^"]*)"`))?.[1];

/** A PNG's width and height, from its IHDR chunk. */
const pngSize = (buf: Buffer) => {
  assert.equal(buf.subarray(1, 4).toString("latin1"), "PNG", "not a PNG");
  return { width: buf.readUInt32BE(16), height: buf.readUInt32BE(20) };
};

test("the site is built", () => {
  assert.ok(existsSync(join(dist, "index.html")), "run pnpm build before the tests");
});

for (const b of built) {
  test(`${b.file} has a 1200x630 social preview`, () => {
    const html = readFileSync(join(dist, b.file), "utf8");
    for (const key of [
      "og:title",
      "og:description",
      "og:url",
      "og:type",
      "og:site_name",
      "og:image:alt",
      "twitter:image",
    ]) {
      assert.ok(meta(html, key), `${b.file} has no ${key}`);
    }
    assert.equal(meta(html, "twitter:card"), "summary_large_image");
    const image = meta(html, "og:image") ?? "";
    assert.ok(
      image.startsWith(`${site.url}/og/`),
      `og:image ${image} is not under ${site.url}/og/`,
    );
    assert.equal(meta(html, "twitter:image"), image);
    const file = join(dist, new URL(image).pathname);
    assert.ok(existsSync(file), `${file} is missing`);
    assert.deepEqual(pngSize(readFileSync(file)), { width: 1200, height: 630 });
    assert.equal(meta(html, "og:image:width"), "1200");
    assert.equal(meta(html, "og:image:height"), "630");
    if (b.page) {
      const canonical = new URL(b.page.path, site.url).href;
      assert.equal(meta(html, "og:url"), canonical);
      assert.equal(meta(html, "og:title"), b.page.title);
      assert.ok(html.includes(`<link rel="canonical" href="${canonical}">`), "canonical");
      assert.ok(
        readFileSync(join(dist, "sitemap.xml"), "utf8").includes(`<loc>${canonical}</loc>`),
      );
    }
  });

  const { page, ld } = b;
  if (page && ld) {
    test(`${b.file} has ${ld} structured data that matches the page`, () => {
      const html = readFileSync(join(dist, b.file), "utf8");
      const raw = html.match(/<script type="application\/ld\+json">([^<]*)<\/script>/)?.[1];
      assert.ok(raw, `${b.file} has no JSON-LD`);
      const data = JSON.parse(raw);
      assert.equal(data["@type"], ld);
      assert.equal(data.image, meta(html, "og:image"));
      for (const banned of ["aggregateRating", "review", "offers"]) {
        assert.ok(!(banned in data), `${b.file} JSON-LD claims ${banned}`);
      }
    });
  }
}

test("the old deployment URL forwards to the private VM guide", () => {
  const redirect = readFileSync(join(dist, "deploy/index.html"), "utf8");
  assert.ok(redirect.includes(`<link rel="canonical" href="${deployment.privateVmHref}">`));
  assert.ok(redirect.includes(`http-equiv="refresh" content="0;url=${deployment.privateVmHref}"`));
  assert.ok(
    !readFileSync(join(dist, "sitemap.xml"), "utf8").includes(`<loc>${site.url}/deploy</loc>`),
  );
});

/** Text as Astro writes it into HTML. */
const escaped = (text: string) =>
  text
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");

test("the terms page shows the whole of its text, its links and the day it changed", () => {
  const html = readFileSync(join(dist, "terms/index.html"), "utf8");
  assert.ok(html.includes(`<title>${escaped(pages.terms.title)}</title>`), "title");
  assert.ok(html.includes(`<time datetime="${terms.updated}">${termsDate()}</time>`));
  const shows = (text: string) =>
    assert.ok(html.includes(escaped(text)) || html.includes(text), `the page lacks: ${text}`);
  for (const p of terms.intro) shows(p);
  for (const s of terms.sections) {
    assert.ok(html.includes(`id="${s.id}"`), s.id);
    shows(s.title);
    for (const p of s.body) shows(p);
    for (const l of s.links ?? []) {
      assert.ok(html.includes(`href="${l.href}"`), l.href);
      shows(l.label);
    }
  }
});

test("every line of the terms index has a destination", () => {
  const _home = readFileSync(join(dist, "index.html"), "utf8");
  const legal = readFileSync(join(dist, "terms/index.html"), "utf8");
  for (const { id } of terms.sections) {
    assert.ok(legal.includes(`href="#${id}"`), id);
    assert.ok(legal.includes(`id="${id}"`), id);
  }
});

const home = () => readFileSync(join(dist, "index.html"), "utf8");
const section = (id: string) =>
  home().match(new RegExp(`<section id="${id}"[\\s\\S]*?</section>`))?.[0] ?? "";

test("the first screen says what it does and that it is free, and shows agents at work", () => {
  const intro = section("overview");
  assert.match(intro, /class="landing-mark"[^>]*><div class="mark-intro"/);
  assert.ok(intro.includes(escaped(hero.title)));
  assert.match(hero.lede, /\bfree and open source\b/i);
  assert.ok(intro.includes(escaped(hero.lede)));
  // Each question has its finished answer as a picture, and a recording in each theme and size.
  for (const { id, say, shows } of demo.items) {
    assert.ok(intro.includes(`data-take="${id}"`), id);
    assert.ok(intro.includes(escaped(say)) && intro.includes(escaped(shows)), say);
    for (const theme of ["light", "dark"])
      for (const size of ["wide", "phone"]) {
        const file = `demo/${id}-${theme}-${size}.mp4`;
        assert.ok(existsSync(join(dist, file)), file);
      }
  }
  // The answers come from example data, so the page says so.
  assert.match(demo.note, /example data/);
  assert.ok(intro.includes(escaped(demo.note)));
  // Without the script the first answer is in view, and the questions that need it are not.
  assert.match(intro, /class="demo-asks"[^>]* hidden/);
  assert.doesNotMatch(intro.match(/<div class="demo-take"[^>]*>/)?.[0] ?? "hidden", /hidden/);
  assert.match(home(), /<header[\s\S]*?href="#how">How it works<[\s\S]*?>Docs<\/a>/);
  const header = home().match(/<header[\s\S]*?<\/header>/)?.[0] ?? "";
  assert.doesNotMatch(header, /\b(?:sticky|fixed)\b/);
  assert.match(header, /text-base/);
});

test("the film is the second action, opens without the script and can be read", () => {
  assert.match(section("overview"), new RegExp(`href="${film.file}" id="film-action"`));
  const room = home().match(/<dialog id="film"[\s\S]*?<\/dialog>/)?.[0] ?? "";
  assert.match(room, /<video controls[^>]*preload="none"/);
  assert.ok(room.includes(escaped(film.summary)));
  assert.ok(room.includes(`href="${film.credits.href}"`));
  for (const file of [film.file, film.poster]) assert.ok(existsSync(join(dist, file)), file);
  const credits = new URL("../showcase/film-credits.md", import.meta.url);
  assert.ok(film.credits.href.endsWith("/apps/site/showcase/film-credits.md"));
  assert.ok(existsSync(credits));
});

test("what changes for a team, and how it works, are on the page", () => {
  const table = section("change");
  for (const text of [change.before, change.after, ...change.rows.flatMap((r) => Object.values(r))])
    assert.ok(table.includes(escaped(text)), text);
  const how = section("how");
  for (const { name, value } of [steps.agent, steps.ask, steps.approve])
    assert.ok(how.includes(escaped(name)) && how.includes(escaped(value)), name);
  for (const { place, say } of asks)
    assert.ok(how.includes(place) && how.includes(escaped(say)), say);
});

test("the proof is a real pull request, with its source", () => {
  const proof = section("record");
  assert.ok(proof.includes(escaped(record.body)));
  assert.ok(proof.includes(`href="${record.link.href}"`));
  assert.ok(proof.includes(escaped(record.note)));
  for (const id of ["overview", "how", "record"])
    for (const [, src = ""] of section(id).matchAll(/(?:srcset|src)="([^"]+)"/g))
      assert.ok(existsSync(join(dist, src)), src);
});

test("why to use it is on the page: free for everyone, and the data stays with the team", () => {
  const list = section("why");
  assert.match(reasons.heading, /^Free\b/);
  for (const { name, value } of reasons.items) {
    assert.ok(list.includes(escaped(name)), name);
    assert.ok(list.includes(escaped(value)), value);
  }
});

test("one action on the page is filled: Install Humagen, which leads to the commands", () => {
  assert.equal(home().match(/ bg-primary text-primary-foreground /g)?.length, 1);
  assert.match(
    home(),
    / bg-primary text-primary-foreground [^"]*" href="#install" id="hero-action"/,
  );
  const last = section("install");
  for (const line of install.start.commands) assert.ok(last.includes(escaped(line)), line);
  for (const { title, body, links } of install.next) {
    assert.ok(last.includes(escaped(title)) && last.includes(escaped(body)), title);
    for (const { href } of links) assert.ok(last.includes(`href="${href}"`), href);
  }
  // A team that turns on sign-in cannot run agents without the data guard, so the page says so.
  assert.match(last, /Team sign-in also needs the data guard/);
});

test("the commands and the guides the page names are in the repository", () => {
  const guide = (name: string) =>
    readFileSync(new URL(`../../../docs/guides/${name}.md`, import.meta.url), "utf8");
  assert.ok(guide("install").includes(install.start.commands.join("\n")));
  for (const { href } of install.next.flatMap((n) => n.links))
    assert.ok(guide(href.match(/guides\/([^/]+)\/$/)?.[1] ?? "?"), href);
});

test("the page is marked free, and the footer has two links", () => {
  assert.match(home(), /"isAccessibleForFree":true/);
  const footer = home().match(/<footer[\s\S]*?<\/footer>/)?.[0] ?? "";
  assert.deepEqual(
    [...footer.matchAll(/<a [^>]*>([^<]+)<\/a>/g)].map((m) => m[1]),
    ["GitHub", "Terms"],
  );
});
