import { defaultCopy } from "@humagen/components";
import {
  CheckIcon,
  ChevronRightIcon,
  ClockIcon,
  ListChecksIcon,
  smallButton,
} from "@humagen/renderweb";
import { cn } from "@humagen/renderweb/lib/utils";
import { Button } from "@humagen/renderweb/ui/button";
import {
  Expand,
  ExpandButton,
  Modal,
  SelectionBar,
  SelectionRow,
  StateMark,
  UndoNote,
  useFocusAfterSelection,
  useGlide,
  useSelection,
} from "@humagen/web";
import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { AlertDetail, type RelatedAlert } from "./AlertTriage.tsx";
import { sessionName, useAlertSessions, useFailedRuns, useRelatedAlerts } from "./alertDetails.ts";
import { alertCause, alertSource, alertTitle } from "./alertWords.ts";
import { type AlertRuleConfig, api } from "./api.ts";
import { FilterSelect, follow } from "./cards.tsx";
import { FilterToggle } from "./FilterToggle.tsx";
import { age } from "./format.ts";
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
  primary,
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
 * One set of tracks for the header and rows of the table. A row is one line
 * everywhere: what happened, how pressing, when. Why, what to do next and,
 * stacked, its actions open under it from the chevron (DES-176).
 */
const alertTable =
  "@3xl:pointer-fine:grid-cols-[minmax(0,1fr)_6.5rem_4.25rem_5.5rem_11.75rem_2rem] @3xl:pointer-fine:items-center @3xl:pointer-fine:gap-x-3 @3xl:pointer-fine:relative";
const alertRowAction = cn(button, smallButton, "min-w-0");
/** Under the pointer the row's fill goes past its words on both sides, and round its box. */
const alertLit =
  "@3xl:pointer-fine:hover:bg-aui-hover @3xl:pointer-fine:hover:shadow-[-1.75rem_0_0_var(--aui-hover),0.75rem_0_0_var(--aui-hover)]";
/** What to do about it: one width in the table, so every row's ends in line, and wide enough for Review Failed Answer. */
const alertAct = cn(button, smallButton, "min-w-0 @3xl:pointer-fine:w-36");
/** Stacked, the two are one size, but on the narrowest phones the first keeps its words whole. */
const cardSize =
  "min-w-0 gap-1.5 @3xl:pointer-fine:h-9 @3xl:pointer-fine:px-3 @3xl:pointer-fine:text-aui-sm";
const cardAct = cn(button, smallButton, cardSize);
/** The one thing most people press, filled as a primary action is. */
const cardMain = cn(primary, smallButton, cardSize);
/** It leads somewhere: said by a chevron where the bar has room for one. */
const cardGoes = <ChevronRightIcon size={16} className="hidden @3xl:pointer-fine:block" />;
/**
 * An open alert is a card: its line, what happened, then a bar of its own for
 * what to do. It is as wide as the fill a row takes under the pointer, so its
 * words stay under the table's headings.
 */
const alertCard =
  "z-[1] -mx-3 my-2 rounded-aui-lg bg-aui-surface px-3 pb-3 shadow-aui-sm ring-1 ring-aui-border @3xl:pointer-fine:-mr-3 @3xl:pointer-fine:-ml-7 @3xl:pointer-fine:pr-3 @3xl:pointer-fine:pl-7";
const alertActions =
  "grid min-w-0 flex-1 grid-cols-[minmax(8.9rem,1fr)_minmax(0,1fr)] items-center gap-2 sm:max-w-xs @3xl:pointer-fine:flex @3xl:pointer-fine:max-w-none @3xl:pointer-fine:justify-end";
/**
 * A row's second action. In the table it is its icon, named by a label that
 * shows on hover and on keyboard focus. In a stacked row it is a button in
 * words, the same size as the one beside it.
 */
