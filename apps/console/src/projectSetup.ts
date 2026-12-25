import { defaultCopy } from "@humagen/components";
import { useEffect, useState } from "react";
import {
  ApiError,
  api,
  type Channel,
  type Client,
  type CorpusBrief,
  coworking,
  type ProjectAction,
  type ProjectCorpora,
  type ProjectDetail,
  type ProjectView,
  type Revision,
  type ScheduleView,
} from "./api.ts";
import { PROJECT_STEPS, type ProjectStep } from "./route.ts";
import { type SchedulePreset, scheduleList } from "./schedulePresets.ts";
import type { FlowStep } from "./setupFlow.ts";
import { slackChannel, slackRef } from "./slack-ref.ts";

/*
 * What a project is set up with, read once for its page and its guide
 * (ProjectSetup.tsx), so the two never disagree on what is done.
 */

const here = defaultCopy.projects.page;

/** The project, read again as `tick` changes. `missing` once the server says there is none. */
export function useProjectDetail(name: string, tick: number) {
  const [detail, setDetail] = useState<ProjectDetail | null>(null);
  const [missing, setMissing] = useState(false);
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick is a signal to read again
  useEffect(() => {
    let live = true;
    api
      .project(name)
      .then((d) => {
        if (!live) return;
        setDetail(d);
        setMissing(false);
      })
      .catch((e) => {
        if (live && e instanceof ApiError && e.status === 404) setMissing(true);
      });
    return () => {
      live = false;
    };
  }, [name, tick]);
  return { detail, missing };
}

/**
 * The corpora the project attaches, its context, and, for whoever may change
 * them, the corpora they may attach. A server without corpora answers 404:
 * the context stays empty, with nothing to add.
 */
export function useProjectContext(name: string, tick: number, canEdit: boolean, canList: boolean) {
  const [attached, setAttached] = useState<ProjectCorpora | null>(null);
  const [read, setRead] = useState(false);
  const [corpora, setCorpora] = useState<CorpusBrief[] | null>();
  const [reads, setReads] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick and reads are signals to read again
  useEffect(() => {
    let live = true;
    api
      .projectCorpora(name)
      .then((v) => live && setAttached(v))
      .catch(() => live && setAttached(null))
      .finally(() => live && setRead(true));
    if (canEdit && canList)
      api
        .corpora()
        .then((list) => live && setCorpora(list))
        .catch(() => live && setCorpora(null));
    return () => {
      live = false;
    };
  }, [name, tick, reads, canEdit, canList]);
  return {
    attached,
    read,
    /** undefined while they are read, null where they may not be or cannot. */
    corpora: canEdit && canList ? corpora : null,
    setAttached,
    reread: () => setReads((n) => n + 1),
  };
}

/**
 * What runs in the project on a timer, each run a session here, and the
 * presets the reader may add: the project's Weekly Update, until it is made.
 */
export function useProjectSchedules(project: string, tick: number, enabled: boolean) {
  const [schedules, setSchedules] = useState<ScheduleView[] | null>(null);
  const [presets, setPresets] = useState<SchedulePreset[]>([]);
  const [reads, setReads] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick and reads are signals to read again
  useEffect(() => {
    if (!enabled) return;
    let live = true;
    scheduleList(project)
      .then((list) => {
        if (!live) return;
        setSchedules(list.schedules);
        setPresets(list.presets);
      })
      .catch(() => {
        if (!live) return;
        setSchedules([]);
        setPresets([]);
      });
    return () => {
      live = false;
    };
  }, [project, tick, reads, enabled]);
  return { schedules, presets, reread: () => setReads((n) => n + 1) };
}

export type SlackLink = Channel & { slack: NonNullable<Channel["slack"]> };

/**
 * What outside Humagen the project is linked to. Slack channels are the
 * links a project keeps today, each named with the app it comes through.
 */
