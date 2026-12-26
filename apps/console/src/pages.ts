import { defaultCopy } from "@humagen/components";
import type { ComponentType } from "react";
import { lazyPage, lazyView, sparing, whenIdle } from "./lazy.tsx";
import type { Route } from "./route.ts";

/*
 * Every page Home does not show, read when it is opened (lazy.tsx). Home
 * keeps the shell, the sidebar, the composer, its greeting and the line of
 * what waits on the person; nothing here may be imported by those files
 * except through this one (entry-graph.test.ts checks). A page is named for
 * its loading state as its own header names it.
 */

const nav = defaultCopy.navigation;

export const ActionPolicies = lazyPage(
  () => import("./ActionPolicies.tsx"),
  (m) => m.ActionPolicies,
  { title: () => nav.policies },
);
export const AgentBuilderStart = lazyPage(
  () => import("./AgentBuilder.tsx"),
  (m) => m.AgentBuilderStart,
);
export const AgentCreate = lazyPage(
  () => import("./AgentCreate.tsx"),
  (m) => m.AgentCreate,
);
export const AgentControls = lazyPage(
  () => import("./AgentControls.tsx"),
  (m) => m.AgentControls,
  { title: () => nav.controls },
);
export const AgentDetail = lazyPage(
  () => import("./AgentDetail.tsx"),
  (m) => m.AgentDetail,
);
export const AlertsPage = lazyPage(
  () => import("./AlertsPage.tsx"),
  (m) => m.AlertsPage,
  { title: () => defaultCopy.attention.table.label },
);
export const AgentNetwork = lazyPage(
  () => import("./AgentNetwork.tsx"),
  (m) => m.AgentNetwork,
  { title: () => nav.network },
);
export const AgentOperations = lazyPage(
  () => import("./AgentOperations.tsx"),
  (m) => m.AgentOperations,
  { frame: "rows" },
);
export const AgentStore = lazyPage(
  () => import("./AgentStore.tsx"),
  (m) => m.AgentStore,
  { title: () => defaultCopy.agentStore.title },
);
export const Agents = lazyPage(
  () => import("./Agents.tsx"),
  (m) => m.Agents,
  {
    title: () => nav.agents,
  },
);
export const Assignments = lazyPage(
  () => import("./Assignments.tsx"),
  (m) => m.Assignments,
  {
    title: () => nav.assignments,
  },
);
export const Approvals = lazyPage(
  () => import("./Approvals.tsx"),
  (m) => m.Approvals,
  {
    title: () => nav.approvals,
  },
);
export const Audit = lazyPage(
  () => import("./Audit.tsx"),
  (m) => m.Audit,
  {
    title: () => defaultCopy.audit.title,
  },
);
export const Automations = lazyPage(
  () => import("./Automations.tsx"),
  (m) => m.AutomationPage,
  {
    title: () => defaultCopy.automations.title,
  },
);
export const Catalog = lazyPage(
  () => import("./Catalog.tsx"),
  (m) => m.Catalog,
  {
    title: () => defaultCopy.catalog.title,
  },
);
export const Connections = lazyPage(
  () => import("./Connections.tsx"),
  (m) => m.Connections,
  {
    title: () => "Plugins",
  },
);
export const Apps = lazyPage(
  () => import("./Apps.tsx"),
  (m) => m.Apps,
  { title: () => nav.apps },
);
export const AppPage = lazyPage(
  () => import("./AppPage.tsx"),
  (m) => m.AppPage,
  { title: () => nav.apps },
);
export const YourConnections = lazyPage(
  () => import("./Connections.tsx"),
  (m) => m.YourConnections,
  { title: () => nav.connections },
);
export const ContextHealth = lazyPage(
  () => import("./ContextHealth.tsx"),
  (m) => m.ContextHealth,
  { title: () => defaultCopy.sourceOperations.health },
);
export const CorpusPage = lazyPage(
  () => import("./Corpora.tsx"),
  (m) => m.CorpusPage,
);
export const DirectoryPage = lazyPage(
  () => import("./Directory.tsx"),
  (m) => m.DirectoryPage,
  { title: () => defaultCopy.directory.title },
);
export const FilesPage = lazyPage(
  () => import("./FilesPage.tsx"),
  (m) => m.FilesPage,
  { title: () => nav.files },
);
export const ForkProject = lazyPage(
  () => import("./ForkProject.tsx"),
  (m) => m.ForkProject,
  {
    frame: "none",
  },
);
export const Health = lazyPage(
  () => import("./Health.tsx"),
  (m) => m.Health,
  {
    frame: "rows",
  },
);
export const ItemPage = lazyPage(
  () => import("./ItemPage.tsx"),
  (m) => m.ItemPage,
);
export const Knowledge = lazyPage(
  () => import("./Knowledge.tsx"),
  (m) => m.Knowledge,
);
export const MemoryLibrary = lazyPage(
  () => import("./MemoryLibrary.tsx"),
  (m) => m.MemoryLibrary as ComponentType<NonNullable<Parameters<typeof m.MemoryLibrary>[0]>>,
  { title: () => nav.memory },
);
export const MessageFocus = lazyPage(
  () => import("./MessageFocus.tsx"),
  (m) => m.MessageFocus,
);
export const Monitor = lazyPage(
  () => import("./Monitor.tsx"),
  (m) => m.Monitor,
);
/** The coordinator's suggested next steps on Home (HomeSteps.tsx), read only when there are some. */
export const HomeSteps = lazyPage(
  () => import("./HomeSteps.tsx"),
  (m) => m.HomeSteps,
  { frame: "none" },
);
/** Home's slot while agents cannot answer (NotReady.tsx), which only a new workspace needs. */
export const NotReady = lazyPage(
  () => import("./NotReady.tsx"),
  (m) => m.NotReady,
  { frame: "none" },
);
export const NotificationsPage = lazyPage(
  () => import("./Notifications.tsx"),
  (m) => m.NotificationsPage,
  { title: () => defaultCopy.notifications.title },
);
/** The notifications beside the sessions, read when the bell first opens them. */
export const NotificationsPanel = lazyPage(
  () => import("./NotificationsPanel.tsx"),
  (m) => m.NotificationsPanel,
  { frame: "none" },
);
export const PersonalPreferences = lazyPage(
  () => import("./PersonalPreferences.tsx"),
  (m) => m.PersonalPreferences,
);
export const ProjectPage = lazyPage(
  () => import("./Projects.tsx"),
  (m) => m.ProjectPage,
);
export const ProjectsPage = lazyPage(
  () => import("./Projects.tsx"),
  (m) => m.ProjectsPage,
  {
    title: () => defaultCopy.projects.title,
  },
);
export const QuickSwitcher = lazyPage(
  () => import("./QuickSwitcher.tsx"),
  (m) => m.QuickSwitcher,
  { frame: "none" },
);
/** The keyboard shortcuts, opened with ? or from search (ShortcutHelp.tsx). */
export const ShortcutHelp = lazyPage(
  () => import("./ShortcutHelp.tsx"),
  (m) => m.ShortcutHelp,
  { frame: "none" },
);
/** The skills that may fit a draft, over the chat bar (SkillSuggestions.tsx). */
export const SkillSuggestions = lazyPage(
  () => import("./SkillSuggestions.tsx"),
  (m) => m.SkillSuggestions,
  { frame: "none" },
);
export const Settings = lazyPage(
  () => import("./Settings.tsx"),
  (m) => m.Settings,
);
export const SettingsFrame = lazyPage(
  () => import("./Settings.tsx"),
  (m) => m.SettingsFrame,
);
export const SkillsLibrary = lazyPage(
  () => import("./SkillsLibrary.tsx"),
  (m) => m.SkillsLibrary as ComponentType<NonNullable<Parameters<typeof m.SkillsLibrary>[0]>>,
  { title: () => nav.skills },
);
/** In place of the console, for a person who is signed in and holds no role. */
export const Splash = lazyPage(
  () => import("./Splash.tsx"),
  (m) => m.Splash,
  { frame: "rows" },
);
/** The sign-in card: read with what it offers, before it is drawn. */
export const SignedOut = lazyPage(
  () => import("./SignedOut.tsx"),
  (m) => m.SignedOut,
  { frame: "none" },
);
/** The friendly intro on the signed-out card: the act and the name, read when that card shows. */
export const TitleIntro = lazyPage(
  () => import("./TitleIntro.tsx"),
  (m) => m.IntroCard,
  { frame: "none" },
);
export const Usage = lazyPage(
  () => import("./Usage.tsx"),
  (m) => m.Usage,
  {
    title: () => nav.usage,
  },
);
export const GetStarted = lazyPage(
  () => import("./GetStarted.tsx"),
  (m) => m.GetStarted,
  { title: () => defaultCopy.getStarted.title },
);
export const CorpusSetup = lazyPage(
  () => import("./CorpusSetup.tsx"),
  (m) => m.CorpusSetup,
);
export const ProjectSetup = lazyPage(
  () => import("./ProjectSetup.tsx"),
  (m) => m.ProjectSetup,
);
/** The sidebar's tip toward Get Started, read only while there is something left to do. */
export const SetupTip = lazyPage(
  () => import("./SetupTip.tsx"),
  (m) => m.SetupTip,
  { frame: "none" },
);
export const WorkspaceGraph = lazyPage(
  () => import("./WorkspaceGraph.tsx"),
  (m) => m.WorkspaceGraph,
);

