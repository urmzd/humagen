// No imports: the console's plain node tests and the screens scripts read
// this file directly, and neither can follow the package's extensionless paths.

/** The part of a step (core `Task`) a review call is read from. */
interface ToolStep {
  tool?: string;
  input?: string;
  output?: string;
  status: string;
}

/**
 * Reviews. An agent submits a review with the `submit_review` tool: its
 * arguments are the review, and the host keeps what it accepted on the run
 * record (`Run.review`). Surfaces draw the call as a card, read by tool name.
 *
 * Before the tool, an agent answered with the review as JSON in its final
 * answer. Stored runs keep those answers, so they are still read, only
 * through `readLegacyReview` and the section below it.
 */

export type ReviewSeverity = "error" | "warning" | "info";

/** Severities in the order a review is read: what blocks first. */
export const REVIEW_SEVERITIES: readonly ReviewSeverity[] = ["error", "warning", "info"];

/** The tool an agent submits a review with. */
export const SUBMIT_REVIEW = "submit_review";

export type ReviewVerdict = "approve" | "comment" | "request_changes";

export const REVIEW_VERDICTS: readonly ReviewVerdict[] = ["approve", "comment", "request_changes"];

/** One finding of a submitted review. `body` says what is wrong and why; `suggestion` what to do. */
export interface SubmittedFinding {
  /** The host's id (`f1` and on), on a review read from the run record. */
  id?: string;
  severity: ReviewSeverity;
  title: string;
  body: string;
  path?: string;
  line?: number;
  side?: "LEFT" | "RIGHT";
  suggestion?: string;
}

/**
 * A review as `submit_review` takes it, with what the host adds once it
 * accepts it: the pull request, the reviewed commit and the posted review's
 * address. `Run.review` has this shape.
 */
export interface SubmittedReview {
  verdict: ReviewVerdict;
  summary: string;
  findings: SubmittedFinding[];
  /** The pull request's repository, `owner/name`. */
  repo?: string;
  number?: number;
  /** The reviewed commit. */
  head?: string;
  /** GitHub's address of the posted review. Absent when it was recorded but not posted. */
  url?: string;
}

const MAX_FINDINGS = 200;

/**
 * A submitted review from the tool's arguments or the run record, or
 * undefined when `value` is not one. A finding without a severity, a title
 * or a body leaves the whole review unread, so nothing is half shown.
 */
export function asSubmittedReview(value: unknown): SubmittedReview | undefined {
  if (typeof value !== "object" || value === null) return undefined;
  const r = value as Record<string, unknown>;
  if (!REVIEW_VERDICTS.includes(r.verdict as ReviewVerdict) || !filled(r.summary)) return undefined;
  if (r.findings !== undefined && r.findings !== null && !Array.isArray(r.findings))
    return undefined;
  const findings: SubmittedFinding[] = [];
  for (const f of ((r.findings ?? []) as unknown[]).slice(0, MAX_FINDINGS)) {
    if (typeof f !== "object" || f === null) return undefined;
    const x = f as Record<string, unknown>;
    if (!REVIEW_SEVERITIES.includes(x.severity as ReviewSeverity)) return undefined;
    if (!filled(x.title) || typeof x.body !== "string") return undefined;
    const line = Number.isInteger(x.line) && Number(x.line) > 0 ? Number(x.line) : undefined;
    findings.push({
      ...(filled(x.id) ? { id: x.id } : {}),
      severity: x.severity as ReviewSeverity,
      title: x.title,
      body: x.body,
      ...(filled(x.path) ? { path: x.path } : {}),
      ...(line ? { line } : {}),
      ...(x.side === "LEFT" || x.side === "RIGHT" ? { side: x.side } : {}),
      ...(filled(x.suggestion) ? { suggestion: x.suggestion } : {}),
    });
  }
  const number = Number.isInteger(r.number) && Number(r.number) > 0 ? Number(r.number) : undefined;
  return {
    verdict: r.verdict as ReviewVerdict,
    summary: r.summary,
    findings,
    ...(filled(r.repo) && /^[^/\s]+\/[^/\s]+$/.test(r.repo) ? { repo: r.repo } : {}),
    ...(number ? { number } : {}),
    ...(filled(r.head) ? { head: r.head } : {}),
    ...(filled(r.url) && safeUrl(r.url) ? { url: r.url } : {}),
  };
}

