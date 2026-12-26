// An agent that waits for a yes, in both themes and at both sizes
import { mkdirSync } from "node:fs";
import { createRequire } from "node:module";

const { chromium } = createRequire(
  new URL("../../../../scripts/screens/package.json", import.meta.url),
)("playwright-core");
const D = `${import.meta.dirname}/pg/`;
mkdirSync(D, { recursive: true });
const b = await chromium.launch({ channel: "chrome" });
await Promise.all(
  [
    ["dark", "wide"],
    ["light", "wide"],
    ["dark", "phone"],
    ["light", "phone"],
  ].map(async ([theme, size]) => {
    const c = await b.newContext({
      viewport: size === "wide" ? { width: 760, height: 620 } : { width: 390, height: 640 },
      deviceScaleFactor: 3,
      colorScheme: theme,
      isMobile: size === "phone",
      hasTouch: size === "phone",
    });
    const p = await c.newPage();
    p.setDefaultTimeout(8000);
    const go = async (u) => {
      await p.goto(`http://127.0.0.1:8092${u}`, { waitUntil: "domcontentloaded" });
      await p.waitForTimeout(1500);
    };
    await go("/get-started");
    await p
      .getByRole("button", { name: "Do This Later" })
      .click()
      .catch(() => {});
    await p.waitForTimeout(700);
    await go("/");
    const box = p.locator('textarea, [contenteditable="true"], [role="textbox"]').first();
    await box.click();
    await box.fill("Fix the email check");
    await p.waitForTimeout(200);
    await p.keyboard.press("Enter");
    const s = p.getByRole("button", { name: /^Send/ }).first();
    if (size === "phone" && (await s.count())) await s.click().catch(() => {});
    await p
      .getByText(/Approve/)
      .first()
      .waitFor({ timeout: 12000 })
      .catch(() => console.log("no approval", theme, size));
    await p.waitForTimeout(900);
    await p.screenshot({ path: `${D}ask-${theme}-${size}.png` });
  }),
);
await b.close();
