import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { SessionBackground } from "./Background.tsx";
import { stubFetch } from "./dom.ts";
import { SessionWorkbench } from "./Workbench.tsx";

const words = defaultCopy.background;

afterEach(cleanup);

const soon = new Date(Date.now() + 12 * 60_000).toISOString();
const later = new Date(Date.now() + 20 * 3600_000).toISOString();
const watch = {
  id: "bg_1",
  kind: "watch",
  text: "the release workflow on main passes",
  how: "read the workflow status",
  state: "active",
  agent: "lead",
  project: "Field",
  every: "15m0s",
  until: later,
  next: soon,
  working: false,
  runs: 3,
  limit: 200,
  session: "s-asked",
  thread: "s-checks",
  created_at: "2026-11-20T09:00:00Z",
};
const goal = {
  ...watch,
  id: "bg_2",
  kind: "goal",
  text: "every test in ./pkg passes",
  how: "go test ./pkg/... passes",
  every: undefined,
  next: undefined,
  working: true,
  runs: 2,
  limit: 10,
  thread: "s-asked",
};
const task = {
  ...watch,
  id: "bg_3",
  kind: "task",
  text: "find every caller of Open",
  how: undefined,
  state: "done",
  every: undefined,
  next: undefined,
  runs: 1,
  limit: 1,
  thread: "s-task",
  result: "Found 12 callers\nIn 4 packages.",
  ended_at: "2026-11-20T09:30:00Z",
};

const section = (session = "s-asked", version: unknown = 0) =>
  render(<SessionBackground session={session} version={version} />);

test("a session's Details lists the background work that session carries, running first, and no other session's", async () => {
  const other = {
    ...task,
    id: "bg_9",
    text: "another session's task",
    session: "s-x",
    thread: "s-y",
  };
  const { restore } = stubFetch({
    "GET /api/v1/me/background": () => ({ items: [task, other, watch, goal] }),
  });
  try {
    // The watch was asked for here, the goal runs here; the task ran in a session of its own.
    section("s-asked");
    const list = await screen.findByRole("region", { name: words.title });
    const rows = () => within(list).getAllByTestId("details-background");
    // One line each: what it is and how it stands. What ended is one closed row.
    assert.deepEqual(
      rows().map((r) => r.textContent),
      ["the release workflow on main passesNext in 11m", "every test in ./pkg passesWorking"],
    );
    fireEvent.click(within(list).getByRole("button", { name: watch.text }));
    assert.ok(within(list).getByText(/Watch · Lead · Every 15m · Stops in/));
    fireEvent.click(within(list).getByRole("button", { name: goal.text }));
    assert.ok(within(list).getByText(/Goal · Lead · Turn 2 of 10/));
    const finished = within(list).getByTestId("details-background-finished");
    assert.equal(finished.textContent, words.finished(1));
    fireEvent.click(finished);
    assert.deepEqual(
      rows().map((r) => r.dataset.state),
      ["active", "active", "done"],
    );
    assert.ok(within(list).getByText("Done"));
    assert.equal(within(list).queryByText("another session's task"), null);
  } finally {
    restore();
  }
});

test("Stop is on the row of work still running, and only there", async () => {
  const { seen, restore } = stubFetch({
    "GET /api/v1/me/background": () => ({ items: [watch, task] }),
    "POST /api/v1/me/background/bg_1/stop": () => ({
      ...watch,
      state: "stopped",
      ended_at: new Date().toISOString(),
    }),
  });
  try {
    section("s-asked");
    await screen.findByText("the release workflow on main passes");
    assert.equal(screen.queryByRole("button", { name: "Stop: find every caller of Open" }), null);
    fireEvent.click(
      screen.getByRole("button", { name: "Stop: the release workflow on main passes" }),
    );
    const finished = await screen.findByText(words.finished(2));
    assert.equal(screen.queryByRole("button", { name: /^Stop: / }), null);
    fireEvent.click(finished);
    assert.ok(screen.getByText("Stopped"));
    assert.ok(
      seen.some((s) => s.method === "POST" && s.path === "/api/v1/me/background/bg_1/stop"),
    );
    assert.equal(screen.queryByRole("button", { name: /^Stop: / }), null);
  } finally {
    restore();
  }
});

