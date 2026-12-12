import { defaultCopy } from "@humagen/components";
import { ProjectIcon, XIcon } from "@humagen/renderweb";
import type { ReactNode } from "react";
import type { ProjectView } from "./api.ts";
import type { Attached } from "./attachments.ts";
import { agentPickerRow } from "./ComposerChoices.tsx";
import { attachmentRow, ComposerPaneMenu, type PaneMenuRow } from "./PaneMenu.tsx";
import { above, titleOf } from "./projects.ts";

import { savedFilePickerRow } from "./SavedFilePicker.tsx";

const words = defaultCopy.chat;

/**
 * Where a conversation the + menu sets up lives: `project` null is not
 * chosen yet, "" is the workspace. Its agents are not kept here: they are
 * the agents its draft mentions (`mentionsIn`), so the words are the one
 * place they are kept.
 */
import type { Selection } from "./plusSelection.ts";

export { emptySelection, mentionPicks, type Selection } from "./plusSelection.ts";

type Choice = { name: string; description?: string };

/**
 * A conversation's + menu: files, agents to mention, and settings for the
 * conversation. Skills are the `/` completion in the words.
 */
export function PlusMenu({
  agents,
  initialPane,
  mentioned = [],
  onMention,
  onAttach,
  onAttachSaved,
  savedProject,
  onClose,
  onLeave,
  projectFixed,
  finder,
  settings = [],
}: {
  /** The agents that may answer where the conversation lives. Null while they load. */
  agents: Choice[] | null;
  initialPane?: string;
  /** The agents the draft mentions, each shown as picked. */
  mentioned?: string[];
  /** Mentions an agent in the draft, or takes its mention out when it is mentioned. */
  onMention?: (name: string) => void;
  onAttach: () => void;
  onAttachSaved?: (file: Attached) => void;
  savedProject?: string;
  onClose: () => void;
  /** Closes it as focus moves elsewhere, leaving focus where it went. */
  onLeave?: () => void;
  finder?: ReactNode;
  settings?: PaneMenuRow[];
  /** Why the conversation's project and channel cannot change. */
  projectFixed?: string;
}) {
  const rows: PaneMenuRow[] = [
    attachmentRow(onAttach),
    ...(onAttachSaved ? [savedFilePickerRow(onAttachSaved, savedProject)] : []),
    agentPickerRow({
      available: agents,
      mentioned,
      onMention,
      note: projectFixed,
      finder: projectFixed ? undefined : finder,
    }),
  ];
  return (
    <ComposerPaneMenu
      initialPane={initialPane}
      rows={[...rows, ...settings]}
      onClose={onClose}
      onLeave={onLeave}
      data-plus-menu
    />
  );
}

const chip =
  "inline-flex min-h-7 max-w-full min-w-0 items-center gap-1.5 pr-1 text-aui-xs text-aui-muted";
const remove =
  "inline-flex size-6 shrink-0 items-center justify-center rounded-aui-sm text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent";

/**
 * Where the conversation is filed, as a text control in the composer's bar:
 * the project with its path (and channel when not general), or the control
 * a host passes to change it. The agents a message goes to are its
 * mentions, in its words, never here.
 */
export function SelectionChips({
  selection,
  projects,
  workspace,
  onChange,
  projectFixed,
  personalProject,
  projectControl,
}: {
  projectControl?: ReactNode;
  selection: Selection;
  projects?: ProjectView[] | null;
  personalProject?: string;
  workspace?: string;
  onChange: (next: Selection) => void;
  /** The project can't be removed, as when an agent has run in the conversation. */
  projectFixed?: boolean;
}) {
  const { project, channel } = selection;
  const p = project ? projects?.find((x) => x.name === project) : undefined;
  const where =
    project === null
      ? null
      : project === ""
        ? workspace || words.projectless
        : p
          ? titleOf(p)
          : project === personalProject
            ? defaultCopy.projects.personalTitle
            : project;
  const path = p ? above(p) : [];
  const label =
    where === null ? null : channel && channel !== "general" ? `${where} / #${channel}` : where;
  if (label === null && !projectControl) return null;
  return (
    <ul aria-label={words.selected} className="flex min-w-0 flex-wrap items-center gap-1">
      <li
        className={`humagen-chip-project ${projectControl ? "humagen-chip-picker min-w-0 max-w-full" : chip}`}
        title={path.length > 0 ? [...path, where].join(" › ") : undefined}
      >
        {projectControl ?? (
          <>
            <ProjectIcon size={13} className="shrink-0 text-aui-muted" />
            <span className="truncate">{label}</span>
            {!projectFixed && (
              <button
                type="button"
                className={remove}
                aria-label={words.removeProject(label ?? "Personal")}
                onClick={() => onChange({ ...selection, project: null, channel: "general" })}
              >
                <XIcon size={12} />
              </button>
            )}
          </>
        )}
      </li>
    </ul>
  );
}
