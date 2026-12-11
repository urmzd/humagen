import { agentShown } from "./branding.ts";
import { AgentTag, ItemCard, PriorityPill, StatusPill, Tag } from "./cards.tsx";
import { type ProjectRef, readableProject } from "./projects.ts";
import { href, type Route } from "./route.ts";
import {
  type AgentSessionSummary,
  type Alert,
  alertPriority,
  openAlert,
  orderAlerts,
  sessionSource,
} from "./sessionCenter.ts";
import { ago } from "./ui.tsx";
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
