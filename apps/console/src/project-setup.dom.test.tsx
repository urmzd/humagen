import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import type { Channel, ProjectView, Revision, Schedule } from "./api.ts";
import { stubFetch } from "./dom.ts";
import { ProjectSetup } from "./ProjectSetup.tsx";
import { corpora, globex, globexDetail, projectView } from "./projects.fixtures.ts";
import type { Route } from "./route.ts";

const words = defaultCopy.projects.page;
const guide = defaultCopy.getStarted;

let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  cleanup();
  net?.restore();
  net = undefined;
});

const everything = [
  "runs:read",
  "knowledge:read",
  "schedules:read",
  "schedules:write",
  "clients:read",
  "clients:write",
];
const agents: Revision[] = [
  {
    rev: 1,
    spec: { name: "humagen", provider: "offline", model: "offline", system_prompt: "." },
    created_at: "2026-12-01T00:00:00Z",
    created_by: "ada",
    hash: "humagen",
  },
];
const weekly: Schedule = {
  name: "globex-weekly-update-1a2b3c4d",
  expression: "17 8 * * 1",
  agent: "humagen",
  text: "Draft this project's weekly update.",
  project: "Globex",
  description: "Weekly update",
  deliver: "project",
  agent_posts: "review",
};
const slack = { id: "acme", name: "Acme Slack", surface: "slack", status: "connected" };

/**
 * The guide as App draws it, on a server that keeps what it is sent: `went`
 * is every address it asks for, the last one the page it is on.
 */
function open(
  opts: {
    project?: Partial<ProjectView>;
    can?: string[];
    /** The Slack apps connected. */
    clients?: object[];
    corpora?: typeof corpora;
    routes?: Parameters<typeof stubFetch>[0];
    at?: Extract<Route, { page: "project-setup" }>;
  } = {},
) {
  let project: ProjectView = { ...globex, conversations: 0, ...opts.project };
  let attached: string[] = [];
  const files: string[] = [];
  const schedules: Schedule[] = [];
  const channels: Partial<Channel>[] = [];
  const tree = () => ({
    entries: files.map((path) => ({ path, size: 1 })),
    proposals: [],
    version: files.length,
    can_write: true,
  });
  net = stubFetch({
    "GET /api/v1/projects/Globex": () => ({ ...globexDetail, project }),
    "PATCH /api/v1/projects/Globex": (body) => {
      project = { ...project, ...(body as object), version: project.version + 1 };
      return project;
    },
    "GET /api/v1/projects/Globex/corpora": () => ({
      version: project.version,
      corpora: attached.map((name) => ({ name, sources: 1 })),
      given: [],
    }),
    "PUT /api/v1/projects/Globex/corpora": (body) => {
      attached = (body as { corpora: string[] }).corpora;
      return { version: project.version, corpora: attached.map((name) => ({ name })), given: [] };
    },
    "GET /api/v1/corpora": () => ({ corpora: opts.corpora ?? corpora }),
    "GET /api/v1/memory/files": tree,
    "PUT /api/v1/files/raw": (_, query) => {
      files.push(query.get("file") ?? "");
      return tree();
    },
    "GET /api/v1/schedules": () => ({
      schedules,
      presets: schedules.length ? [] : [{ kind: "weekly_update", schedule: weekly }],
    }),
    "POST /api/v1/schedules": (body) => {
      schedules.push({ paused: false, next: [], recent: [], ...(body as object) } as never);
      return body;
    },
    "GET /api/v1/projects/Globex/channels": () => ({ channels }),
    "POST /api/v1/projects/Globex/channels": (body) => {
      channels.push(body as Channel);
      return body;
    },
    "GET /api/v1/clients": () => ({ clients: opts.clients ?? [slack] }),
    ...opts.routes,
  });
  const went: Route[] = [];
  function Shell() {
    const [route, setRoute] = useState<Route>(opts.at ?? { page: "project-setup", name: "Globex" });
    if (route.page !== "project-setup") return <p>{route.page}</p>;
    return (
      <ProjectSetup
        {...route}
        workspaceName="Acme"
        agents={agents}
        can={(p) => (opts.can ?? everything).includes(p)}
        zone="America/Vancouver"
        onNavigate={(to) => {
          went.push(to);
          setRoute(to);
        }}
        onChanged={() => {}}
      />
    );
  }
  render(<Shell />);
  return { went };
}

