import { approvalTitle, defaultCopy } from "@humagen/components";
import { allTools, foldAll, type ResponseState, type ResponseTool, type Turn } from "@humagen/core";
import { ChevronRightIcon } from "@humagen/renderweb";
import { type OrbState, StoppableMark, turnRetryLabel } from "@humagen/web";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { type Run, turnOf } from "./adapter.ts";
import { type Answered, useRunAnswers, withAnswered } from "./answered.ts";
import type { ThreadAsk } from "./api.ts";
import { agentShown } from "./branding.ts";
import { useRunStops } from "./RunStop.tsx";
import { defaultTraceLoader, followTraces, readTrace, traceEvents } from "./responseSource.ts";
import { markSlot, Section } from "./SessionSections.tsx";
import { AgentMark, AgentTint } from "./ui.tsx";

const words = defaultCopy.conversation.activeRuns;
type Status = keyof typeof words.status;

interface ActiveRun {
  id: string;
  root: string;
  agent: string;
  task: string;
  status: Status;
  retryLabel?: string;
  question?: string;
  tool?: string;
}

const priority: Record<Status, number> = {
  approval: 0,
  input: 1,
  working: 2,
  queued: 3,
  waiting: 4,
};
/** How each is drawn: moving while it works, still while it waits. */
const orb: Record<Status, OrbState> = {
  approval: "waiting",
  input: "waiting",
  working: "calling",
  queued: "idle",
  waiting: "waiting",
};
const live = (run: Run) =>
  run.status === "running" || run.status === "accepted" || run.status === "parked";

function rootRow(
  run: Run,
  answered: Answered | undefined,
  asks?: ThreadAsk[],
  retryLabel?: string,
): ActiveRun {
  const interrupts = withAnswered(turnOf(run), answered?.recorded ?? []).interrupts;
  const approval = interrupts.find(
    (i) =>
      i.type === "approval" &&
      i.decision.kind === "pending" &&
      !asks?.some((ask) => ask.question === i.id && !ask.yours),
  );
  const question = interrupts.find(
    (i) =>
      i.type === "clarification" &&
      i.answer.kind === "pending" &&
      !asks?.some((ask) => ask.question === i.id && !ask.yours),
  );
  const status = approval
    ? "approval"
    : question
      ? "input"
      : run.status === "parked"
        ? "waiting"
        : run.status === "accepted"
          ? "queued"
          : "working";
  return {
    id: run.id,
    root: run.id,
    agent: run.agent,
    task:
      approval?.type === "approval"
        ? approvalTitle(approval)
        : question?.type === "clarification"
          ? question.question
          : run.text,
    status,
    retryLabel: status === "working" || status === "queued" ? retryLabel : undefined,
    question: approval?.id ?? question?.id,
  };
}

function ownWait(call: ResponseTool, status: "awaiting_approval" | "awaiting_input") {
  return call.content.find(
    (part): part is ResponseTool =>
      part.type === "tool" && part.kind !== "agent" && !part.hidden && part.status === status,
  );
}

function callRows(root: string, state: ResponseState): ActiveRun[] {
  return allTools(state).flatMap((call) => {
    if (call.hidden || call.kind !== "agent" || !call.agent || !call.runId) return [];
    if (
      call.status === "done" ||
      call.status === "error" ||
      call.status === "stopped" ||
      call.status === "denied"
    )
      return [];
    const approval = ownWait(call, "awaiting_approval");
    const input = ownWait(call, "awaiting_input");
    const status = approval
      ? "approval"
      : input
        ? "input"
        : call.status === "running"
          ? "working"
          : call.status === "queued"
            ? "queued"
            : "waiting";
    return [
      {
        id: call.runId,
        root,
        agent: call.agent,
        task:
          approval?.question?.prompt ||
          input?.question?.prompt ||
          call.title ||
          call.progress ||
          "",
        status,
        tool: approval?.id ?? input?.id,
      },
    ];
  });
}

