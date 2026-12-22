import { defaultCopy } from "@humagen/components";
import { CheckIcon, ClockIcon } from "@humagen/renderweb";
import { Button } from "@humagen/renderweb/ui/button";
import { Modal } from "@humagen/web";
import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { TriageDetail } from "./AlertTriage.tsx";
import { alertSource, alertTitle } from "./alertWords.ts";
import { type AlertRuleConfig, api } from "./api.ts";
import { FilterSelect, follow } from "./cards.tsx";
import { FilterToggle } from "./FilterToggle.tsx";
import { InboxTabs } from "./InboxTabs.tsx";
import { unreadBadge } from "./inbox.ts";
import { kindWords, mutedBy, mutedKinds, turnOn } from "./mutedSuggestions.ts";
import { href, type Route } from "./route.ts";
import { AlertMark } from "./SessionRow.tsx";
import {
  type Alert,
  alertActionLabel,
  alertDestination,
  alertPage,
  alertPriority,
  isSuggestion,
  orderAlerts,
  reviewable,
  sessionCenter,
  suggestionKind,
  suggestionSnooze,
  undoChange,
} from "./sessionCenter.ts";
import {
  ago,
  button,
  Empty,
  LoadMore,
  MoreMenu,
  Page,
  Problem,
  Segmented,
  SkeletonRows,
  textAction,
} from "./ui.tsx";

/*
 * The Alerts page: what waits on the reader, each alert with its suggested
 * triage, and the standing alerts that watch for more. Read when it is opened
 * (pages.ts).
 */

const words = defaultCopy.attention;
const failure = (error: unknown) =>
  error instanceof Error ? error.message : "This could not be loaded. Try again.";

/**
 * One set of tracks for the header and rows of the table. Stacked, a row is
 * flush with the page: its title with the menu at the end of the same line,
 * one line of facts, then its two actions side by side. Every line starts at
 * one edge, so a list of alerts reads down it.
 */
const alertTable =
  "@3xl:pointer-fine:grid-cols-[minmax(0,1fr)_6.5rem_4.25rem_5.5rem_12rem_2rem] @3xl:pointer-fine:items-center @3xl:pointer-fine:gap-x-3 @3xl:pointer-fine:relative";
const cell =
  "@3xl:pointer-fine:col-start-auto @3xl:pointer-fine:col-end-auto @3xl:pointer-fine:row-start-auto";
const alertActions = `col-span-full grid min-w-0 grid-cols-2 items-center gap-2 pt-1 sm:max-w-xs @3xl:pointer-fine:max-w-none @3xl:pointer-fine:pt-0 ${cell} @3xl:pointer-fine:flex @3xl:pointer-fine:justify-end`;
/**
 * A row's second action. In the table it is its icon, named by a label that
 * shows on hover and on keyboard focus. In a stacked row it is a button in
 * words, the same size as the one beside it.
 */
function RowAction({
  label,
  icon,
  disabled,
  onClick,
}: {
  label: string;
  icon: ReactNode;
  disabled?: boolean;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      aria-label={label}
      disabled={disabled}
      onClick={onClick}
      className={`${button} group/action relative min-w-0 @3xl:pointer-fine:size-8 @3xl:pointer-fine:border-transparent @3xl:pointer-fine:bg-transparent @3xl:pointer-fine:px-0 @3xl:pointer-fine:text-aui-muted @3xl:pointer-fine:shadow-none`}
    >
      <span aria-hidden className="hidden @3xl:pointer-fine:inline-flex">
        {icon}
      </span>
      <span aria-hidden className="truncate @3xl:pointer-fine:hidden">
        {label}
      </span>
      <span
        aria-hidden
        className="humagen-glass-pop pointer-events-none absolute right-0 bottom-full z-20 mb-1 hidden whitespace-nowrap rounded-aui px-2 py-1 text-aui-2xs text-aui-fg @3xl:pointer-fine:group-hover/action:block @3xl:pointer-fine:group-focus-visible/action:block"
      >
        {label}
      </span>
    </button>
  );
}
/**
 * An alert's title: up to two lines in a stacked row, where touch has no
 * tooltip to carry the rest, and one line in the table, where rows keep one height.
 * A tooltip does not show on keyboard focus, so there the title's link shows it whole.
 */
