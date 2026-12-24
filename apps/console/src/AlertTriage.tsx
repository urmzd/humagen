import { defaultCopy } from "@humagen/components";
import {
  AlertOctagonIcon,
  BellIcon,
  ChevronDownIcon,
  CopyButton,
  LayersIcon,
  LightbulbIcon,
  MessageIcon,
  PlayIcon,
  ProjectIcon,
  ThumbsDownIcon,
  WrenchIcon,
} from "@humagen/renderweb";
import { Button } from "@humagen/renderweb/ui/button";
import { StateMark } from "@humagen/web";
import { type ReactNode, useState } from "react";
import type { AlertTriage } from "../../../packages/client/src/generated/types.ts";
import { aboutFailure, type FailedRun, type FailedRunRead } from "./alertDetails.ts";
import { follow, Pill, SessionState, type Tone } from "./cards.tsx";
import { age, ago } from "./format.ts";
import type { Glyph } from "./placeIcons.tsx";
import { readableProject } from "./projects.ts";
import { href, parse, type Route } from "./route.ts";
import type { AgentSessionSummary, Alert } from "./sessionCenter.ts";
import { Problem, SkeletonRows, textAction } from "./ui.tsx";

const words = defaultCopy.attention.triage;
const detail = defaultCopy.attention.detail;

/** How a suggested severity is drawn: only Critical is red, as only Urgent is. */
const triageTone: Record<AlertTriage["severity"], Tone> = {
  critical: "bad",
  warning: "warn",
  info: "neutral",
};

/** The alert priority a triage's severity suggests, as the server sets it on Use This Priority. */
export const triagePriority: Record<AlertTriage["severity"], "urgent" | "normal" | "low"> = {
  critical: "urgent",
  warning: "normal",
  info: "low",
};

const priorityWords: Record<"urgent" | "normal" | "low", string> = {
  urgent: "Urgent",
  normal: "Normal",
  low: "Low",
};

/** A link inside a fact: as tall as a pointer needs, and as a finger does on a touch screen. */
const factLink =
  "inline-flex min-h-6 min-w-0 items-center rounded-aui-sm text-aui-fg underline decoration-aui-border underline-offset-4 hover:decoration-current focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:min-h-11";

function FactLink({
  to,
  go,
  title,
  children,
}: {
  to: Route;
  go: (to: Route) => void;
  title?: string;
  children: string;
}) {
  return (
    <a
      href={href(to)}
      title={title ?? children}
      onClick={(event) => follow(event, () => go(to))}
      className={factLink}
    >
      <span className="min-w-0 truncate">{children}</span>
    </a>
  );
}

/** A box inside the card, for what is read as one thing. */
const box = "min-w-0 rounded-aui border border-aui-border";

/**
 * One fact in its own cell: its icon and name, then its value. Side by side
 * where the card is wide, and a line each where it is not.
 */
function Fact({
  icon: Icon,
  name,
  wide = false,
  children,
}: {
  icon: Glyph;
  name: string;
  /** Holds a name a person wrote, which needs more room than an id. */
  wide?: boolean;
  children: ReactNode;
}) {
  return (
    <div
      className={`flex min-h-10 min-w-0 items-center gap-3 px-3 @2xl:flex-col @2xl:items-start @2xl:justify-center @2xl:gap-0.5 @2xl:py-2 ${wide ? "@2xl:flex-[1.7]" : "@2xl:flex-1"}`}
    >
      <dt className="flex w-24 shrink-0 items-center gap-1.5 text-aui-xs text-aui-muted @2xl:w-auto">
        <Icon size={14} className="shrink-0" />
        {name}
      </dt>
      <dd className="flex min-h-6 min-w-0 max-w-full items-center gap-2 text-aui-fg">{children}</dd>
    </div>
  );
}

/** The start of a run's id, which is enough to tell runs apart; the whole is copied. */
const shortId = (id: string) => (id.length > 12 ? id.slice(0, 8) : id);

