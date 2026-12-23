import assert from "node:assert/strict";
import { test } from "node:test";
import { follow } from "@humagen/adapter";
import { defaultCopy } from "@humagen/components";
import { emptyTurn, heldTry, type Task } from "@humagen/core";
import { turnRetryLabel } from "@humagen/web";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { ActiveRuns } from "./ActiveRuns.tsx";
import { RUN_TRIES, type Run, type RunEvent } from "./adapter.ts";
import type { TraceNode } from "./api.ts";
import { stubEventSource, stubFetch } from "./dom.ts";

const at = "2026-12-04T10:00:00Z";

function node(run: string, agent: string, status: TraceNode["status"]): TraceNode {
  return {
    run,
    agent,
    status,
    started_at: at,
    ms: 0,
    tools: [],
    context: [],
    sources: [],
    approvals: [],
    children: [],
  };
}

const run: Run = {
  id: "parent",
  root: "parent",
  tenant: "test",
  agent: "lead",
  rev: 1,
  origin: "console",
  text: "Prepare the launch",
  depth: 0,
  thread: "s_launch",
  lease: 0,
  granted: 0,
  calls: 0,
  status: "running",
  created_at: at,
  updated_at: at,
};

test("the composer shows current calls and focuses a nested approval before working rows", async () => {
  const parent = node(run.id, run.agent, run.status);
  const scout = node("reading", "scout", "running");
  const forge = node("checking", "forge", "parked");
  const pulse = node("queued", "pulse", "accepted");
  const done = node("finished", "briefing", "completed");
  forge.approvals = [
    { id: "publish", tool: "publish-call", action: "Publish the brief", decision: "ask", at },
  ];
  parent.children = [scout, forge, pulse, done];
  parent.tools = parent.children.map((child) => ({
    id: child.run,
    name: "call_agent",
    input: { agent: child.agent, title: `Ask ${child.agent}` },
    at,
    withheld: false,
  }));
  const net = stubFetch({
    "GET /api/v1/messages/s_launch%3Aparent/trace": () => ({
      message: "parent",
      nodes: [parent],
      hidden: 0,
      truncated: false,
    }),
  });
  const restoreEvents = stubEventSource();
  try {
    const view = render(
      <section data-docked="">
        <article data-turn-id="parent">
          <section data-call-run="checking">
            <fieldset data-run-question="publish-call">Approve the brief</fieldset>
          </section>
        </article>
        <ActiveRuns runs={[run]} />
      </section>,
    );
    const list = screen.getByRole("list", { name: "Active runs" });
    const approval = await within(list).findByRole("button", {
      name: /Forge Publish the brief Needs approval/i,
    });
    assert.equal(within(list).getAllByRole("button")[0], approval);
    assert.ok(within(list).getByRole("button", { name: /Scout Ask scout Working/i }));
    assert.ok(within(list).getByRole("button", { name: /Pulse Ask pulse Queued/i }));
    assert.equal(within(list).queryByRole("button", { name: /briefing/i }), null);
    fireEvent.click(approval);
    assert.equal(document.activeElement?.getAttribute("data-run-question"), "publish-call");

    view.rerender(<ActiveRuns runs={[{ ...run, status: "completed" }]} />);
    assert.equal(screen.queryByRole("list", { name: "Active runs" }), null);
  } finally {
    cleanup();
    restoreEvents();
    net.restore();
  }
});

test("with its turn drawn above, one answer at work alone is not listed again; two, or one waiting on a person, are", () => {
  const question = {
    id: "write",
    kind: "approval" as const,
    prompt: "Allow writing the plan?",
    tool: { name: "file_write", arguments: { path: "plan.md" } },
  };
  const other: Run = { ...run, id: "other", root: "other", text: "Write another plan" };
  const label = defaultCopy.turnCallout.retrying(3, 5);
  const net = stubFetch({});
  const restoreEvents = stubEventSource();
  const list = () => screen.queryByRole("list", { name: "Active runs" });
  const draw = (runs: Run[]) => (
    <ActiveRuns runs={runs} retryLabels={new Map([[run.id, label]])} canStop drawnAbove />
  );
  try {
    // Working, queued or retried, its turn says so and its mark and the composer stop it.
    const view = render(draw([run]));
    assert.equal(list(), null);
    view.rerender(draw([{ ...run, status: "accepted" }]));
    assert.equal(list(), null);
    // Waiting on a person, the composer has no Stop: the row keeps its own.
    view.rerender(draw([{ ...run, status: "parked" }]));
    assert.ok(within(list() as HTMLElement).getByRole("button", { name: "Stop Lead" }));
    view.rerender(draw([{ ...run, status: "parked", question }]));
    assert.ok(within(list() as HTMLElement).getByRole("button", { name: /Needs approval/ }));
    // Two at work: each has its row, the retried one with its try.
    view.rerender(draw([run, other]));
    const rows = within(list() as HTMLElement);
    assert.ok(rows.getByRole("button", { name: new RegExp(`Prepare the launch ${label}`) }));
    assert.ok(rows.getByRole("button", { name: /Write another plan Working/ }));
    // Without its turn drawn above, a run alone keeps its row.
    view.rerender(<ActiveRuns runs={[run]} canStop />);
    assert.ok(list());
  } finally {
    cleanup();
    restoreEvents();
    net.restore();
  }
});

