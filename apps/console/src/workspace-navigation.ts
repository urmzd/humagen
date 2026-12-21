import { defaultCopy } from "@humagen/components/copy";
import type { Route } from "./route.ts";

export type WorkspaceHub = "library" | "operations" | "notifications" | "customize";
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
export type SidebarPlace = "inbox" | "projects" | "files" | "customize";
/** The phone's tab bar: sessions first, then the sidebar's places. */
export type PhonePlace = "sessions" | SidebarPlace;

export interface PlaceEntry<Id extends string = SidebarPlace> {
  id: Id;
  label: string;
  route: Route;
}

/**
 * The places the sidebar lists, each by its one name and only for someone
 * who may read it. Two of them gather pages as tabs: Inbox holds what waits
 * on the reader (alerts, approvals, updates), Customize what shapes the
 * agents (hubTabs). Each opens the first of its pages the reader may see.
 * Sessions are the list under these, so they are no row of their own.
 */
export function sidebarPlaces(can: (permission: string) => boolean): PlaceEntry[] {
  const nav = defaultCopy.navigation;
  const places: [SidebarPlace, Route | undefined][] = [
    // Held calls are read as the mailbox is, so a reader without alerts still has an Inbox.
    [
      "inbox",
      can("alerts:read")
        ? { page: "alerts" }
        : can("runs:read")
          ? { page: "approvals" }
          : undefined,
    ],
    ["projects", can("projects:read") ? { page: "projects" } : undefined],
    // Files, deliverables and knowledge are one place (navigation.files).
    [
      "files",
      can("runs:read") || can("artifacts:read") || can("knowledge:read")
        ? { page: "files" }
        : undefined,
    ],
    ["customize", hubTabs("customize", { page: "new" }, can)[0]?.route],
  ];
  return places.flatMap(([id, route]) => (route ? [{ id, label: nav[id], route }] : []));
}

/** A phone's tab bar: the sessions list, which the sidebar shows as rows, then the same places. */
export function phonePlaces(can: (permission: string) => boolean): PlaceEntry<PhonePlace>[] {
  return [
    ...(can("runs:read")
      ? [
          {
            id: "sessions" as const,
            label: defaultCopy.navigation.sessions,
            route: { page: "sessions" } as Route,
          },
        ]
      : []),
    ...sidebarPlaces(can),
  ];
}

/** The place an address belongs to, marked in the sidebar and the tab bar. */
export function placeOf(route: Route): PhonePlace | undefined {
  switch (route.page) {
    case "new":
    case "sessions":
    case "history":
    case "conversation":
      return "sessions";
    case "alerts":
    case "approvals":
    case "inbox":
    case "notifications":
      return "inbox";
    case "projects":
    case "project":
      return "projects";
    case "files":
    case "knowledge":
    case "corpus":
    case "context":
    case "knowledge-graph":
      return "files";
  }
  return workspaceHub(route) === "customize" ? "customize" : undefined;
}

/** The hub's own pages, which show its tabs. A page of one item (an agent) names its own path. */
const TABBED: readonly Route["page"][] = [
  "agents",
  "library",
  "customize",
  "automations",
  "schedules",
  "agent-store",
];

export function workspaceHub(route: Route): WorkspaceHub | null {
  if (settingsPageLabel(route)) return null;
  // What shapes the agents is one place, as tabs: Agents, Skills, Automations and the Store.
  if (route.page === "customize")
    return route.section === "agents" || route.section === "skills" ? "customize" : null;
  if (route.page === "library") return route.section === "skills" ? "customize" : null;
  if (route.page === "notifications" || route.page === "inbox") return "notifications";
  if (route.page === "monitor" && route.tab === "rules") return "notifications";
  if (
    [
      "agents",
      "agent",
      "agent-setup",
      "agent-create",
      "agent-network",
      "agent-store",
      "automations",
      "schedules",
    ].includes(route.page)
  )
    return "customize";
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
    if (route.page !== "new" && !TABBED.includes(route.page)) return [];
    const at = route.page === "customize" ? route.section : route.page;
    return (
      [
        [nav.agents, { page: "agents" }, at === "agents", can("agents:read")],
        [
          nav.skills,
          { page: "library", section: "skills" },
          at === "skills" || at === "library",
          can("projects:read"),
        ],
        [
          nav.automations,
          { page: "automations" },
          at === "automations" || at === "schedules",
          can("schedules:read"),
        ],
        [nav.store, { page: "agent-store" }, at === "agent-store", can("agents:read")],
      ] as [string, Route, boolean, boolean][]
    )
      .filter(([, , , visible]) => visible)
      .map(([label, to, active]) => ({ label, route: to, active }));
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
