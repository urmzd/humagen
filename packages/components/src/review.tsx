import {
  ActionId,
  reviewMarkdown as coreReviewMarkdown,
  findingHref,
  findingPlace,
  REVIEW_FORMAT_V2,
  REVIEW_SEVERITIES,
  type ReviewReport,
  type ReviewSeverity,
  type ReviewVerdict,
  readLegacyReview,
  reviewCommit,
  reviewCounts,
  reviewFollowUp,
  reviewPullRequest,
  reviewSource,
  type SubmittedReview,
  severityCounts,
  submittedPullRequest,
  submittedReviewMarkdown,
  type Tone,
} from "@humagen/core";
import { Markdown, Review, type ReviewProps, Summary } from "@humagen/primitives";
import { type Copy, defaultCopy } from "./copy";

const TONE: Record<ReviewSeverity, Tone> = { error: "bad", warning: "warn", info: "info" };

/** The verdict's tone: changes requested blocks, approval is good news, a comment is neither. */
const VERDICT_TONE: Record<ReviewVerdict, Tone> = {
  approve: "ok",
  comment: "neutral",
  request_changes: "bad",
};

/** One line of the counts, in severity order: "1 error, 2 warnings, 0 info". */
export function reviewCountLine(report: ReviewReport, copy: Copy = defaultCopy): string {
  const counts = reviewCounts(report);
  return REVIEW_SEVERITIES.map((s) => copy.reviewReport.count[s](counts[s])).join(", ");
}

/** The review as GitHub Markdown in the console's words (see core `reviewMarkdown`). */
export function reviewMarkdown(report: ReviewReport, copy: Copy = defaultCopy): string {
  return coreReviewMarkdown(report, copy.reviewReport);
}

/** A submitted review as the Markdown its card shows (see core `submittedReviewMarkdown`). */
export function submittedMarkdown(review: SubmittedReview, copy: Copy = defaultCopy): string {
  return submittedReviewMarkdown(review, copy.reviewReport);
}

/** A submitted review's point in one line, for notifications and screen readers. */
export function submittedPoint(review: SubmittedReview, copy: Copy = defaultCopy): string {
  const counts = severityCounts(review.findings);
  const line = REVIEW_SEVERITIES.map((s) => copy.reviewReport.count[s](counts[s])).join(", ");
  return copy.reviewReport.point(line, review.summary);
}

/** The labels every review card takes. */
function reviewLabels(copy: Copy): ReviewProps["labels"] {
  const w = copy.reviewReport;
  return {
    severity: w.severity,
    suggestion: w.suggestion,
    evidence: w.evidence,
    followUpPrompt: w.followUpPrompt,
    noFindings: w.noFindings,
    source: w.source,
  };
}

/**
 * A review an agent submitted with `submit_review`, as a card: the verdict
 * as a status, the summary, the counts, and the findings by severity, each
 * with its place as a link into the pull request's changed files when the
 * review is on one. `pending` is the call still running: the card holds
 * still with what it has.
 */
