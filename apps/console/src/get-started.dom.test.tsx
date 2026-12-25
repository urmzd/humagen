import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { Me, Preferences } from "./api.ts";
import { BillingSettings } from "./Billing.tsx";
import { builtinPackage, having } from "./builtin.fixtures.ts";
import { stubFetch } from "./dom.ts";
import { GetStarted } from "./GetStarted.tsx";
import { HomePage } from "./HomePage.tsx";
import { knowReadiness } from "./readiness.ts";
import type { Route, SetupStep } from "./route.ts";
import { SetupTip } from "./SetupTip.tsx";
import { setupLeft } from "./settingsLinks.tsx";

// The loader runs this file in a process of its own (get-started.test.ts);
// a hook still acts only on what this file set up.
let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  if (!net) return;
  cleanup();
  net.restore();
  net = undefined;
  knowReadiness({ permissions: [] });
  localStorage.clear();
});

const home = defaultCopy.home;
const tell = defaultCopy.supervision.fix;
const words = defaultCopy.getStarted;
const at = "2026-12-09T10:00:00Z";
/** The eye of a group: "Optional, Show". */
const eye = (name: string) =>
  new RegExp(`^${name}, (${Object.values(defaultCopy.fold).join("|")})$`);
const press = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
/** Chooses one of a screen's choices and presses Continue. */
const choose = async (name: string) => {
  fireEvent.click(await screen.findByRole("radio", { name: new RegExp(`^${name}`) }));
  press(words.proceed);
};
const heading = () => screen.getByRole("heading", { level: 1 }).textContent;

const who = (roles: string[], permissions: string[]): Me => ({
  principal: { subject: "ada", tenant: "acme", kind: "user", name: "Ada", roles },
  permissions,
});
const member = who(["member"], ["runs:read", "runs:write", "agents:read"]);
const admin = who(
  ["admin"],
  [
    "runs:read",
    "runs:write",
    "agents:read",
    "agents:write",
    "billing:read",
    "billing:write",
    "clients:read",
    "clients:write",
    "people:read",
  ],
);

function homePage() {
  render(
    <HomePage greeting={home.askLabel} canRun hasAgents>
      <form aria-label="Message" />
    </HomePage>,
  );
}

test("Home: while agents cannot answer, the composer's slot says so, and Set Up opens the guide for someone who may fix it", async () => {
  net = stubFetch({});
  knowReadiness({ ...admin, ready: { ok: false, cause: "no_provider" } });
  homePage();
  assert.ok(await screen.findByText(home.notReady));
  const setUp = screen.getByRole("link", { name: home.setUp });
  assert.equal(setUp.getAttribute("href"), "/get-started/provider");
  assert.equal(screen.queryByRole("form", { name: "Message" }), null);
  // One title and one action, and nothing else on Home.
  assert.equal(screen.queryAllByRole("button").length, 0);
  assert.equal(net.seen.length, 0, "what the session read is not read again at once");
});

test("Home: a sandbox that cannot start keeps the composer, and says under it that tools are off", async () => {
  net = stubFetch({});
  knowReadiness({ ...admin, ready: { ok: false, cause: "sandbox_down" } });
  homePage();
  assert.ok(await screen.findByText(home.toolsOff));
  assert.ok(screen.getByRole("form", { name: "Message" }), "a question still gets an answer");
  assert.equal(screen.queryByText(home.notReady), null);
  assert.equal(
    screen.getByRole("link", { name: home.toolsOffWhy }).getAttribute("href"),
    "/settings/health",
  );
});

test("Home: with the sandbox down, anyone else keeps the composer and may Tell an Admin", async () => {
  net = stubFetch({ "POST /api/v1/me/tell-admin": () => ({ cause: "sandbox_down", at }) });
  knowReadiness({ ...member, ready: { ok: false, cause: "sandbox_down" } });
  homePage();
  fireEvent.click(await screen.findByRole("button", { name: tell.tellAdmin }));
  await screen.findByText(tell.told);
  assert.ok(screen.getByRole("form", { name: "Message" }));
});

test("Home: anyone else may Tell an Admin, and is told once it is done", async () => {
  net = stubFetch({ "POST /api/v1/me/tell-admin": () => ({ cause: "key_unreadable", at }) });
  knowReadiness({ ...member, ready: { ok: false, cause: "key_unreadable" } });
  homePage();
  assert.ok(await screen.findByText(home.notReady));
  assert.equal(screen.queryByRole("link", { name: home.setUp }), null);
  fireEvent.click(screen.getByRole("button", { name: tell.tellAdmin }));
  await screen.findByText(tell.told);
  assert.equal(screen.queryByRole("button", { name: tell.tellAdmin }), null);
  assert.deepEqual(
    net.seen.map((r) => `${r.method} ${r.path}`),
    ["POST /api/v1/me/tell-admin"],
  );
});

test("Home: agents that can answer by the time someone tells the admins give the composer back", async () => {
  net = stubFetch({
    "POST /api/v1/me/tell-admin": () =>
      new Response(JSON.stringify({ error: "agents can answer" }), { status: 409 }),
    "GET /api/v1/me": () => ({ ...member, ready: { ok: true } }),
  });
  knowReadiness({ ...member, ready: { ok: false, cause: "no_provider" } });
  homePage();
  fireEvent.click(await screen.findByRole("button", { name: tell.tellAdmin }));
  await screen.findByRole("form", { name: "Message" });
  assert.equal(screen.queryByText(home.notReady), null);
});

