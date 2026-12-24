import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { ComponentProps } from "react";
import type { MemoryFolder, ProjectView } from "../../../packages/client/src/generated/types.ts";
import type { Note } from "./api.ts";
import { stubFetch } from "./dom.ts";
import { SessionMemoryWindow } from "./SessionMemoryWindow.tsx";
import { MemoryRow } from "./SessionSections.tsx";

const row = defaultCopy.sessionPanel;
const shared = defaultCopy.sessionWindows;
const words = shared.memory;
const path = "/api/v1/sessions/s_1/memory";

afterEach(() => cleanup());

const note = (over: Partial<Note>): Note =>
  ({
    id: "m_1",
    text: "We chose the blue design.",
    source: "person",
    status: "approved",
    at: "2026-11-30T00:00:00Z",
    ...over,
  }) as Note;

const project = (over: Partial<ProjectView>): ProjectView =>
  ({ name: "launch", title: "Launch", actions: [], notes: 0, proposed: 0, ...over }) as ProjectView;

const folder = (over: Partial<MemoryFolder>): MemoryFolder =>
  ({
    id: "agent:writer",
    scope: "agent",
    title: "Writer",
    notes: 0,
    pending: 0,
    can_write: false,
    management: "configured",
    chat_project: "",
    ...over,
  }) as MemoryFolder;

const Row = (props: Partial<ComponentProps<typeof MemoryRow>>) => (
  <ul>
    <MemoryRow thread="s_1" onOpen={() => {}} {...props} />
  </ul>
);

const Window = (props: Partial<ComponentProps<typeof SessionMemoryWindow>>) => (
  <SessionMemoryWindow
    open
    session="s_1"
    project="launch"
    agents={["writer"]}
    onClose={() => {}}
    {...props}
  />
);

/** Nothing above the session keeps a memory, unless a test says so. */
const quiet = {
  "GET /api/v1/projects/launch": () => ({ project: project({}), ancestors: [], children: [] }),
  "GET /api/v1/library/memory": () => ({ folders: [folder({})] }),
  "GET /api/v1/agents/writer/memory": () => ({ notes: [] }),
  "GET /api/v1/agents/writer/memory/settings": () => ({ on: true }),
};
const pane = () => within(screen.getByTestId("window-pane"));
const groups = () =>
  within(screen.getByTestId("session-memory"))
    .getAllByRole("region")
    .map((g) => g.getAttribute("aria-label"));

test("Memory is one row that counts what the session keeps and what waits, and opens its window", async () => {
  const { restore } = stubFetch({
    [`GET ${path}`]: () => ({
      notes: [
        note({}),
        note({ id: "m_2", text: "Ship on Friday.", status: "pending" }),
        note({ id: "m_3", text: "Gone.", expires_at: "2020-01-01T00:00:00Z" }),
      ],
      can_write: true,
    }),
  });
  let opened = 0;
  try {
    render(<Row onOpen={() => opened++} />);
    const memory = await screen.findByTestId("panel-memory");
    await waitFor(() => assert.equal(memory.textContent, `${row.memory}1 kept, 1 to review`));
    assert.equal(memory.getAttribute("aria-haspopup"), "dialog");
    fireEvent.click(memory);
    assert.equal(opened, 1);
    assert.equal(screen.queryByText("We chose the blue design."), null, "nothing opens in place");
  } finally {
    restore();
  }
});

test("the row stays with nothing kept, and says a proposal is not the reader's to decide", async () => {
  let notes: Note[] = [];
  const { restore } = stubFetch({ [`GET ${path}`]: () => ({ notes, can_write: false }) });
  try {
    render(<Row />);
    assert.equal((await screen.findByTestId("panel-memory")).textContent, row.memory);
    cleanup();
    render(<Row used={[{ label: "plan.md", detail: "Read" }]} />);
    assert.equal(
      (await screen.findByTestId("panel-memory")).textContent,
      `${row.memory}${row.connectorUsed}`,
    );
    cleanup();
    notes = [note({ status: "pending" })];
    render(<Row />);
    await waitFor(() =>
      assert.equal(screen.getByTestId("panel-memory").textContent, `${row.memory}1 proposed`),
    );
  } finally {
    restore();
  }
});

