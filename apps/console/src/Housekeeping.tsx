import { defaultCopy } from "@humagen/components";
import { SettingsIcon } from "@humagen/renderweb";
import { useCallback, useEffect, useState } from "react";
import type {
  HousekeepingEvent,
  HousekeepingRun,
} from "../../../packages/client/src/generated/types.ts";
import { ApiError } from "./api.ts";
import { agentShown } from "./branding.ts";
import { follow, Pill, type Tone } from "./cards.tsx";
import { DataTable } from "./DataTable.tsx";
import { ago, dollars } from "./format.ts";
import { href, type Route } from "./route.ts";
import { eventsApi } from "./systemEventsApi.ts";
import { AgentMark, button, Empty, LoadMore, Problem, SkeletonRows } from "./ui.tsx";

const words = defaultCopy.housekeeping;

const outcomeTone: Record<string, Tone> = {
  done: "ok",
  failed: "bad",
  stopped: "warn",
  skipped: "neutral",
};

/** Who did a job: its agent, the rules, or the model that named a session. */
function doer(r: { agent?: string; model?: string }) {
  if (r.agent)
    return (
      <span className="flex min-w-0 items-center gap-2">
        <AgentMark name={r.agent} size={16} />
        <span className="truncate">{agentShown(r.agent)}</span>
      </span>
    );
  return (
    <span className="truncate text-aui-muted">
      {r.model === "rules" ? words.rules : (r.model ?? "")}
    </span>
  );
}

/**
 * Automations › Housekeeping (RFC 0021): one row for each default handler,
 * with its runs and cost over 7 days and its last run. Opening a row lists
 * its runs. Everyone sees only runs whose input they may read, and cost only
 * with billing:read. An admin's row links to its item in Events, and an
 * admin sees the events its group set aside, to send them again.
 */
export function Housekeeping({
  job,
  canAdmin,
  onNavigate,
}: {
  /** The handler open, by its job; none lists every handler. */
  job?: string;
  canAdmin: boolean;
  onNavigate?: (route: Route) => void;
}) {
  const [rows, setRows] = useState<HousekeepingEvent[] | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const read = useCallback(() => {
    eventsApi
      .housekeepingEvents()
      .then((r) => setRows(r.events))
      .catch((e) => setProblem(e instanceof ApiError ? e.message : words.couldNotRead));
  }, []);
  useEffect(() => read(), [read]);
  const open = (route: Route) => ({
    href: href(route),
    onOpen: onNavigate ? () => onNavigate(route) : undefined,
  });

  const row = job ? rows?.find((r) => r.housekeeping === job) : undefined;
  if (job)
    return (
      <HandlerRuns job={job} row={row} canAdmin={canAdmin} onSent={read} onNavigate={onNavigate} />
    );
  return (
    <>
      <Problem message={problem} />
      {!rows ? (
        <SkeletonRows count={5} />
      ) : (
        <DataTable<HousekeepingEvent>
          label={words.label}
          rows={rows}
          rowKey={(r) => r.key}
          link={(r) => open({ page: "automations", view: "housekeeping", job: r.housekeeping })}
          columns={[
            { name: words.columns.handler, cell: (r) => r.job },
            {
              name: words.columns.agent,
              cell: (r) =>
                r.off ? (
                  <span className="text-aui-muted">{defaultCopy.systemEvents.off}</span>
                ) : (
                  doer({ agent: r.agent, model: r.agent ? undefined : r.last?.model })
                ),
              hide: "sm",
            },
            { name: words.columns.runs, cell: (r) => r.runs },
            ...(rows.some((r) => r.spend_micros)
              ? [
                  {
                    name: words.columns.cost,
                    cell: (r: HousekeepingEvent) => dollars(r.spend_micros ?? 0),
                    hide: "lg" as const,
                  },
                ]
              : []),
            {
              name: words.columns.last,
              cell: (r) => (r.last ? ago(r.last.at) : ""),
              hide: "sm",
            },
            ...(canAdmin
              ? [
                  {
                    name: "",
                    cell: (r: HousekeepingEvent) => <GroupState row={r} />,
                  },
                ]
              : []),
          ]}
          control={
            canAdmin
              ? (r) => {
                  const route: Route = { page: "settings", section: "events", event: r.key };
                  return (
                    <a
                      href={href(route)}
                      aria-label={`${words.edit}: ${r.job}`}
                      title={words.edit}
                      className="relative z-10 flex size-8 items-center justify-center rounded-aui-md text-aui-muted hover:bg-aui-hover hover:text-aui-fg"
                      onClick={(event) =>
                        follow(event, onNavigate ? () => onNavigate(route) : undefined)
                      }
                    >
                      <SettingsIcon size={16} />
                    </a>
                  );
                }
              : undefined
          }
          controlLabel={words.edit}
        />
      )}
    </>
  );
}

