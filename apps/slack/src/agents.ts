import type { Agent, ClientRecord } from "./humagen.ts";

/**
 * Who answers a message. In order:
 *
 * 1. When the message opened with the app's own mention (`addressed`), an
 *    agent named first after it: `ask docs-bot help`, `docs-bot: help` or
 *    `@docs-bot help` (see `leadingAgent`). Then an agent named anywhere in
 *    it as `@name`. Either only when that agent exists and this surface may
 *    route to it, and the name is taken out of the message. `@auto` names
 *    nobody.
 * 2. The default agent: the client's, or the one configured for the app.
 *    `*` asks every agent available where the message lands whether to take
 *    it, where this surface may reach any agent.
 * 3. Nobody, when the surface may reach any agent: the app sends no agent,
 *    and the default the workspace sets decides, or its entry agent.
 * 4. The default the client inherits from the workspace, where it lists its
 *    agents and names none (`default_resolved`). The platform has already
 *    held it to the client's list.
 *
 * Nothing is picked here. With a client that lists its agents and inherits
 * none it may reach, nothing is chosen. A client that lists
 * its agents never sends `*` as its default: the platform asks every agent
 * available where the run lands, and the API does not tell it the client's
 * list, so one that joins could be one the list leaves out.
 */
export type Choice =
  | { agent: string; text: string; how: "named" | "default" }
  | { agent: ""; text: string; how: "inherited" }
  | { agent: null; text: string; how: "none" };

export interface Routing {
  /** The client this app is, when it is one. Its list is default deny. */
  client?: ClientRecord | null;
  /** The app's own default, used when it is not a client or the client has none. */
  defaultAgent?: string;
}

/** The default that lets every agent available decide whether to take a message. It is no agent. */
export const AUTO = "*";

/**
 * The platform's agent that builds and changes agents with a person, each
 * change after someone approves it: the entry agent, humagen, which took over
 * from the builder. Home offers Build an Agent only where
 * this app may reach it.
 */
export const BUILDER = "humagen";

/**
 * Whether this surface may route to an agent. Without a client, any agent in
 * the workspace. `*` only where the surface may reach any agent, this
 * app's own choice: the platform asks only a client's agents for a run that
 * acts for its person (`act_as`).
 */
export function mayRoute(routing: Routing, name: string): boolean {
  const client = routing.client;
  if (!client) return true;
  if (!client.enabled) return false;
  const any = (client.agents ?? []).includes("*");
  if (name === AUTO) return any;
  return (
    client.default_agent === name ||
    any ||
    (client.agents ?? []).includes(name) ||
    inherited(client) === name
  );
}

/** The default a client that names none inherits, when it is one agent it may reach. */
function inherited(client: ClientRecord): string | undefined {
  const agent = client.default_agent ? undefined : client.default_resolved?.agent;
  return agent === AUTO ? undefined : agent;
}

const NAMED = /(^|\s)@([A-Za-z0-9][A-Za-z0-9_-]*)(?=$|[\s,.:;!?])/g;

/** Whether a message names one of these agents with `@name`, anywhere in it. */
export function namesAgent(text: string, agents: Agent[]): boolean {
  const known = new Set(agents.map((a) => a.name));
  for (const m of text.matchAll(NAMED)) if (known.has(m[2] as string)) return true;
  return false;
}

const ASKED = /^\s*ask\s+@?([A-Za-z0-9][A-Za-z0-9_-]*)(?=$|[\s,.:;!?])[\s,:;-]*/i;
const TAGGED = /^\s*@([A-Za-z0-9][A-Za-z0-9_-]*)(?=$|[\s,.:;!?])[\s,:;-]*/;
const SET_APART = /^\s*([A-Za-z0-9][A-Za-z0-9_-]*)[:,][\s,:;-]*/;

/**
 * The agent a message names first, as `@Humagen` is followed on every
 * surface: `ask docs-bot help`, `docs-bot: help` or `@docs-bot help`. A bare
 * first word with no `:` or `,` after it is part of the question ("docs are
 * stale"). Agents are not Slack users, so a person cannot pick one from
 * Slack's list and types its name. Only an agent that exists and, with
 * routing, that this surface may route to. `text` is what follows the name.
 */
export function leadingAgent(
  text: string,
  agents: Agent[],
  routing?: Routing,
): { agent: string; text: string } | null {
  const m = ASKED.exec(text) ?? TAGGED.exec(text) ?? SET_APART.exec(text);
  if (!m) return null;
  const word = (m[1] as string).toLowerCase();
  const found = agents.find((a) => a.name.toLowerCase() === word);
  if (!found || (routing && !mayRoute(routing, found.name))) return null;
  return { agent: found.name, text: text.slice(m[0].length).trim() };
}

/** The message with the agent it names first written as `@name`, the tag the platform reads. */
export function tagLeading(text: string, agents: Agent[]): string {
  const lead = leadingAgent(text, agents);
  if (!lead) return text;
  return lead.text ? `@${lead.agent} ${lead.text}` : `@${lead.agent}`;
}

export function choose(
  text: string,
  agents: Agent[],
  routing: Routing,
  opts: { addressed?: boolean } = {},
): Choice {
  const said = text.trim();
  const lead = opts.addressed ? leadingAgent(said, agents, routing) : null;
  if (lead) return { agent: lead.agent, text: lead.text || said, how: "named" };
  const known = new Set(agents.map((a) => a.name));
  for (const m of said.matchAll(NAMED)) {
    const name = m[2] as string;
    if (!known.has(name) || !mayRoute(routing, name)) continue;
    const at = (m.index ?? 0) + (m[1] ?? "").length;
    const rest = `${said.slice(0, at)}${said.slice(at + name.length + 1)}`
      .replace(/\s{2,}/g, " ")
      .replace(/^[\s,:]+/, "")
      .trim();
    return { agent: name, text: rest || said, how: "named" };
  }
  if (routing.client && !routing.client.enabled) return { agent: null, text: said, how: "none" };
  const fallback = routing.client?.default_agent || routing.defaultAgent;
  if (fallback && mayRoute(routing, fallback))
    return { agent: fallback, text: said, how: "default" };
  if (!routing.client || (routing.client.agents ?? []).includes("*"))
    return { agent: "", text: said, how: "inherited" };
  const agent = inherited(routing.client);
  return agent ? { agent, text: said, how: "default" } : { agent: null, text: said, how: "none" };
}
