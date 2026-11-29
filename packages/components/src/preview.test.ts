import type { Approval } from "@humagen/core";
import { describe, expect, it } from "vitest";
import { approvalPreview, previewFields } from "./components";
import { defaultCopy } from "./copy";

const workspace = [
  "Answer in the language the person writes in.",
  "",
  "Lead with the answer, then the evidence. Name the source of every figure.",
].join("\n");
const config = {
  platform: "You are Humagen, a workspace of agents that work with people.",
  workspace,
  slack_word_budget: 300,
};

const call = (tool: string, args: Record<string, unknown>): Approval => ({
  type: "approval",
  id: "q1",
  summary: "Apply these shared instructions after every agent's sampled evals pass?",
  tool,
  args,
  decision: { kind: "pending" },
});

describe("what an approval shows of its call", () => {
  it("keeps a JSON string argument one field, as approvals stored before arguments were objects have it", () => {
    const raw = JSON.stringify(config);
    const old = call("set_workspace_prompt", { config: raw });
    expect(approvalPreview(old)).toEqual({ fields: [{ label: "config", value: raw }], texts: [] });
    expect(previewFields(old)).toEqual([{ label: "config", value: raw }]);
  });

  it("opens an object into fields by path, and reads its long text as text", () => {
    const preview = approvalPreview(call("set_workspace_prompt", { config }));
    expect(preview.fields).toEqual([
      { label: "config.platform", value: config.platform },
      { label: "config.slack_word_budget", value: "300" },
    ]);
    // On several lines: a block of the words as written, not an escaped string.
    expect(preview.texts).toEqual([{ label: "config.workspace", text: workspace }]);
  });

  it("opens an array of objects into numbered fields", () => {
    const checks = [
      { kind: "contains", value: "Source:" },
      { kind: "not_contains", value: "I think" },
    ];
    expect(approvalPreview(call("add_recorded_eval_case", { suite: "writer", checks }))).toEqual({
      fields: [
        { label: "suite", value: "writer" },
        { label: "checks.1.kind", value: "contains" },
        { label: "checks.1.value", value: "Source:" },
        { label: "checks.2.kind", value: "not_contains" },
        { label: "checks.2.value", value: "I think" },
      ],
      texts: [],
    });
  });

  it("shows an edit's long text whole, as a block", () => {
    const old = "Refunds are issued within 14 days. ".repeat(6).trim();
    const preview = approvalPreview(
      call("publish_artifact", {
        to: "artifact:a1",
        edits: [{ old, new: "Refunds take 30 days." }],
      }),
    );
    expect(preview.fields).toEqual([
      { label: "to", value: "artifact:a1" },
      { label: "edits.1.new", value: "Refunds take 30 days." },
    ]);
    expect(preview.texts).toEqual([{ label: "edits.1.old", text: old }]);
  });

  it("shows a structure past two levels as pretty JSON, under its path", () => {
    const cases = [
      {
        id: "cites",
        input: "Summarise the policy",
        checks: [{ kind: "contains", value: "Source:" }],
      },
    ];
    const suite = {
      name: "writer-evidence",
      target: "agent",
      subject: "humagen-writer",
      cases,
      pass_rate: 100,
    };
    const preview = approvalPreview(call("write_eval_suite", { suite }));
    expect(preview.fields).toEqual([
      { label: "suite.name", value: "writer-evidence" },
      { label: "suite.target", value: "agent" },
      { label: "suite.subject", value: "humagen-writer" },
      { label: "suite.pass_rate", value: "100" },
    ]);
    expect(preview.texts).toEqual([
      { label: "suite.cases.1", text: JSON.stringify(cases[0], null, 2), json: true },
    ]);
  });

  it("bounds a long array: past twelve parts it is one block of JSON", () => {
    const edits = Array.from({ length: 7 }, (_, i) => ({ old: `line ${i}`, new: `row ${i}` }));
    expect(approvalPreview(call("publish_artifact", { edits }))).toEqual({
      fields: [],
      texts: [{ label: "edits", text: JSON.stringify(edits, null, 2), json: true }],
    });
  });

  it("joins a short list of words into one field, and says an empty one has none", () => {
    expect(approvalPreview(call("t", { tags: ["a", "b"], edits: [], gone: null })).fields).toEqual([
      { label: "tags", value: "a, b" },
      { label: "edits", value: defaultCopy.approvalNoValue },
    ]);
  });
});
