/**
 * Times a first message from Send to its first words, against a real local
 * host and a scripted model that streams: what the person sees, and when.
 * Run: HUMAGEN_HOST=<fixture host> node --experimental-strip-types first-message.ts
 */
import { spawn } from "node:child_process";
import { mkdtempSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { chromium } from "playwright-core";

const THINK_MS = Number(process.env.THINK_MS ?? 600);
/** Added to the POST that starts the session, as a network and a busy server add it. */
const POST_MS = Number(process.env.POST_MS ?? 0);
const words = "Here is the plan. First we list the files, then we read each one in turn.".split(
  " ",
);
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

const model = createServer(async (req, res) => {
  for await (const _ of req);
  res.writeHead(200, { "Content-Type": "text/event-stream" });
  const send = (delta: unknown, finish_reason: string | null = null) =>
    res.write(
      `data: ${JSON.stringify({ id: "c", object: "chat.completion.chunk", created: 1, model: "m", choices: [{ index: 0, delta, finish_reason }] })}\n\n`,
    );
  await sleep(THINK_MS);
  for (const w of words) {
    send({ role: "assistant", content: `${w} ` });
    await sleep(40);
  }
  send({}, "stop");
  res.end("data: [DONE]\n\n");
});
await new Promise<void>((r) => model.listen(0, "127.0.0.1", r));
const modelPort = (model.address() as { port: number }).port;
const port = 20000 + Math.floor(Math.random() * 20000);
const dir = mkdtempSync(join(tmpdir(), "humagen-first-"));
const provider = (name: string) =>
  `    - name: ${name}\n      kind: openai\n      openai: {base_url: "http://127.0.0.1:${modelPort}/v1", key: {ref: env:FIRST_MODEL_KEY}}\n`;
writeFileSync(
  join(dir, "p.yaml"),
  `api_version: humagen/v1\nkind: Platform\nmetadata: {name: default}\nspec:\n  models:\n${provider("anthropic")}`,
);
const env: NodeJS.ProcessEnv = { ...process.env, FIRST_MODEL_KEY: "fixture-only" };
for (const k of Object.keys(env)) if (/_API_KEY$/.test(k)) delete env[k];
const host = spawn(
  process.env.HUMAGEN_HOST ?? "",
  [
    "serve",
    "-f",
    join(dir, "p.yaml"),
    "-auth=dev",
    "-seed",
    "-preinstall-builtins",
    "-state=memory",
    "-storage=memory",
    `-addr=127.0.0.1:${port}`,
    `-web=${process.env.HUMAGEN_WEB}`,
    "-sandbox=unisolated",
  ],
  { cwd: dir, env, stdio: ["ignore", "ignore", "pipe"] },
);
let log = "";
host.stderr?.on("data", (d) => {
  log += d;
});
const base = `http://127.0.0.1:${port}`;
for (let i = 0; i < 100; i++) {
  if (
    await fetch(`${base}/api/v1/me`)
      .then(() => true)
      .catch(() => false)
  )
    break;
  await sleep(200);
}
const browser = await chromium.launch({
  args: ["--no-sandbox"],
  executablePath: process.env.CHROMIUM,
});
try {
  const runs: Record<string, number>[] = [];
  for (let n = 0; n < Number(process.env.RUNS ?? 4); n++) {
    const page = await (
      await browser.newContext({ viewport: { width: 1280, height: 800 } })
    ).newPage();
    if (POST_MS)
      await page.route(/\/api\/v1\/sessions(\?[^/]*)?$/, async (route) => {
        if (route.request().method() === "POST") await sleep(POST_MS);
        await route.continue();
      });
    await page.goto(base);
    const box = page.locator('form[aria-label="Message"] textarea');
    await box.waitFor();
    await sleep(1200);
    const text = `Plan the launch ${n}`;
    await box.fill(text);
    // Every frame, what is on screen, from the moment Send is pressed.
    await page.evaluate((said) => {
      const w = window as unknown as {
        marks: Record<string, number>;
        from: number;
        tops: number[];
        lost: number;
      };
      w.marks = {};
      w.tops = [];
      w.lost = 0;
      const mark = (k: string, yes: boolean) => {
        if (yes && !(k in w.marks)) w.marks[k] = Math.round(performance.now() - w.from);
      };
      const look = () => {
        if (w.from) {
          const log = document.querySelector('[role="log"]');
          const t = log?.textContent ?? "";
          // Where the message stands on every frame it is on screen: it must not move once it shows.
          const at = [...document.querySelectorAll<HTMLElement>("[data-message-text]")].find((el) =>
            el.textContent?.includes(said),
          );
          const y = at && Math.round(at.getBoundingClientRect().top);
          if (y !== undefined && w.tops.at(-1) !== y) w.tops.push(y);
          if ("message" in w.marks && !at) w.lost++;
          mark("message", t.includes(said));
          mark(
            "working",
            !!log?.querySelector(
              '[aria-busy="true"], [data-aui*="work"], .aui-shimmer, [data-working]',
            ) || /Thinking|Working|Starting/.test(t),
          );
          mark("words", t.includes("Here is"));
          mark("done", t.includes("in turn."));
          mark("address", location.pathname.startsWith("/messages/"));
        }
        requestAnimationFrame(look);
      };
      requestAnimationFrame(look);
      document.addEventListener(
        "keydown",
        (e) => {
          if (e.key === "Enter") w.from = performance.now();
        },
        { capture: true, once: true },
      );
    }, text);
    await box.press("Enter");
    await page
      .waitForFunction(() => "done" in (window as unknown as { marks: object }).marks, undefined, {
        timeout: 30000,
      })
      .catch(() => {});
    const result = await page.evaluate(() => {
      const w = window as unknown as {
        marks: Record<string, number>;
        from: number;
        tops: number[];
        lost: number;
      };
      const net = performance
        .getEntriesByType("resource")
        .filter((r) => r.startTime >= w.from && /\/api\/v1\/sessions/.test(r.name))
        .slice(0, 6)
        .map(
          (r) =>
            `${r.name.replace(location.origin, "").slice(0, 60)} ${Math.round(r.startTime - w.from)}+${Math.round(r.duration)}`,
        );
      return { marks: w.marks, tops: w.tops, lost: w.lost, net };
    });
    runs.push(result.marks);
    console.log(
      JSON.stringify(result.marks),
      `top ${result.tops.join(" > ")}, gone for ${result.lost} frames`,
      n === 0 ? result.net.join("\n  ") : "",
    );
    if (n === 0 && process.env.SHOT) await page.screenshot({ path: process.env.SHOT });
    await page.context().close();
  }
} finally {
  await browser.close();
  host.kill();
  model.close();
  if (process.env.LOG) console.log(log.slice(-3000));
}
