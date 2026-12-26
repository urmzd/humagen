import type { Task, Turn } from "@humagen/core";
import type { FileProps } from "@humagen/primitives";
import { createContext, type ReactNode, useContext, useEffect, useState } from "react";

/**
 * The turn a web frame is drawing, when there is one. Primitives only get
 * contract props; this lets the web add detail the contract leaves out
 * (a task's sub-agent, a failure's HTTP status) without changing it.
 */
export const TurnMetaContext = createContext<Turn | null>(null);

export function useTurnMeta() {
  return useContext(TurnMetaContext);
}

/** One thing a turn draws that a reader might want to act on by itself. */
export interface TurnItem {
  /** The answer text, a tool call, or a step another agent did. */
  kind: "answer" | "task" | "subagent";
  turn: Turn;
  /** Set for "task" and "subagent". */
  task?: Task;
}

/**
 * A host's own controls for each item of a turn (a "Copy as" menu, a pin).
 * What it returns sits at the item's trailing edge: shown on hover and on
 * focus, and always reachable by keyboard.
 */
export type ItemActions = (item: TurnItem) => ReactNode;

export const ItemActionsContext = createContext<ItemActions | null>(null);

/**
 * A host's own controls for a row of actions, by the row's block id (such as
 * `failure:<turn>`), drawn after the row's buttons. A failed answer's alert
 * adds its Mark Done to the failure's row this way, so the failure is one place.
 */
export type ActionsExtra = (blockId: string) => ReactNode;

export const ActionsExtraContext = createContext<ActionsExtra | null>(null);

/**
 * How a host stops one item a turn draws while it runs: the agent itself, a
 * call to another agent, a step, or background work a step started. `what`
 * names it for the button. A stopped item is drawn calmly, never as a failure.
 */
export interface ItemStop {
  what: string;
  /** Absent once it is stopped or can no longer be stopped. */
  onStop?: () => void;
  /** Asked to stop; the record has not said it ended yet. */
  pending?: boolean;
  stopped?: boolean;
}

/** The words of an item's Stop, from the host's copy (this package has none of its own). */
export interface ItemStopWords {
  stop: string;
  stopping: string;
  stopped: string;
  stopLabel: (what: string) => string;
  stoppingLabel: (what: string) => string;
  stoppedLabel: (what: string) => string;
}

export interface ItemStops {
  /** The Stop for an item, or null where it has none. */
  of: (item: TurnItem) => ItemStop | null;
  words: ItemStopWords;
}

export const ItemStopsContext = createContext<ItemStops | null>(null);

/** Clock for countdowns. Stories pin it; apps leave it to the real time. */
export const NowContext = createContext<number | null>(null);

/** Current time, re-read every `everyMs`, or the pinned time from NowContext. */
export function useNow(everyMs = 30_000): number {
  const pinned = useContext(NowContext);
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (pinned !== null) return;
    const t = setInterval(() => setNow(Date.now()), everyMs);
    return () => clearInterval(t);
  }, [pinned, everyMs]);
  return pinned ?? now;
}

/** Opens a file preview. The web package supplies a docked panel; without one, Open is a link. */
export const ArtifactOpenContext = createContext<((file: FileProps) => void) | null>(null);

/**
 * How a host draws what a file looks like when nothing that came with it says,
 * such as a PDF or a sheet, whose first page or rows are in the file itself. It
 * returns nothing for one that cannot be drawn.
 */
export const FileLookContext = createContext<((file: FileProps) => ReactNode) | null>(null);

/** "42m left", "3h left", "2d left"; null once past. */
export function timeLeft(iso: string, now: number): { text: string; soon: boolean } | null {
  const ms = new Date(iso).getTime() - now;
  if (Number.isNaN(ms) || ms <= 0) return null;
  const m = Math.ceil(ms / 60_000);
  const text =
    m < 60
      ? `${m}m left`
      : m < 48 * 60
        ? `${Math.round(m / 60)}h left`
        : `${Math.round(m / 1440)}d left`;
  return { text, soon: m <= 60 };
}

/**
 * Lines a surrounding web frame already shows (e.g. the agent name and status
 * that `AgentMessage` puts in its header). Matching Context items and Text are
 * skipped; `block:<kind>` entries skip an Actions row or Feedback of that kind.
 */
export const SuppressContext = createContext<ReadonlySet<string>>(new Set());
