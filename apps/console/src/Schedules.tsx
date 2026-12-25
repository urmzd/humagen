import { defaultCopy } from "@humagen/components";
import { GitHubIcon, SlackIcon } from "@humagen/renderweb";
import { toast } from "@humagen/renderweb/ui/sonner";
import { Switch } from "@humagen/renderweb/ui/switch";
import { type FormEvent, type ReactNode, useEffect, useState } from "react";
import type { Run } from "./adapter.ts";
import {
  ApiError,
  api,
  type Client,
  type Revision,
  type Schedule,
  type ScheduleView,
} from "./api.ts";
import { Pill } from "./cards.tsx";
import { inWords, presets, runsADay } from "./cron.ts";
import { type ProjectRef, projectOptions, titleIn } from "./projects.ts";
import { slackChannel, slackRef } from "./slack-ref.ts";
import {
  AgentMark,
  agentOptions,
  ago,
  button,
  Chip,
  Confirm,
  card,
  Empty,
  field,
  Label,
  Menu,
  MoreMenu,
  Page,
  Problem,
  primary,
  rows,
  Section,
  SkeletonRows,
  textLink,
} from "./ui.tsx";
import { preferredWorker, workers } from "./workers.ts";

/**
 * A time in the zone the schedule's expression is read in, named after it:
 * "Mon, Dec 14, 09:00 America/Vancouver". A zone this browser cannot read is
 * shown as UTC, and says so.
 */
function when(iso: string, zone = "UTC"): string {
  const options: Intl.DateTimeFormatOptions = {
    weekday: "short",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  };
  try {
    return `${new Date(iso).toLocaleString(undefined, { ...options, timeZone: zone })} ${zone}`;
  } catch {
    return `${new Date(iso).toLocaleString(undefined, { ...options, timeZone: "UTC" })} UTC`;
  }
}

const outcome: Record<Run["status"], { fill: string; word: string }> = {
  completed: { fill: "bg-aui-ok", word: "done" },
  failed: { fill: "bg-aui-bad", word: "failed" },
  stopped: { fill: "bg-aui-neutral", word: "stopped" },
  parked: { fill: "bg-aui-warn", word: "waiting" },
  running: { fill: "bg-aui-neutral", word: "running" },
  accepted: { fill: "bg-aui-neutral", word: "queued" },
};

/**
 * The last occurrences, oldest to newest, one mark each. Height separates a
 * failure from a success as well as color does, and every mark is a button
 * that names its outcome.
 */
function History({ runs, onOpenRun }: { runs: Run[]; onOpenRun?: (id: string) => void }) {
  if (runs.length === 0) return <span className="text-aui-xs text-aui-muted">Has not run yet</span>;
  const ordered = runs.slice().reverse();
  const failed = runs.filter((r) => r.status === "failed").length;
  return (
    <div className="flex items-end gap-3">
      <ul className="flex h-5 items-end gap-0.5" aria-label="Recent runs, oldest first">
        {ordered.map((r) => (
          <li key={r.id} className="flex h-full items-end">
            {onOpenRun ? (
              <button
                type="button"
                onClick={() => onOpenRun(r.id)}
                title={`${outcome[r.status].word}, ${ago(r.created_at)}`}
                aria-label={`Run ${ago(r.created_at)}, ${outcome[r.status].word}`}
                className={`w-1.5 rounded-t-sm ${outcome[r.status].fill} ${
                  r.status === "failed" ? "h-full" : "h-3"
                } hover:opacity-70 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-aui-accent`}
              />
            ) : (
              <span
                title={`${outcome[r.status].word}, ${ago(r.created_at)}`}
                className={`w-1.5 rounded-t-sm ${outcome[r.status].fill} ${r.status === "failed" ? "h-full" : "h-3"}`}
              />
            )}
          </li>
        ))}
      </ul>
      <span className="text-aui-xs text-aui-muted">
        Last {runs.length}: {runs.length - failed} ok, {failed} failed
      </span>
    </div>
  );
}

const copy = defaultCopy.schedules;

/**
 * Create a schedule, or change one. Every field is checked by the server
 * before anything is replaced. A new one may start from a preset the person
 * pressed (`initial`), and nothing is made until Create Schedule. Its time
 * zone shows beside When, the person's saved zone at first, and under When
 * how many times it runs on a day it runs.
 */
