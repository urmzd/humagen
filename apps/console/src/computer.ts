import type { Computer } from "../../../packages/client/src/generated/types.ts";
import { AGENT_STEP } from "./route.ts";

export type Connection = "desktop" | "browser" | "terminal" | "ssh";

export const computerPath = (thread: string) =>
  `/api/v1/sessions/${encodeURIComponent(thread)}/computers`;

/** Names the computer the reader has by opening the session, whichever it is by now. */
export const MINE = "mine";
/** The tab that says what is in a computer. The others are connections. */
export const FILES = "files";
// The reader's side threads are tabs beside their computer. `side:<session>`
// is an open one, and `side:new:<turn>` one not started yet, at that turn.
const SIDE = "side:";
const DRAFT = "new:";

/** The address of a side thread's tab: an open one's session, or a draft's turn. */
export const sideSelection = (to: { session: string } | { turn: string }) =>
  SIDE + ("session" in to ? to.session : DRAFT + to.turn);

// Only the opaque computer and window IDs belong in a link. The server
// resolves the session's owner before any connection is made.
export function computerSelection(selection?: string): {
  id?: string;
  tab?: string;
  step?: string;
  /** An open side thread, by its session. */
  side?: string;
  /** A side thread not started yet, by the turn it goes on from. */
  draft?: string;
} {
  // The agent's browser is no computer of the reader's: its steps have a mark of their own.
  if (selection?.startsWith(AGENT_STEP)) return { step: selection.slice(AGENT_STEP.length) };
  if (selection?.startsWith(SIDE + DRAFT))
    return { draft: selection.slice(SIDE.length + DRAFT.length) };
  if (selection?.startsWith(SIDE)) return { side: selection.slice(SIDE.length) };
  const [id, tab] = selection?.split(".") ?? [];
  return { id, tab: tab && (tab === FILES || validTab(tab)) ? tab : undefined };
}

export function validTab(tab: string) {
  return /^(desktop|ssh|(?:browser|terminal)[1-8])$/.test(tab);
}

export function connection(tab: string): Connection {
  return tab.replace(/\d$/, "") as Connection;
}

export function nextTab(kind: Connection, tabs: string[]): string | undefined {
  if (kind === "desktop" || kind === "ssh") return kind;
  for (let i = 1; i <= 8; i++) {
    const tab = kind + i;
    if (!tabs.includes(tab)) return tab;
  }
}

export function connectAddress(thread: string, computer: string, tab: string) {
  const url = new URL(
    `${computerPath(thread)}/${encodeURIComponent(computer)}/connect`,
    location.origin,
  );
  url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
  url.searchParams.set("kind", connection(tab));
  url.searchParams.set("tab", tab);
  return url.href;
}

// This command will be pasted into a shell. Accept only opaque identifiers
// and a public host key. A copied command never contains an access token.
export function sshCommand(thread: string, computer: Computer) {
  const key = /^ssh-ed25519 ([A-Za-z0-9+/]+={0,2})$/.exec(computer.sshHostKey.trim())?.[1];
  const safe = /^[A-Za-z0-9_-]+$/;
  if (key && safe.test(thread) && safe.test(computer.id)) {
    return `humagen-ssh ${thread} ${computer.id} ${key}`;
  }
}