// The composer's light, which an idle bar does not show (ComposerLight.tsx).
export const VoiceLevel = lazyView(
  () => import("./ComposerLight.tsx"),
  (m) => m.VoiceLevel,
);
// What a file held in the composer looks like: read once one is attached.
export const PickedPicture = lazyView(
  () => import("./PickedPicture.tsx"),
  (m) => m.PickedPicture,
);
// A file opened over a session, and a PDF's pages in it.
export const FileBodyView = lazyView(
  () => import("./Deliverables.tsx"),
  (m) => m.FileBody,
);
export const PdfPagesView = lazyView(
  () => import("./PdfPages.tsx"),
  (m) => m.PdfPages,
);
// Live voice over a session.
export const LiveVoiceView = lazyView(
  () => import("./LiveVoice.tsx"),
  (m) => m.LiveVoice,
);
export const SendRing = lazyView(
  () => import("./ComposerLight.tsx"),
  (m) => m.SendRing,
);

// A conversation's two views. Chat frames them itself, in the conversation's own loading state.
export const ThreadRoom = lazyView(
  () => import("./Room.tsx"),
  (m) => m.ThreadRoom,
);
/** The same session before the server has said it exists, from the moment its first message is sent. */
export const StartingRoom = lazyView(
  () => import("./StartingRoom.tsx"),
  (m) => m.StartingRoom,
);
export const RunsConversation = lazyView(
  () => import("./ChatConversation.tsx"),
  (m) => m.RunsConversation,
);

