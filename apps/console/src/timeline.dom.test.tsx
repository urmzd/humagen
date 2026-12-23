import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import type { Turn } from "@humagen/core";
import { delegatingTurn, multiStepTurn } from "@humagen/core/fixtures";
import { WebSurface } from "@humagen/renderweb";
import { AgentMessage, FileLinkContext } from "@humagen/web";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";

// Only this file's renders: other DOM files clean up their own.
let rendered = false;
afterEach(() => {
  if (!rendered) return;
  cleanup();
  rendered = false;
});

function show(turn: Turn, opened: string[] = []) {
  rendered = true;
  return render(
    <FileLinkContext.Provider
      value={{
        href: (path) => `/conversations/c1/workspace?file=${encodeURIComponent(path)}&tab=changes`,
        open: (path) => opened.push(path),
      }}
    >
      <WebSurface>
        <AgentMessage turn={turn} />
      </WebSurface>
    </FileLinkContext.Provider>,
  );
}

test("each delegated call is its own item, named for its agent", () => {
  show(delegatingTurn);
  const items = screen.getByRole("article").querySelectorAll('[data-aui="agent-call"]');
  const names = delegatingTurn.tasks.flatMap((task) => (task.subagent ? [task.subagent.name] : []));
  assert.equal(items.length, names.length);
  items.forEach((item, i) => {
    assert.ok(item.querySelector("button")?.textContent?.includes(names[i]!));
  });
});

test("a turn reads as its words and runs of steps, in the order they came", () => {
  show(multiStepTurn);
  const article = screen.getByRole("article", { name: /message/ });
  const text = article.textContent ?? "";
  const order = [
    "I'll read the pull request",
    "Checked urmzd/sandbox#21",
    "The change adds a remote Docker driver",
    "Read 2 files, checked a source, ran a command",
    "I wrote my notes",
    "Wrote scratchpads/review-notes.md",
    "The driver is sound.",
  ].map((s) => text.indexOf(s));
  assert.ok(
    order.every((i) => i >= 0),
    `every part is shown: ${order}`,
  );
  assert.deepEqual(
    [...order].sort((a, b) => a - b),
    order,
    "in the order they came",
  );
  // The message says when; no line sums how long the turn took.
  assert.ok(!text.includes("Worked for"));
  // A failed call is counted, quietly.
  assert.ok(text.includes("1 failed"));
});

test("a run of steps opens to one row per call, and a row to its arguments and result", () => {
  show(multiStepTurn);
  const groups = screen.getAllByTestId("step-group");
  const mixed = groups.find((g) => (g.textContent ?? "").includes("Read 2 files")) as HTMLElement;
  assert.equal(within(mixed).queryAllByTestId("tool-row").length, 0, "folded at first");
  // The line opens the run; beside it, its failed count opens it too.
  fireEvent.click(within(mixed).getAllByRole("button", { expanded: false })[0] as HTMLElement);
  const rows = within(mixed).getAllByTestId("tool-row");
  assert.equal(rows.length, 4);
  assert.ok((rows[3]?.textContent ?? "").includes("go test ./pkg/isolate/docker/..."));
  // The command row opens to the command and what it printed.
  fireEvent.click(within(rows[3] as HTMLElement).getByRole("button", { expanded: false }));
  // The command, in a block of its own with Copy, and what it printed.
  const command = within(rows[3] as HTMLElement).getByTestId("command-block");
  assert.ok(
    (command.textContent ?? "").includes(
      "go test ./pkg/isolate/docker/... -run TestRemote -count=1",
    ),
  );
  const blocks = within(rows[3] as HTMLElement).getAllByTestId("tool-block");
  assert.ok((blocks[0]?.textContent ?? "").startsWith("ok"));
  fireEvent.click(within(rows[3] as HTMLElement).getByRole("button", { expanded: true }));
  assert.equal(within(rows[3] as HTMLElement).queryAllByTestId("tool-block").length, 0);
  // And the run folds again.
  fireEvent.click(within(mixed).getAllByRole("button", { expanded: true })[0] as HTMLElement);
  assert.equal(within(mixed).queryAllByTestId("tool-row").length, 0);
});

