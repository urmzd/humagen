import type { Arrival } from "@humagen/web";
import { type ActiveRunsState, revealRun, runTarget } from "./ActiveRuns.tsx";
import type { ThreadTurn } from "./api.ts";
import { agentShown } from "./branding.ts";
import { PersonMark } from "./PersonMark.tsx";
import { AgentMark } from "./ui.tsx";

const MARK = 16;

const agentMark = (name: string) => <AgentMark name={name} size={MARK} />;
const personMark = (name: string) => <PersonMark name={name} size={MARK} />;

/**
 * A session's turns as what may be new in them (useArrivals). A session has
 * one coordinator, the agents it calls and several people, all at once, so:
 *
 * - An answer is new when it ends, not as it is written, and is its own
 *   agent's. What an agent it called said is inside that answer, not news of
 *   its own.
 * - A question is new when it waits on the reader, and is the agent's who
 *   asks, though a call deep in another agent's answer holds it.
 * - The reader's own message, an answer a person stopped and a quiet event
 *   are never new.
 */
export function arrivalsOf({
  turns,
  hidden,
  mine,
  waiting,
}: {
  turns: readonly ThreadTurn[];
  /** Runs drawn as another run: a failed answer someone asked again. */
  hidden: ReadonlySet<string>;
  mine: (by: string) => boolean;
  /** The session's agents that have not finished. */
  waiting: ActiveRunsState["rows"];
}): Arrival[] {
  return turns.flatMap((t): Arrival[] => {
    if (t.message) {
      const m = t.message;
      const from = m.from_session?.agent;
      const by = from ? agentShown(from) : m.name || m.by;
      const quiet = !!m.handoff || !!m.who_answers || !!m.command || (!from && mine(m.by));
      if (quiet) return [{ id: m.id, by }];
      const mark = from ? agentMark(from) : personMark(by);
      return [{ id: m.id, by, mark, state: "said", kind: "said" }];
    }
    if (!t.run || hidden.has(t.run.id)) return [];
    const run = t.run;
    const asks = waiting.find(
      (row) => row.root === run.id && (row.status === "approval" || row.status === "input"),
    );
    if (asks)
      return [
        {
          id: run.id,
          by: agentShown(asks.agent),
          mark: agentMark(asks.agent),
          state: `needs:${asks.id}:${asks.question ?? asks.tool ?? ""}`,
          kind: "needs",
          target: () => runTarget(asks),
          reveal: () => revealRun(asks),
        },
      ];
    const answer = {
      id: run.id,
      by: agentShown(run.agent),
      mark: agentMark(run.agent),
    };
    if (run.status === "completed") return [{ ...answer, state: "said", kind: "said" }];
    if (run.status === "failed") return [{ ...answer, state: "failed", kind: "failed" }];
    return [answer];
  });
}