const alertTitleLines =
  "line-clamp-2 break-words @3xl:pointer-fine:line-clamp-1 @3xl:pointer-fine:group-focus-visible/title:line-clamp-none";
/** Boxes are for choosing several: in the table they stand in the page's gutter, on hover, focus or once one is ticked; stacked, only while selecting. Neither moves the words. */
const alertCheck = (selecting: boolean) =>
  `size-6 items-center justify-center pointer-coarse:size-11 @3xl:pointer-fine:absolute @3xl:pointer-fine:inset-y-0 @3xl:pointer-fine:-left-7 @3xl:pointer-fine:h-full @3xl:pointer-fine:w-7 ${selecting ? "inline-flex" : "hidden @3xl:pointer-fine:inline-flex @3xl:pointer-fine:opacity-0 @3xl:pointer-fine:group-hover/alert:opacity-100 @3xl:pointer-fine:focus-within:opacity-100"}`;

/**
 * How many alerts are drawn at once; Load More draws as many again. A busy
 * workspace holds up to a thousand unresolved alerts, and drawing them all
 * at once makes the page slow to open and to scroll.
 */
export const ALERTS_SHOWN = 50;

export function AlertsPage({
  route,
  go,
  canWrite,
  onChanged,
  tick,
  updates,
  approvals,
  signal,
}: {
  route: Extract<Route, { page: "alerts" }>;
  go: (route: Route) => void;
  canWrite: boolean;
  onChanged: () => void;
  tick: unknown;
  /**
   * The Updates tab, for someone who reads the mailbox: results, files and
   * mentions, drawn under these tabs, reporting its counts for the tab's own.
   */
  updates?: (
    tabs: ReactNode,
    onCounts: (counts: { unread: number; updates?: number }) => void,
  ) => ReactNode;
  /** Held calls the reader may answer, counted on the Approvals tab. */
  approvals?: number;
  /** Changes whenever the mailbox may have, so the Updates tab's count is read again. */
  signal?: unknown;
}) {
  const [rows, setRows] = useState<Alert[]>();
  // How many of the rows are drawn.
  const [drawn, setDrawn] = useState(ALERTS_SHOWN);
  const request = useRef(0);
  const [rules, setRules] = useState<AlertRuleConfig[]>();
  const [selected, setSelected] = useState<Set<string>>(new Set());
  // On a phone the filters that narrow the list open on request.
  const [filtering, setFiltering] = useState(false);
  const [problem, setProblem] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [undo, setUndo] = useState<Alert[]>([]);
  // The kinds the last dismissal muted, said once beside Undo; Undo turns them on again.
  const [mutedNow, setMutedNow] = useState<string[]>([]);
  const [remove, setRemove] = useState<AlertRuleConfig>();
  const [deleting, setDeleting] = useState(false);
  const [deleteProblem, setDeleteProblem] = useState<string>();
  const key = JSON.stringify({
    state: route.state ?? "open",
    mine: route.mine === false ? "false" : "true",
    ...(route.priority ? { priority: route.priority } : {}),
    ...(route.source ? { source: route.source } : {}),
  });
  const mailboxOn = updates !== undefined;
  const refresh = useCallback(() => {
    const generation = ++request.current;
    // Updates is the mailbox's, when this reader has one; otherwise the Open
    // list stands in its place and is read.
    if (route.tab === "updates" && mailboxOn) return;
    if (route.tab === "watching")
      api.alertRuleConfigs().then(
        (r) => {
          if (generation === request.current) setRules(r);
        },
        (e) => {
          if (generation === request.current) setProblem(failure(e));
        },
      );
    else
      sessionCenter.alerts(JSON.parse(key)).then(
        (r) => {
          // An alert with no session (knowledge maintenance before a workspace has a
          // model) stays here when its action names the page it is about.
          if (generation === request.current)
            setRows(orderAlerts(r.filter((a) => !!a.session || !!alertPage(a))));
        },
        (e) => {
          if (generation === request.current) setProblem(failure(e));
        },
      );
  }, [key, route.tab, mailboxOn]);
  useEffect(() => {
    setRows(undefined);
    setSelected(new Set());
    setDrawn(ALERTS_SHOWN);
    refresh();
    return () => {
      request.current++;
    };
  }, [refresh, tick]);
  const change = async (
    items: Alert[],
    state: "open" | "resolved" | "snoozed",
    restore = false,
    // How long a snooze lasts: an hour, or a week from a suggestion's ⋯.
    snooze = 60 * 60 * 1000,
  ) => {
    setBusy(true);
    setProblem(undefined);
    const done: Alert[] = [];
    const unmute = restore ? mutedNow : [];
    setMutedNow([]);
    const dismissing = !restore && state === "resolved" && items.some(isSuggestion);
    try {
      // The kinds muted before these dismissals: only a kind they mute is said, or undone.
      const before = dismissing
        ? await api.preferences().then(mutedKinds, () => undefined)
        : undefined;
      for (const a of items) {
        await sessionCenter.change(
          a.id,
          restore
            ? undoChange(a)
            : {
                state,
                ...(state === "snoozed"
                  ? { snoozed_until: new Date(Date.now() + snooze).toISOString() }
                  : {}),
              },
        );
        done.push(a);
      }
      setSelected(new Set());
      if (unmute.length > 0) await turnOn(unmute);
      if (before)
        setMutedNow(
          await mutedBy(done.filter(isSuggestion).map(suggestionKind), before).catch(() => []),
        );
    } catch (e) {
      setProblem(failure(e));
    } finally {
      setUndo(
        restore ? items.filter((item) => !done.some((updated) => updated.id === item.id)) : done,
      );
      setBusy(false);
      refresh();
      onChanged();
    }
  };
  const action = (promise: Promise<unknown>) => {
    setProblem(undefined);
    promise.then(
      () => {
        refresh();
        onChanged();
      },
      (e) => setProblem(failure(e)),
    );
  };
  const closeDelete = () => {
    if (deleting) return;
    setRemove(undefined);
    setDeleteProblem(undefined);
  };
  const deleteRule = async (name: string) => {
    if (deleting) return;
    setDeleting(true);
    setDeleteProblem(undefined);
    try {
      await api.deleteAlertRule(name);
      setRemove(undefined);
      refresh();
      onChanged();
    } catch (error) {
      setDeleteProblem(failure(error));
    } finally {
      setDeleting(false);
    }
  };
  const [reviewing, setReviewing] = useState<string>();
  // Review opens a session that starts with the agent's recap of the alert.
  const review = async (a: Alert) => {
    if (a.review) return go({ page: "conversation", id: a.review });
    if (reviewing) return;
    setReviewing(a.id);
    setProblem(undefined);
    try {
      const session = await sessionCenter.review(a.id);
      go({ page: "conversation", id: session.id });
    } catch (e) {
      setProblem(failure(e));
    } finally {
      setReviewing(undefined);
    }
  };
  const kept = (rows ?? []).filter((a) => !route.source || a.kind === route.source);
  // The rows drawn: a page at a time, and always as far as the alert an address opens.
  const shown = kept.slice(0, Math.max(drawn, kept.findIndex((a) => a.id === route.alert) + 1));
  const picked = shown.filter((a) => selected.has(a.id));
  const selecting = picked.length > 0;
  const narrowed = [route.priority, route.mine === false, route.source].filter(Boolean).length;
  const mailbox = mailboxOn && route.tab === "updates";
  // While the mailbox is open it reports its own unread count.
  const [unread, setUnread] = useState<number>();
  const tabs = (
    <InboxTabs
      tab={mailbox ? "updates" : route.tab === "watching" ? "watching" : "open"}
      route={route}
      go={go}
      reads={mailboxOn}
      waiting={approvals}
      unread={mailbox ? unread : undefined}
      signal={signal}
    />
  );
  if (mailbox && updates) return updates(tabs, (counts) => setUnread(unreadBadge(counts)));
  return (
    <Page title={defaultCopy.navigation.inbox} tabs={tabs}>
      <Problem message={problem ?? null} />
      {undo.length > 0 && (
        <p role="status" className="flex items-center gap-3 text-aui-sm">
          {words.updated(undo.length)}{" "}
          {mutedNow.length > 0 &&
            `${defaultCopy.suggestions.muted(mutedNow.map((k) => kindWords(k).toLowerCase()).join(", "))} `}
          <button
            type="button"
            className={textAction}
            disabled={busy}
            onClick={() => void change(undo, "open", true)}
          >
            Undo
          </button>
        </p>
      )}
      {route.tab === "watching" ? (
        <>
          {!rules ? (
            <SkeletonRows count={3} />
          ) : rules.length ? (
            <ul>
              {rules.map((rule) => (
                <li
                  key={rule.name}
                  className="flex items-center gap-3 border-b border-aui-border py-3"
                >
                  <span className="min-w-0 flex-1">
                    <span className="block text-aui-sm font-medium">{rule.name}</span>
                    <span className="text-aui-xs text-aui-muted">
                      {rule.description || rule.kind} | {rule.paused ? "Paused" : "Watching"}
                    </span>
                  </span>
                  {canWrite && (
                    <>
                      <button
                        className={button}
                        type="button"
                        onClick={() => action(api.setAlertRulePaused(rule, !rule.paused))}
                      >
                        {rule.paused ? "Resume" : "Pause"}
                      </button>
                      <button className={textAction} type="button" onClick={() => setRemove(rule)}>
                        Delete
                      </button>
                    </>
                  )}
                </li>
              ))}
            </ul>
          ) : (
            <Empty inline title="No standing alerts. Ask an agent what you want to watch." />
          )}
        </>
      ) : (
        <>
          <div className="flex flex-wrap items-center justify-between gap-2 sm:gap-3">
            <Segmented<"open" | "snoozed" | "resolved">
              label={words.stateLabel}
              value={route.state ?? "open"}
              options={(["open", "snoozed", "resolved"] as const).map((id) => ({
                id,
                label: words.states[id],
              }))}
              onChange={(v) => go({ ...route, state: v })}
            />
            <FilterToggle
              on={narrowed}
              open={filtering}
              onToggle={() => setFiltering((open) => !open)}
            />
            <div
              className={`${filtering ? "grid" : "hidden"} w-full grid-cols-3 gap-2 max-sm:[&_button]:w-full max-sm:[&_button]:min-w-0 sm:ml-auto sm:flex sm:w-auto`}
            >
              <FilterSelect<"any" | "urgent" | "normal" | "low">
                label="Alert priority"
                value={route.priority ?? "any"}
                options={[
                  { value: "any", label: "Any priority" },
                  { value: "urgent", label: "Urgent" },
                  { value: "normal", label: "Normal" },
                  { value: "low", label: "Low" },
                ]}
                onChange={(v) =>
                  go({ ...route, priority: v === "any" || v === "" ? undefined : v })
                }
              />
              <FilterSelect<"mine" | "everyone">
                label="Alert audience"
                value={route.mine === false ? "everyone" : "mine"}
                onChange={(v) => go({ ...route, mine: v === "everyone" ? false : undefined })}
                options={[
                  { value: "mine", label: "Mine" },
                  { value: "everyone", label: "Everyone's" },
                ]}
              />
              <FilterSelect
                label="Alert source"
                value={route.source ?? ""}
                onChange={(v) => go({ ...route, source: v || undefined })}
                options={[
                  { value: "", label: "All sources" },
                  ...[...new Set((rows ?? []).map((a) => a.kind))].map((kind) => ({
                    value: kind,
                    label: alertSource(kind),
                  })),
                ]}
              />
            </div>
          </div>
          {!rows && !problem ? (
            <SkeletonRows count={4} />
          ) : shown.length ? (
            // Laid out as a table, so alerts line up: what it is, how pressing, when, and what to do.
            // It is a list to a screen reader: each row is its own grid with the same tracks,
            // and a narrow or touch row stacks, which a real table cannot do.
            <div className="flex min-w-0 flex-col">
              <div
                className={`group/alert ${selecting ? "grid" : "hidden @3xl:pointer-fine:grid"} min-h-11 grid-cols-[auto_minmax(0,1fr)] items-center gap-x-2 border-b border-aui-border text-aui-xs text-aui-muted ${alertTable}`}
              >
                <label className={alertCheck(selecting)}>
                  {canWrite && (
                    <input
                      type="checkbox"
                      aria-label={words.table.selectAll}
                      checked={picked.length === shown.length}
                      ref={(box) => {
                        if (box)
                          box.indeterminate = picked.length > 0 && picked.length < shown.length;
                      }}
                      onChange={(e) =>
                        setSelected(e.target.checked ? new Set(shown.map((a) => a.id)) : new Set())
                      }
                    />
                  )}
                </label>
                {picked.length > 0 ? (
                  <span className="col-start-2 flex min-w-0 items-center gap-x-4 @3xl:pointer-fine:col-span-full @3xl:pointer-fine:col-start-1">
                    <span className="text-aui-fg">{words.table.selected(picked.length)}</span>
                    <button
                      type="button"
                      className={textAction}
                      disabled={busy}
                      aria-label={words.markSelectedDone}
                      onClick={() => void change(picked, "resolved")}
                    >
                      <span className="@3xl:pointer-fine:hidden">{words.markDone}</span>
                      <span className="hidden @3xl:pointer-fine:inline">
                        {words.markSelectedDone}
                      </span>
                    </button>
                    <button
                      type="button"
                      className={textAction}
                      disabled={busy}
                      aria-label={words.snoozeSelected}
                      onClick={() => void change(picked, "snoozed")}
                    >
                      <span className="@3xl:pointer-fine:hidden">{words.snooze}</span>
                      <span className="hidden @3xl:pointer-fine:inline">
                        {words.snoozeSelected}
                      </span>
                    </button>
                    <span aria-hidden className="flex-1" />
                    <button
                      type="button"
                      className={textAction}
                      disabled={busy}
                      onClick={() => setSelected(new Set())}
                    >
                      {words.cancelSelection}
                    </button>
                  </span>
                ) : (
                  <>
                    <span aria-hidden>{words.table.alert}</span>
                    <span aria-hidden className="hidden @3xl:pointer-fine:block">
                      {words.table.source}
                    </span>
                    <span aria-hidden className="hidden @3xl:pointer-fine:block">
                      {words.table.priority}
                    </span>
                    <span aria-hidden className="hidden @3xl:pointer-fine:block">
                      {words.table.when}
                    </span>
                  </>
                )}
              </div>
              <ul aria-label={words.table.label} className="flex min-w-0 flex-col">
                {shown.map((a) => {
                  const to = alertDestination(a);
                  const label = alertActionLabel(a);
                  // The agent it is about by the name people see, not its handle.
                  const said = alertTitle(a);
                  // A suggestion: its button is named by its kind, its check mark
                  // dismisses it, its ⋯ snoozes it a week, and it has no triage.
                  const suggestion = isSuggestion(a);
                  const title = "min-w-0 max-w-full font-medium text-aui-sm text-aui-fg";
                  return (
                    <li
                      key={a.id}
                      data-selecting={selecting || undefined}
                      className={`group/alert grid items-start gap-x-2 gap-y-1 border-b border-aui-border py-3 transition-colors @3xl:pointer-fine:hover:bg-aui-hover ${selecting ? "grid-cols-[auto_minmax(0,1fr)]" : "grid-cols-[minmax(0,1fr)_auto]"} ${alertTable} ${selected.has(a.id) ? "bg-aui-hover" : ""}`}
                    >
                      <label className={alertCheck(selecting)}>
                        {canWrite && (
                          <input
                            type="checkbox"
                            aria-label={`Select ${said}`}
                            checked={selected.has(a.id)}
                            onChange={(e) =>
                              setSelected((old) => {
                                const next = new Set(old);
                                if (e.target.checked) next.add(a.id);
                                else next.delete(a.id);
                                return next;
                              })
                            }
                          />
                        )}
                      </label>
                      <span className="flex min-w-0 flex-col items-start pointer-coarse:pt-2.5 @3xl:pointer-fine:pt-0">
                        {to ? (
                          // An alert with no session (maintenance before a workspace has a model) opens its page.
                          <a
                            href={href(to)}
                            onClick={(event) => follow(event, () => go(to))}
                            // The title is as tall as a pointer needs, and on a touch screen as a finger does.
                            className={`${title} group/title rounded-aui-sm underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-aui-accent relative inline-flex min-h-6 items-center pointer-coarse:after:absolute pointer-coarse:after:-inset-y-2.5 pointer-coarse:after:inset-x-0`}
                            title={said}
                          >
                            <span id={`alert-${a.id}`} className={alertTitleLines}>
                              {said}
                            </span>
                          </a>
                        ) : (
                          <span
                            id={`alert-${a.id}`}
                            className={`${title} ${alertTitleLines}`}
                            title={said}
                          >
                            {said}
                          </span>
                        )}
                        {a.triage && !suggestion && (
                          // What the triage suggests, in one line; pressed, it opens under the row.
                          // The row's one Pill is its priority: the triage's severity is in its panel.
                          <button
                            type="button"
                            aria-expanded={route.alert === a.id}
                            aria-controls={`triage-${a.id}`}
                            aria-label={words.triage.show(said)}
                            onClick={() =>
                              go({ ...route, alert: route.alert === a.id ? undefined : a.id })
                            }
                            className="relative flex min-h-6 min-w-0 max-w-full items-center gap-2 rounded-aui-sm text-left text-aui-xs text-aui-muted hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:min-h-11"
                          >
                            <span className="min-w-0 truncate">{a.triage.cause}</span>
                          </button>
                        )}
                      </span>
                      {/* Stacked, the facts are one line of text; only an urgent alert is coloured. */}
                      <span
                        className={`${selecting ? "col-start-2" : "col-span-full"} flex min-w-0 items-center text-aui-xs text-aui-muted @3xl:pointer-fine:contents`}
                      >
                        <span className="order-2 min-w-0 truncate @3xl:pointer-fine:order-none">
                          {alertSource(a.kind)}
                        </span>
                        <span className="hidden shrink-0 @3xl:pointer-fine:inline">
                          <AlertMark alert={a} />
                        </span>
                        {alertPriority(a) === "urgent" && (
                          <span className="order-1 shrink-0 font-medium text-aui-bad after:mx-1.5 after:font-normal after:text-aui-muted after:content-['·'] @3xl:pointer-fine:hidden">
                            Urgent
                          </span>
                        )}
                        <span className="order-3 shrink-0 truncate before:mx-1.5 before:content-['·'] @3xl:pointer-fine:order-none @3xl:pointer-fine:before:content-none">
                          {ago(a.at)}
                        </span>
                      </span>
                      <span
                        className={`${alertActions} ${selecting ? "@max-3xl:hidden pointer-coarse:hidden" : ""}`}
                      >
                        {/* The title views where it came from; the button asks the agent about it. */}
                        {canWrite && reviewable(a) ? (
                          <button
                            type="button"
                            className={`${button} min-w-0 @3xl:pointer-fine:w-[9.5rem]`}
                            disabled={!!reviewing}
                            onClick={() => void review(a)}
                          >
                            <span className="min-w-0 truncate">
                              {reviewing === a.id
                                ? words.reviewing
                                : a.review
                                  ? words.openReview
                                  : words.review}
                            </span>
                          </button>
                        ) : (
                          <button
                            type="button"
                            className={`${button} min-w-0 @3xl:pointer-fine:w-[9.5rem]`}
                            title={label}
                            onClick={() => {
                              const page = alertPage(a) ?? to;
                              if (page) go(page);
                            }}
                          >
                            <span className="min-w-0 truncate">{label}</span>
                          </button>
                        )}
                        {canWrite && (
                          <RowAction
                            label={suggestion ? defaultCopy.suggestions.dismiss : words.markDone}
                            icon={<CheckIcon size={16} />}
                            disabled={busy}
                            onClick={() => void change([a], "resolved")}
                          />
                        )}
                      </span>
                      {canWrite && (
                        <span
                          className={`col-start-2 row-start-1 self-start justify-self-end @3xl:pointer-fine:self-center ${cell} ${selecting ? "@max-3xl:hidden pointer-coarse:hidden" : ""}`}
                        >
                          <MoreMenu
                            label={words.more}
                            describedBy={`alert-${a.id}`}
                            items={[
                              {
                                label: words.select,
                                icon: <CheckIcon size={16} />,
                                onSelect: () => setSelected((old) => new Set(old).add(a.id)),
                              },
                              suggestion
                                ? {
                                    label: defaultCopy.suggestions.snoozeWeek,
                                    icon: <ClockIcon size={16} />,
                                    disabled: busy,
                                    onSelect: () =>
                                      void change([a], "snoozed", false, suggestionSnooze),
                                  }
                                : {
                                    label: words.snooze,
                                    icon: <ClockIcon size={16} />,
                                    disabled: busy,
                                    onSelect: () => void change([a], "snoozed"),
                                  },
                            ]}
                          />
                        </span>
                      )}
                      {a.triage && !suggestion && route.alert === a.id && (
                        <div className="col-span-full min-w-0 @3xl:pointer-fine:col-start-1">
                          <TriageDetail
                            id={a.id}
                            title={a.title}
                            triage={a.triage}
                            priority={a.priority}
                            onJudge={
                              canWrite
                                ? (verdict) =>
                                    sessionCenter.judgeTriage(a.id, verdict).then(() => {
                                      refresh();
                                      onChanged();
                                    })
                                : undefined
                            }
                            related={(id) => {
                              const to: Route = { ...route, alert: id };
                              return { href: href(to), open: () => go(to) };
                            }}
                          />
                        </div>
                      )}
                    </li>
                  );
                })}
              </ul>
              {shown.length < kept.length && (
                <LoadMore busy={false} onMore={() => setDrawn(shown.length + ALERTS_SHOWN)} />
              )}
            </div>
          ) : (
            <Empty inline title={words.empty[route.state ?? "open"]} />
          )}
        </>
      )}
      {remove && (
        <Modal compact title={`Delete ${remove.name}?`} onClose={closeDelete}>
          <div className="flex min-w-0 flex-col gap-4 p-5">
            <div className="flex flex-col gap-1.5">
              <p className="break-words text-aui-lg font-medium">Delete {remove.name}?</p>
              <p className="text-aui-sm text-aui-muted">
                This standing alert will stop watching for changes.
              </p>
            </div>
            {deleteProblem && <Problem message={deleteProblem} />}
            <div className="flex flex-wrap justify-end gap-2">
              <Button variant="outline" disabled={deleting} onClick={closeDelete}>
                {defaultCopy.confirm.keep}
              </Button>
              <Button
                variant="destructive"
                disabled={deleting}
                onClick={() => void deleteRule(remove.name)}
              >
                {deleting ? "Deleting…" : "Delete"}
              </Button>
            </div>
          </div>
        </Modal>
      )}
    </Page>
  );
}
