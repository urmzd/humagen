import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { App } from "./App.tsx";
import { stubFetch } from "./dom.ts";

// Places that are reached from another page, through the whole console: an
// agent's setup and handoffs from its Overview, General's Assignments from
// Agents, and the durable work items from Automations.

// The console's live streams, which these tests never feed.
const g = globalThis as { EventSource?: unknown };
const realSource = g.EventSource;
let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  cleanup();
  net?.restore();
  net = undefined;
  g.EventSource = realSource;
  window.history.replaceState(null, "", "/");
});

const lead = {
  spec: { name: "lead", provider: "anthropic", model: "m", system_prompt: "Lead." },
  rev: 2,
  hash: "h",
  created_by: "ada",
  created_at: "2026-11-20T00:00:00Z",
};

function open(path: string, permissions: string[], roles: string[] = ["member"]) {
  window.history.replaceState(null, "", path);
  g.EventSource = class {
    onopen = null;
    onerror = null;
    onmessage = null;
    addEventListener() {}
    close() {}
  };
  net = stubFetch({
    "GET /api/me": () => ({
      principal: { subject: "ada", tenant: "acme", kind: "user", name: "Ada", roles },
      permissions,
    }),
    "GET /api/branding": () => ({ name: "Humagen", title: "Humagen" }),
    "GET /api/agents": () => ({ agents: [lead] }),
    "GET /api/agent-roster": () => ({
      // Made by the builder and not past its setup yet: a Draft.
      controls: { lead: { paused: true, pause_reason: "setup", version: 1, state: "paused" } },
      window_days: 31,
    }),
    "GET /api/agents/lead/skills": () => ({
      agent: "lead",
      agent_revision: 2,
      version: 0,
      skills: [],
    }),
    "GET /api/agents/lead/history": () => ({ revisions: [lead] }),
    "GET /api/schedules": () => ({ schedules: [], presets: [] }),
    "GET /api/assignments": () => [],
  });
  render(<App />);
}

test("a Draft agent's Overview offers Resume Setup, and every agent's offers its handoffs", async () => {
  open("/agents/lead/overview", ["agents:read", "agents:write", "runs:read"]);
  const resume = await screen.findByRole("link", { name: "Resume Setup" });
  assert.equal(resume.getAttribute("href"), "/agents/lead/setup");
  const handoffs = screen.getByRole("link", { name: "Open Handoffs" });
  assert.equal(handoffs.getAttribute("href"), "/agent-network?agent=lead");
});

test("Agents offers Assignments only to whoever Settings lists General for, and it opens General's Assignments", async () => {
  open("/agents", ["agents:read", "runs:read"]);
  await screen.findByRole("heading", { name: "Agents" });
  await new Promise((r) => setTimeout(r, 50));
  assert.equal(screen.queryByRole("button", { name: "Assignments" }), null);
  cleanup();
  net?.restore();
  open("/agents", ["agents:read", "agents:write", "runs:read"], ["admin"]);
  fireEvent.click(await screen.findByRole("button", { name: "Assignments" }));
  await waitFor(() => assert.equal(window.location.pathname, "/settings/workspace/assignments"));
});

test("Automations' menu opens the work items for a reader of runs, and offers no menu to anyone else", async () => {
  open("/automations", ["schedules:read", "runs:read"]);
  fireEvent.click(await screen.findByRole("button", { name: "More" }));
  fireEvent.click(within(screen.getByRole("menu")).getByRole("menuitem", { name: "Work Items" }));
  await waitFor(() => assert.equal(window.location.pathname, "/assignments"));
  await screen.findByRole("heading", { name: "Work Items" });
  cleanup();
  net?.restore();
  open("/automations", ["schedules:read"]);
  await screen.findByRole("heading", { name: "Automations" });
  await new Promise((r) => setTimeout(r, 50));
  assert.equal(screen.queryByRole("button", { name: "More" }), null);
});
