import { defaultCopy } from "@humagen/components";
import { NativeSelect, NativeSelectOption } from "@humagen/renderweb/ui/native-select";
import { toast } from "@humagen/renderweb/ui/sonner";
import { type FormEvent, useCallback, useEffect, useId, useState } from "react";
import { SwitchRow } from "./AppGeneral.tsx";
import type { SaveApp } from "./AppPage.tsx";
import {
  api,
  type BridgeDirection,
  type Client,
  type ClientCapabilities,
  coworking,
  type Entry,
} from "./api.ts";
import { appApi } from "./appApi.ts";
import { peopleLines, readPeople } from "./appFacts.ts";
import { LinkedPeople } from "./ConnectedAccounts.tsx";
import { follow } from "./cards.tsx";
import { href } from "./route.ts";
import { SettingRow, SettingsGroup } from "./SettingsParts.tsx";
import { sourceProblem } from "./SourceLifecycle.tsx";
import {
  ago,
  boxedRow,
  button,
  Empty,
  field,
  Problem,
  SkeletonRows,
  textAction,
  textLink,
} from "./ui.tsx";

const words = defaultCopy.installedApps;
const bridge = defaultCopy.sourceOperations;
type Binding = Awaited<ReturnType<typeof appApi.clientBindings>>[number];
const directionOf = (b: { direction?: BridgeDirection }) => b.direction ?? "two_way";

