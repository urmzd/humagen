import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { useState } from "react";
import { crew, keepCrew } from "./agentJobs.ts";
import type { Corpus, CorpusMember, CorpusMemberRef, Revision, Source } from "./api.ts";
import { CorpusSetup } from "./CorpusSetup.tsx";
import { stubFetch } from "./dom.ts";
import { href, parse, type Route } from "./route.ts";

const words = defaultCopy.corpora;
const ask = words.setup;
const guide = defaultCopy.getStarted;
const at = "2026-12-01T00:00:00Z";

let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  cleanup();
  net?.restore();
  net = undefined;
});

const agent = (name: string, over: Partial<Revision> = {}, tools: string[] = []): Revision => ({
  rev: 2,
  spec: { name, provider: "offline", model: "offline", system_prompt: ".", tools },
  created_at: at,
  created_by: "ada",
  hash: name,
  ...over,
});
const builtIn = { package: { name: "built-in", version: "1", latest: "1" } };
const source = (name: string): Source => ({
  name,
  documents: 1,
  passages: 1,
  excluded: 0,
  variants: [],
  updated_at: at,
});

/** The guide as App draws it, on a server that keeps what it is sent. */
function open(
  opts: {
    at?: Extract<Route, { page: "corpus-setup" }>;
    kept?: Partial<Corpus>;
    can?: string[];
    agents?: Revision[];
    routes?: Parameters<typeof stubFetch>[0];
  } = {},
) {
  let kept: Corpus = {
    name: "hr-policies",
    title: "HR policies",
    owner: "ada",
    readers: [],
    members: [],
    agents: [],
    label: "internal",
    links: "isolated",
    created_at: at,
    updated_at: at,
    version: 1,
    mine: true,
    ...opts.kept,
  };
  const save = (change: object) => {
    kept = { ...kept, ...change, version: kept.version + 1 };
    return kept;
  };
  net = stubFetch({
    "POST /api/v1/corpora": (body) => save(body as object),
    "GET /api/v1/corpora/hr-policies": () => kept,
    "PATCH /api/v1/corpora/hr-policies": (body) => {
      const { version: _, ...change } = body as Partial<Corpus>;
      return save(change);
    },
    "POST /api/v1/corpora/hr-policies/members": (body) => {
      const member: CorpusMember = {
        ...(body as CorpusMemberRef),
        holds: "files",
        provider: "manual",
        items: 1,
        status: "ready",
      };
      return save({ members: [...kept.members, member] });
    },
    "GET /api/v1/corpora/hr-policies/search": () => ({
      hits: [
        {
          corpus: "hr-policies",
          member: { kind: "source", name: "handbook" },
          holds: "files",
          title: "Leave policy",
          text: "Five days carry over.",
          index: 0,
        },
      ],
      warnings: [],
      citations: [],
    }),
    "POST /api/v1/knowledge": (body) => body,
    "POST /api/v1/knowledge/hr-policies-files/documents": (body) => body,
    "GET /api/v1/catalog": () => ({ connectors: [], entries: [] }),
    "GET /api/v1/projects": () => ({ projects: [], next: null }),
    "GET /api/v1/people": () => ({ people: [], next: null }),
    "PUT /api/v1/agents/humagen": (body) => body,
    ...opts.routes,
  });
  const went: Route[] = [];
  function Shell() {
    const [route, setRoute] = useState<Route>(opts.at ?? { page: "corpus-setup" });
    if (route.page !== "corpus-setup") return <p>{route.page}</p>;
    return (
      <CorpusSetup
        {...route}
        sources={[source("handbook")]}
        agents={opts.agents ?? [agent("humagen", builtIn)]}
        can={(p) => (opts.can ?? ["knowledge:write", "agents:write"]).includes(p)}
        onNavigate={(to) => {
          went.push(to);
          setRoute(to);
        }}
        onSourcesChanged={() => {}}
        onAgentsChanged={() => {}}
      />
    );
  }
  render(<Shell />);
  return { went, kept: () => kept };
}

const asks = (title: string) => screen.findByRole("heading", { level: 1, name: title });
const press = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
const wrote = () => (net?.seen ?? []).filter((r) => r.method !== "GET");
const dots = () =>
  [...document.querySelectorAll("[data-step] button")].map((b) => b.getAttribute("aria-label"));