/**
 * What a `submit_review` call shows. `pending` while the model writes or the
 * host checks it, with the review once its arguments are whole; `submitted`
 * once the host accepted it. A call the host refused, or one whose arguments
 * cannot be read, is not a review card: it stays an ordinary tool row.
 */
export type ReviewCall =
  | { state: "pending"; review?: SubmittedReview }
  | { state: "submitted"; review: SubmittedReview };

export function reviewCall(task: ToolStep): ReviewCall | undefined {
  if (task.tool !== SUBMIT_REVIEW) return undefined;
  // Refused, denied, or failed as `toolFailed` (timeline.ts) reads a result.
  if (task.status === "error" || task.status === "denied") return undefined;
  if (task.status === "complete" && /^action failed:/i.test(task.output ?? "")) return undefined;
  let args: unknown;
  try {
    args = JSON.parse(task.input ?? "");
  } catch {
    args = undefined;
  }
  const review = asSubmittedReview(args);
  if (task.status !== "complete") return { state: "pending", ...(review ? { review } : {}) };
  if (!review) return undefined;
  // The host answers {"review_url": ..., "id": ...}; an empty address means
  // the review was recorded but not posted (a conversation with no pull request).
  let posted: string | undefined;
  try {
    const out = JSON.parse(task.output ?? "") as { review_url?: unknown };
    if (filled(out.review_url) && safeUrl(out.review_url)) posted = out.review_url;
  } catch {
    // A result that is not the host's JSON leaves the review unposted.
  }
  return { state: "submitted", review: posted ? { ...review, url: posted } : review };
}

/** The accepted reviews a turn's steps submitted, in order. */
export function submittedReviews(tasks: readonly ToolStep[]): SubmittedReview[] {
  return tasks.flatMap((t) => {
    const call = reviewCall(t);
    return call?.state === "submitted" ? [call.review] : [];
  });
}

/**
 * The pull request a submitted review is on: from its repository and
 * number, else from the posted review's address. A review recorded with no
 * pull request has none, and its files are not linked.
 */
export function submittedPullRequest(
  review: Pick<SubmittedReview, "repo" | "number" | "url">,
): { label: string; url: string } | undefined {
  if (review.repo && review.number) {
    return {
      label: `${review.repo}#${review.number}`,
      url: `https://github.com/${review.repo}/pull/${review.number}`,
    };
  }
  const u = review.url ? safeUrl(review.url) : null;
  const m = u?.hostname === "github.com" ? PULL.exec(u.pathname) : null;
  return m
    ? {
        label: `${m[1]}/${m[2]}#${m[3]}`,
        url: `https://github.com/${m[1]}/${m[2]}/pull/${m[3]}`,
      }
    : undefined;
}

/** Where a finding is, as people read it: `path:line`, or the path alone. */
export function findingPlace(f: Pick<SubmittedFinding, "path" | "line">): string | undefined {
  if (!f.path) return undefined;
  return f.line ? `${f.path}:${f.line}` : f.path;
}

/**
 * A finding's place in the pull request's changed files: GitHub anchors a
 * file by the SHA-256 of its path, and a line by its side, `L` for the old
 * file and `R` for the new.
 */
export function findingHref(
  pull: { url: string },
  f: Pick<SubmittedFinding, "path" | "line" | "side">,
): string | undefined {
  if (!f.path) return undefined;
  const line = f.line ? `${f.side === "LEFT" ? "L" : "R"}${f.line}` : "";
  return `${pull.url}/files#diff-${sha256Hex(f.path)}${line}`;
}

