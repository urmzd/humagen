import { EllipsisVerticalIcon } from "@humagen/renderweb";
import { cn } from "@humagen/renderweb/lib/utils";
import { Button } from "@humagen/renderweb/ui/button";
import { ButtonGroup } from "@humagen/renderweb/ui/button-group";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@humagen/renderweb/ui/dropdown-menu";
import { type ReactNode, useId } from "react";

/** One choice under a split button's ⋮. */
export interface SplitChoice {
  label: string;
  onSelect: () => void;
  /** Said apart, after a rule, in the failure color: Remove, Delete. */
  destructive?: boolean;
  disabled?: boolean;
}

/**
 * In a line of text: 28px to a mouse and 32px to a finger, whose touch area
 * still reaches 44px past the drawn edge (the console's `::after` rule).
 */
const compact =
  "h-7 min-w-0 rounded-aui px-2 text-aui-xs gap-1 has-[>svg]:px-2 pointer-coarse:h-8 pointer-coarse:min-h-0 pointer-coarse:min-w-0";

/**
 * The ⋮ that holds what else a line has: a few words that say more,
 * then the other things to do. A line has one of these at its end and no
 * second control for more, so there is one place to look (DES-176).
 */
export function ChoiceMenu({
  choices,
  label,
  note,
  size = "sm",
  variant = "ghost",
  disabled,
  anchor,
}: {
  choices: SplitChoice[];
  /** Its name for assistive technology. */
  label: string;
  /** Read before the choices: what to do about it, and its facts. */
  note?: ReactNode;
  size?: "compact" | "sm" | "default";
  variant?: "ghost" | "outline" | "default";
  disabled?: boolean;
  /** Attributes a host finds the line by; they go on the ⋮, which takes focus. */
  anchor?: Record<`data-${string}`, string>;
}) {
  const said = useId();
  const safe = choices.filter((c) => !c.destructive);
  const risky = choices.filter((c) => c.destructive);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          size={size === "compact" ? "sm" : size}
          variant={variant}
          aria-label={label}
          disabled={disabled}
          className={cn(
            size === "compact" ? cn(compact, "w-7 px-0 pointer-coarse:w-8") : "px-2",
            // The filled halves have no edge of their own, so a line parts them.
            variant === "default" && "border-l! border-l-primary-foreground/25!",
          )}
          {...anchor}
        >
          <EllipsisVerticalIcon size={16} aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="end"
        collisionPadding={12}
        aria-describedby={note ? said : undefined}
        className="max-w-[min(20rem,calc(100vw-1.5rem))]"
      >
        {note && (
          <div
            id={said}
            data-choice-note=""
            className="flex flex-col gap-1 px-2 pt-1.5 pb-2 text-aui-muted text-aui-xs leading-relaxed [overflow-wrap:anywhere]"
          >
            {note}
          </div>
        )}
        {note && choices.length > 0 && <DropdownMenuSeparator />}
        {safe.map((c) => (
          <DropdownMenuItem key={c.label} disabled={c.disabled} onSelect={c.onSelect}>
            {c.label}
          </DropdownMenuItem>
        ))}
        {safe.length > 0 && risky.length > 0 && <DropdownMenuSeparator />}
        {risky.map((c) => (
          <DropdownMenuItem
            key={c.label}
            disabled={c.disabled}
            onSelect={c.onSelect}
            className="text-aui-bad focus:text-aui-bad"
          >
            {c.label}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/**
 * One action and the choices that go with it, as one control: the button does
 * the usual thing, the ⋮ joined to it opens the rest. A secondary action is
 * never a second row of buttons. With nothing under the ⋮ it is a plain
 * button.
 */
export function SplitButton({
  label,
  onClick,
  choices = [],
  menuLabel,
  note,
  primary = false,
  disabled = false,
  busy,
  held = false,
  icon,
  name,
  size = "sm",
  anchor,
}: {
  label: string;
  /** The button's full name where its label alone is not enough, such as "Install Review". */
  name?: string;
  onClick: () => void;
  choices?: SplitChoice[];
  /** The ⋮'s name for assistive technology, such as "More for Review". */
  menuLabel: string;
  /** Read before the choices: what to do about it, and its facts. */
  note?: ReactNode;
  /** The page's one filled button; others are outlined. */
  primary?: boolean;
  disabled?: boolean;
  /** Said in place of the label while the action runs. */
  busy?: string;
  /** Its action is on its way: it waits without being disabled, so it keeps the keyboard's focus. */
  held?: boolean;
  icon?: ReactNode;
  /** `compact` at the end of a line of text, `sm` in a row, `default` beside a page's search. */
  size?: "compact" | "sm" | "default";
  /** Attributes a host finds the control by; they go on the ⋮. */
  anchor?: Record<`data-${string}`, string>;
}) {
  const variant = primary ? "default" : "outline";
  const main = (
    <Button
      size={size === "compact" ? "sm" : size}
      variant={variant}
      aria-label={busy ? undefined : name}
      aria-disabled={held || undefined}
      disabled={disabled || !!busy}
      onClick={() => {
        if (!held) onClick();
      }}
      className={cn(size === "compact" && compact, held && "cursor-default opacity-50")}
    >
      {icon}
      {busy ?? label}
    </Button>
  );
  if (choices.length === 0 && !note) return main;
  return (
    <ButtonGroup>
      {main}
      <ChoiceMenu
        choices={choices}
        label={menuLabel}
        note={note}
        size={size}
        variant={variant}
        disabled={!!busy}
        anchor={anchor}
      />
    </ButtonGroup>
  );
}
