import { describe, expect, it } from "vitest";
import {
  legacyReviewReportJSON,
  reviewToolPendingTurn,
  reviewToolRefusedTurn,
  reviewToolTurn,
  submitReviewArgs,
} from "./fixtures";
import {
  asSubmittedReview,
  findingHref,
  REVIEW_FORMAT,
  readLegacyReview,
  reviewCall,
  reviewCommit,
  reviewCounts,
  reviewFollowUp,
  reviewJSON,
  reviewMarkdown,
  reviewPullRequest,
  reviewSource,
  sha256Hex,
  submittedPullRequest,
  submittedReviewMarkdown,
  submittedReviews,
} from "./review";
import type { Task } from "./types";

const SHA = "316c56f81540c3eaca02184173df322a48aebdd9";

describe("reviewJSON", () => {
  it.each([
    { name: "plain", text: '  {"a":1}  ', want: '{"a":1}' },
    { name: "json fence", text: '```json\n{"a":1}\n```', want: '{"a":1}' },
    { name: "bare fence", text: '```\n{"a":1}\n```\n', want: '{"a":1}' },
    { name: "fence still streaming", text: '```json\n{"a":', want: '{"a":' },
    { name: "inline backticks stay", text: "```a`b\n{}\n```", want: "```a`b\n{}\n```" },
  ])("$name", ({ text, want }) => {
    expect(reviewJSON(text)).toBe(want);
  });
});

describe("readLegacyReview", () => {
  it("reads an unfenced report", () => {
    const read = readLegacyReview(legacyReviewReportJSON);
    expect(read.kind).toBe("review");
    if (read.kind !== "review") return;
    expect(read.report.findings.map((f) => f.severity)).toEqual(["error", "warning", "info"]);
    expect(read.report.related).toHaveLength(1);
  });

  it("reads a fenced report", () => {
    expect(readLegacyReview(`\`\`\`json\n${legacyReviewReportJSON}\n\`\`\``).kind).toBe("review");
  });

  it("reads a report with no findings, comments or related links", () => {
    const read = readLegacyReview(JSON.stringify({ format: REVIEW_FORMAT, summary: "Docs only." }));
    expect(read).toEqual({
      kind: "review",
      report: {
        format: REVIEW_FORMAT,
        summary: "Docs only.",
        comments: [],
        findings: [],
        related: [],
      },
    });
  });

  it.each([
    { name: "prose", text: "The PR looks good." },
    { name: "other JSON", text: '{"answer": 42}' },
    { name: "wrong format", text: JSON.stringify({ format: "other.v1", summary: "x" }) },
    { name: "no summary", text: JSON.stringify({ format: REVIEW_FORMAT, summary: " " }) },
    {
      name: "invalid severity",
      text: legacyReviewReportJSON.replace('"severity": "error"', '"severity": "critical"'),
    },
    {
      name: "a finding without evidence",
      text: JSON.stringify({
        format: REVIEW_FORMAT,
        summary: "x",
        findings: [{ severity: "info", title: "t", suggestion: "s", prompt: "p", evidence: [] }],
      }),
    },
    { name: "cut off", text: legacyReviewReportJSON.slice(0, 200) },
  ])("is text once ended: $name", ({ text }) => {
    expect(readLegacyReview(text).kind).toBe("text");
  });

  it("holds a review back while it streams, with its summary once whole", () => {
    expect(readLegacyReview("{", true)).toEqual({ kind: "partial" });
    expect(readLegacyReview('{"form', true)).toEqual({ kind: "partial" });
    expect(readLegacyReview('```json\n{\n  "format": "humagen.gi', true)).toEqual({
      kind: "partial",
    });
    const head = `{"format":"${REVIEW_FORMAT}","summary":"Adds a \\"lease\\" loop`;
    expect(readLegacyReview(head, true)).toEqual({ kind: "partial" });
    expect(readLegacyReview(`${head}.", "comm`, true)).toEqual({
      kind: "partial",
      summary: 'Adds a "lease" loop.',
    });
  });

  it("lets other answers stream as text", () => {
    expect(readLegacyReview('{"answer": 4', true).kind).toBe("text");
    expect(readLegacyReview("Looking at the diff", true).kind).toBe("text");
    expect(readLegacyReview("```go\nfunc main() {}", true).kind).toBe("text");
  });

  it("holds an invalid report that names the format until it ends, then shows it as text", () => {
    const invalid = legacyReviewReportJSON.replace('"severity": "info"', '"severity": "nit"');
    expect(readLegacyReview(invalid, true).kind).toBe("partial");
    expect(readLegacyReview(invalid, false).kind).toBe("text");
  });
});

