// The New Agent card with its characters (wide), and the same card on a phone
import { createRequire } from "node:module";

const { chromium } = createRequire(
  new URL("../../../../scripts/screens/package.json", import.meta.url),
)("playwright-core");
const D = `${import.meta.dirname}/pg/`;
const b = await chromium.launch({ channel: "chrome" });
await Promise.all(
  [
    ["dark", "wide"],
    ["light", "wide"],
    ["dark", "phone"],
    ["light", "phone"],
  ].map(async ([theme, size]) => {
    const w = size === "wide";
    const c = await b.newContext({
      viewport: w ? { width: 1000, height: 900 } : { width: 390, height: 900 },
      deviceScaleFactor: w ? 2 : 3,
      colorScheme: theme,
      isMobile: !w,
      hasTouch: !w,
    });
    const p = await c.newPage();
    p.setDefaultTimeout(8000);
    await p.goto("http://127.0.0.1:8092/get-started", { waitUntil: "domcontentloaded" });
    await p.waitForTimeout(1500);
    await p
      .getByRole("button", { name: "Do This Later" })
      .click()
      .catch(() => {});
    await p.waitForTimeout(600);
    await p.goto("http://127.0.0.1:8092/agents/new", { waitUntil: "domcontentloaded" });
    await p.waitForTimeout(1800);
    const r = await p.evaluate(() => {
      const h = [...document.querySelectorAll("main *")].find(
        (e) => e.childElementCount === 0 && e.textContent.trim() === "Your own agent",
      );
      let e = h;
      while (
        e &&
        !(e.getBoundingClientRect().height > 420 && getComputedStyle(e).borderTopWidth !== "0px")
      )
        e = e.parentElement;
      const q = e.getBoundingClientRect();
      const row = [...document.querySelectorAll("main *")]
        .filter(
          (x) =>
            x.childElementCount === 0 &&
            /^(Researcher|Weekly Reporter|Document Writer)$/.test(x.textContent.trim()),
        )
        .map((x) => x.getBoundingClientRect().bottom);
      return [q.x, q.y, q.width, q.height, ...row];
    });
    const bottom = r[5] + 18;
    await p.screenshot({
      path: `${D}agent-${theme}-${size}.png`,
      clip: { x: r[0], y: r[1], width: r[2], height: bottom - r[1] },
    });
    console.log(theme, size, r.map(Math.round).join(" "));
  }),
);
await b.close();
