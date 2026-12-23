import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, render, screen } from "@testing-library/react";
import { HandoffEvent, unansweredLine, WhoAnswersEvent } from "./WhoAnswers.tsx";

afterEach(cleanup);

const words = defaultCopy.whoAnswers;

test("a handoff in the transcript is one quiet line naming who handed it and to whom", () => {
  render(<HandoffEvent id="m-3" who="Ada" from="lead" to="helper" />);
  const note = screen.getByRole("note");
  assert.equal(note.textContent, words.handedOff("Ada", "lead", "helper"));
  assert.equal(note.getAttribute("data-handoff"), "helper");
});

test("a change of who answers is one quiet line in the transcript", () => {
  render(<WhoAnswersEvent id="m-4" who="Grace" from="agent" to="named" />);
  assert.equal(screen.getByRole("note").textContent, words.changed("Grace", "named"));
});

test("a message nothing answered because no agent was named says so", () => {
  assert.equal(unansweredLine({ unanswered: "named" }), words.unanswered);
  assert.equal(unansweredLine({}), "");
});