export function useProjectLinks(project: string, tick: number, canReadClients: boolean) {
  const [channels, setChannels] = useState<Channel[] | null>(null);
  const [clients, setClients] = useState<Client[] | undefined>(canReadClients ? undefined : []);
  const [reads, setReads] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick and reads are signals to read again
  useEffect(() => {
    let live = true;
    coworking
      .channels(project)
      .then((list) => live && setChannels(list))
      .catch(() => live && setChannels([]));
    if (canReadClients)
      api
        .clients()
        .then((r) => live && setClients(r.clients.filter((c) => c.surface === "slack")))
        .catch(() => live && setClients([]));
    return () => {
      live = false;
    };
  }, [project, tick, reads, canReadClients]);
  const links =
    channels === null ? null : channels.filter((c): c is SlackLink => !!c.slack && !c.archived);
  return {
    links,
    clients: clients ?? [],
    read: links !== null && clients !== undefined,
    reread: () => setReads((n) => n + 1),
  };
}

/** A file the project keeps under Files. */
export type ProjectFile = Awaited<ReturnType<typeof api.memoryFiles>>["entries"][number];

/**
 * The project's own files, as Files keeps them, and whether the reader may
 * add one: undefined while they are read, null where there are none to read
 * (the workspace, a Personal project, a reader who may not read runs) or they
 * cannot be read.
 */
export function useProjectFiles(project: string, tick: number, enabled: boolean) {
  const [files, setFiles] = useState<{ entries: ProjectFile[]; canAdd: boolean } | null>();
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick is a signal to read again
  useEffect(() => {
    if (!enabled) return;
    let live = true;
    api.memoryFiles({ scope: "project-files", project }).then(
      (tree) => live && setFiles({ entries: tree.entries, canAdd: tree.can_write }),
      () => live && setFiles(null),
    );
    return () => {
      live = false;
    };
  }, [project, tick, enabled]);
  return enabled ? files : null;
}

/** The Slack channel or GitHub repository a project was made for, in words, or none. */
export function madeForOf({ made_for: made }: ProjectView): string | undefined {
  // The one that holds a workspace's or an app's others was made for no place in particular.
  const [, place] = made?.id?.split("/") ?? [];
  if (!made || !place) return undefined;
  return here.slack.madeFor(made.name || `#${place}`, made.provider);
}

/**
 * Every part of a project's setup as it is, what the reader may change of it,
 * and the steps of its guide: one for each part they may set up and that has
 * something to set. Its memories are not a step: sessions keep them as they work.
 */
export function useProjectSetup({
  name,
  project: p,
  can,
  agents,
  tick,
}: {
  name: string;
  /** Undefined while it is read. */
  project?: ProjectView;
  can: (permission: string) => boolean;
  /** The agents a schedule may ask. */
  agents: Revision[];
  tick: number;
}) {
  // What the caller may do here is their permission and their role together, as the server says.
  const may = (action: ProjectAction) => !!p?.actions.includes(action);
  const canEdit = may("edit") && p?.managed !== "file";
  const context = useProjectContext(name, tick, canEdit, can("knowledge:read"));
  const timers = useProjectSchedules(name, tick, can("schedules:read"));
  const linked = useProjectLinks(name, tick, can("clients:read"));
  // The workspace and a Personal project keep no project files.
  const files = useProjectFiles(
    name,
    tick,
    !!p && p.name !== "" && !p.personal_owner && can("runs:read"),
  );
  const canSchedule = canEdit && can("schedules:write") && agents.length > 0;
  const canLink = canEdit && can("clients:write");
  const { schedules } = timers;
  const { links } = linked;
  const attached = context.attached?.corpora ?? [];
  const made = p && madeForOf(p);

  /** Whether a part is done, or undefined where it is no step for this reader. */
  const step: Record<ProjectStep, boolean | undefined> = {
    instructions: canEdit ? !!p?.instructions?.trim() : undefined,
    // With none to pick and no right to make one, there is nothing to ask.
    context:
      context.attached &&
      context.corpora &&
      (context.corpora.length || attached.length || can("knowledge:write"))
        ? attached.length > 0
        : undefined,
    files: files?.canAdd ? files.entries.length > 0 : undefined,
    scheduled: canSchedule && can("schedules:read") ? !!schedules?.length : undefined,
    // Slack itself is connected in the workspace's own Get Started.
    references:
      canLink && (linked.clients.length || links?.length || made)
        ? !!made || !!links?.length
        : undefined,
  };
  const steps: FlowStep<ProjectStep>[] = PROJECT_STEPS.flatMap((key) => {
    const done = step[key];
    return done === undefined ? [] : [{ key, title: STEP_TITLES[key], done }];
  });
  const reading =
    !p ||
    !context.read ||
    context.corpora === undefined ||
    files === undefined ||
    (can("schedules:read") && schedules === null) ||
    !linked.read;
  return {
    may,
    canEdit,
    canSchedule,
    canLink,
    context,
    timers,
    linked,
    files,
    attached,
    made,
    steps,
    reading,
  };
}