/** What a row names in the conversation: its question, its call, or its turn. */
export function runTarget(row: ActiveRun): HTMLElement | null {
  // Its turn in the conversation, not one a pane beside it draws.
  const turn = document.querySelector<HTMLElement>(
    `[data-docked] [data-turn-id="${CSS.escape(row.root)}"]`,
  );
  if (!turn) return null;
  const call =
    row.root !== row.id
      ? turn.querySelector<HTMLElement>(`[data-call-run="${CSS.escape(row.id)}"]`)
      : undefined;
  const card = row.tool
    ? (call?.querySelector<HTMLElement>(`[data-run-question="${CSS.escape(row.tool)}"]`) ??
      call?.querySelector<HTMLElement>(`[data-tool="${CSS.escape(row.tool)}"]`))
    : row.question
      ? turn.querySelector<HTMLElement>(
          `[data-aui-block-id^="approval:${CSS.escape(row.question)}:r"], ` +
            `[data-aui-block-id="clarification:${CSS.escape(row.question)}"], ` +
            `[data-aui-block-id="batch:${CSS.escape(row.root)}:actions"]`,
        )
      : undefined;
  return (
    card?.closest<HTMLElement>("[data-aui-decision]") ??
    card?.querySelector<HTMLElement>("[data-aui-decision]") ??
    card?.closest<HTMLElement>("[data-inline-decision]") ??
    card ??
    call ??
    turn
  );
}

/** Goes to what a row names, clear of the composer, and gives it focus. */
export function revealRun(row: ActiveRun) {
  const target = runTarget(row);
  if (!target) return;
  const root = target.closest<HTMLElement>("[data-docked]");
  const log = target.closest<HTMLElement>('[role="log"]');
  const dock = root?.querySelector<HTMLElement>('[data-layer="composer-dock"]');
  if (log && dock) {
    // Leave room for Jump to latest, which can appear when this moves the log.
    const logTop = log.getBoundingClientRect().top;
    const visible = dock.getBoundingClientRect().top - logTop - 48;
    const box = target.getBoundingClientRect();
    const offset = Math.max(8, (visible - box.height) / 2);
    log.scrollTo({ top: log.scrollTop + box.top - logTop - offset, behavior: "auto" });
  } else {
    target.scrollIntoView?.({ block: "center" });
  }
  // The existing controls keep their tab order. The card itself takes programmatic focus.
  target.tabIndex = -1;
  target.focus({ preventScroll: true });
}

/** Each conversation owns the retry labels of the turns it actually draws. */
export function useActiveRunRetries() {
  const [retryLabels, setRetryLabels] = useState<ReadonlyMap<string, string>>(() => new Map());
  const reportRetry = useCallback((id: string, label: string | undefined) => {
    setRetryLabels((current) => {
      if (current.get(id) === label) return current;
      const next = new Map(current);
      if (label) next.set(id, label);
      else next.delete(id);
      return next;
    });
  }, []);
  return { retryLabels, reportRetry };
}

export type ReportRetry = ReturnType<typeof useActiveRunRetries>["reportRetry"];

/** Publish only a changed retry label, not every streamed transcript delta.
 * The transcript is already following the run; the list need not follow it again.
 * It is published before the page is painted, so the turn and its Active runs
 * row never show two different tries.
 */
export function useReportRetry(turn: Turn, report: ReportRetry) {
  const label = turnRetryLabel(turn, defaultCopy);
  const id = turn.id;
  useLayoutEffect(() => {
    if (!label) return;
    report(id, label);
    return () => report(id, undefined);
  }, [id, label, report]);
}

/** The agents of a conversation that have not finished, and how a Stop asked of one goes. */
export interface ActiveRunsState {
  rows: readonly ActiveRun[];
  stops: ReturnType<typeof useRunStops>;
  /** The Details button's count: all of them, those that wait on the reader, and whether any works. */
  progress: SessionProgress;
}

/** What the header's Details button says of a session. */
export interface SessionProgress {
  open: number;
  /** Of those, how many wait for the reader's approval or answer. */
  waiting?: number;
  working: boolean;
}

/**
 * Every agent of the conversation that has not finished: its answers, and the
 * agents they called. The page holds it once, for the count on Details and
 * the list in it (DES-097). It changes only when a row does, not with every
 * event of a run.
 */
