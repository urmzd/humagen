import { defaultCopy } from "@humagen/components";
import { ChevronRightIcon, PaperclipIcon, XIcon } from "@humagen/renderweb";
import {
  Fragment,
  type HTMLAttributes,
  type KeyboardEvent,
  type ReactNode,
  type Ref,
  type RefObject,
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { AiNotice } from "./Composer.tsx";
import { DRAWER_BELOW } from "./sidebarState.ts";
import { composerTouchFeedback } from "./ui.tsx";

/*
 * One menu of rows, any of which may open a pane in the menu's place. The
 * composer's + menu and the usage sheet are both this; it knows rows, panes
 * and keys, never what they are about.
 *
 * The keys are one ladder. Up and Down move between the rows: in a pane that
 * is Back, then the pane's first field, then its choices and its rows. Right
 * opens a root row's pane. Left goes back a pane, except in a field or on a
 * radio, where it keeps its own meaning. Escape goes back exactly one step:
 * a pane first, then the menu. Going back puts focus on the row the pane was
 * opened from.
 *
 * Inside a pane, mark each control the arrow keys stop at with
 * `data-pane-item`: "choice" for a choice listed under the pane's field,
 * "action" for any other.
 */

/** What a row opens in the menu's place, under Back and its title. */
export interface PaneMenuPane {
  title?: string;
  /** Finish multi-selection without sending the draft. */
  done?: string;
  body?: ReactNode;
  /** Rows under the body, after a rule. */
  rows?: PaneMenuRow[];
  /** The content takes the keys itself, as a form does: only Escape, Left outside a field and Back stay the menu's. */
  ownKeys?: boolean;
}

export interface PaneMenuRow {
  /** Names the row among its siblings: focus comes back to it by this. */
  id: string;
  label: string;
  icon?: ReactNode;
  /** The current value, in muted text at the right. */
  value?: string;
  /** Whether a chevron ends the row. Left out, a row that opens a pane has one. */
  chevron?: boolean;
  pane?: PaneMenuPane;
  /** A setting that can be changed in the menu without opening a pane. */
  inline?: ReactNode;
  /** What a row without a pane does. */
  onSelect?: () => void;
  /** A line under the row, such as why it cannot change. */
  note?: string;
}

/** One row of a pane menu, and of the choices a pane lists. */
export const paneMenuRow =
  "flex min-h-9 pointer-coarse:min-h-11 w-full min-w-0 items-center gap-2.5 rounded-aui px-2.5 py-2 text-left text-aui-sm text-aui-fg hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent aria-checked:bg-aui-hover disabled:cursor-default disabled:text-aui-muted disabled:hover:bg-transparent";

export function PaneRadioRow<Value extends string>({
  label,
  icon,
  value,
  options,
  onChange,
  busy,
}: {
  label: string;
  icon?: ReactNode;
  value: Value;
  options: readonly { value: Value; label: string; hint?: string; disabled?: boolean }[];
  onChange: (value: Value) => void;
  busy?: boolean;
}) {
  const id = useId();
  return (
    <div
      role="radiogroup"
      aria-label={label}
      aria-busy={busy}
      className="flex min-h-9 flex-wrap items-center justify-between gap-x-2 gap-y-1 px-2.5 py-1"
    >
      <span className="flex min-w-0 items-center gap-2.5 text-aui-sm">
        <span aria-hidden className="shrink-0">
          {icon}
        </span>
        {label}
      </span>
      <div className="flex shrink-0 items-center gap-0.5 rounded-aui border border-aui-border bg-aui-surface p-0.5">
        {options.map((option) => (
          <label key={option.value} title={option.hint} className="relative">
            <input
              data-pane-item="choice"
              type="radio"
              name={id}
              value={option.value}
              checked={option.value === value}
              disabled={option.disabled}
              aria-disabled={busy || undefined}
              onChange={() => {
                if (!busy) onChange(option.value);
              }}
              className="peer sr-only"
            />
            <span className="flex min-h-8 items-center rounded-aui-sm px-2 text-aui-xs text-aui-muted hover:bg-aui-hover peer-checked:bg-aui-hover peer-checked:font-medium peer-checked:text-aui-fg peer-focus-visible:outline-2 peer-focus-visible:outline-aui-ring peer-disabled:opacity-50 pointer-coarse:min-h-11">
              {option.label}
            </span>
          </label>
        ))}
      </div>
    </div>
  );
}

const ITEM = "[data-pane-item]:not(:disabled)";
const SHEET =
  "humagen-glass-pop aui-pop-in rounded-aui-lg text-left outline-none max-sm:fixed max-sm:inset-x-0 max-sm:bottom-0 max-sm:z-(--aui-z-sheet) max-sm:rounded-b-none max-sm:pb-[max(1rem,env(safe-area-inset-bottom))] sm:absolute sm:z-(--aui-z-popover)";
const PANE =
  "min-w-0 motion-safe:animate-aui-pane data-[direction=back]:motion-safe:animate-aui-pane-back";

export function PaneMenu({
  label,
  rows = [],
  children,
  onClose,
  onLeave,
  onKey,
  sheet = false,
  phoneHeading,
  composer = false,
  initialPane,
  anchor,
  className = "",
  ref,
  ...rest
}: {
  /** The menu's name. */
  label: string;
  rows?: PaneMenuRow[];
  /** What the root shows under its rows. */
  children?: ReactNode;
  /** Escape at the root. */
  onClose: () => void;
  /** A key the menu does not take, with the row whose pane is open (null at the root). */
  onKey?: (event: KeyboardEvent<HTMLDivElement>, pane: string | null) => void;
  /**
   * Below the sm breakpoint a sheet along the bottom over a dimmed page;
   * from sm up a panel, placed against its control by `className`. Without
   * it the host places the menu itself.
   */
  sheet?: boolean;
  /** The root heading and close action in a phone composer sheet. */
  phoneHeading?: string;
  composer?: boolean;
  initialPane?: string;
  /** The control that opens a sheet: a press on it is not a press outside. */
  anchor?: RefObject<HTMLElement | null>;
  /** A press outside a sheet: put it away and leave focus where the press put it. */
  onLeave?: () => void;
  ref?: Ref<HTMLDivElement>;
} & Omit<
  HTMLAttributes<HTMLDivElement>,
  "role" | "aria-label" | "tabIndex" | "onKeyDown" | "children"
>) {
  const [path, setPath] = useState<string[]>(() => (initialPane ? [initialPane] : []));
  // The composer animates its outer panel once. Only navigation slides the rows.
  const [direction, setDirection] = useState<"forward" | "back" | undefined>(
    composer || sheet || phoneHeading ? undefined : "forward",
  );
  const panel = useRef<HTMLDivElement | null>(null);
  const backButton = useRef<HTMLButtonElement>(null);
  const returnTo = useRef<string | undefined>(undefined);
  const setPanel = useCallback(
    (node: HTMLDivElement | null) => {
      panel.current = node;
      if (typeof ref === "function") ref(node);
      else if (ref) ref.current = node;
    },
    [ref],
  );

  // The open pane, found in the rows as they are now: a row that is gone takes its pane with it.
  let pane: PaneMenuPane | undefined;
  const at: string[] = [];
  let among = rows;
  for (const id of path) {
    const next = among.find((row) => row.id === id)?.pane;
    if (!next) break;
    pane = next;
    among = next.rows ?? [];
    at.push(id);
  }
  const key = at.join("/");

  // Hold the opening height through filtering and multi-select. The CSS cap
  // still follows the viewport when the keyboard appears.
  useLayoutEffect(() => {
    const menu = panel.current;
    if (!composer || !menu) return;
    if (!key) {
      menu.style.removeProperty("--pane-height");
      return;
    }
    menu.style.setProperty("--pane-height", `${menu.offsetHeight}px`);
  }, [composer, key]);

  const open = (id: string) => {
    if (composer && panel.current) {
      const menu = panel.current;
      menu.style.setProperty("--pane-height", `${menu.offsetHeight}px`);
    }
    setDirection("forward");
    returnTo.current = undefined;
    setPath([...at, id]);
  };
  const back = () => {
    // A menu on the bar leaves the way it steps back, so its rows slide back as it closes.
    if (at.length === 0) {
      if (!composer && !sheet && !phoneHeading) setDirection("back");
      return onClose();
    }
    setDirection("back");
    returnTo.current = at[at.length - 1];
    setPath(at.slice(0, -1));
  };

  useEffect(() => {
    const from = returnTo.current;
    returnTo.current = undefined;
    const menu = panel.current;
    if (!menu) return;
    const row =
      from === undefined
        ? undefined
        : [...menu.querySelectorAll<HTMLElement>("[data-pane-row]")].find(
            (item) => item.dataset.paneRow === from,
          );
    if (row) (row.querySelector<HTMLElement>("input:checked:not(:disabled)") ?? row).focus();
    // A pointer opens the dialog without suggesting a first choice.
    else if (!key && menu.closest("[data-pointer-open]")) menu.focus();
    else if (key === "") (menu.querySelector<HTMLElement>(ITEM) ?? menu).focus();
    else (menu.querySelector<HTMLElement>("input") ?? backButton.current)?.focus();
  }, [key]);

  useEffect(() => {
    if (!sheet) return;
    const down = (event: PointerEvent) => {
      const target = event.target as Node;
      if (!panel.current?.contains(target) && !anchor?.current?.contains(target))
        (onLeave ?? onClose)();
    };
    document.addEventListener("pointerdown", down);
    return () => document.removeEventListener("pointerdown", down);
  }, [sheet, anchor, onLeave, onClose]);

  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.nativeEvent.isComposing || event.defaultPrevented) return;
    const pressed = event.key;
    if (pressed === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      back();
      return;
    }
    const target = event.target as HTMLElement;
    const editing =
      target instanceof HTMLInputElement ||
      target instanceof HTMLTextAreaElement ||
      target.isContentEditable;
    if (pressed === "ArrowLeft" && pane && !editing && target.getAttribute("role") !== "radio") {
      event.preventDefault();
      back();
      return;
    }
    const field = panel.current?.querySelector<HTMLInputElement>('input:not([type="radio"])');
    if (pane?.ownKeys) {
      if (pressed === "ArrowDown" && target === backButton.current) {
        event.preventDefault();
        field?.focus();
      }
      return;
    }
    if (
      pressed === "ArrowRight" &&
      target.dataset.paneRow &&
      target.hasAttribute("aria-haspopup")
    ) {
      event.preventDefault();
      target.click();
      return;
    }
    if (pressed === "ArrowDown" || pressed === "ArrowUp") {
      const items = [...(panel.current?.querySelectorAll<HTMLElement>(ITEM) ?? [])];
      if (items.length === 0) return;
      event.preventDefault();
      const down = pressed === "ArrowDown";
      const choice = items.find((item) => item.dataset.paneItem === "choice");
      if (field && document.activeElement === field)
        (down ? (choice ?? items[0]) : backButton.current)?.focus();
      else if (field && (down ? target === backButton.current : target === choice)) field.focus();
      else {
        const i = items.indexOf(document.activeElement as HTMLElement);
        items[down ? (i + 1) % items.length : (i <= 0 ? items.length : i) - 1]?.focus();
      }
      return;
    }
    onKey?.(event, at[at.length - 1] ?? null);
  };

  // Right opens a root row's pane; a row inside a pane opens on a press or Enter.
  const list = (items: PaneMenuRow[], root: boolean) =>
    items.map((row) => (
      <Fragment key={row.id}>
        {row.inline && !(row.pane && phoneHeading) ? (
          <div data-pane-row={row.id}>{row.inline}</div>
        ) : (
          <button
            type="button"
            data-pane-item="action"
            data-pane-row={row.id}
            aria-haspopup={row.pane && root ? "dialog" : undefined}
            className={paneMenuRow}
            onClick={() => (row.pane ? open(row.id) : row.onSelect?.())}
          >
            {row.icon}
            <span className="min-w-0 flex-1">{row.label}</span>
            {row.value && <span className="truncate text-aui-xs text-aui-muted">{row.value}</span>}
            {(row.chevron ?? !!row.pane) && (
              <ChevronRightIcon size={16} className="text-aui-muted" />
            )}
          </button>
        )}
        {row.note && <p className="px-2.5 pb-2 text-aui-xs text-aui-muted">{row.note}</p>}
      </Fragment>
    ));

  return (
    <>
      {(sheet || phoneHeading) && (
        <div
          aria-hidden
          data-composer-scrim={composer || undefined}
          className={`fixed inset-0 z-(--aui-z-sheet) bg-black/30 ${sheet ? "sm:hidden" : "md:hidden"}`}
        />
      )}
      <div
        {...rest}
        ref={setPanel}
        role="dialog"
        aria-label={label}
        tabIndex={sheet || composer ? -1 : undefined}
        onKeyDown={onKeyDown}
        className={sheet ? `${SHEET} ${className}` : className}
      >
        <div
          key={key}
          data-direction={direction}
          data-pane={key}
          className={direction ? PANE : "min-w-0"}
        >
          {pane ? (
            <>
              <div className="mb-1 flex min-w-0 items-center gap-2 border-b border-aui-border pb-1">
                <button
                  ref={backButton}
                  type="button"
                  data-pane-item="action"
                  className="inline-flex min-h-11 shrink-0 items-center gap-2 rounded-aui px-2.5 py-2 text-aui-xs text-aui-muted hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent"
                  onClick={back}
                >
                  <ChevronRightIcon size={16} className="rotate-180" />
                  {defaultCopy.chat.picker.back}
                </button>
                {pane.title && (
                  <h2 className="min-w-0 truncate text-aui-sm font-medium">{pane.title}</h2>
                )}
                {pane.done && (
                  <button
                    type="button"
                    className="ml-auto min-h-11 rounded-aui px-3 text-aui-xs font-medium text-aui-fg hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent"
                    onClick={onClose}
                  >
                    {pane.done}
                  </button>
                )}
              </div>
              {pane.body}
              {pane.rows && pane.rows.length > 0 && (
                <div className="mt-1 border-t border-aui-border pt-1">{list(pane.rows, false)}</div>
              )}
            </>
          ) : (
            <>
              {phoneHeading && (
                <div className="mb-1 flex min-w-0 items-center justify-between gap-2 border-aui-border border-b px-2.5">
                  <h2 className="min-w-0 text-aui-sm font-medium">{phoneHeading}</h2>
                  <button
                    type="button"
                    {...composerTouchFeedback}
                    className="humagen-composer-close inline-flex size-11 shrink-0 items-center justify-center text-aui-muted transition-colors motion-reduce:transition-none"
                    aria-label={defaultCopy.chat.closeContext}
                    onClick={onClose}
                  >
                    <XIcon size={18} />
                  </button>
                </div>
              )}
              {list(rows, true)}
              {children}
            </>
          )}
        </div>
      </div>
    </>
  );
}

