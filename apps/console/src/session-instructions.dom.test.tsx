import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { ComponentProps } from "react";
import type { ProjectView } from "../../../packages/client/src/generated/types.ts";
import type { Preferences } from "./api.ts";
import { stubFetch } from "./dom.ts";
import { SessionInstructionsWindow } from "./SessionInstructionsWindow.tsx";

const shared = defaultCopy.sessionWindows;
const words = shared.instructions;

afterEach(() => cleanup());

const project = (over: Partial<ProjectView>): ProjectView =>
  ({
    name: "launch",
    title: "Launch",
    actions: ["edit"],
    version: 3,
    ...over,
  }) as ProjectView;
const layer = (text: string) => ({
  layers: [{ kind: "agent_instructions", from: "writer", text, preview_omitted: 0, sent: true }],
});
const preferences = {
  display_name: "Kim",
  theme: "dark",
  accent: "workspace",
  personal: { briefing: "Lead with the answer.", use_personal_memory_in_projects: true },
};

const Window = (props: Partial<ComponentProps<typeof SessionInstructionsWindow>>) => (
  <SessionInstructionsWindow open project="launch" agent="writer" onClose={() => {}} {...props} />
);
const pane = () => within(screen.getByTestId("window-pane"));
const levels = () => screen.getAllByTestId("instruction-level").map((l) => l.textContent);
const button = (name: string) => pane().getByRole("button", { name }) as HTMLButtonElement;

test("Instructions lists each level nearest first, and is written only where the reader may", async () => {
  const { restore } = stubFetch({
    "GET /api/v1/projects/launch": () => ({
      project: project({ instructions: "Ship in June.\nAsk Lena." }),
      ancestors: [project({ name: "", title: "Workspace", actions: [], instructions: "" })],
      children: [],
    }),
    "GET /api/v1/projects/launch/context": () => layer("You write briefs."),
    "GET /api/v1/preferences": () => preferences,
  });
  try {
    render(<Window />);
    await screen.findByText("You write briefs.");
    assert.deepEqual(levels(), [
      "LaunchShip in June.",
      `${shared.level.workspace}${words.none}`,
      "WriterYou write briefs.",
      `${shared.level.you}Lead with the answer.`,
    ]);
    const box = pane().getByRole("textbox", { name: "Launch" }) as HTMLTextAreaElement;
    assert.equal(box.value, "Ship in June.\nAsk Lena.");
    assert.equal(box.maxLength, 4000);
    fireEvent.click(screen.getByText(shared.level.workspace));
    assert.equal(pane().queryByRole("textbox"), null, "the workspace's are not theirs to change");
    fireEvent.click(screen.getByText("Writer"));
    assert.equal(pane().queryByRole("textbox"), null);
    assert.ok(pane().getByRole("link", { name: words.openAgent }).getAttribute("href"));
    fireEvent.click(screen.getByText(shared.level.you));
    assert.equal((pane().getByRole("textbox") as HTMLTextAreaElement).maxLength, 500);
    assert.equal(pane().getByTestId("instruction-reach").textContent, words.reach.you);
  } finally {
    restore();
  }
});

test("a draft stays with its level, saves with the project's version, and is asked about on closing", async () => {
  const ask = window.confirm;
  let asked = 0;
  let closed = 0;
  const { seen, restore } = stubFetch({
    "GET /api/v1/projects/launch": () => ({
      project: project({ instructions: "Ship in June." }),
      ancestors: [],
      children: [],
    }),
    "PATCH /api/v1/projects/launch": (body) =>
      project({ ...(body as Partial<ProjectView>), version: 4 }),
    "GET /api/v1/preferences": () => preferences,
  });
  try {
    window.confirm = () => {
      asked++;
      return false;
    };
    render(<Window agent={undefined} onClose={() => closed++} />);
    const box = await screen.findByRole("textbox", { name: "Launch" });
    assert.equal(button(shared.save).disabled, true);
    fireEvent.change(box, { target: { value: "Ship in July." } });
    fireEvent.click(screen.getByText(shared.level.you));
    assert.equal(button(shared.save).disabled, true, "the other level has no change");
    fireEvent.click(screen.getByText("Launch"));
    assert.equal((pane().getByRole("textbox") as HTMLTextAreaElement).value, "Ship in July.");
    fireEvent.click(screen.getByRole("button", { name: shared.close }));
    assert.deepEqual([asked, closed], [1, 0]);
    fireEvent.click(button(shared.save));
    await waitFor(() => assert.equal(button(shared.save).disabled, true));
    const put = seen.find((s) => s.method === "PATCH")?.body as Partial<ProjectView>;
    assert.equal(put.instructions, "Ship in July.");
    assert.equal(put.version, 3);
    fireEvent.click(screen.getByRole("button", { name: shared.close }));
    assert.deepEqual([asked, closed], [1, 1]);
  } finally {
    window.confirm = ask;
    restore();
  }
});

test("the reader's own go back with the rest of their preferences as they are now", async () => {
  let held: Preferences | undefined;
  const hear = (event: Event) => {
    held = (event as CustomEvent<Preferences>).detail;
  };
  window.addEventListener("humagen:preferences", hear);
  let now = preferences;
  const { seen, restore } = stubFetch({
    "GET /api/v1/preferences": () => now,
    "PATCH /api/v1/preferences": (body) => body,
  });
  try {
    render(<Window agent={undefined} />);
    const box = await screen.findByRole("textbox", { name: shared.level.you });
    // Changed in another tab since the window opened.
    now = { ...preferences, theme: "light" };
    fireEvent.change(box, { target: { value: "Bullets only." } });
    fireEvent.click(button(shared.save));
    await waitFor(() => assert.equal(held?.personal?.briefing, "Bullets only."));
    assert.deepEqual(seen.find((s) => s.method === "PATCH")?.body, {
      display_name: "Kim",
      theme: "light",
      accent: "workspace",
      personal: { briefing: "Bullets only.", use_personal_memory_in_projects: true },
    });
  } finally {
    window.removeEventListener("humagen:preferences", hear);
    restore();
  }
});

test("a save that is refused says why and keeps what was written", async () => {
  const { restore } = stubFetch({
    "GET /api/v1/projects/launch": () => ({
      project: project({ instructions: "" }),
      ancestors: [],
      children: [],
    }),
    "PATCH /api/v1/projects/launch": () =>
      new Response(JSON.stringify({ error: "the project changed" }), { status: 409 }),
  });
  try {
    render(<Window agent={undefined} />);
    fireEvent.change(await screen.findByRole("textbox", { name: "Launch" }), {
      target: { value: "Ship in July." },
    });
    fireEvent.click(button(shared.save));
    await pane().findByText(/project changed/);
    assert.equal((pane().getByRole("textbox") as HTMLTextAreaElement).value, "Ship in July.");
  } finally {
    restore();
  }
});
