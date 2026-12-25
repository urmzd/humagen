import { channelBackground, type SlackChannel } from "./history.ts";
import type { ChannelReport } from "./humagen.ts";
import { type SlackApi, SlackError } from "./slack.ts";

/**
 * What a channel is called, who can read it and who is in it, for the
 * messages posted there. A conversation in a channel is kept in Humagen, in
 * the project made for the channel, and is read there by the people the
 * channel is open to, so each message says who that is now.
 *
 * Nothing here holds a question up for long, and nothing here is guessed: a
 * channel Slack would not describe this time is reported as nothing, and
 * Humagen keeps that conversation to whoever asked.
 */
export class Channels {
  private readonly infos = new Map<string, Kept<SlackChannel>>();
  private readonly lists = new Map<string, Kept<string[]>>();
  private readonly now: () => number;

  constructor(
    private readonly slack: SlackApi,
    private readonly opts: {
      botUser: string;
      now?: () => number;
      log?: (line: string) => void;
    },
  ) {
    this.now = opts.now ?? Date.now;
  }

  /** Keep what another read of the channel just said, so it is not asked for twice. */
  saw(channel: string, info?: SlackChannel, refused?: string) {
    this.keep(this.infos, channel, info, refused);
  }

  /** What to tell Humagen of the channel `asker` posted in. */
  async report(channel: string, asker: string): Promise<ChannelReport> {
    if (channel.startsWith("D")) return {};
    const { value: info, refused } = await this.info(channel);
    // An app reads every public channel, so one it lacks the scope for is private.
    const type = refused === "missing_scope" ? "private_channel" : audienceOf(channel, info);
    if (!type) return {};
    const name = Array.from(info?.is_mpim ? "" : (info?.name ?? ""))
      .slice(0, 120)
      .join("");
    const named = name ? { channel_name: name } : {};
    if (type === "public_channel") return { ...named, audience: { type } };
    const { value: members } = await this.members(channel);
    return {
      ...named,
      audience: members?.includes(asker)
        ? { type, members }
        : { type, members: [asker], partial: true },
    };
  }

  /** What a public channel is for, as background for an answer there, or "". */
  async background(channel: string): Promise<string> {
    if (!channel.startsWith("C")) return "";
    return channelBackground(channel, (await this.info(channel)).value);
  }

  private info(channel: string) {
    return this.read(this.infos, channel, async () => {
      const got = await this.slack.call<{ channel?: SlackChannel }>(
        "conversations.info",
        { channel },
        AbortSignal.timeout(TIMEOUT_MS),
      );
      return got.channel;
    });
  }

  /** Everyone in a channel, or nothing when Slack will not say or they are too many to send. */
  private members(channel: string) {
    return this.read(this.lists, channel, async () => {
      const all: string[] = [];
      let cursor: string | undefined;
      do {
        const got = await this.slack.call<{
          members?: string[];
          response_metadata?: { next_cursor?: string };
        }>(
          "conversations.members",
          { channel, limit: 200, ...(cursor ? { cursor } : {}) },
          AbortSignal.timeout(TIMEOUT_MS),
        );
        all.push(...(got.members ?? []));
        cursor = got.response_metadata?.next_cursor || undefined;
      } while (cursor && all.length <= MAX_MEMBERS);
      const people = all.filter((u) => u !== this.opts.botUser);
      return cursor || people.length > MAX_MEMBERS ? undefined : people;
    });
  }

  private async read<T>(
    from: Map<string, Kept<T>>,
    channel: string,
    ask: () => Promise<T | undefined>,
  ): Promise<Kept<T>> {
    const known = from.get(channel);
    if (known && known.until > this.now()) return known;
    try {
      return this.keep(from, channel, await ask());
    } catch (e) {
      const code = e instanceof SlackError ? e.code : (e as Error).message;
      this.opts.log?.(`channel ${channel} was not described: ${code}`);
      return this.keep(from, channel, undefined, code);
    }
  }

  private keep<T>(
    into: Map<string, Kept<T>>,
    channel: string,
    value?: T,
    refused?: string,
  ): Kept<T> {
    if (into.size >= 4096) into.clear();
    const until = this.now() + (refused === "missing_scope" ? REFUSED_MS : FRESH_MS);
    const kept = { until, ...(value ? { value } : {}), ...(refused ? { refused } : {}) };
    into.set(channel, kept);
    return kept;
  }
}

interface Kept<T> {
  until: number;
  value?: T;
  /** Why Slack said nothing. */
  refused?: string;
}

/** The most members one message names. */
export const MAX_MEMBERS = 500;
const TIMEOUT_MS = 1_000;
/** How long an answer is taken as still true, and how long a missing scope is. */
const FRESH_MS = 60_000;
const REFUSED_MS = 10 * 60_000;

/**
 * Who can read a channel, by what Slack said of it: a public one the whole
 * workspace, any other its members. One shared with another company is its
 * members' too, whatever it is here. Undefined when Slack did not say.
 */
function audienceOf(id: string, c?: SlackChannel) {
  if (!c || c.id !== id || c.is_im) return undefined;
  if (c.is_mpim) return "mpim" as const;
  if (c.is_private || c.is_ext_shared) return "private_channel" as const;
  return c.is_channel === true && c.is_private === false ? ("public_channel" as const) : undefined;
}