/** Where an alert came from and what it is about, a cell each. */
function Facts({
  alert,
  session,
  facts,
  go,
}: {
  alert: Alert;
  session?: AgentSessionSummary;
  facts?: FailedRun;
  go: (to: Route) => void;
}) {
  const run: Route | undefined = alert.run_id
    ? parse(`/messages/${encodeURIComponent(alert.run_id)}`, "")
    : undefined;
  return (
    <section aria-label={detail.where}>
      <dl
        className={`${box} flex flex-col divide-y divide-aui-border @2xl:flex-row @2xl:divide-x @2xl:divide-y-0`}
      >
        {alert.session && (
          <Fact icon={MessageIcon} name={detail.session} wide>
            <FactLink
              to={{ page: "conversation", id: alert.session, message: alert.message }}
              go={go}
            >
              {session?.title.trim() || detail.openSession}
            </FactLink>
            {/* That a failure's session failed is said already; that it went on since is news. */}
            {session && !(aboutFailure(alert) && session.status === "failed") && (
              <SessionState status={session.status} />
            )}
          </Fact>
        )}
        {facts && (
          <Fact icon={WrenchIcon} name={detail.lastStep}>
            {typeof facts.step === "object" ? (
              <>
                <span className="min-w-0 truncate" title={facts.step.tool}>
                  {facts.step.tool}
                </span>
                {facts.step.failed && <StateMark state="failed" word={detail.stepFailed} />}
              </>
            ) : (
              <span className="text-aui-muted">
                {facts.step === "none" ? detail.noStep : detail.stepsGone}
              </span>
            )}
          </Fact>
        )}
        {alert.run_id && (
          <Fact icon={PlayIcon} name={detail.run}>
            {run?.page === "message" ? (
              <FactLink to={run} go={go} title={alert.run_id}>
                {shortId(alert.run_id)}
              </FactLink>
            ) : (
              <span className="min-w-0 truncate" title={alert.run_id}>
                {shortId(alert.run_id)}
              </span>
            )}
            <span className="-my-1 -ml-1 inline-flex">
              <CopyButton text={alert.run_id} label={detail.copyRun} />
            </span>
          </Fact>
        )}
        {alert.project && (
          <Fact icon={ProjectIcon} name={detail.project}>
            <span className="min-w-0 truncate">{readableProject(alert.project)}</span>
          </Fact>
        )}
        <Fact icon={BellIcon} name={detail.id}>
          {alert.id}
        </Fact>
      </dl>
    </section>
  );
}

/** A related alert, and what tells it from the others: most carry the same title. */
export interface RelatedAlert {
  id: string;
  title: string;
  /** The alert itself, where the reader's lists hold it. */
  alert?: Alert;
  /** The name of the session it is on. */
  where?: string;
  /** Where it opens; left out when no list the reader has would show it. */
  to?: Route;
}

/** The related alerts, folded behind their count: a row each, in columns that line up. */
function Related({
  alerts,
  than,
  go,
}: {
  alerts: RelatedAlert[];
  /** The open alert's title, which a related one with the same title need not say again. */
  than: string;
  go: (to: Route) => void;
}) {
  return (
    <details className={`group/related ${box}`}>
      <summary className="flex min-h-10 cursor-pointer list-none items-center gap-2 rounded-aui px-3 hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent group-open/related:rounded-b-none pointer-coarse:min-h-11 [&::-webkit-details-marker]:hidden">
        <LayersIcon size={16} className="shrink-0 text-aui-muted" />
        <span className="shrink-0 text-aui-fg">{words.related}</span>
        <span className="shrink-0 text-aui-muted tabular-nums">{alerts.length}</span>
        <span className="min-w-0 flex-1 truncate text-right text-aui-xs text-aui-muted">
          {words.relatedWhy}
        </span>
        <ChevronDownIcon
          size={16}
          className="shrink-0 text-aui-muted transition-transform duration-(--aui-dur-row) group-open/related:rotate-180 motion-reduce:transition-none"
        />
      </summary>
      <ul className="flex min-w-0 flex-col divide-y divide-aui-border border-aui-border border-t">
        {alerts.map(({ id, title, alert, where, to }) => {
          const name = where && title === than ? where : [title, where].filter(Boolean).join(", ");
          const state = alert?.state;
          return (
            <li
              key={id}
              className="grid min-h-10 min-w-0 grid-cols-[1rem_minmax(0,1fr)_auto_2rem_3rem] items-center gap-x-2 px-3 text-aui-xs text-aui-muted pointer-coarse:min-h-11"
            >
              <MessageIcon size={14} />
              <span className="flex min-w-0 text-aui-sm">
                {to ? (
                  <FactLink to={to} go={go}>
                    {name}
                  </FactLink>
                ) : (
                  <span className="min-w-0 truncate text-aui-fg">{name}</span>
                )}
              </span>
              <span>
                {state === "resolved" && (
                  <StateMark state="done" word={defaultCopy.attention.states.resolved} />
                )}
                {state === "snoozed" && (
                  <StateMark state="waiting" word={defaultCopy.attention.states.snoozed} />
                )}
              </span>
              <span className="text-right">
                {alert && (
                  <time dateTime={alert.at} title={ago(alert.at)}>
                    {age(alert.at)}
                  </time>
                )}
              </span>
              <span className="text-right">{id}</span>
            </li>
          );
        })}
      </ul>
    </details>
  );
}

/** The shape an alert's card leads with, in a tile of its own. */
function Tile({ failure }: { failure: boolean }) {
  return (
    <span
      aria-hidden
      className={`inline-flex size-9 shrink-0 items-center justify-center rounded-aui ${failure ? "bg-[color-mix(in_oklab,var(--aui-bad)_12%,transparent)] text-aui-bad" : "bg-aui-hover text-aui-muted"}`}
    >
      {failure ? <AlertOctagonIcon size={18} /> : <BellIcon size={18} />}
    </span>
  );
}

/**
 * The body of an open alert's card, in a fixed order: what happened, in a few
 * words from the run's own record; one thing to do about it, which a person
 * may say is wrong; its facts, a cell each; and the alerts like it. The
 * card's actions are the row's, in the bar under it. Nothing here acts on the
 * alert but Use This Priority.
 */
