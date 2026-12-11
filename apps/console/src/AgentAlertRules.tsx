import { type FormEvent, type ReactNode, useEffect, useId, useRef, useState } from "react";
import { type AlertKind, type AlertRule, ApiError, alertRuleEdit, api } from "./api.ts";
import { ApproversField } from "./approvers.tsx";
import { Pill } from "./cards.tsx";
import { SettingsGroup } from "./SettingsParts.tsx";
import {
  boxedRow,
  button,
  Confirm,
  field,
  Menu,
  MoreMenu,
  Problem,
  primary,
  Segmented,
} from "./ui.tsx";

type Severity = AlertRule["severity"];

/** The units a time is written in, and the seconds in each. */
type Unit = "seconds" | "minutes" | "hours" | "days";
const SECONDS: Record<Unit, number> = { seconds: 1, minutes: 60, hours: 3600, days: 86_400 };
const UNIT_LABEL: Record<Unit, string> = {
  seconds: "Seconds",
  minutes: "Minutes",
  hours: "Hours",
  days: "Days",
};
/** A window or a quiet time. */
const SPAN_UNITS: Unit[] = ["minutes", "hours", "days"];
/** How long a run took. */
const RUN_UNITS: Unit[] = ["seconds", "minutes", "hours"];
/** The furthest back a rule looks, and the longest it stays quiet: 30 days. */
const MAX_SPAN = 30 * SECONDS.days;

/**
 * Each condition a rule may check, in the order the list groups them: what
 * the condition menu says, the name a suggested rule is made under (after the
 * agent's, as this page has always named them), and what a new one starts with.
 */
const KINDS: {
  kind: AlertKind;
  label: string;
  preset?: string;
  start: Partial<AlertRule> & { severity: Severity };
}[] = [
  { kind: "run_failed", label: "A run fails", preset: "fails", start: { severity: "critical" } },
  {
    kind: "failure_rate",
    label: "Failure rate passes a threshold",
    preset: "failure-rate",
    start: { severity: "critical", threshold: 20, window_seconds: 3600, min_runs: 5 },
  },
  {
    kind: "slow_run",
    label: "A run takes too long",
    preset: "slow",
    start: { severity: "warning", threshold: 300 },
  },
  {
    kind: "eval_below",
    label: "An eval's pass rate falls short",
    preset: "quality",
    start: { severity: "warning", threshold: 80 },
  },
  {
    kind: "spend",
    label: "Spend passes an amount",
    start: { severity: "warning", threshold_micros: 10_000_000, window_seconds: 86_400 },
  },
];
const kindOf = (kind: AlertKind) => KINDS.find((k) => k.kind === kind) ?? KINDS[0]!;

/** A rule as its form holds it: numbers as typed, each time with its unit. */
interface Draft {
  kind: AlertKind;
  severity: Severity;
  /** A percentage, a time in `thresholdUnit`, or dollars. */
  threshold: string;
  thresholdUnit: Unit;
  window: string;
  windowUnit: Unit;
  minRuns: string;
  cooldown: string;
  cooldownUnit: Unit;
  notify: string[];
  on: boolean;
}

/** A time in the largest unit that holds it whole. */
function split(seconds: number, units: Unit[]): [number, Unit] {
  for (const u of [...units].reverse())
    if (seconds > 0 && seconds % SECONDS[u] === 0) return [seconds / SECONDS[u], u];
  const u = units[0]!;
  return [Math.round((seconds / SECONDS[u]) * 100) / 100, u];
}

const num = (s: string) => (s.trim() === "" ? Number.NaN : Number(s));
const shown = (n: number) => (Number.isFinite(n) ? String(Math.round(n * 100) / 100) : "…");

/** A time in words: "1 hour", "15 minutes". */
function span(seconds: number | undefined, units: Unit[]): string {
  if (seconds === undefined || !Number.isFinite(seconds)) return "…";
  const [n, u] = split(seconds, units);
  return `${shown(n)} ${n === 1 ? u.slice(0, -1) : u}`;
}

const usd = (micros: number | undefined) =>
  micros === undefined || !Number.isFinite(micros)
    ? "$…"
    : `$${(micros / 1_000_000).toLocaleString(undefined, { maximumFractionDigits: 2 })}`;

