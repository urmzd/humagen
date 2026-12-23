import assert from "node:assert/strict";
import { test } from "node:test";
import { follow } from "@humagen/adapter";
import { defaultCopy } from "@humagen/components";
import { emptyTurn, heldTry, type Task } from "@humagen/core";
import { turnRetryLabel } from "@humagen/web";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { ActiveRuns, useActiveRuns } from "./ActiveRuns.tsx";
import { RUN_TRIES, type Run, type RunEvent } from "./adapter.ts";
import type { TraceNode } from "./api.ts";
import { stubEventSource, stubFetch } from "./dom.ts";
import { DetailsButton } from "./SessionViews.tsx";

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

/** The list as a page draws it: held once, for the count on Details and the rows in it. */
function Listed({
  canStop,
  onLeave,
  ...from
}: Parameters<typeof useActiveRuns>[0] & { canStop?: boolean; onLeave?: () => void }) {
  const active = useActiveRuns(from);
  return (
    <>
      <DetailsButton progress={active.progress} />
      <ActiveRuns active={active} canStop={canStop} onLeave={onLeave} />
    </>
  );
}
const label = defaultCopy.conversation.activeRuns.label;
const listed = () => screen.getByRole("region", { name: label });

test("Details lists current calls and focuses a nested approval before working rows", async () => {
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
        <Listed runs={[run]} />
      </section>,
    );
    const list = listed();
    const approval = await within(list).findByRole("button", {
      name: /Forge Publish the brief Needs approval/i,
    });
    assert.equal(within(list).getAllByRole("button")[0], approval);
    assert.ok(within(list).getByRole("button", { name: /Scout Ask scout Working/i }));
    assert.ok(within(list).getByRole("button", { name: /Pulse Ask pulse Queued/i }));
    assert.equal(within(list).queryByRole("button", { name: /briefing/i }), null);
    fireEvent.click(approval);
    assert.equal(document.activeElement?.getAttribute("data-run-question"), "publish-call");

    view.rerender(<Listed runs={[{ ...run, status: "completed" }]} />);
    assert.equal(screen.queryByRole("region", { name: label }), null);
  } finally {
    cleanup();
    restoreEvents();
    net.restore();
  }
});

test("one answer at work alone is listed, and the count says how many wait on the reader", () => {
  const question = {
    id: "write",
    kind: "approval" as const,
    prompt: "Allow writing the plan?",
    tool: { name: "file_write", arguments: { path: "plan.md" } },
  };
  const other: Run = { ...run, id: "other", root: "other", text: "Write another plan" };
  const net = stubFetch({});
  const restoreEvents = stubEventSource();
  const count = () => screen.getByRole("button", { name: /^Details/ });
  try {
    const view = render(<Listed runs={[run]} canStop />);
    assert.ok(within(listed()).getByRole("button", { name: /Prepare the launch Working/ }));
    assert.equal(count().getAttribute("aria-label"), "Details, 1 working");
    assert.ok(count().className.includes("text-aui-accent"));
    view.rerender(<Listed runs={[{ ...run, status: "parked", question }, other]} canStop />);
    assert.equal(count().getAttribute("aria-label"), "Details, 1 waiting for you, 1 working");
    assert.ok(count().className.includes("text-aui-warn"));
    // Someone else's to answer is not the reader's to be called back for.
    view.rerender(
      <Listed
        runs={[{ ...run, status: "parked", question }, other]}
        asks={new Map([[run.id, [{ question: question.id, yours: false, for: "owners" }]]])}
      />,
    );
    assert.equal(count().getAttribute("aria-label"), "Details, 2 working");
    view.rerender(<Listed runs={[{ ...run, status: "completed" }]} />);
    assert.equal(count().getAttribute("aria-label"), "Details");
  } finally {
    cleanup();
    restoreEvents();
    net.restore();
  }
});

