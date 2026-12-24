import type { Client } from "./api.ts";

/** What an address copied from Slack points at. */
export interface SlackRef {
  /** The channel's id: C for a public channel, G for a private one, D for a direct message. */
  channel: string;
  /** Its workspace, which only the web client's and the desktop app's addresses name. */
  team?: string;
}

const ID = "([CGD][A-Z0-9]{2,31})(?:/|$)";
const ARCHIVE = new RegExp(`^/archives/${ID}`, "i");
const CLIENT = new RegExp(`^/client/([TE][A-Z0-9]+)/${ID}`, "i");
/** A Slack channel's id as Slack writes it: C for a public channel, G for a private one. */
const CHANNEL = /^[CG][A-Z0-9]{2,31}$/;

/**
 * Reads an address copied from Slack: a channel's or a message's Copy link
 * (`acme.slack.com/archives/C…`, with `/p…` for a message), the web client's
 * own (`app.slack.com/client/T…/C…`), or a deep link
 * (`slack://channel?team=T…&id=C…`). A message's is read as the channel it is
 * in. Nothing else is one: any other site's address is undefined.
 */
export function slackRef(input: string): SlackRef | undefined {
  let url: URL;
  try {
    url = new URL(input.trim());
  } catch {
    return undefined;
  }
  let team: string | undefined;
  let channel: string | undefined;
  if (url.protocol === "slack:" && url.hostname.toLowerCase() === "channel") {
    team = url.searchParams.get("team") ?? undefined;
    channel = new RegExp(`^${ID}`, "i").exec(url.searchParams.get("id") ?? "")?.[1];
  } else if (url.protocol === "https:" && url.hostname.endsWith(".slack.com")) {
    channel = ARCHIVE.exec(url.pathname)?.[1];
    if (!channel) [, team, channel] = CLIENT.exec(url.pathname) ?? [];
  }
  if (!channel) return undefined;
  team = team?.toUpperCase();
  // An organization's address names the organization (E), which no app is known by.
  return { channel: channel.toUpperCase(), ...(team?.startsWith("T") ? { team } : {}) };
}

/** A channel to link or post in and the Slack app to do it through, or why there is none. */
export type SlackChannel =
  | { channel: string; client: string | undefined }
  | { problem: "invalid" | "direct" | "workspace" };

/**
 * Reads what a person typed or pasted for a Slack channel: its id, or an
 * address copied from Slack. chosen is the app they picked; an address that
 * names its workspace moves it to an app in that workspace.
 */
export function slackChannel(
  input: string,
  clients: Client[],
  chosen: string | undefined,
): SlackChannel {
  const ref = slackRef(input);
  if (!ref) {
    const id = input.trim().toUpperCase();
    return CHANNEL.test(id) ? { channel: id, client: chosen } : { problem: "invalid" };
  }
  if (ref.channel.startsWith("D")) return { problem: "direct" };
  if (!ref.team) return { channel: ref.channel, client: chosen };
  const there = clients.filter((c) => c.identity.team === ref.team);
  const client = there.find((c) => c.id === chosen) ?? there[0];
  return client ? { channel: ref.channel, client: client.id } : { problem: "workspace" };
}
