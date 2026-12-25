import { defaultCopy } from "@humagen/components";
import { InstructionsWindow } from "./InstructionsWindow.tsx";
import { MemoryWindow, ofAgent, ofProject, ofReader, ofSession } from "./MemoryWindow.tsx";
import type { RunGuidance } from "./RepositoryGuidance.tsx";
import { href } from "./route.ts";
import type { SessionSources } from "./SessionSections.tsx";
import type { UsedItem } from "./sessionSummary.ts";

/**
 * The windows a session's Details and a project's page open, read when one is
 * first asked for: what sessions are told and what is kept for them, by place.
 */

/** A project on its own page: its place, and what the reader may do with its memories there. */
export interface ProjectWindowPlace {
  /** The workspace, then each project down to this one, "" for the workspace. */
  places: readonly { name: string; title: string }[];
  /** This one. */
  name: string;
}

/** A project's instructions, opened at its own and ready to be written by whoever may. */
export function ProjectInstructionsWindow({
  open,
  places,
  name,
  canEdit,
  onClose,
  onChanged,
}: ProjectWindowPlace & {
  open: boolean;
  canEdit: boolean;
  onClose: () => void;
  onChanged: () => void;
}) {
  const words = defaultCopy.instructionsWindow;
  return (
    <InstructionsWindow
      open={open}
      hint={name ? words.projectHint : words.workspaceHint}
      places={places}
      start={name}
      writing={canEdit}
      onClose={onClose}
      onChanged={onChanged}
    />
  );
}

/** A project's memories, then those kept above it. One is added here, by whoever may propose it. */
export function ProjectMemoryWindow({
  open,
  places,
  name,
  canDecide,
  canPropose,
  adding,
  onClose,
  onChanged,
}: ProjectWindowPlace & {
  open: boolean;
  canDecide: boolean;
  canPropose: boolean;
  /** Opened to add the first. */
  adding: boolean;
  onClose: () => void;
  onChanged: () => void;
}) {
  const words = defaultCopy.memoryWindow;
  return (
    <MemoryWindow
      open={open}
      hint={name ? words.projectHint : words.workspaceHint}
      places={[...places]
        .reverse()
        .map((p) =>
          ofProject(
            p.name,
            p.title,
            p.name === name ? { canWrite: canDecide, canPropose } : undefined,
          ),
        )}
      adding={adding}
      onClose={onClose}
      onChanged={onChanged}
    />
  );
}

export function SessionInstructionsWindow({
  open,
  sources,
  guidance,
  onClose,
}: {
  open: boolean;
  sources: SessionSources;
  guidance: readonly RunGuidance[];
  onClose: () => void;
}) {
  return (
    <InstructionsWindow
      open={open}
      hint={defaultCopy.instructionsWindow.sessionHint}
      places={sources.places}
      agents={sources.agents}
      reader
      guidance={guidance}
      onClose={onClose}
    />
  );
}

export function SessionMemoryWindow({
  open,
  thread,
  sources,
  used,
  onClose,
  onChanged,
}: {
  open: boolean;
  thread: string;
  sources: SessionSources;
  used: readonly UsedItem[];
  onClose: () => void;
  onChanged: () => void;
}) {
  const words = defaultCopy.memoryWindow;
  // The session's own project, which each agent keeps some memories for.
  const project = sources.places.at(-1);
  return (
    <MemoryWindow
      open={open}
      hint={words.sessionHint}
      // Nearest the session first.
      places={[
        ofSession(thread),
        ...[...sources.places].reverse().map((p) => ofProject(p.name, p.title)),
        ...sources.agents.flatMap((name) => [
          ...(project?.name ? [ofAgent(name, project)] : []),
          ofAgent(name),
        ]),
        ofReader(project?.name),
      ]}
      used={used}
      foot={
        <a
          href={href({ page: "settings", section: "memory" })}
          className="inline-flex min-h-7 items-center rounded-aui underline-offset-4 hover:text-aui-fg hover:underline focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:min-h-11"
        >
          {words.settings}
        </a>
      }
      onClose={onClose}
      onChanged={(key) => key === "session" && onChanged()}
    />
  );
}
