import { defaultCopy } from "@humagen/components";
import {
  CalendarIcon,
  ClockIcon,
  GitHubIcon,
  ListChecksIcon,
  MegaphoneIcon,
  ScrollTextIcon,
  SlackIcon,
  ZapIcon,
} from "@humagen/renderweb";
import { useCallback, useContext, useEffect, useRef, useState } from "react";
import type { Revision, Schedule, ScheduleView } from "./api.ts";
import { AgentTag, follow, ItemCard, itemGrid, Pill, Tag } from "./cards.tsx";
import { inWords } from "./cron.ts";
import { Housekeeping } from "./Housekeeping.tsx";
import type { ProjectRef } from "./projects.ts";
import { href, type Route } from "./route.ts";
import { ScheduleForm, Schedules } from "./Schedules.tsx";
import { SplitButton } from "./SplitButton.tsx";
import { type SchedulePreset, scheduleList } from "./schedulePresets.ts";
import {
  ago,
  button,
  Empty,
  MoreMenu,
  Page,
  PageChrome,
  Problem,
  SearchField,
  Segmented,
  SkeletonRows,
} from "./ui.tsx";

const words = defaultCopy.automations;
const sends = defaultCopy.schedules;

/**
 * Which tab of Automations is open: the automations there are, the examples,
 * or Housekeeping, what the system events' default handlers did.
 */
export type AutomationView = "examples" | "housekeeping" | undefined;

/** An example's mark: what it makes, in the console's own glyphs. */
const exampleIcons: Record<SchedulePreset["kind"], typeof ZapIcon> = {
  weekly_brief: ScrollTextIcon,
  weekly_update: MegaphoneIcon,
};

/** Examples sit two to a row, one on a phone. */
const exampleGrid = "grid min-w-0 grid-cols-1 gap-3 @xl:grid-cols-2";

const exampleName = (p: SchedulePreset) =>
  words.example[p.kind] ?? p.schedule.description ?? p.schedule.name;

/** What an example does: the first paragraph of its request, as the server words it. */
const exampleLine = (p: SchedulePreset) => p.schedule.text.split(/\n\s*\n/)[0]?.trim() ?? "";

const has = (query: string, ...fields: (string | undefined)[]) =>
  fields.some((f) => f?.toLowerCase().includes(query));

/**
 * Automations: work an agent starts without being asked, and where each
 * answer goes. What starts one is its trigger; a schedule is the one trigger
 * there is. Each run is a session. A GitHub request is not an automation: it
 * starts its own session, which answers where it was asked. Background work
 * (watches, goals and tasks) belongs to the session that carries it and is
 * listed in that session's Details, not here.
 *
 * Tabs: the automations there are; for a person who may make one, the
 * examples the server offers (RFC 0019), each a card that opens the form
 * filled with it. Nothing is made until Create Schedule. Search and New
 * Automation sit at the right of the tabs; New Automation's arrow starts from
 * an example too. With none yet, the list is one line and Browse Examples.
 * Housekeeping (RFC 0021), for anyone who reads runs, lists what each system
 * event's default handler did.
 */
