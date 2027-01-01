// Draws the agents' characters (packages/web/src/Mascot.tsx) for the native
// apps, which tint them in each agent's color. A character is two pictures of
// one size: its body, which is the color, and over it its shade, eyes and
// outfit, which are not.
//
//   node_modules/.pnpm/node_modules/.bin/tsx scripts/native/marks.tsx
//
// It needs rsvg-convert (librsvg).
import { execFileSync } from "node:child_process";
import { mkdirSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { createElement } from "react";
import { Mascot, mascotPersonas } from "../../packages/web/src/Mascot.tsx";

const root = join(dirname(fileURLToPath(import.meta.url)), "../..");
const require = createRequire(join(root, "apps/console/package.json"));
const { renderToStaticMarkup } = require("react-dom/server") as typeof import("react-dom/server");

const SIDE = 264;
const catalog = join(root, "apps/apple/Humagen/Assets.xcassets/Characters");
const drawables = join(root, "apps/android/app/src/main/res/drawable-nodpi");
mkdirSync(drawables, { recursive: true });
mkdirSync(catalog, { recursive: true });
const json = (path: string, value: unknown) =>
  writeFileSync(path, `${JSON.stringify({ ...(value as object), info: { author: "xcode", version: 1 } }, null, 2)}\n`);
json(join(catalog, "Contents.json"), {});

const COLORED = /<ellipse[^>]*fill="currentColor"[^>]*><\/ellipse>/g;
for (const persona of mascotPersonas) {
  const svg = renderToStaticMarkup(createElement(Mascot, { persona, size: SIDE })).replace(
    "<svg ",
    '<svg xmlns="http://www.w3.org/2000/svg" ',
  );
  const body = svg.match(COLORED);
  if (body?.length !== 3) throw new Error(`${persona}: expected a body and two feet in the agent's color`);
  const frame = svg.slice(0, svg.indexOf(">") + 1);
  const layers = {
    body: `${frame}${body.join("").replaceAll("currentColor", "#fff")}</svg>`,
    outfit: svg.replace(COLORED, ""),
  };
  for (const [layer, drawing] of Object.entries(layers)) {
    const png = execFileSync("rsvg-convert", ["-w", String(SIDE), "-h", String(SIDE)], { input: drawing });
    const set = join(catalog, `${persona}-${layer}.imageset`);
    mkdirSync(set, { recursive: true });
    writeFileSync(join(set, `${persona}-${layer}.png`), png);
    json(join(set, "Contents.json"), {
      images: [{ filename: `${persona}-${layer}.png`, idiom: "universal" }],
      properties: { "template-rendering-intent": layer === "body" ? "template" : "original" },
    });
    writeFileSync(join(drawables, `character_${persona}_${layer}.png`), png);
  }
}
