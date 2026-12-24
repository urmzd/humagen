import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { AppPage } from "./AppPage.tsx";
import { Apps } from "./Apps.tsx";
import { keepCrew } from "./agentJobs.ts";
import type { Client } from "./api.ts";
import { stubFetch, underTitle } from "./dom.ts";
import { type AppSection, href, type Route } from "./route.ts";

let net: ReturnType<typeof stubFetch> | undefined;
let went: string[] = [];
afterEach(() => {
  cleanup();
  net?.restore();
  net = undefined;
  went = [];
  keepCrew({ fallback: "" });
});
const go = (route: Route) => went.push(href(route));

const app = (over: Partial<Client>): Client =>
  ({
    surface: "slack",
    enabled: true,
    version: 1,
    agents: ["*"],
    default_agent: "",
    default_resolved: { agent: "helper", from: "workspace" },
    credentials: { token: { set: false }, signing_secret: { set: false } },
    identity: {},
    ...over,
  }) as Client;
const server = () =>
  app({
    id: "slack-app-t1",
    name: "Slack app",
    managed: "app",
    identity: { team: "T1" },
    slack: { people: { U1: "ana" } },
  });
const hq = () =>
  app({
    id: "slack-t2",
    name: "Acme HQ",
    managed: "installation",
    identity: { team: "T2", app_id: "A1" },
    enabled: false,
    capabilities: { events: [], actions: [], deliver_outcomes: false },
  });
const github = () =>
  app({
    id: "github-7",
    name: "Acme on GitHub",
    surface: "github",
    managed: "installation",
    identity: { owners: ["acme"], installation: "7" },
  });

/** A server that keeps what it is sent, as the real one does. */
function installed(list: Client[], over: Parameters<typeof stubFetch>[0] = {}) {
  const kept = new Map(list.map((c) => [c.id, c]));
  const routes: Parameters<typeof stubFetch>[0] = {
    "GET /api/v1/clients": () => ({
      clients: [...kept.values()],
      caps: { max: 10, max_per_surface: 10 },
    }),
    "GET /api/v1/agents": () => ({
      agents: [{ spec: { name: "helper" } }, { spec: { name: "triage" } }],
    }),
    "GET /api/v1/projects": () => ({ projects: [] }),
    "GET /api/v1/source-link-rules": () => [],
    "GET /api/v1/connections/presets": () => [],
  };
  for (const c of list) {
    routes[`GET /api/v1/clients/${c.id}/bindings`] = () => ({ bindings: [] });
    routes[`PUT /api/v1/clients/${c.id}`] = (body) => {
      const next = { ...kept.get(c.id), ...(body as object) } as Client;
      kept.set(c.id, next);
      return next;
    };
    routes[`DELETE /api/v1/clients/${c.id}`] = () => void kept.delete(c.id);
  }
  net = stubFetch({ ...routes, ...over });
}
const puts = () => (net?.seen ?? []).filter((r) => r.method === "PUT");
const open = (name: string, section?: AppSection, canWrite = true) =>
  render(
    <AppPage surface="slack" app={name} section={section} canWrite={canWrite} onNavigate={go} />,
  );

test("Apps lists each installation of an app on its own row, with who answers and its switch", async () => {
  installed([server(), hq(), github()]);
  render(<Apps canWrite canGovern onNavigate={go} />);
  const slack = await screen.findByRole("table", { name: "Slack" });
  const links = within(slack).getAllByRole("link");
  assert.deepEqual(
    links.map((l) => l.getAttribute("href")),
    ["/settings/apps/slack/slack-app", "/settings/apps/slack/slack-t2"],
  );
  assert.equal(within(slack).getAllByText("from the workspace").length, 2);
  assert.ok(screen.getByRole("table", { name: "GitHub" }));
  assert.deepEqual(underTitle(), []);

  // One installation is turned on alone: the other's record is not sent.
  fireEvent.click(within(slack).getByRole("checkbox", { name: "Acme HQ: Answers here" }));
  await waitFor(() => assert.equal(puts().length, 1));
  assert.equal(puts()[0]?.path, "/api/v1/clients/slack-t2");
  assert.equal((puts()[0]?.body as Client).enabled, true);
  // On, it still hears nothing until it is told what to take in, and the row says so.
  assert.equal((await within(slack).findAllByText("Takes nothing in yet")).length, 2);
});