test("a session with no background work has no Background section, also when it cannot be read", async () => {
  let fail = true;
  const { restore } = stubFetch({
    "GET /api/v1/me/background": () =>
      fail ? new Response(JSON.stringify({ error: "down" }), { status: 500 }) : { items: [task] },
  });
  try {
    const { container, rerender } = section("s-none", 0);
    await new Promise((done) => setTimeout(done, 20));
    assert.equal(container.textContent, "");
    fail = false;
    rerender(<SessionBackground session="s-none" version={1} />);
    await new Promise((done) => setTimeout(done, 20));
    assert.equal(container.textContent, "", "another session's work is not listed here");
  } finally {
    restore();
  }
});

test("the section is read again as the session's runs start and end, so an ended task stops offering Stop", async () => {
  let ended = false;
  const { restore } = stubFetch({
    "GET /api/v1/me/background": () => ({
      items: [
        ended ? { ...watch, state: "done", result: "Deploy is green", next: undefined } : watch,
      ],
    }),
  });
  try {
    const { rerender } = section("s-asked", 0);
    await screen.findByRole("button", { name: "Stop: the release workflow on main passes" });
    ended = true;
    rerender(<SessionBackground session="s-asked" version={1} />);
    await screen.findByText(words.finished(1));
    assert.equal(screen.queryByRole("button", { name: /^Stop: / }), null);
  } finally {
    restore();
  }
});

test("a finished task that failed says so on the closed row", async () => {
  const { restore } = stubFetch({
    "GET /api/v1/me/background": () => ({
      items: [task, { ...task, id: "bg_4", state: "failed" }],
    }),
  });
  try {
    section("s-asked");
    const finished = await screen.findByTestId("details-background-finished");
    assert.equal(finished.textContent, `${words.finished(2)}${words.failed(1)}`);
  } finally {
    restore();
  }
});

test("durations read as a person writes them", async () => {
  const { span } = await import("./Background.tsx");
  assert.equal(span("15m0s"), "15m");
  assert.equal(span("1h0m0s"), "1h");
  assert.equal(span("1h30m0s"), "1h30m");
  assert.equal(span("24h0m0s"), "24h");
});

test("expanding a task reads only its latest run tree and shows a failed agent", async () => {
  const { restore, seen } = stubFetch({
    "GET /api/v1/me/background": () => ({ items: [{ ...goal, latest_run: "run-task" }] }),
    "GET /api/v1/runs/run-task/tree": () => ({
      runs: [
        {
          id: "child",
          parent: "run-task",
          agent: "tester",
          text: "Check the CLI",
          status: "failed",
          error: "Build failed",
        },
      ],
    }),
  });
  try {
    section();
    const toggle = await screen.findByRole("button", { name: goal.text });
    assert.equal(
      seen.some((s) => s.path.endsWith("/tree")),
      false,
    );
    fireEvent.click(toggle);
    await screen.findByText("Build failed");
    assert.ok(screen.getByText("Check the CLI"));
    assert.ok(screen.getByText("Tester"));
    fireEvent.click(toggle);
    assert.equal(screen.queryByText("Build failed"), null);
  } finally {
    restore();
  }
});

