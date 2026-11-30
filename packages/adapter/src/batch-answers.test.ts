import assert from "node:assert/strict";
import { test } from "node:test";
import { defaultCopy } from "@humagen/components/copy";
import { ActionId, type UiAction } from "@humagen/core";
import type { Approval } from "@humagen/core";
import { answerOfAction, batchOfAction, batchPath, batchReport, interruptOf } from "./question.ts";

const words = defaultCopy.batchAnswers;
const click = (id: UiAction["id"], extra: Partial<UiAction["payload"]> = {}): UiAction => ({
  id,
  payload: { turnId: "r1", target: "batch:r1", ...extra },
});

test("a batch answers exactly the calls its action carries, never every call that waits", () => {
  assert.deepEqual(batchOfAction(click(ActionId.approveAll, { selection: ["q-a", "q-b"] })), {
    run: "r1",
    body: { action: "approve", questions: ["q-a", "q-b"] },
  });
  assert.deepEqual(batchOfAction(click(ActionId.approveSelected, { selection: ["q-b"] })), {
    run: "r1",
    body: { action: "approve", questions: ["q-b"] },
  });
  assert.deepEqual(batchOfAction(click(ActionId.denyAll, { selection: ["q-a", "q-a", ""] })), {
    run: "r1",
    body: { action: "deny", questions: ["q-a"] },
  });
  // The batch's Decline denies what is ticked.
  assert.deepEqual(batchOfAction(click(ActionId.deny, { selection: ["q-a"] })), {
    run: "r1",
    body: { action: "deny", questions: ["q-a"] },
  });
  // Nothing carried, nothing answered: an old Approve All with no list included.
  assert.deepEqual(batchOfAction(click(ActionId.approveAll)), { run: "r1", body: { action: "approve", questions: [] } });
  assert.deepEqual(batchOfAction(click(ActionId.approveSelected, { selection: [] })), {
    run: "r1",
    body: { action: "approve", questions: [] },
  });
  // A single card's actions are not a batch, and a batch is never sent as one question.
  assert.equal(batchOfAction({ id: ActionId.approve, payload: { turnId: "r1", target: "q-a" } }), null);
  assert.equal(batchOfAction({ id: ActionId.deny, payload: { turnId: "r1", target: "q-a" } }), null);
  assert.equal(answerOfAction(click(ActionId.deny, { selection: ["q-a"] })), null);
  assert.equal(batchPath({ run: "r 1", body: { action: "approve", questions: ["q"] } }), "/api/runs/r%201/answers");
});

const write = (id: string, path: string) => ({
  id,
  kind: "approval",
  prompt: `Allow writer to use file_write?`,
  tool: { name: "file_write", arguments: { path, content: "x" } },
});
const message = (q: ReturnType<typeof write>, outcome: Record<string, string>) => ({
  parts: [{ id: "p1", type: "approval", question: q, outcome }],
});

test("a batch that went as asked says nothing: the cards show it", () => {
  const sent = { run: "r1", body: { action: "approve" as const, questions: ["q-a", "q-b"] } };
  const got = [
    { question: "q-a", status: "answered" },
    { question: "q-b", status: "answered" },
  ];
  assert.equal(batchReport(sent, got, () => undefined), null);
});

test("a partial batch names each call it did not answer, and why, and counts only what it answered", () => {
  const sent = { run: "r1", body: { action: "approve" as const, questions: ["q-a", "q-b", "q-c", "q-d", "q-e"] } };
  const named: Record<string, string> = { "q-c": "Write c.md", "q-d": "Write d.md" };
  const got = [
    { question: "q-a", status: "answered", message: message(write("q-a", "a.md"), { action: "approve", by: "olu", by_name: "Olu", at: "t" }) },
    { question: "q-b", status: "settled", message: message(write("q-b", "b.md"), { action: "deny", by: "pat", by_name: "Pat", at: "t" }) },
    { question: "q-c", status: "refused", reason: "ada asked for this work, so someone else must approve its calls" },
    { question: "q-d", status: "not_found", reason: "it no longer waits for an answer" },
  ];
  const said = batchReport(sent, got, (id) => named[id]);
  assert.ok(said);
  const b = defaultCopy.batchAnswers;
  const summaryB = (interruptOf(write("q-b", "b.md")) as Approval).summary;
  assert.ok(said.startsWith(b.approved(1, 5)), said);
  assert.ok(said.includes(b.settled(summaryB, b.declinedBy("Pat"))), said);
  assert.ok(said.includes(b.refused("Write c.md", "ada asked for this work, so someone else must approve its calls")), said);
  assert.ok(said.includes(b.gone("Write d.md")), said);
  // A call the platform said nothing of was not answered, and is named as one.
  assert.ok(said.includes(b.failed(b.aCall)), said);
  assert.doesNotMatch(said, /Write a\.md/, "an answered call is not listed");
});

test("a batch that carried nothing says so", () => {
  assert.equal(batchReport({ run: "r1", body: { action: "deny", questions: [] } }, [], () => undefined), words.noneChosen);
});