/** The Slack channels linked to a project's channel, and which way each carries messages. */
export function AppChannels({ client, canWrite }: { client: Client; canWrite: boolean }) {
  const [bindings, setBindings] = useState<Binding[] | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const load = useCallback(
    () =>
      appApi
        .clientBindings(client.id)
        .then(setBindings)
        .catch((error) => setProblem(sourceProblem(error))),
    [client.id],
  );
  useEffect(() => {
    void load();
  }, [load]);
  const turn = async (binding: Binding, direction: BridgeDirection) => {
    setBusy(binding.slack_channel);
    setProblem(null);
    try {
      const channels = await coworking.channels(binding.project);
      const channel = channels.find((c) => c.name === binding.channel);
      // The channel's own version is saved, so a link that moved since it was shown is never overwritten.
      if (
        channel?.slack?.client !== client.id ||
        channel.slack.channel !== binding.slack_channel ||
        directionOf(channel.slack) !== directionOf(binding)
      )
        throw new Error(bridge.bindingChanged);
      await appApi.setSlackDirection(binding.project, channel, direction);
      toast.success(words.saved);
    } catch (error) {
      setProblem(sourceProblem(error));
    } finally {
      await load();
      setBusy(null);
    }
  };
  return (
    <SettingsGroup
      title={words.channels.title}
      hint={bridge.bridgeSemantics}
      count={bindings?.length}
    >
      <Problem message={problem} />
      {!bindings && !problem && <SkeletonRows count={2} height="2.75rem" />}
      {bindings?.length === 0 && (
        <SettingRow muted label={words.channels.none} hint={words.channels.hint} />
      )}
      {bindings?.map((b) => (
        <SettingRow
          key={`${b.slack_channel} ${b.project} ${b.channel}`}
          field
          label={
            <a
              href={href({ page: "project", name: b.project })}
              className={textLink}
              onClick={(e) => follow(e)}
            >
              {b.project || words.home.workspace} / #{b.channel}
            </a>
          }
          hint={b.slack_channel}
          control={
            <NativeSelect
              className="w-full"
              aria-label={words.channels.direction(b.slack_channel)}
              value={directionOf(b)}
              disabled={!canWrite || busy !== null}
              onChange={(e) => void turn(b, e.target.value as BridgeDirection)}
            >
              {Object.entries(bridge.directions).map(([value, label]) => (
                <NativeSelectOption key={value} value={value}>
                  {label}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          }
        />
      ))}
    </SettingsGroup>
  );
}

/** Who a surface's own accounts are here: the ones an administrator names, and the ones people linked. */
export function AppPeople({
  client,
  canWrite,
  canUnlink,
  busy,
  save,
}: {
  client: Client;
  canWrite: boolean;
  canUnlink: boolean;
  busy: boolean;
  save: SaveApp;
}) {
  const id = useId();
  const named = (client.surface === "slack" ? client.slack?.people : client.github?.people) ?? {};
  const kept = peopleLines(named);
  const [draft, setDraft] = useState(kept);
  const [problem, setProblem] = useState<string | null>(null);
  // The Slack app the server starts takes its people from the server's own file each time.
  const fromFile = client.managed === "app";
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const { people, bad } = readPeople(draft);
    if (bad) return setProblem(words.people.badLine(bad));
    setProblem(null);
    const saved = await save(
      client.surface === "slack"
        ? { slack: { ...client.slack, people } }
        : { github: { ...client.github, people } },
    );
    if (!saved) return;
    setDraft(peopleLines(people));
    toast.success(words.saved);
  };
  return (
    <div className="flex min-w-0 flex-col gap-8">
      <SettingsGroup
        title={words.people.title}
        hint={fromFile ? words.people.fromFile : words.people.hint[client.surface]}
      >
        {fromFile || !canWrite ? (
          kept ? (
            Object.entries(named).map(([account, person]) => (
              <SettingRow
                key={account}
                label={account}
                control={<span className="text-aui-sm text-aui-muted">{person}</span>}
              />
            ))
          ) : (
            <SettingRow muted label={words.people.none} />
          )
        ) : (
          <form className="flex flex-col gap-3 p-4" onSubmit={(e) => void submit(e)}>
            <Problem message={problem} />
            <label htmlFor={id} className="sr-only">
              {words.people.label}
            </label>
            <textarea
              id={id}
              className={field}
              rows={Math.min(12, Math.max(4, draft.split("\n").length + 1))}
              spellCheck={false}
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
            />
            <button
              type="submit"
              className={`${button} self-end`}
              disabled={busy || draft.trim() === kept}
            >
              {words.save}
            </button>
          </form>
        )}
      </SettingsGroup>
      <LinkedPeople client={client.id} canUnlink={canUnlink} />
    </div>
  );
}

/**
 * What an app takes in and may do, each saved as it is turned. They only
 * tighten what an agent's own tools and the workspace's policies allow.
 */
export function AppCapabilities({
  client,
  canWrite,
  onChanged,
}: {
  client: Client;
  canWrite: boolean;
  /** The app's record moved on with this one, so whoever holds it reads it again. */
  onChanged: () => void;
}) {
  const [record, setRecord] = useState<ClientCapabilities | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const load = useCallback(
    () =>
      appApi
        .clientCapabilities(client.id)
        .then(setRecord)
        .catch((error) => setProblem(sourceProblem(error))),
    [client.id],
  );
  useEffect(() => {
    void load();
  }, [load]);
  const off = !canWrite || busy || record?.managed === true;
  const on = (items: { id: string; enabled: boolean }[], id?: string, enabled?: boolean) =>
    items.filter((i) => (i.id === id ? enabled : i.enabled)).map((i) => i.id);
  /** Saves the whole record with one of its parts turned. */
  const turn = async (
    patch: Partial<{ events: string[]; actions: string[]; deliver_outcomes: boolean }>,
  ) => {
    if (!record || off) return;
    setBusy(true);
    setProblem(null);
    try {
      setRecord(
        await appApi.saveClientCapabilities(client.id, {
          version: record.version,
          events: on(record.events),
          actions: on(record.actions),
          deliver_outcomes: record.deliver_outcomes,
          ...patch,
        }),
      );
      onChanged();
    } catch (error) {
      setProblem(sourceProblem(error));
      // Someone else may have changed it: what is shown is always what is kept.
      await load();
    } finally {
      setBusy(false);
    }
  };
  if (!record)
    return problem ? <Problem message={problem} /> : <SkeletonRows count={5} height="2.75rem" />;
  const categories = defaultCopy.operations.categories as Record<string, string>;
  const events = bridge.eventNames as Record<string, string>;
  return (
    <div className="flex min-w-0 flex-col gap-8">
      <Problem message={problem} />
      <SettingsGroup
        title={words.capabilities.events}
        hint={record.legacy ? words.capabilities.defaults : undefined}
        actions={
          !off &&
          record.events.some((e) => !e.enabled) && (
            <button
              type="button"
              className={button}
              onClick={() => void turn({ events: record.events.map((e) => e.id) })}
            >
              {words.capabilities.all}
            </button>
          )
        }
      >
        {record.events.map((event) => (
          <SwitchRow
            key={event.id}
            label={events[event.id] ?? event.id}
            checked={event.enabled}
            disabled={off}
            onChange={(enabled) => void turn({ events: on(record.events, event.id, enabled) })}
          />
        ))}
      </SettingsGroup>
      <SettingsGroup
        title={words.capabilities.actions}
        hint={bridge.capabilitiesHint}
        actions={
          <>
            <a
              className={textAction}
              href={href({ page: "action-policy" })}
              onClick={(e) => follow(e)}
            >
              {words.capabilities.policies}
            </a>
            {!off && (!record.deliver_outcomes || record.actions.some((a) => !a.enabled)) && (
              <button
                type="button"
                className={button}
                onClick={() =>
                  void turn({ actions: record.actions.map((a) => a.id), deliver_outcomes: true })
                }
              >
                {words.capabilities.all}
              </button>
            )}
          </>
        }
      >
        <SwitchRow
          label={words.capabilities.outcomes}
          checked={record.deliver_outcomes}
          disabled={off}
          onChange={(enabled) => void turn({ deliver_outcomes: enabled })}
        />
        {record.actions.length === 0 && <SettingRow muted label={words.capabilities.noActions} />}
        {record.actions.map((action) => (
          <SwitchRow
            key={action.id}
            label={action.description || action.id}
            hint={categories[action.category] ?? action.category}
            checked={action.enabled}
            disabled={off}
            onChange={(enabled) => void turn({ actions: on(record.actions, action.id, enabled) })}
          />
        ))}
      </SettingsGroup>
    </div>
  );
}

/** What the surface brought in lately. The journal names a surface and not an app, and says so. */
export function AppActivity({ surface }: { surface: Client["surface"] }) {
  const [entries, setEntries] = useState<Entry[] | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    api
      .journal({ origin: surface, window: "24h", limit: "30" })
      .then((r) => live && setEntries(r))
      .catch((error) => live && setProblem(sourceProblem(error)));
    return () => {
      live = false;
    };
  }, [surface]);
  if (!entries)
    return problem ? <Problem message={problem} /> : <SkeletonRows count={5} height="2.75rem" />;
  return (
    <SettingsGroup
      title={words.activity.title}
      hint={words.activity.hint(words.surfaces[surface])}
      list
    >
      {entries.length === 0 && (
        <li className={boxedRow}>
          <Empty inline title={words.activity.none} />
        </li>
      )}
      {entries.map((entry) => (
        <li key={entry.seq} className={boxedRow}>
          <span className="min-w-0 break-words text-aui-sm">{entry.type}</span>
          <span className="text-aui-xs text-aui-muted">{ago(entry.at)}</span>
        </li>
      ))}
    </SettingsGroup>
  );
}