test("Home: agents that can answer, or a server that does not say, leave the composer as it is", () => {
  net = stubFetch({});
  for (const ready of [{ ok: true }, undefined]) {
    knowReadiness({ ...admin, ready });
    homePage();
    assert.ok(screen.getByRole("form", { name: "Message" }));
    assert.equal(screen.queryByText(home.notReady), null);
    cleanup();
  }
});

const prefs = (notifications: Record<string, "immediate" | "digest" | "off">): Preferences => ({
  display_name: "",
  theme: "system",
  accent: "red",
  has_photo: false,
  photo_version: 0,
  pinned: [],
  muted: [],
  personal: {
    briefing: "",
    notifications,
    quiet_start: "",
    quiet_end: "",
    timezone: "America/Vancouver",
    remember: false,
    use_personal_memory_in_projects: false,
  },
});

/** A new workspace as the guide reads it: no provider, no agent, no limit, two waiting. */
function newWorkspace(over: Record<string, (body: unknown, q: URLSearchParams) => unknown> = {}) {
  return stubFetch({
    "GET /api/v1/me": () => ({ ...admin, ready: { ok: false, cause: "no_provider" } }),
    "GET /api/v1/model-providers": () => ({
      providers: [],
      kinds: ["anthropic", "openai", "google"],
    }),
    "GET /api/v1/sessions": () => ({ threads: [], sessions: [], next: null }),
    "GET /api/v1/store/packages": () => ({ packages: [builtinPackage()] }),
    "GET /api/v1/policies": () => ({ policies: [] }),
    "GET /api/v1/preferences": () =>
      prefs({ urgent: "immediate", normal: "digest", approval: "immediate" }),
    "GET /api/v1/clients": () => ({ clients: [], caps: { max: 10, max_per_surface: 10 } }),
    "GET /api/v1/connections/presets": () => [],
    "GET /api/v1/people": (_, q) => ({
      people: [],
      next: null,
      waiting:
        q.get("view") === "waiting"
          ? [
              { subject: "u-1", name: "Fox", first_seen: at, seen_at: at },
              { subject: "u-2", first_seen: at, seen_at: at },
            ]
          : undefined,
      grants: [],
    }),
    ...over,
  });
}

/** The step that is open: its form. */
const shown = () => {
  const el = document.querySelector("[data-setup]");
  assert.ok(el, "a step is open");
  return el as HTMLElement;
};
/** Every step listed, with whether it is done. */
const listed = () =>
  [...document.querySelectorAll<HTMLElement>("[data-step]")].map(
    (li) => `${li.dataset.step}:${li.dataset.done}`,
  );
const doneIs = (step: string, done: boolean) =>
  waitFor(() => assert.ok(listed().includes(`${step}:${done}`), listed().join(" ")));

/** The screens the guide went to, and where else, without how each address was written. */
const places = (went: Route[]) =>
  went.map((r) =>
    r.page === "get-started" ? [r.step, r.part].filter(Boolean).join("/") : `to ${r.page}`,
  );

test("Get Started: one step a screen, from the first not done, and a dot for each", async () => {
  net = newWorkspace();
  const went: Route[] = [];
  render(<GetStarted me={admin} onNavigate={(r) => went.push(r)} />);
  const dots = await screen.findByRole("navigation", { name: words.progressDone(1, 7) });
  assert.deepEqual(listed(), [
    "provider:false",
    "agents:false",
    "spend:false",
    "integrations:false",
    "notifications:true",
    "people:false",
    "session:false",
  ]);
  assert.equal(shown().dataset.setup, "provider");
  assert.equal(document.querySelectorAll("[data-setup]").length, 1);
  assert.equal(heading(), words.provider.ask);
  assert.equal(document.activeElement, screen.getByRole("heading", { level: 1 }));
  // Nothing is before it, and no agent answers without it.
  assert.equal(screen.queryByRole("button", { name: words.back }), null);
  assert.equal(screen.queryByRole("button", { name: words.skip }), null);
  // Opened, it changed nothing.
  assert.ok(net.seen.every((r) => r.method === "GET"));
  // A dot opens its step, and Back goes to the one before.
  const dot = within(dots).getByRole("button", { name: `${words.spend.title}, ${words.notDone}` });
  fireEvent.click(dot);
  assert.equal(shown().dataset.setup, "spend");
  assert.equal(dot.getAttribute("aria-current"), "step");
  press(words.back);
  assert.equal(shown().dataset.setup, "agents");
  assert.deepEqual(places(went), ["provider", "spend", "agents"]);
});

test("Get Started: Skip moves on without saving, past what is done, and never ends on a question no agent can take", async () => {
  net = newWorkspace();
  render(<GetStarted me={admin} step="spend" />);
  await doneIs("spend", false);
  press(words.skip);
  assert.equal(shown().dataset.setup, "integrations");
  press(words.skip);
  assert.equal(shown().dataset.setup, "people", "notifications are set, so they are passed");
  press(words.proceed);
  assert.equal(shown().dataset.setup, "provider");
  assert.ok(net.seen.every((r) => r.method === "GET"));
});