/** How a handler's consumer group stands, for an admin: behind, or events set aside. */
function GroupState({ row }: { row: HousekeepingEvent }) {
  const dead = (row.group?.dead_count ?? 0) + (row.notice_group?.dead_count ?? 0);
  if (dead > 0) return <Pill tone="bad">{words.setAside(dead)}</Pill>;
  if (row.group?.behind || row.notice_group?.behind) return <Pill tone="warn">{words.behind}</Pill>;
  return null;
}

/** One handler's runs, newest first, a page at a time, and what its group set aside. */
function HandlerRuns({
  job,
  row,
  canAdmin,
  onSent,
  onNavigate,
}: {
  job: string;
  row?: HousekeepingEvent;
  canAdmin: boolean;
  onSent: () => void;
  onNavigate?: (route: Route) => void;
}) {
  const [runs, setRuns] = useState<HousekeepingRun[] | null>(null);
  const [next, setNext] = useState("");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const page = useCallback(
    (before?: string) => {
      setBusy(true);
      eventsApi
        .housekeepingRuns(job, before)
        .then((r) => {
          setRuns((had) => (before ? [...(had ?? []), ...r.runs] : r.runs));
          setNext(r.next);
        })
        .catch((e) => setProblem(e instanceof ApiError ? e.message : words.couldNotRead))
        .finally(() => setBusy(false));
    },
    [job],
  );
  useEffect(() => page(), [page]);
  const back: Route = { page: "automations", view: "housekeeping" };
  const send = (id: string) => {
    setProblem(null);
    setNotice(null);
    eventsApi
      .retryDeadEvent(id)
      .then(() => {
        setNotice(words.sent);
        onSent();
        page();
      })
      .catch(() => setProblem(words.couldNotSend));
  };
  const name = row?.job ?? job;
  const dead = canAdmin ? [...(row?.group?.dead ?? []), ...(row?.notice_group?.dead ?? [])] : [];
  const billing = runs?.some((r) => r.spend_micros) ?? false;
  return (
    <>
      <nav aria-label={words.back} className="flex items-center justify-between gap-2 text-aui-sm">
        <a
          className="text-aui-muted hover:text-aui-fg"
          href={href(back)}
          onClick={(event) => follow(event, onNavigate ? () => onNavigate(back) : undefined)}
        >
          {words.back}
        </a>
        {canAdmin && row && (
          <a
            className={button}
            href={href({ page: "settings", section: "events", event: row.key })}
            onClick={(event) =>
              follow(
                event,
                onNavigate
                  ? () => onNavigate({ page: "settings", section: "events", event: row.key })
                  : undefined,
              )
            }
          >
            {words.edit}
          </a>
        )}
      </nav>
      <h2 className="font-medium text-aui-base">{name}</h2>
      <Problem message={problem} />
      {notice && <p className="text-aui-sm text-aui-muted">{notice}</p>}
      {dead.length > 0 && (
        <section aria-labelledby="set-aside" className="flex flex-col gap-2">
          <h3 id="set-aside" className="text-aui-sm font-medium">
            {words.deadTitle}
          </h3>
          <ul className="flex flex-col gap-1.5">
            {dead.map((d) => (
              <li
                key={d.id}
                className="flex items-center gap-3 rounded-aui-lg bg-aui-hover/50 px-4 py-2 text-aui-sm"
              >
                <span className="min-w-0 flex-1">
                  <span className="block truncate">{d.error}</span>
                  <span className="block text-aui-xs text-aui-muted">
                    {d.type} · {ago(d.at)}
                  </span>
                </span>
                <button type="button" className={button} onClick={() => send(d.id)}>
                  {words.sendAgain}
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}
      {!runs ? (
        <SkeletonRows count={5} />
      ) : runs.length === 0 ? (
        <Empty title={words.empty} />
      ) : (
        <>
          <DataTable<HousekeepingRun>
            label={words.runsLabel(name)}
            rows={runs}
            rowKey={(r) => r.id}
            link={(r) => {
              const route: Route | undefined = r.alert
                ? { page: "alerts", alert: r.alert }
                : r.session
                  ? { page: "conversation", id: r.session }
                  : undefined;
              return route
                ? { href: href(route), onOpen: onNavigate ? () => onNavigate(route) : undefined }
                : { href: href(back) };
            }}
            columns={[
              {
                name: words.columns.produced,
                cell: (r) => r.produced || words.outcomes[r.outcome],
              },
              { name: words.columns.agent, cell: (r) => doer(r), hide: "sm" },
              {
                name: words.columns.outcome,
                cell: (r) => (
                  <Pill tone={outcomeTone[r.outcome] ?? "neutral"}>
                    {words.outcomes[r.outcome] ?? r.outcome}
                  </Pill>
                ),
                hide: "md",
              },
              ...(billing
                ? [
                    {
                      name: words.columns.cost,
                      cell: (r: HousekeepingRun) => dollars(r.spend_micros ?? 0),
                      hide: "lg" as const,
                    },
                  ]
                : []),
              { name: words.columns.when, cell: (r) => ago(r.at) },
            ]}
          />
          {next && <LoadMore busy={busy} onMore={() => page(next)} />}
        </>
      )}
    </>
  );
}
