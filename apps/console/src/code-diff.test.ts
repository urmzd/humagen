import assert from "node:assert/strict";
import { test } from "node:test";
import {
  changedWords,
  compareText,
  type DiffRow,
  diffRows,
  parseUnifiedDiff,
  reviewFiles,
  splitRows,
  wordMarks,
} from "../../../packages/web/src/code-diff.ts";

test("unified review keeps file identity and exact old/new line coordinates", () => {
  const result = parseUnifiedDiff(
    "diff --git a/src/a.ts b/src/a.ts\n--- a/src/a.ts\n+++ b/src/a.ts\n@@ -10,2 +10,3 @@ handler\n before\n-old\n+new\n+extra\ndiff --git a/new.md b/new.md\n--- /dev/null\n+++ b/new.md\n@@ -0,0 +1 @@\n+# New\n",
  );
  assert.equal(result.error, undefined);
  assert.deepEqual(
    result.files.map(({ path, additions, deletions }) => ({ path, additions, deletions })),
    [
      { path: "src/a.ts", additions: 2, deletions: 1 },
      { path: "new.md", additions: 1, deletions: 0 },
    ],
  );
  assert.deepEqual(result.files[0]?.lines.slice(1), [
    { kind: "context", text: "before", oldLine: 10, newLine: 10 },
    { kind: "remove", text: "old", oldLine: 11 },
    { kind: "add", text: "new", newLine: 11 },
    { kind: "add", text: "extra", newLine: 12 },
  ]);
});

test("malformed, incomplete, and unbounded patches cannot become reviewable changes", () => {
  for (const patch of [
    "@@ -1 +1 @@\n-a\n+b",
    "--- a/a\n+++ b/a\n@@ -1,2 +1 @@\n-a\n+b",
    "--- a/a\n+++ b/a\n@@ -1 +1 @@\n-a\n+b\n+unaccounted",
    "not a diff",
    "x".repeat(2 * 1024 * 1024 + 1),
  ]) {
    const result = parseUnifiedDiff(patch);
    assert.ok(result.error);
    assert.deepEqual(result.files, []);
  }
});

test("deleted files and no-newline markers preserve the old side", () => {
  const result = parseUnifiedDiff(
    "--- a/old.txt\n+++ /dev/null\n@@ -1 +0,0 @@\n-old\n\\ No newline at end of file\n",
  );
  assert.equal(result.error, undefined);
  assert.equal(result.files[0]?.path, "old.txt");
  assert.deepEqual(result.files[0]?.lines[1], { kind: "remove", text: "old", oldLine: 1 });
  assert.equal(result.files[0]?.lines[2]?.kind, "meta");
});

test("draft comparison retains unchanged context and exact insertion coordinates", () => {
  const result = compareText(
    "first\nkeep\nold\nlast",
    "first\nkeep\nnew\nextra\nlast",
    "src/app.ts",
  );
  assert.equal(result.files[0]?.path, "src/app.ts");
  assert.deepEqual(result.files[0]?.lines, [
    { kind: "context", text: "first", oldLine: 1, newLine: 1 },
    { kind: "context", text: "keep", oldLine: 2, newLine: 2 },
    { kind: "remove", text: "old", oldLine: 3 },
    { kind: "add", text: "new", newLine: 3 },
    { kind: "add", text: "extra", newLine: 4 },
    { kind: "context", text: "last", oldLine: 4, newLine: 5 },
  ]);
  assert.deepEqual(compareText("same", "same"), { files: [] });
});

test("large unrelated files have bounded work and a declared render limit", () => {
  const before = Array.from({ length: 10000 }, (_, index) => `before ${index}`).join("\n");
  const after = Array.from({ length: 10000 }, (_, index) => `after ${index}`).join("\n");
  const result = compareText(before, after);
  assert.equal(result.truncated, true);
  assert.equal(result.files[0]?.lines.length, 4000);
  assert.equal(result.files[0]?.additions, 10000);
  assert.equal(result.files[0]?.deletions, 10000);
});

test("a side-by-side diff pairs removals with the additions after them", () => {
  const diff = compareText("a\nb\nc\n", "a\nB\nc\nd\n", "f.txt");
  const rows = splitRows(diff.files[0]?.lines ?? []);
  const changed = rows.find((row) => row.left?.kind === "remove");
  assert.equal(changed?.left?.text, "b");
  assert.equal(changed?.right?.text, "B");
  const tail = rows.find((row) => row.right?.text === "d");
  assert.equal(tail?.left, undefined);
  assert.ok(rows.some((row) => row.left?.kind === "context" && row.left === row.right));
});

const shape = (rows: DiffRow[]) =>
  rows.map((row) =>
    row.kind === "gap"
      ? `gap ${row.gap.newLine}+${row.gap.count}`
      : `${row.line.kind} ${row.line.oldLine ?? ""}:${row.line.newLine ?? ""}`,
  );