test("Get Started: an address holds each screen, so the browser's Back works", async () => {
  net = newWorkspace();
  const went: Route[] = [];
  const page = (step?: SetupStep, part?: string) => (
    <GetStarted me={admin} step={step} part={part} onNavigate={(r) => went.push(r)} />
  );
  const { rerender } = render(page("provider"));
  await choose("OpenAI");
  assert.equal(heading(), words.provider.connect("OpenAI"));
  assert.deepEqual(places(went), ["provider/openai"]);
  rerender(page("provider", "openai"));
  rerender(page("provider"));
  assert.equal(heading(), words.provider.ask);
  assert.ok((screen.getByRole("radio", { name: "OpenAI" }) as HTMLInputElement).checked === false);
  // One that names nothing there is opens the list.
  rerender(page("provider", "nothing"));
  assert.equal(heading(), words.provider.ask);
});

test("Get Started: a first question opens a new session with it written, and is done once one is asked", async () => {
  let threads: unknown[] = [
    // Someone else's, which the person can read, is not theirs.
    { id: "t0", origin: "api", people: ["bo"], agents: [], updated_at: at },
  ];
  net = newWorkspace({
    "GET /api/v1/sessions": () => ({ threads, sessions: [], next: null }),
  });
  // A session names its people by handle, which is not the subject they sign in as.
  const me: Me = { ...admin, handle: "ada-l" };
  const went: unknown[] = [];
  render(<GetStarted me={me} step="session" onNavigate={(r) => went.push(r)} />);
  await doneIs("session", false);
  const ask = words.session.asks[0] as string;
  fireEvent.click(screen.getByRole("link", { name: `${ask} ${words.session.action}` }));
  assert.deepEqual(went, [{ page: "new", ask }]);
  press(words.session.own);
  assert.deepEqual(went[1], { page: "new" });
  threads = [{ id: "t1", origin: "api", people: ["ada-l"], agents: [], updated_at: at }];
  cleanup();
  render(<GetStarted me={me} />);
  await doneIs("session", true);
});

const tipFor = (over: Partial<Parameters<typeof SetupTip>[0]> = {}) => {
  const went: unknown[] = [];
  let hidden = 0;
  render(
    <SetupTip
      me={admin}
      at="new"
      blocked={false}
      go={(r) => went.push(r)}
      onHide={() => hidden++}
      {...over}
    />,
  );
  return { went, hidden: () => hidden };
};

test("The sidebar's tip names the next step and how many are done, opens it, and can be hidden", async () => {
  net = newWorkspace();
  const { went, hidden } = tipFor();
  const tip = await screen.findByRole("region", { name: words.title });
  assert.ok(within(tip).getByText(words.progress(1, 7)));
  assert.ok(within(tip).getByText(words.provider.title));
  const link = within(tip).getByRole("link");
  assert.equal(link.getAttribute("href"), "/get-started/provider");
  fireEvent.click(link);
  assert.deepEqual(went, [{ page: "get-started", step: "provider" }]);
  assert.equal(hidden(), 0);
  fireEvent.click(within(tip).getByRole("button", { name: words.hide }));
  assert.equal(hidden(), 1);
});

test("The sidebar's tip has no Hide while agents cannot answer, and is one named mark on the rail", async () => {
  net = newWorkspace();
  tipFor({ blocked: true, me: { ...admin, ask_name: true } });
  const tip = await screen.findByRole("region", { name: words.title });
  // What stops agents answering comes before anything else that is left.
  assert.ok(within(tip).getByText(words.provider.title));
  assert.equal(within(tip).queryByRole("button"), null);
  cleanup();
  tipFor({ shape: "mark" });
  assert.ok(await screen.findByRole("link", { name: words.next(words.provider.title) }));
  cleanup();
  // Over a phone's tab bar it is one line, with the count and Hide beside it.
  tipFor({ shape: "line" });
  const line = await screen.findByRole("region", { name: words.title });
  assert.ok(within(line).getByText(words.next(words.provider.title)));
  assert.ok(within(line).getByText(words.progress(1, 7)));
  assert.ok(within(line).getByRole("button", { name: words.hide }));
});

test("The sidebar's tip follows a step taken in the guide, and puts itself away when all are done", async () => {
  let limit = 0;
  const person = who(["admin"], ["billing:read", "billing:write"]);
  net = stubFetch({
    "GET /api/v1/me": () => ({ ...person, ready: { ok: true } }),
    "GET /api/v1/preferences": () => prefs({ urgent: "immediate" }),
    "GET /api/v1/policies": () => ({
      policies: limit
        ? [{ scope: { kind: "tenant" }, period: "month", action: "approve", spend_limit: limit }]
        : [],
    }),
    "PUT /api/v1/policies": (body) => {
      limit = (body as { spend_limit: number }).spend_limit;
      return body;
    },
  });
  const { hidden } = tipFor({ me: person });
  render(<GetStarted me={person} />);
  assert.ok(await screen.findByRole("region", { name: words.title }));
  assert.equal(hidden(), 0);
  fireEvent.click(await screen.findByRole("button", { name: words.proceed }));
  await waitFor(() => assert.equal(screen.queryByRole("region", { name: words.title }), null));
  await waitFor(() => assert.equal(hidden(), 1));
  // The guide reads the workspace again for itself, so it may say so a moment later.
  assert.ok(await screen.findByText(words.allDone));
  assert.ok(screen.getByRole("button", { name: words.finish }));
});