test("a long result shows a preview with Show more", () => {
  const long = Array.from({ length: 40 }, (_, i) => `line ${i}`).join("\n");
  const turn: Turn = {
    ...multiStepTurn,
    tasks: [{ ...(multiStepTurn.tasks[4] as Turn["tasks"][number]), output: long }],
  };
  show(turn);
  fireEvent.click(
    within(screen.getByTestId("step-group")).getByRole("button", { expanded: false }),
  );
  const row = screen.getByTestId("tool-row");
  fireEvent.click(within(row).getByRole("button", { expanded: false }));
  const result = () => within(row).getAllByTestId("tool-block").at(-1)?.textContent ?? "";
  assert.ok(!result().includes("line 39"));
  fireEvent.click(within(row).getByRole("button", { name: "Show more" }));
  assert.ok(result().includes("line 39"));
});

test("a file the agent wrote opens in the Workspace at its changes", () => {
  const opened: string[] = [];
  show(multiStepTurn, opened);
  const link = screen.getByRole("link", {
    name: "Open scratchpads/review-notes.md in the Workspace",
  });
  assert.equal(
    link.getAttribute("href"),
    "/conversations/c1/workspace?file=scratchpads%2Freview-notes.md&tab=changes",
  );
  assert.ok((link.textContent ?? "").includes("+4"));
  fireEvent.click(link);
  assert.deepEqual(opened, ["scratchpads/review-notes.md"]);
});

test("while a call runs, its run says which, and a call waiting on a person does not move", () => {
  const running: Turn = {
    ...multiStepTurn,
    status: "working",
    tasks: [
      {
        ...(multiStepTurn.tasks[4] as Turn["tasks"][number]),
        status: "in_progress",
        output: undefined,
      },
    ],
  };
  show(running);
  assert.ok((screen.getByTestId("step-group").textContent ?? "").includes("Running bash"));
  cleanup();
  const waiting: Turn = {
    ...running,
    status: "waiting",
    tasks: [{ ...(running.tasks[0] as Turn["tasks"][number]), status: "waiting" }],
  };
  show(waiting);
  const group = screen.getByTestId("step-group");
  assert.ok((group.textContent ?? "").includes("waiting for you"));
  assert.equal(group.querySelector(".aui-shimmer, [class*='shimmer']"), null, "nothing animates");
  // A run waiting on a person is open, at the step's own row.
  assert.ok(within(group).getByText("Waiting for approval"));
});

test("waiting on a person is one amber wherever a turn says it, and working keeps the agent's color", () => {
  const call = (id: string, status: "waiting" | "in_progress"): Turn["tasks"][number] => ({
    ...(delegatingTurn.tasks[3] as Turn["tasks"][number]),
    id,
    status,
  });
  show({
    ...multiStepTurn,
    status: "waiting",
    tasks: [
      {
        ...(multiStepTurn.tasks[4] as Turn["tasks"][number]),
        status: "waiting",
        output: undefined,
      },
      call("waits", "waiting"),
      call("works", "in_progress"),
    ],
  });
  const article = screen.getByRole("article");
  const amber = (node: Element | null | undefined, what: string) => {
    assert.match(node?.getAttribute("class") ?? "", /\b(text|bg)-aui-warn\b/, `${what} is amber`);
    assert.doesNotMatch(
      node?.getAttribute("class") ?? "",
      /aui-accent/,
      `${what} is not the accent`,
    );
  };
  // Beside the agent's name: the dot. The name itself keeps its own color.
  const says = within(article.querySelector("header") as HTMLElement).getAllByText(
    "Needs your input",
  )[0];
  amber(says?.previousElementSibling, "the header's dot");
  // The step line, the step's own row and its mark.
  const group = screen.getByTestId("step-group");
  amber(within(group).getAllByText("waiting for you")[0], "the step line's words");
  const row = within(group).getByText("Waiting for approval");
  amber(row, "the waiting row's words");
  amber(row.closest('[data-aui="task"]')?.querySelector("span[aria-hidden]"), "the waiting mark");
  // A call to another agent: waiting is amber, working is still that agent's color.
  const [waits, works] = [...article.querySelectorAll('[data-aui="agent-call"]')];
  amber(within(waits as HTMLElement).getByText("Waiting for you"), "a waiting call's word");
  assert.match(within(works as HTMLElement).getByText("Working").className, /text-aui-accent/);
});

