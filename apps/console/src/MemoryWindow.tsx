import { defaultCopy } from "@humagen/components";
import { Button } from "@humagen/renderweb/ui/button";
import { DecisionPair } from "@humagen/web";
import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { api, type MemoryTreeRef, type Note } from "./api.ts";
import { agentShown } from "./branding.ts";
import { ago } from "./format.ts";
import { ListWindow, type WindowGroup, WrittenDetail } from "./ListWindow.tsx";
import type { MemoryAccess } from "./MemoryDocument.tsx";
import { MemoryChange, MemoryHistory } from "./MemoryHistory.tsx";
import { expired } from "./memoryEvents.ts";
import { agentMemory, sessionMemory } from "./sessionMemory.ts";
import type { UsedItem } from "./sessionSummary.ts";
import { AgentMark, textAction } from "./ui.tsx";

const words = defaultCopy.memoryWindow;

/** What a place's memories are, and what the reader may do with them there, as the server says. */
interface PlaceMemory {
  notes: Note[];
  canWrite: boolean;
  /** Who it reaches, where only a read could tell. */
  reach?: string;
}

/** One place that keeps memories of its own, each a group of the window's list. */
export interface MemoryPlace {
  key: string;
  label: string;
  /** Said beside a memory: which agents are sent it. */
  reach: string;
  /** Said after that, where nobody else may read it. */
  seen?: string;
  /** Where the earlier words of its memories are kept. A session's own have none. */
  tree?: MemoryTreeRef;
  mark?: ReactNode;
  read: () => Promise<PlaceMemory>;
  access: Omit<MemoryAccess, "add"> & Partial<Pick<MemoryAccess, "add">>;
}

const KINDS = ["decision", "fact", "preference", "person", "risk"] as const;
type Kind = (typeof KINDS)[number];

/** The most characters one memory holds, as the server keeps them (pkg/memory). */
const LIMIT = 1000;

/**
 * Whether the reader may change what a place keeps, from the server's list of
 * the places they can see. One it does not list, or a list that could not be
 * read, is read only.
 */
const folderOf = (key: string, q: string) =>
  api.memoryFolders(q, key).then(
    (folders) => folders.find((f) => f.id === key),
    () => undefined,
  );
const mayChange = (key: string, q: string): Promise<boolean> =>
  folderOf(key, q).then((f) => !!f?.can_write);

/** A session's own: kept for every agent answering in it. Nobody writes one there (DES-093). */
export const ofSession = (thread: string): MemoryPlace => ({
  key: "session",
  label: words.session,
  reach: words.reach.session,
  read: () => sessionMemory.read(thread).then((m) => ({ notes: m.notes, canWrite: m.can_write })),
  access: {
    edit: (n, text) => sessionMemory.edit(thread, n.id, { text, kind: n.kind }),
    remove: (n) => sessionMemory.forget(thread, n.id),
    approve: (n) => sessionMemory.approve(thread, [n.id]),
  },
});

/** A project's, or the workspace's for "". `may` is given where the page knows it already. */
export const ofProject = (
  name: string,
  label: string,
  may?: { canWrite: boolean; canPropose: boolean },
): MemoryPlace => ({
  key: name ? `project:${name}` : "workspace",
  label,
  reach: name ? words.reach.project(label) : words.reach.workspace,
  tree: { scope: "project", project: name },
  read: async () => {
    const [notes, canWrite] = await Promise.all([
      api.projectMemory(name),
      may ? may.canWrite : mayChange(name ? `project:${name}` : "workspace", name || label),
    ]);
    return { notes, canWrite };
  },
  access: {
    ...(may && (may.canWrite || may.canPropose)
      ? { add: (text: string, kind?: Kind) => api.addProjectMemory(name, text, { kind }) }
      : {}),
    edit: (n, text) => api.editProjectMemory(name, n.id, { text, kind: n.kind }),
    remove: (n) => api.removeProjectMemory(name, n.id),
    approve: (n) => api.approveProjectMemory(name, [n.id]),
  },
});