/** Findings per severity, counted here, never taken from the model. */
export function severityCounts(
  findings: readonly { severity: ReviewSeverity }[],
): Record<ReviewSeverity, number> {
  const counts: Record<ReviewSeverity, number> = { error: 0, warning: 0, info: 0 };
  for (const f of findings) counts[f.severity]++;
  return counts;
}

/** The words `submittedReviewMarkdown` writes: the console's copy, `copy.reviewReport`. */
export interface SubmittedReviewWords {
  verdict: Record<ReviewVerdict, string>;
  count: Record<ReviewSeverity, (n: number) => string>;
  summary: string;
  findings: string;
  suggestion: string;
  noFindings: string;
}

/** A submitted review as the Markdown its card shows, for copying. */
export function submittedReviewMarkdown(review: SubmittedReview, w: SubmittedReviewWords): string {
  const counts = severityCounts(review.findings);
  const pull = submittedPullRequest(review);
  const lines = [
    `**${w.verdict[review.verdict]}** ${REVIEW_SEVERITIES.map((s) => `${ICON[s]} **${w.count[s](counts[s])}**`).join(" ")}`,
    "",
    `## ${w.summary}`,
    "",
    review.summary.trim(),
  ];
  if (review.findings.length === 0) {
    lines.push("", w.noFindings);
    return `${lines.join("\n")}\n`;
  }
  lines.push("", `## ${w.findings}`);
  for (const s of REVIEW_SEVERITIES) {
    for (const f of review.findings.filter((x) => x.severity === s)) {
      lines.push("", `### ${ICON[s]} ${cell(f.title)}`);
      const place = findingPlace(f);
      if (place) {
        const href = pull && findingHref(pull, f);
        lines.push("", href ? `[\`${place}\`](${href})` : `\`${place}\``);
      }
      if (f.body.trim()) lines.push("", f.body.trim());
      if (f.suggestion) lines.push("", `**${w.suggestion}:** ${f.suggestion.trim()}`);
    }
  }
  return `${lines.join("\n")}\n`;
}

/** SHA-256 of a string's UTF-8 bytes, as lowercase hex. Small and synchronous, for diff anchors. */
export function sha256Hex(text: string): string {
  const K = [
    0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
    0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
    0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
    0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
    0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
    0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
    0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
    0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
  ];
  const bytes = new TextEncoder().encode(text);
  const bits = bytes.length * 8;
  const size = Math.ceil((bytes.length + 9) / 64) * 64;
  const data = new Uint8Array(size);
  data.set(bytes);
  data[bytes.length] = 0x80;
  const view = new DataView(data.buffer);
  view.setUint32(size - 8, Math.floor(bits / 0x100000000));
  view.setUint32(size - 4, bits >>> 0);
  const h = [
    0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19,
  ];
  const w = new Uint32Array(64);
  const rot = (x: number, n: number) => (x >>> n) | (x << (32 - n));
  for (let off = 0; off < size; off += 64) {
    for (let i = 0; i < 16; i++) w[i] = view.getUint32(off + i * 4);
    for (let i = 16; i < 64; i++) {
      const a = w[i - 15] as number;
      const b = w[i - 2] as number;
      const s0 = rot(a, 7) ^ rot(a, 18) ^ (a >>> 3);
      const s1 = rot(b, 17) ^ rot(b, 19) ^ (b >>> 10);
      w[i] = ((w[i - 16] as number) + s0 + (w[i - 7] as number) + s1) >>> 0;
    }
    let [a, b, c, d, e, f, g, k] = h as [
      number,
      number,
      number,
      number,
      number,
      number,
      number,
      number,
    ];
    for (let i = 0; i < 64; i++) {
      const t1 =
        (k +
          (rot(e, 6) ^ rot(e, 11) ^ rot(e, 25)) +
          ((e & f) ^ (~e & g)) +
          (K[i] as number) +
          (w[i] as number)) >>>
        0;
      const t2 = ((rot(a, 2) ^ rot(a, 13) ^ rot(a, 22)) + ((a & b) ^ (a & c) ^ (b & c))) >>> 0;
      k = g;
      g = f;
      f = e;
      e = (d + t1) >>> 0;
      d = c;
      c = b;
      b = a;
      a = (t1 + t2) >>> 0;
    }
    const next = [a, b, c, d, e, f, g, k];
    for (let i = 0; i < 8; i++) h[i] = ((h[i] as number) + (next[i] as number)) >>> 0;
  }
  return h.map((x) => x.toString(16).padStart(8, "0")).join("");
}