export function Automations({
  schedules,
  presets = [],
  zone,
  loading = false,
  readError = false,
  agents,
  projects,
  can,
  view,
  job,
  onView,
  onChanged,
  onSchedule,
  onNavigate,
  onWorkItems,
}: {
  schedules: ScheduleView[];
  /** What the reader may make with one press: their Weekly Brief, until it is made. */
  presets?: SchedulePreset[];
  /** The reader's saved zone, which a new schedule is read in unless they change it. */
  zone?: string;
  loading?: boolean;
  readError?: boolean;
  agents: Revision[];
  projects: ProjectRef[];
  can: (permission: string) => boolean;
  /** The open tab. Examples is only for a person who may make one. */
  view?: AutomationView;
  /** Housekeeping's open handler, by its job. */
  job?: string;
  onView?: (view: AutomationView) => void;
  onChanged: () => void;
  onSchedule: (name: string) => void;
  onNavigate?: (route: Route) => void;
  /** Open the durable work items (/assignments), for a reader who may read them. */
  onWorkItems?: () => void;
}) {
  // The form while it is open, blank or filled with an example. The key draws it afresh for each.
  const [making, setMaking] = useState<{ key: number; initial?: Schedule } | null>(null);
  const opened = useRef(0);
  const [query, setQuery] = useState("");
  const canSchedule = can("schedules:write");
  // On a phone the tabs fill the shell's bar, so the toolbar is the first row under them.
  const { bar } = useContext(PageChrome);
  // With tabs, which a person who may make one or read runs has.
  const phone = !!bar && (canSchedule || can("runs:read"));
  const examples = canSchedule && view === "examples";
  // Housekeeping is for anyone who reads runs: each sees the runs whose input they may read.
  const canHousekeeping = can("runs:read");
  const housekeeping = canHousekeeping && view === "housekeeping";
  const start = (initial?: Schedule) => setMaking({ key: ++opened.current, initial });
  const q = query.trim().toLowerCase();
  const shownSchedules = q
    ? schedules.filter((s) => has(q, s.name, s.description, s.agent, s.text))
    : schedules;
  const shownExamples = q
    ? presets.filter((p) => has(q, exampleName(p), p.schedule.text, p.schedule.agent))
    : presets;
  // The toolbar stays put across both tabs and while the form is open: search
  // is there once there is anything to search, and New starts the form afresh.
  const searchable =
    !housekeeping &&
    !readError &&
    !loading &&
    (schedules.length > 0 || (canSchedule && presets.length > 0));
  const search = searchable && (
    <SearchField
      label={examples ? words.search.examples : words.search.list}
      value={query}
      onChange={setQuery}
      className={phone ? "min-w-0 flex-1" : "w-full sm:w-56"}
    />
  );
  const create = canSchedule && !housekeeping && (
    <SplitButton
      primary
      size="default"
      label={words.newSchedule}
      onClick={() => start()}
      menuLabel={words.startFrom}
      choices={presets.map((p) => ({ label: exampleName(p), onSelect: () => start(p.schedule) }))}
    />
  );
  // Durable work with an owner and a goal is started elsewhere; its list is one row away.
  const more = onWorkItems && (
    <MoreMenu
      items={[
        { label: words.workItems, icon: <ListChecksIcon size={14} />, onSelect: onWorkItems },
      ]}
    />
  );
  const noMatch = (
    <div className="py-6">
      <Empty inline title={words.noMatch} />
    </div>
  );
  return (
    <Page
      title={words.title}
      actions={
        !phone &&
        (search || create || more) && (
          <>
            {search}
            {create}
            {more}
          </>
        )
      }
    >
      {/* Customize's tabs head this page, so its own views are a choice under them. */}
      {(canSchedule || canHousekeeping) && (
        <Segmented<"list" | "examples" | "housekeeping">
          label={words.views.label}
          value={housekeeping ? "housekeeping" : examples ? "examples" : "list"}
          options={[
            { id: "list", label: words.views.list },
            ...(canSchedule ? [{ id: "examples" as const, label: words.views.examples }] : []),
            ...(canHousekeeping
              ? [{ id: "housekeeping" as const, label: words.views.housekeeping }]
              : []),
          ]}
          onChange={(next) => onView?.(next === "list" ? undefined : next)}
        />
      )}
      {phone && (search || create || more) && (
        <div className="flex min-w-0 items-center gap-2">
          {search}
          {create}
          {more}
        </div>
      )}
      {making && (
        <ScheduleForm
          key={making.key}
          agents={agents}
          projects={projects}
          initial={making.initial}
          zone={zone}
          onClose={() => setMaking(null)}
          onSaved={() => {
            setMaking(null);
            onChanged();
            // The new automation is on the list, so that is where the person lands.
            if (examples) onView?.(undefined);
          }}
        />
      )}
      {housekeeping ? (
        <Housekeeping job={job} canAdmin={can("agents:write")} onNavigate={onNavigate} />
      ) : readError ? (
        <Problem
          message="Could not load schedules."
          action={
            <button className={button} type="button" onClick={onChanged}>
              Retry
            </button>
          }
        />
      ) : loading ? (
        <SkeletonRows count={3} />
      ) : examples ? (
        !making &&
        (presets.length === 0 ? (
          <Empty title={words.noExamples} />
        ) : shownExamples.length === 0 ? (
          noMatch
        ) : (
          <ul className={exampleGrid} aria-label={words.views.examples}>
            {shownExamples.map((p) => {
              const Icon = exampleIcons[p.kind] ?? ZapIcon;
              return (
                <li key={p.kind} className="min-w-0">
                  {/* The whole card opens the form filled with this example. */}
                  <ItemCard
                    title={exampleName(p)}
                    onOpen={() => start(p.schedule)}
                    mark={
                      <span
                        aria-hidden
                        className="flex size-6 items-center justify-center rounded-aui bg-aui-fg/10 text-aui-muted"
                      >
                        <Icon size={14} />
                      </span>
                    }
                    description={exampleLine(p)}
                    descriptionLines={2}
                    figures={
                      <p className="flex min-w-0 items-center gap-1.5 text-aui-2xs text-aui-muted">
                        <ClockIcon size={12} aria-hidden />
                        <span className="truncate">
                          {inWords(p.schedule.expression, p.schedule.timezone)}
                        </span>
                      </p>
                    }
                  />
                </li>
              );
            })}
          </ul>
        ))
      ) : schedules.length === 0 ? (
        !making && (
          <Empty title={words.empty}>
            {canSchedule && presets.length > 0 && (
              <a
                href={href({ page: "automations", view: "examples" })}
                onClick={(event) => follow(event, onView && (() => onView("examples")))}
                className={`${button} mt-2 text-aui-fg`}
              >
                {words.browseExamples}
              </a>
            )}
          </Empty>
        )
      ) : shownSchedules.length === 0 ? (
        noMatch
      ) : (
        <ul className={itemGrid} aria-label={words.title}>
          {shownSchedules.map((s) => (
            <li key={s.name} className="min-w-0">
              <ItemCard
                title={s.name}
                // A real link, so a modified click opens the automation in a new tab.
                href={href({ page: "schedules", name: s.name })}
                onOpen={() => onSchedule(s.name)}
                time={s.recent[0] ? ago(s.recent[0].created_at) : undefined}
                status={
                  <Pill tone={s.paused ? "neutral" : "ok"}>
                    {s.paused ? words.paused : words.active}
                  </Pill>
                }
                facts={
                  <>
                    <Tag icon={<CalendarIcon size={12} />}>{inWords(s.expression, s.timezone)}</Tag>
                    <AgentTag name={s.agent} />
                    {s.deliver && (
                      <Tag
                        icon={
                          s.deliver === "slack" ? (
                            <SlackIcon size={12} />
                          ) : s.deliver === "github" ? (
                            <GitHubIcon size={12} />
                          ) : undefined
                        }
                      >
                        {sends.sentTo(s.deliver, s.deliver_to)}
                      </Tag>
                    )}
                  </>
                }
              />
            </li>
          ))}
        </ul>
      )}
    </Page>
  );
}

