import assert from "node:assert/strict";
import { test } from "node:test";
import { csvPreview } from "./artifactPreview.ts";
import { excerptOf, imageType, shownAs } from "./filePreview.ts";

const as = (title: string, mime = "") => shownAs({ title, mime });

test("a file is shown as what it is, and one that could run is never drawn", () => {
  assert.equal(as("capture.png", "image/png"), "image");
  assert.equal(as("notes.txt", "text/plain; charset=utf-8"), "lines");
  assert.equal(as("plan.docx", "application/vnd.openxmlformats-officedocument"), "lines");
  assert.equal(as("budget.ods", "application/octet-stream"), "lines");
  assert.equal(as("config", "application/json"), "lines");
  assert.equal(as("plan.pdf", "application/pdf"), "pages");
  // An SVG is read as its source, and what cannot be read is a download.
  assert.equal(as("mark.svg", "image/svg+xml"), "lines");
  assert.equal(as("release.zip", "application/zip"), "download");
  assert.equal(as("call.wav", "audio/wav"), "download");
  // A picked file the browser gave no type is known by its name.
  assert.equal(as("notes.md"), "lines");
  assert.equal(as("release.zip"), "download");
});

test("a picked picture's type comes from the browser, or else its name", () => {
  assert.equal(imageType("a", "image/webp"), "image/webp");
  assert.equal(imageType("photo.JPG"), "image/jpeg");
  assert.equal(imageType("mark.svg", "image/svg+xml"), undefined);
});

test("a sheet's first rows keep their columns, and a long cell is cut", () => {
  const sheet = csvPreview("Item,Owner\nPackaging,Jon\nRetail availability date,Mira\n");
  assert.equal(
    excerptOf(sheet, { title: "plan.csv", mime: "text/csv" }),
    "Item              Owner\nPackaging         Jon\nRetail availabi…  Mira",
  );
});

test("slides and documents say their first words, and an empty file says nothing", () => {
  const file = { title: "a", mime: "" };
  assert.equal(
    excerptOf(
      {
        kind: "presentation",
        slides: [{ title: "Launch", paragraphs: ["Launch", "Hold the date"], notes: [] }],
        truncated: false,
      },
      file,
    ),
    "Launch\nHold the date",
  );
  assert.equal(
    excerptOf(
      { kind: "document", paragraphs: ["Plan", "Keep November 12"], truncated: false },
      file,
    ),
    "Plan\nKeep November 12",
  );
  assert.equal(excerptOf({ kind: "text", text: " \n", markdown: false }, file), undefined);
  assert.equal(excerptOf({ kind: "none" }, file), undefined);
});
