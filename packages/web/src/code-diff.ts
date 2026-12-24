import { defaultCopy } from "@humagen/components/copy";

const words = defaultCopy.editor;
/** Bounded, display-only diffs. These records never authorize or apply a change. */
export interface ReviewLine {
  kind: "context" | "add" | "remove" | "hunk" | "meta";
  text: string;
  oldLine?: number;
  newLine?: number;
}
export interface ReviewFile {
  path: string;
  oldPath: string;
  lines: ReviewLine[];
  additions: number;
  deletions: number;
  binary?: boolean;
  /**
   * The whole of both texts, line by line, when both are known (`compareText`).
   * A patch holds only its hunks, so the lines between them can be counted but
   * not shown.
   */
  source?: { before: string[]; after: string[] };
  /** The lines stop at the render bound, so what follows the last is not known. */
  cut?: boolean;
}
export interface ReviewDiff {
  files: ReviewFile[];
  error?: string;
  truncated?: boolean;
}
const MAX_BYTES = 2 * 1024 * 1024;
const MAX_LINES = 20000;
const MAX_FILES = 200;
const MAX_RENDER_LINES = 4000;
/** Pairs of lines weighed for the longest common run: 16 MB of counts at most. */
const MAX_LINE_CELLS = 4_000_000;
/** Pairs of words weighed for one changed line. */
const MAX_WORD_CELLS = 160_000;
/** Unchanged lines kept on each side of a change; longer runs are folded. */
export const CONTEXT_LINES = 3;

function bounded(text: string): boolean {
  return text.length <= MAX_BYTES && new TextEncoder().encode(text).length <= MAX_BYTES;
}

