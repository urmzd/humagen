import assert from "node:assert/strict";
import { test } from "node:test";
import { alertCause, alertTitle } from "./alertWords.ts";

const triage = (cause: string, source: "rules" | "agent" = "rules") => ({
  source,
  cause,
  severity: "warning" as const,
  next_step: "Open the run.",
  at: "2026-12-23T00:00:00Z",
});

test("a failed run's cause is a sentence, not the runtime's error", () => {
  const error =
    "screens-reader failed: durable: orchestration.turn.agent.v2 (orchestration): max iterations reached";
  const said = alertCause({ agent: "screens-reader", triage: triage(error) });
  assert.match(said, /step/);
  assert.doesNotMatch(said, /durable|orchestration/);
});

test("any other cause keeps its words, and calls the agent by its shown name", () => {
  assert.equal(
    alertCause({ agent: "lead", triage: triage("lead reached its time limit.") }),
    "Lead reached its time limit.",
  );
  assert.equal(
    alertCause({ agent: "lead", triage: triage("A key was refused.", "agent") }),
    "A key was refused.",
  );
  assert.equal(alertCause({ agent: "lead", triage: undefined }), "");
});

test("a title names the agent and the checks in words", () => {
  assert.equal(alertTitle({ agent: "lead", title: "lead failed" }), "Lead failed");
  assert.equal(alertTitle({ agent: "lead", title: "leader failed" }), "leader failed");
  assert.equal(
    alertTitle({ agent: "lead", title: "lead needs review: step_limit, on_topic" }),
    "Lead needs review: step limit, on topic",
  );
});