test("a retry label cannot mask a parked decision or leak to another run of the same agent", () => {
  const question = {
    id: "write",
    kind: "approval" as const,
    prompt: "Allow writing the plan?",
    tool: { name: "file_write", arguments: { path: "plan.md" } },
  };
  const waiting: Run = { ...run, status: "parked", question };
  const other: Run = { ...run, id: "other", root: "other", text: "Write another plan" };
  const label = defaultCopy.turnCallout.retrying(3, 5);
  const labels = new Map([[run.id, label]]);
  const net = stubFetch({});
  const restoreEvents = stubEventSource();
  try {
    const view = render(<ActiveRuns runs={[waiting, other]} retryLabels={labels} />);
    const list = within(screen.getByRole("list", { name: "Active runs" }));
    assert.ok(list.getByRole("button", { name: /Needs approval/ }));
    assert.ok(list.getByRole("button", { name: /Write another plan Working/ }));
    assert.ok(!list.queryByRole("button", { name: /Retrying/ }));
    view.rerender(
      <ActiveRuns
        runs={[waiting, other]}
        retryLabels={labels}
        asks={new Map([[run.id, [{ question: question.id, yours: false, for: "owners" }]]])}
      />,
    );
    assert.ok(list.getByRole("button", { name: /Prepare the launch Waiting/ }));
    view.rerender(<ActiveRuns runs={[run, other]} retryLabels={labels} />);
    assert.ok(list.getByRole("button", { name: new RegExp(label) }));
    assert.ok(list.getByRole("button", { name: /Write another plan Working/ }));
    view.rerender(
      <ActiveRuns runs={[{ ...run, status: "stopped" }, other]} retryLabels={labels} />,
    );
    assert.ok(!list.queryByRole("button", { name: /Retrying/ }));
    assert.equal(list.getAllByRole("listitem").length, 1);
  } finally {
    cleanup();
    restoreEvents();
    net.restore();
  }
});

test("a row's Stop stops that run alone, also while it waits, and says Stopping until the ledger records the end", async () => {
  const parked: Run = { ...run, id: "waiting", root: "waiting", status: "parked" };
  const parent = node(parked.id, parked.agent, parked.status);
  let reads = 0;
  const net = stubFetch({
    "GET /api/v1/messages/s_launch%3Awaiting/trace": () => ({
      message: "waiting",
      nodes: [parent],
      hidden: 0,
      truncated: false,
    }),
    // Asked, not ended: the run is stopping.
    "POST /api/v1/runs/waiting/stop": () => ({ ...parked, stopping: true }),
    // The ledger records the end on the second read.
    "GET /api/v1/runs/waiting": () => ({ ...parked, status: ++reads > 1 ? "stopped" : "parked" }),
  });
  const restoreEvents = stubEventSource();
  try {
    const view = render(<ActiveRuns runs={[parked]} canStop />);
    const list = screen.getByRole("list", { name: "Active runs" });
    const stop = within(list).getByRole("button", { name: "Stop Lead" });
    fireEvent.click(stop);
    const stopping = await within(list).findByRole("button", { name: "Stopping Lead" });
    assert.equal((stopping as HTMLButtonElement).disabled, true);
    assert.ok(net.seen.some((r) => r.method === "POST" && r.path === "/api/v1/runs/waiting/stop"));
    assert.ok(
      await within(list).findByLabelText("Lead stopped", undefined, { timeout: 4000 }),
      "the row says stopped once the ledger records the end",
    );
    // Only the asked run was stopped.
    assert.equal(net.seen.filter((r) => r.method === "POST").length, 1);
    // Without canStop there is no Stop on the rows.
    view.rerender(<ActiveRuns runs={[parked]} />);
    assert.equal(within(list).queryByRole("button", { name: /^Stop/ }), null);
  } finally {
    cleanup();
    restoreEvents();
    net.restore();
  }
});

