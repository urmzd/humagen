import { type ReactNode, useState } from "react";
import { type AlertRule, ApiError, alertRuleEdit, api } from "./api.ts";
import { boxedRow, boxedRows, button, Problem, Section } from "./ui.tsx";

type Severity = AlertRule["severity"];

/**
 * A condition this page offers for every agent: its rule's name, the sentence
 * it reads as with its numbers editable in place, and the rule it makes.
 */
interface Condition {
  id: string;
  kind: AlertRule["kind"];
  severity: Severity;
  /** The numbers a person may change, with the values a new rule starts at. */
  fields: {
    key: "threshold" | "window_minutes" | "min_runs";
    start: number;
    min: number;
    max: number;
  }[];
  /** The sentence, with each field drawn where `field(key)` puts it. */
  sentence: (field: (key: Condition["fields"][number]["key"]) => ReactNode) => ReactNode;
}

const CONDITIONS: Condition[] = [
  {
    id: "fails",
    kind: "run_failed",
    severity: "critical",
    fields: [],
    sentence: () => <>A run fails</>,
  },
  {
    id: "failure-rate",
    kind: "failure_rate",
    severity: "critical",
    fields: [
      { key: "threshold", start: 50, min: 1, max: 100 },
      { key: "window_minutes", start: 15, min: 1, max: 43_200 },
      { key: "min_runs", start: 5, min: 1, max: 10_000 },
    ],
    sentence: (f) => (
      <>
        More than {f("threshold")}% of runs fail over {f("window_minutes")} minutes, once at least{" "}
        {f("min_runs")} have run
      </>
    ),
  },
  {
    id: "slow",
    kind: "slow_run",
    severity: "warning",
    fields: [{ key: "threshold", start: 60, min: 1, max: 86_400 }],
    sentence: (f) => <>A run takes longer than {f("threshold")} seconds</>,
  },
  {
    id: "quality",
    kind: "eval_below",
    severity: "warning",
    fields: [{ key: "threshold", start: 80, min: 1, max: 100 }],
    sentence: (f) => <>An eval passes under {f("threshold")}%</>,
  },
];

/** A rule's value for a field, in the unit the sentence shows. */
function valueOf(rule: AlertRule | undefined, key: Condition["fields"][number]["key"]) {
  if (!rule) return undefined;
  if (key === "window_minutes")
    return rule.window_seconds ? Math.round(rule.window_seconds / 60) : undefined;
  return rule[key];
}

/** The rule a condition makes for an agent, from the numbers shown. */
function ruleOf(
  agent: string,
  c: Condition,
  values: Record<string, number>,
  severity: Severity,
): AlertRule {
  const rule: AlertRule = { name: `${agent}-${c.id}`, kind: c.kind, agent, severity };
  for (const f of c.fields) {
    const v = values[f.key] ?? f.start;
    if (f.key === "window_minutes") rule.window_seconds = v * 60;
    else rule[f.key] = v;
  }
  return rule;
}

/**
 * The rules that watch one agent, read like a monitoring tool's: each
 * condition a row with a switch, its numbers and its severity changed where
 * they stand. Turning one off pauses its rule, so its alerts stay on record;
 * turning it on again resumes it. Rules made elsewhere for this agent follow,
 * each with its own switch.
 */
