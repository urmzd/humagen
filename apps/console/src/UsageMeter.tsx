import { BanIcon, ShieldIcon } from "@humagen/renderweb";
import { type CSSProperties, useEffect, useId, useRef, useState } from "react";
import { dollars } from "./format.ts";
import { Menu, type Option } from "./ui.tsx";

/*
 * Spending against a limit: the meter, the limit field and the policy badge.
 * Only pages draw them (Billing, Limits, a session's usage, Storage), so they
 * live apart from ui.tsx, which the shell loads with Home.
 */

export type Period = "day" | "month";
export type UsageState = "none" | "under" | "warning" | "over";

/** Where spending stands against a limit. Warning starts at `warnAt`, a share of the limit. */
export function usageOf(spent: number, limit: number | null | undefined, warnAt = 0.8): UsageState {
  if (!limit || limit <= 0) return "none";
  return spent > limit ? "over" : spent >= limit * warnAt ? "warning" : "under";
}

const usageWord: Record<UsageState, string> = {
  none: "No limit",
  under: "Under limit",
  warning: "Near limit",
  over: "Over limit",
};

/** A formatter for a meter that counts things: `counted("runs")(12)` is "12 runs". */
export function counted(unit: string): (amount: number) => string {
  return (amount) => `${amount.toLocaleString()} ${unit}`;
}

/**
 * Use against a limit. The state is always written out, and going over is
 * drawn past the limit line, so nothing depends on color. Amounts are
 * micro-USD unless `format` says otherwise. Presentational: it fetches nothing.
 */
export function UsageMeter({
  label,
  spent,
  limit,
  warnAt = 0.8,
  projected,
  period,
  size = "row",
  labelled = false,
  format: show = dollars,
  testId = "usage-meter",
}: {
  /** What is being measured, such as a project's name. Read out, and shown at the header size. */
  label: string;
  spent: number;
  /** Leave out, or pass null or 0, when nothing caps the spending. */
  limit?: number | null;
  /** The share of the limit where the warning starts. */
  warnAt?: number;
  /** What the period is expected to end at, drawn as a lighter extension. */
  projected?: number;
  period?: Period;
  /** `row` fits a table cell. `header` leads a page. `mini` is the track alone, to sit inside another control. */
  size?: "row" | "header" | "mini";
  /** Show the label above a row-size meter. The header size always shows it. */
  labelled?: boolean;
  /** How an amount is written. Dollars from micro-USD unless given. Use `counted("runs")` for a plain count. */
  format?: (amount: number) => string;
  testId?: string;
}) {
  const state = usageOf(spent, limit, warnAt);
  const cap = limit && limit > 0 ? limit : 0;
  const ahead = projected !== undefined && projected > spent ? projected : 0;
  const scale = Math.max(cap, spent, ahead, 1);
  const pct = (v: number) => `${Math.min((100 * v) / scale, 100)}%`;
  const share = cap ? Math.round((100 * spent) / cap) : null;
  // Exactly at the limit is still the warning state, but "near" would be wrong.
  const word = cap > 0 && spent === cap ? "At limit" : usageWord[state];
  const each = period ? ` a ${period}` : "";
  const text = cap
    ? `${show(spent)} of ${show(cap)}${each}, ${share}%. ${state === "over" ? `Over limit by ${show(spent - cap)}` : word}.${
        ahead ? ` Heading for ${show(ahead)}.` : ""
      }`
    : `${show(spent)} used. No limit.`;
  const note =
    state === "over"
      ? `Over by ${show(spent - cap)}`
      : ahead && cap && ahead > cap
        ? `Heading for ${show(ahead)}`
        : word;
  const header = size === "header";

  if (size === "mini") {
    return (
      <span
        data-testid={testId}
        data-usage={state}
        role="meter"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={cap || Math.max(spent, 1)}
        aria-valuenow={Math.min(spent, cap || spent)}
        aria-valuetext={text}
        title={text}
        className="humagen-meter-track inline-block w-10 shrink-0"
        style={{ "--humagen-meter-h": "4px" } as CSSProperties}
      >
        {cap > 0 && <span className="humagen-meter-fill" style={{ width: pct(spent) }} />}
      </span>
    );
  }

  return (
    <div
      data-testid={testId}
      data-usage={state}
      className={`flex min-w-0 flex-col ${header ? "gap-2" : "gap-1"}`}
    >
      {header && (
        <div className="flex flex-wrap items-baseline justify-between gap-x-4">
          <span className="text-aui-xs text-aui-muted">{label}</span>
          <span className="text-aui-xs text-aui-muted">
            {cap ? `of ${show(cap)}${each}` : "No limit"}
          </span>
        </div>
      )}
      {!header && labelled && <span className="truncate text-aui-xs text-aui-muted">{label}</span>}
      <div className="flex items-baseline justify-between gap-3">
        <span
          className={`humagen-display min-w-0 truncate font-semibold text-aui-fg ${header ? "text-[1.75rem] leading-9" : "text-aui-sm"}`}
        >
          {show(spent)}
          {!header && cap > 0 && (
            <span className="font-normal text-aui-muted"> of {show(cap)}</span>
          )}
        </span>
        <span
          className={`shrink-0 text-aui-xs ${state === "over" || state === "warning" ? "font-medium text-aui-fg" : "text-aui-muted"}`}
        >
          {header && !cap ? "" : note}
        </span>
      </div>
      <div
        role="meter"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={cap || Math.max(spent, 1)}
        aria-valuenow={Math.min(spent, cap || spent)}
        aria-valuetext={text}
        className="humagen-meter-track"
        style={header ? ({ "--humagen-meter-h": "10px" } as CSSProperties) : undefined}
      >
        {ahead > 0 && (
          <span
            data-testid={`${testId}-projected`}
            className="humagen-meter-projected"
            style={{ width: pct(ahead) }}
          />
        )}
        {/* With no limit there is nothing to fill toward, so the track stays empty. */}
        {cap > 0 && <span className="humagen-meter-fill" style={{ width: pct(spent) }} />}
        {cap > 0 && warnAt > 0 && warnAt < 1 && (
          <span aria-hidden className="humagen-meter-warn" style={{ left: pct(cap * warnAt) }} />
        )}
        {cap > 0 && scale > cap && (
          <span aria-hidden className="humagen-meter-limit" style={{ left: pct(cap) }} />
        )}
      </div>
    </div>
  );
}

