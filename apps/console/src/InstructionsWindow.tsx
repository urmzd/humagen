import { defaultCopy } from "@humagen/components";
import { FolderIcon, GitHubIcon, LayersIcon, UserIcon } from "@humagen/renderweb";
import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { api, type ProjectView, type Revision } from "./api.ts";
import { agentShown } from "./branding.ts";
import { ListWindow, type WindowGroup, type WindowItem, WrittenDetail } from "./ListWindow.tsx";
import { updateOf } from "./projects.ts";
import { GuidanceDetail, guidanceRows } from "./RepositoryFiles.tsx";
import type { RunGuidance } from "./RepositoryGuidance.tsx";
import { href } from "./route.ts";
import { AgentMark } from "./ui.tsx";

const words = defaultCopy.instructionsWindow;

/** The most characters a project's instructions hold, and how a person asks to be briefed. */
const LIMIT = 4000;
const BRIEFING_LIMIT = 500;

/** A project instructions come from, "" for the workspace, by what people see for it. */
export interface InstructionsPlace {
  name: string;
  title: string;
}

/** Instructions as read from one place: a project or the workspace, an agent, or the reader. */
type Held =
  | { from: "project"; project: ProjectView }
  | { from: "reader"; briefing: string }
  | {
      from: "agent";
      revision: Revision;
      builtin: boolean;
      canWrite: boolean;
      /** Changed on its own page only: a new revision there is kept with its Always skills. */
      onItsPage: boolean;
    };

async function readProject(name: string): Promise<Held> {
  return { from: "project", project: (await api.project(name)).project };
}

async function readAgent(name: string): Promise<Held> {
  // The list of places says whether the reader may change this agent, where it lives and all.
  const [list, folders] = await Promise.all([
    api.agentList(),
    api.memoryFolders(name, `agent:${name}`).catch(() => []),
  ]);
  const revision = list.agents.find((a) => a.spec.name === name);
  if (!revision) throw new Error(`no agent ${name}`);
  const builtin = !!list.builtin?.includes(name);
  const may = !builtin && !!folders.find((f) => f.id === `agent:${name}`)?.can_write;
  // An agent's Always skills are kept for one revision of it, and its turns
  // stop at the next until someone keeps them again, which its page asks.
  const pinned =
    may &&
    (await api.agentSkillDefaults(name).then(
      (d) => d.skills.length > 0,
      () => true,
    ));
  return { from: "agent", revision, builtin, canWrite: may && !pinned, onItsPage: may && pinned };
}

/** How the reader asked agents to brief them. A server that keeps none for them has no such place. */
async function readReader(): Promise<Held | null> {
  const { personal } = await api.preferences();
  return personal ? { from: "reader", briefing: personal.briefing } : null;
}

/** One field of the reader's preferences, saved with the rest as it is now. */
async function saveBriefing(briefing: string): Promise<void> {
  const now = await api.preferences();
  if (!now.personal) throw new Error("preferences without a person's own part");
  await api.savePreferences({
    display_name: now.display_name,
    theme: now.theme,
    accent: now.accent,
    personal: { ...now.personal, briefing },
  });
}

/**
 * Instructions in a window of their own (DES-187): the workspace's, those of
 * each project down to this one, and each agent's, in the order an agent is
 * told them, how the reader asked to be briefed, then the files it read from
 * a repository. Whoever may change one
 * on its own page may change it here, and nobody else: a project's are saved
 * from the version read, an agent's as a new revision.
 */
