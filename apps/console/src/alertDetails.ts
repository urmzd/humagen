import { failureCause, failureLine } from "@humagen/adapter/run";
import { defaultCopy } from "@humagen/components";
import type { FailureCause } from "@humagen/core";
import { spelled } from "@humagen/core/spelling";
import { useEffect, useState } from "react";
import type { Run } from "./adapter.ts";
import { api, type Span } from "./api.ts";
import { type AgentSessionSummary, type Alert, sessionCenter } from "./sessionCenter.ts";

/*
 * What an alert does not carry itself, read from what it names: the session it
 * is on, the run that raised it and the alerts related to it. Each is read with
 * the reader's own access, and one that cannot be read stays unknown.
 */

const words = defaultCopy.attention.detail;

/** The most sessions one request names (MaxByID on the server). */
const NAMED = 50;

/**
 * The sessions alerts are on, by id. They are read again when `fresh` changes,
 * so a name or a state follows the list it stands in. One the reader may not
 * see, or that could not be read, is not in it.
 */
export function useAlertSessions(
  ids: readonly string[],
  fresh?: unknown,
): ReadonlyMap<string, AgentSessionSummary> {
  const key = [...new Set(ids)].sort().join(",");
  const [found, setFound] = useState<ReadonlyMap<string, AgentSessionSummary>>(new Map());
  // biome-ignore lint/correctness/useExhaustiveDependencies: fresh is a reason to read again
  useEffect(() => {
    if (!key) return;
    let live = true;
    const asked = key.split(",");
    for (let i = 0; i < asked.length; i += NAMED)
      sessionCenter.named({}, asked.slice(i, i + NAMED)).then(
        (sessions) => {
          if (live)
            setFound((held) => new Map([...held, ...sessions.map((s) => [s.id, s] as const)]));
        },
        () => {},
      );
    return () => {
      live = false;
    };
  }, [key, fresh]);
  return found;
}

/** A session's name, unless it only says the alert's title again, as a session opened to hold one does. */
export function sessionName(
  session: AgentSessionSummary | undefined,
  alert: Pick<Alert, "title">,
): string {
  const name = session?.title.trim() ?? "";
  return name === alert.title ? "" : name;
}

/** Whether an alert is about a run that failed: raised for it alone, or by a rule. */
export const aboutFailure = (a: Pick<Alert, "kind">) =>
  a.kind === "failure" || a.kind === "run_failed";

/** What a failed run's record says: why it ended, the last tool it called and how often it tried. */
export interface FailedRun {
  /** Why, in a few words. */
  headline: string;
  /** The error's own words, only where they say more than the headline. */
  detail?: string;
  /** The last tool it called; that it called none; or that its steps are no longer recorded. */
  step: { tool: string; failed: boolean } | "none" | "gone";
  tries: number;
}

/** The causes whose error names what a headline cannot: a provider's reason, a tool, a service. */
const SAYS_MORE: ReadonlySet<FailureCause> = new Set([
  "provider_error",
  "data_guard",
  "refused_tool",
  "missing_connection",
  "max_attempts",
  "unknown",
]);

/** A tool's name as words: "github_read_file" is "GitHub read file". */
function toolWords(name: string): string {
  const said = name
    .split(/[._\-\s]+/)
    .filter(Boolean)
    .map((word) => spelled(word) ?? word)
    .join(" ");
  return said.charAt(0).toUpperCase() + said.slice(1);
}

/** A failed run's facts from its record and its spans; nothing for a run that did not fail. */
export function failedRun(
  { runs, spans }: { runs: Run[]; spans: Span[] },
  id: string,
): FailedRun | undefined {
  const run = runs.find((r) => r.id === id);
  if (run?.status !== "failed") return undefined;
  const own = spans.filter((s) => s.run_id === id);
  const last = own.findLast((s) => s.kind === "tool");
  const attempts = own.filter((s) => s.kind === "attempt");
  const cause = failureCause(run.error);
  return {
    headline: words.causes[cause],
    ...(SAYS_MORE.has(cause) ? { detail: failureLine(run.error, cause) } : {}),
    // The journal lets old events go: with its first try gone, an earlier step may be too.
    step: last
      ? { tool: toolWords(last.name), failed: !!last.error }
      : attempts[0]?.name === "attempt 1"
        ? "none"
        : "gone",
    tries: attempts.length,
  };
}

/** A read of an alert's failed run: under way, its facts, or that it could not be read. */
export type FailedRunRead = "reading" | "unread" | FailedRun;

/**
 * Reads the failed run behind the alert whose row is open, and answers for any
 * alert whose run was read, so a row on its way shut keeps its words. A failed
 * run does not change, so each is read once; one that could not be read is
 * tried again when its row opens again. The answer is undefined where the
 * alert is about no failed run.
 */
export function useFailedRuns(
  opened: Alert | undefined,
): (alert: Alert) => FailedRunRead | undefined {
  const id = opened && aboutFailure(opened) ? opened.run_id : undefined;
  const [read, setRead] = useState<ReadonlyMap<string, FailedRunRead | undefined>>(new Map());
  const known = !!id && typeof read.get(id) === "object";
  useEffect(() => {
    if (!id || known) return;
    let live = true;
    const keep = (of: FailedRunRead | undefined) => {
      if (live) setRead((held) => new Map(held).set(id, of));
    };
    api.trace(id).then(
      (trace) => keep(failedRun(trace, id)),
      () => keep("unread"),
    );
    return () => {
      live = false;
    };
  }, [id, known]);
  return (alert) => {
    if (!alert.run_id || !aboutFailure(alert)) return undefined;
    return read.has(alert.run_id) ? read.get(alert.run_id) : "reading";
  };
}

/**
 * The alerts an open alert's triage names, by id. The list on view has those
 * that still wait on the reader; the rest, done or somebody else's, are read
 * when the row opens, by the alert's own source.
 */
export function useRelatedAlerts(
  opened: Alert | undefined,
  rows: readonly Alert[],
): ReadonlyMap<string, Alert> {
  const missing = (opened?.triage?.related ?? []).some((r) => !rows.some((a) => a.id === r.id));
  const [read, setRead] = useState<Alert[]>([]);
  const id = opened?.id;
  const source = opened?.kind;
  useEffect(() => {
    if (!id || !source || !missing) return;
    let live = true;
    sessionCenter.alerts({ mine: "false", source }).then(
      (alerts) => {
        if (live) setRead(alerts);
      },
      () => {},
    );
    return () => {
      live = false;
    };
  }, [id, source, missing]);
  return new Map([...read, ...rows].map((a) => [a.id, a]));
}