test("someone who may not change apps sees them and can turn none", async () => {
  installed([server()]);
  render(<Apps canWrite={false} canGovern={false} onNavigate={go} />);
  const box = await screen.findByRole("checkbox", { name: "Slack app: Answers here" });
  assert.equal((box as HTMLInputElement).disabled, true);
  assert.equal(screen.queryByRole("button", { name: /Add|Set Up/ }), null);
});

test("the workspace's own default is changed from Apps, keeping the rest of its record", async () => {
  let sent: unknown;
  installed([server()], {
    "GET /api/v1/projects/~/agents": () => ({ version: 3, enable: ["helper"], default: "" }),
    "PUT /api/v1/projects/~/agents": (body) => {
      sent = body;
      return { version: 4, enable: ["helper"], default: "triage" };
    },
  });
  render(<Apps canWrite canGovern onNavigate={go} />);
  const pick = (await screen.findByLabelText("Answers when nobody is named")) as HTMLSelectElement;
  await waitFor(() => assert.ok([...pick.options].some((o) => o.value === "triage")));
  const reads = net?.seen.filter((r) => r.path === "/api/v1/clients").length ?? 0;
  fireEvent.change(pick, { target: { value: "triage" } });
  await waitFor(() => assert.equal(pick.value, "triage"));
  assert.deepEqual(sent, { version: 3, enable: ["helper"], default: "triage" });
  // Every app that follows it is read again.
  await waitFor(() =>
    assert.equal(net?.seen.filter((r) => r.path === "/api/v1/clients").length, reads + 1),
  );
});

test("an app's page is one column: its settings, its credentials, and a row for each longer part", async () => {
  installed([server()], {
    "GET /api/v1/clients/slack-app-t1/bindings": () => ({
      bindings: [{ project: "Launch", channel: "general", slack_channel: "C1" }],
    }),
  });
  open("slack-app");
  assert.ok(await screen.findByRole("heading", { name: "Slack app", level: 1 }));
  assert.equal(screen.queryByRole("tab"), null);
  assert.equal(screen.queryByRole("navigation", { name: "Slack app" }), null, "no second menu");
  const rows = await screen.findByRole("region", { name: "Channels, people and access" });
  await within(rows).findByText("1 linked");
  await within(rows).findByText("No rules");
  assert.deepEqual(
    within(rows)
      .getAllByRole("link")
      .map((l) => [l.textContent, l.getAttribute("href")]),
    [
      ["Channels1 linked", "/settings/apps/slack/slack-app/channels"],
      ["People1 named", "/settings/apps/slack/slack-app/people"],
      ["LinksNo rules", "/settings/apps/slack/slack-app/links"],
      ["Events and ActionsEverything on", "/settings/apps/slack/slack-app/capabilities"],
      ["Activity", "/settings/apps/slack/slack-app/activity"],
    ],
  );
  fireEvent.click(within(rows).getByRole("link", { name: /Channels/ }));
  assert.deepEqual(went, ["/settings/apps/slack/slack-app/channels"]);
});

test("a part's page is headed by its path, and each step of it leads back", async () => {
  installed([server()]);
  open("slack-app", "channels");
  assert.ok(await screen.findByRole("heading", { name: "Channels", level: 1 }));
  const path = screen.getByRole("navigation", { name: "Breadcrumb" });
  fireEvent.click(within(path).getByRole("button", { name: "Slack app" }));
  fireEvent.click(within(path).getByRole("button", { name: "Apps" }));
  assert.deepEqual(went, ["/settings/apps/slack/slack-app", "/settings/apps"]);
});

test("an address that names the app by its id, or without its surface, is put right", async () => {
  installed([server()]);
  render(<AppPage app="slack-app-t1" section="channels" canWrite onNavigate={go} />);
  await waitFor(() => assert.deepEqual(went, ["/settings/apps/slack/slack-app/channels"]));
});

test("an app that is not installed says so and leads to the list", async () => {
  installed([server()]);
  open("gone");
  await screen.findByText("That app is not installed here.");
  fireEvent.click(screen.getByRole("button", { name: "See Apps" }));
  assert.deepEqual(went, ["/settings/apps"]);
});

