import type { ReactNode } from "react";
import { Pill, type Tone } from "./cards.tsx";
import { rowFill } from "./DataTable.tsx";
import { button, MoreMenu, type PageAction, primary } from "./ui.tsx";

/**
 * A store is a list of things a workspace or a person can add: Plugins, the
 * Agent Store. Every store is drawn with these two, so a thing to add looks
 * and works the same wherever it is from (DES-197).
 */
export function StoreList({ label, children }: { label: string; children: ReactNode }) {
  return (
    <ul aria-label={label} className="grid min-w-0 grid-cols-1 gap-x-8 gap-y-1.5 @3xl:grid-cols-2">
      {children}
    </ul>
  );
}

/**
 * One thing a store has: its mark, its name, a line or two on it, and at the
 * row's end where it stands and one verb. Before it is yours the verb adds it (Add,
 * Connect); once it is, a word says so and ⋮ holds the rest. The whole row
 * opens its details, which hold what the row leaves out.
 */
export function StoreRow({
  id,
  name,
  mark,
  note,
  facts,
  status,
  add,
  menu = [],
  current = false,
  onOpen,
  children,
}: {
  /** What a test or a link finds the row by. */
  id?: string;
  name: string;
  mark: ReactNode;
  /** What it is, cut after two lines: its details say it in full. */
  note?: ReactNode;
  /** What to know before adding it, such as a connection it needs. */
  facts?: ReactNode;
  status?: { text: string; tone: Tone };
  /** The verb that makes it yours. */
  add?: { label: string; onAdd: () => void; disabled?: boolean; primary?: boolean; name?: string };
  /** What else can be done with it, under ⋮. Remove goes last. */
  menu?: PageAction[];
  /** Its details are open: the row stays lit. */
  current?: boolean;
  onOpen: () => void;
  /** Under the row's line, such as a question before it is removed. */
  children?: ReactNode;
}) {
  return (
    <li
      aria-label={name}
      data-store-item={id}
      // A row whose menu is open rises over the rows after it, so the menu is not drawn
      // under the next row and its items take the click.
      // A soft rounded row, as DataTable draws one; the row whose details are open stays lit.
      data-current={current || undefined}
      className={`group/row relative isolate flex min-h-16 min-w-0 flex-col justify-center gap-3 rounded-aui-lg px-3 py-3 transition-colors hover:bg-aui-hover data-current:bg-aui-hover has-[[aria-expanded=true]]:z-20 motion-reduce:transition-none ${rowFill}`}
    >
      {/* In a narrow column the status and the action drop under the name rather than squeeze it out. */}
      <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
        <span className="flex size-9 shrink-0 items-center justify-center rounded-aui-lg border border-aui-border bg-aui-surface">
          {mark}
        </span>
        {/*
          The whole row opens its details, so its other controls sit above it. The
          button holds the name and the note, so it is itself as wide as its column
          and as tall as a finger needs.
        */}
        <button
          type="button"
          aria-label={name}
          onClick={onOpen}
          className="flex min-h-6 min-w-28 flex-1 flex-col justify-center text-left outline-none after:absolute after:inset-0 after:rounded-aui-lg focus-visible:after:outline-2 focus-visible:after:outline-aui-accent pointer-coarse:min-h-11"
        >
          <span className="w-full min-w-0 truncate font-medium text-aui-sm text-aui-fg">
            {name}
          </span>
          {note && (
            <span className="line-clamp-2 w-full min-w-0 text-aui-muted text-aui-xs">{note}</span>
          )}
          {facts && (
            <span className="line-clamp-2 w-full min-w-0 text-aui-muted text-aui-xs">{facts}</span>
          )}
        </button>
        {/*
          A row's status and controls wrap as one, to the row's end, so its menu never
          drops alone under the mark. The group takes no clicks: its gaps still open the row.
        */}
        <span className="pointer-events-none relative z-10 ml-auto flex max-w-full shrink-0 flex-wrap items-center justify-end gap-x-2 gap-y-1 *:pointer-events-auto">
          {status && <Pill tone={status.tone}>{status.text}</Pill>}
          {add && (
            <button
              type="button"
              className={add.primary ? primary : button}
              disabled={add.disabled}
              aria-label={add.name}
              onClick={add.onAdd}
            >
              {add.label}
            </button>
          )}
          {menu.length > 0 && <MoreMenu items={menu} label={`More for ${name}`} />}
        </span>
      </div>
      {children && <div className="relative z-10 min-w-0">{children}</div>}
    </li>
  );
}
