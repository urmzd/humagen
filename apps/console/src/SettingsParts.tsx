import type { ReactNode } from "react";
import { settingHint, settingName } from "./SettingsFormRow.tsx";
import { boxedRow, boxedRows, Section } from "./ui.tsx";

/**
 * The parts every settings page is built from, so each reads the same way
 * (owner, 2026-12-10), in the type `SettingsFormRow` names settings with: a
 * group is a title, an optional one-line hint and its
 * rows in one box; a row is what it is at the left and its control at the
 * right, or a field across the box when the field needs the width.
 */

/** A titled group of settings: its rows in one box, under the title. */
export function SettingsGroup({
  title,
  hint,
  count,
  actions,
  list = false,
  children,
}: {
  title: ReactNode;
  hint?: ReactNode;
  count?: number;
  actions?: ReactNode;
  /** Its rows are list items (`li`): the box is the list. */
  list?: boolean;
  children: ReactNode;
}) {
  return (
    <Section title={title} hint={hint} count={count} actions={actions}>
      {list ? (
        <ul className={boxedRows}>{children}</ul>
      ) : (
        <div className={boxedRows}>{children}</div>
      )}
    </Section>
  );
}

/**
 * One setting: its label and a hint at the left, its control at the right
 * (DES-165). `wide` puts the control under the label across the row, for a
 * field that needs the width (a description, a list); `field` gives a select
 * or a short text field a column of its own at the right, under the label on
 * a phone. With `id`, the label names the control that has that id and the
 * hint describes it as `<id>-hint`, so the control needs no aria-label of its
 * own. This replaces `SettingsFormRow`.
 */
export function SettingRow({
  id,
  label,
  hint,
  icon,
  control,
  wide = false,
  field = false,
  muted = false,
}: {
  /** The control's id: the label is then a `<label for>`, and the hint is `<id>-hint`. */
  id?: string;
  label: ReactNode;
  hint?: ReactNode;
  /** A small icon before the label. */
  icon?: ReactNode;
  control?: ReactNode;
  wide?: boolean;
  /** A field (a select, a short input) in a column of its own at the right. */
  field?: boolean;
  /** Its label in the quieter color, for a setting that is off. */
  muted?: boolean;
}) {
  const name = muted ? `${settingName} text-aui-muted` : settingName;
  return (
    <div
      className={`${boxedRow} ${wide ? "flex-col items-stretch" : field ? "max-sm:flex-col max-sm:items-stretch" : ""}`}
    >
      <span className="flex min-w-0 flex-1 items-start gap-3">
        {icon && <span className="mt-0.5 shrink-0 text-aui-muted">{icon}</span>}
        <span className="flex min-w-0 flex-1 flex-col">
          {id ? (
            <label htmlFor={id} className={name}>
              {label}
            </label>
          ) : (
            <span className={name}>{label}</span>
          )}
          {hint && (
            <span id={id ? `${id}-hint` : undefined} className={settingHint}>
              {hint}
            </span>
          )}
        </span>
      </span>
      {control && (
        <span
          className={
            wide
              ? "min-w-0"
              : field
                ? "w-full min-w-0 sm:w-[min(48%,22rem)] sm:shrink-0"
                : "flex shrink-0 items-center gap-2"
          }
        >
          {control}
        </span>
      )}
    </div>
  );
}

/**
 * One entry of a history, as a row: a mark on the timeline, its title and
 * tags, who and when at the right, its ⋯, and what it holds folded under it.
 */
export function HistoryRow({
  title,
  tags,
  meta,
  menu,
  current = false,
  children,
}: {
  title: ReactNode;
  tags?: ReactNode;
  meta?: ReactNode;
  menu?: ReactNode;
  /** The entry in use now: a filled mark. */
  current?: boolean;
  /** What opens under it, such as a diff. */
  children?: ReactNode;
}) {
  const head = (
    <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1">
      <span
        aria-hidden
        className={`size-2 shrink-0 rounded-full ${current ? "bg-aui-fg" : "border border-aui-muted"}`}
      />
      <span className="text-aui-sm font-medium text-aui-fg">{title}</span>
      {tags}
    </span>
  );
  return (
    <div className="flex flex-col px-4 py-3">
      <div className="flex min-w-0 items-center gap-3">
        {children ? (
          <details className="group min-w-0 flex-1">
            <summary className="flex cursor-pointer list-none items-center gap-3 rounded-aui focus-visible:outline-2 focus-visible:outline-aui-accent [&::-webkit-details-marker]:hidden">
              {head}
              {meta && (
                <span className="shrink-0 text-aui-xs text-aui-muted tabular-nums">{meta}</span>
              )}
            </summary>
            <div className="pt-3 pl-5">{children}</div>
          </details>
        ) : (
          <>
            {head}
            {meta && (
              <span className="shrink-0 text-aui-xs text-aui-muted tabular-nums">{meta}</span>
            )}
          </>
        )}
        {/* The menu's place is kept on every row, so who and when line up down the history. */}
        <span className="flex w-8 shrink-0 justify-end self-start">{menu}</span>
      </div>
    </div>
  );
}
