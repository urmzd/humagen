import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { AlertTriage } from "../../../packages/client/src/generated/types.ts";
import { AlertDetail } from "./AlertTriage.tsx";
import type { Run } from "./adapter.ts";
import { failedRun } from "./alertDetails.ts";
import type { Span } from "./api.ts";
import type { AgentSessionSummary, Alert } from "./sessionCenter.ts";

/*
 * What an alert's row opens. A person uses a triage's priority, or says it is
 * wrong (RFC 0019 slice 6), beside what happened, where, and the alerts like it.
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

const alert = (fields: Partial<Alert> = {}): Alert => ({
  id: "al-1",
  title: "lead failed",
  rule: "",
  kind: "failure",
  severity: "warning",
  priority: "normal",
  state: "open",
  session: "s_1",
  run_id: `r${"a".repeat(32)}`,
  project: "Launch",
  at: "2026-12-10T10:00:00Z",
  ...fields,
});
const go = () => {};

test("Use This Priority and Mark Suggestion Wrong each send their verdict", async () => {
  const said: string[] = [];
  render(
    <AlertDetail
      alert={alert({ priority: "normal" })}
      triage={triage}
      go={go}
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
      <AlertDetail
        alert={alert({ id: id as string, title })}
        triage={triage}
        go={go}
        onJudge={async () => {}}
      />,
    );
  }
  for (const title of ["Disk is full on db-1", "Queue is backing up"]) {
    assert.ok(screen.getByRole("button", { name: words.usePriority, description: title }));
    // It also says that it leaves the alert as it is.
    assert.ok(
      screen.getByRole("button", {
        name: words.notRight,
        description: `${title} ${words.notRightHint}`,
      }),
    );
  }
});

test("Use This Priority is left out when the alert already has that priority", () => {
  render(
    <AlertDetail
      alert={alert({ priority: "urgent" })}
      triage={triage}
      go={go}
      onJudge={async () => {}}
    />,
  );
  assert.equal(screen.queryByRole("button", { name: words.usePriority }), null);
  assert.ok(screen.getByRole("button", { name: words.notRight }));
});

test("a reader who may not change the alert, or a pending triage, gets no controls", () => {
  const { rerender } = render(
    <AlertDetail alert={alert({ priority: "low" })} triage={triage} go={go} />,
  );
  assert.equal(screen.queryByRole("button", { name: words.notRight }), null);
  rerender(
    <AlertDetail
      alert={alert({ priority: "low" })}
      triage={{ ...triage, pending: true }}
      go={go}
      onJudge={async () => {}}
    />,
  );
  assert.equal(screen.queryByRole("button", { name: words.notRight }), null);
});

test("a judged triage says what was said in place of the controls", () => {
  const { rerender } = render(
    <AlertDetail
      alert={alert({ priority: "urgent" })}
      triage={{ ...triage, verdict: "applied" }}
      go={go}
      onJudge={async () => {}}
    />,
  );
  assert.ok(screen.getByText(words.applied("Urgent")));
  assert.equal(screen.queryByRole("button", { name: words.notRight }), null);
  rerender(
    <AlertDetail
      alert={alert({ priority: "urgent" })}
      triage={{ ...triage, verdict: "wrong" }}
      go={go}
      onJudge={async () => {}}
    />,
  );
  assert.ok(screen.getByText(words.wrong));
});

test("a verdict that fails to save says so", async () => {
  render(
    <AlertDetail
      alert={alert({ priority: "normal" })}
      triage={triage}
      go={go}
      onJudge={() => Promise.reject(new Error("no"))}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: words.notRight }));
  await screen.findByText(words.judgeFailed);
});

const detail = defaultCopy.attention.detail;

test("a failed run is a short headline, with the error under it only where it says more", () => {
  const { rerender } = render(
    <AlertDetail
      alert={alert()}
      triage={{ ...triage, source: "rules", agent: undefined }}
      run={{
        headline: detail.causes.timeout,
        step: { tool: "File list", failed: true },
        tries: 5,
      }}
      go={go}
    />,
  );
  const said = screen.getByRole("heading", { name: /^Ran out of time/ });
  assert.ok(within(said).getByText("5 tries"));
  const facts = within(screen.getByRole("region", { name: detail.where }));
  assert.ok(facts.getByText("File list"));
  assert.ok(facts.getByText(detail.stepFailed));
  // The rules' words for it are not said as well.
  assert.equal(screen.queryByText(triage.cause), null);
  // What an agent thinks is its suggestion, and stands apart from the fact.
  rerender(
    <AlertDetail
      alert={alert()}
      triage={triage}
      run={{
        headline: detail.causes.provider_error,
        detail: "OpenAI answered with an error (400).",
        step: "none",
        tries: 1,
      }}
      go={go}
    />,
  );
  assert.ok(screen.getByText("OpenAI answered with an error (400)."));
  assert.equal(screen.queryByText("1 tries"), null, "one try is what every run has");
  assert.ok(within(screen.getByRole("region", { name: words.next })).getByText(triage.cause));
});

test("what is not known of a run is said, and the suggestion stays", () => {
  const { rerender } = render(<AlertDetail alert={alert()} triage={triage} run="unread" go={go} />);
  assert.ok(screen.getByRole("heading", { name: triage.cause }));
  assert.ok(screen.getByText(detail.runUnread));
  assert.ok(screen.getByText(triage.next_step));
  rerender(<AlertDetail alert={alert({ run_id: undefined })} triage={triage} go={go} />);
  assert.ok(screen.getByText(detail.runNone));
  assert.equal(screen.queryByText(detail.run), null);
  // An alert about something other than a failed run is not missing one.
  rerender(
    <AlertDetail alert={alert({ kind: "session", run_id: undefined })} triage={triage} go={go} />,
  );
  assert.equal(screen.queryByText(detail.runNone), null);
});

test("each fact is a named cell: links to the session and the run, and the ids", () => {
  render(<AlertDetail alert={alert({ message: "m1" })} triage={triage} go={go} />);
  const facts = within(screen.getByRole("region", { name: detail.where }));
  for (const name of [detail.session, detail.run, detail.project, detail.id])
    assert.ok(facts.getByText(name), name);
  // The session's name could not be read: its link still says what it opens.
  const session = facts.getByRole("link", { name: detail.openSession });
  assert.match(session.getAttribute("href") ?? "", /s_1/);
  // The run's id is cut to its start; the whole is in its address, its tooltip and the copy.
  const run = facts.getByRole("link", { name: `r${"a".repeat(7)}` });
  assert.equal(run.getAttribute("href"), `/messages/r${"a".repeat(32)}`);
  assert.equal(run.getAttribute("title"), `r${"a".repeat(32)}`);
  assert.ok(facts.getByRole("button", { name: detail.copyRun }));
  assert.ok(facts.getByText("Launch"));
  assert.ok(facts.getByText("al-1"));
});

test("a session's state is said beside a failure only when it is news", () => {
  const session = (status: string) =>
    ({ id: "s_1", title: "Deploy log check", status }) as unknown as AgentSessionSummary;
  const { rerender } = render(
    <AlertDetail alert={alert()} triage={triage} session={session("failed")} go={go} />,
  );
  assert.equal(screen.queryByText("Failed"), null);
  // Somebody went on in it since, and it worked.
  rerender(<AlertDetail alert={alert()} triage={triage} session={session("done")} go={go} />);
  assert.ok(screen.getByText("Done"));
});

test("related alerts with one title are told apart by session, age, state and id", () => {
  render(
    <AlertDetail
      alert={alert({ id: "al-9" })}
      triage={triage}
      go={go}
      related={[
        {
          id: "al-3",
          title: "lead failed",
          where: "Deploy log check",
          alert: alert({ id: "al-3" }),
          to: { page: "alerts", alert: "al-3" },
        },
        {
          id: "al-2",
          title: "lead failed",
          where: "Vendor quotes",
          alert: alert({ id: "al-2", state: "resolved" }),
          to: { page: "alerts", alert: "al-2", state: "resolved", mine: false },
        },
        { id: "al-1", title: "lead failed" },
      ]}
    />,
  );
  const fold = screen.getByText(words.related).closest("details") as HTMLDetailsElement;
  // Folded behind its count, so the row's own actions stay near.
  assert.equal(fold.open, false);
  assert.ok(within(fold).getByText("3"));
  assert.ok(within(fold).getByText(words.relatedWhy));
  const rows = within(fold).getAllByRole("listitem");
  assert.equal(within(rows[0]!).getByRole("link").textContent, "Deploy log check");
  assert.ok(within(rows[0]!).getByText("al-3"));
  assert.ok(within(rows[1]!).getByText("Done"));
  assert.match(within(rows[1]!).getByRole("link").getAttribute("href") ?? "", /state=resolved/);
  // One no list would show is named, and is not a link to nothing.
  assert.equal(within(rows[2]!).queryByRole("link"), null);
  assert.ok(within(rows[2]!).getByText("lead failed"));
});

test("a failed run's last step comes from its spans, and is not guessed when they are gone", () => {
  const id = "r1";
  const run = { id, status: "failed", error: "context deadline exceeded" } as Run;
  const span = (kind: Span["kind"], name: string, error?: string): Span => ({
    run_id: id,
    agent: "lead",
    kind,
    name,
    start: "2026-12-10T10:00:00Z",
    error,
  });
  const read = (spans: Span[]) => failedRun({ runs: [run], spans }, id);
  assert.deepEqual(
    read([span("attempt", "attempt 1"), span("tool", "github_read_file", "404")])?.step,
    { tool: "GitHub read file", failed: true },
  );
  // Another run's tools, such as an agent it called, are not its steps.
  assert.equal(
    read([span("attempt", "attempt 1"), { ...span("tool", "file_list"), run_id: "r2" }])?.step,
    "none",
  );
  assert.equal(read([span("attempt", "attempt 4")])?.step, "gone");
  assert.equal(read([])?.step, "gone");
  assert.equal(read([span("attempt", "attempt 1"), span("attempt", "attempt 2")])?.tries, 2);
  // The headline is enough for a time limit; a provider's own reason is not in it.
  assert.equal(read([])?.headline, detail.causes.timeout);
  assert.equal(read([])?.detail, undefined);
  const refused =
    "provider openai (model m, status 400): OpenAI API error: 400 Bad Request: too long";
  const other = failedRun({ runs: [{ ...run, error: refused }], spans: [] }, id);
  assert.equal(other?.headline, detail.causes.provider_error);
  assert.match(other?.detail ?? "", /too long/);
  assert.equal(failedRun({ runs: [{ ...run, status: "completed" }], spans: [] }, id), undefined);
});