const STEP_TITLES: Record<ProjectStep, string> = {
  instructions: here.instructions.title,
  context: here.context.title,
  files: here.files.title,
  scheduled: here.scheduled.title,
  references: here.slack.title,
};

/** What a refused save says: the server's words, or the form's own. */
export const saidOf = (e: unknown, fallback: string) =>
  e instanceof ApiError ? e.message : fallback;

/** The corpora a project attaches as they are picked, and saved as a whole from the version read. */
export function useCorporaPick({
  project,
  attached,
  corpora,
  onSaved,
  onStale,
  made,
}: {
  project: string;
  attached: ProjectCorpora;
  corpora: CorpusBrief[];
  /** One just made for the project, picked to begin with. */
  made?: string;
  onSaved: (next: ProjectCorpora) => void;
  onStale: () => void;
}) {
  const words = here.context;
  const [picked, setPicked] = useState(() => {
    const names = attached.corpora.map((c) => c.name);
    return made && !names.includes(made) && corpora.some((c) => c.name === made)
      ? [...names, made]
      : names;
  });
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  // One the project attaches that the list leaves out stays offered, so it is not dropped unseen.
  const offered: CorpusBrief[] = [
    ...corpora,
    ...attached.corpora.filter((a) => !corpora.some((c) => c.name === a.name)),
  ];
  const same =
    picked.length === attached.corpora.length &&
    picked.every((name) => attached.corpora.some((c) => c.name === name));
  const pick = (name: string, on: boolean) =>
    setPicked((now) => (on ? [...now, name] : now.filter((n) => n !== name)));
  const save = () => {
    if (saving) return;
    setSaving(true);
    setProblem(null);
    api
      .setProjectCorpora(project, attached.version, picked)
      .then(onSaved)
      .catch((err: unknown) => {
        setSaving(false);
        if (err instanceof ApiError && err.status === 409) {
          setProblem(words.stale);
          onStale();
          return;
        }
        setProblem(saidOf(err, words.failed));
      });
  };
  return { offered, picked, pick, same, save, saving, problem };
}

/**
 * A Slack channel as it is linked to the project: a project channel bound to
 * it, named for it, so a session started there is filed here. The channel is
 * its id, or an address copied from Slack, which becomes the id as it is pasted.
 */
export function useSlackLink({
  project,
  clients,
  onLinked,
}: {
  project: string;
  clients: Client[];
  onLinked: () => void;
}) {
  const words = here.slack;
  const [client, setClient] = useState(clients[0]?.id ?? "");
  const [channel, setChannel] = useState("");
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const link = () => {
    if (saving) return;
    const read = slackChannel(channel, clients, client);
    if ("problem" in read) {
      setProblem(words[read.problem]);
      return;
    }
    setSaving(true);
    setProblem(null);
    coworking
      .createChannel(project, {
        name: `slack-${read.channel.toLowerCase()}`,
        slack: { client: read.client ?? client, channel: read.channel },
      })
      .then(onLinked)
      .catch((err: unknown) => {
        setProblem(saidOf(err, words.failed));
        setSaving(false);
      });
  };
  const enter = (text: string) => {
    setChannel(text);
    if (!slackRef(text)) return;
    const read = slackChannel(text, clients, client);
    setProblem("problem" in read ? words[read.problem] : null);
    if ("problem" in read) return;
    setChannel(read.channel);
    setClient(read.client ?? client);
  };
  return { client, setClient, channel, enter, link, saving, problem };
}
