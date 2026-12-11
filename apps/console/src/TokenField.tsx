import { XIcon } from "@humagen/renderweb";
import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import { coworking } from "./api.ts";

/** Something a token field may hold: what is kept, what a person reads, and a group to list it under. */
export interface Token {
  value: string;
  label: string;
  hint?: string;
  /** The heading it is listed under in the suggestions, such as Roles or People. */
  group?: string;
  mark?: ReactNode;
}

/** The group a typed entry is listed under, last. */
const TYPED = "Typed";

/**
 * Several picks in one field, the way reviewers and labels are picked: each
 * one a chip with ×, and typing in the field finds more, grouped by kind. With
 * `people`, the workspace's people are looked up as the person types, and a
 * person is kept by their sign-in subject; one the directory gives no subject
 * is not offered, so nothing empty is ever kept. With `free`, what is typed
 * may be kept as it is, for a name no list holds (`role:viewer`, `slack:U1`).
 *
 * It is a combobox over a listbox: Up and Down move through the suggestions,
 * Enter picks the one marked, Escape closes the list, and Backspace in an
 * empty field takes the last chip away. The marked suggestion is the input's
 * active descendant, so a screen reader reads it as it moves.
 */
export function TokenField({
  label,
  value,
  options = [],
  people = false,
  free = false,
  placeholder = "Search",
  empty,
  disabled = false,
  onChange,
}: {
  label: string;
  value: string[];
  /** What may be picked without a search: roles, tools, agents. */
  options?: Token[];
  /** Find the workspace's people as the person types. */
  people?: boolean;
  /** What is typed may be kept as it is. */
  free?: boolean;
  placeholder?: string;
  /** What having nothing picked means, said in the field. */
  empty?: string;
  disabled?: boolean;
  onChange: (next: string[]) => void;
}) {
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const found = usePeople(people && open ? query.trim() : "");
  // Who a picked person is, kept once seen, so a chip says a name and not a subject.
  const [names, setNames] = useState<Record<string, string>>({});
  const q = query.trim().toLowerCase();
  const typed = query.trim();
  const all: Token[] = [
    ...options,
    // A person the directory gives no subject cannot be kept, so is not offered.
    ...(found ?? [])
      .filter((p) => !!p.subject)
      .map((p) => ({
        value: p.subject,
        label: p.name || p.handle,
        hint: `@${p.handle}`,
        group: "People",
      })),
  ];
  const matches = all.filter(
    (o, i) =>
      !value.includes(o.value) &&
      all.findIndex((x) => x.value === o.value) === i &&
      (!q || `${o.label} ${o.hint ?? ""} ${o.value}`.toLowerCase().includes(q)),
  );
  // What is typed, kept as it is, last, unless a suggestion or a chip is it already.
  const listed: Token[] =
    free && typed && !value.includes(typed) && !all.some((o) => o.value === typed)
      ? [...matches, { value: typed, label: `Add “${typed}”`, group: TYPED }]
      : matches;
  const groups = [...new Set(listed.map((o) => o.group ?? ""))];
  // In the order they are drawn, group by group, so Up and Down go the way the eye does.
  const suggestions = groups.flatMap((g) => listed.filter((o) => (o.group ?? "") === g));
  const shown = open && !disabled && suggestions.length > 0;
  const at = Math.max(0, Math.min(active, suggestions.length - 1));
  const optionId = (i: number) => `${id}-option-${i}`;

  // The marked suggestion stays in view as it moves.
  useEffect(() => {
    if (shown) document.getElementById(optionId(at))?.scrollIntoView?.({ block: "nearest" });
  });

  const labelOf = (v: string) => options.find((o) => o.value === v)?.label ?? names[v] ?? v;
  const markOf = (v: string) => options.find((o) => o.value === v)?.mark;
  const pick = (o: Token) => {
    onChange([...value, o.value]);
    if (o.group === "People") setNames((n) => ({ ...n, [o.value]: o.label }));
    setQuery("");
    setActive(0);
    input.current?.focus();
  };

  return (
    <div className="relative min-w-0">
      {/* The field: the chips, then where the person types. It is the typing's label, so a press anywhere in it focuses the typing. */}
      <label
        htmlFor={`${id}-input`}
        className={`flex min-h-9 w-full min-w-0 flex-wrap items-center gap-1.5 rounded-aui border border-input bg-aui-bg px-2 py-1 transition-colors focus-within:border-aui-accent ${disabled ? "opacity-60" : "cursor-text"}`}
      >
        {value.map((v) => (
          <span
            key={v}
            className="inline-flex h-7 max-w-full items-center gap-1.5 rounded-aui-sm bg-aui-hover pr-1 pl-2 text-aui-sm text-aui-fg"
          >
            {markOf(v)}
            <span className="truncate">{labelOf(v)}</span>
            {!disabled && (
              <button
                type="button"
                aria-label={`Remove ${labelOf(v)}`}
                className="inline-flex size-5 items-center justify-center rounded-aui-sm text-aui-muted hover:bg-aui-bg hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:size-8"
                onClick={(e) => {
                  e.stopPropagation();
                  onChange(value.filter((x) => x !== v));
                }}
              >
                <XIcon size={12} />
              </button>
            )}
          </span>
        ))}
        {!disabled && (
          <input
            ref={input}
            id={`${id}-input`}
            role="combobox"
            aria-label={label}
            aria-autocomplete="list"
            aria-expanded={shown}
            aria-controls={`${id}-list`}
            aria-activedescendant={shown ? optionId(at) : undefined}
            className="h-7 min-w-24 flex-1 bg-transparent px-1 text-aui-sm text-aui-fg outline-none placeholder:text-aui-muted"
            placeholder={value.length === 0 ? (empty ?? placeholder) : placeholder}
            value={query}
            onFocus={() => {
              setOpen(true);
              setActive(0);
            }}
            onBlur={() => setOpen(false)}
            onChange={(e) => {
              // The first suggestion is marked again as the list changes.
              setQuery(e.target.value);
              setOpen(true);
              setActive(0);
            }}
            onKeyDown={(e) => {
              if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                e.preventDefault();
                if (!shown) {
                  setOpen(true);
                  return;
                }
                const step = e.key === "ArrowDown" ? 1 : -1;
                setActive((at + step + suggestions.length) % suggestions.length);
              } else if (e.key === "Enter" && shown && suggestions[at]) {
                e.preventDefault();
                pick(suggestions[at]);
              } else if (e.key === "Backspace" && !query && value.length > 0) {
                onChange(value.slice(0, -1));
              } else if (e.key === "Escape" && shown) {
                e.preventDefault();
                setOpen(false);
              }
            }}
          />
        )}
        {disabled && value.length === 0 && (
          <span className="px-1 text-aui-sm text-aui-muted">{empty ?? "None"}</span>
        )}
      </label>
      {shown && (
        <ul
          id={`${id}-list`}
          role="listbox"
          aria-label={label}
          className="aui-scroll absolute inset-x-0 top-full z-20 mt-1 flex max-h-64 flex-col overflow-y-auto rounded-aui border border-aui-border bg-aui-bg p-1 shadow-lg"
        >
          {groups.map((g) => (
            <li key={g || "_"} role="presentation" className="flex flex-col">
              {g && g !== TYPED && (
                <span
                  id={`${id}-group-${g}`}
                  className="px-2 pt-1.5 pb-1 text-aui-2xs font-medium text-aui-muted"
                >
                  {g}
                </span>
              )}
              <ul
                role="group"
                aria-labelledby={g && g !== TYPED ? `${id}-group-${g}` : undefined}
                className="flex flex-col"
              >
                {suggestions.map((o, i) =>
                  (o.group ?? "") === g ? (
                    <li
                      key={o.value}
                      id={optionId(i)}
                      role="option"
                      aria-selected={i === at}
                      onMouseDown={(e) => {
                        // Picked while the field keeps its focus, so its blur does not close the list first.
                        e.preventDefault();
                        pick(o);
                      }}
                      onMouseMove={() => i !== at && setActive(i)}
                      className={`flex w-full min-w-0 cursor-default items-center gap-2 rounded-aui-sm px-2 py-1.5 text-left ${i === at ? "bg-aui-hover" : ""}`}
                    >
                      {o.mark}
                      <span className="min-w-0 flex-1 truncate text-aui-sm text-aui-fg">
                        {o.label}
                      </span>
                      {o.hint && (
                        <span className="min-w-0 truncate text-aui-xs text-aui-muted">
                          {o.hint}
                        </span>
                      )}
                    </li>
                  ) : null,
                )}
              </ul>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** The workspace's people whose name or handle holds `q`, read a moment after typing stops. */
function usePeople(q: string) {
  const [found, setFound] = useState<Awaited<ReturnType<typeof coworking.people>> | null>(null);
  useEffect(() => {
    if (!q) {
      setFound(null);
      return;
    }
    let live = true;
    const wait = setTimeout(() => {
      coworking.people(q, 6).then(
        (people) => live && setFound(people),
        () => live && setFound(null),
      );
    }, 150);
    return () => {
      live = false;
      clearTimeout(wait);
    };
  }, [q]);
  return found;
}