type Preloads = { preload: () => Promise<void> }[];

/** The pages an address opens, by its page: what to read ahead when a link to it is pointed at. */
function viewsOf(route: Route): Preloads {
  switch (route.page) {
    case "conversation":
      return [ThreadRoom];
    case "projects":
      return [ProjectsPage];
    case "project":
      return [ProjectPage];
    case "project-setup":
      return [ProjectSetup];
    case "corpus-setup":
      return [CorpusSetup];
    case "agents":
      return [Agents];
    case "agent-store":
      return [AgentStore];
    case "agent":
      return [AgentDetail, AgentOperations];
    case "agent-setup":
      return [AgentBuilderStart];
    case "agent-create":
      return [AgentCreate];
    case "alerts":
      return [AlertsPage];
    case "automations":
    case "schedules":
      return [Automations];
    case "files":
      return [FilesPage];
    case "get-started":
      return [GetStarted];
    case "settings":
      return [Settings, SettingsFrame];
    case "you":
      return [PersonalPreferences];
    case "connections":
      return [route.scope === "apps" ? Apps : Connections, SettingsFrame];
    case "app":
    case "repositories":
      return [AppPage, SettingsFrame];
    case "corpus":
      return [CorpusPage];
    case "knowledge-graph":
      return [WorkspaceGraph];
    case "context":
      return [Knowledge];
    case "inbox":
    case "notifications":
      return [NotificationsPage];
    case "monitor":
      return [Monitor, Health];
    case "usage":
      return [Usage, SettingsFrame];
    case "audit":
      return [Audit, SettingsFrame];
    case "directory":
      return [DirectoryPage, SettingsFrame];
    case "action-policy":
      return [ActionPolicies, SettingsFrame];
    case "agent-control":
      return [AgentControls, SettingsFrame];
    case "agent-network":
      return [AgentNetwork];
    case "assignments":
      return [Assignments];
    case "approvals":
      return [Approvals];
    case "operations":
      return [ContextHealth];
    case "library":
      return [SkillsLibrary, MemoryLibrary, Catalog, Knowledge];
    case "customize":
      return [SkillsLibrary, Agents, Connections];
    case "message":
      return [MessageFocus];
    case "item":
      return [ItemPage];
    default:
      return [];
  }
}

/** Read the code of the page at an address: the one being opened, beside its data. */
export function preloadRoute(route: Route): void {
  for (const view of viewsOf(route)) void view.preload();
}

/**
 * Read ahead the page a link leads to, when it is pointed at or focused.
 * Not for a person saving data or on a slow connection: pointing is not asking.
 */
export function preloadLink(route: Route): void {
  if (!sparing()) preloadRoute(route);
}

/** The conversation Home's Send opens; read even when `sparing()`, as Send needs it. */
export function preloadConversation(): void {
  void ThreadRoom.preload();
  void StartingRoom.preload();
}

/**
 * Read ahead what the sidebar leads to and the search, once Home is on
 * screen and the browser is idle, so going there waits on nothing. A person
 * saving data, or on a slow connection, is not sent what they did not ask for.
 */
export function preloadWhenIdle(): () => void {
  if (sparing()) return () => {};
  return whenIdle(() => {
    for (const view of [
      ThreadRoom,
      QuickSwitcher,
      ProjectsPage,
      Agents,
      Automations,
      FilesPage,
      Settings,
      PlusMenu,
    ])
      void view.preload();
  });
}

/**
 * A conversation's + menu (Plus.tsx), read once the browser is idle on Home
 * (preloadWhenIdle), so its first open waits on nothing.
 */
export const PlusMenu = lazyPage(
  () => import("./Plus.tsx"),
  (m) => m.PlusMenu,
  { frame: "none" },
);

/**
 * The menu of a new session's settings, under + on Home (SettingsMenu.tsx):
 * read as soon as its control is drawn, so the first press waits on nothing.
 */
export const SettingsMenu = lazyPage(
  () => import("./SettingsMenu.tsx"),
  (m) => m.SettingsMenu,
  { frame: "none" },
);

export const SessionsPage = lazyPage(
  () => import("./SessionsPage.tsx"),
  (m) => m.SessionsPage,
  { title: () => "Sessions" },
);
