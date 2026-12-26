// Checks the built site (run `pnpm build` first): every page carries its
// social preview and structured data, and each preview image exists at the
// size its tags declare.
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";
import {
  demo,
  deployment,
  features,
  hero,
  journey,
  pages,
  problem,
  site,
  start,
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

test("the terms index and every enlargeable demo step have destinations", () => {
  const home = readFileSync(join(dist, "index.html"), "utf8");
  const legal = readFileSync(join(dist, "terms/index.html"), "utf8");
  for (const { id } of terms.sections) {
    assert.ok(legal.includes(`href="#${id}"`), id);
    assert.ok(legal.includes(`id="${id}"`), id);
  }
  for (const { id } of journey.chapters) {
    assert.ok(home.includes(`id="${id}"`), id);
  }
  assert.equal(home.match(/class="tour-zoom"/g)?.length, journey.chapters.length);
  assert.ok(home.includes('<dialog class="tour-viewer"'));
});

const home = () => readFileSync(join(dist, "index.html"), "utf8");
const section = (id: string) =>
  home().match(new RegExp(`<section id="${id}"[\\s\\S]*?</section>`))?.[0] ?? "";

test("the first screen says what it is, that it is free, and gives one action and the film", () => {
  const intro = section("overview");
  assert.match(intro, /class="landing-mark"[^>]*><div class="mark-intro"/);
  assert.ok(intro.includes(site.tagline));
  assert.match(hero.lede, /\bfree, open source\b/);
  assert.ok(intro.includes(escaped(hero.lede)));
  assert.ok(intro.includes(escaped(hero.note)));
  // The film plays in the page, and its own controls work without the script.
  assert.match(intro, /<video controls[^>]*src="\/demo\/shift-lead\.mp4"/);
  assert.ok(intro.includes(demo.length));
  // Who wrote the reply, and through what, is said beside the film.
  assert.match(intro, /<figcaption[\s\S]*?custom adapter/);
  for (const ext of ["mp4", "png", "gif"]) {
    const path = `demo/shift-lead.${ext}`;
    assert.ok(home().includes(`"/${path}"`));
    assert.ok(existsSync(join(dist, path)));
  }
  assert.match(home(), /<header[\s\S]*?href="#steps">How it works<[\s\S]*?>Docs<\/a>/);
  const header = home().match(/<header[\s\S]*?<\/header>/)?.[0] ?? "";
  assert.doesNotMatch(header, /\b(?:sticky|fixed)\b/);
  assert.match(header, /text-base/);
});

test("the problem, the three steps and what is included are on the page in full", () => {
  assert.ok(section("why").includes(escaped(problem.heading)));
  const steps = section("steps");
  assert.equal(steps.match(/<li /g)?.length, 3);
  for (const { title, body } of journey.chapters) {
    assert.ok(steps.includes(escaped(title)), title);
    assert.ok(steps.includes(escaped(body)), body);
  }
  // A phone and a wide take in each theme for each step, each a file that was built.
  const shots = [...steps.matchAll(/(?:srcset|src)="([^"]+)"/g)].map((m) => m[1] ?? "");
  assert.equal(new Set(shots).size, 12);
  for (const src of shots) assert.ok(existsSync(join(dist, src)), src);
  const included = section("features");
  for (const { title, body } of features.items) {
    assert.ok(included.includes(escaped(title)), title);
    assert.ok(included.includes(escaped(body)), body);
  }
});

test("one action on the page is filled: Start Free, which leads to the commands", () => {
  assert.equal(home().match(/ bg-primary text-primary-foreground /g)?.length, 1);
  assert.match(home(), / bg-primary text-primary-foreground [^"]*" href="#start" id="start-free"/);
  const last = section("start");
  for (const line of start.commands) assert.ok(last.includes(escaped(line)), line);
  assert.equal(last.match(/<a /g)?.length, 1);
  assert.ok(last.includes(`href="${start.link.href}"`));
});

test("the commands are the install guide's own", () => {
  const guide = readFileSync(new URL("../../../docs/guides/install.md", import.meta.url), "utf8");
  assert.ok(guide.includes(start.commands.join("\n")));
});

test("the page is marked free, and the footer has two links", () => {
  assert.match(home(), /"isAccessibleForFree":true/);
  const footer = home().match(/<footer[\s\S]*?<\/footer>/)?.[0] ?? "";
  assert.deepEqual(
    [...footer.matchAll(/<a [^>]*>([^<]+)<\/a>/g)].map((m) => m[1]),
    ["GitHub", "Terms"],
  );
});
