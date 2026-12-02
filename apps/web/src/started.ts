import type { ThreadPage } from "./api.ts";

/*
 * The session Home's Send just started, as the post answered: its
 * conversation draws it (Chat.tsx) and the sidebar knows its root
 * (recents.ts) with no read. Kept for a moment, until used.
 */

export const STARTED_KEEP_MS = 10_000;

const started = new Map<string, { page: ThreadPage; at: number }>();

export function keepStarted(page: ThreadPage): void {
  const now = Date.now();
  for (const [id, kept] of started) if (now - kept.at > STARTED_KEEP_MS) started.delete(id);
  started.set(page.thread.id, { page, at: now });
}

/** The session Send started with this id a moment ago, or undefined. */
export function startedPage(id: string): ThreadPage | undefined {
  const kept = started.get(id);
  return kept && Date.now() - kept.at <= STARTED_KEEP_MS ? kept.page : undefined;
}

export function forgetStarted(id?: string): void {
  if (id === undefined) started.clear();
  else started.delete(id);
}
