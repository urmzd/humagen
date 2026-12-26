// Usage: node apps/site/showcase/film/render.mjs [--stills 1,5,9 --out dir]
// Draws every frame of film.html in Chrome and writes the page's film and poster. Needs Chrome and ffmpeg.
import { execFileSync } from "node:child_process";
import { createReadStream, existsSync, mkdirSync, mkdtempSync, rmSync } from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { extname, join, normalize } from "node:path";

const root = join(import.meta.dirname, "../../../..");
const { chromium } = createRequire(join(root, "scripts/screens/package.json"))("playwright-core");
const FPS = 30;
const POSTER = 3.2;
const arg = (name) => process.argv[process.argv.indexOf(name) + 1];
const types = {
  ".html": "text/html",
  ".js": "text/javascript",
  ".png": "image/png",
  ".woff2": "font/woff2",
};
const server = createServer((req, res) => {
  const file = join(root, normalize(decodeURIComponent(new URL(req.url, "http://x").pathname)));
  if (!file.startsWith(root) || !existsSync(file)) return res.writeHead(404).end();
  res.writeHead(200, { "content-type": types[extname(file)] ?? "application/octet-stream" });
  createReadStream(file).pipe(res);
});
await new Promise((r) => server.listen(0, "127.0.0.1", r));
const browser = await chromium.launch({ channel: "chrome" });
const open = async () => {
  const page = await browser.newPage({ viewport: { width: 1920, height: 1080 } });
  page.on("pageerror", (e) => console.error(e.message));
  await page.goto(`http://127.0.0.1:${server.address().port}/apps/site/showcase/film/film.html`);
  await page.evaluate(() => window.film.ready);
  return page;
};
const shoot = async (page, t, path) => {
  await page.evaluate((s) => window.film.seek(s), t);
  await page.screenshot({ path, type: "jpeg", quality: 95 });
};
const ffmpeg = (...args) => execFileSync("ffmpeg", ["-v", "error", "-y", ...args]);

if (process.argv.includes("--stills")) {
  const dir = arg("--out");
  mkdirSync(dir, { recursive: true });
  const page = await open();
  for (const t of arg("--stills").split(","))
    await shoot(page, Number(t), join(dir, `film-${t}.jpg`));
} else {
  const dir = mkdtempSync(join(tmpdir(), "humagen-film-"));
  const demo = join(root, "apps/site/public/demo");
  const page = await open();
  const total = Math.round((await page.evaluate(() => window.film.DURATION)) * FPS);
  let next = 0;
  const work = async (p) => {
    for (let f = next++; f < total; f = next++)
      await shoot(p, f / FPS, join(dir, `${String(f).padStart(5, "0")}.jpg`));
  };
  await Promise.all([page, await open(), await open(), await open()].map(work));
  const film = join(demo, "review.mp4");
  ffmpeg(
    "-framerate",
    String(FPS),
    "-i",
    join(dir, "%05d.jpg"),
    "-vf",
    "scale=in_range=pc:out_range=tv,format=yuv420p",
    "-c:v",
    "libx264",
    "-preset",
    "slow",
    "-crf",
    "20",
    "-movflags",
    "+faststart",
    film,
  );
  await shoot(page, POSTER, join(demo, "review.jpg"));
  rmSync(dir, { recursive: true });
}
await browser.close();
server.close();
