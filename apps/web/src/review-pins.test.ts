import assert from "node:assert/strict";
import { test } from "node:test";
import type { RunReview } from "../../../packages/client/src/generated/types.ts";
import { legacyReviewPins, pullReview, reviewPins } from "./review-pins.ts";

const record: RunReview = {
  head: "abc1234",
  repo: "acme/app",
  number: 7,
  verdict: "request_changes",
  summary: "One problem.",
  findings: [
    {
      id: "f1",
      severity: "error",
      title: "Greeting ignores whitespace",
      body: "name is used as given",
      path: "src/greeting.ts",
      line: 2,
    },
    { id: "f2", severity: "info", title: "Docs only", body: "No file." },
  ],
  digest: "d",
  at: "2026-12-02T00:00:00Z",
};

/** Legacy: a review answered as JSON, as stored runs keep it. */
const legacy = JSON.stringify({
  format: "humagen.github.review.v1",
  summary: "Old answer.",
  comments: [],
  related: [{ title: "PR", url: "https://github.com/acme/app/pull/7" }],
  findings: [
    {
      severity: "error",
      title: "Greeting ignores whitespace",
      suggestion: "Trim the name.",
      prompt: "Why?",
      evidence: [
        { observation: "name is used as given", source: "src/greeting.ts:2" },
        {
          observation: "pinned",
          source: "https://github.com/acme/app/blob/abc123/src/greeting.test.ts#L1",
        },
        { observation: "ran it", source: "go test ./..." },
      ],
    },
  ],
});

test("a submitted review's findings with a line become diff pins", () => {
  const pins = pullReview([{ review: record }], "acme/app#7")?.pins;
  assert.deepEqual(pins, [
    {
      path: "src/greeting.ts",
      line: 2,
      severity: "error",
      text: "Greeting ignores whitespace: name is used as given",
    },
  ]);
  assert.deepEqual(reviewPins({ verdict: "approve", summary: "Fine.", findings: [] }), []);
});

test("the pull request's latest review is read from the run record, never answer text", () => {
  const runs = [
    { answer: legacy },
    { answer: "I reviewed it.", review: { ...record, summary: "Latest." } },
  ];
  assert.equal(pullReview(runs, "acme/app#7")?.summary, "Latest.");
  assert.equal(pullReview(runs, "acme/app#8"), undefined);
  assert.equal(pullReview(runs, undefined), undefined);
  // A run whose record has a review is not read again from its answer.
  assert.equal(
    pullReview([{ answer: legacy, review: { ...record, number: 9 } }], "acme/app#7"),
    undefined,
  );
});

test("legacy: a stored answer in an old format still pins its cited lines", () => {
  assert.equal(pullReview([{ answer: legacy }], "acme/app#7")?.summary, "Old answer.");
  assert.deepEqual(legacyReviewPins(legacy), [
    {
      path: "src/greeting.ts",
      line: 2,
      severity: "error",
      text: "Greeting ignores whitespace: name is used as given",
    },
    {
      path: "src/greeting.test.ts",
      line: 1,
      severity: "error",
      text: "Greeting ignores whitespace: pinned",
    },
  ]);
  assert.deepEqual(legacyReviewPins('{"format":"other","findings":[]}'), []);
  assert.deepEqual(legacyReviewPins("not json"), []);
});
