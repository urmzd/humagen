import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { AppPage } from "./AppPage.tsx";
import { stubFetch } from "./dom.ts";

let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  cleanup();
  net?.restore();
  net = undefined;
});

const page = () => (
  <AppPage surface="github" app="acme" section="rules" canWrite onNavigate={() => {}} />
);

/**
 * Chooses one of a row's actions from the arrow beside its control, as a
 * person does once the item is theirs; returns the arrow, where focus goes back.
 */
async function choose(row: HTMLElement, name: string, action: string) {
  const more = within(row).getByRole("button", { name: `More for ${name}` });
  more.focus();
  fireEvent.keyDown(more, { key: "Enter" });
  fireEvent.click(await screen.findByRole("menuitem", { name: action }));
  return more;
}

/**
 * Waits until the stub has answered a request, on plain timers. A waitFor
 * started while a request is in flight can stall happy-dom here, so the
 * page is observed only after the answer is in.
 */
async function sent(method: string, path: string) {
  for (let i = 0; i < 200; i++) {
    if (net?.seen.some((r) => r.method === method && r.path === path)) break;
    await new Promise((done) => setTimeout(done, 5));
  }
  await new Promise((done) => setTimeout(done, 30));
}

/** A GitHub app installed for acme, with one rule. */
function githubApp() {
  const client = {
    id: "acme-github",
    name: "Acme GitHub",
    surface: "github" as const,
    enabled: true,
    managed: "installation",
    version: 3,
    identity: { owners: ["acme"] },
    credentials: { token: {}, signing_secret: {} },
    default_agent: "code-reviewer",
    agents: ["code-reviewer", "triage"],
    github: {
      automations: [
        {
          name: "review-prs",
          repository: "acme/api",
          event: "pull_request" as const,
          action: "opened",
          agent: "code-reviewer",
          instructions: "Review the change.",
          paused: false,
        },
      ],
    },
  };
  return client;
}

test("the GitHub app's Rules page holds the rules that start a session, saved on the app", async () => {
  const client = githubApp();
  net = stubFetch({
    "GET /api/v1/clients": () => ({ clients: [client], caps: { max: 10, max_per_surface: 10 } }),
    "GET /api/v1/agents": () => ({
      agents: [{ spec: { name: "code-reviewer" } }, { spec: { name: "triage" } }],
    }),
    "GET /api/v1/projects": () => ({ projects: [] }),
    "PUT /api/v1/clients/acme-github": (body) => ({ ...client, ...(body as object), version: 4 }),
  });
  render(page());
  const rules = await screen.findByRole("region", { name: "Start a session when" });
  const rule = within(rules).getByRole("listitem", { name: "review-prs" });
  assert.ok(within(rule).getByText("Pull request opened"));
  assert.ok(within(rule).getByText("acme/api → @code-reviewer"));

  fireEvent.click(within(rules).getByRole("button", { name: "Add Rule" }));
  const form = within(rules).getByRole("form", { name: "New rule" });
  fireEvent.change(within(form).getByLabelText(/^Name/), { target: { value: "triage-issues" } });
  fireEvent.change(within(form).getByLabelText(/^Repository/), { target: { value: "acme/api" } });
  fireEvent.change(within(form).getByLabelText(/^Event/), { target: { value: "issues" } });
  await waitFor(() =>
    assert.ok(within(form).getByRole("option", { name: "@triage" }), "routable agents load"),
  );
  fireEvent.change(within(form).getByLabelText(/^Agent/), { target: { value: "triage" } });
  fireEvent.change(within(form).getByLabelText(/^Instructions/), {
    target: { value: "Label and route the issue." },
  });
  fireEvent.click(within(form).getByRole("button", { name: "Save Rule" }));
  await sent("PUT", "/api/v1/clients/acme-github");
  const body = net.seen.find((r) => r.method === "PUT")?.body as {
    github: { automations: { name: string; event: string; action: string; agent: string }[] };
  };
  assert.deepEqual(
    body.github.automations.map((a) => [a.name, a.event, a.action, a.agent]),
    [
      ["review-prs", "pull_request", "opened", "code-reviewer"],
      ["triage-issues", "issues", "opened", "triage"],
    ],
  );
});

