import { defaultCopy } from "@humagen/components";
import { ClockIcon } from "@humagen/renderweb";
import { StateMark } from "@humagen/web";
import { SessionState } from "./cards.tsx";
import { needsYou, rowState } from "./conversationList.ts";
import type { AgentSessionSummary } from "./sessionCenter.ts";
import { StopMark } from "./sessionStops.tsx";
import { MoreMenu } from "./ui.tsx";

/*
 * How a session stands where it is listed, in words: whether it waits on the
 * reader and for what, and whether its work is still going, so the list can
 * offer Stop. The listing decides all of it, from the run ledger and the
 * reader's own questions (`waiting_on_you`), never the console.
 */

const words = defaultCopy.supervision;

export { needsYou };
/** Work in it is still going, a run working or waiting on a person, so Stop can end it. */
export function sessionLive(s: Pick<AgentSessionSummary, "status" | "conversation">): boolean {
  return s.status === "working" || s.status === "waiting" || s.conversation.active > 0;
}

/**
 * A Sessions row's status. One that waits on the reader is a "Needs you"
 * mark with what it waits for, such as "approve plan.md"; one that waits on
 * someone else says so with what for, beside a clock; any other is the
 * state's shape and word. A stop asked and not yet recorded reads Stopping.
 * What it waits for is said in a bounded width, and only on a wide table
 * (60rem) beside the mark, so the session's name keeps its room.
 */
export function SessionStatus({
  session,
  stopping = false,
}: {
  session: AgentSessionSummary;
  stopping?: boolean;
}) {
  const t = session.conversation;
  if (stopping) return <SessionState status="stopping" />;
  if (needsYou(t)) {
    const what = words.needsYouFor(t.waiting_for ?? "", t.waiting_kind);
    return (
      <span className="flex min-w-0 items-center gap-2" data-status="needs-you">
        <StateMark state="needs-you" word={words.needsYou} />
        {what && (
          <span
            className="hidden max-w-[5rem] truncate text-aui-muted text-aui-xs @min-[60rem]:inline-block"
            title={what}
          >
            {what}
          </span>
        )}
      </span>
    );
  }
  const waits =
    (t.waiting ?? 0) > 0 ? rowState(t, defaultCopy.sidebar.state, { session: true }) : undefined;
  if (waits)
    return (
      <span
        className="flex min-w-0 items-center gap-2 text-aui-muted text-aui-xs"
        data-status="waiting"
      >
        <ClockIcon size={14} aria-hidden />
        <span
          className="min-w-0 max-w-[4rem] truncate @min-[60rem]:max-w-[7rem]"
          title={waits.text}
        >
          {waits.text}
        </span>
      </span>
    );
  return <SessionState status={session.status} />;
}

/**
 * A listed session's ⋯ while its work goes, for a person who may stop it:
 * Stop asks the session and its child sessions to stop. It reads Stopping,
 * and cannot be pressed again, until the listing has no live run.
 */
export function SessionRowMenu({
  title,
  stopping,
  onStop,
}: {
  title: string;
  stopping: boolean;
  onStop: () => void;
}) {
  return (
    <MoreMenu
      label={words.moreFor(title)}
      items={[
        {
          label: stopping ? words.stopping : words.stop,
          icon: <StopMark />,
          disabled: stopping,
          onSelect: onStop,
        },
      ]}
    />
  );
}