test("an app with no default says whose it follows, and an administrator names one for it", async () => {
  installed([server()]);
  open("slack-app");
  const pick = (await screen.findByLabelText("Default agent")) as HTMLSelectElement;
  assert.equal(pick.value, "");
  assert.match(pick.selectedOptions[0]?.textContent ?? "", /^Workspace default \(helper\)$/i);
  await waitFor(() => assert.ok([...pick.options].some((o) => o.value === "triage")));
  fireEvent.change(pick, { target: { value: "triage" } });
  await waitFor(() => assert.equal(puts().length, 1));
  const body = puts()[0]?.body as Client;
  assert.equal(body.default_agent, "triage");
  assert.equal("credentials" in body, false, "a setting never sends a secret");
});

test("a refused change goes back to what is kept and says why", async () => {
  installed([server()], {
    "PUT /api/v1/clients/slack-app-t1": () =>
      new Response(JSON.stringify({ error: "triage is not one of this app's agents" }), {
        status: 400,
      }),
  });
  open("slack-app");
  const pick = (await screen.findByLabelText("Default agent")) as HTMLSelectElement;
  await waitFor(() => assert.ok([...pick.options].some((o) => o.value === "triage")));
  fireEvent.change(pick, { target: { value: "triage" } });
  await screen.findByText("triage is not one of this app's agents");
  assert.equal(pick.value, "");
});

test("a new installation says it takes nothing in yet and leads to where that is chosen", async () => {
  installed([hq()]);
  open("slack-t2");
  const choose = await screen.findByRole("link", { name: "Set Up" });
  fireEvent.click(choose);
  assert.deepEqual(went, ["/settings/apps/slack/slack-t2/capabilities"]);
});

test("an app that hears and may not post says so, on its page and in the list", async () => {
  const hears = {
    ...hq(),
    enabled: true,
    capabilities: { events: ["message"], actions: [], deliver_outcomes: false },
  } as Client;
  installed([hears]);
  const page = open("slack-t2");
  assert.ok(await screen.findByRole("link", { name: "Set Up" }));
  assert.equal(screen.getAllByText("May not reply yet").length, 2);
  page.unmount();
  render(<Apps canWrite canGovern={false} onNavigate={go} />);
  const slack = await screen.findByRole("table", { name: "Slack" });
  // Once in the Answers column, and once under the name for a list too narrow for it.
  assert.equal(within(slack).getAllByText("May not reply yet").length, 2);
});

test("the platform's Slack app takes tokens or references, never shows them, and can go back", async () => {
  const sent: unknown[] = [];
  const given = (app_token: { set: boolean; ref?: string }) => ({
    ...server(),
    credentials: { ...server().credentials, app_token },
  });
  installed([server()], {
    "PUT /api/v1/clients/slack-app-t1/app-tokens": (body) => {
      sent.push(body);
      const { ref } = (body as { app_token: { ref?: string } }).app_token;
      return given(ref ? { set: true, ref } : { set: true });
    },
    "DELETE /api/v1/clients/slack-app-t1/app-tokens": server,
  });
  open("slack-app");
  const group = await screen.findByRole("region", { name: "Credentials" });
  const change = async (source: string, typed?: string) => {
    fireEvent.click(within(group).getByRole("button", { name: "Change" }));
    const form = await screen.findByRole("form", { name: "Change credentials" });
    fireEvent.click(within(form).getByRole("button", { name: source }));
    if (typed !== undefined)
      fireEvent.change(within(form).getByLabelText(/^App-level token/), {
        target: { value: typed },
      });
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));
    return form;
  };
  assert.equal(within(group).getAllByText("Platform").length, 2);

  const form = await change("Stored Here");
  await within(form).findByText("Give at least one.");
  fireEvent.change(within(form).getByLabelText(/^App-level token/), {
    target: { value: " xapp-secret " },
  });
  // What was typed as a secret is not carried over to be shown as a reference.
  fireEvent.click(within(form).getByRole("button", { name: "Reference" }));
  assert.equal((within(form).getByLabelText(/^App-level token/) as HTMLInputElement).value, "");
  fireEvent.click(within(form).getByRole("button", { name: "Stored Here" }));
  fireEvent.change(within(form).getByLabelText(/^App-level token/), {
    target: { value: " xapp-secret " },
  });
  fireEvent.click(within(form).getByRole("button", { name: "Save" }));
  await waitFor(() => assert.equal(screen.queryByRole("form"), null));
  // Only the one given is sent: the other stays in use.
  assert.deepEqual(sent, [{ app_token: { value: "xapp-secret" } }]);
  assert.ok(within(group).getByText("Stored here"));
  assert.ok(!document.body.textContent?.includes("xapp-secret"));

  await change("Reference", "env:HUMAGEN_SLACK_APP_TOKEN");
  assert.ok(await within(group).findByText("env:HUMAGEN_SLACK_APP_TOKEN"));
  assert.deepEqual(sent[1], { app_token: { ref: "env:HUMAGEN_SLACK_APP_TOKEN" } });

  await change("Platform");
  await waitFor(() => assert.equal(within(group).getAllByText("Platform").length, 2));
  assert.equal(net?.seen.filter((r) => r.method === "DELETE").length, 1);
});

