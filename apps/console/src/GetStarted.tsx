import { defaultCopy } from "@humagen/components";
import { CheckIcon, ChevronDownIcon } from "@humagen/renderweb";
import { NativeSelect, NativeSelectOption } from "@humagen/renderweb/ui/native-select";
import { type FormEvent, type ReactNode, useEffect, useId, useRef, useState } from "react";
import { Step } from "./AgentIntegrations.tsx";
import {
  ApiError,
  api,
  type Me,
  type ModelProviderKind,
  type Policy,
  type Preferences,
  type StoreAgent,
  type StorePackage,
} from "./api.ts";
import { agentShown, titled } from "./branding.ts";
import { bringsWith, canAdd, partOf } from "./builtin.ts";
import { follow } from "./cards.tsx";
import { forgetConfiguredProviders, ProviderMark } from "./ModelChain.tsx";
import { type Editing, HOSTED, ProviderForm } from "./ProviderForm.tsx";
import type { DataGuard, IdentitySource } from "./providerApi.ts";
import { href, type Route, type SetupStep } from "./route.ts";
import { SetupIntegrations } from "./SetupIntegrations.tsx";
import { SetupProgress } from "./SetupTip.tsx";
import { noteSetupLeft } from "./settingsLinks.tsx";
import { FIRST_ANSWER, useSetup } from "./setupSteps.ts";
import {
  button,
  dollars,
  Empty,
  field,
  Label,
  Page,
  Problem,
  primary,
  SkeletonRows,
} from "./ui.tsx";
import { SPEND_DRAFT } from "./usage.ts";

const words = defaultCopy.getStarted;
const store = defaultCopy.agentStore;

/** Quiet text, no underline, a full hit area on touch: a step's way elsewhere. */
const quietAction =
  "inline-flex min-h-9 pointer-coarse:min-h-11 items-center rounded-aui px-2 text-aui-sm text-aui-muted transition-colors hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent motion-reduce:transition-none";

/** Rows on hairlines in one box, as a step's choices are listed. */
const choiceList =
  "flex flex-col divide-y divide-aui-border rounded-aui-lg border border-aui-border";
/** A step's one line and its action. The step is already in a box, so this draws none. */
const box = "flex flex-col gap-3";
/** The numbered parts of a choice's form, under the choice. */
const stepList = "flex flex-col divide-y divide-aui-border border-aui-border border-t";

/** A link to another page, followed in place on a plain click. */
function PageLink({
  to,
  onNavigate,
  className,
  children,
}: {
  to: Route;
  onNavigate?: (route: Route) => void;
  className: string;
  children: ReactNode;
}) {
  return (
    <a
      href={href(to)}
      className={className}
      onClick={(event) => follow(event, onNavigate && (() => onNavigate(to)))}
    >
      {children}
    </a>
  );
}

/** The providers a first workspace starts on, each with where its keys are made. */
const PROVIDERS: { kind: ModelProviderKind; name: string; keys: string }[] = [
  { kind: "anthropic", name: "Anthropic", keys: "https://console.anthropic.com/settings/keys" },
  { kind: "openai", name: "OpenAI", keys: "https://platform.openai.com/api-keys" },
  { kind: "google", name: "Google", keys: "https://aistudio.google.com/apikey" },
];

/** How a provider is named: Anthropic, OpenAI and Google by their own names. */
const providerTitle = (name: string) =>
  PROVIDERS.find((p) => p.kind === name)?.name ?? titled(name);

/**
 * Get Started (RFC 0019, DES-174): the guide a new person follows to a first
 * answer, then to a workspace of their own, on one page. Each step is worked
 * out from the workspace as it is (setupSteps.ts) and shown only to someone
 * who may take it. One is open at a time, the first not done, and finishing
 * it opens the next. Do This Later leads to New and stops the guide opening
 * by itself; the sidebar's tip (SetupTip.tsx) keeps the way back.
 */
