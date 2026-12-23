import { defaultCopy } from "@humagen/components";
import { XIcon } from "@humagen/renderweb";
import { cn } from "@humagen/renderweb/lib/utils";
import { Button } from "@humagen/renderweb/ui/button";
import { type ReactNode, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useMedia } from "./useMedia";

/** One thing to do to everything picked. The commonest one or two show; the rest go in `more`. */
export interface SelectionAction {
  label: string;
  icon: ReactNode;
  /** What a screen reader says, when the label alone does not say what it acts on. */
  name?: string;
  disabled?: boolean;
  onSelect: () => void;
}

/**
 * Choosing several, on every list (DES-176): how many are picked, the way
 * out beside that count, then what can be done to them, with ⋮ last. It takes
 * the place of the list's own heading, at the heading's height, so the rows
 * never move under the pointer when a selection starts or ends.
 *
 * With nothing picked it says what to do and offers no action, rather than a
 * row of disabled ones. The box picks everything. A narrow bar draws its
 * actions as icons with their names on hover, and never cuts the count.
 *
 * On a phone it stands along the bottom edge instead, in place of the places
 * (`[data-selection-dock]` in the console's styles), where a thumb reaches
 * it: each action a 44px target with its name under its icon, since touch
 * has no hover to say it. The list's heading stays where it was.
 */
export function SelectionBar({
  label,
  prompt,
  count,
  all = false,
  allLabel = defaultCopy.selection.all,
  busy = false,
  status,
  onAll,
  onClear,
  actions,
  more,
  boxClassName = "w-11",
  className,
}: {
  /** The bar's name for assistive technology, such as "Session selection". */
  label: string;
  /** What it says with nothing picked, such as "Select sessions". */
  prompt: string;
  count: number;
  all?: boolean;
  allLabel?: string;
  busy?: boolean;
  /** Said in place of the count while an action runs. */
  status?: string;
  onAll?: () => void;
  onClear: () => void;
  actions: SelectionAction[];
  /** The ⋮ menu, when there is more to do. */
  more?: ReactNode;
  /** The box's column, where the rows' own boxes are not in one of 44px. */
  boxClassName?: string;
  className?: string;
}) {
  const words = defaultCopy.selection;
  const phone = useMedia("(max-width: 47.99rem)");
  const here = useRef<HTMLSpanElement>(null);
  const [dock, setDock] = useState<HTMLElement | null>(null);
  // The column it was opened in: the page, or the drawer over it. Outside
  // either, the body.
  useLayoutEffect(() => {
    setDock(phone ? (here.current?.closest<HTMLElement>("main, aside") ?? document.body) : null);
  }, [phone]);
  const some = count > 0 && !all;
  const box = useCallback(
    (el: HTMLInputElement | null) => {
      if (el) el.indeterminate = some;
    },
    [some],
  );
  // What started it may have gone with the heading it replaced: focus comes
  // here rather than nowhere, and Escape works from the start.
  const toolbar = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (phone && !dock) return;
    const at = document.activeElement;
    if (!at || at === document.body)
      toolbar.current?.querySelector<HTMLElement>("input, button")?.focus({ preventScroll: true });
  }, [phone, dock]);
  const labels =
    actions.length > 1 ? "@max-[36rem]/selection:hidden" : "@max-[19rem]/selection:hidden";
  const bar = (
    <div
      ref={toolbar}
      role="toolbar"
      aria-label={label}
      aria-busy={busy || undefined}
      data-selection-dock={phone ? "" : undefined}
      onKeyDown={(event) => {
        if (event.key !== "Escape" || event.defaultPrevented || busy) return;
        event.preventDefault();
        event.stopPropagation();
        onClear();
      }}
      className={cn(
        "aui-fade-up flex min-w-0 items-center gap-0.5 text-aui-fg",
        phone
          ? // As far in as the rows' own boxes: the page's gutter, or the drawer's.
            `order-last shrink-0 border-aui-border border-t bg-aui-bg pt-0.5 pb-[calc(0.125rem+env(safe-area-inset-bottom))] ${dock?.matches("aside") ? "px-2" : "px-5"}`
          : cn("@container/selection h-8 pointer-coarse:h-11", className),
      )}
    >
      {onAll && (
        <label
          className={cn(
            "flex min-h-8 shrink-0 cursor-pointer items-center justify-center pointer-coarse:min-h-11",
            phone ? "w-11" : boxClassName,
          )}
        >
          <input
            ref={box}
            type="checkbox"
            aria-label={allLabel}
            checked={all}
            disabled={busy}
            onChange={onAll}
            className="size-4 accent-aui-accent"
          />
        </label>
      )}
      <output className="shrink-0 whitespace-nowrap font-medium text-aui-xs tabular-nums">
        {busy && status ? status : count > 0 ? words.selected(count) : prompt}
      </output>
      <Button
        variant="ghost"
        size="icon-sm"
        className="text-aui-muted hover:text-aui-fg"
        aria-label={words.clear}
        title={words.clear}
        disabled={busy}
        onClick={onClear}
      >
        <XIcon size={14} />
      </Button>
      <span aria-hidden className="min-w-0 flex-1" />
      {count > 0 &&
        actions.map((action) => (
          <Button
            key={action.label}
            variant="ghost"
            size="sm"
            className={
              phone
                ? "h-11 min-w-14 flex-col gap-0.5 px-1.5 font-normal text-aui-2xs has-[>svg]:px-1.5"
                : "px-2 text-aui-xs has-[>svg]:px-2"
            }
            aria-label={action.name ?? action.label}
            title={action.name ?? action.label}
            disabled={busy || action.disabled}
            onClick={action.onSelect}
          >
            {action.icon}
            <span className={phone ? undefined : labels}>{action.label}</span>
          </Button>
        ))}
      {more}
    </div>
  );
  if (!phone) return bar;
  return (
    <>
      <span ref={here} hidden />
      {dock && createPortal(bar, dock)}
    </>
  );
}

