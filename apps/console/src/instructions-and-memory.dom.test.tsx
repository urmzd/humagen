import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { stubFetch } from "./dom.ts";
import { InstructionsAndMemory, SessionAtContext } from "./InstructionsAndMemory.tsx";
import { SessionWorkbench } from "./Workbench.tsx";

const words = defaultCopy.keptHere;
const at = "2026-12-20T09:00:00Z";
const note = (id: string, text: string, over = {}) => ({
  id,
  text,
  source: "person",
  status: "approved",
  kind: "fact",
  by: "ana",
  by_name: "Ana",
  at,
  ...over,
});
const layer = (kind: string, from: string, text: string) => ({
  kind,
  from,
  text,
  budget: 0,
  used: text.length,
  omitted: 0,
  preview_omitted: 0,
  sent: true,
  unit: "characters",
});

let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  cleanup();
  net?.restore();
  net = undefined;
});

async function open(canWrite = true) {
  let second = "pending";
  net = stubFetch({
    "GET /api/v1/projects/Launch/context": () => ({
      layers: [
        layer("platform_instructions", "1", "The product's own rules."),
        layer("workspace_instructions", "", "Say what you checked."),
        layer("project_instructions", "Launch", "The launch is in January."),
        layer("agent_instructions", "lead", "You lead."),
        layer("project_notes", "Launch", "A note is not an instruction."),
      ],
    }),
    "GET /api/v1/sessions/s_1/memory": () => ({
      notes: [
        note("n1", "Use staging keys."),
        note("n2", "Tell payments first.", { status: second }),
      ],
      can_write: true,
    }),
    "POST /api/v1/sessions/s_1/memory/approve": () => {
      second = "approved";
      return { approved: 1 };
    },
    "GET /api/v1/sessions/s_1/memory-use": () => ({
      isolated: true,
      conversation: [
        { kind: "person", self: true, dir: "/me", head: 1, files: 1 },
        { kind: "project", project: "Launch", dir: "/project", head: 1, files: 1 },
      ],
      session: [],
      runs: [],
      hidden: 2,
      more: false,
    }),
    "GET /api/v1/library/memory": () => ({
      folders: [
        {
          id: "project:Launch",
          scope: "project",
          owner: "Launch",
          title: "Launch",
          can_write: canWrite,
        },
        { id: "personal", scope: "personal", title: "Personal", can_write: true },
      ],
    }),
    "GET /api/v1/projects/Launch/memory": () => ({
      notes: [
        note("p1", "Traffic peaks at nine.", { expires_at: "2099-01-01T00:00:00Z", uses: 4 }),
        note("p2", "The old dashboard.", { expires_at: "2020-01-01T00:00:00Z" }),
      ],
    }),
    "GET /api/v1/me/memory": () => ({ notes: [note("me1", "Short answers.")] }),
    "GET /api/v1/preferences": () => ({ personal: { briefing: "Answer first.", remember: true } }),
    "PUT /api/v1/projects/Launch/memory/p1": () => note("p1", "Traffic peaks at ten."),
    "DELETE /api/v1/sessions/s_1/memory/n1": () => undefined,
  });
  render(
    <SessionAtContext.Provider value={{ thread: "s_1", project: "Launch", agent: "lead" }}>
      <ul>
        <InstructionsAndMemory thread="s_1" />
      </ul>
    </SessionAtContext.Provider>,
  );
  // Both rows are read: four places hold instructions, and the session keeps notes.
  await screen.findByText(words.places(4));
  await screen.findByTestId("panel-memory");
}
const dialog = () => within(screen.getByRole("dialog", { name: words.title }));
/** The pop-up on Instructions, from the first place under its row. */
function openInstructions() {
  fireEvent.click(screen.getByTestId("kept-instructions"));
  const [first] = screen.getAllByTestId("kept-instruction");
  assert.ok(first);
  fireEvent.click(first);
  return dialog();
}
/** The pop-up on Memory, from under the session's own notes. */
async function openMemory() {
  fireEvent.click(await screen.findByTestId("panel-memory"));
  fireEvent.click(screen.getByRole("button", { name: words.allMemory }));
  await waitFor(() => assert.ok(dialog().getByTestId("kept-note-detail")));
  return dialog();
}

test("Memory stays one row of the session's own notes, and the pop-up lists every place, nearest first", async () => {
  await open();
  fireEvent.click(screen.getByTestId("kept-instructions"));
  assert.deepEqual(
    screen.getAllByTestId("kept-instruction").map((r) => r.textContent),
    ["Workspace", "LaunchProject", "LeadAgent", "YouPersonal"],
  );
  assert.equal(
    (await screen.findByTestId("panel-memory")).textContent,
    "Memory1 kept, 1 to review",
  );
  const box = await openMemory();
  assert.deepEqual(
    box.getAllByRole("heading", { level: 3 }).map((h) => h.textContent),
    ["Session1 kept here", "LaunchProject1 kept here", "You1 kept here", "Session"],
  );
});

test("the pop-up shows each instruction with its scope, and leaves the product's own rules out", async () => {
  await open();
  const box = openInstructions();
  assert.equal(box.queryByText("The product's own rules."), null);
  assert.ok(box.getByText(words.ownRules));
  fireEvent.click(box.getByRole("button", { name: /^Launch/ }));
  const detail = within(box.getByTestId("kept-instruction-detail"));
  assert.ok(detail.getByText("The launch is in January."));
  assert.ok(detail.getByText(words.reaches.project));
  assert.equal(
    detail.getByRole("link", { name: "Open Launch" }).getAttribute("href"),
    "/projects/Launch",
  );
});