function RowAction({
  label,
  icon,
  worded = false,
  disabled,
  onClick,
}: {
  label: string;
  icon: ReactNode;
  /** In a card's action bar: its icon and its words, at every size. */
  worded?: boolean;
  disabled?: boolean;
  onClick: () => void;
}) {
  if (worded)
    return (
      <button type="button" disabled={disabled} onClick={onClick} className={cardAct}>
        {icon}
        <span className="min-w-0 truncate">{label}</span>
      </button>
    );
  return (
    <button
      type="button"
      aria-label={label}
      disabled={disabled}
      onClick={onClick}
      className={`${alertRowAction} group/action relative @3xl:pointer-fine:size-8 @3xl:pointer-fine:border-transparent @3xl:pointer-fine:bg-transparent @3xl:pointer-fine:px-0 @3xl:pointer-fine:text-aui-muted @3xl:pointer-fine:shadow-none`}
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
/** An alert's title: one line, and whole once its row is open or its link has the keyboard's focus. */
const alertTitleLines = (open: boolean) =>
  `break-words ${open ? "" : "line-clamp-1 group-focus-visible/title:line-clamp-none"}`;
/**
 * Boxes are for choosing several: in the table they stand in the page's
 * gutter, on hover, focus or once one is ticked. Stacked they show only while
 * selecting, as wide as the chevron they stand in for, so a title keeps its
 * width and no row changes height.
 */
const alertCheck = (selecting: boolean, card = false) =>
  `relative z-10 size-7 items-center justify-center pointer-coarse:size-11 @3xl:pointer-fine:absolute @3xl:pointer-fine:top-0 ${card ? "@3xl:pointer-fine:left-0 @3xl:pointer-fine:h-12" : "@3xl:pointer-fine:-left-7 @3xl:pointer-fine:h-14"} @3xl:pointer-fine:w-7 ${selecting ? "inline-flex" : "hidden @3xl:pointer-fine:inline-flex @3xl:pointer-fine:opacity-0 @3xl:pointer-fine:group-hover/alert:opacity-100 @3xl:pointer-fine:focus-within:opacity-100"}`;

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
  // Another view starts over. News reads the same one again in place, so what
  // is on screen, and what is picked in it, stays until the answer comes.
  const read = useRef<typeof refresh>(undefined);
  // biome-ignore lint/correctness/useExhaustiveDependencies: news is a reason to read again
  useEffect(() => {
    if (read.current !== refresh) {
      read.current = refresh;
      setRows(undefined);
      setDrawn(ALERTS_SHOWN);
    }
    refresh();
    return () => {
      request.current++;
    };
  }, [refresh, tick]);
  const kept = (rows ?? []).filter((a) => !route.source || a.kind === route.source);
  // The rows drawn: a page at a time, and always as far as the alert an address opens.
  const shown = kept.slice(0, Math.max(drawn, kept.findIndex((a) => a.id === route.alert) + 1));
  const list = useGlide<HTMLUListElement>(shown.map((a) => a.id));
  // What the rows and the open one name but do not say: sessions, the failed run, related alerts.
  const opened = shown.find((a) => a.id === route.alert);
  const runOf = useFailedRuns(opened);
  const known = useRelatedAlerts(opened, kept);
  const sessions = useAlertSessions(
    [...shown, ...(opened?.triage?.related ?? []).flatMap((r) => known.get(r.id) ?? [])].flatMap(
      (a) => a.session || [],
    ),
    rows,
  );
  /** A related alert opens in the list that holds it: this one, or its own state's. */
  const relatedTo = ({ id, title }: { id: string; title: string }): RelatedAlert => {
    const alert = known.get(id);
    if (!alert) return { id, title };
    const here = kept.some((a) => a.id === id);
    return {
      id,
      title: alertTitle(alert),
      alert,
      where: sessionName(sessions.get(alert.session ?? ""), alert),
      to: here
        ? { ...route, alert: id }
        : {
            page: "alerts",
            alert: id,
            mine: false,
            ...(alert.state === "open" ? {} : { state: alert.state }),
          },
    };
  };
  const selection = useSelection(
    canWrite ? shown.map((a) => a.id) : [],
    JSON.stringify([key, route.tab]),
  );
  const selecting = selection.active;
  const picked = shown.filter((a) => selection.has(a.id));
  const table = useRef<HTMLDivElement>(null);
  useFocusAfterSelection(selecting, () =>
    table.current?.querySelector<HTMLElement>("[data-selection-row] button"),
  );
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
      if (unmute.length > 0) await turnOn(unmute);
      if (before)
        setMutedNow(
          await mutedBy(done.filter(isSuggestion).map(suggestionKind), before).catch(() => []),
        );
    } catch (e) {
      setProblem(failure(e));
    } finally {
      if (!restore) selection.complete(done.map((a) => a.id));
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
        <UndoNote
          busy={busy}
          onUndo={() => void change(undo, "open", true)}
          onDismiss={() => {
            setUndo([]);
            setMutedNow([]);
          }}
        >
          {words.updated(undo.length)}
          {mutedNow.length > 0 &&
            ` ${defaultCopy.suggestions.muted(mutedNow.map((k) => kindWords(k).toLowerCase()).join(", "))}`}
        </UndoNote>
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
            <div ref={table} className="flex min-w-0 flex-col">
              {canWrite && (
                <SelectionRow
                  active={selecting}
                  onStart={selection.start}
                  className="-mt-4 @3xl:pointer-fine:mt-0"
                  rest="@3xl:pointer-fine:hidden"
                  // Over the headings, with its box in the page's gutter where the rows' are.
                  over="@3xl:pointer-fine:-mb-11 @3xl:pointer-fine:-ml-7 @3xl:pointer-fine:h-11"
                  bar={
                    <SelectionBar
                      label={words.table.bar}
                      prompt={words.table.prompt}
                      count={picked.length}
                      all={selection.all}
                      allLabel={words.table.selectAll}
                      busy={busy}
                      onAll={selection.selectAll}
                      onClear={selection.clear}
                      boxClassName="w-11 @3xl:pointer-fine:w-7"
                      actions={[
                        {
                          label: words.markDone,
                          name: words.markSelectedDone,
                          icon: <CheckIcon size={16} />,
                          onSelect: () => void change(picked, "resolved"),
                        },
                        {
                          label: words.snooze,
                          name: words.snoozeSelected,
                          icon: <ClockIcon size={16} />,
                          onSelect: () => void change(picked, "snoozed"),
                        },
                      ]}
                    />
                  }
                />
              )}
              <div
                data-selection-head
                className={`group/alert hidden min-h-11 border-b border-aui-border text-aui-xs text-aui-muted @3xl:pointer-fine:grid ${selecting ? "invisible" : ""} ${alertTable}`}
              >
                <label className={alertCheck(false)}>
                  {/* The bar brings its own while it covers this. */}
                  {canWrite && !selecting && (
                    <input
                      type="checkbox"
                      aria-label={words.table.selectAll}
                      checked={false}
                      onChange={selection.selectAll}
                    />
                  )}
                </label>
                <span aria-hidden>{words.table.alert}</span>
                <span aria-hidden>{words.table.source}</span>
                <span aria-hidden>{words.table.priority}</span>
                <span aria-hidden>{words.table.when}</span>
              </div>
              <ul ref={list} aria-label={words.table.label} className="flex min-w-0 flex-col">
                {shown.map((a) => {
                  const to = alertDestination(a);
                  const label = alertActionLabel(a);
                  // The agent it is about by the name people see, not its handle.
                  const said = alertTitle(a);
                  // Where it happened tells apart the alerts that share a title.
                  const where = sessionName(sessions.get(a.session ?? ""), { title: said });
                  const named = where ? `alert-${a.id} alert-where-${a.id}` : `alert-${a.id}`;
                  // A suggestion: its button is named by its kind, its check mark
                  // dismisses it, its ⋯ snoozes it a week, and it has no triage.
                  const suggestion = isSuggestion(a);
                  const cause = !!a.triage && !suggestion;
                  const open = !selecting && route.alert === a.id;
                  const card = open && cause;
                  const title = "min-w-0 max-w-full font-medium text-aui-sm text-aui-fg";
                  return (
                    <li
                      key={a.id}
                      data-selecting={selecting || undefined}
                      className={`group/alert relative grid items-center gap-x-2 py-1.5 @3xl:pointer-fine:py-2.5 ${card ? alertCard : `border-b border-aui-border transition-[background-color,box-shadow] ${alertLit}`} ${selecting ? "grid-cols-[auto_minmax(0,1fr)_auto]" : "grid-cols-[minmax(0,1fr)_auto_auto]"} ${alertTable} ${selection.has(a.id) ? "bg-aui-hover shadow-[-0.625rem_0_0_var(--aui-hover),0.625rem_0_0_var(--aui-hover)] @3xl:pointer-fine:shadow-[-1.75rem_0_0_var(--aui-hover),0.75rem_0_0_var(--aui-hover)]" : ""}`}
                    >
                      <label className={alertCheck(selecting, card)}>
                        {canWrite && (
                          <input
                            type="checkbox"
                            aria-label={`Select ${said}`}
                            aria-describedby={where ? `alert-where-${a.id}` : undefined}
                            checked={selection.has(a.id)}
                            disabled={busy}
                            className="size-4 accent-aui-accent"
                            onChange={(e) =>
                              selection.select(
                                a.id,
                                "shiftKey" in e.nativeEvent && e.nativeEvent.shiftKey === true,
                                e.target.checked,
                              )
                            }
                          />
                        )}
                      </label>
                      {/* Stacked, its parts are the row's own: the chevron ends the line, after the time. */}
                      <span className="contents @3xl:pointer-fine:flex @3xl:pointer-fine:min-w-0 @3xl:pointer-fine:items-center @3xl:pointer-fine:gap-1">
                        {to ? (
                          // An alert with no session (maintenance before a workspace has a model) opens its page.
                          <a
                            href={href(to)}
                            onClick={(event) => {
                              if (selecting && !event.metaKey && !event.ctrlKey) {
                                event.preventDefault();
                                if (!busy) selection.select(a.id, event.shiftKey);
                              } else follow(event, () => go(to));
                            }}
                            // The title is as tall as a pointer needs, and on a touch screen as a finger does.
                            className={`${title} group/title inline-flex min-h-6 items-center rounded-aui-sm underline-offset-4 focus-visible:outline-2 focus-visible:outline-aui-accent ${selecting ? "static @max-3xl:after:absolute @max-3xl:after:inset-0 pointer-coarse:after:absolute pointer-coarse:after:inset-0" : "relative hover:underline pointer-coarse:min-h-11"}`}
                            title={where ? `${said}, ${where}` : said}
                          >
                            {/* One line: where goes, not to a sliver but whole, when the title leaves it no room. */}
                            <span
                              className={`flex min-w-0 flex-1 flex-wrap gap-x-2 ${open ? "" : "h-[1lh] overflow-hidden group-focus-visible/title:h-auto"}`}
                            >
                              <span
                                id={`alert-${a.id}`}
                                className={`max-w-full ${alertTitleLines(open)}`}
                              >
                                {said}
                              </span>
                              {where && (
                                // The card says it again, as a fact with a link.
                                <span
                                  id={`alert-where-${a.id}`}
                                  hidden={card}
                                  className="min-w-0 flex-1 basis-20 truncate font-normal text-aui-muted"
                                >
                                  {where}
                                </span>
                              )}
                            </span>
                          </a>
                        ) : (
                          <span
                            id={`alert-${a.id}`}
                            className={`${title} ${alertTitleLines(open)}`}
                            title={said}
                          >
                            {said}
                          </span>
                        )}
                        {!selecting && (
                          <ExpandButton
                            open={open}
                            controls={cause ? `triage-${a.id}` : `alert-more-${a.id}`}
                            label={words.triage.more(said)}
                            aria-describedby={where ? `alert-where-${a.id}` : undefined}
                            onClick={() => go({ ...route, alert: open ? undefined : a.id })}
                            // In the table a row with nothing to add has none: its actions are in view.
                            className={`order-1 @3xl:pointer-fine:order-none ${cause ? "" : "@3xl:pointer-fine:hidden"}`}
                          />
                        )}
                      </span>
                      <span className="flex min-w-0 items-center gap-x-2.5 text-aui-xs text-aui-muted @3xl:pointer-fine:contents">
                        <span className="hidden min-w-0 truncate @3xl:pointer-fine:inline">
                          {alertSource(a.kind)}
                        </span>
                        <span className="hidden shrink-0 @3xl:pointer-fine:inline">
                          <AlertMark alert={a} />
                        </span>
                        {/* Stacked, only an urgent alert says how pressing it is. */}
                        {alertPriority(a) === "urgent" && (
                          <StateMark state="urgent" className="@3xl:pointer-fine:hidden" />
                        )}
                        <time dateTime={a.at} title={ago(a.at)} className="shrink-0">
                          {age(a.at)}
                        </time>
                      </span>
                      {cause && (
                        <div className="order-2 col-span-full min-w-0 @3xl:pointer-fine:order-3">
                          <Expand open={open}>
                            <AlertDetail
                              alert={a}
                              title={said}
                              triage={{ ...a.triage!, cause: alertCause(a) }}
                              session={sessions.get(a.session ?? "")}
                              run={runOf(a)}
                              related={a.triage?.related?.map(relatedTo)}
                              go={go}
                              onJudge={
                                canWrite
                                  ? (verdict) =>
                                      sessionCenter.judgeTriage(a.id, verdict).then(() => {
                                        refresh();
                                        onChanged();
                                      })
                                  : undefined
                              }
                            />
                          </Expand>
                        </div>
                      )}
                      <span
                        id={`alert-more-${a.id}`}
                        // Stacked, its height eases open under the line. In the table they are cells.
                        className={`order-2 col-span-full grid transition-[grid-template-rows,visibility] duration-(--aui-dur-row) motion-reduce:transition-none ${card ? "@3xl:pointer-fine:order-4" : "@3xl:pointer-fine:visible @3xl:pointer-fine:contents"} ${open ? "grid-rows-[1fr]" : "invisible grid-rows-[0fr]"}`}
                      >
                        <span
                          // Clipped only while its height moves: open, its menu reaches past it.
                          className={`flex min-h-0 items-center gap-2 ${card ? "aui-unclip pt-3" : `@3xl:pointer-fine:contents ${open ? "aui-unclip px-0.5 pt-1.5 pb-1" : "overflow-hidden"}`}`}
                        >
                          <span
                            className={
                              card
                                ? "grid min-w-0 flex-1 grid-cols-[minmax(8.9rem,1fr)_minmax(0,1fr)] items-center gap-2 @3xl:pointer-fine:flex"
                                : alertActions
                            }
                          >
                            {/* The title views where it came from; the button asks the agent about it. */}
                            {canWrite && reviewable(a) ? (
                              <button
                                type="button"
                                className={card ? cardMain : alertAct}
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
                                {card && cardGoes}
                              </button>
                            ) : (
                              <button
                                type="button"
                                // In the table the title already opens it, so Open stands back.
                                className={
                                  card
                                    ? cardMain
                                    : `${alertAct} ${label === "Open" ? "@3xl:pointer-fine:border-transparent @3xl:pointer-fine:bg-transparent @3xl:pointer-fine:text-aui-muted @3xl:pointer-fine:shadow-none" : ""}`
                                }
                                title={label}
                                onClick={() => {
                                  const page = alertPage(a) ?? to;
                                  if (page) go(page);
                                }}
                              >
                                <span className="min-w-0 truncate">{label}</span>
                                {card && cardGoes}
                              </button>
                            )}
                            {canWrite && (
                              <RowAction
                                label={
                                  suggestion ? defaultCopy.suggestions.dismiss : words.markDone
                                }
                                icon={<CheckIcon size={16} />}
                                worded={card}
                                disabled={busy}
                                onClick={() => void change([a], "resolved")}
                              />
                            )}
                          </span>
                          {canWrite && (
                            <MoreMenu
                              label={words.more}
                              describedBy={named}
                              items={[
                                {
                                  label: defaultCopy.selection.start,
                                  icon: <ListChecksIcon size={16} />,
                                  onSelect: () => selection.select(a.id),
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
                          )}
                        </span>
                      </span>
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
