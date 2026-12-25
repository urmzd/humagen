import { useCallback, useEffect, useRef, useState } from "react";

/** A step of a guide: its name on its dot, and whether it is done as things are. */
export interface FlowStep<K extends string> {
  key: K;
  title: string;
  done: boolean;
}

/**
 * How a guide of one question a screen moves (DES-200), the same in Get Started
 * and in a project's setup. The address holds the screen, so the browser's Back
 * is the arrow's. Opened with no step, it is at the first not done. Continue
 * goes to the next not done, and a step done here moves on by itself, once what
 * was saved is read back.
 */
export function useSetupFlow<K extends string>({
  steps,
  reading,
  step,
  part,
  whenDone,
  after,
  within,
  stays = false,
  onOpen,
  onLeave,
  onEnd,
}: {
  steps: FlowStep<K>[];
  /** What the steps are worked out from is still being read. */
  reading: boolean;
  step?: K;
  /** A step's second screen. */
  part?: string;
  /** Where it opens with no step and every step done. Left out, at none: the guide's end. */
  whenDone?: K;
  /** The step Continue goes to, where it is not the next one not done. */
  after?: (next: K | undefined, left: K[]) => K | undefined;
  /** The screen a step's second screen came from, where that is not its first. */
  within?: (part: string) => string | undefined;
  /** A step done here waits for Continue: it may take more than one answer. */
  stays?: boolean;
  onOpen: (step: K | undefined, part: string | undefined, replace: boolean) => void;
  /** Leaves the guide with steps left. */
  onLeave: () => void;
  /** Nothing is left. */
  onEnd: () => void;
}) {
  const [here, setHere] = useState<{ step?: K; part?: string }>({ step, part });
  useEffect(() => setHere({ step, part }), [step, part]);
  const open = useCallback(
    (to?: K, screen?: string, replace = false) => {
      setHere({ step: to, part: screen });
      onOpen(to, screen, replace);
    },
    [onOpen],
  );

  const first = steps.find((s) => !s.done)?.key ?? whenDone;
  // Opened with no step, or one that is not this person's: the first not done, in its place.
  const now = steps.find((s) => s.key === here.step) ?? steps.find((s) => s.key === first);
  const at = now?.key;
  useEffect(() => {
    if (!reading && at && at !== here.step) open(at, undefined, true);
  }, [reading, at, here.step, open]);

  const advance = () => {
    const from = steps.findIndex((s) => s.key === at);
    const left = steps.filter((s) => !s.done && s.key !== at);
    const later = left.find((s) => steps.indexOf(s) > from)?.key;
    const next = after
      ? after(
          later,
          left.map((s) => s.key),
        )
      : later;
    if (next) open(next);
    else if (left.length) onLeave();
    else onEnd();
  };
  // A step done here moves on by itself; one opened again, done, waits for Continue.
  const was = useRef<{ key?: K; done?: boolean }>({});
  // biome-ignore lint/correctness/useExhaustiveDependencies: only when the step's own state changes
  useEffect(() => {
    if (reading) return;
    const before = was.current;
    was.current = { key: at, done: now?.done };
    if (!stays && now?.done && before.key === at && before.done === false) advance();
  }, [reading, at, now?.done]);

  const before = at && steps[steps.findIndex((s) => s.key === at) - 1]?.key;
  const back = here.part
    ? () => open(at, within?.(here.part ?? ""))
    : before
      ? () => open(before)
      : undefined;
  return { at, now, part: here.part, left: steps.some((s) => !s.done), open, advance, back };
}
