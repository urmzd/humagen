import type { ThreadPage } from "./api.ts";

// Send's session as its post answered, until its conversation opens on it (Chat.tsx, recents.ts).
export const STARTED_KEEP_MS = 10_000;
let kept: { page: ThreadPage; at: number } | undefined;

export function keepStarted(page: ThreadPage): void {
  kept = { page, at: Date.now() };
}

export function startedPage(id: string): ThreadPage | undefined {
  const k = kept;
  return k?.page.thread.id === id && Date.now() - k.at <= STARTED_KEEP_MS ? k.page : undefined;
}

export function forgetStarted(id?: string): void {
  if (id === undefined || kept?.page.thread.id === id) kept = undefined;
}