test("a running command shows its output, may be detached, and is followed to its end", async () => {
  const command = {
    ...watch,
    id: "bg_5",
    kind: "command",
    text: "pnpm test",
    how: undefined,
    every: undefined,
    next: undefined,
    runs: 0,
    limit: 0,
    thread: undefined,
    command: {
      lifetime: "session",
      waits: false,
      hosts: [],
      output: "ok 1\n",
      cut: true,
      active_at: new Date().toISOString(),
      stopping: false,
    },
  };
  let now: Record<string, unknown> = command;
  let refuse = true;
  const { seen, restore } = stubFetch({
    "GET /api/v1/me/background": () => ({ items: [now] }),
    "PUT /api/v1/me/background/bg_5/lifetime": () => {
      if (refuse) return new Response(JSON.stringify({ error: "down" }), { status: 500 });
      now = { ...command, command: { ...command.command, lifetime: "detached" } };
      return now;
    },
    "POST /api/v1/me/background/bg_5/stop": () => {
      now = {
        ...command,
        command: { ...command.command, stopping: true, reason: "You stopped it." },
      };
      return now;
    },
  });
  try {
    const view = section();
    const row = await screen.findByTestId("details-background");
    assert.equal(row.textContent, "pnpm testRunning");
    fireEvent.click(screen.getByRole("button", { name: "pnpm test" }));
    assert.ok(within(row).getByText(/^Command · Lead · Stops in/));
    assert.equal(screen.getByRole("region", { name: words.output }).textContent, "ok 1\n");
    assert.ok(within(row).getByText(words.cut));

    const box = () => screen.getByRole("checkbox", { name: words.detach }) as HTMLInputElement;
    assert.equal(box().checked, false);
    fireEvent.click(box());
    assert.equal((await screen.findByRole("alert")).textContent, words.couldNotDetach);
    assert.equal(box().checked, false);
    refuse = false;
    fireEvent.click(box());
    await waitFor(() => assert.equal(box().checked, true));
    assert.equal(screen.queryByRole("alert"), null);
    assert.equal(seen.filter((s) => s.method === "PUT").length, 2);

    // Stopping, it offers nothing more until its sandbox is gone.
    fireEvent.click(screen.getByRole("button", { name: words.stopLabel("pnpm test") }));
    await screen.findByText(words.stopping);
    assert.ok(screen.getByText("You stopped it."));
    assert.equal(screen.queryByRole("checkbox"), null);
    assert.equal(screen.queryByRole("button", { name: /^Stop: / }), null);

    now = { ...command, state: "stopped", result: "You stopped it.", ended_at: later };
    view.rerender(<SessionBackground session="s-asked" version={1} />);
    await screen.findByText(words.finished(1));
  } finally {
    restore();
  }
});

test("a task whose run waits on the person says so and comes first, not that it is working", async () => {
  const asking = {
    ...task,
    id: "bg_4",
    text: "merge the fix",
    state: "active",
    working: true,
    latest_run: "r-asks",
  };
  const { restore } = stubFetch({
    "GET /api/v1/me/background": () => ({ items: [{ ...goal, latest_run: "r-works" }, asking] }),
    "GET /api/v1/runs/r-asks": () => ({ id: "r-asks", status: "parked" }),
    "GET /api/v1/runs/r-works": () => ({ id: "r-works", status: "running" }),
  });
  try {
    section("s-asked");
    const list = await screen.findByRole("region", { name: words.title });
    assert.deepEqual(
      within(list)
        .getAllByTestId("details-background")
        .map((r) => r.textContent),
      [`merge the fix${words.needsYou}`, `every test in ./pkg passes${words.working}`],
    );
  } finally {
    restore();
  }
});

test("Details draws Context and Background tasks once each, and still once after the session updates", async () => {
  const { restore } = stubFetch({
    "GET /api/v1/me/background": () => ({ items: [{ ...watch, session: "s_1" }] }),
  });
  const said: string[] = [];
  const error = console.error;
  console.error = (...args: unknown[]) => said.push(String(args[0]));
  const run = (id: string) =>
    ({ id, agent: "lead", status: "completed", thread: "s_1", text: "", answer: "Done." }) as never;
  const details = (runs: never[]) => (
    <SessionWorkbench
      thread="s_1"
      runs={runs}
      view={{ panel: "details" }}
      onView={() => {}}
      onClose={() => {}}
      chosen={{}}
      loader={{ trace: async () => ({ message: "m", nodes: [], hidden: 0, truncated: false }) }}
      files={async () => ({ files: [] })}
    />
  );
  const sections = () =>
    ["context", "background"].map(
      (id) => document.querySelectorAll(`[data-section="${id}"]`).length,
    );
  try {
    const view = render(details([run("r1")]));
    await waitFor(() => assert.deepEqual(sections(), [1, 1]));
    for (const runs of [
      ["r1", "r2"],
      ["r1", "r2", "r3"],
    ]) {
      view.rerender(details(runs.map(run)));
      await waitFor(() => assert.deepEqual(sections(), [1, 1]));
    }
    assert.deepEqual(
      said.filter((line) => line.includes("same key")),
      [],
    );
  } finally {
    console.error = error;
    restore();
  }
});
