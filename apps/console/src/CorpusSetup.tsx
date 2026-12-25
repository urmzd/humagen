import { defaultCopy } from "@humagen/components";
import { DatabaseIcon, UserIcon, UsersIcon } from "@humagen/renderweb";
import {
  type FormEvent,
  type ReactNode,
  useCallback,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import {
  ApiError,
  api,
  type CatalogConnectorView,
  type Corpus,
  type CorpusHit,
  type CorpusMemberRef,
  type Revision,
  type Source,
} from "./api.ts";
import { BigQueryConnection } from "./BigQueryConnection.tsx";
import { agentShown } from "./branding.ts";
import { ConnectSource } from "./ConnectSource.tsx";
import {
  ChosenReaders,
  conflict,
  draftOf,
  LoginForm,
  message,
  NEW_SOURCES,
  type NewSource,
  ProviderMark,
  personTokens,
  providerLabel,
  refusal,
  SnowflakeSetup,
  startBigQueryLogin,
  useDirectory,
} from "./CorpusForms.tsx";
import {
  type CorpusLabel,
  holds,
  LABELS,
  nameFromTitle,
  nameOf,
  providerOfSource,
  type ReaderMode,
  readersOf,
  titleOf,
} from "./corpora.ts";
import { canSearch, grantTo, searchers, updatesEnd } from "./corpusAgents.ts";
import { CORPUS_STEPS, type CorpusStep, type Route } from "./route.ts";
import { SetupFiles } from "./SetupFiles.tsx";
import {
  SetupActions,
  SetupFrame,
  SetupGroup,
  SetupItem,
  SetupPick,
  SetupScreen,
} from "./SetupScreen.tsx";
import { type FlowStep, useSetupFlow } from "./setupFlow.ts";
import { addTextFiles } from "./sourceUpload.ts";
import { AgentMark, button, Empty, field, Label, Problem, SkeletonRows } from "./ui.tsx";

const all = defaultCopy.corpora;
const words = all.setup;
const form = "flex min-w-0 flex-col gap-6";
const checkbox = "size-4 shrink-0 accent-aui-accent";

/** What every screen is given: the knowledge base as saved, and the ways on. */
interface Moves {
  corpus: Corpus;
  /** It was saved: kept as it is now, and on to the next step. */
  onSaved: (next: Corpus) => void;
  /** Left out where the step is done: there is nothing to skip. */
  onSkip?: () => void;
  /** Someone else changed it: read again. */
  onStale: () => void;
}

/** One screen's save: what is under way, and why it was refused. */
function useSave(onStale: () => void, fallback?: (e: unknown) => string) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const run = async (save: () => Promise<void>) => {
    if (busy) return;
    setBusy(true);
    setProblem(null);
    try {
      await save();
    } catch (e) {
      setProblem(conflict(e) ? all.changed : (fallback?.(e) ?? message(e)));
      if (conflict(e)) onStale();
    } finally {
      setBusy(false);
    }
  };
  return { busy, problem, setProblem, run };
}

/**
 * The guide that makes a knowledge base (DES-200), one question a screen: its
 * name, who reads it, how sensitive it is, what it searches, which agents use
 * it, then a search to see it work. The first Continue makes it, so leaving
 * keeps what was answered and its page picks the guide up again. Opened from a
 * project's guide, it ends there, with the new one picked.
 */
