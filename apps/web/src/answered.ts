import { type Interrupt, reduce, type Turn } from "@humagen/core";
import { useSyncExternalStore } from "react";

/**
 * Calls a person answered from a batch, as the platform recorded them, by
 * run. A run parked on several calls tells its stream of every answer only
 * when the last one is in, so until then each card is drawn from here: it
 * shows who answered, as a single answer's card does once its run resumes.
 */
const answered = new Map<string, readonly Interrupt[]>();
const listeners = new Set<() => void>();
const none: readonly Interrupt[] = [];

/** Keep what a batch recorded for a run's calls. */
export function noteAnswered(run: string, interrupts: readonly Interrupt[]): void {
  if (interrupts.length === 0) return;
  const ids = new Set(interrupts.map((i) => i.id));
  answered.set(run, [...(answered.get(run) ?? none).filter((i) => !ids.has(i.id)), ...interrupts]);
  for (const l of listeners) l();
}

const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => listeners.delete(l);
};

/** What a batch recorded for a run's calls. */
export function useAnswered(run: string | undefined): readonly Interrupt[] {
  return useSyncExternalStore(subscribe, () => (run ? (answered.get(run) ?? none) : none));
}

/** A turn with the calls a batch recorded drawn as recorded, where its stream still shows them waiting. */
export function withAnswered(turn: Turn, recorded: readonly Interrupt[]): Turn {
  let out = turn;
  for (const r of recorded) {
    const shown = out.interrupts.find((i) => i.id === r.id);
    const waiting =
      shown?.type === "approval" &&
      (shown.decision.kind === "pending" || shown.decision.kind === "asked");
    if (waiting) out = reduce(out, { type: "interrupt.resolved", interrupt: r });
  }
  return out;
}