/**
 * An agent's own, kept wherever it answers; with `project`, what it keeps for
 * that project alone. The server lets those be changed by whoever may change
 * both the agent and the project's memories, so both are asked.
 */
export const ofAgent = (name: string, project?: { name: string; title: string }): MemoryPlace => {
  const agent = agentShown(name);
  const own = agentMemory(name, project?.name);
  const label = project ? words.inProject(agent, project.title) : agent;
  return {
    key: project ? `agent:${project.name}/${name}` : `agent:${name}`,
    label,
    reach: project ? words.reach.agentIn(agent, project.title) : words.reach.agent(agent),
    tree: { scope: "agent", agent: name, ...(project && { project: project.name }) },
    mark: <AgentMark name={name} size={16} />,
    read: async () => {
      const [notes, ...may] = await Promise.all([
        own.read(),
        mayChange(`agent:${name}`, name),
        ...(project ? [mayChange(`project:${project.name}`, project.name)] : []),
      ]);
      // An agent whose memory is off is sent none of it, wherever it is kept.
      const off =
        notes.length > 0 &&
        (await api.memorySettings(name).then(
          (s) => !s.on,
          () => false,
        ));
      return {
        notes,
        canWrite: may.every(Boolean),
        ...(off && { reach: words.reach.agentOff(agent) }),
      };
    },
    access: {
      edit: (n, text) => own.edit(n.id, { text, kind: n.kind }),
      remove: (n) => own.forget(n.id),
      approve: (n) => own.approve(n.id),
    },
  };
};

/**
 * The reader's own, which nobody else sees. Agents are sent it in the
 * reader's own project, or anywhere they chose, and only while they alone
 * read the answer (personalMemoryReaches in internal/platform). `project` is
 * the session's.
 */
export const ofReader = (project = ""): MemoryPlace => ({
  key: "personal",
  label: words.personal,
  reach: words.reach.you,
  seen: words.personalOnly,
  tree: { scope: "me" },
  read: async () => {
    const [notes, folder, prefs] = await Promise.all([
      api.personalMemory(),
      folderOf("personal", "personal"),
      api.preferences().catch(() => undefined),
    ]);
    const here =
      (!!folder?.chat_project && folder.chat_project === project) ||
      // Preferences that could not be read say nothing of where it is not sent.
      prefs?.personal?.use_personal_memory_in_projects !== false;
    return {
      notes,
      canWrite: !!folder?.can_write,
      ...(!here && { reach: words.reach.youNotHere }),
    };
  },
  access: {
    edit: (n, text) => api.editPersonalMemory(n.id, { text, kind: n.kind }),
    remove: (n) => api.forgetPersonal(n.id),
    approve: (n) => api.approvePersonal([n.id]),
  },
});

/** The line a new memory is written on, before it is kept. */
const NEW = "new";

/**
 * Memory in a window of its own: every memory of each place given, those
 * waiting on the reader first, the chosen one whole with Edit and Delete, or
 * Decline and Approve while it is only proposed. What may be changed is what
 * the server says of each place, so opening it from a session gives nobody
 * more than that place's own page does.
 */