export function CorpusSetup({
  name,
  step,
  part,
  project,
  sources,
  agents,
  can,
  onNavigate,
  onSourcesChanged,
  onAgentsChanged,
}: {
  /** The knowledge base being set up; absent until it is named. */
  name?: string;
  /** The step to open, from the address. Without it, the first not done. */
  step?: CorpusStep;
  /** The step's second screen: what it connects. */
  part?: string;
  /** The project whose guide opened this one; "" is the workspace. */
  project?: string;
  sources: Source[];
  agents: Revision[];
  can: (permission: string) => boolean;
  onNavigate: (route: Route, opts?: { replace?: boolean }) => void;
  onSourcesChanged: () => void;
  onAgentsChanged: () => void;
}) {
  const [corpus, setCorpus] = useState<Corpus>();
  const [missing, setMissing] = useState(false);
  // An answer that is also how things start, such as Only me, is done once Continue took it.
  const [answered, setAnswered] = useState<CorpusStep[]>([]);
  const read = useCallback(() => {
    if (!name) return;
    api.corpus(name).then(setCorpus, () => setMissing(true));
  }, [name]);
  // One just made here is kept as it was answered.
  // biome-ignore lint/correctness/useExhaustiveDependencies: only as the name changes
  useEffect(() => {
    if (corpus?.name !== name) read();
  }, [name]);

  const leave = (replace = false) =>
    onNavigate(
      project !== undefined
        ? { page: "project-setup", name: project, step: "context", ...(name && { part: name }) }
        : name && !missing
          ? { page: "corpus", name, tab: "sources" }
          : { page: "files", kind: "knowledge" },
      { replace },
    );
  // Only its owner sets one up; its page shows anyone else what it holds.
  const none = missing || !can("knowledge:write") || corpus?.mine === false;
  // biome-ignore lint/correctness/useExhaustiveDependencies: only as that becomes known
  useEffect(() => {
    if (none) leave(true);
  }, [none]);

  const usable = searchers(agents);
  const done: Record<CorpusStep, boolean> = {
    name: !!corpus,
    readers: answered.includes("readers") || !!corpus?.readers.length,
    label:
      answered.includes("label") || (!!corpus?.label && corpus.label !== ("internal" as string)),
    sources: !!corpus?.members.length,
    agents: !!corpus?.agents?.length,
    search: answered.includes("search"),
  };
  const steps: FlowStep<CorpusStep>[] = CORPUS_STEPS.filter(
    (key) =>
      // Nobody to give it to, or nothing in it to find.
      (key !== "agents" || usable.length > 0) && (key !== "search" || done.sources),
  ).map((key) => ({ key, title: words[key].title, done: done[key] }));

  const go = useCallback(
    (to: CorpusStep | undefined, within: string | undefined, replace: boolean) =>
      onNavigate(
        {
          page: "corpus-setup",
          ...(name && { name }),
          ...(name && to && { step: to }),
          ...(name && within && { part: within }),
          ...(project !== undefined && { project }),
        },
        { replace },
      ),
    [name, project, onNavigate],
  );
  const flow = useSetupFlow<CorpusStep>({
    steps,
    // On its way out, it opens no step.
    reading: none || (!!name && !corpus),
    // Nothing else can be asked before it is made.
    step: name ? step : "name",
    part,
    whenDone: "name",
    stays: true,
    onOpen: go,
    onLeave: leave,
    onEnd: leave,
  });
  const { at, now, advance } = flow;

  const moves = corpus && {
    corpus,
    onSkip: now?.done ? undefined : advance,
    onStale: read,
    onSaved: (next: Corpus) => {
      setCorpus(next);
      if (at) setAnswered((was) => [...was, at]);
      advance();
    },
  };
  const added = (next: Corpus) => {
    setCorpus(next);
    onSourcesChanged();
    flow.open("sources");
  };

  const screen = (key: CorpusStep): ReactNode => {
    if (key === "name" || !moves)
      return (
        <Name
          corpus={corpus}
          onStale={read}
          onSaved={(next) => {
            if (corpus) return moves?.onSaved(next);
            setCorpus(next);
            // Made: its address takes this screen's place, so Back does not make another.
            onNavigate(
              {
                page: "corpus-setup",
                name: next.name,
                step: "readers",
                ...(project !== undefined && { project }),
              },
              { replace: true },
            );
          }}
        />
      );
    switch (key) {
      case "readers":
        return <Readers project={project} {...moves} />;
      case "label":
        return <Sensitivity {...moves} />;
      case "sources":
        return NEW_SOURCES.includes(flow.part as NewSource) ? (
          <NewSourceScreen
            provider={flow.part as NewSource}
            sources={sources}
            onAdded={added}
            {...moves}
          />
        ) : (
          <Sources sources={sources} onPart={(to) => flow.open("sources", to)} {...moves} />
        );
      case "agents":
        return (
          <Agents
            agents={usable}
            canEdit={can("agents:write")}
            onAgentsChanged={onAgentsChanged}
            {...moves}
          />
        );
      case "search":
        return <TrySearch {...moves} />;
    }
  };

  const shown = corpus || !name;
  return (
    <SetupFrame
      title={corpus && titleOf(corpus)}
      steps={corpus ? steps : []}
      at={at}
      onStep={(key) => flow.open(key)}
      onBack={flow.back}
      onLater={() => leave()}
      later={flow.left ? undefined : words.close}
    >
      {!shown || !at ? (
        <SkeletonRows count={4} />
      ) : (
        <div key={`${at}/${flow.part ?? ""}`} data-setup={at}>
          {screen(at)}
        </div>
      )}
    </SetupFrame>
  );
}

