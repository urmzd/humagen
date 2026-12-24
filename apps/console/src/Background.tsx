import { defaultCopy } from "@humagen/components";
import { ListChecksIcon, TerminalIcon } from "@humagen/renderweb";
import { type ReactNode, useEffect, useState } from "react";
import type {
  BackgroundCommand,
  CommandLifetime,
} from "../../../packages/client/src/generated/types.ts";
import type { Run } from "./adapter.ts";
import { api, type BackgroundTask } from "./api.ts";
import { agentShown } from "./branding.ts";
import type { Tone } from "./cards.tsx";
import { ago, until } from "./format.ts";
import { href } from "./route.ts";
import { markSlot, OpensInPlace, rowAction, Section, ShowMoreList } from "./SessionSections.tsx";
import { AgentMark, Empty } from "./ui.tsx";

const words = defaultCopy.background;

const stateTone: Record<BackgroundTask["state"], Tone> = {
  active: "ok",
  done: "ok",
  expired: "neutral",
  stopped: "neutral",
  failed: "bad",
};

/** A state's word takes its tone: a failure reads as one, the rest stay quiet. */
const stateWords: Record<Tone, string> = {
  ok: "text-aui-muted",
  neutral: "text-aui-muted",
  bad: "text-aui-bad",
  warn: "text-aui-warn",
  accent: "text-aui-muted",
};

/** A task is one agent's, so it carries that agent's mark. A command is a program: no agent keeps at it. */
function TaskMark({ task }: { task: BackgroundTask }) {
  return task.kind === "command" ? (
    <TerminalIcon size={16} />
  ) : (
    <AgentMark name={task.agent} size={18} />
  );
}

/**
 * The tasks whose run waits on the person. The list says only that a run is
 * under way, and one that waits is not: its run is read to tell them apart.
 */
async function waitingOf(tasks: readonly BackgroundTask[]): Promise<ReadonlySet<string>> {
  const found = await Promise.all(
    tasks.map(async (t) => {
      if (t.state !== "active" || !t.working || !t.latest_run || t.command) return undefined;
      const run = await api.run(t.latest_run).catch(() => undefined);
      return run?.status === "parked" ? t.id : undefined;
    }),
  );
  return new Set(found.filter((id) => id !== undefined));
}

/** When the next run starts, shortened for its row, or soon when it is due. */
function nextIn(iso: string): string {
  const when = until(iso);
  return when ? words.next(when) : words.nextSoon;
}

/** A Go duration as a person reads it: "15m0s" is 15m, "1h30m0s" is 1h30m. */
export function span(d: string): string {
  return d.replace(/([hm])0s$/, "$1").replace(/h0m$/, "h");
}

/** What a card says about how far along a task is. */
function progress(t: BackgroundTask): string | undefined {
  if (t.kind === "goal") return words.turns(t.runs, t.limit);
  if (t.kind === "watch")
    return t.state === "active" && t.every ? words.every(span(t.every)) : words.checks(t.runs);
  return undefined;
}

function runState(run: Run) {
  if (run.stopping) return "Stopping";
  if (run.finishing) return "Waiting for agents";
  if (run.status === "parked") return "Waiting for input";
  return run.status;
}

/** Read the run tree only while its task is expanded. */
function TaskRuns({ id, active }: { id: string; active: boolean }) {
  const [runs, setRuns] = useState<Run[]>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let live = true;
    let timer: ReturnType<typeof setTimeout>;
    async function read() {
      try {
        const tree = await api.tree(id);
        if (live) {
          setRuns(tree);
          setFailed(false);
        }
      } catch {
        if (live) setFailed(true);
      } finally {
        if (live && active) timer = setTimeout(read, 5000);
      }
    }
    void read();
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [id, active]);
  if (failed) return <output>Could not load agent activity.</output>;
  if (!runs) return <output>Loading agent activity…</output>;
  if (!runs.length) return <Empty inline title="No agent runs recorded." />;
  return (
    <ul aria-label="Agents on this task" className="space-y-2">
      {runs.map((run) => (
        <li key={run.id} className="border-l border-aui-border pl-2">
          <div className="flex items-baseline justify-between gap-2">
            <span className="flex min-w-0 items-center gap-1.5">
              <AgentMark name={run.agent} size={16} />
              <strong className="break-words font-medium text-aui-fg">
                {agentShown(run.agent)}
              </strong>
            </span>
            <span className={run.status === "failed" ? "text-aui-bad capitalize" : "capitalize"}>
              {runState(run)}
            </span>
          </div>
          {run.status === "parked" &&
            (run.questions ?? (run.question ? [run.question] : [])).map((question) => (
              <p key={question.id} className="break-words text-aui-warn">
                {question.prompt}
              </p>
            ))}
          {run.parent && <p className="break-words">{run.text}</p>}
          {run.error && <p className="whitespace-pre-wrap break-words text-aui-bad">{run.error}</p>}
        </li>
      ))}
    </ul>
  );
}

