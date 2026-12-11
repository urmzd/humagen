import { defaultCopy } from "@humagen/components";
import { GitHubIcon, PlusIcon, SlackIcon } from "@humagen/renderweb";
import { type ReactNode, useEffect, useState } from "react";
import { ApiError, type AgentSlackApp as App, api } from "./api.ts";
import { Pill } from "./cards.tsx";
import { SettingRow, SettingsGroup } from "./SettingsParts.tsx";
import { boxedRow, boxedRows, button, field, menuRow, Popover, Problem, primary } from "./ui.tsx";

const words = defaultCopy.agentSlackApp;

export type Integration = "slack" | "github";

/**
 * Where an agent meets people outside the console, one place for all of
 * them: the ones set up, each a row with its state, and Add Integration for
 * the rest. Choosing one opens its setup as numbered steps, and nothing of it
 * shows until then. The workspace's own Slack and GitHub apps answer for
 * every agent whatever is set here.
 */
export function AgentIntegrations({
  name,
  canLink,
  canEdit = true,
  open: opened = null,
  github,
  githubSet,
}: {
  name: string;
  /** clients:write: may connect a Slack app. */
  canLink: boolean;
  /** May change the agent, so set up its GitHub review rules. */
  canEdit?: boolean;
  /** The setup open when the page opens, from an old Slack or GitHub address. */
  open?: Integration | null;
  /** This agent's GitHub review rules. */
  github: ReactNode;
  /** Its review rules differ from the defaults, so GitHub counts as set up. */
  githubSet: boolean;
}) {
  const [app, setApp] = useState<App | null>(null);
  const [open, setOpen] = useState<Integration | null>(opened);
  const [problem, setProblem] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    api
      .agentSlackApp(name)
      .then((a) => live && setApp(a))
      .catch((e) => live && setProblem(e instanceof ApiError ? e.message : words.failed));
    return () => {
      live = false;
    };
  }, [name]);

  const slackSet = !!app?.client;
  const addable: { id: Integration; label: string; icon: ReactNode }[] = [
    ...(!slackSet && canLink
      ? [{ id: "slack" as const, label: "Slack bot", icon: <SlackIcon size={14} /> }]
      : []),
    ...(!githubSet && canEdit
      ? [{ id: "github" as const, label: "GitHub reviews", icon: <GitHubIcon size={14} /> }]
      : []),
  ];
  const set = [slackSet && "slack", githubSet && "github"].filter(Boolean) as Integration[];

  return (
    <div className="flex flex-col gap-8">
      <SettingsGroup
        title="Integrations"
        hint="The workspace's Slack and GitHub apps answer for every agent. These are this agent's own."
        actions={
          addable.length > 0 ? (
            <Popover
              label="Add Integration"
              className={button}
              align="right"
              button={
                <>
                  <PlusIcon size={14} />
                  Add Integration
                </>
              }
            >
              {(close) => (
                <div className="flex flex-col">
                  {addable.map((a) => (
                    <button
                      key={a.id}
                      type="button"
                      className={menuRow()}
                      onClick={() => {
                        setOpen(a.id);
                        close();
                      }}
                    >
                      {a.icon}
                      {a.label}
                    </button>
                  ))}
                </div>
              )}
            </Popover>
          ) : undefined
        }
      >
        {set.length === 0 ? (
          <SettingRow
            muted
            label="None yet"
            hint="Add one to give this agent a presence of its own."
          />
        ) : (
          set.map((id) =>
            id === "slack" ? (
              <SettingRow
                key={id}
                label={
                  <span className="flex items-center gap-2">
                    <SlackIcon size={16} />
                    Slack bot
                  </span>
                }
                hint={app?.client ? words.connectedAs(app.client) : undefined}
                control={<Pill tone="ok">{words.connected}</Pill>}
              />
            ) : (
              <SettingRow
                key={id}
                label={
                  <span className="flex items-center gap-2">
                    <GitHubIcon size={16} />
                    GitHub reviews
                  </span>
                }
                hint="Its own rules for approving and blocking pull requests."
                control={
                  <button type="button" className={button} onClick={() => setOpen("github")}>
                    Edit
                  </button>
                }
              />
            ),
          )
        )}
      </SettingsGroup>
      <Problem message={problem} />

      {/* The steps take a bot token and a signing secret: only for someone who may connect one. */}
      {open === "slack" && app && !slackSet && !canLink && (
        <p className="text-aui-sm text-aui-muted">{words.askAdmin}</p>
      )}
      {open === "slack" && app && !slackSet && canLink && (
        <SlackSteps
          name={name}
          app={app}
          onConnected={(a) => {
            setApp(a);
            setOpen(null);
          }}
          onCancel={() => setOpen(null)}
        />
      )}
      {open === "github" && (
        <div className="flex flex-col gap-3">
          {github}
          {!githubSet && (
            <button type="button" className={`${button} self-start`} onClick={() => setOpen(null)}>
              Cancel
            </button>
          )}
        </div>
      )}
    </div>
  );
}

