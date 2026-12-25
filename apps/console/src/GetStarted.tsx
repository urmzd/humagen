import { defaultCopy } from "@humagen/components";
import { BotIcon } from "@humagen/renderweb";
import { NativeSelect, NativeSelectOption } from "@humagen/renderweb/ui/native-select";
import { type FormEvent, type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import {
  ApiError,
  api,
  type Me,
  type ModelProviderKind,
  type Policy,
  type Preferences,
} from "./api.ts";
import { agentShown, titled } from "./branding.ts";
import {
  addBuiltins,
  bringsWith,
  canAdd,
  partOf,
  type StoreAgent,
  type StorePackage,
} from "./builtin.ts";
import { follow } from "./cards.tsx";
import { forgetConfiguredProviders, ProviderMark } from "./ModelChain.tsx";
import { type Editing, HOSTED, ProviderForm } from "./ProviderForm.tsx";
import type { DataGuard, IdentitySource } from "./providerApi.ts";
import { href, type Route, type SetupStep } from "./route.ts";
import { SetupIntegrations } from "./SetupIntegrations.tsx";
import {
  SetupActions,
  SetupFrame,
  SetupGroup,
  SetupItem,
  SetupPick,
  SetupScreen,
  setupActions,
  setupFields,
} from "./SetupScreen.tsx";
import { noteSetupLeft } from "./settingsLinks.tsx";
import { NEEDED, useSetup } from "./setupSteps.ts";
import { button, field, Label, Problem, SkeletonRows, textAction } from "./ui.tsx";
import { SPEND_DRAFT } from "./usage.ts";

const words = defaultCopy.getStarted;
const store = defaultCopy.agentStore;

/** A form on a screen: its fields, then its actions. */
const form = "flex min-w-0 flex-col gap-6";

/** A link to another page, followed in place on a plain click. */
function PageLink({
  to,
  onNavigate,
  name,
  children,
}: {
  to: Route;
  onNavigate?: Go;
  /** What it is called where its words alone do not say: "What can you do here? Ask". */
  name?: string;
  children: ReactNode;
}) {
  return (
    <a
      href={href(to)}
      aria-label={name}
      className={`${button} shrink-0`}
      onClick={(event) => follow(event, onNavigate && (() => onNavigate(to)))}
    >
      {children}
    </a>
  );
}

type Go = (route: Route, opts?: { replace?: boolean }) => void;

/** The providers a first workspace starts on, each with where its keys are made. */
const PROVIDERS: { kind: ModelProviderKind; name: string; keys: string }[] = [
  { kind: "anthropic", name: "Anthropic", keys: "https://console.anthropic.com/settings/keys" },
  { kind: "openai", name: "OpenAI", keys: "https://platform.openai.com/api-keys" },
  { kind: "google", name: "Google", keys: "https://aistudio.google.com/apikey" },
];

/** How a provider is named: Anthropic, OpenAI and Google by their own names. */
const providerTitle = (name: string) =>
  PROVIDERS.find((p) => p.kind === name)?.name ?? titled(name);

/** A key is one way into a provider; this names the screen with the others. */
const MORE = "-more";

/**
 * Get Started (RFC 0019, DES-174, DES-200): what a new person sees before the
 * console, one question a screen, to a first question asked. Continue saves the
 * answer and moves on. Each step is worked out from the workspace as it is
 * (setupSteps.ts) and shown only to someone who may take it; it opens on the
 * first not done, and the address holds the screen, so the browser's Back works.
 * Do This Later leads to New and stops the guide opening by itself; the
 * sidebar's tip (SetupTip.tsx) keeps the way back.
 */
export function GetStarted({
  me,
  step,
  part,
  onNavigate,
  onAgentsChanged,
  onPrefs,
}: {
  me: Me;
  /** The step to open, from the address. Without it, the first not done. */
  step?: SetupStep;
  /** The step's second screen: the provider or integration being connected. */
  part?: string;
  onNavigate?: Go;
  onAgentsChanged?: () => void;
  /** Your name saved the person's preferences: the rest of the console shows the name. */
  onPrefs?: (next: Preferences) => void;
}) {
  const { reading, unsure, steps, changed, setPrefs, facts } = useSetup(me);
  const [here, setHere] = useState<{ step?: SetupStep; part?: string }>({ step, part });
  useEffect(() => setHere({ step, part }), [step, part]);
  const open = useCallback(
    (to?: SetupStep, within?: string, replace = false) => {
      setHere({ step: to, part: within });
      onNavigate?.(
        { page: "get-started", ...(to && { step: to }), ...(within && { part: within }) },
        { replace },
      );
    },
    [onNavigate],
  );

  const first = steps.find((s) => !s.done)?.key;
  // Opened with no step, or one that is not this person's: the first not done, in its place.
  const now = steps.find((s) => s.key === here.step) ?? steps.find((s) => s.key === first);
  const at = now?.key;
  useEffect(() => {
    if (!reading && at && at !== here.step) open(at, undefined, true);
  }, [reading, at, here.step, open]);

  const leave = () => {
    noteSetupLeft();
    onNavigate?.({ page: "new" });
  };
  const advance = () => {
    const from = steps.findIndex((s) => s.key === at);
    const left = steps.filter((s) => !s.done && s.key !== at);
    const later = left.find((s) => steps.indexOf(s) > from);
    // No agent can take a question while one of these is left.
    const needed = left.find((s) => NEEDED.includes(s.key));
    const next = !later || later.key === "session" ? (needed ?? later) : later;
    if (next) open(next.key);
    else if (left.length) leave();
    else open();
  };
  // A step done here moves on by itself; one opened again, done, waits for Continue.
  const was = useRef<{ key?: SetupStep; done?: boolean }>({});
  // biome-ignore lint/correctness/useExhaustiveDependencies: only when the step's own state changes
  useEffect(() => {
    if (reading) return;
    const before = was.current;
    was.current = { key: at, done: now?.done };
    if (now?.done && before.key === at && before.done === false) advance();
  }, [reading, at, now?.done]);

  const before = at && steps[steps.findIndex((s) => s.key === at) - 1]?.key;
  const back = here.part
    ? () => open(at, here.part?.endsWith(MORE) ? here.part.slice(0, -MORE.length) : undefined)
    : before && (() => open(before));
  const skip = now && !now.done && !NEEDED.includes(now.key) ? advance : undefined;
  /** What was saved is read again. A step that was done already has nothing to wait for. */
  const saved = () => {
    changed();
    if (now?.done) advance();
  };

  const screen = (key: SetupStep): ReactNode => {
    switch (key) {
      case "name":
        return (
          facts.prefs && (
            <YourName
              prefs={facts.prefs}
              suggested={me.suggested_name}
              onNext={advance}
              onSkip={skip}
              onSaved={(next) => {
                setPrefs(next);
                onPrefs?.(next);
                saved();
              }}
            />
          )
        );
      case "provider":
        return now?.done && facts.provider ? (
          <SetupScreen title={words.provider.title} hint={words.provider.hint}>
            <SetupGroup>
              <SetupItem
                name={words.provider.answers(providerTitle(facts.provider))}
                mark={<ProviderMark provider={facts.provider} size={20} />}
                control={
                  <PageLink to={{ page: "settings", section: "providers" }} onNavigate={onNavigate}>
                    {words.change}
                  </PageLink>
                }
              />
            </SetupGroup>
            <SetupActions onNext={advance} />
          </SetupScreen>
        ) : (
          <Provider
            part={here.part}
            onPart={(id) => open("provider", id)}
            found={facts.providers?.key_refs ?? []}
            sources={facts.providers?.identity_sources ?? []}
            guard={facts.providers?.guard}
            taken={(facts.providers?.workspace ?? []).map((m) => m.name)}
            problem={facts.ready?.cause === "key_unreadable" ? words.provider.unreadable : null}
            onSaved={saved}
          />
        );
      case "agents":
        return (
          <Coordinator
            pkg={facts.builtin}
            done={!!now?.done}
            onAdded={() => {
              saved();
              onAgentsChanged?.();
            }}
            onNext={advance}
            onNavigate={onNavigate}
          />
        );
      case "spend":
        return (
          <SpendLimit
            // The amount shown is the saved one once a save is read back.
            key={facts.tenant?.version ?? 0}
            tenant={facts.tenant}
            onNext={advance}
            onSkip={skip}
            onSaved={saved}
          />
        );
      case "integrations":
        return (
          <SetupIntegrations
            part={here.part}
            onPart={(id) => open("integrations", id)}
            clients={facts.clients ?? []}
            presets={facts.presets ?? null}
            onNext={advance}
            onSkip={skip}
            onConnected={saved}
          />
        );
      case "notifications": {
        const p = defaultCopy.personalPreferences;
        const kinds = { ...p.priorities, ...p.events } as Record<string, string>;
        const modes = facts.prefs?.personal?.notifications;
        return (
          <SetupScreen title={words.notifications.ask} hint={words.notifications.hint}>
            <SetupGroup>
              {facts.notifications.length ? (
                facts.notifications.map((kind) => (
                  <SetupItem
                    key={kind}
                    name={kinds[kind] ?? kind}
                    control={
                      <span className="text-aui-muted text-aui-sm">
                        {p[modes?.[kind] ?? "off"]}
                      </span>
                    }
                  />
                ))
              ) : (
                <SetupItem name={words.notifications.off} />
              )}
            </SetupGroup>
            <SetupActions onNext={advance}>
              <PageLink to={{ page: "settings", section: "notifications" }} onNavigate={onNavigate}>
                {words.change}
              </PageLink>
            </SetupActions>
          </SetupScreen>
        );
      }
      case "people":
        return (
          <SetupScreen title={words.people.ask} hint={words.people.hint}>
            <SetupGroup>
              <SetupItem
                name={words.people.waiting(facts.waiting ?? 0)}
                control={
                  <PageLink
                    to={{ page: "directory", tab: "people", view: "waiting" }}
                    onNavigate={onNavigate}
                  >
                    {words.people.action}
                  </PageLink>
                }
              />
            </SetupGroup>
            <SetupActions onNext={advance} />
          </SetupScreen>
        );
      case "session":
        return (
          <SetupScreen title={words.session.ask} hint={words.session.hint}>
            <SetupGroup>
              {words.session.asks.map((ask) => (
                <SetupItem
                  key={ask}
                  name={ask}
                  control={
                    <PageLink
                      to={{ page: "new", ask }}
                      onNavigate={onNavigate}
                      name={`${ask} ${words.session.action}`}
                    >
                      {words.session.action}
                    </PageLink>
                  }
                />
              ))}
            </SetupGroup>
            <SetupActions label={words.session.own} onNext={leave} />
          </SetupScreen>
        );
    }
  };

  return (
    <SetupFrame
      steps={reading ? [] : steps}
      at={at}
      onStep={(key) => open(key)}
      onBack={back || undefined}
      onLater={first ? leave : undefined}
    >
      {reading ? (
        <SkeletonRows count={4} />
      ) : at ? (
        <div key={`${at}/${here.part ?? ""}`} data-setup={at}>
          {screen(at)}
        </div>
      ) : (
        !first && (
          <SetupScreen
            title={unsure ? words.unread : steps.length ? words.allDone : words.nothing}
            hint={unsure ? words.unreadHint : undefined}
          >
            <SetupActions label={words.finish} onNext={leave} />
          </SetupScreen>
        )
      )}
    </SetupFrame>
  );
}

/**
 * The model provider, over two screens: which one, then its key. A key the
 * server's configuration already names for it is offered first, and then no
 * key is needed.
 */
function Provider({
  part,
  onPart,
  found,
  sources,
  guard,
  taken,
  problem: told,
  onSaved,
}: {
  /** The provider being connected, or undefined while one is chosen. */
  part?: string;
  onPart: (id: string) => void;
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
  const keysOf = (kind: string) => found.filter((ref) => ref.toLowerCase().includes(kind));
  // One the server has a key for is ready to go.
  const [picked, setPicked] = useState<string | null>(
    () => part ?? PROVIDERS.find((p) => keysOf(p.kind).length)?.kind ?? null,
  );
  const hosted: Record<string, { name: string; mark: string; editing: Editing }> = {
    ...(sources.length && {
      vertex: {
        name: HOSTED.vertex.name,
        mark: "google",
        editing: { kind: "google", host: "vertex" },
      },
    }),
    bedrock: {
      name: HOSTED.bedrock.name,
      mark: "bedrock",
      editing: { kind: "anthropic", host: "bedrock" },
    },
    server: {
      name: words.provider.compatible,
      mark: "openai",
      editing: { kind: "openai", host: "server" },
    },
  };
  const own = PROVIDERS.find((p) => p.kind === part?.replace(MORE, ""));
  const other = part ? hosted[part] : undefined;
  if (own && !part?.endsWith(MORE))
    return (
      <SetupScreen title={words.provider.connect(own.name)} hint={words.provider.pasteHint}>
        <KeyForm
          provider={own}
          found={keysOf(own.kind)}
          onMore={() => onPart(`${own.kind}${MORE}`)}
          onSaved={onSaved}
        />
      </SetupScreen>
    );
  if (own || other)
    return (
      <SetupScreen
        title={
          part === "server"
            ? words.provider.connectServer
            : words.provider.connect((own ?? other)?.name ?? "")
        }
        // The form says of its own fields what they are for.
        hint={part === "server" ? words.provider.compatibleHint : undefined}
      >
        <ProviderForm
          editing={
            own ? { kind: own.kind, name: own.kind } : (other as { editing: Editing }).editing
          }
          // A cloud's provider replaces one of its kind that cannot answer.
          taken={part === "server" ? taken : []}
          found={found}
          sources={sources}
          guard={guard}
          needsModel
          submit={words.proceed}
          footer={(save) => <div className={`${setupActions} mt-0`}>{save}</div>}
          onSaved={() => {
            forgetConfiguredProviders();
            onSaved();
          }}
        />
      </SetupScreen>
    );
  const pick = (value: string, name: string, mark: string, hint?: string) => (
    <SetupPick
      key={value}
      group="provider"
      value={value}
      name={name}
      hint={hint}
      mark={<ProviderMark provider={mark} size={20} />}
      picked={picked}
      onPick={setPicked}
    />
  );
  return (
    <SetupScreen title={words.provider.ask} hint={words.provider.hint}>
      <form
        className={form}
        onSubmit={(event) => {
          event.preventDefault();
          if (picked) onPart(picked);
        }}
      >
        <Problem message={told} />
        <SetupGroup label={words.provider.groups.key}>
          {PROVIDERS.map((p) => pick(p.kind, p.name, p.kind))}
        </SetupGroup>
        <SetupGroup label={words.provider.groups.cloud}>
          {Object.entries(hosted)
            .filter(([id]) => id !== "server")
            .map(([id, h]) => pick(id, h.name, h.mark))}
        </SetupGroup>
        <SetupGroup label={words.provider.groups.server}>
          {pick("server", words.provider.compatible, "openai", words.provider.compatibleHint)}
        </SetupGroup>
        <SetupActions disabled={!picked} />
      </form>
    </SetupScreen>
  );
}

/** The short way in: a pasted key, or one the server already names. */
function KeyForm({
  provider,
  found,
  onMore,
  onSaved,
}: {
  provider: (typeof PROVIDERS)[number];
  found: string[];
  /** The other ways to sign in, on a screen of their own. */
  onMore: () => void;
  onSaved: () => void;
}) {
  // A variable the server names for this provider, or "" to paste a key.
  const [way, setWay] = useState(found[0] ?? "");
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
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
      .catch((e) => setProblem(e instanceof ApiError ? e.message : words.provider.failed))
      .finally(() => setBusy(false));
  };
  return (
    <form aria-label={provider.name} className={form} onSubmit={submit}>
      <div className="flex flex-col gap-3">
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
          <div className="flex flex-col items-start gap-2 *:w-full">
            <Label text={found.length ? words.provider.pasteKey : words.provider.key}>
              <input
                data-first
                className={field}
                type="password"
                autoComplete="off"
                value={key}
                onChange={(e) => setKey(e.target.value)}
              />
            </Label>
            <a
              className={`${textAction} w-fit!`}
              href={provider.keys}
              target="_blank"
              rel="noreferrer"
            >
              {words.provider.openKeys(provider.name)}
            </a>
          </div>
        )}
      </div>
      <Problem message={problem} />
      <SetupActions
        label={busy ? words.provider.saving : undefined}
        disabled={busy || (paste && !key.trim())}
      >
        <button type="button" className={button} onClick={onMore}>
          {words.provider.otherWays}
        </button>
      </SetupActions>
    </form>
  );
}