test("The sidebar's tip is not put away for good because a step could not be read", async () => {
  let down = true;
  const person: Me = { ...member, handle: "ada-l" };
  net = stubFetch({
    "GET /api/v1/me": () => ({ ...person, ready: { ok: true } }),
    "GET /api/v1/preferences": () => prefs({ urgent: "immediate" }),
    "GET /api/v1/sessions": () =>
      down ? new Response("{}", { status: 500 }) : { threads: [], sessions: [], next: null },
  });
  const { hidden } = tipFor({ me: person });
  render(<GetStarted me={person} />);
  assert.ok(await screen.findByRole("navigation", { name: words.progressDone(1, 1) }));
  assert.ok(screen.getByText(words.unread));
  assert.equal(screen.queryByText(words.allDone), null);
  assert.equal(hidden(), 0);
  // Read again once the server answers, the step is there.
  down = false;
  window.dispatchEvent(new Event("humagen:setup"));
  const tip = await screen.findByRole("region", { name: words.title });
  assert.ok(within(tip).getByText(words.session.title));
  assert.equal(hidden(), 0);
});

test("Get Started: a first question asked long ago still counts, however busy the workspace is", async () => {
  const theirs = (id: string, over = {}) => ({
    id,
    conversation: { id, origin: "api", people: ["ada-l"], agents: [], updated_at: at, ...over },
  });
  net = newWorkspace({
    // The newest of everyone's holds none of theirs.
    "GET /api/v1/sessions?view=thread": () => ({
      threads: [{ id: "t0", origin: "api", people: ["bo"], agents: [], updated_at: at }],
    }),
    "GET /api/v1/sessions": (_, q) => {
      assert.equal(q.get("mine"), "true");
      return q.get("after")
        ? { sessions: [theirs("s_2")], next: null }
        : { sessions: [theirs("s_1", { joined: true })], next: "more" };
    },
  });
  render(<GetStarted me={{ ...admin, handle: "ada-l" }} />);
  await doneIs("session", true);
});

test("Get Started: a workspace that stops runs at its limit is told so, not that they ask", async () => {
  for (const [action, hint] of [
    ["block", words.spend.blockHint],
    ["approve", words.spend.hint],
  ]) {
    net = newWorkspace({
      "GET /api/v1/policies": () => ({
        policies: [{ scope: { kind: "tenant" }, period: "month", action, version: 1 }],
      }),
    });
    render(<GetStarted me={admin} step="spend" />);
    assert.ok(await screen.findByText(hint as string));
    cleanup();
    net.restore();
  }
});

test("Get Started: someone with no name of their own is asked for one first, filled in with the server's offer", async () => {
  const saved: Preferences[] = [];
  let kept = prefs({});
  net = newWorkspace({
    "GET /api/v1/preferences": () => kept,
    "PATCH /api/v1/preferences": (body) => {
      kept = { ...kept, ...(body as object) };
      return kept;
    },
  });
  const developer: Me = { ...admin, ask_name: true, suggested_name: "Rowan Vale" };
  render(<GetStarted me={developer} onPrefs={(p) => saved.push(p)} />);
  await doneIs("name", false);
  assert.equal(shown().dataset.setup, "name");
  const name = screen.getByLabelText(words.name.label) as HTMLInputElement;
  assert.equal(name.value, "Rowan Vale");
  assert.ok(!net.seen.some((r) => r.method === "PATCH"), "nothing is saved before Continue");
  press(words.proceed);
  await doneIs("name", true);
  // The same override Profile writes, with the saved theme and accent.
  assert.deepEqual(net.seen.find((r) => r.method === "PATCH")?.body, {
    display_name: "Rowan Vale",
    theme: "system",
    accent: "red",
  });
  assert.equal(saved[0]?.display_name, "Rowan Vale");
  // Saved, the step stays listed, done, and the next one opens.
  await waitFor(() => assert.equal(shown().dataset.setup, "provider"));
});

test("Get Started: with nothing offered the name starts empty, and saves nothing", async () => {
  net = newWorkspace();
  render(<GetStarted me={{ ...admin, ask_name: true }} />);
  const name = (await screen.findByLabelText(words.name.label)) as HTMLInputElement;
  assert.equal(name.value, "");
  assert.ok((screen.getByRole("button", { name: words.proceed }) as HTMLButtonElement).disabled);
  press(words.skip);
  assert.equal(shown().dataset.setup, "provider");
  assert.ok(!net.seen.some((r) => r.method === "PATCH"));
});

test("Get Started: a name from sign-in, or one saved since, is never asked for", async () => {
  net = newWorkspace({
    "GET /api/v1/preferences": () => ({ ...prefs({}), display_name: "Rowan" }),
  });
  render(<GetStarted me={{ ...admin, ask_name: true }} />);
  await doneIs("provider", false);
  assert.equal(document.querySelector('[data-step="name"]'), null);
  cleanup();
  net.restore();
  net = newWorkspace();
  render(<GetStarted me={admin} />);
  await doneIs("provider", false);
  assert.equal(document.querySelector('[data-step="name"]'), null);
});