export function GetStarted({
  me,
  step,
  onNavigate,
  onAgentsChanged,
  onPrefs,
}: {
  me: Me;
  /** The step to open, from the address. Without it, the first not done. */
  step?: SetupStep;
  onNavigate?: (route: Route) => void;
  onAgentsChanged?: () => void;
  /** Your name saved the person's preferences: the rest of the console shows the name. */
  onPrefs?: (next: Preferences) => void;
}) {
  const { reading, unsure, steps, changed, setPrefs, facts } = useSetup(me);
  const next = steps.find((s) => !s.done);

  // Undefined until the person or the address chooses; null when they closed it.
  const [chosen, setChosen] = useState<SetupStep | null | undefined>(step);
  useEffect(() => {
    if (step) setChosen(step);
  }, [step]);
  const listed = steps.some((s) => s.key === chosen);
  const open = chosen === null ? undefined : listed ? chosen : next?.key;
  // The step taken here moves on to the next by itself; one opened again, done, stays.
  const was = useRef<{ key?: SetupStep; done?: boolean }>({});
  const now = steps.find((s) => s.key === open);
  useEffect(() => {
    if (reading) return;
    const before = was.current;
    was.current = { key: now?.key, done: now?.done };
    if (now?.done && before.key === now.key && before.done === false && next) setChosen(next.key);
  }, [reading, now?.key, now?.done, next]);

  const done = steps.filter((s) => s.done).length;
  const leave = () => {
    noteSetupLeft();
    onNavigate?.({ page: "new" });
  };
  const body = (key: SetupStep): ReactNode => {
    switch (key) {
      case "name":
        return (
          facts.prefs && (
            <YourName
              prefs={facts.prefs}
              suggested={me.suggested_name}
              onSaved={(saved) => {
                setPrefs(saved);
                onPrefs?.(saved);
                changed();
              }}
            />
          )
        );
      case "provider": {
        const answered = steps.find((s) => s.key === "provider")?.done;
        return answered && facts.provider ? (
          <Line
            text={words.provider.answers(providerTitle(facts.provider))}
            mark={<ProviderMark provider={facts.provider} size={20} />}
          >
            <PageLink
              to={{ page: "settings", section: "providers" }}
              onNavigate={onNavigate}
              className={quietAction}
            >
              {words.change}
            </PageLink>
          </Line>
        ) : (
          <ProviderPick
            found={facts.providers?.key_refs ?? []}
            sources={facts.providers?.identity_sources ?? []}
            guard={facts.providers?.guard}
            taken={(facts.providers?.workspace ?? []).map((m) => m.name)}
            problem={facts.ready?.cause === "key_unreadable" ? words.provider.unreadable : null}
            onSaved={changed}
          />
        );
      }
      case "session":
        return (
          <ul aria-label={words.session.title} className={choiceList}>
            {words.session.asks.map((ask) => {
              const to: Route = { page: "new", ask };
              return (
                <li key={ask}>
                  <PageLink
                    to={to}
                    onNavigate={onNavigate}
                    className="flex min-h-11 items-center rounded-aui-lg px-4 py-2.5 text-aui-fg text-aui-sm transition-colors hover:bg-aui-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-accent motion-reduce:transition-none"
                  >
                    {ask}
                  </PageLink>
                </li>
              );
            })}
          </ul>
        );
      case "agents":
        return (
          <Coordinator
            pkg={facts.builtin}
            done={!!steps.find((s) => s.key === "agents")?.done}
            onAdded={() => {
              changed();
              onAgentsChanged?.();
            }}
            onNavigate={onNavigate}
          />
        );
      case "spend":
        return (
          <SpendLimit
            // The amount shown is the saved one once a save is read back.
            key={facts.tenant?.version ?? 0}
            tenant={facts.tenant}
            onSaved={changed}
          />
        );
      case "notifications": {
        const p = defaultCopy.personalPreferences;
        const kinds = { ...p.priorities, ...p.events } as Record<string, string>;
        const on = facts.notifications.map((kind) => {
          const mode = facts.prefs?.personal?.notifications[kind] ?? "off";
          return `${kinds[kind]}: ${p[mode]}`;
        });
        return (
          <Line text={on.length ? words.notifications.on(on) : words.notifications.off}>
            <PageLink
              to={{ page: "settings", section: "notifications" }}
              onNavigate={onNavigate}
              className={button}
            >
              {words.notifications.action}
            </PageLink>
          </Line>
        );
      }
      case "integrations":
        return (
          <SetupIntegrations
            clients={facts.clients ?? []}
            presets={facts.presets ?? null}
            onConnected={changed}
          />
        );
      case "people":
        return (
          <Line text={words.people.waiting(facts.waiting ?? 0)}>
            <PageLink
              to={{ page: "directory", tab: "people", view: "waiting" }}
              onNavigate={onNavigate}
              className={button}
            >
              {words.people.action}
            </PageLink>
          </Line>
        );
    }
  };
  const parts = [
    { id: "first", title: words.first, steps: steps.filter((s) => FIRST_ANSWER.includes(s.key)) },
    { id: "yours", title: words.yours, steps: steps.filter((s) => !FIRST_ANSWER.includes(s.key)) },
  ].filter((part) => part.steps.length > 0);

  return (
    <Page title={words.title} lede={words.lede}>
      {reading ? (
        <SkeletonRows count={4} />
      ) : steps.length === 0 ? (
        <Empty
          inline
          title={words.nothing}
          action={
            <button type="button" className={primary} onClick={leave}>
              {words.finish}
            </button>
          }
        />
      ) : (
        <div className="flex max-w-3xl flex-col gap-6">
          <div className="flex flex-col gap-2">
            <p data-progress className="text-aui-muted text-aui-sm tabular-nums">
              {next || unsure ? words.progressDone(done, steps.length) : words.allDone}
            </p>
            <SetupProgress done={done} total={steps.length} />
          </div>
          {parts.map((part) => (
            <Part key={part.id} title={part.title}>
              {part.steps.map((s) => (
                <StepRow
                  key={s.key}
                  step={s.key}
                  done={s.done}
                  hint={
                    s.key === "spend" && facts.tenant?.action === "block"
                      ? words.spend.blockHint
                      : words[s.key].hint
                  }
                  open={s.key === open}
                  onToggle={() => setChosen(s.key === open ? null : s.key)}
                >
                  {body(s.key)}
                </StepRow>
              ))}
            </Part>
          ))}
          <div className="flex justify-end">
            <button type="button" className={next ? quietAction : primary} onClick={leave}>
              {next ? words.later : words.finish}
            </button>
          </div>
        </div>
      )}
    </Page>
  );
}

