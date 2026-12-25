/*
 * What is new in a conversation that several agents and people write in at
 * once, and where its reader has not been. An answer can end anywhere in the
 * list, above the reader as well as below, so "the list grew at its end"
 * (latestState.ts) is not enough. No DOM: useArrivals measures and reports.
 */

/** One turn of the conversation, in the order the list draws them. */
export interface ArrivalFacts {
  /** The turn's `data-turn-id`. */
  id: string;
  /**
   * Changes when the turn holds something new to read: its words were said,
   * it failed, it asks the reader something. Absent while there is nothing,
   * as for an answer still being written and for the reader's own message.
   */
  state?: string;
  /** What is new: words, a failure, or a question only the reader can answer. */
  kind?: "said" | "failed" | "needs";
  /** Whose it is, as the conversation names them. */
  by: string;
}

/** What each turn held when its reader last had it on view. */
export type Seen = ReadonlyMap<string, string>;

/**
 * What to hold as seen as the list changes. The first turns given are the
 * page as it opened. Turns that come in ahead of the ones known are history a
 * reader asked for, not news.
 */
export function learn(
  seen: Seen | undefined,
  known: ReadonlySet<string>,
  turns: readonly ArrivalFacts[],
): Seen {
  const next = new Map(seen);
  const first = seen ? turns.findIndex((t) => known.has(t.id)) : turns.length;
  for (const t of turns.slice(0, Math.max(first, 0))) if (t.state) next.set(t.id, t.state);
  return next;
}

/** The turns that hold something their reader has not had on view, as drawn. */
export function unseen<T extends ArrivalFacts>(turns: readonly T[], seen: Seen): T[] {
  return turns.filter((t) => t.state !== undefined && seen.get(t.id) !== t.state);
}

/**
 * Where the control goes: to a question that waits on the reader before
 * anything else, since an agent is held up by it, then to the first new turn.
 */
export function nextOf<T extends ArrivalFacts>(fresh: readonly T[]): T | undefined {
  return fresh.find((t) => t.kind === "needs") ?? fresh[0];
}

/** Where the "New" line is drawn, and whose words it says are new. */
export interface NewLine {
  id: string;
  /** Set when only that one turn is new, or what follows it is not all new. */
  by?: string;
}

/**
 * The line over a new turn. "New messages" promises that everything under it
 * is new. Where an earlier agent ends among answers already read that is not
 * so, and the line names whose answer it is over instead.
 */
export function lineOver(
  turns: readonly ArrivalFacts[],
  at: string,
  fresh: ReadonlySet<string>,
): NewLine | undefined {
  const from = turns.findIndex((t) => t.id === at);
  if (from < 0) return undefined;
  const under = turns.slice(from).filter((t) => t.state !== undefined);
  const all = under.length > 1 && under.every((t) => fresh.has(t.id));
  return all ? { id: at } : { id: at, by: turns[from]?.by };
}
