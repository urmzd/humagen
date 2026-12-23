import { defaultCopy } from "@humagen/components";
import { AgentMark } from "./ui.tsx";

/**
 * A handoff in the transcript: one quiet line across the column, the person
 * who handed the session and the agent it went to, as an event, not a message.
 */
export function HandoffEvent({
  id,
  who,
  from,
  to,
}: {
  id: string;
  who: string;
  from: string;
  to: string;
}) {
  return (
    <div
      id={`message-${id}`}
      data-turn-id={id}
      data-handoff={to}
      role="note"
      className="flex items-center justify-center gap-2 py-1 text-aui-xs text-aui-muted"
    >
      <AgentMark name={to} size={16} />
      <span>{defaultCopy.whoAnswers.handedOff(who, from, to)}</span>
    </div>
  );
}

/**
 * A change of who answers in the transcript: one quiet line, as a handoff is,
 * naming the person who made it and the mode it is now.
 */
export function WhoAnswersEvent({
  id,
  who,
  to,
}: {
  id: string;
  who: string;
  from: string;
  to: string;
}) {
  return (
    <div
      id={`message-${id}`}
      data-turn-id={id}
      data-who-answers-change={to}
      role="note"
      className="flex items-center justify-center gap-2 py-1 text-aui-xs text-aui-muted"
    >
      <span>{defaultCopy.whoAnswers.changed(who, to)}</span>
    </div>
  );
}

/** What a message nothing answered, because it named no agent where one must be named, says under it. */
export function unansweredLine(m: { unanswered?: string }): string {
  return m.unanswered === "named" ? defaultCopy.whoAnswers.unanswered : "";
}