test("the guide asks one question a screen, makes it on the first Continue, and ends on its page", async () => {
  const { went, kept } = open();
  await asks(ask.name.ask);
  assert.equal(screen.getAllByRole("heading").length, 1, "one question");
  assert.deepEqual(dots(), [], "nothing else can be asked before it is made");
  assert.ok((screen.getByRole("button", { name: guide.proceed }) as HTMLButtonElement).disabled);
  fireEvent.change(screen.getByRole("textbox", { name: ask.name.label }), {
    target: { value: "HR policies" },
  });
  press(guide.proceed);

  await asks(ask.readers.ask);
  assert.deepEqual(wrote()[0]?.body, {
    name: "hr-policies",
    title: "HR policies",
    description: "",
    readers: [],
  });
  assert.equal(href(went.at(-1) as Route), "/knowledge-setup/hr-policies/readers");
  assert.deepEqual(dots(), [
    "Name, Done",
    "Readers, Not done",
    "Sensitivity, Not done",
    "Sources, Not done",
    "Agents, Not done",
  ]);
  fireEvent.click(screen.getByRole("radio", { name: new RegExp(`^${words.form.workspace}`) }));
  press(guide.proceed);

  await asks(ask.label.ask);
  assert.deepEqual(kept().readers, [{ kind: "workspace" }]);
  assert.ok(
    (screen.getByRole("radio", { name: /^Internal/ }) as HTMLInputElement).checked,
    "the usual answer is picked",
  );
  press(guide.proceed);

  await asks(ask.sources.ask);
  fireEvent.click(screen.getByRole("checkbox", { name: /^handbook/ }));
  press(guide.proceed);

  await asks(ask.agents.ask);
  assert.deepEqual(
    kept().members.map((m) => m.name),
    ["handbook"],
  );
  assert.ok(screen.getByText(ask.agents.builtIn), "says once what changing a built-in agent costs");
  fireEvent.click(screen.getByRole("checkbox"));
  press(guide.proceed);

  await asks(ask.search.ask);
  const given = wrote().find((r) => r.path === "/api/v1/agents/humagen")?.body as {
    spec: { tools: string[] };
  };
  assert.deepEqual(given.spec.tools, ["corpus_search"], "it is given the tool with the grant");
  assert.deepEqual(kept().agents, ["humagen"]);
  fireEvent.change(screen.getByRole("textbox", { name: ask.search.label }), {
    target: { value: "carry over" },
  });
  press(ask.search.action);
  assert.ok(await screen.findByText("Five days carry over."));
  press(ask.search.finish);
  await screen.findByText("corpus");
  assert.deepEqual(went.at(-1), { page: "corpus", name: "hr-policies", tab: "sources" });
});

test("files are uploaded on a screen of their own, and the list then shows them ticked", async () => {
  open({ at: { page: "corpus-setup", name: "hr-policies", step: "sources" } });
  await asks(ask.sources.ask);
  press(ask.sources.connectOne(ask.sources.yours));
  await asks(ask.sources.files);
  fireEvent.change(document.querySelector('input[type="file"]') as HTMLInputElement, {
    target: { files: [new File(["Five days"], "leave.md", { type: "text/markdown" })] },
  });
  await screen.findByText("leave.md");
  press(guide.proceed);
  const row = await screen.findByRole("checkbox", { name: /^hr-policies-files/ });
  assert.ok((row as HTMLInputElement).checked);
  await asks(ask.sources.ask);
  press(guide.proceed);
  await asks(ask.agents.ask);
});

test("files that cannot be read are said before the guide moves on", async () => {
  open({ at: { page: "corpus-setup", name: "hr-policies", step: "sources", part: "manual" } });
  await asks(ask.sources.files);
  fireEvent.change(document.querySelector('input[type="file"]') as HTMLInputElement, {
    target: { files: [new File(["a\u0000b"], "logo.png")] },
  });
  await screen.findByText("logo.png");
  press(guide.proceed);
  assert.ok(await screen.findByText(ask.sources.skipped("logo.png is not a text file")));
  press(guide.proceed);
  await asks(ask.sources.ask);
});

test("someone who may not change agents is told which cannot search yet, and changes none", async () => {
  const { kept } = open({
    at: { page: "corpus-setup", name: "hr-policies", step: "agents" },
    can: ["knowledge:write"],
  });
  await asks(ask.agents.ask);
  assert.ok(screen.getByText(ask.agents.needsAdmin));
  fireEvent.click(screen.getByRole("checkbox"));
  press(guide.proceed);
  await waitFor(() => assert.deepEqual(kept().agents, ["humagen"]));
  assert.ok(!wrote().some((r) => r.path.startsWith("/api/v1/agents/")));
});

test("agents are grouped by what picking one does, the one that answers first, without those that read for no one", async () => {
  // The jobs and names a server sends: its approver and housekeeper are `specialist`s.
  const before = { ...crew };
  const names = ["analyst", "approver", "housekeeper", "humagen"];
  keepCrew({
    builtin: names,
    jobs: {
      ...Object.fromEntries(names.map((name) => [name, "specialist" as const])),
      humagen: "coordinator",
    },
  });
  try {
    open({
      at: { page: "corpus-setup", name: "hr-policies", step: "agents" },
      agents: [
        ...names.map((name) => agent(name, builtIn)),
        agent("notes"),
        agent("finder", {}, ["corpus_search"]),
      ],
    });
    await asks(ask.agents.ask);
    const groups = screen
      .getAllByRole("region")
      .filter((group) => group.hasAttribute("aria-label"))
      .map((group) => [
        group.getAttribute("aria-label"),
        ...within(group)
          .getAllByRole("listitem")
          .map((row) => row.textContent),
      ]);
    assert.deepEqual(groups, [
      [ask.agents.ready, "Finder"],
      [ask.agents.given, "Notes"],
      [ask.agents.builtIn, "Humagen", "Analyst"],
    ]);
  } finally {
    keepCrew(before);
  }
});