test("nothing says a note was sent, and an expired one says prompts and search leave it out", async () => {
  await open();
  const box = await openMemory();
  const detail = () => box.getByTestId("kept-note-detail");
  assert.equal(detail().dataset.state, "kept");
  assert.ok(within(detail()).getByText(words.limit));
  for (const [name, state] of [
    [/^Tell payments/, "proposed"],
    [/^The old dashboard/, "expired"],
  ] as const) {
    fireEvent.click(box.getByRole("button", { name }));
    assert.equal(detail().dataset.state, state);
    assert.ok(within(detail()).getByText(words.stateHint[state]));
    assert.equal(within(detail()).queryByText(words.facts.available), null);
  }
  assert.doesNotMatch(screen.getByRole("dialog").textContent ?? "", /\bsent\b/i);
  assert.ok(box.getByText(words.hidden(2)));
});

test("an edit sends the words alone, so the kind and the expiry stay as they were", async () => {
  await open();
  const box = await openMemory();
  fireEvent.click(box.getByRole("button", { name: /^Traffic peaks/ }));
  fireEvent.click(box.getByRole("button", { name: words.edit }));
  fireEvent.change(box.getByRole("textbox", { name: words.note }), {
    target: { value: "Traffic peaks at ten." },
  });
  fireEvent.click(box.getByRole("button", { name: words.save }));
  await waitFor(() => assert.ok(net?.seen.some((r) => r.method === "PUT")));
  const put = net?.seen.find((r) => r.method === "PUT");
  assert.equal(put?.path, "/api/v1/projects/Launch/memory/p1");
  assert.deepEqual(put?.body, { text: "Traffic peaks at ten." });
});

test("a session's note is deleted after a second press, and has no Edit, as it has no such route", async () => {
  await open();
  const box = await openMemory();
  assert.equal(box.queryByRole("button", { name: words.edit }), null);
  fireEvent.click(box.getByRole("button", { name: words.delete }));
  assert.ok(box.getByText(words.deleteAsk));
  assert.ok(!net?.seen.some((r) => r.method === "DELETE"), "nothing is deleted by the first press");
  fireEvent.click(box.getByRole("button", { name: words.delete }));
  await waitFor(() =>
    assert.ok(
      net?.seen.some((r) => r.method === "DELETE" && r.path === "/api/v1/sessions/s_1/memory/n1"),
    ),
  );
});

test("a reader who may not change a project's notes reads them and is offered nothing", async () => {
  await open(false);
  const box = await openMemory();
  fireEvent.click(box.getByRole("button", { name: /^Traffic peaks/ }));
  assert.ok(box.getByTestId("kept-note-detail").textContent?.includes("Traffic peaks at nine."));
  for (const name of [words.edit, words.delete])
    assert.equal(box.queryByRole("button", { name }), null);
});

test("a person's own note is said to reach only answers they alone read", async () => {
  await open();
  const box = await openMemory();
  fireEvent.click(box.getByRole("button", { name: /^Short answers/ }));
  assert.ok(box.getByText(words.noteReaches.person));
  assert.match(words.noteReaches.person, /only where you alone read the answer/);
});

test("a proposal approved in the pop-up is counted in the Memory row", async () => {
  await open();
  const box = await openMemory();
  fireEvent.click(box.getByRole("button", { name: /^Tell payments/ }));
  fireEvent.click(box.getByRole("button", { name: /^Approve/ }));
  await waitFor(() => assert.equal(screen.getByTestId("panel-memory").textContent, "Memory2 kept"));
});

test("Details draws Memory, Instructions and Context once each, and still once after the session updates", async () => {
  net = stubFetch({
    "GET /api/v1/me/background": () => ({ items: [] }),
    "GET /api/v1/sessions/s_1/memory": () => ({
      notes: [note("n1", "Use staging keys.")],
      can_write: true,
    }),
  });
  const said: string[] = [];
  const error = console.error;
  console.error = (...args: unknown[]) => said.push(String(args[0]));
  const run = (id: string) =>
    ({ id, agent: "lead", status: "completed", thread: "s_1", text: "", answer: "Done." }) as never;
  const details = (runs: never[]) => (
    <SessionAtContext.Provider value={{ thread: "s_1", project: "Launch", agent: "lead" }}>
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
    </SessionAtContext.Provider>
  );
  const sections = () => [
    ...["panel-memory", "kept-instructions"].map((id) => screen.queryAllByTestId(id).length),
    document.querySelectorAll('[data-section="context"]').length,
  ];
  try {
    const view = render(details([run("r1")]));
    await waitFor(() => assert.deepEqual(sections(), [1, 1, 1]));
    for (const runs of [
      ["r1", "r2"],
      ["r1", "r2", "r3"],
    ]) {
      view.rerender(details(runs.map(run)));
      await waitFor(() => assert.deepEqual(sections(), [1, 1, 1]));
    }
    assert.deepEqual(
      said.filter((line) => line.includes("same key")),
      [],
    );
  } finally {
    console.error = error;
  }
});
