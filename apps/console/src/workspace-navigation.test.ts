import assert from "node:assert/strict";
import { test } from "node:test";
import { defaultCopy } from "@humagen/components/copy";
import { documentTitle, href, parse, type Route } from "./route.ts";
import { hubTabs, settingsPageLabel, sidebarPlaces, workspaceHub } from "./workspace-navigation.ts";

const nav = defaultCopy.navigation;

test("Settings pages have one navigation frame without a legacy Operations tab strip", () => {
  for (const [path, label] of [
    ["/settings/people", "People"],
    ["/settings/usage", "Usage"],
    ["/settings/health", "Health"],
    ["/operations/policies", nav.policies],
    ["/settings/audit", "Audit"],
    ["/agent-controls", nav.controls],
  ] as const) {
    const route = parse(path, "");
    assert.equal(settingsPageLabel(route), label, path);
    assert.equal(workspaceHub(route), null, path);
  }
  // Projects has its own place in the sidebar, not under Settings.
  assert.equal(settingsPageLabel(parse("/projects", "")), undefined);
  assert.equal(workspaceHub({ page: "operations", section: "context" }), "operations");
  assert.equal(settingsPageLabel({ page: "operations", section: "context" }), undefined);
});

test("Skills is a place of its own beside Agents, its address keeps its selection, and deliverables are in Library", () => {
  const route: Route = {
    page: "library",
    section: "skills",
    scope: "personal",
    skill: "sk-one",
    version: 2,
    file: "references/style.md",
    libraryTab: "contents",
  };
  const url = new URL(href(route), "http://localhost");
  assert.deepEqual(parse(url.pathname, url.search), route);
  // The sidebar lists Skills, Library and the Store beside Agents, so no tab strip joins them.
  assert.equal(workspaceHub(route), null);
  const tabs = hubTabs("agents", route, () => true);
  assert.deepEqual(
    tabs.map((tab) => tab.label),
    [nav.agents],
  );
  assert.deepEqual(
    tabs.filter((tab) => tab.active),
    [],
  );
  const skills = sidebarPlaces(() => true).find((place) => place.id === "skills");
  assert.equal(skills?.label, nav.skills);
  assert.equal(href(skills!.route), "/library/skills");
  // A deliverable opens the Library filtered to work made by agents, with that file chosen.
  const deliverable: Route = { page: "files", tab: "deliverables", artifact: "file-one" };
  assert.equal(workspaceHub(deliverable), null);
  const link = new URL(href(deliverable), "http://localhost");
  const opened = parse(link.pathname, link.search);
  assert.equal(href(opened), href(deliverable));
  assert.equal(opened.page === "files" && opened.by, "agents");
  assert.equal(opened.page === "files" && opened.artifact, "file-one");
});

test("consolidated tabs retain native permissions and alert rule discovery", () => {
  assert.deepEqual(
    hubTabs("library", { page: "new" }, (permission) => permission === "runs:read").map(
      (tab) => tab.label,
    ),
    ["Memory"],
  );
  // Memory is on each agent's page, not a tab of the Agents hub, and Assignments is in
  // Workspace settings: the hub's one tab is Agents, for whoever may read agents.
  assert.deepEqual(
    hubTabs("agents", { page: "new" }, (permission) => permission === "runs:read"),
    [],
  );
  assert.deepEqual(
    hubTabs("agents", { page: "new" }, (permission) => permission === "agents:read").map(
      (tab) => tab.label,
    ),
    [nav.agents],
  );
  assert.deepEqual(
    hubTabs(
      "operations",
      { page: "monitor", tab: "rules" },
      (permission) => permission === "alerts:read",
    ).map((tab) => ({ label: tab.label, active: tab.active, href: href(tab.route) })),
    [{ label: "Health", active: false, href: "/settings/health" }],
  );
  assert.deepEqual(
    hubTabs("operations", { page: "new" }, () => false),
    [],
  );
});