test("a ring stands around each agent that can be stopped: its own color at work, amber while it waits", () => {
  const net = stubFetch({});
  const restoreEvents = stubEventSource();
  const ring = (name: string) =>
    within(listed()).getByRole("button", { name }).querySelector('[data-aui="stop-ring"]')
      ?.className ?? "";
  try {
    const waiting: Run = { ...run, id: "w", root: "w", agent: "scout", status: "parked" };
    const view = render(<Listed runs={[run, waiting]} canStop />);
    assert.match(ring("Stop Lead"), /border-aui-accent/);
    assert.match(ring("Stop Scout"), /border-aui-warn/);
    assert.doesNotMatch(ring("Stop Scout"), /animate/, "what waits on a person never moves");
    // A reader who may not stop them sees plain marks.
    view.rerender(<Listed runs={[run, waiting]} />);
    assert.equal(document.querySelector('[data-aui="stop-ring"]'), null);
  } finally {
    cleanup();
    restoreEvents();
    net.restore();
  }
});

test("where Details covers the conversation, a row closes it before it goes to the answer", async () => {
  const net = stubFetch({});
  const restoreEvents = stubEventSource();
  const media = window.matchMedia;
  window.matchMedia = ((query: string) => ({ ...media(query), matches: true })) as typeof media;
  const left: string[] = [];
  try {
    render(
      <>
        <section data-docked="">
          <article data-turn-id="parent">The answer</article>
        </section>
        <Listed runs={[run]} onLeave={() => left.push(document.activeElement?.tagName ?? "")} />
      </>,
    );
    fireEvent.click(within(listed()).getByRole("button", { name: /Prepare the launch/ }));
    assert.equal(left.length, 1);
    assert.notEqual(left[0], "ARTICLE", "closed first");
    await waitFor(() =>
      assert.equal(document.activeElement?.getAttribute("data-turn-id"), "parent"),
    );
  } finally {
    window.matchMedia = media;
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
    const view = render(<Listed runs={[waiting, other]} retryLabels={labels} />);
    const list = within(listed());
    assert.ok(list.getByRole("button", { name: /Needs approval/ }));
    assert.ok(list.getByRole("button", { name: /Write another plan Working/ }));
    assert.ok(!list.queryByRole("button", { name: /Retrying/ }));
    view.rerender(
      <Listed
        runs={[waiting, other]}
        retryLabels={labels}
        asks={new Map([[run.id, [{ question: question.id, yours: false, for: "owners" }]]])}
      />,
    );
    assert.ok(list.getByRole("button", { name: /Prepare the launch Waiting/ }));
    view.rerender(<Listed runs={[run, other]} retryLabels={labels} />);
    assert.ok(list.getByRole("button", { name: new RegExp(label) }));
    assert.ok(list.getByRole("button", { name: /Write another plan Working/ }));
    view.rerender(<Listed runs={[{ ...run, status: "stopped" }, other]} retryLabels={labels} />);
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
    const view = render(<Listed runs={[parked]} canStop />);
    const list = listed();
    const stop = within(list).getByRole("button", { name: "Stop Lead" });
    fireEvent.click(stop);
    const stopping = await within(list).findByRole("button", { name: "Stopping Lead" });
    assert.equal((stopping as HTMLButtonElement).disabled, true);
    assert.ok(net.seen.some((r) => r.method === "POST" && r.path === "/api/v1/runs/waiting/stop"));
    assert.ok(within(list).getByRole("button", { name: /Prepare the launch Stopping/ }));
    // It is asked for again until the ledger records the end, which the page then reads.
    await waitFor(() => assert.ok(reads > 1), { timeout: 4000 });
    // Only the asked run was stopped.
    assert.equal(net.seen.filter((r) => r.method === "POST").length, 1);
    // Without canStop there is no Stop on the rows.
    view.rerender(<Listed runs={[parked]} />);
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
    render(<Listed runs={[parked]} canStop />);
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

test("while a run is tried again, its row in Details follows the try under way", () => {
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
    render(<Listed runs={[run]} retryLabels={new Map([[run.id, label]])} />);
    const list = within(listed());
    assert.ok(list.getByRole("button", { name: new RegExp(label) }));
    cleanup();

    // Every try in the budget failed: the row never names a try past it.
    for (const e of failedTry(2).slice(4)) f.apply(e);
    for (let n = 3; n <= RUN_TRIES; n++) for (const e of failedTry(n)) f.apply(e);
    const spent = { ...f.turn, triesAllowed: RUN_TRIES };
    const last = turnRetryLabel(spent, defaultCopy) as string;
    assert.equal(last, defaultCopy.turnCallout.allTriesFailed(RUN_TRIES));
    render(<Listed runs={[run]} retryLabels={new Map([[run.id, last]])} />);
    const row = listed();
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
