import { type Copy, defaultCopy } from "@humagen/components";
import { EllipsisVerticalIcon } from "@humagen/renderweb";
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@humagen/renderweb/ui/dropdown-menu";
import { type KeyboardEvent, type ReactNode, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { messageActionButton } from "./MessageActionRow";
import { useHold } from "./useHold";

/** One thing to do with a message or an agent. */
export interface MoreChoice {
  label: string;
  /** Drawn before the label at 16px, in the muted color. */
  icon?: ReactNode;
  onSelect?: () => void;
  /** Goes to another page instead of doing something here. */
  href?: string;
  disabled?: boolean;
  /** Set apart after a rule, in the failure color: Delete, Discard. */
  destructive?: boolean;
}

/** One reaction a person may give, on or off. */
export interface MoreEmoji {
  emoji: string;
  label: string;
  mine: boolean;
  onSelect: () => void;
}

export interface MoreOffers {
  /** Reactions, in one row at the top. */
  emojis?: MoreEmoji[];
  choices?: MoreChoice[];
  /** Said last, in the muted color: when it was sent, and what it used. */
  foot?: ReactNode;
}

export const offersAnything = ({ emojis, choices, foot }: MoreOffers) =>
  !!(emojis?.length || choices?.length || foot);

/** Left and right move along the reactions, as up and down do the whole menu. */
function alongRow(event: KeyboardEvent<HTMLElement>) {
  const step = event.key === "ArrowRight" ? 1 : event.key === "ArrowLeft" ? -1 : 0;
  if (!step) return;
  const row = [...event.currentTarget.children] as HTMLElement[];
  const next = row[row.indexOf(document.activeElement as HTMLElement) + step];
  if (!next) return;
  event.preventDefault();
  next.focus();
}

function Offers({
  offers: { emojis = [], choices = [], foot },
  first = [],
  copy,
}: {
  offers: MoreOffers;
  /** Put before the choices: what a finger that holds has no button under it for. */
  first?: MoreChoice[];
  copy: Copy;
}) {
  const all = [...first, ...choices];
  const safe = all.filter((c) => !c.destructive);
  const risky = all.filter((c) => c.destructive);
  const choice = (c: MoreChoice) => {
    const inside = (
      <>
        {c.icon && (
          <span
            aria-hidden
            className={`flex w-4 justify-center ${c.destructive ? "" : "text-aui-muted"}`}
          >
            {c.icon}
          </span>
        )}
        {c.label}
      </>
    );
    return (
      <DropdownMenuItem
        key={c.label}
        disabled={c.disabled}
        onSelect={c.onSelect}
        asChild={!!c.href}
        className={c.destructive ? "text-aui-bad focus:text-aui-bad" : undefined}
      >
        {c.href ? <a href={c.href}>{inside}</a> : inside}
      </DropdownMenuItem>
    );
  };
  return (
    <>
      {emojis.length > 0 && (
        // biome-ignore lint/a11y/useSemanticElements: a fieldset is not allowed in a menu
        <div
          role="group"
          aria-label={copy.conversation.react}
          className="flex items-center"
          onKeyDown={alongRow}
        >
          {emojis.map((e) => (
            <DropdownMenuCheckboxItem
              key={e.emoji}
              checked={e.mine}
              onCheckedChange={e.onSelect}
              aria-label={e.label}
              title={e.label}
              className="size-9 justify-center rounded-full text-lg pointer-coarse:size-11 pointer-coarse:text-xl"
            >
              {e.emoji}
            </DropdownMenuCheckboxItem>
          ))}
        </div>
      )}
      {emojis.length > 0 && (all.length > 0 || foot) && <DropdownMenuSeparator />}
      {safe.map(choice)}
      {safe.length > 0 && risky.length > 0 && <DropdownMenuSeparator />}
      {risky.map(choice)}
      {foot && (
        <>
          {all.length > 0 && <DropdownMenuSeparator />}
          <div data-menu-foot="" className="px-2 py-1.5 text-aui-muted text-aui-xs">
            {foot}
          </div>
        </>
      )}
    </>
  );
}

const panel = "max-w-[min(20rem,calc(100vw-1.5rem))]";

/**
 * Everything else that can be done with one thing, behind one vertical ⋮ at
 * the end of its row. On a phone, holding the thing itself opens the same
 * choices where the finger is. The ⋮ stays there too, since nothing on
 * screen says that a hold does anything, and a screen reader cannot hold.
 */
export function MoreMenu({
  offers,
  label,
  holds,
  holdFirst,
  icon,
  align = "start",
  disabled,
  copy = defaultCopy,
}: {
  offers: MoreOffers;
  label?: string;
  /** Drawn in place of the ⋮ where the choices are all of one kind, such as a plus for what can be added. */
  icon?: ReactNode;
  /** `end` for a button at the right edge. */
  align?: "start" | "end";
  disabled?: boolean;
  /** What a finger holds: the nearest element around the button that matches, or the one given. */
  holds?: string | (() => HTMLElement | null);
  /** Choices only a hold offers, before the others, for the element held. */
  holdFirst?: (held: HTMLElement) => MoreChoice[];
  copy?: Copy;
}) {
  const trigger = useRef<HTMLButtonElement>(null);
  const [at, setAt] = useState<{ x: number; y: number; el: HTMLElement }>();
  const any = offersAnything(offers);
  const around = () =>
    typeof holds === "function"
      ? holds()
      : holds
        ? trigger.current?.closest<HTMLElement>(holds)
        : null;
  useHold(
    around,
    any && holds
      ? (point) => {
          const el = around();
          if (!el) return;
          el.setAttribute("data-held", "");
          setAt({ ...point, el });
        }
      : undefined,
  );
  if (!any) return null;
  const name = label ?? copy.conversation.moreActions;
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button
            ref={trigger}
            type="button"
            data-more=""
            aria-label={name}
            title={name}
            disabled={disabled}
            className={`${messageActionButton} aria-expanded:bg-aui-hover aria-expanded:text-aui-fg`}
          >
            {icon ?? <EllipsisVerticalIcon size={16} aria-hidden />}
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align={align} collisionPadding={12} className={panel}>
          <Offers offers={offers} copy={copy} />
        </DropdownMenuContent>
      </DropdownMenu>
      {at &&
        createPortal(
          <DropdownMenu
            open
            onOpenChange={(open) => {
              if (open) return;
              at.el.removeAttribute("data-held");
              setAt(undefined);
            }}
          >
            <DropdownMenuTrigger asChild>
              <span
                aria-hidden
                className="pointer-events-none fixed size-0"
                style={{ left: at.x, top: at.y }}
              />
            </DropdownMenuTrigger>
            <DropdownMenuContent
              align="center"
              sideOffset={12}
              collisionPadding={12}
              aria-label={name}
              className={panel}
              onCloseAutoFocus={(event) => event.preventDefault()}
            >
              <Offers offers={offers} first={holdFirst?.(at.el)} copy={copy} />
            </DropdownMenuContent>
          </DropdownMenu>,
          document.body,
        )}
    </>
  );
}

/** Lets a finger select the text of a message that is otherwise held, until nothing is selected. */
export function selectText(held: HTMLElement) {
  held.setAttribute("data-selecting", "");
  const words = held.querySelector("[data-message-text]") ?? held;
  // Once the menu that asked for it has gone, so its focus does not end it.
  requestAnimationFrame(() =>
    requestAnimationFrame(() => {
      const selection = window.getSelection();
      selection?.selectAllChildren(words);
      const over = () => {
        if (!selection?.isCollapsed) return;
        held.removeAttribute("data-selecting");
        document.removeEventListener("selectionchange", over);
      };
      document.addEventListener("selectionchange", over);
    }),
  );
}