/** A rule in one sentence: "Failure rate reaches 20% over 1 hour, with at least 5 runs". */
export function sentence(r: AlertRule): string {
  switch (r.kind) {
    case "run_failed":
      return "A run fails";
    case "failure_rate": {
      const runs = r.min_runs ?? Number.NaN;
      return `Failure rate reaches ${shown(r.threshold ?? Number.NaN)}% over ${span(r.window_seconds, SPAN_UNITS)}, with at least ${shown(runs)} ${runs === 1 ? "run" : "runs"}`;
    }
    case "slow_run":
      return `A run takes longer than ${span(r.threshold, RUN_UNITS)}`;
    case "eval_below":
      return `An eval passes under ${shown(r.threshold ?? Number.NaN)}% of its cases`;
    case "spend":
      return `Spend reaches ${usd(r.threshold_micros)} over ${span(r.window_seconds, SPAN_UNITS)}`;
  }
}

/** The form's values for a rule, or for a kind's starting values. */
function draftOf(
  r: Partial<AlertRule> & { kind: AlertKind; severity: Severity },
  on: boolean,
): Draft {
  const [threshold, thresholdUnit]: [number, Unit] =
    r.kind === "slow_run"
      ? split(r.threshold ?? 0, RUN_UNITS)
      : [
          r.kind === "spend" ? (r.threshold_micros ?? 0) / 1_000_000 : (r.threshold ?? 0),
          "seconds",
        ];
  const [window, windowUnit] = split(r.window_seconds ?? 3600, SPAN_UNITS);
  const [cooldown, cooldownUnit]: [number, Unit] = r.cooldown_seconds
    ? split(r.cooldown_seconds, SPAN_UNITS)
    : [0, "minutes"];
  return {
    kind: r.kind,
    severity: r.severity,
    threshold: String(threshold),
    thresholdUnit,
    window: String(window),
    windowUnit,
    minRuns: String(r.min_runs ?? 5),
    cooldown: String(cooldown),
    cooldownUnit,
    notify: r.notify ?? [],
    on,
  };
}

/** A new condition, with what its kind starts with. What the person chose to be told and how loudly stays. */
function withKind(d: Draft, kind: AlertKind): Draft {
  const fresh = draftOf({ ...kindOf(kind).start, kind, severity: d.severity }, d.on);
  return { ...fresh, notify: d.notify, cooldown: d.cooldown, cooldownUnit: d.cooldownUnit };
}

/** The rule a form makes: only the fields its kind uses, so none carries another kind's threshold. */
function ruleOf(
  d: Draft,
  base: Pick<AlertRule, "name" | "agent" | "description" | "project">,
): AlertRule {
  const r: AlertRule = { name: base.name, kind: d.kind, agent: base.agent, severity: d.severity };
  if (base.description) r.description = base.description;
  if (base.project && d.kind !== "eval_below") r.project = base.project;
  const t = num(d.threshold);
  if (d.kind === "failure_rate" || d.kind === "eval_below") r.threshold = t;
  if (d.kind === "slow_run") r.threshold = t * SECONDS[d.thresholdUnit];
  if (d.kind === "spend") r.threshold_micros = Math.round(t * 1_000_000);
  if (d.kind === "failure_rate" || d.kind === "spend")
    r.window_seconds = Math.round(num(d.window) * SECONDS[d.windowUnit]);
  if (d.kind === "failure_rate") r.min_runs = num(d.minRuns);
  const quiet = Math.round(num(d.cooldown) * SECONDS[d.cooldownUnit]);
  if (quiet > 0) r.cooldown_seconds = quiet;
  if (d.notify.length > 0) r.notify = d.notify;
  if (!d.on) r.paused = true;
  return r;
}

