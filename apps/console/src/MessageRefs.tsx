import { defaultCopy } from "@humagen/components";
import {
  allTools,
  isAwaiting,
  type ResponseBlock,
  type ResponseState,
  type Task,
} from "@humagen/core";
import { CallThreadContext, InlineCallContext } from "@humagen/web";
import { type ReactNode, useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Run } from "./adapter.ts";
import { agentShown } from "./branding.ts";
import {
  AgentCallLane,
  CallDetail,
  LaneInMessage,
  LaneSession,
  responseChips,
  summaryOf,
  useResponse,
} from "./ResponseActivity.tsx";
import { Chips } from "./refChips.tsx";
import { type TraceLoader, traceSource } from "./responseSource.ts";
import type { Chip, Reference } from "./trace.ts";
import { AgentMark } from "./ui.tsx";

export { Chips, inApp, OriginMark } from "./refChips.tsx";

const words = defaultCopy.trace;
const ENDED = new Set(["completed", "failed", "stopped"]);

/** Seen: in view once (IntersectionObserver), or at once when `eager`. */
function useSeen(eager = false) {
  const at = useRef<HTMLDivElement>(null);
  const [seen, setSeen] = useState(eager);
  useEffect(() => {
    if (seen || !at.current || typeof IntersectionObserver === "undefined") return;
    const watch = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting)) {
        setSeen(true);
        watch.disconnect();
      }
    });
    watch.observe(at.current);
    return () => watch.disconnect();
  }, [seen]);
  return { at, seen };
}

/** An ended run's response, folded from its source once it is seen. */
function useRunResponse(run: Run, seen: boolean, loader?: TraceLoader) {
  const ended = ENDED.has(run.status);
  // A run's response changes only when its status does, so the source is keyed by them.
  // biome-ignore lint/correctness/useExhaustiveDependencies: keyed by the run's id and status, not its object.
  const source = useMemo(
    () => (seen && ended ? traceSource(run, loader) : undefined),
    [seen, ended, run.id, run.status, loader],
  );
  return useResponse(source);
}

/** The call in a response that a turn's step is: by the run it started, or by its own id. */
export function callIn(state: ResponseState, task: Task) {
  const run = task.subagent?.runId;
  return allTools(state).find(
    (t) =>
      t.kind === "agent" &&
      !t.hidden &&
      ((run !== undefined && t.runId === run) || t.id === task.id),
  );
}

// A sibling's latest status can clear the parent's attention flag while a
// different step still needs an answer. Check the visible branch itself.
function needsAttention(blocks: ResponseBlock[]): boolean {
  return blocks.some(
    (b) =>
      b?.type === "tool" &&
      !b.hidden &&
      (isAwaiting(b.status) ||
        b.status === "error" ||
        b.status === "denied" ||
        needsAttention(b.content)),
  );
}

/** Leave pending decisions, failures and handoffs in the full conversation. */
export function inlineCallsOf(state: ResponseState, messageId?: string) {
  return (task: Task) => {
    const tool = callIn(state, task);
    if (
      !tool ||
      tool.attention ||
      needsAttention(tool.content) ||
      tool.input.background ||
      (tool.status !== "running" && tool.status !== "done")
    )
      return null;
    return (
      <LaneInMessage.Provider value={true}>
        <CallDetail tool={tool} messageId={messageId} />
      </LaneInMessage.Provider>
    );
  };
}

/** A response's calls as threads, for a message to draw where each call happened. */
export function callThreadsOf(state: ResponseState, messageId?: string) {
  return (task: Task): ReactNode => {
    const tool = callIn(state, task);
    return tool ? (
      <LaneInMessage.Provider value={true}>
        <AgentCallLane tool={tool} messageId={messageId} />
      </LaneInMessage.Provider>
    ) : null;
  };
}

/**
 * Around an answer: each agent it called gets its own thread in the answer,
 * where the call happened. A run is several threads, the answering agent's
 * and each agent's it called; the message shows them as one, in order. The
 * run's activity is read only for an answer that called someone, and until
 * it is read each call is one line.
 */
