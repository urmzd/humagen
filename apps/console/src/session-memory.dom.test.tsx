import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { ComponentProps } from "react";
import type { Note } from "./api.ts";
import { stubFetch } from "./dom.ts";
import { MemoryRow } from "./SessionSections.tsx";

const words = defaultCopy.sessionPanel;
const path = "/api/v1/sessions/s_1/memory";

afterEach(() => cleanup());

const Rows = (props: Partial<ComponentProps<typeof MemoryRow>>) => (
  <ul>
    <MemoryRow thread="s_1" {...props} />
  </ul>
);
/** The one row, closed until it is pressed. */
const row = () => screen.findByTestId("panel-memory");
const open = async () => fireEvent.click(await row());

const note = (over: Partial<Note>): Note =>
  ({
    id: "m_1",
    text: "We chose the blue design.",
    source: "person",
    status: "approved",
    at: "2026-11-30T00:00:00Z",
    ...over,
  }) as Note;

test("Memory is one row that counts what is kept and what waits, and opens to decide it", async () => {
  let notes = [
    note({}),
    note({ id: "m_2", text: "Ship on Friday.", status: "pending", source: "consolidated" }),
  ];
  const { seen, restore } = stubFetch({
    [`GET ${path}`]: () => ({ notes, can_write: true }),
    [`POST ${path}/approve`]: (body) => {
      const ids = (body as { ids: string[] }).ids;
      notes = notes.map((n) => (ids.includes(n.id) ? { ...n, status: "approved" } : n));
      return { approved: ids.length };
    },
    [`DELETE ${path}/m_1`]: () => {
      notes = notes.filter((n) => n.id !== "m_1");
      return undefined;
    },
  });
  try {
    render(<Rows />);
    const memory = await row();
    assert.equal(memory.textContent, `${words.memory}1 kept, 1 to review`);
    assert.equal(memory.getAttribute("aria-expanded"), "false");
    assert.equal(screen.queryByText("We chose the blue design."), null);
    fireEvent.click(memory);
    await screen.findByText("We chose the blue design.");
    // Nobody writes a note here: agents propose them, and people decide.
    assert.equal(screen.queryByRole("textbox"), null);
    const pair = screen.getAllByRole("button", { name: /^(Decline|Approve): / });
    assert.deepEqual(
      pair.map((b) => b.textContent),
      ["Decline", "Approve"],
      "a proposal asks yes or no, with yes at the end",
    );
    fireEvent.click(screen.getByRole("button", { name: /^Approve: / }));
    await waitFor(() => assert.equal(screen.queryByRole("button", { name: /^Approve: / }), null));
    assert.ok(seen.some((s) => s.method === "POST" && s.path === `${path}/approve`));

    const [remove] = screen.getAllByRole("button", { name: words.memoryRemove });
    assert.ok(remove, "a kept note can be removed");
    fireEvent.click(remove);
    await waitFor(() => assert.equal(screen.queryByText("We chose the blue design."), null));
    assert.equal(memory.textContent, `${words.memory}1 kept`);
  } finally {
    restore();
  }
});

test("someone who may not post reads the notes and changes nothing", async () => {
  const { restore } = stubFetch({
    [`GET ${path}`]: () => ({
      notes: [note({}), note({ id: "m_2", text: "Ship on Friday.", status: "pending" })],
      can_write: false,
    }),
  });
  try {
    render(<Rows />);
    // The one waiting is not theirs to review.
    assert.equal((await row()).textContent, `${words.memory}1 kept, 1 proposed`);
    await open();
    await screen.findByText("We chose the blue design.");
    assert.equal(screen.queryByRole("button", { name: /^(Decline|Approve): / }), null);
    assert.equal(screen.queryByRole("button", { name: words.memoryRemove }), null);
  } finally {
    restore();
  }
});

