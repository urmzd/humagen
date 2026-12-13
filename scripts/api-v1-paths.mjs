// Fails on a first-party call to a legacy /api route (RFC 0022). Every client
// in this repository calls /api/v1, or one of the stable routes that callers
// outside Humagen hold. The legacy routes still answer, as deprecated aliases,
// for clients outside this repository.
//
//   node scripts/api-v1-paths.mjs
import { readdir, readFile } from "node:fs/promises";
import { join, relative } from "node:path";

const root = new URL("..", import.meta.url).pathname;
// What is checked: every first-party client of the API.
const dirs = ["apps", "packages", "pkg/client", "internal/app"];
const skipDirs = new Set(["node_modules", "dist", ".turbo", "coverage", "__snapshots__"]);
const exts = /\.(ts|tsx|js|mjs|cjs|go|md|html|json|yaml|yml)$/;

// A path of ours: /api/ after a quote, a space, a bracket, a template's end or
// a host of ours, so https://slack.com/api/ and ../api/index.md are not.
const ours = /(?:^|[\s"'`(}=,[<|>]|127\.0\.0\.1(?::\d+)?|localhost(?::\d+)?|\.example(?:\.com)?(?::\d+)?|\.test(?::\d+)?|\$HUMAGEN)\/api\/([a-z][\w.-]*)(\/[^\s"'`)]*)?/g;
// The stable routes keep their URL, with no version.
const stable = (seg, rest = "") =>
  (["a2a", "mcp", "discovery", "health"].includes(seg) && !/^\/\w/.test(rest)) ||
  (seg === "connections" && /^\/[^/]+\/callback\b/.test(rest));

// A line another open pull request owns: it moves to v1 once that lands.
const allowed = [
  { file: "apps/console/src/App.tsx", text: "as `ready` on GET /api/me says" }, // #849
];

async function* walk(dir) {
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    if (skipDirs.has(entry.name)) continue;
    const path = join(dir, entry.name);
    if (entry.isDirectory()) yield* walk(path);
    else if (exts.test(entry.name)) yield path;
  }
}

const found = [];
for (const dir of dirs) {
  for await (const path of walk(join(root, dir))) {
    const file = relative(root, path);
    const lines = (await readFile(path, "utf8")).split("\n");
    lines.forEach((line, i) => {
      for (const m of line.matchAll(ours)) {
        const [, seg] = m;
        const rest = line.slice((m.index ?? 0) + m[0].indexOf("/api/") + `/api/${seg}`.length).split(/[\s"'`]/)[0];
        if (seg === "v1" || stable(seg, rest)) continue;
        if (allowed.some((a) => a.file === file && line.includes(a.text))) continue;
        found.push(`${file}:${i + 1}: ${line.trim()}`);
      }
    });
  }
}
if (found.length) {
  console.error(
    `A first-party client names a legacy /api route; use /api/v1 (RFC 0022, docs/rfcs/0022-api-conventions.md):\n${found.join("\n")}`,
  );
  process.exit(1);
}
console.log("Every first-party API path is under /api/v1 or a stable route.");
