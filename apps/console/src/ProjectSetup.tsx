import { defaultCopy } from "@humagen/components";
import {
  CalendarIcon,
  DatabaseIcon,
  FileIcon,
  SlackIcon,
  UploadIcon,
  XIcon,
} from "@humagen/renderweb";
import { buttonVariants } from "@humagen/renderweb/ui/button";
import { NativeSelect, NativeSelectOption } from "@humagen/renderweb/ui/native-select";
import { type FormEvent, type ReactNode, useCallback, useEffect, useState } from "react";
import {
  ApiError,
  api,
  type Client,
  type CorpusBrief,
  type ProjectCorpora,
  type ProjectView,
  type Revision,
  type ScheduleView,
} from "./api.ts";
import { inWords } from "./cron.ts";
import {
  type SlackLink,
  saidOf,
  useCorporaPick,
  useProjectDetail,
  useProjectSetup,
  useSlackLink,
} from "./projectSetup.ts";
import { INSTRUCTIONS_LIMIT, titleOf, updateOf } from "./projects.ts";
import type { ProjectStep, Route } from "./route.ts";
import { ScheduleForm } from "./Schedules.tsx";
import {
  SetupActions,
  SetupFrame,
  SetupGroup,
  SetupItem,
  SetupPick,
  SetupScreen,
} from "./SetupScreen.tsx";
import { savedFiles } from "./savedFiles.ts";
import type { SchedulePreset } from "./schedulePresets.ts";
import { useSetupFlow } from "./setupFlow.ts";
import { button, field, Label, Problem, SkeletonRows } from "./ui.tsx";

const here = defaultCopy.projects.page;

/** A form on a screen: its parts, then its actions. */
const form = "flex min-w-0 flex-col gap-6";

/** What every screen is given to move on. */
interface Moves {
  /** On to the next step, with nothing saved. */
  onNext: () => void;
  /** Left out where the step is done: there is nothing to skip. */
  onSkip?: () => void;
  /** Something was saved: it is read back, then the guide moves on. */
  onSaved: () => void;
}

/**
 * A project's guide (DES-200), the same as Get Started's: one question a screen
 * for what every session in it is given, what runs on a timer and where it is
 * linked. Every answer may be skipped, so it ends, or is left, on the project's
 * page, where its first session starts.
 */
