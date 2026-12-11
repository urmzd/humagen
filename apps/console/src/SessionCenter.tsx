import { approvalTitle, defaultCopy } from "@humagen/components";
import { ChevronRightIcon } from "@humagen/renderweb";
import { useCallback, useEffect, useRef, useState } from "react";
import { agentShown } from "./branding.ts";
import { AgentTag, ItemCard, PriorityPill, StatusPill, Tag } from "./cards.tsx";
import { needsYou } from "./conversationList.ts";
import { type ProjectRef, readableProject } from "./projects.ts";
import { inApp } from "./refChips.tsx";
import { href, type Route } from "./route.ts";
import {
  type AgentSessionSummary,
  type Alert,
  alertPriority,
  attentionAlerts,
  openAlert,
  orderAlerts,
  sessionCenter,
  sessionSource,
} from "./sessionCenter.ts";
import { AgentMark, ago } from "./ui.tsx";

const failure = (error: unknown) =>
  error instanceof Error ? error.message : "This could not be loaded. Try again.";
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
/** Use the same reader-specific waiting rows and session links as Sessions. */
export function HomeStarted({
  tick,
  onHasSessions,
}: {
  tick: unknown;
  onHasSessions: (has: boolean) => void;
}) {
  const [waiting, setWaiting] = useState<AgentSessionSummary[]>([]);
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick asks for a fresh read
  useEffect(() => {
    let live = true;
    sessionCenter.sessions({ roots: "true", mine: "true", status: "waiting", limit: "30" }).then(
      (page) => {
        if (live) setWaiting(page.sessions.filter((s) => needsYou(s.conversation)).slice(0, 3));
      },
      () => {
        if (live) setWaiting([]);
      },
    );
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
  if (!waiting.length) return null;
  return (
    <section
      aria-label={defaultCopy.supervision.needsYou}
      className="mx-4 mb-3 flex flex-col gap-1"
    >
      <a
        className="flex min-h-8 items-center gap-1 text-aui-muted text-aui-xs hover:text-aui-fg"
        href={href({ page: "sessions", status: "needs" })}
        onClick={inApp}
      >
        {defaultCopy.supervision.needsYou}
        <ChevronRightIcon size={13} />
      </a>
      {waiting.map(({ id, agent, conversation: t, title }) => (
        <a
          key={id}
          href={href({ page: "conversation", id })}
          onClick={inApp}
          className="flex min-h-10 items-center gap-3 rounded-aui px-2 text-aui-sm hover:bg-aui-hover pointer-coarse:min-h-11"
        >
          <span title={agentShown(agent)}>
            <AgentMark name={agent} size={20} state="waiting" />
          </span>
          <span className="min-w-0 flex-1 line-clamp-2">
            {(t.waiting_kind === "approval" && t.waiting_for
              ? approvalTitle({
                  tool: t.waiting_for,
                  summary: "Approve " + t.waiting_for.replaceAll("_", " "),
                })
              : t.waiting_for) ||
              title ||
              agentShown(agent)}
          </span>
          <ChevronRightIcon size={14} className="shrink-0 text-aui-muted" />
        </a>
      ))}
    </section>
  );
}