/** A Slack bot for this agent, set up in three numbered steps. */
function SlackSteps({
  name,
  app,
  onConnected,
  onCancel,
}: {
  name: string;
  app: App;
  onConnected: (app: App) => void;
  onCancel: () => void;
}) {
  const [token, setToken] = useState("");
  const [signing, setSigning] = useState("");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const connect = () => {
    setBusy(true);
    setProblem(null);
    api
      .linkAgentSlackApp(name, token.trim(), signing.trim())
      .then(onConnected)
      .catch((e) => setProblem(e instanceof ApiError ? e.message : words.failed))
      .finally(() => setBusy(false));
  };
  return (
    <SettingsGroup
      title="Set up a Slack bot"
      hint="People mention it and message it by its own name and picture."
      actions={
        <button type="button" className={button} onClick={onCancel}>
          Cancel
        </button>
      }
    >
      <ol className={`${boxedRows} border-0`} data-testid="agent-slack-app">
        <Step
          n={1}
          title="Create the app in Slack"
          hint="Its manifest is made from this agent's look."
        >
          <a className={button} href={app.create_url} target="_blank" rel="noreferrer">
            {words.create}
          </a>
        </Step>
        <Step
          n={2}
          title="Install it to your workspace"
          hint="Then upload this agent's picture as its icon."
        />
        <Step n={3} title="Paste its credentials" hint="Slack says which app and bot they are.">
          <div className="grid w-full min-w-0 gap-2 sm:grid-cols-2">
            <input
              aria-label={words.token}
              className={field}
              type="password"
              autoComplete="off"
              value={token}
              placeholder={`${words.token} (xoxb-…)`}
              onChange={(e) => setToken(e.target.value)}
            />
            <input
              aria-label={words.signing}
              className={field}
              type="password"
              autoComplete="off"
              value={signing}
              placeholder={words.signing}
              onChange={(e) => setSigning(e.target.value)}
            />
          </div>
          <button
            type="button"
            className={primary}
            disabled={busy || !token.trim().startsWith("xoxb-") || !signing.trim()}
            onClick={connect}
          >
            {words.connect}
          </button>
        </Step>
      </ol>
      <Problem message={problem} />
    </SettingsGroup>
  );
}

/** One numbered step: its number, what to do, and what it takes. Set up's integrations use it too. */
export function Step({
  n,
  title,
  hint,
  children,
}: {
  n: number;
  title: string;
  hint?: string;
  children?: ReactNode;
}) {
  return (
    <li className={`${boxedRow} items-start justify-start`}>
      <span
        aria-hidden
        className="flex size-6 shrink-0 items-center justify-center rounded-full border border-aui-border text-aui-xs tabular-nums text-aui-muted"
      >
        {n}
      </span>
      <span className="flex min-w-0 flex-1 flex-col gap-2">
        <span className="flex flex-col">
          <span className="text-aui-sm text-aui-fg">{title}</span>
          {hint && <span className="text-aui-xs text-aui-muted">{hint}</span>}
        </span>
        {children && <span className="flex flex-wrap items-center gap-2">{children}</span>}
      </span>
    </li>
  );
}
