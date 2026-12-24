import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@humagen/renderweb/ui/table";
import { SelectionRow, useFocusAfterSelection, useGlide } from "@humagen/web";
import { type ReactNode, useRef } from "react";
import { follow } from "./cards.tsx";

/** One column: its name, what each row shows in it, and below which width it hides. */
export type Column<T> = {
  name: string;
  cell: (row: T) => ReactNode;
  /**
   * Hidden while the table itself is narrower than this, so a phone, a
   * narrow window or a page beside an open panel keeps what matters:
   * `sm` below 36rem, `md` below 44rem, `lg` below 52rem of the table's width.
   */
  hide?: "sm" | "md" | "lg";
  className?: string;
  headingClassName?: string;
};

// Container queries on the table's own width, not the window's (the wrapper is the container).
const hidden = {
  sm: "hidden @min-[36rem]:table-cell",
  md: "hidden @min-[44rem]:table-cell",
  lg: "hidden @min-[52rem]:table-cell",
};

/** Where every cell after this one hides, it ends the row: round it there, not square. */
const ends = {
  sm: "@max-[36rem]:rounded-r-aui-lg",
  md: "@max-[44rem]:rounded-r-aui-lg",
  lg: "@max-[52rem]:rounded-r-aui-lg",
};
function endOf(later: { hide?: keyof typeof ends }[], control: boolean): string {
  if (control || !later.length || later.some((c) => !c.hide)) return "";
  const bp = (["sm", "md", "lg"] as const).find((b) => later.some((c) => c.hide === b));
  return bp ? ends[bp] : "";
}

/** A soft row's fill at rest, for rows drawn outside a table too, such as Apps. */
export const rowFill = "bg-[color-mix(in_oklab,var(--aui-hover)_55%,transparent)]";

/**
 * Things to compare, as one table built from shadcn's Table: a quiet header,
 * then each thing as a soft rounded row with space between rows. The first
 * column holds the row's link and the whole row opens it; a trailing control,
 * such as the ⋮ menu, stays clickable above that link. Every list of things
 * a person compares and opens uses this: Sessions, Projects, Alerts.
 */