export function MemoryWindow({
  open,
  hint,
  places,
  used = [],
  adding = false,
  foot,
  onClose,
  onChanged,
}: {
  open: boolean;
  hint: string;
  /** Nearest first. One the reader may not open is left out. */
  places: readonly MemoryPlace[];
  /** What the session's calls read and wrote, listed last. */
  used?: readonly UsedItem[];
  /** Opens at a new memory, for a place that takes one. */
  adding?: boolean;
  foot?: ReactNode;
  onClose: () => void;
  /** Something in this place changed. */
  onChanged?: (key: string) => void;
}) {
  const [kept, setKept] = useState<Record<string, PlaceMemory | null>>({});
  const [failed, setFailed] = useState<Record<string, boolean>>({});
  const [picked, setPicked] = useState<string | null>(null);
  const [drafts, setDrafts] = useState<Record<string, string | undefined>>({});
  const own = places.find((p) => p.access.add);
  const which = places.map((p) => p.key).join("\n");
  const now = useRef(places);
  now.current = places;
  const read = useCallback(async (key: string) => {
    const place = now.current.find((p) => p.key === key);
    if (!place) return;
    try {
      const memory = await place.read();
      setKept((k) => ({ ...k, [key]: memory }));
      setFailed((f) => ({ ...f, [key]: false }));
    } catch (e) {
      // A place that is not the reader's to open is no fault: it is left out.
      const closed = [403, 404].includes((e as { status?: number }).status ?? 0);
      setKept((k) => ({ ...k, [key]: closed ? { notes: [], canWrite: false } : (k[key] ?? null) }));
      setFailed((f) => ({ ...f, [key]: !closed }));
    }
  }, []);
  useEffect(() => {
    if (!open) return;
    for (const key of which.split("\n")) void read(key);
  }, [open, which, read]);
  // Opened to add one, the field is there from the start; opened again, so is what was left in it.
  useEffect(() => {
    if (!open) return;
    setPicked(adding ? NEW : null);
    if (adding) setDrafts((d) => ({ ...d, [NEW]: d[NEW] ?? "" }));
  }, [open, adding]);

  const draft = (key: string) => (text: string | undefined) =>
    setDrafts((d) => ({ ...d, [key]: text }));
  const after = (place: MemoryPlace) => async (work: Promise<unknown>) => {
    await work;
    await read(place.key);
    onChanged?.(place.key);
  };

  const groups: WindowGroup[] = places.map((place) => {
    const memory = kept[place.key];
    const all = memory?.notes ?? [];
    // One past its expiry reaches no agent, so it is not listed as kept.
    const notes = all
      .filter((n) => n.status === "pending" || !expired(n))
      .sort((a, b) => Number(b.status === "pending") - Number(a.status === "pending"));
    const byId = new Map(all.filter((n) => n.status === "approved").map((n) => [n.id, n]));
    const items = notes.map((n) => {
      const key = `${place.key}/${n.id}`;
      return {
        key,
        label: n.text,
        end:
          n.status !== "pending" ? undefined : memory?.canWrite ? (
            <span className="text-aui-warn">{words.review}</span>
          ) : (
            words.proposed
          ),
        detail: (
          <MemoryDetail
            note={n}
            place={place}
            reach={memory?.reach ?? place.reach}
            replaces={n.replaces ? byId.get(n.replaces) : undefined}
            canWrite={!!memory?.canWrite}
            draft={drafts[key]}
            onDraft={draft(key)}
            onChange={after(place)}
          />
        ),
      };
    });
    if (place === own && place.access.add && drafts[NEW] !== undefined)
      items.unshift({
        key: NEW,
        label: drafts[NEW]?.trim() || words.fresh,
        end: undefined,
        detail: (
          <WrittenDetail
            title={words.fresh}
            facts={[memory?.canWrite === false ? words.waits(place.label) : place.reach]}
            text=""
            field={words.field}
            limit={LIMIT}
            draft={drafts[NEW]}
            onDraft={(text) => {
              draft(NEW)(text);
              if (text === undefined) setPicked((now) => (now === NEW ? null : now));
            }}
            onSave={async (text) => {
              const added = (await place.access.add?.(text)) as Note | undefined;
              await after(place)(Promise.resolve());
              if (added) setPicked(`${place.key}/${added.id}`);
            }}
          />
        ),
      });
    return { key: place.key, label: place.label, items };
  });
  groups.push({
    key: "used",
    label: words.used,
    items: used.map((u) => ({
      key: `used/${u.detail}:${u.label}`,
      label: u.label,
      end: u.detail,
      detail: (
        <WrittenDetail
          title={u.label}
          facts={[u.detail === "Wrote" ? words.wrote : words.read]}
          text=""
          none={words.usedOnly}
          field={words.field}
        />
      ),
    })),
  });

  const unread = places.filter((p) => failed[p.key]);
  return (
    <ListWindow
      title={words.title}
      hint={hint}
      open={open}
      onClose={onClose}
      groups={groups}
      picked={picked}
      onPick={setPicked}
      reading={places.every((p) => kept[p.key] === undefined)}
      problem={
        unread.length > 0 && (
          <p role="alert" className="px-3 text-aui-muted text-aui-sm max-sm:px-1">
            {words.failed(unread.map((p) => p.label).join(", "))}{" "}
            <button
              type="button"
              className={textAction}
              onClick={() => {
                for (const p of unread) void read(p.key);
              }}
            >
              {words.retry}
            </button>
          </p>
        )
      }
      empty={words.empty}
      foot={
        own ? (
          <Button
            variant="ghost"
            size="sm"
            className="-mx-2 px-2 font-normal text-aui-fg text-aui-sm"
            onClick={() => {
              setDrafts((d) => ({ ...d, [NEW]: d[NEW] ?? "" }));
              setPicked(NEW);
            }}
          >
            {words.add}
          </Button>
        ) : (
          foot
        )
      }
    />
  );
}