/** What it is called. Continue makes it, for its owner alone until the next screen says who else. */
function Name({
  corpus,
  onSaved,
  onStale,
}: Pick<Moves, "onSaved" | "onStale"> & { corpus?: Corpus }) {
  const was = { title: corpus ? titleOf(corpus) : "", about: corpus?.description ?? "" };
  const [title, setTitle] = useState(was.title);
  const [about, setAbout] = useState(was.about);
  const { busy, problem, run } = useSave(onStale, (e) =>
    e instanceof ApiError ? e.message : words.name.failed,
  );
  const save = (event: FormEvent) => {
    event.preventDefault();
    void run(async () => {
      const said = { title: title.trim(), description: about.trim() };
      if (corpus) {
        const same = said.title === was.title && said.description === was.about;
        return onSaved(
          same ? corpus : await api.updateCorpus(corpus.name, { ...said, version: corpus.version }),
        );
      }
      // A name never changes and is one of a kind; a title with no letter or
      // digit a name can hold, or one already taken, is given a suffix.
      const base = nameFromTitle(said.title);
      const make = (name: string) => api.createCorpus({ name, ...said, readers: [] });
      const other = `${base.slice(0, 50) || "knowledge"}-${Math.random().toString(36).slice(2, 8)}`;
      onSaved(
        await (base
          ? make(base).catch((e: unknown) => {
              if (conflict(e)) return make(other);
              throw e;
            })
          : make(other)),
      );
    });
  };
  return (
    <SetupScreen title={words.name.ask} hint={words.name.hint}>
      <form className={form} onSubmit={save}>
        <div className="flex flex-col gap-3">
          <Label text={words.name.label}>
            <input
              data-first
              className={field}
              required
              maxLength={120}
              placeholder={words.name.example}
              value={title}
              onChange={(e) => setTitle(e.target.value)}
            />
          </Label>
          <Label text={words.name.about}>
            <input
              className={field}
              maxLength={500}
              value={about}
              onChange={(e) => setAbout(e.target.value)}
            />
          </Label>
        </div>
        <Problem message={problem} />
        <SetupActions label={busy ? words.saving : undefined} disabled={busy || !title.trim()} />
      </form>
    </SetupScreen>
  );
}

/** Who may read it. Made for a project, it starts with that project's people. */
function Readers({ corpus, project, onSaved, onStale }: Moves & { project?: string }) {
  const group = useId();
  const directory = useDirectory();
  const [value, setValue] = useState(() => {
    const now = draftOf(corpus);
    if (corpus.readers.length > 0 || project === undefined) return now;
    return project
      ? { ...now, mode: "chosen" as const, projects: [project] }
      : { ...now, mode: "workspace" as const };
  });
  const { busy, problem, run } = useSave(onStale);
  const choices: [ReaderMode, string, string, ReactNode][] = [
    ["me", all.form.onlyMe, words.readers.me, <UserIcon key="me" size={20} />],
    ["workspace", all.form.workspace, words.readers.workspace, <UsersIcon key="all" size={20} />],
    ["chosen", all.form.chosen, words.readers.chosen, <UsersIcon key="some" size={20} />],
  ];
  const nobody = value.mode === "chosen" && value.people.length + value.projects.length === 0;
  return (
    <SetupScreen title={words.readers.ask} hint={words.readers.hint}>
      <form
        className={form}
        onSubmit={(event) => {
          event.preventDefault();
          void run(async () =>
            onSaved(
              await api.updateCorpus(corpus.name, {
                readers: readersOf(value.mode, value.people, value.projects),
                version: corpus.version,
              }),
            ),
          );
        }}
      >
        <SetupGroup>
          {choices.map(([mode, label, hint, mark]) => (
            <SetupPick
              key={mode}
              group={group}
              value={mode}
              name={label}
              hint={hint}
              mark={<span className="text-aui-muted">{mark}</span>}
              picked={value.mode}
              onPick={() => setValue({ ...value, mode })}
            />
          ))}
        </SetupGroup>
        {value.mode === "chosen" && (
          <ChosenReaders
            value={value}
            onChange={setValue}
            directory={directory}
            named={personTokens(corpus)}
          />
        )}
        <Problem message={problem} />
        <SetupActions label={busy ? words.saving : undefined} disabled={busy || nobody} />
      </form>
    </SetupScreen>
  );
}

