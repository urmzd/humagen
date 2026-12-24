import { defaultCopy } from "@humagen/components/copy";
import type { Client } from "./api.ts";
import { agentShown } from "./branding.ts";

const words = defaultCopy.installedApps;

/** Whether an administrator may change an app here: any but one the server's own configuration keeps. */
export function editable(c: Pick<Client, "managed">): boolean {
  return !c.managed || c.managed === "app" || c.managed === "installation";
}

/** Whether an app can be removed here. The one the server starts goes only with its configuration. */
export function removable(c: Pick<Client, "managed">): boolean {
  return !c.managed || c.managed === "installation";
}

/** Why the server refused a change to an app, as a sentence: its message without the word for its kind. */
export function refusal(e: unknown, otherwise: string = words.saveFailed): string {
  if (!(e instanceof Error)) return otherwise;
  return e.message.replace(/^clients: [a-z' ]+: (.)/, (_, first: string) => first.toUpperCase());
}

/** Which account an app is installed on, in its surface's words. */
export function appIdentity(c: Pick<Client, "surface" | "identity">): string {
  const { team, app_id, owners, installation } = c.identity;
  const parts =
    c.surface === "slack"
      ? [team && words.team(team)]
      : [owners?.length && owners.join(", "), installation && words.installation(installation)];
  return [...parts, app_id && words.app(app_id)].filter(Boolean).join(", ");
}

/** An agent as a person reads it, `*` included. */
export function answerer(agent: string): string {
  return agent === "*" ? defaultCopy.auto.handle : agentShown(agent);
}

/** Who answers in an app what names no agent, and whether that comes from the workspace. */
export function answersOf(c: Client): { agent?: string; inherited: boolean } {
  // A server from before the default was resolved says only the app's own.
  const agent = c.default_resolved?.agent ?? c.default_agent;
  return { agent: agent ? answerer(agent) : undefined, inherited: !c.default_agent };
}

/** The people an administrator named, one a line, as they are edited. */
export function peopleLines(people: Record<string, string>): string {
  return Object.entries(people)
    .map(([account, person]) => `${account}=${person}`)
    .join("\n");
}

/** Reads those lines back. `bad` is the first line that names nobody, and then nothing is saved. */
export function readPeople(text: string): { people: Record<string, string>; bad?: string } {
  const people: Record<string, string> = {};
  for (const line of text.split("\n").map((l) => l.trim())) {
    if (!line) continue;
    const at = line.indexOf("=");
    const account = line.slice(0, at).trim();
    const person = line.slice(at + 1).trim();
    if (at <= 0 || !account || !person) return { people, bad: line };
    people[account] = person;
  }
  return { people };
}

/** The agents an app may send work to: every agent, or its default and the ones it names. */
export function reachable(c: Client | null, all: string[]): string[] {
  if (!c) return [];
  if (c.agents?.includes("*")) return all;
  const answers = c.default_agent || c.default_resolved?.agent || "";
  return [...new Set([answers, ...(c.agents ?? [])])].filter(Boolean);
}

/**
 * What keeps an app from answering though it is on: it takes no event in, as
 * one just installed does until an administrator says what it may, or it takes
 * them in and may not post what comes of them.
 */
export function muteOf(c: Pick<Client, "capabilities">): "nothing" | "silent" | undefined {
  if (!c.capabilities) return undefined;
  if (!c.capabilities.events?.length) return "nothing";
  return c.capabilities.deliver_outcomes ? undefined : "silent";
}
