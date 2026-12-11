import { defaultCopy } from "@humagen/components";
import { ChevronRightIcon } from "@humagen/renderweb";
import { useEffect, useState } from "react";
import type { Run } from "./adapter.ts";
import { api, type BackgroundTask } from "./api.ts";
import { agentShown } from "./branding.ts";
import type { Tone } from "./cards.tsx";
import { ago } from "./format.ts";
import { href } from "./route.ts";
import { Section } from "./SessionSections.tsx";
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

/** When the next run starts, in words, or soon when it is due. */
function nextIn(iso: string): string {
  const when = ago(iso);
  return when === "just now" ? words.nextSoon : words.next(when);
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
 * goals and tasks its agents keep at for it, what is still running first.
 * Each session carries its own, so it is listed here and nowhere else. A
 * running one has Stop on its row. With none, the section is left out.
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
  const [problem, setProblem] = useState<string | null>(null);
  const [stopping, setStopping] = useState<string | null>(null);

  const follow = items.some((task) => task.id === expanded && task.state === "active");
  // biome-ignore lint/correctness/useExhaustiveDependencies: version signals a session update.
  useEffect(() => {
    let live = true;
    let timer: ReturnType<typeof setTimeout>;
    async function read() {
      try {
        const all = await api.background();
        if (live) setItems(all.filter((t) => t.session === session || t.thread === session));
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

  if (items.length === 0) return null;
  const order = [...items].sort(
    (a, b) => Number(b.state === "active") - Number(a.state === "active"),
  );
  return (
    <Section label={words.title} testId="background">
      {order.map((t) => {
        const running = t.state === "active";
        const facts = [
          words.kind[t.kind] ?? t.kind,
          t.agent,
          progress(t),
          running && !t.working && t.next ? nextIn(t.next) : undefined,
          running ? words.stopsIn(ago(t.until)) : undefined,
        ].filter(Boolean);
        return (
          <li
            key={t.id}
            data-testid="details-background"
            data-state={t.state}
            className="border-b border-aui-border px-2.5 py-2 text-aui-sm last:border-0"
          >
            <div className="flex items-start justify-between gap-1">
              <button
                type="button"
                aria-label={t.text}
                aria-expanded={expanded === t.id}
                onClick={() => setExpanded(expanded === t.id ? null : t.id)}
                className="flex min-h-9 min-w-0 flex-1 items-start gap-1.5 rounded-aui text-left focus-visible:outline-2 focus-visible:outline-aui-accent"
              >
                <ChevronRightIcon
                  size={12}
                  aria-hidden
                  className={`mt-1 shrink-0 ${expanded === t.id ? "rotate-90" : ""}`}
                />
                <span className="flex min-w-0 flex-col">
                  <span className="break-words font-medium text-aui-fg">{t.text}</span>
                  <span className="text-aui-muted text-aui-xs">{facts.join(" · ")}</span>
                </span>
              </button>
              <span className="flex shrink-0 items-center gap-1 text-aui-xs">
                <span className={stateWords[stateTone[t.state] ?? "neutral"]}>
                  {running && t.working ? words.working : (words.state[t.state] ?? t.state)}
                </span>
                {running && (
                  <button
                    type="button"
                    aria-label={words.stopLabel(t.text)}
                    disabled={stopping === t.id}
                    onClick={() => stop(t.id)}
                    className="inline-flex min-h-7 items-center rounded-aui px-1.5 text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent disabled:opacity-60 pointer-coarse:min-h-11"
                  >
                    {words.stop}
                  </button>
                )}
              </span>
            </div>
            {expanded === t.id && (
              <div className="ml-4 mt-2 space-y-2 rounded-aui bg-aui-hover p-2 text-aui-muted text-aui-xs">
                {t.how && <p className="break-words">{t.how}</p>}
                {t.latest_run && <TaskRuns key={t.latest_run} id={t.latest_run} active={running} />}
                {t.result && <p className="whitespace-pre-wrap break-words">{t.result}</p>}
                {t.thread && t.thread !== session && (
                  <a
                    className="inline-block text-aui-fg underline"
                    href={href({ page: "message", id: t.thread })}
                  >
                    Open task session
                  </a>
                )}
                {!t.how && !t.latest_run && !t.result && <p>No activity recorded.</p>}
              </div>
            )}
          </li>
        );
      })}
      {problem && (
        <li role="alert" className="px-2.5 text-aui-bad text-aui-xs">
          {problem}
        </li>
      )}
    </Section>
  );
}