/** One memory, whole: what kind it is, whose, since when and from where, and what may be done with it. */
function MemoryDetail({
  note,
  place,
  reach,
  replaces,
  canWrite,
  draft,
  onDraft,
  onChange,
}: {
  note: Note;
  place: MemoryPlace;
  reach: string;
  /** The kept memory a proposal would change. */
  replaces?: Note;
  canWrite: boolean;
  draft?: string;
  onDraft: (text: string | undefined) => void;
  onChange: (work: Promise<unknown>) => Promise<void>;
}) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState(false);
  const pending = note.status === "pending";
  const known = KINDS.find((k) => k === note.kind);
  // What it is, or whose where nobody said what it is.
  const title =
    pending && note.forget
      ? words.wouldForget
      : pending && note.replaces
        ? words.change
        : known
          ? words.kind[known]
          : place.label;
  const when = ago(note.edited_at ?? note.at);
  const decide = (work: Promise<unknown>) => {
    setBusy(true);
    setProblem(false);
    onChange(work)
      .catch(() => setProblem(true))
      .finally(() => setBusy(false));
  };
  return (
    <WrittenDetail
      title={title}
      facts={[
        <span key="reach" data-testid="memory-reach">
          {reach}
        </span>,
        place.seen,
        pending ? words.proposedAt(when) : words.savedAt(when, note.by_name),
        note.source_name && (
          <>
            {words.from}{" "}
            {note.source_url ? (
              <a className="underline underline-offset-4 hover:text-aui-fg" href={note.source_url}>
                {note.source_name}
              </a>
            ) : (
              note.source_name
            )}
          </>
        ),
        note.expires_at && words.expires(ago(note.expires_at)),
        problem && (
          <span role="alert" className="text-aui-bad">
            {words.changeFailed}
          </span>
        ),
      ].filter(Boolean)}
      text={note.text}
      shown={
        pending ? (
          <MemoryChange
            before={note.forget ? note.text : replaces?.text}
            after={note.forget ? undefined : note.text}
          />
        ) : undefined
      }
      under={
        <MemoryHistory
          key={`${note.id}:${note.edited_at ?? ""}:${note.reviewed_at ?? ""}`}
          note={note}
          tree={place.tree}
        />
      }
      field={words.field}
      limit={LIMIT}
      draft={draft}
      onDraft={onDraft}
      onSave={
        canWrite && !note.forget ? (text) => onChange(place.access.edit(note, text)) : undefined
      }
      onDelete={canWrite && !pending ? () => onChange(place.access.remove(note)) : undefined}
      deleteQuestion={words.deleteAsk}
      actions={
        pending &&
        canWrite && (
          <DecisionPair
            about={note.text}
            busy={busy}
            onDecline={() => decide(place.access.remove(note))}
            onApprove={() => decide(place.access.approve(note))}
          />
        )
      }
    />
  );
}