test("a session with no memory has no row, and one that cannot be read offers to try again", async () => {
  let fail = true;
  let notes = [note({})];
  const { restore } = stubFetch({
    [`GET ${path}`]: () =>
      fail ? new Response("{}", { status: 500 }) : { notes, can_write: true },
    [`DELETE ${path}/m_1`]: () => {
      notes = [];
      return undefined;
    },
  });
  try {
    render(<Rows />);
    await screen.findByText(words.memoryFailed);
    fail = false;
    fireEvent.click(screen.getByRole("button", { name: words.retry }));
    // The last note taken away leaves the row, so the reader is not moved off it.
    await open();
    fireEvent.click(screen.getByRole("button", { name: words.memoryRemove }));
    await waitFor(async () =>
      assert.equal((await row()).textContent, `${words.memory}${words.memoryEmpty}`),
    );
    cleanup();
    const { container } = render(<Rows />);
    await waitFor(() => assert.equal(container.querySelector("ul")?.childElementCount, 0));
  } finally {
    restore();
  }
});

test("what the session's calls read and wrote is in the same row, after the notes", async () => {
  const used = [
    { label: "plan.md", detail: "Read" },
    { label: "launch.md", detail: "Wrote" },
  ];
  let notes: Note[] = [];
  const { restore } = stubFetch({ [`GET ${path}`]: () => ({ notes, can_write: true }) });
  try {
    render(<Rows used={used} />);
    assert.equal((await row()).textContent, `${words.memory}${words.connectorUsed}`);
    await open();
    assert.deepEqual(
      screen.getAllByTestId("memory-used").map((u) => u.textContent),
      ["Readplan.md", "Wrotelaunch.md"],
    );
    cleanup();
    notes = [note({})];
    render(<Rows used={used} />);
    assert.equal((await row()).textContent, `${words.memory}1 kept`);
  } finally {
    restore();
  }
});

test("proposals waiting on a decision are listed first, before the kept notes they would hide", async () => {
  const kept = [1, 2, 3, 4].map((i) => note({ id: `m_${i}`, text: `Kept note ${i}.` }));
  const { restore } = stubFetch({
    [`GET ${path}`]: () => ({
      notes: [
        ...kept,
        note({ id: "m_p", text: "Ship on Friday.", status: "pending", source: "consolidated" }),
      ],
      can_write: true,
    }),
  });
  try {
    render(<Rows />);
    await open();
    await screen.findByText("Ship on Friday.");
    const shown = screen.getAllByTestId("memory-note");
    // Three are shown before Show More: the proposal first, then the kept notes in their order.
    assert.deepEqual(
      shown.map((n) => n.getAttribute("data-status")),
      ["pending", "approved", "approved"],
    );
    assert.match(shown[1]?.textContent ?? "", /Kept note 1\./);
    assert.ok(screen.getByRole("button", { name: /^Approve: / }));
  } finally {
    restore();
  }
});

test("every proposal is shown, however many: Show More folds only kept notes", async () => {
  const proposals = [1, 2, 3, 4].map((i) =>
    note({ id: `m_p${i}`, text: `Proposal ${i}.`, status: "pending", source: "consolidated" }),
  );
  const kept = [1, 2].map((i) => note({ id: `m_${i}`, text: `Kept note ${i}.` }));
  const { restore } = stubFetch({
    [`GET ${path}`]: () => ({ notes: [...kept, ...proposals], can_write: true }),
  });
  try {
    render(<Rows />);
    await open();
    await screen.findByText("Proposal 4.");
    assert.deepEqual(
      screen.getAllByTestId("memory-note").map((n) => n.getAttribute("data-status")),
      ["pending", "pending", "pending", "pending"],
    );
    assert.equal(screen.getAllByRole("button", { name: /^Approve: / }).length, 4);
    fireEvent.click(screen.getByRole("button", { name: words.showMore(2) }));
    assert.match(screen.getAllByTestId("memory-note")[5]?.textContent ?? "", /Kept note 2\./);
  } finally {
    restore();
  }
});