function headerPath(text: string): string {
  const raw = text.split("\t", 1)[0] ?? "";
  let path = raw;
  if (raw.startsWith('"')) {
    try {
      path = JSON.parse(raw);
    } catch {
      return raw;
    }
  }
  return path.replace(/^[ab]\//, "");
}

/** Parse standard git/unified patches with hunk counts checked before review. */
export function parseUnifiedDiff(patch: string): ReviewDiff {
  if (!bounded(patch)) return { files: [], error: words.patchTooLarge };
  const rows = patch.replace(/\r\n/g, "\n").split("\n");
  if (rows.length > MAX_LINES) return { files: [], error: words.patchTooManyLines };
  const files: ReviewFile[] = [];
  let current: ReviewFile | undefined;
  let oldPath = "";
  let oldLine = 0;
  let newLine = 0;
  let oldLeft = 0;
  let newLeft = 0;
  let inHunk = false;
  let shown = 0;
  let truncated = false;
  const invalid = (): ReviewDiff => ({
    files: [],
    error: words.invalidPatch,
  });
  const push = (line: ReviewLine) => {
    if (shown++ < MAX_RENDER_LINES) current?.lines.push(line);
    else {
      truncated = true;
      if (current) current.cut = true;
    }
  };
  for (let index = 0; index < rows.length; index++) {
    const row = rows[index] ?? "";
    if (inHunk && (oldLeft > 0 || newLeft > 0)) {
      if (row.startsWith("\\ No newline at end of file")) {
        push({ kind: "meta", text: row });
        continue;
      }
      const prefix = row[0];
      if (prefix === " " && oldLeft > 0 && newLeft > 0) {
        push({ kind: "context", text: row.slice(1), oldLine: oldLine++, newLine: newLine++ });
        oldLeft--;
        newLeft--;
      } else if (prefix === "-" && oldLeft > 0) {
        push({ kind: "remove", text: row.slice(1), oldLine: oldLine++ });
        oldLeft--;
        if (current) current.deletions++;
      } else if (prefix === "+" && newLeft > 0) {
        push({ kind: "add", text: row.slice(1), newLine: newLine++ });
        newLeft--;
        if (current) current.additions++;
      } else return invalid();
      continue;
    }
    inHunk = false;
    if (row.startsWith("diff --git ")) {
      current = undefined;
      oldPath = "";
      continue;
    }
    if (row.startsWith("--- ")) {
      oldPath = headerPath(row.slice(4));
      current = undefined;
      continue;
    }
    if (row.startsWith("+++ ")) {
      if (!oldPath || files.length >= MAX_FILES) return invalid();
      const nextPath = headerPath(row.slice(4));
      if (!nextPath) return invalid();
      current = {
        path: nextPath === "/dev/null" ? oldPath : nextPath,
        oldPath,
        lines: [],
        additions: 0,
        deletions: 0,
      };
      files.push(current);
      continue;
    }
    if (row.startsWith("@@")) {
      const match = /^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@(?:.*)$/.exec(row);
      if (!match || !current) return invalid();
      oldLine = Number(match[1]);
      newLine = Number(match[3]);
      oldLeft = match[2] === undefined ? 1 : Number(match[2]);
      newLeft = match[4] === undefined ? 1 : Number(match[4]);
      if (![oldLine, newLine, oldLeft, newLeft].every(Number.isSafeInteger)) return invalid();
      if (oldLeft + newLeft > MAX_LINES * 2) return invalid();
      push({ kind: "hunk", text: row });
      inHunk = true;
      continue;
    }
    if (row.startsWith("Binary files ") || row === "GIT binary patch") {
      if (current) current.binary = true;
      else
        return {
          files: [],
          error: words.binaryPatch,
        };
    }
    if (row.startsWith("\\ No newline at end of file") && current)
      push({ kind: "meta", text: row });
    else if (/^[ +-]/.test(row) && current) return invalid();
  }
  if (oldLeft > 0 || newLeft > 0) return invalid();
  if (!files.length && patch.trim())
    return {
      files: [],
      error: words.noUnifiedDiff,
    };
  return { files, truncated };
}

/**
 * The longest run of items both lists keep, in order, as pairs of their places.
 * Undefined when weighing them would pass `cells`.
 */
function kept(
  left: readonly string[],
  right: readonly string[],
  cells: number,
): [number, number][] | undefined {
  if (left.length * right.length > cells) return undefined;
  const width = right.length + 1;
  const lengths = new Uint32Array((left.length + 1) * width);
  for (let i = left.length - 1; i >= 0; i--)
    for (let j = right.length - 1; j >= 0; j--)
      lengths[i * width + j] =
        left[i] === right[j]
          ? (lengths[(i + 1) * width + j + 1] ?? 0) + 1
          : Math.max(lengths[(i + 1) * width + j] ?? 0, lengths[i * width + j + 1] ?? 0);
  const pairs: [number, number][] = [];
  let i = 0;
  let j = 0;
  while (i < left.length && j < right.length) {
    if (left[i] === right[j]) pairs.push([i++, j++]);
    else if ((lengths[(i + 1) * width + j] ?? 0) >= (lengths[i * width + j + 1] ?? 0)) i++;
    else j++;
  }
  return pairs;
}

/**
 * Compare lines with common ends removed. Middles use LCS up to a bound; larger
 * ones remain one replacement. Memory and work stay bounded for unrelated files.
 */
export function compareText(before: string, after: string, path = "file"): ReviewDiff {
  if (!bounded(before) || !bounded(after)) return { files: [], error: words.comparisonTooLarge };
  if (before === after) return { files: [] };
  const a = before === "" ? [] : before.split("\n");
  const b = after === "" ? [] : after.split("\n");
  if (a.length > MAX_LINES || b.length > MAX_LINES)
    return { files: [], error: words.comparisonTooManyLines };
  let prefix = 0;
  while (prefix < a.length && prefix < b.length && a[prefix] === b[prefix]) prefix++;
  let suffix = 0;
  while (
    suffix < a.length - prefix &&
    suffix < b.length - prefix &&
    a[a.length - suffix - 1] === b[b.length - suffix - 1]
  )
    suffix++;
  const left = a.slice(prefix, a.length - suffix);
  const right = b.slice(prefix, b.length - suffix);
  const lines: ReviewLine[] = [];
  let oldLine = Math.max(0, prefix - 3) + 1;
  let newLine = oldLine;
  const add = (kind: ReviewLine["kind"], text: string) => {
    lines.push({
      kind,
      text,
      ...(kind !== "add" ? { oldLine: oldLine++ } : {}),
      ...(kind !== "remove" ? { newLine: newLine++ } : {}),
    });
  };
  for (const text of a.slice(Math.max(0, prefix - 3), prefix)) add("context", text);
  let i = 0;
  let j = 0;
  // What was removed before what was added, between each two lines both keep.
  for (const [x, y] of [
    ...(kept(left, right, MAX_LINE_CELLS) ?? []),
    [left.length, right.length] as const,
  ]) {
    while (i < x) add("remove", left[i++] ?? "");
    while (j < y) add("add", right[j++] ?? "");
    if (i < left.length && j < right.length) {
      add("context", left[i++] ?? "");
      j++;
    }
  }
  for (const text of a.slice(a.length - suffix, a.length - suffix + Math.min(3, suffix)))
    add("context", text);
  const file: ReviewFile = {
    path,
    oldPath: path,
    lines: lines.slice(0, MAX_RENDER_LINES),
    additions: lines.filter((line) => line.kind === "add").length,
    deletions: lines.filter((line) => line.kind === "remove").length,
    source: { before: a, after: b },
    ...(lines.length > MAX_RENDER_LINES ? { cut: true } : {}),
  };
  return { files: [file], truncated: lines.length > MAX_RENDER_LINES };
}

/** One changed file as a host lists it, such as a pull request's: a path and its hunks. */
export interface PatchFile {
  path: string;
  oldPath?: string;
  /** Absent when the host has none to show: a binary file, or one too large. */
  patch?: string;
}

/** Files listed one by one as one review. A patch that cannot be read costs only its own file. */
export function reviewFiles(list: readonly PatchFile[]): ReviewDiff {
  let truncated = false;
  const files = list.map(({ path, oldPath = path, patch }): ReviewFile => {
    const none = { path, oldPath, lines: [], additions: 0, deletions: 0 };
    if (!patch) return { ...none, binary: true };
    // The names go in as JSON strings, which headerPath reads back exactly.
    const read = parseUnifiedDiff(
      `--- ${JSON.stringify(`a/${oldPath}`)}\n+++ ${JSON.stringify(`b/${path}`)}\n${patch}`,
    );
    if (read.truncated) truncated = true;
    const file = read.files[0];
    return file && !read.error ? { ...file, path, oldPath } : { ...none, binary: true };
  });
  return { files, truncated };
}

/** A run of unchanged lines not shown: how many, and where it starts on each side. */
export interface DiffGap {
  oldLine: number;
  newLine: number;
  count: number;
  /** What the hunk after it is in, as git writes it: a function's first line. */
  heading?: string;
  /** Whether a line is drawn before and after it: which ends it can be opened from. */
  before: boolean;
  after: boolean;
  /** Whether the lines are known, so they can be shown. */
  known: boolean;
}
export type DiffRow = { kind: "line"; line: ReviewLine } | { kind: "gap"; gap: DiffGap };
/** A run of new-side line numbers, both ends included. */
export type LineRange = readonly [from: number, to: number];

/**
 * A file's lines as rows to draw: each change with a few unchanged lines around
 * it, and one row for every longer unchanged run. `shown` are new-side lines to
 * draw as well: what the reader opened, and the lines a note is pinned to.
 */
export function diffRows(file: ReviewFile, shown: readonly LineRange[] = []): DiffRow[] {
  const source = file.source;
  const drawn = source ? nearChanges(file.lines) : file.lines;
  const rows: DiffRow[] = [];
  let oldAt = 0;
  let newAt = 0;
  let heading: string | undefined;
  const skip = (count: number, last = false) => {
    const from = newAt + 1;
    const shift = oldAt - newAt;
    // Hiding one or two lines would take as much room as showing them.
    const small = source !== undefined && count <= 2;
    let start = from;
    const fold = (end: number) => {
      if (end <= start) return;
      rows.push({
        kind: "gap",
        gap: {
          oldLine: start + shift,
          newLine: start,
          count: end - start,
          ...(heading ? { heading } : {}),
          before: rows.length > 0,
          after: !last || end < from + count,
          known: source !== undefined,
        },
      });
    };
    for (let line = from; line < from + count; line++) {
      const text = source?.after[line - 1];
      if (text === undefined || !(small || shown.some(([a, b]) => line >= a && line <= b)))
        continue;
      fold(line);
      start = line + 1;
      rows.push({
        kind: "line",
        line: { kind: "context", text, oldLine: line + shift, newLine: line },
      });
    }
    fold(from + count);
    oldAt += count;
    newAt += count;
  };
  for (const line of drawn) {
    if (line.kind === "hunk") {
      heading = /^@@ .*? @@ ?(.*)$/.exec(line.text)?.[1]?.trim() || undefined;
      continue;
    }
    const hidden =
      line.oldLine !== undefined
        ? line.oldLine - oldAt - 1
        : line.newLine !== undefined
          ? line.newLine - newAt - 1
          : 0;
    if (hidden > 0) skip(hidden);
    heading = undefined;
    rows.push({ kind: "line", line });
    if (line.oldLine !== undefined) oldAt = line.oldLine;
    if (line.newLine !== undefined) newAt = line.newLine;
  }
  if (source && !file.cut && source.after.length > newAt) skip(source.after.length - newAt, true);
  return rows;
}

/** The changed lines and the few unchanged ones around each. */
function nearChanges(lines: readonly ReviewLine[]): ReviewLine[] {
  const keep = new Uint8Array(lines.length);
  for (let i = 0; i < lines.length; i++) {
    if (lines[i]?.kind === "context") continue;
    const to = Math.min(lines.length - 1, i + CONTEXT_LINES);
    for (let j = Math.max(0, i - CONTEXT_LINES); j <= to; j++) keep[j] = 1;
  }
  return lines.filter((_, i) => keep[i]);
}

/** A stretch of a line, from `start` up to `end`, in characters. */
export interface WordMark {
  start: number;
  end: number;
}

/**
 * The words that differ between a line and the one that replaced it, or
 * undefined when so little is kept that the whole line is the change.
 */
export function wordMarks(
  before: string,
  after: string,
): { before: WordMark[]; after: WordMark[] } | undefined {
  const split = (text: string) => text.match(/[\p{L}\p{N}_]+|\s+|[^\p{L}\p{N}_\s]/gu) ?? [];
  const a = split(before);
  const b = split(after);
  const pairs = kept(a, b, MAX_WORD_CELLS);
  if (!pairs) return undefined;
  const size = (text: string) => text.replace(/\s+/g, "").length;
  const same = pairs.reduce((sum, [i]) => sum + size(a[i] ?? ""), 0);
  if (same < 0.4 * Math.max(size(before), size(after))) return undefined;
  const marks = (words: string[], keptAt: Set<number>): WordMark[] => {
    const out: WordMark[] = [];
    let at = 0;
    words.forEach((word, i) => {
      const end = at + word.length;
      if (!keptAt.has(i)) {
        const last = out.at(-1);
        // One character kept between two changes, a space or a dot, reads as one change.
        if (last && at - last.end <= 1) last.end = end;
        else out.push({ start: at, end });
      }
      at = end;
    });
    return out;
  };
  return {
    before: marks(a, new Set(pairs.map(([i]) => i))),
    after: marks(b, new Set(pairs.map(([, j]) => j))),
  };
}

/** The changed words of each line that was replaced by, or replaced, one much like it. */
export function changedWords(lines: readonly ReviewLine[]): Map<ReviewLine, WordMark[]> {
  const out = new Map<ReviewLine, WordMark[]>();
  for (const { left, right } of splitRows(lines)) {
    if (left?.kind !== "remove" || right?.kind !== "add") continue;
    const marks = wordMarks(left.text, right.text);
    if (!marks) continue;
    out.set(left, marks.before);
    out.set(right, marks.after);
  }
  return out;
}

/** One row of a side-by-side diff: the old line, the new line, or a full-width hunk header. */
export interface SplitRow {
  left?: ReviewLine;
  right?: ReviewLine;
  full?: ReviewLine;
}

/**
 * Pairs a unified diff's lines for a side-by-side view: context on both
 * sides, a run of removals beside the additions that follow it, and hunk
 * headers across both.
 */
export function splitRows(lines: readonly ReviewLine[]): SplitRow[] {
  const rows: SplitRow[] = [];
  let removed: ReviewLine[] = [];
  let added: ReviewLine[] = [];
  const flush = () => {
    for (let i = 0; i < Math.max(removed.length, added.length); i++)
      rows.push({ left: removed[i], right: added[i] });
    removed = [];
    added = [];
  };
  for (const line of lines) {
    if (line.kind === "remove") {
      if (added.length) flush();
      removed.push(line);
    } else if (line.kind === "add") added.push(line);
    else {
      flush();
      if (line.kind === "context") rows.push({ left: line, right: line });
      else rows.push({ full: line });
    }
  }
  flush();
  return rows;
}

/**
 * A note pinned to a line of a compared file, such as a review finding that
 * cites `path:line`. Display only.
 */
export interface ReviewPin {
  path: string;
  line: number;
  text: string;
  severity?: "error" | "warning" | "info";
}
