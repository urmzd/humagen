import { defaultCopy } from "@humagen/components/copy";
import { href, type Route, type SettingsSection, settingsSectionTitle } from "./route.ts";
import type { ShortcutId } from "./shortcuts.ts";
import { hubTabs, phonePlaces, workspaceAdmin } from "./workspace-navigation.ts";

/*
 * The places a person may open and what they may do, built from the
 * navigation they already have: the sidebar, the Customize hub's tabs and the
 * settings list. Search's Go To and Actions groups list them, and settings
 * draws its list from the same groups, so each place has one name and one
 * permission wherever it is offered. Read only by pages opened on demand.
 */

export interface Place {
  id: string;
  label: string;
  route: Route;
}

/** The workspace's pages Settings lists, by the name `navigation` gives them. */
const LINKED: Partial<Record<Route["page"], keyof typeof defaultCopy.navigation>> = {
  directory: "people",
  usage: "usage",
  monitor: "health",
  "action-policy": "policies",
  audit: "audit",
  "agent-control": "controls",
};

/** The Customize hub's tabs, by the id their glyph is kept under (placeIcons.tsx). */
const TAB_IDS: Partial<Record<Route["page"], string>> = {
  agents: "agents",
  library: "skills",
  automations: "automations",
};

export interface SettingsGroup {
  id: "you" | "workspace" | "models" | "rules" | "records";
  title: string;
  items: Place[];
}

/** A workspace page Settings lists, by the name `navigation` gives it, for whoever may read it. */
function page(can: (permission: string) => boolean, route: Route, permission: string): Place[] {
  const id = LINKED[route.page];
  const label = id ? defaultCopy.navigation[id] : undefined;
  return id && typeof label === "string" && can(permission) ? [{ id, label, route }] : [];
}

/**
 * Settings' list: You, what is the person's own, then what an admin sets
 * for everyone, in four groups (Workspace, Models and tools, Rules and
 * limits, Records). A settings section is for someone who can change the
 * workspace, and a page for whoever may read it; a group with nothing in it
 * is left out, so a person who may see none of the workspace's sees You
 * alone, with no empty heading.
 */
export function settingsGroups(
  can: (permission: string) => boolean,
  roles: readonly string[] = [],
): SettingsGroup[] {
  const nav = defaultCopy.navigation;
  const admin = workspaceAdmin(can, roles);
  const section = (id: SettingsSection, shown = admin): Place[] =>
    shown
      ? [{ id, label: settingsSectionTitle(id), route: { page: "settings", section: id } }]
      : [];
  // Yours, in order. A section of your own (Memory, for one) is added here.
  const yours: Place[] = [
    ...section("profile", true),
    ...section("notifications", true),
    ...section("appearance", true),
    ...section("memory", true),
    { id: "plugins", label: nav.plugins, route: { page: "connections" } },
  ];
  const groups: SettingsGroup[] = [
    { id: "you", title: nav.you, items: yours },
    {
      id: "workspace",
      title: nav.workspace,
      items: [
        ...section("workspace"),
        ...section("branding", can("projects:govern")),
        ...section("events"),
        ...page(can, { page: "directory", tab: "people" }, "people:read"),
        ...(can("clients:write")
          ? [
              {
                id: "apps",
                label: nav.apps,
                route: { page: "connections", scope: "apps" } as Route,
              },
            ]
          : []),
      ],
    },
    {
      id: "models",
      title: nav.modelsAndTools,
      items: [...section("providers"), ...section("voice"), ...section("images")],
    },
    {
      id: "rules",
      title: nav.rulesAndLimits,
      items: [
        ...section("limits"),
        ...page(can, { page: "action-policy" }, "agents:read"),
        ...page(can, { page: "agent-control" }, "agents:write"),
      ],
    },
    {
      id: "records",
      title: nav.records,
      items: [
        ...page(can, { page: "usage" }, "runs:read"),
        ...page(can, { page: "monitor", tab: "health" }, "alerts:read"),
        ...page(can, { page: "audit" }, "projects:govern"),
        ...section("deletions", admin && can("projects:govern")),
      ],
    },
  ];
  return groups.filter((group) => group.items.length > 0);
}

/**
 * Every place the person may open, once each: sessions, the sidebar's,
 * the Customize hub's tabs, Get Started, then the settings list, in that order.
 */
export function goToPlaces(
  can: (permission: string) => boolean,
  roles: readonly string[] = [],
): Place[] {
  const seen = new Set<string>();
  return [
    // Customize is its tabs, each by its own name.
    ...phonePlaces(can)
      .filter((place) => place.id !== "customize")
      .flatMap((place) =>
        place.id === "inbox" && can("runs:read") && can("alerts:read")
          ? [
              place,
              {
                id: "approvals",
                label: defaultCopy.navigation.approvals,
                route: { page: "approvals" } as Route,
              },
            ]
          : [place],
      ),
    ...hubTabs("customize", { page: "new" }, can).map((tab) => ({
      id: TAB_IDS[tab.route.page] ?? tab.route.page,
      label: tab.label,
      route: tab.route,
    })),
    // The Agent Store is opened from Agents rather than a tab, so it is named here to be found.
    ...(can("agents:read")
      ? [
          {
            id: "store",
            label: defaultCopy.navigation.store,
            route: { page: "agent-store" } as Route,
          },
        ]
      : []),
    { id: "setup", label: defaultCopy.getStarted.title, route: { page: "get-started" } as Route },
    ...settingsGroups(can, roles).flatMap((group) => group.items),
  ].filter((place) => {
    const to = href(place.route);
    if (seen.has(to)) return false;
    seen.add(to);
    return true;
  });
}

export interface SearchAction {
  id: "new-session" | "new-agent" | "shortcuts";
  label: string;
  /** Where the action goes, when it is a place. */
  route?: Route;
  /** Its keys, from the one registry (shortcuts.ts). */
  shortcut?: ShortcutId;
}

/** What search offers to do, for someone who may do each. */
export function searchActions(
  can: (permission: string) => boolean,
  { shortcuts = false }: { shortcuts?: boolean } = {},
): SearchAction[] {
  const nav = defaultCopy.navigation;
  const actions: SearchAction[] = [];
  if (can("runs:write"))
    actions.push({ id: "new-session", label: nav.newSession, route: { page: "new" } });
  if (can("agents:write"))
    actions.push({ id: "new-agent", label: nav.newAgent, route: { page: "agent-create" } });
  if (shortcuts) actions.push({ id: "shortcuts", label: nav.shortcuts, shortcut: "shortcuts" });
  return actions;
}

/** Whether every word typed is in the name. An empty query finds nothing. */
export function found(query: string, name: string): boolean {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  const hay = name.toLowerCase();
  return words.length > 0 && words.every((word) => hay.includes(word));
}