/**
 * A session's background work, as a section of its Details: the watches,
 * goals and tasks its agents keep at for it, and the commands that run on. Each session carries its own,
 * so it is listed here and nowhere else. What still runs has a row with Stop
 * on it; what ended is one closed row that counts it and says when some of it
 * failed. With none, the section is left out.
 */
export function SessionBackground({
  session,
  version,
}: {
  session: string;
  /** Changes as the session's runs start and end: the list is read again. */
  version?: unknown;
}) {
  const [expanded, setExpanded] = useState<string | null>(null);
  const [items, setItems] = useState<BackgroundTask[]>([]);
  const [waiting, setWaiting] = useState<ReadonlySet<string>>(new Set());
  const [problem, setProblem] = useState<string | null>(null);
  const [stopping, setStopping] = useState<string | null>(null);

  const [changing, setChanging] = useState<string | null>(null);

  // No run marks the end of a command, so one that runs is followed. Nor does the
  // session hear that a task at work now waits, so that is followed too.
  const follow = items.some(
    (task) =>
      task.state === "active" && (task.id === expanded || task.kind === "command" || task.working),
  );
  // biome-ignore lint/correctness/useExhaustiveDependencies: version signals a session update.
  useEffect(() => {
    let live = true;
    let timer: ReturnType<typeof setTimeout>;
    async function read() {
      try {
        const all = await api.background();
        const own = all.filter((t) => t.session === session || t.thread === session);
        const asking = await waitingOf(own);
        if (!live) return;
        setItems(own);
        setWaiting(asking);
      } catch {
        // A transient failure keeps the last list visible.
      } finally {
        if (live && follow) timer = setTimeout(read, 5000);
      }
    }
    void read();
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [session, version, follow]);

  const stop = (id: string) => {
    setStopping(id);
    setProblem(null);
    api
      .stopBackground(id)
      .then(
        (next) => setItems((now) => now.map((t) => (t.id === id ? next : t))),
        () => setProblem(words.couldNotStop),
      )
      .finally(() => setStopping(null));
  };

  const setLifetime = (id: string, lifetime: CommandLifetime) => {
    setChanging(id);
    setProblem(null);
    api
      .setBackgroundLifetime(id, lifetime)
      .then(
        (next) => setItems((now) => now.map((t) => (t.id === id ? next : t))),
        () => setProblem(words.couldNotDetach),
      )
      .finally(() => setChanging(null));
  };

  if (items.length === 0) return null;
  // What waits on the person comes first, as it does among the agents at work.
  const active = items
    .filter((t) => t.state === "active")
    .sort((a, b) => Number(waiting.has(b.id)) - Number(waiting.has(a.id)));
  const ended = items.filter((t) => t.state !== "active");
  const failed = ended.filter((t) => t.state === "failed").length;
  const row = (t: BackgroundTask) => (
    <TaskRow
      key={t.id}
      task={t}
      waiting={waiting.has(t.id)}
      session={session}
      expanded={expanded === t.id}
      onExpand={() => setExpanded(expanded === t.id ? null : t.id)}
      stopping={stopping === t.id}
      onStop={() => stop(t.id)}
      changing={changing === t.id}
      onLifetime={(lifetime) => setLifetime(t.id, lifetime)}
    />
  );
  return (
    <Section label={words.title} testId="background">
      {active.map(row)}
      {problem && (
        <li role="alert" className="px-(--row-x,0.625rem) text-aui-bad text-aui-xs">
          {problem}
        </li>
      )}
      {ended.length > 0 && (
        <OpensInPlace
          testId="details-background-finished"
          mark={<ListChecksIcon size={16} />}
          label={words.finished(ended.length)}
          value={
            failed > 0 ? <span className="text-aui-bad">{words.failed(failed)}</span> : undefined
          }
          flush
        >
          <ul className="flex flex-col">
            <ShowMoreList items={ended}>{row}</ShowMoreList>
          </ul>
        </OpensInPlace>
      )}
    </Section>
  );
}

/** A running command opened: whether it outlives its session, and the end of its output. */
function RunningCommandDetail({
  command,
  changing,
  onLifetime,
}: {
  command: BackgroundCommand;
  changing: boolean;
  onLifetime: (lifetime: CommandLifetime) => void;
}) {
  return (
    <>
      {command.stopping ? (
        command.reason && <p className="break-words">{command.reason}</p>
      ) : (
        <label className="flex min-h-9 items-center gap-2 text-aui-fg pointer-coarse:min-h-11">
          <input
            type="checkbox"
            checked={command.lifetime === "detached"}
            disabled={changing}
            onChange={(e) => onLifetime(e.target.checked ? "detached" : "session")}
            className="size-4 accent-aui-accent"
          />
          {words.detach}
        </label>
      )}
      {command.cut && <p>{words.cut}</p>}
      {command.output ? (
        <pre
          // biome-ignore lint/a11y/noNoninteractiveTabindex: a scrolling region must be reachable from the keyboard.
          tabIndex={0}
          role="region"
          aria-label={words.output}
          className="max-h-60 overflow-auto whitespace-pre-wrap break-words rounded-aui-sm border border-aui-border p-2 font-aui-mono text-aui-fg text-aui-xs focus-visible:outline-2 focus-visible:outline-aui-accent"
        >
          {command.output}
        </pre>
      ) : (
        <p>{words.noOutput}</p>
      )}
    </>
  );
}

/** One task: a line that says what it is and how it stands, and opens to the rest. */
function TaskRow({
  task: t,
  waiting,
  session,
  expanded,
  onExpand,
  stopping,
  onStop,
  changing,
  onLifetime,
}: {
  task: BackgroundTask;
  /** Its run waits on the person. */
  waiting: boolean;
  session: string;
  expanded: boolean;
  onExpand: () => void;
  stopping: boolean;
  onStop: () => void;
  changing: boolean;
  onLifetime: (lifetime: CommandLifetime) => void;
}) {
  const running = t.state === "active";
  const { command } = t;
  const stands =
    running && command
      ? command.stopping
        ? words.stopping
        : words.running
      : waiting
        ? words.needsYou
        : running && t.working
          ? words.working
          : running && t.next
            ? nextIn(t.next)
            : (words.state[t.state] ?? t.state);
  const facts = [
    words.kind[t.kind] ?? t.kind,
    agentShown(t.agent),
    progress(t),
    running && !command?.stopping ? words.stopsIn(ago(t.until)) : undefined,
    !running && command?.lifetime === "detached" ? words.detached : undefined,
  ].filter(Boolean);
  return (
    <li data-testid="details-background" data-state={t.state} className="text-aui-sm">
      <div className="flex min-h-9 items-center gap-2 rounded-aui pr-(--row-x,0.625rem) hover:bg-aui-hover">
        <button
          type="button"
          aria-expanded={expanded}
          title={t.text}
          onClick={onExpand}
          className="flex min-h-9 min-w-0 flex-1 items-center gap-2 rounded-aui pl-(--row-x,0.625rem) text-left text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:min-h-11"
        >
          <span aria-hidden className={markSlot}>
            <TaskMark task={t} />
          </span>
          <span className="min-w-0 truncate">{t.text}</span>
        </button>
        <span
          className={`shrink-0 text-aui-xs ${stateWords[waiting ? "warn" : (stateTone[t.state] ?? "neutral")]}`}
        >
          {stands}
        </span>
        {running && !command?.stopping && (
          <button
            type="button"
            aria-label={words.stopLabel(t.text)}
            title={words.stop}
            disabled={stopping}
            onClick={onStop}
            className={rowAction}
          >
            <span aria-hidden className="size-2.5 rounded-[2px] bg-current" />
          </button>
        )}
      </div>
      {expanded && (
        <div className="space-y-2 pr-(--row-x,0.625rem) pb-2 pl-[calc(var(--row-x,0.625rem)+1.75rem)] text-aui-muted text-aui-xs">
          <p>{facts.join(" · ")}</p>
          {t.how && <p className="break-words">{t.how}</p>}
          {running && command && (
            <RunningCommandDetail command={command} changing={changing} onLifetime={onLifetime} />
          )}
          {t.latest_run && <TaskRuns key={t.latest_run} id={t.latest_run} active={running} />}
          {t.result && <p className="whitespace-pre-wrap break-words">{t.result}</p>}
          {t.thread && t.thread !== session && (
            <a
              className="inline-block text-aui-fg underline underline-offset-4"
              href={href({ page: "message", id: t.thread })}
            >
              {words.openSession}
            </a>
          )}
          {!t.how && !t.latest_run && !t.result && !(running && command) && <p>{words.nothing}</p>}
        </div>
      )}
    </li>
  );
}