export function InstructionsWindow({
  open,
  hint,
  places,
  agents = [],
  reader = false,
  guidance = [],
  start = null,
  writing = false,
  onClose,
  onChanged,
}: {
  open: boolean;
  hint: string;
  /** The workspace first, then each project down to the one it is opened for. */
  places: readonly InstructionsPlace[];
  agents?: readonly string[];
  /** How the reader asked to be briefed is listed too. */
  reader?: boolean;
  guidance?: readonly RunGuidance[];
  /** The project it opens at. Left out, it opens at the list. */
  start?: string | null;
  /** It opens ready to write that project's. */
  writing?: boolean;
  onClose: () => void;
  onChanged?: () => void;
}) {
  const [held, setHeld] = useState<Record<string, Held | null>>({});
  const [picked, setPicked] = useState<string | null>(null);
  const [drafts, setDrafts] = useState<Record<string, string | undefined>>({});
  const read = useCallback(async (key: string) => {
    const name = key.slice(key.indexOf(":") + 1);
    try {
      const next = await (key === "reader:"
        ? readReader()
        : key.startsWith("agent:")
          ? readAgent(name)
          : readProject(name));
      setHeld((h) => ({ ...h, [key]: next }));
      return next;
    } catch {
      // What the reader may not open is left out, as on every other page.
      setHeld((h) => ({ ...h, [key]: null }));
      return null;
    }
  }, []);
  const keys = [
    ...places.map((p) => `project:${p.name}`),
    ...agents.map((a) => `agent:${a}`),
    ...(reader ? ["reader:"] : []),
  ];
  const which = keys.join("\n");
  const at = start === null ? null : `project:${start}`;
  const opened = useRef(false);
  useEffect(() => {
    if (!open) {
      opened.current = false;
      return;
    }
    const first = !opened.current;
    opened.current = true;
    if (first) setPicked(at);
    for (const key of which.split("\n").filter(Boolean))
      void read(key).then((now) => {
        if (!first || !writing || key !== at || now?.from !== "project") return;
        setDrafts((d) => ({ ...d, [key]: d[key] ?? now.project.instructions ?? "" }));
      });
  }, [open, which, at, writing, read]);

  const written = (
    key: string,
    detail: {
      title: string;
      facts: ReactNode[];
      text: string;
      limit?: number;
      save?: (text: string) => Promise<unknown>;
    },
  ) => (
    <WrittenDetail
      title={detail.title}
      facts={detail.facts}
      text={detail.text}
      none={words.noneYet}
      field={words.field}
      limit={detail.limit}
      clearable
      editLabel={detail.text ? undefined : words.add}
      draft={drafts[key]}
      onDraft={(text) => setDrafts((d) => ({ ...d, [key]: text }))}
      onSave={
        detail.save &&
        (async (text) => {
          await detail.save?.(text);
          await read(key);
          onChanged?.();
        })
      }
    />
  );

  /** A line for each place that was read: with nothing in it, only for whoever may write there. */
  const lines = (from: Held["from"]): WindowItem[] =>
    keys.flatMap((key) => {
      const h = held[key];
      if (h?.from !== from) return [];
      if (h.from === "reader")
        return {
          key,
          label: words.you,
          mark: <UserIcon size={16} />,
          end: h.briefing ? undefined : words.none,
          detail: written(key, {
            title: words.you,
            facts: [words.toYou],
            text: h.briefing,
            limit: BRIEFING_LIMIT,
            save: saveBriefing,
          }),
        };
      if (h.from === "agent") {
        const { spec, rev } = h.revision;
        const text = spec.system_prompt;
        if (!text && !h.canWrite) return [];
        return {
          key,
          label: agentShown(spec.name),
          mark: <AgentMark name={spec.name} size={18} />,
          end: text ? undefined : words.none,
          detail: written(key, {
            title: agentShown(spec.name),
            facts: [
              words.byAgent(agentShown(spec.name)),
              h.builtin ? words.builtin : words.revision(rev),
              ...(h.onItsPage
                ? [
                    <a
                      key="page"
                      href={href({ page: "agent", name: spec.name, tab: "prompt" })}
                      className="text-aui-fg underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-aui-accent"
                    >
                      {words.editOnPage}
                    </a>,
                  ]
                : []),
            ],
            text,
            save: h.canWrite
              ? (next) => api.reviseAgent({ ...spec, system_prompt: next }, rev)
              : undefined,
          }),
        };
      }
      const p = h.project;
      const text = p.instructions ?? "";
      const canEdit = p.actions.includes("edit") && p.managed !== "file";
      if (!text && !canEdit) return [];
      const title = places.find((place) => place.name === p.name)?.title ?? p.title ?? p.name;
      return {
        key,
        label: title,
        mark: p.name ? <FolderIcon size={16} /> : <LayersIcon size={16} />,
        end: text ? undefined : words.none,
        detail: written(key, {
          title,
          facts: [
            p.name ? words.inProject(title) : words.everywhere,
            ...(p.managed === "file" ? [words.fromFile] : []),
          ],
          text,
          limit: LIMIT,
          save: canEdit
            ? (next) => api.updateProject(p.name, updateOf(p, { instructions: next }))
            : undefined,
        }),
      };
    });
  const groups: WindowGroup[] = [
    { key: "projects", label: words.projects, items: lines("project") },
    { key: "agents", label: words.agents, items: lines("agent") },
    { key: "reader", label: words.personal, items: lines("reader") },
    {
      key: "repository",
      label: words.repository,
      items: guidanceRows(guidance).map((g) => ({
        key: `repository:${g.entry.run}`,
        label: g.label,
        mark: <GitHubIcon size={16} />,
        detail: <GuidanceDetail entry={g.entry} />,
      })),
    },
  ];
  return (
    <ListWindow
      title={words.title}
      hint={hint}
      open={open}
      onClose={onClose}
      groups={groups}
      picked={picked}
      onPick={setPicked}
      // The first that says something, over an empty one listed to be written.
      first={groups.flatMap((g) => g.items).find((i) => !i.end)?.key}
      reading={keys.length > 0 && keys.every((k) => held[k] === undefined)}
      empty={words.empty}
    />
  );
}