/*
 * Legacy: reviews answered as JSON text.
 *
 * Agents once answered with the review as JSON (`humagen.github.review.v1`,
 * then `humagen.review.v2`). New runs submit it with `submit_review`; this
 * section reads the answers stored runs kept, and nothing new is written in
 * these formats. The contract and its checks mirror
 * internal/presentation/github/review.go, which turns the same answer into a
 * GitHub comment: a report the formatter would reject is shown as text here.
 */

/** The legacy format ids, the first key of an answered review. */
export const REVIEW_FORMAT = "humagen.github.review.v1";
export const REVIEW_FORMAT_V2 = "humagen.review.v2";

export interface ReviewEvidence {
  step?: string;
  session?: string;
  observation: string;
  /** A commit-pinned permalink, a `file:line`, or an exact command. */
  source: string;
}

export interface ReviewFinding {
  id?: string;
  location?: { path: string; line: number; side?: "LEFT" | "RIGHT"; start_line?: number };
  change?: string;
  severity: ReviewSeverity;
  title: string;
  suggestion: string;
  evidence: ReviewEvidence[];
  /** What the reader can ask the agent next about this finding. */
  prompt: string;
  /** The agent whose session found it: `security-reviewer` or `security-reviewer#a`. */
  found_by?: string;
}

export interface ReviewLink {
  title: string;
  url: string;
}

export interface ReviewReport {
  title?: string;
  verdict?: "approve" | "comment" | "request_changes";
  scope?: { commit: string };
  format: string;
  summary: string;
  comments: string[];
  findings: ReviewFinding[];
  related: ReviewLink[];
}

/**
 * What an answer is. `text` is drawn as Markdown; `partial` is a review still
 * arriving, with its summary once that has arrived whole; `review` is a
 * complete, valid report.
 */
export type ReviewRead =
  | { kind: "text" }
  | { kind: "partial"; summary?: string }
  | { kind: "review"; report: ReviewReport };

/**
 * The answer with surrounding space and one Markdown code fence removed, as
 * models often wrap the report in ```json ... ```. A fence still streaming has
 * no closing line yet. The same rule as ReviewJSON in review.go.
 */
export function reviewJSON(text: string): string {
  const trimmed = text.trim();
  if (!trimmed.startsWith("```")) return trimmed;
  const nl = trimmed.indexOf("\n");
  if (nl === -1 || trimmed.slice(3, nl).includes("`")) return trimmed;
  let body = trimmed.slice(nl + 1).trim();
  if (body.endsWith("```")) body = body.slice(0, -3);
  return body.trim();
}

const HEADER = `{"format":"${REVIEW_FORMAT}"`;
const SUMMARY = /"summary"\s*:\s*"((?:[^"\\]|\\.)*)"/;

const filled = (v: unknown): v is string => typeof v === "string" && v.trim() !== "";

