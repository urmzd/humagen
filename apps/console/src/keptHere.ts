import type {
  ConversationMemory,
  MemoryTreeView,
  Note,
} from "../../../packages/client/src/generated/types.ts";
import { api, call, type ProjectContext } from "./api.ts";
import type { RunGuidance } from "./RepositoryGuidance.tsx";
import { sessionMemory } from "./sessionMemory.ts";
import { workspaceFiles } from "./workspace-files.ts";

/*
 * What is written down for a session: the instructions its agents follow and
 * the notes available to them, each with the scope it is kept in and where it
 * is changed. It reads what the server already gives this reader and decides
 * nothing: what they may see and change is the server's answer.
 *
 * It says where notes are kept, never that one was sent. No field of the API
 * says which of a session's notes an answer was given, and the preview of a
 * turn (`/projects/{name}/context`) is composed for no session at all, so it
 * holds none of them. A note's use count is a total over every session.
 */

/** Where a session is, as its instructions and notes are looked up. */
export interface SessionAt {
  thread: string;
  project: string;
  channel?: string;
  /** The agent that answers it, whose instructions and notes apply. */
  agent?: string;
}

export type InstructionScope =
  | "workspace"
  | "project"
  | "agent"
  | "channel"
  | "repository"
  | "personal";

export interface Instruction {
  id: string;
  scope: InstructionScope;
  /** The project, agent or repository file it is kept in. "" for the workspace and the reader. */
  from: string;
  /** Its words. Absent for a repository's file, which is read where it is kept. */
  text?: string;
  /** Characters this view leaves out. The agent is still sent them. */
  shortened?: number;
  /** A repository's file, at the commit a run read it. */
  file?: { repository: string; ref: string; path: string; status: string; agent: string };
}

const SCOPE_OF: Record<string, InstructionScope> = {
  workspace_instructions: "workspace",
  project_instructions: "project",
  agent_instructions: "agent",
  channel: "channel",
};

/**
 * The instructions people wrote, widest scope first, as a turn is given them.
 * The product's own rules are a layer too: nobody in the workspace wrote them,
 * so they are left out, not passed off as someone's.
 */
