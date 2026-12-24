import { defaultCopy } from "@humagen/components";
import type {
  MemoryFolder,
  NoteInput,
  ProjectDetail,
  SessionNoteList,
} from "../../../packages/client/src/generated/types.ts";
import { ApiError, api, call, type MemoryTreeRef, type Note } from "./api.ts";
import { agentShown } from "./branding.ts";
import { readableProject } from "./projects.ts";

// What the agents answering in a session remember, level by level. Kept apart
// from api.ts, which Home loads, since only a session's Details reads it.

const words = defaultCopy.sessionWindows;

const path = (session: string) => `/api/v1/sessions/${encodeURIComponent(session)}/memory`;

/** A session's own memory: what every agent answering in it is sent. */
export const sessionMemory = {
  read: (session: string) => call<SessionNoteList>("GET", path(session)),
  approve: (session: string, ids: string[]) =>
    call<{ approved: number }>("POST", `${path(session)}/approve`, { ids }),
  forget: (session: string, id: string) =>
    call<void>("DELETE", `${path(session)}/${encodeURIComponent(id)}`),
};

/** An agent's own notes: across the workspace, or what it keeps for one project. */
function agentNotes(agent: string, project = "") {
  const at = (rest = "") =>
    `/api/v1/agents/${encodeURIComponent(agent)}/memory${rest}${project ? `?project=${encodeURIComponent(project)}` : ""}`;
  return {
    read: () => call<{ notes: Note[] }>("GET", at()).then((r) => r.notes),
    approve: (id: string) => call<unknown>("POST", at("/approve"), { ids: [id] }),
    forget: (id: string) => call<unknown>("DELETE", at(`/${encodeURIComponent(id)}`)),
    edit: (id: string, input: NoteInput) =>
      call<unknown>("PUT", at(`/${encodeURIComponent(id)}`), input),
  };
}

/** One place memory is kept, as far as it reaches a session, and what the reader may do there. */
export interface MemoryLevel {
  id: string;
  title: string;
  /** Who is sent what is kept here. */
  reach: string;
  canWrite: boolean;
  notes: Note[];
  /** Where a memory's earlier words are read. A session's own have no such route. */
  tree?: MemoryTreeRef;
  read: () => Promise<Note[]>;
  approve: (id: string) => Promise<unknown>;
  forget: (id: string) => Promise<unknown>;
  /** Absent where the server keeps no way to correct one: a session's own. */
  edit?: (id: string, input: NoteInput) => Promise<unknown>;
}

export interface SessionMemoryLevels {
  levels: MemoryLevel[];
  /** Something the reader may see could not be read. */
  partial: boolean;
  /** The workspace has no memory agent, so nothing is proposed. */
  noAgent: boolean;
}

/** The most agents whose own memory is read for one session. */
const MAX_AGENTS = 6;

/** A memory past its expiry is sent to no one. */
export const expired = (n: Note, now = Date.now()) =>
  !!n.expires_at && Date.parse(n.expires_at) <= now;

/** What the reader may not see, or that is not there, is left out rather than failed. */
const hidden = (e: unknown) => e instanceof ApiError && (e.status === 403 || e.status === 404);

/**
 * Every memory that can reach a session and that the reader may see: the
 * session's own, its project's and those above it, the workspace's, what the
 * agents answering keep for themselves, and the reader's own. Each level is
 * read by its own route, which checks the reader; what they may change comes
 * from the server too. A level that holds nothing is not read.
 */
