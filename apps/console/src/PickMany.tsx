import { defaultCopy } from "@humagen/components";
import { PlusIcon, XIcon } from "@humagen/renderweb";
import { type ReactNode, useState } from "react";
import { button, field, Popover } from "./ui.tsx";

const picker = defaultCopy.picker;

/** One choice offered by PickMany. */
export interface Pickable {
  value: string;
  label: string;
  hint?: string;
  mark?: ReactNode;
  /** The label over the choices like it, for what is true of all of them (DES-199). */
  group?: string;
}

/**
 * A set picked from a list that may be long: what is picked shows as chips, and
 * more are added from a searchable list. It stays usable at five options or five
 * hundred, where a switch per option does not. Options that share a `group` come
 * one after another.
 */
export function PickMany({
  label,
  add = "Add",
  options,
  value,
  disabled,
  empty,
  onChange,
  aside,
}: {
  label: string;
  /** The add button's words. */
  add?: string;
  options: Pickable[];
  value: string[];
  disabled?: boolean;
  /** What to say when nothing is picked. */
  empty?: string;
  onChange: (next: string[]) => void;
  /** What a picked row shows before its ×, such as a choice it has; it wraps under the name when narrow. */
  aside?: (value: string) => ReactNode;
}) {
  const [query, setQuery] = useState("");
  const byValue = new Map(options.map((o) => [o.value, o]));
  const q = query.trim().toLowerCase();
  const rest = options.filter(
    (o) =>
      !value.includes(o.value) && (!q || `${o.label} ${o.hint ?? ""}`.toLowerCase().includes(q)),
  );
  return (
    <div className="flex flex-col gap-2">
      {value.length === 0 ? (
        <p className="text-aui-sm text-aui-muted">{empty ?? "None yet."}</p>
      ) : (
        <ul aria-label={label} className="flex flex-col">
          {value.map((v) => {
            const o = byValue.get(v);
            return (
              <li
                key={v}
                className={`flex items-center gap-3 border-aui-border border-t py-2 first:border-t-0 ${aside ? "flex-wrap gap-y-1.5" : ""}`}
              >
                {o?.mark}
                <span className={`min-w-0 flex-1 ${aside ? "basis-48" : ""}`}>
                  <span className="block truncate text-aui-sm text-aui-fg">{o?.label ?? v}</span>
                  {o?.hint && (
                    <span className="block truncate text-aui-xs text-aui-muted">{o.hint}</span>
                  )}
                  {!o && (
                    <span className="block text-aui-xs text-aui-muted">No longer exists.</span>
                  )}
                </span>
                {aside && <span className="flex items-center gap-2">{aside(v)}</span>}
                {!disabled && (
                  // A quiet × beside each one: a list of picks is not a column of buttons.
                  <button
                    type="button"
                    className="inline-flex size-7 shrink-0 items-center justify-center rounded-aui text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:size-11"
                    aria-label={`Remove ${o?.label ?? v}`}
                    title={`Remove ${o?.label ?? v}`}
                    onClick={() => onChange(value.filter((x) => x !== v))}
                  >
                    <XIcon size={14} />
                  </button>
                )}
              </li>
            );
          })}
        </ul>
      )}
      {!disabled && options.some((o) => !value.includes(o.value)) && (
        <Popover
          label={`${add}: ${label}`}
          className={`${button} self-start`}
          button={
            <>
              <PlusIcon size={14} />
              {add}
            </>
          }
        >
          {(close) => (
            <div className="flex max-h-[min(24rem,60vh)] flex-col gap-1">
              <input
                // biome-ignore lint/a11y/noAutofocus: the list opened because the person asked to pick
                autoFocus
                type="search"
                aria-label={picker.findIn(label)}
                placeholder={picker.find}
                className={`${field} h-8`}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              />
              <ul className="aui-scroll flex flex-col overflow-y-auto">
                {rest.length === 0 && (
                  <li className="px-2.5 py-2 text-aui-xs text-aui-muted">
                    {picker.nothingMatches}
                  </li>
                )}
                {rest.map((o, i) => (
                  <li key={o.value}>
                    {o.group && o.group !== rest[i - 1]?.group && (
                      <p className="px-2.5 pt-2 pb-1 text-aui-xs font-medium text-aui-muted">
                        {o.group}
                      </p>
                    )}
                    <button
                      type="button"
                      onClick={() => {
                        onChange([...value, o.value]);
                        setQuery("");
                        close();
                      }}
                      className="flex w-full items-center gap-2 rounded-aui px-2.5 py-1.5 text-left hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent"
                    >
                      {o.mark}
                      <span className="min-w-0 flex-1">
                        <span className="block truncate text-aui-sm text-aui-fg">{o.label}</span>
                        {o.hint && (
                          <span className="block truncate text-aui-xs text-aui-muted">
                            {o.hint}
                          </span>
                        )}
                      </span>
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </Popover>
      )}
    </div>
  );
}
