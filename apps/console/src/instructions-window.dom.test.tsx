import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { Revision } from "./api.ts";
import { stubFetch } from "./dom.ts";
import { InstructionsWindow } from "./InstructionsWindow.tsx";
import { InstructionsRow } from "./SessionSections.tsx";

const words = defaultCopy.instructionsWindow;
const frame = defaultCopy.listWindow;

afterEach(() => cleanup());

const list = (over: HTMLElement) => within(over).getByRole("navigation", { name: words.title });
const lines = (over: HTMLElement) =>
  [...list(over).querySelectorAll("[data-item]")].map((el) => el.textContent);
const detail = (over: HTMLElement) => within(within(over).getByTestId("list-window-detail"));
const pick = async (over: HTMLElement, name: RegExp) =>
  fireEvent.click(await within(list(over)).findByRole("button", { name }));

const project = (name: string, instructions: string, actions: string[]) => ({
  project: { name, title: name, version: 3, path: [], instructions, actions },
});
const agent = (name: string, rev: number, prompt: string) =>
  ({ rev, spec: { name, system_prompt: prompt, model: "m" } }) as unknown as Revision;

/** A workspace, a project in it, and two agents, one of which keeps Always skills. */
function server(more: Parameters<typeof stubFetch>[0] = {}) {
  let writer = agent("writer", 4, "Write briefly.");
  return stubFetch({
    "GET /api/v1/projects/~": () => project("", "Answer in English.", []),
    "GET /api/v1/projects/Launch": () => project("Launch", "Never promise dates.", ["edit"]),
    "PATCH /api/v1/projects/Launch": () => project("Launch", "", ["edit"]).project,
    "GET /api/v1/agents": () => ({
      agents: [writer, agent("reviewer", 2, "Check every claim."), agent("guide", 1, "Route.")],
      builtin: ["guide"],
    }),
    "GET /api/v1/library/memory": (_body, query) => ({
      folders: [{ id: query.get("selected"), title: "", can_write: true }],
    }),
    "GET /api/v1/agents/writer/skills": () => ({ version: 0, agent_revision: 4, skills: [] }),
    "GET /api/v1/agents/reviewer/skills": () => ({
      version: 1,
      agent_revision: 2,
      skills: [{ id: "sk_1", version: 1 }],
    }),
    "PUT /api/v1/agents/writer": (body) => {
      writer = { ...writer, rev: 5, spec: (body as { spec: Revision["spec"] }).spec ?? body };
      return writer;
    },
    ...more,
  });
}

const places = [
  { name: "", title: "Humagen" },
  { name: "Launch", title: "Launch" },
];

test("Instructions is a plain row that opens a window on what a session is told, from the workspace down", async () => {
  const { seen, restore } = server();
  try {
    render(
      <ul>
        <InstructionsRow sources={{ places, agents: ["writer", "reviewer", "guide"] }} />
      </ul>,
    );
    const row = screen.getByTestId("panel-instructions");
    assert.equal(row.textContent, "Instructions");
    assert.equal(row.getAttribute("aria-haspopup"), "dialog");
    assert.equal(seen.length, 0, "nothing is read until it is opened");
    fireEvent.click(row);
    const over = await screen.findByRole("dialog", { name: words.title });
    await waitFor(() =>
      assert.deepEqual(lines(over), ["Humagen", "Launch", "Writer", "Reviewer", "Guide"]),
    );

    assert.deepEqual(
      [...list(over).querySelectorAll("h3")].map((el) => el.textContent),
      [words.projects, words.agents],
    );

    // The workspace's are not the reader's to change; the project's are.
    assert.equal(detail(over).getByTestId("detail-text").textContent, "Answer in English.");
    assert.equal(detail(over).queryByRole("button", { name: frame.edit }), null);
    await pick(over, /Launch/);
    assert.ok(detail(over).getByText(words.inProject("Launch")));
    fireEvent.click(detail(over).getByRole("button", { name: frame.edit }));
    const field = detail(over).getByRole<HTMLTextAreaElement>("textbox", { name: words.field });
    assert.equal(field.maxLength, 4000);
    // Clearing them is a change like any other.
    fireEvent.change(field, { target: { value: "" } });
    fireEvent.click(detail(over).getByRole("button", { name: frame.save }));
    await waitFor(() => {
      const put = seen.find((s) => s.method === "PATCH")?.body as
        | { instructions?: string; version: number }
        | undefined;
      assert.ok(put && !put.instructions, "the server clears what is left out");
      assert.equal(put?.version, 3, "from the version read");
    });
  } finally {
    restore();
  }
});

