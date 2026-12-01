import { defaultCopy } from "@humagen/components";
import { useCallback, useEffect, useRef, useState } from "react";
import type { ProjectView } from "./api.ts";
import { agentShown } from "./branding.ts";
import {
  AgentCell,
  AgentTag,
  FilterSelect,
  ItemCard,
  PriorityPill,
  StatusDot,
  StatusPill,
  Tag,
} from "./cards.tsx";
import { type Column, DataTable } from "./DataTable.tsx";
import { type ProjectRef, readableProject } from "./projects.ts";
import { href, type Route, SESSION_PLACES, type SessionPlaceFilter } from "./route.ts";
import {
  type AgentSessionSummary,
  type Alert,
  alertPriority,
  attentionAlerts,
  holdsAnAlertOnly,
  isRootSession,
  openAlert,
  orderAlerts,
  sessionCenter,
  sessionSource,
} from "./sessionCenter.ts";
import { sessionSourceLink } from "./sourceLink.ts";
import { referenceOf } from "./trace.ts";
import {
  ago,
  LoadMore,
  Page,
  Problem,
  SearchField,
  Segmented,
  SkeletonRows,
  textAction,
} from "./ui.tsx";

const places = defaultCopy.places;

/** Where a root session started, as the place filter names it. */
export function placeOfSession(s: AgentSessionSummary): SessionPlaceFilter | undefined {
  const where = sessionSource(s);
  return where === "Slack"
    ? "slack"
    : where === "GitHub"
      ? "github"
      : where === "Scheduled"
        ? "schedule"
        : where === "Console"
          ? "console"
          : s.parent.startsWith("slack://")
            ? "slack"
            : s.parent.startsWith("github://")
              ? "github"
              : s.parent.startsWith("schedule://")
                ? "schedule"
                : undefined;
}

const failure = (error: unknown) =>
  error instanceof Error ? error.message : "This could not be loaded. Try again.";
type SessionState = "working" | "waiting" | "done" | "failed" | "stopped";
/**
 * The alerts that wait on the reader, and how many. The count is asked for on
 * its own first, a small bounded read, so Home's line and the badge show it
 * without waiting for the alerts; once they are read the count is theirs.
 */
export function useSessionAttention(canRead: boolean, tick: unknown) {
  const [alerts, setAlerts] = useState<Alert[]>([]);
  const [count, setCount] = useState(0);
  const request = useRef(0);
  // Whether the alerts have been read: until then the count comes by itself.
  const listed = useRef(false);
  const [problem, setProblem] = useState<string>();
  const refresh = useCallback(() => {
    const generation = ++request.current;
    if (!canRead) {
      setAlerts([]);
      setCount(0);
      return;
    }
    if (!listed.current)
      sessionCenter.waiting().then(
        (n) => {
          if (generation === request.current && !listed.current) setCount(n);
        },
        () => {},
      );
    sessionCenter.alerts({ mine: "true", state: "open" }).then(
      (rows) => {
        if (generation !== request.current) return;
        const mine = orderAlerts(rows.filter((a) => !!a.session));
        listed.current = true;
        setAlerts(mine);
        setCount(attentionAlerts(mine).length);
        setProblem(undefined);
      },
      (e) => {
        if (generation === request.current) setProblem(failure(e));
      },
    );
  }, [canRead]);
  useEffect(() => {
    refresh();
    const timer = window.setInterval(refresh, 30_000);
    return () => {
      request.current++;
      window.clearInterval(timer);
    };
  }, [refresh, tick]);
  return { alerts, problem, refresh, count };
}
export function AlertMark({ alert }: { alert: Alert }) {
  return <PriorityPill priority={alertPriority(alert)} />;
}
/**
 * One session a person started, as a card. What its agents did is inside it,
 * under each response, so the card opens it and lists nothing beneath.
 */
