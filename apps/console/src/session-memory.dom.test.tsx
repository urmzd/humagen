import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { ComponentProps } from "react";
import type { Note } from "./api.ts";
import { stubFetch } from "./dom.ts";
import { MemoryRow } from "./SessionSections.tsx";

const words = defaultCopy.memoryWindow;
const frame = defaultCopy.listWindow;
const path = "/api/v1/sessions/s_1/memory";
const folders = "GET /api/v1/library/memory";

afterEach(() => cleanup());

const Rows = (props: Partial<ComponentProps<typeof MemoryRow>>) => (
  <ul>
    <MemoryRow thread="s_1" {...props} />
  </ul>
);
const row = () => screen.findByTestId("panel-memory");
/** The window the row opens, once something in it is read. */
async function open(): Promise<HTMLElement> {
  fireEvent.click(await row());
  return screen.findByRole("dialog", { name: words.title });
}
const list = (over: HTMLElement) => within(over).getByRole("navigation", { name: words.title });
const lines = (over: HTMLElement) =>
  [...list(over).querySelectorAll("[data-item]")].map((el) => el.textContent);
const detail = (over: HTMLElement) => within(within(over).getByTestId("list-window-detail"));
const pick = async (over: HTMLElement, name: RegExp) =>
  fireEvent.click(await within(list(over)).findByRole("button", { name }));

const reach = (over: HTMLElement) => detail(over).getByTestId("memory-reach").textContent;

const note = (over: Partial<Note>): Note =>
  ({
    id: "m_1",
    text: "We chose the blue design.",
    source: "person",
    status: "approved",
    at: "2026-11-30T00:00:00Z",
    ...over,
  }) as Note;

test("Memory is one plain row that says what waits, and opens a window that lists each memory beside the chosen one", async () => {
  let notes = [
    note({ kind: "decision", by_name: "Ada" }),
    note({ id: "m_2", text: "Ship on Friday.", status: "pending", source: "consolidated" }),
  ];
  const { seen, restore } = stubFetch({
    [`GET ${path}`]: () => ({ notes, can_write: true }),
    [`POST ${path}/approve`]: (body) => {
      const ids = (body as { ids: string[] }).ids;
      notes = notes.map((n) => (ids.includes(n.id) ? { ...n, status: "approved" } : n));
      return { approved: ids.length };
    },
    [`PUT ${path}/m_1`]: (body) => {
      notes = notes.map((n) => (n.id === "m_1" ? { ...n, ...(body as Partial<Note>) } : n));
      return notes[0];
    },
    [`DELETE ${path}/m_1`]: () => {
      notes = notes.filter((n) => n.id !== "m_1");
      return undefined;
    },
  });
  try {
    render(<Rows />);
    const memory = await row();
    await waitFor(() => assert.equal(memory.textContent, "Memory1 to review"));
    assert.equal(memory.getAttribute("aria-haspopup"), "dialog");
    assert.equal(screen.queryByText("We chose the blue design."), null, "nothing is in the pane");

    const over = await open();
    // What waits is first, and shown, as nothing else was chosen.
    await waitFor(() =>
      assert.deepEqual(lines(over), ["Ship on Friday.Review", "We chose the blue design."]),
    );
    assert.deepEqual(
      detail(over)
        .getAllByRole("button", { name: /^(Decline|Approve): / })
        .map((b) => b.textContent),
      ["Decline", "Approve"],
      "a proposal asks yes or no, with yes at the end",
    );
    // Nobody writes one from a session: agents propose them, and people decide (DES-093).
    assert.equal(within(over).queryByRole("button", { name: words.add }), null);
    fireEvent.click(detail(over).getByRole("button", { name: /^Approve: / }));
    await waitFor(() => assert.equal(memory.textContent, "Memory"));
    assert.ok(seen.some((s) => s.method === "POST" && s.path === `${path}/approve`));

    // A kept one says what it is, whose, and who saved it, and is edited where it is read.
    await pick(over, /blue design/);
    assert.ok(detail(over).getByText(words.kind.decision));
    assert.ok(detail(over).getByText(/^Saved .* by Ada$/));
    fireEvent.click(detail(over).getByRole("button", { name: frame.edit }));
    const field = detail(over).getByRole<HTMLTextAreaElement>("textbox", { name: words.field });
    assert.equal(field.value, "We chose the blue design.");
    assert.equal(field.maxLength, 1000);
    const save = detail(over).getByRole<HTMLButtonElement>("button", { name: frame.save });
    assert.equal(save.disabled, true, "nothing is changed yet");
    fireEvent.change(field, { target: { value: "We chose the green design." } });
    fireEvent.click(save);
    await waitFor(() =>
      assert.deepEqual(seen.find((s) => s.method === "PUT")?.body, {
        text: "We chose the green design.",
        kind: "decision",
      }),
    );
    await waitFor(() =>
      assert.equal(
        detail(over).getByTestId("detail-text").textContent,
        "We chose the green design.",
      ),
    );

    // Delete asks first, in the same place.
    fireEvent.click(detail(over).getByRole("button", { name: frame.remove }));
    assert.ok(detail(over).getByText(words.deleteAsk));
    assert.ok(!seen.some((s) => s.method === "DELETE"));
    fireEvent.click(detail(over).getByRole("button", { name: frame.remove }));
    await waitFor(() => assert.deepEqual(lines(over), ["Ship on Friday."]));
  } finally {
    restore();
  }
});

