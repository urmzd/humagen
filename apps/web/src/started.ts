import type { ThreadPage } from "./api.ts";

/*
 * The session Home's Send has just started, as the server answered the post:
 * its thread, the person's message and the run that answers it. Send keeps it
 * here before it opens the conversation, so the conversation draws it in its
 * first frame instead of reading it again (Chat.tsx), and the sidebar knows
 * the session is a root without reading it (recents.ts). The session's own
 * stream then brings it up to date (Room.tsx).
 *
 * What is kept is for the moment of arrival only: it is let go after
 * `STARTED_KEEP_MS`, so a conversation opened later reads afresh.
 */

/** How long a started session may still open its conversation without a read. */
export const STARTED_KEEP_MS = 10_000;

const started = new Map<string, { page: ThreadPage; at: number }>();

/** Keeps the session Send started, for the conversation it opens. */
export function keepStarted(page: ThreadPage): void {
  const now = Date.now();
  for (const [id, kept] of started) if (now - kept.at > STARTED_KEEP_MS) started.delete(id);
  started.set(page.thread.id, { page, at: now });
}

/** The session Send started with this id a moment ago, or undefined. */
export function startedPage(id: string): ThreadPage | undefined {
  const kept = started.get(id);
  if (!kept) return undefined;
  if (Date.now() - kept.at <= STARTED_KEEP_MS) return kept.page;
  started.delete(id);
  return undefined;
}

/** Forgets every started session: another workspace, or a test's own server. */
export function forgetStarted(): void {
  started.clear();
}