/** The screen's one question. */
const asks = (title: string) => screen.findByRole("heading", { level: 1, name: title });
const press = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
const wrote = (method = "") =>
  (net?.seen ?? []).filter((r) => r.method !== "GET" && r.method.startsWith(method));
const dots = () =>
  [...document.querySelectorAll("[data-step] button")].map((b) => b.getAttribute("aria-label"));

test("a project's guide asks one question a screen, saves each on Continue, and ends on the project's page", async () => {
  const { went } = open();
  await asks(words.instructions.ask);
  assert.ok(screen.getByText("Globex"), "says which project it is setting up");
  assert.equal(screen.getAllByRole("heading").length, 1, "one question");
  assert.deepEqual(dots(), [
    "Instructions, Not done",
    "Knowledge bases, Not done",
    "Files, Not done",
    "Scheduled, Not done",
    "External references, Not done",
  ]);
  const next = () => screen.getByRole("button", { name: guide.proceed }) as HTMLButtonElement;
  assert.ok(next().disabled, "nothing to continue with yet");
  fireEvent.change(screen.getByRole("textbox", { name: "Instructions" }), {
    target: { value: "Never promise dates." },
  });
  press(guide.proceed);

  await asks(words.context.ask);
  const saved = wrote("PATCH")[0]?.body as { instructions: string; version: number };
  assert.equal(saved.instructions, "Never promise dates.");
  assert.equal(saved.version, globex.version, "from the version read");
  assert.ok(next().disabled);
  fireEvent.click(screen.getByRole("checkbox", { name: /^Field playbook/ }));
  press(guide.proceed);

  await asks(words.files.ask);
  assert.deepEqual((wrote("PUT")[0]?.body as { corpora: string[] }).corpora, ["field-playbook"]);
  const input = document.querySelector('input[type="file"]') as HTMLInputElement;
  fireEvent.change(input, {
    target: { files: [new File(["a"], "plan.md"), new File(["b"], "budget.csv")] },
  });
  assert.equal(wrote("PUT").length, 1, "choosing sends nothing");
  press(words.files.leaveOut("budget.csv"));
  press(guide.proceed);

  await asks(words.scheduled.ask);
  const sent = wrote("PUT").filter((r) => r.path.startsWith("/api/v1/files/raw"));
  assert.deepEqual(
    sent.map((r) => new URLSearchParams(r.path.split("?")[1]).get("file")),
    ["plan.md"],
  );
  // The Weekly Update says when it runs, and is made as the server words it.
  fireEvent.click(
    screen.getByRole("radio", {
      name: /^Weekly Update.*Mondays at 8:17. An owner publishes it\.$/,
    }),
  );
  press(guide.proceed);

  await asks(words.slack.ask);
  const made = wrote("POST")[0];
  assert.equal(made?.path, "/api/v1/schedules");
  assert.deepEqual(made?.body, { ...weekly, timezone: "America/Vancouver" });
  fireEvent.change(screen.getByRole("textbox", { name: /^Slack channel/ }), {
    target: { value: "C0ABCDEFG" },
  });
  press(guide.proceed);

  await screen.findByText("project");
  assert.deepEqual(went.at(-1), { page: "project", name: "Globex" });
  assert.deepEqual(wrote("POST")[1]?.body, {
    name: "slack-c0abcdefg",
    slack: { client: "acme", channel: "C0ABCDEFG" },
  });
});

test("every step may be skipped, which saves nothing; Back goes to the one before and the cross to the project", async () => {
  const { went } = open();
  await asks(words.instructions.ask);
  assert.ok(!screen.queryByRole("button", { name: guide.back }), "nothing before the first");
  for (const ask of [words.context.ask, words.files.ask, words.scheduled.ask, words.slack.ask]) {
    press(guide.skip);
    await asks(ask);
  }
  press(guide.back);
  await asks(words.scheduled.ask);
  press(guide.skip);
  await asks(words.slack.ask);
  press(guide.skip);
  await screen.findByText("project");
  assert.equal(wrote().length, 0);
  cleanup();
  net?.restore();
  const again = open();
  await asks(words.instructions.ask);
  press(guide.later);
  await screen.findByText("project");
  assert.deepEqual(again.went.at(-1), { page: "project", name: "Globex" });
  assert.equal(went.filter((r) => r.page === "project").length, 1);
});

