import { defaultCopy } from "@humagen/components";
import { ChevronDownIcon, GitHubIcon, SlackIcon } from "@humagen/renderweb";
import { NativeSelect, NativeSelectOption } from "@humagen/renderweb/ui/native-select";
import { type ReactNode, useEffect, useId, useState } from "react";
import { Step } from "./AgentIntegrations.tsx";
import { ApiError, api, type Client, type ClientCreateInput } from "./api.ts";
import { Pill } from "./cards.tsx";
import { type ConnectionPreset, connectionApi } from "./connectionApi.ts";
import { button, field, Label, Problem, primary } from "./ui.tsx";
import { preferredWorker, readWorkers } from "./workers.ts";

const words = defaultCopy.workspaceSetup.integrations;

type Surface = Client["surface"];

/** The integrations Set up offers, by category. Each opens its own numbered form. */
const CATEGORIES: {
  title: string;
  items: { id: Surface; name: string; hint: string; icon: ReactNode }[];
}[] = [
  {
    title: words.categories.chat,
    items: [
      { id: "slack", name: words.slack, hint: words.slackHint, icon: <SlackIcon size={20} /> },
    ],
  },
  {
    title: words.categories.code,
    items: [
      { id: "github", name: words.github, hint: words.githubHint, icon: <GitHubIcon size={20} /> },
    ],
  },
];

const message = (error: unknown) => (error instanceof ApiError ? error.message : words.failed);

/**
 * Set up's Integrations step: Slack and GitHub by category. Choosing one
 * opens its setup under it as numbered steps, and nothing of it shows until
 * then. Where the workspace may install the app by its own sign-in, that is
 * the one step; elsewhere the app is made by hand and its details pasted.
 */
export function SetupIntegrations({
  clients,
  presets,
  onConnected,
}: {
  clients: Client[];
  /** The connection presets, or null when they could not be read: each is then set up by hand. */
  presets: ConnectionPreset[] | null;
  onConnected: () => void;
}) {
  const [open, setOpen] = useState<Surface | null>(null);
  const id = useId();
  return (
    <div className="flex flex-col gap-6">
      {CATEGORIES.map((category) => (
        <section key={category.title} aria-labelledby={`${id}-${category.title}`}>
          <h3
            id={`${id}-${category.title}`}
            className="pb-2 font-medium text-aui-xs text-aui-muted"
          >
            {category.title}
          </h3>
          <ul className="flex flex-col divide-y divide-aui-border rounded-aui-lg border border-aui-border">
            {category.items.map((item) => {
              const connected = clients.some((c) => c.surface === item.id);
              const expanded = open === item.id && !connected;
              const head = (
                <>
                  <span aria-hidden className="flex size-8 shrink-0 items-center justify-center">
                    {item.icon}
                  </span>
                  <span className="flex min-w-0 flex-1 flex-col">
                    <span className="text-aui-sm text-aui-fg">{item.name}</span>
                    <span className="text-aui-xs text-aui-muted">{item.hint}</span>
                  </span>
                </>
              );
              return (
                <li key={item.id} data-integration={item.id} className="flex flex-col">
                  {connected ? (
                    <div className="flex min-h-14 items-center gap-3 px-4 py-3">
                      {head}
                      <Pill tone="ok">{words.connected}</Pill>
                    </div>
                  ) : (
                    <button
                      type="button"
                      aria-expanded={expanded}
                      className="flex min-h-14 w-full items-center gap-3 rounded-aui-lg px-4 py-3 text-left transition-colors hover:bg-aui-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-accent motion-reduce:transition-none"
                      onClick={() => setOpen(expanded ? null : item.id)}
                    >
                      {head}
                      <ChevronDownIcon
                        size={16}
                        aria-hidden
                        className={`shrink-0 text-aui-muted ${expanded ? "rotate-180" : ""}`}
                      />
                    </button>
                  )}
                  {expanded && (
                    <IntegrationForm
                      surface={item.id}
                      name={item.name}
                      preset={presets?.find((p) => p.id === item.id && p.available) ?? null}
                      onConnected={() => {
                        setOpen(null);
                        onConnected();
                      }}
                    />
                  )}
                </li>
              );
            })}
          </ul>
        </section>
      ))}
    </div>
  );
}