export function SessionRow({
  session,
  go,
  alerts = [],
  projects = [],
  workspaceName,
}: {
  projects?: ProjectRef[];
  workspaceName?: string;
  session: AgentSessionSummary;
  go: (route: Route) => void;
  alerts?: Alert[];
}) {
  const attention = orderAlerts(alerts.filter((a) => a.session === session.id && openAlert(a)))[0];
  return (
    <li className="min-w-0">
      <ItemCard
        title={session.title || agentShown(session.agent)}
        href={href({ page: "conversation", id: session.id })}
        time={<time dateTime={session.updated_at}>{ago(session.updated_at)}</time>}
        onOpen={() => go({ page: "conversation", id: session.id })}
        facts={
          <>
            <StatusPill status={session.status} />
            {attention && <AlertMark alert={attention} />}
            <AgentTag name={session.agent} />
            <Tag>{readableProject(session.project, projects, workspaceName)}</Tag>
            <Tag>{sessionSource(session)}</Tag>
          </>
        }
      />
    </li>
  );
}
/**
 * Where a session started. A GitHub one links to its issue or pull request,
 * above the row's own link, so it opens GitHub and not the session.
 */
function SessionWhere({ session }: { session: AgentSessionSummary }) {
  const where = sessionSource(session);
  const link = sessionSourceLink(session.parent);
  if (!link?.url) return <>{where}</>;
  return (
    <a
      href={link.url}
      target="_blank"
      rel="noreferrer"
      title={link.label}
      aria-label={`${where}: ${link.label}`}
      className="relative z-10 rounded-aui-sm underline underline-offset-4 hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent"
    >
      {where}
    </a>
  );
}
/** The Sessions table's columns: what it is, who answered, how it stands, where, when. */
function sessionColumns(
  alerts: Alert[],
  projects: ProjectRef[],
  workspaceName?: string,
): Column<AgentSessionSummary>[] {
  return [
    {
      name: "Session",
      cell: (s) => {
        const attention = orderAlerts(alerts.filter((a) => a.session === s.id && openAlert(a)))[0];
        return (
          <span className="flex min-w-0 items-center gap-2">
            <span className="truncate">{s.title || agentShown(s.agent)}</span>
            {attention && (
              <>
                {/* Read apart from the title: "Deploy failed, Urgent". */}
                <span className="sr-only">, </span>
                <AlertMark alert={attention} />
              </>
            )}
          </span>
        );
      },
    },
    {
      name: "Agent",
      hide: "sm",
      cell: (s) => <AgentCell name={s.agent} shown={agentShown(s.agent)} />,
    },
    { name: "Status", cell: (s) => <StatusDot status={s.status} /> },
    {
      name: "Project",
      hide: "md",
      cell: (s) => readableProject(s.project, projects, workspaceName),
    },
    { name: "Where", hide: "lg", cell: (s) => <SessionWhere session={s} /> },
    {
      name: "Updated",
      cell: (s) => <time dateTime={s.updated_at}>{ago(s.updated_at)}</time>,
    },
  ];
}