test("Get Started: a provider is chosen on one screen, and its key given on the next", async () => {
  let ready = false;
  net = newWorkspace({
    "GET /api/v1/me": () => ({
      ...admin,
      ready: ready ? { ok: true } : { ok: false, cause: "no_provider" },
    }),
    "GET /api/v1/model-providers": () => ({
      providers: ready ? [{ name: "anthropic", declared: true, kind: "anthropic" }] : [],
      kinds: ["anthropic", "openai", "google", "fireworks"],
      key_refs: [],
    }),
    "PUT /api/v1/model-providers/anthropic": (body) => {
      ready = true;
      return { name: "anthropic", ...(body as object), key_stored: true };
    },
  });
  render(<GetStarted me={admin} step="provider" />);
  const anthropic = (await screen.findByRole("radio", { name: "Anthropic" })) as HTMLInputElement;
  // What the choices have in common is a label above them (DES-199).
  assert.deepEqual(
    screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent),
    [words.provider.groups.key, words.provider.groups.cloud, words.provider.groups.server],
  );
  assert.equal(
    screen.queryByRole("radio", { name: "Fireworks" }),
    null,
    "an opt-in provider cannot start the built-in agent",
  );
  assert.equal(screen.queryByLabelText(words.provider.key), null, "no form before a choice");
  assert.ok(!anthropic.checked, "none is chosen for them");
  const next = () => screen.getByRole("button", { name: words.proceed }) as HTMLButtonElement;
  assert.ok(next().disabled);
  await choose("Anthropic");
  const form = screen.getByRole("form", { name: "Anthropic" });
  assert.equal(screen.queryByRole("radio"), null, "one question a screen");
  assert.ok(within(form).getByRole("link", { name: words.provider.openKeys("Anthropic") }));
  assert.ok(next().disabled, "nothing to save without a key");
  fireEvent.change(within(form).getByLabelText(words.provider.key), {
    target: { value: "sk-ant-1" },
  });
  fireEvent.click(next());
  // Saved, the coordinator is there already, so the spend limit is next; the
  // provider, opened again, says who answers.
  await waitFor(() => assert.equal(shown().dataset.setup, "spend"));
  press(`${words.provider.title}, ${words.done}`);
  assert.ok(screen.getByText(words.provider.answers("Anthropic")));
  press(words.proceed);
  assert.equal(shown().dataset.setup, "spend");
  assert.deepEqual(net.seen.find((r) => r.method === "PUT")?.body, {
    kind: "anthropic",
    key: "sk-ant-1",
  });
  await doneIs("provider", true);
});

test("Get Started: an open-model server is picked by name, in the format it speaks, with a model it lists", async () => {
  net = newWorkspace({
    "POST /api/v1/model-providers/models": () => ({ models: ["llama3", "qwen3"] }),
    "PUT /api/v1/model-providers/ollama": (body) => ({ name: "ollama", ...(body as object) }),
  });
  render(<GetStarted me={admin} step="provider" />);
  await choose(words.provider.compatible);
  const form = screen.getByRole("form", { name: "Model provider" });
  fireEvent.change(within(form).getByLabelText("Server"), { target: { value: "ollama" } });
  const base = within(form).getByLabelText(/^Base URL/) as HTMLInputElement;
  assert.equal(base.value, "http://localhost:11434/v1");
  assert.ok(
    (within(form).getByRole("button", { name: "Google" }) as HTMLButtonElement).disabled,
    "Ollama documents no Google format",
  );
  fireEvent.click(within(form).getByRole("button", { name: "Anthropic" }));
  assert.equal(base.value, "http://localhost:11434");
  fireEvent.click(within(form).getByRole("button", { name: "Find Models" }));
  await within(form).findByRole("option", { name: "qwen3" });
  assert.deepEqual(net.seen.find((r) => r.path.endsWith("/models"))?.body, {
    kind: "anthropic",
    base_url: "http://localhost:11434",
  });
  fireEvent.change(within(form).getByLabelText("Model"), { target: { value: "qwen3" } });
  fireEvent.submit(form);
  await waitFor(() =>
    assert.deepEqual(net?.seen.find((r) => r.method === "PUT")?.body, {
      kind: "anthropic",
      base_url: "http://localhost:11434",
      model: "qwen3",
    }),
  );
});

test("Get Started: Bedrock and Vertex AI are set up here, with a key or workload identity", async () => {
  net = newWorkspace({
    "GET /api/v1/model-providers": () => ({
      providers: [],
      kinds: ["anthropic", "openai", "google"],
      identity_sources: ["gcp", "file"],
    }),
    "PUT /api/v1/model-providers/anthropic": (body) => ({
      name: "anthropic",
      ...(body as object),
    }),
  });
  render(<GetStarted me={admin} step="provider" />);
  await choose("Amazon Bedrock");
  let form = screen.getByRole("form", { name: "Model provider" });
  fireEvent.change(within(form).getByLabelText("How the key is given"), {
    target: { value: "identity" },
  });
  fireEvent.change(within(form).getByLabelText("Token from"), { target: { value: "file" } });
  fireEvent.change(within(form).getByLabelText("IAM role ARN"), {
    target: { value: "arn:aws:iam::123456789012:role/humagen" },
  });
  fireEvent.submit(form);
  await waitFor(() =>
    assert.deepEqual(net?.seen.find((r) => r.method === "PUT")?.body, {
      kind: "anthropic",
      bedrock: { region: "us-east-1" },
      workload_identity: {
        source: "file",
        service_account: "arn:aws:iam::123456789012:role/humagen",
      },
    }),
  );
  press(words.back);
  await choose("Google Vertex AI");
  form = screen.getByRole("form", { name: "Model provider" });
  // Vertex AI takes no key: the server's own account, or workload identity.
  const ways = within(form).getByLabelText("How the key is given") as HTMLSelectElement;
  assert.deepEqual(
    [...ways.options].map((o) => o.value),
    ["server", "identity"],
  );
  fireEvent.click(within(form).getByRole("button", { name: "Claude" }));
  fireEvent.change(within(form).getByLabelText("Project"), { target: { value: "acme-ai" } });
  fireEvent.submit(form);
  await waitFor(() =>
    assert.deepEqual(net?.seen.filter((r) => r.method === "PUT")[1]?.body, {
      kind: "anthropic",
      vertex: { project: "acme-ai", location: "global" },
    }),
  );
});

