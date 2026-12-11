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

/**
 * Several picks in one field, the way reviewers and labels are picked: each
 * one a chip with ×, and typing in the field finds more, grouped by kind. With
 * `people`, the workspace's people are looked up as the person types, and a
 * person is kept by their sign-in subject. Backspace in an empty field takes
 * the last chip away; Enter picks the first suggestion.
 */
export function TokenField({
  label,
  value,
  options = [],
  people = false,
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
  const found = usePeople(people && open ? query.trim() : "");
  // Who a picked person is, kept once seen, so a chip says a name and not a subject.
  const [names, setNames] = useState<Record<string, string>>({});
  const q = query.trim().toLowerCase();
  const all: Token[] = [
    ...options,
    ...(found ?? []).map((p) => ({
      value: p.subject,
      label: p.name || p.handle,
      hint: `@${p.handle}`,
      group: "People",
    })),
  ];
  const suggestions = all.filter(
    (o, i) =>
      !value.includes(o.value) &&
      all.findIndex((x) => x.value === o.value) === i &&
      (!q || `${o.label} ${o.hint ?? ""}`.toLowerCase().includes(q)),
  );
  const labelOf = (v: string) => options.find((o) => o.value === v)?.label ?? names[v] ?? v;
  const markOf = (v: string) => options.find((o) => o.value === v)?.mark;
  const pick = (o: Token) => {
    onChange([...value, o.value]);
    if (o.group === "People") setNames((n) => ({ ...n, [o.value]: o.label }));
    setQuery("");
    input.current?.focus();
  };
  const groups = [...new Set(suggestions.map((o) => o.group ?? ""))];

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
            aria-expanded={open && suggestions.length > 0}
            aria-controls={`${id}-list`}
            className="h-7 min-w-24 flex-1 bg-transparent px-1 text-aui-sm text-aui-fg outline-none placeholder:text-aui-muted"
            placeholder={value.length === 0 ? (empty ?? placeholder) : placeholder}
            value={query}
            onFocus={() => setOpen(true)}
            onBlur={() => setTimeout(() => setOpen(false), 120)}
            onChange={(e) => {
              setQuery(e.target.value);
              setOpen(true);
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter" && suggestions[0]) {
                e.preventDefault();
                pick(suggestions[0]);
              } else if (e.key === "Backspace" && !query && value.length > 0) {
                onChange(value.slice(0, -1));
              } else if (e.key === "Escape") {
                setOpen(false);
              }
            }}
          />
        )}
        {disabled && value.length === 0 && (
          <span className="px-1 text-aui-sm text-aui-muted">{empty ?? "None"}</span>
        )}
      </label>
      {open && !disabled && suggestions.length > 0 && (
        <ul
          id={`${id}-list`}
          aria-label={label}
          className="aui-scroll absolute inset-x-0 top-full z-20 mt-1 flex max-h-64 flex-col overflow-y-auto rounded-aui border border-aui-border bg-aui-bg p-1 shadow-lg"
        >
          {groups.map((g) => (
            <li key={g || "_"} className="flex flex-col">
              {g && (
                <span className="px-2 pt-1.5 pb-1 text-aui-2xs font-medium text-aui-muted">
                  {g}
                </span>
              )}
              <ul className="flex flex-col">
                {suggestions
                  .filter((o) => (o.group ?? "") === g)
                  .map((o) => (
                    <li key={o.value}>
                      <button
                        type="button"
                        // Picked before the field's blur closes the list.
                        onMouseDown={(e) => {
                          e.preventDefault();
                          pick(o);
                        }}
                        className="flex w-full min-w-0 items-center gap-2 rounded-aui-sm px-2 py-1.5 text-left hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent"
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
                      </button>
                    </li>
                  ))}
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