export async function readMemoryLevels({
  session,
  project,
  agents,
}: {
  session: string;
  /** The project the session is filed in, "" for the workspace. */
  project: string;
  /** The agents answering in it, the one that coordinates first. */
  agents: readonly string[];
}): Promise<SessionMemoryLevels> {
  let partial = false;
  /** What a read answers, or undefined where it is hidden from the reader or failed. */
  const maybe = <T>(read: Promise<T>): Promise<T | undefined> =>
    read.catch((e: unknown) => {
      if (!hidden(e)) partial = true;
      return undefined;
    });
  const names = [...new Set(agents)].slice(0, MAX_AGENTS);
  const [own, place, folders] = await Promise.all([
    maybe(sessionMemory.read(session)),
    maybe(api.project(project)),
    foldersOf(names, maybe),
  ]);
  const wanted: (Omit<MemoryLevel, "notes"> | undefined)[] = [
    ...projectLevels(place),
    ...names.flatMap((name) => agentLevels(name, folders.get(`agent:${name}`), place)),
    await personalLevel(folders.get("personal"), project, maybe),
  ];
  const read = await Promise.all(
    wanted.map(async (level) => {
      const notes = level && (await maybe(level.read()));
      return level && notes && { ...level, notes };
    }),
  );
  const sent = await Promise.all(read.flatMap((level) => (level ? [memoryOff(level, maybe)] : [])));
  const first: MemoryLevel[] = own
    ? [
        {
          id: "session",
          title: words.level.session,
          reach: words.memory.reach.session,
          canWrite: own.can_write,
          notes: own.notes,
          read: () => sessionMemory.read(session).then((r) => r.notes),
          approve: (id) => sessionMemory.approve(session, [id]),
          forget: (id) => sessionMemory.forget(session, id),
        },
      ]
    : [];
  return {
    levels: [...first, ...sent],
    partial,
    noAgent: folders.get(`agent:${names[0]}`)?.management === "disabled",
  };
}

type Maybe = <T>(read: Promise<T>) => Promise<T | undefined>;

/**
 * What the reader may do with the agents' memory and their own, by level. One
 * read answers for most workspaces; an agent past the first page of them is
 * asked for by name.
 */
async function foldersOf(
  names: readonly string[],
  maybe: Maybe,
): Promise<Map<string, MemoryFolder>> {
  const found = new Map<string, MemoryFolder>();
  const add = (rows: MemoryFolder[] | undefined) => {
    for (const f of rows ?? []) found.set(f.id, f);
  };
  add(await maybe(api.memoryFolders("", names[0] ? `agent:${names[0]}` : "")));
  const left = names.slice(1).filter((n) => !found.has(`agent:${n}`));
  for (const rows of await Promise.all(left.map((n) => maybe(api.memoryFolders(n, `agent:${n}`)))))
    add(rows);
  return found;
}

/** The session's project and those above it, nearest first, then the workspace. */
function projectLevels(place: ProjectDetail | undefined): Omit<MemoryLevel, "notes">[] {
  if (!place) return [];
  return [place.project, ...[...place.ancestors].reverse()]
    .filter((p) => p.notes + p.proposed > 0)
    .map((p) => {
      const title = p.name === "" ? words.level.workspace : readableProject(p.name, [p]);
      return {
        id: `project:${p.name}`,
        title,
        reach: p.name === "" ? words.memory.reach.workspace : words.memory.reach.project(title),
        canWrite: p.actions.includes("notes"),
        tree: { scope: "project" as const, project: p.name },
        read: () => api.projectMemory(p.name),
        approve: (id: string) => api.approveProjectMemory(p.name, [id]),
        forget: (id: string) => api.removeProjectMemory(p.name, id),
        edit: (id: string, input: NoteInput) => api.editProjectMemory(p.name, id, input),
      };
    });
}

/** What an agent keeps for the session's project, then what it keeps everywhere. */
function agentLevels(
  name: string,
  folder: MemoryFolder | undefined,
  place: ProjectDetail | undefined,
): Omit<MemoryLevel, "notes">[] {
  if (!folder) return [];
  const agent = agentShown(name);
  const levels: Omit<MemoryLevel, "notes">[] = [];
  const project = place?.project;
  if (project?.name) {
    const title = readableProject(project.name, [project]);
    levels.push({
      id: `agent:${name}@${project.name}`,
      title: words.level.agentIn(agent, title),
      reach: words.memory.reach.agentIn(agent, title),
      // Its notes in a project take the right to change that project's notes too.
      canWrite: folder.can_write && project.actions.includes("notes"),
      tree: { scope: "agent", agent: name, project: project.name },
      ...agentNotes(name, project.name),
    });
  }
  if (folder.notes + folder.pending > 0)
    levels.push({
      id: `agent:${name}`,
      title: agent,
      reach: words.memory.reach.agent(agent),
      canWrite: folder.can_write,
      tree: { scope: "agent", agent: name },
      ...agentNotes(name),
    });
  return levels;
}