test("Notifications is one page with one title: no tab strip above it", () => {
  for (const route of [
    { page: "inbox", message: "review-one" },
    { page: "notifications" },
    { page: "monitor", tab: "rules" },
  ] as const) {
    assert.equal(workspaceHub(route), "notifications");
    const link = new URL(href(route), "http://localhost");
    // The mailbox is Alerts > Updates (RFC 0019), at the message a link names.
    assert.deepEqual(
      parse(link.pathname, link.search),
      route.page === "monitor"
        ? { page: "alerts", tab: "watching" }
        : {
            page: "alerts",
            tab: "updates",
            ...("message" in route ? { message: route.message } : {}),
          },
    );
    assert.deepEqual(
      hubTabs("notifications", route, () => true),
      [],
    );
  }
});

test("Knowledge is a kind in Library, and a corpus and its sources sit under no hub", () => {
  for (const route of [
    { page: "corpus", name: "hr-policies", tab: "access" },
    { page: "context", corpus: "hr-policies", source: "handbook" },
    { page: "context", source: "handbook" },
  ] as Route[])
    assert.equal(workspaceHub(route), null);
  const knowledge = new URL(href({ page: "knowledge" }), "http://localhost");
  assert.deepEqual(parse(knowledge.pathname, knowledge.search), {
    page: "files",
    kind: "knowledge",
  });
});

test("Assignments keeps its address and is no tab of the Agents hub", () => {
  for (const route of [
    { page: "assignments" },
    { page: "assignments", agent: "helper" },
  ] as Route[]) {
    const link = new URL(href(route), "http://localhost");
    assert.equal(href(parse(link.pathname, link.search)), href(route));
    // The Agents page's Assignments button opens Workspace settings, where each job's agent is set.
    assert.equal(workspaceHub(route), null);
    const tabs = hubTabs("agents", route, () => true);
    assert.deepEqual(
      tabs.map((tab) => tab.label),
      [nav.agents],
    );
    assert.deepEqual(
      tabs.filter((tab) => tab.active),
      [],
    );
  }
  // The network is still under Agents, where an agent's page opens it.
  const network = hubTabs("agents", { page: "agent-network", agent: "helper" }, () => true);
  assert.deepEqual(
    network.filter((tab) => tab.active).map((tab) => tab.label),
    [nav.agents],
  );
});

test("the sidebar's places have one name each, the one their page and browser tab use", () => {
  const places = sidebarPlaces(() => true);
  assert.deepEqual(
    places.map((place) => place.id),
    [
      "sessions",
      "alerts",
      "approvals",
      "projects",
      "agents",
      "skills",
      "files",
      "automations",
      "store",
    ],
  );
  for (const place of places) {
    assert.equal(documentTitle(place.route), `${place.label} - Humagen`, place.id);
  }
  // Files, deliverables and knowledge are one place, by one name.
  assert.equal(places.find((place) => place.id === "files")?.label, nav.files);
  assert.equal(nav.automations, defaultCopy.automations.title);
  assert.equal(nav.projects, defaultCopy.projects.title);
  assert.equal(nav.alerts, defaultCopy.attention.table.label);
  assert.equal(nav.people, defaultCopy.directory.title);
  assert.equal(nav.usage, defaultCopy.usagePage.title);
  assert.equal(nav.health, defaultCopy.health.title);
  assert.equal(nav.assignments, defaultCopy.operations.assignments);
  // Search calls sessions what the sidebar does.
  assert.equal(defaultCopy.projectSwitcher.conversations, nav.sessions);
});

test("a place the reader may not open is not offered", () => {
  assert.deepEqual(
    sidebarPlaces(() => false),
    [],
  );
  assert.deepEqual(
    sidebarPlaces((p) => p === "artifacts:read").map((place) => href(place.route)),
    ["/files"],
  );
  // Knowledge alone opens Library too, where corpora are a kind.
  assert.deepEqual(
    sidebarPlaces((p) => p === "knowledge:read").map((place) => href(place.route)),
    ["/files"],
  );
});