// A write can finish after the person leaves and reopens Automations.
const scheduleReaders = new Set<() => void>();

function schedulesChanged() {
  for (const read of scheduleReaders) read();
}

/** The list and detail share current schedules while the user moves between them. */
export function AutomationPage({
  selected,
  view,
  job,
  onNavigate,
  onView,
  agents,
  projects,
  can,
  tick,
  zone,
  onSchedule,
  onOpenRun,
  onOpenAgent,
  onWorkItems,
}: {
  /** Open the durable work items, for a reader who may read them. */
  onWorkItems?: () => void;
  selected?: string;
  /** The list's open tab. */
  view?: AutomationView;
  /** Housekeeping's open handler, by its job. */
  job?: string;
  onNavigate?: (route: Route) => void;
  onView?: (view: AutomationView) => void;
  agents: Revision[];
  projects: ProjectRef[];
  can: (permission: string) => boolean;
  tick: number;
  /** The reader's saved zone, which a new schedule is read in unless they change it. */
  zone?: string;
  onSchedule: (name: string | null) => void;
  onOpenRun: (id: string) => void;
  onOpenAgent: (name: string) => void;
}) {
  const [schedules, setSchedules] = useState<ScheduleView[] | null>(null);
  const [presets, setPresets] = useState<SchedulePreset[]>([]);
  const [readError, setReadError] = useState(false);
  const request = useRef(0);
  const canRead = can("schedules:read");
  const load = useCallback(() => {
    if (!canRead) return;
    const version = ++request.current;
    setReadError(false);
    scheduleList()
      .then((next) => {
        if (version !== request.current) return;
        setSchedules(next.schedules);
        setPresets(next.presets);
      })
      .catch(() => {
        if (version === request.current) setReadError(true);
      });
  }, [canRead]);

  useEffect(() => {
    scheduleReaders.add(load);
    return () => {
      scheduleReaders.delete(load);
      request.current += 1;
    };
  }, [load]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: a run changes recent history, so reread on the shared tick
  useEffect(load, [load, tick]);

  const props = {
    agents,
    projects,
    zone,
    schedules: canRead ? (schedules ?? []) : [],
    loading: canRead && schedules === null && !readError,
    readError: canRead && schedules === null && readError,
    onChanged: schedulesChanged,
  };
  return selected ? (
    <Schedules
      key={selected}
      {...props}
      selected={selected}
      onSelect={onSchedule}
      canWrite={can("schedules:write")}
      onScheduleChanged={(changed) => {
        if (scheduleReaders.has(load)) {
          setSchedules(
            (current) =>
              current?.map((schedule) => (schedule.name === changed.name ? changed : schedule)) ??
              null,
          );
        }
        // A list read that started before the write can carry its old state.
        schedulesChanged();
      }}
      onOpenRun={onOpenRun}
      onOpenAgent={onOpenAgent}
    />
  ) : (
    <Automations
      {...props}
      presets={presets}
      can={can}
      view={view}
      job={job}
      onView={onView}
      onSchedule={onSchedule}
      onNavigate={onNavigate}
      onWorkItems={onWorkItems}
    />
  );
}