export function AgentAlertRules({
  name,
  rules,
  canWrite,
  onChanged,
  onOpenAlerts,
}: {
  name: string;
  /** The rules that name this agent. */
  rules: AlertRule[];
  canWrite: boolean;
  onChanged: () => void;
  onOpenAlerts?: () => void;
}) {
  const [problem, setProblem] = useState("");
  const failed = (what: string) => (e: unknown) =>
    setProblem(e instanceof ApiError ? e.message : what);
  const offered = new Set(CONDITIONS.map((c) => `${name}-${c.id}`));
  const others = rules.filter((r) => !offered.has(r.name));

  const setOn = (c: Condition, rule: AlertRule | undefined, on: boolean, next: AlertRule) => {
    setProblem("");
    const done = rule
      ? api.setAlertRulePaused(rule, !on)
      : on
        ? api.createAlertRule(next)
        : Promise.resolve();
    done.then(onChanged).catch(failed(`The rule “${c.id}” could not be changed.`));
  };
  const update = (rule: AlertRule, next: AlertRule) => {
    setProblem("");
    api
      .updateAlertRule(rule.name, {
        ...alertRuleEdit(rule),
        ...alertRuleEdit(next),
        paused: rule.paused,
      })
      .then(onChanged)
      .catch(failed("The rule could not be saved."));
  };

  return (
    <div className="flex flex-col gap-8">
      <Problem message={problem} />
      <Section
        title="Alert me when"
        hint="An alert lands in the inbox and stays until someone acknowledges it."
      >
        <ul className={boxedRows}>
          {CONDITIONS.map((c) => (
            <ConditionRow
              key={c.id}
              condition={c}
              rule={rules.find((r) => r.name === `${name}-${c.id}`)}
              agent={name}
              canWrite={canWrite}
              onSetOn={(rule, on, next) => setOn(c, rule, on, next)}
              onUpdate={update}
            />
          ))}
        </ul>
      </Section>
      {(others.length > 0 || onOpenAlerts) && (
        <Section
          title="Other rules"
          actions={
            onOpenAlerts && canWrite ? (
              <button type="button" className={button} onClick={onOpenAlerts}>
                New Rule
              </button>
            ) : undefined
          }
        >
          {others.length > 0 && (
            <ul className={boxedRows}>
              {others.map((r) => (
                <li key={r.name} className={boxedRow}>
                  <span className="flex min-w-0 flex-1 flex-col">
                    <span className="truncate text-aui-sm text-aui-fg">
                      {r.description || r.name}
                    </span>
                    <span className="text-aui-xs text-aui-muted">
                      {r.kind.replaceAll("_", " ")}
                    </span>
                  </span>
                  <SeverityText severity={r.severity} />
                  <input
                    type="checkbox"
                    className="humagen-switch"
                    aria-label={`${r.name} on`}
                    checked={!r.paused}
                    disabled={!canWrite}
                    onChange={(e) =>
                      api
                        .setAlertRulePaused(r, !e.target.checked)
                        .then(onChanged)
                        .catch(failed("The rule could not be changed."))
                    }
                  />
                </li>
              ))}
            </ul>
          )}
        </Section>
      )}
    </div>
  );
}

/** One condition: its switch, its sentence with numbers to change, and its severity. */
function ConditionRow({
  condition: c,
  rule,
  agent,
  canWrite,
  onSetOn,
  onUpdate,
}: {
  condition: Condition;
  rule?: AlertRule;
  agent: string;
  canWrite: boolean;
  onSetOn: (rule: AlertRule | undefined, on: boolean, next: AlertRule) => void;
  onUpdate: (rule: AlertRule, next: AlertRule) => void;
}) {
  const on = !!rule && !rule.paused;
  const [values, setValues] = useState<Record<string, number>>(() =>
    Object.fromEntries(c.fields.map((f) => [f.key, valueOf(rule, f.key) ?? f.start])),
  );
  const [severity, setSeverity] = useState<Severity>(rule?.severity ?? c.severity);
  const next = (patch: { values?: Record<string, number>; severity?: Severity } = {}) =>
    ruleOf(agent, c, patch.values ?? values, patch.severity ?? severity);
  const field = (key: Condition["fields"][number]["key"]) => {
    const f = c.fields.find((x) => x.key === key);
    if (!f) return null;
    return (
      <input
        type="number"
        aria-label={key.replace("_", " ")}
        className="mx-0.5 inline-block h-7 w-16 rounded-aui-sm border border-aui-border bg-aui-bg px-1.5 text-center text-aui-sm tabular-nums text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent disabled:opacity-60"
        min={f.min}
        max={f.max}
        value={values[key] ?? f.start}
        disabled={!canWrite}
        onChange={(e) => setValues((v) => ({ ...v, [key]: Number(e.target.value) }))}
        onBlur={() => {
          if (rule && valueOf(rule, key) !== values[key]) onUpdate(rule, next());
        }}
      />
    );
  };
  return (
    <li className={boxedRow}>
      <input
        type="checkbox"
        className="humagen-switch"
        aria-label={`${c.id} on`}
        checked={on}
        disabled={!canWrite}
        onChange={(e) => onSetOn(rule, e.target.checked, next())}
      />
      <span
        className={`min-w-0 flex-1 text-aui-sm leading-8 ${on ? "text-aui-fg" : "text-aui-muted"}`}
      >
        {c.sentence(field)}
      </span>
      <select
        aria-label="Severity"
        className="h-8 rounded-aui border border-aui-border bg-aui-bg px-2.5 text-aui-sm text-aui-fg disabled:opacity-60"
        value={severity}
        disabled={!canWrite}
        onChange={(e) => {
          const s = e.target.value as Severity;
          setSeverity(s);
          if (rule) onUpdate(rule, next({ severity: s }));
        }}
      >
        <option value="warning">Warning</option>
        <option value="critical">Critical</option>
      </select>
    </li>
  );
}

function SeverityText({ severity }: { severity: Severity }) {
  return (
    <span className="text-aui-xs text-aui-muted">
      {severity === "critical" ? "Critical" : "Warning"}
    </span>
  );
}