/** What is wrong with a form, in a line, or nothing. */
function problemOf(d: Draft): string {
  const t = num(d.threshold);
  if ((d.kind === "failure_rate" || d.kind === "eval_below") && !(t >= 1 && t <= 100))
    return "Set a percentage from 1 to 100.";
  if (d.kind === "slow_run" && !(t > 0)) return "Set a time above zero.";
  if (d.kind === "spend" && !(t >= 0.01)) return "Set an amount of at least $0.01.";
  if (d.kind === "failure_rate" || d.kind === "spend") {
    const w = num(d.window) * SECONDS[d.windowUnit];
    if (!(w >= 60 && w <= MAX_SPAN)) return "Set a window from 1 minute to 30 days.";
  }
  if (d.kind === "failure_rate") {
    const m = num(d.minRuns);
    if (!(Number.isInteger(m) && m >= 1)) return "Set at least 1 run.";
  }
  const quiet = d.cooldown.trim() === "" ? 0 : num(d.cooldown) * SECONDS[d.cooldownUnit];
  if (!(quiet >= 0 && quiet <= MAX_SPAN)) return "Set a quiet time from 0 to 30 days.";
  return "";
}

const say = (e: unknown, otherwise: string) => (e instanceof ApiError ? e.message : otherwise);
const rank = (s: Severity) => (s === "critical" ? 0 : 1);
const stamp = (r: AlertRule) => Date.parse(r.updated_at ?? r.created_at ?? "") || 0;

/**
 * The rules that watch one agent, each one an item in one list: its
 * sentence, its severity, a switch and a ⋯ menu. Selecting an item opens it
 * in place to change it, one at a time. Items are grouped by condition, so a
 * Warning and a Critical rule on the same condition sit together. A common
 * condition with no rule yet is offered as an item that is off: turning it on
 * makes its rule. Turning a rule off pauses it, so its alerts stay on record.
 */
