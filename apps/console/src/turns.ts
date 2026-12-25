import type { ThreadMessage, ThreadPage, ThreadTurn } from "./api.ts";

/**
 * The most pages of a conversation read to walk it from its start: 50 pages of
 * the server's 200 turns.
 */
export const MAX_PAGES = 50;

/** What a turn is, whichever read it came in: a message's id, a run's or an announcement's. */
const keyOf = (t: ThreadTurn) =>
  t.message
    ? `m:${t.message.id}`
    : t.announcement
      ? `a:${t.announcement.id}`
      : `r:${t.run?.id ?? ""}`;

/**
 * Turns read at different times, as one list, oldest first. A turn is only
 * ever added after every turn before it, so what `older` holds that `newer`
 * does not comes before all of `newer`. A turn in both is `newer`'s, which was
 * read later. What answered a message its author deleted is shown to nobody,
 * so an answer read before the deletion is let go.
 */
export function mergeTurns(older: ThreadTurn[], newer: ThreadTurn[]): ThreadTurn[] {
  const seen = new Set(newer.map(keyOf));
  const turns = [...older.filter((t) => !seen.has(keyOf(t))), ...newer];
  const deleted = new Set(turns.flatMap((t) => (t.message?.deleted_at ? [t.message.id] : [])));
  return deleted.size > 0 ? turns.filter((t) => !deleted.has(t.run?.message ?? "")) : turns;
}

/**
 * A conversation from its start: its newest page, then each page before it
 * until there are none, or until MAX_PAGES have been read. The page returned
 * holds every turn read, oldest first, and `next` is where reading stopped,
 * null when it reached the start.
 */
export async function readFromStart(
  read: (before?: string) => Promise<ThreadPage>,
): Promise<ThreadPage> {
  const first = await read();
  let turns = first.turns;
  let next = first.next;
  for (let n = 1; next && n < MAX_PAGES; n++) {
    const page = await read(next);
    turns = mergeTurns(page.turns, turns);
    next = page.next;
  }
  return { ...first, turns, next };
}

/**
 * The messages answers must name, by run: an agent that works for several
 * people at once ends its answers in any order, so one may land under
 * somebody else's message, or after another answer. An answer right after its
 * own message, or after other answers to it, names nothing.
 */
export function repliesOutOfPlace(turns: ThreadTurn[]): Map<string, ThreadMessage> {
  const messages = new Map<string, ThreadMessage>();
  const out = new Map<string, ThreadMessage>();
  // The message the words above are about, as someone reading down takes it.
  let about: string | undefined;
  for (const { message, run } of turns) {
    if (message) {
      messages.set(message.id, message);
      about = message.id;
      continue;
    }
    if (!run?.message) continue;
    const asked = messages.get(run.message);
    if (asked && about !== run.message) out.set(run.id, asked);
    about = run.message;
  }
  return out;
}

/** Two messages within a minute of each other read as one time, so the second need not say it. */
export function saidTogether(first: string | undefined, second: string): boolean {
  return !!first && Math.abs(Date.parse(second) - Date.parse(first)) < 60_000;
}
