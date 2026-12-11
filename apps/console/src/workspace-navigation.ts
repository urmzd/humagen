import { defaultCopy } from "@humagen/components/copy";
import type { Route } from "./route.ts";

export type WorkspaceHub = "library" | "agents" | "operations" | "notifications" | "customize";
export interface HubTab {
  label: string;
  route: Route;
  active: boolean;
}

/**
 * Whether someone may see what an admin sets for everyone in Settings
 * (General, Set up, Model providers and the rest): an admin, or someone who
 * may change agents or govern projects. Settings' list and the way into
 * General's Assignments from Agents both ask this.
 */
export function workspaceAdmin(
  can: (permission: string) => boolean,
  roles: readonly string[] = [],
): boolean {
  return roles.includes("admin") || can("agents:write") || can("projects:govern");
}

/**
 * Workspace pages use Settings navigation instead of a second hub tab strip.
 * The label is the page's one name (copy.ts `navigation`), which the
 * settings list shows for it too.
 */
export function settingsPageLabel(route: Route): string | undefined {
  const nav = defaultCopy.navigation;
  if (route.page === "directory" && route.tab === "people") return nav.people;
  if (route.page === "connections") return route.scope === "apps" ? nav.apps : nav.plugins;
  if (route.page === "repositories") return nav.apps;
  if (route.page === "usage") return nav.usage;
  if (route.page === "monitor" && route.tab === "health") return nav.health;
  if (route.page === "action-policy") return nav.policies;
  if (route.page === "audit") return nav.audit;
  if (route.page === "agent-control") return nav.controls;
  return undefined;
}

/** The sidebar's places, in its order. */
export type SidebarPlace =
  | "sessions"
  | "alerts"
  | "approvals"
  | "projects"
  | "agents"
  | "skills"
  | "files"
  | "automations"
  | "store";

/**
 * The places the sidebar lists, each by its one name and only for someone
 * who may read it. Search's Go To group lists them too.
 */
export function sidebarPlaces(
  can: (permission: string) => boolean,
): { id: SidebarPlace; label: string; route: Route }[] {
  const nav = defaultCopy.navigation;
  const places: [SidebarPlace, Route, boolean][] = [
    ["sessions", { page: "sessions" }, can("runs:read")],
    ["alerts", { page: "alerts" }, can("alerts:read")],
    // Held calls waiting for a person, across agents: read as the inbox is.
    ["approvals", { page: "approvals" }, can("runs:read")],
    ["projects", { page: "projects" }, can("projects:read")],
    ["agents", { page: "agents" }, can("agents:read")],
    // What agents draw on, each a place of its own beside them.
    ["skills", { page: "library", section: "skills" }, can("projects:read")],
    // Files, deliverables and knowledge are one place (navigation.files).
    [
      "files",
      { page: "files" },
      can("runs:read") || can("artifacts:read") || can("knowledge:read"),
    ],
    ["automations", { page: "automations" }, can("schedules:read")],
    // Ready-made agents to install: a marketplace, apart from the workspace's own.
    ["store", { page: "agent-store" }, can("agents:read")],
  ];
  return places
    .filter(([, , shown]) => shown)
    .map(([id, route]) => ({ id, label: nav[id], route }));
}

export function workspaceHub(route: Route): WorkspaceHub | null {
  if (settingsPageLabel(route)) return null;
  // Agents are one place. Skills, Knowledge and the Store are places of their
  // own in the sidebar, so no tab strip joins them (2026-12-10).
  if (route.page === "customize") return route.section === "agents" ? "agents" : null;
  if (route.page === "notifications" || route.page === "inbox") return "notifications";
  if (route.page === "monitor" && route.tab === "rules") return "notifications";
  if (
    ["agents", "agent", "agent-setup", "agent-create", "agent-network", "agent-control"].includes(
      route.page,
    )
  )
    return "agents";
  if (["operations", "action-policy", "usage", "monitor", "audit"].includes(route.page))
    return "operations";
  return null;
}

/** Sidebar destinations and page tabs use the same permission predicates. */
export function hubTabs(
  hub: WorkspaceHub,
  route: Route,
  can: (permission: string) => boolean,
): HubTab[] {
  const nav = defaultCopy.navigation;
  if (hub === "customize") {
    return (
      [
        ["agents", nav.agents, can("agents:read")],
        ["skills", nav.skills, can("projects:read")],
        ["connections", nav.connections, can("runs:read")],
        ["tools", "MCPs", can("runs:read")],
      ] as const
    )
      .filter(([, , visible]) => visible)
      .map(([section, label]) => ({
        label,
        route: { page: "customize" as const, section },
        active: route.page === "customize" && route.section === section,
      }));
  }

  const rows: (HubTab & { visible: boolean })[] =
    hub === "notifications"
      ? []
      : hub === "library"
        ? [
            {
              label: nav.skills,
              route: { page: "library", section: "skills" },
              active: route.page === "library" && route.section === "skills",
              visible: can("projects:read"),
            },
            {
              label: nav.memory,
              route: { page: "library", section: "memory" },
              active: route.page === "library" && route.section === "memory",
              visible: can("runs:read") || can("projects:read") || can("agents:read"),
            },
          ]
        : hub === "agents"
          ? [
              {
                label: nav.agents,
                route: { page: "agents" },
                active: [
                  "agents",
                  "agent",
                  "agent-setup",
                  "agent-create",
                  "agent-network",
                  "agent-control",
                ].includes(route.page),
                visible: can("agents:read"),
              },
            ]
          : [
              {
                label: nav.context,
                route: { page: "operations", section: "context" },
                active: route.page === "operations" && route.section === "context",
                visible: can("knowledge:read"),
              },
              {
                label: nav.integrations,
                route: { page: "operations", section: "integrations" },
                active: route.page === "operations" && route.section === "integrations",
                visible: can("clients:read") || can("knowledge:read"),
              },
              {
                label: nav.policies,
                route: { page: "action-policy" },
                active: route.page === "action-policy",
                visible: can("agents:read"),
              },
              {
                label: nav.usage,
                route: { page: "usage" },
                active: route.page === "usage",
                visible: can("runs:read"),
              },
              {
                label: nav.health,
                route: { page: "monitor", tab: "health" },
                active: route.page === "monitor" && route.tab === "health",
                visible: can("alerts:read"),
              },
              {
                label: nav.audit,
                route: { page: "audit" },
                active: route.page === "audit",
                visible: can("projects:govern"),
              },
            ];
  return rows.filter((row) => row.visible).map(({ visible: _, ...tab }) => tab);
}