export function AgentAlertRules({
  name,
  rules,
  canWrite,
  onChanged,
}: {
  name: string;
  /** The rules that name this agent. */
  rules: AlertRule[];
  canWrite: boolean;
  onChanged: () => void;
  /** Not used: New Rule adds a rule here. Kept so the agent page need not change. */
  onOpenAlerts?: () => void;
}) {
  const [openKey, setOpenKey] = useState<string | null>(null);
  /**
   * The item being made: New Rule's at the top, or a duplicate under its
   * original, which keeps what the form does not show (its project, its
   * description).
   */
  const [extra, setExtra] = useState<{
    key: string;
    after?: string;
    start: Draft;
    kept?: Kept;
  } | null>(null);
  /** What this page saved, shown until the rules read again say the same or newer; null is deleted. */
  const [saved, setSaved] = useState<Record<string, AlertRule | null>>({});
  /** The item a rule was made in, so it stays the same item, with its focus, once it exists. */
  const [born, setBorn] = useState<Record<string, string>>({});
  const made = useRef(0);

  // Every rule a read has held. One that a later read no longer holds was
  // deleted elsewhere, so what this page saved of it is not shown; one this
  // page made that no read holds yet is.
  const read = useRef(new Set<string>());
  for (const r of rules) read.current.add(r.name);
  const byName = new Map(rules.map((r) => [r.name, r]));
  for (const [n, r] of Object.entries(saved)) {
    const now = byName.get(n);
    if (r === null) byName.delete(n);
    else if (now ? stamp(r) >= stamp(now) : !read.current.has(n)) byName.set(n, r);
  }
  const list = [...byName.values()];
  const taken = new Set(list.map((r) => r.name));

  /** A name no rule has: the suggested one for a preset, else its condition and severity. */
  const nameOf = (d: Draft, preset?: string) => {
    if (preset && kindOf(d.kind).preset === preset && !taken.has(`${name}-${preset}`))
      return `${name}-${preset}`;
    const base = `${name}-${d.kind.replaceAll("_", "-")}-${d.severity}`;
    let n = base;
    for (let i = 2; taken.has(n); i++) n = `${base}-${i}`;
    return n;
  };

  const open = (key: string) => {
    setOpenKey(key);
    if (extra && extra.key !== key) setExtra(null);
  };
  const close = () => {
    setOpenKey(null);
    setExtra(null);
  };
  const begin = (start: Draft, after?: string, kept?: Kept) => {
    made.current += 1;
    const key = `new-${made.current}`;
    setExtra({ key, after, start, kept });
    setOpenKey(key);
  };
  const newRule = () => {
    // A failure rate is where a Warning and a Critical rule pair up: the new one
    // takes the level the agent does not have yet.
    const k = kindOf("failure_rate");
    const has = (s: Severity) => list.some((r) => r.kind === k.kind && r.severity === s);
    const severity: Severity = has("critical") && !has("warning") ? "warning" : "critical";
    begin(draftOf({ ...k.start, kind: k.kind, severity }, true));
  };
  const keep = (key: string, rule: AlertRule, isNew: boolean) => {
    setSaved((s) => ({ ...s, [rule.name]: rule }));
    if (isNew) setBorn((b) => ({ ...b, [rule.name]: key }));
    onChanged();
  };

  const items: ReactNode[] = [];
  const used = new Set<string>();
  const item = (key: string, props: Omit<ItemProps, "open" | "canWrite" | "agent">) => {
    used.add(key);
    items.push(
      <RuleItem key={key} agent={name} canWrite={canWrite} open={openKey === key} {...props} />,
    );
  };
  const draftItem = () => {
    if (!extra) return;
    const { key, start, kept } = extra;
    item(key, {
      start,
      kept,
      nameOf: (d) => nameOf(d),
      onOpen: () => open(key),
      onClose: close,
      onSaved: (rule, done) => {
        keep(key, rule, true);
        if (done) close();
      },
    });
  };
  // Suggestions first, so a rule made from one keeps the suggestion's item.
  const offered = KINDS.filter(
    (k) => canWrite && k.preset && !list.some((r) => r.kind === k.kind),
  ).map((k) => k.kind);
  for (const k of offered) used.add(`kind-${k}`);

  if (extra && !extra.after) draftItem();
  for (const k of KINDS) {
    if (offered.includes(k.kind)) {
      const key = `kind-${k.kind}`;
      item(key, {
        start: draftOf({ ...k.start, kind: k.kind }, false),
        nameOf: (d) => nameOf(d, k.preset),
        onOpen: () => open(key),
        onClose: close,
        onSaved: (rule, done) => {
          keep(key, rule, true);
          if (done) close();
        },
      });
      continue;
    }
    const mine = list
      .filter((r) => r.kind === k.kind)
      .sort(
        (a, b) =>
          rank(a.severity) - rank(b.severity) ||
          (a.created_at ?? "").localeCompare(b.created_at ?? "") ||
          a.name.localeCompare(b.name),
      );
    for (const rule of mine) {
      const first = born[rule.name];
      const key = first && !used.has(first) ? first : `rule-${rule.name}`;
      item(key, {
        rule,
        start: draftOf(rule, !rule.paused),
        nameOf: (d) => nameOf(d),
        onOpen: () => open(key),
        onClose: close,
        onSaved: (r, done) => {
          keep(key, r, false);
          if (done) close();
        },
        onDuplicate: () =>
          begin(draftOf(rule, true), rule.name, {
            project: rule.project,
            description: rule.description,
          }),
        onDeleted: () => {
          setSaved((s) => ({ ...s, [rule.name]: null }));
          if (openKey === key) close();
          onChanged();
        },
      });
      if (extra?.after === rule.name) draftItem();
    }
  }
  // A duplicate whose original is gone stays where New Rule puts one.
  if (extra?.after && !taken.has(extra.after)) draftItem();

  return (
    <SettingsGroup
      title="Alert me when"
      hint="An alert lands in the inbox and stays until someone acknowledges it."
      actions={
        canWrite ? (
          <button type="button" className={button} onClick={newRule}>
            New Rule
          </button>
        ) : undefined
      }
      list
    >
      {items.length > 0 ? (
        items
      ) : (
        <li className={boxedRow}>
          <span className="text-aui-sm text-aui-muted">No rules watch this agent.</span>
        </li>
      )}
    </SettingsGroup>
  );
}

/** What a rule not made yet keeps that its form does not show: a duplicate's project and description. */
type Kept = Partial<Pick<AlertRule, "project" | "description">>;

interface ItemProps {
  /** The rule as saved. Absent for one not made yet: a suggestion, or a new one. */
  rule?: AlertRule;
  /** For a rule not made yet, what it keeps that the form does not show. */
  kept?: Kept;
  /** What the item shows while closed, and what its form starts from. */
  start: Draft;
  agent: string;
  open: boolean;
  canWrite: boolean;
  /** The name a rule not made yet is made under. */
  nameOf: (d: Draft) => string;
  onOpen: () => void;
  onClose: () => void;
  /** A rule was made or changed; `done` closes the item. */
  onSaved: (rule: AlertRule, done: boolean) => void;
  onDuplicate?: () => void;
  onDeleted?: () => void;
}

