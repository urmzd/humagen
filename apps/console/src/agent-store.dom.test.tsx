import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { AgentStore } from "./AgentStore.tsx";
import { builtinPackage, having } from "./builtin.fixtures.ts";
import type { StoreAgent, StorePackage } from "./builtin.ts";
import { PARTS } from "./builtin.ts";
import { builtinAgent } from "./builtinNames.ts";
import { stubFetch } from "./dom.ts";

const words = defaultCopy.agentStore;
const { toolEffects } = defaultCopy.agentSetup;
const INSTALL = "POST /api/v1/store/packages/built-in/install";
const REMOVE = "DELETE /api/v1/store/packages/built-in";

let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  cleanup();
  net?.restore();
  net = undefined;
});

/** A server that keeps which agents the workspace has, as the platform does. */
function server(
  start: StorePackage,
  over: Record<string, (body: unknown, q: URLSearchParams) => unknown> = {},
) {
  let pkg = start;
  net = stubFetch({
    "GET /api/v1/store/packages": () => ({ packages: [pkg] }),
    [INSTALL]: (_, q) => {
      const added = q.getAll("agent").length ? q.getAll("agent") : pkg.missing;
      pkg = having(pkg, added);
      return { package: pkg, added };
    },
    [REMOVE]: (_, q) => {
      const retired = q.getAll("agent");
      const gone = { installed: false, customized: false };
      pkg = having(pkg, [], Object.fromEntries(retired.map((n) => [n, gone])));
      return { package: pkg, retired, customized: [] };
    },
    ...over,
  });
  return net;
}

const started = ["humagen", "approver", "housekeeper"];
const open = (props: Partial<Parameters<typeof AgentStore>[0]> = {}) =>
  render(<AgentStore canWrite {...props} />);
const row = (name: string) => {
  const el = document.querySelector(`[data-store-item="${name}"]`);
  assert.ok(el, `@${name} is listed`);
  return el as HTMLElement;
};
/** Opens a row's ⋮ and presses one of its items, by the name people see the agent by. */
const choose = (shown: string, item: string) => {
  fireEvent.click(screen.getByRole("button", { name: `More for ${shown}` }));
  fireEvent.click(screen.getByRole("menuitem", { name: item }));
};
/** The changes asked for, each with its query. */
const asked = () => net?.seen.filter((r) => r.method !== "GET").map((r) => `${r.method} ${r.path}`);

test("Agent Store: every agent in one list, by what it is for, and none is there until it is added", async () => {
  server(builtinPackage());
  open();
  assert.ok(await screen.findByText(words.count(0, 10)));
  assert.ok(screen.getByRole("heading", { level: 1, name: words.title }));
  const parts = Object.fromEntries(
    [...document.querySelectorAll<HTMLElement>("[data-part]")].map((section) => [
      section.dataset.part,
      [...section.querySelectorAll<HTMLElement>("[data-store-item]")].map(
        (li) => li.dataset.storeItem,
      ),
    ]),
  );
  assert.deepEqual(Object.keys(parts), [...PARTS]);
  assert.deepEqual(parts.coordinator, ["humagen"]);
  assert.deepEqual(parts.recommended, ["approver", "housekeeper"]);
  assert.equal(parts.optional?.length, 7);
  // What the code agent calls comes along with it; the coordinator calls whichever is there.
  assert.ok(
    within(row("coder")).getByText(
      words.brings(["Security Reviewer", "Architect Reviewer", "QA Reviewer"]),
    ),
  );
  assert.equal(within(row("humagen")).queryByText(/Comes with/), null);
  assert.deepEqual(asked(), [], "nothing is added by opening the page");
});

test("Agent Store: one agent is added and removed by itself, and the agents are read again", async () => {
  let changed = 0;
  server(having(builtinPackage(), started));
  open({ onChanged: () => changed++ });
  fireEvent.click(await screen.findByRole("button", { name: words.addNamed("Writer") }));
  assert.ok(await screen.findByText(words.addedNote(["Writer"])));
  assert.equal(changed, 1);
  assert.ok(within(row("writer")).getByText(words.added));

  choose("Writer", words.remove);
  assert.ok(screen.getByText(words.removeQuestion("Writer", false)));
  assert.deepEqual(asked(), [`${INSTALL}?agent=writer`], "it is asked first");
  fireEvent.click(within(row("writer")).getByRole("button", { name: words.remove }));
  assert.ok(await screen.findByText(words.removedNote(["Writer"])));
  assert.equal(changed, 2);
  assert.ok(screen.getByRole("button", { name: words.addNamed("Writer") }));
  assert.deepEqual(asked(), [`${INSTALL}?agent=writer`, `${REMOVE}?agent=writer`]);
});

test("Agent Store: Add All adds the rest in one request that names none", async () => {
  server(having(builtinPackage(), started));
  open();
  fireEvent.click(await screen.findByRole("button", { name: words.addAll }));
  await waitFor(() => assert.equal(screen.queryByRole("button", { name: words.addAll }), null));
  assert.equal(document.querySelectorAll('[aria-label^="Add "]').length, 0);
  assert.deepEqual(asked(), [INSTALL]);
});