describe("derived from the report", () => {
  const read = readLegacyReview(legacyReviewReportJSON);
  if (read.kind !== "review") throw new Error("fixture is not a review");
  const report = read.report;

  it("counts findings by severity itself", () => {
    expect(reviewCounts(report)).toEqual({ error: 1, warning: 1, info: 1 });
  });

  it("finds the reviewed commit in pinned evidence", () => {
    expect(reviewCommit(report)).toEqual({
      sha: SHA,
      url: `https://github.com/urmzd/humagen/commit/${SHA}`,
    });
  });

  it("falls back to a full SHA in the summary", () => {
    expect(reviewCommit({ ...report, findings: [] })).toEqual({ sha: SHA });
    expect(reviewCommit({ ...report, findings: [], summary: "no sha" })).toBeUndefined();
  });

  it("finds the pull request from the run's source, then the report", () => {
    expect(reviewPullRequest(report)).toBeUndefined();
    expect(reviewPullRequest(report, "https://github.com/urmzd/humagen/pull/212/files")).toEqual({
      label: "urmzd/humagen#212",
      url: "https://github.com/urmzd/humagen/pull/212",
    });
    const mentioned = { ...report, comments: ["See https://github.com/a/b/pull/7."] };
    expect(reviewPullRequest(mentioned)?.label).toBe("a/b#7");
  });

  it("tags the agent ahead of the prompt", () => {
    expect(reviewFollowUp("github-agent", " Why? ")).toBe("@github-agent Why?");
  });
});

describe("reviewSource", () => {
  it.each([
    {
      name: "pinned permalink to a line",
      source: `https://github.com/o/r/blob/${SHA}/internal/app/slack.go#L298`,
      want: {
        label: "internal/app/slack.go:298",
        pinned: true,
        code: { repo: "o/r", sha: SHA, path: "internal/app/slack.go", start: 298, end: 298 },
      },
    },
    {
      name: "pinned permalink to a range",
      source: `https://github.com/o/r/blob/${SHA}/a/b.ts#L10-L14`,
      want: {
        label: "a/b.ts:10-14",
        pinned: true,
        code: { repo: "o/r", sha: SHA, path: "a/b.ts", start: 10, end: 14 },
      },
    },
    {
      name: "short sha: pinned, but its code is not read",
      source: "https://github.com/o/r/blob/316c56f/a.go#L3",
      want: { label: "a.go:3", pinned: true },
    },
    {
      name: "a whole file: no lines to show",
      source: `https://github.com/o/r/blob/${SHA}/a.go`,
      want: { label: "a.go", pinned: true },
    },
    {
      name: "branch link",
      source: "https://github.com/o/r/blob/main/README.md",
      want: { label: "README.md", pinned: false },
    },
    {
      name: "other link",
      source: "https://www.postgresql.org/docs/current/",
      want: { label: "www.postgresql.org/docs/current/" },
    },
  ])("$name", ({ source, want }) => {
    expect(reviewSource(source)).toEqual({ ...want, url: new URL(source).href });
  });

  it.each([
    { name: "a command", source: "go test -race ./...", label: "go test -race ./..." },
    { name: "file:line", source: "pkg/a.go:12", label: "pkg/a.go:12" },
    {
      name: "credentials",
      source: "https://u:p@github.com/o/r",
      label: "https://u:p@github.com/o/r",
    },
    { name: "a script link", source: "javascript:alert(1)", label: "javascript:alert(1)" },
  ])("is text with no link: $name", ({ source, label }) => {
    expect(reviewSource(source)).toEqual({ label });
  });
});