/** Opens the one way to add an app to a surface, and answers its drawer. */
async function setUp(surface: "Slack" | "GitHub") {
  render(<Apps canWrite canGovern={false} onNavigate={go} />);
  fireEvent.click(await screen.findByRole("button", { name: `Set Up ${surface}` }));
  return within(await screen.findByRole("dialog", { name: `Set up ${surface}` }));
}
const type = (label: HTMLElement, value: string) => fireEvent.change(label, { target: { value } });

test("Set Up stores an app and its tokens, then opens its page to configure it", async () => {
  let created: unknown;
  installed([], {
    "POST /api/v1/clients": (body) => {
      created = body;
      return app({ id: "acme-slack", name: "Acme Slack", identity: { team: "T0123ABC" } });
    },
  });
  const drawer = await setUp("Slack");
  type(drawer.getByLabelText("Name"), " Acme Slack ");
  type(drawer.getByLabelText("Slack team ID"), "T0123ABC");
  type(drawer.getByLabelText("Bot token"), "xoxb-secret");
  fireEvent.submit(drawer.getByRole("form"));
  await drawer.findByText("Give both.");
  assert.equal(created, undefined);
  type(drawer.getByLabelText("Signing secret"), "signing");
  fireEvent.submit(drawer.getByRole("form"));
  await waitFor(() => assert.deepEqual(went, ["/settings/apps/slack/acme-slack"]));
  // It is only the app. Who answers and what it may reach follow the workspace until they are set.
  assert.deepEqual(created, {
    name: "Acme Slack",
    surface: "slack",
    identity: { team: "T0123ABC" },
    default_agent: "",
    agents: [],
    enabled: true,
    credentials: { token: { value: "xoxb-secret" }, signing_secret: { value: "signing" } },
  });
  assert.ok(!document.body.textContent?.includes("xoxb-secret"));
});

test("a GitHub app is set up on references, or on a private key that keeps its lines", async () => {
  const created: Record<string, unknown>[] = [];
  installed([], {
    "POST /api/v1/clients": (body) => {
      created.push(body as Record<string, unknown>);
      return app({ id: "acme", name: "Acme", surface: "github", identity: { owners: ["acme"] } });
    },
  });
  let drawer = await setUp("GitHub");
  const about = () => {
    type(drawer.getByLabelText("Name"), "Acme");
    type(drawer.getByLabelText(/^GitHub accounts/), " acme, octo ");
    type(drawer.getByLabelText("App ID (optional)"), "45");
    type(drawer.getByLabelText("Installation ID (optional)"), "1234");
  };
  about();
  fireEvent.click(drawer.getByRole("button", { name: "Reference" }));
  type(drawer.getByLabelText("Token or private key"), "env:HUMAGEN_GITHUB_TOKEN");
  type(drawer.getByLabelText("Webhook secret"), "env:HUMAGEN_GITHUB_WEBHOOK_SECRET");
  fireEvent.submit(drawer.getByRole("form"));
  await waitFor(() => assert.equal(created.length, 1));
  assert.deepEqual(created[0]?.identity, {
    owners: ["acme", "octo"],
    app_id: "45",
    installation: "1234",
  });
  assert.deepEqual(created[0]?.credentials, {
    token: { ref: "env:HUMAGEN_GITHUB_TOKEN" },
    signing_secret: { ref: "env:HUMAGEN_GITHUB_WEBHOOK_SECRET" },
  });
  cleanup();

  drawer = await setUp("GitHub");
  about();
  const key = drawer.getByLabelText(/^Token or private key/);
  assert.equal(key.tagName, "TEXTAREA");
  type(key, "-----BEGIN RSA PRIVATE KEY-----\nabc\n-----END RSA PRIVATE KEY-----\n");
  type(drawer.getByLabelText("Webhook secret"), "hook");
  fireEvent.submit(drawer.getByRole("form"));
  await waitFor(() => assert.equal(created.length, 2));
  assert.deepEqual((created[1]?.credentials as { token: unknown }).token, {
    value: "-----BEGIN RSA PRIVATE KEY-----\nabc\n-----END RSA PRIVATE KEY-----",
  });
});