/**
 * The line above a list that choosing several takes over. Where the list has a
 * heading row (`wide`, the classes that say so) the bar covers that row, and
 * at rest this draws nothing. Where the list is stacked, it holds Select at
 * rest and the bar while choosing. Either way the rows stay where they were,
 * and the bar stays in view as they scroll.
 */
export function SelectionRow({
  active,
  bar,
  onStart,
  rest,
  over,
  className,
}: {
  active: boolean;
  bar: ReactNode;
  onStart: () => void;
  /** Classes that hide it at rest where the list has a heading row. */
  rest: string;
  /** Classes that lay it over the heading row while choosing. */
  over: string;
  /** Classes for both, such as less space over it. */
  className?: string;
}) {
  return (
    <div
      data-selection-row
      className={cn(
        "flex h-8 min-w-0 items-center pointer-coarse:h-11 [&>[role=toolbar]]:flex-1",
        className,
        active ? cn("sticky top-0 z-20 bg-aui-bg", over) : rest,
      )}
    >
      {active ? (
        bar
      ) : (
        <Button
          variant="ghost"
          size="sm"
          className="-mr-1 ml-auto px-2 text-aui-muted hover:text-aui-fg"
          onClick={onStart}
        >
          {defaultCopy.selection.start}
        </Button>
      )}
    </div>
  );
}

/** When a bar goes with focus in it, focus goes to what it covered, not nowhere. */
export function useFocusAfterSelection(
  active: boolean,
  to: () => HTMLElement | null | undefined,
): void {
  const was = useRef(active);
  const target = useRef(to);
  target.current = to;
  useEffect(() => {
    if (was.current && !active && (document.activeElement ?? document.body) === document.body)
      target.current()?.focus({ preventScroll: true });
    was.current = active;
  }, [active]);
}

/**
 * What just happened to one or many things, with the way back beside it: the
 * one form of an undo line in a list (DES-176). It stays until it is
 * dismissed or the next action replaces it.
 */
export function UndoNote({
  children,
  onUndo,
  onDismiss,
  busy = false,
  className,
}: {
  children: ReactNode;
  /** Left out when what happened cannot be taken back. */
  onUndo?: () => void;
  onDismiss: () => void;
  busy?: boolean;
  className?: string;
}) {
  const words = defaultCopy.selection;
  return (
    <div
      data-undo-note
      className={cn(
        "flex min-h-9 min-w-0 items-center gap-1 rounded-aui bg-aui-hover py-0.5 pr-1 pl-2.5 text-aui-muted text-aui-xs",
        className,
      )}
    >
      <output className="min-w-0 flex-1">{children}</output>
      {onUndo && (
        <Button
          variant="ghost"
          size="sm"
          className="px-2 text-aui-fg text-aui-xs"
          disabled={busy}
          onClick={onUndo}
        >
          {words.undo}
        </Button>
      )}
      <Button
        variant="ghost"
        size="icon-sm"
        className="text-aui-muted hover:text-aui-fg"
        aria-label={words.dismiss}
        title={words.dismiss}
        onClick={onDismiss}
      >
        <XIcon size={14} />
      </Button>
    </div>
  );
}