test("Agent Store: removing an agent changed here says so, and removes it all the same", async () => {
  let forced: string | null = null;
  const start = having(builtinPackage(), started, { housekeeper: { customized: true } });
  server(start, {
    [REMOVE]: (_, q) => {
      forced = q.get("force");
      return { package: start, retired: ["housekeeper"], customized: ["housekeeper"] };
    },
  });
  open();
  await screen.findByRole("button", { name: "Housekeeper" });
  choose("Housekeeper", words.remove);
  assert.ok(within(row("housekeeper")).getByText(words.changed));
  assert.ok(screen.getByText(words.removeQuestion("Housekeeper", true)));
  fireEvent.click(within(row("housekeeper")).getByRole("button", { name: words.remove }));
  await waitFor(() => assert.equal(forced, "true"));
});

test("Agent Store: a taken name and an agent no model can run say why, and cannot be added", async () => {
  const held: Record<string, Partial<StoreAgent>> = {
    writer: { taken: true },
    analyst: { model_issue: "No configured model can use tools." },
  };
  server(having(builtinPackage(), started, held));
  open();
  await screen.findByRole("button", { name: words.addNamed("Coder") });
  assert.ok(within(row("writer")).getByText(words.nameTaken));
  assert.ok(within(row("writer")).getByText(words.taken));
  assert.ok(within(row("analyst")).getByText(words.noModel));
  assert.ok(within(row("analyst")).getByText("No configured model can use tools."));
  assert.equal(screen.queryByRole("button", { name: words.addNamed("Writer") }), null);
  assert.equal(screen.queryByRole("button", { name: words.addNamed("Analyst") }), null);
});

test("Agent Store: a refusal is said, and the list is read again", async () => {
  server(having(builtinPackage(), started), {
    [INSTALL]: () =>
      new Response(JSON.stringify({ error: "@writer is one of this workspace's own agents" }), {
        status: 409,
        headers: { "content-type": "application/json" },
      }),
  });
  open();
  fireEvent.click(await screen.findByRole("button", { name: words.addNamed("Writer") }));
  assert.ok(await screen.findByText(/@writer is one of this workspace's own agents/));
  await waitFor(() => assert.equal(net?.seen.filter((r) => r.method === "GET").length, 2));
});

test("Agent Store: who may not write agents reads the list, and a server with none says so", async () => {
  server(having(builtinPackage(), started));
  open({ canWrite: false });
  assert.ok(await screen.findByText(words.count(3, 10)));
  assert.equal(screen.queryByRole("button", { name: /^Add/ }), null);
  fireEvent.click(screen.getByRole("button", { name: "More for Approver" }));
  assert.deepEqual(
    screen.getAllByRole("menuitem").map((item) => item.textContent),
    [words.openAgent],
    "it may be opened, not removed",
  );
  cleanup();
  net?.restore();
  net = stubFetch({ "GET /api/v1/store/packages": () => ({ packages: [] }) });
  open();
  assert.ok(await screen.findByText(words.empty));
});

test("Agent Store: a row opens the agent's details, with its model and tools written out", async () => {
  server(having(builtinPackage(), started));
  open();
  await screen.findByRole("button", { name: words.addNamed("Writer") });
  assert.doesNotMatch(row("writer").textContent ?? "", /file_write/, "the row leaves tools out");
  fireEvent.click(within(row("writer")).getByRole("button", { name: "Writer" }));
  const details = within(await screen.findByRole("dialog", { name: "Writer" }));
  assert.ok(details.getByText("@writer"));
  assert.ok(details.getByText(/anthropic \/ claude-sonnet-5-5, then openai/));
  // Its tools are named in words, under what each can do, as the platform says.
  const can = (effect: "read" | "write") =>
    within(details.getByRole("region", { name: toolEffects[effect].title }));
  assert.ok(can("read").getByText("Read Files"));
  assert.ok(can("write").getByText("Write Files"));
  assert.equal(details.queryByRole("region", { name: toolEffects.destructive.title }), null);
  assert.equal(details.queryByText(/file_write/), null, "no raw tool name");
  assert.equal(document.querySelector("details, summary"), null, "nothing is folded");
  // Added from its details, it is then opened from them.
  fireEvent.click(details.getByRole("button", { name: words.add }));
  fireEvent.click(await details.findByRole("link", { name: words.openAgent }));
  assert.equal(window.location.pathname, "/agents/writer");
  assert.deepEqual(asked(), [`${INSTALL}?agent=writer`]);
});

test("Agent Store: it is a page under Agents, with a way back and no line of explanation", async () => {
  server(having(builtinPackage(), started));
  open();
  await screen.findByText(words.count(3, 10));
  fireEvent.click(screen.getByRole("button", { name: defaultCopy.navigation.agents }));
  assert.equal(window.location.pathname, "/agents");
});

test("a workspace from before the rename has its built-in agents under their former names", () => {
  const has =
    (...names: string[]) =>
    (name: string) =>
      names.includes(name);
  assert.equal(builtinAgent("writer", has("writer", "humagen-writer")), "writer");
  assert.equal(builtinAgent("writer", has("humagen-writer")), "humagen-writer");
  assert.equal(builtinAgent("writer", has("humagen")), undefined);
  assert.equal(builtinAgent("lead", has("lead")), "lead");
});