/** Where answers from it may appear. */
function Sensitivity({ corpus, onSaved, onStale }: Moves) {
  const group = useId();
  const [label, setLabel] = useState<CorpusLabel>((corpus.label as CorpusLabel) || "internal");
  const [purpose, setPurpose] = useState(corpus.purpose ?? "");
  const { busy, problem, run } = useSave(onStale, (e) => refusal(e, label));
  const restricted = label === "restricted";
  return (
    <SetupScreen title={words.label.ask}>
      <form
        className={form}
        onSubmit={(event) => {
          event.preventDefault();
          void run(async () =>
            onSaved(
              await api.updateCorpus(corpus.name, {
                label,
                ...(restricted ? { purpose: purpose.trim() } : {}),
                version: corpus.version,
              }),
            ),
          );
        }}
      >
        <SetupGroup>
          {LABELS.map((l) => (
            <SetupPick
              key={l}
              group={group}
              value={l}
              name={all.labels[l]}
              hint={words.label[l]}
              picked={label}
              onPick={() => setLabel(l)}
            />
          ))}
        </SetupGroup>
        {restricted && (
          <Label text={all.labels.purpose} hint={all.labels.purposeHint}>
            <input
              className={field}
              required
              maxLength={500}
              value={purpose}
              onChange={(e) => setPurpose(e.target.value)}
            />
          </Label>
        )}
        <Problem message={problem} />
        <SetupActions
          label={busy ? words.saving : undefined}
          disabled={busy || (restricted && !purpose.trim())}
        />
      </form>
    </SetupScreen>
  );
}

const keyOf = (m: CorpusMemberRef) => `${m.kind}:${m.name}`;

/** What it searches: what the workspace has already, ticked, and more to add on a screen of its own. */
function Sources({
  corpus,
  sources,
  onPart,
  onSaved,
  onSkip,
  onStale,
}: Moves & { sources: Source[]; onPart: (provider: NewSource) => void }) {
  const [connectors, setConnectors] = useState<CatalogConnectorView[]>([]);
  useEffect(() => {
    let live = true;
    api.catalog().then(
      (page) => live && setConnectors(page.connectors ?? []),
      () => {},
    );
    return () => {
      live = false;
    };
  }, []);
  const offered: (CorpusMemberRef & { provider?: string })[] = [
    ...sources.map((s) => ({
      kind: "source" as const,
      name: s.name,
      provider: providerOfSource(s),
    })),
    ...connectors.map((c) => ({ kind: "catalog" as const, name: c.name, provider: c.system })),
  ];
  // One it holds that is not listed yet, such as one just added, is still shown.
  for (const m of corpus.members)
    if (m.name && !offered.some((o) => keyOf(o) === keyOf(m))) offered.push(m);
  const held = corpus.members.filter((m) => m.name).map(keyOf);
  const [picked, setPicked] = useState(held);
  const { busy, problem, run } = useSave(onStale);
  return (
    <SetupScreen
      title={words.sources.ask}
      hint={offered.length > 0 ? words.sources.hint : undefined}
    >
      <form
        className={form}
        onSubmit={(event) => {
          event.preventDefault();
          void run(async () => {
            let next = corpus;
            for (const m of offered) {
              const ref = { kind: m.kind, name: m.name };
              const on = picked.includes(keyOf(m));
              if (on && !holds(next, ref)) next = await api.addCorpusMember(corpus.name, ref);
              if (!on && holds(next, ref)) next = await api.removeCorpusMember(corpus.name, ref);
            }
            onSaved(next);
          });
        }}
      >
        {offered.length > 0 && (
          <SetupGroup label={words.sources.here}>
            {offered.map((m) => (
              <SetupItem
                key={keyOf(m)}
                choice
                name={m.name}
                hint={m.provider && providerLabel(m.provider)}
                mark={<ProviderMark provider={m.provider ?? "manual"} />}
                control={
                  <input
                    type="checkbox"
                    className={checkbox}
                    checked={picked.includes(keyOf(m))}
                    disabled={busy}
                    onChange={(e) =>
                      setPicked((was) =>
                        e.target.checked ? [...was, keyOf(m)] : was.filter((k) => k !== keyOf(m)),
                      )
                    }
                  />
                }
              />
            ))}
          </SetupGroup>
        )}
        <SetupGroup label={offered.length > 0 ? words.sources.more : undefined}>
          {NEW_SOURCES.map((p) => {
            const label = p === "manual" ? words.sources.yours : providerLabel(p);
            return (
              <SetupItem
                key={p}
                name={label}
                mark={<ProviderMark provider={p} />}
                control={
                  <button
                    type="button"
                    className={button}
                    aria-label={words.sources.connectOne(label)}
                    disabled={busy}
                    onClick={() => onPart(p)}
                  >
                    {words.sources.connect}
                  </button>
                }
              />
            );
          })}
        </SetupGroup>
        <Problem message={problem} />
        <SetupActions
          label={busy ? words.saving : undefined}
          disabled={busy || picked.length === 0}
          onSkip={onSkip}
        />
      </form>
    </SetupScreen>
  );
}

