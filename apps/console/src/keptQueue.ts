import type { QueuedMessage } from "@humagen/core";
import { draft } from "./drafts.ts";

const waiting = (session: string) => `queue:${session}`;

/** The messages still waiting in a session when its page was last open in this tab. */
export function keptQueue(session: string): QueuedMessage[] {
  try {
    const saved: unknown = JSON.parse(draft(waiting(session)) || "[]");
    return Array.isArray(saved)
      ? saved.filter((m) => typeof m?.id === "string" && typeof m?.text === "string")
      : [];
  } catch {
    return [];
  }
}

/**
 * Keep a session's waiting messages for a reload of this tab, as its draft is
 * kept. A message with a file still in the browser is left out: its file may
 * not fit, and the message must not go without it. What was picked to share
 * from the reader's own activity is not kept either.
 */
export function keepQueue(session: string, pending: readonly QueuedMessage[]) {
  const kept = pending
    .filter((m) => !m.uploads?.some((f) => f.data))
    .map(({ activity: _, ...m }) => m);
  // Clear first, so messages that no longer fit never leave older ones behind.
  draft(waiting(session), "");
  if (kept.length) draft(waiting(session), JSON.stringify(kept));
}