/** One of the guide's two parts: its heading and its steps in one box. */
function Part({ title, children }: { title: string; children: ReactNode }) {
  const id = useId();
  return (
    <section aria-labelledby={id} className="flex min-w-0 flex-col gap-2">
      <h2 id={id} className="font-medium text-aui-base text-aui-fg">
        {title}
      </h2>
      <ol className={choiceList}>{children}</ol>
    </section>
  );
}

/** A step: whether it is done, its name and why, and its form under it while it is open. */
function StepRow({
  step,
  hint,
  done,
  open,
  onToggle,
  children,
}: {
  step: SetupStep;
  /** What the step is for, as this workspace has it set. */
  hint: string;
  done: boolean;
  open: boolean;
  onToggle: () => void;
  children: ReactNode;
}) {
  const id = useId();
  return (
    <li data-step={step} data-done={String(done)} className="flex min-w-0 flex-col">
      <h3>
        <button
          type="button"
          aria-expanded={open}
          aria-controls={id}
          onClick={onToggle}
          className="flex min-h-14 w-full items-center gap-3 rounded-aui-lg px-4 py-3 text-left transition-colors hover:bg-aui-hover/60 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-accent motion-reduce:transition-none"
        >
          <span
            aria-hidden
            className={`flex size-6 shrink-0 items-center justify-center rounded-full border ${
              done ? "border-aui-fg bg-aui-fg text-aui-bg" : "border-aui-border"
            }`}
          >
            {done && <CheckIcon size={14} />}
          </span>
          <span className="flex min-w-0 flex-1 flex-col">
            <span className={`text-aui-sm ${done ? "text-aui-muted" : "font-medium text-aui-fg"}`}>
              {words[step].title}
            </span>
            {(open || !done) && <span className="text-aui-muted text-aui-sm">{hint}</span>}
            <span className="sr-only">{done ? words.done : words.notDone}</span>
          </span>
          <ChevronDownIcon
            size={16}
            aria-hidden
            className={`shrink-0 text-aui-muted ${open ? "rotate-180" : ""}`}
          />
        </button>
      </h3>
      {open && (
        <div id={id} data-setup={step} className="min-w-0 px-4 pb-4 sm:pl-13">
          {children}
        </div>
      )}
    </li>
  );
}