export function SubmittedReviewCard({
  turnId,
  review,
  pending = false,
  copy = defaultCopy,
}: {
  turnId: string;
  review?: SubmittedReview;
  pending?: boolean;
  copy?: Copy;
}) {
  const w = copy.reviewReport;
  if (pending || !review) {
    return (
      <Review
        title={w.title}
        pending
        pendingLabel={w.preparing}
        {...(review?.summary ? { summary: review.summary } : {})}
        counts={[]}
        groups={[]}
        labels={reviewLabels(copy)}
      />
    );
  }
  const counts = severityCounts(review.findings);
  const pr = submittedPullRequest(review);
  const groups: ReviewProps["groups"] = REVIEW_SEVERITIES.map((severity) => ({
    id: severity,
    label: w.group[severity],
    tone: TONE[severity],
    findings: review.findings
      .filter((f) => f.severity === severity)
      .map((f) => {
        const place = findingPlace(f);
        const url = pr && findingHref(pr, f);
        return {
          title: f.title,
          body: f.body,
          ...(f.suggestion ? { suggestion: f.suggestion } : {}),
          ...(place ? { location: { label: place, ...(url ? { url } : {}) } } : {}),
          ...(f.id
            ? {
                feedback: {
                  up: { id: ActionId.feedback, payload: { turnId, target: "up", findingId: f.id } },
                  down: {
                    id: ActionId.feedback,
                    payload: { turnId, target: "down", findingId: f.id },
                  },
                },
              }
            : {}),
        };
      }),
  }));
  const repo = review.repo ?? pr?.label.split("#")[0];
  return (
    <>
      <Summary text={submittedPoint(review, copy)} />
      <Review
        title={w.title}
        verdict={{ label: w.verdict[review.verdict], tone: VERDICT_TONE[review.verdict] }}
        {...(review.head
          ? {
              commit: {
                label: w.commit(review.head.slice(0, 7)),
                ...(repo ? { url: `https://github.com/${repo}/commit/${review.head}` } : {}),
              },
            }
          : {})}
        {...(pr
          ? {
              pullRequest: { label: pr.label, url: review.url ?? pr.url },
              openReview: {
                label: copy.githubTabs.openReview,
                action: { id: ActionId.openReview, payload: { turnId, target: pr.label } },
              },
            }
          : {})}
        summary={review.summary}
        counts={REVIEW_SEVERITIES.map((s) => ({
          id: s,
          label: w.count[s](counts[s]),
          count: counts[s],
          tone: TONE[s],
        }))}
        groups={groups.filter((g) => g.findings.length > 0)}
        labels={reviewLabels(copy)}
        copyMarkdown={{
          label: w.copyMarkdown,
          done: w.copied,
          text: submittedMarkdown(review, copy),
        }}
      />
    </>
  );
}

/**
 * Legacy: a review answered as JSON (`readLegacyReview`), as a card. `agent` is who wrote it, for follow-ups that
 * tag it; leave `followUp` off where the host cannot put words in a composer,
 * and each finding shows its prompt as words to copy instead.
 */
