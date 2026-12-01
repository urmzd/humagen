import { defaultCopy } from "@humagen/components";
import { CheckIcon, ClockIcon } from "@humagen/render-web";
import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { TriageDetail } from "./AlertTriage.tsx";
import { type AlertRuleConfig, api } from "./api.ts";
import { FilterSelect, follow, Pill } from "./cards.tsx";
import { href, type Route } from "./route.ts";
import { AlertMark } from "./SessionCenter.tsx";
import {
  type Alert,
  alertActionLabel,
  alertDestination,
  alertPage,
  orderAlerts,
  reviewable,
  sessionCenter,
} from "./sessionCenter.ts";
import {
  ago,
  button,
  Confirm,
  MoreMenu,
  Page,
  Problem,
  Segmented,
  SkeletonRows,
  Tabs,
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

/** One set of tracks for the header and rows. The action column fits all three controls. */
const alertRow =
  "grid grid-cols-[1.5rem_minmax(0,1fr)] items-center gap-x-3 gap-y-2 px-4 @3xl:pointer-fine:grid-cols-[1.5rem_minmax(0,1fr)_6.5rem_4.25rem_5.5rem_15rem]";
const alertActions =
  "col-start-2 grid min-w-0 grid-cols-[repeat(2,minmax(0,max-content))] items-center gap-2 @lg:flex @3xl:pointer-fine:col-start-auto @3xl:pointer-fine:justify-end";
/**
 * A row's lesser action. In the table it is its icon, named by a label that
 * shows on hover and on keyboard focus; in a stacked row, and on touch where
 * nothing hovers, the label is written beside the icon.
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
      className="group/action relative inline-flex min-h-8 min-w-8 items-center justify-center gap-1.5 whitespace-nowrap rounded-aui px-1.5 text-aui-sm text-aui-muted transition-colors hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent disabled:opacity-50 pointer-coarse:min-h-11 pointer-coarse:min-w-11 @3xl:pointer-fine:size-8"
    >
      {icon}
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
const alertCheck =
  "inline-flex size-6 items-center justify-center self-start pointer-coarse:size-11 @3xl:pointer-fine:self-center";

const priorityLabel = { urgent: "Urgent", normal: "Normal", low: "Low" };

export function AlertsPage({
  route,
  go,
  canWrite,
  onChanged,
  tick,
}: {
  route: Extract<Route, { page: "alerts" }>;
  go: (route: Route) => void;
  canWrite: boolean;
  onChanged: () => void;
  tick: unknown;
}) {
  const [rows, setRows] = useState<Alert[]>();
  const request = useRef(0);
  const [rules, setRules] = useState<AlertRuleConfig[]>();
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [problem, setProblem] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [undo, setUndo] = useState<Alert[]>([]);
  const [remove, setRemove] = useState<AlertRuleConfig>();
  const key = JSON.stringify({
    state: route.state ?? "open",
    mine: route.mine === false ? "false" : "true",
    ...(route.priority ? { priority: route.priority } : {}),
    ...(route.source ? { source: route.source } : {}),
  });
  const refresh = useCallback(() => {
    const generation = ++request.current;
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
  }, [key, route.tab]);
  useEffect(() => {
    setRows(undefined);
    setSelected(new Set());
    refresh();
    return () => {
      request.current++;
    };
  }, [refresh, tick]);
  const change = async (
    items: Alert[],
    state: "open" | "resolved" | "snoozed",
    restore = false,
  ) => {
    setBusy(true);
    setProblem(undefined);
    const done: Alert[] = [];
    try {
      for (const a of items) {
        await sessionCenter.change(
          a.id,
          restore
            ? {
                state: a.state ?? "open",
                ...(a.snoozed_until ? { snoozed_until: a.snoozed_until } : {}),
              }
            : {
                state,
                ...(state === "snoozed"
                  ? { snoozed_until: new Date(Date.now() + 60 * 60 * 1000).toISOString() }
                  : {}),
              },
        );
        done.push(a);
      }
      setSelected(new Set());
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
  const shown = (rows ?? []).filter((a) => !route.source || a.kind === route.source);
  const picked = shown.filter((a) => selected.has(a.id));
  return (
    <Page
      title="Alerts"
      tabs={
        <Tabs
          label="Alerts sections"
          value={route.tab ?? "open"}
          tabs={[
            { id: "open", label: "Alerts" },
            { id: "watching", label: "Watching" },
          ]}
          onChange={(tab) => go({ ...route, tab: tab === "watching" ? "watching" : undefined })}
        />
      }
    >
      <Problem message={problem ?? null} />
      {undo.length > 0 && (
        <p role="status" className="flex items-center gap-3 text-aui-sm">
          {words.updated(undo.length)}{" "}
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
            <p className="text-aui-sm text-aui-muted">
              No standing alerts. Ask an agent what you want to watch.
            </p>
          )}
        </>
      ) : (
        <>
          <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center">
            <Segmented<"open" | "snoozed" | "resolved">
              label={words.stateLabel}
              value={route.state ?? "open"}
              options={(["open", "snoozed", "resolved"] as const).map((id) => ({
                id,
                label: words.states[id],
              }))}
              onChange={(v) => go({ ...route, state: v })}
            />
            <Segmented<"any" | keyof typeof priorityLabel>
              label="Alert priority"
              value={route.priority ?? "any"}
              options={[
                { id: "any", label: "Any priority" },
                { id: "urgent", label: "Urgent" },
                { id: "normal", label: "Normal" },
                { id: "low", label: "Low" },
              ]}
              onChange={(v) => go({ ...route, priority: v === "any" ? undefined : v })}
            />
            <div className="flex gap-2 sm:ml-auto">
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
                    label: `${kind[0]?.toUpperCase() ?? ""}${kind.slice(1).replaceAll("_", " ")}`,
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
            <div className="flex min-w-0 flex-col gap-1.5">
              <div className={`${alertRow} min-h-9 py-1 text-aui-2xs text-aui-muted`}>
                <label className={alertCheck}>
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
                  <span className="col-span-full col-start-2 flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1">
                    <span className="text-aui-fg">{words.table.selected(picked.length)}</span>
                    <button
                      type="button"
                      className={textAction}
                      disabled={busy}
                      onClick={() => void change(picked, "resolved")}
                    >
                      {words.markSelectedDone}
                    </button>
                    <button
                      type="button"
                      className={textAction}
                      disabled={busy}
                      onClick={() => void change(picked, "snoozed")}
                    >
                      {words.snoozeSelected}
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
              <ul aria-label={words.table.label} className="flex min-w-0 flex-col gap-1.5">
                {shown.map((a) => {
                  const to = alertDestination(a);
                  const label = alertActionLabel(a);
                  const title = "min-w-0 max-w-full font-medium text-aui-sm text-aui-fg";
                  return (
                    <li
                      key={a.id}
                      // The same soft row, with space between rows, as every table (DataTable).
                      className={`${alertRow} rounded-aui-lg py-3 transition-colors hover:bg-aui-hover ${selected.has(a.id) ? "bg-aui-hover" : "bg-[color-mix(in_oklab,var(--aui-hover)_55%,transparent)]"}`}
                    >
                      <label className={alertCheck}>
                        {canWrite && (
                          <input
                            type="checkbox"
                            aria-label={`Select ${a.title}`}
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
                      <span className="flex min-w-0 flex-col items-start gap-1">
                        {to ? (
                          // An alert with no session (maintenance before a workspace has a model) opens its page.
                          <a
                            href={href(to)}
                            onClick={(event) => follow(event, () => go(to))}
                            // The title is as tall as a pointer needs, and on a touch screen as a finger does.
                            className={`${title} group/title rounded-aui-sm underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-aui-accent inline-flex min-h-6 items-center pointer-coarse:min-h-11`}
                            title={a.title}
                          >
                            <span className={alertTitleLines}>{a.title}</span>
                          </a>
                        ) : (
                          <span className={`${title} ${alertTitleLines}`} title={a.title}>
                            {a.title}
                          </span>
                        )}
                        {a.triage && (
                          // What the triage suggests, in one line; pressed, it opens under the row.
                          <button
                            type="button"
                            aria-expanded={route.alert === a.id}
                            aria-controls={`triage-${a.id}`}
                            aria-label={words.triage.show(a.title)}
                            onClick={() =>
                              go({ ...route, alert: route.alert === a.id ? undefined : a.id })
                            }
                            className="flex min-h-6 min-w-0 max-w-full items-center gap-2 rounded-aui-sm text-left text-aui-xs text-aui-muted hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:min-h-11"
                          >
                            <Pill
                              size="compact"
                              tone={
                                a.triage.severity === "critical"
                                  ? "bad"
                                  : a.triage.severity === "warning"
                                    ? "warn"
                                    : "neutral"
                              }
                            >
                              {words.triage.severity[a.triage.severity]}
                            </Pill>
                            <span className="min-w-0 truncate">{a.triage.cause}</span>
                          </button>
                        )}
                      </span>
                      <span className="col-start-2 flex min-w-0 items-center gap-3 @3xl:pointer-fine:contents">
                        <span className="min-w-0 truncate text-aui-xs text-aui-muted">
                          {a.kind[0]?.toUpperCase()}
                          {a.kind.slice(1).replaceAll("_", " ")}
                        </span>
                        <span className="shrink-0">
                          <AlertMark alert={a} />
                        </span>
                        <span className="shrink-0 truncate text-aui-xs text-aui-muted">
                          {ago(a.at)}
                        </span>
                      </span>
                      <span className={alertActions}>
                        {/* The title views where it came from; the button asks the agent about it. */}
                        {canWrite && reviewable(a) ? (
                          <button
                            type="button"
                            className={`${button} col-span-2 w-[9.5rem] max-w-full`}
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
                            className={`${button} col-span-2 w-[9.5rem] max-w-full`}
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
                          <>
                            <RowAction
                              label={words.markDone}
                              icon={<CheckIcon size={16} />}
                              disabled={busy}
                              onClick={() => void change([a], "resolved")}
                            />
                            <MoreMenu
                              label={words.more}
                              items={[
                                {
                                  label: words.snooze,
                                  icon: <ClockIcon size={16} />,
                                  disabled: busy,
                                  onSelect: () => void change([a], "snoozed"),
                                },
                              ]}
                            />
                          </>
                        )}
                      </span>
                      {a.triage && route.alert === a.id && (
                        <div className="col-span-full col-start-2 min-w-0">
                          <TriageDetail
                            id={a.id}
                            triage={a.triage}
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
            </div>
          ) : (
            <p className="text-aui-sm text-aui-muted">{words.empty[route.state ?? "open"]}</p>
          )}
        </>
      )}
      {remove && (
        <Confirm
          question={`Delete ${remove.name}? This standing alert will stop watching for changes.`}
          action="Delete"
          onKeep={() => setRemove(undefined)}
          onConfirm={() => {
            action(api.deleteAlertRule(remove.name));
            setRemove(undefined);
          }}
        />
      )}
    </Page>
  );
}