test("a refused app keeps what was typed, and says why", async () => {
  installed([], {
    "POST /api/v1/clients": () =>
      new Response(
        JSON.stringify({
          error: 'clients: already exists: "Acme HQ" already answers for that Slack workspace',
        }),
        { status: 409 },
      ),
  });
  const drawer = await setUp("Slack");
  type(drawer.getByLabelText("Name"), "Trial");
  type(drawer.getByLabelText("Slack team ID"), "T0123ABC");
  type(drawer.getByLabelText("Bot token"), "xoxb-1");
  type(drawer.getByLabelText("Signing secret"), "signing");
  fireEvent.submit(drawer.getByRole("form"));
  await drawer.findByText('"Acme HQ" already answers for that Slack workspace');
  assert.equal((drawer.getByLabelText("Bot token") as HTMLInputElement).value, "xoxb-1");
  assert.equal((drawer.getByLabelText("Slack team ID") as HTMLInputElement).value, "T0123ABC");
  assert.deepEqual(went, []);
});

test("where the platform can sign in, Set Up offers that first and tokens beside it", async () => {
  installed([], {
    "GET /api/v1/connections/presets": () => [
      { id: "slack", name: "Slack", kind: "client_oauth", available: true, connected: false },
    ],
  });
  render(<Apps canWrite canGovern={false} onNavigate={go} />);
  await waitFor(() => assert.ok(net?.seen.some((r) => r.path === "/api/v1/connections/presets")));
  await screen.findByText("Not in Slack yet");
  fireEvent.click(screen.getByRole("button", { name: "Set Up Slack" }));
  const drawer = within(await screen.findByRole("dialog", { name: "Set up Slack" }));
  assert.ok(await drawer.findByRole("button", { name: "Continue to Slack" }));
  fireEvent.click(drawer.getByRole("button", { name: "Tokens" }));
  assert.ok(drawer.getByLabelText("Bot token"));
});

test("one installation is disconnected after a question, and the server's app cannot be", async () => {
  installed([server(), hq()]);
  const view = open("slack-t2");
  fireEvent.click(await screen.findByRole("button", { name: "Remove" }));
  await screen.findByText("Remove only Acme HQ and its settings?");
  assert.ok(!net?.seen.some((r) => r.method === "DELETE"));
  fireEvent.click(screen.getByRole("button", { name: "Remove" }));
  await waitFor(() => assert.deepEqual(went, ["/settings/apps"]));
  assert.deepEqual(
    net?.seen.filter((r) => r.method === "DELETE").map((r) => r.path),
    ["/api/v1/clients/slack-t2"],
  );
  view.unmount();

  open("slack-app");
  await screen.findByRole("heading", { name: "Slack app", level: 1 });
  assert.equal(screen.queryByRole("button", { name: /Disconnect|Remove/ }), null);
});

test("an app the server's configuration keeps is read here and changed there", async () => {
  installed([app({ id: "env-slack", name: "Slack", managed: "env", identity: { team: "T9" } })]);
  open("env-slack");
  await screen.findByRole("note");
  assert.equal((screen.getByLabelText("Default agent") as HTMLSelectElement).disabled, true);
  assert.equal((screen.getByLabelText("Answers here") as HTMLInputElement).disabled, true);
  assert.equal(screen.queryByRole("button", { name: /Change|Remove/ }), null);
  // Its tokens are the platform's, not ones this workspace stored.
  const group = within(screen.getByRole("region", { name: "Credentials" }));
  assert.equal(group.getAllByText("Platform").length, 2);
});