test("the coordinator comes with the search and a warehouse's rows, so picking it changes no agent", async () => {
  const humagen = agent("humagen", builtIn, ["corpus_search", "corpus_query"]);
  const at = { page: "corpus-setup", name: "hr-policies", step: "agents" } as const;
  const { kept } = open({ at, agents: [humagen] });
  await asks(ask.agents.ask);
  assert.ok(screen.getByText(ask.agents.ready));
  fireEvent.click(screen.getByRole("checkbox"));
  press(guide.proceed);
  await waitFor(() => assert.deepEqual(kept().agents, ["humagen"]));
  assert.ok(!wrote().some((r) => r.path.startsWith("/api/v1/agents/")));
  cleanup();
  net?.restore();

  const warehouse: CorpusMember = {
    kind: "catalog",
    name: "sales",
    holds: "records",
    provider: "bigquery",
    items: 3,
    status: "ready",
  };
  const rows = open({ at, agents: [humagen], kept: { members: [warehouse] } });
  await asks(ask.agents.ask);
  assert.ok(screen.getByText(ask.agents.ready), "it reads a warehouse's rows too");
  fireEvent.click(screen.getByRole("checkbox"));
  press(guide.proceed);
  await waitFor(() => assert.deepEqual(rows.kept().agents, ["humagen"]));
  assert.ok(!wrote().some((r) => r.path.startsWith("/api/v1/agents/")));
  cleanup();
  net?.restore();

  // One without the tool is still given it, and what that costs is said first.
  const older = agent("humagen", builtIn, ["corpus_search"]);
  open({ at, agents: [older], kept: { members: [warehouse] } });
  await asks(ask.agents.ask);
  assert.ok(screen.getByText(ask.agents.builtIn), "reading rows takes a tool it does not have");
  fireEvent.click(screen.getByRole("checkbox"));
  press(guide.proceed);
  await waitFor(() => assert.ok(wrote().some((r) => r.path === "/api/v1/agents/humagen")));
  const put = wrote().find((r) => r.path === "/api/v1/agents/humagen");
  assert.deepEqual((put?.body as { spec: { tools: string[] } }).spec.tools, [
    "corpus_search",
    "corpus_query",
  ]);
});

test("a refused tool leaves the agent without the knowledge base, and says why", async () => {
  const { kept } = open({
    at: { page: "corpus-setup", name: "hr-policies", step: "agents" },
    routes: {
      "PUT /api/v1/agents/humagen": () =>
        new Response(JSON.stringify({ error: "the agent is set by a file" }), { status: 400 }),
    },
  });
  await asks(ask.agents.ask);
  fireEvent.click(screen.getByRole("checkbox"));
  press(guide.proceed);
  assert.ok(await screen.findByText("the agent is set by a file"));
  assert.deepEqual(kept().agents, []);
});

test("a taken name is given a suffix, so two can share a title", async () => {
  const names: string[] = [];
  open({
    routes: {
      "POST /api/v1/corpora": (body) => {
        const { name } = body as Corpus;
        names.push(name);
        return names.length === 1
          ? new Response(JSON.stringify({ error: "taken" }), { status: 409 })
          : { ...(body as Corpus), name: "hr-policies", members: [], version: 1, mine: true };
      },
    },
  });
  await asks(ask.name.ask);
  fireEvent.change(screen.getByRole("textbox", { name: ask.name.label }), {
    target: { value: "HR policies" },
  });
  press(guide.proceed);
  await asks(ask.readers.ask);
  assert.equal(names[0], "hr-policies");
  assert.match(names[1] ?? "", /^hr-policies-[a-z0-9]{6}$/);
});

test("made from a project's guide, its readers start as the project's people and it goes back there, picked", async () => {
  const { went } = open({ at: { page: "corpus-setup", name: "hr-policies", project: "Globex" } });
  await asks(ask.readers.ask);
  assert.ok(
    (screen.getByRole("radio", { name: new RegExp(`^${words.form.chosen}`) }) as HTMLInputElement)
      .checked,
  );
  press(guide.later);
  assert.deepEqual(went.at(-1), {
    page: "project-setup",
    name: "Globex",
    step: "context",
    part: "hr-policies",
  });
});

test("someone else's knowledge base is not set up: its page opens in its place", async () => {
  const { went } = open({
    at: { page: "corpus-setup", name: "hr-policies" },
    kept: { mine: false },
  });
  await screen.findByText("corpus");
  assert.deepEqual(went.at(-1), { page: "corpus", name: "hr-policies", tab: "sources" });
});

test("the guide's address keeps its screen and the project it was opened from", () => {
  for (const route of [
    { page: "corpus-setup" },
    { page: "corpus-setup", project: "" },
    { page: "corpus-setup", name: "setup", step: "sources", part: "drive", project: "Globex" },
  ] as Route[]) {
    const [path, query] = href(route).split("?");
    assert.deepEqual(parse(path ?? "", query ? `?${query}` : ""), route);
  }
});