test("a rule answers with a review or a reply, a pull request rule reviewing unless told", async () => {
  const client = githubApp();
  net = stubFetch({
    "GET /api/v1/clients": () => ({ clients: [client], caps: { max: 10, max_per_surface: 10 } }),
    "GET /api/v1/agents": () => ({ agents: [{ spec: { name: "code-reviewer" } }] }),
    "GET /api/v1/projects": () => ({ projects: [] }),
    "PUT /api/v1/clients/acme-github": (body) => ({ ...client, ...(body as object), version: 4 }),
  });
  render(page());
  const rules = await screen.findByRole("region", { name: "Start a session when" });

  // A stored pull request rule without a shape reads as the review it is.
  const rule = within(rules).getByRole("listitem", { name: "review-prs" });
  await choose(rule, "review-prs", "Edit");
  const edit = within(rules).getByRole("form", { name: "Edit review-prs" });
  const shape = () => within(edit).getByLabelText(/^Answers with/) as HTMLSelectElement;
  assert.equal(shape().value, "review");
  assert.deepEqual(
    within(shape())
      .getAllByRole("option")
      .map((o) => o.textContent),
    ["Review", "Reply"],
  );

  // A check run replies unless told, and an issue or a push cannot review.
  fireEvent.change(within(edit).getByLabelText(/^Event/), { target: { value: "check_run" } });
  assert.equal(shape().value, "reply");
  for (const event of ["issues", "push"]) {
    fireEvent.change(within(edit).getByLabelText(/^Event/), { target: { value: event } });
    assert.equal(within(edit).queryByLabelText(/^Answers with/), null, event);
  }
  fireEvent.change(within(edit).getByLabelText(/^Event/), { target: { value: "pull_request" } });
  assert.equal(shape().value, "review");

  fireEvent.change(shape(), { target: { value: "reply" } });
  fireEvent.click(within(edit).getByRole("button", { name: "Save Rule" }));
  await sent("PUT", "/api/v1/clients/acme-github");
  const body = net.seen.find((r) => r.method === "PUT")?.body as {
    github: { automations: { name: string; event: string; shape?: string }[] };
  };
  assert.deepEqual(
    body.github.automations.map((a) => [a.name, a.event, a.shape]),
    [["review-prs", "pull_request", "reply"]],
  );
});

test("a rule's answer stays through an event that offers it, and comes back with its own event", async () => {
  const client = githubApp();
  client.github.automations[0] = { ...client.github.automations[0], shape: "reply" } as never;
  net = stubFetch({
    "GET /api/v1/clients": () => ({ clients: [client], caps: { max: 10, max_per_surface: 10 } }),
    "GET /api/v1/agents": () => ({ agents: [{ spec: { name: "code-reviewer" } }] }),
    "GET /api/v1/projects": () => ({ projects: [] }),
    "PUT /api/v1/clients/acme-github": (body) => ({ ...client, ...(body as object), version: 4 }),
  });
  render(page());
  const rules = await screen.findByRole("region", { name: "Start a session when" });
  const rule = within(rules).getByRole("listitem", { name: "review-prs" });
  await choose(rule, "review-prs", "Edit");
  const edit = within(rules).getByRole("form", { name: "Edit review-prs" });
  const shape = () => within(edit).getByLabelText(/^Answers with/) as HTMLSelectElement;
  const event = (value: string) =>
    fireEvent.change(within(edit).getByLabelText(/^Event/), { target: { value } });
  assert.equal(shape().value, "reply");

  // The stored answer comes back when the event returns to the rule's own.
  event("issues");
  assert.equal(within(edit).queryByLabelText(/^Answers with/), null);
  event("pull_request");
  assert.equal(shape().value, "reply");

  // A chosen answer stays between the two events that offer the choice.
  fireEvent.change(shape(), { target: { value: "review" } });
  event("check_run");
  assert.equal(shape().value, "review");
  event("pull_request");
  assert.equal(shape().value, "review");

  // An event without the choice clears it, and another event starts at its default.
  event("push");
  event("check_run");
  assert.equal(shape().value, "reply");
  event("pull_request");
  assert.equal(shape().value, "reply");

  fireEvent.click(within(edit).getByRole("button", { name: "Save Rule" }));
  await sent("PUT", "/api/v1/clients/acme-github");
  const body = net.seen.find((r) => r.method === "PUT")?.body as {
    github: { automations: { name: string; event: string; shape?: string }[] };
  };
  assert.deepEqual(
    body.github.automations.map((a) => [a.name, a.event, a.shape]),
    [["review-prs", "pull_request", "reply"]],
  );
});