export function instructionsOf(
  context: ProjectContext | undefined,
  guidance: readonly RunGuidance[],
  briefing: string | undefined,
): Instruction[] {
  const out: Instruction[] = [];
  context?.layers.forEach((layer, i) => {
    const scope = SCOPE_OF[layer.kind];
    if (!scope || !layer.text.trim()) return;
    out.push({
      id: `${layer.kind}:${layer.from}:${i}`,
      scope,
      from: scope === "workspace" ? "" : layer.from,
      text: layer.text,
      ...(layer.preview_omitted ? { shortened: layer.preview_omitted } : {}),
    });
  });
  const order: InstructionScope[] = ["workspace", "project", "agent", "channel"];
  out.sort((a, b) => order.indexOf(a.scope) - order.indexOf(b.scope));
  const seen = new Set<string>();
  for (const run of guidance)
    for (const file of run.files) {
      const key = `${run.repository}:${file.path}`;
      if (!file.path || seen.has(key)) continue;
      seen.add(key);
      out.push({
        id: `repository:${key}`,
        scope: "repository",
        from: file.path,
        file: {
          repository: run.repository.replace(/^github\.com\//, ""),
          ref: run.ref,
          path: file.path,
          status: file.status,
          agent: run.agent,
        },
      });
    }
  if (briefing !== undefined)
    out.push({ id: "personal", scope: "personal", from: "", text: briefing });
  return out;
}

export type NoteScope = "session" | "agent" | "project" | "workspace" | "person";

/** One place notes are kept, and what this reader may do with them there. */
export interface NoteFolder {
  id: string;
  scope: NoteScope;
  /** The agent or project it belongs to. "" for the session, the workspace and the reader. */
  owner: string;
  notes: Note[];
  /** Its notes could not be read. */
  failed?: boolean;
  /** The reader may correct, keep and delete. */
  canWrite: boolean;
  /** A session's notes are added, kept and deleted, never corrected: it has no such route. */
  canEdit: boolean;
}

/** What a folder's notes are read and changed through. */
export interface FolderAccess {
  read: () => Promise<Note[]>;
  /** Sends the words alone: the server keeps the kind and the expiry as they are. */
  edit?: (id: string, text: string) => Promise<unknown>;
  keep: (id: string) => Promise<unknown>;
  remove: (id: string) => Promise<unknown>;
}

const NEAR: NoteScope[] = ["session", "agent", "project", "workspace", "person"];

function scopeOfTree(tree: MemoryTreeView): NoteScope | undefined {
  if (tree.kind === "person") return tree.self ? "person" : undefined;
  if (tree.kind === "agent") return tree.agent ? "agent" : undefined;
  return tree.project && tree.project !== "~" ? "project" : "workspace";
}

export function accessOf(
  folder: Pick<NoteFolder, "scope" | "owner">,
  thread: string,
): FolderAccess {
  const { scope, owner } = folder;
  if (scope === "session")
    return {
      read: () => sessionMemory.read(thread).then((r) => r.notes),
      keep: (id) => sessionMemory.approve(thread, [id]),
      remove: (id) => sessionMemory.forget(thread, id),
    };
  if (scope === "person")
    return {
      read: () => api.personalMemory(),
      edit: (id, text) => api.editPersonalMemory(id, { text }),
      keep: (id) => api.approvePersonal([id]),
      remove: (id) => api.forgetPersonal(id),
    };
  if (scope === "agent") {
    // An agent keeps notes in one project apart from those it keeps everywhere.
    const [agent = "", project = ""] = owner.split("@");
    const path = `/api/v1/agents/${encodeURIComponent(agent)}/memory`;
    const at = project ? `?project=${encodeURIComponent(project)}` : "";
    return {
      read: () => call<{ notes: Note[] }>("GET", `${path}${at}`).then((r) => r.notes),
      edit: (id, text) => call("PUT", `${path}/${encodeURIComponent(id)}${at}`, { text }),
      keep: (id) => call("POST", `${path}/approve${at}`, { ids: [id] }),
      remove: (id) => call("DELETE", `${path}/${encodeURIComponent(id)}${at}`),
    };
  }
  const project = scope === "workspace" ? "" : owner;
  return {
    read: () => api.projectMemory(project),
    edit: (id, text) => api.editProjectMemory(project, id, { text }),
    keep: (id) => api.approveProjectMemory(project, [id]),
    remove: (id) => api.removeProjectMemory(project, id),
  };
}

/** Every place notes for this session are kept that the reader may read, nearest first. */
export async function readFolders(
  at: SessionAt,
): Promise<{ folders: NoteFolder[]; hidden: number }> {
  const [use, own, catalog] = await Promise.all([
    workspaceFiles
      .memory(at.thread)
      .catch(() => ({ conversation: [], hidden: 0 }) as unknown as ConversationMemory),
    sessionMemory.read(at.thread).catch(() => undefined),
    // Who may change what is the server's to say. Unread, nothing is offered.
    api
      .memoryFolders("", `project:${at.project}`)
      .catch(() => []),
  ]);
  const may = (id: string) => catalog.find((f) => f.id === id)?.can_write ?? false;
  const session: NoteFolder[] = at.thread.startsWith("s_")
    ? [
        {
          id: "session",
          scope: "session",
          owner: "",
          notes: own?.notes ?? [],
          failed: !own,
          canWrite: own?.can_write ?? false,
          canEdit: false,
        },
      ]
    : [];
  const rest = await Promise.all(
    use.conversation.flatMap((tree): Promise<NoteFolder>[] => {
      const scope = scopeOfTree(tree);
      if (!scope) return [];
      const owner =
        scope === "agent"
          ? `${tree.agent}${tree.project && tree.project !== "~" ? `@${tree.project}` : ""}`
          : scope === "project"
            ? (tree.project ?? "")
            : "";
      const id = scope === "person" ? "personal" : owner ? `${scope}:${owner}` : scope;
      const canWrite = may(scope === "agent" ? `agent:${tree.agent}` : id);
      return [
        accessOf({ scope, owner }, at.thread)
          .read()
          .then(
            (notes) => ({ id, scope, owner, notes, canWrite, canEdit: canWrite }),
            () => ({ id, scope, owner, notes: [], failed: true, canWrite: false, canEdit: false }),
          ),
      ];
    }),
  );
  return {
    folders: [...session, ...rest].sort((a, b) => NEAR.indexOf(a.scope) - NEAR.indexOf(b.scope)),
    hidden: use.hidden ?? 0,
  };
}

export type NoteState = "kept" | "proposed" | "expired";

/** A note past its expiry still lists as approved: it is said to be expired, as prompts leave it out. */
export function noteState(note: Note, now = Date.now()): NoteState {
  if (note.status === "pending") return "proposed";
  return note.expires_at && Date.parse(note.expires_at) <= now ? "expired" : "kept";
}