/** One line of what is so, with the way to change it. */
function Line({ text, mark, children }: { text: string; mark?: ReactNode; children: ReactNode }) {
  return (
    <div className={box}>
      <div className="flex min-h-8 flex-wrap items-center gap-x-3 gap-y-2">
        {mark}
        <span className="min-w-0 flex-1 text-aui-fg text-aui-sm">{text}</span>
        {children}
      </div>
    </div>
  );
}

/**
 * Choose a provider, then its form opens under it: where to get a key, and
 * the key. A key the server's configuration already names for it is offered
 * first, and then no key is needed.
 */
function ProviderPick({
  found,
  sources,
  guard,
  taken,
  problem: told,
  onSaved,
}: {
  /** The model key variables the server lets the workspace name, such as `env:ANTHROPIC_API_KEY`. */
  found: string[];
  /** Where a provider may take the server's identity from. Vertex AI needs one. */
  sources: IdentitySource[];
  guard?: DataGuard;
  /** The workspace's providers already saved: a name of its own is not given twice. */
  taken: string[];
  problem: string | null;
  onSaved: () => void;
}) {
  const [picked, setPicked] = useState<string | null>(null);
  const toggle = (id: string) => setPicked(picked === id ? null : id);
  const others: { id: string; name: string; hint?: string; mark: string; editing: Editing }[] = [
    {
      id: "server",
      name: words.provider.compatible,
      hint: words.provider.compatibleHint,
      mark: "openai",
      editing: { kind: "openai", host: "server" },
    },
    ...(sources.length
      ? [
          {
            id: "vertex",
            name: HOSTED.vertex.name,
            mark: "google",
            editing: { kind: "google" as const, host: "vertex" as const },
          },
        ]
      : []),
    {
      id: "bedrock",
      name: HOSTED.bedrock.name,
      mark: "bedrock",
      editing: { kind: "anthropic", host: "bedrock" },
    },
  ];
  return (
    <div className="flex flex-col gap-3">
      <Problem message={told} />
      <ul aria-label={words.provider.choose} className={choiceList}>
        {PROVIDERS.map((p) => (
          <PickRow
            key={p.kind}
            id={p.kind}
            name={p.name}
            mark={p.kind}
            open={picked === p.kind}
            onToggle={toggle}
          >
            <KeyForm
              provider={p}
              found={found.filter((ref) => ref.toLowerCase().includes(p.kind))}
              allFound={found}
              sources={sources}
              guard={guard}
              onSaved={onSaved}
            />
          </PickRow>
        ))}
        {others.map((o) => (
          <PickRow
            key={o.id}
            id={o.id}
            name={o.name}
            hint={o.hint}
            mark={o.mark}
            open={picked === o.id}
            onToggle={toggle}
          >
            <FullForm
              editing={o.editing}
              name={o.name}
              found={found}
              sources={sources}
              guard={guard}
              // A cloud's provider replaces one of its kind that cannot answer.
              taken={o.id === "server" ? taken : []}
              onSaved={onSaved}
            />
          </PickRow>
        ))}
      </ul>
    </div>
  );
}

/** One choice of provider: its row, and its form under it while it is open. */
function PickRow({
  id,
  name,
  hint,
  mark,
  open,
  onToggle,
  children,
}: {
  id: string;
  name: string;
  hint?: string;
  mark: string;
  open: boolean;
  onToggle: (id: string) => void;
  children: ReactNode;
}) {
  const hintId = useId();
  return (
    <li data-provider={id} className="flex flex-col">
      <button
        type="button"
        aria-label={name}
        aria-describedby={hint ? hintId : undefined}
        aria-expanded={open}
        className="flex min-h-12 w-full items-center gap-3 rounded-aui-lg px-4 py-2.5 text-left transition-colors hover:bg-aui-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-accent motion-reduce:transition-none"
        onClick={() => onToggle(id)}
      >
        <ProviderMark provider={mark} size={20} />
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="text-aui-fg text-aui-sm">{name}</span>
          {hint && (
            <span id={hintId} className="text-aui-muted text-aui-xs">
              {hint}
            </span>
          )}
        </span>
        <ChevronDownIcon
          size={16}
          aria-hidden
          className={`shrink-0 text-aui-muted ${open ? "rotate-180" : ""}`}
        />
      </button>
      {open && children}
    </li>
  );
}