it("reads v2 provenance and preserves a pinned commit, location and empty replacement", () => {
  const text = JSON.stringify({
    format: "humagen.review.v2",
    title: "Fix boundary",
    verdict: "comment",
    scope: { commit: "a".repeat(40) },
    summary: "One issue",
    findings: [
      {
        id: "boundary",
        severity: "error",
        title: "Boundary",
        suggestion: "Remove the line",
        prompt: "Recheck",
        location: { path: "a.ts", line: 4 },
        change: "",
        evidence: [{ observation: "Test fails", step: "test-1", session: "s_child" }],
      },
    ],
  });
  const result = readLegacyReview(text);
  expect(result.kind).toBe("review");
  if (result.kind !== "review") return;
  expect(result.report.scope?.commit).toBe("a".repeat(40));
  expect(result.report.findings[0]?.change).toBe("");
  expect(result.report.findings[0]?.evidence[0]?.session).toBe("s_child");
  expect(readLegacyReview(text.replace("a".repeat(40), "main")).kind).toBe("text");
});

it("keeps who found a finding, and drops a name the server would refuse", () => {
  const report = (foundBy: string) =>
    JSON.stringify({
      format: "humagen.review.v2",
      title: "Auth",
      verdict: "request_changes",
      scope: { commit: "a".repeat(40) },
      summary: "One issue",
      findings: [
        {
          id: "token",
          severity: "error",
          title: "Token logged",
          suggestion: "Redact it",
          prompt: "Recheck",
          found_by: foundBy,
          evidence: [{ observation: "Logged in plain text", step: "read-1" }],
        },
      ],
    });
  const read = readLegacyReview(report("security-reviewer#a"));
  expect(read.kind).toBe("review");
  if (read.kind !== "review") return;
  expect(read.report.findings[0]?.found_by).toBe("security-reviewer#a");
  const words = {
    count: {
      error: (n: number) => `${n} errors`,
      warning: (n: number) => `${n} warnings`,
      info: (n: number) => `${n} info`,
    },
    group: { error: "Errors", warning: "Warnings", info: "Info" },
    summary: "Summary",
    comments: "Notes",
    findings: "Findings",
    suggestion: "Suggestion",
    evidence: "Evidence",
    related: "Related",
    noFindings: "None",
    foundBy: (agent: string) => `Found by ${agent}`,
  };
  expect(reviewMarkdown(read.report, words)).toContain(
    "Token logged<br>Found by security-reviewer#a",
  );
  const odd = readLegacyReview(report("@everyone"));
  expect(odd.kind).toBe("review");
  if (odd.kind !== "review") return;
  expect(odd.report.findings[0]?.found_by).toBeUndefined();
});

