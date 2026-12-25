import { api, type MemoryTreeRef, type Note } from "./api.ts";

// What happened to a memory, and whether it still reaches anyone. Read by the Memory window alone.

/** A memory past its expiry is sent to no one (pkg/memory). */
export const expired = (n: Note, now = Date.now()) =>
  !!n.expires_at && Date.parse(n.expires_at) <= now;

/** One thing that happened to a memory. */
export interface MemoryEvent {
  what: "added" | "proposed" | "approved" | "changed";
  at: string;
  /** Who, by the name the server gives. */
  by?: string;
  /** The words a change took away, and the ones it put in their place. */
  before?: string;
  after?: string;
}

/** What a memory says of itself, newest first: changed, approved, then how it began. */
export function eventsOf(n: Note): MemoryEvent[] {
  const events: MemoryEvent[] = [];
  if (n.edited_at) events.push({ what: "changed", at: n.edited_at });
  // A correction, or a memory a person adds, is its own review, recorded at the same moment.
  if (n.reviewed_at && n.reviewed_at !== n.edited_at && n.reviewed_at !== n.at)
    events.push({ what: "approved", at: n.reviewed_at });
  events.sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
  events.push({
    what: n.source === "consolidated" ? "proposed" : "added",
    at: n.at,
    ...(n.by_name && n.source === "person" ? { by: n.by_name } : {}),
  });
  return events;
}

/** A memory's words and the moments its file records: a header, then the text. */
export function readNoteFile(content: string): { head: Record<string, string>; text: string } {
  const parts = /^---\n([\s\S]*?)\n---\n?([\s\S]*)$/.exec(content);
  if (!parts) return { head: {}, text: content.trim() };
  const head: Record<string, string> = {};
  for (const line of (parts[1] ?? "").split("\n")) {
    const colon = line.indexOf(":");
    if (colon > 0) head[line.slice(0, colon).trim()] = line.slice(colon + 1).trim();
  }
  return { head, text: (parts[2] ?? "").trim() };
}

/** The most versions of one memory whose words are read. */
export const HISTORY_SHOWN = 10;

/**
 * What happened to a memory with the words of each change, read from the
 * versions its level keeps. How it began, and by whom, is what the memory
 * says of itself: a version names its writer by subject, which is not shown.
 */
export async function historyOf(tree: MemoryTreeRef, n: Note): Promise<MemoryEvent[]> {
  const file = `notes/${n.id}.md`;
  const versions = await api.memoryHistory(tree, 0, HISTORY_SHOWN, file);
  const kept = await Promise.all(
    versions
      .filter((v) => (v.entries?.length ?? 0) > 0)
      .map(async (v) => ({
        at: v.at ?? "",
        ...readNoteFile((await api.memoryFile(tree, file, v.version)).content),
      })),
  );
  const said = eventsOf(n);
  const events: MemoryEvent[] = [];
  kept.forEach((now, i) => {
    const was = kept[i + 1];
    if (was && was.text !== now.text)
      events.push({ what: "changed", at: now.at, before: was.text, after: now.text });
    else if (was && now.head.edited_at !== was.head.edited_at)
      events.push({ what: "changed", at: now.at });
    else if (
      now.head.reviewed_at &&
      now.head.reviewed_at !== (was ? was.head.reviewed_at : now.head.at)
    )
      events.push({ what: "approved", at: now.head.reviewed_at ?? now.at });
  });
  const began = said.at(-1);
  return began ? [...events, began] : events;
}
