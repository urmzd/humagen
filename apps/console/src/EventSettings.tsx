import { defaultCopy } from "@humagen/components";
import { Input } from "@humagen/renderweb/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@humagen/renderweb/ui/select";
import { Switch } from "@humagen/renderweb/ui/switch";
import { useCallback, useEffect, useState } from "react";
import type { EventItem } from "../../../packages/client/src/generated/types.ts";
import { ApiError, api, type EventSetting, type Settings } from "./api.ts";
import { agentShown } from "./branding.ts";
import { follow, Pill } from "./cards.tsx";
import { DataTable } from "./DataTable.tsx";
import { dollars } from "./format.ts";
import { href, type Route } from "./route.ts";
import { SettingsFormRow, settingHint } from "./SettingsFormRow.tsx";
import { eventsApi } from "./systemEventsApi.ts";
import { AgentMark, button, Problem, pageLede, pageTitle, SkeletonRows } from "./ui.tsx";

const words = defaultCopy.systemEvents;

/** The value the picker gives the event's default handler. */
const DEFAULT = "default:";

/** Who handles an event now, in words: its agent, or the platform's own default. */
function handlerOf(e: EventItem): string {
  const agent = e.setting.agent || e.default;
  if (agent) return agentShown(agent);
  return e.default_note ?? words.automatic;
}

/** What an event's job did over 7 days, with its cost for someone who may read it. */
function weekOf(e: EventItem): string {
  if (!e.housekeeping) return "";
  return words.week(e.runs, e.spend_micros ? dollars(e.spend_micros) : undefined);
}

/** The same, in a table's cell under its "Last 7 days" heading. */
function weekShort(e: EventItem): string {
  if (!e.housekeeping) return "";
  return e.spend_micros ? `${e.runs} · ${dollars(e.spend_micros)}` : String(e.runs);
}

/**
 * Settings › Workspace › Events (RFC 0021): each system event with the agent
 * that acts on it, what it produces, its last 7 days and whether it is on.
 * Opening one shows its picker, which lists only agents that meet its
 * contract, its switch where off is safe, and its own settings.
 */
export function EventSettings({
  open,
  canEdit,
  workspace,
  onWorkspace,
  onNavigate,
}: {
  /** The event open, by key; none shows the list. */
  open?: string;
  canEdit: boolean;
  workspace: Settings | null;
  onWorkspace: (next: Settings) => void;
  onNavigate?: (route: Route) => void;
}) {
  const [events, setEvents] = useState<EventItem[] | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const read = useCallback(() => {
    eventsApi
      .settingsEvents()
      .then((r) => setEvents(r.events))
      .catch((e) => setProblem(e instanceof ApiError ? e.message : words.couldNotRead));
  }, []);
  useEffect(() => read(), [read]);

  const go = (route: Route) => () => onNavigate?.(route);
  const save = (key: string, patch: Partial<EventSetting>, rest?: Partial<Settings>) => {
    if (!workspace || !events) return;
    setProblem(null);
    const current = events.find((e) => e.key === key);
    const stored = workspace.events ?? {};
    const next: Record<string, EventSetting> = { ...stored };
    next[key] = { ...(stored[key] ?? {}), ...pick(current?.setting), ...patch };
    const { router: _, ...body } = { ...workspace, ...rest, events: next };
    api
      .saveSettings(body)
      .then((saved) => {
        onWorkspace(saved);
        read();
      })
      .catch((e) => setProblem(e instanceof ApiError ? e.message : words.couldNotSave));
  };

  const item = open ? events?.find((e) => e.key === open) : undefined;
  if (open && events && !item)
    return (
      <>
        <h1 className={pageTitle}>{words.notFound}</h1>
        <button
          type="button"
          className={`${button} self-start`}
          onClick={go({ page: "settings", section: "events" })}
        >
          {words.back}
        </button>
      </>
    );
  if (item)
    return (
      <EventDetail
        item={item}
        canEdit={canEdit && !!workspace}
        workspace={workspace}
        problem={problem}
        onSave={save}
        onNavigate={onNavigate}
      />
    );
  return (
    <>
      <header className="pb-2">
        <h1 className={pageTitle}>{words.title}</h1>
        {!canEdit && <p className={pageLede}>{words.readOnly}</p>}
      </header>
      <Problem message={problem} />
      {!events ? (
        <SkeletonRows count={6} />
      ) : (
        <DataTable<EventItem>
          label={words.label}
          rows={events}
          rowKey={(e) => e.key}
          link={(e) => {
            const route: Route = { page: "settings", section: "events", event: e.key };
            return { href: href(route), onOpen: go(route) };
          }}
          columns={[
            { name: words.columns.event, cell: (e) => e.name },
            {
              name: words.columns.handler,
              cell: (e) => <Handler item={e} />,
              hide: "sm",
            },
            { name: words.columns.produces, cell: (e) => e.produces, hide: "lg" },
            { name: words.columns.week, cell: (e) => weekShort(e), hide: "lg" },
            {
              name: words.columns.state,
              cell: (e) =>
                e.switch ? (
                  <Pill tone={e.setting.off ? "neutral" : "ok"}>
                    {e.setting.off ? words.off : words.on}
                  </Pill>
                ) : null,
            },
          ]}
        />
      )}
    </>
  );
}