test("Get Started: a workspace that may not sign in as the server is offered no Vertex AI", async () => {
  net = newWorkspace();
  render(<GetStarted me={admin} step="provider" />);
  assert.ok(await screen.findByRole("radio", { name: "Amazon Bedrock" }));
  assert.equal(screen.queryByRole("radio", { name: "Google Vertex AI" }), null);
});

/** A workspace whose provider is set up, and which has these built-in agents. */
function withProvider(have: string[] = [], over: Parameters<typeof newWorkspace>[0] = {}) {
  const workspace = { pkg: having(builtinPackage(), have) };
  net = newWorkspace({
    "GET /api/v1/me": () => ({
      ...admin,
      ready: workspace.pkg.installed ? { ok: true } : { ok: false, cause: "no_agents" },
    }),
    "GET /api/v1/model-providers": () => ({
      providers: [{ name: "anthropic", declared: true, kind: "anthropic" }],
      kinds: ["anthropic", "openai", "google"],
    }),
    "GET /api/v1/store/packages": () => ({ packages: [workspace.pkg] }),
    "POST /api/v1/store/packages/built-in/install": (_, q) => {
      workspace.pkg = having(workspace.pkg, q.getAll("agent"));
      return { package: workspace.pkg, added: q.getAll("agent") };
    },
    ...over,
  });
  return workspace;
}
/** The box beside a built-in agent, by its name. */
const boxOf = (name: string) =>
  screen.getByRole("checkbox", { name: new RegExp(`^${name}`) }) as HTMLInputElement;

test("Get Started: after the provider comes one coordinator, with the recommended agents picked and the optional ones not", async () => {
  let changed = 0;
  const workspace = withProvider();
  render(<GetStarted me={admin} onAgentsChanged={() => changed++} />);
  await doneIs("provider", true);
  await doneIs("agents", false);
  assert.equal(shown().dataset.setup, "agents", "the coordinator is what is next");
  assert.ok(boxOf("Approver").checked && boxOf("Housekeeper").checked);
  fireEvent.click(screen.getByRole("button", { name: eye(words.agents.optional) }));
  for (const name of ["Writer", "Analyst", "Coder", "Security Reviewer", "Skill Runner"])
    assert.ok(!boxOf(name).checked, `${name} is not picked`);
  assert.ok(!net?.seen.some((r) => r.method === "POST"), "nothing is added before Continue");
  fireEvent.click(boxOf("Approver"));
  fireEvent.click(boxOf("Writer"));
  press(words.proceed);
  await doneIs("agents", true);
  assert.equal(changed, 1);
  assert.deepEqual(
    workspace.pkg.agents.filter((a) => a.installed).map((a) => a.name),
    ["humagen", "writer", "housekeeper"],
  );
  await waitFor(() => assert.equal(shown().dataset.setup, "spend"));
});

test("Get Started: an agent a picked one calls comes along, and cannot be left out", async () => {
  withProvider();
  render(<GetStarted me={admin} step="agents" />);
  await doneIs("agents", false);
  fireEvent.click(screen.getByRole("button", { name: eye(words.agents.optional) }));
  fireEvent.click(boxOf("Coder"));
  for (const name of ["Security Reviewer", "Architect Reviewer", "QA Reviewer"])
    assert.ok(boxOf(name).checked && boxOf(name).disabled, `${name} comes with Coder`);
  fireEvent.click(boxOf("Coder"));
  assert.ok(!boxOf("QA Reviewer").checked && !boxOf("QA Reviewer").disabled);
});

test("Get Started: an agent of the person's own does as well as the built-in coordinator", async () => {
  const went: Route[] = [];
  withProvider();
  render(<GetStarted me={admin} step="agents" onNavigate={(r) => went.push(r)} />);
  await doneIs("agents", false);
  fireEvent.click(screen.getByRole("link", { name: words.agents.own }));
  assert.deepEqual(went, [{ page: "agent-create" }]);
  assert.ok(!net?.seen.some((r) => r.method === "POST"), "no built-in agent is added");
  cleanup();
  net?.restore();
  // One made: agents can answer, and the workspace still has no built-in one.
  withProvider([], { "GET /api/v1/me": () => ({ ...admin, ready: { ok: true } }) });
  render(<GetStarted me={admin} step="agents" onNavigate={(r) => went.push(r)} />);
  await doneIs("agents", true);
  assert.ok(screen.getByText(words.agents.ownAnswers));
  fireEvent.click(screen.getByRole("link", { name: words.agents.more }));
  assert.deepEqual(went[1], { page: "agent-store" });
});

test("Get Started: with a coordinator the step is done, whatever else is not added", async () => {
  withProvider(["humagen"]);
  render(<GetStarted me={admin} step="agents" />);
  await doneIs("agents", true);
  assert.ok(screen.getByText(words.agents.coordinates("Humagen")));
  assert.equal(screen.queryByRole("checkbox"), null);
});

test("a workspace with a provider and no agent is sent to the coordinator step, by whoever may add one", () => {
  const ready = { ok: false, cause: "no_agents" } as const;
  net = stubFetch({});
  knowReadiness({ ...admin, ready });
  homePage();
  assert.equal(
    screen.getByRole("link", { name: home.setUp }).getAttribute("href"),
    "/get-started/agents",
  );
  cleanup();
  knowReadiness({ ...member, ready });
  homePage();
  assert.equal(screen.queryByRole("link", { name: home.setUp }), null);
});

