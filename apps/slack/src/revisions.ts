/**
 * What a person does to a message after posting it: delete it, or edit it.
 *
 * Slack tells both as `message` events with a subtype. A deleted message is
 * `message_deleted`, except one others replied to: Slack keeps its place as
 * a tombstone, which arrives as `message_changed`. An edit is
 * `message_changed` too, and so is a link that unfurled, a reply count that
 * moved or this app's own `chat.update`, so only a change of what a person
 * wrote is an edit.
 */
export interface SlackChange {
  type: string;
  subtype?: string;
  channel?: string;
  channel_type?: string;
  /** On `message_deleted`: the message that went. */
  deleted_ts?: string;
  message?: ChangedMessage;
  previous_message?: ChangedMessage;
}

export interface ChangedMessage {
  subtype?: string;
  user?: string;
  user_team?: string;
  team?: string;
  bot_id?: string;
  text?: string;
  ts?: string;
  thread_ts?: string;
  files?: { id: string }[];
  edited?: { user?: string; ts?: string };
}

/** A person's message that is gone from Slack. */
export interface Deleted {
  kind: "deleted";
  channel: string;
  ts: string;
  /** The thread it was in, which is itself when it began one. */
  threadTs: string;
}

/** A person's message that says something else now. */
export interface Edited {
  kind: "edited";
  channel: string;
  ts: string;
  threadTs: string;
  user: string;
  team?: string;
  /** What it says now, and what it said before, as Slack has them. */
  text: string;
  was: string;
  /** When it was edited, which names the edit. */
  editedTs: string;
  files: boolean;
  /** Posted in a direct message, where nobody needs mentioning. */
  direct: boolean;
}

/** Subtypes of a message a person wrote. */
const WRITTEN = new Set(["file_share", "thread_broadcast"]);
const TOMBSTONE = "tombstone";

/** What a Slack event did to a person's message, or null when it did nothing to one. */
export function changeOf(event: SlackChange, botUser: string): Deleted | Edited | null {
  if (event.type !== "message" || !event.channel) return null;
  const { channel, message: now, previous_message: was } = event;
  const byApp = (m?: ChangedMessage) => Boolean(m?.bot_id) || m?.user === botUser;
  if (event.subtype === "message_deleted") {
    const ts = event.deleted_ts ?? was?.ts;
    // The tombstone goes with the last reply under it: its message went before.
    if (!ts || byApp(was) || was?.subtype === TOMBSTONE) return null;
    return { kind: "deleted", channel, ts, threadTs: was?.thread_ts ?? ts };
  }
  if (event.subtype !== "message_changed" || !now?.ts) return null;
  const threadTs = now.thread_ts ?? was?.thread_ts ?? now.ts;
  if (now.subtype === TOMBSTONE) {
    if (byApp(was) || was?.subtype === TOMBSTONE) return null;
    return { kind: "deleted", channel, ts: now.ts, threadTs };
  }
  const editedTs = now.edited?.ts;
  if (
    !now.user ||
    byApp(now) ||
    (now.subtype && !WRITTEN.has(now.subtype)) ||
    !editedTs ||
    editedTs === was?.edited?.ts ||
    (now.text ?? "") === (was?.text ?? "")
  )
    return null;
  const team = now.user_team ?? now.team;
  return {
    kind: "edited",
    channel,
    ts: now.ts,
    threadTs,
    user: now.user,
    ...(team ? { team } : {}),
    text: now.text ?? "",
    was: was?.text ?? "",
    editedTs,
    files: Boolean(now.files?.length),
    direct: event.channel_type === "im" || channel.startsWith("D"),
  };
}

/**
 * What this app posted for one message, so that when the message goes, its
 * answer goes with it. Kept from the turn's first message on, on the server,
 * so an answer is found whichever process posted it.
 */
export interface Reply {
  /** The turn: its Slack event's key. */
  key: string;
  channel: string;
  threadTs: string;
  /** The message it answers. */
  ts: string;
  /** What Humagen keeps the question under, when it is not `ts` (a reaction). */
  keptTs?: string;
  run?: string;
  /** Every message posted for it, in order. */
  messages: string[];
}

export interface Replies {
  get(key: string): Reply | undefined;
  set(reply: Reply): void;
  remove(key: string): void;
  list(): Reply[];
}

/** How many answers are remembered. The one to the oldest message is forgotten first. */
export const REPLIES_KEPT = 800;

/** The answers this app posted, in whatever keeps them by key, a bounded number of them. */
export function repliesIn(
  kept: {
    get(key: string): Reply | undefined;
    set(key: string, value: Reply): void;
    delete(key: string): unknown;
    values(): Iterable<Reply>;
  },
  max = REPLIES_KEPT,
): Replies {
  return {
    get: (key) => kept.get(key),
    set(reply) {
      kept.set(reply.key, reply);
      const all = [...kept.values()];
      if (all.length <= max) return;
      const oldest = all.reduce((a, b) => (Number(b.ts) < Number(a.ts) ? b : a));
      kept.delete(oldest.key);
    },
    remove: (key) => void kept.delete(key),
    list: () => [...kept.values()],
  };
}

export const memoryReplies = (): Replies => repliesIn(new Map<string, Reply>());

export const readReply = (v: unknown): Reply | null => {
  const r = v as Partial<Reply> | null;
  if (
    typeof r?.key !== "string" ||
    typeof r.channel !== "string" ||
    typeof r.threadTs !== "string" ||
    typeof r.ts !== "string"
  )
    return null;
  return {
    key: r.key,
    channel: r.channel,
    threadTs: r.threadTs,
    ts: r.ts,
    ...(typeof r.keptTs === "string" ? { keptTs: r.keptTs } : {}),
    ...(typeof r.run === "string" ? { run: r.run } : {}),
    messages: Array.isArray(r.messages) ? r.messages.filter((m) => typeof m === "string") : [],
  };
};