/** Settings' provider form, for what a pasted key alone does not set up. */
function FullForm({
  editing,
  name,
  found,
  sources,
  guard,
  taken,
  onSaved,
}: {
  editing: Editing;
  name: string;
  found: string[];
  sources: IdentitySource[];
  guard?: DataGuard;
  taken: string[];
  onSaved: () => void;
}) {
  return (
    <div className="border-aui-border border-t p-4">
      <ProviderForm
        editing={editing}
        taken={taken}
        found={found}
        sources={sources}
        guard={guard}
        needsModel
        submit={editing.host === "server" ? undefined : words.provider.save(name)}
        footer={(save) => <div className="flex">{save}</div>}
        onSaved={() => {
          forgetConfiguredProviders();
          onSaved();
        }}
      />
    </div>
  );
}

/** The short way in: a pasted key, or one the server already names. */
function KeyForm({
  provider,
  found,
  allFound,
  sources,
  guard,
  onSaved,
}: {
  provider: (typeof PROVIDERS)[number];
  found: string[];
  /** Every variable the workspace may name, for the other ways to sign in. */
  allFound: string[];
  sources: IdentitySource[];
  guard?: DataGuard;
  onSaved: () => void;
}) {
  // A variable the server names for this provider, or "" to paste a key.
  const [way, setWay] = useState(found[0] ?? "");
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const [full, setFull] = useState(false);
  const paste = way === "";
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (busy || (paste && !key.trim())) return;
    setBusy(true);
    setProblem(null);
    api
      .setModelProvider(
        provider.kind,
        paste ? { kind: provider.kind, key: key.trim() } : { kind: provider.kind, key_ref: way },
      )
      .then(() => {
        forgetConfiguredProviders();
        onSaved();
      })
      .catch((e) => {
        setBusy(false);
        setProblem(e instanceof ApiError ? e.message : words.provider.failed);
      });
  };
  if (full)
    return (
      <FullForm
        editing={{ kind: provider.kind, name: provider.kind }}
        name={provider.name}
        found={allFound}
        sources={sources}
        guard={guard}
        taken={[]}
        onSaved={onSaved}
      />
    );
  return (
    <form aria-label={provider.name} className="flex flex-col gap-3 pb-3" onSubmit={submit}>
      <ol className={stepList}>
        {paste && (
          <Step n={1} title={words.provider.getKey} hint={words.provider.getKeyHint(provider.name)}>
            <a className={button} href={provider.keys} target="_blank" rel="noreferrer">
              {words.provider.openKeys(provider.name)}
            </a>
          </Step>
        )}
        <Step n={paste ? 2 : 1} title={words.provider.paste} hint={words.provider.pasteHint}>
          <div className="grid w-full min-w-0 gap-3 sm:grid-cols-2">
            {found.length > 0 && (
              <Label text={words.provider.key}>
                <NativeSelect value={way} onChange={(e) => setWay(e.target.value)}>
                  {found.map((ref) => (
                    <NativeSelectOption key={ref} value={ref}>
                      {words.provider.fromServer(ref.replace(/^env:/, ""))}
                    </NativeSelectOption>
                  ))}
                  <NativeSelectOption value="">{words.provider.pasteKey}</NativeSelectOption>
                </NativeSelect>
              </Label>
            )}
            {paste && (
              <Label text={found.length ? words.provider.pasteKey : words.provider.key}>
                <input
                  className={field}
                  type="password"
                  autoComplete="off"
                  value={key}
                  onChange={(e) => setKey(e.target.value)}
                />
              </Label>
            )}
          </div>
          <button type="submit" className={primary} disabled={busy || (paste && !key.trim())}>
            {busy ? words.provider.saving : words.provider.save(provider.name)}
          </button>
          <button type="button" className={quietAction} onClick={() => setFull(true)}>
            {words.provider.otherWays}
          </button>
        </Step>
      </ol>
      <div className="px-4">
        <Problem message={problem} />
      </div>
    </form>
  );
}

/**
 * The workspace's first agent: the built-in coordinator with the helpers
 * chosen beside it, the recommended ones picked to begin with, or an agent of
 * the person's own. The rest can be added from Built-in, or by the
 * coordinator, whenever there is work for them.
 */