export function ScheduleForm({
  editing,
  initial,
  zone,
  project,
  sheet = false,
  footer,
  agents,
  projects,
  onClose,
  onSaved,
}: {
  editing?: ScheduleView;
  /** What a new schedule starts from: a preset the person pressed, as the server words it. */
  initial?: Schedule;
  /** The person's saved zone, which a new schedule is read in unless they change it. */
  zone?: string;
  /** Files the schedule in this project, "" for the workspace, with no Project field. */
  project?: string;
  /** Drawn in a side sheet, which has its own heading: no card and no title of its own. */
  sheet?: boolean;
  /** Its actions, where they are not Cancel and Create Schedule: a guide's Continue. */
  footer?: (saving: boolean) => ReactNode;
  agents: Revision[];
  projects: ProjectRef[];
  onClose?: () => void;
  onSaved: (name: string) => void;
}) {
  const [draft, setDraft] = useState<Schedule>(
    editing
      ? {
          name: editing.name,
          expression: editing.expression,
          agent: editing.agent,
          text: editing.text,
          project: editing.project,
          description: editing.description,
          deliver: editing.deliver,
          deliver_client: editing.deliver_client,
          deliver_to: editing.deliver_to,
          timezone: editing.timezone,
          agent_posts: editing.agent_posts,
        }
      : (initial ?? { name: "", expression: "0 9 * * 1-5", agent: "", text: "" }),
  );
  const [problem, setProblem] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [connections, setConnections] = useState<Client[]>([]);
  useEffect(() => {
    let live = true;
    api
      .clients()
      .then((r) => live && setConnections(r.clients.filter((c) => c.enabled)))
      .catch(() => live && setConnections([]));
    return () => {
      live = false;
    };
  }, []);
  const set = (patch: Partial<Schedule>) => setDraft((d) => ({ ...d, ...patch }));
  // A platform role takes no work: it is never offered, nor chosen first,
  // and one a schedule already names stays shown so it can be changed.
  const names = agents.map((a) => a.spec.name);
  const offered = workers(names);
  if (draft.agent && !offered.includes(draft.agent)) offered.unshift(draft.agent);
  const agent = draft.agent || preferredWorker(names);
  // The zone it is read in: its own, or the person's saved zone. Left empty,
  // the server reads a new one in that saved zone and an edit keeps its own.
  const shownZone = draft.timezone ?? zone ?? "";
  const said = inWords(draft.expression, "");
  const runs = runsADay(draft.expression);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    setProblem(null);
    setSaving(true);
    const body: Schedule = {
      ...draft,
      agent,
      project:
        project !== undefined ? (project === "" ? "~" : project) : draft.project || undefined,
      description: draft.description?.trim() || undefined,
      timezone: shownZone.trim() || undefined,
      // Only a schedule that posts in its project holds its posts for the owners.
      agent_posts: draft.deliver === "project" ? draft.agent_posts : undefined,
    };
    (editing ? saveSchedule(editing.name, body) : api.createSchedule(body))
      .then(() => onSaved(body.name))
      .catch((err) =>
        setProblem(err instanceof ApiError ? err.message : "The schedule could not be saved."),
      )
      .finally(() => setSaving(false));
  };

  return (
    <form
      onSubmit={submit}
      // Its columns follow its own width, so it fits a side sheet as well as a page.
      className={`${sheet ? "min-w-0" : card} @container flex flex-col gap-4`}
    >
      {!sheet && (
        <h2 className="text-aui-base font-medium text-aui-fg">
          {editing ? `Change ${editing.name}` : "New schedule"}
        </h2>
      )}
      <div className="grid grid-cols-1 gap-3 @xl:grid-cols-3">
        <Label text="Name">
          <input
            className={field}
            value={draft.name}
            required
            disabled={!!editing}
            onChange={(e) => set({ name: e.target.value })}
          />
        </Label>
        <Label text="Agent">
          <Menu
            label="Agent"
            value={agent}
            options={agentOptions(offered)}
            onChange={(next) => set({ agent: next })}
          />
        </Label>
        {project === undefined && (
          <Label text="Project">
            <Menu
              label="Project"
              value={draft.project ?? ""}
              options={[{ value: "", label: "No project" }, ...projectOptions(projects)]}
              onChange={(next) => set({ project: next || undefined })}
            />
          </Label>
        )}
      </div>
      <div className="grid grid-cols-1 gap-3 @md:grid-cols-[minmax(0,1fr)_minmax(0,14rem)]">
        {/* The quick picks stay under When at every width, the zone beside or below them. */}
        <div className="flex min-w-0 flex-col gap-2">
          <Label
            text="When"
            hint={copy.whenHint(
              said === draft.expression ? undefined : said,
              runs === undefined ? undefined : copy.runsADay(runs),
            )}
          >
            <input
              className={`${field} font-aui-mono`}
              value={draft.expression}
              required
              onChange={(e) => set({ expression: e.target.value })}
            />
          </Label>
          <div className="flex flex-wrap gap-1.5">
            {presets.map((p) => (
              <button
                key={p.expression}
                type="button"
                aria-pressed={draft.expression === p.expression}
                className={`${button} h-6 px-2 text-aui-xs aria-pressed:border-aui-accent`}
                onClick={() => set({ expression: p.expression })}
              >
                {p.label}
              </button>
            ))}
          </div>
        </div>
        <Label text={copy.zone}>
          <input
            className={field}
            value={shownZone}
            maxLength={128}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => set({ timezone: e.target.value })}
          />
        </Label>
      </div>
      <Label text="What to ask">
        <textarea
          className={`${field} min-h-20`}
          value={draft.text}
          required
          onChange={(e) => set({ text: e.target.value })}
        />
      </Label>
      <Label text="Description">
        <input
          className={field}
          maxLength={500}
          value={draft.description ?? ""}
          onChange={(e) => set({ description: e.target.value })}
        />
      </Label>
      <SendTo
        draft={draft}
        connections={connections}
        kept={(editing ?? initial)?.deliver}
        mine={!editing}
        set={set}
      />
      <Problem message={problem} />
      {footer?.(saving) ?? (
        <div className="flex justify-end gap-2">
          <button type="button" className={button} onClick={onClose}>
            Cancel
          </button>
          <button type="submit" className={primary} disabled={saving}>
            {editing ? "Save Changes" : "Create Schedule"}
          </button>
        </div>
      )}
    </form>
  );
}