export function CallThreads({
  run,
  calls,
  loader,
  children,
}: {
  run: Run;
  /** Whether the answer called another agent: without one, nothing is read. */
  calls: boolean;
  loader?: TraceLoader;
  children: ReactNode;
}) {
  // biome-ignore lint/correctness/useExhaustiveDependencies: keyed by the run's id and status, not its object.
  const source = useMemo(
    () => (calls ? traceSource(run, loader) : undefined),
    [calls, run.id, run.status, loader],
  );
  const { state, version } = useResponse(source);
  // biome-ignore lint/correctness/useExhaustiveDependencies: the state is one object, changed in place; version says when.
  const thread = useCallback(callThreadsOf(state, run.message), [state, version, run.message]);
  return (
    <LaneSession.Provider value={run.thread}>
      <CallThreadContext.Provider value={calls ? thread : null}>
        <InlineCallContext.Provider value={calls ? inlineCallsOf(state, run.message) : null}>
          {children}
        </InlineCallContext.Provider>
      </CallThreadContext.Provider>
    </LaneSession.Provider>
  );
}

/**
 * Under an answer: its references as quiet chips. What the answer did is in
 * the answer itself, each step and each called agent where it happened, so
 * nothing here opens it a second time.
 */
export function AnswerRefs({
  run,
  eager,
  loader,
}: {
  run: Run;
  eager?: boolean;
  loader?: TraceLoader;
}) {
  const { at, seen } = useSeen(eager);
  const { state, ended } = useRunResponse(run, seen, loader);
  const chips: Chip[] = ended
    ? responseChips(state)
    : (run.citations ?? []).map((c) => ({ kind: "source", label: c.title, url: c.url }));
  return (
    <div ref={at} className="flex flex-col gap-1" data-testid="answer-refs">
      <Chips chips={chips} />
    </div>
  );
}

/** Under the root message: where it came from, linked. */
export function OriginRef({ origin }: { origin?: Reference }) {
  if (
    !origin ||
    (origin.kind !== "slack" && origin.kind !== "github" && origin.kind !== "schedule")
  )
    return null;
  return (
    <Chips chips={[{ kind: "origin", label: origin.label, url: origin.url }]} origin={origin} />
  );
}

/** One answer in Details: how it worked, what it cost, on which model, whom it brought in, and its references. */
function ReferenceRow({
  run,
  origin,
  loader,
}: {
  run: Run;
  origin?: Reference;
  loader?: TraceLoader;
}) {
  const { state, ended } = useRunResponse(run, true, loader);
  const agents = ended
    ? [...new Set(allTools(state).flatMap((t) => (t.kind === "agent" ? [t.agent ?? t.name] : [])))]
    : [];
  return (
    <li className="flex flex-col gap-1" data-testid="reference-row">
      <p className="flex flex-wrap items-center gap-x-2 text-aui-xs">
        <AgentMark name={run.agent} size={16} />
        <a
          href={`#turn-${run.id}`}
          className="inline-flex min-h-6 items-center rounded-aui text-aui-fg hover:underline focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:min-h-11"
        >
          {agentShown(run.agent)}
        </a>
        {ended && <span className="text-aui-muted">{summaryOf(state)}</span>}
      </p>
      {agents.length > 0 && (
        <p className="pl-6 text-aui-2xs text-aui-muted">
          {words.delegatedTo(agents.map(agentShown).join(", "))}
        </p>
      )}
      <div className="pl-6">
        <Chips chips={ended ? responseChips(state, origin) : []} origin={origin} />
      </div>
    </li>
  );
}

/**
 * Every message's references for the whole session, in Details: per answer,
 * how it worked, what it cost and on which model, whom it brought in, and what
 * it read and cited.
 */
export function SessionReferences({
  runs,
  origin,
  loader,
}: {
  runs: Run[];
  origin?: Reference;
  loader?: TraceLoader;
}) {
  // Answers people see: each turn's own run, not the runs it called.
  const answers = runs.filter((r) => !r.parent);
  if (!answers.length) return null;
  return (
    <section aria-labelledby="session-references" className="flex flex-col gap-2">
      <h3 id="session-references" className="font-medium text-aui-fg text-aui-sm">
        {words.references}
      </h3>
      <ul className="flex flex-col gap-3">
        {answers.map((r, i) => (
          <ReferenceRow key={r.id} run={r} origin={i === 0 ? origin : undefined} loader={loader} />
        ))}
      </ul>
    </section>
  );
}