test("Get Started: the spend limit starts at $50 a month, asks for approval when reached, and saves on Continue", async () => {
  let policies: unknown[] = [];
  net = newWorkspace({
    "GET /api/v1/policies": () => ({ policies }),
    "PUT /api/v1/policies": (body) => {
      policies = [{ ...(body as object), version: 1, updated_at: at }];
      return policies[0];
    },
  });
  render(<GetStarted me={admin} step="spend" />);
  const amount = (await screen.findByLabelText(words.spend.amount("month"))) as HTMLInputElement;
  assert.equal(amount.value, "50");
  press(words.proceed);
  await doneIs("spend", true);
  const saved = net.seen.find((r) => r.method === "PUT")?.body as Record<string, unknown>;
  assert.equal(saved.max_grant, 5_000_000);
  assert.deepEqual(
    { spend: saved.spend_limit, period: saved.period, action: saved.action, scope: saved.scope },
    { spend: 50_000_000, period: "month", action: "approve", scope: { kind: "tenant" } },
  );
});

test("Get Started: a positive dollar cap is required and a custom cap is saved in micro-USD", async () => {
  let policies: unknown[] = [];
  net = newWorkspace({
    "GET /api/v1/policies": () => ({ policies }),
    "PUT /api/v1/policies": (body) => {
      policies = [{ ...(body as object), version: 1, updated_at: at }];
      return policies[0];
    },
  });
  render(<GetStarted me={admin} step="spend" />);
  const cap = (await screen.findByLabelText(
    defaultCopy.limitApproval.maxGrant,
  )) as HTMLInputElement;
  assert.equal(cap.value, "5");
  const save = screen.getByRole("button", { name: words.proceed }) as HTMLButtonElement;
  for (const value of ["", "0", "-1", "1e999"]) {
    fireEvent.change(cap, { target: { value } });
    assert.equal(save.disabled, true);
  }
  assert.ok(!net.seen.some((r) => r.method === "PUT"));
  fireEvent.change(cap, { target: { value: "2.75" } });
  fireEvent.click(save);
  await doneIs("spend", true);
  const saved = net.seen.find((r) => r.method === "PUT")?.body as Record<string, unknown>;
  assert.equal(saved.max_grant, 2_750_000);
});

for (const action of ["block", "approve"]) {
  test(`Get Started: editing spend preserves an existing ${action} policy`, async () => {
    const policy = {
      scope: { kind: "tenant" },
      period: "day",
      action,
      spend_limit: 20_000_000,
      max_tokens: 10000,
      version: 2,
      updated_at: at,
      ...(action === "approve" ? { max_grant: 750_000, max_grant_tokens: 1000 } : {}),
    };
    net = newWorkspace({
      "GET /api/v1/policies": () => ({ policies: [policy] }),
      "PUT /api/v1/policies": (body) => ({ ...(body as object), version: 3, updated_at: at }),
    });
    render(<GetStarted me={admin} step="spend" />);
    const spend = await screen.findByLabelText(words.spend.amount("day"));
    const cap = screen.queryByLabelText(
      defaultCopy.limitApproval.maxGrant,
    ) as HTMLInputElement | null;
    assert.equal(cap?.value, action === "approve" ? "0.75" : undefined);
    fireEvent.change(spend, { target: { value: "25" } });
    press(words.proceed);
    await waitFor(() => assert.ok(net?.seen.some((r) => r.method === "PUT")));
    const saved = net.seen.find((r) => r.method === "PUT")?.body as Record<string, unknown>;
    assert.equal(saved.spend_limit, 25_000_000);
    assert.equal(saved.action, action);
    assert.equal(saved.max_grant, policy.max_grant);
    assert.equal(saved.max_grant_tokens, policy.max_grant_tokens);
    assert.equal(saved.max_tokens, policy.max_tokens);
  });
}

test("Get Started: integrations are listed by category, and Slack's numbered form is the next screen", async () => {
  let clients: unknown[] = [];
  net = newWorkspace({
    "GET /api/v1/agents": () => ({ agents: [{ spec: { name: "humagen" } }], jobs: {} }),
    "GET /api/v1/clients": () => ({ clients, caps: { max: 10, max_per_surface: 10 } }),
    "POST /api/v1/clients": (body) => {
      clients = [{ ...(body as object), version: 1, enabled: true }];
      return clients[0];
    },
  });
  render(<GetStarted me={admin} step="integrations" />);
  await doneIs("integrations", false);
  assert.ok(screen.getByRole("heading", { level: 2, name: words.integrations.categories.chat }));
  assert.ok(screen.getByRole("heading", { level: 2, name: words.integrations.categories.code }));
  assert.equal(screen.queryByRole("form"), null, "no form before a choice");
  await choose(words.integrations.slack);
  const form = screen.getByRole("form", { name: words.integrations.slack });
  assert.deepEqual(
    within(form)
      .getAllByRole("listitem")
      .map((li) => li.textContent?.slice(0, 1)),
    ["1", "2", "3", "4"],
  );
  assert.equal(screen.queryByRole("form", { name: words.integrations.github }), null);
  const connect = within(form).getByRole("button", { name: words.proceed });
  assert.ok((connect as HTMLButtonElement).disabled);
  const fill = (label: string, value: string) =>
    fireEvent.change(within(form).getByLabelText(label), { target: { value } });
  fill(words.integrations.team, "T0123ABC");
  fill(words.integrations.token, "xoxb-1");
  fill(words.integrations.signing, "s3cret");
  // The select shows its first option before the form takes it as the agent,
  // and a click on Connect while it is still disabled does nothing. Wait for
  // Connect, not for the select.
  await waitFor(() => assert.equal((connect as HTMLButtonElement).disabled, false));
  assert.equal(
    (within(form).getByLabelText(words.integrations.agent) as HTMLSelectElement).value,
    "humagen",
  );
  fireEvent.click(connect);
  await doneIs("integrations", true);
  const sent = net.seen.find((r) => r.method === "POST")?.body as Record<string, unknown>;
  assert.deepEqual(
    { surface: sent.surface, identity: sent.identity, agent: sent.default_agent },
    { surface: "slack", identity: { team: "T0123ABC" }, agent: "humagen" },
  );
});