test("a Stop the server refuses says why on the list", async () => {
  const parked: Run = { ...run, id: "theirs", root: "theirs", status: "parked" };
  const net = stubFetch({
    "GET /api/v1/messages/s_launch%3Atheirs/trace": () => ({
      message: "theirs",
      nodes: [node(parked.id, parked.agent, parked.status)],
      hidden: 0,
      truncated: false,
    }),
    "POST /api/v1/runs/theirs/stop": () =>
      new Response(JSON.stringify({ error: "forbidden: a viewer stops nobody else's run" }), {
        status: 403,
      }),
  });
  const restoreEvents = stubEventSource();
  try {
    render(<ActiveRuns runs={[parked]} canStop />);
    fireEvent.click(screen.getByRole("button", { name: "Stop Lead" }));
    const alert = await screen.findByRole("alert");
    assert.match(alert.textContent ?? "", /^It could not be stopped/);
    assert.ok(screen.getByRole("button", { name: "Stop Lead" }), "Stop can be asked again");
  } finally {
    cleanup();
    restoreEvents();
    net.restore();
  }
});

/** One event of the launch run, as its stream sends it. */
function sent(type: string, data: unknown, seq: number): RunEvent {
  return {
    id: `e${seq}`,
    source: "humagen:test",
    type,
    channel: "humagen://test",
    time: at,
    hops: 0,
    tenant: "test",
    run: run.id,
    seq,
    agent: "lead",
    version: "1.0.0",
    data,
  } as RunEvent;
}

/** A try of the launch run: a line, two calls that fail, and the try fails. */
function failedTry(n: number): RunEvent[] {
  const seq = n * 10;
  return [
    n === 1
      ? sent("run.started.v1", { attempt: n }, seq)
      : sent("run.resumed.v1", { attempt: n }, seq),
    sent("run.delta.text.v1", { text: "I'll draft the plan in the scratchpad first." }, seq + 1),
    sent(
      "run.delta.tool.call.v1",
      { id: "multi-1-0", name: "file_read", phase: "requested" },
      seq + 2,
    ),
    sent(
      "run.delta.tool.call.v1",
      { id: "multi-1-1", name: "file_list", phase: "requested" },
      seq + 3,
    ),
    sent(
      "run.delta.tool.done.v1",
      { id: "multi-1-1", name: "file_list", error: "tool not found" },
      seq + 4,
    ),
    sent(
      "run.delta.tool.done.v1",
      { id: "multi-1-0", name: "file_read", error: "tool not found" },
      seq + 5,
    ),
    sent("run.failed.v1", { attempt: n, error: "too many consecutive failed tool turns" }, seq + 6),
  ];
}

test("while a run is tried again, its Active runs row follows the try under way", () => {
  const f = follow(run);
  f.apply(sent("run.accepted.v1", {}, 1));
  for (const e of failedTry(1)) f.apply(e);
  // The next try has begun and called the same tools again.
  for (const e of failedTry(2).slice(0, 4)) f.apply(e);
  const retrying = { ...f.turn, triesAllowed: RUN_TRIES };
  const label = turnRetryLabel(retrying, defaultCopy) as string;
  assert.equal(label, defaultCopy.turnCallout.retrying(2, RUN_TRIES));
  const net = stubFetch({});
  const restoreEvents = stubEventSource();
  try {
    render(<ActiveRuns runs={[run]} retryLabels={new Map([[run.id, label]])} />);
    const list = within(screen.getByRole("list", { name: "Active runs" }));
    assert.ok(list.getByRole("button", { name: new RegExp(label) }));
    cleanup();

    // Every try in the budget failed: the row never names a try past it.
    for (const e of failedTry(2).slice(4)) f.apply(e);
    for (let n = 3; n <= RUN_TRIES; n++) for (const e of failedTry(n)) f.apply(e);
    const spent = { ...f.turn, triesAllowed: RUN_TRIES };
    const last = turnRetryLabel(spent, defaultCopy) as string;
    assert.equal(last, defaultCopy.turnCallout.allTriesFailed(RUN_TRIES));
    render(<ActiveRuns runs={[run]} retryLabels={new Map([[run.id, last]])} />);
    const row = screen.getByRole("list", { name: "Active runs" });
    assert.doesNotMatch(row.textContent ?? "", /of 5/);
    // The turn holds no step of a failed try while the record catches up: a
    // surface draws the last try's quiet, named as that try's (heldTry).
    assert.equal(spent.tasks.length, 0);
    assert.equal(spent.text, "");
    assert.equal(heldTry(spent)?.place, RUN_TRIES);
  } finally {
    cleanup();
    restoreEvents();
    net.restore();
  }
});