/** One integration's setup, as numbered steps. */
function IntegrationForm({
  surface,
  name,
  preset,
  onConnected,
}: {
  surface: Surface;
  name: string;
  /** The workspace may install it by its own sign-in. */
  preset: ConnectionPreset | null;
  onConnected: () => void;
}) {
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  if (preset) {
    const install = () => {
      setBusy(true);
      setProblem(null);
      connectionApi
        .authorize(preset.id, {
          scope: "workspace",
          ...(preset.endpoint ? { endpoint: preset.endpoint } : {}),
        })
        .then((auth) => {
          sessionStorage.setItem("humagen.connection.provider", auth.provider ?? preset.id);
          window.location.assign(auth.url);
        })
        .catch((e) => {
          setBusy(false);
          setProblem(message(e));
        });
    };
    return (
      <div className="flex flex-col gap-3 pb-3">
        <ol className={stepList}>
          <Step n={1} title={words.install(name)} hint={words.installHint(name)}>
            <button type="button" className={primary} disabled={busy} onClick={install}>
              {words.install(name)}
            </button>
          </Step>
        </ol>
        <div className="px-4">
          <Problem message={problem} />
        </div>
      </div>
    );
  }
  return surface === "slack" ? (
    <SlackByHand onConnected={onConnected} />
  ) : (
    <GitHubByHand onConnected={onConnected} />
  );
}

/** The agents that may answer a message that names none, read once. */
function useAgents(): string[] {
  const [names, setNames] = useState<string[]>([]);
  useEffect(() => {
    let live = true;
    readWorkers().then(
      (n) => live && setNames(n),
      () => {},
    );
    return () => {
      live = false;
    };
  }, []);
  return names;
}

/**
 * The agent that answers a message naming none: the workspace's default or
 * entry agent, until another is chosen.
 */
function AgentPick({ value, onChange }: { value: string; onChange: (name: string) => void }) {
  const names = useAgents();
  const first = names.length ? preferredWorker(names) : "";
  useEffect(() => {
    if (!value && first) onChange(first);
  }, [value, first, onChange]);
  return (
    <Label text={words.agent}>
      <NativeSelect value={value} onChange={(e) => onChange(e.target.value)}>
        {names.map((n) => (
          <NativeSelectOption key={n} value={n}>
            {n}
          </NativeSelectOption>
        ))}
      </NativeSelect>
    </Label>
  );
}

/** Connects the app made by hand, and says why when it cannot. */
function useConnect(onConnected: () => void) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const connect = (input: ClientCreateInput) => {
    setBusy(true);
    setProblem(null);
    api
      .createClient(input)
      .then(onConnected)
      .catch((e) => setProblem(message(e)))
      .finally(() => setBusy(false));
  };
  return { busy, problem, connect };
}

const grid = "grid w-full min-w-0 gap-3 sm:grid-cols-2";
const stepList = "flex flex-col divide-y divide-aui-border border-aui-border border-t";

/** A Slack app made from the manifest and installed by hand, then its details pasted. */
function SlackByHand({ onConnected }: { onConnected: () => void }) {
  const [team, setTeam] = useState("");
  const [token, setToken] = useState("");
  const [signing, setSigning] = useState("");
  const [agent, setAgent] = useState("");
  const { busy, problem, connect } = useConnect(onConnected);
  const ready =
    /^[A-Z][A-Z0-9]{2,31}$/.test(team.trim()) &&
    token.trim().startsWith("xoxb-") &&
    !!signing.trim() &&
    !!agent;
  return (
    <form
      aria-label={words.slack}
      className="flex flex-col gap-3 pb-3"
      onSubmit={(e) => {
        e.preventDefault();
        if (!ready || busy) return;
        connect({
          id: "slack",
          name: words.slack,
          surface: "slack",
          identity: { team: team.trim() },
          default_agent: agent,
          agents: [],
          enabled: true,
          credentials: {
            token: { value: token.trim() },
            signing_secret: { value: signing.trim() },
          },
        });
      }}
    >
      <ol className={stepList}>
        <Step n={1} title={words.slackCreate} hint={words.slackCreateHint}>
          <a
            className={button}
            href="https://api.slack.com/apps?new_app=1"
            target="_blank"
            rel="noreferrer"
          >
            {words.slackOpen}
          </a>
        </Step>
        <Step n={2} title={words.slackInstall} hint={words.slackInstallHint} />
        <Step n={3} title={words.details} hint={words.detailsHint}>
          <div className={grid}>
            <Label text={words.team}>
              <input
                className={field}
                value={team}
                placeholder="T0123ABC"
                autoComplete="off"
                onChange={(e) => setTeam(e.target.value)}
              />
            </Label>
            <Label text={words.token}>
              <input
                className={field}
                type="password"
                autoComplete="off"
                placeholder="xoxb-…"
                value={token}
                onChange={(e) => setToken(e.target.value)}
              />
            </Label>
            <Label text={words.signing}>
              <input
                className={field}
                type="password"
                autoComplete="off"
                value={signing}
                onChange={(e) => setSigning(e.target.value)}
              />
            </Label>
          </div>
        </Step>
        <Step n={4} title={words.answers} hint={words.answersHint}>
          <div className={grid}>
            <AgentPick value={agent} onChange={setAgent} />
          </div>
          <button type="submit" className={primary} disabled={!ready || busy}>
            {busy ? words.connecting : words.connect}
          </button>
        </Step>
      </ol>
      <div className="px-4">
        <Problem message={problem} />
      </div>
    </form>
  );
}