test("Get Started: where the workspace may install Slack itself, its form is the one Install step", async () => {
  net = newWorkspace({
    "GET /api/v1/connections/presets": () => [
      {
        id: "slack",
        name: "Slack",
        kind: "client_oauth",
        available: true,
        connected: false,
        scope: "workspace",
      },
    ],
  });
  render(<GetStarted me={admin} step="integrations" />);
  await choose(words.integrations.slack);
  assert.ok(screen.getByRole("button", { name: words.integrations.install("Slack") }));
  assert.equal(screen.queryByLabelText(words.integrations.token), null);
});

test("Get Started: Do This Later leads to New, and the guide stops opening by itself", async () => {
  net = newWorkspace();
  const went: Route[] = [];
  render(<GetStarted me={admin} onNavigate={(r) => went.push(r)} />);
  fireEvent.click(await screen.findByRole("button", { name: words.later }));
  assert.deepEqual(went.at(-1), { page: "new" });
  assert.ok(setupLeft());
});

test("Get Started: shows only the steps a person may take, and People only while someone waits", async () => {
  const reader = who(["manager"], ["runs:read", "agents:read", "agents:write", "people:read"]);
  net = newWorkspace();
  render(<GetStarted me={reader} />);
  await doneIs("agents", false);
  assert.deepEqual(listed(), ["agents:false", "notifications:true", "people:false"]);
  assert.ok(
    !net.seen.some((r) =>
      ["/api/v1/policies", "/api/v1/clients", "/api/v1/model-providers"].includes(r.path),
    ),
  );
  cleanup();
  net.restore();
  net = newWorkspace({
    "GET /api/v1/people": () => ({ people: [], next: null, waiting: [], grants: [] }),
  });
  render(<GetStarted me={reader} />);
  await doneIs("agents", false);
  assert.equal(document.querySelector('[data-step="people"]'), null);
});

test("Limits from Get Started: $50 a month, asking for approval when reached, saved only on Save", async () => {
  net = stubFetch({
    "GET /api/v1/policies": () => ({ policies: [] }),
    "GET /api/v1/usage": () => ({ scopes: [] }),
    "GET /api/v1/policies/history": () => ({ changes: [] }),
    "PUT /api/v1/policies": (body) => ({ ...(body as object), version: 1, updated_at: at }),
  });
  render(<BillingSettings projects={[]} agents={[]} canWrite draft="spend" />);
  const spend = (await screen.findAllByLabelText("Spend"))[0] as HTMLInputElement;
  assert.equal(spend.value, "50");
  assert.equal(
    (screen.getByLabelText(defaultCopy.limitApproval.whenReached) as HTMLSelectElement).value,
    "approve",
  );
  assert.ok(!net.seen.some((r) => r.method === "PUT"), "nothing is saved before Save");
  const cap = screen.getByLabelText(defaultCopy.limitApproval.maxGrant) as HTMLInputElement;
  const save = screen.getByRole("button", { name: "Save Limits" }) as HTMLButtonElement;
  assert.equal(cap.value, "5");
  fireEvent.change(cap, { target: { value: "" } });
  assert.equal(save.disabled, true);
  assert.ok(screen.getByText(defaultCopy.limitApproval.grantHint));
  fireEvent.change(cap, { target: { value: "5" } });
  fireEvent.click(save);
  await waitFor(() => assert.ok(net?.seen.some((r) => r.method === "PUT")));
  const saved = net.seen.find((r) => r.method === "PUT")?.body as Record<string, unknown>;
  assert.equal(saved.max_grant, 5_000_000);
  assert.deepEqual(
    { spend: saved.spend_limit, period: saved.period, action: saved.action, scope: saved.scope },
    { spend: 50_000_000, period: "month", action: "approve", scope: { kind: "tenant" } },
  );
});

test("Limits: a spend limit already set is shown as it is, not the draft", async () => {
  net = stubFetch({
    "GET /api/v1/policies": () => ({
      policies: [
        {
          scope: { kind: "tenant" },
          period: "day",
          spend_limit: 20_000_000,
          action: "block",
          version: 3,
          updated_at: at,
        },
      ],
    }),
    "GET /api/v1/usage": () => ({ scopes: [] }),
    "GET /api/v1/policies/history": () => ({ changes: [] }),
  });
  render(<BillingSettings projects={[]} agents={[]} canWrite draft="spend" />);
  const spend = (await screen.findAllByLabelText("Spend"))[0] as HTMLInputElement;
  assert.equal(spend.value, "20");
  assert.equal(
    (screen.getByLabelText(defaultCopy.limitApproval.whenReached) as HTMLSelectElement).value,
    "block",
  );
});
