import { defaultCopy } from "@humagen/components";
import { useCallback, useEffect, useRef, useState } from "react";
import { type Assignment, type AssignmentInput, api } from "./api.ts";
import { AgentMark, field, Label, Page, Problem, primary } from "./ui.tsx";

const words = defaultCopy.operations;

function inputOf(a: Assignment): AssignmentInput {
  return {
    id: a.id,
    agent: a.agent,
    project: a.project,
    thread: a.thread,
    owner: a.owner,
    goal: a.goal,
    done_when: a.done_when,
    due_at: a.due_at,
    cron: a.cron,
    trigger: a.trigger,
    source: a.source,
    state: a.state,
    blocker: a.blocker,
    version: a.version,
  };
}

function localDeadline(value?: string): string {
  if (!value || value.startsWith("0001")) return "";
  const date = new Date(value);
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
}
const activeRun = (assignment: Assignment) =>
  assignment.run_status === "accepted" ||
  assignment.run_status === "running" ||
  assignment.run_status === "parked";
const expired = (assignment: Assignment) =>
  Boolean(
    assignment.due_at &&
      !assignment.due_at.startsWith("0001") &&
      new Date(assignment.due_at).getTime() <= Date.now(),
  );

export function Assignments({
  selectedId,
  agent: defaultAgent,
  sources = [],
  agents,
  projects,
  subject,
  canWrite,
  onRun,
  onMessage,
  onConversation,
}: {
  selectedId?: string;
  agent?: string;
  sources?: { name: string; label: string }[];
  agents: string[];
  projects: { name: string; title: string }[];
  subject: string;
  canWrite: boolean;
  onRun: (id: string) => void;
  /** Opens a run's own message, where its answer is. Left out, a recorded run opens as onRun does. */
  onMessage?: (id: string) => void;
  onConversation?: (id: string) => void;
}) {
  const [items, setItems] = useState<Assignment[]>([]);
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [creating, setCreating] = useState(Boolean(defaultAgent && canWrite));
  const [goal, setGoal] = useState("");
  const [done, setDone] = useState("");
  const [agent, setAgent] = useState(defaultAgent ?? "");
  const [project, setProject] = useState("");
  const [cron, setCron] = useState("");
  const [trigger, setTrigger] = useState<"manual" | "cron" | "source_change">("manual");
  const [source, setSource] = useState("");
  const [due, setDue] = useState("");
  const resource = `${selectedId ?? ""}\0${defaultAgent ?? ""}`;
  const current = useRef(resource);
  current.current = resource;
  useEffect(() => {
    setAgent(defaultAgent ?? "");
    setCreating(Boolean(defaultAgent && canWrite));
  }, [defaultAgent, canWrite]);
  const refresh = useCallback(async () => {
    try {
      const read = selectedId
        ? [await api.assignment(selectedId)]
        : await api.assignments(defaultAgent);
      if (current.current === resource) setItems(read);
    } catch (e) {
      if (current.current === resource)
        setProblem(e instanceof Error ? e.message : words.loadFailed);
    }
  }, [selectedId, defaultAgent, resource]);
  useEffect(() => {
    setItems([]);
    setProblem(null);
    void refresh();
    const timer = setInterval(() => void refresh(), 5000);
    return () => clearInterval(timer);
  }, [refresh]);
  const act = async (fn: () => Promise<unknown>) => {
    if (busy) return;
    setBusy(true);
    setProblem(null);
    try {
      await fn();
      await refresh();
    } catch (e) {
      setProblem(e instanceof Error ? e.message : words.failed);
    } finally {
      setBusy(false);
    }
  };
  const create = () =>
    act(async () => {
      await api.saveAssignment({
        id: crypto.randomUUID(),
        agent,
        project,
        owner: subject,
        goal,
        done_when: done,
        cron: trigger === "cron" ? cron : undefined,
        trigger,
        source: trigger === "source_change" ? source : undefined,
        due_at: due ? new Date(due).toISOString() : undefined,
        state: "requested",
        version: 0,
      });
      setCreating(false);
      setGoal("");
      setDone("");
    });
  const state = (a: Assignment, next: Assignment["state"]) =>
    act(() => api.saveAssignment({ ...inputOf(a), state: next }));
  return (
    <Page
      title={defaultCopy.automations.workItems}
      lede={words.assignmentsHint}
      actions={
        canWrite ? (
          <button className={primary} type="button" onClick={() => setCreating(!creating)}>
            {creating ? words.cancelCreate : words.newAssignment}
          </button>
        ) : undefined
      }
    >
      <Problem message={problem} />
      {creating && canWrite && (
        <form
          className="mb-6 flex max-w-2xl flex-col gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            void create();
          }}
        >
          <Label text={words.agent}>
            <select
              className={field}
              required
              value={agent}
              onChange={(e) => setAgent(e.target.value)}
            >
              <option value="">{words.none}</option>
              {agents.map((a) => (
                <option key={a} value={a}>
                  {a}
                </option>
              ))}
            </select>
          </Label>
          <Label text={words.project}>
            <select className={field} value={project} onChange={(e) => setProject(e.target.value)}>
              <option value="">{words.workspace}</option>
              {projects
                .filter((p) => p.name !== "")
                .map((p) => (
                  <option key={p.name} value={p.name}>
                    {p.title}
                  </option>
                ))}
            </select>
          </Label>
          <Label text={words.goal}>
            <textarea
              className={field}
              required
              maxLength={8000}
              value={goal}
              onChange={(e) => setGoal(e.target.value)}
            />
          </Label>
          <Label text={words.doneWhen}>
            <textarea
              className={field}
              required
              maxLength={4000}
              value={done}
              onChange={(e) => setDone(e.target.value)}
            />
          </Label>
          <Label text={words.due}>
            <input
              className={field}
              type="datetime-local"
              value={due}
              onChange={(e) => setDue(e.target.value)}
            />
          </Label>
          <Label text={words.trigger}>
            <select
              className={field}
              value={trigger}
              onChange={(e) => setTrigger(e.target.value as typeof trigger)}
            >
              <option value="manual">{words.onDemand}</option>
              <option value="cron">{words.onSchedule}</option>
              {sources.length > 0 && <option value="source_change">{words.onSourceChange}</option>}
            </select>
          </Label>
          {trigger === "cron" && (
            <>
              {" "}
              <Label text={words.cron}>
                <input
                  required
                  className={field}
                  maxLength={128}
                  value={cron}
                  onChange={(e) => setCron(e.target.value)}
                />
              </Label>
            </>
          )}
          {trigger === "source_change" && (
            <Label text={words.source}>
              <select
                className={field}
                required
                value={source}
                onChange={(e) => setSource(e.target.value)}
              >
                <option value="">{words.none}</option>
                {sources.map((s) => (
                  <option key={s.name} value={s.name}>
                    {s.label}
                  </option>
                ))}
              </select>
            </Label>
          )}

          <button className={primary} type="submit" disabled={busy}>
            {words.create}
          </button>
        </form>
      )}
      {items.length === 0 ? (
        <p className="text-aui-sm text-aui-muted">{words.empty}</p>
      ) : (
        <ul className="divide-y divide-aui-line">
          {items.map((a) => (
            <li key={a.id} className="flex flex-col gap-3 py-5">
              <div className="flex flex-wrap items-center gap-2">
                <AgentMark name={a.agent} />
                <span className="font-medium">{a.agent}</span>
                <span className="text-aui-xs text-aui-muted">{words.states[a.state]}</span>
              </div>
              <h2 className="text-aui-base font-medium">{a.goal}</h2>
              <p className="text-aui-sm text-aui-muted">
                {words.doneWhen}: {a.done_when}
              </p>
              {a.done_checks && a.done_checks.length > 0 && (
                <div className="flex flex-col gap-1 text-aui-sm text-aui-muted">
                  <p>{words.doneChecks}</p>
                  <ul className="list-disc pl-5">
                    {a.done_checks.map((c) => (
                      <li key={`${c.kind}:${c.value}`} className="break-words">
                        {words.doneCheckKinds[c.kind]} <code>{c.value}</code>
                      </li>
                    ))}
                  </ul>
                  {!!a.continued && <p>{words.continued(a.continued)}</p>}
                </div>
              )}
              <dl className="flex flex-wrap gap-x-5 gap-y-2 text-aui-xs text-aui-muted">
                <div>
                  <dt className="inline">{words.owner}: </dt>
                  <dd className="inline">{a.owner_name || words.none}</dd>
                </div>
                <div>
                  <dt className="inline">{words.project}: </dt>
                  <dd className="inline">{a.project || words.workspace}</dd>
                </div>
                {a.due_at && !a.due_at.startsWith("0001") && (
                  <div>
                    <dt className="inline">{words.due}: </dt>
                    <dd className="inline">
                      <time dateTime={a.due_at}>{new Date(a.due_at).toLocaleString()}</time>
                    </dd>
                  </div>
                )}
                {a.trigger === "source_change" && (
                  <div>
                    <dt className="inline">{words.onSourceChange}</dt>
                    {a.source && <dd className="inline">: {a.source}</dd>}
                  </div>
                )}
                {a.cron && (
                  <div>
                    <dt className="inline">{words.standing}: </dt>
                    <dd className="inline">{a.cron}</dd>
                  </div>
                )}
              </dl>
              {a.run_status && (
                <p className="text-aui-xs text-aui-muted">
                  {words.recordedRunState}: {a.run_status}
                </p>
              )}
              {a.deadline_missed && a.state === "result" && (
                <p className="text-aui-sm text-aui-muted">{words.lateResult}</p>
              )}
              {a.due_at &&
                !a.due_at.startsWith("0001") &&
                new Date(a.due_at).getTime() <= Date.now() &&
                a.state !== "result" &&
                a.state !== "cancelled" && <p className="text-aui-sm">{words.expiredDeadline}</p>}
              {canWrite &&
                a.owner === subject &&
                a.state !== "in_progress" &&
                a.state !== "cancelled" && (
                  <AssignmentDeadline assignment={a} onSaved={() => void refresh()} />
                )}
              {a.blocker && (
                <output className="text-aui-sm">
                  {words.blocker}: {a.blocker}
                </output>
              )}
              <div className="flex flex-wrap gap-4 text-aui-sm">
                {canWrite &&
                  a.owner === subject &&
                  a.state !== "cancelled" &&
                  a.state !== "in_progress" && (
                    <>
                      {a.state !== "result" && (
                        <button
                          type="button"
                          disabled={busy || expired(a) || activeRun(a)}
                          onClick={() =>
                            void act(async () => {
                              const r = await api.runAssignment(a.id);
                              onRun(r.id);
                            })
                          }
                        >
                          {a.state === "blocked" ? words.retry : words.run}
                        </button>
                      )}
                      {(a.cron || a.trigger === "source_change") && a.state !== "watching" && (
                        <button
                          type="button"
                          disabled={busy || expired(a) || activeRun(a)}
                          onClick={() => void state(a, "watching")}
                        >
                          {words.watch}
                        </button>
                      )}
                      {a.state !== "result" && (
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() => void state(a, "cancelled")}
                        >
                          {words.cancel}
                        </button>
                      )}
                    </>
                  )}
                {a.run_id && (
                  <button type="button" onClick={() => (onMessage ?? onRun)(a.run_id as string)}>
                    {words.openRun}
                  </button>
                )}
                {a.thread && onConversation && (
                  <button type="button" onClick={() => onConversation(a.thread as string)}>
                    {words.conversation}
                  </button>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
    </Page>
  );
}

function AssignmentDeadline({
  assignment,
  onSaved,
}: {
  assignment: Assignment;
  onSaved: () => void;
}) {
  const [baseline, setBaseline] = useState(assignment);
  const [due, setDue] = useState(() => localDeadline(assignment.due_at));
  const [dirty, setDirty] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string>();
  useEffect(() => {
    if (!dirty && assignment.version > baseline.version) {
      setBaseline(assignment);
      setDue(localDeadline(assignment.due_at));
    }
  }, [assignment, dirty, baseline.version]);
  const reload = () => {
    setBaseline(assignment);
    setDue(localDeadline(assignment.due_at));
    setDirty(false);
    setProblem(undefined);
  };
  return (
    <details className="max-w-xl">
      <summary className="cursor-pointer text-aui-sm">{words.reviewDeadline}</summary>
      <form
        className="mt-3 flex flex-col gap-3"
        onSubmit={async (event) => {
          event.preventDefault();
          if (busy) return;
          setBusy(true);
          setProblem(undefined);
          try {
            await api.saveAssignment({
              ...inputOf(baseline),
              due_at: due ? new Date(due).toISOString() : undefined,
            });
            setDirty(false);
            onSaved();
          } catch (error) {
            setProblem(error instanceof Error ? error.message : words.failed);
          } finally {
            setBusy(false);
          }
        }}
      >
        <Problem message={problem ?? null} />
        <Label text={words.due}>
          <input
            className={field}
            type="datetime-local"
            value={due}
            disabled={busy}
            onInput={(event) => {
              setDue(event.currentTarget.value);
              setDirty(true);
            }}
            onChange={(event) => {
              setDue(event.target.value);
              setDirty(true);
            }}
          />
        </Label>
        {baseline.version !== assignment.version && (
          <button type="button" onClick={reload}>
            {words.reviewLatest}
          </button>
        )}
        <div className="flex flex-wrap gap-4">
          <button
            type="submit"
            className={primary}
            disabled={busy || baseline.version !== assignment.version}
          >
            {words.saveDeadline}
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => {
              setDue("");
              setDirty(true);
            }}
          >
            {words.clearDeadline}
          </button>
        </div>
      </form>
    </details>
  );
}