/**
 * The workspace's first agent: the built-in coordinator with the helpers
 * chosen beside it, the recommended ones picked to begin with, or an agent of
 * the person's own. The rest can be added from the Agent Store, or by the
 * coordinator, whenever there is work for them.
 */
function Coordinator({
  pkg,
  done,
  onAdded,
  onNext,
  onNavigate,
}: {
  /** The built-in agents, or undefined on a server that has none: then one is made. */
  pkg?: StorePackage;
  done: boolean;
  onAdded: () => void;
  onNext: () => void;
  onNavigate?: Go;
}) {
  const [chosen, setChosen] = useState<Record<string, boolean>>({});
  const [more, setMore] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const lead = pkg && partOf(pkg, "coordinator")[0];
  // The store draws an agent so too, until the workspace has it.
  const bot = <BotIcon size={20} className="text-aui-muted" />;
  if (done)
    return (
      <SetupScreen title={words.agents.title} hint={words.agents.hint}>
        <SetupGroup>
          <SetupItem
            name={
              lead?.installed
                ? words.agents.coordinates(agentShown(lead.name))
                : words.agents.ownAnswers
            }
            mark={bot}
            control={
              pkg && (
                <PageLink to={{ page: "agent-store" }} onNavigate={onNavigate}>
                  {words.agents.more}
                </PageLink>
              )
            }
          />
        </SetupGroup>
        <SetupActions onNext={onNext} />
      </SetupScreen>
    );
  const own = (
    <PageLink to={{ page: "agent-create" }} onNavigate={onNavigate}>
      {words.agents.own}
    </PageLink>
  );
  if (!pkg || !lead)
    return (
      <SetupScreen title={words.agents.ask} hint={words.agents.hint}>
        <div className={setupActions}>{own}</div>
      </SetupScreen>
    );
  const picked = (agent: StoreAgent) =>
    canAdd(agent) && (chosen[agent.name] ?? agent.part === "recommended");
  // One a picked agent calls comes along, so it shows as picked and cannot be left out.
  const along = new Set(
    pkg.agents.filter(picked).flatMap((a) => bringsWith(pkg, a).map((called) => called.name)),
  );
  const about = (agent: StoreAgent) =>
    canAdd(agent) || agent.installed
      ? agent.description
      : agent.taken
        ? store.taken
        : agent.model_issue;
  const picks = (part: StoreAgent["part"]) =>
    partOf(pkg, part).map((agent) => (
      <SetupItem
        key={agent.name}
        choice
        name={agentShown(agent.name)}
        hint={about(agent)}
        mark={bot}
        control={
          <input
            type="checkbox"
            className="size-4 shrink-0 accent-aui-accent"
            checked={picked(agent) || along.has(agent.name)}
            disabled={busy || !canAdd(agent) || along.has(agent.name)}
            onChange={(e) => setChosen((c) => ({ ...c, [agent.name]: e.target.checked }))}
          />
        }
      />
    ));
  return (
    <SetupScreen title={words.agents.ask} hint={words.agents.hint}>
      <form
        className={form}
        onSubmit={(event) => {
          event.preventDefault();
          if (busy) return;
          setBusy(true);
          setProblem(null);
          const names = pkg.agents.filter((a) => a === lead || picked(a)).map((a) => a.name);
          addBuiltins(pkg.name, names)
            .then(onAdded, (e) =>
              setProblem(e instanceof ApiError ? e.message : words.agents.failed),
            )
            .finally(() => setBusy(false));
        }}
      >
        <SetupGroup>
          <SetupItem name={agentShown(lead.name)} hint={about(lead)} mark={bot} />
        </SetupGroup>
        <SetupGroup label={words.agents.recommended}>{picks("recommended")}</SetupGroup>
        {/* Hidden to begin with: one agent is enough to start. */}
        <SetupGroup label={words.agents.optional} open={more} onToggle={() => setMore(!more)}>
          {picks("optional")}
        </SetupGroup>
        <Problem message={problem} />
        <SetupActions
          label={busy ? words.agents.settingUp : undefined}
          disabled={busy || !canAdd(lead)}
        >
          {own}
        </SetupActions>
      </form>
    </SetupScreen>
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
  onNext,
  onSkip,
  onSaved,
}: {
  prefs: Preferences;
  suggested?: string;
  onNext: () => void;
  onSkip?: () => void;
  onSaved: (saved: Preferences) => void;
}) {
  const [name, setName] = useState(prefs.display_name || suggested || "");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const typed = name.trim();
  return (
    <SetupScreen title={words.name.ask} hint={words.name.hint}>
      <form
        className={form}
        onSubmit={(event) => {
          event.preventDefault();
          if (!typed || busy) return;
          if (typed === prefs.display_name) return onNext();
          setBusy(true);
          setProblem(null);
          api
            .savePreferences({ display_name: typed, theme: prefs.theme, accent: prefs.accent })
            .then(onSaved)
            .catch((e) => setProblem(e instanceof ApiError ? e.message : words.name.failed))
            .finally(() => setBusy(false));
        }}
      >
        <Label text={words.name.label}>
          <input
            data-first
            className={field}
            value={name}
            maxLength={80}
            autoComplete="name"
            onChange={(e) => setName(e.target.value)}
          />
        </Label>
        <Problem message={problem} />
        <SetupActions
          label={busy ? words.name.saving : undefined}
          disabled={!typed || busy}
          onSkip={onSkip}
        />
      </form>
    </SetupScreen>
  );
}

/** The workspace's spend limit a period, filled in with $50 while none is set. */
function SpendLimit({
  tenant,
  onNext,
  onSkip,
  onSaved,
}: {
  tenant?: Policy;
  onNext: () => void;
  onSkip?: () => void;
  onSaved: () => void;
}) {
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
    <SetupScreen
      title={words.spend.ask}
      hint={action === "block" ? words.spend.blockHint : words.spend.hint}
    >
      <form
        className={form}
        onSubmit={(event) => {
          event.preventDefault();
          if (!valid || busy) return;
          if (unchanged) return onNext();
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
        <div className={setupFields}>
          <Label text={words.spend.amount(period)}>
            <input
              data-first
              className={`${field} tabular-nums`}
              inputMode="decimal"
              value={amount}
              onChange={(e) => setAmount(e.target.value)}
            />
          </Label>
          {action === "approve" && (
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
          )}
        </div>
        <Problem message={problem} />
        <SetupActions
          label={busy ? words.spend.saving : undefined}
          disabled={!valid || busy}
          onSkip={onSkip}
        />
      </form>
    </SetupScreen>
  );
}