test("only what this person can answer is asked: no corpus to pick, no Slack app or no right to schedule leaves its step out", async () => {
  open({ corpora: [], clients: [], can: everything.filter((p) => p !== "schedules:write") });
  await asks(words.instructions.ask);
  assert.deepEqual(dots(), ["Instructions, Not done", "Files, Not done"]);
  // It opens at the first not done, over one that is.
  cleanup();
  net?.restore();
  open({ project: { instructions: "Never promise dates." } });
  await asks(words.context.ask);
  // One done already holds its answer, ready to change, with nothing to skip.
  press(guide.back);
  await asks(words.instructions.ask);
  const box = screen.getByRole("textbox", { name: "Instructions" }) as HTMLTextAreaElement;
  assert.equal(box.value, "Never promise dates.");
  assert.ok(!screen.queryByRole("button", { name: guide.skip }));
  press(guide.proceed);
  await asks(words.context.ask);
  assert.equal(wrote().length, 0, "unchanged, nothing is saved");
});

test("someone who may set nothing up is taken to the project's page", async () => {
  const { went } = open({
    project: projectView({ name: "Globex" }),
    can: ["runs:read"],
    routes: {
      "GET /api/v1/memory/files": () => ({
        entries: [],
        proposals: [],
        version: 0,
        can_write: false,
      }),
    },
  });
  await screen.findByText("project");
  assert.deepEqual(went, [{ page: "project", name: "Globex" }]);
});

test("a schedule of one's own is a second screen, and Back returns to the choices", async () => {
  open({ at: { page: "project-setup", name: "Globex", step: "scheduled" } });
  await asks(words.scheduled.ask);
  fireEvent.click(screen.getByRole("radio", { name: /^Your own/ }));
  press(guide.proceed);
  await asks(words.scheduled.askOwn);
  assert.equal(wrote().length, 0);
  assert.ok(!screen.queryByRole("button", { name: "Cancel" }), "one way on, and Back");
  press(guide.back);
  await asks(words.scheduled.ask);
  fireEvent.click(screen.getByRole("radio", { name: /^Your own/ }));
  press(guide.proceed);
  await asks(words.scheduled.askOwn);
  fireEvent.change(screen.getByLabelText("Name"), { target: { value: "standup" } });
  fireEvent.change(screen.getByLabelText("What to ask"), { target: { value: "What changed?" } });
  press(guide.proceed);
  await asks(words.slack.ask);
  const made = wrote("POST")[0]?.body as Schedule;
  assert.deepEqual([made.name, made.text, made.project], ["standup", "What changed?", "Globex"]);
});

test("a refused save keeps the screen and what was written, and says why", async () => {
  let tries = 0;
  open({
    routes: {
      "PATCH /api/v1/projects/Globex": () => {
        tries++;
        return new Response(JSON.stringify({ error: "changed" }), { status: 409 });
      },
    },
  });
  await asks(words.instructions.ask);
  fireEvent.change(screen.getByRole("textbox", { name: "Instructions" }), {
    target: { value: "Never promise dates." },
  });
  press(guide.proceed);
  await screen.findByText(words.instructions.stale);
  await waitFor(() => assert.ok(screen.getByRole("button", { name: guide.proceed })));
  const box = screen.getByRole("textbox", { name: "Instructions" }) as HTMLTextAreaElement;
  assert.equal(box.value, "Never promise dates.");
  assert.equal(tries, 1);
});

test("a file whose name the project has already is not sent over it", async () => {
  open({
    at: { page: "project-setup", name: "Globex", step: "files" },
    routes: {
      "GET /api/v1/memory/files": () => ({
        entries: [{ path: "plan.md", size: 1 }],
        proposals: [],
        version: 1,
        can_write: true,
      }),
    },
  });
  await asks(words.files.ask);
  const input = document.querySelector('input[type="file"]') as HTMLInputElement;
  fireEvent.change(input, { target: { files: [new File(["b"], "plan.md")] } });
  await screen.findByText(words.files.exists("plan.md"));
  assert.ok(!screen.queryByRole("button", { name: words.files.leaveOut("plan.md") }));
  assert.equal(wrote().length, 0);
});
