import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";
import { pdfParts } from "./pdfParts.ts";

test("every decoder the PDF reader asks for by name is served with the console", () => {
  const root = join(import.meta.dirname, "..");
  const names = [...pdfParts(root).keys()];
  const worker = readFileSync(
    join(root, "node_modules/pdfjs-dist/legacy/build/pdf.worker.mjs"),
    "utf8",
  );
  const asked = [...worker.matchAll(/_noWasmFilename = "([^"]+)"/g)].map(([, name]) => name);
  assert.ok(asked.length >= 2, "the reader still names its decoders this way");
  for (const name of asked)
    assert.ok(
      names.some((path) => path.endsWith(`/wasm/${name}`)),
      `${name} is served`,
    );
  // The maps for text in Chinese, Japanese and Korean, and the fonts a PDF may leave out.
  assert.ok(names.some((path) => path.endsWith("/cmaps/UniGB-UCS2-H.bcmap")));
  assert.ok(names.some((path) => path.includes("/standard_fonts/FoxitSerif")));
});