export function attachmentRow(onAttach: () => void): PaneMenuRow {
  return {
    id: "attach",
    label: defaultCopy.chat.attach,
    icon: <PaperclipIcon size={16} className="text-aui-muted" />,
    onSelect: onAttach,
  };
}

/** Place the shared + menu on the side of the message box with more space. */
export function ComposerPaneMenu({
  onLeave,
  onClose,
  ...props
}: Pick<Parameters<typeof PaneMenu>[0], "rows" | "onClose" | "onLeave" | "onKey" | "initialPane">) {
  const panel = useRef<HTMLDivElement>(null);
  const phone = () => window.innerWidth < DRAWER_BELOW;
  const [place, setPlace] = useState(() => ({
    up: false,
    max: 448,
    offset: 0,
    left: 0,
    phone: phone(),
  }));
  useLayoutEffect(() => {
    const bar = panel.current?.closest("form") ?? panel.current?.parentElement;
    if (!bar) return;
    const position = () => {
      const rect = bar.getBoundingClientRect();
      const context = bar.parentElement?.querySelector(
        '[data-composer-context][aria-expanded="true"]',
      );
      const anchor = context?.getBoundingClientRect() ?? rect;
      const bottom = context?.parentElement?.getBoundingClientRect().bottom ?? rect.bottom;
      const menuWidth = panel.current?.offsetWidth ?? 0;
      const above = rect.top - 8;
      const below = window.innerHeight - bottom - 8;
      setPlace({
        up: above > below,
        max: Math.max(0, Math.min(448, Math.max(above, below))),
        offset: bottom - rect.bottom,
        left: Math.max(0, Math.min(anchor.left - rect.left, rect.width - menuWidth)),
        phone: phone(),
      });
    };
    position();
    window.addEventListener("resize", position);
    return () => window.removeEventListener("resize", position);
  }, []);
  return (
    <PaneMenu
      {...props}
      composer
      ref={panel}
      label={defaultCopy.chat.menu}
      onClose={onClose}
      phoneHeading={place.phone ? defaultCopy.chat.menu : undefined}
      onBlur={(event) => {
        const to = event.relatedTarget as HTMLElement | null;
        if (
          to &&
          !event.currentTarget.contains(to) &&
          !to.closest("[data-plus-button], [data-composer-context]")
        )
          (onLeave ?? onClose)();
      }}
      data-layer="menu"
      style={
        place.phone
          ? undefined
          : {
              maxHeight: place.max,
              minHeight: `min(var(--pane-height), ${place.max}px)`,
              left: place.left || undefined,
              top: !place.up && place.offset ? `calc(100% + ${place.offset}px)` : undefined,
            }
      }
      className={`aui-scroll flex w-full min-w-0 flex-col overflow-x-hidden overflow-y-auto overscroll-contain border border-aui-border bg-aui-surface p-1.5 shadow-lg ${place.phone ? "humagen-composer-sheet" : `absolute left-0 z-(--aui-z-popover) max-w-[20rem] rounded-aui humagen-composer-pop ${place.up ? "bottom-full mb-1 origin-bottom-left" : "top-full mt-1 origin-top-left"}`}`}
    >
      {place.phone && <AiNotice compact />}
    </PaneMenu>
  );
}