export function ReviewCard({
  turnId,
  report,
  agent,
  pullRequestHint,
  followUp = true,
  copy = defaultCopy,
}: {
  turnId: string;
  report: ReviewReport;
  agent: string;
  /** The run's source link, which names the pull request when it came from one. */
  pullRequestHint?: string;
  followUp?: boolean;
  copy?: Copy;
}) {
  const w = copy.reviewReport;
  const counts = reviewCounts(report);
  const commit = reviewCommit(report);
  const pr = reviewPullRequest(report, pullRequestHint);
  let index = 0;
  const groups: ReviewProps["groups"] = REVIEW_SEVERITIES.map((severity) => ({
    id: severity,
    label: w.group[severity],
    tone: TONE[severity],
    findings: [] as ReviewProps["groups"][number]["findings"],
  }));
  for (const f of report.findings) {
    const i = index++;
    const text = reviewFollowUp(agent, f.prompt);
    groups[REVIEW_SEVERITIES.indexOf(f.severity)]?.findings.push({
      title: f.title,
      ...(f.found_by ? { foundBy: w.foundBy(f.found_by) } : {}),
      ...(f.location
        ? {
            location: {
              label: `${f.location.path}:${f.location.line}`,
              ...(report.scope && pr
                ? {
                    url: `${pr.url.split("/pull/")[0]}/blob/${report.scope.commit}/${f.location.path.split("/").map(encodeURIComponent).join("/")}#L${f.location.start_line ?? f.location.line}-L${f.location.line}`,
                  }
                : {}),
            },
          }
        : {}),
      ...(f.change !== undefined ? { change: f.change } : {}),
      ...(f.id
        ? {
            feedback: {
              up: { id: ActionId.feedback, payload: { turnId, target: "up", findingId: f.id } },
              down: { id: ActionId.feedback, payload: { turnId, target: "down", findingId: f.id } },
            },
          }
        : {}),
      suggestion: f.suggestion,
      evidence: f.evidence.map((e) => ({
        observation:
          report.format === REVIEW_FORMAT_V2 && !e.step && !e.session
            ? `${e.observation} (${w.unverified})`
            : e.observation,
        source: (({
          label,
          url,
          code,
          action,
        }: NonNullable<
          ReviewProps["groups"][number]["findings"][number]["evidence"]
        >[number]["source"]) => ({
          label,
          ...(url ? { url } : {}),
          ...(code ? { code } : {}),
          ...(action ? { action } : {}),
        }))(
          e.session
            ? {
                label: e.step ? w.openStep : w.openSession,
                url: `/sessions/${encodeURIComponent(e.session)}${e.step ? `?panel=steps&step=${encodeURIComponent(e.step)}` : ""}`,
              }
            : e.step
              ? {
                  label: w.openStep,
                  action: {
                    id: ActionId.openRun,
                    payload: { turnId, target: turnId, option: e.step },
                  },
                }
              : { ...reviewSource(e.source), action: undefined },
        ),
      })),
      prompt: text,
      ...(followUp
        ? {
            followUp: {
              label: w.followUp,
              accessibilityLabel: w.followUpLabel(f.title),
              action: {
                id: ActionId.reviewFollowUp,
                payload: { turnId, target: String(i), text },
              },
            },
          }
        : {}),
    });
  }
  return (
    <>
      <Summary text={w.point(reviewCountLine(report, copy), report.summary)} />
      <Review
        title={report.title ?? w.title}
        {...(commit
          ? {
              commit: {
                label: w.commit(commit.sha.slice(0, 7)),
                ...(commit.url ? { url: commit.url } : {}),
              },
            }
          : {})}
        {...(pr
          ? {
              pullRequest: pr,
              openReview: {
                label: copy.githubTabs.openReview,
                action: { id: ActionId.openReview, payload: { turnId, target: pr.label } },
              },
            }
          : {})}
        summary={report.summary}
        counts={REVIEW_SEVERITIES.map((s) => ({
          id: s,
          label: w.count[s](counts[s]),
          count: counts[s],
          tone: TONE[s],
        }))}
        groups={groups.filter((g) => g.findings.length > 0)}
        labels={{
          severity: w.severity,
          suggestion: w.suggestion,
          evidence: w.evidence,
          followUpPrompt: w.followUpPrompt,
          noFindings: w.noFindings,
          source: w.source,
        }}
        {...(report.comments.length
          ? { comments: { label: w.comments, items: report.comments } }
          : {})}
        {...(report.related.length ? { related: { label: w.related, items: report.related } } : {})}
        copyMarkdown={{ label: w.copyMarkdown, done: w.copied, text: reviewMarkdown(report, copy) }}
      />
    </>
  );
}

/**
 * An agent's answer text, drawn as Markdown. A stored answer in a legacy
 * review format is swapped for its card (and the summary on a still card
 * while one arrives); new runs submit reviews with `submit_review` and
 * answer in prose.
 */
export function AnswerText({
  turnId,
  agent,
  text,
  markdown = text,
  streaming = false,
  pullRequestHint,
  followUp,
  copy = defaultCopy,
}: {
  turnId: string;
  agent: string;
  /** The answer as the agent wrote it, read for a review. */
  text: string;
  /** What to draw when it is not a review, such as the text with citations linked. */
  markdown?: string;
  streaming?: boolean;
  pullRequestHint?: string;
  followUp?: boolean;
  copy?: Copy;
}) {
  const read = readLegacyReview(text, streaming);
  if (read.kind === "review") {
    return (
      <ReviewCard
        turnId={turnId}
        report={read.report}
        agent={agent}
        pullRequestHint={pullRequestHint}
        followUp={followUp}
        copy={copy}
      />
    );
  }
  if (read.kind === "partial") {
    // Still: the review is the agent's work in flight, and the status line says so.
    return (
      <Review
        title={copy.reviewReport.title}
        pending
        pendingLabel={copy.reviewReport.preparing}
        {...(read.summary ? { summary: read.summary } : {})}
        counts={[]}
        groups={[]}
        labels={{
          severity: copy.reviewReport.severity,
          suggestion: copy.reviewReport.suggestion,
          evidence: copy.reviewReport.evidence,
          followUpPrompt: copy.reviewReport.followUpPrompt,
          noFindings: copy.reviewReport.noFindings,
        }}
      />
    );
  }
  return <Markdown text={markdown} streaming={streaming} />;
}