/** The report if `value` is one the GitHub formatter would accept, else null. */
function asReport(value: unknown): ReviewReport | null {
  if (typeof value !== "object" || value === null) return null;
  const r = value as Record<string, unknown>;
  if ((r.format !== REVIEW_FORMAT && r.format !== REVIEW_FORMAT_V2) || !filled(r.summary))
    return null;
  const v2 = r.format === REVIEW_FORMAT_V2;
  if (
    v2 &&
    (!filled(r.title) ||
      r.title.length > 200 ||
      !["approve", "comment", "request_changes"].includes(String(r.verdict)) ||
      typeof r.scope !== "object" ||
      !r.scope ||
      !/^[a-f0-9]{40}$/i.test(String((r.scope as Record<string, unknown>).commit)))
  )
    return null;
  const ids = new Set<string>();
  if (r.findings !== undefined && !Array.isArray(r.findings)) return null;
  const findings: ReviewFinding[] = [];
  if (v2 && Array.isArray(r.findings) && r.findings.length > 100) return null;
  for (const f of (r.findings ?? []) as Record<string, unknown>[]) {
    if (typeof f !== "object" || f === null) return null;
    if (!REVIEW_SEVERITIES.includes(f.severity as ReviewSeverity)) return null;
    if (v2) {
      if (!filled(f.id) || f.id.length > 100 || ids.has(f.id)) return null;
      ids.add(f.id);
    }
    if (!filled(f.title) || !filled(f.suggestion) || !filled(f.prompt)) return null;
    if (!Array.isArray(f.evidence) || f.evidence.length === 0) return null;
    const evidence: ReviewEvidence[] = [];
    for (const e of f.evidence as Record<string, unknown>[]) {
      if (typeof e !== "object" || e === null) return null;
      if (
        !filled(e.observation) ||
        (!filled(e.source) && (!v2 || (!filled(e.step) && !filled(e.session))))
      )
        return null;
      evidence.push({
        observation: e.observation,
        source: filled(e.source) ? e.source : "",
        ...(filled(e.step) ? { step: e.step } : {}),
        ...(filled(e.session) ? { session: e.session } : {}),
      });
    }
    const location = f.location as Record<string, unknown> | undefined;
    const at =
      location &&
      filled(location.path) &&
      Number.isInteger(location.line) &&
      Number(location.line) > 0 &&
      (location.side === undefined || location.side === "LEFT" || location.side === "RIGHT") &&
      (location.start_line === undefined ||
        (Number.isInteger(location.start_line) &&
          Number(location.start_line) > 0 &&
          Number(location.start_line) <= Number(location.line)))
        ? (location as unknown as NonNullable<ReviewFinding["location"]>)
        : undefined;
    findings.push({
      ...(filled(f.id) ? { id: f.id } : {}),
      ...(at ? { location: at } : {}),
      ...(typeof f.change === "string" ? { change: f.change } : {}),
      severity: f.severity as ReviewSeverity,
      title: f.title,
      suggestion: f.suggestion,
      evidence,
      prompt: f.prompt,
      ...(filled(f.found_by) && FOUND_BY.test(f.found_by) ? { found_by: f.found_by } : {}),
    });
  }
  const comments = Array.isArray(r.comments) ? r.comments.filter(filled) : [];
  const related = Array.isArray(r.related)
    ? (r.related as Record<string, unknown>[]).flatMap((l) =>
        l && filled(l.title) && filled(l.url) ? [{ title: l.title, url: l.url }] : [],
      )
    : [];
  return {
    format: String(r.format),
    summary: r.summary,
    comments,
    findings,
    related,
    ...(v2
      ? {
          title: r.title as string,
          verdict: r.verdict as ReviewReport["verdict"],
          scope: r.scope as { commit: string },
        }
      : {}),
  };
}

/**
 * Reads a stored answer in a legacy format as a review. While it streams, an answer that has named the
 * format, or is still on its way to naming it, is `partial`. Once it ends, an
 * answer that does not parse as a valid report is `text`, so nothing an agent
 * wrote is hidden behind a card that cannot show it.
 */
export function readLegacyReview(text: string, streaming = false): ReviewRead {
  const body = reviewJSON(text);
  if (!body.startsWith("{")) return { kind: "text" };
  try {
    const report = asReport(JSON.parse(body));
    if (report) return { kind: "review", report };
    if (!streaming) return { kind: "text" };
  } catch {
    if (!streaming) return { kind: "text" };
  }
  const compact = body.replace(/\s+/g, "");
  const named = body.includes(REVIEW_FORMAT) || body.includes(REVIEW_FORMAT_V2);
  // Before the format id arrives, only a beginning of the header is held back.
  if (
    !named &&
    !HEADER.startsWith(compact) &&
    !`{"format":"${REVIEW_FORMAT_V2}"`.startsWith(compact)
  )
    return { kind: "text" };
  const m = SUMMARY.exec(body);
  if (!m) return { kind: "partial" };
  try {
    return { kind: "partial", summary: JSON.parse(`"${m[1]}"`) as string };
  } catch {
    return { kind: "partial" };
  }
}