export function SessionsPage({
  route,
  go,
  projects = [],
  workspaceName,
  alerts = [],
  tick,
}: {
  route: Extract<Route, { page: "sessions" }>;
  go: (route: Route, opts?: { replace?: boolean }) => void;
  projects?: ProjectView[];
  workspaceName?: string;
  alerts?: Alert[];
  tick: unknown;
}) {
  const [sessions, setSessions] = useState<AgentSessionSummary[]>();
  const [next, setNext] = useState("");
  const [problem, setProblem] = useState<string>();
  const [busy, setBusy] = useState(false);
  const filters = {
    roots: "true",
    mine: "true",
    ...(route.status ? { status: route.status } : {}),
    ...(route.project ? { project: route.project } : {}),
    ...(route.agent ? { agent: route.agent } : {}),
    // An item's sessions are the ones rooted at its address.
    ...(route.item ? { parent: route.item } : {}),
  };
  const key = JSON.stringify(filters);
  const loadedKey = useRef("");
  const currentKey = useRef(key);
  currentKey.current = key;
  useEffect(() => {
    let live = true;
    if (loadedKey.current !== key) {
      setSessions(undefined);
      setNext("");
    }
    loadedKey.current = key;
    setProblem(undefined);
    sessionCenter.sessions(JSON.parse(key)).then(
      (r) => {
        if (live) {
          setSessions(r.sessions.filter(isRootSession));
          setNext(r.next);
        }
      },
      (e) => {
        if (live) setProblem(failure(e));
      },
    );
    return () => {
      live = false;
    };
  }, [key, tick]);
  const more = async () => {
    setBusy(true);
    try {
      const r = await sessionCenter.sessions({ ...filters, after: next });
      if (currentKey.current !== key) return;
      setSessions((old) => [...(old ?? []), ...r.sessions.filter(isRootSession)]);
      setNext(r.next);
    } catch (e) {
      setProblem(failure(e));
    } finally {
      setBusy(false);
    }
  };
  // Newest first. An alert marks its session's row and does not move it; a
  // session that only holds an alert is in Alerts, not here.
  const shown = (sessions ?? []).filter(
    (s) =>
      !holdsAnAlertOnly(s.conversation) &&
      (!route.q || `${s.title} ${s.agent}`.toLowerCase().includes(route.q.toLowerCase())) &&
      (!route.place || placeOfSession(s) === route.place),
  );
  shown.sort((a, b) => Date.parse(b.updated_at) - Date.parse(a.updated_at));
  return (
    <Page title="Sessions">
      <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center">
        <SearchField
          label="Search sessions"
          value={route.q ?? ""}
          // Typing replaces the address, so Back leaves the page rather than each letter.
          onChange={(q) => go({ ...route, q: q || undefined }, { replace: true })}
          placeholder="Search by title or agent"
          className="sm:w-72"
        />
        <Segmented<SessionState | "any">
          label="Session state"
          value={route.status ?? "any"}
          options={[
            { id: "any", label: "Any" },
            { id: "working", label: "Working" },
            { id: "waiting", label: "Waiting" },
            { id: "done", label: "Done" },
            { id: "failed", label: "Failed" },
          ]}
          onChange={(v) => go({ ...route, status: v === "any" ? undefined : v })}
        />
        <FilterSelect
          label={places.label}
          value={route.place ?? ""}
          onChange={(v) =>
            go({
              ...route,
              place: (SESSION_PLACES as readonly string[]).includes(v)
                ? (v as SessionPlaceFilter)
                : undefined,
            })
          }
          options={[
            { value: "", label: places.any },
            ...SESSION_PLACES.map((p) => ({ value: p, label: places[p] })),
          ]}
        />
        {route.item && (
          <span className="inline-flex items-center gap-2 text-aui-sm">
            <a
              href={href({ page: "item", address: route.item })}
              onClick={(event) => {
                event.preventDefault();
                if (route.item) go({ page: "item", address: route.item });
              }}
              className="rounded-aui underline decoration-aui-border underline-offset-2 hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent"
            >
              {places.item(referenceOf(route.item).label)}
            </a>
            <button
              type="button"
              className={textAction}
              onClick={() => go({ ...route, item: undefined })}
            >
              {places.clearItem}
            </button>
          </span>
        )}
        {projects.length > 1 && (
          <div className="sm:ml-auto">
            <FilterSelect
              label="Session project"
              value={route.project ?? ""}
              onChange={(v) => go({ ...route, project: v || undefined })}
              options={[
                { value: "", label: "All projects" },
                ...projects.map((p) => ({
                  value: p.name,
                  label: readableProject(p.name, projects, workspaceName),
                })),
              ]}
            />
          </div>
        )}
      </div>
      <Problem message={problem ?? null} />
      {!sessions && !problem ? (
        <SkeletonRows count={4} />
      ) : shown.length ? (
        <DataTable
          label="Sessions"
          rows={shown}
          rowKey={(s) => s.id}
          columns={sessionColumns(alerts, projects, workspaceName)}
          link={(s) => ({
            href: href({ page: "conversation", id: s.id }),
            onOpen: () => go({ page: "conversation", id: s.id }),
          })}
        />
      ) : (
        <p className="text-aui-sm text-aui-muted">No sessions match these filters.</p>
      )}
      {next && <LoadMore busy={busy} onMore={() => void more()} />}
    </Page>
  );
}
/**
 * Home is the greeting and the chat bar, with nothing listed under it:
 * projects, artifacts and sessions are each one entry of the menu. This draws
 * nothing. It reads only whether the person has started anything yet, which
 * decides the starters above the bar.
 */
export function HomeStarted({
  tick,
  onHasSessions,
}: {
  tick: unknown;
  onHasSessions: (has: boolean) => void;
}) {
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick asks for a fresh read
  useEffect(() => {
    let live = true;
    sessionCenter.sessions({ roots: "true", mine: "true", limit: "1" }).then(
      (r) => {
        if (live) onHasSessions(r.sessions.length > 0);
      },
      () => {},
    );
    return () => {
      live = false;
    };
  }, [tick, onHasSessions]);
  return null;
}