test("someone who may not post reads the memories and changes nothing", async () => {
  const { restore } = stubFetch({
    [`GET ${path}`]: () => ({
      notes: [note({}), note({ id: "m_2", text: "Ship on Friday.", status: "pending" })],
      can_write: false,
    }),
  });
  try {
    render(<Rows />);
    const over = await open();
    await waitFor(() =>
      assert.deepEqual(lines(over), ["Ship on Friday.Proposed", "We chose the blue design."]),
    );
    // The one waiting is not theirs to review, so the row does not ask.
    assert.equal((await row()).textContent, "Memory");
    for (const line of [/Ship on/, /blue design/]) {
      await pick(over, line);
      assert.equal(detail(over).queryByTestId("detail-actions"), null);
    }
  } finally {
    restore();
  }
});

test("a session's window holds each place's memories, nearest first, each changed only by whoever the server says may", async () => {
  const asked: string[] = [];
  const { seen, restore } = stubFetch({
    [`GET ${path}`]: () => ({ notes: [], can_write: true }),
    "GET /api/v1/projects/Launch/memory": () => ({
      notes: [note({ id: "p_1", text: "Prices go live on Monday." })],
    }),
    "GET /api/v1/projects/~/memory": () => ({
      notes: [note({ id: "w_1", text: "Answer in English." })],
    }),
    // What it keeps wherever it answers, and what it keeps for this project alone.
    "GET /api/v1/agents/writer/memory": (_body, query) => ({
      notes: [
        query.get("project") === "Launch"
          ? note({ id: "a_2", text: "Launch copy is reviewed by Sam.", status: "pending" })
          : note({ id: "a_1", text: "Ada likes short drafts." }),
      ],
    }),
    "GET /api/v1/me/memory": () => ({ notes: [note({ id: "me_1", text: "I start at ten." })] }),
    [folders]: (_body, query) => {
      asked.push(query.get("selected") ?? "");
      return {
        folders: [
          { id: "project:Launch", title: "Launch", can_write: true },
          { id: "workspace", title: "Humagen", can_write: false },
          { id: "personal", title: "Personal", can_write: true },
        ],
      };
    },
    "PUT /api/v1/projects/Launch/memory/p_1": () => note({ id: "p_1" }),
  });
  try {
    render(
      <Rows
        sources={{
          places: [
            { name: "", title: "Humagen" },
            { name: "Launch", title: "Launch" },
          ],
          agents: ["writer"],
        }}
        used={[{ label: "plan.md", detail: "Read" }]}
      />,
    );
    const over = await open();
    // A place that keeps none is left out, and what the calls read comes last.
    await waitFor(() =>
      assert.deepEqual(
        [...list(over).querySelectorAll("[data-group]")].map((el) => el.getAttribute("data-group")),
        ["project:Launch", "workspace", "agent:Launch/writer", "agent:writer", "personal", "used"],
      ),
    );
    assert.deepEqual([...new Set(asked)].sort(), [
      "agent:writer",
      "personal",
      "project:Launch",
      "workspace",
    ]);

    await pick(over, /Prices go live/);
    assert.equal(reach(over), words.reach.project("Launch"));
    assert.ok(detail(over).getByRole("button", { name: frame.edit }));
    await pick(over, /Answer in English/);
    assert.equal(detail(over).queryByTestId("detail-actions"), null);
    // The server listed no place for the agent, so its memories are read only,
    // and what it keeps for a project is too, whoever may change the project's.
    for (const text of [/short drafts/, /reviewed by Sam/]) {
      await pick(over, text);
      assert.equal(detail(over).queryByRole("button", { name: frame.edit }), null);
      assert.equal(detail(over).queryByRole("button", { name: /Approve/ }), null);
    }
    await pick(over, /start at ten/);
    assert.ok(detail(over).getByText(words.personalOnly));
    assert.equal(reach(over), words.reach.you);
    assert.ok(detail(over).getByRole("button", { name: frame.remove }));
    await pick(over, /plan\.md/);
    assert.ok(detail(over).getByText(words.read));

    await pick(over, /Prices go live/);
    fireEvent.click(detail(over).getByRole("button", { name: frame.edit }));
    fireEvent.change(detail(over).getByRole("textbox"), { target: { value: "Tuesday." } });
    fireEvent.click(detail(over).getByRole("button", { name: frame.save }));
    await waitFor(() =>
      assert.ok(seen.some((s) => s.method === "PUT" && s.path.includes("/projects/Launch/"))),
    );
  } finally {
    restore();
  }
});