/** Critical and Warning in their status colors. */
function SeverityPill({ severity }: { severity: Severity }) {
  return (
    <Pill tone={severity === "critical" ? "bad" : "warn"}>
      {severity === "critical" ? "Critical" : "Warning"}
    </Pill>
  );
}

const dot = (tone: "bad" | "warn") => (
  <span
    aria-hidden
    className={`size-1.5 rounded-full ${tone === "bad" ? "bg-aui-bad" : "bg-aui-warn"}`}
  />
);

/**
 * One rule as an item. Closed, it is a sentence to select, its severity, its
 * switch and its ⋯. Open, its fields follow under the sentence, which reads
 * what they say, with Save and Cancel at the bottom.
 */
function RuleItem({
  rule,
  kept,
  start,
  agent,
  open,
  canWrite,
  nameOf,
  onOpen,
  onClose,
  onSaved,
  onDuplicate,
  onDeleted,
}: ItemProps) {
  const [draft, setDraft] = useState<Draft>(start);
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState("");
  const [turning, setTurning] = useState<boolean | undefined>();
  const [confirming, setConfirming] = useState(false);
  const textId = useId();
  const root = useRef<HTMLLIElement>(null);
  const head = useRef<HTMLButtonElement>(null);
  const wasOpen = useRef(false);

  // Opened: its first field takes focus. Closed from inside: its sentence does.
  useEffect(() => {
    if (open) root.current?.querySelector<HTMLElement>("form button, form input")?.focus();
    else if (wasOpen.current) {
      const at = document.activeElement;
      if (!at || at === document.body || root.current?.contains(at)) head.current?.focus();
    }
    wasOpen.current = open;
  }, [open]);

  const set = (patch: Partial<Draft>) => setDraft((d) => ({ ...d, ...patch }));
  const edit = () => {
    // A suggestion opened is one the person means to have: it is saved on.
    setDraft(rule ? start : { ...start, on: true });
    setProblem("");
    setConfirming(false);
    onOpen();
  };
  const base = rule ?? { name: "", agent };
  const showing = open ? ruleOf(draft, base) : (rule ?? ruleOf(start, base));
  const on = open && !rule ? draft.on : (turning ?? (rule ? !rule.paused : false));

  const turn = (next: boolean) => {
    // A rule not made yet takes its switch with it when it is saved.
    if (open && !rule) return set({ on: next });
    if (turning !== undefined) return;
    setProblem("");
    setTurning(next);
    const done = rule
      ? api.setAlertRulePaused(rule, !next)
      : api.createAlertRule(
          ruleOf({ ...start, on: true }, { ...kept, name: nameOf(start), agent }),
        );
    done
      .then((r) => onSaved(r, false))
      .catch((e) => setProblem(say(e, "The rule could not be changed.")))
      .finally(() => setTurning(undefined));
  };

  const save = async (e: FormEvent) => {
    e.preventDefault();
    const wrong = problemOf(draft);
    if (wrong) return setProblem(wrong);
    setProblem("");
    setSaving(true);
    try {
      const body = ruleOf(draft, rule ?? { ...kept, name: nameOf(draft), agent });
      // A rule's switch acts as it is pressed, so saving keeps what it says now.
      if (rule) {
        if (rule.paused) body.paused = true;
        else delete body.paused;
      }
      const r = rule
        ? await api.updateAlertRule(rule.name, alertRuleEdit(body))
        : await api.createAlertRule(body);
      onSaved(r, true);
    } catch (err) {
      setProblem(say(err, "The rule could not be saved."));
    } finally {
      setSaving(false);
    }
  };

  const remove = () => {
    if (!rule) return;
    setConfirming(false);
    api
      .deleteAlertRule(rule.name)
      .then(() => onDeleted?.())
      .catch((e) => setProblem(say(e, "The rule could not be deleted.")));
  };

  const text = sentence(showing);
  const tone = on ? "text-aui-fg" : "text-aui-muted";

  return (
    <li
      ref={root}
      data-rule={rule?.name ?? ""}
      className={`flex flex-col first:rounded-t-aui last:rounded-b-aui ${
        open ? "bg-aui-hover/40" : canWrite ? "transition-colors hover:bg-aui-hover/40" : ""
      }`}
    >
      <div className="flex items-center gap-3 px-4">
        {canWrite && !open ? (
          <button
            ref={head}
            type="button"
            aria-expanded={false}
            onClick={edit}
            className="flex min-h-14 min-w-0 flex-1 items-center rounded-aui py-3 text-left focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-aui-accent"
          >
            <span id={textId} className={`text-aui-sm ${tone}`}>
              {text}
            </span>
          </button>
        ) : (
          <span
            id={textId}
            className={`flex min-h-14 min-w-0 flex-1 items-center py-3 text-aui-sm ${open ? "font-medium text-aui-fg" : tone}`}
          >
            {text}
          </span>
        )}
        <span className={`flex w-16 shrink-0 justify-end ${on || open ? "" : "opacity-60"}`}>
          <SeverityPill severity={showing.severity} />
        </span>
        <input
          type="checkbox"
          className="humagen-switch shrink-0"
          aria-label="On"
          aria-describedby={textId}
          aria-busy={turning !== undefined}
          checked={on}
          disabled={!canWrite || saving}
          onChange={(e) => turn(e.target.checked)}
        />
        {canWrite && (
          // The menu's place is kept on every item, so the switches line up.
          <span className="flex w-9 shrink-0 justify-end">
            {rule && (
              <MoreMenu
                describedBy={textId}
                items={[
                  { label: "Edit", onSelect: edit, disabled: open },
                  { label: "Duplicate", onSelect: () => onDuplicate?.() },
                  { label: "Delete", destructive: true, onSelect: () => setConfirming(true) },
                ]}
              />
            )}
          </span>
        )}
      </div>

      {confirming && (
        <div className="px-4 pb-3">
          <Confirm
            question="Delete this rule? Alerts it raised stay."
            action="Delete"
            onConfirm={remove}
            onKeep={() => setConfirming(false)}
          />
        </div>
      )}
      {!open && problem && (
        <div className="px-4 pb-3">
          <Problem message={problem} />
        </div>
      )}

      {open && (
        <form
          onSubmit={save}
          aria-label={rule ? "Edit rule" : "New rule"}
          className="flex flex-col gap-4 border-aui-border border-t px-4 pt-4 pb-4"
        >
          <fieldset disabled={saving} className="min-w-0">
            <div className="grid min-w-0 grid-cols-1 gap-x-6 gap-y-4 sm:grid-cols-2">
              <Field label="Alert when">
                <Menu
                  label="Alert when"
                  value={draft.kind}
                  options={KINDS.map((k) => ({ value: k.kind, label: k.label }))}
                  onChange={(kind) => setDraft((d) => withKind(d, kind))}
                />
              </Field>
              <Field label="Severity">
                {/* In a block, so the choice is as wide as its levels, not the column. */}
                <div>
                  <Segmented
                    label="Severity"
                    value={draft.severity}
                    options={[
                      { id: "warning", label: "Warning", icon: dot("warn") },
                      { id: "critical", label: "Critical", icon: dot("bad") },
                    ]}
                    onChange={(severity) => set({ severity })}
                  />
                </div>
              </Field>
              {draft.kind === "failure_rate" && (
                <Field label="Failure rate at or above">
                  <Amount
                    label="Failure rate at or above"
                    after="%"
                    value={draft.threshold}
                    onChange={(threshold) => set({ threshold })}
                  />
                </Field>
              )}
              {draft.kind === "eval_below" && (
                <Field label="Pass rate under">
                  <Amount
                    label="Pass rate under"
                    after="%"
                    value={draft.threshold}
                    onChange={(threshold) => set({ threshold })}
                  />
                </Field>
              )}
              {draft.kind === "slow_run" && (
                <Field label="Longer than">
                  <Span
                    label="Longer than"
                    value={draft.threshold}
                    unit={draft.thresholdUnit}
                    units={RUN_UNITS}
                    onValue={(threshold) => set({ threshold })}
                    onUnit={(thresholdUnit) => set({ thresholdUnit })}
                  />
                </Field>
              )}
              {draft.kind === "spend" && (
                <Field label="Spend at or above">
                  <Amount
                    label="Spend at or above"
                    before="$"
                    value={draft.threshold}
                    onChange={(threshold) => set({ threshold })}
                  />
                </Field>
              )}
              {(draft.kind === "failure_rate" || draft.kind === "spend") && (
                <Field label="Over the last">
                  <Span
                    label="Over the last"
                    value={draft.window}
                    unit={draft.windowUnit}
                    units={SPAN_UNITS}
                    onValue={(window) => set({ window })}
                    onUnit={(windowUnit) => set({ windowUnit })}
                  />
                </Field>
              )}
              {draft.kind === "failure_rate" && (
                <Field label="With at least">
                  <Amount
                    label="With at least"
                    after="runs"
                    step="1"
                    value={draft.minRuns}
                    onChange={(minRuns) => set({ minRuns })}
                  />
                </Field>
              )}
              <Field label="Quiet after it fires">
                <Span
                  label="Quiet after it fires"
                  value={draft.cooldown}
                  unit={draft.cooldownUnit}
                  units={SPAN_UNITS}
                  onValue={(cooldown) => set({ cooldown })}
                  onUnit={(cooldownUnit) => set({ cooldownUnit })}
                />
              </Field>
              <Field label="Notify" wide>
                <ApproversField
                  label="Notify"
                  value={draft.notify}
                  emptyRoles="Everyone who can see alerts"
                  disabled={saving}
                  onChange={(notify) => set({ notify })}
                />
              </Field>
            </div>
          </fieldset>
          <Problem message={problem} />
          <div className="flex justify-end gap-2">
            <button
              type="button"
              className={button}
              onClick={() => {
                setProblem("");
                onClose();
              }}
            >
              Cancel
            </button>
            <button type="submit" className={primary} disabled={saving}>
              {saving ? "Saving…" : "Save"}
            </button>
          </div>
        </form>
      )}
    </li>
  );
}