describe("submit_review", () => {
  const words = {
    verdict: { approve: "Approved", comment: "Commented", request_changes: "Changes requested" },
    count: {
      error: (n: number) => `${n} error${n === 1 ? "" : "s"}`,
      warning: (n: number) => `${n} warning${n === 1 ? "" : "s"}`,
      info: (n: number) => `${n} info`,
    },
    summary: "Summary",
    findings: "Findings",
    suggestion: "Suggestion",
    noFindings: "No findings.",
  };

  it("reads the tool's arguments, and refuses a finding without a body", () => {
    const review = asSubmittedReview(submitReviewArgs);
    expect(review?.verdict).toBe("request_changes");
    expect(review?.findings.map((f) => f.severity)).toEqual(["error", "warning", "info"]);
    expect(review?.findings[0]).toMatchObject({ path: "internal/app/slack.go", line: 298 });
    expect(asSubmittedReview({ ...submitReviewArgs, verdict: "lgtm" })).toBeUndefined();
    expect(
      asSubmittedReview({ ...submitReviewArgs, findings: [{ severity: "error", title: "x" }] }),
    ).toBeUndefined();
  });

  it("reads the run record's review, with its pull request and finding ids", () => {
    const review = asSubmittedReview({
      head: "316c56f",
      repo: "urmzd/humagen",
      number: 212,
      verdict: "comment",
      summary: "Fine.",
      findings: [{ id: "f1", severity: "info", title: "Note", body: "Why." }],
      digest: "d",
      at: "2026-12-02T00:00:00Z",
    });
    expect(review).toMatchObject({ repo: "urmzd/humagen", number: 212, head: "316c56f" });
    expect(review?.findings[0]?.id).toBe("f1");
    expect(review && submittedPullRequest(review)?.label).toBe("urmzd/humagen#212");
  });

  it("is a card once accepted, pending while it runs, and an ordinary step when refused", () => {
    const step = (tasks: Task[], i: number): Task => {
      const t = tasks[i];
      if (!t) throw new Error(`no step ${i}`);
      return t;
    };
    expect(reviewCall(step(reviewToolTurn.tasks, 0))).toBeUndefined();
    const call = reviewCall(step(reviewToolTurn.tasks, 1));
    expect(call?.state).toBe("submitted");
    expect(call?.review?.url).toBe(
      "https://github.com/urmzd/humagen/pull/212#pullrequestreview-4100",
    );
    expect(reviewCall(step(reviewToolPendingTurn.tasks, 1))?.state).toBe("pending");
    expect(reviewCall(step(reviewToolRefusedTurn.tasks, 0))).toBeUndefined();
    expect(submittedReviews(reviewToolRefusedTurn.tasks)).toHaveLength(1);
  });

  it("is recorded but not posted when the host answers an empty address", () => {
    const submit = reviewToolTurn.tasks[1];
    if (!submit) throw new Error("no submit_review step");
    const call = reviewCall({ ...submit, output: '{"review_url":"","id":0}' });
    expect(call?.state).toBe("submitted");
    expect(call?.review?.url).toBeUndefined();
    expect(call?.review && submittedPullRequest(call.review)).toBeUndefined();
  });

  it("links a finding to its line in the pull request's files", () => {
    expect(sha256Hex("abc")).toBe(
      "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
    );
    expect(sha256Hex("")).toBe("e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855");
    const pull = { url: "https://github.com/urmzd/humagen/pull/212" };
    expect(findingHref(pull, { path: "abc", line: 3 })).toBe(
      `${pull.url}/files#diff-${sha256Hex("abc")}R3`,
    );
    expect(findingHref(pull, { path: "abc", line: 3, side: "LEFT" })).toMatch(/L3$/);
    expect(findingHref(pull, {})).toBeUndefined();
  });

  it("copies as the Markdown its card shows", () => {
    const review = asSubmittedReview(submitReviewArgs);
    if (!review) throw new Error("no review");
    const md = submittedReviewMarkdown(
      { ...review, url: "https://github.com/urmzd/humagen/pull/212#pullrequestreview-1" },
      words,
    );
    expect(md).toMatch(/^\*\*Changes requested\*\* 🔴 \*\*1 error\*\*/);
    expect(md).toContain("### 🔴 Lease is released before the socket closes");
    expect(md).toContain(
      `[\`internal/app/slack.go:298\`](https://github.com/urmzd/humagen/pull/212/files#diff-${sha256Hex("internal/app/slack.go")}R298)`,
    );
    expect(md).toContain("**Suggestion:** Make the gap a spec field");
    expect(md.indexOf("Lease is released")).toBeLessThan(md.indexOf("Refresh gap"));
    expect(submittedReviewMarkdown({ ...review, findings: [] }, words)).toContain("No findings.");
  });
});
