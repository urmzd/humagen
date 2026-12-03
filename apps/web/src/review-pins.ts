import {
  asSubmittedReview,
  readLegacyReview,
  reviewPullRequest,
  type SubmittedReview,
  submittedPullRequest,
} from "@humagen/core/review";
import type { RunReview } from "../../../packages/client/src/generated/types.ts";
import type { ReviewPin } from "../../../packages/web/src/code-diff.ts";

/** What the pull request pane shows of a review: its point and the lines it pins. */
export interface PullReview {
  summary: string;
  pins: ReviewPin[];
}

/** The lines a submitted review's findings are on, as pins for a diff. */
export function reviewPins(review: SubmittedReview): ReviewPin[] {
  return review.findings.flatMap((f) =>
    f.path && f.line
      ? [
          {
            path: f.path,
            line: f.line,
            severity: f.severity,
            text: [f.title, f.body.trim()].filter(Boolean).join(": "),
          },
        ]
      : [],
  );
}

/**
 * Legacy: the lines a review answered as JSON cites, as pins. Each evidence
 * source of the form `path:line`, or a permalink ending `#L<line>`, is one.
 * Stored runs answered this way before `submit_review`.
 */
export function legacyReviewPins(answer: string): ReviewPin[] {
  const read = readLegacyReview(answer);
  if (read.kind !== "review") return [];
  const pins: ReviewPin[] = [];
  for (const finding of read.report.findings.slice(0, 200)) {
    for (const evidence of finding.evidence) {
      const cited =
        /^([^\s:#]+):(\d+)(?:[-:]\d+)?$/.exec(evidence.source) ??
        /\/blob\/[^/]+\/([^#\s]+)#L(\d+)/.exec(evidence.source);
      if (!cited) continue;
      pins.push({
        path: cited[1] as string,
        line: Number(cited[2]),
        severity: finding.severity,
        text: [finding.title, evidence.observation].filter(Boolean).join(": "),
      });
    }
  }
  return pins;
}

/**
 * The latest review of a pull request (`owner/name#12`) among a
 * conversation's runs: the review a run submitted, kept on its record; a
 * stored run that answered in a legacy format is read from its answer.
 */
export function pullReview(
  runs: readonly { answer?: string; review?: RunReview }[],
  ref?: string,
): PullReview | undefined {
  if (!ref) return undefined;
  for (let i = runs.length - 1; i >= 0; i--) {
    const run = runs[i];
    const review = run?.review ? asSubmittedReview(run.review) : undefined;
    if (review) {
      if (submittedPullRequest(review)?.label === ref)
        return { summary: review.summary, pins: reviewPins(review) };
      continue;
    }
    const read = readLegacyReview(run?.answer ?? "");
    if (read.kind === "review" && reviewPullRequest(read.report)?.label === ref)
      return { summary: read.report.summary, pins: legacyReviewPins(run?.answer ?? "") };
  }
  return undefined;
}
