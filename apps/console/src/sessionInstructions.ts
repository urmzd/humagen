import { defaultCopy } from "@humagen/components";
import type { ProjectView } from "../../../packages/client/src/generated/types.ts";
import { ApiError, api } from "./api.ts";
import { agentShown } from "./branding.ts";
import { readableProject, updateOf } from "./projects.ts";
import { href } from "./route.ts";

// What the agents answering in a session are told before its first message,
// level by level. Read only when a session's Instructions are opened.

const words = defaultCopy.sessionWindows;

/** The most characters a project's instructions take, and a person's own: the server's limits. */
const MOST = { project: 4000, you: 500 };

/** One place instructions are kept, as far as they reach a session. */
export interface InstructionLevel {
  id: string;
  title: string;
  /** Who is told them. */
  reach: string;
  text: string;
  /** The most characters it takes. */
  most: number;
  /** Saves the whole text. Absent for someone who may only read it. */
  save?: (text: string) => Promise<InstructionLevel>;
  /** Where it is changed instead: an agent's own page. */
  href?: string;
}

export interface SessionInstructions {
  levels: InstructionLevel[];
  /** Something the reader may see could not be read. */
  partial: boolean;
}

function projectLevel(p: ProjectView): InstructionLevel {
  const root = p.name === "";
  const title = root ? words.level.workspace : readableProject(p.name, [p]);
  // A project kept in the platform file is changed there.
  const canEdit = p.actions.includes("edit") && p.managed !== "file";
  return {
    id: `project:${p.name}`,
    title,
    reach: root ? words.instructions.reach.workspace : words.instructions.reach.project(title),
    text: p.instructions ?? "",
    most: MOST.project,
    ...(canEdit
      ? {
          save: async (text: string) =>
            projectLevel(await api.updateProject(p.name, updateOf(p, { instructions: text }))),
        }
      : {}),
  };
}

/**
 * How the reader asks agents to brief them, which goes only with their own
 * messages. It is one field of their preferences, saved whole, so the rest is
 * read again first and sent back as it is now.
 */
function yourLevel(text: string): InstructionLevel {
  return {
    id: "you",
    title: words.level.you,
    reach: words.instructions.reach.you,
    text,
    most: MOST.you,
    save: async (briefing) => {
      const now = await api.preferences();
      if (!now.personal) throw new Error("preferences without a person's own part");
      const saved = await api.savePreferences({
        display_name: now.display_name,
        theme: now.theme,
        accent: now.accent,
        personal: { ...now.personal, briefing },
      });
      // The console holds the preferences too, and would save the old ones back (preferences.ts).
      window.dispatchEvent(new CustomEvent("humagen:preferences", { detail: saved }));
      return yourLevel(saved.personal?.briefing ?? "");
    },
  };
}

/**
 * The instructions that reach a session and that the reader may see: its
 * project's, those of the projects above it and the workspace, nearest first,
 * then the agent's own, then the reader's. The server says what they may
 * change; what they may not see is left out.
 */
export async function readInstructions({
  project,
  agent,
}: {
  /** The project the session is filed in, "" for the workspace. */
  project: string;
  /** The agent that answers in it. */
  agent?: string;
}): Promise<SessionInstructions> {
  let partial = false;
  const maybe = <T>(read: Promise<T>): Promise<T | undefined> =>
    read.catch((e: unknown) => {
      if (!(e instanceof ApiError && (e.status === 403 || e.status === 404))) partial = true;
      return undefined;
    });
  const [place, context, prefs] = await Promise.all([
    maybe(api.project(project)),
    agent ? maybe(api.projectContext(project, agent, "")) : undefined,
    maybe(api.preferences()),
  ]);
  const told = context?.layers.find((l) => l.kind === "agent_instructions" && l.text.trim());
  return {
    levels: [
      ...(place ? [place.project, ...[...place.ancestors].reverse()].map(projectLevel) : []),
      ...(agent && told
        ? [
            {
              id: `agent:${agent}`,
              title: agentShown(agent),
              reach: words.instructions.reach.agent(agentShown(agent)),
              // Long ones are cut short here; the agent's page has them whole.
              text: told.preview_omitted > 0 ? `${told.text}…` : told.text,
              most: 0,
              href: href({ page: "agent", name: agent, tab: "prompt" }),
            },
          ]
        : []),
      ...(prefs?.personal ? [yourLevel(prefs.personal.briefing)] : []),
    ],
    partial,
  };
}