export function useActiveRuns({
  runs,
  asks,
  retryLabels,
}: {
  runs: Run[];
  asks?: ReadonlyMap<string, ThreadAsk[]>;
  retryLabels?: ReadonlyMap<string, string>;
}): ActiveRunsState {
  const answers = useRunAnswers();
  const stops = useRunStops();
  const active = runs.filter(live);
  const key = active.map((run) => `${run.id}:${run.status}`).join("|");
  const [calls, setCalls] = useState<ReadonlyMap<string, readonly ActiveRun[]>>(() => new Map());
  const told = useRef("");
  // biome-ignore lint/correctness/useExhaustiveDependencies: only the run ids and states change which traces to follow.
  useEffect(() => {
    if (!active.length) return;
    let current = true;
    const read = () =>
      Promise.all(
        active.map(async (run) => {
          try {
            const trace = await readTrace(run);
            return [run.id, callRows(run.id, foldAll(traceEvents(trace)))] as const;
          } catch {
            return [run.id, []] as const;
          }
        }),
      ).then((rows) => {
        if (!current) return;
        const next = JSON.stringify(rows);
        if (next === told.current) return;
        told.current = next;
        setCalls(new Map<string, readonly ActiveRun[]>(rows));
      });
    void read();
    const thread = active[0]?.thread;
    const follow = defaultTraceLoader.follow;
    const stop = thread && follow ? followTraces(thread, () => true, read, follow) : undefined;
    return () => {
      current = false;
      stop?.();
    };
  }, [key]);

  const rows = new Map(
    active.map((run) => [
      run.id,
      rootRow(run, answers.get(run.id), asks?.get(run.id), retryLabels?.get(run.id)),
    ]),
  );
  for (const run of active)
    for (const call of calls.get(run.id) ?? []) if (!rows.has(call.id)) rows.set(call.id, call);
  const ordered = [...rows.values()].sort((a, b) => priority[a.status] - priority[b.status]);
  return {
    rows: ordered,
    stops,
    progress: {
      open: ordered.length,
      waiting: ordered.filter((row) => row.status === "approval" || row.status === "input").length,
      working: ordered.some((row) => row.status === "working" || row.status === "queued"),
    },
  };
}

/**
 * The agents at work in this conversation, first in its Details (DES-097).
 * A row goes to what it names: the question that waits, the call, or the
 * answer. Where the pane covers the conversation, `onLeave` closes it first.
 * With `canStop` the ring on an agent's mark stops that agent alone, as it
 * does in the conversation (DES-184), and the row reads Stopping until the
 * run ledger records the end (useRunStops).
 */
export function ActiveRuns({
  active: { rows, stops },
  canStop = false,
  onLeave,
}: {
  active: ActiveRunsState;
  canStop?: boolean;
  onLeave?: () => void;
}) {
  if (!rows.length) return null;
  const go = (row: ActiveRun) => {
    if (!onLeave || !window.matchMedia("(max-width: 1023px)").matches) return revealRun(row);
    // The pane is a modal there: nothing under it can be focused until it has closed.
    onLeave();
    setTimeout(() => revealRun(row), 0);
  };
  return (
    <Section label={words.label} testId="active-runs">
      {rows.map((row) => {
        const agent = agentShown(row.agent);
        const stopping = !!stops.state(row.id);
        const needsDecision = row.status === "approval" || row.status === "input";
        const status = stopping
          ? defaultCopy.dock.stopping
          : (row.retryLabel ?? words.status[row.status]);
        return (
          <li key={row.id} className="flex min-w-0 items-center gap-2 px-(--row-x)">
            <span className={markSlot}>
              <AgentTint name={row.agent} className="flex">
                <StoppableMark
                  small
                  agent={agent}
                  state={orb[row.status]}
                  stop={
                    canStop ? { pending: stopping, onStop: () => stops.stop(row.id) } : undefined
                  }
                >
                  <AgentMark name={row.agent} size={18} />
                </StoppableMark>
              </AgentTint>
            </span>
            <button
              type="button"
              aria-label={[agent, row.task, status].filter(Boolean).join(" ")}
              onClick={() => go(row)}
              className="group/row flex min-h-9 min-w-0 flex-1 items-center gap-2 rounded-aui text-left text-aui-sm hover:bg-aui-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-accent pointer-coarse:min-h-11"
            >
              <span className="max-w-[45%] shrink-0 truncate text-aui-fg">{agent}</span>
              <span className="min-w-0 flex-1 truncate text-aui-muted text-aui-xs" title={row.task}>
                {row.task}
              </span>
              <span
                className={`shrink-0 whitespace-nowrap text-aui-xs ${needsDecision && !stopping ? "text-aui-warn" : "text-aui-muted"}`}
              >
                {status}
              </span>
              <ChevronRightIcon aria-hidden size={12} className="shrink-0 text-aui-muted" />
            </button>
          </li>
        );
      })}
      {stops.problem && (
        <li>
          <p role="alert" className="px-(--row-x) pb-1 text-aui-bad text-aui-xs">
            {stops.problem}
          </p>
        </li>
      )}
    </Section>
  );
}