/** One new source: its files, or what connects it. Once it is in, the list shows it ticked. */
function NewSourceScreen({
  provider,
  corpus,
  sources,
  onAdded,
  onStale,
}: Moves & { provider: NewSource; sources: Source[]; onAdded: (next: Corpus) => void }) {
  const [files, setFiles] = useState<File[]>([]);
  // A warehouse is in once it is saved; then the owner's own login to it.
  const [warehouse, setWarehouse] = useState<Corpus>();
  const { busy, problem, setProblem, run } = useSave(onStale);
  const add = (ref: CorpusMemberRef, then: (next: Corpus) => void = onAdded) =>
    run(async () => then(await api.addCorpusMember(corpus.name, ref)));
  const free = (base: string) => {
    let name = base.slice(0, 36);
    for (let n = 2; sources.some((s) => s.name === name); n++) name = `${base.slice(0, 36)}-${n}`;
    return name;
  };
  const actions = (saving: boolean) => (
    <SetupActions label={saving || busy ? words.saving : undefined} disabled={saving || busy} />
  );
  // Files that could not be read are said once the rest are in, before moving on.
  const left = useRef<Corpus>(undefined);
  if (provider === "manual")
    return (
      <SetupScreen title={words.sources.files} hint={words.sources.filesHint}>
        <form
          className={form}
          onSubmit={(event) => {
            event.preventDefault();
            if (left.current) return onAdded(left.current);
            void run(async () => {
              const name = free(nameOf(all.add.uploadName(corpus.name)));
              await api.createSource(name, "");
              const skipped = await addTextFiles(name, files);
              const next = await api.addCorpusMember(corpus.name, { kind: "source", name });
              if (skipped.length === 0) return onAdded(next);
              left.current = next;
              setProblem(words.sources.skipped(skipped.join(". ")));
            });
          }}
        >
          <SetupFiles
            chosen={files}
            saving={busy || !!left.current}
            onChoose={(more) =>
              setFiles((was) => [
                ...was.filter((f) => !more.some((m) => m.name === f.name)),
                ...more,
              ])
            }
            onLeaveOut={(file) => setFiles((was) => was.filter((f) => f !== file))}
          />
          <Problem message={problem} />
          <SetupActions
            label={busy ? words.saving : undefined}
            disabled={busy || files.length === 0}
          />
        </form>
      </SetupScreen>
    );
  const label = providerLabel(provider);
  const name = warehouse?.members.at(-1)?.name;
  return (
    <SetupScreen
      title={provider === "snowflake" && name ? all.login.title(name) : words.sources.from(label)}
    >
      <div className={form}>
        <Problem message={problem} />
        {provider === "snowflake" ? (
          warehouse && name ? (
            <LoginForm connector={name} onSaved={() => onAdded(warehouse)} footer={actions} />
          ) : (
            <SnowflakeSetup
              corpus={corpus.name}
              onCreated={(connector) => add({ kind: "catalog", name: connector }, setWarehouse)}
              footer={actions}
            />
          )
        ) : provider === "bigquery" ? (
          <>
            <BigQueryConnection
              canWrite
              onSaved={(connector) => void add({ kind: "catalog", name: connector }, setWarehouse)}
              onAuthorize={() => startBigQueryLogin(setProblem)}
            />
            {warehouse && <SetupActions onNext={() => onAdded(warehouse)} />}
          </>
        ) : (
          <ConnectSource
            initialProvider={provider}
            initialName={free(nameOf(`${corpus.name}-${provider}`))}
            onCreated={(source) => void add({ kind: "source", name: source })}
            footer={actions}
          />
        )}
      </div>
    </SetupScreen>
  );
}