test("an agent's instructions are saved as a new revision; a built-in's are read, and one with Always skills on its page", async () => {
  const { seen, restore } = server();
  try {
    render(
      <InstructionsWindow
        open
        hint={words.sessionHint}
        places={[]}
        agents={["writer", "reviewer", "guide"]}
        onClose={() => {}}
      />,
    );
    const over = await screen.findByRole("dialog", { name: words.title });
    await pick(over, /Writer/);
    assert.ok(detail(over).getByText(words.revision(4)));
    fireEvent.click(detail(over).getByRole("button", { name: frame.edit }));
    fireEvent.change(detail(over).getByRole("textbox"), { target: { value: "Write plainly." } });
    fireEvent.click(detail(over).getByRole("button", { name: frame.save }));
    await detail(over).findByText(words.revision(5));
    assert.match(
      JSON.stringify(seen.find((s) => s.method === "PUT")?.body),
      /"system_prompt":"Write plainly\."/,
    );
    assert.equal(detail(over).getByTestId("detail-text").textContent, "Write plainly.");

    await pick(over, /Reviewer/);
    assert.equal(detail(over).queryByRole("button", { name: frame.edit }), null);
    assert.match(
      detail(over).getByRole("link", { name: words.editOnPage }).getAttribute("href") ?? "",
      /\/agents\/reviewer/,
    );
    await pick(over, /Guide/);
    assert.ok(detail(over).getByText(words.builtin));
    assert.equal(detail(over).queryByRole("button", { name: frame.edit }), null);
    assert.equal(detail(over).queryByRole("link"), null);
  } finally {
    restore();
  }
});

test("one with none is listed for whoever may write it, and is left out for anyone else", async () => {
  const none = (actions: string[]) => () => project("Launch", "", actions);
  const first = server({ "GET /api/v1/projects/Launch": none(["edit"]) });
  const at = { open: true, hint: "", onClose: () => {}, places };
  render(<InstructionsWindow {...at} />);
  let over = await screen.findByRole("dialog", { name: words.title });
  await pick(over, /Launch/);
  assert.equal(detail(over).getByTestId("detail-text").textContent, words.noneYet);
  assert.ok(detail(over).getByRole("button", { name: words.add }));
  first.restore();
  cleanup();

  const second = server({ "GET /api/v1/projects/Launch": none([]) });
  try {
    render(<InstructionsWindow {...at} />);
    over = await screen.findByRole("dialog", { name: words.title });
    await waitFor(() => assert.deepEqual(lines(over), ["Humagen"]));
  } finally {
    second.restore();
  }
});

test("how the reader asked to be briefed is listed as theirs, and saved with the rest of their preferences", async () => {
  let personal = { briefing: "Lead with the answer.", use_personal_memory_in_projects: true };
  const preferences = () => ({
    display_name: "Kim",
    theme: "light",
    accent: "workspace",
    pinned: [],
    muted: [],
    muted_suggestions: [],
    personal,
  });
  const { seen, restore } = server({
    "GET /api/v1/preferences": preferences,
    "PATCH /api/v1/preferences": (body) => {
      personal = (body as { personal: typeof personal }).personal;
      return preferences();
    },
  });
  try {
    render(<InstructionsWindow open reader hint="" places={places} onClose={() => {}} />);
    const over = await screen.findByRole("dialog", { name: words.title });
    await waitFor(() => assert.deepEqual(lines(over), ["Humagen", "Launch", "You"]));
    await pick(over, /You/);
    assert.ok(detail(over).getByText(words.toYou));
    fireEvent.click(detail(over).getByRole("button", { name: frame.edit }));
    const field = detail(over).getByRole<HTMLTextAreaElement>("textbox", { name: words.field });
    assert.equal(field.maxLength, 500);
    fireEvent.change(field, { target: { value: "Bullets only." } });
    fireEvent.click(detail(over).getByRole("button", { name: frame.save }));
    await waitFor(() =>
      assert.equal(detail(over).getByTestId("detail-text").textContent, "Bullets only."),
    );
    assert.deepEqual(
      seen.find((s) => s.path === "/api/v1/preferences" && s.method === "PATCH")?.body,
      {
        display_name: "Kim",
        theme: "light",
        accent: "workspace",
        personal: { briefing: "Bullets only.", use_personal_memory_in_projects: true },
      },
    );
  } finally {
    restore();
  }
});

test("a project's page does not list the reader's own", async () => {
  const { seen, restore } = server();
  try {
    render(<InstructionsWindow open hint="" places={places} onClose={() => {}} />);
    const over = await screen.findByRole("dialog", { name: words.title });
    await waitFor(() => assert.deepEqual(lines(over), ["Humagen", "Launch"]));
    assert.ok(!seen.some((s) => s.path === "/api/v1/preferences"));
  } finally {
    restore();
  }
});