/** Only what a write carries of an effective setting: the server fills the rest in. */
function pick(s?: EventSetting): EventSetting {
  if (!s) return {};
  const out: EventSetting = {};
  if (s.agent) out.agent = s.agent;
  if (s.off) out.off = s.off;
  if (s.dispatch) out.dispatch = s.dispatch;
  if (s.rename !== undefined) out.rename = s.rename;
  if (s.max_length) out.max_length = s.max_length;
  return out;
}

/** The handler's mark and name, or the platform's default in words. */
function Handler({ item }: { item: EventItem }) {
  const agent = item.setting.agent || item.default;
  return (
    <span className="flex min-w-0 items-center gap-2">
      {agent && <AgentMark name={agent} size={16} />}
      <span className="truncate">{handlerOf(item)}</span>
    </span>
  );
}

/** One event, open: its picker, its switch and its own settings. */
function EventDetail({
  item,
  canEdit,
  workspace,
  problem,
  onSave,
  onNavigate,
}: {
  item: EventItem;
  canEdit: boolean;
  workspace: Settings | null;
  problem: string | null;
  onSave: (key: string, patch: Partial<EventSetting>, rest?: Partial<Settings>) => void;
  onNavigate?: (route: Route) => void;
}) {
  const v = item.setting;
  const id = `event-${item.key.replace(/[^a-z]/g, "-")}`;
  const back: Route = { page: "settings", section: "events" };
  const runs: Route | undefined = item.housekeeping
    ? { page: "automations", view: "housekeeping", job: item.housekeeping }
    : undefined;
  const link = (route: Route, label: string) => (
    <a
      className={`${button} self-start`}
      href={href(route)}
      onClick={(event) => follow(event, onNavigate ? () => onNavigate(route) : undefined)}
    >
      {label}
    </a>
  );
  const chosen = v.agent && v.agent !== item.default ? v.agent : DEFAULT;
  const contract = item.contract;
  return (
    <>
      <nav aria-label={words.back} className="text-aui-sm">
        <a
          className="text-aui-muted hover:text-aui-fg"
          href={href(back)}
          onClick={(event) => follow(event, onNavigate ? () => onNavigate(back) : undefined)}
        >
          {words.back}
        </a>
      </nav>
      <header className="pb-2">
        <h1 className={pageTitle}>{item.name}</h1>
        {!canEdit && <p className={pageLede}>{words.readOnly}</p>}
      </header>
      <Problem message={problem} />
      <div className="border-t border-aui-border">
        {item.switch && (
          <SettingsFormRow
            id={`${id}-on`}
            label={words.switchLabel}
            description={words.switchHint}
            compact
          >
            <Switch
              id={`${id}-on`}
              aria-describedby={`${id}-on-hint`}
              checked={!v.off}
              disabled={!canEdit}
              onCheckedChange={(on) => onSave(item.key, { off: !on })}
            />
          </SettingsFormRow>
        )}
        <SettingsFormRow
          id={`${id}-agent`}
          label={words.handler}
          description={item.pick ? words.handlerHint : undefined}
        >
          {item.pick ? (
            <div className="min-w-0 rounded-md border border-input bg-aui-surface">
              <Select
                value={chosen}
                disabled={!canEdit || (item.switch && !!v.off)}
                onValueChange={(name) => onSave(item.key, { agent: name === DEFAULT ? "" : name })}
              >
                <SelectTrigger
                  id={`${id}-agent`}
                  aria-describedby={`${id}-agent-hint`}
                  className="w-full min-w-0 border-0 px-3 shadow-none focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-fg focus-visible:ring-0 dark:bg-transparent"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent align="start">
                  <SelectItem value={DEFAULT}>
                    {words.defaultChoice(item.default ? agentShown(item.default) : words.automatic)}
                  </SelectItem>
                  {item.agents
                    .filter((name) => name !== item.default)
                    .map((name) => (
                      <SelectItem key={name} value={name}>
                        <AgentMark name={name} size={16} />
                        {agentShown(name)}
                      </SelectItem>
                    ))}
                </SelectContent>
              </Select>
            </div>
          ) : (
            <p className="text-aui-sm">
              <Handler item={item} />
            </p>
          )}
        </SettingsFormRow>
        {item.key === "session.started" && (
          <>
            <SettingsFormRow
              id={`${id}-rename`}
              label={words.rename}
              description={words.renameHint}
              compact
            >
              <Switch
                id={`${id}-rename`}
                aria-describedby={`${id}-rename-hint`}
                checked={v.rename !== false}
                disabled={!canEdit || !!v.off}
                onCheckedChange={(on) => onSave(item.key, { rename: on })}
              />
            </SettingsFormRow>
            <SettingsFormRow
              id={`${id}-length`}
              label={words.maxLength}
              description={words.maxLengthHint}
            >
              <Input
                id={`${id}-length`}
                aria-describedby={`${id}-length-hint`}
                type="number"
                min={20}
                max={200}
                step={1}
                disabled={!canEdit || !!v.off}
                defaultValue={v.max_length ?? 60}
                key={v.max_length}
                onBlur={(e) => {
                  const n = Number(e.target.value);
                  if (n && n !== v.max_length) onSave(item.key, { max_length: n });
                }}
              />
            </SettingsFormRow>
          </>
        )}
        {item.key === "turn.ended" && workspace && (
          <SettingsFormRow
            id={`${id}-review`}
            label={words.memoryReview}
            description={words.memoryReviewHint}
            compact
          >
            <Switch
              id={`${id}-review`}
              aria-describedby={`${id}-review-hint`}
              checked={workspace.memory_auto_approve}
              disabled={!canEdit || !!v.off}
              onCheckedChange={(next) => onSave(item.key, {}, { memory_auto_approve: next })}
            />
          </SettingsFormRow>
        )}
        <SettingsFormRow id={`${id}-produces`} label={words.produces} link>
          <p className="text-aui-sm">{item.produces}</p>
          {item.housekeeping && <p className={settingHint}>{weekOf(item)}</p>}
        </SettingsFormRow>
        <SettingsFormRow id={`${id}-contract`} label={words.contract} link>
          <p className="text-aui-sm">
            {words.contractLine(
              words.tools[contract.tools] ?? contract.tools,
              words.models[contract.model] ?? contract.model,
            )}
          </p>
          <p className={settingHint}>{contract.output}</p>
          <p className={settingHint}>
            {words.reads}: {contract.reads}
          </p>
        </SettingsFormRow>
        {item.many && (
          <SettingsFormRow
            id={`${id}-automations`}
            label={words.automations}
            description={words.automationsHint}
            link
          >
            {link({ page: "automations" }, words.openAutomations)}
          </SettingsFormRow>
        )}
      </div>
      {runs && link(runs, words.seeRuns)}
    </>
  );
}