test("a suggestion an agent keeps for the session's project is approved there, by whoever may change both", async () => {
  let kept = false;
  const { seen, restore } = stubFetch({
    [`GET ${path}`]: () => ({ notes: [], can_write: true }),
    "GET /api/v1/projects/Launch/memory": () => ({ notes: [] }),
    "GET /api/v1/agents/writer/memory": (_body, query) => ({
      notes:
        query.get("project") === "Launch"
          ? [
              note({
                id: "a_2",
                text: "Launch copy is reviewed by Sam.",
                status: kept ? "approved" : "pending",
              }),
            ]
          : [],
    }),
    "GET /api/v1/me/memory": () => ({ notes: [] }),
    [folders]: () => ({
      folders: [
        { id: "project:Launch", title: "Launch", can_write: true },
        { id: "agent:writer", title: "writer", can_write: true },
      ],
    }),
    "POST /api/v1/agents/writer/memory/approve": (_body, query) => {
      kept = query.get("project") === "Launch";
      return { approved: 1 };
    },
  });
  try {
    render(
      <Rows sources={{ places: [{ name: "Launch", title: "Launch" }], agents: ["writer"] }} />,
    );
    const over = await open();
    await pick(over, /reviewed by Sam/);
    assert.equal(reach(over), words.reach.agentIn("Writer", "Launch"));
    fireEvent.click(detail(over).getByRole("button", { name: /Approve/ }));
    await waitFor(() => assert.ok(detail(over).getByRole("button", { name: frame.edit })));
    await waitFor(() =>
      assert.equal(detail(over).queryByRole("button", { name: /Approve/ }), null),
    );
    assert.deepEqual(
      seen.filter((s) => s.method === "POST").map((s) => s.body),
      [{ ids: ["a_2"] }],
    );
  } finally {
    restore();
  }
});

test("a place the reader may not open is left out; one that failed says which, and is read again on Try Again", async () => {
  let failing = true;
  const { restore } = stubFetch({
    [`GET ${path}`]: () => ({ notes: [note({})], can_write: true }),
    "GET /api/v1/projects/Launch/memory": () =>
      failing
        ? new Response("{}", { status: 500 })
        : { notes: [note({ id: "p_1", text: "Prices go live on Monday." })] },
    "GET /api/v1/projects/~/memory": () => new Response("{}", { status: 403 }),
    "GET /api/v1/me/memory": () => ({ notes: [] }),
    [folders]: () => ({ folders: [] }),
  });
  try {
    render(
      <Rows
        sources={{
          places: [
            { name: "", title: "Humagen" },
            { name: "Launch", title: "Launch" },
          ],
          agents: [],
        }}
      />,
    );
    const over = await open();
    const alert = await within(over).findByRole("alert");
    assert.match(alert.textContent ?? "", /could not be read for Launch\./);
    assert.deepEqual(lines(over), ["We chose the blue design."]);
    failing = false;
    fireEvent.click(within(over).getByRole("button", { name: words.retry }));
    await within(list(over)).findByRole("button", { name: /Prices go live/ });
    assert.equal(within(over).queryByRole("alert"), null);
  } finally {
    restore();
  }
});