test("the window lists every level that reaches the session, what waits on the reader first", async () => {
  const { restore } = stubFetch({
    ...quiet,
    [`GET ${path}`]: () => ({ notes: [note({})], can_write: true }),
    "GET /api/v1/projects/launch": () => ({
      project: project({ notes: 1, proposed: 1, actions: ["notes"] }),
      ancestors: [
        project({ name: "", title: "Workspace", notes: 1 }),
        project({ name: "product", title: "Product", notes: 1 }),
      ],
      children: [],
    }),
    "GET /api/v1/projects/launch/memory": () => ({
      notes: [
        note({ id: "p_1", text: "Launch is in May." }),
        note({ id: "p_2", text: "Launch is in June.", status: "pending", replaces: "p_1" }),
      ],
    }),
    "GET /api/v1/projects/product/memory": () => ({
      notes: [note({ id: "u_1", text: "Plans are yearly." })],
    }),
    "GET /api/v1/projects/~/memory": () => ({
      notes: [note({ id: "w_1", text: "We write in British English." })],
    }),
    "GET /api/v1/library/memory": () => ({
      folders: [
        folder({ notes: 1 }),
        folder({ id: "personal", scope: "personal", title: "You", notes: 1, can_write: true }),
      ],
    }),
    "GET /api/v1/agents/writer/memory": (_body, query) => ({
      notes: query.get("project")
        ? [note({ id: "ap_1", text: "Use the launch outline." })]
        : [note({ id: "a_1", text: "Short sentences." })],
    }),
    "GET /api/v1/agents/writer/memory/settings": () => ({ on: false }),
    "GET /api/v1/me/memory": () => ({ notes: [note({ id: "me_1", text: "I start at ten." })] }),
    "GET /api/v1/preferences": () => ({ personal: { use_personal_memory_in_projects: false } }),
  });
  try {
    render(<Window used={[{ label: "plan.md", detail: "Read" }]} />);
    await screen.findByText("I start at ten.");
    assert.deepEqual(groups(), [
      words.review,
      shared.level.session,
      "Launch",
      "Product",
      shared.level.workspace,
      "Writer in Launch",
      "Writer",
      shared.level.you,
      words.used,
    ]);
    // The first one waiting is shown: its old words and its new ones, by its level.
    const change = within(pane().getByTestId("memory-change"));
    assert.equal(change.getByText("Launch is in May.").tagName, "DEL");
    assert.equal(change.getByText("Launch is in June.").tagName, "INS");
    assert.equal(pane().getByTestId("memory-reach").textContent, words.reach.project("Launch"));
    // Nobody writes a new memory here.
    assert.equal(screen.queryByRole("textbox"), null);

    fireEvent.click(screen.getByText("Short sentences."));
    assert.equal(pane().getByTestId("memory-reach").textContent, words.reach.agentOff("Writer"));
    assert.equal(pane().queryByRole("button", { name: words.forget }), null, "only to be read");
    fireEvent.click(screen.getByText("I start at ten."));
    assert.equal(pane().getByTestId("memory-reach").textContent, words.reach.youNotHere);
    assert.ok(pane().getByRole("button", { name: words.edit }));
  } finally {
    restore();
  }
});