export function ProjectSetup({
  name,
  step,
  part,
  workspaceName,
  agents,
  can,
  zone,
  onNavigate,
  onChanged,
}: {
  /** "" is the workspace. */
  name: string;
  /** The step to open, from the address. Without it, the first not done. */
  step?: ProjectStep;
  /** The step's second screen: a schedule of the person's own. */
  part?: string;
  workspaceName: string;
  agents: Revision[];
  can: (permission: string) => boolean;
  /** The reader's saved zone, which a new schedule is read in. */
  zone?: string;
  onNavigate: (route: Route, opts?: { replace?: boolean }) => void;
  onChanged: () => void;
}) {
  const [reads, setReads] = useState(0);
  const { detail, missing } = useProjectDetail(name, reads);
  const p = detail?.project;
  const setUp = useProjectSetup({ name, project: p, can, agents, tick: reads });
  const { steps, reading, context, timers, linked, files } = setUp;

  const leave = (replace = false) => onNavigate({ page: "project", name }, { replace });
  const go = useCallback(
    (to: ProjectStep | undefined, within: string | undefined, replace: boolean) =>
      onNavigate(
        { page: "project-setup", name, ...(to && { step: to }), ...(within && { part: within }) },
        { replace },
      ),
    [name, onNavigate],
  );
  const flow = useSetupFlow<ProjectStep>({
    steps,
    reading,
    step,
    part,
    whenDone: steps[0]?.key,
    onOpen: go,
    onLeave: leave,
    onEnd: leave,
  });
  const { at, now, advance } = flow;

  // Nothing here for this reader to set up, or no such project: its page says so.
  const none = missing || (!reading && steps.length === 0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: only as that becomes known
  useEffect(() => {
    if (none) leave(true);
  }, [none]);

  const moves: Moves = {
    onNext: advance,
    onSkip: now?.done ? undefined : advance,
    onSaved: () => {
      setReads((n) => n + 1);
      onChanged();
      // One that was done already has nothing to wait for.
      if (now?.done) advance();
    },
  };

  const screen = (key: ProjectStep, project: ProjectView): ReactNode => {
    switch (key) {
      case "instructions":
        return <Instructions project={project} onStale={() => setReads((n) => n + 1)} {...moves} />;
      case "context":
        return (
          <Context
            // Read again after someone else's change, it starts from theirs.
            key={context.attached?.version}
            project={name}
            attached={context.attached as ProjectCorpora}
            corpora={context.corpora ?? []}
            onStale={context.reread}
            {...moves}
          />
        );
      case "files":
        return <Files project={name} kept={files?.entries.map((f) => f.path) ?? []} {...moves} />;
      case "scheduled":
        return (
          <Scheduled
            project={name}
            part={flow.part}
            onPart={(id) => flow.open("scheduled", id)}
            schedules={timers.schedules ?? []}
            weekly={timers.presets.find((preset) => preset.kind === "weekly_update")}
            zone={zone}
            agents={agents}
            {...moves}
          />
        );
      case "references":
        return (
          <References
            project={name}
            made={setUp.made}
            links={linked.links ?? []}
            clients={linked.clients}
            {...moves}
          />
        );
    }
  };

  return (
    <SetupFrame
      title={p && titleOf(p, workspaceName)}
      steps={reading ? [] : steps}
      at={at}
      onStep={(key) => flow.open(key)}
      onBack={flow.back}
      onLater={() => leave()}
      later={flow.left ? undefined : here.setup.close}
    >
      {reading || !p || !at ? (
        <SkeletonRows count={4} />
      ) : (
        <div key={`${at}/${flow.part ?? ""}`} data-setup={at}>
          {screen(at, p)}
        </div>
      )}
    </SetupFrame>
  );
}

/** What agents are told before they start. */
function Instructions({
  project,
  onNext,
  onSkip,
  onSaved,
  onStale,
}: Moves & { project: ProjectView; onStale: () => void }) {
  const words = here.instructions;
  const told = defaultCopy.instructionsWindow;
  const was = project.instructions ?? "";
  const [text, setText] = useState(was);
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const save = (event: FormEvent) => {
    event.preventDefault();
    if (saving) return;
    if (text.trim() === was.trim()) return onNext();
    setSaving(true);
    setProblem(null);
    api
      .updateProject(project.name, updateOf(project, { instructions: text }))
      .then(onSaved)
      .catch((e: unknown) => {
        const stale = e instanceof ApiError && e.status === 409;
        setProblem(stale ? words.stale : saidOf(e, words.notSaved));
        if (stale) onStale();
      })
      .finally(() => setSaving(false));
  };
  return (
    <SetupScreen title={words.ask} hint={project.name ? told.projectHint : told.workspaceHint}>
      <form className={form} onSubmit={save}>
        <Label text={words.title}>
          <textarea
            data-first
            className={`${field} h-auto min-h-40 py-2`}
            value={text}
            maxLength={INSTRUCTIONS_LIMIT}
            onChange={(e) => setText(e.target.value)}
          />
        </Label>
        <Problem message={problem} />
        <SetupActions
          label={saving ? here.saving : undefined}
          disabled={saving || (!text.trim() && !was)}
          onSkip={onSkip}
        />
      </form>
    </SetupScreen>
  );
}

/** The corpora agents here can search. */
function Context({
  onNext,
  onSkip,
  onSaved,
  ...pick
}: Moves & {
  project: string;
  attached: ProjectCorpora;
  corpora: CorpusBrief[];
  onStale: () => void;
}) {
  const words = here.context;
  const {
    offered,
    picked,
    pick: set,
    same,
    save,
    saving,
    problem,
  } = useCorporaPick({
    ...pick,
    onSaved,
  });
  return (
    <SetupScreen title={words.ask} hint={words.hint}>
      <form
        className={form}
        onSubmit={(event) => {
          event.preventDefault();
          if (same) onNext();
          else save();
        }}
      >
        <SetupGroup>
          {offered.map((c) => (
            <SetupItem
              key={c.name}
              choice
              name={c.title || c.name}
              hint={c.description}
              mark={<DatabaseIcon size={20} className="text-aui-muted" />}
              control={
                <input
                  type="checkbox"
                  className="size-4 shrink-0 accent-aui-accent"
                  checked={picked.includes(c.name)}
                  disabled={saving}
                  onChange={(e) => set(c.name, e.target.checked)}
                />
              }
            />
          ))}
        </SetupGroup>
        <Problem message={problem} />
        <SetupActions
          label={saving ? here.saving : undefined}
          disabled={saving || (same && picked.length === 0)}
          onSkip={onSkip}
        />
      </form>
    </SetupScreen>
  );
}

/** Files the project keeps: chosen here, and added on Continue. */
function Files({
  project,
  kept,
  onNext,
  onSkip,
  onSaved,
}: Moves & {
  project: string;
  /** The files it has, by path. */
  kept: string[];
}) {
  const words = here.files;
  const [chosen, setChosen] = useState<File[]>([]);
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const has = (file: string) => kept.some((path) => path.replace(/^\//, "") === file);
  const choose = (files: File[]) => {
    const taken = files.find((f) => has(f.name));
    setProblem(taken ? words.exists(taken.name) : null);
    const fresh = files.filter((f) => !has(f.name));
    setChosen((now) => [...now.filter((c) => !fresh.some((f) => f.name === c.name)), ...fresh]);
  };
  const add = async (event: FormEvent) => {
    event.preventDefault();
    if (saving) return;
    if (chosen.length === 0) return onNext();
    setSaving(true);
    setProblem(null);
    const at = { scope: "project-files" as const, project };
    try {
      let { version } = await api.memoryFiles(at);
      for (const file of chosen) {
        ({ version } = await savedFiles.upload(at, file, version));
        // One that is in is not sent again if a later one is refused.
        setChosen((now) => now.filter((c) => c !== file));
      }
      onSaved();
    } catch (e) {
      setProblem(saidOf(e, words.failed));
    } finally {
      setSaving(false);
    }
  };
  const mark = <FileIcon size={20} className="text-aui-muted" />;
  return (
    <SetupScreen title={words.ask} hint={words.hint}>
      <form className={form} onSubmit={add}>
        {kept.length + chosen.length > 0 && (
          <SetupGroup>
            {kept.map((path) => (
              <SetupItem key={path} name={path.replace(/^\//, "")} mark={mark} />
            ))}
            {chosen.map((f) => (
              <SetupItem
                key={f.name}
                name={f.name}
                mark={mark}
                control={
                  <button
                    type="button"
                    aria-label={words.leaveOut(f.name)}
                    title={words.leaveOut(f.name)}
                    disabled={saving}
                    className={`${buttonVariants({ variant: "ghost", size: "icon-sm" })} -my-1 -mr-2 text-aui-muted pointer-coarse:-mr-3.5`}
                    onClick={() => setChosen((now) => now.filter((c) => c !== f))}
                  >
                    <XIcon />
                  </button>
                }
              />
            ))}
          </SetupGroup>
        )}
        <label
          className={`${button} w-full cursor-pointer focus-within:outline-2 focus-within:outline-aui-accent`}
        >
          <UploadIcon />
          {words.choose}
          <input
            type="file"
            multiple
            className="sr-only"
            disabled={saving}
            onChange={(event) => {
              choose([...(event.currentTarget.files ?? [])]);
              event.currentTarget.value = "";
            }}
          />
        </label>
        <Problem message={problem} />
        <SetupActions
          label={saving ? here.saving : undefined}
          disabled={saving || kept.length + chosen.length === 0}
          onSkip={onSkip}
        />
      </form>
    </SetupScreen>
  );
}

/**
 * What runs on a timer, over two screens: the project's Weekly Update, which
 * Continue makes as the server words it, or one of the person's own, whose form
 * is the next.
 */
function Scheduled({
  project,
  part,
  onPart,
  schedules,
  weekly,
  zone,
  agents,
  onNext,
  onSkip,
  onSaved,
}: Moves & {
  project: string;
  part?: string;
  onPart: (id: string) => void;
  schedules: ScheduleView[];
  /** The Weekly Update, while the reader may add it and it is not made. */
  weekly?: SchedulePreset;
  zone?: string;
  agents: Revision[];
}) {
  const words = here.scheduled;
  const [picked, setPicked] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  if (part === "own")
    return (
      <SetupScreen title={words.askOwn} hint={words.hint}>
        <ScheduleForm
          sheet
          project={project}
          zone={zone}
          agents={agents}
          projects={[]}
          footer={(busy) => <SetupActions label={busy ? here.saving : undefined} disabled={busy} />}
          onSaved={onSaved}
        />
      </SetupScreen>
    );
  const mark = <CalendarIcon size={20} className="text-aui-muted" />;
  const next = (event: FormEvent) => {
    event.preventDefault();
    if (saving) return;
    if (picked === "own") return onPart("own");
    if (picked !== "weekly" || !weekly) return onNext();
    setSaving(true);
    setProblem(null);
    const made = weekly.schedule;
    api
      .createSchedule({ ...made, timezone: made.timezone ?? (zone || undefined) })
      .then(onSaved)
      .catch((e: unknown) => setProblem(saidOf(e, words.failed)))
      .finally(() => setSaving(false));
  };
  return (
    <SetupScreen title={words.ask} hint={words.hint}>
      <form className={form} onSubmit={next}>
        {schedules.length > 0 && (
          <SetupGroup label={words.title}>
            {schedules.map((s) => (
              <SetupItem
                key={s.name}
                name={s.description || s.name}
                hint={inWords(s.expression, s.timezone)}
                mark={mark}
              />
            ))}
          </SetupGroup>
        )}
        <SetupGroup label={schedules.length > 0 ? words.another : undefined}>
          {weekly && (
            <SetupPick
              group="schedule"
              value="weekly"
              name={words.weeklyUpdate}
              hint={words.weeklyHint(inWords(weekly.schedule.expression, ""))}
              mark={mark}
              picked={picked}
              onPick={setPicked}
            />
          )}
          <SetupPick
            group="schedule"
            value="own"
            name={words.own}
            hint={words.ownHint}
            mark={mark}
            picked={picked}
            onPick={setPicked}
          />
        </SetupGroup>
        <Problem message={problem} />
        <SetupActions
          label={saving ? here.saving : undefined}
          disabled={saving || (!picked && schedules.length === 0)}
          onSkip={onSkip}
        />
      </form>
    </SetupScreen>
  );
}

/** The Slack channels whose sessions are kept here. */
function References({
  project,
  made,
  links,
  clients,
  onNext,
  onSkip,
  onSaved,
}: Moves & {
  project: string;
  /** The place the project was made for, in words. */
  made?: string;
  links: SlackLink[];
  clients: Client[];
}) {
  const words = here.slack;
  const { client, setClient, channel, enter, link, saving, problem } = useSlackLink({
    project,
    clients,
    onLinked: onSaved,
  });
  const nameOf = (id: string) => clients.find((c) => c.id === id)?.name || id;
  const mark = <SlackIcon size={20} />;
  const any = !!made || links.length > 0;
  return (
    <SetupScreen title={words.ask} hint={words.hint}>
      <form
        className={form}
        onSubmit={(event) => {
          event.preventDefault();
          if (channel.trim()) link();
          else onNext();
        }}
      >
        {any && (
          <SetupGroup>
            {made && <SetupItem name={made} hint={words.madeHint} />}
            {links.map((c) => (
              <SetupItem
                key={c.name}
                name={words.via(c.slack.channel, nameOf(c.slack.client))}
                mark={mark}
              />
            ))}
          </SetupGroup>
        )}
        {clients.length > 0 && (
          <div className="flex flex-col gap-3">
            {/* With one app there is nothing to choose. */}
            {clients.length > 1 && (
              <Label text={words.client}>
                <NativeSelect
                  value={client}
                  disabled={saving}
                  onChange={(e) => setClient(e.target.value)}
                >
                  {clients.map((c) => (
                    <NativeSelectOption key={c.id} value={c.id}>
                      {c.name || c.id}
                    </NativeSelectOption>
                  ))}
                </NativeSelect>
              </Label>
            )}
            <Label text={words.channel} hint={words.channelHint}>
              <input
                data-first
                className={`${field} font-aui-mono`}
                value={channel}
                autoComplete="off"
                spellCheck={false}
                disabled={saving}
                onChange={(e) => enter(e.target.value)}
              />
            </Label>
          </div>
        )}
        <Problem message={problem} />
        <SetupActions
          label={saving ? here.saving : undefined}
          disabled={saving || (!channel.trim() && !any)}
          onSkip={onSkip}
        />
      </form>
    </SetupScreen>
  );
}