export function DataTable<T>({
  label,
  rows,
  rowKey,
  columns,
  link,
  control,
  controlLabel = "Actions",
  controlHide,
  selection,
}: {
  label: string;
  rows: T[];
  rowKey: (row: T) => string;
  /** The first column is the row's name and holds its link. */
  columns: Column<T>[];
  link: (row: T) => { href: string; onOpen?: () => void; current?: boolean };
  /** A control at the end of each row, above the row's link. */
  control?: (row: T) => ReactNode;
  controlLabel?: string;
  /** Hides the control's column below this width of the table, as a column's `hide` does. */
  controlHide?: Column<T>["hide"];
  selection?: {
    header: ReactNode;
    row: (row: T) => ReactNode;
    selected: (row: T) => boolean;
    /** Choosing several now. A narrow table shows its boxes only then. */
    active: boolean;
    /** The bar for what is picked, a `SelectionBar`; it stands where the headings were. */
    bar: ReactNode;
    /** Starts choosing on a narrow table, which has no boxes to tick at rest. */
    onStart: () => void;
    /** While choosing, pressing a row picks it. */
    pick: (row: T, range: boolean) => void;
  };
}) {
  const [first, ...rest] = columns;
  const table = useRef<HTMLDivElement>(null);
  const body = useGlide<HTMLTableSectionElement>(rows.map(rowKey));
  useFocusAfterSelection(!!selection?.active, () => {
    const all = table.current?.querySelector<HTMLElement>("[data-selection-head] input");
    return all?.offsetParent
      ? all
      : table.current?.querySelector<HTMLElement>("[data-selection-row] button");
  });
  if (!first) return null;
  // A control that hides ends the row only while it shows.
  const solid = !!control && !controlHide;
  const tail = control && controlHide ? [{ hide: controlHide }] : [];
  const controlHidden = control && controlHide ? hidden[controlHide] : "";
  // A narrow table spends less on padding, so its words keep the room.
  const pad = "px-2 @min-[36rem]:px-4";
  const cell = `${rowFill} ${pad} py-3 transition-colors group-hover:bg-aui-hover group-data-[current=true]:bg-aui-hover group-data-[selected=true]:bg-aui-hover first:rounded-l-aui-lg last:rounded-r-aui-lg @max-[36rem]:!rounded-none @max-[36rem]:border-b @max-[36rem]:border-aui-border @max-[36rem]:bg-transparent @max-[36rem]:last:pr-0`;
  // A narrow table is a list flush with the page: a rule between rows, no
  // headings, and boxes only while choosing several (DES-172). A wide one's
  // headings keep their room under the bar, so no row moves (DES-176).
  const box = selection && !selection.active ? "@max-[36rem]:hidden" : "";
  const heading = `@max-[36rem]:hidden ${selection?.active ? "invisible" : ""}`;
  return (
    // The container the columns hide by: the table's own width.
    <div ref={table} data-table-width className="@container w-full min-w-0">
      {selection && (
        <SelectionRow
          active={selection.active}
          bar={selection.bar}
          onStart={selection.onStart}
          // Its words start where the names do.
          className="@max-[36rem]:-mt-4 @min-[36rem]:[&_output]:pl-3.5"
          rest="@min-[36rem]:hidden"
          // As tall as the headings and the space over them.
          over="@min-[36rem]:-mb-[3.125rem] @min-[36rem]:h-[3.125rem] @min-[36rem]:pt-1.5"
        />
      )}
      <Table
        aria-label={label}
        className="border-separate border-spacing-y-1.5 text-aui-sm @max-[36rem]:border-spacing-y-0"
      >
        <TableHeader
          data-selection-head={selection ? "" : undefined}
          className={`[&_tr]:border-0 ${heading}`}
        >
          <TableRow className="border-0 hover:bg-transparent">
            {selection && (
              <TableHead className={`h-11 w-11 px-0 ${box}`}>
                {/* The bar brings its own while it covers this. */}
                {!selection.active && selection.header}
              </TableHead>
            )}
            {columns.map((c) => (
              <TableHead
                key={c.name}
                scope="col"
                className={`h-6 ${pad} font-normal text-aui-2xs text-aui-muted ${c.hide ? hidden[c.hide] : ""} ${c.className ?? ""} ${c.headingClassName ?? ""}`}
              >
                {c.name}
              </TableHead>
            ))}
            {control && (
              <TableHead className={`h-6 w-10 px-2 ${controlHidden}`}>
                <span className="sr-only">{controlLabel}</span>
              </TableHead>
            )}
          </TableRow>
        </TableHeader>
        <TableBody ref={body}>
          {rows.map((row) => {
            const to = link(row);
            return (
              <TableRow
                key={rowKey(row)}
                data-current={to.current ? "true" : undefined}
                data-selected={selection?.selected(row) ? "true" : undefined}
                className="group relative border-0 hover:bg-transparent"
              >
                {selection && (
                  <TableCell className={`${cell} relative z-10 w-11 !p-0 ${box}`}>
                    {selection.row(row)}
                  </TableCell>
                )}
                <TableCell
                  // The name keeps at least this share of the table. The share is the
                  // cell's own minimum, which the table keeps, so the name never runs
                  // under the next column: other columns hide or shorten first.
                  className={`${cell} w-full max-w-0 min-w-[min(10rem,22cqw)] ${endOf([...rest, ...tail], solid)} ${selection?.active ? "" : "@max-[36rem]:pl-0"} ${first.className ?? ""}`}
                >
                  <a
                    href={to.href}
                    onClick={(event) => {
                      if (selection?.active && !event.metaKey && !event.ctrlKey) {
                        event.preventDefault();
                        selection.pick(row, event.shiftKey);
                      } else follow(event, to.onOpen);
                    }}
                    aria-current={to.current ? "true" : undefined}
                    className="block truncate font-medium text-aui-fg outline-none -my-3 py-3 after:absolute after:inset-0 after:rounded-aui-lg focus-visible:after:outline-2 focus-visible:after:outline-aui-accent"
                  >
                    {first.cell(row)}
                  </a>
                </TableCell>
                {rest.map((c, i) => (
                  <TableCell
                    key={c.name}
                    className={`${cell} text-aui-muted text-aui-xs ${c.hide ? hidden[c.hide] : ""} ${endOf([...rest.slice(i + 1), ...tail], solid)} ${c.className ?? ""}`}
                  >
                    {c.cell(row)}
                  </TableCell>
                ))}
                {control && (
                  <TableCell className={`${cell} relative z-10 w-10 !px-2 !py-0 ${controlHidden}`}>
                    {/* No taller than its row, so a row with a menu is as tall as one without. */}
                    <div className="flex items-center justify-end">{control(row)}</div>
                  </TableCell>
                )}
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </div>
  );
}