/** The reader's own memory, which only they read, and whether a session here is sent it. */
async function personalLevel(
  folder: MemoryFolder | undefined,
  project: string,
  maybe: Maybe,
): Promise<Omit<MemoryLevel, "notes"> | undefined> {
  if (!folder || folder.notes + folder.pending === 0) return undefined;
  const mine = folder.chat_project !== "" && folder.chat_project === project;
  const reaches =
    mine || !!(await maybe(api.preferences()))?.personal?.use_personal_memory_in_projects;
  return {
    id: "personal",
    title: words.level.you,
    reach: reaches ? words.memory.reach.you : words.memory.reach.youNotHere,
    canWrite: folder.can_write,
    tree: { scope: "me" },
    read: () => api.personalMemory(),
    approve: (id) => api.approvePersonal([id]),
    forget: (id) => api.forgetPersonal(id),
    edit: (id, input) => api.editPersonalMemory(id, input),
  };
}

/** An agent whose memory is off is sent none of it, so its level says so. */
async function memoryOff(level: MemoryLevel, maybe: Maybe): Promise<MemoryLevel> {
  const agent = level.tree?.scope === "agent" ? level.tree.agent : undefined;
  if (!agent || level.notes.length === 0) return level;
  const settings = await maybe(api.memorySettings(agent));
  return settings?.on === false
    ? { ...level, reach: words.memory.reach.agentOff(agentShown(agent)) }
    : level;
}

/** One thing that happened to a memory. */
export interface MemoryEvent {
  what: "added" | "proposed" | "approved" | "changed";
  at: string;
  /** Who, by the name the server gives. */
  by?: string;
  source?: { name: string; url?: string };
  /** The words a change took away, and the ones it put in their place. */
  before?: string;
  after?: string;
}

/** What a memory says of itself, newest first: changed, approved, then how it began. */
export function eventsOf(n: Note): MemoryEvent[] {
  const events: MemoryEvent[] = [];
  if (n.edited_at) events.push({ what: "changed", at: n.edited_at });
  // A correction, or a memory a person adds, is its own review, recorded at the same moment.
  if (n.reviewed_at && n.reviewed_at !== n.edited_at && n.reviewed_at !== n.at)
    events.push({ what: "approved", at: n.reviewed_at });
  events.sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
  events.push({
    what: n.source === "consolidated" ? "proposed" : "added",
    at: n.at,
    ...(n.by_name && n.source === "person" ? { by: n.by_name } : {}),
    ...(n.source_name
      ? {
          source: {
            name: n.source_name,
            ...(n.source_url ? { url: n.source_url } : {}),
          },
        }
      : {}),
  });
  return events;
}

/** A memory's words and the moments its file records: a header, then the text. */
export function readNoteFile(content: string): { head: Record<string, string>; text: string } {
  const parts = /^---\n([\s\S]*?)\n---\n?([\s\S]*)$/.exec(content);
  if (!parts) return { head: {}, text: content.trim() };
  const head: Record<string, string> = {};
  for (const line of (parts[1] ?? "").split("\n")) {
    const colon = line.indexOf(":");
    if (colon > 0) head[line.slice(0, colon).trim()] = line.slice(colon + 1).trim();
  }
  return { head, text: (parts[2] ?? "").trim() };
}

/** The most versions of one memory whose words are read. */
export const HISTORY_SHOWN = 10;

/**
 * What happened to a memory with the words of each change, read from the
 * versions its level keeps. How it began, and by whom, is what the memory
 * says of itself: a version names its writer by subject, which is not shown.
 */
export async function historyOf(tree: MemoryTreeRef, n: Note): Promise<MemoryEvent[]> {
  const file = `notes/${n.id}.md`;
  const versions = await api.memoryHistory(tree, 0, HISTORY_SHOWN, file);
  const kept = await Promise.all(
    versions
      .filter((v) => (v.entries?.length ?? 0) > 0)
      .map(async (v) => ({
        at: v.at ?? "",
        ...readNoteFile((await api.memoryFile(tree, file, v.version)).content),
      })),
  );
  const said = eventsOf(n);
  const events: MemoryEvent[] = [];
  kept.forEach((now, i) => {
    const was = kept[i + 1];
    if (was && was.text !== now.text)
      events.push({ what: "changed", at: now.at, before: was.text, after: now.text });
    else if (was && now.head.edited_at !== was.head.edited_at)
      events.push({ what: "changed", at: now.at });
    else if (
      now.head.reviewed_at &&
      now.head.reviewed_at !== (was ? was.head.reviewed_at : now.head.at)
    )
      events.push({ what: "approved", at: now.head.reviewed_at ?? now.at });
  });
  const began = said.at(-1);
  return began ? [...events, began] : events;
}