test("a finished turn that changed files ends with one line for them, each opening its changes", async () => {
  const opened: string[] = [];
  const edit = (id: string, path: string, old_string: string, new_string: string) => ({
    id,
    title: "Edit file",
    tool: "edit_file",
    status: "complete" as const,
    input: JSON.stringify({ path, old_string, new_string }),
    at: 0,
  });
  const turn: Turn = {
    ...multiStepTurn,
    tasks: [
      ...multiStepTurn.tasks,
      edit("e1", "apps/console/src/LandingExperience.tsx", "a", "b\nc\nd"),
      edit("e2", "apps/console/src/LandingExperience.tsx", "x\ny", "z"),
    ],
  };
  show(turn, opened);
  const card = screen.getByTestId("turn-changes");
  // review-notes.md +4, LandingExperience.tsx +3 -1 then +1 -2.
  assert.ok((card.textContent ?? "").includes("2 files changed"));
  assert.ok((card.textContent ?? "").includes("+8"));
  assert.ok((card.textContent ?? "").includes("−3"));
  // One line until the rest is asked for.
  assert.equal(within(card).queryAllByTestId("turn-change").length, 0);
  fireEvent.click(within(card).getByRole("button", { name: "Show changed files" }));
  const rows = within(card).getAllByTestId("turn-change");
  assert.equal(rows.length, 2);
  assert.ok((rows[1]?.textContent ?? "").includes("LandingExperience.tsx"));
  assert.ok((rows[1]?.textContent ?? "").includes("apps/console/src"));
  fireEvent.click(rows[1] as HTMLElement);
  assert.deepEqual(opened, ["apps/console/src/LandingExperience.tsx"]);
  // Review opens the first file the turn changed.
  const review = within(card).getByRole("link", {
    name: "Review the 2 changed files in the Workspace",
  });
  assert.equal(
    review.getAttribute("href"),
    "/conversations/c1/workspace?file=scratchpads%2Freview-notes.md&tab=changes",
  );
  // It folds to its one line.
  fireEvent.click(within(card).getByRole("button", { name: "Hide changed files" }));
  await waitFor(() => assert.equal(within(card).queryAllByTestId("turn-change").length, 0));
});

test("one changed file is its own line, with no count, Review or fold around it", () => {
  const opened: string[] = [];
  show(multiStepTurn, opened);
  const card = screen.getByTestId("turn-changes");
  const line = within(card).getByRole("link");
  assert.ok(line.textContent?.includes("review-notes.md"));
  assert.ok(line.textContent?.includes("+4"));
  assert.ok(!line.textContent?.includes("−0"), "nothing removed says nothing");
  assert.equal(within(card).queryByRole("button"), null);
  fireEvent.click(line);
  assert.deepEqual(opened, ["scratchpads/review-notes.md"]);
});

test("no card while the turn runs, or when it changed nothing", () => {
  show({ ...multiStepTurn, status: "working" });
  assert.equal(screen.queryByTestId("turn-changes"), null);
  cleanup();
  show({ ...multiStepTurn, tasks: multiStepTurn.tasks.slice(0, 5) });
  assert.equal(screen.queryByTestId("turn-changes"), null);
});
