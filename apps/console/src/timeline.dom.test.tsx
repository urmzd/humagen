import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import type { Turn } from "@humagen/core";
import { delegatingTurn, multiStepTurn } from "@humagen/core/fixtures";
import { WebSurface } from "@humagen/renderweb";
import { AgentMessage, FileLinkContext } from "@humagen/web";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { longWorkTurn } from "./transcript.fixtures.ts";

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

const inOrder = (text: string, parts: string[]) => {
  const at = parts.map((part) => text.indexOf(part));
  assert.ok(
    at.every((i) => i >= 0),
    `every part is shown: ${at}`,
  );
  assert.deepEqual(
    [...at].sort((a, b) => a - b),
    at,
    "in the order they came",
  );
};

/** The one line of work in the answer, opened. */
const openWork = () => {
  const group = screen.getByTestId("step-group");
  fireEvent.click(within(group).getAllByRole("button", { expanded: false })[0] as HTMLElement);
  return within(group).getByTestId("step-card");
};

test("a cited remark that folds with the work keeps its numbered link", () => {
  const remark = "The limit is 64 KiB [[c1]].";
  const step = (id: string, at: number) => ({
    id,
    title: "file_read",
    tool: "file_read",
    status: "complete" as const,
    at,
  });
  show({
    ...multiStepTurn,
    text: `${remark}The rest holds.`,
    tasks: [step("a", 0), step("b", remark.length)],
    thoughts: [],
    citations: [{ id: "c1", title: "Limits", url: "https://example.com/limits" }],
  });
  const work = openWork();
  assert.ok(!(work.textContent ?? "").includes("[[c1]]"));
  const link = within(work).getByRole("link", { name: /1/ });
  assert.equal(link.getAttribute("href"), "https://example.com/limits");
});

test("an answer is its first words, one line for all its work, then what it came to", () => {
  show(multiStepTurn);
  const article = screen.getByRole("article", { name: /message/ });
  const text = article.textContent ?? "";
  inOrder(text, [
    "I'll read the pull request",
    "Wrote scratchpads/review-notes.md, checked 2 sources, 3 more steps",
    "1 failed",
    "The driver is sound.",
  ]);
  assert.equal(screen.getAllByTestId("step-group").length, 1, "one line, however many steps");
  assert.ok(!text.includes("I wrote my notes"), "a remark between steps folds with them");
  // The message says when; no line sums how long the turn took.
  assert.ok(!text.includes("Worked for"));
  // Open, the work reads as it happened, remarks included.
  inOrder(openWork().textContent ?? "", [
    "urmzd/sandbox#21",
    "The change adds a remote Docker driver",
    "docker.go",
    "remote.go",
    "go test",
    "I wrote my notes",
    "Wrote review-notes.md",
  ]);
});

test("the line of work opens to one row per call, and a row to its arguments and result", () => {
  show(multiStepTurn);
  const group = screen.getByTestId("step-group");
  assert.equal(within(group).queryAllByTestId("tool-row").length, 0, "folded at first");
  const card = openWork();
  const rows = within(card).getAllByTestId("tool-row");
  assert.equal(rows.length, 6);
  const ran = rows[4] as HTMLElement;
  assert.ok((ran.textContent ?? "").includes("go test ./pkg/isolate/docker/..."));
  // The command row opens to the command and what it printed.
  fireEvent.click(within(ran).getByRole("button", { expanded: false }));
  // The command, in a block of its own with Copy, and what it printed.
  const command = within(ran).getByTestId("command-block");
  assert.ok(
    (command.textContent ?? "").includes(
      "go test ./pkg/isolate/docker/... -run TestRemote -count=1",
    ),
  );
  const blocks = within(ran).getAllByTestId("tool-block");
  assert.ok((blocks[0]?.textContent ?? "").startsWith("ok"));
  fireEvent.click(within(ran).getByRole("button", { expanded: true }));
  assert.equal(within(ran).queryAllByTestId("tool-block").length, 0);
  // And the line folds again.
  fireEvent.click(within(group).getAllByRole("button", { expanded: true })[0] as HTMLElement);
  assert.equal(within(group).queryAllByTestId("tool-row").length, 0);
});

test("a long job is one line that says what runs now, with the newest words under it", () => {
  show(longWorkTurn());
  const group = screen.getByTestId("step-group");
  assert.match(group.textContent ?? "", /Running pnpm --filter @humagen\/console test/);
  assert.equal(within(group).getByTestId("step-count").textContent, "9 steps");
  const article = screen.getByRole("article", { name: /message/ });
  inOrder(article.textContent ?? "", ["I'll line up the steps", "Running", "The console is next."]);
  assert.ok(!(article.textContent ?? "").includes("Now the tests."), "older remarks have folded");
  assert.equal(document.querySelector("[data-run-steps]"), null, "no second list of the steps");
  // The same command four times over is one row, which opens to each.
  const card = openWork();
  const repeated = within(card).getByTestId("repeat-row");
  assert.match(repeated.textContent ?? "", /Ran 4 commands/);
  assert.equal(within(repeated).queryAllByTestId("tool-row").length, 0);
  fireEvent.click(within(repeated).getByRole("button", { expanded: false }));
  assert.equal(within(repeated).getAllByTestId("tool-row").length, 4);
});

test("a line of work stays open as steps are added to it, and says what was done at the end", () => {
  const view = (turn: Turn) => (
    <WebSurface>
      <AgentMessage turn={turn} disclaimer={false} />
    </WebSurface>
  );
  rendered = true;
  const { rerender } = render(view(longWorkTurn()));
  assert.ok(openWork());
  rerender(view({ ...longWorkTurn(true), id: "turn-working" }));
  assert.ok(screen.getByTestId("step-card"), "still open");
  const text = screen.getByTestId("step-group").textContent ?? "";
  assert.match(text, /^Read 2 files, updated 2 files, ran 5 commands/);
  assert.equal(screen.queryByTestId("step-count"), null, "the line has counted them");
});

test("a failed call among repeats is counted on the line, which opens to it", () => {
  const done = longWorkTurn(true);
  const tasks = done.tasks.map((t, i) =>
    i === 5 ? { ...t, status: "error" as const, output: "exit 1: 2 tests failed" } : t,
  );
  show({ ...done, tasks });
  fireEvent.click(screen.getByTestId("failed-count"));
  const repeated = screen.getByTestId("repeat-row");
  assert.ok(within(repeated).getAllByText("1 failed").length > 0);
  assert.match(within(repeated).getByTestId("failure-reason").textContent ?? "", /exit 1/);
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
  openWork();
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
  assert.ok((screen.getByTestId("step-group").textContent ?? "").includes("Running go test"));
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