function Coordinator({
  pkg,
  done,
  onAdded,
  onNavigate,
}: {
  /** The built-in agents, or undefined on a server that has none: then one is made. */
  pkg?: StorePackage;
  done: boolean;
  onAdded: () => void;
  onNavigate?: (route: Route) => void;
}) {
  const [chosen, setChosen] = useState<Record<string, boolean>>({});
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const lead = pkg && partOf(pkg, "coordinator")[0];
  if (done)
    return (
      <Line
        text={
          lead?.installed
            ? words.agents.coordinates(agentShown(lead.name))
            : words.agents.ownAnswers
        }
      >
        {pkg && (
          <PageLink to={{ page: "agent-store" }} onNavigate={onNavigate} className={quietAction}>
            {words.agents.more}
          </PageLink>
        )}
      </Line>
    );
  const own = (
    <PageLink
      to={{ page: "agent-create" }}
      onNavigate={onNavigate}
      className={lead && canAdd(lead) ? quietAction : primary}
    >
      {words.agents.own}
    </PageLink>
  );
  if (!pkg || !lead) return <div>{own}</div>;
  const picked = (agent: StoreAgent) =>
    canAdd(agent) && (chosen[agent.name] ?? agent.part === "recommended");
  // One a picked agent calls comes along, so it shows as picked and cannot be left out.
  const along = new Set(
    pkg.agents.filter(picked).flatMap((a) => bringsWith(pkg, a).map((called) => called.name)),
  );
  const picks = (part: StoreAgent["part"]) => (
    <ul className={choiceList}>
      {partOf(pkg, part).map((agent) => (
        <li key={agent.name}>
          <label className="flex min-h-11 min-w-0 cursor-pointer items-start gap-3 px-4 py-2.5">
            <input
              type="checkbox"
              className="mt-1 size-4 shrink-0 accent-aui-accent"
              checked={picked(agent) || along.has(agent.name)}
              disabled={!canAdd(agent) || along.has(agent.name)}
              onChange={(e) => setChosen((c) => ({ ...c, [agent.name]: e.target.checked }))}
            />
            <span className="flex min-w-0 flex-col gap-0.5">
              <span className="text-aui-fg text-aui-sm">{agentShown(agent.name)}</span>
              <span className="text-aui-muted text-aui-xs">
                {canAdd(agent) || agent.installed
                  ? agent.description
                  : agent.taken
                    ? store.taken
                    : agent.model_issue}
              </span>
            </span>
          </label>
        </li>
      ))}
    </ul>
  );
  return (
    <form
      className="flex min-w-0 flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        if (busy) return;
        setBusy(true);
        setProblem(null);
        const names = pkg.agents.filter((a) => a === lead || picked(a)).map((a) => a.name);
        api
          .installStorePackage(pkg.name, names)
          .then(onAdded, (e) => setProblem(e instanceof ApiError ? e.message : words.agents.failed))
          .finally(() => setBusy(false));
      }}
    >
      <div className="flex min-w-0 flex-col gap-0.5 pt-1">
        <span className="font-medium text-aui-fg text-aui-sm">{agentShown(lead.name)}</span>
        <span className="text-aui-muted text-aui-xs">{lead.description}</span>
        {!canAdd(lead) && (
          <span className="text-aui-warn text-aui-xs">
            {lead.taken ? store.taken : lead.model_issue}
          </span>
        )}
      </div>
      <fieldset disabled={busy} className="flex min-w-0 flex-col">
        <legend className="pb-2 text-aui-fg text-aui-sm">
          {words.agents.recommended}{" "}
          <span className="text-aui-muted text-aui-xs">{words.agents.recommendedHint}</span>
        </legend>
        {picks("recommended")}
      </fieldset>
      {/* Folded: one agent is enough to start with. */}
      <details>
        <summary className="cursor-pointer text-aui-fg text-aui-sm">
          {words.agents.optional}{" "}
          <span className="text-aui-muted text-aui-xs">{words.agents.optionalHint}</span>
        </summary>
        <fieldset
          disabled={busy}
          aria-label={words.agents.optional}
          className="flex min-w-0 flex-col pt-2"
        >
          {picks("optional")}
        </fieldset>
      </details>
      <Problem message={problem} />
      <div className="flex flex-wrap items-center gap-2">
        {canAdd(lead) && (
          <button type="submit" className={primary} disabled={busy}>
            {busy ? words.agents.settingUp : words.agents.setUp}
          </button>
        )}
        {own}
      </div>
    </form>
  );
}

