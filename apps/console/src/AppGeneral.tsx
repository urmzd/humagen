import { defaultCopy } from "@humagen/components";
import { NativeSelect, NativeSelectOption } from "@humagen/renderweb/ui/native-select";
import { type ReactNode, useEffect, useId, useState } from "react";
import { AppCredentials } from "./AppCredentials.tsx";
import type { SaveApp } from "./AppPage.tsx";
import { api, type Channel, type Client, coworking } from "./api.ts";
import { appSections } from "./appAddress.ts";
import { appApi } from "./appApi.ts";
import { answerer, muteOf } from "./appFacts.ts";
import { useConnectionHealth } from "./ConnectionHealth.tsx";
import { follow, Pill } from "./cards.tsx";
import { type AppSection, href, type Route } from "./route.ts";
import { SettingLink, SettingRow, SettingsGroup, Switch } from "./SettingsParts.tsx";
import { TokenField } from "./TokenField.tsx";
import { AgentMark, button, field, Problem, Segmented } from "./ui.tsx";
import { entryOf, readWorkers } from "./workers.ts";

const words = defaultCopy.installedApps;
const ANY = "*";
const REPOSITORY = /^[^\s/]+\/[^\s/]+$/;

/** An on or off setting of an app. */
export function SwitchRow({
  label,
  hint,
  checked,
  disabled,
  onChange,
}: {
  label: string;
  hint?: string;
  checked: boolean;
  disabled: boolean;
  onChange: (on: boolean) => void;
}) {
  const id = useId();
  return (
    <SettingRow
      id={id}
      label={label}
      hint={hint}
      control={
        <Switch
          id={id}
          aria-describedby={hint ? `${id}-hint` : undefined}
          checked={checked}
          disabled={disabled}
          onChange={onChange}
        />
      }
    />
  );
}

/** A short text of an app, saved when the person leaves the field or presses Enter. */
function TextRow({
  label,
  hint,
  value,
  required = false,
  disabled,
  onSave,
}: {
  label: string;
  hint?: string;
  value: string;
  required?: boolean;
  disabled: boolean;
  onSave: (next: string) => Promise<boolean>;
}) {
  const id = useId();
  const [draft, setDraft] = useState(value);
  useEffect(() => setDraft(value), [value]);
  const commit = () => {
    const next = draft.trim();
    if (next === value || (required && !next)) return setDraft(value);
    void onSave(next).then((kept) => !kept && setDraft(value));
  };
  return (
    <SettingRow
      id={id}
      field
      label={label}
      hint={hint}
      control={
        <input
          id={id}
          className={field}
          aria-describedby={hint ? `${id}-hint` : undefined}
          value={draft}
          maxLength={80}
          disabled={disabled}
          onChange={(e) => setDraft(e.target.value)}
          onBlur={commit}
          onKeyDown={(e) => {
            if (e.key === "Enter") e.currentTarget.blur();
            if (e.key === "Escape") setDraft(value);
          }}
        />
      }
    />
  );
}