const LOGIN = /^[A-Za-z0-9][A-Za-z0-9-]{0,38}(\[bot\])?$/;

/** A GitHub App made and installed by hand, then its details pasted. */
function GitHubByHand({ onConnected }: { onConnected: () => void }) {
  const [account, setAccount] = useState("");
  const [app, setApp] = useState("");
  const [installation, setInstallation] = useState("");
  const [key, setKey] = useState("");
  const [secret, setSecret] = useState("");
  const [login, setLogin] = useState("");
  const [agent, setAgent] = useState("");
  const { busy, problem, connect } = useConnect(onConnected);
  const ready =
    !!account.trim() &&
    /^[0-9]+$/.test(app.trim()) &&
    /^[0-9]+$/.test(installation.trim()) &&
    !!key.trim() &&
    !!secret.trim() &&
    LOGIN.test(login.trim()) &&
    !!agent;
  return (
    <form
      aria-label={words.github}
      className="flex flex-col gap-3 pb-3"
      onSubmit={(e) => {
        e.preventDefault();
        if (!ready || busy) return;
        connect({
          id: "github",
          name: words.github,
          surface: "github",
          identity: {
            owners: [account.trim()],
            app_id: app.trim(),
            installation: installation.trim(),
          },
          default_agent: agent,
          agents: [],
          enabled: true,
          github: { login: login.trim() },
          credentials: { token: { value: key.trim() }, signing_secret: { value: secret.trim() } },
        });
      }}
    >
      <ol className={stepList}>
        <Step n={1} title={words.githubCreate} hint={words.githubCreateHint}>
          <a
            className={button}
            href="https://github.com/settings/apps/new"
            target="_blank"
            rel="noreferrer"
          >
            {words.githubOpen}
          </a>
        </Step>
        <Step n={2} title={words.githubInstall} hint={words.githubInstallHint} />
        <Step n={3} title={words.details} hint={words.detailsHint}>
          <div className={grid}>
            <Label text={words.account}>
              <input
                className={field}
                value={account}
                autoComplete="off"
                onChange={(e) => setAccount(e.target.value)}
              />
            </Label>
            <Label text={words.appId}>
              <input
                className={field}
                inputMode="numeric"
                value={app}
                onChange={(e) => setApp(e.target.value)}
              />
            </Label>
            <Label text={words.installation}>
              <input
                className={field}
                inputMode="numeric"
                value={installation}
                onChange={(e) => setInstallation(e.target.value)}
              />
            </Label>
            <Label text={words.webhookSecret}>
              <input
                className={field}
                type="password"
                autoComplete="off"
                value={secret}
                onChange={(e) => setSecret(e.target.value)}
              />
            </Label>
            <div className="sm:col-span-2">
              <Label text={words.privateKey}>
                <textarea
                  className={`${field} h-auto min-h-20 py-2 font-mono text-aui-xs`}
                  rows={3}
                  spellCheck={false}
                  autoComplete="off"
                  value={key}
                  placeholder="-----BEGIN RSA PRIVATE KEY-----"
                  onChange={(e) => setKey(e.target.value)}
                />
              </Label>
            </div>
          </div>
        </Step>
        <Step n={4} title={words.answers} hint={words.answersHint}>
          <div className={grid}>
            <Label text={words.login}>
              <input
                className={field}
                value={login}
                autoComplete="off"
                placeholder={words.loginPlaceholder}
                onChange={(e) => setLogin(e.target.value)}
              />
            </Label>
            <AgentPick value={agent} onChange={setAgent} />
          </div>
          <button type="submit" className={primary} disabled={!ready || busy}>
            {busy ? words.connecting : words.connect}
          </button>
        </Step>
      </ol>
      <div className="px-4">
        <Problem message={problem} />
      </div>
    </form>
  );
}