/**
 * The person's display name, the one Profile sets: filled in with the name
 * the server offers under development sign-in, else empty. Leaving it keeps
 * the name from sign-in.
 */
function YourName({
  prefs,
  suggested,
  onSaved,
}: {
  prefs: Preferences;
  suggested?: string;
  onSaved: (saved: Preferences) => void;
}) {
  const [name, setName] = useState(prefs.display_name || suggested || "");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const typed = name.trim();
  return (
    <form
      className={box}
      onSubmit={(event) => {
        event.preventDefault();
        if (!typed || busy) return;
        setBusy(true);
        setProblem(null);
        api
          .savePreferences({ display_name: typed, theme: prefs.theme, accent: prefs.accent })
          .then(onSaved)
          .catch((e) => setProblem(e instanceof ApiError ? e.message : words.name.failed))
          .finally(() => setBusy(false));
      }}
    >
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0 flex-1 sm:max-w-sm">
          <Label text={words.name.label}>
            <input
              className={field}
              value={name}
              maxLength={80}
              autoComplete="name"
              onChange={(e) => setName(e.target.value)}
            />
          </Label>
        </div>
        <button
          type="submit"
          className={primary}
          disabled={!typed || busy || typed === prefs.display_name}
        >
          {busy ? words.name.saving : words.name.save}
        </button>
      </div>
      <Problem message={problem} />
    </form>
  );
}

/** The workspace's spend limit a period, filled in with $50 while none is set. */
function SpendLimit({ tenant, onSaved }: { tenant?: Policy; onSaved: (saved: Policy) => void }) {
  const period = tenant?.period ?? SPEND_DRAFT.period;
  const action = tenant?.action ?? SPEND_DRAFT.action;
  const set = tenant?.spend_limit ?? 0;
  const [amount, setAmount] = useState(String((set || SPEND_DRAFT.spend_limit) / 1_000_000));
  const [cap, setCap] = useState(String((tenant?.max_grant || SPEND_DRAFT.max_grant) / 1_000_000));
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const micro = Math.round(Number(amount) * 1_000_000);
  const grant = Math.round(Number(cap) * 1_000_000);
  const valid =
    Number.isSafeInteger(micro) &&
    micro > 0 &&
    (action === "block" || (Number.isSafeInteger(grant) && grant > 0));
  const unchanged = micro === set && (action === "block" || grant === tenant?.max_grant);
  return (
    <form
      className={box}
      onSubmit={(event) => {
        event.preventDefault();
        if (!valid || busy || unchanged) return;
        setBusy(true);
        setProblem(null);
        const {
          version: _v,
          updated_at: _a,
          updated_by: _b,
          updated_by_name: _n,
          ...kept
        } = tenant ?? ({} as Partial<Policy>);
        api
          .savePolicy({
            ...kept,
            scope: { kind: "tenant" },
            period,
            action,
            ...(action === "approve" ? { max_grant: grant } : {}),
            spend_limit: micro,
          })
          .then(onSaved)
          .catch((e) => setProblem(e instanceof ApiError ? e.message : words.spend.failed))
          .finally(() => setBusy(false));
      }}
    >
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="w-40">
          <Label text={words.spend.amount(period)}>
            <input
              className={`${field} tabular-nums`}
              inputMode="decimal"
              value={amount}
              onChange={(e) => setAmount(e.target.value)}
            />
          </Label>
        </div>
        {action === "approve" && (
          <div>
            <Label text={defaultCopy.limitApproval.maxGrant}>
              <input
                className={`${field} tabular-nums`}
                type="number"
                min="0.000001"
                step="any"
                inputMode="decimal"
                required
                value={cap}
                onChange={(e) => setCap(e.target.value)}
              />
            </Label>
          </div>
        )}
        <span className="flex items-center gap-3">
          {set > 0 && (
            <span className="text-aui-xs text-aui-muted">
              {words.spend.set(dollars(set), period)}
            </span>
          )}
          <button type="submit" className={primary} disabled={!valid || busy || unchanged}>
            {busy ? words.spend.saving : words.spend.save}
          </button>
        </span>
      </div>
      <Problem message={problem} />
    </form>
  );
}
