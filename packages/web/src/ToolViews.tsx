import { type Copy, defaultCopy, SubmittedReviewCard } from "@humagen/components";
import { reviewCall, SUBMIT_REVIEW, type Task, type Turn } from "@humagen/core";
import type { ReactNode } from "react";
import { StepGroup } from "./WorkSteps";

/**
 * A tool whose call is drawn as its own card in the thread, in place of a
 * step row. `claims` says whether this call is one the card can show; a call
 * it does not claim (a refused one, say) stays an ordinary step.
 */
export interface ToolView {
  claims: (task: Task) => boolean;
  render: (p: { task: Task; turn: Turn; copy: Copy }) => ReactNode;
}

/** The tools drawn as cards, keyed by tool name. */
export const toolViews: Readonly<Record<string, ToolView>> = {
  [SUBMIT_REVIEW]: {
    claims: (task) => reviewCall(task) !== undefined,
    render: ({ task, turn, copy }) => {
      const call = reviewCall(task);
      return call ? (
        <SubmittedReviewCard
          turnId={turn.id}
          review={call.review}
          pending={call.state === "pending"}
          copy={copy}
        />
      ) : null;
    },
  },
};

/** The card a call is drawn as, when its tool has one and claims it. */
export function toolView(task: Task): ToolView | undefined {
  const view = task.tool ? toolViews[task.tool] : undefined;
  return view?.claims(task) ? view : undefined;
}

/**
 * A run of steps: the ordinary ones grouped as `StepGroup` lines, and a call
 * whose tool has a card drawn as that card, in the order they came.
 */
export function ToolSteps({
  turn,
  tasks,
  copy = defaultCopy,
}: {
  turn: Turn;
  tasks: Task[];
  copy?: Copy;
}) {
  const parts: ReactNode[] = [];
  let run: Task[] = [];
  const flush = () => {
    if (run.length === 0) return;
    parts.push(<StepGroup key={run[0]?.id} turn={turn} tasks={run} copy={copy} />);
    run = [];
  };
  for (const task of tasks) {
    const view = toolView(task);
    if (!view) {
      run.push(task);
      continue;
    }
    flush();
    parts.push(
      <div key={task.id} className="min-w-0" data-tool-view={task.tool}>
        {view.render({ task, turn, copy })}
      </div>,
    );
  }
  flush();
  return <>{parts}</>;
}
