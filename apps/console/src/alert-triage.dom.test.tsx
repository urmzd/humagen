import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { AlertTriage } from "../../../packages/client/src/generated/types.ts";
import { TriageDetail } from "./AlertTriage.tsx";

/*
 * RFC 0019 slice 6: a person uses a triage's priority, or says it is not
 * right, from the triage under an alert's row.
 */

afterEach(() => cleanup());

const words = defaultCopy.attention.triage;

const triage: AlertTriage = {
  source: "agent",
  agent: "triager",
  cause: "The disk is full.",
  severity: "critical",
  next_step: "Free space on the volume.",
  at: "2026-12-10T10:00:00Z",
};

const related = (id: string) => ({ href: `/alerts?alert=${id}`, open: () => {} });

test("Use This Priority and Not Right each send their verdict", async () => {
  const said: string[] = [];
  render(
    <TriageDetail
      id="al-1"
      triage={triage}
      related={related}
      priority="normal"
      onJudge={async (v) => {
        said.push(v);
      }}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: words.usePriority }));
  await waitFor(() => assert.deepEqual(said, ["applied"]));
  const notRight = screen.getByRole("button", { name: words.notRight }) as HTMLButtonElement;
  await waitFor(() => assert.equal(notRight.disabled, false));
  fireEvent.click(notRight);
  await waitFor(() => assert.deepEqual(said, ["applied", "wrong"]));
});

test("the verdict buttons are described by their alert's title, so each alert's are told apart", () => {
  for (const [id, title] of [
    ["al-1", "Disk is full on db-1"],
    ["al-2", "Queue is backing up"],
  ]) {
    render(
      <TriageDetail
        id={id as string}
        title={title}
        triage={triage}
        related={related}
        priority="normal"
        onJudge={async () => {}}
      />,
    );
  }
  for (const title of ["Disk is full on db-1", "Queue is backing up"]) {
    assert.ok(screen.getByRole("button", { name: words.usePriority, description: title }));
    assert.ok(screen.getByRole("button", { name: words.notRight, description: title }));
  }
});

test("Use This Priority is left out when the alert already has that priority", () => {
  render(
    <TriageDetail
      id="al-1"
      triage={triage}
      related={related}
      priority="urgent"
      onJudge={async () => {}}
    />,
  );
  assert.equal(screen.queryByRole("button", { name: words.usePriority }), null);
  assert.ok(screen.getByRole("button", { name: words.notRight }));
});

test("a reader who may not change the alert, or a pending triage, gets no controls", () => {
  const { rerender } = render(
    <TriageDetail id="al-1" triage={triage} related={related} priority="low" />,
  );
  assert.equal(screen.queryByRole("button", { name: words.notRight }), null);
  rerender(
    <TriageDetail
      id="al-1"
      triage={{ ...triage, pending: true }}
      related={related}
      priority="low"
      onJudge={async () => {}}
    />,
  );
  assert.equal(screen.queryByRole("button", { name: words.notRight }), null);
});

test("a judged triage says what was said in place of the controls", () => {
  const { rerender } = render(
    <TriageDetail
      id="al-1"
      triage={{ ...triage, verdict: "applied" }}
      related={related}
      priority="urgent"
      onJudge={async () => {}}
    />,
  );
  assert.ok(screen.getByText(words.applied("Urgent")));
  assert.equal(screen.queryByRole("button", { name: words.notRight }), null);
  rerender(
    <TriageDetail
      id="al-1"
      triage={{ ...triage, verdict: "wrong" }}
      related={related}
      priority="urgent"
      onJudge={async () => {}}
    />,
  );
  assert.ok(screen.getByText(words.wrong));
});

test("a verdict that fails to save says so", async () => {
  render(
    <TriageDetail
      id="al-1"
      triage={triage}
      related={related}
      priority="normal"
      onJudge={() => Promise.reject(new Error("no"))}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: words.notRight }));
  await screen.findByText(words.judgeFailed);
});