test("a proposal is decided at its own level, and the next one waiting is shown", async () => {
  let notes = [
    note({ id: "p_1", text: "First.", status: "pending" }),
    note({ id: "p_2", text: "Second.", status: "pending" }),
    note({ id: "p_3", text: "Kept." }),
  ];
  let changes = 0;
  const { seen, restore } = stubFetch({
    ...quiet,
    [`GET ${path}`]: () => ({ notes, can_write: true }),
    [`POST ${path}/approve`]: (body) => {
      const { ids } = body as { ids: string[] };
      notes = notes.map((n) => (ids.includes(n.id) ? { ...n, status: "approved" as const } : n));
      return { approved: ids.length };
    },
    [`DELETE ${path}/p_2`]: () => {
      notes = notes.filter((n) => n.id !== "p_2");
      return undefined;
    },
  });
  try {
    render(<Window onChanged={() => changes++} />);
    await screen.findAllByText("First.");
    const pair = pane().getAllByRole("button", { name: /^(Decline|Approve): / });
    assert.deepEqual(
      pair.map((b) => b.textContent),
      ["Decline", "Approve"],
      "yes is at the end",
    );
    fireEvent.click(pane().getByRole("button", { name: /^Approve: / }));
    await pane().findByRole("button", { name: "Decline: Second." });
    assert.deepEqual(seen.find((s) => s.method === "POST")?.body, { ids: ["p_1"] });
    assert.equal(screen.getByRole("status").textContent, words.done.approved);
    fireEvent.click(pane().getByRole("button", { name: "Decline: Second." }));
    await waitFor(() => assert.equal(screen.queryByText("Second."), null));
    assert.equal(changes, 2);
    assert.ok(!groups().includes(words.review), "nothing waits any more");
    // A session's own memory can be forgotten, and the server keeps no way to correct it.
    assert.ok(pane().getByRole("button", { name: words.forget }));
    assert.equal(pane().queryByRole("button", { name: words.edit }), null);
  } finally {
    restore();
  }
});

test("a memory is corrected in place, and an unsaved correction is asked about", async () => {
  let text = "Launch is in May.";
  const ask = window.confirm;
  const { seen, restore } = stubFetch({
    ...quiet,
    [`GET ${path}`]: () => ({ notes: [], can_write: true }),
    "GET /api/v1/projects/launch": () => ({
      project: project({ notes: 1, actions: ["notes"] }),
      ancestors: [],
      children: [],
    }),
    "GET /api/v1/projects/launch/memory": () => ({ notes: [note({ id: "p_1", text })] }),
    "PUT /api/v1/projects/launch/memory/p_1": (body) => {
      text = (body as { text: string }).text;
      return note({ id: "p_1", text });
    },
  });
  let closed = 0;
  let asked = 0;
  try {
    window.confirm = () => {
      asked++;
      return false;
    };
    render(<Window onClose={() => closed++} />);
    fireEvent.click(await screen.findByRole("button", { name: words.edit }));
    const box = screen.getByRole("textbox", { name: words.editing });
    const save = screen.getByRole("button", { name: shared.save }) as HTMLButtonElement;
    assert.equal(save.disabled, true, "there is nothing to save yet");
    fireEvent.change(box, { target: { value: "Launch is in June." } });
    fireEvent.click(screen.getByRole("button", { name: shared.close }));
    assert.deepEqual([asked, closed], [1, 0]);
    fireEvent.click(save);
    await waitFor(() => assert.equal(screen.queryByRole("textbox"), null));
    // What it is and when it expires are left as they are.
    assert.deepEqual(seen.find((s) => s.method === "PUT")?.body, { text: "Launch is in June." });
    assert.ok(pane().getByText("Launch is in June."));
    fireEvent.click(screen.getByRole("button", { name: shared.close }));
    assert.deepEqual([asked, closed], [1, 1]);
  } finally {
    window.confirm = ask;
    restore();
  }
});

test("a change that is refused says so and keeps the words written", async () => {
  const { restore } = stubFetch({
    ...quiet,
    [`GET ${path}`]: () => ({ notes: [note({})], can_write: true }),
    [`DELETE ${path}/m_1`]: () => new Response("{}", { status: 500 }),
  });
  try {
    render(<Window />);
    fireEvent.click(await screen.findByRole("button", { name: words.forget }));
    await screen.findByText(words.saveFailed);
    assert.ok(pane().getByText("We chose the blue design."));
  } finally {
    restore();
  }
});