/** Change a schedule in place, keeping its history and whether it is paused. */
function saveSchedule(name: string, body: Schedule): Promise<unknown> {
  const { name: _, ...edit } = body;
  return api.updateSchedule(name, edit);
}

/**
 * Every schedule, one row each, and one schedule on its own page. A row reads
 * left to right: what it is and whether it is on, who it asks, where its tasks
 * go, when it fires, and how the last ones went.
 */
export function Schedules({
  schedules,
  loading = false,
  readError = false,
  agents,
  projects = [],
  selected = null,
  onSelect,
  canWrite,
  onChanged,
  onScheduleChanged,
  onOpenRun,
  onOpenAgent,
  zone,
}: {
  schedules: ScheduleView[];
  loading?: boolean;
  readError?: boolean;
  agents: Revision[];
  /** Projects a schedule can file its tasks in, each named by its title. */
  projects?: ProjectRef[];
  /** The open schedule, by name. null lists them all. */
  selected?: string | null;
  onSelect?: (name: string | null) => void;
  canWrite: boolean;
  onChanged: () => void;
  onScheduleChanged?: (schedule: ScheduleView) => void;
  onOpenRun: (id: string) => void;
  onOpenAgent?: (name: string) => void;
  /** The reader's saved zone, which a new schedule is read in unless they change it. */
  zone?: string;
}) {
  const [adding, setAdding] = useState(false);
  const [toggling, setToggling] = useState(false);
  const [editing, setEditing] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const [own, setOwn] = useState<string | null>(null);
  // The schedule whose deletion is being confirmed: it cannot be undone, so it is asked twice.
  const [deleting, setDeleting] = useState<string | null>(null);
  const open = onSelect ? selected : own;
  const select = (name: string | null) => {
    setEditing(false);
    setProblem(null);
    if (onSelect) onSelect(name);
    else setOwn(name);
  };

  const fail = (fallback: string) => (e: unknown) =>
    setProblem(e instanceof ApiError ? e.message : fallback);
  const act = (p: Promise<unknown>, fallback: string, after?: () => void) => {
    setProblem(null);
    p.then(() => {
      onChanged();
      after?.();
    }).catch(fail(fallback));
  };
  const runNow = (s: ScheduleView) => {
    setProblem(null);
    api
      .runSchedule(s.name)
      .then((run) => {
        onChanged();
        onOpenRun(run.id);
      })
      .catch(fail("The schedule could not be run."));
  };

  if (open) {
    const back = { label: "Automations", onClick: () => select(null) };
    const title = <span className="whitespace-normal [overflow-wrap:anywhere]">{open}</span>;
    const s = schedules.find((x) => x.name === open);
    if (!s && (loading || readError)) {
      return (
        <Page title={title} back={back}>
          {readError ? (
            <Problem
              message="Could not load schedules."
              action={
                <button className={button} type="button" onClick={onChanged}>
                  Retry
                </button>
              }
            />
          ) : (
            <SkeletonRows count={4} />
          )}
        </Page>
      );
    }
    if (!s) {
      return (
        <Page title={`No schedule named ${open}`} back={back}>
          {null}
        </Page>
      );
    }
    const setEnabled = (enabled: boolean) => {
      if (toggling) return;
      setProblem(null);
      setToggling(true);
      api
        .pauseSchedule(s.name, !enabled)
        .then((next) => {
          if (onScheduleChanged) onScheduleChanged(next);
          else onChanged();
        })
        .catch((error: unknown) =>
          toast.error(
            error instanceof ApiError ? error.message : "The schedule could not be changed.",
          ),
        )
        .finally(() => setToggling(false));
    };
    return (
      <Page
        back={back}
        title={title}
        lede={s.description || undefined}
        meta={
          <>
            {!canWrite && (
              <Pill tone={s.paused ? "neutral" : "ok"}>{s.paused ? "Paused" : "Active"}</Pill>
            )}
            {s.created_by && <span>Made by {s.created_by_name || s.created_by}</span>}
          </>
        }
        actions={
          canWrite ? (
            <>
              <button className={primary} type="button" onClick={() => runNow(s)}>
                Run Now
              </button>
              {!s.managed && (
                <MoreMenu
                  items={[
                    ...(!editing ? [{ label: "Edit", onSelect: () => setEditing(true) }] : []),
                    { label: "Delete", destructive: true, onSelect: () => setDeleting(s.name) },
                  ]}
                />
              )}
            </>
          ) : undefined
        }
      >
        <Problem message={problem} />
        {deleting === s.name && (
          <Confirm
            question={defaultCopy.confirm.ask(s.name)}
            action="Delete Schedule"
            onConfirm={() => {
              setDeleting(null);
              act(api.deleteSchedule(s.name), "The schedule could not be deleted.", () =>
                select(null),
              );
            }}
            onKeep={() => setDeleting(null)}
          />
        )}
        {s.managed && <p className="text-aui-xs text-aui-muted">{copy.managed}</p>}
        {editing ? (
          <ScheduleForm
            editing={s}
            agents={agents}
            projects={projects}
            onClose={() => setEditing(false)}
            onSaved={() => {
              setEditing(false);
              onChanged();
            }}
          />
        ) : (
          <dl
            className={`${card} grid grid-cols-1 gap-x-8 gap-y-3 text-aui-sm sm:grid-cols-[8rem_1fr]`}
          >
            {canWrite && (
              <>
                <dt className="self-center text-aui-xs text-aui-muted">
                  <label htmlFor="schedule-enabled">Schedule enabled</label>
                </dt>
                <dd className="flex items-center">
                  <Switch
                    id="schedule-enabled"
                    aria-disabled={toggling}
                    aria-busy={toggling}
                    className="relative before:absolute before:inset-x-0 before:top-1/2 before:h-11 before:-translate-y-1/2 data-[state=unchecked]:border-aui-muted"
                    checked={!s.paused}
                    onCheckedChange={setEnabled}
                  />
                </dd>
              </>
            )}
            <dt className="text-aui-xs text-aui-muted">Agent</dt>
            <dd className="flex items-center gap-2 text-aui-fg">
              <AgentMark name={s.agent} size={14} />
              {onOpenAgent ? (
                <button type="button" className={textLink} onClick={() => onOpenAgent(s.agent)}>
                  {s.agent}
                </button>
              ) : (
                s.agent
              )}
            </dd>
            {s.project && (
              <>
                <dt className="text-aui-xs text-aui-muted">Project</dt>
                <dd className="text-aui-fg">{titleIn(projects, s.project)}</dd>
              </>
            )}
            <dt className="text-aui-xs text-aui-muted">When</dt>
            <dd className="text-aui-fg">
              {inWords(s.expression, s.timezone)}{" "}
              <code className="font-aui-mono text-aui-xs text-aui-muted">{s.expression}</code>
              {!s.paused && s.next.length === 0 && (
                <span className="block text-aui-xs text-aui-muted">
                  No upcoming runs for this expression.
                </span>
              )}
            </dd>
            <dt className="text-aui-xs text-aui-muted">Asks</dt>
            <dd className="whitespace-pre-wrap text-aui-fg">{s.text}</dd>
          </dl>
        )}
        {s.recent.length > 0 && (
          <Section title="Recent runs">
            <ul className={rows}>
              {s.recent.map((r) => (
                <li key={r.id}>
                  <button
                    type="button"
                    onClick={() => onOpenRun(r.id)}
                    className="flex w-full items-center gap-3 px-1 py-2 text-left text-aui-sm hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent"
                  >
                    <span className="w-20 shrink-0">
                      <Pill
                        tone={
                          r.status === "completed"
                            ? "ok"
                            : r.status === "failed"
                              ? "bad"
                              : r.status === "parked"
                                ? "warn"
                                : "neutral"
                        }
                      >
                        {outcome[r.status].word}
                      </Pill>
                    </span>
                    <span className="min-w-0 flex-1 truncate text-aui-muted">
                      {when(r.created_at, s.timezone)}
                    </span>
                    <span className="shrink-0 text-aui-xs text-aui-muted">{ago(r.created_at)}</span>
                  </button>
                </li>
              ))}
            </ul>
          </Section>
        )}
        {!s.paused && s.next.length > 0 && (
          <Section title="Upcoming">
            <ul className="flex flex-col gap-1 text-aui-sm text-aui-fg">
              {s.next.map((n) => (
                <li key={n}>{when(n, s.timezone)}</li>
              ))}
            </ul>
          </Section>
        )}
      </Page>
    );
  }

  return (
    <Page
      title="Schedules"
      lede="A schedule sends an agent the same request on a timer. Each time it fires is a conversation you can open, filed in its project."
      actions={
        canWrite && agents.length > 0 && !adding ? (
          <button type="button" className={primary} onClick={() => setAdding(true)}>
            New Schedule
          </button>
        ) : undefined
      }
    >
      <Problem message={problem} />
      {adding && (
        <ScheduleForm
          agents={agents}
          projects={projects}
          zone={zone}
          onClose={() => setAdding(false)}
          onSaved={(name) => {
            setAdding(false);
            onChanged();
            select(name);
          }}
        />
      )}

      {schedules.length === 0 && !adding ? (
        <Empty title="No schedules">
          {agents.length === 0 ? "Define an agent first." : "Nothing runs on a timer yet."}
        </Empty>
      ) : (
        <ul className={rows} aria-label="Schedules">
          {schedules.map((s) => (
            <li key={s.name} className="humagen-enter">
              <button
                type="button"
                onClick={() => select(s.name)}
                className="grid w-full grid-cols-1 items-center gap-x-6 gap-y-2 px-1 py-3 text-left transition-colors hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent @3xl:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)_minmax(0,1.2fr)_minmax(0,1fr)]"
              >
                <span className="min-w-0">
                  <span className="flex items-center gap-2">
                    <span className="truncate text-aui-base font-medium text-aui-fg">{s.name}</span>
                    {s.paused && <Chip>Paused</Chip>}
                  </span>
                  <span className="block truncate text-aui-xs text-aui-muted">{s.text}</span>
                </span>
                <span className="flex min-w-0 items-center gap-2 text-aui-sm text-aui-fg">
                  <AgentMark name={s.agent} size={12} />
                  <span className="truncate">{s.agent}</span>
                  {s.project && (
                    <span className="truncate text-aui-xs text-aui-muted">
                      in {titleIn(projects, s.project)}
                    </span>
                  )}
                </span>
                <span className="min-w-0 text-aui-sm">
                  <span className="block truncate text-aui-fg">
                    {inWords(s.expression, s.timezone)}
                  </span>
                  <span className="block truncate text-aui-xs text-aui-muted">
                    {s.paused
                      ? "Paused"
                      : s.next[0]
                        ? `Next ${when(s.next[0], s.timezone)}`
                        : "Never fires"}
                  </span>
                </span>
                <span className="min-w-0">
                  <History runs={s.recent.slice(0, 12)} />
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </Page>
  );
}

/**
 * A schedule always makes a session. Picking Slack or GitHub also posts its
 * answer there, through one connection; picking neither keeps it in the
 * session. A schedule that began sending its answer to its creator (a Weekly
 * Brief) or posting it in its project (a Weekly Update), from a preset or as
 * an older schedule did, shows that choice too, to keep or turn off; a post
 * held for the project's owners says so.
 */
function SendTo({
  draft,
  connections,
  kept,
  mine,
  set,
}: {
  draft: Schedule;
  connections: Client[];
  /** Where the schedule began sending its answer: the one it is edited from, or its preset. */
  kept?: Schedule["deliver"];
  /** A schedule the reader is making, so its creator is them. */
  mine: boolean;
  set: (patch: Partial<Schedule>) => void;
}) {
  const slack = connections.filter((c) => c.surface === "slack");
  const github = connections.filter((c) => c.surface === "github");
  const older = kept === "inbox" || kept === "project" ? kept : undefined;
  if (!slack.length && !github.length && !older) return null;
  const pool = draft.deliver === "slack" ? slack : draft.deliver === "github" ? github : [];
  const toggle = (kind: NonNullable<Schedule["deliver"]>, from: Client[]) =>
    set(
      draft.deliver === kind
        ? { deliver: undefined, deliver_client: undefined, deliver_to: undefined }
        : { deliver: kind, deliver_client: from[0]?.id, deliver_to: undefined },
    );
  const choice = `${button} gap-1.5 aria-pressed:border-aui-fg aria-pressed:text-aui-fg`;
  // An address copied from Slack becomes the channel's id; one that names no
  // channel to post in stays as it was pasted, and says why.
  const read = (text: string) => slackChannel(text, slack, draft.deliver_client);
  const enter = (text: string) => {
    const to = read(text);
    set(
      "problem" in to
        ? { deliver_to: text.trim() }
        : { deliver_to: to.channel, deliver_client: to.client },
    );
  };
  const pasted = draft.deliver === "slack" && slackRef(draft.deliver_to ?? "");
  const wrong = pasted ? read(draft.deliver_to ?? "") : undefined;
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-aui-sm text-aui-muted">{copy.alsoPost}</span>
        {slack.length > 0 && (
          <button
            type="button"
            className={choice}
            aria-pressed={draft.deliver === "slack"}
            onClick={() => toggle("slack", slack)}
          >
            <SlackIcon size={14} />
            Slack
          </button>
        )}
        {github.length > 0 && (
          <button
            type="button"
            className={choice}
            aria-pressed={draft.deliver === "github"}
            onClick={() => toggle("github", github)}
          >
            <GitHubIcon size={14} />
            GitHub
          </button>
        )}
        {older && (
          <button
            type="button"
            className={choice}
            aria-pressed={draft.deliver === older}
            onClick={() => toggle(older, [])}
          >
            {older === "project" ? copy.sendProject : mine ? copy.sendMine : copy.sendInbox}
          </button>
        )}
      </div>
      {draft.deliver === "project" && draft.agent_posts === "review" && (
        <p className="-mt-1 text-aui-xs text-aui-muted">{copy.heldForOwners}</p>
      )}
      {(draft.deliver === "slack" || draft.deliver === "github") && (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          {pool.length > 1 && (
            <Label text={copy.connection}>
              <Menu
                label={copy.connection}
                value={draft.deliver_client ?? ""}
                options={pool.map((c) => ({ value: c.id, label: c.name }))}
                onChange={(deliver_client) => set({ deliver_client })}
              />
            </Label>
          )}
          {draft.deliver === "slack" ? (
            <Label text={copy.slackChannel} hint={copy.slackChannelHint}>
              <input
                className={field}
                required
                pattern="[CG][A-Z0-9]{2,31}"
                title={copy.slackChannelHint}
                value={draft.deliver_to ?? ""}
                onChange={(e) => enter(e.target.value)}
              />
            </Label>
          ) : (
            <Label text={copy.githubIssue}>
              <input
                className={field}
                required
                pattern="[A-Za-z0-9-]+/[A-Za-z0-9._-]+#[1-9][0-9]*"
                placeholder="owner/repo#12"
                value={draft.deliver_to ?? ""}
                onChange={(e) => set({ deliver_to: e.target.value.trim() })}
              />
            </Label>
          )}
        </div>
      )}
      <Problem message={wrong && "problem" in wrong ? copy.slackProblem[wrong.problem] : null} />
    </div>
  );
}