test("a rule left at its default saves no shape, so the server's default holds", async () => {
  const client = githubApp();
  net = stubFetch({
    "GET /api/v1/clients": () => ({ clients: [client], caps: { max: 10, max_per_surface: 10 } }),
    "GET /api/v1/agents": () => ({ agents: [{ spec: { name: "code-reviewer" } }] }),
    "GET /api/v1/projects": () => ({ projects: [] }),
    "PUT /api/v1/clients/acme-github": (body) => ({ ...client, ...(body as object), version: 4 }),
  });
  render(page());
  const rules = await screen.findByRole("region", { name: "Start a session when" });
  fireEvent.click(within(rules).getByRole("button", { name: "Add Rule" }));
  const form = within(rules).getByRole("form", { name: "New rule" });
  assert.equal((within(form).getByLabelText(/^Answers with/) as HTMLSelectElement).value, "review");
  fireEvent.change(within(form).getByLabelText(/^Name/), { target: { value: "check-prs" } });
  fireEvent.change(within(form).getByLabelText(/^Repository/), { target: { value: "acme/api" } });
  await waitFor(() => assert.ok(within(form).getByRole("option", { name: "@code-reviewer" })));
  fireEvent.change(within(form).getByLabelText(/^Agent/), {
    target: { value: "code-reviewer" },
  });
  fireEvent.change(within(form).getByLabelText(/^Instructions/), {
    target: { value: "Check the change." },
  });
  fireEvent.click(within(form).getByRole("button", { name: "Save Rule" }));
  await sent("PUT", "/api/v1/clients/acme-github");
  const body = net.seen.find((r) => r.method === "PUT")?.body as {
    github: { automations: { name: string; shape?: string }[] };
  };
  assert.deepEqual(
    body.github.automations.map((a) => [a.name, "shape" in a]),
    [
      ["review-prs", false],
      ["check-prs", false],
    ],
  );
});

test("a rule the form cannot save says why before anything is sent", async () => {
  const client = githubApp();
  net = stubFetch({
    "GET /api/v1/clients": () => ({ clients: [client], caps: { max: 10, max_per_surface: 10 } }),
    "GET /api/v1/agents": () => ({ agents: [{ spec: { name: "code-reviewer" } }] }),
    "GET /api/v1/projects": () => ({ projects: [] }),
  });
  render(page());
  const rules = await screen.findByRole("region", { name: "Start a session when" });
  fireEvent.click(within(rules).getByRole("button", { name: "Add Rule" }));
  const form = within(rules).getByRole("form", { name: "New rule" });
  fireEvent.change(within(form).getByLabelText(/^Name/), { target: { value: "review-prs" } });
  fireEvent.click(within(form).getByRole("button", { name: "Save Rule" }));
  await within(form).findByText("A rule is already named review-prs.");
  assert.equal(
    net.seen.some((r) => r.method !== "GET"),
    false,
  );
});
