import assert from "node:assert/strict";
import { test } from "node:test";
import { defaultCopy } from "@humagen/components/copy";
import { documentTitle, href, parse, type Route } from "./route.ts";
import {
  hubTabs,
  phonePlaces,
  placeOf,
  settingsPageLabel,
  sidebarPlaces,
  workspaceHub,
} from "./workspace-navigation.ts";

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

test("Skills is a tab of Customize, its address keeps its selection, and deliverables are in Library", () => {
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
  assert.equal(workspaceHub(route), "customize");
  const tabs = hubTabs("customize", route, () => true);
  assert.deepEqual(
    tabs.map((tab) => [tab.label, href(tab.route), tab.active]),
    [
      [nav.agents, "/agents", false],
      [nav.skills, "/library/skills", true],
      [nav.automations, "/automations", false],
    ],
  );
  // The Agent Store is opened from Agents: Customize is lit there, and it is no tab (DES-197).
  assert.deepEqual(
    hubTabs("customize", { page: "agent-store" }, () => true),
    [],
  );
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
  // Customize shows the tabs a reader may open, and none to a reader who may open none.
  assert.deepEqual(
    hubTabs("customize", { page: "new" }, (permission) => permission === "runs:read"),
    [],
  );
  assert.deepEqual(
    hubTabs("customize", { page: "new" }, (permission) => permission === "agents:read").map(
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

test("Assignments keeps its address and is no tab of Customize", () => {
  for (const route of [
    { page: "assignments" },
    { page: "assignments", agent: "helper" },
  ] as Route[]) {
    const link = new URL(href(route), "http://localhost");
    assert.equal(href(parse(link.pathname, link.search)), href(route));
    // The Agents page's Assignments button opens Workspace settings, where each job's agent is set.
    assert.equal(workspaceHub(route), null);
  }
});

test("a page of one agent is in Customize and shows no tabs: its path heads it", () => {
  for (const route of [
    { page: "agent", name: "helper", tab: "prompt" },
    { page: "agent-create" },
    { page: "agent-network", agent: "helper" },
  ] as Route[]) {
    assert.equal(workspaceHub(route), "customize");
    assert.equal(placeOf(route), "customize");
    assert.deepEqual(
      hubTabs("customize", route, () => true),
      [],
    );
  }
});

test("the sidebar's places have one name each, the one their page and browser tab use", () => {
  const places = sidebarPlaces(() => true);
  assert.deepEqual(
    places.map((place) => [place.id, href(place.route)]),
    [
      ["inbox", "/alerts"],
      ["projects", "/projects"],
      ["files", "/files"],
      ["customize", "/agents"],
    ],
  );
  // Customize opens its first tab, whose page keeps its own name.
  for (const place of places.filter((place) => place.id !== "customize")) {
    assert.equal(documentTitle(place.route), `${place.label} - Humagen`, place.id);
  }
  // Files, deliverables and knowledge are one place, by one name.
  assert.equal(places.find((place) => place.id === "files")?.label, nav.files);
  assert.equal(nav.automations, defaultCopy.automations.title);
  assert.equal(nav.projects, defaultCopy.projects.title);
  assert.equal(nav.store, defaultCopy.agentStore.title);
  assert.equal(nav.alerts, defaultCopy.attention.table.label);
  assert.equal(nav.alerts, defaultCopy.attention.tabs.open);
  assert.equal(nav.approvals, defaultCopy.attention.tabs.approvals);
  assert.equal(nav.people, defaultCopy.directory.title);
  assert.equal(nav.usage, defaultCopy.usagePage.title);
  assert.equal(nav.health, defaultCopy.health.title);
  assert.equal(nav.assignments, defaultCopy.operations.assignments);
  // Search calls sessions what the sidebar does.
  assert.equal(defaultCopy.projectSwitcher.conversations, nav.sessions);
});

test("a phone's tab bar is sessions and the sidebar's places, and an address marks one of them", () => {
  assert.deepEqual(
    phonePlaces(() => true).map((place) => place.id),
    ["sessions", "inbox", "projects", "files", "customize"],
  );
  assert.deepEqual(
    phonePlaces(() => false),
    [],
  );
  for (const [path, place] of [
    ["/", "sessions"],
    ["/sessions", "sessions"],
    ["/messages/s_1", "sessions"],
    ["/alerts/updates", "inbox"],
    ["/approvals", "inbox"],
    ["/projects/launch", "projects"],
    ["/files", "files"],
    ["/automations", "customize"],
    ["/agent-store", "customize"],
    ["/settings/profile", undefined],
  ] as const)
    assert.equal(placeOf(parse(path, "")), place, path);
});

test("Notifications opens on Approvals for a reader without alerts", () => {
  const inbox = sidebarPlaces((p) => p === "runs:read").find((place) => place.id === "inbox");
  assert.equal(inbox && href(inbox.route), "/approvals");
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