const periods: Option<Period>[] = [
  { value: "month", label: "a month" },
  { value: "day", label: "a day" },
];

/** Dollars typed by a person, as micro-USD. Null when empty, undefined when it is not an amount. */
export function parseDollars(text: string): number | null | undefined {
  const t = text.trim().replace(/^\$/, "").replace(/,/g, "");
  if (t === "") return null;
  if (!/^\d+(\.\d{0,2})?$|^\.\d{1,2}$/.test(t)) return undefined;
  return Math.round(Number(t) * 1_000_000);
}

/**
 * A spending limit: dollars, and the period they cover. The value is micro-USD,
 * or null for no limit of its own. When it is null and `inherits` is given, the
 * field says which limit applies instead.
 */
export function LimitField({
  label,
  value,
  period,
  onChange,
  inherits,
  disabled,
  testId = "limit-field",
}: {
  label: string;
  /** Micro-USD, or null when this scope sets no limit. */
  value: number | null;
  period: Period;
  onChange: (value: number | null, period: Period) => void;
  /** The limit that applies when this one is empty, and where it comes from. */
  inherits?: { scope: string; value: number; period: Period };
  disabled?: boolean;
  testId?: string;
}) {
  const shown = value === null ? "" : (value / 1_000_000).toFixed(2).replace(/\.00$/, "");
  const [text, setText] = useState(shown);
  const [bad, setBad] = useState(false);
  const id = useId();

  // Follow the value when it changes from outside, but not while it is being typed.
  const last = useRef(value);
  useEffect(() => {
    if (last.current !== value) {
      last.current = value;
      setText(shown);
      setBad(false);
    }
  }, [value, shown]);

  const type = (next: string) => {
    setText(next);
    const parsed = parseDollars(next);
    setBad(parsed === undefined);
    if (parsed !== undefined) {
      last.current = parsed;
      onChange(parsed, period);
    }
  };

  const hint = bad
    ? "Enter an amount in dollars, such as 250 or 49.50."
    : value !== null
      ? undefined
      : inherits
        ? `Inherits ${dollars(inherits.value)} a ${inherits.period} from ${inherits.scope}.`
        : "No limit.";

  return (
    <div data-testid={testId} data-empty={value === null} className="flex flex-col gap-1">
      <label htmlFor={id} className="text-aui-xs font-medium text-aui-muted">
        {label}
      </label>
      <div className="flex items-center gap-2">
        <div
          className={`flex h-8 min-w-0 flex-1 items-center gap-1 rounded-aui border bg-aui-bg px-2.5 transition-colors focus-within:border-aui-accent focus-within:ring-2 focus-within:ring-aui-ring ${
            bad ? "border-aui-bad" : "border-aui-border"
          } ${disabled ? "opacity-50" : ""}`}
        >
          <span aria-hidden className="text-aui-sm text-aui-muted">
            $
          </span>
          <input
            id={id}
            inputMode="decimal"
            autoComplete="off"
            disabled={disabled}
            value={text}
            placeholder={
              inherits ? (inherits.value / 1_000_000).toFixed(2).replace(/\.00$/, "") : "No limit"
            }
            aria-invalid={bad}
            aria-describedby={hint ? `${id}-hint` : undefined}
            onChange={(e) => type(e.target.value)}
            className="min-w-0 flex-1 self-stretch bg-transparent text-aui-sm tabular-nums text-aui-fg outline-none placeholder:text-aui-muted disabled:cursor-not-allowed"
          />
        </div>
        <Menu
          label={`${label} period`}
          className="w-28 shrink-0"
          value={period}
          options={periods}
          disabled={disabled}
          onChange={(p) => onChange(value, p)}
        />
      </div>
      {hint && (
        <span
          id={`${id}-hint`}
          role={bad ? "alert" : undefined}
          className="text-aui-2xs text-aui-muted"
        >
          {hint}
        </span>
      )}
    </div>
  );
}

export type PolicyAction = "block" | "approve";

const actionWord: Record<PolicyAction, string> = {
  block: "Blocks at the limit",
  approve: "Asks for approval",
};

/** What a policy covers and what it does when its limit is reached. */
export function PolicyBadge({
  scope,
  name,
  action,
  testId = "policy-badge",
}: {
  /** The kind of thing the policy covers, such as Workspace, Project or Agent. */
  scope: string;
  /** Which one, when the scope has many. */
  name?: string;
  action: PolicyAction;
  testId?: string;
}) {
  const Icon = action === "block" ? BanIcon : ShieldIcon;
  return (
    <span
      data-testid={testId}
      data-action={action}
      className="inline-flex h-6 max-w-full items-center gap-1.5 rounded-full border border-[var(--humagen-stroke)] pr-2.5 pl-2 text-aui-xs text-aui-muted"
    >
      <Icon size={12} />
      <span className="truncate">
        <span className="text-aui-fg">{name ? `${scope} ${name}` : scope}</span>,{" "}
        {actionWord[action].toLowerCase()}
      </span>
    </span>
  );
}
