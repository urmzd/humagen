import { defaultCopy } from "@humagen/components";
import { CalendarIcon, GitHubIcon, SlackIcon } from "@humagen/renderweb";
import { useCallback, useEffect, useRef, useState } from "react";
import type { Revision, Schedule, ScheduleView } from "./api.ts";
import { AgentTag, ItemCard, itemGrid, Pill, Tag } from "./cards.tsx";
import { inWords } from "./cron.ts";
import type { ProjectRef } from "./projects.ts";
import { href } from "./route.ts";
import { ScheduleForm, Schedules } from "./Schedules.tsx";
import { type SchedulePreset, scheduleList } from "./schedulePresets.ts";
import { ago, button, Empty, Page, Problem, primary, Section, SkeletonRows } from "./ui.tsx";

const words = defaultCopy.automations;
const sends = defaultCopy.schedules;

/**
 * Automations: work an agent starts without being asked, and where each
 * answer goes. What starts one is its trigger; a schedule is the one trigger
 * there is. Each run is a session. A GitHub request is not an automation: it
 * starts its own session, which answers where it was asked. Background work
 * (watches, goals and tasks) belongs to the session that carries it and is
 * listed in that session's Details, not here.
 *
 * With none yet, the page is its title and one action: Start a Weekly Brief,
 * which opens the form filled with the reader's brief as the server words it
 * (RFC 0019). Nothing is made until Create Schedule.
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
  onChanged,
  onSchedule,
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
  onChanged: () => void;
  onSchedule: (name: string) => void;
}) {
  // The form while it is open, blank or filled with a preset.
  const [making, setMaking] = useState<{ initial?: Schedule } | null>(null);
  const canSchedule = can("schedules:write");
  return (
    <Page
      title={words.title}
      actions={
        !making &&
        canSchedule && (
          <button className={primary} type="button" onClick={() => setMaking({})}>
            {words.newSchedule}
          </button>
        )
      }
    >
      {making && (
        <ScheduleForm
          agents={agents}
          projects={projects}
          initial={making.initial}
          zone={zone}
          onClose={() => setMaking(null)}
          onSaved={() => {
            setMaking(null);
            onChanged();
          }}
        />
      )}
      {readError ? (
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
      ) : schedules.length === 0 ? (
        !making &&
        (canSchedule && presets.length > 0 ? (
          // Nothing yet: what the server offers, each a card to start from.
          <Section title={words.examples}>
            <ul className={itemGrid} aria-label={words.examples}>
              {presets.map((p) => (
                <li key={p.kind} className="min-w-0">
                  <ItemCard
                    title={words.example[p.kind]}
                    description={p.schedule.text}
                    facts={
                      <>
                        <Tag icon={<CalendarIcon size={12} />}>
                          {inWords(p.schedule.expression, p.schedule.timezone)}
                        </Tag>
                        <AgentTag name={p.schedule.agent} />
                      </>
                    }
                    actions={
                      <button
                        type="button"
                        className={button}
                        onClick={() => setMaking({ initial: p.schedule })}
                      >
                        {words.useExample}
                      </button>
                    }
                  />
                </li>
              ))}
            </ul>
          </Section>
        ) : (
          <Empty title={words.empty} />
        ))
      ) : (
        <ul className={itemGrid} aria-label={words.title}>
          {schedules.map((s) => (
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
  agents,
  projects,
  can,
  tick,
  zone,
  onSchedule,
  onOpenRun,
  onOpenAgent,
}: {
  selected?: string;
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
    <Automations {...props} presets={presets} can={can} onSchedule={onSchedule} />
  );
}
