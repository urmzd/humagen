// Records one message in Humagen from Enter to the answer. rec.mjs <example> : dark and light, wide and phone, at once
import { mkdirSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";

const { chromium } = createRequire(
  new URL("../../../../scripts/screens/package.json", import.meta.url),
)("playwright-core");
const ASK = {
  signups: "Why did sign-ups drop on Tuesday?",
  renewal: "Get me ready for the Acme renewal",
  library: "Let’s open a library on our street",
};
const only = process.argv[2];
const b = await chromium.launch({ channel: "chrome" });
await Promise.all(
  [
    ["dark", "wide"],
    ["light", "wide"],
    ["dark", "phone"],
    ["light", "phone"],
  ].map(async ([theme, size]) => {
    const D = `${import.meta.dirname}/rec/${only}-${theme}-${size}/`;
    mkdirSync(D, { recursive: true });
    const c = await b.newContext({
      viewport: size === "wide" ? { width: 1000, height: 600 } : { width: 390, height: 640 },
      deviceScaleFactor: 2,
      colorScheme: theme,
      isMobile: size === "phone",
      hasTouch: size === "phone",
    });
    const p = await c.newPage();
    p.setDefaultTimeout(8000);
    await p.goto("http://127.0.0.1:8092/get-started", { waitUntil: "domcontentloaded" });
    await p.waitForTimeout(1800);
    await p
      .getByRole("button", { name: "Do This Later" })
      .click()
      .catch(() => {});
    await p.waitForTimeout(1200);
    if (!/8092\/$/.test(p.url())) {
      await p.goto("http://127.0.0.1:8092/", { waitUntil: "domcontentloaded" });
      await p.waitForTimeout(1500);
    }
    if (size === "wide") {
      const t = p.getByRole("button", { name: /Close sidebar/i }).first();
      if (await t.count()) await t.click().catch(() => {});
      await p.waitForTimeout(500);
    }
    const box = p.locator('textarea, [contenteditable="true"], [role="textbox"]').first();
    await box.click();
    await box.fill(ASK[only]);
    await p.waitForTimeout(200);
    await p.keyboard.press("Enter");
    const go = p.getByRole("button", { name: /^Send/ }).first();
    if (size === "phone" && (await go.count())) await go.click().catch(() => {});
    const t0 = Date.now(),
      log = [];
    let open = 0,
      done = 0;
    while (Date.now() - t0 < 14000) {
      const t = Date.now() - t0;
      if (!open) {
        const row = p.locator('summary:has-text("3 agents started working")').first();
        if (await row.count()) {
          await row.click().catch(() => {});
          open = t;
        }
      } else if (!done) {
        const row = p.locator('details:not([open]) > summary:has-text("3 agents worked")').first();
        if (await row.count()) {
          await row.click().catch(() => {});
          done = t;
        }
      } else if (t - done > 900) break;
      await p.screenshot({
        path: `${D}${String(t).padStart(5, "0")}.jpg`,
        type: "jpeg",
        quality: 95,
      });
      log.push(t);
    }
    await p.waitForTimeout(500);
    await p.screenshot({ path: `${D}end.png` });
    writeFileSync(`${D}log.json`, JSON.stringify({ open, done, frames: log.length }));
    console.log(only, theme, size, open, done, log.length, p.url().slice(21, 40));
  }),
);
await b.close();