/** What an administrator sets on an app, on its own page. Each control saves as it is changed. */
export function AppGeneral({
  client,
  canWrite,
  canCheck,
  busy,
  save,
  onChanged,
  at,
  onNavigate,
}: {
  client: Client;
  canWrite: boolean;
  canCheck: boolean;
  busy: boolean;
  save: SaveApp;
  /** The app as it is after its credentials were changed. */
  onChanged: (client: Client) => void;
  /** The address of a page under the app's. */
  at: (section: AppSection) => Route;
  onNavigate: (route: Route) => void;
}) {
  const off = !canWrite || busy;
  const [agents, setAgents] = useState<string[]>([]);
  useEffect(() => {
    let live = true;
    // A platform role takes no work, so it is never offered.
    readWorkers()
      .then((names) => live && setAgents(names))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, []);
  const mute = muteOf(client);
  const health = useConnectionHealth({ provider: client.surface, client: client.id });
  const github = client.github ?? {};
  const setGitHub = (patch: Partial<NonNullable<Client["github"]>>) =>
    save({ github: { ...github, ...patch } });
  const limits = [
    client.limits?.max_concurrent && words.limits.atOnce(client.limits.max_concurrent),
    client.limits?.max_runs && words.limits.per(client.limits.max_runs, client.limits.period ?? ""),
  ].filter(Boolean);
  return (
    <div className="flex min-w-0 flex-col gap-8">
      <SettingsGroup title={words.state.title}>
        <SwitchRow
          label={words.state.enabled}
          hint={words.state.enabledHint}
          checked={client.enabled}
          disabled={off}
          onChange={(on) => void save({}, on)}
        />
        {mute && (
          <SettingRow
            label={words.places[mute]}
            hint={mute === "nothing" ? words.places.nothingHint : words.places.silentHint}
            control={
              <a
                className={button}
                href={href(at("capabilities"))}
                onClick={(e) => follow(e, () => onNavigate(at("capabilities")))}
              >
                {words.setUp}
              </a>
            }
          />
        )}
        <SettingRow
          label={words.state.access}
          hint={
            <>
              <output aria-live="polite">{health.said}</output>
              <Problem message={health.problem} />
            </>
          }
          control={
            canCheck && (
              <button
                type="button"
                className={button}
                disabled={health.busy}
                onClick={() => void health.check()}
              >
                {health.busy
                  ? defaultCopy.connectionHealth.checking
                  : defaultCopy.connectionHealth.test}
              </button>
            )
          }
        />
        <TextRow
          label={words.state.name}
          value={client.name}
          required
          disabled={off}
          onSave={(name) => save({ name })}
        />
      </SettingsGroup>

      <Answering client={client} agents={agents} off={off} save={save} />
      <Places client={client} at={at} onNavigate={onNavigate} />
      <Home client={client} off={off} save={save} />

      {client.surface === "github" && (
        <SettingsGroup title={words.github.title}>
          <TextRow
            label={words.github.login}
            hint={words.github.loginHint}
            value={github.login ?? ""}
            disabled={off}
            onSave={(login) => setGitHub({ login })}
          />
          <SwitchRow
            label={words.github.review}
            hint={words.github.reviewHint}
            checked={github.auto_review?.enabled === true}
            disabled={off}
            onChange={(enabled) =>
              void setGitHub({ auto_review: { ...github.auto_review, enabled } })
            }
          />
          <SwitchRow
            label={words.github.push}
            hint={words.github.pushHint}
            checked={github.push_pull_requests === true}
            disabled={off}
            onChange={(on) => void setGitHub({ push_pull_requests: on })}
          />
          <SwitchRow
            label={words.github.fix}
            checked={github.fix_pull_requests === true}
            disabled={off}
            onChange={(on) => void setGitHub({ fix_pull_requests: on })}
          />
          <SettingRow
            wide
            label={words.github.write}
            hint={words.github.writeHint}
            control={
              <TokenField
                label={words.github.write}
                value={github.action_repositories ?? []}
                free={(text) => REPOSITORY.test(text)}
                placeholder={words.github.writeAdd}
                empty={words.github.writeEmpty}
                disabled={off}
                onChange={(next) => void setGitHub({ action_repositories: next })}
              />
            }
          />
        </SettingsGroup>
      )}

      <AppCredentials client={client} canWrite={canWrite} onChanged={onChanged} />

      <SettingsGroup title={words.limits.title}>
        <SettingLink
          label={words.limits.label}
          now={limits.join(", ") || words.limits.none}
          to={href({ page: "settings", section: "limits" })}
          onOpen={() => onNavigate({ page: "settings", section: "limits" })}
        />
      </SettingsGroup>
    </div>
  );
}

/** What has a page of its own under the app's, each with how it stands now. */
function Places({
  client,
  at,
  onNavigate,
}: {
  client: Client;
  at: (section: AppSection) => Route;
  onNavigate: (route: Route) => void;
}) {
  const [channels, setChannels] = useState<number>();
  const [links, setLinks] = useState<number>();
  const { id, surface } = client;
  // A count that cannot be read is left out: the page it opens says why.
  useEffect(() => {
    let live = true;
    if (surface === "slack")
      appApi
        .clientBindings(id)
        .then((all) => live && setChannels(all.length))
        .catch(() => {});
    appApi
      .sourceLinkRules()
      .then((all) => live && setLinks(all.filter((r) => r.provider === surface).length))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [id, surface]);
  const named = Object.keys((surface === "slack" ? client.slack : client.github)?.people ?? {});
  const { capabilities } = client;
  const mute = muteOf(client);
  const now: Partial<Record<AppSection, ReactNode>> = {
    channels: channels !== undefined && words.places.linked(channels),
    rules: words.places.rules(client.github?.automations?.length ?? 0),
    people: words.places.named(named.length),
    links: links !== undefined && words.places.rules(links),
    capabilities: !capabilities ? (
      words.places.everything
    ) : mute ? (
      <Pill tone="warn">{words.places[mute]}</Pill>
    ) : (
      words.places.limited(capabilities.events?.length ?? 0, capabilities.actions?.length ?? 0)
    ),
  };
  return (
    <SettingsGroup title={words.places.title[surface]}>
      {appSections(client)
        .filter((section) => section !== "general")
        .map((section) => (
          <SettingLink
            key={section}
            label={words.sections[section]}
            now={now[section]}
            to={href(at(section))}
            onOpen={() => onNavigate(at(section))}
          />
        ))}
    </SettingsGroup>
  );
}

/** Who answers what names no agent, and which agents the app may reach at all. */
function Answering({
  client,
  agents,
  off,
  save,
}: {
  client: Client;
  agents: string[];
  off: boolean;
  save: SaveApp;
}) {
  const id = useId();
  const entry = entryOf();
  const listed = client.agents ?? [];
  const any = listed.includes(ANY);
  const own = client.default_agent ?? "";
  const resolved = client.default_resolved;
  // Who it would follow is known only while it follows; its own choice hides it.
  const followed = own ? undefined : resolved && answerer(resolved.agent);
  const reachesEntry = any || listed.includes(entry);
  const answering = resolved?.agent ?? own;
  const second = answering !== "" && answering !== ANY && answering !== entry && reachesEntry;
  const hint: ReactNode = own
    ? words.answers.own
    : !resolved
      ? words.answers.nobody
      : resolved.from === "entry"
        ? words.answers.followsEntry(answerer(resolved.agent))
        : words.answers.follows(answerer(resolved.agent));
  const known = [...new Set([...agents, own])].filter((name) => name && name !== ANY);
  return (
    <SettingsGroup title={words.answers.title}>
      <SettingRow
        id={id}
        field
        label={words.answers.agent}
        hint={hint}
        control={
          <NativeSelect
            id={id}
            aria-describedby={`${id}-hint`}
            className="w-full"
            value={own}
            disabled={off}
            onChange={(e) => void save({ default_agent: e.target.value })}
          >
            <NativeSelectOption value="">
              {own
                ? defaultCopy.workspaceDefault
                : followed
                  ? words.answers.follow(followed)
                  : words.answers.followNone}
            </NativeSelectOption>
            {(any || own === ANY) && (
              <NativeSelectOption value={ANY}>{answerer(ANY)}</NativeSelectOption>
            )}
            {known.map((name) => (
              <NativeSelectOption key={name} value={name}>
                {answerer(name)}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        }
      />
      {second && (
        <SettingRow
          muted
          label={words.answers.entryFirst(answerer(entry), answerer(answering))}
          control={
            !off && (
              <button type="button" className={button} onClick={() => void save({ agents: [] })}>
                {words.answers.only}
              </button>
            )
          }
        />
      )}
      <SettingRow
        label={words.answers.reach}
        control={
          <Segmented<"any" | "some">
            label={words.answers.reach}
            value={any ? "any" : "some"}
            options={[
              { id: "any", label: words.answers.any, disabled: off },
              { id: "some", label: words.answers.some, disabled: off },
            ]}
            onChange={(next) =>
              (next === "any") !== any && void save({ agents: next === "any" ? [ANY] : [] })
            }
          />
        }
      />
      {!any && (
        <SettingRow
          wide
          label={words.answers.someLabel}
          control={
            <TokenField
              label={words.answers.someLabel}
              value={listed}
              options={agents.map((name) => ({
                value: name,
                label: answerer(name),
                mark: <AgentMark name={name} size={16} />,
              }))}
              placeholder={words.answers.add}
              empty={words.answers.someEmpty}
              disabled={off}
              onChange={(next) => void save({ agents: next })}
            />
          }
        />
      )}
    </SettingsGroup>
  );
}

/** Where the sessions it starts outside a linked channel go. */
function Home({ client, off, save }: { client: Client; off: boolean; save: SaveApp }) {
  const projectId = useId();
  const channelId = useId();
  // `~` is the workspace, as no home at all is.
  const project = client.home?.project === "~" ? "" : (client.home?.project ?? "");
  const channel = client.home?.channel ?? "general";
  const [projects, setProjects] = useState<Awaited<ReturnType<typeof api.projects>>>([]);
  const [channels, setChannels] = useState<Channel[]>([]);
  useEffect(() => {
    let live = true;
    api
      .projects()
      .then((all) => live && setProjects(all))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, []);
  useEffect(() => {
    let live = true;
    setChannels([]);
    coworking
      .channels(project)
      .then((all) => live && setChannels(all))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [project]);
  const places = [...new Set(["general", ...channels.map((c) => c.name), channel])];
  return (
    <SettingsGroup title={words.home.title}>
      <SettingRow
        id={projectId}
        field
        label={words.home.project}
        hint={words.home.projectHint[client.surface]}
        control={
          <NativeSelect
            id={projectId}
            aria-describedby={`${projectId}-hint`}
            className="w-full"
            value={project}
            disabled={off}
            onChange={(e) =>
              void save({
                home: e.target.value ? { project: e.target.value, channel: "general" } : undefined,
              })
            }
          >
            <NativeSelectOption value="">{words.home.workspace}</NativeSelectOption>
            {project && !projects.some((p) => p.name === project) && (
              <NativeSelectOption value={project}>{project}</NativeSelectOption>
            )}
            {projects
              .filter((p) => p.name && p.name !== "~")
              .map((p) => (
                <NativeSelectOption key={p.name} value={p.name}>
                  {p.title || p.name}
                </NativeSelectOption>
              ))}
          </NativeSelect>
        }
      />
      <SettingRow
        id={channelId}
        field
        label={words.home.channel}
        control={
          <NativeSelect
            id={channelId}
            className="w-full"
            value={channel}
            disabled={off}
            onChange={(e) =>
              void save({ home: { project: project || "~", channel: e.target.value } })
            }
          >
            {places.map((name) => (
              <NativeSelectOption key={name} value={name}>
                #{name}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        }
      />
    </SettingsGroup>
  );
}