/** Findings per severity, counted here, never taken from the model. */
export function reviewCounts(report: ReviewReport): Record<ReviewSeverity, number> {
  return severityCounts(report.findings);
}

/** Lines of a file at a full commit SHA: what a pinned permalink's code is read by. */
export interface ReviewCodeRef {
  /** owner/name */
  repo: string;
  sha: string;
  path: string;
  start: number;
  end: number;
}

/** Where a piece of evidence points: a link with a short label, or text such as a command. */
export interface ReviewSource {
  label: string;
  url?: string;
  /** Pinned to a commit, so it shows the code as it was reviewed. */
  pinned?: boolean;
  /** Set for a permalink to lines at a full commit SHA, whose code can be shown in place. */
  code?: ReviewCodeRef;
}

const BLOB = /^\/([^/]+)\/([^/]+)\/blob\/([^/]+)\/(.+)$/;
const SHA = /^[0-9a-f]{7,40}$/i;
const LINES = /^L(\d+)(?:C\d+)?(?:-L(\d+)(?:C\d+)?)?$/;

function safeUrl(source: string): URL | null {
  try {
    const u = new URL(source.trim());
    if ((u.protocol !== "https:" && u.protocol !== "http:") || !u.host) return null;
    if (u.username || u.password) return null;
    return u;
  } catch {
    return null;
  }
}

/**
 * The label and link for an evidence source. A GitHub file permalink reads as
 * `path:line` (or `path:10-14`); another link as its host and path; anything
 * else, such as a test command, as the text it is, with no link.
 */
export function reviewSource(source: string): ReviewSource {
  const u = safeUrl(source);
  if (!u) return { label: source.trim() };
  const blob = u.hostname === "github.com" ? BLOB.exec(u.pathname) : null;
  if (blob) {
    const path = decodeURIComponent(blob[4] as string);
    const lines = LINES.exec(u.hash.slice(1));
    const at = lines
      ? `:${lines[1]}${lines[2] && lines[2] !== lines[1] ? `-${lines[2]}` : ""}`
      : "";
    const sha = blob[3] as string;
    const code =
      lines && /^[0-9a-f]{40}$/i.test(sha)
        ? {
            repo: `${blob[1]}/${blob[2]}`,
            sha: sha.toLowerCase(),
            path,
            start: Number(lines[1]),
            end: Math.max(Number(lines[1]), Number(lines[2] ?? lines[1])),
          }
        : undefined;
    return {
      label: `${path}${at}`,
      url: u.href,
      pinned: SHA.test(sha),
      ...(code ? { code } : {}),
    };
  }
  const path = u.pathname === "/" ? "" : u.pathname;
  return { label: `${u.host}${path}`, url: u.href };
}

/** The commit a review read, from its pinned evidence or a full SHA in its words. */
export function reviewCommit(report: ReviewReport): { sha: string; url?: string } | undefined {
  if (report.scope) return { sha: report.scope.commit };
  for (const f of report.findings) {
    for (const e of f.evidence) {
      const u = safeUrl(e.source);
      const blob = u?.hostname === "github.com" ? BLOB.exec(u.pathname) : null;
      if (blob && SHA.test(blob[3] as string)) {
        const sha = (blob[3] as string).toLowerCase();
        return { sha, url: `https://github.com/${blob[1]}/${blob[2]}/commit/${sha}` };
      }
    }
  }
  const words = [report.summary, ...report.comments].join("\n");
  const sha = /\b[0-9a-f]{40}\b/i.exec(words)?.[0];
  return sha ? { sha: sha.toLowerCase() } : undefined;
}

const PULL = /^\/([^/]+)\/([^/]+)\/pull\/(\d+)/;

/**
 * The pull request a review is about: the run's own source when it names one,
 * else the first pull request link in the report.
 */