test("unchanged runs fold where the whole text is known, and open from either end", () => {
  const before = Array.from({ length: 40 }, (_, i) => `line ${i + 1}`);
  const after = [...before];
  after[19] = "line twenty";
  const file = compareText(before.join("\n"), after.join("\n"), "a.txt").files[0];
  assert.ok(file);
  const folded = diffRows(file);
  assert.deepEqual(shape(folded), [
    "gap 1+16",
    "context 17:17",
    "context 18:18",
    "context 19:19",
    "remove 20:",
    "add :20",
    "context 21:21",
    "context 22:22",
    "context 23:23",
    "gap 24+17",
  ]);
  const [head, tail] = folded.flatMap((row) => (row.kind === "gap" ? [row.gap] : []));
  // The first run has nothing before it to open from, and the last nothing after it.
  assert.deepEqual([head?.before, head?.after, head?.known], [false, true, true]);
  assert.deepEqual([tail?.before, tail?.after], [true, false]);
  // Ten more above the change: the rest stays folded, and the text is the file's own.
  const opened = diffRows(file, [[7, 16]]);
  assert.equal(shape(opened)[0], "gap 1+6");
  assert.deepEqual(opened[1], {
    kind: "line",
    line: { kind: "context", text: "line 7", oldLine: 7, newLine: 7 },
  });
  assert.equal(diffRows(file, [[1, 40]]).filter((row) => row.kind === "gap").length, 0);
});

test("lines after a change of length keep both sides' numbers when they are opened", () => {
  const before = Array.from({ length: 20 }, (_, i) => `line ${i + 1}`);
  const file = compareText(before.join("\n"), ["new", ...before].join("\n"), "a.txt").files[0];
  assert.ok(file);
  const last = diffRows(file, [[21, 21]]).at(-1);
  assert.deepEqual(last, {
    kind: "line",
    line: { kind: "context", text: "line 20", oldLine: 20, newLine: 21 },
  });
});

test("the lines between a patch's hunks are counted, named and never invented", () => {
  const file = parseUnifiedDiff(
    "--- a/a.go\n+++ b/a.go\n@@ -5 +5 @@\n-a\n+b\n@@ -40 +40 @@ func Close() error {\n-c\n+d\n",
  ).files[0];
  assert.ok(file);
  const gaps = diffRows(file, [[1, 100]]).flatMap((row) => (row.kind === "gap" ? [row.gap] : []));
  assert.deepEqual(
    gaps.map(({ newLine, count, heading, known }) => ({ newLine, count, heading, known })),
    [
      { newLine: 1, count: 4, heading: undefined, known: false },
      { newLine: 6, count: 34, heading: "func Close() error {", known: false },
    ],
  );
});

test("the words that changed in a line are marked, and a line replaced whole is not", () => {
  const cut = (text: string, marks: { start: number; end: number }[] | undefined) =>
    marks?.map(({ start, end }) => text.slice(start, end));
  const was = '  return "Hello, " + name;';
  const now = '  return "Welcome, " + name.trim();';
  const marks = wordMarks(was, now);
  assert.deepEqual(cut(was, marks?.before), ["Hello"]);
  assert.deepEqual(cut(now, marks?.after), ["Welcome", ".trim()"]);
  assert.equal(wordMarks("const a = 1;", "// nothing like it"), undefined);
  const lines = compareText("keep\nold name\n", "keep\nnew name\n", "a").files[0]?.lines ?? [];
  const by = changedWords(lines);
  assert.deepEqual(
    lines.map((line) => cut(line.text, by.get(line))),
    [undefined, ["old"], ["new"], undefined],
  );
});

test("two far edits in a long file are two changes, not the whole file replaced", () => {
  const before = Array.from({ length: 1500 }, (_, i) => `line ${i}`);
  const after = [...before];
  after[3] = "first";
  after[1490] = "second";
  const file = compareText(before.join("\n"), after.join("\n"), "a.txt").files[0];
  assert.deepEqual([file?.additions, file?.deletions], [2, 2]);
});

test("files listed one by one are one review, and one that cannot be read costs only itself", () => {
  const diff = reviewFiles([
    { path: 'a "quoted" name.go', patch: "@@ -1 +1 @@\n-old\n+new" },
    { path: "logo.png" },
    { path: "broken.go", patch: "@@ -1,9 +1 @@\n-old" },
    { path: "moved.go", oldPath: "was.go", patch: "@@ -1 +1,2 @@\n one\n+two" },
  ]);
  assert.deepEqual(
    diff.files.map(({ path, oldPath, additions, deletions, binary }) => [
      path,
      oldPath,
      additions,
      deletions,
      !!binary,
    ]),
    [
      ['a "quoted" name.go', 'a "quoted" name.go', 1, 1, false],
      ["logo.png", "logo.png", 0, 0, true],
      ["broken.go", "broken.go", 0, 0, true],
      ["moved.go", "was.go", 1, 0, false],
    ],
  );
});
