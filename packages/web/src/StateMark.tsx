import {
  AlertOctagonIcon,
  AlertTriangleIcon,
  ArrowDownIcon,
  BanIcon,
  CheckCircleIcon,
  ClockIcon,
  HandIcon,
} from "@humagen/renderweb";
import { cn } from "@humagen/renderweb/lib/utils";
import type { ComponentType } from "react";

/** Every state a row, a card or a table says. */
export type MarkState =
  | "needs-you"
  | "waiting"
  | "working"
  | "failed"
  | "urgent"
  | "done"
  | "stopped"
  | "low";

type Glyph = ComponentType<{ size?: number; className?: string }>;

/**
 * One shape for each state, never shared by two, so a state is told by its
 * shape before its color. Color is kept for what wants a person: red for
 * trouble, amber for a request. The rest is quiet.
 */
const LOOK: Record<MarkState, { icon?: Glyph; tone: string; word: string }> = {
  "needs-you": { icon: HandIcon, tone: "text-aui-warn", word: "Needs you" },
  waiting: { icon: ClockIcon, tone: "text-aui-muted", word: "Waiting" },
  // The ring turns only here: only work under way moves.
  working: { tone: "text-aui-muted", word: "Working" },
  failed: { icon: AlertOctagonIcon, tone: "text-aui-bad", word: "Failed" },
  urgent: { icon: AlertTriangleIcon, tone: "text-aui-bad", word: "Urgent" },
  done: { icon: CheckCircleIcon, tone: "text-aui-muted", word: "Done" },
  stopped: { icon: BanIcon, tone: "text-aui-muted", word: "Stopped" },
  low: { icon: ArrowDownIcon, tone: "text-aui-muted", word: "Low" },
};

export const stateWord = (state: MarkState): string => LOOK[state].word;

/**
 * A state as a small shape and one plain word, with no box around it
 * (DES-176). Someone who has never seen the product reads the word; someone
 * who has scans the shapes. `word` replaces the word where the place has a
 * closer one, and is never left out: no state is told by an icon alone.
 */
export function StateMark({
  state,
  word,
  title,
  className,
  hidden,
}: {
  state: MarkState;
  word?: string;
  /** The reason, where there is one. */
  title?: string;
  className?: string;
  /** Said to a screen reader some other way. */
  hidden?: boolean;
}) {
  const { icon: Icon, tone, word: own } = LOOK[state];
  return (
    <span
      data-state={state}
      title={title}
      aria-hidden={hidden || undefined}
      className={cn(
        "inline-flex shrink-0 items-center gap-1 whitespace-nowrap font-medium text-aui-xs",
        tone,
        className,
      )}
    >
      {/* A state that changed fades in; what waits on a person never moves. */}
      <span
        key={state}
        className={cn(
          "inline-flex min-w-0 items-center gap-1",
          state !== "needs-you" && state !== "waiting" && "aui-state-in",
        )}
      >
        {Icon ? (
          <Icon size={14} className="shrink-0" aria-hidden />
        ) : (
          <span aria-hidden className="aui-work-ring size-3 shrink-0" />
        )}
        {word ?? own}
      </span>
    </span>
  );
}