test("a proposal shows what it would change or forget", async () => {
  const { restore } = stubFetch({
    [`GET ${path}`]: () => ({
      notes: [
        note({}),
        note({ id: "m_2", text: "We chose green.", status: "pending", replaces: "m_1" }),
        note({
          id: "m_3",
          text: "We chose the blue design.",
          status: "pending",
          replaces: "m_1",
          forget: true,
        }),
      ],
      can_write: true,
    }),
  });
  try {
    render(<Rows />);
    const over = await open();
    await pick(over, /We chose green/);
    assert.ok(detail(over).getByText(words.change));
    // What it takes away stands over what it puts in, in words as well as color.
    const change = within(detail(over).getByTestId("memory-change"));
    assert.equal(change.getByText("We chose the blue design.").tagName, "DEL");
    assert.equal(change.getByText("We chose green.").tagName, "INS");
    assert.ok(change.getByText(`${words.was}:`));
    const forget = list(over).querySelector<HTMLElement>('[data-item="session/m_3"]');
    assert.ok(forget);
    fireEvent.click(forget);
    assert.ok(detail(over).getByText(words.wouldForget));
    assert.equal(detail(over).getByText("We chose the blue design.").tagName, "DEL");
    assert.equal(detail(over).getByTestId("memory-change").querySelector("ins"), null);
    assert.equal(detail(over).queryByRole("button", { name: frame.edit }), null);
  } finally {
    restore();
  }
});

test("what is being written stays through another line and a closed window, and a refusal keeps it", async () => {
  const { restore } = stubFetch({
    [`GET ${path}`]: () => ({
      notes: [note({}), note({ id: "m_2", text: "Ship on Friday." })],
      can_write: true,
    }),
    [`PUT ${path}/m_1`]: () =>
      new Response(JSON.stringify({ error: "that is too long" }), { status: 400 }),
  });
  try {
    render(<Rows />);
    let over = await open();
    await pick(over, /blue design/);
    fireEvent.click(detail(over).getByRole("button", { name: frame.edit }));
    fireEvent.change(detail(over).getByRole("textbox"), { target: { value: "Green" } });
    await pick(over, /Ship on Friday/);
    assert.equal(detail(over).queryByRole("textbox"), null);
    fireEvent.click(within(over).getByRole("button", { name: frame.close }));
    await waitFor(() => assert.equal(screen.queryByRole("dialog"), null));

    over = await open();
    await pick(over, /blue design/);
    assert.equal(detail(over).getByRole<HTMLTextAreaElement>("textbox").value, "Green");
    fireEvent.click(detail(over).getByRole("button", { name: frame.save }));
    await detail(over).findByText("that is too long");
    assert.equal(detail(over).getByRole<HTMLTextAreaElement>("textbox").value, "Green");
    fireEvent.click(detail(over).getByRole("button", { name: frame.cancel }));
    assert.equal(detail(over).getByTestId("detail-text").textContent, "We chose the blue design.");
  } finally {
    restore();
  }
});

test("a memory says who is not sent it: an agent whose memory is off, or the reader's own in a project", async () => {
  const { restore } = stubFetch({
    [`GET ${path}`]: () => ({ notes: [], can_write: true }),
    "GET /api/v1/projects/Launch/memory": () => ({ notes: [] }),
    "GET /api/v1/agents/writer/memory": (_body, query) => ({
      notes: query.get("project") ? [] : [note({ id: "a_1", text: "Ada likes short drafts." })],
    }),
    "GET /api/v1/agents/writer/memory/settings": () => ({ on: false, writer: "" }),
    "GET /api/v1/me/memory": () => ({ notes: [note({ id: "me_1", text: "I start at ten." })] }),
    "GET /api/v1/preferences": () => ({
      personal: { briefing: "", use_personal_memory_in_projects: false },
    }),
    [folders]: () => ({
      folders: [{ id: "personal", title: "", can_write: true, chat_project: "~ada" }],
    }),
  });
  try {
    render(
      <Rows sources={{ places: [{ name: "Launch", title: "Launch" }], agents: ["writer"] }} />,
    );
    const over = await open();
    await pick(over, /short drafts/);
    assert.equal(reach(over), words.reach.agentOff("Writer"));
    await pick(over, /start at ten/);
    assert.equal(reach(over), words.reach.youNotHere);
  } finally {
    restore();
  }
});

