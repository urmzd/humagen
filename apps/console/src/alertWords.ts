import { failureLine } from "@humagen/adapter/run";
import { defaultCopy } from "@humagen/components";
import { agentShown } from "./branding.ts";
import type { Alert } from "./sessionCenter.ts";

/*
 * An alert in the words a person reads it in: the agent it is about by the
 * name people see, never its handle, and where it came from in plain words,
 * never its kind's handle.
 */

/**
 * An alert's title with the agent it is about called by its shown name, as
 * the platform's titles that start with the agent's handle read: "lead
 * failed" is "Lead failed", and the checks it lists in words. Any other title
 * is as it was written.
 */
export function alertTitle(a: Pick<Alert, "title" | "agent">): string {
  // The checks an answer failed are named by their handles: "needs review: step_limit".
  return calledByName(a.agent, a.title).replace(/ needs review: [\w, ]+$/, (checks) =>
    checks.replaceAll("_", " "),
  );
}

/** Text that starts with an agent's handle, starting with its shown name instead. */
function calledByName(agent: string | undefined, text: string): string {
  if (!agent || !text.startsWith(agent)) return text;
  const rest = text.slice(agent.length);
  // A handle that only begins a longer word is not the agent.
  if (rest && !/^[\s:,]/.test(rest)) return text;
  return `${agentShown(agent)}${rest}`;
}

/**
 * The probable cause of an alert. Where the rules had no words for a failed
 * run they quote its error ("lead failed: durable: max iterations"), and the
 * error is said as the session says it: in a sentence, not the runtime's log.
 */
export function alertCause(a: Pick<Alert, "agent" | "triage">): string {
  const { cause = "", source } = a.triage ?? {};
  const quoted = `${a.agent || "The agent"} failed: `;
  if (source === "rules" && cause.startsWith(quoted))
    return failureLine(cause.slice(quoted.length));
  return calledByName(a.agent, cause);
}

/** Where an alert came from, by its kind, in plain words; a kind this console does not know is said as written. */
export function alertSource(kind: string): string {
  const known: Record<string, string> = defaultCopy.supervision.alertSources;
  if (Object.hasOwn(known, kind)) return known[kind] as string;
  return `${kind[0]?.toUpperCase() ?? ""}${kind.slice(1).replaceAll("_", " ")}`;
}