/** A field's name over its control. Not a `label`: some controls hold buttons of their own. */
function Field({ label, wide, children }: { label: string; wide?: boolean; children: ReactNode }) {
  return (
    <div className={`flex min-w-0 flex-col gap-1 ${wide ? "sm:col-span-2" : ""}`}>
      <span className="text-aui-xs font-medium text-aui-muted">{label}</span>
      {children}
    </div>
  );
}

/** A number with its unit beside it: a percentage, an amount, a count. */
function Amount({
  label,
  value,
  before,
  after,
  step = "any",
  onChange,
}: {
  label: string;
  value: string;
  before?: string;
  after?: string;
  step?: string;
  onChange: (next: string) => void;
}) {
  return (
    <span className="flex items-center gap-2">
      {before && <span className="text-aui-sm text-aui-muted">{before}</span>}
      <span className="w-24 shrink-0">
        <input
          aria-label={label}
          className={`${field} tabular-nums`}
          type="number"
          inputMode="decimal"
          min={0}
          step={step}
          value={value}
          onChange={(e) => onChange(e.target.value)}
        />
      </span>
      {after && <span className="text-aui-sm text-aui-muted">{after}</span>}
    </span>
  );
}

/** A time: a number, and its unit with every choice in view. */
function Span({
  label,
  value,
  unit,
  units,
  onValue,
  onUnit,
}: {
  label: string;
  value: string;
  unit: Unit;
  units: Unit[];
  onValue: (next: string) => void;
  onUnit: (next: Unit) => void;
}) {
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-2">
      <span className="w-20 shrink-0">
        <input
          aria-label={label}
          className={`${field} tabular-nums`}
          type="number"
          inputMode="decimal"
          min={0}
          step="any"
          value={value}
          onChange={(e) => onValue(e.target.value)}
        />
      </span>
      <Segmented
        label={`${label}, unit`}
        value={unit}
        options={units.map((u) => ({ id: u, label: UNIT_LABEL[u] }))}
        onChange={onUnit}
      />
    </span>
  );
}