test("a kept memory past its expiry is not listed; one with a date to come says when, and a proposal stays", async () => {
  // Days are counted by the calendar, so noon keeps the count the same at any hour.
  const soon = new Date();
  soon.setDate(soon.getDate() + 3);
  soon.setHours(12, 0, 0, 0);
  const { restore } = stubFetch({
    [`GET ${path}`]: () => ({
      notes: [
        note({ id: "m_1", text: "The old dashboard.", expires_at: "2020-01-01T00:00:00Z" }),
        note({
          id: "m_2",
          text: "Freeze until January.",
          expires_at: soon.toISOString(),
        }),
        note({
          id: "m_3",
          text: "Ask Lena.",
          status: "pending",
          expires_at: "2020-01-01T00:00:00Z",
        }),
      ],
      can_write: true,
    }),
  });
  try {
    render(<Rows />);
    const over = await open();
    await waitFor(() =>
      assert.deepEqual(lines(over), ["Ask Lena.Review", "Freeze until January."]),
    );
    await pick(over, /Freeze/);
    assert.ok(detail(over).getByText("Expires in 3 days"));
  } finally {
    restore();
  }
});

test("a memory's history opens under it, with the words of each change, read only once it is opened", async () => {
  const file = (text: string, edited = "") =>
    `---\nstatus: approved\nat: 2026-12-01T00:00:00Z\n${edited ? `edited_at: ${edited}\n` : ""}---\n${text}`;
  const versions: Record<string, string> = {
    "9": file("Launch is in June.", "2026-12-03T00:00:00Z"),
    "4": file("Launch is in May."),
  };
  const { seen, restore } = stubFetch({
    [`GET ${path}`]: () => ({ notes: [note({})], can_write: true }),
    "GET /api/v1/projects/Launch/memory": () => ({
      notes: [
        note({
          id: "p_1",
          text: "Launch is in June.",
          by: "kim@example.com",
          by_name: "Kim",
          at: "2026-12-01T00:00:00Z",
          edited_at: "2026-12-03T00:00:00Z",
          edited_by: "kim@example.com",
        }),
      ],
    }),
    "GET /api/v1/me/memory": () => ({ notes: [] }),
    [folders]: () => ({ folders: [] }),
    "GET /api/v1/memory/files/history": () => ({
      versions: [
        { version: 9, at: "2026-12-03T00:00:00Z", entries: [{ path: "notes/p_1.md" }] },
        { version: 4, at: "2026-12-01T00:00:00Z", entries: [{ path: "notes/p_1.md" }] },
      ],
    }),
    "GET /api/v1/memory/files/content": (_body, query) => ({
      content: versions[query.get("version") ?? ""],
    }),
  });
  const files = () => seen.filter((s) => s.path.startsWith("/api/v1/memory/files"));
  try {
    render(<Rows sources={{ places: [{ name: "Launch", title: "Launch" }], agents: [] }} />);
    const over = await open();
    // Kept once and never changed, there is nothing more to say than its facts do.
    await pick(over, /blue design/);
    assert.equal(detail(over).queryByRole("button", { name: words.history }), null);

    await pick(over, /in June/);
    const more = detail(over).getByRole("button", { name: words.history });
    assert.equal(files().length, 0);
    fireEvent.click(more);
    const history = within(await detail(over).findByTestId("memory-history"));
    assert.equal((await history.findByText("Launch is in May.")).tagName, "DEL");
    assert.equal(history.getByText("Launch is in June.").tagName, "INS");
    const happened = history.getAllByRole("listitem").map((li) => li.textContent ?? "");
    assert.match(happened[0] ?? "", /^Changed/);
    assert.match(happened.at(-1) ?? "", /^Addedby Kim/);
    assert.ok(!document.body.textContent?.includes("@example.com"), "nobody's address is shown");
  } finally {
    restore();
  }
});