test("History is one line that opens to each change's words, naming no one by address", async () => {
  const file = (head: string, text: string) => `---\nkind: fact\n${head}\n---\n${text}\n`;
  const versions: Record<string, string> = {
    "9": file(
      "by: kim@example.com\nreviewed_at: 2026-12-03T00:00:00Z\nedited_by: kim@example.com\nedited_at: 2026-12-03T00:00:00Z",
      "Launch is in June.",
    ),
    "4": file("by: kim@example.com\nreviewed_at: 2026-12-01T00:00:00Z", "Launch is in May."),
  };
  const { seen, restore } = stubFetch({
    ...quiet,
    [`GET ${path}`]: () => ({ notes: [], can_write: true }),
    "GET /api/v1/projects/launch": () => ({
      project: project({ notes: 1, actions: ["notes"] }),
      ancestors: [],
      children: [],
    }),
    "GET /api/v1/projects/launch/memory": () => ({
      notes: [
        note({
          id: "p_1",
          text: "Launch is in June.",
          by: "kim@example.com",
          by_name: "Kim",
          reviewed_at: "2026-12-03T00:00:00Z",
          edited_at: "2026-12-03T00:00:00Z",
        }),
      ],
    }),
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
  try {
    render(<Window />);
    const more = await screen.findByRole("button", { name: words.history });
    assert.ok(
      !seen.some((s) => s.path.startsWith("/api/v1/memory/files")),
      "versions are read only once opened",
    );
    fireEvent.click(more);
    const history = within(await screen.findByTestId("memory-history"));
    assert.equal((await history.findByText("Launch is in May.")).tagName, "DEL");
    assert.equal(history.getByText("Launch is in June.").tagName, "INS");
    assert.match(history.getAllByRole("listitem")[0]?.textContent ?? "", /^Changed/);
    assert.match(history.getAllByRole("listitem").at(-1)?.textContent ?? "", /^Addedby Kim/);
    assert.equal(document.body.textContent?.includes("@example.com"), false);
  } finally {
    restore();
  }
});

test("a level the reader may not see is left out, and one that failed can be read again", async () => {
  let fail = true;
  const { restore } = stubFetch({
    ...quiet,
    [`GET ${path}`]: () =>
      fail ? new Response("{}", { status: 500 }) : { notes: [note({})], can_write: true },
    // The project is not the reader's to see.
    "GET /api/v1/projects/launch": () => new Response("{}", { status: 403 }),
  });
  try {
    render(<Window />);
    await screen.findByText(shared.failed);
    assert.equal(screen.queryByText(new RegExp(words.empty)), null, "a failure is not nothing");
    fail = false;
    fireEvent.click(screen.getByRole("button", { name: defaultCopy.retry }));
    await screen.findAllByText("We chose the blue design.");
    assert.equal(screen.queryByText(shared.failed), null);
    assert.deepEqual(groups(), [shared.level.session]);
  } finally {
    restore();
  }
});

test("with nothing kept it says who proposes, or that no memory agent is set", async () => {
  let management: MemoryFolder["management"] = "configured";
  const { restore } = stubFetch({
    ...quiet,
    [`GET ${path}`]: () => ({ notes: [], can_write: true }),
    "GET /api/v1/library/memory": () => ({ folders: [folder({ management })] }),
  });
  try {
    render(<Window />);
    assert.ok((await screen.findAllByText(`${words.empty}. ${words.emptyHint}`)).length > 0);
    cleanup();
    management = "disabled";
    render(<Window />);
    const [link] = await screen.findAllByRole("link", { name: words.setAgent });
    assert.ok(link?.getAttribute("href"));
  } finally {
    restore();
  }
});