/** Which agents search it. One that cannot search yet is given the tool as it is picked. */
function Agents({
  corpus,
  agents,
  canEdit,
  onAgentsChanged,
  onSaved,
  onSkip,
  onStale,
}: Moves & { agents: Revision[]; canEdit: boolean; onAgentsChanged: () => void }) {
  const [picked, setPicked] = useState(corpus.agents ?? []);
  const { busy, problem, run } = useSave(onStale, (e) =>
    e instanceof ApiError ? refusal(e, corpus.label) : words.agents.failed,
  );
  // What picking one does is the group's label, not a line on each (DES-199).
  const labelOf = (agent: Revision) =>
    canSearch(agent)
      ? words.agents.ready
      : !canEdit
        ? words.agents.needsAdmin
        : updatesEnd(agent)
          ? words.agents.builtIn
          : words.agents.given;
  const groups = [
    words.agents.ready,
    words.agents.given,
    words.agents.builtIn,
    words.agents.needsAdmin,
  ]
    .map((label) => [label, agents.filter((a) => labelOf(a) === label)] as const)
    .filter(([, rows]) => rows.length > 0);
  return (
    <SetupScreen title={words.agents.ask}>
      <form
        className={form}
        onSubmit={(event) => {
          event.preventDefault();
          void run(async () =>
            onSaved(await grantTo(corpus, picked, { agents, canEdit, changed: onAgentsChanged })),
          );
        }}
      >
        {groups.map(([label, rows]) => (
          <SetupGroup key={label} label={label}>
            {rows.map(({ spec: { name } }) => (
              <SetupItem
                key={name}
                choice
                name={agentShown(name)}
                mark={<AgentMark name={name} size={24} />}
                control={
                  <input
                    type="checkbox"
                    className={checkbox}
                    checked={picked.includes(name)}
                    disabled={busy}
                    onChange={(e) =>
                      setPicked((was) =>
                        e.target.checked ? [...was, name] : was.filter((n) => n !== name),
                      )
                    }
                  />
                }
              />
            ))}
          </SetupGroup>
        ))}
        <Problem message={problem} />
        <SetupActions
          label={busy ? words.saving : undefined}
          disabled={busy || (picked.length === 0 && !corpus.agents?.length)}
          onSkip={onSkip}
        />
      </form>
    </SetupScreen>
  );
}

/** A search, as an agent makes it: the one button searches, then finishes. */
function TrySearch({ corpus, onSaved, onSkip, onStale }: Moves) {
  const [text, setText] = useState("");
  const [found, setFound] = useState<{ q: string; hits: CorpusHit[] }>();
  const { busy, problem, run } = useSave(onStale, () => all.search.failed);
  const q = text.trim();
  // The words were searched already, so there is nothing left but to go.
  const looked = !!found && found.q === q;
  return (
    <SetupScreen title={words.search.ask} hint={words.search.hint}>
      <form
        className={form}
        onSubmit={(event) => {
          event.preventDefault();
          if (looked) return onSaved(corpus);
          void run(async () =>
            setFound({ q, hits: (await api.searchCorpus(corpus.name, q)).hits }),
          );
        }}
      >
        <Label text={words.search.label}>
          <input
            data-first
            className={field}
            maxLength={1000}
            value={text}
            onChange={(e) => setText(e.target.value)}
          />
        </Label>
        <div aria-live="polite" className="empty:hidden">
          {looked &&
            (found.hits.length === 0 ? (
              <Empty inline title={words.search.none} />
            ) : (
              <SetupGroup>
                {found.hits.slice(0, 3).map((hit) => (
                  <SetupItem
                    key={`${hit.member.kind}:${hit.member.name}:${hit.document_id ?? hit.title}:${hit.index ?? 0}`}
                    name={hit.title}
                    hint={<span className="line-clamp-2">{hit.text}</span>}
                  />
                ))}
              </SetupGroup>
            ))}
        </div>
        <Problem message={problem} />
        <SetupActions
          label={busy ? all.search.searching : looked ? words.search.finish : words.search.action}
          disabled={busy || !q}
          onSkip={looked ? undefined : onSkip}
        />
      </form>
    </SetupScreen>
  );
}