export function AlertDetail({
  alert,
  title = alert.title,
  triage,
  session,
  run,
  related = [],
  go,
  onJudge,
}: {
  alert: Alert;
  /** Its title as the row says it. It describes the verdict buttons: each alert's are told apart. */
  title?: string;
  triage: AlertTriage;
  session?: AgentSessionSummary;
  /** The failed run it is about, as far as it is read. */
  run?: FailedRunRead;
  related?: RelatedAlert[];
  go: (to: Route) => void;
  /** Use This Priority, or Mark Suggestion Wrong; left out for a reader who may not change the alert. */
  onJudge?: (verdict: "applied" | "wrong") => Promise<unknown>;
}) {
  const { id, priority } = alert;
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const suggested = triagePriority[triage.severity];
  const judge = (verdict: "applied" | "wrong") => {
    if (!onJudge) return;
    setBusy(true);
    setFailed(false);
    onJudge(verdict)
      .catch(() => setFailed(true))
      .finally(() => setBusy(false));
  };
  // Judged once: the panel says what was said. A triage still waiting on its agent is not judged.
  const canJudge = !!onJudge && !triage.pending && !triage.verdict;
  const failure = aboutFailure(alert);
  const facts = typeof run === "object" ? run : undefined;
  // The rules only word the run's error, which the headline says better.
  const cause = !facts || triage.source === "agent" ? triage.cause : "";
  // Why there is no more to say of the run than the suggestion does.
  const missing =
    run === "unread" ? detail.runUnread : failure && !alert.run_id ? detail.runNone : undefined;
  const more = facts ? facts.detail : missing;
  const meta = [
    // The rules need no byline; an agent that looked at it does.
    triage.agent && (triage.pending ? words.pending(triage.agent) : words.by(triage.agent)),
    triage.note,
  ].filter(Boolean);
  const about = `triage-${id}-about`;
  return (
    <section
      id={`triage-${id}`}
      aria-label={words.label}
      className="flex min-w-0 flex-col gap-3 pt-2 text-aui-sm"
    >
      <div className="flex min-w-0 items-start gap-3">
        <Tile failure={failure} />
        <div className="flex min-h-9 min-w-0 flex-1 flex-col justify-center">
          {run === "reading" ? (
            <>
              <span className="sr-only">{detail.reading}</span>
              <SkeletonRows count={1} height="1.5rem" className="max-w-48" />
            </>
          ) : (
            <>
              <h2 className="flex min-w-0 flex-wrap items-center gap-x-2 break-words font-medium text-aui-fg text-aui-lg">
                {facts ? facts.headline : cause}
                {facts && facts.tries > 1 && <Pill>{detail.tries(facts.tries)}</Pill>}
              </h2>
              {more && <p className="max-w-prose break-words text-aui-muted">{more}</p>}
            </>
          )}
        </div>
      </div>
      <section
        aria-label={words.next}
        className="flex min-w-0 items-center gap-2 rounded-aui bg-[color-mix(in_oklab,var(--aui-fg)_4%,transparent)] py-1.5 pr-1.5 pl-3"
      >
        <LightbulbIcon size={16} className="shrink-0 text-aui-muted" />
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1">
          <div className="min-w-0 max-w-prose flex-1 basis-48 break-words py-1 text-aui-fg">
            {facts && cause && <p>{cause}</p>}
            <p>{triage.next_step}</p>
            {meta.map((line) => (
              <p key={line as string} className="text-aui-xs text-aui-muted">
                {line}
              </p>
            ))}
          </div>
          {triage.verdict && (
            <span className="shrink-0 pr-1.5 text-aui-xs text-aui-muted">
              {triage.verdict === "applied" ? words.applied(priorityWords[suggested]) : words.wrong}
            </span>
          )}
          {canJudge && priority !== suggested && (
            <span className="inline-flex shrink-0 items-center gap-2">
              <Pill tone={triageTone[triage.severity]}>{priorityWords[suggested]}</Pill>
              <button
                type="button"
                className={textAction}
                aria-describedby={about}
                disabled={busy}
                onClick={() => judge("applied")}
              >
                {words.usePriority}
              </button>
            </span>
          )}
        </div>
        {canJudge && (
          <>
            <span id={about} hidden>
              {title}
            </span>
            <span id={`${about}-hint`} hidden>
              {words.notRightHint}
            </span>
            <Button
              variant="ghost"
              size="icon"
              className="size-8 shrink-0 self-start text-aui-muted pointer-coarse:size-11"
              aria-label={words.notRight}
              aria-describedby={`${about} ${about}-hint`}
              title={words.notRight}
              disabled={busy}
              onClick={() => judge("wrong")}
            >
              <ThumbsDownIcon size={16} />
            </Button>
          </>
        )}
      </section>
      {failed && <Problem message={words.judgeFailed} />}
      <Facts alert={alert} session={session} facts={facts} go={go} />
      {related.length > 0 && <Related alerts={related} than={title} go={go} />}
    </section>
  );
}