export function reviewPullRequest(
  report: ReviewReport,
  hint?: string,
): { label: string; url: string } | undefined {
  const words = [report.summary, ...report.comments, ...report.related.map((l) => l.url)];
  const candidates = [hint ?? "", ...words.flatMap((w) => w.match(/https?:\/\/\S+/g) ?? [])];
  for (const c of candidates) {
    const u = safeUrl(c.replace(/[).,;]+$/, ""));
    const m = u?.hostname === "github.com" ? PULL.exec(u.pathname) : null;
    if (m) {
      return {
        label: `${m[1]}/${m[2]}#${m[3]}`,
        url: `https://github.com/${m[1]}/${m[2]}/pull/${m[3]}`,
      };
    }
  }
  return undefined;
}

/** The words the composer gets for a finding's follow-up: the agent tagged, then the prompt. */
export function reviewFollowUp(agent: string, prompt: string): string {
  return `@${agent} ${prompt.trim()}`;
}

/** The words `reviewMarkdown` writes: the console's copy, `copy.reviewReport`. */
export interface ReviewMarkdownWords {
  count: Record<ReviewSeverity, (n: number) => string>;
  group: Record<ReviewSeverity, string>;
  summary: string;
  comments: string;
  findings: string;
  suggestion: string;
  evidence: string;
  related: string;
  noFindings: string;
  /** "Found by security-reviewer", under a finding's title. */
  foundBy: (agent: string) => string;
}

const ICON: Record<ReviewSeverity, string> = { error: "🔴", warning: "🟡", info: "🔵" };

/** An agent name with an optional session label, as the server accepts in `found_by`. */
const FOUND_BY = /^[a-z0-9][a-z0-9._-]{0,63}(#[A-Za-z0-9._-]{1,32})?$/;

/** Model text kept inside its table cell or list item: one line, no stray pipes. */
const cell = (s: string) => s.split(/\s+/).filter(Boolean).join(" ").replace(/\|/g, "\\|");

/**
 * The review as GitHub Markdown, in the layout the GitHub sink posts
 * (internal/presentation/github FormatReview): counts, summary, notes, a table
 * of findings and related links. The API does not expose that formatter's
 * output, so this is its client-side equivalent, for copying.
 */
export function reviewMarkdown(report: ReviewReport, w: ReviewMarkdownWords): string {
  const counts = reviewCounts(report);
  const lines = [
    REVIEW_SEVERITIES.map((s) => `${ICON[s]} **${w.count[s](counts[s])}**`).join(" "),
    "",
    `## ${w.summary}`,
    "",
    cell(report.summary),
  ];
  if (report.comments.length > 0) {
    lines.push("", `## ${w.comments}`, "", ...report.comments.map((c) => `- ${cell(c)}`));
  }
  if (report.findings.length > 0) {
    lines.push(
      "",
      `## ${w.findings}`,
      "",
      `| Level | Finding | ${w.suggestion} | ${w.evidence} | Follow-up prompt |`,
      "| :---: | :--- | :--- | :--- | :--- |",
    );
    for (const f of report.findings) {
      const evidence = f.evidence
        .map((e) => {
          const src = reviewSource(e.source);
          const at = src.url ? `[${cell(src.label)}](${src.url})` : `\`${cell(src.label)}\``;
          return `${cell(e.observation)} (${at})`;
        })
        .join("<br><br>");
      lines.push(
        `| ${ICON[f.severity]} ${w.group[f.severity]} | ${cell(f.title)}${f.found_by ? `<br>${cell(w.foundBy(f.found_by))}` : ""} | ${cell(f.suggestion)} | ${evidence} | ${cell(f.prompt)} |`,
      );
    }
  } else {
    lines.push("", w.noFindings);
  }
  if (report.related.length > 0) {
    lines.push(
      "",
      `## ${w.related}`,
      "",
      ...report.related.map((l) => `- ${cell(l.title)}: ${l.url}`),
    );
  }
  return `${lines.join("\n")}\n`;
}
