import { defaultCopy } from "@humagen/components";
import { ForkIcon } from "@humagen/renderweb";
import type { MoreChoice } from "@humagen/web";
import type { ReactNode } from "react";
import { useMyWork } from "./myWork.tsx";

const words = defaultCopy.sideThread;

/**
 * A side thread from one turn: a person's own session with the agent, which
 * goes on from there. It is offered in the message's menu and under the name
 * of the agent it is with. Once the reader has one, the message says so, and
 * that opens it. Nothing is offered where none may be opened.
 */
export function useSideThread(
  turn: string | undefined,
  /** Whose answer the turn is. The side thread is with the session's agent, or the agent whose own session it is. */
  agent?: { name: string; own: boolean },
): { choices: MoreChoice[]; withAgent: MoreChoice[]; mark: ReactNode } {
  const { open, threads, agent: here } = useMyWork();
  if (!open || !turn) return { choices: [], withAgent: [], mark: null };
  const has = threads.some((t) => t.through === turn);
  const choice: MoreChoice = {
    label: has ? words.reopen : words.open,
    icon: <ForkIcon size={16} />,
    onSelect: () => open(turn),
  };
  return {
    choices: [choice],
    withAgent: agent && (agent.own || agent.name === here) ? [choice] : [],
    mark: has && (
      <button
        type="button"
        data-side-thread="open"
        className="mx-0.5 inline-flex h-7 items-center gap-1 rounded-full bg-aui-hover px-2 text-aui-muted text-aui-xs hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:h-8"
        aria-label={words.reopen}
        onClick={() => open(turn)}
      >
        <ForkIcon size={12} aria-hidden />
        <span>{words.yours}</span>
      </button>
    ),
  };
}
