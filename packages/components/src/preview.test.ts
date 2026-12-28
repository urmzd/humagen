import type { Approval } from "@humagen/core";
import { describe, expect, it } from "vitest";
import { approvalPreview, previewFields, shownInBatch } from "./components";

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
const items = (args: Record<string, unknown>) => approvalPreview(call("t", args)).items;

describe("what an approval shows of its call", () => {
  it("keeps a JSON string argument one field, as approvals stored before arguments were objects have it", () => {
    const raw = JSON.stringify(config);
    const old = call("set_workspace_prompt", { config: raw });
    expect(approvalPreview(old).items).toEqual([{ label: "config", value: raw }]);
    expect(previewFields(old)).toEqual([{ label: "config", value: raw }]);
  });

  it("opens an object into fields by path, and reads its long text as text, in the argument's order", () => {
    expect(items({ config })).toEqual([
      { label: "config.platform", value: config.platform },
      // On several lines: a block of the words as written, not an escaped string.
      { label: "config.workspace", value: workspace, block: "text" },
      { label: "config.slack_word_budget", value: "300" },
    ]);
  });

  it("names a warehouse query's arguments as the console does, and no other tool's", () => {
    const args = { connector: "snow", corpus: "sales", sql: "SELECT 1" };
    expect(approvalPreview(call("corpus_query", args)).items).toEqual([
      { label: "Warehouse", value: "snow" },
      { label: "Knowledge base", value: "sales" },
      { label: "Query", value: "SELECT 1" },
    ]);
    expect(items(args).map((i) => i.label)).toEqual(["connector", "corpus", "sql"]);
  });

  it("opens an array of objects into numbered fields", () => {
    const checks = [
      { kind: "contains", value: "Source:" },
      { kind: "not_contains", value: "I think" },
    ];
    expect(items({ suite: "writer", checks })).toEqual([
      { label: "suite", value: "writer" },
      { label: "checks.1.kind", value: "contains" },
      { label: "checks.1.value", value: "Source:" },
      { label: "checks.2.kind", value: "not_contains" },
      { label: "checks.2.value", value: "I think" },
    ]);
  });

  it("shows an edit's long text whole, as a block, before the edit's new text", () => {
    const old = "Refunds are issued within 14 days. ".repeat(6).trim();
    expect(items({ to: "artifact:a1", edits: [{ old, new: "Refunds take 30 days." }] })).toEqual([
      { label: "to", value: "artifact:a1" },
      { label: "edits.1.old", value: old, block: "text" },
      { label: "edits.1.new", value: "Refunds take 30 days." },
    ]);
  });

  it("shows a structure past two levels as pretty JSON, under its path", () => {
    const cases = [
      {
        id: "cites",
        input: "Summarise the policy",
        checks: [{ kind: "contains", value: "Source:" }],
      },
    ];
    const suite = { name: "writer-evidence", target: "agent", cases, pass_rate: 100 };
    expect(items({ suite })).toEqual([
      { label: "suite.name", value: "writer-evidence" },
      { label: "suite.target", value: "agent" },
      { label: "suite.cases.1", value: JSON.stringify(cases[0], null, 2), block: "json" },
      { label: "suite.pass_rate", value: "100" },
    ]);
  });

  it("bounds a long array: past twelve parts it is one block of JSON", () => {
    const edits = Array.from({ length: 7 }, (_, i) => ({ old: `line ${i}`, new: `row ${i}` }));
    expect(items({ edits })).toEqual([
      { label: "edits", value: JSON.stringify(edits, null, 2), block: "json" },
    ]);
  });

  it("writes a list of words as JSON, so a comma inside one word reads apart", () => {
    expect(items({ a: ["a, b", "c"], b: ["a", "b", "c"], n: [1], s: ["1"] })).toEqual([
      { label: "a", value: '["a, b","c"]' },
      { label: "b", value: '["a","b","c"]' },
      { label: "n", value: "[1]" },
      { label: "s", value: '["1"]' },
    ]);
  });

  it("shows a nested null, empty text, list or object rather than leave it out", () => {
    expect(
      items({ edits: [{ old: "Keep this paragraph", new: null }], c: { e: "", l: [], o: {} } }),
    ).toEqual([
      { label: "edits.1.old", value: "Keep this paragraph" },
      { label: "edits.1.new", value: "null" },
      { label: "c.e", value: '""' },
      { label: "c.l", value: "[]" },
      { label: "c.o", value: "{}" },
    ]);
  });

  it("brackets a key a dot would make ambiguous, so no two values share a label", () => {
    expect(items({ "a.b": "top", a: { b: "nested", "c.d": "deep" } })).toEqual([
      { label: '["a.b"]', value: "top" },
      { label: "a.b", value: "nested" },
      { label: 'a["c.d"]', value: "deep" },
    ]);
  });

  it("shows a character that reorders text as its code point", () => {
    expect(items({ c: { cmd: "rm -rf ‮txt.exe" } })).toEqual([
      { label: "c.cmd", value: "rm -rf <U+202E>txt.exe" },
    ]);
  });
});

describe("which calls a batch's list may hold", () => {
  it("holds a call whose fields fit one line, and no call with a block or a long line", () => {
    expect(shownInBatch(call("t", { x: "y" }))).toBe(true);
    expect(shownInBatch(call("set_workspace_prompt", { config }))).toBe(false);
    expect(shownInBatch(call("t", { note: "x".repeat(200) }))).toBe(false);
  });
});
